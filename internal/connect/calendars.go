package connect

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"tuesdaisy/internal/assistant"
	"tuesdaisy/internal/caldav"
	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/config"
	"tuesdaisy/internal/google"
)

// FeedService and the name of a link is what its requests are counted as.
const FeedService = "calendar "

// OutsideService is what the requests of a calendar on a service are counted as.
func OutsideService(name string) string {
	if name == google.Name {
		return name
	}
	return "writable " + name
}

// CalendarSettings are what the page may show of a calendar.
type CalendarSettings struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	URL      string `json:"url,omitempty"`
	User     string `json:"user,omitempty"`
	Calendar string `json:"calendar,omitempty"` // what it is called there
	ID       string `json:"id,omitempty"`
	For      string `json:"for"`
	Access   string `json:"access"`
	Ask      string `json:"ask"`
}

// Service is what its requests are counted as.
func (s CalendarSettings) Service() string {
	if s.Type == config.ICS {
		return FeedService + s.Name
	}
	return OutsideService(s.Name)
}

// Calendar is a calendar with its password, key or link, as it is sent here and
// kept in the file.
type Calendar struct {
	CalendarSettings
	Secret string `json:"secret"`
}

// ShownCalendar is a calendar as the page lists it.
type ShownCalendar struct {
	CalendarSettings
	Old     bool   `json:"old,omitempty"`     // only in the configuration file or variables
	Left    string `json:"left,omitempty"`    // what can be deleted now that it is here
	Problem string `json:"problem,omitempty"` // why it is not in use
}

// OldCalendar is one from the configuration file or variables. Settings has the
// name it gets here.
type OldCalendar struct {
	Settings config.Calendar
	Was      string // what it is called now
	Where    string // what to do to take it out there
	Variable string // that holds its secret, if it has one of its own
}

// part is a calendar that is ready for use.
type part struct {
	name    string
	outside []assistant.Outside // one, or none for a link
	feed    *calendar.Feeds
}

func (p part) refresh(ctx context.Context, now time.Time) error {
	for _, o := range p.outside {
		return o.Refresh(ctx, now)
	}
	return p.feed.Refresh(ctx, now)
}

// Outside is a calendar on a service to use, from its settings.
func Outside(c config.Calendar) (assistant.Outside, error) {
	out := assistant.Outside{Name: c.Name, For: c.For, ReadOnly: c.ReadOnly(), Direct: c.Ask == config.AskNever, Smart: c.Ask == config.AskSmart}
	if c.Type == config.CalDAV {
		client, err := caldav.New(c.Name, c.URL, c.User, c.Secret, c.Calendar)
		if err != nil {
			return out, err
		}
		client.ReadOnly = c.ReadOnly()
		out.Writable = client
		return out, nil
	}
	client, err := google.New(c.Name, c.Secret, c.ID)
	if err != nil {
		return out, err
	}
	if c.ReadOnly() {
		client.OnlyRead()
	}
	out.Writable = client
	return out, nil
}

func (m *Manager) build(c config.Calendar) (p part, err error) {
	p.name = c.Name
	if c.Type == config.ICS {
		var none *calendar.Feeds
		p.feed, err = none.Add(c.Name, c.Secret, c.For)
	} else {
		var o assistant.Outside
		o, err = Outside(c)
		if g, ok := o.Writable.(*google.Client); ok && m.API != "" {
			g.API = m.API
		}
		p.outside = []assistant.Outside{o}
	}
	if err != nil {
		return p, refuse(ErrInput, "%v", err)
	}
	return p, nil
}

func fromCalendar(c config.Calendar) Calendar {
	return Calendar{CalendarSettings{c.Name, c.Type, c.URL, c.User, c.Calendar, c.ID, c.For, c.Access, c.Ask}, c.Secret}
}

// valid checks the settings and fills in the usual ones.
func (c Calendar) valid() (config.Calendar, error) {
	out := config.Calendar{Name: c.Name, Type: c.Type, URL: strings.TrimSpace(c.URL), User: strings.TrimSpace(c.User), Calendar: strings.TrimSpace(c.Calendar),
		ID: strings.TrimSpace(c.ID), For: c.For, Access: c.Access, Ask: c.Ask, Secret: strings.TrimSpace(c.Secret)}
	if err := out.Valid(); err != nil {
		return out, refuse(ErrInput, "%v", err)
	}
	if out.Secret == "" {
		return out, refuse(ErrInput, "enter the password, key or link; a password is asked for again when the server or user changes")
	}
	return out, nil
}

func hasCalendar(all []Calendar, name string) bool {
	return slices.ContainsFunc(all, func(one Calendar) bool { return one.Name == name })
}

func (m *Manager) oldCalendar(name string) *OldCalendar {
	if i := slices.IndexFunc(m.OldCalendars, func(one OldCalendar) bool { return one.Settings.Name == name }); i >= 0 {
		return &m.OldCalendars[i]
	}
	return nil
}

func (m *Manager) leftCalendar(name string) string {
	if old := m.oldCalendar(name); old != nil {
		return m.leave(old.Where, old.Variable)
	}
	return ""
}

// useCalendars adds these to links, beside those from elsewhere. It keeps the
// clients of those that have not changed, as they have a copy of the calendar.
func (m *Manager) useCalendars(all []Calendar, fresh []part, links *assistant.Connections) {
	parts, bad := map[string]part{}, map[string]string{}
	links.Outside, links.Calendars = nil, nil
	for _, one := range all {
		m.Secrets.Add(one.Secret)
		p, ok := m.parts[one.Name]
		if !ok || !slices.Contains(m.all.Calendars, one) {
			var err error
			if p, err = m.renew(one, fresh); err != nil {
				bad[one.Name] = err.Error()
				continue
			}
		}
		parts[one.Name] = p
		links.Outside = append(links.Outside, p.outside...)
		links.Calendars = calendar.Join(links.Calendars, p.feed)
	}
	var moved []string
	for _, old := range m.OldCalendars {
		if hasCalendar(all, old.Settings.Name) {
			moved = append(moved, old.Was)
		}
	}
	for _, o := range m.Base.Outside {
		if !slices.Contains(moved, o.Name) {
			links.Outside = append(links.Outside, o)
		}
	}
	links.Calendars = calendar.Join(links.Calendars, m.Base.Calendars.Drop(moved...))
	m.parts, m.badCalendars = parts, bad
}

// renew takes the client that was just tried, or makes one.
func (m *Manager) renew(one Calendar, fresh []part) (p part, err error) {
	if i := slices.IndexFunc(fresh, func(p part) bool { return p.name == one.Name }); i >= 0 {
		p = fresh[i]
	} else {
		c, err := one.valid()
		if err != nil {
			return p, err
		}
		if p, err = m.build(c); err != nil {
			return p, err
		}
	}
	if m.Count != nil {
		m.Count(assistant.Connections{Outside: p.outside, Calendars: p.feed})
	}
	return p, nil
}

// Calendars returns the calendars. Nothing in it is a secret.
func (m *Manager) Calendars() []ShownCalendar {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []ShownCalendar{}
	for _, one := range m.all.Calendars {
		out = append(out, ShownCalendar{CalendarSettings: one.CalendarSettings, Left: m.leftCalendar(one.Name), Problem: m.badCalendars[one.Name]})
	}
	for _, old := range m.OldCalendars {
		if !hasCalendar(m.all.Calendars, old.Settings.Name) {
			settings := old.Settings
			problem := ""
			if err := settings.Valid(); err != nil { // it also fills in the usual ones
				problem = err.Error()
			}
			out = append(out, ShownCalendar{CalendarSettings: fromCalendar(settings).CalendarSettings, Old: true, Problem: problem})
		}
	}
	return out
}

// withSecret fills in what is kept, if it stays with the same server and user.
func withSecret(all []Calendar, in Calendar) Calendar {
	for _, one := range all {
		if in.Secret == "" && one.Name == in.Name && one.Type == in.Type && one.URL == in.URL && one.User == in.User {
			in.Secret = one.Secret
		}
	}
	return in
}

// Find signs in to a CalDAV server and returns the calendars to choose from.
func (m *Manager) Find(ctx context.Context, in Calendar) ([]caldav.Found, error) {
	all, err := m.state()
	if err != nil {
		return nil, err
	}
	in = withSecret(all.Calendars, in)
	if in.URL == "" || in.User == "" || in.Secret == "" {
		return nil, refuse(ErrInput, "enter the server, address and password")
	}
	client, err := caldav.New("new", in.URL, in.User, in.Secret, "")
	if err != nil {
		return nil, refuse(ErrInput, "%v", err)
	}
	m.Secrets.Add(in.Secret)
	found, err := client.Calendars(ctx)
	if err != nil {
		return nil, refuse(ErrConnect, "%s", m.Secrets.Censor(err.Error()))
	}
	return found, nil
}

// same reports whether two calendars are one and the same.
func same(a, b config.Calendar) bool {
	if a.Type != b.Type {
		return false
	}
	if a.Type == config.ICS {
		return calendar.SameLink(a.Secret, b.Secret)
	}
	return a.Place() == b.Place()
}

// twice reports an error if the calendar is there under another name.
func (m *Manager) twice(all []Calendar, c config.Calendar) error {
	for _, one := range all {
		if other, err := one.valid(); err == nil && other.Name != c.Name && same(other, c) {
			return refuse(ErrThere, "that calendar is there already, as %q", other.Name)
		}
	}
	for _, old := range m.OldCalendars {
		if old.Settings.Name != c.Name && !hasCalendar(all, old.Settings.Name) && same(old.Settings, c) {
			return refuse(ErrThere, "that calendar is there already, as %q; use Move here", old.Settings.Name)
		}
	}
	return nil
}

// triedCalendar is a calendar that could be read, with its settings complete.
func (m *Manager) triedCalendar(ctx context.Context, all []Calendar, in Calendar) (Calendar, part, error) {
	c, err := in.valid()
	if err != nil {
		return in, part{}, err
	}
	if err := m.twice(all, c); err != nil {
		return in, part{}, err
	}
	m.Secrets.Add(c.Secret)
	p, err := m.build(c)
	if err != nil {
		return in, p, err
	}
	// An entry that makes no sense is no reason to refuse the rest.
	var some caldav.Unread
	if err := p.refresh(ctx, m.Assistant.Now()); err != nil && !errors.As(err, &some) {
		return in, p, refuse(ErrConnect, "%s", m.Secrets.Censor(err.Error()))
	}
	return fromCalendar(c), p, nil
}

// AddCalendar connects a new calendar.
func (m *Manager) AddCalendar(ctx context.Context, in Calendar) error {
	m.changing.Lock()
	defer m.changing.Unlock()
	all, err := m.state()
	if err != nil {
		return err
	}
	if hasCalendar(all.Calendars, in.Name) {
		return refuse(ErrThere, "there is a calendar %q already", in.Name)
	}
	if m.oldCalendar(in.Name) != nil {
		return refuse(ErrThere, "%q is set up outside this page; use Move here", in.Name)
	}
	in, p, err := m.triedCalendar(ctx, all.Calendars, in)
	if err != nil {
		return err
	}
	all.Calendars = append(all.Calendars, in)
	return m.worked(in.Service(), m.save(all, assistant.Gone{}, p))
}

// ChangeCalendar replaces the settings of a calendar. Without a secret it keeps
// the one it has.
func (m *Manager) ChangeCalendar(ctx context.Context, in Calendar) error {
	m.changing.Lock()
	defer m.changing.Unlock()
	all, err := m.state()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(all.Calendars, func(one Calendar) bool { return one.Name == in.Name })
	if i < 0 {
		return ErrNone
	}
	in, p, err := m.triedCalendar(ctx, all.Calendars, withSecret(all.Calendars, in))
	if err != nil {
		return err
	}
	var gone assistant.Gone
	was, err := all.Calendars[i].valid()
	if now, err2 := in.valid(); err != nil || err2 != nil || !same(was, now) {
		gone.Calendars = []string{in.Name}
	}
	all.Calendars[i] = in
	return m.worked(in.Service(), m.save(all, gone, p))
}

// MoveCalendar takes a calendar over from the configuration file or variables,
// and returns what can be deleted there.
func (m *Manager) MoveCalendar(ctx context.Context, name string) (left string, err error) {
	m.changing.Lock()
	defer m.changing.Unlock()
	all, err := m.state()
	if err != nil {
		return "", err
	}
	old := m.oldCalendar(name)
	if old == nil {
		return "", ErrNone
	}
	if hasCalendar(all.Calendars, name) {
		return "", refuse(ErrThere, "%q is here already", name)
	}
	in, p, err := m.triedCalendar(ctx, all.Calendars, fromCalendar(old.Settings))
	if err != nil {
		return "", err
	}
	all.Calendars = append(all.Calendars, in)
	return m.leftCalendar(name), m.worked(in.Service(), m.save(all, assistant.Gone{}, p))
}

// RemoveCalendar disconnects a calendar and forgets how to get in.
func (m *Manager) RemoveCalendar(name string) error {
	m.changing.Lock()
	defer m.changing.Unlock()
	all, err := m.state()
	if err != nil {
		return err
	}
	if !hasCalendar(all.Calendars, name) {
		return ErrNone
	}
	if left := m.leftCalendar(name); left != "" {
		return refuse(ErrThere, "%q is still set up in the old place, and would be used from there. %s Then restart, and remove it here.", name, left)
	}
	all.Calendars = slices.DeleteFunc(all.Calendars, func(one Calendar) bool { return one.Name == name })
	return m.save(all, assistant.Gone{Calendars: []string{name}})
}

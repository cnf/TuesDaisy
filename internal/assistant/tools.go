package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"tuesdaisy/internal/store"
)

const (
	searchHits   = 20
	searchChars  = 600
	maxForget    = 10
	maxNoteRunes = 500
)

func tool(name, description, properties, required string) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"type":"function","function":{"name":%q,"description":%q,"parameters":{"type":"object","properties":{%s},"required":[%s]}}}`,
		name, description, properties, required))
}

var tools = []json.RawMessage{
	tool("search_log", "Search the whole conversation log. Every word must match (prefixes count), so use one or two words and try others if nothing turns up.",
		`"query":{"type":"string"}`, `"query"`),
	tool("remember", "Keep a note in view. Not for a place they want to go to: that is place_add. One self-contained sentence with names and absolute dates. To correct a note, pass its id as replaces.",
		`"text":{"type":"string"},"kind":{"type":"string","enum":["fact","open"],"description":"fact: lasting. open: a matter or date that will pass."},`+
			`"until":{"type":"string","description":"last day it matters, yyyy-mm-dd; omit if no foreseeable end"},"replaces":{"type":"string","description":"note id"}`, `"text","kind"`),
	tool("drop_note", "Take a note out of view because it is wrong, finished or cancelled. The log keeps the history.",
		`"id":{"type":"string"},"reason":{"type":"string"}`, `"id","reason"`),
	tool("forget", "Permanently erase, only when the user asks for it. Takes note, event, timer, card, list item, place and parcel ids and message references; a message goes with its reply, a note or event with the message it came from. Search first so no mention is left, and include the reference of the current message if it repeats what is to be erased.",
		`"items":{"type":"array","items":{"type":"string"}}`, `"items"`),
	tool("calendar_add", "Put a dated thing in a calendar. Times are local: yyyy-mm-dd for all day, else yyyy-mm-dd HH:MM.",
		`"title":{"type":"string"},"start":{"type":"string"},"end":{"type":"string","description":"same form; for all day, the last day; omit if the user gave none"},`+
			`"location":{"type":"string"},"tentative":{"type":"boolean"},`+
			`"repeat":{"type":"string","description":"RRULE, such as FREQ=WEEKLY;BYDAY=MO,TH or FREQ=DAILY;UNTIL=20270630; daily at most; start must be its first date"},`+
			`"remind_before":{"type":"integer","description":"remind the user this many minutes before the start, 0 for at the start; omit for no reminder"},`+
			`"calendar":{"type":"string","enum":["own","shared"],"description":"own: your planning; shared: information for the user"}`, `"title","start","calendar"`),
	tool("calendar_change", "Change an event. Pass only what changes. For a repeating event this changes all of it, unless you give occurrence.",
		`"id":{"type":"string"},"title":{"type":"string"},"start":{"type":"string"},"end":{"type":"string"},"location":{"type":"string"},`+
			`"occurrence":{"type":"string","description":"yyyy-mm-dd, the one date of a repeating event to change"},`+
			`"repeat":{"type":"string","description":"new RRULE, or none"},"remind_before":{"type":"integer","description":"minutes, or -1 for no reminder"},`+
			`"tentative":{"type":"boolean"},"calendar":{"type":"string","enum":["own","shared"]}`, `"id"`),
	tool("calendar_cancel", "Remove an event that is off.", `"id":{"type":"string"},"occurrence":{"type":"string","description":"yyyy-mm-dd, to take out only that date of a repeating event"},"reason":{"type":"string"}`, `"id","reason"`),
	tool("calendar_list", "Look up all calendars between two dates, both included.",
		`"from":{"type":"string","description":"yyyy-mm-dd"},"to":{"type":"string","description":"yyyy-mm-dd"}`, `"from","to"`),
	tool("show_card", "Put up a card, which keeps something in view with the user's day for a while: a title and a line. Current cards are listed in the context; to update one, pass its id as replaces. For an appointment, pass event_start and its title only.",
		`"title":{"type":"string"},"text":{"type":"string","description":"one short line, plain text"},`+
			`"until":{"type":"string","description":"when it stops being useful, usually within hours; local yyyy-mm-dd HH:MM"},`+
			`"at":{"type":"string","description":"the time it is about, such as a departure; yyyy-mm-dd HH:MM; omit if none"},`+
			`"url":{"type":"string","description":"where it came from; needed if it is from the web"},`+
			skyHelp()+
			`"trip":{"type":"string","description":"id of a train journey that was found; the title and times then come from it"},`+
			`"event_start":{"type":"string","description":"start of an event in any calendar, as listed"},"replaces":{"type":"string","description":"card id"}`, `"title","until"`),
	tool("remove_card", "Take one of your cards down.", `"id":{"type":"string"}`, `"id"`),
	tool("change_setting", "Change one of your settings, only when the user asks for it. "+settingsHelp(), `"key":{"type":"string"},"value":{"type":"string"}`, `"key","value"`),
	tool("sleep_status", "Record it when the user says that they are still up (have not slept yet) or already up (for the day). Not for guesses.",
		`"status":{"type":"string","enum":["still_up","already_up"]}`, `"status"`),
	scheduleTool,
	cancelTool,
	todoAdd, todoChange, todoLook,
	placeAdd, placeChange, placeLook, townTool,
	explainTool, guideTool,
}

// input holds the arguments of any tool.
type input struct {
	Query        string          `json:"query"`
	Path         string          `json:"path"`
	Pages        string          `json:"pages"`
	File         string          `json:"file"`
	Replace      bool            `json:"replace"`
	Topic        string          `json:"topic"`
	Section      string          `json:"section"`
	Text         string          `json:"text"`
	Kind         string          `json:"kind"`
	Until        string          `json:"until"`
	Replaces     string          `json:"replaces"`
	ID           string          `json:"id"`
	Reason       string          `json:"reason"`
	Items        []string        `json:"items"`
	Title        string          `json:"title"`
	Location     string          `json:"location"`
	Calendar     string          `json:"calendar"`
	Start        string          `json:"start"`
	End          string          `json:"end"`
	Tentative    *bool           `json:"tentative"`
	From         string          `json:"from"`
	To           string          `json:"to"`
	URL          string          `json:"url"`
	Repeat       string          `json:"repeat"`
	RemindBefore *int            `json:"remind_before"`
	Occurrence   string          `json:"occurrence"`
	At           string          `json:"at"`
	EventStart   string          `json:"event_start"`
	Key          string          `json:"key"`
	Value        string          `json:"value"`
	Status       string          `json:"status"`
	Sky          string          `json:"sky"`
	Temp         *float64        `json:"temp"`
	High         *float64        `json:"high"`
	Low          *float64        `json:"low"`
	Flight       string          `json:"flight"`
	Trip         string          `json:"trip"`
	Arrive       bool            `json:"arrive"`
	InMinutes    int             `json:"in_minutes"`
	Account      string          `json:"account"`
	Folder       string          `json:"folder"`
	Unread       bool            `json:"unread"`
	Days         int             `json:"days"`
	Mails        []string        `json:"mails"`
	Cc           string          `json:"cc"`
	Subject      string          `json:"subject"`
	ReplyTo      string          `json:"reply_to"`
	ReplyAll     bool            `json:"reply_all"`
	QuoteBelow   bool            `json:"quote_below"`
	Files        []string        `json:"files"`
	Provider     string          `json:"provider"`
	Capability   string          `json:"capability"`
	Options      json.RawMessage `json:"options"`
	Results      []chosenResult  `json:"results"`
	Day          string          `json:"day"`
	Look         string          `json:"look"`
	Compare      []comparedRow   `json:"compare"`
	Show         []string        `json:"show"`
	Action       string          `json:"action"`
	List         string          `json:"list"`
	Due          string          `json:"due"`
	Name         string          `json:"name"`
	Town         string          `json:"town"`
	Country      string          `json:"country"`
	Notes        string          `json:"notes"`
	Tags         string          `json:"tags"`
	Visited      string          `json:"visited"`
	Find         string          `json:"find"`
	Near         string          `json:"near"`
	Number       string          `json:"number"`
	Postcode     string          `json:"postcode"`
	Here         bool            `json:"here"`
	Km           int             `json:"km"`
	Speaker      string          `json:"speaker"`
	When         string          `json:"when"`
	Volume       *int            `json:"volume"`
}

// turn is the state of one exchange.
type turn struct {
	current string            // ID of the message being answered
	refs    map[string]string // short reference to message ID
	logged  int               // characters of the log in the request
	ran     []string          // tools used
	erased  int
	fetched int
	readWeb bool // outside text has been shown to the model
	// readMail says that some of it was mail, which must not get out.
	readMail         bool
	mails, mailLists int               // opened and asked for
	sorts            int               // changes to mail
	searches         int               // through folders
	reads            int               // of files
	downloaded       map[string]string // address of each file, by its id
	foreign          bool              // something from mail or the web was read, not only file names
	// listed says when all new mail of an account was looked at.
	listed map[string]time.Time
	web    []string // addresses that text came from
	// unattended marks a check the model runs on its own, depth how many such
	// checks led to it.
	unattended          bool
	depth               int
	followed            bool   // a timer has been set in this turn
	due                 string // ID of the timer being run
	brief               bool   // the morning brief is part of this turn
	proposed            int
	flights             int               // looked up
	placeFinds          int               // asked of the map
	near                map[string]string // places the brief brings up; see tripLines
	trains              int               // searches
	dataFinds, dataRuns int               // lookups in the data library, and requests
}

func (t *turn) ref(id string) string {
	ref := fmt.Sprintf("m%d", len(t.refs)+1)
	t.refs[ref] = id
	return ref
}

func (a *Assistant) activeNote(id string) (store.Note, error) {
	notes, err := a.Store.Active(Today(a.Now()))
	if err != nil {
		return store.Note{}, err
	}
	i := slices.IndexFunc(notes, func(n store.Note) bool { return n.ID == id })
	if i < 0 {
		return store.Note{}, fmt.Errorf("no note %q in view", id)
	}
	return notes[i], nil
}

// cleanNote checks and normalises what a model wants to note.
func cleanNote(kind, text, until string) (store.Note, error) {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" || len([]rune(text)) > maxNoteRunes {
		return store.Note{}, errors.New("a note is one sentence")
	}
	if kind != "fact" {
		kind = "open"
	}
	if until == "null" {
		until = ""
	}
	if until != "" {
		if _, err := time.Parse(time.DateOnly, until); err != nil {
			return store.Note{}, fmt.Errorf("until must be yyyy-mm-dd, not %q", until)
		}
	}
	return store.Note{ID: store.NewID("n"), Kind: kind, Text: text, Until: until}, nil
}

func (a *Assistant) run(ctx context.Context, t *turn, name, arguments string, forgot *Forgotten) (string, error) {
	var in input
	if err := json.Unmarshal([]byte(arguments), &in); err != nil {
		return "", fmt.Errorf("arguments: %w", err)
	}
	// A web page or a mail must not get to do some things. Changes to notes and
	// events are proposed to the user instead, see alter.
	if err := t.refuses(name, in); err != nil {
		return "", err
	}
	switch name {
	case "search_log":
		return a.search(t, in.Query)
	case "remember", "drop_note", "calendar_add", "calendar_change", "calendar_cancel", "todo_add", "todo_change", "list_share", "place_add", "place_change", "parcel_add", "parcel_stop":
		return a.alter(ctx, t, name, in)
	case "forget":
		return a.forget(t, in.Items, forgot)
	case "calendar_list", "todo_list", "place_list", "parcel_list", "town_here", "explain_self", "read_guide", "file_find", "file_save", "file_change", "file_download", "file_read", "music_status", "music_search", "music_play", "music_control":
		return a.lookThrough(ctx, t, name, in)
	case "show_card":
		return a.showCard(t, in)
	case "remove_card":
		return a.removeCard(in.ID)
	case "change_setting":
		return a.changeSetting(in.Key, in.Value)
	case "sleep_status":
		return a.sleepStatus(ctx, t, in.Status)
	case "schedule":
		return a.schedule(t, in)
	case "cancel_timer":
		return "cancelled", a.Cancel(in.ID)
	}
	return a.lookUp(ctx, t, name, in)
}

// lookUp runs the tools that ask a service outside.
func (a *Assistant) lookUp(ctx context.Context, t *turn, name string, in input) (string, error) {
	switch name {
	case "web_search":
		return a.webSearch(ctx, t, in.Query)
	case "fetch_page":
		return a.fetch(ctx, t, in.URL)
	case "mail_list":
		return a.listMail(ctx, t, in)
	case "mail_read":
		return a.readMail(ctx, t, in.ID)
	case "mail_labels":
		return a.mailLabels(ctx, t, in)
	case "mail_sort":
		return a.sortMail(ctx, t, in)
	case "mail_draft":
		return a.draftMail(ctx, t, in)
	case "data_find":
		return a.findData(ctx, t, in.Query)
	case "data_run":
		return a.runData(ctx, t, in)
	case "show_results":
		return a.showResults(in)
	case "close_results":
		return a.closeResults()
	case "flight_status":
		return a.flightStatus(ctx, t, in)
	case "train_search":
		return a.trainSearch(ctx, t, in)
	case "suggest_option":
		return a.suggest(in.ID)
	}
	return "", fmt.Errorf("no tool %q", name)
}

func (a *Assistant) search(t *turn, query string) (string, error) {
	// One extra, as the message being answered usually matches itself.
	hits, err := a.Store.Search(query, searchHits+1)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, m := range hits {
		if m.ID == t.current && !t.unattended {
			continue
		}
		content := []rune(m.Content)
		if len(content) > searchChars {
			content = append(content[:searchChars], '…')
		}
		fmt.Fprintf(&b, "[%s | %s | %s] %s\n", m.At.In(a.Now().Location()).Format(stamp), t.ref(m.ID), m.Role, string(content))
	}
	if b.Len() == 0 {
		return "nothing found", nil
	}
	return b.String(), nil
}

func (a *Assistant) forget(t *turn, items []string, forgot *Forgotten) (string, error) {
	// The limit holds per exchange, as erasing cannot be undone.
	if len(items) == 0 || t.erased+len(items) > maxForget {
		return "", fmt.Errorf("at most %d items can be erased at once", maxForget)
	}
	t.erased += len(items)
	var ids []string
	for _, item := range items {
		id, isMessage := t.refs[item]
		if !isMessage {
			ids = append(ids, item)
			continue
		}
		ids = append(ids, id)
		// The reply to a message usually repeats it.
		next, err := a.Store.Next(id)
		if err != nil {
			return "", err
		}
		if len(next) == 1 && next[0].Role == "assistant" {
			ids = append(ids, next[0].ID)
		}
	}
	gone, warn, err := a.erase(ids, a.Now())
	if err != nil {
		return "", err
	}
	if warn != nil {
		log.Print(warn)
	}
	for _, id := range gone {
		forgot.count(id)
	}
	return fmt.Sprintf("erased %d items", len(gone)), nil
}

// count adds what was erased, by its ID.
func (f *Forgotten) count(id string) {
	switch id[:1] {
	case "n":
		f.Notes++
	case "e":
		f.Events++
	case "t":
		f.Timers++
	case "k":
		f.Cards++
	case "i":
		f.Todos++
	case "l":
		f.Places++
	case "b":
		f.Parcels++
	case "u", "w", "s", "p":
		// Pages, wakings, signals and proposals are not worth a mention.
	default:
		f.Messages++
	}
}

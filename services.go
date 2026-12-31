package main

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"tuesdaisy/internal/alexandria"
	"tuesdaisy/internal/assistant"
	"tuesdaisy/internal/caldav"
	"tuesdaisy/internal/connect"
	"tuesdaisy/internal/google"
	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/server"
	"tuesdaisy/internal/store"
	"tuesdaisy/internal/usage"
)

const (
	feedService     = "calendar " // and the name of the feed
	writableService = "writable " // and the name of the calendar
)

// outsideService is what a calendar on a service is counted as.
func outsideService(name string) string {
	if name == google.Name {
		return name
	}
	return writableService + name
}

// outsideServices lists those calendars.
func outsideServices(all []assistant.Outside) (out []server.Service) {
	one := server.Service{ID: google.Name, Name: "Google Calendar", For: "writing to your calendar",
		Dashboard: "https://console.cloud.google.com/apis/dashboard", Setting: "TUESDAISY_GOOGLE_CALENDAR"}
	if len(all) == 0 {
		return []server.Service{one}
	}
	for _, o := range all {
		each := one
		each.ID, each.On, each.Detail = outsideService(o.Name), true, "changes wait for your tap"
		if o.Name != google.Name {
			each.Name = "Google Calendar " + o.Name
		}
		if _, ok := o.Writable.(*caldav.Client); ok {
			each.Name, each.Dashboard, each.Setting = "CalDAV calendar "+o.Name, "", "TUESDAISY_CONFIG"
		}
		if o.Direct {
			each.Detail = "changes you ask for are made at once"
		}
		if o.Smart {
			each.Detail = "exactly what you ask for is done at once, after a check"
		}
		if o.ReadOnly {
			each.For, each.Detail = "reading your calendar", "she cannot change it"
		}
		out = append(out, each)
	}
	return out
}

// mailServices lists the mail accounts.
func mailServices(all []*mail.Account) (out []server.Service) {
	if len(all) == 0 {
		return []server.Service{{ID: "mail", Name: "Mail", For: "reading your mail", Where: "add an account under ☰ Connections"}}
	}
	for _, m := range all {
		when := "only when you ask"
		if m.Brief {
			when = "when you ask, and in the morning brief"
		}
		if m.New {
			when = "new mail every 10 minutes while you are awake, and when you ask"
		}
		if m.Sorts {
			when += "; she can sort it and write drafts"
		}
		out = append(out, server.Service{ID: connect.MailService + m.Name, Name: "Mail " + m.Name, For: "reading your mail", On: true, Detail: when})
	}
	return out
}

func dataService(c *alexandria.Client) server.Service {
	out := server.Service{ID: "alexandria", Name: "Firecrawl Alexandria", For: "data for your questions", On: c != nil,
		Dashboard: "https://www.firecrawl.dev/app", Setting: "TUESDAISY_CONFIG"}
	if c != nil {
		out.Detail = fmt.Sprintf("up to %d credits a day and %d a month, then she asks", c.Daily, c.Monthly)
	}
	return out
}

// count has the requests of every service counted, but for the user's connections.
func count(asst *assistant.Assistant, db *store.Store) *usage.Meter {
	meter := &usage.Meter{Store: db, Now: time.Now}
	// A flight that is not known yet is no problem.
	asst.Flights.Use(meter.Transport(server.FlightService, http.StatusNotFound))
	asst.Trains.Use(meter.Transport("transitous"))
	asst.Home.Use(meter.Transport("home"))
	asst.Data.Use(meter.Transport("alexandria", http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity))
	asst.Web.BraveTransport, asst.Web.FirecrawlTransport = meter.Transport("brave"), meter.Transport("firecrawl")
	return meter
}

// countConnections does so for the user's connections. They must not be in use yet.
func countConnections(meter *usage.Meter, c assistant.Connections) {
	c.Calendars.Use(func(name string) http.RoundTripper { return meter.Transport(feedService + name) })
	for _, o := range c.Outside {
		// An event can be gone or have changed.
		o.Use(meter.Transport(outsideService(o.Name), http.StatusNotFound, http.StatusConflict, http.StatusGone, http.StatusPreconditionFailed))
	}
	for _, m := range c.Mail {
		countMail(meter)(m)
	}
}

func countMail(meter *usage.Meter) func(*mail.Account) {
	return func(m *mail.Account) {
		m.Count = func(problem string) { meter.Note(connect.MailService+m.Name, problem) }
	}
}

// place is the scheme and host of an address. The rest can hold a secret.
func place(address string) (root, host string) {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", ""
	}
	return u.Scheme + "://" + u.Host, u.Host
}

// services lists what can be set up, for the page, and how it is now. It holds no
// secrets.
func services(asst *assistant.Assistant) []server.Service {
	modelRoot, modelHost := place(os.Getenv("TUESDAISY_MODEL_URL"))
	_, crawlHost := place(os.Getenv("TUESDAISY_FIRECRAWL_URL"))
	homeRoot, homeHost := place(os.Getenv("TUESDAISY_HOME_ASSISTANT_URL"))
	models := os.Getenv("TUESDAISY_MODEL")
	if tidy := env("TUESDAISY_CLEANUP_MODEL", models); tidy != models {
		models += ", cleanup: " + tidy
	}
	tailscale := os.Getenv("TUESDAISY_TAILSCALE")
	out := []server.Service{{ID: "model", Name: "Model", For: "Daisy's answers and the cleanup", On: true, Detail: strings.TrimPrefix(modelHost+" · "+models, " · "),
		Dashboard: modelRoot}} // a router has its own page there
	links := asst.Connected()
	feeds := links.Calendars.Names()
	for _, name := range feeds {
		out = append(out, server.Service{ID: feedService + name, Name: "Calendar " + name, For: "reading your calendar", On: true})
	}
	if len(feeds) == 0 {
		out = append(out, server.Service{ID: "calendar", Name: "Calendar links", For: "reading your calendars", Setting: "TUESDAISY_CALENDAR_URL"})
	}
	crawl := asst.Web.FirecrawlURL != ""
	if !crawl {
		out = append(out, server.Service{ID: "pages", Name: "Built-in page reader", For: "reading web pages", On: true, Uncounted: true})
	}
	out = append(append(out, outsideServices(links.Outside)...), mailServices(links.Mail)...)
	return append(out,
		server.Service{ID: "brave", Name: "Brave", For: "searching the web", On: asst.Web.CanSearch(),
			Dashboard: "https://api-dashboard.search.brave.com/", Setting: "TUESDAISY_BRAVE_API_KEY"},
		server.Service{ID: "firecrawl", Name: "Firecrawl", For: "reading web pages", On: crawl, Detail: crawlHost, Setting: "TUESDAISY_FIRECRAWL_URL"},
		dataService(asst.Data),
		server.Service{ID: server.FlightService, Name: "FlightByte", For: "flight delays and gates", On: asst.Flights != nil,
			Dashboard: "https://app.flightbyte.dev/plan", Setting: "TUESDAISY_FLIGHTBYTE_KEY"},
		server.Service{ID: "transitous", Name: "Transitous", For: "finding trains", On: asst.Trains != nil, Setting: "TUESDAISY_TRAINS"},
		server.Service{ID: "home", Name: "Home Assistant", For: "whether you sleep and are at home", On: asst.Home != nil, Detail: homeHost,
			Dashboard: homeRoot, Setting: "TUESDAISY_HOME_ASSISTANT_URL"},
		server.Service{ID: server.PushService, Name: "Notifications", For: "messages to your devices"},
		server.Service{ID: "tailscale", Name: "Tailscale", For: "reaching Daisy from your devices", On: tailscale != "", Detail: tailscale,
			Dashboard: "https://login.tailscale.com/admin/machines", Setting: "TUESDAISY_TAILSCALE", Uncounted: true})
}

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
	"tuesdaisy/internal/music"
	"tuesdaisy/internal/server"
	"tuesdaisy/internal/store"
	"tuesdaisy/internal/usage"
)

// guides is where the docs are. The main branch only has those of the last release.
const guides = "https://github.com/cnf/TuesDaisy/blob/develop/docs/"

const addCalendar = "add a calendar under ☰ Connections"

// outsideServices lists those calendars.
func outsideServices(all []assistant.Outside) (out []server.Service) {
	one := server.Service{ID: google.Name, Logo: "google-calendar", Name: "Google Calendar", For: "writing to your calendar",
		Dashboard: "https://console.cloud.google.com/apis/dashboard", Where: addCalendar,
		Guide: guides + "calendars.md#write-to-a-google-calendar", Website: "https://console.cloud.google.com/"}
	if len(all) == 0 {
		return []server.Service{one}
	}
	for _, o := range all {
		each := one
		each.ID, each.On, each.Detail = connect.OutsideService(o.Name), true, "changes wait for your tap"
		if o.Name != google.Name {
			each.Name = "Google Calendar " + o.Name
		}
		if c, ok := o.Writable.(*caldav.Client); ok {
			each.Name, each.Dashboard, each.Logo, each.Website = "CalDAV calendar "+o.Name, "", "", ""
			if c.ICloud() {
				each.Logo, each.Website = "icloud.png", "https://www.icloud.com/calendar"
			}
		}
		if o.Direct {
			each.Detail = "changes you ask for are made at once"
		}
		if o.Smart {
			each.Detail = "exactly what you ask for is done at once, after a check"
		}
		if o.ReadOnly {
			each.For, each.Detail = "reading your calendar", "Daisy cannot change it"
		}
		out = append(out, each)
	}
	return out
}

// mailSite is where the mail of those with a logo is read.
var mailSite = map[string]string{"icloud.png": "https://www.icloud.com/mail", "outlook": "https://outlook.live.com/", "gmail": "https://mail.google.com/", "zoho": "https://mail.zoho.com/"}

// mailLogo is whose logo a mail server gets.
func mailLogo(address string) string {
	host, _, _ := strings.Cut(strings.ToLower(address), ":")
	switch {
	case host == "imap.gmail.com":
		return "gmail"
	case strings.HasPrefix(host, "imap") && strings.Contains(host, ".zoho."):
		return "zoho"
	case host == "imap.mail.me.com":
		return "icloud.png"
	case host == "outlook.office365.com" || host == "imap-mail.outlook.com":
		return "outlook"
	}
	return ""
}

// mailServices lists the mail accounts.
func mailServices(all []*mail.Account) (out []server.Service) {
	if len(all) == 0 {
		return []server.Service{{ID: "mail", Name: "Mail", For: "reading your mail", Where: "add an account under ☰ Connections", Guide: guides + "mail.md#set-it-up"}}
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
			when += "; Daisy can sort it and write drafts"
		}
		out = append(out, server.Service{ID: connect.MailService + m.Name, Name: "Mail " + m.Name, Logo: mailLogo(m.Server), Website: mailSite[mailLogo(m.Server)], Guide: guides + "mail.md", For: "reading your mail", On: true, Detail: when})
	}
	return out
}

func plexService(on bool) server.Service {
	return server.Service{ID: connect.PlexService, Name: "Plex", For: "playing your own music on your Plex players", On: on, Where: "connect it under ☰ Connections",
		Guide: guides + "connections.md#plex", Website: "https://www.plex.tv/"}
}

func musicService(on bool) server.Service {
	return server.Service{ID: connect.MusicService, Name: "Music Assistant", For: "playing music on your speakers", On: on, Where: "connect it under ☰ Connections",
		Guide: guides + "connections.md#music", Website: "https://www.music-assistant.io/"}
}

func parseService(on bool) server.Service {
	_, host := place(os.Getenv("TUESDAISY_LITEPARSE_URL"))
	return server.Service{ID: "liteparse", Name: "LiteParse", For: "reading documents and pictures", On: on, Detail: host,
		Setting: "TUESDAISY_LITEPARSE_URL", Guide: guides + "connections.md#liteparse", Website: "https://github.com/run-llama/liteparse-server"}
}

func dataService(c *alexandria.Client) server.Service {
	out := server.Service{ID: "alexandria", Name: "Firecrawl Alexandria", Logo: "firecrawl", For: "data for your questions", On: c != nil,
		Dashboard: "https://www.firecrawl.dev/app", Setting: "TUESDAISY_CONFIG", Guide: guides + "connections.md#alexandria", Website: "https://www.firecrawl.dev/"}
	if c != nil {
		out.Detail = fmt.Sprintf("up to %d credits a day and %d a month, then Daisy asks", c.Daily, c.Monthly)
	}
	return out
}

// count has the requests of every service counted, but for the user's connections.
func count(asst *assistant.Assistant, db *store.Store) *usage.Meter {
	meter := &usage.Meter{Store: db, Now: time.Now}
	// A flight that is not known yet is no problem.
	if asst.Parser != nil {
		asst.Parser.Transport = meter.Transport("liteparse")
	}
	asst.Flights.Use(meter.Transport(server.FlightService, http.StatusNotFound))
	asst.Parcels.Use(func(id string) http.RoundTripper {
		return meter.Transport(id, http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity)
	})
	asst.Trains.Use(meter.Transport("transitous"))
	asst.Places.Use(meter.Transport("photon"))
	asst.Apple.Use(meter.Transport("applemaps", http.StatusNotFound, http.StatusGone))
	asst.Home.Use(meter.Transport("home"))
	asst.Data.Use(meter.Transport("alexandria", http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity))
	asst.Web.BraveTransport, asst.Web.FirecrawlTransport = meter.Transport("brave"), meter.Transport("firecrawl")
	return meter
}

// countConnections does so for the user's connections. They must not be in use yet.
func countConnections(meter *usage.Meter, c assistant.Connections) {
	c.Calendars.Use(func(name string) http.RoundTripper { return meter.Transport(connect.FeedService + name) })
	for _, o := range c.Outside {
		// An event can be gone or have changed.
		o.Use(meter.Transport(connect.OutsideService(o.Name), http.StatusNotFound, http.StatusConflict, http.StatusGone, http.StatusPreconditionFailed))
	}
	for _, f := range c.Documents {
		f.Use(meter.Transport(connect.DocumentService+f.Name, http.StatusNotFound))
	}
	if c.Music != nil {
		// A speaker can be gone or busy.
		c.Music.Use(meter.Transport(connect.ServiceOf(c.Music), http.StatusBadRequest, http.StatusNotFound, http.StatusConflict))
	}
	for _, m := range c.Mail {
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
	out := []server.Service{{ID: "model", Name: "Model", For: "Daisy's answers and the cleanup", On: true, Detail: strings.TrimPrefix(modelHost+" · "+models, " · "), Guide: guides + "configuration.md",
		Dashboard: modelRoot}} // a router has its own page there
	links := asst.Connected()
	feeds := links.Calendars.Names()
	for _, name := range feeds {
		out = append(out, server.Service{ID: connect.FeedService + name, Name: "Calendar " + name, For: "reading your calendar", On: true, Guide: guides + "calendars.md"})
	}
	if len(feeds) == 0 {
		out = append(out, server.Service{ID: "calendar", Name: "Calendar links", For: "reading your calendars", Where: addCalendar, Guide: guides + "calendars.md#connect-your-calendars"})
	}
	crawl := asst.Web.FirecrawlURL != ""
	if !crawl {
		out = append(out, server.Service{ID: "pages", Name: "Built-in page reader", For: "reading web pages", On: true, Uncounted: true})
	}
	out = append(append(out, outsideServices(links.Outside)...), mailServices(links.Mail)...)
	for _, f := range links.Documents {
		out = append(out, server.Service{ID: connect.DocumentService + f.Name, Name: "Folder " + f.Name, For: "finding your files", On: true, Guide: guides + "connections.md#documents"})
	}
	return append(out,
		server.Service{ID: "brave", Name: "Brave", Logo: "brave", For: "searching the web, and the courier of a parcel that nothing else follows", On: asst.Web.CanSearch(),
			Dashboard: "https://api-dashboard.search.brave.com/", Setting: "TUESDAISY_BRAVE_API_KEY", Guide: guides + "connections.md#web", Website: "https://brave.com/search/api/"},
		server.Service{ID: "firecrawl", Name: "Firecrawl", Logo: "firecrawl", For: "reading web pages", On: crawl, Detail: crawlHost, Setting: "TUESDAISY_FIRECRAWL_URL",
			Guide: guides + "connections.md#web", Website: "https://docs.firecrawl.dev/contributing/self-host"},
		parseService(asst.Parser != nil),
		dataService(asst.Data),
		server.Service{ID: server.FlightService, Name: "FlightByte", Logo: "flightbyte", For: "flight delays and gates", On: asst.Flights != nil,
			Dashboard: "https://app.flightbyte.dev/plan", Setting: "TUESDAISY_FLIGHTBYTE_KEY", Guide: guides + "connections.md#flights", Website: "https://flightbyte.dev/"},
		server.Service{ID: "ship24", Name: "Ship24", For: "following your parcels", On: asst.Parcels.Has("ship24"),
			Dashboard: "https://dashboard.ship24.com/", Setting: "TUESDAISY_SHIP24_KEY", Guide: guides + "connections.md#parcels", Website: "https://www.ship24.com/tracking-api"},
		server.Service{ID: "packy", Name: "Packy", Logo: "packy", For: "following your parcels, if Ship24 does not", On: asst.Parcels.Has("packy"),
			Dashboard: "https://lk.parceltracking.app/", Setting: "TUESDAISY_PACKY_KEY", Guide: guides + "connections.md#parcels", Website: "https://packyapp.com/tracking-api"},
		server.Service{ID: "transitous", Name: "Transitous", Logo: "transitous", For: "finding trains", On: asst.Trains != nil, Setting: "TUESDAISY_TRAINS",
			Guide: guides + "connections.md#trains", Website: "https://transitous.org/"},
		server.Service{ID: "applemaps", Name: "Apple Maps", Logo: "apple-maps.png", For: "importing places and guides, when you ask for it", On: true, Guide: guides + "using-daisy.md#import-from-apple-maps", Website: "https://maps.apple.com/"},
		server.Service{ID: "photon", Name: "Photon", Logo: "photon.png", For: "finding places on the map, when you tap Find, Daisy adds one, you have a trip or tell where you are", On: true, Guide: guides + "using-daisy.md#places", Website: "https://photon.komoot.io/"},
		server.Service{ID: "home", Name: "Home Assistant", Logo: "home-assistant", For: "whether you sleep and are at home", On: asst.Home != nil, Detail: homeHost,
			Dashboard: homeRoot, Setting: "TUESDAISY_HOME_ASSISTANT_URL", Guide: guides + "connections.md#home-assistant", Website: "https://www.home-assistant.io/"},
		musicService(music.Has(links.Music, music.AssistantName)),
		plexService(music.Has(links.Music, music.PlexName)),
		server.Service{ID: server.PushService, Name: "Notifications", For: "messages to your devices", Guide: guides + "getting-started.md#turn-on-notifications"},
		server.Service{ID: "tailscale", Name: "Tailscale", Logo: "tailscale", For: "reaching Daisy from your devices", On: tailscale != "", Detail: tailscale,
			Dashboard: "https://login.tailscale.com/admin/machines", Setting: "TUESDAISY_TAILSCALE", Uncounted: true,
			Guide: guides + "getting-started.md#use-it-from-your-phone", Website: "https://tailscale.com/"})
}

package main

import (
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"tuesdaisy/internal/assistant"
	"tuesdaisy/internal/server"
	"tuesdaisy/internal/store"
	"tuesdaisy/internal/usage"
)

const feedService = "calendar " // and the name of the feed

// count has the requests of every service counted.
func count(asst *assistant.Assistant, db *store.Store) *usage.Meter {
	meter := &usage.Meter{Store: db, Now: time.Now}
	asst.Calendars.Use(func(name string) http.RoundTripper { return meter.Transport(feedService + name) })
	// An event that is gone or has changed, and a flight that is not known yet.
	asst.Google.Use(meter.Transport("google", http.StatusNotFound, http.StatusConflict, http.StatusGone, http.StatusPreconditionFailed))
	asst.Flights.Use(meter.Transport(server.FlightService, http.StatusNotFound))
	asst.Trains.Use(meter.Transport("transitous"))
	asst.Home.Use(meter.Transport("home"))
	asst.Web.BraveTransport, asst.Web.FirecrawlTransport = meter.Transport("brave"), meter.Transport("firecrawl")
	return meter
}

// place is the scheme and host of an address. The rest can hold a secret.
func place(address string) (root, host string) {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", ""
	}
	return u.Scheme + "://" + u.Host, u.Host
}

// services lists what can be set up, for the page. It holds no secrets.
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
	feeds := asst.Calendars.Names()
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
	return append(out,
		server.Service{ID: "google", Name: "Google Calendar", For: "writing to your calendar", On: asst.Google != nil,
			Dashboard: "https://console.cloud.google.com/apis/dashboard", Setting: "TUESDAISY_GOOGLE_CALENDAR"},
		server.Service{ID: "brave", Name: "Brave", For: "searching the web", On: asst.Web.CanSearch(),
			Dashboard: "https://api-dashboard.search.brave.com/", Setting: "TUESDAISY_BRAVE_API_KEY"},
		server.Service{ID: "firecrawl", Name: "Firecrawl", For: "reading web pages", On: crawl, Detail: crawlHost, Setting: "TUESDAISY_FIRECRAWL_URL"},
		server.Service{ID: server.FlightService, Name: "FlightByte", For: "flight delays and gates", On: asst.Flights != nil,
			Dashboard: "https://app.flightbyte.dev/plan", Setting: "TUESDAISY_FLIGHTBYTE_KEY"},
		server.Service{ID: "transitous", Name: "Transitous", For: "finding trains", On: asst.Trains != nil, Setting: "TUESDAISY_TRAINS"},
		server.Service{ID: "home", Name: "Home Assistant", For: "whether you sleep and are at home", On: asst.Home != nil, Detail: homeHost,
			Dashboard: homeRoot, Setting: "TUESDAISY_HOME_ASSISTANT_URL"},
		server.Service{ID: server.PushService, Name: "Notifications", For: "messages to your devices"},
		server.Service{ID: "tailscale", Name: "Tailscale", For: "reaching Daisy from your devices", On: tailscale != "", Detail: tailscale,
			Dashboard: "https://login.tailscale.com/admin/machines", Setting: "TUESDAISY_TAILSCALE", Uncounted: true})
}

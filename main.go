// Command tuesdaisy is a personal assistant that keeps one ongoing conversation.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // containers and Windows may not have time zones

	"tuesdaisy/internal/alexandria"
	"tuesdaisy/internal/applemaps"
	"tuesdaisy/internal/archive"
	"tuesdaisy/internal/assistant"
	"tuesdaisy/internal/config"
	"tuesdaisy/internal/connect"
	"tuesdaisy/internal/flights"
	"tuesdaisy/internal/home"
	"tuesdaisy/internal/model"
	"tuesdaisy/internal/places"
	"tuesdaisy/internal/push"
	"tuesdaisy/internal/secrets"
	"tuesdaisy/internal/server"
	"tuesdaisy/internal/store"
	"tuesdaisy/internal/tailnet"
	"tuesdaisy/internal/trains"
	"tuesdaisy/internal/usage"
	"tuesdaisy/internal/vault"
	"tuesdaisy/internal/web"
)

const usageText = `usage:
  tuesdaisy [serve]                  run the API and web page
  tuesdaisy backup                   make a backup now
  tuesdaisy restore FILE             restore a backup into an empty log
  tuesdaisy restore -id ID FILE      restore one message or note from a backup`

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

// dataDir is where everything is kept. Data from when this was called Funes is
// moved there first.
func dataDir() (string, error) {
	if dir := os.Getenv("TUESDAISY_DATA"); dir != "" {
		return filepath.Abs(dir)
	}
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".local", "share")
	}
	dir := filepath.Join(base, "tuesdaisy")
	return dir, adopt(filepath.Join(base, "funes"), dir)
}

// adopt renames the old data folder, unless there is none or a new one exists.
func adopt(old, dir string) error {
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	db := filepath.Join(old, "data.db")
	if _, err := os.Stat(db); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if err := store.Unused(db); err != nil {
		return fmt.Errorf("cannot move %s to %s; stop the running Funes first: %w", old, dir, err)
	}
	if err := os.Rename(old, dir); err != nil {
		return err
	}
	log.Printf("moved %s to %s", old, dir)
	return nil
}

func run(args []string) (err error) {
	command := "serve"
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	id := flags.String("id", "", "restore only this message or note")
	if err := flags.Parse(args); err != nil {
		return err
	}
	switch {
	case command == "restore" && flags.NArg() == 1:
	case (command == "serve" || command == "backup") && flags.NArg() == 0:
	default:
		return errors.New(usageText)
	}

	dir, err := dataDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	db, err := store.Open(filepath.Join(dir, "data.db"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	arch := &archive.Archive{
		Store:   db,
		Dir:     env("TUESDAISY_BACKUP_DIR", filepath.Join(dir, "backups")),
		Journal: filepath.Join(dir, "forget.jsonl"),
	}
	if err := arch.ApplyJournal(); err != nil {
		log.Print(err)
	}

	switch command {
	case "backup":
		path, err := arch.Backup(time.Now())
		if err == nil && path == "" {
			path = "nothing to back up"
		}
		fmt.Println(path)
		return err
	case "restore":
		if *id != "" {
			added, err := arch.RestoreOne(flags.Arg(0), *id)
			if err != nil {
				return err
			}
			if !added {
				fmt.Println("already there")
				return nil
			}
			fmt.Println("restored 1 item")
			return nil
		}
		snap, err := arch.Restore(flags.Arg(0))
		if err != nil {
			return err
		}
		fmt.Printf("restored %d messages, %d notes and %d events\n", len(snap.Messages), len(snap.Notes), len(snap.Events))
		return nil
	}
	return serve(db, arch)
}

// keyFile is where the key to the user's connections is kept, or "" if there is no
// place for it.
func keyFile() (string, error) {
	path := os.Getenv("TUESDAISY_KEY_FILE")
	if path == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return "", nil // the page says so
		}
		return filepath.Join(dir, "tuesdaisy", "connections.key"), nil
	}
	// No shell has seen a path that comes from a service file or from devenv.
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		return filepath.Join(home, rest), err
	}
	return filepath.Abs(path)
}

// unused lists old settings that do nothing any more.
func unused(file config.File) []string {
	out := file.Unused
	for _, name := range []string{"CALENDAR_URL", "GOOGLE_CALENDAR", "GOOGLE_KEY"} {
		if name = "TUESDAISY_" + name; os.Getenv(name) != "" {
			out = append(out, name)
		}
	}
	return out
}

// manage has the connections that the user makes on the page, kept in dir.
func manage(asst *assistant.Assistant, meter *usage.Meter, dir string) (*connect.Manager, error) {
	key, err := keyFile()
	if err != nil {
		return nil, fmt.Errorf("TUESDAISY_KEY_FILE: %w", err)
	}
	file, err := config.Read(os.Getenv("TUESDAISY_CONFIG"), os.Getenv)
	if err != nil {
		return nil, fmt.Errorf("TUESDAISY_CONFIG: %w", err)
	}
	m := &connect.Manager{File: &vault.File{Path: filepath.Join(dir, "connections.json.age"), Key: key}, Assistant: asst, Secrets: asst.Secrets,
		Count: func(c assistant.Connections) { countConnections(meter, c) }, Worked: func(service string) { meter.Note(service, "") }}
	if old := unused(file); len(old) > 0 {
		log.Printf("not used any more: %s; connect calendars and mail on the page, under Connections, and delete these", strings.Join(old, ", "))
	}
	m.Open()
	return m, nil
}

// library is where data for the user's questions comes from, or nil.
func library() (*alexandria.Client, error) {
	file, err := config.Read(os.Getenv("TUESDAISY_CONFIG"), os.Getenv)
	if err != nil {
		return nil, fmt.Errorf("TUESDAISY_CONFIG: %w", err)
	}
	set := file.Alexandria
	if set == nil {
		return nil, nil
	}
	client := alexandria.New(set.Key, "")
	client.Block, client.AskAbove, client.Daily, client.Monthly = set.Block, *set.Ask, *set.Daily, *set.Monthly
	return client, nil
}

// models are the one that answers and the one that tidies up.
func models() (chat, tidy *model.Client, err error) {
	set := func(name, effort string) (*model.Client, error) {
		c := &model.Client{URL: os.Getenv("TUESDAISY_MODEL_URL"), Model: name, Key: os.Getenv("TUESDAISY_API_KEY"), Effort: os.Getenv(effort)}
		if err := model.CheckEffort(c.Effort); err != nil {
			return nil, fmt.Errorf("%s %w", effort, err)
		}
		return c, nil
	}
	name := os.Getenv("TUESDAISY_MODEL")
	if os.Getenv("TUESDAISY_MODEL_URL") == "" || name == "" {
		return nil, nil, errors.New("set TUESDAISY_MODEL_URL (ending in /v1) and TUESDAISY_MODEL")
	}
	if chat, err = set(name, "TUESDAISY_EFFORT"); err != nil {
		return nil, nil, err
	}
	tidy, err = set(env("TUESDAISY_CLEANUP_MODEL", name), "TUESDAISY_CLEANUP_EFFORT")
	return chat, tidy, err
}

// ownSecrets are what the program was given to get into things, besides what is
// connected on the page.
func ownSecrets() (*secrets.Scanner, error) {
	file, err := config.Read(os.Getenv("TUESDAISY_CONFIG"), os.Getenv)
	if err != nil {
		return nil, fmt.Errorf("TUESDAISY_CONFIG: %w", err)
	}
	var out []string
	for _, name := range []string{"TUESDAISY_API_KEY", "TUESDAISY_BRAVE_API_KEY", "BRAVE_API_KEY", "TUESDAISY_FLIGHTBYTE_KEY", "TUESDAISY_HOME_ASSISTANT_TOKEN"} {
		out = append(out, os.Getenv(name))
	}
	if file.Alexandria != nil {
		out = append(out, file.Alexandria.Key)
	}
	return secrets.New(out...), nil
}

// tidyAt reads when to tidy up: a number of tokens or a share of the window.
func tidyAt(text string) (float64, error) {
	if text == "" {
		return assistant.UsualTidyAt, nil
	}
	at, err := strconv.ParseFloat(text, 64)
	if err != nil || !(at > 0) || (at > assistant.MaxTidyAt && at < 10_000) || at > 1e9 {
		return 0, fmt.Errorf("must be a share of the model's window up to %g, or at least 10000 tokens, not %q", assistant.MaxTidyAt, text)
	}
	return at, nil
}

// newAssistant sets the assistant up from the environment.
func newAssistant(db *store.Store, arch *archive.Archive) (*assistant.Assistant, *usage.Meter, error) {
	client, tidy, err := models()
	if err != nil {
		return nil, nil, err
	}
	own, err := ownSecrets()
	if err != nil {
		return nil, nil, err
	}
	client.Secrets, tidy.Secrets = own, own
	at, err := tidyAt(os.Getenv("TUESDAISY_TIDY_AT"))
	if err != nil {
		return nil, nil, fmt.Errorf("TUESDAISY_TIDY_AT: %w", err)
	}
	hass, err := home.New(os.Getenv("TUESDAISY_HOME_ASSISTANT_URL"), os.Getenv("TUESDAISY_HOME_ASSISTANT_TOKEN"),
		os.Getenv("TUESDAISY_HOME_ASSISTANT_SLEEP"), os.Getenv("TUESDAISY_HOME_ASSISTANT_PERSON"))
	if err != nil {
		return nil, nil, fmt.Errorf("TUESDAISY_HOME_ASSISTANT_*: %w", err)
	}
	data, err := library()
	if err != nil {
		return nil, nil, err
	}
	rail, err := trains.New(os.Getenv("TUESDAISY_TRAINS"), "")
	if err != nil {
		return nil, nil, fmt.Errorf("TUESDAISY_TRAINS: %w", err)
	}
	asst := &assistant.Assistant{Store: db, Archive: arch, Chat: client, Tidy: tidy, TidyAt: at, Window: client.Window, Now: time.Now,
		Secrets: own,
		Web:     &web.Client{BraveKey: env("TUESDAISY_BRAVE_API_KEY", os.Getenv("BRAVE_API_KEY")), FirecrawlURL: os.Getenv("TUESDAISY_FIRECRAWL_URL")},
		Data:    data,
		Trains:  rail,
		Places:  places.New(""),
		Apple:   applemaps.New(),
		Flights: flights.New(os.Getenv("TUESDAISY_FLIGHTBYTE_KEY"), ""),
		Home:    hass}
	if err := asst.LoadZone(); err != nil {
		log.Printf("time zone: %v", err) // the page tells it again
	}
	asst.Now = func() time.Time { return time.Now().In(asst.Zone()) }
	// One session per day of the user's, so a router can tell them apart.
	client.Session = func() string { return "tuesdaisy-" + assistant.Today(asst.Now()) }
	tidy.Session = client.Session
	meter := count(asst, db)
	client.Transport = meter.Transport("model")
	tidy.Transport = client.Transport
	return asst, meter, nil
}

// addresses are those without sign-in. Unless the user has chosen some there is
// one on this machine, but not once Tailscale has worked: then that is the way in,
// also while it is down.
func addresses(chosen, tailscale string, joined bool) []string {
	switch {
	case chosen != "":
		return strings.Split(chosen, ",")
	case tailscale != "" && joined:
		return nil
	}
	return []string{"127.0.0.1:8484"}
}

func listen(srv *http.Server, addresses []string, tailscale bool, failed chan<- error) error {
	if len(addresses) == 0 {
		log.Print("reachable over Tailscale only; set TUESDAISY_LISTEN for a local address")
	}
	for _, addr := range addresses {
		l, err := net.Listen("tcp", strings.TrimSpace(addr))
		if err != nil {
			return err
		}
		log.Printf("listening on http://%s", l.Addr())
		if at, ok := l.Addr().(*net.TCPAddr); ok && tailscale && !at.IP.IsLoopback() {
			log.Printf("warning: anyone who can reach %s gets in without signing in", l.Addr())
		}
		go func() {
			if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
				failed <- err
			}
		}()
	}
	return nil
}

// closeLocal takes away the address that was there to get started.
func closeLocal(srv *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("closing the local address: %v", err)
	}
}

const (
	firstRetry = time.Minute
	lastRetry  = 10 * time.Minute
)

// join serves on the tailnet and tries again if that fails, until ctx ends. Then
// leave ends what is still going on there.
func join(ctx context.Context, name, dir string, handler http.Handler, joined func()) (leave func(context.Context) error) {
	signedIn := &http.Server{ReadHeaderTimeout: 10 * time.Second}
	// Whose assistant a caller gets. There is one, the owner's.
	pick := func(c tailnet.Caller) http.Handler {
		if c.Owner {
			return handler
		}
		return nil
	}
	var node *tailnet.Node
	var done sync.WaitGroup
	done.Go(func() {
		for pause := firstRetry; ; pause = min(2*pause, lastRetry) {
			node = tailnet.New(name, dir)
			node.Joined = func() {
				pause = firstRetry
				joined()
			}
			err := node.Serve(ctx, signedIn, pick)
			if err == nil {
				return
			}
			log.Printf("tailscale: %v; trying again in %s", errors.Join(err, node.Close()), pause)
			node = nil
			select {
			case <-ctx.Done():
				return
			case <-time.After(pause):
			}
		}
	})
	return func(ctx context.Context) error {
		err := signedIn.Shutdown(ctx)
		done.Wait()
		if node != nil {
			err = errors.Join(err, node.Close())
		}
		return err
	}
}

func serve(db *store.Store, arch *archive.Archive) error {
	asst, meter, err := newAssistant(db, arch)
	if err != nil {
		return err
	}
	links, err := manage(asst, meter, filepath.Dir(arch.Journal))
	if err != nil {
		return err
	}
	sender, err := push.New(filepath.Join(filepath.Dir(arch.Journal), "push-keys.json"),
		env("TUESDAISY_PUSH_CONTACT", "assistant@example.com"), db)
	if err != nil {
		return err
	}
	sender.Client = &http.Client{Transport: meter.Transport(server.PushService, http.StatusNotFound, http.StatusGone)}
	asst.Notify = func(ctx context.Context, text string) {
		if err := sender.Send(ctx, "Daisy", text); err != nil {
			log.Printf("notify: %v", err)
		}
	}
	handler, err := (&server.Server{Store: db, Archive: arch, Assistant: asst, Push: sender, Connections: links,
		Services: func() []server.Service { return services(asst) }}).Handler()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	name, login := os.Getenv("TUESDAISY_TAILSCALE"), filepath.Join(filepath.Dir(arch.Journal), "tailscale")
	open := handler
	if name != "" {
		open = server.LocalOnly(handler)
	}
	srv := &http.Server{Handler: open, ReadHeaderTimeout: 10 * time.Second}
	failed := make(chan error, 1)
	chosen := os.Getenv("TUESDAISY_LISTEN")
	if err := listen(srv, addresses(chosen, name, tailnet.JoinedBefore(login)), name != "", failed); err != nil {
		return errors.Join(err, srv.Close())
	}
	leave := func(context.Context) error { return nil }
	if name != "" {
		leave = join(ctx, name, login, handler, func() {
			if chosen == "" {
				go closeLocal(srv)
			}
		})
	}

	asst.Timers(ctx)
	asst.Listen(ctx)
	asst.Track(ctx)
	asst.Watch(ctx)
	tick := time.NewTicker(10 * time.Minute)
	defer tick.Stop()
	for {
		asst.Tick(ctx)
		select {
		case <-tick.C:
		case err := <-failed:
			return errors.Join(err, srv.Close())
		case <-ctx.Done():
			shutdown, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			err := errors.Join(srv.Shutdown(shutdown), leave(shutdown))
			asst.Wait()
			return err
		}
	}
}

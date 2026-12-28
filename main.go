// Command funes is a personal assistant that keeps one ongoing conversation.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"funes/internal/archive"
	"funes/internal/assistant"
	"funes/internal/calendar"
	"funes/internal/model"
	"funes/internal/push"
	"funes/internal/server"
	"funes/internal/store"
	"funes/internal/web"
)

const usage = `usage:
  funes [serve]                  run the API and web page
  funes backup                   make a backup now
  funes restore FILE             restore a backup into an empty log
  funes restore -id ID FILE      restore one message or note from a backup`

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

func dataDir() (string, error) {
	if dir := os.Getenv("FUNES_DATA"); dir != "" {
		return filepath.Abs(dir)
	}
	if dir := os.Getenv("XDG_DATA_HOME"); dir != "" {
		return filepath.Join(dir, "funes"), nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "funes"), err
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
		return errors.New(usage)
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
		Dir:     env("FUNES_BACKUP_DIR", filepath.Join(dir, "backups")),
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

func serve(db *store.Store, arch *archive.Archive) error {
	client := &model.Client{URL: os.Getenv("FUNES_MODEL_URL"), Model: os.Getenv("FUNES_MODEL"), Key: os.Getenv("FUNES_API_KEY"),
		// One session per day of the user's, so a router can tell them apart.
		Session: func() string { return "funes-" + assistant.Today(time.Now()) }}
	if client.URL == "" || client.Model == "" {
		return errors.New("set FUNES_MODEL_URL (ending in /v1) and FUNES_MODEL")
	}
	chars, err := strconv.Atoi(env("FUNES_CONTEXT_CHARS", "60000"))
	if err != nil {
		return fmt.Errorf("FUNES_CONTEXT_CHARS: %w", err)
	}
	tidy := *client
	tidy.Model = env("FUNES_CLEANUP_MODEL", client.Model)
	asst := &assistant.Assistant{Store: db, Archive: arch, Chat: client, Tidy: &tidy, ContextChars: chars, Now: time.Now,
		Calendars: calendar.NewFeeds(os.Getenv("FUNES_CALENDAR_URL")),
		Web:       &web.Client{BraveKey: env("FUNES_BRAVE_API_KEY", os.Getenv("BRAVE_API_KEY")), FirecrawlURL: os.Getenv("FUNES_FIRECRAWL_URL")}}
	sender, err := push.New(filepath.Join(filepath.Dir(arch.Journal), "push-keys.json"),
		env("FUNES_PUSH_CONTACT", "assistant@example.com"), db)
	if err != nil {
		return err
	}
	asst.Notify = func(ctx context.Context, text string) {
		if err := sender.Send(ctx, "Funes", text); err != nil {
			log.Printf("notify: %v", err)
		}
	}
	handler, err := (&server.Server{Store: db, Archive: arch, Assistant: asst, Push: sender}).Handler()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	failed := make(chan error, 1)
	for addr := range strings.SplitSeq(env("FUNES_LISTEN", "127.0.0.1:8484"), ",") {
		l, err := net.Listen("tcp", strings.TrimSpace(addr))
		if err != nil {
			return errors.Join(err, srv.Close())
		}
		log.Printf("listening on http://%s", l.Addr())
		go func() {
			if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
				failed <- err
			}
		}()
	}

	asst.Timers(ctx)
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
			err := srv.Shutdown(shutdown)
			asst.Wait()
			return err
		}
	}
}

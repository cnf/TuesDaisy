package assistant

import (
	"context"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"tuesdaisy/internal/store"
)

const (
	signalPeriod = time.Minute
	shortBreak   = time.Hour // awake for no longer than this is part of the night
)

// Listen reads the signals until ctx ends. Wait returns once it has stopped.
func (a *Assistant) Listen(ctx context.Context) {
	if a.Home == nil {
		return
	}
	a.bg.Go(func() {
		tick := time.NewTicker(signalPeriod)
		defer tick.Stop()
		for {
			a.readSignals(ctx)
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	})
}

func (a *Assistant) readSignals(ctx context.Context) {
	found, err := a.Home.Read(ctx)
	if ctx.Err() != nil {
		return
	}
	// A laptop is often away from home; say so once, not every minute.
	if was := a.homeLost.Swap(err != nil); err != nil && !was {
		log.Printf("home assistant: %v", err)
	} else if err == nil && was {
		log.Print("home assistant: reachable again")
	}
	now := a.Now()
	for _, s := range found {
		s.ID = store.NewID("s")
		if s.At.IsZero() || s.At.After(now) {
			s.At = now
		}
		if _, err := a.Store.AddSignal(s); err != nil {
			log.Printf("signal: %v", err)
		}
	}
}

// signalLines tells the model how things are now, by what is still being read.
func (a *Assistant) signalLines() (string, error) {
	last, err := a.Store.LastSignals()
	if err != nil {
		return "", err
	}
	sources := a.Home.Sources()
	var b strings.Builder
	for _, s := range last {
		if slices.Contains(sources, s.Source) {
			b.WriteString("- " + s.Name + " since " + s.At.In(a.Now().Location()).Format(stamp) + " (" + s.Source + ")\n")
		}
	}
	if b.Len() == 0 {
		return "", nil
	}
	if a.homeLost.Load() {
		b.WriteString("- Home Assistant cannot be reached now, so this may be out of date.\n")
	}
	return "What the user's home reports about them:\n" + b.String(), nil
}

// rest is the sleep that one source has seen.
type rest struct {
	start, up time.Time
	asleep    bool
}

func (r *rest) take(s store.Signal) {
	if s.Name == store.Awake {
		r.up, r.asleep = s.At, false
		return
	}
	if r.start.IsZero() || s.At.Sub(r.up) > shortBreak {
		r.start = s.At
	}
	r.asleep = true
}

// woke is when the user got up after a real sleep, at from or later. It is zero
// if they have not, or went back to bed.
func woke(signals []store.Signal, from time.Time) (first time.Time) {
	rests := map[string]*rest{}
	for _, s := range signals {
		if s.Name != store.Asleep && s.Name != store.Awake {
			continue
		}
		if rests[s.Source] == nil {
			rests[s.Source] = &rest{}
		}
		rests[s.Source].take(s)
	}
	for _, r := range rests {
		if r.asleep || r.start.IsZero() || r.up.Sub(r.start) < someSleep || r.up.Before(from) {
			continue
		}
		if first.IsZero() || r.up.Before(first) {
			first = r.up
		}
	}
	return first
}

// justToBed reports whether the newest word on sleep is that the user went to
// bed, too short ago to have slept.
func justToBed(signals []store.Signal, now time.Time) bool {
	for _, s := range slices.Backward(signals) {
		if s.Name == store.Asleep || s.Name == store.Awake {
			return s.Name == store.Asleep && now.Sub(s.At) < someSleep
		}
	}
	return false
}

// nightSignals are those that matter to the brief at a time.
func (a *Assistant) nightSignals(brief time.Time) ([]store.Signal, error) {
	return a.Store.Signals(brief.Add(-oddHours).AddDate(0, 0, -1))
}

// comes is when the brief that is set for a time is sent: some minutes after the
// user got up, and at that time at the latest.
func (a *Assistant) comes(brief, now time.Time) (time.Time, error) {
	signals, err := a.nightSignals(brief)
	if err != nil {
		return brief, err
	}
	up := woke(signals, brief.Add(-oddHours))
	if up.IsZero() {
		return brief, nil
	}
	current, _, err := a.settings(now)
	if err != nil {
		return brief, err
	}
	minutes, err := strconv.Atoi(current[wakeDelay])
	if at := up.Add(time.Duration(minutes) * time.Minute); at.Before(brief) {
		return at.In(brief.Location()), err
	}
	return brief, err
}

// morning judges a message that comes in now by the signals, and without a clear
// one by the hour.
func (a *Assistant) morning(now time.Time) (dawn, error) {
	at, err := a.nextBrief(now)
	if err != nil || at.IsZero() || now.Before(at.Add(-oddHours)) {
		return dawn{at: at}, err
	}
	signals, err := a.nightSignals(at)
	if err != nil {
		return dawn{}, err
	}
	if !woke(signals, at.Add(-oddHours)).IsZero() {
		return dawn{at: at, brief: true, text: wroteFirst + briefTask + "\n"}, nil
	}
	if now.Before(at) && justToBed(signals, now) {
		return dawn{at: at}, nil
	}
	return a.dawn(now)
}

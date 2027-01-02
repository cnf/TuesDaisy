package parcels

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"
)

const (
	usageFresh = time.Minute // Ship24 takes five questions a minute
	usageWait  = 5 * time.Second
)

// Usage is how much of a plan is used.
type Usage struct {
	Used  int
	Limit int       // 0 if there is none
	Until time.Time // when it starts again, if known
}

// metered is a service that tells how much of its plan is used.
type metered interface {
	usage(ctx context.Context) (Usage, error)
}

// charging is a service that does not, but says when it charges for a parcel.
type charging interface {
	onCharge(tell func())
}

// ErrNoUsage means that the service does not tell how much is used.
var ErrNoUsage = errors.New("it does not tell how much is used")

type usageSeen struct {
	usage Usage
	err   error
	at    time.Time
}

// Usage asks a service how much of its plan is used, at most once a minute.
func (c *Client) Usage(ctx context.Context, id string) (Usage, error) {
	c.usageMu.Lock()
	defer c.usageMu.Unlock()
	if old, ok := c.seen[id]; ok && time.Since(old.at) < usageFresh {
		return old.usage, old.err
	}
	for _, s := range c.services {
		m, ok := s.(metered)
		if s.id() != id || !ok {
			continue
		}
		ctx, cancel := context.WithTimeout(ctx, usageWait)
		defer cancel()
		got, err := m.usage(ctx)
		c.seen[id] = usageSeen{got, err, time.Now()}
		return got, err
	}
	return Usage{}, ErrNoUsage
}

// Counts reports whether a service has a plan that counts parcels.
func (c *Client) Counts(id string) bool {
	return c != nil && slices.ContainsFunc(c.services, func(s Service) bool { return s.id() == id && follows(s) })
}

// OnCharge has tell called for each parcel charged by a service that does not
// keep count for us. It must not be set while parcels are being added.
func (c *Client) OnCharge(tell func(id string)) {
	for _, s := range c.services {
		if one, ok := s.(charging); ok {
			one.onCharge(func() { tell(s.id()) })
		}
	}
}

func (s *ship24) usage(ctx context.Context) (Usage, error) {
	var got struct {
		Data struct {
			Quotas []struct {
				Plan struct {
					Type string `json:"type"`
				} `json:"plan"`
				Period struct {
					End time.Time `json:"end"`
				} `json:"period"`
				Quota struct {
					Limit int `json:"limit"` // null if there is none
					Used  int `json:"used"`
				} `json:"quota"`
			} `json:"quotas"`
		} `json:"data"`
	}
	status, err := s.call(ctx, http.MethodGet, "/quotas", nil, &got)
	if err != nil {
		return Usage{}, err
	}
	if err := ship24Refusal(status); err != nil {
		return Usage{}, err
	}
	for _, q := range got.Data.Quotas {
		if q.Plan.Type == "per-shipment" {
			return Usage{Used: q.Quota.Used, Limit: q.Quota.Limit, Until: q.Period.End}, nil
		}
	}
	return Usage{}, errors.New("it names no plan for parcels")
}

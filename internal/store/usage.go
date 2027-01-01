package store

import (
	"database/sql"
	"errors"
	"time"
)

// UsageDays is how long the number of requests per day is kept.
const UsageDays = 400

// Usage is how much a service was asked, and how that last went.
type Usage struct {
	Today, Month int
	Failed       int       // of this month
	OK, Bad      time.Time // when it last went well and wrong
	Problem      string    // what went wrong then
}

// CountRequest counts one request to a service. It keeps nothing of what was
// asked, and is not in backups. A request that is neither ok nor has a problem
// was given up.
func (s *Store) CountRequest(service string, at time.Time, ok bool, problem string) error {
	return s.transaction(func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM request_days WHERE day < ?", at.AddDate(0, 0, -UsageDays).Format(time.DateOnly)); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO request_days (service, day, requests, failed) VALUES (?, ?, 1, ?) ON CONFLICT (service, day) DO UPDATE SET requests = requests + 1, failed = failed + excluded.failed",
			service, at.Format(time.DateOnly), problem != ""); err != nil {
			return err
		}
		if ok {
			_, err := tx.Exec("INSERT INTO request_last (service, ok) VALUES (?, ?) ON CONFLICT (service) DO UPDATE SET ok = excluded.ok", service, millis(at))
			return err
		}
		if problem == "" {
			return nil
		}
		_, err := tx.Exec("INSERT INTO request_last (service, bad, problem) VALUES (?, ?, ?) ON CONFLICT (service) DO UPDATE SET bad = excluded.bad, problem = excluded.problem", service, millis(at), problem)
		return err
	})
}

// Usage returns the counts by service, and the first day that was counted.
func (s *Store) Usage(now time.Time) (out map[string]Usage, since string, err error) {
	if err := s.db.QueryRow("SELECT COALESCE(MIN(day), '') FROM request_days").Scan(&since); err != nil {
		return nil, "", err
	}
	today := now.Format(time.DateOnly)
	rows, err := s.db.Query(`SELECT d.service, SUM(CASE WHEN d.day = ? THEN d.requests ELSE 0 END),
		SUM(CASE WHEN d.day >= ? THEN d.requests ELSE 0 END), SUM(CASE WHEN d.day >= ? THEN d.failed ELSE 0 END),
		COALESCE(MAX(l.ok), 0), COALESCE(MAX(l.bad), 0), COALESCE(MAX(l.problem), '')
		FROM request_days d LEFT JOIN request_last l ON l.service = d.service GROUP BY d.service`, today, today[:8]+"01", today[:8]+"01")
	if err != nil {
		return nil, "", err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	out = map[string]Usage{}
	for rows.Next() {
		var service string
		var u Usage
		var ok, bad int64
		if err := rows.Scan(&service, &u.Today, &u.Month, &u.Failed, &ok, &bad, &u.Problem); err != nil {
			return nil, "", err
		}
		u.OK, u.Bad = fromMillis(ok), fromMillis(bad)
		out[service] = u
	}
	return out, since, rows.Err()
}

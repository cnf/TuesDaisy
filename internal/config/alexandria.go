package config

import (
	"errors"
	"fmt"
)

// Alexandria is the library of data providers at Firecrawl. Limits are in
// credits.
type Alexandria struct {
	KeyEnv  string   `toml:"key_env"`
	Block   []string `toml:"block"` // providers
	Ask     *int     `toml:"ask_above"`
	Daily   *int     `toml:"daily_credits"`
	Monthly *int     `toml:"monthly_credits"`

	Key string `toml:"-"` // what the variable holds
}

func (l *Alexandria) check(getenv func(string) string) (err error) {
	for _, one := range []struct {
		name  string
		value **int
		usual int
	}{{"ask_above", &l.Ask, 25}, {"daily_credits", &l.Daily, 200}, {"monthly_credits", &l.Monthly, 1000}} {
		if *one.value == nil {
			*one.value = &one.usual
		}
		if **one.value < 0 {
			return fmt.Errorf("%s cannot be below 0", one.name)
		}
	}
	for _, provider := range l.Block {
		if provider == "" {
			return errors.New("block must name providers")
		}
	}
	l.Key, err = secret("key_env", l.KeyEnv, getenv)
	return err
}

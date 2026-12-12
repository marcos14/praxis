package core

import (
	"errors"
	"strings"
	"sync/atomic"
	"time"
)

// The time zone of the installation: every hour the server writes in words (a wait, a pause, the
// hour of a daily summary and the day it belongs to) is in this zone, never in time.Local, which in
// the container of the controller is UTC. It comes from the settings (Settings.Timezone) at the
// start and at every save; until then the default holds.

// DefaultTimezone is the zone of an installation that never chose one.
const DefaultTimezone = "America/Sao_Paulo"

var zone atomic.Pointer[time.Location]

// LoadZone validates the IANA name of a zone ("America/Sao_Paulo", "UTC"). "Local" is refused: it
// is whatever the server happens to have.
func LoadZone(name string) (*time.Location, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "Local" {
		return nil, errors.New("fuso horário: informe um nome da base IANA, como America/Sao_Paulo")
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, errors.New("fuso horário: " + name + " não é um nome da base IANA; use um como America/Sao_Paulo")
	}
	return loc, nil
}

// SetZone makes loc the zone in use. Safe while other goroutines write texts.
func SetZone(loc *time.Location) {
	if loc != nil {
		zone.Store(loc)
	}
}

// Zone is the zone in use: the one set last, or the default.
func Zone() *time.Location {
	if loc := zone.Load(); loc != nil {
		return loc
	}
	// Loaded on first use, never in an init: cmd/praxis embeds the zone database (time/tzdata),
	// which may be initialized after this package.
	loc, err := time.LoadLocation(DefaultTimezone)
	if err != nil {
		loc = time.UTC
	}
	zone.CompareAndSwap(nil, loc)
	return zone.Load()
}

// InZone is t in the zone of the installation.
func InZone(t time.Time) time.Time { return t.In(Zone()) }

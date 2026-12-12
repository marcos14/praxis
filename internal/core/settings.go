package core

import "errors"

// Settings are the execution limits of the installation, changed in the panel while the
// controller runs. They are kept in the database; the environment only gives the first values.
type Settings struct {
	MaxConcurrent  int `json:"max_concurrent"`  // demands in execution at once, of all products
	MaxVMs         int `json:"max_vms"`         // Windows VMs at once, working or waiting
	ReservePercent int `json:"reserve_percent"` // memory, processor and disk kept free when a VM boots
	// StaleDays is after how many days without activity a failed or paused demand is marked on the
	// board and listed in the daily summary (Stale). Zero, as in the settings saved before it
	// existed: DefaultStaleDays.
	StaleDays int `json:"stale_days"`
	// Timezone is the IANA name of the zone of the hours the server writes (zone.go). Empty, as in
	// the settings saved before it existed: DefaultTimezone.
	Timezone string `json:"timezone"`
}

// DefaultStaleDays is the age of an old stop when the settings do not say.
const DefaultStaleDays = 7

// DefaultSettings are the limits of an installation that never saved its own.
var DefaultSettings = Settings{MaxConcurrent: 4, MaxVMs: 2, ReservePercent: 10, StaleDays: DefaultStaleDays, Timezone: DefaultTimezone}

const SettingsKind, SettingsID = "settings", "limits"

func (s Settings) Validate() error {
	if s.MaxConcurrent < 1 || s.MaxConcurrent > 64 {
		return errors.New("demandas simultâneas: informe de 1 a 64")
	}
	if s.MaxVMs < 1 || s.MaxVMs > 64 {
		return errors.New("VMs Windows simultâneas: informe de 1 a 64")
	}
	if s.ReservePercent < 0 || s.ReservePercent > 50 {
		return errors.New("reserva do servidor: informe de 0 a 50%")
	}
	if s.StaleDays < 0 || s.StaleDays > 90 {
		return errors.New("parada antiga: informe de 1 a 90 dias")
	}
	if s.Timezone != "" {
		if _, err := LoadZone(s.Timezone); err != nil {
			return err
		}
	}
	return nil
}

// Stale is the age, in days, of an old stop in force (DefaultStaleDays when not set).
func (s Settings) Stale() int {
	if s.StaleDays < 1 {
		return DefaultStaleDays
	}
	return s.StaleDays
}

// TZ is the name of the zone in force (DefaultTimezone when not set).
func (s Settings) TZ() string {
	if s.Timezone == "" {
		return DefaultTimezone
	}
	return s.Timezone
}

// ApplyZone makes the zone of s the one in use (zone.go). A name that no longer loads keeps the
// zone of now.
func (s Settings) ApplyZone() {
	if loc, err := LoadZone(s.TZ()); err == nil {
		SetZone(loc)
	}
}

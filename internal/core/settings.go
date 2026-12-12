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
	// The coordinator (decision 41; coordination.go): its mode and its ceilings. Zero, as in the
	// settings saved before it existed: off, and the default ceilings. The mode changes only by
	// PUT /coordinator (coordinator.manage); PUT /settings keeps the saved one.
	CoordinatorMode string `json:"coordinator_mode"`
	// CoordinatorPerDemand is the most coordinations of one demand in one day of the zone.
	CoordinatorPerDemand int `json:"coordinator_per_demand"`
	// CoordinatorPerHour is the most coordinations of the installation in the latest hour.
	CoordinatorPerHour int `json:"coordinator_per_hour"`
	// CoordinatorMinutes is the deadline of one coordination, from the stop.
	CoordinatorMinutes int `json:"coordinator_minutes"`
	// Ladder are the times of the rungs of the questions of the products that set none
	// (question.go). Nil, as in the settings saved before it existed: DefaultLadder. A save that
	// does not send it keeps the saved one.
	Ladder *Ladder `json:"ladder,omitempty"`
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
	if err := ValidateLadder(s.Ladder); err != nil {
		return err
	}
	return s.validCoordinator()
}

// Modes of the coordinator. Off is also the empty mode of settings saved before it existed.
// The mode in which it acts by itself (auto) comes in phase 2 and is refused until then.
const (
	CoordinatorOff    = "off"
	CoordinatorShadow = "shadow"
)

// Default ceilings of the coordinator (docs/COORDENADOR.md 7.2).
const (
	DefaultCoordinatorPerDemand = 10
	DefaultCoordinatorPerHour   = 30
	DefaultCoordinatorMinutes   = 10
)

func (s Settings) validCoordinator() error {
	if s.CoordinatorMode == "auto" {
		return errors.New("modo do coordenador: os valores aceitos são off (desligado) e shadow (modo sombra)")
	}
	if s.CoordinatorMode != "" && s.CoordinatorMode != CoordinatorOff && s.CoordinatorMode != CoordinatorShadow {
		return errors.New("modo do coordenador: use off ou shadow")
	}
	if s.CoordinatorPerDemand < 0 || s.CoordinatorPerDemand > 100 {
		return errors.New("coordenações por demanda por dia: informe de 1 a 100")
	}
	if s.CoordinatorPerHour < 0 || s.CoordinatorPerHour > 1000 {
		return errors.New("coordenações por hora: informe de 1 a 1000")
	}
	if s.CoordinatorMinutes < 0 || s.CoordinatorMinutes > 120 {
		return errors.New("prazo da coordenação: informe de 1 a 120 minutos")
	}
	return nil
}

// Shadow reports whether the coordinator diagnoses the stops (it only recommends).
func (s Settings) Shadow() bool { return s.CoordinatorMode == CoordinatorShadow }

// Mode is the mode of the coordinator in force: off when not set.
func (s Settings) Mode() string {
	if s.CoordinatorMode == "" {
		return CoordinatorOff
	}
	return s.CoordinatorMode
}

// CoordinatorCeilings are the ceilings in force: per demand per day, per hour and the deadline
// in minutes, each its default when not set.
func (s Settings) CoordinatorCeilings() (perDemand, perHour, minutes int) {
	perDemand, perHour, minutes = s.CoordinatorPerDemand, s.CoordinatorPerHour, s.CoordinatorMinutes
	if perDemand < 1 {
		perDemand = DefaultCoordinatorPerDemand
	}
	if perHour < 1 {
		perHour = DefaultCoordinatorPerHour
	}
	if minutes < 1 {
		minutes = DefaultCoordinatorMinutes
	}
	return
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

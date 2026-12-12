package core

import (
	"errors"
	"fmt"
	"time"
)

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
	// The ceilings of the actions the coordinator takes by itself under an authorization (phase 2,
	// docs/COORDENADOR.md 9.6), above the conditions of each one: per demand, in all its life, and per
	// day of the zone in the installation. Zero, as in the settings saved before they existed: the
	// defaults.
	CoordinatorActionsPerDemand int `json:"coordinator_actions_per_demand,omitempty"`
	CoordinatorActionsPerDay    int `json:"coordinator_actions_per_day,omitempty"`
	// Ladder are the times of the rungs of the questions of the products that set none
	// (question.go). Nil, as in the settings saved before it existed: DefaultLadder. A save that
	// does not send it keeps the saved one.
	Ladder *Ladder `json:"ladder,omitempty"`
	// PushEvery is the ceiling of the notifications of one person on the devices, in minutes: at most
	// one alert in it, the questions meanwhile go together in the next (notify.Pusher). Zero, as in
	// the settings saved before it existed: DefaultPushEvery.
	PushEvery int `json:"push_every,omitempty"`
	// PushMorning is the hour (HH:MM, zone of the installation) of the summary of the morning on the
	// devices. Empty, as before it existed: DefaultPushMorning.
	PushMorning string `json:"push_morning,omitempty"`
	// The chat (decision 41, phase 3; chat.go): its limits. Zero, as in the settings saved before it
	// existed: the defaults (ChatLimits). Saved by PUT /coordinator, kept by PUT /settings.
	// ChatPerUser is the most turns of one person in the latest hour; ChatPerHour, of the
	// installation; ChatMinutes, the deadline of one turn; ChatHistoryKiB, how much of the
	// conversation goes in the prompt; ChatRetentionDays, after how long a conversation is deleted.
	ChatPerUser       int `json:"chat_per_user,omitempty"`
	ChatPerHour       int `json:"chat_per_hour,omitempty"`
	ChatMinutes       int `json:"chat_minutes,omitempty"`
	ChatHistoryKiB    int `json:"chat_history_kib,omitempty"`
	ChatRetentionDays int `json:"chat_retention_days,omitempty"`
}

// Defaults of the notifications on the devices (docs/COORDENADOR.md 8.6).
const (
	DefaultPushEvery   = 10
	DefaultPushMorning = "08:00"
)

// PushInterval is the ceiling of notifications per person in force.
func (s Settings) PushInterval() time.Duration {
	if s.PushEvery < 1 {
		return DefaultPushEvery * time.Minute
	}
	return time.Duration(s.PushEvery) * time.Minute
}

// MorningAt is the hour and minute of the summary of the morning in force.
func (s Settings) MorningAt() (hour, minute int) {
	v := s.PushMorning
	if !clock.MatchString(v) {
		v = DefaultPushMorning
	}
	t, _ := time.Parse("15:04", v)
	return t.Hour(), t.Minute()
}

// Morning is the hour of the summary of the morning in force, as HH:MM.
func (s Settings) Morning() string {
	h, m := s.MorningAt()
	return fmt.Sprintf("%02d:%02d", h, m)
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
	// Below 2 minutes the grouping of the questions of a product (2 min) would be the ceiling anyway.
	if s.PushEvery < 0 || s.PushEvery == 1 || s.PushEvery > 240 {
		return errors.New("avisos no aparelho: no máximo um a cada 2 a 240 minutos por pessoa")
	}
	if s.PushMorning != "" && !clock.MatchString(s.PushMorning) {
		return errors.New("resumo da manhã: informe a hora (HH:MM)")
	}
	return s.validCoordinator()
}

// Modes of the coordinator. Off is also the empty mode of settings saved before it existed. In
// auto it diagnoses as in shadow and acts by itself only where an authorization allows (policy.go):
// without one, auto is shadow.
const (
	CoordinatorOff    = "off"
	CoordinatorShadow = "shadow"
	CoordinatorAuto   = "auto"
)

// Default ceilings of the coordinator (docs/COORDENADOR.md 7.2).
const (
	DefaultCoordinatorPerDemand = 10
	DefaultCoordinatorPerHour   = 30
	DefaultCoordinatorMinutes   = 10
	// Of the actions by itself (docs/COORDENADOR.md 9.6).
	DefaultCoordinatorActionsPerDemand = 5
	DefaultCoordinatorActionsPerDay    = 50
)

func (s Settings) validCoordinator() error {
	if s.CoordinatorMode != "" && s.CoordinatorMode != CoordinatorOff && s.CoordinatorMode != CoordinatorShadow && s.CoordinatorMode != CoordinatorAuto {
		return errors.New("modo do coordenador: use off, shadow ou auto")
	}
	if s.CoordinatorActionsPerDemand < 0 || s.CoordinatorActionsPerDemand > 20 {
		return errors.New("ações do coordenador por demanda: informe de 1 a 20")
	}
	if s.CoordinatorActionsPerDay < 0 || s.CoordinatorActionsPerDay > 1000 {
		return errors.New("ações do coordenador por dia: informe de 1 a 1000")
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
	return s.validChat()
}

// Default limits of the chat (docs/COORDENADOR.md 10.6).
const (
	DefaultChatPerUser       = 30
	DefaultChatPerHour       = 120
	DefaultChatMinutes       = 5
	DefaultChatHistoryKiB    = 32
	DefaultChatRetentionDays = 90
)

func (s Settings) validChat() error {
	switch {
	case s.ChatPerUser < 0 || s.ChatPerUser > 1000:
		return errors.New("perguntas por pessoa por hora: informe de 1 a 1000")
	case s.ChatPerHour < 0 || s.ChatPerHour > 10000:
		return errors.New("perguntas da instalação por hora: informe de 1 a 10000")
	case s.ChatMinutes < 0 || s.ChatMinutes > 30:
		return errors.New("prazo de uma resposta: informe de 1 a 30 minutos")
	case s.ChatHistoryKiB < 0 || s.ChatHistoryKiB > 256:
		return errors.New("histórico da conversa: informe de 1 a 256 KiB")
	case s.ChatRetentionDays < 0 || s.ChatRetentionDays > 3650:
		return errors.New("guardar as conversas: informe de 1 a 3650 dias")
	}
	return nil
}

// ChatLimits are the limits of the chat in force, each its default when not set.
type ChatLimits struct {
	PerUser, PerHour, Minutes, HistoryKiB, RetentionDays int
}

func (s Settings) ChatLimits() ChatLimits {
	pick := func(v, def int) int {
		if v < 1 {
			return def
		}
		return v
	}
	return ChatLimits{PerUser: pick(s.ChatPerUser, DefaultChatPerUser), PerHour: pick(s.ChatPerHour, DefaultChatPerHour), Minutes: pick(s.ChatMinutes, DefaultChatMinutes),
		HistoryKiB: pick(s.ChatHistoryKiB, DefaultChatHistoryKiB), RetentionDays: pick(s.ChatRetentionDays, DefaultChatRetentionDays)}
}

// Shadow reports whether the coordinator diagnoses the stops: in shadow it only recommends, in auto
// it also acts where an authorization allows.
func (s Settings) Shadow() bool {
	return s.CoordinatorMode == CoordinatorShadow || s.CoordinatorMode == CoordinatorAuto
}

// Auto reports whether the coordinator may act by itself under an authorization.
func (s Settings) Auto() bool { return s.CoordinatorMode == CoordinatorAuto }

// CoordinatorActionCeilings are the ceilings of the actions by itself in force: per demand and per
// day of the installation, each its default when not set.
func (s Settings) CoordinatorActionCeilings() (perDemand, perDay int) {
	perDemand, perDay = s.CoordinatorActionsPerDemand, s.CoordinatorActionsPerDay
	if perDemand < 1 {
		perDemand = DefaultCoordinatorActionsPerDemand
	}
	if perDay < 1 {
		perDay = DefaultCoordinatorActionsPerDay
	}
	return
}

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

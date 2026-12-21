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
	// CoordinatorMinutes is the limit of one run of a coordination, from its start (a queued one
	// waits for an account as long as its stop lasts: engine/coordinator.go).
	CoordinatorMinutes int `json:"coordinator_minutes"`
	// The ceilings of the actions the coordinator takes by itself under an authorization (phase 2,
	// docs/COORDENADOR.md 9.6), above the conditions of each one: per demand, in all its life, and per
	// day of the zone in the installation. Zero, as in the settings saved before they existed: the
	// defaults.
	CoordinatorActionsPerDemand int `json:"coordinator_actions_per_demand,omitempty"`
	CoordinatorActionsPerDay    int `json:"coordinator_actions_per_day,omitempty"`
	// The model of the coordinator (docs/COORDENADOR-ATIVO.md 3.1, phase B; engine/coordmodel.go),
	// used only when one is configured in the environment. CoordinatorAnswerer says who answers the
	// stops: AnswerByModel (empty, as in the settings saved before it existed: the model, with the agent
	// accounts as the reserve) or AnswerByAgents (the model is not used for stops).
	// CoordinatorModelActs lets an answer of the model act by itself under an authorization, as the
	// answer of an agent does; false (the default), the model only recommends. CoordinatorModelDailyCost
	// is the ceiling of the spend of the model per day of the zone, in dollars, 0 meaning no use of the
	// model; nil, as in the settings saved before it existed: DefaultModelDailyCost. Saved by PUT
	// /coordinator, kept by PUT /settings.
	CoordinatorAnswerer       string   `json:"coordinator_answerer,omitempty"`
	CoordinatorModelActs      bool     `json:"coordinator_model_acts,omitempty"`
	CoordinatorModelDailyCost *float64 `json:"coordinator_model_daily_cost,omitempty"`
	// CoordinatorCodePerHour is the most analyses of code the model may commission to an agent account
	// (engine/codeask.go) in the installation in the latest hour, 0 meaning none; nil, as in the
	// settings saved before it existed: DefaultCodePerHour. Saved by PUT /coordinator, kept by PUT
	// /settings.
	CoordinatorCodePerHour *int `json:"coordinator_code_per_hour,omitempty"`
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
	// ChatAnswerer says who answers a turn of the chat when a model is configured in the environment
	// (engine/chatmodel.go): AnswerByModel (empty, as in the settings saved before it existed: the
	// model, with the accounts with the role chat as the reserve) or AnswerByAgents (an account, as
	// before). Without a model it means nothing: the accounts answer. Saved by PUT /coordinator, kept
	// by PUT /settings.
	ChatAnswerer string `json:"chat_answerer,omitempty"`
	// The endpoint MCP (api/mcp.go): MCPEnabled turns it on (false, the default and the settings saved
	// before it existed: the route does not exist); MCPOrigins are the origins of a browser it accepts
	// besides the controller's own, separated by spaces. Saved by PUT /integrations/mcp
	// (integrations.manage), kept by PUT /settings. A text and not a list: Settings stays comparable.
	MCPEnabled bool   `json:"mcp_enabled,omitempty"`
	MCPOrigins string `json:"mcp_origins,omitempty"`
	// The sessions per role and the bench of the demands (decisions 89 and 90; bench.go). Zero, as in
	// the settings saved before they existed: on, with the defaults. RoleSessions "off" brings back
	// a new session and a new workspace in every run.
	RoleSessions           string `json:"role_sessions,omitempty"`
	SessionMaxEntries      int    `json:"session_max_entries,omitempty"`
	SessionMaxMB           int    `json:"session_max_mb,omitempty"`
	RoleAccountWaitMinutes int    `json:"role_account_wait_minutes,omitempty"`
	BenchMaxGB             int    `json:"bench_max_gb,omitempty"`
	BenchIdleDays          int    `json:"bench_idle_days,omitempty"`
	// Convergence is the rule of what returns a demand to development (decision 92; convergence.go).
	// Empty, as in the settings saved before it existed: on. "off" brings back the rule of before.
	Convergence string `json:"convergence,omitempty"`
	// CommitChecks is the official checks once per commit (decision 93; commitchecks.go). Empty, as in
	// the settings saved before it existed: on. "off" brings back the checks only at the end of testing.
	CommitChecks string `json:"commit_checks,omitempty"`
	// EvidenceBook is the evidence book of the demand (decision 94; book.go). Empty, as in the settings
	// saved before it existed: on. "off" brings back the evidence of each entry, without the book.
	EvidenceBook string `json:"evidence_book,omitempty"`
	// PreexistingSeparate is the treatment without a person of a problem older than the demand found
	// after the analysis (decision 95; autonomy.go). Empty, as in the settings saved before it existed:
	// on. "off" brings back the stop for a person of decision 35.
	PreexistingSeparate string `json:"preexisting_separate,omitempty"`
	// CostCeiling is the cost ceiling of a demand (decision 97; cost.go). Empty, as in the settings
	// saved before it existed: on. "off" brings back the limit of cycles of the product.
	CostCeiling string `json:"cost_ceiling,omitempty"`
	// Arbitration is the arbitration of a finding that keeps returning a demand (decision 98;
	// arbitration.go). Empty: on. "off": no arbitration, and an impasse stops for a person.
	Arbitration string `json:"arbitration,omitempty"`
	// AnalysisContract is the switch of the contract of the analysis (decision 99): "on" or "off";
	// empty is on.
	AnalysisContract string `json:"analysis_contract,omitempty"`
	// AutoRetry is the switch of the re-entry of a stage after a failure of the platform (decision 100):
	// "on" or "off"; empty is on.
	AutoRetry string `json:"auto_retry,omitempty"`
	// DemandEnvironments is the switch of the environments of the demands (decision 101; demandenv.go):
	// "on" or "off"; empty is on (a product still has to adhere). EnvironmentMaxGB is the ceiling of
	// disk of all of them, EnvironmentKeepHours how long one stays after its demand ended and
	// EnvironmentIdleDays how long one stays while its demand is stopped; zero: the defaults.
	DemandEnvironments   string `json:"demand_environments,omitempty"`
	EnvironmentMaxGB     int    `json:"environment_max_gb,omitempty"`
	EnvironmentKeepHours int    `json:"environment_keep_hours,omitempty"`
	EnvironmentIdleDays  int    `json:"environment_idle_days,omitempty"`
}

// ChatBy is who answers the chat when a model is configured: AnswerByModel when not set.
func (s Settings) ChatBy() string {
	if s.ChatAnswerer == AnswerByAgents {
		return AnswerByAgents
	}
	return AnswerByModel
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
	if err := s.validBench(); err != nil {
		return err
	}
	if s.Convergence != "" && s.Convergence != "on" && s.Convergence != "off" {
		return errors.New("regra de convergência: use on ou off")
	}
	if s.CommitChecks != "" && s.CommitChecks != "on" && s.CommitChecks != "off" {
		return errors.New("verificações uma vez por commit: use on ou off")
	}
	if s.EvidenceBook != "" && s.EvidenceBook != "on" && s.EvidenceBook != "off" {
		return errors.New("livro de evidências: use on ou off")
	}
	if s.PreexistingSeparate != "" && s.PreexistingSeparate != "on" && s.PreexistingSeparate != "off" {
		return errors.New("problema anterior tratado separadamente: use on ou off")
	}
	if s.CostCeiling != "" && s.CostCeiling != "on" && s.CostCeiling != "off" {
		return errors.New("teto de custo por demanda: use on ou off")
	}
	if s.Arbitration != "" && s.Arbitration != "on" && s.Arbitration != "off" {
		return errors.New("arbitragem de achado: use on ou off")
	}
	if s.AnalysisContract != "" && s.AnalysisContract != "on" && s.AnalysisContract != "off" {
		return errors.New("contrato da análise: use on ou off")
	}
	if s.AutoRetry != "" && s.AutoRetry != "on" && s.AutoRetry != "off" {
		return errors.New("nova tentativa automática depois de falha do Praxis: use on ou off")
	}
	if err := s.validEnvironments(); err != nil {
		return err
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
	if s.CoordinatorAnswerer != "" && s.CoordinatorAnswerer != AnswerByModel && s.CoordinatorAnswerer != AnswerByAgents {
		return errors.New("quem responde as paradas: use model ou agents")
	}
	if c := s.CoordinatorModelDailyCost; c != nil && !(*c >= 0 && *c <= MaxModelDailyCost) {
		return fmt.Errorf("teto de gasto do modelo por dia: informe de 0 a %d dólares", MaxModelDailyCost)
	}
	if n := s.CoordinatorCodePerHour; n != nil && (*n < 0 || *n > MaxCodePerHour) {
		return fmt.Errorf("análises de código por hora: informe de 0 a %d", MaxCodePerHour)
	}
	return s.validChat()
}

// Who answers the stops when a model is configured (Settings.CoordinatorAnswerer).
const (
	AnswerByModel  = "model"
	AnswerByAgents = "agents"
)

// The ceiling of the spend of the model per day (Settings.CoordinatorModelDailyCost), in dollars:
// its default and the most it accepts.
const (
	DefaultModelDailyCost = 5.0
	MaxModelDailyCost     = 1000
)

// Answerer is who answers the stops when a model is configured: AnswerByModel when not set.
func (s Settings) Answerer() string {
	if s.CoordinatorAnswerer == AnswerByAgents {
		return AnswerByAgents
	}
	return AnswerByModel
}

// ModelDailyCost is the ceiling of the spend of the model per day in force, in dollars (0: no use).
func (s Settings) ModelDailyCost() float64 {
	if s.CoordinatorModelDailyCost == nil {
		return DefaultModelDailyCost
	}
	return *s.CoordinatorModelDailyCost
}

// The ceiling of the analyses of code per hour (Settings.CoordinatorCodePerHour): its default and the
// most it accepts.
const (
	DefaultCodePerHour = 6
	MaxCodePerHour     = 60
)

// CodePerHour is the ceiling of the analyses of code per hour in force (0: none).
func (s Settings) CodePerHour() int {
	if s.CoordinatorCodePerHour == nil {
		return DefaultCodePerHour
	}
	return *s.CoordinatorCodePerHour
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
	case s.ChatAnswerer != "" && s.ChatAnswerer != AnswerByModel && s.ChatAnswerer != AnswerByAgents:
		return errors.New("quem responde a conversa: use model ou agents")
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

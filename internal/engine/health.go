package engine

import (
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/notify"
	"github.com/marcos14/praxis/internal/store"
)

// The health of the coordinator (docs/COORDENADOR-ATIVO.md 3.8, fase A3). Three things keep a stop
// from going without analysis in silence:
//
//   - the reconciler (reconcileTick): every reconcileEvery, in code and with no model, it looks for
//     the stops the coordinator is called for whose current stop has no coordination queued,
//     running, answered or failed, and opens one through openCoordination, so every rule and
//     ceiling still applies. A stop refused by the ceiling of the demand is marked failed and is not
//     looked at again; one refused by the ceiling of the hour is, in a later round. One failure is
//     no analysis and is opened again: the coordination that never ran because no account with the
//     role became free (core.CoordNoAccount, written before the durable queue);
//   - the health (CoordinatorHealth): who answers, how many stops wait and since when, and why,
//     with the state of each account with the role coordination, for the page Coordenador;
//   - the alert (alertTick): when a stop waits for analysis longer than coordAlertAfter, one notice
//     to who manages the coordinator, once per episode (again only after the episode ends and comes
//     back, or after coordAlertAgain while it lasts), with a system event the news shows them.
//
// None of them runs while the controller drains (drain.go).

var (
	// reconcileEvery is between two looks of the reconciler; reconcileWindow, how old a stop it
	// still opens a coordination for (older ones keep the button "Analisar paradas que esperam").
	reconcileEvery  = 3 * time.Minute
	reconcileWindow = 24 * time.Hour
	// healthEvery is between two looks at the alert; coordAlertAfter, how long a stop waits for
	// analysis before the alert; coordAlertAgain, after how long the alert goes again while the
	// episode lasts. Tests change them and the clock.
	healthEvery     = time.Minute
	coordAlertAfter = 15 * time.Minute
	coordAlertAgain = 6 * time.Hour
	healthClock     = time.Now
)

// Who answers the stops now (CoordinatorHealth.Answerer): the model of the OpenRouter in the
// controller (coordmodel.go), the agent accounts with the role coordination, or nobody (a model is
// configured but cannot answer now, and no account has the role).
const (
	AnswererAccounts = "agent_accounts"
	AnswererModel    = "model"
	AnswererNobody   = "nobody"
)

// alertKind keeps the episode of the alert of the coordinator (id: alertID), so a restart never
// sends it twice.
const (
	alertKind = "coordinator_alert"
	alertID   = "installation"
)

type alertState struct {
	Active bool   `json:"active"`
	Since  string `json:"since,omitempty"`   // start of the episode
	SentAt string `json:"sent_at,omitempty"` // latest notice of it
}

// held are the statuses of a coordination that count as an analysis for the stop: one to wait for,
// one done, or one that ended failed (by its tries or by the ceiling of the demand), which a person
// may still ask again. The one that failed without a run for the lack of an account does not count:
// store.StopsWithoutCoordination leaves it out.
var held = []string{core.CoordQueued, core.CoordRunning, core.CoordDone, core.CoordFailed}

// reconcileTick opens the coordination of the stops that should have one and do not. When nothing is
// missing it costs one query. Under mu, never while draining.
func (e *Engine) reconcileTick() {
	now := healthClock()
	if now.Sub(e.reconciled) < reconcileEvery {
		return
	}
	e.reconciled = now
	list, err := e.Store.StopsWithoutCoordination(core.StoppedStatuses, core.StopKinds, held, now.Add(-reconcileWindow).UTC().Format(time.RFC3339Nano))
	if err != nil || len(list) == 0 {
		e.reconcileSkip = map[int64]bool{}
		return
	}
	if !LoadSettings(e.Store, core.DefaultSettings).Shadow() {
		return
	}
	seen := map[int64]bool{}
	opened := []string{}
	_, perHour, _ := LoadSettings(e.Store, core.DefaultSettings).CoordinatorCeilings()
	stop := false
	for _, u := range list {
		seen[u.EventID] = true
		if stop || e.reconcileSkip[u.EventID] {
			continue
		}
		if _, busy := e.active[u.DemandID]; busy {
			// The stage that stopped is still saving the demand: the next round looks at it.
			continue
		}
		var d core.Demand
		if e.Store.Get("demand", u.DemandID, &d) != nil {
			continue
		}
		switch e.openCoordination(d, u.Kind, "", "", u.EventID, "") {
		case coordOpened:
			opened = append(opened, demandLabel(d))
		case coordNotForIt:
			// An account without use left or a refused credential: phase 0 takes care of it.
			e.reconcileSkip[u.EventID] = true
		case coordDemandCeiling:
			e.ceilingReached(d, u)
		default:
			// Off, no account with the role, the ceiling of the hour, the store: a later round.
			stop = true
		}
	}
	for id := range e.reconcileSkip {
		if !seen[id] {
			delete(e.reconcileSkip, id)
		}
	}
	if len(opened) == 0 {
		return
	}
	shown := opened
	if len(shown) > 5 {
		shown = append(append([]string{}, opened[:5]...), fmt.Sprintf("mais %d", len(opened)-5))
	}
	e.Store.Event("", "coordinator_reconciled", fmt.Sprintf("O coordenador abriu a análise de %s que %s sem ela: %s. Valem os tetos de sempre (no máximo %d por hora na instalação).",
		count(len(opened), "parada", "paradas"), plural(len(opened), "estava", "estavam"), core.Names(shown), perHour))
}

// ceilingReached marks the stop of u, whose demand reached its ceiling of coordinations of the day,
// with a coordination failed without a run: the reconciler does not look at it again, the page of the
// demand says why it has no analysis, and a person may still ask for it.
func (e *Engine) ceilingReached(d core.Demand, u store.UnanalysedStop) {
	perDemand, _, _ := LoadSettings(e.Store, core.DefaultSettings).CoordinatorCeilings()
	e.coordMu.Lock()
	defer e.coordMu.Unlock()
	now := core.Now()
	c := core.CoordinationDoc{ID: core.ID(), DemandID: d.ID, StopEventID: u.EventID, StopKind: u.Kind, Situation: core.Classify(d, "", nil), CandidateSHA: d.CandidateSHA,
		Status: core.CoordFailed, Error: fmt.Sprintf("a demanda já teve %d análises do coordenador hoje, o teto da instalação", perDemand), CreatedAt: now, FinishedAt: now}
	if err := e.Store.Put(core.CoordinationKind, c.ID, c); err != nil {
		slog.Error("persistência de coordenação", "id", c.ID, "erro", err)
	}
}

func demandLabel(d core.Demand) string {
	if d.Ref != "" {
		return "#" + d.Ref
	}
	return "“" + firstWords(d.Title) + "”"
}

func count(n int, one, many string) string {
	return fmt.Sprintf("%d %s", n, plural(n, one, many))
}

// HealthAccount is one account with the role coordination and its state now.
type HealthAccount struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"` // free, busy, paused, quarantine, disabled, no_credential
	Until string `json:"until,omitempty"`
	Text  string `json:"text"`
}

// CoordinatorHealth is how the coordinator is doing now, for the page Coordenador
// (GET /coordinator, health).
type CoordinatorHealth struct {
	Mode string `json:"mode"`
	// Answerer is who answers the stops: AnswererAccounts, the accounts of agents with the role
	// coordination. Provider is the provider of a model, when a later phase adds one; empty now.
	Answerer     string `json:"answerer"`
	AnswererText string `json:"answerer_text"`
	Provider     string `json:"provider,omitempty"`
	// AnswererReason says why that one answers now (empty when nothing needs saying).
	AnswererReason string `json:"answerer_reason,omitempty"`
	// ModelConfigured: a model of the OpenRouter is configured in the environment (Engine.LLM); Model
	// describes it, and ModelText is its row on the page, in words. ModelAnswers: the settings let it
	// answer the stops (answerer model, ceiling of spend above zero).
	ModelConfigured bool         `json:"model_configured"`
	ModelAnswers    bool         `json:"model_answers"`
	Model           *HealthModel `json:"model,omitempty"`
	ModelText       string       `json:"model_text"`
	// ModelDownUntil and ModelDownReason: the model is unavailable after a failure that is not about a
	// stop, until when and why. ModelSpentToday and ModelDailyCost: the spend of the model today, every
	// purpose, and the ceiling of the day, in dollars; ModelCeilingReached when the spend reached it.
	// ModelAnalysesToday: stops the model answered today; LastModelAnalysisAt, the latest one.
	ModelDownUntil      string  `json:"model_down_until,omitempty"`
	ModelDownReason     string  `json:"model_down_reason,omitempty"`
	ModelSpentToday     float64 `json:"model_spent_today"`
	ModelDailyCost      float64 `json:"model_daily_cost"`
	ModelCeilingReached bool    `json:"model_ceiling_reached"`
	ModelAnalysesToday  int     `json:"model_analyses_today"`
	ModelRunning        int     `json:"model_running"`
	LastModelAnalysisAt string  `json:"last_model_analysis_at,omitempty"`
	// The spend of today split by who used the model: the coordination (the stops) and the
	// conversation (chatmodel.go); ChatModelAnswers: the settings let the model answer the
	// conversation; ChatTurnsToday: the turns it answered today; ChatModelRunning: the ones it answers
	// now. The ceiling of the day is one, ModelDailyCost.
	CoordinationSpentToday float64 `json:"coordination_spent_today"`
	ChatModelAnswers       bool    `json:"chat_model_answers"`
	ChatSpentToday         float64 `json:"chat_spent_today"`
	ChatTurnsToday         int     `json:"chat_turns_today"`
	ChatModelRunning       int     `json:"chat_model_running"`
	ChatModelText          string  `json:"chat_model_text,omitempty"`
	// The analyses of code the model commissioned (codeask.go): waiting for an account, running, asked
	// in the latest hour, and the ceiling per hour.
	CodeHealth
	// LastAnalysisAt: the latest analysis an agent or the model finished; LastRuleAt: the latest stop
	// answered by rule, without a model.
	LastAnalysisAt string `json:"last_analysis_at,omitempty"`
	LastRuleAt     string `json:"last_rule_at,omitempty"`
	Queued         int    `json:"queued"`
	Running        int    `json:"running"`
	// Retrying: queued after a run that failed, waiting for the moment of the next one. Asked: queued
	// because a person asked for the analysis of stops that already waited (they go after the new ones).
	Retrying int `json:"retrying"`
	Asked    int `json:"asked"`
	// Unopened: stops the coordinator is called for with no coordination yet (the reconciler opens it).
	Unopened int `json:"unopened"`
	// Waiting: the stops that wait for an analysis (queued, retrying or unopened, the ones a person
	// asked for apart); the oldest of them, since when, how long, and its demand.
	Waiting        int             `json:"waiting"`
	OldestSince    string          `json:"oldest_since,omitempty"`
	OldestMinutes  int             `json:"oldest_minutes"`
	OldestDemandID string          `json:"oldest_demand_id,omitempty"`
	Accounts       []HealthAccount `json:"accounts"`
	// Why the stops wait, in words (empty when nothing waits or a run is about to start).
	Reason        string `json:"reason,omitempty"`
	LastFailure   string `json:"last_failure,omitempty"`
	LastFailureAt string `json:"last_failure_at,omitempty"`
	Draining      bool   `json:"draining"`
	// Alert: a stop waits for analysis longer than AlertAfterMinutes; AlertSince, since when.
	Alert             bool   `json:"alert"`
	AlertSince        string `json:"alert_since,omitempty"`
	AlertAfterMinutes int    `json:"alert_after_minutes"`
	// Summary is the whole state in one or two sentences; Tone: ok, human (waits), fail (alert), or
	// empty (off).
	Summary string `json:"summary"`
	Tone    string `json:"tone"`
}

// HealthModel is the model of the OpenRouter configured in the environment (llm.FromEnv), without
// the key.
type HealthModel struct {
	Name            string   `json:"name"`
	Host            string   `json:"host"`
	ZDR             bool     `json:"zdr"`
	Fallbacks       []string `json:"fallbacks"`
	ReasoningEffort string   `json:"reasoning_effort,omitempty"`
	Providers       []string `json:"providers,omitempty"`
	// IgnoreProviders: the providers the routing never uses (PRAXIS_OPENROUTER_IGNORE_PROVIDERS).
	IgnoreProviders []string `json:"ignore_providers,omitempty"`
}

// modelHealth fills the model of the health: what it is, whether it answers the stops, its
// unavailability and its spend today.
func (e *Engine) modelHealth(h *CoordinatorHealth, set core.Settings, now time.Time) {
	if e.LLM == nil {
		h.ModelText = "Nenhum configurado (PRAXIS_OPENROUTER_API_KEY e PRAXIS_OPENROUTER_MODEL no .env)."
		return
	}
	h.ModelAnswers = e.modelConfigured(set)
	h.ModelDailyCost = set.ModelDailyCost()
	use := e.ModelUseToday()
	h.ModelSpentToday, h.ModelAnalysesToday = use.Cost(), use.Of(ModelForCoordination).Analyses
	h.CoordinationSpentToday = use.Of(ModelForCoordination).Cost
	h.ChatModelAnswers = e.chatModelConfigured(set)
	h.ChatSpentToday, h.ChatTurnsToday, h.ChatModelRunning = use.Of(ModelForChat).Cost, use.Of(ModelForChat).Analyses, len(e.chatModelRuns)
	h.ModelCeilingReached = h.ModelDailyCost > 0 && h.ModelSpentToday >= h.ModelDailyCost
	if until, why := e.ModelDown(); !until.IsZero() {
		h.ModelDownUntil, h.ModelDownReason = until.UTC().Format(time.RFC3339Nano), why
	}
	h.ModelRunning = len(e.modelRuns)
	if c, ok, _ := e.Store.LastModelCoordination(); ok {
		h.LastModelAnalysisAt = c.FinishedAt
	}
	c := e.LLM.Config()
	m := &HealthModel{Name: c.Model, Host: c.Host(), ZDR: c.ZDR, Fallbacks: c.Fallbacks, ReasoningEffort: c.ReasoningEffort, Providers: c.Providers, IgnoreProviders: c.IgnoreProviders}
	if m.Fallbacks == nil {
		m.Fallbacks = []string{}
	}
	h.ModelConfigured, h.Model = true, m
	where := m.Host
	if where == "openrouter.ai" {
		where = "OpenRouter"
	}
	parts := []string{where, m.Name}
	if len(m.Fallbacks) > 0 {
		parts = append(parts, "reserva: "+strings.Join(m.Fallbacks, ", "))
	}
	if m.ZDR {
		parts = append(parts, "sem retenção de dados")
	} else {
		parts = append(parts, "retenção de dados conforme o provedor")
	}
	if len(m.IgnoreProviders) > 0 {
		parts = append(parts, "sem os provedores: "+strings.Join(m.IgnoreProviders, ", "))
	}
	switch {
	case set.Answerer() == core.AnswerByAgents:
		parts = append(parts, "não analisa paradas: quem responde são as contas de agente")
	case h.ModelDailyCost == 0:
		parts = append(parts, "não analisa paradas: o teto de gasto por dia é zero")
	default:
		parts = append(parts, fmt.Sprintf("analisa as paradas · hoje: %s de %s", dollars(h.ModelSpentToday), dollars(h.ModelDailyCost)))
	}
	h.ModelText = strings.Join(parts, " · ")
	switch {
	case h.ChatModelAnswers:
		h.ChatModelText = fmt.Sprintf("Responde a conversa. Gasto de hoje: %s nas paradas e %s na conversa (%s), no mesmo teto do dia.", dollars(h.CoordinationSpentToday), dollars(h.ChatSpentToday),
			plural(h.ChatTurnsToday, "1 resposta", fmt.Sprintf("%d respostas", h.ChatTurnsToday)))
	case set.ChatBy() == core.AnswerByAgents:
		h.ChatModelText = "Não responde a conversa: quem responde são as contas com o papel Conversa."
	case h.ModelDailyCost == 0:
		h.ChatModelText = "Não responde a conversa: o teto de gasto por dia é zero."
	}
}

// CoordinatorHealth is the health of the coordinator now.
func (e *Engine) CoordinatorHealth() CoordinatorHealth {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.health(healthClock())
}

// health computes the health at now. Under mu.
func (e *Engine) health(now time.Time) CoordinatorHealth {
	set := LoadSettings(e.Store, core.DefaultSettings)
	h := CoordinatorHealth{Mode: set.Mode(), Answerer: AnswererAccounts, AnswererText: "Contas de agente", Accounts: []HealthAccount{},
		Draining: e.drain != nil, AlertAfterMinutes: int(coordAlertAfter / time.Minute)}
	e.modelHealth(&h, set, now)
	h.CodeHealth = e.codeHealth(set, now)
	modelOut := ""
	if h.ModelAnswers {
		modelOut = e.modelUnavailable(set, now)
	}
	if c, ok, _ := e.Store.LastCoordination(core.CoordDone, true); ok {
		h.LastAnalysisAt = c.FinishedAt
	}
	if c, ok, _ := e.Store.LastRuleCoordination(); ok {
		h.LastRuleAt = c.FinishedAt
	}
	busy := map[string]bool{}
	for _, a := range e.active {
		busy[a.agent] = true
	}
	// The accounts with the role and their state.
	agents, _ := store.List[core.Agent](e.Store, "agent")
	free, paused, quarantined, occupied, off := 0, 0, 0, 0, 0
	var firstBack time.Time
	untils := map[string]bool{}
	for _, a := range agents {
		if !core.Contains(stagesOf(a.Roles), string(core.Coordination)) {
			continue
		}
		ha := HealthAccount{ID: a.ID, Name: a.Name}
		until, cooling := time.Time{}, false
		if t, err := time.Parse(time.RFC3339Nano, a.CooldownUntil); err == nil && t.After(now) {
			until, cooling = t, true
		}
		switch {
		case !a.Enabled:
			ha.State, ha.Text = "disabled", "Desativada"
			off++
		case a.CredentialID == "":
			ha.State, ha.Text = "no_credential", "Sem credencial"
			off++
		case a.Quarantine != nil:
			ha.State, ha.Text = "quarantine", "Em quarentena: credencial recusada"
			quarantined++
		case cooling:
			ha.State, ha.Until, ha.Text = "paused", until.UTC().Format(time.RFC3339Nano), "Pausada por limite de uso até "+core.ClockText(until, now)
			paused++
			untils[core.ClockText(until, now)] = true
			if firstBack.IsZero() || until.Before(firstBack) {
				firstBack = until
			}
		case busy[a.ID]:
			ha.State, ha.Text = "busy", "Ocupada"
			occupied++
		default:
			ha.State, ha.Text = "free", "Livre"
			free++
		}
		h.Accounts = append(h.Accounts, ha)
	}
	sort.SliceStable(h.Accounts, func(i, j int) bool { return h.Accounts[i].Name < h.Accounts[j].Name })
	// Who answers now, when a model is configured (without one, the accounts, as always).
	usable := free + occupied + paused
	switch {
	case e.LLM == nil:
	case h.ModelAnswers && modelOut == "":
		h.Answerer, h.AnswererText = AnswererModel, "Modelo ("+h.Model.Name+")"
		h.AnswererReason = "O modelo analisa as paradas no controlador, sem conta de agente; as contas com o papel de coordenação são a reserva."
		if usable == 0 {
			h.AnswererReason = "O modelo analisa as paradas no controlador, sem conta de agente. Nenhuma conta com o papel de coordenação está disponível como reserva."
		}
	case h.ModelAnswers && usable > 0:
		h.AnswererReason = "O modelo não responde agora: " + modelOut + ". As contas de agente respondem no lugar dele."
	case h.ModelAnswers:
		h.Answerer, h.AnswererText = AnswererNobody, "Ninguém agora"
		h.AnswererReason = "O modelo não responde agora: " + modelOut + ". Nenhuma conta com o papel de coordenação está disponível: as paradas esperam."
	case usable == 0:
		h.Answerer, h.AnswererText = AnswererNobody, "Ninguém agora"
		h.AnswererReason = "O modelo não analisa paradas pela configuração do Coordenador, e nenhuma conta com o papel de coordenação está disponível."
	default:
		h.AnswererReason = "O modelo não analisa paradas pela configuração do Coordenador: respondem as contas de agente."
	}
	// The coordinations open and the stops still without one.
	open, _ := e.Store.Coordinations("", core.CoordQueued, core.CoordRunning)
	var oldest time.Time
	oldestDemand := ""
	var nextTry time.Time
	waitFor := func(since time.Time, demand string) {
		h.Waiting++
		if oldest.IsZero() || since.Before(oldest) {
			oldest, oldestDemand = since, demand
		}
	}
	var lastFailure core.CoordFailure
	for _, c := range open {
		for _, f := range c.Failures {
			if f.At > lastFailure.At {
				lastFailure = f
			}
		}
		if c.Status == core.CoordRunning {
			h.Running++
			continue
		}
		h.Queued++
		if c.Waited {
			h.Asked++
			continue
		}
		if coordWaits(c, now) {
			h.Retrying++
			if t, err := time.Parse(time.RFC3339Nano, c.NotBefore); err == nil && (nextTry.IsZero() || t.Before(nextTry)) {
				nextTry = t
			}
		}
		waitFor(coordSince(c), c.DemandID)
	}
	if set.Shadow() {
		if stops, err := e.Store.StopsWithoutCoordination(core.StoppedStatuses, core.StopKinds, held, now.Add(-reconcileWindow).UTC().Format(time.RFC3339Nano)); err == nil {
			for _, u := range stops {
				if e.reconcileSkip[u.EventID] {
					continue
				}
				var d core.Demand
				if e.Store.Get("demand", u.DemandID, &d) != nil || !core.Classify(d, "", nil).Coordinated() {
					continue
				}
				h.Unopened++
				if t, err := time.Parse(time.RFC3339Nano, u.At); err == nil {
					waitFor(t, u.DemandID)
				}
			}
		}
	}
	if c, ok, _ := e.Store.LastCoordination(core.CoordFailed, true); ok && c.FinishedAt > lastFailure.At && c.Error != "" {
		lastFailure = core.CoordFailure{At: c.FinishedAt, Reason: c.Error}
	}
	h.LastFailure, h.LastFailureAt = lastFailure.Reason, lastFailure.At
	if !oldest.IsZero() {
		h.OldestSince, h.OldestDemandID = oldest.UTC().Format(time.RFC3339Nano), oldestDemand
		h.OldestMinutes = int(now.Sub(oldest) / time.Minute)
	}
	var st alertState
	if e.Store.Get(alertKind, alertID, &st) == nil && st.Active {
		h.Alert, h.AlertSince = true, st.Since
	}
	// Why they wait, in words.
	role := len(h.Accounts)
	modelNow := h.ModelAnswers && modelOut == ""
	switch {
	case !set.Shadow():
	case h.Draining:
		h.Reason = "O controlador está drenando: nenhuma análise começa até a drenagem terminar."
	case h.Waiting == 0:
	case modelNow && h.Retrying == h.Waiting && !nextTry.IsZero():
		h.Reason = "A análise falhou e será tentada de novo às " + core.ClockText(nextTry, now) + "."
	case modelNow && h.ModelRunning >= modelMaxConcurrent:
		h.Reason = fmt.Sprintf("O modelo já analisa %d paradas ao mesmo tempo, o limite; as outras esperam a vez.", h.ModelRunning)
	case modelNow:
		// The model starts them in the next round.
	case h.ModelAnswers && usable == 0:
		h.Reason = "O modelo não responde agora (" + modelOut + ") e nenhuma conta com o papel de coordenação pode analisar."
	case role == 0 || free+occupied+paused == 0 && quarantined == 0:
		h.Reason = "Nenhuma conta com o papel de coordenação pode analisar: habilite uma conta com esse papel em Agentes."
	case free == 0:
		parts := []string{}
		if paused > 0 {
			at := "até " + core.ClockText(firstBack, now)
			if len(untils) > 1 {
				at = "; a primeira volta às " + core.ClockText(firstBack, now)
			}
			parts = append(parts, fmt.Sprintf("%d %s por limite de uso %s", paused, plural(paused, "pausada", "pausadas"), at))
		}
		if quarantined > 0 {
			parts = append(parts, fmt.Sprintf("%d em quarentena (credencial recusada)", quarantined))
		}
		if occupied > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", occupied, plural(occupied, "ocupada", "ocupadas")))
		}
		if off > 0 {
			parts = append(parts, fmt.Sprintf("%d %s ou sem credencial", off, plural(off, "desativada", "desativadas")))
		}
		h.Reason = "Nenhuma conta com o papel de coordenação está livre: " + strings.Join(parts, ", ") + "."
	case h.Retrying == h.Waiting && !nextTry.IsZero():
		h.Reason = "A análise falhou e será tentada de novo às " + core.ClockText(nextTry, now) + "."
	case len(e.active) >= e.MaxConcurrent:
		h.Reason = fmt.Sprintf("Há conta livre, mas o limite de %d demandas ao mesmo tempo está cheio.", e.MaxConcurrent)
	}
	// The whole state in words.
	switch {
	case !set.Shadow():
		h.Summary = "O coordenador está desligado: as paradas seguem só com as pessoas."
	case h.Waiting == 0:
		h.Tone = "ok"
		h.Summary = "Nenhuma parada espera análise."
		if h.Running > 0 {
			h.Summary += " " + count(h.Running, "análise", "análises") + " em andamento."
		}
		if h.LastAnalysisAt != "" {
			h.Summary += " A última análise terminou às " + core.ClockText(parseStamp(h.LastAnalysisAt), now) + "."
		}
		if h.Draining {
			h.Summary += " " + h.Reason
		}
	default:
		h.Tone = "human"
		if h.Alert {
			h.Tone = "fail"
		}
		h.Summary = fmt.Sprintf("%s %s análise; a mais antiga há %s.", count(h.Waiting, "parada", "paradas"), plural(h.Waiting, "espera", "esperam"), core.Elapsed(now.Sub(oldest)))
		if h.Waiting == 1 {
			h.Summary = "1 parada espera análise há " + core.Elapsed(now.Sub(oldest)) + "."
		}
		if h.Reason != "" {
			h.Summary += " " + h.Reason
		}
	}
	return h
}

// alertTick sends the alert of the coordinator when a stop waits for analysis longer than
// coordAlertAfter: once when the episode starts, again after coordAlertAgain while it lasts; the
// episode ends when no stop waits that long. Under mu, never while draining.
func (e *Engine) alertTick() {
	now := healthClock()
	if now.Sub(e.healthLooked) < healthEvery {
		return
	}
	e.healthLooked = now
	var st alertState
	known := e.Store.Get(alertKind, alertID, &st) == nil
	h := e.health(now)
	late := h.Mode != core.CoordinatorOff && h.Waiting > 0 && h.OldestMinutes >= int(coordAlertAfter/time.Minute)
	if !late {
		if known && st.Active {
			st.Active = false
			e.Store.Put(alertKind, alertID, st)
		}
		return
	}
	if st.Active && now.Sub(parseStamp(st.SentAt)) < coordAlertAgain {
		return
	}
	if !st.Active {
		st.Since = core.Now()
	}
	st.Active, st.SentAt = true, core.Now()
	// Recorded before it goes: a failed send waits for the next interval, never repeats each round.
	if err := e.Store.Put(alertKind, alertID, st); err != nil {
		slog.Warn("alerta do coordenador não registrado", "erro", err)
		return
	}
	h.Alert, h.AlertSince = true, st.Since
	what := fmt.Sprintf("%s %s análise do coordenador há mais de %d min; a mais antiga há %s.", count(h.Waiting, "parada", "paradas"), plural(h.Waiting, "espera", "esperam"),
		h.AlertAfterMinutes, core.Elapsed(time.Duration(h.OldestMinutes)*time.Minute))
	if h.Waiting == 1 {
		what = fmt.Sprintf("1 parada espera a análise do coordenador há %s (o alerta é de %d min).", core.Elapsed(time.Duration(h.OldestMinutes)*time.Minute), h.AlertAfterMinutes)
	}
	reason := h.Reason
	if reason == "" && h.LastFailure != "" {
		reason = "A última análise falhou: " + strings.TrimSuffix(h.LastFailure, ".") + "."
	}
	message := what
	if reason != "" {
		message += " " + reason
	}
	e.Store.Event("", core.NoticeCoordinatorLate, message+" As paradas seguem com as pessoas; a análise começa sozinha quando houver como.")
	e.alertNotice(what, reason)
}

// alertNotice sends the alert through the webhook of the installation: the coordinator is of the
// installation, not of a product. Without one, the event of the alert (in the news of who manages
// the coordinator) is the only way.
func (e *Engine) alertNotice(what, reason string) {
	if e.NotifyDefault == "" {
		return
	}
	label := core.NoticeNames[core.NoticeCoordinatorLate]
	text := fmt.Sprintf("*%s*: %s", label, notify.Plain(what))
	if reason != "" {
		text += "\nMotivo: " + notify.Plain(reason)
	}
	text += "\nAs paradas seguem com as pessoas; nada foi decidido. A análise começa sozinha quando uma conta com o papel de coordenação ficar livre."
	if public := strings.TrimRight(e.PublicURL, "/"); public != "" {
		text += fmt.Sprintf("\n<%s/#/coordenador|Abrir o Coordenador>", public)
	}
	e.deliver([]string{""}, label, notify.GoogleChat{URL: e.NotifyDefault, Client: e.NotifyClient}, text, []string{e.NotifyDefault})
}

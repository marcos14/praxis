package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/llm"
	"github.com/marcos14/praxis/internal/llm/llmtest"
	"github.com/marcos14/praxis/internal/runner"
)

// reconcile runs one look of the reconciler now, as the next Tick would, and waits for what it started.
func reconcile(e *Engine) {
	e.mu.Lock()
	e.reconciled = time.Time{}
	e.mu.Unlock()
	tick(e)
}

func setMode(t *testing.T, e *Engine, mode string, mutate ...func(*core.Settings)) {
	t.Helper()
	set := LoadSettings(e.Store, core.DefaultSettings)
	set.CoordinatorMode = mode
	for _, m := range mutate {
		m(&set)
	}
	if err := e.Store.Put(core.SettingsKind, core.SettingsID, set); err != nil {
		t.Fatal(err)
	}
}

// systemEvents are the events of the installation (no demand) of kind.
func systemEvents(t *testing.T, e *Engine, kind string) []core.Event {
	t.Helper()
	return eventsOf(t, e, "", kind)
}

// otherDemand is a copy of the demand of s under a new id.
func otherDemand(s coordSetup) *core.Demand {
	o := *s.d
	o.ID = core.ID()
	return &o
}

// The reconciler opens the coordination of a stop that has none (here, it stopped while the
// coordinator was off), through the same path as a new stop: the analysis runs, and the event of the
// installation says what was opened. Found nothing, it does nothing; off, it opens nothing.
func TestReconcilerOpensTheStopWithoutCoordination(t *testing.T) {
	s := coordFixture(t)
	tick(s.e)
	o := otherDemand(s)
	setMode(t, s.e, core.CoordinatorOff)
	stop(t, s.e, o, "limite de tempo da etapa esgotado (5 min)")
	if list := coordinations(t, s.e, o.ID); len(list) != 0 {
		t.Fatalf("%+v", list)
	}
	reconcile(s.e)
	if list := coordinations(t, s.e, o.ID); len(list) != 0 {
		t.Fatalf("off: %+v", list)
	}
	setMode(t, s.e, core.CoordinatorShadow)
	// Not in its time yet: nothing.
	tick(s.e)
	if list := coordinations(t, s.e, o.ID); len(list) != 0 {
		t.Fatalf("before its time: %+v", list)
	}
	reconcile(s.e)
	list := coordinations(t, s.e, o.ID)
	if len(list) != 1 || list[0].StopEventID != s.e.currentStop(o.ID) || list[0].Notice != nil || list[0].Waited {
		t.Fatalf("%+v", list)
	}
	tick(s.e)
	if c := coordinations(t, s.e, o.ID)[0]; c.Status != core.CoordDone || s.run.calls() != 2 {
		t.Fatalf("%+v %d", c, s.run.calls())
	}
	got := systemEvents(t, s.e, "coordinator_reconciled")
	if len(got) != 1 || !strings.Contains(got[0].Message, "O coordenador abriu a análise de 1 parada que estava sem ela") {
		t.Fatalf("%+v", got)
	}
	// Every stop has its coordination: nothing more, and no event.
	reconcile(s.e)
	if len(coordinations(t, s.e, o.ID)) != 1 || len(systemEvents(t, s.e, "coordinator_reconciled")) != 1 {
		t.Fatal("reopened")
	}
}

// The reconciler obeys the ceilings: past the one of the hour it tries in a later round; past the
// one of the demand it marks the stop failed and never comes back to it.
func TestReconcilerRespectsTheCeilings(t *testing.T) {
	s := coordFixture(t, func(set *core.Settings) { set.CoordinatorPerDemand, set.CoordinatorPerHour = 1, 2 })
	tick(s.e)
	// The same demand stops again with the coordinator off: its ceiling of the day is used.
	setMode(t, s.e, core.CoordinatorOff)
	d := load(t, s.e, s.d.ID)
	stop(t, s.e, &d, "limite de tempo da etapa esgotado (5 min)")
	setMode(t, s.e, core.CoordinatorShadow)
	reconcile(s.e)
	c, ok := s.e.CurrentCoordination(load(t, s.e, d.ID))
	if !ok || c.Status != core.CoordFailed || c.RunID != "" || !strings.Contains(c.Error, "teto") || s.run.calls() != 1 {
		t.Fatalf("%+v %v", c, ok)
	}
	if len(systemEvents(t, s.e, "coordinator_reconciled")) != 0 {
		t.Fatal("an event without an opening")
	}
	reconcile(s.e)
	if list := coordinations(t, s.e, d.ID); len(list) != 2 {
		t.Fatalf("reopened past the ceiling of the demand: %+v", list)
	}
	// A person may still ask for it: the stop waits without an analysis.
	if w, _ := s.e.WaitingStops(); len(w) != 1 || w[0].Demand.ID != d.ID {
		t.Fatalf("%+v", w)
	}
	// The hour: one coordination of the hour is left and two demands stop without one.
	setMode(t, s.e, core.CoordinatorOff)
	o1, o2 := otherDemand(s), otherDemand(s)
	stop(t, s.e, o1, "limite de tempo da etapa esgotado (5 min)")
	stop(t, s.e, o2, "limite de tempo da etapa esgotado (5 min)")
	setMode(t, s.e, core.CoordinatorShadow)
	reconcile(s.e)
	if a, b := len(coordinations(t, s.e, o1.ID)), len(coordinations(t, s.e, o2.ID)); a+b != 1 {
		t.Fatalf("past the ceiling of the hour: %d %d", a, b)
	}
	// The ceiling grows: the one left out is opened in the next round.
	setMode(t, s.e, core.CoordinatorShadow, func(set *core.Settings) { set.CoordinatorPerHour = 10 })
	reconcile(s.e)
	if a, b := len(coordinations(t, s.e, o1.ID)), len(coordinations(t, s.e, o2.ID)); a != 1 || b != 1 {
		t.Fatalf("%d %d", a, b)
	}
}

// A stop whose coordination failed after its tries is not reopened by the reconciler; nor is anything
// during a drain.
func TestReconcilerDoesNotLoopNorRunDuringADrain(t *testing.T) {
	quickRetries(t, time.Minute)
	s := coordFixture(t)
	s.run.answer = func(runner.Request) (core.Report, error) { return core.Report{}, errors.New("o harness caiu") }
	for range coordMaxRuns {
		tick(s.e)
	}
	if c := coordinations(t, s.e, s.d.ID)[0]; c.Status != core.CoordFailed {
		t.Fatalf("%+v", c)
	}
	reconcile(s.e)
	if list := coordinations(t, s.e, s.d.ID); len(list) != 1 || s.run.calls() != coordMaxRuns {
		t.Fatalf("reopened a failed stop: %+v", list)
	}
	setMode(t, s.e, core.CoordinatorOff)
	o := otherDemand(s)
	stop(t, s.e, o, "limite de tempo da etapa esgotado (5 min)")
	setMode(t, s.e, core.CoordinatorShadow)
	if _, err := s.e.Drain(time.Hour, false, "Ana"); err != nil {
		t.Fatal(err)
	}
	reconcile(s.e)
	if list := coordinations(t, s.e, o.ID); len(list) != 0 {
		t.Fatalf("opened during a drain: %+v", list)
	}
	if err := s.e.ResumeDrain("Ana"); err != nil {
		t.Fatal(err)
	}
	reconcile(s.e)
	if list := coordinations(t, s.e, o.ID); len(list) != 1 {
		t.Fatalf("%+v", list)
	}
}

// A stop whose coordination failed without a run because no account with the role became free (the
// queue before decision 55 gave up by time) had no analysis: the reconciler opens another for the
// same stop, once, and the health counts the stop as one without analysis until then.
func TestReconcilerReopensTheAnalysisThatFailedForLackOfAccount(t *testing.T) {
	s := coordFixture(t)
	tick(s.e)
	o := otherDemand(s)
	setMode(t, s.e, core.CoordinatorOff)
	stop(t, s.e, o, "limite de tempo da etapa esgotado (5 min)")
	setMode(t, s.e, core.CoordinatorShadow)
	old := core.CoordinationDoc{ID: core.ID(), DemandID: o.ID, StopEventID: s.e.currentStop(o.ID), StopKind: "error", Situation: core.Classify(*o, "", nil), Status: core.CoordFailed,
		Error: "não começou dentro do prazo de 10 min (" + core.CoordNoAccount + ")", CreatedAt: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano), FinishedAt: core.Now()}
	if err := s.e.Store.Put(core.CoordinationKind, old.ID, old); err != nil {
		t.Fatal(err)
	}
	if h := s.e.CoordinatorHealth(); h.Unopened != 1 || h.Waiting != 1 {
		t.Fatalf("%+v", h)
	}
	reconcile(s.e)
	list := coordinations(t, s.e, o.ID)
	if len(list) != 2 || list[0].ID == old.ID || list[0].StopEventID != old.StopEventID || list[1].Status != core.CoordFailed {
		t.Fatalf("%+v", list)
	}
	tick(s.e)
	if c, ok := s.e.CurrentCoordination(load(t, s.e, o.ID)); !ok || c.ID == old.ID || c.Status != core.CoordDone || s.run.calls() != 2 {
		t.Fatalf("%+v %v %d", c, ok, s.run.calls())
	}
	if got := systemEvents(t, s.e, "coordinator_reconciled"); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	// The stop has its analysis now: the old failure does not bring another.
	reconcile(s.e)
	if list := coordinations(t, s.e, o.ID); len(list) != 2 || s.e.CoordinatorHealth().Unopened != 0 {
		t.Fatalf("reopened twice: %+v", list)
	}
}

// proveAll asks the proof of every pending problem of the demand of s and runs it to the end.
func proveAll(t *testing.T, s coordSetup) core.Demand {
	t.Helper()
	if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActProvePreexisting, Demand: s.d.ID}, ana()); err != nil {
		t.Fatal(err)
	}
	s.e.mu.Lock()
	s.e.proofTick(context.Background())
	s.e.mu.Unlock()
	s.e.wg.Wait()
	return load(t, s.e, s.d.ID)
}

// A proof that proves every pending problem answers the stop by rule: no agent runs, the answer
// says ignore each one with high confidence, the screen tells it apart, and in shadow it is only a
// recommendation.
func TestProvenProofIsAnsweredByRule(t *testing.T) {
	s, seq := proofFixture(t, errors.New("falhou"), errors.New("falhou"))
	seq.output = "FAIL TestArredonda"
	calls := s.run.calls()
	d := proveAll(t, s)
	c, ok := s.e.CurrentCoordination(d)
	if !ok || c.Rule != core.RuleProof || c.Status != core.CoordDone || c.RunID != "" || c.AgentID != "" || c.Answer == nil {
		t.Fatalf("%+v %v", c, ok)
	}
	a := c.Answer
	if a.Confidence != "high" || a.RootCause.Kind != "unknown" || a.Recommendation.Action.Action != core.ActDecidePreexisting ||
		strings.Join(a.Recommendation.Action.Choices, ",") != core.PreexistingIgnore || len(a.RootCause.Evidence) != 2 || !strings.Contains(a.RootCause.Evidence[0], "execução 1 de 2") {
		t.Fatalf("%+v", a)
	}
	if s.run.calls() != calls {
		t.Fatal("an agent ran")
	}
	if d.Status != core.PreexistingPending || d.Preexisting.Items[0].Decision != "" {
		t.Fatalf("shadow decided: %+v", d.Preexisting.Items[0])
	}
	got := eventsOf(t, s.e, d.ID, "coordination")
	if last := got[len(got)-1].Message; !strings.HasPrefix(last, "Respondida por regra, sem modelo: prova confirmada. Coordenador:") || !strings.Contains(last, "Recomendação: ignorar o problema preexistente") || !strings.Contains(last, "A causa fica não identificada") {
		t.Fatal(last)
	}
	// The open coordination of the stop, queued for an agent, is superseded.
	for _, x := range coordinations(t, s.e, d.ID) {
		if x.Status == core.CoordQueued || x.Status == core.CoordRunning {
			t.Fatalf("still open: %+v", x)
		}
	}
	// It counts in no ceiling of the coordinations.
	if n, _ := s.e.Store.CoordinationsSince(time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano), d.ID); n != 1 {
		t.Fatalf("ceiling: %d", n)
	}
}

// In auto, an authorization that covers ignoring a preexisting problem acts on the answer by rule,
// as on any answer: through Execute, with the event, the use of the authorization and the attempt in
// the ledger. Its condition of confidence is met (the confidence of the proof is high).
func TestProvenProofActsUnderAnAuthorization(t *testing.T) {
	s, seq := proofFixture(t, errors.New("falhou"), errors.New("falhou"))
	seq.output = "FAIL TestArredonda"
	setMode(t, s.e, core.CoordinatorAuto)
	p, err := s.e.SavePolicy(core.Policy{Situation: core.SitPreexisting, Action: core.ActDecidePreexisting, Mode: core.PolicyAlways,
		Scope: core.PolicyScope{ProductIDs: []string{s.d.ProductID}}, Conditions: core.PolicyConditions{MinConfidence: "high"}}, "Ana", "ana", "coordination")
	if err != nil {
		t.Fatal(err)
	}
	calls := s.run.calls()
	stopID := s.e.currentStop(s.d.ID)
	d := proveAll(t, s)
	if d.Preexisting.Items[0].Decision != core.PreexistingIgnore || !strings.Contains(d.Preexisting.Items[0].By, "Coordenador, com autorização de Ana") {
		t.Fatalf("%+v", d.Preexisting.Items[0])
	}
	if s.run.calls() != calls {
		t.Fatal("an agent ran")
	}
	acted := eventsOf(t, s.e, d.ID, "coordinated")
	if len(acted) != 1 || !strings.Contains(acted[0].Message, "Respondida por regra, sem modelo: prova confirmada.") || acted[0].Via != core.ViaAuthorization {
		t.Fatalf("%+v", acted)
	}
	if uses, _ := s.e.Store.PolicyUses(p.ID, d.ID); len(uses) != 1 || uses[0].CoordinationID == "" {
		t.Fatalf("%+v", uses)
	}
	if _, attempts, ok := s.e.CauseOf(d.ID, stopID); !ok || len(attempts) == 0 || attempts[len(attempts)-1].Strategy.Action != core.ActDecidePreexisting {
		t.Fatalf("%+v %v", attempts, ok)
	}
}

// Any other end of a proof keeps the coordination of an agent: a proof not proven, or a problem
// without a proof beside a proven one.
func TestProofNotProvenInFullGoesToTheAgent(t *testing.T) {
	t.Run("unstable", func(t *testing.T) {
		s, seq := proofFixture(t, errors.New("falhou"), nil)
		seq.output = "FAIL TestArredonda"
		d := proveAll(t, s)
		if c, ok := s.e.CurrentCoordination(d); !ok || c.Rule != "" || c.Status != core.CoordQueued {
			t.Fatalf("%+v %v", c, ok)
		}
	})
	t.Run("mixed", func(t *testing.T) {
		s, seq := proofFixture(t, errors.New("falhou"), errors.New("falhou"))
		seq.output = "FAIL TestArredonda"
		d := load(t, s.e, s.d.ID)
		d.Preexisting.Items = append(d.Preexisting.Items, core.PreexistingItem{Preexisting: core.Preexisting{Problem: "A tela de pedidos demora.", Impact: "e2e falha"}})
		s.e.Store.Put("demand", d.ID, d)
		if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActProvePreexisting, Demand: d.ID, N: 1}, ana()); err != nil {
			t.Fatal(err)
		}
		s.e.mu.Lock()
		s.e.proofTick(context.Background())
		s.e.mu.Unlock()
		s.e.wg.Wait()
		d = load(t, s.e, d.ID)
		if !d.Preexisting.Items[0].Proven() || d.Preexisting.Items[1].Proven() {
			t.Fatalf("%+v", d.Preexisting.Items)
		}
		if c, ok := s.e.CurrentCoordination(d); !ok || c.Rule != "" || c.Status != core.CoordQueued {
			t.Fatalf("%+v %v", c, ok)
		}
	})
}

// waitingSetup: the coordination of the stop of s queued 42 minutes ago, its only account paused by
// its usage limit for an hour.
func waitingSetup(t *testing.T) (coordSetup, time.Time) {
	t.Helper()
	s := coordFixture(t)
	back := time.Now().Add(time.Hour)
	coord := s.coord
	coord.CooldownUntil = back.UTC().Format(time.RFC3339Nano)
	s.e.Store.Put("agent", coord.ID, coord)
	c := coordinations(t, s.e, s.d.ID)[0]
	c.CreatedAt = time.Now().Add(-42 * time.Minute).UTC().Format(time.RFC3339Nano)
	s.e.Store.Put(core.CoordinationKind, c.ID, c)
	return s, back
}

// The health says, for a person who is not a developer, how many stops wait, since when, and why,
// with the state of each account with the role coordination.
func TestCoordinatorHealth(t *testing.T) {
	s, back := waitingSetup(t)
	h := s.e.CoordinatorHealth()
	if h.Answerer != AnswererAccounts || h.AnswererText != "Contas de agente" || h.Provider != "" || h.Mode != core.CoordinatorShadow {
		t.Fatalf("%+v", h)
	}
	if h.Queued != 1 || h.Running != 0 || h.Waiting != 1 || h.OldestMinutes < 42 || h.OldestDemandID != s.d.ID || h.Tone != "human" || h.Alert {
		t.Fatalf("%+v", h)
	}
	if len(h.Accounts) != 1 || h.Accounts[0].State != "paused" || h.Accounts[0].Name != "Conta C" {
		t.Fatalf("%+v", h.Accounts)
	}
	want := "1 parada espera análise há 42 min. Nenhuma conta com o papel de coordenação está livre: 1 pausada por limite de uso até " + core.ClockText(back, time.Now()) + "."
	if h.Summary != want {
		t.Fatalf("%q\n%q", h.Summary, want)
	}
	// The account comes back: the analysis runs and nothing waits.
	coord := s.coord
	s.e.Store.Put("agent", coord.ID, coord)
	tick(s.e)
	h = s.e.CoordinatorHealth()
	if h.Waiting != 0 || h.Tone != "ok" || h.LastAnalysisAt == "" || !strings.HasPrefix(h.Summary, "Nenhuma parada espera análise.") || h.Accounts[0].State != "free" {
		t.Fatalf("%+v", h)
	}
	// Off, it says so.
	setMode(t, s.e, core.CoordinatorOff)
	if h = s.e.CoordinatorHealth(); h.Tone != "" || !strings.Contains(h.Summary, "desligado") {
		t.Fatalf("%+v", h)
	}
}

// The health says whether a model of the OpenRouter is configured, which one and how, never the key;
// the agent accounts still answer the stops.
func TestCoordinatorHealthModel(t *testing.T) {
	e, _, _, _, _ := fixture(t)
	h := e.CoordinatorHealth()
	if h.ModelConfigured || h.Model != nil || !strings.Contains(h.ModelText, "Nenhum configurado") {
		t.Fatalf("%+v", h)
	}
	cfg := llmtest.New(t).Config()
	cfg.BaseURL, cfg.Fallbacks = "https://openrouter.ai/api/v1", []string{"outro/modelo"}
	c, err := llm.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	e.LLM = c
	h = e.CoordinatorHealth()
	m := h.Model
	// Phase B2: the model answers the stops, with no account as the reserve here.
	if !h.ModelConfigured || !h.ModelAnswers || m == nil || m.Name != llmtest.Model || m.Host != "openrouter.ai" || !m.ZDR || len(m.Fallbacks) != 1 || h.Answerer != AnswererModel || h.Provider != "" {
		t.Fatalf("%+v %+v", h, m)
	}
	if h.ModelText != "OpenRouter · "+llmtest.Model+" · reserva: outro/modelo · sem retenção de dados · analisa as paradas · hoje: US$ 0,00 de US$ 5,00" || h.ModelDailyCost != 5 {
		t.Fatal(h.ModelText)
	}
	if !strings.Contains(h.AnswererReason, "Nenhuma conta com o papel de coordenação está disponível como reserva") {
		t.Fatal(h.AnswererReason)
	}
	if b, _ := json.Marshal(h); strings.Contains(string(b), llmtest.Key) {
		t.Fatal(string(b))
	}
	// Answered by the accounts by the settings: the model line says so, and nobody answers without one.
	setMode(t, e, core.CoordinatorShadow, func(set *core.Settings) { set.CoordinatorAnswerer = core.AnswerByAgents })
	if h = e.CoordinatorHealth(); h.ModelAnswers || h.Answerer != AnswererNobody || !strings.HasSuffix(h.ModelText, "não analisa paradas: quem responde são as contas de agente") {
		t.Fatalf("%+v", h)
	}
	// Unavailable: until when and why; the stops have nobody without an account.
	setMode(t, e, core.CoordinatorShadow, func(set *core.Settings) { set.CoordinatorAnswerer = core.AnswerByModel })
	e.modelDown("a chave da OpenRouter foi recusada")
	if h = e.CoordinatorHealth(); h.ModelDownUntil == "" || h.ModelDownReason != "a chave da OpenRouter foi recusada" || h.Answerer != AnswererNobody || !strings.Contains(h.AnswererReason, "o modelo está indisponível até") {
		t.Fatalf("%+v", h)
	}
}

// The alert goes once per episode to the webhook of the installation, with a system event: not on
// every round, again after the episode ends and comes back, and never during a drain.
func TestCoordinatorAlertOncePerEpisode(t *testing.T) {
	s, _ := waitingSetup(t)
	s.e.NotifyDefault = otherHook
	look := func() {
		s.e.mu.Lock()
		s.e.healthLooked = time.Time{}
		s.e.mu.Unlock()
		tick(s.e)
	}
	toInstallation := func() []chatMessage {
		out := []chatMessage{}
		for _, m := range s.chat.messages() {
			if m.space == "BBBBoutro" {
				out = append(out, m)
			}
		}
		return out
	}
	look()
	look()
	waitMessages(s.chat, 3)
	got := toInstallation()
	if len(got) != 1 || !strings.Contains(got[0].text, "*Coordenador sem analisar paradas*: 1 parada espera a análise do coordenador há 42 min") ||
		!strings.Contains(got[0].text, "Motivo: Nenhuma conta com o papel de coordenação está livre: 1 pausada por limite de uso") || strings.Contains(got[0].text, "chave-secreta") {
		t.Fatalf("%+v", got)
	}
	events := systemEvents(t, s.e, core.NoticeCoordinatorLate)
	if len(events) != 1 || !strings.Contains(events[0].Message, "1 parada espera a análise do coordenador há 42 min") {
		t.Fatalf("%+v", events)
	}
	if h := s.e.CoordinatorHealth(); !h.Alert || h.AlertSince == "" || h.Tone != "fail" {
		t.Fatalf("%+v", h)
	}
	// The episode ends: the account comes back and the analysis runs.
	s.e.Store.Put("agent", s.coord.ID, s.coord)
	look()
	look()
	if h := s.e.CoordinatorHealth(); h.Alert || h.Waiting != 0 {
		t.Fatalf("%+v", h)
	}
	// It comes back, during a drain: nothing.
	d := load(t, s.e, s.d.ID)
	stop(t, s.e, &d, "limite de tempo da etapa esgotado (5 min)")
	coord := s.coord
	coord.CooldownUntil = time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
	s.e.Store.Put("agent", coord.ID, coord)
	c := coordinations(t, s.e, d.ID)[0]
	c.CreatedAt = time.Now().Add(-20 * time.Minute).UTC().Format(time.RFC3339Nano)
	s.e.Store.Put(core.CoordinationKind, c.ID, c)
	if _, err := s.e.Drain(time.Hour, false, "Ana"); err != nil {
		t.Fatal(err)
	}
	look()
	if n := len(systemEvents(t, s.e, core.NoticeCoordinatorLate)); n != 1 {
		t.Fatalf("an alert during a drain: %d", n)
	}
	// After the drain: a new episode, a new notice.
	s.e.ResumeDrain("Ana")
	look()
	if n := len(systemEvents(t, s.e, core.NoticeCoordinatorLate)); n != 2 {
		t.Fatalf("a new episode: %d", n)
	}
	waitMessages(s.chat, 10)
	if got = toInstallation(); len(got) != 2 {
		t.Fatalf("%+v", got)
	}
}

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

// coordRunner answers the coordinations as a fake harness; every other stage goes to fakeRunner.
type coordRunner struct {
	*fakeRunner
	mu       sync.Mutex
	requests []runner.Request
	answer   func(req runner.Request) (core.Report, error)
	block    bool // waits for the deadline of the coordination
	// code answers the questions about the code the model commissions (codeask.go).
	code func(ctx context.Context, req runner.Request) (core.Report, error)
}

func (r *coordRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	if req.Run.Stage != core.Coordination {
		return r.fakeRunner.Execute(ctx, req)
	}
	r.mu.Lock()
	r.requests = append(r.requests, req)
	r.mu.Unlock()
	if req.CodeQuestion && r.code != nil {
		rep, err := r.code(ctx, req)
		return runner.Result{Report: rep}, err
	}
	if r.block {
		<-ctx.Done()
		return runner.Result{}, ctx.Err()
	}
	rep, err := r.answer(req)
	return runner.Result{Report: rep}, err
}

func (r *coordRunner) calls() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.requests)
}

// recommend is the answer of the coordinator for the demand id at situation sit.
func recommend(sit core.Situation, act core.CoordAction) func(runner.Request) (core.Report, error) {
	return func(req runner.Request) (core.Report, error) {
		act := act
		act.DemandID = req.Demand.ID
		return core.Report{Verdict: "passed", Summary: "Analisei a parada.", Findings: []string{"O critério 3 não diz o que acontece com orçamentos aprovados."}, Coordination: &core.CoordinationAnswer{
			Situation: sit, Diagnosis: "O desenvolvimento passou do limite antigo da demanda.", History: "Primeira parada por tempo.",
			RootCause:      core.RootCause{Kind: "platform_limit", Explanation: "limite antigo", Evidence: []string{"demanda: limite da etapa 5 min", "produto: limite da etapa 120 min"}},
			Recommendation: core.Recommendation{Action: act, Why: "O trabalho estava avançando.", Expected: "A etapa termina.", Risk: "Pode estourar de novo."},
			Alternatives:   []core.Discarded{{Action: core.ActResume, WhyNot: "Com 5 minutos o estouro se repetiria."}}, Confidence: "high"}}, nil
	}
}

type coordSetup struct {
	e     *Engine
	d     *core.Demand
	a     core.Agent
	run   *coordRunner
	chat  *chat
	coord core.Agent
}

// coordFixture: the coordinator in shadow mode, an account with the role coordination besides the
// account of the stages, a webhook, and a demand stopped by the time limit of its stage while the
// registration already gives the stage 120 minutes.
func coordFixture(t *testing.T, mutate ...func(*core.Settings)) coordSetup {
	t.Helper()
	e, d, a, f, c := notifyFixture(t)
	set := core.DefaultSettings
	set.CoordinatorMode = core.CoordinatorShadow
	for _, m := range mutate {
		m(&set)
	}
	if err := e.Store.Put(core.SettingsKind, core.SettingsID, set); err != nil {
		t.Fatal(err)
	}
	e.Store.Put("agent", a.ID, a)
	coord := a
	coord.ID, coord.Name, coord.Roles = "conta-coordenacao", "Conta C", []core.Stage{core.Coordination}
	e.Store.Put("agent", coord.ID, coord)
	var p core.Product
	e.Store.Get("product", d.ProductID, &p)
	p.StageTimeoutMinutes = 120
	e.Store.Put("product", p.ID, p)
	r := &coordRunner{fakeRunner: f, answer: recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActApplyLimits})}
	e.Runner = r
	stop(t, e, d, "limite de tempo da etapa esgotado (5 min)")
	return coordSetup{e: e, d: d, a: a, run: r, chat: c, coord: coord}
}

// stop leaves the demand failed with message, as Step does, and calls the person.
func stop(t *testing.T, e *Engine, d *core.Demand, message string) {
	t.Helper()
	d.Status, d.Error, d.Stage = "failed", message, core.Development
	if err := e.Store.Put("demand", d.ID, d); err != nil {
		t.Fatal(err)
	}
	e.waitHuman(*d, "error", message)
}

func coordinations(t *testing.T, e *Engine, id string) []core.CoordinationDoc {
	t.Helper()
	list, err := e.Store.Coordinations(id)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func waitMessages(c *chat, n int) []chatMessage {
	for i := 0; i < 100 && len(c.messages()) < n; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	return c.messages()
}

func demandJSON(t *testing.T, e *Engine, id string) string {
	t.Helper()
	d := load(t, e, id)
	b, _ := json.Marshal(d)
	return string(b)
}

// In shadow mode a stop gets a coordination: a read-only agent with the role coordination reads the
// dossier in a Linux container and recommends; the demand stays as it was, the notice waits for the
// recommendation and carries it, and the history says what was recommended.
func TestShadowCoordinatorRecommendsWithoutChangingTheDemand(t *testing.T) {
	s := coordFixture(t)
	before := demandJSON(t, s.e, s.d.ID)
	if got := s.chat.messages(); len(got) != 0 {
		t.Fatalf("the notice did not wait for the coordination: %+v", got)
	}
	list := coordinations(t, s.e, s.d.ID)
	if len(list) != 1 || list[0].Status != core.CoordQueued || list[0].Situation != core.SitStageTimeout || list[0].Notice == nil {
		t.Fatalf("%+v", list)
	}
	tick(s.e)
	list = coordinations(t, s.e, s.d.ID)
	c := list[0]
	if c.Status != core.CoordDone || c.Answer == nil || c.AgentID != s.coord.ID || c.RunID == "" || c.Notice != nil {
		t.Fatalf("%+v", c)
	}
	if after := demandJSON(t, s.e, s.d.ID); after != before {
		t.Fatalf("the coordination changed the demand:\n%s\n%s", before, after)
	}
	req := s.run.requests[0]
	if req.Agent.ID != s.coord.ID || req.Demand.Product.Platform != "linux" || req.Demand.Product.Checks != nil || req.Dossier["demanda.json"] == nil || req.Dossier["politicas.json"] == nil || !strings.Contains(req.Prompt, s.d.ID) {
		t.Fatalf("%+v", req)
	}
	for name, b := range req.Dossier {
		for _, secret := range []string{"test-secret-not-real", "chave-secreta-de-teste", "token-secreto-de-teste"} {
			if strings.Contains(string(b), secret) {
				t.Fatalf("%s carries a secret", name)
			}
		}
	}
	if runs, _ := s.e.Store.Runs(s.d.ID); len(runs) != 0 {
		t.Fatalf("the run of the coordination is not a run of the demand: %+v", runs)
	}
	events := allEvents(t, s.e)
	if !strings.Contains(events, "coordination Coordenador: O desenvolvimento passou do limite antigo da demanda. Recomendação: aplicar os limites") || !strings.Contains(events, "Confiança alta.") {
		t.Fatal(events)
	}
	got := waitMessages(s.chat, 1)
	if len(got) != 1 || !strings.Contains(got[0].text, "Recomendação do coordenador: aplicar os limites") || !strings.Contains(got[0].text, "limite de tempo da etapa esgotado") {
		t.Fatalf("%+v", got)
	}
	// The coordination of now is the one of this stop.
	if cur, ok := s.e.CurrentCoordination(load(t, s.e, s.d.ID)); !ok || cur.ID != c.ID {
		t.Fatalf("%+v %v", cur, ok)
	}
}

// Off (the default), nothing of it happens: no coordination, no agent, the notice goes at once.
func TestCoordinatorOffDoesNothing(t *testing.T) {
	e, d, a, f, c := notifyFixture(t)
	r := &coordRunner{fakeRunner: f, answer: recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActApplyLimits})}
	e.Runner = r
	coord := a
	coord.ID, coord.Roles = "conta-coordenacao", []core.Stage{core.Coordination}
	e.Store.Put("agent", coord.ID, coord)
	stop(t, e, d, "limite de tempo da etapa esgotado (5 min)")
	tick(e)
	if list := coordinations(t, e, d.ID); len(list) != 0 || r.calls() != 0 {
		t.Fatalf("%+v %d", list, r.calls())
	}
	if got := waitMessages(c, 1); len(got) != 1 || strings.Contains(got[0].text, "coordenador") {
		t.Fatalf("%+v", got)
	}
}

// Without an account with the role, the stop goes on as before.
func TestCoordinatorWithoutAccountDoesNotRun(t *testing.T) {
	e, d, _, f, c := notifyFixture(t)
	set := core.DefaultSettings
	set.CoordinatorMode = core.CoordinatorShadow
	e.Store.Put(core.SettingsKind, core.SettingsID, set)
	e.Runner = &coordRunner{fakeRunner: f}
	stop(t, e, d, "limite de tempo da etapa esgotado (5 min)")
	if list := coordinations(t, e, d.ID); len(list) != 0 || e.CoordinatorReady() {
		t.Fatalf("%+v", list)
	}
	if got := waitMessages(c, 1); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
}

// Usage limit and refused credential are resolved by phase 0: no coordination.
func TestAccountFailuresAreNotCoordinated(t *testing.T) {
	s := coordFixture(t)
	tick(s.e)
	d := load(t, s.e, s.d.ID)
	stop(t, s.e, &d, "a conta atingiu o limite de uso (usage limit)")
	if list := coordinations(t, s.e, d.ID); len(list) != 1 {
		t.Fatalf("%+v", list)
	}
}

// A new stop supersedes the coordination still open; a stop that ended supersedes it too.
func TestNewStopSupersedesTheOpenCoordination(t *testing.T) {
	s := coordFixture(t)
	d := load(t, s.e, s.d.ID)
	stop(t, s.e, &d, "parecer inválido: falta o campo verdict")
	list := coordinations(t, s.e, d.ID)
	if len(list) != 2 || list[0].Status != core.CoordQueued || list[0].Situation != core.SitReportRejected || list[1].Status != core.CoordSuperseded {
		t.Fatalf("%+v", list)
	}
	// The demand left the stop (a person resumed it) before the coordination started.
	d.Status, d.Error = "queued", ""
	s.e.Store.Put("demand", d.ID, d)
	s.e.mu.Lock()
	s.e.coordTick(context.Background(), nil)
	s.e.mu.Unlock()
	if list = coordinations(t, s.e, d.ID); list[0].Status != core.CoordSuperseded || s.run.calls() != 0 {
		t.Fatalf("%+v", list)
	}
}

// Ceilings: per demand per day and per hour in the installation; past them the stop goes on
// without a coordination, with its notice at once.
func TestCoordinationCeilings(t *testing.T) {
	s := coordFixture(t, func(set *core.Settings) { set.CoordinatorPerDemand, set.CoordinatorPerHour = 2, 3 })
	tick(s.e)
	d := load(t, s.e, s.d.ID)
	stop(t, s.e, &d, "limite de tempo da etapa esgotado (5 min)")
	tick(s.e)
	stop(t, s.e, &d, "limite de tempo da etapa esgotado (5 min)")
	if list := coordinations(t, s.e, d.ID); len(list) != 2 || s.run.calls() != 2 {
		t.Fatalf("per demand: %d %d", len(list), s.run.calls())
	}
	if got := waitMessages(s.chat, 3); len(got) != 3 {
		t.Fatalf("the notice past the ceiling: %+v", got)
	}
	// Another demand takes the third of the hour; a third one finds the ceiling.
	other := func() *core.Demand {
		o := *s.d
		o.ID = core.ID()
		return &o
	}
	o1, o2 := other(), other()
	stop(t, s.e, o1, "limite de tempo da etapa esgotado (5 min)")
	tick(s.e)
	stop(t, s.e, o2, "limite de tempo da etapa esgotado (5 min)")
	if len(coordinations(t, s.e, o1.ID)) != 1 || len(coordinations(t, s.e, o2.ID)) != 0 {
		t.Fatal("per hour")
	}
}

// quickRetries makes the waits between the runs of a coordination zero and its minute short, for the
// duration of the test.
func quickRetries(t *testing.T, minute time.Duration) {
	t.Helper()
	waits, m := coordRetryWaits, coordMinute
	coordRetryWaits, coordMinute = []time.Duration{0, 0}, minute
	t.Cleanup(func() { coordRetryWaits, coordMinute = waits, m })
}

// A coordination that fails, answers out of the rules or runs out of time is tried again, up to
// coordMaxRuns runs, and then only writes an event: the demand stays as it was, and the notice goes
// without a recommendation, once, at the first failure.
func TestFailedCoordinationLeavesTheDemandAlone(t *testing.T) {
	for name, set := range map[string]func(*coordRunner){
		"error": func(r *coordRunner) {
			r.answer = func(runner.Request) (core.Report, error) { return core.Report{}, errors.New("o harness caiu") }
		},
		"out of rules": func(r *coordRunner) {
			r.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActMoreCycles, N: 9})
		},
		"other demand": func(r *coordRunner) {
			r.answer = recommend(core.SitCycleLimit, core.CoordAction{Action: core.ActResume})
		},
		"blocked": func(r *coordRunner) {
			r.answer = func(runner.Request) (core.Report, error) {
				return core.Report{Verdict: "blocked", Summary: "Sem acesso."}, nil
			}
		},
		"deadline": func(r *coordRunner) { r.block = true },
	} {
		t.Run(name, func(t *testing.T) {
			// The minute of the limit of a run is 200 ms here: "deadline" runs out of it.
			quickRetries(t, 200*time.Millisecond)
			s := coordFixture(t, func(set *core.Settings) { set.CoordinatorMinutes = 1 })
			set(s.run)
			before := demandJSON(t, s.e, s.d.ID)
			for i := 1; i < coordMaxRuns; i++ {
				tick(s.e)
				c := coordinations(t, s.e, s.d.ID)[0]
				if c.Status != core.CoordQueued || c.Tries != i || len(c.Failures) != i || c.Failures[i-1].Reason == "" || c.AgentID != "" {
					t.Fatalf("run %d: %+v", i, c)
				}
			}
			tick(s.e)
			c := coordinations(t, s.e, s.d.ID)[0]
			if c.Status != core.CoordFailed || c.Answer != nil || c.Error == "" || c.Tries != coordMaxRuns || s.run.calls() != coordMaxRuns {
				t.Fatalf("%+v %d", c, s.run.calls())
			}
			if name == "deadline" && !strings.Contains(c.Error, "passou do prazo de 1 min") {
				t.Fatal(c.Error)
			}
			if events := allEvents(t, s.e); strings.Count(events, "coordination_retry A análise do coordenador falhou") != coordMaxRuns-1 {
				t.Fatal(events)
			}
			if after := demandJSON(t, s.e, s.d.ID); after != before {
				t.Fatalf("changed:\n%s\n%s", before, after)
			}
			if events := allEvents(t, s.e); !strings.Contains(events, "coordination_failed O coordenador não conseguiu analisar esta parada:") {
				t.Fatal(events)
			}
			if got := waitMessages(s.chat, 2); len(got) != 1 || strings.Contains(got[0].text, "Recomendação") {
				t.Fatalf("%+v", got)
			}
			s.e.mu.Lock()
			n := len(s.e.active)
			s.e.mu.Unlock()
			if n != 0 {
				t.Fatal("the coordination kept its place")
			}
		})
	}
}

// The notice waits for the coordination NoticeHold at most. Arriving before, the notice goes at
// once with the recommendation; late, the notice goes at NoticeHold without it and the answer,
// when it comes, reaches the history only. Either way the person gets one notice.
func TestNoticeWaitsForTheCoordinationTwoMinutesAtMost(t *testing.T) {
	t.Run("before", func(t *testing.T) {
		s := coordFixture(t)
		tick(s.e)
		tick(s.e)
		got := waitMessages(s.chat, 2)
		if len(got) != 1 || !strings.Contains(got[0].text, "Recomendação do coordenador:") {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("late", func(t *testing.T) {
		s := coordFixture(t)
		// No account free yet, past the hold: the notice goes without the recommendation and the
		// coordination stays in the queue.
		c := coordinations(t, s.e, s.d.ID)[0]
		c.CreatedAt = time.Now().Add(-NoticeHold - time.Second).UTC().Format(time.RFC3339Nano)
		s.e.Store.Put(core.CoordinationKind, c.ID, c)
		s.e.mu.Lock()
		s.e.coordTick(context.Background(), nil)
		s.e.mu.Unlock()
		got := waitMessages(s.chat, 1)
		if len(got) != 1 || strings.Contains(got[0].text, "Recomendação") || !strings.Contains(got[0].text, "limite de tempo da etapa esgotado") {
			t.Fatalf("%+v", got)
		}
		if c = coordinations(t, s.e, s.d.ID)[0]; c.Status != core.CoordQueued || c.Notice != nil {
			t.Fatalf("%+v", c)
		}
		// The answer comes: it is in the history, and no second notice goes.
		tick(s.e)
		if c = coordinations(t, s.e, s.d.ID)[0]; c.Status != core.CoordDone {
			t.Fatalf("%+v", c)
		}
		if events := allEvents(t, s.e); !strings.Contains(events, "coordination Coordenador:") {
			t.Fatal(events)
		}
		if got = waitMessages(s.chat, 2); len(got) != 1 {
			t.Fatalf("a second notice: %+v", got)
		}
	})
	t.Run("restart", func(t *testing.T) {
		// The controller stopped with the coordination running and the notice held; it starts
		// again past the hold: the notice goes once, then the coordination runs.
		s := coordFixture(t)
		c := coordinations(t, s.e, s.d.ID)[0]
		c.Status, c.AgentID, c.RunID, c.StartedAt = core.CoordRunning, s.coord.ID, "r1", core.Now()
		c.CreatedAt = time.Now().Add(-NoticeHold - time.Minute).UTC().Format(time.RFC3339Nano)
		s.e.Store.Put(core.CoordinationKind, c.ID, c)
		if err := s.e.recoverCoordinations(); err != nil {
			t.Fatal(err)
		}
		tick(s.e)
		tick(s.e)
		if c = coordinations(t, s.e, s.d.ID)[0]; c.Status != core.CoordDone || c.Notice != nil {
			t.Fatalf("%+v", c)
		}
		got := waitMessages(s.chat, 2)
		if len(got) != 1 || strings.Contains(got[0].text, "Recomendação") {
			t.Fatalf("%+v", got)
		}
	})
}

// A queued coordination never gives up because no account was free: an hour after its stop, with the
// only account with the role paused by its usage limit, it is still in the queue (the notice of the
// stop went without it); once the account is back it runs, and its limit counts from its start.
func TestQueuedCoordinationWaitsForAnAccount(t *testing.T) {
	quickRetries(t, 300*time.Millisecond)
	s := coordFixture(t, func(set *core.Settings) { set.CoordinatorMinutes = 1 })
	coord := s.coord
	coord.CooldownUntil = time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
	s.e.Store.Put("agent", coord.ID, coord)
	c := coordinations(t, s.e, s.d.ID)[0]
	c.CreatedAt = time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)
	s.e.Store.Put(core.CoordinationKind, c.ID, c)
	tick(s.e)
	tick(s.e)
	if c = coordinations(t, s.e, s.d.ID)[0]; c.Status != core.CoordQueued || c.Error != "" || c.Notice != nil || s.run.calls() != 0 {
		t.Fatalf("%+v", c)
	}
	if got := waitMessages(s.chat, 1); len(got) != 1 || strings.Contains(got[0].text, "Recomendação") {
		t.Fatalf("%+v", got)
	}
	// The account comes back; the run takes 100 ms of its 300 ms, an hour after the stop.
	coord.CooldownUntil = ""
	s.e.Store.Put("agent", coord.ID, coord)
	answer := s.run.answer
	s.run.answer = func(req runner.Request) (core.Report, error) {
		time.Sleep(100 * time.Millisecond)
		return answer(req)
	}
	tick(s.e)
	if c = coordinations(t, s.e, s.d.ID)[0]; c.Status != core.CoordDone || c.Answer == nil || s.run.calls() != 1 {
		t.Fatalf("%+v", c)
	}
}

// A restart leaves no coordination running: the cut run goes back to the queue at once, counted as a
// try with its reason; one already at its last try fails. The tries and the waits of the queued ones
// stay.
func TestRestartLeavesNoCoordinationStuck(t *testing.T) {
	s := coordFixture(t)
	c := coordinations(t, s.e, s.d.ID)[0]
	c.Status, c.AgentID, c.RunID, c.StartedAt = core.CoordRunning, s.coord.ID, "r1", core.Now()
	s.e.Store.Put(core.CoordinationKind, c.ID, c)
	old := core.CoordinationDoc{ID: "antiga", DemandID: "outra", Status: core.CoordRunning, Tries: coordMaxRuns - 1, CreatedAt: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)}
	s.e.Store.Put(core.CoordinationKind, old.ID, old)
	later := time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339Nano)
	waiting := core.CoordinationDoc{ID: "esperando", DemandID: "mais-uma", Status: core.CoordQueued, Tries: 1, NotBefore: later,
		Failures: []core.CoordFailure{{At: core.Now(), Reason: "o harness caiu"}}, CreatedAt: core.Now()}
	s.e.Store.Put(core.CoordinationKind, waiting.ID, waiting)
	if err := s.e.recoverCoordinations(); err != nil {
		t.Fatal(err)
	}
	if c = coordinations(t, s.e, s.d.ID)[0]; c.Status != core.CoordQueued || c.AgentID != "" || c.Tries != 1 || c.NotBefore != "" || len(c.Failures) != 1 || !strings.Contains(c.Failures[0].Reason, "reiniciou") {
		t.Fatalf("%+v", c)
	}
	if o := coordinations(t, s.e, "outra")[0]; o.Status != core.CoordFailed || !strings.Contains(o.Error, "reiniciou") {
		t.Fatalf("%+v", o)
	}
	if w := coordinations(t, s.e, "mais-uma")[0]; w.Status != core.CoordQueued || w.Tries != 1 || w.NotBefore != later || len(w.Failures) != 1 {
		t.Fatalf("%+v", w)
	}
}

// A run that failed waits before the next one: the queue skips it until its moment, across a restart.
func TestRetryWaitsItsMoment(t *testing.T) {
	s := coordFixture(t)
	answer := s.run.answer
	s.run.answer = func(runner.Request) (core.Report, error) { return core.Report{}, errors.New("o harness caiu") }
	tick(s.e)
	c := coordinations(t, s.e, s.d.ID)[0]
	next, err := time.Parse(time.RFC3339Nano, c.NotBefore)
	if c.Status != core.CoordQueued || c.Tries != 1 || err != nil || next.Sub(time.Now()) < time.Minute || next.Sub(time.Now()) > coordRetryWaits[0] {
		t.Fatalf("%+v", c)
	}
	if events := allEvents(t, s.e); !strings.Contains(events, "coordination_retry A análise do coordenador falhou (o harness caiu). Nova tentativa às") || !strings.Contains(events, "a 2 de 3") {
		t.Fatal(events)
	}
	s.run.answer = answer
	if err := s.e.recoverCoordinations(); err != nil {
		t.Fatal(err)
	}
	tick(s.e)
	if c = coordinations(t, s.e, s.d.ID)[0]; c.Status != core.CoordQueued || s.run.calls() != 1 {
		t.Fatalf("ran before its moment: %+v", c)
	}
	c.NotBefore = time.Now().Add(-time.Second).UTC().Format(time.RFC3339Nano)
	s.e.Store.Put(core.CoordinationKind, c.ID, c)
	tick(s.e)
	if c = coordinations(t, s.e, s.d.ID)[0]; c.Status != core.CoordDone || c.Tries != 1 || c.NotBefore != "" || s.run.calls() != 2 {
		t.Fatalf("%+v", c)
	}
}

func ana(perms ...string) Actor {
	if len(perms) == 0 {
		perms = []string{core.PermDemandsOperate, core.PermDemandsDecide}
	}
	return Actor{Kind: ActorHuman, Name: "Ana", Via: core.ViaScreen, Permissions: perms}
}

func outcome(t *testing.T, e *Engine, id string) *core.CoordinationOutcome {
	t.Helper()
	for _, c := range coordinations(t, e, id) {
		if c.Status == core.CoordDone {
			return c.Outcome
		}
	}
	t.Fatal("no ready coordination")
	return nil
}

// Applying a safe recommendation runs the action through Execute with the permission the action
// asks of a person, records who did it and by which way, and that it followed the recommendation.
func TestApplyRecommendationFollowsIt(t *testing.T) {
	s := coordFixture(t)
	tick(s.e)
	c := coordinations(t, s.e, s.d.ID)[0]
	ctx := context.Background()
	if _, err := s.e.ApplyRecommendation(ctx, s.d.ID, c.ID, ana(core.PermDemandsDecide)); !errors.Is(err, ErrForbidden) {
		t.Fatalf("without demands.operate: %v", err)
	}
	if _, err := s.e.ApplyRecommendation(ctx, s.d.ID, "outra", ana()); !errors.Is(err, ErrStaleRecommendation) {
		t.Fatalf("another coordination: %v", err)
	}
	d, err := s.e.ApplyRecommendation(ctx, s.d.ID, c.ID, ana())
	if err != nil || d.Status != "queued" || d.Product.StageTimeoutMinutes != 120 {
		t.Fatalf("%+v %v", d, err)
	}
	o := outcome(t, s.e, s.d.ID)
	if o == nil || o.DecidedBy != "Ana" || o.Via != core.ViaScreen || o.Agreed == nil || !*o.Agreed || o.Action.Action != core.ActApplyLimits {
		t.Fatalf("%+v", o)
	}
	events, _ := s.e.Store.Events(s.d.ID, 0)
	marked, said := false, false
	for _, ev := range events {
		marked = marked || (ev.Kind == "limits" && ev.Actor == "Ana" && ev.Via == core.ViaScreen)
		said = said || (ev.Kind == "coordination_outcome" && ev.Message == "Ana seguiu a recomendação do coordenador.")
	}
	if !marked || !said {
		t.Fatalf("%+v", events)
	}
	// The stop is over: there is nothing more to apply.
	if _, err := s.e.ApplyRecommendation(ctx, s.d.ID, c.ID, ana()); !errors.Is(err, ErrNoRecommendation) {
		t.Fatal(err)
	}
}

// A person who decides otherwise is recorded as such, with what was recommended.
func TestDecidingOtherwiseIsRecorded(t *testing.T) {
	s := coordFixture(t)
	tick(s.e)
	if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActGuide, Demand: s.d.ID, Text: "Use a base de homologação."}, ana()); err != nil {
		t.Fatal(err)
	}
	o := outcome(t, s.e, s.d.ID)
	if o == nil || o.Agreed == nil || *o.Agreed || o.Action.Action != core.ActGuide || o.Action.Text != "Use a base de homologação." {
		t.Fatalf("%+v", o)
	}
	if events := allEvents(t, s.e); !strings.Contains(events, "coordination_outcome Ana decidiu diferente da recomendação do coordenador, que era: aplicar os limites") {
		t.Fatal(events)
	}
}

// "Não aplicar" is recorded with its reason; the stop stays open for the decision.
func TestDecliningIsRecorded(t *testing.T) {
	s := coordFixture(t)
	tick(s.e)
	c := coordinations(t, s.e, s.d.ID)[0]
	if err := s.e.DeclineRecommendation(s.d.ID, c.ID, "vou ajustar o cadastro antes", ana(core.PermDemandsDecide)); !errors.Is(err, ErrForbidden) {
		t.Fatalf("without the permission of the action: %v", err)
	}
	if err := s.e.DeclineRecommendation(s.d.ID, c.ID, "vou ajustar o cadastro antes", ana()); err != nil {
		t.Fatal(err)
	}
	o := outcome(t, s.e, s.d.ID)
	if o == nil || !o.Declined || o.Agreed == nil || *o.Agreed || o.Reason != "vou ajustar o cadastro antes" {
		t.Fatalf("%+v", o)
	}
	if d := load(t, s.e, s.d.ID); d.Status != "failed" {
		t.Fatalf("%+v", d)
	}
	if events := allEvents(t, s.e); !strings.Contains(events, "coordination_outcome Ana não aplicou a recomendação do coordenador: “vou ajustar o cadastro antes”.") {
		t.Fatal(events)
	}
}

// Only a safe recommendation is applied by a click; judgment and situations of a person only are
// decided in the decision of the stop.
func TestOnlySafeRecommendationsAreApplied(t *testing.T) {
	s := coordFixture(t)
	s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActGuide, Text: "Use a base de homologação.", Strategy: core.StrategyIsolateTestData})
	tick(s.e)
	c := coordinations(t, s.e, s.d.ID)[0]
	if _, err := s.e.ApplyRecommendation(context.Background(), s.d.ID, c.ID, ana()); !errors.Is(err, ErrNotSafe) {
		t.Fatalf("judgment: %v", err)
	}
	// A proposal awaiting approval gets only a summary.
	d := load(t, s.e, s.d.ID)
	d.Status, d.Error = core.AwaitingApproval, ""
	s.e.Store.Put("demand", d.ID, d)
	s.run.answer = recommend(core.SitAwaitingApproval, core.CoordAction{Action: core.ActNone})
	s.e.waitHuman(d, core.AwaitingApproval, "Proposta pronta.")
	tick(s.e)
	c = coordinations(t, s.e, d.ID)[0]
	if c.Status != core.CoordDone || c.Situation != core.SitAwaitingApproval || len(c.Findings) != 1 {
		t.Fatalf("%+v", c)
	}
	if _, err := s.e.ApplyRecommendation(context.Background(), d.ID, c.ID, ana()); !errors.Is(err, ErrNoRecommendation) {
		t.Fatalf("human: %v", err)
	}
	if events := allEvents(t, s.e); !strings.Contains(events, "coordination Resumo do coordenador:") {
		t.Fatal(events)
	}
}

// The coordinator does not act in this phase.
func TestCoordinatorActorIsRefused(t *testing.T) {
	s := coordFixture(t)
	if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActResume, Demand: s.d.ID}, Actor{Kind: ActorCoordinator, Name: "Coordenador"}); !errors.Is(err, ErrCoordinatorActs) {
		t.Fatal(err)
	}
	if _, err := s.e.Execute(context.Background(), Action{Kind: "prove_everything", Demand: s.d.ID}, ana()); !errors.Is(err, ErrUnknownAction) {
		t.Fatal(err)
	}
}

// The dossier carries the demand, its events and runs, the stops and the accounts, without
// credentials, webhooks or values of test environments.
func TestDossierLeavesSecretsOut(t *testing.T) {
	s := coordFixture(t)
	s.e.Store.Event(s.d.ID, "notice_failed", "Aviso não enviado para "+testHook)
	dossier, err := s.e.Dossier(context.Background(), s.d.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"demanda.json", "eventos.jsonl", "execucoes.jsonl", "paradas.json", "contas.json", "fila.json", "produto.json", "politicas.json"} {
		if dossier.Files[name] == nil {
			t.Fatalf("missing %s", name)
		}
	}
	// Without an authorization, the mode and the ceilings in words and an empty list.
	if pol := string(dossier.Files["politicas.json"]); !strings.Contains(pol, `"autorizacoes": []`) || !strings.Contains(pol, "Só recomenda") {
		t.Fatalf("%s", pol)
	}
	for name, b := range dossier.Files {
		for _, secret := range []string{"chave-secreta-de-teste", "token-secreto-de-teste", "test-secret-not-real", s.a.CredentialID} {
			if strings.Contains(string(b), secret) {
				t.Fatalf("%s carries %q", name, secret)
			}
		}
	}
	if len(dossier.Stops) != 1 || dossier.Stops[0].Situation != core.SitStageTimeout {
		t.Fatalf("%+v", dossier.Stops)
	}
}

// The account of the coordination runs with the model of the role when it has one (a stronger model
// to analyse and decide); the account keeps its own model, which its other roles use.
func TestCoordinationUsesTheModelOfTheRole(t *testing.T) {
	s := coordFixture(t)
	s.coord.Model, s.coord.RoleModels = "modelo-da-conta", map[core.Stage]string{core.Coordination: "modelo-forte"}
	if err := s.e.Store.Put("agent", s.coord.ID, s.coord); err != nil {
		t.Fatal(err)
	}
	tick(s.e)
	if s.run.calls() != 1 {
		t.Fatal(s.run.calls())
	}
	if req := s.run.requests[0]; req.Agent.ID != s.coord.ID || req.Agent.Model != "modelo-forte" || req.Run.Stage != core.Coordination {
		t.Fatalf("%+v %+v", req.Agent, req.Run)
	}
	var saved core.Agent
	if err := s.e.Store.Get("agent", s.coord.ID, &saved); err != nil || saved.Model != "modelo-da-conta" || saved.ModelFor(core.Development) != "modelo-da-conta" {
		t.Fatalf("%+v %v", saved, err)
	}
}

// The coordination of an improvement with approved screens receives them, from the artifacts of the
// analysis that produced them, as a stage does: the executor refuses to run without them, and the
// stop would never be analysed.
func TestCoordinationReceivesTheApprovedScreens(t *testing.T) {
	s := coordFixture(t)
	tick(s.e)
	if s.run.calls() != 1 || s.run.requests[0].Screens != "" {
		t.Fatalf("screens folder without a visual proposal: %d %+v", s.run.calls(), s.run.requests)
	}
	s.d.Kind = core.Improvement
	s.d.Proposal = &core.DemandProposal{RunID: "analise-1", ApprovedBy: "Ana", ApprovedAt: core.Now(), Screens: []core.Screen{{Title: "Vendas", Description: "Nova coluna", After: core.VisualDir + "/depois-1.png"}}}
	stop(t, s.e, s.d, "limite de tempo da etapa esgotado (5 min)")
	tick(s.e)
	if s.run.calls() != 2 {
		t.Fatal(s.run.calls())
	}
	req := s.run.requests[1]
	if want := filepath.Join(s.e.Root, "runs", "analise-1", "output"); req.Screens != want {
		t.Fatalf("screens %q, want %q", req.Screens, want)
	}
	if req.Demand.Proposal == nil || len(req.Demand.Proposal.Screens) != 1 {
		t.Fatalf("the demand of the request lost its screens: %+v", req.Demand.Proposal)
	}
}

// From the tab Recomendações a person accepts a recommendation as the coordinator wrote it, also one
// of the class judgment: the orientation goes to the demand in the name of the person, with the
// permission the action asks. The coordination read must be named.
func TestAcceptRecommendationTakesJudgment(t *testing.T) {
	s := coordFixture(t)
	s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActGuide, Text: "Use a base de homologação.", Strategy: core.StrategyIsolateTestData})
	tick(s.e)
	c := coordinations(t, s.e, s.d.ID)[0]
	ctx := context.Background()
	if _, err := s.e.AcceptRecommendation(ctx, s.d.ID, "", ana()); !errors.Is(err, ErrStaleRecommendation) {
		t.Fatalf("without the coordination: %v", err)
	}
	if _, err := s.e.AcceptRecommendation(ctx, s.d.ID, c.ID, ana(core.PermDemandsOperate)); !errors.Is(err, ErrForbidden) {
		t.Fatalf("without demands.decide: %v", err)
	}
	d, err := s.e.AcceptRecommendation(ctx, s.d.ID, c.ID, ana())
	if err != nil || d.Status != "queued" || len(d.HumanNotes) != 1 || d.HumanNotes[0].Text != "Use a base de homologação." || d.HumanNotes[0].By != "Ana" {
		t.Fatalf("%+v %v", d, err)
	}
	o := outcome(t, s.e, s.d.ID)
	if o == nil || o.DecidedBy != "Ana" || o.Agreed == nil || !*o.Agreed || o.Action.Action != core.ActGuide || o.AppliedByPolicy != "" {
		t.Fatalf("%+v", o)
	}
	if events := allEvents(t, s.e); !strings.Contains(events, "coordination_outcome Ana seguiu a recomendação do coordenador.") {
		t.Fatal(events)
	}
	// The stop is over: nothing more to accept.
	if _, err := s.e.AcceptRecommendation(ctx, s.d.ID, c.ID, ana()); !errors.Is(err, ErrNoRecommendation) {
		t.Fatal(err)
	}
}

// Declining may name the action the coordinator should have recommended: another action of the
// situation, recorded in the outcome and in the history. The stop stays open.
func TestDecliningMaySuggestAnotherAction(t *testing.T) {
	s := coordFixture(t)
	tick(s.e)
	c := coordinations(t, s.e, s.d.ID)[0]
	// The recommended one, none, an action of another situation and a decision of a person only.
	for _, bad := range []string{core.ActApplyLimits, core.ActNone, core.ActMoreCycles, core.ActCancel} {
		if err := s.e.DeclineSuggesting(s.d.ID, c.ID, "", bad, ana()); !errors.Is(err, ErrNotSuggestible) {
			t.Fatalf("%s: %v", bad, err)
		}
	}
	if outcome(t, s.e, s.d.ID) != nil {
		t.Fatal("a refused suggestion left an outcome")
	}
	if err := s.e.DeclineSuggesting(s.d.ID, c.ID, "o limite já é o do cadastro", core.ActResume, ana()); err != nil {
		t.Fatal(err)
	}
	o := outcome(t, s.e, s.d.ID)
	if o == nil || !o.Declined || o.Suggested != core.ActResume || o.Reason != "o limite já é o do cadastro" || o.Agreed == nil || *o.Agreed {
		t.Fatalf("%+v", o)
	}
	if d := load(t, s.e, s.d.ID); d.Status != "failed" {
		t.Fatalf("%+v", d)
	}
	if events := allEvents(t, s.e); !strings.Contains(events, "não aplicou a recomendação do coordenador: “o limite já é o do cadastro”. Sugeriu no lugar: retomar a etapa como está.") {
		t.Fatal(events)
	}
}

// Accepting the recommendation of proving a preexisting problem asks for the proof in the name of
// the person. The proof does not decide the stop: no outcome is recorded and the decision waits.
func TestAcceptRecommendationAsksForTheProof(t *testing.T) {
	s, _ := proofFixture(t)
	s.run.answer = recommend(core.SitPreexisting, core.CoordAction{Action: core.ActProvePreexisting, N: 1})
	tick(s.e)
	d := load(t, s.e, s.d.ID)
	c, ok := s.e.CurrentCoordination(d)
	if !ok || c.Status != core.CoordDone || c.Answer.Recommendation.Action.Action != core.ActProvePreexisting {
		t.Fatalf("%+v", c)
	}
	got, err := s.e.AcceptRecommendation(context.Background(), d.ID, c.ID, ana())
	if err != nil || got.Preexisting.Items[0].Proof == nil || got.Preexisting.Items[0].Proof.Status != core.ProofQueued || got.Preexisting.Items[0].Proof.By != "Ana" {
		t.Fatalf("%+v %v", got.Preexisting, err)
	}
	var after core.CoordinationDoc
	if s.e.Store.Get(core.CoordinationKind, c.ID, &after); after.Outcome != nil {
		t.Fatalf("the proof decided the stop: %+v", after.Outcome)
	}
	if got.Status != core.PreexistingPending {
		t.Fatal(got.Status)
	}
	// This recommendation already started an action. Repeating its acceptance
	// is refused before a second proof can be queued, including after a restart.
	if _, err := s.e.AcceptRecommendation(context.Background(), d.ID, c.ID, ana()); !errors.Is(err, ErrStaleRecommendation) {
		t.Fatal(err)
	}
	proofs, err := s.e.Store.Proofs(d.ID, "")
	if err != nil || len(proofs) != 1 {
		t.Fatalf("duplicate proof: %+v %v", proofs, err)
	}
}

package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

// another is a copy of the demand of s, with a new id, in product p (empty: the same product).
func another(s coordSetup, p *core.Product) core.Demand {
	d := *s.d
	d.ID, d.Ref, d.Title, d.Error, d.PRURL = core.ID(), "", "Outra demanda", "", ""
	if p != nil {
		d.ProductID, d.Product = p.ID, *p
	}
	return d
}

// checkStop stops a new demand of the product of s by the time limit of the check unit, with a run
// whose unit ran for seconds and hit the limit.
func checkStop(t *testing.T, s coordSetup, seconds int) core.Demand {
	t.Helper()
	d := another(s, nil)
	s.e.Store.Put("demand", d.ID, d)
	r := core.Run{ID: core.ID(), DemandID: d.ID, Stage: core.Development, Status: "failed", StartedAt: core.Now(), FinishedAt: core.Now(),
		Checks: []core.CheckResult{{Name: "unit", Kind: "unit", DurationMS: int64(seconds) * 1000, TimedOut: true}}}
	s.e.Store.Put("run", r.ID, r)
	stop(t, s.e, &d, "limite de tempo da verificação esgotado: unit")
	return d
}

// bySituation answers each analysis with the situation of its stop and the action given.
func bySituation(act core.CoordAction, confidence string) func(runner.Request) (core.Report, error) {
	return func(req runner.Request) (core.Report, error) {
		return recommendWith(core.Classify(req.Demand, "", nil), act, confidence)(req)
	}
}

func recurringItems(t *testing.T, e *Engine, productID string) []core.RecurringCause {
	t.Helper()
	list, err := e.Store.RecurringCauses(productID)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func reevals(t *testing.T, e *Engine) []core.Reevaluation {
	t.Helper()
	return e.Reevaluations("")
}

// settle runs rounds of the queue until no analysis is queued or running (the account of the fixture
// takes one at a time).
func settle(t *testing.T, e *Engine) {
	t.Helper()
	for i := 0; i < 10; i++ {
		tick(e)
		open, err := e.Store.Coordinations("", core.CoordQueued, core.CoordRunning)
		if err != nil {
			t.Fatal(err)
		}
		if len(open) == 0 {
			return
		}
	}
	t.Fatal("analyses still open after 10 rounds")
}

// The same cause in three demands of the product within 24 hours is one item: it opens at the third,
// with one notice; it grows with the fourth without another notice; every analysis of a stop by it
// receives it with the instruction not to diagnose it again, and so does buscar_mesma_causa; it closes
// after seven days without a stop.
func TestRecurringCauseIsOneItem(t *testing.T) {
	s := coordFixture(t)
	d2 := another(s, nil)
	s.e.Store.Put("demand", d2.ID, d2)
	stop(t, s.e, &d2, "limite de tempo da etapa esgotado (5 min)")
	if items := recurringItems(t, s.e, s.d.ProductID); len(items) != 0 {
		t.Fatalf("opened at the second demand: %+v", items)
	}
	d3 := another(s, nil)
	s.e.Store.Put("demand", d3.ID, d3)
	stop(t, s.e, &d3, "limite de tempo da etapa esgotado (5 min)")
	items := recurringItems(t, s.e, s.d.ProductID)
	if len(items) != 1 || items[0].Status != core.RecurringOpen || len(items[0].Demands) != 3 || len(items[0].Stops) != 3 || items[0].Situation != core.SitStageTimeout {
		t.Fatalf("%+v", items)
	}
	if got := eventsOf(t, s.e, "", "recurring_cause"); len(got) != 1 || !strings.Contains(got[0].Message, "em 3 demandas") {
		t.Fatalf("%+v", got)
	}
	// The analyses: the item in the input, and the first diagnosis kept in it.
	settle(t, s.e)
	if s.run.calls() != 3 {
		t.Fatal(s.run.calls())
	}
	for _, r := range s.run.requests {
		if !strings.Contains(r.Prompt, "CAUSA RECORRENTE (contada pelo controlador)") || !strings.Contains(r.Prompt, "ausa recorrente já identificada: Tempo da etapa esgotado") ||
			!strings.Contains(r.Prompt, "proposta: nenhuma ainda; estado: aberta") || !strings.Contains(r.Prompt, "Não repita o diagnóstico desta causa") {
			t.Fatal(r.Prompt)
		}
	}
	if it := recurringItems(t, s.e, s.d.ProductID)[0]; it.Diagnosis == "" || it.DiagnosisCoordination == "" {
		t.Fatalf("%+v", it)
	}
	out, text, ok := callTool(t, s.e, CoordinatorCaller(d3.ID), "buscar_mesma_causa", `{}`)
	if list, _ := out["causa_recorrente"].([]any); !ok || len(list) != 1 || !strings.Contains(text, "causa recorrente já identificada") {
		t.Fatal(text)
	}
	// A person reads the recurring causes as the API gives them: who manages products or the coordinator,
	// every one; anyone else, only the one of the stop of now (the page of the demand).
	reader := PersonCaller("bruno", func(string) bool { return false })
	if out, text, _ := callTool(t, s.e, reader, "buscar_mesma_causa", `{"demanda":"`+d3.ID+`"}`); out["causa_recorrente"] == nil || out["aviso_causas"] != nil {
		t.Fatal(text)
	}
	moving := load(t, s.e, d3.ID)
	moving.Status, moving.Error = "running", ""
	s.e.Store.Put("demand", moving.ID, moving)
	if out, text, _ := callTool(t, s.e, reader, "buscar_mesma_causa", `{"demanda":"`+d3.ID+`"}`); out["causa_recorrente"] != nil || out["aviso_causas"] == nil {
		t.Fatal(text)
	}
	manager := PersonCaller("bruno", func(p string) bool { return p == core.PermProducts })
	if out, text, _ := callTool(t, s.e, manager, "buscar_mesma_causa", `{"demanda":"`+d3.ID+`"}`); out["causa_recorrente"] == nil || out["aviso_causas"] != nil {
		t.Fatal(text)
	}
	moving.Status, moving.Error = "failed", "limite de tempo da etapa esgotado (5 min)"
	s.e.Store.Put("demand", moving.ID, moving)
	// A fourth demand: the item grows, no new notice.
	d4 := another(s, nil)
	s.e.Store.Put("demand", d4.ID, d4)
	stop(t, s.e, &d4, "limite de tempo da etapa esgotado (5 min)")
	if items = recurringItems(t, s.e, s.d.ProductID); len(items) != 1 || len(items[0].Demands) != 4 {
		t.Fatalf("%+v", items)
	}
	if got := eventsOf(t, s.e, "", "recurring_cause"); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	if it, ok := s.e.RecurringOf(load(t, s.e, d4.ID), s.e.currentStop(d4.ID)); !ok || it.ID != items[0].ID {
		t.Fatal(ok)
	}
	// Seven days without a stop: closed.
	defer func(c func() time.Time) { recurringClock = c }(recurringClock)
	recurringClock = func() time.Time { return time.Now().Add(8 * 24 * time.Hour) }
	s.e.mu.Lock()
	s.e.recurringLooked = time.Time{}
	s.e.mu.Unlock()
	tick(s.e)
	if it := recurringItems(t, s.e, s.d.ProductID)[0]; it.Status != core.RecurringClosed || it.ClosedAt == "" {
		t.Fatalf("%+v", it)
	}
	if got := eventsOf(t, s.e, "", "recurring_cause"); len(got) != 2 || !strings.Contains(got[1].Message, "encerrada por inatividade") {
		t.Fatalf("%+v", got)
	}
}

// A check that ran out of time in three demands: the rule proposes, without a model, the longest
// duration on record plus 20%, rounded up to a minute; the item says so. A person applies it: the
// registration changes and the waiting stops are answered by rule (apply_limits, with the change in
// words), which acts or not by the level of trust, with no request to a model or an agent; the item is
// resolved.
func TestRegistryProposalByRuleAndItsApplication(t *testing.T) {
	for _, level := range []string{"shadow", core.TrustFull} {
		t.Run(level, func(t *testing.T) {
			var s coordSetup
			if level == core.TrustFull {
				s = fullFixture(t)
			} else {
				s = coordFixture(t)
			}
			// The analyses recommend the limits with low confidence: nothing acts before the change.
			s.run.answer = bySituation(core.CoordAction{Action: core.ActApplyLimits}, "low")
			demands := []core.Demand{checkStop(t, s, 61), checkStop(t, s, 65)}
			// One separately completed observation supports the proposed duration;
			// the interrupted samples alone cannot estimate a new limit.
			runs, _ := s.e.Store.Runs(demands[1].ID)
			complete := true
			runs[0].Checks[0].TimedOut = false
			runs[0].Checks[0].Passed = true
			runs[0].Checks[0].DurationComplete = &complete
			_ = s.e.Store.Put("run", runs[0].ID, runs[0])
			if list := s.e.RegistryProposals(s.d.ProductID); len(list) != 0 {
				t.Fatalf("%+v", list)
			}
			demands = append(demands, checkStop(t, s, 70))
			items := recurringItems(t, s.e, s.d.ProductID)
			list := s.e.RegistryProposals(s.d.ProductID)
			if len(items) != 1 || len(list) != 1 {
				t.Fatalf("%+v %+v", items, list)
			}
			r := list[0]
			if r.Kind != core.ProposeCheckLimit || r.Check != "unit" || r.Current != 60 || r.Seconds != 120 || r.Origin != core.ProposedByRule || r.Status != core.ProposalPending ||
				len(r.Recorded) != 3 || r.RecurringID != items[0].ID || items[0].Status != core.RecurringProposed || items[0].ProposalID != r.ID {
				t.Fatalf("%+v %+v", r, items[0])
			}
			if line := s.e.recurringLine(items[0]); !strings.Contains(line, "proposta: aumentar o limite de tempo da verificação unit de 60 para 120 s (aguardando uma pessoa)") {
				t.Fatal(line)
			}
			settle(t, s.e)
			calls := s.run.calls()
			for _, d := range demands {
				if load(t, s.e, d.ID).Status != "failed" {
					t.Fatal("acted before the change")
				}
			}
			// The coordinator never applies it; a person does.
			if _, _, err := s.e.ApplyRegistryProposal(r.ID, "", "Ana", "ana", nil); err != nil {
				t.Fatal(err)
			}
			var p core.Product
			s.e.Store.Get("product", s.d.ProductID, &p)
			if p.Checks[0].TimeoutSeconds != 120 {
				t.Fatalf("%+v", p.Checks)
			}
			if it := recurringItems(t, s.e, s.d.ProductID)[0]; it.Status != core.RecurringMitigated || it.ResolvedAt != "" || !strings.Contains(it.Resolution, "de 60 para 120 s") {
				t.Fatalf("%+v", it)
			}
			tick(s.e)
			if s.run.calls() != calls {
				t.Fatal("a derived event called the agent:", s.run.calls()-calls)
			}
			for _, d := range demands {
				c := coordinations(t, s.e, d.ID)[0]
				if c.Rule != core.RuleRegistry || c.Answer == nil || c.Answer.Recommendation.Action.Action != core.ActApplyLimits || c.Answer.RootCause.Kind != "product_registry" ||
					!strings.Contains(c.Answer.Diagnosis, "O limite da verificação unit subiu de 60 para 120 s em ") || !strings.Contains(c.Answer.Diagnosis, "por Ana") {
					t.Fatalf("%+v %+v", c, c.Answer)
				}
				got := load(t, s.e, d.ID)
				switch level {
				case core.TrustFull:
					if got.Status != "queued" || got.Product.Checks[0].TimeoutSeconds != 120 || len(eventsOf(t, s.e, d.ID, "coordinated")) != 1 {
						t.Fatalf("%s %+v", got.Status, got.Product.Checks)
					}
				default:
					if got.Status != "failed" || len(eventsOf(t, s.e, d.ID, "coordinated")) != 0 {
						t.Fatal(got.Status)
					}
				}
			}
			// The stop of the stage of the fixture is not of this change.
			if c := coordinations(t, s.e, s.d.ID); len(c) > 0 && c[0].Rule == core.RuleRegistry {
				t.Fatalf("%+v", c[0])
			}
			done := []core.Reevaluation{}
			for _, x := range reevals(t, s.e) {
				if x.Event == core.ReevalRegistry {
					done = append(done, x)
				}
			}
			if len(done) != 1 || done[0].Status != core.ReevalDone || len(done[0].Results) != 3 || done[0].ProposalID != r.ID {
				t.Fatalf("%+v", done)
			}
		})
	}
}

// The coordinator proposes a change of the registration with its answer: recorded as a proposal that
// waits for a person, with the numbers the coordinator cited apart from the durations on record; a
// proposal out of the bounds is refused and says why; the registration does not change.
func TestRegistryProposalOfTheCoordinator(t *testing.T) {
	s := coordFixture(t)
	base := bySituation(core.CoordAction{Action: core.ActApplyLimits}, "high")
	s.run.answer = func(req runner.Request) (core.Report, error) {
		rep, err := base(req)
		if rep.Coordination != nil && req.Demand.ID != s.d.ID {
			rep.Coordination.RegistryProposal = &core.RegistryProposalInput{Kind: core.ProposeCheckLimit, Check: "unit", Seconds: 180, Evidence: "A unit levou 95 s e 100 s nas últimas execuções."}
		}
		return rep, err
	}
	d := checkStop(t, s, 61)
	settle(t, s.e)
	list := s.e.RegistryProposals(s.d.ProductID)
	if len(list) != 1 {
		t.Fatalf("%+v", list)
	}
	r := list[0]
	if r.Origin != core.ProposedByAgent || r.Status != core.ProposalPending || r.DemandID != d.ID || r.CoordinationID == "" || len(r.Cited) != 2 || r.Cited[0] != 95 ||
		core.RecordedText(r.Recorded) != "61 s (esgotou o limite)" || r.Seconds != 180 {
		t.Fatalf("%+v", r)
	}
	if got := eventsOf(t, s.e, d.ID, "registry_proposal"); len(got) != 1 || !strings.Contains(got[0].Message, "Durações registradas pelo controlador: 61 s") || !strings.Contains(got[0].Message, "Só uma pessoa aplica") {
		t.Fatalf("%+v", got)
	}
	var p core.Product
	if s.e.Store.Get("product", s.d.ProductID, &p); p.Checks[0].TimeoutSeconds != 60 {
		t.Fatal("the coordinator changed the registration")
	}
	// Over four times the current limit: refused, with the reason on the demand.
	s.run.answer = func(req runner.Request) (core.Report, error) {
		rep, err := base(req)
		if rep.Coordination != nil {
			rep.Coordination.RegistryProposal = &core.RegistryProposalInput{Kind: core.ProposeCheckLimit, Check: "unit", Seconds: 3600, Evidence: "Precisa de uma hora."}
		}
		return rep, err
	}
	d2 := checkStop(t, s, 62)
	tick(s.e)
	if got := eventsOf(t, s.e, d2.ID, "registry_proposal"); len(got) != 1 || !strings.Contains(got[0].Message, "4 vezes") {
		t.Fatalf("%+v", got)
	}
	if list = s.e.RegistryProposals(s.d.ProductID); len(list) != 1 || list[0].Seconds != 180 {
		t.Fatalf("%+v", list)
	}
}

// An authorization saved after the analysis: the stop that waits is decided again with the checks of
// a fresh answer and acts, with no request to a model or an agent. Not an analysis older than 24 hours,
// nor a stop a person already decided.
func TestAuthorizationAfterTheAnalysisActs(t *testing.T) {
	policy := core.Policy{Situation: core.SitStageTimeout, Action: core.ActApplyLimits, Mode: core.PolicyAlways, Conditions: core.PolicyConditions{OnlyIfLimitBelowProduct: true}}
	setup := func(t *testing.T) coordSetup {
		s := coordFixture(t, func(set *core.Settings) { set.CoordinatorMode = core.CoordinatorAuto })
		tick(s.e)
		waiting(t, s, "")
		return s
	}
	t.Run("acts", func(t *testing.T) {
		s := setup(t)
		p := policy
		p.Scope.ProductIDs = []string{s.d.ProductID}
		if _, err := s.e.SavePolicy(p, "Ana", "ana", "coordination"); err != nil {
			t.Fatal(err)
		}
		tick(s.e)
		d := load(t, s.e, s.d.ID)
		if d.Status != "queued" || d.Product.StageTimeoutMinutes != 120 || s.run.calls() != 1 {
			t.Fatalf("%s %d", d.Status, s.run.calls())
		}
		if got := eventsOf(t, s.e, d.ID, "coordinated"); len(got) != 1 || !strings.Contains(got[0].Message, "Ana") {
			t.Fatalf("%+v", got)
		}
		if got := eventsOf(t, s.e, d.ID, "coordination_reevaluated"); len(got) != 1 || !strings.Contains(got[0].Message, "com as mesmas conferências de uma resposta nova") {
			t.Fatalf("%+v", got)
		}
		r := reevals(t, s.e)[0]
		if r.Event != core.ReevalPolicy || r.Status != core.ReevalDone || len(r.Results) != 1 || !r.Results[0].Acted {
			t.Fatalf("%+v", r)
		}
		if c := coordinations(t, s.e, d.ID)[0]; c.Autonomy == nil || c.Autonomy.Reevaluation != r.ID || c.Autonomy.Status != core.AutonomyActed {
			t.Fatalf("%+v", c.Autonomy)
		}
		if !strings.Contains(allEvents(t, s.e), "1 com ação do coordenador") {
			t.Fatal(allEvents(t, s.e))
		}
	})
	t.Run("older than 24 hours", func(t *testing.T) {
		s := setup(t)
		defer func(c func() time.Time) { reevalClock = c }(reevalClock)
		reevalClock = func() time.Time { return time.Now().Add(25 * time.Hour) }
		p := policy
		p.Scope.ProductIDs = []string{s.d.ProductID}
		s.e.SavePolicy(p, "Ana", "ana", "coordination")
		tick(s.e)
		if d := load(t, s.e, s.d.ID); d.Status != "failed" || len(eventsOf(t, s.e, d.ID, "coordinated")) != 0 {
			t.Fatal(d.Status)
		}
		if r := reevals(t, s.e)[0]; r.Status != core.ReevalDone || len(r.Results) != 1 || r.Results[0].Acted || !strings.Contains(r.Results[0].Text, "mais de 24 h") {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("decided", func(t *testing.T) {
		s := setup(t)
		c := coordinations(t, s.e, s.d.ID)[0]
		c.Outcome = &core.CoordinationOutcome{DecidedBy: "Bruno", Via: core.ViaScreen, DecidedAt: core.Now(), Declined: true, Reason: "vou olhar"}
		s.e.Store.Put(core.CoordinationKind, c.ID, c)
		p := policy
		p.Scope.ProductIDs = []string{s.d.ProductID}
		s.e.SavePolicy(p, "Ana", "ana", "coordination")
		tick(s.e)
		if d := load(t, s.e, s.d.ID); d.Status != "failed" || len(eventsOf(t, s.e, d.ID, "coordinated")) != 0 {
			t.Fatal(d.Status)
		}
		if r := reevals(t, s.e)[0]; r.Status != core.ReevalDone || len(r.Results) != 0 {
			t.Fatalf("%+v", r)
		}
	})
}

// The level of trust raised to full after the analysis: the derived event takes the new level as the
// one in force and acts, with no request to a model or an agent. The guard of the normal path still
// holds: an action decided under a level that changed afterwards is refused. A level changed again
// before the event runs leaves the decision to the latest event.
func TestTrustRaisedAfterTheAnalysisActs(t *testing.T) {
	s := coordFixture(t, func(set *core.Settings) { set.CoordinatorMode = core.CoordinatorAuto })
	tick(s.e)
	waiting(t, s, "")
	// Raised to full and back before the queue runs: the first event finds another level and does nothing;
	// the second decides at the level with authorization, where nothing covers the stop.
	setTrust(t, s, core.TrustFull, nil)
	setTrust(t, s, core.TrustAuthorized, nil)
	tick(s.e)
	tick(s.e)
	if d := load(t, s.e, s.d.ID); d.Status != "failed" {
		t.Fatal(d.Status)
	}
	list := reevals(t, s.e)
	if len(list) != 2 || list[1].Status != core.ReevalDone || len(list[1].Results) != 0 || list[0].Status != core.ReevalDone || len(list[0].Results) != 1 || list[0].Results[0].Acted {
		t.Fatalf("%+v", list)
	}
	// The normal path: a decision taken under a full trust that is not the one in force is refused.
	p := setTrust(t, s, core.TrustFull, nil)
	c := coordinations(t, s.e, s.d.ID)[0]
	c.Autonomy = &core.Autonomy{Status: core.AutonomyPending, Trust: core.TrustFull, TrustBy: "Ana", TrustAt: "2020-01-01T00:00:00Z", At: core.Now()}
	s.e.Store.Put(core.CoordinationKind, c.ID, c)
	s.e.actByPolicy(context.Background(), c.ID)
	if d := load(t, s.e, s.d.ID); d.Status != "failed" {
		t.Fatal("acted on a level that changed:", d.Status)
	}
	if c = coordinations(t, s.e, s.d.ID)[0]; c.Autonomy == nil || c.Autonomy.Status != core.AutonomySkipped || !strings.Contains(c.Autonomy.Reason, "nível de confiança do produto mudou") {
		t.Fatalf("%+v", c.Autonomy)
	}
	// The derived event of the raise decides again at the level in force and acts.
	tick(s.e)
	d := load(t, s.e, s.d.ID)
	if d.Status != "queued" || s.run.calls() != 1 {
		t.Fatalf("%s %d", d.Status, s.run.calls())
	}
	if c = coordinations(t, s.e, s.d.ID)[0]; c.Autonomy == nil || c.Autonomy.Status != core.AutonomyActed || c.Autonomy.TrustAt != p.Trust.SetAt || c.Autonomy.Reevaluation == "" {
		t.Fatalf("%+v", c.Autonomy)
	}
	if got := eventsOf(t, s.e, d.ID, "coordinated"); len(got) != 1 || !strings.Contains(got[0].Message, "confiança plena do produto") {
		t.Fatalf("%+v", got)
	}
}

// After an action of the coordinator, the same cause again: the agent's apply_limits is a path already
// tried. The registration raises the limit: the answer by rule is a different path (another limit) and
// acts, with no request to the agent.
func TestRegistryChangeIsANewPathOfTheLadder(t *testing.T) {
	s := fullFixture(t)
	tick(s.e)
	d := load(t, s.e, s.d.ID)
	if d.Status != "queued" || d.Product.StageTimeoutMinutes != 120 {
		t.Fatal(d.Status)
	}
	stop(t, s.e, &d, "limite de tempo da etapa esgotado (120 min)")
	tick(s.e)
	c := coordinations(t, s.e, d.ID)[0]
	if c.Refused == "" || load(t, s.e, d.ID).Status != "failed" || s.run.calls() != 2 {
		t.Fatalf("%+v %d", c, s.run.calls())
	}
	var old core.Product
	s.e.Store.Get("product", d.ProductID, &old)
	p := old
	p.StageTimeoutMinutes = 180
	s.e.Store.Put("product", p.ID, p)
	s.e.RegistryChanged(old, p, "Ana", "")
	tick(s.e)
	got := load(t, s.e, d.ID)
	if got.Status != "queued" || got.Product.StageTimeoutMinutes != 180 || s.run.calls() != 2 {
		t.Fatalf("%s %d %d", got.Status, got.Product.StageTimeoutMinutes, s.run.calls())
	}
	c = coordinations(t, s.e, d.ID)[0]
	if c.Rule != core.RuleRegistry || c.Refused != "" || !strings.Contains(c.Answer.Diagnosis, "O limite de tempo da etapa subiu de 120 para 180 min") {
		t.Fatalf("%+v %+v", c, c.Answer)
	}
	l, _ := s.e.Ledger(d.ID)
	if len(l.Attempts) != 2 || l.Attempts[0].Strategy.Limits == "" || l.Attempts[0].Strategy.Limits == l.Attempts[1].Strategy.Limits {
		t.Fatalf("%+v", l.Attempts)
	}
}

// An account with the role coordination comes back: the stops that waited for one get their analysis at
// once, not at the next round of the reconciler.
func TestAccountBackLooksAtTheQueue(t *testing.T) {
	s := coordFixture(t)
	tick(s.e)
	coord := s.coord
	coord.Enabled = false
	s.e.Store.Put("agent", coord.ID, coord)
	d2 := another(s, nil)
	s.e.Store.Put("demand", d2.ID, d2)
	stop(t, s.e, &d2, "limite de tempo da etapa esgotado (5 min)")
	tick(s.e)
	if got := coordinations(t, s.e, d2.ID); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	coord.Enabled = true
	s.e.Store.Put("agent", coord.ID, coord)
	s.e.AgentSaved(coord, "Ana")
	tick(s.e)
	got := coordinations(t, s.e, d2.ID)
	if len(got) != 1 || got[0].Status != core.CoordDone {
		t.Fatalf("%+v", got)
	}
	list := reevals(t, s.e)
	if len(list) == 0 || list[0].Event != core.ReevalAccount || list[0].Status != core.ReevalDone {
		t.Fatalf("%+v", list)
	}
}

// The deadline of a wait for a person: off by default; in working days from the stop, with a notice at
// half and one working day before the end; a person who acts starts it again; at the end the demand is
// given up with what it waited for; never with an open PR; a restart keeps it.
func TestWaitDeadline(t *testing.T) {
	s := coordFixture(t)
	var w core.WaitDeadline
	if s.e.Store.Get(core.WaitDeadlineKind, s.d.ID, &w) == nil {
		t.Fatalf("off by default: %+v", w)
	}
	defer func(c func() time.Time) { deadlineClock = c }(deadlineClock)
	monday := time.Date(2026, 12, 7, 10, 0, 0, 0, core.Zone())
	at := func(tm time.Time) { deadlineClock = func() time.Time { return tm } }
	at(monday)
	var p core.Product
	s.e.Store.Get("product", s.d.ProductID, &p)
	p.ID, p.Name, p.WaitDeadlineDays = core.ID(), "Com prazo", 3
	s.e.Store.Put("product", p.ID, p)
	d := another(s, &p)
	s.e.Store.Put("demand", d.ID, d)
	stop(t, s.e, &d, "limite de tempo da etapa esgotado (5 min)")
	withPR := another(s, &p)
	withPR.PRURL = "https://example.com/org/repo/pull/7"
	s.e.Store.Put("demand", withPR.ID, withPR)
	stop(t, s.e, &withPR, "limite de tempo da etapa esgotado (5 min)")
	if _, ok := s.e.WaitDeadlineOf(load(t, s.e, withPR.ID)); ok {
		t.Fatal("a deadline with an open PR")
	}
	w, ok := s.e.WaitDeadlineOf(load(t, s.e, d.ID))
	half, before, due := monday.Add(36*time.Hour), monday.Add(48*time.Hour), monday.Add(72*time.Hour)
	if !ok || w.Days != 3 || parseStamp(w.HalfAt) != half.UTC() || parseStamp(w.BeforeAt) != before.UTC() || parseStamp(w.DueAt) != due.UTC() {
		t.Fatalf("%+v", w)
	}
	notices := func() []core.Event { return eventsOf(t, s.e, d.ID, "wait_deadline") }
	tick(s.e)
	if len(notices()) != 0 {
		t.Fatal(notices())
	}
	at(half.Add(time.Minute))
	tick(s.e)
	if got := notices(); len(got) != 1 || !strings.Contains(got[0].Message, "Será encerrada sem conclusão em") || !strings.Contains(got[0].Message, "prazo de 3 dias úteis") {
		t.Fatalf("%+v", got)
	}
	at(before.Add(time.Minute))
	tick(s.e)
	if got := notices(); len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	// A person acts and the demand still waits: the count starts again.
	if err := s.e.Decide(d.ID, Actor{Kind: ActorHuman, Name: "Ana", Via: core.ViaScreen}, core.CoordAction{Action: core.ActGuide, Text: "Rode só a suíte de vendas."}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if w, _ = s.e.WaitDeadlineOf(load(t, s.e, d.ID)); w.Restarts != 1 || parseStamp(w.Since) != before.Add(time.Minute).UTC() || w.HalfSent || w.BeforeSent {
		t.Fatalf("%+v", w)
	}
	at(due.Add(time.Minute))
	tick(s.e)
	if got := load(t, s.e, d.ID); got.Status != "failed" || len(notices()) != 2 {
		t.Fatal("the old end still counted:", got.Status)
	}
	// A restart: the deadline is in the store; the moment that came while it was down fires.
	again := New(s.e.Store, s.e.Vault, s.e.Git, s.e.Runner, s.e.Publisher, s.e.Root)
	at(before.Add(5*24*time.Hour + 2*time.Minute))
	tick(again)
	got := load(t, again, d.ID)
	if got.Status != core.GivenUp || got.GivenUp == nil || got.GivenUp.ByKind != ActorRule || !strings.Contains(got.GivenUp.By, DeadlineActorName) ||
		!strings.Contains(got.GivenUp.Reason, "esperou 3 dias úteis pela decisão de uma pessoa") || !strings.Contains(got.GivenUp.Reason, "Esperava: a decisão da parada") {
		t.Fatalf("%+v %+v", got.Status, got.GivenUp)
	}
	if again.Store.Get(core.WaitDeadlineKind, d.ID, &w); w.Status != core.DeadlineEnded {
		t.Fatalf("%+v", w)
	}
	if got := load(t, again, withPR.ID); got.Status != "failed" {
		t.Fatal(got.Status)
	}
}

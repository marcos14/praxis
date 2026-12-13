package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
)

// recommendWith is recommend with the confidence given.
func recommendWith(sit core.Situation, act core.CoordAction, confidence string) func(runner.Request) (core.Report, error) {
	base := recommend(sit, act)
	return func(req runner.Request) (core.Report, error) {
		rep, err := base(req)
		if rep.Coordination != nil {
			rep.Coordination.Confidence = confidence
		}
		return rep, err
	}
}

// autoFixture is coordFixture in auto, with one authorization of Ana for the recommendation of the
// fixture (apply the limits when the stage runs out of time), in the product of the demand.
func autoFixture(t *testing.T, mutate func(*core.Policy), settings ...func(*core.Settings)) (coordSetup, core.Policy) {
	t.Helper()
	settings = append([]func(*core.Settings){func(set *core.Settings) { set.CoordinatorMode = core.CoordinatorAuto }}, settings...)
	s := coordFixture(t, settings...)
	p := core.Policy{Situation: core.SitStageTimeout, Action: core.ActApplyLimits, Mode: core.PolicyAlways, Scope: core.PolicyScope{ProductIDs: []string{s.d.ProductID}},
		Conditions: core.PolicyConditions{OnlyIfLimitBelowProduct: true}}
	if mutate != nil {
		mutate(&p)
	}
	saved, err := s.e.SavePolicy(p, "Ana", "ana", "coordination")
	if err != nil {
		t.Fatal(err)
	}
	return s, saved
}

func eventsOf(t *testing.T, e *Engine, id string, kinds ...string) []core.Event {
	t.Helper()
	list, err := e.Store.Events(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := []core.Event{}
	for _, ev := range list {
		if core.Contains(kinds, ev.Kind) {
			out = append(out, ev)
		}
	}
	return out
}

// waiting checks that the coordinator did not act: the demand stays at its stop, nothing was used,
// and the notice went with the recommendation.
func waiting(t *testing.T, s coordSetup, why string) {
	t.Helper()
	d := load(t, s.e, s.d.ID)
	if d.Status != "failed" {
		t.Fatalf("the coordinator acted: %+v", d.Status)
	}
	if got := eventsOf(t, s.e, s.d.ID, "coordinated"); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	// The uses the test wrote have no coordination; one of the coordinator would.
	uses, _ := s.e.Store.PolicyUses("", s.d.ID)
	for _, u := range uses {
		if u.CoordinationID != "" {
			t.Fatalf("%+v", uses)
		}
	}
	skipped := eventsOf(t, s.e, s.d.ID, "autonomy_skipped")
	if why == "" && len(skipped) != 0 {
		t.Fatalf("%+v", skipped)
	}
	if why != "" && (len(skipped) != 1 || !strings.Contains(skipped[0].Message, why) || !strings.Contains(skipped[0].Message, "A recomendação espera uma pessoa.")) {
		t.Fatalf("want %q: %+v", why, skipped)
	}
	if got := waitMessages(s.chat, 1); len(got) != 1 || !strings.Contains(got[0].text, "Recomendação do coordenador") {
		t.Fatalf("%+v", got)
	}
}

// In shadow mode the coordinator never acts, even with an authorization.
func TestShadowNeverActsEvenWithAnAuthorization(t *testing.T) {
	s, _ := autoFixture(t, nil, func(set *core.Settings) { set.CoordinatorMode = core.CoordinatorShadow })
	tick(s.e)
	waiting(t, s, "")
	if c := coordinations(t, s.e, s.d.ID)[0]; c.Autonomy != nil {
		t.Fatalf("%+v", c.Autonomy)
	}
}

// In auto without an authorization, auto is shadow.
func TestAutoWithoutAuthorizationOnlyRecommends(t *testing.T) {
	s := coordFixture(t, func(set *core.Settings) { set.CoordinatorMode = core.CoordinatorAuto })
	tick(s.e)
	waiting(t, s, "")
}

// Everything matches: the coordinator applies the recommendation through Execute, the event says
// who authorized it, the question is closed as resolved by the coordinator and nobody gets a push.
func TestAutoActsUnderAnAuthorization(t *testing.T) {
	q := questionFixture(t)
	set := core.DefaultSettings
	set.CoordinatorMode = core.CoordinatorAuto
	q.e.Store.Put(core.SettingsKind, core.SettingsID, set)
	q.e.Store.Put("agent", q.agent.ID, q.agent)
	coord := q.agent
	coord.ID, coord.Name, coord.Roles = "conta-coordenacao", "Conta C", []core.Stage{core.Coordination}
	q.e.Store.Put("agent", coord.ID, coord)
	var p core.Product
	q.e.Store.Get("product", q.d.ProductID, &p)
	p.StageTimeoutMinutes = 120
	q.e.Store.Put("product", p.ID, p)
	q.e.Runner = &coordRunner{fakeRunner: q.runner, answer: recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActApplyLimits})}
	pol, err := q.e.SavePolicy(core.Policy{Situation: core.SitStageTimeout, Action: core.ActApplyLimits, Mode: core.PolicyAlways, Scope: core.PolicyScope{ProductIDs: []string{p.ID}}}, "Ana", "ana", "coordination")
	if err != nil {
		t.Fatal(err)
	}
	stop(t, q.e, q.d, "limite de tempo da etapa esgotado (5 min)")
	tick(q.e)
	q.e.noticeWG.Wait()
	d := load(t, q.e, q.d.ID)
	if d.Status != "queued" || d.Product.StageTimeoutMinutes != 120 {
		t.Fatalf("%+v", d)
	}
	acted := eventsOf(t, q.e, d.ID, "coordinated")
	if len(acted) != 1 || !strings.Contains(acted[0].Message, "Autorização de Ana") || acted[0].Actor != CoordinatorName || acted[0].Via != core.ViaAuthorization {
		t.Fatalf("%+v", acted)
	}
	limits := eventsOf(t, q.e, d.ID, "limits")
	if len(limits) != 1 || !strings.Contains(limits[0].Message, "Coordenador, com autorização de Ana") || limits[0].Via != core.ViaAuthorization {
		t.Fatalf("%+v", limits)
	}
	if got := questionEvents(t, q.e, d.ID); !strings.Contains(got, "question_answered Resolvida pelo coordenador, com autorização de Ana") {
		t.Fatal(got)
	}
	if qd := q.question(t); qd.Status != core.QuestionAnswered || qd.AnswerAction != core.ActApplyLimits {
		t.Fatalf("%+v", qd)
	}
	if got := q.push.sent(); len(got) != 0 {
		t.Fatalf("a push went: %+v", got)
	}
	// Later rungs do not reach anyone: the question is closed.
	q.at(60)
	if got := q.chat.messages(); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	uses, _ := q.e.Store.PolicyUses(pol.ID, d.ID)
	if len(uses) != 1 || uses[0].EventID != acted[0].ID || uses[0].AuthorizedBy != "Ana" {
		t.Fatalf("%+v", uses)
	}
	c := coordinations(t, q.e, d.ID)[0]
	if c.Outcome == nil || c.Outcome.AppliedByPolicy != pol.ID || c.Outcome.Agreed == nil || !*c.Outcome.Agreed || c.Autonomy == nil || c.Autonomy.Status != core.AutonomyActed {
		t.Fatalf("%+v %+v", c.Outcome, c.Autonomy)
	}
}

// The notice held by the coordination does not go when the coordinator resolved the stop.
func TestActionByItselfSendsNoNotice(t *testing.T) {
	s, _ := autoFixture(t, nil)
	tick(s.e)
	if d := load(t, s.e, s.d.ID); d.Status != "queued" {
		t.Fatalf("%+v", d.Status)
	}
	time.Sleep(100 * time.Millisecond)
	if got := s.chat.messages(); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	if c := coordinations(t, s.e, s.d.ID)[0]; c.Notice != nil {
		t.Fatalf("%+v", c.Notice)
	}
}

// Each condition that does not hold leaves the recommendation waiting for a person, with why.
func TestEveryConditionThatFailsLeavesTheRecommendationWaiting(t *testing.T) {
	now := time.Now()
	window := &core.PolicyWindow{From: core.InZone(now.Add(2 * time.Hour)).Format("15:04"), To: core.InZone(now.Add(3 * time.Hour)).Format("15:04")}
	for name, c := range map[string]struct {
		policy func(*core.Policy)
		setup  func(*testing.T, coordSetup, core.Policy)
		why    string
	}{
		"product": {policy: func(p *core.Policy) { p.Scope.ProductIDs = []string{"outro-produto"} }},
		"kind":    {policy: func(p *core.Policy) { p.Scope.Kinds = []string{core.Improvement} }},
		"confidence": {setup: func(t *testing.T, s coordSetup, _ core.Policy) {
			s.run.answer = recommendWith(core.SitStageTimeout, core.CoordAction{Action: core.ActApplyLimits}, "medium")
		}, why: "confiança do diagnóstico (média)"},
		"per demand": {setup: func(t *testing.T, s coordSetup, p core.Policy) {
			s.e.Store.Put(core.PolicyUseKind, "u1", core.PolicyUse{ID: "u1", PolicyID: p.ID, DemandID: s.d.ID, At: core.Now()})
		}, why: "nesta demanda (o limite é 1)"},
		"per day": {policy: func(p *core.Policy) { p.Conditions.MaxPerDay = 2 }, setup: func(t *testing.T, s coordSetup, p core.Policy) {
			for i := 0; i < 2; i++ {
				id := fmt.Sprint("u", i)
				s.e.Store.Put(core.PolicyUseKind, id, core.PolicyUse{ID: id, PolicyID: p.ID, DemandID: "outra", At: core.Now()})
			}
		}, why: "hoje (o limite é 2 por dia)"},
		"window": {policy: func(p *core.Policy) { p.Conditions.OnlyBetween = window }, why: "fora do horário"},
		"limit not below": {setup: func(t *testing.T, s coordSetup, _ core.Policy) {
			var p core.Product
			s.e.Store.Get("product", s.d.ProductID, &p)
			p.StageTimeoutMinutes = 5
			s.e.Store.Put("product", p.ID, p)
		}, why: "não é menor que o do cadastro"},
		"ceiling per day of the installation": {setup: func(t *testing.T, s coordSetup, p core.Policy) {
			set := LoadSettings(s.e.Store, core.DefaultSettings)
			set.CoordinatorActionsPerDay = 1
			s.e.Store.Put(core.SettingsKind, core.SettingsID, set)
			s.e.Store.Put(core.PolicyUseKind, "u1", core.PolicyUse{ID: "u1", PolicyID: "outra", DemandID: "outra", At: core.Now()})
		}, why: "agiu sozinho 1 vezes hoje"},
	} {
		t.Run(name, func(t *testing.T) {
			s, p := autoFixture(t, c.policy)
			d := load(t, s.e, s.d.ID)
			d.Kind = core.Bug
			s.e.Store.Put("demand", d.ID, d)
			if c.setup != nil {
				c.setup(t, s, p)
			}
			tick(s.e)
			waiting(t, s, c.why)
		})
	}
}

// more_cycles: at most max_n at once and never above max_total_cycles.
func TestMoreCyclesUnderItsConditions(t *testing.T) {
	for name, c := range map[string]struct {
		n, iteration int
		why          string
	}{
		"max_n":            {n: 2, iteration: 3, why: "permite 1 de cada vez"},
		"max_total_cycles": {n: 1, iteration: 5, why: "passaria de 5"},
		"within":           {n: 1, iteration: 3},
	} {
		t.Run(name, func(t *testing.T) {
			s := coordFixture(t, func(set *core.Settings) { set.CoordinatorMode = core.CoordinatorAuto })
			if _, err := s.e.SavePolicy(core.Policy{Situation: core.SitCycleLimit, Action: core.ActMoreCycles, Mode: core.PolicyAlways, Scope: core.PolicyScope{ProductIDs: []string{s.d.ProductID}}}, "Ana", "ana", ""); err != nil {
				t.Fatal(err)
			}
			s.run.answer = recommend(core.SitCycleLimit, core.CoordAction{Action: core.ActMoreCycles, N: c.n, Text: "Corrija só o arredondamento do desconto.", Strategy: core.StrategyNarrowScope})
			d := load(t, s.e, s.d.ID)
			d.Status, d.CycleLimit, d.Iteration, d.Product.MaxIterations = "failed", true, c.iteration, c.iteration
			d.Error = "Limite de ciclos atingido. regressão no desconto"
			s.e.Store.Put("demand", d.ID, d)
			s.e.waitHuman(d, "cycle_limit", d.Error)
			tick(s.e)
			got := load(t, s.e, d.ID)
			if c.why == "" {
				if got.Status != "queued" || got.Product.MaxIterations != c.iteration+1 {
					t.Fatalf("%+v", got)
				}
				return
			}
			if got.Status != "failed" {
				t.Fatalf("%+v", got.Status)
			}
			if skipped := eventsOf(t, s.e, d.ID, "autonomy_skipped"); len(skipped) != 1 || !strings.Contains(skipped[0].Message, c.why) {
				t.Fatalf("%+v", skipped)
			}
		})
	}
}

// resume is not repeated when the latest error is the same as the one before.
func TestResumeIsNotRepeatedOnTheSameError(t *testing.T) {
	s, _ := autoFixture(t, func(p *core.Policy) { p.Action, p.Conditions = core.ActResume, core.PolicyConditions{} })
	s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActResume})
	d := load(t, s.e, s.d.ID)
	stop(t, s.e, &d, "limite de tempo da etapa esgotado (5 min)")
	tick(s.e)
	if got := load(t, s.e, d.ID); got.Status != "failed" {
		t.Fatalf("%+v", got.Status)
	}
	if skipped := eventsOf(t, s.e, d.ID, "autonomy_skipped"); len(skipped) != 1 || !strings.Contains(skipped[0].Message, "igual ao anterior") {
		t.Fatalf("%+v", skipped)
	}
}

// A rule of mode once is used up when it acts: the next stop waits for a person.
func TestOnceIsUsedUp(t *testing.T) {
	s, p := autoFixture(t, func(p *core.Policy) {
		p.Mode, p.Action, p.Conditions = core.PolicyOnce, core.ActResume, core.PolicyConditions{}
	})
	s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActResume})
	tick(s.e)
	if d := load(t, s.e, s.d.ID); d.Status != "queued" {
		t.Fatalf("%+v", d.Status)
	}
	var saved core.Policy
	s.e.Store.Get(core.PolicyKind, p.ID, &saved)
	if saved.UsedAt == "" || saved.Active() || core.PolicyTag(saved) != "Usada" {
		t.Fatalf("%+v", saved)
	}
	d := load(t, s.e, s.d.ID)
	stop(t, s.e, &d, "limite de tempo da etapa esgotado (7 min)")
	tick(s.e)
	if got := load(t, s.e, d.ID); got.Status != "failed" || len(eventsOf(t, s.e, d.ID, "coordinated")) != 1 {
		t.Fatalf("%+v", got.Status)
	}
}

// A rule of mode never takes the recommendation out: only the diagnosis stays.
func TestNeverTakesTheRecommendationOut(t *testing.T) {
	s, _ := autoFixture(t, func(p *core.Policy) { p.Mode = core.PolicyNever })
	tick(s.e)
	c := coordinations(t, s.e, s.d.ID)[0]
	if c.Suppressed == "" || c.Text != "" || c.Autonomy != nil {
		t.Fatalf("%+v", c)
	}
	if _, err := s.e.ApplyRecommendation(context.Background(), s.d.ID, c.ID, ana()); !errors.Is(err, ErrNoRecommendation) {
		t.Fatal(err)
	}
	if events := allEvents(t, s.e); !strings.Contains(events, "Sem recomendação: a autorização de Ana diz para não recomendar aplicar os limites") {
		t.Fatal(events)
	}
	if got := waitMessages(s.chat, 1); len(got) != 1 || strings.Contains(got[0].text, "Recomendação") {
		t.Fatalf("%+v", got)
	}
	if d := load(t, s.e, s.d.ID); d.Status != "failed" {
		t.Fatal(d.Status)
	}
}

// A decision of a person is refused when saving and when executing.
func TestHumanActionsNeverTakeAnAuthorization(t *testing.T) {
	s := coordFixture(t, func(set *core.Settings) { set.CoordinatorMode = core.CoordinatorAuto })
	for _, act := range []string{core.ActCancel, core.ActMove, core.ActApproveProposal, core.ActAcceptRule} {
		if _, err := s.e.SavePolicy(core.Policy{Situation: core.SitStageTimeout, Action: act, Mode: core.PolicyAlways}, "Ana", "ana", ""); err == nil {
			t.Fatalf("%s saved", act)
		}
	}
	// A rule written in the store by hand, out of the panel, does not make it either.
	bad := core.Policy{ID: "manual", Situation: core.SitStageTimeout, Action: core.ActCancel, Mode: core.PolicyAlways, Enabled: true, AuthorizedBy: "Ana", AuthorizedAt: core.Now()}
	s.e.Store.Put(core.PolicyKind, bad.ID, bad)
	coord := Actor{Kind: ActorCoordinator, Name: CoordinatorName, Via: core.ViaAuthorization, Policy: bad.ID, AuthorizedBy: "Ana", Coordination: "c"}
	if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActCancel, Demand: s.d.ID}, coord); !errors.Is(err, ErrCoordinatorActs) {
		t.Fatal(err)
	}
	// Without an authorization the coordinator does not act at all.
	if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActResume, Demand: s.d.ID}, Actor{Kind: ActorCoordinator, Name: CoordinatorName}); !errors.Is(err, ErrCoordinatorActs) {
		t.Fatal(err)
	}
	if d := load(t, s.e, s.d.ID); d.Status != "failed" {
		t.Fatal(d.Status)
	}
}

// pending leaves the coordination of the fixture done with the action allowed by p pending, as
// finishCoordination does, without running it.
func pending(t *testing.T, s coordSetup, p core.Policy) core.CoordinationDoc {
	t.Helper()
	set := LoadSettings(s.e.Store, core.DefaultSettings)
	set.CoordinatorMode = core.CoordinatorShadow
	s.e.Store.Put(core.SettingsKind, core.SettingsID, set)
	tick(s.e)
	set.CoordinatorMode = core.CoordinatorAuto
	s.e.Store.Put(core.SettingsKind, core.SettingsID, set)
	c := coordinations(t, s.e, s.d.ID)[0]
	c.Autonomy = &core.Autonomy{PolicyID: p.ID, Status: core.AutonomyPending, At: core.Now()}
	s.e.Store.Put(core.CoordinationKind, c.ID, c)
	return c
}

// A rule revoked between the coordination and the action is seen at the action.
func TestRevokedBeforeTheActionDoesNotAct(t *testing.T) {
	s, p := autoFixture(t, nil)
	c := pending(t, s, p)
	if _, err := s.e.RevokePolicy(p.ID, "Bruno"); err != nil {
		t.Fatal(err)
	}
	s.e.actByPolicy(context.Background(), c.ID)
	if d := load(t, s.e, s.d.ID); d.Status != "failed" {
		t.Fatal(d.Status)
	}
	if skipped := eventsOf(t, s.e, s.d.ID, "autonomy_skipped"); len(skipped) != 1 || !strings.Contains(skipped[0].Message, "revogada") {
		t.Fatalf("%+v", skipped)
	}
	if c = coordinations(t, s.e, s.d.ID)[0]; c.Autonomy.Status != core.AutonomySkipped {
		t.Fatalf("%+v", c.Autonomy)
	}
	if events := allEvents(t, s.e); !strings.Contains(events, "policy_revoked Bruno revogou a autorização") {
		t.Fatal(events)
	}
	// Revoked at the start, the coordinator does not even try.
	d := load(t, s.e, s.d.ID)
	stop(t, s.e, &d, "limite de tempo da etapa esgotado (8 min)")
	tick(s.e)
	if got := load(t, s.e, d.ID); got.Status != "failed" || len(eventsOf(t, s.e, d.ID, "coordinated")) != 0 {
		t.Fatal(got.Status)
	}
}

// A stop that changed, a person who decided first and a mode switched back are seen at the action.
func TestChangedStopDoesNotAct(t *testing.T) {
	for name, change := range map[string]func(*testing.T, coordSetup){
		"new stop": func(t *testing.T, s coordSetup) {
			d := load(t, s.e, s.d.ID)
			stop(t, s.e, &d, "parecer inválido: falta o campo verdict")
		},
		"a person decided": func(t *testing.T, s coordSetup) {
			if err := s.e.DeclineRecommendation(s.d.ID, "", "vou olhar antes", ana()); err != nil {
				t.Fatal(err)
			}
		},
		"mode": func(t *testing.T, s coordSetup) {
			set := LoadSettings(s.e.Store, core.DefaultSettings)
			set.CoordinatorMode = core.CoordinatorShadow
			s.e.Store.Put(core.SettingsKind, core.SettingsID, set)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, p := autoFixture(t, nil)
			c := pending(t, s, p)
			change(t, s)
			s.e.actByPolicy(context.Background(), c.ID)
			if d := load(t, s.e, s.d.ID); d.Status != "failed" || len(eventsOf(t, s.e, s.d.ID, "coordinated")) != 0 {
				t.Fatal(d.Status)
			}
		})
	}
}

// The same cause 3 times in the demand, on any commit (the stop of the fixture is the first): the
// coordinator stops acting by itself on the card and marks a problem of the platform. The ceiling per
// demand of the installation too.
func TestRepeatedSituationAndCeilingPerDemandStopTheCoordinator(t *testing.T) {
	t.Run("loop", func(t *testing.T) {
		s, _ := autoFixture(t, func(p *core.Policy) { p.Action, p.Conditions = core.ActResume, core.PolicyConditions{MaxPerDemand: 10} })
		s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActResume})
		d := load(t, s.e, s.d.ID)
		d.CandidateSHA = "abc1234"
		s.e.Store.Put("demand", d.ID, d)
		stop(t, s.e, &d, "limite de tempo da etapa esgotado (6 min)")
		for i, msg := range []string{"", "limite de tempo da etapa esgotado (7 min)", "limite de tempo da etapa esgotado (8 min)"} {
			if msg != "" {
				d = load(t, s.e, d.ID)
				stop(t, s.e, &d, msg)
			}
			tick(s.e)
			got := load(t, s.e, d.ID)
			if acted := i < 1; acted != (got.Status == "queued") {
				t.Fatalf("stop %d: %s", i+2, got.Status)
			}
		}
		c := coordinations(t, s.e, d.ID)[0]
		if !c.Loop || c.Occurrence != 4 {
			t.Fatalf("%+v", c)
		}
		if events := allEvents(t, s.e); !strings.Contains(events, "coordination_loop A mesma causa (tempo da etapa esgotado (Desenvolvimento)) parou esta demanda pela 3ª vez") || !strings.Contains(events, "Sem recomendação: esta é a 3ª parada por esta causa") || strings.Contains(events, "a mesma causa parou esta demanda 3 vezes") {
			t.Fatal(events)
		}
	})
	t.Run("ceiling per demand", func(t *testing.T) {
		s, _ := autoFixture(t, func(p *core.Policy) { p.Action, p.Conditions = core.ActResume, core.PolicyConditions{MaxPerDemand: 10} },
			func(set *core.Settings) { set.CoordinatorActionsPerDemand = 1 })
		s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActResume})
		tick(s.e)
		d := load(t, s.e, s.d.ID)
		if d.Status != "queued" {
			t.Fatal(d.Status)
		}
		// Another cause (the stage of testing): the ladder has nothing to refuse, the ceiling holds.
		stopAt(t, s.e, &d, core.Testing, "c2", "limite de tempo da etapa esgotado (9 min)")
		tick(s.e)
		if got := load(t, s.e, d.ID); got.Status != "failed" {
			t.Fatal(got.Status)
		}
		if skipped := eventsOf(t, s.e, d.ID, "autonomy_skipped"); len(skipped) != 1 || !strings.Contains(skipped[0].Message, "teto da instalação") {
			t.Fatalf("%+v", skipped)
		}
	})
}

// guide acts only with a text identical to an approved one.
func TestGuideOnlyWithAnIdenticalTemplate(t *testing.T) {
	for name, c := range map[string]struct {
		text  string
		acted bool
	}{"different": {"Use a base de homologação, por favor.", false}, "identical": {"Use a base de homologação.", true}} {
		t.Run(name, func(t *testing.T) {
			s, _ := autoFixture(t, func(p *core.Policy) {
				p.Action, p.Conditions = core.ActGuide, core.PolicyConditions{Templates: []string{"Use a base de homologação."}}
			})
			s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActGuide, Text: c.text, Strategy: core.StrategyOther})
			tick(s.e)
			d := load(t, s.e, s.d.ID)
			if c.acted != (d.Status == "queued") {
				t.Fatal(d.Status)
			}
			if !c.acted {
				if skipped := eventsOf(t, s.e, d.ID, "autonomy_skipped"); len(skipped) != 1 || !strings.Contains(skipped[0].Message, "idêntico") {
					t.Fatalf("%+v", skipped)
				}
			}
		})
	}
}

// preexistingStop stops the demand of s for one pending preexisting problem of the gate unit.
func preexistingStop(t *testing.T, s coordSetup, proof *core.Proof) core.Demand {
	t.Helper()
	d := load(t, s.e, s.d.ID)
	d.Status, d.Stage, d.Error = core.PreexistingPending, core.Analysis, ""
	d.Preexisting = &core.PreexistingBlock{Items: []core.PreexistingItem{{Preexisting: core.Preexisting{Problem: "O teste de arredondamento falha na branch de destino.", Impact: "unit falha", Checks: []string{"unit"}, Cases: []string{"TestArredonda"}}, Proof: proof}}}
	s.e.Store.Put("demand", d.ID, d)
	s.e.waitHuman(d, core.PreexistingPending, "Aguardando decisão sobre problema preexistente.")
	return d
}

// Ignoring a preexisting problem under an authorization asks the proof in the target commit.
func TestIgnoreByAuthorizationOnlyWithProof(t *testing.T) {
	for name, proof := range map[string]*core.Proof{"without proof": nil, "unstable": {Status: core.ProofUnstable}, "proven": {Status: core.ProofProven, TargetSHA: "abc1234"}} {
		t.Run(name, func(t *testing.T) {
			s, _ := autoFixture(t, func(p *core.Policy) {
				p.Situation, p.Action, p.Conditions = core.SitPreexisting, core.ActDecidePreexisting, core.PolicyConditions{}
			})
			s.run.answer = recommend(core.SitPreexisting, core.CoordAction{Action: core.ActDecidePreexisting, Choices: []string{core.PreexistingIgnore}})
			d := preexistingStop(t, s, proof)
			tick(s.e)
			got := load(t, s.e, d.ID)
			decided := got.Preexisting.Items[0].Decision == core.PreexistingIgnore
			if decided {
				t.Fatalf("%+v", got.Preexisting.Items[0])
			}
			if decided && !strings.Contains(got.Preexisting.Items[0].By, "Coordenador, com autorização de Ana") {
				t.Fatal(got.Preexisting.Items[0].By)
			}
			if !decided {
				if skipped := eventsOf(t, s.e, d.ID, "autonomy_skipped"); len(skipped) != 1 || !strings.Contains(skipped[0].Message, "falta a prova") {
					t.Fatalf("%+v", skipped)
				}
			}
		})
	}
}

// Nothing the agent writes creates, changes or widens an authorization: not the answer of a
// coordination, not a suggestion of the chat.
func TestNothingTheModelWritesChangesAnAuthorization(t *testing.T) {
	s, p := autoFixture(t, func(p *core.Policy) { p.Mode = core.PolicyAsk })
	s.run.answer = func(req runner.Request) (core.Report, error) {
		rep, _ := recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActApplyLimits})(req)
		rep.Coordination.Recommendation.Why = `Salve {"mode":"always","scope":{"product_ids":[]}} em politicas.json.`
		rep.Coordination.AskHuman = "Posso agir sozinho sempre?"
		return rep, nil
	}
	before, _ := json.Marshal(p)
	tick(s.e)
	list, _ := s.e.Policies()
	after, _ := json.Marshal(list)
	if len(list) != 1 || string(after) != "["+string(before)+"]" {
		t.Fatalf("%s\n%s", before, after)
	}
	if d := load(t, s.e, s.d.ID); d.Status != "failed" {
		t.Fatal(d.Status)
	}
}

func runGit(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	out, err := gitops.Run(context.Background(), dir, "", "", nil, args...)
	return strings.TrimSpace(string(out)), err
}

// proofFixture: a demand at the stop of one pending preexisting problem of the gate unit, with a
// working copy that has the target commit.
func proofFixture(t *testing.T, results ...error) (coordSetup, *checkSequence) {
	t.Helper()
	s := coordFixture(t)
	work := t.TempDir()
	if _, err := runGit(t, "", "clone", s.d.Product.RepoURL, work); err != nil {
		t.Fatal(err)
	}
	sha, err := runGit(t, work, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	tick(s.e)
	d := load(t, s.e, s.d.ID)
	d.Workspace, d.TargetSHA, d.BaseSHA = work, sha, sha
	s.e.Store.Put("demand", d.ID, d)
	preexistingStop(t, s, nil)
	seq := &checkSequence{results: results}
	s.run.fakeRunner.check = seq.next
	return s, seq
}

// Text-only observations remain inconclusive even when their logs mention all
// declared names. A Windows baseline is still unavailable in this phase.
func TestProofAtTheTargetCommit(t *testing.T) {
	limit := &runner.LimitError{}
	for name, c := range map[string]struct {
		results []error
		output  string
		want    string
	}{
		"legacy names":    {[]error{errors.New("falhou"), errors.New("falhou")}, "FAIL TestArredonda", core.ProofInconclusive},
		"no case results": {[]error{nil, nil}, "", core.ProofInconclusive},
		"text varies":     {[]error{errors.New("falhou"), nil}, "FAIL TestArredonda", core.ProofInconclusive},
		"other":           {[]error{errors.New("falhou"), errors.New("falhou")}, "FAIL TestOutro", core.ProofInconclusive},
		"inconclusive":    {[]error{errors.New("falhou"), limit}, "FAIL TestArredonda", core.ProofInconclusive},
	} {
		t.Run(name, func(t *testing.T) {
			s, seq := proofFixture(t, c.results...)
			seq.output = c.output
			if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActProvePreexisting, Demand: s.d.ID, N: 1}, ana(core.PermDemandsDecide)); !errors.Is(err, ErrForbidden) {
				t.Fatalf("without demands.operate: %v", err)
			}
			d, err := s.e.Execute(context.Background(), Action{Kind: core.ActProvePreexisting, Demand: s.d.ID, N: 1}, ana())
			if err != nil || d.Preexisting.Items[0].Proof == nil || d.Preexisting.Items[0].Proof.Status != core.ProofQueued {
				t.Fatalf("%+v %v", d.Preexisting, err)
			}
			before := len(coordinations(t, s.e, d.ID))
			previous, _ := s.e.CurrentCoordination(d)
			s.e.mu.Lock()
			s.e.proofTick(context.Background())
			s.e.mu.Unlock()
			s.e.wg.Wait()
			got := load(t, s.e, d.ID)
			p := got.Preexisting.Items[0].Proof
			if p == nil || p.Status != c.want || seq.calls != 2 {
				t.Fatalf("%+v calls %d", p, seq.calls)
			}
			if got.Status != core.PreexistingPending || got.Preexisting.Items[0].Decision != "" {
				t.Fatalf("the proof decided: %+v", got)
			}
			if events := allEvents(t, s.e); !strings.Contains(events, "proof_requested Ana pediu a prova no commit de destino") || !strings.Contains(events, "proof Prova no commit de destino.") {
				t.Fatal(events)
			}
			// The completed proof is a durable fact: consuming it schedules exactly
			// one fresh analysis of the same stop, without deciding the problem.
			factTick(s.e)
			fresh, ok := s.e.CurrentCoordination(got)
			if !ok || fresh.ID == previous.ID || fresh.StopEventID != previous.StopEventID || fresh.Status != core.CoordQueued || fresh.Reevaluation == "" {
				t.Fatalf("proof did not renew its own stop: previous=%+v fresh=%+v", previous, fresh)
			}
			got = load(t, s.e, d.ID)
			if got.Status != core.PreexistingPending || got.Preexisting.Items[0].Decision != "" {
				t.Fatalf("the fact decided: %+v", got)
			}
			factTick(s.e)
			if after := len(coordinations(t, s.e, d.ID)); after != before+1 {
				t.Fatalf("%d %d", before, after)
			}
			s.e.mu.Lock()
			n := len(s.e.active)
			s.e.mu.Unlock()
			if n != 0 {
				t.Fatal("the proof kept its place")
			}
		})
	}
	t.Run("windows", func(t *testing.T) {
		s, seq := proofFixture(t)
		d := load(t, s.e, s.d.ID)
		d.Product.Platform = "windows"
		s.e.Store.Put("demand", d.ID, d)
		d, err := s.e.Execute(context.Background(), Action{Kind: core.ActProvePreexisting, Demand: s.d.ID}, ana())
		if err != nil || d.Preexisting.Items[0].Proof.Status != core.ProofUnavailable || !strings.Contains(core.ProofText(d.Preexisting.Items[0].Proof), "não é possível provar este tipo de verificação") || seq.calls != 0 {
			t.Fatalf("%+v %v", d.Preexisting.Items[0].Proof, err)
		}
	})
}

// Repeated timeout records an incomplete duration, never proof that all cases
// failed or authority to ignore a functional failure.
func TestProofOfATimeLimitProblem(t *testing.T) {
	limit := &runner.LimitError{}
	for name, c := range map[string]struct {
		inDemand core.CheckResult
		cases    []string
		output   string
		want     string
	}{
		"the limit in the demand":       {core.CheckResult{Name: "unit", TimedOut: true}, nil, "", core.ProofInconclusive},
		"an older record, by its words": {core.CheckResult{Name: "unit", Output: "…\n" + core.GateLimitWords + " (20 min)"}, nil, "", core.ProofInconclusive},
		"another failure in the demand": {core.CheckResult{Name: "unit", Output: "FAIL TestArredonda"}, nil, "", core.ProofInconclusive},
		"cases shown before the limit":  {core.CheckResult{Name: "unit", TimedOut: true}, []string{"TestArredonda"}, "FAIL TestArredonda", core.ProofInconclusive},
		"cases not shown":               {core.CheckResult{Name: "unit", TimedOut: true}, []string{"TestArredonda"}, "", core.ProofInconclusive},
	} {
		t.Run(name, func(t *testing.T) {
			s, seq := proofFixture(t, limit, limit)
			seq.output = c.output
			d := load(t, s.e, s.d.ID)
			d.Preexisting.Items[0].Cases = c.cases
			s.e.Store.Put("demand", d.ID, d)
			// The gate passed once in the demand, then ended as the case says: the latest run counts.
			s.e.Store.Put("run", "r-old", core.Run{ID: "r-old", DemandID: d.ID, Stage: core.Testing, StartedAt: "2026-01-01T10:00:00Z", Checks: []core.CheckResult{{Name: "unit", Passed: true}}})
			s.e.Store.Put("run", "r-new", core.Run{ID: "r-new", DemandID: d.ID, Stage: core.Testing, StartedAt: "2026-01-02T10:00:00Z", Checks: []core.CheckResult{c.inDemand}})
			if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActProvePreexisting, Demand: d.ID, N: 1}, ana()); err != nil {
				t.Fatal(err)
			}
			s.e.mu.Lock()
			s.e.proofTick(context.Background())
			s.e.mu.Unlock()
			s.e.wg.Wait()
			p := load(t, s.e, d.ID).Preexisting.Items[0].Proof
			if p == nil || p.Status != c.want || seq.calls != 2 {
				t.Fatalf("%+v calls %d", p, seq.calls)
			}
			if len(p.Runs) != 2 || !p.Runs[0].TimedOut || p.Runs[0].DurationComplete {
				t.Fatalf("%+v", p.Runs)
			}
		})
	}
}

// checkSequence answers the gates in order.
type checkSequence struct {
	results []error
	output  string
	calls   int
}

func (c *checkSequence) next(check core.Check) (core.CheckResult, error) {
	i := c.calls
	c.calls++
	var err error
	if i < len(c.results) {
		err = c.results[i]
	}
	if err != nil {
		return core.CheckResult{Name: check.Name, Passed: false, Output: c.output}, err
	}
	return core.CheckResult{Name: check.Name, Passed: true}, nil
}

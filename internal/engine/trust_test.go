package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// setTrust puts the product of the demand of s in level, set by Ana, with ceilings when given.
func setTrust(t *testing.T, s coordSetup, level string, ceilings *core.TrustCeilings) core.Product {
	t.Helper()
	p, err := s.e.SetProductTrust(s.d.ProductID, level, ceilings, "Ana", "ana")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// fullFixture is coordFixture in auto, with the product of the demand in full trust and no
// authorization at all.
func fullFixture(t *testing.T, settings ...func(*core.Settings)) coordSetup {
	t.Helper()
	settings = append([]func(*core.Settings){func(set *core.Settings) { set.CoordinatorMode = core.CoordinatorAuto }}, settings...)
	s := coordFixture(t, settings...)
	setTrust(t, s, core.TrustFull, nil)
	return s
}

// In observe the coordinator never acts on the product, even with an authorization that covers the
// stop; the coordination says why, and what full trust would have done.
func TestObserveNeverActsEvenWithAnAuthorization(t *testing.T) {
	s, _ := autoFixture(t, nil)
	setTrust(t, s, core.TrustObserve, nil)
	tick(s.e)
	waiting(t, s, "nível Observa")
	c := coordinations(t, s.e, s.d.ID)[0]
	if c.Autonomy == nil || c.Autonomy.Status != core.AutonomySkipped || c.WouldAct == nil || !c.WouldAct.Act || core.WouldActText(c.WouldAct) != "agiria: aplicar os limites de tempo do cadastro e retomar" {
		t.Fatalf("%+v %+v", c.Autonomy, c.WouldAct)
	}
}

// In full trust the coordinator takes a safe recommendation at medium confidence with no authorization:
// the event carries the diagnosis, the evidence, the ground and the counters; the use carries the
// product and the counters; the outcome says who set the level; the counters come from what is
// recorded, so a new engine on the same store (a restart) reads the same.
func TestFullTrustActsWithoutAnAuthorization(t *testing.T) {
	s := fullFixture(t)
	s.run.answer = recommendWith(core.SitStageTimeout, core.CoordAction{Action: core.ActApplyLimits}, "medium")
	tick(s.e)
	s.e.noticeWG.Wait()
	d := load(t, s.e, s.d.ID)
	if d.Status != "queued" || d.Product.StageTimeoutMinutes != 120 {
		t.Fatalf("%+v", d.Status)
	}
	acted := eventsOf(t, s.e, d.ID, "coordinated")
	if len(acted) != 1 || acted[0].Via != core.ViaAuthorization || acted[0].Actor != CoordinatorName {
		t.Fatalf("%+v", acted)
	}
	for _, want := range []string{"O coordenador aplicou sozinho", "Diagnóstico: O desenvolvimento passou do limite antigo", "(confiança média)", "Evidências: demanda: limite da etapa 5 min; produto: limite da etapa 120 min",
		"Fundamento: confiança plena do produto, ligada por Ana", "Tetos: 1 de 8 ações do coordenador nesta demanda", "1 de 50 ações hoje no produto"} {
		if !strings.Contains(acted[0].Message, want) {
			t.Fatalf("want %q in %s", want, acted[0].Message)
		}
	}
	if limits := eventsOf(t, s.e, d.ID, "limits"); len(limits) != 1 || !strings.Contains(limits[0].Message, "Coordenador, em confiança plena do produto (ligada por Ana)") {
		t.Fatalf("%+v", limits)
	}
	uses, _ := s.e.Store.PolicyUses("", d.ID)
	if len(uses) != 1 || uses[0].PolicyID != "" || uses[0].Trust != core.TrustFull || uses[0].ProductID != d.ProductID || uses[0].Counters == nil || uses[0].Counters.Actions != 1 || uses[0].EventID != acted[0].ID {
		t.Fatalf("%+v", uses)
	}
	c := coordinations(t, s.e, d.ID)[0]
	if c.Outcome == nil || c.Outcome.AppliedByTrust != "Ana" || c.Outcome.AppliedByPolicy != "" || !c.Outcome.ByCoordinator() || c.Autonomy.Status != core.AutonomyActed ||
		c.Autonomy.Trust != core.TrustFull || !strings.Contains(c.Autonomy.Ground, "confiança plena") || c.Autonomy.Counters == nil || c.WouldAct != nil {
		t.Fatalf("%+v %+v", c.Outcome, c.Autonomy)
	}
	again := New(s.e.Store, s.e.Vault, nil, nil, nil, t.TempDir())
	if n := again.TrustCountersOf(d); n.Actions != 1 {
		t.Fatalf("%+v", n)
	}
	if actions, routes := again.ProductUsesToday(d.ProductID); actions != 1 || routes != 0 {
		t.Fatal(actions, routes)
	}
}

// A judgment action in full trust: high confidence acts, medium waits for a person with why.
func TestFullTrustJudgmentAsksHighConfidence(t *testing.T) {
	for _, confidence := range []string{"high", "medium"} {
		t.Run(confidence, func(t *testing.T) {
			s := fullFixture(t)
			s.run.answer = recommendWith(core.SitStageTimeout, core.CoordAction{Action: core.ActGuide, Text: "Rode só a suíte de vendas.", Strategy: core.StrategyNarrowScope}, confidence)
			tick(s.e)
			d := load(t, s.e, s.d.ID)
			if confidence == "high" {
				if d.Status != "queued" || len(eventsOf(t, s.e, d.ID, "coordinated")) != 1 {
					t.Fatalf("%+v", d.Status)
				}
				return
			}
			waiting(t, s, "confiança média numa ação de julgamento")
		})
	}
}

// Full trust does not act where the rule of full trust or the switches of the installation say no.
func TestFullTrustDoesNotActWhereItMustNot(t *testing.T) {
	for name, c := range map[string]struct {
		settings func(*core.Settings)
		setup    func(*testing.T, coordSetup)
		why      string
	}{
		"low confidence": {setup: func(t *testing.T, s coordSetup) {
			s.run.answer = recommendWith(core.SitStageTimeout, core.CoordAction{Action: core.ActApplyLimits}, "low")
		}, why: "confiança baixa numa ação segura"},
		"shadow": {settings: func(set *core.Settings) { set.CoordinatorMode = core.CoordinatorShadow }},
		"never": {setup: func(t *testing.T, s coordSetup) {
			if _, err := s.e.SavePolicy(core.Policy{Situation: core.SitStageTimeout, Action: core.ActApplyLimits, Mode: core.PolicyNever, Scope: core.PolicyScope{ProductIDs: []string{s.d.ProductID}}}, "Bruno", "bruno", ""); err != nil {
				t.Fatal(err)
			}
		}},
		"ask": {setup: func(t *testing.T, s coordSetup) {
			if _, err := s.e.SavePolicy(core.Policy{Situation: core.SitStageTimeout, Action: core.ActApplyLimits, Mode: core.PolicyAsk, Scope: core.PolicyScope{ProductIDs: []string{s.d.ProductID}}}, "Bruno", "bruno", ""); err != nil {
				t.Fatal(err)
			}
		}, why: "a autorização de Bruno diz para recomendar e esperar uma pessoa"},
		"limit not below": {setup: func(t *testing.T, s coordSetup) {
			var p core.Product
			s.e.Store.Get("product", s.d.ProductID, &p)
			p.StageTimeoutMinutes = 5
			s.e.Store.Put("product", p.ID, p)
		}, why: "não é menor que o do cadastro"},
		"ceiling per day of the installation": {setup: func(t *testing.T, s coordSetup) {
			set := LoadSettings(s.e.Store, core.DefaultSettings)
			set.CoordinatorActionsPerDay = 1
			s.e.Store.Put(core.SettingsKind, core.SettingsID, set)
			s.e.Store.Put(core.PolicyUseKind, "u1", core.PolicyUse{ID: "u1", PolicyID: "outra", DemandID: "outra", At: core.Now()})
		}, why: "agiu sozinho 1 vezes hoje"},
	} {
		t.Run(name, func(t *testing.T) {
			var settings []func(*core.Settings)
			if c.settings != nil {
				settings = append(settings, c.settings)
			}
			s := fullFixture(t, settings...)
			if c.setup != nil {
				c.setup(t, s)
			}
			tick(s.e)
			if name == "never" {
				if d := load(t, s.e, s.d.ID); d.Status != "failed" || len(eventsOf(t, s.e, d.ID, "coordinated")) != 0 {
					t.Fatal(d.Status)
				}
				return
			}
			waiting(t, s, c.why)
		})
	}
}

// An answer of the model acts in full trust only with the switch that lets the model act; the rest of
// the checks are the same for any answer.
func TestFullTrustModelAnswerNeedsTheSwitch(t *testing.T) {
	s := fullFixture(t)
	set := LoadSettings(s.e.Store, core.DefaultSettings)
	set.CoordinatorMode = core.CoordinatorShadow
	s.e.Store.Put(core.SettingsKind, core.SettingsID, set)
	tick(s.e)
	set.CoordinatorMode = core.CoordinatorAuto
	c := coordinations(t, s.e, s.d.ID)[0]
	c.Answerer = core.AnswererModel
	d := load(t, s.e, s.d.ID)
	p, _ := s.e.productTrust(d)
	if ok, why := s.e.matchFull(c, d, p, set, time.Now()); ok || !strings.Contains(why, "modelo") {
		t.Fatal(ok, why)
	}
	set.CoordinatorModelActs = true
	if ok, why := s.e.matchFull(c, d, p, set, time.Now()); !ok {
		t.Fatal(why)
	}
	// A refused answer of the ladder never acts, a decision of a person never.
	refused := c
	refused.Refused = "esta ação já foi tentada para esta causa"
	if ok, _ := s.e.matchFull(refused, d, p, set, time.Now()); ok {
		t.Fatal("a refused answer acts")
	}
	human := c
	human.Answer = &core.CoordinationAnswer{}
	*human.Answer = *c.Answer
	human.Answer.Recommendation.Action = core.CoordAction{Action: core.ActCancel, DemandID: d.ID}
	if ok, _ := s.e.matchFull(human, d, p, set, time.Now()); ok {
		t.Fatal("a decision of a person acts")
	}
	if why := s.e.fullRefuse(human, d, p, set, time.Now()); !strings.Contains(why, "sempre de uma pessoa") {
		t.Fatal(why)
	}
	// Giving up without the conditions in code: refused with the reason of the ledger.
	giveUp := c
	giveUp.Answer = &core.CoordinationAnswer{}
	*giveUp.Answer = *c.Answer
	giveUp.Answer.Confidence = "high"
	giveUp.Answer.Recommendation.Action = core.CoordAction{Action: core.ActGiveUp, DemandID: d.ID, Text: "Sem saída."}
	if why := s.e.fullRefuse(giveUp, d, p, set, time.Now()); why == "" || why != s.e.giveUpCheck(d, c.StopEventID).Reason {
		t.Fatal(why)
	}
	// Execute refuses the coordinator without a ground, and with a full trust that is not the one set.
	coord := Actor{Kind: ActorCoordinator, Name: CoordinatorName, Via: core.ViaAuthorization, Coordination: c.ID, Trust: &core.Trust{Level: core.TrustAuthorized}}
	if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActApplyLimits, Demand: d.ID}, coord); !errors.Is(err, ErrCoordinatorActs) {
		t.Fatal(err)
	}
	coord.Trust = &core.Trust{Level: core.TrustFull, SetBy: "Ana", SetAt: "2020-01-01T00:00:00Z"}
	c.Autonomy = &core.Autonomy{Status: core.AutonomyPending, Trust: core.TrustFull, TrustBy: "Ana", TrustAt: coord.Trust.SetAt}
	s.e.Store.Put(core.CoordinationKind, c.ID, c)
	s.e.Store.Put(core.SettingsKind, core.SettingsID, set)
	if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActApplyLimits, Demand: d.ID}, coord); err == nil || !strings.Contains(err.Error(), "nível de confiança do produto mudou") {
		t.Fatal(err)
	}
	if got := load(t, s.e, d.ID); got.Status != "failed" {
		t.Fatal(got.Status)
	}
}

// Ignoring a preexisting problem in full trust asks the proof in the target commit, as under an
// authorization.
func TestFullTrustIgnoreOnlyWithProof(t *testing.T) {
	for name, proof := range map[string]*core.Proof{"without proof": nil, "proven": {Status: core.ProofProven, TargetSHA: "abc1234"}} {
		t.Run(name, func(t *testing.T) {
			s := fullFixture(t)
			s.run.answer = recommend(core.SitPreexisting, core.CoordAction{Action: core.ActDecidePreexisting, Choices: []string{core.PreexistingIgnore}})
			d := preexistingStop(t, s, proof)
			tick(s.e)
			got := load(t, s.e, d.ID)
			decided := got.Preexisting.Items[0].Decision == core.PreexistingIgnore
			if decided != (name == "proven") {
				t.Fatalf("%+v", got.Preexisting.Items[0])
			}
			if decided && !strings.Contains(got.Preexisting.Items[0].By, "em confiança plena do produto") {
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

// Each ceiling of full trust: the cycles, the hours and the actions leave only the exits (the
// recommendation of another path is refused by the controller, saying which ceiling); the actions stop
// the exits too; the route ceiling only the change of route.
func TestFullTrustCeilings(t *testing.T) {
	for name, c := range map[string]struct {
		ceilings *core.TrustCeilings
		setup    func(*testing.T, coordSetup)
		want     string
	}{
		"cycles": {setup: func(t *testing.T, s coordSetup) {
			d := load(t, s.e, s.d.ID)
			d.Iteration = 6
			s.e.Store.Put("demand", d.ID, d)
		}, want: "teto de ciclos: a demanda está no ciclo 6 de 6"},
		"hours": {setup: func(t *testing.T, s coordSetup) {
			start := time.Now().Add(-13 * time.Hour)
			run := core.Run{ID: "r-longa", DemandID: s.d.ID, Stage: core.Development, Status: "failed", StartedAt: start.UTC().Format(time.RFC3339Nano), FinishedAt: start.Add(13 * time.Hour).UTC().Format(time.RFC3339Nano)}
			s.e.Store.Put("run", run.ID, run)
		}, want: "teto de horas de execução: 13,0 h de 12 h"},
		"actions": {ceilings: &core.TrustCeilings{Cycles: 6, Actions: 1, Hours: 12, RoutesPerDay: 10, ActionsPerDay: 50}, setup: func(t *testing.T, s coordSetup) {
			s.e.Store.Put(core.PolicyUseKind, "u1", core.PolicyUse{ID: "u1", DemandID: s.d.ID, Trust: core.TrustFull, At: core.Now()})
		}, want: "teto de ações do coordenador nesta demanda: 1 de 1"},
		"actions per day": {ceilings: &core.TrustCeilings{Cycles: 6, Actions: 8, Hours: 12, RoutesPerDay: 10, ActionsPerDay: 2}, setup: func(t *testing.T, s coordSetup) {
			for i := 0; i < 2; i++ {
				// One recorded before uses carried the product: counted by the product of its demand.
				product := s.d.ProductID
				if i == 1 {
					product = ""
				}
				id := fmt.Sprint("u", i)
				s.e.Store.Put(core.PolicyUseKind, id, core.PolicyUse{ID: id, DemandID: s.d.ID + map[bool]string{true: "", false: "-outra"}[i == 1], ProductID: product, At: core.Now()})
			}
		}, want: "teto de ações do coordenador por dia no produto: 2 de 2 hoje"},
	} {
		t.Run(name, func(t *testing.T) {
			s := fullFixture(t)
			if c.ceilings != nil {
				setTrust(t, s, core.TrustFull, c.ceilings)
			}
			c.setup(t, s)
			tick(s.e)
			d := load(t, s.e, s.d.ID)
			if d.Status != "failed" || len(eventsOf(t, s.e, d.ID, "coordinated")) != 0 {
				t.Fatalf("%+v", d.Status)
			}
			co := coordinations(t, s.e, d.ID)[0]
			if !strings.Contains(co.Refused, c.want) || !strings.Contains(co.Refused, "só as saídas") {
				t.Fatalf("%q", co.Refused)
			}
			// The exits: the cycles and the hours let them act; the actions do not.
			p, _ := s.e.productTrust(d)
			set := LoadSettings(s.e.Store, core.DefaultSettings)
			exit := co
			exit.Refused = ""
			exit.Answer = &core.CoordinationAnswer{}
			*exit.Answer = *co.Answer
			exit.Answer.Recommendation.Action = core.CoordAction{Action: core.ActAskPerson, DemandID: d.ID, Text: "Qual base usar?"}
			why := s.e.fullCeilings(exit, d, p, set, time.Now())
			if acting := name == "cycles" || name == "hours"; acting != (why == "") || !acting && !strings.Contains(why, c.want) {
				t.Fatal(name, why)
			}
			// The page of the demand says which ceiling.
			if tc := p.Ceilings(); tc.CeilingNear(s.e.TrustCountersOf(d)) == "" {
				t.Fatal("a reached ceiling is not near")
			}
		})
	}
	// The route ceiling: 0 changes of route a day refuse only the change of route.
	s := fullFixture(t)
	p := setTrust(t, s, core.TrustFull, &core.TrustCeilings{Cycles: 6, Actions: 8, Hours: 12, RoutesPerDay: 0, ActionsPerDay: 50})
	set := LoadSettings(s.e.Store, core.DefaultSettings)
	set.CoordinatorMode = core.CoordinatorShadow
	s.e.Store.Put(core.SettingsKind, core.SettingsID, set)
	tick(s.e)
	co := coordinations(t, s.e, s.d.ID)[0]
	d := load(t, s.e, s.d.ID)
	if why := s.e.fullCeilings(co, d, p, set, time.Now()); why != "" {
		t.Fatal(why)
	}
	co.Answer.Recommendation.Action = core.CoordAction{Action: core.ActNextRoute, DemandID: d.ID}
	if why := s.e.fullCeilings(co, d, p, set, time.Now()); !strings.Contains(why, "teto de trocas de rota por dia no produto: 0 de 0") {
		t.Fatal(why)
	}
	// More cycles above the ceiling of cycles are refused.
	co.Answer.Recommendation.Action = core.CoordAction{Action: core.ActMoreCycles, DemandID: d.ID, N: 3}
	d.Iteration = 4
	if why := s.e.fullCeilings(co, d, p, set, time.Now()); !strings.Contains(why, "acima do teto de ciclos do produto (6)") {
		t.Fatal(why)
	}
}

// The simulation, where the coordinator did not act: what full trust would have done, both ways.
func TestWouldActBothWays(t *testing.T) {
	for name, c := range map[string]struct {
		confidence, want string
	}{"would": {"high", "agiria: aplicar os limites de tempo do cadastro e retomar"}, "would not": {"low", "não agiria: confiança baixa numa ação segura"}} {
		t.Run(name, func(t *testing.T) {
			s := coordFixture(t)
			s.run.answer = recommendWith(core.SitStageTimeout, core.CoordAction{Action: core.ActApplyLimits}, c.confidence)
			tick(s.e)
			co := coordinations(t, s.e, s.d.ID)[0]
			if got := core.WouldActText(co.WouldAct); !strings.HasPrefix(got, c.want) {
				t.Fatalf("%q", got)
			}
		})
	}
	// Where an authorization acted, there is nothing to simulate.
	s, _ := autoFixture(t, nil)
	tick(s.e)
	if co := coordinations(t, s.e, s.d.ID)[0]; co.WouldAct != nil || co.Autonomy == nil || co.Autonomy.Status != core.AutonomyActed || !strings.Contains(co.Autonomy.Ground, "autorização") {
		t.Fatalf("%+v %+v", co.WouldAct, co.Autonomy)
	}
	uses, _ := s.e.Store.PolicyUses("", s.d.ID)
	if len(uses) != 1 || uses[0].ProductID != s.d.ProductID || uses[0].Counters == nil {
		t.Fatalf("%+v", uses)
	}
}

// The level changes only with a known level and ceilings in range, and every change is an event.
func TestSetProductTrust(t *testing.T) {
	s := coordFixture(t)
	if _, err := s.e.SetProductTrust(s.d.ProductID, "total", nil, "Ana", "ana"); !errors.Is(err, core.ErrTrustLevel) {
		t.Fatal(err)
	}
	if _, err := s.e.SetProductTrust(s.d.ProductID, core.TrustFull, &core.TrustCeilings{Cycles: 1}, "Ana", "ana"); err == nil {
		t.Fatal("ceilings out of range saved")
	}
	if _, err := s.e.SetProductTrust("nao-existe", core.TrustFull, nil, "Ana", "ana"); !errors.Is(err, ErrNoProduct) {
		t.Fatal(err)
	}
	p := setTrust(t, s, core.TrustFull, nil)
	if p.Trust.Previous != core.TrustAuthorized || p.TrustCeilings != nil {
		t.Fatalf("%+v", p.Trust)
	}
	// The same level again changes nothing, not even who set it.
	if again, _ := s.e.SetProductTrust(s.d.ProductID, core.TrustFull, nil, "Bruno", "bruno"); again.Trust.SetBy != "Ana" {
		t.Fatalf("%+v", again.Trust)
	}
	if events := allEvents(t, s.e); strings.Count(events, "product_trust") != 1 || !strings.Contains(events, "Ana mudou o nível de confiança do coordenador") {
		t.Fatal(events)
	}
}

package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/llm/llmtest"
	"github.com/marcos14/praxis/internal/runner"
)

// setProduct changes the registration of the product of s.
func setProduct(t *testing.T, s coordSetup, change func(*core.Product)) {
	t.Helper()
	var p core.Product
	if err := s.e.Store.Get("product", s.d.ProductID, &p); err != nil {
		t.Fatal(err)
	}
	change(&p)
	if err := s.e.Store.Put("product", p.ID, p); err != nil {
		t.Fatal(err)
	}
}

// withRoot is answer with the root cause of kind.
func withRoot(answer func(runner.Request) (core.Report, error), kind string) func(runner.Request) (core.Report, error) {
	return func(req runner.Request) (core.Report, error) {
		rep, err := answer(req)
		if rep.Coordination != nil {
			rep.Coordination.RootCause.Kind = kind
		}
		return rep, err
	}
}

// againAfter has a person take action at the stop of now and stops the demand again by the same cause.
func againAfter(t *testing.T, s coordSetup, act Action, sha string) {
	t.Helper()
	act.Demand = s.d.ID
	if _, err := s.e.Execute(context.Background(), act, ana()); err != nil {
		t.Fatal(err)
	}
	d := load(t, s.e, s.d.ID)
	stopAt(t, s.e, &d, core.Development, sha, timeLimit)
}

func lastPrompt(s coordSetup) string {
	return s.run.requests[len(s.run.requests)-1].Prompt
}

// An agent that recommends, at the second stop by a cause, a path already tried for it: the answer is
// kept with the diagnosis and without a recommendation, nothing runs again, a person decides; another
// path is accepted. The first stop is as before.
func TestAgentRepeatIsTakenOut(t *testing.T) {
	s := coordFixture(t)
	s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActResume})
	tick(s.e)
	first := coordinations(t, s.e, s.d.ID)[0]
	if first.Refused != "" || first.Text == "" || !strings.Contains(lastPrompt(s), "ESCADA DESTA CAUSA: esta é a 1ª parada por esta causa, de 3 tentativas") || strings.Contains(lastPrompt(s), "Regra: um caminho já tentado") {
		t.Fatalf("%+v\n%s", first, lastPrompt(s))
	}
	againAfter(t, s, Action{Kind: core.ActResume}, "c2")
	tick(s.e)
	c := coordinations(t, s.e, s.d.ID)[0]
	if s.run.calls() != 2 || c.Status != core.CoordDone || !strings.Contains(c.Refused, "esta ação já foi tentada para esta causa e a causa voltou: retomar como está") || c.RefusedAction != core.ActResume || c.Text != "" || c.Answer == nil || c.Answer.Diagnosis == "" {
		t.Fatalf("%d %+v", s.run.calls(), c)
	}
	if events := allEvents(t, s.e); !strings.Contains(events, "Sem recomendação: o coordenador só propôs caminhos já tentados para esta causa; a decisão fica com uma pessoa (esta ação já foi tentada para esta causa e a causa voltou: retomar como está).") {
		t.Fatal(events)
	}
	if !strings.Contains(lastPrompt(s), "Regra: um caminho já tentado para esta causa é recusado pelo controlador") || !strings.Contains(lastPrompt(s), "Se esta causa parar a demanda de novo, só as saídas ficam possíveis.") {
		t.Fatal(lastPrompt(s))
	}
	if _, err := s.e.AcceptRecommendation(context.Background(), s.d.ID, c.ID, ana()); err == nil {
		t.Fatal("a refused recommendation was accepted")
	}
	// Another path at the same stop by a new coordination: accepted.
	againAfter(t, s, Action{Kind: core.ActApplyLimits}, "c3")
	setProduct(t, s, func(p *core.Product) { p.AttemptsPerCause = 4 })
	s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActGuide, Strategy: core.StrategyOnlyDemandTests, Text: "Rode só os testes de vendas."})
	tick(s.e)
	if c := coordinations(t, s.e, s.d.ID)[0]; c.Refused != "" || c.Text == "" {
		t.Fatalf("%+v", c)
	}
}

// The model is asked once for another path in the same conversation; a second repeat is kept without
// a recommendation.
func TestModelLadderRepair(t *testing.T) {
	ready := func(t *testing.T) (coordSetup, *llmtest.Server) {
		s, srv := modelFixture(t)
		srv.Add(llmtest.Text("Pronto."), limitsAnswer(s.d.ID))
		tick(s.e)
		againAfter(t, s, Action{Kind: core.ActResume}, "c2")
		return s, srv
	}
	t.Run("another path", func(t *testing.T) {
		s, srv := ready(t)
		srv.Add(llmtest.Text("Pronto."), llmtest.JSON(answerFor(s.d.ID, core.CoordAction{Action: core.ActResume})), limitsAnswer(s.d.ID))
		tick(s.e)
		reqs := srv.Requests()
		if len(reqs) != 5 {
			t.Fatal(len(reqs))
		}
		if brief := reqs[2].Messages[1].Content; !strings.Contains(brief, "ESCADA DESTA CAUSA: esta é a 2ª parada por esta causa") {
			t.Fatal(brief)
		}
		repair := reqs[4].Messages[len(reqs[4].Messages)-1]
		if !strings.Contains(repair.Content, "O controlador recusou a recomendação: esta ação já foi tentada para esta causa e a causa voltou: retomar como está") || reqs[4].ResponseFormat == nil {
			t.Fatalf("%+v", repair)
		}
		c := coordinations(t, s.e, s.d.ID)[0]
		if c.Status != core.CoordDone || c.Refused != "" || c.Answer.Recommendation.Action.Action != core.ActApplyLimits {
			t.Fatalf("%+v", c)
		}
	})
	t.Run("repeated twice", func(t *testing.T) {
		s, srv := ready(t)
		again := llmtest.JSON(answerFor(s.d.ID, core.CoordAction{Action: core.ActResume}))
		srv.Add(llmtest.Text("Pronto."), again, llmtest.JSON(answerFor(s.d.ID, core.CoordAction{Action: core.ActResume})))
		tick(s.e)
		if len(srv.Requests()) != 5 {
			t.Fatal(len(srv.Requests()))
		}
		c := coordinations(t, s.e, s.d.ID)[0]
		if c.Status != core.CoordDone || !strings.Contains(c.Refused, "já foi tentada") || c.Text != "" {
			t.Fatalf("%+v", c)
		}
		if !strings.Contains(allEvents(t, s.e), "Sem recomendação: o coordenador só propôs caminhos já tentados para esta causa") {
			t.Fatal(allEvents(t, s.e))
		}
	})
	// A schema repair and a ladder repair are two kinds: each is allowed once.
	t.Run("schema and ladder", func(t *testing.T) {
		s, srv := ready(t)
		bad := answerFor(s.d.ID, core.CoordAction{Action: core.ActApplyLimits})
		bad.Situation = core.SitCycleLimit
		srv.Add(llmtest.Text("Pronto."), llmtest.JSON(bad), llmtest.JSON(answerFor(s.d.ID, core.CoordAction{Action: core.ActResume})), limitsAnswer(s.d.ID))
		tick(s.e)
		if len(srv.Requests()) != 6 {
			t.Fatal(len(srv.Requests()))
		}
		if c := coordinations(t, s.e, s.d.ID)[0]; c.Status != core.CoordDone || c.Refused != "" || c.Answer.Recommendation.Action.Action != core.ActApplyLimits {
			t.Fatalf("%+v", c)
		}
	})
}

// With the attempts per cause of the product reached only the exits are offered, and anything else is
// taken out; a person's buttons stay. N=2 ends the ladder at the second stop; N=5 leaves room at the third.
func TestOnlyExitsAtTheEndOfTheLadder(t *testing.T) {
	t.Run("N=2", func(t *testing.T) {
		s, _ := autoFixture(t, func(p *core.Policy) { p.Action, p.Conditions = core.ActApplyLimits, core.PolicyConditions{} })
		setProduct(t, s, func(p *core.Product) { p.AttemptsPerCause = 2 })
		s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActNone})
		tick(s.e)
		againAfter(t, s, Action{Kind: core.ActResume}, "c2")
		s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActApplyLimits})
		tick(s.e)
		prompt := lastPrompt(s)
		if !strings.Contains(prompt, "AÇÕES POSSÍVEIS: ask_person, none\n") || !strings.Contains(prompt, "A escada chegou ao fim") {
			t.Fatal(prompt)
		}
		c := coordinations(t, s.e, s.d.ID)[0]
		if !strings.Contains(c.Refused, "esta é a 2ª parada por esta causa, e o produto permite 2 tentativas por causa: só as saídas") {
			t.Fatalf("%+v", c)
		}
		// Even under an authorization, in auto, the coordinator does not act.
		if d := load(t, s.e, s.d.ID); d.Status != "failed" || len(eventsOf(t, s.e, d.ID, "coordinated")) != 0 {
			t.Fatal(d.Status)
		}
		// A person is never blocked: resuming again, guiding with any strategy.
		if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActResume, Demand: s.d.ID}, ana()); err != nil {
			t.Fatal(err)
		}
		d := load(t, s.e, s.d.ID)
		stopAt(t, s.e, &d, core.Development, "c3", timeLimit)
		if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActGuide, Demand: s.d.ID, Text: "De novo.", Strategy: core.StrategyOther}, ana()); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("N=5", func(t *testing.T) {
		s := coordFixture(t)
		setProduct(t, s, func(p *core.Product) { p.AttemptsPerCause = 5 })
		s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActNone})
		tick(s.e)
		againAfter(t, s, Action{Kind: core.ActResume}, "c2")
		tick(s.e)
		againAfter(t, s, Action{Kind: core.ActApplyLimits}, "c3")
		s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActGuide, Strategy: core.StrategySplitPhases, Text: "Uma parte por vez."})
		tick(s.e)
		prompt := lastPrompt(s)
		if !strings.Contains(prompt, "esta é a 3ª parada por esta causa, de 5 tentativas") || strings.Contains(prompt, "A escada chegou ao fim") || !strings.Contains(prompt, "AÇÕES POSSÍVEIS: apply_limits, resume, guide, ask_person, give_up, none") {
			t.Fatal(prompt)
		}
		if c := coordinations(t, s.e, s.d.ID)[0]; c.Refused != "" || c.Text == "" {
			t.Fatalf("%+v", c)
		}
		// Giving up asks the attempts of the product: 5 stops, not 3.
		if g := s.e.giveUpCheck(load(t, s.e, s.d.ID), s.e.currentStop(s.d.ID)); g.Allowed || !strings.Contains(g.Reason, "pede pelo menos 5") {
			t.Fatalf("%+v", g)
		}
	})
}

// A cause in the registration of the product: the coordinator asks the owner, never guides; giving up
// waits for a person to have been asked.
func TestProductRegistryAsksTheOwner(t *testing.T) {
	s := coordFixture(t)
	s.run.answer = withRoot(recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActGuide, Strategy: core.StrategyOther, Text: "Use outra base."}), "product_registry")
	tick(s.e)
	if c := coordinations(t, s.e, s.d.ID)[0]; !strings.Contains(c.Refused, "a causa está no cadastro do produto") {
		t.Fatalf("%+v", c)
	}
	if !strings.Contains(lastPrompt(s), "product_registry") {
		t.Fatal(lastPrompt(s))
	}
}

// routeFixture: s with a route for development (claude with the account's model, codex gpt-5, claude
// opus-x) and an account of codex for development.
func routeFixture(t *testing.T, auto bool) coordSetup {
	t.Helper()
	var s coordSetup
	if auto {
		s, _ = autoFixture(t, func(p *core.Policy) {
			p.Action, p.Conditions = core.ActNextRoute, core.PolicyConditions{MaxPerDemand: 10}
		},
			func(set *core.Settings) { set.CoordinatorActionsPerDemand = 10 })
	} else {
		s = coordFixture(t)
	}
	setProduct(t, s, func(p *core.Product) {
		p.Routes = map[core.Stage][]core.RouteRung{core.Development: {{Harness: "claude"}, {Harness: "codex", Model: "gpt-5"}, {Harness: "claude", Model: "opus-x"}}}
	})
	codex := s.a
	codex.ID, codex.Name, codex.Harness, codex.Roles = "conta-codex", "Conta X", "codex", []core.Stage{core.Development}
	s.e.Store.Put("agent", codex.ID, codex)
	return s
}

// A person changes the route: the stage goes to the next rung with an account, the demand goes back to
// the queue, the event says from where to where; an exhausted route and a demand ended without
// conclusion are refused.
func TestNextRouteByAPerson(t *testing.T) {
	s := routeFixture(t, false)
	s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActNone})
	tick(s.e)
	if !strings.Contains(lastPrompt(s), "next_route para o degrau 1 (claude · modelo da conta)") {
		t.Fatal(lastPrompt(s))
	}
	d, err := s.e.Execute(context.Background(), Action{Kind: core.ActNextRoute, Demand: s.d.ID, Text: "Comece pelo cálculo.", Strategy: core.StrategyChangeApproach}, ana())
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != "queued" || d.StageHarness[core.Development] != "claude" || d.RouteRung[core.Development] != 1 || d.StageModel[core.Development] != "" || !stageIn(d.RouteFresh, core.Development) || d.HumanNotes[len(d.HumanNotes)-1].Text != "Comece pelo cálculo." {
		t.Fatalf("%+v", d)
	}
	if ev := eventsOf(t, s.e, d.ID, "route_changed"); len(ev) != 1 || !strings.Contains(ev[0].Message, "Ana trocou a rota da etapa de desenvolvimento fora da rota (qualquer harness · modelo da conta) para o degrau 1 (claude · modelo da conta) e retomou a demanda. Orientação (estratégia: trocar a abordagem técnica): Comece pelo cálculo.") {
		t.Fatalf("%+v", ev)
	}
	l := ledgerOf(t, s.e, d.ID)
	if a := l.Attempts[len(l.Attempts)-1]; a.Strategy.Action != core.ActNextRoute || a.Strategy.Harness != "claude" || a.Strategy.Name != core.StrategyChangeApproach {
		t.Fatalf("%+v", a)
	}
	for i, want := range []string{"do degrau 1 (claude · modelo da conta) para o degrau 2 (codex · gpt-5)", "do degrau 2 (codex · gpt-5) para o degrau 3 (claude · opus-x)"} {
		d = load(t, s.e, s.d.ID)
		stopAt(t, s.e, &d, core.Development, []string{"c2", "c3"}[i], timeLimit)
		if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActNextRoute, Demand: s.d.ID}, ana()); err != nil {
			t.Fatal(err)
		}
		if ev := eventsOf(t, s.e, d.ID, "route_changed"); !strings.Contains(ev[len(ev)-1].Message, want) {
			t.Fatalf("%+v", ev)
		}
	}
	d = load(t, s.e, s.d.ID)
	if d.StageModel[core.Development] != "opus-x" {
		t.Fatalf("%+v", d.StageModel)
	}
	stopAt(t, s.e, &d, core.Development, "c4", timeLimit)
	if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActNextRoute, Demand: s.d.ID}, ana()); !errors.Is(err, ErrNoRoute) || !strings.Contains(err.Error(), "já foi toda usada") {
		t.Fatal(err)
	}
	// A demand ended without conclusion: reopen it first, for a change of route, a guidance or cycles.
	d = load(t, s.e, s.d.ID)
	d.Status = core.GivenUp
	s.e.Store.Put("demand", d.ID, d)
	for _, act := range []Action{{Kind: core.ActNextRoute}, {Kind: core.ActGuide, Text: "Tente de novo."}, {Kind: core.ActResume}} {
		act.Demand = d.ID
		if _, err := s.e.Execute(context.Background(), act, ana()); !errors.Is(err, ErrGivenUpReopen) || !strings.Contains(err.Error(), "encerrada sem conclusão: reabra com uma orientação") {
			t.Fatal(act.Kind, err)
		}
	}
	if _, err := s.e.Guide(d.ID, "Tente de novo.", "Ana"); !errors.Is(err, ErrGivenUpReopen) {
		t.Fatal(err)
	}
	if _, err := s.e.MoreCycles(d.ID, 1, "", "Ana"); !errors.Is(err, ErrGivenUpReopen) {
		t.Fatal(err)
	}
}

// A rung whose harness has no account with the role is skipped; a route with nothing left says why.
func TestNextRouteSkipsRungsWithoutAnAccount(t *testing.T) {
	s := coordFixture(t)
	setProduct(t, s, func(p *core.Product) {
		p.Routes = map[core.Stage][]core.RouteRung{core.Development: {{Harness: "codex", Model: "gpt-5"}, {Harness: "claude", Model: "opus-x"}}}
	})
	d, err := s.e.NextRoute(s.d.ID, "", "", ana())
	if err != nil || d.RouteRung[core.Development] != 2 || d.StageModel[core.Development] != "opus-x" {
		t.Fatalf("%+v %v", d.RouteRung, err)
	}
	d = load(t, s.e, s.d.ID)
	stopAt(t, s.e, &d, core.Development, "c2", timeLimit)
	if _, err := s.e.NextRoute(s.d.ID, "", "", ana()); !errors.Is(err, ErrNoRoute) {
		t.Fatal(err)
	}
	// Outside an authoring stage there is no route.
	d = load(t, s.e, s.d.ID)
	stopAt(t, s.e, &d, core.Testing, "c3", timeLimit)
	if o := s.e.NextRouteOf(load(t, s.e, s.d.ID)); o.To != 0 || !strings.Contains(o.Reason, "análise ou de desenvolvimento") {
		t.Fatalf("%+v", o)
	}
}

// The coordinator changes the route only for a cause in the code of the demand or in the request, and
// by itself only in auto under an authorization; the attempt records the harness and the model, and the
// same rung is not proposed again for the cause.
func TestNextRouteByTheCoordinator(t *testing.T) {
	t.Run("cause outside the code", func(t *testing.T) {
		s := routeFixture(t, true)
		s.run.answer = withRoot(recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActNextRoute}), "test_environment")
		tick(s.e)
		if c := coordinations(t, s.e, s.d.ID)[0]; !strings.Contains(c.Refused, "trocar a rota só vale quando a causa está no código da demanda ou no pedido") {
			t.Fatalf("%+v", c)
		}
		if d := load(t, s.e, s.d.ID); d.Status != "failed" || d.RouteRung[core.Development] != 0 {
			t.Fatal(d.Status)
		}
	})
	t.Run("under an authorization", func(t *testing.T) {
		s := routeFixture(t, true)
		s.run.answer = withRoot(recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActNextRoute}), "demand_code")
		tick(s.e)
		d := load(t, s.e, s.d.ID)
		if d.Status != "queued" || d.RouteRung[core.Development] != 1 || d.StageHarness[core.Development] != "claude" {
			t.Fatalf("%s %+v", d.Status, d.RouteRung)
		}
		if ev := eventsOf(t, s.e, d.ID, "route_changed"); len(ev) != 1 || !strings.Contains(ev[0].Message, "Coordenador, com autorização de Ana trocou a rota") {
			t.Fatalf("%+v", ev)
		}
		// The cause comes back: the next rung, not the one already tried.
		stopAt(t, s.e, &d, core.Development, "c2", timeLimit)
		tick(s.e)
		d = load(t, s.e, s.d.ID)
		if d.RouteRung[core.Development] != 2 || d.StageModel[core.Development] != "gpt-5" {
			t.Fatalf("%+v %+v", d.RouteRung, coordinations(t, s.e, s.d.ID)[0])
		}
		l := ledgerOf(t, s.e, d.ID)
		if a := l.Attempts[len(l.Attempts)-1]; a.Strategy.Harness != "codex" || a.Strategy.Model != "gpt-5" || a.Via != core.ViaAuthorization {
			t.Fatalf("%+v", a)
		}
	})
	t.Run("shadow", func(t *testing.T) {
		s := routeFixture(t, false)
		s.run.answer = withRoot(recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActNextRoute}), "demand_code")
		tick(s.e)
		if d := load(t, s.e, s.d.ID); d.Status != "failed" || d.RouteRung[core.Development] != 0 {
			t.Fatal(d.Status)
		}
		if c := coordinations(t, s.e, s.d.ID)[0]; c.Refused != "" || !strings.Contains(c.Text, "rota") {
			t.Fatalf("%+v", c)
		}
	})
}

// A demand of a product with a route starts its authoring stage at the first rung with an account, and
// the stage runs with the model of the rung; a harness chosen by a person is kept.
func TestRouteStartsAtTheFirstRungWithAnAccount(t *testing.T) {
	e, d, a, _, _ := fixture(t)
	e.Store.Put("agent", a.ID, a)
	var p core.Product
	e.Store.Get("product", d.ProductID, &p)
	p.Routes = map[core.Stage][]core.RouteRung{core.Analysis: {{Harness: "codex", Model: "gpt-5"}, {Harness: "claude", Model: "opus-x"}}}
	e.Store.Put("product", p.ID, p)
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	tick(e)
	got := load(t, e, d.ID)
	if got.RouteRung[core.Analysis] != 2 || got.StageHarness[core.Analysis] != "claude" || got.StageModel[core.Analysis] != "opus-x" {
		t.Fatalf("%+v %+v %+v", got.RouteRung, got.StageHarness, got.StageModel)
	}
	if ev := eventsOf(t, e, d.ID, "route_started"); len(ev) != 1 || !strings.Contains(ev[0].Message, "A etapa de análise de produto começa no degrau 2 da rota de escalonamento do produto (claude · opus-x).") {
		t.Fatalf("%+v", ev)
	}
	runs, _ := e.Store.Runs(d.ID)
	if len(runs) == 0 || runs[0].Stage != core.Analysis || runs[0].Model != "opus-x" {
		t.Fatalf("%+v", runs)
	}
	// A harness a person chose is not overridden.
	chosen := core.Demand{Stage: core.Analysis, StageHarness: map[core.Stage]string{core.Analysis: "codex"}}
	if startRoute(&chosen, p, []core.Agent{a}) {
		t.Fatalf("%+v", chosen)
	}
	// A stage reached again keeps its rung.
	again := core.Demand{Stage: core.Analysis, StartedAt: core.Now(), StageHarness: map[core.Stage]string{}}
	if startRoute(&again, p, []core.Agent{a}) {
		t.Fatalf("%+v", again)
	}
}

// After a change of route the account that worked on the stage is not preferred until it runs once.
func TestChooseAfterARouteChange(t *testing.T) {
	agents := []core.Agent{}
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		agents = append(agents, core.Agent{ID: id, Harness: "claude", Enabled: true, CredentialID: "x", Roles: []core.Stage{core.Development, core.Testing, core.Review}})
	}
	d := core.Demand{Stage: core.Development, Authors: []string{"b"}, StageHarness: map[core.Stage]string{}}
	for i := 0; i < 20; i++ {
		if got, _ := Choose(agents, d, nil); got.ID != "b" {
			t.Fatal(got.ID)
		}
	}
	d.RouteFresh = []core.Stage{core.Development}
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		got, _ := Choose(agents, d, nil)
		seen[got.ID] = true
	}
	if len(seen) < 2 {
		t.Fatal(seen)
	}
}

// An authorization of guidance by strategy with a template: the coordinator acts on any text of that
// strategy, and what it applies is the template filled from the stop followed by its text; another
// strategy is not covered.
func TestAuthorizationByStrategyAndTemplate(t *testing.T) {
	authorize := func(p *core.Policy) {
		p.Action, p.Conditions = core.ActGuide, core.PolicyConditions{Strategy: core.StrategyOnlyDemandTests, Template: "Rode só {verificacao}, dentro de {limite}, na etapa de {etapa}."}
	}
	t.Run("same strategy", func(t *testing.T) {
		s, _ := autoFixture(t, authorize)
		s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActGuide, Strategy: core.StrategyOnlyDemandTests, Text: "Confira o log do teste de vendas."})
		tick(s.e)
		d := load(t, s.e, s.d.ID)
		if d.Status != "queued" || len(d.HumanNotes) == 0 {
			t.Fatalf("%s %+v", d.Status, d.HumanNotes)
		}
		if got := d.HumanNotes[len(d.HumanNotes)-1].Text; got != "Rode só não informado, dentro de 5 min, na etapa de desenvolvimento.\nConfira o log do teste de vendas." {
			t.Fatal(got)
		}
	})
	t.Run("other strategy", func(t *testing.T) {
		s, _ := autoFixture(t, authorize)
		s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActGuide, Strategy: core.StrategySplitPhases, Text: "Uma parte por vez."})
		tick(s.e)
		if d := load(t, s.e, s.d.ID); d.Status != "failed" {
			t.Fatal(d.Status)
		}
	})
}

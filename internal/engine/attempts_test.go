package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// stopAt leaves the demand failed in stage with message, on commit sha, as Step does, and calls the
// person.
func stopAt(t *testing.T, e *Engine, d *core.Demand, stage core.Stage, sha, message string) {
	t.Helper()
	d.Status, d.Error, d.Stage, d.CandidateSHA = "failed", message, stage, sha
	if err := e.Store.Put("demand", d.ID, d); err != nil {
		t.Fatal(err)
	}
	e.waitHuman(*d, "error", message)
}

func ledgerOf(t *testing.T, e *Engine, id string) core.CauseLedger {
	t.Helper()
	l, err := e.Ledger(id)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// With the coordinator off, every stop still records the print of its cause; a stop of an account
// is no cause.
func TestStopRecordedWithCoordinatorOff(t *testing.T) {
	e, d, _, _, _ := notifyFixture(t)
	stopAt(t, e, d, core.Development, "c1", "limite de tempo da etapa esgotado (5 min)")
	if list := coordinations(t, e, d.ID); len(list) != 0 {
		t.Fatalf("a coordination with the coordinator off: %+v", list)
	}
	l := ledgerOf(t, e, d.ID)
	if len(l.Stops) != 1 {
		t.Fatalf("%+v", l)
	}
	s := l.Stops[0]
	if s.Occurrence != 1 || s.Print.Situation != core.SitStageTimeout || s.Print.Stage != core.Development || s.CandidateSHA != "c1" || s.Rebuilt || s.Print.Hash == "" {
		t.Fatalf("%+v", s)
	}
	stopAt(t, e, d, core.Development, "c1", "You've hit your usage limit · resets 10pm")
	if l = ledgerOf(t, e, d.ID); len(l.Stops) != 1 {
		t.Fatalf("an account is no cause: %+v", l.Stops)
	}
}

// An action of a person on a stop is an attempt against it; when the same cause stops the demand
// again, on another commit, the attempt is marked: the cause came back. Another cause does not mark it.
func TestAttemptByPersonAndTheCauseComesBack(t *testing.T) {
	e, d, _, _, _ := notifyFixture(t)
	ctx := context.Background()
	stopAt(t, e, d, core.Review, "c1", "agente não conseguiu comprovar a entrega: não há impressora física na VM")
	if _, err := e.Execute(ctx, Action{Kind: core.ActResume, Demand: d.ID}, ana()); err != nil {
		t.Fatal(err)
	}
	l := ledgerOf(t, e, d.ID)
	if len(l.Attempts) != 1 {
		t.Fatalf("%+v", l.Attempts)
	}
	a := l.Attempts[0]
	if a.Strategy.Action != core.ActResume || a.By != "Ana" || a.Via != core.ViaScreen || a.ActorKind != ActorHuman || a.StopEventID != l.Stops[0].EventID || a.Print != l.Stops[0].Print.Hash || a.Returned {
		t.Fatalf("%+v", a)
	}
	// Another cause (the stage ran out of time) leaves it as it was.
	got := load(t, e, d.ID)
	stopAt(t, e, &got, core.Review, "c2", "limite de tempo da etapa esgotado (60 min)")
	if l = ledgerOf(t, e, d.ID); l.Attempts[0].Returned {
		t.Fatalf("another cause marked it: %+v", l.Attempts[0])
	}
	viaChat := ana()
	viaChat.Via = core.ViaChat
	if _, err := e.Execute(ctx, Action{Kind: core.ActGuide, Demand: d.ID, Text: "Rode só os testes da demanda."}, viaChat); err != nil {
		t.Fatal(err)
	}
	// The same cause on a third commit, with other words of the agent.
	got = load(t, e, d.ID)
	stopAt(t, e, &got, core.Review, "c3", "agente não conseguiu comprovar a entrega: o critério 2 pede uma impressora térmica")
	l = ledgerOf(t, e, d.ID)
	if len(l.Stops) != 3 || l.Stops[2].Occurrence != 2 || l.Stops[2].Print.Hash != l.Stops[0].Print.Hash || l.Stops[1].Occurrence != 1 {
		t.Fatalf("%+v", l.Stops)
	}
	if first := l.Attempts[0]; !first.Returned || first.ReturnedEventID != l.Stops[2].EventID {
		t.Fatalf("%+v", first)
	}
	if guided := l.Attempts[1]; guided.Strategy.Action != core.ActGuide || !guided.Strategy.Guided || guided.By != "Ana, pelo chat" || guided.Returned {
		t.Fatalf("%+v", guided)
	}
	// What the page of the demand reads: the second stop by this cause, with what was tried for it.
	s, attempts, ok := e.CauseOf(d.ID, l.Stops[2].EventID)
	if !ok || s.Occurrence != 2 || len(attempts) != 1 || !strings.Contains(core.AttemptText(attempts[0]), "a causa voltou depois") {
		t.Fatalf("%+v %+v", s, attempts)
	}
}

// The coordinator acting under an authorization records its attempt, with the authorization.
func TestAttemptByAuthorization(t *testing.T) {
	s, p := autoFixture(t, nil)
	tick(s.e)
	if d := load(t, s.e, s.d.ID); d.Status != "queued" {
		t.Fatal(d.Status)
	}
	l := ledgerOf(t, s.e, s.d.ID)
	if len(l.Attempts) != 1 {
		t.Fatalf("%+v", l)
	}
	a := l.Attempts[0]
	if a.Strategy.Action != core.ActApplyLimits || a.ActorKind != ActorCoordinator || a.Via != core.ViaAuthorization || a.Policy != p.ID || a.By != "Coordenador, com autorização de Ana" {
		t.Fatalf("%+v", a)
	}
}

// The coordinator stops acting by itself on the third stop by the same cause in the demand, though
// every stop was on another commit; three stops by different causes do not stop it.
func TestLoopCountsTheCauseOnAnyCommit(t *testing.T) {
	resume := func(t *testing.T) coordSetup {
		s, _ := autoFixture(t, func(p *core.Policy) { p.Action, p.Conditions = core.ActResume, core.PolicyConditions{MaxPerDemand: 10} },
			func(set *core.Settings) { set.CoordinatorActionsPerDemand = 10 })
		s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActResume})
		return s
	}
	t.Run("same cause", func(t *testing.T) {
		s := resume(t)
		tick(s.e)
		if got := load(t, s.e, s.d.ID); got.Status != "queued" {
			t.Fatalf("stop 1: %s", got.Status)
		}
		d := load(t, s.e, s.d.ID)
		stopAt(t, s.e, &d, core.Development, "c2", "limite de tempo da etapa esgotado (6 min)")
		tick(s.e)
		// The second stop by the cause: resuming again is a path already tried, refused by the ladder
		// (ladder.go), so the coordinator does not act; a person resumes.
		if got := load(t, s.e, s.d.ID); got.Status != "failed" {
			t.Fatalf("stop 2: the coordinator repeated a path already tried: %s", got.Status)
		}
		if c := coordinations(t, s.e, s.d.ID)[0]; !strings.Contains(c.Refused, "já foi tentada") {
			t.Fatalf("%+v", c)
		}
		if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActResume, Demand: s.d.ID}, ana()); err != nil {
			t.Fatal(err)
		}
		d = load(t, s.e, s.d.ID)
		stopAt(t, s.e, &d, core.Development, "c3", "limite de tempo da etapa esgotado (7 min)")
		tick(s.e)
		if got := load(t, s.e, s.d.ID); got.Status != "failed" {
			t.Fatalf("the coordinator acted on the third stop by the same cause: %s", got.Status)
		}
		c := coordinations(t, s.e, s.d.ID)[0]
		if !c.Loop || c.Occurrence != 3 || c.Print == nil || c.CandidateSHA != "c3" || !strings.Contains(c.Refused, "só as saídas") {
			t.Fatalf("%+v", c)
		}
		events := allEvents(t, s.e)
		for _, want := range []string{"coordination_loop A mesma causa (tempo da etapa esgotado (Desenvolvimento)) parou esta demanda pela 3ª vez, em qualquer commit", "Sem recomendação: esta é a 3ª parada por esta causa"} {
			if !strings.Contains(events, want) {
				t.Fatal(want, "\n", events)
			}
		}
		if strings.Contains(events, "mesmo commit") {
			t.Fatal(events)
		}
		// Two coordinator attempts, both followed by the same cause.
		l := ledgerOf(t, s.e, s.d.ID)
		if len(l.Attempts) != 2 || !l.Attempts[0].Returned || !l.Attempts[1].Returned {
			t.Fatalf("%+v", l.Attempts)
		}
	})
	t.Run("other causes", func(t *testing.T) {
		s := resume(t)
		tick(s.e)
		for i, stage := range []core.Stage{core.Testing, core.Review} {
			d := load(t, s.e, s.d.ID)
			stopAt(t, s.e, &d, stage, "c1", "limite de tempo da etapa esgotado ("+[]string{"6", "7"}[i]+" min)")
			tick(s.e)
			if got := load(t, s.e, s.d.ID); got.Status != "queued" {
				t.Fatalf("stop in %s: %s", stage, got.Status)
			}
		}
		for _, c := range coordinations(t, s.e, s.d.ID) {
			if c.Loop || c.Occurrence != 1 {
				t.Fatalf("%+v", c)
			}
		}
		if events := allEvents(t, s.e); strings.Contains(events, "coordination_loop") {
			t.Fatal(events)
		}
	})
}

// A demand that stopped before the ledger existed gets its stops and attempts rebuilt from its events
// the first time; reading again changes nothing, and the stop of now goes on from them.
func TestLedgerRebuiltFromEvents(t *testing.T) {
	e, d, _, _, _ := notifyFixture(t)
	ev := func(kind, message string) int64 {
		id, err := e.Store.EventID(d.ID, kind, message)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	ev("stage_started", "development · Conta A")
	first := ev("error", "limite de tempo da etapa esgotado (5 min)")
	before := ev("created", "-")
	ev("control", "Retomada por Ana.")
	e.Store.MarkEvents(d.ID, before, []string{"control"}, "Ana", core.ViaScreen)
	ev("stage_started", "development · Conta A")
	ev("error", "limite de tempo da etapa esgotado (7 min)")
	ev("control", "Retomada por Bruno.") // before actor and via were recorded
	ev("stage_started", "testing · Conta B")
	ev(core.PreexistingPending, "A etapa de testes encontrou 1 problema(s) anterior(es) à demanda que impedem a entrega: base suja (faz falhar unit). Um humano decide.")
	ev("preexisting_decided", "Ana decidiu: ignorar.")
	ev("stage_started", "testing · Conta B")
	ev("check", "unit: false") // not an action

	l := ledgerOf(t, e, d.ID)
	if len(l.Stops) != 3 || l.Rebuilt == "" {
		t.Fatalf("%+v", l)
	}
	if l.Stops[0].EventID != first || l.Stops[0].Occurrence != 1 || l.Stops[1].Occurrence != 2 || l.Stops[1].Print.Hash != l.Stops[0].Print.Hash || !l.Stops[0].Rebuilt {
		t.Fatalf("%+v", l.Stops)
	}
	if p := l.Stops[2].Print; p.Situation != core.SitPreexisting || p.Stage != core.Testing || !strings.Contains(p.Text, "unit") {
		t.Fatalf("%+v", p)
	}
	if len(l.Attempts) != 3 {
		t.Fatalf("%+v", l.Attempts)
	}
	byAna, bruno, decided := l.Attempts[0], l.Attempts[1], l.Attempts[2]
	if byAna.Strategy.Action != core.ActResume || byAna.By != "Ana" || !byAna.Returned || byAna.ReturnedEventID != l.Stops[1].EventID || !byAna.Rebuilt {
		t.Fatalf("%+v", byAna)
	}
	if bruno.Strategy.Action != core.ActResume || bruno.By != "" || bruno.Returned || !strings.Contains(core.AttemptText(bruno), "autor não registrado") {
		t.Fatalf("%+v", bruno)
	}
	if decided.Strategy.Action != core.ActDecidePreexisting || decided.StopEventID != l.Stops[2].EventID {
		t.Fatalf("%+v", decided)
	}
	// Idempotent: the second read is the saved ledger, the same.
	again := ledgerOf(t, e, d.ID)
	a, _ := json.Marshal(l)
	b, _ := json.Marshal(again)
	if string(a) != string(b) {
		t.Fatalf("\n%s\n%s", a, b)
	}
	var n int
	e.Store.DB.QueryRow("SELECT COUNT(*) FROM documents WHERE kind=?", core.LedgerKind).Scan(&n)
	if n != 1 {
		t.Fatal(n)
	}
	// The stop of now continues the rebuilt history: third by the same cause, Bruno's attempt came back.
	ev("stage_started", "development · Conta A")
	got := load(t, e, d.ID)
	stopAt(t, e, &got, core.Development, "c9", "limite de tempo da etapa esgotado (9 min)")
	l = ledgerOf(t, e, d.ID)
	if last := l.Stops[len(l.Stops)-1]; last.Occurrence != 3 || last.Rebuilt {
		t.Fatalf("%+v", last)
	}
	if !l.Attempts[1].Returned {
		t.Fatalf("%+v", l.Attempts[1])
	}
}

// The coordination of a stop reads, in its input, which occurrence of its cause it is and what was
// tried before, with whether the cause came back; and it carries the print and the occurrence.
func TestCauseHistoryReachesTheCoordinator(t *testing.T) {
	s := coordFixture(t)
	tick(s.e)
	if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActResume, Demand: s.d.ID}, ana()); err != nil {
		t.Fatal(err)
	}
	d := load(t, s.e, s.d.ID)
	stopAt(t, s.e, &d, core.Development, "outro-commit", "limite de tempo da etapa esgotado (7 min)")
	tick(s.e)
	if s.run.calls() != 2 {
		t.Fatal(s.run.calls())
	}
	prompt := s.run.requests[1].Prompt
	for _, want := range []string{"HISTÓRICO DESTA CAUSA", "Causa desta parada: Tempo da etapa esgotado (Desenvolvimento)", "É a 2ª parada pela mesma causa nesta demanda, em qualquer commit.",
		"Retomar como está · Ana · a causa voltou depois", "ESCADA DESTA CAUSA: esta é a 2ª parada por esta causa, de 3 tentativas", "Já tentado para esta causa: retomar como está", "Ainda não tentado: apply_limits; guide com a estratégia"} {
		if !strings.Contains(prompt, want) {
			t.Fatal(want, "\n", prompt)
		}
	}
	if first := s.run.requests[0].Prompt; !strings.Contains(first, "É a primeira parada por esta causa nesta demanda.") {
		t.Fatal(first)
	}
	c := coordinations(t, s.e, s.d.ID)[0]
	if c.Occurrence != 2 || c.Print == nil || c.Print.Situation != core.SitStageTimeout {
		t.Fatalf("%+v", c)
	}
}

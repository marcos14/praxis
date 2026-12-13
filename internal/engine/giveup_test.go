package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/llm/llmtest"
	"github.com/marcos14/praxis/internal/runner"
)

const timeLimit = "limite de tempo da etapa esgotado (5 min)"

// threeStops leaves the demand of s at its third stop by the same cause: a person resumed it, then
// guided it, and the cause came back after each one, so the conditions of giving up hold. The
// coordinator recommends nothing on the first two; last answers the third.
func threeStops(t *testing.T, s coordSetup, last func(runner.Request) (core.Report, error)) core.Demand {
	t.Helper()
	ctx := context.Background()
	s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActNone})
	tick(s.e)
	for i, act := range []Action{{Kind: core.ActResume}, {Kind: core.ActGuide, Text: "Rode só a suíte de vendas."}} {
		act.Demand = s.d.ID
		if _, err := s.e.Execute(ctx, act, ana()); err != nil {
			t.Fatal(err)
		}
		if i == 1 && last != nil {
			s.run.answer = last
		}
		d := load(t, s.e, s.d.ID)
		stopAt(t, s.e, &d, core.Development, []string{"c2", "c3"}[i], timeLimit)
		tick(s.e)
	}
	return load(t, s.e, s.d.ID)
}

// giveUpAnswer is the recommendation of giving up, with its reason.
func giveUpAnswer() func(runner.Request) (core.Report, error) {
	return recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActGiveUp, Text: "A suíte não cabe no limite da etapa; o time decide se divide a demanda."})
}

// A person gives up a stopped demand: status given_up, a report from the ledger of its causes kept on
// the demand and written in its event, its own notice, nothing published without commits; the question
// and the coordination of the stop close.
func TestPersonGivesUp(t *testing.T) {
	s := coordFixture(t)
	d := threeStops(t, s, nil)
	if d.Status != "failed" {
		t.Fatal(d.Status)
	}
	got, err := s.e.Execute(context.Background(), Action{Kind: core.ActGiveUp, Demand: d.ID, Text: "O limite não comporta a suíte; o time divide a demanda."}, ana())
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != core.GivenUp || got.GivenUp == nil {
		t.Fatalf("%+v", got)
	}
	r := got.GivenUp
	if r.By != "Ana" || r.ByKind != ActorHuman || r.Stops != 3 || len(r.Attempts) != 2 || !r.Attempts[0].Returned || !r.Attempts[1].Returned || r.Stage != core.Development || r.StopEventID == 0 || r.Branch != "" || r.Status != "failed" {
		t.Fatalf("%+v", r)
	}
	ev := lastEvent(t, s.e, d.ID, "given_up")
	for _, want := range []string{core.GivenUpName + ": ", "3 paradas por esta causa", "Tentativas para esta causa:", "Retomar", "Orientar", "Motivo: O limite não comporta a suíte", "Encerrada por Ana"} {
		if !strings.Contains(ev.Message, want) {
			t.Fatal("report without", want, "\n", ev.Message)
		}
	}
	if ev.Actor != "Ana" || ev.Via != core.ViaScreen {
		t.Fatalf("%+v", ev)
	}
	// The notice of the give-up, with the cause.
	s.e.noticeWG.Wait()
	found := false
	for _, m := range s.chat.messages() {
		found = found || (strings.Contains(m.text, core.GivenUpName) && strings.Contains(m.text, "Motivo:") && strings.Contains(m.text, "3 paradas"))
	}
	if !found {
		t.Fatalf("%+v", s.chat.messages())
	}
	// The coordination of the stop has its outcome; a demand given up is never scheduled.
	if c, ok := s.e.CurrentCoordination(got); ok && c.Outcome == nil {
		t.Fatalf("%+v", c)
	}
	tick(s.e)
	if after := load(t, s.e, d.ID); after.Status != core.GivenUp {
		t.Fatal(after.Status)
	}
	// A demand given up is not resumed nor given up again; it is cancelled or reopened.
	if err := s.e.Control(d.ID, "retry", "Ana"); !errors.Is(err, ErrGivenUpReopen) {
		t.Fatal(err)
	}
	if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActGiveUp, Demand: d.ID, Text: "de novo"}, ana()); err == nil {
		t.Fatal("given up twice")
	}
	if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActGiveUp, Demand: d.ID, Text: " "}, ana()); err == nil {
		t.Fatal("given up without a reason")
	}
}

// The question of the stop closes when the demand is given up.
func TestGiveUpClosesTheQuestion(t *testing.T) {
	q := questionFixture(t)
	stop(t, q.e, q.d, timeLimit)
	if _, err := q.e.Execute(context.Background(), Action{Kind: core.ActGiveUp, Demand: q.d.ID, Text: "Sem ambiente para isto."}, ana()); err != nil {
		t.Fatal(err)
	}
	if qd := q.question(t); qd.Status != core.QuestionAnswered || qd.AnswerAction != core.ActGiveUp {
		t.Fatalf("%+v", qd)
	}
}

// With commits of its own the branch is published without a PR/MR; a failed publication goes into
// the report and does not undo the give-up.
func TestGiveUpPublishesTheBranch(t *testing.T) {
	steps := func(t *testing.T, ref string) (*Engine, *core.Demand) {
		e, d, a, _, _ := notifyFixture(t)
		ctx := context.Background()
		if ref != "" {
			d.Ref = ref
			d.NameBranch()
			source := filepath.Join(filepath.Dir(e.Root), "source")
			os.WriteFile(filepath.Join(source, "manual.txt"), []byte("feito à mão\n"), 0644)
			for _, args := range [][]string{{"checkout", "-q", "-b", d.Branch}, {"add", "."}, {"commit", "-m", "manual"}, {"push", "-q", d.Product.RepoURL, d.Branch}, {"checkout", "-q", "main"}} {
				if _, err := gitops.Run(ctx, source, "", "", nil, args...); err != nil {
					t.Fatal(err)
				}
			}
		}
		for _, stage := range []core.Stage{core.Analysis, core.Development} {
			if err := e.Step(ctx, d, stageAgent(a, stage)); err != nil {
				t.Fatal(stage, err)
			}
			e.Store.Put("demand", d.ID, d)
		}
		stopAt(t, e, d, core.Testing, d.CandidateSHA, timeLimit)
		return e, d
	}
	t.Run("published", func(t *testing.T) {
		e, d := steps(t, "")
		got, err := e.Execute(context.Background(), Action{Kind: core.ActGiveUp, Demand: d.ID, Text: "Sem ambiente de testes."}, ana())
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != core.GivenUp || got.GivenUp.Branch != d.Branch || got.GivenUp.BranchError != "" || remoteHead(t, d, d.Branch) != d.CandidateSHA {
			t.Fatalf("%+v %s", got.GivenUp, remoteHead(t, d, d.Branch))
		}
		if ev := lastEvent(t, e, d.ID, "given_up"); !strings.Contains(ev.Message, d.Branch) {
			t.Fatal(ev.Message)
		}
	})
	t.Run("push fails", func(t *testing.T) {
		e, d := steps(t, "77")
		manual := remoteHead(t, d, d.Branch)
		got, err := e.Execute(context.Background(), Action{Kind: core.ActGiveUp, Demand: d.ID, Text: "Sem ambiente de testes."}, ana())
		if err != nil {
			t.Fatal(err)
		}
		saved := load(t, e, d.ID)
		if got.Status != core.GivenUp || saved.Status != core.GivenUp || saved.GivenUp.BranchError == "" || remoteHead(t, d, d.Branch) != manual {
			t.Fatalf("%+v", saved.GivenUp)
		}
		if ev := lastEvent(t, e, d.ID, "given_up"); !strings.Contains(ev.Message, "não foi publicada") {
			t.Fatal(ev.Message)
		}
	})
}

// A person reopens a demand given up with a guidance: back to the stage and cycle where it stopped,
// the guidance kept for every later stage, the mark gone; the count of the cause goes on.
func TestReopenGoesBackWhereItStopped(t *testing.T) {
	s := coordFixture(t)
	d := threeStops(t, s, nil)
	d.Iteration = 2
	s.e.Store.Put("demand", d.ID, d)
	if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActGiveUp, Demand: d.ID, Text: "Sem ambiente."}, ana()); err != nil {
		t.Fatal(err)
	}
	// Only a person, with the permission of deciding, and with a guidance.
	if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActReopen, Demand: d.ID, Text: "Rode só a suíte de vendas."}, ana(core.PermDemandsOperate)); err == nil {
		t.Fatal("reopened without the permission")
	}
	if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActReopen, Demand: d.ID, Text: " "}, ana()); err == nil {
		t.Fatal("reopened without a guidance")
	}
	coordinator := Actor{Kind: ActorCoordinator, Name: CoordinatorName, AuthorizedBy: "Ana", Via: core.ViaAuthorization}
	if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActReopen, Demand: d.ID, Text: "Rode só a suíte de vendas."}, coordinator); err == nil {
		t.Fatal("the coordinator reopened")
	}
	got, err := s.e.Execute(context.Background(), Action{Kind: core.ActReopen, Demand: d.ID, Text: "Divida a suíte: rode só a de vendas."}, ana())
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "queued" || got.Stage != core.Development || got.Iteration != 2 || got.GivenUp == nil || got.GivenUp.Reopened == nil || got.GivenUp.Reopened.By != "Ana" {
		t.Fatalf("%+v", got)
	}
	if n := got.HumanNotes[len(got.HumanNotes)-1]; n.Text != "Divida a suíte: rode só a de vendas." || n.By != "Ana" {
		t.Fatalf("%+v", n)
	}
	if ev := lastEvent(t, s.e, d.ID, "reopened"); !strings.Contains(ev.Message, "Divida a suíte") || ev.Actor != "Ana" {
		t.Fatalf("%+v", ev)
	}
	// The same cause again: its fourth stop, and the reopening is one more attempt after which it came
	// back.
	stopAt(t, s.e, &got, core.Development, "c4", timeLimit)
	l := ledgerOf(t, s.e, d.ID)
	last := l.Stops[len(l.Stops)-1]
	if last.Occurrence != 4 {
		t.Fatalf("%+v", l.Stops)
	}
	reopened := false
	for _, a := range l.Attempts {
		reopened = reopened || (a.Strategy.Action == core.ActReopen && a.Returned)
	}
	if !reopened {
		t.Fatalf("%+v", l.Attempts)
	}
}

// The coordinator recommends giving up only when the conditions hold: earlier, the answer is refused
// with the reason; at the third stop after two different attempts it is accepted, and the analysis
// read that it is possible.
func TestCoordinatorRecommendsGivingUpOnlyWhenItMay(t *testing.T) {
	s := coordFixture(t)
	s.run.answer = giveUpAnswer()
	tick(s.e)
	c := coordinations(t, s.e, s.d.ID)[0]
	// The screen gets the fact; the run keeps the rule it broke.
	var run core.Run
	s.e.Store.Get("run", c.RunID, &run)
	if c.Status == core.CoordDone || !strings.Contains(strings.Join(failures(c), " "), "não seguiu as regras do coordenador") || !strings.Contains(run.Error, "desistir ainda não é possível") {
		t.Fatalf("%+v %+v", c, run)
	}
	if !strings.Contains(s.run.requests[0].Prompt, "Desistir ainda não é possível: esta é a 1ª parada") {
		t.Fatal(s.run.requests[0].Prompt)
	}

	s = coordFixture(t)
	d := threeStops(t, s, giveUpAnswer())
	c = coordinations(t, s.e, s.d.ID)[0]
	if c.Status != core.CoordDone || c.Answer.Recommendation.Action.Action != core.ActGiveUp || d.Status != "failed" {
		t.Fatalf("%+v %s", c, d.Status)
	}
	prompt := s.run.requests[len(s.run.requests)-1].Prompt
	if !strings.Contains(prompt, "DESISTÊNCIA") || !strings.Contains(prompt, "Desistir é possível: a mesma causa parou a demanda 3 vezes e voltou depois de 2 tentativas diferentes") {
		t.Fatal(prompt)
	}
}

// failures are the reasons of the failed tries of a coordination, and its error.
func failures(c core.CoordinationDoc) []string {
	out := []string{c.Error}
	for _, f := range c.Failures {
		out = append(out, f.Reason)
	}
	return out
}

// The coordinator gives up by itself only in auto, under an authorization of a person, and only when
// the conditions hold, checked again right before it acts.
func TestCoordinatorGivesUpOnlyUnderAnAuthorization(t *testing.T) {
	authorize := func(p *core.Policy) { p.Action, p.Conditions = core.ActGiveUp, core.PolicyConditions{} }
	t.Run("auto with an authorization", func(t *testing.T) {
		s, _ := autoFixture(t, authorize)
		d := threeStops(t, s, giveUpAnswer())
		if d.Status != core.GivenUp || d.GivenUp.ByKind != ActorCoordinator || !strings.Contains(d.GivenUp.By, "Coordenador, com autorização de Ana") || d.GivenUp.Stops != 3 {
			t.Fatalf("%s %+v", d.Status, d.GivenUp)
		}
		if acted := eventsOf(t, s.e, d.ID, "coordinated"); len(acted) != 1 {
			t.Fatalf("%+v", acted)
		}
	})
	t.Run("shadow", func(t *testing.T) {
		s, _ := autoFixture(t, authorize, func(set *core.Settings) { set.CoordinatorMode = core.CoordinatorShadow })
		if d := threeStops(t, s, giveUpAnswer()); d.Status != "failed" {
			t.Fatal(d.Status)
		}
	})
	t.Run("auto without an authorization", func(t *testing.T) {
		s := coordFixture(t, func(set *core.Settings) { set.CoordinatorMode = core.CoordinatorAuto })
		if d := threeStops(t, s, giveUpAnswer()); d.Status != "failed" {
			t.Fatal(d.Status)
		}
	})
	// Right before it acts the controller checks again: on a stop where the conditions do not hold,
	// whatever the answer said, nothing happens.
	t.Run("conditions checked in code", func(t *testing.T) {
		s := coordFixture(t)
		coordinator := Actor{Kind: ActorCoordinator, Name: CoordinatorName, AuthorizedBy: "Ana", Via: core.ViaAuthorization}
		if _, err := s.e.GiveUp(context.Background(), s.d.ID, "Sem ambiente.", coordinator); err == nil || !strings.Contains(err.Error(), "desistir ainda não é possível") {
			t.Fatal(err)
		}
		if d := load(t, s.e, s.d.ID); d.Status != "failed" {
			t.Fatal(d.Status)
		}
	})
	// With a criterion the platform cannot verify waiting for a decision it never gives up.
	t.Run("unverifiable pending", func(t *testing.T) {
		s, _ := autoFixture(t, authorize)
		d := threeStops(t, s, nil)
		core.DeclareUnverifiable(&d, core.Development, "r1", "a1", []core.Unverifiable{printerCriterion()})
		d.Status = core.UnverifiablePending
		s.e.Store.Put("demand", d.ID, d)
		coordinator := Actor{Kind: ActorCoordinator, Name: CoordinatorName, AuthorizedBy: "Ana", Via: core.ViaAuthorization}
		if _, err := s.e.GiveUp(context.Background(), d.ID, "Sem ambiente.", coordinator); err == nil || !strings.Contains(err.Error(), "critério não verificável") {
			t.Fatal(err)
		}
		if got := load(t, s.e, d.ID); got.Status != core.UnverifiablePending {
			t.Fatal(got.Status)
		}
	})
}

// The model is told whether it may give up, and an answer that gives up when it may not is repaired
// with the reason; its evidence is said in words.
func TestModelGivingUpIsRepaired(t *testing.T) {
	s, srv := modelFixture(t)
	give := answerFor(s.d.ID, core.CoordAction{Action: core.ActGiveUp, Text: "Sem ambiente."})
	srv.Add(llmtest.Text("Pronto."), llmtest.JSON(give), limitsAnswer(s.d.ID))
	tick(s.e)
	reqs := srv.Requests()
	if len(reqs) != 3 {
		t.Fatal(len(reqs))
	}
	first := reqs[0].Messages
	if !strings.Contains(first[1].Content, "DESISTÊNCIA") || !strings.Contains(first[1].Content, "Desistir ainda não é possível") {
		t.Fatal(first[1].Content)
	}
	if !strings.Contains(first[0].Content, "Nunca escreva nome de arquivo, nome de ferramenta nem caminho de campo") || strings.Contains(first[0].Content, "(run, gate, linha)") {
		t.Fatal(first[0].Content)
	}
	repair := reqs[2].Messages[len(reqs[2].Messages)-1]
	if !strings.Contains(repair.Content, "desistir ainda não é possível") {
		t.Fatalf("%+v", repair)
	}
	if c := coordinations(t, s.e, s.d.ID)[0]; c.Status != core.CoordDone || c.Answer.Recommendation.Action.Action != core.ActApplyLimits {
		t.Fatalf("%+v", c)
	}
}

// askFixture is questionFixture with the coordinator in shadow mode, an account with the role, and a
// recommendation of asking a person; the demand stopped and its analysis done.
func askFixture(t *testing.T, settings ...func(*core.Settings)) (questionSetup, *coordRunner) {
	t.Helper()
	q := questionFixture(t)
	set := core.DefaultSettings
	set.CoordinatorMode = core.CoordinatorShadow
	for _, m := range settings {
		m(&set)
	}
	q.e.Store.Put(core.SettingsKind, core.SettingsID, set)
	q.e.Store.Put("agent", q.agent.ID, q.agent)
	coord := q.agent
	coord.ID, coord.Name, coord.Roles = "conta-coordenacao", "Conta C", []core.Stage{core.Coordination}
	q.e.Store.Put("agent", coord.ID, coord)
	r := &coordRunner{fakeRunner: q.runner, answer: recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActAskPerson, Text: "A suíte de vendas pode rodar separada da de estoque?"})}
	q.e.Runner = r
	stop(t, q.e, q.d, timeLimit)
	tick(q.e)
	q.e.noticeWG.Wait()
	return q, r
}

// Asking a person records the question on the question of the stop, starts its ladder again from the
// first rung, writes it in the events and goes first in the push; the demand stays at its stop.
func TestAskPersonRestartsTheLadder(t *testing.T) {
	q, _ := askFixture(t)
	q.at(6) // Bruno was reached
	if got := reached(q.question(t)); got != "Ana,Bruno" {
		t.Fatal(got)
	}
	before := len(q.push.sent())
	c := coordinations(t, q.e, q.d.ID)[0]
	if _, err := q.e.ApplyRecommendation(context.Background(), q.d.ID, c.ID, ana()); err != nil {
		t.Fatal(err)
	}
	q.e.noticeWG.Wait()
	d := load(t, q.e, q.d.ID)
	if d.Status != "failed" {
		t.Fatal(d.Status)
	}
	qd := q.question(t)
	if qd.Status != core.QuestionOpen || qd.Ask == nil || qd.Ask.Text != "A suíte de vendas pode rodar separada da de estoque?" || reached(qd) != "Ana" {
		t.Fatalf("%s %+v", reached(qd), qd)
	}
	ev := lastEvent(t, q.e, d.ID, "person_asked")
	if !strings.Contains(ev.Message, "A suíte de vendas pode rodar separada") || !strings.Contains(ev.Message, "Ana") {
		t.Fatal(ev.Message)
	}
	pushes := q.push.sent()[before:]
	if len(pushes) != 1 || pushes[0].UserID != "ana" || !strings.HasPrefix(pushes[0].Body, "Pergunta do coordenador: A suíte de vendas") {
		t.Fatalf("%+v", pushes)
	}
	// The ladder climbs again from now.
	q.at(6 + 5)
	if got := reached(q.question(t)); got != "Ana,Bruno" {
		t.Fatal(got)
	}
	// The view shows the question first, with the field of the answer for Ana.
	v := q.e.QuestionView(q.question(t), Viewer{UserID: "ana", Permissions: []string{core.PermDemandsOperate, core.PermDemandsDecide}}, *q.now)
	if v.Ask == nil || v.Ask.Text != qd.Ask.Text || !v.CanReply {
		t.Fatalf("%+v", v)
	}
	if v := q.e.QuestionView(q.question(t), Viewer{UserID: "davi", Permissions: []string{core.PermDemandsOperate}}, *q.now); v.CanReply {
		t.Fatal("davi may reply")
	}
}

// The answer does not move the demand: it is recorded, and the analysis of the stop opens again with
// the question and the answer in its input; the buttons of the stop still work.
func TestAnswerReopensTheAnalysis(t *testing.T) {
	q, r := askFixture(t)
	c := coordinations(t, q.e, q.d.ID)[0]
	if _, err := q.e.ApplyRecommendation(context.Background(), q.d.ID, c.ID, ana()); err != nil {
		t.Fatal(err)
	}
	qd := q.question(t)
	davi := Actor{Kind: ActorHuman, Name: "Davi", UserID: "davi", Permissions: []string{core.PermDemandsOperate}}
	if _, err := q.e.AnswerPerson(qd.ID, "Pode.", davi); !errors.Is(err, ErrNotInLadder) {
		t.Fatal(err)
	}
	anaUser := Actor{Kind: ActorHuman, Name: "Ana", UserID: "ana", Via: core.ViaScreen, Permissions: []string{core.PermDemandsOperate, core.PermDemandsDecide}}
	if _, err := q.e.AnswerPerson(qd.ID, " ", anaUser); err == nil {
		t.Fatal("empty answer")
	}
	got, err := q.e.AnswerPerson(qd.ID, "Pode: a de estoque não depende da de vendas.", anaUser)
	if err != nil {
		t.Fatal(err)
	}
	if got.Ask.Reply != "Pode: a de estoque não depende da de vendas." || got.Ask.RepliedBy != "Ana" || got.Status != core.QuestionOpen {
		t.Fatalf("%+v", got.Ask)
	}
	if _, err := q.e.AnswerPerson(qd.ID, "De novo.", anaUser); !errors.Is(err, ErrAlreadyReplied) {
		t.Fatal(err)
	}
	if d := load(t, q.e, q.d.ID); d.Status != "failed" {
		t.Fatal(d.Status)
	}
	if ev := lastEvent(t, q.e, q.d.ID, "person_answered"); !strings.Contains(ev.Message, "a de estoque não depende") || ev.Actor != "Ana" {
		t.Fatalf("%+v", ev)
	}
	list := coordinations(t, q.e, q.d.ID)
	// The newest first: the analysis the answer asked for, of the same stop.
	if len(list) != 2 || list[0].Status != core.CoordQueued || list[0].StopEventID != list[1].StopEventID || list[0].AskedBy != "Ana" {
		t.Fatalf("%+v", list)
	}
	r.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActApplyLimits})
	tick(q.e)
	prompt := r.requests[len(r.requests)-1].Prompt
	if !strings.Contains(prompt, "PERGUNTA A UMA PESSOA") || !strings.Contains(prompt, "A suíte de vendas pode rodar separada") || !strings.Contains(prompt, "Resposta de Ana: Pode: a de estoque não depende da de vendas.") {
		t.Fatal(prompt)
	}
	// The decision of the stop is still a button away.
	if _, err := q.e.Execute(context.Background(), Action{Kind: core.ActResume, Demand: q.d.ID}, ana()); err != nil {
		t.Fatal(err)
	}
	if d := load(t, q.e, q.d.ID); d.Status != "queued" {
		t.Fatal(d.Status)
	}
}

// The answer respects the ceilings of the coordinator: at the ceiling of the demand nothing opens, and
// an event says why.
func TestAnswerRespectsTheCeilings(t *testing.T) {
	q, _ := askFixture(t, func(set *core.Settings) { set.CoordinatorPerDemand = 1 })
	c := coordinations(t, q.e, q.d.ID)[0]
	if _, err := q.e.ApplyRecommendation(context.Background(), q.d.ID, c.ID, ana()); err != nil {
		t.Fatal(err)
	}
	anaUser := Actor{Kind: ActorHuman, Name: "Ana", UserID: "ana", Permissions: []string{core.PermDemandsOperate, core.PermDemandsDecide}}
	if _, err := q.e.AnswerPerson(q.question(t).ID, "Pode.", anaUser); err != nil {
		t.Fatal(err)
	}
	if list := coordinations(t, q.e, q.d.ID); len(list) != 1 {
		t.Fatalf("%+v", list)
	}
	if ev := lastEvent(t, q.e, q.d.ID, "coordination_skipped"); !strings.Contains(ev.Message, "teto de análises do coordenador por demanda") {
		t.Fatal(ev.Message)
	}
}

// In a product without a responsible person the question goes to who manages the coordinator, asked
// to define one.
func TestAskWithoutAnOwnerGoesToTheManagers(t *testing.T) {
	s := coordFixture(t)
	person(t, s.e, "eva", "Eva", core.AdminRole, true)
	now := time.Date(2026, 12, 14, 14, 0, 0, 0, time.UTC)
	oldClock := questionClock
	questionClock = func() time.Time { return now }
	t.Cleanup(func() { questionClock = oldClock })
	push := &fakePusher{}
	s.e.Push = push
	s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActAskPerson, Text: "Qual base de homologação o time usa?"})
	tick(s.e)
	if list, _ := s.e.Store.Questions(s.d.ID); len(list) != 0 {
		t.Fatalf("a question without an owner: %+v", list)
	}
	c := coordinations(t, s.e, s.d.ID)[0]
	if _, err := s.e.ApplyRecommendation(context.Background(), s.d.ID, c.ID, ana()); err != nil {
		t.Fatal(err)
	}
	s.e.noticeWG.Wait()
	list, _ := s.e.Store.Questions(s.d.ID)
	if len(list) != 1 || !list[0].NoOwner || list[0].Ask == nil || reached(list[0]) != "Eva" || list[0].Ladder[0].Role != core.RungAdmins {
		t.Fatalf("%+v", list)
	}
	if ev := lastEvent(t, s.e, s.d.ID, "person_asked"); !strings.Contains(ev.Message, "Eva") || !strings.Contains(ev.Message, "Defina o responsável no cadastro do produto") {
		t.Fatal(ev.Message)
	}
	if got := push.sent(); len(got) != 1 || got[0].UserID != "eva" || !strings.Contains(got[0].Body, "não tem responsável") {
		t.Fatalf("%+v", got)
	}
}

// A give-up and a reopening are written to the card while the write back of the product is on: the
// tag and a comment with the report, then a comment that keeps the tag; the work item of the number
// of the demand when there is no link. Off, nothing is queued.
func TestGiveUpIsWrittenToTheCard(t *testing.T) {
	e, p, _, cards := writeFixture(t, true)
	d := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Title: "Cupom", Ref: "101", Status: "failed", Stage: core.Testing, Error: timeLimit}
	e.Store.Put("demand", d.ID, d)
	human := Actor{Kind: ActorHuman, Name: "Ana", Via: core.ViaScreen}
	got, err := e.GiveUp(context.Background(), d.ID, "Sem impressora na homologação.", human)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.CardNotes) != 1 || got.CardNotes[0].Card != 101 || got.CardNotes[0].Found != "ref" || got.CardNotes[0].Tag.Name != core.GivenUpTag || got.CardNotes[0].Kind != core.CardNoteGivenUp {
		t.Fatalf("%+v", got.CardNotes)
	}
	e.writeBack(context.Background())
	comment := strings.Join(cards.comments[101], "\n")
	for _, want := range []string{core.GivenUpMark, "Motivo: Sem impressora na homologação.", "Praxis 2 · encerramento sem conclusão " + d.ID} {
		if !strings.Contains(comment, want) {
			t.Fatal("comment without", want, comment)
		}
	}
	if !core.Contains(cards.tags[101], core.GivenUpTag) {
		t.Fatal(cards.tags)
	}
	if saved := load(t, e, d.ID); saved.CardNotes[0].Pending() || saved.CardNotes[0].Project != "Loja" {
		t.Fatalf("%+v", saved.CardNotes)
	}
	if _, err := e.Reopen(d.ID, "Use o simulador da impressora.", "Bia"); err != nil {
		t.Fatal(err)
	}
	e.writeBack(context.Background())
	if n := len(cards.comments[101]); n != 2 || !strings.Contains(cards.comments[101][1], "Bia") || !strings.Contains(cards.comments[101][1], core.GivenUpTag) {
		t.Fatal(cards.comments[101])
	}
	saved := load(t, e, d.ID)
	if len(saved.CardNotes) != 2 || saved.CardNotes[1].Pending() || saved.CardNotes[1].Tag.Name != "" {
		t.Fatalf("%+v", saved.CardNotes)
	}
	before := len(cards.calls)
	e.writeBack(context.Background())
	if len(cards.calls) != before {
		t.Fatal("written twice", cards.calls[before:])
	}

	off, p2, _, cards2 := writeFixture(t, false)
	d2 := core.Demand{ID: core.ID(), ProductID: p2.ID, Product: p2, Title: "Cupom", Ref: "101", Status: "failed", Stage: core.Testing}
	off.Store.Put("demand", d2.ID, d2)
	if got, err := off.GiveUp(context.Background(), d2.ID, "Sem impressora.", human); err != nil || len(got.CardNotes) != 0 {
		t.Fatal(err, got.CardNotes)
	}
	off.writeBack(context.Background())
	if len(cards2.calls) != 0 {
		t.Fatal(cards2.calls)
	}
}

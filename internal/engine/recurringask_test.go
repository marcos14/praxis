package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/llm/llmtest"
)

const causeAsk = "Qual limite de tempo a etapa de desenvolvimento deve ter neste produto?"

// recurringDemands stops n more demands of the product of s by the cause of the fixture (with the
// numbers 101, 102, ...), so that, with the demand of s, the recurring cause opens; s.d gets number 100.
func recurringDemands(t *testing.T, s coordSetup, n int) []core.Demand {
	t.Helper()
	s.d.Ref = "100"
	s.e.Store.Put("demand", s.d.ID, s.d)
	out := []core.Demand{}
	for i := 0; i < n; i++ {
		d := another(s, nil)
		d.Ref = fmt.Sprint(101 + i)
		s.e.Store.Put("demand", d.ID, d)
		stop(t, s.e, &d, "limite de tempo da etapa esgotado (5 min)")
		out = append(out, d)
	}
	if items := recurringItems(t, s.e, s.d.ProductID); len(items) != 1 || !items[0].Active() {
		t.Fatalf("%+v", items)
	}
	return out
}

// personAsks has Ana ask the question of the cause at the stop of the demand id.
func personAsks(t *testing.T, s coordSetup, id, text string) {
	t.Helper()
	if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActAskPerson, Demand: id, Text: text}, ana()); err != nil {
		t.Fatal(err)
	}
}

// reanalyse queues a new analysis of the stop of the demand id.
func reanalyse(t *testing.T, s coordSetup, id string) {
	t.Helper()
	d := load(t, s.e, id)
	stopID := s.e.currentStop(id)
	if got := s.e.openCoordination(d, s.e.stopKind(id, stopID), "", "", stopID, "Ana"); got != coordOpened {
		t.Fatal(got)
	}
}

// One question per recurring cause: while the question asked at one demand of the item is open, an
// agent that recommends asking it at another demand has the recommendation taken out (the analysis
// says the demand waits for the same answer), a person still asks whatever they want, and the
// question says how many demands wait for it. The answer is kept on the item, goes into the input of
// the analyses of its demands and opens them again, five at most, the most recent stops first; then
// asking is allowed again, as it is seven days after the question.
func TestOneQuestionPerRecurringCause(t *testing.T) {
	s := coordFixture(t)
	s.run.answer = bySituation(core.CoordAction{Action: core.ActAskPerson, Text: causeAsk}, "high")
	others := recurringDemands(t, s, 6)
	settle(t, s.e)
	// No question yet: every analysis may recommend it.
	for _, d := range append([]core.Demand{*s.d}, others...) {
		if c := coordinations(t, s.e, d.ID)[0]; c.Refused != "" || c.Answer.Recommendation.Action.Action != core.ActAskPerson {
			t.Fatalf("%+v", c)
		}
	}
	// Ana takes the recommendation at #100: the item keeps the question.
	c := coordinations(t, s.e, s.d.ID)[0]
	if _, err := s.e.ApplyRecommendation(context.Background(), s.d.ID, c.ID, ana()); err != nil {
		t.Fatal(err)
	}
	it := recurringItems(t, s.e, s.d.ProductID)[0]
	if it.Question == nil || it.Question.DemandID != s.d.ID || it.Question.Ref != "100" || it.Question.Text != causeAsk || it.Question.Reply != "" || it.Question.By == "" {
		t.Fatalf("%+v", it.Question)
	}
	// A new analysis of #101: the brief says it waits for the answer; the ask is taken out.
	reanalyse(t, s, others[0].ID)
	settle(t, s.e)
	prompt := lastPrompt(s)
	if !strings.Contains(prompt, "Pergunta aberta a uma pessoa sobre esta causa, na demanda #100") || !strings.Contains(prompt, "Esta demanda espera a mesma resposta") || !strings.Contains(prompt, "recomende none") {
		t.Fatal(prompt)
	}
	c = coordinations(t, s.e, others[0].ID)[0]
	if c.Status != core.CoordDone || !strings.Contains(c.Refused, "já há uma pergunta aberta a uma pessoa sobre esta causa recorrente, na demanda #100, desde ") ||
		!strings.Contains(c.Refused, ": esta demanda espera a mesma resposta") || c.RefusedAction != core.ActAskPerson || c.Text != "" || c.Answer == nil || c.Answer.Diagnosis == "" {
		t.Fatalf("%+v", c)
	}
	if !strings.Contains(allEvents(t, s.e), "Sem recomendação: já há uma pergunta aberta a uma pessoa sobre esta causa recorrente") {
		t.Fatal(allEvents(t, s.e))
	}
	if _, err := s.e.AcceptRecommendation(context.Background(), others[0].ID, c.ID, ana()); err == nil {
		t.Fatal("a refused recommendation was accepted")
	}
	// The coordinator itself may not ask it either; a person may.
	coordActor := Actor{Kind: ActorCoordinator, Name: "Coordenador"}
	if _, err := s.e.AskPerson(others[0].ID, causeAsk, coordActor); err == nil || !strings.Contains(err.Error(), "Já há uma pergunta aberta") {
		t.Fatal(err)
	}
	personAsks(t, s, others[1].ID, "O teste de integração pode ficar de fora desta demanda?")
	if it = recurringItems(t, s.e, s.d.ProductID)[0]; it.Question.DemandID != s.d.ID {
		t.Fatalf("a person's question took the place of the item's: %+v", it.Question)
	}
	// The question says how many demands wait for it.
	qd, ok := s.e.openQuestion(s.d.ID)
	if !ok {
		t.Fatal("no question")
	}
	viewer := Viewer{UserID: "ana", Permissions: []string{core.PermDemandsOperate, core.PermDemandsDecide, core.PermCoordinator}}
	if v := s.e.QuestionView(qd, viewer, time.Now()); v.Ask == nil || v.Ask.Waiting != "Mais 6 demandas da mesma causa recorrente esperam esta resposta." {
		t.Fatalf("%+v", v.Ask)
	}
	if turn, ok := s.e.TurnOf(qd, viewer, time.Now()); ok && turn.AskWaiting != "Mais 6 demandas da mesma causa recorrente esperam esta resposta." {
		t.Fatalf("%+v", turn)
	}
	// Seven days later the question is no longer open: asking is allowed again.
	defer func(c func() time.Time) { questionClock = c }(questionClock)
	questionClock = func() time.Time { return time.Now().Add(core.RecurringAskOpen + time.Hour) }
	if why := s.e.recurringAskBlocked(load(t, s.e, others[0].ID), s.e.currentStop(others[0].ID)); why != "" {
		t.Fatal(why)
	}
	questionClock = time.Now
	if why := s.e.recurringAskBlocked(load(t, s.e, others[0].ID), s.e.currentStop(others[0].ID)); why == "" {
		t.Fatal("not blocked")
	}
	// The answer: on the item, five other demands analysed again (the most recent stops), one left.
	before := s.run.calls()
	answer := "120 minutos, como no cadastro; não pergunte de novo."
	anaUser := Actor{Kind: ActorHuman, Name: "Ana", UserID: "ana", Via: core.ViaScreen, Permissions: []string{core.PermDemandsOperate, core.PermDemandsDecide, core.PermCoordinator}}
	if _, err := s.e.AnswerPerson(qd.ID, answer, anaUser); err != nil {
		t.Fatal(err)
	}
	it = recurringItems(t, s.e, s.d.ProductID)[0]
	if it.Question.Reply != answer || it.Question.RepliedBy != "Ana" || len(it.Answers) != 1 || len(it.Question.Reopened) != 5 || len(it.Question.Left) != 1 {
		t.Fatalf("%+v", it.Question)
	}
	for _, id := range it.Question.Reopened {
		if id == it.Question.Left[0] || id == s.d.ID {
			t.Fatal(it.Question)
		}
	}
	if got := eventsOf(t, s.e, "", "recurring_cause"); !strings.Contains(got[len(got)-1].Message, "A análise de 5 outras demandas foi reaberta com ela.") || !strings.Contains(got[len(got)-1].Message, "1 demanda ficou com a análise que tinha") {
		t.Fatalf("%+v", got)
	}
	if why := s.e.recurringAskBlocked(load(t, s.e, others[0].ID), s.e.currentStop(others[0].ID)); why != "" {
		t.Fatal(why)
	}
	s.run.answer = bySituation(core.CoordAction{Action: core.ActNone}, "high")
	settle(t, s.e)
	// The demand that asked and the five reopened: six analyses, each with the answer.
	if got := s.run.calls() - before; got != 6 {
		t.Fatal(got)
	}
	withAnswer := 0
	for _, r := range s.run.requests[before:] {
		if strings.Contains(r.Prompt, "Resposta de uma pessoa sobre esta causa (pergunta feita na demanda #100)") && strings.Contains(r.Prompt, answer) {
			withAnswer++
		}
	}
	if withAnswer != 6 {
		t.Fatal(withAnswer)
	}
	// A later analysis of the one left reads the answer too.
	reanalyse(t, s, it.Question.Left[0])
	settle(t, s.e)
	if !strings.Contains(lastPrompt(s), answer) || strings.Contains(lastPrompt(s), "Pergunta aberta a uma pessoa") {
		t.Fatal(lastPrompt(s))
	}
}

// The model that recommends asking the open question of the cause again gets one "Outro caminho" and
// its other path is kept.
func TestModelAsksTheRecurringQuestionOnce(t *testing.T) {
	s, srv := modelFixture(t)
	srv.Add(llmtest.Text("Pronto."), limitsAnswer(s.d.ID))
	settle(t, s.e)
	recurringDemandsModel(t, s, srv, 1)
	// The third demand opens the item; its analysis waits in the queue while Ana asks at #100.
	d3 := another(s, nil)
	d3.Ref = "103"
	s.e.Store.Put("demand", d3.ID, d3)
	stop(t, s.e, &d3, "limite de tempo da etapa esgotado (5 min)")
	personAsks(t, s, s.d.ID, causeAsk)
	if it := recurringItems(t, s.e, s.d.ProductID); len(it) != 1 || it[0].Question == nil {
		t.Fatalf("%+v", it)
	}
	srv.Add(llmtest.Text("Pronto."), llmtest.JSON(answerFor(d3.ID, core.CoordAction{Action: core.ActAskPerson, Text: causeAsk})), limitsAnswer(d3.ID))
	settle(t, s.e)
	reqs := srv.Requests()
	last := reqs[len(reqs)-1]
	repair := last.Messages[len(last.Messages)-1]
	if !strings.Contains(repair.Content, "O controlador recusou a recomendação: já há uma pergunta aberta a uma pessoa sobre esta causa recorrente, na demanda #100") {
		t.Fatalf("%+v", repair)
	}
	if brief := strings.Join(func() []string {
		out := []string{}
		for _, m := range last.Messages {
			out = append(out, m.Content)
		}
		return out
	}(), "\n"); !strings.Contains(brief, "Pergunta aberta a uma pessoa sobre esta causa, na demanda #100") {
		t.Fatal(brief)
	}
	c := coordinations(t, s.e, d3.ID)[0]
	if c.Status != core.CoordDone || c.Refused != "" || c.Answer.Recommendation.Action.Action != core.ActApplyLimits {
		t.Fatalf("%+v", c)
	}
}

// recurringDemandsModel stops n more demands by the cause of s, each analysed by the model (one
// "Pronto." and the limits).
func recurringDemandsModel(t *testing.T, s coordSetup, srv *llmtest.Server, n int) []core.Demand {
	t.Helper()
	s.d.Ref = "100"
	s.e.Store.Put("demand", s.d.ID, s.d)
	out := []core.Demand{}
	for i := 0; i < n; i++ {
		d := another(s, nil)
		d.Ref = fmt.Sprint(101 + i)
		s.e.Store.Put("demand", d.ID, d)
		stop(t, s.e, &d, "limite de tempo da etapa esgotado (5 min)")
		srv.Add(llmtest.Text("Pronto."), limitsAnswer(d.ID))
		settle(t, s.e)
		out = append(out, d)
	}
	return out
}

// Full trust never acts on an ask the cause refused: the other demands keep their stop, without a
// question of their own, whatever the confidence.
func TestFullTrustDoesNotActOnTheRefusedAsk(t *testing.T) {
	s := fullFixture(t)
	s.run.answer = bySituation(core.CoordAction{Action: core.ActAskPerson, Text: causeAsk}, "high")
	others := recurringDemands(t, s, 2)
	personAsks(t, s, s.d.ID, causeAsk)
	settle(t, s.e)
	for _, d := range others {
		c := coordinations(t, s.e, d.ID)[0]
		if !strings.Contains(c.Refused, "já há uma pergunta aberta a uma pessoa sobre esta causa recorrente") || (c.Autonomy != nil && c.Autonomy.Status == core.AutonomyActed) {
			t.Fatalf("%+v %+v", c.Refused, c.Autonomy)
		}
		if got := eventsOf(t, s.e, d.ID, "person_asked"); len(got) != 0 {
			t.Fatalf("%+v", got)
		}
		if got := load(t, s.e, d.ID); got.Status != "failed" {
			t.Fatal(got.Status)
		}
	}
	if it := recurringItems(t, s.e, s.d.ProductID)[0]; it.Question == nil || it.Question.DemandID != s.d.ID {
		t.Fatalf("%+v", it.Question)
	}
}

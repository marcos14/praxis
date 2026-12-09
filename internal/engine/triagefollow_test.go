package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// withCriteria is the product with other criteria, as a save of the registration leaves it; the
// product passed in keeps its own (the triage is a pointer).
func withCriteria(t *testing.T, e *Engine, p core.Product, change func([]core.Criterion) []core.Criterion) core.Product {
	t.Helper()
	triage := *p.Triage
	triage.Criteria = change(append([]core.Criterion{}, p.Triage.Criteria...))
	after := p
	after.Triage = &triage
	if err := core.ValidateProduct(&after); err != nil {
		t.Fatal(err)
	}
	if err := e.Store.Put("product", after.ID, after); err != nil {
		t.Fatal(err)
	}
	return after
}

// New weights give the cards still waiting for a decision the score of now, without another
// triage, with the reason in their history; a decided card and its demand keep theirs.
func TestNewWeightsRescoreTheCardsWaitingForADecision(t *testing.T) {
	e, p, _, run := triageFixture(t)
	if _, err := e.CaptureCards(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	tick(e)
	tick(e)
	all := intakes(t, e)
	if all[101].Triage.Score != 70 || all[102].Triage.Score != 72.5 {
		t.Fatal(all[101].Triage.Score, all[102].Triage.Score)
	}
	_, d, err := e.ApproveIntake(all[102].ID, "", "Bia", func(in core.Intake) (core.Demand, error) {
		d := core.Demand{ID: "nova", ProductID: p.ID, Status: "queued", Score: in.Triage.Score}
		return d, e.Store.Put("demand", d.ID, d)
	})
	if err != nil || d.Score != 72.5 {
		t.Fatal(d.Score, err)
	}
	// Impacto 40 -> 30 and Cluster 20 -> 30: the card 101 (impact 4, reach 4, cluster medium = 3,
	// effort 2 inverse) goes from 70 to 22,5 + 22,5 + 15 + 7,5 = 67,5.
	after := withCriteria(t, e, p, func(c []core.Criterion) []core.Criterion {
		c[0].Weight, c[2].Weight = 30, 30
		return c
	})
	if n, err := e.RescoreIntakes(p, after, "Ana"); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	got := intakes(t, e)
	if in := got[101]; in.Status != core.IntakeTriaged || in.Stale || in.Triage.Score != 67.5 || in.Triage.Grades[0].Weight != 30 || in.Triage.Grades[0].Reason != "Usado todo dia pelo financeiro." {
		t.Fatalf("%s %v %+v", in.Status, in.Stale, in.Triage)
	}
	history := events(t, e, got[101].ID)
	for _, want := range []string{"intake_regraded: Critérios da triagem alterados por Ana", "Impacto: peso de 40% para 30%", "Cluster de cliente: peso de 20% para 30%", "score de 70,0 para 67,5"} {
		if !strings.Contains(history, want) {
			t.Fatal(want, "\n", history)
		}
	}
	// Decided: the card and its demand keep the score they were decided with.
	if got[102].Triage.Score != 72.5 || load(t, e, "nova").Score != 72.5 {
		t.Fatal(got[102].Triage.Score, load(t, e, "nova").Score)
	}
	if len(run.requests) != 2 {
		t.Fatal("o agente rodou de novo", len(run.requests))
	}
	// Saving the same criteria again changes nothing; a new name changes no score.
	same := withCriteria(t, e, after, func(c []core.Criterion) []core.Criterion { c[1].Name = "Alcance na base"; return c })
	if n, err := e.RescoreIntakes(after, same, "Ana"); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	// A new scale of a field: the card 101 holds Alcance 80, above the fourth band that now ends at
	// 70, so its grade goes from 4 to 5 (30 points): 22,5 + 30 + 15 + 7,5 = 75.
	bands := withCriteria(t, e, same, func(c []core.Criterion) []core.Criterion { c[1].Bands = []int{20, 40, 60, 70}; return c })
	if n, err := e.RescoreIntakes(same, bands, "Ana"); err != nil || n != 1 || intakes(t, e)[101].Triage.Score != 75 {
		t.Fatal(n, err, intakes(t, e)[101].Triage.Score)
	}
	if h := events(t, e, got[101].ID); !strings.Contains(h, "Alcance na base: régua alterada): score de 67,5 para 75,0") {
		t.Fatal(h)
	}
}

// A criterion of the agent created after the triage has no grade in it: nothing invents one, the
// card goes back to the queue with the opinion it had, and the queue respects the daily limit.
func TestNewAgentCriterionSendsTheCardBackToTheQueue(t *testing.T) {
	e, p, _, run := triageFixture(t)
	p.Triage.DailyLimit = 2
	e.Store.Put("product", p.ID, p)
	if _, err := e.CaptureCards(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	tick(e)
	tick(e)
	after := withCriteria(t, e, p, func(c []core.Criterion) []core.Criterion {
		c[0].Weight = 30
		return append(c, core.Criterion{Key: "risk", Name: "Risco", Weight: 10, Source: core.CriterionAgent, Guide: "Risco de regressão."})
	})
	if n, err := e.RescoreIntakes(p, after, "Ana"); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	in := intakes(t, e)[101]
	if in.Status != core.IntakeNew || !in.Stale || strings.Join(in.Ungraded, ",") != "Risco" || in.Triage == nil || in.Triage.Score != 70 {
		t.Fatalf("%s %v %v %+v", in.Status, in.Stale, in.Ungraded, in.Triage)
	}
	if h := events(t, e, in.ID); !strings.Contains(h, "intake_requeued") || !strings.Contains(h, "não tem nota para Risco") || !strings.Contains(h, "limite diário") {
		t.Fatal(h)
	}
	// The two triages of today were spent: the cards wait.
	tick(e)
	if len(run.requests) != 2 || intakes(t, e)[101].Status != core.IntakeNew {
		t.Fatal(len(run.requests), intakes(t, e)[101].Status)
	}
	// Another day (the count of the limit is reset by hand): the new triage grades every criterion.
	e.mu.Lock()
	e.triageStarts = map[string][]time.Time{}
	e.mu.Unlock()
	run.report = triageAnswer()
	run.report.Triage.Grades = append(run.report.Triage.Grades, core.AgentGrade{Criterion: "risk", Grade: 5, Reason: "Mexe no fechamento."})
	tick(e)
	tick(e)
	all := intakes(t, e)
	// 101: impact 4 (22,5) + reach 4 (22,5) + cluster 3 (10) + effort 2 inverse (7,5) + risk 5 (10) = 72,5;
	// 102: 22,5 + reach default 3 (15) + cluster default 5 (20) + 7,5 + 10 = 75.
	for id, want := range map[int]float64{101: 72.5, 102: 75} {
		if in := all[id]; in.Status != core.IntakeTriaged || in.Stale || len(in.Ungraded) != 0 || in.Triage.Score != want {
			t.Fatalf("%d %s %v %v %+v", id, in.Status, in.Stale, in.Ungraded, in.Triage)
		}
	}
	if len(run.requests) != 4 {
		t.Fatal(len(run.requests))
	}
}

// A criterion created while the agent triages: the triage that ends has no grade for it and the
// card goes back to the queue instead of waiting for a decision with a score of other criteria.
func TestCriterionCreatedDuringTheTriage(t *testing.T) {
	e, p, _, run := triageFixture(t)
	if _, err := e.CaptureCards(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	in := intakes(t, e)[101]
	in.Status = core.IntakeRunning
	e.Store.Put("intake", in.ID, in)
	withCriteria(t, e, p, func(c []core.Criterion) []core.Criterion {
		c[0].Weight = 30
		return append(c, core.Criterion{Key: "risk", Name: "Risco", Weight: 10, Source: core.CriterionAgent})
	})
	grades, score, err := core.ScoreTriage(p.Triage.Criteria, run.report.Triage, in.Card.Fields)
	if err != nil {
		t.Fatal(err)
	}
	e.finishTriage(context.Background(), in.ID, core.Agent{}, &core.TriageResult{Grades: grades, Score: score, Summary: "s"}, nil)
	if got := intakes(t, e)[101]; got.Status != core.IntakeNew || strings.Join(got.Ungraded, ",") != "Risco" || got.Notice != nil {
		t.Fatalf("%s %v %+v", got.Status, got.Ungraded, got.Notice)
	}
}

// With the write back on, a new score rewrites the order of the backlog only where the card still
// holds the value the Praxis wrote: a card a person moved keeps the order of the person.
func TestNewScoreRewritesTheOrderOnlyWhereAllowed(t *testing.T) {
	e, p, board, cards := writeFixture(t, true)
	all := triaged(t, e, p)
	e.writeBack(context.Background())
	if board.cards[0].Fields[orderField] != "130000" || board.cards[1].Fields[orderField] != "127500" {
		t.Fatal(board.cards[0].Fields, board.cards[1].Fields)
	}
	// A person drags the card 102 between two captures.
	board.cards[1].Fields[orderField] = "7"
	after := withCriteria(t, e, p, func(c []core.Criterion) []core.Criterion {
		c[0].Weight, c[2].Weight = 30, 30
		return c
	})
	if n, err := e.RescoreIntakes(p, after, "Ana"); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	// 101: 67,5; 102: impact 4 (22,5) + reach default 3 (15) + cluster default high (30) + effort (7,5) = 75.
	if got := intakes(t, e); got[101].Triage.Score != 67.5 || got[102].Triage.Score != 75 {
		t.Fatal(got[101].Triage.Score, got[102].Triage.Score)
	}
	calls := len(cards.calls)
	e.writeBack(context.Background())
	if board.cards[0].Fields[orderField] != "132500" || board.cards[1].Fields[orderField] != "7" {
		t.Fatal(board.cards[0].Fields, board.cards[1].Fields, cards.calls[calls:])
	}
	got := intakes(t, e)
	if o := got[102].Write.Order; !o.Moved || *o.Found != 7 || *o.Written != 127500 {
		t.Fatalf("%+v", o)
	}
	if !strings.Contains(events(t, e, all[101].ID), "pelo score 67,5") {
		t.Fatal(events(t, e, all[101].ID))
	}
}

// The daily limit is counted from the triages the store recorded: a controller started again over
// the same data keeps the count of the last 24 hours.
func TestDailyLimitSurvivesARestart(t *testing.T) {
	e, p, board, run := triageFixture(t)
	p.Triage.DailyLimit = 1
	e.Store.Put("product", p.ID, p)
	if _, err := e.CaptureCards(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	tick(e)
	if all := intakes(t, e); all[101].Status != core.IntakeTriaged || all[102].Status != core.IntakeNew {
		t.Fatal(all[101].Status, all[102].Status)
	}
	restart := func() *Engine {
		t.Helper()
		again := New(e.Store, e.Vault, e.Git, e.Runner, e.Publisher, e.Root)
		again.Cards, again.captured = board, time.Now()
		return again
	}
	second := restart()
	tick(second)
	tick(second)
	if in := intakes(t, e)[102]; in.Status != core.IntakeNew || len(run.requests) != 1 {
		t.Fatal(in.Status, len(run.requests))
	}
	// A triage older than 24 hours no longer counts.
	runs, err := e.Store.Runs(intakes(t, e)[101].ID)
	if err != nil || len(runs) != 1 {
		t.Fatal(runs, err)
	}
	runs[0].StartedAt = time.Now().Add(-25 * time.Hour).UTC().Format(time.RFC3339Nano)
	e.Store.Put("run", runs[0].ID, runs[0])
	third := restart()
	tick(third)
	if in := intakes(t, e)[102]; in.Status != core.IntakeTriaged || len(run.requests) != 2 {
		t.Fatal(in.Status, len(run.requests))
	}
}

// approveInto approves a card in triage into a demand of the product that carries the card, as the
// API does.
func approveInto(t *testing.T, e *Engine, p core.Product, in core.Intake, id, by string) {
	t.Helper()
	_, _, err := e.ApproveIntake(in.ID, "", by, func(in core.Intake) (core.Demand, error) {
		d := core.Demand{ID: id, ProductID: p.ID, Product: p, Title: in.Card.Title, Status: "queued", Stage: core.Analysis, Ref: "x", CreatedAt: core.Now(), External: &core.ExternalCard{Provider: "azure", Base: p.ForgeURL, ID: in.Card.ID}}
		return d, e.Store.Put("demand", d.ID, d)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A card approved in the triage whose demand is cancelled goes back to the decision of a human with
// the opinion it had, and may be approved again; what was written in the card stays, and the
// refinement still pending is not written any more.
func TestCancelledDemandSendsTheCardBackToTheTriage(t *testing.T) {
	e, p, _, cards := writeFixture(t, true)
	all := triaged(t, e, p)
	approveInto(t, e, p, all[101], "nova", "Bia")
	e.writeBack(context.Background())
	if len(cards.comments[101]) != 1 {
		t.Fatal(cards.comments)
	}
	d := load(t, e, "nova")
	d.CardRefinement = &core.CardRefinement{Card: 101, Description: core.CardSection{WrittenAt: core.Now()}, Tag: core.CardTag{Name: core.TagRefined, WrittenAt: core.Now()}}
	e.Store.Put("demand", d.ID, d)
	if err := e.Control("nova", "cancel", "Ana"); err != nil {
		t.Fatal(err)
	}
	in := intakes(t, e)[101]
	if in.Status != core.IntakeTriaged || in.Decision != nil || in.DemandID != "" || in.Triage.Score != 70 || in.Returned == nil || in.Returned.DemandID != "nova" || in.Returned.CancelledBy != "Ana" || in.Returned.Approval == nil || in.Returned.Approval.By != "Bia" {
		t.Fatalf("%s %+v %+v", in.Status, in.Decision, in.Returned)
	}
	history := events(t, e, in.ID)
	for _, want := range []string{"intake_returned: A demanda nova, criada pela aprovação deste card, foi cancelada por Ana", "score 70,0", "sem nova triagem", "comentário da aprovação já escrito", "Refinado_Praxis já escritos"} {
		if !strings.Contains(history, want) {
			t.Fatal(want, "\n", history)
		}
	}
	if h := events(t, e, "nova"); !strings.Contains(h, "triage_returned: O card 101 voltou para a triagem") || !strings.Contains(h, "card_refine_failed") {
		t.Fatal(h)
	}
	// The refinement of the cancelled demand is not written; nothing else is either.
	calls := len(cards.calls)
	e.writeBack(context.Background())
	if strings.Contains(strings.Join(cards.calls[calls:], ","), "refine") {
		t.Fatal(cards.calls[calls:])
	}
	if _, err := e.RetryCardRefinement("nova", "Ana"); err == nil {
		t.Fatal("refinamento de demanda cancelada")
	}
	// Decided again: approved into another demand (or rejected, as any card).
	approveInto(t, e, p, intakes(t, e)[101], "outra", "Bia")
	if in = intakes(t, e)[101]; in.Status != core.IntakeApproved || in.DemandID != "outra" || in.Returned != nil {
		t.Fatal(in.Status, in.DemandID, in.Returned)
	}
}

// The linked demand of another product carries the card of its origin: while it goes on, the card
// stays approved; cancelled too, the card goes back. A comment of the approval not written yet is
// dropped.
func TestCardCarriedByALinkedDemand(t *testing.T) {
	e, p, _, cards := writeFixture(t, true)
	all := triaged(t, e, p)
	approveInto(t, e, p, all[102], "origem", "Bia")
	linked := core.Demand{ID: "ligada", ProductID: "outro", Product: core.Product{Name: "Backend"}, Title: "Contrato", Status: "queued", Stage: core.Analysis, LinkedFrom: &core.LinkOrigin{DemandID: "origem"}, External: &core.ExternalCard{Provider: "azure", Base: p.ForgeURL, ID: 102}}
	e.Store.Put("demand", linked.ID, linked)
	if err := e.Control("origem", "cancel", "Ana"); err != nil {
		t.Fatal(err)
	}
	in := intakes(t, e)[102]
	if in.Status != core.IntakeApproved || in.DemandID != "origem" || !strings.Contains(events(t, e, in.ID), "intake_kept") || !strings.Contains(events(t, e, in.ID), "Backend") {
		t.Fatal(in.Status, events(t, e, in.ID))
	}
	if err := e.Control("ligada", "cancel", "Ana"); err != nil {
		t.Fatal(err)
	}
	in = intakes(t, e)[102]
	if in.Status != core.IntakeTriaged || in.Returned == nil || in.Returned.DemandID != "origem" || in.Write.DecisionPending() {
		t.Fatalf("%s %+v %+v", in.Status, in.Returned, in.Write)
	}
	if h := events(t, e, in.ID); !strings.Contains(h, "já estava cancelada") || !strings.Contains(h, "ligada") || !strings.Contains(h, "foi descartado") {
		t.Fatal(h)
	}
	e.writeBack(context.Background())
	if len(cards.comments[102]) != 0 {
		t.Fatal(cards.comments[102])
	}
}

// noticeRound looks at the notices of the triage now and waits for the ones it sent.
func noticeRound(e *Engine) {
	e.mu.Lock()
	e.noticeLooked = time.Time{}
	e.triageNoticeTick()
	e.mu.Unlock()
	e.noticeWG.Wait()
}

// The ends of the triage go to the webhook of the product grouped: one message when the round of
// triages of the product ends, with the number, title and score of each card, never the opinion;
// a failed triage too, without its error. The filter of states of the product holds.
func TestTriageNoticesAreGroupedByRound(t *testing.T) {
	e, p, _, run := triageFixture(t)
	c := newChat(t)
	e.NotifyClient, e.PublicURL = c.client(), "https://orq.example/"
	setHook(t, e, p.ID, testHook)
	if _, err := e.CaptureCards(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	tick(e)
	// One card triaged, the other still in the queue: the round goes on.
	noticeRound(e)
	if got := c.messages(); len(got) != 0 {
		t.Fatal(got)
	}
	tick(e)
	noticeRound(e)
	got := c.messages()
	if len(got) != 1 {
		t.Fatal(len(got), got)
	}
	text := got[0].text
	for _, want := range []string{"*Triagem: card aguardando decisão*: 2 cards triados aguardam decisão\nProduto: Test", "\n• Card 102 · Filtro por vendedor · score 72,5\n• Card 101 · Exportar vendas · score 70,0", "\n<https://orq.example/#/triage|Abrir a triagem>"} {
		if !strings.Contains(text, want) {
			t.Fatalf("%q missing in\n%s", want, text)
		}
	}
	for _, never := range []string{"relatório de vendas", "Exportar as vendas em CSV", "pat-do-produto"} {
		if strings.Contains(text, never) {
			t.Fatal(never, text)
		}
	}
	all := intakes(t, e)
	for _, id := range []int{101, 102} {
		if all[id].Notice != nil || !strings.Contains(events(t, e, all[id].ID), "notice_sent: Aviso de “Triagem: card aguardando decisão” enviado pelo webhook.") {
			t.Fatal(id, all[id].Notice, events(t, e, all[id].ID))
		}
	}
	noticeRound(e)
	if len(c.messages()) != 1 {
		t.Fatal("aviso repetido")
	}
	// A failed triage: its own notice, without the error.
	run.report = core.Report{Verdict: "blocked", Summary: "O card não diz o que quer."}
	if _, err := e.Retriage(all[101].ID, "Ana"); err != nil {
		t.Fatal(err)
	}
	tick(e)
	noticeRound(e)
	if got = c.messages(); len(got) != 2 || !strings.Contains(got[1].text, "*Triagem de card falhou*: 1 card\nProduto: Test\n• Card 101 · Exportar vendas\n") || strings.Contains(got[1].text, "não diz o que quer") {
		t.Fatal(got)
	}
	// A long round notices along the way, an hour after the oldest notice.
	in := intakes(t, e)[102]
	in.Notice = &core.IntakeNotice{Kind: core.NoticeTriageReady, At: time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339Nano)}
	e.Store.Put("intake", in.ID, in)
	queued := intakes(t, e)[101]
	queued.Status = core.IntakeNew
	e.Store.Put("intake", queued.ID, queued)
	noticeRound(e)
	if got = c.messages(); len(got) != 3 || !strings.Contains(got[2].text, "1 card triado aguarda decisão") {
		t.Fatal(got)
	}
	// The states of the product filter the notices of the triage as any other.
	setHook(t, e, p.ID, testHook, "error")
	in = intakes(t, e)[102]
	in.Notice = &core.IntakeNotice{Kind: core.NoticeTriageReady, At: core.Now()}
	e.Store.Put("intake", in.ID, in)
	queued.Status = core.IntakeFailed
	e.Store.Put("intake", queued.ID, queued)
	noticeRound(e)
	if len(c.messages()) != 3 || intakes(t, e)[102].Notice != nil {
		t.Fatal(c.messages())
	}
	if leaks(allEvents(t, e)) {
		t.Fatal("webhook nos eventos")
	}
}

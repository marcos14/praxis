package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/store"
)

// fakeBoard is the board of a product: the cards the filter selects, as the provider holds them now.
type fakeBoard struct {
	cards []forge.Card
	// outside are cards the provider has and the filter does not select.
	outside []forge.Card
	details int // cards read in full
	fields  []string
	err     error
}

func (b *fakeBoard) Cards(_ context.Context, _ core.Product, token, filter string) (forge.CardList, error) {
	if b.err != nil {
		return forge.CardList{}, b.err
	}
	list := forge.CardList{}
	for _, c := range b.cards {
		list.Cards = append(list.Cards, forge.Card{ID: c.ID, Title: c.Title, Type: c.Type, State: c.State, Project: c.Project, Rev: c.Rev, Tags: c.Tags})
	}
	return list, nil
}

func (b *fakeBoard) CardDetails(_ context.Context, _ core.Product, _ string, ids []int, fields ...string) (map[int]forge.Card, error) {
	b.fields = fields
	out := map[int]forge.Card{}
	for _, c := range append(append([]forge.Card{}, b.cards...), b.outside...) {
		for _, id := range ids {
			if c.ID == id {
				out[id] = c
				b.details++
			}
		}
	}
	return out, nil
}

// triageRunner answers the triage of a card and keeps what the engine handed to the executor.
type triageRunner struct {
	*fakeRunner
	requests []runner.Request
	report   core.Report
	err      error
}

func (r *triageRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	if req.Run.Stage != core.Triage {
		return r.fakeRunner.Execute(ctx, req)
	}
	r.requests = append(r.requests, req)
	return runner.Result{Report: r.report}, r.err
}

func triageAnswer() core.Report {
	return core.Report{Verdict: "passed", Summary: "Pede exportar vendas; o relatório de vendas já exporta em parte.", Findings: []string{"Não conferi o volume de dados."}, Triage: &core.TriageReport{
		Alternative: core.Alternative{Exists: core.AlternativePartial, What: "Relatório de vendas", Where: "Menu Vendas > Relatórios (README.md)", How: "Abrir o relatório e exportar", Gaps: "Não exporta por período."},
		Grades:      []core.AgentGrade{{Criterion: "impact", Grade: 4, Reason: "Usado todo dia pelo financeiro."}, {Criterion: "effort", Grade: 2, Reason: "Um relatório."}},
		Impacted:    []core.Impacted{{Product: "fora", Reason: "Não é fonte deste produto."}},
	}}
}

// triageFixture is the engine with a product of Azure DevOps whose triage is on, a board with
// two cards and an account that analyzes.
func triageFixture(t *testing.T) (*Engine, core.Product, *fakeBoard, *triageRunner) {
	t.Helper()
	e, d, a, f, _ := fixture(t)
	p := d.Product
	p.Provider, p.ForgeURL, p.Repository, p.Slug = "azure", "https://dev.azure.com/acme", "Loja/api", "loja"
	p.Triage = &core.TriageConfig{Enabled: true, Filter: "https://dev.azure.com/acme/Loja/_boards/board/t/Produto/Backlog%20items"}
	if err := core.ValidateProduct(&p); err != nil {
		t.Fatal(err)
	}
	token, err := e.Vault.Put("", "pat-do-produto-de-teste")
	if err != nil {
		t.Fatal(err)
	}
	p.CredentialID = token
	e.Store.Put("product", p.ID, p)
	e.Store.Put("agent", a.ID, a)
	board := &fakeBoard{cards: []forge.Card{
		{ID: 101, Rev: 1, Title: "Exportar vendas", Type: "Product Backlog Item", State: "New", Project: "Loja", Description: "Exportar as vendas em CSV.", Acceptance: "Gera o arquivo.", Fields: map[string]string{"Custom.Alcance": "80", "Custom.Cluster_de_cliente": "Medium"}},
		{ID: 102, Rev: 1, Title: "Filtro por vendedor", Type: "Product Backlog Item", State: "New", Project: "Loja", Description: "Filtrar a lista."},
	}}
	run := &triageRunner{fakeRunner: f, report: triageAnswer()}
	e.Cards, e.Runner = board, run
	// The tests call the capture themselves.
	e.captured = time.Now()
	return e, p, board, run
}

func intakes(t *testing.T, e *Engine) map[int]core.Intake {
	t.Helper()
	list, err := store.List[core.Intake](e.Store, "intake")
	if err != nil {
		t.Fatal(err)
	}
	out := map[int]core.Intake{}
	for _, in := range list {
		out[in.Card.ID] = in
	}
	return out
}

// tick runs one round of the queue and waits for the work it started.
func tick(e *Engine) {
	e.mu.Lock()
	e.queueChecked = time.Time{}
	e.mu.Unlock()
	e.Tick(context.Background())
	e.wg.Wait()
}

// The cards of the board enter the triage once; an agent that analyzes reads each one against
// the code of the product, which it receives as a read-only source in a Linux container, and the
// controller computes the score from its grades and from the fields of the card.
func TestCardsAreCapturedTriagedAndScored(t *testing.T) {
	e, p, board, run := triageFixture(t)
	ctx := context.Background()
	state, err := e.CaptureCards(ctx, p.ID)
	if err != nil || state.Listed != 2 || state.Created != 2 || state.Updated != 0 {
		t.Fatal(state, err)
	}
	if strings.Join(board.fields, ",") != "Custom.Alcance,Custom.Cluster_de_cliente" {
		t.Fatal(board.fields)
	}
	// The same revision is not read again, and nothing changes.
	read := board.details
	if state, err = e.CaptureCards(ctx, p.ID); err != nil || state.Created != 0 || state.Updated != 0 || board.details != read {
		t.Fatal(state, err, board.details)
	}
	if got := e.Captures()[p.ID]; got.Listed != 2 || got.Error != "" {
		t.Fatal(got)
	}
	tick(e)
	all := intakes(t, e)
	in := all[101]
	if in.Status != core.IntakeTriaged || in.Triage == nil || all[102].Status != core.IntakeNew {
		t.Fatal(in.Status, in.Error, all[102].Status)
	}
	// impact 4 (30) + reach 80 = grade 4 (22,5) + cluster medium = 3 (10) + effort 2, inverse (7,5).
	if in.Triage.Score != 70 || len(in.Triage.Grades) != 4 || in.Triage.Alternative.Exists != core.AlternativePartial {
		t.Fatal(in.Triage)
	}
	// A product that is not a source of this one is not an impacted product: it is a finding.
	if len(in.Triage.Impacted) != 0 || !strings.Contains(strings.Join(in.Triage.Findings, "\n"), "fora das fontes") {
		t.Fatal(in.Triage.Impacted, in.Triage.Findings)
	}
	if len(run.requests) != 1 {
		t.Fatal(len(run.requests))
	}
	req := run.requests[0]
	if req.Run.Stage != core.Triage || req.Demand.Product.Windows() || len(req.Demand.Product.Checks) != 0 || len(req.Sources) != 1 || req.Sources[0].Slug != "loja" || req.Sources[0].Commit == "" || req.Sources[0].Build() {
		t.Fatal(req.Run.Stage, req.Demand.Product.Platform, req.Sources)
	}
	for _, want := range []string{"CARD 101", "Exportar as vendas em CSV.", "/fontes/loja", "- impact (Impacto, peso 40%)", "- effort (Esforço, peso 10%)", "Alcance, Cluster de cliente"} {
		if !strings.Contains(req.Prompt, want) {
			t.Fatal("prompt sem", want, "\n", req.Prompt)
		}
	}
	var saved core.Run
	if err := e.Store.Get("run", in.Triage.RunID, &saved); err != nil || saved.Status != "passed" || saved.DemandID != in.ID || saved.Report.Triage == nil {
		t.Fatal(saved, err)
	}
	// The second card is triaged in the next round: one triage at a time.
	tick(e)
	if all = intakes(t, e); all[102].Status != core.IntakeTriaged || all[102].Triage.Score != 72.5 || !all[102].Triage.Grades[1].Defaulted {
		// impact 4 (30) + reach default 50 = grade 3 (15) + cluster default high = 5 (20) + effort 2, inverse (7,5).
		t.Fatal(all[102].Status, all[102].Triage)
	}
}

// A change of the fields of the card changes the score without another triage; a change of its
// text sends the card back to the queue; a card that became a demand is not captured.
func TestCapturedCardFollowsTheBoard(t *testing.T) {
	e, p, board, run := triageFixture(t)
	ctx := context.Background()
	if _, err := e.CaptureCards(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	tick(e)
	board.cards[0].Rev, board.cards[0].Fields = 2, map[string]string{"Custom.Alcance": "80", "Custom.Cluster_de_cliente": "high"}
	state, err := e.CaptureCards(ctx, p.ID)
	in := intakes(t, e)[101]
	if err != nil || state.Updated != 1 || in.Status != core.IntakeTriaged || in.Triage.Score != 80 || in.Stale || len(run.requests) != 1 {
		t.Fatal(state, err, in.Status, in.Triage.Score)
	}
	board.cards[0].Rev, board.cards[0].Description = 3, "Exportar as vendas em CSV e em XLSX."
	if state, err = e.CaptureCards(ctx, p.ID); err != nil || state.Updated != 1 {
		t.Fatal(state, err)
	}
	if in = intakes(t, e)[101]; in.Status != core.IntakeNew || !in.Stale || in.Triage == nil || in.Card.Rev != 3 {
		t.Fatal(in.Status, in.Stale)
	}
	// A card that is a demand (imported by hand) never enters the triage.
	board.cards = append(board.cards, forge.Card{ID: 103, Rev: 1, Title: "Já é demanda", Project: "Loja"})
	e.Store.Put("demand", "d103", core.Demand{ID: "d103", ProductID: p.ID, Status: "queued", External: &core.ExternalCard{Provider: "azure", Base: p.ForgeURL, ID: 103}})
	if state, err = e.CaptureCards(ctx, p.ID); err != nil || state.Created != 0 || len(intakes(t, e)) != 2 {
		t.Fatal(state, err)
	}
	// A failure of the provider is kept for the panel, without stopping anything.
	board.err = errors.New("o Azure DevOps não aceitou o token do produto")
	if _, err = e.CaptureCards(ctx, p.ID); err == nil || !strings.Contains(e.Captures()[p.ID].Error, "não aceitou o token") {
		t.Fatal(err, e.Captures()[p.ID])
	}
	off := p
	off.Triage = &core.TriageConfig{Filter: p.Triage.Filter, Criteria: p.Triage.Criteria, DailyLimit: 30}
	e.Store.Put("product", p.ID, off)
	if _, err = e.CaptureCards(ctx, p.ID); !errors.Is(err, ErrTriageOff) {
		t.Fatal(err)
	}
}

// The tags of a card come with it and follow the board (decision 120): they are what the listing
// filters by, not part of the request. A change of them triages nothing again, and a card that is
// not read again (the same revision, as a record of before the decision) gets them from the listing,
// or from its own reading when a person imported it from outside the filter.
func TestCardTagsFollowTheBoard(t *testing.T) {
	e, p, board, run := triageFixture(t)
	ctx := context.Background()
	board.cards[0].Tags = []string{"Fiscal", "Cliente VIP"}
	if _, err := e.CaptureCards(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if all := intakes(t, e); !slices.Equal(all[101].Card.Tags, []string{"Fiscal", "Cliente VIP"}) || all[102].Card.Tags != nil {
		t.Fatal(all[101].Card.Tags, all[102].Card.Tags)
	}
	tick(e)
	before := intakes(t, e)
	if before[101].Status != core.IntakeTriaged || len(run.requests) != 1 {
		t.Fatal(before[101].Status, len(run.requests))
	}
	// The same revision: no card is read in full, and the tags of the listing reach the record.
	board.cards[1].Tags = []string{"Legado"}
	written := func() int {
		list, err := e.Store.Events(before[102].ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	details, events := board.details, written()
	if events == 0 {
		t.Fatal("the capture of the card left no event")
	}
	state, err := e.CaptureCards(ctx, p.ID)
	after := intakes(t, e)
	if err != nil || state.Updated != 0 || state.Created != 0 || board.details != details || !slices.Equal(after[102].Card.Tags, []string{"Legado"}) || after[102].Status != before[102].Status ||
		after[102].UpdatedAt != before[102].UpdatedAt || after[102].QueuedAt != before[102].QueuedAt || written() != events || !slices.Equal(after[101].Card.Tags, before[101].Card.Tags) {
		t.Fatal(state, err, board.details, details, after[102])
	}
	// A change of the tags is a new revision of the card and no change of the request: the opinion stays.
	board.cards[0].Rev, board.cards[0].Tags = 2, []string{"Fiscal"}
	if state, err = e.CaptureCards(ctx, p.ID); err != nil || state.Updated != 1 {
		t.Fatal(state, err)
	}
	if in := intakes(t, e)[101]; !slices.Equal(in.Card.Tags, []string{"Fiscal"}) || in.Status != core.IntakeTriaged || in.Stale || in.Triage == nil || in.Card.Rev != 2 {
		t.Fatal(in.Card.Tags, in.Status, in.Stale)
	}
	tick(e)
	// A card imported from outside the filter is read at every capture: its tags come with the reading,
	// with the revision it had.
	board.outside = []forge.Card{{ID: 201, Rev: 1, Title: "Erro ao salvar", Type: "Bug", State: "Active", Project: "Suporte", Description: "Salvar falha.", Tags: []string{"Suporte"}}}
	if results, err := e.ImportCards(ctx, p.ID, []int{201}, "Ana"); err != nil || len(results) != 1 || results[0].Status != ImportCreated {
		t.Fatal(results, err)
	}
	if in := intakes(t, e)[201]; !slices.Equal(in.Card.Tags, []string{"Suporte"}) {
		t.Fatal(in.Card.Tags)
	}
	board.outside[0].Tags = []string{"Suporte", "N3"}
	if state, err = e.CaptureCards(ctx, p.ID); err != nil || state.Updated != 0 {
		t.Fatal(state, err)
	}
	if in := intakes(t, e)[201]; !slices.Equal(in.Card.Tags, []string{"Suporte", "N3"}) || in.Status == core.IntakeTriaged && in.Stale {
		t.Fatal(in.Card.Tags, in.Status)
	}
	// A card without tags loses the ones it had.
	board.outside[0].Tags = nil
	if _, err = e.CaptureCards(ctx, p.ID); err != nil || intakes(t, e)[201].Card.Tags != nil {
		t.Fatal(err, intakes(t, e)[201].Card.Tags)
	}
}

// The daily limit of the product holds the queue; a triage that cannot grade the card fails and
// waits for a human; an incomplete answer is refused.
func TestTriageLimitAndFailure(t *testing.T) {
	e, p, _, run := triageFixture(t)
	ctx := context.Background()
	p.Triage.DailyLimit = 1
	e.Store.Put("product", p.ID, p)
	if _, err := e.CaptureCards(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	run.report = core.Report{Verdict: "blocked", Summary: "O card não diz o que quer."}
	tick(e)
	tick(e)
	all := intakes(t, e)
	if all[101].Status != core.IntakeFailed || !strings.Contains(all[101].Error, "não diz o que quer") || all[102].Status != core.IntakeNew || len(run.requests) != 1 {
		t.Fatal(all[101].Status, all[101].Error, all[102].Status, len(run.requests))
	}
	// Another day: the limit frees, and an answer without the grade of a criterion is refused.
	e.mu.Lock()
	e.triageStarts = map[string][]time.Time{}
	e.mu.Unlock()
	run.report = triageAnswer()
	run.report.Triage.Grades = run.report.Triage.Grades[:1]
	tick(e)
	if in := intakes(t, e)[102]; in.Status != core.IntakeFailed || !strings.Contains(in.Error, "effort") {
		t.Fatal(in.Status, in.Error)
	}
	var runs []core.Run
	runs, _ = e.Store.Runs(intakes(t, e)[102].ID)
	if len(runs) != 1 || runs[0].Status != "failed" {
		t.Fatal(runs)
	}
}

// A human decides: rejects with the reason, reopens, changes a grade with the reason and
// approves, when the card becomes a demand. Nothing is decided while the triage runs.
func TestHumanDecidesTriagedCard(t *testing.T) {
	e, p, _, _ := triageFixture(t)
	if _, err := e.CaptureCards(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	tick(e)
	in := intakes(t, e)[101]
	if _, err := e.RejectIntake(in.ID, "  ", "Ana"); err == nil {
		t.Fatal("rejeição sem justificativa")
	}
	got, err := e.RejectIntake(in.ID, "Use o relatório de vendas.", "Ana")
	if err != nil || got.Status != core.IntakeRejected || got.Decision.By != "Ana" || got.Decision.Approved {
		t.Fatal(got, err)
	}
	if _, err = e.RejectIntake(in.ID, "De novo.", "Ana"); !errors.Is(err, ErrIntakeDecided) {
		t.Fatal(err)
	}
	// A rejected card is not captured again, whatever changes in the board.
	if state, err := e.CaptureCards(context.Background(), p.ID); err != nil || state.Updated != 0 {
		t.Fatal(state, err)
	}
	if got, err = e.Retriage(in.ID, "Ana"); err != nil || got.Status != core.IntakeNew || got.Decision != nil || !got.Stale {
		t.Fatal(got, err)
	}
	// The reopened card went to the end of the queue, behind the other one.
	tick(e)
	tick(e)
	if got, err = e.GradeIntake(in.ID, map[string]int{"reach": 5}, "Conheço a base.", "Ana"); err == nil || !strings.Contains(err.Error(), "Custom.Alcance") {
		t.Fatal(err)
	}
	if got, err = e.GradeIntake(in.ID, map[string]int{"impact": 5}, "É obrigação legal.", "Ana"); err != nil || got.Triage.Score != 80 || got.Triage.Grades[0].ChangedBy != "Ana" {
		t.Fatal(got.Triage, err)
	}
	made := 0
	create := func(in core.Intake) (core.Demand, error) {
		made++
		return core.Demand{ID: "nova", Score: in.Triage.Score}, nil
	}
	got, d, err := e.ApproveIntake(in.ID, "", "Ana", create)
	if err != nil || got.Status != core.IntakeApproved || got.DemandID != "nova" || d.Score != 80 || made != 1 {
		t.Fatal(got, d, err)
	}
	if _, _, err = e.ApproveIntake(in.ID, "", "Ana", create); !errors.Is(err, ErrIntakeDecided) || made != 1 {
		t.Fatal(err, made)
	}
	if _, err = e.Retriage(in.ID, "Ana"); err == nil {
		t.Fatal("card aprovado voltou à triagem")
	}
	// While an agent triages the card, a human waits.
	other := intakes(t, e)[102]
	other.Status = core.IntakeRunning
	e.Store.Put("intake", other.ID, other)
	if _, err = e.RejectIntake(other.ID, "Não.", "Ana"); !errors.Is(err, ErrIntakeRunning) {
		t.Fatal(err)
	}
	// And a triage interrupted by a restart goes back to the queue.
	if err = e.recoverTriage(); err != nil || intakes(t, e)[102].Status != core.IntakeNew {
		t.Fatal(err)
	}
}

// Among demands of the same column, the one with the highest score of the triage goes first;
// priority and the column still come before it.
func TestScoreOrdersTheQueue(t *testing.T) {
	low := core.Demand{ID: "a", Stage: core.Analysis, CreatedAt: "2026-01-01", Score: 40}
	high := core.Demand{ID: "b", Stage: core.Analysis, CreatedAt: "2026-01-02", Score: 80}
	none := core.Demand{ID: "c", Stage: core.Analysis, CreatedAt: "2025-01-01"}
	urgent := core.Demand{ID: "d", Stage: core.Analysis, CreatedAt: "2026-01-03", Priority: true}
	if !Before(high, low) || !Before(low, none) || !Before(urgent, high) {
		t.Fatal("ordem da fila")
	}
}

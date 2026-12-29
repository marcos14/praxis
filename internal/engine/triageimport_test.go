package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
)

// A person brings to the triage cards the filter of the product does not select: each one enters
// the queue once, with who imported it, and is triaged as any other; what cannot enter says why.
func TestCardsAreImportedToTheTriage(t *testing.T) {
	e, p, board, run := triageFixture(t)
	ctx := context.Background()
	board.outside = []forge.Card{
		{ID: 201, Rev: 1, Title: "Erro ao salvar", Type: "Bug", State: "Active", Project: "Suporte", URL: "https://dev.azure.com/acme/Suporte/_workitems/edit/201", Description: "Salvar falha.", Fields: map[string]string{"Custom.Alcance": "40"}},
		{ID: 202, Rev: 1, Title: "  ", Project: "Suporte"},
		{ID: 203, Rev: 1, Title: "Já é demanda", Project: "Suporte"},
		{ID: 204, Rev: 1, Title: "De outro produto", Project: "Suporte"},
	}
	if _, err := e.CaptureCards(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	e.Store.Put("demand", "d203", core.Demand{ID: "d203", ProductID: p.ID, Status: "queued", External: &core.ExternalCard{Provider: "azure", Base: p.ForgeURL, ID: 203}})
	other := core.Intake{ID: "i204", ProductID: "outro", ProductName: "Outro produto", Status: core.IntakeNew, Card: core.IntakeCard{Provider: "azure", Base: p.ForgeURL, ID: 204, Title: "De outro produto"}}
	e.Store.Put("intake", other.ID, other)

	results, err := e.ImportCards(ctx, p.ID, []int{201, 101, 202, 203, 204, 999}, "Ana")
	if err != nil || len(results) != 6 {
		t.Fatal(results, err)
	}
	all := intakes(t, e)
	want := []CardImport{
		{ID: 201, Status: ImportCreated, IntakeID: all[201].ID},
		{ID: 101, Status: ImportExists, IntakeID: all[101].ID, IntakeStatus: core.IntakeNew},
		{ID: 202, Status: ImportError, Error: "card sem título"},
		{ID: 203, Status: ImportDemand},
		{ID: 204, Status: ImportError, Error: "o card já está na triagem do produto Outro produto; para trazê-lo, rejeite-o lá"},
		{ID: 999, Status: ImportError, Error: "card não encontrado, ou o token do produto não tem acesso a ele"},
	}
	for i := range want {
		if results[i] != want[i] {
			t.Errorf("card %d: %+v, want %+v", want[i].ID, results[i], want[i])
		}
	}
	in := all[201]
	if in.Status != core.IntakeNew || in.Imported == nil || in.Imported.By != "Ana" || in.Card.Type != "Bug" || in.Card.Project != "Suporte" || in.Card.Fields["Custom.Alcance"] != "40" || all[101].Imported != nil || len(all) != 4 {
		t.Fatalf("%+v", in)
	}
	if events, _ := e.Store.Events(in.ID, 0); len(events) != 1 || events[0].Kind != "intake_imported" || !strings.Contains(events[0].Message, "Card 201 importado para a triagem do produto "+p.Name+" por Ana") {
		t.Fatal(events)
	}
	// Asked again, it is the same card of the triage.
	if again, err := e.ImportCards(ctx, p.ID, []int{201}, "Bia"); err != nil || again[0].Status != ImportExists || again[0].IntakeID != in.ID || len(intakes(t, e)) != 4 {
		t.Fatal(again, err)
	}
	// It is triaged in its turn, as a card of the filter.
	tick(e)
	tick(e)
	tick(e)
	if in = intakes(t, e)[201]; in.Status != core.IntakeTriaged || in.Triage == nil || len(run.requests) != 3 {
		t.Fatal(in.Status, in.Error, len(run.requests))
	}

	// The filter never lists it, and still the capture sees its change on the board: only what
	// changed is written, and a card decided is left alone.
	read := board.details
	state, err := e.CaptureCards(ctx, p.ID)
	if err != nil || state.Updated != 0 || state.Created != 0 || board.details != read+1 {
		t.Fatal(state, err, board.details-read)
	}
	board.outside[0].Rev, board.outside[0].Description = 2, "Salvar falha com data vazia."
	if state, err = e.CaptureCards(ctx, p.ID); err != nil || state.Updated != 1 {
		t.Fatal(state, err)
	}
	if in = intakes(t, e)[201]; in.Status != core.IntakeNew || !in.Stale || in.Card.Rev != 2 || in.Imported == nil {
		t.Fatal(in.Status, in.Stale, in.Card.Rev)
	}
	tick(e)
	if _, err = e.RejectIntake(in.ID, "Já existe alternativa.", "Ana"); err != nil {
		t.Fatal(err)
	}
	read = board.details
	if state, err = e.CaptureCards(ctx, p.ID); err != nil || board.details != read {
		t.Fatal("a decided card was read again", state, err)
	}

	// The triage off, a product that does not exist and a failure of the provider are refused whole.
	if _, err = e.ImportCards(ctx, "nenhum", []int{201}, "Ana"); err == nil {
		t.Fatal("imported to a product that does not exist")
	}
	off := p
	off.Triage = &core.TriageConfig{Filter: p.Triage.Filter, Criteria: p.Triage.Criteria, DailyLimit: 30}
	e.Store.Put("product", p.ID, off)
	if _, err = e.ImportCards(ctx, p.ID, []int{201}, "Ana"); !errors.Is(err, ErrTriageOff) {
		t.Fatal(err)
	}
}

// The card the triage of another product rejected passes to the triage of the product that imports
// it (decision 119): the same record, without the opinion and the decision made for the other.
func TestCardRejectedInAnotherTriagePassesToThisOne(t *testing.T) {
	e, p, board, _ := triageFixture(t)
	ctx := context.Background()
	board.outside = []forge.Card{
		{ID: 204, Rev: 1, Title: "Na fila do outro", Project: "Suporte"},
		{ID: 205, Rev: 3, Title: "Erro no caixa", Type: "Bug", State: "Active", Project: "Suporte", Description: "O caixa não fecha."},
		{ID: 206, Rev: 1, Title: "Rejeição a caminho do card", Project: "Suporte"},
		{ID: 207, Rev: 1, Title: " ", Project: "Suporte"},
	}
	card := func(id int, title string) core.IntakeCard {
		return core.IntakeCard{Provider: "azure", Base: p.ForgeURL, ID: id, Rev: 1, Title: title}
	}
	no := &core.IntakeDecision{By: "Bia", At: "2026-01-02T00:00:00Z", Text: "Produto errado"}
	for _, in := range []core.Intake{
		{ID: "i204", Status: core.IntakeTriaged, Card: card(204, "Na fila do outro"), Triage: &core.TriageResult{}},
		{ID: "i205", Status: core.IntakeRejected, Card: card(205, "Texto antigo"), Triage: &core.TriageResult{}, Decision: no, Error: "antigo", Rounds: []core.IntakeDeepen{{}}},
		{ID: "i206", Status: core.IntakeRejected, Card: card(206, "Rejeição a caminho do card"), Decision: no, Write: &core.CardWrite{Comment: &core.CardComment{Text: "Rejeitado."}}},
		{ID: "i207", Status: core.IntakeRejected, Card: card(207, "Tinha título"), Decision: no},
	} {
		in.ProductID, in.ProductName, in.CreatedAt, in.QueuedAt, in.UpdatedAt = "outro", "Outro produto", "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z", "2026-01-02T00:00:00Z"
		if err := e.Store.Put("intake", in.ID, in); err != nil {
			t.Fatal(err)
		}
	}
	before := len(intakes(t, e))
	results, err := e.ImportCards(ctx, p.ID, []int{204, 205, 206, 207}, "Ana")
	if err != nil {
		t.Fatal(err)
	}
	want := []CardImport{
		{ID: 204, Status: ImportError, Error: "o card já está na triagem do produto Outro produto; para trazê-lo, rejeite-o lá"},
		{ID: 205, Status: ImportCreated, IntakeID: "i205", MovedFrom: "Outro produto"},
		{ID: 206, Status: ImportError, Error: "a rejeição do card na triagem do produto Outro produto ainda está sendo escrita no card; tente de novo em instantes"},
		{ID: 207, Status: ImportError, Error: "card sem título"},
	}
	for i := range want {
		if results[i] != want[i] {
			t.Errorf("card %d: %+v, want %+v", want[i].ID, results[i], want[i])
		}
	}
	all := intakes(t, e)
	if len(all) != before {
		t.Fatal("the card has two records", len(all), before)
	}
	// The record is the same, now of this product and as a card just imported.
	in := all[205]
	if in.ID != "i205" || in.ProductID != p.ID || in.ProductName != p.Name || in.Status != core.IntakeNew || in.Triage != nil || in.Decision != nil || in.Error != "" || len(in.Rounds) != 0 ||
		in.Imported == nil || in.Imported.By != "Ana" || in.Card.Title != "Erro no caixa" || in.Card.Rev != 3 || in.Card.Description != "O caixa não fecha." ||
		in.CreatedAt != "2026-01-01T00:00:00Z" || in.QueuedAt == "2026-01-01T00:00:00Z" {
		t.Fatalf("%+v", in)
	}
	if events, _ := e.Store.Events(in.ID, 0); len(events) != 1 || events[0].Kind != "intake_imported" ||
		!strings.Contains(events[0].Message, "Card 205, rejeitado na triagem do produto Outro produto, passou para a triagem do produto "+p.Name+" por Ana") {
		t.Fatal(events)
	}
	// The ones refused stay as they were.
	for id, status := range map[int]string{204: core.IntakeTriaged, 206: core.IntakeRejected, 207: core.IntakeRejected} {
		if got := all[id]; got.ProductID != "outro" || got.Status != status || got.Decision == nil && status == core.IntakeRejected {
			t.Fatalf("card %d: %+v", id, got)
		}
	}
	// Asked again it already is in this triage, and it is triaged in its turn for this product.
	if again, err := e.ImportCards(ctx, p.ID, []int{205}, "Bia"); err != nil || again[0].Status != ImportExists || again[0].IntakeID != "i205" || again[0].MovedFrom != "" {
		t.Fatal(again, err)
	}
	for i := 0; i < 8 && intakes(t, e)[205].Status != core.IntakeTriaged; i++ {
		tick(e)
	}
	if in = intakes(t, e)[205]; in.Status != core.IntakeTriaged || in.Triage == nil || in.ProductID != p.ID {
		t.Fatal(in.Status, in.Error, in.ProductID)
	}
	// The capture of this product follows it as any imported card.
	board.outside[1].Rev, board.outside[1].Description = 4, "O caixa não fecha depois da sangria."
	if state, err := e.CaptureCards(ctx, p.ID); err != nil || state.Updated != 1 {
		t.Fatal(state, err)
	}
	if in = intakes(t, e)[205]; !in.Stale || in.Card.Rev != 4 {
		t.Fatal(in.Stale, in.Card.Rev)
	}
}

// With the write back of the product on, the decision about an imported card goes to the card, as
// a person decided it, and the order of the backlog does not: the card may be of another board.
func TestImportedCardIsDecidedButNotOrdered(t *testing.T) {
	e, p, board, cards := writeFixture(t, true)
	ctx := context.Background()
	board.outside = []forge.Card{{ID: 201, Rev: 1, Title: "Erro ao salvar", Type: "Bug", State: "Active", Project: "Suporte", Description: "Salvar falha."}}
	triaged(t, e, p)
	if _, err := e.ImportCards(ctx, p.ID, []int{201}, "Ana"); err != nil {
		t.Fatal(err)
	}
	tick(e)
	in := intakes(t, e)[201]
	if in.Status != core.IntakeTriaged {
		t.Fatal(in.Status, in.Error)
	}
	e.writeBack(ctx)
	if calls := strings.Join(cards.calls, ","); !strings.Contains(calls, "order 101") || strings.Contains(calls, "order 201") {
		t.Fatal(calls)
	}
	if _, err := e.RejectIntake(in.ID, "Já existe alternativa.", "Ana"); err != nil {
		t.Fatal(err)
	}
	e.writeBack(ctx)
	if calls := strings.Join(cards.calls, ","); len(cards.comments[201]) != 1 || !strings.Contains(cards.comments[201][0], "Já existe alternativa.") || strings.Contains(calls, "order 201") {
		t.Fatal(calls, cards.comments[201])
	}
}

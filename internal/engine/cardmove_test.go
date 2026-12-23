package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
)

const flowBoard = "https://dev.azure.com/acme/Loja/_boards/board/t/Fabrica/Backlog%20items"

// cardFlowFixture is a product of Azure DevOps with a place for the card at every moment, the
// account of each role, and a demand in the queue that came from the card 1696.
func cardFlowFixture(t *testing.T) (*Engine, core.Product, *fakeCards, string) {
	t.Helper()
	e, base, _ := boardFixture(t)
	var p core.Product
	if err := e.Store.Get("product", base.ProductID, &p); err != nil {
		t.Fatal(err)
	}
	token, err := e.Vault.Put("", "pat-do-produto-de-teste")
	if err != nil {
		t.Fatal(err)
	}
	p.Provider, p.ForgeURL, p.Repository, p.CredentialID = "azure", "https://dev.azure.com/acme", "Loja/api", token
	p.CardFlow = &core.CardFlow{Steps: map[string]core.CardPlace{
		core.CardAtAnalysis:    {Board: flowBoard, Column: "Em análise"},
		core.CardAtDevelopment: {Board: flowBoard, Column: "Fazendo"},
		core.CardAtTesting:     {Board: flowBoard, Column: "Testando"},
		core.CardAtReview:      {Board: flowBoard, Column: "Homologando"},
		core.CardAtPROpen:      {Board: flowBoard, Column: "Aguardando merge"},
		core.CardAtMerged:      {Board: flowBoard, Column: "Concluído"},
	}}
	if err := core.CleanCardFlow(&p); err != nil {
		t.Fatal(err)
	}
	e.Store.Put("product", p.ID, p)
	cards := newFakeCards(&fakeBoard{})
	e.Writer = cards
	putDemand(t, e, base, "do-card", func(d *core.Demand) {
		d.Product = p
		d.External = &core.ExternalCard{Provider: "azure", Base: "https://dev.azure.com/acme/", Project: "Produto", ID: 1696}
	})
	return e, p, cards, "do-card"
}

// The card of a demand goes to the place of each moment the demand reaches (decision 112): the
// start of the analysis, of the development, of the tests and of the review, and the opening of
// the PR. The move is written by the round of the writes, never by the stage, and the demand
// reaches its PR as always.
func TestCardFollowsTheDemandThroughTheStages(t *testing.T) {
	e, _, cards, id := cardFlowFixture(t)
	for round := 0; round < 12 && load(t, e, id).Status != "pr_open"; round++ {
		e.e2eTick(t)
		// The move recorded when the stage started is written in the next round at the latest.
		e.writeBack(context.Background())
	}
	d := load(t, e, id)
	if d.Status != "pr_open" || d.PRURL == "" {
		t.Fatalf("%s %s %s\n%s", d.Status, d.Stage, d.Error, events(t, e, id))
	}
	e.writeBack(context.Background())
	want := "1696 Em análise|1696 Fazendo|1696 Testando|1696 Homologando|1696 Aguardando merge"
	if got := strings.Join(cards.moves, "|"); got != want {
		t.Fatalf("%s\n%s", got, events(t, e, id))
	}
	d = load(t, e, id)
	if m := d.CardMove; m == nil || m.Pending() || m.Moment != core.CardAtPROpen || m.Column != "Aguardando merge" || m.State != "Estado de Aguardando merge" || m.Error != "" || m.Card != 1696 {
		t.Fatalf("%+v", d.CardMove)
	}
	moved := eventsOf(t, e, id, "card_moved")
	if len(moved) != 5 || !strings.Contains(moved[0].Message, "Card 1696 do Azure DevOps movido para a coluna Em análise do quadro Fabrica / Backlog items (Análise); estado do card: Estado de Em análise.") {
		t.Fatalf("%d %v", len(moved), moved)
	}
	if got := eventsOf(t, e, id, "card_move_failed"); len(got) != 0 {
		t.Fatal(got)
	}
}

// A card that already is in the place of the moment is not written, and the demand says so.
func TestCardAlreadyInThePlaceIsNotWritten(t *testing.T) {
	e, _, cards, id := cardFlowFixture(t)
	cards.places = map[int]string{1696: flowBoard + " Em análise"}
	e.e2eTick(t)
	e.writeBack(context.Background())
	if len(cards.moves) != 0 {
		t.Fatal(cards.moves)
	}
	d := load(t, e, id)
	if m := d.CardMove; m == nil || m.Pending() || m.Moment != core.CardAtAnalysis || m.State != "Estado de Em análise" {
		t.Fatalf("%+v\n%s", d.CardMove, events(t, e, id))
	}
	moved := eventsOf(t, e, id, "card_moved")
	if len(moved) != 1 || !strings.Contains(moved[0].Message, "O card 1696 do Azure DevOps já estava na coluna Em análise do quadro Fabrica / Backlog items (Análise); estado do card: Estado de Em análise.") {
		t.Fatalf("%d %v", len(moved), moved)
	}
}

// A move that fails never holds the demand: the error is visible in the demand, without the token,
// said once in the history, and the write is tried again until it works. A person may ask for it now.
func TestCardMoveFailureIsVisibleAndTriedAgain(t *testing.T) {
	e, _, cards, id := cardFlowFixture(t)
	cards.moveErr = fmt.Errorf("%w: confira (API azure respondeu HTTP 403)", forge.ErrNoWritePermission)
	e.e2eTick(t)
	e.writeBack(context.Background())
	d := load(t, e, id)
	if d.StartedAt == "" || d.Status == "failed" {
		t.Fatal("the demand waited for its card", d.Status, d.Error)
	}
	m := d.CardMove
	if !m.Pending() || m.Moment != core.CardAtAnalysis || !strings.Contains(m.Error, "não tem permissão de escrita em Work Items") || strings.Contains(m.Error, "pat-do-produto-de-teste") || m.Attempts == 0 || m.NextAt == "" {
		t.Fatalf("%+v", m)
	}
	failed := eventsOf(t, e, id, "card_move_failed")
	if len(failed) != 1 || !strings.Contains(failed[0].Message, "O card 1696 do Azure DevOps não foi movido para a coluna Em análise") || !strings.Contains(failed[0].Message, "A demanda segue normalmente") || strings.Contains(failed[0].Message, "pat-do-produto-de-teste") {
		t.Fatal(failed)
	}
	// Not due yet: the pass does not call the provider again; the same failure is not said twice.
	calls := len(cards.calls)
	e.writeBack(context.Background())
	if len(cards.calls) != calls {
		t.Fatal("tried before its moment", cards.calls[calls:])
	}
	if _, err := e.RetryCardMove(id, "Ana"); err != nil {
		t.Fatal(err)
	}
	e.writeBack(context.Background())
	if got := eventsOf(t, e, id, "card_move_failed"); len(got) != 1 {
		t.Fatal("the same failure said twice", got)
	}
	cards.moveErr = nil
	if _, err := e.RetryCardMove(id, "Ana"); err != nil {
		t.Fatal(err)
	}
	e.writeBack(context.Background())
	// The demand went on meanwhile: the move written is the one of the moment it is in now.
	d = load(t, e, id)
	if d.CardMove.Pending() || d.CardMove.Error != "" || d.CardMove.Attempts != 0 || len(cards.moves) != 1 {
		t.Fatalf("%+v %v", d.CardMove, cards.moves)
	}
	if _, err := e.RetryCardMove(id, "Ana"); !errors.Is(err, ErrNoCardMove) {
		t.Fatal(err)
	}
	if _, err := e.RetryCardMove("nao-existe", "Ana"); err == nil {
		t.Fatal("unknown demand")
	}
}

// The card of a type with a flow of its own goes to the place of its type, and the others to the
// general one (decision 113): bugs in one board, the rest in another.
func TestCardFollowsTheFlowOfItsType(t *testing.T) {
	e, p, cards, id := cardFlowFixture(t)
	bugs := "https://dev.azure.com/acme/Loja/_boards/board/t/Suporte/Backlog%20items"
	p.CardFlow.Types = []core.CardTypeFlow{{Types: []string{"Bug"}, Steps: map[string]core.CardPlace{
		core.CardAtAnalysis: {Board: bugs, Column: "Desenvolvimento"},
		core.CardAtPROpen:   {Board: bugs, Column: "Ag. QA"},
	}}}
	if err := core.CleanCardFlow(&p); err != nil {
		t.Fatal(err)
	}
	e.Store.Put("product", p.ID, p)
	base := load(t, e, id)
	want := func(kind, moment string) *core.CardMove {
		d := base
		x := *base.External
		x.Type = kind
		d.External = &x
		e.mu.Lock()
		defer e.mu.Unlock()
		e.wantCardMove(&d, moment)
		return d.CardMove
	}
	if m := want("Bug", core.CardAtAnalysis); m == nil || m.Board != bugs || m.Column != "Desenvolvimento" {
		t.Fatalf("%+v", m)
	}
	if m := want("bug", core.CardAtPROpen); m == nil || m.Board != bugs || m.Column != "Ag. QA" {
		t.Fatalf("%+v", m)
	}
	// A moment the flow of the type does not have: the card of the type stays where it is.
	if m := want("Bug", core.CardAtDevelopment); m != nil {
		t.Fatalf("%+v", m)
	}
	for _, kind := range []string{"Product Backlog Item", ""} {
		if m := want(kind, core.CardAtDevelopment); m == nil || m.Board != flowBoard || m.Column != "Fazendo" {
			t.Fatalf("%q: %+v", kind, m)
		}
	}
	// Written like any other move: the bug of the demand goes to the column of its board.
	d := load(t, e, id)
	d.Status = "paused"
	d.External.Type = "Bug"
	e.mu.Lock()
	e.wantCardMove(&d, core.CardAtAnalysis)
	e.mu.Unlock()
	e.Store.Put("demand", id, d)
	e.writeBack(context.Background())
	if m := load(t, e, id).CardMove; m.Pending() || m.Board != bugs || strings.Join(cards.moves, "|") != "1696 Desenvolvimento" || cards.places[1696] != bugs+" Desenvolvimento" {
		t.Fatalf("%+v %v %v", m, cards.moves, cards.places)
	}
}

// A move still pending when the product goes to another organization is never written there: the
// same number in another organization is another card.
func TestCardMoveNeverWritesInAnotherOrganization(t *testing.T) {
	e, p, cards, id := cardFlowFixture(t)
	d := load(t, e, id)
	d.Status = "paused"
	d.CardMove = &core.CardMove{Card: 1696, Moment: core.CardAtDevelopment, Board: flowBoard, Column: "Fazendo", RequestedAt: core.Now()}
	e.Store.Put("demand", id, d)
	p.ForgeURL = "https://dev.azure.com/outra"
	e.Store.Put("product", p.ID, p)
	e.writeBack(context.Background())
	if m := load(t, e, id).CardMove; len(cards.calls) != 0 || !m.Pending() || !strings.Contains(m.Error, "não é mais da organização") {
		t.Fatalf("%v %+v", cards.calls, m)
	}
	if got := eventsOf(t, e, id, "card_move_failed"); len(got) != 1 || !strings.Contains(got[0].Message, "o card não é movido") {
		t.Fatal(got)
	}
	// Back in the organization of the card, the move is written.
	p.ForgeURL = "https://dev.azure.com/acme"
	e.Store.Put("product", p.ID, p)
	if _, err := e.RetryCardMove(id, "Ana"); err != nil {
		t.Fatal(err)
	}
	e.writeBack(context.Background())
	if m := load(t, e, id).CardMove; m.Pending() || strings.Join(cards.moves, "|") != "1696 Fazendo" {
		t.Fatalf("%+v %v", m, cards.moves)
	}
}

// Only a demand with a card of its own in the organization of the product has a card to move, and
// only at a moment the registration gives a place to. The same moment again asks nothing new, so
// a card a person dragged meanwhile stays where it is until the demand changes of moment.
func TestCardMoveOnlyWhenThereIsACardAndAPlace(t *testing.T) {
	e, p, _, id := cardFlowFixture(t)
	base := load(t, e, id)
	want := func(d core.Demand, moment string) *core.CardMove {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.wantCardMove(&d, moment)
		return d.CardMove
	}
	if m := want(base, core.CardAtDevelopment); m == nil || m.Card != 1696 || m.Column != "Fazendo" || m.Board != flowBoard || m.RequestedAt == "" || !m.Pending() {
		t.Fatalf("%+v", m)
	}
	// The same moment with the move already recorded (written or not): nothing new.
	again := base
	again.CardMove = &core.CardMove{Card: 1696, Moment: core.CardAtDevelopment, Board: flowBoard, Column: "Fazendo", RequestedAt: "2026-12-01T00:00:00Z", MovedAt: "2026-12-01T00:00:05Z"}
	if m := want(again, core.CardAtDevelopment); m.RequestedAt != "2026-12-01T00:00:00Z" || m.Pending() {
		t.Fatalf("%+v", m)
	}
	// Another moment: a new move replaces the one before, written or not.
	if m := want(again, core.CardAtTesting); m.Moment != core.CardAtTesting || m.Column != "Testando" || !m.Pending() {
		t.Fatalf("%+v", m)
	}
	for name, change := range map[string]func(*core.Demand){
		"no card":               func(d *core.Demand) { d.External = nil },
		"card of another org":   func(d *core.Demand) { d.External.Base = "https://dev.azure.com/outra" },
		"card of a provider":    func(d *core.Demand) { d.External.Provider = "github" },
		"linked demand":         func(d *core.Demand) { d.LinkedFrom = &core.LinkOrigin{DemandID: "origem"} },
		"card without a number": func(d *core.Demand) { d.External.ID = 0 },
	} {
		d := base
		x := *base.External
		d.External = &x
		change(&d)
		if m := want(d, core.CardAtDevelopment); m != nil {
			t.Fatalf("%s: %+v", name, m)
		}
	}
	// A moment without a place, and a product without the section.
	delete(p.CardFlow.Steps, core.CardAtTesting)
	e.Store.Put("product", p.ID, p)
	if m := want(base, core.CardAtTesting); m != nil {
		t.Fatalf("%+v", m)
	}
	// The place is the one of the registration now, not the one the demand froze.
	p.CardFlow.Steps[core.CardAtReview] = core.CardPlace{Board: flowBoard, Column: "Em homologação"}
	e.Store.Put("product", p.ID, p)
	if m := want(base, core.CardAtReview); m == nil || m.Column != "Em homologação" {
		t.Fatalf("%+v", m)
	}
	p.CardFlow = nil
	e.Store.Put("product", p.ID, p)
	if m := want(base, core.CardAtReview); m != nil {
		t.Fatalf("%+v", m)
	}
}

// A stage never undoes what the round of the writes recorded while it ran, and a cancelled demand
// no longer moves its card.
func TestCardMoveSurvivesTheStageAndStopsWithACancellation(t *testing.T) {
	e, _, cards, id := cardFlowFixture(t)
	written := load(t, e, id)
	written.CardMove = &core.CardMove{Card: 1696, Moment: core.CardAtAnalysis, Board: flowBoard, Column: "Em análise", RequestedAt: core.Now(), MovedAt: core.Now(), State: "Approved"}
	stale := written
	stale.CardMove = &core.CardMove{Card: 1696, Moment: core.CardAtAnalysis, Board: flowBoard, Column: "Em análise", RequestedAt: written.CardMove.RequestedAt}
	keepHuman(&stale, written)
	if stale.CardMove.Pending() || stale.CardMove.State != "Approved" {
		t.Fatalf("%+v", stale.CardMove)
	}
	cancelled := load(t, e, id)
	cancelled.Status = "cancelled"
	cancelled.CardMove = &core.CardMove{Card: 1696, Moment: core.CardAtDevelopment, Board: flowBoard, Column: "Fazendo", RequestedAt: core.Now()}
	e.Store.Put("demand", id, cancelled)
	e.writeBack(context.Background())
	if len(cards.calls) != 0 {
		t.Fatal(cards.calls)
	}
}

// A demand that reaches another moment while the provider answers keeps its new move pending: the
// answer of the older one marks nothing, and the next round writes the place of now.
func TestCardMoveOfAnotherMomentIsNotMarkedByAnOlderAnswer(t *testing.T) {
	e, _, cards, id := cardFlowFixture(t)
	d := load(t, e, id)
	d.CardMove = &core.CardMove{Card: 1696, Moment: core.CardAtDevelopment, Board: flowBoard, Column: "Fazendo", RequestedAt: "2026-12-01T00:00:00Z"}
	e.Store.Put("demand", id, d)
	cards.onMove = func() {
		cards.onMove = nil
		now := load(t, e, id)
		now.CardMove = &core.CardMove{Card: 1696, Moment: core.CardAtTesting, Board: flowBoard, Column: "Testando", RequestedAt: "2026-12-01T00:10:00Z"}
		e.Store.Put("demand", id, now)
	}
	e.writeBack(context.Background())
	if m := load(t, e, id).CardMove; !m.Pending() || m.Moment != core.CardAtTesting || m.Error != "" {
		t.Fatalf("%+v", m)
	}
	if got := eventsOf(t, e, id, "card_moved"); len(got) != 0 {
		t.Fatal(got)
	}
	e.writeBack(context.Background())
	if m := load(t, e, id).CardMove; m.Pending() || m.Moment != core.CardAtTesting || strings.Join(cards.moves, "|") != "1696 Fazendo|1696 Testando" {
		t.Fatalf("%+v %v", m, cards.moves)
	}
}

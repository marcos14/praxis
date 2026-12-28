package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/store"
)

const supportBoard = "https://dev.azure.com/acme/Loja/_boards/board/t/Suporte/Backlog%20items?System.State=New&Custom.produto=loja"

// cardImporter stands in for the creation of the demand of a card by the API: it records the cards
// it was asked for, with the kind, and stores a queued demand marked as imported by itself.
type cardImporter struct {
	e     *Engine
	calls []string
	fail  map[int]error
}

func (c *cardImporter) create(p core.Product, card forge.Card, kind string) (core.Demand, bool, error) {
	c.calls = append(c.calls, fmt.Sprintf("%d %s", card.ID, kind))
	if err := c.fail[card.ID]; err != nil {
		return core.Demand{}, false, err
	}
	d := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Title: card.Title, Description: card.Description, Kind: kind, Status: "paused", Stage: core.Analysis, Iteration: 1, CreatedAt: core.Now(),
		External: &core.ExternalCard{Provider: "azure", Base: p.ForgeURL, Project: card.Project, ID: card.ID, Type: card.Type, Auto: true}}
	return d, true, c.e.Store.Put("demand", d.ID, d)
}

// autoImportFixture is the product of the triage fixture with the triage off and the automatic
// import on, over a board with two backlog items, a bug and a card without a title.
func autoImportFixture(t *testing.T, daily int) (*Engine, core.Product, *fakeBoard, *cardImporter) {
	t.Helper()
	e, p, board, _ := triageFixture(t)
	p.Triage = nil
	p.AutoImport = &core.AutoImport{Enabled: true, Filter: supportBoard, DailyLimit: daily}
	if err := core.ValidateProduct(&p); err != nil {
		t.Fatal(err)
	}
	e.Store.Put("product", p.ID, p)
	board.cards = append(board.cards,
		forge.Card{ID: 103, Rev: 1, Title: "Total do cupom errado", Type: "Bug", State: "New", Project: "Loja", Description: "O total soma o desconto duas vezes."},
		forge.Card{ID: 104, Rev: 1, Title: "  ", Type: "Bug", State: "New", Project: "Loja"})
	imp := &cardImporter{e: e}
	e.ImportCard = imp.create
	return e, p, board, imp
}

func autoDemands(t *testing.T, e *Engine) map[int]core.Demand {
	t.Helper()
	list, err := store.List[core.Demand](e.Store, "demand")
	if err != nil {
		t.Fatal(err)
	}
	out := map[int]core.Demand{}
	for _, d := range list {
		if d.External != nil {
			out[d.External.ID] = d
		}
	}
	return out
}

// The cards the filter of the product selects become demands by themselves, once (decision 117):
// a Bug is a fix and every other type an improvement, a card without a title is said and left,
// and a second reading creates nothing.
func TestAutoImportCreatesTheDemandsOfTheBoard(t *testing.T) {
	e, p, _, imp := autoImportFixture(t, 0)
	state, err := e.AutoImportCards(context.Background(), p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if state.Listed != 4 || state.Created != 3 || state.Waiting != 0 || state.InTriage != 0 || state.Error != "" || state.At == "" {
		t.Fatalf("%+v", state)
	}
	if len(state.Problems) != 1 || state.Problems[0] != "card 104: sem título" {
		t.Fatal(state.Problems)
	}
	if got := strings.Join(imp.calls, "|"); got != "101 improvement|102 improvement|103 bug" {
		t.Fatal(got)
	}
	if got := e.AutoImports()[p.ID]; got.Created != 3 || got.At != state.At {
		t.Fatalf("%+v", got)
	}
	again, err := e.AutoImportCards(context.Background(), p.ID)
	if err != nil || again.Listed != 4 || again.Created != 0 || len(imp.calls) != 3 {
		t.Fatalf("%v %+v %v", err, again, imp.calls)
	}
	if len(autoDemands(t, e)) != 3 {
		t.Fatal("a card became a demand twice")
	}
}

// A card that is or was a demand, also a cancelled one, never comes again by itself; a card the
// triage has, of any product, is of the triage.
func TestAutoImportLeavesTheCardsThatAreTaken(t *testing.T) {
	e, p, _, imp := autoImportFixture(t, 0)
	cancelled := core.Demand{ID: core.ID(), ProductID: "outro", Title: "Exportar vendas", Status: "cancelled", Stage: core.Analysis, CreatedAt: core.Now(),
		External: &core.ExternalCard{Provider: "azure", Base: "https://dev.azure.com/ACME/", Project: "Loja", ID: 101}}
	e.Store.Put("demand", cancelled.ID, cancelled)
	in := core.Intake{ID: core.ID(), ProductID: "outro", Status: core.IntakeTriaged, Card: core.IntakeCard{Provider: "azure", Base: p.ForgeURL, Project: "Loja", ID: 102}}
	e.Store.Put("intake", in.ID, in)
	state, err := e.AutoImportCards(context.Background(), p.ID)
	if err != nil || state.Created != 1 || state.InTriage != 1 || strings.Join(imp.calls, "|") != "103 bug" {
		t.Fatalf("%v %+v %v", err, state, imp.calls)
	}
}

// The daily limit of the product: what does not fit waits in the board, and the demands the
// import created in the last 24 hours count. A demand a person imported does not count.
func TestAutoImportDailyLimit(t *testing.T) {
	e, p, _, imp := autoImportFixture(t, 2)
	byHand := core.Demand{ID: core.ID(), ProductID: p.ID, Title: "Outro card", Status: "paused", Stage: core.Analysis, CreatedAt: core.Now(),
		External: &core.ExternalCard{Provider: "azure", Base: p.ForgeURL, Project: "Loja", ID: 900}}
	e.Store.Put("demand", byHand.ID, byHand)
	state, err := e.AutoImportCards(context.Background(), p.ID)
	if err != nil || state.Created != 2 || state.Waiting != 2 || strings.Join(imp.calls, "|") != "101 improvement|102 improvement" {
		t.Fatalf("%v %+v %v", err, state, imp.calls)
	}
	state, err = e.AutoImportCards(context.Background(), p.ID)
	if err != nil || state.Created != 0 || state.Waiting != 2 || len(imp.calls) != 2 {
		t.Fatalf("%v %+v %v", err, state, imp.calls)
	}
	// The day after, the ones that waited come in.
	for _, d := range autoDemands(t, e) {
		if d.External.Auto {
			d.CreatedAt = "2026-01-01T00:00:00Z"
			e.Store.Put("demand", d.ID, d)
		}
	}
	state, err = e.AutoImportCards(context.Background(), p.ID)
	if err != nil || state.Created != 1 || state.Waiting != 0 || imp.calls[2] != "103 bug" || len(state.Problems) != 1 {
		t.Fatalf("%v %+v %v", err, state, imp.calls)
	}
}

// What goes wrong is said without the token of the product: a board that does not answer is the
// error of the reading, a card whose demand could not be created is a problem of the reading, and
// the others are imported. A product with the import off reads nothing.
func TestAutoImportFailuresAreVisible(t *testing.T) {
	e, p, board, imp := autoImportFixture(t, 0)
	imp.fail = map[int]error{102: errors.New("o ID 102 já é de outra demanda (token pat-do-produto-de-teste)")}
	state, err := e.AutoImportCards(context.Background(), p.ID)
	if err != nil || state.Created != 2 || len(state.Problems) != 2 {
		t.Fatalf("%v %+v", err, state)
	}
	if got := strings.Join(state.Problems, "|"); !strings.Contains(got, "card 102: o ID 102 já é de outra demanda") || strings.Contains(got, "pat-do-produto-de-teste") {
		t.Fatal(got)
	}
	board.err = errors.New("HTTP 401 com o token pat-do-produto-de-teste")
	state, err = e.AutoImportCards(context.Background(), p.ID)
	if err == nil || state.Error == "" || strings.Contains(state.Error, "pat-do-produto-de-teste") || strings.Contains(err.Error(), "pat-do-produto-de-teste") || !strings.Contains(state.Error, "HTTP 401") {
		t.Fatalf("%v %+v", err, state)
	}
	if got := e.AutoImports()[p.ID]; got.Error != state.Error {
		t.Fatalf("%+v", got)
	}
	board.err = nil
	p.AutoImport.Enabled = false
	e.Store.Put("product", p.ID, p)
	before := len(imp.calls)
	if _, err := e.AutoImportCards(context.Background(), p.ID); !errors.Is(err, ErrAutoImportOff) || len(imp.calls) != before {
		t.Fatal(err, imp.calls)
	}
	if _, err := e.AutoImportCards(context.Background(), "nenhum"); err == nil || err.Error() != "produto não encontrado" {
		t.Fatal(err)
	}
}

// The round of the queue reads the boards when the reading is due, without anybody asking, and
// only of the products with the import on; before the time, it reads nothing.
func TestAutoImportRunsOnTheTimer(t *testing.T) {
	e, p, _, imp := autoImportFixture(t, 0)
	off := p
	off.ID, off.Name, off.Slug = core.ID(), "Outro", "outro"
	off.AutoImport = &core.AutoImport{Filter: supportBoard, DailyLimit: 20}
	e.Store.Put("product", off.ID, off)
	tick(e)
	if len(imp.calls) != 3 || len(autoDemands(t, e)) != 3 {
		t.Fatal(imp.calls)
	}
	if _, read := e.AutoImports()[off.ID]; read {
		t.Fatal("a product with the import off was read")
	}
	for id, d := range autoDemands(t, e) {
		if d.ProductID != p.ID {
			t.Fatal("card of another product", id)
		}
	}
	// A new card waits for the next reading.
	e.Cards.(*fakeBoard).cards = append(e.Cards.(*fakeBoard).cards, forge.Card{ID: 105, Rev: 1, Title: "Outro erro", Type: "Bug", State: "New", Project: "Loja"})
	tick(e)
	if len(imp.calls) != 3 {
		t.Fatal("read before the time", imp.calls)
	}
	e.mu.Lock()
	e.autoImported = e.autoImported.Add(-2 * autoImportEvery)
	e.mu.Unlock()
	tick(e)
	if len(imp.calls) != 4 || imp.calls[3] != "105 bug" {
		t.Fatal(imp.calls)
	}
}

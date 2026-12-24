package engine

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
)

const orderField = "Microsoft.VSTS.Common.BacklogPriority"

// fakeCards writes in the cards of the fake board, as Azure DevOps would: every write of a field
// or a tag is a new revision of the card, which the next listing shows.
type fakeCards struct {
	board    *fakeBoard
	comments map[int][]string
	tags     map[int][]string
	links    map[int][]string
	calls    []string
	// err refuses every call while set (with the token in the message, as a careless provider could).
	err error
	// lose writes the next comment and answers an error, as when the answer is lost on the way.
	lose bool
	// tagErr refuses only the tags.
	tagErr error
	// refined is the block written in each field of each card, as plain text.
	refined map[int]map[string]string
	// moves are the moves of the cards, in order ("card coluna"), and places where each card is
	// (cardmove_test.go); moveErr refuses only the moves.
	moves   []string
	places  map[int]string
	moveErr error
	// onMove runs while the provider answers a move.
	onMove func()
}

func newFakeCards(board *fakeBoard) *fakeCards {
	return &fakeCards{board: board, comments: map[int][]string{}, tags: map[int][]string{}, links: map[int][]string{}}
}

func (f *fakeCards) card(id int) *forge.Card {
	for i := range f.board.cards {
		if f.board.cards[i].ID == id {
			return &f.board.cards[i]
		}
	}
	for i := range f.board.outside {
		if f.board.outside[i].ID == id {
			return &f.board.outside[i]
		}
	}
	return nil
}

func (f *fakeCards) refuse(token string) error {
	if f.err != nil {
		return fmt.Errorf("%w (token %s)", f.err, token)
	}
	return nil
}

func (f *fakeCards) TagCard(_ context.Context, _ core.Product, token string, id int, tag string) (forge.CardRevs, error) {
	f.calls = append(f.calls, fmt.Sprintf("tag %d %s", id, tag))
	if err := f.refuse(token); err != nil {
		return forge.CardRevs{}, err
	}
	if f.tagErr != nil {
		return forge.CardRevs{}, f.tagErr
	}
	c := f.card(id)
	revs := forge.CardRevs{Read: c.Rev, Wrote: c.Rev}
	if !core.Contains(f.tags[id], tag) {
		f.tags[id] = append(f.tags[id], tag)
		c.Rev++
		revs.Wrote = c.Rev
	}
	return revs, nil
}

func (f *fakeCards) CommentCard(_ context.Context, _ core.Product, token, _ string, id int, text, mark string, look bool) error {
	f.calls = append(f.calls, fmt.Sprintf("comment %d look=%v", id, look))
	if err := f.refuse(token); err != nil {
		return err
	}
	if look {
		for _, c := range f.comments[id] {
			if strings.Contains(c, mark) {
				return nil
			}
		}
	}
	f.comments[id] = append(f.comments[id], text+"\n"+mark)
	f.card(id).Rev++
	if f.lose {
		f.lose = false
		return errors.New("context deadline exceeded (Client.Timeout exceeded while awaiting headers)")
	}
	return nil
}

func (f *fakeCards) OrderField(context.Context, core.Product, string, string) (string, error) {
	f.calls = append(f.calls, "field")
	return orderField, nil
}

func (f *fakeCards) OrderCard(_ context.Context, _ core.Product, token string, id int, field string, value float64, expect *float64) (forge.CardRevs, *float64, bool, error) {
	f.calls = append(f.calls, fmt.Sprintf("order %d %v", id, value))
	if err := f.refuse(token); err != nil {
		return forge.CardRevs{}, nil, false, err
	}
	c := f.card(id)
	revs := forge.CardRevs{Read: c.Rev, Wrote: c.Rev}
	var found *float64
	if v, err := strconv.ParseFloat(c.Fields[field], 64); err == nil {
		found = &v
	}
	if expect != nil && (found == nil || !core.SameOrder(*found, *expect)) {
		return revs, found, true, nil
	}
	if c.Fields == nil {
		c.Fields = map[string]string{}
	}
	c.Fields[field] = strconv.FormatFloat(value, 'f', -1, 64)
	c.Rev++
	revs.Wrote = c.Rev
	return revs, found, false, nil
}

// RefineCard keeps the block of each field as plain text; a block in the description changes the
// text of the card in the board, as in Azure DevOps, with a new revision.
func (f *fakeCards) RefineCard(_ context.Context, _ core.Product, token string, id int, field string, block forge.Refinement, _ []string) (forge.CardRevs, error) {
	f.calls = append(f.calls, fmt.Sprintf("refine %d %s", id, field))
	if err := f.refuse(token); err != nil {
		return forge.CardRevs{}, err
	}
	if f.refined == nil {
		f.refined = map[int]map[string]string{}
	}
	if f.refined[id] == nil {
		f.refined[id] = map[string]string{}
	}
	f.refined[id][field] = block.Text()
	c := f.card(id)
	revs := forge.CardRevs{Read: c.Rev}
	switch field {
	case forge.FieldDescription:
		c.Description += "\n\n" + block.Text()
	case forge.FieldAcceptance:
		c.Acceptance += "\n\n" + block.Text()
	}
	c.Rev++
	revs.Wrote = c.Rev
	return revs, nil
}

// MoveCard puts the card in the column of the board; a card already there is not written.
func (f *fakeCards) MoveCard(_ context.Context, _ core.Product, token string, id int, board, column string) (forge.CardRevs, forge.CardMoved, error) {
	f.calls = append(f.calls, fmt.Sprintf("move %d %s", id, column))
	if err := f.refuse(token); err != nil {
		return forge.CardRevs{}, forge.CardMoved{}, err
	}
	if f.moveErr != nil {
		return forge.CardRevs{}, forge.CardMoved{}, fmt.Errorf("%w (token %s)", f.moveErr, token)
	}
	if f.places == nil {
		f.places = map[int]string{}
	}
	if f.onMove != nil {
		f.onMove()
	}
	place := board + " " + column
	moved := forge.CardMoved{State: "Estado de " + column, Wrote: f.places[id] != place}
	if moved.Wrote {
		f.moves = append(f.moves, fmt.Sprintf("%d %s", id, column))
	}
	f.places[id] = place
	return forge.CardRevs{}, moved, nil
}

func (f *fakeCards) LinkPullRequest(_ context.Context, _ core.Product, token string, card int, prURL string) error {
	f.calls = append(f.calls, fmt.Sprintf("link %d %s", card, prURL))
	if err := f.refuse(token); err != nil {
		return err
	}
	f.links[card] = append(f.links[card], prURL)
	return nil
}

// writeFixture is the fixture of the triage with the write back of the product on.
func writeFixture(t *testing.T, write bool) (*Engine, core.Product, *fakeBoard, *fakeCards) {
	t.Helper()
	e, p, board, _ := triageFixture(t)
	p.Triage.Write = write
	e.Store.Put("product", p.ID, p)
	cards := newFakeCards(board)
	e.Writer = cards
	// The tests write themselves (writeBack); the round of the queue does not.
	e.writeChecked = time.Now().Add(time.Hour)
	return e, p, board, cards
}

// triaged captures the board and triages both cards.
func triaged(t *testing.T, e *Engine, p core.Product) map[int]core.Intake {
	t.Helper()
	if _, err := e.CaptureCards(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	tick(e)
	tick(e)
	all := intakes(t, e)
	if all[101].Status != core.IntakeTriaged || all[102].Status != core.IntakeTriaged {
		t.Fatal(all[101].Status, all[102].Status)
	}
	return all
}

func events(t *testing.T, e *Engine, id string) string {
	t.Helper()
	list, err := e.Store.Events(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, ev := range list {
		out = append(out, ev.Kind+": "+ev.Message)
	}
	return strings.Join(out, "\n")
}

// A rejection writes in the card a comment with the reason, the alternative and who decided, and
// the tag; an approval, a short comment with the score and the grades. The state of the card is
// never written, and each triaged card gets the order of its score.
func TestDecisionsAreWrittenToTheCard(t *testing.T) {
	e, p, _, cards := writeFixture(t, true)
	all := triaged(t, e, p)
	if _, err := e.RejectIntake(all[101].ID, "Use o relatório de vendas.", "Ana"); err != nil {
		t.Fatal(err)
	}
	create := func(in core.Intake) (core.Demand, error) {
		return core.Demand{ID: "nova", Ref: strconv.Itoa(in.Card.ID)}, nil
	}
	if _, _, err := e.ApproveIntake(all[102].ID, "Prioridade do trimestre.", "Bia", create); err != nil {
		t.Fatal(err)
	}
	e.writeBack(context.Background())
	rejected := strings.Join(cards.comments[101], "\n")
	for _, want := range []string{"rejeitado na triagem do Praxis 2 por Ana", "Justificativa: Use o relatório de vendas.", "Alternativa recomendada (atende em parte): Relatório de vendas", "Como usar: Abrir o relatório e exportar", "O que ela não atende: Não exporta por período.", "Score da triagem: 70,0 de 100.", "Praxis 2 · triagem " + all[101].ID} {
		if !strings.Contains(rejected, want) {
			t.Fatal("comentário sem", want, "\n", rejected)
		}
	}
	approved := strings.Join(cards.comments[102], "\n")
	for _, want := range []string{"aprovado na triagem do Praxis 2 por Bia: virou a demanda 102", "Score: 72,5 de 100.", "Impacto 4 (peso 40%)", "Alcance 3 (peso 30%, campo Custom.Alcance = 50 (padrão))", "Esforço 2 (peso 10%, invertido)", "Observação: Prioridade do trimestre."} {
		if !strings.Contains(approved, want) {
			t.Fatal("comentário sem", want, "\n", approved)
		}
	}
	if strings.Join(cards.tags[101], ",") != core.TagRejected || len(cards.tags[102]) != 0 || len(cards.comments[101]) != 1 || len(cards.comments[102]) != 1 {
		t.Fatal(cards.tags, cards.comments)
	}
	got := intakes(t, e)
	for _, id := range []int{101, 102} {
		w := got[id].Write
		if w == nil || w.Error != "" || w.Comment.WrittenAt == "" || w.DecisionPending() || w.Order == nil || w.Order.Written == nil || w.Order.Field != orderField {
			t.Fatalf("%d %+v", id, w)
		}
	}
	if *got[101].Write.Order.Written != core.OrderValue(70) || *got[102].Write.Order.Written != core.OrderValue(72.5) || core.OrderValue(72.5) >= core.OrderValue(70) {
		t.Fatal(got[101].Write.Order, got[102].Write.Order)
	}
	for _, want := range []string{"card_commented", "card_tagged: Tag Rejeitado_Praxis", "card_ordered"} {
		if !strings.Contains(events(t, e, got[101].ID), want) {
			t.Fatal(want, events(t, e, got[101].ID))
		}
	}
	// Nothing else to write: another pass calls nothing.
	before := len(cards.calls)
	e.writeBack(context.Background())
	if len(cards.calls) != before {
		t.Fatal(cards.calls[before:])
	}
	if _, err := e.RetryCardWrite(got[101].ID, "Ana"); !errors.Is(err, ErrNothingToWrite) {
		t.Fatal(err)
	}
}

// A write that fails stays pending, with the error, and is tried again: a comment whose answer
// was lost is looked for before the next attempt and never written twice; a tag the token cannot
// write fails with the reason in Portuguese and without the token, and is the only thing repeated.
func TestFailedWriteIsRetriedWithoutDuplicateComment(t *testing.T) {
	e, p, _, cards := writeFixture(t, true)
	all := triaged(t, e, p)
	e.writeBack(context.Background()) // the order of both cards
	id := all[101].ID
	if _, err := e.RejectIntake(id, "Já existe.", "Ana"); err != nil {
		t.Fatal(err)
	}
	cards.lose = true
	e.writeBack(context.Background())
	in := intakes(t, e)[101]
	if w := in.Write; w.Error == "" || w.Comment.WrittenAt != "" || !w.Comment.Sent || w.Attempts != 1 || w.Due(time.Now()) || len(cards.comments[101]) != 1 {
		t.Fatalf("%+v %v", w, cards.comments[101])
	}
	// The decision holds in the Praxis whatever the board answers.
	if in.Status != core.IntakeRejected || !strings.Contains(events(t, e, id), "card_write_failed") {
		t.Fatal(in.Status, events(t, e, id))
	}
	// Not due yet: the next pass waits; a human asks for it now.
	calls := len(cards.calls)
	e.writeBack(context.Background())
	if len(cards.calls) != calls {
		t.Fatal(cards.calls[calls:])
	}
	cards.tagErr = fmt.Errorf("%w: confira no Azure DevOps (API azure respondeu HTTP 403)", forge.ErrNoWritePermission)
	if _, err := e.RetryCardWrite(id, "Ana"); err != nil {
		t.Fatal(err)
	}
	e.writeBack(context.Background())
	in = intakes(t, e)[101]
	if len(cards.comments[101]) != 1 || in.Write.Comment.WrittenAt == "" || !strings.Contains(strings.Join(cards.calls[calls:], ","), "comment 101 look=true") {
		t.Fatal("comentário repetido", cards.comments[101], cards.calls[calls:])
	}
	if !strings.Contains(in.Write.Error, "não tem permissão de escrita em Work Items") || in.Write.Tags[0].WrittenAt != "" {
		t.Fatalf("%+v", in.Write)
	}
	// The token never goes to the error, the history or the answer of the panel.
	cards.tagErr, cards.err = nil, forge.ErrNoWritePermission
	e.RetryCardWrite(id, "Ana")
	e.writeBack(context.Background())
	in = intakes(t, e)[101]
	if strings.Contains(in.Write.Error, "pat-do-produto-de-teste") || strings.Contains(events(t, e, id), "pat-do-produto-de-teste") || !strings.Contains(in.Write.Error, "token [REDACTED]") {
		t.Fatal(in.Write.Error)
	}
	cards.err = nil
	calls = len(cards.calls)
	e.RetryCardWrite(id, "Ana")
	e.writeBack(context.Background())
	in = intakes(t, e)[101]
	if got := strings.Join(cards.calls[calls:], ","); got != "tag 101 Rejeitado_Praxis" || in.Write.Error != "" || in.Write.DecisionPending() || len(cards.comments[101]) != 1 {
		t.Fatal(got, in.Write)
	}
	// A rejection a human reopened before it was written is not written any more.
	other := intakes(t, e)[102]
	if _, err := e.RejectIntake(other.ID, "Não.", "Ana"); err != nil {
		t.Fatal(err)
	}
	reopened, err := e.Retriage(other.ID, "Ana")
	if err != nil || reopened.Write.DecisionPending() || reopened.Write.Order == nil {
		t.Fatal(err, reopened.Write)
	}
}

// The order of the backlog follows the score while the card holds the value the Praxis wrote; a
// person who moves the card takes the order over, seen by the capture or by the write itself.
func TestOrderFollowsScoreUntilSomeoneMovesTheCard(t *testing.T) {
	e, p, board, cards := writeFixture(t, true)
	all := triaged(t, e, p)
	e.writeBack(context.Background())
	if board.cards[0].Fields[orderField] != "130000" {
		t.Fatal(board.cards[0].Fields)
	}
	// A new grade rewrites the order: the card still holds what the Praxis wrote.
	if _, err := e.GradeIntake(all[101].ID, map[string]int{"impact": 5}, "Obrigação legal.", "Ana"); err != nil {
		t.Fatal(err)
	}
	e.writeBack(context.Background())
	if board.cards[0].Fields[orderField] != "120000" || *intakes(t, e)[101].Write.Order.Written != 120000 {
		t.Fatal(board.cards[0].Fields)
	}
	// A person drags the card: the capture sees it, and the card is not triaged again.
	board.cards[0].Fields[orderField] = "5"
	board.cards[0].Rev++
	if state, err := e.CaptureCards(context.Background(), p.ID); err != nil || state.Updated != 1 {
		t.Fatal(state, err)
	}
	in := intakes(t, e)[101]
	if in.Status != core.IntakeTriaged || in.Stale || !in.Write.Order.Moved || *in.Write.Order.Found != 5 || *in.Card.Order != 5 || in.Card.Fields[orderField] != "" {
		t.Fatalf("%s %+v %+v", in.Status, in.Write.Order, in.Card)
	}
	if !strings.Contains(events(t, e, in.ID), "card_order_moved") {
		t.Fatal(events(t, e, in.ID))
	}
	calls := len(cards.calls)
	e.GradeIntake(in.ID, map[string]int{"impact": 1}, "Revisto.", "Ana")
	e.writeBack(context.Background())
	if strings.Contains(strings.Join(cards.calls[calls:], ","), "order 101") || board.cards[0].Fields[orderField] != "5" {
		t.Fatal(cards.calls[calls:], board.cards[0].Fields)
	}
	// Moved between two captures: the write itself finds another value and writes nothing.
	board.cards[1].Fields = map[string]string{orderField: "7"}
	e.GradeIntake(all[102].ID, map[string]int{"impact": 5}, "Revisto.", "Ana")
	e.writeBack(context.Background())
	if o := intakes(t, e)[102].Write.Order; !o.Moved || *o.Found != 7 || board.cards[1].Fields[orderField] != "7" {
		t.Fatalf("%+v %v", o, board.cards[1].Fields)
	}
}

// What the Praxis writes in a card (order, comment, tag) makes a new revision of it, which is how
// the capture notices a change: its own writes never send the card back to the triage nor change
// its score, and they do not loop.
func TestOwnWritesDoNotReopenTheTriage(t *testing.T) {
	e, p, board, cards := writeFixture(t, true)
	all := triaged(t, e, p)
	read := board.details
	e.writeBack(context.Background())
	if board.cards[0].Rev != 2 || board.cards[1].Rev != 2 {
		t.Fatal(board.cards[0].Rev, board.cards[1].Rev)
	}
	state, err := e.CaptureCards(context.Background(), p.ID)
	if err != nil || state.Updated != 0 || state.Created != 0 || board.details != read {
		t.Fatal(state, err, board.details-read)
	}
	// Even read again (another change of the card, a field nobody grades), the card stays as it is.
	board.cards[0].Rev++
	if state, err = e.CaptureCards(context.Background(), p.ID); err != nil || state.Updated != 1 {
		t.Fatal(state, err)
	}
	got := intakes(t, e)
	for _, id := range []int{101, 102} {
		in := got[id]
		if in.Status != core.IntakeTriaged || in.Stale || in.Triage.Score != all[id].Triage.Score || len(in.Card.Fields) != len(all[id].Card.Fields) || in.Write.Order.Moved {
			t.Fatalf("%d %s %v %+v", id, in.Status, in.Stale, in.Card.Fields)
		}
		if evs := events(t, e, in.ID); strings.Contains(evs, "intake_changed") || strings.Contains(evs, "intake_regraded") {
			t.Fatal(evs)
		}
	}
	// The comment and the tag of a decision: the card is decided, so it is not read again.
	e.RejectIntake(got[101].ID, "Não.", "Ana")
	e.writeBack(context.Background())
	read = board.details
	if state, err = e.CaptureCards(context.Background(), p.ID); err != nil || state.Updated != 0 || board.details != read || intakes(t, e)[101].Status != core.IntakeRejected {
		t.Fatal(state, err)
	}
	calls := len(cards.calls)
	e.writeBack(context.Background())
	e.writeBack(context.Background())
	if len(cards.calls) != calls {
		t.Fatal("laço de escrita", cards.calls[calls:])
	}
}

// With the write back off (shadow mode), nothing is written in the board: not the decisions, not
// the order. A decision taken then is not written later.
func TestWriteOffWritesNothing(t *testing.T) {
	e, p, _, cards := writeFixture(t, false)
	all := triaged(t, e, p)
	e.RejectIntake(all[101].ID, "Não.", "Ana")
	e.ApproveIntake(all[102].ID, "", "Ana", func(core.Intake) (core.Demand, error) { return core.Demand{ID: "nova"}, nil })
	e.e2eTick(t)
	if len(cards.calls) != 0 {
		t.Fatal(cards.calls)
	}
	got := intakes(t, e)
	if got[101].Write != nil || got[102].Write != nil {
		t.Fatal(got[101].Write, got[102].Write)
	}
	if _, err := e.RetryCardWrite(got[101].ID, "Ana"); !errors.Is(err, ErrWriteOff) {
		t.Fatal(err)
	}
	// Turned on later: the order of the cards with a score goes; the decisions taken before, no.
	p.Triage.Write = true
	e.Store.Put("product", p.ID, p)
	e.writeBack(context.Background())
	if got := strings.Join(cards.calls, ","); strings.Contains(got, "comment") || strings.Contains(got, "tag") || !strings.Contains(got, "order 101") {
		t.Fatal(got)
	}
}

// e2eTick runs the round of the queue with the writes due, as the controller does.
func (e *Engine) e2eTick(t *testing.T) {
	t.Helper()
	e.mu.Lock()
	e.writeChecked = time.Time{}
	e.mu.Unlock()
	tick(e)
}

// The PR of a demand that came from a card is linked to the card after it opens: a token that
// cannot write work items never fails nor delays the PR, the failure is visible and tried again.
// A product of another provider, or a card of another organization, has no link.
func TestPullRequestLinkedToTheCard(t *testing.T) {
	e, d, a, _, pub := fixture(t)
	ctx := context.Background()
	cards := newFakeCards(&fakeBoard{})
	e.Writer = cards
	d.Product.Provider, d.Product.ForgeURL, d.Product.Repository = "azure", "https://dev.azure.com/acme", "Loja/api"
	d.External = &core.ExternalCard{Provider: "azure", Base: "https://dev.azure.com/acme/", Project: "Produto", ID: 1696}
	cards.err = fmt.Errorf("%w: confira (API azure respondeu HTTP 401)", forge.ErrNoWritePermission)
	for _, stage := range []core.Stage{core.Analysis, core.Development, core.Testing, core.Review, core.Publish} {
		if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(stage, err)
		}
		e.Store.Put("demand", d.ID, d)
	}
	if d.Status != "pr_open" || pub.calls != 1 || d.CardLink == nil || d.CardLink.Card != 1696 || d.CardLink.PRURL != d.PRURL || len(cards.calls) != 0 {
		t.Fatalf("%s %+v %v", d.Status, d.CardLink, cards.calls)
	}
	// The token of the product (the fixture pushes without one).
	d.Product.CredentialID = a.CredentialID
	e.Store.Put("demand", d.ID, d)
	e.e2eTick(t)
	saved := load(t, e, d.ID)
	if saved.Status != "pr_open" || saved.PRURL == "" || saved.CardLink.Linked() || !strings.Contains(saved.CardLink.Error, "não tem permissão de escrita em Work Items") || strings.Contains(saved.CardLink.Error, "test-secret-not-real") {
		t.Fatalf("%s %+v", saved.Status, saved.CardLink)
	}
	if ev := lastEvent(t, e, d.ID, "card_link_failed"); !strings.Contains(ev.Message, "O PR está aberto") {
		t.Fatal(ev)
	}
	cards.err = nil
	if _, err := e.RetryCardLink(d.ID, "Ana"); err != nil {
		t.Fatal(err)
	}
	e.writeBack(ctx)
	if saved = load(t, e, d.ID); !saved.CardLink.Linked() || saved.CardLink.Error != "" || strings.Join(cards.links[1696], ",") != d.PRURL {
		t.Fatalf("%+v %v", saved.CardLink, cards.links)
	}
	if _, err := e.RetryCardLink(d.ID, "Ana"); !errors.Is(err, ErrNoCardLink) {
		t.Fatal(err)
	}
	// Nothing to link: another provider, a card of another organization, a demand without a card.
	for _, x := range []core.Demand{
		{PRURL: "https://github.com/org/repo/pull/1", External: d.External, Product: core.Product{Provider: "github"}},
		{PRURL: d.PRURL, External: &core.ExternalCard{Provider: "azure", Base: "https://dev.azure.com/outra", ID: 1}, Product: d.Product},
		{PRURL: d.PRURL, Product: d.Product},
	} {
		if l := cardLinkFor(x); l != nil {
			t.Fatalf("%+v", l)
		}
	}
}

// A linked demand carries the card of its origin, and its PR is linked to the same card.
func TestLinkedDemandCarriesTheCard(t *testing.T) {
	e, d, a, _, target, _ := linkFixture(t, core.Improvement)
	d.External = &core.ExternalCard{Provider: "azure", Base: "https://dev.azure.com/acme", Project: "Produto", ID: 1696, URL: "https://dev.azure.com/acme/Produto/_workitems/edit/1696"}
	d.Ref = "1696"
	e.Store.Put("demand", d.ID, d)
	if err := e.Step(context.Background(), d, a); err != nil {
		t.Fatal(err)
	}
	e.Store.Put("demand", d.ID, d)
	_, linked, err := e.CreateLinked(d.ID, core.Bug, "Ana")
	if err != nil {
		t.Fatal(err)
	}
	if linked.External == nil || linked.External.ID != 1696 || linked.External.Key() != d.External.Key() || linked.Ref != "1696" || load(t, e, linked.ID).External == nil {
		t.Fatalf("%+v %s", linked.External, linked.Ref)
	}
	linked.Product = target
	linked.Product.Provider, linked.Product.ForgeURL, linked.Product.Repository = "azure", "https://dev.azure.com/acme", "Integracoes/webhooks"
	linked.PRURL = "https://dev.azure.com/acme/Integracoes/_git/webhooks/pullrequest/9"
	if l := cardLinkFor(linked); l == nil || l.Card != 1696 || l.PRURL != linked.PRURL {
		t.Fatalf("%+v", l)
	}
}

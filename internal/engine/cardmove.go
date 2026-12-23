package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/security"
)

// The card of a demand follows the demand in the boards of Azure DevOps (decision 112). The
// registration of the product says the board and the column of each moment (core.CardFlow); when a
// demand that came from a card reaches a moment (a stage starts, the PR/MR opens, the PR/MR is
// merged), the move is recorded in the demand (wantCardMove) and written by the pass of the writes
// (writeback.go), tried again until it works, with the error visible in the panel. The demand never
// waits for its card nor fails because of it.
//
// The place is the one of the registration as it is when the demand reaches the moment, not the one
// frozen at its creation: what decides stays in the platform, and a section filled today already
// moves the cards of the demands in course at their next moment. The same moment reached again (a
// stage that runs again after a failure or a pause) asks nothing new: the card moves when the
// demand changes of moment, so a card a person dragged in the meantime stays where the person put
// it until then. A linked demand never moves the card: the card is of the demand of origin.

var ErrNoCardMove = errors.New("esta demanda não tem movimentação de card pendente")

// wantCardMove records that the card of d goes to the place of the moment, when the product has one
// and d has a card of its own to move. The caller holds mu and saves d.
func (e *Engine) wantCardMove(d *core.Demand, moment string) {
	x := d.External
	if x == nil || x.Provider != "azure" || x.ID <= 0 || d.LinkedFrom != nil {
		return
	}
	p := e.currentProduct(*d)
	// The place is the one of the type of the card, when the registration has one (decision 113).
	place, ok := p.CardPlaceAt(moment, x.Type)
	if !ok || p.Provider != "azure" || !sameOrg(x.Base, p.ForgeURL) || d.CardMove.Same(moment, place) {
		return
	}
	d.CardMove = &core.CardMove{Card: x.ID, Moment: moment, Board: place.Board, Column: place.Column, RequestedAt: core.Now()}
	// The next round writes it, without waiting for the next look.
	e.writeChecked = time.Time{}
}

// moveCard writes the pending move of the card of one demand.
func (e *Engine) moveCard(ctx context.Context, id string) {
	e.mu.Lock()
	var d core.Demand
	err := e.Store.Get("demand", id, &d)
	p := e.currentProduct(d)
	e.mu.Unlock()
	if err != nil || !d.CardMove.Pending() {
		return
	}
	m := *d.CardMove
	token, secrets := "", []string(nil)
	var moved forge.CardMoved
	if x := d.External; x == nil || p.Provider != "azure" || !sameOrg(x.Base, p.ForgeURL) {
		// The registration changed since the move was asked: the same number in another organization
		// is another card, and the token of the product never writes there.
		err = errors.New("o produto não é mais da organização do Azure DevOps de onde o card veio: o card não é movido")
	} else if p.CredentialID == "" {
		err = errors.New("o produto não tem credencial cadastrada: o token do Azure DevOps fica no cadastro do produto")
	} else if token, err = e.Vault.Get(p.CredentialID); err != nil {
		err = errors.New("não foi possível ler a credencial do produto")
	} else {
		secrets = security.CredentialValues(token)
		_, moved, err = e.Writer.MoveCard(ctx, p, token, m.Card, m.Board, m.Column)
	}
	if err != nil && ctx.Err() != nil && !errors.Is(err, forge.ErrNoWritePermission) {
		// The controller is stopping or the pass ran out of time: nothing failed.
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.Store.Get("demand", id, &d) != nil || !d.CardMove.Pending() || d.CardMove.RequestedAt != m.RequestedAt {
		// The demand reached another moment meanwhile: its move is another one.
		return
	}
	now := time.Now()
	where := fmt.Sprintf("a coluna %s do quadro %s", m.Column, forge.BoardName(p, m.Board))
	if err == nil {
		d.CardMove.Worked(now)
		d.CardMove.MovedAt, d.CardMove.State = core.Now(), moved.State
		text := fmt.Sprintf("Card %d do Azure DevOps movido para %s (%s)", m.Card, where, core.CardMomentNames[m.Moment])
		if !moved.Wrote {
			// "where" opens with the article: "na coluna", never "em a coluna".
			text = fmt.Sprintf("O card %d do Azure DevOps já estava n%s (%s)", m.Card, where, core.CardMomentNames[m.Moment])
		}
		if moved.State != "" {
			text += "; estado do card: " + moved.State
		}
		if moved.Area != "" {
			text += "; área: " + moved.Area
		}
		e.Store.Event(id, "card_moved", text+".")
	} else {
		message := security.Redact(err.Error(), secrets...)
		if d.CardMove.Error != message {
			e.Store.Event(id, "card_move_failed", fmt.Sprintf("O card %d do Azure DevOps não foi movido para %s (%s): %s A demanda segue normalmente; nova tentativa automática em seguida.", m.Card, where, core.CardMomentNames[m.Moment], sentence(message)))
		}
		d.CardMove.Failed(message, now)
	}
	if err := e.Store.Put("demand", id, d); err != nil {
		slog.Error("persistência da movimentação do card", "id", id, "erro", err)
	}
}

// RetryCardMove asks for the pending move of the card of a demand to be tried now.
func (e *Engine) RetryCardMove(id, by string) (core.Demand, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if !d.CardMove.Pending() {
		return d, ErrNoCardMove
	}
	d.CardMove.NextAt = ""
	if err := e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	e.writeChecked = time.Time{}
	return d, e.Store.Event(id, "card_move_retry", "Nova tentativa de mover o card no Azure DevOps pedida por "+by+".")
}

package engine

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

// A card approved in the triage whose demand is cancelled goes back to the decision of a human
// (decision 39), with the opinion it had: the agent does not run again, and the card may be
// approved or rejected anew. What the Praxis already wrote in the card of the board (the comment
// of the approval, the refinement and the tag Refinado_Praxis) stays there: there is no undoing a
// comment, and the tag is never removed.

// reopenCard brings back to the triage the card the cancelled demand d carried, when its approval
// made d (or made the origin of d, which a linked demand carries the card of) and no demand that is
// not cancelled carries the card any more. While another one does (the linked demand of another
// product, after its origin is cancelled), the card stays approved and says why; cancelling that
// one too brings it back. The caller holds mu, after saving d.
func (e *Engine) reopenCard(d core.Demand, by string) {
	if d.CardRefinement.Pending() {
		e.Store.Event(d.ID, "card_refine_failed", fmt.Sprintf("Demanda cancelada: o refinamento que ainda faltava escrever no card %d do Azure DevOps não será mais escrito.", d.CardRefinement.Card))
	}
	if d.External == nil {
		return
	}
	key := d.External.Key()
	intakes, err := store.List[core.Intake](e.Store, "intake")
	if err != nil {
		slog.Warn("triagem: card da demanda cancelada não lido", "demanda", d.ID, "erro", err)
		return
	}
	var in *core.Intake
	for i := range intakes {
		if intakes[i].Status == core.IntakeApproved && intakes[i].Card.Key() == key {
			in = &intakes[i]
			break
		}
	}
	if in == nil {
		// Imported by hand, or never in the triage: the import lists it again, as before.
		return
	}
	demands, err := store.List[core.Demand](e.Store, "demand")
	if err != nil {
		slog.Warn("triagem: demandas não lidas", "erro", err)
		return
	}
	for _, other := range demands {
		if other.ID == d.ID || other.External == nil || other.External.Key() != key || other.Status == "cancelled" {
			continue
		}
		if in.DemandID != d.ID {
			// A linked demand cancelled while the demand of the approval goes on: nothing changes.
			return
		}
		e.Store.Event(in.ID, "intake_kept", fmt.Sprintf("A demanda %s, que carregava este card, foi cancelada por %s. O card continua aprovado: a demanda “%s” (%s, produto %s) ainda o carrega. Se ela também for cancelada, o card volta para a triagem.", d.ID, by, other.Title, other.ID, other.Product.Name))
		return
	}
	now := core.Now()
	in.Returned = &core.IntakeReturn{DemandID: in.DemandID, CancelledBy: by, CancelledAt: now, Approval: in.Decision}
	message := fmt.Sprintf("A demanda %s, criada pela aprovação deste card, foi cancelada por %s.", in.DemandID, by)
	if in.DemandID != d.ID {
		message = fmt.Sprintf("A demanda %s, criada pela aprovação deste card, já estava cancelada, e a demanda ligada %s, a última que carregava o card, foi cancelada por %s.", in.DemandID, d.ID, by)
	}
	in.Decision, in.DemandID, in.Error, in.UpdatedAt = nil, "", "", now
	if in.Triage != nil && !in.Stale {
		in.Status = core.IntakeTriaged
		message += fmt.Sprintf(" O card voltou para a decisão com o parecer que já tinha (score %s), sem nova triagem: pode ser aprovado ou rejeitado de novo.", scoreText(in.Triage.Score))
	} else {
		// No opinion to go back to (approved before its triage ended, or after its text changed):
		// it waits for one like any card.
		in.Status, in.QueuedAt = core.IntakeNew, now
		e.queueChecked = time.Time{}
		message += " O card não tinha parecer atual: voltou para a fila da triagem."
	}
	if dropDecisionWrite(in) {
		message += " O comentário da aprovação, ainda não escrito no card do Azure DevOps, foi descartado."
	} else if in.Write != nil && in.Write.Comment != nil && in.Write.Comment.WrittenAt != "" {
		message += " O comentário da aprovação já escrito no card do Azure DevOps fica lá."
	}
	if r := d.CardRefinement; r != nil && (r.Tag.WrittenAt != "" || r.Description.WrittenAt != "" || r.Criteria.WrittenAt != "") {
		message += fmt.Sprintf(" O refinamento e a tag %s já escritos no card ficam lá.", core.TagRefined)
	}
	if err = e.Store.Put("intake", in.ID, *in); err != nil {
		slog.Error("persistência do card de volta à triagem", "id", in.ID, "erro", err)
		return
	}
	e.Store.Event(in.ID, "intake_returned", message)
	e.Store.Event(d.ID, "triage_returned", fmt.Sprintf("O card %d voltou para a triagem do produto %s e aguarda nova decisão.", in.Card.ID, in.ProductName))
}

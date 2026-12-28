package engine

import (
	"fmt"

	"github.com/marcos14/praxis/internal/core"
)

// The refusal of a demand by its analysis (decision 117; core/refusal.go). In a product that turned
// it on, an analysis that declares the request out of the reach of the platform ends the demand:
// status core.GivenUp with a core.Refusal in its report, so every screen, the reopening by a person
// and the end of its bench are the ones of a demand given up. What is its own: nobody decided it
// (the analysis did, with the reasons from a closed list), its card receives the reasons and the tag
// core.TagRejected also with the write back of the triage off, and the card goes to the place of the
// moment core.CardAtRefused of the registration (back to where people take the cards from).
//
// The stage only declares it (refuse, inside Step): the report and the status. What is written
// after a stage, under the lock of the engine and over the demand as saved (the note of the card,
// its move, the event and the notice), is of settleRefusal: a person may have cancelled the demand
// while the analysis ran, and then nothing of the refusal is recorded.

// refuse ends d as refused by the analysis of run r. The caller is Step: it holds no lock, and the
// executor saves d.
func (e *Engine) refuse(d *core.Demand, r core.Run, a core.Agent, o core.OutOfReach) {
	d.Status, d.Error = core.GivenUp, ""
	d.GivenUp = &core.GiveUpReport{By: core.RefusedBy, ByKind: core.RefusedByKind, At: core.Now(), Reason: o.Reason,
		Status: "running", Stage: d.Stage, Iteration: d.Iteration,
		Refusal: &core.Refusal{RunID: r.ID, AgentID: a.ID, Items: o.Items}}
}

// stageRefusal is the refusal the stage that just ran declared in d (refuse), before what a stage
// never changes is copied back over it (keepHuman); nil when the stage refused nothing.
func stageRefusal(d core.Demand) *core.GiveUpReport {
	// The stage started with the demand running: a refused demand now was refused by it.
	if !core.Refused(d) {
		return nil
	}
	r := *d.GivenUp
	return &r
}

// settleRefusal records the refusal r of d after its stage: the report, the note for its card (the
// reasons and the tag), the move of the card, the event and the notice. The caller holds mu and
// saves d. A demand a person cancelled meanwhile keeps nothing of it.
func (e *Engine) settleRefusal(d *core.Demand, r core.GiveUpReport) {
	if d.Status != core.GivenUp {
		return
	}
	d.GivenUp = &r
	report := core.RefusalText(d.Title, r)
	if c := e.refusalCard(d, core.CardNoteRefused); c != nil {
		c.Tag = core.CardTag{Name: core.TagRejected}
		c.Comment = core.CardComment{Text: core.RefusedMark + ".\n" + report, Mark: "Praxis 2 · recusa da análise " + d.ID + " " + r.At}
		d.CardNotes = append(d.CardNotes, *c)
	}
	// The card goes to the place of the refusal, when the product has one (decision 112, cardmove.go).
	e.wantCardMove(d, core.CardAtRefused)
	e.Store.Event(d.ID, "refused", report)
	// The notice carries no text the agent wrote: the reasons by their names in the closed list.
	e.noticeWith(*d, core.NoticeGivenUp, core.RefusedName+": a análise concluiu que o pedido está fora do alcance do Praxis.", "O que impede: "+core.RefusalNeeds(r.Refusal.Items)+".")
}

// refusalCard is the card a note of the refusal of d (the refusal itself, or the reopening of a
// refused demand) goes to: the one the demand came from, in the organization of its product. It
// does not depend on the write back of the triage (core.CardCheck.Explicit). nil: d has no card.
func (e *Engine) refusalCard(d *core.Demand, kind string) *core.CardCheck {
	p := e.currentProduct(*d)
	x := d.External
	if p.Provider != "azure" || x == nil || x.Provider != "azure" || x.ID <= 0 || !sameOrg(x.Base, p.ForgeURL) || d.LinkedFrom != nil {
		return nil
	}
	return &core.CardCheck{ID: core.ID(), Kind: kind, Card: x.ID, Project: x.Project, Explicit: true}
}

// refusedReopenEvent is the event of the reopening of a refused demand.
func refusedReopenEvent(by string, d core.Demand, text string) string {
	return fmt.Sprintf("%s reabriu a demanda recusada pela análise, na etapa de %s, ciclo %d. Orientação: %s", by, stageName(d.Stage), d.Iteration, text)
}

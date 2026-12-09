package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

// Refinement of the card (decision 38). The product team refines the approved cards: the user
// story, the requirements, the impacted products and the acceptance criteria. In the Praxis that
// is the analysis of an improvement, and the approval of its proposal is the approval of the
// refinement: when a human approves it, the refinement goes to the card the demand came from,
// which keeps its state and gets the tag core.TagRefined. It is a pending write of the demand
// (core.CardRefinement), not of an intake: a demand imported by hand has no intake and is refined
// too. It is written by the same pass as the other writes (writeBack), with the same attempts,
// wait and visible error, and only while the write back of the product is on.

var ErrNoCardRefinement = errors.New("esta demanda não tem refinamento pendente de escrita no card")

// refinable reports whether the approval of the proposal of d writes the refinement in its card:
// a demand of a card of Azure DevOps of the organization of p, whose write back is on. A linked
// demand never writes it: the card is the one of its demand of origin, which writes.
func refinable(d core.Demand, p core.Product) bool {
	x := d.External
	return x != nil && d.LinkedFrom == nil && x.Provider == "azure" && p.Provider == "azure" && p.Writing() && sameOrg(x.Base, p.ForgeURL)
}

// triageOrigin is what the triage of the card of d said: the one frozen in the demand or, for a
// demand approved in the triage before the field existed, the one of its intake.
func (e *Engine) triageOrigin(d core.Demand) *core.TriageOrigin {
	if d.Triage != nil || d.External == nil {
		return d.Triage
	}
	intakes, err := store.List[core.Intake](e.Store, "intake")
	if err != nil {
		return nil
	}
	for _, in := range intakes {
		if in.DemandID == d.ID && in.Status == core.IntakeApproved {
			return core.TriageOriginOf(in)
		}
	}
	return nil
}

// productName is the name of the product of a slug, or "" when none has it.
func (e *Engine) productName(slug string) string {
	products, err := store.List[core.Product](e.Store, "product")
	if err != nil {
		return ""
	}
	for _, p := range products {
		if strings.EqualFold(p.Slug, slug) {
			return p.Name
		}
	}
	return ""
}

// impactedProducts are the other products the request changes, once each: the one the analysis
// declared (the linked demand, with the human decision on it) and the ones the triage pointed out.
func (e *Engine) impactedProducts(d core.Demand, t *core.TriageOrigin) []string {
	type entry struct {
		slug, name string
		reasons    []string
	}
	order, bySlug := []*entry{}, map[string]*entry{}
	add := func(slug, name, reason string) {
		slug = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(slug), "@"))
		if slug == "" {
			return
		}
		en := bySlug[slug]
		if en == nil {
			en = &entry{slug: slug}
			bySlug[slug] = en
			order = append(order, en)
		}
		if en.name == "" {
			en.name = strings.TrimSpace(name)
		}
		if reason = strings.TrimSpace(reason); reason != "" {
			en.reasons = append(en.reasons, reason)
		}
	}
	if l := d.Link; l != nil {
		state := ""
		if l.Decision != nil {
			switch l.Decision.Action {
			case core.LinkCreated:
				state = " (demanda ligada criada)"
			case core.LinkSkipped:
				state = " (seguiu sem demanda ligada)"
			}
		}
		add(l.Source, l.ProductName, "Análise: "+strings.TrimRight(strings.TrimSpace(l.Title), ".")+state+".")
	}
	if t != nil && t.Result != nil {
		for _, i := range t.Result.Impacted {
			add(i.Product, e.productName(strings.TrimPrefix(strings.TrimSpace(i.Product), "@")), "Triagem: "+sentence(i.Reason))
		}
	}
	out := []string{}
	for _, en := range order {
		name := en.name
		if name == "" {
			name = en.slug
		}
		out = append(out, strings.TrimSpace(fmt.Sprintf("%s (@%s): %s", name, en.slug, strings.Join(en.reasons, " "))))
	}
	return out
}

// cleanItems are the items of a list without the empty ones.
func cleanItems(items []string) []string {
	out := []string{}
	for _, item := range items {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// refinementFor is the refinement of the approved proposal of d. A refinement written before (an
// earlier approval) leaves the blocks the Praxis sent: the new ones replace them in the card.
func (e *Engine) refinementFor(d core.Demand) *core.CardRefinement {
	p := d.Proposal
	r := &core.CardRefinement{Card: d.External.ID, Demand: demandName(d), RunID: p.RunID, ApprovedBy: p.ApprovedBy, ApprovedAt: p.ApprovedAt,
		Story: p.UserStory.Text(), Requirements: cleanItems(p.Requirements), Acceptance: cleanItems(p.AcceptanceCriteria),
		Impacted: e.impactedProducts(d, e.triageOrigin(d)), Tag: core.CardTag{Name: core.TagRefined}}
	if old := d.CardRefinement; old != nil {
		r.Description.Sent = append([]string{}, old.Description.Sent...)
		r.Criteria.Sent = append([]string{}, old.Criteria.Sent...)
	}
	return r
}

// refinementNote is the first line of a block: where it came from and the rule of the block.
func refinementNote(r core.CardRefinement) string {
	// No date: the history of the card dates the write, and a day formatted here would be the
	// one of the clock of the controller (UTC in a container), not the one of who reads the card.
	return fmt.Sprintf("Escrito pelo Praxis 2 quando %s aprovou a proposta da demanda %s. Uma nova aprovação substitui este bloco; o texto fora dele não é alterado.", r.ApprovedBy, r.Demand)
}

// descriptionBlock is the block of the description of the card: the user story, the
// requirements and the impacted products.
func descriptionBlock(r core.CardRefinement) forge.Refinement {
	b := forge.Refinement{Note: refinementNote(r)}
	if r.Story != "" {
		b.Sections = append(b.Sections, forge.BlockSection{Title: "História do usuário", Text: r.Story})
	}
	if len(r.Requirements) > 0 {
		b.Sections = append(b.Sections, forge.BlockSection{Title: "Requisitos", Items: r.Requirements})
	}
	impacted := forge.BlockSection{Title: "Produtos impactados", Items: r.Impacted}
	if len(r.Impacted) == 0 {
		impacted.Text = "Nenhum outro produto apontado pela análise nem pela triagem."
	}
	return forge.Refinement{Note: b.Note, Sections: append(b.Sections, impacted)}
}

// criteriaBlock is the block of the field of the acceptance criteria of the card.
func criteriaBlock(r core.CardRefinement) forge.Refinement {
	return forge.Refinement{Note: refinementNote(r), Sections: []forge.BlockSection{{Title: "Critérios de aceite", Items: r.Acceptance}}}
}

// refineOnApproval records, when a human approves the proposal of d, the refinement to write in
// its card. A proposal approved with the write back off is never written later. The caller holds
// mu; it returns the sentence for the event of the approval.
func (e *Engine) refineOnApproval(d *core.Demand) string {
	var p core.Product
	if e.Store.Get("product", d.ProductID, &p) != nil || !refinable(*d, p) {
		return ""
	}
	d.CardRefinement = e.refinementFor(*d)
	// The next round writes it, without waiting for the next look.
	e.writeChecked = time.Time{}
	return fmt.Sprintf(" O refinamento (história do usuário, requisitos, produtos impactados e critérios de aceite) vai para o card %d do Azure DevOps, com a tag %s.", d.External.ID, core.TagRefined)
}

// updateRefinement changes the refinement of a demand as it is now, under mu.
func (e *Engine) updateRefinement(id string, change func(*core.Demand, *core.CardRefinement)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if e.Store.Get("demand", id, &d) != nil || d.CardRefinement == nil {
		return
	}
	change(&d, d.CardRefinement)
	if err := e.Store.Put("demand", id, d); err != nil {
		slog.Error("persistência do refinamento do card", "id", id, "erro", err)
	}
}

// followCard keeps, in the intake the demand came from (if any), the revision of the card after a
// write of the Praxis (followRev). The caller holds mu. A demand imported by hand has no intake and
// there is nothing to follow: the capture never reads a card that is a demand, and a card read
// again after its demand is cancelled leaves the block of the Praxis out of the request
// (forge.StripRefinement).
func (e *Engine) followCard(demandID string, revs forge.CardRevs) {
	intakes, err := store.List[core.Intake](e.Store, "intake")
	if err != nil {
		return
	}
	for _, in := range intakes {
		if in.DemandID != demandID {
			continue
		}
		before := in.Card.Rev
		followRev(&in, revs)
		if in.Card.Rev != before {
			e.Store.Put("intake", in.ID, in)
		}
	}
}

// refineCard writes what is due of the refinement of a demand: the block of the description, the
// block of the acceptance criteria and the tag, each one recorded as soon as the provider confirms
// it. The capture of the board waits (captureMu), as in writeCard.
func (e *Engine) refineCard(ctx context.Context, id string, p core.Product) {
	e.captureMu.Lock()
	defer e.captureMu.Unlock()
	e.mu.Lock()
	var d core.Demand
	err := e.Store.Get("demand", id, &d)
	e.mu.Unlock()
	if err != nil || !d.CardRefinement.Pending() {
		return
	}
	r := *d.CardRefinement
	token := ""
	if p.CredentialID == "" {
		err = errors.New("o produto não tem credencial cadastrada: o token do Azure DevOps fica no cadastro do produto")
	} else if token, err = e.Vault.Get(p.CredentialID); err != nil {
		err = errors.New("não foi possível ler a credencial do produto")
	}
	if err == nil {
		err = e.writeRefinement(ctx, id, r, p, token)
	}
	if err != nil && ctx.Err() != nil && !errors.Is(err, forge.ErrNoWritePermission) {
		// The controller is stopping or the pass ran out of time: nothing failed.
		return
	}
	now := time.Now()
	e.updateRefinement(id, func(d *core.Demand, cur *core.CardRefinement) {
		if cur.ApprovedAt != r.ApprovedAt {
			return
		}
		if err == nil {
			cur.Worked(now)
			return
		}
		message := security.Redact(err.Error(), security.CredentialValues(token)...)
		if cur.Error != message {
			e.Store.Event(id, "card_refine_failed", fmt.Sprintf("O refinamento não foi escrito no card %d do Azure DevOps: %s Nova tentativa automática em seguida.", r.Card, sentence(message)))
		}
		cur.Failed(message, now)
	})
}

// writeRefinement writes the parts of the refinement r of a demand that are still pending.
func (e *Engine) writeRefinement(ctx context.Context, id string, r core.CardRefinement, p core.Product, token string) error {
	parts := []struct {
		field, name, done string
		section           func(*core.CardRefinement) *core.CardSection
		block             forge.Refinement
	}{
		{forge.FieldDescription, "descrição", "Refinamento escrito na descrição do card %d do Azure DevOps: história do usuário, requisitos e produtos impactados.", func(r *core.CardRefinement) *core.CardSection { return &r.Description }, descriptionBlock(r)},
		{forge.FieldAcceptance, "critérios de aceite", "Critérios de aceite do refinamento escritos no card %d do Azure DevOps.", func(r *core.CardRefinement) *core.CardSection { return &r.Criteria }, criteriaBlock(r)},
	}
	for _, part := range parts {
		section := part.section(&r)
		if section.WrittenAt != "" {
			continue
		}
		text := part.block.Text()
		sent := append([]string{}, section.Sent...)
		// An answer lost on the way leaves this block in the card: the next attempt replaces it, never
		// appends another.
		e.updateRefinement(id, func(_ *core.Demand, cur *core.CardRefinement) { part.section(cur).Remember(text) })
		revs, err := e.Writer.RefineCard(ctx, p, token, r.Card, part.field, part.block, sent)
		if err != nil {
			return fmt.Errorf("%s: %w", part.name, err)
		}
		e.updateRefinement(id, func(d *core.Demand, cur *core.CardRefinement) {
			if cur.ApprovedAt == r.ApprovedAt {
				part.section(cur).WrittenAt = core.Now()
			}
			e.followCard(d.ID, revs)
			e.Store.Event(id, "card_refined", fmt.Sprintf(part.done, r.Card))
		})
	}
	if r.Tag.WrittenAt == "" {
		revs, err := e.Writer.TagCard(ctx, p, token, r.Card, r.Tag.Name)
		if err != nil {
			return fmt.Errorf("tag %s: %w", r.Tag.Name, err)
		}
		e.updateRefinement(id, func(d *core.Demand, cur *core.CardRefinement) {
			if cur.ApprovedAt == r.ApprovedAt {
				cur.Tag.WrittenAt = core.Now()
			}
			e.followCard(d.ID, revs)
			e.Store.Event(id, "card_refined", fmt.Sprintf("Tag %s escrita no card %d do Azure DevOps.", r.Tag.Name, r.Card))
		})
	}
	return nil
}

// RetryCardRefinement asks for the refinement of a demand still pending in its card to be tried now.
func (e *Engine) RetryCardRefinement(id, by string) (core.Demand, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if !d.CardRefinement.Pending() || d.Status == "cancelled" {
		return d, ErrNoCardRefinement
	}
	var p core.Product
	if e.Store.Get("product", d.ProductID, &p) != nil || !p.Writing() {
		return d, ErrWriteOff
	}
	d.CardRefinement.NextAt = ""
	if err := e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	e.writeChecked = time.Time{}
	return d, e.Store.Event(id, "card_refine_retry", "Nova tentativa de escrever o refinamento no card pedida por "+by+".")
}

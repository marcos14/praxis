package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

// Write back to the boards (decision 37). A decision about a card in triage holds in the Praxis
// at once; what goes to the card (the comment, the tag of a rejection) is a pending write kept in
// the intake, tried here and again until it works, with the error visible in the panel. The
// order of the backlog follows the score of the card, unless a person moved it. And the PR of a
// demand that came from a card is linked to the card after it opens, never before: the PR does
// not wait for the link nor fails because of it. Only the link does not depend on the write back
// of the product: it holds for every demand of a card.

// CardWriter writes to the cards of the boards (forge.Client).
type CardWriter interface {
	TagCard(ctx context.Context, p core.Product, token string, id int, tag string) (forge.CardRevs, error)
	CommentCard(ctx context.Context, p core.Product, token, project string, id int, text, mark string, look bool) error
	OrderField(ctx context.Context, p core.Product, token, filter string) (string, error)
	OrderCard(ctx context.Context, p core.Product, token string, id int, field string, value float64, expect *float64) (forge.CardRevs, *float64, bool, error)
	LinkPullRequest(ctx context.Context, p core.Product, token string, card int, prURL string) error
	RefineCard(ctx context.Context, p core.Product, token string, id int, field string, block forge.Refinement, sent []string) (forge.CardRevs, error)
	MoveCard(ctx context.Context, p core.Product, token string, id int, board, column string) (forge.CardRevs, forge.CardMoved, error)
}

const (
	// writeEvery is the time between two looks at what is still to be written.
	writeEvery = 15 * time.Second
	// writeTime bounds one pass of writes.
	writeTime = 2 * time.Minute
)

var (
	ErrNothingToWrite = errors.New("não há escrita pendente neste card")
	ErrWriteOff       = errors.New("a escrita no Azure DevOps está desligada no cadastro da triagem deste produto")
	ErrNoCardLink     = errors.New("esta demanda não tem vínculo de PR com card pendente")
)

// writeTick starts a pass of the writes when one is due and none runs. The caller holds mu.
func (e *Engine) writeTick(ctx context.Context) {
	if e.Writer == nil || e.writing || time.Since(e.writeChecked) < writeEvery {
		return
	}
	e.writing, e.writeChecked = true, time.Now()
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.writeBack(ctx)
		e.mu.Lock()
		e.writing = false
		e.mu.Unlock()
	}()
}

// writeBack writes what is due: the cards of the products whose write back is on (the decisions
// and the order of the intakes, the refinements of the demands), and the links of the PRs of the
// demands of cards.
func (e *Engine) writeBack(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, writeTime)
	defer cancel()
	now := time.Now()
	intakes, err := store.List[core.Intake](e.Store, "intake")
	if err != nil {
		slog.Warn("escrita nos cards: cards não lidos", "erro", err)
		return
	}
	products := map[string]*core.Product{}
	// writer is the product as registered now, when its write back is on; nil otherwise.
	writer := func(id string) *core.Product {
		p, seen := products[id]
		if !seen {
			var loaded core.Product
			if e.Store.Get("product", id, &loaded) == nil && loaded.Writing() {
				p = &loaded
			}
			products[id] = p
		}
		return p
	}
	for _, in := range intakes {
		if ctx.Err() != nil {
			return
		}
		p := writer(in.ProductID)
		if p == nil && explicitWork(in) {
			// A person asked for this comment by a button of its own (ConcludeIntake).
			var loaded core.Product
			if e.Store.Get("product", in.ProductID, &loaded) == nil && loaded.Provider == "azure" {
				p = &loaded
			}
		}
		// Off, nothing is written; what is pending waits for the write back to be on again.
		if p == nil || !cardWork(in) || (in.Write != nil && !in.Write.Due(now)) {
			continue
		}
		e.writeCard(ctx, in.ID, *p)
	}
	demands, err := store.List[core.Demand](e.Store, "demand")
	if err != nil {
		slog.Warn("vínculo de PR com card: demandas não lidas", "erro", err)
		return
	}
	for _, d := range demands {
		if ctx.Err() != nil {
			return
		}
		if l := d.CardLink; l != nil && !l.Linked() && l.Due(now) {
			e.linkCard(ctx, d.ID)
		}
		// The move of the card to the place of the moment the demand reached (decision 112,
		// cardmove.go): like the link, it does not depend on the write back of the triage. A
		// cancelled demand no longer moves its card: the card may be back in the triage.
		if m := d.CardMove; m.Pending() && m.Due(now) && d.Status != "cancelled" {
			e.moveCard(ctx, d.ID)
		}
		// The refinement is written while the write back of the product is on (refine.go), and never
		// for a cancelled demand: its card may be back in the triage (reopen.go).
		if r := d.CardRefinement; r.Pending() && r.Due(now) && d.Status != "cancelled" {
			if p := writer(d.ProductID); p != nil {
				e.refineCard(ctx, d.ID, *p)
			}
		}
		// The human check of a demand delivered with criteria accepted without verification
		// (unverifiable.go), while the write back of the product is on.
		if c := d.CardCheck; c.Pending() && c.Due(now) && d.Status != "cancelled" {
			if p := writer(d.ProductID); p != nil {
				e.checkCard(ctx, d.ID, "", *p)
			}
		}
		// The same write carries the give-up of the demand and its reopening (giveup.go), in order.
		for _, c := range d.CardNotes {
			if c.Pending() && c.Due(now) && d.Status != "cancelled" {
				p := writer(d.ProductID)
				if p == nil && c.Explicit {
					// The note of a refusal of the analysis (decision 117, refusal.go): the option of the
					// product asked for it, whatever the write back of its triage.
					var loaded core.Product
					if e.Store.Get("product", d.ProductID, &loaded) == nil && loaded.Provider == "azure" {
						p = &loaded
					}
				}
				if p != nil {
					e.checkCard(ctx, d.ID, c.ID, *p)
				}
			}
		}
	}
}

// orderWanted is the value of the order of the backlog the card of in should hold, and whether
// it must be written: a card with a score whose order the Praxis did not write yet, or wrote for
// another score, and that no person moved. A card a person imported (decision 116) is never
// ordered: the order is of the board the filter of the product selects, and the imported card may
// be of another board, where the score of this product would move it among cards it never met.
func orderWanted(in core.Intake) (float64, bool) {
	if in.Triage == nil || in.Imported != nil {
		return 0, false
	}
	value := core.OrderValue(in.Triage.Score)
	if w := in.Write; w != nil && w.Order != nil {
		if w.Order.Moved || (w.Order.Written != nil && core.SameOrder(*w.Order.Written, value)) {
			return value, false
		}
	}
	return value, true
}

// cardWork reports whether something is still to be written in the card of in.
func cardWork(in core.Intake) bool {
	_, order := orderWanted(in)
	return order || in.Write.DecisionPending()
}

// explicitWork reports whether a person asked for a write of a decision still pending, whatever the
// write back of the product says.
func explicitWork(in core.Intake) bool {
	return in.Write != nil && in.Write.Explicit && in.Write.DecisionPending()
}

// knownOrderField is the field of the order of the backlog of p without asking the provider: the
// one of the registration, or the one found before. The caller holds mu.
func (e *Engine) knownOrderField(p core.Product) string {
	if p.Triage == nil {
		return ""
	}
	if p.Triage.OrderField != "" {
		return p.Triage.OrderField
	}
	return e.orderFields[p.ID+"\x00"+p.Triage.Filter]
}

// orderField is the field of the order of the backlog of p, asked of the process of the team of
// the board once per filter.
func (e *Engine) orderField(ctx context.Context, p core.Product, token string) (string, error) {
	e.mu.Lock()
	field := e.knownOrderField(p)
	e.mu.Unlock()
	if field != "" {
		return field, nil
	}
	field, err := e.Writer.OrderField(ctx, p, token, p.Triage.Filter)
	if err != nil {
		return "", err
	}
	e.mu.Lock()
	e.orderFields[p.ID+"\x00"+p.Triage.Filter] = field
	e.mu.Unlock()
	return field, nil
}

// updateIntake changes a card in triage as it is now, under mu.
func (e *Engine) updateIntake(id string, change func(*core.Intake)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var in core.Intake
	if e.Store.Get("intake", id, &in) != nil {
		return
	}
	if in.Write == nil {
		in.Write = &core.CardWrite{}
	}
	change(&in)
	if err := e.Store.Put("intake", id, in); err != nil {
		slog.Error("persistência da escrita no card", "id", id, "erro", err)
	}
}

// followRev keeps, as the revision of the card the triage knows, the one after a write of the
// Praxis, when the write read the revision the triage knew: the next capture does not read the
// card again only because the Praxis wrote in it. A card someone else changed keeps the old
// revision and is read again.
func followRev(in *core.Intake, revs forge.CardRevs) {
	if revs.Wrote > revs.Read && in.Card.Rev == revs.Read {
		in.Card.Rev = revs.Wrote
	}
}

// writeCard writes what is due in the card of one intake: the comment and the tags of the
// decision, then the order. Each write is recorded as soon as the provider confirms it, so a
// failure in the middle repeats only what is left. The capture of the board waits (captureMu):
// it never reads a card halfway through a write of the Praxis.
func (e *Engine) writeCard(ctx context.Context, id string, p core.Product) {
	e.captureMu.Lock()
	defer e.captureMu.Unlock()
	e.mu.Lock()
	var in core.Intake
	err := e.Store.Get("intake", id, &in)
	e.mu.Unlock()
	if err != nil || !cardWork(in) || !p.Writing() && !explicitWork(in) {
		return
	}
	token, secrets := "", []string(nil)
	if p.CredentialID == "" {
		err = errors.New("o produto não tem credencial cadastrada: o token do Azure DevOps fica no cadastro do produto")
	} else if token, err = e.Vault.Get(p.CredentialID); err != nil {
		err = errors.New("não foi possível ler a credencial do produto")
	}
	secrets = security.CredentialValues(token)
	if err == nil {
		err = e.writeDecision(ctx, in, p, token)
	}
	if err == nil && p.Writing() {
		err = e.writeOrder(ctx, in, p, token)
	}
	if err != nil && ctx.Err() != nil && !errors.Is(err, forge.ErrNoWritePermission) {
		// The controller is stopping or the pass ran out of time: nothing failed.
		return
	}
	now := time.Now()
	e.updateIntake(id, func(in *core.Intake) {
		if err == nil {
			in.Write.Worked(now)
			return
		}
		message := security.Redact(err.Error(), secrets...)
		if in.Write.Error != message {
			e.Store.Event(in.ID, "card_write_failed", fmt.Sprintf("A escrita no card %d do Azure DevOps falhou: %s Nova tentativa automática em seguida.", in.Card.ID, sentence(message)))
		}
		in.Write.Failed(message, now)
	})
}

// writeDecision writes the comment and the tags of the latest decision that are still pending.
func (e *Engine) writeDecision(ctx context.Context, in core.Intake, p core.Product, token string) error {
	w := in.Write
	if !w.DecisionPending() {
		return nil
	}
	if c := w.Comment; c != nil && c.WrittenAt == "" {
		// An answer lost on the way makes the next attempt look for the comment first.
		e.updateIntake(in.ID, func(in *core.Intake) {
			if in.Write.Comment != nil && in.Write.Comment.Mark == c.Mark {
				in.Write.Comment.Sent = true
			}
		})
		if err := e.Writer.CommentCard(ctx, p, token, in.Card.Project, in.Card.ID, c.Text, c.Mark, c.Sent); err != nil {
			return fmt.Errorf("comentário: %w", err)
		}
		e.updateIntake(in.ID, func(in *core.Intake) {
			if in.Write.Comment != nil && in.Write.Comment.Mark == c.Mark {
				in.Write.Comment.WrittenAt = core.Now()
			}
			e.Store.Event(in.ID, "card_commented", fmt.Sprintf("Comentário da decisão escrito no card %d do Azure DevOps.", in.Card.ID))
		})
	}
	for _, t := range w.Tags {
		if t.WrittenAt != "" {
			continue
		}
		revs, err := e.Writer.TagCard(ctx, p, token, in.Card.ID, t.Name)
		if err != nil {
			return fmt.Errorf("tag %s: %w", t.Name, err)
		}
		e.updateIntake(in.ID, func(in *core.Intake) {
			for i := range in.Write.Tags {
				if in.Write.Tags[i].Name == t.Name && in.Write.Tags[i].WrittenAt == "" {
					in.Write.Tags[i].WrittenAt = core.Now()
				}
			}
			followRev(in, revs)
			e.Store.Event(in.ID, "card_tagged", fmt.Sprintf("Tag %s escrita no card %d do Azure DevOps.", t.Name, in.Card.ID))
		})
	}
	return nil
}

// writeOrder writes the order of the backlog of the card for its score, unless a person moved it.
func (e *Engine) writeOrder(ctx context.Context, in core.Intake, p core.Product, token string) error {
	value, needed := orderWanted(in)
	if !needed {
		return nil
	}
	field, err := e.orderField(ctx, p, token)
	if err != nil {
		return err
	}
	var expect *float64
	if o := in.Write; o != nil && o.Order != nil && o.Order.Field == field {
		expect = o.Order.Written
	}
	revs, found, moved, err := e.Writer.OrderCard(ctx, p, token, in.Card.ID, field, value, expect)
	if err != nil {
		return fmt.Errorf("ordem do backlog (%s): %w", field, err)
	}
	now := core.Now()
	e.updateIntake(in.ID, func(in *core.Intake) {
		if in.Write.Order == nil {
			in.Write.Order = &core.CardOrder{}
		}
		o := in.Write.Order
		if moved {
			o.Moved, o.MovedAt, o.Found = true, now, found
			in.Card.Order = found
			e.Store.Event(in.ID, "card_order_moved", fmt.Sprintf("A ordem do card %d no quadro já não é a que o Praxis gravou: uma pessoa o moveu. O Praxis não mexe mais na ordem dele.", in.Card.ID))
			return
		}
		o.Field, o.Written, o.WrittenAt = field, &value, now
		in.Card.Order = &value
		followRev(in, revs)
		e.Store.Event(in.ID, "card_ordered", fmt.Sprintf("Ordem do backlog gravada no card %d pelo score %s: %s = %s.", in.Card.ID, scoreText(in.Triage.Score), field, strconv.FormatFloat(value, 'f', -1, 64)))
	})
	return nil
}

// orderSeen records, in the capture, the value of the order of the backlog the card holds; a
// value that is not the one the Praxis wrote means a person moved the card. The caller holds mu.
func (e *Engine) orderSeen(in *core.Intake, field string) {
	o := in.Write
	if o == nil || o.Order == nil || o.Order.Moved || o.Order.Written == nil || o.Order.Field != field || in.Card.Order == nil {
		return
	}
	if !core.SameOrder(*in.Card.Order, *o.Order.Written) {
		o.Order.Moved, o.Order.MovedAt, o.Order.Found = true, core.Now(), in.Card.Order
		e.Store.Event(in.ID, "card_order_moved", fmt.Sprintf("A ordem do card %d no quadro já não é a que o Praxis gravou: uma pessoa o moveu. O Praxis não mexe mais na ordem dele.", in.Card.ID))
	}
}

// decisionMark is the last line of the comment of a decision: it finds the comment among the
// ones of the card.
func decisionMark(in core.Intake) string {
	return "Praxis 2 · triagem " + in.ID + "." + strconv.FormatInt(time.Now().UnixMilli(), 36)
}

// decisionWrite records, in a card decided while the write back of p is on, the comment and the
// tags to write. A decision taken with it off is never written later. The caller holds mu.
func (e *Engine) decisionWrite(in *core.Intake, p core.Product, comment string, tags ...string) {
	if p.Writing() {
		e.writeLater(in, comment, tags...)
	}
}

// writeLater is decisionWrite without asking whether the write back of the product is on.
func (e *Engine) writeLater(in *core.Intake, comment string, tags ...string) {
	if in.Write == nil {
		in.Write = &core.CardWrite{}
	}
	in.Write.Explicit = false
	in.Write.Comment = &core.CardComment{Text: comment, Mark: decisionMark(*in)}
	in.Write.Tags = nil
	for _, t := range tags {
		in.Write.Tags = append(in.Write.Tags, core.CardTag{Name: t})
	}
	in.Write.Retry = core.Retry{}
	// The next round writes it, without waiting for the next look.
	e.writeChecked = time.Time{}
}

// dropDecisionWrite forgets what a decision undone by a human still had to write in the card. It
// says whether there was something.
func dropDecisionWrite(in *core.Intake) bool {
	w := in.Write
	if !w.DecisionPending() {
		return false
	}
	if w.Comment != nil && w.Comment.WrittenAt == "" {
		w.Comment = nil
	}
	kept := []core.CardTag{}
	for _, t := range w.Tags {
		if t.WrittenAt != "" {
			kept = append(kept, t)
		}
	}
	w.Tags, w.Retry = kept, core.Retry{}
	return true
}

// rejectionComment is the comment of a rejected card: who decided, why and, when the triage found
// one, the alternative the product already has.
func rejectionComment(in core.Intake, by, text string) string {
	b := fmt.Sprintf("Card rejeitado na triagem do Praxis 2 por %s.\nJustificativa: %s", by, text)
	if t := in.Triage; t != nil {
		if a := t.Alternative; a.Exists != core.AlternativeNo {
			b += fmt.Sprintf("\n\nAlternativa recomendada (%s): %s\nOnde fica: %s\nComo usar: %s", alternativeLabels[a.Exists], a.What, a.Where, a.How)
			if strings.TrimSpace(a.Gaps) != "" {
				b += "\nO que ela não atende: " + a.Gaps
			}
		}
		b += fmt.Sprintf("\n\nScore da triagem: %s de 100.", scoreText(t.Score))
	}
	return b
}

var alternativeLabels = map[string]string{core.AlternativePartial: "atende em parte", core.AlternativeYes: "já atende"}

// approvalComment is the short comment of an approved card: the score, the grade of each
// criterion and who approved.
func approvalComment(in core.Intake, d core.Demand, by, text string) string {
	b := fmt.Sprintf("Card aprovado na triagem do Praxis 2 por %s: virou a demanda %s do produto %s.", by, demandName(d), in.ProductName)
	if t := in.Triage; t != nil {
		grades := []string{}
		for _, g := range t.Grades {
			line := fmt.Sprintf("%s %d (peso %d%%", g.Name, g.Grade, g.Weight)
			if g.Inverse {
				line += ", invertido"
			}
			if g.Source == core.CriterionField {
				line += fmt.Sprintf(", campo %s = %s", g.Field, g.Value)
				if g.Defaulted {
					line += " (padrão)"
				}
			}
			grades = append(grades, line+")")
		}
		b += fmt.Sprintf("\nScore: %s de 100. Notas de 1 a 5: %s.", scoreText(t.Score), strings.Join(grades, "; "))
	} else {
		b += "\nAprovado sem triagem concluída: sem score."
	}
	if text != "" {
		b += "\nObservação: " + text
	}
	return b
}

// demandName names a demand in a comment: its ID (the number of the card) or its internal ID.
func demandName(d core.Demand) string {
	if d.Ref != "" {
		return d.Ref
	}
	return d.ID
}

// RetryCardWrite asks for the writes still pending in the card of an intake to be tried now.
func (e *Engine) RetryCardWrite(id, by string) (core.Intake, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var in core.Intake
	if err := e.Store.Get("intake", id, &in); err != nil {
		return in, ErrIntakeMissing
	}
	var p core.Product
	if e.Store.Get("product", in.ProductID, &p) != nil || !p.Writing() && !explicitWork(in) {
		return in, ErrWriteOff
	}
	if !cardWork(in) {
		return in, ErrNothingToWrite
	}
	if in.Write == nil {
		in.Write = &core.CardWrite{}
	}
	in.Write.NextAt = ""
	if err := e.Store.Put("intake", id, in); err != nil {
		return in, err
	}
	e.writeChecked = time.Time{}
	return in, e.Store.Event(id, "card_write_retry", "Nova tentativa de escrita no card do Azure DevOps pedida por "+by+".")
}

// cardLinkFor is the link to write when the PR of d opens: a demand of a card of Azure DevOps,
// whose repository is in the organization of the card. nil: there is nothing to link.
func cardLinkFor(d core.Demand) *core.CardLink {
	x := d.External
	if x == nil || x.Provider != "azure" || d.Product.Provider != "azure" || d.PRURL == "" || !sameOrg(x.Base, d.Product.ForgeURL) {
		return nil
	}
	return &core.CardLink{Card: x.ID, PRURL: d.PRURL}
}

func sameOrg(a, b string) bool {
	clean := func(s string) string { return strings.ToLower(strings.TrimRight(strings.TrimSpace(s), "/")) }
	return clean(a) != "" && clean(a) == clean(b)
}

// linkCard links the PR of a demand to its card.
func (e *Engine) linkCard(ctx context.Context, id string) {
	e.mu.Lock()
	var d core.Demand
	err := e.Store.Get("demand", id, &d)
	e.mu.Unlock()
	if err != nil || d.CardLink == nil || d.CardLink.Linked() {
		return
	}
	l := *d.CardLink
	token, err := e.Vault.Get(d.Product.CredentialID)
	if err != nil {
		err = errors.New("não foi possível ler a credencial do produto")
	} else {
		err = e.Writer.LinkPullRequest(ctx, d.Product, token, l.Card, l.PRURL)
	}
	if err != nil && ctx.Err() != nil && !errors.Is(err, forge.ErrNoWritePermission) {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.Store.Get("demand", id, &d) != nil || d.CardLink == nil || d.CardLink.PRURL != l.PRURL || d.CardLink.Linked() {
		return
	}
	now := time.Now()
	if err == nil {
		d.CardLink.Worked(now)
		d.CardLink.LinkedAt = core.Now()
		e.Store.Event(id, "card_linked", fmt.Sprintf("PR vinculado ao card %d do Azure DevOps: aparece na seção de desenvolvimento do card.", l.Card))
	} else {
		message := security.Redact(err.Error(), security.CredentialValues(token)...)
		if d.CardLink.Error != message {
			e.Store.Event(id, "card_link_failed", fmt.Sprintf("O PR está aberto, mas não foi vinculado ao card %d do Azure DevOps: %s Nova tentativa automática em seguida.", l.Card, sentence(message)))
		}
		d.CardLink.Failed(message, now)
	}
	if err := e.Store.Put("demand", id, d); err != nil {
		slog.Error("persistência do vínculo do PR com o card", "id", id, "erro", err)
	}
}

// sentence ends a message of the provider with a period, before the next sentence of an event.
func sentence(text string) string {
	text = strings.TrimSpace(text)
	if strings.HasSuffix(text, ".") || strings.HasSuffix(text, "!") || strings.HasSuffix(text, "?") {
		return text
	}
	return text + "."
}

// RetryCardLink asks for the link of the PR of a demand to its card to be tried now.
func (e *Engine) RetryCardLink(id, by string) (core.Demand, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if d.CardLink == nil || d.CardLink.Linked() {
		return d, ErrNoCardLink
	}
	d.CardLink.NextAt = ""
	if err := e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	e.writeChecked = time.Time{}
	return d, e.Store.Event(id, "card_link_retry", "Nova tentativa de vincular o PR ao card pedida por "+by+".")
}

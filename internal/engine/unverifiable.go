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
)

// Delivery with a reservation (core/unverifiable.go). A stage that declares acceptance criteria the
// platform cannot verify holds the demand in core.UnverifiablePending for a decision on each one;
// the decision sends the demand back to that stage, which gets the accepted ones in its prompt, and
// so do the stages after it. The gates still run and decide as always. A demand delivered with an
// accepted criterion carries the mark of a human check: in its PR/MR (forge), on every screen, in a
// notice of its own and, when the write back of its product is on, in its card.

var ErrNoUnverifiable = errors.New("a demanda não está aguardando decisão sobre critério não verificável")

// declareUnverifiable records the new criteria a stage declared (run r of account a) and holds the
// demand for a decision. Development that delivered code (already applied by the caller) keeps it.
// The caller saves.
func (e *Engine) declareUnverifiable(d *core.Demand, r core.Run, a core.Agent, list []core.Unverifiable, report core.Report) {
	added := core.DeclareUnverifiable(d, d.Stage, r.ID, a.ID, list)
	names := []string{}
	for _, it := range added {
		names = append(names, fmt.Sprintf("“%s” (falta %s)", strings.Join(strings.Fields(it.Criterion), " "), core.NeedNames[it.Needs]))
	}
	verdict := "parou"
	if report.Verdict == "passed" {
		verdict = "aprovou, mas listou critério que ninguém aceitou"
	}
	e.Store.Event(d.ID, "unverifiable_declared", fmt.Sprintf("A etapa de %s %s: declarou %d critério(s) que a plataforma não tem como verificar: %s. %s", stageLabels[d.Stage], verdict, len(added), strings.Join(names, "; "), report.Summary))
	d.Status, d.Error = core.UnverifiablePending, ""
	e.waitHuman(*d, core.UnverifiablePending, core.UnverifiableMessage(*d))
}

// DecideUnverifiable records the decisions on the criteria a stage declared it cannot verify (one
// per pending criterion, in order: core.UnverifiableAccept or core.UnverifiableInsist); text is
// required when one insists and goes to the stage. The demand goes back to the stage that declared.
func (e *Engine) DecideUnverifiable(id string, choices []string, text, by string) (core.Demand, error) {
	text, err := core.CleanDecisionText(text, false)
	if err != nil {
		return core.Demand{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if _, ok := e.active[id]; !ok && core.ContractWaiting(d) {
		// Under the contract (decision 99) the route answers its part; the demand waits for the rest.
		return e.contractPart(d, core.QuestionUnverifiable, choices, text, by)
	}
	if _, ok := e.active[id]; ok || d.Status != core.UnverifiablePending || !core.UnverifiableUndecided(d) {
		return d, ErrNoUnverifiable
	}
	message, err := core.DecideUnverifiable(&d, choices, text, by)
	if err != nil {
		return d, err
	}
	if s := d.Unverifiable.Stage; core.DeclaresUnverifiable(s) {
		d.Stage = s
	}
	d.Status, d.Error = "queued", ""
	d.UpdatedAt = core.Now()
	if err = e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	return d, e.Store.Event(id, "unverifiable_decided", message+" A demanda volta para a etapa de "+stageLabels[d.Stage]+".")
}

// humanCheck marks a demand delivered with accepted criteria (where: the PR/MR, or the branch it
// closed on): the mark, its event, its notice (instead of the one of an open PR/MR) and, when the
// write back of the product is on, the write of its card. It says whether the demand has the mark.
// The caller saves.
func (e *Engine) humanCheck(d *core.Demand, where string) bool {
	if !core.HumanCheck(*d) {
		return false
	}
	d.HumanCheck = true
	accepted := core.AcceptedUnverifiable(*d)
	names := []string{}
	for _, it := range accepted {
		names = append(names, "“"+strings.Join(strings.Fields(it.Criterion), " ")+"” (aceito por "+it.By+")")
	}
	// The criteria with a reservation (decision 95): not proved because of a problem older than the demand.
	reserved := core.ShownReservations(*d)
	for _, r := range reserved {
		names = append(names, r.Criterion+" (com ressalva por problema anterior à demanda, decidido sem uma pessoa)")
	}
	// The checks that failed whole on the base too (decision 96): they showed nothing about the demand.
	whole := core.WholeCovered(*d)
	for _, w := range whole {
		if w.Stalled {
			// The same failures of the same code again (decision 106): never said to be older than the demand.
			names = append(names, "verificação "+w.Check+" (reprovou de novo as mesmas falhas no mesmo código e seguiu com ressalva, decidido sem uma pessoa)")
			continue
		}
		names = append(names, "verificação "+w.Check+" (falha inteira também sem a demanda, decidido sem uma pessoa)")
	}
	message := fmt.Sprintf("%s. %s. Não verificado pela plataforma: %s.", core.HumanCheckMark, where, strings.Join(names, "; "))
	e.Store.Event(d.ID, "human_check", message)
	line := fmt.Sprintf("Não verificado pela plataforma: %d critério(s), a conferir por quem tem o que falta.", len(accepted)+len(reserved))
	if len(whole) > 0 {
		line = fmt.Sprintf("Não verificado pela plataforma: %d critério(s) e %d verificação(ões) reprovada(s) que seguiram com ressalva, a conferir por quem tem o que falta.", len(accepted)+len(reserved), len(whole))
	}
	e.noticeWith(*d, core.NoticeHumanCheck, where, line)
	e.queueCardCheck(d, where)
	return true
}

// queueCardCheck records the write of the human check to the card of d, when the write back of its
// product is on: the card of External or, without a link, the work item of the number in Ref of a
// product of Azure DevOps (found in the provider when written). Off, nothing is queued.
func (e *Engine) queueCardCheck(d *core.Demand, where string) {
	c := e.cardTarget(d, "")
	if c == nil {
		return
	}
	c.Tag = core.CardTag{Name: core.HumanCheckTag}
	c.Comment = core.CardComment{Text: core.HumanCheckText(*d, demandName(*d), where), Mark: "Praxis 2 · conferência humana " + d.ID}
	d.CardCheck = c
}

// cardNoteWords are the words of each write of CardCheck in the events (core.CardCheck.Kind): what it
// is, the verb of a write that did not happen, the comment, the failure and what holds meanwhile.
var cardNoteWords = map[string]struct{ what, notWritten, comment, failure, still string }{
	"":                    {"A marca de conferência humana", "não foi escrita", "Comentário de conferência humana", "da conferência humana", "A demanda segue marcada no Praxis e no PR/MR."},
	core.CardNoteGivenUp:  {"A marca de encerramento sem conclusão", "não foi escrita", "Comentário de encerramento sem conclusão", "do encerramento sem conclusão", "A demanda segue marcada no Praxis."},
	core.CardNoteReopened: {"O comentário de reabertura", "não foi escrito", "Comentário de reabertura", "da reabertura", "A reabertura segue registrada no Praxis."},
	core.CardNoteRefused:  {"A marca de recusa da análise", "não foi escrita", "Comentário de recusa da análise", "da recusa da análise", "A demanda segue marcada como recusada no Praxis."},
}

// cardTarget is the card a write of kind (core.CardCheck.Kind) of d goes to, when the write back of
// its product is on and its provider is Azure DevOps: the card of External or, without a link, the
// work item of the number in Ref (found in the provider when written). nil: nothing to write; an ID
// that is no number is recorded in an event.
func (e *Engine) cardTarget(d *core.Demand, kind string) *core.CardCheck {
	p := e.currentProduct(*d)
	if !p.Writing() || p.Provider != "azure" {
		return nil
	}
	c := &core.CardCheck{Kind: kind}
	if kind != "" {
		c.ID = core.ID()
	}
	switch x := d.External; {
	case x != nil && x.Provider == "azure" && sameOrg(x.Base, p.ForgeURL):
		c.Card, c.Project = x.ID, x.Project
	case x == nil:
		n, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(d.Ref), "#"))
		if err != nil || n <= 0 {
			e.Store.Event(d.ID, "card_check_skipped", fmt.Sprintf("%s %s em card: a demanda não veio de um card e o seu ID (%s) não é o número de um card do Azure DevOps.", cardNoteWords[kind].what, cardNoteWords[kind].notWritten, d.Ref))
			return nil
		}
		c.Card, c.Found = n, "ref"
	default:
		return nil
	}
	return c
}

// cardWrite is the write note of d: the human check (empty note) or one of CardNotes; nil when it is
// no longer there.
func cardWrite(d *core.Demand, note string) *core.CardCheck {
	if note == "" {
		return d.CardCheck
	}
	for i := range d.CardNotes {
		if d.CardNotes[i].ID == note {
			return &d.CardNotes[i]
		}
	}
	return nil
}

// dropCardWrite takes the write note out of d: its card was not found, nothing more is tried.
func dropCardWrite(d *core.Demand, note string) {
	if note == "" {
		d.CardCheck = nil
		return
	}
	for i := range d.CardNotes {
		if d.CardNotes[i].ID == note {
			d.CardNotes = append(d.CardNotes[:i], d.CardNotes[i+1:]...)
			return
		}
	}
}

// checkCard writes the write note of a demand in its card (the human check, or a note of its give-up
// or reopening): it finds the card by the number of the demand when there is no link (and checks it:
// found, with a type, in the project of the product), then writes the comment (looked for by its mark
// first) and the tag, when the write has one. A card that cannot be found is recorded in an event and
// the write ends there; any other failure is tried again.
func (e *Engine) checkCard(ctx context.Context, id, note string, p core.Product) {
	e.mu.Lock()
	var d core.Demand
	err := e.Store.Get("demand", id, &d)
	e.mu.Unlock()
	if err != nil || !cardWrite(&d, note).Pending() {
		return
	}
	c := *cardWrite(&d, note)
	words := cardNoteWords[c.Kind]
	token := ""
	if p.CredentialID == "" {
		err = errors.New("o produto não tem credencial cadastrada: o token do Azure DevOps fica no cadastro do produto")
	} else if token, err = e.Vault.Get(p.CredentialID); err != nil {
		err = errors.New("não foi possível ler a credencial do produto")
	}
	secrets := security.CredentialValues(token)
	if err == nil && c.Project == "" {
		var why string
		c.Project, why, err = e.findCard(ctx, p, token, c.Card)
		if err == nil && why != "" {
			e.updateCardWrite(id, note, func(d *core.Demand, _ *core.CardCheck) {
				e.Store.Event(id, "card_check_not_found", fmt.Sprintf("%s %s no card %d: %s %s", words.what, words.notWritten, c.Card, why, words.still))
				dropCardWrite(d, note)
			})
			return
		}
		if err == nil {
			e.updateCardWrite(id, note, func(_ *core.Demand, w *core.CardCheck) { w.Project = c.Project })
		}
	}
	if err == nil && c.Comment.WrittenAt == "" {
		e.updateCardWrite(id, note, func(_ *core.Demand, w *core.CardCheck) { w.Comment.Sent = true })
		if err = e.Writer.CommentCard(ctx, p, token, c.Project, c.Card, c.Comment.Text, c.Comment.Mark, c.Comment.Sent); err == nil {
			e.updateCardWrite(id, note, func(_ *core.Demand, w *core.CardCheck) {
				w.Comment.WrittenAt = core.Now()
				e.Store.Event(id, "card_commented", fmt.Sprintf("%s escrito no card %d do Azure DevOps.", words.comment, c.Card))
			})
		} else {
			err = fmt.Errorf("comentário: %w", err)
		}
	}
	if err == nil && c.Tag.Name != "" && c.Tag.WrittenAt == "" {
		if _, err = e.Writer.TagCard(ctx, p, token, c.Card, c.Tag.Name); err == nil {
			e.updateCardWrite(id, note, func(_ *core.Demand, w *core.CardCheck) {
				w.Tag.WrittenAt = core.Now()
				e.Store.Event(id, "card_tagged", fmt.Sprintf("Tag %s escrita no card %d do Azure DevOps.", c.Tag.Name, c.Card))
			})
		} else {
			err = fmt.Errorf("tag %s: %w", c.Tag.Name, err)
		}
	}
	if err != nil && ctx.Err() != nil && !errors.Is(err, forge.ErrNoWritePermission) {
		// The controller is stopping or the pass ran out of time: nothing failed.
		return
	}
	now := time.Now()
	e.updateCardWrite(id, note, func(_ *core.Demand, w *core.CardCheck) {
		if err == nil {
			w.Worked(now)
			return
		}
		message := security.Redact(err.Error(), secrets...)
		if w.Error != message {
			e.Store.Event(id, "card_write_failed", fmt.Sprintf("A escrita %s no card %d do Azure DevOps falhou: %s Nova tentativa automática em seguida.", words.failure, c.Card, sentence(message)))
		}
		w.Failed(message, now)
	})
}

// findCard reads the work item n of the product to write a note of a demand that has no link to its
// card: it must exist, have a type and be in the project of the product. why says why it is not the
// card of the demand (empty: it is); err is a failure to read, tried again.
func (e *Engine) findCard(ctx context.Context, p core.Product, token string, n int) (project, why string, err error) {
	if e.Cards == nil {
		return "", "", errors.New("a leitura de cards do Azure DevOps não está disponível")
	}
	_, own, err := forge.CardBase(p)
	if err != nil {
		return "", "", err
	}
	cards, err := e.Cards.CardDetails(ctx, p, token, []int{n})
	if err != nil {
		return "", "", err
	}
	card, ok := cards[n]
	switch {
	case !ok:
		return "", "o card não foi encontrado no Azure DevOps, ou o token do produto não tem acesso a ele.", nil
	case strings.TrimSpace(card.Title) == "" || strings.TrimSpace(card.Type) == "":
		return "", "o item encontrado não tem título nem tipo de card.", nil
	case !strings.EqualFold(strings.TrimSpace(card.Project), own):
		return "", fmt.Sprintf("o item %d é do projeto %s, e o produto é do projeto %s.", n, card.Project, own), nil
	}
	return card.Project, "", nil
}

// updateCardWrite changes the write note of a demand as it is now, under mu: nothing when it is gone.
func (e *Engine) updateCardWrite(id, note string, change func(*core.Demand, *core.CardCheck)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if e.Store.Get("demand", id, &d) != nil {
		return
	}
	w := cardWrite(&d, note)
	if w == nil {
		return
	}
	change(&d, w)
	if err := e.Store.Put("demand", id, d); err != nil {
		slog.Error("persistência da escrita no card", "id", id, "erro", err)
	}
}

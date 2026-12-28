package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/notify"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
)

// The two exits of a stop that no action of its situation solves (core/giveup.go;
// docs/COORDENADOR-ATIVO.md 3.6 and 3.7).
//
// Giving up (GiveUp) ends the demand without conclusion: status core.GivenUp, the branch published
// without a PR/MR when the demand has commits of its own (as Engine.close does), a report built from
// the ledger of its causes kept on the demand and written in its event, a notice of its own and, when
// the write back of the product is on, the tag and a comment on its card (the same write as the human
// check, CardNotes). The question, the held notice and the coordination of the stop close as when a
// person decides it (Decide). A person reopens it (Reopen) with a guidance: back to the stage and
// cycle where it stopped, and the count of its causes goes on.
//
// Asking a person (AskPerson) records the objective question of the coordinator on the question of
// the stop, which goes first wherever the stop is shown, and starts its ladder again; in a product
// without a responsible person the question goes to who manages the coordinator. Its answer in words
// (AnswerPerson) does not move the demand: it reopens the analysis of the stop, which reads it.

var (
	// ErrNotStopped: only a stopped demand is given up.
	ErrNotStopped = errors.New("só uma demanda parada (por falha, limite ou decisão pendente) pode ser encerrada sem conclusão")
	// ErrNotGivenUp: only a demand given up is reopened.
	ErrNotGivenUp = errors.New("a demanda não está encerrada sem conclusão: só uma demanda encerrada sem conclusão é reaberta")
	// ErrGivenUpReopen: a demand given up is not resumed nor paused: a person reopens it.
	ErrGivenUpReopen = errors.New("a demanda foi encerrada sem conclusão: reabra com uma orientação para ela voltar a andar")
	// ErrNotAsked: the question has no question of the coordinator to answer in words.
	ErrNotAsked = errors.New("esta parada não tem pergunta do coordenador para responder por texto: decida pelas opções da parada")
	// ErrAlreadyReplied: the question of the coordinator was answered already.
	ErrAlreadyReplied = errors.New("a pergunta do coordenador já foi respondida: a análise da parada já está com a resposta")
)

// giveUpCheck says whether the conditions of giving up hold on the stop of event stop of d, computed
// now from the ledger of its causes (attempts.go), with the attempts per cause of the product.
func (e *Engine) giveUpCheck(d core.Demand, stop int64) core.GiveUpCheck {
	s, attempts, ok := e.CauseOf(d.ID, stop)
	return core.GiveUpConditionsN(d, s, attempts, ok, e.attemptsOf(d))
}

// GiveUp ends the stopped demand id without conclusion, with text as the reason and what a person
// must do next. A person gives up any stop; the coordinator only when the conditions of giving up hold,
// checked again here, right before it acts. A failed publication of the branch is recorded in the
// report and does not undo the give-up.
func (e *Engine) GiveUp(ctx context.Context, id, text string, actor Actor) (core.Demand, error) {
	text, err := core.CleanGiveUpText(text)
	if err != nil {
		return core.Demand{}, err
	}
	e.mu.Lock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		e.mu.Unlock()
		return d, err
	}
	if _, ok := e.active[id]; ok {
		e.mu.Unlock()
		return d, errors.New("uma etapa está em execução: pause a demanda e encerre quando ela parar")
	}
	if !core.Stopped(d) {
		e.mu.Unlock()
		return d, ErrNotStopped
	}
	stop := e.currentStop(id)
	if actor.Kind == ActorCoordinator {
		if check := e.giveUpCheck(d, stop); !check.Allowed {
			e.mu.Unlock()
			return d, notAuthorized{check.Reason}
		}
	}
	r := core.GiveUpReport{By: actor.By(), ByKind: actor.Kind, At: core.Now(), Reason: text, Situation: core.Classify(d, "", nil),
		Status: d.Status, Stage: d.Stage, Iteration: d.Iteration, StopEventID: stop}
	if s, attempts, ok := e.CauseOf(id, stop); ok {
		r.Cause, r.Stops, r.Attempts = s.Print.Text, s.Occurrence, attempts
	}
	publish := d.Workspace != "" && d.CandidateSHA != "" && d.CandidateSHA != d.BaseSHA && !core.TestOnly(d)
	if publish {
		r.Branch, r.Commit = d.Branch, d.CandidateSHA
	}
	d.Status, d.Error, d.GivenUp = core.GivenUp, "", &r
	d.UpdatedAt = core.Now()
	err = e.Store.Put("demand", id, d)
	// A demand given up does not hold a machine while it waits for a person.
	if k, ok := e.Runner.(runner.Keeper); ok && err == nil {
		k.Release(id)
	}
	e.mu.Unlock()
	if err != nil {
		return d, err
	}
	// The push runs out of the engine lock (it is the network), inside the decision lock of the
	// demand: no other decision changes it meanwhile.
	if publish {
		token := ""
		if e.Vault != nil && d.Product.CredentialID != "" {
			token, _ = e.Vault.Get(d.Product.CredentialID)
		}
		if perr := e.Git.PushBranch(ctx, d, token); perr != nil {
			r.BranchError = security.Redact(perr.Error(), token)
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if d.GivenUp == nil || d.GivenUp.At != r.At {
		d.GivenUp = &r
	}
	d.GivenUp.BranchError = r.BranchError
	report := core.GiveUpText(d.Title, *d.GivenUp)
	if c := e.cardTarget(&d, core.CardNoteGivenUp); c != nil {
		c.Tag = core.CardTag{Name: core.GivenUpTag}
		c.Comment = core.CardComment{Text: core.GivenUpMark + ".\n" + report, Mark: "Praxis 2 · encerramento sem conclusão " + d.ID + " " + r.At}
		d.CardNotes = append(d.CardNotes, *c)
	}
	d.UpdatedAt = core.Now()
	if err := e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	e.Store.Event(id, "given_up", report)
	e.noticeWith(d, core.NoticeGivenUp, text, giveUpLine(*d.GivenUp))
	return d, nil
}

// giveUpLine is the line of a give-up under its reason in the notice: the cause and the branch.
func giveUpLine(r core.GiveUpReport) string {
	parts := []string{}
	if r.Cause != "" {
		parts = append(parts, fmt.Sprintf("Causa: %s (%d %s)", strings.TrimSuffix(r.Cause, "."), r.Stops, plural(r.Stops, "parada", "paradas")))
	}
	switch {
	case r.Branch != "" && r.BranchError == "":
		parts = append(parts, "Branch "+r.Branch+" publicada, sem PR/MR")
	case r.Branch != "":
		parts = append(parts, "A branch não foi publicada")
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, ". ") + "."
}

// Reopen puts a demand given up back in the queue, at the stage and the cycle where it stopped, with
// text as a guidance every later stage receives. Only a person reopens (core.ActReopen is of the class
// human). The mark leaves the screens; on the card, the tag stays and a comment says so.
func (e *Engine) Reopen(id, text, by string) (core.Demand, error) {
	text, err := core.CleanReopenText(text)
	if err != nil {
		return core.Demand{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if d.Status != core.GivenUp || d.GivenUp == nil {
		return d, ErrNotGivenUp
	}
	r := d.GivenUp
	now := core.Now()
	r.Reopened = &core.Reopening{By: by, At: now, Text: text}
	if r.Stage != "" {
		d.Stage, d.Iteration = r.Stage, r.Iteration
	}
	// The limit of cycles or the impasse that stopped it is decided by the guidance of the reopening.
	d.Status, d.Error, d.CycleLimit, d.Impasse = "queued", "", false, false
	if core.PrerequisitesOpen(d) {
		d.Status = core.PrerequisitesPending
		d.Prerequisites.State = "pending"
		d.Prerequisites.Revision++
	}
	// An explicit reopening re-evaluates the concrete scope at publication. It
	// does not carry a stale hold into a queue that cannot run, nor grant acceptance.
	d.ScopeHold = false
	d.HumanNotes = append(d.HumanNotes, core.HumanNote{By: by, At: now, Text: text})
	// The card of a refused demand hears of its reopening as it heard of the refusal (refusal.go).
	c := e.cardTarget(&d, core.CardNoteReopened)
	if r.Refusal != nil {
		c = e.refusalCard(&d, core.CardNoteReopened)
	}
	if c != nil {
		c.Comment = core.CardComment{Text: core.ReopenText(demandName(d), *r.Reopened, r.Tag()), Mark: "Praxis 2 · reabertura " + d.ID + " " + now}
		d.CardNotes = append(d.CardNotes, *c)
	}
	d.UpdatedAt = now
	if err := e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	if d.Status == core.PrerequisitesPending {
		e.waitHuman(d, core.PrerequisitesPending, core.PrerequisiteMessage(d))
	}
	if r.Refusal != nil {
		return d, e.Store.Event(id, "reopened", refusedReopenEvent(by, d, text))
	}
	return d, e.Store.Event(id, "reopened", fmt.Sprintf("%s reabriu a demanda encerrada sem conclusão, na etapa de %s, ciclo %d. Orientação: %s", by, stageName(d.Stage), d.Iteration, text))
}

// AskPerson records the objective question text of the coordinator (as recommended, applied by a
// person or by the coordinator under an authorization) on the question of the stop of the demand id
// and starts its ladder again from the first rung. A stop without a question (a product without a
// responsible person) gets one: to the backup when there is one, otherwise to who manages the
// coordinator, asked to define the responsible person of the product. The demand stays at its stop.
func (e *Engine) AskPerson(id, text string, actor Actor) (core.Demand, error) {
	text, err := core.CleanAskText(text)
	if err != nil {
		return core.Demand{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if _, ok := e.active[id]; ok || !core.Stopped(d) {
		return d, errors.New("só uma demanda parada recebe uma pergunta do coordenador")
	}
	stop := e.currentStop(id)
	if stop == 0 {
		return d, errors.New("a parada desta demanda não foi encontrada")
	}
	// One question per recurring cause (recurringask.go): the coordinator does not ask again what is
	// already asked at another demand of the cause; a person always may.
	if actor.Kind == ActorCoordinator {
		if why := e.recurringAskBlocked(d, stop); why != "" {
			return d, notAuthorized{core.Capitalize(why) + "."}
		}
	}
	people, err := e.Store.People()
	if err != nil {
		return d, err
	}
	p := e.currentProduct(d)
	now := questionClock()
	e.questionMu.Lock()
	defer e.questionMu.Unlock()
	q, ok := e.stopQuestion(d, stop)
	if !ok {
		q = e.personQuestion(d, p, stop, now)
	}
	q.Ask = &core.PersonQuestion{Text: text, By: actor.By(), At: stamp(now)}
	// The ladder starts again: everybody is reached anew, from the first rung.
	for i := range q.Ladder {
		q.Ladder[i].ReachedAt = ""
		q.Ladder[i].Due = stamp(now.Add(time.Duration(q.Ladder[i].AfterMin) * time.Minute))
	}
	q.Notified, q.Step, q.NextAt, q.Morning, q.WebhookSent, q.HoldUntil = []core.QuestionNotice{}, 0, "", false, false, ""
	e.climb(&q, now, d, p, people)
	if err := e.Store.Put(core.QuestionKind, q.ID, q); err != nil {
		return d, err
	}
	names := []string{}
	for _, n := range q.Notified {
		if n.Skipped == "" {
			names = append(names, n.Name)
		}
	}
	to := "ninguém está em horário de atendimento agora; a escada segue"
	if len(names) > 0 {
		to = "enviada a " + core.Names(names)
	}
	msg := fmt.Sprintf("%s fez uma pergunta a uma pessoa: “%s” (%s).", actor.By(), text, to)
	if q.NoOwner {
		msg += " " + noOwnerLine
	}
	e.Store.Event(id, "person_asked", msg)
	// The recurring cause of the stop keeps the question (recurringask.go).
	e.recurringAsked(d, q)
	return d, nil
}

// pushAskMax bounds the question of the coordinator in a push.
const pushAskMax = 200

// notifyClip is a text of a notification in one plain line, at most n characters.
func notifyClip(s string, n int) string { return notify.Clip(notify.Plain(s), n) }

// noOwnerLine asks who manages the coordinator to define the responsible person of a product.
const noOwnerLine = "Este produto não tem responsável cadastrado: a pergunta foi para quem administra o coordenador. Defina o responsável no cadastro do produto para as próximas perguntas irem direto a ele."

// stopQuestion is the latest question of the stop of event stop of d that is still open. Under
// questionMu.
func (e *Engine) stopQuestion(d core.Demand, stop int64) (core.QuestionDoc, bool) {
	list, err := e.Store.Questions(d.ID)
	if err != nil {
		return core.QuestionDoc{}, false
	}
	for i := len(list) - 1; i >= 0; i-- {
		if q := list[i]; q.Status == core.QuestionOpen && q.StopEventID == stop {
			return q, true
		}
	}
	return core.QuestionDoc{}, false
}

// personQuestion is a new question for the stop of event stop of d where none was opened (a product
// without a responsible person, questions.go): the backup first when the product has one, then who
// manages the coordinator; without a backup, who manages the coordinator at once. Under questionMu.
func (e *Engine) personQuestion(d core.Demand, p core.Product, stop int64, now time.Time) core.QuestionDoc {
	sit := core.Classify(d, "", nil)
	group := core.LadderGroup(sit)
	q := core.QuestionDoc{ID: core.ID(), DemandID: d.ID, ProductID: d.ProductID, Situation: sit, StopEventID: stop, StopKind: e.stopKind(d.ID, stop),
		Summary: core.QuestionSummary(d, sit), Group: group, Status: core.QuestionOpen, Notified: []core.QuestionNotice{}, CreatedAt: stamp(now)}
	if p.OwnerBackup != "" {
		times := core.LadderTimesOf(group, p.Ladder, LoadSettings(e.Store, core.DefaultSettings).Ladder)
		q.Ladder = []core.QuestionRung{{Role: core.RungBackup, Channel: core.LadderChannel(group, core.RungBackup, true), Due: stamp(now)}}
		if times.Admins > 0 {
			q.Ladder = append(q.Ladder, core.QuestionRung{AfterMin: times.Admins, Role: core.RungAdmins, Channel: core.LadderChannel(group, core.RungAdmins, false), Due: stamp(now.Add(time.Duration(times.Admins) * time.Minute))})
		}
		return q
	}
	q.NoOwner = true
	q.Ladder = []core.QuestionRung{{Role: core.RungAdmins, Channel: core.LadderChannel(group, core.RungAdmins, true), Due: stamp(now)}}
	return q
}

// stopKind is the kind of the stop event id of the demand ("" when not found).
func (e *Engine) stopKind(demandID string, id int64) string {
	for _, kind := range core.StopKinds {
		if n, _ := e.Store.LastEventID(demandID, kind); n == id {
			return kind
		}
	}
	return ""
}

// AnswerPerson records the answer in words of actor to the question of the coordinator of the open
// question qid. It does not decide the stop: the demand stays where it is, and the analysis of the stop
// opens again at once, within the ceilings of the coordinator, with the question and the answer in its
// input. Who answers: who manages the coordinator, who answers for the product or the demand, or a
// person the ladder reached.
func (e *Engine) AnswerPerson(qid, text string, actor Actor) (core.QuestionDoc, error) {
	var q core.QuestionDoc
	if e.Store.Get(core.QuestionKind, qid, &q) != nil {
		return q, ErrNoQuestion
	}
	text, err := core.CleanDecisionText(text, false)
	if err != nil {
		return q, err
	}
	if text == "" {
		return q, errors.New("escreva a resposta à pergunta do coordenador")
	}
	if !core.Contains(actor.Permissions, core.PermCoordinator) && !e.InProduct(q, actor.UserID) && !q.Reached(actor.UserID) {
		return q, ErrNotInLadder
	}
	unlock := e.deciding(q.DemandID)
	defer unlock()
	if actor.admit != nil {
		if err := actor.admit(); err != nil {
			return q, err
		}
	}
	e.questionMu.Lock()
	if e.Store.Get(core.QuestionKind, qid, &q) != nil {
		e.questionMu.Unlock()
		return q, ErrNoQuestion
	}
	var d core.Demand
	gone := e.Store.Get("demand", q.DemandID, &d) != nil
	switch {
	case q.Status != core.QuestionOpen || gone || !core.Stopped(d) || e.currentStop(d.ID) != q.StopEventID:
		e.questionMu.Unlock()
		return q, e.questionClosed(qid)
	case q.Ask == nil:
		e.questionMu.Unlock()
		return q, ErrNotAsked
	case q.Ask.Reply != "":
		e.questionMu.Unlock()
		return q, ErrAlreadyReplied
	}
	now := questionClock()
	q.Ask.Reply, q.Ask.RepliedBy, q.Ask.RepliedByID, q.Ask.RepliedAt = text, actor.Name, actor.UserID, stamp(now)
	if err := e.Store.Put(core.QuestionKind, q.ID, q); err != nil {
		e.questionMu.Unlock()
		return q, err
	}
	e.questionMu.Unlock()
	via := actor.Via
	if via == "" {
		via = core.ViaScreen
	}
	if eid, err := e.Store.EventID(q.DemandID, "person_answered", fmt.Sprintf("%s respondeu à pergunta do coordenador (“%s”): %s", actor.By(), q.Ask.Text, text)); err == nil {
		e.Store.MarkEvents(q.DemandID, eid-1, []string{"person_answered"}, actor.Name, via)
	}
	// The deadline of the wait counts again from the answer (waitdeadline.go).
	e.deadlineTouched(q.DemandID, q.StopEventID)
	// The analysis of the stop opens again with the answer (coordmodel.go, coordinator.go read it).
	switch e.openCoordination(d, q.StopKind, "", "", q.StopEventID, actor.Name) {
	case coordOpened:
	case coordOff:
		// The coordinator is off: the answer stays with the people of the stop.
	case coordDemandCeiling:
		e.Store.Event(q.DemandID, "coordination_skipped", "A resposta não reabriu a análise da parada: o teto de análises do coordenador por demanda por dia foi atingido. A decisão segue com as pessoas da parada.")
	case coordHourCeiling:
		e.Store.Event(q.DemandID, "coordination_skipped", "A resposta não reabriu a análise da parada: o teto de análises do coordenador por hora foi atingido. A decisão segue com as pessoas da parada.")
	case coordNoAccount:
		e.Store.Event(q.DemandID, "coordination_skipped", "A resposta não reabriu a análise da parada: nenhuma conta ativa tem o papel Coordenação e o modelo não está configurado.")
	default:
		slog.Warn("resposta à pergunta do coordenador: análise não reaberta", "demanda", q.DemandID)
	}
	// A question about a recurring cause: the answer is kept on its item and opens again the analysis of
	// the other demands that wait at the cause (recurringask.go).
	e.recurringAnswered(q, actor.Name)
	return q, nil
}

// personContext is the question of the coordinator of the stop of c and its answer, for the input of
// its analysis; empty without one.
func (e *Engine) personContext(c core.CoordinationDoc) string {
	list, err := e.Store.Questions(c.DemandID)
	if err != nil {
		return ""
	}
	for i := len(list) - 1; i >= 0; i-- {
		q := list[i]
		if q.StopEventID != c.StopEventID || q.Ask == nil {
			continue
		}
		var b strings.Builder
		b.WriteString("\nPERGUNTA A UMA PESSOA (feita nesta parada)\n")
		fmt.Fprintf(&b, "Pergunta (%s): %s\n", q.Ask.By, q.Ask.Text)
		if q.Ask.Reply != "" {
			fmt.Fprintf(&b, "Resposta de %s: %s\n", q.Ask.RepliedBy, q.Ask.Reply)
			b.WriteString("Use a resposta para decidir: não pergunte de novo o que ela já respondeu.\n")
		} else {
			b.WriteString("Ainda sem resposta.\n")
		}
		return b.String()
	}
	return ""
}

// coordinationContext is what the controller writes for the input of the analysis of the stop of c,
// whoever analyses it (an agent or the model): the history of its cause, the state of its ladder
// (ladder.go), whether giving up is possible and why, and the question to a person with its answer.
func (e *Engine) coordinationContext(c core.CoordinationDoc, d core.Demand) string {
	out := e.causeHistory(c) + e.recurringContext(c, d) + e.ladderContext(c, d)
	if c.Situation.Coordinated() && !c.Situation.HumanOnly() {
		check := e.giveUpCheck(d, c.StopEventID)
		out += "\nDESISTÊNCIA (give_up, condições conferidas pelo controlador)\n" + core.Capitalize(check.Reason) + ".\n"
	}
	return out + e.personContext(c)
}

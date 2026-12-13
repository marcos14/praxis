package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

// Questions of the stops (decision 41, phase 1.5; docs/COORDENADOR.md 8). In a product with an
// owner (core.Product.Owner) every stop that calls a person becomes a question (core.QuestionDoc):
// the responsible person for the demand, or for the product, gets it at once; when nobody answers,
// the ladder of the situation (core.LadderGroup) reaches the backup, the co-responsible people,
// the space of the product in the team chat (the notice of before, at its rung and never at the
// stop) and the administrators. Somebody away, out of the hours of attendance, with the product
// muted or without the permission of the decision is skipped at once, with the reason, and the next
// rung of people is reached at once. The state is in the store: a restart goes on where it was, and
// a rung already reached is never reached again.
//
// A person rung reaches its people "in the panel": the question becomes their turn (the board of
// each person) and enters their news; and on their devices, through Pusher (notify.Pusher in the
// controller; nil: the panel only). A person without a device counts as reached by the panel, and the
// ladder keeps its times.
//
// The first answer is the one that counts, whatever the way (the screen, the route of the question,
// later the notification and the chat): every decision of a demand goes through Decide, one at a
// time, and the first one that ends the stop closes the question with who answered, by which way and
// how long after. The stop that ends by another way closes it as expired.

// Pusher delivers a question to the devices of one person (the next part of the phase 1.5: Web
// Push). It returns how many devices received it. The engine calls it in the background, once per
// person and moment (the question, its update, its close), and never with the engine lock.
type Pusher interface {
	Push(ctx context.Context, m PushMessage) (devices int, err error)
}

// PushMessage is what may leave the network for a device: written here, by the server, with the
// product, the number of the card, the stop in a few words and the recommendation in one sentence;
// never an error, a log, the text of the card, a report or the name of an account.
type PushMessage struct {
	UserID     string
	QuestionID string
	// Tag is the id of the question: a later message (the update, the close) replaces the one on
	// the device instead of adding another.
	Tag   string
	Title string
	Body  string
	// ProductID lets several questions of one product open "Sua vez" of that product.
	ProductID string
	// URL opens the tab Agora of the demand.
	URL string
	// QuickAction is the action a button of the notification may take, only of the class safe
	// (core.RiskSafe); empty: the notification only opens the demand. QuickLabel names it.
	QuickAction string
	QuickLabel  string
	// Silent: an update of a question already delivered (the recommendation arrived), without a new
	// sound. Closed: the question was answered or ended; Body says by whom.
	Silent bool
	Closed bool
	// Morning: the summary of the morning of the person (morning.go), not a question.
	Morning bool
}

var (
	// questionClock is the clock of the ladders and questionEvery is between two looks at them.
	// Tests change both.
	questionClock = time.Now
	questionEvery = 5 * time.Second
	// pushTimeout bounds one delivery to the devices of a person.
	pushTimeout = 15 * time.Second
)

// AnsweredError: the question was answered before (the first answer is the one that counts).
type AnsweredError struct {
	By string
	At time.Time
}

func (a AnsweredError) Error() string {
	return fmt.Sprintf("Já respondida por %s às %s.", a.By, core.InZone(a.At).Format("15:04"))
}

var (
	// ErrNoQuestion: the question does not exist.
	ErrNoQuestion = errors.New("pergunta não encontrada")
	// ErrQuestionClosed: the stop of the question ended by another way.
	ErrQuestionClosed = errors.New("esta pergunta não está mais aberta: a parada terminou ou mudou; abra a demanda")
	// ErrNotInLadder: the route of the question is for the people of the product.
	ErrNotInLadder = errors.New("só quem responde por este produto (responsável, substituto ou corresponsável) ou quem administra o coordenador responde a pergunta por aqui; decida pela página da demanda")
	// ErrOnlySafeHere: a notification takes only an action of the class safe.
	ErrOnlySafeHere = errors.New("pela notificação só vão as ações seguras; esta pede o julgamento de quem decide: abra a demanda")
)

// stamp is a moment as the questions keep it.
func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// parseStamp reads a moment of a question; zero when unreadable.
func parseStamp(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// ask opens the question of a stop just recorded (event stop, of kind eventKind) in a product with
// an owner; noticeKind and reason are the notice of the stop, which the rung of the webhook sends.
// It supersedes the open question of the demand and reaches the first rung. False when the question
// could not be saved: the caller sends the notice as before.
func (e *Engine) ask(d core.Demand, eventKind, noticeKind, reason string, stop int64) bool {
	p := e.currentProduct(d)
	if p.Owner == "" {
		return false
	}
	people, err := e.Store.People()
	if err != nil {
		return false
	}
	now := questionClock()
	sit := core.Classify(d, "", nil)
	group := core.LadderGroup(sit)
	times := core.LadderTimesOf(group, p.Ladder, LoadSettings(e.Store, core.DefaultSettings).Ladder)
	q := core.QuestionDoc{ID: core.ID(), DemandID: d.ID, ProductID: d.ProductID, Situation: sit, StopEventID: stop, StopKind: eventKind,
		Summary: core.QuestionSummary(d, sit), Group: group, Status: core.QuestionOpen, Notified: []core.QuestionNotice{}, CreatedAt: stamp(now)}
	if noticeKind != "" {
		q.Notice = &core.HeldNotice{Kind: noticeKind, Reason: reason}
	}
	first := core.RungOwner
	if _, ok := people[d.Owner]; ok && d.Owner != p.Owner {
		first = core.RungCardOwner
	}
	q.Ladder = []core.QuestionRung{{Role: first, Channel: core.LadderChannel(group, first, true), Due: stamp(now)}}
	for _, r := range []struct {
		min  int
		role string
	}{{times.Backup, core.RungBackup}, {times.Coresponsible, core.RungCoresponsible}, {times.Webhook, core.RungWebhook}, {times.Admins, core.RungAdmins}} {
		if r.min > 0 {
			q.Ladder = append(q.Ladder, core.QuestionRung{AfterMin: r.min, Role: r.role, Channel: core.LadderChannel(group, r.role, false), Due: stamp(now.Add(time.Duration(r.min) * time.Minute))})
		}
	}
	// The push waits for the coordination of the same stop, NoticeHold at most, to carry its
	// recommendation; the panel does not wait.
	if open, err := e.Store.Coordinations(d.ID, core.CoordQueued, core.CoordRunning); err == nil {
		for _, c := range open {
			if c.StopEventID == stop {
				q.CoordinationID, q.HoldUntil = c.ID, stamp(now.Add(NoticeHold))
			}
		}
	}
	e.questionMu.Lock()
	defer e.questionMu.Unlock()
	if olds, err := e.Store.Questions(d.ID); err == nil {
		for _, old := range olds {
			if old.Status == core.QuestionOpen {
				old.Status, old.ClosedAt, old.HoldUntil = core.QuestionSuperseded, stamp(now), ""
				e.Store.Put(core.QuestionKind, old.ID, old)
				e.pushClosed(old, d, p, "A demanda parou de novo: veja a pergunta nova.")
			}
		}
	}
	if err := e.Store.Put(core.QuestionKind, q.ID, q); err != nil {
		slog.Error("pergunta não gravada", "demanda", d.ID, "erro", err)
		return false
	}
	e.climb(&q, now, d, p, people)
	if err := e.Store.Put(core.QuestionKind, q.ID, q); err != nil {
		slog.Error("persistência de pergunta", "id", q.ID, "erro", err)
	}
	return true
}

// questionTick, under the engine lock, closes the questions whose stop ended without an answer,
// sends the pushes that waited for the coordination and reaches the rungs whose time came.
func (e *Engine) questionTick() {
	now := questionClock()
	if !e.questionLooked.IsZero() && now.Sub(e.questionLooked) < questionEvery && !now.Before(e.questionLooked) {
		return
	}
	e.questionLooked = now
	defer e.roomReviewTick(now)
	list, err := e.Store.OpenQuestions()
	if err != nil || len(list) == 0 {
		return
	}
	people, err := e.Store.People()
	if err != nil {
		return
	}
	e.questionMu.Lock()
	defer e.questionMu.Unlock()
	for _, q := range list {
		if _, busy := e.active[q.DemandID]; busy || e.decidingNow[q.DemandID] > 0 {
			// The stage that stopped is still saving the demand, or a decision is running: the
			// next look sees how it ended.
			continue
		}
		var fresh core.QuestionDoc
		if e.Store.Get(core.QuestionKind, q.ID, &fresh) != nil || fresh.Status != core.QuestionOpen {
			continue
		}
		q = fresh
		var d core.Demand
		gone := e.Store.Get("demand", q.DemandID, &d) != nil
		p := e.currentProduct(d)
		if gone || !core.Stopped(d) || e.currentStop(d.ID) != q.StopEventID {
			e.expire(&q, now, d, p)
		} else {
			e.releaseHold(&q, now, d, p, false)
			e.climb(&q, now, d, p, people)
		}
		if err := e.Store.Put(core.QuestionKind, q.ID, q); err != nil {
			slog.Error("persistência de pergunta", "id", q.ID, "erro", err)
		}
	}
}

// climb reaches every rung of q whose time came, in order, and sets the next time. Under questionMu.
func (e *Engine) climb(q *core.QuestionDoc, now time.Time, d core.Demand, p core.Product, people map[string]store.Person) {
	for {
		i := -1
		for j, r := range q.Ladder {
			if r.ReachedAt == "" && !parseStamp(r.Due).After(now) {
				i = j
				break
			}
		}
		if i < 0 {
			break
		}
		if e.reach(q, i, now, d, p, people) == 0 && q.Ladder[i].Role != core.RungWebhook {
			// Nobody of this rung was notified: the next rung of people is reached now, without
			// waiting for its time. The webhook keeps its own.
			for j := i + 1; j < len(q.Ladder); j++ {
				if q.Ladder[j].ReachedAt == "" && q.Ladder[j].Role != core.RungWebhook {
					if parseStamp(q.Ladder[j].Due).After(now) {
						q.Ladder[j].Due = stamp(now)
					}
					break
				}
			}
		}
	}
	q.Step, q.NextAt = 0, ""
	next := time.Time{}
	for _, r := range q.Ladder {
		if r.ReachedAt != "" {
			q.Step++
			continue
		}
		if due := parseStamp(r.Due); next.IsZero() || due.Before(next) {
			next = due
		}
	}
	if !next.IsZero() {
		q.NextAt = stamp(next)
	}
	e.morning(q)
}

// morning marks q for the summary of the morning when every rung of people was reached and nobody
// was notified (all of them away, out of hours or with the product muted). Under questionMu.
func (e *Engine) morning(q *core.QuestionDoc) {
	if q.Morning {
		return
	}
	for _, r := range q.Ladder {
		if r.ReachedAt == "" && r.Role != core.RungWebhook {
			return
		}
	}
	for _, n := range q.Notified {
		if n.Skipped == "" {
			return
		}
	}
	q.Morning = true
	e.questionEvent(q.DemandID, "question_sent", fmt.Sprintf("Ninguém em horário de atendimento. A pergunta entra no resumo da manhã, às %s.", LoadSettings(e.Store, core.DefaultSettings).Morning()))
}

type rungPerson struct{ id, role string }

// rungPeople are the people a rung of q reaches, enabled, in order.
func (e *Engine) rungPeople(q *core.QuestionDoc, role string, d core.Demand, p core.Product, people map[string]store.Person) []rungPerson {
	out := []rungPerson{}
	add := func(id, role string) {
		if _, ok := people[id]; ok && id != "" {
			for _, o := range out {
				if o.id == id {
					return
				}
			}
			out = append(out, rungPerson{id, role})
		}
	}
	switch role {
	case core.RungCardOwner:
		add(d.Owner, core.RungCardOwner)
	case core.RungOwner:
		add(p.Owner, core.RungOwner)
	case core.RungBackup:
		// After the responsible person for the demand comes the one of the product, with the backup.
		if len(q.Ladder) > 0 && q.Ladder[0].Role == core.RungCardOwner {
			add(p.Owner, core.RungOwner)
		}
		add(p.OwnerBackup, core.RungBackup)
	case core.RungCoresponsible:
		subs, _ := e.Store.Subscriptions(p.ID, "")
		for _, s := range subs {
			if s.Level == core.SubCoresponsible && people[s.UserID].Can(core.PermCoresponsible) {
				add(s.UserID, core.RungCoresponsible)
			}
		}
	case core.RungAdmins:
		ids := []string{}
		for id, person := range people {
			if person.Can(core.PermCoordinator) {
				ids = append(ids, id)
			}
		}
		sort.Slice(ids, func(i, j int) bool { return people[ids[i]].Name < people[ids[j]].Name })
		for _, id := range ids {
			add(id, core.RungAdmins)
		}
	}
	return out
}

// reach reaches rung i of q: the notice of the webhook, or its people, each notified or skipped
// with the reason. It returns how many people were notified. Under questionMu.
func (e *Engine) reach(q *core.QuestionDoc, i int, now time.Time, d core.Demand, p core.Product, people map[string]store.Person) int {
	r := &q.Ladder[i]
	r.ReachedAt = stamp(now)
	if r.Role == core.RungWebhook {
		if q.Notice != nil && !q.WebhookSent {
			q.WebhookSent = true
			question := ""
			if q.Ask != nil && q.RoomID == "" {
				question = q.Ask.Text
			}
			line := q.NoticeLine
			if q.RoomID != "" && e.PublicURL != "" {
				line = "<" + strings.TrimRight(e.PublicURL, "/") + "/#/rooms/" + q.RoomID + "|Abrir a sala>"
			}
			e.noticeAsking(d, q.Notice.Kind, q.Notice.Reason, line, question)
			e.questionEvent(q.DemandID, "question_sent", fmt.Sprintf("Pergunta enviada ao espaço do produto no chat da equipe: ninguém respondeu em %s.", core.Elapsed(time.Duration(r.AfterMin)*time.Minute)))
		}
		return 0
	}
	perm := core.QuestionPerm(q.Situation)
	var notified, skipped []core.QuestionNotice
	for _, rp := range e.rungPeople(q, r.Role, d, p, people) {
		if q.Reached(rp.id) {
			continue
		}
		person := people[rp.id]
		n := core.QuestionNotice{UserID: rp.id, Name: person.Name, Step: i, Role: rp.role, At: stamp(now), Channel: r.Channel}
		if !person.Can(perm) {
			n.Skipped = noPermission
		} else if q.RoomID != "" && e.Store.RoomReviewCanReply(core.RoomReview{QuestionDoc: *q}, rp.id) != nil {
			n.Skipped = "sem participação ou responsabilidade atual nesta sala"
		} else if why := e.Store.Availability(rp.id).Unavailable(q.ProductID, now); why != "" {
			n.Skipped = why
		}
		if n.Skipped != "" {
			skipped = append(skipped, n)
		} else {
			if n.Channel == core.ChannelPush && !e.pushHeld(q, now) {
				n.Pushed = true
				e.push(pushMessage(*q, d, p, n.UserID, false, ""), q.ID)
			}
			notified = append(notified, n)
		}
		q.Notified = append(q.Notified, n)
	}
	if len(notified) == 0 && len(skipped) == 0 {
		return 0
	}
	e.questionEvent(q.DemandID, "question_sent", sentMessage(notified, skipped, r.Role))
	return len(notified)
}

// sentMessage is the event of one rung: who was notified and who was skipped, by name.
func sentMessage(notified, skipped []core.QuestionNotice, role string) string {
	var b strings.Builder
	if len(notified) > 0 {
		names := []string{}
		for _, n := range notified {
			names = append(names, n.Name)
		}
		fmt.Fprintf(&b, "Pergunta enviada a %s, %s.", core.Names(names), roleWords(notified, role))
	} else {
		fmt.Fprintf(&b, "Ninguém avisado no degrau de %s.", plural(len(skipped), core.RungNames[role], rolePlural[role]))
	}
	if len(skipped) > 0 {
		parts := []string{}
		for _, n := range skipped {
			parts = append(parts, n.Name+" ("+n.Skipped+")")
		}
		fmt.Fprintf(&b, " %s: %s.", plural(len(skipped), "Pulado", "Pulados"), core.Names(parts))
	}
	return b.String()
}

var rolePlural = map[string]string{
	core.RungCardOwner: "responsáveis pela demanda", core.RungOwner: "responsáveis pelo produto", core.RungBackup: "substitutos",
	core.RungCoresponsible: "corresponsáveis", core.RungAdmins: "administradores",
}

// roleWords names the role of the people notified at once: "responsável pelo produto",
// "corresponsáveis"; in the rung of the backup after a card owner, each one's.
func roleWords(list []core.QuestionNotice, role string) string {
	same := true
	for _, n := range list {
		same = same && n.Role == list[0].Role
	}
	if !same {
		parts := []string{}
		for _, n := range list {
			parts = append(parts, core.RungNames[n.Role])
		}
		return core.Names(parts)
	}
	return plural(len(list), core.RungNames[list[0].Role], rolePlural[list[0].Role])
}

// pushHeld reports whether the push of q still waits for its coordination.
func (e *Engine) pushHeld(q *core.QuestionDoc, now time.Time) bool {
	return q.HoldUntil != "" && parseStamp(q.HoldUntil).After(now)
}

// releaseHold sends the pushes that waited for the coordination, once it answered or failed
// (force) or NoticeHold passed: with the reason of the stop only when it did not answer in time.
// Under questionMu.
func (e *Engine) releaseHold(q *core.QuestionDoc, now time.Time, d core.Demand, p core.Product, force bool) {
	if q.HoldUntil == "" || (!force && e.pushHeld(q, now)) {
		return
	}
	q.HoldUntil = ""
	for i, n := range q.Notified {
		if n.Channel == core.ChannelPush && n.Skipped == "" && !n.Pushed {
			q.Notified[i].Pushed = true
			e.push(pushMessage(*q, d, p, n.UserID, false, ""), q.ID)
		}
	}
}

// questionCoordinated gives the open question of the stop of c the recommendation (c done) and
// sends the pushes that waited for it; a push already delivered gets an update without sound. line
// is the line of the recommendation in the notice of the webhook. Under the coordination locks.
func (e *Engine) questionCoordinated(c core.CoordinationDoc, line string) {
	e.questionMu.Lock()
	defer e.questionMu.Unlock()
	list, err := e.Store.Questions(c.DemandID)
	if err != nil {
		return
	}
	for _, q := range list {
		if q.Status != core.QuestionOpen || q.StopEventID != c.StopEventID {
			continue
		}
		var d core.Demand
		e.Store.Get("demand", q.DemandID, &d)
		p := e.currentProduct(d)
		if c.Status == core.CoordDone && c.Text != "" && c.Answer != nil {
			act := c.Answer.Recommendation.Action.Action
			q.Recommendation, q.Risk, q.NoticeLine = c.Text, core.RiskOf(act), line
			// Asking a person is safe, but its question is read on the demand before it goes.
			if core.RiskOf(act) == core.RiskSafe && !q.Situation.HumanOnly() && act != core.ActAskPerson {
				q.QuickAction = act
			}
			for _, n := range q.Notified {
				if n.Pushed && n.Skipped == "" {
					q.Updated = true
					e.push(pushMessage(q, d, p, n.UserID, true, ""), q.ID)
				}
			}
		}
		e.releaseHold(&q, questionClock(), d, p, true)
		if err := e.Store.Put(core.QuestionKind, q.ID, q); err != nil {
			slog.Error("persistência de pergunta", "id", q.ID, "erro", err)
		}
	}
}

// expire closes a question whose stop ended without an answer recorded on it. Under questionMu.
func (e *Engine) expire(q *core.QuestionDoc, now time.Time, d core.Demand, p core.Product) {
	q.Status, q.ClosedAt, q.HoldUntil = core.QuestionExpired, stamp(now), ""
	who := q.Holder().Name
	msg := "A pergunta foi encerrada: a parada terminou por outro caminho."
	if who != "" {
		msg = "A pergunta a " + who + " foi encerrada: a parada terminou por outro caminho."
	}
	e.questionEvent(q.DemandID, "question_expired", msg)
	e.pushClosed(*q, d, p, "A parada terminou.")
}

// openQuestion is the open question of the stop the demand is in now.
func (e *Engine) openQuestion(id string) (core.QuestionDoc, bool) {
	var d core.Demand
	if e.Store.Get("demand", id, &d) != nil || !core.Stopped(d) {
		return core.QuestionDoc{}, false
	}
	return e.CurrentQuestion(d)
}

// CurrentQuestion is the open question of the stop the demand is in now; false when there is none
// (a product without an owner, or a demand that is not stopped).
func (e *Engine) CurrentQuestion(d core.Demand) (core.QuestionDoc, bool) {
	if !core.Stopped(d) {
		return core.QuestionDoc{}, false
	}
	list, err := e.Store.Questions(d.ID)
	if err != nil {
		return core.QuestionDoc{}, false
	}
	stop := e.currentStop(d.ID)
	for i := len(list) - 1; i >= 0; i-- {
		if q := list[i]; q.Status == core.QuestionOpen && q.StopEventID == stop {
			return q, true
		}
	}
	return core.QuestionDoc{}, false
}

// deciding takes the lock of the decisions of the demand id and marks it for the tick; the
// function returned releases both.
func (e *Engine) deciding(id string) func() {
	e.questionMu.Lock()
	l := e.answerLocks[id]
	if l == nil {
		l = &sync.Mutex{}
		e.answerLocks[id] = l
	}
	e.questionMu.Unlock()
	l.Lock()
	e.questionMu.Lock()
	e.decidingNow[id]++
	e.questionMu.Unlock()
	return func() {
		e.questionMu.Lock()
		if e.decidingNow[id]--; e.decidingNow[id] <= 0 {
			delete(e.decidingNow, id)
		}
		e.questionMu.Unlock()
		l.Unlock()
	}
}

// questionClosed is why the question id can no longer be answered.
func (e *Engine) questionClosed(id string) error {
	var q core.QuestionDoc
	if e.Store.Get(core.QuestionKind, id, &q) != nil {
		return ErrNoQuestion
	}
	if q.Status == core.QuestionAnswered {
		return AnsweredError{By: q.AnsweredBy, At: parseStamp(q.AnsweredAt)}
	}
	return ErrQuestionClosed
}

// answeredMeanwhile is the answer of the latest question of the demand when it ended the stop a
// moment ago (another person decided first); nil otherwise.
func (e *Engine) answeredMeanwhile(id string) error {
	list, err := e.Store.Questions(id)
	if err != nil || len(list) == 0 {
		return nil
	}
	q := list[len(list)-1]
	if q.Status != core.QuestionAnswered || questionClock().Sub(parseStamp(q.AnsweredAt)) > time.Hour {
		return nil
	}
	return AnsweredError{By: q.AnsweredBy, At: parseStamp(q.AnsweredAt)}
}

// answered closes the question qid when the decision of actor (act) ended its stop: who answered,
// by which way, at which rung and how long after, with an event in names. A decision that leaves the
// demand at the stop (prioritize, refresh the sources) leaves the question open.
func (e *Engine) answered(qid string, actor Actor, act core.CoordAction) {
	e.questionMu.Lock()
	defer e.questionMu.Unlock()
	var q core.QuestionDoc
	if e.Store.Get(core.QuestionKind, qid, &q) != nil || q.Status != core.QuestionOpen {
		return
	}
	var d core.Demand
	if e.Store.Get("demand", q.DemandID, &d) == nil && core.Stopped(d) && e.currentStop(d.ID) == q.StopEventID {
		return
	}
	now := questionClock()
	via := actor.Via
	if via == "" {
		via = core.ViaScreen
	}
	elapsed := now.Sub(parseStamp(q.CreatedAt))
	if elapsed < 0 {
		elapsed = 0
	}
	holder := q.Holder()
	q.Status, q.ClosedAt, q.HoldUntil = core.QuestionAnswered, stamp(now), ""
	q.AnsweredBy, q.AnsweredByID, q.AnsweredVia, q.AnsweredAt, q.AnswerAction = actor.Name, actor.UserID, via, stamp(now), act.Action
	q.AnsweredStep, q.AnswerSeconds, q.AnsweredInLadder = q.Step, int64(elapsed/time.Second), q.Reached(actor.UserID)
	if err := e.Store.Put(core.QuestionKind, q.ID, q); err != nil {
		slog.Error("persistência de pergunta", "id", q.ID, "erro", err)
	}
	way := map[string]string{core.ViaNotification: " pela notificação", core.ViaChat: " pelo chat", core.ViaMCP: " por MCP"}[via]
	msg := fmt.Sprintf("%s respondeu%s em %s.", actor.Name, way, core.Elapsed(elapsed))
	closed := fmt.Sprintf("Respondida por %s às %s.", actor.Name, core.InZone(now).Format("15:04"))
	switch {
	case actor.Kind == ActorCoordinator && actor.Trust != nil:
		// The coordinator resolved it under the full trust of the product (trust.go): nobody answered.
		msg = fmt.Sprintf("Resolvida pelo coordenador, em confiança plena do produto (ligada por %s), %s depois da parada.", actor.Trust.SetBy, core.Elapsed(elapsed))
		closed = fmt.Sprintf("Resolvida pelo coordenador, em confiança plena do produto, às %s.", core.InZone(now).Format("15:04"))
	case actor.Kind == ActorCoordinator:
		// The coordinator resolved it under an authorization: nobody answered (phase 2).
		msg = fmt.Sprintf("Resolvida pelo coordenador, com autorização de %s, %s depois da parada.", actor.AuthorizedBy, core.Elapsed(elapsed))
		closed = fmt.Sprintf("Resolvida pelo coordenador, com autorização de %s, às %s.", actor.AuthorizedBy, core.InZone(now).Format("15:04"))
	case holder.UserID != "" && holder.UserID != actor.UserID:
		msg = fmt.Sprintf("%s respondeu%s no lugar de %s, %s depois.", actor.Name, way, holder.Name, core.Elapsed(elapsed))
	}
	if eid, err := e.Store.EventID(q.DemandID, "question_answered", msg); err == nil {
		e.Store.MarkEvents(q.DemandID, eid-1, []string{"question_answered"}, actor.Name, via)
	}
	p := e.currentProduct(d)
	e.pushClosed(q, d, p, closed)
}

// questionEvent writes an event of the ladder of a question.
func (e *Engine) questionEvent(demandID, kind, message string) {
	e.Store.Event(demandID, kind, message)
}

// pushClosed tells every person the question was pushed to that it is over (Body), replacing the
// notification on the device. Under questionMu.
func (e *Engine) pushClosed(q core.QuestionDoc, d core.Demand, p core.Product, body string) {
	for _, n := range q.Notified {
		if n.Pushed && n.Skipped == "" && n.UserID != q.AnsweredByID {
			if q.RoomID != "" && e.Store.RoomReviewCanReply(core.RoomReview{QuestionDoc: q}, n.UserID) != nil {
				continue
			}
			e.push(pushMessage(q, d, p, n.UserID, false, body), q.ID)
		}
	}
}

// pushMessage writes the message of a question for one person: closed, when not empty, is the end
// of it ("Respondida por Bruno às 14:07").
func pushMessage(q core.QuestionDoc, d core.Demand, p core.Product, userID string, silent bool, closed string) PushMessage {
	m := PushMessage{UserID: userID, QuestionID: q.ID, Tag: q.ID, Title: p.Name, ProductID: q.ProductID, URL: "/#/demands/" + q.DemandID, Silent: silent}
	if m.Title == "" {
		m.Title = d.Product.Name
	}
	m.Body = q.Summary + "."
	if q.RoomID != "" {
		m.URL = "/#/rooms/" + q.RoomID
	}
	if q.Ask != nil && q.RoomID == "" && closed == "" {
		// The question of the coordinator goes first (ask_person, giveup.go).
		m.Body = "Pergunta do coordenador: " + notifyClip(q.Ask.Text, pushAskMax) + " " + m.Body
		if q.NoOwner {
			m.Body += " Este produto não tem responsável: defina um no cadastro do produto."
		}
	}
	if closed != "" {
		m.Closed, m.Body = true, q.Summary+". "+closed
		return m
	}
	// A later rung says for whom it waited and that the person may answer (Praxis 2 DS, Notificacao).
	holder := q.Holder()
	later := holder.UserID != "" && holder.UserID != userID && holder.Skipped == ""
	if later {
		since := questionClock().Sub(parseStamp(holder.At))
		m.Body = fmt.Sprintf("Aguardando %s há %s. %s", holder.Name, core.Elapsed(max(since, 0)), m.Body)
	}
	if q.Recommendation != "" {
		m.Body += " Recomendação: " + lowerFirst(q.Recommendation) + "."
	}
	if later {
		m.Body += " Você pode responder."
	}
	if q.QuickAction != "" {
		m.QuickAction, m.QuickLabel = q.QuickAction, quickLabels[q.QuickAction]
	}
	return m
}

// quickLabels name the safe actions on the button of a notification.
var quickLabels = map[string]string{core.ActApplyLimits: "Aplicar limites", core.ActResume: "Retomar", core.ActRefreshSources: "Atualizar fontes", core.ActPause: "Pausar"}

// push delivers m in the background, outside every lock, and records on the question how many
// devices received it. After the shutdown began, nothing more is sent. Pusher nil: the panel only.
func (e *Engine) push(m PushMessage, qid string) {
	if e.Push == nil {
		return
	}
	e.noticeMu.Lock()
	defer e.noticeMu.Unlock()
	if e.noticeStop {
		return
	}
	e.noticeWG.Add(1)
	go func() {
		defer e.noticeWG.Done()
		ctx, cancel := context.WithTimeout(e.noticeCtx, pushTimeout)
		defer cancel()
		n, err := e.Push.Push(ctx, m)
		if err != nil {
			// A failure of the devices never stops the ladder: the person was reached by the panel.
			slog.Warn("pergunta não entregue aos aparelhos", "pergunta", qid, "erro", security.Redact(err.Error()))
			return
		}
		if m.Closed || m.Silent || m.Morning {
			return
		}
		e.PushDelivered(qid, m.UserID, n)
	}()
}

// PushDelivered records on the question qid how many devices of the person received it: at once, or
// later when it went with the next alert of the person (notify.Pusher.Delivered).
func (e *Engine) PushDelivered(qid, userID string, n int) {
	if n <= 0 || qid == "" {
		return
	}
	e.questionMu.Lock()
	defer e.questionMu.Unlock()
	var q core.QuestionDoc
	if e.Store.Get(core.QuestionKind, qid, &q) != nil {
		var review core.RoomReview
		if e.Store.Get(core.RoomReviewKind, qid, &review) == nil {
			for i := range review.Notified {
				if review.Notified[i].UserID == userID {
					review.Notified[i].Devices = n
				}
			}
			e.Store.Put(core.RoomReviewKind, review.ID, review)
		}
		return
	}
	for i := range q.Notified {
		if q.Notified[i].UserID == userID {
			q.Notified[i].Devices = n
		}
	}
	e.Store.Put(core.QuestionKind, q.ID, q)
}

// AnswerQuestion answers the question id with an action of the catalog (POST /questions/{id}/
// answer): the action's permission and a place in the product (owner, backup, co-responsible,
// responsible for the demand) or coordinator.manage; by a notification, only an action of the class
// safe. The first answer is the one that counts: a later one gets AnsweredError.
func (e *Engine) AnswerQuestion(ctx context.Context, id string, a Action, actor Actor) (core.Demand, error) {
	var q core.QuestionDoc
	if e.Store.Get(core.QuestionKind, id, &q) != nil {
		return core.Demand{}, ErrNoQuestion
	}
	if q.Status != core.QuestionOpen {
		return core.Demand{}, e.questionClosed(id)
	}
	a.Demand = q.DemandID
	if actor.Via == core.ViaNotification && core.RiskOf(a.Kind) != core.RiskSafe {
		return core.Demand{}, ErrOnlySafeHere
	}
	perm, ok := core.ActionPerm[a.Kind]
	if !ok {
		return core.Demand{}, ErrUnknownAction
	}
	if !core.Contains(actor.Permissions, perm) {
		return core.Demand{}, ErrForbidden
	}
	if !core.Contains(actor.Permissions, core.PermCoordinator) && !e.InProduct(q, actor.UserID) {
		return core.Demand{}, ErrNotInLadder
	}
	actor.Question = q.ID
	return e.Execute(ctx, a, actor)
}

// InProduct reports whether the user answers for the product of q: its owner or backup, a
// co-responsible person (with the permission), or the responsible person for the demand.
func (e *Engine) InProduct(q core.QuestionDoc, userID string) bool {
	return e.Store.InProduct(q, userID)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// SetDemandOwner changes the responsible person for the demand (empty: the owner of the product),
// with an event. The question already open keeps its ladder: the next stop follows the new owner.
func (e *Engine) SetDemandOwner(id, owner, by string) (core.Demand, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if d.Owner == owner {
		return d, nil
	}
	d.Owner, d.UpdatedAt = owner, core.Now()
	if err := e.Store.Put("demand", d.ID, d); err != nil {
		return d, err
	}
	msg := by + " deixou a demanda com o responsável pelo produto."
	if name := e.Store.UserName(owner); name != "" {
		msg = by + " passou a demanda para " + name + "."
	}
	e.Store.Event(d.ID, "owner", msg)
	return d, nil
}

// ClaimDemand makes the user the responsible person for a demand that has none: who releases a
// demand created on hold answers for it.
func (e *Engine) ClaimDemand(id, userID string) {
	if userID == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if e.Store.Get("demand", id, &d) != nil || d.Owner != "" {
		return
	}
	d.Owner = userID
	e.Store.Put("demand", d.ID, d)
}

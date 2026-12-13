package engine

import (
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// One question per recurring cause (docs/COORDENADOR.md 9.8). The item of a recurring cause keeps the
// question asked to a person about it (ask_person at a stop of one of its demands). While that question
// is open, the coordinator does not ask the same thing for another demand of the item: the ladder refuses
// the recommendation (ladderRefusal), AskPerson refuses the coordinator, and the analyses of the other
// demands read that they wait for the same answer. A person is never refused. When the person answers,
// the answer is kept on the item, goes into the input of every later analysis of its demands, and the
// analysis of the other demands that wait at the cause opens again (at most core.RecurringReopenMax per
// answer, the most recent stops first).

// recurringOpenAsk is the question of the item still open at now: not answered, asked at most
// core.RecurringAskOpen ago, and its question document still waits for the answer of that ask.
func (e *Engine) recurringOpenAsk(it core.RecurringCause, now time.Time) (core.RecurringQuestion, bool) {
	q := it.Question
	if q == nil || q.Reply != "" {
		return core.RecurringQuestion{}, false
	}
	if at := parseStamp(q.At); at.IsZero() || now.Sub(at) > core.RecurringAskOpen {
		return *q, false
	}
	var doc core.QuestionDoc
	if e.Store.Get(core.QuestionKind, q.QuestionID, &doc) != nil || doc.Status != core.QuestionOpen || doc.Ask == nil || doc.Ask.Reply != "" || doc.Ask.At != q.At {
		return *q, false
	}
	return *q, true
}

// recurringAskBlocked is why the coordinator may not ask a person at the stop of event stop of d (empty:
// it may): the recurring cause of the stop already has an open question at another demand.
func (e *Engine) recurringAskBlocked(d core.Demand, stop int64) string {
	it, ok := e.RecurringOf(d, stop)
	if !ok || !it.Active() {
		return ""
	}
	q, open := e.recurringOpenAsk(it, questionClock())
	if !open || q.DemandID == d.ID {
		return ""
	}
	return fmt.Sprintf("já há uma pergunta aberta a uma pessoa sobre esta causa recorrente, na demanda %s, desde %s: esta demanda espera a mesma resposta",
		q.DemandLabel(), core.ShortMoment(parseStamp(q.At)))
}

// recurringAskRefusal is the refusal of the ladder for an ask_person recommended while the recurring
// cause of the stop of c already has an open question at another demand; empty otherwise.
func (e *Engine) recurringAskRefusal(c core.CoordinationDoc, d core.Demand, a *core.CoordinationAnswer) string {
	if a == nil || a.Recommendation.Action.Action != core.ActAskPerson {
		return ""
	}
	return e.recurringAskBlocked(d, c.StopEventID)
}

// recurringAsked records on the item of the stop of q the question just asked (by, text). A question a
// person asks at another demand while the item already has one open does not take its place: the item
// keeps the first. Under any lock but registryMu and ledgerMu.
func (e *Engine) recurringAsked(d core.Demand, q core.QuestionDoc) {
	if q.Ask == nil {
		return
	}
	it, ok := e.RecurringOf(d, q.StopEventID)
	if !ok || !it.Active() {
		return
	}
	if open, ok := e.recurringOpenAsk(it, questionClock()); ok && open.DemandID != d.ID {
		return
	}
	e.registryMu.Lock()
	defer e.registryMu.Unlock()
	if e.Store.Get(core.RecurringKind, it.ID, &it) != nil || !it.Active() {
		return
	}
	it.Question = &core.RecurringQuestion{DemandID: d.ID, Ref: d.Ref, Title: d.Title, QuestionID: q.ID, StopEventID: q.StopEventID, Text: q.Ask.Text, By: q.Ask.By, At: q.Ask.At}
	e.saveRecurring(it)
}

// recurringAnswered records on its item the answer to the question q and opens again the analysis of
// the other demands of the item that wait at its cause: at most core.RecurringReopenMax, the most recent
// stops first, through the usual queue and ceilings; the rest keep the analysis they had and read the
// answer in their next one. Under the decision lock of the demand of q, without mu.
func (e *Engine) recurringAnswered(q core.QuestionDoc, by string) {
	if q.Ask == nil || q.Ask.Reply == "" {
		return
	}
	items, _ := e.Store.RecurringCauses(q.ProductID)
	var it core.RecurringCause
	found := false
	for _, x := range items {
		if x.Question != nil && x.Question.QuestionID == q.ID && x.Question.At == q.Ask.At {
			it, found = x, true
		}
	}
	if !found {
		return
	}
	// The other demands that still wait at a stop of this cause, the most recent stop first.
	type waiting struct {
		d    core.Demand
		stop int64
		at   string
	}
	list := []waiting{}
	for _, id := range it.Demands {
		if id == q.DemandID {
			continue
		}
		var d core.Demand
		if e.Store.Get("demand", id, &d) != nil || !core.Stopped(d) {
			continue
		}
		e.mu.Lock()
		_, busy := e.active[id]
		e.mu.Unlock()
		stop := e.currentStop(id)
		s, _, ok := e.CauseOf(id, stop)
		if busy || !ok || s.Print.Hash != it.Print {
			continue
		}
		list = append(list, waiting{d, stop, s.At})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].at > list[j].at })
	reopened, left := []string{}, []string{}
	for i, w := range list {
		if i >= core.RecurringReopenMax {
			left = append(left, w.d.ID)
			continue
		}
		if e.openCoordination(w.d, e.stopKind(w.d.ID, w.stop), "", "", w.stop, by) == coordOpened {
			reopened = append(reopened, w.d.ID)
		} else {
			left = append(left, w.d.ID)
		}
	}
	e.registryMu.Lock()
	if e.Store.Get(core.RecurringKind, it.ID, &it) == nil && it.Question != nil && it.Question.QuestionID == q.ID {
		it.Question.Reply, it.Question.RepliedBy, it.Question.RepliedAt = q.Ask.Reply, q.Ask.RepliedBy, q.Ask.RepliedAt
		it.Question.Reopened, it.Question.Left = reopened, left
		it.Answers = append(it.Answers, *it.Question)
		e.saveRecurring(it)
	}
	e.registryMu.Unlock()
	msg := fmt.Sprintf("%s respondeu à pergunta sobre a causa recorrente “%s” (“%s”): a resposta vale para as demandas dessa causa.", by, strings.TrimSuffix(it.Text, "."), q.Ask.Text)
	if len(reopened) > 0 {
		msg += fmt.Sprintf(" A análise de %s foi reaberta com ela.", count(len(reopened), "outra demanda", "outras demandas"))
	}
	if len(left) > 0 {
		msg += fmt.Sprintf(" %s ficou com a análise que tinha (no máximo %d por resposta, ou o teto do coordenador): a resposta vai na próxima análise.",
			core.Capitalize(count(len(left), "demanda", "demandas")), core.RecurringReopenMax)
	}
	e.Store.Event("", "recurring_cause", msg)
	slog.Info("resposta de causa recorrente", "causa", it.ID, "reabertas", len(reopened), "restantes", len(left))
}

// recurringWaiting is how many other demands of the recurring cause of the question q wait at a stop of
// that cause for its answer (zero when q is no open question of an item).
func (e *Engine) recurringWaiting(q core.QuestionDoc) int {
	if q.Ask == nil || q.Ask.Reply != "" {
		return 0
	}
	items, _ := e.Store.RecurringCauses(q.ProductID)
	for _, it := range items {
		if !it.Active() || it.Question == nil || it.Question.QuestionID != q.ID {
			continue
		}
		if _, open := e.recurringOpenAsk(it, questionClock()); !open {
			return 0
		}
		n := 0
		for _, id := range it.Demands {
			var d core.Demand
			if id == q.DemandID || e.Store.Get("demand", id, &d) != nil || !core.Stopped(d) {
				continue
			}
			if s, _, ok := e.CauseOf(id, e.currentStop(id)); ok && s.Print.Hash == it.Print {
				n++
			}
		}
		return n
	}
	return 0
}

// RecurringWaitingText says how many other demands of the same recurring cause wait for the answer to
// the question q; empty when none.
func (e *Engine) RecurringWaitingText(q core.QuestionDoc) string {
	n := e.recurringWaiting(q)
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("Mais %s da mesma causa recorrente %s esta resposta.", count(n, "demanda", "demandas"), plural(n, "espera", "esperam"))
}

// recurringAskContext is the question and the answers about the recurring cause it, for the input of the
// analysis of the stop of d.
func (e *Engine) recurringAskContext(it core.RecurringCause, d core.Demand) string {
	var b strings.Builder
	if q, open := e.recurringOpenAsk(it, questionClock()); open && q.DemandID != d.ID {
		fmt.Fprintf(&b, "Pergunta aberta a uma pessoa sobre esta causa, na demanda %s, desde %s, por %s: “%s”. Esta demanda espera a mesma resposta: não pergunte de novo (o controlador recusa ask_person enquanto ela estiver aberta); recomende none, ou outro caminho que não dependa dessa resposta.\n",
			q.DemandLabel(), core.ShortMoment(parseStamp(q.At)), q.By, q.Text)
	}
	answers := it.Answers
	if len(answers) > 3 {
		answers = answers[len(answers)-3:]
	}
	for _, a := range answers {
		fmt.Fprintf(&b, "Resposta de uma pessoa sobre esta causa (pergunta feita na demanda %s): “%s” — %s respondeu em %s: “%s”. Ela vale para esta demanda também.\n",
			a.DemandLabel(), a.Text, a.RepliedBy, core.ShortMoment(parseStamp(a.RepliedAt)), a.Reply)
	}
	return b.String()
}

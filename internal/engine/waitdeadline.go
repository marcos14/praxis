package engine

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// The deadline of a wait for a person (docs/COORDENADOR.md 9.10; core/waitdeadline.go). A product may
// set how many working days a stopped demand waits for a decision; zero, the default, turns it off. The
// deadline of a stop is a document (one per demand) with its moments: the notice at half, the notice one
// working day before the end, and the end, when the controller ends the demand without conclusion (the
// give-up of giveup.go, reversible by reopening it). The tick looks only at the moments that came
// (NextAt); a moment missed while the controller was down fires at the first look after the start, and
// the sweep creates the deadline of a stop that has none (a product that turned it on, a stop recorded
// before). A person who acts on the demand or answers its question starts the count again.

var (
	// deadlineClock is the clock of the deadlines; deadlineEvery, between two looks at the moments that
	// came; deadlineSweepEvery, between two sweeps of the stops without a deadline. Tests change them.
	deadlineClock      = time.Now
	deadlineEvery      = 30 * time.Second
	deadlineSweepEvery = 10 * time.Minute
)

// DeadlineActorName is who ends a demand at the deadline: a rule of the controller, not the coordinator.
const DeadlineActorName = "Praxis (prazo de espera)"

// ActorRule is the kind of the actor of a rule of the controller (the deadline of a wait).
const ActorRule = "rule"

// deadlineStop starts the deadline of the stop of event id of d when its product has one (and clears
// the deadline of an earlier stop otherwise). It may run under any lock but registryMu.
func (e *Engine) deadlineStop(d core.Demand, kind string, id int64) {
	if id == 0 || !core.Contains(core.StopKinds, kind) || !core.Stopped(d) {
		return
	}
	p := e.currentProduct(d)
	now := deadlineClock()
	e.registryMu.Lock()
	defer e.registryMu.Unlock()
	var w core.WaitDeadline
	had := e.Store.Get(core.WaitDeadlineKind, d.ID, &w) == nil
	// A demand with an open PR waits for its review, never for the deadline.
	if p.WaitDeadlineDays <= 0 || d.PRURL != "" {
		if had && w.Status == core.DeadlineActive {
			w.Status, w.Reason, w.UpdatedAt = core.DeadlineCleared, "o produto não tem prazo de espera", core.Now()
			if d.PRURL != "" {
				w.Reason = "a demanda tem um PR aberto"
			}
			e.Store.Put(core.WaitDeadlineKind, d.ID, w)
		}
		return
	}
	since := now
	if t := parseStamp(p.WaitDeadlineAt); t.After(since) {
		since = t
	}
	w = core.NewWaitDeadline(d.ID, d.ProductID, id, p.WaitDeadlineDays, since)
	if err := e.Store.Put(core.WaitDeadlineKind, d.ID, w); err != nil {
		slog.Error("prazo de espera não gravado", "demanda", d.ID, "erro", err)
	}
}

// deadlineTouched starts the count of the deadline of the stop of event stop of the demand id again: a
// person acted on it or answered its question, and it still waits at the same stop.
func (e *Engine) deadlineTouched(id string, stop int64) {
	var d core.Demand
	if e.Store.Get("demand", id, &d) != nil || !core.Stopped(d) || e.currentStop(id) != stop {
		return
	}
	e.registryMu.Lock()
	defer e.registryMu.Unlock()
	var w core.WaitDeadline
	if e.Store.Get(core.WaitDeadlineKind, id, &w) != nil || w.Status != core.DeadlineActive || w.StopEventID != stop {
		return
	}
	w.Restart(deadlineClock())
	w.Restarts++
	e.Store.Put(core.WaitDeadlineKind, id, w)
}

// WaitDeadlineOf is the deadline running for the stop of now of d; false without one.
func (e *Engine) WaitDeadlineOf(d core.Demand) (core.WaitDeadline, bool) {
	var w core.WaitDeadline
	if !core.Stopped(d) || e.Store.Get(core.WaitDeadlineKind, d.ID, &w) != nil || w.Status != core.DeadlineActive || w.StopEventID != e.currentStop(d.ID) {
		return w, false
	}
	return w, true
}

// WaitDeadlines are the deadlines running, by demand.
func (e *Engine) WaitDeadlines() map[string]core.WaitDeadline {
	out := map[string]core.WaitDeadline{}
	list, _ := e.Store.WaitDeadlines(core.DeadlineActive)
	for _, w := range list {
		out[w.DemandID] = w
	}
	return out
}

// WaitDeadlineSaved tells the engine that a product turned its deadline of a wait on, changed its number
// of days or turned it off: the next tick sweeps the deadlines (deadlineSweep), without waiting for the
// usual interval. A restart loses nothing: the first tick after the start always sweeps, and the sweep
// reads the product as saved.
func (e *Engine) WaitDeadlineSaved() {
	e.deadlineSaved.Store(true)
}

// deadlineTick, under mu, fires the moments of the deadlines that came: a notice at half and one working
// day before the end; at the end, the give-up, in the background (it takes the engine lock and the
// decision lock of the demand). Every so often, and at the next tick after a product changed its
// deadline, it also sweeps.
func (e *Engine) deadlineTick(ctx context.Context) {
	now := deadlineClock()
	saved := e.deadlineSaved.Swap(false)
	if !saved && now.Sub(e.deadlineLooked) < deadlineEvery {
		return
	}
	e.deadlineLooked = now
	if saved || now.Sub(e.deadlineSwept) >= deadlineSweepEvery {
		e.deadlineSwept = now
		e.deadlineSweep(now)
	}
	list, err := e.Store.WaitDeadlines(core.DeadlineActive)
	if err != nil {
		return
	}
	stamp := now.UTC().Format(time.RFC3339Nano)
	for _, w := range list {
		if w.NextAt == "" || w.NextAt > stamp {
			continue
		}
		e.deadlineMoment(ctx, w, now)
	}
}

// deadlineSweep makes the deadlines follow the products, under mu. A deadline running for a product that
// turned it off is cleared (nothing fires); one counted with another number of days is counted again from
// the same start (deadlineRecount). Then it creates the deadline of each stopped demand of a product with
// one that has none for its stop: the stop came before the product turned it on (the count starts at the
// later of the stop and that moment), or before the controller started.
func (e *Engine) deadlineSweep(now time.Time) {
	if list, err := e.Store.WaitDeadlines(core.DeadlineActive); err == nil {
		for _, w := range list {
			var d core.Demand
			if e.Store.Get("demand", w.DemandID, &d) != nil {
				continue // the look at its moment clears it
			}
			p := e.currentProduct(d)
			switch {
			case p.WaitDeadlineDays <= 0:
				e.deadlineClear(w, "o produto desligou o prazo de espera")
			case p.WaitDeadlineDays != w.Days:
				e.deadlineRecount(d, p, w, now)
			}
		}
	}
	for _, p := range e.listProducts() {
		if p.WaitDeadlineDays <= 0 {
			continue
		}
		demands, err := e.Store.ProductDemands(p.ID)
		if err != nil {
			continue
		}
		for _, d := range demands {
			if !core.Stopped(d) || d.PRURL != "" {
				continue
			}
			if _, busy := e.active[d.ID]; busy {
				continue
			}
			stop := e.currentStop(d.ID)
			if stop == 0 {
				continue
			}
			e.registryMu.Lock()
			var w core.WaitDeadline
			if e.Store.Get(core.WaitDeadlineKind, d.ID, &w) == nil && w.StopEventID == stop && w.Status != core.DeadlineCleared {
				e.registryMu.Unlock()
				continue
			}
			since := now
			if ev, ok := e.stopEvent(d.ID, stop); ok {
				if t := parseStamp(ev.CreatedAt); !t.IsZero() {
					since = t
				}
			}
			if t := parseStamp(p.WaitDeadlineAt); t.After(since) {
				since = t
			}
			w = core.NewWaitDeadline(d.ID, d.ProductID, stop, p.WaitDeadlineDays, since)
			e.Store.Put(core.WaitDeadlineKind, d.ID, w)
			e.registryMu.Unlock()
		}
	}
}

// stopEvent is the stop event id of the demand.
func (e *Engine) stopEvent(demandID string, id int64) (core.Event, bool) {
	list, err := e.Store.EventsBefore(demandID, id+1, "", 1)
	if err != nil || len(list) == 0 || list[0].ID != id {
		return core.Event{}, false
	}
	return list[0], true
}

// deadlineMoment fires the moment of w that came, after checking that it still holds: the demand waits
// at the same stop, with nothing running, no PR, and the product still has a deadline (another number of
// days counts the moments again from the same start). Under mu.
func (e *Engine) deadlineMoment(ctx context.Context, w core.WaitDeadline, now time.Time) {
	clear := func(reason string) { e.deadlineClear(w, reason) }
	var d core.Demand
	if e.Store.Get("demand", w.DemandID, &d) != nil {
		clear("a demanda não existe mais")
		return
	}
	if !core.Stopped(d) || d.PRURL != "" || e.currentStop(d.ID) != w.StopEventID {
		clear("a demanda saiu da parada")
		return
	}
	if _, busy := e.active[d.ID]; busy {
		return
	}
	p := e.currentProduct(d)
	if p.WaitDeadlineDays <= 0 {
		clear("o produto desligou o prazo de espera")
		return
	}
	if p.WaitDeadlineDays != w.Days {
		e.deadlineRecount(d, p, w, now)
		return
	}
	stamp := now.UTC().Format(time.RFC3339Nano)
	switch {
	case w.DueAt <= stamp:
		// The end: the give-up runs out of the engine lock.
		e.wg.Add(1)
		go func() {
			defer e.wg.Done()
			e.deadlineGiveUp(ctx, w)
		}()
	case !w.HalfSent && w.HalfAt <= stamp:
		w.HalfSent = true
		if w.BeforeAt != "" && w.BeforeAt <= stamp {
			// The controller was down past both: one notice says it.
			w.BeforeSent = true
		}
		e.deadlineNotice(d, p, w, now, "")
	case !w.BeforeSent && w.BeforeAt != "" && w.BeforeAt <= stamp:
		w.BeforeSent = true
		e.deadlineNotice(d, p, w, now, "")
	default:
		return
	}
	if w.DueAt <= stamp {
		return
	}
	e.registryMu.Lock()
	w.Next()
	w.UpdatedAt = core.Now()
	e.Store.Put(core.WaitDeadlineKind, w.DemandID, w)
	e.registryMu.Unlock()
}

// deadlineClear ends the deadline w running (the same stop, still active when read again) with reason;
// nothing fires for it any more.
func (e *Engine) deadlineClear(w core.WaitDeadline, reason string) {
	e.registryMu.Lock()
	defer e.registryMu.Unlock()
	var fresh core.WaitDeadline
	if e.Store.Get(core.WaitDeadlineKind, w.DemandID, &fresh) != nil || fresh.Status != core.DeadlineActive || fresh.StopEventID != w.StopEventID {
		return
	}
	fresh.Status, fresh.Reason, fresh.UpdatedAt = core.DeadlineCleared, reason, core.Now()
	e.Store.Put(core.WaitDeadlineKind, w.DemandID, fresh)
}

// deadlineRecount counts the deadline w of d again with the number of days of its product p, from the
// same start (core.WaitDeadline.Recount): the moments already past send no notice; when the new end is
// already past, the demand gets one working day and who answers for the product a notice that says so.
func (e *Engine) deadlineRecount(d core.Demand, p core.Product, w core.WaitDeadline, now time.Time) {
	e.registryMu.Lock()
	var fresh core.WaitDeadline
	if e.Store.Get(core.WaitDeadlineKind, w.DemandID, &fresh) != nil || fresh.Status != core.DeadlineActive || fresh.StopEventID != w.StopEventID || fresh.Days == p.WaitDeadlineDays {
		e.registryMu.Unlock()
		return
	}
	before := fresh.Days
	grace := fresh.Recount(p.WaitDeadlineDays, now)
	err := e.Store.Put(core.WaitDeadlineKind, w.DemandID, fresh)
	e.registryMu.Unlock()
	if err != nil {
		slog.Error("prazo de espera não recontado", "demanda", d.ID, "erro", err)
		return
	}
	if grace {
		e.deadlineNotice(d, p, fresh, now, fmt.Sprintf("o prazo do produto mudou de %d para %d %s e a espera desta demanda já passou do novo fim: em vez de ser encerrada agora, ela ganhou um dia útil.",
			before, fresh.Days, plural(fresh.Days, "dia útil", "dias úteis")))
	}
}

// awaited is what the stop of d waits for, in a few words: the question of the coordinator to a
// person, the recommendation of its analysis, or the stop itself.
func (e *Engine) awaited(d core.Demand) string {
	if q, ok := e.openQuestion(d.ID); ok {
		if q.Ask != nil && q.Ask.Reply == "" {
			return "a resposta à pergunta “" + q.Ask.Text + "”"
		}
		if q.Recommendation != "" {
			return "a decisão da parada (" + strings.TrimSuffix(q.Summary, ".") + "); recomendação do coordenador: " + lowerFirst(q.Recommendation)
		}
		if q.Summary != "" {
			return "a decisão da parada (" + strings.TrimSuffix(q.Summary, ".") + ")"
		}
	}
	if c, ok := e.CurrentCoordination(d); ok && c.Text != "" {
		return "a decisão da parada; recomendação do coordenador: " + lowerFirst(c.Text)
	}
	sit := core.Classify(d, "", nil)
	if name := core.SituationNames[sit]; name != "" {
		return "a decisão da parada (" + strings.ToLower(name) + ")"
	}
	return "a decisão da parada"
}

// deadlineNotice tells who answers for the product (the owner and the backup; without them, who manages
// the coordinator) when the demand will be ended and what it waits for: an event of the demand and a push.
// lead, when given, comes first in the event (why this notice goes).
func (e *Engine) deadlineNotice(d core.Demand, p core.Product, w core.WaitDeadline, now time.Time, lead string) {
	due := parseStamp(w.DueAt)
	what := e.awaited(d)
	msg := fmt.Sprintf("Prazo de espera: a demanda espera uma pessoa desde %s. Será encerrada sem conclusão em %s se ninguém decidir (prazo de %d %s do produto). Espera: %s.",
		core.ShortMoment(parseStamp(w.Since)), core.ClockText(due, now), w.Days, plural(w.Days, "dia útil", "dias úteis"), strings.TrimSuffix(what, "."))
	if lead != "" {
		msg = "Prazo de espera: " + lead + " " + strings.TrimPrefix(msg, "Prazo de espera: ")
	}
	e.Store.Event(d.ID, "wait_deadline", msg)
	m := PushMessage{Tag: "deadline-" + d.ID, Title: p.Name, ProductID: p.ID, URL: "/#/demands/" + d.ID,
		Body: notifyClip(fmt.Sprintf("%s: encerrada sem conclusão em %s se ninguém decidir.", demandLabel(d), core.ClockText(due, now)), 200)}
	people, err := e.Store.People()
	if err != nil {
		return
	}
	sent := false
	for _, id := range []string{p.Owner, p.OwnerBackup} {
		if _, ok := people[id]; ok && id != "" {
			m.UserID = id
			e.push(m, "")
			sent = true
		}
	}
	if !sent {
		e.notifyManagers(m)
	}
}

// deadlineGiveUp ends the demand of w without conclusion at the end of its deadline, inside the
// decision lock of the demand, after checking again that it still waits at the same stop. A rule of the
// controller: it needs none of the conditions of the coordinator's give-up.
func (e *Engine) deadlineGiveUp(ctx context.Context, w core.WaitDeadline) {
	unlock := e.deciding(w.DemandID)
	defer unlock()
	e.registryMu.Lock()
	var fresh core.WaitDeadline
	if e.Store.Get(core.WaitDeadlineKind, w.DemandID, &fresh) != nil || fresh.Status != core.DeadlineActive || fresh.StopEventID != w.StopEventID || fresh.DueAt != w.DueAt {
		e.registryMu.Unlock()
		return
	}
	e.registryMu.Unlock()
	var d core.Demand
	if e.Store.Get("demand", w.DemandID, &d) != nil || !core.Stopped(d) || d.PRURL != "" || e.currentStop(d.ID) != w.StopEventID {
		return
	}
	text := fmt.Sprintf("A demanda esperou %d %s pela decisão de uma pessoa, o prazo de espera do produto, e foi encerrada sem conclusão. Esperava: %s. Para continuar, reabra a demanda com uma orientação.",
		w.Days, plural(w.Days, "dia útil", "dias úteis"), strings.TrimSuffix(e.awaited(d), "."))
	if _, err := e.GiveUp(ctx, d.ID, text, Actor{Kind: ActorRule, Name: DeadlineActorName}); err != nil {
		slog.Warn("prazo de espera: encerramento não aplicado", "demanda", d.ID, "erro", err)
		return
	}
	e.registryMu.Lock()
	defer e.registryMu.Unlock()
	if e.Store.Get(core.WaitDeadlineKind, w.DemandID, &fresh) == nil {
		fresh.Status, fresh.Reason, fresh.UpdatedAt = core.DeadlineEnded, "encerrada sem conclusão no fim do prazo", core.Now()
		e.Store.Put(core.WaitDeadlineKind, w.DemandID, fresh)
	}
}

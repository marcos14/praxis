package core

import (
	"errors"
	"fmt"
	"time"
)

// The deadline of a wait for a person (docs/COORDENADOR.md 9.10; docs/COORDENADOR-ATIVO.md 3.7). A
// product may set how many working days a stopped demand waits for the decision of a person before the
// controller ends it without conclusion (the give-up of giveup.go, reversible by reopening it). Zero, the
// default, turns it off: nothing changes for a product that does not set it. The working days are Monday to
// Friday in the zone of the installation; the count starts at the stop (or when the deadline was turned
// on, if later) and starts again when a person acts on the demand or answers its question.

// MaxWaitDeadlineDays bounds the deadline of a product, in working days.
const MaxWaitDeadlineDays = 60

// WaitDeadlineKind is the kind of the documents of the deadlines (one per demand, its id).
const WaitDeadlineKind = "wait_deadline"

// States of a deadline.
const (
	DeadlineActive  = "active"   // counting
	DeadlineCleared = "cleared"  // the wait ended before it (a decision, a new stop, the product turned it off)
	DeadlineEnded   = "given_up" // the controller ended the demand at the deadline
)

// WaitDeadline is the deadline of the wait of a demand at one stop. Each moment of it is an event the
// tick fires when its time comes (NextAt): the notice at half, the notice one working day before the end,
// and the end. A restart loses none: a moment missed while the controller was down fires at the next look.
type WaitDeadline struct {
	DemandID    string `json:"demand_id"`
	ProductID   string `json:"product_id"`
	StopEventID int64  `json:"stop_event_id"`
	Days        int    `json:"days"`
	// Since is the start of the count (the stop, the moment the deadline was turned on, or the latest
	// action of a person); HalfAt, BeforeAt and DueAt the moments of the notices and of the end.
	Since    string `json:"since"`
	HalfAt   string `json:"half_at"`
	BeforeAt string `json:"before_at,omitempty"`
	DueAt    string `json:"due_at"`
	// HalfSent and BeforeSent: the notices that went (once each per count).
	HalfSent   bool   `json:"half_sent,omitempty"`
	BeforeSent bool   `json:"before_sent,omitempty"`
	NextAt     string `json:"next_at,omitempty"`
	Status     string `json:"status"`
	// Restarts counts the times a person restarted the count.
	Restarts  int    `json:"restarts,omitempty"`
	Reason    string `json:"reason,omitempty"`
	UpdatedAt string `json:"updated_at"`
}

// ValidateWaitDeadline checks the deadline of a product.
func ValidateWaitDeadline(days int) error {
	if days < 0 || days > MaxWaitDeadlineDays {
		return fmt.Errorf("prazo de espera por pessoa: de 0 (desligado) a %d dias úteis", MaxWaitDeadlineDays)
	}
	return nil
}

// workDay reports whether t (in the zone of the installation) is Monday to Friday.
func workDay(t time.Time) bool {
	d := t.Weekday()
	return d != time.Saturday && d != time.Sunday
}

// AddWorkTime is the moment when d of working time (only Monday to Friday count, in the zone of the
// installation) passed after from. A start on a weekend counts from the next Monday at midnight.
func AddWorkTime(from time.Time, d time.Duration) time.Time {
	t := InZone(from)
	for {
		loc := t.Location()
		if !workDay(t) {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc)
			continue
		}
		next := time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc)
		left := next.Sub(t)
		if d <= left {
			return t.Add(d).UTC()
		}
		d -= left
		t = next
	}
}

// AddWorkDays is the moment n working days after from (AddWorkTime of n days of 24 h).
func AddWorkDays(from time.Time, n float64) time.Time {
	return AddWorkTime(from, time.Duration(n*float64(24*time.Hour)))
}

// DeadlineMoments are the moments of a deadline of days working days counted from since: the notice at
// half, the notice one working day before the end (zero when it would not come after the one at half)
// and the end.
func DeadlineMoments(since time.Time, days int) (half, before, due time.Time) {
	due = AddWorkDays(since, float64(days))
	half = AddWorkDays(since, float64(days)/2)
	if days-1 > 0 && float64(days-1) > float64(days)/2 {
		before = AddWorkDays(since, float64(days-1))
	}
	return half, before, due
}

// NewWaitDeadline is the deadline of the wait of a demand at stop counted from since, with its moments.
func NewWaitDeadline(demandID, productID string, stop int64, days int, since time.Time) WaitDeadline {
	w := WaitDeadline{DemandID: demandID, ProductID: productID, StopEventID: stop, Days: days, Status: DeadlineActive}
	w.Restart(since)
	return w
}

// Restart starts the count again from since: new moments, no notice sent.
func (w *WaitDeadline) Restart(since time.Time) {
	half, before, due := DeadlineMoments(since, w.Days)
	w.Since, w.HalfAt, w.DueAt = stampOf(since), stampOf(half), stampOf(due)
	w.BeforeAt = ""
	if !before.IsZero() {
		w.BeforeAt = stampOf(before)
	}
	w.HalfSent, w.BeforeSent = false, false
	w.Next()
	w.UpdatedAt = Now()
}

// Recount counts the deadline again with another number of days, from the same start (the product
// changed it). A moment of the new count already past at now is taken as sent: no notice goes for a
// moment that came before the change. When the new end is already past, the demand is not ended: it
// gets one working day from now, and Recount reports it (grace) for the notice that says so.
func (w *WaitDeadline) Recount(days int, now time.Time) (grace bool) {
	since, err := time.Parse(time.RFC3339Nano, w.Since)
	if err != nil {
		since = now
	}
	w.Days = days
	w.Restart(since)
	at := stampOf(now)
	if w.HalfAt <= at {
		w.HalfSent = true
	}
	if w.BeforeAt != "" && w.BeforeAt <= at {
		w.BeforeSent = true
	}
	if w.DueAt <= at {
		w.DueAt, w.HalfSent, w.BeforeSent, grace = stampOf(AddWorkDays(now, 1)), true, true, true
	}
	w.Next()
	return grace
}

// Next sets NextAt to the earliest moment not fired yet.
func (w *WaitDeadline) Next() {
	switch {
	case !w.HalfSent && w.HalfAt != "" && (w.BeforeAt == "" || w.HalfAt <= w.BeforeAt):
		w.NextAt = w.HalfAt
	case !w.BeforeSent && w.BeforeAt != "":
		w.NextAt = w.BeforeAt
	default:
		w.NextAt = w.DueAt
	}
}

func stampOf(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// ErrDeadlineOff: the product has no deadline of a wait for a person.
var ErrDeadlineOff = errors.New("o produto não tem prazo de espera por pessoa")

// DeadlineText says when a demand will be ended without conclusion ("Encerrada sem conclusão em 15 dez,
// 14:00 se ninguém decidir: prazo de 5 dias úteis do produto").
func DeadlineText(w WaitDeadline, now time.Time) string {
	due, err := time.Parse(time.RFC3339Nano, w.DueAt)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("Será encerrada sem conclusão em %s se ninguém decidir: prazo de %d %s do produto", ClockText(due, now), w.Days, plural(w.Days, "dia útil", "dias úteis"))
}

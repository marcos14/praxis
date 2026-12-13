package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// The deadline follows the product at the next tick, not at the next sweep: turned on, the stops that
// already wait get it, counted from the moment it was turned on; another number of days counts the
// running deadlines again from the same start, with no notice for a moment already past and one working
// day of grace (and a notice) when the new end is already past; turned off, the running deadlines are
// cleared and nothing fires. A restart between the save and the tick loses nothing.
func TestWaitDeadlineFollowsTheProduct(t *testing.T) {
	s := coordFixture(t)
	defer func(c func() time.Time) { deadlineClock = c }(deadlineClock)
	monday := time.Date(2030, 1, 7, 10, 0, 0, 0, core.Zone())
	at := func(tm time.Time) { deadlineClock = func() time.Time { return tm } }
	var p core.Product
	s.e.Store.Get("product", s.d.ProductID, &p)
	p.ID, p.Name = core.ID(), "Prazo depois"
	s.e.Store.Put("product", p.ID, p)
	d := another(s, &p)
	s.e.Store.Put("demand", d.ID, d)
	stop(t, s.e, &d, "limite de tempo da etapa esgotado (5 min)")
	save := func(days int, e *Engine) {
		t.Helper()
		s.e.Store.Get("product", p.ID, &p)
		if p.WaitDeadlineDays <= 0 && days > 0 {
			p.WaitDeadlineAt = monday.UTC().Format(time.RFC3339Nano)
		}
		p.WaitDeadlineDays = days
		if err := s.e.Store.Put("product", p.ID, p); err != nil {
			t.Fatal(err)
		}
		if e != nil {
			e.WaitDeadlineSaved()
		}
	}
	deadline := func(e *Engine) core.WaitDeadline {
		t.Helper()
		var w core.WaitDeadline
		e.Store.Get(core.WaitDeadlineKind, d.ID, &w)
		return w
	}
	notices := func() []core.Event { return eventsOf(t, s.e, d.ID, "wait_deadline") }
	at(monday.Add(-time.Minute))
	tick(s.e)
	if w := deadline(s.e); w.Status != "" {
		t.Fatalf("off: %+v", w)
	}
	// Turned on: without the word of the save the sweep would wait ten minutes; with it, the next tick.
	at(monday)
	save(4, nil)
	tick(s.e)
	if w := deadline(s.e); w.Status != "" {
		t.Fatalf("swept before its time: %+v", w)
	}
	s.e.WaitDeadlineSaved()
	tick(s.e)
	w := deadline(s.e)
	if w.Status != core.DeadlineActive || w.Days != 4 || parseStamp(w.Since) != monday.UTC() || parseStamp(w.DueAt) != monday.Add(4*24*time.Hour).UTC() || len(notices()) != 0 {
		t.Fatalf("%+v", w)
	}
	// Three days on Wednesday at 11:00: the notices at half (Tuesday 22:00) and one day before
	// (Wednesday 10:00) already passed and do not go; the end is Thursday at 10:00.
	wednesday := monday.Add(49 * time.Hour)
	at(wednesday)
	save(3, s.e)
	tick(s.e)
	w = deadline(s.e)
	if w.Status != core.DeadlineActive || w.Days != 3 || !w.HalfSent || !w.BeforeSent || parseStamp(w.DueAt) != monday.Add(72*time.Hour).UTC() || w.NextAt != w.DueAt || len(notices()) != 0 {
		t.Fatalf("%+v %+v", w, notices())
	}
	// One day: the end (Tuesday 10:00) already passed. The demand is not ended: one working day more,
	// and a notice that says so.
	at(wednesday.Add(time.Minute))
	save(1, s.e)
	tick(s.e)
	w = deadline(s.e)
	if w.Status != core.DeadlineActive || w.Days != 1 || parseStamp(w.DueAt) != wednesday.Add(time.Minute+24*time.Hour).UTC() || parseStamp(w.Since) != monday.UTC() {
		t.Fatalf("%+v", w)
	}
	if got := notices(); len(got) != 1 || !strings.Contains(got[0].Message, "o prazo do produto mudou de 3 para 1 dia útil e a espera desta demanda já passou do novo fim") ||
		!strings.Contains(got[0].Message, "ganhou um dia útil") || !strings.Contains(got[0].Message, "Será encerrada sem conclusão em") {
		t.Fatalf("%+v", got)
	}
	if got := load(t, s.e, d.ID); got.Status != "failed" {
		t.Fatal(got.Status)
	}
	// Turned off, and the controller restarts before any tick: the first tick of the new one clears it.
	save(0, nil)
	again := New(s.e.Store, s.e.Vault, s.e.Git, s.e.Runner, s.e.Publisher, s.e.Root)
	at(wednesday.Add(2 * time.Minute))
	tick(again)
	if w = deadline(again); w.Status != core.DeadlineCleared || !strings.Contains(w.Reason, "desligou") {
		t.Fatalf("%+v", w)
	}
	at(wednesday.Add(3 * 24 * time.Hour))
	tick(again)
	if got := load(t, again, d.ID); got.Status != "failed" || len(notices()) != 1 {
		t.Fatal(got.Status, notices())
	}
	// On again with a restart in between: the stop that waits gets it from the new moment it was turned on.
	monday = monday.Add(7 * 24 * time.Hour)
	at(monday)
	save(2, nil)
	third := New(s.e.Store, s.e.Vault, s.e.Git, s.e.Runner, s.e.Publisher, s.e.Root)
	tick(third)
	if w = deadline(third); w.Status != core.DeadlineActive || w.Days != 2 || parseStamp(w.Since) != monday.UTC() || parseStamp(w.DueAt) != monday.Add(48*time.Hour).UTC() {
		t.Fatalf("%+v", w)
	}
}

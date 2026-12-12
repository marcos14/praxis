package engine

import (
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

func setCoordinator(t *testing.T, e *Engine, mutate func(*core.Settings)) {
	t.Helper()
	set := LoadSettings(e.Store, core.DefaultSettings)
	mutate(&set)
	if err := e.Store.Put(core.SettingsKind, core.SettingsID, set); err != nil {
		t.Fatal(err)
	}
}

// A stop that already waited when the coordinator was turned on gets its analysis when a person
// asks for it, once: marked, in the name of who asked, without a notice to send again, and with
// its time counted from the start of the run, not from a queue that may be long.
func TestStopsThatAlreadyWaitedAreAnalysedWhenAsked(t *testing.T) {
	s := coordFixture(t, func(set *core.Settings) { set.CoordinatorMode = core.CoordinatorOff })
	if n := len(coordinations(t, s.e, s.d.ID)); n != 0 {
		t.Fatal("the coordinator was off at the stop: ", n)
	}
	// Still off: the stop is listed, and asking says why nothing went.
	if out, err := s.e.AnalyzeWaiting("Ana"); err != nil || out.Queued != 0 || out.Left != 1 || out.Reason != "o coordenador está desligado" {
		t.Fatalf("%+v %v", out, err)
	}
	setCoordinator(t, s.e, func(set *core.Settings) { set.CoordinatorMode = core.CoordinatorShadow })
	tick(s.e)
	if s.run.calls() != 0 {
		t.Fatal("turning it on analysed a stop nobody asked for")
	}
	if w, err := s.e.WaitingStops(); err != nil || len(w) != 1 || w[0].Demand.ID != s.d.ID || w[0].Event.Kind != "error" {
		t.Fatalf("%+v %v", w, err)
	}
	if out, err := s.e.AnalyzeWaiting("Ana"); err != nil || out.Queued != 1 || out.Left != 0 || out.Reason != "" {
		t.Fatalf("%+v %v", out, err)
	}
	list := coordinations(t, s.e, s.d.ID)
	if len(list) != 1 || !list[0].Waited || list[0].AskedBy != "Ana" || list[0].Notice != nil || list[0].Status != core.CoordQueued || list[0].StopEventID != s.e.currentStop(s.d.ID) {
		t.Fatalf("%+v", list)
	}
	// The same stop is not asked twice.
	if w, _ := s.e.WaitingStops(); len(w) != 0 {
		t.Fatalf("%+v", w)
	}
	if out, err := s.e.AnalyzeWaiting("Ana"); err != nil || out.Queued != 0 || out.Left != 0 {
		t.Fatalf("%+v %v", out, err)
	}
	// Hours in the queue do not make it fail: the minutes count from the start of the run.
	c := list[0]
	c.CreatedAt = time.Now().Add(-3 * time.Hour).UTC().Format(time.RFC3339Nano)
	if err := s.e.Store.Put(core.CoordinationKind, c.ID, c); err != nil {
		t.Fatal(err)
	}
	tick(s.e)
	list = coordinations(t, s.e, s.d.ID)
	if s.run.calls() != 1 || len(list) != 1 || list[0].Status != core.CoordDone || list[0].Answer == nil {
		t.Fatalf("%d %+v", s.run.calls(), list)
	}
	if w, _ := s.e.WaitingStops(); len(w) != 0 {
		t.Fatalf("an answered stop still waits: %+v", w)
	}
}

// Asking keeps the ceiling of the hour, and a stop that has just happened goes before the ones
// that already waited.
func TestStopsThatAlreadyWaitedKeepTheCeilingAndTheirTurn(t *testing.T) {
	s := coordFixture(t, func(set *core.Settings) { set.CoordinatorMode = core.CoordinatorOff })
	second := *s.d
	second.ID, second.Title = core.ID(), "Segunda demanda"
	stop(t, s.e, &second, "limite de tempo da etapa esgotado (5 min)")
	setCoordinator(t, s.e, func(set *core.Settings) { set.CoordinatorMode, set.CoordinatorPerHour = core.CoordinatorShadow, 1 })
	out, err := s.e.AnalyzeWaiting("Ana")
	if err != nil || out.Queued != 1 || out.Left != 1 || out.Reason != "o teto de coordenações por hora foi atingido" {
		t.Fatalf("%+v %v", out, err)
	}
	// The one that waits the longest went first.
	if list := coordinations(t, s.e, s.d.ID); len(list) != 1 || !list[0].Waited {
		t.Fatalf("%+v", list)
	}
	// A new stop of the other demand, with room in the ceiling: it runs before the one that waited.
	setCoordinator(t, s.e, func(set *core.Settings) { set.CoordinatorPerHour = 30 })
	stop(t, s.e, &second, "limite de tempo da etapa esgotado (5 min)")
	fresh := coordinations(t, s.e, second.ID)
	if len(fresh) != 1 || fresh[0].Waited {
		t.Fatalf("%+v", fresh)
	}
	s.e.MaxConcurrent = 1
	tick(s.e)
	if s.run.calls() < 1 || s.run.requests[0].Demand.ID != second.ID {
		t.Fatalf("the stop that has just happened did not go first: %d", s.run.calls())
	}
}

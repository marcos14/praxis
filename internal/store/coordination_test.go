package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

func TestEventActorMigrationIsIdempotent(t *testing.T) {
	file := filepath.Join(t.TempDir(), "praxis.db")
	for i := 0; i < 2; i++ {
		s, err := Open(file)
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		s.DB.Close()
	}
	s, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	// An invalid UTF-8 message is kept, repaired, never refused.
	id, err := s.EventID("d1", "error", "falhou \xff no meio")
	if err != nil || id == 0 {
		t.Fatalf("event: %d %v", id, err)
	}
	stop, _ := s.EventID("d1", "cycle_limit", "Limite de ciclos atingido.")
	s.Event("d1", "cycles", "Ana permitiu 1 ciclo a mais")
	s.Event("d1", "notice_sent", "Aviso enviado")
	if err := s.MarkEvents("d1", stop, []string{"cycles"}, "Ana", core.ViaScreen); err != nil {
		t.Fatal(err)
	}
	events, err := s.Events("d1", 0)
	if err != nil || len(events) != 4 {
		t.Fatalf("events: %v %d", err, len(events))
	}
	if events[0].Message != "falhou � no meio" {
		t.Fatalf("message not repaired: %q", events[0].Message)
	}
	for _, e := range events {
		marked := e.Kind == "cycles"
		if marked != (e.Actor == "Ana" && e.Via == core.ViaScreen) {
			t.Fatalf("event %s: actor %q via %q", e.Kind, e.Actor, e.Via)
		}
	}
	if last, _ := s.LastEventID("d1", core.StopKinds...); last != stop {
		t.Fatalf("last stop %d, want %d", last, stop)
	}
	if got, _ := s.LastEvents("d1", 2); len(got) != 2 || got[1].Kind != "notice_sent" {
		t.Fatalf("last events: %+v", got)
	}
}

// The analyses of code of every coordination: counted by when they were asked, and the ones a restart
// left open found.
func TestCodeAnalyses(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "praxis.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	now := time.Now().UTC()
	at := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339Nano) }
	s.Put(core.CoordinationKind, "c1", core.CoordinationDoc{ID: "c1", Status: core.CoordDone, Code: []core.CodeAnalysis{{AskedAt: at(-2 * time.Hour), Status: core.CodeDone}, {AskedAt: at(-10 * time.Minute), Status: core.CodeFailed}}})
	s.Put(core.CoordinationKind, "c2", core.CoordinationDoc{ID: "c2", Status: core.CoordRunning, Code: []core.CodeAnalysis{{AskedAt: at(-time.Minute), Status: core.CodeRunning}}})
	s.Put(core.CoordinationKind, "c3", core.CoordinationDoc{ID: "c3", Status: core.CoordQueued})
	if n, err := s.CodeAnalysesSince(at(-time.Hour)); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	open, err := s.CoordinationsWithOpenCode()
	if err != nil || len(open) != 1 || open[0].ID != "c2" {
		t.Fatalf("%v %+v", err, open)
	}
}

func TestCoordinationsAndCeilings(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "praxis.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	now := time.Now().UTC()
	at := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339Nano) }
	docs := []core.CoordinationDoc{
		{ID: "c1", DemandID: "d1", Status: core.CoordDone, RunID: "r1", CreatedAt: at(-2 * time.Hour)},
		{ID: "c2", DemandID: "d1", Status: core.CoordFailed, RunID: "r2", CreatedAt: at(-30 * time.Minute)},
		// Superseded before it ran: it never took an agent, and counts in no ceiling.
		{ID: "c3", DemandID: "d1", Status: core.CoordSuperseded, CreatedAt: at(-20 * time.Minute)},
		{ID: "c4", DemandID: "d2", Status: core.CoordQueued, CreatedAt: at(-10 * time.Minute)},
	}
	for _, c := range docs {
		if err := s.Put(core.CoordinationKind, c.ID, c); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.Coordinations("d1")
	if err != nil || len(list) != 3 || list[0].ID != "c3" {
		t.Fatalf("newest first: %v %+v", err, list)
	}
	open, _ := s.Coordinations("", core.CoordQueued, core.CoordRunning)
	if len(open) != 1 || open[0].ID != "c4" {
		t.Fatalf("open: %+v", open)
	}
	if n, _ := s.CoordinationsSince(at(-time.Hour), "d1"); n != 1 {
		t.Fatalf("d1 in the last hour: %d", n)
	}
	if n, _ := s.CoordinationsSince(at(-time.Hour), ""); n != 2 {
		t.Fatalf("all in the last hour: %d", n)
	}
	// Answered by rule, or failed without a run (a ceiling), costs nothing and counts in no ceiling.
	s.Put(core.CoordinationKind, "c5", core.CoordinationDoc{ID: "c5", DemandID: "d1", Status: core.CoordDone, Rule: core.RuleProof, CreatedAt: at(-5 * time.Minute), FinishedAt: at(-5 * time.Minute)})
	s.Put(core.CoordinationKind, "c6", core.CoordinationDoc{ID: "c6", DemandID: "d1", Status: core.CoordFailed, CreatedAt: at(-4 * time.Minute)})
	if n, _ := s.CoordinationsSince(at(-time.Hour), "d1"); n != 1 {
		t.Fatalf("d1 with a rule answer and a ceiling: %d", n)
	}
	if c, ok, _ := s.LastRuleCoordination(); !ok || c.ID != "c5" {
		t.Fatalf("%+v %v", c, ok)
	}
	if c, ok, _ := s.LastCoordination(core.CoordDone, true); !ok || c.ID != "c1" {
		t.Fatalf("%+v %v", c, ok)
	}
}

// The stops without a coordination: the latest stop of a stopped demand, recent enough, whose
// coordinations are none of the statuses held.
func TestStopsWithoutCoordination(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "praxis.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	held := []string{core.CoordQueued, core.CoordRunning, core.CoordDone, core.CoordFailed}
	demand := func(id, status string) {
		s.Put("demand", id, core.Demand{ID: id, Status: status})
	}
	demand("sem", "failed")
	demand("com", "failed")
	demand("antiga", core.PreexistingPending)
	demand("andando", "running")
	s.EventID("sem", "error", "primeira")
	last, _ := s.EventID("sem", "error", "segunda")
	s.EventID("sem", "notice_sent", "aviso")
	stop, _ := s.EventID("com", "error", "parou")
	s.Put(core.CoordinationKind, "x", core.CoordinationDoc{ID: "x", DemandID: "com", StopEventID: stop, Status: core.CoordDone})
	s.EventID("antiga", core.PreexistingPending, "parou")
	s.EventID("andando", "error", "parou e voltou")
	// A superseded coordination of the current stop is not an analysis: the stop is still without one.
	s.Put(core.CoordinationKind, "y", core.CoordinationDoc{ID: "y", DemandID: "sem", StopEventID: last, Status: core.CoordSuperseded})
	list, err := s.StopsWithoutCoordination(core.StoppedStatuses, core.StopKinds, held, time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano))
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].DemandID != "sem" || list[0].EventID != last || list[0].Kind != "error" || list[1].DemandID != "antiga" {
		t.Fatalf("%+v", list)
	}
	if list, _ = s.StopsWithoutCoordination(core.StoppedStatuses, core.StopKinds, held, time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)); len(list) != 0 {
		t.Fatalf("too old: %+v", list)
	}
	// A failure holds the stop, except the one without a run for the lack of an account: nobody looked
	// at that stop. With another coordination of the same stop, that one holds it.
	noAccount := "não começou dentro do prazo de 10 min (" + core.CoordNoAccount + ")"
	failed := func(id, demand, run, reason string) int64 {
		s.Put("demand", demand, core.Demand{ID: demand, Status: "failed"})
		ev, _ := s.EventID(demand, "error", "parou")
		s.Put(core.CoordinationKind, id, core.CoordinationDoc{ID: id, DemandID: demand, StopEventID: ev, Status: core.CoordFailed, RunID: run, Error: reason})
		return ev
	}
	failed("f1", "sem conta", "", noAccount)
	failed("f2", "tentativas", "run-1", "o harness caiu (3 tentativas)")
	failed("f3", "teto", "", "a demanda já teve 10 análises do coordenador hoje, o teto da instalação")
	failed("f4", "rodou", "run-2", noAccount)
	again := failed("f5", "reaberta", "", noAccount)
	s.Put(core.CoordinationKind, "f6", core.CoordinationDoc{ID: "f6", DemandID: "reaberta", StopEventID: again, Status: core.CoordQueued})
	list, err = s.StopsWithoutCoordination(core.StoppedStatuses, core.StopKinds, held, time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano))
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[2].DemandID != "sem conta" {
		t.Fatalf("%+v", list)
	}
}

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
}

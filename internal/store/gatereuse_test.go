package store

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

func TestGateReuseStoreIsBoundedAndExpires(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i := 0; i < MaxGateReuseEntries+4; i++ {
		if err := s.PutGateReuse(core.ID(), json.RawMessage(`{"version":"test"}`)); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	s.DB.QueryRow("SELECT count(*) FROM documents WHERE kind='gate_reuse'").Scan(&count)
	if count != MaxGateReuseEntries {
		t.Fatal(count)
	}
	if err := s.PutGateReuse(core.ID(), json.RawMessage(`{"oversized":"`+strings.Repeat("x", MaxGateReuseManifest)+`"}`)); err == nil {
		t.Fatal("oversized cache accepted")
	}
	id := core.ID()
	s.PutGateReuse(id, json.RawMessage(`{}`))
	s.DB.Exec("UPDATE documents SET created=? WHERE kind='gate_reuse' AND id=?", time.Now().Add(-8*24*time.Hour).UTC().Format(time.RFC3339Nano), id)
	if _, err := s.GateReuse(id); err == nil {
		t.Fatal("expired cache returned")
	}
}

func TestGateReuseBarrierIgnoresHitsButNotLaterAttempts(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	d, origin, current := core.ID(), core.ID(), core.ID()
	s.Put("run", origin, core.Run{ID: origin, DemandID: d, Stage: core.Testing, Status: "passed"})
	hitID := core.ID()
	hit := core.Run{DemandID: d, Stage: core.Testing, Status: "passed", FinishedAt: core.Now(), GateReuse: &core.GateReuseResult{Status: "reused"}}
	s.Put("run", hitID, hit)
	s.Put("run", current, core.Run{ID: current, DemandID: d, Stage: core.Testing})
	if barrier, err := s.GateReuseBarrier(d, origin, current); err != nil || barrier {
		t.Fatal(barrier, err)
	}
	hit.Status = "failed"
	hit.Times.Interrupted = true
	s.Put("run", hitID, hit)
	if barrier, err := s.GateReuseBarrier(d, origin, current); err != nil || !barrier {
		t.Fatal("interrupted hit did not block old success", barrier, err)
	}
	s.Delete("run", hitID)
	// Even an interrupted attempt that left no checks blocks the old success;
	// timestamps deliberately go backwards.
	s.Put("run", core.ID(), core.Run{DemandID: d, Stage: core.Testing, Status: "failed", StartedAt: "2000-01-01T00:00:00Z"})
	if barrier, err := s.GateReuseBarrier(d, origin, current); err != nil || !barrier {
		t.Fatal(barrier, err)
	}
}

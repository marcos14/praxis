package store

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

func TestDecisionObservationReadsFilterBeforeDecodingAndBoundHistory(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "praxis.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	put := func(kind, id string, v any) {
		t.Helper()
		if err := s.Put(kind, id, v); err != nil {
			t.Fatal(err)
		}
	}
	// Valid JSON with incompatible run fields must not be decoded for another
	// demand or for a different commit in an interactive selector.
	put("run", "unrelated", map[string]any{"demand_id": "other", "stage": "testing", "checks": "not a run"})
	put("run", "old", map[string]any{"demand_id": "demand", "stage": "testing", "input_sha": "old", "checks": "not a run"})
	for i := 0; i < 10; i++ {
		r := core.Run{ID: fmt.Sprintf("run-%02d", i), DemandID: "demand", Stage: core.Testing, InputSHA: "input", OutputSHA: "candidate", FinishedAt: core.Now()}
		put("run", r.ID, r)
	}
	runs, cut, err := s.DecisionObservationRuns("demand", "candidate")
	if err != nil || !cut || len(runs) != 8 || runs[0].ID != "run-09" {
		t.Fatalf("runs=%+v cut=%v err=%v", runs, cut, err)
	}
	if r, n, err := s.DecisionObservationRun("run-09", 8); err != nil || n != 0 || r.ID != "" {
		t.Fatalf("byte budget ignored: %+v %d %v", r, n, err)
	}
	if r, n, err := s.DecisionObservationRun("run-09", 1<<20); err != nil || n == 0 || r.ID != "run-09" {
		t.Fatalf("bounded run unavailable: %+v %d %v", r, n, err)
	}
}

func TestDecisionBaselineReferencesAreScopedAndBounded(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "praxis.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	d := core.Demand{ID: "demand", ProductID: "product", TargetSHA: "target", BaseSHA: "origin"}
	for i := 0; i < 18; i++ {
		id := fmt.Sprintf("proof-%02d", i)
		if err = s.Put(core.ProofKind, id, core.ProofDoc{ID: id, DemandID: d.ID, Status: core.ProofDone, TargetSHA: d.TargetSHA}); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.Put(core.HealthKind, "measurement", core.HealthJob{ID: "measurement", RunID: "measurement", DemandID: d.ID, ProductID: d.ProductID, Status: "complete", Role: "target", CommitSHA: d.TargetSHA, MeasurementProposalID: "proposal"}); err != nil {
		t.Fatal(err)
	}
	if err = s.Put(core.ProofKind, "other", core.ProofDoc{ID: "other", DemandID: "other", Status: core.ProofDone, TargetSHA: d.TargetSHA}); err != nil {
		t.Fatal(err)
	}
	ids, cut, err := s.DecisionBaselineIDs(d)
	if err != nil || !cut || len(ids) != 16 || ids[0] != "proof-17" || core.Contains(ids, "measurement") || core.Contains(ids, "other") {
		t.Fatalf("%v cut=%v err=%v", ids, cut, err)
	}
}

func TestDecisionUseProjectionKeepsAcceptanceWithoutCasePayloads(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "praxis.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	yes, no := true, false
	r := core.Run{ID: "run", DemandID: "demand", Stage: core.Testing, InputSHA: "before", OutputSHA: "after", FinishedAt: core.Now(), Checks: []core.CheckResult{
		{Name: "one", EffectivePassed: &yes, Environment: &core.ObservationEnvironment{CommitSHA: "after"}, CaseResults: &core.CaseResults{Cases: []core.CaseResult{{Name: "not needed by the view"}}}, DecisionApplications: []core.DecisionApplication{{DecisionID: "decision", Revision: 1, Reason: "known failure"}}},
		{Name: "two", EffectivePassed: &no, DecisionApplications: []core.DecisionApplication{{DecisionID: "decision-two", Revision: 1}}},
		{Name: "legacy", Waived: true, DecisionApplications: []core.DecisionApplication{{DecisionID: "legacy", Revision: 1}}},
	}}
	if err = s.Put("run", r.ID, r); err != nil {
		t.Fatal(err)
	}
	if err = s.Put("run", "other", map[string]any{"demand_id": "other", "checks": "malformed"}); err != nil {
		t.Fatal(err)
	}
	runs, cut, err := s.DecisionUseRuns("demand")
	if err != nil || cut || len(runs) != 1 || len(runs[0].Checks) != 3 {
		t.Fatalf("%+v %v %v", runs, cut, err)
	}
	got := runs[0].Checks
	if got[0].Passed || got[0].EffectivePassed == nil || !*got[0].EffectivePassed || got[0].CaseResults != nil || got[0].Environment.CommitSHA != "after" || runs[0].OutputSHA != "after" {
		t.Fatalf("observed/effective distinction lost: %+v", runs)
	}
	if got[1].EffectivePassed == nil || *got[1].EffectivePassed || got[2].EffectivePassed != nil || !got[2].Waived {
		t.Fatalf("boolean/null projection changed: %+v", got)
	}
	for i := 0; i < 201; i++ {
		copy := r
		copy.ID = fmt.Sprintf("extra-%03d", i)
		copy.Checks = copy.Checks[:1]
		if err = s.Put("run", copy.ID, copy); err != nil {
			t.Fatal(err)
		}
	}
	runs, cut, err = s.DecisionUseRuns("demand")
	if err != nil || !cut || len(runs) != 200 || runs[0].ID != "extra-200" {
		t.Fatalf("unbounded or old-first usage: %d %v %v", len(runs), cut, err)
	}
}

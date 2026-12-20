package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

type observedCaseRunner struct {
	*fakeRunner
	partial bool
	file    string
}

func (g *observedCaseRunner) Check(ctx context.Context, d core.Demand, workspace string, c core.Check, live io.Writer) (core.CheckResult, error) {
	if baseCopy(workspace) {
		return core.CheckResult{Name: c.Name, Kind: c.Kind, Command: c.Command, Passed: true}, nil
	}
	row := runner.GuestCase{File: "tests/suite.robot", Suite: []string{"Suite"}, Name: "known", SourceDigest: strings.Repeat("a", 64), Status: "failed", Attempts: []runner.GuestAttempt{{Status: "failed", FailureType: "assertion", Message: "expected 12, received 13", DurationMS: 10, DurationComplete: true, Evidence: []string{"observed.txt"}}}}
	if g.file != "" {
		row.File = g.file
		b, err := os.ReadFile(filepath.Join(workspace, g.file))
		if err != nil {
			return core.CheckResult{}, err
		}
		row.SourceDigest = fmt.Sprintf("%x", sha256.Sum256(b))
	}
	other := row
	other.Name = "new regression"
	report := runner.GuestCaseReport{Version: core.CaseContract, Adapter: "robot", ToolVersion: "7.5.1", Configuration: `["suite.robot"]`, Complete: !g.partial, Expected: 2, Cases: []runner.GuestCase{row, other}}
	if g.partial {
		report.Reason = "interrupted"
		report.Cases[1].Status = "not_run"
		report.Cases[1].Reason = "pending"
		report.Cases[1].Attempts = nil
	}
	dir := filepath.Join(workspace, core.EvidenceDir)
	os.MkdirAll(dir, 0700)
	b, _ := json.Marshal(report)
	os.WriteFile(filepath.Join(dir, runner.CaseManifest), b, 0600)
	os.WriteFile(filepath.Join(dir, "observed.txt"), []byte("real fixture output"), 0600)
	return core.CheckResult{Name: c.Name, Kind: c.Kind, Command: c.Command, Passed: true, DurationMS: 30, Output: "official command completed"}, nil
}

func TestCaseGateNewFailureNeverReceivesLegacyWaiver(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	for range 2 {
		step(t, e, d, a)
	}
	problem := failingUnit()
	problem.Checks = []string{"unit"}
	d.Preexisting = &core.PreexistingBlock{Items: []core.PreexistingItem{{Preexisting: problem, Decision: core.PreexistingIgnore, By: "Ana"}}}
	e.Runner = &observedCaseRunner{fakeRunner: f}
	step(t, e, d, a)
	if d.TestedSHA != "" || d.Stage == core.Review || len(d.GateFeedback) != 1 || len(d.GateFeedback[0].Cases) != 2 {
		t.Fatalf("new failure escaped: %+v", d.GateFeedback)
	}
	runs, _ := e.Store.Runs(d.ID)
	for _, r := range runs {
		for _, c := range r.Checks {
			if c.CaseResults != nil && len(c.CaseResults.Cases) > 0 && c.Waived {
				t.Fatal("granular failure received broad waiver")
			}
		}
	}
}

func TestCaseGatePartialFailureIsOperational(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	// The rule of before (decision 100 off): proves the behavior with the switch off.
	setAutoRetry(e, "off")
	for range 2 {
		step(t, e, d, a)
	}
	e.Runner = &observedCaseRunner{fakeRunner: f, partial: true}
	step(t, e, d, a)
	if d.Stage != core.Testing || d.Status != "failed" || d.Iteration != 1 || len(d.GateFeedback) != 1 || d.GateFeedback[0].Reason != "infrastructure" {
		t.Fatalf("%s %s %d %+v", d.Stage, d.Status, d.Iteration, d.GateFeedback)
	}
	if len(d.GateFeedback[0].CaseResults.Cases) != 2 || d.GateFeedback[0].CaseResults.Counts.Failed != 1 {
		t.Fatal("partial observations lost")
	}
}

func TestCaseContractFailureOverridesCommandFailureWithoutLosingTimeout(t *testing.T) {
	bad := &runner.InfrastructureError{Err: errors.New("invalid report")}
	if operationalError(caseCheckError(errors.New("exit 1"), bad, nil, nil)) != "infrastructure" {
		t.Fatal("invalid report became functional")
	}
	limit := runner.GateLimit(1)
	if !errors.Is(caseCheckError(limit, bad, nil, nil), context.DeadlineExceeded) {
		t.Fatal("timeout was lost")
	}
}

func TestCaseProofPersistsArtifactsWithoutApprovingCandidate(t *testing.T) {
	s, _ := proofFixture(t)
	s.e.Runner = &observedCaseRunner{fakeRunner: s.run.fakeRunner}
	d := load(t, s.e, s.d.ID)
	before, _ := s.e.Store.Runs(d.ID)
	requested, err := s.e.RequestProof(d.ID, 1, "Ana")
	if err != nil {
		t.Fatal(err)
	}
	id := requested.Preexisting.Items[0].Proof.ID
	var doc core.ProofDoc
	s.e.Store.Get(core.ProofKind, id, &doc)
	results, reason := s.e.runProof(context.Background(), doc, requested)
	if reason != "" || len(results[0]) != 2 {
		t.Fatalf("%s %+v", reason, results)
	}
	var observed core.Run
	if err = s.e.Store.Get("run", id, &observed); err != nil || observed.Stage != core.ProofStage || observed.DemandID != id || len(observed.Checks) != 2 {
		t.Fatalf("%+v %v", observed, err)
	}
	if after, _ := s.e.Store.Runs(d.ID); len(after) != len(before) {
		t.Fatal("proof became a candidate run")
	}
	for _, r := range results[0] {
		if r.RunID != id || r.Result != core.ProofNone || r.CaseResults.Total != 2 || len(r.Evidence) == 0 {
			t.Fatalf("%+v", r)
		}
		for _, file := range r.Evidence {
			if _, err = os.Stat(filepath.Join(s.e.Root, "runs", id, "output", filepath.FromSlash(file))); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err = os.Stat(filepath.Join(s.e.Root, "runs", id, "gates")); !os.IsNotExist(err) {
		t.Fatal("proof workspace retained")
	}
	args := map[string]json.RawMessage{"execucao": json.RawMessage(`"` + id + `"`)}
	if _, err = s.e.demandRun(&toolCall{demand: d, args: args}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.e.demandRun(&toolCall{demand: core.Demand{ID: "other"}, args: args}); err == nil {
		t.Fatal("proof leaked to another demand")
	}
}

func TestCaseProofDurationsAndEvidenceAreNotMultipliedByProblems(t *testing.T) {
	s := coordFixture(t)
	d := load(t, s.e, s.d.ID)
	proof := &core.Proof{ID: "proof-durations", At: core.Now(), Runs: []core.ProofRun{{RunID: "proof-durations", Attempt: 1, Check: "unit", Seconds: 30, TimedOut: true}, {RunID: "proof-durations", Attempt: 2, Check: "unit", Seconds: 40, TimedOut: true}}}
	d.Preexisting = &core.PreexistingBlock{Items: []core.PreexistingItem{{Proof: proof}, {Proof: proof}}}
	s.e.Store.Put("demand", d.ID, d)
	list := s.e.recordedDurations(d.Product, "unit")
	target := 0
	for _, v := range list {
		if v.Target {
			target++
		}
	}
	if target != 2 {
		t.Fatalf("same attempts counted %d times", target)
	}
	cr := core.CheckResult{}
	for i := 0; i < 501; i++ {
		cr.Artifacts = append(cr.Artifacts, strings.Repeat("x", 1000))
	}
	files, cut := caseEvidenceSummary(cr)
	if !cut || len(files) > 20 || len(strings.Join(files, "")) > 8<<10 {
		t.Fatal("unbounded evidence summary")
	}
}

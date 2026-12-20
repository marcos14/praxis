package engine

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

// Observes calls without supplying any result: image identity, isolation, stage
// execution and gates all use the real Docker executor through Router.
type observedGateReuseDocker struct {
	*runner.Docker
	checkCandidates []string
	testingRuns     []string
}

func (x *observedGateReuseDocker) Execute(ctx context.Context, r runner.Request) (runner.Result, error) {
	if r.Run.Stage == core.Testing {
		x.testingRuns = append(x.testingRuns, r.Run.ID)
	}
	return x.Docker.Execute(ctx, r)
}

func (x *observedGateReuseDocker) Check(ctx context.Context, d core.Demand, workspace string, c core.Check, live io.Writer) (core.CheckResult, error) {
	x.checkCandidates = append(x.checkCandidates, d.CandidateSHA)
	return x.Docker.Check(ctx, d, workspace, c, live)
}

func TestDockerPipelineGateReuse(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test with the fake harness image")
	}
	e, d, a, _, pub := fixture(t)
	// The hermetic round of decision 63 is the one at the end of testing: without the checks once
	// per commit (decision 93), whose earlier rounds run as an ineligible round did.
	setCommitChecks(e, "off")
	x := &observedGateReuseDocker{Docker: &runner.Docker{Root: e.Root, Instance: "reuse-pipeline-" + core.ID()[:8]}}
	e.Runner = &runner.Router{Linux: x, Windows: &fakeRunner{}}
	d.Product.Platform = "linux"
	d.Product.GateReuse = &core.GateReusePolicy{Hermetic: true, EnvironmentVersion: "sum-fixtures-v1"}
	// fake-cli.mjs creates the implementation and ignores node_modules during
	// development. The second gate requires the first gate's disposable output.
	d.Product.Checks = []core.Check{
		{Name: "Compile fixture", Kind: "build", TimeoutSeconds: 60, Command: `test ! -e /auth/credential.json && test "$(ls /sys/class/net)" = lo && test ! -e node_modules/sum-built.cjs && mkdir -p node_modules "$PRAXIS_EVIDENCE" && cp sum.cjs node_modules/sum-built.cjs && node --check node_modules/sum-built.cjs && printf 'built sum.cjs\n' > "$PRAXIS_EVIDENCE/build.txt"`},
		{Name: "Test built fixture", Kind: "unit", TimeoutSeconds: 60, Command: `test ! -e /auth/credential.json && test "$(ls /sys/class/net)" = lo && node -e 'const assert = require("node:assert/strict"); assert.equal(require("./node_modules/sum-built.cjs").sum(2,3),5)' && node --test && mkdir -p "$PRAXIS_EVIDENCE" && printf 'built output and independent tests verified\n' > "$PRAXIS_EVIDENCE/tests.txt"`},
	}
	if err := e.Store.Put("product", d.ProductID, d.Product); err != nil {
		t.Fatal(err)
	}
	for _, stage := range []core.Stage{core.Analysis, core.Development, core.Testing} {
		if d.Stage != stage {
			t.Fatalf("expected %s, got %s", stage, d.Stage)
		}
		if stage == core.Testing {
			a.Harness, a.AuthMode = "codex", "api_key"
		}
		if err := e.Step(context.Background(), d, stageAgent(a, stage)); err != nil {
			t.Fatalf("%s: %v", stage, err)
		}
		if err := e.Store.Put("demand", d.ID, d); err != nil {
			t.Fatal(err)
		}
	}
	if d.Stage != core.Review || d.TestedSHA != d.CandidateSHA || d.ReviewedSHA != "" || pub.calls != 0 || len(x.testingRuns) != 1 || len(x.checkCandidates) != 2 {
		t.Fatalf("first round did not execute and validate independently: demand=%+v tests=%v gates=%v", d, x.testingRuns, x.checkCandidates)
	}
	candidate := d.CandidateSHA
	var origin core.Run
	if err := e.Store.Get("run", x.testingRuns[0], &origin); err != nil {
		t.Fatal(err)
	}
	if origin.Status != "passed" || origin.GateReuse == nil || origin.GateReuse.Status != "executed" || origin.OutputSHA != candidate || len(origin.Checks) != 2 {
		t.Fatalf("first round not reusable: %+v", origin)
	}
	for _, sha := range x.checkCandidates {
		if sha != candidate {
			t.Fatal("gate executed against another candidate", sha, candidate)
		}
	}
	cache, err := e.Store.GateReuse(d.ID)
	if err != nil {
		t.Fatalf("real Docker round did not produce cache: %v; result=%+v", err, origin.GateReuse)
	}
	// A new tester session produces its own report on exactly the same candidate.
	// Neither the existing TestedSHA nor a review stamp can grant this pass.
	d.Stage, d.Status, d.TestedSHA, d.ReviewedSHA = core.Testing, "running", "", ""
	if err := e.Step(context.Background(), d, stageAgent(a, core.Testing)); err != nil {
		t.Fatal(err)
	}
	if len(x.testingRuns) != 2 || x.testingRuns[0] == x.testingRuns[1] || len(x.checkCandidates) != 2 {
		t.Fatalf("tester was reused or gates ran during the hit: tests=%v gates=%v", x.testingRuns, x.checkCandidates)
	}
	if d.CandidateSHA != candidate || d.TestedSHA != candidate || d.ReviewedSHA != "" || d.Stage != core.Review || pub.calls != 0 {
		t.Fatalf("reuse changed the candidate or borrowed approval: %+v", d)
	}
	var hit core.Run
	if err := e.Store.Get("run", x.testingRuns[1], &hit); err != nil {
		t.Fatal(err)
	}
	if hit.Status != "passed" || hit.InputSHA != candidate || hit.OutputSHA != candidate || hit.Report == nil || hit.Report.Verdict != "passed" || len(hit.Report.Evidence) == 0 || hit.GateReuse == nil || hit.GateReuse.Status != "reused" || hit.GateReuse.SourceRunID != origin.ID || len(hit.Checks) != len(origin.Checks) {
		t.Fatalf("new tester report or reuse provenance missing: %+v", hit)
	}
	if hit.AgentID == a.ID || hit.AgentID != origin.AgentID {
		t.Fatal("tester independence or identity changed", hit.AgentID, origin.AgentID, a.ID)
	}
	for i, c := range hit.Checks {
		if !c.Passed || c.Reused == nil || c.Reused.RunID != origin.ID || c.Reused.CandidateSHA != candidate || c.Reused.FinishedAt != origin.FinishedAt || c.DurationMS != 0 || c.Reused.DurationMS != origin.Checks[i].DurationMS || len(c.Artifacts) != 1 {
			t.Fatalf("gate provenance incomplete: %+v", c)
		}
		for _, rel := range c.Artifacts {
			before, err := os.ReadFile(filepath.Join(e.Root, "runs", origin.ID, "output", filepath.FromSlash(rel)))
			if err != nil {
				t.Fatal(err)
			}
			after, err := os.ReadFile(filepath.Join(e.Root, "runs", hit.ID, "output", filepath.FromSlash(rel)))
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("reused evidence differs from the validated origin", rel, err)
			}
		}
	}
	for _, id := range x.testingRuns {
		events, err := runner.ReadActivity(runner.ActivityPath(e.Root, id), 0, 1000)
		if err != nil || len(events) < 2 || events[len(events)-1].Kind != "result" {
			t.Fatalf("new real tester session has no completed activity: %s %v", id, err)
		}
		for _, name := range []string{"auth", "workspace", "gates"} {
			if _, err := os.Stat(filepath.Join(e.Root, "runs", id, name)); !os.IsNotExist(err) {
				t.Fatal("disposable state survived the run", id, name, err)
			}
		}
	}
	afterCache, err := e.Store.GateReuse(d.ID)
	if err != nil || !bytes.Equal(cache, afterCache) {
		t.Fatal("cache hit replaced its origin or extended its validity", err)
	}
}

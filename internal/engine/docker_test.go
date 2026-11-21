package engine

import (
	"context"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"github.com/junsoft/orquestrador-harness/internal/runner"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDockerPipeline(t *testing.T) {
	if os.Getenv("ORCH_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	e, d, a, _, pub := fixture(t)
	e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
	d.Product.Checks = []core.Check{{Name: "Unit + credential isolation", Kind: "unit", Command: "test ! -e /auth/credential.json && node --test", TimeoutSeconds: 60}}
	for i := 0; i < 5; i++ {
		stage := d.Stage
		if stage == core.Testing {
			a.Harness = "codex"
			a.AuthMode = "api_key"
		}
		if stage == core.Review {
			a.Harness = "claude"
			a.AuthMode = "claude_oauth"
		}
		if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
			t.Fatalf("%s: %v", stage, err)
		}
		e.Store.Put("demand", d.ID, d)
	}
	if d.Status != "pr_open" || pub.calls != 1 {
		t.Fatal(*d)
	}
	if _, err := os.Stat(filepath.Join(d.Workspace, "independent.test.cjs")); err != nil {
		t.Fatal("independent tests missing", err)
	}
	runs, _ := e.Store.Runs(d.ID)
	for _, r := range runs {
		if _, err := os.Stat(filepath.Join(e.Root, "runs", r.ID, "auth")); !os.IsNotExist(err) {
			t.Fatal("credential directory survived run")
		}
		// The adapter streamed normalized activity, ending with the report.
		events, err := runner.ReadActivity(runner.ActivityPath(e.Root, r.ID), 0, 1000)
		if err != nil || len(events) < 2 || events[0].Kind != "info" || events[len(events)-1].Kind != "result" {
			t.Fatalf("%s activity: %+v %v", r.Stage, events, err)
		}
		if log, _ := os.ReadFile(filepath.Join(e.Root, "runs", r.ID, "run.log")); len(log) == 0 || strings.Contains(string(log), runner.ActivityPrefix) {
			t.Fatalf("%s run.log: %s", r.Stage, log)
		}
	}
}

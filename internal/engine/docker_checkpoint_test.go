package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

type checkpointDocker struct {
	*runner.Docker
	mode string
}

func (d *checkpointDocker) Execute(ctx context.Context, r runner.Request) (runner.Result, error) {
	r.Prompt += "\n[checkpoint-mode:" + d.mode + "]\n"
	return d.Docker.Execute(ctx, r)
}

func TestDockerDevelopmentCheckpoint(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker test with fake harness image")
	}
	for _, mode := range []string{"blocked", "json"} {
		t.Run(mode, func(t *testing.T) {
			e, d, a, _, pub := fixture(t)
			step(t, e, d, a)
			before := d.CandidateSHA
			r := &checkpointDocker{Docker: &runner.Docker{Root: e.Root, Instance: "checkpoint-" + core.ID()[:8]}, mode: mode}
			e.Runner = r
			a.Harness = "codex"
			a.AuthMode = "api_key"
			if err := e.Step(context.Background(), d, a); err == nil {
				t.Fatal("failed fake harness passed")
			}
			if d.Checkpoint == nil || d.CandidateSHA != before || d.TestedSHA != "" || d.ReviewedSHA != "" || pub.calls != 0 {
				t.Fatalf("checkpoint not isolated: %+v", d)
			}
			if _, err := os.Stat(filepath.Join(d.Workspace, "checkpoint-work.txt")); !os.IsNotExist(err) {
				t.Fatal("unapproved code reached canonical")
			}
			r.mode = "restore"
			if err := e.Step(context.Background(), d, a); err != nil {
				t.Fatal(err)
			}
			if d.Stage != core.Testing || d.Checkpoint != nil || d.TestedSHA != "" || d.ReviewedSHA != "" || pub.calls != 0 {
				t.Fatal("restore promoted approval")
			}
			if data, err := os.ReadFile(filepath.Join(d.Workspace, "checkpoint-work.txt")); err != nil || string(data) != "unfinished fixture work\n" {
				t.Fatal("validated delivery lost restored work", err)
			}
		})
	}
}

package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

func TestDockerProductHealthAndManualBaseline(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test with the fake harness image")
	}
	for _, automatic := range []bool{true, false} {
		name := "manual_without_health_policy"
		if automatic {
			name = "automatic_hermetic"
		}
		t.Run(name, func(t *testing.T) {
			e, demand, _, _, publisher := fixture(t)
			e.Runner = &runner.Router{Linux: &runner.Docker{Root: e.Root, Instance: "baseline-" + core.ID()[:8]}, Windows: &fakeRunner{}}
			demand.Product.Platform = "linux"
			network := ""
			if automatic {
				demand.Product.Health = &core.HealthPolicy{Enabled: true, Hermetic: true, EnvironmentVersion: "baseline-fixtures-v1", ContextFiles: []string{"README.md"}, MaxRunsPerDay: 4, MaxSecondsPerDay: 600, MaxRunSeconds: 120}
				network = "test \"$(ls /sys/class/net)\" = lo && "
			}
			demand.Product.Checks = []core.Check{
				{Name: "build", Kind: "build", TimeoutSeconds: 30, Command: network + "test ! -e /auth/credential.json && test ! -e built-output && test \"$(cat README.md)\" = 'test product' && printf 'built baseline' > built-output"},
				{Name: "unit", Kind: "unit", TimeoutSeconds: 30, Command: network + "test ! -e /auth/credential.json && test \"$(cat built-output)\" = 'built baseline' && printf 'guest modification' > README.md && mkdir -p \"$PRAXIS_EVIDENCE\" && printf 'observed independently' > \"$PRAXIS_EVIDENCE/observed.txt\""},
			}
			if err := e.Store.Put("product", demand.ProductID, demand.Product); err != nil {
				t.Fatal(err)
			}
			if err := e.Git.Prepare(context.Background(), demand, ""); err != nil {
				t.Fatal(err)
			}
			demand.Status = "failed"
			if err := e.Store.Put("demand", demand.ID, demand); err != nil {
				t.Fatal(err)
			}
			var observed core.Run
			attempts := 2
			if automatic {
				attempts = 1
				e.enqueueHealth(*demand, demand.Product, "docker-observation", "event")
				healthTickWait(e)
				jobs := e.ProductHealth(demand.ProductID)
				if len(jobs) != 1 || jobs[0].Status != "complete" || jobs[0].Result != "positive" || jobs[0].ChargeSeconds != 120 {
					t.Fatalf("health job did not complete: %+v", jobs)
				}
				if err := e.Store.Get("run", jobs[0].RunID, &observed); err != nil {
					t.Fatal(err)
				}
			} else {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				defer cancel()
				var reason string
				observed, reason = e.runBaseline(ctx, *demand, core.ID(), demand.TargetSHA, core.ProofStage, attempts)
				if reason != "" {
					t.Fatal(reason, observed.Checks)
				}
			}
			if observed.Status != "done" || observed.InputSHA != demand.TargetSHA || observed.DemandID != observed.ID || observed.Report != nil || len(observed.Checks) != 2*attempts {
				t.Fatalf("baseline provenance is incomplete: %+v", observed)
			}
			var previousImage string
			for i, check := range observed.Checks {
				if !check.Passed || check.DurationComplete == nil || !*check.DurationComplete || check.Attempt != i/2+1 || check.Environment == nil || !strings.HasPrefix(check.Environment.Image, "sha256:") || check.Environment.Comparable != automatic {
					t.Fatalf("baseline result is incomplete: %+v", check)
				}
				if previousImage != "" && check.Environment.Image != previousImage {
					t.Fatal("image changed between baseline attempts")
				}
				previousImage = check.Environment.Image
				if check.Name == "unit" {
					if len(check.Artifacts) != 1 {
						t.Fatal("baseline evidence missing", check.Artifacts)
					}
					b, err := os.ReadFile(filepath.Join(e.Root, "runs", observed.ID, "output", filepath.FromSlash(check.Artifacts[0])))
					if err != nil || string(b) != "observed independently" {
						t.Fatal("baseline evidence not preserved", err)
					}
				}
			}
			for _, dir := range []string{"gates", "baseline-source"} {
				if _, err := os.Stat(filepath.Join(e.Root, "runs", observed.ID, dir)); !os.IsNotExist(err) {
					t.Fatal("disposable baseline survived", dir, err)
				}
			}
			b, err := os.ReadFile(filepath.Join(demand.Workspace, "README.md"))
			if err != nil || string(b) != "test product\n" {
				t.Fatal("baseline changed canonical worktree", err)
			}
			got := load(t, e, demand.ID)
			if got.TestedSHA != "" || got.ReviewedSHA != "" || got.PRURL != "" || got.Status != "failed" || publisher.calls != 0 {
				t.Fatal("baseline approved or advanced the candidate")
			}
			if runs, err := e.Store.Runs(demand.ID); err != nil || len(runs) != 0 {
				t.Fatal("baseline entered candidate approval history", err)
			}
		})
	}
}

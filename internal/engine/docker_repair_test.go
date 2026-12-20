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

// The correction of a report in the session of its stage (decision 84), with real containers
// and the adapter of this tree. The tester delivers a report the controller refuses; the
// session is reopened in a second container, which finds the conversation and the output of
// the first; the corrected report is accepted and the stage is not done again.
func TestDockerReportCorrectedInTheSession(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	for harness, mode := range map[string]string{"claude": "claude_oauth", "codex": "api_key"} {
		t.Run(harness, func(t *testing.T) {
			e, d, a, _, _ := fixture(t)
			e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
			d.Product.Checks = []core.Check{{Name: "Unit", Kind: "unit", Command: "node --test", TimeoutSeconds: 60}}
			d.Description += " [parecer-recusado]"
			for d.Stage != core.Review {
				if d.Stage == core.Testing {
					a.Harness, a.AuthMode = harness, mode
				}
				stage := d.Stage
				if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
					t.Fatalf("%s: %v", stage, err)
				}
				e.Store.Put("demand", d.ID, d)
			}
			run := lastRun(t, e, d)
			if run.Stage != core.Testing || run.Status != "passed" || len(run.Repairs) != 1 || run.Repairs[0].Result != "corrected" || !strings.Contains(run.Repairs[0].Refusal, "evidência do achado TST-01") {
				t.Fatalf("%s %s %+v", run.Stage, run.Status, run.Repairs)
			}
			if len(d.FindingsLedger) != 1 || d.FindingsLedger[0].Evidence != "node --test" || d.FindingsLedger[0].State != "confirmed" {
				t.Fatalf("%+v", d.FindingsLedger)
			}
			root := filepath.Join(e.Root, "runs", run.ID)
			// The raw conversation and the credential do not outlive the run.
			for _, gone := range []string{runner.SessionDir, "auth"} {
				if _, err := os.Stat(filepath.Join(root, gone)); !os.IsNotExist(err) {
					t.Fatal(gone, "survived the run:", err)
				}
			}
			// One record of the run: the reopening continues the log and the numbering of the events.
			events, err := runner.ReadActivity(runner.ActivityPath(e.Root, run.ID), 0, 1000)
			if err != nil {
				t.Fatal(err)
			}
			var titles []string
			results := 0
			for i, ev := range events {
				if ev.Seq != i+1 {
					t.Fatalf("event %d has seq %d", i, ev.Seq)
				}
				titles = append(titles, ev.Kind+" "+ev.Title)
				if ev.Kind == "result" {
					results++
				}
			}
			all := strings.Join(titles, "\n")
			if results != 2 || !strings.Contains(all, "iniciada") || !strings.Contains(all, "reaberta") || !strings.Contains(all, "cat /out/evidencia-da-etapa.txt") || events[len(events)-1].Kind != "result" {
				t.Fatal(all)
			}
			log, _ := os.ReadFile(filepath.Join(root, "run.log"))
			// What the stage ran and what the reopening ran, in this order.
			if stage, reopening := strings.Index(string(log), "node --test"), strings.Index(string(log), "cat /out/evidencia-da-etapa.txt"); stage < 0 || reopening < stage {
				t.Fatalf("run.log does not hold both sessions:\n%s", log)
			}
			// The stage ran once: one run of testing, and its evidence is in the output.
			runs, _ := e.Store.Runs(d.ID)
			testing := 0
			for _, r := range runs {
				if r.Stage == core.Testing {
					testing++
				}
			}
			if _, err := os.Stat(filepath.Join(root, "output", "evidencia-da-etapa.txt")); err != nil || testing != 1 {
				t.Fatal(testing, err)
			}
		})
	}
}

// The partial delivery (decision 85), with real containers and the adapter of this tree. The
// tester never finishes: the time of its agent ends and its container is killed in the middle
// of the work. The session is reopened in a second container, which finds the conversation and
// the output of the first and delivers what it had proved: a defect, which goes back to
// development. The stage is not lost and the demand does not stop.
func TestDockerStageOutOfTimeDeliversAPartialReport(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	for harness, mode := range map[string]string{"claude": "claude_oauth", "codex": "api_key"} {
		t.Run(harness, func(t *testing.T) {
			e, d, a, _, _ := fixture(t)
			e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
			d.Product.Checks = []core.Check{{Name: "Unit", Kind: "unit", Command: "node --test", TimeoutSeconds: 60}}
			d.Description += " [agente-sem-fim]"
			for d.Stage != core.Testing {
				stage := d.Stage
				if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
					t.Fatalf("%s: %v", stage, err)
				}
				e.Store.Put("demand", d.ID, d)
			}
			a.Harness, a.AuthMode = harness, mode
			// 5 "minutes" of the fixture: 20 s for the agent of the stage.
			stageMinute = 4 * time.Second
			defer func() { stageMinute = time.Minute }()
			started := time.Now()
			if err := e.Step(context.Background(), d, stageAgent(a, core.Testing)); err != nil {
				t.Fatal(err)
			}
			if spent := time.Since(started); spent < 20*time.Second || spent > 90*time.Second {
				t.Fatal("the stage did not end by the time of its agent:", spent)
			}
			run := lastRun(t, e, d)
			if run.Stage != core.Testing || run.Status != "changes_requested" || run.Partial == nil || run.Partial.Result != "delivered" || run.Report == nil || !strings.HasPrefix(run.Report.Summary, "Parcial:") {
				t.Fatalf("%s %s %+v", run.Stage, run.Status, run.Partial)
			}
			if d.Stage != core.Development || d.Iteration != 2 || len(d.FindingsLedger) != 1 || d.FindingsLedger[0].State != "open" || d.FindingsLedger[0].Evidence != "evidencia-da-etapa.txt" {
				t.Fatalf("%s %d %+v", d.Stage, d.Iteration, d.FindingsLedger)
			}
			root := filepath.Join(e.Root, "runs", run.ID)
			for _, gone := range []string{runner.SessionDir, "auth"} {
				if _, err := os.Stat(filepath.Join(root, gone)); !os.IsNotExist(err) {
					t.Fatal(gone, "survived the run:", err)
				}
			}
			// What the killed container wrote is the evidence the partial report cites.
			if b, err := os.ReadFile(filepath.Join(root, "output", "evidencia-da-etapa.txt")); err != nil || !strings.Contains(string(b), "antes de o tempo acabar") {
				t.Fatal(string(b), err)
			}
			log, _ := os.ReadFile(filepath.Join(root, "run.log"))
			if stage, reopening := strings.Index(string(log), "node --test"), strings.Index(string(log), "cat /out/evidencia-da-etapa.txt"); stage < 0 || reopening < stage {
				t.Fatalf("run.log does not hold both sessions:\n%s", log)
			}
			if events := partialEvents(t, e, d); len(events) != 1 {
				t.Fatal(events)
			}
		})
	}
}

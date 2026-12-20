package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
)

type checkpointRunner struct {
	*fakeRunner
	execute func(context.Context, runner.Request) (runner.Result, error)
}

func (r *checkpointRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	return r.execute(ctx, req)
}

func TestCheckpointBlockedAndInvalidReportsStayUnapproved(t *testing.T) {
	for _, failure := range []string{"blocked", "invalid report", "invalid JSON"} {
		t.Run(failure, func(t *testing.T) {
			e, d, a, f, pub := fixture(t)
			step(t, e, d, a)
			before := d.CandidateSHA
			e.Runner = &checkpointRunner{fakeRunner: f, execute: func(ctx context.Context, req runner.Request) (runner.Result, error) {
				os.WriteFile(filepath.Join(req.Workspace, "unfinished.txt"), []byte("work to resume\n"), 0600)
				if failure == "invalid JSON" {
					return runner.Result{}, errors.New("parecer JSON inválido")
				}
				report := core.Report{Verdict: "blocked", Summary: "need more work"}
				if failure == "invalid report" {
					report.Verdict = "not-a-verdict"
				}
				return runner.Result{Report: report}, nil
			}}
			if err := e.Step(context.Background(), d, a); err == nil {
				t.Fatal("failure passed")
			}
			if d.Checkpoint == nil || d.CheckpointResult.Status != "saved" || d.CandidateSHA != before || d.TestedSHA != "" || d.ReviewedSHA != "" || d.Stage != core.Development || pub.calls != 0 {
				t.Fatalf("unsafe result: %+v", d)
			}
			if _, err := os.Stat(filepath.Join(d.Workspace, "unfinished.txt")); !os.IsNotExist(err) {
				t.Fatal("checkpoint reached canonical")
			}
			firstID := d.Checkpoint.RunID
			e.Runner = &checkpointRunner{fakeRunner: f, execute: func(ctx context.Context, req runner.Request) (runner.Result, error) {
				if req.Run.ID == firstID {
					t.Fatal("session reused")
				}
				if got, _ := os.ReadFile(filepath.Join(req.Workspace, "unfinished.txt")); string(got) != "work to resume\n" {
					t.Fatal("work not restored")
				}
				return f.Execute(ctx, req)
			}}
			if err := e.Step(context.Background(), d, a); err != nil {
				t.Fatal(err)
			}
			if d.Stage != core.Testing || d.Checkpoint != nil || d.TestedSHA != "" || d.ReviewedSHA != "" {
				t.Fatalf("bad resume: %+v", d)
			}
			if got, _ := os.ReadFile(filepath.Join(d.Workspace, "unfinished.txt")); string(got) != "work to resume\n" {
				t.Fatal("validated delivery lost restored code")
			}
		})
	}
}

func TestCheckpointTimeoutAndFailedCollectionKeepLastValid(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	step(t, e, d, a)
	ctx, cancel := context.WithCancel(context.Background())
	e.Runner = &checkpointRunner{fakeRunner: f, execute: func(_ context.Context, req runner.Request) (runner.Result, error) {
		os.WriteFile(filepath.Join(req.Workspace, "unfinished.txt"), []byte("recoverable\n"), 0600)
		cancel()
		return runner.Result{}, context.Canceled
	}}
	if err := e.Step(ctx, d, a); !errors.Is(err, context.Canceled) {
		t.Fatal("original cancellation lost:", err)
	}
	if d.Checkpoint == nil {
		t.Fatal("cancelled stage lost collection")
	}
	prior := *d.Checkpoint
	e.Runner = &checkpointRunner{fakeRunner: f, execute: func(_ context.Context, req runner.Request) (runner.Result, error) {
		os.WriteFile(filepath.Join(req.Workspace, "unfinished.txt"), []byte("test-secret-not-real\n"), 0600)
		os.WriteFile(filepath.Join(req.Progress, "parcial.patch"), []byte("test-secret-not-real\n"), 0600)
		return runner.Result{}, context.DeadlineExceeded
	}}
	if err := e.Step(context.Background(), d, a); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if d.Checkpoint == nil || *d.Checkpoint != prior || d.CheckpointResult.Status != "unavailable" {
		t.Fatal("last valid checkpoint replaced")
	}
	if _, err := os.Stat(filepath.Join(runner.ProgressDir(e.Root, *d), "parcial.patch")); !os.IsNotExist(err) {
		t.Fatal("raw secret patch retained")
	}
}

func TestCheckpointWrongScopeNeverReachesAgent(t *testing.T) {
	for _, scope := range []string{"demand", "stage", "candidate", "tree", "iteration", "digest", "manifest", "testing", "review"} {
		t.Run(scope, func(t *testing.T) {
			e, d, a, f, _ := fixture(t)
			step(t, e, d, a)
			e.Runner = &checkpointRunner{fakeRunner: f, execute: func(_ context.Context, req runner.Request) (runner.Result, error) {
				os.WriteFile(filepath.Join(req.Workspace, "unfinished.txt"), []byte("private development\n"), 0600)
				return runner.Result{}, errors.New("interrupted")
			}}
			if err := e.Step(context.Background(), d, a); err == nil || d.Checkpoint == nil {
				t.Fatal(err)
			}
			switch scope {
			case "demand":
				d.Checkpoint.DemandID = core.ID()
			case "stage":
				d.Checkpoint.Stage = core.Testing
			case "candidate":
				d.Checkpoint.CandidateSHA = strings.Repeat("a", 40)
			case "tree":
				d.Checkpoint.BaseTree = strings.Repeat("b", 40)
			case "iteration":
				d.Checkpoint.Iteration++
			case "digest":
				d.Checkpoint.Digest = "wrong"
			case "manifest":
				os.WriteFile(filepath.Join(e.Root, "checkpoints", d.ID, d.Checkpoint.ID, "manifest.json"), []byte("{}"), 0600)
			case "testing":
				d.Stage = core.Testing
			case "review":
				d.Stage = core.Review
			}
			e.Runner = &checkpointRunner{fakeRunner: f, execute: func(_ context.Context, req runner.Request) (runner.Result, error) {
				if _, err := os.Stat(filepath.Join(req.Workspace, "unfinished.txt")); !os.IsNotExist(err) {
					t.Fatal("wrong checkpoint restored")
				}
				return runner.Result{}, errors.New("stop")
			}}
			if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err == nil {
				t.Fatal("stop passed")
			}
		})
	}
}

// With the sessions per role off: with them, the notes are the role's and carry over from one
// commit to the next (decision 89); the prompt says the commit of each entry.
func TestCheckpointUsesCurrentBaseAfterIntegrationWithoutNewIteration(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	set := core.DefaultSettings
	set.RoleSessions = "off"
	e.Store.Put(core.SettingsKind, core.SettingsID, set)
	step(t, e, d, a)
	oldIteration := d.Iteration
	var previousProgress string
	e.Runner = &checkpointRunner{fakeRunner: f, execute: func(_ context.Context, req runner.Request) (runner.Result, error) {
		previousProgress = req.Progress
		os.WriteFile(filepath.Join(req.Workspace, "unfinished.txt"), []byte("old base\n"), 0600)
		os.WriteFile(filepath.Join(req.Progress, "andamento.md"), []byte("old notes"), 0600)
		return runner.Result{}, errors.New("stop")
	}}
	e.Step(context.Background(), d, a)
	os.WriteFile(filepath.Join(d.Workspace, "integration.txt"), []byte("new candidate\n"), 0600)
	gitops.Run(context.Background(), d.Workspace, "", "", nil, "add", ".")
	gitops.Run(context.Background(), d.Workspace, "", "", nil, "commit", "-m", "new candidate")
	d.CandidateSHA, _ = gitops.Head(context.Background(), d.Workspace)
	e.Runner = &checkpointRunner{fakeRunner: f, execute: func(_ context.Context, req runner.Request) (runner.Result, error) {
		if req.Progress == previousProgress || req.Demand.Iteration != oldIteration {
			t.Fatal("progress base not separated")
		}
		if _, err := os.Stat(filepath.Join(req.Progress, "andamento.md")); !os.IsNotExist(err) {
			t.Fatal("old-base notes delivered")
		}
		if _, err := os.Stat(filepath.Join(req.Workspace, "unfinished.txt")); !os.IsNotExist(err) {
			t.Fatal("old-base patch delivered")
		}
		return runner.Result{}, errors.New("stop")
	}}
	if err := e.Step(context.Background(), d, a); err == nil {
		t.Fatal("stop passed")
	}
}

func TestCheckpointPersistsThroughTickPauseAndShutdown(t *testing.T) {
	for _, action := range []string{"pause", "shutdown"} {
		t.Run(action, func(t *testing.T) {
			e, d, a, f, _ := fixture(t)
			step(t, e, d, a)
			for _, stage := range []core.Stage{core.Development, core.Testing, core.Review} {
				account := stageAgent(a, stage)
				e.Store.Put("agent", account.ID, account)
			}
			d.Status = "queued"
			e.Store.Put("demand", d.ID, d)
			started := make(chan struct{})
			e.Runner = &checkpointRunner{fakeRunner: f, execute: func(ctx context.Context, req runner.Request) (runner.Result, error) {
				os.WriteFile(filepath.Join(req.Workspace, "unfinished.txt"), []byte("durable work\n"), 0600)
				close(started)
				<-ctx.Done()
				return runner.Result{}, ctx.Err()
			}}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			e.Tick(ctx)
			select {
			case <-started:
			case <-time.After(10 * time.Second):
				t.Fatal("stage did not start")
			}
			if action == "pause" {
				if err := e.Control(d.ID, "pause", "Operator"); err != nil {
					t.Fatal(err)
				}
			} else {
				cancel()
			}
			e.wg.Wait()
			var saved core.Demand
			if err := e.Store.Get("demand", d.ID, &saved); err != nil {
				t.Fatal(err)
			}
			if saved.Checkpoint == nil || saved.CandidateSHA != d.CandidateSHA || saved.TestedSHA != "" || saved.ReviewedSHA != "" {
				t.Fatalf("checkpoint not persisted: %+v", saved)
			}
			if action == "pause" && saved.Status != "paused" {
				t.Fatal("human pause lost", saved.Status)
			}
			id := saved.Checkpoint.ID
			private := filepath.Join(e.Root, "runs", saved.Checkpoint.RunID, "checkpoint-base")
			os.MkdirAll(private, 0700)
			os.WriteFile(filepath.Join(private, "abandoned"), []byte("discard"), 0600)
			if err := e.Recover(context.Background()); err != nil {
				t.Fatal(err)
			}
			if err := e.Store.Get("demand", d.ID, &saved); err != nil {
				t.Fatal(err)
			}
			if saved.Checkpoint == nil || saved.Checkpoint.ID != id {
				t.Fatal("restart lost last valid checkpoint")
			}
			if _, err := os.Stat(private); !os.IsNotExist(err) {
				t.Fatal("restart retained private scratch repository")
			}
			if action == "shutdown" && saved.Status != "queued" {
				t.Fatal("interrupted stage did not requeue", saved.Status)
			}
		})
	}
}

func TestCheckpointVMFallbackUsesOnlyCurrentRunPatch(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	step(t, e, d, a)
	progress := runner.ProgressDir(e.Root, *d)
	os.MkdirAll(progress, 0700)
	os.WriteFile(filepath.Join(progress, "parcial.patch"), []byte("legacy unbound patch"), 0600)
	e.Runner = &checkpointRunner{fakeRunner: f, execute: func(ctx context.Context, req runner.Request) (runner.Result, error) {
		if _, err := os.Stat(filepath.Join(req.Progress, "parcial.patch")); !os.IsNotExist(err) {
			t.Fatal("legacy patch delivered")
		}
		os.WriteFile(filepath.Join(req.Workspace, "unfinished.txt"), []byte("new VM checkpoint\n"), 0600)
		base, err := gitops.Head(ctx, req.Workspace)
		if err != nil {
			return runner.Result{}, err
		}
		patch, _, err := gitops.Changes(ctx, req.Workspace, base)
		if err != nil {
			return runner.Result{}, err
		}
		os.WriteFile(filepath.Join(req.Progress, "parcial.patch"), patch, 0600)
		// The incomplete VM delivery must not be considered, even if it changed host files.
		os.WriteFile(filepath.Join(req.Workspace, "unfinished.txt"), []byte("test-secret-not-real"), 0600)
		return runner.Result{CheckpointPatchOnly: true}, errors.New("VM unavailable")
	}}
	if err := e.Step(context.Background(), d, a); err == nil || d.Checkpoint == nil {
		t.Fatal("current VM patch not recovered", err)
	}
	e.Runner = &checkpointRunner{fakeRunner: f, execute: func(_ context.Context, req runner.Request) (runner.Result, error) {
		if got, _ := os.ReadFile(filepath.Join(req.Workspace, "unfinished.txt")); string(got) != "new VM checkpoint\n" {
			t.Fatal("wrong VM fallback applied", string(got))
		}
		return runner.Result{}, errors.New("stop")
	}}
	if err := e.Step(context.Background(), d, a); err == nil {
		t.Fatal("stop passed")
	}
}

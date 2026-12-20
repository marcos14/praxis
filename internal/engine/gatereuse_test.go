package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

type reuseRunner struct {
	*fakeRunner
	identity                string
	checks, tests, sessions int
	checkErr                error
	badEvidence             bool
}

func (f *reuseRunner) PrepareGateReuse(ctx context.Context, d core.Demand) (context.Context, string, error) {
	return ctx, f.identity, nil
}
func (f *reuseRunner) OpenGates(context.Context, core.Demand, string) (runner.GateSession, error) {
	f.sessions++
	return nil, nil
}
func (f *reuseRunner) Execute(ctx context.Context, r runner.Request) (runner.Result, error) {
	if r.Run.Stage == core.Testing {
		f.tests++
	}
	return f.fakeRunner.Execute(ctx, r)
}
func (f *reuseRunner) Check(ctx context.Context, d core.Demand, ws string, c core.Check, live io.Writer) (core.CheckResult, error) {
	f.checks++
	res := core.CheckResult{Name: c.Name, Kind: c.Kind, Command: c.Command, Passed: f.checkErr == nil, Output: "checked", DurationMS: 100}
	if f.checkErr != nil {
		return res, f.checkErr
	}
	if c.Kind == "build" {
		if _, err := os.Stat(filepath.Join(ws, "build.out")); !os.IsNotExist(err) {
			return res, errors.New("dirty build input")
		}
		if err := os.WriteFile(filepath.Join(ws, "build.out"), []byte(d.ID), 0600); err != nil {
			return res, err
		}
	} else {
		b, err := os.ReadFile(filepath.Join(ws, "build.out"))
		if err != nil || string(b) != d.ID {
			return res, errors.New("build output absent or from another demand")
		}
	}
	if err := os.MkdirAll(filepath.Join(ws, core.EvidenceDir), 0700); err != nil {
		return res, err
	}
	evidence := []byte("validated text evidence")
	if f.badEvidence {
		evidence = []byte{0, 1, 2, 3}
	}
	if err := os.WriteFile(filepath.Join(ws, core.EvidenceDir, "result.txt"), evidence, 0600); err != nil {
		return res, err
	}
	return res, nil
}

func reuseFixture(t *testing.T) (*Engine, *core.Demand, core.Agent, *reuseRunner) {
	t.Helper()
	e, d, a, f, _ := fixture(t)
	d.Product.Platform = "linux"
	// About the round at the end of testing: without the checks once per commit (decision 93).
	setCommitChecks(e, "off")
	d.Product.GateReuse = &core.GateReusePolicy{Hermetic: true, EnvironmentVersion: "fixture-v1"}
	d.Product.Checks = []core.Check{{Name: "build", Kind: "build", Command: "compile", TimeoutSeconds: 60}, {Name: "unit", Kind: "unit", Command: "test", TimeoutSeconds: 60}}
	if err := e.Store.Put("product", d.ProductID, d.Product); err != nil {
		t.Fatal(err)
	}
	// This is the demand's own source, before preparation, not a copied worktree.
	source := filepath.Join(filepath.Dir(e.Root), "source")
	if err := os.WriteFile(filepath.Join(source, ".gitignore"), []byte("build.out\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", ".gitignore"}, {"commit", "-m", "ignore local build output"}, {"push", d.Product.RepoURL, "main"}} {
		if _, err := gitops.Run(context.Background(), source, "", "", nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	r := &reuseRunner{fakeRunner: f, identity: "environment-v1"}
	e.Runner = r
	return e, d, a, r
}
func runToCachedRound(t *testing.T, e *Engine, d *core.Demand, a core.Agent) core.Run {
	t.Helper()
	for _, stage := range []core.Stage{core.Analysis, core.Development, core.Testing} {
		if d.Stage != stage {
			t.Fatal("unexpected stage", d.Stage, stage)
		}
		if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(err)
		}
		if err := e.Store.Put("demand", d.ID, d); err != nil {
			t.Fatal(err)
		}
	}
	if d.Stage != core.Review {
		t.Fatalf("gates did not pass: %+v", d)
	}
	runs, err := e.Store.Runs(d.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range runs {
		if r.Stage == core.Testing {
			return r
		}
	}
	t.Fatal("testing run absent")
	return core.Run{}
}

func TestGateReuseRoundSurvivesRestartAndPreservesBuildDependencies(t *testing.T) {
	e, d, a, f := reuseFixture(t)
	origin := runToCachedRound(t, e, d, a)
	if _, err := e.Store.GateReuse(d.ID); err != nil {
		t.Fatalf("round was not cached: %v %+v", err, origin)
	}
	if f.checks != 2 || f.sessions != 1 {
		t.Fatal(f.checks, f.sessions)
	}
	if err := e.Store.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(filepath.Join(e.Root, "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	e = New(s, e.Vault, e.Git, f, e.Publisher, e.Root)
	// Vault's store also reconnects; no new credentials are generated.
	e.Vault, err = security.NewVault(e.Store, e.Root, "")
	if err != nil {
		t.Fatal(err)
	}
	d.Stage = core.Testing
	d.TestedSHA = ""
	d.ReviewedSHA = ""
	if err = e.Step(context.Background(), d, stageAgent(a, core.Testing)); err != nil {
		t.Fatal(err)
	}
	if f.checks != 2 || f.sessions != 1 || f.tests != 2 || d.TestedSHA != d.CandidateSHA || d.ReviewedSHA != "" {
		t.Fatal("partial reuse, missing new tester, or borrowed review", f.checks, f.sessions, f.tests, d.TestedSHA, d.ReviewedSHA)
	}
	runs, _ := e.Store.Runs(d.ID)
	for _, r := range runs {
		if r.ID == origin.ID || r.Stage != core.Testing {
			continue
		}
		if r.GateReuse == nil || r.GateReuse.Status != "reused" || r.GateReuse.SourceRunID != origin.ID || len(r.Checks) != 2 {
			t.Fatalf("missing provenance: %+v", r)
		}
		for _, c := range r.Checks {
			if c.Reused == nil || c.Reused.RunID != origin.ID || c.Reused.CandidateSHA != d.CandidateSHA || c.DurationMS != 0 || c.Reused.DurationMS != 100 {
				t.Fatal(c)
			}
			for _, p := range c.Artifacts {
				if _, err := os.Stat(filepath.Join(e.Root, "runs", r.ID, "output", filepath.FromSlash(p))); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func TestGateReuseEveryIdentityChangeMisses(t *testing.T) {
	e, d, a, f := reuseFixture(t)
	runToCachedRound(t, e, d, a)
	base := *d
	cases := map[string]func(*core.Demand){
		"candidate":     func(v *core.Demand) { v.CandidateSHA = v.BaseSHA },
		"base":          func(v *core.Demand) { v.BaseSHA = v.CandidateSHA },
		"target":        func(v *core.Demand) { v.TargetSHA = v.CandidateSHA },
		"target branch": func(v *core.Demand) { v.Product.TargetBranch = "other" },
		"demand":        func(v *core.Demand) { v.ID = core.ID() },
		"command":       func(v *core.Demand) { v.Product.Checks[0].Command += " changed" },
		"order": func(v *core.Demand) {
			v.Product.Checks[0], v.Product.Checks[1] = v.Product.Checks[1], v.Product.Checks[0]
		},
		"timeout":           func(v *core.Demand) { v.Product.Checks[0].TimeoutSeconds++ },
		"kind":              func(v *core.Demand) { v.Product.Checks[0].Kind = "unit" },
		"image environment": func(v *core.Demand) { f.identity = "environment-v2" },
		"version": func(v *core.Demand) {
			v.Product.GateReuse = &core.GateReusePolicy{Hermetic: true, EnvironmentVersion: "v2"}
			e.Store.Put("product", v.ProductID, v.Product)
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			v := base
			v.Product.Checks = append([]core.Check(nil), base.Product.Checks...)
			f.identity = "environment-v1"
			e.Store.Put("product", base.ProductID, base.Product)
			change(&v)
			r := core.Run{ID: core.ID()}
			_, reuse := e.prepareGateReuse(context.Background(), v, &r)
			if e.loadGateReuse(v, &r, reuse) {
				t.Fatal("changed identity reused a success")
			}
		})
	}
}

func TestGateReuseRefusesMutableOrIncompleteEnvironment(t *testing.T) {
	e, d, a, _ := reuseFixture(t)
	runToCachedRound(t, e, d, a)
	base := *d
	cases := map[string]func(*core.Demand) context.Context{
		"disabled": func(v *core.Demand) context.Context { v.Product.GateReuse = nil; return context.Background() },
		"windows":  func(v *core.Demand) context.Context { v.Product.Platform = "windows"; return context.Background() },
		"shared database": func(v *core.Demand) context.Context {
			v.Product.SharedResources = []core.SharedResource{{Name: "db", Capacity: 1}}
			return context.Background()
		},
		"external dependency": func(v *core.Demand) context.Context {
			v.Product.Checks[0].Kind = "integration"
			return context.Background()
		},
		"build source": func(v *core.Demand) context.Context {
			v.Product.Sources = []core.Source{{Use: "build"}}
			return context.Background()
		},
		"conditional": func(v *core.Demand) context.Context {
			v.Product.Checks[0].Paths = []string{"src/**"}
			return context.Background()
		},
		"version absent": func(v *core.Demand) context.Context {
			v.Product.GateReuse = &core.GateReusePolicy{Hermetic: true}
			return context.Background()
		},
		"loaded secret": func(v *core.Demand) context.Context {
			return runner.WithTestEnv(context.Background(), runner.TestEnv{"DB_PASSWORD": "sentinel-private-value"})
		},
		"rotated current secret": func(v *core.Demand) context.Context {
			p := base.Product
			p.TestEnvID = "opaque-vault-id"
			e.Store.Put("product", p.ID, p)
			return context.Background()
		},
		"current shared database": func(v *core.Demand) context.Context {
			p := base.Product
			p.SharedResources = []core.SharedResource{{Name: "db", Capacity: 1}}
			e.Store.Put("product", p.ID, p)
			return context.Background()
		},
		"revoked": func(v *core.Demand) context.Context {
			p := base.Product
			p.GateReuse = nil
			e.Store.Put("product", p.ID, p)
			return context.Background()
		},
		"waiver": func(v *core.Demand) context.Context {
			v.Preexisting = &core.PreexistingBlock{Items: []core.PreexistingItem{{Decision: core.PreexistingIgnore, Preexisting: core.Preexisting{Checks: []string{"unit"}}}}}
			return context.Background()
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			e.Store.Put("product", base.ProductID, base.Product)
			v := base
			v.Product.Checks = append([]core.Check(nil), base.Product.Checks...)
			ctx := change(&v)
			r := core.Run{ID: core.ID()}
			_, reuse := e.prepareGateReuse(ctx, v, &r)
			if reuse != nil {
				t.Fatal("environment was treated as reusable")
			}
			b, _ := json.Marshal(r)
			if strings.Contains(string(b), "sentinel-private-value") {
				t.Fatal("secret in refusal")
			}
		})
	}
}

func TestGateReuseNeverStoresIncompleteOrWaivedResults(t *testing.T) {
	e, d, a, _ := reuseFixture(t)
	origin := runToCachedRound(t, e, d, a)
	probe := core.Run{ID: core.ID()}
	_, reuse := e.prepareGateReuse(context.Background(), *d, &probe)
	cases := map[string]func(*core.Run){
		"failed":      func(r *core.Run) { r.Status = "failed" },
		"interrupted": func(r *core.Run) { r.Times.Interrupted = true },
		"timeout":     func(r *core.Run) { r.Checks[0].TimedOut = true },
		"skipped":     func(r *core.Run) { r.Checks[0].Skipped = true },
		"waived":      func(r *core.Run) { r.Checks[0].Waived = true },
		"failure":     func(r *core.Run) { r.Checks[0].Passed = false },
		"infra":       func(r *core.Run) { r.Checks[0].Failure = &core.CheckFailure{Reason: "infrastructure"} },
		"candidate":   func(r *core.Run) { r.OutputSHA = d.BaseSHA },
		"collect":     func(r *core.Run) { reuse.valid = false },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			e.Store.Delete("gate_reuse", d.ID)
			r := origin
			r.Checks = append([]core.CheckResult(nil), origin.Checks...)
			reuse.valid = true
			change(&r)
			e.saveGateReuse(*d, r, reuse)
			if _, err := e.Store.GateReuse(d.ID); err == nil {
				t.Fatal("invalid success cached")
			}
		})
	}
}

func TestGateReuseMissingOrChangedEvidenceExecutesFreshRound(t *testing.T) {
	for _, mode := range []string{"missing", "modified", "binary", "expired", "result"} {
		t.Run(mode, func(t *testing.T) {
			e, d, a, f := reuseFixture(t)
			origin := runToCachedRound(t, e, d, a)
			file := filepath.Join(e.Root, "runs", origin.ID, "output", filepath.FromSlash(origin.Checks[0].Artifacts[0]))
			switch mode {
			case "missing":
				os.Remove(file)
			case "modified":
				os.WriteFile(file, []byte("changed evidence"), 0600)
			case "binary":
				os.WriteFile(file, []byte{0, 1, 2}, 0600)
			case "expired":
				e.Store.DB.Exec("UPDATE documents SET created=? WHERE kind='gate_reuse'", time.Now().Add(-8*24*time.Hour).UTC().Format(time.RFC3339Nano))
			case "result":
				origin.Checks[0].Output = "altered"
				e.Store.Put("run", origin.ID, origin)
			}
			d.Stage = core.Testing
			d.TestedSHA = ""
			if err := e.Step(context.Background(), d, stageAgent(a, core.Testing)); err != nil {
				t.Fatal(err)
			}
			if f.checks != 4 || f.tests != 2 || d.Stage != core.Review {
				t.Fatal("miss did not execute complete fresh round", f.checks, f.tests, d.Stage)
			}
		})
	}
}

func TestGateReuseBinaryCollectionDoesNotBecomeSuccessCache(t *testing.T) {
	e, d, a, f := reuseFixture(t)
	f.badEvidence = true
	origin := runToCachedRound(t, e, d, a)
	if _, err := e.Store.GateReuse(d.ID); err == nil {
		t.Fatal("binary collection cached")
	}
	if origin.GateReuse == nil || !strings.Contains(origin.GateReuse.Reason, "não armazenada") {
		t.Fatal(origin.GateReuse)
	}
}

func TestGateReuseNewFailureWhileIneligibleInvalidatesOldSuccess(t *testing.T) {
	e, d, a, f := reuseFixture(t)
	runToCachedRound(t, e, d, a)
	old, err := e.Store.GateReuse(d.ID)
	if err != nil {
		t.Fatal(err)
	}
	frozen := d.Product
	current := frozen
	current.GateReuse = nil
	if err := e.Store.Put("product", current.ID, current); err != nil {
		t.Fatal(err)
	}
	f.checkErr = context.DeadlineExceeded
	d.Stage = core.Testing
	d.TestedSHA = ""
	if err := e.Step(context.Background(), d, stageAgent(a, core.Testing)); err != nil {
		t.Fatal(err)
	}
	if d.TestedSHA != "" {
		t.Fatal("failed round approved candidate")
	}
	// Simulate deletion failure/stale metadata restoration. A later run is a
	// durable barrier even though the old manifest itself still verifies.
	if err := e.Store.PutGateReuse(d.ID, old); err != nil {
		t.Fatal(err)
	}
	if err := e.Store.Put("product", current.ID, frozen); err != nil {
		t.Fatal(err)
	}
	f.checkErr = nil
	d.Stage = core.Testing
	d.Status = "running"
	before := f.checks
	if err := e.Step(context.Background(), d, stageAgent(a, core.Testing)); err != nil {
		t.Fatal(err)
	}
	if f.checks != before+2 || d.Stage != core.Review {
		t.Fatal("new failure hidden by old cached pass", f.checks, before, d.Stage)
	}
}

func TestGateReuseEvidenceCollectionRefusesLinksAndTruncation(t *testing.T) {
	root := t.TempDir()
	evidence := filepath.Join(root, "evidence")
	os.Mkdir(evidence, 0700)
	for i := 0; i < maxReuseEvidenceFiles+1; i++ {
		if err := os.WriteFile(filepath.Join(evidence, core.ID()), []byte("text"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := checkReuseEvidence(evidence); err == nil {
		t.Fatal("truncated collection eligible")
	}
	link := filepath.Join(root, "linked")
	if err := os.Symlink(evidence, link); err != nil {
		t.Skip("symlink unavailable")
	}
	if err := checkReuseEvidence(link); err == nil {
		t.Fatal("link collection eligible")
	}
}

package engine

import (
	"context"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeRunner struct {
	failCheck, modifyProduction bool
	prompts                     map[core.Stage]string
	// check, when set, answers the gates (the proofs of policy_test.go).
	check func(core.Check) (core.CheckResult, error)
	// noTests: the tester writes no file (decision 93: the result of the commit is reused).
	noTests bool
	// commitChecks is input/verificacoes.json of the latest run of each stage (decision 93).
	commitChecks map[core.Stage][]byte
}

func stageAgent(a core.Agent, s core.Stage) core.Agent {
	if s == core.Testing {
		a.ID = "independent-tester"
	}
	if s == core.Review {
		a.ID = "independent-reviewer"
	}
	return a
}

func (f *fakeRunner) Recover(context.Context) error { return nil }
func (f *fakeRunner) Execute(_ context.Context, r runner.Request) (runner.Result, error) {
	if f.prompts == nil {
		f.prompts = map[core.Stage]string{}
	}
	f.prompts[r.Run.Stage] = r.Prompt
	if f.commitChecks == nil {
		f.commitChecks = map[core.Stage][]byte{}
	}
	f.commitChecks[r.Run.Stage] = r.CommitChecks
	report := core.Report{Verdict: "passed", Summary: "verified", Plan: []string{"implementation-secret"}, Evidence: []core.Evidence{{Criterion: "C1", Action: "execute test", Result: "passed"}}, Tests: []core.TestEvidence{{Name: "unit", Command: "node --test", Status: "passed"}}}
	if r.Demand.Book != nil {
		// The evidence book (decision 94): each criterion proved by the test the stage ran.
		for _, it := range core.AcceptanceItems(r.Demand) {
			report.Evidence = append(report.Evidence, core.Evidence{Criterion: it.ID, Action: "node --test", Result: "passed", CriterionID: it.ID, Basis: core.EvidenceRun, Ref: "node --test"})
		}
	}
	switch r.Run.Stage {
	case core.Development:
		os.WriteFile(filepath.Join(r.Workspace, "feature.txt"), []byte("feature implemented\n"), 0644)
	case core.Testing:
		if f.noTests {
			break
		}
		file := "feature_test.go"
		if f.modifyProduction {
			file = "production.go"
		}
		os.WriteFile(filepath.Join(r.Workspace, file), []byte("independent tests\n"), 0644)
	}
	return runner.Result{Report: report}, nil
}

// baseCopy says that a check runs on the commit of the target, without the demand (decision 96,
// baseline.go). The failures of the fakes of the tests before it are of the demand, so their checks
// pass there; baseline_test.go has its own runner.
func baseCopy(workspace string) bool { return filepath.Base(workspace) == "base" }

func (f *fakeRunner) Check(_ context.Context, _ core.Demand, workspace string, c core.Check, live io.Writer) (core.CheckResult, error) {
	if live != nil {
		io.WriteString(live, "fake gate output\n")
	}
	if baseCopy(workspace) {
		return core.CheckResult{Name: c.Name, Command: c.Command, Passed: true}, nil
	}
	if f.check != nil {
		return f.check(c)
	}
	if f.failCheck {
		return core.CheckResult{Name: c.Name, Command: c.Command, Passed: false, Output: "regression"}, errors.New("failed")
	}
	return core.CheckResult{Name: c.Name, Command: c.Command, Passed: true}, nil
}

type fakePublisher struct{ calls int }

func (f *fakePublisher) Open(context.Context, core.Demand, []core.Run, string) (string, error) {
	f.calls++
	return "https://forge.test/pr/1", nil
}
func fixture(t *testing.T) (*Engine, *core.Demand, core.Agent, *fakeRunner, *fakePublisher) {
	t.Helper()
	root := t.TempDir()
	source := filepath.Join(root, "source")
	os.MkdirAll(source, 0700)
	git := func(dir string, args ...string) {
		t.Helper()
		if _, err := gitops.Run(context.Background(), dir, "", "", nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	git(source, "init", "--initial-branch=main")
	os.WriteFile(filepath.Join(source, "README.md"), []byte("test product\n"), 0644)
	git(source, "add", ".")
	git(source, "commit", "-m", "initial")
	remote := filepath.Join(root, "remote.git")
	git("", "clone", "--bare", source, remote)
	data := filepath.Join(root, "data")
	s, err := store.Open(filepath.Join(data, "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	v, err := security.NewVault(s, data, "")
	if err != nil {
		t.Fatal(err)
	}
	secret, err := v.Put("", "test-secret-not-real")
	if err != nil {
		t.Fatal(err)
	}
	p := core.Product{ID: core.ID(), Name: "Test", RepoURL: remote, BaseBranch: "main", TargetBranch: "main", Provider: "github", Repository: "org/repo", RunnerImage: "praxis-runner:test", MaxConcurrent: 2, MaxIterations: 3, StageTimeoutMinutes: 5, Checks: []core.Check{{Name: "unit", Kind: "unit", Command: "node --test", TimeoutSeconds: 60}}, TestPatterns: []string{"**/*_test.go", "**/*.test.*"}, Enabled: true}
	s.Put("product", p.ID, p)
	d := &core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Title: "Original demand", Description: "Independent original specification", Status: "running", Stage: core.Analysis, Iteration: 1, CreatedAt: core.Now(), StageHarness: map[core.Stage]string{}}
	s.Put("demand", d.ID, d)
	a := core.Agent{ID: core.ID(), Name: "Test agent", Harness: "claude", AuthMode: "claude_oauth", CredentialID: secret, Enabled: true, Roles: core.AgentStages}
	f := &fakeRunner{}
	pub := &fakePublisher{}
	e := New(s, v, &gitops.Git{Root: data}, f, pub, data)
	return e, d, a, f, pub
}
func TestPipelineRequiresIndependentGatesAndPublishesSameCommit(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	ctx := context.Background()
	for _, stage := range []core.Stage{core.Analysis, core.Development, core.Testing, core.Review, core.Publish} {
		if d.Stage != stage {
			t.Fatal(d.Stage, stage)
		}
		if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(stage, err)
		}
		e.Store.Put("demand", d.ID, d)
	}
	if d.Status != "pr_open" || pub.calls != 1 || d.TestedSHA != d.ReviewedSHA {
		t.Fatal(*d)
	}
	for _, stage := range []core.Stage{core.Testing, core.Review} {
		if strings.Contains(f.prompts[stage], "implementation-secret") {
			t.Fatal("biased context", stage)
		}
	}
	b, err := gitops.Run(ctx, "", "", "", nil, "--git-dir="+d.Product.RepoURL, "rev-parse", "refs/heads/"+d.Branch)
	if err != nil || strings.TrimSpace(string(b)) != d.TestedSHA {
		t.Fatal("pushed wrong commit", err)
	}
}

// liveRunner looks at the engine's live view while a gate runs.
type liveRunner struct {
	*fakeRunner
	e    *Engine
	seen []LiveGate
}

func (l *liveRunner) Check(ctx context.Context, d core.Demand, ws string, c core.Check, live io.Writer) (core.CheckResult, error) {
	io.WriteString(live, "compiling\nlinking\n")
	_, gates := l.e.Live()
	l.seen = append(l.seen, gates...)
	return l.fakeRunner.Check(ctx, d, ws, c, live)
}

func TestRunningGateIsVisibleLive(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	// About the round at the end of testing: without the checks once per commit (decision 93).
	setCommitChecks(e, "off")
	lr := &liveRunner{fakeRunner: f, e: e}
	e.Runner = lr
	for range 3 {
		if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(err)
		}
	}
	if d.Stage != core.Review || len(lr.seen) != 1 {
		t.Fatal(d.Stage, lr.seen)
	}
	g := lr.seen[0]
	runs, _ := e.Store.Runs(d.ID)
	testRun := ""
	for _, r := range runs {
		if r.Stage == core.Testing {
			testRun = r.ID
		}
	}
	if g.DemandID != d.ID || g.RunID != testRun || g.Name != "unit" || g.Kind != "unit" || g.StartedAt == "" || strings.Join(g.Lines, "|") != "compiling|linking" {
		t.Fatalf("%+v", g)
	}
	if _, gates := e.Live(); len(gates) != 0 {
		t.Fatal("finished gate still listed", gates)
	}
}

func TestBusyAccountCannotRotateCredentialsDuringExecution(t *testing.T) {
	e, _, a, _, _ := fixture(t)
	e.active["running-demand"] = active{agent: a.ID}
	called := false
	err := e.UpdateAgent(a.ID, func() error { called = true; return nil })
	if !errors.Is(err, ErrAgentBusy) || called {
		t.Fatal("busy account was changed", err)
	}
	delete(e.active, "running-demand")
	if err = e.UpdateAgent(a.ID, func() error { called = true; return nil }); err != nil || !called {
		t.Fatal("idle account could not be changed", err)
	}
}

func TestRepositoryChangeDoesNotRedirectExistingDemands(t *testing.T) {
	e, first, _, _, _ := fixture(t)
	ctx := context.Background()
	if err := e.Git.Prepare(ctx, first, ""); err != nil {
		t.Fatal(err)
	}
	secondRemote := filepath.Join(t.TempDir(), "second.git")
	if _, err := gitops.Run(ctx, "", "", "", nil, "clone", "--bare", first.Product.RepoURL, secondRemote); err != nil {
		t.Fatal(err)
	}
	// A new demand freezes the new repository, without borrowing the worktree,
	// commits or controller provenance of the demand already in progress.
	second := core.Demand{ID: core.ID(), ProductID: first.ProductID, Product: first.Product}
	second.Product.RepoURL = secondRemote
	if err := e.Git.Prepare(ctx, &second, ""); err != nil {
		t.Fatal(err)
	}
	for _, d := range []*core.Demand{first, &second} {
		b, err := gitops.Run(ctx, d.Workspace, "", "", nil, "remote", "get-url", "origin")
		if err != nil || filepath.Clean(strings.TrimSpace(string(b))) != filepath.Clean(d.Product.RepoURL) {
			t.Fatal("demand repository changed", string(b), d.Product.RepoURL, err)
		}
	}
	// Even after both clones exist (and share initial commits), copied state is
	// not an intent to prepare a different demand or publish another local branch.
	for _, contradiction := range []string{"provenance", "branch"} {
		t.Run(contradiction, func(t *testing.T) {
			copied := *first
			copied.ID, copied.Workspace = core.ID(), ""
			copied.Product = second.Product
			if contradiction == "provenance" {
				copied.Branch = core.LocalBranch(copied.ID)
			} else {
				copied.GitProvenance = nil
			}
			before := core.JSON(copied)
			if err := e.Git.Prepare(ctx, &copied, ""); err == nil {
				t.Fatal("accepted Git state copied from a different demand and repository")
			}
			if core.JSON(copied) != before {
				t.Fatal("refusal published partial fields")
			}
			if _, err := os.Stat(filepath.Join(e.Root, "worktrees", copied.ID)); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("refusal created a worktree", err)
			}
		})
	}
}
func TestFailedGateReturnsToDevelopmentAndNeverPublishes(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	for i := 0; i < 2; i++ {
		if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(err)
		}
	}
	f.failCheck = true
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	if d.Stage != core.Development || d.Iteration != 2 || d.TestedSHA != "" || pub.calls != 0 {
		t.Fatal(*d)
	}
}
func TestTesterCannotModifyProduction(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	for i := 0; i < 2; i++ {
		if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(err)
		}
	}
	f.modifyProduction = true
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err == nil {
		t.Fatal("production modification accepted")
	}
	if _, err := os.Stat(filepath.Join(d.Workspace, "production.go")); !os.IsNotExist(err) {
		t.Fatal("production file reached canonical worktree")
	}
}
func TestAgentIndependenceAndHarnessRouting(t *testing.T) {
	d := core.Demand{Stage: core.Testing, Authors: []string{"dev"}, Reviewers: []string{"review"}, StageHarness: map[core.Stage]string{core.Testing: "codex"}}
	agents := []core.Agent{}
	for _, id := range []string{"dev", "review", "test", "busy"} {
		agents = append(agents, core.Agent{ID: id, Harness: "codex", Enabled: true, CredentialID: "secret", Roles: core.AgentStages})
	}
	for i := 0; i < 100; i++ {
		a, ok := Choose(agents, d, map[string]bool{"busy": true})
		if !ok || a.ID != "test" {
			t.Fatal("independence violated", a)
		}
	}
	d.StageHarness[core.Testing] = "claude"
	if _, ok := Choose(agents, d, nil); ok {
		t.Fatal("ignored routing")
	}
}

func TestSchedulerPreservesSpecialistAndReusesAuthorOnRework(t *testing.T) {
	account := func(id string, roles ...core.Stage) core.Agent {
		return core.Agent{ID: id, Harness: "claude", Roles: roles, Enabled: true, CredentialID: "secret"}
	}
	agents := []core.Agent{
		account("review-specialist", core.Development, core.Review),
		account("developer", core.Development),
		account("tester", core.Testing),
	}
	d := core.Demand{Stage: core.Development}
	for i := 0; i < 50; i++ {
		a, ok := Choose(agents, d, nil)
		if !ok || a.ID != "developer" {
			t.Fatal("development consumed the only possible reviewer", a, ok)
		}
	}
	agents = append(agents, account("new-developer", core.Development))
	d.Authors = []string{"developer"}
	for i := 0; i < 50; i++ {
		a, ok := Choose(agents, d, nil)
		if !ok || a.ID != "developer" {
			t.Fatal("rework unnecessarily consumed another identity", a, ok)
		}
	}
}
func TestPublicationInvalidatedWhenTargetAdvances(t *testing.T) {
	e, d, a, _, pub := fixture(t)
	ctx := context.Background()
	for i := 0; i < 4; i++ {
		if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(err)
		}
	}
	source := filepath.Join(filepath.Dir(e.Root), "source")
	os.WriteFile(filepath.Join(source, "other.txt"), []byte("new target change\n"), 0644)
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", "other demand"}, {"push", d.Product.RepoURL, "main"}} {
		if _, err := gitops.Run(ctx, source, "", "", nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	if pub.calls != 0 || d.TestedSHA != "" || d.ReviewedSHA != "" || d.Stage != core.Development {
		t.Fatal("stale approval published")
	}
}
func TestSeparateWorktreesSameProduct(t *testing.T) {
	e, d, _, _, _ := fixture(t)
	other := *d
	other.ID = core.ID()
	if err := e.Git.Prepare(context.Background(), d, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.Git.Prepare(context.Background(), &other, ""); err != nil {
		t.Fatal(err)
	}
	if d.Workspace == other.Workspace || d.Branch == other.Branch {
		t.Fatal("shared worktree")
	}
	os.WriteFile(filepath.Join(d.Workspace, "isolated.txt"), []byte("one demand only"), 0644)
	if _, err := os.Stat(filepath.Join(other.Workspace, "isolated.txt")); !os.IsNotExist(err) {
		t.Fatal("worktree leaked")
	}
}

type buildOutputRunner struct{ *fakeRunner }

func (b buildOutputRunner) Execute(ctx context.Context, r runner.Request) (runner.Result, error) {
	if r.Run.Stage == core.Development {
		os.MkdirAll(filepath.Join(r.Workspace, "Win32", "Debug"), 0755)
		os.WriteFile(filepath.Join(r.Workspace, "Win32", "Debug", "App.exe"), []byte("binary"), 0644)
		os.WriteFile(filepath.Join(r.Workspace, "Unit1.dcu"), []byte("compiled"), 0644)
	}
	return b.fakeRunner.Execute(ctx, r)
}

func TestWindowsBuildOutputStaysOutOfDelivery(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	e.Runner = buildOutputRunner{f}
	d.Product.Platform, d.Product.VMImage = "windows", "win11-delphi"
	for i := 0; i < 2; i++ {
		if err := e.Step(context.Background(), d, a); err != nil {
			t.Fatal(err)
		}
	}
	files, err := gitops.Run(context.Background(), d.Workspace, "", "", nil, "ls-files")
	if err != nil || !strings.Contains(string(files), "feature.txt") {
		t.Fatal(string(files), err)
	}
	if strings.Contains(string(files), "App.exe") || strings.Contains(string(files), "Unit1.dcu") {
		t.Fatal("build output entered the delivery: " + string(files))
	}
}

func TestWindowsDemandsRespectVMCapacity(t *testing.T) {
	e, d, a, _, _ := fixture(t)
	e.MaxVMs = 1
	d.Product.Platform, d.Product.VMImage = "windows", "win11-delphi"
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	e.Store.Put("agent", a.ID, a)
	e.active["other"] = active{agent: "someone", product: "another-product", windows: true, cancel: func() {}}
	e.Tick(context.Background())
	if _, started := e.active[d.ID]; started {
		t.Fatal("started a second VM beyond capacity")
	}
	delete(e.active, "other")
	e.Tick(context.Background())
	e.mu.Lock()
	_, started := e.active[d.ID]
	e.mu.Unlock()
	e.wg.Wait()
	var saved core.Demand
	e.Store.Get("demand", d.ID, &saved)
	if !started && saved.Stage == core.Analysis && saved.Status == "queued" {
		t.Fatal("demand did not start once capacity was free")
	}
}

// roomRunner is an executor whose server has no room for one more VM while full is set.
type roomRunner struct {
	*fakeRunner
	full bool
}

func (r *roomRunner) Room(string, string) error {
	if r.full {
		return fmt.Errorf("%w: memória livre de 3.0 GB", runner.ErrNoResources)
	}
	return nil
}

// A Windows demand whose VM does not fit in the server waits in the queue, with one event
// and the reason on the resources page, and starts by itself when there is room.
func TestWindowsDemandWaitsForRoomInTheServer(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	r := &roomRunner{fakeRunner: f, full: true}
	e.Runner = r
	d.Product.Platform, d.Product.VMImage = "windows", "win11-delphi"
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	e.Store.Put("agent", a.ID, a)
	e.Tick(context.Background())
	e.Tick(context.Background())
	var saved core.Demand
	e.Store.Get("demand", d.ID, &saved)
	_, _, held := e.Limits()
	if saved.Status != "queued" || !strings.Contains(held[d.ID], "memória livre") || strings.Count(eventKinds(t, e, d.ID), "waiting_resources") != 1 {
		t.Fatal(saved.Status, held, eventKinds(t, e, d.ID))
	}
	e.mu.Lock()
	r.full = false
	e.mu.Unlock()
	e.Tick(context.Background())
	e.wg.Wait()
	e.Store.Get("demand", d.ID, &saved)
	if _, _, held = e.Limits(); len(held) != 0 || saved.StartedAt == "" {
		t.Fatal("did not start with room", held, saved.Status)
	}
	// The limits change while the controller runs.
	e.SetLimits(7, 5)
	if c, v, _ := e.Limits(); c != 7 || v != 5 {
		t.Fatal(c, v)
	}
}

// hungRunner freezes the VM of the next stageHangs executions and checkHangs gates.
type hungRunner struct {
	*fakeRunner
	stageHangs, checkHangs int
}

func hungVM() error {
	return fmt.Errorf("%w: sem sinal de vida há 5 min (diagnóstico por SSH indisponível: sem resposta)", runner.ErrVMHung)
}

func (h *hungRunner) Execute(ctx context.Context, r runner.Request) (runner.Result, error) {
	if h.stageHangs > 0 {
		h.stageHangs--
		return runner.Result{}, fmt.Errorf("%w: saída até o congelamento", hungVM())
	}
	return h.fakeRunner.Execute(ctx, r)
}

func (h *hungRunner) Check(ctx context.Context, d core.Demand, ws string, c core.Check, live io.Writer) (core.CheckResult, error) {
	if h.checkHangs > 0 {
		h.checkHangs--
		err := hungVM()
		return core.CheckResult{Name: c.Name, Command: c.Command, Output: "compilando\n" + err.Error()}, err
	}
	return h.fakeRunner.Check(ctx, d, ws, c, live)
}

func eventKinds(t *testing.T, e *Engine, id string) string {
	t.Helper()
	events, err := e.Store.Events(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	kinds := []string{}
	for _, ev := range events {
		kinds = append(kinds, ev.Kind)
	}
	return strings.Join(kinds, ",")
}

// A frozen VM is retried once on a new VM, without a rework cycle; a second freeze in the
// same stage and cycle fails the demand.
func TestHungVMStageIsRetriedOnceWithoutCycle(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	// The rule of before (decision 100 off): proves the behavior with the switch off.
	setAutoRetry(e, "off")
	h := &hungRunner{fakeRunner: f, stageHangs: 1}
	e.Runner = h
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	// Three identities, so that development can keep a feasible team.
	for _, id := range []string{a.ID, "tester", "reviewer"} {
		a.ID = id
		e.Store.Put("agent", a.ID, a)
	}
	tick := func() core.Demand {
		e.Tick(context.Background())
		e.wg.Wait()
		var saved core.Demand
		e.Store.Get("demand", d.ID, &saved)
		return saved
	}
	saved := tick()
	if saved.Status != "queued" || saved.Error != "" || saved.Stage != core.Analysis || saved.Iteration != 1 || !strings.Contains(eventKinds(t, e, d.ID), "vm_retry") {
		t.Fatalf("%+v %s", saved, eventKinds(t, e, d.ID))
	}
	if saved = tick(); saved.Stage != core.Development || saved.Status != "queued" || saved.Iteration != 1 {
		t.Fatalf("retry did not run the stage: %+v", saved)
	}
	h.stageHangs = 2
	if saved = tick(); saved.Status != "queued" {
		t.Fatalf("first freeze of development not retried: %+v", saved)
	}
	saved = tick()
	if saved.Status != "failed" || !strings.HasPrefix(saved.Error, "VM travada: sem sinal de vida") || saved.Iteration != 1 {
		t.Fatalf("second freeze must fail the demand: %+v", saved)
	}
	if n := strings.Count(eventKinds(t, e, d.ID), "vm_retry"); n != 2 {
		t.Fatal("retries:", n)
	}
	// Other errors are never retried.
	if e.retryHungVM(&saved, errors.New("processo terminou com código 1")) {
		t.Fatal("ordinary failure retried")
	}
}

func TestHungVMGateIsRetriedOnce(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	// The rule of before (decision 100 off): proves the behavior with the switch off.
	setAutoRetry(e, "off")
	// About the round at the end of testing: without the checks once per commit (decision 93).
	setCommitChecks(e, "off")
	h := &hungRunner{fakeRunner: f}
	e.Runner = h
	for range 2 {
		if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(err)
		}
	}
	h.checkHangs = 1
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	if d.Stage != core.Review || d.Iteration != 1 || !strings.Contains(eventKinds(t, e, d.ID), "vm_retry") {
		t.Fatal(d.Stage, d.Iteration, eventKinds(t, e, d.ID))
	}
	runs, _ := e.Store.Runs(d.ID)
	for _, r := range runs {
		if r.Stage == core.Testing && (len(r.Checks) != 1 || !r.Checks[0].Passed || !strings.Contains(r.Checks[0].Output, "primeira tentativa: VM travada")) {
			t.Fatalf("%+v", r.Checks)
		}
	}
	// Two freezes in a row: the gate fails as any failed gate.
	d.Stage, d.TestedSHA = core.Testing, ""
	h.checkHangs = 2
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	if d.Stage != core.Testing || d.Status != "failed" || d.Iteration != 1 || h.checkHangs != 0 || !strings.Contains(strings.Join(d.Feedback, ";"), "VM travada") {
		t.Fatal(d.Stage, d.Iteration, h.checkHangs, d.Feedback)
	}
}

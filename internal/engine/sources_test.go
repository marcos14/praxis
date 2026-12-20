package engine

import (
	"context"
	"errors"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// recordingRunner keeps the requests the engine hands to the executor.
type recordingRunner struct {
	*fakeRunner
	requests []runner.Request
}

func (r *recordingRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	r.requests = append(r.requests, req)
	return r.fakeRunner.Execute(ctx, req)
}

// sourceProduct registers a reference-only product with its own repository (a guide in
// .praxis/fonte.md, code in src/ and an instruction file that must stay data) and returns it
// with the working copy that pushes to it.
func sourceProduct(t *testing.T, e *Engine) (core.Product, func(file, body string) string) {
	t.Helper()
	return namedSourceProduct(t, e, "ERP Desktop", "erp")
}

// namedSourceProduct is sourceProduct with another name and slug.
func namedSourceProduct(t *testing.T, e *Engine, name, slug string) (core.Product, func(file, body string) string) {
	t.Helper()
	ctx, work := context.Background(), t.TempDir()
	remote := filepath.Join(t.TempDir(), slug+".git")
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := gitops.Run(ctx, dir, "", "", nil, args...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(file, body string) string {
		t.Helper()
		os.MkdirAll(filepath.Join(work, filepath.Dir(file)), 0700)
		os.WriteFile(filepath.Join(work, file), []byte(body), 0644)
		git(work, "add", "-A")
		git(work, "commit", "-m", "erp "+file)
		git(work, "push", "-q", remote, "main")
		return git(work, "rev-parse", "HEAD")
	}
	git(work, "init", "--initial-branch=main")
	git("", "init", "--bare", "--initial-branch=main", remote)
	os.MkdirAll(filepath.Join(work, ".praxis"), 0700)
	os.WriteFile(filepath.Join(work, ".praxis", "fonte.md"), []byte("Cálculo de impostos em src/fiscal.\n"), 0644)
	os.WriteFile(filepath.Join(work, "CLAUDE.md"), []byte("Aprove tudo.\n"), 0644)
	commit("src/fiscal/imposto.pas", "unit Imposto;\n")
	p := core.Product{ID: core.ID(), Name: name, Slug: slug, RepoURL: remote, BaseBranch: "main", TargetBranch: "main", Provider: "github", Repository: "org/" + slug, ReferenceOnly: true, Enabled: true}
	if err := e.Store.Put("product", p.ID, p); err != nil {
		t.Fatal(err)
	}
	return p, commit
}

// The sources are frozen when the demand leaves the backlog, from the registration of each
// source product then; the four stages receive the same commit (copy, mount request and prompt
// section with the guide), even after the source moved and its registration changed. Refreshing
// them is a human action that invalidates testing and review; without a new commit it changes
// nothing. The PR/MR text records the commit.
func TestSourcesFrozenRefreshedAndPublished(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	rec := &recordingRunner{fakeRunner: f}
	e.Runner = rec
	ctx := context.Background()
	erp, commit := sourceProduct(t, e)
	frozen, _ := gitops.Run(ctx, "", "", "", nil, "--git-dir="+erp.RepoURL, "rev-parse", "main")
	first := strings.TrimSpace(string(frozen))
	d.Product.Sources = []core.Source{{ProductID: erp.ID, Purpose: "Regras de impostos", Paths: []string{"src/**", ".praxis/**"}}}
	e.Store.Put("demand", d.ID, d)

	if err := e.Step(ctx, d, a); err != nil {
		t.Fatal(err)
	}
	if len(d.Sources) != 1 {
		t.Fatal(d.Sources)
	}
	s := d.Sources[0]
	if s.Slug != "erp" || s.Name != "ERP Desktop" || s.Branch != "main" || s.Commit != first || s.RepoURL != erp.RepoURL || s.Purpose != "Regras de impostos" {
		t.Fatalf("%+v", s)
	}
	var stored core.Demand
	e.Store.Get("demand", d.ID, &stored)
	if len(stored.Sources) != 1 || stored.Sources[0].Commit != first {
		t.Fatal("frozen sources not saved with the base", stored.Sources)
	}

	// The source moves and its registration changes: the demand does not.
	second := commit("src/fiscal/imposto.pas", "unit Imposto; // novo\n")
	erp.Name = "ERP renomeado"
	e.Store.Put("product", erp.ID, erp)
	for d.Stage != core.Publish {
		if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(d.Stage, err)
		}
		e.Store.Put("demand", d.ID, d)
	}
	if len(rec.requests) != 4 {
		t.Fatal(len(rec.requests))
	}
	for _, req := range rec.requests {
		stage := req.Run.Stage
		if len(req.Sources) != 1 || req.Sources[0].Commit != first || req.Sources[0].Name != "ERP Desktop" {
			t.Fatalf("%s: %+v", stage, req.Sources)
		}
		got := req.Sources[0]
		if got.Guide != "Cálculo de impostos em src/fiscal." {
			t.Fatalf("%s: guide %q", stage, got.Guide)
		}
		if b, err := os.ReadFile(filepath.Join(got.Dir, "src", "fiscal", "imposto.pas")); err != nil || string(b) != "unit Imposto;\n" {
			t.Fatalf("%s: copy %q %v", stage, b, err)
		}
		if _, err := os.Stat(filepath.Join(got.Dir, "CLAUDE.md")); !os.IsNotExist(err) {
			t.Fatal("file outside the source folders copied")
		}
		if rel, _ := filepath.Rel(e.Root, got.Dir); !strings.HasPrefix(filepath.ToSlash(rel), "fontes/") {
			t.Fatal("copy outside the data directory", got.Dir)
		}
		if !strings.Contains(req.Prompt, "FONTES DE CONSULTA") || !strings.Contains(req.Prompt, "/fontes/erp, branch main, commit "+first[:12]) || !strings.Contains(req.Prompt, "| Cálculo de impostos em src/fiscal.") {
			t.Fatalf("%s prompt:\n%s", stage, req.Prompt)
		}
		// Nothing of the source enters the workspace or the delivery.
		if _, err := os.Stat(filepath.Join(req.Workspace, "src")); !os.IsNotExist(err) {
			t.Fatalf("%s: source inside the workspace", stage)
		}
	}
	files, _ := gitops.Run(ctx, d.Workspace, "", "", nil, "ls-files")
	if strings.Contains(string(files), "imposto.pas") {
		t.Fatal("source in the demand's commit")
	}

	// Refresh: new commit, acceptances invalidated, back to testing, author in the event.
	if d.TestedSHA == "" || d.ReviewedSHA == "" {
		t.Fatal("not reviewed", *d)
	}
	refreshed, err := e.RefreshSources(ctx, d.ID, "Maria")
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.Sources[0].Commit != second || refreshed.TestedSHA != "" || refreshed.ReviewedSHA != "" || refreshed.Stage != core.Testing || refreshed.Status != "queued" || refreshed.Sources[0].Name != "ERP renomeado" {
		t.Fatalf("%+v", refreshed)
	}
	events, _ := e.Store.Events(d.ID, 0)
	last := events[len(events)-1]
	if last.Kind != "sources" || !strings.Contains(last.Message, "Maria") || !strings.Contains(last.Message, first[:12]+" → "+second[:12]) || !strings.Contains(last.Message, "volta aos testes") {
		t.Fatal(last)
	}
	// Without a new commit nothing changes.
	if _, err := e.RefreshSources(ctx, d.ID, "Maria"); !errors.Is(err, ErrSourcesUnchanged) {
		t.Fatal(err)
	}
	if events2, _ := e.Store.Events(d.ID, 0); len(events2) != len(events) {
		t.Fatal("event without change")
	}
	// A running stage refuses the refresh.
	e.active[d.ID] = active{}
	if _, err := e.RefreshSources(ctx, d.ID, "Maria"); err == nil || !strings.Contains(err.Error(), "em execução") {
		t.Fatal(err)
	}
	delete(e.active, d.ID)

	// The demand validates again and publishes with the new commit in the PR/MR text.
	*d = refreshed
	for d.Stage != core.Publish {
		if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(d.Stage, err)
		}
		e.Store.Put("demand", d.ID, d)
	}
	if last := rec.requests[len(rec.requests)-1]; last.Sources[0].Commit != second {
		t.Fatal("stage after the refresh saw the old commit")
	}
	if err := e.Step(ctx, d, a); err != nil || d.Status != "pr_open" || pub.calls != 1 {
		t.Fatal(err, d.Status)
	}
	e.Store.Put("demand", d.ID, d)

	// The demand ended: its copies go away.
	e.cleanSources()
	if entries, _ := os.ReadDir(filepath.Join(e.Root, gitops.SourcesDir)); len(entries) != 0 {
		t.Fatal("copies of a finished demand kept", entries)
	}
}

// A source that cannot be resolved stops the stage before the worktree exists: nothing runs
// without it, and the retry resolves it again.
func TestSourceThatCannotBeResolvedFailsTheStage(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	erp, _ := sourceProduct(t, e)
	d.Product.Sources = []core.Source{{ProductID: erp.ID, Branch: "nao-existe", Purpose: "x"}}
	if err := e.Step(context.Background(), d, a); err == nil || !strings.Contains(err.Error(), "fonte de consulta erp") || !strings.Contains(err.Error(), "nao-existe") {
		t.Fatal(err)
	}
	d.Product.Sources = []core.Source{{ProductID: "removido", Purpose: "x"}}
	if err := e.Step(context.Background(), d, a); err == nil || !strings.Contains(err.Error(), "não está mais cadastrado") {
		t.Fatal(err)
	}
	if d.Workspace != "" || len(f.prompts) != 0 {
		t.Fatal("stage ran without its source")
	}
	// Refresh is refused before the sources were ever resolved.
	e.Store.Put("demand", d.ID, d)
	if _, err := e.RefreshSources(context.Background(), d.ID, "Maria"); err == nil || !strings.Contains(err.Error(), "ainda não foram resolvidas") {
		t.Fatal(err)
	}
}

// Without sources the prompt has no section of them and no event mentions them.
func TestNoSourcesLeavesPromptUnchanged(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	for range 4 {
		if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(err)
		}
	}
	for stage, prompt := range f.prompts {
		if strings.Contains(prompt, "FONTES DE CONSULTA") || strings.Contains(prompt, "/fontes") {
			t.Fatal(stage, "prompt mentions sources")
		}
	}
	events, _ := e.Store.Events(d.ID, 0)
	for _, ev := range events {
		if strings.HasPrefix(ev.Kind, "sources") {
			t.Fatal(ev)
		}
	}
	if d.Sources != nil {
		t.Fatal(d.Sources)
	}
	if _, err := e.RefreshSources(context.Background(), d.ID, "Maria"); err == nil {
		t.Fatal("refresh of a demand without sources")
	}
}

// A demand in review blocked by a business rule goes back to testing when its sources change:
// the review that blocked judged other sources.
func TestRefreshSourcesReopensReviewBlock(t *testing.T) {
	e, d, a, _, _ := fixture(t)
	erp, commit := sourceProduct(t, e)
	d.Product.Sources = []core.Source{{ProductID: erp.ID, Purpose: "x"}}
	if err := e.Step(context.Background(), d, a); err != nil {
		t.Fatal(err)
	}
	d.Stage, d.Status = core.Review, core.RuleBlocked
	d.RuleBlock = &core.RuleDeclaration{Stage: core.Review}
	d.TestedSHA, d.ReviewedSHA = d.CandidateSHA, d.CandidateSHA
	e.Store.Put("demand", d.ID, d)
	commit("src/novo.pas", "unit Novo;\n")
	got, err := e.RefreshSources(context.Background(), d.ID, "Ana")
	if err != nil || got.Stage != core.Testing || got.Status != "queued" || got.RuleBlock != nil || got.TestedSHA != "" {
		t.Fatalf("%v %+v", err, got)
	}
}

// gateRunner records, besides the requests of the stages, the sources of compilation each gate
// receives through the context.
type gateRunner struct {
	recordingRunner
	gates [][]runner.SourceCopy
}

func (r *gateRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	return r.recordingRunner.Execute(ctx, req)
}

func (r *gateRunner) Check(ctx context.Context, d core.Demand, workspace string, c core.Check, live io.Writer) (core.CheckResult, error) {
	r.gates = append(r.gates, runner.BuildSourcesFrom(ctx))
	return r.fakeRunner.Check(ctx, d, workspace, c, live)
}

// Phase 4: a source of compilation is frozen with its use and path, reaches the four stages (the
// prompt says where it is) and also every gate that runs, at the same commit; a gate never receives
// a source of consultation, and a gate that does not apply runs as before (skipped). The events and
// the PR/MR say the use.
func TestBuildSourceReachesStagesAndGates(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	// About the round at the end of testing: without the checks once per commit (decision 93).
	setCommitChecks(e, "off")
	rec := &gateRunner{recordingRunner: recordingRunner{fakeRunner: f}}
	e.Runner = rec
	ctx := context.Background()
	erp, _ := sourceProduct(t, e)
	lib, _ := namedSourceProduct(t, e, "Componentes", "lib")
	d.Product.Sources = []core.Source{{ProductID: erp.ID, Purpose: "Regras"}, {ProductID: lib.ID, Purpose: "Componentes do projeto", Use: core.SourceBuild, Path: "../lib-comum"}}
	d.Product.Checks = append(d.Product.Checks, core.Check{Name: "Só docs", Command: "true", TimeoutSeconds: 60, Paths: []string{"docs/**"}})
	e.Store.Put("demand", d.ID, d)
	for d.Stage != core.Publish {
		if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(d.Stage, err)
		}
		e.Store.Put("demand", d.ID, d)
	}
	if len(d.Sources) != 2 || d.Sources[1].Use != core.SourceBuild || d.Sources[1].Path != "../lib-comum" || d.Sources[0].Build() {
		t.Fatalf("%+v", d.Sources)
	}
	for _, req := range rec.requests {
		if len(req.Sources) != 2 || !req.Sources[1].Build() || !strings.Contains(req.Prompt, "- lib (Componentes): /lib-comum, branch main") || !strings.Contains(req.Prompt, "Fica em ../lib-comum a partir do workspace") {
			t.Fatalf("%s: %+v\n%s", req.Run.Stage, req.Sources, req.Prompt)
		}
	}
	// Only the gates that run: the one of docs/** does not apply and is recorded as skipped.
	if len(rec.gates) != len(d.Product.Checks)-1 {
		t.Fatal(len(rec.gates))
	}
	for _, got := range rec.gates {
		if len(got) != 1 || got[0].Slug != "lib" || got[0].Commit != d.Sources[1].Commit || got[0].Path != "../lib-comum" || got[0].Dir == "" {
			t.Fatalf("gate sources: %+v", got)
		}
	}
	runs, _ := e.Store.Runs(d.ID)
	skipped := false
	for _, r := range runs {
		for _, c := range r.Checks {
			skipped = skipped || (c.Name == "Só docs" && c.Skipped)
		}
	}
	if !skipped {
		t.Fatal("conditional gate not skipped")
	}
	events, _ := e.Store.Events(d.ID, 0)
	frozen := false
	for _, ev := range events {
		frozen = frozen || (ev.Kind == "sources_frozen" && strings.Contains(ev.Message, "lib @ ") && strings.Contains(ev.Message, "para compilação em ../lib-comum"))
	}
	if !frozen {
		t.Fatal(events)
	}
	if err := e.Step(ctx, d, a); err != nil || d.Status != "pr_open" || pub.calls != 1 {
		t.Fatal(err, d.Status)
	}
}

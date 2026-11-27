package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
)

// remoteHead is the commit of a branch in the product's remote, or "" when it does not exist.
func remoteHead(t *testing.T, d *core.Demand, branch string) string {
	t.Helper()
	b, err := gitops.Run(context.Background(), "", "", "", nil, "--git-dir="+d.Product.RepoURL, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func reload(t *testing.T, e *Engine, d *core.Demand) {
	t.Helper()
	if err := e.Store.Get("demand", d.ID, d); err != nil {
		t.Fatal(err)
	}
}

// The branch is published as hotfix/T_<ref> for a bug and T_<ref> for an improvement; the
// worktree stays on the controller's own branch.
func TestBranchIsNamedByKindAndRef(t *testing.T) {
	if got := core.BranchName(core.Bug, "1674"); got != "hotfix/T_1674" {
		t.Fatal(got)
	}
	if got := core.BranchName(core.Improvement, "1674"); got != "T_1674" {
		t.Fatal(got)
	}
	if got := core.BranchName(core.Bug, ""); got != "" {
		t.Fatal(got)
	}
	for _, bad := range []string{"", " ", "../x", "a b", "-x", "T_1/2", "ação", strings.Repeat("1", 41)} {
		if _, err := core.CleanRef(bad); err == nil {
			t.Fatal("ref accepted", bad)
		}
	}
	if ref, err := core.CleanRef(" PK-583502 "); err != nil || ref != "PK-583502" {
		t.Fatal(ref, err)
	}

	// The fake runner reports as a demand created before the kind (no proposal, no business
	// rule declaration): any kind but bug publishes as T_<ref>.
	e, d, a, _, pub := fixture(t)
	d.Ref = "1674"
	d.NameBranch()
	ctx := context.Background()
	for _, stage := range []core.Stage{core.Analysis, core.Development, core.Testing, core.Review, core.Publish} {
		if err := e.Step(ctx, d, stageAgent(a, stage)); err != nil {
			t.Fatal(stage, err)
		}
		e.Store.Put("demand", d.ID, d)
	}
	if d.Branch != "T_1674" || pub.calls != 1 || remoteHead(t, d, "T_1674") != d.ReviewedSHA {
		t.Fatal(d.Branch, pub.calls)
	}
	local, err := gitops.Run(ctx, d.Workspace, "", "", nil, "symbolic-ref", "--short", "HEAD")
	if err != nil || strings.TrimSpace(string(local)) != core.LocalBranch(d.ID) {
		t.Fatal("worktree off the local branch", string(local), err)
	}
}

// A branch of the same name that already exists in the repository with other commits is never
// overwritten: the publication fails and says why.
func TestExistingRemoteBranchIsNotOverwritten(t *testing.T) {
	e, d, a, _, pub := fixture(t)
	d.Ref = "77"
	d.NameBranch()
	source := filepath.Join(filepath.Dir(e.Root), "source")
	ctx := context.Background()
	os.WriteFile(filepath.Join(source, "manual.txt"), []byte("feito à mão\n"), 0644)
	for _, args := range [][]string{{"checkout", "-q", "-b", "T_77"}, {"add", "."}, {"commit", "-m", "manual"}, {"push", "-q", d.Product.RepoURL, "T_77"}, {"checkout", "-q", "main"}} {
		if _, err := gitops.Run(ctx, source, "", "", nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	manual := remoteHead(t, d, "T_77")
	for _, stage := range []core.Stage{core.Analysis, core.Development, core.Testing, core.Review} {
		if err := e.Step(ctx, d, stageAgent(a, stage)); err != nil {
			t.Fatal(stage, err)
		}
	}
	err := e.Step(ctx, d, a)
	if err == nil || !strings.Contains(err.Error(), "já existe no repositório") || pub.calls != 0 || remoteHead(t, d, "T_77") != manual {
		t.Fatal("remote branch overwritten", err)
	}
}

// Moved to testing, the demand is tested and reviewed without development, and ends closed:
// no PR, the tests it gained pushed in its branch, the scenario in the tester's prompt.
func TestMoveToTestingTestsReviewsAndClosesWithoutPR(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	d.Status, d.Ref = "queued", "583502"
	d.NameBranch()
	e.Store.Put("demand", d.ID, d)
	if _, err := e.Move(d.ID, "development", "x", "Ana"); err == nil {
		t.Fatal("moved to development")
	}
	if _, err := e.Move(d.ID, core.MoveTesting, " ", "Ana"); err == nil {
		t.Fatal("moved without a text")
	}
	if _, err := e.Move(d.ID, core.MoveTesting, "Testar só o cenário: impressão do DAMDFE com QR Code", "Ana"); err != nil {
		t.Fatal(err)
	}
	reload(t, e, d)
	if d.Stage != core.Testing || d.Status != "queued" || !core.Manual(*d) || d.Moves[0].From != "backlog" || len(d.HumanNotes) != 1 {
		t.Fatal(*d)
	}
	ctx := context.Background()
	for _, stage := range []core.Stage{core.Testing, core.Review, core.Publish} {
		if d.Stage != stage {
			t.Fatal(d.Stage, stage)
		}
		if err := e.Step(ctx, d, stageAgent(a, stage)); err != nil {
			t.Fatal(stage, err)
		}
		e.Store.Put("demand", d.ID, d)
	}
	if d.Status != core.Closed || pub.calls != 0 || d.PRURL != "" || core.Column(*d) != "done" {
		t.Fatal(*d)
	}
	if !strings.Contains(f.prompts[core.Testing], "impressão do DAMDFE com QR Code") {
		t.Fatal("scenario missing from the tester's prompt")
	}
	if remoteHead(t, d, "T_583502") != d.CandidateSHA || d.CandidateSHA == d.BaseSHA {
		t.Fatal("tests not pushed")
	}
	if err := e.Control(d.ID, "retry", "Ana"); err == nil {
		t.Fatal("closed demand resumed")
	}
	if _, err := e.Move(d.ID, core.MoveTesting, "de novo", "Ana"); err == nil {
		t.Fatal("closed demand moved")
	}
	if !strings.Contains(eventKinds(t, e, d.ID), "closed") {
		t.Fatal(eventKinds(t, e, d.ID))
	}
}

// A test or review that fails on a route a human chose does not start development: the demand
// stops for a human, who guides and resumes it at the same stage.
func TestManualRouteRejectionWaitsForAHumanWhoGuides(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	if _, err := e.Move(d.ID, core.MoveTesting, "Testar o cenário do cliente", "Ana"); err != nil {
		t.Fatal(err)
	}
	reload(t, e, d)
	f.failCheck = true
	if err := e.Step(context.Background(), d, stageAgent(a, core.Testing)); err != nil {
		t.Fatal(err)
	}
	e.Store.Put("demand", d.ID, d)
	if d.Status != "failed" || d.Stage != core.Testing || d.Iteration != 1 || !strings.Contains(d.Error, "rota escolhida por um humano") {
		t.Fatal(*d)
	}
	if !Guidable(*d) {
		t.Fatal("not guidable")
	}
	if _, err := e.Guide(d.ID, "", "Ana"); err == nil {
		t.Fatal("guided without a text")
	}
	got, err := e.Guide(d.ID, "A impressora física não existe na VM: aceite o PDF do Microsoft Print to PDF como evidência.", "Ana")
	if err != nil || got.Status != "queued" || got.Stage != core.Testing || got.Error != "" || len(got.HumanNotes) != 2 {
		t.Fatal(got, err)
	}
	f.failCheck = false
	reload(t, e, d)
	if err := e.Step(context.Background(), d, stageAgent(a, core.Testing)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.prompts[core.Testing], "Microsoft Print to PDF") {
		t.Fatal("guidance missing from the prompt")
	}
}

// Guide resumes only a stopped demand; a queued one or one stopped by the cycle limit is refused.
func TestGuideOnlyResumesAStoppedDemand(t *testing.T) {
	e, d, _, _, _ := fixture(t)
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	if _, err := e.Guide(d.ID, "siga", "Ana"); err == nil {
		t.Fatal("queued demand guided")
	}
	d.Status, d.CycleLimit = "failed", true
	e.Store.Put("demand", d.ID, d)
	if _, err := e.Guide(d.ID, "siga", "Ana"); err == nil || !strings.Contains(err.Error(), "mais ciclos") {
		t.Fatal(err)
	}
	d.CycleLimit, d.Status, d.Stage = false, "paused", core.Review
	e.Store.Put("demand", d.ID, d)
	got, err := e.Guide(d.ID, "Valide pelo PDF.", "Ana")
	if err != nil || got.Status != "queued" || got.Stage != core.Review || !strings.Contains(eventKinds(t, e, d.ID), "guided") {
		t.Fatal(got, err)
	}
}

// Moved to done: from the backlog it closes at once with nothing to push; after development the
// branch is pushed, without tests, review or PR, for the work to go on outside.
func TestMoveToDoneClosesAndPushesTheBranch(t *testing.T) {
	e, d, a, _, pub := fixture(t)
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	got, err := e.Move(d.ID, core.MoveDone, "Será feita fora da plataforma", "Ana")
	if err != nil || got.Status != core.Closed || core.Column(got) != "done" {
		t.Fatal(got, err)
	}

	e, d, a, _, pub = fixture(t)
	d.Ref = "900"
	d.NameBranch()
	ctx := context.Background()
	for _, stage := range []core.Stage{core.Analysis, core.Development} {
		if err := e.Step(ctx, d, stageAgent(a, stage)); err != nil {
			t.Fatal(err)
		}
	}
	d.Status, d.Error = "failed", "homologação não comprovou"
	e.Store.Put("demand", d.ID, d)
	if _, err := e.Move(d.ID, core.MoveDone, "Homologação feita pelo time; o desenvolvimento continua fora", "Ana"); err != nil {
		t.Fatal(err)
	}
	reload(t, e, d)
	if d.Stage != core.Publish || d.Status != "queued" {
		t.Fatal(*d)
	}
	if err := e.Step(ctx, d, a); err != nil {
		t.Fatal(err)
	}
	if d.Status != core.Closed || pub.calls != 0 || remoteHead(t, d, "T_900") != d.CandidateSHA {
		t.Fatal(*d, pub.calls)
	}
}

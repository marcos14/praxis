package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
)

// cardRunner is the tester of a demand of kind Test: it writes the files in write and answers
// with verdict (passed when empty).
type cardRunner struct {
	*fakeRunner
	write    map[string]string
	verdict  string
	impasse  string
	stages   []core.Stage
	prompt   string
	feedback []string
}

func (c *cardRunner) Execute(_ context.Context, r runner.Request) (runner.Result, error) {
	c.stages = append(c.stages, r.Run.Stage)
	c.prompt = r.Prompt
	for file, text := range c.write {
		os.WriteFile(filepath.Join(r.Workspace, file), []byte(text), 0644)
	}
	report := core.Report{Verdict: "passed", Summary: "alterações do card cobertas", Evidence: []core.Evidence{{Criterion: "Total", Action: "go test", Result: "passou"}}, Tests: []core.TestEvidence{{Name: "unit", Command: "go test ./...", Status: "passed"}}}
	if c.verdict != "" {
		report.Verdict, report.Summary, report.Findings, report.Impasse = c.verdict, "o total ignora o desconto", []string{"[DEFEITO] Total() devolve 2 com desconto de 1"}, c.impasse
	}
	return runner.Result{Report: report}, nil
}

// personCommit commits a file on a branch of the remote of the product, as a person working
// outside the platform, and returns the commit.
func personCommit(t *testing.T, d *core.Demand, branch, file, text string) string {
	t.Helper()
	ctx, work := context.Background(), filepath.Join(t.TempDir(), "person")
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := gitops.Run(ctx, dir, "", "", nil, args...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	git("", "clone", d.Product.RepoURL, work)
	if _, err := gitops.Run(ctx, work, "", "", nil, "rev-parse", "--verify", "--quiet", "origin/"+branch); err == nil {
		git(work, "checkout", branch)
	} else {
		git(work, "checkout", "-b", branch)
	}
	if err := os.WriteFile(filepath.Join(work, file), []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	git(work, "add", "-A")
	git(work, "commit", "-m", "trabalho da pessoa")
	git(work, "push", "origin", branch)
	return git(work, "rev-parse", "HEAD")
}

// testFixture is a demand of kind Test for the branch feature/1674, which a person pushed with
// one commit; the tester writes one test file.
func testFixture(t *testing.T) (*Engine, *core.Demand, core.Agent, *cardRunner, *fakePublisher, string) {
	t.Helper()
	e, d, a, f, pub := fixture(t)
	d.Kind, d.Ref, d.Status = core.Test, "1674", "queued"
	d.SetTestBranch("feature/1674")
	d.Stage = core.FirstStage(*d)
	e.Store.Put("demand", d.ID, d)
	head := personCommit(t, d, "feature/1674", "total.go", "package app\n\nfunc Total() int { return 2 }\n")
	r := &cardRunner{fakeRunner: f, write: map[string]string{"total_test.go": "package app\n"}}
	e.Runner = r
	return e, d, stageAgent(a, core.Testing), r, pub, head
}

func testRound(t *testing.T, e *Engine, d *core.Demand, a core.Agent) {
	t.Helper()
	if err := e.Step(context.Background(), d, a); err != nil {
		t.Fatal(err)
	}
	e.Store.Put("demand", d.ID, d)
}

// The demand starts in the testing, on the head of the branch of the person; approved, the tests
// the tester wrote go onto that same branch, on top of the commit tested, with no PR.
func TestTestDemandTestsTheBranchAndPushesItsTests(t *testing.T) {
	e, d, a, r, pub, head := testFixture(t)
	if !core.InBacklog(*d) {
		t.Fatal("not in the backlog")
	}
	main := remoteHead(t, d, "main")
	testRound(t, e, d, a)
	if d.Stage != core.Publish || d.TestedSHA != d.CandidateSHA || d.CandidateSHA == head || d.Test.HeadSHA != head || d.BaseSHA != head || d.TargetSHA != main || d.Branch != "feature/1674" {
		t.Fatalf("%+v %+v", d, d.Test)
	}
	if len(r.stages) != 1 || r.stages[0] != core.Testing {
		t.Fatal(r.stages)
	}
	for _, want := range []string{"DEMANDA DE TESTE", "na branch feature/1674", "git diff HEAD~1", "Crie os testes que faltam", "Execute todas as opções de teste cabíveis"} {
		if !strings.Contains(r.prompt, want) {
			t.Fatal("prompt sem: " + want)
		}
	}
	// Nothing reached the remote before the approval was recorded.
	if got := remoteHead(t, d, "feature/1674"); got != head {
		t.Fatal(got)
	}
	testRound(t, e, d, a)
	if d.Status != core.Closed || d.Test.PushedSHA != d.CandidateSHA || pub.calls != 0 || d.PRURL != "" {
		t.Fatalf("%+v %+v", d, d.Test)
	}
	if got := remoteHead(t, d, "feature/1674"); got != d.CandidateSHA {
		t.Fatal(got, d.CandidateSHA)
	}
	if got := remoteHead(t, d, "main"); got != main {
		t.Fatal("target branch changed", got)
	}
	if got := remoteHead(t, d, core.LocalBranch(d.ID)); got != "" {
		t.Fatal("the controller's branch was pushed", got)
	}
	log, err := gitops.Run(context.Background(), "", "", "", nil, "--git-dir="+d.Product.RepoURL, "log", "--format=%P|%s", "-1", "feature/1674")
	if err != nil || strings.TrimSpace(string(log)) != head+"|Testes do card 1674: Original demand" {
		t.Fatal(string(log), err)
	}
	if kinds := eventKinds(t, e, d.ID); !strings.Contains(kinds, "test_branch") || !strings.Contains(kinds, "closed") {
		t.Fatal(kinds)
	}
	if out := core.TestOutcome(*d); !strings.Contains(out, "publicados na branch feature/1674") {
		t.Fatal(out)
	}
	if err := e.Control(d.ID, "retry", "Ana"); err == nil {
		t.Fatal("a finished test was resumed")
	}
}

// When what was developed is already covered, the tester writes nothing and nothing is pushed.
func TestTestDemandWithNothingToAddPushesNothing(t *testing.T) {
	e, d, a, r, _, head := testFixture(t)
	r.write = nil
	testRound(t, e, d, a)
	testRound(t, e, d, a)
	if d.Status != core.Closed || d.Test.PushedSHA != "" || d.CandidateSHA != head {
		t.Fatalf("%+v %+v", d, d.Test)
	}
	if got := remoteHead(t, d, "feature/1674"); got != head {
		t.Fatal(got)
	}
	if out := core.TestOutcome(*d); !strings.Contains(out, "já estava coberto") {
		t.Fatal(out)
	}
}

// A reproved test stops for the person: nothing is developed, there is no cycle limit and no
// impasse. Resumed after the person fixed the branch, the test starts again over the new commit,
// with the tests already written kept on top of it.
func TestReprovedTestWaitsForThePersonAndTestsTheNewCommit(t *testing.T) {
	e, d, a, r, _, head := testFixture(t)
	d.Product.MaxIterations = 1
	r.failCheck = true
	testRound(t, e, d, a)
	if d.Status != "failed" || d.Stage != core.Testing || d.CycleLimit || d.Impasse || d.Iteration != 1 {
		t.Fatalf("%+v", d)
	}
	if !strings.Contains(d.Error, "Teste do card reprovado na branch feature/1674 (commit "+head[:12]+")") || !strings.Contains(d.Error, "Corrija na branch e retome") {
		t.Fatal(d.Error)
	}
	if core.CycleLimitReached(*d) || !Guidable(*d) {
		t.Fatal("a reproved test waits for a plain resume")
	}
	if got := remoteHead(t, d, "feature/1674"); got != head {
		t.Fatal("tests of a reproved round were pushed", got)
	}
	// The tester's own verdict, even naming an impasse, stops the same way.
	if err := e.Control(d.ID, "retry", "Ana"); err != nil {
		t.Fatal(err)
	}
	reload(t, e, d)
	r.failCheck, r.verdict, r.impasse = false, "changes_requested", "o desenvolvimento insiste na regra antiga"
	testRound(t, e, d, a)
	if d.Status != "failed" || d.Impasse || !strings.Contains(d.Error, "[DEFEITO] Total()") || len(d.Feedback) != 2 {
		t.Fatalf("%+v", d)
	}
	for _, s := range r.stages {
		if s != core.Testing {
			t.Fatal("another stage ran", r.stages)
		}
	}
	// The person fixes the branch and resumes.
	fix := personCommit(t, d, "feature/1674", "total.go", "package app\n\nfunc Total() int { return 1 }\n")
	if err := e.Control(d.ID, "retry", "Ana"); err != nil {
		t.Fatal(err)
	}
	reload(t, e, d)
	r.verdict, r.impasse = "", ""
	testRound(t, e, d, a)
	if d.Stage != core.Publish || d.Iteration != 2 || d.Test.HeadSHA != fix || d.TestedSHA != d.CandidateSHA {
		t.Fatalf("%+v %+v", d, d.Test)
	}
	if !strings.Contains(r.prompt, "DEFEITOS APONTADOS NA RODADA ANTERIOR") || !strings.Contains(r.prompt, "[DEFEITO] Total()") {
		t.Fatal("the new round does not know what the earlier one found")
	}
	events, _ := e.Store.Events(d.ID, 0)
	moved := false
	for _, ev := range events {
		moved = moved || ev.Kind == "test_branch" && strings.Contains(ev.Message, "avançou para o commit "+fix[:12]) && strings.Contains(ev.Message, "foram mantidos")
	}
	if !moved {
		t.Fatal(events)
	}
	testRound(t, e, d, a)
	if d.Status != core.Closed || remoteHead(t, d, "feature/1674") != d.CandidateSHA {
		t.Fatalf("%+v", d)
	}
	parent, err := gitops.Run(context.Background(), "", "", "", nil, "--git-dir="+d.Product.RepoURL, "rev-parse", "feature/1674~1")
	if err != nil || strings.TrimSpace(string(parent)) != fix {
		t.Fatal(string(parent), err)
	}
}

// Commits the branch receives after the approval are never overwritten nor left untested: the
// demand goes back to the testing over them.
func TestTestDemandTestsAgainWhenTheBranchMovesBeforeThePush(t *testing.T) {
	e, d, a, _, _, _ := testFixture(t)
	testRound(t, e, d, a)
	if d.Stage != core.Publish {
		t.Fatal(d.Stage)
	}
	late := personCommit(t, d, "feature/1674", "nota.md", "nota\n")
	testRound(t, e, d, a)
	if d.Stage != core.Testing || d.Status != "queued" || d.TestedSHA != "" || d.Test.HeadSHA != late || d.Iteration != 2 || d.Test.PushedSHA != "" {
		t.Fatalf("%+v %+v", d, d.Test)
	}
	if got := remoteHead(t, d, "feature/1674"); got != late {
		t.Fatal(got)
	}
	testRound(t, e, d, a)
	testRound(t, e, d, a)
	if d.Status != core.Closed || remoteHead(t, d, "feature/1674") != d.CandidateSHA {
		t.Fatalf("%+v", d)
	}
}

// A branch with nothing to test stops the demand still in the backlog state, so the branch can
// be corrected in the request.
func TestTestDemandOfAMissingBranchStaysEditable(t *testing.T) {
	e, d, a, _, _, _ := testFixture(t)
	d.SetTestBranch("feature/outra")
	e.Store.Put("demand", d.ID, d)
	err := e.Step(context.Background(), d, a)
	if err == nil || !strings.Contains(err.Error(), "não existe no repositório") || d.Workspace != "" {
		t.Fatal(err, d.Workspace)
	}
	d.Status = "failed"
	if !core.InBacklog(*d) {
		t.Fatal("left the backlog without a worktree")
	}
}

// A person only ends a test: there is no other column to move it to, and ending it publishes
// nothing, even with tests already written.
func TestHumanOnlyEndsATestAndNothingIsPushed(t *testing.T) {
	e, d, a, r, _, head := testFixture(t)
	r.failCheck = true
	testRound(t, e, d, a)
	if d.CandidateSHA == head {
		t.Fatal("the tests of the reproved round were not kept")
	}
	for _, to := range []string{core.MoveTesting, core.MoveReview} {
		if _, err := e.Move(d.ID, to, "Seguir", "Ana"); err == nil || !strings.Contains(err.Error(), "só tem a etapa de testes") {
			t.Fatal(to, err)
		}
	}
	got, err := e.Move(d.ID, core.MoveDone, "O card foi cancelado no board", "Ana")
	if err != nil || got.Status != core.Closed || got.Test.PushedSHA != "" {
		t.Fatal(got, err)
	}
	if remoteHead(t, d, "feature/1674") != head {
		t.Fatal("tests of a test ended by a person were pushed")
	}
	if out := core.TestOutcome(got); !strings.Contains(out, "sem publicar nada") {
		t.Fatal(out)
	}
}

// A test needs only a tester: one account that tests is a possible team.
func TestTestDemandNeedsOnlyATester(t *testing.T) {
	_, d, a, _, _, _ := testFixture(t)
	a.Roles = []core.Stage{core.Testing}
	if !Eligible(a, *d, nil) || !teamPossible([]core.Agent{a}, *d, a) || !Staffable([]core.Agent{a}, *d) {
		t.Fatal("a tester alone cannot take a test")
	}
	bug := *d
	bug.Kind = core.Bug
	if teamPossible([]core.Agent{a}, bug, a) {
		t.Fatal("a demand that develops was staffed by a tester alone")
	}
}

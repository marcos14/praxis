package gitops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// testRemote is a repository with a target branch and the branch a person developed a card on,
// one commit ahead of it, and a demand of kind Test for that branch.
type testRemote struct {
	t      *testing.T
	ctx    context.Context
	dir    string // the repository of the product (the "remote")
	g      *Git
	d      *core.Demand
	target string // the commit of the target branch the card left from
}

func (r *testRemote) git(args ...string) string {
	r.t.Helper()
	out, err := Run(r.ctx, r.dir, "", "", nil, args...)
	if err != nil {
		r.t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// write commits a file on the branch of the person, in the remote, and returns the commit.
func (r *testRemote) write(branch, file, text, message string) string {
	r.t.Helper()
	r.git("checkout", branch)
	if err := os.MkdirAll(filepath.Dir(filepath.Join(r.dir, file)), 0755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.dir, file), []byte(text), 0644); err != nil {
		r.t.Fatal(err)
	}
	r.git("add", "-A")
	r.git("commit", "-m", message)
	sha := r.git("rev-parse", "HEAD")
	// The remote is not left on the branch the platform pushes to.
	r.git("checkout", "--detach")
	return sha
}

// tests commits, in the worktree of the demand, what the tester would deliver.
func (r *testRemote) tests(file, text string) {
	r.t.Helper()
	path := filepath.Join(r.d.Workspace, file)
	os.MkdirAll(filepath.Dir(path), 0755)
	if err := os.WriteFile(path, []byte(text), 0644); err != nil {
		r.t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-m", "testes"}} {
		if _, err := Run(r.ctx, r.d.Workspace, "", "", nil, args...); err != nil {
			r.t.Fatal(err)
		}
	}
	head, err := Head(r.ctx, r.d.Workspace)
	if err != nil {
		r.t.Fatal(err)
	}
	r.d.CandidateSHA = head
}

func newTestRemote(t *testing.T) *testRemote {
	t.Helper()
	r := &testRemote{t: t, ctx: context.Background(), dir: filepath.Join(t.TempDir(), "remote")}
	if err := os.MkdirAll(r.dir, 0755); err != nil {
		t.Fatal(err)
	}
	r.git("init", "--initial-branch=main")
	os.WriteFile(filepath.Join(r.dir, "app.go"), []byte("package app\n"), 0644)
	r.git("add", ".")
	r.git("commit", "-m", "base")
	r.target = r.git("rev-parse", "HEAD")
	r.git("checkout", "-b", "feature/1674")
	r.git("checkout", "--detach")
	r.write("feature/1674", "app.go", "package app\n\nfunc Total() int { return 2 }\n", "card 1674")
	r.g = &Git{Root: filepath.Join(t.TempDir(), "root")}
	p := core.Product{ID: "p1", RepoURL: r.dir, BaseBranch: "main", TargetBranch: "main", TestPatterns: []string{"tests/**", "**/*_test.go"}}
	r.d = &core.Demand{ID: "d1", Kind: core.Test, Ref: "1674", Product: p, ProductID: p.ID, Stage: core.Testing}
	r.d.SetTestBranch("feature/1674")
	return r
}

// The worktree starts at the head of the branch of the person, on the controller's own branch;
// the changes of the card are measured from the commit the branch left the target from.
func TestPrepareTestStartsAtTheHeadOfTheBranchOfThePerson(t *testing.T) {
	r := newTestRemote(t)
	// The target moved on after the card left it: the base of the card is still where it left.
	r.write("main", "other.go", "package app\n", "outra entrega")
	head := r.git("rev-parse", "feature/1674")
	if err := r.g.PrepareTest(r.ctx, r.d, ""); err != nil {
		t.Fatal(err)
	}
	d := r.d
	if d.CandidateSHA != head || d.BaseSHA != head || d.Test.HeadSHA != head || d.TargetSHA != r.target || d.Branch != "feature/1674" {
		t.Fatalf("%+v %+v", d, d.Test)
	}
	branch, err := Run(r.ctx, d.Workspace, "", "", nil, "symbolic-ref", "--short", "HEAD")
	if err != nil || strings.TrimSpace(string(branch)) != core.LocalBranch(d.ID) {
		t.Fatal(string(branch), err)
	}
	if files, err := TestFiles(r.ctx, *d); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

// A branch that does not exist, or that has nothing of its own, leaves the demand as it was:
// resuming it prepares it again.
func TestPrepareTestRefusesABranchWithNothingToTest(t *testing.T) {
	r := newTestRemote(t)
	r.d.SetTestBranch("feature/nao-existe")
	err := r.g.PrepareTest(r.ctx, r.d, "")
	if err == nil || !strings.Contains(err.Error(), "não existe no repositório") || r.d.Workspace != "" {
		t.Fatal(err, r.d.Workspace)
	}
	r.git("branch", "feature/vazia", "main")
	r.d.SetTestBranch("feature/vazia")
	err = r.g.PrepareTest(r.ctx, r.d, "")
	if !errors.Is(err, ErrNoTestChanges) || r.d.Workspace != "" || r.d.Test.HeadSHA != "" {
		t.Fatal(err, r.d.Workspace)
	}
	// Fixed (the branch received the card), the same demand is prepared.
	r.write("feature/vazia", "app.go", "package app\n\nfunc Novo() {}\n", "card")
	if err = r.g.PrepareTest(r.ctx, r.d, ""); err != nil || r.d.Workspace == "" {
		t.Fatal(err)
	}
}

// What the branch receives after the demand read it is brought to the worktree; the tests the
// platform already wrote stay on top of the new head, in a line.
func TestSyncTestBringsTheNewHeadAndKeepsTheTests(t *testing.T) {
	r := newTestRemote(t)
	if err := r.g.PrepareTest(r.ctx, r.d, ""); err != nil {
		t.Fatal(err)
	}
	if moved, dropped, err := r.g.SyncTest(r.ctx, r.d, ""); err != nil || moved || dropped {
		t.Fatal(moved, dropped, err)
	}
	// No test yet: the worktree just follows the branch.
	second := r.write("feature/1674", "app.go", "package app\n\nfunc Total() int { return 3 }\n", "ajuste")
	r.d.TestedSHA = "x"
	moved, dropped, err := r.g.SyncTest(r.ctx, r.d, "")
	if err != nil || !moved || dropped || r.d.CandidateSHA != second || r.d.Test.HeadSHA != second || r.d.BaseSHA != second || r.d.TestedSHA != "" {
		t.Fatal(moved, dropped, err, r.d)
	}
	// With a test committed, the branch moves again: the test is replayed over the new head.
	r.tests("tests/total_test.txt", "total = 3\n")
	third := r.write("feature/1674", "doc.md", "nota\n", "documentação")
	moved, dropped, err = r.g.SyncTest(r.ctx, r.d, "")
	if err != nil || !moved || dropped || r.d.Test.HeadSHA != third || r.d.CandidateSHA == third {
		t.Fatal(moved, dropped, err, r.d)
	}
	parent, err := Run(r.ctx, r.d.Workspace, "", "", nil, "rev-parse", "HEAD~1")
	if err != nil || strings.TrimSpace(string(parent)) != third {
		t.Fatal(string(parent), err)
	}
	if files, err := TestFiles(r.ctx, *r.d); err != nil || strings.Join(files, ",") != "tests/total_test.txt" {
		t.Fatal(files, err)
	}
	if r.d.TargetSHA != r.target {
		t.Fatal(r.d.TargetSHA)
	}
}

// Tests that no longer apply over the new code are dropped: the next testing writes them again.
func TestSyncTestDropsTestsThatConflictWithTheNewHead(t *testing.T) {
	r := newTestRemote(t)
	if err := r.g.PrepareTest(r.ctx, r.d, ""); err != nil {
		t.Fatal(err)
	}
	r.tests("tests/total_test.txt", "da plataforma\n")
	head := r.write("feature/1674", "tests/total_test.txt", "da pessoa\n", "a pessoa escreveu o mesmo teste")
	moved, dropped, err := r.g.SyncTest(r.ctx, r.d, "")
	if err != nil || !moved || !dropped || r.d.CandidateSHA != head || r.d.Test.HeadSHA != head {
		t.Fatal(moved, dropped, err, r.d)
	}
	if status, err := Run(r.ctx, r.d.Workspace, "", "", nil, "status", "--porcelain"); err != nil || strings.TrimSpace(string(status)) != "" {
		t.Fatal(string(status), err)
	}
	if files, err := TestFiles(r.ctx, *r.d); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

// The tests are pushed onto the branch of the person only when approved on the commit, only
// files of the test patterns, and never over commits the demand has not read.
func TestPushTestsPublishesOnlyApprovedTestsWithoutForce(t *testing.T) {
	r := newTestRemote(t)
	if err := r.g.PrepareTest(r.ctx, r.d, ""); err != nil {
		t.Fatal(err)
	}
	head := r.d.Test.HeadSHA
	r.tests("tests/total_test.txt", "total = 2\n")
	if err := r.g.PushTests(r.ctx, *r.d, ""); err == nil || !strings.Contains(err.Error(), "testes aprovados") {
		t.Fatal(err)
	}
	r.d.TestedSHA = r.d.CandidateSHA

	// Another branch is out of the scope of the demand.
	other := *r.d
	other.Branch = "main"
	if err := r.g.PushTests(r.ctx, other, ""); err == nil || !strings.Contains(err.Error(), "fora do escopo") {
		t.Fatal(err)
	}
	// A demand of another kind never pushes onto a branch of a person.
	bug := *r.d
	bug.Kind = core.Bug
	if err := r.g.PushTests(r.ctx, bug, ""); err == nil || !strings.Contains(err.Error(), "fora do escopo") {
		t.Fatal(err)
	}

	// The branch moved after the demand read it: the push is refused, nothing is overwritten.
	moved := r.write("feature/1674", "doc.md", "nota\n", "commit da pessoa durante o teste")
	if err := r.g.PushTests(r.ctx, *r.d, ""); !errors.Is(err, ErrBranchMoved) {
		t.Fatal(err)
	}
	if got := r.git("rev-parse", "feature/1674"); got != moved {
		t.Fatal("a branch da pessoa foi sobrescrita", got)
	}
	// Synced and approved again, the same tests go on top of the commit of the person.
	if m, dropped, err := r.g.SyncTest(r.ctx, r.d, ""); err != nil || !m || dropped {
		t.Fatal(m, dropped, err)
	}
	r.d.TestedSHA = r.d.CandidateSHA
	if err := r.g.PushTests(r.ctx, *r.d, ""); err != nil {
		t.Fatal(err)
	}
	if got := r.git("rev-parse", "feature/1674"); got != r.d.CandidateSHA {
		t.Fatal(got, r.d.CandidateSHA)
	}
	if parent := r.git("rev-parse", "feature/1674~1"); parent != moved {
		t.Fatal(parent, moved, head)
	}
	if main := r.git("rev-parse", "main"); main != r.target {
		t.Fatal("a branch de destino mudou", main)
	}
}

// A file outside the test patterns never reaches the branch of the person, even approved.
func TestPushTestsRefusesFilesOutsideTheTestPatterns(t *testing.T) {
	r := newTestRemote(t)
	if err := r.g.PrepareTest(r.ctx, r.d, ""); err != nil {
		t.Fatal(err)
	}
	head := r.d.Test.HeadSHA
	r.tests("app.go", "package app\n\nfunc Total() int { return 99 }\n")
	r.d.TestedSHA = r.d.CandidateSHA
	err := r.g.PushTests(r.ctx, *r.d, "")
	if err == nil || !strings.Contains(err.Error(), "fora dos padrões de teste: app.go") {
		t.Fatal(err)
	}
	if got := r.git("rev-parse", "feature/1674"); got != head {
		t.Fatal(got)
	}
}

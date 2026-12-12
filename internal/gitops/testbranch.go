package gitops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// A demand of kind Test (decision 54) works on the branch a person developed a card on. Its
// worktree, on the controller's own local branch, starts at the head of that branch; the commits
// the platform adds (only tests) stay linear on top of it and are pushed onto the same branch,
// without force. Nothing else of the person's branch is ever written.

// ErrBranchMoved says the branch of the person received commits after the demand last read it:
// the push of the tests was refused, and the demand tests again over the new head.
var ErrBranchMoved = errors.New("a branch do card recebeu commits depois do teste")

// ErrNoTestChanges says the branch of the person has nothing of its own to test.
var ErrNoTestChanges = errors.New("a branch do card não tem alterações em relação à branch de destino")

// fetchTest updates the clone of the product with the target branch and the branch of the person
// and returns the clone and the head of that branch.
func (g *Git) fetchTest(ctx context.Context, d *core.Demand, token string) (string, string, error) {
	if !core.TestOnly(*d) || d.Test == nil || d.Test.Branch == "" {
		return "", "", errors.New("demanda de teste sem a branch do card")
	}
	if err := ValidateBranch(d.Test.Branch); err != nil {
		return "", "", err
	}
	dir, err := g.fetch(ctx, d.Product, token, d.Test.Branch)
	if err != nil {
		if strings.Contains(err.Error(), "couldn't find remote ref") {
			return "", "", fmt.Errorf("a branch %s não existe no repositório do produto: confira o nome da branch do card (ou envie a branch ao repositório) e retome a demanda", d.Test.Branch)
		}
		return "", "", err
	}
	head, err := Run(ctx, dir, "", "", nil, "rev-parse", "refs/remotes/origin/"+d.Test.Branch)
	return dir, strings.TrimSpace(string(head)), err
}

// testBase is the commit the changes of the card are measured from: the latest commit of the
// target branch that the branch of the person already has.
func testBase(ctx context.Context, dir string, d *core.Demand, head string) (string, error) {
	out, err := Run(ctx, dir, "", "", nil, "merge-base", "refs/remotes/origin/"+d.Product.TargetBranch, head)
	if err != nil {
		return "", fmt.Errorf("a branch %s não tem história em comum com a branch de destino %s: %w", d.Test.Branch, d.Product.TargetBranch, err)
	}
	base := strings.TrimSpace(string(out))
	if base == head {
		return "", fmt.Errorf("%w (%s está contida em %s): não há o que testar", ErrNoTestChanges, d.Test.Branch, d.Product.TargetBranch)
	}
	return base, nil
}

// PrepareTest creates the worktree of a demand of kind Test at the head of the branch of the
// person. BaseSHA is that head (what the platform adds is everything after it) and TargetSHA is
// the commit of the target branch the changes of the card are measured from, so the stage and
// the gates see what the person changed (the parent of the snapshot) and the guidance of the
// repository still comes from the target branch.
func (g *Git) PrepareTest(ctx context.Context, d *core.Demand, token string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	dir, head, err := g.fetchTest(ctx, d, token)
	if err != nil {
		return err
	}
	// Nothing of the demand changes before the branch proved to have something to test: a
	// failure here leaves it in the backlog state, and resuming it prepares it again.
	if _, err = testBase(ctx, dir, d, head); err != nil {
		return err
	}
	workspace := filepath.Join(g.Root, "worktrees", d.ID)
	if err = os.MkdirAll(filepath.Dir(workspace), 0700); err != nil {
		return err
	}
	// A crash after worktree creation resumes the same owned directory and branch, at the commit
	// it was created on: the next sync brings whatever the branch received since.
	if _, err = os.Stat(filepath.Join(workspace, ".git")); errors.Is(err, os.ErrNotExist) {
		if _, err = Run(ctx, dir, "", "", nil, "worktree", "add", "-b", core.LocalBranch(d.ID), workspace, head); err != nil {
			return err
		}
	}
	sha, err := Head(ctx, workspace)
	if err != nil {
		return err
	}
	base, err := testBase(ctx, dir, d, sha)
	if err != nil {
		return err
	}
	d.Workspace, d.Branch = workspace, d.Test.Branch
	d.CandidateSHA, d.BaseSHA, d.TargetSHA = sha, sha, base
	d.Test.HeadSHA, d.Test.PushedSHA = sha, ""
	d.TestedSHA, d.ReviewedSHA = "", ""
	return nil
}

// SyncTest brings to the worktree what the branch of the person received since the demand last
// read it. The tests the platform already committed are replayed over the new head (the history
// stays linear, so the push is a fast-forward); when they no longer apply, they are dropped and
// the next testing writes them again. moved reports a new head; dropped, that tests were lost.
func (g *Git) SyncTest(ctx context.Context, d *core.Demand, token string) (moved, dropped bool, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	dir, head, err := g.fetchTest(ctx, d, token)
	if err != nil {
		return false, false, err
	}
	if head == d.Test.HeadSHA {
		return false, false, nil
	}
	if err = g.ownWorktree(ctx, *d); err != nil {
		return false, false, err
	}
	// Checked before anything changes: a branch that lost its changes keeps the demand as it was.
	base, err := testBase(ctx, dir, d, head)
	if err != nil {
		return false, false, err
	}
	if d.CandidateSHA != d.Test.HeadSHA {
		if _, err = Run(ctx, d.Workspace, "", "", nil, "rebase", "--onto", head, d.Test.HeadSHA); err != nil {
			Run(ctx, d.Workspace, "", "", nil, "rebase", "--abort")
			dropped = true
		}
	}
	if dropped || d.CandidateSHA == d.Test.HeadSHA {
		if _, err = Run(ctx, d.Workspace, "", "", nil, "reset", "--hard", head); err != nil {
			return false, false, err
		}
	}
	if d.CandidateSHA, err = Head(ctx, d.Workspace); err != nil {
		return false, false, err
	}
	d.Test.HeadSHA, d.BaseSHA, d.TargetSHA = head, head, base
	d.TestedSHA, d.ReviewedSHA = "", ""
	return true, dropped, nil
}

// ownWorktree checks that the worktree is on the controller's branch of the demand, at the
// commit the controller recorded.
func (g *Git) ownWorktree(ctx context.Context, d core.Demand) error {
	sha, err := Head(ctx, d.Workspace)
	if err != nil {
		return err
	}
	if sha != d.CandidateSHA {
		return errors.New("worktree mudou fora do controlador")
	}
	branch, err := Run(ctx, d.Workspace, "", "", nil, "symbolic-ref", "--short", "HEAD")
	if err != nil || strings.TrimSpace(string(branch)) != core.LocalBranch(d.ID) {
		return errors.New("worktree fora da branch da demanda")
	}
	return nil
}

// TestFiles lists the files the platform added or changed after the head of the branch of the
// person: the tests of the demand.
func TestFiles(ctx context.Context, d core.Demand) ([]string, error) {
	if d.Test == nil || d.Test.HeadSHA == "" || d.CandidateSHA == d.Test.HeadSHA {
		return nil, nil
	}
	out, err := Run(ctx, d.Workspace, "", "", nil, "-c", "core.quotepath=false", "diff", "--name-only", "-z", d.Test.HeadSHA, d.CandidateSHA)
	if err != nil {
		return nil, err
	}
	files := []string{}
	for _, f := range strings.Split(string(out), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}

// PushTests publishes the tests of a demand of kind Test on the branch of the person. It needs
// the gates approved on the commit, a linear history over the head the demand read and nothing
// but files of the test patterns of the product after it. Never forced: when the branch moved
// meanwhile, the push is refused and the answer is ErrBranchMoved.
func (g *Git) PushTests(ctx context.Context, d core.Demand, token string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !core.TestOnly(d) || d.Test == nil || d.Test.Branch == "" || d.Branch != d.Test.Branch || d.Test.HeadSHA == "" {
		return errors.New("branch fora do escopo da demanda")
	}
	if err := ValidateBranch(d.Branch); err != nil {
		return err
	}
	if err := g.ownWorktree(ctx, d); err != nil {
		return err
	}
	if d.CandidateSHA != d.TestedSHA {
		return errors.New("commit atual não possui testes aprovados")
	}
	// Only fast-forwards of the head that was read: the commits of the platform, in a line.
	if out, err := Run(ctx, d.Workspace, "", "", nil, "merge-base", d.Test.HeadSHA, d.CandidateSHA); err != nil || strings.TrimSpace(string(out)) != d.Test.HeadSHA {
		return errors.New("os commits da demanda não partem do commit lido da branch do card")
	}
	if out, err := Run(ctx, d.Workspace, "", "", nil, "rev-list", "--merges", d.Test.HeadSHA+".."+d.CandidateSHA); err != nil || strings.TrimSpace(string(out)) != "" {
		return errors.New("a demanda de teste não publica merges na branch do card")
	}
	files, err := TestFiles(ctx, d)
	if err != nil {
		return err
	}
	for _, f := range files {
		if !core.TestPath(d.Product.TestPatterns, f) {
			return fmt.Errorf("a publicação levaria à branch do card um arquivo fora dos padrões de teste: %s", f)
		}
	}
	_, err = Run(ctx, d.Workspace, token, d.Product.RepoURL, nil, "push", "origin", d.CandidateSHA+":refs/heads/"+d.Branch)
	if err != nil && (strings.Contains(err.Error(), "non-fast-forward") || strings.Contains(err.Error(), "rejected") || strings.Contains(err.Error(), "fetch first")) {
		return fmt.Errorf("%w: %s", ErrBranchMoved, err)
	}
	return err
}

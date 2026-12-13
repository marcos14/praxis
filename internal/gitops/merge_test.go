package gitops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// A failure git reports only on stdout (git merge lists its conflicts there) keeps the message.
func TestRunKeepsStdoutWhenStderrIsEmpty(t *testing.T) {
	ctx, repo := context.Background(), t.TempDir()
	git := func(args ...string) {
		t.Helper()
		if _, err := Run(ctx, repo, "", "", nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "--initial-branch=main")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("base\n"), 0644)
	git("add", ".")
	git("commit", "-m", "base")
	git("checkout", "-b", "other")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("other\n"), 0644)
	git("commit", "-am", "other")
	git("checkout", "main")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("main\n"), 0644)
	git("commit", "-am", "main")
	_, err := Run(ctx, repo, "", "", nil, "merge", "--no-edit", "other")
	if err == nil || !strings.Contains(err.Error(), "CONFLICT") || !strings.Contains(err.Error(), "a.txt") {
		t.Fatal(err)
	}
	git("merge", "--abort")

	// MergeTarget keeps the merge with the markers and returns the conflicted files; the
	// markers are seen against the target, and not once the file is resolved.
	g := &Git{Root: t.TempDir()}
	d := &core.Demand{ID: "merge", Product: core.Product{ID: "merge", RepoURL: repo, BaseBranch: "main", TargetBranch: "other"}}
	if err := g.Prepare(ctx, d, ""); err != nil {
		t.Fatal(err)
	}
	other, _ := Run(ctx, repo, "", "", nil, "rev-parse", "other")
	target := strings.TrimSpace(string(other))
	conflicts, err := g.MergeTarget(ctx, d, target)
	if err != nil || strings.Join(conflicts, ",") != "a.txt" || d.TargetSHA != target {
		t.Fatal(conflicts, err)
	}
	if head, _ := Head(ctx, d.Workspace); head != d.CandidateSHA {
		t.Fatal("merge not committed")
	}
	if files, err := ConflictMarkers(ctx, d.Workspace, target, d.CandidateSHA); err != nil || strings.Join(files, ",") != "a.txt" {
		t.Fatal(files, err)
	}
	os.WriteFile(filepath.Join(d.Workspace, "a.txt"), []byte("main and other\n"), 0644)
	if _, err := Run(ctx, d.Workspace, "", "", nil, "commit", "-am", "resolved"); err != nil {
		t.Fatal(err)
	}
	head, _ := Head(ctx, d.Workspace)
	if files, err := ConflictMarkers(ctx, d.Workspace, target, head); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

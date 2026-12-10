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

// A target that moved with a conflict at the publication sends the demand back to development
// with the conflicted files (decision 40): the merge is kept with the markers, nothing with them
// is tested, reviewed or published, and the PR opens once development resolved them.
func TestTargetConflictGoesBackToDevelopment(t *testing.T) {
	e, d, a, _, pub := fixture(t)
	ctx := context.Background()
	for _, stage := range []core.Stage{core.Analysis, core.Development, core.Testing, core.Review} {
		if d.Stage != stage {
			t.Fatal(d.Stage, stage)
		}
		step(t, e, d, a)
	}
	// Another demand reached the target with the same file, other content.
	source := filepath.Join(filepath.Dir(e.Root), "source")
	os.WriteFile(filepath.Join(source, "feature.txt"), []byte("other demand\n"), 0644)
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", "other demand"}, {"push", d.Product.RepoURL, "main"}} {
		if _, err := gitops.Run(ctx, source, "", "", nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	target, _ := gitops.Run(ctx, source, "", "", nil, "rev-parse", "HEAD")
	step(t, e, d, a)
	if d.Stage != core.Development || d.Status != "queued" || d.Iteration != 2 || pub.calls != 0 {
		t.Fatalf("%+v", d)
	}
	if d.TargetSHA != strings.TrimSpace(string(target)) || len(d.Feedback) != 1 || !strings.Contains(d.Feedback[0], "feature.txt") || !strings.Contains(d.Feedback[0], "<<<<<<<") {
		t.Fatalf("%+v", d)
	}
	b, _ := os.ReadFile(filepath.Join(d.Workspace, "feature.txt"))
	if !strings.Contains(string(b), "<<<<<<< ") || !strings.Contains(string(b), "other demand") {
		t.Fatalf("%q", b)
	}
	if head, _ := gitops.Head(ctx, d.Workspace); head != d.CandidateSHA {
		t.Fatal("merge not committed")
	}
	if !hasEvent(t, e, d.ID, "target_conflict", "feature.txt") {
		t.Fatal("no conflict event")
	}
	// Moved past development with the markers (a human, for instance): testing does not run.
	unresolved := *d
	unresolved.Stage, unresolved.Iteration = core.Testing, 1
	step(t, e, &unresolved, a)
	if unresolved.Stage != core.Development || unresolved.Iteration != 2 || !strings.Contains(unresolved.Feedback[0], "ainda tem marcadores") {
		t.Fatalf("%+v", unresolved)
	}
	runs, _ := e.Store.Runs(d.ID)
	for _, r := range runs {
		if r.Stage == core.Testing && r.InputSHA == d.CandidateSHA {
			t.Fatal("testing ran with the markers")
		}
	}
	// The fake development rewrites feature.txt: the conflict is resolved and the PR opens.
	untilPR(t, e, d, a)
	if pub.calls != 1 {
		t.Fatal(pub.calls)
	}
	if _, err := gitops.Run(ctx, d.Workspace, "", "", nil, "merge-base", "--is-ancestor", d.TargetSHA, d.TestedSHA); err != nil {
		t.Fatal("published without the target", err)
	}
}

func hasEvent(t *testing.T, e *Engine, id, kind, text string) bool {
	t.Helper()
	events, err := e.Store.Events(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if ev.Kind == kind && strings.Contains(ev.Message, text) {
			return true
		}
	}
	return false
}

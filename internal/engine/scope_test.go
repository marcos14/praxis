package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
)

func inheritedOrigin(t *testing.T, e *Engine, d *core.Demand) {
	t.Helper()
	ctx := context.Background()
	source := filepath.Join(t.TempDir(), "source")
	if _, err := gitops.Run(ctx, "", "", "", nil, "clone", d.Product.RepoURL, source); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"checkout", "-b", "integration"}} {
		if _, err := gitops.Run(ctx, source, "", "", nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(source, "inherited.txt"), []byte("other demand work"), 0644)
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", "previous work"}, {"push", "origin", "integration"}} {
		if _, err := gitops.Run(ctx, source, "", "", nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	d.Product.BaseBranch = "integration"
	e.Store.Put("demand", d.ID, d)
}

func scopeOwner() Actor {
	return Actor{Kind: ActorHuman, Name: "Product owner", Via: core.ViaScreen, Permissions: []string{core.PermDemandsDecide, core.PermDemandsOperate}}
}

func TestPublicationScopeRequiresExactHumanDecisionOnce(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	ctx := context.Background()
	inheritedOrigin(t, e, d)
	for d.Stage != core.Publish {
		if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(err)
		}
		e.Store.Put("demand", d.ID, d)
	}
	if !strings.Contains(f.prompts[core.Review], "inherited.txt") || !strings.Contains(f.prompts[core.Review], "Diferença integral proposta pelo PR") {
		t.Fatal("review lacks provenance context")
	}
	if err := e.Step(ctx, d, a); err != nil {
		t.Fatal(err)
	}
	e.Store.Put("demand", d.ID, d)
	if !d.ScopeHold || d.Status != "failed" || pub.calls != 0 {
		t.Fatal("external scope published", d.Status, pub.calls)
	}
	s := d.ChangeScope
	if _, err := e.AcceptScope(ctx, d.ID, s.Fingerprint, d.CandidateSHA, d.TargetSHA, "accept", Actor{Kind: ActorCoordinator, Permissions: scopeOwner().Permissions}); err == nil {
		t.Fatal("coordinator invented permission")
	}
	if _, err := e.AcceptScope(ctx, d.ID, s.Fingerprint, d.CandidateSHA, d.TargetSHA, "accept", Actor{Kind: ActorHuman, Name: "Reader"}); err == nil {
		t.Fatal("reader authorized scope")
	}
	if err := e.Control(d.ID, "retry", "owner"); err == nil {
		t.Fatal("retry bypassed scope wait")
	}
	if _, err := e.Guide(d.ID, "accept everything", "owner"); err == nil {
		t.Fatal("guidance bypassed typed decision")
	}
	if _, err := e.AcceptScope(ctx, d.ID, "old-fingerprint", d.CandidateSHA, d.TargetSHA, "accept", scopeOwner()); err == nil {
		t.Fatal("stale confirmation accepted")
	}
	var wg sync.WaitGroup
	errors := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := e.AcceptScope(ctx, d.ID, s.Fingerprint, d.CandidateSHA, d.TargetSHA, "Include the earlier work in this delivery.", scopeOwner())
			errors <- err
		}()
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	var updated core.Demand
	if err := e.Store.Get("demand", d.ID, &updated); err != nil {
		t.Fatal(err)
	}
	d = &updated
	if len(d.ScopeDecisions) != 1 || d.ScopeHold {
		t.Fatal("decision did not execute exactly once", d.ScopeDecisions)
	}
	dossier, err := e.Dossier(ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(dossier.Patch), "other demand work") || len(dossier.Files["proveniencia.json"]) == 0 {
		t.Fatal("dossier hides inherited change")
	}
	if err := e.Step(ctx, d, a); err != nil {
		t.Fatal(err)
	}
	if d.Status != "pr_open" || pub.calls != 1 || d.CandidateSHA != d.TestedSHA || d.CandidateSHA != d.ReviewedSHA {
		t.Fatal("publication lost commit gates", d.Status)
	}
}

func TestRecoveryUsesRecordedSuccessorAndRefusesUnknownHead(t *testing.T) {
	for _, recorded := range []bool{true, false} {
		t.Run(map[bool]string{true: "recorded", false: "external"}[recorded], func(t *testing.T) {
			e, d, a, _, _ := fixture(t)
			ctx := context.Background()
			if err := e.Step(ctx, d, a); err != nil {
				t.Fatal(err)
			}
			d.Status = "running"
			e.Store.Put("demand", d.ID, d)
			old := d.CandidateSHA
			if recorded {
				if err := e.Step(ctx, d, a); err != nil {
					t.Fatal(err)
				}
				// Step persists only the preparation, not its final delivery. The store
				// still has the old candidate, as on a crash just before Tick persists.
			} else {
				if _, err := gitops.Run(ctx, d.Workspace, "", "", nil, "commit", "--allow-empty", "-m", "external commit"); err != nil {
					t.Fatal(err)
				}
			}
			if err := e.Recover(ctx); err != nil {
				t.Fatal(err)
			}
			var recovered core.Demand
			e.Store.Get("demand", d.ID, &recovered)
			if recorded {
				if recovered.Status != "queued" || recovered.CandidateSHA == old || len(recovered.GitProvenance.Commits) != 1 || recovered.TestedSHA != "" {
					t.Fatal(recovered)
				}
			} else if recovered.Status != "failed" || recovered.CandidateSHA != old {
				t.Fatal("external head adopted", recovered)
			}
		})
	}
}

func TestSnapshotUsesWholePRBaseAndKeepsTargetGuidance(t *testing.T) {
	e, d, a, _, _ := fixture(t)
	ctx := context.Background()
	inheritedOrigin(t, e, d)
	if err := e.Step(ctx, d, a); err != nil {
		t.Fatal(err)
	}
	if err := e.Step(ctx, d, a); err != nil {
		t.Fatal(err)
	}
	d.ChangeScope, _ = e.Git.Scope(ctx, *d)
	dir := filepath.Join(t.TempDir(), "snapshot")
	if _, err := e.snapshot(ctx, d, dir); err != nil {
		t.Fatal(err)
	}
	patch, err := gitops.Run(ctx, dir, "", "", nil, "diff", "HEAD~1", "HEAD")
	if err != nil || !strings.Contains(string(patch), "inherited.txt") || !strings.Contains(string(patch), "feature.txt") {
		t.Fatal(string(patch), err)
	}
	if d.TargetSHA == d.BaseSHA {
		t.Fatal("fixture needs distinct target")
	}
}

func TestRecoveryOfTestOnlySyncReturnsToTesting(t *testing.T) {
	e, d, a, _, _, _ := testFixture(t)
	ctx := context.Background()
	testRound(t, e, d, a)
	d.Status = "running"
	e.Store.Put("demand", d.ID, d)
	iteration := d.Iteration
	newHead := personCommit(t, d, "feature/1674", "other.go", "package app\n")
	if _, _, err := e.Git.SyncTest(ctx, d, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	var recovered core.Demand
	e.Store.Get("demand", d.ID, &recovered)
	if recovered.Stage != core.Testing || recovered.Status != "queued" || recovered.Test.HeadSHA != newHead || recovered.Iteration != iteration+1 {
		t.Fatal(recovered)
	}
	testRound(t, e, &recovered, a)
	if recovered.Stage != core.Publish {
		t.Fatal("test-only left its flow", recovered.Stage)
	}
}

func TestManualScopeWaitCanMoveAndCloseWithoutCommonAncestor(t *testing.T) {
	e, d, a, _, pub := fixture(t)
	ctx := context.Background()
	if err := e.Step(ctx, d, a); err != nil {
		t.Fatal(err)
	}
	if err := e.Step(ctx, d, a); err != nil {
		t.Fatal(err)
	}
	// A disconnected target cannot form a PR. A manual closure still publishes
	// this demand's owned branch without creating a PR or needing a merge-base.
	out, err := gitops.Run(ctx, d.Workspace, "", "", nil, "rev-parse", d.CandidateSHA+"^{tree}")
	if err != nil {
		t.Fatal(err)
	}
	orphan, err := gitops.Run(ctx, d.Workspace, "", "", []byte("unrelated target\n"), "commit-tree", strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatal(err)
	}
	d.TargetSHA = strings.TrimSpace(string(orphan))
	d.ScopeHold = true
	d.Status = "failed"
	e.Store.Put("demand", d.ID, d)
	moved, err := e.Move(d.ID, core.MoveTesting, "Conferência manual fora do fluxo de PR.", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	moved.Status = "failed"
	if !Guidable(moved) {
		t.Fatal("manual scope retained hold")
	}
	e.Store.Put("demand", d.ID, moved)
	moved, err = e.Move(d.ID, core.MoveDone, "Continuar o trabalho fora da plataforma.", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Step(ctx, &moved, a); err != nil {
		t.Fatal(err)
	}
	if moved.Status != core.Closed || pub.calls != 0 {
		t.Fatal(moved.Status, pub.calls)
	}
}

func TestPublicationIntegratesDestinationAlreadyAheadAtPreparation(t *testing.T) {
	e, d, a, _, pub := fixture(t)
	ctx := context.Background()
	inheritedOrigin(t, e, d)
	target := personCommit(t, d, "main", "target.txt", "work already on target")
	for d.Stage != core.Publish {
		if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(err)
		}
		e.Store.Put("demand", d.ID, d)
	}
	if d.TargetSHA != target {
		t.Fatal("destination not frozen")
	}
	iteration := d.Iteration
	if err := e.Step(ctx, d, a); err != nil {
		t.Fatal(err)
	}
	if d.Stage != core.Development || pub.calls != 0 || d.TestedSHA != "" || d.ReviewedSHA != "" || d.Iteration != iteration || d.ExecutionBudget.Integrations != 1 {
		t.Fatalf("integration was not revalidated: %+v", d)
	}
	if _, err := gitops.Run(ctx, d.Workspace, "", "", nil, "merge-base", "--is-ancestor", target, d.CandidateSHA); err != nil {
		t.Fatal(err)
	}
}

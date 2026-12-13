package gitops

import (
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

func TestScopeSeparatesOwnInheritedTargetAndWholePR(t *testing.T) {
	r := normalRemote(t, "feature/1674")
	if err := r.g.Prepare(r.ctx, r.d, ""); err != nil {
		t.Fatal(err)
	}
	applyFile(t, r, "own.txt", "own work")
	target := r.write("main", "target.txt", "target work", "target advance")
	if _, err := r.g.Target(r.ctx, *r.d, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := r.g.MergeTarget(r.ctx, r.d, target); err != nil {
		t.Fatal(err)
	}
	s, err := r.g.Scope(r.ctx, *r.d)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(s.OwnFiles, ",") != "own.txt" || strings.Join(s.TargetFiles, ",") != "target.txt" || strings.Join(s.InheritedFiles, ",") != "app.go" || strings.Join(s.FinalFiles, ",") != "app.go,own.txt" || !s.NeedsDecision || s.Unknown {
		t.Fatalf("scope: %+v", s)
	}
	patch, err := r.g.ReviewDiff(r.ctx, *r.d)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(patch), "Total") || !strings.Contains(string(patch), "own work") || strings.Contains(string(patch), "target work") {
		t.Fatal("final diff hides or misattributes changes", string(patch))
	}
	r.d.ChangeScope = s
	r.d.ScopeDecisions = []core.ScopeDecision{{Fingerprint: s.Fingerprint, CandidateSHA: s.CandidateSHA, TargetSHA: s.TargetSHA, By: "owner", Text: "include inherited app"}}
	if !core.ScopeAccepted(*r.d) {
		t.Fatal("exact scope refused")
	}
	applyFile(t, r, "own.txt", "new work")
	r.d.ChangeScope, err = r.g.Scope(r.ctx, *r.d)
	if err != nil {
		t.Fatal(err)
	}
	if core.ScopeAccepted(*r.d) {
		t.Fatal("old acceptance authorizes a new candidate")
	}
}

func TestScopeDifferentBranchNamesAndFastForwardRestartNeedNoExternalAcceptance(t *testing.T) {
	r := normalRemote(t, "main")
	if err := r.g.Prepare(r.ctx, r.d, ""); err != nil {
		t.Fatal(err)
	}
	r.write("main", "first.txt", "one", "one")
	target := r.write("main", "second.txt", "two", "two")
	if _, err := r.g.Target(r.ctx, *r.d, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := r.g.MergeTarget(r.ctx, r.d, target); err != nil {
		t.Fatal(err)
	}
	if err := r.g.Restart(r.ctx, r.d); err != nil {
		t.Fatal(err)
	}
	applyFile(t, r, "own.txt", "own work")
	s, err := r.g.Scope(r.ctx, *r.d)
	if err != nil {
		t.Fatal(err)
	}
	if s.Unknown || s.NeedsDecision || len(s.InheritedFiles) > 0 || strings.Join(s.OwnFiles, ",") != "own.txt" {
		t.Fatalf("scope: %+v", s)
	}
	// Different names with identical contents have no inherited scope either.
	r2 := normalRemote(t, "feature/1674")
	r2.git("branch", "-f", "feature/1674", r2.target)
	if err := r2.g.Prepare(r2.ctx, r2.d, ""); err != nil {
		t.Fatal(err)
	}
	applyFile(t, r2, "own.txt", "own")
	s, err = r2.g.Scope(r2.ctx, *r2.d)
	if err != nil || s.NeedsDecision {
		t.Fatal(s, err)
	}
}

func TestScopeLegacyUnknownNeverInventsAuthorshipAndEmptyPRDoesNotBlock(t *testing.T) {
	r := normalRemote(t, "main")
	if err := r.g.Prepare(r.ctx, r.d, ""); err != nil {
		t.Fatal(err)
	}
	r.d.GitProvenance = &core.GitProvenance{Version: 1, Legacy: true}
	s, err := r.g.Scope(r.ctx, *r.d)
	if err != nil || s.Unknown || !s.OriginUnknown || s.NeedsDecision || s.OriginSHA != "" {
		t.Fatal(s, err)
	}
	applyFile(t, r, "own.txt", "known now")
	s, err = r.g.Scope(r.ctx, *r.d)
	if err != nil || s.Unknown || !s.OriginUnknown || s.NeedsDecision || len(s.OwnFiles) != 1 {
		t.Fatal(s, err)
	}
	r.tests("unknown.txt", "unregistered historical change")
	if _, err := r.g.MergeTarget(r.ctx, r.d, r.d.TargetSHA); err != nil {
		t.Fatal(err)
	}
	s, err = r.g.Scope(r.ctx, *r.d)
	if err != nil || !s.Unknown || !s.NeedsDecision || len(s.OwnFiles) != 1 {
		t.Fatal(s, err)
	}
}

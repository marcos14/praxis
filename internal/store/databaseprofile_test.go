package store

import (
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

func TestDatabaseProfilesReevaluationProjectionPreservesLegacy(t *testing.T) {
	p := core.Product{ID: "p", TestEnvironmentRevision: "v1"}
	legacy := []any{p.StageTimeoutMinutes, p.Checks, p.SharedResources, p.TestEnvironmentRevision, p.TestEnv, p.Health, p.Trust, p.TrustCeilings, p.RepoURL, p.Owner, p.RunnerImage, p.VMImage, p.Platform, p.SetupCommand, p.Sources, p.BaseBranch, p.TargetBranch, p.StageHarness, p.Routes, p.AttemptsPerCause}
	projection, _ := factProjection("product", []byte(core.JSON(p)))
	if core.JSON(projection) != core.JSON(legacy) {
		t.Fatal("legacy product facts became stale without a catalog")
	}
	p.DatabaseProfiles = []core.DatabaseProfile{{ID: "erp", Name: "ERP", EnvID: "private-reference", Revision: "profile-v1"}}
	first, _ := factProjection("product", []byte(core.JSON(p)))
	p.DatabaseProfiles[0].EnvID = "other-reference"
	ref, _ := factProjection("product", []byte(core.JSON(p)))
	if core.JSON(first) != core.JSON(ref) {
		t.Fatal("internal vault reference entered public fact identity")
	}
	p.DatabaseProfiles[0].Revision = "profile-v2"
	rotated, _ := factProjection("product", []byte(core.JSON(p)))
	if core.JSON(rotated) == core.JSON(first) {
		t.Fatal("profile rotation did not wake reevaluation")
	}
}

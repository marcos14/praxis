package engine

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

func TestDatabaseProfilesFingerprintAndDossier(t *testing.T) {
	p := core.Product{ID: "p", Name: "Produto", RepoURL: "repo", TestEnvironmentRevision: "default-v1", Health: &core.HealthPolicy{Enabled: true, Hermetic: true, EnvironmentVersion: "v1", ContextFiles: []string{"fixture"}, MaxRunSeconds: 60, MaxRunsPerDay: 1, MaxSecondsPerDay: 60}}
	legacy, _ := json.Marshal([]any{p.ID, p.RepoURL, p.BaseBranch, p.TargetBranch, p.Platform, p.RunnerImage, p.VMImage, p.SetupCommand, p.Checks, p.Health, p.TestEnv, p.TestEnvironmentRevision, p.SharedResources, p.Sources})
	before := healthConfiguration(p)
	if before != core.CaseDigest(string(legacy)) {
		t.Fatal("product without catalog lost its legacy fingerprint")
	}
	p.DatabaseProfiles = []core.DatabaseProfile{{ID: "erp", Name: "ERP", EnvID: "private-reference", Revision: "profile-v1"}}
	catalog := healthConfiguration(p)
	if catalog == before || mutableObservation(p) == "" {
		t.Fatal("catalog did not invalidate equivalence")
	}
	p.DatabaseProfiles[0].Revision = "profile-v2"
	if healthConfiguration(p) == catalog {
		t.Fatal("profile rotation preserved obsolete fingerprint")
	}
	clean := dossierProduct(p)
	if strings.Contains(core.JSON(clean), "private-reference") || p.DatabaseProfiles[0].EnvID != "private-reference" {
		t.Fatal("dossier leaked vault reference or changed stored product")
	}
	p.DatabaseProfiles = nil
	p.TestEnvironmentRevision = "catalog-removed"
	if healthConfiguration(p) == before {
		t.Fatal("removing catalog resurrected an old observation")
	}
}

func TestDatabaseProfilesAreNotLoadedByDefaultEnvironment(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "praxis.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	v, err := security.NewVault(s, dir, "")
	if err != nil {
		t.Fatal(err)
	}
	defaultID, _ := v.Put("", core.JSON(map[string]string{"DB_PASSWORD": "default-private-value"}))
	profileID, _ := v.Put("", core.JSON(map[string]string{"DB_PASSWORD": "profile-private-value", "DB_ADDRESS": "profile-private-address"}))
	p := core.Product{TestEnvID: defaultID, TestEnv: []string{"DB_PASSWORD"}, DatabaseProfiles: []core.DatabaseProfile{{ID: "erp", Name: "ERP", EnvID: profileID, Env: []string{"DB_PASSWORD", "DB_ADDRESS"}}}}
	e := New(s, v, nil, nil, nil, dir)
	env, err := e.envFromProduct(p)
	if err != nil || len(env) != 1 || env["DB_PASSWORD"] != "default-private-value" {
		t.Fatal("profile values entered execution without selection", err)
	}
}

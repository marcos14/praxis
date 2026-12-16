package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

func profileFixture() []core.DatabaseProfile {
	return []core.DatabaseProfile{{ID: "erp-hml", Name: "ERP_HML.FDB", Aliases: []string{"ERP_TESTE"}, Env: []string{"DB_PASSWORD", "DB_ADDRESS"}}}
}

func TestDatabaseProfilesCRUDAndWriteOnlyValues(t *testing.T) {
	ts, s, v := envFixture(t)
	values := map[string]map[string]string{"erp-hml": {"DB_PASSWORD": "profile-private-password", "DB_ADDRESS": "private-host:/data/base.fdb"}}
	body := productWith(t, map[string]any{"database_profiles": profileFixture(), "database_profile_values": values, "test_env": []string{"DEFAULT_PASSWORD"}, "test_env_values": map[string]string{"DEFAULT_PASSWORD": "default-private-secret"}})
	if code, _ := req(t, ts, "POST", "/products", "requester", body, nil); code != 403 {
		t.Fatal("requester changed catalog", code)
	}
	code, out := req(t, ts, "POST", "/products", "admin", body, nil)
	var public core.Product
	if code != 200 || json.Unmarshal([]byte(out), &public) != nil || len(public.DatabaseProfiles) != 1 || public.DatabaseProfiles[0].Revision == "" || public.DatabaseProfiles[0].EnvID != "" {
		t.Fatal("invalid public catalog", code, out)
	}
	var stored core.Product
	if err := s.Get("product", public.ID, &stored); err != nil {
		t.Fatal(err)
	}
	profile := stored.DatabaseProfiles[0]
	defaultID, environmentRevision := stored.TestEnvID, stored.TestEnvironmentRevision
	if profile.EnvID == "" || vaultEnv(t, v, profile.EnvID)["DB_PASSWORD"] != "profile-private-password" {
		t.Fatal("missing encrypted profile environment")
	}
	for _, role := range []string{"admin", "requester", "viewer"} {
		_, list := req(t, ts, "GET", "/products", role, "", nil)
		for _, forbidden := range []string{profile.EnvID, "profile-private-password", "private-host:/data/base.fdb"} {
			if strings.Contains(list, forbidden) || strings.Contains(out, forbidden) {
				t.Fatal("secret or vault reference exposed", role)
			}
		}
	}
	var document string
	_ = s.DB.QueryRow("SELECT body FROM documents WHERE kind='product' AND id=?", public.ID).Scan(&document)
	if strings.Contains(document, "profile-private-password") || strings.Contains(document, "private-host") {
		t.Fatal("plaintext secret in product")
	}
	path := "/products/" + public.ID
	// Older clients omit the catalog; a current form lists names and blank values.
	for _, fields := range []map[string]any{{"credential": ""}, {"credential": "", "database_profiles": public.DatabaseProfiles}, {"credential": "", "database_profile_values": map[string]map[string]string{"erp-hml": {"DB_PASSWORD": ""}}}} {
		if code, out = req(t, ts, "PUT", path, "admin", productWith(t, fields), nil); code != 200 {
			t.Fatal(code, out)
		}
		_ = s.Get("product", public.ID, &stored)
		if stored.DatabaseProfiles[0].Revision != profile.Revision || stored.TestEnvironmentRevision != environmentRevision || vaultEnv(t, v, profile.EnvID)["DB_PASSWORD"] != "profile-private-password" {
			t.Fatal("unchanged save lost or rotated the environment")
		}
	}
	rotation := map[string]any{"credential": "", "database_profile_values": map[string]map[string]string{"erp-hml": {"DB_PASSWORD": "rotated-profile-secret"}}}
	if code, out = req(t, ts, "PUT", path, "admin", productWith(t, rotation), nil); code != 200 {
		t.Fatal(code, out)
	}
	_ = s.Get("product", public.ID, &stored)
	rotated := stored.DatabaseProfiles[0]
	if stored.TestEnvironmentRevision == environmentRevision || stored.TestEnvID != defaultID || vaultEnv(t, v, defaultID)["DEFAULT_PASSWORD"] != "default-private-secret" {
		t.Fatal("catalog rotation did not update public revision or changed the default environment")
	}
	environmentRevision = stored.TestEnvironmentRevision
	if rotated.Revision == profile.Revision || rotated.EnvID != profile.EnvID || vaultEnv(t, v, rotated.EnvID)["DB_ADDRESS"] != "private-host:/data/base.fdb" {
		t.Fatal("rotation lost identity or an unchanged variable")
	}
	if code, _ = req(t, ts, "PUT", path, "admin", productWith(t, map[string]any{"credential": "", "database_profiles": public.DatabaseProfiles}), nil); code != 409 {
		t.Fatal("stale profile overwrote current revision", code)
	}
	// Metadata edits and variable removal change the public revision too.
	edited := core.PublicDatabaseProfiles(stored.DatabaseProfiles)
	edited[0].Name, edited[0].Env = "ERP_N3", []string{"DB_PASSWORD"}
	if code, out = req(t, ts, "PUT", path, "admin", productWith(t, map[string]any{"credential": "", "database_profiles": edited}), nil); code != 200 {
		t.Fatal(code, out)
	}
	_ = s.Get("product", public.ID, &stored)
	if stored.DatabaseProfiles[0].Revision == rotated.Revision || len(vaultEnv(t, v, profile.EnvID)) != 1 {
		t.Fatal("metadata or variable removal did not invalidate revision")
	}
	if code, out = req(t, ts, "PUT", path, "admin", productWith(t, map[string]any{"credential": "", "database_profiles": []core.DatabaseProfile{}}), nil); code != 200 {
		t.Fatal(code, out)
	}
	stored = core.Product{}
	_ = s.Get("product", public.ID, &stored)
	if len(stored.DatabaseProfiles) != 0 || len(vaultEnv(t, v, profile.EnvID)) != 0 || stored.TestEnvironmentRevision == environmentRevision || stored.TestEnvID != defaultID || vaultEnv(t, v, defaultID)["DEFAULT_PASSWORD"] != "default-private-secret" {
		t.Fatal("removed catalog left usable profile credentials")
	}
}

func TestDatabaseProfilesAtomicRollback(t *testing.T) {
	ts, s, v := envFixture(t)
	_, out := req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"database_profiles": profileFixture(), "database_profile_values": map[string]map[string]string{"erp-hml": {"DB_PASSWORD": "atomic-old-secret", "DB_ADDRESS": "old-address"}}}), nil)
	var p core.Product
	_ = json.Unmarshal([]byte(out), &p)
	_ = s.Get("product", p.ID, &p)
	old := p.DatabaseProfiles[0]
	if _, err := s.DB.Exec(`CREATE TRIGGER reject_profile_update BEFORE UPDATE ON documents WHEN NEW.kind='product' AND json_extract(NEW.body,'$.description')='reject-profile' BEGIN SELECT RAISE(ABORT,'synthetic product failure'); END`); err != nil {
		t.Fatal(err)
	}
	for _, fields := range []map[string]any{
		{"database_profile_values": map[string]map[string]string{"erp-hml": {"DB_PASSWORD": "atomic-new-secret"}}},
		{"database_profiles": []core.DatabaseProfile{}},
	} {
		fields["credential"], fields["description"] = "", "reject-profile"
		if code, out := req(t, ts, "PUT", "/products/"+p.ID, "admin", productWith(t, fields), nil); code != 500 || strings.Contains(out, "atomic-") {
			t.Fatal(code, out)
		}
		var got core.Product
		_ = s.Get("product", p.ID, &got)
		if len(got.DatabaseProfiles) != 1 || got.DatabaseProfiles[0].Revision != old.Revision || vaultEnv(t, v, old.EnvID)["DB_PASSWORD"] != "atomic-old-secret" {
			t.Fatal("partial profile commit")
		}
	}
}

func TestDatabaseProfilesRejectForgedAndUnsafeInputs(t *testing.T) {
	ts, _, _ := envFixture(t)
	for _, fields := range []map[string]any{
		{"database_profiles": []core.DatabaseProfile{{ID: "erp", Name: "ERP", EnvID: "forged-reference"}}},
		{"database_profiles": []core.DatabaseProfile{{ID: "erp", Name: "ERP", Revision: "forged-revision"}}},
		{"database_profiles": []core.DatabaseProfile{{ID: "erp", Name: `C:\data\ERP.FDB`}}},
		{"database_profiles": []core.DatabaseProfile{{ID: "erp", Name: "ERP", Aliases: []string{"erp.fdb"}}}},
		{"database_profiles": []core.DatabaseProfile{{ID: "erp", Name: "ERP", Env: []string{"DB_PASSWORD"}}}},
		{"database_profiles": []core.DatabaseProfile{{ID: "erp", Name: "ERP", Env: []string{"PATH"}}}, "database_profile_values": map[string]map[string]string{"erp": {"PATH": "private-value"}}},
		{"database_profiles": []core.DatabaseProfile{{ID: "erp", Name: "ERP", Env: []string{"DB_PASSWORD"}}}, "database_profile_values": map[string]map[string]string{"erp": {"DB_PASSWORD": "private-value\nline"}}},
		{"database_profiles": []core.DatabaseProfile{{ID: "erp", Name: "ERP", Env: []string{}}}, "database_profile_values": map[string]map[string]string{"erp": {"DB_PASSWORD": "private-value"}}},
		{"database_profile_values": map[string]map[string]string{"unknown": {"DB_PASSWORD": "private-value"}}},
	} {
		code, out := req(t, ts, "POST", "/products", "admin", productWith(t, fields), nil)
		if code != 400 && code != 409 || strings.Contains(out, "private-value") || strings.Contains(out, "forged-") {
			t.Fatal("unsafe profile accepted or disclosed", code, out)
		}
	}
}

func TestDatabaseProfilesPublicResponsesPreservePrecisionAndSource(t *testing.T) {
	p := core.Product{DatabaseProfiles: []core.DatabaseProfile{{ID: "erp", Name: "ERP", EnvID: "private-reference", Revision: "public-revision"}}}
	b, err := publicResponseJSON(map[string]any{"nested": []any{core.Demand{Product: p}}, "number": uint64(18446744073709551615)})
	if err != nil || strings.Contains(string(b), "private-reference") || !strings.Contains(string(b), "public-revision") || !strings.Contains(string(b), "18446744073709551615") || p.DatabaseProfiles[0].EnvID != "private-reference" {
		t.Fatal(string(b), err)
	}
	for _, raw := range []string{`{"database_profiles":{}}`, `{"database_profiles":"free text"}`, `{"database_profiles":["free text",42]}`} {
		if b, err = publicResponseJSON(json.RawMessage(raw)); err != nil || string(b) != raw {
			t.Fatal("unrelated policy suggestion was changed or rejected", string(b), err)
		}
	}
}

func TestDatabaseProfilesEmptyCatalogPreservesLegacyRevision(t *testing.T) {
	ts, s, _ := envFixture(t)
	_, out := req(t, ts, "POST", "/products", "admin", productJSON(), nil)
	var p core.Product
	_ = json.Unmarshal([]byte(out), &p)
	before := p.TestEnvironmentRevision
	for _, fields := range []map[string]any{{"credential": ""}, {"credential": "", "database_profiles": []core.DatabaseProfile{}}} {
		if code, out := req(t, ts, "PUT", "/products/"+p.ID, "admin", productWith(t, fields), nil); code != 200 {
			t.Fatal(code, out)
		}
		_ = s.Get("product", p.ID, &p)
		if p.TestEnvironmentRevision != before || len(p.DatabaseProfiles) != 0 {
			t.Fatal("empty form invalidated legacy product")
		}
	}
}

// The default mark is a preference: toggling it keeps the profile and environment revisions,
// so a demand already bound to the profile keeps its binding. Two defaults are refused.
func TestDatabaseProfilesDefaultMarkKeepsRevisions(t *testing.T) {
	ts, s, _ := envFixture(t)
	profiles := append(profileFixture(), core.DatabaseProfile{ID: "cenario", Name: "CENARIO50", Env: []string{"DB_PASSWORD"}})
	values := map[string]map[string]string{"erp-hml": {"DB_PASSWORD": "profile-private-password", "DB_ADDRESS": "private-address"}, "cenario": {"DB_PASSWORD": "second-private-password"}}
	code, out := req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"database_profiles": profiles, "database_profile_values": values}), nil)
	var public core.Product
	if code != 200 || json.Unmarshal([]byte(out), &public) != nil || len(public.DatabaseProfiles) != 2 {
		t.Fatal(code, out)
	}
	var before core.Product
	_ = s.Get("product", public.ID, &before)
	path := "/products/" + public.ID
	for _, chosen := range []string{"cenario", "erp-hml", ""} {
		edited := core.PublicDatabaseProfiles(before.DatabaseProfiles)
		for i := range edited {
			edited[i].Default = edited[i].ID == chosen
		}
		if code, out = req(t, ts, "PUT", path, "admin", productWith(t, map[string]any{"credential": "", "database_profiles": edited}), nil); code != 200 {
			t.Fatal(code, out)
		}
		var after core.Product
		_ = s.Get("product", public.ID, &after)
		if after.TestEnvironmentRevision != before.TestEnvironmentRevision {
			t.Fatal("default mark rotated the environment revision")
		}
		for i, p := range after.DatabaseProfiles {
			if p.Revision != before.DatabaseProfiles[i].Revision || p.Default != (p.ID == chosen) {
				t.Fatal("default mark rotated a profile or was not saved", p)
			}
		}
		if code, out = req(t, ts, "GET", "/products", "admin", "", nil); code != 200 || chosen != "" && !strings.Contains(out, `"default":true`) {
			t.Fatal("default mark missing from the public catalog", out)
		}
	}
	both := core.PublicDatabaseProfiles(before.DatabaseProfiles)
	both[0].Default, both[1].Default = true, true
	if code, out = req(t, ts, "PUT", path, "admin", productWith(t, map[string]any{"credential": "", "database_profiles": both}), nil); code != 400 || !strings.Contains(out, "no máximo uma base padrão") {
		t.Fatal("two defaults accepted", code, out)
	}
}

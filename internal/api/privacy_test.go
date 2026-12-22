package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The privacy section of the product (decision 109): saved by who edits products, kept by a save
// that omits it, gone when both options are off, recorded in the save, and no change of the
// environment (no revision turns).
func TestProductPrivacySectionIsKeptAndTurnsNoRevision(t *testing.T) {
	ts, s, _ := envFixture(t)
	values := map[string]map[string]string{"erp-hml": {"DB_PASSWORD": "profile-private-password", "DB_ADDRESS": "private-host:/data/base.fdb"}}
	body := productWith(t, map[string]any{"database_profiles": profileFixture(), "database_profile_values": values, "test_env": []string{"DEFAULT_PASSWORD"}, "test_env_values": map[string]string{"DEFAULT_PASSWORD": "default-private-secret"}})
	code, out := req(t, ts, "POST", "/products", "admin", body, nil)
	var created core.Product
	if code != 200 || json.Unmarshal([]byte(out), &created) != nil || created.Privacy != nil {
		t.Fatal("a new product starts with an option on", code, out)
	}
	path := "/products/" + created.ID
	stored := func() core.Product {
		var p core.Product
		if err := s.Get("product", created.ID, &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	before := stored()
	on := map[string]any{"credential": "", "privacy": map[string]bool{"outside_databases": true, "web_search": true}}
	if code, _ = req(t, ts, "PUT", path, "requester", productWith(t, on), nil); code != 403 {
		t.Fatal("requester changed the privacy section", code)
	}
	if code, out = req(t, ts, "PUT", path, "admin", productWith(t, on), nil); code != 200 {
		t.Fatal(code, out)
	}
	p := stored()
	if !p.OutsideDatabases() || !p.WebSearch() {
		t.Fatal("options not saved", p.Privacy)
	}
	if p.TestEnvironmentRevision != before.TestEnvironmentRevision || p.DatabaseProfiles[0].Revision != before.DatabaseProfiles[0].Revision || p.TestEnvID != before.TestEnvID {
		t.Fatal("the privacy section turned a revision of the environment")
	}
	// A client that does not know the section keeps it.
	if code, out = req(t, ts, "PUT", path, "admin", productWith(t, map[string]any{"credential": ""}), nil); code != 200 {
		t.Fatal(code, out)
	}
	if p = stored(); !p.OutsideDatabases() || !p.WebSearch() {
		t.Fatal("a save without the section lost it", p.Privacy)
	}
	half := map[string]any{"credential": "", "privacy": map[string]bool{"outside_databases": false, "web_search": true}}
	if code, out = req(t, ts, "PUT", path, "admin", productWith(t, half), nil); code != 200 {
		t.Fatal(code, out)
	}
	if p = stored(); p.OutsideDatabases() || !p.WebSearch() {
		t.Fatal("one option off", p.Privacy)
	}
	off := map[string]any{"credential": "", "privacy": map[string]bool{"outside_databases": false, "web_search": false}}
	if code, out = req(t, ts, "PUT", path, "admin", productWith(t, off), nil); code != 200 {
		t.Fatal(code, out)
	}
	if p = stored(); p.Privacy != nil || p.TestEnvironmentRevision != before.TestEnvironmentRevision || p.DatabaseProfiles[0].Revision != before.DatabaseProfiles[0].Revision {
		t.Fatal("both off kept a section or turned a revision", p.Privacy)
	}
	events, err := s.Events("", 0)
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, ev := range events {
		if ev.Kind == "product_saved" && strings.Contains(ev.Message, "privacidade") {
			said = append(said, ev.Message[strings.Index(ev.Message, "privacidade"):])
		}
	}
	want := []string{"privacidade: consulta a bases fora das cadastradas ligada, busca na internet ligada", "privacidade: consulta a bases fora das cadastradas desligada", "privacidade: busca na internet desligada"}
	if strings.Join(said, "|") != strings.Join(want, "|") {
		t.Fatalf("saves recorded: %q", said)
	}
}

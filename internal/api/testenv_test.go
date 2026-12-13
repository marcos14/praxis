package api

import (
	"encoding/json"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func productWith(t *testing.T, fields map[string]any) string {
	t.Helper()
	var p map[string]any
	json.Unmarshal([]byte(productJSON()), &p)
	for k, v := range fields {
		p[k] = v
	}
	return core.JSON(p)
}

func TestTestEnvironmentAtomicRevisionAndIgnoresClientRevision(t *testing.T) {
	ts, s, v := envFixture(t)
	body := productWith(t, map[string]any{"test_env": []string{"TEST_PASSWORD"}, "test_env_values": map[string]string{"TEST_PASSWORD": "first-private-value"}, "test_environment_revision": "client-revision"})
	code, out := req(t, ts, "POST", "/products", "admin", body, nil)
	var p core.Product
	if code != 200 || json.Unmarshal([]byte(out), &p) != nil || p.TestEnvironmentRevision == "" || p.TestEnvironmentRevision == "client-revision" {
		t.Fatal("revision not controller owned", code, out)
	}
	first := p.TestEnvironmentRevision
	path := "/products/" + p.ID
	keep := productWith(t, map[string]any{"credential": "", "test_environment_revision": "forged-revision"})
	if code, out = req(t, ts, "PUT", path, "admin", keep, nil); code != 200 {
		t.Fatal(code, out)
	}
	s.Get("product", p.ID, &p)
	if p.TestEnvironmentRevision != first {
		t.Fatal("no-change rotated revision")
	}
	// A failed product write also rolls back the encrypted values and revision.
	if _, err := s.DB.Exec(`CREATE TRIGGER reject_final_product_update BEFORE UPDATE ON documents WHEN NEW.kind='product' AND json_extract(NEW.body,'$.description')='reject-final' BEGIN SELECT RAISE(ABORT,'synthetic final product write failure'); END`); err != nil {
		t.Fatal(err)
	}
	edit := productWith(t, map[string]any{"credential": "", "description": "reject-final", "test_env_values": map[string]string{"TEST_PASSWORD": "second-private-value"}})
	if code, out = req(t, ts, "PUT", path, "admin", edit, nil); code != 500 {
		t.Fatal(code, out)
	}
	s.Get("product", p.ID, &p)
	if p.TestEnvironmentRevision != first || vaultEnv(t, v, p.TestEnvID)["TEST_PASSWORD"] != "first-private-value" {
		t.Fatal("partial save changed the environment or revision")
	}
	if strings.Contains(out, "private-value") {
		t.Fatal("secret in error", out)
	}
}

func TestTestEnvironmentIsWriteOnlyAndAdminOnly(t *testing.T) {
	ts, s, v := envFixture(t)
	values := map[string]string{"ERP_SENHA": "valor-secreto-1", "ERP_USUARIO": "usuario-teste"}
	body := productWith(t, map[string]any{"test_env": []string{"ERP_USUARIO", "ERP_SENHA"}, "test_env_values": values})
	if code, _ := req(t, ts, "POST", "/products", "requester", body, nil); code != 403 {
		t.Fatal("requester registered secrets", code)
	}
	code, out := req(t, ts, "POST", "/products", "admin", body, nil)
	if code != 200 || strings.Contains(out, "valor-secreto-1") || strings.Contains(out, "usuario-teste") {
		t.Fatal(code, out)
	}
	var p core.Product
	json.Unmarshal([]byte(out), &p)
	if strings.Join(p.TestEnv, ",") != "ERP_SENHA,ERP_USUARIO" || p.TestEnvID == "" {
		t.Fatalf("%+v", p)
	}
	var stored string
	s.DB.QueryRow("SELECT body FROM documents WHERE kind='product'").Scan(&stored)
	if strings.Contains(stored, "valor-secreto-1") {
		t.Fatal("plaintext value in the product")
	}
	var cipher []byte
	s.DB.QueryRow("SELECT cipher FROM secrets WHERE id=?", p.TestEnvID).Scan(&cipher)
	if len(cipher) == 0 || strings.Contains(string(cipher), "valor-secreto-1") {
		t.Fatal("value not sealed in the vault")
	}
	for _, role := range []string{"admin", "requester", "viewer"} {
		_, list := req(t, ts, "GET", "/products", role, "", nil)
		if strings.Contains(list, "valor-secreto") || (role != "admin" && strings.Contains(list, "ERP_SENHA")) || (role == "admin" && !strings.Contains(list, "ERP_SENHA")) {
			t.Fatal(role, list)
		}
	}

	// Replace one value, keep the other (listed without value), add and remove.
	edit := productWith(t, map[string]any{"credential": "", "test_env": []string{"ERP_SENHA", "ERP_NOVA"}, "test_env_values": map[string]string{"ERP_SENHA": "valor-secreto-2", "ERP_NOVA": "outro-valor"}})
	if code, out = req(t, ts, "PUT", "/products/"+p.ID, "admin", edit, nil); code != 200 {
		t.Fatal(code, out)
	}
	if got := vaultEnv(t, v, p.TestEnvID); core.JSON(got) != core.JSON(map[string]string{"ERP_NOVA": "outro-valor", "ERP_SENHA": "valor-secreto-2"}) {
		t.Fatal(got)
	}
	keep := productWith(t, map[string]any{"credential": "", "test_env": []string{"ERP_SENHA", "ERP_NOVA"}})
	if code, _ = req(t, ts, "PUT", "/products/"+p.ID, "admin", keep, nil); code != 200 || vaultEnv(t, v, p.TestEnvID)["ERP_SENHA"] != "valor-secreto-2" {
		t.Fatal("listed variable without value lost its value", code)
	}
	// An older client (no test_env) keeps the variables.
	if code, _ = req(t, ts, "PUT", "/products/"+p.ID, "admin", productWith(t, map[string]any{"credential": ""}), nil); code != 200 || len(vaultEnv(t, v, p.TestEnvID)) != 2 {
		t.Fatal("product edit without test_env removed variables", code)
	}
	// Removing all of them.
	code, out = req(t, ts, "PUT", "/products/"+p.ID, "admin", productWith(t, map[string]any{"credential": "", "test_env": []string{}}), nil)
	json.Unmarshal([]byte(out), &p)
	if code != 200 || len(p.TestEnv) != 0 || len(vaultEnv(t, v, p.TestEnvID)) != 0 {
		t.Fatal(code, out)
	}
	for _, bad := range []map[string]any{
		{"test_env": []string{"NOVA"}}, // new variable without value
		{"test_env": []string{"PATH"}, "test_env_values": map[string]string{"PATH": "x"}},         // reserved
		{"test_env": []string{"PRAXIS_X"}, "test_env_values": map[string]string{"PRAXIS_X": "x"}}, // platform prefix
		{"test_env": []string{"minuscula"}, "test_env_values": map[string]string{"minuscula": "x"}},
		{"test_env": []string{"A"}, "test_env_values": map[string]string{"A": "linha\nquebrada"}},
		{"test_env": []string{"A"}, "test_env_values": map[string]string{"A": "x", "B": "y"}}, // value for an unlisted name
		{"test_env": []string{"A", "A"}, "test_env_values": map[string]string{"A": "x"}},
	} {
		bad["credential"] = ""
		if code, out := req(t, ts, "PUT", "/products/"+p.ID, "admin", productWith(t, bad), nil); code != 400 || strings.Contains(out, "quebrada") {
			t.Fatal("accepted", bad, code, out)
		}
	}
}

func vaultEnv(t *testing.T, v *security.Vault, id string) map[string]string {
	t.Helper()
	raw, err := v.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	json.Unmarshal([]byte(raw), &out)
	return out
}

// envFixture is apiFixture with the vault, to read what was sealed.
func envFixture(t *testing.T) (*httptest.Server, *store.Store, *security.Vault) {
	t.Helper()
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := security.NewVault(s, dir, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"admin", "requester", "viewer"} {
		if _, err = s.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", role, role, security.Hash(role+"-test-token"), role, core.Now()); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer((&Server{Store: s, Vault: v, Engine: engine.New(s, v, nil, nil, nil, dir), Web: http.NotFoundHandler()}).Handler())
	t.Cleanup(func() { ts.Close(); s.Close() })
	return ts, s, v
}

// A product registered before the test environment existed keeps working: listing, editing
// from the panel (empty list) and from older clients (no field) do not create a secret.
func TestProductRegisteredBeforeTestEnvironment(t *testing.T) {
	ts, s, _ := envFixture(t)
	_, out := req(t, ts, "POST", "/products", "admin", productJSON(), nil)
	var p core.Product
	json.Unmarshal([]byte(out), &p)
	p.TestEnv, p.TestEnvID = nil, ""
	s.Put("product", p.ID, p)
	if code, list := req(t, ts, "GET", "/products", "admin", "", nil); code != 200 || !strings.Contains(list, `"test_env":null`) {
		t.Fatal(code, list)
	}
	for _, body := range []string{productWith(t, map[string]any{"credential": ""}), productWith(t, map[string]any{"credential": "", "test_env": []string{}, "test_env_values": map[string]string{}})} {
		code, out := req(t, ts, "PUT", "/products/"+p.ID, "admin", body, nil)
		var saved core.Product
		json.Unmarshal([]byte(out), &saved)
		if code != 200 || saved.TestEnvID != "" || len(saved.TestEnv) != 0 || saved.CredentialID != p.CredentialID {
			t.Fatal(code, out)
		}
	}
	var n int
	s.DB.QueryRow("SELECT count(*) FROM secrets").Scan(&n)
	if n != 1 { // only the Git credential
		t.Fatal("secret created for a product without variables", n)
	}
}

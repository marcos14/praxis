package api

import (
	"bytes"
	"encoding/json"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func apiFixture(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	return apiFixtureWith(t, nil)
}

// apiFixtureWith is apiFixture with a change to the engine before the server starts.
func apiFixtureWith(t *testing.T, change func(*engine.Engine)) (*httptest.Server, *store.Store) {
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
		_, err = s.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", role, role, security.Hash(role+"-test-token"), role, core.Now())
		if err != nil {
			t.Fatal(err)
		}
	}
	a := &Server{Store: s, Vault: v, Engine: engine.New(s, v, nil, nil, nil, dir), Web: http.NotFoundHandler()}
	if change != nil {
		change(a.Engine)
	}
	ts := httptest.NewServer(a.Handler())
	t.Cleanup(func() { ts.Close(); s.Close() })
	return ts, s
}
func req(t *testing.T, ts *httptest.Server, method, path, role, body string, headers map[string]string) (int, string) {
	t.Helper()
	r, err := http.NewRequest(method, ts.URL+"/api/v1"+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if role != "" {
		r.Header.Set("Authorization", "Bearer "+role+"-test-token")
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}
func productJSON() string {
	return core.JSON(map[string]any{"name": "Produto", "repo_url": "https://example.com/org/repo.git", "base_branch": "main", "target_branch": "release", "provider": "github", "repository": "org/repo", "checks": []core.Check{{Name: "unit", Kind: "unit", Command: "npm test"}}, "enabled": true, "credential": "repository-secret-not-returned"})
}
func TestAuthorizationCSRFAndSecretRedaction(t *testing.T) {
	ts, s := apiFixture(t)
	if code, _ := req(t, ts, "GET", "/products", "", "", nil); code != 401 {
		t.Fatal(code)
	}
	if code, _ := req(t, ts, "POST", "/products", "requester", productJSON(), nil); code != 403 {
		t.Fatal(code)
	}
	if code, _ := req(t, ts, "POST", "/products", "admin", productJSON(), map[string]string{"Origin": "https://evil.test"}); code != 403 {
		t.Fatal(code)
	}
	code, body := req(t, ts, "POST", "/products", "admin", productJSON(), nil)
	if code != 200 {
		t.Fatal(code, body)
	}
	if strings.Contains(body, "repository-secret-not-returned") {
		t.Fatal("secret leaked")
	}
	var p core.Product
	json.Unmarshal([]byte(body), &p)
	var stored string
	s.DB.QueryRow("SELECT body FROM documents WHERE kind='product'").Scan(&stored)
	if strings.Contains(stored, "repository-secret-not-returned") {
		t.Fatal("plaintext credential in product")
	}
	if code, body = req(t, ts, "GET", "/products", "requester", "", nil); code != 200 || strings.Contains(body, "repo_url") {
		t.Fatal("business view exposes technical configuration", body)
	}
	if code, _ = req(t, ts, "POST", "/demands", "viewer", `{}`, nil); code != 403 {
		t.Fatal(code)
	}
}
func TestDemandIdempotencyAndFrozenProduct(t *testing.T) {
	ts, s := apiFixture(t)
	_, body := req(t, ts, "POST", "/products", "admin", productJSON(), nil)
	var p core.Product
	json.Unmarshal([]byte(body), &p)
	payload := core.JSON(map[string]string{"product_id": p.ID, "kind": "improvement", "ref": core.ID(), "title": "Feature", "description": "Business need"})
	headers := map[string]string{"Idempotency-Key": "my-demand"}
	code, body := req(t, ts, "POST", "/demands", "requester", payload, headers)
	if code != 201 {
		t.Fatal(code, body)
	}
	var first core.Demand
	json.Unmarshal([]byte(body), &first)
	code, body = req(t, ts, "POST", "/demands", "requester", payload, headers)
	var second core.Demand
	json.Unmarshal([]byte(body), &second)
	if code != 200 || first.ID != second.ID {
		t.Fatal("duplicate demand")
	}
	code, _ = req(t, ts, "POST", "/demands", "requester", strings.Replace(payload, "Feature", "Different", 1), headers)
	if code != 409 {
		t.Fatal("key conflict not detected", code)
	}
	p.TargetBranch = "changed"
	s.Put("product", p.ID, p)
	var persisted core.Demand
	s.Get("demand", first.ID, &persisted)
	if persisted.Product.TargetBranch != "release" {
		t.Fatal("request configuration changed after creation")
	}
}
func TestInvalidAgentAndRequiredGates(t *testing.T) {
	ts, _ := apiFixture(t)
	payload := `{"name":"Codex","harness":"codex","roles":["testing"],"auth_mode":"codex_auth_json","credential":"device-code","enabled":true}`
	if code, _ := req(t, ts, "POST", "/agents", "admin", payload, nil); code != 400 {
		t.Fatal("device code accepted", code)
	}
	var p map[string]any
	json.Unmarshal([]byte(productJSON()), &p)
	p["checks"] = []any{}
	body, _ := json.Marshal(p)
	if code, _ := req(t, ts, "POST", "/products", "admin", string(body), nil); code != 400 {
		t.Fatal("missing checks accepted")
	}
}
func TestSessionCookieAndRevocation(t *testing.T) {
	ts, s := apiFixture(t)
	r, _ := http.NewRequest("POST", ts.URL+"/api/v1/session", bytes.NewBufferString(`{"token":"requester-test-token"}`))
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	cookies := resp.Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("unsafe session")
	}
	r, _ = http.NewRequest("GET", ts.URL+"/api/v1/me", nil)
	r.AddCookie(cookies[0])
	resp, err = http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	s.DB.Exec("DELETE FROM tokens WHERE id='requester'")
	resp, err = http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatal("revoked session accepted")
	}
}

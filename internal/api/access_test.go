package api

import (
	"encoding/json"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
	"golang.org/x/crypto/bcrypt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	security.PasswordCost = bcrypt.MinCost
	os.Exit(m.Run())
}

const firstPassword = "senha-provisoria-1"

// call sends a request authenticated by a bearer key ("" for none) or a session cookie.
func call(t *testing.T, ts *httptest.Server, method, path, key string, cookie *http.Cookie, body string) (int, string) {
	t.Helper()
	r, err := http.NewRequest(method, ts.URL+"/api/v1"+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}
func login(t *testing.T, ts *httptest.Server, body string) (int, string, *http.Cookie) {
	t.Helper()
	resp, err := http.Post(ts.URL+"/api/v1/session", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var cookie *http.Cookie
	if cs := resp.Cookies(); len(cs) == 1 {
		cookie = cs[0]
	}
	return resp.StatusCode, string(b), cookie
}
func credentials(email, password string) string {
	return core.JSON(map[string]string{"email": email, "password": password})
}

// addRole inserts a role with exactly these permissions; addKey an access key with a role.
func addRole(t *testing.T, s *store.Store, id string, perms ...string) string {
	t.Helper()
	if _, err := s.DB.Exec("INSERT INTO roles(id,name,description,permissions,created) VALUES(?,?,'',?,?)", id, "Papel "+id, core.JSON(append([]string{}, perms...)), core.Now()); err != nil {
		t.Fatal(err)
	}
	return id
}
func addKey(t *testing.T, s *store.Store, id, role string) string {
	t.Helper()
	token := id + "-custom-key"
	if _, err := s.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", id, "Chave "+id, security.Hash(token), role, core.Now()); err != nil {
		t.Fatal(err)
	}
	return token
}

// newUser creates a user through the API with the admin key and returns it.
func newUser(t *testing.T, ts *httptest.Server, email, role string) store.User {
	t.Helper()
	code, body := call(t, ts, "POST", "/users", "admin-test-token", nil, core.JSON(map[string]string{"name": "Usuário " + email, "email": email, "role": role, "password": firstPassword}))
	if code != 201 {
		t.Fatal(code, body)
	}
	var u store.User
	json.Unmarshal([]byte(body), &u)
	return u
}

// activate logs a new user in and replaces the temporary password; the session stays valid.
func activate(t *testing.T, ts *httptest.Server, email string) *http.Cookie {
	t.Helper()
	code, body, cookie := login(t, ts, credentials(email, firstPassword))
	if code != 200 || cookie == nil {
		t.Fatal(code, body)
	}
	if code, body = call(t, ts, "PUT", "/me/password", "", cookie, `{"current":"`+firstPassword+`","new":"senha-definitiva-1"}`); code != 200 {
		t.Fatal(code, body)
	}
	return cookie
}

func TestPasswordLogin(t *testing.T) {
	ts, s := apiFixture(t)
	u := newUser(t, ts, "ana@empresa.com", "requester")
	if !u.MustChange || !u.Enabled || u.Role != "requester" || u.RoleName != "Solicitante" || u.LastLogin != "" {
		t.Fatal(u)
	}
	code, body, cookie := login(t, ts, credentials("  ANA@Empresa.com ", firstPassword))
	var a store.Actor
	json.Unmarshal([]byte(body), &a)
	if code != 200 || cookie == nil || a.Kind != "user" || a.ID != u.ID || a.Email != "ana@empresa.com" || a.Role != "requester" || a.RoleName != "Solicitante" || !a.MustChange || !slices.Equal(a.Permissions, []string{core.PermDemandsCreate, core.PermDemandsOperate, core.PermDemandsDecide, core.PermScreen, core.PermChat}) {
		t.Fatal(code, body)
	}
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("unsafe session")
	}
	if code, body = call(t, ts, "GET", "/me", "", cookie, ""); code != 200 || !strings.Contains(body, `"kind":"user"`) || !strings.Contains(body, `"must_change":true`) {
		t.Fatal(code, body)
	}
	// The bearer header takes only access keys, never a user session.
	if code, _ = call(t, ts, "GET", "/me", cookie.Value, nil, ""); code != 401 {
		t.Fatal("user session accepted as a bearer key", code)
	}
	var last string
	if s.DB.QueryRow("SELECT last_login FROM users WHERE id=?", u.ID).Scan(&last); last == "" {
		t.Fatal("last_login not recorded")
	}
	// One answer for a wrong password, an unknown e-mail and a disabled user.
	for _, c := range []string{credentials("ana@empresa.com", "senha-errada-123"), credentials("ninguem@empresa.com", firstPassword)} {
		if code, body, cookie := login(t, ts, c); code != 401 || cookie != nil || !strings.Contains(body, "e-mail ou senha inválidos") {
			t.Fatal(code, body)
		}
	}
	if code, body = call(t, ts, "PUT", "/users/"+u.ID, "admin-test-token", nil, `{"name":"Ana","email":"ana@empresa.com","role":"requester","enabled":false}`); code != 200 {
		t.Fatal(code, body)
	}
	if code, body, _ = login(t, ts, credentials("ana@empresa.com", firstPassword)); code != 401 || !strings.Contains(body, "e-mail ou senha inválidos") {
		t.Fatal("disabled user logged in", code, body)
	}
	// Disabling ends the open session too.
	if code, _ = call(t, ts, "GET", "/me", "", cookie, ""); code != 401 {
		t.Fatal("session of a disabled user", code)
	}
	if code, _, _ = login(t, ts, `{"token":"admin-test-token","email":"ana@empresa.com"}`); code != 400 {
		t.Fatal("key and password together", code)
	}
	// The key login answers the same identity shape.
	code, body, _ = login(t, ts, `{"token":"viewer-test-token"}`)
	if code != 200 || !strings.Contains(body, `"kind":"key"`) || !strings.Contains(body, `"permissions":[]`) || !strings.Contains(body, `"role_name":"Leitor"`) || !strings.Contains(body, `"email":""`) {
		t.Fatal(code, body)
	}
	// The password hash never leaves the server.
	_, body = call(t, ts, "GET", "/users", "admin-test-token", nil, "")
	if strings.Contains(body, "password") || strings.Contains(body, "$2a$") || !strings.Contains(body, "ana@empresa.com") {
		t.Fatal(body)
	}
}

func TestLoginLimitCoversPasswords(t *testing.T) {
	ts, _ := apiFixture(t)
	newUser(t, ts, "ana@empresa.com", "viewer")
	for range 10 {
		if code, _, _ := login(t, ts, credentials("ana@empresa.com", "senha-errada-123")); code != 401 {
			t.Fatal(code)
		}
	}
	if code, _, _ := login(t, ts, credentials("ana@empresa.com", firstPassword)); code != 429 {
		t.Fatal("limit not applied to passwords", code)
	}
	if code, _, _ := login(t, ts, `{"token":"admin-test-token"}`); code != 429 {
		t.Fatal("limit not shared with keys", code)
	}
}

func TestPasswordChangeAndMustChange(t *testing.T) {
	ts, _ := apiFixture(t)
	u := newUser(t, ts, "ana@empresa.com", "requester")
	_, _, other := login(t, ts, credentials("ana@empresa.com", firstPassword))
	_, _, cookie := login(t, ts, credentials("ana@empresa.com", firstPassword))
	// Everything but me, the password change and logout waits for the new password.
	for _, path := range []string{"/demands", "/board", "/system"} {
		if code, body := call(t, ts, "GET", path, "", cookie, ""); code != 403 || !strings.Contains(body, "troque a senha para continuar") {
			t.Fatal(path, code, body)
		}
	}
	if code, _ := call(t, ts, "POST", "/demands", "", cookie, "{}"); code != 403 {
		t.Fatal(code)
	}
	if code, _ := call(t, ts, "GET", "/me", "", cookie, ""); code != 200 {
		t.Fatal(code)
	}
	for _, c := range []struct{ body, want string }{
		{`{"current":"senha-errada-123","new":"senha-definitiva-1"}`, "senha atual incorreta"},
		{`{"current":"` + firstPassword + `","new":"curta"}`, "ao menos 10 caracteres"},
		{`{"current":"` + firstPassword + `","new":"` + strings.Repeat("a", 73) + `"}`, "72 bytes"},
		{`{"current":"` + firstPassword + `","new":"` + firstPassword + `"}`, "diferente da atual"},
	} {
		if code, body := call(t, ts, "PUT", "/me/password", "", cookie, c.body); code != 400 || !strings.Contains(body, c.want) {
			t.Fatal(code, body)
		}
	}
	code, body := call(t, ts, "PUT", "/me/password", "", cookie, `{"current":"`+firstPassword+`","new":"senha-definitiva-1"}`)
	if code != 200 || !strings.Contains(body, `"must_change":false`) {
		t.Fatal(code, body)
	}
	if code, _ = call(t, ts, "GET", "/demands", "", cookie, ""); code != 200 {
		t.Fatal("current session not released", code)
	}
	if code, _ = call(t, ts, "GET", "/me", "", other, ""); code != 401 {
		t.Fatal("other session survived the password change", code)
	}
	if code, _, _ = login(t, ts, credentials("ana@empresa.com", firstPassword)); code != 401 {
		t.Fatal("old password accepted")
	}
	if code, body, _ = login(t, ts, credentials("ana@empresa.com", "senha-definitiva-1")); code != 200 || !strings.Contains(body, `"must_change":false`) {
		t.Fatal(code, body)
	}
	// A key has no password.
	if code, _ = call(t, ts, "PUT", "/me/password", "admin-test-token", nil, `{"current":"x","new":"senha-definitiva-2"}`); code != 400 {
		t.Fatal(code)
	}
	// A password set by an administrator is temporary again and ends the sessions.
	if code, body = call(t, ts, "PUT", "/users/"+u.ID, "admin-test-token", nil, `{"name":"Ana","email":"ana@empresa.com","role":"requester","enabled":true,"password":"outra-provisoria-1"}`); code != 200 || !strings.Contains(body, `"must_change":true`) {
		t.Fatal(code, body)
	}
	if code, _ = call(t, ts, "GET", "/me", "", cookie, ""); code != 401 {
		t.Fatal("session survived the reset", code)
	}
	_, body, cookie = login(t, ts, credentials("ana@empresa.com", "outra-provisoria-1"))
	if !strings.Contains(body, `"must_change":true`) {
		t.Fatal(body)
	}
	if code, _ = call(t, ts, "DELETE", "/session", "", cookie, ""); code != 200 {
		t.Fatal("logout blocked by must_change", code)
	}
	if code, _ = call(t, ts, "GET", "/me", "", cookie, ""); code != 401 {
		t.Fatal("session survived the logout", code)
	}
}

// accessProbe is a request that only the permission perm allows; the handler may still refuse
// it for other reasons (400, 404), never with 401 or 403.
type accessProbe struct{ perm, method, path, body string }

var accessProbes = []accessProbe{
	{core.PermChat, "POST", "/rooms", "{}"},
	{core.PermChat, "GET", "/rooms/context?demand_id=nao-existe", ""},
	{core.PermChat, "GET", "/rooms/nao-existe", ""},
	{core.PermChat, "POST", "/rooms/nao-existe/messages", `{"text":"Mensagem","client_key":"envio123"}`},
	{core.PermChat, "GET", "/rooms/nao-existe/participants", ""},
	{core.PermChat, "PUT", "/rooms/nao-existe/participants", `{"revision":1,"participants":[]}`},
	{core.PermChat, "GET", "/rooms/nao-existe/candidates", ""},
	{core.PermChat, "POST", "/rooms/nao-existe/decisions", `{}`},
	{core.PermChat, "GET", "/rooms/nao-existe/decisions", ""},
	{core.PermChat, "POST", "/rooms/nao-existe/decisions/nao-existe/confirm", `{"revision":1}`},
	{core.PermChat, "GET", "/rooms/nao-existe/questions/nao-existe", ""},
	{core.PermChat, "GET", "/rooms/nao-existe/questions", ""},
	{core.PermChat, "GET", "/rooms/nao-existe/reviews", ""},
	{core.PermChat, "POST", "/rooms/nao-existe/reviews/nao-existe/reply", `{"client_key":"reply1234","text":"Resposta"}`},
	{core.PermChat, "GET", "/room-reviews", ""},
	{core.PermUsers, "GET", "/rooms/nao-existe/audit", ""},
	{core.PermUsers, "GET", "/users", ""},
	{core.PermUsers, "POST", "/users", "{}"},
	{core.PermUsers, "PUT", "/users/nao-existe", "{}"},
	{core.PermUsers, "DELETE", "/users/nao-existe", ""},
	{core.PermUsers, "POST", "/roles", "{}"},
	{core.PermUsers, "PUT", "/roles/nao-existe", "{}"},
	{core.PermUsers, "DELETE", "/roles/nao-existe", ""},
	{core.PermIntegrations, "GET", "/tokens", ""},
	{core.PermIntegrations, "POST", "/tokens", "{}"},
	{core.PermIntegrations, "DELETE", "/tokens/nao-existe", ""},
	// The endpoint MCP (mcp.go): turned on by who manages the access keys.
	{core.PermIntegrations, "GET", "/integrations/mcp", ""},
	{core.PermIntegrations, "PUT", "/integrations/mcp", `{"enabled":false}`},
	{core.PermProducts, "POST", "/products", "{}"},
	{core.PermProducts, "PUT", "/products/nao-existe", "{}"},
	{core.PermProducts, "POST", "/products/nao-existe/notify/test", ""},
	{core.PermAgents, "GET", "/agents", ""},
	{core.PermAgents, "POST", "/agents", "{}"},
	{core.PermAgents, "PUT", "/agents/nao-existe", "{}"},
	{core.PermAgents, "POST", "/agents/nao-existe/reactivate", ""},
	{core.PermAgents, "POST", "/agents/nao-existe/quota/check", ""},
	{core.PermDemandsCreate, "POST", "/demands", "{}"},
	{core.PermDemandsCreate, "GET", "/products/nao-existe/cards", ""},
	{core.PermDemandsCreate, "POST", "/products/nao-existe/cards/import", `{"cards":[{"id":1,"kind":"bug"}]}`},
	{core.PermDemandsOperate, "POST", "/products/nao-existe/triage/capture", ""},
	{core.PermDemandsOperate, "GET", "/products/nao-existe/triage/cards", ""},
	{core.PermDemandsOperate, "POST", "/products/nao-existe/triage/import", `{"cards":[1]}`},
	{core.PermDemandsOperate, "POST", "/intakes/nao-existe/retriage", ""},
	{core.PermDemandsOperate, "POST", "/intakes/nao-existe/write", ""},
	{core.PermDemandsOperate, "POST", "/demands/nao-existe/card-link", ""},
	{core.PermDemandsOperate, "POST", "/demands/nao-existe/card-refinement", ""},
	{core.PermDemandsOperate, "POST", "/demands/nao-existe/card-move", ""},
	{core.PermDemandsOperate, "POST", "/demands/nao-existe/pull-request/check", ""},
	{core.PermProducts, "GET", "/products/nao-existe/board-columns", ""},
	{core.PermDemandsDecide, "POST", "/intakes/nao-existe/approve", `{"kind":"improvement"}`},
	{core.PermDemandsDecide, "POST", "/intakes/nao-existe/reject", `{"text":"motivo"}`},
	{core.PermDemandsDecide, "POST", "/intakes/nao-existe/grades", `{"grades":{"impact":3},"text":"motivo"}`},
	{core.PermDemandsCreate, "PUT", "/demands/nao-existe", "{}"},
	{core.PermDemandsCreate, "PUT", "/demands/nao-existe/attachment", ""},
	{core.PermDemandsCreate, "DELETE", "/demands/nao-existe/attachment", ""},
	{core.PermDemandsCreate, "POST", "/demands/nao-existe/prerequisites/supplements", ""},
	{core.PermDemandsOperate, "POST", "/demands/nao-existe/prerequisites/recheck", `{"revision":1}`},
	{core.PermDemandsDecide, "POST", "/demands/nao-existe/prerequisites/dismiss", `{"revision":1,"item_ids":["x"],"text":"ninguém pode enviar"}`},
	{core.PermDemandsOperate, "POST", "/demands/nao-existe/cycles", `{"additional":1}`},
	{core.PermDemandsOperate, "POST", "/demands/nao-existe/limits", ""},
	{core.PermDemandsOperate, "POST", "/demands/nao-existe/sources", ""},
	{core.PermDemandsOperate, "POST", "/demands/nao-existe/sources/include", `{"product_id":"x"}`},
	{core.PermSettings, "PUT", "/settings", "{}"},
	{core.PermSettings, "POST", "/system/drain", `{"minutes":0}`},
	{core.PermSettings, "DELETE", "/system/drain", ""},
	{core.PermCoordinator, "GET", "/coordinator", ""},
	{core.PermCoordinator, "PUT", "/coordinator", "{}"},
	{core.PermCoordinator, "POST", "/coordinator/waiting", "{}"},
	// The level of trust of a product (trust.go): who manages the coordinator; the owner and the backup
	// of a product are people, never keys (TestTrustLevelOfAProduct).
	{core.PermCoordinator, "GET", "/coordinator/trust", ""},
	{core.PermCoordinator, "PUT", "/products/nao-existe/trust", `{"level":"observe"}`},
	// The proposals of a change of the registration (registry.go): only who edits products applies or
	// dismisses one; a recurring cause is dismissed by who manages the coordinator.
	{core.PermProducts, "POST", "/registry/proposals/nao-existe/apply", "{}"},
	{core.PermProducts, "POST", "/registry/proposals/nao-existe/measure", `{"seconds":600}`},
	{core.PermProducts, "POST", "/registry/proposals/nao-existe/dismiss", `{"reason":"não é o cadastro"}`},
	{core.PermCoordinator, "POST", "/registry/recurring/nao-existe/dismiss", `{"reason":"não é um problema só"}`},
	{core.PermProducts, "POST", "/registry/recurring/nao-existe/state", `{"status":"fixing","reason":"Correção iniciada"}`},
	{core.PermDemandsOperate, "POST", "/demands/nao-existe/pause", ""},
	{core.PermDemandsOperate, "POST", "/demands/nao-existe/prioritize", ""},
	{core.PermDemandsDecide, "POST", "/demands/nao-existe/proposal/approve", ""},
	{core.PermDemandsDecide, "POST", "/demands/nao-existe/contract", `{"all_recommended":true}`},
	{core.PermDemandsDecide, "POST", "/demands/nao-existe/scope/accept", `{"text":"escopo conferido"}`},
	{core.PermDemandsDecide, "POST", "/demands/nao-existe/proposal/return", `{"text":"falta"}`},
	{core.PermDemandsDecide, "POST", "/demands/nao-existe/rule/accept", ""},
	{core.PermDemandsDecide, "POST", "/demands/nao-existe/preexisting/decisions", "{}"},
	{core.PermDemandsDecide, "POST", "/demands/nao-existe/preexisting/decisions/nao-existe/revoke", `{"revision":1,"reason":"revisar"}`},
	{core.PermDemandsDecide, "POST", "/demands/nao-existe/rule/convert", `{"text":"vira melhoria"}`},
	{core.PermDemandsDecide, "POST", "/demands/nao-existe/link/create", `{"kind":"bug"}`},
	{core.PermDemandsDecide, "POST", "/demands/nao-existe/link/skip", `{"text":"segue sem ela"}`},
	{core.PermDemandsDecide, "POST", "/demands/nao-existe/guide", `{"text":"valide pelo PDF"}`},
	{core.PermDemandsDecide, "POST", "/demands/nao-existe/move", `{"to":"done","text":"feita fora"}`},
	{core.PermDemandsOperate, "POST", "/demands/nao-existe/give-up", `{"text":"sem ambiente"}`},
	{core.PermDemandsOperate, "POST", "/demands/nao-existe/bench/reset", "{}"},
	{core.PermDemandsDecide, "POST", "/demands/nao-existe/reopen", `{"text":"rode só a suíte de vendas"}`},
	{core.PermDemandsDecide, "POST", "/demands/nao-existe/next-route", `{"text":""}`},
	{core.PermScreen, "GET", "/screens/nao-existe/frame", ""},
}

// Reading is open to anyone authenticated.
var readRoutes = []string{"/me", "/demands", "/board", "/team", "/limits", "/system", "/products", "/settings", "/intakes", "/products/health-access-product/health"}

func TestEachPermissionOpensOnlyItsRoutes(t *testing.T) {
	ts, s := apiFixture(t)
	if err := s.Put("product", "health-access-product", core.Product{ID: "health-access-product", Name: "Saúde", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	for _, p := range core.Permissions {
		key := addKey(t, s, "k-"+p.ID, addRole(t, s, "r-"+p.ID, p.ID))
		for _, probe := range accessProbes {
			code, body := call(t, ts, probe.method, probe.path, key, nil, probe.body)
			if probe.perm == p.ID && (code == 401 || code == 403) {
				t.Fatal(p.ID, "refused its route", probe, code, body)
			}
			if probe.perm != p.ID && code != 403 {
				t.Fatal(p.ID, "reached a route of", probe, code, body)
			}
		}
		roles, _ := call(t, ts, "GET", "/roles", key, nil, "")
		if (p.ID == core.PermUsers || p.ID == core.PermIntegrations) != (roles == 200) {
			t.Fatal(p.ID, "roles list", roles)
		}
		for _, path := range readRoutes {
			if code, body := call(t, ts, "GET", path, key, nil, ""); code != 200 {
				t.Fatal(p.ID, path, code, body)
			}
		}
	}
	// The reader only reads.
	for _, probe := range accessProbes {
		if code, _ := req(t, ts, probe.method, probe.path, "viewer", probe.body, nil); code != 403 {
			t.Fatal("reader reached", probe, code)
		}
	}
	if code, _ := req(t, ts, "GET", "/roles", "viewer", "", nil); code != 403 {
		t.Fatal(code)
	}
	for _, path := range readRoutes {
		if code, _ := req(t, ts, "GET", path, "viewer", "", nil); code != 200 {
			t.Fatal("reader refused", path, code)
		}
	}
	// The full registration of the products goes only with products.manage.
	req(t, ts, "POST", "/products", "admin", productJSON(), nil)
	for key, full := range map[string]bool{"k-products.manage-custom-key": true, addKey(t, s, "gestor", "manager"): true, "k-agents.manage-custom-key": false} {
		if _, body := call(t, ts, "GET", "/products", key, nil, ""); strings.Contains(body, "repo_url") != full || !strings.Contains(body, "Produto") {
			t.Fatal(key, body)
		}
	}
}

func TestRolesCRUD(t *testing.T) {
	ts, s := apiFixture(t)
	code, body := req(t, ts, "GET", "/roles", "admin", "", nil)
	var list struct {
		Roles       []store.Role      `json:"roles"`
		Permissions []core.Permission `json:"permissions"`
	}
	json.Unmarshal([]byte(body), &list)
	if code != 200 || len(list.Roles) != 4 || len(list.Permissions) != len(core.Permissions) || list.Permissions[0].Label == "" {
		t.Fatal(code, body)
	}
	factory := map[string]string{"admin": "Administrador", "manager": "Gestor", "requester": "Solicitante", "viewer": "Leitor"}
	for _, r := range list.Roles {
		if factory[r.ID] != r.Name || r.Locked != (r.ID == "admin") || r.Keys != map[bool]int{true: 0, false: 1}[r.ID == "manager"] {
			t.Fatal(r)
		}
	}
	if list.Roles[0].ID != "admin" || len(list.Roles[0].Permissions) != len(core.Permissions) || len(list.Roles[3].Permissions) != 0 {
		t.Fatal(list.Roles)
	}
	if !strings.Contains(body, `"permissions":[]`) {
		t.Fatal("empty permissions must be a list", body)
	}
	if code, body = req(t, ts, "POST", "/roles", "admin", `{"name":"Auditor","permissions":["demands.audit"]}`, nil); code != 400 || !strings.Contains(body, "permissão desconhecida") {
		t.Fatal(code, body)
	}
	if code, body = req(t, ts, "POST", "/roles", "admin", `{"name":"  ","permissions":[]}`, nil); code != 400 {
		t.Fatal(code, body)
	}
	code, body = req(t, ts, "POST", "/roles", "admin", `{"name":" Operação ","description":"Conduz","permissions":["screen.view","demands.operate","screen.view"]}`, nil)
	var r store.Role
	json.Unmarshal([]byte(body), &r)
	if code != 201 || r.ID == "" || r.Name != "Operação" || r.Locked || !slices.Equal(r.Permissions, []string{core.PermDemandsOperate, core.PermScreen}) {
		t.Fatal(code, body)
	}
	if code, body = req(t, ts, "POST", "/roles", "admin", `{"name":"gestor","permissions":[]}`, nil); code != 409 || !strings.Contains(body, "já existe um papel") {
		t.Fatal(code, body)
	}
	for _, method := range []string{"PUT", "DELETE"} {
		if code, body = req(t, ts, method, "/roles/admin", "admin", `{"name":"Admin","permissions":[]}`, nil); code != 409 || !strings.Contains(body, "Administrador não pode") {
			t.Fatal(method, code, body)
		}
	}
	if code, _ = req(t, ts, "PUT", "/roles/nao-existe", "admin", `{"name":"X","permissions":[]}`, nil); code != 404 {
		t.Fatal(code)
	}
	if code, _ = req(t, ts, "PUT", "/roles/"+r.ID, "admin", `{"name":"Gestor","permissions":[]}`, nil); code != 409 {
		t.Fatal("rename onto an existing name", code)
	}
	if code, body = req(t, ts, "PUT", "/roles/"+r.ID, "admin", `{"name":"Operação","description":"Conduz e decide","permissions":["demands.decide"]}`, nil); code != 200 || !strings.Contains(body, `"permissions":["demands.decide"]`) {
		t.Fatal(code, body)
	}
	// Factory roles other than admin are ordinary: editable, deletable when unused.
	if code, body = req(t, ts, "PUT", "/roles/manager", "admin", `{"name":"Gestor","permissions":["products.manage"]}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	if code, body = req(t, ts, "DELETE", "/roles/requester", "admin", "", nil); code != 409 || !strings.Contains(body, "0 usuário(s) e 1 chave(s)") {
		t.Fatal(code, body)
	}
	newUser(t, ts, "ana@empresa.com", r.ID)
	if code, body = req(t, ts, "DELETE", "/roles/"+r.ID, "admin", "", nil); code != 409 || !strings.Contains(body, "1 usuário(s) e 0 chave(s)") {
		t.Fatal(code, body)
	}
	if code, body = req(t, ts, "DELETE", "/roles/manager", "admin", "", nil); code != 200 {
		t.Fatal(code, body)
	}
	if code, _ = req(t, ts, "DELETE", "/roles/manager", "admin", "", nil); code != 404 {
		t.Fatal(code)
	}
	var events []string
	rows, _ := s.DB.Query("SELECT kind||' '||message FROM events WHERE demand_id='' ORDER BY id")
	for rows.Next() {
		var e string
		rows.Scan(&e)
		events = append(events, e)
	}
	rows.Close()
	if !slices.Contains(events, "role_saved admin · Operação (demands.operate, screen.view)") || !slices.Contains(events, "role_deleted admin · Gestor") {
		t.Fatal(events)
	}
}

func TestUsersCRUD(t *testing.T) {
	ts, s := apiFixture(t)
	user := func(name, email, role, password string) string {
		return core.JSON(map[string]string{"name": name, "email": email, "role": role, "password": password})
	}
	for _, c := range []struct{ body, want string }{
		{user("Ana", "ana.empresa.com", "viewer", firstPassword), "e-mail válido"},
		{user("", "ana@empresa.com", "viewer", firstPassword), "informe o nome"},
		{user("Ana", "ana@empresa.com", "viewer", "curta"), "ao menos 10"},
		{user("Ana", "ana@empresa.com", "nao-existe", firstPassword), "papel não encontrado"},
	} {
		if code, body := req(t, ts, "POST", "/users", "admin", c.body, nil); code != 400 || !strings.Contains(body, c.want) {
			t.Fatal(code, body)
		}
	}
	code, body := req(t, ts, "POST", "/users", "admin", user("Ana", "Ana@Empresa.com", "viewer", firstPassword), nil)
	var u map[string]any
	json.Unmarshal([]byte(body), &u)
	if code != 201 || u["email"] != "ana@empresa.com" || u["role"] != "viewer" || u["role_name"] != "Leitor" || u["enabled"] != true || u["must_change"] != true || u["created_at"] == "" || u["last_login"] != "" || len(u) != 9 {
		t.Fatal(code, body)
	}
	id := u["id"].(string)
	if code, body = req(t, ts, "POST", "/users", "admin", user("Outra Ana", " ANA@empresa.com", "viewer", firstPassword), nil); code != 409 || !strings.Contains(body, "já existe um usuário") {
		t.Fatal(code, body)
	}
	newUser(t, ts, "bia@empresa.com", "viewer")
	if code, _ = req(t, ts, "PUT", "/users/"+id, "admin", `{"name":"Ana","email":"bia@empresa.com","role":"viewer","enabled":true}`, nil); code != 409 {
		t.Fatal("duplicate e-mail on edit", code)
	}
	// An empty password keeps the current one.
	if code, body = req(t, ts, "PUT", "/users/"+id, "admin", `{"name":"Ana Souza","email":"ana@empresa.com","role":"requester","enabled":true,"password":""}`, nil); code != 200 || !strings.Contains(body, `"role_name":"Solicitante"`) || !strings.Contains(body, "Ana Souza") {
		t.Fatal(code, body)
	}
	if code, _, _ := login(t, ts, credentials("ana@empresa.com", firstPassword)); code != 200 {
		t.Fatal("password changed by an edit without password", code)
	}
	if code, _ = req(t, ts, "PUT", "/users/nao-existe", "admin", `{"name":"X","email":"x@y","role":"viewer"}`, nil); code != 404 {
		t.Fatal(code)
	}
	_, body = req(t, ts, "GET", "/users", "admin", "", nil)
	var list []map[string]any
	json.Unmarshal([]byte(body), &list)
	if len(list) != 2 || list[0]["name"] != "Ana Souza" || list[0]["last_login"] == "" {
		t.Fatal(body)
	}
	if code, _ = req(t, ts, "DELETE", "/users/"+id, "admin", "", nil); code != 200 {
		t.Fatal(code)
	}
	if code, _ = req(t, ts, "DELETE", "/users/"+id, "admin", "", nil); code != 404 {
		t.Fatal(code)
	}
	var events string
	rows, _ := s.DB.Query("SELECT kind||' '||message FROM events WHERE demand_id='' ORDER BY id")
	for rows.Next() {
		var e string
		rows.Scan(&e)
		events += e + "\n"
	}
	rows.Close()
	if !strings.Contains(events, "user_saved admin · Ana (ana@empresa.com, Leitor, senha provisória definida)") || !strings.Contains(events, "user_deleted admin · Ana Souza (ana@empresa.com)") {
		t.Fatal(events)
	}
	if strings.Contains(events, firstPassword) || strings.Contains(events, "$2a$") {
		t.Fatal("password in an event", events)
	}
}

func TestNoEscalation(t *testing.T) {
	ts, s := apiFixture(t)
	admin := newUser(t, ts, "admin@empresa.com", "admin")
	reader := newUser(t, ts, "leitor@empresa.com", "viewer")
	key := addKey(t, s, "pessoas", addRole(t, s, "pessoas", core.PermUsers, core.PermIntegrations))
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/users", core.JSON(map[string]string{"name": "X", "email": "x@empresa.com", "role": "admin", "password": firstPassword})},
		{"POST", "/users", core.JSON(map[string]string{"name": "X", "email": "x@empresa.com", "role": "requester", "password": firstPassword})},
		{"PUT", "/users/" + reader.ID, `{"name":"Leitor","email":"leitor@empresa.com","role":"requester"}`},
		{"PUT", "/users/" + admin.ID, `{"name":"Admin","email":"admin@empresa.com","role":"viewer"}`},
		{"DELETE", "/users/" + admin.ID, ""},
		{"POST", "/tokens", `{"name":"Integração","role":"admin"}`},
		{"DELETE", "/tokens/admin", ""},
		{"DELETE", "/tokens/requester", ""},
		{"POST", "/roles", `{"name":"Produtos","permissions":["products.manage"]}`},
		{"PUT", "/roles/manager", `{"name":"Gestor","permissions":[]}`},
		{"DELETE", "/roles/manager", ""},
		{"PUT", "/roles/pessoas", `{"name":"Pessoas","permissions":["users.manage","integrations.manage","agents.manage"]}`},
	} {
		if code, body := call(t, ts, c.method, c.path, key, nil, c.body); code != 403 || !strings.Contains(body, "o seu acesso também tem") {
			t.Fatal(c, code, body)
		}
	}
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/users", core.JSON(map[string]string{"name": "X", "email": "x@empresa.com", "role": "viewer", "password": firstPassword})},
		{"PUT", "/users/" + reader.ID, `{"name":"Leitora","email":"leitor@empresa.com","role":"viewer"}`},
		{"POST", "/tokens", `{"name":"Leitura","role":"viewer"}`},
		{"DELETE", "/tokens/viewer", ""},
		{"POST", "/roles", `{"name":"Gente","permissions":["users.manage"]}`},
		{"DELETE", "/users/" + reader.ID, ""},
	} {
		if code, body := call(t, ts, c.method, c.path, key, nil, c.body); code != 200 && code != 201 {
			t.Fatal(c, code, body)
		}
	}
	var n int
	if s.DB.QueryRow("SELECT count(*) FROM tokens WHERE id IN ('admin','requester')").Scan(&n); n != 2 {
		t.Fatal("refused deletion happened")
	}
	if u, _ := s.User(admin.ID); u.Role != "admin" {
		t.Fatal(u)
	}
}

func TestNoLockout(t *testing.T) {
	ts, s := apiFixture(t)
	role := addRole(t, s, "pessoas", core.PermUsers)
	v := newUser(t, ts, "vera@empresa.com", role)
	cookie := activate(t, ts, "vera@empresa.com")
	// Vera is now the only one who can manage users.
	s.DB.Exec("DELETE FROM tokens WHERE role='admin'")
	code, body := call(t, ts, "PUT", "/roles/"+role, "", cookie, `{"name":"Pessoas","permissions":[]}`)
	if code != 409 || !strings.Contains(body, "sem nenhum usuário ativo ou chave") {
		t.Fatal(code, body)
	}
	if code, _ = call(t, ts, "GET", "/users", "", cookie, ""); code != 200 {
		t.Fatal("role changed despite the refusal", code)
	}
	// With another manager (a key with another role), the same change is allowed.
	other := addKey(t, s, "outra", addRole(t, s, "pessoas2", core.PermUsers))
	if code, body = call(t, ts, "PUT", "/roles/"+role, "", cookie, `{"name":"Pessoas","permissions":[]}`); code != 200 {
		t.Fatal(code, body)
	}
	if code, _ = call(t, ts, "GET", "/users", "", cookie, ""); code != 403 {
		t.Fatal("role change not applied at once", code)
	}
	// Vera stops managing users; the key is the last one and cannot remove its own permission.
	if code, body = call(t, ts, "PUT", "/users/"+v.ID, other, nil, `{"name":"Vera","email":"vera@empresa.com","role":"viewer"}`); code != 200 {
		t.Fatal(code, body)
	}
	if code, body = call(t, ts, "PUT", "/roles/pessoas2", other, nil, `{"name":"Pessoas 2","permissions":[]}`); code != 409 || !strings.Contains(body, "sem nenhum usuário ativo ou chave") {
		t.Fatal("the last key removed its own permission", code, body)
	}
	// Removing users or keys can only leave nobody through the actor itself, which the self
	// rules refuse first; the store test covers the guard on those deletions.
}

func TestSelfProtection(t *testing.T) {
	ts, _ := apiFixture(t)
	u := newUser(t, ts, "ana@empresa.com", "admin")
	cookie := activate(t, ts, "ana@empresa.com")
	for _, c := range []struct{ method, body string }{
		{"PUT", `{"name":"Ana","email":"ana@empresa.com","role":"admin","enabled":false}`},
		{"PUT", `{"name":"Ana","email":"ana@empresa.com","role":"viewer"}`},
		{"DELETE", ""},
	} {
		if code, body := call(t, ts, c.method, "/users/"+u.ID, "", cookie, c.body); code != 409 || !strings.Contains(body, "próprio usuário") {
			t.Fatal(c, code, body)
		}
	}
	if code, body := call(t, ts, "PUT", "/users/"+u.ID, "", cookie, `{"name":"Ana Souza","email":"ana@empresa.com","role":"admin","enabled":true}`); code != 200 {
		t.Fatal("own name", code, body)
	}
	if code, _ := req(t, ts, "DELETE", "/tokens/admin", "admin", "", nil); code != 409 {
		t.Fatal("own key revoked", code)
	}
	// The user can remove the initial key.
	if code, body := call(t, ts, "DELETE", "/tokens/admin", "", cookie, ""); code != 200 {
		t.Fatal(code, body)
	}
}

func TestKeyWithCustomRole(t *testing.T) {
	ts, _ := apiFixture(t)
	_, body := req(t, ts, "POST", "/roles", "admin", `{"name":"Abertura","permissions":["demands.create"]}`, nil)
	var r store.Role
	json.Unmarshal([]byte(body), &r)
	code, body := req(t, ts, "POST", "/tokens", "admin", `{"name":"Integração do suporte","role":"`+r.ID+`"}`, nil)
	var out struct {
		Token  string      `json:"token"`
		Access store.Token `json:"access"`
	}
	json.Unmarshal([]byte(body), &out)
	if code != 201 || out.Access.Role != r.ID || out.Access.RoleName != "Abertura" || out.Token == "" {
		t.Fatal(code, body)
	}
	if code, _ = req(t, ts, "POST", "/tokens", "admin", `{"name":"X","role":"nao-existe"}`, nil); code != 400 {
		t.Fatal(code)
	}
	if code, body = call(t, ts, "GET", "/me", out.Token, nil, ""); code != 200 || !strings.Contains(body, `"permissions":["demands.create"]`) || !strings.Contains(body, `"kind":"key"`) {
		t.Fatal(code, body)
	}
	if code, _ = call(t, ts, "POST", "/demands", out.Token, nil, "{}"); code != 400 {
		t.Fatal("demand creation refused", code)
	}
	if code, _ = call(t, ts, "POST", "/demands/x/pause", out.Token, nil, ""); code != 403 {
		t.Fatal(code)
	}
	if _, body = req(t, ts, "GET", "/tokens", "admin", "", nil); !strings.Contains(body, `"role_name":"Abertura"`) || !strings.Contains(body, `"role_name":"Administrador"`) {
		t.Fatal(body)
	}
	// A change of the role applies on the next request.
	req(t, ts, "PUT", "/roles/"+r.ID, "admin", `{"name":"Abertura","permissions":["demands.create","demands.operate"]}`, nil)
	if code, _ = call(t, ts, "POST", "/demands/x/pause", out.Token, nil, ""); code != 404 {
		t.Fatal("role change not applied", code)
	}
}

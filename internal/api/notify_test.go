package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"github.com/junsoft/orquestrador-harness/internal/engine"
	"github.com/junsoft/orquestrador-harness/internal/security"
	"github.com/junsoft/orquestrador-harness/internal/store"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const (
	chatHook  = "https://chat.googleapis.com/v1/spaces/AAAAteste/messages?key=chave-secreta-api&token=token-secreto-api"
	chatHook2 = "https://chat.googleapis.com/v1/spaces/BBBBoutro/messages?key=chave-trocada-api&token=token-trocado-api"
)

func hookLeaks(text string) bool {
	for _, s := range []string{"chave-secreta-api", "token-secreto-api", "chave-trocada-api", "token-trocado-api"} {
		if strings.Contains(text, s) {
			return true
		}
	}
	return false
}

// fakeChat stands in for Google Chat; the engine's client routes chat.googleapis.com to it, so
// the webhooks pass the production validation.
type fakeChat struct {
	mu     sync.Mutex
	texts  []string
	spaces []string
	status int
}

func notifyAPIFixture(t *testing.T) (*httptest.Server, *store.Store, *security.Vault, *engine.Engine, *fakeChat) {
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
	c := &fakeChat{status: 200}
	chat := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Text string }
		json.NewDecoder(r.Body).Decode(&body)
		c.mu.Lock()
		c.texts, c.spaces = append(c.texts, body.Text), append(c.spaces, strings.Split(r.URL.Path, "/")[3])
		status := c.status
		c.mu.Unlock()
		w.WriteHeader(status)
		if status != 200 {
			fmt.Fprintf(w, `{"error":{"message":"recusado: %s"}}`, r.URL.String())
		}
	}))
	target, _ := url.Parse(chat.URL)
	e := engine.New(s, v, nil, nil, nil, dir)
	e.NotifyClient = &http.Client{Transport: routeFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "chat.googleapis.com" {
			return nil, errors.New("destino inesperado")
		}
		r = r.Clone(r.Context())
		r.URL.Scheme, r.URL.Host = "http", target.Host
		return http.DefaultTransport.RoundTrip(r)
	})}
	ts := httptest.NewServer((&Server{Store: s, Vault: v, Engine: e, Web: http.NotFoundHandler()}).Handler())
	t.Cleanup(func() { ts.Close(); chat.Close(); s.Close() })
	return ts, s, v, e, c
}

type routeFunc func(*http.Request) (*http.Response, error)

func (f routeFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The webhook is write-only and admin-only, sealed in the vault; the API answers only that it is
// configured (notify_webhook_id). It can be kept, replaced and removed.
func TestNotifyWebhookIsWriteOnly(t *testing.T) {
	ts, s, v, _, _ := notifyAPIFixture(t)
	body := productWith(t, map[string]any{"notify_webhook": chatHook})
	if code, _ := req(t, ts, "POST", "/products", "requester", body, nil); code != 403 {
		t.Fatal("requester registered a webhook", code)
	}
	code, out := req(t, ts, "POST", "/products", "admin", body, nil)
	if code != 200 || hookLeaks(out) || strings.Contains(out, "chat.googleapis.com") {
		t.Fatal(code, out)
	}
	var p core.Product
	json.Unmarshal([]byte(out), &p)
	if p.NotifyWebhookID == "" || p.NotifyStates != nil {
		t.Fatalf("%+v", p)
	}
	if got, _ := v.Get(p.NotifyWebhookID); got != chatHook {
		t.Fatal("webhook not sealed in the vault")
	}
	var stored string
	s.DB.QueryRow("SELECT body FROM documents WHERE kind='product'").Scan(&stored)
	var cipher []byte
	s.DB.QueryRow("SELECT cipher FROM secrets WHERE id=?", p.NotifyWebhookID).Scan(&cipher)
	if hookLeaks(stored) || hookLeaks(string(cipher)) {
		t.Fatal("plaintext webhook at rest")
	}
	for _, role := range []string{"admin", "requester", "viewer"} {
		if _, list := req(t, ts, "GET", "/products", role, "", nil); hookLeaks(list) {
			t.Fatal(role, list)
		}
	}
	// Empty keeps it (and a client cannot point the ID elsewhere); a new one replaces it.
	keep := productWith(t, map[string]any{"credential": "", "notify_webhook_id": "outro", "notify_webhook": ""})
	if code, out = req(t, ts, "PUT", "/products/"+p.ID, "admin", keep, nil); code != 200 || !strings.Contains(out, `"notify_webhook_id":"`+p.NotifyWebhookID+`"`) {
		t.Fatal(code, out)
	}
	replace := productWith(t, map[string]any{"credential": "", "notify_webhook": chatHook2})
	if code, out = req(t, ts, "PUT", "/products/"+p.ID, "admin", replace, nil); code != 200 || hookLeaks(out) {
		t.Fatal(code, out)
	}
	if got, _ := v.Get(p.NotifyWebhookID); got != chatHook2 {
		t.Fatal("webhook not replaced")
	}
	both := productWith(t, map[string]any{"credential": "", "notify_webhook": chatHook, "notify_webhook_remove": true})
	if code, out = req(t, ts, "PUT", "/products/"+p.ID, "admin", both, nil); code != 400 || hookLeaks(out) {
		t.Fatal(code, out)
	}
	remove := productWith(t, map[string]any{"credential": "", "notify_webhook_remove": true})
	code, out = req(t, ts, "PUT", "/products/"+p.ID, "admin", remove, nil)
	var removed core.Product
	json.Unmarshal([]byte(out), &removed)
	var n int
	s.DB.QueryRow("SELECT count(*) FROM secrets WHERE id=?", p.NotifyWebhookID).Scan(&n)
	if code != 200 || removed.NotifyWebhookID != "" || n != 0 {
		t.Fatal("webhook not removed", code, out, n)
	}
	// Events of the registration never carry it.
	rows, _ := s.DB.Query("SELECT message FROM events")
	defer rows.Close()
	for rows.Next() {
		var m string
		rows.Scan(&m)
		if hookLeaks(m) {
			t.Fatal(m)
		}
	}
}

// Only the incoming webhook of a Google Chat space is accepted, and the error never repeats the
// URL. The states that send a notice are the kinds of waitHuman; none (or all) means all.
func TestNotifyWebhookAndStatesValidation(t *testing.T) {
	ts, _, _, _, _ := notifyAPIFixture(t)
	for _, bad := range []string{
		"http://chat.googleapis.com/v1/spaces/A/messages?key=chave-secreta-api&token=token-secreto-api",
		"https://evil.example/v1/spaces/A/messages?key=chave-secreta-api&token=token-secreto-api",
		"https://chat.googleapis.com.evil.example/v1/spaces/A/messages?key=chave-secreta-api&token=token-secreto-api",
		"https://chat.googleapis.com/v1/spaces/A/messages?key=chave-secreta-api",
		"chave-secreta-api",
	} {
		if code, out := req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"notify_webhook": bad}), nil); code != 400 || hookLeaks(out) || strings.Contains(out, "evil") {
			t.Fatal("accepted", bad, code, out)
		}
	}
	code, out := req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"notify_states": []string{"pr_open", core.RuleBlocked, "pr_open"}}), nil)
	var p core.Product
	json.Unmarshal([]byte(out), &p)
	if code != 200 || strings.Join(p.NotifyStates, ",") != core.RuleBlocked+",pr_open" {
		t.Fatal(code, out)
	}
	code, out = req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"notify_states": core.NoticeKinds}), nil)
	var all core.Product
	json.Unmarshal([]byte(out), &all)
	if code != 200 || all.NotifyStates != nil {
		t.Fatal("all states must be stored as the default (all)", code, out)
	}
	if code, _ = req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"notify_states": []string{"running"}}), nil); code != 400 {
		t.Fatal("invalid state accepted", code)
	}
}

// The test route is admin-only and sends to the product's webhook, or the installation's; it
// answers success or the error, never the URL.
func TestNotifyTestRoute(t *testing.T) {
	ts, _, _, e, c := notifyAPIFixture(t)
	_, out := req(t, ts, "POST", "/products", "admin", productJSON(), nil)
	var p core.Product
	json.Unmarshal([]byte(out), &p)
	path := "/products/" + p.ID + "/notify/test"
	if code, _ := req(t, ts, "POST", path, "", "", nil); code != 401 {
		t.Fatal(code)
	}
	for _, role := range []string{"requester", "viewer"} {
		if code, _ := req(t, ts, "POST", path, role, "", nil); code != 403 {
			t.Fatal(role, code)
		}
	}
	if code, out := req(t, ts, "POST", "/products/inexistente/notify/test", "admin", "", nil); code != 404 {
		t.Fatal(code, out)
	}
	if code, out := req(t, ts, "POST", path, "admin", "", nil); code != 409 || !strings.Contains(out, "ORCH_NOTIFY_WEBHOOK") {
		t.Fatal("no webhook", code, out)
	}
	e.NotifyDefault = chatHook2
	if code, out := req(t, ts, "POST", path, "admin", "", nil); code != 200 || !strings.Contains(out, `"destination":"instalação"`) {
		t.Fatal(code, out)
	}
	req(t, ts, "PUT", "/products/"+p.ID, "admin", productWith(t, map[string]any{"credential": "", "notify_webhook": chatHook}), nil)
	if code, out := req(t, ts, "POST", path, "admin", "", nil); code != 200 || !strings.Contains(out, `"destination":"produto"`) {
		t.Fatal(code, out)
	}
	if len(c.texts) != 2 || c.spaces[0] != "BBBBoutro" || c.spaces[1] != "AAAAteste" || !strings.Contains(c.texts[1], "*Aviso de teste*") || !strings.Contains(c.texts[1], "Enviado por admin") {
		t.Fatal(c.texts, c.spaces)
	}
	c.status = 404
	if code, out := req(t, ts, "POST", path, "admin", "", nil); code != 502 || !strings.Contains(out, "404") || hookLeaks(out) {
		t.Fatal(code, out)
	}
}

package api

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/notify"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
	"github.com/marcos14/praxis/web"
)

// pushWorld: the controller with the key of the push and a fake push service in https on 127.0.0.1
// (the only host allowed here), which answers 201 and keeps what it got.
type pushWorld struct {
	ts    *httptest.Server
	s     *store.Store
	v     *security.Vault
	push  *httptest.Server
	mu    sync.Mutex
	got   []*http.Request
	bodys [][]byte
}

func newPushWorld(t *testing.T) *pushWorld {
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
		s.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", role, role, security.Hash(role+"-test-token"), role, core.Now())
	}
	w := &pushWorld{s: s, v: v}
	w.push = httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.mu.Lock()
		w.got, w.bodys = append(w.got, r), append(w.bodys, b)
		w.mu.Unlock()
		rw.WriteHeader(201)
	}))
	key, err := notify.LoadVAPID(v)
	if err != nil {
		t.Fatal(err)
	}
	key.Subject = "mailto:operacao@exemplo.test"
	pusher := &notify.Pusher{Store: s, Vault: v, Web: notify.WebPush{VAPID: key, Client: w.push.Client(), Hosts: notify.PushHosts("127.0.0.1")}}
	a := &Server{Store: s, Vault: v, Engine: engine.New(s, v, nil, nil, nil, dir), Web: web.Handler(), Push: pusher}
	w.ts = httptest.NewServer(a.Handler())
	t.Cleanup(func() { w.ts.Close(); w.push.Close(); s.Close() })
	return w
}

// subscription is what a browser sends after pushManager.subscribe: an endpoint of the push service
// and the keys of the device.
func subscription(t *testing.T, endpoint string) (string, string, string) {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	rand.Read(auth)
	p256dh, a := base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes()), base64.RawURLEncoding.EncodeToString(auth)
	return core.JSON(map[string]any{"name": "Celular", "endpoint": endpoint, "keys": map[string]string{"p256dh": p256dh, "auth": a}, "expirationTime": nil}), p256dh, a
}

// A device is registered, listed, tested and removed; its endpoint and keys never come back in an
// answer of the API nor in an event, and what reaches the push service is ciphered, with the headers
// of the RFCs.
func TestDevicesKeepTheSubscriptionSecret(t *testing.T) {
	w := newPushWorld(t)
	_, ana := namedUser(t, w.ts, "Ana", "ana@exemplo.test", "requester")
	code, body := call(t, w.ts, "GET", "/push/key", "", ana, "")
	var key struct {
		Available bool   `json:"available"`
		Key       string `json:"key"`
		Every     int    `json:"every"`
		Morning   string `json:"morning"`
	}
	json.Unmarshal([]byte(body), &key)
	if code != 200 || !key.Available || len(key.Key) != 87 || key.Every != 10 || key.Morning != "08:00" {
		t.Fatal(code, body)
	}
	endpoint := w.push.URL + "/push/dispositivo-ana-1"
	sub, p256dh, auth := subscription(t, endpoint)
	code, body = call(t, w.ts, "POST", "/me/devices", "", ana, sub)
	if code != 201 {
		t.Fatal(code, body)
	}
	var d struct {
		ID, Name, Browser string
		Last              string
	}
	json.Unmarshal([]byte(body), &d)
	_, list := call(t, w.ts, "GET", "/me/devices", "", ana, "")
	_, users := call(t, w.ts, "GET", "/users", "admin-test-token", nil, "")
	events, _ := w.s.Events("", 0)
	for _, out := range []string{body, list, users, core.JSON(events)} {
		for _, secret := range []string{endpoint, "dispositivo-ana-1", p256dh, auth} {
			if strings.Contains(out, secret) {
				t.Fatalf("%q leaked in %s", secret, out)
			}
		}
	}
	if d.Name != "Celular" || d.Last != "Nenhum aviso ainda" || !strings.Contains(list, `"name":"Celular"`) || !strings.Contains(users, `"devices":1`) {
		t.Fatal(body, list, users)
	}
	if code, body = call(t, w.ts, "POST", "/me/devices/"+d.ID+"/test", "", ana, "{}"); code != 200 {
		t.Fatal(code, body)
	}
	w.mu.Lock()
	if len(w.got) != 1 {
		t.Fatalf("%d sends", len(w.got))
	}
	r, b := w.got[0], w.bodys[0]
	w.mu.Unlock()
	if r.URL.Path != "/push/dispositivo-ana-1" || r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("TTL") == "" || !strings.HasPrefix(r.Header.Get("Authorization"), "vapid t=") || !strings.Contains(r.Header.Get("Authorization"), ", k="+key.Key) || strings.Contains(string(b), "Teste") {
		t.Fatalf("%v %q", r.Header, b)
	}
	// Another person neither sees nor tests nor removes it.
	_, bruno := namedUser(t, w.ts, "Bruno", "bruno@exemplo.test", "requester")
	if _, body = call(t, w.ts, "GET", "/me/devices", "", bruno, ""); body != "[]\n" && body != "[]" {
		t.Fatal(body)
	}
	for _, m := range []struct{ method, path string }{{"POST", "/me/devices/" + d.ID + "/test"}, {"DELETE", "/me/devices/" + d.ID}} {
		if code, body = call(t, w.ts, m.method, m.path, "", bruno, "{}"); code != 404 {
			t.Fatal(m, code, body)
		}
	}
	// An access key has no devices.
	if code, _ = call(t, w.ts, "GET", "/me/devices", "admin-test-token", nil, ""); code != 400 {
		t.Fatal(code)
	}
	if code, body = call(t, w.ts, "DELETE", "/me/devices/"+d.ID, "", ana, ""); code != 200 {
		t.Fatal(code, body)
	}
	if list, _ := notify.Devices(w.s, mustUser(t, w.s, "ana@exemplo.test")); len(list) != 0 {
		t.Fatalf("%+v", list)
	}
}

func mustUser(t *testing.T, s *store.Store, email string) string {
	t.Helper()
	var id string
	if err := s.DB.QueryRow("SELECT id FROM users WHERE email=?", email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// Only an https endpoint of a known push service is accepted: the controller never posts to an
// address of the internal network a browser made up. The refusal does not repeat the address.
func TestDeviceEndpointMustBeAKnownPushService(t *testing.T) {
	w := newPushWorld(t)
	_, ana := namedUser(t, w.ts, "Ana", "ana@exemplo.test", "requester")
	for _, endpoint := range []string{
		strings.Replace(w.push.URL, "https://", "http://", 1) + "/push/x",
		"https://git.exemplo.test/push/x",
		"https://fcm.googleapis.com.exemplo.test/push/x",
		"https://usuario@127.0.0.1/push/x",
		"ftp://127.0.0.1/push/x",
	} {
		sub, _, _ := subscription(t, endpoint)
		code, body := call(t, w.ts, "POST", "/me/devices", "", ana, sub)
		if code != 400 || strings.Contains(body, "/push/x") {
			t.Fatal(endpoint, code, body)
		}
	}
	// Keys that are not of a device are refused too.
	if code, body := call(t, w.ts, "POST", "/me/devices", "", ana, `{"endpoint":"`+w.push.URL+`/push/x","keys":{"p256dh":"abc","auth":"def"}}`); code != 400 {
		t.Fatal(code, body)
	}
}

// A user disabled or removed loses the devices at once; the administrator of the users removes the
// devices of someone (a phone lost) without touching the access.
func TestUserDisabledLosesTheDevices(t *testing.T) {
	w := newPushWorld(t)
	ana, anaC := namedUser(t, w.ts, "Ana", "ana@exemplo.test", "requester")
	bruno, brunoC := namedUser(t, w.ts, "Bruno", "bruno@exemplo.test", "requester")
	carla, carlaC := namedUser(t, w.ts, "Carla", "carla@exemplo.test", "requester")
	for _, c := range []*http.Cookie{anaC, brunoC, carlaC} {
		sub, _, _ := subscription(t, w.push.URL+"/push/"+core.ID())
		if code, body := call(t, w.ts, "POST", "/me/devices", "", c, sub); code != 201 {
			t.Fatal(code, body)
		}
	}
	secrets := func() int {
		var n int
		w.s.DB.QueryRow("SELECT count(*) FROM secrets WHERE id LIKE 'push_device:%'").Scan(&n)
		return n
	}
	if n := secrets(); n != 3 {
		t.Fatalf("%d secrets", n)
	}
	if code, body := call(t, w.ts, "PUT", "/users/"+ana.ID, "admin-test-token", nil, `{"name":"Ana","email":"ana@exemplo.test","role":"requester","enabled":false}`); code != 200 {
		t.Fatal(code, body)
	}
	if code, body := call(t, w.ts, "DELETE", "/users/"+bruno.ID, "admin-test-token", nil, ""); code != 200 {
		t.Fatal(code, body)
	}
	if code, body := call(t, w.ts, "DELETE", "/users/"+carla.ID+"/devices", "admin-test-token", nil, ""); code != 200 || !strings.Contains(body, `"removed":1`) {
		t.Fatal(code, body)
	}
	if n := notify.CountDevices(w.s); len(n) != 0 {
		t.Fatalf("%+v", n)
	}
	if n := secrets(); n != 0 {
		t.Fatalf("%d secrets left", n)
	}
	// Carla still enters.
	if code, _ := call(t, w.ts, "GET", "/me", "", carlaC, ""); code != 200 {
		t.Fatal(code)
	}
	// Removing the devices of someone is of whoever administers the users.
	if code, _ := call(t, w.ts, "DELETE", "/users/"+carla.ID+"/devices", "", carlaC, ""); code != 403 {
		t.Fatal(code)
	}
}

// Without the key of the push (the vault could not give it) the controller works as before; the
// screen says why there are no notifications on the device.
func TestWithoutPushTheDevicesSayWhy(t *testing.T) {
	ts, _ := apiFixture(t)
	_, ana := namedUser(t, ts, "Ana", "ana@exemplo.test", "requester")
	code, body := call(t, ts, "GET", "/push/key", "", ana, "")
	if code != 200 || !strings.Contains(body, `"available":false`) || !strings.Contains(body, "indisponíveis") || strings.Contains(body, `"key"`) {
		t.Fatal(code, body)
	}
	sub, _, _ := subscription(t, "https://fcm.googleapis.com/fcm/send/x")
	if code, body = call(t, ts, "POST", "/me/devices", "", ana, sub); code != 503 {
		t.Fatal(code, body)
	}
	if code, body = call(t, ts, "GET", "/me/devices", "", ana, ""); code != 200 || strings.TrimSpace(body) != "[]" {
		t.Fatal(code, body)
	}
}

// The service worker and the manifest of the installed app come only from the controller (the CSP
// says so) and are checked again on each visit.
func TestServiceWorkerManifestAndCSP(t *testing.T) {
	w := newPushWorld(t)
	for _, c := range []struct{ path, kind string }{{"/sw.js", "text/javascript"}, {"/manifest.json", "application/manifest+json"}, {"/img/icon-192.png", "image/png"}, {"/img/icon-maskable-512.png", "image/png"}} {
		resp, err := http.Get(w.ts.URL + c.path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), c.kind) {
			t.Fatal(c.path, resp.StatusCode, resp.Header)
		}
		if c.path != "/sw.js" && c.path != "/manifest.json" {
			continue
		}
		if resp.Header.Get("Cache-Control") != "no-cache" {
			t.Fatal(c.path, resp.Header)
		}
		csp := resp.Header.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "style-src 'self'", "worker-src 'self'", "manifest-src 'self'"} {
			if !strings.Contains(csp, want) {
				t.Fatalf("%s: %q without %q", c.path, csp, want)
			}
		}
	}
}

// The browser of a device in words, for the list: nothing else of the User-Agent is kept.
func TestBrowserInWords(t *testing.T) {
	for ua, want := range map[string]string{
		"Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36":                   "Chrome no Android",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1": "Safari no iPhone",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0":           "Edge no Windows",
		"Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0":                                                                  "Firefox no Linux",
		"": "Navegador",
	} {
		if got := browserOf(ua); got != want {
			t.Errorf("%q: %q, want %q", ua, got, want)
		}
	}
}

// The page Coordenador sets the default ladder of the installation and the notifications on the
// devices; the form of the resources keeps them, and the default ladder goes back to the plan.
func TestCoordinatorSetsTheDefaultLadderAndTheNotifications(t *testing.T) {
	ts, s := apiFixture(t)
	_, body := req(t, ts, "GET", "/coordinator", "admin", "", nil)
	if !strings.Contains(body, `"ladder":null`) || !strings.Contains(body, `"ladder_default":{"short":{"backup":5`) || !strings.Contains(body, `"push_every":10`) || !strings.Contains(body, `"push_morning":"08:00"`) {
		t.Fatal(body)
	}
	put := `{"mode":"off","ladder":{"short":{"backup":3,"coresponsible":6,"webhook":20,"admins":60}},"push_every":15,"push_morning":"07:30"}`
	if code, body := req(t, ts, "PUT", "/coordinator", "admin", put, nil); code != 200 {
		t.Fatal(code, body)
	}
	for _, bad := range []string{`{"mode":"off","push_every":500}`, `{"mode":"off","push_morning":"7h"}`, `{"mode":"off","ladder":{"short":{"backup":30,"coresponsible":6,"webhook":20,"admins":60}}}`} {
		if code, body := req(t, ts, "PUT", "/coordinator", "admin", bad, nil); code != 400 {
			t.Fatal(bad, code, body)
		}
	}
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":6,"max_vms":5,"reserve_percent":15}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	set := engine.LoadSettings(s, core.DefaultSettings)
	if set.Ladder == nil || set.Ladder.Short.Backup != 3 || set.PushEvery != 15 || set.PushMorning != "07:30" {
		t.Fatalf("%+v", set)
	}
	if code, body := req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"off","ladder_default":true}`, nil); code != 200 || !strings.Contains(body, `"ladder":null`) || !strings.Contains(body, `"push_every":15`) {
		t.Fatal(code, body)
	}
	events, _ := s.Events("", 0)
	if e := core.JSON(events); !strings.Contains(e, "escada padrão voltou aos tempos do plano") || !strings.Contains(e, "resumo da manhã às 07:30") {
		t.Fatal(e)
	}
}

package api

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// vncServer is a minimal RFB 3.8 server: a 40x30 grey screen that answers every update
// request. It records the type of every message clients send.
type vncServer struct {
	ln       net.Listener
	mu       sync.Mutex
	messages []byte
}

func newVNCServer(t *testing.T) *vncServer {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	v := &vncServer{ln: ln}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go v.serve(conn)
		}
	}()
	return v
}

func (v *vncServer) dial(ctx context.Context) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "tcp", v.ln.Addr().String())
}

func (v *vncServer) types() []byte {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]byte{}, v.messages...)
}

func (v *vncServer) serve(conn net.Conn) {
	defer conn.Close()
	read := func(n int) []byte {
		b := make([]byte, n)
		if _, err := io.ReadFull(conn, b); err != nil {
			return nil
		}
		return b
	}
	io.WriteString(conn, "RFB 003.008\n")
	read(12)
	conn.Write([]byte{1, 1})
	read(1)
	conn.Write([]byte{0, 0, 0, 0})
	read(1)
	init := []byte{0, 40, 0, 30, 32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 16, 8, 0, 0, 0, 0, 0, 0, 0, 0}
	conn.Write(init)
	for {
		kind := read(1)
		if kind == nil {
			return
		}
		v.mu.Lock()
		v.messages = append(v.messages, kind[0])
		v.mu.Unlock()
		switch kind[0] {
		case 0:
			read(19)
		case 2:
			head := read(3)
			if head == nil {
				return
			}
			read(int(binary.BigEndian.Uint16(head[1:])) * 4)
		case 3:
			read(9)
			var msg bytes.Buffer
			msg.Write([]byte{0, 0, 0, 1, 0, 0, 0, 0, 0, 40, 0, 30, 0, 0, 0, 0})
			msg.Write(bytes.Repeat([]byte{128, 128, 128, 0}, 40*30))
			conn.Write(msg.Bytes())
		case 4:
			read(7)
		case 5:
			read(5)
		case 6:
			head := read(7)
			if head == nil {
				return
			}
			read(int(binary.BigEndian.Uint32(head[3:])))
		default:
			return
		}
	}
}

func screenFixture(t *testing.T) (*httptest.Server, *store.Store, *runner.ScreenHub) {
	t.Helper()
	wait := frameWait
	frameWait = 300 * time.Millisecond
	t.Cleanup(func() { frameWait = wait })
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	v, _ := security.NewVault(s, dir, "")
	for _, role := range []string{"admin", "requester", "viewer"} {
		s.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", role, role, security.Hash(role+"-test-token"), role, core.Now())
	}
	hub := &runner.ScreenHub{}
	a := &Server{Store: s, Vault: v, Engine: engine.New(s, v, nil, nil, nil, dir), Web: http.NotFoundHandler(), Screens: hub}
	ts := httptest.NewUnstartedServer(a.Handler())
	// The controller's timeouts (cmd/praxis), scaled down: a frame request waits
	// longer than the write timeout and must still be answered.
	ts.Config.ReadTimeout, ts.Config.WriteTimeout = 200*time.Millisecond, 200*time.Millisecond
	ts.Start()
	t.Cleanup(func() { ts.Close(); s.Close() })
	return ts, s, hub
}

func frame(t *testing.T, ts *httptest.Server, token, id, after string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("GET", ts.URL+"/api/v1/screens/"+id+"/frame?after="+after, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func TestScreenFramesNeedTheScreenPermission(t *testing.T) {
	ts, _, hub := screenFixture(t)
	vnc := newVNCServer(t)
	remove := hub.Add(runner.ScreenInfo{DemandID: "d1", Kind: "gate", Gate: "Navegação"}, vnc.dial)
	id := hub.ForDemand("d1").ID
	if res := frame(t, ts, "", id, "0"); res.StatusCode != 401 {
		t.Fatal("frame without authentication", res.StatusCode)
	}
	if res := frame(t, ts, "wrong-token", id, "0"); res.StatusCode != 401 {
		t.Fatal("frame with invalid token", res.StatusCode)
	}
	// Watching needs screen.view: the reader role only reads.
	if res := frame(t, ts, "viewer-test-token", id, "0"); res.StatusCode != 403 {
		t.Fatal("frame without screen.view", res.StatusCode)
	}
	res := frame(t, ts, "requester-test-token", id, "0")
	body, _ := io.ReadAll(res.Body)
	version := res.Header.Get("X-Screen-Version")
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" || version == "" || version == "0" || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatal(res.StatusCode, res.Header)
	}
	if img, err := jpeg.Decode(bytes.NewReader(body)); err != nil || img.Bounds().Dx() != 40 || img.Bounds().Dy() != 30 {
		t.Fatal("not the VM screen", err)
	}
	// The fake server sends a new frame for every request, so an old version always
	// gets an image; the current one waits for a change.
	if res := frame(t, ts, "admin-test-token", id, "0"); res.StatusCode != 200 {
		t.Fatal(res.StatusCode)
	}
	remove()
	res = frame(t, ts, "requester-test-token", id, version)
	var out map[string]string
	json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode != 404 || out["state"] != "ended" || !strings.Contains(out["error"], "terminou") {
		t.Fatal("ended screen", res.StatusCode, out)
	}
	if res := frame(t, ts, "requester-test-token", "unknown", "0"); res.StatusCode != 404 {
		t.Fatal(res.StatusCode)
	}
}

// Watching never sends input: there is no route that accepts it, a WebSocket upgrade
// is not served and the only messages the VNC server receives ask for pixels.
func TestScreenAcceptsNoInputFromTheClient(t *testing.T) {
	ts, _, hub := screenFixture(t)
	vnc := newVNCServer(t)
	defer hub.Add(runner.ScreenInfo{DemandID: "d1", Kind: "stage", RunID: "r1"}, vnc.dial)()
	id := hub.ForDemand("d1").ID
	// RFB KeyEvent ('a' down), PointerEvent (click) and ClientCutText, as a malicious client
	// would try to push them through any route of the screen.
	input := []byte{4, 1, 0, 0, 0, 0, 0, 'a', 5, 1, 0, 10, 0, 10, 6, 0, 0, 0, 0, 0, 0, 1, 'x'}
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		for _, path := range []string{"/frame", "", "/input", "/websockify"} {
			req, _ := http.NewRequest(method, ts.URL+"/api/v1/screens/"+id+path, bytes.NewReader(input))
			req.Header.Set("Authorization", "Bearer admin-test-token")
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != 405 && res.StatusCode != 404 {
				t.Fatal(method, path, res.StatusCode)
			}
		}
	}
	req, _ := http.NewRequest("GET", ts.URL+"/api/v1/screens/"+id+"/frame", nil)
	req.Header.Set("Authorization", "Bearer admin-test-token")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode == http.StatusSwitchingProtocols {
		t.Fatal("WebSocket upgrade served")
	}
	for range 3 {
		frame(t, ts, "admin-test-token", id, "0")
	}
	types := vnc.types()
	if len(types) < 3 {
		t.Fatal("VNC server not used", types)
	}
	for _, m := range types {
		if m != 0 && m != 2 && m != 3 {
			t.Fatalf("RFB message %d reached the VM (types %v)", m, types)
		}
	}
}

// The frame route waits for a change longer than the server's write timeout and is still
// answered: it extends its own deadline. A VM still booting answers 202 within the wait.
func TestScreenFrameOutlivesTheWriteTimeout(t *testing.T) {
	ts, _, hub := screenFixture(t)
	frameWait = 600 * time.Millisecond // three times the fixture's write timeout
	defer hub.Add(runner.ScreenInfo{DemandID: "d1", Kind: "stage"}, func(context.Context) (net.Conn, error) {
		return nil, errors.New("connection refused")
	})()
	start := time.Now()
	res := frame(t, ts, "requester-test-token", hub.ForDemand("d1").ID, "0")
	var out map[string]string
	json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode != 202 || out["state"] != "starting" {
		t.Fatal(res.StatusCode, out)
	}
	if elapsed := time.Since(start); elapsed < frameWait || elapsed > frameWait+2*time.Second {
		t.Fatal("wait not bounded by frameWait", elapsed)
	}
}

func TestLiveViewsPointToTheScreenOfTheRunningVM(t *testing.T) {
	ts, s, hub := screenFixture(t)
	product := core.Product{ID: "p1", Name: "ERP", Platform: "windows", Enabled: true, MaxIterations: 3}
	s.Put("product", "p1", product)
	s.Put("agent", "a1", core.Agent{ID: "a1", Name: "Codex 1", Harness: "codex", Enabled: true, Roles: core.AgentStages})
	s.Put("demand", "d1", core.Demand{ID: "d1", ProductID: "p1", Product: product, Title: "Tela", Status: "running", Stage: core.Testing, CreatedAt: core.Now(), UpdatedAt: core.Now()})
	s.Put("run", "r1", core.Run{ID: "r1", DemandID: "d1", Stage: core.Testing, AgentID: "a1", Harness: "codex", Status: "running", StartedAt: core.Now()})
	get := func(path string, v any) {
		t.Helper()
		req, _ := http.NewRequest("GET", ts.URL+"/api/v1"+path, nil)
		req.Header.Set("Authorization", "Bearer viewer-test-token")
		res, err := http.DefaultClient.Do(req)
		if err != nil || res.StatusCode != 200 {
			t.Fatal(path, err, res.StatusCode)
		}
		defer res.Body.Close()
		json.NewDecoder(res.Body).Decode(v)
	}
	type views struct {
		team   struct{ Agents []teamAgent }
		board  struct{ Cards []boardCard }
		detail struct {
			Screen *runner.ScreenInfo `json:"screen"`
		}
	}
	load := func() (v views) {
		get("/team", &v.team)
		get("/board", &v.board)
		get("/demands/d1", &v.detail)
		return
	}
	v := load()
	if v.team.Agents[0].Screen != nil || v.board.Cards[0].Holder.Screen != nil || v.detail.Screen != nil {
		t.Fatal("screen without a VM")
	}
	remove := hub.Add(runner.ScreenInfo{DemandID: "d1", Kind: "stage", RunID: "r1"}, newVNCServer(t).dial)
	id := hub.ForDemand("d1").ID
	v = load()
	if a := v.team.Agents[0]; a.Screen == nil || a.Screen.ID != id || a.Screen.Kind != "stage" {
		t.Fatalf("team: %+v", a.Screen)
	}
	if h := v.board.Cards[0].Holder; h == nil || h.Screen == nil || h.Screen.ID != id {
		t.Fatalf("board: %+v", h)
	}
	if v.detail.Screen == nil || v.detail.Screen.ID != id {
		t.Fatalf("detail: %+v", v.detail.Screen)
	}
	// A gate card points only to the VM of the gate, never to the stage that preceded it.
	if gateScreen(hub.ForDemand("d1")) != nil || gateScreen(nil) != nil || gateScreen(&runner.ScreenInfo{Kind: "gate"}) == nil {
		t.Fatal("gate screen")
	}
	remove()
	if v = load(); v.team.Agents[0].Screen != nil || v.board.Cards[0].Holder.Screen != nil || v.detail.Screen != nil {
		t.Fatal("screen listed after the VM ended")
	}
}

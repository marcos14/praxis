package runner

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"image/jpeg"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// fakeVNC is a minimal RFB 3.8 server without authentication. It answers each update
// request with a solid rectangle and records every message type the client sends.
type fakeVNC struct {
	t        *testing.T
	ln       net.Listener
	mu       sync.Mutex
	messages []byte
	formats  [][]byte  // pixel formats asked by the client
	conns    int       // connections accepted
	closed   chan bool // receives when a client connection ends
	w, h     int
	color    [3]byte
	resizeTo [2]int // when set, the next update announces this size first
	security byte   // security type offered (1: none)
}

func newFakeVNC(t *testing.T) *fakeVNC {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeVNC{t: t, ln: ln, closed: make(chan bool, 10), w: 64, h: 48, color: [3]byte{200, 30, 30}, security: 1}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			f.mu.Lock()
			f.conns++
			f.mu.Unlock()
			go f.serve(conn)
		}
	}()
	return f
}

func (f *fakeVNC) dial(ctx context.Context) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "tcp", f.ln.Addr().String())
}

func (f *fakeVNC) seen() ([]byte, [][]byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]byte{}, f.messages...), append([][]byte{}, f.formats...)
}

func (f *fakeVNC) serve(conn net.Conn) {
	defer func() { conn.Close(); f.closed <- true }()
	io.WriteString(conn, "RFB 003.008\n")
	version := make([]byte, 12)
	if _, err := io.ReadFull(conn, version); err != nil {
		return
	}
	f.mu.Lock()
	security := f.security
	f.mu.Unlock()
	conn.Write([]byte{1, security})
	choice := make([]byte, 1)
	if _, err := io.ReadFull(conn, choice); err != nil || choice[0] != 1 {
		return
	}
	conn.Write([]byte{0, 0, 0, 0})
	if _, err := io.ReadFull(conn, choice); err != nil { // ClientInit
		return
	}
	f.mu.Lock()
	w, h := f.w, f.h
	f.mu.Unlock()
	init := make([]byte, 24)
	binary.BigEndian.PutUint16(init[0:], uint16(w))
	binary.BigEndian.PutUint16(init[2:], uint16(h))
	copy(init[4:], []byte{32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 16, 8, 0})
	binary.BigEndian.PutUint32(init[20:], 4)
	conn.Write(append(init, "fake"...))
	for {
		kind := make([]byte, 1)
		if _, err := io.ReadFull(conn, kind); err != nil {
			return
		}
		f.mu.Lock()
		f.messages = append(f.messages, kind[0])
		f.mu.Unlock()
		var body int
		switch kind[0] {
		case 0:
			body = 19
		case 2:
			head := make([]byte, 3)
			io.ReadFull(conn, head)
			body = int(binary.BigEndian.Uint16(head[1:])) * 4
		case 3:
			body = 9
		case 4:
			body = 7
		case 5:
			body = 5
		case 6:
			head := make([]byte, 7)
			io.ReadFull(conn, head)
			body = int(binary.BigEndian.Uint32(head[3:]))
		default:
			f.t.Errorf("unknown client message %d", kind[0])
			return
		}
		payload := make([]byte, body)
		if _, err := io.ReadFull(conn, payload); err != nil {
			return
		}
		if kind[0] == 0 {
			f.mu.Lock()
			f.formats = append(f.formats, payload[3:])
			f.mu.Unlock()
		}
		if kind[0] == 3 {
			f.update(conn)
		}
	}
}

// update sends a FramebufferUpdate: a DesktopSize change when asked, then a Raw rectangle
// over the whole screen and a CopyRect of its top-left quarter.
func (f *fakeVNC) update(conn net.Conn) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var msg bytes.Buffer
	rects := 2
	if f.resizeTo[0] > 0 {
		rects++
	}
	msg.Write([]byte{0, 0, 0, byte(rects)})
	rect := func(x, y, w, h int, encoding int32) {
		binary.Write(&msg, binary.BigEndian, []uint16{uint16(x), uint16(y), uint16(w), uint16(h)})
		binary.Write(&msg, binary.BigEndian, encoding)
	}
	if f.resizeTo[0] > 0 {
		f.w, f.h = f.resizeTo[0], f.resizeTo[1]
		f.resizeTo = [2]int{}
		rect(0, 0, f.w, f.h, -223)
	}
	rect(0, 0, f.w, f.h, 0)
	for range f.w * f.h {
		msg.Write([]byte{f.color[0], f.color[1], f.color[2], 0})
	}
	rect(f.w/2, f.h/2, f.w/2, f.h/2, 1)
	binary.Write(&msg, binary.BigEndian, []uint16{0, 0})
	conn.Write(msg.Bytes())
}

func fastScreens(t *testing.T) {
	idle, interval, retry := screenIdle, screenInterval, screenRetry
	screenIdle, screenInterval, screenRetry = time.Second, 10*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { screenIdle, screenInterval, screenRetry = idle, interval, retry })
}

func TestScreenServesFramesAndSendsNoInput(t *testing.T) {
	fastScreens(t)
	vnc := newFakeVNC(t)
	hub := &ScreenHub{}
	remove := hub.Add(ScreenInfo{DemandID: "d1", Kind: "gate", Gate: "Navegação"}, vnc.dial)
	defer remove()
	info := hub.ForDemand("d1")
	if info == nil || info.ID == "" || info.Kind != "gate" || hub.ForDemand("d2") != nil {
		t.Fatalf("%+v", info)
	}
	screen := hub.Get(info.ID)
	frame, version, err := screen.Frame(context.Background(), 0, 3*time.Second)
	if err != nil || version == 0 {
		t.Fatal(version, err)
	}
	img, err := jpeg.Decode(bytes.NewReader(frame))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 64 || b.Dy() != 48 {
		t.Fatal(b)
	}
	if r, g, b, _ := img.At(50, 40).RGBA(); r>>8 < 170 || g>>8 > 70 || b>>8 > 70 {
		t.Fatal("unexpected colour", r>>8, g>>8, b>>8)
	}

	// A resolution change during the boot reaches the viewers.
	vnc.mu.Lock()
	vnc.resizeTo = [2]int{80, 60}
	vnc.color = [3]byte{20, 20, 220}
	vnc.mu.Unlock()
	deadline := time.Now().Add(3 * time.Second)
	for {
		frame, version, err = screen.Frame(context.Background(), version, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if frame != nil {
			if img, _ = jpeg.Decode(bytes.NewReader(frame)); img.Bounds().Dx() == 80 && img.Bounds().Dy() == 60 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("resize not applied")
		}
	}

	// The controller only ever asked for pixels: SetPixelFormat, SetEncodings and
	// FramebufferUpdateRequest. No key, pointer or clipboard message left it.
	messages, formats := vnc.seen()
	for _, m := range messages {
		if m != 0 && m != 2 && m != 3 {
			t.Fatalf("client sent RFB message %d (input)", m)
		}
	}
	if len(formats) == 0 || formats[0][0] != 32 || formats[0][3] != 1 {
		t.Fatal("pixel format not negotiated", formats)
	}
}

func TestScreenEndsWithTheVMAndWhenNobodyWatches(t *testing.T) {
	fastScreens(t)
	vnc := newFakeVNC(t)
	hub := &ScreenHub{}
	remove := hub.Add(ScreenInfo{DemandID: "d1", Kind: "stage", RunID: "r1"}, vnc.dial)
	screen := hub.Get(hub.ForDemand("d1").ID)
	if _, _, err := screen.Frame(context.Background(), 0, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	// Nobody asks for frames: the VNC connection is closed after screenIdle.
	select {
	case <-vnc.closed:
	case <-time.After(5 * time.Second):
		t.Fatal("idle VNC connection kept open")
	}
	// A new viewer gets the last frame at once and new ones from a new connection.
	_, version, err := screen.Frame(context.Background(), 0, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if frame, _, err := screen.Frame(context.Background(), version, 3*time.Second); frame == nil || err != nil {
		t.Fatal("no new frame after reconnecting", err)
	}
	remove()
	if hub.Get(screen.Info.ID) != nil || hub.ForDemand("d1") != nil {
		t.Fatal("ended screen still listed")
	}
	if _, _, err := screen.Frame(context.Background(), 0, time.Second); !errors.Is(err, ErrScreenEnded) {
		t.Fatal(err)
	}
	select {
	case <-vnc.closed:
	case <-time.After(3 * time.Second):
		t.Fatal("VNC connection kept after the VM ended")
	}
}

func TestScreenStartingWhileVNCIsNotUp(t *testing.T) {
	fastScreens(t)
	hub := &ScreenHub{}
	defer hub.Add(ScreenInfo{DemandID: "d1", Kind: "stage"}, func(context.Context) (net.Conn, error) {
		return nil, errors.New("connection refused")
	})()
	start := time.Now()
	_, _, err := hub.Get(hub.ForDemand("d1").ID).Frame(context.Background(), 0, 300*time.Millisecond)
	if !errors.Is(err, ErrScreenStarting) || time.Since(start) > 2*time.Second {
		t.Fatal(err, time.Since(start))
	}
	// A server that requires a password is never shown either.
	vnc := newFakeVNC(t)
	vnc.security = 2
	defer hub.Add(ScreenInfo{DemandID: "d2", Kind: "stage"}, vnc.dial)()
	if _, _, err := hub.Get(hub.ForDemand("d2").ID).Frame(context.Background(), 0, 300*time.Millisecond); !errors.Is(err, ErrScreenStarting) {
		t.Fatal(err)
	}
	var nilHub *ScreenHub
	if nilHub.ForDemand("d1") != nil || nilHub.Get("x") != nil {
		t.Fatal("nil hub has screens")
	}
	nilHub.Add(ScreenInfo{}, nil)()
}

// Stages and gates of Windows products are watchable while their VM exists, from before
// the boot (the panel shows the VM starting) until the VM is discarded.
func TestWindowsExecutionsRegisterTheirScreen(t *testing.T) {
	var seen []*ScreenInfo
	hub := &ScreenHub{}
	w, _, _ := fakeVM(t, func(s Share, out io.Writer) error {
		seen = append(seen, hub.ForDemand("d1"))
		if output := s.Mounts["output"]; output != "" {
			report := `{"verdict":"passed","summary":"ok","plan":["p"],"assumptions":[],"findings":[],"evidence":[],"tests":[]}`
			return os.WriteFile(filepath.Join(output, "report.json"), []byte(report), 0644)
		}
		return nil
	})
	w.Screens = hub
	demand := windowsDemand()
	demand.ID = "d1"
	workspace := filepath.Join(w.Root, "runs", "r1", "workspace")
	os.MkdirAll(workspace, 0700)
	r := Request{Demand: demand, Run: core.Run{ID: "r1", Stage: core.Analysis}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "sk-ant-test-credential", Workspace: workspace, Prompt: "p"}
	if _, err := w.Execute(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	gates := filepath.Join(w.Root, "runs", "r1", "gates")
	os.MkdirAll(gates, 0700)
	if _, err := w.Check(context.Background(), demand, gates, core.Check{Name: "Navegação", Kind: "browser", Command: "x", TimeoutSeconds: 60}, nil); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || seen[0] == nil || seen[1] == nil {
		t.Fatalf("%+v", seen)
	}
	if s := seen[0]; s.Kind != "stage" || s.RunID != "r1" || s.DemandID != "d1" {
		t.Fatalf("%+v", s)
	}
	if s := seen[1]; s.Kind != "gate" || s.Gate != "Navegação" || s.ID == seen[0].ID {
		t.Fatalf("%+v", s)
	}
	if hub.ForDemand("d1") != nil {
		t.Fatal("screen kept after the VM was discarded")
	}
}

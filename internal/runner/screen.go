package runner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"image"
	"image/jpeg"
	"io"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Watching a VM: the desktop of a Windows VM in progress, shown in the panel.
//
// QEMU in the dockurr/windows container serves the VM display over VNC (RFB) on vncPort,
// without a password. The panel never speaks RFB: the controller is the only VNC client it
// uses, with one connection per VM that someone is watching. It keeps a copy of the
// framebuffer and serves it as JPEG images through an authenticated route. The client
// below only sends the three messages that ask for pixels (SetPixelFormat, SetEncodings,
// FramebufferUpdateRequest): no keyboard, mouse or clipboard message exists in this code,
// so nothing a viewer does reaches the VM, whatever the browser sends.

const vncPort = "5900"

var (
	ErrScreenEnded    = errors.New("a execução terminou e a VM foi descartada")
	ErrScreenStarting = errors.New("a VM ainda está inicializando")
)

// Tunables; tests shorten them.
var (
	screenIdle     = 20 * time.Second       // a VNC connection nobody looked at for this long is closed
	screenInterval = 150 * time.Millisecond // pause between update requests: bounds the work per VM
	screenRetry    = time.Second            // wait before reconnecting (VM still booting, QEMU restarting)
)

// maxScreenSide bounds the framebuffer a VNC server may announce (memory per watched VM).
const maxScreenSide = 4096

// ScreenInfo identifies the screen of a VM in progress: one per stage or gate execution.
type ScreenInfo struct {
	ID        string `json:"id"`
	DemandID  string `json:"demand_id"`
	Kind      string `json:"kind"` // stage or gate
	RunID     string `json:"run_id,omitempty"`
	Gate      string `json:"gate,omitempty"`
	StartedAt string `json:"started_at"`
	// Source is "browser" for the browser of a Linux container (navegador.go); empty for a
	// Windows VM.
	Source string `json:"source,omitempty"`
}

// ScreenHub lists the screens of the VMs in progress. A nil hub has no screens.
type ScreenHub struct {
	mu      sync.Mutex
	screens map[string]*Screen
}

// Add makes a VM screen watchable until the returned function is called.
func (h *ScreenHub) Add(info ScreenInfo, dial func(context.Context) (net.Conn, error)) func() {
	if h == nil {
		return func() {}
	}
	info.ID = core.ID()
	if info.StartedAt == "" {
		info.StartedAt = core.Now()
	}
	s := &Screen{Info: info, dial: dial, changed: make(chan struct{})}
	h.mu.Lock()
	if h.screens == nil {
		h.screens = map[string]*Screen{}
	}
	h.screens[info.ID] = s
	h.mu.Unlock()
	return func() {
		h.mu.Lock()
		delete(h.screens, info.ID)
		h.mu.Unlock()
		s.end()
	}
}

// Get returns the screen with this ID, or nil when its VM is gone.
func (h *ScreenHub) Get(id string) *Screen {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.screens[id]
}

// ForDemand returns the screen of the VM running now for a demand, or nil.
func (h *ScreenHub) ForDemand(demandID string) *ScreenInfo {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	var found *ScreenInfo
	for _, s := range h.screens {
		if s.Info.DemandID == demandID && (found == nil || s.Info.StartedAt > found.StartedAt) {
			info := s.Info
			found = &info
		}
	}
	return found
}

// Screen is the framebuffer of one VM, fed by a VNC connection while someone watches it.
type Screen struct {
	Info ScreenInfo
	dial func(context.Context) (net.Conn, error)

	mu       sync.Mutex
	changed  chan struct{} // closed on every new frame and at the end: wakes waiting viewers
	fb       *image.RGBA
	version  int64
	jpeg     []byte
	encoded  int64 // version held in jpeg
	viewed   time.Time
	watching bool // the connection goroutine is running
	ended    bool
}

func (s *Screen) notify() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *Screen) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ended {
		s.ended = true
		s.notify()
	}
}

// stopped reports whether the VNC connection should go: VM gone or nobody watching.
func (s *Screen) stopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ended || time.Since(s.viewed) > screenIdle
}

// Frame returns the newest frame as JPEG when its version differs from after, waiting up
// to wait for one. When nothing changed it returns no image and the current version.
// ErrScreenStarting: no frame received yet. ErrScreenEnded: the VM is gone.
func (s *Screen) Frame(ctx context.Context, after int64, wait time.Duration) ([]byte, int64, error) {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		s.mu.Lock()
		if s.ended {
			s.mu.Unlock()
			return nil, 0, ErrScreenEnded
		}
		s.viewed = time.Now()
		if !s.watching {
			s.watching = true
			go s.watch()
		}
		if s.fb != nil && s.version != after {
			if s.encoded != s.version {
				var buf bytes.Buffer
				if err := jpeg.Encode(&buf, s.fb, &jpeg.Options{Quality: 70}); err != nil {
					s.mu.Unlock()
					return nil, 0, err
				}
				s.jpeg, s.encoded = buf.Bytes(), s.version
			}
			frame, version := s.jpeg, s.version
			s.mu.Unlock()
			return frame, version, nil
		}
		changed, version, started := s.changed, s.version, s.fb != nil
		s.mu.Unlock()
		select {
		case <-changed:
		case <-timer.C:
			if !started {
				return nil, 0, ErrScreenStarting
			}
			return nil, version, nil
		case <-ctx.Done():
			return nil, version, ctx.Err()
		}
	}
}

// watch keeps a VNC connection while the screen is watched, reconnecting on failure.
func (s *Screen) watch() {
	for {
		s.session()
		s.mu.Lock()
		if s.ended || time.Since(s.viewed) > screenIdle {
			s.watching = false
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		time.Sleep(screenRetry)
	}
}

// session runs one VNC connection until it fails or the screen stops being watched.
func (s *Screen) session() error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	conn, err := s.dial(ctx)
	cancel()
	if err != nil {
		return err
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		defer conn.Close()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				if s.stopped() {
					return
				}
			}
		}
	}()
	r := bufio.NewReaderSize(conn, 64<<10)
	conn.SetDeadline(time.Now().Add(15 * time.Second))
	width, height, err := vncHandshake(conn, r)
	if err != nil {
		return err
	}
	conn.SetDeadline(time.Time{})
	s.resize(width, height)
	full := true
	for {
		conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		width, height := s.size()
		if _, err := conn.Write(updateRequest(full, width, height)); err != nil {
			return err
		}
		// Reads have no deadline: on a still desktop the server answers only on change.
		// The goroutine above closes the connection when nobody watches any more.
		if full, err = s.readUntilUpdate(r); err != nil {
			return err
		}
		time.Sleep(screenInterval)
	}
}

// vncHandshake negotiates RFB 3.3 to 3.8 without authentication, asks for a shared session
// (other VNC clients stay connected) and for 32-bit pixels in R, G, B, X byte order.
func vncHandshake(conn net.Conn, r *bufio.Reader) (int, int, error) {
	var version [12]byte
	if _, err := io.ReadFull(r, version[:]); err != nil {
		return 0, 0, err
	}
	if !bytes.HasPrefix(version[:], []byte("RFB 003.")) {
		return 0, 0, errors.New("o serviço não é um servidor VNC")
	}
	minor, _ := strconv.Atoi(string(version[8:11]))
	reply := "RFB 003.008\n"
	if minor < 7 {
		reply = "RFB 003.003\n"
	} else if minor == 7 {
		reply = "RFB 003.007\n"
	}
	if _, err := io.WriteString(conn, reply); err != nil {
		return 0, 0, err
	}
	if minor < 7 {
		var kind [4]byte
		if _, err := io.ReadFull(r, kind[:]); err != nil {
			return 0, 0, err
		}
		if binary.BigEndian.Uint32(kind[:]) != 1 {
			return 0, 0, errors.New("o servidor VNC exige autenticação")
		}
	} else {
		n, err := r.ReadByte()
		if err != nil {
			return 0, 0, err
		}
		if n == 0 {
			return 0, 0, fmt.Errorf("o servidor VNC recusou a conexão: %s", vncReason(r))
		}
		types := make([]byte, n)
		if _, err := io.ReadFull(r, types); err != nil {
			return 0, 0, err
		}
		if !bytes.Contains(types, []byte{1}) {
			return 0, 0, errors.New("o servidor VNC exige autenticação")
		}
		if _, err := conn.Write([]byte{1}); err != nil {
			return 0, 0, err
		}
		if minor >= 8 {
			var result [4]byte
			if _, err := io.ReadFull(r, result[:]); err != nil {
				return 0, 0, err
			}
			if binary.BigEndian.Uint32(result[:]) != 0 {
				return 0, 0, fmt.Errorf("o servidor VNC recusou a conexão: %s", vncReason(r))
			}
		}
	}
	if _, err := conn.Write([]byte{1}); err != nil { // ClientInit: shared
		return 0, 0, err
	}
	var init [24]byte // width, height, pixel format, name length
	if _, err := io.ReadFull(r, init[:]); err != nil {
		return 0, 0, err
	}
	name := binary.BigEndian.Uint32(init[20:])
	if name > 1<<16 {
		return 0, 0, errors.New("resposta VNC inválida")
	}
	if _, err := io.CopyN(io.Discard, r, int64(name)); err != nil {
		return 0, 0, err
	}
	width, height := int(binary.BigEndian.Uint16(init[0:])), int(binary.BigEndian.Uint16(init[2:]))
	if width > maxScreenSide || height > maxScreenSide {
		return 0, 0, errors.New("tela da VM maior que o suportado")
	}
	setup := []byte{
		0, 0, 0, 0, // SetPixelFormat
		32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 0, 8, 16, 0, 0, 0,
		2, 0, 0, 3, // SetEncodings: Raw, CopyRect, DesktopSize
		0, 0, 0, 0, 0, 0, 0, 1, 0xff, 0xff, 0xff, 0x21,
	}
	_, err := conn.Write(setup)
	return width, height, err
}

func vncReason(r *bufio.Reader) string {
	var n [4]byte
	if _, err := io.ReadFull(r, n[:]); err != nil {
		return "sem motivo"
	}
	reason := make([]byte, min(binary.BigEndian.Uint32(n[:]), 1024))
	io.ReadFull(r, reason)
	return string(reason)
}

// updateRequest is a FramebufferUpdateRequest for the whole screen.
func updateRequest(full bool, width, height int) []byte {
	incremental := byte(1)
	if full {
		incremental = 0
	}
	msg := []byte{3, incremental, 0, 0, 0, 0, 0, 0, 0, 0}
	binary.BigEndian.PutUint16(msg[6:], uint16(width))
	binary.BigEndian.PutUint16(msg[8:], uint16(height))
	return msg
}

func (s *Screen) size() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fb.Rect.Dx(), s.fb.Rect.Dy()
}

func (s *Screen) resize(width, height int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fb == nil || s.fb.Rect.Dx() != width || s.fb.Rect.Dy() != height {
		s.fb = image.NewRGBA(image.Rect(0, 0, width, height))
	}
}

// readUntilUpdate reads server messages up to the end of a FramebufferUpdate. It returns
// true when the screen size changed and the next request must be a full one.
func (s *Screen) readUntilUpdate(r *bufio.Reader) (bool, error) {
	for {
		kind, err := r.ReadByte()
		if err != nil {
			return false, err
		}
		switch kind {
		case 0: // FramebufferUpdate
			return s.readUpdate(r)
		case 1: // SetColourMapEntries (unused with true colour)
			var head [5]byte
			if _, err := io.ReadFull(r, head[:]); err != nil {
				return false, err
			}
			if _, err := io.CopyN(io.Discard, r, int64(binary.BigEndian.Uint16(head[3:]))*6); err != nil {
				return false, err
			}
		case 2: // Bell
		case 3: // ServerCutText: the VM clipboard is not shown to viewers either
			var head [7]byte
			if _, err := io.ReadFull(r, head[:]); err != nil {
				return false, err
			}
			if _, err := io.CopyN(io.Discard, r, int64(binary.BigEndian.Uint32(head[3:]))); err != nil {
				return false, err
			}
		default:
			return false, fmt.Errorf("mensagem VNC não suportada: %d", kind)
		}
	}
}

func (s *Screen) readUpdate(r *bufio.Reader) (bool, error) {
	var head [3]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return false, err
	}
	resized := false
	var pixels []byte
	for range binary.BigEndian.Uint16(head[1:]) {
		var rect [12]byte
		if _, err := io.ReadFull(r, rect[:]); err != nil {
			return false, err
		}
		x, y := int(binary.BigEndian.Uint16(rect[0:])), int(binary.BigEndian.Uint16(rect[2:]))
		w, h := int(binary.BigEndian.Uint16(rect[4:])), int(binary.BigEndian.Uint16(rect[6:]))
		encoding := int32(binary.BigEndian.Uint32(rect[8:]))
		if encoding == -223 { // DesktopSize
			if w > maxScreenSide || h > maxScreenSide {
				return false, errors.New("tela da VM maior que o suportado")
			}
			s.resize(w, h)
			resized = true
			continue
		}
		fw, fh := s.size()
		if x+w > fw || y+h > fh {
			return false, errors.New("retângulo VNC fora da tela")
		}
		switch encoding {
		case 0: // Raw
			if need := w * h * 4; cap(pixels) < need {
				pixels = make([]byte, need)
			} else {
				pixels = pixels[:need]
			}
			if _, err := io.ReadFull(r, pixels); err != nil {
				return false, err
			}
			s.mu.Lock()
			for row := range h {
				line := s.fb.Pix[s.fb.PixOffset(x, y+row):][:w*4]
				copy(line, pixels[row*w*4:])
				for i := 3; i < len(line); i += 4 {
					line[i] = 255
				}
			}
			s.mu.Unlock()
		case 1: // CopyRect
			var src [4]byte
			if _, err := io.ReadFull(r, src[:]); err != nil {
				return false, err
			}
			sx, sy := int(binary.BigEndian.Uint16(src[0:])), int(binary.BigEndian.Uint16(src[2:]))
			if sx+w > fw || sy+h > fh {
				return false, errors.New("retângulo VNC fora da tela")
			}
			s.mu.Lock()
			block := image.NewRGBA(image.Rect(0, 0, w, h))
			for row := range h {
				copy(block.Pix[row*block.Stride:][:w*4], s.fb.Pix[s.fb.PixOffset(sx, sy+row):][:w*4])
			}
			for row := range h {
				copy(s.fb.Pix[s.fb.PixOffset(x, y+row):][:w*4], block.Pix[row*block.Stride:][:w*4])
			}
			s.mu.Unlock()
		default:
			return false, fmt.Errorf("codificação VNC não solicitada: %d", encoding)
		}
	}
	s.mu.Lock()
	s.version++
	s.notify()
	s.mu.Unlock()
	return resized, nil
}

// watchScreen makes the screen of a VM container watchable from the panel while it runs.
func (w *WinVM) watchScreen(name string, info ScreenInfo) func() {
	return w.Screens.Add(info, func(ctx context.Context) (net.Conn, error) {
		address, err := w.endpoint(ctx, name, vncPort)
		if err != nil {
			return nil, err
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", address)
	})
}

// endpoint is where the controller reaches a port of a VM container: its address on the
// Docker network shared with the controller, or the port published on 127.0.0.1.
func (w *WinVM) endpoint(ctx context.Context, name, port string) (string, error) {
	if w.Network != "" {
		out, err := exec.CommandContext(ctx, "docker", "inspect", "-f", `{{(index .NetworkSettings.Networks "`+w.Network+`").IPAddress}}`, name).Output()
		if ip := strings.TrimSpace(string(out)); err == nil && net.ParseIP(ip) != nil {
			return net.JoinHostPort(ip, port), nil
		}
		return "", errors.New("VM sem endereço na rede " + w.Network)
	}
	out, err := exec.CommandContext(ctx, "docker", "port", name, port+"/tcp").Output()
	if fields := strings.Fields(string(out)); err == nil && len(fields) > 0 {
		return fields[0], nil
	}
	return "", errors.New("porta " + port + " da VM não publicada")
}

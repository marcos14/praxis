package api

import (
	"errors"
	"github.com/junsoft/orquestrador-harness/internal/runner"
	"net/http"
	"strconv"
	"time"
)

// Screen of a Windows VM in progress, for watching only. The panel polls JPEG frames; the
// controller holds the only VNC connection and never forwards input (runner/screen.go).
// Any authenticated access, viewer included, may watch.

// frameWait bounds how long a frame request waits for the screen to change: a still
// desktop costs one short request per frameWait instead of a stream of equal images.
var frameWait = 2 * time.Second

// screenEnded is the answer once the VM is gone (or never existed): the panel shows that
// the execution ended instead of a technical error.
var screenEnded = map[string]string{"state": "ended", "error": "Esta tela não está mais disponível: a execução terminou e a VM foi descartada."}

// gateScreen keeps the screen only when it belongs to the gate, not to the stage before it.
func gateScreen(info *runner.ScreenInfo) *runner.ScreenInfo {
	if info == nil || info.Kind != "gate" {
		return nil
	}
	return info
}

// screenFrame answers GET /screens/{id}/frame?after=N:
// 200 image/jpeg newer than version N (X-Screen-Version has its version), 204 nothing new,
// 202 {"state":"starting"} while the VM shows no image yet, 404 {"state":"ended"}.
func (s *Server) screenFrame(w http.ResponseWriter, r *http.Request) {
	screen := s.Screens.Get(r.PathValue("id"))
	if screen == nil {
		respond(w, 404, screenEnded)
		return
	}
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	// The wait happens inside the request (after authentication): the image still gets the
	// server's usual window to reach a slow client after it, and the connection's read
	// deadline cannot end the request while it waits.
	rc := http.NewResponseController(w)
	rc.SetReadDeadline(time.Now().Add(frameWait + 30*time.Second))
	rc.SetWriteDeadline(time.Now().Add(frameWait + 30*time.Second))
	frame, version, err := screen.Frame(r.Context(), after, frameWait)
	w.Header().Set("X-Screen-Version", strconv.FormatInt(version, 10))
	switch {
	case errors.Is(err, runner.ErrScreenEnded):
		respond(w, 404, screenEnded)
	case errors.Is(err, runner.ErrScreenStarting):
		respond(w, 202, map[string]string{"state": "starting"})
	case err != nil:
		problem(w, 500, err) // request cancelled by the client or an encoding failure
	case frame == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Length", strconv.Itoa(len(frame)))
		w.Write(frame)
	}
}

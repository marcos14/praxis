package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/notify"
)

// The devices of a person and the key of the push (decision 41, phase 1.5; docs/COORDENADOR.md 8.9):
// the browser asks for the public key, subscribes, and registers the subscription here; the screen
// "Meus aparelhos" lists, tests and removes them. The endpoint and the keys of a device are a secret
// (whoever has them sends to the device): they go to the vault and never come back in a response.

// deviceView is a device as the screen shows it, with the moments in words.
type deviceView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Browser     string `json:"browser"`
	CreatedAt   string `json:"created_at"`
	Since       string `json:"since"`
	LastOKAt    string `json:"last_ok_at,omitempty"`
	Last        string `json:"last"`
	LastError   string `json:"last_error,omitempty"`
	LastErrorAt string `json:"last_error_at,omitempty"`
	// Fingerprint (SHA-256 of the endpoint) lets the browser tell its own device in the list.
	Fingerprint string `json:"fingerprint"`
}

func viewDevice(d notify.Device) deviceView {
	v := deviceView{ID: d.ID, Name: d.Name, Browser: d.Browser, CreatedAt: d.CreatedAt, LastOKAt: d.LastOKAt, LastError: d.LastError, LastErrorAt: d.LastErrorAt, Fingerprint: d.Fingerprint, Last: "Nenhum aviso ainda"}
	if t, err := time.Parse(time.RFC3339Nano, d.CreatedAt); err == nil {
		v.Since = core.ShortDate(t)
	}
	if t, err := time.Parse(time.RFC3339Nano, d.LastOKAt); err == nil {
		v.Last = core.ShortMoment(t)
	}
	return v
}

// errNoPush: the controller could not read or make its key (the vault), so no device receives.
var errNoPush = errors.New("os avisos no aparelho estão indisponíveis neste Praxis: a chave dos avisos não pôde ser lida do cofre; veja o registro do controlador")

// devicesOf is the user of a request that may have devices: a person, not an access key.
func devicesOf(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := ownerOf(r)
	if id == "" {
		problem(w, 400, errors.New("avisos no aparelho são de um usuário: entre com e-mail e senha"))
	}
	return id, id != ""
}

// pushKey: GET /push/key, the public key the browser subscribes with, and what the screen says about
// the notifications (the ceiling, the hour of the summary, the minimal mode).
func (s *Server) pushKey(w http.ResponseWriter, r *http.Request) {
	set := s.loadSettings()
	out := map[string]any{"available": s.Push != nil, "every": int(set.PushInterval() / time.Minute), "morning": set.Morning()}
	if s.Push == nil {
		out["missing"] = errNoPush.Error()
	} else {
		out["key"], out["minimal"] = s.Push.Web.VAPID.PublicKey(), s.Push.Minimal
	}
	respond(w, 200, out)
}

// myDevices: GET /me/devices, the devices of the person.
func (s *Server) myDevices(w http.ResponseWriter, r *http.Request) {
	id, ok := devicesOf(w, r)
	if !ok {
		return
	}
	list, err := notify.Devices(s.Store, id)
	if err != nil {
		problem(w, 500, err)
		return
	}
	out := []deviceView{}
	for _, d := range list {
		out = append(out, viewDevice(d))
	}
	respond(w, 200, out)
}

// addDevice: POST /me/devices, the subscription of this browser ({name, endpoint, keys: {p256dh,
// auth}, old_endpoint}): only an https endpoint of a known push service (notify.ValidateEndpoint).
func (s *Server) addDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := devicesOf(w, r)
	if !ok {
		return
	}
	if s.Push == nil {
		problem(w, 503, errNoPush)
		return
	}
	var in struct {
		Name     string `json:"name"`
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
		Old string `json:"old_endpoint"`
		// ExpirationTime comes with PushSubscription.toJSON(); it is ignored.
		ExpirationTime any `json:"expirationTime"`
	}
	if !decode(w, r, &in) {
		return
	}
	d, err := s.Push.Register(id, in.Name, browserOf(r.UserAgent()), notify.Subscription{Endpoint: in.Endpoint, P256dh: in.Keys.P256dh, Auth: in.Keys.Auth}, in.Old)
	if err != nil {
		problem(w, 400, err)
		return
	}
	respond(w, 201, viewDevice(d))
}

// removeDevice: DELETE /me/devices/{id}, one device of the person.
func (s *Server) removeDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := devicesOf(w, r)
	if !ok {
		return
	}
	if s.Push == nil {
		// Without the key nothing is sent, but the person may still remove what was registered.
		list, _ := notify.Devices(s.Store, id)
		for _, d := range list {
			if d.ID == r.PathValue("id") {
				notify.RemoveDevice(s.Store, s.secrets(), d)
				respond(w, 200, map[string]bool{"ok": true})
				return
			}
		}
		problem(w, 404, notify.ErrNoDevice)
		return
	}
	if err := s.Push.Remove(id, r.PathValue("id")); err != nil {
		status := 500
		if errors.Is(err, notify.ErrNoDevice) {
			status = 404
		}
		problem(w, status, err)
		return
	}
	respond(w, 200, map[string]bool{"ok": true})
}

// testDevice: POST /me/devices/{id}/test, a notification of test to one device of the person; the
// answer says in words whether it reached the push service.
func (s *Server) testDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := devicesOf(w, r)
	if !ok {
		return
	}
	if s.Push == nil {
		problem(w, 503, errNoPush)
		return
	}
	err := s.Push.Test(r.Context(), id, r.PathValue("id"))
	switch {
	case errors.Is(err, notify.ErrNoDevice):
		problem(w, 404, err)
	case err != nil:
		problem(w, 502, fmt.Errorf("o teste não chegou: %w", err))
	default:
		respond(w, 200, map[string]any{"ok": true, "message": "Teste enviado. Se não aparecer em alguns segundos, confira as notificações do sistema do aparelho."})
	}
}

// removeUserDevices: DELETE /users/{id}/devices, the administrator of the users removes the devices
// of a person (a phone lost, a person who left): nothing more is sent to them.
func (s *Server) removeUserDevices(w http.ResponseWriter, r *http.Request) {
	me, id := who(r), r.PathValue("id")
	u, err := s.Store.User(id)
	if err != nil {
		problem(w, 404, errors.New("usuário não encontrado"))
		return
	}
	if !core.Subset(s.Store.Permissions(u.Role), me.Permissions) {
		problem(w, 403, errNotYours)
		return
	}
	n, err := notify.RemoveDevices(s.Store, s.secrets(), id)
	if err != nil {
		problem(w, 500, err)
		return
	}
	s.Store.Event("", "devices_removed", fmt.Sprintf("%s · removeu %d aparelho(s) de %s", me.Name, n, u.Name))
	respond(w, 200, map[string]any{"ok": true, "removed": n})
}

// secrets is the vault as the devices use it; nil without one.
func (s *Server) secrets() notify.SecretStore {
	if s.Vault == nil {
		return nil
	}
	return s.Vault
}

// browserOf names the browser of a User-Agent in words, for the list of devices: "Chrome no
// Android", "Safari no iPhone". Nothing else of it is kept.
func browserOf(ua string) string {
	name := ""
	switch {
	case strings.Contains(ua, "Edg/") || strings.Contains(ua, "EdgA/") || strings.Contains(ua, "EdgiOS/"):
		name = "Edge"
	case strings.Contains(ua, "OPR/"):
		name = "Opera"
	case strings.Contains(ua, "SamsungBrowser/"):
		name = "Samsung Internet"
	case strings.Contains(ua, "Firefox/") || strings.Contains(ua, "FxiOS/"):
		name = "Firefox"
	case strings.Contains(ua, "Chrome/") || strings.Contains(ua, "CriOS/"):
		name = "Chrome"
	case strings.Contains(ua, "Safari/"):
		name = "Safari"
	}
	system := ""
	switch {
	case strings.Contains(ua, "Android"):
		system = "Android"
	case strings.Contains(ua, "iPhone"):
		system = "iPhone"
	case strings.Contains(ua, "iPad"):
		system = "iPad"
	case strings.Contains(ua, "Windows"):
		system = "Windows"
	case strings.Contains(ua, "Macintosh"):
		system = "Mac"
	case strings.Contains(ua, "CrOS"):
		system = "ChromeOS"
	case strings.Contains(ua, "Linux"):
		system = "Linux"
	}
	switch {
	case name != "" && system != "":
		return name + " no " + system
	case name != "":
		return name
	case system != "":
		return "Navegador no " + system
	}
	return "Navegador"
}

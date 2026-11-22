package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"github.com/junsoft/orquestrador-harness/internal/engine"
	"github.com/junsoft/orquestrador-harness/internal/forge"
	"github.com/junsoft/orquestrador-harness/internal/gitops"
	"github.com/junsoft/orquestrador-harness/internal/notify"
	"github.com/junsoft/orquestrador-harness/internal/runner"
	"github.com/junsoft/orquestrador-harness/internal/security"
	"github.com/junsoft/orquestrador-harness/internal/store"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Server struct {
	Store     *store.Store
	Vault     *security.Vault
	Engine    *engine.Engine
	PublicURL string
	Web       http.Handler
	Screens   *runner.ScreenHub // Windows VMs in progress, watchable from the panel; nil: none
	loginMu   sync.Mutex
	attempts  map[string][]time.Time
}
type authKey struct{}

func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
func problem(w http.ResponseWriter, status int, err error) {
	respond(w, status, map[string]string{"error": security.Redact(err.Error())})
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		problem(w, 400, errors.New("JSON inválido ou campos desconhecidos"))
		return false
	}
	if err := d.Decode(&struct{}{}); err != io.EOF {
		problem(w, 400, errors.New("envie apenas um objeto JSON"))
		return false
	}
	return true
}
func who(r *http.Request) store.Token { return r.Context().Value(authKey{}).(store.Token) }
func (s *Server) Handler() http.Handler {
	s.attempts = map[string][]time.Time{}
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { respond(w, 200, map[string]string{"status": "ok"}) })
	m.HandleFunc("POST /api/v1/session", s.login)
	m.Handle("DELETE /api/v1/session", s.auth("", http.HandlerFunc(s.logout)))
	m.Handle("GET /api/v1/me", s.auth("", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { respond(w, 200, who(r)) })))
	m.Handle("GET /api/v1/products", s.auth("", http.HandlerFunc(s.products)))
	m.Handle("POST /api/v1/products", s.auth("admin", http.HandlerFunc(s.saveProduct)))
	m.Handle("PUT /api/v1/products/{id}", s.auth("admin", http.HandlerFunc(s.saveProduct)))
	m.Handle("POST /api/v1/products/{id}/notify/test", s.auth("admin", http.HandlerFunc(s.testNotice)))
	m.Handle("GET /api/v1/agents", s.auth("admin", http.HandlerFunc(s.agents)))
	m.Handle("POST /api/v1/agents", s.auth("admin", http.HandlerFunc(s.saveAgent)))
	m.Handle("PUT /api/v1/agents/{id}", s.auth("admin", http.HandlerFunc(s.saveAgent)))
	m.Handle("GET /api/v1/demands", s.auth("", http.HandlerFunc(s.demands)))
	m.Handle("POST /api/v1/demands", s.auth("write", http.HandlerFunc(s.createDemand)))
	m.Handle("GET /api/v1/demands/{id}", s.auth("", http.HandlerFunc(s.demand)))
	m.Handle("PUT /api/v1/demands/{id}", s.auth("write", http.HandlerFunc(s.editDemand)))
	m.Handle("POST /api/v1/demands/{id}/cycles", s.auth("write", http.HandlerFunc(s.moreCycles)))
	m.Handle("POST /api/v1/demands/{id}/limits", s.auth("write", http.HandlerFunc(s.applyLimits)))
	m.Handle("POST /api/v1/demands/{id}/proposal/approve", s.auth("write", http.HandlerFunc(s.approveProposal)))
	m.Handle("POST /api/v1/demands/{id}/proposal/return", s.auth("write", http.HandlerFunc(s.returnProposal)))
	m.Handle("POST /api/v1/demands/{id}/rule/accept", s.auth("write", http.HandlerFunc(s.acceptRule)))
	m.Handle("POST /api/v1/demands/{id}/rule/convert", s.auth("write", http.HandlerFunc(s.convertRule)))
	m.Handle("GET /api/v1/demands/{id}/attachment", s.auth("", http.HandlerFunc(s.downloadAttachment)))
	m.Handle("PUT /api/v1/demands/{id}/attachment", s.auth("write", http.HandlerFunc(s.replaceAttachment)))
	m.Handle("DELETE /api/v1/demands/{id}/attachment", s.auth("write", http.HandlerFunc(s.removeAttachment)))
	m.Handle("GET /api/v1/limits", s.auth("", http.HandlerFunc(s.limits)))
	m.Handle("GET /api/v1/board", s.auth("", http.HandlerFunc(s.board)))
	m.Handle("GET /api/v1/runs/{id}/artifacts", s.auth("", http.HandlerFunc(s.artifacts)))
	m.Handle("GET /api/v1/runs/{id}/artifacts/{path...}", s.auth("", http.HandlerFunc(s.artifact)))
	m.Handle("GET /api/v1/runs/{id}/activity", s.auth("", http.HandlerFunc(s.activity)))
	m.Handle("GET /api/v1/team", s.auth("", http.HandlerFunc(s.team)))
	m.Handle("GET /api/v1/screens/{id}/frame", s.auth("", http.HandlerFunc(s.screenFrame)))
	m.Handle("POST /api/v1/demands/{id}/{action}", s.auth("write", http.HandlerFunc(s.control)))
	m.Handle("GET /api/v1/tokens", s.auth("admin", http.HandlerFunc(s.tokens)))
	m.Handle("POST /api/v1/tokens", s.auth("admin", http.HandlerFunc(s.createToken)))
	m.Handle("DELETE /api/v1/tokens/{id}", s.auth("admin", http.HandlerFunc(s.deleteToken)))
	m.Handle("GET /api/v1/system", s.auth("admin", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, map[string]any{"harnesses": []string{"claude", "codex"}, "platforms": []string{"linux", "windows"}, "stages": core.AgentStages, "version": "0.1.0", "execution": "docker", "approval": "pull_request_only"})
	})))
	m.Handle("/api/", http.NotFoundHandler())
	m.Handle("/", s.Web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		if r.Method != "GET" && r.Method != "HEAD" && r.Header.Get("Origin") != "" {
			origin, err := url.Parse(r.Header.Get("Origin"))
			allowed := r.Header.Get("Origin") == strings.TrimRight(s.PublicURL, "/")
			if err == nil && origin.Host == r.Host && (origin.Scheme == "http" || origin.Scheme == "https") {
				allowed = true
			}
			if !allowed {
				problem(w, 403, errors.New("origem não autorizada"))
				return
			}
		}
		m.ServeHTTP(w, r)
	})
}
func (s *Server) auth(role string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		value := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		session := false
		if value == "" {
			if c, err := r.Cookie("oh_session"); err == nil {
				value = c.Value
				session = true
			}
		}
		if value == "" {
			problem(w, 401, errors.New("autenticação necessária"))
			return
		}
		t, err := s.Store.Token(security.Hash(value), session)
		if err != nil {
			problem(w, 401, errors.New("acesso expirado ou inválido"))
			return
		}
		if (role == "admin" && t.Role != "admin") || (role == "write" && t.Role == "viewer") {
			problem(w, 403, errors.New("seu acesso não permite esta ação"))
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), authKey{}, t)))
	})
}
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	now := time.Now()
	s.loginMu.Lock()
	recent := []time.Time{}
	for _, t := range s.attempts[ip] {
		if now.Sub(t) < 5*time.Minute {
			recent = append(recent, t)
		}
	}
	if len(recent) >= 10 {
		s.loginMu.Unlock()
		problem(w, 429, errors.New("aguarde alguns minutos antes de tentar novamente"))
		return
	}
	s.attempts[ip] = append(recent, now)
	s.loginMu.Unlock()
	var in struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &in) {
		return
	}
	t, err := s.Store.Token(security.Hash(in.Token), false)
	if err != nil {
		problem(w, 401, errors.New("chave de acesso inválida"))
		return
	}
	s.loginMu.Lock()
	delete(s.attempts, ip)
	s.loginMu.Unlock()
	value := security.Token()
	_, err = s.Store.DB.Exec("INSERT INTO sessions(hash,token_id,expires) VALUES(?,?,?)", security.Hash(value), t.ID, time.Now().Add(12*time.Hour).UTC().Format(time.RFC3339))
	if err != nil {
		problem(w, 500, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "oh_session", Value: value, Path: "/", HttpOnly: true, Secure: strings.HasPrefix(s.PublicURL, "https://"), SameSite: http.SameSiteStrictMode, MaxAge: 43200})
	respond(w, 200, t)
}
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("oh_session"); err == nil {
		s.Store.DB.Exec("DELETE FROM sessions WHERE hash=?", security.Hash(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: "oh_session", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	respond(w, 200, map[string]bool{"ok": true})
}
func (s *Server) products(w http.ResponseWriter, r *http.Request) {
	ps, err := store.List[core.Product](s.Store, "product")
	if err != nil {
		problem(w, 500, err)
		return
	}
	if who(r).Role != "admin" {
		out := []map[string]any{}
		for _, p := range ps {
			if p.Enabled {
				out = append(out, map[string]any{"id": p.ID, "name": p.Name, "description": p.Description, "enabled": p.Enabled})
			}
		}
		respond(w, 200, out)
		return
	}
	respond(w, 200, ps)
}
func (s *Server) saveProduct(w http.ResponseWriter, r *http.Request) {
	var in struct {
		core.Product
		Credential    string            `json:"credential"`
		TestEnvValues map[string]string `json:"test_env_values"` // write-only; see saveTestEnv
		// The webhook for notices is write-only too: empty keeps the current one, remove clears it.
		NotifyWebhook       string `json:"notify_webhook"`
		NotifyWebhookRemove bool   `json:"notify_webhook_remove"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.NotifyWebhook = strings.TrimSpace(in.NotifyWebhook)
	if in.NotifyWebhook != "" {
		err := notify.ValidateGoogleChat(in.NotifyWebhook)
		if err == nil && in.NotifyWebhookRemove {
			err = errors.New("informe um webhook novo ou peça a remoção, não os dois")
		}
		if err != nil {
			problem(w, 400, err)
			return
		}
	}
	p := in.Product
	p.ID = r.PathValue("id")
	p.CredentialID = ""
	p.NotifyWebhookID = ""
	p.CreatedAt = core.Now()
	var old core.Product
	if p.ID != "" {
		if err := s.Store.Get("product", p.ID, &old); err != nil {
			problem(w, 404, errors.New("produto não encontrado"))
			return
		}
		p.CreatedAt = old.CreatedAt
		p.CredentialID = old.CredentialID
		p.NotifyWebhookID = old.NotifyWebhookID
		if p.RepoURL != old.RepoURL {
			problem(w, 400, errors.New("repositório é imutável; cadastre outro produto para trocar a origem"))
			return
		}
	} else {
		p.ID = core.ID()
	}
	for _, err := range []error{core.ValidateProduct(&p), gitops.ValidateRepo(p.RepoURL), gitops.ValidateBranch(p.BaseBranch), gitops.ValidateBranch(p.TargetBranch), forge.Validate(p)} {
		if err != nil {
			problem(w, 400, err)
			return
		}
	}
	if status, err := s.saveTestEnv(&p, old, in.TestEnvValues); err != nil {
		problem(w, status, err)
		return
	}
	if in.Credential != "" {
		id, err := s.Vault.Put(p.CredentialID, in.Credential)
		if err != nil {
			problem(w, 500, err)
			return
		}
		p.CredentialID = id
	}
	if in.NotifyWebhook != "" {
		id, err := s.Vault.Put(p.NotifyWebhookID, in.NotifyWebhook)
		if err != nil {
			problem(w, 500, err)
			return
		}
		p.NotifyWebhookID = id
	} else if in.NotifyWebhookRemove {
		p.NotifyWebhookID = ""
	}
	if err := s.Store.Put("product", p.ID, p); err != nil {
		problem(w, 500, err)
		return
	}
	if old.NotifyWebhookID != "" && p.NotifyWebhookID == "" {
		s.Vault.Delete(old.NotifyWebhookID)
	}
	s.Store.Event("", "product_saved", who(r).Name+" · "+p.Name)
	respond(w, 200, p)
}

// testNotice sends a test message to the webhook the product's notices go to and answers with
// the result; neither the response nor the event carries the URL.
func (s *Server) testNotice(w http.ResponseWriter, r *http.Request) {
	destination, err := s.Engine.TestNotice(r.Context(), r.PathValue("id"), who(r).Name)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		problem(w, 404, errors.New("produto não encontrado"))
	case errors.Is(err, engine.ErrNoWebhook):
		problem(w, 409, err)
	case err != nil:
		problem(w, 502, err)
	default:
		respond(w, 200, map[string]any{"ok": true, "destination": destination})
	}
}
func (s *Server) agents(w http.ResponseWriter, r *http.Request) {
	as, err := store.List[core.Agent](s.Store, "agent")
	if err != nil {
		problem(w, 500, err)
		return
	}
	out := []map[string]any{}
	for _, a := range as {
		var m map[string]any
		json.Unmarshal([]byte(core.JSON(a)), &m)
		m["busy"] = s.Engine.Busy(a.ID)
		out = append(out, m)
	}
	respond(w, 200, out)
}
func (s *Server) saveAgent(w http.ResponseWriter, r *http.Request) {
	var in struct {
		core.Agent
		Credential string `json:"credential"`
	}
	if !decode(w, r, &in) {
		return
	}
	a := in.Agent
	a.ID = r.PathValue("id")
	a.CreatedAt = core.Now()
	a.CredentialID = ""
	a.LastError = ""
	a.CooldownUntil = ""
	existing := a.ID != ""
	if !existing {
		a.ID = core.ID()
	}
	if err := core.ValidateAgent(a); err != nil {
		problem(w, 400, err)
		return
	}
	if in.Credential != "" && a.AuthMode == "codex_auth_json" {
		var data map[string]json.RawMessage
		if json.Unmarshal([]byte(in.Credential), &data) != nil || data["tokens"] == nil {
			problem(w, 400, errors.New("importe o auth.json completo gerado pelo login do Codex; não use o código temporário de dispositivo"))
			return
		}
	}
	status := http.StatusInternalServerError
	err := s.Engine.UpdateAgent(a.ID, func() error {
		if existing {
			var old core.Agent
			if err := s.Store.Get("agent", a.ID, &old); err != nil {
				status = http.StatusNotFound
				return errors.New("agente não encontrado")
			}
			a.CreatedAt = old.CreatedAt
			if a.Harness == old.Harness && a.AuthMode == old.AuthMode {
				a.CredentialID = old.CredentialID
			}
		}
		if in.Credential != "" {
			id, err := s.Vault.Put(a.CredentialID, in.Credential)
			if err != nil {
				return err
			}
			a.CredentialID = id
		}
		if a.Enabled && a.CredentialID == "" {
			status = http.StatusBadRequest
			return errors.New("cadastre uma credencial para ativar o agente")
		}
		return s.Store.Put("agent", a.ID, a)
	})
	if err != nil {
		if errors.Is(err, engine.ErrAgentBusy) {
			status = http.StatusConflict
		}
		problem(w, status, err)
		return
	}
	s.Store.Event("", "agent_saved", who(r).Name+" · "+a.Name)
	respond(w, 200, a)
}
func (s *Server) demands(w http.ResponseWriter, r *http.Request) {
	ds, err := store.List[core.Demand](s.Store, "demand")
	if err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, 200, ds)
}
func (s *Server) createDemand(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProductID    string                `json:"product_id"`
		Title        string                `json:"title"`
		Description  string                `json:"description"`
		Acceptance   string                `json:"acceptance"`
		StageHarness map[core.Stage]string `json:"stage_harness"`
		Paused       bool                  `json:"paused"`   // created on hold: no agent takes it until released
		Priority     bool                  `json:"priority"` // scheduled before demands without priority

		Kind           string `json:"kind"`            // bug or improvement, required
		VisualProposal bool   `json:"visual_proposal"` // improvements only
	}
	// With an attachment the request is multipart: the same JSON in "demand", the zip in "attachment".
	var up *upload
	if multipartRequest(r) {
		var body []byte
		var ok bool
		if up, body, ok = s.receive(w, r, true); !ok {
			return
		}
		defer up.discard()
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	if !decode(w, r, &in) {
		return
	}
	if err := cleanRequest(&in.Title, &in.Description, in.StageHarness); err != nil {
		problem(w, 400, err)
		return
	}
	if err := core.ValidateKind(in.Kind, in.VisualProposal); err != nil {
		problem(w, 400, err)
		return
	}
	var p core.Product
	if err := s.Store.Get("product", in.ProductID, &p); err != nil || !p.Enabled {
		problem(w, 400, errors.New("produto não encontrado ou inativo"))
		return
	}
	d := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Title: in.Title, Description: in.Description, Acceptance: in.Acceptance, StageHarness: routing(p, in.StageHarness), Status: "queued", Stage: core.Analysis, Iteration: 1, CreatedAt: core.Now(), UpdatedAt: core.Now(), RequestedBy: who(r).Name, Feedback: []string{}, Authors: []string{}, Testers: []string{}, Reviewers: []string{}, Priority: in.Priority, Kind: in.Kind, VisualProposal: in.VisualProposal}
	if in.Paused {
		d.Status = "paused"
		d.Error = "Criada em espera; nenhum agente assume até ser liberada."
	}
	key := r.Header.Get("Idempotency-Key")
	if len(key) > 200 {
		problem(w, 400, errors.New("Idempotency-Key excede 200 caracteres"))
		return
	}
	if key != "" {
		key = who(r).ID + ":" + key
	}
	hash := security.Hash(core.JSON(in))
	if up != nil {
		// The zip is in place before the demand exists: no agent can take it without the file.
		hash = security.Hash(core.JSON(in) + "\nattachment " + up.meta.SHA256)
		if err := s.attach(&d, up, who(r).Name); err != nil {
			problem(w, 500, err)
			return
		}
	}
	dir := filepath.Dir(core.AttachmentPath(s.Engine.Root, d))
	d, reused, err := s.Store.CreateDemand(d, key, hash)
	if up != nil && (err != nil || reused) {
		os.RemoveAll(dir) // not created, or an idempotent repetition of an existing demand
	}
	if err != nil {
		if errors.Is(err, store.ErrIdempotency) {
			problem(w, 409, err)
		} else {
			problem(w, 500, err)
		}
		return
	}
	status := 201
	if reused {
		status = 200
	} else {
		message := "Demanda recebida de " + who(r).Name + ", " + kindNames[in.Kind]
		if in.VisualProposal {
			message += " com pedido de proposta visual"
		}
		if in.Paused {
			message += ", em espera"
		}
		if in.Priority {
			message += ", com prioridade"
		}
		if d.Attachment != nil {
			message += fmt.Sprintf(", com anexo %s (%d arquivo(s))", d.Attachment.Name, d.Attachment.Files)
		}
		s.Store.Event(d.ID, "created", message+".")
	}
	respond(w, status, d)
}

// kindNames are the labels of the kinds of demand in events.
var kindNames = map[string]string{core.Bug: "correção (bug)", core.Improvement: "melhoria"}

// cleanRequest trims and validates the fields of a request shared by creation
// and backlog edition.
func cleanRequest(title, description *string, stageHarness map[core.Stage]string) error {
	*title = strings.TrimSpace(*title)
	*description = strings.TrimSpace(*description)
	if *title == "" || *description == "" || len(*title) > 180 || len(*description) > 80000 {
		return errors.New("informe título (até 180 caracteres) e descrição (até 80.000 caracteres)")
	}
	return core.Routing(stageHarness)
}

// routing applies the requested harness per stage over the product defaults.
func routing(p core.Product, requested map[core.Stage]string) map[core.Stage]string {
	out := map[core.Stage]string{}
	for _, st := range core.AgentStages {
		out[st] = p.StageHarness[st]
		if h, ok := requested[st]; ok {
			out[st] = h
		}
	}
	return out
}

// editDemand changes the request while the demand is in the backlog.
func (s *Server) editDemand(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title        string                `json:"title"`
		Description  string                `json:"description"`
		Acceptance   string                `json:"acceptance"`
		StageHarness map[core.Stage]string `json:"stage_harness"`

		Kind           string `json:"kind"`
		VisualProposal bool   `json:"visual_proposal"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := cleanRequest(&in.Title, &in.Description, in.StageHarness); err != nil {
		problem(w, 400, err)
		return
	}
	if err := core.ValidateKind(in.Kind, in.VisualProposal); err != nil {
		problem(w, 400, err)
		return
	}
	d, err := s.Engine.EditBacklog(r.PathValue("id"), who(r).Name, func(d *core.Demand) ([]string, error) {
		changed := []string{}
		if d.Kind != in.Kind {
			d.Kind = in.Kind
			changed = append(changed, "tipo ("+kindNames[in.Kind]+")")
		}
		if d.VisualProposal != in.VisualProposal {
			d.VisualProposal = in.VisualProposal
			changed = append(changed, map[bool]string{true: "proposta visual pedida", false: "proposta visual retirada"}[in.VisualProposal])
		}
		if d.Title != in.Title {
			d.Title = in.Title
			changed = append(changed, "título")
		}
		if d.Description != in.Description {
			d.Description = in.Description
			changed = append(changed, "descrição")
		}
		if d.Acceptance != in.Acceptance {
			d.Acceptance = in.Acceptance
			changed = append(changed, "critérios de aceite")
		}
		// "" and "random" both mean a draw; only a real change is recorded.
		draw := func(m map[core.Stage]string) string {
			out := map[core.Stage]string{}
			for _, st := range core.AgentStages {
				out[st] = m[st]
				if out[st] == "" {
					out[st] = "random"
				}
			}
			return core.JSON(out)
		}
		if next := routing(d.Product, in.StageHarness); draw(next) != draw(d.StageHarness) {
			d.StageHarness = next
			changed = append(changed, "preferência de harness")
		}
		return changed, nil
	})
	if err != nil {
		switch {
		case errors.Is(err, sql.ErrNoRows):
			problem(w, 404, errors.New("demanda não encontrada"))
		case errors.Is(err, engine.ErrNotBacklog):
			problem(w, 409, err)
		default:
			problem(w, 500, err)
		}
		return
	}
	respond(w, 200, d)
}

// moreCycles grants extra rework cycles to a demand stopped by the cycle limit.
func (s *Server) moreCycles(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Additional int `json:"additional"`
	}
	if !decode(w, r, &in) {
		return
	}
	d, err := s.Engine.MoreCycles(r.PathValue("id"), in.Additional, who(r).Name)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			problem(w, 404, errors.New("demanda não encontrada"))
		} else {
			problem(w, 409, err)
		}
		return
	}
	respond(w, 200, d)
}

// approveProposal approves the proposal of an improvement waiting for a human.
func (s *Server) approveProposal(w http.ResponseWriter, r *http.Request) {
	d, err := s.Engine.ApproveProposal(r.PathValue("id"), who(r).Name)
	proposalResult(w, d, err)
}

// returnProposal sends the proposal of an improvement back to the analysis with what was missing.
func (s *Server) returnProposal(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	text, err := core.CleanReturn(in.Text)
	if err != nil {
		problem(w, 400, err)
		return
	}
	d, err := s.Engine.ReturnProposal(r.PathValue("id"), text, who(r).Name)
	proposalResult(w, d, err)
}

// acceptRule accepts the business rule change of a blocked bug; the text is optional.
func (s *Server) acceptRule(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
	}
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	text, err := core.CleanDecisionText(in.Text, false)
	if err != nil {
		problem(w, 400, err)
		return
	}
	d, err := s.Engine.AcceptRule(r.PathValue("id"), text, who(r).Name)
	proposalResult(w, d, err)
}

// convertRule turns a blocked bug into an improvement. keep is required when the block is in
// the review (after development); the text is required.
func (s *Server) convertRule(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Keep *bool  `json:"keep"`
		Text string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	text, err := core.CleanDecisionText(in.Text, true)
	if err != nil {
		problem(w, 400, err)
		return
	}
	d, err := s.Engine.ConvertRule(r.PathValue("id"), in.Keep, text, who(r).Name)
	if errors.Is(err, engine.ErrKeepRequired) {
		problem(w, 400, err)
		return
	}
	proposalResult(w, d, err)
}

func proposalResult(w http.ResponseWriter, d core.Demand, err error) {
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			problem(w, 404, errors.New("demanda não encontrada"))
		} else {
			problem(w, 409, err)
		}
		return
	}
	respond(w, 200, d)
}

// applyLimits brings the time limits of the current product registration to one demand.
func (s *Server) applyLimits(w http.ResponseWriter, r *http.Request) {
	d, err := s.Engine.ApplyLimits(r.PathValue("id"), who(r).Name)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			problem(w, 404, errors.New("demanda não encontrada"))
		} else {
			problem(w, 409, err)
		}
		return
	}
	respond(w, 200, d)
}
func (s *Server) demand(w http.ResponseWriter, r *http.Request) {
	var d core.Demand
	if err := s.Store.Get("demand", r.PathValue("id"), &d); err != nil {
		problem(w, 404, errors.New("demanda não encontrada"))
		return
	}
	runs, err := s.Store.Runs(d.ID)
	if err != nil {
		problem(w, 500, err)
		return
	}
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	events, err := s.Store.Events(d.ID, after)
	if err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, 200, map[string]any{"demand": d, "column": core.Column(d), "runs": runs, "events": events, "screen": s.Screens.ForDemand(d.ID)})
}
func (s *Server) control(w http.ResponseWriter, r *http.Request) {
	if err := s.Engine.Control(r.PathValue("id"), r.PathValue("action"), who(r).Name); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			problem(w, 404, errors.New("demanda não encontrada"))
		} else {
			problem(w, 409, err)
		}
		return
	}
	respond(w, 200, map[string]bool{"ok": true})
}
func (s *Server) tokens(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.DB.Query("SELECT id,name,role,created FROM tokens ORDER BY created DESC")
	if err != nil {
		problem(w, 500, err)
		return
	}
	defer rows.Close()
	out := []store.Token{}
	for rows.Next() {
		var t store.Token
		rows.Scan(&t.ID, &t.Name, &t.Role, &t.Created)
		out = append(out, t)
	}
	respond(w, 200, out)
}
func (s *Server) createToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Role string `json:"role"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Name == "" || !core.Contains([]string{"admin", "requester", "viewer"}, in.Role) {
		problem(w, 400, errors.New("nome e papel válidos são obrigatórios"))
		return
	}
	t := store.Token{ID: core.ID(), Name: in.Name, Role: in.Role, Created: core.Now()}
	value := security.Token()
	_, err := s.Store.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", t.ID, t.Name, security.Hash(value), t.Role, t.Created)
	if err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, 201, map[string]any{"token": value, "access": t})
}
func (s *Server) deleteToken(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == who(r).ID {
		problem(w, 409, errors.New("não revogue o acesso que está usando"))
		return
	}
	_, err := s.Store.DB.Exec("DELETE FROM tokens WHERE id=?", id)
	if err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, 200, map[string]bool{"ok": true})
}

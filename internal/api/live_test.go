package api

import (
	"encoding/json"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"github.com/junsoft/orquestrador-harness/internal/engine"
	"github.com/junsoft/orquestrador-harness/internal/runner"
	"github.com/junsoft/orquestrador-harness/internal/security"
	"github.com/junsoft/orquestrador-harness/internal/store"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func liveFixture(t *testing.T) (*httptest.Server, *store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	v, _ := security.NewVault(s, dir, "")
	for _, role := range []string{"admin", "viewer"} {
		s.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", role, role, security.Hash(role+"-test-token"), role, core.Now())
	}
	a := &Server{Store: s, Vault: v, Engine: engine.New(s, v, nil, nil, nil, dir), Web: http.NotFoundHandler()}
	ts := httptest.NewServer(a.Handler())
	t.Cleanup(func() { ts.Close(); s.Close() })
	return ts, s, dir
}

func writeActivity(t *testing.T, root, runID string, events ...runner.Activity) {
	t.Helper()
	file := runner.ActivityPath(root, runID)
	os.MkdirAll(filepath.Dir(file), 0700)
	var b strings.Builder
	for i, e := range events {
		e.Seq = i + 1
		e.TS = core.Now()
		b.WriteString(core.JSON(e) + "\n")
	}
	if err := os.WriteFile(file, []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
}

type activityResponse struct {
	Status string            `json:"status"`
	Agent  string            `json:"agent"`
	Events []runner.Activity `json:"events"`
	Next   int               `json:"next"`
}

func TestRunActivityIsIncrementalAndReadOnly(t *testing.T) {
	ts, s, root := liveFixture(t)
	s.Put("agent", "a1", core.Agent{ID: "a1", Name: "Claude 1", Harness: "claude"})
	s.Put("run", "r1", core.Run{ID: "r1", DemandID: "d1", AgentID: "a1", Stage: core.Development, Status: "running", StartedAt: core.Now()})
	s.Put("run", "old", core.Run{ID: "old", DemandID: "d1", Stage: core.Analysis, Status: "passed"})
	writeActivity(t, root, "r1",
		runner.Activity{Kind: "info", Title: "Sessão iniciada"},
		runner.Activity{Kind: "command", Title: "go test ./...", State: "started", Ref: "t1"},
		runner.Activity{Kind: "command", Title: "go test ./...", State: "done", Ref: "t1", Detail: "ok"})
	if code, _ := req(t, ts, "GET", "/runs/r1/activity", "", "", nil); code != 401 {
		t.Fatal("activity without authentication", code)
	}
	if code, _ := req(t, ts, "POST", "/runs/r1/activity", "admin", "{}", nil); code != 405 && code != 404 {
		t.Fatal("activity accepts writes", code)
	}
	get := func(path string) activityResponse {
		t.Helper()
		code, body := req(t, ts, "GET", path, "viewer", "", nil)
		if code != 200 {
			t.Fatal(path, code, body)
		}
		var r activityResponse
		json.Unmarshal([]byte(body), &r)
		return r
	}
	all := get("/runs/r1/activity")
	if len(all.Events) != 3 || all.Next != 3 || all.Status != "running" || all.Agent != "Claude 1" || all.Events[2].Detail != "ok" {
		t.Fatalf("%+v", all)
	}
	if more := get("/runs/r1/activity?after=2"); len(more.Events) != 1 || more.Events[0].Seq != 3 || more.Next != 3 {
		t.Fatalf("%+v", more)
	}
	if none := get("/runs/r1/activity?after=3"); len(none.Events) != 0 || none.Next != 3 {
		t.Fatalf("%+v", none)
	}
	if old := get("/runs/old/activity?after=-5"); len(old.Events) != 0 || old.Next != 0 {
		t.Fatalf("run without activity file: %+v", old)
	}
	if code, _ := req(t, ts, "GET", "/runs/missing/activity", "viewer", "", nil); code != 404 {
		t.Fatal(code)
	}
}

func TestTeamShowsWhoIsWorkingWithoutCredentials(t *testing.T) {
	ts, s, root := liveFixture(t)
	product := core.Product{Name: "Livros", CredentialID: "product-secret-ref"}
	s.Put("demand", "d1", core.Demand{ID: "d1", Title: "Cadastro de livros", Product: product, Stage: core.Development, Status: "running"})
	future := time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339)
	for _, a := range []core.Agent{
		{ID: "a4", Name: "Desligado", Harness: "codex", CredentialID: "agent-secret-ref", Roles: core.AgentStages},
		{ID: "a3", Name: "Em pausa", Harness: "codex", Enabled: true, CredentialID: "agent-secret-ref", CooldownUntil: future, LastError: "Limite de uso; pausa de 15 minutos.", Roles: core.AgentStages},
		{ID: "a2", Name: "Livre", Harness: "codex", Enabled: true, CredentialID: "agent-secret-ref", Roles: core.AgentStages},
		{ID: "a1", Name: "Trabalhando", Harness: "claude", Model: "opus", Enabled: true, CredentialID: "agent-secret-ref", Roles: core.AgentStages},
	} {
		s.Put("agent", a.ID, a)
	}
	started := core.Now()
	s.Put("run", "r1", core.Run{ID: "r1", DemandID: "d1", AgentID: "a1", Stage: core.Development, Status: "running", StartedAt: started})
	s.Put("run", "r0", core.Run{ID: "r0", DemandID: "d1", AgentID: "a2", Stage: core.Analysis, Status: "passed", StartedAt: started})
	writeActivity(t, root, "r1",
		runner.Activity{Kind: "info", Title: "Sessão iniciada"},
		runner.Activity{Kind: "file", Op: "edit", State: "done", Title: "src/Livros.Model.pas"})
	code, body := req(t, ts, "GET", "/team", "viewer", "", nil)
	if code != 200 {
		t.Fatal(code, body)
	}
	for _, leak := range []string{"secret-ref", "credential"} {
		if strings.Contains(body, leak) {
			t.Fatal("team view exposes", leak, body)
		}
	}
	var team struct {
		Now    string      `json:"now"`
		Agents []teamAgent `json:"agents"`
		Gates  []teamGate  `json:"gates"`
	}
	if err := json.Unmarshal([]byte(body), &team); err != nil {
		t.Fatal(err)
	}
	states := []string{}
	for _, a := range team.Agents {
		states = append(states, a.Name+":"+a.State)
	}
	if strings.Join(states, ",") != "Trabalhando:working,Livre:idle,Em pausa:paused,Desligado:disabled" {
		t.Fatal(states)
	}
	w := team.Agents[0]
	if w.Demand == nil || w.Demand.Title != "Cadastro de livros" || w.Demand.Product != "Livros" || w.Stage != core.Development || w.RunID != "r1" || w.StartedAt != started || w.Last == nil || w.Last.Title != "src/Livros.Model.pas" || w.Last.Op != "edit" {
		t.Fatalf("%+v %+v", w, w.Last)
	}
	if p := team.Agents[2]; p.CooldownUntil != future || p.Note == "" || p.Demand != nil {
		t.Fatalf("%+v", p)
	}
	if team.Gates == nil || len(team.Gates) != 0 || team.Now == "" {
		t.Fatal(body)
	}
}

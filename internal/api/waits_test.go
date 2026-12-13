package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

// A demand whose every account that could take the stage has no use left waits in the family of
// the waits that resolve by themselves, with the moment the first one comes back, in words.
func TestBoardSaysUntilWhenTheAccountsWait(t *testing.T) {
	ts, s := apiFixture(t)
	p := createProduct(t, ts)
	soon, later := time.Now().Add(90*time.Minute).Truncate(time.Second), time.Now().Add(5*time.Hour).Truncate(time.Second)
	for i, until := range []time.Time{later, soon, later} {
		id := []string{"a1", "a2", "a3"}[i]
		s.Put("agent", id, core.Agent{ID: id, Name: "Conta " + id, Harness: "claude", Enabled: true, CredentialID: "ref", Roles: core.AgentStages, CooldownUntil: until.UTC().Format(time.RFC3339)})
	}
	s.Put("demand", "d1", core.Demand{ID: "d1", ProductID: p.ID, Product: p, Stage: core.Analysis, Status: "waiting_agent", CreatedAt: core.Now(), Error: "Conta A sem cota até 21:46."})
	c := card(getBoard(t, ts, "viewer"), "d1")
	if c.Family != "idle" || c.Attention != nil || c.Wait != core.AccountWait(soon, time.Now()) || c.WaitUntil != soon.UTC().Format(time.RFC3339) {
		t.Fatalf("%+v", c)
	}
	// One account free: the wait is no longer for an account that comes back.
	s.Put("agent", "a2", core.Agent{ID: "a2", Name: "Conta a2", Harness: "claude", Enabled: true, CredentialID: "ref", Roles: core.AgentStages})
	if c = card(getBoard(t, ts, "viewer"), "d1"); c.Wait != "" || c.WaitUntil != "" || c.Family != "idle" {
		t.Fatalf("%+v", c)
	}
	// Every account out of the draw by a refused credential: it stops, and says how to solve it.
	for _, id := range []string{"a1", "a2", "a3"} {
		s.Put("agent", id, core.Agent{ID: id, Name: "Conta " + id, Harness: "claude", Enabled: true, CredentialID: "ref", Roles: core.AgentStages, Quarantine: &core.AgentQuarantine{Reason: "o token OAuth da conta expirou", At: core.Now()}})
	}
	if c = card(getBoard(t, ts, "viewer"), "d1"); c.Family != "fail" || c.Attention == nil || c.Attention.Kind != "no_agent" || !strings.Contains(c.Attention.Reason, "Renove a credencial") || c.Wait != "" {
		t.Fatalf("%+v", c)
	}
}

// stubRunner never reaches a harness: a stage fails before it, which is enough for the scheduler.
type stubRunner struct{}

func (stubRunner) Execute(context.Context, runner.Request) (runner.Result, error) {
	return runner.Result{}, errors.New("sem harness no teste")
}
func (stubRunner) Check(context.Context, core.Demand, string, core.Check, io.Writer) (core.CheckResult, error) {
	return core.CheckResult{}, errors.New("sem verificação no teste")
}
func (stubRunner) Recover(context.Context) error { return nil }

// A stage held by a shared resource at its capacity waits in the family of the waits that resolve by
// themselves, with the resource and how many stages use it, in words.
func TestBoardSaysWhichResourceTheStageWaitsFor(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	v, _ := security.NewVault(s, dir, "")
	s.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", "viewer", "viewer", security.Hash("viewer-test-token"), "viewer", core.Now())
	e := engine.New(s, v, &gitops.Git{Root: dir}, stubRunner{}, nil, dir)
	ts := httptest.NewServer((&Server{Store: s, Vault: v, Engine: e, Web: http.NotFoundHandler()}).Handler())
	t.Cleanup(func() { ts.Close(); s.Close() })
	p := core.Product{ID: "p1", Name: "ERP", Enabled: true, MaxConcurrent: 5, RepoURL: filepath.Join(dir, "sem-repositorio"), BaseBranch: "main", TargetBranch: "main", SharedResources: []core.SharedResource{{Name: "base-homologacao", Capacity: 1}}}
	s.Put("product", p.ID, p)
	secret, _ := v.Put("", "credencial-de-teste")
	for _, id := range []string{"a1", "a2", "a3", "a4"} {
		s.Put("agent", id, core.Agent{ID: id, Name: "Conta " + id, Harness: "claude", Enabled: true, CredentialID: secret, Roles: core.AgentStages})
	}
	first, second := core.Now(), time.Now().Add(time.Second).UTC().Format(time.RFC3339Nano)
	s.Put("demand", "d1", core.Demand{ID: "d1", ProductID: p.ID, Product: p, Stage: core.Development, Status: "queued", Iteration: 1, CreatedAt: first})
	s.Put("demand", "d2", core.Demand{ID: "d2", ProductID: p.ID, Product: p, Stage: core.Testing, Status: "queued", Iteration: 1, CreatedAt: second})
	e.Tick(context.Background())
	// The first stage fails at once (no repository): wait for it to end, so the store is still open.
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		var d core.Demand
		if s.Get("demand", "d1", &d) == nil && d.Status != "running" {
			break
		}
	}
	// The queue runs from the right: testing takes the base first, development waits for it.
	c := card(getBoard(t, ts, "viewer"), "d1")
	if c.Family != "idle" || c.Status != "queued" || c.Wait != "Aguardando a base base-homologacao (1 em uso)" || c.WaitUntil != "" || c.Attention != nil {
		t.Fatalf("%+v", c)
	}
	if other := card(getBoard(t, ts, "viewer"), "d2"); other.Wait != "" {
		t.Fatalf("%+v", other)
	}
	code, body := req(t, ts, "GET", "/team", "viewer", "", nil)
	if code != 200 || !strings.Contains(body, `"resources":[{"name":"base-homologacao","capacity":1,`) {
		t.Fatal(code, body)
	}
}

// A demand failed or paused without activity for the days of the settings is marked; a recent one is not.
func TestBoardMarksOldStops(t *testing.T) {
	ts, s := apiFixture(t)
	p := createProduct(t, ts)
	old := time.Now().Add(-10 * 24 * time.Hour).UTC().Format(time.RFC3339Nano)
	s.Put("demand", "old", core.Demand{ID: "old", ProductID: p.ID, Product: p, Stage: core.Development, Status: "failed", CreatedAt: old, UpdatedAt: old, Error: "falhou"})
	s.Put("demand", "paused", core.Demand{ID: "paused", ProductID: p.ID, Product: p, Stage: core.Development, Status: "paused", CreatedAt: old, UpdatedAt: old})
	s.Put("demand", "recent", core.Demand{ID: "recent", ProductID: p.ID, Product: p, Stage: core.Development, Status: "failed", CreatedAt: old, UpdatedAt: old, Error: "falhou"})
	s.Put("run", "r1", core.Run{ID: "r1", DemandID: "recent", Stage: core.Development, Status: "failed", StartedAt: old, FinishedAt: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)})
	s.Put("demand", "queued", core.Demand{ID: "queued", ProductID: p.ID, Product: p, Stage: core.Development, Status: "queued", CreatedAt: old, UpdatedAt: old})
	b := getBoard(t, ts, "viewer")
	if !card(b, "old").Stale || !card(b, "paused").Stale || card(b, "recent").Stale || card(b, "queued").Stale {
		t.Fatal(card(b, "old").Stale, card(b, "paused").Stale, card(b, "recent").Stale, card(b, "queued").Stale)
	}
	set := core.DefaultSettings
	set.StaleDays = 30
	s.Put(core.SettingsKind, core.SettingsID, set)
	if card(getBoard(t, ts, "viewer"), "old").Stale {
		t.Fatal("the age is the one of the settings")
	}
}

// The team shows an account without use left as a wait and a refused credential with its reason;
// only a person with the permission brings it back, by a new credential or by reactivating it, and
// editing the account without a credential keeps it out of the draw.
func TestTeamAndReactivationOfARefusedAccount(t *testing.T) {
	ts, s := apiFixture(t)
	code, body := req(t, ts, "POST", "/agents", "admin", core.JSON(map[string]any{"name": "Conta A", "harness": "claude", "auth_mode": "claude_oauth", "roles": core.AgentStages, "enabled": true, "credential": "credencial-de-teste-1"}), nil)
	if code != 200 {
		t.Fatal(code, body)
	}
	var a core.Agent
	json.Unmarshal([]byte(body), &a)
	quarantine := &core.AgentQuarantine{Reason: "o token OAuth da conta expirou", At: core.Now(), DemandID: "d1"}
	a.Quarantine, a.LastError = quarantine, "Credencial inválida: o token OAuth da conta expirou."
	s.Put("agent", a.ID, a)
	until := time.Now().Add(2 * time.Hour)
	s.Put("agent", "a2", core.Agent{ID: "a2", Name: "Conta B", Harness: "codex", Enabled: true, CredentialID: "ref", Roles: core.AgentStages, CooldownUntil: until.UTC().Format(time.RFC3339), LastError: "Limite de uso da conta."})
	code, body = req(t, ts, "GET", "/team", "viewer", "", nil)
	var team struct {
		Agents []teamAgent `json:"agents"`
	}
	json.Unmarshal([]byte(body), &team)
	if code != 200 || len(team.Agents) != 2 || team.Agents[0].State != "quarantined" || team.Agents[0].Quarantine == nil || team.Agents[0].Quarantine.Reason != quarantine.Reason || team.Agents[1].State != "paused" || team.Agents[1].Wait != core.NoQuota(until, time.Now()) {
		t.Fatal(code, body)
	}
	if strings.Contains(body, "credencial-de-teste") {
		t.Fatal("team exposes a credential")
	}
	code, body = req(t, ts, "GET", "/agents", "admin", "", nil)
	if code != 200 || !strings.Contains(body, `"wait":"Sem cota até `) || !strings.Contains(body, `"reason":"o token OAuth da conta expirou"`) {
		t.Fatal(code, body)
	}
	// Editing the name keeps the account out of the draw.
	edit := map[string]any{"name": "Conta A renomeada", "harness": "claude", "auth_mode": "claude_oauth", "roles": core.AgentStages, "enabled": true}
	if code, body = req(t, ts, "PUT", "/agents/"+a.ID, "admin", core.JSON(edit), nil); code != 200 {
		t.Fatal(code, body)
	}
	var saved core.Agent
	s.Get("agent", a.ID, &saved)
	if saved.Quarantine == nil || saved.LastError == "" || saved.CredentialID == "" {
		t.Fatalf("%+v", saved)
	}
	// A client cannot take it out by sending none.
	edit["quarantine"] = nil
	req(t, ts, "PUT", "/agents/"+a.ID, "admin", core.JSON(edit), nil)
	if saved = (core.Agent{}); s.Get("agent", a.ID, &saved) == nil && saved.Quarantine == nil {
		t.Fatal("quarantine dropped by an edit")
	}
	// Reactivating: only with the permission, once.
	if code, _ = req(t, ts, "POST", "/agents/"+a.ID+"/reactivate", "viewer", "", nil); code != 403 {
		t.Fatal(code)
	}
	if code, body = req(t, ts, "POST", "/agents/"+a.ID+"/reactivate", "admin", "", nil); code != 200 {
		t.Fatal(code, body)
	}
	if saved = (core.Agent{}); s.Get("agent", a.ID, &saved) == nil && saved.Quarantine != nil || saved.LastError != "" {
		t.Fatalf("%+v", saved)
	}
	if code, _ = req(t, ts, "POST", "/agents/"+a.ID+"/reactivate", "admin", "", nil); code != 409 {
		t.Fatal(code)
	}
	if code, _ = req(t, ts, "POST", "/agents/nao-existe/reactivate", "admin", "", nil); code != 404 {
		t.Fatal(code)
	}
	// A new credential brings it back too.
	saved.Quarantine = quarantine
	s.Put("agent", a.ID, saved)
	edit["credential"] = "credencial-de-teste-2"
	if code, body = req(t, ts, "PUT", "/agents/"+a.ID, "admin", core.JSON(edit), nil); code != 200 || strings.Contains(body, "credencial-de-teste-2") {
		t.Fatal(code, body)
	}
	if saved = (core.Agent{}); s.Get("agent", a.ID, &saved) == nil && saved.Quarantine != nil {
		t.Fatal("a new credential did not bring the account back")
	}
}

// okRunner accepts every run: the provider answered the account.
type okRunner struct{ stubRunner }

func (okRunner) Execute(context.Context, runner.Request) (runner.Result, error) {
	return runner.Result{Report: core.Report{Verdict: "passed", Summary: "ok"}}, nil
}

// A person with the permission asks for the check of the franchise of an account paused for its limit
// of use: the answer is only that it was asked; the lists say that it runs and, after the round that
// makes it, how it ended. Accepted by the provider, the account no longer waits.
func TestQuotaCheckOfAPausedAccount(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	v, _ := security.NewVault(s, dir, "")
	for _, role := range []string{"admin", "viewer"} {
		s.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", role, role, security.Hash(role+"-test-token"), role, core.Now())
	}
	e := engine.New(s, v, &gitops.Git{Root: dir}, okRunner{}, nil, dir)
	ts := httptest.NewServer((&Server{Store: s, Vault: v, Engine: e, Web: http.NotFoundHandler()}).Handler())
	t.Cleanup(func() { ts.Close(); s.Close() })
	secret, _ := v.Put("", "credencial-de-teste")
	until := time.Now().Add(2 * time.Hour)
	s.Put("agent", "a1", core.Agent{ID: "a1", Name: "Conta A", Harness: "claude", AuthMode: "claude_oauth", Enabled: true, CredentialID: secret, Roles: core.AgentStages, CooldownUntil: until.UTC().Format(time.RFC3339), LastError: "Limite de uso da conta."})
	s.Put("agent", "a2", core.Agent{ID: "a2", Name: "Conta B", Harness: "claude", AuthMode: "claude_oauth", Enabled: true, CredentialID: secret, Roles: core.AgentStages})
	// Only with the permission, only an account that exists and waits for its limit of use.
	if code, _ := req(t, ts, "POST", "/agents/a1/quota/check", "viewer", "", nil); code != 403 {
		t.Fatal(code)
	}
	if code, _ := req(t, ts, "POST", "/agents/nao-existe/quota/check", "admin", "", nil); code != 404 {
		t.Fatal(code)
	}
	if code, body := req(t, ts, "POST", "/agents/a2/quota/check", "admin", "", nil); code != 409 || !strings.Contains(body, "não está em espera por limite de uso") {
		t.Fatal(code, body)
	}
	code, body := req(t, ts, "POST", "/agents/a1/quota/check", "admin", "", nil)
	if code != 202 || !strings.Contains(body, `"running":true`) {
		t.Fatal(code, body)
	}
	type listed struct {
		ID         string             `json:"id"`
		State      string             `json:"state"`
		Busy       bool               `json:"busy"`
		Wait       string             `json:"wait"`
		QuotaCheck *engine.QuotaState `json:"quota_check"`
	}
	agent := func(path, role string) listed {
		t.Helper()
		code, body := req(t, ts, "GET", path, role, "", nil)
		list := []listed{}
		if path == "/team" {
			var team struct {
				Agents []listed `json:"agents"`
			}
			json.Unmarshal([]byte(body), &team)
			list = team.Agents
		} else {
			json.Unmarshal([]byte(body), &list)
		}
		for _, a := range list {
			if a.ID == "a1" {
				return a
			}
		}
		t.Fatal(code, body)
		return listed{}
	}
	// Asked: both lists say it runs, the account is held and a second check is refused.
	if a := agent("/agents", "admin"); a.QuotaCheck == nil || !a.QuotaCheck.Running || !a.Busy || a.Wait == "" {
		t.Fatalf("%+v", a)
	}
	if a := agent("/team", "viewer"); a.QuotaCheck == nil || !a.QuotaCheck.Running || a.State != "paused" {
		t.Fatalf("%+v", a)
	}
	if code, _ = req(t, ts, "POST", "/agents/a1/quota/check", "admin", "", nil); code != 409 {
		t.Fatal(code)
	}
	if code, _ = req(t, ts, "PUT", "/agents/a1", "admin", core.JSON(map[string]any{"name": "Conta A", "harness": "claude", "auth_mode": "claude_oauth", "roles": core.AgentStages, "enabled": true}), nil); code != 409 {
		t.Fatal(code)
	}
	// The round makes the check; the provider accepts the account: it no longer waits.
	e.Tick(context.Background())
	var a listed
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if a = agent("/agents", "admin"); a.QuotaCheck != nil && !a.QuotaCheck.Running {
			break
		}
	}
	if a.QuotaCheck == nil || a.QuotaCheck.Running || a.QuotaCheck.Outcome != engine.QuotaBack || !strings.Contains(a.QuotaCheck.Text, "Franquia validada") || a.Wait != "" || a.Busy {
		t.Fatalf("%+v %+v", a, a.QuotaCheck)
	}
	if a = agent("/team", "viewer"); a.State != "idle" || a.QuotaCheck == nil || a.QuotaCheck.Outcome != engine.QuotaBack {
		t.Fatalf("%+v", a)
	}
}

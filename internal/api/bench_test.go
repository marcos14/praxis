package api

import (
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

// The sessions of the roles (decision 89) reach the API as what the panel shows: the role, the
// account, the number of entries and the short id of the conversation, never a path of the bench
// nor a file of the conversation. The reset needs who operates demands, is refused while the demand
// runs and goes on the history with who asked.
func TestRoleSessionsInTheAPIAndTheirReset(t *testing.T) {
	ts, s := apiFixture(t)
	d := benchDemand(t, s)
	code, body := req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	if code != 200 || !strings.Contains(body, `"harness_id":"a1b2c3d4"`) || !strings.Contains(body, `"session":{"role":"dev","mode":"resumed"`) {
		t.Fatal(code, body)
	}
	for _, bad := range []string{"benches", "/session", "session-id", "conversa", "notas"} {
		if strings.Contains(body, bad) {
			t.Fatalf("%q in the demand:\n%s", bad, body)
		}
	}
	if code, _ = req(t, ts, "POST", "/demands/"+d.ID+"/bench/reset", "viewer", "{}", nil); code != 403 {
		t.Fatal(code)
	}
	d.Status = "running"
	s.Put("demand", d.ID, d)
	if code, body = req(t, ts, "POST", "/demands/"+d.ID+"/bench/reset", "admin", "{}", nil); code != 409 || !strings.Contains(body, "em execução") {
		t.Fatal(code, body)
	}
	// Waiting for the account of the role: the board says why and until when.
	until := time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339Nano)
	d.Status = "waiting_agent"
	d.RoleWait = &core.RoleAccountWait{Role: core.RoleDev, AgentID: "a1", Name: "Conta A", Why: "busy", Since: core.Now(), Until: until}
	s.Put("demand", d.ID, d)
	if code, body = req(t, ts, "GET", "/board", "viewer", "", nil); code != 200 || !strings.Contains(body, `"wait_kind":"role_account"`) || !strings.Contains(body, "Aguardando a conta do papel (Conta A, ocupada noutra demanda) até") {
		t.Fatal(code, body)
	}
	if code, body = req(t, ts, "POST", "/demands/"+d.ID+"/bench/reset", "admin", "{}", nil); code != 200 || !strings.Contains(body, `"removed_why":"recomeçada por admin"`) {
		t.Fatal(code, body)
	}
	events, _ := s.Events(d.ID, 0)
	if len(events) != 1 || events[0].Kind != "bench_reset" || events[0].Actor != "admin" || events[0].Via != core.ViaScreen {
		t.Fatalf("%+v", events)
	}
	if code, _ = req(t, ts, "POST", "/demands/"+d.ID+"/bench/reset", "admin", "{}", nil); code != 409 {
		t.Fatal("a demand without sessions was reset again:", code)
	}
	if code, _ = req(t, ts, "POST", "/demands/nao-existe/bench/reset", "admin", "{}", nil); code != 404 {
		t.Fatal(code)
	}
}

func benchDemand(t *testing.T, s *store.Store) core.Demand {
	t.Helper()
	p := core.Product{ID: "p-bench", Name: "Produto", Enabled: true}
	s.Put("product", p.ID, p)
	s.Put("agent", "a1", core.Agent{ID: "a1", Name: "Conta A", Harness: "claude", Enabled: true, CredentialID: "ref", Roles: core.AgentStages})
	s.Put("agent", "a2", core.Agent{ID: "a2", Name: "Conta B", Harness: "claude", Enabled: true, CredentialID: "ref", Roles: core.AgentStages})
	d := core.Demand{ID: "d-bench", Title: "Demanda", Status: "queued", Stage: core.Testing, Iteration: 1, ProductID: p.ID, Product: p,
		Bench: &core.Bench{Roles: map[string]*core.RoleSession{core.RoleDev: {AgentID: "a1", Harness: "claude", Number: 1, Entries: 2, HarnessID: "a1b2c3d4", LastRunID: "r-dev", LastStage: core.Development}}}}
	if err := s.Put("demand", d.ID, d); err != nil {
		t.Fatal(err)
	}
	s.Put("run", "r-dev", core.Run{ID: "r-dev", DemandID: d.ID, Stage: core.Development, Status: "passed", StartedAt: core.Now(),
		Session: &core.RunSession{Role: core.RoleDev, Mode: core.SessionResumed, Number: 1, Entry: 2, HarnessID: "a1b2c3d4", ContextTokens: 1200, Bench: core.BenchWarm, BenchReason: core.BenchRestored}})
	return d
}

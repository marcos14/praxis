package core

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Whether the entry of a role resumes its conversation, and why not.
func TestSessionPlan(t *testing.T) {
	a := Agent{ID: "a1", Harness: "claude"}
	rs := &RoleSession{AgentID: "a1", Harness: "claude", Number: 1, Entries: 3, Bytes: 1 << 20}
	cases := []struct {
		name    string
		rs      *RoleSession
		removed bool
		agent   Agent
		kept    bool
		resume  bool
		reason  string
	}{
		{"first", nil, false, a, false, false, SessionFirst},
		{"removed", nil, true, a, false, false, SessionRemoved},
		{"same account", rs, false, a, true, true, ""},
		{"another account", rs, false, Agent{ID: "a2", Harness: "claude"}, true, false, SessionAccount},
		{"another harness", rs, false, Agent{ID: "a2", Harness: "codex"}, true, false, SessionHarness},
		{"same account, harness changed", rs, false, Agent{ID: "a1", Harness: "codex"}, true, false, SessionHarness},
		{"entries", &RoleSession{AgentID: "a1", Harness: "claude", Entries: 8}, false, a, true, false, SessionCeilingEntries},
		{"size", &RoleSession{AgentID: "a1", Harness: "claude", Entries: 2, Bytes: 64 << 20}, false, a, true, false, SessionCeilingSize},
		{"lost", rs, false, a, false, false, SessionLost},
	}
	for _, c := range cases {
		resume, reason := SessionPlan(c.rs, c.removed, c.agent, 8, 64<<20, c.kept)
		if resume != c.resume || reason != c.reason {
			t.Errorf("%s: %v %q", c.name, resume, reason)
		}
	}
}

// The settings of the sessions per role: on by default, with the defaults, and validated.
func TestBenchSettings(t *testing.T) {
	var s Settings
	if !s.RoleSessionsOn() || s.SessionEntries() != 8 || s.SessionBytes() != 64<<20 || s.RoleAccountWait() != 15*time.Minute || s.BenchBytes() != 20<<30 || s.BenchIdle() != 7*24*time.Hour {
		t.Fatal(s)
	}
	s.RoleSessions = "off"
	if s.RoleSessionsOn() || s.validBench() != nil {
		t.Fatal("off")
	}
	for _, bad := range []Settings{{RoleSessions: "talvez"}, {SessionMaxEntries: 101}, {SessionMaxMB: -1}, {RoleAccountWaitMinutes: 241}, {BenchMaxGB: 1001}, {BenchIdleDays: 91}} {
		if bad.validBench() == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

// Records from before the phase load as before: no bench, no session, no wait.
func TestOldRecordsLoadWithoutBench(t *testing.T) {
	var d Demand
	if err := json.Unmarshal([]byte(`{"id":"d1","status":"queued","stage":"testing","iteration":2,"authors":["a1"]}`), &d); err != nil || d.Bench != nil || d.RoleWait != nil {
		t.Fatal(err, d.Bench, d.RoleWait)
	}
	var r Run
	if err := json.Unmarshal([]byte(`{"id":"r1","stage":"testing","status":"passed","agent_id":"a1"}`), &r); err != nil || r.Session != nil {
		t.Fatal(err, r.Session)
	}
	b, _ := json.Marshal(d)
	var back map[string]any
	json.Unmarshal(b, &back)
	if _, ok := back["bench"]; ok {
		t.Fatal("an old demand gained a bench field")
	}
}

func TestRoleAccountWaitText(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	w := RoleAccountWait{Name: "Conta A", Why: "busy", Until: now.Add(15 * time.Minute).Format(time.RFC3339Nano)}
	if got := RoleAccountWaitText(w, now); got == "" || !strings.Contains(got, "Conta A") || !strings.Contains(got, "ocupada noutra demanda") {
		t.Fatal(got)
	}
	w.Why = "cooldown"
	if got := RoleAccountWaitText(w, now); !strings.Contains(got, "sem cota por pouco tempo") {
		t.Fatal(got)
	}
}

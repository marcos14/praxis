package api

import (
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The stops that already waited when the coordinator was turned on: the screen says how many, and
// a person with the permission sends them to the analysis, once, in their name.
func TestAskingForTheStopsThatAlreadyWaited(t *testing.T) {
	ts, s := apiFixture(t)
	p := core.Product{ID: core.ID(), Name: "Produto A", RepoURL: "https://git.exemplo.test/a.git", BaseBranch: "main", TargetBranch: "main", MaxIterations: 3, StageTimeoutMinutes: 120, Enabled: true}
	s.Put("product", p.ID, p)
	d := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Title: "Exportar vendas", Status: "failed", Stage: core.Development, Iteration: 1, Error: "limite de tempo da etapa esgotado (60 min)", CreatedAt: core.Now()}
	s.Put("demand", d.ID, d)
	if _, err := s.EventID(d.ID, "error", d.Error); err != nil {
		t.Fatal(err)
	}
	s.Put("agent", "conta-c", core.Agent{ID: "conta-c", Name: "Conta C", Harness: "claude", Roles: []core.Stage{core.Coordination}, Enabled: true, CredentialID: "c1"})

	// Off: the stop is counted, and asking answers why nothing went.
	if _, body := req(t, ts, "GET", "/coordinator", "admin", "", nil); !strings.Contains(body, `"waiting":1`) {
		t.Fatal(body)
	}
	if code, body := req(t, ts, "POST", "/coordinator/waiting", "admin", "{}", nil); code != 409 || !strings.Contains(body, "o coordenador está desligado") {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"shadow"}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "POST", "/coordinator/waiting", "admin", "{}", nil); code != 200 || !strings.Contains(body, `"queued":1`) || !strings.Contains(body, `"left":0`) {
		t.Fatal(code, body)
	}
	list, err := s.Coordinations(d.ID)
	if err != nil || len(list) != 1 || !list[0].Waited || list[0].AskedBy == "" || list[0].Status != core.CoordQueued {
		t.Fatalf("%+v %v", list, err)
	}
	// Asked: it no longer waits, the tab shows it in preparation, and a second click adds nothing.
	_, body := req(t, ts, "GET", "/coordinator", "admin", "", nil)
	if !strings.Contains(body, `"waiting":0`) || !strings.Contains(body, "Diagnóstico em preparo") {
		t.Fatal(body)
	}
	if code, body := req(t, ts, "POST", "/coordinator/waiting", "admin", "{}", nil); code != 200 || !strings.Contains(body, `"queued":0`) {
		t.Fatal(code, body)
	}
	if list, _ := s.Coordinations(d.ID); len(list) != 1 {
		t.Fatalf("%+v", list)
	}
}

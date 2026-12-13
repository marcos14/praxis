package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
)

func TestIncidentStateRequiresPermissionAndFreshRevision(t *testing.T) {
	ts, s := apiFixture(t)
	p := core.Product{ID: core.ID(), Name: "Produto"}
	d := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Status: "failed", Stage: core.Testing}
	s.Put("product", p.ID, p)
	s.Put("demand", d.ID, d)
	it := core.RecurringCause{ID: core.ID(), ProductID: p.ID, Status: core.RecurringOpen, Demands: []string{d.ID}}
	s.Put(core.RecurringKind, it.ID, it)
	path := "/registry/recurring/" + it.ID + "/state"
	body := `{"revision":0,"status":"fixing","reason":"Correção iniciada"}`
	if code, response := req(t, ts, "POST", path, "viewer", body, nil); code != 403 {
		t.Fatal(code, response)
	}
	if code, response := req(t, ts, "POST", path, "admin", `{"revision":0,"status":"resolved","reason":"Pronto"}`, nil); code != 400 {
		t.Fatal("human text cannot resolve", code, response)
	}
	if code, response := req(t, ts, "POST", path, "admin", body, nil); code != 200 || !strings.Contains(response, "Nenhuma execução") {
		t.Fatal(code, response)
	}
	if code, response := req(t, ts, "POST", path, "admin", body, nil); code != 409 {
		t.Fatal("stale declaration accepted", code, response)
	} else if !strings.Contains(response, `"incident":`) || !strings.Contains(response, `"revision":1`) || !strings.Contains(response, `"status":"fixing"`) {
		t.Fatal("conflict omitted the current incident", response)
	}
	if code, response := req(t, ts, "POST", path, "admin", `{"revision":1,"status":"recovering","reason":"Verificar","demand_id":"`+d.ID+`","role":"candidate"}`, nil); code != 400 || !strings.Contains(response, "identidade") {
		t.Fatal("legacy recovery accepted", code, response)
	}
	var saved core.RecurringCause
	s.Get(core.RecurringKind, it.ID, &saved)
	if saved.Status != core.RecurringFixing || saved.Revision != 1 || len(saved.History) != 1 || saved.History[0].By != "admin" || saved.Recovery != nil {
		t.Fatalf("unexpected incident: %+v", saved)
	}
	var unchanged core.Demand
	s.Get("demand", d.ID, &unchanged)
	runs, _ := s.Runs(d.ID)
	if unchanged.Status != d.Status || unchanged.Stage != d.Stage || len(runs) != 0 {
		t.Fatal("declaration changed demand or started an execution", unchanged, runs)
	}
}

func TestIncidentsDemandShowsAllComponentsAndSafeEvidence(t *testing.T) {
	var e *engine.Engine
	ts, s := apiFixtureWith(t, func(x *engine.Engine) { e = x })
	p := core.Product{ID: core.ID(), Name: "Produto", SetupCommand: "private-setup-command", CredentialID: "private-vault-id", TestEnvID: "private-env-id"}
	d := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Title: "Demanda com duas causas", Status: "failed", Stage: core.Testing}
	s.Put("product", p.ID, p)
	s.Put("demand", d.ID, d)
	stop, _ := s.EventID(d.ID, "error", "Falhas de verificação")
	run := core.Run{ID: core.ID(), DemandID: d.ID, Stage: core.Testing, StartedAt: core.Now(), FinishedAt: core.Now()}
	s.Put("run", run.ID, run)
	root := filepath.Join(e.Root, "runs", run.ID, "output")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "cases.json"), []byte(`{"complete":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	components := []core.CauseComponent{
		{ID: "component-a", ProductID: p.ID, Class: "timeout", Check: "Navegação", Groupable: true, IdentityState: "observed", Resources: []string{"base-teste"}, Environment: &core.ObservationEnvironment{EnvironmentVersion: "ambiente-v2"}, Evidence: core.IncidentEvidence{RunID: run.ID, At: run.FinishedAt, Check: "Navegação", Artifacts: []string{"cases.json", "../private.txt", "missing.json"}, Truncated: true}},
		{ID: "component-b", ProductID: p.ID, Class: "case_failure", Check: "Navegação", CaseID: "caso-b", Groupable: true, IdentityState: "observed"},
	}
	stopComponents := append(append([]core.CauseComponent{}, components...), core.CauseComponent{ID: "not-recurring-yet", Class: "infrastructure"})
	s.Put(core.LedgerKind, d.ID, core.CauseLedger{DemandID: d.ID, Stops: []core.LedgerStop{{EventID: stop, Kind: "error", At: core.Now(), Print: core.StopPrint{Hash: "whole-stop"}, ComponentVersion: core.IncidentContract, Components: stopComponents, ComponentsTotal: 3}}})
	for n, component := range components {
		it := core.RecurringCause{ID: core.ID(), Version: core.IncidentContract, Revision: 2, ProductID: p.ID, Text: component.Check, Component: &component, Demands: []string{d.ID}, Stops: []core.RecurringStop{{DemandID: d.ID, EventID: stop}}, Status: core.RecurringOpen, CreatedAt: core.Now(), FirstAt: core.Now(), LastAt: core.Now()}
		if n == 1 {
			// An old ended incident still belongs to this stop; the recent list
			// must not hide it from the demand's complete incident collection.
			it.Status, it.ClosedAt = core.RecurringClosed, "2020-01-01T00:00:00Z"
		}
		s.Put(core.RecurringKind, it.ID, it)
	}
	legacy := core.RecurringCause{ID: core.ID(), ProductID: p.ID, Print: "whole-stop", Status: core.RecurringResolved, ResolvedAt: core.Now(), Question: &core.RecurringQuestion{Text: "Resposta antiga exclusiva"}}
	s.Put(core.RecurringKind, legacy.ID, legacy)
	code, body := req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	var page struct {
		Items    []recurringView `json:"recurrings"`
		Singular *recurringView  `json:"recurring"`
		Coverage struct {
			Unshared int `json:"unshared_components"`
			Total    int `json:"components_total"`
		} `json:"recurring_coverage"`
	}
	if err := json.Unmarshal([]byte(body), &page); code != 200 || err != nil || len(page.Items) != 2 || page.Singular != nil || page.Coverage.Unshared != 1 || page.Coverage.Total != 3 {
		t.Fatal(code, err, body)
	}
	encoded := core.JSON(page.Items)
	for _, private := range []string{"private-setup-command", "private-vault-id", "private-env-id", "../private.txt", "missing.json", "Resposta antiga exclusiva"} {
		if strings.Contains(encoded, private) {
			t.Fatal("private or unrelated content in incident view", private, encoded)
		}
	}
	for _, it := range page.Items {
		if it.CanUpdate || it.Legacy || it.RecoveryLabel == "" {
			t.Fatalf("incorrect viewer projection: %+v", it)
		}
		if it.Component.Class == "timeout" {
			ev := it.Component.Evidence
			if ev == nil || !ev.Truncated || len(ev.Artifacts) != 1 || ev.Artifacts[0].URL != "/api/v1/runs/"+run.ID+"/artifacts/cases.json" {
				t.Fatalf("evidence not safely projected: %+v", ev)
			}
			if code, _ := req(t, ts, "GET", "/runs/"+run.ID+"/artifacts/cases.json", "", "", nil); code != 401 {
				t.Fatal("evidence unauthenticated", code)
			}
		}
	}
	code, body = req(t, ts, "GET", "/coordinator", "admin", "", nil)
	if code != 200 || !strings.Contains(body, "Histórico: cadastro alterado; recuperação não comprovada") || !strings.Contains(body, `"can_update":true`) {
		t.Fatal(code, body)
	}
}

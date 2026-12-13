package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The attempts per cause and the escalation routes of a product go in and out through the product
// routes; a client that does not send them (no escalation) keeps the saved ones; a product saved
// without them has 3 attempts and no route.
func TestProductEscalationFields(t *testing.T) {
	ts, _ := apiFixture(t)
	save := func(method, path string, fields map[string]any) (int, core.Product, string) {
		t.Helper()
		code, out := req(t, ts, method, path, "admin", productWith(t, fields), nil)
		var p core.Product
		json.Unmarshal([]byte(out), &p)
		return code, p, out
	}
	if code, p, out := save("POST", "/products", map[string]any{"name": "Antes"}); code != 200 || p.AttemptsPerCause != 3 || p.Routes != nil {
		t.Fatal(code, out)
	}
	route := map[string]any{"development": []any{map[string]any{"harness": "claude"}, map[string]any{"harness": "codex", "model": "gpt-5"}}}
	code, p, out := save("POST", "/products", map[string]any{"name": "Com rota", "escalation": true, "attempts_per_cause": 4, "routes": route})
	if code != 200 || p.AttemptsPerCause != 4 || len(p.Routes[core.Development]) != 2 || p.Routes[core.Development][1].Model != "gpt-5" {
		t.Fatal(code, out)
	}
	if code, kept, out := save("PUT", "/products/"+p.ID, map[string]any{"name": "Com rota", "attempts_per_cause": 2}); code != 200 || kept.AttemptsPerCause != 4 || len(kept.Routes[core.Development]) != 2 {
		t.Fatal(code, out)
	}
	for name, fields := range map[string]map[string]any{
		"attempts out of range": {"escalation": true, "attempts_per_cause": 7},
		"route of testing":      {"escalation": true, "routes": map[string]any{"testing": []any{map[string]any{"harness": "claude"}}}},
		"unknown harness":       {"escalation": true, "routes": map[string]any{"analysis": []any{map[string]any{"harness": "gemini"}}}},
	} {
		fields["name"] = "Com rota"
		if code, _, out := save("PUT", "/products/"+p.ID, fields); code != 400 {
			t.Fatal(name, code, out)
		}
	}
	if code, cleared, out := save("PUT", "/products/"+p.ID, map[string]any{"name": "Com rota", "escalation": true, "attempts_per_cause": 5, "routes": map[string]any{}}); code != 200 || cleared.AttemptsPerCause != 5 || cleared.Routes != nil {
		t.Fatal(code, out)
	}
	// The forms read the strategies, the fields of a template and the bounds.
	code, out = req(t, ts, "GET", "/system", "viewer", "", nil)
	for _, want := range []string{`"id":"only_demand_tests"`, `"field":"{verificacao}"`, `"attempts":{"default":3,"max":5,"min":2}`, `"route_stages":["analysis","development"]`} {
		if code != 200 || !strings.Contains(out, want) {
			t.Fatal(want, code, out)
		}
	}
}

// The page of a stopped demand shows the route of its stage and what a change of route would do; the
// route of reading changes it under demands.decide, and says why when there is no next rung.
func TestDemandRouteViewAndNextRoute(t *testing.T) {
	ts, s := apiFixture(t)
	p := core.Product{ID: core.ID(), Name: "P", AttemptsPerCause: 3, Routes: map[core.Stage][]core.RouteRung{core.Development: {{Harness: "claude"}, {Harness: "codex", Model: "gpt-5"}}}}
	s.Put("product", p.ID, p)
	d := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Title: "D", Status: "failed", Stage: core.Development, Error: "limite de tempo da etapa esgotado (5 min)", StageHarness: map[core.Stage]string{}, CreatedAt: core.Now()}
	s.Put("demand", d.ID, d)
	a := core.Agent{ID: "conta-x", Name: "Conta X", Harness: "codex", Enabled: true, CredentialID: "c", Roles: []core.Stage{core.Development}}
	s.Put("agent", a.ID, a)
	code, out := req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	if code != 200 || !strings.Contains(out, `"routes":[{"stage":"development"`) || !strings.Contains(out, `"rungs":["claude · modelo da conta","codex · gpt-5"]`) || !strings.Contains(out, `"next":"degrau 2 (codex · gpt-5)"`) || !strings.Contains(out, `"possible":true`) {
		t.Fatal(code, out)
	}
	if code, _ := req(t, ts, "POST", "/demands/"+d.ID+"/next-route", "viewer", `{"text":""}`, nil); code != 403 {
		t.Fatal(code)
	}
	if code, out := req(t, ts, "POST", "/demands/"+d.ID+"/next-route", "admin", `{"text":"x","strategy":"try_harder"}`, nil); code != 400 || !strings.Contains(out, "fora da lista") {
		t.Fatal(code, out)
	}
	code, out = req(t, ts, "POST", "/demands/"+d.ID+"/next-route", "admin", `{"text":"Tente pelo cálculo.","strategy":"change_approach"}`, nil)
	var got core.Demand
	json.Unmarshal([]byte(out), &got)
	if code != 200 || got.Status != "queued" || got.RouteRung[core.Development] != 2 || got.StageModel[core.Development] != "gpt-5" {
		t.Fatal(code, out)
	}
	got.Status = "failed"
	s.Put("demand", got.ID, got)
	if code, out := req(t, ts, "POST", "/demands/"+d.ID+"/next-route", "admin", `{}`, nil); code != 409 || !strings.Contains(out, "não há próximo degrau") {
		t.Fatal(code, out)
	}
	if code, out := req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil); code != 200 || !strings.Contains(out, `"in_force":2`) || !strings.Contains(out, `"why":"a rota de escalonamento da etapa de desenvolvimento já foi toda usada`) {
		t.Fatal(code, out)
	} else if strings.Contains(out, `"possible":true`) || strings.Contains(out, `"next":"degrau`) {
		// A route used up offers no change: only why, in words.
		t.Fatal("rota esgotada oferecida como possível", out)
	}
}

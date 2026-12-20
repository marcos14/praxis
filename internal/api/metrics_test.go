package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
)

// flowData stores a demand of product p1 that went through development, testing, development
// and testing again, with one round lost; and a demand of another product.
func flowData(t *testing.T, put func(kind, id string, v any) error) core.Demand {
	t.Helper()
	now := time.Now().UTC()
	stamp := func(hours int) string { return now.Add(time.Duration(hours) * time.Hour).Format(time.RFC3339Nano) }
	d := core.Demand{ID: "d-flow", Title: "Título sigiloso da demanda", Kind: core.Bug, ProductID: "p1", Product: core.Product{ID: "p1", Name: "Produto", MaxIterations: 3}, Stage: core.Testing, Status: "queued", Iteration: 2, CreatedAt: stamp(-10), StartedAt: stamp(-10)}
	other := core.Demand{ID: "d-other", Title: "Outra", Kind: core.Bug, ProductID: "p2", Product: core.Product{ID: "p2", Name: "Outro"}, Stage: core.Analysis, Status: "queued", CreatedAt: stamp(-10)}
	report := &core.Report{Verdict: "passed", Summary: "ok"}
	runs := []core.Run{
		{ID: "r1", DemandID: d.ID, Stage: core.Development, AgentID: "a1", Status: "passed", Report: report, StartedAt: stamp(-9), FinishedAt: stamp(-8)},
		{ID: "r2", DemandID: d.ID, Stage: core.Testing, AgentID: "a2", Status: "changes_requested", Report: report, StartedAt: stamp(-7), FinishedAt: stamp(-6)},
		{ID: "r3", DemandID: d.ID, Stage: core.Development, AgentID: "a1", Status: "passed", Report: report, StartedAt: stamp(-5), FinishedAt: stamp(-4)},
		{ID: "r4", DemandID: d.ID, Stage: core.Testing, AgentID: "a2", Status: "failed", Error: "falha com segredo-da-rodada-XYZ no texto", StartedAt: stamp(-3), FinishedAt: stamp(-2)},
		{ID: "r5", DemandID: other.ID, Stage: core.Analysis, AgentID: "a1", Status: "passed", Report: report, StartedAt: stamp(-3), FinishedAt: stamp(-2)},
	}
	for _, x := range []core.Demand{d, other} {
		if err := put("demand", x.ID, x); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range runs {
		if err := put("run", r.ID, r); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

type flowAnswer struct {
	From    string             `json:"from"`
	To      string             `json:"to"`
	Product string             `json:"product"`
	Zone    string             `json:"zone"`
	Total   engine.FlowFigures `json:"total"`
	Classes []core.LostClass   `json:"classes"`
	Passes  map[core.Stage]engine.FlowPasses
}

// GET /metrics/flow (decision 88): read by anyone who reads the board, the period in days of the
// zone of the installation, only numbers and the names of the classes.
func TestFlowMetricsRoute(t *testing.T) {
	ts, s := apiFixture(t)
	flowData(t, s.Put)
	if code, _ := req(t, ts, "GET", "/metrics/flow", "", "", nil); code != 401 {
		t.Fatal(code)
	}
	code, body := req(t, ts, "GET", "/metrics/flow?product=p1", "viewer", "", nil)
	if code != 200 {
		t.Fatal(code, body)
	}
	for _, leak := range []string{"segredo", "sigiloso", "d-flow", "d-other", "\"r4\"", "Produto"} {
		if strings.Contains(body, leak) {
			t.Fatalf("%s in the answer: %s", leak, body)
		}
	}
	var a flowAnswer
	if err := json.Unmarshal([]byte(body), &a); err != nil {
		t.Fatal(err)
	}
	today := time.Now().In(core.Zone()).Format("2006-01-02")
	if a.To != today || a.From != time.Now().In(core.Zone()).AddDate(0, 0, -6).Format("2006-01-02") || a.Product != "p1" || a.Zone == "" || len(a.Classes) != len(core.LostClasses) {
		t.Fatalf("%+v", a)
	}
	if a.Total.Finished != 4 || a.Total.Functional != 3 || *a.Total.FunctionalRate != 0.75 || a.Total.Lost[core.LostOther].Runs != 1 || a.Passes[core.Testing].Max != 2 {
		t.Fatalf("%+v", a.Total)
	}
	// A product without demands and a period without runs answer zeros, without a rate.
	for _, query := range []string{"?product=sem-demandas", "?from=2020-01-01&to=2020-01-31"} {
		code, body = req(t, ts, "GET", "/metrics/flow"+query, "viewer", "", nil)
		a = flowAnswer{}
		if json.Unmarshal([]byte(body), &a); code != 200 || a.Total.Finished != 0 || a.Total.FunctionalRate != nil {
			t.Fatal(query, code, body)
		}
	}
	for _, query := range []string{"?from=20-12-2026", "?from=2026-12-10&to=2026-12-01", "?from=2024-01-01&to=2026-01-01"} {
		if code, body = req(t, ts, "GET", "/metrics/flow"+query, "viewer", "", nil); code != 400 {
			t.Fatal(query, code, body)
		}
	}
}

// The passes of a demand (decision 88) are counted by the server: on each stage of its card and
// on its page.
func TestBoardAndDemandShowThePasses(t *testing.T) {
	ts, s := apiFixture(t)
	d := flowData(t, s.Put)
	c := card(getBoard(t, ts, "viewer"), d.ID)
	entries := map[core.Stage]int{}
	for _, step := range c.Steps {
		entries[step.Stage] = step.Entries
	}
	if entries[core.Development] != 2 || entries[core.Testing] != 2 || len(entries) != 2 {
		t.Fatalf("%+v", c.Steps)
	}
	code, body := req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	var view struct {
		Passes map[core.Stage]int `json:"passes"`
	}
	if json.Unmarshal([]byte(body), &view); code != 200 || view.Passes[core.Development] != 2 || view.Passes[core.Testing] != 2 || view.Passes[core.Analysis] != 0 {
		t.Fatal(code, body)
	}
}

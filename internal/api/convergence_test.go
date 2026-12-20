package api

import (
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The rule of what returns a demand (decision 92) in the API: the switch is kept by a save that does
// not carry it, and the page of the demand receives the criteria with their IDs and the findings by
// what they do to the demand.
func TestConvergenceInTheAPI(t *testing.T) {
	ts, s := apiFixture(t)
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10,"convergence":"off"}`, nil); code != 200 || !strings.Contains(body, `"convergence":"off"`) {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10}`, nil); code != 200 || !strings.Contains(body, `"convergence":"off"`) {
		t.Fatal("a save without the switch changed it:", code, body)
	}
	if code, _ := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10,"convergence":"talvez"}`, nil); code != 400 {
		t.Fatal(code)
	}
	d := benchDemand(t, s)
	d.Acceptance = "- A baixa é recusada.\n- O saldo não muda."
	d.FindingsLedger = []core.Finding{
		{ID: "QA-01", Title: "Baixa aceita", Kind: "defect", State: "open", Basis: core.BasisCriterion, CriterionID: "CA1"},
		{ID: "QA-02", Title: "NaN", Kind: "observation", State: "open", Demoted: core.DemotedNoBasis, DemotedNote: "sem base"},
		{ID: "QA-03", Title: "Alfabeto raro", Kind: "observation", State: "open", Demoted: core.DemotedOutsideUsage},
	}
	s.Put("demand", d.ID, d)
	code, body := req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	for _, want := range []string{`"criteria":[{"id":"CA1","source":"request","text":"A baixa é recusada."}`, `"blocking":[{"id":"QA-01","title":"Baixa aceita","ground":"viola o critério CA1: “A baixa é recusada.”"}]`, `"observations":[{"id":"QA-02","title":"NaN","note":"sem base"}]`, `"outside":[{"id":"QA-03"`} {
		if code != 200 || !strings.Contains(body, want) {
			t.Fatalf("without %s: %d %s", want, code, body)
		}
	}
}

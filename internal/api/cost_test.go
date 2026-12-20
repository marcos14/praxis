package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The switches of decisions 97 and 98, the ceiling of the product, and a person extending the ceiling
// with hours through the route of more cycles.
func TestCostCeilingAndArbitrationInTheAPI(t *testing.T) {
	ts, s := apiFixture(t)
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10,"cost_ceiling":"off","arbitration":"off"}`, nil); code != 200 || !strings.Contains(body, `"cost_ceiling":"off"`) || !strings.Contains(body, `"arbitration":"off"`) {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10}`, nil); code != 200 || !strings.Contains(body, `"cost_ceiling":"off"`) || !strings.Contains(body, `"arbitration":"off"`) {
		t.Fatal("a save without the switches changed them:", code, body)
	}
	for _, bad := range []string{`"cost_ceiling":"talvez"`, `"arbitration":"talvez"`} {
		if code, _ := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10,`+bad+`}`, nil); code != 400 {
			t.Fatal(bad, code)
		}
	}
	req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10,"cost_ceiling":"on","arbitration":"on"}`, nil)

	p := createProduct(t, ts)
	_, body := req(t, ts, "POST", "/demands", "requester", core.JSON(map[string]any{"product_id": p.ID, "kind": "bug", "ref": core.ID(), "title": "T", "description": "D"}), nil)
	var d core.Demand
	json.Unmarshal([]byte(body), &d)
	var stored core.Demand
	s.Get("demand", d.ID, &stored)
	// Hours outside a stop at the ceiling are refused.
	stored.StartedAt, stored.Workspace, stored.Stage, stored.Status, stored.CycleLimit, stored.Iteration = core.Now(), "ws", core.Testing, "failed", true, 3
	stored.Error = "Limite de ciclos atingido. x"
	s.Put("demand", d.ID, stored)
	if code, _ := req(t, ts, "POST", "/demands/"+d.ID+"/cycles", "requester", `{"additional":1,"hours":4}`, nil); code != 409 {
		t.Fatal("hours outside the ceiling", code)
	}
	// At the ceiling of hours: hours alone extend it; the demand goes back to the stage it stopped at.
	stored.Product.CostHours = 2
	stored.Cost = &core.CostState{Cycle: 3, Hours: 2.4, CycleLimit: 12, HourLimit: 2, Reached: core.CostReachedHours, Resume: core.CostResumeStage}
	stored.Error = core.CostStopText(*stored.Cost)
	s.Put("demand", d.ID, stored)
	if c := card(getBoard(t, ts, "viewer"), d.ID); c.MaxIterations != 12 || !core.Contains(c.Actions, "cycles") {
		t.Fatalf("%+v", c)
	}
	if code, body := req(t, ts, "POST", "/demands/"+d.ID+"/cycles", "requester", `{"additional":0,"hours":4,"text":"Siga."}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	// ceil(2,4) + 4 hours; a fresh value, since an omitted false field would not overwrite the old one.
	var got core.Demand
	s.Get("demand", d.ID, &got)
	if got.Status != "queued" || got.Stage != core.Testing || got.Iteration != 3 || got.Product.CostHours != 7 || got.CycleLimit {
		t.Fatalf("%+v", got)
	}
	if code, body := req(t, ts, "GET", "/metrics/flow", "viewer", "", nil); code != 200 || !strings.Contains(body, `"cost":{"stops":`) {
		t.Fatal(code, body)
	}
}

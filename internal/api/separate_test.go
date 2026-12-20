package api

import (
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The switch of decision 95, the record of the decisions and the follow-up card in the demand, on the
// board and in the flow.
func TestSeparateInTheAPI(t *testing.T) {
	ts, s := apiFixture(t)
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10,"preexisting_separate":"off"}`, nil); code != 200 || !strings.Contains(body, `"preexisting_separate":"off"`) {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10}`, nil); code != 200 || !strings.Contains(body, `"preexisting_separate":"off"`) {
		t.Fatal("a save without the switch changed it:", code, body)
	}
	if code, _ := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10,"preexisting_separate":"talvez"}`, nil); code != 400 {
		t.Fatal(code)
	}
	d := benchDemand(t, s)
	d.Autonomy = &core.AutoDecisions{Problems: []core.SeparatedProblem{{ID: "P1", Preexisting: core.Preexisting{Problem: "A tela não abre"}, Verified: true, FollowUp: "card1", FollowRef: "X-A1"}}}
	core.AddAutoDecision(&d, core.AutoDecision{Kind: core.AutoSeparate, Stage: core.Testing, Iteration: 1, Problem: "P1", FollowUp: "card1", FollowRef: "X-A1", At: core.Now()})
	s.Put("demand", d.ID, d)
	card := core.Demand{ID: "card1", ProductID: d.ProductID, Product: d.Product, Title: "Problema anterior: A tela não abre", Kind: core.Bug, Stage: core.Analysis, Status: "paused", Iteration: 1, Ref: "X-A1", RequestedBy: core.FollowUpRequestedBy, CreatedAt: core.Now(),
		FollowUp: &core.FollowUp{Key: "tela", Origins: []core.FollowUpOrigin{{DemandID: d.ID, Problem: "P1"}}}}
	s.Put("demand", card.ID, card)
	if _, body := req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil); !strings.Contains(body, `"autonomy":{"decisions":[{"id":"D1","kind":"separate"`) {
		t.Fatal(body)
	}
	_, body := req(t, ts, "GET", "/board", "viewer", "", nil)
	if !strings.Contains(body, `"autonomy":1`) || !strings.Contains(body, `"follow_up":"`+core.FollowUpMark+`"`) {
		t.Fatal(body)
	}
	if code, body := req(t, ts, "GET", "/metrics/flow", "viewer", "", nil); code != 200 || !strings.Contains(body, `"autonomy":{"after":`) || !strings.Contains(body, `"separate":1`) {
		t.Fatal(code, body)
	}
}

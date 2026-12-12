package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// A demand of kind test (decision 54) names the branch the card was developed on, waits in the
// backlog already in the testing, and never takes a branch name from its ID.
func TestTestDemandNeedsTheBranchOfTheCard(t *testing.T) {
	ts, s := apiFixture(t)
	p := createProduct(t, ts) // target branch: release
	body := func(extra map[string]any) string {
		b := map[string]any{"product_id": p.ID, "kind": "test", "ref": "1674", "title": "Testar a exportação", "description": "Card desenvolvido pela equipe"}
		for k, v := range extra {
			b[k] = v
		}
		return core.JSON(b)
	}
	for why, extra := range map[string]map[string]any{
		"informe a branch":              nil,
		"branch do card inválida":       {"test_branch": "feature/1674 x"},
		"própria branch de destino":     {"test_branch": "release"},
		"proposta visual":               {"test_branch": "feature/1674", "visual_proposal": true},
		"só existe na demanda de teste": {"kind": "bug", "test_branch": "feature/1674"},
	} {
		if code, out := req(t, ts, "POST", "/demands", "requester", body(extra), nil); code != 400 || !strings.Contains(out, why) {
			t.Fatal(why, code, out)
		}
	}
	d := createDemand(t, ts, map[string]any{"product_id": p.ID, "kind": "test", "ref": "1674", "test_branch": " refs/heads/feature/1674 ", "title": "Testar a exportação", "description": "Card desenvolvido pela equipe"})
	if d.Kind != core.Test || d.Stage != core.Testing || d.Branch != "feature/1674" || d.Test == nil || d.Test.Branch != "feature/1674" || d.Test.HeadSHA != "" || d.Status != "queued" {
		t.Fatalf("%+v %+v", d, d.Test)
	}
	events, _ := s.Events(d.ID, 0)
	if len(events) != 1 || !strings.Contains(events[0].Message, "teste de card já desenvolvido na branch feature/1674") {
		t.Fatal(events)
	}
	// It is a card of the backlog, editable like any other.
	board := getBoard(t, ts, "requester")
	found := false
	for _, c := range board.Cards {
		if c.ID == d.ID {
			found = c.Column == "backlog" && c.Kind == core.Test && core.Contains(c.Actions, "edit")
		}
	}
	if !found {
		t.Fatalf("%+v", board.Cards)
	}
	edit := func(fields map[string]any) (int, string) {
		b := map[string]any{"kind": "test", "test_branch": "feature/1674", "title": "Testar a exportação", "description": "Card desenvolvido pela equipe"}
		for k, v := range fields {
			b[k] = v
		}
		return req(t, ts, "PUT", "/demands/"+d.ID, "requester", core.JSON(b), nil)
	}
	if code, out := edit(map[string]any{"test_branch": ""}); code != 400 || !strings.Contains(out, "informe a branch") {
		t.Fatal(code, out)
	}
	if code, out := edit(map[string]any{"test_branch": "release"}); code != 409 || !strings.Contains(out, "branch de destino") {
		t.Fatal(code, out)
	}
	code, out := edit(map[string]any{"test_branch": "feature/1674-v2"})
	if code != 200 || !strings.Contains(out, `"branch":"feature/1674-v2"`) || !strings.Contains(out, `"stage":"testing"`) {
		t.Fatal(code, out)
	}
	// Changed to a bug, it is a demand like the others: analysis first, branch from the ID.
	code, out = edit(map[string]any{"kind": "bug", "test_branch": ""})
	var bug core.Demand
	json.Unmarshal([]byte(out), &bug)
	if code != 200 || bug.Stage != core.Analysis || bug.Branch != "hotfix/T_1674" || bug.Test != nil || bug.Kind != core.Bug {
		t.Fatal(code, out)
	}
	// And back to a test.
	code, out = edit(nil)
	var again core.Demand
	json.Unmarshal([]byte(out), &again)
	if code != 200 || again.Stage != core.Testing || again.Branch != "feature/1674" || again.Test == nil {
		t.Fatal(code, out)
	}
	events, _ = s.Events(d.ID, 0)
	last := events[len(events)-1].Message
	if !strings.Contains(last, "tipo (teste de card já desenvolvido)") || !strings.Contains(last, "branch do card (feature/1674)") {
		t.Fatal(last)
	}
}

// A test may take the ID of a demand that already ended (testing what was delivered), and ends
// without holding it; while in the flow, it holds the ID like any demand.
func TestTestDemandMayReuseTheIDOfADemandThatEnded(t *testing.T) {
	ts, s := apiFixture(t)
	p := createProduct(t, ts)
	bug := createDemand(t, ts, map[string]any{"product_id": p.ID, "kind": "bug", "ref": "500", "title": "Total errado", "description": "D"})
	test := map[string]any{"product_id": p.ID, "kind": "test", "ref": "500", "test_branch": "hotfix/T_500", "title": "Testar o total", "description": "D"}
	if code, out := req(t, ts, "POST", "/demands", "requester", core.JSON(test), nil); code != 409 || !strings.Contains(out, "já é usado") {
		t.Fatal(code, out)
	}
	bug.Status, bug.PRURL = "pr_open", "https://example.com/pr/1"
	if err := s.Put("demand", bug.ID, bug); err != nil {
		t.Fatal(err)
	}
	first := createDemand(t, ts, test)
	if code, out := req(t, ts, "POST", "/demands", "requester", core.JSON(test), nil); code != 409 {
		t.Fatal("two tests of the same card in the flow", code, out)
	}
	// In the backlog, the test cannot become a bug: that ID belongs to the demand with the PR.
	if code, out := req(t, ts, "PUT", "/demands/"+first.ID, "requester", core.JSON(map[string]any{"kind": "bug", "title": "T", "description": "D"}), nil); code != 409 || !strings.Contains(out, "já é usado") {
		t.Fatal(code, out)
	}
	first.Status = core.Closed
	first.Test.HeadSHA, first.Test.PushedSHA = "0123456789abcdef", "fedcba9876543210"
	if err := s.Put("demand", first.ID, first); err != nil {
		t.Fatal(err)
	}
	// Ended, it frees the ID for another test; a bug still collides with the first demand.
	createDemand(t, ts, test)
	if code, out := req(t, ts, "POST", "/demands", "requester", core.JSON(map[string]any{"product_id": p.ID, "kind": "bug", "ref": "500", "title": "T", "description": "D"}), nil); code != 409 {
		t.Fatal(code, out)
	}
	// The card of the finished test says what went to the branch.
	for _, c := range getBoard(t, ts, "requester").Cards {
		if c.ID == first.ID && !strings.Contains(c.Note, "publicados na branch hotfix/T_500 (commit fedcba987654)") {
			t.Fatal(c.Note)
		}
	}
}

// A card of the board is imported as a test with the branch it was developed on, also when the
// demand it became before has ended.
func TestImportCardsAsTests(t *testing.T) {
	ts, s := apiFixture(t)
	azure := boardOfCards(t)
	code, out := req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"name": "Loja", "provider": "azure", "forge_url": "https://dev.azure.com/acme", "repository": "Loja/api", "credential": "pat-segredo-do-produto"}), nil)
	var p core.Product
	if json.Unmarshal([]byte(out), &p); code != 200 {
		t.Fatal(code, out)
	}
	p.ForgeURL = azure.URL + "/acme"
	if err := s.Put("product", p.ID, p); err != nil {
		t.Fatal(err)
	}
	imp := func(body string) (int, string, map[int]map[string]any) {
		t.Helper()
		code, out := req(t, ts, "POST", "/products/"+p.ID+"/cards/import", "requester", body, nil)
		var got struct {
			Results []map[string]any `json:"results"`
		}
		json.Unmarshal([]byte(out), &got)
		byID := map[int]map[string]any{}
		for _, c := range got.Results {
			byID[int(c["id"].(float64))] = c
		}
		return code, out, byID
	}
	if code, out, _ := imp(`{"cards":[{"id":1695,"kind":"bug","test_branch":"feature/1695"}]}`); code != 400 || !strings.Contains(out, "só existe na demanda de teste") {
		t.Fatal(code, out)
	}
	// Without the branch the card is not imported; the others of the request are.
	code, out, res := imp(`{"cards":[{"id":1695,"kind":"test"},{"id":1696,"kind":"test","test_branch":"feature/1696-csv"},{"id":1697,"kind":"bug"}]}`)
	if code != 200 || res[1695]["status"] != "error" || !strings.Contains(out, "informe a branch") || res[1696]["status"] != "created" || res[1697]["status"] != "created" {
		t.Fatal(code, out)
	}
	var d core.Demand
	if err := s.Get("demand", res[1696]["demand_id"].(string), &d); err != nil {
		t.Fatal(err)
	}
	if d.Kind != core.Test || d.Stage != core.Testing || d.Ref != "1696" || d.Branch != "feature/1696-csv" || d.Test == nil || d.Test.Branch != "feature/1696-csv" || d.External == nil || d.External.ID != 1696 {
		t.Fatalf("%+v", d)
	}
	events, _ := s.Events(d.ID, 0)
	if !strings.Contains(events[0].Message, "teste de card já desenvolvido na branch feature/1696-csv") {
		t.Fatal(events[0].Message)
	}
	// The card that became a bug cannot be imported again while that demand is in the flow.
	if _, out, res = imp(`{"cards":[{"id":1697,"kind":"test","test_branch":"hotfix/T_1697"}]}`); res[1697]["status"] != "exists" {
		t.Fatal(out)
	}
	var bug core.Demand
	s.Get("demand", res[1697]["demand_id"].(string), &bug)
	bug.Status = "pr_open"
	s.Put("demand", bug.ID, bug)
	code, out = req(t, ts, "GET", "/products/"+p.ID+"/cards", "requester", "", nil)
	if code != 200 || !strings.Contains(out, `"testable":true`) {
		t.Fatal(code, out)
	}
	// With the PR open, the card receives a test of its branch; not another bug.
	if _, out, res = imp(`{"cards":[{"id":1697,"kind":"bug"}]}`); res[1697]["status"] != "exists" {
		t.Fatal(out)
	}
	if _, out, res = imp(`{"cards":[{"id":1697,"kind":"test","test_branch":"hotfix/T_1697"}]}`); res[1697]["status"] != "created" || res[1697]["demand_id"] == bug.ID {
		t.Fatal(out)
	}
	// Listed, the card points to the demand in the flow (the test), and takes no other.
	code, out = req(t, ts, "GET", "/products/"+p.ID+"/cards?filter=1697", "requester", "", nil)
	if code != 200 || strings.Contains(out, `"testable":true`) || !strings.Contains(out, res[1697]["demand_id"].(string)) {
		t.Fatal(code, out)
	}
}

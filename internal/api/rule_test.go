package api

import (
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
	"strings"
	"testing"
)

// ruleBlocked creates a bug blocked by a business rule declaration in the given stage.
func ruleBlocked(t *testing.T, ts testServer, s *store.Store, productID string, stage core.Stage) core.Demand {
	t.Helper()
	d := createDemand(t, ts, map[string]any{"product_id": productID, "title": "Desconto errado", "description": "O desconto do atacado sai errado", "kind": "bug", "ref": core.ID()})
	d.StartedAt, d.Workspace, d.Status, d.Stage = core.Now(), "ws", core.RuleBlocked, stage
	d.CandidateSHA, d.TestedSHA, d.ReviewedSHA = "abc", "abc", "abc"
	d.RuleBlock = &core.RuleDeclaration{BusinessRule: core.BusinessRule{Changes: core.RuleYes, CurrentRule: "Desconto máximo de 10%", Source: "manual de vendas", Change: "atacado passa a 15%"}, Stage: stage, RunID: "r1", AgentID: "a1", CreatedAt: core.Now()}
	s.Put("demand", d.ID, d)
	return d
}

// The card of a blocked bug: column of the stage that blocked, attention and only the actions
// that apply; accept and convert are write actions with the author in the event.
func TestRuleRoutesCardAndRoles(t *testing.T) {
	ts, s := apiFixture(t)
	p := createProduct(t, ts)
	inAnalysis := ruleBlocked(t, ts, s, p.ID, core.Analysis)
	inReview := ruleBlocked(t, ts, s, p.ID, core.Review)
	board := getBoard(t, ts, "viewer")
	for d, column := range map[string]string{inAnalysis.ID: "analysis", inReview.ID: "review"} {
		c := card(board, d)
		if c.Column != column || c.Status != core.RuleBlocked || c.Attention == nil || c.Attention.Kind != "rule_blocked" || c.Note != "" {
			t.Fatalf("%+v", c)
		}
		if strings.Join(c.Actions, ",") != "prioritize,accept_rule,convert_rule,move,cancel" {
			t.Fatal(c.Actions)
		}
	}
	for route, body := range map[string]string{"accept": `{"text":"x"}`, "convert": `{"text":"x","keep":true}`} {
		if code, _ := req(t, ts, "POST", "/demands/"+inAnalysis.ID+"/rule/"+route, "viewer", body, nil); code != 403 {
			t.Fatal("viewer acted on the block", route, code)
		}
		if code, _ := req(t, ts, "POST", "/demands/nao-existe/rule/"+route, "requester", body, nil); code != 404 {
			t.Fatal(route, code)
		}
	}
	for _, action := range []string{"pause", "retry"} {
		if code, _ := req(t, ts, "POST", "/demands/"+inAnalysis.ID+"/"+action, "requester", "", nil); code != 409 {
			t.Fatal(action, "accepted on a blocked bug", code)
		}
	}
	for _, body := range []string{`{}`, `{"text":"  "}`, core.JSON(map[string]any{"text": strings.Repeat("é", core.MaxReturnText+1)}), `{"text":"x","extra":1}`} {
		if code, _ := req(t, ts, "POST", "/demands/"+inAnalysis.ID+"/rule/convert", "requester", body, nil); code != 400 {
			t.Fatal("conversion with an invalid body", body, code)
		}
	}
	if code, _ := req(t, ts, "POST", "/demands/"+inAnalysis.ID+"/rule/accept", "requester", core.JSON(map[string]any{"text": strings.Repeat("é", core.MaxReturnText+1)}), nil); code != 400 {
		t.Fatal("acceptance with a text over the limit", code)
	}
	// After development, the conversion has to say what happens to the changes already made.
	if code, body := req(t, ts, "POST", "/demands/"+inReview.ID+"/rule/convert", "requester", `{"text":"vira melhoria"}`, nil); code != 400 || !strings.Contains(body, "keep") {
		t.Fatal("conversion after development without keep", code, body)
	}

	if code, body := req(t, ts, "POST", "/demands/"+inAnalysis.ID+"/rule/accept", "requester", `{"text":"  Atacado pode ter 15%.  "}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	// A fresh value per read: decoding into a used struct keeps the fields the JSON omits.
	var stored core.Demand
	s.Get("demand", inAnalysis.ID, &stored)
	if stored.Stage != core.Development || stored.Status != "queued" || stored.Kind != core.Bug || stored.RuleBlock != nil || len(stored.RuleDecisions) != 1 || stored.RuleDecisions[0].By != "requester" || stored.RuleDecisions[0].Text != "Atacado pode ter 15%." {
		t.Fatalf("%+v", stored)
	}
	if c := card(getBoard(t, ts, "viewer"), inAnalysis.ID); c.Column != "awaiting_development" || core.Contains(c.Actions, "accept_rule") || c.Attention != nil {
		t.Fatalf("%+v", c)
	}
	if code, _ := req(t, ts, "POST", "/demands/"+inAnalysis.ID+"/rule/accept", "admin", "", nil); code != 409 {
		t.Fatal("accepted a demand that is not blocked", code)
	}
	if code, _ := req(t, ts, "POST", "/demands/"+inAnalysis.ID+"/rule/convert", "admin", `{"text":"x"}`, nil); code != 409 {
		t.Fatal("converted a demand that is not blocked", code)
	}
	_, body := req(t, ts, "GET", "/demands/"+inAnalysis.ID, "viewer", "", nil)
	for _, want := range []string{"Mudança de regra de negócio aceita por requester na análise de produto. Atacado pode ter 15%.", `"rule_decisions":[{"action":"accepted","stage":"analysis"`} {
		if !strings.Contains(body, want) {
			t.Fatal("missing", want, body)
		}
	}

	// Accepted in the review: publication of the reviewed commit; an empty body is accepted.
	if code, body := req(t, ts, "POST", "/demands/"+inReview.ID+"/rule/accept", "admin", "", nil); code != 200 {
		t.Fatal(code, body)
	}
	stored = core.Demand{}
	s.Get("demand", inReview.ID, &stored)
	if stored.Stage != core.Publish || stored.Status != "queued" || stored.ReviewedSHA != "abc" || stored.RuleDecisions[0].Stage != core.Review {
		t.Fatalf("%+v", stored)
	}

	// Converted after development keeping the changes: an improvement back in the analysis.
	kept := ruleBlocked(t, ts, s, p.ID, core.Review)
	if code, body := req(t, ts, "POST", "/demands/"+kept.ID+"/rule/convert", "admin", `{"keep":true,"text":"Fica só o cálculo do desconto."}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	stored = core.Demand{}
	s.Get("demand", kept.ID, &stored)
	if stored.Kind != core.Improvement || stored.Stage != core.Analysis || stored.Status != "queued" || stored.CandidateSHA != "abc" || stored.TestedSHA != "" || stored.ReviewedSHA != "" || stored.Conversion() == nil || !stored.Conversion().Keep {
		t.Fatalf("%+v", stored)
	}
	if c := card(getBoard(t, ts, "viewer"), kept.ID); c.Kind != core.Improvement || c.Column != "analysis" || c.Attention != nil {
		t.Fatalf("%+v", c)
	}
	_, body = req(t, ts, "GET", "/demands/"+kept.ID, "viewer", "", nil)
	if !strings.Contains(body, "Convertida em melhoria por admin, bloqueada na homologação, mantendo as alterações já feitas. Fica só o cálculo do desconto.") {
		t.Fatal(body)
	}

	// Converted in the analysis: keep does not apply.
	early := ruleBlocked(t, ts, s, p.ID, core.Analysis)
	if code, body := req(t, ts, "POST", "/demands/"+early.ID+"/rule/convert", "requester", `{"text":"O comercial precisa opinar."}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	stored = core.Demand{}
	s.Get("demand", early.ID, &stored)
	if stored.Kind != core.Improvement || stored.Stage != core.Analysis || stored.Conversion().Stage != core.Analysis {
		t.Fatalf("%+v", stored)
	}

	// Cancelling stays available while the bug is blocked.
	other := ruleBlocked(t, ts, s, p.ID, core.Review)
	if code, _ := req(t, ts, "POST", "/demands/"+other.ID+"/cancel", "requester", "", nil); code != 200 {
		t.Fatal("cancel refused", code)
	}
}

// A bug waiting for a decision on a preexisting problem: card, roles and the decision.
func TestPreexistingRoute(t *testing.T) {
	ts, s := apiFixture(t)
	p := createProduct(t, ts)
	d := createDemand(t, ts, map[string]any{"product_id": p.ID, "title": "Origem do cliente", "description": "Campo no orçamento", "kind": "bug", "ref": core.ID()})
	d.StartedAt, d.Workspace, d.Status, d.Stage = core.Now(), "ws", core.PreexistingPending, core.Analysis
	d.Preexisting = &core.PreexistingBlock{Items: []core.PreexistingItem{{Preexisting: core.Preexisting{Problem: "ProdutoIT falha", Impact: "reprova a integração"}}}, RunID: "r1", AgentID: "a1", CreatedAt: core.Now()}
	s.Put("demand", d.ID, d)
	c := card(getBoard(t, ts, "viewer"), d.ID)
	if c.Column != "analysis" || c.Attention == nil || c.Attention.Kind != core.PreexistingPending || strings.Join(c.Actions, ",") != "prioritize,decide_preexisting,move,cancel" {
		t.Fatalf("%+v", c)
	}
	path := "/demands/" + d.ID + "/preexisting"
	if code, _ := req(t, ts, "POST", path, "viewer", `{"preexisting":["ignore"]}`, nil); code != 403 {
		t.Fatal("viewer decided", code)
	}
	if code, _ := req(t, ts, "POST", path, "requester", `{"preexisting":[]}`, nil); code != 409 {
		t.Fatal("decided without choices", code)
	}
	if code, body := req(t, ts, "POST", path, "requester", `{"preexisting":["resolve"],"text":"Entra no escopo."}`, nil); code != 200 || !strings.Contains(body, `"decision":"resolve"`) {
		t.Fatal(code, body)
	}
	if code, _ := req(t, ts, "POST", path, "requester", `{"preexisting":["resolve"]}`, nil); code != 409 {
		t.Fatal("decided twice", code)
	}
}

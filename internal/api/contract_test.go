package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The contract of the analysis in the API (decision 99): the switch, the card that says what the
// demand waits for, the route that answers part and then the rest by the recommended answers, the
// route of one part on a demand under the contract, and the measure.
func TestContractInTheAPI(t *testing.T) {
	ts, s := apiFixture(t)
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10,"analysis_contract":"off"}`, nil); code != 200 || !strings.Contains(body, `"analysis_contract":"off"`) {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10}`, nil); code != 200 || !strings.Contains(body, `"analysis_contract":"off"`) {
		t.Fatal("a save without the switch changed it:", code, body)
	}
	if code, _ := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10,"analysis_contract":"talvez"}`, nil); code != 400 {
		t.Fatal("invalid switch", code)
	}

	p := createProduct(t, ts)
	_, body := req(t, ts, "POST", "/demands", "requester", core.JSON(map[string]any{"product_id": p.ID, "kind": "bug", "ref": core.ID(), "title": "T", "description": "D"}), nil)
	var d core.Demand
	json.Unmarshal([]byte(body), &d)
	var stored core.Demand
	s.Get("demand", d.ID, &stored)
	stored.Stage, stored.Status, stored.StartedAt = core.Analysis, core.AwaitingApproval, core.Now()
	stored.RuleBlock = &core.RuleDeclaration{BusinessRule: core.BusinessRule{Changes: core.RuleYes, CurrentRule: "Hoje", Source: "Rotina", Change: "Muda"}, Stage: core.Analysis}
	stored.Contract = &core.Contract{State: core.ContractPending, CreatedAt: core.Now(), Questions: []core.ContractQuestion{
		{ID: "Q1", Kind: core.QuestionRule, Question: "Aceitar a mudança?", Recommended: core.OptAccept, Options: []core.QuestionOption{{ID: core.OptAccept, Text: "Aceitar", Effect: "segue"}, {ID: core.OptConvert, Text: "Converter", Effect: "vira melhoria", NeedsText: true}}},
		{ID: "Q2", Kind: core.QuestionAsked, Question: "Com os cancelados?", Recommended: "fora", Options: []core.QuestionOption{{ID: "fora", Text: "Sem", Effect: "só ativos"}, {ID: "dentro", Text: "Com", Effect: "todos"}}},
	}}
	s.Put("demand", d.ID, stored)
	c := card(getBoard(t, ts, "viewer"), d.ID)
	if c.Attention == nil || !strings.Contains(c.Attention.Reason, "contrato: 2 de 2 pergunta(s) sem resposta") || !core.Contains(c.Actions, "answer_contract") || core.Contains(c.Actions, "accept_rule") {
		t.Fatalf("%+v %+v", c.Attention, c.Actions)
	}
	if code, body := req(t, ts, "POST", "/demands/"+d.ID+"/contract", "requester", `{"answers":[{"id":"Q9","option":"x"}]}`, nil); code != 409 || !strings.Contains(body, "Q9") {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "POST", "/demands/"+d.ID+"/contract", "requester", `{"answers":[{"id":"Q2","option":"dentro","text":"O financeiro pediu."}]}`, nil); code != 200 || !strings.Contains(body, `"status":"awaiting_approval"`) || !strings.Contains(body, `"answer":"dentro"`) {
		t.Fatal(code, body)
	}
	// The route of the rule answers its part: the last question, and the demand goes on.
	if code, body := req(t, ts, "POST", "/demands/"+d.ID+"/rule/accept", "requester", `{"text":"Conferido."}`, nil); code != 200 || !strings.Contains(body, `"stage":"development"`) || !strings.Contains(body, `"state":"answered"`) {
		t.Fatal(code, body)
	}
	if code, _ := req(t, ts, "POST", "/demands/"+d.ID+"/contract", "requester", `{"all_recommended":true}`, nil); code != 409 {
		t.Fatal("answered twice", code)
	}
	if code, body := req(t, ts, "GET", "/metrics/flow", "viewer", "", nil); code != 200 || !strings.Contains(body, `"contract":{"demands":1,"with_questions":1,"questions":2`) || !strings.Contains(body, `"kept":1,"changed":1`) {
		t.Fatal(code, body)
	}
}

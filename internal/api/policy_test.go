package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

func policyCount(t *testing.T, s *store.Store) int {
	t.Helper()
	list, err := store.List[core.Policy](s, core.PolicyKind)
	if err != nil {
		t.Fatal(err)
	}
	return len(list)
}

func policyBody(sit core.Situation, action string, products ...string) string {
	return core.JSON(map[string]any{"policy": core.Policy{Situation: sit, Action: action, Mode: core.PolicyAlways, Scope: core.PolicyScope{ProductIDs: products}}})
}

// Who saves an authorization: who manages the coordinator, in any product, and the owner of a
// product, only in it; anyone else gets 403 on every route. A human action is refused at the save.
func TestWhoSavesAnAuthorization(t *testing.T) {
	ts, s := apiFixture(t)
	d, c := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActApplyLimits})
	addRole(t, s, "conduz", core.PermDemandsOperate, core.PermDemandsDecide)
	ana, anaC := namedUser(t, ts, "Ana", "ana@exemplo.test", "conduz")
	_, brunoC := namedUser(t, ts, "Bruno", "bruno@exemplo.test", "conduz")
	var p core.Product
	s.Get("product", d.ProductID, &p)
	p.Owner = ana.ID
	s.Put("product", p.ID, p)
	other := core.Product{ID: core.ID(), Name: "Produto B", RepoURL: "https://git.exemplo.test/b.git", BaseBranch: "main", TargetBranch: "main", MaxIterations: 3, Enabled: true}
	s.Put("product", other.ID, other)

	// Bruno owns nothing and does not manage the coordinator.
	for _, r := range []struct{ method, path, body string }{
		{"GET", "/policies", ""}, {"GET", "/policies/form?coordination=" + c.ID, ""}, {"POST", "/policies", policyBody(core.SitStageTimeout, core.ActApplyLimits, p.ID)},
	} {
		if code, body := call(t, ts, r.method, r.path, "", brunoC, r.body); code != 403 {
			t.Fatal(r.path, code, body)
		}
	}
	// The coordinator is on, so the page of the demand says who may authorize.
	if code, body := req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"shadow"}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	if _, body := call(t, ts, "GET", "/demands/"+d.ID, "", brunoC, ""); !strings.Contains(body, `"authorize":false`) {
		t.Fatal(body)
	}
	if _, body := call(t, ts, "GET", "/demands/"+d.ID, "", anaC, ""); !strings.Contains(body, `"authorize":true`) || !strings.Contains(body, `"authorizable":true`) {
		t.Fatal(body)
	}

	// Ana: the form comes with her product, never every product.
	code, body := call(t, ts, "GET", "/policies/form?coordination="+c.ID, "", anaC, "")
	var f policyForm
	if json.Unmarshal([]byte(body), &f); code != 200 || f.AllowAll || len(f.Policy.Scope.ProductIDs) != 1 || f.Policy.Scope.ProductIDs[0] != p.ID || !f.Accepts || f.ApplyNow != c.ID {
		t.Fatal(code, body)
	}
	if f.Policy.Conditions.MaxPerDemand != 1 || f.Policy.Conditions.MaxPerDay != 20 || f.Policy.Conditions.MinConfidence != "high" || !f.Policy.Conditions.OnlyIfLimitBelowProduct {
		t.Fatalf("defaults: %+v", f.Policy.Conditions)
	}
	// Not every product, not the product of someone else.
	for _, scope := range [][]string{nil, {other.ID}, {p.ID, other.ID}} {
		if code, body := call(t, ts, "POST", "/policies", "", anaC, policyBody(core.SitStageTimeout, core.ActApplyLimits, scope...)); code != 403 {
			t.Fatal(scope, code, body)
		}
	}
	code, body = call(t, ts, "POST", "/policies", "", anaC, policyBody(core.SitStageTimeout, core.ActApplyLimits, p.ID))
	var saved struct{ Policy policyView }
	if json.Unmarshal([]byte(body), &saved); code != 200 || saved.Policy.Policy.AuthorizedBy != "Ana" || !saved.Policy.Strong {
		t.Fatal(code, body)
	}
	// The author comes from the session, never from the body.
	// (Another action: a rule equal to one in force is refused.)
	forged := strings.Replace(policyBody(core.SitStageTimeout, core.ActResume, p.ID), `"authorized_by":""`, `"authorized_by":"Carla"`, 1)
	if _, body = call(t, ts, "POST", "/policies", "", anaC, forged); !strings.Contains(body, `"authorized_by":"Ana"`) || strings.Contains(body, "Carla") {
		t.Fatal(body)
	}
	// A human action never takes an authorization, not even for who manages the coordinator.
	for _, act := range []string{core.ActApproveProposal, core.ActCancel, core.ActMove} {
		if code, body := req(t, ts, "POST", "/policies", "admin", policyBody(core.SitAwaitingApproval, act), nil); code != 400 {
			t.Fatal(act, code, body)
		}
	}
	// Who manages saves for every product; the list of Ana has only her product.
	if code, body := req(t, ts, "POST", "/policies", "admin", policyBody(core.SitStageTimeout, core.ActResume), nil); code != 200 {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "POST", "/policies", "admin", policyBody(core.SitCycleLimit, core.ActMoreCycles, other.ID), nil); code != 200 {
		t.Fatal(code, body)
	}
	var list struct{ Items []policyView }
	_, body = call(t, ts, "GET", "/policies", "", anaC, "")
	json.Unmarshal([]byte(body), &list)
	for _, v := range list.Items {
		if len(v.Policy.Scope.ProductIDs) == 1 && v.Policy.Scope.ProductIDs[0] == other.ID {
			t.Fatal("the owner sees a rule of another product:", body)
		}
	}
	if len(list.Items) != 3 {
		t.Fatal(len(list.Items), body)
	}
	// Ana revokes hers, not the one of every product; Bruno revokes nothing.
	if code, _ := call(t, ts, "POST", "/policies/"+saved.Policy.ID+"/revoke", "", brunoC, "{}"); code != 403 {
		t.Fatal(code)
	}
	for _, v := range list.Items {
		want := 200
		if len(v.Policy.Scope.ProductIDs) == 0 {
			want = 403
		}
		if code, body := call(t, ts, "POST", "/policies/"+v.ID+"/revoke", "", anaC, "{}"); code != want {
			t.Fatal(v.Summary, code, body)
		}
	}
	_, body = req(t, ts, "GET", "/policies", "admin", "", nil)
	if !strings.Contains(body, "Revogada por Ana") {
		t.Fatal(body)
	}
	events, _ := s.Events("", 0)
	saves, revokes := 0, 0
	for _, e := range events {
		switch e.Kind {
		case "policy_saved":
			saves++
		case "policy_revoked":
			revokes++
		}
	}
	if saves != 4 || revokes != 2 {
		t.Fatal(saves, revokes)
	}
}

// "Não aplicar" with "Nunca recomendar isto nesta situação" saves a rule of mode never, only for who
// may save one; without it, nothing is saved.
func TestNeverRecommendFromTheDecline(t *testing.T) {
	ts, s := apiFixture(t)
	d, c := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActApplyLimits})
	req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"shadow"}`, nil)
	addRole(t, s, "conduz", core.PermDemandsOperate, core.PermDemandsDecide)
	_, brunoC := namedUser(t, ts, "Bruno", "bruno@exemplo.test", "conduz")
	if code, body := call(t, ts, "POST", "/demands/"+d.ID+"/coordination/decline", "", brunoC, `{"coordination_id":"`+c.ID+`","never":true}`); code != 403 || policyCount(t, s) != 0 {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "POST", "/demands/"+d.ID+"/coordination/decline", "admin", `{"coordination_id":"`+c.ID+`","never":true}`, nil); code != 200 || !strings.Contains(body, "não recomenda mais") {
		t.Fatal(code, body)
	}
	list, _ := store.List[core.Policy](s, core.PolicyKind)
	if len(list) != 1 || list[0].Mode != core.PolicyNever || list[0].Scope.ProductIDs[0] != d.ProductID || list[0].Action != core.ActApplyLimits {
		t.Fatalf("%+v", list)
	}
}

// The suggestion of the chat is a card and a form to review: it saves nothing, a product it names
// that does not exist is dropped, and a human action has no card.
func TestChatSuggestionOnlyOpensTheDialog(t *testing.T) {
	ts, s, _ := chatFixture(t)
	chatAccount(t, s)
	d, _ := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActApplyLimits})
	open := func(sug string) (string, string) {
		_, body := req(t, ts, "POST", "/chat", "admin", `{"demand_id":"`+d.ID+`"}`, nil)
		c := chatOf(t, body)
		if code, body := req(t, ts, "POST", "/chat/"+c.ID+"/messages", "admin", `{"text":"Faça sempre isso."}`, nil); code != 201 {
			t.Fatal(code, body)
		}
		m := answered(t, s, c.ID, core.ChatAnswer{Answer: "Posso sugerir.", PolicySuggestion: json.RawMessage(sug)})
		return c.ID, m.ID
	}
	id, msg := open(`{"situation":"stage_timeout","action":"apply_limits","product_ids":["inexistente"],"note":"Ana pediu."}`)
	_, body := req(t, ts, "GET", "/chat/"+id, "admin", "", nil)
	if !strings.Contains(body, `"policy":{"text":"Quando a etapa esgota o tempo`) {
		t.Fatal(body)
	}
	code, body := req(t, ts, "GET", "/chat/"+id+"/policy/"+msg, "admin", "", nil)
	var f policyForm
	if json.Unmarshal([]byte(body), &f); code != 200 || !f.Accepts || len(f.Policy.Scope.ProductIDs) != 1 || f.Policy.Scope.ProductIDs[0] != d.ProductID || f.Origin != "chat" {
		t.Fatal(code, body)
	}
	if policyCount(t, s) != 0 {
		t.Fatal("the suggestion saved a rule")
	}
	id, _ = open(`{"situation":"awaiting_approval","action":"approve_proposal","product_ids":[],"note":""}`)
	if _, body = req(t, ts, "GET", "/chat/"+id, "admin", "", nil); strings.Contains(body[strings.LastIndex(body, `"role":"assistant"`):], `"policy":{`) {
		t.Fatal("a human action got a card:", body)
	}
}

// The page Coordenador separates what the coordinator did by itself from what people decided, says
// who authorized it in the list, counts the authorizations that act, and accepts "auto" with the
// ceilings of the actions; the proof of a preexisting problem asks to conduct demands.
func TestCoordinatorPageSeparatesTheActionsByItself(t *testing.T) {
	ts, s := apiFixture(t)
	d, c := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActApplyLimits})
	code, body := req(t, ts, "POST", "/policies", "admin", policyBody(core.SitStageTimeout, core.ActApplyLimits, d.ProductID), nil)
	var saved struct{ Policy policyView }
	if json.Unmarshal([]byte(body), &saved); code != 200 {
		t.Fatal(code, body)
	}
	yes := true
	c.Outcome = &core.CoordinationOutcome{DecidedBy: "Coordenador, com autorização de admin", Via: core.ViaAuthorization, DecidedAt: core.Now(), Action: core.CoordAction{Action: core.ActApplyLimits, DemandID: d.ID}, Agreed: &yes, AppliedByPolicy: saved.Policy.ID}
	s.Put(core.CoordinationKind, c.ID, c)
	if code, body := req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"auto","actions_per_demand":3,"actions_per_day":40}`, nil); code != 200 || !strings.Contains(body, `"actions_per_demand":3`) {
		t.Fatal(code, body)
	}
	_, body = req(t, ts, "GET", "/coordinator", "admin", "", nil)
	for _, want := range []string{`"mode":"auto"`, `"policies_acting":1`, `"actions_per_day":40`, `"auto":1`, `"cases":0`, "Coordenador, com autorização de admin, aplicou sozinho", `"label":"Age com autorização"`} {
		if !strings.Contains(body, want) {
			t.Fatal(want, body)
		}
	}
	// Saving the resources keeps the ceilings of the actions.
	req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":6,"max_vms":5,"reserve_percent":15}`, nil)
	if _, body = req(t, ts, "GET", "/coordinator", "admin", "", nil); !strings.Contains(body, `"actions_per_demand":3`) || !strings.Contains(body, `"mode":"auto"`) {
		t.Fatal(body)
	}
	if code, _ := req(t, ts, "POST", "/demands/"+d.ID+"/preexisting/prove", "viewer", `{"n":1}`, nil); code != 403 {
		t.Fatal(code)
	}
}

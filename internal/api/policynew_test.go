package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// An authorization written ahead of any stop (Coordenador, "Nova autorização"): the list gives the
// closed choices, the form opens from a situation and an action with the defaults, and the same
// rules of who saves hold. Nothing is saved by opening the form.
func TestAuthorizationAheadOfAnyStop(t *testing.T) {
	ts, s := apiFixture(t)
	addRole(t, s, "conduz", core.PermDemandsOperate, core.PermDemandsDecide)
	ana, anaC := namedUser(t, ts, "Ana", "ana@exemplo.test", "conduz")
	_, brunoC := namedUser(t, ts, "Bruno", "bruno@exemplo.test", "conduz")
	mine := core.Product{ID: core.ID(), Name: "Produto A", RepoURL: "https://git.exemplo.test/a.git", BaseBranch: "main", TargetBranch: "main", MaxIterations: 3, Enabled: true, Owner: ana.ID}
	other := core.Product{ID: core.ID(), Name: "Produto B", RepoURL: "https://git.exemplo.test/b.git", BaseBranch: "main", TargetBranch: "main", MaxIterations: 3, Enabled: true}
	s.Put("product", mine.ID, mine)
	s.Put("product", other.ID, other)

	// The list carries the choices, and none is a decision of a person only.
	code, body := req(t, ts, "GET", "/policies", "admin", "", nil)
	var list struct {
		Choices []core.PolicyChoice
		Manage  bool
	}
	if json.Unmarshal([]byte(body), &list); code != 200 || !list.Manage || len(list.Choices) == 0 {
		t.Fatal(code, body)
	}
	for _, word := range []string{core.ActApproveProposal, core.ActCancel, core.ActMove, string(core.SitAwaitingApproval), string(core.SitRuleBlocked)} {
		if strings.Contains(core.JSON(list.Choices), `"`+word+`"`) {
			t.Fatal("offered: ", word)
		}
	}

	form := func(query string) string { return "/policies/form?" + query }
	// Who manages: any product, or every product; the defaults are the ones of a suggestion.
	code, body = req(t, ts, "GET", form("situation=stage_timeout&action=apply_limits&product="+other.ID), "admin", "", nil)
	var f policyForm
	if json.Unmarshal([]byte(body), &f); code != 200 || !f.Accepts || f.Origin != "screen" || f.ApplyNow != "" || !f.AllowAll ||
		len(f.Policy.Scope.ProductIDs) != 1 || f.Policy.Scope.ProductIDs[0] != other.ID || f.Policy.Mode != core.PolicyAlways {
		t.Fatal(code, body)
	}
	if c := f.Policy.Conditions; c.MaxPerDemand != 1 || c.MaxPerDay != 20 || c.MinConfidence != "high" || !c.OnlyIfLimitBelowProduct {
		t.Fatalf("defaults: %+v", c)
	}
	if strings.Contains(f.Effect, "desta parada") {
		t.Fatal("the effect speaks of a stop that does not exist: ", f.Effect)
	}
	code, body = req(t, ts, "GET", form("situation=cycle_limit&action=more_cycles&product="), "admin", "", nil)
	f = policyForm{}
	if json.Unmarshal([]byte(body), &f); code != 200 || len(f.Policy.Scope.ProductIDs) != 0 || f.Policy.Conditions.MaxN != 1 {
		t.Fatal(code, body)
	}
	// A decision of a person only, or an action that is not of the situation, has no form.
	for _, q := range []string{"situation=awaiting_approval&action=approve_proposal", "situation=stage_timeout&action=cancel", "situation=cycle_limit&action=apply_limits", "situation=nada&action=resume"} {
		if code, body := req(t, ts, "GET", form(q+"&product="+other.ID), "admin", "", nil); code != 400 {
			t.Fatal(q, code, body)
		}
	}
	// The owner: only her product, never every product; who owns nothing, nothing.
	if code, body := call(t, ts, "GET", form("situation=stage_timeout&action=resume&product="+mine.ID), "", anaC, ""); code != 200 || !strings.Contains(body, `"allow_all":false`) {
		t.Fatal(code, body)
	}
	for _, product := range []string{other.ID, ""} {
		if code, body := call(t, ts, "GET", form("situation=stage_timeout&action=resume&product="+product), "", anaC, ""); code != 403 {
			t.Fatal(product, code, body)
		}
	}
	if code, body := call(t, ts, "GET", form("situation=stage_timeout&action=resume&product="+mine.ID), "", brunoC, ""); code != 403 {
		t.Fatal(code, body)
	}
	if n := policyCount(t, s); n != 0 {
		t.Fatal("opening the form saved a rule: ", n)
	}

	// Saving it: authorized by who clicked, origin the screen, and it shows in the list.
	in := core.JSON(map[string]any{"origin": "screen", "policy": core.Policy{Situation: core.SitStageTimeout, Action: core.ActResume, Mode: core.PolicyAlways, Scope: core.PolicyScope{ProductIDs: []string{mine.ID}}}})
	code, body = call(t, ts, "POST", "/policies", "", anaC, in)
	if code != 200 || !strings.Contains(body, `"authorized_by":"Ana"`) || !strings.Contains(body, `"origin":"screen"`) {
		t.Fatal(code, body)
	}
	if n := policyCount(t, s); n != 1 {
		t.Fatal(n)
	}
}

// The model of a role in an account: saved clean, refused when it is not one word or the role is
// not taken, shown in the list of accounts and in the team.
func TestAccountModelByRole(t *testing.T) {
	ts, _ := apiFixture(t)
	account := func(roles []core.Stage, models map[string]string) string {
		return core.JSON(map[string]any{"name": "Conta A", "harness": "claude", "model": " modelo-da-conta ", "auth_mode": "claude_oauth",
			"roles": roles, "role_models": models, "enabled": true, "credential": "credencial-de-teste-1"})
	}
	roles := []core.Stage{core.Development, core.Coordination}
	code, body := req(t, ts, "POST", "/agents", "admin", account(roles, map[string]string{"coordination": " modelo-forte ", "development": "", "chat": "outro"}), nil)
	var a core.Agent
	if json.Unmarshal([]byte(body), &a); code != 200 || a.Model != "modelo-da-conta" || len(a.RoleModels) != 1 || a.RoleModels[core.Coordination] != "modelo-forte" {
		t.Fatal(code, body)
	}
	for name, models := range map[string]map[string]string{"space": {"coordination": "modelo forte"}, "option": {"coordination": "--flag"}} {
		if code, body := req(t, ts, "PUT", "/agents/"+a.ID, "admin", account(roles, models), nil); code != 400 || !strings.Contains(body, "modelo por função") {
			t.Fatal(name, code, body)
		}
	}
	for _, path := range []string{"/agents", "/team"} {
		if _, body := req(t, ts, "GET", path, "admin", "", nil); !strings.Contains(body, `"role_models":{"coordination":"modelo-forte"}`) {
			t.Fatal(path, body)
		}
	}
	// Taking the role away takes its model away; saving without the field clears it.
	code, body = req(t, ts, "PUT", "/agents/"+a.ID, "admin", account([]core.Stage{core.Development}, map[string]string{"coordination": "modelo-forte"}), nil)
	if code != 200 || strings.Contains(body, "role_models") {
		t.Fatal(code, body)
	}
}

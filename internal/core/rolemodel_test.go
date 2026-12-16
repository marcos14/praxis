package core

import "testing"

// An account may use another model in a role (the coordination with a stronger one): the role
// without one keeps the model of the account, and what the form sends is cleaned and checked.
func TestAgentModelByRole(t *testing.T) {
	a := Agent{Name: "Conta A", Harness: "claude", AuthMode: "claude_oauth", Model: "modelo-da-conta",
		Roles: []Stage{Development, Coordination}, RoleModels: map[Stage]string{Coordination: "modelo-forte"}}
	if a.ModelFor(Coordination) != "modelo-forte" || a.ModelFor(Development) != "modelo-da-conta" || a.ModelFor(Chat) != "modelo-da-conta" {
		t.Fatal(a.ModelFor(Coordination), a.ModelFor(Development), a.ModelFor(Chat))
	}
	if r := a.ForRole(Coordination); r.Model != "modelo-forte" || a.Model != "modelo-da-conta" {
		t.Fatalf("ForRole must give a copy: %q %q", r.Model, a.Model)
	}
	if err := ValidateAgent(a); err != nil {
		t.Fatal(err)
	}
	// Without a model of its own the account uses the default of the platform for its harness, and so
	// does the role; the account itself stays without one.
	for harness, want := range map[string]string{"claude": "claude-opus-5-5", "codex": "gpt-6.2-sol"} {
		b := Agent{Harness: harness}
		if b.ModelFor(Coordination) != want || b.ForRole(Development).Model != want || b.Model != "" || !modelName.MatchString(want) {
			t.Fatal(harness, b.ModelFor(Coordination))
		}
		b.RoleModels = map[Stage]string{Coordination: "modelo-forte"}
		if b.ModelFor(Coordination) != "modelo-forte" || b.ModelFor(Development) != want {
			t.Fatal(harness, b.ModelFor(Coordination), b.ModelFor(Development))
		}
	}

	// The form sends every field: the empty ones and the ones of a role not taken are dropped.
	a.RoleModels = map[Stage]string{Coordination: "  modelo-forte  ", Development: " ", Chat: "outro"}
	clean := CleanRoleModels(a)
	if len(clean) != 1 || clean[Coordination] != "modelo-forte" {
		t.Fatalf("%+v", clean)
	}
	a.RoleModels = nil
	if CleanRoleModels(a) != nil {
		t.Fatal("nil expected")
	}

	// What is refused: a role the account does not take, a role that does not exist, a name that is
	// not one word (it goes to the command line of the harness).
	for name, models := range map[string]map[Stage]string{
		"role not taken": {Chat: "modelo"},
		"unknown role":   {Stage("publicar"): "modelo"},
		"with a space":   {Coordination: "modelo forte"},
		"an option":      {Coordination: "--dangerously"},
		"too long":       {Coordination: longName(120)},
	} {
		b := a
		b.RoleModels = models
		if err := ValidateAgent(b); err == nil {
			t.Fatal(name, "accepted")
		}
	}
	for _, ok := range []string{"claude-fable-5-2", "gpt-5.2-codex", "opus[1m]", "provedor/modelo:latest"} {
		b := a
		b.RoleModels = map[Stage]string{Coordination: ok}
		if err := ValidateAgent(b); err != nil {
			t.Fatal(ok, err)
		}
	}
}

func longName(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = 'a'
	}
	return string(b)
}

// The rules a person may write ahead of any stop: every pair is one the save accepts, and no
// decision of a person only is offered.
func TestPolicyChoices(t *testing.T) {
	list := PolicyChoices()
	if len(list) == 0 {
		t.Fatal("no choices")
	}
	seen := map[Situation]bool{}
	for _, c := range list {
		if seen[c.Situation] || c.When == "" || len(c.Actions) == 0 {
			t.Fatalf("%+v", c)
		}
		seen[c.Situation] = true
		if c.Situation.HumanOnly() {
			t.Fatal("situation of a person only offered: ", c.Situation)
		}
		for _, a := range c.Actions {
			if ok, why := PolicyAccepts(c.Situation, a.Action); !ok || a.Do == "" || RiskOf(a.Action) == RiskHuman {
				t.Fatal(c.Situation, a.Action, why)
			}
			p := DraftPolicy(c.Situation, CoordAction{Action: a.Action}, Demand{ProductID: "p1"})
			if a.Action == ActGuide {
				p.Conditions.Templates = []string{"Rode só os testes da demanda."}
			}
			if err := NormalizePolicy(&p); err != nil {
				t.Fatal(c.Situation, a.Action, err)
			}
		}
	}
	if !seen[SitStageTimeout] || !seen[SitCycleLimit] || !seen[SitPreexisting] {
		t.Fatalf("%+v", seen)
	}
	for _, sit := range []Situation{SitAwaitingApproval, SitRuleBlocked, SitLinkPending, SitUsageLimit, SitCredential} {
		if seen[sit] {
			t.Fatal("offered: ", sit)
		}
	}
}

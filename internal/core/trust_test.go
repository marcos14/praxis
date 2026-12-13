package core

import (
	"encoding/json"
	"strings"
	"testing"
)

// A product saved before the levels, and a new one, read as "Com autorização" with the default
// ceilings; a saved level and saved ceilings are read as they are.
func TestTrustDefaults(t *testing.T) {
	var old Product
	if err := json.Unmarshal([]byte(`{"id":"p1","name":"Antigo","attempts_per_cause":3}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.TrustLevel() != TrustAuthorized || old.Ceilings() != DefaultTrustCeilings || TrustSetText(old) != "nível padrão, nunca alterado" {
		t.Fatal(old.TrustLevel(), old.Ceilings(), TrustSetText(old))
	}
	if DefaultTrustCeilings != (TrustCeilings{Cycles: 6, Actions: 8, Hours: 12, RoutesPerDay: 10, ActionsPerDay: 50}) || DefaultTrustCeilings.Validate() != nil {
		t.Fatal(DefaultTrustCeilings)
	}
	full := Product{Trust: &Trust{Level: TrustFull, SetBy: "Ana", SetAt: Now()}, TrustCeilings: &TrustCeilings{Cycles: 3, Actions: 1, Hours: 1, RoutesPerDay: 0, ActionsPerDay: 1}}
	if full.TrustLevel() != TrustFull || full.Ceilings().RoutesPerDay != 0 || !strings.Contains(TrustSetText(full), "definido por Ana") {
		t.Fatal(full.TrustLevel(), full.Ceilings())
	}
	// An unknown level saved by hand is not trusted: with authorization.
	if (Product{Trust: &Trust{Level: "total"}}).TrustLevel() != TrustAuthorized {
		t.Fatal("unknown level")
	}
	if b, _ := json.Marshal(Product{ID: "p"}); strings.Contains(string(b), "trust") {
		t.Fatal("a product without a level writes one:", string(b))
	}
}

// Each ceiling has its range.
func TestTrustCeilingsValidate(t *testing.T) {
	for name, c := range map[string]struct {
		mutate func(*TrustCeilings)
		want   string
	}{
		"cycles low":     {func(c *TrustCeilings) { c.Cycles = 2 }, "ciclos por demanda: informe de 3 a 12"},
		"cycles high":    {func(c *TrustCeilings) { c.Cycles = 13 }, "ciclos"},
		"actions":        {func(c *TrustCeilings) { c.Actions = 0 }, "ações do coordenador por demanda: informe de 1 a 20"},
		"actions high":   {func(c *TrustCeilings) { c.Actions = 21 }, "ações do coordenador por demanda"},
		"hours":          {func(c *TrustCeilings) { c.Hours = 49 }, "horas de execução de agente por demanda: informe de 1 a 48"},
		"routes":         {func(c *TrustCeilings) { c.RoutesPerDay = -1 }, "trocas de rota por dia no produto: informe de 0 a 50"},
		"routes high":    {func(c *TrustCeilings) { c.RoutesPerDay = 51 }, "trocas de rota"},
		"per day":        {func(c *TrustCeilings) { c.ActionsPerDay = 201 }, "ações do coordenador por dia no produto: informe de 1 a 200"},
		"zero routes ok": {func(c *TrustCeilings) { c.RoutesPerDay = 0 }, ""},
		"edges ok": {func(c *TrustCeilings) {
			*c = TrustCeilings{Cycles: 12, Actions: 20, Hours: 48, RoutesPerDay: 50, ActionsPerDay: 200}
		}, ""},
	} {
		got := DefaultTrustCeilings
		c.mutate(&got)
		err := got.Validate()
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Fatal(name, err)
		}
	}
	for _, l := range TrustLevels {
		if !ValidTrustLevel(l) || TrustNames[l] == "" || TrustWords[l] == "" {
			t.Fatal(l)
		}
	}
	if ValidTrustLevel("") || ValidTrustLevel("total") {
		t.Fatal("invalid level accepted")
	}
}

// What full trust lets through, before the ceilings: high confidence for judgment actions and the exits,
// at least medium for safe ones; never a decision of a person; the checks of evidence of each action.
func TestFullTrustRefuse(t *testing.T) {
	facts := func(sit Situation, action, confidence string, mutate ...func(*PolicyFacts)) PolicyFacts {
		f := PolicyFacts{Situation: sit, Action: CoordAction{Action: action, N: 1}, Confidence: confidence, LimitBelow: true, OwnCode: true}
		for _, m := range mutate {
			m(&f)
		}
		return f
	}
	for name, c := range map[string]struct {
		f    PolicyFacts
		want string
	}{
		"safe at medium":            {facts(SitStageTimeout, ActApplyLimits, "medium"), ""},
		"safe at low":               {facts(SitStageTimeout, ActResume, "low"), "confiança baixa numa ação segura"},
		"judgment at high":          {facts(SitCycleLimit, ActMoreCycles, "high"), ""},
		"judgment at medium":        {facts(SitCycleLimit, ActMoreCycles, "medium"), "confiança média numa ação de julgamento"},
		"route at medium":           {facts(SitStageTimeout, ActNextRoute, "medium"), ""},
		"ask at medium":             {facts(SitStageTimeout, ActAskPerson, "medium"), "confiança média numa saída"},
		"give up at high":           {facts(SitStageTimeout, ActGiveUp, "high"), ""},
		"give up without condition": {facts(SitStageTimeout, ActGiveUp, "high", func(f *PolicyFacts) { f.GiveUp = "a causa não voltou o bastante" }), "a causa não voltou o bastante"},
		"limit not below":           {facts(SitStageTimeout, ActApplyLimits, "high", func(f *PolicyFacts) { f.LimitBelow = false }), "não é menor"},
		"same error":                {facts(SitStageTimeout, ActResume, "high", func(f *PolicyFacts) { f.SameError = true }), "igual ao anterior"},
		"ignore without proof":      {facts(SitPreexisting, ActDecidePreexisting, "high", func(f *PolicyFacts) { f.Unproven = 1 }), "falta a prova"},
		"unverifiable without code": {facts(SitUnverifiable, ActDecideUnverifiable, "high", func(f *PolicyFacts) { f.OwnCode = false }), "código próprio"},
		"cancel":                    {facts(SitStageTimeout, ActCancel, "high"), "sempre de uma pessoa"},
		"approve":                   {facts(SitAwaitingApproval, ActApproveProposal, "high"), "pessoa"},
		"not of the situation":      {facts(SitCycleLimit, ActApplyLimits, "high"), "não é possível nesta situação"},
	} {
		got := FullTrustRefuse(c.f)
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Fatalf("%s: %q", name, got)
		}
	}
}

// The ceilings reached: cycles and hours leave the exits acting, the actions stop everything; the route
// ceiling only the change of route; near says the next step reaches one.
func TestTrustCeilingsReached(t *testing.T) {
	c := DefaultTrustCeilings
	for name, x := range map[string]struct {
		n      TrustCounters
		key    string
		acting bool
	}{
		"none":            {TrustCounters{Cycle: 2, Actions: 1, Hours: 3}, "", true},
		"cycles":          {TrustCounters{Cycle: 6}, CeilingCycles, true},
		"hours":           {TrustCounters{Cycle: 1, Hours: 12.5}, CeilingHours, true},
		"actions":         {TrustCounters{Cycle: 6, Actions: 8}, CeilingActions, false},
		"actions per day": {TrustCounters{ActionsToday: 50}, CeilingActionsPerDay, false},
	} {
		key, reason, acting := c.CeilingReached(x.n)
		if key != x.key || acting != x.acting || (key != "" && !strings.Contains(reason, "teto de "+CeilingNames[key][:4])) {
			t.Fatal(name, key, reason, acting)
		}
	}
	if r := c.RouteCeiling(TrustCounters{RoutesToday: 10}); !strings.Contains(r, "10 de 10") {
		t.Fatal(r)
	}
	if r := (TrustCeilings{RoutesPerDay: 0}).RouteCeiling(TrustCounters{}); r == "" {
		t.Fatal("0 routes per day allows a route")
	}
	if near := c.CeilingNear(TrustCounters{Cycle: 5}); !strings.Contains(near, "ciclo 5 de 6") {
		t.Fatal(near)
	}
	if near := c.CeilingNear(TrustCounters{Cycle: 1, Actions: 1, Hours: 1}); near != "" {
		t.Fatal(near)
	}
	text := CountersText(c, TrustCounters{Cycle: 4, Actions: 3, Hours: 5.5, ActionsToday: 7, RoutesToday: 1})
	for _, want := range []string{"3 de 8 ações", "ciclo 4 de 6", "5,5 h de 12 h", "7 de 50 ações hoje", "1 de 10 trocas"} {
		if !strings.Contains(text, want) {
			t.Fatal(want, text)
		}
	}
}

// A ceiling of full trust leaves only the exits, like the last rung of the ladder, and says which.
func TestStopOptionsCeilingLeavesTheExits(t *testing.T) {
	o := StopOptions{Situation: SitStageTimeout, Occurrence: 1, Attempts: 3, Ceiling: "teto de ciclos: a demanda está no ciclo 6 de 6", GiveUp: GiveUpCheck{Allowed: true}}
	for _, a := range o.Actions() {
		if !o.exitsOnly(a) {
			t.Fatal("not an exit:", a, o.Actions())
		}
	}
	if r := o.Refusal(CoordAction{Action: ActResume}, "platform_limit"); !strings.Contains(r, "teto da confiança plena") || !strings.Contains(r, "ciclo 6 de 6") {
		t.Fatal(r)
	}
	if r := o.Refusal(CoordAction{Action: ActGiveUp, Text: "x"}, "platform_limit"); r != "" {
		t.Fatal(r)
	}
	if text := o.LadderText(); !strings.Contains(text, "TETO DA CONFIANÇA PLENA") || strings.Contains(text, "Ainda não tentado") {
		t.Fatal(text)
	}
	// Without the ladder (no ledger) the ceiling is still said.
	if text := (StopOptions{Situation: SitStageTimeout, Ceiling: "teto de horas"}).LadderText(); !strings.Contains(text, "teto de horas") {
		t.Fatal(text)
	}
	// Without a ceiling nothing changes.
	o.Ceiling = ""
	if r := o.Refusal(CoordAction{Action: ActResume}, "platform_limit"); r != "" {
		t.Fatal(r)
	}
}

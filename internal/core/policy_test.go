package core

import (
	"strings"
	"testing"
	"time"
)

func activeRule(sit Situation, action string, mutate ...func(*Policy)) Policy {
	p := Policy{ID: "p1", Situation: sit, Action: action, Mode: PolicyAlways, Scope: PolicyScope{ProductIDs: []string{"erp"}}, Enabled: true,
		AuthorizedBy: "Ana", AuthorizedAt: "2026-12-11T14:02:00Z"}
	if action == ActGuide {
		p.Conditions.Templates = []string{"Use a base de homologação."}
	}
	for _, m := range mutate {
		m(&p)
	}
	if err := NormalizePolicy(&p); err != nil {
		panic(err)
	}
	return p
}

// A rule takes only actions of the classes safe and judgment, in a situation the coordinator
// diagnoses; a decision of a person never takes one.
func TestPolicyRefusesDecisionsOfAPerson(t *testing.T) {
	for _, c := range []struct {
		sit    Situation
		action string
	}{
		{SitAwaitingApproval, ActApproveProposal}, {SitAwaitingApproval, ActReturnProposal}, {SitRuleBlocked, ActAcceptRule},
		{SitRuleBlocked, ActConvertRule}, {SitLinkPending, ActCreateLink}, {SitStageTimeout, ActCancel}, {SitStageTimeout, ActMove},
		{SitUsageLimit, ActResume}, {SitStageTimeout, ActMoreCycles}, {SitStageTimeout, "merge"},
	} {
		p := Policy{Situation: c.sit, Action: c.action, Mode: PolicyAlways}
		if err := NormalizePolicy(&p); err == nil {
			t.Fatalf("%s in %s accepted", c.action, c.sit)
		}
	}
	p := Policy{Situation: SitStageTimeout, Action: ActCancel, Mode: PolicyAlways}
	if err := NormalizePolicy(&p); err == nil || !strings.Contains(err.Error(), "Cancelar a demanda é sempre de uma pessoa") {
		t.Fatal(err)
	}
}

// The defaults are the smallest: once per demand, 20 per day, high confidence; what is not of the
// action is cleared, and ignoring a preexisting problem always asks a proof.
func TestPolicyDefaultsAndClosedConditions(t *testing.T) {
	p := Policy{Situation: SitStageTimeout, Action: ActApplyLimits, Mode: PolicyAlways, Conditions: PolicyConditions{MaxN: 3, Templates: []string{"x"}, OnlyIfLimitBelowProduct: true}}
	if err := NormalizePolicy(&p); err != nil {
		t.Fatal(err)
	}
	c := p.Conditions
	if c.MaxPerDemand != 1 || c.MaxPerDay != 20 || c.MinConfidence != "high" || c.MaxN != 0 || c.Templates != nil || !c.OnlyIfLimitBelowProduct || c.RequireProof {
		t.Fatalf("%+v", c)
	}
	pre := Policy{Situation: SitPreexisting, Action: ActDecidePreexisting, Mode: PolicyAlways}
	if err := NormalizePolicy(&pre); err != nil || !pre.Conditions.RequireProof {
		t.Fatalf("%+v %v", pre.Conditions, err)
	}
	guide := Policy{Situation: SitStageTimeout, Action: ActGuide, Mode: PolicyAlways}
	if err := NormalizePolicy(&guide); err == nil || !strings.Contains(err.Error(), "texto aprovado") {
		t.Fatal(err)
	}
	low := Policy{Situation: SitStageTimeout, Action: ActResume, Mode: PolicyAlways, Conditions: PolicyConditions{MinConfidence: "low"}}
	if err := NormalizePolicy(&low); err == nil {
		t.Fatal("low confidence accepted")
	}
	window := Policy{Situation: SitStageTimeout, Action: ActResume, Mode: PolicyAlways, Conditions: PolicyConditions{OnlyBetween: &PolicyWindow{From: "8:00", To: "18:00"}}}
	if err := NormalizePolicy(&window); err == nil {
		t.Fatal("a window out of HH:MM accepted")
	}
	never := Policy{Situation: SitStageTimeout, Action: ActResume, Mode: PolicyNever, Conditions: PolicyConditions{MaxPerDemand: 3}}
	if err := NormalizePolicy(&never); err != nil || never.Conditions.MaxPerDemand != 0 {
		t.Fatalf("%+v %v", never.Conditions, err)
	}
}

// Every condition that does not hold is a reason not to act, in words.
func TestPolicyRefuseByCondition(t *testing.T) {
	now := time.Date(2026, 12, 11, 15, 0, 0, 0, Zone())
	facts := func(action CoordAction) PolicyFacts {
		return PolicyFacts{Situation: SitStageTimeout, Action: action, Confidence: "high", ProductID: "erp", Kind: Bug, Now: now, LimitBelow: true}
	}
	limits := activeRule(SitStageTimeout, ActApplyLimits, func(p *Policy) { p.Conditions.OnlyIfLimitBelowProduct = true })
	if why := limits.Refuse(facts(CoordAction{Action: ActApplyLimits})); why != "" {
		t.Fatal(why)
	}
	cases := []struct {
		name string
		p    Policy
		f    func(*PolicyFacts)
		want string
	}{
		{"product", limits, func(f *PolicyFacts) { f.ProductID = "portal" }, "não cobre"},
		{"kind", activeRule(SitStageTimeout, ActApplyLimits, func(p *Policy) { p.Scope.Kinds = []string{Improvement} }), nil, "não cobre"},
		{"action", limits, func(f *PolicyFacts) { f.Action.Action = ActResume }, "não cobre"},
		{"confidence", limits, func(f *PolicyFacts) { f.Confidence = "medium" }, "confiança do diagnóstico (média)"},
		{"low even with medium", activeRule(SitStageTimeout, ActApplyLimits, func(p *Policy) { p.Conditions.MinConfidence = "medium" }), func(f *PolicyFacts) { f.Confidence = "low" }, "confiança"},
		{"per demand", limits, func(f *PolicyFacts) { f.UsesOnDemand = 1 }, "nesta demanda (o limite é 1)"},
		{"per day", limits, func(f *PolicyFacts) { f.UsesToday = 20 }, "hoje (o limite é 20 por dia)"},
		{"window", activeRule(SitStageTimeout, ActApplyLimits, func(p *Policy) { p.Conditions.OnlyBetween = &PolicyWindow{From: "08:00", To: "12:00"} }), nil, "fora do horário"},
		{"limit not below", limits, func(f *PolicyFacts) { f.LimitBelow = false }, "não é menor que o do cadastro"},
		{"revoked", activeRule(SitStageTimeout, ActApplyLimits, func(p *Policy) { p.RevokedAt, p.RevokedBy = Now(), "Bruno" }), nil, "revogada"},
		{"used once", activeRule(SitStageTimeout, ActApplyLimits, func(p *Policy) { p.Mode, p.UsedAt = PolicyOnce, Now() }), nil, "já foi usada"},
		{"ask", activeRule(SitStageTimeout, ActApplyLimits, func(p *Policy) { p.Mode = PolicyAsk }), nil, "não deixa"},
	}
	for _, c := range cases {
		f := facts(CoordAction{Action: ActApplyLimits})
		if c.f != nil {
			c.f(&f)
		}
		if why := c.p.Refuse(f); !strings.Contains(why, c.want) {
			t.Fatalf("%s: %q", c.name, why)
		}
	}
	cycles := activeRule(SitCycleLimit, ActMoreCycles, func(p *Policy) { p.Conditions.MaxN, p.Conditions.MaxTotalCycles = 1, 4 })
	f := facts(CoordAction{Action: ActMoreCycles, N: 2})
	f.Situation, f.Iteration = SitCycleLimit, 3
	if why := cycles.Refuse(f); !strings.Contains(why, "permite 1 de cada vez") {
		t.Fatal(why)
	}
	f.Action.N = 1
	if why := cycles.Refuse(f); why != "" {
		t.Fatal(why)
	}
	f.Iteration = 4
	if why := cycles.Refuse(f); !strings.Contains(why, "passaria de 4") {
		t.Fatal(why)
	}
	resume := activeRule(SitStageTimeout, ActResume)
	f = facts(CoordAction{Action: ActResume})
	f.SameError = true
	if why := resume.Refuse(f); !strings.Contains(why, "igual ao anterior") {
		t.Fatal(why)
	}
	guide := activeRule(SitStageTimeout, ActGuide)
	f = facts(CoordAction{Action: ActGuide, Text: "Use a base de homologação"})
	if why := guide.Refuse(f); !strings.Contains(why, "idêntico") {
		t.Fatal(why)
	}
	f.Action.Text = "Use a base de homologação."
	if why := guide.Refuse(f); why != "" {
		t.Fatal(why)
	}
	pre := activeRule(SitPreexisting, ActDecidePreexisting)
	f = facts(CoordAction{Action: ActDecidePreexisting, Choices: []string{PreexistingIgnore}})
	f.Situation, f.Unproven = SitPreexisting, 1
	if why := pre.Refuse(f); !strings.Contains(why, "falta a prova") {
		t.Fatal(why)
	}
	// A rule edited by hand into a decision of a person does not act either.
	human := limits
	human.Action, human.Situation = ActApproveProposal, SitAwaitingApproval
	g := facts(CoordAction{Action: ActApproveProposal})
	g.Situation = SitAwaitingApproval
	if why := human.Refuse(g); why == "" {
		t.Fatal("a decision of a person acted")
	}
}

// A window over midnight holds across it, in the zone of the installation.
func TestPolicyWindowOverMidnight(t *testing.T) {
	w := PolicyWindow{From: "22:00", To: "07:00"}
	at := func(h, m int) time.Time { return time.Date(2026, 12, 11, h, m, 0, 0, Zone()) }
	for h, want := range map[int]bool{23: true, 3: true, 7: false, 12: false, 22: true} {
		if w.Holds(at(h, 0)) != want {
			t.Fatalf("%d:00", h)
		}
	}
}

// The rule in words, as the screen and the dossier show it.
func TestPolicyInWords(t *testing.T) {
	p := activeRule(SitStageTimeout, ActApplyLimits)
	got := PolicySummary(p, map[string]string{"erp": "ERP Desktop"})
	if !strings.HasPrefix(got, "Quando a etapa esgota o tempo, o coordenador pode aplicar os limites de tempo do cadastro e retomar, sem perguntar · ERP Desktop") ||
		!strings.Contains(got, "até 1 vez por demanda e 20 por dia · confiança alta · autorizada por Ana em 11 dez") {
		t.Fatal(got)
	}
	if PolicyTag(p) != "Sempre" {
		t.Fatal(PolicyTag(p))
	}
	never := p
	never.Mode = PolicyNever
	if RuleText(never) != "Quando a etapa esgota o tempo, o coordenador não recomenda aplicar os limites de tempo do cadastro e retomar." {
		t.Fatal(RuleText(never))
	}
}

// The proof: the same failure twice proves; passing twice does not; one of each is unstable; time
// or infrastructure, or another failure, are inconclusive.
func TestClassifyProof(t *testing.T) {
	run := func(results ...string) []ProofRun {
		out := []ProofRun{}
		for i, r := range results {
			out = append(out, ProofRun{Attempt: i + 1, Check: "unit", Result: r})
		}
		return out
	}
	for _, c := range []struct {
		runs []ProofRun
		want string
	}{
		{run(ProofSame, ProofSame), ProofProven},
		{run(ProofPassed, ProofPassed), ProofNotProven},
		{run(ProofSame, ProofPassed), ProofUnstable},
		{run(ProofPassed, ProofSame), ProofUnstable},
		{run(ProofSame, ProofNone), ProofInconclusive},
		{run(ProofSame, ProofOther), ProofInconclusive},
		{run(ProofSame), ProofInconclusive},
		{append(run(ProofSame, ProofSame), ProofRun{Attempt: 2, Check: "e2e", Result: ProofNone}), ProofInconclusive},
	} {
		if got, _ := ClassifyProof(c.runs); got != c.want {
			t.Fatalf("%+v: %s", c.runs, got)
		}
	}
	if got := ProofText(&Proof{Status: ProofProven, TargetSHA: "abcdef123456"}); got != "Provado: acontece sem a demanda (2 de 2 execuções no commit de destino abcdef1)." {
		t.Fatal(got)
	}
}

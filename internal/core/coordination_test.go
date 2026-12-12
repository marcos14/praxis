package core

import (
	"strings"
	"testing"
)

func TestClassifyIsDeterministic(t *testing.T) {
	failed := func(msg string) Demand { return Demand{Status: "failed", Error: msg} }
	cases := []struct {
		d    Demand
		want Situation
	}{
		{Demand{Status: AwaitingApproval}, SitAwaitingApproval},
		{Demand{Status: RuleBlocked}, SitRuleBlocked},
		{Demand{Status: LinkPending}, SitLinkPending},
		{Demand{Status: PreexistingPending}, SitPreexisting},
		{Demand{Status: "failed", CycleLimit: true, Error: "Limite de ciclos atingido. A homologação reprovou."}, SitCycleLimit},
		{Demand{Status: "failed", Impasse: true, Error: "As etapas pedem coisas opostas."}, SitCycleLimit},
		{failed("limite de tempo da etapa esgotado (60 min)"), SitStageTimeout},
		{failed("limite de tempo da verificação esgotado (Compilar, 10 min)"), SitCheckTimeout},
		{failed("agente não conseguiu comprovar a entrega: sem captura"), SitNotProven},
		{failed("parecer inválido: falta o campo verdict"), SitReportRejected},
		{failed("container terminou com erro (exit 137)"), SitInfra},
		{failed("algo inesperado aconteceu"), SitOther},
	}
	for _, c := range cases {
		for i := 0; i < 3; i++ {
			if got := Classify(c.d, "", nil); got != c.want {
				t.Fatalf("Classify(%q, %q) = %q, want %q", c.d.Status, c.d.Error, got, c.want)
			}
		}
	}
	// Phase 0 resolves these by itself: no coordination.
	for _, s := range []Situation{SitUsageLimit, SitCredential, ""} {
		if s.Coordinated() {
			t.Fatalf("%q must not be coordinated", s)
		}
	}
	for _, s := range []Situation{SitStageTimeout, SitCycleLimit, SitAwaitingApproval, SitInfra, SitOther} {
		if !s.Coordinated() {
			t.Fatalf("%q must be coordinated", s)
		}
	}
}

func TestRiskClassesComeFromTheServer(t *testing.T) {
	for action, want := range map[string]string{
		ActApplyLimits: RiskSafe, ActResume: RiskSafe, ActRefreshSources: RiskSafe, ActPause: RiskSafe,
		ActDecidePreexisting: RiskJudgment, ActMoreCycles: RiskJudgment, ActGuide: RiskJudgment, ActProvePreexisting: RiskJudgment, ActIncludeSource: RiskJudgment,
		ActApproveProposal: RiskHuman, ActAcceptRule: RiskHuman, ActCreateLink: RiskHuman,
	} {
		if got := RiskOf(action); got != want {
			t.Fatalf("RiskOf(%s) = %s, want %s", action, got, want)
		}
	}
	for _, s := range []Situation{SitAwaitingApproval, SitRuleBlocked, SitLinkPending} {
		if !s.HumanOnly() || len(SituationActions(s)) != 1 || SituationActions(s)[0] != ActNone {
			t.Fatalf("%s must be of a person only, with no action: %v", s, SituationActions(s))
		}
	}
}

func answer(sit Situation, action CoordAction) *CoordinationAnswer {
	return &CoordinationAnswer{Situation: sit, Diagnosis: "A etapa passou do limite.", RootCause: RootCause{Kind: "platform_limit", Explanation: "limite antigo", Evidence: []string{"demanda: 60 min"}},
		Recommendation: Recommendation{Action: action, Why: "o trabalho avançava", Expected: "termina", Risk: "pode estourar"}, Confidence: "high"}
}

func TestValidateCoordination(t *testing.T) {
	ok := []struct {
		sit     Situation
		act     CoordAction
		pending int
	}{
		{SitStageTimeout, CoordAction{Action: ActApplyLimits, DemandID: "d1"}, 0},
		{SitCycleLimit, CoordAction{Action: ActMoreCycles, DemandID: "d1", N: 2, Text: "Foque no cálculo do vencimento."}, 0},
		{SitPreexisting, CoordAction{Action: ActDecidePreexisting, DemandID: "d1", Choices: []string{"ignore", "resolve"}}, 2},
		{SitAwaitingApproval, CoordAction{Action: ActNone, DemandID: "d1"}, 0},
		{SitOther, CoordAction{Action: ActGuide, DemandID: "d1", Text: "Use a base de homologação."}, 0},
	}
	for _, c := range ok {
		a := answer(c.sit, c.act)
		if err := ValidateCoordination(a, c.sit, "d1", c.pending); err != nil {
			t.Fatalf("%s/%s: %v", c.sit, c.act.Action, err)
		}
	}
	// Normalized: parameters that the action does not take are dropped.
	a := answer(SitStageTimeout, CoordAction{Action: ActApplyLimits, DemandID: "d1", N: 3, Text: "x", Choices: []string{"ignore"}})
	if err := ValidateCoordination(a, SitStageTimeout, "d1", 0); err != nil || a.Recommendation.Action.N != 0 || a.Recommendation.Action.Text != "" || a.Recommendation.Action.Choices != nil {
		t.Fatalf("not normalized: %v %+v", err, a.Recommendation.Action)
	}
	bad := []struct {
		name    string
		a       *CoordinationAnswer
		sit     Situation
		pending int
		want    string
	}{
		{"other situation", answer(SitOther, CoordAction{Action: ActResume, DemandID: "d1"}), SitStageTimeout, 0, ""},
		{"other demand", answer(SitStageTimeout, CoordAction{Action: ActResume, DemandID: "d2"}), SitStageTimeout, 0, ""},
		{"action out of the situation", answer(SitStageTimeout, CoordAction{Action: ActMoreCycles, DemandID: "d1", N: 1, Text: "x"}), SitStageTimeout, 0, ""},
		{"prove without a pending problem", answer(SitPreexisting, CoordAction{Action: ActProvePreexisting, DemandID: "d1"}), SitPreexisting, 0, ""},
		{"human only recommends nothing", answer(SitAwaitingApproval, CoordAction{Action: ActApproveProposal, DemandID: "d1"}), SitAwaitingApproval, 0, ""},
		{"cycles without text", answer(SitCycleLimit, CoordAction{Action: ActMoreCycles, DemandID: "d1", N: 1}), SitCycleLimit, 0, ""},
		{"cycles out of range", answer(SitCycleLimit, CoordAction{Action: ActMoreCycles, DemandID: "d1", N: 4, Text: "x"}), SitCycleLimit, 0, ""},
		{"guide without text", answer(SitOther, CoordAction{Action: ActGuide, DemandID: "d1"}), SitOther, 0, ""},
		{"choices count", answer(SitPreexisting, CoordAction{Action: ActDecidePreexisting, DemandID: "d1", Choices: []string{"ignore"}}), SitPreexisting, 2, ""},
		{"choice value", answer(SitPreexisting, CoordAction{Action: ActDecidePreexisting, DemandID: "d1", Choices: []string{"skip"}}), SitPreexisting, 1, ""},
		{"no diagnosis", func() *CoordinationAnswer {
			a := answer(SitStageTimeout, CoordAction{Action: ActResume, DemandID: "d1"})
			a.Diagnosis = " "
			return a
		}(), SitStageTimeout, 0, ""},
		{"confidence", func() *CoordinationAnswer {
			a := answer(SitStageTimeout, CoordAction{Action: ActResume, DemandID: "d1"})
			a.Confidence = "certain"
			return a
		}(), SitStageTimeout, 0, ""},
		{"alternatives", func() *CoordinationAnswer {
			a := answer(SitStageTimeout, CoordAction{Action: ActResume, DemandID: "d1"})
			a.Alternatives = make([]Discarded, 4)
			return a
		}(), SitStageTimeout, 0, ""},
		{"nil", nil, SitStageTimeout, 0, ""},
	}
	for _, c := range bad {
		if err := ValidateCoordination(c.a, c.sit, "d1", c.pending); err == nil {
			t.Fatalf("%s: accepted", c.name)
		} else if c.want != "" && !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s: %v", c.name, err)
		}
	}
}

func TestAgrees(t *testing.T) {
	rec := CoordAction{Action: ActMoreCycles, N: 2, Text: "a"}
	if !Agrees(rec, CoordAction{Action: ActMoreCycles, N: 5, Text: "b"}) {
		t.Fatal("more cycles agrees with any n")
	}
	if Agrees(rec, CoordAction{Action: ActGuide}) {
		t.Fatal("another action agrees")
	}
	pre := CoordAction{Action: ActDecidePreexisting, Choices: []string{"ignore", "resolve"}}
	if !Agrees(pre, CoordAction{Action: ActDecidePreexisting, Choices: []string{"ignore", "resolve"}}) || Agrees(pre, CoordAction{Action: ActDecidePreexisting, Choices: []string{"resolve", "resolve"}}) {
		t.Fatal("preexisting agrees only with the same choices")
	}
	if !Agrees(CoordAction{Action: ActApplyLimits}, CoordAction{Action: ActApplyLimits}) {
		t.Fatal("the same action agrees")
	}
}

// Phase 2 accepts auto: it diagnoses as shadow does and acts only under an authorization.
func TestSettingsOfTheCoordinatorModes(t *testing.T) {
	s := DefaultSettings
	s.CoordinatorMode = "sozinho"
	if err := s.Validate(); err == nil || !strings.Contains(err.Error(), "use off, shadow ou auto") {
		t.Fatalf("unknown mode accepted: %v", err)
	}
	s.CoordinatorMode = CoordinatorAuto
	if err := s.Validate(); err != nil || !s.Shadow() || !s.Auto() {
		t.Fatalf("auto refused: %v", err)
	}
	s.CoordinatorActionsPerDemand = 21
	if err := s.Validate(); err == nil {
		t.Fatal("ceiling of actions per demand above 20")
	}
	s.CoordinatorActionsPerDemand = 0
	s.CoordinatorMode = CoordinatorShadow
	if err := s.Validate(); err != nil || !s.Shadow() || s.Auto() {
		t.Fatalf("shadow refused: %v", err)
	}
	var zero Settings
	if zero.Shadow() || zero.Mode() != CoordinatorOff {
		t.Fatal("the zero value must be off")
	}
	d, h, m := zero.CoordinatorCeilings()
	if d != 10 || h != 30 || m != 10 {
		t.Fatalf("default ceilings %d %d %d", d, h, m)
	}
	if pd, pday := zero.CoordinatorActionCeilings(); pd != 5 || pday != 50 || zero.Auto() {
		t.Fatalf("default ceilings of the actions %d %d", pd, pday)
	}
}

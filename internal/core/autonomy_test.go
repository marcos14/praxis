package core

import (
	"strings"
	"testing"
)

func TestSeparateSwitch(t *testing.T) {
	s := DefaultSettings
	if !s.SeparateOn() || s.Validate() != nil {
		t.Fatal("on by default")
	}
	s.PreexistingSeparate = "off"
	if s.SeparateOn() || s.Validate() != nil {
		t.Fatal("off")
	}
	s.PreexistingSeparate = "talvez"
	if s.Validate() == nil {
		t.Fatal("accepted an invalid value")
	}
	if SeparateApplies(Demand{Kind: Test}) || !SeparateApplies(Demand{Kind: Bug}) || SeparateStage(Analysis) || !SeparateStage(Review) {
		t.Fatal("applies")
	}
}

func TestSplitPreexisting(t *testing.T) {
	gate, agent := SplitPreexisting([]Preexisting{{Problem: "a"}, {Problem: "b", Checks: []string{"unit"}}, {Problem: "c", Cases: []string{"x"}}})
	if len(gate) != 2 || len(agent) != 1 || agent[0].Problem != "a" {
		t.Fatal(gate, agent)
	}
}

// The duplicate rule: the same place, normalized, and half the words of the problem in common.
func TestSameProblem(t *testing.T) {
	card := FollowUp{Key: FollowUpKey("Tela de relatórios"), ProblemKey: FollowUpKey("A tela de relatórios não abre no ambiente de teste")}
	for _, c := range []struct {
		where, problem string
		same           bool
	}{
		{"tela de relatórios.", "A tela de relatórios não abre no ambiente de teste (erro 500)", true},
		{"  TELA   de relatórios ", "A tela de relatórios não abre no ambiente de teste", true},
		{"Tela de relatórios", "O total do rodapé soma em dobro", false},
		{"src/relatorios/tela.js", "A tela de relatórios não abre no ambiente de teste", false},
		// Without a place on one side, only the same problem.
		{"", "A tela de relatórios não abre no ambiente de teste", true},
		{"", "A tela de relatórios não abre", false},
	} {
		if got := SameProblem(card, c.where, c.problem); got != c.same {
			t.Errorf("%q %q: %v", c.where, c.problem, got)
		}
	}
	// Without a place, only the same problem.
	bare := FollowUp{ProblemKey: FollowUpKey("Falha ao abrir")}
	if !SameProblem(bare, "", "falha ao abrir.") || SameProblem(bare, "", "Falha ao abrir a tela") {
		t.Fatal("without a place")
	}
	if FollowUpKey(`.\src\App.js.`) != "src/app.js" {
		t.Fatal(FollowUpKey(`.\src\App.js.`))
	}
}

// A finding that waited for the decision of a person is separated; the others stay.
func TestSeparateFindings(t *testing.T) {
	fs := []Finding{{ID: "A", Kind: "preexisting", State: "pending_decision"}, {ID: "B", Kind: "defect", State: "open"}}
	out, changed := SeparateFindings(fs)
	if out[0].State != FindingSeparated || out[1].State != "open" || len(changed) != 1 || fs[0].State != "pending_decision" {
		t.Fatal(out, changed)
	}
	out[0].Title, out[0].Criterion, out[0].Reproduce, out[0].Discovery = "t", "c", "r", "late_discovery"
	if err := ValidateFindings(out[:1]); err != nil {
		t.Fatal(err)
	}
	// A separated finding does not hold an approval.
	if _, err := ConsolidateFindings(nil, Report{Verdict: "passed", FindingDetails: out[:1]}, Testing); err != nil {
		t.Fatal(err)
	}
}

// A reservation holds in the cycle it was accepted in: it exempts the criterion from the book, makes the
// delivery a human check and goes to the PR/MR.
func TestReservationHoldsInItsCycle(t *testing.T) {
	d := Demand{Acceptance: "- Exporta o cliente.\n- Mostra o total.", Iteration: 2}
	d.Autonomy = &AutoDecisions{Problems: []SeparatedProblem{{ID: "P1", Preexisting: Preexisting{Problem: "A tela não abre", BaseEvidence: "base.txt"}, RunID: "r1", Verified: true, FollowRef: "X-A1"}},
		Reservations: []CriterionReservation{{Criterion: "CA2", Text: "Mostra o total.", Problem: "P1", State: ReservationAccepted, Iteration: 2}}}
	if !HumanCheck(d) || len(ReservedCriteria(d)) != 1 || !criterionReserved(d, "ca2") || NothingProved(d) {
		t.Fatal("reservation")
	}
	s := HumanCheckSection(d)
	if !strings.Contains(s, "**CA2: Mostra o total.** (com ressalva") || !strings.Contains(s, "Card de acompanhamento: X-A1") || !strings.Contains(s, "problema anterior à demanda") {
		t.Fatal(s)
	}
	if !strings.Contains(HumanCheckText(d, "Demanda", "PR"), "CA2: Mostra o total.") {
		t.Fatal(HumanCheckText(d, "Demanda", "PR"))
	}
	d.Iteration = 3
	if HumanCheck(d) || criterionReserved(d, "CA2") {
		t.Fatal("a reservation of another cycle holds")
	}
	d.Iteration = 2
	d.Autonomy.Reservations = append(d.Autonomy.Reservations, CriterionReservation{Criterion: "CA1", Problem: "P1", State: ReservationAccepted, Iteration: 2})
	if !NothingProved(d) {
		t.Fatal("nothing proved")
	}
}

// The section of the PR/MR: each decision, with the problem and its card.
func TestAutonomySection(t *testing.T) {
	d := Demand{}
	if AutonomySection(d) != "" {
		t.Fatal("section without decisions")
	}
	d.Autonomy = &AutoDecisions{Problems: []SeparatedProblem{{ID: "P1", Preexisting: Preexisting{Problem: "A tela não abre", Where: "Tela de relatórios"}}}}
	x := AddAutoDecision(&d, AutoDecision{Kind: AutoSeparate, Stage: Testing, Iteration: 1, Problem: "P1", FollowRef: "X-A1", Text: "Tratado separadamente."})
	if x.ID != "D1" {
		t.Fatal(x.ID)
	}
	s := AutonomySection(d)
	for _, want := range []string{"## Decisões tomadas sem uma pessoa", "**D1 · Testes, ciclo 1 · problema anterior tratado separadamente", "Problema P1: A tela não abre (onde: Tela de relatórios).", "Card de acompanhamento: X-A1 (em espera, aberto pelo Praxis)."} {
		if !strings.Contains(s, want) {
			t.Fatalf("without %q:\n%s", want, s)
		}
	}
	for i := 0; i < MaxAutonomyInPR+5; i++ {
		AddAutoDecision(&d, AutoDecision{Kind: AutoObservation, Stage: Review, Iteration: 1, Text: "Observação."})
	}
	if s := AutonomySection(d); strings.Count(s, "\n- **D") != MaxAutonomyInPR || !strings.Contains(s, "e mais 6 decisão(ões) anteriores") {
		t.Fatal(s)
	}
}

// The cause of each stop: after the analysis, only scope, access and cost are kept.
func TestStopCause(t *testing.T) {
	for _, c := range []struct {
		kind, message string
		after         bool
		want          string
	}{
		{"error", "Limite de tempo da etapa atingido", false, CauseAnalysis},
		{AwaitingApproval, "", true, CauseAnalysis},
		{LinkPending, "", true, CauseAnalysis},
		{RuleBlocked, "muda a regra", true, CauseScope},
		{PrerequisitesPending, "base ausente", true, CauseAccess},
		{"cycle_limit", "Limite de ciclos atingido.", true, CauseCost},
		{"impasse", "impasse", true, CauseOther},
		{PreexistingPending, "problema", true, CauseOther},
		{UnverifiablePending, "critério", true, CauseOther},
		{"error", AccessStopPrefix + "nenhum critério", true, CauseAccess},
		{"error", "limite de tempo da etapa atingido", true, CauseCost},
		{"error", "usage limit reached", true, CauseAccess},
		{"error", "parecer inválido: falta o resumo", true, CausePlatform},
		{"error", "agente não conseguiu comprovar a entrega: x", true, CauseOther},
		{"error", "conflito com a branch de destino", true, CauseOther},
		{"error", "o harness terminou com erro", true, CausePlatform},
	} {
		if got := StopCause(c.kind, c.message, c.after); got != c.want {
			t.Errorf("%s %q %v: %s, want %s", c.kind, c.message, c.after, got, c.want)
		}
	}
}

// Adjustment of the form of the report (4a1): an observation asks only for its identifier and title;
// what returns the demand asks for everything, as before.
func TestObservationAsksOnlyIDAndTitle(t *testing.T) {
	obs := []Finding{{ID: "OBS-01", Title: "Fonte do rodapé", Kind: "observation", State: "confirmed"}}
	if err := ValidateFindings(obs); err != nil {
		t.Fatal(err)
	}
	out, err := ConsolidateFindings(nil, Report{Verdict: "passed", FindingDetails: obs}, Testing)
	if err != nil || out[0].Discovery != "observation" || out[0].State != "confirmed" {
		t.Fatal(out, err)
	}
	if ValidateFindings([]Finding{{ID: "OBS-02", Kind: "observation"}}) == nil {
		t.Fatal("an observation without a title")
	}
	if ValidateFindings([]Finding{{ID: "D-1", Title: "t", Kind: "defect", State: "open", Discovery: "late_discovery"}}) == nil {
		t.Fatal("a defect without criterion and reproduction")
	}
	if _, err := ConsolidateFindings(nil, Report{Verdict: "passed", FindingDetails: []Finding{{ID: "D-1", Title: "t", Criterion: "c", Reproduce: "r", Kind: "defect", State: "confirmed", Discovery: "late_discovery", Evidence: "x"}}}, Testing); err == nil {
		t.Fatal("a defect confirmed without its evidence")
	}
}

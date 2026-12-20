package core

import (
	"fmt"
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

// The wheres of a real case (20/12/2026): the same screen, file and line written three ways.
var realWheres = []string{
	"Tela de itens (campo 'Buscar por nome ou código' e botão Buscar): public/index.html, função carregar, linha 46, que veio da branch de destino; a API GET /api/itens em src/servidor.js, linha 46, lê só 'busca'.",
	"Tela de itens (campo 'Buscar por nome ou código' e botão Buscar): public/index.html, função carregar, linha 46, que veio da branch de destino; a API GET /api/itens em src/servidor.js, linha 46, lê só o parâmetro 'busca'.",
	"Tela de itens (campo 'Buscar por nome ou código' e botão Buscar): public/index.html, função carregar, linha 46, que veio da branch de destino; a API GET /api/itens em src/servidor.js, linha 46, lê só o parâmetro busca",
}

const realProblem = "A página envia a busca no parâmetro 'filtro' (/api/itens?filtro=...), mas a API só lê o parâmetro 'busca'. Com isso, a busca da página não filtra nada e a tabela sempre mostra todos os itens, com acento ou sem acento."

// The duplicate rule between demands (revised on 20/12/2026): the same normalized problem alone; or a
// similar problem in a similar place, by words in common, never by equal text.
func TestSameProblem(t *testing.T) {
	card := FollowUp{Key: FollowUpKey("Tela de relatórios"), ProblemKey: FollowUpKey("A tela de relatórios não abre no ambiente de teste")}
	for _, c := range []struct {
		where, problem string
		same           bool
	}{
		{"tela de relatórios.", "A tela de relatórios não abre no ambiente de teste (erro 500)", true},
		{"  TELA   de relatórios ", "A tela de relatórios não abre no ambiente de teste", true},
		{"Tela de relatórios do sistema, menu Relatórios", "A tela de relatórios não abre no ambiente de teste de novo", true},
		// The same place with another problem.
		{"Tela de relatórios", "O total do rodapé soma em dobro", false},
		// A similar problem in a place without a word in common.
		{"Cadastro de clientes, botão Salvar", "A tela de relatórios não abre no ambiente de teste de novo", false},
		// The same normalized problem matches alone, whatever the place.
		{"src/financeiro/caixa.js", "A tela de relatórios não abre no ambiente de teste", true},
		{"", "A tela de relatórios não abre no ambiente de teste", true},
		{"", "A tela de relatórios não abre", false},
	} {
		if got := SameProblem(card, c.where, c.problem); got != c.same {
			t.Errorf("%q %q: %v", c.where, c.problem, got)
		}
	}
	// The three wheres of the real case match one another, with the problem written again.
	for i, a := range realWheres {
		for j, b := range realWheres {
			f := FollowUp{Key: FollowUpKey(a), ProblemKey: FollowUpKey(realProblem + " ")}
			if !SameProblem(f, b, realProblem) || !SameProblem(FollowUp{Key: FollowUpKey(a), ProblemKey: FollowUpKey("A busca da página manda o parâmetro filtro e a API só lê busca: a tabela mostra todos os itens")}, b, "A página manda a busca no parâmetro filtro, mas a API lê só busca; a tabela mostra sempre todos os itens") {
				t.Errorf("where %d and %d do not match", i, j)
			}
		}
	}
	// The same place of the real case with another problem does not.
	if SameProblem(FollowUp{Key: FollowUpKey(realWheres[0]), ProblemKey: FollowUpKey(realProblem)}, realWheres[1], "O botão Buscar fica desabilitado depois da primeira busca") {
		t.Error("another problem in the same place")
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

// Inside one demand the place does not count: the same or a similar problem is the same.
func TestSameDemandProblem(t *testing.T) {
	old := SeparatedProblem{ID: "P1", Preexisting: Preexisting{Problem: realProblem, Where: realWheres[0]}}
	if !SameDemandProblem(old, realProblem) || !SameDemandProblem(old, realProblem+" Confirmado de novo.") || SameDemandProblem(old, "O botão Buscar fica desabilitado depois da primeira busca") {
		t.Fatal("same problem in the demand")
	}
}

// A criterion of the proposal that only repeats one of the request goes with it in one line.
func TestRepeatedProposalCriterion(t *testing.T) {
	d := Demand{Acceptance: "- A busca acha \"Caixa de maçã\".\n- Mostra o total.", Status: "running", Proposal: &DemandProposal{Proposal: Proposal{AcceptanceCriteria: []string{"CA1: A busca acha 'Caixa de maçã'.", "O total aparece no rodapé."}}, ApprovedBy: "Ana", ApprovedAt: "2026-12-20T10:00:00Z"}}
	if ca, ok := RepeatOf(d, "CP1"); !ok || ca != "CA1" {
		t.Fatal(ca, ok)
	}
	if _, ok := RepeatOf(d, "CP2"); ok {
		t.Fatal("CP2 repeats nothing")
	}
	if got := strings.Join(CriteriaNames(d, []string{"CA1", "CP1", "CP2"}), "; "); got != "CA1 (e CP1, que o repete); CP2" {
		t.Fatal(got)
	}
	if got := strings.Join(CriteriaNames(d, []string{"CP1"}), "; "); got != "CP1" {
		t.Fatal(got)
	}
}

// One line per problem and entry: the separation with its reservation and the finding of the same
// entry; the confirmation of a later entry in its own line.
func TestAutonomySectionGroupsAnEntry(t *testing.T) {
	d := Demand{Acceptance: "- Um.\n- Dois.\n- Três."}
	d.Autonomy = &AutoDecisions{Problems: []SeparatedProblem{{ID: "P1", Preexisting: Preexisting{Problem: "A busca não filtra", Where: "Tela de itens"}, FollowRef: "X-A1"}}}
	for _, x := range []AutoDecision{
		{Kind: AutoFindingSeparate, Stage: Development, Iteration: 1, RunID: "r1", Text: "Achado(s) PRE-FILTRO registrado(s)."},
		{Kind: AutoSeparate, Stage: Development, Iteration: 1, RunID: "r1", Problem: "P1", FollowRef: "X-A1", Text: "Tratado separadamente: card X-A1."},
		{Kind: AutoReservePending, Stage: Development, Iteration: 1, RunID: "r1", Problem: "P1", Criteria: []string{"CA3"}, Text: "x"},
		{Kind: AutoConfirm, Stage: Testing, Iteration: 1, RunID: "r2", Problem: "P1", FollowRef: "X-A1", Text: "Confirmou o problema P1."},
		{Kind: AutoReserve, Stage: Testing, Iteration: 1, RunID: "r2", Problem: "P1", Criteria: []string{"CA3"}, Text: "x"},
		{Kind: AutoConfirm, Stage: Review, Iteration: 1, RunID: "r3", Problem: "P1", FollowRef: "X-A1", Text: "Confirmou o problema P1."},
	} {
		AddAutoDecision(&d, x)
	}
	s := AutonomySection(d)
	if n := strings.Count(s, "\n- **D"); n != 3 || !strings.Contains(s, "**D1, D2, D3 · Desenvolvimento") || !strings.Contains(s, "Critério(s) CA3 não provado(s) nesta entrada") || !strings.Contains(s, "Critério(s) CA3 com ressalva") || strings.Count(s, "A busca não filtra") != 1 {
		t.Fatal(s)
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
	if s := AutonomySection(d); strings.Count(s, "\n- **D") != MaxAutonomyInPR || !strings.Contains(s, "e mais 6 linha(s) de decisões anteriores") {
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

// A record written before the correction of 20/12/2026 (the real case: three problems, three cards,
// eleven decisions, one per criterion) loads as it is and shows one line per problem and entry.
func TestOldRecordOfTheSameProblemLoadsAsItIs(t *testing.T) {
	d := Demand{Acceptance: "- Um.\n- Dois.\n- Três."}
	d.Autonomy = &AutoDecisions{}
	for i, stage := range []Stage{Development, Testing, Review} {
		id, run, ref := fmt.Sprintf("P%d", i+1), fmt.Sprintf("r%d", i+1), fmt.Sprintf("X-A%d", i+1)
		d.Autonomy.Problems = append(d.Autonomy.Problems, SeparatedProblem{ID: id, Preexisting: Preexisting{Problem: realProblem, Where: realWheres[i], Criteria: []string{"CA3", "CP3"}}, Stage: stage, RunID: run, Verified: true, FollowRef: ref})
		kind := AutoReserve
		if stage == Development {
			kind = AutoReservePending
		}
		if stage != Testing {
			AddAutoDecision(&d, AutoDecision{Kind: AutoFindingSeparate, Stage: stage, Iteration: 1, RunID: run, Text: "Achado(s) PRE-FILTRO registrado(s)."})
		}
		AddAutoDecision(&d, AutoDecision{Kind: AutoSeparate, Stage: stage, Iteration: 1, RunID: run, Problem: id, Criteria: []string{"CA3", "CP3"}, FollowRef: ref, Text: "Tratado separadamente."})
		for _, c := range []string{"CA3", "CP3"} {
			AddAutoDecision(&d, AutoDecision{Kind: kind, Stage: stage, Iteration: 1, RunID: run, Problem: id, Criteria: []string{c}, FollowRef: ref, Text: "x"})
		}
	}
	if len(d.Autonomy.Decisions) != 11 {
		t.Fatal(len(d.Autonomy.Decisions))
	}
	if s := AutonomySection(d); strings.Count(s, "\n- **D") != 3 || !strings.Contains(s, "**D1, D2, D3, D4 · Desenvolvimento") {
		t.Fatal(s)
	}
}

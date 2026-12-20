package core

import (
	"errors"
	"strconv"
	"strings"
	"testing"
)

// facts answers the rule from fixed sets: files of the output, lines the diff added and lines of
// the base.
type facts struct {
	files       map[string]bool
	added, base map[string]bool
}

func (f facts) OutputFile(name string) bool          { return f.files[name] }
func (f facts) AddedLine(path string, line int) bool { return f.added[path+":"+strconv.Itoa(line)] }
func (f facts) BaseLine(path string, line int) bool  { return f.base[path+":"+strconv.Itoa(line)] }

func TestAcceptanceItemsKeepStableIDs(t *testing.T) {
	cases := []struct {
		text string
		want []string
	}{
		{"Critérios de aceite:\n- A baixa maior que o saldo é recusada.\n- O saldo não muda\n  quando a baixa é recusada.\n* [x] A mensagem diz o saldo.", []string{"A baixa maior que o saldo é recusada.", "O saldo não muda quando a baixa é recusada.", "A mensagem diz o saldo."}},
		{"1. Primeiro\n2) Segundo\na) Terceiro", []string{"Primeiro", "Segundo", "Terceiro"}},
		{"Linha um\n\nLinha dois", []string{"Linha um", "Linha dois"}},
		{"Um texto só, sem marcadores.", []string{"Um texto só, sem marcadores."}},
	}
	for _, c := range cases {
		items := AcceptanceItems(Demand{Title: "Baixa", Acceptance: c.text})
		if len(items) != len(c.want) {
			t.Fatalf("%q: %+v", c.text, items)
		}
		for i, it := range items {
			if it.ID != "CA"+string(rune('1'+i)) || it.Source != "request" || it.Text != c.want[i] {
				t.Fatalf("%q: %+v", c.text, items)
			}
		}
	}
	// Above the ceiling, the whole text is one criterion; without any, the request itself is CA1.
	long := strings.Repeat("- item\n", maxAcceptanceItems+1)
	if items := AcceptanceItems(Demand{Acceptance: long}); len(items) != 1 || items[0].Text != strings.TrimSpace(long) {
		t.Fatal(items)
	}
	if items := AcceptanceItems(Demand{Title: "Recusar baixa"}); len(items) != 1 || items[0].ID != "CA1" || !strings.Contains(items[0].Text, "Recusar baixa") {
		t.Fatal(items)
	}
	// The proposal approved by a person and the problems a person decided to resolve.
	d := Demand{Acceptance: "- A", Proposal: &DemandProposal{Proposal: Proposal{AcceptanceCriteria: []string{"B", " ", "C"}}, ApprovedAt: Now()}}
	d.Preexisting = &PreexistingBlock{Items: []PreexistingItem{{Preexisting: Preexisting{Problem: "ignorado"}, Decision: PreexistingIgnore}, {Preexisting: Preexisting{Problem: "resolver"}, Decision: PreexistingResolve}}}
	ids := []string{}
	for _, it := range AcceptanceItems(d) {
		ids = append(ids, it.ID)
	}
	if strings.Join(ids, ",") != "CA1,CP1,CP2,PE2" {
		t.Fatal(ids)
	}
}

func judgeDemand() Demand {
	return Demand{Title: "Recusar baixa maior que o saldo", Description: "A baixa de estoque maior que o saldo deve ser recusada.", Acceptance: "- A baixa maior que o saldo é recusada.\n- O saldo não muda."}
}

func defect(id string, over func(*Finding)) Finding {
	f := Finding{ID: id, Title: "t " + id, Criterion: "c", Reproduce: "r", Kind: "defect", State: "open", Discovery: "late_discovery", Evidence: "node --test"}
	if over != nil {
		over(&f)
	}
	return f
}

func failedReport(fs ...Finding) Report {
	return Report{Verdict: "changes_requested", Summary: "s", Tests: []TestEvidence{{Name: "u", Command: "node --test", Status: "failed"}, {Name: "b", Command: "node base.js", Status: "passed"}}, FindingDetails: fs}
}

func TestJudgeFindingsKeepsOnlyGroundedDefects(t *testing.T) {
	world := facts{files: map[string]bool{"base.txt": true, "repro.txt": true}, added: map[string]bool{"src/estoque.js:7": true}, base: map[string]bool{"test/estoque.test.js:4": true}}
	criterion := func(f *Finding) { f.Basis, f.CriterionID = BasisCriterion, "ca1" }
	r := failedReport(
		defect("A", criterion),
		defect("B", func(f *Finding) { f.Basis, f.CriterionID = BasisCriterion, "CA9" }),
		defect("C", nil),
		defect("D", func(f *Finding) { criterion(f); f.Evidence = "a prosa da reprodução" }),
		defect("E", func(f *Finding) { f.Basis, f.BaseEvidence, f.Evidence = BasisRegression, "node base.js", "repro.txt" }),
		defect("F", func(f *Finding) {
			f.Basis, f.BaseEvidence, f.Usage = BasisRegression, "base.txt", "pedido: a baixa de estoque maior que o saldo"
		}),
		defect("G", func(f *Finding) {
			f.Basis, f.BaseEvidence, f.Usage = BasisRegression, "base.txt", "./test/estoque.test.js:4"
		}),
		defect("H", func(f *Finding) { f.Basis, f.Location = BasisSecurity, "src/estoque.js:7" }),
		defect("I", func(f *Finding) { f.Basis, f.Location = BasisSecurity, "src/estoque.js:8" }),
		defect("J", func(f *Finding) {
			f.Basis, f.BaseEvidence, f.Usage = BasisRegression, "base.txt", "pedido: um texto que o pedido não tem"
		}),
		Finding{ID: "P", Title: "p", Kind: "preexisting", State: "open", Basis: BasisCriterion, CriterionID: "CA1", Evidence: "node --test"},
		Finding{ID: "O", Title: "o", Kind: "observation", State: "open", Demoted: DemotedNoBasis},
	)
	out, rec, err := JudgeFindings(judgeDemand(), r, world)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"A": "", "B": DemotedNoBasis, "C": DemotedNoBasis, "D": DemotedNotReproduced, "E": DemotedOutsideUsage, "F": "", "G": "", "H": "", "I": DemotedNoBasis, "J": DemotedOutsideUsage, "P": "", "O": ""}
	for _, f := range out.FindingDetails {
		if f.Demoted != want[f.ID] {
			t.Fatalf("%s: %q %q", f.ID, f.Demoted, f.DemotedNote)
		}
		if f.Demoted != "" && (f.Kind != "observation" || f.DemotedNote == "") {
			t.Fatalf("%s: %+v", f.ID, f)
		}
	}
	if rec.BlockingCount() != 4 || rec.Blocking[BasisRegression] != 2 || rec.Blocking[BasisSecurity] != 1 || rec.Demoted[DemotedOutsideUsage] != 2 || rec.Demoted[DemotedNoBasis] != 3 || rec.Observations != 1 {
		t.Fatalf("%+v", rec)
	}
	// The report as the stage wrote it is not changed: the judged copy is.
	if r.FindingDetails[1].Kind != "defect" {
		t.Fatal("the report of the stage was changed")
	}
}

func TestJudgeFindingsRefusesARequestWithNothingThatReturnsTheDemand(t *testing.T) {
	r := failedReport(defect("SB-01", nil), defect("REG-01", func(f *Finding) { f.Basis, f.BaseEvidence = BasisRegression, "node base.js" }))
	_, rec, err := JudgeFindings(judgeDemand(), r, facts{})
	var refusal *ConvergenceRefusal
	if !errors.As(err, &refusal) || rec == nil || rec.Refused == "" {
		t.Fatal(err, rec)
	}
	for _, want := range []string{"parecer inválido: pela regra de convergência", "“SB-01”", "“REG-01”", "verdict=passed", "basis=criterion", "CA1, CA2", "basis=regression", "usage", "basis=security"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("without %q: %s", want, err)
		}
	}
	// A report without any finding that asks for corrections is refused too.
	if _, _, err := JudgeFindings(judgeDemand(), Report{Verdict: "changes_requested"}, facts{}); err == nil || !strings.Contains(err.Error(), "não há achado") {
		t.Fatal(err)
	}
	// An approval makes the ungrounded defects observations without refusing.
	passed := r
	passed.Verdict = "passed"
	out, rec, err := JudgeFindings(judgeDemand(), passed, facts{})
	if err != nil || out.FindingDetails[0].Kind != "observation" || rec.Demoted[DemotedNoBasis] != 1 {
		t.Fatal(err, out.FindingDetails, rec)
	}
	// A preexisting problem never returns the demand through a criterion.
	pre := failedReport(Finding{ID: "P", Kind: "preexisting", State: "open", Basis: BasisCriterion, CriterionID: "CA1", Evidence: "node --test"})
	if _, _, err := JudgeFindings(judgeDemand(), pre, facts{}); err == nil {
		t.Fatal("a preexisting problem returned the demand")
	}
}

func TestJudgeFindingsKeepsTheGroundOfAKnownFindingAndCountsReopenings(t *testing.T) {
	d := judgeDemand()
	d.FindingsLedger = []Finding{
		defect("QA-01", func(f *Finding) { f.Basis, f.CriterionID, f.State = BasisCriterion, "CA2", "corrected" }),
		{ID: "QA-02", Title: "o", Kind: "observation", State: "open", Demoted: DemotedNoBasis},
		defect("QA-03", nil),
	}
	r := failedReport(
		defect("QA-01", nil),
		defect("QA-02", func(f *Finding) { f.Basis, f.CriterionID = BasisCriterion, "CA1" }),
		defect("QA-03", nil),
	)
	r.FindingDetails[0].Demoted = DemotedNoBasis // only the controller writes it
	out, rec, err := JudgeFindings(d, r, facts{})
	if err != nil {
		t.Fatal(err)
	}
	if f := out.FindingDetails[0]; f.Basis != BasisCriterion || f.CriterionID != "CA2" || f.Demoted != "" {
		t.Fatalf("%+v", f)
	}
	if f := out.FindingDetails[1]; f.Kind != "defect" || f.Reopened != 1 || rec.Reopened != 1 {
		t.Fatalf("%+v %+v", f, rec)
	}
	// A defect recorded before the rule, without a ground, becomes an observation.
	if f := out.FindingDetails[2]; f.Kind != "observation" || f.Demoted != DemotedNoBasis {
		t.Fatalf("%+v", f)
	}
	// Consolidated: the old defect left the corrections by the demotion of the controller.
	ledger, err := ConsolidateFindingsRule(d.FindingsLedger, out, Testing, true)
	if err != nil {
		t.Fatal(err)
	}
	if ledger[2].Kind != "observation" || ledger[0].Basis != BasisCriterion || !Blocking(ledger[0]) || !Blocking(ledger[1]) || Blocking(ledger[2]) {
		t.Fatalf("%+v", ledger)
	}
	feedback := strings.Join(BlockingFeedback(d, "resumo", ledger), "\n")
	if !strings.Contains(feedback, "QA-01") || !strings.Contains(feedback, "viola o critério CA2: “O saldo não muda.”") || strings.Contains(feedback, "QA-03") {
		t.Fatal(feedback)
	}
	obs, outside := Observations(ledger)
	if len(obs) != 1 || obs[0].ID != "QA-03" || len(outside) != 0 {
		t.Fatal(obs, outside)
	}
}

func TestDeclaredRegressionOutsideUsageIsListedApart(t *testing.T) {
	r := Report{Verdict: "passed", FindingDetails: []Finding{{ID: "REG-01", Title: "t", Criterion: "c", Reproduce: "r", Kind: "observation", State: "open", Basis: BasisRegression, BaseEvidence: "base.txt", Justification: "fora do uso"}}}
	out, rec, err := JudgeFindings(judgeDemand(), r, facts{files: map[string]bool{"base.txt": true}})
	if err != nil || out.FindingDetails[0].Demoted != DemotedOutsideUsage || rec.Demoted[DemotedOutsideUsage] != 1 || rec.Observations != 0 {
		t.Fatal(err, out.FindingDetails, rec)
	}
	_, outside := Observations(out.FindingDetails)
	if len(outside) != 1 {
		t.Fatal(outside)
	}
}

// A demand in course when the rule was published: its known defects have no ground.
func TestConsolidateWithTheRuleLetsTestingLeaveALegacyDefectAsObservation(t *testing.T) {
	legacy := []Finding{defect("QA-01", nil)}
	moved := Report{Verdict: "passed", Tests: []TestEvidence{{Command: "node --test", Status: "passed"}}, FindingDetails: []Finding{{ID: "QA-01", Title: "t", Criterion: "c", Reproduce: "r", Kind: "observation", State: "open", Discovery: "late_discovery", Justification: "Não viola critério de aceite."}}}
	if _, err := ConsolidateFindingsRule(legacy, moved, Testing, false); err == nil || !strings.Contains(err.Error(), "uma justificativa não dispensa") {
		t.Fatal("without the rule:", err)
	}
	ledger, err := ConsolidateFindingsRule(legacy, moved, Testing, true)
	if err != nil || ledger[0].Kind != "observation" {
		t.Fatal(err, ledger)
	}
	// A defect with a ground is resolved, never dismissed; nor does any become a preexisting problem.
	groundedLedger := []Finding{defect("QA-01", func(f *Finding) { f.Basis, f.CriterionID = BasisCriterion, "CA1" })}
	if _, err := ConsolidateFindingsRule(groundedLedger, moved, Testing, true); err == nil || !strings.Contains(err.Error(), "base registrada") {
		t.Fatal("a grounded defect dismissed:", err)
	}
	pre := moved
	pre.FindingDetails = []Finding{moved.FindingDetails[0]}
	pre.FindingDetails[0].Kind = "preexisting"
	if _, err := ConsolidateFindingsRule(legacy, pre, Review, true); err == nil || !strings.Contains(err.Error(), "uma justificativa não dispensa") {
		t.Fatal("a known defect became preexisting:", err)
	}
	// Without a justification it is still refused, with what to do.
	moved.FindingDetails[0].Justification = ""
	if _, err := ConsolidateFindingsRule(legacy, moved, Testing, true); err == nil || !strings.Contains(err.Error(), "justification") {
		t.Fatal(err)
	}
	// Omitted from an approval, it keeps holding it, and the refusal says the ways out.
	if _, err := ConsolidateFindingsRule(legacy, Report{Verdict: "passed"}, Testing, true); err == nil || !strings.Contains(err.Error(), "kind=observation") {
		t.Fatal(err)
	}
	// Development never gives a ground: a new finding of it has none, a known one keeps its own.
	dev := Report{Verdict: "passed", Tests: []TestEvidence{{Command: "node --test", Status: "passed"}}, FindingDetails: []Finding{
		defect("DEV-01", func(f *Finding) { f.Basis, f.CriterionID = BasisCriterion, "CA1" }),
		defect("QA-02", func(f *Finding) { f.State = "corrected" }),
	}}
	ledger, err = ConsolidateFindingsRule([]Finding{defect("QA-02", func(f *Finding) { f.Basis, f.CriterionID = BasisCriterion, "CA2" })}, dev, Development, true)
	if err != nil || ledger[1].Basis != "" || ledger[0].CriterionID != "CA2" {
		t.Fatal(err, ledger)
	}
}

func TestConvergenceSetting(t *testing.T) {
	s := DefaultSettings
	if !s.ConvergenceOn() {
		t.Fatal("the rule is off by default")
	}
	s.Convergence = "off"
	if s.ConvergenceOn() || s.Validate() != nil {
		t.Fatal("off")
	}
	s.Convergence = "talvez"
	if s.Validate() == nil {
		t.Fatal("an unknown value was accepted")
	}
	if ConvergenceApplies(Demand{Kind: Test}) || !ConvergenceApplies(Demand{Kind: Bug}) {
		t.Fatal("applies")
	}
}

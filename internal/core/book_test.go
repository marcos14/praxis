package core

import (
	"strings"
	"testing"
)

type bookFacts struct {
	out, workspace, changed []string
}

func (f bookFacts) OutputFile(name string) bool    { return Contains(f.out, name) }
func (f bookFacts) WorkspaceFile(path string) bool { return Contains(f.workspace, path) }
func (f bookFacts) Changed(path string) bool       { return Contains(f.changed, path) }

func bookDemand() Demand {
	return Demand{ID: "d1", Title: "Recusar baixa", Kind: Bug, Acceptance: "- A baixa maior que o saldo é recusada.\n- O saldo não muda.",
		Product: Product{TestPatterns: []string{"**/*.test.*"}}}
}

func proof(id, criterion string, stage Stage, kind string) BookEntry {
	return BookEntry{ID: id, CriterionID: criterion, Kind: kind, Stage: stage, State: BookValid, TestFile: map[bool]string{true: "baixa.test.js"}[kind == EvidenceTest], Ref: "npm test"}
}

func item(id, basis, ref, file string) Evidence {
	return Evidence{Criterion: id, Action: "a", Result: "r", CriterionID: id, Basis: basis, Ref: ref, TestFile: file}
}

// Testing approves only with each criterion covered: a proof it may cite, a check of the commit, or
// what it ran. A run of development never stands for it; a fallen proof does not count.
func TestJudgeBookCoversEachCriterion(t *testing.T) {
	d := bookDemand()
	state := BookState{Entries: []BookEntry{proof("E1", "CA1", Development, EvidenceTest), proof("E2", "CA2", Development, EvidenceRun), proof("E3", "CA2", Testing, EvidenceRun)}, Gates: []string{"unit"}}
	state.Entries[2].State, state.Entries[2].FallenReason, state.Entries[2].FallenFiles = BookFallen, FellProduction, []string{"estoque.js"}
	facts := bookFacts{out: []string{"saida.txt"}, workspace: []string{"baixa.test.js", "novo.test.js"}}
	report := Report{Verdict: "passed", Tests: []TestEvidence{{Name: "t", Command: "npm test", Status: "passed"}}}

	report.Evidence = []Evidence{item("CA1", EvidenceProof, "E1", ""), item("CA2", EvidenceProof, "E2", "")}
	_, err := JudgeBook(d, Testing, report, state, facts, true)
	if err == nil || !strings.Contains(err.Error(), "CA2") || !strings.Contains(err.Error(), "execução do desenvolvimento") || strings.Contains(err.Error(), "- CA1") {
		t.Fatal(err)
	}
	report.Evidence = []Evidence{item("CA1", EvidenceProof, "E1", ""), item("CA2", EvidenceProof, "E3", "")}
	if _, err = JudgeBook(d, Testing, report, state, facts, true); err == nil || !strings.Contains(err.Error(), "não vale mais (o código do produto mudou desde a prova: estoque.js)") {
		t.Fatal(err)
	}
	report.Evidence = []Evidence{item("ca1", EvidenceProof, "e1", ""), item("CA2", EvidenceTest, "npm test", "novo.test.js")}
	j, err := JudgeBook(d, Testing, report, state, facts, true)
	if err != nil || strings.Join(j.Cited, ",") != "E1" || len(j.New) != 1 || j.New[0].CriterionID != "CA2" || j.New[0].Kind != EvidenceTest || j.New[0].TestFile != "novo.test.js" || j.New[0].Criterion != "O saldo não muda." {
		t.Fatal(j, err)
	}
	report.Evidence = []Evidence{item("CA1", EvidenceGate, "unit", ""), item("CA2", EvidenceRun, "saida.txt", "")}
	if j, err = JudgeBook(d, Testing, report, state, facts, true); err != nil || j.Gates["CA1"] != "unit" || len(j.New) != 1 || j.New[0].Artifacts[0] != "saida.txt" {
		t.Fatal(j, err)
	}
	// What the controller cannot check is refused, with the reason beside the criterion.
	for _, bad := range []struct {
		e    Evidence
		want string
	}{
		{item("CA2", EvidenceTest, "npm run outro", "novo.test.js"), "não é o command de um teste passed"},
		{item("CA2", EvidenceTest, "npm test", "src/estoque.js"), "não é um arquivo de teste"},
		{item("CA2", EvidenceTest, "npm test", "sumiu.test.js"), "não é um arquivo de teste"},
		{item("CA2", EvidenceRun, "nada.txt", ""), "nem um arquivo da pasta de saída"},
		{item("CA2", EvidenceGate, "web", ""), "não é uma verificação oficial que passou"},
		{item("CA2", EvidenceProof, "E1", ""), "é do critério CA1"},
		{item("CA2", "leitura", "x", ""), "desconhecida"},
		{item("CA2", "", "", ""), "nenhum item de evidence"},
	} {
		report.Evidence = []Evidence{item("CA1", EvidenceProof, "E1", ""), bad.e}
		if _, err = JudgeBook(d, Testing, report, state, facts, true); err == nil || !strings.Contains(err.Error(), bad.want) || !strings.Contains(err.Error(), "basis: proof") {
			t.Fatalf("%+v: %v", bad.e, err)
		}
	}
	// A test of development the tester changed in this entry does not stand.
	report.Evidence = []Evidence{item("CA1", EvidenceProof, "E1", ""), item("CA2", EvidenceRun, "npm test", "")}
	if _, err = JudgeBook(d, Testing, report, state, bookFacts{changed: []string{"baixa.test.js"}}, true); err == nil || !strings.Contains(err.Error(), "que você alterou nesta entrada") {
		t.Fatal(err)
	}
	// Not required (development, a request for corrections): nothing is refused, what counts is kept.
	report.Verdict = "changes_requested"
	report.Evidence = []Evidence{item("CA1", EvidenceTest, "npm test", "baixa.test.js")}
	if j, err = JudgeBook(d, Testing, report, state, facts, true); err != nil || len(j.New) != 1 {
		t.Fatal(j, err)
	}
	report.Verdict = "passed"
	report.Evidence = []Evidence{item("CA1", EvidenceProof, "E1", ""), item("CA2", EvidenceGate, "unit", ""), item("CA1", EvidenceTest, "npm test", "baixa.test.js")}
	if j, err = JudgeBook(d, Development, report, state, facts, false); err != nil || len(j.Cited) != 0 || len(j.Gates) != 0 || len(j.New) != 1 {
		t.Fatal(j, err)
	}
	// A criterion a person accepted as one the platform cannot verify needs no item.
	d.Unverifiable = &UnverifiableBlock{Items: []UnverifiableItem{{Unverifiable: Unverifiable{Criterion: "O saldo não muda."}, Decision: UnverifiableAccept}}}
	report.Evidence = []Evidence{item("CA1", EvidenceProof, "E1", "")}
	if _, err = JudgeBook(d, Testing, report, state, facts, true); err != nil {
		t.Fatal(err)
	}
}

// Review relies on what testing proved and on the tests of development; development cites nothing.
func TestCitable(t *testing.T) {
	for _, c := range []struct {
		stage Stage
		p     BookEntry
		want  bool
	}{
		{Testing, proof("E1", "CA1", Development, EvidenceTest), true},
		{Testing, proof("E1", "CA1", Development, EvidenceRun), false},
		{Testing, proof("E1", "CA1", Testing, EvidenceRun), true},
		{Testing, proof("E1", "CA1", Review, EvidenceRun), false},
		{Review, proof("E1", "CA1", Testing, EvidenceRun), true},
		{Review, proof("E1", "CA1", Development, EvidenceTest), true},
		{Review, proof("E1", "CA1", Development, EvidenceRun), false},
		{Development, proof("E1", "CA1", Development, EvidenceTest), false},
	} {
		if Citable(c.stage, c.p) != c.want {
			t.Fatalf("%s %+v", c.stage, c.p)
		}
	}
	fallen := proof("E1", "CA1", Testing, EvidenceRun)
	fallen.State = BookFallen
	if Citable(Review, fallen) {
		t.Fatal("fallen")
	}
}

// Recording numbers the proofs and keeps the uses; a finding that returns the demand for a criterion
// contests its proofs; the bounds drop the oldest fallen first.
func TestBookRecordContestAndBounds(t *testing.T) {
	var b EvidenceBook
	b.Record([]BookEntry{proof("", "CA1", Development, EvidenceTest), proof("", "CA2", Development, EvidenceTest)}, nil, BookUse{})
	b.Record(nil, []string{"E1"}, BookUse{RunID: "r2", Stage: Testing})
	if b.Entries[0].ID != "E1" || b.Entries[1].ID != "E2" || len(b.Entries[0].Uses) != 1 || b.Next != 2 {
		t.Fatalf("%+v", b)
	}
	n := b.Contest([]Finding{{ID: "QA-01", Kind: "defect", State: "open", Basis: BasisCriterion, CriterionID: "ca1"}, {ID: "QA-02", Kind: "observation", State: "open"}}, "t")
	if n != 1 || b.Entries[0].State != BookContested || b.Entries[0].FindingID != "QA-01" || b.Entries[1].State != BookValid || BookStateText(b.Entries[0]) != "contestada pelo achado QA-01" {
		t.Fatalf("%+v", b.Entries)
	}
	b.Entries[1].Fall(FellProduction, []string{"a.js"}, "t")
	for i := 0; i < MaxBookEntries; i++ {
		b.Record([]BookEntry{proof("", "CA1", Testing, EvidenceRun)}, nil, BookUse{})
	}
	if len(b.Entries) != MaxBookEntries || b.Dropped != 2 || b.Entries[0].ID != "E3" {
		t.Fatalf("%d %d %s", len(b.Entries), b.Dropped, b.Entries[0].ID)
	}
	// By size: a book over the bound in bytes loses its oldest proofs until it fits.
	big := proof("", "CA1", Testing, EvidenceRun)
	big.Result = strings.Repeat("x", 8000)
	for i := 0; i < 150; i++ {
		b.Record([]BookEntry{big}, nil, BookUse{})
	}
	if b.size() > MaxBookBytes || len(b.Entries) == MaxBookEntries || b.Entries[len(b.Entries)-1].Result != big.Result {
		t.Fatal(b.size(), len(b.Entries))
	}
}

// At the publication: the criteria without a valid proof nor a check a stage cited on the commit.
func TestUncovered(t *testing.T) {
	d := bookDemand()
	d.CandidateSHA = "c"
	state := BookState{Entries: []BookEntry{proof("E1", "CA1", Testing, EvidenceRun)}, Gates: []string{"unit"}}
	if got := Uncovered(d, state, nil); strings.Join(got, ",") != "CA2" {
		t.Fatal(got)
	}
	runs := []Run{{Stage: Review, Status: "passed", OutputSHA: "c", Report: &Report{Evidence: []Evidence{item("CA2", EvidenceGate, "unit", "")}}}}
	if got := Uncovered(d, state, runs); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestEvidenceBookSwitch(t *testing.T) {
	s := DefaultSettings
	if !s.EvidenceBookOn() {
		t.Fatal("off by default")
	}
	s.EvidenceBook = "off"
	if s.EvidenceBookOn() || s.Validate() != nil {
		t.Fatal("off")
	}
	s.EvidenceBook = "talvez"
	if s.Validate() == nil {
		t.Fatal("invalid accepted")
	}
	if EvidenceBookApply(Demand{Kind: Test}) || !EvidenceBookApply(Demand{Kind: Improvement}) {
		t.Fatal("apply")
	}
}

// A defect confirmed on a commit whose code did not change keeps its confirmation.
func TestConsolidateFindingsKeepsTheConfirmationsListed(t *testing.T) {
	ledger := []Finding{{ID: "QA-01", Title: "t", Criterion: "c", Reproduce: "r", Kind: "defect", State: "confirmed", Discovery: "late_discovery", Evidence: "npm test"}, {ID: "QA-02", Title: "t", Criterion: "c", Reproduce: "r", Kind: "defect", State: "confirmed", Discovery: "late_discovery", Evidence: "npm test"}}
	got, err := ConsolidateFindingsKeep(ledger, Report{Verdict: "changes_requested"}, Review, true, []string{"QA-01"})
	if err != nil || got[0].State != "confirmed" || got[1].State != "corrected" {
		t.Fatal(got, err)
	}
}

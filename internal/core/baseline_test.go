package core

import (
	"strings"
	"testing"
)

func caseOf(id, status, sig string) CaseResult {
	return CaseResult{CaseID: id, Name: "caso " + id, Status: status, FailureType: "assertion", Signature: sig, DurationComplete: true}
}

func granular(cases ...CaseResult) CheckResult {
	return CheckResult{Name: "e2e", CaseResults: &CaseResults{ReportState: "valid", State: "complete", Cases: cases}}
}

func baseOf(cases ...BaselineCase) BaselineCheck {
	return BaselineCheck{Name: "e2e", Complete: true, Granular: true, Failed: cases}
}

func TestCompareWithBaseSameCaseAndSignatureIsCovered(t *testing.T) {
	c := granular(caseOf("a", "failed", "s1"), caseOf("b", "passed", ""))
	result, _, apps := CompareWithBase(c, baseOf(BaselineCase{CaseID: "a", Signature: "s1", FailureType: "assertion"}), nil)
	if result != BaseCovered || len(apps) != 1 || apps[0].CaseID != "a" {
		t.Fatalf("got %s %+v", result, apps)
	}
}

func TestCompareWithBaseIsOfTheDemandWhenTheBaseDiffers(t *testing.T) {
	failedA := BaselineCase{CaseID: "a", Signature: "s1", FailureType: "assertion"}
	for name, tc := range map[string]struct {
		check CheckResult
		base  BaselineCheck
		want  string
	}{
		// A case that passed on the base once is of the demand: the base is never repeated.
		"passed at base":       {granular(caseOf("b", "failed", "s1")), baseOf(failedA), "passou ou não falhou na base"},
		"other signature":      {granular(caseOf("a", "failed", "s2")), baseOf(failedA), "outra assinatura"},
		"other failure type":   {granular(CaseResult{CaseID: "a", Name: "a", Status: "failed", FailureType: "timeout", Signature: "s1", DurationComplete: true}), baseOf(failedA), "outra assinatura"},
		"flaky on candidate":   {granular(CaseResult{CaseID: "a", Name: "a", Status: "failed", FailureType: "assertion", Signature: "s1", DurationComplete: true, Flaky: true}), baseOf(failedA), "instável"},
		"no signature":         {granular(CaseResult{CaseID: "a", Name: "a", Status: "failed", FailureType: "assertion", DurationComplete: true}), baseOf(failedA), "não tem assinatura"},
		"timeout, other step":  {granular(CaseResult{CaseID: "a", Name: "a", Status: "failed", FailureType: "timeout", Signature: "s2"}), baseOf(BaselineCase{CaseID: "a", Signature: "s1", FailureType: "timeout"}), "outra assinatura"},
		"timeout, base ended":  {granular(CaseResult{CaseID: "a", Name: "a", Status: "failed", FailureType: "timeout", Signature: "s1"}), baseOf(failedA), "outra assinatura"},
		"timeout, base passed": {granular(CaseResult{CaseID: "b", Name: "b", Status: "failed", FailureType: "timeout", Signature: "s1"}), baseOf(failedA), "passou ou não falhou na base"},
		"truncated base":       {granular(caseOf("b", "failed", "s1")), BaselineCheck{Complete: true, Granular: true, Truncated: true, Failed: []BaselineCase{failedA}}, "limite"},
		"base without cases":   {granular(caseOf("a", "failed", "s1")), BaselineCheck{Complete: true}, "não deu casos"},
		"candidate no cases":   {CheckResult{Name: "e2e"}, baseOf(failedA), "deu casos na base"},
		"whole passed base":    {CheckResult{Name: "e2e"}, BaselineCheck{Complete: true, Passed: true}, "passou na base"},
		"incomplete suite":     {CheckResult{Name: "e2e", CaseResults: &CaseResults{ReportState: "valid", State: "incomplete", Cases: []CaseResult{caseOf("a", "failed", "s1")}}}, baseOf(failedA), "não terminou"},
		"truncated candidate":  {CheckResult{Name: "e2e", CaseResults: &CaseResults{ReportState: "valid", State: "complete", Truncated: true, Cases: []CaseResult{caseOf("a", "failed", "s1")}}}, baseOf(failedA), "limite de casos"},
	} {
		result, detail, _ := CompareWithBase(tc.check, tc.base, nil)
		if result != BaseNotCovered || !strings.Contains(detail, tc.want) {
			t.Errorf("%s: got %s %q", name, result, detail)
		}
	}
}

// A case that did not end on the candidate (its own time limit) and did not end on the base the same
// way, waiting for the same step, is older than the demand as any other (decision 106): before it such
// a case was never covered, and one test of the product that always times out returned every demand.
func TestCompareWithBaseCoversACaseThatTimesOutOnBothSides(t *testing.T) {
	timeout := CaseResult{CaseID: "t", Name: "faturar", Status: "failed", FailureType: "timeout", Signature: "s7"}
	c := granular(caseOf("a", "failed", "s1"), timeout, caseOf("b", "passed", ""))
	base := baseOf(BaselineCase{CaseID: "a", Signature: "s1", FailureType: "assertion"}, BaselineCase{CaseID: "t", Signature: "s7", FailureType: "timeout"})
	result, detail, apps := CompareWithBase(c, base, nil)
	if result != BaseCovered || len(apps) != 2 || apps[1].CaseID != "t" || apps[1].FailureType != "timeout" {
		t.Fatalf("got %s %q %+v", result, detail, apps)
	}
	// A flaky case stays of the demand, ended or not.
	timeout.Flaky = true
	if result, detail, _ := CompareWithBase(granular(timeout), base, nil); result != BaseNotCovered || !strings.Contains(detail, "instável") {
		t.Fatalf("flaky: %s %q", result, detail)
	}
}

func TestCompareWithBasePartialCoverageKeepsTheCoveredCases(t *testing.T) {
	c := granular(caseOf("a", "failed", "s1"), caseOf("b", "failed", "s9"))
	result, _, apps := CompareWithBase(c, baseOf(BaselineCase{CaseID: "a", Signature: "s1", FailureType: "assertion"}), nil)
	if result != BaseNotCovered || len(apps) != 1 || apps[0].CaseID != "a" {
		t.Fatalf("got %s %+v", result, apps)
	}
}

func TestCompareWithBaseIgnoresCasesADecisionHandles(t *testing.T) {
	c := granular(caseOf("a", "failed", "s1"), caseOf("b", "failed", "s9"))
	result, _, apps := CompareWithBase(c, baseOf(BaselineCase{CaseID: "a", Signature: "s1", FailureType: "assertion"}), func(id string) bool { return id == "b" })
	if result != BaseCovered || len(apps) != 1 {
		t.Fatalf("got %s %+v", result, apps)
	}
}

func TestCompareWithBaseWholeAndUnavailable(t *testing.T) {
	result, _, apps := CompareWithBase(CheckResult{Name: "build"}, BaselineCheck{Complete: true}, nil)
	if result != BaseWhole || len(apps) != 1 || !apps[0].WholeCheck {
		t.Fatalf("whole: %s %+v", result, apps)
	}
	if result, _, _ := CompareWithBase(CheckResult{Name: "build"}, BaselineCheck{Reason: "tempo"}, nil); result != BaseUnknown {
		t.Fatalf("incomplete base: %s", result)
	}
}

func TestBaseObservationKeepsFailedCasesAndCompleteness(t *testing.T) {
	done := true
	c := CheckResult{Name: "e2e", DurationComplete: &done, CaseResults: &CaseResults{ReportState: "valid", State: "complete", Cases: []CaseResult{caseOf("a", "failed", "s1"), caseOf("b", "passed", ""), {CaseID: "x", Status: "failed", ExpectedFailure: true}}}}
	b := BaseObservation(c, "r1", "d1")
	if !b.Complete || !b.Granular || len(b.Failed) != 1 || b.Failed[0].Signature != "s1" {
		t.Fatalf("got %+v", b)
	}
	c.Failure = &CheckFailure{Reason: "timeout"}
	if b := BaseObservation(c, "r1", "d1"); b.Complete {
		t.Fatalf("a timeout on the base says nothing: %+v", b)
	}
}

func TestGateKeysAndWholeHumanCheck(t *testing.T) {
	g := GateProblem{Check: "E2E", Cases: []BaselineCase{{CaseID: "b", Signature: "2"}, {CaseID: "a", Signature: "1"}}}
	if keys := g.Keys(); len(keys) != 2 || !SameGate(keys, []string{GateKey("e2e", "a", "1")}) || SameGate(keys, []string{GateKey("e2e", "a", "other")}) {
		t.Fatalf("keys %v", keys)
	}
	d := Demand{CandidateSHA: "c2", Autonomy: &AutoDecisions{Whole: []WholeCoverage{{Check: "build", SHA: "c1"}}}}
	if HumanCheck(d) {
		t.Fatal("a whole coverage of an older candidate holds nothing")
	}
	d.Autonomy.Whole = append(d.Autonomy.Whole, WholeCoverage{Check: "build", SHA: "c2", TargetSHA: "t1"})
	if !HumanCheck(d) || !strings.Contains(HumanCheckSection(d), "não mostrou nada sobre esta demanda") {
		t.Fatalf("section: %s", HumanCheckSection(d))
	}
}

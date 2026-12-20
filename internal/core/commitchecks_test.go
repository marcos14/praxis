package core

import (
	"fmt"
	"strings"
	"testing"
)

func TestCommitResultsKeepOnePerKeyAndTheLatest(t *testing.T) {
	d := Demand{}
	RecordResult(&d, CommitResult{Key: "k1", SHA: "a", Passed: false})
	RecordResult(&d, CommitResult{Key: "k1", SHA: "a", Passed: true, RunID: "r2"})
	if len(d.CommitResults) != 1 || PassedResult(d, "k1").RunID != "r2" || PassedResult(d, "k2") != nil {
		t.Fatalf("%+v", d.CommitResults)
	}
	for i := 0; i < MaxCommitResults+5; i++ {
		RecordResult(&d, CommitResult{Key: fmt.Sprint("x", i), SHA: fmt.Sprint("s", i), Passed: i%2 == 0})
	}
	if len(d.CommitResults) != MaxCommitResults || PassedResult(d, "k1") != nil || d.CommitResults[MaxCommitResults-1].Key != fmt.Sprint("x", MaxCommitResults+4) {
		t.Fatalf("%d %+v", len(d.CommitResults), d.CommitResults[0])
	}
	if r := LatestResult(d, "s23"); r == nil || r.Passed {
		t.Fatalf("%+v", r)
	}
	// A failed result is never the one a stage reuses.
	if PassedResult(d, "x23") != nil {
		t.Fatal("failed result reused")
	}
}

func TestOutputTailKeepsTheEndOnARuneBoundary(t *testing.T) {
	out := strings.Repeat("ação ", 2000) + "FALHOU no fim"
	tail := OutputTail(out, 100)
	if !strings.HasPrefix(tail, "[…]") || !strings.HasSuffix(tail, "FALHOU no fim") || len(tail) > 100+len("[…]") || !strings.Contains(tail, "ação") {
		t.Fatal(tail)
	}
	for i := 0; i < 8; i++ {
		if s := OutputTail(strings.Repeat("é", 50), 41+i); !strings.HasSuffix(s, "é") || strings.ContainsRune(s, '\uFFFD') {
			t.Fatal(i, s)
		}
	}
	if OutputTail(" curta \n", 100) != "curta" {
		t.Fatal("short output")
	}
}

func TestCommitChecksSwitch(t *testing.T) {
	s := DefaultSettings
	if !s.CommitChecksOn() {
		t.Fatal("off by default")
	}
	s.CommitChecks = "off"
	if s.CommitChecksOn() || s.Validate() != nil {
		t.Fatal("off not kept")
	}
	s.CommitChecks = "talvez"
	if s.Validate() == nil {
		t.Fatal("invalid value accepted")
	}
	if CommitChecksApply(Demand{Kind: Test}) || !CommitChecksApply(Demand{Kind: Bug}) {
		t.Fatal("apply")
	}
}

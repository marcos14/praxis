package core

import (
	"strings"
	"testing"
)

func TestCleanTestBranchAcceptsOnlyAPlainBranchOtherThanTheTarget(t *testing.T) {
	p := Product{TargetBranch: "main"}
	for in, want := range map[string]string{"feature/1674-exportar": "feature/1674-exportar", " refs/heads/T_1674 ": "T_1674", "hotfix/T_9.1": "hotfix/T_9.1"} {
		if got, err := CleanTestBranch(p, in); err != nil || got != want {
			t.Fatal(in, got, err)
		}
	}
	for _, in := range []string{"", "  ", "main", "refs/heads/main", "-x", "a..b", "a//b", "a/", "a.lock", "a b", "a~1", "feature/ação", "a:b", strings.Repeat("a", 201)} {
		if got, err := CleanTestBranch(p, in); err == nil {
			t.Fatal(in, got)
		}
	}
}

func TestValidateRequestKindKeepsTheBranchForTests(t *testing.T) {
	for _, c := range []struct {
		kind   string
		visual bool
		branch string
		ok     bool
	}{
		{Test, false, "feature/x", true}, {Test, true, "feature/x", false},
		{Bug, false, "", true}, {Bug, false, "feature/x", false},
		{Improvement, true, "", true}, {Improvement, false, "feature/x", false},
		{"", false, "", false}, {"other", false, "", false},
	} {
		if err := ValidateRequestKind(c.kind, c.visual, c.branch); (err == nil) != c.ok {
			t.Fatal(c, err)
		}
	}
	// The triage and the linked demand keep refusing the kind: they always develop.
	if ValidateKind(Test, false) == nil {
		t.Fatal("ValidateKind accepted test")
	}
}

// A test waits in the backlog in the testing, works on the branch of the person, and shows in
// the testing column until it ends.
func TestTestDemandStartsInTheTestingOnTheBranchOfThePerson(t *testing.T) {
	d := Demand{Kind: Test, Ref: "1674", Status: "queued"}
	d.SetTestBranch("feature/1674")
	d.Stage = FirstStage(d)
	if d.Stage != Testing || d.Branch != "feature/1674" || d.Test == nil || d.Test.Branch != "feature/1674" || !InBacklog(d) {
		t.Fatalf("%+v", d)
	}
	if BranchName(Test, "1674") != "" {
		t.Fatal("a test names no branch from its ref")
	}
	d.Workspace = "w"
	if InBacklog(d) {
		t.Fatal("left the backlog")
	}
	d.Stage = Publish
	if col := Column(d); col != "testing" {
		t.Fatal(col)
	}
	if lane, _ := Lane(d); lane != string(Testing) {
		t.Fatal(lane)
	}
	// Back to another kind: the scope goes away and the ref names the branch again.
	d.Kind, d.Workspace = Bug, ""
	d.SetTestBranch("")
	d.Stage = FirstStage(d)
	if d.Test != nil || d.Branch != "hotfix/T_1674" || d.Stage != Analysis {
		t.Fatalf("%+v", d)
	}
}

func TestHoldsLetsATestTakeTheCardOfADemandThatEnded(t *testing.T) {
	for _, c := range []struct {
		kind, status, next string
		want               bool
	}{
		{Bug, "queued", Test, true}, {Bug, "failed", Test, true}, {Bug, "pr_open", Test, false}, {Bug, Closed, Test, false},
		{Bug, "pr_open", Bug, true}, {Bug, Closed, Improvement, true}, {Bug, "cancelled", Bug, false},
		{Test, "queued", Test, true}, {Test, "failed", Bug, true}, {Test, Closed, Test, false}, {Test, Closed, Bug, false}, {Test, "cancelled", Test, false},
	} {
		if got := Holds(Demand{Kind: c.kind, Status: c.status}, c.next); got != c.want {
			t.Fatal(c, got)
		}
	}
}

func TestTestOutcomeSaysWhatWentToTheBranch(t *testing.T) {
	d := Demand{Kind: Test, Status: Closed, Test: &TestScope{Branch: "feature/x", HeadSHA: "0123456789abcdef"}}
	if got := TestOutcome(d); !strings.Contains(got, "já estava coberto") || !strings.Contains(got, "0123456789ab)") {
		t.Fatal(got)
	}
	d.Test.PushedSHA = "fedcba9876543210"
	if got := TestOutcome(d); !strings.Contains(got, "publicados na branch feature/x (commit fedcba987654)") {
		t.Fatal(got)
	}
	d.Moves = []ManualMove{{To: MoveDone}}
	if got := TestOutcome(d); !strings.Contains(got, "sem publicar nada") {
		t.Fatal(got)
	}
	d.Status = "failed"
	if TestOutcome(d) != "" || TestOutcome(Demand{Kind: Bug, Status: Closed}) != "" {
		t.Fatal("outcome of a demand that is not a closed test")
	}
	if !Contains(NoticeKinds, NoticeTestDone) || NoticeNames[NoticeTestDone] == "" {
		t.Fatal("notice of a finished test not registered")
	}
}

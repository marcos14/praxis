package core

import "testing"

// The passes of a demand (decision 88): each time the demand goes to another stage it enters
// it again; new attempts of the same stage in a row are the same entry; a triage, a
// coordination, a turn of the chat and a measurement of the controller are not stages.
func TestStagePassesCountTheEntriesIntoEachStage(t *testing.T) {
	run := func(stage Stage, at string) Run {
		return Run{Stage: stage, AgentID: "a", StartedAt: "2026-12-10T" + at + "Z"}
	}
	runs := []Run{
		run(Review, "18:00:00"),
		run(Analysis, "08:00:00"),
		run(Development, "09:00:00"),
		run(Development, "09:30:00"), // another attempt: the same entry
		run(Testing, "10:00:00"),
		run(Development, "11:00:00"),
		run(Testing, "12:00:00"),
		run(Testing, "12:30:00"),
		run(Triage, "12:40:00"),
		run(Development, "13:00:00"),
		run(Testing, "14:00:00"),
		{Stage: Testing, StartedAt: "2026-12-10T15:00:00Z"}, // a measurement: no account
		run(Coordination, "16:00:00"),
		run(Testing, "17:00:00.5"),
	}
	got := StagePasses(runs)
	want := map[Stage]int{Analysis: 1, Development: 3, Testing: 3, Review: 1}
	if len(got) != len(want) {
		t.Fatal(got)
	}
	for s, n := range want {
		if got[s] != n {
			t.Fatal(s, got)
		}
	}
	entries := StageEntries(runs)
	if entries[0].Stage != Analysis || entries[len(entries)-1].Stage != Review || entries[1].At != "2026-12-10T09:00:00Z" {
		t.Fatal(entries)
	}
	if len(StagePasses(nil)) != 0 {
		t.Fatal("a demand without runs entered a stage")
	}
}

func TestFunctionalIsAReportTheControllerAccepted(t *testing.T) {
	for status, want := range map[string]bool{"passed": true, "changes_requested": true, "failed": false, "interrupted": false, "running": false, "": false} {
		if Functional(Run{Status: status}) != want {
			t.Fatal(status)
		}
	}
	if Functional(Run{Status: "blocked"}) || !Functional(Run{Status: "blocked", Report: &Report{Verdict: "blocked"}}) {
		t.Fatal("a stop is functional only with the report that asks a person")
	}
}

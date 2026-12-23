package core

import "testing"

// A demand whose PR/MR was merged or abandoned in the provider (decision 111) left the flow: it is
// finished, sits in the column of the ended ones and has no lane, so it no longer waits for a merge.
func TestMergedAndAbandonedLeaveTheWaitForTheMerge(t *testing.T) {
	open := Demand{Status: "pr_open", Stage: Publish, PRURL: "https://exemplo.test/pr/1"}
	if lane, group := Lane(open); lane != string(Publish) || group != "merge" || !Finished(open) || !PRWatched(open) || !PRCheckable(open) || !Published(open) {
		t.Fatal(lane, group)
	}
	for _, status := range []string{Merged, PRAbandoned} {
		d := Demand{Status: status, Stage: Publish, PRURL: open.PRURL}
		if lane, group := Lane(d); lane != "" || group != "" {
			t.Fatal(status, lane, group)
		}
		if !Finished(d) || Column(d) != "done" || !Published(d) || PRWatched(d) || InBacklog(d) {
			t.Fatal(status, Column(d))
		}
		if got := CostPreview(d, true); got.Cost != nil {
			t.Fatal(status, "an ended demand shows no ceiling it never had")
		}
	}
	if PRCheckable(Demand{Status: Merged, PRURL: open.PRURL}) || !PRCheckable(Demand{Status: PRAbandoned, PRURL: open.PRURL}) || PRCheckable(Demand{Status: "pr_open"}) {
		t.Fatal("a merged PR is never asked again; an abandoned one may have been reactivated; no address, no check")
	}
	if PRStatus(PRMerged) != Merged || PRStatus(PRClosed) != PRAbandoned || PRStatus(PROpen) != "pr_open" || PRStatus("") != "pr_open" {
		t.Fatal("status for a state")
	}
}

func TestPRClosingAndNote(t *testing.T) {
	state := PullRequestState{State: PRMerged, ClosedAt: "2026-12-21T14:02:11.5Z", ClosedBy: " Ana Souza "}
	if got := PRClosing(state); got != " por Ana Souza em 21/12/2026" {
		t.Fatal(got)
	}
	if got := PRClosing(PullRequestState{State: PRMerged}); got != "" {
		t.Fatal(got)
	}
	if got := PRClosing(PullRequestState{ClosedAt: "2026-12"}); got != "" {
		t.Fatal(got)
	}
	merged := Demand{Status: Merged, PR: &PullRequest{PullRequestState: state}}
	if got := PRNote(merged); got != "PR concluído no provedor por Ana Souza em 21/12/2026." {
		t.Fatal(got)
	}
	if got := PRNote(Demand{Status: PRAbandoned}); got != "PR abandonado no provedor, sem merge." {
		t.Fatal(got)
	}
	if got := PRNote(Demand{Status: "pr_open", PR: &PullRequest{PullRequestState: state}}); got != "" {
		t.Fatal(got)
	}
}

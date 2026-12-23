package core

import "strings"

// The pull request of a demand after it opens (decision 111). The Praxis opens the PR/MR and never
// merges it: a person completes it, or abandons it, in the provider. Until this decision nothing
// read that answer, so a demand stayed "PR aberto" for good. The engine now asks the provider for
// the state of the PR/MR of every demand that waits for its merge (engine/prwatch.go) and the
// demand follows it: completed, it ends as Merged; closed without a merge, as PRAbandoned.

// Merged is the status of a demand whose PR/MR was completed (merged) in the provider: the
// delivery is in the target branch. Nothing runs for it again.
const Merged = "merged"

// PRAbandoned is the status of a demand whose PR/MR was closed without a merge (abandoned in
// Azure DevOps, closed in GitHub and GitLab). It leaves the wait for the merge; a PR/MR a
// person reactivates in the provider brings the demand back to "pr_open" at the next check a
// person asks for.
const PRAbandoned = "pr_abandoned"

// States of a pull request, the same for every provider.
const (
	PROpen   = "open"      // waiting for a person: active, draft included
	PRMerged = "merged"    // completed: its commits are in the target branch
	PRClosed = "abandoned" // closed without a merge
)

// PRStateNames are the states as the screens and the events say them.
var PRStateNames = map[string]string{PROpen: "aberto", PRMerged: "concluído", PRClosed: "abandonado"}

// PullRequestState is what the provider says about a pull request.
type PullRequestState struct {
	State string `json:"state"`
	// ClosedAt and ClosedBy: when and by whom it was completed or abandoned, when the provider says.
	ClosedAt string `json:"closed_at,omitempty"`
	ClosedBy string `json:"closed_by,omitempty"`
}

// PullRequest is what the Praxis knows about the PR/MR of a demand since it opened: the state the
// provider gave at the latest check that changed something, and why the latest check failed.
type PullRequest struct {
	PullRequestState
	// SeenAt is when the Praxis read this state for the first time.
	SeenAt string `json:"seen_at,omitempty"`
	// Error is why the latest check failed (without secrets), and ErrorAt when it started to fail;
	// empty after a check that worked. A check that fails changes nothing else: the demand keeps
	// waiting for the merge and the next check tries again.
	Error   string `json:"error,omitempty"`
	ErrorAt string `json:"error_at,omitempty"`
}

// PRWatched reports a demand whose PR/MR the engine asks the provider about: open and waiting for
// its merge.
func PRWatched(d Demand) bool { return d.Status == "pr_open" && d.PRURL != "" }

// PRCheckable reports a demand a person may ask a check of the PR/MR for: one that waits for the
// merge, or one whose PR/MR was abandoned (it may have been reactivated in the provider).
func PRCheckable(d Demand) bool {
	return d.PRURL != "" && (d.Status == "pr_open" || d.Status == PRAbandoned)
}

// Published reports a demand that has, or had, an open PR/MR: waiting for the merge, merged or
// abandoned.
func Published(d Demand) bool {
	return d.Status == "pr_open" || d.Status == Merged || d.Status == PRAbandoned
}

// PRStatus is the status of a demand for the state of its PR/MR.
func PRStatus(state string) string {
	switch state {
	case PRMerged:
		return Merged
	case PRClosed:
		return PRAbandoned
	}
	return "pr_open"
}

// PRClosing describes who closed a pull request and when, for an event: " por Fulano em
// 21/12/2026"; empty when the provider said neither.
func PRClosing(s PullRequestState) string {
	out := ""
	if by := strings.TrimSpace(s.ClosedBy); by != "" {
		out += " por " + by
	}
	if len(s.ClosedAt) >= 10 {
		out += " em " + s.ClosedAt[8:10] + "/" + s.ClosedAt[5:7] + "/" + s.ClosedAt[:4]
	}
	return out
}

// PRNote says, in one sentence, how the PR/MR of a demand ended in the provider: "PR concluído no
// provedor por Fulano em 21/12/2026."; empty for a demand whose PR/MR did not end.
func PRNote(d Demand) string {
	var state PullRequestState
	if d.PR != nil {
		state = d.PR.PullRequestState
	}
	switch d.Status {
	case Merged:
		return "PR concluído no provedor" + PRClosing(state) + "."
	case PRAbandoned:
		return "PR abandonado no provedor" + PRClosing(state) + ", sem merge."
	}
	return ""
}

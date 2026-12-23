package core

import (
	"fmt"
	"strings"
)

// BoardColumn is a column of the demand board. Columns are states driven by the
// engine; the board only displays them.
type BoardColumn struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Flow bool   `json:"flow"` // false for the area outside the delivery flow
}

// BoardColumns lists the columns in display order.
var BoardColumns = []BoardColumn{
	{"backlog", "Backlog", true},
	{"analysis", "Análise de produto", true},
	{"awaiting_development", "Aguardando desenvolvimento", true},
	{"development", "Desenvolvendo", true},
	{"awaiting_testing", "Aguardando teste", true},
	{"testing", "Testando", true},
	{"awaiting_review", "Aguardando homologação", true},
	{"review", "Homologando", true},
	{"done", "Pronto", true},
	{"cancelled", "Canceladas", false},
}

// InBacklog reports whether no agent has taken the demand yet. Demands created
// before StartedAt existed count as started once a worktree was prepared.
func InBacklog(d Demand) bool {
	return d.StartedAt == "" && d.Workspace == "" && d.Stage == FirstStage(d) && d.Status != "running" && !Finished(d)
}

// CycleLimitReached reports a demand whose rework waits for a human: stopped by the rework
// limit (including demands stopped before the CycleLimit flag existed) or by an impasse
// between stages.
func CycleLimitReached(d Demand) bool {
	return d.Status == "failed" && (d.CycleLimit || d.Impasse || strings.HasPrefix(d.Error, "Limite de ciclos atingido"))
}

// ApplyLimits copies the time limits of the current registration to a demand's snapshot of
// the product (stage limit, and the limit of each gate that keeps its name) and describes
// what changed. Gates, commands and every other field stay as the demand froze them.
func ApplyLimits(snapshot *Product, current Product) []string {
	changes := []string{}
	if current.StageTimeoutMinutes > 0 && snapshot.StageTimeoutMinutes != current.StageTimeoutMinutes {
		changes = append(changes, fmt.Sprintf("etapa de %d para %d min", snapshot.StageTimeoutMinutes, current.StageTimeoutMinutes))
		snapshot.StageTimeoutMinutes = current.StageTimeoutMinutes
	}
	// The snapshot is a copy of the demand: its gate list must not share memory with the caller's.
	checks := append([]Check{}, snapshot.Checks...)
	for i, c := range checks {
		for _, now := range current.Checks {
			if now.Name == c.Name && now.TimeoutSeconds > 0 && now.TimeoutSeconds != c.TimeoutSeconds {
				changes = append(changes, fmt.Sprintf("%s de %d para %d s", c.Name, c.TimeoutSeconds, now.TimeoutSeconds))
				checks[i].TimeoutSeconds = now.TimeoutSeconds
			}
		}
	}
	snapshot.Checks = checks
	return changes
}

// LimitChanges describes what ApplyLimits would change, without changing it.
func LimitChanges(snapshot, current Product) []string {
	return ApplyLimits(&snapshot, current)
}

// Column derives the board column from stage and status. This is the only place
// with this rule; the web panel receives the result.
//
// Waiting states (queued, waiting_agent, paused) sit in the "awaiting" column of
// their stage. A failure stays in the column of the stage where it happened. A
// demand stopped by the cycle limit waits for development (the next step if a
// human grants more cycles). The proposal of an improvement waiting for a human stays
// in the analysis column, where it was made; a bug blocked because it changes a business
// rule stays in the column of the stage that blocked it (analysis or review); a demand waiting
// for a decision on a linked demand stays in the analysis column, which declared it, and one
// waiting for the PR of its linked demand waits for development. Publication
// runs without an agent right after the final review, so it stays in the review column
// until the PR/MR exists.
func Column(d Demand) string {
	if d.Status == PrerequisitesPending {
		return map[Stage]string{Analysis: "analysis", Development: "development", Testing: "testing", Review: "review"}[d.Stage]
	}
	switch {
	case d.Status == "cancelled":
		return "cancelled"
	case Published(d) || d.Status == Closed:
		return "done"
	case d.Status == GivenUp:
		// Ended without conclusion (giveup.go): with the ended ones, marked, until a person reopens it.
		return "done"
	case d.Status == AwaitingApproval:
		return "analysis"
	case d.Status == RuleBlocked && d.Stage == Review:
		return "review"
	case d.Status == RuleBlocked:
		return "analysis"
	case d.Status == LinkPending:
		return "analysis"
	case d.Status == PreexistingPending && !PreexistingLater(d):
		return "analysis"
	case d.Status == PreexistingPending:
		// Declared by a later stage: it waits in the column of that stage.
		return map[Stage]string{Development: "development", Testing: "testing", Review: "review"}[d.Preexisting.Stage]
	case d.Status == UnverifiablePending:
		// It waits in the column of the stage that declared the criteria.
		if col := map[Stage]string{Development: "development", Testing: "testing", Review: "review"}[d.Stage]; col != "" {
			return col
		}
	case InBacklog(d):
		return "backlog"
	case CycleLimitReached(d):
		return "awaiting_development"
	}
	doing := d.Status == "running" || d.Status == "failed"
	switch d.Stage {
	case Analysis:
		return "analysis"
	case Development:
		if doing {
			return "development"
		}
		return "awaiting_development"
	case Testing:
		if doing {
			return "testing"
		}
		return "awaiting_testing"
	case Review:
		if doing {
			return "review"
		}
		return "awaiting_review"
	}
	if TestOnly(d) {
		// A test has no review: the push of its tests follows the testing.
		return "testing"
	}
	return "review" // publish
}

// BoardLane is a lane of the board as the panel draws it: one per stage, with the name the stage
// has on every screen. The columns above stay: moving a card and the backlog rules use them.
type BoardLane struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// BoardLanes lists the lanes in display order.
var BoardLanes = []BoardLane{
	{"analysis", "Análise"},
	{"development", "Desenvolvimento"},
	{"testing", "Testes"},
	{"review", "Homologação"},
	{"publish", "Pull request"},
}

// Lane derives the lane of a demand and its group inside the lane, next to Column and with the
// same standing: the panel only draws the result. It is a projection of the board, not a new
// meaning of the columns.
//
// The lane is the stage the demand is in, so the five dots of a card agree with the stages on the
// page of the demand: the backlog and the queue of the analysis are in Análise; a demand stopped
// (cycle limit, impasse, a failure) stays in the lane of the stage that stopped it, even when its
// column is "awaiting development"; publication in progress and an open PR/MR are in Pull request.
// A demand waiting for the decision on a linked demand is in Análise, as in Column: the analysis
// declared it, and for a plain bug the stage has already moved on to development by then.
// Closed and cancelled demands, and the ones whose PR/MR was merged or abandoned in the provider
// (decision 111), are outside the flow: no lane, no group.
//
// The group is "running" while an agent or the controller works on it, "merge" for an open PR/MR
// waiting for its merge, and "queued" for everything else (waiting for its turn, paused, or
// waiting for a person). Whoever waits for a person goes to the band "Sua vez" above the lanes by
// its family (api/board.go); its lane still places it among the stages.
func Lane(d Demand) (lane, group string) {
	switch {
	case d.Status == "cancelled" || d.Status == Closed || d.Status == GivenUp || d.Status == Merged || d.Status == PRAbandoned:
		// A PR/MR merged or abandoned in the provider no longer waits for a merge (decision 111).
		return "", ""
	case d.Status == "pr_open":
		return string(Publish), "merge"
	case d.Status == LinkPending:
		return string(Analysis), "queued"
	}
	group = "queued"
	if d.Status == "running" {
		group = "running"
	}
	if TestOnly(d) && d.Stage == Publish {
		// A test opens no PR/MR: the push of its tests is still its testing.
		return string(Testing), group
	}
	switch d.Stage {
	case Development, Testing, Review, Publish:
		return string(d.Stage), group
	}
	return string(Analysis), group
}

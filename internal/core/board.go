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
	return d.StartedAt == "" && d.Workspace == "" && d.Stage == Analysis && d.Status != "running" && !Finished(d)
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
	switch {
	case d.Status == "cancelled":
		return "cancelled"
	case d.Status == "pr_open" || d.Status == Closed:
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
	return "review" // publish
}

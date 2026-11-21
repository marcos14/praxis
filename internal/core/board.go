package core

import "strings"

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
	return d.StartedAt == "" && d.Workspace == "" && d.Stage == Analysis && d.Status != "running" && d.Status != "cancelled" && d.Status != "pr_open"
}

// CycleLimitReached reports a demand stopped by the rework limit (including
// demands stopped before the CycleLimit flag existed).
func CycleLimitReached(d Demand) bool {
	return d.Status == "failed" && (d.CycleLimit || strings.HasPrefix(d.Error, "Limite de ciclos atingido"))
}

// Column derives the board column from stage and status. This is the only place
// with this rule; the web panel receives the result.
//
// Waiting states (queued, waiting_agent, paused) sit in the "awaiting" column of
// their stage. A failure stays in the column of the stage where it happened. A
// demand stopped by the cycle limit waits for development (the next step if a
// human grants more cycles). Publication runs without an agent right after the
// final review, so it stays in the review column until the PR/MR exists.
func Column(d Demand) string {
	switch {
	case d.Status == "cancelled":
		return "cancelled"
	case d.Status == "pr_open":
		return "done"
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

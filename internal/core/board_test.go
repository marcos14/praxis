package core

import "testing"

func TestBoardColumnDerivation(t *testing.T) {
	started := func(stage Stage, status string) Demand {
		return Demand{Stage: stage, Status: status, StartedAt: "2026-11-21T10:00:00Z", Workspace: "ws"}
	}
	cases := []struct {
		name string
		d    Demand
		want string
	}{
		{"new demand", Demand{Stage: Analysis, Status: "queued"}, "backlog"},
		{"created on hold", Demand{Stage: Analysis, Status: "paused"}, "backlog"},
		{"no account yet", Demand{Stage: Analysis, Status: "waiting_agent"}, "backlog"},
		{"agent reserved, preparing", Demand{Stage: Analysis, Status: "running", StartedAt: "x"}, "analysis"},
		{"legacy demand with worktree", Demand{Stage: Analysis, Status: "queued", Workspace: "ws"}, "analysis"},
		{"analysis failed", started(Analysis, "failed"), "analysis"},
		{"proposal awaiting approval", started(Analysis, AwaitingApproval), "analysis"},
		{"returned proposal back in the queue", started(Analysis, "queued"), "analysis"},
		{"bug blocked in the analysis", started(Analysis, RuleBlocked), "analysis"},
		{"bug blocked in the review", started(Review, RuleBlocked), "review"},
		{"waiting development", started(Development, "queued"), "awaiting_development"},
		{"paused before development", started(Development, "paused"), "awaiting_development"},
		{"developing", started(Development, "running"), "development"},
		{"development failed", started(Development, "failed"), "development"},
		{"waiting tests", started(Testing, "waiting_agent"), "awaiting_testing"},
		{"testing", started(Testing, "running"), "testing"},
		{"waiting homologation", started(Review, "queued"), "awaiting_review"},
		{"homologating", started(Review, "running"), "review"},
		{"publishing", started(Publish, "running"), "review"},
		{"publication failed", started(Publish, "failed"), "review"},
		{"cycle limit", Demand{Stage: Testing, Status: "failed", StartedAt: "x", CycleLimit: true}, "awaiting_development"},
		{"legacy cycle limit", Demand{Stage: Review, Status: "failed", StartedAt: "x", Error: "Limite de ciclos atingido. x"}, "awaiting_development"},
		{"pull request", started(Publish, "pr_open"), "done"},
		{"cancelled in backlog", Demand{Stage: Analysis, Status: "cancelled"}, "cancelled"},
		{"cancelled later", started(Testing, "cancelled"), "cancelled"},
	}
	known := map[string]bool{}
	for _, c := range BoardColumns {
		known[c.ID] = true
	}
	for _, c := range cases {
		got := Column(c.d)
		if got != c.want || !known[got] {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

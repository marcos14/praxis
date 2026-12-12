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

// The lane is a projection next to the column: the stage the demand is in, grouped by whether
// someone works on it now. Waiting for a person keeps the lane of its stage (the band "Sua vez" is
// chosen by the family, in the api package).
func TestBoardLaneDerivation(t *testing.T) {
	started := func(stage Stage, status string) Demand {
		return Demand{Stage: stage, Status: status, StartedAt: "2026-11-21T10:00:00Z", Workspace: "ws"}
	}
	cases := []struct {
		name        string
		d           Demand
		lane, group string
	}{
		{"new demand in the backlog", Demand{Stage: Analysis, Status: "queued"}, "analysis", "queued"},
		{"created on hold", Demand{Stage: Analysis, Status: "paused"}, "analysis", "queued"},
		{"no account yet", Demand{Stage: Analysis, Status: "waiting_agent"}, "analysis", "queued"},
		{"agent reserved, preparing", Demand{Stage: Analysis, Status: "running", StartedAt: "x"}, "analysis", "running"},
		{"returned proposal back in the queue", started(Analysis, "queued"), "analysis", "queued"},
		{"proposal awaiting approval", started(Analysis, AwaitingApproval), "analysis", "queued"},
		{"link pending", started(Analysis, LinkPending), "analysis", "queued"},
		{"link pending of a plain bug, stage already in development", started(Development, LinkPending), "analysis", "queued"},
		{"bug blocked in the analysis", started(Analysis, RuleBlocked), "analysis", "queued"},
		{"bug blocked in the review", started(Review, RuleBlocked), "review", "queued"},
		{"waiting development", started(Development, "queued"), "development", "queued"},
		{"paused before development", started(Development, "paused"), "development", "queued"},
		{"developing", started(Development, "running"), "development", "running"},
		{"development failed", started(Development, "failed"), "development", "queued"},
		{"preexisting declared by development, in testing", Demand{Stage: Testing, Status: PreexistingPending, StartedAt: "x", Preexisting: &PreexistingBlock{Stage: Development}}, "testing", "queued"},
		{"testing", started(Testing, "running"), "testing", "running"},
		{"impasse in testing", Demand{Stage: Testing, Status: "failed", StartedAt: "x", Impasse: true}, "testing", "queued"},
		{"cycle limit in the review", Demand{Stage: Review, Status: "failed", StartedAt: "x", CycleLimit: true}, "review", "queued"},
		{"homologating", started(Review, "running"), "review", "running"},
		{"publishing", started(Publish, "running"), "publish", "running"},
		{"publication failed", started(Publish, "failed"), "publish", "queued"},
		{"pull request", started(Publish, "pr_open"), "publish", "merge"},
		{"closed without PR", started(Publish, Closed), "", ""},
		{"cancelled in backlog", Demand{Stage: Analysis, Status: "cancelled"}, "", ""},
		{"cancelled later", started(Testing, "cancelled"), "", ""},
		{"no stage recorded", Demand{Status: "queued"}, "analysis", "queued"},
	}
	known := map[string]bool{"": true}
	for _, l := range BoardLanes {
		known[l.ID] = true
	}
	for _, c := range cases {
		lane, group := Lane(c.d)
		if lane != c.lane || group != c.group || !known[lane] {
			t.Errorf("%s: got %s/%s, want %s/%s", c.name, lane, group, c.lane, c.group)
		}
	}
	// One lane per stage, in the order of the stages, with the names of the stages on every screen.
	want := []string{"analysis:Análise", "development:Desenvolvimento", "testing:Testes", "review:Homologação", "publish:Pull request"}
	if len(BoardLanes) != len(want) {
		t.Fatal(BoardLanes)
	}
	for i, l := range BoardLanes {
		if l.ID+":"+l.Name != want[i] {
			t.Errorf("lane %d: %s:%s, want %s", i, l.ID, l.Name, want[i])
		}
	}
}

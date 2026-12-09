package engine

import (
	"context"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
	"strings"
	"testing"
)

// proposalRunner answers the analysis of an improvement with a numbered proposal (or with the
// verdict and proposal the test sets) and keeps the fake behavior for every other stage.
type proposalRunner struct {
	*fakeRunner
	analyses int
	verdict  string
	none     bool
}

func (p *proposalRunner) Execute(ctx context.Context, r runner.Request) (runner.Result, error) {
	res, err := p.fakeRunner.Execute(ctx, r)
	if r.Run.Stage == core.Analysis && r.Demand.Kind == core.Improvement {
		p.analyses++
		if !p.none {
			n := p.analyses
			res.Report.Proposal = &core.Proposal{Understanding: fmt.Sprintf("entendimento %d", n), Proposed: fmt.Sprintf("proposta %d", n), Impacts: []string{fmt.Sprintf("impacto %d", n)}, AffectedRoutines: []string{fmt.Sprintf("rotina %d (src/rotina.go)", n)}, AcceptanceCriteria: []string{fmt.Sprintf("critério aprovado %d", n)},
				UserStory: &core.UserStory{Who: "financeiro", What: fmt.Sprintf("a melhoria %d", n), Why: "fechar o mês"}, Requirements: []string{fmt.Sprintf("requisito %d", n)}}
		}
		if p.verdict != "" {
			res.Report.Verdict = p.verdict
		}
	}
	return res, err
}

// The whole path of an improvement: the analysis proposes and waits for a human; a return
// brings the previous proposal and every return to a new analysis without counting a cycle;
// the approval sends the demand to development, and the approved proposal is part of the
// request of development, testing and review, while the plan stays with development.
func TestImprovementWaitsForProposalApprovalAndFollowsIt(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	pr := &proposalRunner{fakeRunner: f}
	e.Runner = pr
	d.Kind = core.Improvement
	ctx := context.Background()
	if err := e.Step(ctx, d, a); err != nil {
		t.Fatal(err)
	}
	if d.Stage != core.Analysis || d.Status != core.AwaitingApproval || d.Proposal == nil || d.Proposal.Proposed != "proposta 1" || d.Proposal.AgentID != a.ID || d.Proposal.RunID == "" || d.Approved() || core.Column(*d) != "analysis" {
		t.Fatalf("%+v", d)
	}
	if !strings.Contains(f.prompts[core.Analysis], "PROPOSTA DA MELHORIA") || strings.Contains(f.prompts[core.Analysis], "DEVOLUÇÕES DA PROPOSTA") {
		t.Fatal(f.prompts[core.Analysis])
	}
	e.Store.Put("demand", d.ID, d)
	// The scheduler never takes a proposal waiting for a human.
	e.Store.Put("agent", a.ID, a)
	tickAndWait(e)
	if saved := load(t, e, d.ID); saved.Status != core.AwaitingApproval || pr.analyses != 1 {
		t.Fatal("scheduler took a proposal awaiting approval", saved.Status, pr.analyses)
	}

	returned, err := e.ReturnProposal(d.ID, core.ProposalReturn{Text: "  Faltou o relatório de comissões.  ", By: "Ana"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if returned.Status != "queued" || returned.Stage != core.Analysis || returned.Iteration != 1 || len(returned.ProposalReturns) != 1 || returned.ProposalReturns[0].Text != "Faltou o relatório de comissões." || returned.ProposalReturns[0].By != "Ana" {
		t.Fatalf("%+v", returned)
	}
	if _, err = e.ReturnProposal(d.ID, core.ProposalReturn{Text: "outra", By: "Ana"}, false); !errors.Is(err, ErrNoProposal) {
		t.Fatal("returned twice", err)
	}
	*d = returned
	d.Status = "running"
	if err = e.Step(ctx, d, a); err != nil {
		t.Fatal(err)
	}
	second := f.prompts[core.Analysis]
	for _, want := range []string{"DEVOLUÇÕES DA PROPOSTA", "PROPOSTA ANTERIOR", "Proposta:\nproposta 1", "- rotina 1 (src/rotina.go)", "DEVOLUÇÃO 1 (Ana, ", "Faltou o relatório de comissões.", "responda a cada ponto", "proposta completa e atualizada", "não redefinem esta etapa"} {
		if !strings.Contains(second, want) {
			t.Fatal("missing", want, second)
		}
	}
	if d.Status != core.AwaitingApproval || d.Proposal.Proposed != "proposta 2" || len(d.ProposalReturns) != 1 {
		t.Fatalf("%+v", d)
	}
	e.Store.Put("demand", d.ID, d)

	approved, err := e.ApproveProposal(d.ID, "Bruno", nil)
	if err != nil {
		t.Fatal(err)
	}
	if approved.Stage != core.Development || approved.Status != "queued" || approved.Proposal.ApprovedBy != "Bruno" || !approved.Approved() || approved.Iteration != 1 {
		t.Fatalf("%+v", approved)
	}
	if _, err = e.ApproveProposal(d.ID, "Bruno", nil); !errors.Is(err, ErrNoProposal) {
		t.Fatal("approved twice", err)
	}
	*d = approved
	for _, stage := range []core.Stage{core.Development, core.Testing, core.Review, core.Publish} {
		if d.Stage != stage {
			t.Fatal(d.Stage, stage)
		}
		if err = e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(stage, err)
		}
		e.Store.Put("demand", d.ID, d)
	}
	if d.Status != "pr_open" || pub.calls != 1 {
		t.Fatalf("%+v", d)
	}
	for _, stage := range []core.Stage{core.Development, core.Testing, core.Review} {
		p := f.prompts[stage]
		if !strings.Contains(p, "PROPOSTA APROVADA") || !strings.Contains(p, "proposta 2") || !strings.Contains(p, "- critério aprovado 2") || strings.Contains(p, "proposta 1") || strings.Contains(p, "Faltou o relatório") {
			t.Fatal("approved proposal missing or stale", stage, p)
		}
	}
	if !strings.Contains(f.prompts[core.Development], "implementation-secret") {
		t.Fatal("development lost the plan")
	}
	for _, stage := range []core.Stage{core.Testing, core.Review} {
		if strings.Contains(f.prompts[stage], "implementation-secret") || !strings.Contains(f.prompts[stage], "e da proposta aprovada") {
			t.Fatal("independent stage context", stage, f.prompts[stage])
		}
	}
	kinds := eventKinds(t, e, d.ID)
	if !strings.Contains(kinds, "awaiting_approval,proposal_returned") || !strings.Contains(kinds, "awaiting_approval,proposal_approved") || !strings.Contains(kinds, "pr_open") {
		t.Fatal(kinds)
	}
}

// A returned proposal goes back to its analyst when that account is eligible and free, and to
// another analyst otherwise: preferring never holds the demand.
func TestReturnedProposalPrefersTheSameAnalyst(t *testing.T) {
	account := func(id string) core.Agent {
		return core.Agent{ID: id, Harness: "claude", Roles: []core.Stage{core.Analysis}, Enabled: true, CredentialID: "secret"}
	}
	agents := []core.Agent{account("first"), account("second"), account("third")}
	d := core.Demand{Stage: core.Analysis, Kind: core.Improvement, Status: "queued", StartedAt: "x", Proposal: &core.DemandProposal{AgentID: "second"}, ProposalReturns: []core.ProposalReturn{{By: "Ana", Text: "faltou"}}}
	for range 30 {
		if a, ok := Choose(agents, d, nil); !ok || a.ID != "second" {
			t.Fatal("returned proposal went to another analyst", a.ID)
		}
	}
	if a, ok := Choose(agents, d, map[string]bool{"second": true}); !ok || a.ID == "second" {
		t.Fatal("busy analyst held the demand", a.ID, ok)
	}
	agents[1].Enabled = false
	if a, ok := Choose(agents, d, nil); !ok || a.ID == "second" {
		t.Fatal("disabled analyst chosen", a.ID, ok)
	}
	// Without a returned proposal the draw stays open, as before.
	d.Proposal, d.ProposalReturns = nil, nil
	agents[1].Enabled = true
	seen := map[string]bool{}
	for range 200 {
		a, _ := Choose(agents, d, nil)
		seen[a.ID] = true
	}
	if len(seen) != 3 {
		t.Fatal("analysis draw narrowed", seen)
	}
}

// The approved analysis of an improvement needs the whole proposal and cannot send the demand
// to development by asking for changes.
func TestImprovementAnalysisWithoutProposalIsRefused(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	pr := &proposalRunner{fakeRunner: f, none: true}
	e.Runner = pr
	d.Kind = core.Improvement
	if err := e.Step(context.Background(), d, a); err == nil || !strings.Contains(err.Error(), "sem proposta completa") {
		t.Fatal("analysis without proposal accepted:", err)
	}
	if d.Stage != core.Analysis || d.Proposal != nil {
		t.Fatalf("%+v", d)
	}
	pr.none, pr.verdict = false, "changes_requested"
	if err := e.Step(context.Background(), d, a); err == nil || !strings.Contains(err.Error(), "não pede correções") {
		t.Fatal("changes requested reached development:", err)
	}
	if d.Stage != core.Analysis || d.Iteration != 1 || d.Proposal != nil {
		t.Fatalf("%+v", d)
	}
}

// Approving and returning act only on a proposal waiting for a human, never during an
// execution; retry and pause do not apply to it; cancel does.
func TestProposalActionsAreRefusedOutsideTheirState(t *testing.T) {
	e, base, _ := boardFixture(t)
	putDemand(t, e, base, "queued", func(d *core.Demand) { d.Kind = core.Improvement })
	putDemand(t, e, base, "waiting", func(d *core.Demand) {
		d.Kind, d.Status, d.StartedAt = core.Improvement, core.AwaitingApproval, core.Now()
		d.Proposal = &core.DemandProposal{Proposal: core.Proposal{Proposed: "p"}, AgentID: "X"}
	})
	if _, err := e.ApproveProposal("queued", "Ana", nil); !errors.Is(err, ErrNoProposal) {
		t.Fatal("approved a demand without a waiting proposal", err)
	}
	if _, err := e.ReturnProposal("queued", core.ProposalReturn{Text: "faltou", By: "Ana"}, false); !errors.Is(err, ErrNoProposal) {
		t.Fatal("returned a demand without a waiting proposal", err)
	}
	if _, err := e.ReturnProposal("waiting", core.ProposalReturn{Text: "  ", By: "Ana"}, false); err == nil {
		t.Fatal("return without text accepted")
	}
	e.active["waiting"] = active{cancel: func() {}}
	for name, act := range map[string]func() error{
		"approve": func() error { _, err := e.ApproveProposal("waiting", "Ana", nil); return err },
		"return":  func() error { _, err := e.ReturnProposal("waiting", core.ProposalReturn{Text: "faltou", By: "Ana"}, false); return err },
	} {
		if !errors.Is(act(), ErrNoProposal) {
			t.Fatal(name, "accepted during an execution")
		}
	}
	delete(e.active, "waiting")
	for _, action := range []string{"pause", "retry"} {
		if err := e.Control("waiting", action, "Ana"); err == nil {
			t.Fatal(action, "accepted on a proposal awaiting approval")
		}
	}
	if err := e.Control("waiting", "cancel", "Ana"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ApproveProposal("waiting", "Ana", nil); !errors.Is(err, ErrNoProposal) {
		t.Fatal("approved a cancelled demand", err)
	}
}

// A proposal that reaches a human while someone paused the analysis (the pause landed after the
// agent finished) keeps waiting for the approval: pausing it would only send it to a new
// analysis on release.
func TestProposalReadyDuringPauseKeepsWaitingForApproval(t *testing.T) {
	e, base, _ := boardFixture(t)
	e.Runner = pausedMeanwhile{&proposalRunner{fakeRunner: &fakeRunner{}}, e}
	putDemand(t, e, base, "paused", func(d *core.Demand) { d.Kind = core.Improvement })
	tickAndWait(e)
	if d := load(t, e, "paused"); d.Status != core.AwaitingApproval || d.Proposal == nil {
		t.Fatalf("%+v", d)
	}
}

// pausedMeanwhile stores the demand as paused while the stage runs, as a pause that arrives
// between the end of the agent and the end of the stage leaves it.
type pausedMeanwhile struct {
	*proposalRunner
	e *Engine
}

func (p pausedMeanwhile) Execute(ctx context.Context, r runner.Request) (runner.Result, error) {
	var d core.Demand
	p.e.Store.Get("demand", r.Demand.ID, &d)
	d.Status = "paused"
	p.e.Store.Put("demand", d.ID, d)
	return p.proposalRunner.Execute(ctx, r)
}

// Bugs and demands without kind keep the flow they had: the approved analysis goes straight to
// development, with no proposal (a bug declares that the rule does not change, rule_test.go).
func TestBugAndDemandWithoutKindKeepTheirFlow(t *testing.T) {
	for _, kind := range []string{"", core.Bug} {
		e, d, a, f, _ := fixture(t)
		e.Runner = &ruleRunner{fakeRunner: f, rules: map[core.Stage]*core.BusinessRule{core.Analysis: keepsRule()}}
		d.Kind = kind
		if err := e.Step(context.Background(), d, a); err != nil {
			t.Fatal(kind, err)
		}
		if d.Stage != core.Development || d.Status != "queued" || d.Proposal != nil {
			t.Fatalf("%q: %+v", kind, d)
		}
		if p := f.prompts[core.Analysis]; strings.Contains(p, "PROPOSTA") {
			t.Fatal(kind, p)
		}
		if strings.Contains(eventKinds(t, e, d.ID), "awaiting_approval") {
			t.Fatal(kind, "waited for a human")
		}
	}
}

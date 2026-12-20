package engine

import (
	"context"
	"errors"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ruleRunner answers each stage with the business rule declaration (and verdict) the test sets,
// writes a proposal in the analysis of an improvement and records the patch each stage received.
type ruleRunner struct {
	*fakeRunner
	rules    map[core.Stage]*core.BusinessRule
	verdicts map[core.Stage]string
	patches  map[core.Stage]string
}

func (r *ruleRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	res, err := r.fakeRunner.Execute(ctx, req)
	if r.patches == nil {
		r.patches = map[core.Stage]string{}
	}
	r.patches[req.Run.Stage] = string(req.Patch)
	if rule := r.rules[req.Run.Stage]; rule != nil {
		c := *rule
		res.Report.BusinessRule = &c
	}
	if v := r.verdicts[req.Run.Stage]; v != "" {
		res.Report.Verdict = v
		if v == "changes_requested" {
			groundedRequest(&res.Report)
		}
	}
	if req.Run.Stage == core.Analysis && req.Demand.Kind == core.Improvement {
		res.Report.Proposal = &core.Proposal{Understanding: "entendimento", Proposed: "proposta da melhoria", Impacts: []string{"impacto"}, AffectedRoutines: []string{"rotina (src/rotina.go)"}, AcceptanceCriteria: []string{"critério"}, UserStory: &core.UserStory{Who: "usuário", What: "a melhoria", Why: "trabalhar melhor"}, Requirements: []string{"requisito"}}
	}
	return res, err
}

func keepsRule() *core.BusinessRule {
	return &core.BusinessRule{Changes: core.RuleNo, CurrentRule: "O total soma os itens", Source: "teste de vendas", Change: "Não muda: o código volta a cumprir a regra"}
}

func changesRule(answer, change string) *core.BusinessRule {
	return &core.BusinessRule{Changes: answer, CurrentRule: "Desconto máximo de 10%", Source: "manual de vendas", Change: change}
}

// step runs the current stage of the demand with an independent identity and saves it.
func step(t *testing.T, e *Engine, d *core.Demand, a core.Agent) {
	t.Helper()
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(d.Stage, err)
	}
	if err := e.Store.Put("demand", d.ID, d); err != nil {
		t.Fatal(err)
	}
}

// untilPR runs the next stages until the PR/MR is open.
func untilPR(t *testing.T, e *Engine, d *core.Demand, a core.Agent) {
	t.Helper()
	for range 8 {
		if d.Status == "pr_open" {
			return
		}
		if d.Status != "queued" {
			t.Fatalf("stopped before the PR: %+v", d)
		}
		step(t, e, d, a)
	}
	t.Fatalf("no PR after 8 stages: %+v", d)
}

// A bug whose analysis says the fix changes a rule (or is not sure) stops in the analysis before
// any development, waits for a human through waitHuman and is never scheduled. Accepted, it goes
// to development as a bug, and the acceptance reaches development and review.
func TestBugAnalysisThatChangesARuleBlocksBeforeDevelopment(t *testing.T) {
	for _, answer := range []string{core.RuleYes, core.RuleUncertain} {
		e, d, a, f, pub := fixture(t)
		setContract(e, "off") // the stops of before the contract of the analysis (decision 99)
		rr := &ruleRunner{fakeRunner: f, rules: map[core.Stage]*core.BusinessRule{core.Analysis: changesRule(answer, "atacado passa a 15%"), core.Review: keepsRule()}}
		e.Runner = rr
		d.Kind = core.Bug
		step(t, e, d, a)
		if d.Stage != core.Analysis || d.Status != core.RuleBlocked || d.RuleBlock == nil || d.RuleBlock.Changes != answer || d.RuleBlock.Stage != core.Analysis || d.RuleBlock.AgentID != a.ID || d.RuleBlock.RunID == "" || core.Column(*d) != "analysis" {
			t.Fatalf("%s: %+v", answer, d)
		}
		if !strings.Contains(eventKinds(t, e, d.ID), "stage_completed,rule_blocked") {
			t.Fatal(eventKinds(t, e, d.ID))
		}
		e.Store.Put("agent", a.ID, a)
		tickAndWait(e)
		if saved := load(t, e, d.ID); saved.Status != core.RuleBlocked || len(rr.patches) != 1 {
			t.Fatal("scheduler took a blocked bug", saved.Status, len(rr.patches))
		}
		accepted, err := e.AcceptRule(d.ID, "  Atacado pode ter 15%.  ", "Ana", nil)
		if err != nil {
			t.Fatal(err)
		}
		if accepted.Stage != core.Development || accepted.Status != "queued" || accepted.Kind != core.Bug || accepted.RuleBlock != nil || len(accepted.RuleDecisions) != 1 {
			t.Fatalf("%+v", accepted)
		}
		dec := accepted.RuleDecisions[0]
		if dec.Action != core.RuleAccepted || dec.Stage != core.Analysis || dec.By != "Ana" || dec.At == "" || dec.Text != "Atacado pode ter 15%." || dec.Rule.Change != "atacado passa a 15%" {
			t.Fatalf("%+v", dec)
		}
		if _, err = e.AcceptRule(d.ID, "", "Ana", nil); !errors.Is(err, ErrNoRuleBlock) {
			t.Fatal("accepted twice", err)
		}
		*d = accepted
		untilPR(t, e, d, a)
		if pub.calls != 1 {
			t.Fatal(pub.calls)
		}
		for _, stage := range []core.Stage{core.Development, core.Review} {
			if p := f.prompts[stage]; !strings.Contains(p, "ACEITE 1 (Ana") || !strings.Contains(p, "Atacado pode ter 15%.") {
				t.Fatal("acceptance missing", stage, p)
			}
		}
		if events := eventKinds(t, e, d.ID); !strings.Contains(events, "rule_blocked,rule_accepted") {
			t.Fatal(events)
		}
	}
}

// An analysis that answers "blocked" because the fix changes a rule is a rule block too: the
// human decides, the demand does not fail. Blocked while keeping the rule is still a failure.
func TestBugAnalysisBlockedByTheRuleWaitsForAHuman(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	setContract(e, "off") // the stops of before the contract of the analysis (decision 99)
	e.Runner = &ruleRunner{fakeRunner: f, rules: map[core.Stage]*core.BusinessRule{core.Analysis: changesRule(core.RuleYes, "muda a projeção")}, verdicts: map[core.Stage]string{core.Analysis: "blocked"}}
	d.Kind = core.Bug
	step(t, e, d, a)
	if d.Stage != core.Analysis || d.Status != core.RuleBlocked || d.RuleBlock == nil || d.RuleBlock.Change != "muda a projeção" {
		t.Fatalf("%+v", d)
	}
	if !strings.Contains(eventKinds(t, e, d.ID), "stage_completed,rule_blocked") {
		t.Fatal(eventKinds(t, e, d.ID))
	}
	e, d, a, f, _ = fixture(t)
	setContract(e, "off")
	e.Runner = &ruleRunner{fakeRunner: f, rules: map[core.Stage]*core.BusinessRule{core.Analysis: keepsRule()}, verdicts: map[core.Stage]string{core.Analysis: "blocked"}}
	d.Kind = core.Bug
	// A blocked analysis is a decision for a human even without a declaration that blocks
	// (contradictory criteria, a request the product does not attend): the summary is the
	// pending decision.
	step(t, e, d, a)
	if d.Stage != core.Analysis || d.Status != core.RuleBlocked || d.RuleBlock == nil || d.RuleBlock.Changes != core.RuleUncertain || d.RuleBlock.Change != "verified" {
		t.Fatalf("%+v %+v", d, d.RuleBlock)
	}
	// An improvement has no rule block: its blocked analysis says why it did not go on.
	e, d, a, f, _ = fixture(t)
	e.Runner = &ruleRunner{fakeRunner: f, verdicts: map[core.Stage]string{core.Analysis: "blocked"}}
	d.Kind = core.Improvement
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err == nil || !strings.Contains(err.Error(), "a análise não seguiu com o pedido") {
		t.Fatal("blocked analysis of an improvement:", err)
	}
}

// A bug whose analysis keeps the rule goes straight to development, as before.
func TestBugAnalysisThatKeepsTheRuleGoesToDevelopment(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	e.Runner = &ruleRunner{fakeRunner: f, rules: map[core.Stage]*core.BusinessRule{core.Analysis: keepsRule()}}
	d.Kind = core.Bug
	step(t, e, d, a)
	if d.Stage != core.Development || d.Status != "queued" || d.RuleBlock != nil || strings.Contains(eventKinds(t, e, d.ID), "rule_blocked") {
		t.Fatalf("%+v", d)
	}
	if !strings.Contains(f.prompts[core.Analysis], "REGRA DE NEGÓCIO (CORREÇÃO)") {
		t.Fatal(f.prompts[core.Analysis])
	}
	// Without the declaration, the approved analysis of a bug is refused.
	e2, d2, a2, f2, _ := fixture(t)
	e2.Runner = &ruleRunner{fakeRunner: f2}
	d2.Kind = core.Bug
	if err := e2.Step(context.Background(), d2, a2); err == nil || !strings.Contains(err.Error(), "regra de negócio") {
		t.Fatal("analysis without declaration accepted:", err)
	}
	// Nor does asking for changes take a bug to development without the declaration.
	e2.Runner = &ruleRunner{fakeRunner: f2, verdicts: map[core.Stage]string{core.Analysis: "changes_requested"}}
	if err := e2.Step(context.Background(), d2, a2); err == nil || !strings.Contains(err.Error(), "não pede correções") || d2.Stage != core.Analysis {
		t.Fatal("bug analysis asking for changes reached development:", err, d2.Stage)
	}
}

// The developer's flag never holds the demand: it is kept, recorded and handed to the review,
// which decides on the real diff; a review that keeps the rule publishes.
func TestDeveloperFlagReachesTheReviewWithoutBlocking(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	e.Runner = &ruleRunner{fakeRunner: f, rules: map[core.Stage]*core.BusinessRule{core.Analysis: keepsRule(), core.Development: changesRule(core.RuleUncertain, "arredonda no item"), core.Review: keepsRule()}}
	d.Kind = core.Bug
	step(t, e, d, a)
	step(t, e, d, a)
	if d.Stage != core.Testing || d.Status != "queued" || d.RuleFlag == nil || d.RuleFlag.Change != "arredonda no item" || d.RuleFlag.Stage != core.Development {
		t.Fatalf("%+v", d)
	}
	if !strings.Contains(eventKinds(t, e, d.ID), "rule_flag") || !strings.Contains(f.prompts[core.Development], "não pare no meio") {
		t.Fatal(eventKinds(t, e, d.ID))
	}
	untilPR(t, e, d, a)
	review := f.prompts[core.Review]
	for _, want := range []string{"BANDEIRA DO DESENVOLVIMENTO\nMuda regra de negócio: uncertain", "O que muda: arredonda no item", "DECLARAÇÃO DA ANÁLISE\nMuda regra de negócio: no"} {
		if !strings.Contains(review, want) {
			t.Fatal("missing", want, review)
		}
	}
	if strings.Contains(review, "implementation-secret") {
		t.Fatal("analysis plan reached the review")
	}
	if pub.calls != 1 {
		t.Fatal(pub.calls)
	}
}

// reviewBlocked runs a bug until its review blocks on a rule change.
func reviewBlocked(t *testing.T) (*Engine, *core.Demand, core.Agent, *ruleRunner, *fakePublisher) {
	t.Helper()
	e, d, a, f, pub := fixture(t)
	rr := &ruleRunner{fakeRunner: f, rules: map[core.Stage]*core.BusinessRule{core.Analysis: keepsRule(), core.Review: changesRule(core.RuleYes, "o desconto passou a valer para atacado")}}
	e.Runner = rr
	d.Kind = core.Bug
	for range 4 {
		step(t, e, d, a)
	}
	return e, d, a, rr, pub
}

// A review that finds a rule change does not publish: the bug waits in the review column with
// the reviewed commit; accepted, the same commit is published.
func TestBugReviewThatChangesARuleBlocksAndAcceptancePublishesTheReviewedCommit(t *testing.T) {
	e, d, a, _, pub := reviewBlocked(t)
	if d.Stage != core.Review || d.Status != core.RuleBlocked || d.RuleBlock == nil || d.RuleBlock.Stage != core.Review || d.ReviewedSHA != d.CandidateSHA || d.TestedSHA != d.CandidateSHA || pub.calls != 0 || core.Column(*d) != "review" {
		t.Fatalf("%+v", d)
	}
	reviewed := d.CandidateSHA
	if !strings.Contains(eventKinds(t, e, d.ID), "rule_blocked") {
		t.Fatal(eventKinds(t, e, d.ID))
	}
	accepted, err := e.AcceptRule(d.ID, "", "Bruno", nil)
	if err != nil {
		t.Fatal(err)
	}
	if accepted.Stage != core.Publish || accepted.Status != "queued" || accepted.CandidateSHA != reviewed || accepted.RuleDecisions[0].Stage != core.Review || accepted.RuleDecisions[0].Text != "" {
		t.Fatalf("%+v", accepted)
	}
	*d = accepted
	step(t, e, d, a)
	if d.Status != "pr_open" || pub.calls != 1 {
		t.Fatalf("%+v", d)
	}
	b, err := gitops.Run(context.Background(), "", "", "", nil, "--git-dir="+d.Product.RepoURL, "rev-parse", "refs/heads/"+d.Branch)
	if err != nil || strings.TrimSpace(string(b)) != reviewed {
		t.Fatal("published a commit other than the reviewed one", err)
	}
	// Accepting checks that the commit is still the reviewed one.
	e2, d2, _, _, _ := reviewBlocked(t)
	d2.ReviewedSHA = ""
	e2.Store.Put("demand", d2.ID, d2)
	if _, err = e2.AcceptRule(d2.ID, "", "Bruno", nil); err == nil || load(t, e2, d2.ID).Status != core.RuleBlocked {
		t.Fatal("accepted a block without the reviewed commit", err)
	}
}

// A review asking for changes follows the usual rework, even when it also declares a rule change.
func TestBugReviewRequestingChangesReworks(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	e.Runner = &ruleRunner{fakeRunner: f, rules: map[core.Stage]*core.BusinessRule{core.Analysis: keepsRule(), core.Review: changesRule(core.RuleYes, "x")}, verdicts: map[core.Stage]string{core.Review: "changes_requested"}}
	d.Kind = core.Bug
	for range 4 {
		step(t, e, d, a)
	}
	if d.Stage != core.Development || d.Status != "queued" || d.Iteration != 2 || d.RuleBlock != nil {
		t.Fatalf("%+v", d)
	}
}

// Converting a bug blocked in the analysis: it becomes an improvement back in the analysis,
// whose prompt has the previous analysis, the declaration and the human text as draft; then the
// proposal flow of phase 1 takes it to development.
func TestConvertBugBlockedInTheAnalysis(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	setContract(e, "off") // the stops of before the contract of the analysis (decision 99)
	e.Runner = &ruleRunner{fakeRunner: f, rules: map[core.Stage]*core.BusinessRule{core.Analysis: changesRule(core.RuleYes, "atacado passa a 15%")}}
	d.Kind = core.Bug
	step(t, e, d, a)
	if _, err := e.ConvertRule(d.ID, nil, "  ", "Ana"); err == nil {
		t.Fatal("conversion without text accepted")
	}
	converted, err := e.ConvertRule(d.ID, nil, "Vire melhoria; o comercial precisa opinar.", "Ana")
	if err != nil {
		t.Fatal(err)
	}
	if converted.Kind != core.Improvement || converted.Stage != core.Analysis || converted.Status != "queued" || converted.RuleBlock != nil || converted.Iteration != 1 || converted.CandidateSHA != converted.BaseSHA {
		t.Fatalf("%+v", converted)
	}
	c := converted.Conversion()
	if c == nil || c.Stage != core.Analysis || c.By != "Ana" || c.Keep || c.Rule.Change != "atacado passa a 15%" {
		t.Fatalf("%+v", c)
	}
	*d = converted
	step(t, e, d, a)
	p := f.prompts[core.Analysis]
	for _, want := range []string{"PROPOSTA DA MELHORIA", "CONVERSÃO DE CORREÇÃO EM MELHORIA", "PARECER DA ANÁLISE ANTERIOR\nResumo: verified", "- implementation-secret", "O que muda: atacado passa a 15%", "TEXTO DE QUEM CONVERTEU (Ana, ", "Vire melhoria; o comercial precisa opinar."} {
		if !strings.Contains(p, want) {
			t.Fatal("missing", want, p)
		}
	}
	if strings.Contains(p, "REGRA DE NEGÓCIO (CORREÇÃO)") {
		t.Fatal("converted demand still analysed as a bug")
	}
	if d.Status != core.AwaitingApproval || d.Proposal == nil {
		t.Fatalf("%+v", d)
	}
	approved, err := e.ApproveProposal(d.ID, "Bruno", nil)
	if err != nil {
		t.Fatal(err)
	}
	*d = approved
	untilPR(t, e, d, a)
	if pub.calls != 1 || !strings.Contains(f.prompts[core.Development], "PROPOSTA APROVADA") {
		t.Fatal(pub.calls)
	}
	events := eventKinds(t, e, d.ID)
	if !strings.Contains(events, "rule_blocked,converted") || !strings.Contains(events, "proposal_approved") {
		t.Fatal(events)
	}
}

// Converting a bug blocked in the review keeping the changes: the work stays on the branch, the
// analysis receives its diff and the human text, and development adjusts what exists.
func TestConvertBugBlockedInTheReviewKeepingTheChanges(t *testing.T) {
	e, d, a, rr, pub := reviewBlocked(t)
	candidate, iteration := d.CandidateSHA, d.Iteration
	if _, err := e.ConvertRule(d.ID, nil, "Fica só o cálculo.", "Ana"); !errors.Is(err, ErrKeepRequired) {
		t.Fatal("conversion after development without keep:", err)
	}
	keep := true
	converted, err := e.ConvertRule(d.ID, &keep, "Fica só o cálculo do desconto.", "Ana")
	if err != nil {
		t.Fatal(err)
	}
	if converted.Kind != core.Improvement || converted.Stage != core.Analysis || converted.Status != "queued" || converted.CandidateSHA != candidate || converted.TestedSHA != "" || converted.ReviewedSHA != "" || converted.Iteration != iteration || !converted.Conversion().Keep {
		t.Fatalf("%+v", converted)
	}
	if head, _ := gitops.Head(context.Background(), d.Workspace); head != candidate {
		t.Fatal("branch moved", head)
	}
	*d = converted
	step(t, e, d, a)
	if !strings.Contains(rr.patches[core.Analysis], "feature.txt") {
		t.Fatal("analysis did not receive the diff of the kept changes:", rr.patches[core.Analysis])
	}
	p := rr.fakeRunner.prompts[core.Analysis]
	for _, want := range []string{"continuam na branch", "/input/change.patch", "Fica só o cálculo do desconto.", "bloqueada na etapa review", "O que muda: o desconto passou a valer para atacado"} {
		if !strings.Contains(p, want) {
			t.Fatal("missing", want, p)
		}
	}
	approved, err := e.ApproveProposal(d.ID, "Bruno", nil)
	if err != nil {
		t.Fatal(err)
	}
	*d = approved
	untilPR(t, e, d, a)
	if pub.calls != 1 || !strings.Contains(rr.fakeRunner.prompts[core.Development], "já contém as alterações feitas antes da conversão") {
		t.Fatal(pub.calls, rr.fakeRunner.prompts[core.Development])
	}
	if events := eventKinds(t, e, d.ID); !strings.Contains(events, "converted") {
		t.Fatal(events)
	}
}

// Converting a bug blocked in the review from scratch: its branch goes back to the origin commit,
// cycle and pending findings are cleared, and no other demand's worktree or branch is touched.
// The new analysis receives no diff; the proposal flow then develops again from the origin.
func TestConvertBugBlockedInTheReviewFromScratch(t *testing.T) {
	e, d, a, rr, pub := reviewBlocked(t)
	ctx := context.Background()
	// Another demand of the same product with its own work.
	other := &core.Demand{ID: core.ID(), ProductID: d.ProductID, Product: d.Product, Title: "outra", Description: "d", Status: "running", Stage: core.Analysis, Iteration: 1, CreatedAt: core.Now(), StageHarness: map[core.Stage]string{}}
	if err := e.Git.Prepare(ctx, other, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.Git.Apply(ctx, other, []byte("diff --git a/other.txt b/other.txt\nnew file mode 100644\n--- /dev/null\n+++ b/other.txt\n@@ -0,0 +1 @@\n+other work\n"), "outra demanda"); err != nil {
		t.Fatal(err)
	}
	otherHead := other.CandidateSHA
	d.Iteration, d.Feedback = 2, []string{"achado pendente"}
	e.Store.Put("demand", d.ID, d)
	keep := false
	converted, err := e.ConvertRule(d.ID, &keep, "Recomece; o desconto vira melhoria.", "Ana")
	if err != nil {
		t.Fatal(err)
	}
	if converted.CandidateSHA != converted.BaseSHA || converted.TestedSHA != "" || converted.ReviewedSHA != "" || converted.Iteration != 1 || len(converted.Feedback) != 0 || converted.CycleLimit || converted.Conversion().Keep || converted.Kind != core.Improvement {
		t.Fatalf("%+v", converted)
	}
	if head, _ := gitops.Head(ctx, d.Workspace); head != converted.BaseSHA {
		t.Fatal("worktree not at the origin commit", head)
	}
	if _, err := os.Stat(filepath.Join(d.Workspace, "feature.txt")); !os.IsNotExist(err) {
		t.Fatal("discarded work still in the worktree")
	}
	if head, _ := gitops.Head(ctx, other.Workspace); head != otherHead {
		t.Fatal("another demand's worktree moved")
	}
	if b, err := gitops.Run(ctx, other.Workspace, "", "", nil, "rev-parse", "refs/heads/"+other.Branch); err != nil || strings.TrimSpace(string(b)) != otherHead {
		t.Fatal("another demand's branch moved", err)
	}
	*d = converted
	step(t, e, d, a)
	if rr.patches[core.Analysis] != "" || !strings.Contains(rr.fakeRunner.prompts[core.Analysis], "voltou ao commit de origem") {
		t.Fatal(rr.patches[core.Analysis], rr.fakeRunner.prompts[core.Analysis])
	}
	approved, err := e.ApproveProposal(d.ID, "Bruno", nil)
	if err != nil {
		t.Fatal(err)
	}
	*d = approved
	step(t, e, d, a)
	if d.Stage != core.Testing || d.CandidateSHA == d.BaseSHA || d.Iteration != 1 {
		t.Fatalf("%+v", d)
	}
	untilPR(t, e, d, a)
	if pub.calls != 1 {
		t.Fatal(pub.calls)
	}
}

// Going back to the origin keeps a target the branch had already integrated (MergeTarget at a
// publication): the branch is the origin plus that target, without the demand's work.
func TestRestartKeepsTheIntegratedTarget(t *testing.T) {
	e, d, a, _, _ := fixture(t)
	ctx := context.Background()
	step(t, e, d, a)
	step(t, e, d, a)
	source := filepath.Join(filepath.Dir(e.Root), "source")
	os.WriteFile(filepath.Join(source, "target.txt"), []byte("target change\n"), 0644)
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", "other demand"}, {"push", d.Product.RepoURL, "main"}} {
		if _, err := gitops.Run(ctx, source, "", "", nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	target, err := e.Git.Target(ctx, *d, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.Git.MergeTarget(ctx, d, target); err != nil {
		t.Fatal(err)
	}
	if err = e.Git.Restart(ctx, d); err != nil {
		t.Fatal(err)
	}
	head, _ := gitops.Head(ctx, d.Workspace)
	if head != d.CandidateSHA {
		t.Fatal("candidate does not follow the branch")
	}
	if _, err := os.Stat(filepath.Join(d.Workspace, "feature.txt")); !os.IsNotExist(err) {
		t.Fatal("demand work kept")
	}
	if _, err := os.Stat(filepath.Join(d.Workspace, "target.txt")); err != nil {
		t.Fatal("integrated target lost")
	}
	// A worktree changed outside the controller is never reset.
	d.CandidateSHA = d.BaseSHA
	if d.BaseSHA != head && e.Git.Restart(ctx, d) == nil {
		t.Fatal("reset a worktree that moved outside the controller")
	}
}

// Accepting and converting act only on a blocked bug, never during an execution; pause and retry
// do not apply to it; cancel does.
func TestRuleActionsAreRefusedOutsideTheirState(t *testing.T) {
	e, base, _ := boardFixture(t)
	putDemand(t, e, base, "queued", func(d *core.Demand) { d.Kind, d.Status = core.Bug, "paused" })
	putDemand(t, e, base, "blocked", func(d *core.Demand) {
		d.Kind, d.Status, d.StartedAt = core.Bug, core.RuleBlocked, core.Now()
		d.RuleBlock = &core.RuleDeclaration{BusinessRule: *changesRule(core.RuleYes, "x"), Stage: core.Analysis}
	})
	keep := true
	if _, err := e.AcceptRule("queued", "", "Ana", nil); !errors.Is(err, ErrNoRuleBlock) {
		t.Fatal(err)
	}
	if _, err := e.ConvertRule("queued", &keep, "texto", "Ana"); !errors.Is(err, ErrNoRuleBlock) {
		t.Fatal(err)
	}
	if _, err := e.AcceptRule("blocked", strings.Repeat("é", core.MaxReturnText+1), "Ana", nil); err == nil {
		t.Fatal("text over the limit accepted")
	}
	e.active["blocked"] = active{cancel: func() {}}
	for name, act := range map[string]func() error{
		"accept":  func() error { _, err := e.AcceptRule("blocked", "", "Ana", nil); return err },
		"convert": func() error { _, err := e.ConvertRule("blocked", nil, "texto", "Ana"); return err },
	} {
		if !errors.Is(act(), ErrNoRuleBlock) {
			t.Fatal(name, "accepted during an execution")
		}
	}
	delete(e.active, "blocked")
	for _, action := range []string{"pause", "retry"} {
		if err := e.Control("blocked", action, "Ana"); err == nil {
			t.Fatal(action, "accepted on a blocked bug")
		}
	}
	tickAndWait(e)
	if load(t, e, "blocked").Status != core.RuleBlocked {
		t.Fatal("scheduler took a blocked bug")
	}
	if err := e.Control("blocked", "cancel", "Ana"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.AcceptRule("blocked", "", "Ana", nil); !errors.Is(err, ErrNoRuleBlock) {
		t.Fatal("accepted a cancelled demand", err)
	}
}

// pauseDuring stores the demand as paused while the stage runs.
type pauseDuring struct {
	*ruleRunner
	e *Engine
}

func (p pauseDuring) Execute(ctx context.Context, r runner.Request) (runner.Result, error) {
	var d core.Demand
	p.e.Store.Get("demand", r.Demand.ID, &d)
	d.Status = "paused"
	p.e.Store.Put("demand", d.ID, d)
	return p.ruleRunner.Execute(ctx, r)
}

// A block that reaches a human while someone paused the stage keeps waiting for the human.
func TestRuleBlockDuringPauseKeepsWaiting(t *testing.T) {
	e, base, _ := boardFixture(t)
	setContract(e, "off") // the stops of before the contract of the analysis (decision 99)
	e.Runner = pauseDuring{&ruleRunner{fakeRunner: &fakeRunner{}, rules: map[core.Stage]*core.BusinessRule{core.Analysis: changesRule(core.RuleYes, "x")}}, e}
	putDemand(t, e, base, "bug", func(d *core.Demand) { d.Kind = core.Bug })
	tickAndWait(e)
	if d := load(t, e, "bug"); d.Status != core.RuleBlocked || d.RuleBlock == nil {
		t.Fatalf("%+v", d)
	}
}

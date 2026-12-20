package engine

import (
	"context"
	"errors"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// linkRunner declares the linked demand the test sets in every report (the engine keeps it only
// in an approved analysis) and records the requests; the rest is ruleRunner.
type linkRunner struct {
	*ruleRunner
	link     *core.LinkRequest
	requests []runner.Request
}

func (l *linkRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	l.requests = append(l.requests, req)
	res, err := l.ruleRunner.Execute(ctx, req)
	if l.link != nil {
		c := *l.link
		res.Report.LinkedDemand = &c
	}
	return res, err
}

// linkFixture is the fixture with a product that receives demands (slug "api", its own repository)
// as an "on demand" source of the product of the demand, and a runner that declares a change in it.
func linkFixture(t *testing.T, kind string) (*Engine, *core.Demand, core.Agent, *linkRunner, core.Product, func(file, body string) string) {
	t.Helper()
	e, d, a, f, _ := fixture(t)
	target, commit := namedSourceProduct(t, e, "API de Webhooks", "api")
	target.ReferenceOnly = false
	target.Checks = []core.Check{{Name: "unit", Kind: "unit", Command: "node --test", TimeoutSeconds: 60}}
	target.MaxConcurrent, target.MaxIterations, target.StageTimeoutMinutes = 2, 3, 5
	e.Store.Put("product", target.ID, target)
	d.Kind = kind
	d.Product.Sources = []core.Source{{ProductID: target.ID, Purpose: "API que o produto consome", Mode: core.SourceOnDemand}}
	e.Store.Put("product", d.ProductID, d.Product)
	e.Store.Put("demand", d.ID, d)
	lr := &linkRunner{ruleRunner: &ruleRunner{fakeRunner: f}, link: &core.LinkRequest{Source: "api", Title: "Expor o status do pedido", Contract: "GET /pedidos/{id}/status devolve {status}.", AcceptanceCriteria: []string{"GET /pedidos/1/status devolve 200", "pedido inexistente devolve 404"}}}
	e.Runner = lr
	return e, d, a, lr, target, commit
}

// pushBranch publishes, on a branch of the repository of a product, a commit with one more file,
// as the controller does when a demand opens its PR, and returns the commit.
func pushBranch(t *testing.T, remote, branch, file, body string) string {
	t.Helper()
	ctx, work := context.Background(), t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := gitops.Run(ctx, work, "", "", nil, args...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	if _, err := gitops.Run(ctx, "", "", "", nil, "clone", "-q", remote, work); err != nil {
		t.Fatal(err)
	}
	git("checkout", "-q", "-b", branch)
	os.WriteFile(filepath.Join(work, file), []byte(body), 0644)
	git("add", "-A")
	git("commit", "-q", "-m", "demanda ligada")
	git("push", "-q", "origin", branch)
	return git("rev-parse", "HEAD")
}

func lastEvent(t *testing.T, e *Engine, id, kind string) core.Event {
	t.Helper()
	events, _ := e.Store.Events(id, 0)
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Kind == kind {
			return events[i]
		}
	}
	t.Fatalf("no %s event: %+v", kind, events)
	return core.Event{}
}

// The whole path of a linked demand: the analysis of an improvement declares the change in another
// product and the demand waits for a human before the proposal; a slug outside the sources is an
// invalid report. The human creates the linked demand (in the backlog, with the contract, the kind
// chosen and the link in both); the proposal waits next, and a new analysis does not declare again.
// Approved, the origin waits in the queue without failing until the linked demand has an open PR;
// then its "on demand" source moves to the commit the linked demand published, with an event, a
// refresh keeps it there, development reads it, and the PR text cites the linked one.
func TestLinkedDemandCreatedFollowedAndCited(t *testing.T) {
	e, d, a, lr, target, commit := linkFixture(t, core.Improvement)
	setContract(e, "off") // the stops of before the contract of the analysis (decision 99)
	ctx := context.Background()
	lr.link.Source = "outro"
	if err := e.Step(ctx, d, a); err == nil || !strings.Contains(err.Error(), "parecer inválido") || !strings.Contains(err.Error(), "@outro") {
		t.Fatal("slug outside the sources accepted", err)
	}
	lr.link.Source = "@api"
	if err := e.Step(ctx, d, a); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lr.requests[0].Prompt, "DEMANDA LIGADA") || !strings.Contains(lr.requests[0].Prompt, "linked_demand") || strings.Contains(lr.requests[0].Prompt, "responda verdict=blocked e diga no resumo qual produto") {
		t.Fatal(lr.requests[0].Prompt)
	}
	l := d.Link
	if d.Status != core.LinkPending || l == nil || l.ProductID != target.ID || l.ProductName != "API de Webhooks" || l.Source != "api" || l.Then != core.AwaitingApproval || l.Decision != nil || d.Proposal == nil || d.Approved() || core.Column(*d) != "analysis" {
		t.Fatalf("%+v %+v", d, l)
	}
	if ev := lastEvent(t, e, d.ID, core.LinkPending); !strings.Contains(ev.Message, "API de Webhooks (@api): Expor o status do pedido") {
		t.Fatal(ev)
	}
	e.Store.Put("demand", d.ID, d)
	// Three independent identities, so the queue can staff development.
	for _, id := range []string{a.ID, "outra-conta-1", "outra-conta-2"} {
		other := a
		other.ID = id
		e.Store.Put("agent", id, other)
	}
	tickAndWait(e)
	if saved := load(t, e, d.ID); saved.Status != core.LinkPending || len(lr.requests) != 2 {
		t.Fatal("scheduler took a demand waiting for a decision on a linked demand", saved.Status)
	}
	if _, err := e.ApproveProposal(d.ID, "Ana", nil); !errors.Is(err, ErrNoProposal) {
		t.Fatal("proposal approved before the decision on the linked demand", err)
	}
	if _, _, err := e.CreateLinked(d.ID, "", "Ana"); err == nil {
		t.Fatal("linked demand without kind")
	}
	if _, err := e.SkipLinked(d.ID, "  ", "Ana"); err == nil {
		t.Fatal("going on without text")
	}

	origin, linked, err := e.CreateLinked(d.ID, core.Bug, "Ana")
	if err != nil {
		t.Fatal(err)
	}
	if origin.Status != core.AwaitingApproval || origin.Link.Decision == nil || origin.Link.Decision.Action != core.LinkCreated || origin.Link.Decision.DemandID != linked.ID || origin.Link.Decision.Kind != core.Bug || origin.Link.Decision.By != "Ana" {
		t.Fatalf("%+v", origin.Link)
	}
	if linked.ProductID != target.ID || linked.Product.Name != "API de Webhooks" || linked.Kind != core.Bug || !core.InBacklog(linked) || linked.Status != "queued" || linked.Title != "Expor o status do pedido" || linked.RequestedBy != "Ana" || linked.LinkedFrom == nil || linked.LinkedFrom.DemandID != d.ID || linked.LinkedFrom.Source != "api" {
		t.Fatalf("%+v", linked)
	}
	if !strings.Contains(linked.Description, "GET /pedidos/{id}/status devolve {status}.") || !strings.Contains(linked.Description, "“Original demand”") || linked.Acceptance != "- GET /pedidos/1/status devolve 200\n- pedido inexistente devolve 404" {
		t.Fatalf("%q %q", linked.Description, linked.Acceptance)
	}
	if stored := load(t, e, linked.ID); stored.LinkedFrom == nil || load(t, e, d.ID).Link.Decision.DemandID != linked.ID {
		t.Fatal("link not saved in both demands")
	}
	if ev := lastEvent(t, e, d.ID, core.AwaitingApproval); !strings.Contains(ev.Message, "Proposta") {
		t.Fatal(ev)
	}
	if _, _, err := e.CreateLinked(d.ID, core.Bug, "Ana"); !errors.Is(err, ErrNoLinkPending) {
		t.Fatal("decided twice", err)
	}
	// The linked demand stays out of the way of this test.
	if err := e.Control(linked.ID, "pause", "Ana"); err != nil {
		t.Fatal(err)
	}

	// A returned proposal: the new analysis does not declare again.
	returned, err := e.ReturnProposal(d.ID, core.ProposalReturn{Text: "Detalhe o erro 404.", By: "Ana"}, false)
	if err != nil {
		t.Fatal(err)
	}
	*d = returned
	step(t, e, d, a)
	if d.Status != core.AwaitingApproval || d.Link.Decision.DemandID != linked.ID {
		t.Fatalf("%+v", d)
	}
	if !strings.Contains(lr.requests[len(lr.requests)-1].Prompt, "Não declare de novo") {
		t.Fatal("reanalysis not told about the decision")
	}
	lastEvent(t, e, d.ID, "link_ignored")

	approved, err := e.ApproveProposal(d.ID, "Ana", nil)
	if err != nil {
		t.Fatal(err)
	}
	if approved.Stage != core.Development || approved.Status != "queued" || !core.WaitsLinkedPR(approved) {
		t.Fatalf("%+v", approved)
	}
	runs := len(lr.requests)
	tickAndWait(e)
	tickAndWait(e)
	if saved := load(t, e, d.ID); saved.Status != "queued" || len(lr.requests) != runs || saved.Link.Commit != "" {
		t.Fatal("development started before the linked PR", saved.Status, len(lr.requests))
	}

	// The linked demand opens its PR: the branch was pushed with a file only that commit has.
	var pr core.Demand
	e.Store.Get("demand", linked.ID, &pr)
	pr.Branch = "codex/demand-" + pr.ID
	pr.CandidateSHA = pushBranch(t, target.RepoURL, pr.Branch, "contrato.txt", "status exposto\n")
	pr.Status, pr.PRURL = "pr_open", "https://forge.test/api/pr/7"
	e.Store.Put("demand", pr.ID, pr)
	tickAndWait(e)
	followed := load(t, e, d.ID)
	if followed.Link.Commit != pr.CandidateSHA || followed.Link.PRURL != pr.PRURL || followed.Link.Branch != pr.Branch || followed.Status != "queued" {
		t.Fatalf("%+v", followed.Link)
	}
	var src core.DemandSource
	for _, s := range followed.Sources {
		if s.ProductID == target.ID {
			src = s
		}
	}
	if src.Commit != pr.CandidateSHA || src.Branch != pr.Branch || src.Slug != "api" || src.Purpose != "API que o produto consome" || src.RepoURL != target.RepoURL {
		t.Fatalf("%+v", followed.Sources)
	}
	if ev := lastEvent(t, e, d.ID, "link_followed"); !strings.Contains(ev.Message, "https://forge.test/api/pr/7") || !strings.Contains(ev.Message, "incluída @ "+pr.CandidateSHA[:12]) {
		t.Fatal(ev)
	}
	lastEvent(t, e, pr.ID, "link_followed")

	// A refresh keeps the source at the published commit, even after the registration branch moved.
	commit("src/novo.pas", "unit Novo;\n")
	if _, err := e.RefreshSources(ctx, d.ID, "Ana"); !errors.Is(err, ErrSourcesUnchanged) {
		t.Fatal(err)
	}

	tickAndWait(e)
	dev := lr.requests[len(lr.requests)-1]
	if dev.Run.Stage != core.Development || len(dev.Sources) != 1 || dev.Sources[0].Commit != pr.CandidateSHA {
		t.Fatalf("%s %+v", dev.Run.Stage, dev.Sources)
	}
	if b, err := os.ReadFile(filepath.Join(dev.Sources[0].Dir, "contrato.txt")); err != nil || string(b) != "status exposto\n" {
		t.Fatal("development did not get the commit of the linked demand", err)
	}
	if !strings.Contains(dev.Prompt, "No commit publicado pela demanda ligada (PR https://forge.test/api/pr/7") || strings.Contains(dev.Prompt, "DEMANDA LIGADA\n") {
		t.Fatal(dev.Prompt)
	}
	*d = load(t, e, d.ID)
	if d.Link.Commit != pr.CandidateSHA || d.Stage != core.Testing {
		t.Fatalf("declaration of development not discarded: %+v %s", d.Link, d.Stage)
	}
	untilPR(t, e, d, a)
	text := forge.Body(*d, nil)
	for _, want := range []string{"Mudança em outro produto", "PR da demanda ligada: https://forge.test/api/pr/7", pr.CandidateSHA, "Demanda ligada " + linked.ID} {
		if !strings.Contains(text, want) {
			t.Fatalf("%q missing from the PR text:\n%s", want, text)
		}
	}
	if linkedText := forge.Body(pr, nil); !strings.Contains(linkedText, "Demanda ligada") || !strings.Contains(linkedText, d.ID) || !strings.Contains(linkedText, "“Original demand”") {
		t.Fatal(linkedText)
	}
}

// Going on without the linked demand: the text is required and becomes human guidance for every
// later stage. A reference-only product receives no linked demand.
func TestLinkedDemandSkippedAndReferenceOnly(t *testing.T) {
	e, d, a, lr, target, _ := linkFixture(t, "")
	target.ReferenceOnly = true
	e.Store.Put("product", target.ID, target)
	step(t, e, d, a)
	if d.Status != core.LinkPending || d.Link.Then != "queued" || d.Stage != core.Development {
		t.Fatalf("%+v", d)
	}
	if _, _, err := e.CreateLinked(d.ID, core.Improvement, "Ana"); !errors.Is(err, ErrLinkReference) {
		t.Fatal(err)
	}
	skipped, err := e.SkipLinked(d.ID, "  A API já expõe o status em /pedidos.  ", "Bruno")
	if err != nil {
		t.Fatal(err)
	}
	note := skipped.HumanNotes[len(skipped.HumanNotes)-1]
	if skipped.Status != "queued" || skipped.Link.Decision.Action != core.LinkSkipped || skipped.Link.Decision.Text != "A API já expõe o status em /pedidos." || note.By != "Bruno" || !strings.Contains(note.Text, "Seguir sem a demanda ligada") || !strings.HasSuffix(note.Text, "A API já expõe o status em /pedidos.") || core.WaitsLinkedPR(skipped) {
		t.Fatalf("%+v", skipped)
	}
	lastEvent(t, e, d.ID, "link_skipped")
	*d = skipped
	lr.link = nil
	step(t, e, d, a)
	for _, req := range lr.requests[1:] {
		if !strings.Contains(req.Prompt, "ORIENTAÇÕES HUMANAS") || !strings.Contains(req.Prompt, "A API já expõe o status em /pedidos.") {
			t.Fatal(req.Run.Stage, "without the guidance")
		}
	}
	step(t, e, d, a)
	if tester := lr.requests[len(lr.requests)-1]; tester.Run.Stage != core.Testing || !strings.Contains(tester.Prompt, "A API já expõe o status em /pedidos.") {
		t.Fatal("tester without the guidance")
	}
	if text := forge.Body(*d, nil); !strings.Contains(text, "Bruno decidiu seguir sem a demanda ligada") {
		t.Fatal(text)
	}
}

// A linked demand cancelled before its PR gives the decision back to a human, also from the queue;
// a cancelled origin leaves its linked demand going, with an event. A bug whose analysis blocks by
// a business rule decides the linked demand first and the rule next.
func TestLinkedDemandCancelledGivesTheDecisionBack(t *testing.T) {
	e, d, a, lr, _, _ := linkFixture(t, core.Bug)
	setContract(e, "off") // the stops of before the contract of the analysis (decision 99)
	lr.rules = map[core.Stage]*core.BusinessRule{core.Analysis: changesRule(core.RuleYes, "Desconto passa a 15%")}
	step(t, e, d, a)
	if d.Status != core.LinkPending || d.Link.Then != core.RuleBlocked || d.RuleBlock == nil || d.Stage != core.Analysis {
		t.Fatalf("%+v", d)
	}
	if _, err := e.AcceptRule(d.ID, "", "Ana", nil); !errors.Is(err, ErrNoRuleBlock) {
		t.Fatal("rule decided before the linked demand", err)
	}
	origin, first, err := e.CreateLinked(d.ID, core.Improvement, "Ana")
	if err != nil || origin.Status != core.RuleBlocked {
		t.Fatal(err, origin.Status)
	}
	lastEvent(t, e, d.ID, core.RuleBlocked)
	if origin, err = e.AcceptRule(d.ID, "", "Ana", nil); err != nil || !core.WaitsLinkedPR(origin) {
		t.Fatal(err, origin.Status)
	}

	if err := e.Control(first.ID, "cancel", "Carla"); err != nil {
		t.Fatal(err)
	}
	back := load(t, e, d.ID)
	if back.Status != core.LinkPending || back.Link.Decision != nil || len(back.Link.Undone) != 1 || back.Link.Undone[0].DemandID != first.ID || back.Link.Undone[0].UndoneAt == "" || back.Link.Then != "queued" {
		t.Fatalf("%+v %+v", back.Status, back.Link)
	}
	if ev := lastEvent(t, e, d.ID, core.LinkPending); !strings.Contains(ev.Message, "foi cancelada por Carla") {
		t.Fatal(ev)
	}
	// The decision undone while a stage ran: the queue asks again.
	back.Link.Decision = &core.LinkDecision{Action: core.LinkCreated, DemandID: first.ID}
	back.Status = "queued"
	e.Store.Put("demand", back.ID, back)
	e.active[back.ID] = active{}
	e.unlinkCancelled(load(t, e, first.ID), "Carla")
	delete(e.active, back.ID)
	if saved := load(t, e, d.ID); saved.Status != "queued" || saved.Link.Decision != nil {
		t.Fatal("decision kept or demand held while running", saved.Status)
	}
	e.Store.Put("agent", a.ID, a)
	tickAndWait(e)
	if saved := load(t, e, d.ID); saved.Status != core.LinkPending || saved.Link.Then != "queued" {
		t.Fatal("the queue took a demand without a decision on its linked demand", saved.Status)
	}

	_, second, err := e.CreateLinked(d.ID, core.Bug, "Ana")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Control(d.ID, "cancel", "Ana"); err != nil {
		t.Fatal(err)
	}
	if ev := lastEvent(t, e, second.ID, "link_cancelled"); !strings.Contains(ev.Message, "Esta demanda continua") {
		t.Fatal(ev)
	}
	if load(t, e, second.ID).Status == "cancelled" {
		t.Fatal("linked demand cancelled with its origin")
	}
}

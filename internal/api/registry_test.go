package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
)

// The deadline of a wait for a person is off by default and kept by a save that does not send it; the
// form sends it with its flag, and the moment it was set is the controller's.
func TestWaitDeadlineOfAProduct(t *testing.T) {
	ts, s := apiFixture(t)
	code, body := req(t, ts, "POST", "/products", "admin", productJSON(), nil)
	var p core.Product
	if json.Unmarshal([]byte(body), &p); code != 200 || p.WaitDeadlineDays != 0 || p.WaitDeadlineAt != "" {
		t.Fatal(code, body)
	}
	save := func(fields map[string]any) (int, string) {
		in := map[string]any{"name": "Produto", "repo_url": p.RepoURL, "base_branch": "main", "target_branch": "release", "provider": "github", "repository": "org/repo",
			"checks": []core.Check{{Name: "unit", Kind: "unit", Command: "npm test"}}, "enabled": true}
		for k, v := range fields {
			in[k] = v
		}
		return req(t, ts, "PUT", "/products/"+p.ID, "admin", core.JSON(in), nil)
	}
	// Without the flag the value sent is ignored: a client that does not know it never changes it.
	if code, body = save(map[string]any{"wait_deadline_days": 3}); code != 200 {
		t.Fatal(code, body)
	}
	s.Get("product", p.ID, &p)
	if p.WaitDeadlineDays != 0 {
		t.Fatal("saved without the flag", p.WaitDeadlineDays)
	}
	if code, body = save(map[string]any{"wait_deadline_days": 61, "wait_deadline": true}); code != 400 || !strings.Contains(body, "dias úteis") {
		t.Fatal(code, body)
	}
	if code, body = save(map[string]any{"wait_deadline_days": 3, "wait_deadline": true, "wait_deadline_at": "2020-01-01T00:00:00Z"}); code != 200 {
		t.Fatal(code, body)
	}
	s.Get("product", p.ID, &p)
	if p.WaitDeadlineDays != 3 || p.WaitDeadlineAt == "" || strings.HasPrefix(p.WaitDeadlineAt, "2020") {
		t.Fatalf("%+v", p)
	}
	at := p.WaitDeadlineAt
	if code, body = save(nil); code != 200 {
		t.Fatal(code, body)
	}
	s.Get("product", p.ID, &p)
	if p.WaitDeadlineDays != 3 || p.WaitDeadlineAt != at {
		t.Fatal("a save without the field changed it", p.WaitDeadlineDays, p.WaitDeadlineAt)
	}
	// Another number of days keeps the moment it was turned on: the count of the stops does not start over.
	if code, body = save(map[string]any{"wait_deadline_days": 5, "wait_deadline": true}); code != 200 {
		t.Fatal(code, body)
	}
	s.Get("product", p.ID, &p)
	if p.WaitDeadlineDays != 5 || p.WaitDeadlineAt != at {
		t.Fatal("another number of days moved the start", p.WaitDeadlineDays, p.WaitDeadlineAt)
	}
	if code, body = save(map[string]any{"wait_deadline_days": 0, "wait_deadline": true}); code != 200 {
		t.Fatal(code, body)
	}
	var off core.Product
	if s.Get("product", p.ID, &off); off.WaitDeadlineDays != 0 {
		t.Fatal(off.WaitDeadlineDays)
	}
}

// A proposal of a change of the registration is applied or dismissed only by who edits products, with
// the validations of the form; the pages list it with the durations on record; a recurring cause is
// dismissed by who manages the coordinator; a hand edit that does what a proposal asks applies it.
func TestRegistryProposalsByAPerson(t *testing.T) {
	var e *engine.Engine
	ts, s := apiFixtureWith(t, func(x *engine.Engine) { e = x })
	addRole(t, s, "conduz", core.PermDemandsOperate, core.PermDemandsDecide)
	ana, _ := namedUser(t, ts, "Ana", "ana@exemplo.test", "conduz")
	p := core.Product{ID: core.ID(), Name: "Loja", RepoURL: "https://git.exemplo.test/loja.git", BaseBranch: "main", TargetBranch: "main", Provider: "github", Repository: "org/loja", MaxIterations: 3, MaxConcurrent: 1, Enabled: true,
		Checks: []core.Check{{Name: "e2e", Kind: "browser", Command: "npm run e2e", TimeoutSeconds: 1200}, {Name: "unit", Kind: "unit", Command: "npm test"}}}
	s.Put("product", p.ID, p)
	d := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Title: "Pedido", Status: "failed", Stage: core.Testing, CreatedAt: core.Now()}
	s.Put("demand", d.ID, d)
	run := core.Run{ID: core.ID(), DemandID: d.ID, Stage: core.Testing, StartedAt: core.Now(), Checks: []core.CheckResult{{Name: "e2e", DurationMS: 1637000}, {Name: "e2e", DurationMS: 1200000, TimedOut: true}}}
	s.Put("run", run.ID, run)

	limit, err := e.ProposeRegistry(core.RegistryProposalInput{Kind: core.ProposeCheckLimit, Check: "E2E", Seconds: 2100, Evidence: "A suíte levou 9999 s."}, d.ID, "c1", core.ProposedByAgent)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.ProposeRegistry(core.RegistryProposalInput{Kind: core.ProposeCheckLimit, Check: "e2e", Seconds: 9000}, d.ID, "c1", core.ProposedByAgent); err == nil {
		t.Fatal("a limit over 4 times the current one was accepted")
	}
	// The pages: the evidence the proposer cited and the durations on record, apart.
	code, body := req(t, ts, "GET", "/coordinator", "admin", "", nil)
	var page struct {
		Proposals []proposalView `json:"proposals"`
	}
	if json.Unmarshal([]byte(body), &page); code != 200 || len(page.Proposals) != 1 || !page.Proposals[0].CanDecide || page.Proposals[0].Cited[0] != 9999 ||
		page.Proposals[0].Recorded != "1637 s (medição incompleta), 1200 s (esgotou o limite)" || !strings.Contains(page.Proposals[0].Text, "de 1200 para 2100 s") {
		t.Fatal(code, body)
	}
	if code, body = req(t, ts, "GET", "/products/"+p.ID+"/registry", "admin", "", nil); code != 200 || !strings.Contains(body, `"wait_deadline_days":0`) || !strings.Contains(body, limit.ID) {
		t.Fatal(code, body)
	}
	// The lists: who edits products or manages the coordinator; nobody else.
	for _, path := range []string{"/registry/proposals", "/products/" + p.ID + "/registry"} {
		if code, body = req(t, ts, "GET", path, "requester", "", nil); code != 403 {
			t.Fatal(path, code, body)
		}
	}
	if code, body = req(t, ts, "GET", "/registry/proposals", "admin", "", nil); code != 200 || !strings.Contains(body, limit.ID) || !strings.Contains(body, `"can_decide":true`) {
		t.Fatal(code, body)
	}
	// Without products.manage, no; with it, the registration changes and the proposal is applied once.
	if code, body = req(t, ts, "POST", "/registry/proposals/"+limit.ID+"/apply", "requester", "{}", nil); code != 403 {
		t.Fatal(code, body)
	}
	if code, body = req(t, ts, "POST", "/registry/proposals/"+limit.ID+"/apply", "admin", "{}", nil); code != 200 || !strings.Contains(body, "subiu de 1200 para 2100 s") {
		t.Fatal(code, body)
	}
	var saved core.Product
	if s.Get("product", p.ID, &saved); saved.Checks[0].TimeoutSeconds != 2100 || saved.Checks[1].TimeoutSeconds == 2100 {
		t.Fatalf("%+v", saved.Checks)
	}
	if code, _ = req(t, ts, "POST", "/registry/proposals/"+limit.ID+"/apply", "admin", "{}", nil); code != 404 {
		t.Fatal("applied twice", code)
	}
	var applied core.RegistryProposal
	if s.Get(core.RegistryProposalKind, limit.ID, &applied); applied.Status != core.ProposalApplied || applied.AppliedBy == "" || applied.AppliedAt == "" {
		t.Fatalf("%+v", applied)
	}
	// The change is a derived event in the queue.
	queue, _ := s.Reevaluations(core.ReevalQueued)
	if len(queue) != 1 || queue[0].Event != core.ReevalRegistry || len(queue[0].Limits) != 1 || queue[0].Limits[0].To != 2100 || queue[0].ProposalID != limit.ID {
		t.Fatalf("%+v", queue)
	}

	// Dismissed with a reason only.
	res, _ := e.ProposeRegistry(core.RegistryProposalInput{Kind: core.ProposeSharedResource, Resource: "base-homologacao", Capacity: 1}, d.ID, "c1", core.ProposedByAgent)
	if code, body = req(t, ts, "POST", "/registry/proposals/"+res.ID+"/dismiss", "admin", `{"reason":" "}`, nil); code != 400 {
		t.Fatal(code, body)
	}
	if code, body = req(t, ts, "POST", "/registry/proposals/"+res.ID+"/dismiss", "admin", `{"reason":"o ambiente é por demanda"}`, nil); code != 200 {
		t.Fatal(code, body)
	}

	// The responsible person: applied with a person who may answer for the product.
	owner, _ := e.ProposeRegistry(core.RegistryProposalInput{Kind: core.ProposeOwner}, d.ID, "c1", core.ProposedByAgent)
	if code, body = req(t, ts, "POST", "/registry/proposals/"+owner.ID+"/apply", "admin", "{}", nil); code != 400 {
		t.Fatal(code, body)
	}
	if code, body = req(t, ts, "POST", "/registry/proposals/"+owner.ID+"/apply", "admin", `{"owner":"nao-existe"}`, nil); code != 400 || !strings.Contains(body, "usuário ativo") {
		t.Fatal(code, body)
	}
	if code, body = req(t, ts, "POST", "/registry/proposals/"+owner.ID+"/apply", "admin", core.JSON(map[string]string{"owner": ana.ID}), nil); code != 200 {
		t.Fatal(code, body)
	}
	if s.Get("product", p.ID, &saved); saved.Owner != ana.ID {
		t.Fatal(saved.Owner)
	}
	// The responsible person is also a new fact of the registration, durably
	// recorded even though it does not raise a time limit.
	if queue, _ = s.Reevaluations(core.ReevalQueued); len(queue) != 2 {
		t.Fatalf("owner change did not add exactly one fact: %+v", queue)
	}

	// A hand edit that does what a proposal asks applies it, with what changed.
	hand, err := e.ProposeRegistry(core.RegistryProposalInput{Kind: core.ProposeCheckLimit, Check: "unit", Seconds: 900}, d.ID, "c1", core.ProposedByAgent)
	if err != nil {
		t.Fatal(err)
	}
	form := map[string]any{"name": "Loja", "repo_url": p.RepoURL, "base_branch": "main", "target_branch": "main", "provider": "github", "repository": "org/loja", "max_iterations": 3, "max_concurrent": 1, "enabled": true,
		"checks": []core.Check{{Name: "e2e", Kind: "browser", Command: "npm run e2e", TimeoutSeconds: 2100}, {Name: "unit", Kind: "unit", Command: "npm test", TimeoutSeconds: 1200}}}
	if code, body = req(t, ts, "PUT", "/products/"+p.ID, "admin", core.JSON(form), nil); code != 200 {
		t.Fatal(code, body)
	}
	if s.Get(core.RegistryProposalKind, hand.ID, &applied); applied.Status != core.ProposalApplied || !strings.Contains(applied.Change, "alterado à mão") {
		t.Fatalf("%+v", applied)
	}
	if queue, _ = s.Reevaluations(core.ReevalQueued); len(queue) != 3 {
		t.Fatalf("%+v", queue)
	}

	// A recurring cause: dismissed by who manages the coordinator, with a reason.
	it := core.RecurringCause{ID: core.ID(), ProductID: p.ID, Print: "abc", Text: "A verificação e2e passou do limite", Status: core.RecurringOpen, Stops: []core.RecurringStop{}, Demands: []string{d.ID}, LastAt: core.Now(), CreatedAt: core.Now()}
	s.Put(core.RecurringKind, it.ID, it)
	if code, body = req(t, ts, "GET", "/coordinator", "admin", "", nil); !strings.Contains(body, `"recurring":[{"id":"`+it.ID) {
		t.Fatal(code, body)
	}
	if code, body = req(t, ts, "POST", "/registry/recurring/"+it.ID+"/dismiss", "admin", `{"reason":""}`, nil); code != 400 {
		t.Fatal(code, body)
	}
	if code, body = req(t, ts, "POST", "/registry/recurring/"+it.ID+"/dismiss", "admin", `{"reason":"são causas diferentes"}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	if code, _ = req(t, ts, "POST", "/registry/recurring/"+it.ID+"/dismiss", "admin", `{"reason":"de novo"}`, nil); code != 404 {
		t.Fatal(code)
	}
	var dismissed core.RecurringCause
	if s.Get(core.RecurringKind, it.ID, &dismissed); dismissed.Status != core.RecurringDismissed || dismissed.Reason != "são causas diferentes" {
		t.Fatalf("%+v", dismissed)
	}
	// The news of who manages the coordinator carry the proposals and the end of the recurring cause;
	// who only conducts demands does not see them.
	addRole(t, s, "gestao", core.PermCoordinator, core.PermProducts)
	_, gestaoC := namedUser(t, ts, "Gil", "gil@exemplo.test", "gestao")
	if _, body = call(t, ts, "GET", "/me/news", "", gestaoC, ""); !strings.Contains(body, "Proposta de ajuste do cadastro") || !strings.Contains(body, "Causa recorrente") {
		t.Fatal(body)
	}
	_, anaC := namedUser(t, ts, "Ana Dois", "ana2@exemplo.test", "conduz")
	if _, body = call(t, ts, "GET", "/me/news", "", anaC, ""); strings.Contains(body, "Proposta de ajuste") || strings.Contains(body, "Causa recorrente") {
		t.Fatal(body)
	}
}

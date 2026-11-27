package api

import (
	"encoding/json"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
	"strings"
	"testing"
)

func createDemand(t *testing.T, ts testServer, fields map[string]any) core.Demand {
	t.Helper()
	code, body := req(t, ts, "POST", "/demands", "requester", core.JSON(fields), nil)
	if code != 201 {
		t.Fatal(code, body)
	}
	var d core.Demand
	json.Unmarshal([]byte(body), &d)
	return d
}

// The kind is required at creation, by the API as by the panel, without a default; the visual
// proposal exists only for improvements.
func TestDemandKindIsRequiredAtCreation(t *testing.T) {
	ts, s := apiFixture(t)
	p := createProduct(t, ts)
	for name, c := range map[string]struct {
		fields map[string]any
		want   string
	}{
		"missing":       {map[string]any{"product_id": p.ID, "title": "T", "description": "D"}, "informe o tipo da demanda"},
		"invalid":       {map[string]any{"product_id": p.ID, "title": "T", "description": "D", "kind": "feature", "ref": core.ID()}, "informe o tipo da demanda"},
		"visual on bug": {map[string]any{"product_id": p.ID, "title": "T", "description": "D", "kind": "bug", "ref": core.ID(), "visual_proposal": true}, "proposta visual só pode ser pedida numa melhoria"},
	} {
		code, body := req(t, ts, "POST", "/demands", "requester", core.JSON(c.fields), nil)
		if code != 400 || !strings.Contains(body, c.want) {
			t.Fatal(name, code, body)
		}
	}
	if ds, _ := store.List[core.Demand](s, "demand"); len(ds) != 0 {
		t.Fatal("invalid demand created", ds)
	}
	d := createDemand(t, ts, map[string]any{"product_id": p.ID, "title": "Exportar", "description": "CSV", "kind": "improvement", "ref": core.ID(), "visual_proposal": true})
	bug := createDemand(t, ts, map[string]any{"product_id": p.ID, "title": "Total errado", "description": "Soma", "kind": "bug", "ref": core.ID()})
	if d.Kind != core.Improvement || !d.VisualProposal || bug.Kind != core.Bug || bug.VisualProposal || d.Status != "queued" || d.Stage != core.Analysis {
		t.Fatalf("%+v %+v", d, bug)
	}
	if c := card(getBoard(t, ts, "viewer"), d.ID); c.Kind != core.Improvement || c.Column != "backlog" {
		t.Fatalf("%+v", c)
	}
	if _, body := req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil); !strings.Contains(body, "Demanda recebida de requester, melhoria com pedido de proposta visual.") {
		t.Fatal(body)
	}
}

// Kind and visual proposal follow the rule of the request: editable only in the backlog, with
// the author and what changed in the event.
func TestKindIsEditableOnlyInBacklog(t *testing.T) {
	ts, s := apiFixture(t)
	p := createProduct(t, ts)
	d := createDemand(t, ts, map[string]any{"product_id": p.ID, "title": "T", "description": "D", "kind": "bug", "ref": core.ID(), "paused": true})
	edit := func(fields map[string]any) (int, string) {
		base := map[string]any{"title": "T", "description": "D"}
		for k, v := range fields {
			base[k] = v
		}
		return req(t, ts, "PUT", "/demands/"+d.ID, "requester", core.JSON(base), nil)
	}
	if code, body := edit(nil); code != 400 || !strings.Contains(body, "informe o tipo") {
		t.Fatal("edit without kind", code, body)
	}
	if code, _ := edit(map[string]any{"kind": "bug", "visual_proposal": true}); code != 400 {
		t.Fatal("visual proposal on a bug", code)
	}
	if code, body := edit(map[string]any{"kind": "improvement", "visual_proposal": true}); code != 200 {
		t.Fatal(code, body)
	}
	var stored core.Demand
	s.Get("demand", d.ID, &stored)
	if stored.Kind != core.Improvement || !stored.VisualProposal {
		t.Fatalf("%+v", stored)
	}
	if code, _ := edit(map[string]any{"kind": "improvement"}); code != 200 {
		t.Fatal(code)
	}
	_, body := req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	for _, want := range []string{"Pedido editado por requester: tipo (melhoria), proposta visual pedida.", "Pedido editado por requester: proposta visual retirada."} {
		if !strings.Contains(body, want) {
			t.Fatal("missing", want, body)
		}
	}
	s.Get("demand", d.ID, &stored)
	stored.StartedAt, stored.Status = core.Now(), "running"
	s.Put("demand", d.ID, stored)
	if code, _ := edit(map[string]any{"kind": "bug"}); code != 409 {
		t.Fatal("kind changed after an agent took the demand", code)
	}
}

func awaitingApproval(t *testing.T, ts testServer, s *store.Store, productID string) core.Demand {
	t.Helper()
	d := createDemand(t, ts, map[string]any{"product_id": productID, "title": "Exportar vendas", "description": "CSV", "kind": "improvement", "ref": core.ID()})
	d.StartedAt, d.Workspace, d.Status = core.Now(), "ws", core.AwaitingApproval
	d.Proposal = &core.DemandProposal{Proposal: core.Proposal{Understanding: "Entendi", Proposed: "Botão exportar", Impacts: []string{"novo botão"}, AffectedRoutines: []string{"Vendas (web/vendas.js)"}, AcceptanceCriteria: []string{"CSV respeita filtros"}}, RunID: "r1", AgentID: "a1", CreatedAt: core.Now()}
	s.Put("demand", d.ID, d)
	return d
}

// The card of a proposal waiting for a human: analysis column, attention and only the actions
// that apply; approve and return are write actions with the author in the event.
func TestProposalRoutesCardAndRoles(t *testing.T) {
	ts, s := apiFixture(t)
	p := createProduct(t, ts)
	d := awaitingApproval(t, ts, s, p.ID)
	c := card(getBoard(t, ts, "viewer"), d.ID)
	if c.Column != "analysis" || c.Status != core.AwaitingApproval || c.Attention == nil || c.Attention.Kind != "awaiting_approval" || c.Note != "" {
		t.Fatalf("%+v", c)
	}
	if strings.Join(c.Actions, ",") != "prioritize,approve_proposal,return_proposal,move,cancel" {
		t.Fatal(c.Actions)
	}
	for _, route := range []string{"approve", "return"} {
		if code, _ := req(t, ts, "POST", "/demands/"+d.ID+"/proposal/"+route, "viewer", `{"text":"x"}`, nil); code != 403 {
			t.Fatal("viewer acted on the proposal", route, code)
		}
		if code, _ := req(t, ts, "POST", "/demands/nao-existe/proposal/"+route, "requester", `{"text":"x"}`, nil); code != 404 {
			t.Fatal(route, code)
		}
	}
	for _, action := range []string{"pause", "retry"} {
		if code, _ := req(t, ts, "POST", "/demands/"+d.ID+"/"+action, "requester", "", nil); code != 409 {
			t.Fatal(action, "accepted on a proposal awaiting approval", code)
		}
	}
	for _, text := range []string{`{}`, `{"text":"   "}`, core.JSON(map[string]string{"text": strings.Repeat("é", core.MaxReturnText+1)})} {
		if code, body := req(t, ts, "POST", "/demands/"+d.ID+"/proposal/return", "requester", text, nil); code != 400 || !strings.Contains(body, "explique o que faltou") {
			t.Fatal("return without a valid text", code, body)
		}
	}
	code, body := req(t, ts, "POST", "/demands/"+d.ID+"/proposal/return", "requester", `{"text":"  Faltou o relatório de comissões.  "}`, nil)
	if code != 200 {
		t.Fatal(code, body)
	}
	var stored core.Demand
	s.Get("demand", d.ID, &stored)
	if stored.Status != "queued" || stored.Stage != core.Analysis || stored.Iteration != 1 || len(stored.ProposalReturns) != 1 || stored.ProposalReturns[0].By != "requester" || stored.ProposalReturns[0].Text != "Faltou o relatório de comissões." || stored.Proposal == nil {
		t.Fatalf("%+v", stored)
	}
	if c = card(getBoard(t, ts, "viewer"), d.ID); c.Column != "analysis" || core.Contains(c.Actions, "approve_proposal") || c.Attention != nil {
		t.Fatalf("%+v", c)
	}
	if code, _ = req(t, ts, "POST", "/demands/"+d.ID+"/proposal/approve", "admin", "", nil); code != 409 {
		t.Fatal("approved a proposal that is not waiting", code)
	}
	stored.Status = core.AwaitingApproval
	s.Put("demand", d.ID, stored)
	if code, body = req(t, ts, "POST", "/demands/"+d.ID+"/proposal/approve", "admin", "", nil); code != 200 {
		t.Fatal(code, body)
	}
	s.Get("demand", d.ID, &stored)
	if stored.Stage != core.Development || stored.Status != "queued" || stored.Proposal.ApprovedBy != "admin" || stored.Proposal.ApprovedAt == "" || len(stored.ProposalReturns) != 1 {
		t.Fatalf("%+v", stored)
	}
	if c = card(getBoard(t, ts, "viewer"), d.ID); c.Column != "awaiting_development" || core.Contains(c.Actions, "return_proposal") {
		t.Fatalf("%+v", c)
	}
	if code, _ = req(t, ts, "POST", "/demands/"+d.ID+"/proposal/return", "requester", `{"text":"x"}`, nil); code != 409 {
		t.Fatal("returned an approved proposal", code)
	}
	_, body = req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	for _, want := range []string{"Proposta devolvida por requester: Faltou o relatório de comissões.", "Proposta aprovada por admin.", `"approved_by":"admin"`, `"proposal_returns":[{"by":"requester"`} {
		if !strings.Contains(body, want) {
			t.Fatal("missing", want, body)
		}
	}
	// Cancelling stays available while the proposal waits.
	other := awaitingApproval(t, ts, s, p.ID)
	if code, _ = req(t, ts, "POST", "/demands/"+other.ID+"/cancel", "requester", "", nil); code != 200 {
		t.Fatal("cancel refused", code)
	}
}

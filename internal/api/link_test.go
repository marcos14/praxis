package api

import (
	"encoding/json"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
	"strings"
	"testing"
)

// linkPending creates, in the product of origin, a demand whose analysis declared a change in
// target, waiting for a human.
func linkPending(t *testing.T, ts testServer, s *store.Store, originID string, target core.Product) core.Demand {
	t.Helper()
	d := createDemand(t, ts, map[string]any{"product_id": originID, "title": "Status no chat", "description": "Mostrar o status do pedido no chat", "kind": "improvement", "ref": core.ID()})
	d.StartedAt, d.Workspace, d.Status, d.Stage = core.Now(), "ws", core.LinkPending, core.Analysis
	d.Proposal = &core.DemandProposal{Proposal: core.Proposal{Understanding: "u", Proposed: "p", Impacts: []string{"i"}, AffectedRoutines: []string{"r"}, AcceptanceCriteria: []string{"c"}}, RunID: "r1", AgentID: "a1", CreatedAt: core.Now()}
	d.Link = &core.DemandLink{LinkRequest: core.LinkRequest{Source: target.Slug, Title: "Expor o status", Contract: "GET /status", AcceptanceCriteria: []string{"devolve 200"}}, ProductID: target.ID, ProductName: target.Name, RunID: "r1", AgentID: "a1", DeclaredAt: core.Now(), Then: core.AwaitingApproval}
	s.Put("demand", d.ID, d)
	return d
}

// The decision on a linked demand: card with attention and the actions that apply, demands.decide
// to act, kind required to create, text required to go on without it; the link shows in both
// cards and in both pages, and a reference-only product only allows going on without it.
func TestLinkRoutesCardAndPages(t *testing.T) {
	ts, s := apiFixture(t)
	var target, origin, reference core.Product
	for name, p := range map[string]*core.Product{"API de Webhooks": &target, "Referência": &reference} {
		code, body := req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"name": name, "reference_only": name == "Referência"}), nil)
		if code != 200 {
			t.Fatal(code, body)
		}
		json.Unmarshal([]byte(body), p)
	}
	code, body := req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"name": "Chat", "sources": []core.Source{{ProductID: target.ID, Purpose: "API"}, {ProductID: reference.ID, Purpose: "Regras"}}}), nil)
	if code != 200 {
		t.Fatal(code, body)
	}
	json.Unmarshal([]byte(body), &origin)
	d := linkPending(t, ts, s, origin.ID, target)

	c := card(getBoard(t, ts, "viewer"), d.ID)
	if c.Column != "analysis" || c.Attention == nil || c.Attention.Kind != core.LinkPending || !strings.Contains(c.Attention.Reason, "API de Webhooks (@api-de-webhooks)") || strings.Join(c.Actions, ",") != "prioritize,create_link,skip_link,move,cancel" {
		t.Fatalf("%+v", c)
	}
	for route, in := range map[string]string{"create": `{"kind":"bug"}`, "skip": `{"text":"segue"}`} {
		if code, _ := req(t, ts, "POST", "/demands/"+d.ID+"/link/"+route, "viewer", in, nil); code != 403 {
			t.Fatal("viewer decided", route, code)
		}
		if code, _ := req(t, ts, "POST", "/demands/nao-existe/link/"+route, "requester", in, nil); code != 404 {
			t.Fatal(route, code)
		}
	}
	for route, in := range map[string]string{"create": `{"kind":""}`, "skip": `{"text":"  "}`} {
		if code, _ := req(t, ts, "POST", "/demands/"+d.ID+"/link/"+route, "requester", in, nil); code != 400 {
			t.Fatal("invalid decision accepted", route, code)
		}
	}
	if code, body := req(t, ts, "POST", "/demands/"+d.ID+"/link/create", "requester", `{"kind":"bug"}`, nil); code != 200 || !strings.Contains(body, `"awaiting_approval"`) {
		t.Fatal(code, body)
	}
	var stored core.Demand
	s.Get("demand", d.ID, &stored)
	linkedID := stored.Link.Decision.DemandID
	if stored.Status != core.AwaitingApproval || stored.Link.Decision.By != "requester" || linkedID == "" {
		t.Fatalf("%+v", stored.Link)
	}
	if code, _ := req(t, ts, "POST", "/demands/"+d.ID+"/link/skip", "requester", `{"text":"segue"}`, nil); code != 409 {
		t.Fatal("decided twice", code)
	}
	board := getBoard(t, ts, "viewer")
	o, l := card(board, d.ID), card(board, linkedID)
	if o.Link == nil || o.Link.Role != "linked" || o.Link.DemandID != linkedID || o.Link.Product != "API de Webhooks" || o.Link.Column != "backlog" {
		t.Fatalf("%+v", o.Link)
	}
	if l.Column != "backlog" || l.Kind != core.Bug || l.Link == nil || l.Link.Role != "origin" || l.Link.DemandID != d.ID || l.Link.Title != "Status no chat" {
		t.Fatalf("%+v", l)
	}
	for id, want := range map[string]string{d.ID: linkedID, linkedID: d.ID} {
		code, body := req(t, ts, "GET", "/demands/"+id, "viewer", "", nil)
		var view struct {
			Link *linkView `json:"link"`
		}
		json.Unmarshal([]byte(body), &view)
		if code != 200 || view.Link == nil || view.Link.DemandID != want {
			t.Fatal(id, code, body)
		}
	}
	// Approved, the origin waits in the queue for the linked PR, visible on the board.
	stored.Proposal.ApprovedAt, stored.Stage, stored.Status = core.Now(), core.Development, "queued"
	s.Put("demand", stored.ID, stored)
	if o := card(getBoard(t, ts, "viewer"), d.ID); !o.WaitingLink || !strings.Contains(o.Note, "Esperando a demanda ligada") || o.Column != "awaiting_development" || o.Attention != nil {
		t.Fatalf("%+v", o)
	}

	// A reference-only product: only going on without it.
	r := linkPending(t, ts, s, origin.ID, reference)
	c = card(getBoard(t, ts, "viewer"), r.ID)
	if strings.Join(c.Actions, ",") != "prioritize,skip_link,move,cancel" || !strings.Contains(c.Attention.Reason, "só de referência") {
		t.Fatalf("%+v", c)
	}
	if code, body := req(t, ts, "POST", "/demands/"+r.ID+"/link/create", "requester", `{"kind":"bug"}`, nil); code != 409 || !strings.Contains(body, "só de referência") {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "POST", "/demands/"+r.ID+"/link/skip", "requester", `{"text":"As regras já cobrem o caso."}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	s.Get("demand", r.ID, &stored)
	if stored.Status != core.AwaitingApproval || stored.Link.Decision.Action != core.LinkSkipped || len(stored.HumanNotes) != 1 || !strings.Contains(stored.HumanNotes[0].Text, "As regras já cobrem o caso.") {
		t.Fatalf("%+v", stored)
	}
}

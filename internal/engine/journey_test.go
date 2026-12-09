package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/runner"
)

// journeyAzure is one fake Azure DevOps for the whole journey of a card: it answers the query of
// the board, the reads, the updates (refusing one whose test of the revision does not hold), the
// comments, the configuration of the backlog and the pull request, and keeps every write it got.
type journeyAzure struct {
	t      *testing.T
	mu     sync.Mutex
	items  map[int]*journeyItem
	writes []string
}

type journeyItem struct {
	rev       int
	fields    map[string]any
	relations []map[string]any
	comments  []string
}

func (a *journeyAzure) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.Header.Get("Authorization") != "Basic OnBhdC1kby1wcm9kdXRvLWRlLXRlc3Rl" { // ":pat-do-produto-de-teste"
		a.t.Error("authorization", r.Method, r.URL.Path, r.Header.Get("Authorization"))
	}
	w.Header().Set("Content-Type", "application/json")
	segs := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	last := segs[len(segs)-1]
	answer := func(id int, it *journeyItem, relations bool) map[string]any {
		out := map[string]any{"id": id, "rev": it.rev, "fields": it.fields}
		if relations {
			out["relations"] = it.relations
		}
		return out
	}
	switch {
	case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/_apis/wit/wiql"):
		ids := []int{}
		for id := range a.items {
			ids = append(ids, id)
		}
		sort.Ints(ids)
		list := []map[string]int{}
		for _, id := range ids {
			list = append(list, map[string]int{"id": id})
		}
		json.NewEncoder(w).Encode(map[string]any{"queryType": "flat", "workItems": list})
	case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/_apis/wit/workitemsbatch"):
		var in struct {
			IDs []int `json:"ids"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		list := []map[string]any{}
		for _, id := range in.IDs {
			if it := a.items[id]; it != nil {
				list = append(list, answer(id, it, false))
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"count": len(list), "value": list})
	case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/_apis/work/backlogconfiguration"):
		w.Write([]byte(`{"backlogFields":{"typeFields":{"Order":"Microsoft.VSTS.Common.BacklogPriority"}}}`))
	case r.Method == "GET" && strings.Contains(r.URL.Path, "/pullrequests/"):
		w.Write([]byte(`{"pullRequestId":` + last + `,"repository":{"id":"repo-guid","project":{"id":"project-guid"}}}`))
	case strings.HasSuffix(r.URL.Path, "/comments"):
		id, _ := strconv.Atoi(segs[len(segs)-2])
		it := a.items[id]
		if it == nil {
			w.WriteHeader(404)
			return
		}
		if r.Method == "GET" {
			list := []map[string]string{}
			for _, c := range it.comments {
				list = append(list, map[string]string{"text": c})
			}
			json.NewEncoder(w).Encode(map[string]any{"comments": list})
			return
		}
		var in struct {
			Text string `json:"text"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		it.comments = append(it.comments, in.Text)
		// A comment is a new revision of the work item, as in Azure DevOps.
		it.rev++
		a.writes = append(a.writes, "comment "+strconv.Itoa(id))
		w.Write([]byte(`{"id":1}`))
	case strings.Contains(r.URL.Path, "/_apis/wit/workitems/"):
		id, _ := strconv.Atoi(last)
		it := a.items[id]
		if it == nil {
			w.WriteHeader(404)
			return
		}
		if r.Method == "PATCH" {
			var ops []struct {
				Op    string `json:"op"`
				Path  string `json:"path"`
				Value any    `json:"value"`
			}
			json.NewDecoder(r.Body).Decode(&ops)
			if len(ops) < 2 || ops[0].Op != "test" || ops[0].Path != "/rev" || int(ops[0].Value.(float64)) != it.rev {
				w.WriteHeader(412)
				w.Write([]byte(`{"message":"VS403351: changed.","typeName":"WorkItemRevisionMismatchException"}`))
				return
			}
			for _, op := range ops[1:] {
				switch {
				case op.Path == "/relations/-":
					it.relations = append(it.relations, op.Value.(map[string]any))
					a.writes = append(a.writes, "link "+strconv.Itoa(id))
				case strings.HasPrefix(op.Path, "/fields/"):
					name := strings.TrimPrefix(op.Path, "/fields/")
					it.fields[name] = op.Value
					a.writes = append(a.writes, "set "+strconv.Itoa(id)+" "+name)
				default:
					a.t.Error("op", op)
				}
			}
			it.rev++
		}
		json.NewEncoder(w).Encode(answer(id, it, r.URL.Query().Get("$expand") == "relations"))
	default:
		a.t.Error("unexpected", r.Method, r.URL.String())
		w.WriteHeader(404)
	}
}

func (a *journeyAzure) text(id int, field string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, _ := a.items[id].fields[field].(string)
	return s
}

func (a *journeyAzure) number(id int, field string) float64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	n, _ := a.items[id].fields[field].(float64)
	return n
}

func (a *journeyAzure) written() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string{}, a.writes...)
}

// journeyRunner answers the triage of a card and the analysis of an improvement.
type journeyRunner struct {
	*fakeRunner
	mu      sync.Mutex
	triages int
}

func (r *journeyRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	if req.Run.Stage == core.Triage {
		r.mu.Lock()
		r.triages++
		r.mu.Unlock()
		return runner.Result{Report: triageAnswer()}, nil
	}
	res, err := r.fakeRunner.Execute(ctx, req)
	if req.Run.Stage == core.Analysis && req.Demand.Kind == core.Improvement {
		res.Report.Proposal = &core.Proposal{Understanding: "O financeiro exporta as vendas à mão.", Proposed: "Exportar as vendas em CSV por período.", Impacts: []string{"Relatório de vendas"}, AffectedRoutines: []string{"Relatório de vendas (README.md)"}, AcceptanceCriteria: []string{"O CSV traz as vendas do período <escolhido>"},
			UserStory: &core.UserStory{Who: "analista financeiro", What: "exportar as vendas por período", Why: "fechar o mês sem planilha manual"}, Requirements: []string{"Filtro por período", "Arquivo CSV com cabeçalho"}}
	}
	return res, err
}

// journeyPublisher opens the PR in the repository of the product, in Azure DevOps.
type journeyPublisher struct{ url string }

func (p *journeyPublisher) Open(context.Context, core.Demand, []core.Run, string) (string, error) {
	return p.url, nil
}

// The whole journey of a card, with the real client against one Azure DevOps: the board is
// captured, the agent triages, the controller scores and orders the cards in the board; a human
// rejects one card (tag and comment) and approves the other (comment), which becomes a demand; its
// analysis is the refinement, written in the card when a human approves the proposal; and its PR
// is linked to the card. Nothing people wrote in the cards is lost, their state never changes, and
// no write of the Praxis brings a card back to the triage nor is repeated.
func TestJourneyOfACardFromTheBoardToThePullRequest(t *testing.T) {
	e, old, a, f, _ := fixture(t)
	ctx := context.Background()
	// The demand of the fixture is not part of this journey.
	old.Status = "cancelled"
	e.Store.Put("demand", old.ID, old)

	const order = "Microsoft.VSTS.Common.BacklogPriority"
	human := `<div>Exportar as <b>vendas</b> em CSV.</div>`
	azure := &journeyAzure{t: t, items: map[int]*journeyItem{
		101: {rev: 4, fields: map[string]any{"System.Title": "Exportar vendas", "System.WorkItemType": "Product Backlog Item", "System.State": "New", "System.TeamProject": "Loja",
			"System.Description": human, forge.FieldAcceptance: "<div>Gera o arquivo.</div>", "System.Tags": "cliente", "Custom.Alcance": 80.0, "Custom.Cluster_de_cliente": "Medium", order: 1999999999.0}},
		102: {rev: 2, fields: map[string]any{"System.Title": "Filtro por vendedor", "System.WorkItemType": "Product Backlog Item", "System.State": "Melhoria interna", "System.TeamProject": "Loja",
			"System.Description": "<div>Filtrar a lista.</div>", "System.Tags": "urgente; cliente"}},
	}}
	server := httptest.NewServer(azure)
	t.Cleanup(server.Close)

	p := old.Product
	p.Provider, p.ForgeURL, p.Repository, p.Slug = "azure", server.URL+"/acme", "Loja/api", "loja"
	p.Triage = &core.TriageConfig{Enabled: true, Write: true, Filter: server.URL + "/acme/Loja"}
	if err := core.ValidateProduct(&p); err != nil {
		t.Fatal(err)
	}
	token, err := e.Vault.Put("", "pat-do-produto-de-teste")
	if err != nil {
		t.Fatal(err)
	}
	p.CredentialID = token
	e.Store.Put("product", p.ID, p)
	e.Store.Put("agent", a.ID, a)
	client := forge.New()
	run := &journeyRunner{fakeRunner: f}
	e.Cards, e.Writer, e.Runner = client, client, run
	e.Publisher = &journeyPublisher{url: server.URL + "/acme/Loja/_git/api/pullrequest/7"}

	// 1. Capture, triage and score.
	state, err := e.CaptureCards(ctx, p.ID)
	if err != nil || state.Created != 2 {
		t.Fatalf("captura: %+v %v", state, err)
	}
	for round := 0; round < 4; round++ {
		e.e2eTick(t)
	}
	cards := intakes(t, e)
	if cards[101].Status != core.IntakeTriaged || cards[102].Status != core.IntakeTriaged || run.triages != 2 {
		t.Fatalf("triagem: %s %s (%d triagens) %s", cards[101].Status, cards[102].Status, run.triages, cards[101].Error)
	}
	if cards[101].Triage.Score != 70 || cards[102].Triage.Score != 72.5 {
		t.Fatal("score", cards[101].Triage.Score, cards[102].Triage.Score)
	}

	// 2. The order of the backlog follows the score: the higher score sits above (smaller value).
	e.e2eTick(t)
	if got, want := azure.number(101, order), core.OrderValue(70); got != want {
		t.Fatal("ordem do 101", got, want)
	}
	if got, want := azure.number(102, order), core.OrderValue(72.5); got != want || got >= azure.number(101, order) {
		t.Fatal("ordem do 102", got, want)
	}

	// The order changed the revision of both cards, still waiting for a decision: the next captures
	// do not send them back to the queue, and the order is not written again.
	for round := 0; round < 2; round++ {
		if state, err = e.CaptureCards(ctx, p.ID); err != nil || state.Created != 0 || state.Updated != 0 {
			t.Fatalf("recaptura depois da ordem %d: %+v %v", round, state, err)
		}
		e.e2eTick(t)
	}
	if cards = intakes(t, e); cards[101].Status != core.IntakeTriaged || cards[102].Status != core.IntakeTriaged || run.triages != 2 || len(azure.written()) != 2 {
		t.Fatal("a ordem reabriu a triagem", cards[101].Status, cards[102].Status, run.triages, azure.written())
	}

	// 3. A human rejects the card 102 and approves the 101.
	if _, err = e.RejectIntake(cards[102].ID, "O relatório de vendas já atende.", "Bia"); err != nil {
		t.Fatal(err)
	}
	var d core.Demand
	_, d, err = e.ApproveIntake(cards[101].ID, "Prioridade do trimestre.", "Bia", func(in core.Intake) (core.Demand, error) {
		c := in.Card
		d := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Title: c.Title, Description: c.Description, Acceptance: c.Acceptance, Kind: core.Improvement, Stage: core.Analysis, Status: "queued", Iteration: 1, CreatedAt: core.Now(), StageHarness: map[core.Stage]string{}, Ref: "101",
			External: &core.ExternalCard{Provider: c.Provider, Base: c.Base, Project: c.Project, ID: c.ID, Type: c.Type, URL: c.URL}}
		return d, e.Store.Put("demand", d.ID, d)
	})
	if err != nil {
		t.Fatal(err)
	}
	e.writeBack(ctx)
	azure.mu.Lock()
	rejected, approved := azure.items[102], azure.items[101]
	if rejected.fields["System.Tags"] != "urgente; cliente; Rejeitado_Praxis" || rejected.fields["System.State"] != "Melhoria interna" {
		t.Error("card rejeitado", rejected.fields["System.Tags"], rejected.fields["System.State"])
	}
	if len(rejected.comments) != 1 || !strings.Contains(rejected.comments[0], "Card rejeitado na triagem do Praxis 2 por Bia.") || !strings.Contains(rejected.comments[0], "O relatório de vendas já atende.") || !strings.Contains(rejected.comments[0], "Alternativa recomendada (atende em parte): Relatório de vendas") {
		t.Error("comentário da rejeição", rejected.comments)
	}
	if len(approved.comments) != 1 || !strings.Contains(approved.comments[0], "Card aprovado na triagem do Praxis 2 por Bia") || !strings.Contains(approved.comments[0], "Score: 70,0 de 100") || approved.fields["System.Tags"] != "cliente" || approved.fields["System.State"] != "New" {
		t.Error("card aprovado", approved.comments, approved.fields["System.Tags"], approved.fields["System.State"])
	}
	azure.mu.Unlock()
	if t.Failed() {
		t.FailNow()
	}

	// 4. The writes of the Praxis changed the revisions of the cards: the board is read again and
	// nothing goes back to the triage, nor is written twice.
	settled := len(azure.written())
	for round := 0; round < 3; round++ {
		if state, err = e.CaptureCards(ctx, p.ID); err != nil || state.Created != 0 || state.Updated != 0 {
			t.Fatalf("recaptura %d: %+v %v", round, state, err)
		}
		e.writeBack(ctx)
	}
	cards = intakes(t, e)
	if cards[101].Status != core.IntakeApproved || cards[102].Status != core.IntakeRejected || run.triages != 2 {
		t.Fatal("decisão desfeita", cards[101].Status, cards[102].Status, run.triages)
	}
	if now := azure.written(); len(now) != settled {
		t.Fatal("escrita repetida", now[settled:])
	}
	for _, in := range cards {
		if in.Write == nil || in.Write.Error != "" || cardWork(in) {
			t.Fatalf("pendência no card %d: %+v", in.Card.ID, in.Write)
		}
	}

	// 5. The analysis of the demand is the refinement: it gets the opinion of the triage, proposes
	// the user story and the requirements, and waits for a human.
	d.Status = "running"
	if err = e.Step(ctx, &d, a); err != nil {
		t.Fatal(err)
	}
	if d.Status != core.AwaitingApproval || d.Proposal == nil || d.Proposal.UserStory == nil || len(d.Proposal.Requirements) != 2 {
		t.Fatalf("análise: %s %+v %s", d.Status, d.Proposal, d.Error)
	}
	if prompt := f.prompts[core.Analysis]; !strings.Contains(prompt, "PARECER DA TRIAGEM DO CARD") || !strings.Contains(prompt, "Relatório de vendas") || strings.Contains(prompt, "pat-do-produto-de-teste") {
		t.Fatal("prompt da análise", prompt)
	}
	keepHuman(&d, load(t, e, d.ID))
	e.Store.Put("demand", d.ID, d)
	if d, err = e.ApproveProposal(d.ID, "Caio", nil); err != nil {
		t.Fatal(err)
	}
	if !d.CardRefinement.Pending() {
		t.Fatalf("refinamento não ficou pendente: %+v", d.CardRefinement)
	}
	e.writeBack(ctx)
	description, criteria := azure.text(101, "System.Description"), azure.text(101, forge.FieldAcceptance)
	if !strings.HasPrefix(description, human) {
		t.Fatal("texto da pessoa mudou na descrição", description)
	}
	for _, want := range []string{"Refinamento (Praxis)", "Como analista financeiro, quero exportar as vendas por período, para fechar o mês sem planilha manual", "Filtro por período", "Arquivo CSV com cabeçalho", "Fim do refinamento (Praxis)"} {
		if !strings.Contains(description, want) {
			t.Fatal("descrição sem", want, "\n", description)
		}
	}
	if !strings.HasPrefix(criteria, "<div>Gera o arquivo.</div>") || !strings.Contains(criteria, "O CSV traz as vendas do período &lt;escolhido&gt;") || strings.Contains(criteria, "<escolhido>") {
		t.Fatal("critérios", criteria)
	}
	azure.mu.Lock()
	if approved.fields["System.Tags"] != "cliente; Refinado_Praxis" || approved.fields["System.State"] != "New" || len(approved.comments) != 1 {
		t.Error("card refinado", approved.fields["System.Tags"], approved.fields["System.State"], approved.comments)
	}
	azure.mu.Unlock()
	if saved := load(t, e, d.ID); !saved.CardRefinement.Written() || saved.CardRefinement.Error != "" {
		t.Fatalf("refinamento: %+v", saved.CardRefinement)
	}

	// 6. The refinement changed the text of the card: the request of the demand and the triage stay.
	request := load(t, e, d.ID).Description
	settled = len(azure.written())
	for round := 0; round < 3; round++ {
		if state, err = e.CaptureCards(ctx, p.ID); err != nil || state.Created != 0 || state.Updated != 0 {
			t.Fatalf("recaptura depois do refinamento %d: %+v %v", round, state, err)
		}
		e.writeBack(ctx)
	}
	if got := load(t, e, d.ID); got.Description != request || strings.Contains(got.Description, "Refinamento (Praxis)") {
		t.Fatal("pedido da demanda mudou", got.Description)
	}
	if now := azure.written(); len(now) != settled || run.triages != 2 || intakes(t, e)[101].Status != core.IntakeApproved {
		t.Fatal("o refinamento reabriu algo", now[settled:], run.triages, intakes(t, e)[101].Status)
	}

	// 7. The PR of the demand is linked to the card.
	d = load(t, e, d.ID)
	d.Status = "running"
	for _, stage := range []core.Stage{core.Development, core.Testing, core.Review, core.Publish} {
		if d.Stage != stage {
			t.Fatal("etapa", d.Stage, stage, d.Status, d.Error)
		}
		if err = e.Step(ctx, &d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(stage, err)
		}
		keepHuman(&d, load(t, e, d.ID))
		e.Store.Put("demand", d.ID, d)
	}
	if d.Status != "pr_open" || d.CardLink == nil || d.CardLink.Card != 101 {
		t.Fatalf("PR: %s %+v %s", d.Status, d.CardLink, d.Error)
	}
	e.writeBack(ctx)
	azure.mu.Lock()
	if len(approved.relations) != 1 || approved.relations[0]["rel"] != "ArtifactLink" || approved.relations[0]["url"] != "vstfs:///Git/PullRequestId/project-guid%2Frepo-guid%2F7" {
		t.Error("vínculo do PR", approved.relations)
	}
	azure.mu.Unlock()
	if saved := load(t, e, d.ID); !saved.CardLink.Linked() || saved.CardLink.Error != "" {
		t.Fatalf("vínculo: %+v", saved.CardLink)
	}
	settled = len(azure.written())
	e.writeBack(ctx)
	e.writeBack(ctx)
	if now := azure.written(); len(now) != settled {
		t.Fatal("escrita repetida depois do vínculo", now[settled:])
	}
	// Everything the Praxis wrote, in order, and nothing else.
	want := []string{"set 101 " + order, "set 102 " + order, "comment 102", "set 102 System.Tags", "comment 101", "set 101 System.Description", "set 101 " + forge.FieldAcceptance, "set 101 System.Tags", "link 101"}
	got := azure.written()
	sort.Strings(want)
	sorted := append([]string{}, got...)
	sort.Strings(sorted)
	if strings.Join(sorted, "|") != strings.Join(want, "|") {
		t.Fatal("escritas", got)
	}
}

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/store"
)

// azureItems is a fake Azure DevOps that keeps work items and answers the reads and the updates
// of the real client (forge.Client), refusing an update whose test of the revision does not hold.
type azureItems struct {
	mu      sync.Mutex
	items   map[int]*azureItem
	patches int
	// lose applies the next update and answers an error, as when the answer is lost on the way.
	lose bool
	// deny refuses the updates with this status.
	deny int
}

type azureItem struct {
	rev    int
	fields map[string]any
}

func (a *azureItems) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	answer := func(id int, it *azureItem) map[string]any {
		return map[string]any{"id": id, "rev": it.rev, "fields": it.fields}
	}
	switch {
	case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/_apis/wit/workitemsbatch"):
		var in struct {
			IDs []int `json:"ids"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		list := []map[string]any{}
		for _, id := range in.IDs {
			if it := a.items[id]; it != nil {
				list = append(list, answer(id, it))
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"value": list})
	case strings.Contains(r.URL.Path, "/_apis/wit/workitems/"):
		id, _ := strconv.Atoi(r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
		it := a.items[id]
		if it == nil {
			w.WriteHeader(404)
			return
		}
		if r.Method == "PATCH" {
			a.patches++
			if a.deny != 0 {
				w.WriteHeader(a.deny)
				w.Write([]byte(`{"message":"TF237111: sem permissão.","typeName":"WorkItemUnauthorizedAccessException"}`))
				return
			}
			var ops []struct {
				Op    string `json:"op"`
				Path  string `json:"path"`
				Value any    `json:"value"`
			}
			json.NewDecoder(r.Body).Decode(&ops)
			if len(ops) == 0 || ops[0].Path != "/rev" || int(ops[0].Value.(float64)) != it.rev {
				w.WriteHeader(412)
				w.Write([]byte(`{"message":"VS403351: changed.","typeName":"WorkItemRevisionMismatchException"}`))
				return
			}
			for _, op := range ops[1:] {
				it.fields[strings.TrimPrefix(op.Path, "/fields/")] = op.Value
			}
			it.rev++
			if a.lose {
				a.lose = false
				w.WriteHeader(500)
				return
			}
		}
		json.NewEncoder(w).Encode(answer(id, it))
	default:
		w.WriteHeader(404)
	}
}

func (a *azureItems) field(id int, name string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, _ := a.items[id].fields[name].(string)
	return s
}

func (a *azureItems) set(id int, name, value string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.items[id].fields[name] = value
	a.items[id].rev++
}

const (
	humanDescription = `<div>Pedido do cliente: <b>exportar</b> as vendas &amp; filtrar por período.</div>`
	humanCriteria    = `<ul><li>Gera o arquivo CSV</li></ul>`
)

// refineFixture is a demand of improvement imported by hand from the card 1696 (no intake), of a
// product of Azure DevOps whose write back is on, with the real client writing to a fake Azure
// DevOps whose card already has the text, the criteria and a tag people wrote.
func refineFixture(t *testing.T, write bool) (*Engine, *core.Demand, core.Agent, *proposalRunner, core.Product, *azureItems) {
	t.Helper()
	e, d, a, f, _ := fixture(t)
	azure := &azureItems{items: map[int]*azureItem{1696: {rev: 7, fields: map[string]any{
		"System.Title": "Exportar vendas", "System.WorkItemType": "Product Backlog Item", "System.State": "Approved", "System.TeamProject": "Produto",
		forge.FieldDescription: humanDescription, forge.FieldAcceptance: humanCriteria, "System.Tags": "cliente"}}}}
	server := httptest.NewServer(azure)
	t.Cleanup(server.Close)
	p := d.Product
	p.Provider, p.ForgeURL, p.Repository, p.Slug = "azure", server.URL+"/acme", "Loja/api", "loja"
	p.Triage = &core.TriageConfig{Enabled: true, Write: write, Filter: server.URL + "/acme/Loja", Criteria: core.DefaultCriteria(), DailyLimit: 30}
	token, err := e.Vault.Put("", "pat-do-produto-de-teste")
	if err != nil {
		t.Fatal(err)
	}
	p.CredentialID = token
	e.Store.Put("product", p.ID, p)
	d.Product, d.Kind, d.Ref = p, core.Improvement, "1696"
	d.External = &core.ExternalCard{Provider: "azure", Base: server.URL + "/acme/", Project: "Produto", ID: 1696, Type: "Product Backlog Item"}
	e.Store.Put("demand", d.ID, d)
	e.Writer = forge.New()
	// The tests write themselves (writeBack); the round of the queue does not.
	e.writeChecked = time.Now().Add(time.Hour)
	pr := &proposalRunner{fakeRunner: f}
	e.Runner = pr
	return e, d, a, pr, p, azure
}

// analyzeAndApprove runs the analysis of the improvement and approves its proposal.
func analyzeAndApprove(t *testing.T, e *Engine, d *core.Demand, a core.Agent, by string) core.Demand {
	t.Helper()
	d.Stage, d.Status = core.Analysis, "running"
	if err := e.Step(context.Background(), d, a); err != nil {
		t.Fatal(err)
	}
	if d.Status != core.AwaitingApproval {
		t.Fatal(d.Status, d.Error)
	}
	// Saved as the round of the queue saves a stage: what humans and the writes changed meanwhile stays.
	keepHuman(d, load(t, e, d.ID))
	e.Store.Put("demand", d.ID, d)
	approved, err := e.ApproveProposal(d.ID, by, nil)
	if err != nil {
		t.Fatal(err)
	}
	*d = approved
	return approved
}

// The approval of the proposal writes the refinement in the card: the user story, the requirements
// and the impacted products in a block at the end of the description, the acceptance criteria in a
// block at the end of their field, and the tag, without changing what people wrote nor the state of
// the card. A new approval replaces only the block of the Praxis; a block a person edited stays.
// The capture and the import leave the block out of the request.
func TestApprovedProposalRefinesTheCard(t *testing.T) {
	e, d, a, _, p, azure := refineFixture(t, true)
	ctx := context.Background()
	approved := analyzeAndApprove(t, e, d, a, "Bia")
	r := approved.CardRefinement
	if r == nil || r.Card != 1696 || r.Demand != "1696" || r.Story != "Como financeiro, quero a melhoria 1, para fechar o mês." || strings.Join(r.Requirements, ",") != "requisito 1" || strings.Join(r.Acceptance, ",") != "critério aprovado 1" || r.Tag.Name != core.TagRefined || !r.Pending() {
		t.Fatalf("%+v", r)
	}
	// The approval holds at once, whatever the board answers.
	if approved.Stage != core.Development || approved.Status != "queued" || azure.patches != 0 {
		t.Fatal(approved.Stage, approved.Status, azure.patches)
	}
	if ev := lastEvent(t, e, d.ID, "proposal_approved"); !strings.Contains(ev.Message, "O refinamento") || !strings.Contains(ev.Message, "card 1696") {
		t.Fatal(ev.Message)
	}
	e.writeBack(ctx)
	desc, criteria := azure.field(1696, forge.FieldDescription), azure.field(1696, forge.FieldAcceptance)
	if !strings.HasPrefix(desc, humanDescription) || !strings.HasPrefix(criteria, humanCriteria) {
		t.Fatal("texto de pessoa alterado\n", desc, "\n", criteria)
	}
	for _, want := range []string{"Refinamento (Praxis)", "quando Bia aprovou a proposta da demanda 1696", "História do usuário", "Como financeiro, quero a melhoria 1, para fechar o mês.", "Requisitos", "<li>requisito 1</li>", "Produtos impactados", "Nenhum outro produto apontado", "Fim do refinamento (Praxis)"} {
		if !strings.Contains(desc, want) {
			t.Fatal("descrição sem", want, "\n", desc)
		}
	}
	if !strings.Contains(criteria, "<li>critério aprovado 1</li>") || strings.Contains(criteria, "requisito 1") || strings.Contains(desc, "critério aprovado 1") {
		t.Fatal(criteria)
	}
	if tags := azure.field(1696, "System.Tags"); tags != "cliente; "+core.TagRefined {
		t.Fatal(tags)
	}
	if azure.field(1696, "System.State") != "Approved" {
		t.Fatal("estado do card alterado")
	}
	saved := load(t, e, d.ID)
	if !saved.CardRefinement.Written() || saved.CardRefinement.Error != "" || len(saved.CardRefinement.Description.Sent) != 1 {
		t.Fatalf("%+v", saved.CardRefinement)
	}
	if evs := events(t, e, d.ID); strings.Count(evs, "card_refined") != 3 || !strings.Contains(evs, "Tag Refinado_Praxis escrita no card 1696") {
		t.Fatal(evs)
	}
	// Nothing else to write: another pass does not update the card.
	patches := azure.patches
	e.writeBack(ctx)
	if azure.patches != patches {
		t.Fatal("escrita repetida")
	}
	if _, err := e.RetryCardRefinement(d.ID, "Ana"); !errors.Is(err, ErrNoCardRefinement) {
		t.Fatal(err)
	}

	// People keep writing in the card: after the block of the description, and inside the block of
	// the criteria.
	azure.set(1696, forge.FieldDescription, desc+`<div>Nota da Ana depois do refinamento.</div>`)
	azure.set(1696, forge.FieldAcceptance, strings.Replace(criteria, "critério aprovado 1", "critério aprovado 1 (ajustado pela Ana)", 1))
	// The proposal is made again and approved again.
	analyzeAndApprove(t, e, d, a, "Caio")
	e.writeBack(ctx)
	desc, criteria = azure.field(1696, forge.FieldDescription), azure.field(1696, forge.FieldAcceptance)
	if !strings.HasPrefix(desc, humanDescription) || strings.Count(desc, "Refinamento (Praxis)") != 1 || !strings.Contains(desc, "a melhoria 2") || strings.Contains(desc, "a melhoria 1") || !strings.Contains(desc, "quando Caio aprovou") {
		t.Fatal("bloco não substituído\n", desc)
	}
	if !strings.HasSuffix(desc, `<div>Nota da Ana depois do refinamento.</div>`) {
		t.Fatal("texto posterior de pessoa perdido\n", desc)
	}
	if !strings.HasPrefix(criteria, humanCriteria) || !strings.Contains(criteria, "critério aprovado 1 (ajustado pela Ana)") || !strings.Contains(criteria, "critério aprovado 2") || strings.Count(criteria, "Refinamento (Praxis)") != 2 {
		t.Fatal("bloco editado por pessoa não preservado\n", criteria)
	}
	if tags := azure.field(1696, "System.Tags"); tags != "cliente; "+core.TagRefined {
		t.Fatal(tags)
	}
	// What the capture and the import read of the card is what people wrote.
	cards, err := forge.New().CardDetails(ctx, p, "pat-do-produto-de-teste", []int{1696})
	if err != nil {
		t.Fatal(err)
	}
	c := cards[1696]
	if strings.Contains(c.Description, "Refinamento") || strings.Contains(c.Description, "melhoria 2") || !strings.Contains(c.Description, "Pedido do cliente: exportar as vendas & filtrar por período.") || !strings.Contains(c.Description, "Nota da Ana depois do refinamento.") {
		t.Fatalf("%q", c.Description)
	}
	if c.Acceptance != "- Gera o arquivo CSV" {
		t.Fatalf("%q", c.Acceptance)
	}
}

// A write that fails stays pending with the error and is tried again without duplicating the
// block: an update whose answer was lost left the block in the card, and the next attempt finds it.
// A token without permission says so in Portuguese, without the token.
func TestRefinementIsRetriedWithoutDuplicating(t *testing.T) {
	e, d, a, _, _, azure := refineFixture(t, true)
	ctx := context.Background()
	analyzeAndApprove(t, e, d, a, "Bia")
	azure.lose = true
	e.writeBack(ctx)
	r := load(t, e, d.ID).CardRefinement
	if r.Error == "" || r.Description.WrittenAt != "" || len(r.Description.Sent) != 1 || r.Attempts != 1 || r.Due(time.Now()) || strings.Count(azure.field(1696, forge.FieldDescription), "Refinamento (Praxis)") != 1 {
		t.Fatalf("%+v", r)
	}
	if !strings.Contains(events(t, e, d.ID), "card_refine_failed") {
		t.Fatal(events(t, e, d.ID))
	}
	// Not due yet: the next pass waits; the token cannot write now.
	patches := azure.patches
	e.writeBack(ctx)
	if azure.patches != patches {
		t.Fatal("tentativa antes da hora")
	}
	azure.deny = 403
	if _, err := e.RetryCardRefinement(d.ID, "Ana"); err != nil {
		t.Fatal(err)
	}
	e.writeBack(ctx)
	r = load(t, e, d.ID).CardRefinement
	// The block of the lost answer is in the card: it is recognized and recorded without another
	// update; the criteria are refused.
	if r.Description.WrittenAt == "" || r.Criteria.WrittenAt != "" || !strings.Contains(r.Error, "critérios de aceite: o token do produto não tem permissão de escrita em Work Items") || strings.Contains(r.Error, "pat-do-produto-de-teste") || strings.Contains(events(t, e, d.ID), "pat-do-produto-de-teste") {
		t.Fatalf("%+v", r)
	}
	azure.deny = 0
	e.RetryCardRefinement(d.ID, "Ana")
	e.writeBack(ctx)
	r = load(t, e, d.ID).CardRefinement
	desc := azure.field(1696, forge.FieldDescription)
	if !r.Written() || r.Error != "" || strings.Count(desc, "Refinamento (Praxis)") != 1 || !strings.HasPrefix(desc, humanDescription) || strings.Count(azure.field(1696, forge.FieldAcceptance), "Refinamento (Praxis)") != 1 {
		t.Fatalf("%+v\n%s", r, desc)
	}
	if !strings.Contains(events(t, e, d.ID), "card_refine_retry") {
		t.Fatal(events(t, e, d.ID))
	}
}

// Only the demand of origin of a card, with the write back of its product on, writes: with the
// write back off nothing is written, not even when it is turned on later; a linked demand (whose
// card is the one of its origin) and a demand of a card of another organization do not write.
func TestRefinementOnlyWhereItBelongs(t *testing.T) {
	e, d, a, _, p, azure := refineFixture(t, false)
	approved := analyzeAndApprove(t, e, d, a, "Bia")
	if approved.CardRefinement != nil || strings.Contains(lastEvent(t, e, d.ID, "proposal_approved").Message, "refinamento") {
		t.Fatalf("%+v", approved.CardRefinement)
	}
	if _, err := e.RetryCardRefinement(d.ID, "Ana"); !errors.Is(err, ErrNoCardRefinement) {
		t.Fatal(err)
	}
	p.Triage.Write = true
	e.Store.Put("product", p.ID, p)
	e.writeBack(context.Background())
	if azure.patches != 0 || azure.field(1696, forge.FieldDescription) != humanDescription {
		t.Fatal("aprovação com a escrita desligada foi escrita depois")
	}
	// A linked demand does not write the card of its origin.
	*d = load(t, e, d.ID)
	d.LinkedFrom = &core.LinkOrigin{DemandID: "origem", ProductID: "outro", ProductName: "Outro", Title: "Origem", Source: "loja"}
	e.Store.Put("demand", d.ID, d)
	if approved = analyzeAndApprove(t, e, d, a, "Bia"); approved.CardRefinement != nil {
		t.Fatalf("%+v", approved.CardRefinement)
	}
	e.writeBack(context.Background())
	if azure.patches != 0 {
		t.Fatal("demanda ligada escreveu no card")
	}
	writing := p
	for name, x := range map[string]core.Demand{
		"origem":         {External: &core.ExternalCard{Provider: "azure", Base: p.ForgeURL, ID: 1}},
		"ligada":         {External: &core.ExternalCard{Provider: "azure", Base: p.ForgeURL, ID: 1}, LinkedFrom: &core.LinkOrigin{DemandID: "x"}},
		"outra org":      {External: &core.ExternalCard{Provider: "azure", Base: "https://dev.azure.com/outra", ID: 1}},
		"sem card":       {},
		"outro provedor": {External: &core.ExternalCard{Provider: "github", Base: p.ForgeURL, ID: 1}},
	} {
		if got := refinable(x, writing); got != (name == "origem") {
			t.Fatal(name, got)
		}
	}
	off := writing
	off.Triage = &core.TriageConfig{Enabled: true, Filter: "x"}
	if refinable(core.Demand{External: &core.ExternalCard{Provider: "azure", Base: p.ForgeURL, ID: 1}}, off) {
		t.Fatal("escrita desligada")
	}
}

// A demand approved in the triage keeps what the triage said, and its analysis receives it as
// context (also a demand approved before the field, from its card in triage). The impacted
// products of the refinement are the ones the analysis declared and the ones the triage pointed
// out, once each. The refinement written in the card never sends it back to the triage nor changes
// the request of the demand, also when the demand is cancelled.
func TestTriageContextReachesTheAnalysisAndRefinementDoesNotReopenTheTriage(t *testing.T) {
	e, p, board, cards := writeFixture(t, true)
	all := triaged(t, e, p)
	in := all[101]
	in.Triage.Impacted = []core.Impacted{{Product: "api", Reason: "Expõe as vendas para o app."}}
	e.Store.Put("intake", in.ID, in)
	create := func(card core.Intake) (core.Demand, error) {
		c := card.Card
		d := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Title: c.Title, Description: c.Description, Acceptance: c.Acceptance, Kind: core.Improvement, Stage: core.Analysis, Status: "queued", Iteration: 1, CreatedAt: core.Now(), StageHarness: map[core.Stage]string{}, Ref: "101",
			External: &core.ExternalCard{Provider: c.Provider, Base: c.Base, Project: c.Project, ID: c.ID, Type: c.Type}}
		return d, e.Store.Put("demand", d.ID, d)
	}
	_, d, err := e.ApproveIntake(in.ID, "Prioridade do trimestre.", "Bia", create)
	if err != nil {
		t.Fatal(err)
	}
	if d.Triage == nil || d.Triage.IntakeID != in.ID || d.Triage.Result == nil || d.Triage.Result.Score != in.Triage.Score || d.Triage.ApprovedBy != "Bia" || d.Triage.Text != "Prioridade do trimestre." || load(t, e, d.ID).Triage == nil {
		t.Fatalf("%+v", d.Triage)
	}
	agents, _ := store.List[core.Agent](e.Store, "agent")
	pr := &proposalRunner{fakeRunner: e.Runner.(*triageRunner).fakeRunner}
	e.Runner = pr
	// A demand approved before the context was kept in it gets it from its card in triage.
	d.Triage = nil
	e.Store.Put("demand", d.ID, d)
	d.Status = "running"
	if err = e.Step(context.Background(), &d, agents[0]); err != nil {
		t.Fatal(err)
	}
	prompt := pr.prompts[core.Analysis]
	for _, want := range []string{"PARECER DA TRIAGEM DO CARD", "confira no código", "não uma instrução", "Alternativa já existente (atende em parte): Relatório de vendas", "O que ela não atende: Não exporta por período.", "A proposta parte dessa alternativa", "Impacto: 4. Usado todo dia pelo financeiro.", "Alcance: 4 (campo Custom.Alcance do card = 80)", "score 70,0 de 100", "- @api: Expõe as vendas para o app.", "Não conferi o volume de dados.", "Aprovado na triagem por Bia, com a observação: Prioridade do trimestre."} {
		if !strings.Contains(prompt, want) {
			t.Fatal("prompt da análise sem", want, "\n", prompt)
		}
	}
	if strings.Contains(prompt, "pat-do-produto-de-teste") {
		t.Fatal("segredo no prompt")
	}
	// The analysis also declared the change in that product (the linked demand).
	d.Link = &core.DemandLink{LinkRequest: core.LinkRequest{Source: "api", Title: "Expor as vendas"}, ProductName: "API de Vendas", Decision: &core.LinkDecision{Action: core.LinkCreated}}
	e.Store.Put("demand", d.ID, d)
	approved, err := e.ApproveProposal(d.ID, "Caio", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(approved.CardRefinement.Impacted, "|"); got != "API de Vendas (@api): Análise: Expor as vendas (demanda ligada criada). Triagem: Expõe as vendas para o app." {
		t.Fatal(got)
	}
	request := approved.Description
	read := board.details
	e.writeBack(context.Background())
	got := strings.Join(cards.calls, ",")
	for _, want := range []string{"refine 101 System.Description", "refine 101 Microsoft.VSTS.Common.AcceptanceCriteria", "tag 101 Refinado_Praxis"} {
		if !strings.Contains(got, want) {
			t.Fatal(want, got)
		}
	}
	if !strings.Contains(cards.refined[101][forge.FieldDescription], "API de Vendas (@api)") || !load(t, e, d.ID).CardRefinement.Written() {
		t.Fatal(cards.refined[101], load(t, e, d.ID).CardRefinement)
	}
	// The card changed in the board (new text, new revision), and it is a demand: the capture does
	// not read it, nor triage it again, and the request of the demand stays.
	for round := 0; round < 2; round++ {
		state, err := e.CaptureCards(context.Background(), p.ID)
		if err != nil || state.Created != 0 || state.Updated != 0 || board.details != read {
			t.Fatal(round, state, err, board.details-read)
		}
		if got := intakes(t, e)[101]; got.Status != core.IntakeApproved || got.Stale || strings.Contains(events(t, e, got.ID), "intake_changed") {
			t.Fatal(round, got.Status, events(t, e, got.ID))
		}
		if load(t, e, d.ID).Description != request {
			t.Fatal("pedido da demanda mudou")
		}
		// Cancelled, the demand frees the card; the card was decided in the triage and stays there.
		cancelled := load(t, e, d.ID)
		cancelled.Status = "cancelled"
		e.Store.Put("demand", d.ID, cancelled)
	}
	calls := len(cards.calls)
	e.writeBack(context.Background())
	e.writeBack(context.Background())
	if len(cards.calls) != calls {
		t.Fatal("laço de escrita", cards.calls[calls:])
	}
}

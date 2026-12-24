package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

// triageAPI is the API with an engine that reads the boards, as the controller starts it.
func triageAPI(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := security.NewVault(s, dir, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"admin", "requester", "viewer"} {
		if _, err = s.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", role, role, security.Hash(role+"-test-token"), role, core.Now()); err != nil {
			t.Fatal(err)
		}
	}
	e := engine.New(s, v, nil, nil, nil, dir)
	e.Cards = forge.New()
	ts := httptest.NewServer((&Server{Store: s, Vault: v, Engine: e, Web: http.NotFoundHandler()}).Handler())
	t.Cleanup(func() { ts.Close(); s.Close() })
	return ts, s
}

// The triage of a product is registered with the address of its board and criteria whose
// weights add up to 100; a product starts with the default criteria.
func TestTriageRegistration(t *testing.T) {
	ts, _ := triageAPI(t)
	azure := map[string]any{"name": "Loja", "provider": "azure", "forge_url": "https://dev.azure.com/acme", "repository": "Loja/api", "credential": "pat-segredo-do-produto"}
	save := func(triage map[string]any) (int, string) {
		t.Helper()
		azure["triage"] = triage
		return req(t, ts, "POST", "/products", "admin", productWith(t, azure), nil)
	}
	board := "https://dev.azure.com/acme/Loja/_boards/board/t/Produto/Backlog%20items?System.State=New"
	for why, triage := range map[string]map[string]any{
		"endereço do quadro":     {"enabled": true},
		"organização cadastrada": {"enabled": true, "filter": "https://dev.azure.com/outra/Loja"},
		"precisam somar 100":     {"enabled": true, "filter": board, "criteria": []map[string]any{{"key": "impact", "name": "Impacto", "weight": 60, "source": "agent"}}},
		"nome de referência":     {"enabled": true, "filter": board, "criteria": []map[string]any{{"key": "reach", "name": "Alcance", "weight": 100, "source": "field", "field": "Alcance", "scale": "percent"}}},
		"valor padrão":           {"enabled": true, "filter": board, "criteria": []map[string]any{{"key": "cluster", "name": "Cluster", "weight": 100, "source": "field", "field": "Custom.Cluster", "scale": "options", "options": map[string]int{"low": 1}, "default": "alto"}}},
	} {
		if code, out := save(triage); code != 400 || !strings.Contains(out, why) {
			t.Fatal(why, code, out)
		}
	}
	code, out := save(map[string]any{"enabled": true, "filter": board})
	var p core.Product
	json.Unmarshal([]byte(out), &p)
	if code != 200 || p.Triage == nil || len(p.Triage.Criteria) != 4 || p.Triage.DailyLimit != core.DefaultTriageDaily || p.Triage.Criteria[1].Field != "Custom.Alcance" || !p.Triaging() {
		t.Fatal(code, out)
	}
	// Who does not manage products sees only that the triage is on.
	if _, out = req(t, ts, "GET", "/products", "viewer", "", nil); !strings.Contains(out, `"triage":true`) || strings.Contains(out, "Custom.Alcance") {
		t.Fatal(out)
	}
	// Only products of Azure DevOps have a board to triage.
	delete(azure, "triage")
	if code, out = req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"triage": map[string]any{"enabled": true, "filter": board}}), nil); code != 400 || !strings.Contains(out, "Azure DevOps") {
		t.Fatal(code, out)
	}
}

// The board of the product is captured with its token; the cards are listed for whoever decides,
// a human changes a grade, approves (the card becomes a demand of the backlog with its score) or
// rejects with the reason, and a card that is a demand is never one twice.
func TestTriageDecisions(t *testing.T) {
	ts, s := triageAPI(t)
	azure := boardOfCards(t)
	code, out := req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"name": "Loja", "provider": "azure", "forge_url": "https://dev.azure.com/acme", "repository": "Loja/api", "credential": "pat-segredo-do-produto",
		"triage": map[string]any{"enabled": true, "filter": "https://dev.azure.com/acme/Loja"}}), nil)
	var p core.Product
	if json.Unmarshal([]byte(out), &p); code != 200 {
		t.Fatal(code, out)
	}
	// The registration only accepts HTTPS; the test board is put directly in the store.
	p.ForgeURL, p.Triage.Filter = azure.URL+"/acme", azure.URL+"/acme/Loja"
	if err := s.Put("product", p.ID, p); err != nil {
		t.Fatal(err)
	}
	if code, out = req(t, ts, "POST", "/products/"+p.ID+"/triage/capture", "viewer", "", nil); code != 403 {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "POST", "/products/"+p.ID+"/triage/capture", "admin", "", nil); code != 200 || !strings.Contains(out, `"created":3`) || strings.Contains(out, "pat-segredo") {
		t.Fatal(code, out)
	}
	list := func() (map[int]core.Intake, string) {
		t.Helper()
		code, out := req(t, ts, "GET", "/intakes?product="+p.ID, "viewer", "", nil)
		var got struct {
			Intakes []core.Intake `json:"intakes"`
		}
		if json.Unmarshal([]byte(out), &got); code != 200 {
			t.Fatal(code, out)
		}
		byCard := map[int]core.Intake{}
		for _, in := range got.Intakes {
			byCard[in.Card.ID] = in
		}
		return byCard, out
	}
	cards, out := list()
	if len(cards) != 3 || cards[1695].Status != core.IntakeNew || strings.Contains(out, "ignora o desconto") || !strings.Contains(out, `"listed":3`) {
		t.Fatal(out)
	}
	// The whole card, with its history, is in the detail.
	if code, out = req(t, ts, "GET", "/intakes/"+cards[1695].ID, "viewer", "", nil); code != 200 || !strings.Contains(out, "O total ignora o desconto.") || !strings.Contains(out, "intake_captured") {
		t.Fatal(code, out)
	}
	// What an agent would have answered for the card 1696.
	in := cards[1696]
	var full core.Intake
	s.Get("intake", in.ID, &full)
	grades, score, err := core.ScoreTriage(p.Triage.Criteria, &core.TriageReport{Grades: []core.AgentGrade{{Criterion: "impact", Grade: 3, Reason: "r"}, {Criterion: "effort", Grade: 3, Reason: "r"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	full.Status, full.Triage = core.IntakeTriaged, &core.TriageResult{Summary: "Exporta vendas.", Alternative: core.Alternative{Exists: core.AlternativeNo}, Grades: grades, Score: score, At: core.Now()}
	s.Put("intake", full.ID, full)
	post := func(role, id, action, body string) (int, string) {
		t.Helper()
		return req(t, ts, "POST", "/intakes/"+id+"/"+action, role, body, nil)
	}
	if code, out = post("viewer", in.ID, "approve", `{"kind":"improvement"}`); code != 403 {
		t.Fatal(code, out)
	}
	if code, out = post("admin", in.ID, "grades", `{"grades":{"impact":5}}`); code != 400 || !strings.Contains(out, "justificativa") {
		t.Fatal(code, out)
	}
	if code, out = post("admin", in.ID, "grades", `{"grades":{"impact":5},"text":"Obrigação legal."}`); code != 200 || !strings.Contains(out, `"score":80`) || !strings.Contains(out, `"changed_by":"admin"`) {
		// impact 5 (40) + reach default 50 (15) + cluster default high (20) + effort 3, inverse (5).
		t.Fatal(code, out)
	}
	if code, out = post("admin", in.ID, "approve", `{}`); code != 400 || !strings.Contains(out, "tipo") {
		t.Fatal(code, out)
	}
	code, out = post("admin", in.ID, "approve", `{"kind":"improvement","text":"Prioridade do trimestre."}`)
	var approved struct {
		DemandID string `json:"demand_id"`
	}
	if json.Unmarshal([]byte(out), &approved); code != 200 || approved.DemandID == "" {
		t.Fatal(code, out)
	}
	var d core.Demand
	if err := s.Get("demand", approved.DemandID, &d); err != nil || d.Ref != "1696" || d.Branch != "T_1696" || d.Score != 80 || d.External == nil || d.External.ID != 1696 || d.Status != "queued" || d.Kind != core.Improvement || !strings.Contains(d.Description, "Título completo") {
		t.Fatal(d, err)
	}
	if code, out = post("admin", in.ID, "approve", `{"kind":"improvement"}`); code != 409 {
		t.Fatal(code, out)
	}
	// A card may be rejected without waiting for its triage, never without the reason.
	other := cards[1697]
	if code, out = post("admin", other.ID, "reject", `{"text":" "}`); code != 400 {
		t.Fatal(code, out)
	}
	if code, out = post("admin", other.ID, "reject", `{"text":"Use a consulta de estoque que já existe."}`); code != 200 || !strings.Contains(out, `"status":"rejected"`) {
		t.Fatal(code, out)
	}
	if code, out = post("admin", other.ID, "retriage", ``); code != 200 || !strings.Contains(out, `"status":"new"`) {
		t.Fatal(code, out)
	}
	// A card imported by hand is a demand already: the triage cannot make another.
	if code, out = req(t, ts, "POST", "/products/"+p.ID+"/cards/import", "admin", `{"cards":[{"id":1695,"kind":"bug"}]}`, nil); code != 200 || !strings.Contains(out, `"created"`) {
		t.Fatal(code, out)
	}
	if code, out = post("admin", cards[1695].ID, "approve", `{"kind":"bug"}`); code != 409 || !strings.Contains(out, "já é uma demanda") {
		t.Fatal(code, out)
	}
	if code, out = post("admin", "nao-existe", "reject", `{"text":"x"}`); code != 404 {
		t.Fatal(code, out)
	}
	// The cards decided come last, and the one in the queue before them.
	if cards, _ = list(); cards[1696].Status != core.IntakeApproved || cards[1696].DemandID != d.ID || cards[1697].Status != core.IntakeNew {
		t.Fatal(cards)
	}
}

// The write back is an option of the triage in the registration of the product; whoever operates
// demands asks a pending write in a card, or the link of a PR to its card, to be tried now. The
// detail of a card says whether its product writes to the board.
func TestTriageWriteBackRoutes(t *testing.T) {
	ts, s := triageAPI(t)
	code, out := req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"name": "Loja", "provider": "azure", "forge_url": "https://dev.azure.com/acme", "repository": "Loja/api", "credential": "pat-segredo-do-produto",
		"triage": map[string]any{"enabled": true, "filter": "https://dev.azure.com/acme/Loja", "write": true, "order_field": "Ordem"}}), nil)
	if code != 400 || !strings.Contains(out, "campo de ordem") {
		t.Fatal(code, out)
	}
	code, out = req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"name": "Loja", "provider": "azure", "forge_url": "https://dev.azure.com/acme", "repository": "Loja/api", "credential": "pat-segredo-do-produto",
		"triage": map[string]any{"enabled": true, "filter": "https://dev.azure.com/acme/Loja", "write": true, "order_field": "Microsoft.VSTS.Common.StackRank"}}), nil)
	var p core.Product
	if json.Unmarshal([]byte(out), &p); code != 200 || !p.Writing() || p.Triage.OrderField != "Microsoft.VSTS.Common.StackRank" {
		t.Fatal(code, out)
	}
	in := core.Intake{ID: "i1", ProductID: p.ID, ProductName: p.Name, Status: core.IntakeRejected, Card: core.IntakeCard{Provider: "azure", Base: p.ForgeURL, ID: 1695, Title: "Card"},
		Write: &core.CardWrite{Comment: &core.CardComment{Text: "Rejeitado.", Mark: "m"}, Tags: []core.CardTag{{Name: core.TagRejected}}, Retry: core.Retry{Attempts: 2, NextAt: "2999-01-01T00:00:00Z", Error: "o token do produto não tem permissão de escrita em Work Items"}}}
	s.Put("intake", in.ID, in)
	if code, out = req(t, ts, "GET", "/intakes/i1", "viewer", "", nil); code != 200 || !strings.Contains(out, `"writing":true`) || !strings.Contains(out, "não tem permissão de escrita") {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "GET", "/intakes", "viewer", "", nil); !strings.Contains(out, `"write":true`) {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "POST", "/intakes/i1/write", "viewer", "", nil); code != 403 {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "POST", "/intakes/i1/write", "admin", "", nil); code != 200 || strings.Contains(out, "2999") {
		t.Fatal(code, out)
	}
	p.Triage.Write = false
	s.Put("product", p.ID, p)
	if code, out = req(t, ts, "POST", "/intakes/i1/write", "admin", "", nil); code != 409 || !strings.Contains(out, "desligada") {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "POST", "/intakes/nao-existe/write", "admin", "", nil); code != 404 {
		t.Fatal(code, out)
	}
	d := core.Demand{ID: "d1", ProductID: p.ID, Product: p, Status: "pr_open", PRURL: "https://dev.azure.com/acme/Loja/_git/api/pullrequest/7", External: &core.ExternalCard{Provider: "azure", Base: p.ForgeURL, ID: 1695},
		CardLink: &core.CardLink{Card: 1695, PRURL: "https://dev.azure.com/acme/Loja/_git/api/pullrequest/7", Retry: core.Retry{Attempts: 1, NextAt: "2999-01-01T00:00:00Z", Error: "recusado"}}}
	s.Put("demand", d.ID, d)
	if code, out = req(t, ts, "GET", "/demands/d1", "viewer", "", nil); code != 200 || !strings.Contains(out, `"card_link"`) || strings.Contains(out, "pat-segredo") {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "POST", "/demands/d1/card-link", "admin", "", nil); code != 200 || strings.Contains(out, "2999") {
		t.Fatal(code, out)
	}
	d.CardLink.LinkedAt = core.Now()
	s.Put("demand", d.ID, d)
	if code, out = req(t, ts, "POST", "/demands/d1/card-link", "admin", "", nil); code != 409 {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "POST", "/demands/nao-existe/card-link", "admin", "", nil); code != 404 {
		t.Fatal(code, out)
	}
	// The refinement of the card: shown in the demand, retried by whoever operates demands while
	// the write back of the product is on.
	d.CardRefinement = &core.CardRefinement{Card: 1695, Demand: "1695", Story: "Como financeiro, quero exportar, para conferir.", Tag: core.CardTag{Name: core.TagRefined}, Retry: core.Retry{Attempts: 1, NextAt: "2999-01-01T00:00:00Z", Error: "recusado"}}
	s.Put("demand", d.ID, d)
	if code, out = req(t, ts, "GET", "/demands/d1", "viewer", "", nil); code != 200 || !strings.Contains(out, `"card_refinement"`) || !strings.Contains(out, core.TagRefined) || strings.Contains(out, "pat-segredo") {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "POST", "/demands/d1/card-refinement", "viewer", "", nil); code != 403 {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "POST", "/demands/d1/card-refinement", "admin", "", nil); code != 409 {
		t.Fatal("escrita desligada:", code, out)
	}
	p.Triage.Write = true
	s.Put("product", p.ID, p)
	if code, out = req(t, ts, "POST", "/demands/d1/card-refinement", "admin", "", nil); code != 200 || strings.Contains(out, "2999") || !strings.Contains(out, `"card_refinement"`) {
		t.Fatal(code, out)
	}
	d.CardRefinement.Description.WrittenAt, d.CardRefinement.Criteria.WrittenAt, d.CardRefinement.Tag.WrittenAt = core.Now(), core.Now(), core.Now()
	s.Put("demand", d.ID, d)
	if code, out = req(t, ts, "POST", "/demands/d1/card-refinement", "admin", "", nil); code != 409 {
		t.Fatal("nada pendente:", code, out)
	}
	if code, out = req(t, ts, "POST", "/demands/nao-existe/card-refinement", "admin", "", nil); code != 404 {
		t.Fatal(code, out)
	}
}

// Saving new weights in the registration gives the cards waiting for a decision the new score at
// once, without another triage; a decided card and its demand keep theirs; a new criterion of the
// agent sends the waiting card back to the queue, with the opinion it had.
func TestSavingCriteriaRescoresWaitingCards(t *testing.T) {
	ts, s := triageAPI(t)
	fields := map[string]any{"name": "Loja", "provider": "azure", "forge_url": "https://dev.azure.com/acme", "repository": "Loja/api", "credential": "pat-segredo-do-produto",
		"triage": map[string]any{"enabled": true, "filter": "https://dev.azure.com/acme/Loja"}}
	code, out := req(t, ts, "POST", "/products", "admin", productWith(t, fields), nil)
	var p core.Product
	if json.Unmarshal([]byte(out), &p); code != 200 {
		t.Fatal(code, out)
	}
	card := map[string]string{"Custom.Alcance": "80", "Custom.Cluster_de_cliente": "medium"}
	put := func(id string, number int, status, demand string) {
		t.Helper()
		grades, score, err := core.ScoreTriage(p.Triage.Criteria, &core.TriageReport{Grades: []core.AgentGrade{{Criterion: "impact", Grade: 4, Reason: "r"}, {Criterion: "effort", Grade: 2, Reason: "r"}}}, card)
		if err != nil || score != 70 {
			t.Fatal(score, err)
		}
		s.Put("intake", id, core.Intake{ID: id, ProductID: p.ID, ProductName: p.Name, Status: status, DemandID: demand, Card: core.IntakeCard{Provider: "azure", Base: p.ForgeURL, ID: number, Rev: 3, Title: "Card", Fields: card},
			Triage: &core.TriageResult{Summary: "s", Alternative: core.Alternative{Exists: core.AlternativeNo}, Grades: grades, Score: score, At: core.Now()}})
	}
	put("espera", 1, core.IntakeTriaged, "")
	put("decidido", 2, core.IntakeApproved, "dem")
	s.Put("demand", "dem", core.Demand{ID: "dem", ProductID: p.ID, Status: "queued", Score: 70})
	criteria := core.DefaultCriteria()
	criteria[0].Weight, criteria[2].Weight = 30, 30
	fields["triage"] = map[string]any{"enabled": true, "filter": "https://dev.azure.com/acme/Loja", "criteria": criteria}
	if code, out = req(t, ts, "PUT", "/products/"+p.ID, "admin", productWith(t, fields), nil); code != 200 {
		t.Fatal(code, out)
	}
	intake := func(id string) core.Intake {
		t.Helper()
		var in core.Intake
		if err := s.Get("intake", id, &in); err != nil {
			t.Fatal(err)
		}
		return in
	}
	if in := intake("espera"); in.Status != core.IntakeTriaged || in.Triage.Score != 67.5 {
		t.Fatal(in.Status, in.Triage.Score)
	}
	if code, out = req(t, ts, "GET", "/intakes/espera", "viewer", "", nil); !strings.Contains(out, "score de 70,0 para 67,5") || !strings.Contains(out, "alterados por admin") {
		t.Fatal(code, out)
	}
	var d core.Demand
	if s.Get("demand", "dem", &d); intake("decidido").Triage.Score != 70 || d.Score != 70 {
		t.Fatal(intake("decidido").Triage.Score, d.Score)
	}
	// A criterion of the agent the opinion has no grade for: back to the queue, nothing invented.
	criteria[0].Weight = 20
	criteria = append(criteria, core.Criterion{Key: "risk", Name: "Risco", Weight: 10, Source: core.CriterionAgent})
	fields["triage"] = map[string]any{"enabled": true, "filter": "https://dev.azure.com/acme/Loja", "criteria": criteria}
	if code, out = req(t, ts, "PUT", "/products/"+p.ID, "admin", productWith(t, fields), nil); code != 200 {
		t.Fatal(code, out)
	}
	if in := intake("espera"); in.Status != core.IntakeNew || !in.Stale || strings.Join(in.Ungraded, ",") != "Risco" || in.Triage.Score != 67.5 {
		t.Fatal(in.Status, in.Stale, in.Ungraded, in.Triage.Score)
	}
	if in := intake("decidido"); in.Status != core.IntakeApproved || in.Triage.Score != 70 {
		t.Fatal(in.Status, in.Triage.Score)
	}
}

// Cancelling the demand of a card approved in the triage sends the card back to the decision of a
// human, with the opinion it had; approved again, it becomes another demand with the same ID.
func TestCancelledDemandReturnsTheCardToTheTriage(t *testing.T) {
	ts, s := triageAPI(t)
	code, out := req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"name": "Loja", "provider": "azure", "forge_url": "https://dev.azure.com/acme", "repository": "Loja/api", "credential": "pat-segredo-do-produto",
		"triage": map[string]any{"enabled": true, "filter": "https://dev.azure.com/acme/Loja"}}), nil)
	var p core.Product
	if json.Unmarshal([]byte(out), &p); code != 200 {
		t.Fatal(code, out)
	}
	grades, score, _ := core.ScoreTriage(p.Triage.Criteria, &core.TriageReport{Grades: []core.AgentGrade{{Criterion: "impact", Grade: 3, Reason: "r"}, {Criterion: "effort", Grade: 3, Reason: "r"}}}, nil)
	s.Put("intake", "i1", core.Intake{ID: "i1", ProductID: p.ID, ProductName: p.Name, Status: core.IntakeTriaged, Card: core.IntakeCard{Provider: "azure", Base: p.ForgeURL, ID: 1696, Title: "Exportar vendas", Description: "Exportar em CSV."},
		Triage: &core.TriageResult{Summary: "s", Alternative: core.Alternative{Exists: core.AlternativeNo}, Grades: grades, Score: score, At: core.Now()}})
	approve := func() string {
		t.Helper()
		code, out := req(t, ts, "POST", "/intakes/i1/approve", "admin", `{"kind":"improvement"}`, nil)
		var got struct {
			DemandID string `json:"demand_id"`
		}
		if json.Unmarshal([]byte(out), &got); code != 200 || got.DemandID == "" {
			t.Fatal(code, out)
		}
		return got.DemandID
	}
	first := approve()
	if code, out = req(t, ts, "POST", "/demands/"+first+"/cancel", "admin", "", nil); code != 200 {
		t.Fatal(code, out)
	}
	code, out = req(t, ts, "GET", "/intakes/i1", "viewer", "", nil)
	if code != 200 || !strings.Contains(out, `"status":"triaged"`) || !strings.Contains(out, `"returned":{"demand_id":"`+first+`"`) || !strings.Contains(out, "intake_returned") {
		t.Fatal(code, out)
	}
	second := approve()
	var d core.Demand
	if s.Get("demand", second, &d); second == first || d.Ref != "1696" || d.Status != "queued" || d.Score != score || d.Triage == nil {
		t.Fatal(second, d)
	}
}

// The routes of the deep triage (decision 114): the page brings the dossier, the estimated cost and the
// comment a conclusion would write; who only reads the panel decides nothing; and a registration
// saved without the section keeps it.
func TestDeepTriageRoutes(t *testing.T) {
	ts, s := triageAPI(t)
	code, out := req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"name": "Loja", "provider": "azure", "forge_url": "https://dev.azure.com/acme", "repository": "Loja/api", "credential": "pat-segredo-do-produto",
		"triage": map[string]any{"enabled": true, "filter": "https://dev.azure.com/acme/Loja", "deep": map[string]any{"enabled": true}}}), nil)
	var p core.Product
	if json.Unmarshal([]byte(out), &p); code != 200 || !p.DeepTriaging() || !p.Triage.Deep.Web() || p.Triage.Deep.TimeoutMinutes != core.DefaultDeepMinutes {
		t.Fatal(code, out)
	}
	put := func(deep any) (int, string) {
		triage := map[string]any{"enabled": true, "filter": "https://dev.azure.com/acme/Loja"}
		if deep != nil {
			triage["deep"] = deep
		}
		return req(t, ts, "PUT", "/products/"+p.ID, "admin", productWith(t, map[string]any{"name": "Loja", "provider": "azure", "forge_url": "https://dev.azure.com/acme", "repository": "Loja/api", "triage": triage}), nil)
	}
	if code, out = put(nil); code != 200 || !strings.Contains(out, `"deep":{"enabled":true`) {
		t.Fatal("a save without the section lost it:", code, out)
	}
	if code, out = put(map[string]any{"enabled": true, "timeout_minutes": 900}); code != 400 || !strings.Contains(out, "teto de tempo") {
		t.Fatal(code, out)
	}

	// The correction reopened the conversation: its cost is the one of the conversation so far.
	first, cost := 1.25, 1.5
	run := core.Run{ID: "run1", DemandID: "card1", Stage: core.Triage, TriageMode: core.TriageDeep, Status: "passed", Usage: []core.RunUsage{{Phase: "execution", Turns: 40, CostUSD: &first}, {Phase: "repair", Turns: 2, CostUSD: &cost}},
		Report: &core.Report{Verdict: "passed", Triage: &core.TriageReport{Dossier: &core.Dossier{Answers: []core.DossierAnswer{{Topic: "request", Text: "Pede um filtro."}}}}}}
	s.Put("run", run.ID, run)
	in := core.Intake{ID: "card1", ProductID: p.ID, ProductName: p.Name, Status: core.IntakeTriaged, Card: core.IntakeCard{Provider: "azure", ID: 7, Title: "Filtro"},
		Triage: &core.TriageResult{RunID: run.ID, Deep: true, Summary: "Pede um filtro.", Classification: core.ClassQuote, Nature: core.NatureLegal, Gaps: 2, Score: 60}}
	s.Put("intake", in.ID, in)
	code, out = req(t, ts, "GET", "/intakes/card1", "viewer", "", nil)
	var got struct {
		Dossier    *core.Dossier `json:"dossier"`
		Conclusion string        `json:"conclusion"`
		Deep       bool          `json:"deep"`
		Runs       []intakeRun   `json:"runs"`
	}
	json.Unmarshal([]byte(out), &got)
	if code != 200 || !got.Deep || got.Dossier == nil || got.Dossier.Answers[0].Text != "Pede um filtro." || !strings.Contains(got.Conclusion, "orçar para o cliente (atendimento legal)") || got.Runs[0].Turns != 42 || *got.Runs[0].CostUSD != cost {
		t.Fatal(code, out)
	}
	if _, out = req(t, ts, "GET", "/intakes", "viewer", "", nil); strings.Contains(out, "answers") || !strings.Contains(out, `"gaps":2`) || !strings.Contains(out, `"deep":true`) {
		t.Fatal(out)
	}
	for _, action := range []string{"deepen", "conclude", "stop"} {
		if code, out = req(t, ts, "POST", "/intakes/card1/"+action, "viewer", `{"text":"x"}`, nil); code != 403 {
			t.Fatal(action, code, out)
		}
	}
	if code, out = req(t, ts, "POST", "/intakes/card1/stop", "admin", "", nil); code != 409 {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "POST", "/intakes/card1/deepen", "admin", `{"text":""}`, nil); code != 400 {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "POST", "/intakes/card1/deepen", "admin", `{"text":"Falta a filial."}`, nil); code != 200 || !strings.Contains(out, `"deepen":{"run_id":"run1"`) {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "POST", "/intakes/card1/conclude", "admin", `{"text":""}`, nil); code != 409 {
		t.Fatal("concluded a card in the queue:", code, out)
	}
	s.Put("intake", in.ID, in)
	if code, out = req(t, ts, "POST", "/intakes/card1/conclude", "admin", `{"text":""}`, nil); code != 200 || !strings.Contains(out, `"status":"concluded"`) || !strings.Contains(out, core.TagTriaged) {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "GET", "/intakes/missing", "viewer", "", nil); code != 404 {
		t.Fatal(code, out)
	}
}

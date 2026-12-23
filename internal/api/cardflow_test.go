package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/forge"
)

const apiBoard = "https://dev.azure.com/acme/Loja/_boards/board/t/Fabrica/Backlog%20items"

func azureProduct(t *testing.T, ts *httptest.Server, fields map[string]any) (int, string, core.Product) {
	t.Helper()
	all := map[string]any{"name": "Loja", "provider": "azure", "forge_url": "https://dev.azure.com/acme", "repository": "Loja/api", "credential": "pat-segredo-do-produto"}
	for k, v := range fields {
		all[k] = v
	}
	code, out := req(t, ts, "POST", "/products", "admin", productWith(t, all), nil)
	var p core.Product
	json.Unmarshal([]byte(out), &p)
	return code, out, p
}

// The section of the product with the place of the card at each moment (decision 112): saved
// normalized, kept by a client that does not send it, cleared by a section without places, and
// refused when a moment has only the board or the column, a board outside the organization of the
// product, or a product of another provider. The save records what changed.
func TestProductCardFlowSection(t *testing.T) {
	ts, s := apiFixture(t)
	flow := map[string]any{"steps": map[string]any{
		"analysis":    map[string]string{"board": " " + apiBoard + " ", "column": " Em análise "},
		"development": map[string]string{"board": "", "column": ""},
		"merged":      map[string]string{"board": apiBoard, "column": "Concluído"},
	}}
	code, out, p := azureProduct(t, ts, map[string]any{"card_flow": flow})
	if code != 200 || p.CardFlow == nil || len(p.CardFlow.Steps) != 2 || p.CardFlow.Steps["analysis"] != (core.CardPlace{Board: apiBoard, Column: "Em análise"}) {
		t.Fatal(code, out)
	}
	events, _ := s.Events("", 0)
	if last := events[len(events)-1]; last.Kind != "product_saved" || !strings.Contains(last.Message, "movimentação do card: Análise → Em análise, PR concluído → Concluído") {
		t.Fatal(last)
	}
	put := func(fields map[string]any) (int, string, core.Product) {
		t.Helper()
		all := map[string]any{"name": "Loja", "provider": "azure", "forge_url": "https://dev.azure.com/acme", "repository": "Loja/api"}
		for k, v := range fields {
			all[k] = v
		}
		code, out := req(t, ts, "PUT", "/products/"+p.ID, "admin", productWith(t, all), nil)
		var got core.Product
		json.Unmarshal([]byte(out), &got)
		return code, out, got
	}
	// A client that does not know the section keeps it.
	if code, out, got := put(nil); code != 200 || got.CardFlow == nil || len(got.CardFlow.Steps) != 2 {
		t.Fatal(code, out)
	}
	for want, steps := range map[string]map[string]any{
		"informe o quadro e a coluna":                    {"testing": map[string]string{"board": apiBoard, "column": ""}},
		"organização cadastrada":                         {"review": map[string]string{"board": "https://dev.azure.com/outra/Loja/_boards/board/t/Fabrica/Backlog%20items", "column": "X"}},
		"movimentação do card em PR aberto":              {"pr_open": map[string]string{"board": "https://dev.azure.com/acme/Loja", "column": "X"}},
		"momento desconhecido":                           {"publish": map[string]string{"board": apiBoard, "column": "X"}},
		"movimentação do card em Testes: o endereço não": {"testing": map[string]string{"board": apiBoard + "?System.State=New", "column": "X"}},
	} {
		if code, out, _ := put(map[string]any{"card_flow": map[string]any{"steps": steps}}); code != 400 || !strings.Contains(out, want) {
			t.Fatal(want, code, out)
		}
	}
	var saved core.Product
	if err := s.Get("product", p.ID, &saved); err != nil || len(saved.CardFlow.Steps) != 2 {
		t.Fatal("a refused save changed the registration", err, saved.CardFlow)
	}
	// One moment changed, one taken away.
	if code, out, got := put(map[string]any{"card_flow": map[string]any{"steps": map[string]any{"analysis": map[string]string{"board": apiBoard, "column": "Analisando"}}}}); code != 200 || len(got.CardFlow.Steps) != 1 {
		t.Fatal(code, out)
	}
	events, _ = s.Events("", 0)
	if last := events[len(events)-1]; !strings.Contains(last.Message, "movimentação do card: Análise → Analisando, PR concluído sem movimentação") {
		t.Fatal(last)
	}
	// A section without places is no section.
	if code, out, got := put(map[string]any{"card_flow": map[string]any{"steps": map[string]any{}}}); code != 200 || got.CardFlow != nil || strings.Contains(out, "card_flow") {
		t.Fatal(code, out)
	}
	// The cards of some types with a flow of their own (decision 113): saved normalized, each board
	// checked against the organization, each type in one flow only.
	bugBoard := "https://dev.azure.com/acme/Loja/_boards/board/t/Suporte/Backlog%20items"
	general := map[string]any{"analysis": map[string]string{"board": apiBoard, "column": "Desenv"}}
	byType := func(types []string, steps map[string]any) map[string]any {
		return map[string]any{"card_flow": map[string]any{"steps": general, "types": []any{map[string]any{"types": types, "steps": steps}}}}
	}
	code, out, got := put(byType([]string{" Bug ", "bug"}, map[string]any{"analysis": map[string]string{"board": bugBoard, "column": " Desenvolvimento "}, "pr_open": map[string]string{"board": bugBoard, "column": "Ag. QA"}}))
	if code != 200 || got.CardFlow == nil || len(got.CardFlow.Types) != 1 || strings.Join(got.CardFlow.Types[0].Types, "|") != "Bug" || got.CardFlow.Types[0].Steps["analysis"] != (core.CardPlace{Board: bugBoard, Column: "Desenvolvimento"}) {
		t.Fatal(code, out)
	}
	if place, ok := got.CardPlaceAt("pr_open", "Bug"); !ok || place.Column != "Ag. QA" {
		t.Fatal(place, ok)
	}
	if _, ok := got.CardPlaceAt("pr_open", "Product Backlog Item"); ok {
		t.Fatal("the general flow has no place at the open PR")
	}
	events, _ = s.Events("", 0)
	if last := events[len(events)-1]; !strings.Contains(last.Message, "movimentação do card: Análise → Desenv, Bug: Análise → Desenvolvimento, Bug: PR aberto → Ag. QA") {
		t.Fatal(last)
	}
	// A client from before the flows by type sends only the general flow: the ones by type are kept.
	if code, out, got := put(map[string]any{"card_flow": map[string]any{"steps": general}}); code != 200 || len(got.CardFlow.Types) != 1 || got.CardFlow.Types[0].Steps["pr_open"].Column != "Ag. QA" {
		t.Fatal(code, out)
	}
	for want, body := range map[string]map[string]any{
		"movimentação do card (Bug) em Análise: ": byType([]string{"Bug"}, map[string]any{"analysis": map[string]string{"board": "https://dev.azure.com/outra/Loja/_boards/board/t/Suporte/Backlog%20items", "column": "X"}}),
		"informe o tipo de card":                  byType(nil, map[string]any{"analysis": map[string]string{"board": bugBoard, "column": "X"}}),
		"(Bug) em Testes: informe o quadro":       byType([]string{"Bug"}, map[string]any{"testing": map[string]string{"board": bugBoard, "column": ""}}),
		"o tipo Bug está em mais de uma":          {"card_flow": map[string]any{"types": []any{map[string]any{"types": []string{"Task"}, "steps": general}, map[string]any{"types": []string{"Bug"}, "steps": general}, map[string]any{"types": []string{"Bug"}, "steps": general}}}},
	} {
		if code, out, _ := put(body); code != 400 || !strings.Contains(out, want) {
			t.Fatal(want, code, out)
		}
	}
	if err := s.Get("product", p.ID, &saved); err != nil || len(saved.CardFlow.Types) != 1 {
		t.Fatal("a refused save changed the registration", err, saved.CardFlow)
	}
	// A flow by type without a place goes away, and its cards follow the general flow again.
	if code, out, got := put(byType([]string{"Bug"}, map[string]any{})); code != 200 || got.CardFlow == nil || len(got.CardFlow.Types) != 0 || len(got.CardFlow.Steps) != 1 {
		t.Fatal(code, out)
	}
	events, _ = s.Events("", 0)
	if last := events[len(events)-1]; !strings.Contains(last.Message, "movimentação do card: Bug: Análise → Desenv, Bug: PR aberto sem movimentação") {
		t.Fatal(last)
	}
	// An empty list takes the flows by type away; with no general flow either, the section goes.
	if code, out, got := put(byType([]string{"Bug"}, map[string]any{"review": map[string]string{"board": bugBoard, "column": "QA"}})); code != 200 || len(got.CardFlow.Types) != 1 {
		t.Fatal(code, out)
	}
	if code, out, got := put(map[string]any{"card_flow": map[string]any{"steps": map[string]any{}}}); code != 200 || got.CardFlow == nil || got.CardFlow.Steps != nil || len(got.CardFlow.Types) != 1 {
		t.Fatal(code, out)
	}
	if code, out, got := put(map[string]any{"card_flow": map[string]any{"types": []any{}}}); code != 200 || got.CardFlow != nil {
		t.Fatal(code, out)
	}
	// A product that leaves Azure DevOps without sending the section loses it, instead of being refused.
	if code, out, got := put(map[string]any{"card_flow": flow}); code != 200 || got.CardFlow == nil {
		t.Fatal(code, out)
	}
	code, out = req(t, ts, "PUT", "/products/"+p.ID, "admin", productWith(t, map[string]any{"name": "Loja"}), nil)
	var left core.Product
	if json.Unmarshal([]byte(out), &left); code != 200 || left.Provider != "github" || left.CardFlow != nil {
		t.Fatal(code, out)
	}
	events, _ = s.Events("", 0)
	if last := events[len(events)-1]; !strings.Contains(last.Message, "movimentação do card: Análise sem movimentação") {
		t.Fatal(last)
	}
	// Another provider has no boards to move a card in.
	if code, out := req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"name": "Outro", "repo_url": "https://example.com/org/outro.git", "card_flow": flow}), nil); code != 400 || !strings.Contains(out, "só existe para produtos do Azure DevOps") {
		t.Fatal(code, out)
	}
}

// azureBoards is an Azure DevOps with one board and its team, and the pull requests of a
// repository; it refuses any token but the product's.
func azureBoards(t *testing.T, prs map[string]string) *httptest.Server {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Basic OnBhdC1zZWdyZWRvLWRvLXByb2R1dG8=" { // ":pat-segredo-do-produto"
			w.WriteHeader(401)
			return
		}
		if r.Method != "GET" {
			t.Error("only reads are expected:", r.Method, r.URL.String())
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/acme/Loja/Fabrica/_apis/work/boards/Backlog items":
			w.Write([]byte(`{"columns":[{"name":"Novo","columnType":"incoming","stateMappings":{"Bug":"New"}},{"name":"Fazendo","columnType":"inProgress","isSplit":true,"stateMappings":{"Bug":"Committed"}},{"name":"Concluído","columnType":"outgoing","stateMappings":{"Bug":"Done"}}],"fields":{"columnField":{"referenceName":"WEF_AB12_Kanban.Column"},"doneField":{"referenceName":"WEF_AB12_Kanban.Column.Done"}}}`))
		case strings.HasPrefix(r.URL.Path, "/acme/Loja/_apis/git/repositories/api/pullrequests/"):
			body, ok := prs[r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]]
			if !ok {
				w.WriteHeader(500)
				w.Write([]byte(`{"message":"falha interna do provedor"}`))
				return
			}
			w.Write([]byte(body))
		default:
			w.WriteHeader(404)
			w.Write([]byte(`{"message":"não existe"}`))
		}
	}))
	t.Cleanup(server.Close)
	return server
}

// The columns of a board are listed for the form of the product, with the token of the product,
// only for who may change products; the token never leaves in an answer.
func TestBoardColumnsRoute(t *testing.T) {
	ts, s := apiFixture(t)
	azure := azureBoards(t, nil)
	code, out, p := azureProduct(t, ts, nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	// The registration only accepts HTTPS; the test board is put directly in the store.
	p.ForgeURL = azure.URL + "/acme"
	if err := s.Put("product", p.ID, p); err != nil {
		t.Fatal(err)
	}
	board := azure.URL + "/acme/Loja/_boards/board/t/Fabrica/Backlog%20items"
	columns := func(role, address string) (int, string) {
		return req(t, ts, "GET", "/products/"+p.ID+"/board-columns?board="+url.QueryEscape(address), role, "", nil)
	}
	code, out = columns("admin", board)
	var got struct {
		Board   string              `json:"board"`
		Columns []forge.BoardColumn `json:"columns"`
	}
	if json.Unmarshal([]byte(out), &got); code != 200 || got.Board != "Fabrica / Backlog items" || len(got.Columns) != 3 || got.Columns[1].Name != "Fazendo" || !got.Columns[1].Split || got.Columns[2].Type != "outgoing" || strings.Contains(out, "pat-segredo") {
		t.Fatal(code, out)
	}
	if code, out = columns("requester", board); code != 403 {
		t.Fatal(code, out)
	}
	if code, out = columns("admin", "https://dev.azure.com/outra/Loja/_boards/board/t/Fabrica/Backlog%20items"); code != 400 || !strings.Contains(out, "organização cadastrada") {
		t.Fatal(code, out)
	}
	if code, out = columns("admin", azure.URL+"/acme/Loja/_boards/board/t/Sumiu/Backlog%20items"); code != 502 || !strings.Contains(out, "não tem o quadro") || strings.Contains(out, "pat-segredo") {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "GET", "/products/nao-existe/board-columns?board="+url.QueryEscape(board), "admin", "", nil); code != 404 {
		t.Fatal(code, out)
	}
	p.CredentialID = ""
	s.Put("product", p.ID, p)
	if code, out = columns("admin", board); code != 409 || !strings.Contains(out, "credencial") {
		t.Fatal(code, out)
	}
}

// What a person asks for in a demand: the pending move of its card tried now, and the state of its
// PR checked now in the provider, after which the demand left the wait for the merge.
func TestCardMoveRetryAndPullRequestCheckRoutes(t *testing.T) {
	azure := azureBoards(t, map[string]string{
		"7": `{"pullRequestId":7,"status":"completed","closedDate":"2026-12-21T14:02:11Z","closedBy":{"displayName":"Ana Souza"}}`,
		"6": `{"pullRequestId":6,"status":"abandoned","closedDate":"2026-12-20T09:00:00Z"}`,
		"8": `{"pullRequestId":8,"status":"active"}`,
	})
	ts, s := apiFixtureWith(t, func(e *engine.Engine) { e.PRs = forge.New() })
	code, out, p := azureProduct(t, ts, nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	p.ForgeURL = azure.URL + "/acme"
	s.Put("product", p.ID, p)
	pr := azure.URL + "/acme/Loja/_git/api/pullrequest/"
	d := core.Demand{ID: "d1", ProductID: p.ID, Product: p, Title: "Com card", Status: "pr_open", Stage: core.Publish, PRURL: pr + "7", External: &core.ExternalCard{Provider: "azure", Base: p.ForgeURL, ID: 1695},
		CardMove: &core.CardMove{Card: 1695, Moment: core.CardAtPROpen, Board: apiBoard, Column: "Aguardando merge", RequestedAt: core.Now(), Retry: core.Retry{Attempts: 2, NextAt: "2999-01-01T00:00:00Z", Error: "recusado"}}}
	s.Put("demand", d.ID, d)
	if code, out = req(t, ts, "GET", "/demands/d1", "viewer", "", nil); code != 200 || !strings.Contains(out, `"card_move"`) || strings.Contains(out, "pat-segredo") {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "POST", "/demands/d1/card-move", "viewer", "", nil); code != 403 {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "POST", "/demands/d1/card-move", "admin", "", nil); code != 200 || strings.Contains(out, "2999") || !strings.Contains(out, `"card_move"`) {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "POST", "/demands/nao-existe/card-move", "admin", "", nil); code != 404 {
		t.Fatal(code, out)
	}
	// The PR of the demand was completed in the provider.
	if code, out = req(t, ts, "POST", "/demands/d1/pull-request/check", "viewer", "", nil); code != 403 {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "POST", "/demands/d1/pull-request/check", "admin", "", nil); code != 200 || !strings.Contains(out, `"status":"merged"`) || !strings.Contains(out, `"closed_by":"Ana Souza"`) || strings.Contains(out, "pat-segredo") {
		t.Fatal(code, out)
	}
	var saved core.Demand
	if err := s.Get("demand", "d1", &saved); err != nil || saved.Status != core.Merged || saved.PR == nil || saved.PR.State != core.PRMerged {
		t.Fatal(err, saved.Status)
	}
	// The card of the merged demand has no place registered for that moment: its move stays the one before.
	if saved.CardMove == nil || saved.CardMove.Moment != core.CardAtPROpen {
		t.Fatalf("%+v", saved.CardMove)
	}
	if code, out = req(t, ts, "POST", "/demands/d1/pull-request/check", "admin", "", nil); code != 409 {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "POST", "/demands/nao-existe/pull-request/check", "admin", "", nil); code != 404 {
		t.Fatal(code, out)
	}
	// The board shows it out of the wait for the merge, with how the PR ended; no action is left.
	code, out = req(t, ts, "GET", "/board", "viewer", "", nil)
	var board struct {
		Cards []struct {
			ID      string   `json:"id"`
			Status  string   `json:"status"`
			Lane    string   `json:"lane"`
			Group   string   `json:"group"`
			Family  string   `json:"family"`
			Note    string   `json:"note"`
			Actions []string `json:"actions"`
		} `json:"cards"`
	}
	if err := json.Unmarshal([]byte(out), &board); err != nil || code != 200 || len(board.Cards) != 1 {
		t.Fatal(code, err, out)
	}
	if c := board.Cards[0]; c.Status != "merged" || c.Lane != "" || c.Group != "" || c.Family != "idle" || c.Note != "PR concluído no provedor por Ana Souza em 21/12/2026." || len(c.Actions) != 0 {
		t.Fatalf("%+v", c)
	}
	// Still open: nothing changes. A failure of the provider is a 502 recorded in the demand.
	open := core.Demand{ID: "d2", ProductID: p.ID, Product: p, Title: "Aberto", Status: "pr_open", Stage: core.Publish, PRURL: pr + "8"}
	s.Put("demand", open.ID, open)
	if code, out = req(t, ts, "POST", "/demands/d2/pull-request/check", "admin", "", nil); code != 200 || !strings.Contains(out, `"status":"pr_open"`) || !strings.Contains(out, `"state":"open"`) {
		t.Fatal(code, out)
	}
	failing := core.Demand{ID: "d3", ProductID: p.ID, Product: p, Title: "Falha", Status: "pr_open", Stage: core.Publish, PRURL: pr + "9"}
	s.Put("demand", failing.ID, failing)
	if code, out = req(t, ts, "POST", "/demands/d3/pull-request/check", "admin", "", nil); code != 502 || !strings.Contains(out, "falha interna do provedor") || strings.Contains(out, "pat-segredo") {
		t.Fatal(code, out)
	}
	if err := s.Get("demand", "d3", &saved); err != nil || saved.Status != "pr_open" || saved.PR == nil || !strings.Contains(saved.PR.Error, "HTTP 500") {
		t.Fatal(err, saved.Status, saved.PR)
	}
	// Who owns the demand reads in the news that its PR was completed, and that another was abandoned.
	addRole(t, s, "conduz", core.PermDemandsOperate)
	ana, anaC := namedUser(t, ts, "Ana", "ana@exemplo.test", "conduz")
	mine := core.Demand{ID: "d4", ProductID: p.ID, Product: p, Title: "Da Ana", Owner: ana.ID, Status: "pr_open", Stage: core.Publish, PRURL: pr + "7"}
	s.Put("demand", mine.ID, mine)
	gone := core.Demand{ID: "d5", ProductID: p.ID, Product: p, Title: "Abandonada da Ana", Owner: ana.ID, Status: "pr_open", Stage: core.Publish, PRURL: pr + "6"}
	s.Put("demand", gone.ID, gone)
	if code, out = call(t, ts, "POST", "/demands/d4/pull-request/check", "", anaC, ""); code != 200 || !strings.Contains(out, `"status":"merged"`) {
		t.Fatal(code, out)
	}
	if code, out = call(t, ts, "POST", "/demands/d5/pull-request/check", "", anaC, ""); code != 200 || !strings.Contains(out, `"status":"pr_abandoned"`) {
		t.Fatal(code, out)
	}
	if _, out = call(t, ts, "GET", "/me/news", "", anaC, ""); !strings.Contains(out, "PR concluído no provedor") || !strings.Contains(out, "Da Ana") || !strings.Contains(out, "PR abandonado no provedor, sem merge") || strings.Contains(out, "Com card") {
		t.Fatal(out)
	}
}

// Without a client of the providers the check answers that it is not available.
func TestPullRequestCheckWithoutAReader(t *testing.T) {
	ts, s := apiFixture(t)
	s.Put("demand", "d1", core.Demand{ID: "d1", Status: "pr_open", PRURL: "https://exemplo.test/pr/1"})
	if code, out := req(t, ts, "POST", "/demands/d1/pull-request/check", "admin", "", nil); code != 503 {
		t.Fatal(code, out)
	}
}

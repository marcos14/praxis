package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

// boardOfCards is an Azure DevOps with three cards; it refuses any token but the product's.
func boardOfCards(t *testing.T) *httptest.Server {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Basic OnBhdC1zZWdyZWRvLWRvLXByb2R1dG8=" { // ":pat-segredo-do-produto"
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/wit/wiql"):
			w.Write([]byte(`{"workItems":[{"id":1695},{"id":1696},{"id":1697}]}`))
		case strings.HasSuffix(r.URL.Path, "/wit/workitemsbatch"):
			var in struct {
				IDs []int `json:"ids"`
			}
			json.NewDecoder(r.Body).Decode(&in)
			cards := map[int]map[string]any{
				1695: {"System.Title": "Total do pedido errado", "System.WorkItemType": "Bug", "System.State": "New", "System.TeamProject": "Loja", "System.Description": "<div>O total ignora o desconto.</div>", "Microsoft.VSTS.Common.AcceptanceCriteria": "<div>Total = itens - desconto.</div>"},
				1696: {"System.Title": strings.Repeat("Exportar vendas em CSV ", 10), "System.WorkItemType": "Product Backlog Item", "System.State": "New", "System.TeamProject": "Loja"},
				1697: {"System.Title": "Consultar o estoque", "System.WorkItemType": "Product Backlog Item", "System.State": "Approved", "System.TeamProject": "Loja", "System.Description": "Usa a regra do @erp e a do @fora."},
			}
			value := []any{}
			for _, id := range in.IDs {
				if fields, ok := cards[id]; ok {
					value = append(value, map[string]any{"id": id, "fields": fields})
				} else {
					value = append(value, nil)
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"value": value})
		case strings.Contains(r.URL.Path, "/wit/workitems/"):
			// The files attached to a card (decision 118): these cards have none.
			w.Write([]byte(`{"relations":[]}`))
		default:
			t.Error("unexpected", r.URL.String())
		}
	}))
	t.Cleanup(server.Close)
	return server
}

// The cards of the board of a product are listed with the token of the product and imported as
// demands of the backlog, each one only once: a second import answers the demand that exists,
// and only a cancelled demand lets the card in again. The token never leaves in an answer.
func TestListAndImportCards(t *testing.T) {
	ts, s := apiFixture(t)
	azure := boardOfCards(t)
	// The registration only accepts HTTPS; the test board is put directly in the store.
	code, out := req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"name": "Loja", "provider": "azure", "forge_url": "https://dev.azure.com/acme", "repository": "Loja/api", "credential": "pat-segredo-do-produto"}), nil)
	var p core.Product
	if json.Unmarshal([]byte(out), &p); code != 200 {
		t.Fatal(code, out)
	}
	p.ForgeURL = azure.URL + "/acme"
	if err := s.Put("product", p.ID, p); err != nil {
		t.Fatal(err)
	}
	list := func(filter string) (int, string, map[int]map[string]any) {
		t.Helper()
		code, out := req(t, ts, "GET", "/products/"+p.ID+"/cards?filter="+url.QueryEscape(filter), "requester", "", nil)
		var got struct {
			Cards []map[string]any `json:"cards"`
		}
		json.Unmarshal([]byte(out), &got)
		byID := map[int]map[string]any{}
		for _, c := range got.Cards {
			byID[int(c["id"].(float64))] = c
		}
		return code, out, byID
	}
	code, out, cards := list("")
	if code != 200 || len(cards) != 3 || cards[1695]["suggested_kind"] != "bug" || cards[1696]["suggested_kind"] != "improvement" || cards[1695]["imported"] != false || cards[1695]["demand"] != nil || strings.Contains(out, "pat-segredo") || !strings.Contains(out, `"truncated":false`) {
		t.Fatal(code, out)
	}
	if code, out, _ = list("https://evil.example/acme/Loja"); code != 400 || !strings.Contains(out, "organização cadastrada") {
		t.Fatal(code, out)
	}
	imp := func(role, body string) (int, string, map[int]map[string]any) {
		t.Helper()
		code, out := req(t, ts, "POST", "/products/"+p.ID+"/cards/import", role, body, nil)
		var got struct {
			Results []map[string]any `json:"results"`
		}
		json.Unmarshal([]byte(out), &got)
		byID := map[int]map[string]any{}
		for _, c := range got.Results {
			byID[int(c["id"].(float64))] = c
		}
		return code, out, byID
	}
	for body, why := range map[string]string{
		`{"cards":[]}`:            "de 1 a 50 cards",
		`{"cards":[{"id":1695}]}`: "tipo",
		`{"cards":[{"id":1695,"kind":"bug","visual_proposal":true}]}`:   "proposta visual",
		`{"cards":[{"id":1695,"kind":"bug"},{"id":1695,"kind":"bug"}]}`: "repetido",
		`{"cards":[{"id":0,"kind":"bug"}]}`:                             "inválido",
	} {
		if code, out, _ := imp("requester", body); code != 400 || !strings.Contains(out, why) {
			t.Fatal(body, code, out)
		}
	}
	code, out, res := imp("requester", `{"cards":[{"id":1695,"kind":"bug"},{"id":1696,"kind":"improvement","visual_proposal":true},{"id":1697,"kind":"improvement"},{"id":9999,"kind":"bug"}],"paused":true}`)
	if code != 200 || res[1695]["status"] != "created" || res[1696]["status"] != "created" || res[9999]["status"] != "error" || !strings.Contains(out, "não encontrado") || strings.Contains(out, "pat-segredo") {
		t.Fatal(code, out)
	}
	// @fora is no product and is ignored; there is no product @erp either, so 1697 is created.
	if res[1697]["status"] != "created" {
		t.Fatal(out)
	}
	var bug core.Demand
	if err := s.Get("demand", res[1695]["demand_id"].(string), &bug); err != nil {
		t.Fatal(err)
	}
	if bug.Title != "Total do pedido errado" || bug.Description != "O total ignora o desconto." || bug.Acceptance != "Total = itens - desconto." || bug.Kind != core.Bug || bug.Status != "paused" || bug.RequestedBy != "requester" || bug.ProductID != p.ID || bug.Stage != core.Analysis {
		t.Fatalf("%+v", bug)
	}
	if e := bug.External; e == nil || e.Provider != "azure" || e.ID != 1695 || e.Type != "Bug" || e.Project != "Loja" || e.URL != azure.URL+"/acme/Loja/_workitems/edit/1695" || e.Base != azure.URL+"/acme" {
		t.Fatalf("%+v", bug.External)
	}
	var long core.Demand
	s.Get("demand", res[1696]["demand_id"].(string), &long)
	if len(long.Title) > 180 || !strings.HasSuffix(long.Title, "…") || !strings.HasPrefix(long.Description, "Título completo: Exportar vendas em CSV") || !long.VisualProposal || long.Kind != core.Improvement {
		t.Fatalf("%+v", long)
	}
	events, _ := s.Events(bug.ID, 0)
	if len(events) != 1 || events[0].Kind != "created" || !strings.Contains(events[0].Message, "importada do Azure DevOps por requester (card 1695, Bug), correção (bug), em espera.") {
		t.Fatal(events)
	}
	// Listed again, the imported cards point to their demands; importing again creates nothing.
	_, out, cards = list("")
	if cards[1695]["imported"] != true || cards[1695]["demand"].(map[string]any)["id"] != bug.ID || cards[1695]["demand"].(map[string]any)["product"] != "Loja" {
		t.Fatal(out)
	}
	_, out, res = imp("admin", `{"cards":[{"id":1695,"kind":"improvement"}]}`)
	if res[1695]["status"] != "exists" || res[1695]["demand_id"] != bug.ID {
		t.Fatal(out)
	}
	if ds, _ := store.List[core.Demand](s, "demand"); len(ds) != 3 {
		t.Fatal(len(ds))
	}
	// Cancelled, the demand no longer holds the card.
	bug.Status = "cancelled"
	s.Put("demand", bug.ID, bug)
	if _, out, cards = list(""); cards[1695]["imported"] != false || cards[1695]["demand"].(map[string]any)["status"] != "cancelled" {
		t.Fatal(out)
	}
	_, out, res = imp("admin", `{"cards":[{"id":1695,"kind":"bug"}]}`)
	if res[1695]["status"] != "created" || res[1695]["demand_id"] == bug.ID {
		t.Fatal(out)
	}
	if _, out, cards = list(""); cards[1695]["imported"] != true || cards[1695]["demand"].(map[string]any)["id"] != res[1695]["demand_id"] {
		t.Fatal(out)
	}
	// The summary of the products says where cards can be imported.
	if code, out = req(t, ts, "GET", "/products", "requester", "", nil); code != 200 || !strings.Contains(out, `"card_import":true`) || strings.Contains(out, "forge_url") {
		t.Fatal(code, out)
	}
}

// Cards only exist for an Azure product that receives demands and has a credential; a token the
// provider refuses is a failure of the provider, with what to check and without the token.
func TestCardsRefusals(t *testing.T) {
	ts, s := apiFixture(t)
	azure := boardOfCards(t)
	code, out := req(t, ts, "POST", "/products", "admin", productJSON(), nil)
	var github core.Product
	json.Unmarshal([]byte(out), &github)
	if code, out = req(t, ts, "GET", "/products/"+github.ID+"/cards", "requester", "", nil); code != 400 || !strings.Contains(out, "Azure DevOps") {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "GET", "/products/nao-existe/cards", "requester", "", nil); code != 404 {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "GET", "/products/"+github.ID+"/cards", "viewer", "", nil); code != 403 {
		t.Fatal(code, out)
	}
	p := core.Product{ID: "az", Name: "Loja", Provider: "azure", ForgeURL: azure.URL + "/acme", Repository: "Loja/api", Enabled: true}
	s.Put("product", p.ID, p)
	if code, out = req(t, ts, "GET", "/products/az/cards", "requester", "", nil); code != 409 || !strings.Contains(out, "credencial") {
		t.Fatal(code, out)
	}
	code, out = req(t, ts, "PUT", "/products/"+github.ID, "admin", productWith(t, map[string]any{"credential": "outro-token-recusado"}), nil)
	json.Unmarshal([]byte(out), &github)
	if code != 200 || github.CredentialID == "" {
		t.Fatal(code, out)
	}
	p.CredentialID = github.CredentialID
	s.Put("product", p.ID, p)
	for _, call := range [][2]string{{"GET", "/products/az/cards"}, {"POST", "/products/az/cards/import"}} {
		if code, out = req(t, ts, call[0], call[1], "requester", `{"cards":[{"id":1695,"kind":"bug"}]}`, nil); code != 502 || !strings.Contains(out, "não aceitou o token do produto") || strings.Contains(out, "outro-token-recusado") {
			t.Fatal(call, code, out)
		}
	}
	p.Enabled = false
	s.Put("product", p.ID, p)
	if code, out = req(t, ts, "GET", "/products/az/cards", "requester", "", nil); code != 400 || !strings.Contains(out, "inativo") {
		t.Fatal(code, out)
	}
}

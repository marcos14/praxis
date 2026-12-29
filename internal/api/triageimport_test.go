package api

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// A person lists cards by number and sends the chosen ones to the triage of the product, whatever
// its filter selects: each card says where it stands, enters the queue once, with the name of who
// imported it, and the token of the product never leaves in an answer.
func TestTriageImport(t *testing.T) {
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
	list := func(filter string) map[int]map[string]any {
		t.Helper()
		code, out := req(t, ts, "GET", "/products/"+p.ID+"/triage/cards?filter="+url.QueryEscape(filter), "admin", "", nil)
		var got struct {
			Cards []map[string]any `json:"cards"`
		}
		if json.Unmarshal([]byte(out), &got); code != 200 || strings.Contains(out, "pat-segredo") {
			t.Fatal(code, out)
		}
		byID := map[int]map[string]any{}
		for _, c := range got.Cards {
			byID[int(c["id"].(float64))] = c
		}
		return byID
	}
	send := func(role, body string) (int, string) {
		t.Helper()
		return req(t, ts, "POST", "/products/"+p.ID+"/triage/import", role, body, nil)
	}
	// Reading the board of the triage is of who conducts demands.
	if code, out = req(t, ts, "GET", "/products/"+p.ID+"/triage/cards?filter=1695", "viewer", "", nil); code != 403 {
		t.Fatal(code, out)
	}
	if code, out = send("viewer", `{"cards":[1695]}`); code != 403 {
		t.Fatal(code, out)
	}
	cards := list("1695\n1697")
	if len(cards) != 2 || cards[1695]["situation"] != "new" || cards[1697]["situation"] != "new" || cards[1695]["title"] != "Total do pedido errado" {
		t.Fatal(cards)
	}
	many := make([]string, 51)
	for i := range many {
		many[i] = fmt.Sprint(i + 1)
	}
	for body, why := range map[string]string{`{"cards":[]}`: "de 1 a 50 cards", `{"cards":[` + strings.Join(many, ",") + `]}`: "de 1 a 50 cards", `{"cards":[1695,1695]}`: "repetido: 1695", `{"cards":[0]}`: "inválido"} {
		if code, out = send("admin", body); code != 400 || !strings.Contains(out, why) {
			t.Fatal(body, code, out)
		}
	}
	code, out = send("admin", `{"cards":[1695,9999]}`)
	var got struct {
		Results []struct {
			ID       int    `json:"id"`
			Status   string `json:"status"`
			IntakeID string `json:"intake_id"`
			Error    string `json:"error"`
		} `json:"results"`
	}
	if json.Unmarshal([]byte(out), &got); code != 200 || len(got.Results) != 2 || got.Results[0].Status != "created" || got.Results[0].IntakeID == "" || got.Results[1].Status != "error" || !strings.Contains(got.Results[1].Error, "não encontrado") || strings.Contains(out, "pat-segredo") {
		t.Fatal(code, out)
	}
	// It is in the queue of the triage, with who imported it and the text read from the provider.
	code, out = req(t, ts, "GET", "/intakes/"+got.Results[0].IntakeID, "viewer", "", nil)
	if code != 200 || !strings.Contains(out, `"imported":{"by":"admin"`) || !strings.Contains(out, "O total ignora o desconto.") || !strings.Contains(out, "intake_imported") || !strings.Contains(out, `"status":"new"`) {
		t.Fatal(code, out)
	}
	if code, out = send("admin", `{"cards":[1695]}`); code != 200 || !strings.Contains(out, `"status":"exists"`) || !strings.Contains(out, `"intake_status":"new"`) {
		t.Fatal(code, out)
	}
	// The listing tells the card of the triage from the one that is a demand.
	s.Put("demand", "d1697", core.Demand{ID: "d1697", ProductID: p.ID, Product: p, Title: "Consultar o estoque", Status: "queued", External: &core.ExternalCard{Provider: "azure", Base: p.ForgeURL, ID: 1697}})
	cards = list("1695\n1696\n1697")
	if cards[1695]["situation"] != "triage" || cards[1695]["intake_id"] != got.Results[0].IntakeID || cards[1695]["intake_status"] != "new" || cards[1696]["situation"] != "new" || cards[1697]["situation"] != "demand" || cards[1697]["demand"].(map[string]any)["id"] != "d1697" {
		t.Fatal(cards)
	}
	if code, out = send("admin", `{"cards":[1697]}`); code != 200 || !strings.Contains(out, `"status":"demand"`) {
		t.Fatal(code, out)
	}
	// A card of the triage of another product: it only comes when that triage rejected it
	// (decision 119), and then the record passes to this product.
	theirs := core.Intake{ID: "i1696", ProductID: "outro", ProductName: "Outro produto", Status: core.IntakeTriaged, Card: core.IntakeCard{Provider: "azure", Base: p.ForgeURL, ID: 1696, Title: "De outro"}}
	s.Put("intake", theirs.ID, theirs)
	if cards = list("1696"); cards[1696]["situation"] != "other" || cards[1696]["product"] != "Outro produto" || cards[1696]["intake_status"] != "triaged" || cards[1696]["intake_id"] != nil {
		t.Fatal(cards)
	}
	if code, out = send("admin", `{"cards":[1696]}`); code != 200 || !strings.Contains(out, `"status":"error"`) || !strings.Contains(out, "rejeite-o lá") {
		t.Fatal(code, out)
	}
	theirs.Status, theirs.Decision = core.IntakeRejected, &core.IntakeDecision{By: "Bia", At: "2026-01-02T00:00:00Z", Text: "Produto errado"}
	s.Put("intake", theirs.ID, theirs)
	if cards = list("1696"); cards[1696]["situation"] != "other" || cards[1696]["intake_status"] != "rejected" {
		t.Fatal(cards)
	}
	if code, out = send("admin", `{"cards":[1696]}`); code != 200 || !strings.Contains(out, `"status":"created"`) || !strings.Contains(out, `"intake_id":"i1696"`) || !strings.Contains(out, `"moved_from":"Outro produto"`) {
		t.Fatal(code, out)
	}
	if cards = list("1696"); cards[1696]["situation"] != "triage" || cards[1696]["intake_id"] != "i1696" || cards[1696]["intake_status"] != "new" {
		t.Fatal(cards)
	}
	if code, out = req(t, ts, "GET", "/intakes/i1696", "viewer", "", nil); code != 200 || !strings.Contains(out, `"product_id":"`+p.ID+`"`) || strings.Contains(out, "Produto errado") || !strings.Contains(out, "passou para a triagem do produto") {
		t.Fatal(code, out)
	}
	// With the triage off there is no queue to import to.
	p.Triage.Enabled = false
	s.Put("product", p.ID, p)
	if code, out = send("admin", `{"cards":[1696]}`); code != 409 || !strings.Contains(out, "não está ligada") {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "GET", "/products/"+p.ID+"/triage/cards?filter=1696", "admin", "", nil); code != 409 {
		t.Fatal(code, out)
	}
}

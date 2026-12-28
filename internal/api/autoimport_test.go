package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/store"
)

const supportBoard = "https://dev.azure.com/acme/Loja/_boards/board/t/Suporte/Backlog%20items?System.State=New&Custom.produto=loja"

// The two sections of the product of decision 117, the automatic import of cards and the refusal
// of the analysis: saved normalized, kept by a client that does not send them, cleared when turned
// off, refused when the board is missing or is of another organization, and recorded by the save.
// The move of the card has the moment of the refusal.
func TestProductAutoImportAndReachSections(t *testing.T) {
	ts, s := apiFixture(t)
	code, out, p := azureProduct(t, ts, map[string]any{
		"auto_import": map[string]any{"enabled": true, "filter": " " + supportBoard + " "},
		"reach":       map[string]any{"refuse": true},
		"card_flow":   map[string]any{"steps": map[string]any{"refused": map[string]string{"board": apiBoard, "column": "New"}}},
	})
	if code != 200 || p.AutoImport == nil || !p.AutoImport.Enabled || p.AutoImport.Filter != supportBoard || p.AutoImport.DailyLimit != core.DefaultAutoImportDaily || !p.Refusing() {
		t.Fatal(code, out)
	}
	if p.CardFlow == nil || p.CardFlow.Steps[core.CardAtRefused] != (core.CardPlace{Board: apiBoard, Column: "New"}) {
		t.Fatalf("%+v", p.CardFlow)
	}
	events, _ := s.Events("", 0)
	if last := events[len(events)-1]; last.Kind != "product_saved" || !strings.Contains(last.Message, "entrada de cards: importação automática ligada, recusa na análise ligada") || !strings.Contains(last.Message, "Recusada pelo Praxis → New") {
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
	// A client that does not know the sections keeps them.
	if code, out, got := put(nil); code != 200 || got.AutoImport == nil || got.AutoImport.Filter != supportBoard || !got.Refusing() {
		t.Fatal(code, out)
	}
	if code, out, got := put(map[string]any{"auto_import": map[string]any{"enabled": true, "filter": supportBoard, "daily_limit": 3}}); code != 200 || got.AutoImport.DailyLimit != 3 || !got.Refusing() {
		t.Fatal(code, out)
	}
	for why, fields := range map[string]map[string]any{
		"informe o endereço do quadro":               {"auto_import": map[string]any{"enabled": true, "filter": " "}},
		"o limite diário vai de 1 a 200":             {"auto_import": map[string]any{"enabled": true, "filter": supportBoard, "daily_limit": 500}},
		"importação automática: ":                    {"auto_import": map[string]any{"enabled": true, "filter": "https://dev.azure.com/outra/Loja/_boards/board/t/Suporte/Backlog%20items"}},
		"só existe para produtos do Azure DevOps":    {"provider": "github", "forge_url": "", "repository": "acme/loja", "auto_import": map[string]any{"enabled": true, "filter": supportBoard}, "card_flow": map[string]any{"steps": map[string]any{}}},
		"um produto só de referência não recebe dem": {"reference_only": true, "auto_import": map[string]any{"enabled": true, "filter": supportBoard}},
	} {
		if code, out, _ := put(fields); code != 400 || !strings.Contains(out, why) {
			t.Fatal(why, code, out)
		}
	}
	// Turned off: with a board the import is kept off; without one, and with the refusal off, no section.
	if code, out, got := put(map[string]any{"auto_import": map[string]any{"enabled": false, "filter": supportBoard}}); code != 200 || got.AutoImport == nil || got.AutoImporting() {
		t.Fatal(code, out)
	}
	code, out, got := put(map[string]any{"auto_import": map[string]any{"enabled": false, "filter": ""}, "reach": map[string]any{"refuse": false}})
	if code != 200 || got.AutoImport != nil || got.Reach != nil {
		t.Fatal(code, out)
	}
	events, _ = s.Events("", 0)
	if last := events[len(events)-1]; !strings.Contains(last.Message, "recusa na análise desligada") {
		t.Fatal(last)
	}
}

// The automatic import through the API: the reading asked for now creates, with the token of the
// product, a demand in the queue for each card, as the import of a person does (the request of the
// card, its number as the ID) and marked as created by the import; a card that is or was a demand
// is left, and a person still imports it by hand. The token never leaves in an answer.
func TestAutoImportThroughTheAPI(t *testing.T) {
	ts, s := apiFixtureWith(t, func(e *engine.Engine) { e.Cards = forge.New() })
	azure := boardOfCards(t)
	code, out, p := azureProduct(t, ts, nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	state := func(role string) (int, string, map[string]any) {
		t.Helper()
		code, out := req(t, ts, "GET", "/products/"+p.ID+"/auto-import", role, "", nil)
		var got map[string]any
		json.Unmarshal([]byte(out), &got)
		return code, out, got
	}
	run := func(role string) (int, string, engine.AutoImportState) {
		t.Helper()
		code, out := req(t, ts, "POST", "/products/"+p.ID+"/auto-import/run", role, "", nil)
		var got engine.AutoImportState
		json.Unmarshal([]byte(out), &got)
		return code, out, got
	}
	if code, out, got := state("viewer"); code != 200 || got["enabled"] != false || got["state"] != nil {
		t.Fatal(code, out)
	}
	if code, out, _ := run("admin"); code != 409 || !strings.Contains(out, "não está ligada neste produto") {
		t.Fatal(code, out)
	}
	// The registration only accepts HTTPS; the test board is put directly in the store.
	p.ForgeURL = azure.URL + "/acme"
	p.AutoImport = &core.AutoImport{Enabled: true, Filter: azure.URL + "/acme/Loja", DailyLimit: 20}
	if err := s.Put("product", p.ID, p); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := run("viewer"); code != 403 {
		t.Fatal("a viewer read the board", code)
	}
	if code, _ := req(t, ts, "POST", "/products/nao-existe/auto-import/run", "admin", "", nil); code != 404 {
		t.Fatal(code)
	}
	code, out, got := run("admin")
	if code != 200 || got.Listed != 3 || got.Created != 3 || len(got.Problems) != 0 || strings.Contains(out, "pat-segredo") {
		t.Fatal(code, out)
	}
	demands := func() map[int]core.Demand {
		t.Helper()
		list, err := store.List[core.Demand](s, "demand")
		if err != nil {
			t.Fatal(err)
		}
		byCard := map[int]core.Demand{}
		for _, d := range list {
			if d.External != nil && d.Status != "cancelled" {
				byCard[d.External.ID] = d
			}
		}
		return byCard
	}
	all := demands()
	bug, item := all[1695], all[1697]
	if len(all) != 3 || bug.Kind != core.Bug || item.Kind != core.Improvement || bug.Status != "queued" || bug.Stage != core.Analysis || bug.RequestedBy != core.AutoImportBy || bug.Ref != "1695" || bug.ProductID != p.ID {
		t.Fatalf("%d %+v", len(all), bug)
	}
	if bug.Title != "Total do pedido errado" || bug.Description != "O total ignora o desconto." || bug.Acceptance != "Total = itens - desconto." {
		t.Fatalf("%q %q %q", bug.Title, bug.Description, bug.Acceptance)
	}
	if x := bug.External; !x.Auto || x.Provider != "azure" || x.Type != "Bug" || x.Project != "Loja" || x.Base != azure.URL+"/acme" {
		t.Fatalf("%+v", x)
	}
	events, _ := s.Events(bug.ID, 0)
	if len(events) == 0 || events[0].Kind != "created" || !strings.Contains(events[0].Message, "Demanda importada do Azure DevOps pela importação automática do produto (card 1695, Bug), correção") {
		t.Fatal(events)
	}
	if code, out, got := state("viewer"); code != 200 || got["enabled"] != true || got["state"].(map[string]any)["created"] != float64(3) || strings.Contains(out, "pat-segredo") {
		t.Fatal(code, out)
	}
	// A second reading creates nothing, also after a person cancelled one of the demands.
	bug.Status = "cancelled"
	s.Put("demand", bug.ID, bug)
	if code, out, got := run("admin"); code != 200 || got.Listed != 3 || got.Created != 0 || len(demands()) != 2 {
		t.Fatal(code, out)
	}
	// The person imports the card of the cancelled demand by hand, and it is no automatic one.
	code, out = req(t, ts, "POST", "/products/"+p.ID+"/cards/import", "requester", `{"cards":[{"id":1695,"kind":"bug"}]}`, nil)
	if code != 200 || !strings.Contains(out, `"status":"created"`) {
		t.Fatal(code, out)
	}
	if again := demands()[1695]; again.ID == bug.ID || again.External.Auto || again.RequestedBy != "requester" {
		t.Fatalf("%+v", again)
	}
	// A board that refuses the token is the error of the reading, without the token.
	p.CredentialID = ""
	s.Put("product", p.ID, p)
	if code, out, _ := run("admin"); code != 502 || !strings.Contains(out, "credencial") || strings.Contains(out, "pat-segredo") {
		t.Fatal(code, out)
	}
}

// A demand its analysis refused is shown as refused: the mark of the board, the flag that separates
// it from the ones given up, and the report with the reasons in its page.
func TestRefusedDemandInTheBoardAndThePage(t *testing.T) {
	ts, s := apiFixture(t)
	p := createProduct(t, ts)
	d := createDemand(t, ts, map[string]any{"product_id": p.ID, "title": "Transmitir nota de serviço", "description": "Transmitir o lote", "kind": "bug", "ref": core.ID()})
	d.Status = core.GivenUp
	d.GivenUp = &core.GiveUpReport{By: core.RefusedBy, ByKind: core.RefusedByKind, At: core.Now(), Reason: "Só responde com o certificado do cliente.", Stage: core.Analysis, Iteration: 1,
		Refusal: &core.Refusal{RunID: "r1", Items: []core.OutOfReachItem{{Need: "certificate_or_credential", What: "Assinar o lote", Why: "O ambiente de teste não tem certificado."}}}}
	s.Put("demand", d.ID, d)
	c := card(getBoard(t, ts, "viewer"), d.ID)
	if c.GivenUp != core.RefusedMark || !c.Refused || c.Column != "done" || !strings.Contains(c.Note, "certificado do cliente") || !core.Contains(c.Actions, "reopen") {
		t.Fatalf("%+v", c)
	}
	code, body := req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	var view struct {
		GivenUp map[string]string `json:"given_up"`
	}
	if code != 200 || json.Unmarshal([]byte(body), &view) != nil || view.GivenUp["mark"] != core.RefusedMark || view.GivenUp["refused"] != core.RefusedName || !strings.Contains(view.GivenUp["report"], "- Certificado ou credencial que a plataforma não tem: Assinar o lote.") {
		t.Fatal(code, body)
	}
	// A person reopens it as a demand given up, back to its analysis.
	code, body = req(t, ts, "POST", "/demands/"+d.ID+"/reopen", "requester", `{"text":"O ambiente de homologação já responde sem certificado."}`, nil)
	if code != 200 || !strings.Contains(body, `"status":"queued"`) || !strings.Contains(body, `"stage":"analysis"`) {
		t.Fatal(code, body)
	}
	if c := card(getBoard(t, ts, "viewer"), d.ID); c.GivenUp != "" || c.Refused {
		t.Fatalf("%+v", c)
	}
}

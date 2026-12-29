package api

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The listing of the triage filters and pages on the server (decision 120): by product, status,
// free text (which reads the long texts of the card the listing does not carry), tag, type,
// suggestion of the deep triage and period; it counts what each status holds under the other
// filters, offers the values of the filters and gives each card its quartile. Without a parameter
// the answer is every card, as before.
func TestIntakeListingFiltersAndPages(t *testing.T) {
	ts, s := triageAPI(t)
	card := func(id, product string, n int, title, kind string, tags ...string) core.Intake {
		day := "2026-12-" + id[1:] + "T10:00:00Z"
		return core.Intake{ID: id, ProductID: product, ProductName: "Produto " + strings.ToUpper(product[1:]), Status: core.IntakeNew, QueuedAt: day, CreatedAt: day, UpdatedAt: day,
			Card: core.IntakeCard{Provider: "azure", Base: "https://dev.azure.com/acme", ID: n, Title: title, Type: kind, Tags: tags}}
	}
	triaged := func(in core.Intake, score float64, at, class, summary string) core.Intake {
		in.Status, in.Triage = core.IntakeTriaged, &core.TriageResult{RunID: "r" + in.ID, At: at, Score: score, Summary: summary, Classification: class, Deep: class != "", Grades: []core.Grade{}}
		return in
	}
	a01 := triaged(card("a01", "pa", 101, "Relatório de vendas", "Product Backlog Item", "Fiscal", "Cliente VIP"), 80, "2026-12-02T10:00:00Z", core.ClassBacklog, "Pede um relatório.")
	a01.Card.Description = "Emite NFC-e em contingência."
	a05 := triaged(card("a05", "pa", 102, "Erro na emissão", "Bug", "fiscal"), 60, "2026-12-06T10:00:00Z", core.ClassCancel, "Já existe a opção no cadastro.")
	a10 := triaged(card("a10", "pa", 103, "Integração iFood", "Product Backlog Item", "Integração"), 60, "2026-12-11T10:00:00Z", "", "Pede a integração.")
	a15 := triaged(card("a15", "pa", 104, "Cadastro de mesas", "Product Backlog Item"), 20, "2026-12-16T10:00:00Z", "", "Pede o cadastro.")
	a20 := card("a20", "pa", 105, "Fila do caixa", "Product Backlog Item", "Fiscal")
	a21 := card("a21", "pa", 106, "Tema escuro", "Product Backlog Item")
	a21.Status, a21.Decision = core.IntakeRejected, &core.IntakeDecision{By: "Ana", At: "2026-12-22T15:00:00Z", Text: "Fora do escopo."}
	b25 := triaged(card("b25", "pb", 201, "Exportar XML", "Product Backlog Item", "Fiscal"), 50, "2026-12-25T10:00:00Z", "", "Pede a exportação.")
	b26 := card("b26", "pb", 202, "Importar tabela", "Bug")
	b26.Status, b26.Error = core.IntakeFailed, "tempo esgotado"
	for _, in := range []core.Intake{a01, a05, a10, a15, a20, a21, b25, b26} {
		if err := s.Put("intake", in.ID, in); err != nil {
			t.Fatal(err)
		}
	}
	type answer struct {
		Intakes []struct {
			core.Intake
			Quartile int `json:"quartile"`
		} `json:"intakes"`
		Total  int            `json:"total"`
		Counts map[string]int `json:"counts"`
		Page   int            `json:"page"`
		Pages  int            `json:"pages"`
		Size   int            `json:"size"`
		Facets struct {
			Tags, Types, Classifications []struct {
				Value string `json:"value"`
				Count int    `json:"count"`
			}
		} `json:"facets"`
		Products []map[string]any `json:"products"`
	}
	list := func(query string) (answer, string) {
		t.Helper()
		code, out := req(t, ts, "GET", "/intakes"+query, "viewer", "", nil)
		var got answer
		if err := json.Unmarshal([]byte(out), &got); err != nil || code != 200 {
			t.Fatal(query, code, out, err)
		}
		return got, out
	}
	ids := func(got answer) string {
		out := []string{}
		for _, in := range got.Intakes {
			out = append(out, in.ID)
		}
		return strings.Join(out, " ")
	}
	// Without a parameter: every card in one page, the ones waiting for a decision first by score,
	// without the long texts, each with its quartile among the cards with an opinion of its product.
	all, out := list("")
	if ids(all) != "a01 a05 a10 b25 a15 a20 b26 a21" || all.Total != 8 || all.Page != 1 || all.Pages != 1 || all.Size != 0 || strings.Contains(out, "contingência") || all.Products == nil {
		t.Fatal(ids(all), all.Total, all.Page, all.Pages, all.Size, out)
	}
	if all.Counts[core.IntakeTriaged] != 5 || all.Counts[core.IntakeNew] != 1 || all.Counts[core.IntakeFailed] != 1 || all.Counts[core.IntakeRejected] != 1 || len(all.Counts) != 4 {
		t.Fatal(all.Counts)
	}
	quartile := map[string]int{}
	for _, in := range all.Intakes {
		quartile[in.ID] = in.Quartile
	}
	// Four cards with an opinion in the first product (the tie shares the quartile); one in the other.
	if quartile["a01"] != 1 || quartile["a05"] != 2 || quartile["a10"] != 2 || quartile["a15"] != 4 || quartile["b25"] != 0 || quartile["a20"] != 0 {
		t.Fatal(quartile)
	}
	// The values the filters offer: two spellings of a tag are one value, in the first one seen.
	if f := all.Facets; len(f.Tags) != 3 || f.Tags[0].Value != "Cliente VIP" || f.Tags[0].Count != 1 || f.Tags[1].Value != "Fiscal" || f.Tags[1].Count != 4 || f.Tags[2].Value != "Integração" ||
		len(f.Types) != 2 || f.Types[0].Value != "Bug" || f.Types[0].Count != 2 || f.Types[1].Count != 6 || len(f.Classifications) != 2 || f.Classifications[0].Value != core.ClassBacklog || f.Classifications[1].Value != core.ClassCancel {
		t.Fatal(out)
	}
	// One product, one status, in pages: the counts are of the other statuses under the same filters,
	// and the values offered are the ones of the product.
	page, out := list("?product=pa&status=triaged&size=3&page=2")
	if ids(page) != "a15" || page.Total != 4 || page.Page != 2 || page.Pages != 2 || page.Size != 3 || page.Counts[core.IntakeTriaged] != 4 || page.Counts[core.IntakeNew] != 1 || page.Counts[core.IntakeRejected] != 1 || page.Counts[core.IntakeFailed] != 0 ||
		page.Facets.Tags[1].Count != 3 || page.Facets.Types[0].Count != 1 {
		t.Fatal(ids(page), out)
	}
	// A page that no longer exists gives the last one and says which.
	if last, _ := list("?size=3&page=9"); ids(last) != "b26 a21" || last.Page != 3 || last.Pages != 3 || last.Total != 8 {
		t.Fatal(ids(last), last.Page, last.Pages)
	}
	// Two statuses, in one parameter or in two.
	for _, query := range []string{"?status=new,failed", "?status=new&status=failed"} {
		if got, _ := list(query); ids(got) != "a20 b26" || got.Counts[core.IntakeTriaged] != 5 {
			t.Fatal(query, ids(got), got.Counts)
		}
	}
	for query, want := range map[string]string{
		// Free text: every word, without case or accents, in the long text of the card, in its number,
		// in the opinion and in the decision.
		"?q=" + url.QueryEscape("NFC-E contingencia"): "a01",
		"?q=" + url.QueryEscape("#102"):               "a05",
		"?q=103":                                      "a10",
		"?q=" + url.QueryEscape("ja existe opcao"):    "a05",
		"?q=" + url.QueryEscape("fora escopo ana"):    "a21",
		"?q=" + url.QueryEscape("tempo esgotado"):     "b26",
		"?q=" + url.QueryEscape("relatorio mesas"):    "",
		"?q=integracao":                               "a10",
		// Tag (every one asked), type and suggestion.
		"?tag=FISCAL": "a01 a05 b25 a20",
		"?tag=fiscal&tag=" + url.QueryEscape("cliente vip"): "a01",
		"?tag=fiscal&product=pb":                            "b25",
		"?type=bug":                                         "a05 b26",
		"?type=" + url.QueryEscape("product backlog item") + "&status=new": "a20",
		"?classification=cancel": "a05",
		// Period, both ends included: of the entry in the triage (the default), of the triage and of
		// the decision; a day is whole, an instant is exact. A card without the date stays out.
		"?from=2026-12-20": "b25 a20 b26 a21",
		"?to=2026-12-05":   "a01 a05",
		"?date=triaged&from=2026-12-06&to=2026-12-11":                     "a05 a10",
		"?date=triaged&from=2026-12-02T10:00:00Z&to=2026-12-02T10:00:00Z": "a01",
		"?date=triaged&from=2026-12-02T10:00:01Z&to=2026-12-05":           "",
		"?date=decided&from=2026-12-22&to=2026-12-22":                     "a21",
		"?date=decided&to=2026-12-21":                                     "",
		"?date=entered&from=2026-12-15&to=2026-12-15&q=mesas":             "a15",
	} {
		if got, out := list(query); ids(got) != want {
			t.Fatal(query, "gave", ids(got), "want", want, out)
		}
	}
	// What the server does not know is refused, never ignored.
	for _, query := range []string{"?status=waiting", "?date=updated", "?from=ontem", "?to=2026-13-01", "?from=2026-12-10&to=2026-12-01", "?size=0", "?size=201", "?size=x", "?page=0", "?page=x&size=10", "?classification=later", "?q=" + strings.Repeat("a", 401)} {
		if code, out := req(t, ts, "GET", "/intakes"+query, "viewer", "", nil); code != 400 {
			t.Fatal(query, code, out)
		}
	}
	if code, out := req(t, ts, "GET", "/intakes?size=10", "", "", nil); code != 401 {
		t.Fatal(code, out)
	}
	// The page of a card says its quartile, since it has no list to compute it from.
	if code, out := req(t, ts, "GET", "/intakes/a05", "viewer", "", nil); code != 200 || !strings.Contains(out, `"quartile":2`) || !strings.Contains(out, `"tags":["fiscal"]`) {
		t.Fatal(code, out)
	}
	if code, out := req(t, ts, "GET", "/intakes/b25", "viewer", "", nil); code != 200 || strings.Contains(out, `"quartile"`) {
		t.Fatal(code, out)
	}
}

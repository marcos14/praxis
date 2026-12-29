package forge

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The filter is an address inside the organization of the product (board, backlog, saved query,
// card, project) or card numbers; fields come as parameters. Anything else is refused with the
// reason, above all an address of another place: the token of the product would go there.
func TestCardFilter(t *testing.T) {
	const base = "https://dev.azure.com/acme"
	one := func(filter string) cardQuery {
		t.Helper()
		qs, err := parseCardFilter(base, "Loja", filter)
		if err != nil || len(qs) != 1 {
			t.Fatal(filter, qs, err)
		}
		return qs[0]
	}
	if q := one(""); q.project != "Loja" || q.team != "" || len(q.ids) != 0 || len(q.fields) != 0 {
		t.Fatal(q)
	}
	q := one("https://dev.azure.com/acme/Tecnologia/_boards/board/t/Dev%20N3/Backlog%20items?System.State=New")
	if q.project != "Tecnologia" || q.team != "Dev N3" || q.backlog != "Backlog items" || len(q.fields) != 1 || q.fields[0].name != "System.State" || q.fields[0].values[0] != "New" {
		t.Fatal(q)
	}
	q = one("https://DEV.azure.com/Acme/Tecnologia/_backlogs/backlog/Dev%20N3/Features?System.State=New,Approved&Microsoft.VSTS.Common.Priority=1")
	if q.team != "Dev N3" || q.backlog != "Features" || len(q.fields) != 2 || q.fields[0].name != "Microsoft.VSTS.Common.Priority" || strings.Join(q.fields[1].values, "|") != "New|Approved" {
		t.Fatal(q)
	}
	if q = one("https://dev.azure.com/acme/Tecnologia/_workitems/edit/1695"); q.project != "Tecnologia" || len(q.ids) != 1 || q.ids[0] != 1695 {
		t.Fatal(q)
	}
	if q = one("https://dev.azure.com/acme/Tecnologia/_boards/board/t/Dev%20N3/Backlog%20items?workitem=1696"); len(q.ids) != 1 || q.ids[0] != 1696 {
		t.Fatal(q)
	}
	if q = one("#1695, 1696; 1700"); len(q.ids) != 3 || q.ids[2] != 1700 {
		t.Fatal(q)
	}
	if q = one("https://dev.azure.com/acme/Tecnologia/_queries/query/0f8fad5b-d9cb-469f-a165-70867728950e"); q.saved == "" {
		t.Fatal(q)
	}
	if q = one("https://dev.azure.com/acme/Tecnologia?System.Tags=cliente"); q.project != "Tecnologia" || len(q.fields) != 1 {
		t.Fatal(q)
	}
	if qs, err := parseCardFilter(base, "Loja", "1695\n\nhttps://dev.azure.com/acme/Tecnologia/_workitems/edit/1696\n"); err != nil || len(qs) != 2 {
		t.Fatal(qs, err)
	}
	for filter, why := range map[string]string{
		"https://evil.example/acme/Tecnologia/_boards/board/t/X":                   "organização cadastrada",
		"https://dev.azure.com/outra/Tecnologia/_boards/board/t/X":                 "organização cadastrada",
		"http://dev.azure.com/acme/Tecnologia":                                     "organização cadastrada",
		"https://user@dev.azure.com/acme/Tecnologia":                               "organização cadastrada",
		"https://dev.azure.com/acme":                                               "não diz o projeto",
		"https://dev.azure.com/acme/Tecnologia/_git/repo":                          "não reconhecido",
		"https://dev.azure.com/acme/Tecnologia/_queries/query/abc":                 "não reconhecido",
		"https://dev.azure.com/acme/Tecnologia?estado=New":                         "parâmetro de filtro não reconhecido",
		"https://dev.azure.com/acme/Tecnologia/_workitems/edit/5?System.State=New": "não se combina",
		"https://dev.azure.com/acme/Tecnologia/_workitems/edit/zero":               "número de card inválido",
		"https://dev.azure.com/acme/..%2F..%2Fx/_boards/board/t/X":                 "organização cadastrada",
		"cards novos": "não reconhecido",
	} {
		_, err := parseCardFilter(base, "Loja", filter)
		var refused *CardFilterError
		if !errors.As(err, &refused) || !strings.Contains(err.Error(), why) {
			t.Fatal(filter, err)
		}
	}
}

// fakeAzure answers the work item routes the listing uses and keeps what it was asked.
type fakeAzure struct {
	t      *testing.T
	wiql   []string
	paths  []string
	status int // when set, every request is refused with it
}

func (f *fakeAzure) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.paths = append(f.paths, r.Method+" "+r.URL.Path)
	if r.Header.Get("Authorization") != "Basic OnBhdC1kby1wcm9kdXRv" { // ":pat-do-produto"
		f.t.Error("authorization", r.Header.Get("Authorization"))
	}
	if f.status != 0 {
		w.WriteHeader(f.status)
		w.Write([]byte("<html>Sign in</html>"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch {
	case strings.HasSuffix(r.URL.Path, "/teamsettings/teamfieldvalues"):
		w.Write([]byte(`{"field":{"referenceName":"System.AreaPath"},"defaultValue":"Tecnologia\\N3","values":[{"value":"Tecnologia\\N3","includeChildren":true},{"value":"Tecnologia\\O'Neil","includeChildren":false}]}`))
	case strings.HasSuffix(r.URL.Path, "/work/backlogconfiguration"):
		w.Write([]byte(`{"portfolioBacklogs":[{"name":"Features","workItemTypes":[{"name":"Feature"}]}],"requirementBacklog":{"name":"Backlog items","workItemTypes":[{"name":"Product Backlog Item"}]},"taskBacklog":{"name":"Tasks","workItemTypes":[{"name":"Task"}]},"bugsBehavior":"asRequirements","bugWorkItems":{"name":"Bugs","workItemTypes":[{"name":"Bug"}]}}`))
	case strings.HasSuffix(r.URL.Path, "/wit/wiql"):
		var in struct {
			Query string `json:"query"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		f.wiql = append(f.wiql, in.Query)
		if r.URL.Query().Get("$top") != "201" {
			f.t.Error("top", r.URL.RawQuery)
		}
		if strings.Contains(in.Query, "'muitos'") {
			ids := make([]map[string]int, 201)
			for i := range ids {
				ids[i] = map[string]int{"id": 1000 + i}
			}
			json.NewEncoder(w).Encode(map[string]any{"workItems": ids})
			return
		}
		w.Write([]byte(`{"queryType":"flat","workItems":[{"id":1696},{"id":1695}]}`))
	case strings.Contains(r.URL.Path, "/wit/wiql/"):
		w.Write([]byte(`{"queryType":"oneHop","workItemRelations":[{"target":{"id":1695}},{"source":{"id":1695},"target":{"id":1700}}]}`))
	case strings.HasSuffix(r.URL.Path, "/_apis/wit/workitemsbatch"):
		var in struct {
			IDs    []int    `json:"ids"`
			Fields []string `json:"fields"`
			Policy string   `json:"errorPolicy"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		if in.Policy != "Omit" || len(in.IDs) > 200 {
			f.t.Error("batch", in)
		}
		value := []any{}
		for _, id := range in.IDs {
			if id == 404 {
				value = append(value, nil)
				continue
			}
			fields := map[string]any{"System.Id": id, "System.Title": " Card " + string(rune('A'+id%26)) + " ", "System.WorkItemType": "Bug", "System.State": "New", "System.TeamProject": "Tecnologia Um"}
			// The tags are one text; the listing asks for them by name, the full reading brings every field.
			if id == 1695 && (len(in.Fields) == 0 || core.Contains(in.Fields, "System.Tags")) {
				fields["System.Tags"] = "Fiscal; Cliente VIP;; "
			}
			if len(in.Fields) == 0 {
				fields["System.Description"] = `<div>Total <b>errado</b> no pedido.<br>Veja <a href="https://exemplo.test/doc">a regra</a>.</div><ul><li>um</li><li>dois &amp; tr&ecirc;s</li></ul><img src="x.png">`
				fields["Microsoft.VSTS.TCM.ReproSteps"] = "<p>Abrir o pedido</p><p>Somar</p>"
				fields["Microsoft.VSTS.Common.AcceptanceCriteria"] = "<div>O total bate com os itens.</div>"
				fields["System.AssignedTo"] = map[string]any{"displayName": "Ana"}
				fields["Custom.Alcance"] = 80
				fields["Custom.Cluster_de_cliente"] = " <b>Medium</b> "
				fields["Custom.Urgente"] = true
				fields["Custom.Vazio"] = "<div> </div>"
			}
			value = append(value, map[string]any{"id": id, "rev": 7, "fields": fields})
		}
		json.NewEncoder(w).Encode(map[string]any{"count": len(value), "value": value})
	default:
		f.t.Error("unexpected", r.Method, r.URL.String())
		w.WriteHeader(404)
	}
}

func cardFixture(t *testing.T) (*Client, *fakeAzure, core.Product) {
	azure := &fakeAzure{t: t}
	server := httptest.NewServer(azure)
	t.Cleanup(server.Close)
	return New(), azure, core.Product{Provider: "azure", ForgeURL: server.URL + "/acme", Repository: "Loja/api"}
}

// The board of a team becomes one query: the areas of the team, the work item types of the
// backlog level (bugs included when the team works them there) and the fields of the address.
func TestCardsOfABoard(t *testing.T) {
	c, azure, p := cardFixture(t)
	list, err := c.Cards(context.Background(), p, "pat-do-produto", p.ForgeURL+"/Tecnologia%20Um/_boards/board/t/Dev%20N3/Backlog%20items?System.State=New")
	if err != nil || len(list.Cards) != 2 || list.Truncated {
		t.Fatal(list, err)
	}
	first := list.Cards[0]
	if first.ID != 1696 || first.Title != "Card G" || first.Type != "Bug" || first.State != "New" || first.Project != "Tecnologia Um" || first.URL != p.ForgeURL+"/Tecnologia%20Um/_workitems/edit/1696" || first.Description != "" {
		t.Fatalf("%+v", first)
	}
	want := `SELECT [System.Id] FROM WorkItems WHERE [System.TeamProject] = @project AND ([System.AreaPath] UNDER 'Tecnologia\N3' OR [System.AreaPath] = 'Tecnologia\O''Neil') AND [System.WorkItemType] IN ('Product Backlog Item', 'Bug') AND [System.State] IN ('New') ORDER BY [System.ChangedDate] DESC`
	if len(azure.wiql) != 1 || azure.wiql[0] != want {
		t.Fatal(azure.wiql)
	}
	if got := strings.Join(azure.paths, "\n"); got != "GET /acme/Tecnologia Um/Dev N3/_apis/work/teamsettings/teamfieldvalues\nGET /acme/Tecnologia Um/Dev N3/_apis/work/backlogconfiguration\nPOST /acme/Tecnologia Um/_apis/wit/wiql\nPOST /acme/_apis/wit/workitemsbatch" {
		t.Fatal(got)
	}
	// A level the team does not have is a filter to fix, with the levels it has.
	_, err = c.Cards(context.Background(), p, "pat-do-produto", p.ForgeURL+"/Tecnologia/_boards/board/t/Dev%20N3/Epics")
	var refused *CardFilterError
	if !errors.As(err, &refused) || !strings.Contains(err.Error(), "Backlog items, Tasks, Features") {
		t.Fatal(err)
	}
}

// Without a filter: every card of the project of the product, the most recent ones up to the
// limit. Several lines add up without repeating a card; a card that does not exist is left out.
func TestCardsWithoutFilterLimitAndUnion(t *testing.T) {
	c, azure, p := cardFixture(t)
	list, err := c.Cards(context.Background(), p, "pat-do-produto", "")
	if err != nil || len(list.Cards) != 2 || azure.wiql[0] != "SELECT [System.Id] FROM WorkItems WHERE [System.TeamProject] = @project ORDER BY [System.ChangedDate] DESC" || azure.paths[0] != "POST /acme/Loja/_apis/wit/wiql" {
		t.Fatal(list, err, azure.wiql, azure.paths)
	}
	list, err = c.Cards(context.Background(), p, "pat-do-produto", p.ForgeURL+"/Loja?System.Tags=muitos")
	if err != nil || len(list.Cards) != CardLimit || !list.Truncated {
		t.Fatal(len(list.Cards), list.Truncated, err)
	}
	list, err = c.Cards(context.Background(), p, "pat-do-produto", "1695 404\n"+p.ForgeURL+"/Loja/_queries/query/0f8fad5b-d9cb-469f-a165-70867728950e\n"+p.ForgeURL+"/Loja/_workitems/edit/1701")
	if err != nil || len(list.Cards) != 3 || list.Cards[0].ID != 1695 || list.Cards[1].ID != 1700 || list.Cards[2].ID != 1701 {
		t.Fatal(list, err)
	}
	if _, err = c.Cards(context.Background(), core.Product{Provider: "github", Repository: "org/repo"}, "x", ""); !errors.Is(err, ErrCardsUnsupported) {
		t.Fatal(err)
	}
}

// The texts of a card reach the request as plain text; a token the provider does not accept
// (sign-in page or refusal) is said as such, with what to check.
func TestCardDetailsAndRefusedToken(t *testing.T) {
	c, azure, p := cardFixture(t)
	cards, err := c.CardDetails(context.Background(), p, "pat-do-produto", []int{1695, 404})
	if err != nil || len(cards) != 1 {
		t.Fatal(cards, err)
	}
	card := cards[1695]
	if card.Description != "Total errado no pedido.\nVeja a regra (https://exemplo.test/doc).\n\n- um\n- dois & três\n[imagem]\n\nPassos para reproduzir:\nAbrir o pedido\n\nSomar" || card.Acceptance != "O total bate com os itens." {
		t.Fatalf("%q %q", card.Description, card.Acceptance)
	}
	if _, err = c.CardDetails(context.Background(), p, "pat-do-produto", make([]int, CardImportLimit+1)); err == nil {
		t.Fatal("limit")
	}
	for _, status := range []int{203, 401} {
		azure.status = status
		if _, err = c.Cards(context.Background(), p, "pat-do-produto", ""); err == nil || !strings.Contains(err.Error(), "não aceitou o token do produto") || strings.Contains(err.Error(), "pat-do-produto") {
			t.Fatal(status, err)
		}
	}
	azure.status = 302
	if _, err = c.Cards(context.Background(), p, "pat-do-produto", ""); err == nil {
		t.Fatal("redirect followed")
	}
}

func TestPlainText(t *testing.T) {
	for in, want := range map[string]string{
		"  texto simples com a < b & c  ":                                                                       "texto simples com a < b & c",
		"# Markdown\n\n- item <sem tag>":                                                                        "# Markdown\n\n- item <sem tag>",
		"<div>um</div><div><br></div><div>dois&nbsp;tr&ecirc;s</div>":                                           "um\n\ndois três",
		"<p>a</p><script>alert(1)</script><style>p{}</style><p>b</p>":                                           "a\n\nb",
		"<p>x <a href=\"https://a.test/b\">https://a.test/b</a> <a href='#'>@Ana</a></p><!-- c --><p>1 < 2</p>": "x https://a.test/b @Ana\n\n1 < 2",
		"<table><tr><td>a</td><td>b</td></tr><tr><td>c</td></tr></table>":                                       "a b\n\nc",
	} {
		if got := plainText(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

// The triage reads, with the card, its revision and the fields its criteria name: numbers, texts
// (without the HTML) and flags, as text; an empty field, a field that is not a value and one the
// card does not have are left out. Without names, no field is copied.
func TestCardDetailsWithFieldsAndRevision(t *testing.T) {
	c, _, p := cardFixture(t)
	cards, err := c.CardDetails(context.Background(), p, "pat-do-produto", []int{1695}, "Custom.Alcance", "Custom.Cluster_de_cliente", "Custom.Urgente", "Custom.Vazio", "Custom.NaoExiste", "System.AssignedTo")
	if err != nil {
		t.Fatal(err)
	}
	card := cards[1695]
	if card.Rev != 7 || len(card.Fields) != 3 || card.Fields["Custom.Alcance"] != "80" || card.Fields["Custom.Cluster_de_cliente"] != "Medium" || card.Fields["Custom.Urgente"] != "true" {
		t.Fatal(card.Rev, card.Fields)
	}
	if cards, err = c.CardDetails(context.Background(), p, "pat-do-produto", []int{1695}); err != nil || cards[1695].Fields != nil || cards[1695].Rev != 7 {
		t.Fatal(cards, err)
	}
	// The list of a board has the revision too: it is how a changed card is noticed.
	list, err := c.Cards(context.Background(), p, "pat-do-produto", "")
	if err != nil || len(list.Cards) == 0 || list.Cards[0].Rev != 7 {
		t.Fatal(list, err)
	}
}

// The tags of a card come in the listing and in the full reading, one by one, in the order the
// provider gives them; a card without tags has none.
func TestCardTags(t *testing.T) {
	c, _, p := cardFixture(t)
	want := []string{"Fiscal", "Cliente VIP"}
	list, err := c.Cards(context.Background(), p, "pat-do-produto", "")
	if err != nil || len(list.Cards) != 2 {
		t.Fatal(list, err)
	}
	for _, card := range list.Cards {
		if card.ID == 1695 && !slices.Equal(card.Tags, want) || card.ID != 1695 && card.Tags != nil {
			t.Fatal(card.ID, card.Tags)
		}
	}
	cards, err := c.CardDetails(context.Background(), p, "pat-do-produto", []int{1695, 1696})
	if err != nil || !slices.Equal(cards[1695].Tags, want) || cards[1696].Tags != nil {
		t.Fatal(cards[1695].Tags, cards[1696].Tags, err)
	}
	for raw, tags := range map[string][]string{"": nil, " ; ": nil, "Um": {"Um"}, "Um;Dois ; Três e meio": {"Um", "Dois", "Três e meio"}} {
		if got := cardTags(raw); !slices.Equal(got, tags) || (tags == nil) != (got == nil) {
			t.Fatalf("%q gave %q", raw, got)
		}
	}
}

// The address of the board of a triage is checked when the product is saved, without the network.
func TestCheckCardFilter(t *testing.T) {
	p := core.Product{Provider: "azure", ForgeURL: "https://dev.azure.com/acme", Repository: "Loja/api"}
	if err := CheckCardFilter(p, "https://dev.azure.com/acme/Loja/_boards/board/t/Produto/Backlog%20items?System.State=New"); err != nil {
		t.Fatal(err)
	}
	var refused *CardFilterError
	if err := CheckCardFilter(p, "https://dev.azure.com/outra/Loja"); !errors.As(err, &refused) {
		t.Fatal(err)
	}
	if err := CheckCardFilter(core.Product{Provider: "github"}, ""); err == nil {
		t.Fatal("github has no board")
	}
}

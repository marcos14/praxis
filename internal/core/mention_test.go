package core

import (
	"errors"
	"strings"
	"testing"
)

func TestExtractMentions(t *testing.T) {
	for text, want := range map[string]string{
		"Ver @erp e @api.":                         "erp,api",
		"(@erp), @erp; @ERP!":                      "erp",
		"Regra do @erp-web.":                       "erp-web",
		"Regra do @erp-web-":                       "erp-web",
		"@erp no começo, @erp-web\nna linha":       "erp,erp-web",
		"escreva para maria@erp.com ou maria@erp":  "",
		"domínio @erp.com.br não é menção":         "",
		"@erp_x, @erpé, x/@erp, @@erp, a.@erp":     "",
		"lista: @erp:regra, \"@api\" e `@chat`":    "erp,api,chat",
		"@ sozinho, @- e @--":                      "",
		"@" + strings.Repeat("a", MaxSlug+1) + " ": "",
	} {
		if got := strings.Join(ExtractMentions(text), ","); got != want {
			t.Fatalf("%q: %q, want %q", text, got, want)
		}
	}
	if got := strings.Join(ExtractMentions("título @api", "descrição @erp e @api", "critério @chat"), ","); got != "api,erp,chat" {
		t.Fatal(got)
	}
}

func mentionProducts() (Product, []Product) {
	web := Product{ID: "web", Name: "ERP Web", Slug: "erp-web", Sources: []Source{{ProductID: "erp", Purpose: "x", Mode: SourceAlways}, {ProductID: "api", Purpose: "y", Mode: SourceOnDemand}}}
	return web, []Product{web, {ID: "erp", Name: "ERP Desktop", Slug: "erp"}, {ID: "api", Name: "Backend", Slug: "api"}, {ID: "chat", Name: "Chat", Slug: "chat"}}
}

func TestResolveMentions(t *testing.T) {
	web, products := mentionProducts()
	got, err := ResolveMentions(web, []string{"@API"}, nil, products, "Corrigir", "ver @erp e @Api, falar com joao@empresa.com e @fulano", "")
	if err != nil {
		t.Fatal(err)
	}
	// Order of the sources of the product; each once; the slug as written, lowercase.
	if len(got) != 2 || got[0] != (SourceMention{ProductID: "erp", Slug: "erp"}) || got[1] != (SourceMention{ProductID: "api", Slug: "api"}) {
		t.Fatal(got)
	}
	// The product itself in the text is not a mention.
	if got, err := ResolveMentions(web, nil, nil, products, "Tela do @erp-web"); err != nil || got != nil {
		t.Fatal(got, err)
	}
	for name, c := range map[string]struct {
		explicit []string
		text     string
		want     string
	}{
		"fora da lista no texto":   {nil, "ver @chat", "@chat (Chat), que não é fonte de consulta do produto ERP Web; as fontes dele são @erp, @api"},
		"fora da lista no campo":   {[]string{"chat"}, "", "não é fonte de consulta"},
		"inexistente no campo":     {[]string{"nada"}, "", "@nada não é o identificador curto de nenhum produto cadastrado"},
		"próprio produto no campo": {[]string{"erp-web"}, "", "próprio produto"},
	} {
		_, err := ResolveMentions(web, c.explicit, nil, products, c.text)
		var refused *MentionError
		if !errors.As(err, &refused) || !strings.Contains(err.Error(), c.want) {
			t.Fatal(name, err)
		}
	}
	none := web
	none.Sources = nil
	if _, err := ResolveMentions(none, nil, nil, products, "@erp"); err == nil || !strings.Contains(err.Error(), "ele não tem fontes de consulta") {
		t.Fatal(err)
	}
}

// A source renamed after the mention is still the same product: the text keeps the old slug and
// the previous mention translates it while no other product takes the slug.
func TestResolveMentionsAfterRename(t *testing.T) {
	web, products := mentionProducts()
	previous, err := ResolveMentions(web, nil, nil, products, "ver @api")
	if err != nil || len(previous) != 1 {
		t.Fatal(previous, err)
	}
	products[2].Slug = "backend"
	got, err := ResolveMentions(web, nil, previous, products, "ver @api")
	if err != nil || len(got) != 1 || got[0].ProductID != "api" || got[0].Slug != "api" {
		t.Fatal(got, err)
	}
	// Without the previous mention, the old slug is just a word.
	if got, err := ResolveMentions(web, nil, nil, products, "ver @api"); err != nil || got != nil {
		t.Fatal(got, err)
	}
	// Another product took the old slug: the current registration wins.
	products[3].Slug = "api"
	if _, err := ResolveMentions(web, nil, previous, products, "ver @api"); err == nil || !strings.Contains(err.Error(), "Chat") {
		t.Fatal(err)
	}
}

func TestSameMentionsAndList(t *testing.T) {
	a := []SourceMention{{ProductID: "erp", Slug: "erp"}, {ProductID: "api", Slug: "api"}}
	b := []SourceMention{{ProductID: "api", Slug: "backend"}, {ProductID: "erp", Slug: "erp"}}
	if !SameMentions(a, b) || SameMentions(a, a[:1]) || SameMentions(a, []SourceMention{{ProductID: "erp"}, {ProductID: "chat"}}) {
		t.Fatal("same mentions")
	}
	if MentionList(a) != "@erp, @api" || MentionList(nil) != "nenhuma" {
		t.Fatal(MentionList(a))
	}
}

func TestUndeliveredSources(t *testing.T) {
	web, _ := mentionProducts()
	d := Demand{Product: web, Sources: []DemandSource{{ProductID: "erp"}}}
	if got := UndeliveredSources(d); len(got) != 1 || got[0].ProductID != "api" {
		t.Fatal(got)
	}
	d.Sources = append(d.Sources, DemandSource{ProductID: "api"})
	if got := UndeliveredSources(d); got != nil {
		t.Fatal(got)
	}
}

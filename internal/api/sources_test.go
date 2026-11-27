package api

import (
	"encoding/json"
	"github.com/marcos14/praxis/internal/core"
	"strings"
	"testing"
)

// Slug, reference-only products and sources go in and out through the product routes: the slug
// is generated from the name when empty, kept on edits, unique and editable; a reference-only
// product needs no checks and receives no demand; sources point to other registered products.
func TestProductSlugReferenceOnlyAndSources(t *testing.T) {
	ts, _ := apiFixture(t)
	save := func(method, path string, fields map[string]any) (int, core.Product, string) {
		t.Helper()
		code, out := req(t, ts, method, path, "admin", productWith(t, fields), nil)
		var p core.Product
		json.Unmarshal([]byte(out), &p)
		return code, p, out
	}
	code, erp, out := save("POST", "/products", map[string]any{"name": "ERP Desktop", "reference_only": true, "checks": []any{}})
	if code != 200 || erp.Slug != "erp-desktop" || !erp.ReferenceOnly || len(erp.Checks) != 0 {
		t.Fatal(code, out)
	}
	_, twin, _ := save("POST", "/products", map[string]any{"name": "ERP Desktop"})
	if twin.Slug != "erp-desktop-2" {
		t.Fatal(twin.Slug)
	}
	// Editing keeps the slug when it comes empty; a taken one is refused; a free one is accepted.
	if code, p, out := save("PUT", "/products/"+twin.ID, map[string]any{"name": "Outro nome"}); code != 200 || p.Slug != "erp-desktop-2" {
		t.Fatal(code, out)
	}
	if code, _, out := save("PUT", "/products/"+twin.ID, map[string]any{"slug": "erp-desktop"}); code != 400 || !strings.Contains(out, "já é usado") {
		t.Fatal(code, out)
	}
	if code, _, out := save("PUT", "/products/"+twin.ID, map[string]any{"slug": "Com Espaço"}); code != 400 || !strings.Contains(out, "slug") {
		t.Fatal(code, out)
	}
	if code, p, out := save("PUT", "/products/"+twin.ID, map[string]any{"slug": "outro"}); code != 200 || p.Slug != "outro" {
		t.Fatal(code, out)
	}
	code, web, out := save("POST", "/products", map[string]any{"name": "ERP Web", "slug": "web",
		"sources": []any{map[string]any{"product_id": erp.ID, "purpose": "Regras de impostos", "paths": []string{"src/**"}, "branch": "develop"}}})
	if code != 200 || web.Slug != "web" || len(web.Sources) != 1 || web.Sources[0].Branch != "develop" {
		t.Fatal(code, out)
	}
	for name, fields := range map[string]map[string]any{
		"produto inexistente": {"sources": []any{map[string]any{"product_id": "nao-existe", "purpose": "x"}}},
		"branch":              {"sources": []any{map[string]any{"product_id": erp.ID, "purpose": "x", "branch": "a..b"}}},
	} {
		if code, _, out := save("POST", "/products", fields); code != 400 {
			t.Fatal(name, code, out)
		}
	}
	// A Windows product registers sources too (decision 31, phase 3): the VM receives a copy.
	if code, win, out := save("POST", "/products", map[string]any{"name": "ERP Delphi", "platform": "windows", "vm_image": "win11",
		"sources": []any{map[string]any{"product_id": erp.ID, "purpose": "Regras", "mode": "on_demand"}}}); code != 200 || len(win.Sources) != 1 || win.Sources[0].Mode != core.SourceOnDemand {
		t.Fatal(code, out)
	}
	// A product cannot be its own source.
	if code, _, out := save("PUT", "/products/"+web.ID, map[string]any{"slug": "web", "sources": []any{map[string]any{"product_id": web.ID, "purpose": "x"}}}); code != 400 || !strings.Contains(out, "dele mesmo") {
		t.Fatal(code, out)
	}
	// The business view lists the slug and the reference-only flag, never the technical fields.
	if code, out := req(t, ts, "GET", "/products", "requester", "", nil); code != 200 || !strings.Contains(out, `"slug":"erp-desktop"`) || !strings.Contains(out, `"reference_only":true`) || strings.Contains(out, "repo_url") {
		t.Fatal(code, out)
	}
	// A reference-only product receives no demand.
	payload := core.JSON(map[string]string{"product_id": erp.ID, "kind": "bug", "ref": core.ID(), "title": "T", "description": "D"})
	if code, out := req(t, ts, "POST", "/demands", "requester", payload, nil); code != 400 || !strings.Contains(out, "só de referência") {
		t.Fatal(code, out)
	}
	payload = core.JSON(map[string]string{"product_id": web.ID, "kind": "bug", "ref": core.ID(), "title": "T", "description": "D"})
	var d core.Demand
	code, out = req(t, ts, "POST", "/demands", "requester", payload, nil)
	if json.Unmarshal([]byte(out), &d); code != 201 || len(d.Product.Sources) != 1 || len(d.Sources) != 0 {
		t.Fatal(code, out)
	}
	// Refreshing is refused while the demand is in the backlog.
	if code, out := req(t, ts, "POST", "/demands/"+d.ID+"/sources", "admin", "", nil); code != 409 || !strings.Contains(out, "ainda não foram resolvidas") {
		t.Fatal(code, out)
	}
}

// Phase 4: the use and the path of a source go in and out of the registration, normalized; a
// source of compilation "on demand", without a path, at a folder of the platform or at the folder
// of another one is refused with the reason; the summary list says the use, never the path.
func TestBuildSourcesInTheRegistration(t *testing.T) {
	ts, _ := apiFixture(t)
	code, out := req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"name": "Componentes", "slug": "lib", "reference_only": true, "checks": []any{}}), nil)
	var lib core.Product
	if json.Unmarshal([]byte(out), &lib); code != 200 {
		t.Fatal(code, out)
	}
	code, out = req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"name": "Gestão", "platform": "windows", "vm_image": "win11", "sources": []any{map[string]any{"product_id": lib.ID, "purpose": "Componentes", "use": "build", "path": `..\Componentes\`}}}), nil)
	var p core.Product
	if json.Unmarshal([]byte(out), &p); code != 200 || len(p.Sources) != 1 || !p.Sources[0].Build() || p.Sources[0].Path != "../Componentes" || p.Sources[0].Mode != core.SourceAlways {
		t.Fatal(code, out)
	}
	for why, src := range map[string]map[string]any{
		"sempre entregue":                      {"product_id": lib.ID, "purpose": "x", "use": "build", "path": "../comum", "mode": "on_demand"},
		"informe o caminho":                    {"product_id": lib.ID, "purpose": "x", "use": "build"},
		"da plataforma":                        {"product_id": lib.ID, "purpose": "x", "use": "build", "path": "../fontes"},
		"só um nível":                          {"product_id": lib.ID, "purpose": "x", "use": "build", "path": "../../comum"},
		"só vale para uma fonte de compilação": {"product_id": lib.ID, "purpose": "x", "path": "../comum"},
		"uso inválido":                         {"product_id": lib.ID, "purpose": "x", "use": "talvez"},
	} {
		code, out := req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"name": "Y", "sources": []any{src}}), nil)
		if code != 400 || !strings.Contains(out, why) {
			t.Fatal(why, code, out)
		}
	}
	code, out = req(t, ts, "GET", "/products", "requester", "", nil)
	if code != 200 || !strings.Contains(out, `"use":"build"`) || strings.Contains(out, "../Componentes") {
		t.Fatal(code, out)
	}
}

// Phase 2: the mode of each source goes in and out of the registration and reaches the summary
// list with slug and name (never the repository); the request mentions sources with @slug in the
// text or in the structured field; a mention outside the list of the product is refused with the
// slug in the message; the mentions are edited only in the backlog; the inclusion route is
// demands.operate and refused in the backlog.
func TestMentionsAndModes(t *testing.T) {
	ts, s := apiFixture(t)
	save := func(fields map[string]any) core.Product {
		t.Helper()
		code, out := req(t, ts, "POST", "/products", "admin", productWith(t, fields), nil)
		var p core.Product
		if json.Unmarshal([]byte(out), &p); code != 200 {
			t.Fatal(code, out)
		}
		return p
	}
	erp := save(map[string]any{"name": "ERP Desktop", "slug": "erp", "reference_only": true, "checks": []any{}})
	api := save(map[string]any{"name": "Backend", "slug": "api", "reference_only": true, "checks": []any{}})
	save(map[string]any{"name": "Chat", "slug": "chat"})
	if code, out := req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"name": "X", "sources": []any{map[string]any{"product_id": erp.ID, "purpose": "x", "mode": "talvez"}}}), nil); code != 400 || !strings.Contains(out, "modo inválido") {
		t.Fatal(code, out)
	}
	web := save(map[string]any{"name": "ERP Web", "slug": "web", "sources": []any{
		map[string]any{"product_id": erp.ID, "purpose": "Regras"},
		map[string]any{"product_id": api.ID, "purpose": "Webhooks", "mode": "on_demand"},
	}})
	if web.Sources[0].Mode != core.SourceAlways || web.Sources[1].Mode != core.SourceOnDemand {
		t.Fatal(web.Sources)
	}
	code, out := req(t, ts, "GET", "/products", "requester", "", nil)
	if code != 200 || !strings.Contains(out, `{"mode":"on_demand","name":"Backend","product_id":"`+api.ID+`","slug":"api","use":"consult"}`) || !strings.Contains(out, `"mode":"always","name":"ERP Desktop"`) || strings.Contains(out, "repo_url") || strings.Contains(out, "purpose") || strings.Contains(out, "example.com") {
		t.Fatal(code, out)
	}

	create := func(fields map[string]any) (int, core.Demand, string) {
		t.Helper()
		body := map[string]any{"product_id": web.ID, "kind": "bug", "ref": core.ID(), "title": "Imposto errado", "description": "D"}
		for k, v := range fields {
			body[k] = v
		}
		code, out := req(t, ts, "POST", "/demands", "requester", core.JSON(body), nil)
		var d core.Demand
		json.Unmarshal([]byte(out), &d)
		return code, d, out
	}
	// Text and structured field together; an e-mail and an unknown @word are not mentions.
	code, d, out := create(map[string]any{"description": "Ver regra no @ERP. Dúvidas: ana@empresa.com, @fulano.", "mentions": []string{"@api"}})
	if code != 201 || len(d.Mentions) != 2 || d.Mentions[0] != (core.SourceMention{ProductID: erp.ID, Slug: "erp"}) || d.Mentions[1] != (core.SourceMention{ProductID: api.ID, Slug: "api"}) {
		t.Fatal(code, out)
	}
	events, _ := s.Events(d.ID, 0)
	if !strings.Contains(events[0].Message, "mencionando as fontes de consulta @erp, @api") {
		t.Fatal(events[0])
	}
	for name, c := range map[string]struct {
		fields map[string]any
		want   string
	}{
		"fora da lista no texto": {map[string]any{"acceptance": "Igual ao @chat"}, "@chat (Chat), que não é fonte de consulta do produto ERP Web"},
		"fora da lista no campo": {map[string]any{"mentions": []string{"chat"}}, "não é fonte de consulta"},
		"inexistente no campo":   {map[string]any{"mentions": []string{"nada"}}, "@nada não é o identificador curto de nenhum produto cadastrado"},
		"no título":              {map[string]any{"title": "Ver @chat"}, "@chat"},
	} {
		if code, _, out := create(c.fields); code != 400 || !strings.Contains(out, c.want) {
			t.Fatal(name, code, out)
		}
	}

	// Edit in the backlog: without the field, the structured mention stays; the text adds and
	// removes; an empty field drops the structured ones; a mention outside the list is refused.
	edit := func(fields map[string]any) (int, core.Demand, string) {
		t.Helper()
		body := map[string]any{"kind": "bug", "title": "Imposto errado", "description": "Sem menção."}
		for k, v := range fields {
			body[k] = v
		}
		code, out := req(t, ts, "PUT", "/demands/"+d.ID, "requester", core.JSON(body), nil)
		var got core.Demand
		json.Unmarshal([]byte(out), &got)
		return code, got, out
	}
	if code, got, out := edit(nil); code != 200 || len(got.Mentions) != 1 || got.Mentions[0].ProductID != api.ID {
		t.Fatal(code, out)
	}
	events, _ = s.Events(d.ID, 0)
	if last := events[len(events)-1]; !strings.Contains(last.Message, "fontes mencionadas (@api)") {
		t.Fatal(last)
	}
	if code, got, out := edit(map[string]any{"mentions": []string{}}); code != 200 || got.Mentions != nil {
		t.Fatal(code, out)
	}
	if code, _, out := edit(map[string]any{"description": "Ver @chat"}); code != 400 || !strings.Contains(out, "@chat") {
		t.Fatal(code, out)
	}
	// The source mentioned is renamed: the text keeps the old slug and still points to it.
	if code, _, out := edit(map[string]any{"description": "Ver @api"}); code != 200 {
		t.Fatal(code, out)
	}
	api.Slug = "backend"
	if code, out := req(t, ts, "PUT", "/products/"+api.ID, "admin", productWith(t, map[string]any{"name": "Backend", "slug": "backend", "reference_only": true, "checks": []any{}}), nil); code != 200 {
		t.Fatal(code, out)
	}
	if code, got, out := edit(map[string]any{"description": "Ver @api de novo"}); code != 200 || len(got.Mentions) != 1 || got.Mentions[0].ProductID != api.ID {
		t.Fatal(code, out)
	}
	// Including: demands.operate; a product by slug; refused while the sources were not resolved.
	if code, out := req(t, ts, "POST", "/demands/"+d.ID+"/sources/include", "viewer", `{"slug":"backend"}`, nil); code != 403 {
		t.Fatal(code, out)
	}
	if code, out := req(t, ts, "POST", "/demands/"+d.ID+"/sources/include", "admin", `{}`, nil); code != 400 || !strings.Contains(out, "product_id ou slug") {
		t.Fatal(code, out)
	}
	if code, out := req(t, ts, "POST", "/demands/"+d.ID+"/sources/include", "admin", `{"slug":"nada"}`, nil); code != 400 || !strings.Contains(out, "@nada") {
		t.Fatal(code, out)
	}
	if code, out := req(t, ts, "POST", "/demands/"+d.ID+"/sources/include", "admin", `{"slug":"@chat"}`, nil); code != 409 || !strings.Contains(out, "ainda não foram resolvidas") {
		t.Fatal(code, out)
	}
	// After the start the request, mentions included, does not change.
	var stored core.Demand
	s.Get("demand", d.ID, &stored)
	stored.StartedAt, stored.Workspace = core.Now(), "w"
	s.Put("demand", d.ID, stored)
	if code, _, out := edit(map[string]any{"mentions": []string{"erp"}}); code != 409 {
		t.Fatal(code, out)
	}

	// After the start: not a source of the product, already delivered (mentioned).
	if code, out := req(t, ts, "POST", "/demands/"+d.ID+"/sources/include", "admin", `{"slug":"chat"}`, nil); code != 409 || !strings.Contains(out, "não é fonte de consulta") {
		t.Fatal(code, out)
	}
	if code, out := req(t, ts, "POST", "/demands/"+d.ID+"/sources/include", "admin", `{"product_id":"`+api.ID+`"}`, nil); code != 409 || !strings.Contains(out, "já recebe") {
		t.Fatal(code, out)
	}
}

// The board offers "incluir fonte" after the backlog, with no stage running, while an "on
// demand" source of the product is not delivered.
func TestBoardOffersSourceInclusion(t *testing.T) {
	product := core.Product{Sources: []core.Source{{ProductID: "erp", Mode: core.SourceAlways}, {ProductID: "api", Mode: core.SourceOnDemand}}}
	d := core.Demand{Status: "queued", Stage: core.Testing, Workspace: "w", StartedAt: "t", Product: product, Sources: []core.DemandSource{{ProductID: "erp", Slug: "erp"}}}
	if !core.Contains(actions(d, false), "include_source") || core.Contains(actions(d, true), "include_source") {
		t.Fatal(actions(d, false))
	}
	delivered := d
	delivered.Sources = append(delivered.Sources, core.DemandSource{ProductID: "api", Slug: "api"})
	backlog := d
	backlog.StartedAt, backlog.Workspace, backlog.Stage, backlog.Sources = "", "", core.Analysis, nil
	for _, other := range []core.Demand{delivered, backlog} {
		if core.Contains(actions(other, false), "include_source") {
			t.Fatal(other)
		}
	}
}

// The board offers "atualizar fontes" only after the backlog, with no stage running.
func TestBoardOffersSourceRefresh(t *testing.T) {
	d := core.Demand{Status: "queued", Stage: core.Testing, Workspace: "w", StartedAt: "t", Sources: []core.DemandSource{{Slug: "erp"}}}
	if !core.Contains(actions(d, false), "sources") || core.Contains(actions(d, true), "sources") {
		t.Fatal(actions(d, false))
	}
	for _, other := range []core.Demand{
		{Status: "queued", Stage: core.Analysis, Sources: d.Sources},
		{Status: "pr_open", Workspace: "w", Sources: d.Sources},
		{Status: "queued", Stage: core.Testing, Workspace: "w", StartedAt: "t"},
	} {
		if core.Contains(actions(other, false), "sources") {
			t.Fatal(other)
		}
	}
}

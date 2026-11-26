package engine

import (
	"context"
	"errors"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Phase 2 of decision 31: the demand receives the "always" sources and the "on demand" ones the
// request mentions, chosen by product ID (a slug renamed between the creation and the start
// changes nothing); the others appear in the prompt by name only. A human includes one later:
// only it is resolved, the others keep their commits, the acceptances are invalidated, a demand
// stopped by a failure resumes, and a later refresh keeps it.
func TestMentionedSourcesAndInclusion(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	rec := &recordingRunner{fakeRunner: f}
	e.Runner = rec
	ctx := context.Background()
	erp, commitERP := sourceProduct(t, e)
	api, _ := namedSourceProduct(t, e, "Backend", "api")
	chat, _ := namedSourceProduct(t, e, "Chat", "chat")
	d.Product.Sources = []core.Source{
		{ProductID: erp.ID, Purpose: "Regras de impostos", Mode: core.SourceAlways},
		{ProductID: api.ID, Purpose: "Contrato dos webhooks", Mode: core.SourceOnDemand},
		{ProductID: chat.ID, Purpose: "Mensagens ao cliente", Mode: core.SourceOnDemand},
	}
	d.Mentions = []core.SourceMention{{ProductID: api.ID, Slug: "api"}}
	e.Store.Put("demand", d.ID, d)
	if got := wantedSources(*d); len(got) != 2 || got[0].ProductID != erp.ID || got[1].ProductID != api.ID {
		t.Fatal(got)
	}
	// Including is refused in the backlog: the request mentions sources there.
	if _, err := e.IncludeSource(ctx, d.ID, chat.ID, "Ana"); err == nil || !strings.Contains(err.Error(), "ainda não foram resolvidas") {
		t.Fatal(err)
	}

	// The mentioned source is renamed before the demand starts: still delivered, with its new slug.
	api.Slug = "backend"
	e.Store.Put("product", api.ID, api)
	if err := e.Step(ctx, d, a); err != nil {
		t.Fatal(err)
	}
	if len(d.Sources) != 2 || d.Sources[0].Slug != "erp" || d.Sources[1].Slug != "backend" || d.Sources[1].ProductID != api.ID {
		t.Fatal(d.Sources)
	}
	req := rec.requests[0]
	if len(req.Sources) != 2 {
		t.Fatal(req.Sources)
	}
	for _, want := range []string{"/fontes/erp,", "/fontes/backend,", "Indicada pelo solicitante no pedido (como @api).", "NÃO disponíveis nesta demanda", "- chat (Chat). Finalidade: Mensagens ao cliente", "verdict=blocked e diga no resumo qual fonte"} {
		if !strings.Contains(req.Prompt, want) {
			t.Fatalf("prompt misses %q:\n%s", want, req.Prompt)
		}
	}
	if strings.Contains(req.Prompt, "/fontes/chat") {
		t.Fatal("undelivered source mounted")
	}
	// The undelivered source is neither frozen nor extracted.
	if entries, _ := os.ReadDir(filepath.Join(e.Root, gitops.SourcesDir)); len(entries) != 2 {
		t.Fatal("copies", entries)
	}

	for d.Stage != core.Publish {
		if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(d.Stage, err)
		}
		e.Store.Put("demand", d.ID, d)
	}
	if d.TestedSHA == "" || d.ReviewedSHA == "" {
		t.Fatal("not reviewed")
	}
	frozen := map[string]string{}
	for _, s := range d.Sources {
		frozen[s.ProductID] = s.Commit
	}

	// Refusals: a stage running, a product that is not a source, a source already delivered.
	e.active[d.ID] = active{}
	if _, err := e.IncludeSource(ctx, d.ID, chat.ID, "Ana"); err == nil || !strings.Contains(err.Error(), "em execução") {
		t.Fatal(err)
	}
	delete(e.active, d.ID)
	if _, err := e.IncludeSource(ctx, d.ID, "outro", "Ana"); !errors.Is(err, ErrSourceNotListed) {
		t.Fatal(err)
	}
	for _, id := range []string{erp.ID, api.ID} {
		if _, err := e.IncludeSource(ctx, d.ID, id, "Ana"); !errors.Is(err, ErrSourceDelivered) {
			t.Fatal(err)
		}
	}

	// The demand stopped by a failure in publication: including resumes it, back to testing.
	d.Status, d.Error = "failed", "falha comum"
	e.Store.Put("demand", d.ID, d)
	got, err := e.IncludeSource(ctx, d.ID, chat.ID, "Ana")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Sources) != 3 || got.Sources[2].Slug != "chat" || got.TestedSHA != "" || got.ReviewedSHA != "" || got.Stage != core.Testing || got.Status != "queued" {
		t.Fatalf("%+v", got)
	}
	for _, s := range got.Sources[:2] {
		if s.Commit != frozen[s.ProductID] {
			t.Fatal("inclusion changed the commit of", s.Slug)
		}
	}
	if len(got.IncludedSources) != 1 || got.IncludedSources[0].ProductID != chat.ID || got.IncludedSources[0].By != "Ana" {
		t.Fatal(got.IncludedSources)
	}
	if len(got.Mentions) != 1 {
		t.Fatal("inclusion changed the request", got.Mentions)
	}
	events, _ := e.Store.Events(d.ID, 0)
	last := events[len(events)-1]
	if last.Kind != "source_included" || !strings.Contains(last.Message, "chat incluída por Ana") || !strings.Contains(last.Message, "Aceites de teste e homologação invalidados") || !strings.Contains(last.Message, "Demanda retomada") {
		t.Fatal(last)
	}
	if _, err := e.IncludeSource(ctx, d.ID, chat.ID, "Ana"); !errors.Is(err, ErrSourceDelivered) {
		t.Fatal(err)
	}

	// The next stage sees the included source, marked as such, and no undelivered list.
	*d = got
	if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	last2 := rec.requests[len(rec.requests)-1]
	if len(last2.Sources) != 3 || !strings.Contains(last2.Prompt, "/fontes/chat,") || !strings.Contains(last2.Prompt, "Incluída por um humano depois do início da demanda.") || strings.Contains(last2.Prompt, "NÃO disponíveis") {
		t.Fatal(last2.Prompt)
	}
	e.Store.Put("demand", d.ID, d)

	// A later refresh keeps the included source and moves only what moved.
	second := commitERP("src/fiscal/imposto.pas", "unit Imposto; // novo\n")
	refreshed, err := e.RefreshSources(ctx, d.ID, "Maria")
	if err != nil {
		t.Fatal(err)
	}
	if len(refreshed.Sources) != 3 || refreshed.Sources[0].Commit != second || refreshed.Sources[1].Commit != frozen[api.ID] || refreshed.Sources[2].ProductID != chat.ID || refreshed.Sources[2].Commit != got.Sources[2].Commit {
		t.Fatal(refreshed.Sources)
	}
	events, _ = e.Store.Events(d.ID, 0)
	if last := events[len(events)-1]; last.Kind != "sources" || strings.Contains(last.Message, "retirada") || strings.Contains(last.Message, "chat") {
		t.Fatal(last)
	}
}

// Without mentions, an "on demand" source is neither frozen nor mounted; with only such sources
// the demand has nothing to refresh, but can include one.
func TestOnDemandSourceNotMentioned(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	ctx := context.Background()
	api, _ := namedSourceProduct(t, e, "Backend", "api")
	d.Product.Sources = []core.Source{{ProductID: api.ID, Purpose: "Contrato dos webhooks", Mode: core.SourceOnDemand}}
	e.Store.Put("demand", d.ID, d)
	if err := e.Step(ctx, d, a); err != nil {
		t.Fatal(err)
	}
	e.Store.Put("demand", d.ID, d)
	if d.Sources != nil {
		t.Fatal(d.Sources)
	}
	prompt := f.prompts[core.Analysis]
	if !strings.Contains(prompt, "Nenhuma fonte de consulta foi entregue") || !strings.Contains(prompt, "- api (Backend)") || strings.Contains(prompt, "/fontes/") || strings.Contains(prompt, "Regras das fontes") {
		t.Fatal(prompt)
	}
	if _, err := e.RefreshSources(ctx, d.ID, "Maria"); !errors.Is(err, ErrNoSources) {
		t.Fatal(err)
	}
	got, err := e.IncludeSource(ctx, d.ID, api.ID, "Ana")
	if err != nil || len(got.Sources) != 1 || got.Sources[0].Slug != "api" {
		t.Fatal(err, got.Sources)
	}
	if _, err := e.RefreshSources(ctx, d.ID, "Maria"); !errors.Is(err, ErrSourcesUnchanged) {
		t.Fatal(err)
	}
}

package forge

import (
	"context"
	"strings"
	"testing"
)

func sampleRefinement(story string) Refinement {
	return Refinement{Note: "Escrito pelo Praxis 2 quando Ana aprovou a proposta da demanda 1696.", Sections: []BlockSection{
		{Title: "História do usuário", Text: story},
		{Title: "Requisitos", Items: []string{"Filtro <período> & vendedor", "Arquivo em CSV\ncom cabeçalho"}},
		{Title: "Produtos impactados", Text: "Nenhum outro produto apontado pela análise nem pela triagem."},
	}}
}

// The block is HTML with every text escaped, between its first and last lines, and its plain text
// is how the Praxis recognizes it.
func TestRefinementBlockIsEscaped(t *testing.T) {
	r := sampleRefinement("Como vendedor, quero <b>exportar</b>, para conferir.")
	h := r.HTML()
	for _, want := range []string{"<div><hr><p><b>Refinamento (Praxis)</b></p>", "<li>Filtro &lt;período&gt; &amp; vendedor</li>", "<li>Arquivo em CSV<br>com cabeçalho</li>", "Como vendedor, quero &lt;b&gt;exportar&lt;/b&gt;, para conferir.", "<p><i>Fim do refinamento (Praxis)</i></p></div>"} {
		if !strings.Contains(h, want) {
			t.Fatal("sem", want, "\n", h)
		}
	}
	if strings.Contains(h, "<b>exportar") {
		t.Fatal("texto não escapado", h)
	}
	text := r.Text()
	if !strings.HasPrefix(text, "Refinamento (Praxis)") || !strings.HasSuffix(text, "Fim do refinamento (Praxis)") || !strings.Contains(text, "- Filtro <período> & vendedor") {
		t.Fatal(text)
	}
}

// The block goes after what people wrote; the same block is not written again; a block the
// Praxis sent is replaced in place, keeping what people wrote before and after it; a block a person
// edited is kept and the new one goes after it; a first line without the last is never touched.
func TestMergeRefinementNeverDestroysPeoplesText(t *testing.T) {
	first, second := sampleRefinement("Como vendedor, quero exportar, para conferir."), sampleRefinement("Como gerente, quero exportar, para cobrar.")
	human := `<div>Pedido do cliente: <b>exportar</b> &amp; filtrar.</div>`
	value, changed := mergeRefinement(human, first.HTML(), nil)
	if !changed || value != human+first.HTML() {
		t.Fatal(value)
	}
	if again, changed := mergeRefinement(value, first.HTML(), []string{first.Text()}); changed || again != value {
		t.Fatal("bloco igual escrito de novo")
	}
	// Empty field: only the block.
	if value, _ := mergeRefinement("", first.HTML(), nil); value != first.HTML() {
		t.Fatal(value)
	}
	// A person wrote after the block; a new approval replaces only the block.
	after := `<div>Nota da Ana depois do refinamento.</div>`
	value += after
	replaced, changed := mergeRefinement(value, second.HTML(), []string{first.Text()})
	if !changed || replaced != human+second.HTML()+after {
		t.Fatal(replaced)
	}
	// A block a person edited inside is not the Praxis's any more: it stays, the new one goes after.
	edited := strings.Replace(value, "quero exportar, para conferir", "quero exportar, para conferir (ajustado pela Ana)", 1)
	kept, changed := mergeRefinement(edited, second.HTML(), []string{first.Text()})
	if !changed || kept != edited+second.HTML() || strings.Count(kept, refinementStart) != 2 {
		t.Fatal(kept)
	}
	// The provider may store the markup another way: the block is recognized by its text.
	stored := strings.NewReplacer("<br>", "<br/>", "<b>", "<strong>", "</b>", "</strong>", "<div>", `<div style="">`).Replace(human + first.HTML() + after)
	replaced, changed = mergeRefinement(stored, second.HTML(), []string{first.Text()})
	if !changed || !strings.HasPrefix(replaced, strings.NewReplacer("<b>", "<strong>", "</b>", "</strong>", "<div>", `<div style="">`).Replace(human)) || !strings.Contains(replaced, second.HTML()) || strings.Contains(replaced, "para conferir") || !strings.HasSuffix(replaced, `<div style="">Nota da Ana depois do refinamento.</div>`) {
		t.Fatal(replaced)
	}
	// Only the first line, written by a person: nothing is a block, nothing is removed.
	mention := `<div>Ver o Refinamento (Praxis) no card irmão.</div>`
	if value, _ := mergeRefinement(mention, first.HTML(), []string{first.Text()}); value != mention+first.HTML() {
		t.Fatal(value)
	}
}

// What people wrote is the request: the capture and the import leave the blocks of the Praxis out.
func TestStripRefinement(t *testing.T) {
	first := sampleRefinement("Como vendedor, quero exportar, para conferir.")
	human, after := `<div>Pedido do cliente.</div>`, `<p>Nota posterior.</p>`
	if got := StripRefinement(human + first.HTML() + after); got != human+after || plainText(got) != plainText(human+after) {
		t.Fatalf("%q", got)
	}
	if got := StripRefinement(human); got != human {
		t.Fatal(got)
	}
	two := human + first.HTML() + after + first.HTML()
	if got := StripRefinement(two); got != human+after {
		t.Fatal(got)
	}
	// Inside a container of the person, the closing tag of the container stays.
	wrapped := `<div>` + human + first.HTML() + `</div>`
	if got := StripRefinement(wrapped); got != `<div>`+human+`</div>` {
		t.Fatal(got)
	}
}

// RefineCard reads the field, appends or replaces the block and writes with the test of the
// revision: a card a person changes in the meantime is read again and the person's change stays.
func TestRefineCardKeepsAConcurrentEdit(t *testing.T) {
	c, azure, p := writeFixture(t)
	ctx := context.Background()
	azure.items[1695].fields[FieldDescription] = "<div>Pedido.</div>"
	azure.beforePatch = func(i *boardItem) { i.fields[FieldDescription] = "<div>Pedido.</div><div>Ana acrescentou isto.</div>" }
	block := sampleRefinement("Como vendedor, quero exportar, para conferir.")
	revs, err := c.RefineCard(ctx, p, "pat-do-produto", 1695, FieldDescription, block, nil)
	if err != nil || azure.items[1695].fields[FieldDescription] != "<div>Pedido.</div><div>Ana acrescentou isto.</div>"+block.HTML() || revs.Read != 4 || revs.Wrote != 5 {
		t.Fatal(revs, err, azure.items[1695].fields[FieldDescription])
	}
	if got := strings.Join(azure.paths, "\n"); !strings.Contains(got, "GET /acme/_apis/wit/workitems/1695") || strings.Count(got, "PATCH") != 2 {
		t.Fatal(got)
	}
	// Already there: nothing is written.
	before := len(azure.paths)
	if revs, err = c.RefineCard(ctx, p, "pat-do-produto", 1695, FieldDescription, block, []string{block.Text()}); err != nil || revs.Read != revs.Wrote || len(azure.paths)-before != 1 {
		t.Fatal(revs, err, azure.paths[before:])
	}
	if _, err = c.RefineCard(ctx, p, "pat-do-produto", 1695, "System.Description]; x", block, nil); err == nil {
		t.Fatal("field name not checked")
	}
}

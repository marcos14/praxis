package web

import (
	"os/exec"
	"strings"
	"testing"
)

// The import of chosen cards to the triage (decision 116) in the panel: the page of the triage has
// the button per product, the listing says where each card stands and only lets the ones that can
// enter be chosen, every text of the card is escaped, and the answer of the import becomes one
// sentence that names the cards that did not enter.
func TestTriageImportInThePanel(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	source, _ := assets.ReadFile("app.js")
	js := strings.ReplaceAll(string(source), "\r\n", "\n")
	start, end := strings.Index(js, "// Import of chosen cards to the triage of a product (decision 116)"), strings.Index(js, "function triageImportForm(")
	if start < 0 || end < start {
		t.Fatal("import to the triage missing")
	}
	for _, use := range []string{`data-triage-import="${esc(p.id)}"`, "triageImportForm(b.dataset.triageImport)", "request(path+'cards?filter='+encodeURIComponent(", "send(path+'import',{cards:cards.slice(i,i+50)})",
		"'/products/'+encodeURIComponent(productID)+'/triage/'", "Importado para a triagem por ${esc(i.imported.by)}", "A importação não escreve nada no Azure DevOps", "'Enviar à triagem'"} {
		if !strings.Contains(js, use) {
			t.Fatal("the panel does not use", use)
		}
	}
	// The button is only of who conducts demands, as the routes are.
	if board := js[strings.Index(js, "const boards=t.products.map"):]; !strings.Contains(board[:strings.Index(board, ".join('')")], "can('demands.operate')?`<div class=\"triage-board-actions\">") {
		t.Fatal("the import is offered to who cannot import")
	}
	check := `
const assert=require('assert');
const esc=s=>String(s??'').replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;');
const statusNames={queued:'Na fila'};
const intakeStatus={new:'Na fila da triagem',triaged:'Aguardando decisão'};
const rows=triageImportRows([
  {id:10,title:'Filtro <novo>',type:'Bug',state:'New',url:'https://dev.example/10',situation:'new'},
  {id:11,title:'Já triado',type:'Product Backlog Item',state:'Approved',url:'javascript:alert(1)',situation:'triage',intake_id:'i11',intake_status:'triaged'},
  {id:12,title:'Já é demanda',situation:'demand',demand:{id:'d12',status:'queued'}},
  {id:13,title:'De outro',situation:'other',product:'Outro <P>',intake_status:'triaged'},
  {id:14,title:'Rejeitado lá',situation:'other',product:'Outro <P>',intake_status:'rejected'},
]);
for(const s of ['Selecionar todos os que podem entrar','Filtro &lt;novo&gt;','href="https://dev.example/10"','Pode entrar na triagem','Já está na triagem: Aguardando decisão','Já é a demanda d12 (Na fila)','Na triagem do produto Outro &lt;P&gt;','Rejeitado na triagem do produto Outro &lt;P&gt;: pode vir para esta','aria-label="Enviar o card 10 à triagem" >','aria-label="Enviar o card 14 à triagem" >'])assert.ok(rows.includes(s),s);
for(const bad of ['undefined','javascript:','<novo>','<P>'])assert.ok(!rows.includes(bad),bad);
// Only the card that can enter has a box to tick: the one nobody has and the one the triage of
// another product rejected (decision 119).
assert.equal((rows.match(/data-pick/g)||[]).length,5);
assert.ok(triageImportFree({situation:'new'})&&triageImportFree({situation:'other',intake_status:'rejected'}));
for(const c of [{situation:'other',intake_status:'triaged'},{situation:'other'},{situation:'triage',intake_status:'rejected'},{situation:'demand'}])assert.ok(!triageImportFree(c),JSON.stringify(c));
assert.equal((rows.match(/ disabled>/g)||[]).length,3);
assert.ok(triageImportRows([]).includes('Nenhum card encontrado.'));
const all=triageImportSummary([{id:1,status:'created'},{id:2,status:'created'},{id:3,status:'exists'},{id:4,status:'demand'},{id:5,status:'error',error:'card sem título'}]);
assert.equal(all.text,'2 card(s) na fila da triagem, 1 já estava(m) na triagem, 1 já é(são) demanda');
assert.deepEqual(all.bad,[{id:5,status:'error',error:'card sem título'}]);
assert.equal(all.made,2);
assert.equal(triageImportSummary([{id:1,status:'created',moved_from:'Outro'},{id:2,status:'created'},{id:3,status:'exists'}]).text,'2 card(s) na fila da triagem (1 vindo(s) da triagem de outro produto), 1 já estava(m) na triagem');
const one=triageImportSummary([{id:1,status:'created'}]);
assert.equal(one.text,'1 card(s) na fila da triagem');
assert.equal(one.bad.length,0);
`
	if out, err := exec.Command(node, "-e", js[start:end]+check).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

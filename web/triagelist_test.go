package web

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The list of the triage in the panel (decision 120): tabs by situation with their counts, the
// filters and the pages asked of the server, and the whole state in the address. The address is
// read with defaults for what it does not know, the request to the server carries the status of the
// tab, the filters and the period as instants of the day of who looks, and every text of a card is
// escaped. The tags of a card are links to the list filtered by them.
func TestTriageListInThePanel(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	source, _ := assets.ReadFile("app.js")
	js := strings.ReplaceAll(string(source), "\r\n", "\n")
	cell, cellEnd := strings.Index(js, "// The cell of a card in a list of the triage."), strings.Index(js, "// Deep triage of the cards (decision 114)")
	start, end := strings.Index(js, "// List of the triage (decision 120;"), strings.Index(js, "// What was drawn last of each part that is patched in place")
	if cell < 0 || cellEnd < cell || start < 0 || end < start {
		t.Fatal("list of the triage missing")
	}
	for _, use := range []string{"request(triPath(s))", "triAsked=triAt&&triPath(triAt)", "pagerHTML('triage-pager'", "bindPager($('#triage-pager')", "bindTabs($('#triage-tabs')", "!triageRoute()", "else if(onTriage&&$('#triage-panel'))drawTriage();",
		"const q=t?data.quartile||0:0;", "setPager($('#triage-pager'),t.page||1,t.pages||1,t.total??list.length,triSize)", `id="triage-search" type="search" maxlength="100"`, "triTimer=setTimeout(loadTriage,300)"} {
		if !strings.Contains(js, use) {
			t.Fatal("the panel does not use", use)
		}
	}
	// The list is no longer loaded whole nor filtered in the browser.
	for _, gone := range []string{"quartiles(", "state.triageProduct", "state.triageDecided", "request('/intakes')", "onTriage?'/intakes'"} {
		if strings.Contains(js, gone) {
			t.Fatal("the panel still uses", gone)
		}
	}
	css, _ := assets.ReadFile("app.css")
	for _, rule := range []string{".triage-filters{", ".triage-filters [hidden]{display:none}", ".triage-list .triage-bar{background:none}", ".card-tags{"} {
		if !strings.Contains(string(css), rule) {
			t.Fatal("style missing", rule)
		}
	}
	check := `
const assert=require('assert');
// The address: defaults, every filter, and what it does not know falls back.
assert.deepEqual(triState('#/triage'),{tab:'decisao',q:'',product:'',type:'',tag:'',cls:'',date:'entered',from:'',to:'',page:1});
const full='#/triage?aba=fila&busca=NFC-e+conting%C3%AAncia&produto=p1&tipo=Bug&tag=Cliente+VIP&sugestao=cancel&data=triaged&de=2026-12-01&ate=2026-12-29&pagina=3';
const s=triState(full);
assert.deepEqual(s,{tab:'fila',q:'NFC-e contingência',product:'p1',type:'Bug',tag:'Cliente VIP',cls:'cancel',date:'triaged',from:'2026-12-01',to:'2026-12-29',page:3});
assert.equal(triHref(s),full);
assert.equal(triHref(triState('#/triage')),'#/triage');
assert.deepEqual(triState('#/triage?aba=nada&data=ontem&de=2026-13-40&ate=amanha&pagina=-2&sugestao=zz'),triState('#/triage'));
// A period given backwards is read forwards; a search longer than the field is cut.
const back=triState('#/triage?de=2026-12-29&ate=2026-12-01');
assert.deepEqual([back.from,back.to],['2026-12-01','2026-12-29']);
assert.equal(triState('#/triage?busca='+'a'.repeat(300)).q.length,100);
// The date of the period stays in the address even before a day is chosen.
assert.equal(triHref({...triState('#/triage'),date:'decided'}),'#/triage?data=decided');
// What is asked of the server: the status of the tab, the filters, 25 a page, and the period as
// instants of the day of who looks (the test runs in America/Sao_Paulo), both ends included.
const asked=q=>Object.fromEntries(new URLSearchParams(triPath(q).split('?')[1]));
assert.ok(triPath(s).startsWith('/intakes?'));
assert.deepEqual(asked(s),{size:'25',page:'3',status:'running,new',q:'NFC-e contingência',product:'p1',type:'Bug',tag:'Cliente VIP',classification:'cancel',date:'triaged',from:'2026-12-01T03:00:00.000Z',to:'2026-12-30T02:59:59.999Z'});
assert.deepEqual(asked(triState('#/triage')),{size:'25',page:'1',status:'triaged'});
assert.deepEqual(asked(triState('#/triage?aba=todos&busca=++')),{size:'25',page:'1'});
assert.deepEqual(asked(triState('#/triage?aba=decididos&data=decided')),{size:'25',page:'1',status:'approved,rejected'});
assert.deepEqual(asked(triState('#/triage?aba=falhas&ate=2026-12-29')),{size:'25',page:'1',status:'failed',date:'entered',to:'2026-12-30T02:59:59.999Z'});
// The filters in use: the tab, the page and the date without a day are not filters.
assert.ok(!triFiltered(triState('#/triage?aba=fila&pagina=2&data=triaged')));
for(const a of ['busca=x','produto=p','tipo=Bug','tag=t','sugestao=quote','de=2026-12-01','ate=2026-12-01'])assert.ok(triFiltered(triState('#/triage?'+a)),a);
// The count of each tab comes from the counts by status.
const counts={triaged:5,new:2,running:1,rejected:3,approved:1};
assert.deepEqual(triTabs.map(([k])=>triCount(counts,k)),[5,3,0,0,4,12]);
assert.equal(triCount(undefined,'todos'),0);
// A row has the columns of its tab; every text of the card is escaped; a tag is a link to the list
// filtered by it, in the tab and with the other filters of now.
const card={id:'i1',product_name:'Produto <P>',status:'triaged',quartile:2,queued_at:'2026-12-01T10:00:00Z',created_at:'2026-12-01T09:00:00Z',
  card:{id:101,title:'Filtro <novo>',type:'Bug',state:'New',tags:['Cliente VIP','<b>']},
  triage:{score:67.5,at:'2026-12-02T10:00:00Z',alternative:{exists:'partial'},grades:[{name:'Impacto <i>',grade:4,weight:40},{name:'Alcance',grade:1,weight:30,defaulted:true,inverse:true}]}};
const now=triState('#/triage?aba=fila&busca=x&pagina=4');
const waiting=triRow(card,'decisao',now);
for(const x of ['<strong class="score">67,5</strong>','2º quartil','Filtro &lt;novo&gt;','data-intake="i1"','Produto &lt;P&gt;','Atende em parte','Impacto &lt;i&gt; 4','Alcance 1*','valor padrão (campo vazio no card)','invertido','[2026-12-02T10:00:00Z]',
  'href="#/triage?aba=fila&amp;busca=x&amp;tag=Cliente+VIP"','title="Filtrar pela tag Cliente VIP"','>&lt;b&gt;</a>'])assert.ok(waiting.includes(x),x);
for(const bad of ['undefined','<novo>','<P>','<i>','<b>','pagina=4'])assert.ok(!waiting.includes(bad),bad);
assert.equal((waiting.match(/<td/g)||[]).length,triCols.decisao.length);
const queued={...card,status:'new',triage:null,quartile:0,card:{id:102,title:'Na fila'}};
const row=triRow(queued,'fila',now);
assert.ok(row.includes('Na fila da triagem')&&row.includes('[2026-12-01T10:00:00Z]')&&!row.includes('card-tags')&&!row.includes('undefined'));
assert.equal((row.match(/<td/g)||[]).length,triCols.fila.length);
const failed=triRow({...queued,status:'failed',error:'tempo <esgotado>'},'falhas',now);
assert.ok(failed.includes('tempo &lt;esgotado&gt;'));assert.equal((failed.match(/<td/g)||[]).length,triCols.falhas.length);
const decided={...card,status:'approved',demand_id:'d<1>',decision:{by:'Ana <A>',at:'2026-12-03T10:00:00Z'}};
const done=triRow(decided,'decididos',now);
for(const x of ['Aprovado','href="#/demands/d&lt;1&gt;"','abrir demanda','67,5','Ana &lt;A&gt;','[2026-12-03T10:00:00Z]'])assert.ok(done.includes(x),x);
assert.ok(!done.includes('quartil'));
assert.equal((done.match(/<td/g)||[]).length,triCols.decididos.length);
const closed=triRow({...decided,status:'concluded',demand_id:''},'concluidos',now);
assert.ok(closed.includes('Ana &lt;A&gt;')&&!closed.includes('abrir demanda'));assert.equal((closed.match(/<td/g)||[]).length,triCols.concluidos.length);
// Every situation in one list: the status, the score when there is one, the entry in the triage.
const any=triRow(queued,'todos',now),scored=triRow(card,'todos',now);
assert.ok(any.includes('—')&&any.includes('[2026-12-01T09:00:00Z]')&&scored.includes('67,5')&&scored.includes('2º quartil')&&scored.includes('Aguardando decisão'));
assert.equal((any.match(/<td/g)||[]).length,triCols.todos.length);
const table=triTable([card,queued],'todos',now);
assert.equal((table.match(/<th>/g)||[]).length,triCols.todos.length);assert.equal((table.match(/<tr>/g)||[]).length,3);
for(const k of triTabs.map(x=>x[0]))assert.ok(triCols[k]&&triNotes[k]&&triEmpty[k],k);
// Outside the list (no address for a tag) the tags are plain.
assert.ok(intakeCardCell(card).includes('<span class="chip">Cliente VIP</span>')&&!intakeCardCell(card).includes('href="#/triage?'));
// The options of a filter: the values of the server with their counts, the one in use selected
// (whatever its case) and, when no card has it any more, added so it stays on screen.
const tags=[{value:'Cliente <VIP>',count:3},{value:'Fiscal',count:12}];
const opts=triOptions('Todas as tags',tags,'fiscal');
assert.ok(opts.startsWith('<option value="">Todas as tags</option>')&&opts.includes('<option value="Cliente &lt;VIP&gt;">Cliente &lt;VIP&gt; (3)</option>')&&opts.includes('<option value="Fiscal" selected>Fiscal (12)</option>'));
assert.equal((opts.match(/<option/g)||[]).length,3);
const lost=triOptions('Todas as tags',tags,'Antiga');
assert.ok(lost.includes('<option value="Antiga" selected>Antiga</option>'));assert.equal((lost.match(/<option/g)||[]).length,4);
assert.equal((triOptions('Todos os tipos',undefined,'').match(/<option/g)||[]).length,1);
assert.ok(triOptions('Todas as sugestões',[{value:'cancel',count:2}],'',v=>deepClasses[v]||v).includes('<option value="cancel">Sugere cancelar (2)</option>'));
`
	stubs := `
const esc=s=>String(s??'').replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;');
const deepClasses={cancel:'Sugere cancelar',quote:'Sugere orçar para o cliente',backlog:'Sugere backlog'};
const intakeStatus={new:'Na fila da triagem',running:'Em triagem',triaged:'Aguardando decisão',failed:'Triagem falhou',approved:'Aprovado',rejected:'Rejeitado',concluded:'Concluído sem liberar'};
const altNames={yes:'Atende',partial:'Atende em parte',no:'Não atende'};
const scoreText=n=>Number(n||0).toLocaleString('pt-BR',{minimumFractionDigits:1,maximumFractionDigits:1});
const intakeBadge=i=>'<span class="badge">'+esc(intakeStatus[i.status]||i.status)+'</span>';
const altTag=t=>'<span class="tag">'+esc(altNames[t.alternative.exists]||t.alternative.exists)+'</span>';
const date=v=>v?'['+v+']':'—';
const deepTags=()=>'';
`
	cmd := exec.Command(node, "-e", stubs+js[cell:cellEnd]+js[start:end]+check)
	cmd.Env = append(os.Environ(), "TZ=America/Sao_Paulo")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

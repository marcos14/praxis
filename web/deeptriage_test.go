package web

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The deep triage of the cards (decision 114) in the panel, with the records as the API gives them: the
// tags of the list, the dossier with its captures and its sources, and the section of the
// registration, which sends the whole section and says the worst case of time.
func TestDeepTriageInThePanel(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	source, _ := assets.ReadFile("app.js")
	js := strings.ReplaceAll(string(source), "\r\n", "\n")
	start, end := strings.Index(js, "// Deep triage of the cards (decision 114)"), strings.Index(js, "// End of the deep triage.")
	if start < 0 || end < start {
		t.Fatal("deep triage presentation missing")
	}
	for _, use := range []string{"deepFields(t)+", "deep:deepData(fd)", "dossierHTML(data.dossier,t)", `data-intake-act="deepen"`, `data-intake-act="conclude"`, `data-intake-act="stop"`, "send(path+'stop'", "send(path+'deepen'", "send(path+'conclude'", "flowTable('Triagem funda'"} {
		if !strings.Contains(js, use) {
			t.Fatal("the panel does not use", use)
		}
	}
	cost := 1.5
	card := core.Intake{ID: "i", Status: core.IntakeTriaged, Ungraded: []string{"Risco"}, Triage: &core.TriageResult{RunID: "run2", Deep: true, Classification: core.ClassQuote, Nature: core.NatureLegal, Gaps: 2, Partial: true}}
	queued := core.Intake{ID: "q", Status: core.IntakeNew, Deepen: &core.IntakeDeepen{RunID: "run2", CardChanged: true}}
	shallow := core.Intake{ID: "s", Status: core.IntakeTriaged, Triage: &core.TriageResult{RunID: "r"}}
	dossier := core.Dossier{
		Answers: []core.DossierAnswer{
			{Topic: "current", Text: "Hoje <b>não</b> filtra.", Sources: []core.DossierSource{{Kind: core.SourceScreen, Ref: "Lista", File: "telas/lista 1.png"}, {Kind: core.SourceScreen, Ref: "Antiga", File: "a.png", RunID: "run1"}, {Kind: core.SourceCode, Ref: "README.md"}}},
			{Topic: "dependencies", Text: "Há norma.", Gap: "O anexo não abriu.", Sources: []core.DossierSource{{Kind: core.SourceLegal, Ref: "Norma 1", URL: "https://a.example/n", EffectiveDate: "2027-01-01", ConsultedAt: "2026-12-24"}, {Kind: core.SourceWeb, Ref: "ruim", URL: "javascript:alert(1)"}}}},
		Classification: core.DossierClass{Action: core.ClassQuote, Reason: "Só um cliente."}, Nature: core.DossierNature{Kind: core.NatureLegal, Reason: "Norma 1."},
		Questions: []core.ClientQuestion{{Question: "Qual período?", Known: "O mês.", Changes: "O padrão."}}, Gaps: []core.DossierGap{{What: "Uso", Why: "Sem acesso."}},
		Databases: []core.DossierDatabase{{Name: "CENARIO", Check: "select nome", Result: "CENARIO", Steps: "Abrir o pedido 1."}},
	}
	check := `
const assert=require('assert');
const esc=s=>String(s??'').replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;');
const safeURL=v=>{try{const u=new URL(v);return ['https:','http:'].includes(u.protocol)?u.href:'#'}catch{return '#'}};
const shotURL=(run,file)=>'/api/v1/runs/'+encodeURIComponent(run)+'/artifacts/'+encodeURIComponent(file)+'?inline=1';
const field=(label,name,value,hint,type='text')=>'<input name="'+name+'" value="'+value+'" title="'+hint+'">';
const tags=deepTags(` + core.JSON(card) + `);
for(const s of ['Triagem funda','Sugere orçar para o cliente','Parcial: o tempo acabou','2 lacunas','Critério novo sem nota'])assert.ok(tags.includes(s),s);
assert.ok(deepTags(` + core.JSON(queued) + `).includes('O card mudou: parte do parecer anterior'));
assert.equal(deepTags(` + core.JSON(shallow) + `),'');
const html=dossierHTML(` + core.JSON(dossier) + `,{run_id:'run2'});
for(const s of ['Sugere orçar para o cliente','atendimento legal','Hoje &lt;b&gt;não&lt;/b&gt; filtra.','/api/v1/runs/run2/artifacts/telas%2Flista%201.png?inline=1','/api/v1/runs/run1/artifacts/a.png?inline=1','código: README.md','https://a.example/n','vigência 2027-01-01','consultado em 2026-12-24','Não foi possível verificar: O anexo não abriu.','Qual período?','O que muda com a resposta: O padrão.','<strong>Uso</strong>: Sem acesso.','CENARIO','Abrir o pedido 1.'])assert.ok(html.includes(s),s);
for(const bad of ['undefined','javascript:','<b>não'])assert.ok(!html.includes(bad),bad);
assert.ok(dossierHTML(null,{run_id:'x'}).includes('não está mais disponível'));
// The document for who is outside the panel: the summary and the dossier, the captures not lazy,
// and nothing that is only of the Praxis (score, grades, runs).
const paper=exportHTML({product_name:'Produto <P>',card:{id:7,title:'Filtro <novo>',type:'Bug',url:'https://dev.example/7'}},{run_id:'run2',deep:true,at:'2026-12-24T10:42:00Z',commit:'0123456789abcdef',summary:'Pede um <filtro>.',partial:true,score:67.5,grades:[{name:'Impacto',grade:4}],alternative:{exists:'partial',what:'Outro filtro',where:'Tela X',how:'Menu Y',gaps:'Sem data'},findings:['Fonte <a> fora do ar.']},` + core.JSON(dossier) + `,'2026-12-24T12:00:00Z');
for(const s of ['Parecer de triagem','Filtro &lt;novo&gt;','Produto &lt;P&gt; · Card 7 · Bug','2026','código no commit 0123456789ab','https://dev.example/7','Parecer parcial','Pede um &lt;filtro&gt;.','Sugere orçar para o cliente','/api/v1/runs/run2/artifacts/telas%2Flista%201.png?inline=1','Atende em parte','Sem data','Fonte &lt;a&gt; fora do ar.','Documento gerado pelo Praxis'])assert.ok(paper.includes(s),s);
for(const bad of ['undefined','loading="lazy"','67.5','67,5','de 100','Impacto 4','<filtro>'])assert.ok(!paper.includes(bad),bad);
assert.ok(dossierHTML(` + core.JSON(dossier) + `,{run_id:'run2'}).includes('loading="lazy"'));
assert.ok(!exportHTML({product_name:'P',card:{id:1,title:'T'}},{run_id:'r',summary:'S',alternative:{exists:'no'}},{},'2026-12-24T12:00:00Z').includes('undefined'));
// A table written between bars becomes a table of the panel, with every cell escaped; the text
// around it stays as written, and what only looks like a table stays text.
const table=dossierProse('Uso em 90 dias:\n\n| Rotina | Clientes | Fatia |\n|---|---:|:---:|\n| A<i> | 635 | 84% |\n| B | 59 |\n\nNão há cliente.\n- item | com barra');
assert.equal(table,'<div class="prose">Uso em 90 dias:</div><div class="dossier-table"><table class="px-table"><thead><tr><th>Rotina</th><th>Clientes</th><th>Fatia</th></tr></thead><tbody><tr><td>A&lt;i&gt;</td><td>635</td><td>84%</td></tr><tr><td>B</td><td>59</td><td></td></tr></tbody></table></div><div class="prose">Não há cliente.\n- item | com barra</div>');
assert.equal(dossierProse('| só uma linha |\nsem régua'),'<div class="prose">| só uma linha |\nsem régua</div>');
assert.equal(dossierProse('| a | b |\n|---|---|'),'<div class="dossier-table"><table class="px-table"><thead><tr><th>a</th><th>b</th></tr></thead><tbody></tbody></table></div>');
assert.equal(dossierProse(''),'');
assert.ok(dossierHTML({answers:[{topic:'impact',text:'| a | b |\n|---|---|\n| 1 | 2 |'}]},{run_id:'x'}).includes('<td>1</td><td>2</td>'));
assert.ok(!dossierHTML({},{run_id:'x'}).includes('undefined'));
assert.ok(deepRunText({deep:true,started_at:'2026-12-24T10:00:00Z',finished_at:'2026-12-24T11:05:00Z',turns:140,partial:true,repairs:1,cost_usd:` + core.JSON(cost) + `}).includes('65 min · 140 turnos · entrega parcial · 1 correção · custo estimado US$ 1,50'));
assert.ok(deepRunText({deep:true}).includes('custo não informado'));
assert.equal(deepRunText({}),'');
const off=deepFields({}),on=deepFields({deep:{enabled:true,web_search:false,timeout_minutes:60,max_parallel:3}});
assert.equal((off.match(/checked/g)||[]).length,1);
assert.equal((on.match(/checked/g)||[]).length,1);
assert.ok(/name="triage_deep" checked/.test(on)&&/name="triage_deep_web" checked/.test(off)&&off.includes('value="360"')&&on.includes('value="60"'));
for(const s of ['não uma meta','passa do teto em 135 minutos','são até 495','um leitor que abre o endereço no navegador da máquina','não impede a busca, não vigia o terminal do agente e não reconhece dado de cliente','capturas de tela podem mostrar dado de cliente','usuário que só lê','uma VM fica sempre reservada'])assert.ok(off.includes(s),s);
const fd=new Map([['triage_deep','on'],['triage_deep_minutes','60'],['triage_deep_parallel','3']]);
assert.deepEqual(deepData(fd),{enabled:true,web_search:false,timeout_minutes:60,max_parallel:3});
`
	if out, err := exec.Command(node, "-e", js[start:end]+check).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

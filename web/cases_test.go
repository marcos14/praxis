package web

import (
	"os/exec"
	"strings"
	"testing"
)

func TestCaseResultsPreserveFailuresCompletenessAndSafeEvidence(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	source, _ := assets.ReadFile("app.js")
	js := strings.ReplaceAll(string(source), "\r\n", "\n")
	start, end := strings.Index(js, "// Counts describe only"), strings.Index(js, "function runChecks(")
	if start < 0 || end < start {
		t.Fatal("case presentation not found")
	}
	proofStart, proofEnd := strings.Index(js, "const proofTags="), strings.Index(js, "const prePill=")
	if proofStart < 0 || proofEnd < proofStart {
		t.Fatal("proof presentation not found")
	}
	check := `
const assert=require('assert');
const esc=s=>String(s??'').replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;');
const state={detail:{runs:[]}};
const result={state:'incomplete',reason:'Limite de tempo',comparable:false,adapter:'playwright',tool_version:'1.0',cases:[
 {name:'Caso aprovado',status:'passed',duration_ms:500,duration_complete:true},
 {name:'<img src=x onerror=alert(1)>',status:'failed',case_id:'case-1',signature:'sig-1',message:'<script>bad()</script>',duration_ms:1200,duration_complete:false,evidence:['collected.png','missing.png'],attempts:[{status:'failed',duration_ms:1200,duration_complete:false,message:'falha original'}]},
 {name:'Depois',status:'not_run',duration_complete:false},
 {name:'Intermitente',status:'passed',flaky:true,duration_complete:true,attempts:[{status:'failed',duration_complete:true},{status:'passed',duration_complete:true}]}
]};
const html=caseResultsHTML(result,'proof-1');
for(const text of ['Resultado incompleto','2 passaram','1 falharam','1 não executados','Limite de tempo','medição incompleta','instável entre tentativas','Tentativas (2)','falha original','case-1','sig-1','Identificação insuficiente','Estes dados não dispensam falhas'])assert.ok(html.includes(text),text);
assert.ok(html.indexOf('Casos que falharam')<html.indexOf('Casos que passaram'));
assert.ok(!html.includes('<script>')&&!html.includes('<img src='));
assert.ok(html.includes('&lt;script&gt;')&&html.includes('data-case-file="missing.png"'));
assert.ok(!html.includes('<a href='),'unverified evidence cannot be a link');
assert.equal(caseResultsHTML(null,'old'),'');
assert.ok(caseResultsHTML({state:'indeterminate',reason:'Sem granularidade'},'legacy').includes('Nenhum caso individual identificado'));
assert.ok(caseResultsHTML({state:'complete',comparable:true,cases:[result.cases[0]]},'r').includes('exige conferir o ambiente'));
const summary=caseResultsHTML({state:'incomplete',report_state:'valid',total:100,counts:{passed:80,failed:19,not_run:1},truncated:true,cases:[result.cases[1]],evidence:['gates/01/casos-normalizados.json']},'proof');
for(const text of ['80 passaram','19 falharam','1 não executados','Detalhes de 1 de 100 casos','na amostra (1)','data-case-label="Baixar resultados completos"'])assert.ok(summary.includes(text),text);
assert.ok(!summary.includes('<a href='));
assert.equal(caseFullResultsHTML({report_state:'invalid',evidence:['gates/01/casos-normalizados.json']},'proof'),'');
assert.ok(!caseResultsHTML({state:'complete',total:100,counts:{passed:100,failed:0,not_run:0},truncated:true,cases:[]},'r').includes('Nenhum caso individual identificado'));
state.detail.demand={id:'d'};
state.detail.proofs=[{status:'inconclusive',text:'Prova interrompida',results:[{attempt:1,check:'Navegação',detail:'incompleta',evidence_truncated:true,evidence:['gates/01/shot.png']}]}];
assert.ok(preProof({id:'d'},0).includes('Esta lista mostra apenas parte das evidências'));
delete state.detail.proofs[0].results[0].evidence_truncated;
assert.ok(!preProof({id:'d'},0).includes('Esta lista mostra apenas parte das evidências'));
const elements=['collected.png','missing.png','javascript:alert(1)'].map(file=>({dataset:{caseRun:'proof-1',caseFile:file},isConnected:true,innerHTML:''}));
let pageButtons=[];
const $$=selector=>selector==='[data-case-page]'?pageButtons:elements;
const document={querySelector:()=>null};
let loads=0;
const runFiles=async r=>{assert.equal(r.id,'proof-1');loads++;return [{name:'collected.png',url:'/api/v1/runs/proof-1/artifacts/collected.png'}]};
bindCaseEvidence({});
setImmediate(()=>{
 assert.equal(loads,1);assert.ok(elements[0].innerHTML.includes('/api/v1/runs/proof-1/artifacts/collected.png'));assert.equal(elements[1].innerHTML,'');assert.equal(elements[2].innerHTML,'');
 const large=caseResultsHTML({state:'incomplete',cases:Array.from({length:10000},(_,i)=>({name:'Case '+i,status:'failed',duration_complete:false}))},'big');
 assert.ok(large.includes('10000 falharam')&&large.includes('9975 restantes'));assert.equal((large.match(/class="case-result"/g)||[]).length,25);
 casePages.clear();
 const paged=casePageHTML(Array.from({length:60},(_,i)=>i),(item,i)=>'<p>Item '+item+' index '+i+'</p>');
 const key=paged.match(/data-case-page="(\d+)"/)[1];let appended='',removed=false;
 const button={dataset:{casePage:key},parentElement:{},insertAdjacentHTML:(_,html)=>{appended+=html},remove:()=>{removed=true;pageButtons=[]}};
 pageButtons=[button];bindCaseEvidence({});button.onclick();assert.ok(appended.includes('Item 25 index 25')&&!appended.includes('Item 50 index 50'));assert.equal(button.textContent,'Mostrar mais 10 (10 restantes)');button.onclick();assert.ok(appended.includes('Item 59 index 59'));assert.ok(removed);
 const manyAttempts=caseResultHTML({name:'retries',status:'failed',attempts:Array.from({length:100},()=>({status:'failed',duration_complete:true}))},'r');
 assert.ok(manyAttempts.includes('Tentativas (100)')&&manyAttempts.includes('90 restantes'));assert.equal((manyAttempts.match(/<strong>Tentativa /g)||[]).length,10);
});
`
	cmd := exec.Command(node, "-e", js[start:end]+js[proofStart:proofEnd]+check)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

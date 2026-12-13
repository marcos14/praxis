package web

import (
	"os/exec"
	"strings"
	"testing"
)

func TestReevaluationProgressAndObsoleteAdvice(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	source, _ := assets.ReadFile("app.js")
	js := strings.ReplaceAll(string(source), "\r\n", "\n")
	part := func(start, end string) string {
		a, b := strings.Index(js, start), strings.Index(js, end)
		if a < 0 || b < a {
			t.Fatal("reevaluation presentation missing", start, end)
		}
		return js[a:b]
	}
	code := part("function reevaluationsHTML(", "// Apply or dismiss a proposal") + part("function adviceHTML(", "// The analysis of the code the model")
	check := `
const assert=require('assert');
const esc=s=>String(s??'').replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;');
const date=s=>s,count=(n,a,b)=>n+' '+(n===1?a:b),pxText=s=>'<p>'+esc(s)+'</p>',pxMark=()=>'',table=(heads,body)=>'<table>'+heads.join('|')+body+'</table>',demandLink=(id,title)=>'<a href="#/demands/'+esc(id)+'">'+esc(title)+'</a>';
const run={id:'fact',event:'Prova concluída',text:'Novo fato <script>',created_at:'hoje',status:'running',status_label:'Em andamento',processed:65,opened:64,results_total:65,results_truncated:true,results:[{demand_id:'demand',title:'Pedido <em>',text:'Nova análise na fila'}]};
let html=reevaluationsHTML({reevaluations:[run],reevaluations_total:21,reevaluations_truncated:true},table,demandLink);
for(const phrase of ['mesmo antiga','fatos atuais','em lotes','continuação','65 paradas examinadas','64 novas análises abertas','Histórico parcial: 1 fato recente exibido de 21','Resultados parciais: 1 registro exibido de 65','Novo fato &lt;script&gt;','Pedido &lt;em&gt;','não significa aprovar ou retomar','Nova análise na fila'])assert.ok(html.includes(phrase),phrase);
assert.ok(!html.includes('<script>')&&!html.includes('<em>')&&!html.includes('<button'));
assert.ok(!html.includes('até 24 horas')&&!html.includes('sem chamar o modelo')&&!html.includes('decididas de novo'));
html=reevaluationsHTML({reevaluations:[{...run,status:'queued',results:[],results_truncated:false}]},table,demandLink);
assert.ok(html.includes('varredura ainda está pendente')&&!html.includes('Nenhuma nova análise registrada'));
html=reevaluationsHTML({reevaluations:[{...run,status:'failed',results:[],results_truncated:false,error:'Armazenamento indisponível'}]},table,demandLink);
assert.ok(html.includes('terminou com falha')&&html.includes('Armazenamento indisponível'));
html=reevaluationsHTML({reevaluations:[{...run,status:'done',results:[],results_truncated:false,finished_at:'amanhã'}]},table,demandLink);
assert.ok(html.includes('Fim da varredura: amanhã')&&html.includes('Nenhuma nova análise registrada'));
html=reevaluationsHTML({reevaluations:[{...run,status:'done',legacy:true,processed:0,opened:0}]},table,demandLink);
assert.ok(html.includes('Registro histórico anterior à varredura por fatos')&&!html.includes('0 novas análises abertas'));
assert.equal(reevaluationsHTML({},table,demandLink),'');
html=adviceHTML({state:'superseded',title:'Diagnóstico obsoleto',note:'Um fato novo invalidou esta análise.',risk:'safe',recommendation:'Retomar',permission:'demands.operate',authorizable:true,mark:{text:'Resposta antiga'}},{id:'demand'});
assert.ok(html.includes('Diagnóstico obsoleto')&&html.includes('Um fato novo'));
assert.ok(!html.includes('data-advice')&&!html.includes('Resposta antiga')&&!html.includes('Aplicar recomendação'));
html=adviceHTML({state:'preparing',title:'Nova análise da parada',note:'Fato novo: prova concluída.',created_at:'hoje'},{id:'demand'});
assert.ok(html.includes('Nova análise da parada')&&html.includes('Fato novo: prova concluída.')&&html.includes('aria-busy="true"'));
const adviceCodeHTML=()=>'';
html=adviceHTML({state:'ready',title:'Resumo do coordenador',risk:'human',diagnosis:'Ainda requer decisão',reevaluated:'Nova análise depois de: prova <nova>.'},{id:'demand'});
assert.ok(html.includes('Nova análise depois de: prova &lt;nova&gt;.')&&!html.includes('<nova>'));
const can=()=>true,adviceAuthorize=()=>true;
for(const risk of ['safe','judgment'])for(const note of ['Ação iniciada. Aguarde o resultado.','A ação já foi iniciada; confira o resultado ou solicite uma nova análise.']){
  html=adviceHTML({state:'ready',title:'Diagnóstico do coordenador',risk,diagnosis:'Diagnóstico',recommendation:'Retomar',permission:'demands.operate',authorizable:true,mark:{text:'Texto já usado'},action_note:note},{id:'demand'});
  assert.ok(html.includes(note)&&html.includes('Retomar'));
  assert.ok(!html.includes('data-advice')&&!html.includes('Texto já usado')&&!html.includes('Aplicar recomendação'));
}
html=adviceHTML({state:'ready',title:'Diagnóstico do coordenador',risk:'safe',diagnosis:'Diagnóstico',recommendation:'Retomar',action_note:'A ação desta recomendação já foi iniciada.',outcome:'Ana retomou.'},{id:'demand'});
assert.ok(html.includes('Ana retomou.')&&!html.includes('data-advice'));
`
	if out, err := exec.Command(node, "-e", code+check).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

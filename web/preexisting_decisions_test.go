package web

import (
	"os/exec"
	"strings"
	"testing"
)

func TestExactDecisionPresentationAndConcurrentConfirmation(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	source, _ := assets.ReadFile("app.js")
	js := strings.ReplaceAll(string(source), "\r\n", "\n")
	part := func(a, b string) string {
		start, end := strings.Index(js, a), strings.Index(js, b)
		if start < 0 || end < start {
			t.Fatal("missing exact decision presentation", a, b)
		}
		return js[start:end]
	}
	code := part("function exactDecisionContextHTML(", "function coordinatorView(")
	check := `
const assert=require('assert');
const esc=s=>String(s??'').replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;');
const date=s=>s,demandHref=id=>'#/demands/'+id,incidentEvidenceHTML=e=>e?'<p>'+esc(e.run_id)+' '+esc(e.commit_sha)+'</p>':'';
let permissions=[];const can=p=>permissions.includes(p);
const evidence={run_id:'canonical-run',commit_sha:'observed-sha',stage:'Testes',at:'today'};
const option={run_id:'canonical-run',check:'Navegação',case_id:'canonical-case',name:'Caso A',commit_sha:'observed-sha',reusable:true,baseline_run_ids:['baseline-run'],baselines:[{...evidence,run_id:'baseline-run',commit_sha:'target-sha'}],component:{check:'Navegação',case_id:'canonical-case',signature:'signature-A',source_digest:'source-A',environment:{image:'fixed-image',environment_version:'env-v1'}},evidence};
const item={id:'decision-one',revision:1,action_label:'Resolver nesta demanda',status_label:'Vigente; cada aplicação exige contexto equivalente',scope_label:'Somente esta demanda',reason:'Investigar <script>',reviewer:'Bia',by:'Ana',at:'today',expires_at:'tomorrow',effect:'Resolver não significa resolvido',limits:'Falhas novas continuam bloqueando',component:option.component,evidence,can_revoke:true,uses:[{demand_id:'demand',at:'today',result:'Falha original registrada; outros bloqueios permanecem'}]};
const d={id:'demand',title:'Demanda'},x={can_create:true,can_product:true,fingerprint:'fresh',items:[item],options:[option],problems:[{item:0,problem:'Problema A',checks:['Navegação']}],legacy:[{problem:'Antigo sem caso',action_label:'Ignorar'}]};
let html=exactDecisionsHTML({demand:d,preexisting_decisions:x});
for(const phrase of ['Decisão legada não delimitada','Antigo sem caso','signature-A','source-A','fixed-image','Resolver não significa resolvido','Falhas novas continuam bloqueando','outros bloqueios permanecem','Bia','Investigar &lt;script&gt;'])assert.ok(html.includes(phrase),phrase);
assert.ok(!html.includes('<script>')&&!html.includes('data-create-exact')&&!html.includes('data-revoke-exact'));
permissions=['demands.decide'];html=exactDecisionsHTML({demand:d,preexisting_decisions:x});assert.ok(html.includes('data-create-exact')&&html.includes('data-revoke-exact'));
assert.ok(exactDecisionItemHTML({...item,uses_total:80,uses_truncated:true}).includes('1 de 80 aplicações'));
assert.ok(exactDecisionsHTML({demand:d,preexisting_decisions:{...x,options:[],can_create:false}}).includes('Nenhuma observação completa elegível'));
assert.ok(exactDecisionContextHTML({...option,whole_check:true}).includes('Equivalência do ambiente não comprovada'));
assert.ok(exactDecisionContextHTML(option).includes('não comprova equivalência do estado externo'));
assert.ok(exactDecisionItemHTML({...item,expires_at:'2000-01-01T00:00:00Z'}).includes('Expirada; novas aplicações exigem decisão válida'));
const select=(label,name,options,value)=>'<select name="'+name+'">'+options.map(([v,t])=>'<option value="'+esc(v)+'">'+esc(t)+'</option>').join('')+'</select>';
const field=(label,name)=>'<input name="'+name+'">',area=(label,name)=>'<textarea name="'+name+'"></textarea>';
let dialog,serial=0;const crypto={getRandomValues:a=>{a.fill(++serial);return a;}};
const elements={};for(const name of ['item','observation','action','scope','expires_at','reason','reviewer'])elements['[name='+name+']']={value:'',options:[],focus(){this.focused=true;}};
for(const key of ['current','evidence','baseline','effect'])elements['[data-exact-'+key+']']={innerHTML:'',hidden:false};
elements['[name=observation]'].options=[{value:''},{value:'0'}];elements['[name=scope]'].options=[{value:'demand'},{value:'product'}];elements['[name=scope]'].value='demand';elements['[name=action]'].options=[{value:''},{value:'ignore'},{value:'resolve'}];
const $=s=>elements[s],modal={},toast=()=>{};
const formDialog=(title,subtitle,body,save,button)=>{dialog={title,subtitle,body,save,button};};
const sent=[];let conflict=false;const send=async(path,data)=>{sent.push({path,data});if(conflict){const err=new Error('declaração mudou');err.status=409;err.response={decisions:{...x,fingerprint:'new-fingerprint',problems:[{item:0,problem:'Problema B <novo>',checks:['Navegação']}]}};throw err;}return {message:'Registrado'};};
(async()=>{
  exactDecisionForm(d,x);assert.ok(dialog.body.includes('Somente esta demanda')&&dialog.body.includes('não retoma a demanda')&&dialog.body.includes('baseline'));
  assert.ok(!dialog.body.includes('name="case_id"')&&!dialog.body.includes('name="signature"'));
  assert.equal(elements['[name=reason]'].maxLength,1000);
  elements['[name=item]'].value='0';elements['[name=item]'].onchange();elements['[name=observation]'].value='0';elements['[name=action]'].value='ignore';elements['[name=observation]'].onchange();
  assert.ok(elements['[data-exact-evidence]'].innerHTML.includes('signature-A'));
  const fd=new FormData();for(const [k,v] of Object.entries({item:'0',observation:'0',action:'ignore',scope:'demand',expires_at:new Date(Date.now()+3600000).toISOString(),reason:'Texto preservado',reviewer:'Bia'}))fd.set(k,v);
  await dialog.save(fd);await dialog.save(fd);assert.equal(sent[0].data.request_id,sent[1].data.request_id);assert.equal(sent[0].data.fingerprint,'fresh');assert.equal(sent[0].data.case_id,'canonical-case');assert.equal(sent[0].data.run_id,'canonical-run');assert.equal(sent[0].data.item,0);assert.ok(!('component' in sent[0].data));
  fd.set('scope','product');await assert.rejects(dialog.save(fd),/baseline/);fd.set('baseline_run_id','baseline-run');await dialog.save(fd);assert.equal(sent.at(-1).data.scope,'product');assert.equal(sent.at(-1).data.baseline_run_id,'baseline-run');
  elements['[name=reason]'].value='Texto preservado';elements['[name=expires_at]'].value=fd.get('expires_at');
  conflict=true;await assert.rejects(dialog.save(fd),/declaração mudou/);
  assert.equal(elements['[name=item]'].value,'');assert.equal(elements['[name=observation]'].value,'');assert.ok(elements['[name=item]'].innerHTML.includes('Problema B &lt;novo&gt;'));assert.equal(elements['[name=reason]'].value,'Texto preservado');assert.equal(elements['[name=expires_at]'].value,fd.get('expires_at'));
  conflict=false;fd.set('scope','demand');await dialog.save(fd);assert.equal(sent.at(-1).data.fingerprint,'new-fingerprint');assert.notEqual(sent.at(-1).data.request_id,sent[0].data.request_id);
  exactDecisionForm(d,{...x,can_product:false});assert.ok(!dialog.body.includes('Demandas deste produto'));
  fd.set('scope','product');await assert.rejects(dialog.save(fd),/alcance entre demandas/);
  fd.set('scope','demand');fd.set('item','7');await assert.rejects(dialog.save(fd),/Escolha o problema/);
  for(const [replaces,name] of [['revoked-decision','Redelimitar obrigação com a fonte atual'],['expired-then-revoked-decision','Renovar obrigação ainda pendente']]){
    exactDecisionForm(d,{...x,options:[{...option,name,replaces,resolution_only:true,reusable:false}]});
    assert.ok(dialog.body.includes(name)&&dialog.body.includes('A decisão anterior deve ser revogada')&&dialog.body.includes('mesmo quando expirada'));
    elements['[name=item]'].value='0';elements['[name=item]'].onchange();elements['[name=observation]'].value='0';elements['[name=action]'].value='ignore';elements['[name=scope]'].value='product';elements['[name=observation]'].onchange();
    assert.equal(elements['[name=action]'].value,'resolve');assert.equal(elements['[name=scope]'].value,'demand');
    for(const phrase of ['Não declara resolução','Nenhum teste é aceito ou dispensado','nova execução posterior completa'])assert.ok(elements['[data-exact-evidence]'].innerHTML.includes(phrase),phrase);
    fd.set('item','0');fd.set('action','resolve');fd.set('scope','demand');await dialog.save(fd);assert.equal(sent.at(-1).data.replaces,replaces);
    fd.set('action','ignore');await assert.rejects(dialog.save(fd),/redefinição da obrigação/);
  }
})().catch(err=>{console.error(err);process.exitCode=1;});
`
	if out, err := exec.Command(node, "-e", code+check).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

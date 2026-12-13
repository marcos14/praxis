package web

import (
	"os/exec"
	"strings"
	"testing"
)

func TestIncidentPresentationAndStaleDeclaration(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	source, _ := assets.ReadFile("app.js")
	js := strings.ReplaceAll(string(source), "\r\n", "\n")
	part := func(start, end string) string {
		a, b := strings.Index(js, start), strings.Index(js, end)
		if a < 0 || b < a {
			t.Fatal("incident presentation missing", start, end)
		}
		return js[a:b]
	}
	code := part("const sharedRoomEntry=", "function bindSharedRooms(") + part("function incidentEvidenceHTML(", "function recurringHTML(") + part("function registryDemandHTML(", "function coordinatorView(") + part("function updateIncident(", "function measureProposal(")
	check := `
const assert=require('assert');
const esc=s=>String(s??'').replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;');
const date=s=>s,demandHref=s=>'#/demands/'+s,count=(n,a,b)=>n+' '+(n===1?a:b),pxText=s=>'<p>'+esc(s)+'</p>',pxNotice=s=>'<p>'+s+'</p>';
let permissions=[];const can=p=>permissions.includes(p);
const one={id:'one',revision:2,text:'Falha A <script>',active:true,can_update:true,can_recover:true,status:'fixing',status_label:'Em correção',recovery_label:'Recuperação não comprovada',owner:'Ana',owner_backup:'Bia',demands:[{id:'demand',title:'Pedido'}],stops:3,first_at:'yesterday',component:{class_label:'Falha de caso',check:'Navegação',case_id:'caso-1',signature:'signature-A',failure_type:'assertion',resources:['base-teste'],identity_state:'observed',environment:{environment_version:'ambiente-v2'},evidence:{stage:'Testes',at:'today',commit_sha:'sha-A',truncated:true,artifacts:[{name:'cases.json',url:'/api/v1/runs/run/artifacts/cases.json'}]}},recovery:{criterion:'Caso passa integralmente',reason:'aguarda observação',target:{commit_sha:'sha-target',role:'target',by:'Ana',at:'now',demand_id:'demand'}},history:[{status_label:'Em correção',by:'Ana',at:'now',reason:'Ajustando teste'}]};
const two={...one,id:'two',text:'Falha B',status_label:'Encerrada por inatividade',active:false,component:{...one.component,signature:'signature-B'},recovery_label:'Encerrado por inatividade; recuperação não comprovada'};
two.history_omitted=4;
const html=registryDemandHTML({recurrings:[one,two],recurring_coverage:{components_total:5,components_truncated:true,unshared_components:1}});
for(const phrase of ['Incidentes desta parada (2)','Falha A &lt;script&gt;','Falha B','signature-A','signature-B','não elimina os bloqueios restantes','Encerrado por inatividade','ambiente-v2','base-teste','Caso passa integralmente','Destino','sha-target','Responsável: Ana','Substituto: Bia','Este resumo não comprova recuperação.','1 componente desta parada ainda não tem incidente compartilhado','lista de componentes é parcial (5 identificados)'])assert.ok(html.includes(phrase),phrase);
assert.ok(!html.includes('<script>'));assert.ok(html.includes('data-more="incident-history-one"')&&html.includes('data-more="incident-history-two"'));
assert.ok(html.includes('Histórico parcial: 4 transições anteriores omitidas'));
assert.ok(!html.includes('data-update-incident'),'viewer cannot update');
assert.equal(registryDemandHTML({recurrings:[],recurring:one}),'','plural empty is authoritative');
const legacy=registryDemandHTML({recurring:{...one,id:'old',component:null,recovery:null,recovery_label:'Histórico legado: recuperação não comprovada; causa precisa de delimitação'}});assert.ok(legacy.includes('Registro legado')&&legacy.includes('recuperação não comprovada'));
permissions=['products.manage'];assert.ok(incidentButtons(one).includes('data-update-incident'));assert.ok(!incidentButtons(one).includes('data-dismiss-recurring'));assert.equal(incidentButtons(two),'');
permissions=['coordinator.manage'];assert.ok(!incidentButtons(one).includes('data-update-incident'));assert.ok(incidentButtons(one).includes('data-dismiss-recurring'));
const select=(label,name,items,value)=>'<label>'+esc(label)+'<select name="'+name+'">'+items.map(([v,t])=>'<option value="'+esc(v)+'">'+esc(t)+'</option>').join('')+'</select></label>';
const area=(label,name,value,placeholder)=>'<label>'+esc(label)+'<textarea name="'+name+'">'+esc(value)+'</textarea></label>';
let dialog;const modal={};const status={value:'',options:[{value:'recovering'}],focus(){this.focused=true;}},reason={value:'Rascunho preservado'},notice={innerHTML:''},target={hidden:true},targetSelect={};
const $=s=>({'[name=status]':status,'[name=reason]':reason,'[data-incident-current]':notice,'[data-incident-target]':target}[s]);const $$=()=>[targetSelect];
const formDialog=(title,subtitle,body,save,button)=>{dialog={title,subtitle,body,save,button};};const toast=()=>{};
const sent=[];let conflict=true;const send=async(path,data)=>{sent.push({path,data});if(conflict){const err=new Error('o incidente mudou');err.status=409;err.response={incident:{...one,revision:3,status_label:'Mitigado',history:[{by:'Bia',at:'later',reason:'Cadastro atualizado'}]}};throw err;}return {message:'registrado'};};
(async()=>{
  permissions=['products.manage'];updateIncident(one);
  assert.ok(dialog.body.includes('não inicia execução')&&dialog.body.includes('somente uma execução posterior'));
  assert.ok(!dialog.body.includes('value="resolved"')&&!dialog.body.includes('value="recovering" selected'));
  const fd=new FormData();fd.set('status','recovering');fd.set('reason',reason.value);fd.set('demand_id','demand');fd.set('role','target');
  await assert.rejects(dialog.save(fd),/incidente mudou/);
  assert.equal(sent[0].data.revision,2);assert.equal(reason.value,'Rascunho preservado');assert.equal(status.value,'');assert.ok(notice.innerHTML.includes('Mitigado')&&notice.innerHTML.includes('Cadastro atualizado')&&notice.innerHTML.includes('Seu motivo foi preservado'));
  conflict=false;fd.set('status','fixing');await dialog.save(fd);assert.equal(sent[1].data.revision,3);assert.deepEqual(sent[1].data,{revision:3,status:'fixing',reason:'Rascunho preservado'});
  updateIncident({...one,can_recover:false});assert.ok(!dialog.body.includes('value="recovering"')&&!dialog.body.includes('data-incident-target'));
})().catch(err=>{console.error(err);process.exitCode=1;});
`
	if out, err := exec.Command(node, "-e", code+check).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

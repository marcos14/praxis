package web

import (
	"os/exec"
	"strings"
	"testing"
)

func TestPrerequisitesPanelKeepsEvidenceSeparateFromApproval(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	asset, _ := assets.ReadFile("app.js")
	js := strings.ReplaceAll(string(asset), "\r\n", "\n")
	start, end := strings.Index(js, "const prerequisiteStates="), strings.Index(js, "// Like the request, it is included or swapped only in the Backlog.")
	if start < 0 || end <= start {
		t.Fatal("prerequisite view functions missing")
	}
	setup := `
const assert=require('assert');
const esc=v=>String(v??'').replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;');
const date=v=>v,icon=()=>'',fileSize=n=>n+' bytes',area=(label,name)=>'<textarea name="'+name+'"></textarea>';
const pxPanel=(id,title,tag,action,body)=>'<section id="'+id+'"><h3>'+title+'</h3>'+tag+body+'</section>';
let permissions=[],ctx;const can=p=>permissions.includes(p),request=async()=>ctx,refresh=async()=>{},toast=()=>{},attachmentHint='Material visível a todos os leitores.';
const modal={innerHTML:'',open:false,showModal(){this.open=true},close(){this.open=false}},$=selector=>selector==='[data-refresh-prerequisites]'?{}:null,$$=()=>[];
`
	check := `
(async()=>{
const d={id:'d/1',status:'prerequisites_pending',title:'XML',prerequisites:{revision:4,state:'pending',items:[{id:'xml',kind:'file',reference:'<img src=x onerror=bad()>',reason:'Exemplo ausente',detail:'Aguardando arquivo'},{id:'db',kind:'database',reference:'ERP_TESTE',reason:'Base citada no pedido'}]},database_selection:{profile_id:'erp',reference:'ERP_TESTE'},supplements:[{item_ids:['xml'],attachment:{id:'s/1',name:'<script>bad()</script>.zip',by:'Ana',at:'hoje',files:1,size:12,entries:[{name:'entrada.xml',size:5}]}}]};
ctx={prerequisites:d.prerequisites,selection:d.database_selection,profiles:[{id:'erp',name:'ERP_TESTE',aliases:['HML'],env:['DB_PASSWORD'],env_id:'vault-never-render'}],supplements:d.supplements,ready:false,problems:['Base sem valor cadastrado']};
let html=prerequisitesHTML(d);
assert.ok(html.includes('PENDENTE')&&html.includes('Enviar material não resolve'));
assert.ok(html.includes('&lt;img src=x onerror=bad()&gt;')&&!html.includes('<img src=x'));
html=prerequisiteContextHTML(d,ctx);
assert.ok(html.includes('ERP_TESTE')&&html.includes('HML')&&html.includes('DB_PASSWORD'));
assert.ok(!html.includes('vault-never-render')&&!html.includes('<script>'));
assert.ok(html.includes('Enviado por Ana')&&html.includes('entrada.xml'));
assert.ok(html.includes('/demands/d%2F1/prerequisites/supplements/s%2F1'));
permissions=['demands.create'];await prerequisitesDialog(d);
assert.ok(modal.innerHTML.includes('id="prerequisite-upload"')&&!modal.innerHTML.includes('id="prerequisite-recheck"'));
assert.ok(modal.innerHTML.includes('Envie um ZIP com os arquivos solicitados'));
permissions=['demands.operate'];await prerequisitesDialog(d);
assert.ok(!modal.innerHTML.includes('id="prerequisite-upload"')&&modal.innerHTML.includes('id="prerequisite-recheck"'));
assert.ok(!modal.innerHTML.includes('id="prerequisite-dismiss"'));
permissions=['demands.decide'];await prerequisitesDialog(d);
assert.ok(modal.innerHTML.includes('id="prerequisite-dismiss"')&&modal.innerHTML.includes('value="xml"')&&modal.innerHTML.includes('não aprova a demanda'));
permissions=['demands.operate'];await prerequisitesDialog(d);
assert.ok(modal.innerHTML.includes('disabled>Conferir novamente'));
assert.equal(prerequisiteRecheckReady(ctx,''),false);
assert.equal(prerequisiteRecheckReady(ctx,'O XML está em exemplos/entrada.xml'),true);
assert.equal(prerequisiteRecheckReady({...ctx,prerequisites:{...ctx.prerequisites,last_text:'O XML está em exemplos/entrada.xml'}},'O XML está em exemplos/entrada.xml'),false);
ctx.ready=true;await prerequisitesDialog(d);
assert.ok(!modal.innerHTML.includes('disabled>Conferir novamente'));
assert.ok(modal.innerHTML.includes('não aprova nem conclui'));
ctx.prerequisites={...d.prerequisites,state:'checking'};permissions=['demands.create','demands.operate'];await prerequisitesDialog(d);
assert.ok(!modal.innerHTML.includes('id="prerequisite-upload"')&&!modal.innerHTML.includes('id="prerequisite-recheck"'));
assert.ok(modal.innerHTML.includes('Nova conferência solicitada'));
ctx.prerequisites=d.prerequisites;ctx.status='cancelled';await prerequisitesDialog(d);
assert.ok(!modal.innerHTML.includes('id="prerequisite-upload"')&&!modal.innerHTML.includes('id="prerequisite-recheck"'));
html=prerequisiteContextHTML(d,{...ctx,dismissed:[{item:{kind:'file',reference:'diff integral'},by:'Ana',at:'hoje',text:'<b>entrega da plataforma</b>'}]});
assert.ok(html.includes('Itens dispensados')&&html.includes('Dispensado por Ana')&&html.includes('&lt;b&gt;entrega')&&!html.includes('<b>entrega'));
html=prerequisiteContextHTML(d,{...ctx,selection:{...d.database_selection,origin:'request'},profiles:[{...ctx.profiles[0],default:true}]});
assert.ok(html.includes('selecionada automaticamente: citada no pedido')&&html.includes('base padrão do produto'));
html=prerequisitesHTML({...d,database_selection:{...d.database_selection,origin:'default'}});
assert.ok(html.includes('selecionada automaticamente: padrão do produto'));
html=prerequisitesHTML(d);
assert.ok(!html.includes('automaticamente')&&!prerequisiteContextHTML(d,ctx).includes('base padrão do produto'));
html=prerequisitesHTML({...d,prerequisites:{...d.prerequisites,state:'resolved'}});
assert.ok(html.includes('CONFERIDO')&&html.includes('não substitui os testes'));
})().catch(err=>{console.error(err);process.exitCode=1});
`
	if out, err := exec.Command(node, "-e", setup+js[start:end]+check).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

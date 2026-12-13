package web

import (
	"os/exec"
	"strings"
	"testing"
)

func TestProductHealthExplainsIncompleteEvidenceAndExplicitPolicy(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	source, _ := assets.ReadFile("app.js")
	js := strings.ReplaceAll(string(source), "\r\n", "\n")
	start, end := strings.Index(js, "const productHealthButton="), strings.Index(js, "function productsView(")
	if start < 0 || end < start {
		t.Fatal("health presentation missing")
	}
	buttonsStart, buttonsEnd := strings.Index(js, "const proposalButtons="), strings.Index(js, "function proposalCell(")
	measureStart, measureEnd := strings.Index(js, "function measureProposal("), strings.Index(js, "async function applyProposal(")
	if buttonsStart < 0 || buttonsEnd < buttonsStart || measureStart < 0 || measureEnd < measureStart {
		t.Fatal("measurement presentation missing")
	}
	check := `
const assert=require('assert');
const esc=s=>String(s??'').replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;');
const date=s=>s, demandHref=s=>'#/demands/'+s;
const caseDuration=c=>c.duration_ms+' ms'+(c.duration_complete?'':' · medição incompleta');
const caseResultsHTML=(r,id)=>r?'cases from '+esc(id):'';
const field=(label,name,value)=>'<label>'+esc(label)+'<input name="'+name+'" value="'+esc(value)+'"></label>';
const area=(label,name,value,placeholder)=>'<label>'+esc(label)+'<textarea name="'+name+'" placeholder="'+esc(placeholder)+'">'+esc(value)+'</textarea></label>';
const v={policy:{enabled:false},usage:{runs:1,seconds:300,global_runs:2,global_seconds:600,global_max_runs:32,global_max_seconds:28800},jobs:[{id:'job-1',run_id:'run-1',status:'incomplete',role:'target',result:'incomplete',reason:'<script>bad()</script>',created_at:'today',charge_seconds:300,actual_ms:1200,environment:{comparable:false,reason:'ambiente mutável'},checks:[{name:'Suíte',timed_out:true,duration_ms:1200,duration_complete:false,case_results:{}}]}]};
const html=productHealthHTML(v);
for(const phrase of ['Desligada','Execução incompleta','medição incompleta','não significa que todos os casos falharam','Ambiente não comparável','Nenhum resultado aprova demandas','300 s reservados','Provas pedidas explicitamente','cases from run-1','Identificação técnica'])assert.ok(html.includes(phrase),phrase);
assert.ok(!html.includes('<script>')&&html.includes('&lt;script&gt;'));
assert.ok(!html.includes('#/demands/job-1'),'job identity cannot be a demand');
const queued=productHealthJobHTML({id:'queued',status:'queued',not_before:'tomorrow',reason:'Aguardando orçamento',actual_ms:0});assert.ok(queued.includes('Próxima tentativa não antes de tomorrow')&&queued.includes('nenhuma duração observada'));
v.jobs[0].status='complete';v.jobs[0].result='negative';v.jobs[0].demand_id='real-demand';
const full=productHealthHTML(v);assert.ok(full.includes('Falha observada')&&full.includes('#/demands/real-demand'));
const fields=productHealthFields({});assert.ok(!fields.includes('checked'));assert.ok(fields.includes('name="health_version" value=""'));assert.ok(fields.includes('name="health_max_runs" value=""'));
for(const phrase of ['custo adicional','sem rede','sem curingas','Windows ainda indisponível'])assert.ok(fields.includes(phrase),phrase);
const fd=new FormData();assert.equal(productHealthData(fd).enabled,false);assert.equal(productHealthData(fd).environment_version,'');assert.equal(productHealthData(fd).max_runs_per_day,0);
fd.set('health_enabled','on');fd.set('health_version',' real-v1 ');fd.set('health_hermetic','on');fd.set('health_context_files','config/test.json\nfixtures/seed.sql\n');fd.set('health_max_runs','2');fd.set('health_max_seconds','600');fd.set('health_run_seconds','300');
assert.deepEqual(productHealthData(fd),{enabled:true,environment_version:'real-v1',hermetic:true,context_files:['config/test.json','fixtures/seed.sql'],max_runs_per_day:2,max_seconds_per_day:600,max_run_seconds:300,drift_hours:0});
const proposal={id:'proposal-1',product_id:'product-1',product:'Produto',text:'Medir suíte',measurement:true,can_decide:true,measurement_min_seconds:601,measurement_max_seconds:1200};
const buttons=proposalButtons(proposal);assert.ok(buttons.includes('Autorizar medição')&&!buttons.includes('Aplicar no cadastro'));
assert.ok(proposalButtons({...proposal,measurement_requirement:'Configure os tetos'}).includes(' disabled'));
assert.equal(proposalButtons({...proposal,can_decide:false}),'');
assert.ok(proposalButtons({...proposal,can_decide:false,measurement_job_id:'past-job'}).includes('data-health-job="past-job"'));
let dialog;const modal={},input={};const $=()=>input;
const formDialog=(title,sub,body,save,button)=>{dialog={title,sub,body,save,button}};
let sent;const send=async(path,body)=>{sent={path,body};return {message:'autorizada'}};const toast=()=>{};
measureProposal(proposal);assert.equal(dialog.button,'Autorizar medição');assert.ok(dialog.body.includes('Não altera o cadastro')&&dialog.body.includes('name="measurement_seconds" value=""'));
assert.equal(input.required,true);assert.equal(input.min,601);assert.equal(input.max,1200);
const measurement=new FormData();measurement.set('measurement_seconds','900');
dialog.save(measurement).then(()=>{assert.equal(sent.path,'/registry/proposals/proposal-1/measure');assert.deepEqual(sent.body,{seconds:900});}).catch(e=>{console.error(e);process.exitCode=1;});
`
	if out, err := exec.Command(node, "-e", js[start:end]+js[buttonsStart:buttonsEnd]+js[measureStart:measureEnd]+check).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

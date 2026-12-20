#!/usr/bin/env node
// Deterministic fixture used ONLY by the explicitly named test image.
import fs from 'node:fs';
import {execFileSync} from 'node:child_process';
const req=JSON.parse(fs.readFileSync('/input/request.json','utf8'));
const args=process.argv.slice(2);
// Same event formats as the real CLIs: Claude stream-json and Codex exec --json.
const emit=event=>console.log(JSON.stringify(event));
if(req.harness==='claude'){
  for(const flag of ['stream-json','--verbose','--json-schema'])if(!args.includes(flag))throw new Error('adapter did not pass '+flag);
  if(!args[args.indexOf('--allowedTools')+1].split(',').includes('Agent'))throw new Error('adapter did not allow the Agent tool');
  emit({type:'system',subtype:'init',cwd:'/workspace',session_id:'fixture',tools:['Bash','Read','Edit','Write'],model:'fixture'});
}else{
  if(!args.includes('--json'))throw new Error('adapter did not pass --json');
  if(!args.includes('features.multi_agent=true'))throw new Error('adapter did not enable subagents');
  emit({type:'thread.started',thread_id:'fixture'});
  emit({type:'turn.started'});
}
let step=0;
// parent: the delegation of the subagent doing the action. Claude streams it with
// parent_tool_use_id; Codex exec does not stream a subagent's actions at all.
function action(command,output,parent=null){
  const id='fixture_'+(++step);
  if(req.harness==='claude'){
    emit({type:'assistant',message:{role:'assistant',content:[{type:'tool_use',id,name:'Bash',input:{command,description:'fixture'}}]},parent_tool_use_id:parent,session_id:'fixture'});
    emit({type:'user',message:{role:'user',content:[{type:'tool_result',tool_use_id:id,content:output,is_error:false}]},parent_tool_use_id:parent,session_id:'fixture'});
  }else if(!parent){
    emit({type:'item.started',item:{id,type:'command_execution',command:`/bin/bash -lc '${command}'`,aggregated_output:'',exit_code:null,status:'in_progress'}});
    emit({type:'item.completed',item:{id,type:'command_execution',command:`/bin/bash -lc '${command}'`,aggregated_output:output,exit_code:0,status:'completed'}});
  }
}
// FAKE_PAUSA_MS (a product test variable) slows the subagents down, for watching them live.
const pause=()=>new Promise(r=>setTimeout(r,Number(process.env.FAKE_PAUSA_MS)||0));
// One subagent per plan phase: the Agent tool (Claude) or spawn_agent and wait (Codex).
async function subagent(title,work){
  const id='fixture_agent_'+(++step),thread='thread_'+id;
  if(req.harness==='claude'){
    emit({type:'assistant',message:{role:'assistant',content:[{type:'tool_use',id,name:'Agent',input:{description:title,prompt:title+': execute somente esta fase.',subagent_type:'general-purpose'}}]},parent_tool_use_id:null,session_id:'fixture'});
    emit({type:'user',message:{role:'user',content:[{type:'text',text:title+': execute somente esta fase.'}]},parent_tool_use_id:id,session_id:'fixture'});
  }else{
    const call={id,type:'collab_tool_call',tool:'spawn_agent',sender_thread_id:'fixture',receiver_thread_ids:[],prompt:title+'\nExecute somente esta fase.',agents_states:{},status:'in_progress'};
    emit({type:'item.started',item:call});
    emit({type:'item.completed',item:{...call,receiver_thread_ids:[thread],agents_states:{[thread]:{status:'running',message:null}},status:'completed'}});
  }
  await pause();
  const summary=await work(id);
  await pause();
  if(req.harness==='claude')emit({type:'user',message:{role:'user',content:[{type:'tool_result',tool_use_id:id,content:[{type:'text',text:summary},{type:'text',text:'agentId: '+id}]}]},parent_tool_use_id:null,session_id:'fixture'});
  else emit({type:'item.completed',item:{id:id+'_wait',type:'collab_tool_call',tool:'wait',sender_thread_id:'fixture',receiver_thread_ids:[thread],prompt:null,agents_states:{[thread]:{status:'completed',message:summary}},status:'completed'}});
}
let prompt='';
for await (const chunk of process.stdin) prompt+=chunk;
// The session of the stage (deploy/adapter.mjs): a real CLI keeps its conversation in its
// folder; this one keeps there the report it delivered. A reopening (Claude --resume, Codex
// exec resume) is a second process, in another container: it finds the report only if the
// folder outlived the first one, corrects what the controller refused, and delivers again
// without doing the stage.
const sessionStore=(req.harness==='claude'?process.env.CLAUDE_CONFIG_DIR:process.env.CODEX_HOME)+'/conversa.json';
const deliver=report=>{
  if(process.env.PRAXIS_SESSION)fs.writeFileSync(sessionStore,JSON.stringify(report));
  if(req.harness==='codex'){fs.writeFileSync('/out/report.json',JSON.stringify(report));emit({type:'turn.completed',usage:{input_tokens:0,output_tokens:0}});}
  else emit({type:'result',subtype:'success',is_error:false,num_turns:step+1,structured_output:report});
};
if(req.harness==='claude'?args.includes('--resume'):args[1]==='resume'){
  if(req.resume!=='1')throw new Error('reopening without the request of the controller');
  if(fs.existsSync('/out/report.json'))throw new Error('refused report still in the output');
  const report=JSON.parse(fs.readFileSync(sessionStore,'utf8'));
  // The time of the stage ended and its process was killed in the middle ([agente-sem-fim]):
  // the reopening delivers what the stage had proved until then, a defect it had found.
  if(prompt.includes('O TEMPO DESTA ETAPA ACABOU')){
    action('cat /out/evidencia-da-etapa.txt',fs.readFileSync('/out/evidencia-da-etapa.txt','utf8'));
    Object.assign(report,{verdict:'changes_requested',summary:'Parcial: a soma de negativos falhou; o restante do roteiro não foi conferido.',findings:['A soma de negativos devolve o valor errado.']});
    report.finding_details=[{id:'TST-01',title:'Soma de negativos',criterion:'A soma aceita negativos.',reproduce:'node --test',kind:'defect',state:'open',discovery:'regression',justification:'',evidence:'evidencia-da-etapa.txt'}];
    deliver(report);
    process.exit(0);
  }
  if(!prompt.includes('CORREÇÃO DO PARECER')||!prompt.includes('evidência do achado TST-01'))throw new Error('reopening without the refusal of the controller');
  action('cat /out/evidencia-da-etapa.txt',fs.readFileSync('/out/evidencia-da-etapa.txt','utf8'));
  report.finding_details[0].evidence='node --test';
  deliver(report);
  process.exit(0);
}
const checkpointMode=/\[checkpoint-mode:(blocked|json|restore)\]/.exec(prompt)?.[1];
if(process.env.PRAXIS_PROGRESS)fs.writeFileSync(process.env.PRAXIS_PROGRESS+'/andamento.md','Fixture executou a etapa '+req.stage+'; registro sem aprovação.\n');
if(req.stage==='development'&&checkpointMode==='restore'&&fs.readFileSync('/workspace/checkpoint-work.txt','utf8')!=='unfinished fixture work\n')throw new Error('controller did not restore development checkpoint');
// Inputs of the later phases, when the stage has them: listed in the activity, where the
// Docker tests look for them (attachment, repository guidance, Claude skills, test environment).
const inputs=['/input/anexos','/input/configuracao',(process.env.CLAUDE_CONFIG_DIR||'/nonexistent')+'/skills','/fontes'].filter(p=>fs.existsSync(p));
if(inputs.length)action('ls -R '+inputs.join(' '),execFileSync('ls',['-R',...inputs]).toString());
// Sources of consultation (/fontes/<slug>): the stage reads them as uid 1000 and cannot write
// in them (read-only mount). A source that accepts a write fails the stage.
if(fs.existsSync('/fontes'))for(const slug of fs.readdirSync('/fontes').sort()){
  const dir='/fontes/'+slug;
  const files=fs.readdirSync(dir,{recursive:true}).map(f=>dir+'/'+f).filter(f=>fs.statSync(f).isFile()).sort();
  action('id -u && cat '+files.join(' '),execFileSync('id',['-u']).toString()+files.map(f=>fs.readFileSync(f,'utf8')).join(''));
  for(const target of [dir+'/escrita-do-agente.txt',...files.slice(0,1)]){
    try{fs.appendFileSync(target,'gravado pelo agente\n');}catch(e){action('echo x >> '+target,'escrita recusada: '+e.code);continue;}
    throw new Error('fonte de consulta aceitou escrita: '+target);
  }
}
// Sources of compilation (decision 31, phase 4): at the path the prompt gives, from /workspace;
// read as uid 1000 and refused for writing, like the sources of consultation.
for(const [,rel] of prompt.matchAll(/Uso: compilação\. Fica em (\.\.\/[^ ]+) a partir do workspace/g)){
  const dir='/workspace/'+rel;
  const files=fs.readdirSync(dir,{recursive:true}).map(f=>dir+'/'+f).filter(f=>fs.statSync(f).isFile()).sort();
  action('id -u && cat '+files.join(' '),execFileSync('id',['-u']).toString()+files.map(f=>fs.readFileSync(f,'utf8')).join(''));
  for(const target of [dir+'/escrita-do-agente.txt',...files.slice(0,1)]){
    try{fs.appendFileSync(target,'gravado pelo agente\n');}catch(e){action('echo x >> '+target,'escrita recusada: '+e.code);continue;}
    throw new Error('fonte de compilação aceitou escrita: '+target);
  }
}
for(const name of Object.keys(process.env).filter(k=>k.startsWith('FIXTURE_')).sort())action('echo $'+name,process.env[name]);
const report={verdict:'passed',summary:'Fixture verificou o comportamento solicitado.',plan:[],assumptions:[],findings:[],evidence:[],tests:[],proposal:null,business_rule:null,unverifiable:[],prerequisites:{databases:[],files:[]}};
// A bug: the analysis and the review declare that the fix keeps the business rule.
if(['analysis','review'].includes(req.stage)&&prompt.includes('REGRA DE NEGÓCIO (CORREÇÃO)'))report.business_rule={changes:'no',current_rule:'A soma devolve a soma aritmética dos dois números.',source:'O próprio pedido.',change:'Não muda: a correção só faz o código cumprir a regra pedida.'};
// Linked demands (decision 31, phase 5): an analysis whose request carries [ligada:<slug>] declares
// the change in that source, unless the prompt says the demand already has a declaration.
if(req.stage==='analysis'){
  const m=/\[ligada:([a-z0-9-]+)\]/.exec(prompt);
  if(m&&prompt.includes('DEMANDA LIGADA')&&!prompt.includes('Não declare de novo'))report.linked_demand={source:m[1],title:'Contrato para a demanda de origem',contract:'Criar contrato.txt na raiz do repositório. [criar-arquivo:contrato.txt]',acceptance_criteria:['contrato.txt existe na raiz do repositório']};
}
// A plan in two phases: the development prompt then asks for one subagent per phase.
if(req.stage==='analysis')report.plan=['Fase 1 - Soma: Implementar soma e testar entradas positivas e negativas em sum.cjs; independente; pronta quando sum(2,3) for 5.','Fase 2 - Testes: teste unitário em unit.test.cjs; depende da fase 1; pronta quando node --test passar.'];
if(req.stage==='development'){
  fs.writeFileSync('/workspace/.gitignore','node_modules/\n');
  fs.mkdirSync('/workspace/node_modules/.bin',{recursive:true});
  fs.writeFileSync('/workspace/node_modules/dependency.cjs','// ignored dependency\n');
  fs.symlinkSync('../dependency.cjs','/workspace/node_modules/.bin/dependency');
  const sum=()=>fs.writeFileSync('/workspace/sum.cjs','exports.sum = (a,b) => a+b;\n');
  const unit=()=>fs.writeFileSync('/workspace/unit.test.cjs',"const {test}=require('node:test');const assert=require('node:assert/strict');const {sum}=require('./sum.cjs');test('soma',()=>assert.equal(sum(2,3),5));\n");
  if(prompt.includes('EXECUÇÃO EM FASES')){
    await subagent('Fase 1 - Soma',async id=>{sum();action('node -e "console.log(require(\'./sum.cjs\').sum(2,3))"',execFileSync('node',['-e',"console.log(require('./sum.cjs').sum(2,3))"],{cwd:'/workspace'}).toString(),id);return 'Fase 1 concluída: sum.cjs criado; sum(2,3) = 5.';});
    await subagent('Fase 2 - Testes',async id=>{unit();await pause();action('node --test',execFileSync('node',['--test'],{cwd:'/workspace'}).toString(),id);return 'Fase 2 concluída: unit.test.cjs passou.';});
  }else{sum();unit();}
  // A linked demand creates what the contract of its request asks for ([criar-arquivo:<name>]).
  if(prompt.includes('Demanda ligada: a análise da demanda'))for(const [,name] of prompt.matchAll(/\[criar-arquivo:([\w.-]+)\]/g)){
    fs.writeFileSync('/workspace/'+name,'contrato entregue pela demanda ligada\n');action('echo contrato > '+name,'criado');
  }
  // The demand of origin reads what only the commit of its linked demand has ([ler-fonte:<slug>/<file>]).
  for(const [,file] of prompt.matchAll(/\[ler-fonte:([\w./-]+)\]/g)){
    const path='/fontes/'+file;
    if(!fs.existsSync(path))throw new Error('fonte sem o arquivo da demanda ligada: '+path);
    action('cat '+path,fs.readFileSync(path,'utf8'));
  }
  // The stage agent verifies the integrated result itself.
  action('node --test',execFileSync('node',['--test'],{cwd:'/workspace'}).toString());
}
if(req.stage==='testing'){
  if(prompt.includes('Implementar soma e testar'))throw new Error('Analysis context leaked to independent tester');
  fs.writeFileSync('/workspace/independent.test.cjs',"const {test}=require('node:test');const assert=require('node:assert/strict');const {sum}=require('./sum.cjs');test('negativos e zero',()=>{assert.equal(sum(-2,2),0);assert.equal(sum(0,0),0)});\n");
  action('node --test',execFileSync('node',['--test'],{cwd:'/workspace'}).toString());
  report.tests=[{name:'Node unit tests',command:'node --test',status:'passed'}];
  // A web product (playwright.config.js): the tester also runs passing navigation cases with the
  // platform tool, whose evidence goes to /out/navegar.
  if(fs.existsSync('/workspace/playwright.config.js')){
    const cmd=['executar','--grep','abre|inclui','--lento','400'];
    action('navegar '+cmd.join(' '),execFileSync('navegar',cmd,{cwd:'/workspace'}).toString());
    report.tests.push({name:'Navegação web',command:'navegar '+cmd.join(' '),status:'passed'});
  }
  report.evidence=[{criterion:'Somar números',action:'node --test: positivos, negativos e zero',result:'Todos os testes passaram',artifact:''}];
  // [agente-sem-fim] in the request: the tester writes its evidence and never delivers; only
  // the time limit of the stage ends it. The conversation it keeps is what a reopening finds.
  if(prompt.includes('[agente-sem-fim]')){
    fs.writeFileSync('/out/evidencia-da-etapa.txt','evidência escrita antes de o tempo acabar\n');
    if(process.env.PRAXIS_SESSION)fs.writeFileSync(sessionStore,JSON.stringify(report));
    await new Promise(()=>setInterval(()=>{},1000));
  }
  // [parecer-recusado] in the request: the tester confirms a finding with an evidence that
  // names no test and no artifact of the report, which the controller refuses.
  if(prompt.includes('[parecer-recusado]')){
    fs.writeFileSync('/out/evidencia-da-etapa.txt','evidência escrita pela etapa, antes da recusa\n');
    report.finding_details=[{id:'TST-01',title:'Soma de negativos',criterion:'A soma aceita negativos.',reproduce:'node --test',kind:'defect',state:'confirmed',discovery:'regression',justification:'',evidence:'saida/que-nao-existe.log'}];
  }
}
if(req.stage==='review'){
  if(prompt.includes('Implementar soma e testar'))throw new Error('Analysis context leaked to reviewer');
  const patch=fs.readFileSync('/input/change.patch','utf8');
  if(!patch.includes('exports.sum'))throw new Error('Missing implementation diff');
  report.evidence=[{criterion:'Soma implementada e testada',action:'Inspeção do código e diff',result:'Implementação presente com testes independentes',artifact:''}];
}
if(req.harness==='codex'){
  if(req.stage==='development'&&checkpointMode){
    fs.writeFileSync('/workspace/checkpoint-work.txt','unfinished fixture work\n');
    execFileSync('git',['add','-N','.'],{cwd:'/workspace'});
    fs.writeFileSync(process.env.PRAXIS_PROGRESS+'/parcial.patch',execFileSync('git',['diff','--binary'],{cwd:'/workspace'}));
    if(checkpointMode==='blocked')report.verdict='blocked';
  }
  if(req.stage==='development'&&checkpointMode==='json'){
    fs.writeFileSync('/out/report.json','{invalid report');
    emit({type:'turn.completed',usage:{input_tokens:0,output_tokens:0}});
  }else deliver(report);
}else deliver(report);

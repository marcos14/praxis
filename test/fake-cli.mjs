#!/usr/bin/env node
// Deterministic fixture used ONLY by the explicitly named test image.
import fs from 'node:fs';
import crypto from 'node:crypto';
import {execFileSync} from 'node:child_process';
const req=JSON.parse(fs.readFileSync('/input/request.json','utf8'));
const args=process.argv.slice(2);
// Same event formats as the real CLIs: Claude stream-json and Codex exec --json.
const emit=event=>console.log(JSON.stringify(event));
// The conversation of the role (decision 89): a real CLI keeps it in its folder (CLAUDE_CONFIG_DIR,
// CODEX_HOME); this one keeps there the turns it had (conversa.log) and the id of the conversation.
// A resumption (Claude --resume, Codex exec resume) of a conversation the folder does not have fails
// before any event, as the real CLIs do; the adapter then tries a new one with the whole prompt.
const home=req.harness==='claude'?process.env.CLAUDE_CONFIG_DIR:process.env.CODEX_HOME;
const convFile=home+'/conversa.log';
const resuming=req.harness==='claude'?args.includes('--resume'):args[1]==='resume';
const argId=req.harness==='claude'?(args[args.indexOf(resuming?'--resume':'--session-id')+1]||'fixture'):resuming?args[args.length-2]:'';
const turns=fs.existsSync(convFile)?fs.readFileSync(convFile,'utf8').trim().split('\n').filter(Boolean).map(l=>JSON.parse(l)):[];
// /cache/sem-cota (planted by a test in the cache of the role): every attempt fails before any
// work, like an account without use left.
if(fs.existsSync('/cache/sem-cota')){process.stderr.write('usage limit reached, try again in 2 hours\n');process.exit(1);}
if(resuming&&process.env.PRAXIS_SESSION&&(!turns.length||turns[0].id!==argId)){process.stderr.write('No conversation found with session ID: '+argId+'\n');process.exit(1);}
// The provider verifies the reasoning a conversation keeps (Codex: encrypted_content; Claude Code: the
// signature of a thinking block): a block changed by one byte makes the resumption fail before any
// work, as the real servers do (seen in production). The block holds what the generic pattern of
// keys of the log would take ("Sk-" and 20 characters of base64), so a mask that applied it to the
// conversation breaks it here.
const sealed=()=>{const body='gAAAAABn'+crypto.randomBytes(24).toString('base64url')+'Sk-'+crypto.randomBytes(15).toString('base64url')+crypto.randomBytes(24).toString('base64url');return body+'.'+crypto.createHash('sha256').update(body).digest('hex').slice(0,16);};
const intact=b=>{const i=(b||'').lastIndexOf('.');return i>0&&crypto.createHash('sha256').update(b.slice(0,i)).digest('hex').slice(0,16)===b.slice(i+1);};
if(resuming&&process.env.PRAXIS_SESSION&&turns.some(t=>t.reasoning&&!intact(t.reasoning.encrypted_content||t.reasoning.signature))){
  process.stderr.write(req.harness==='codex'?'The encrypted content for item rs_fixture could not be verified. Reason: reasoning hydration failed\n':'messages.1.content.0: Invalid `signature` in `thinking` block\n');
  process.exit(1);
}
const sessionId=resuming?argId:req.harness==='claude'?argId:crypto.randomUUID();
if(req.harness==='claude'){
  for(const flag of ['stream-json','--verbose','--json-schema'])if(!args.includes(flag))throw new Error('adapter did not pass '+flag);
  if(!args[args.indexOf('--allowedTools')+1].split(',').includes('Agent'))throw new Error('adapter did not allow the Agent tool');
  // The web tools go only with the privacy option of the product (decision 109).
  const web=args[args.indexOf('--allowedTools')+1].split(',').filter(t=>t==='WebSearch'||t==='WebFetch');
  if(web.length!==(req.web_search==='1'?2:0))throw new Error('adapter did not follow the web search option: '+web.join(','));
  emit({type:'system',subtype:'init',cwd:'/workspace',session_id:sessionId,tools:['Bash','Read','Edit','Write'],model:'fixture'});
  // The context of the first call: what the conversation already had, as the real CLI reports it.
  emit({type:'assistant',message:{role:'assistant',content:[{type:'text',text:'Contexto carregado.'}],usage:{input_tokens:10,cache_read_input_tokens:1000*turns.length,cache_creation_input_tokens:0,output_tokens:1}},parent_tool_use_id:null,session_id:sessionId});
}else{
  if(!args.includes('--json'))throw new Error('adapter did not pass --json');
  if(!args.includes('features.multi_agent=true'))throw new Error('adapter did not enable subagents');
  emit({type:'thread.started',thread_id:sessionId});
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
// A finding with the ground of the rule of what returns the demand (decision 92), as the strict schema
// asks it: every field present, the ones of another basis empty.
function grounded(id,over){
  const f={id,title:'Soma de negativos',criterion:'A soma aceita negativos.',reproduce:'node -e "require(\'./sum.cjs\').sum(-2,-3)"',kind:'defect',state:'open',discovery:'late_discovery',justification:'',evidence:'reproducao.txt',
    basis:'criterion',criterion_id:'CA1',base_evidence:'',usage:'',location:''};
  if(id==='REG-01')Object.assign(f,{discovery:'regression',basis:'regression',criterion_id:'',base_evidence:'base.txt',usage:has('regressao-uso')?'pedido: a soma de dois números aceita negativos':''});
  return Object.assign(f,over);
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
// Every turn of the conversation is recorded, with the markers of the request it saw, so a later
// entry of the role that receives only the prompt of return still knows them.
const markers=[...new Set([...turns.flatMap(t=>t.markers||[]),...[...prompt.matchAll(/\[([a-z-]+)\]/g)].map(m=>m[1])])];
const has=m=>markers.includes(m);
// The evidence book of the demand (decision 94), when the stage has it: the proofs of each criterion.
const book=fs.existsSync('/input/livro.json')?JSON.parse(fs.readFileSync('/input/livro.json','utf8')):null;
const proofItem=(id,basis,ref,testFile,how)=>({criterion:id+': '+(book.criteria.find(c=>c.id===id)?.text||''),action:how,result:'Comprovado',artifact:'',criterion_id:id,basis,ref,test_file:testFile||''});
const citable=c=>c.proofs.slice().reverse().find(p=>p.citable);
if(process.env.PRAXIS_SESSION){
  fs.mkdirSync(home,{recursive:true});
  fs.appendFileSync(convFile,JSON.stringify({id:sessionId,stage:req.stage,mode:req.resume==='1'?'repair':resuming?'continue':'new',markers,
    reasoning:req.harness==='codex'?{type:'reasoning',summary:[],encrypted_content:sealed()}:{type:'thinking',thinking:'Pensando na etapa.',signature:sealed()},
    // A value of the test environment that reaches the conversation (FIXTURE_SEGREDO): the controller masks it at rest.
    ...(process.env.FIXTURE_SEGREDO?{eco:'segredo '+process.env.FIXTURE_SEGREDO}:{})})+'\n');
}
const conversation=()=>turns.map((t,i)=>`${i+1}. ${t.stage} (${t.mode})`).join('\n')||'(vazia)';
// The triage of a card. The deep one (decision 114) works in the code of the product, takes a capture,
// uses the test environment and the skills, searches the internet when it has it and delivers the
// dossier; its session is reopened to correct the report or to deliver what there is. The other one
// (decision 36) only reads its sources.
if(req.stage==='triage'){
  const deep=JSON.stringify(args).includes('user_story');
  const answer={verdict:'passed',summary:'Pede um filtro que o produto não tem.',findings:[],triage:{alternative:{exists:'no',what:'',where:'',how:'',gaps:''},
    grades:[...prompt.matchAll(/^- ([a-z][a-z0-9_]*) \(/gm)].map(m=>({criterion:m[1],grade:4,reason:'Nota da fixture.'})),impacted:[]}};
  const finish=report=>{
    if(process.env.PRAXIS_SESSION)fs.writeFileSync(sessionStore,JSON.stringify(report));
    if(req.harness==='codex'){fs.writeFileSync('/out/report.json',JSON.stringify(report));emit({type:'turn.completed',usage:{input_tokens:0,output_tokens:0}});}
    else emit({type:'result',subtype:'success',is_error:false,num_turns:step+1,total_cost_usd:0.25,structured_output:report});
    process.exit(0);
  };
  if(!deep){
    if(process.env.PRAXIS_SESSION||Object.keys(process.env).some(k=>k.startsWith('FIXTURE_'))||fs.readdirSync('/workspace').length)throw new Error('the triage of decision 36 received what only the deep one has');
    action('ls /fontes',fs.readdirSync('/fontes').join('\n'));
    finish(answer);
  }
  if(req.resume==='1'){
    const kept=JSON.parse(fs.readFileSync(sessionStore,'utf8')),dossier=kept.triage.dossier;
    if(prompt.startsWith('O TEMPO DESTA TRIAGEM ACABOU')){
      action('ls /out/telas',fs.readdirSync('/out/telas').join('\n'));
      dossier.answers.find(a=>a.topic==='benchmark').gap='O tempo acabou antes da comparação.';
    }else{
      if(!prompt.startsWith('CORREÇÃO DO PARECER DA TRIAGEM')||!prompt.includes('requirements está vazio')||!prompt.includes('captura de tela número 1'))throw new Error('reopening without the refusals of the controller');
      dossier.requirements=['Filtrar por período.'];
      dossier.answers.find(a=>a.topic==='current').sources[0].file='telas/lista.png';
    }
    finish(kept);
  }
  if(!fs.existsSync('/workspace/README.md'))throw new Error('the deep triage has no code');
  fs.appendFileSync('/workspace/README.md','rascunho da triagem\n');
  const given=['/input/configuracao',(process.env.CLAUDE_CONFIG_DIR||'/nonexistent')+'/skills'].filter(p=>fs.existsSync(p));
  if(given.length)action('ls -R '+given.join(' '),execFileSync('ls',['-R',...given]).toString());
  for(const name of Object.keys(process.env).filter(k=>k.startsWith('FIXTURE_')).sort())action('echo $'+name,process.env[name]);
  fs.mkdirSync('/out/telas',{recursive:true});
  const today=new Date().toISOString().slice(0,10),sources=[{kind:'code',ref:'README.md',url:'',effective_date:'',consulted_at:'',file:''}];
  const screen=file=>({kind:'screen',ref:'Lista de pedidos',url:'',effective_date:'',consulted_at:'',file});
  let capture='telas/lista.png',seen='';
  if(prompt.includes('RODADA DE APROFUNDAMENTO')){
    // The round before: its report and its captures, cited by the names it gives them.
    const before=JSON.parse(fs.readFileSync('/input/dossie/parecer-anterior.json','utf8'));
    capture=before.triage.dossier.answers.find(a=>a.topic==='current').sources.find(s=>s.kind==='screen').file;
    if(!fs.readFileSync('/input/dossie/capturas/'+capture).subarray(1,4).equals(Buffer.from('PNG')))throw new Error('the capture of the round before is not an image');
    if(fs.existsSync('/out/'+capture))throw new Error('the output is of the round before');
    seen=' Parecer anterior lido: '+before.summary;
  }else fs.writeFileSync('/out/'+capture,Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==','base64'));
  if(req.web_search==='1'){
    const query='norma de exemplo'+(has('funda-vaza')?' '+process.env.FIXTURE_BASE:'');
    emit({type:'assistant',message:{role:'assistant',content:[{type:'tool_use',id:'web',name:'WebSearch',input:{query}}]},parent_tool_use_id:null,session_id:sessionId});
    emit({type:'user',message:{role:'user',content:[{type:'tool_result',tool_use_id:'web',content:'Resultado de exemplo.',is_error:false}]},parent_tool_use_id:null,session_id:sessionId});
  }
  const web=n=>({kind:'web',ref:'Sistema '+n,url:'https://sistema-'+n+'.example/doc',effective_date:'',consulted_at:today,file:''});
  answer.triage.dossier={
    answers:['request','history','current','impact','journey','product','dependencies','benchmark','client'].map(topic=>({topic,text:'Resposta da fixture.'+(topic==='request'?seen+(process.env.FIXTURE_BASE?' Base '+process.env.FIXTURE_BASE+'.':''):''),
      gap:topic==='benchmark'&&req.web_search!=='1'?'A internet está desligada na triagem deste produto.':'',
      sources:topic==='current'?[screen(has('funda-recusada')?'telas/nao-existe.png':capture)]:topic==='benchmark'?(req.web_search==='1'?[web('a'),web('b')]:[]):sources})),
    impact:{clients:'12 clientes',share:'4% da base',period:'últimos 12 meses'},
    proposal:{text:'Acrescentar o filtro.',discarded:[{option:'Relatório novo',reason:'Repete o que existe.'}]},
    user_story:{who:'vendedor',what:'filtrar por período',why:'achar o pedido'},
    requirements:has('funda-recusada')?[]:['Filtrar por período.'],acceptance_criteria:['A lista mostra só o período.'],routines:['Lista de pedidos'],risks:['Consulta mais lenta.'],
    classification:{action:'backlog',reason:'Vários pediram.'},nature:{kind:'improvement',reason:'Não há norma.'},effort:{text:'Sem pedido parecido.',references:[]},
    questions:[{question:'Qual período é o padrão?',known:'Hoje não há filtro.',changes:'O valor inicial do filtro.'}],gaps:[],databases:[]};
  // [funda-sem-fim]: only the time limit ends it; what it had stays in the conversation.
  if(has('funda-sem-fim')){
    if(process.env.PRAXIS_SESSION)fs.writeFileSync(sessionStore,JSON.stringify(answer));
    await new Promise(()=>setInterval(()=>{},1000));
  }
  finish(answer);
}
if(resuming&&req.resume!=='1'){
  // The next stage of the role in the same conversation (decision 89): the prompt of return only.
  if(req.session_mode!=='continue')throw new Error('resumption without the request of the controller');
  if(!prompt.startsWith('VOLTA À DEMANDA'))throw new Error('resumption without the prompt of return');
  if(!fs.existsSync('/input/prompt-full.txt'))throw new Error('resumption without the whole prompt to fall back to');
  if(prompt.includes('volta.patch')&&!fs.existsSync('/input/volta.patch'))throw new Error('prompt names volta.patch, which is not in the input');
  action('lembrar a conversa',conversation());
}
if(!resuming&&process.env.PRAXIS_SESSION&&prompt.startsWith('VOLTA À DEMANDA'))throw new Error('a new conversation received the prompt of return');
if(resuming&&req.resume==='1'){
  if(fs.existsSync('/out/report.json'))throw new Error('refused report still in the output');
  const report=JSON.parse(fs.readFileSync(sessionStore,'utf8'));
  // The time of the stage ended and its process was killed in the middle ([agente-sem-fim]):
  // the reopening delivers what the stage had proved until then, a defect it had found.
  if(prompt.includes('O TEMPO DESTA ETAPA ACABOU')){
    action('cat /out/evidencia-da-etapa.txt',fs.readFileSync('/out/evidencia-da-etapa.txt','utf8'));
    // [parcial-bloqueado] (decision 100): the partial report only says the agent did not finish, with a
    // criterion it could not verify here (already accepted on the demand): the stage ends by its verdict.
    if(has('parcial-bloqueado')){
      Object.assign(report,{verdict:'blocked',summary:'Entrega parcial: o tempo da etapa acabou antes do roteiro inteiro.',findings:[],finding_details:[],
        unverifiable:[{criterion:'CA1',needs:'physical_peripheral',tried:'a tela',proven:'a soma pelo teste'}]});
      deliver(report);
      process.exit(0);
    }
    Object.assign(report,{verdict:'changes_requested',summary:'Parcial: a soma de negativos falhou; o restante do roteiro não foi conferido.',findings:['A soma de negativos devolve o valor errado.']});
    report.finding_details=[{id:'TST-01',title:'Soma de negativos',criterion:'A soma aceita negativos.',reproduce:'node --test',kind:'defect',state:'open',discovery:'regression',justification:'',evidence:'evidencia-da-etapa.txt',
      basis:'criterion',criterion_id:'CA1',base_evidence:'',usage:'',location:''}];
    deliver(report);
    process.exit(0);
  }
  // Decision 95: a stage that stopped only for a problem older than the demand ([anterior-para]) is
  // asked to go on; it delivers the same report approved, with the problem still declared.
  if(prompt.includes('não para a etapa')){
    if(!prompt.includes('CORREÇÃO DO PARECER')||!report.preexisting?.length)throw new Error('reopening without the refusal of the controller');
    report.verdict='passed';
    report.summary='Avaliação completa; o problema anterior à demanda segue declarado, sem parar a etapa.';
    deliver(report);
    process.exit(0);
  }
  // The rule of what returns the demand (decision 92) refused a report that asks for corrections
  // with no finding that has a ground: the tester registers them as observations and approves, or
  // ([achado-sem-base-insiste]) delivers the same report again until the corrections end.
  if(prompt.includes('regra de convergência')){
    if(!prompt.includes('CORREÇÃO DO PARECER'))throw new Error('reopening without the refusal of the controller');
    if(!has('achado-sem-base-insiste')){
      Object.assign(report,{verdict:'passed',summary:'Nenhum achado viola critério de aceite nem é regressão no uso conhecido do produto: registrados como observação.'});
      report.findings=report.findings.map(f=>f.replace('[DEFEITO]','[OBSERVAÇÃO]'));
      report.finding_details=report.finding_details.map(f=>({...f,kind:'observation',justification:'Não viola critério de aceite nem é regressão no uso conhecido do produto.'}));
    }
    deliver(report);
    process.exit(0);
  }
  if(!prompt.includes('CORREÇÃO DO PARECER')||!prompt.includes('evidência do achado TST-01'))throw new Error('reopening without the refusal of the controller');
  // [parecer-sempre-recusado] (decision 100): the correction delivers the same refused report, until the
  // corrections end; the stage stops for a person, with no automatic re-entry.
  if(has('parecer-sempre-recusado')){deliver(report);process.exit(0);}
  action('cat /out/evidencia-da-etapa.txt',fs.readFileSync('/out/evidencia-da-etapa.txt','utf8'));
  report.finding_details[0].evidence='node --test';
  deliver(report);
  process.exit(0);
}
const checkpointMode=/\[checkpoint-mode:(blocked|json|restore)\]/.exec(prompt)?.[1];
// Decision 100. [harness-morto]: the first development of the demand waits to be killed from outside
// (the test stops its container); the notes of the stage (the only file of them that outlives the entry)
// say it already happened, so the re-entry works. [harness-cai-sempre]: every development ends with an
// error before its report.
const notesOf=()=>{try{return fs.readFileSync(process.env.PRAXIS_PROGRESS+'/andamento.md','utf8')}catch{return ''}};
if(req.stage==='development'&&has('harness-morto')&&process.env.PRAXIS_PROGRESS&&!notesOf().includes('harness-morto')){
  fs.writeFileSync(process.env.PRAXIS_PROGRESS+'/andamento.md',notesOf()+'harness-morto: a primeira entrada foi interrompida aqui.\n');
  action('echo trabalhando','trabalhando');
  await new Promise(()=>setInterval(()=>{},1000));
}
if(req.stage==='development'&&has('harness-cai-sempre')){process.stderr.write('fixture: harness caiu antes do parecer\n');process.exit(1);}
// The re-entry after the time limit (decision 100) is told so.
if(prompt.includes('RETOMADA DEPOIS DO LIMITE DE TEMPO'))action('retomada','continua de onde a entrada anterior parou');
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
// The arbiter of a finding (decision 98): it reads the diff and the evidence of the finding and decides
// in the closed schema. [arbitro-derruba]: the finding does not hold; otherwise it holds.
if(req.stage==='coordination'&&prompt.includes('Você é o árbitro de um achado')){
  if(process.env.PRAXIS_SESSION&&turns.length)throw new Error('the arbiter continued a conversation');
  const crit=(prompt.match(/arbitration\.criterion_id: ([A-Z0-9-]+)\./)||[])[1]||'';
  const dir='/input/dossie/achado';
  const files=fs.existsSync(dir)?fs.readdirSync(dir).sort():[];
  if(!files.length)throw new Error('arbiter without the evidence of the finding');
  if(!fs.readFileSync('/input/change.patch','utf8').includes('exports.sum'))throw new Error('arbiter without the diff');
  if(!prompt.includes('DEVOLUÇÕES PELO CRITÉRIO'))throw new Error('arbiter without the returns by the criterion');
  action('cat '+dir+'/*',files.map(f=>fs.readFileSync(dir+'/'+f,'utf8')).join(''));
  try{fs.writeFileSync('/fontes/'+fs.readdirSync('/fontes')[0]+'/arbitro.txt','x');throw new Error('the arbiter could write the code');}catch(e){if(e.message.startsWith('the arbiter'))throw e;}
  const holds=!has('arbitro-derruba');
  deliver({verdict:'passed',summary:holds?'O achado vale pelo critério.':'O achado não vale pelo critério.',findings:[],
    arbitration:{holds,criterion_id:crit,reason:holds?'O critério '+crit+' pede o comportamento e a evidência mostra a falha no candidato.':'O critério '+crit+' só pede que a soma aceite negativos; o achado exige outra regra, que o texto não pede.',
      missing:holds?'Documentar no topo de sum.cjs que a soma aceita negativos, conferível com head -1 sum.cjs.':'',evidence:['input/dossie/achado/'+files[0],'sum.cjs:1']}});
  await new Promise(r=>process.stdout.write('',r));
  process.exit(0);
}
// A bug: the analysis and the review declare that the fix keeps the business rule.
if(['analysis','review'].includes(req.stage)&&prompt.includes('REGRA DE NEGÓCIO (CORREÇÃO)'))report.business_rule={changes:'no',current_rule:'A soma devolve a soma aritmética dos dois números.',source:'O próprio pedido.',change:'Não muda: a correção só faz o código cumprir a regra pedida.'};
// The contract of the analysis (decision 99): the analysis under it answers its questions (none by
// default); development its premises. [contrato]: the analysis of the fix declares a rule change, a
// criterion the platform cannot verify and a question, all at once; development reads the answers and
// assumes one thing; testing and review read the premise, and the review flags the accepted rule again.
const printer={criterion:'O comprovante sai na impressora térmica da loja',needs:'physical_peripheral',tried:'Gerar o arquivo de impressão da soma.',proven:'O arquivo de impressão sai com a soma em 80 colunas.'};
if(req.stage==='analysis'&&prompt.includes('CONTRATO DA DEMANDA')){
  report.questions=[];
  if(has('contrato')){
    if(prompt.includes('REGRA DE NEGÓCIO (CORREÇÃO)'))report.business_rule={changes:'yes',current_rule:'A soma recusa negativos.',source:'A rotina da soma.',change:'A soma passa a aceitar negativos.'};
    report.unverifiable=[printer];
    report.questions=[{question:'A soma de negativos aparece no comprovante com sinal ou entre parênteses?',options:[{id:'sinal',text:'Com sinal de menos',effect:'o comprovante mostra -5'},{id:'parenteses',text:'Entre parênteses',effect:'o comprovante mostra (5)'}],recommended:'sinal',assumes:'o comprovante mostra o sinal de menos',searched:'pedido, critérios, instruções do repositório e sum.cjs'}];
  }
}
if(req.stage==='development'&&prompt.includes('ASSUMIDO DEPOIS DA ANÁLISE')){
  report.premises=[];
  if(has('contrato')){
    if(!prompt.includes('CONTRATO DA ANÁLISE')||!prompt.includes('Entre parênteses')||!prompt.includes('O financeiro prefere parênteses.'))throw new Error('development without the answers of the contract');
    report.premises=[{premise:'O zero sai sem sinal no comprovante',why:'Nem o pedido nem o contrato dizem como o zero aparece.',scope:false}];
  }
}
if(['testing','review'].includes(req.stage)&&has('contrato')){
  if(!prompt.includes('ASSUMIDO DEPOIS DA ANÁLISE')||!prompt.includes('PD1 (ciclo 1): O zero sai sem sinal'))throw new Error(req.stage+' without the premises of development');
  if(!prompt.includes('CRITÉRIOS ACEITOS SEM VERIFICAÇÃO'))throw new Error(req.stage+' without the criterion accepted in the contract');
  report.unverifiable=[printer];
  if(req.stage==='review'&&prompt.includes('REGRA DE NEGÓCIO (CORREÇÃO)'))report.business_rule={changes:'yes',current_rule:'A soma recusa negativos.',source:'O diff de sum.cjs.',change:'A soma passa a aceitar negativos.'};
}
// Linked demands (decision 31, phase 5): an analysis whose request carries [ligada:<slug>] declares
// the change in that source, unless the prompt says the demand already has a declaration.
if(req.stage==='analysis'){
  const m=/\[ligada:([a-z0-9-]+)\]/.exec(prompt);
  if(m&&prompt.includes('DEMANDA LIGADA')&&!prompt.includes('Não declare de novo'))report.linked_demand={source:m[1],title:'Contrato para a demanda de origem',contract:'Criar contrato.txt na raiz do repositório. [criar-arquivo:contrato.txt]',acceptance_criteria:['contrato.txt existe na raiz do repositório']};
}
// A plan in two phases: the development prompt then asks for one subagent per phase.
if(req.stage==='analysis')report.plan=['Fase 1 - Soma: Implementar soma e testar entradas positivas e negativas em sum.cjs; independente; pronta quando sum(2,3) for 5.','Fase 2 - Testes: teste unitário em unit.test.cjs; depende da fase 1; pronta quando node --test passar.'];
// The bench of the role (decision 90): what git ignores in its workspace and its cache stay
// between its entries. Each role writes its own and says what it found.
if(process.env.PRAXIS_CACHE){
  const mark=process.env.PRAXIS_CACHE+'/marca';
  action('cat '+mark,fs.existsSync(mark)?fs.readFileSync(mark,'utf8'):'cache vazio');
  fs.writeFileSync(mark,'cache de '+req.stage+'\n');
}
if(req.stage==='development'){
  const warm=fs.existsSync('/workspace/node_modules/dependency.cjs');
  action('ls node_modules',warm?'dependências já instaladas':'dependências instaladas agora');
  fs.writeFileSync('/workspace/.gitignore','node_modules/\n');
  fs.mkdirSync('/workspace/node_modules/.bin',{recursive:true});
  fs.writeFileSync('/workspace/node_modules/dependency.cjs','// ignored dependency\n');
  if(!warm)fs.symlinkSync('../dependency.cjs','/workspace/node_modules/.bin/dependency');
  const sum=()=>fs.writeFileSync('/workspace/sum.cjs','exports.sum = (a,b) => a+b;\n');
  const unit=()=>fs.writeFileSync('/workspace/unit.test.cjs',"const {test}=require('node:test');const assert=require('node:assert/strict');const {sum}=require('./sum.cjs');test('soma',()=>assert.equal(sum(2,3),5));\n");
  if(prompt.includes('EXECUÇÃO EM FASES')){
    await subagent('Fase 1 - Soma',async id=>{sum();action('node -e "console.log(require(\'./sum.cjs\').sum(2,3))"',execFileSync('node',['-e',"console.log(require('./sum.cjs').sum(2,3))"],{cwd:'/workspace'}).toString(),id);return 'Fase 1 concluída: sum.cjs criado; sum(2,3) = 5.';});
    await subagent('Fase 2 - Testes',async id=>{unit();await pause();action('node --test',execFileSync('node',['--test'],{cwd:'/workspace'}).toString(),id);return 'Fase 2 concluída: unit.test.cjs passou.';});
  }else{sum();unit();}
  // [qa-volta-sempre] (decision 98): after the third return, the arbiter that upheld the finding says
  // what is missing, and development receives it.
  if(has('qa-volta-sempre')&&!has('arbitro-derruba')&&turns.filter(t=>t.stage==='development').length===3&&!prompt.includes('Aceite a leitura do critério')&&!prompt.includes('Arbitragem A1'))throw new Error('development came back without the decision of the arbiter');
  // [qa-pede-correcao]: the second development answers the finding of the tester, in the same
  // conversation, with a change the tester then sees in its diff.
  if(has('qa-pede-correcao')&&prompt.includes('QA-01')){
    fs.writeFileSync('/workspace/sum.cjs','// soma de dois números, inclusive negativos\nexports.sum = (a,b) => a+b;\n');
    report.finding_details=[{id:'QA-01',title:'Soma sem comentário',criterion:'A soma documenta que aceita negativos.',reproduce:'node --test',kind:'defect',state:'corrected',discovery:'late_discovery',justification:'Comentário acrescentado em sum.cjs.',evidence:'node --test'}];
    report.tests=[{name:'Node unit tests',command:'node --test',status:'passed'}];
  }
  // [achado-misto] / [regressao-uso]: the second development corrects only what returned the demand.
  for(const [marker,id] of [['achado-misto','MIX-01'],['regressao-uso','REG-01']]){
    if(!has(marker)||!prompt.includes(id))continue;
    fs.writeFileSync('/workspace/sum.cjs','// soma de dois números, inclusive negativos\nexports.sum = (a,b) => a+b;\n');
    report.finding_details=[{...grounded(id,{state:'corrected',discovery:'late_discovery',justification:'Corrigido em sum.cjs.',evidence:'node --test'})}];
    report.tests=[{name:'Node unit tests',command:'node --test',status:'passed'}];
  }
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
  // [verificacao-falha-primeiro] (decision 93): the first development delivers a sum the official
  // checks reprove, without running them; the next one comes back with the end of their output.
  const unchecked=has('verificacao-falha-primeiro')&&!prompt.includes('"output_tail"');
  if(unchecked)fs.writeFileSync('/workspace/sum.cjs','exports.sum = (a,b) => a+b+1;\n');
  const tail=prompt.slice(prompt.indexOf('"output_tail":"'),prompt.indexOf('"output_tail":"')+5000);
  if(has('verificacao-falha-primeiro')&&!unchecked&&!/not ok|fail/.test(tail))throw new Error('development came back without the end of the output of the official check');
  // The stage agent verifies the integrated result itself.
  if(!unchecked)action('node --test',execFileSync('node',['--test'],{cwd:'/workspace'}).toString());
  // A proof of each criterion for the book: the automated test it wrote ([livro]: only CA1).
  if(book&&!unchecked){
    if(!report.tests.length)report.tests=[{name:'Node unit tests',command:'node --test',status:'passed'}];
    for(const c of book.criteria)if(!has('livro')||c.id==='CA1')report.evidence.push(proofItem(c.id,'test','node --test','unit.test.cjs','node --test com unit.test.cjs'));
  }
}
// The result of the official checks of the commit (decision 93): a stage told of it finds the file.
if(['testing','review'].includes(req.stage)&&prompt.includes('VERIFICAÇÕES OFICIAIS DO COMMIT')){
  const file=JSON.parse(fs.readFileSync('/input/verificacoes.json','utf8'));
  if(!file.checks?.length||!file.origin_run)throw new Error('verificacoes.json without the result of the commit');
  action('cat /input/verificacoes.json',file.checks.map(c=>c.name+': '+c.result).join('; '));
}
if(req.stage==='testing'){
  if(prompt.includes('Implementar soma e testar'))throw new Error('Analysis context leaked to independent tester');
  // The bench of the developer is never the tester's: only the tester's own ignored files.
  if(fs.existsSync('/workspace/node_modules/dependency.cjs'))throw new Error('the workspace of the developer reached the tester');
  // node_modules/ is ignored by the .gitignore the developer committed.
  if(fs.existsSync('/workspace/.gitignore')){
    action('ls node_modules',fs.existsSync('/workspace/node_modules/ferramenta-do-testador.txt')?'ferramenta do testador já instalada':'ferramenta do testador instalada agora');
    fs.mkdirSync('/workspace/node_modules',{recursive:true});
    fs.writeFileSync('/workspace/node_modules/ferramenta-do-testador.txt','instalada pelo testador\n');
  }
  // [testador-sem-teste]: the tester writes no test, and the result of the commit is reused.
  if(!has('testador-sem-teste'))fs.writeFileSync('/workspace/independent.test.cjs',"const {test}=require('node:test');const assert=require('node:assert/strict');const {sum}=require('./sum.cjs');test('negativos e zero',()=>{assert.equal(sum(-2,2),0);assert.equal(sum(0,0),0)});\n");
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
  // The book: a criterion with a proof it may cite is cited after reading the test; the rest is
  // proved by the test it wrote (or, without one, by the run).
  if(book){
    action('cat /input/livro.json',book.criteria.map(c=>c.id+': '+(citable(c)?.id||'sem prova')).join('; '));
    // [qa-pede-correcao]: the criterion of the finding the first entry opens is not cited.
    const contesting=has('qa-pede-correcao')&&turns.filter(t=>t.stage==='testing').length===0;
    for(const c of book.criteria){
      const p=citable(c);
      if(contesting&&c.id==='CA1')continue;
      if(p)report.evidence.push(proofItem(c.id,'proof',p.id,'','Li o teste '+(p.test_file||p.ref)+' e conferi que prova o critério'));
      else if(has('testador-sem-teste'))report.evidence.push(proofItem(c.id,'run','node --test','','node --test'));
      else report.evidence.push(proofItem(c.id,'test','node --test','independent.test.cjs','node --test com independent.test.cjs'));
    }
  }
  // [anterior] (decision 95): the tester finds a problem older than the demand, reproduced without it in
  // a file of the output, and declares it without stopping; [anterior-criterio]: the problem keeps CA2
  // from being proved; [anterior-para]: the delivery stops for it (blocked) and is corrected in the session.
  if(has('anterior')){
    if(!prompt.includes('PROBLEMA ANTERIOR À DEMANDA')||!prompt.includes('base_evidence'))throw new Error('testing without the section of the rule');
    fs.writeFileSync('/out/anterior-base.txt','tela de relatórios: erro 500 no commit base, sem a demanda\n');
    action('abrir a tela de relatórios no commit base','erro 500');
    report.preexisting=[{problem:'A tela de relatórios não abre no ambiente de teste',where:'Tela de relatórios',reproduce:'Abrir a tela de relatórios no commit base: erro 500.',impact:'Não dá para conferir a exportação pela tela.',checks:[],cases:[],criteria:has('anterior-criterio')?['CA2']:[],base_evidence:'anterior-base.txt',problem_id:''}];
    // 20/12/2026: with the open follow-up cards of the product in the input, the tester recognizes its
    // problem in one of them, writes it with its own words and cites the ref in open_card.
    if(fs.existsSync('/input/acompanhamento.json')){
      if(!prompt.includes('open_card'))throw new Error('the cards without the sentence of the prompt');
      const card=JSON.parse(fs.readFileSync('/input/acompanhamento.json','utf8')).cards.find(c=>c.problem.includes('relatórios'));
      action('cat /input/acompanhamento.json',card?'card '+card.ref:'nenhum card do problema');
      if(card)Object.assign(report.preexisting[0],{problem:'O relatório de exportação devolve erro do servidor ao abrir',where:'Menu Exportar, opção Clientes',open_card:card.ref});
    }
    report.findings.push('[PREEXISTENTE] A tela de relatórios não abre no ambiente de teste.');
    if(has('anterior-criterio'))report.evidence=report.evidence.filter(e=>e.criterion_id!=='CA2');
    if(has('anterior-para'))report.verdict='blocked';
  }
  // [qa-pede-correcao]: the first test asks for a correction; the one after it, in the same
  // conversation, confirms it from the prompt of return.
  if(has('qa-pede-correcao')){
    const before=turns.filter(t=>t.stage==='testing').length;
    if(before===0){
      report.verdict='changes_requested';
      report.findings=['[DEFEITO] sum.cjs não documenta que a soma aceita negativos.'];
      // Reproduced by an artifact and tied to the criterion CA1 (decision 92).
      fs.writeFileSync('/out/reproducao.txt','sum.cjs sem o comentário\n');
      report.finding_details=[{id:'QA-01',title:'Soma sem comentário',criterion:'A soma documenta que aceita negativos.',reproduce:'head -1 sum.cjs',kind:'defect',state:'open',discovery:'late_discovery',justification:'',evidence:'reproducao.txt',
        basis:'criterion',criterion_id:'CA1',base_evidence:'',usage:'',location:''}];
    }else{
      if(!prompt.includes('RESPOSTA A CADA ACHADO QUE VOCÊ ABRIU')||!prompt.includes('QA-01'))throw new Error('the tester came back without the answer to its finding');
      if(!fs.readFileSync('/input/volta.patch','utf8').includes('soma de dois números'))throw new Error('volta.patch without the correction');
      report.finding_details=[{id:'QA-01',title:'Soma sem comentário',criterion:'A soma documenta que aceita negativos.',reproduce:'head -1 sum.cjs',kind:'defect',state:'confirmed',discovery:'late_discovery',justification:'Comentário conferido.',evidence:'node --test'}];
    }
  }
  // [qa-volta-sempre] (decision 98): each entry returns the demand by CA1 with a new finding, one per
  // entry, until the prompt brings the reading the arbiter decided; then it confirms the findings that
  // still hold (the overturned one is an observation, listed apart).
  if(has('qa-volta-sempre')){
    const before=turns.filter(t=>t.stage==='testing').length;
    // A person who extended the cost ceiling with this guidance (decision 97) settles it too.
    const read=prompt.includes('LEITURA DOS CRITÉRIOS (decidida por arbitragem)'),guided=prompt.includes('Aceite a leitura do critério');
    if(!read&&!guided){
      const titles=['Soma sem comentário de negativos','Campo vazio aceito sem recusa','Resultado sem arredondamento fixo','Mensagem de erro em inglês'];
      fs.writeFileSync('/out/reproducao.txt','defeito '+(before+1)+' observado no candidato\n');
      report.verdict='changes_requested';
      report.findings=['[DEFEITO] '+titles[before%4]+' (CA1).'];
      report.finding_details=[grounded('VS-0'+(before+1),{title:titles[before%4]})];
      report.evidence.push({criterion:'Reprodução',action:'node -e',result:'falha',artifact:'reproducao.txt'});
    }else{
      if(read&&has('arbitro-derruba')&&!prompt.includes('NÃO VALE'))throw new Error('the tester came back without the overturned reading');
      if(read&&!has('arbitro-derruba')&&!prompt.includes('VALE. Falta'))throw new Error('the tester came back without the upheld reading');
      report.finding_details=[1,2,3].filter(i=>!prompt.includes('- VS-0'+i+':')).map(i=>grounded('VS-0'+i,{state:'confirmed',justification:'Correção conferida.',evidence:'node --test'}));
    }
  }
  // The rule of what returns the demand (decision 92). [achado-sem-base]: a finding without a ground
  // asks for corrections (the controller refuses it in the session). [achado-misto]: one finding
  // violates CA1, another has no ground. [regressao] / [regressao-uso]: a regression shown at the base,
  // without and with a known use of the product. The second entry confirms what returned the demand.
  for(const marker of ['achado-sem-base','achado-sem-base-insiste','achado-misto','regressao','regressao-uso']){
    if(!has(marker))continue;
    const before=turns.filter(t=>t.stage==='testing').length;
    if(before===0||marker.startsWith('achado-sem-base')||marker==='regressao'){
      fs.writeFileSync('/out/reproducao.txt','resultado observado no candidato\n');
      fs.writeFileSync('/out/base.txt','resultado observado na base\n');
      report.verdict='changes_requested';
      report.findings=[];report.finding_details=[];
      if(marker.startsWith('achado-sem-base')){report.findings.push('[DEFEITO] A soma de 0.1 e 0.2 perde precisão.');report.finding_details.push(grounded('SB-01',{title:'Precisão da soma',basis:''}));}
      if(marker==='achado-misto'){
        report.findings.push('[DEFEITO] A soma não documenta negativos (CA1).','[DEFEITO] A soma aceita texto.');
        report.finding_details.push(grounded('MIX-01',{}),grounded('MIX-02',{title:'Soma com texto',basis:'',criterion_id:''}));
      }
      if(marker.startsWith('regressao')){
        report.findings.push('[DEFEITO] A soma de negativos deixou de funcionar.');
        report.finding_details.push(grounded('REG-01',{}));
      }
      report.evidence.push({criterion:'Reprodução',action:'node -e',result:'falha',artifact:'reproducao.txt'});
      break;
    }
    if(!prompt.includes('OBSERVAÇÕES JÁ REGISTRADAS')&&marker==='achado-misto')throw new Error('the tester came back without the observations on record');
    const id=marker==='achado-misto'?'MIX-01':'REG-01';
    report.finding_details=[grounded(id,{state:'confirmed',justification:'Correção conferida.',evidence:'node --test'})];
    break;
  }
  // [agente-sem-fim] in the request: the tester writes its evidence and never delivers; only
  // the time limit of the stage ends it. The conversation it keeps is what a reopening finds. The
  // re-entry after the time limit (decision 100) finishes.
  if(prompt.includes('[agente-sem-fim]')&&!prompt.includes('RETOMADA DEPOIS DO LIMITE DE TEMPO')){
    fs.writeFileSync('/out/evidencia-da-etapa.txt','evidência escrita antes de o tempo acabar\n');
    if(process.env.PRAXIS_SESSION)fs.writeFileSync(sessionStore,JSON.stringify(report));
    await new Promise(()=>setInterval(()=>{},1000));
  }
  // [parecer-recusado] in the request: the tester confirms a finding with an evidence that
  // names no test and no artifact of the report, which the controller refuses.
  if(prompt.includes('[parecer-recusado]')||has('parecer-sempre-recusado')){
    fs.writeFileSync('/out/evidencia-da-etapa.txt','evidência escrita pela etapa, antes da recusa\n');
    report.finding_details=[{id:'TST-01',title:'Soma de negativos',criterion:'A soma aceita negativos.',reproduce:'node --test',kind:'defect',state:'confirmed',discovery:'regression',justification:'',evidence:'saida/que-nao-existe.log'}];
  }
}
if(req.stage==='review'){
  if(prompt.includes('Implementar soma e testar'))throw new Error('Analysis context leaked to reviewer');
  const patch=fs.readFileSync('/input/change.patch','utf8');
  if(!patch.includes('exports.sum'))throw new Error('Missing implementation diff');
  report.evidence=[{criterion:'Soma implementada e testada',action:'Inspeção do código e diff',result:'Implementação presente com testes independentes',artifact:''}];
  // The book: the review cites the proofs it may, then an official check of the commit, and runs only
  // what has neither.
  if(book){
    const gates=fs.existsSync('/input/verificacoes.json')?JSON.parse(fs.readFileSync('/input/verificacoes.json','utf8')).checks.filter(c=>c.result.startsWith('passou')).map(c=>c.name):[];
    let ran=false;
    for(const c of book.criteria){
      const p=citable(c);
      // [anterior-criterio] (decision 95): the criterion with a reservation is not proved here either.
      if(has('anterior-criterio')&&c.id==='CA2'){if(!prompt.includes('CRITÉRIOS COM RESSALVA'))throw new Error('review without the criteria with a reservation');continue;}
      if(p){report.evidence.push(proofItem(c.id,'proof',p.id,'','Li a prova '+p.id+' e o diff'));continue;}
      if(gates.length){report.evidence.push(proofItem(c.id,'gate',gates[0],'','Verificação oficial do commit'));continue;}
      if(!ran){action('node --test',execFileSync('node',['--test'],{cwd:'/workspace'}).toString());ran=true;report.tests.push({name:'Node unit tests',command:'node --test',status:'passed'});}
      report.evidence.push(proofItem(c.id,'run','node --test','','node --test'));
    }
  }
  // [anterior-homologa] (decision 95, 20/12/2026): the review declares again the problem the tester
  // separated, with the place written in other words and the identifier the prompt gave it.
  if(has('anterior-homologa')){
    const id=(prompt.match(/\n- (P\d+) \(testes/)||[])[1];
    if(!id)throw new Error('review without the problems already treated separately');
    fs.writeFileSync('/out/anterior-homologacao.txt','tela de relatórios: erro 500 no commit de destino, sem a demanda\n');
    report.preexisting=[{problem:'A tela de relatórios não abre no ambiente de teste',where:'Tela de relatórios do sistema, menu Relatórios',reproduce:'Abrir a tela de relatórios sem a demanda: erro 500.',impact:'Não dá para conferir a exportação pela tela.',checks:[],cases:[],criteria:[],base_evidence:'anterior-homologacao.txt',problem_id:id}];
  }
  // [qa-volta-sempre] (decision 98): the review confirms the findings that still hold.
  if(has('qa-volta-sempre')){
    action('node --test',execFileSync('node',['--test'],{cwd:'/workspace'}).toString());
    report.tests=[{name:'Node unit tests',command:'node --test',status:'passed'}];
    report.finding_details=[1,2,3].filter(i=>!prompt.includes('- VS-0'+i+':')).map(i=>grounded('VS-0'+i,{state:'confirmed',justification:'Conferido na homologação.',evidence:'node --test'}));
  }
  // A finding of the tester is confirmed again by the review (a confirmation is per commit).
  for(const [marker,id] of [['achado-misto','MIX-01'],['regressao-uso','REG-01']]){
    if(!has(marker))continue;
    action('node --test',execFileSync('node',['--test'],{cwd:'/workspace'}).toString());
    report.tests=[{name:'Node unit tests',command:'node --test',status:'passed'}];
    report.finding_details=[grounded(id,{state:'confirmed',justification:'Conferido na homologação.',evidence:'node --test'})];
  }
  if(has('qa-pede-correcao')){
    action('node --test',execFileSync('node',['--test'],{cwd:'/workspace'}).toString());
    report.tests=[{name:'Node unit tests',command:'node --test',status:'passed'}];
    report.finding_details=[{id:'QA-01',title:'Soma sem comentário',criterion:'A soma documenta que aceita negativos.',reproduce:'head -1 sum.cjs',kind:'defect',state:'confirmed',discovery:'late_discovery',justification:'Conferido na homologação.',evidence:'node --test'}];
  }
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

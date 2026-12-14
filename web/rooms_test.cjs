const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const source = fs.readFileSync(path.join(__dirname, 'app.js'), 'utf8').replaceAll('\r\n', '\n');
const start = source.indexOf('// Shared rooms keep messages separate from typed decisions.');
const end = source.indexOf('// Conversa (Praxis 2 DS, Conversa; phase 3 of the coordinator):', start);
if (start < 0 || end < start) throw new Error('Shared room interface missing');
const tests = fs.readFileSync(__filename, 'utf8').replaceAll('\r\n', '\n').split('// RUN TESTS\n')[1];
if (!tests) throw new Error('Shared room checks missing');
const exactStart=source.indexOf('const exactRequestID='),exactEnd=source.indexOf('function revokeExactDecision(',exactStart);
return vm.runInNewContext(source.slice(exactStart,exactEnd)+'\n'+source.slice(start, end) + '\n' + tests, {
  require, console, URLSearchParams, FormData:class extends FormData{constructor(form){super();for(const [k,v] of form?.values||[])this.append(k,v);}}, crypto: require('node:crypto').webcrypto,
  setTimeout: () => 1, clearTimeout: () => {}, process,
}, {filename: 'shared-room-tests.js'});

// RUN TESTS
const assert = require('node:assert/strict');
const esc = value => String(value ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const date = value => value, icon = () => '<svg></svg>', demandHref = id => '#/demands/' + id;
const stageNames={analysis:'Análise',development:'Desenvolvimento',testing:'Testes',review:'Homologação'};
let permissions = ['chat.use'];
const can = permission => permissions.includes(permission);
const document = {hidden:false,activeElement:null};
const state = {user:{id:'bia',kind:'user'},page:'sua-vez'};
const nodes = new Map();
const $ = selector => {
  if (!nodes.has(selector)) nodes.set(selector, {
    innerHTML:'',textContent:'',value:'',hidden:false,disabled:false,open:false,options:[],
    scrollHeight:200,scrollTop:100,clientHeight:100,focus(){ this.focused=true; },
  });
  return nodes.get(selector);
};
const $$ = () => [];
const modal = {open:true,innerHTML:'',className:'',onclick:null,close(){this.open=false;},showModal(){this.open=true;},addEventListener(){}};
const alice = {id:'a',name:'Ana <img>',kind:'user',active:true};
const integration = {id:'key:opaque',name:'Automação',kind:'key',active:true};
const makeView = (extra={}) => ({id:'room',scope:'shared',title:'Sala de teste',revision:1,can_send:true,can_manage:true,audit:false,participants:[alice,integration],messages:[],related:[],has_more:false,first_sequence:0,last_sequence:0,...extra});
const makeState = (view=makeView()) => {
  nodes.clear();modal.open=true;
  const s={id:'room',key:'room',view,contextInput:{id:'room'},mode:'',cursor:0,busy:false,sending:false,denied:false,timer:0,notice:''};
  sharedRooms.active=s;sharedRooms.drafts={};sharedRooms.attempts={};sharedRooms.decisionDrafts={};sharedRooms.decisionAttempts={};sharedRooms.reviewDrafts={};sharedRooms.reviewAttempts={};sharedRooms.inbox=null;return s;
};
let calls=[],requestHook=async () => makeView(),sendHook=async () => ({replayed:false});
const request = async url => {calls.push({url});return requestHook(url);};
const send = async (url,data,method='POST') => {calls.push({url,data,method});return sendHook(url,data,method);};
const failure = (status,message,response) => Object.assign(new Error(message),{status,response});
const select=(label,name,options)=>'<select name="'+name+'">'+options.map(([v,t])=>'<option value="'+esc(v)+'">'+esc(t)+'</option>').join('')+'</select>';
const field=(label,name)=>'<input name="'+name+'">',area=(label,name)=>'<textarea name="'+name+'"></textarea>';
const exactDecisionContextHTML=v=>'<p>'+esc(v.name)+'</p>',exactDecisionItemHTML=v=>'<p>'+esc(v.reason)+'</p>',incidentEvidenceHTML=()=>'';
const formDialog=()=>{throw new Error('Shared room must keep the decision inside the room');},toast=()=>{};
const question=(extra={})=>({demand_id:'demand',title:'Demanda <nova>',version:'facts-v1',question_id:'question',coordination_id:'coordination',block:'Caso <script> bloqueia',impact:'Duas demandas aguardam',evidence:['Resultado <img>'],attempts:'Duas tentativas',recommendation:'Conferir dados',alternatives:[{action:'Retomar',why_not:'Falta prova'}],stage_options:[{id:'testing',label:'Testes'},{id:'review',label:'Homologação'}],question:{phrase:'Com Bia',summary:'Escolha o próximo passo',ladder:[{who:'Bia',when:'agora',text:'Responsável atual'}]},actions:[{kind:'recommendation',label:'Preparar recomendação',can_prepare:true},{kind:'guidance',label:'Preparar orientação',can_prepare:true},{kind:'clarification',label:'Responder ao coordenador',can_prepare:true}],...extra});
const decision=(extra={})=>({id:'decision',revision:1,status:'prepared',kind:'guidance',demand_id:'demand',scope:'Somente a demanda atual',effect:'Retoma com orientação às etapas escolhidas',text:'Investigar <script>',stages:['testing'],expires_at:'2027-01-01',confirm_until:'2026-12-14',created_by:'Ana',created_by_id:'ana',can_confirm:true,confirmation_author:{id:'bia',name:'Bia',kind:'user'},...extra});
const review=(extra={})=>({id:'review',room_id:'room',demand_id:'demand',review_of:'prior-decision',review_summary:'Ana: prazo ajustado para 120 s',request_decision_id:'review-request',status:'open',text:'O prazo não resolve <script>',created_by:'Caio',created_by_id:'caio',created_at:'2026-12-13',with:'Bia',with_id:'bia',since:'2026-12-13',phrase:'Com Bia',ladder:[{who:'Bia',when:'agora',text:'Responsável atual'}],next_at:'2026-12-14',can_respond:true,...extra});
const submitValues=async values=>{const form=$('[data-room-decision-form]');form.values=new FormData();for(const [k,v] of Object.entries(values))for(const item of Array.isArray(v)?v:[v])form.values.append(k,item);await form.onsubmit({preventDefault(){}});};

(async () => {
  // People and machine identities stay legible, and user text never becomes markup or an action.
  const html=sharedRoomMessagesHTML([
    {id:'hidden-message-id',author_id:'hidden-author-id',role:'user',author_name:'Ana <img>',text:'Aprovar <script>alert(1)</script>',at:'today'},
    {role:'system',author_name:'Bruna',text:'Convidou Ana',at:'today'},
    {role:'user',author_name:'Importador',author_kind:'key',text:'Texto comum',at:'today'},
  ]);
  assert.ok(html.includes('Ana &lt;img&gt;') && html.includes('&lt;script&gt;'));
  assert.ok(html.includes('Registro da sala · Bruna') && html.includes('Importador · Integração'));
  assert.ok(!html.includes('<script>') && !html.includes('hidden-author-id') && !html.includes('hidden-message-id') && !html.includes('<button'));
  assert.ok(sharedRoomMessagesHTML([]).includes('Ainda não há mensagens'));
  assert.ok(sharedRoomPeopleHTML(makeView()).includes('Automação · Integração'));
  assert.ok(sharedRoomPeopleHTML(makeView()).includes('Convidar ou remover pessoas'));
  assert.ok(!sharedRoomPeopleHTML(makeView({can_manage:false})).includes('data-room-action'));
  assert.ok(!sharedRoomPeopleHTML(makeView({audit:true})).includes('data-room-action'));
  assert.ok(sharedRoomEntry('demand','opaque').includes('Sala da equipe'));
  permissions=[];assert.equal(sharedRoomEntry('demand','opaque'),'');permissions=['chat.use'];
  assert.equal(sharedRoomHref('room'),'#/rooms/room');

  modal.open=false;requestHook=async()=>({can_open:true,can_create:true});
  await sharedRoomOpen({demand_id:'d'});
  for(const label of ['Conversa compartilhada','conversa privada com o Praxis','Mensagem para a equipe','aria-label="Fechar sala da equipe"','aria-label="Mensagens da equipe"','role="status"'])assert.ok(modal.innerHTML.includes(label),label);
  assert.equal($('[data-room-action="send"]').hidden,true);

  // The composer follows the server capabilities, including read-only audit, without any model flag.
  let s=makeState();sharedRoomPatch(s);
  assert.equal($('[data-room-action="send"]').hidden,false);
  assert.equal($('[data-room-text]').disabled,false);
  assert.ok($('[data-room-compose-note]').textContent.includes('O Praxis não responde'));
  s.view.can_send=false;sharedRoomPatch(s);
  assert.equal($('[data-room-action="send"]').hidden,true);
  assert.equal($('[data-room-text]').disabled,true);
  s.view=makeView({audit:true});sharedRoomPatch(s);
  assert.equal($('[data-room-action="send"]').hidden,true);
  assert.ok($('[data-room-compose-note]').textContent.includes('auditoria'));
  calls=[];await sharedRoomSend(s);await sharedRoomManage(s);assert.equal(calls.length,0);

  // Reading an unopened context does not create a room. Creation is an explicit permitted action.
  s=makeState(null);s.id='';s.contextInput={demand_id:'d'};calls=[];
  requestHook=async () => ({can_open:false,can_create:true});
  await sharedRoomLoad(s);assert.equal(calls.length,1);assert.ok(calls[0].url.startsWith('/rooms/context?'));
  assert.equal($('[data-room-action="create"]').hidden,false);assert.equal($('[data-room-action="send"]').hidden,true);
  sendHook=async () => makeView();await sharedRoomLoad(s,true);
  assert.equal(calls[1].url,'/rooms');assert.equal(calls[1].data.demand_id,'d');assert.equal($('[data-room-participants]').open,true);
  s=makeState(null);s.id='';s.contextInput={incident_id:'i'};calls=[];
  requestHook=async () => ({can_open:false,can_create:false,reason:'Solicite um convite.'});
  await sharedRoomLoad(s);await sharedRoomLoad(s,true);assert.equal(calls.length,1);
  assert.ok($('[data-room-notice]').textContent.includes('convite'));assert.equal($('[data-room-action="create"]').hidden,true);

  // Pagination keeps only one bounded page. It neither concatenates an unbounded log nor changes the draft.
  s=makeState(makeView({messages:[{text:'nova',sequence:51,author_name:'Ana'}],first_sequence:51,last_sequence:51,has_more:true}));
  $('[data-room-text]').value='Rascunho';sharedRooms.drafts.room='Rascunho';calls=[];
  requestHook=async url => makeView({messages:[{text:url.includes('before=')?'anterior':'seguinte',sequence:1,author_name:'Ana'}],first_sequence:1,last_sequence:1,has_more:false});
  await sharedRoomPage(s,'before',51);
  assert.equal(calls[0].url,'/rooms/room?limit=50&before=51');assert.equal(s.view.messages.length,1);
  assert.ok($('[data-room-log]').innerHTML.includes('anterior'));assert.ok(!$('[data-room-log]').innerHTML.includes('nova'));
  assert.equal($('[data-room-text]').value,'Rascunho');assert.equal(s.newer,true);assert.equal(s.older,false);
  await sharedRoomPage(s,'after',1);assert.equal(calls[1].url,'/rooms/room?limit=50&after=1');
  await sharedRoomPage(s);assert.equal(calls[2].url,'/rooms/room?limit=50');assert.equal(s.mode,'');
  s.audit=true;assert.equal(sharedRoomPagePath(s),'/rooms/room/audit?limit=50');

  // A failed network acknowledgement can be retried with the same key, including after reopening.
  s=makeState();$('[data-room-text]').value='Mensagem';sharedRooms.drafts.room='Mensagem';calls=[];
  sendHook=async () => {throw new Error('rede indisponível');};
  await sharedRoomSend(s);const first=calls[0];assert.equal(first.url,'/rooms/room/messages');
  assert.match(first.data.client_key,/^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/);
  assert.equal($('[data-room-text]').value,'Mensagem');assert.equal(sharedRooms.drafts.room,'Mensagem');
  assert.ok($('[data-room-error]').textContent.includes('não duplica'));
  const reopened={...s};sharedRooms.active=reopened;s=reopened;
  sendHook=async () => ({replayed:true});requestHook=async () => makeView();
  await sharedRoomSend(s);
  const sent=calls.filter(c=>c.method==='POST');assert.equal(sent.length,2);assert.equal(sent[0].data.client_key,sent[1].data.client_key);
  assert.equal($('[data-room-text]').value,'');assert.equal(sharedRooms.drafts.room,'');assert.equal(sharedRooms.attempts.room,undefined);
  assert.ok(calls.every(c=>c.url.startsWith('/rooms/')));

  // A newer draft typed while the old message is in flight is not erased by the acknowledgement.
  s=makeState();$('[data-room-text]').value='Primeira';sharedRooms.drafts.room='Primeira';
  sendHook=async () => {$('[data-room-text]').value='Próxima';sharedRooms.drafts.room='Próxima';return {};};
  await sharedRoomSend(s);assert.equal($('[data-room-text]').value,'Próxima');assert.equal(sharedRooms.drafts.room,'Próxima');

  // Editing the roster preserves existing integrations and the selected draft on a concurrent edit.
  s=makeState();calls=[];requestHook=async () => ({candidates:[{id:'b',name:'Bia'}],has_more:true,next_after:'b'});
  await sharedRoomManage(s);assert.ok(s.editor.selected.has('key:opaque'));
  s.editor.selected.set('b',{id:'b',name:'Bia'});const ed=s.editor;
  sendHook=async () => {throw failure(409,'participantes mudaram',{revision:2,participants:[alice,{id:'c',name:'Carla',active:true}],can_manage:true});};
  await sharedRoomSavePeople(s);
  assert.equal(ed.revision,2);assert.ok(ed.selected.has('b')&&ed.selected.has('key:opaque'));assert.ok(!ed.selected.has('c'));
  assert.ok($('[data-room-people]').innerHTML.includes('Carla'));assert.ok($('[data-room-editor]').innerHTML.includes('Sua seleção foi preservada'));
  assert.equal($('[data-room-participants]').open,true);
  sendHook=async () => makeView({revision:3});requestHook=async () => makeView({revision:3});
  await sharedRoomSavePeople(s);
  const rosterSends=calls.filter(c=>c.method==='PUT');assert.equal(rosterSends.length,2);assert.equal(rosterSends[0].data.revision,1);assert.equal(rosterSends[1].data.revision,2);
  assert.ok(rosterSends[1].data.participants.includes('key:opaque'));assert.ok(rosterSends[1].data.participants.includes('b'));assert.equal(s.editor,null);

  // People are paginated too; moving between pages does not silently drop a pending invitation.
  s=makeState();requestHook=async url => ({candidates:url.includes('after=b')?[{id:'c',name:'Carla'}]:[{id:'b',name:'Bia'}],has_more:!url.includes('after=b'),next_after:'b'});
  await sharedRoomManage(s);s.editor.selected.set('b',{id:'b',name:'Bia'});calls=[];
  await sharedRoomCandidates(s,1);assert.equal(calls[0].url,'/rooms/room/candidates?limit=100&after=b');assert.equal(s.editor.candidates.length,1);assert.equal(s.editor.candidates[0].id,'c');assert.ok(s.editor.selected.has('b'));
  await sharedRoomCandidates(s,0);assert.equal(s.editor.candidates[0].id,'b');

  // Permission loss immediately hides history and administrative controls; a stale response cannot redraw it in another session.
  s=makeState(makeView({messages:[{text:'Segredo antigo',author_name:'Ana'}]}));sharedRoomPatch(s);
  $('[data-room-text]').value='Não enviado';sharedRooms.drafts.room='Não enviado';
  sharedRoomFailure(s,failure(403,'acesso removido'));
  assert.equal($('[data-room-log]').innerHTML,'');assert.equal($('[data-room-people]').innerHTML,'');assert.equal($('[data-room-related]').innerHTML,'');
  assert.equal($('[data-room-action="send"]').hidden,true);assert.equal($('[data-room-text]').disabled,true);
  assert.equal($('[data-room-text]').value,'Não enviado');assert.ok($('[data-room-notice]').textContent.includes('não tem mais acesso'));
  s=makeState();sharedRoomFailure(s,new Error('conexão indisponível'));assert.ok($('[data-room-notice]').textContent.includes('Não foi possível atualizar'));
  sharedRoomFailure(s,failure(404,'não encontrada'));assert.ok($('[data-room-notice]').textContent.includes('não está disponível'));
  s=makeState();let release;requestHook=()=>new Promise(resolve=>{release=resolve;});
  const pending=sharedRoomLoad(s);sharedRoomsReset();assert.equal(modal.open,false);assert.equal(modal.innerHTML,'');assert.equal(Object.keys(sharedRooms.drafts).length,0);
  const newSession=makeState(makeView({title:'Outra pessoa'}));release(makeView({title:'Sessão anterior',messages:[{text:'Não exibir',author_name:'Ana'}]}));await pending;
  assert.equal(sharedRooms.active,newSession);assert.ok(!$('[data-room-log]').innerHTML.includes('Não exibir'));

  // An acknowledgement from the previous sign-in must not clear an identical draft in the next one.
  s=makeState();$('[data-room-text]').value='Texto igual';sharedRooms.drafts.room='Texto igual';
  let acknowledge;sendHook=()=>new Promise(resolve=>{acknowledge=resolve;});
  const oldSend=sharedRoomSend(s);sharedRoomsReset();
  const nextPerson=makeState();$('[data-room-text]').value='Texto igual';sharedRooms.drafts.room='Texto igual';
  const nextAttempt={text:'Texto igual',client_key:'new-session-key'};sharedRooms.attempts.room=nextAttempt;
  acknowledge({});await oldSend;
  assert.equal(sharedRooms.active,nextPerson);assert.equal(sharedRooms.drafts.room,'Texto igual');assert.equal($('[data-room-text]').value,'Texto igual');assert.equal(sharedRooms.attempts.room,nextAttempt);

  // Structured cards are distinct from messages: text, evidence, alternatives and authors stay escaped.
  const q=question(),prepared=decision();
  let structured=sharedRoomQuestionsHTML(makeView({questions:[q]}));
  for(const text of ['Bloqueio','Impacto','Evidências','Tentativas','Decisão necessária','Recomendação','Alternativas consideradas','Responsáveis e prazos','&lt;script&gt;','&lt;img&gt;','Com Bia'])assert.ok(structured.includes(text),text);
  assert.ok(!structured.includes('<script>')&&!structured.includes('<img>'));
  assert.ok(!sharedRoomQuestionsHTML(makeView({questions:[q],audit:true})).includes('data-room-action="prepare-decision"'));
  assert.ok(!sharedRoomQuestionsHTML(makeView({questions:[question({actions:[{kind:'guidance',label:'Orientar',can_prepare:false,reason:'Sem permissão'}]})]})).includes('data-room-action="prepare-decision"'));
  const prerequisiteQuestion=question({question:{situation:'prerequisites'},actions:[]});
  const prerequisiteRoom=sharedRoomQuestionsHTML(makeView({questions:[prerequisiteQuestion]}));
  assert.ok(prerequisiteRoom.includes('Completar pré-requisitos no card')&&prerequisiteRoom.includes('no bloco Pré-requisitos do card'));
  assert.ok(!prerequisiteRoom.includes('data-room-action="prepare-decision"')&&!prerequisiteRoom.includes('recheck_prerequisites'));
  state.demands=[{id:'demand',status:'prerequisites_pending'}];
  assert.ok(sharedRoomQuestionsHTML(makeView({questions:[question({question:null,actions:[]})]})).includes('Completar pré-requisitos no card'));
  state.demands=[];
  const recorded=sharedRoomDecisionsHTML(makeView({decisions:[decision({status:'succeeded',can_confirm:false,confirmed_by:'Bia',result:'Orientação registrada; outro bloqueio permanece.'})]}));
  assert.ok(recorded.includes('Confirmada por Bia')&&recorded.includes('outro bloqueio permanece')&&recorded.includes('&lt;script&gt;'));
  assert.ok(!recorded.includes('data-room-action="preview-decision"'));
  assert.ok(sharedRoomDecisionDetailsHTML(decision({created_by_id:'key:creator',confirmed_by_id:'key:confirmer',confirmed_by:'Rotina'})).includes('Rotina · Integração'));

  // Another participant can confirm only with their current capability, never the creator's authority.
  s=makeState(makeView({questions:[q],decisions:[prepared]}));calls=[];
  sharedRoomDecisionPreview(s,'decision');assert.ok($('[data-room-confirmation]').innerHTML.includes('Autoria deste aceite: Bia'));
  for(const text of ['Alcance','Efeito exato','Etapas destinatárias','Válida até','Somente a demanda atual','Confirmar: Orientação às etapas'])assert.ok($('[data-room-confirmation]').innerHTML.includes(text),text);
  s.view.decisions=[decision({can_confirm:false,reason:'A permissão de decidir foi removida'})];sharedRoomPatch(s);await sharedRoomDecisionConfirm(s);
  assert.equal(calls.length,0);assert.ok(!$('[data-room-confirmation]').innerHTML.includes('data-room-action="confirm-decision"'));
  assert.ok($('[data-room-confirmation]').innerHTML.includes('permissão de decidir foi removida'));
  s.view=makeView({audit:true,questions:[q],decisions:[prepared]});await sharedRoomDecisionStart(s,'demand','guidance');await sharedRoomDecisionConfirm(s);assert.equal(calls.length,0);

  // Ordinary text is never promoted to a decision, even when it looks like an acceptance.
  s=makeState(makeView({questions:[q],decisions:[prepared]}));calls=[];$('[data-room-text]').value='sim';sharedRooms.drafts.room='sim';sendHook=async()=>({});requestHook=async()=>makeView({questions:[q],decisions:[prepared]});await sharedRoomSend(s);
  assert.equal(calls.filter(c=>c.method).length,1);assert.equal(calls[0].url,'/rooms/room/messages');

  // Guidance is prepared with selected stages and an explicit deadline; nothing executes at preparation.
  s=makeState(makeView({questions:[q]}));calls=[];sendHook=async()=>prepared;
  await sharedRoomDecisionStart(s,'demand','guidance');
  assert.ok($('[data-room-decision-editor]').innerHTML.includes('name="stage"')&&$('[data-room-decision-editor]').innerHTML.includes('name="expires_at"'));
  await submitValues({text:'Investigar o caso',expires_at:new Date(Date.now()+3600000).toISOString()});assert.equal(calls.length,0);assert.ok(s.decisionEditor.notice.includes('ao menos uma etapa'));
  const until=new Date(Date.now()+3600000).toISOString();await submitValues({text:'Investigar o caso',stage:['testing','review'],expires_at:until});
  assert.equal(calls.length,1);assert.equal(calls[0].url,'/rooms/room/decisions');assert.equal(calls[0].data.kind,'guidance');assert.equal(calls[0].data.version,'facts-v1');assert.deepEqual(Array.from(calls[0].data.stages),['testing','review']);assert.equal(calls[0].data.expires_at,until);
  assert.equal(s.confirmation.id,'decision');assert.ok(!calls.some(c=>c.url.endsWith('/confirm')));assert.ok($('[data-room-confirmation]').innerHTML.includes('Confira alcance'));

  // Lost preparation acknowledgement keeps the same concrete data, and confirmation retry keeps id/revision.
  s=makeState(makeView({questions:[q]}));calls=[];sendHook=async()=>{throw new Error('rede');};
  await sharedRoomDecisionStart(s,'demand','guidance');const ed2=s.decisionEditor;const data2={text:'Texto preservado',stages:['testing'],expires_at:until};await sharedRoomDecisionPrepare(s,ed2,data2);assert.equal(s.decisionEditor,ed2);
  sendHook=async()=>prepared;await sharedRoomDecisionPrepare(s,ed2,data2);assert.deepEqual(calls[0].data,calls[1].data);
  const firstPrepareKey=calls[0].data.client_key;assert.match(firstPrepareKey,/^[a-f0-9-]{36}$/);
  await sharedRoomDecisionStart(s,'demand','guidance');await sharedRoomDecisionPrepare(s,s.decisionEditor,data2);assert.notEqual(calls[2].data.client_key,firstPrepareKey);
  calls=[];sendHook=async()=>{throw new Error('resposta perdida');};await sharedRoomDecisionConfirm(s);assert.ok($('[data-room-confirmation]').innerHTML.includes('não executa duas vezes'));
  sendHook=async()=>decision({revision:2,status:'succeeded',can_confirm:false,confirmed_by:'Bia',result:'Orientação registrada; demanda retomada.'});await sharedRoomDecisionConfirm(s);
  assert.equal(calls.length,2);assert.equal(calls[0].url,calls[1].url);assert.equal(calls[0].data.revision,calls[1].data.revision);assert.ok($('[data-room-confirmation]').innerHTML.includes('demanda retomada'));await sharedRoomDecisionConfirm(s);assert.equal(calls.length,2);

  // A conflict reloads current facts and disarms old confirmation without erasing the person's draft.
  s=makeState(makeView({questions:[q],decisions:[prepared]}));sharedRooms.drafts.room='Meu comentário';sharedRooms.decisionDrafts['room:demand:guidance']={text:'Minha orientação'};sharedRoomDecisionPreview(s,'decision');calls=[];
  const changed=decision({revision:2,status:'succeeded',can_confirm:false,confirmed_by:'Carla',result:'Já decidida por Carla'});
  sendHook=async()=>{throw failure(409,'versão alterada',{decision:changed});};requestHook=async()=>makeView({questions:[question({version:'facts-v2'})],decisions:[changed]});await sharedRoomDecisionConfirm(s);
  assert.equal(s.confirmationStale,true);assert.ok($('[data-room-confirmation]').innerHTML.includes('Carla'));assert.ok(!$('[data-room-confirmation]').innerHTML.includes('data-room-action="confirm-decision"'));
  assert.equal(sharedRooms.drafts.room,'Meu comentário');assert.equal(sharedRooms.decisionDrafts['room:demand:guidance'].text,'Minha orientação');const conflictCalls=calls.length;await sharedRoomDecisionConfirm(s);assert.equal(calls.length,conflictCalls);
  s=makeState(makeView({questions:[q]}));await sharedRoomDecisionStart(s,'demand','guidance');const oldEditor=s.decisionEditor;sharedRooms.decisionDrafts[oldEditor.key]={text:'Ainda meu texto'};s.view.questions=[question({version:'facts-v2'})];sharedRoomPatch(s);calls=[];await sharedRoomDecisionPrepare(s,oldEditor,data2);assert.equal(calls.length,0);assert.equal(oldEditor.stale,true);assert.equal(sharedRooms.decisionDrafts[oldEditor.key].text,'Ainda meu texto');

  // Exact preexisting decisions reuse the same evidence/validation form, and its submission prepares in this room.
  permissions=['chat.use','demands.decide'];
  const exact={can_create:true,can_product:false,fingerprint:'declaration',problems:[{item:0,problem:'Caso A',checks:['Navegação']}],options:[{run_id:'run',check:'Navegação',name:'Caso A',case_id:'case',commit_sha:'sha'}]};
  s=makeState(makeView({questions:[question({preexisting:exact,actions:[{kind:'preexisting',label:'Delimitar problema',can_prepare:true}]})]}));calls=[];sendHook=async()=>decision({kind:'preexisting',stages:[],effect:'Registra decisão delimitada; não retoma demanda'});
  await sharedRoomDecisionStart(s,'demand','preexisting');assert.ok($('[data-room-decision-editor]').innerHTML.includes('Observação canônica'));assert.ok($('[data-room-decision-editor]').innerHTML.includes('Registrar esta decisão não retoma'));
  await submitValues({item:'0',observation:'0',action:'ignore',scope:'demand',expires_at:until,reason:'Aceite delimitado',reviewer:'QA'});
  assert.equal(calls.length,1);assert.equal(calls[0].url,'/rooms/room/decisions');assert.equal(calls[0].data.kind,'preexisting');assert.equal(calls[0].data.preexisting.case_id,'case');assert.equal(calls[0].data.preexisting.fingerprint,'declaration');assert.equal(calls[0].data.preexisting.reason,'Aceite delimitado');assert.ok(!calls.some(c=>c.url.startsWith('/demands/')));
  assert.equal(s.confirmation.kind,'preexisting');permissions=['chat.use'];

  // The expensive exact context is fetched only when preparing, and a lost reply does not populate another session.
  permissions=['chat.use','demands.decide'];const lazyQuestion=question({actions:[{kind:'preexisting',label:'Delimitar problema',can_prepare:true}]});
  s=makeState(makeView({questions:[lazyQuestion]}));calls=[];requestHook=async()=>({...lazyQuestion,preexisting:exact});await sharedRoomDecisionStart(s,'demand','preexisting');
  assert.equal(calls.length,1);assert.equal(calls[0].url,'/rooms/room/questions/demand');assert.ok($('[data-room-decision-editor]').innerHTML.includes('Observação canônica'));assert.equal(s.decisionEditor.loading,false);
  s=makeState(makeView({questions:[lazyQuestion]}));let resolveDetail;requestHook=()=>new Promise(resolve=>{resolveDetail=resolve;});const pendingDetail=sharedRoomDecisionStart(s,'demand','preexisting');sharedRoomsReset();const nextDetailPerson=makeState();resolveDetail({...lazyQuestion,preexisting:exact});await pendingDetail;assert.equal(sharedRooms.active,nextDetailPerson);assert.equal(nextDetailPerson.decisionEditor,undefined);permissions=['chat.use'];

  // Structured histories have bounded independent pages; polling the selected page does not jump back to twenty first items.
  const firstPage=makeView({questions:[q],questions_truncated:true,questions_next_after:'demand-20',decisions:[prepared],decisions_has_more:true,decisions_next_before:'decision-20'});
  s=makeState(firstPage);sharedRooms.drafts.room='Meu rascunho';calls=[];
  requestHook=async url=>url.includes('/questions?')?{questions:[question({demand_id:'demand-21',title:'Pergunta 21'})],has_more:false,next_after:''}:url.includes('/decisions?')?{decisions:[decision({id:'decision-21',status:'succeeded',can_confirm:false,result:'Decisão 21'})],has_more:false,next_before:''}:JSON.parse(JSON.stringify(firstPage));
  assert.ok(sharedRoomQuestionsHTML(firstPage).includes('Próximas perguntas'));assert.ok(sharedRoomDecisionsHTML(firstPage).includes('Decisões anteriores'));
  await sharedRoomSectionPage(s,'questions','demand-20');assert.equal(s.view.questions.length,1);assert.equal(s.view.questions[0].demand_id,'demand-21');assert.ok($('[data-room-questions]').innerHTML.includes('Primeiras perguntas'));
  await sharedRoomSectionPage(s,'decisions','decision-20');assert.equal(s.view.decisions.length,1);assert.equal(s.view.decisions[0].id,'decision-21');assert.ok($('[data-room-decisions]').innerHTML.includes('Decisões mais recentes'));assert.equal(sharedRooms.drafts.room,'Meu rascunho');
  await sharedRoomLoad(s);assert.equal(s.view.questions[0].demand_id,'demand-21');assert.equal(s.view.decisions[0].id,'decision-21');assert.ok(calls.some(c=>c.url==='/rooms/room/questions?after=demand-20'));assert.ok(calls.some(c=>c.url==='/rooms/room/decisions?before=decision-20'));
  await sharedRoomSectionPage(s,'questions','');await sharedRoomSectionPage(s,'decisions','');assert.equal(s.view.questions[0].demand_id,'demand');assert.equal(s.view.decisions[0].id,'decision');

  // Polling a changed prepared revision requires a fresh explicit preview, not an unnoticed revision swap.
  s=makeState(makeView({decisions:[prepared]}));sharedRoomDecisionPreview(s,'decision');s.view.decisions=[decision({revision:2,effect:'Novo efeito'})];sharedRoomPatch(s);calls=[];await sharedRoomDecisionConfirm(s);assert.equal(calls.length,0);assert.equal(s.confirmationStale,true);assert.ok(!$('[data-room-confirmation]').innerHTML.includes('data-room-action="confirm-decision"'));
  sharedRoomDecisionPreview(s,'decision');assert.equal(s.confirmationStale,false);assert.ok($('[data-room-confirmation]').innerHTML.includes('Novo efeito'));

  // Registry proposals use a typed id and still require the separate concrete confirmation.
  s=makeState(makeView({questions:[question({actions:[{kind:'registry',registry_id:'proposal',label:'Preparar ajuste',can_prepare:true}]})]}));calls=[];sendHook=async()=>decision({kind:'registry',effect:'Altera somente o limite de Navegação de 60 para 120 s'});
  await sharedRoomDecisionStart(s,'demand','registry','proposal');await submitValues({});assert.equal(calls[0].data.registry_id,'proposal');assert.equal(calls[0].data.kind,'registry');assert.ok($('[data-room-confirmation]').innerHTML.includes('60 para 120'));assert.ok(!calls.some(c=>c.url.endsWith('/confirm')));

  // Historical decisions offer review independently of stopped questions, preserving a fixed origin and explicit confirmation.
  const reviewQuestion=question({actions:[{kind:'review',label:'Solicitar revisão ao responsável',can_prepare:true}]}),previousDecision=decision({id:'prior-decision',status:'succeeded',can_confirm:false,can_request_review:true,confirmed_by:'Ana',effect:'Prazo ajustado para 120 s'});
  s=makeState(makeView({questions:[],decisions:[previousDecision]}));calls=[];
  assert.ok(sharedRoomDecisionsHTML(s.view).includes('data-review-of="prior-decision"'));
  const preparedReview=decision({id:'review-request',kind:'review',review_of:'prior-decision',review_summary:'Ana: prazo ajustado para 120 s',text:'Prazo não resolve a causa',effect:'Abre pedido ao responsável sem revogar a decisão'});sendHook=async()=>preparedReview;
  await sharedRoomDecisionStart(s,'demand','review','','prior-decision');assert.ok($('[data-room-decision-editor]').innerHTML.includes('Prazo ajustado para 120 s'));assert.ok($('[data-room-decision-editor]').innerHTML.includes('não reabre')||$('[data-room-decision-editor]').innerHTML.includes('nem reabre'));
  await submitValues({text:''});assert.equal(calls.length,0);
  await submitValues({review_of:'other-demand-decision',text:'Prazo não resolve a causa'});assert.equal(calls.length,1);assert.equal(calls[0].data.kind,'review');assert.equal(calls[0].data.review_of,'prior-decision');assert.equal(calls[0].data.text,'Prazo não resolve a causa');assert.equal(calls[0].data.version,undefined);assert.equal(calls[0].data.question_id,undefined);assert.equal(calls[0].url,'/rooms/room/decisions');assert.ok(!calls.some(c=>c.url.endsWith('/confirm')));assert.ok($('[data-room-confirmation]').innerHTML.includes('Ana: prazo ajustado para 120 s'));assert.ok($('[data-room-confirmation]').innerHTML.includes('não revoga'));
  const successfulReview={...preparedReview,revision:2,status:'succeeded',can_confirm:false,result_id:'review',result:'Pedido de revisão registrado; demanda preservada.'};
  sendHook=async()=>successfulReview;requestHook=async()=>makeView({questions:[q],decisions:[successfulReview,previousDecision],reviews:[review()]});await sharedRoomDecisionConfirm(s);
  assert.equal(calls.filter(c=>c.method).length,2);assert.equal(calls[1].url,'/rooms/room/decisions/review-request/confirm');assert.equal(s.view.reviews[0].id,'review');assert.equal(s.view.questions[0].question_id,'question');assert.ok($('[data-room-reviews]').innerHTML.includes('Caio'));assert.ok($('[data-room-questions]').innerHTML.includes('Caso &lt;script&gt; bloqueia'));
  s=makeState(makeView({questions:[reviewQuestion],decisions:[{...previousDecision,can_request_review:false,review_reason:'Sem permissão para pedir revisão'}]}));calls=[];await sharedRoomDecisionStart(s,'demand','review','','prior-decision');assert.equal(s.decisionEditor,undefined);assert.ok(!sharedRoomDecisionsHTML(s.view).includes('data-kind="review"'));assert.ok(sharedRoomDecisionsHTML(s.view).includes('Sem permissão'));assert.ok(!sharedRoomQuestionsHTML(s.view).includes('data-kind="review"'));
  for(const status of ['queued','running','paused','pr_open','done','given_up']){s=makeState(makeView({status,questions:[],decisions:[previousDecision]}));await sharedRoomDecisionStart(s,'demand','review','','prior-decision');assert.equal(s.decisionEditor.review_of,'prior-decision');}
  s=makeState(makeView({questions:[],decisions:[decision({id:'uncertain',status:'unknown',can_confirm:false,can_request_review:true})]}));assert.ok(sharedRoomDecisionsHTML(s.view).includes('data-review-of="uncertain"'));assert.ok(!sharedRoomDecisionsHTML(s.view).includes('data-room-action="preview-decision"'));
  s=makeState(makeView({audit:true,decisions:[previousDecision]}));await sharedRoomDecisionStart(s,'demand','review','','prior-decision');assert.equal(s.decisionEditor,undefined);assert.ok(!sharedRoomDecisionsHTML(s.view).includes('data-kind="review"'));

  // Request retries reuse their key, and polling a new stop preserves the independently drafted review.
  s=makeState(makeView({questions:[],decisions:[previousDecision]}));calls=[];await sharedRoomDecisionStart(s,'demand','review','','prior-decision');const reviewEd=s.decisionEditor;sharedRooms.decisionDrafts[reviewEd.key]={text:'Motivo preservado'};
  sendHook=async()=>{throw new Error('resposta perdida');};await sharedRoomDecisionPrepare(s,reviewEd,{review_of:'prior-decision',text:'Motivo preservado'});
  requestHook=async()=>makeView({questions:[q],decisions:[previousDecision]});await sharedRoomLoad(s);assert.equal(s.decisionEditor,reviewEd);assert.equal(reviewEd.stale,false);assert.equal(sharedRooms.decisionDrafts[reviewEd.key].text,'Motivo preservado');
  sendHook=async()=>preparedReview;await sharedRoomDecisionPrepare(s,reviewEd,{review_of:'prior-decision',text:'Motivo preservado'});const reviewSends=calls.filter(c=>c.method);assert.equal(reviewSends.length,2);assert.deepEqual(reviewSends[0].data,reviewSends[1].data);

  // Review history escapes all authored text and shows attribution, owner, deadline and the recorded answer.
  const reviewHTML=sharedRoomReviewsHTML(makeView({reviews:[review({response_by:'Automação',response_by_id:'key:reply',status:'answered',response:'Conferir <img>'})]}));
  for(const text of ['Ana: prazo ajustado','Caio','Bia','Responsáveis e prazos','Prazo vencido não significa aceite','Automação · Integração','Conferir &lt;img&gt;','não alteram a decisão'])assert.ok(reviewHTML.includes(text),text);
  assert.ok(!reviewHTML.includes('<script>'));assert.ok(!reviewHTML.includes('data-room-action="reply-review"'));
  assert.ok(!sharedRoomReviewsHTML(makeView({audit:true,reviews:[review()]})).includes('data-room-action="reply-review"'));
  assert.ok(!sharedRoomReviewsHTML(makeView({reviews:[review({can_respond:false,reason:'Somente responsável atual'})]})).includes('data-room-action="reply-review"'));

  // The typed reply is separate from ordinary conversation and does not call any demand action.
  s=makeState(makeView({questions:[q],reviews:[review()]}));calls=[];sharedRoomReviewStart(s,'review');assert.ok($('[data-room-review-editor]').innerHTML.includes('Esta resposta encerra somente o pedido de revisão'));
  const replyEd=s.reviewEditor;$('[data-room-review-text]').value='Precisamos investigar';$('[data-room-review-form]').oninput();
  requestHook=async()=>makeView({questions:[question({version:'new-stop'})],reviews:[review()]});await sharedRoomLoad(s);assert.equal(s.reviewEditor,replyEd);assert.equal($('[data-room-review-text]').value,'Precisamos investigar');assert.equal(replyEd.stale,false);
  calls=[];await sharedRoomReviewReply(s,replyEd,'');assert.equal(calls.length,0);sendHook=async()=>{throw new Error('rede');};await sharedRoomReviewReply(s,replyEd,'Precisamos investigar');
  assert.equal(sharedRooms.reviewDrafts[replyEd.key],'Precisamos investigar');assert.ok($('[data-room-review-notice]').textContent.includes('não duplica'));
  const answeredReview=review({status:'answered',can_respond:false,response:'Precisamos investigar',response_by:'Bia',response_by_id:'bia',response_at:'2026-12-13'});
  const reopenedReply={...s,reviewEditor:undefined};sharedRooms.active=reopenedReply;s=reopenedReply;sharedRoomReviewStart(s,'review');assert.equal($('[data-room-review-text]').value,'Precisamos investigar');
  sendHook=async()=>answeredReview;requestHook=async()=>makeView({questions:[q],reviews:[answeredReview]});await $('[data-room-review-form]').onsubmit({preventDefault(){}});
  const replySends=calls.filter(c=>c.method);assert.equal(replySends.length,2);assert.equal(replySends[0].url,'/rooms/room/reviews/review/reply');assert.deepEqual(replySends[0].data,replySends[1].data);assert.match(replySends[0].data.client_key,/^[a-f0-9-]{36}$/);assert.equal(s.reviewEditor,null);assert.equal(sharedRooms.reviewDrafts[replyEd.key],undefined);assert.equal(sharedRooms.reviewAttempts[replyEd.key],undefined);assert.equal(s.view.questions[0].question_id,'question');assert.ok(calls.every(c=>c.url.startsWith('/rooms/')));

  // Current capability and ownership are checked again on every reply, and concurrent answers keep the person's draft.
  for(const change of [{can_respond:false},{with_id:'carla',with:'Carla'},{since:'2026-12-14'},{status:'answered'}]){
    s=makeState(makeView({reviews:[review()]}));sharedRoomReviewStart(s,'review');const ed=s.reviewEditor;sharedRooms.reviewDrafts[ed.key]='Minha resposta';s.view.reviews=[review(change)];sharedRoomPatch(s);calls=[];await sharedRoomReviewReply(s,ed,'Minha resposta');assert.equal(calls.length,0);assert.equal(ed.stale,true);assert.equal(sharedRooms.reviewDrafts[ed.key],'Minha resposta');assert.equal($('[data-room-review-submit]').disabled,true);
  }
  s=makeState(makeView({audit:true,reviews:[review()]}));sharedRoomReviewStart(s,'review');assert.equal(s.reviewEditor,undefined);
  s=makeState(makeView({reviews:[review()]}));sharedRoomReviewStart(s,'review');const conflictReply=s.reviewEditor;sharedRooms.reviewDrafts[conflictReply.key]='Minha resposta';calls=[];
  sendHook=async()=>{throw failure(409,'Já respondida',{review:answeredReview});};requestHook=async()=>makeView({reviews:[answeredReview]});await sharedRoomReviewReply(s,conflictReply,'Minha resposta');assert.equal(conflictReply.stale,true);assert.equal(sharedRooms.reviewDrafts[conflictReply.key],'Minha resposta');assert.ok($('[data-room-review-context]').innerHTML.includes('Resposta registrada por Bia'));assert.ok($('[data-room-reviews]').innerHTML.includes('Precisamos investigar'));const replyConflictCount=calls.length;await sharedRoomReviewReply(s,conflictReply,'Minha resposta');assert.equal(calls.length,replyConflictCount);
  s.view.reviews=[];sharedRoomReviewPatch(s);assert.ok($('[data-room-review-context]').innerHTML.includes('Resposta registrada por Bia'));

  // Review pages stay bounded and selected across polls without replacing the current questions.
  const reviewsPage=makeView({questions:[q],reviews:[review()],reviews_has_more:true,reviews_next_before:'review-20'});s=makeState(reviewsPage);calls=[];
  requestHook=async url=>url.includes('/reviews?')?{reviews:[review({id:'review-21'})],has_more:false,next_before:''}:JSON.parse(JSON.stringify(reviewsPage));
  assert.ok(sharedRoomReviewsHTML(reviewsPage).includes('Revisões anteriores'));await sharedRoomSectionPage(s,'reviews','review-20');assert.equal(s.view.reviews.length,1);assert.equal(s.view.reviews[0].id,'review-21');assert.equal(s.view.questions[0].demand_id,'demand');assert.ok($('[data-room-reviews]').innerHTML.includes('Revisões mais recentes'));
  await sharedRoomLoad(s);assert.equal(s.view.reviews[0].id,'review-21');assert.ok(calls.some(c=>c.url==='/rooms/room/reviews?before=review-20'));await sharedRoomSectionPage(s,'reviews','');assert.equal(s.view.reviews[0].id,'review');

  // An exact decision prepared by someone else exposes the canonical review owner and accepted condition.
  const canonicalPreview=sharedRoomDecisionDetailsHTML(decision({kind:'preexisting',preexisting:undefined,preexisting_context:{reviewer:'QA <responsável>',reason:'Exceção até corrigir A',effect:'Somente assinatura A',name:'Fonte canônica'}}));
  assert.ok(canonicalPreview.includes('QA &lt;responsável&gt;')&&canonicalPreview.includes('Exceção até corrigir A')&&canonicalPreview.includes('Somente assinatura A'));

  // Preparing from historical decisions returns to the latest page, preserving the newly prepared preview on poll.
  s=makeState(makeView({questions:[q],decisions:[previousDecision]}));s.decisionsBefore='older-cursor';sendHook=async()=>prepared;requestHook=async()=>makeView({questions:[q],decisions:[prepared]});await sharedRoomDecisionStart(s,'demand','guidance');await sharedRoomDecisionPrepare(s,s.decisionEditor,data2);assert.equal(s.decisionsBefore,'');await sharedRoomLoad(s);assert.equal(s.confirmation.id,'decision');assert.ok($('[data-room-confirmation]').innerHTML.includes('data-room-action="confirm-decision"'));

  // Unknown completion after restart is never offered as a fresh confirmation.
  s=makeState(makeView({decisions:[decision({status:'unknown',can_confirm:true})]}));calls=[];sharedRoomDecisionPreview(s,'decision');await sharedRoomDecisionConfirm(s);assert.equal(calls.length,0);
  assert.ok(!sharedRoomDecisionsHTML(s.view).includes('data-room-action="preview-decision"'));

  // Permission loss clears structured history and previews, retaining only own unsent input.
  s=makeState(makeView({questions:[q],decisions:[prepared]}));sharedRoomDecisionPreview(s,'decision');sharedRooms.decisionDrafts.own={text:'Meu texto'};sharedRoomPatch(s);sharedRoomFailure(s,failure(403,'removida'));
  for(const key of ['questions','decisions','confirmation','decision-editor'])assert.equal($('[data-room-'+key+']').innerHTML,'');assert.equal(sharedRooms.decisionDrafts.own.text,'Meu texto');assert.equal(s.confirmation,null);

  // Late preparation/confirmation results from a previous sign-in cannot appear in the next session.
  s=makeState(makeView({questions:[q]}));await sharedRoomDecisionStart(s,'demand','guidance');let resolvePrepare;sendHook=()=>new Promise(resolve=>{resolvePrepare=resolve;});const pendingPrepare=sharedRoomDecisionPrepare(s,s.decisionEditor,data2);sharedRoomsReset();
  const nextPreparePerson=makeState();resolvePrepare(prepared);await pendingPrepare;assert.equal(sharedRooms.active,nextPreparePerson);assert.equal(nextPreparePerson.confirmation,undefined);assert.equal(Object.keys(sharedRooms.decisionDrafts).length,0);
  s=makeState(makeView({decisions:[prepared]}));sharedRoomDecisionPreview(s,'decision');let resolveConfirm;sendHook=()=>new Promise(resolve=>{resolveConfirm=resolve;});const pendingConfirm=sharedRoomDecisionConfirm(s);sharedRoomsReset();
  const nextConfirmPerson=makeState();resolveConfirm(decision({status:'succeeded',result:'Não exibir'}));await pendingConfirm;assert.equal(sharedRooms.active,nextConfirmPerson);assert.equal(nextConfirmPerson.confirmation,undefined);assert.ok(!$('[data-room-confirmation]').innerHTML.includes('Não exibir'));

  // A revocation in the same open room also invalidates requests admitted before the loss of access.
  s=makeState(makeView({questions:[q],decisions:[prepared]}));let resolveOldRead;requestHook=()=>new Promise(resolve=>{resolveOldRead=resolve;});const oldRead=sharedRoomLoad(s);sharedRoomFailure(s,failure(403,'participação removida'));resolveOldRead(makeView({questions:[q],decisions:[prepared]}));await oldRead;assert.equal(s.view,null);assert.equal(s.denied,true);assert.equal($('[data-room-decisions]').innerHTML,'');
  s=makeState(makeView({decisions:[prepared]}));sharedRoomDecisionPreview(s,'decision');let resolveOldConfirm;sendHook=()=>new Promise(resolve=>{resolveOldConfirm=resolve;});const oldConfirm=sharedRoomDecisionConfirm(s);sharedRoomFailure(s,failure(403,'participação removida'));resolveOldConfirm(decision({status:'succeeded',result:'Histórico removido'}));await oldConfirm;assert.equal(s.view,null);assert.equal(s.confirmation,null);assert.equal($('[data-room-confirmation]').innerHTML,'');

  // Late replies cannot cross access revocation or sign-in; only the own unsent response survives revocation.
  s=makeState(makeView({reviews:[review()]}));sharedRoomReviewStart(s,'review');const revokedReply=s.reviewEditor;sharedRooms.reviewDrafts[revokedReply.key]='Ainda meu texto';let resolveRevokedReply;
  sendHook=()=>new Promise(resolve=>{resolveRevokedReply=resolve;});const oldReply=sharedRoomReviewReply(s,revokedReply,'Ainda meu texto');sharedRoomFailure(s,failure(403,'participação removida'));
  resolveRevokedReply(answeredReview);await oldReply;assert.equal(s.view,null);assert.equal(s.reviewEditor,null);assert.equal(sharedRooms.reviewDrafts[revokedReply.key],'Ainda meu texto');for(const key of ['reviews','review-editor'])assert.equal($('[data-room-'+key+']').innerHTML,'');
  s=makeState(makeView({reviews:[review()]}));sharedRoomReviewStart(s,'review');const signingReply=s.reviewEditor;sharedRooms.reviewDrafts[signingReply.key]='Texto da sessão antiga';let rejectSignedReply;
  sendHook=()=>new Promise((_,reject)=>{rejectSignedReply=reject;});const signedReply=sharedRoomReviewReply(s,signingReply,'Texto da sessão antiga');sharedRoomsReset();const nextReviewPerson=makeState();rejectSignedReply(failure(403,'antiga'));await signedReply;
  assert.equal(sharedRooms.active,nextReviewPerson);assert.equal(nextReviewPerson.denied,false);assert.equal(Object.keys(sharedRooms.reviewDrafts).length,0);assert.equal(Object.keys(sharedRooms.reviewAttempts).length,0);assert.equal($('[data-room-reviews]').innerHTML,'');

  // Sua vez makes actionable reviews discoverable without a notification device, with bounded independent pagination.
  permissions=['chat.use','demands.operate'];sharedRooms.inbox=null;calls=[];
  const inboxFirst={reviews:[review({demand_title:'Demanda <script>'})],has_more:true,next_before:'review-20'};
  requestHook=async url=>url.includes('?before=')?{reviews:[review({id:'review-21',room_id:'room-two',demand_title:'Outra demanda'})],has_more:false,next_before:''}:inboxFirst;
  await sharedRoomReviewInboxLoad();assert.equal(calls[0].url,'/room-reviews');assert.equal(sharedRoomReviewInboxPending(),true);
  const inboxHTML=$('#you-reviews').innerHTML;for(const text of ['Revisões aguardando sua resposta','Demanda &lt;script&gt;','Ana: prazo ajustado','Responsável: Bia','href="#/rooms/room"','data-room-review-link="review"'])assert.ok(inboxHTML.includes(text),text);assert.ok(!inboxHTML.includes('<script>'));
  await sharedRoomReviewInboxPage('review-20');assert.equal(calls[1].url,'/room-reviews?before=review-20');assert.equal(sharedRooms.inbox.page.reviews.length,1);assert.equal(sharedRooms.inbox.page.reviews[0].id,'review-21');assert.ok($('#you-reviews').innerHTML.includes('Revisões mais recentes'));
  await sharedRoomReviewInboxLoad();assert.equal(calls[2].url,'/room-reviews?before=review-20');assert.equal(sharedRooms.inbox.page.reviews[0].id,'review-21');await sharedRoomReviewInboxPage('');assert.equal(sharedRooms.inbox.page.reviews[0].id,'review');
  requestHook=async()=>({reviews:[],has_more:true,next_before:'filtered-20'});await sharedRoomReviewInboxLoad();assert.equal(sharedRoomReviewInboxPending(),true);assert.ok($('#you-reviews').innerHTML.includes('data-review-inbox="older"'));assert.ok($('#you-reviews').innerHTML.includes('Nenhuma revisão pendente nesta página'));
  requestHook=async()=>inboxFirst;await sharedRoomReviewInboxLoad();
  requestHook=async()=>{throw new Error('rede');};await sharedRoomReviewInboxLoad();assert.ok($('#you-reviews').innerHTML.includes('Não foi possível consultar'));assert.equal(sharedRooms.inbox.page.reviews[0].id,'review');
  requestHook=async()=>{throw failure(403,'sem acesso');};await sharedRoomReviewInboxLoad();assert.equal(sharedRooms.inbox.page,null);assert.ok(!$('#you-reviews').innerHTML.includes('Demanda &lt;script&gt;'));
  permissions=['chat.use'];calls=[];await sharedRoomReviewInboxLoad();assert.equal(calls.length,0);assert.equal(sharedRooms.inbox,null);assert.equal($('#you-reviews').innerHTML,'');assert.equal(sharedRoomReviewInboxPending(),false);

  // Login reset, a room revocation, and a completed response invalidate an admitted inbox read.
  permissions=['chat.use','demands.operate'];let resolveInbox;requestHook=()=>new Promise(resolve=>{resolveInbox=resolve;});const oldInbox=sharedRoomReviewInboxLoad();sharedRoomsReset();state.user={id:'next-person',kind:'user'};resolveInbox(inboxFirst);await oldInbox;assert.equal(sharedRooms.inbox,null);assert.ok(!$('#you-reviews').innerHTML.includes('Demanda &lt;script&gt;'));
  s=makeState(makeView({reviews:[review()]}));let resolveRevokedInbox;requestHook=()=>new Promise(resolve=>{resolveRevokedInbox=resolve;});const revokedInbox=sharedRoomReviewInboxLoad();sharedRoomFailure(s,failure(403,'participação removida'));resolveRevokedInbox(inboxFirst);await revokedInbox;assert.equal(sharedRooms.inbox.page,null);assert.equal(sharedRooms.inbox.loading,false);
  requestHook=async()=>({...inboxFirst,has_more:false});await sharedRoomReviewInboxLoad();assert.equal(sharedRooms.inbox.page.reviews.length,1);let resolveAnsweredInbox;requestHook=()=>new Promise(resolve=>{resolveAnsweredInbox=resolve;});const answeredInbox=sharedRoomReviewInboxLoad();sharedRoomReviewInboxRemove(r=>r.id==='review');resolveAnsweredInbox(inboxFirst);await answeredInbox;assert.equal(sharedRooms.inbox.page.reviews.length,0);assert.equal(sharedRoomReviewInboxPending(),false);assert.equal($('#you-reviews').innerHTML,'');
  permissions=['chat.use'];
  console.log('Shared room interface checks passed');
})().catch(err=>{console.error(err);process.exitCode=1;});

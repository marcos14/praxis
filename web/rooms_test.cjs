const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const source = fs.readFileSync(path.join(__dirname, 'app.js'), 'utf8').replaceAll('\r\n', '\n');
const start = source.indexOf('// Shared rooms contain human messages only.');
const end = source.indexOf('// Conversa (Praxis 2 DS, Conversa; phase 3 of the coordinator):', start);
if (start < 0 || end < start) throw new Error('Shared room interface missing');
const tests = fs.readFileSync(__filename, 'utf8').replaceAll('\r\n', '\n').split('// RUN TESTS\n')[1];
if (!tests) throw new Error('Shared room checks missing');
return vm.runInNewContext(source.slice(start, end) + '\n' + tests, {
  require, console, URLSearchParams, crypto: require('node:crypto').webcrypto,
  setTimeout: () => 1, clearTimeout: () => {}, process,
}, {filename: 'shared-room-tests.js'});

// RUN TESTS
const assert = require('node:assert/strict');
const esc = value => String(value ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const date = value => value, icon = () => '<svg></svg>', demandHref = id => '#/demands/' + id;
let permissions = ['chat.use'];
const can = permission => permissions.includes(permission);
const document = {hidden:false,activeElement:null};
const nodes = new Map();
const $ = selector => {
  if (!nodes.has(selector)) nodes.set(selector, {
    innerHTML:'',textContent:'',value:'',hidden:false,disabled:false,open:false,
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
  sharedRooms.active=s;sharedRooms.drafts={};sharedRooms.attempts={};return s;
};
let calls=[],requestHook=async () => makeView(),sendHook=async () => ({replayed:false});
const request = async url => {calls.push({url});return requestHook(url);};
const send = async (url,data,method='POST') => {calls.push({url,data,method});return sendHook(url,data,method);};
const failure = (status,message,response) => Object.assign(new Error(message),{status,response});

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
  console.log('Shared room interface checks passed');
})().catch(err=>{console.error(err);process.exitCode=1;});

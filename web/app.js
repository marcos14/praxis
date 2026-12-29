const $ = (s, root = document) => root.querySelector(s);
const $$ = (s, root = document) => [...root.querySelectorAll(s)];
const esc = value => String(value ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
// Internal stage identifiers do not change; only the names shown in the panel do. One name per
// stage in the whole panel (stageLabel); the board columns keep names of their own.
const stageNames = {analysis:'Análise',development:'Desenvolvimento',testing:'Testes',review:'Homologação',publish:'Pull request'};
// The roles of an account: the stages, the coordination of the stops (decision 41) and the answers
// of the chat (phase 3 of the coordinator), the last two taken by no new account unless marked.
const roleNames = {...stageNames,coordination:'Coordenação',chat:'Conversa'};
// The models an account uses in a role when they differ from its own (Agentes, Equipe): " · Coordenação: modelo".
const roleModelsText=a=>Object.entries(a.role_models||{}).map(([s,m])=>' · '+esc(roleNames[s]||s)+': '+esc(m)).join('');
const statusNames = {prerequisites_pending:'Aguardando pré-requisitos',queued:'Na fila',running:'Em execução',waiting_agent:'Aguardando agente',awaiting_approval:'Aguardando aprovação',rule_blocked:'Bloqueada: regra de negócio',link_pending:'Aguardando decisão: demanda ligada',preexisting_pending:'Aguardando decisão: problema preexistente',unverifiable_pending:'Aguardando decisão: critério não verificável',paused:'Pausada',cancelled:'Cancelada',failed:'Precisa de atenção',pr_open:'PR aberto',merged:'PR concluído',pr_abandoned:'PR abandonado',closed:'Concluída sem PR',given_up:'Encerrada sem conclusão',passed:'Aprovado',changes_requested:'Reprovado',blocked:'Bloqueado',interrupted:'Interrompida'};
const icons = {
 grid:'<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>',
 layers:'<path d="m12 3 9 5-9 5-9-5 9-5Z"/><path d="m3 12 9 5 9-5M3 16l9 5 9-5"/>',
 list:'<rect x="4" y="3" width="16" height="18" rx="3"/><path d="M8 8h8M8 12h8M8 16h5"/>',
 box:'<path d="m12 3 9 5v9l-9 5-9-5V8l9-5Zm0 10 9-5M12 13 3 8m9 5v9M7.5 5.5l9 5"/>',
 bot:'<rect x="4" y="7" width="16" height="14" rx="4"/><path d="M12 3v4M1 12v4m22-4v4M8 12h.01M16 12h.01M9 17h6"/>',
 plug:'<path d="M8 3v5m8-5v5M6 8h12v4a6 6 0 0 1-12 0V8Zm6 10v4"/>',
 plus:'<path d="M12 5v14M5 12h14"/>',
 check:'<path d="m5 12 4 4L19 6"/>',
 shield:'<path d="m12 3 8 3v6c0 5-8 9-8 9s-8-4-8-9V6l8-3Z"/><path d="m8 12 3 3 5-6"/>',
 branch:'<circle cx="6" cy="4" r="2"/><circle cx="18" cy="6" r="2"/><circle cx="6" cy="20" r="2"/><path d="M6 6v12m0-4c8 0 12-2 12-6"/>',
 clock:'<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
 code:'<path d="m8 7-5 5 5 5m8-10 5 5-5 5m-3-14-2 18"/>',
 search:'<circle cx="10.5" cy="10.5" r="6.5"/><path d="m16 16 5 5"/>',
 close:'<path d="m6 6 12 12M18 6 6 18"/>',
 logout:'<path d="M9 4H4v16h5m6-12 4 4-4 4M9 12h10"/>',
 edit:'<path d="m16 3 5 5-12 12-6 1 1-6L16 3Zm-3 3 5 5"/>',
 file:'<path d="M14 3H5v18h14V8l-5-5Zm0 0v5h5M8 13h8M8 17h5"/>',
 eye:'<path d="M2 12s3-7 10-7 10 7 10 7-3 7-10 7-10-7-10-7Z"/><circle cx="12" cy="12" r="3"/>',
 gauge:'<path d="M4 18a9 9 0 1 1 16 0"/><path d="m12 14 4-5"/><circle cx="12" cy="14" r="1.4"/>',
 team:'<circle cx="9" cy="8" r="3.2"/><path d="M3 20c0-3.3 2.7-6 6-6s6 2.7 6 6"/><circle cx="17" cy="9" r="2.5"/><path d="M16.5 14.2c2.6.4 4.5 2.7 4.5 5.8"/>',
 terminal:'<rect x="3" y="4" width="18" height="16" rx="2.5"/><path d="m7 9 3 3-3 3m5.5 0H17"/>',
 message:'<path d="M4 5h16v11H9l-5 4V5Z"/>',
 alert:'<path d="M12 3 2 20h20L12 3Z"/><path d="M12 10v4m0 3h.01"/>',
 info:'<circle cx="12" cy="12" r="9"/><path d="M12 11v5m0-8h.01"/>',
 columns:'<rect x="3" y="4" width="5" height="16" rx="1.5"/><rect x="10" y="4" width="5" height="11" rx="1.5"/><rect x="17" y="4" width="4" height="7" rx="1.5"/>',
 flag:'<path d="M5 21V4m0 0h12l-2.5 4L17 12H5"/>',
 pause:'<path d="M9 5v14M15 5v14"/>',
 back:'<path d="M15 6l-6 6 6 6"/>'
};
icons.clip='<path d="m20 11.5-8.2 8.2a5 5 0 0 1-7.1-7.1L13.3 4a3.4 3.4 0 0 1 4.8 4.8l-8.6 8.6a1.7 1.7 0 0 1-2.4-2.4l7.9-7.9"/>';
icons.flow='<path d="M4 8h13l-3-3M20 16H7l3 3"/>';
icons.monitor='<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/>';
icons.book='<path d="M5 4.5A1.5 1.5 0 0 1 6.5 3H19v15H6.5A1.5 1.5 0 0 0 5 19.5v-15Z"/><path d="M5 19.5A1.5 1.5 0 0 0 6.5 21H19M9 7h6"/>';
icons.image='<rect x="3" y="4" width="18" height="16" rx="2"/><circle cx="9" cy="10" r="2"/><path d="m21 16-5-5-9 9"/>';
icons.user='<circle cx="12" cy="8" r="4"/><path d="M4 21c0-4.4 3.6-8 8-8s8 3.6 8 8"/>';
icons.chev='<path d="M9.5 6l6 6-6 6"/>';
icons.down='<path d="M6 9.5l6 6 6-6"/>';
icons.inbox='<path d="M4 13l2.5-7h11L20 13v5.5H4V13Z"/><path d="M4 13h4.5l1 2h5l1-2H20"/>';
icons.bell='<path d="M6.5 16.5V11a5.5 5.5 0 0 1 11 0v5.5l1.5 2h-14l1.5-2z"/><path d="M10 20.5h4"/>';
const icon = name => `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${icons[name] || icons.file}</svg>`;
// Kind of demand, required at creation; demands created before the field have none.
const demandKinds = {bug:'Correção (bug)',improvement:'Melhoria',test:'Teste'};
// A demand of kind test (decision 54) only tests a card a person developed on a branch.
const kindIcon=k=>k==='bug'?'edit':k==='test'?'shield':'plus';
const testKindLabel='Teste: card já desenvolvido em uma branch';
const shaSpan=s=>`<span class="px-mono" title="${esc(s||'')}">${esc((s||'').slice(0,12))}</span>`;
// How a closed demand of kind test ended (core.TestOutcome).
function testOutcome(d){
  const t=d.test||{},b=`<span class="px-mono">${esc(t.branch||'')}</span>`;
  if((d.moves||[]).length)return `O teste foi encerrado por uma pessoa, sem publicar nada na branch ${b}.`;
  return t.pushed_sha?`Teste aprovado. Os testes criados foram publicados na branch ${b} (commit ${shaSpan(t.pushed_sha)}), sem PR.`:`Teste aprovado. O que foi desenvolvido na branch ${b} (commit ${shaSpan(t.head_sha)}) já estava coberto por testes: nenhum teste novo foi publicado.`;
}
// Whose move it is (Praxis 2 DS, Situacao): five families, always icon and word. The family of a
// demand comes from its card in GET /board (api/board.go, family), which every refresh loads: the
// panel never derives it. "Em espera" says which wait it is; the other families name themselves.
const familyNames={you:['user','Sua vez'],run:['bot','Em execução'],fail:['alert','Parada'],done:['branch','PR aberto']};
const idleIcons={paused:'pause',cancelled:'close',closed:'check',given_up:'alert',merged:'check',pr_abandoned:'close'};
// Result of a run, in the same families: [family, icon, label].
const runResults={running:['run','bot','Em execução'],passed:['done','check','Aprovado'],changes_requested:['fail','back','Reprovado'],blocked:['fail','alert','Bloqueado'],failed:['fail','alert','Falhou'],interrupted:['idle','pause','Interrompida']};
// Card of a demand in the board loaded last; null while the board has not loaded (or failed).
const boardIndex=new WeakMap();
function cardOf(id){const b=state.board;if(!b)return null;let m=boardIndex.get(b);if(!m)boardIndex.set(b,m=new Map(b.cards.map(c=>[c.id,c])));return m.get(id)||null;}
// The stage a demand is in for a person: the lane the server derived (core.Lane), which the board,
// the list and the page then agree on; without it (no board yet, demand outside the flow), its stage.
const stageOf=(d,c=cardOf(d.id))=>c?.lane||c?.stage||d.stage;
// {family,icon,label,reason} of a demand from its card; reason is the short phrase of what is
// missing, shown beside the pill and never in it. Without a card the status keeps its name and
// gets no family.
function situation(c,status){
  const f=c?.family,st=c?.status||status;
  // A stop whose question is with another person (a product with an owner): the name and the time,
  // in the words of the server (c.question.phrase), kept current by tick.
  if(f==='them'&&c.question)return {family:'them',icon:'user',label:c.question.phrase,html:withPhrase(c.question),reason:''};
  if(familyNames[f])return {family:f,icon:familyNames[f][0],label:familyNames[f][1],reason:attentionNames[c.attention?.kind]||c.human_check||''};
  // A wait that resolves by itself comes in words from the server (c.wait): the same on every screen.
  if(f==='idle'&&c.wait)return {family:f,icon:'clock',label:c.wait,reason:''};
  return {family:f==='idle'?f:'',icon:f==='idle'?idleIcons[st]||'clock':'info',label:statusNames[st]||st||'',reason:''};
}
const runSituation=status=>{const r=runResults[status];return r?{family:r[0],icon:r[1],label:r[2]}:{family:'',icon:'info',label:statusNames[status]||status||''};};
// The pill carries px itself: screens not yet migrated get the font and the icon size of the DS
// without the scope reaching the rest of them. "Sua vez" is the only solid one.
const statusPill=s=>`<span class="px px-status${s.family&&s.family!=='idle'?' px-status--'+s.family:''}">${icon(s.icon)}${s.html||esc(s.label)}</span>`;
// "Com Ana há 12 min" (engine.WithPhrase) as the server wrote it; tick counts the minutes on the
// same rule (core.Elapsed) while it is under a day, after which the server says the date.
const withPhrase=q=>`<span data-with="${esc(q.since||'')}" data-who="${esc(q.with||'')}">${esc(q.phrase)}</span>`;
const elapsedText=ms=>{const m=Math.floor(ms/60000),h=Math.floor(m/60);return m<1?'menos de 1 min':m<60?m+' min':m<1440?(m%60===0||m>=600?h+' h':`${h} h ${m%60} min`):Math.floor(m/1440)+' d';};
const demandPill=(id,status)=>statusPill(situation(cardOf(id),status));
const runPill=status=>statusPill(runSituation(status));
const date = v => v ? new Date(v).toLocaleString('pt-BR',{day:'2-digit',month:'short',hour:'2-digit',minute:'2-digit'}) : '—';
const safeURL = v => {try{const u=new URL(v);return ['https:','http:'].includes(u.protocol)?u.href:'#'}catch{return '#'}};
let state = {user:null,products:[],agents:[],demands:[],users:[],roles:null,tokens:[],page:'sua-vez',detail:null,detailError:null,list:{tab:'sua-vez',q:'',product:'',page:1},board:null,boardSearch:'',boardSort:'',boardProduct:'',boardClosed:false,triage:null,triageProduct:'',triageDecided:false};
let refreshBusy = false, refreshAgain = false;
const modal = $('#modal');
// The confirmation of an action (confirmDialog), stacked over the modal when one is open.
const ask = $('#ask');
// Page of a demand: no periodic redraw. A stream (GET /demands/{id}/stream, Server-Sent Events)
// says when the demand changed; only then the page reads it again and redraws, keeping the
// scroll and what was open. Without the stream the page stays still and offers "Atualizar agora".
const watch = {id:null,es:null,key:'',live:false,off:false,busy:false,again:false,stale:false,timer:0};
// The hash points to the demand that is loaded: the stream, not the timer, keeps it current.
const watching = () => {const p=hashParts();return p[0]==='demands'&&!!p[1]&&state.detail?.demand.id===p[1];};
function watchStop(){watch.es?.close();watch.es=null;clearTimeout(watch.timer);watch.timer=0;watch.live=false;}
function watchNote(){
  const el=$('#detail-live');if(!el)return;
  if(watch.live){el.innerHTML='<i class="live-dot"></i>Atualiza sozinha quando algo muda';return;}
  if(!watch.off){el.textContent='';return;}
  el.innerHTML='Atualização automática indisponível <button type="button" class="btn text small" id="detail-reload">Atualizar agora</button>';
  $('#detail-reload').onclick=()=>refresh();
}
function watchDetail(){
  const id=state.user&&!state.user.must_change&&watching()?state.detail.demand.id:null;
  if(id!==watch.id){watchStop();watch.id=id;watch.off=false;}
  // A tab in the background gives its connection back (browsers allow few per server over HTTP).
  if(!id||document.hidden){watchStop();return;}
  if(watch.es)return;
  if(!window.EventSource){watch.off=true;watchNote();return;}
  const es=watch.es=new EventSource('/api/v1/demands/'+encodeURIComponent(id)+'/stream');
  const down=()=>{if(watch.es!==es&&watch.es)return;watch.timer=0;watch.live=false;watch.off=true;watchNote();};
  // Every connection reads the demand once: what changed while there was none is not lost.
  es.onopen=()=>{if(watch.es!==es)return;clearTimeout(watch.timer);watch.timer=0;watch.live=true;watch.off=false;watchNote();syncDetail();};
  es.addEventListener('change',()=>{if(watch.es===es)syncDetail();});
  es.onerror=()=>{
    if(watch.es!==es)return;
    // The server ends each stream after some minutes and the browser reconnects by itself: only a
    // reconnection that takes long is shown, counted from the first failure (each attempt that
    // fails comes here again).
    if(es.readyState!==EventSource.CLOSED){if(!watch.timer)watch.timer=setTimeout(down,8000);return;}
    // A refused stream (expired access, proxy error) is closed for good: the demand is read once
    // (an expired access goes to the login) and the stream is tried again.
    clearTimeout(watch.timer);watch.es=null;down();
    watch.timer=setTimeout(async()=>{watch.timer=0;await syncDetail();watchDetail();},15000);
  };
}
// What the page of a demand shows: the demand and the situation of its card.
const detailKey=data=>{const c=cardOf(data.demand.id);return JSON.stringify(data)+(c?'|'+c.family+'|'+(c.attention?.kind||''):'');};
async function syncDetail(){
  const id=watch.id;if(!id||!state.user)return;
  if(watch.busy){watch.again=true;return;}
  watch.busy=true;
  try{
    do{
      watch.again=false;
      // The card of the demand comes along: the page shows whose move it is from it (cardOf).
      const [data,board]=await Promise.all([request('/demands/'+encodeURIComponent(id)),request('/board').catch(()=>null)]);
      if(board){state.board=board;drawSide();}
      if(watch.id!==id||state.detail?.demand.id!==id)return;
      const key=detailKey(data);
      if(key!==watch.key){state.detail=data;watch.key=key;watch.stale=true;}
    }while(watch.again);
    redrawDetail();
  }catch{}finally{watch.busy=false}
}
// An open detail (evidence of a run, output of an activity) is found again by run and title; a
// folded output (pxMore), by run and its place, since several share a title.
function detailsKey(el){
  const act=el.closest('li[data-key]'),run=el.closest('[data-run-id]')?.dataset.runId||'';
  return act?`a|${el.closest('[data-live]')?.dataset.live}|${act.dataset.key}`:el.dataset.more?`m|${run}|${el.dataset.more}`:`r|${run}|${($('summary',el)?.textContent||'').replace(/\s*[(:].*$/,'')}`;
}
// Redraws the page of the demand with what changed, leaving the reader where they were. With a
// dialog open (a confirmation included) the redraw waits for it to close.
function redrawDetail(){
  if(watch.stale&&!modal.open&&!ask.open&&!moreOpen()&&state.user&&!state.user.must_change&&watching()&&$('#content'))renderKeeping();
}
// The control that had the focus, found again after a redraw by its id, its name in its form (an
// option of a decision) or its first data-* key.
function focusKey(el){
  if(!el||!$('#content')?.contains(el))return '';
  if(el.id)return '#'+CSS.escape(el.id);
  if(el.name&&el.form?.id)return `#${CSS.escape(el.form.id)} [name="${CSS.escape(el.name)}"]`+(['radio','checkbox'].includes(el.type)?`[value="${CSS.escape(el.value)}"]`:'');
  // The title of a folded block (summary): by the key of the block, when the page has one with it only.
  const more=el.localName==='summary'&&el.parentElement?.dataset.more;
  if(more){const s=`details[data-more="${CSS.escape(more)}"]>summary`;if($$('#content '+s).length===1)return '#content '+s;}
  const a=[...el.attributes].find(x=>x.name.startsWith('data-'));
  return a?`${el.localName}[${a.name}="${CSS.escape(a.value)}"]`:'';
}
// A form of the page with something changed and not saved yet (against what it was drawn with). The
// page is not drawn again by itself under it: the redraw would bring the saved values back.
function unsaved(){
  return $$('#content form').some(f=>[...f.elements].some(c=>{
    if(c.type==='checkbox'||c.type==='radio')return c.checked!==c.defaultChecked;
    if(c.localName==='select')return [...c.options].some(o=>o.defaultSelected)?[...c.options].some(o=>o.selected!==o.defaultSelected):c.selectedIndex>0;
    return 'defaultValue' in c&&c.type!=='file'&&c.type!=='hidden'&&c.value!==c.defaultValue;
  }));
}
// A redraw keeps what was open and what was closed (the latest run opens by default), and the
// decision being made on the page: while it asks the same thing (data-sig), the form on screen,
// with what was marked, typed and attached, takes the place of the one just drawn.
function renderKeeping(){
  watch.stale=false;
  const x=scrollX,y=scrollY,open=new Map($$('#content details').map(el=>[detailsKey(el),el.open])),was=document.activeElement,focus=focusKey(was),had=$('#content')?.contains(was);
  const kept=$('#decision'),asked=$('[data-ask-form] textarea')?.value||'';
  render();
  const fresh=$('#decision');
  if(kept&&fresh&&fresh.dataset.sig===kept.dataset.sig){fresh.replaceWith(kept);kept.dispatchEvent(new Event('change'));}
  // The answer being written to the question of the coordinator stays (askHTML).
  const reply=$('[data-ask-form] textarea');if(reply&&asked&&!reply.value)reply.value=asked;
  $$('#content details').forEach(el=>{const k=detailsKey(el);if(open.has(k))el.open=open.get(k)});
  fitClamps();
  scrollTo(x,y);
  // A redraw does not take the focus away: the same control gets it back; when the action it
  // offered is gone (the state changed), the next step does, which says what changed.
  // A control of the decision kept on screen is the same element: it gets the focus back as it is
  // (its submit button has no key, and a redraw that waited for a confirmation finds it there).
  if(had)(was.isConnected&&$('#content').contains(was)?was:$(focus||'#next-step')||$('#next-step'))?.focus({preventScroll:true});
}
modal.addEventListener('close',()=>setTimeout(redrawDetail,0));
ask.addEventListener('close',()=>setTimeout(redrawDetail,0));
document.addEventListener('visibilitychange',()=>{if(state.user)watchDetail();});
async function request(path, options = {}) {
  const res = await fetch('/api/v1'+path, {credentials:'same-origin',...options,headers:{'Content-Type':'application/json',...options.headers}});
  const data = await res.json();
  if (!res.ok) {
    if(res.status===401 && path!=='/session'){state.user=null;loginView();}
    // A temporary password must be changed first: the server refuses everything else.
    else if(res.status===403 && data.error==='troque a senha para continuar' && state.user){state.user.must_change=true;if(ask.open)ask.close();if(modal.open)modal.close();if(!$('#password-form'))passwordView();}
    const error=new Error(data.error || 'Não foi possível concluir a ação.');error.status=res.status;error.response=data;throw error;
  }
  return data;
}
const send = (path, value, method='POST') => request(path,{method,body:JSON.stringify(value)});
// Multipart upload (zip attachment): the browser sets the Content-Type with its boundary.
async function upload(path, data, method='POST'){
  const res=await fetch('/api/v1'+path,{credentials:'same-origin',method,body:data});
  let out={};try{out=await res.json()}catch{}
  if(!res.ok){if(res.status===401){state.user=null;loginView();}throw new Error(out.error||'Não foi possível enviar o anexo.');}
  return out;
}
// toasts counts the toasts shown, so a step can tell whether an action said something (youNext).
let toasts=0;
function toast(text){toasts++;$('#toast').textContent=text;$('#toast').classList.add('show');setTimeout(()=>$('#toast').classList.remove('show'),4500);}
// What the panel offers follows the permissions of the identity (GET /me); the server checks each route again.
const can = perm => !!state.user?.permissions?.includes(perm);
// Pages that need a permission; without it, the hash falls back to "Sua vez", the home page.
// A triage is a run without a demand: its name stays out of stageNames, which lists the stages of a demand.
const stageLabel = s => stageNames[s]||({triage:'Triagem de card',proof:'Prova no destino',health:'Saúde do produto'}[s])||s||'';
// The owner of a product sees the page Coordenador only for the authorizations of their products; the
// owner and the backup, for the level of trust of the coordinator in them (mine: GET /products).
const ownsProduct=()=>state.user?.kind==='user'&&(state.products||[]).some(p=>p.owner===state.user.id||p.owner_backup===state.user.id||p.mine);
const pagePerms = {products:'products.manage',agents:'agents.manage',coordenador:'coordinator.manage',integrations:'integrations.manage',users:'users.manage'};
function brand(){return `<div class="brand"><span class="brandmark">${icon('layers')}</span><span>Praxis 2</span></div>`;}
// The menu (Praxis 2 DS, MenuLateral): [page, icon, name, group] in its fixed order. An item shows only
// to whom may open its page (pagePerms), Triagem only when a product triages cards or it is the page
// open; a group without items shows no label. An address of no page of these opens "Sua vez".
const sideItems=[['sua-vez','inbox','Sua vez',''],['board','columns','Quadro',''],['demands','list','Demandas',''],['triage','layers','Triagem',''],['overview','grid','Visão geral','Operação'],['team','team','Equipe','Operação'],['resources','gauge','Recursos','Operação'],['fluxo','flow','Fluxo','Operação'],['products','box','Produtos','Configuração'],['agents','bot','Agentes','Configuração'],['coordenador','compass','Coordenador','Configuração'],['integrations','plug','Integrações','Configuração'],['users','user','Usuários','Configuração']];
const loginStory=()=>`<section class="login-story">${brand()}<h1>Uma demanda.<br>Um time inteiro<br>trabalhando nela.</h1><p>Da ideia ao código validado, com agentes independentes em cada etapa.</p><div class="login-steps"><span>Analisar</span><span>Desenvolver</span><span>Testar</span><span>Homologar</span></div></section>`;
// People enter with e-mail and password; access keys (integrations, first use) are the other way in.
let loginMode='password';
function loginView(mode=loginMode){
  watchStop();
  sharedRoomsReset();
  loginMode=mode;const key=mode==='key';
  $('#app').innerHTML=`<main class="login">${loginStory()}<section class="login-form-wrap"><form class="login-form" id="login-form"><div class="eyebrow">Seu espaço de trabalho</div><h2>Bem-vindo ao Praxis 2</h2><p>Entre para acompanhar entregas e transformar necessidades do produto em soluções.</p>${key?'<label class="field"><span>Chave de acesso</span><input name="token" type="password" autocomplete="current-password" required placeholder="Sua chave de acesso"></label>':'<label class="field"><span>E-mail</span><input name="email" type="email" autocomplete="username" required placeholder="voce@empresa.com"></label><label class="field"><span>Senha</span><input name="password" type="password" autocomplete="current-password" required placeholder="Sua senha"></label>'}<p class="form-error" id="login-error" role="alert"></p><button class="btn primary" type="submit">Entrar no espaço de trabalho</button><button class="btn text login-switch" type="button" id="login-mode">${key?'Entrar com e-mail e senha':'Entrar com chave de acesso'}</button><p class="login-help">${key?'A chave de acesso serve às integrações pela API e ao primeiro uso.':'Solicite seu acesso ao administrador.'} No primeiro uso, entre com a chave inicial do arquivo local data/bootstrap-token.txt e cadastre o primeiro usuário em Usuários.</p></form></section></main>`;
  $('#login-mode').onclick=()=>{loginView(key?'password':'key');$('#login-form input').focus();};
  $('#login-form').onsubmit=async e=>{e.preventDefault();const b=$('button[type=submit]',e.target),fd=new FormData(e.target);b.disabled=true;
    try{state.user=await send('/session',key?{token:fd.get('token')}:{email:fd.get('email'),password:fd.get('password')});await refresh();}catch(err){$('#login-error').textContent=err.message}finally{b.disabled=false}};
}
// Current, new and confirmation; used by the forced change and by "Trocar senha".
function passwordFields(){
  return field('Senha atual','current','','','password')+field('Nova senha','new','','Ao menos 10 caracteres','password')+field('Confirme a nova senha','confirm','','Repita a nova senha','password')+
    '<div class="form-hint">Use ao menos 10 caracteres. Uma frase longa é mais fácil de lembrar e mais difícil de adivinhar. As outras sessões abertas com o seu usuário são encerradas.</div>';
}
function bindPasswordFields(root){
  $$('input[type=password]',root).forEach(i=>{i.required=true;i.autocomplete=i.name==='current'?'current-password':'new-password';});
}
async function changePassword(fd){
  const current=String(fd.get('current')||''),next=String(fd.get('new')||'');
  if(next!==fd.get('confirm'))throw new Error('A confirmação não confere com a nova senha.');
  state.user=await send('/me/password',{current,new:next},'PUT');
}
// A temporary password (new user or reset) is changed before anything else.
function passwordView(){
  $('#app').innerHTML=`<main class="login">${loginStory()}<section class="login-form-wrap"><form class="login-form" id="password-form"><div class="eyebrow">Senha provisória</div><h2>Troque sua senha</h2><p>Olá, ${esc(state.user.name)}. A senha que você recebeu é provisória. Defina uma senha pessoal para continuar.</p>${passwordFields()}<p class="form-error" id="password-error" role="alert"></p><button class="btn primary" type="submit">Trocar senha e entrar</button><button class="btn text login-switch" type="button" id="password-logout">Sair</button></form></section></main>`;
  const form=$('#password-form');bindPasswordFields(form);$('input',form).focus();
  $('#password-logout').onclick=logout;
  form.onsubmit=async e=>{e.preventDefault();const b=$('button[type=submit]',form);b.disabled=true;$('#password-error').textContent='';
    try{await changePassword(new FormData(form));toast('Senha alterada. Bem-vindo ao Praxis 2.');await refresh();}catch(err){$('#password-error').textContent=err.message}finally{b.disabled=false}};
}
function passwordForm(){
  formDialog('Trocar senha','Defina uma nova senha pessoal para entrar no Praxis 2.',passwordFields(),async fd=>{await changePassword(fd);toast('Senha alterada.');},'Trocar senha');
  bindPasswordFields(modal);
}
async function logout(){try{await request('/session',{method:'DELETE'})}catch{}state.user=null;chatHide();Object.assign(chat,{view:null,list:null,drafts:{},openFor:{},pendingRun:null});loginView();}
function route(){
  const parts=hashParts();state.page=parts[0]==='rooms'?'rooms':sideItems.some(([p])=>p===parts[0])?parts[0]:'sua-vez';
  if(pagePerms[state.page]&&!can(pagePerms[state.page])&&!(state.page==='coordenador'&&(!state.products||ownsProduct()))){state.page='sua-vez';parts.length=0;history.replaceState(null,'','#/sua-vez');}
  return parts;
}
async function refresh(){
  if(!state.user)return;
  // A navigation that arrives during a refresh is not dropped: it runs right after.
  if(refreshBusy){refreshAgain=true;return;}
  if(state.user.must_change){watchStop();if(!$('#password-form'))passwordView();return;}
  refreshBusy=true;
  try{
    const parts=route(),onBoard=state.page==='board',onList=state.page==='demands'&&!parts[1],onYou=state.page==='sua-vez',onOverview=state.page==='overview',onUsers=state.page==='users',onKeys=state.page==='integrations',onTriage=state.page==='triage';
    const reviewInbox=onYou?sharedRoomReviewInboxLoad():null;
    // The list of the triage is the one of the address (triPath): filtered and in pages by the server.
    const triAt=onTriage?(state.tri=triState(location.hash)):null,triAsked=triAt&&triPath(triAt);
    // The board is the one source of whose move it is (cardOf) on every page. Off the board page a
    // board that does not load leaves the statuses without a family instead of failing the page.
    const paths=['/products','/demands','/board',can('agents.manage')?'/agents':null,onUsers?'/users':null,onUsers||onKeys?'/roles':null,onKeys?'/tokens':null,onKeys?'/integrations/mcp':null,triAsked,state.page==='coordenador'&&can('coordinator.manage')?'/coordinator':null,state.page==='coordenador'&&can('coordinator.manage')&&can('users.manage')?'/chat/audit':null,state.page==='coordenador'?'/policies':null,state.page==='coordenador'?'/coordinator/trust':null,
      // The bells of the person and who answers for each product: on the products and on a demand.
      state.user.kind==='user'&&(state.page==='products'||(parts[0]==='demands'&&parts[1]))?'/me/subscriptions':null,state.page==='products'&&can('products.manage')?'/products/owners':null,state.page==='products'&&can('products.manage')?'/registry/proposals':null,
      // The drain of a deployment, said on every page (drawDrain).
      '/system'].filter(Boolean);
    const values=Object.fromEntries(await Promise.all(paths.map(async p=>[p,p==='/board'&&!onBoard||p==='/me/subscriptions'||p==='/products/owners'||p==='/registry/proposals'||p==='/chat/audit'||p==='/integrations/mcp'||p==='/policies'||p==='/coordinator/trust'||p==='/system'?await request(p).catch(()=>null):await request(p)])));
    if(reviewInbox)await reviewInbox;
    if(values['/system'])state.system=values['/system'];
    if(values['/me/subscriptions'])state.subs=values['/me/subscriptions'];
    if(values['/products/owners'])state.owners=values['/products/owners'];
    state.proposals=values['/registry/proposals']||null;
    state.products=values['/products'];state.demands=values['/demands'];state.agents=values['/agents']||[];if(values['/agents'])quotaResults(state.agents);state.board=values['/board'];if(onTriage&&state.tri===triAt){triSeq++;state.triage=values[triAsked];triFor=triAt;}state.coordinator=values['/coordinator']||null;state.chatAudit=values['/chat/audit']||null;state.policies=values['/policies']||null;state.trust=values['/coordinator/trust']||null;
    state.users=values['/users']||[];state.roles=values['/roles']||null;state.tokens=values['/tokens']||[];state.mcp=values['/integrations/mcp']||null;
    // A demand that does not load says so on its page, with a new attempt; the same page already on
    // screen stays as it was (the toast says what failed).
    state.detailError=null;
    state.detail=parts[0]==='demands'&&parts[1]?await request('/demands/'+encodeURIComponent(parts[1])).catch(err=>{
      if(!state.user||state.user.must_change||(state.detail?.demand.id===parts[1]&&$('#detail-tabs')))throw err;
      state.detailError={id:parts[1],message:err.message};return null;
    }):null;
    watch.key=state.detail?detailKey(state.detail):'';watch.stale=!!state.detail&&(modal.open||ask.open);
    // The board, the list, "Sua vez" and the overview are patched in place (page, scroll and focus
    // survive); the page of the demand already on screen keeps the scroll and what was open (after an
    // action on it); other pages re-render. The menu keeps its links and updates its count (drawSide).
    drawSide();
    if(onBoard&&$('#board-root'))drawBoard();
    else if(onList&&$('#list-panel'))drawDemands();
    else if(onYou&&$('#you-main'))drawYou();
    else if(onOverview&&$('#overview-stats'))drawOverview();
    else if(onTriage&&$('#triage-panel'))drawTriage();
    // Fluxo is measured when it opens and when the periods change (the address), not every few
    // seconds: the dates being edited stay.
    else if(!state.detail&&!state.detailError&&state.page==='fluxo'&&$('#flow-board')&&flowShown===location.hash){}
    // Any other page already on screen is drawn again in place too (data-page): what was open, the
    // scroll and the focus stay. A page that was not on screen is drawn from the top.
    else if(!modal.open&&!ask.open){if(state.detail&&watch.id===state.detail.demand.id&&$('#content')){if(moreOpen())watch.stale=true;else renderKeeping();}else if(!state.detail&&!state.detailError&&$('#content')?.dataset.page===state.page)renderKeeping();else render();}
    drawDrain();
    watchDetail();
    chatRoute();
    sharedRoomRoute();
  }catch(err){toast(err.message)}finally{refreshBusy=false;if(refreshAgain){refreshAgain=false;refresh();}}
}
// The shell is drawn once per sign-in: the menu stays (with the focus a keyboard put on it) and only
// the main area is drawn again.
function render(){
  const pageTitle=state.detail||state.detailError?'Detalhes da demanda':({'sua-vez':'Sua vez',overview:'Visão geral',board:'Quadro',triage:'Triagem',demands:'Demandas',rooms:'Sala da equipe',team:'Equipe',resources:'Recursos',fluxo:'Fluxo',products:'Produtos',agents:'Agentes',coordenador:'Coordenador',integrations:'Integrações e acessos',users:'Usuários e papéis'}[state.page]||'Sua vez');
  if(!$('#side'))$('#app').innerHTML='<div class="shell"><nav class="px px-side side" id="side" aria-label="Principal"></nav><main class="main" id="main"></main><aside class="chat-rail" id="chat-rail" aria-label="Conversa com o Praxis" hidden></aside></div>';
  drawSide();
  $('#main').innerHTML=`<header class="topbar"><div class="topbar-left">Espaço de trabalho <span>/</span> <strong>${pageTitle}</strong></div><div class="topbar-right"><span class="pill">WORKSPACE LOCAL</span>${icon('layers')}</div></header><div class="content drain-note" id="drain-note" hidden></div><div class="content" id="content" data-page="${state.detail||state.detailError?'':esc(state.page)}"></div>`;
  drawDrain();
  const allowed=p=>state.page===p&&(can(pagePerms[p])||p==='coordenador'&&ownsProduct());
  if(state.detail)detailView();else if(state.detailError)detailErrorView();else if(state.page==='rooms')sharedRoomLanding();else if(state.page==='board')boardView();else if(state.page==='triage')triageView();else if(state.page==='team')teamView();else if(state.page==='resources')resourcesView();else if(state.page==='fluxo')flowView();else if(allowed('products'))productsView();else if(allowed('agents'))agentsView();else if(allowed('coordenador'))coordinatorView();else if(allowed('integrations'))integrationsView();else if(allowed('users'))usersView();else if(state.page==='demands')demandsView();else if(state.page==='overview')overviewView();else youView();
}
// The menu is drawn again only when its links change (permissions, triage, the user), so a link keeps
// the focus across refreshes; the open page (aria-current; the page of a demand is under Demandas)
// and the count of "Sua vez" are patched every time. The count is the band's (groupCount); with no
// demand waiting the item shows none.
const setText=(el,t)=>{if(el&&el.textContent!==String(t))el.textContent=t;};
// The drain of a deployment (engine/drain.go): while the controller drains, every page says so, with
// what still runs. Nothing new starts; what is in the queue waits for the controller that comes next.
function drawDrain(){
  const box=$('#drain-note');if(!box)return;
  const d=state.system?.drain;
  if(!d?.active){if(!box.hidden){box.hidden=true;box.innerHTML='';delete box.dataset.text;}return;}
  const kinds=[[d.stages,'etapa','etapas'],[d.coordinations,'coordenação','coordenações'],[d.triages,'triagem','triagens'],[d.proofs,'prova','provas'],[d.chats,'turno de conversa','turnos de conversa'],[d.boards,'leitura ou escrita de quadro','leituras ou escritas de quadro'],[d.quota_checks,'validação de franquia','validações de franquia']]
    .filter(([n])=>n>0).map(([n,one,many])=>n===1?'1 '+one:n+' '+many);
  const running=(!d.running?'Nenhuma execução em curso':d.running===1?'1 execução em curso':d.running+' execuções em curso')+(kinds.length?' ('+kinds.join(', ')+')':'');
  const text=d.done?'Implantação em andamento: nenhuma execução em curso, o controlador vai reiniciar. O que está na fila segue quando ele voltar.':
    d.expired?`Implantação em andamento: a espera venceu com ${running}. O controlador vai reiniciar; o que ainda roda recomeça do começo da etapa quando ele voltar.`:
    `Implantação em andamento: o Praxis 2 não começa trabalho novo e espera o que está rodando terminar, até ${date(d.deadline)}. ${running}. O que está na fila continua na fila e segue quando o controlador voltar.`;
  if(box.dataset.text!==text){box.dataset.text=text;box.innerHTML=pxNotice(esc(text),'info');}
  box.hidden=false;
}
function drawSide(){
  const nav=$('#side'),u=state.user;if(!nav||!u)return;
  let group='';
  const links=sideItems.filter(([p])=>(!pagePerms[p]||can(pagePerms[p])||p==='coordenador'&&ownsProduct())&&(p!=='triage'||state.page==='triage'||state.products.some(triageOn))).map(([p,i,n,g])=>{
    const label=g!==group?`<p class="px-side__label">${esc(g)}</p>`:'';group=g;
    return label+`<a class="px-side__link" href="#/${p}" data-side="${p}">${icon(i)}${esc(n)}${p==='sua-vez'?'<span class="px-side__badge" data-badge hidden></span>':''}</a>`;
  }).join('');
  // The foot (Praxis 2 DS, MenuLateral): "Novidades" with a dot when something is unread, never a
  // number, and the person with the availability under the name, whose menu holds Meus aparelhos,
  // Disponibilidade, Trocar senha and Sair. An access key has no availability and no news: only Sair.
  const user=u.kind==='user',items=[user&&['devices','Meus aparelhos'],user&&['availability','Disponibilidade'],user&&['password','Trocar senha'],['logout','Sair']].filter(Boolean);
  const html=`<div class="px-side__brand"><span class="px-side__mark">${icon('layers')}</span>Praxis 2</div><div class="side-links">${links}</div>`+
    `<div class="px-side__foot side-foot">${user?`<button type="button" class="px-side__link side-news" id="news-btn" aria-haspopup="dialog" aria-expanded="false" aria-controls="news-pop">${icon('bell')}Novidades<span class="px-side__dot" role="img" aria-label="Há novidades não lidas" data-news-dot hidden></span></button>`:''}`+
    (chatOn()&&can('chat.use')?`<button type="button" class="px-side__link side-ask" data-chat-general aria-controls="chat-rail" aria-expanded="false">${icon('message')}<span>Perguntar ao Praxis</span></button>`:'')+
    `<div class="side-person"><button type="button" class="px-side__user" id="person-btn" aria-haspopup="menu" aria-expanded="false" aria-controls="person-menu" title="${esc(u.email||u.name)}">${icon('user')}<span>${esc(u.name)}<small data-person-status>${esc(user?'':(u.role_name||u.role)+' · chave de acesso')}</small></span></button>`+
    `<div class="px-menu side-menu" id="person-menu" role="menu" aria-labelledby="person-btn" hidden>${items.map(([k,l])=>`<button type="button" class="px-menu__item" role="menuitem" tabindex="-1" data-person="${k}">${esc(l)}</button>`).join('')}</div></div></div>`;
  if(nav.drawn!==html){nav.innerHTML=html;nav.drawn=html;bindPerson(nav);const nb=$('#news-btn',nav);if(nb)nb.onclick=()=>newsOpen();const ca=$('[data-chat-general]',nav);if(ca)ca.onclick=()=>chat.open&&!chat.view?.demand?chatClose():chatOpenGeneral();chatLayout();}
  $$('[data-side]',nav).forEach(a=>{if(a.dataset.side===state.page)a.setAttribute('aria-current','page');else a.removeAttribute('aria-current');});
  const n=youCount(),badge=$('[data-badge]',nav);
  if(badge&&badge.textContent!==String(n||'')){badge.hidden=!n;badge.textContent=n||'';if(n)badge.setAttribute('aria-label',n+' esperando você');else badge.removeAttribute('aria-label');}
  const dot=$('[data-news-dot]',nav);if(dot)dot.hidden=!state.board?.news?.unread;
  if(user)setText($('[data-person-status]',nav),state.board?.me?.status||'');
}
// The menu of the person: a pop-up menu over the foot, closed by Esc, by a click outside or by Tab.
function bindPerson(nav){
  const b=$('#person-btn',nav),m=$('#person-menu',nav),items=()=>$$('[role=menuitem]',m);
  const outside=e=>{if(!b.parentNode.contains(e.target))close(false);};
  const close=focus=>{if(m.hidden)return;m.hidden=true;b.setAttribute('aria-expanded','false');document.removeEventListener('pointerdown',outside,true);if(focus)b.focus();};
  const show=last=>{m.hidden=false;b.setAttribute('aria-expanded','true');document.addEventListener('pointerdown',outside,true);const l=items();l[last?l.length-1:0]?.focus();};
  b.onclick=()=>m.hidden?show(false):close(true);
  b.onkeydown=e=>{if(e.key==='ArrowDown'||e.key==='ArrowUp'){e.preventDefault();show(e.key==='ArrowUp');}};
  m.onkeydown=e=>{
    const l=items(),i=l.indexOf(document.activeElement),to=k=>{e.preventDefault();l[(k+l.length)%l.length].focus();};
    if(e.key==='Escape'){e.preventDefault();close(true);}else if(e.key==='ArrowDown')to(i+1);else if(e.key==='ArrowUp')to(i-1);else if(e.key==='Tab')close(false);
  };
  m.onclick=e=>{const it=e.target.closest('[role=menuitem]');if(!it)return;close(true);({devices:devicesForm,availability:availabilityForm,password:passwordForm,logout}[it.dataset.person])();};
}
// Novidades (Praxis 2 DS, Novidades): what moved without the person in the products and demands
// they follow or answer for (GET /me/news), grouped by day, the unread ones marked; opening it marks
// everything read (PUT /me/news/read). It is not a second queue: when demands wait for the person,
// the first line leads to "Sua vez" and nothing else in it asks for an action.
const newsIcons={pr_open:'branch',pr_merged:'check',pr_abandoned:'close',coordinator_late:'alert',closed:'check',owner_gone:'alert',question_answered:'user',question_expired:'check'};
function newsDay(iso){
  const t=new Date(iso),d=new Date(t.getFullYear(),t.getMonth(),t.getDate()),n=new Date(),today=new Date(n.getFullYear(),n.getMonth(),n.getDate()),days=Math.round((today-d)/864e5);
  return days===0?'Hoje':days===1?'Ontem':t.toLocaleDateString('pt-BR',{day:'numeric',month:'short'}).replace('.','');
}
function newsClose(focus=true){
  const pop=$('#news-pop');if(!pop)return;pop.remove();
  const b=$('#news-btn');if(b){b.setAttribute('aria-expanded','false');if(focus)b.focus();}
  document.removeEventListener('pointerdown',newsOutside,true);
}
function newsOutside(e){const pop=$('#news-pop');if(pop&&!pop.contains(e.target)&&!e.target.closest('#news-btn'))newsClose(false);}
async function newsOpen(){
  if($('#news-pop')){newsClose();return;}
  let data;
  try{data=await request('/me/news');}catch(err){toast(err.message);return;}
  const n=youCount();let day='';
  const rows=data.items.map(it=>{
    const g=newsDay(it.at),head=g!==day?`<li class="px-timeline__group"><p class="px-overline">${esc(g)}</p></li>`:'';day=g;
    const what=it.demand_id?`<a href="${esc(demandHref(it.demand_id))}">${esc(it.what)}</a>`:esc(it.what);
    const cls=[it.tone?'is-'+it.tone:'',it.new?'is-new':''].filter(Boolean).join(' ');
    return head+`<li${cls?` class="${cls}"`:''}><span class="px-timeline__icon">${icon(newsIcons[it.kind]||'info')}</span><p class="px-timeline__what">${what}${it.detail?`<span>${esc(it.detail)}</span>`:''}</p><time datetime="${esc(it.at)}">${esc(new Date(it.at).toLocaleTimeString('pt-BR',{hour:'2-digit',minute:'2-digit'}))}</time></li>`;
  }).join('');
  const pop=document.createElement('div');
  pop.className='px news-pop';pop.id='news-pop';pop.setAttribute('role','dialog');pop.setAttribute('aria-labelledby','news-title');
  pop.innerHTML=`<section class="px-news"><header class="px-news__head"><h2 class="px-news__title" id="news-title" tabindex="-1">Novidades</h2><span class="px-muted">${data.new?esc(count(data.new,'nova','novas')):'Nada novo'}</span><button type="button" class="px-icon-btn" data-news-close aria-label="Fechar">${icon('close')}</button></header>`+
    (n?`<a class="px-news__you" href="#/sua-vez">${icon('user')}${esc(count(n,'demanda espera você','demandas esperam você'))}${icon('arrow')}</a>`:'')+
    `<div class="px-news__list">${rows?`<ol class="px-timeline">${rows}</ol>`:`<p class="px-muted news-none">Nada andou nos últimos 7 dias nos produtos que você acompanha. Use o sino de um produto para acompanhar as novidades dele.</p>`}</div>`+
    `<footer class="px-news__foot"><a class="px-btn px-btn--sm px-btn--quiet" href="#/demands?aba=todas">Ver todas as demandas</a></footer></section>`;
  document.body.append(pop);
  $('#news-btn')?.setAttribute('aria-expanded','true');
  $('[data-news-close]',pop).onclick=()=>newsClose();
  pop.onkeydown=e=>{if(e.key==='Escape'){e.preventDefault();newsClose();}};
  pop.onclick=e=>{if(e.target.closest('a[href]'))newsClose(false);};
  document.addEventListener('pointerdown',newsOutside,true);
  $('#news-title',pop).focus();
  if(data.new||state.board?.news?.unread){try{await send('/me/news/read',{},'PUT');if(state.board?.news)state.board.news.unread=false;drawSide();}catch{}}
}
// Disponibilidade: away until a moment, the hours of attendance and the products muted for a while
// (GET and PUT /me/availability). Whoever is away, out of hours or muted is skipped at once by the
// ladder, with the reason in the ladder of the demand.
const weekDays=[[1,'Seg'],[2,'Ter'],[3,'Qua'],[4,'Qui'],[5,'Sex'],[6,'Sáb'],[7,'Dom']];
const localInput=iso=>{const t=new Date(iso);if(isNaN(t))return '';const p=v=>String(v).padStart(2,'0');return `${t.getFullYear()}-${p(t.getMonth()+1)}-${p(t.getDate())}T${p(t.getHours())}:${p(t.getMinutes())}`;};
async function availabilityForm(){
  let a;
  try{a=await request('/me/availability');}catch(err){toast(err.message);return;}
  const h=a.hours,products=state.products.filter(p=>p.enabled!==false&&!p.reference_only);
  const muted=a.muted.map(m=>`<li class="avail-muted"><span><strong>${esc(m.name||'Produto removido')}</strong> · ${esc(m.text)}</span><button type="button" class="btn text small" data-unmute="${esc(m.product_id)}">Voltar a receber</button></li>`).join('');
  const body=`<p class="form-hint">Agora: <strong>${esc(a.status)}</strong>. Quem está ausente, fora do horário ou com o produto silenciado não é chamado: a pergunta passa na hora para a próxima pessoa. Horas no fuso ${esc(a.timezone)}.</p>`+
    `<div class="form-section"><h3>Ausência</h3></div><label class="field"><span>Ausente até</span><input type="datetime-local" name="away_until" value="${esc(a.away_until?localInput(a.away_until):'')}"></label><div class="form-hint">Deixe vazio se não estiver ausente. Até essa hora, as perguntas passam direto para a próxima pessoa.</div>`+
    `<div class="form-section"><h3>Horário de atendimento</h3></div><label class="checkbox-label"><input type="checkbox" name="any_hour" ${h?'':'checked'}>Sem horário: posso ser chamado a qualquer hora</label>`+
    `<fieldset class="avail-hours" data-hours${h?'':' disabled'}><legend class="visually-hidden">Dias e horas</legend><div class="role-checks">${weekDays.map(([n,l])=>`<label class="checkbox-label"><input type="checkbox" name="day" value="${n}" ${(h?h.days.includes(n):n<6)?'checked':''}>${l}</label>`).join('')}</div>`+
    `<div class="form-grid">${field('Das','from',h?.from||'08:00','','time')}${field('Até','to',h?.to||'18:00','','time')}</div></fieldset>`+
    `<div class="form-section"><h3>Silenciar um produto</h3></div><div class="form-hint">Por um tempo, as perguntas deste produto não chamam você.</div>`+
    (muted?`<ul class="avail-list">${muted}</ul>`:'')+
    (products.length?`<div class="form-grid avail-mute">${select('Produto','mute_product',products.map(p=>[p.id,p.name]),products[0].id)}${select('Por quanto tempo','mute_for',[['1h','Por 1 hora'],['today','Até o fim do dia'],['tomorrow','Até amanhã às 8h']],'1h')}</div><div class="actions"><button type="button" class="btn small" data-mute>Silenciar</button></div>`:'<p class="form-hint">Nenhum produto ativo.</p>');
  formDialog('Disponibilidade','Quando você pode ser chamado para responder.',body,async fd=>{
    const away=String(fd.get('away_until')||''),any=fd.has('any_hour');
    const v={away_until:away?new Date(away).toISOString():''};
    if(any)v.no_hours=true;else v.hours={days:fd.getAll('day').map(Number),from:String(fd.get('from')||''),to:String(fd.get('to')||'')};
    const r=await send('/me/availability',v,'PUT');toast('Disponibilidade salva: '+r.status+'.');
  });
  const form=$('#modal-form'),hours=$('[data-hours]',form);
  $('[name=any_hour]',form).onchange=e=>{hours.disabled=e.target.checked;};
  const mute=async(product,what)=>{
    try{const r=await send('/me/availability',{mute_for:{product_id:product,for:what}},'PUT');toast(what==='off'?'Produto de volta: as perguntas dele chamam você de novo.':(r.muted.find(m=>m.product_id===product)?.text||'Produto silenciado')+'.');modal.close();await refresh();availabilityForm();}
    catch(err){$('#form-error').textContent=err.message;}
  };
  const mb=$('[data-mute]',form);if(mb)mb.onclick=()=>mute($('[name=mute_product]',form).value,$('[name=mute_for]',form).value);
  $$('[data-unmute]',form).forEach(b=>b.onclick=()=>mute(b.dataset.unmute,'off'));
}
// Meus aparelhos (Praxis 2 DS, padrões de tela; docs/COORDENADOR.md 8.9): the devices that get the
// notifications of the questions (GET, POST and DELETE /me/devices). The permission of the browser is
// asked only after "Ativar avisos", with what arrives and what never arrives said before. Push needs a
// secure context (HTTPS, or the controller on this machine), a browser with service worker and push,
// and on the iPhone the app added to the home screen; otherwise the screen says what is missing and
// offers no button. The service worker is registered only in a secure context (the boot, at the end).
const appleMobile=()=>/iPhone|iPad|iPod/.test(navigator.userAgent)||(navigator.platform==='MacIntel'&&navigator.maxTouchPoints>1);
const installedApp=()=>matchMedia('(display-mode: standalone)').matches||navigator.standalone===true;
function pushSupport(){
  if(!window.isSecureContext)return 'insecure';
  if(appleMobile()&&!installedApp())return 'ios';
  if(!('serviceWorker' in navigator)||!('PushManager' in window)||!('Notification' in window))return 'none';
  return Notification.permission==='denied'?'denied':'ok';
}
const pushStates={
  insecure:'Os avisos no aparelho precisam do painel em HTTPS; peça a quem administra.',
  ios:'Adicione o Praxis à tela de início para receber avisos: no Safari, toque em Compartilhar e depois em Adicionar à Tela de Início. Abra o Praxis pelo ícone e volte a Meus aparelhos.',
  none:'Este navegador não recebe avisos do Praxis. Use o Chrome, o Edge, o Firefox ou o Safari atualizados.',
  denied:'Os avisos do Praxis estão bloqueados neste navegador. Para liberar, abra as informações do site (o ícone ao lado do endereço), permita Notificações e volte aqui.'
};
const keyBytes=k=>{const s=atob(k.replace(/-/g,'+').replace(/_/g,'/')+'='.repeat((4-k.length%4)%4));return Uint8Array.from(s,c=>c.charCodeAt(0));};
const hexOf=buf=>[...new Uint8Array(buf)].map(b=>b.toString(16).padStart(2,'0')).join('');
// The subscription of this browser, when there is one: its fingerprint tells this device in the list.
async function pushHere(){
  if(pushSupport()==='insecure'||!('serviceWorker' in navigator))return null;
  try{const reg=await navigator.serviceWorker.getRegistration('/');const sub=reg&&await reg.pushManager.getSubscription();
    return sub?{sub,print:hexOf(await crypto.subtle.digest('SHA-256',new TextEncoder().encode(sub.endpoint)))}:null;}catch{return null;}
}
async function devicesForm(){
  let key,list,here;
  try{[key,list,here]=await Promise.all([request('/push/key'),request('/me/devices'),pushHere()]);}catch(err){toast(err.message);return;}
  const support=key.available?pushSupport():'server',mine=here&&list.find(d=>d.fingerprint===here.print);
  const what=key.minimal?'Neste Praxis os avisos dizem só que uma decisão aguarda você, sem o produto nem o texto.':'Chegam as decisões que esperam você, com o produto, a parada em poucas palavras e a recomendação.';
  const banner=support==='server'?pxNotice(esc(key.missing),'alert'):support!=='ok'?pxNotice(esc(pushStates[support]),support==='insecure'?'info':'alert'):
    mine?pxNotice('Este aparelho recebe avisos.','check',' px-banner--done'):pxNotice('Este aparelho não recebe avisos.','info','',`<button type="button" class="px-btn px-btn--primary" data-push-on>Ativar avisos</button>`);
  const explain=`<div class="px-group"><p class="px-overline">O que chega</p>${pxText(what+` No máximo um aviso a cada ${key.every} min; o que chegar nesse intervalo vem junto no aviso seguinte. Às ${key.morning}, um resumo do que ainda espera você. Quem está ausente ou fora do horário não recebe.`)}</div>`+
    `<div class="px-group"><p class="px-overline">O que nunca chega</p>${pxText('Erros, registros de execução, o texto do card, pareceres e nomes de contas ficam no painel.')}</div>`;
  const name=support==='ok'&&!mine?pxField('Nome deste aparelho',id=>`<input class="px-input" id="${id}" name="device_name" maxlength="60" placeholder="Ex.: Celular" autocomplete="off">`,'Para reconhecer o aparelho na lista.',true):'';
  const rows=list.map(d=>`<tr><th scope="row">${esc(d.name)}${mine&&d.id===mine.id?' <span class="px-tag">Este aparelho</span>':''}</th><td data-label="Navegador">${esc(d.browser)}</td><td class="nowrap" data-label="Ativado em">${esc(d.since)}</td><td data-label="Último aviso">${esc(d.last)}${d.last_error?`<span class="px-table__sub">Último erro: ${esc(d.last_error)}</span>`:''}</td><td><div class="px-row devices-acts"><button type="button" class="px-btn px-btn--sm" data-push-test="${esc(d.id)}">Testar</button><button type="button" class="px-btn px-btn--sm px-btn--quiet px-btn--danger" data-push-off="${esc(d.id)}">Remover</button></div></td></tr>`).join('');
  const table=list.length?`<div class="list-scroll"><table class="px-table devices-table"><thead><tr><th scope="col">Nome</th><th scope="col">Navegador</th><th scope="col">Ativado em</th><th scope="col">Último aviso</th><th scope="col"><span class="visually-hidden">Ações</span></th></tr></thead><tbody>${rows}</tbody></table></div>`:
    `<p class="px-muted">Nenhum aparelho recebe avisos. Sem aparelho, as perguntas chegam só no painel, em Sua vez.</p>`;
  const opener=modal.open?null:document.activeElement;
  modal.className='px px-dialog';
  modal.innerHTML=`<form id="modal-form"><header class="px-dialog__head"><div class="px-dialog__heading"><h2 class="px-dialog__title" id="modal-title">Meus aparelhos</h2><p class="px-dialog__sub">Avisos das decisões que esperam você, no celular ou no computador.</p></div><button type="button" class="px-icon-btn" data-dismiss aria-label="Fechar">${icon('close')}</button></header>`+
    `<div class="px-dialog__body px-stack">${banner}${name}${explain}<div class="px-group"><p class="px-overline">Aparelhos que recebem</p>${table}</div></div>`+
    `<footer class="px-dialog__foot"><p class="px-field__error" id="form-error" role="alert"></p><button type="button" class="px-btn" data-dismiss>Fechar</button></footer></form>`;
  const form=$('#modal-form'),error=$('#form-error');
  $$('[data-dismiss]',modal).forEach(b=>b.onclick=()=>modal.close());
  modal.addEventListener('close',()=>{if(!form.isConnected)return;modal.className='';if(opener?.isConnected)opener.focus();},{once:true});
  form.onsubmit=e=>e.preventDefault();
  if(!modal.open)modal.showModal();
  const again=async msg=>{if(msg)toast(msg);await devicesForm();};
  const on=$('[data-push-on]',form);
  if(on)on.onclick=async()=>{
    on.disabled=true;error.textContent='';
    try{
      const reg=await navigator.serviceWorker.register('/sw.js',{scope:'/'});await navigator.serviceWorker.ready;
      if(await Notification.requestPermission()!=='granted'){await again();return;}
      const app=keyBytes(key.key);let sub=await reg.pushManager.getSubscription();
      // A subscription made with another key of the controller no longer receives: made again.
      if(sub&&hexOf(sub.options.applicationServerKey||new ArrayBuffer(0))!==hexOf(app)){await sub.unsubscribe();sub=null;}
      if(!sub)sub=await reg.pushManager.subscribe({userVisibleOnly:true,applicationServerKey:app});
      const j=sub.toJSON();
      await send('/me/devices',{name:String($('[name=device_name]',form)?.value||'').trim(),endpoint:j.endpoint,keys:j.keys});
      await again('Avisos ativados neste aparelho. Use Testar para ver um chegar.');
    }catch(err){error.textContent=err.message||'Não foi possível ativar os avisos neste aparelho.';on.disabled=false;}
  };
  $$('[data-push-test]',form).forEach(b=>b.onclick=async()=>{b.disabled=true;error.textContent='';
    try{const r=await send('/me/devices/'+encodeURIComponent(b.dataset.pushTest)+'/test',{});toast(r.message);}catch(err){error.textContent=err.message;}finally{b.disabled=false;}});
  $$('[data-push-off]',form).forEach(b=>b.onclick=async()=>{
    const d=list.find(x=>x.id===b.dataset.pushOff),self=mine&&mine.id===d.id;
    if(!await confirmDialog({title:`Remover o aparelho ${d.name}?`,name:`${d.name} · ${d.browser}`,text:[self?'Este aparelho deixa de receber avisos do Praxis.':'Esse aparelho deixa de receber avisos do Praxis.','Para voltar a receber, abra Meus aparelhos nele e toque em Ativar avisos.'],button:'Remover aparelho',back:'Manter',danger:true}))return;
    b.disabled=true;error.textContent='';
    try{await request('/me/devices/'+encodeURIComponent(d.id),{method:'DELETE'});if(self)await here.sub.unsubscribe().catch(()=>{});await again('Aparelho removido.');}catch(err){error.textContent=err.message;b.disabled=false;}
  });
}
function head(title,subtitle,button=''){return `<div class="page-head"><div><h1>${title}</h1><p>${subtitle}</p></div>${button}</div>`;}
function newDemandButton(cls='btn primary'){return can('demands.create')?`<button class="${cls}" data-new-demand>${icon('plus')}Nova demanda</button>`:'';}
function bindNew(){$$('[data-new-demand]').forEach(b=>b.onclick=()=>demandForm());$$('[data-import-cards]').forEach(b=>b.onclick=()=>cardImportForm(b.dataset.importCards));}
// Cards of the board of a product can be imported (Azure DevOps with a credential): the summary
// list says it in card_import; the full registration has the fields.
const cardSupport=p=>p.enabled&&!p.reference_only&&(p.card_import??(p.provider==='azure'&&!!p.credential_id));
function importCardsButton(cls='btn'){return can('demands.create')&&state.products.some(cardSupport)?`<button class="${cls}" data-import-cards="">${icon('layers')}Importar cards</button>`:'';}
const demandButtons=()=>`<div class="head-actions">${importCardsButton('px-btn')}${newDemandButton('px-btn px-btn--primary')}</div>`;
// A group of the board as the overview and "Sua vez" link to it: the tab of the list that shows it
// (listTabs), with its pill.
const groupPill={you:['you','user'],running:['run','bot'],queued:['','clock'],merge:['done','branch']};
function groupLink(g){
  const t=listTabs.find(x=>x[1]===g);
  return {href:listHref({tab:t[0],q:'',product:'',page:1}),pill:statusPill({family:groupPill[g][0],icon:groupPill[g][1],label:t[2]})};
}
// Overview (Praxis 2 DS, Visão geral): four numbers from the groups of the board (groupCount: the
// count of the menu, the band and the tabs of the list), each a link to the list on its tab; under
// them, the demands received last in the rows of the list, and the setup of the workspace. Patched
// in place on every refresh (drawOverview), so a number keeps the focus.
let overviewCache='';
function overviewView(){
  const setup=`<ul class="checklist"><li>${icon('box')}${state.products.length} produto(s) cadastrado(s)${can('products.manage')?'<a href="#/products">Configurar</a>':''}</li><li>${icon('bot')}${can('agents.manage')?state.agents.filter(a=>a.enabled).length+' agente(s) ativo(s)':'Time gerenciado pelo administrador'}${can('agents.manage')?'<a href="#/agents">Gerenciar</a>':''}</li><li>${icon('plug')}Demandas pela web e pela API${can('integrations.manage')?'<a href="#/integrations">Conectar</a>':''}</li>${can('users.manage')?`<li>${icon('user')}Usuários e papéis<a href="#/users">Gerenciar</a></li>`:''}</ul>`;
  $('#content').innerHTML=`<div class="px overview-page"><header class="list-head"><h1 class="px-display list-title">Visão geral</h1>${demandButtons()}</header><div id="overview-alert"></div>`+
    `<div class="overview-stats" id="overview-stats">${['you','running','queued','merge'].map(g=>{const l=groupLink(g);return `<a class="px-panel overview-stat" href="${esc(l.href)}" data-stat="${g}">${l.pill}<span class="overview-stat__n" data-n></span><span class="overview-stat__note" data-note></span></a>`;}).join('')}</div>`+
    `<section class="px-panel" aria-labelledby="recent-title"><header class="px-panel__head"><h2 class="px-panel__title" id="recent-title">Demandas recentes</h2><a class="px-btn px-btn--sm overview-all" href="${esc(listHref({tab:'todas',q:'',product:'',page:1}))}">Ver todas</a></header><div id="overview-recent" data-list></div></section>`+
    `<section class="px-panel" aria-labelledby="setup-title"><header class="px-panel__head"><h2 class="px-panel__title" id="setup-title">Seu espaço de trabalho</h2></header><div class="px-panel__body">${setup}<p class="px-muted">Cada produto mantém suas regras de execução, branches e verificações obrigatórias.</p></div></section></div>`;
  overviewCache='';bindCards($('#overview-recent'));bindNew();drawOverview();
}
function drawOverview(){
  const root=$('#overview-stats'),b=state.board;if(!root)return;
  const alert=$('#overview-alert');
  if(!b){if(!alert.innerHTML){alert.innerHTML=pxNotice('O quadro não carregou agora, e é dele que vêm estes números. A tela mostra o que já estava carregado.','alert',' px-banner--fail','<button type="button" class="px-btn px-btn--sm" data-overview-retry>Tentar de novo</button>');$('[data-overview-retry]',alert).onclick=()=>refresh();}return;}
  if(alert.innerHTML)alert.innerHTML='';
  const n=groupCount(b.cards),decide=inGroup(b.cards,'you').filter(c=>c.family==='you').length;
  const notes={you:`${decide} a decidir · ${count(n.you-decide,'parada','paradas')}`,running:'Agentes trabalhando agora',queued:'Esperam vaga ou uma conta livre',merge:'Falta o merge, no provedor'};
  $$('[data-stat]',root).forEach(a=>{setText($('[data-n]',a),n[a.dataset.stat]);setText($('[data-note]',a),notes[a.dataset.stat]);});
  const recent=state.demands.slice(0,6).map(d=>cardOf(d.id)).filter(Boolean),list=$('#overview-recent');
  const html=recent.length?cardTable(recent):`<div class="list-empty">${pxNotice('Nenhuma demanda ainda. Descreva o que o produto precisa: o time de agentes cuida de cada etapa, da análise ao pull request.','list','',newDemandButton('px-btn px-btn--sm'))}</div>`,key=boardSame(html);
  if(overviewCache!==key){const restore=cardFocus(list);list.innerHTML=html;overviewCache=key;restore();bindNew();}
  tick();
}
// Page "Sua vez" (Praxis 2 DS), the home of the panel: every demand that waits for a person, the
// cards of the band of the board in the rows of the list (inGroup, cardRow), in two tables from the
// longest wait: "Decidir" (family you) and "Paradas" (family fail). Its count is the one of the menu,
// the band and the tab of the list (groupCount). The button of a row opens the decision over the page
// (decideFromCard); once one is confirmed, a notice offers the next one (youNext). Patched in place on
// every refresh (drawYou), like the board: scroll and focus stay.
// "Com outras pessoas" (them) comes last and folded: what the ladder has not brought to the person yet.
const youGroups=[['you','Decidir','O que decidir','Nenhuma decisão espera você agora.'],['fail','Paradas','Por que parou','Nenhuma demanda parada agora.'],['them','Com outras pessoas','O que a parada pede','']];
const youCache={};let youThemOpen=false;
// The decisions of the queue: the ones of the person, not the ones answered in place of another.
const youDecide='#you-main .you-group:not([data-group="them"]) [data-decide]';
function youView(){
  const alone=['running','queued','merge'].map(g=>{const l=groupLink(g);return `<li><a class="you-link" href="${esc(l.href)}">${l.pill}<span class="you-link__n" data-alone="${g}"></span></a></li>`;}).join('');
  $('#content').innerHTML=`<div class="px you-page"><header class="you-head"><div class="you-intro"><p class="px-overline">Sua vez</p><h1 class="px-display you-title" id="you-title" tabindex="-1"></h1><p class="px-muted you-sub" id="you-sub"></p></div><button type="button" class="px-btn px-btn--primary" id="you-start" hidden>Começar pela mais antiga</button></header>`+
    `<div id="you-alert"></div><div id="you-done"></div><div class="you-body"><div class="you-main" id="you-main"><div id="you-empty" hidden>${pxNotice('Nada espera uma decisão sua e nenhuma demanda está parada. Quando uma etapa pedir uma decisão ou parar, ela aparece aqui e no menu.','info','','<a class="px-btn px-btn--sm" href="#/board">Abrir o quadro</a>')}</div>`+
    '<div id="you-reviews"></div>'+youGroups.map(([f,name])=>`<section class="px-panel you-group" data-group="${f}" aria-labelledby="you-${f}"><header class="px-panel__head"><h2 class="px-panel__title" id="you-${f}">${name}</h2><span class="px-count" data-count></span>${f==='them'?'<button type="button" class="px-btn px-btn--sm px-btn--quiet you-fold" data-fold aria-expanded="false" aria-controls="you-them-list">Mostrar</button>':''}</header><div data-list${f==='them'?' id="you-them-list" hidden':''}></div></section>`).join('')+'</div>'+
    `<aside class="you-rail"><section class="px-panel" aria-labelledby="you-alone"><header class="px-panel__head"><h2 class="px-panel__title" id="you-alone">Seguem sozinhas</h2></header><div class="px-panel__body"><p class="px-muted you-rail__text">Nada disto depende de você agora.</p><ul class="you-links">${alone}</ul><ul class="you-waits" id="you-waits" hidden></ul></div></section></aside></div>`+
    '<p class="px-caption px-muted you-foot">Demandas da faixa Sua vez do quadro e revisões aguardando sua resposta nas salas da equipe. Atualização automática a cada 5 segundos.</p></div>';
  for(const k in youCache)delete youCache[k];
  bindCards($('#you-main'),youNext);
  $('#you-main [data-fold]').onclick=()=>{youThemOpen=!youThemOpen;drawYou();};
  $('#you-start').onclick=()=>{const b=$(youDecide);if(b)decideFromCard(b,youNext);};
  drawYou();
}
function drawYou(){
  const main=$('#you-main'),b=state.board;if(!main)return;
  sharedRoomReviewInboxPatch();
  const alert=$('#you-alert');
  if(!b){if(!alert.innerHTML){alert.innerHTML=pxNotice('O quadro não carregou agora, e é dele que vem esta fila. A tela mostra o que já estava carregado.','alert',' px-banner--fail','<button type="button" class="px-btn px-btn--sm" data-you-retry>Tentar de novo</button>');$('[data-you-retry]',alert).onclick=()=>refresh();}return;}
  if(alert.innerHTML)alert.innerHTML='';
  const total=youCount(),cards=inGroup(b.cards,'you'),others=inGroup(b.cards,'them'),had=main.contains(document.activeElement),restore=cardFocus(main);
  const reviewPending=sharedRoomReviewInboxPending(),reviewUncertain=can('chat.use')&&can('demands.operate')&&(!sharedRooms.inbox?.page||!!sharedRooms.inbox?.error);
  setText($('#you-title'),total?count(total,'demanda espera você','demandas esperam você'):reviewPending?'Há revisões esperando sua resposta':reviewUncertain?'Confira suas pendências':'Nada depende de você agora');
  $('#you-empty').hidden=!!total||reviewPending||reviewUncertain;
  for(const [f,,col,none] of youGroups){
    const sec=$(`[data-group="${f}"]`,main),rows=f==='them'?others:cards.filter(c=>c.family===f);
    sec.hidden=f==='them'?!rows.length:!total;setText($('[data-count]',sec),rows.length);
    if(f==='them'){const fold=$('[data-fold]',sec);$('[data-list]',sec).hidden=!youThemOpen;fold.setAttribute('aria-expanded',String(youThemOpen));setText(fold,youThemOpen?'Recolher':'Mostrar');}
    const html=rows.length?cardTable(rows,col):`<p class="px-muted you-none">${esc(none)}</p>`,key=boardSame(html);
    if(youCache[f]!==key){$('[data-list]',sec).innerHTML=html;youCache[f]=key;}
  }
  restore();
  // The row that had the focus left and none took its place: the title takes it.
  if(had&&!main.contains(document.activeElement)&&(!document.activeElement||document.activeElement===document.body))$('#you-title').focus({preventScroll:true});
  // Without a decision the identity may take (cardAction), the rows only open the page of the demand.
  const mine=!!$(youDecide);
  $('#you-start').hidden=!mine;
  setText($('#you-sub'),!total?'':'Da espera mais longa para a mais curta. '+(mine?'Depois de confirmar uma decisão, a seguinte abre sem voltar a esta lista.':'Abra uma demanda para ver o que falta.'));
  $$('[data-alone]').forEach(el=>setText(el,groupCount(b.cards)[el.dataset.alone]));
  // The waits that resolve by themselves, in the words of the board (c.wait): an account without use
  // left, a shared resource at its capacity.
  const waits=b.cards.filter(c=>c.wait&&c.family==='idle'),wl=$('#you-waits');
  if(wl){const html=waits.map(c=>`<li><a class="you-wait" href="#/demands/${esc(c.id)}"><span class="you-wait__title">${esc(c.title)}</span><span class="px-caption px-muted">${esc(c.wait)}</span></a></li>`).join(''),key=boardSame(html);
    if(youCache.waits!==key){wl.innerHTML=html;youCache.waits=key;}wl.hidden=!waits.length;}
  tick();
}
// After a decision confirmed on "Sua vez" (decideFromCard), on the page already updated: a notice says
// what was done and where the demand is now, and offers the next decision of the queue (from the top,
// the first row with a decision other than the one just made), which opens over the page. Without a
// next one there is nothing to offer: the toast says what was done.
function youNext(id,said){
  const box=$('#you-done');if(!box)return;
  const next=()=>$$(youDecide).find(b=>b.closest('[data-card]').dataset.card!==id);
  if(!next()){box.innerHTML='';return;}
  const c=cardOf(id),lane=c&&state.board?.lanes?.find(l=>l.id===c.lane)?.name,who=c?.ref?'A demanda #'+c.ref:'A demanda';
  const where=!c?'':yourTurn(c)?who+' ainda espera você.':lane?`${who} está em ${lane}, ${(groupNames[c.group]||'').toLowerCase()}.`:who+' saiu do fluxo.';
  box.innerHTML=pxNotice(esc([said||'Decisão registrada.',where].filter(Boolean).join(' ')),'check',' px-banner--done','<button type="button" class="px-btn px-btn--sm px-btn--primary" data-queue-next>Próxima da fila</button>');
  $('#toast').classList.remove('show');
  const b=$('[data-queue-next]',box);
  b.onclick=()=>{const n=next();box.innerHTML='';if(n)decideFromCard(n,youNext);else $('#you-title').focus();};
  b.focus();
}
// List of demands (Praxis 2 DS, Tabela and Abas): the cards of GET /board, the same the board draws,
// one tab per group of the board (cardGroup) with its count, 25 rows a page. Search, product, tab
// and page live in the address (listState, listHref), so F5, back and forward and a pasted link give
// the same screen; a tab or a page is a step in the history, typing in the search is not. The table
// is patched in place on every refresh (drawDemands): page, scroll and focus stay.
// "Com outras pessoas" shows only while some stop is with another person (or the tab is open).
const listTabs=[['sua-vez','you','Sua vez'],['outras','them','Com outras pessoas'],['execucao','running','Em execução'],['fila','queued','Na fila'],['pr','merge','PR aberto'],['encerradas','closed','Encerradas'],['todas','','Todas']];
const listSize=25;
const listState=hash=>{const p=new URLSearchParams(String(hash).split('?')[1]||''),t=p.get('aba');return {tab:listTabs.some(x=>x[0]===t)?t:'sua-vez',q:p.get('busca')||'',product:p.get('produto')||'',page:Math.max(1,parseInt(p.get('pagina'),10)||1)};};
const listHref=s=>{const p=new URLSearchParams();if(s.tab!=='sua-vez')p.set('aba',s.tab);if(s.q)p.set('busca',s.q);if(s.product)p.set('produto',s.product);if(s.page>1)p.set('pagina',s.page);const q=p.toString();return '#/demands'+(q?'?'+q:'');};
// Search by title or number (#4812 or 4812), over every demand, not only the page on screen.
const listMatch=(c,term,product)=>(!product||c.product_id===product)&&(!term||c.title.toLowerCase().includes(term)||('#'+(c.ref||'')).includes(term));
// Where "Demandas" on the page of a demand goes back to: the list as it was left.
let listBack='#/demands',listCache='';
function demandsView(){
  const s=state.list=listState(location.hash);
  const tabs=listTabs.map(([k,,n])=>`<a class="px-tab" role="tab" id="ltab-${k}" data-tab="${k}" href="${esc(listHref({...s,tab:k,page:1}))}" aria-controls="list-panel" aria-selected="${k===s.tab}" tabindex="${k===s.tab?0:-1}">${esc(n)} <span class="px-tab__count" data-count></span></a>`).join('');
  $('#content').innerHTML=`<div class="px list-page"><header class="list-head"><h1 class="px-display list-title">Demandas</h1>`+
    `<div class="list-filters"><label class="search board-search">${icon('search')}<input id="list-search" type="search" placeholder="Buscar por título ou número" aria-label="Buscar demandas por título ou número" value="${esc(s.q)}"></label><select class="px-select board-product" id="list-product" aria-label="Filtrar produto"><option value="">Todos os produtos</option>${state.products.map(p=>`<option value="${esc(p.id)}"${s.product===p.id?' selected':''}>${esc(p.name)}</option>`).join('')}</select></div>${demandButtons()}</header>`+
    `<section class="px-panel list-panel" aria-label="Demandas por dono da bola"><div class="px-tabs list-tabs" id="list-tabs" role="tablist" aria-label="Filtrar por dono da bola">${tabs}</div><div id="list-alert"></div><div id="list-panel" role="tabpanel" data-list></div>${pagerHTML('list-pager','Páginas da lista')}</section>`+
    '<p class="px-caption px-muted list-caption">Sua vez e PR aberto: da espera mais longa para a mais curta. Nas outras abas, a ordem do quadro. Atualização automática a cada 5 segundos.</p></div>';
  listCache='';
  $('#list-search').oninput=e=>{state.list={...state.list,q:e.target.value,page:1};history.replaceState(null,'',listHref(state.list));drawDemands();};
  $('#list-product').onchange=e=>{state.list={...state.list,product:e.target.value,page:1};history.pushState(null,'',listHref(state.list));drawDemands();};
  bindTabs($('#list-tabs'),(k,focus)=>{listRoute();if(focus)$('#ltab-'+k)?.focus();});
  bindPager($('#list-pager'),to=>{
    state.list={...state.list,page:to};history.pushState(null,'',listHref(state.list));drawDemands();
    // A page read from its foot starts again at its top, under the tabs.
    const top=$('#list-tabs').getBoundingClientRect().top;if(top<0)scrollBy(0,top-8);
  });
  bindCards($('#list-panel'));
  bindNew();drawDemands();
}
// A new list in the address (a tab, back and forward, a link) on the list already drawn.
function listRoute(){
  const p=hashParts();if(p[0]!=='demands'||p[1]||!$('#list-panel'))return false;
  const s=state.list=listState(location.hash),q=$('#list-search'),sel=$('#list-product');
  if(q.value!==s.q)q.value=s.q;sel.value=s.product;
  drawDemands();return true;
}
// Why a tab is empty, and the way to the demands that are elsewhere.
function listEmpty(s,g,n,total){
  const all=`<a class="px-btn px-btn--sm" href="${esc(listHref({...s,tab:'todas',page:1}))}">Ver todas (${n})</a>`;
  if(!total)return pxNotice('Nenhuma demanda ainda. Descreva o que o produto precisa: o time de agentes cuida de cada etapa, da análise ao pull request.','list','',newDemandButton('px-btn px-btn--sm'));
  if(!n)return pxNotice('Nenhuma demanda com esta busca'+(s.product?' neste produto':'')+'.','search','',`<a class="px-btn px-btn--sm" href="${esc(listHref({tab:s.tab,q:'',product:'',page:1}))}">Limpar a busca</a>`);
  return pxNotice({you:'Nada depende de você agora.',them:'Nenhuma parada com outra pessoa agora.',running:'Nenhuma demanda em execução agora.',queued:'Nenhuma demanda na fila agora.',merge:'Nenhum pull request esperando o merge.',closed:'Nenhuma demanda encerrada.'}[g]||'Nenhuma demanda.','info','',all);
}
function drawDemands(){
  const root=$('#list-panel'),b=state.board;if(!root)return;
  // The list comes from the board: without it, what was on screen stays, under a notice.
  const alert=$('#list-alert');
  if(!b){if(!alert.innerHTML){alert.innerHTML=pxNotice('O quadro não carregou agora, e é dele que vem a lista. A tabela mostra o que já estava carregado.','alert',' px-banner--fail','<button type="button" class="px-btn px-btn--sm" data-list-retry>Tentar de novo</button>');$('[data-list-retry]',alert).onclick=()=>refresh();}return;}
  if(alert.innerHTML)alert.innerHTML='';
  const s=state.list,product=state.products.some(p=>p.id===s.product)?s.product:'',term=s.q.trim().toLowerCase();
  const cards=b.cards.filter(c=>listMatch(c,term,product)),n=groupCount(cards),g=listTabs.find(t=>t[0]===s.tab)[1];
  const rows=g?inGroup(cards,g):cards,pages=Math.max(1,Math.ceil(rows.length/listSize)),page=Math.min(s.page,pages);
  // A page that no longer exists (the list got shorter) shows the last one, in the address too.
  if(page!==s.page){state.list={...s,page};history.replaceState(null,'',listHref(state.list));}
  listBack=listHref(state.list);
  $$('#list-tabs [role=tab]').forEach(a=>{
    const k=a.dataset.tab,on=k===s.tab,grp=listTabs.find(t=>t[0]===k)[1];
    a.setAttribute('aria-selected',String(on));a.tabIndex=on?0:-1;a.setAttribute('href',listHref({...state.list,tab:k,page:1}));
    $('[data-count]',a).textContent=grp?n[grp]:cards.length;
    if(grp==='them')a.hidden=!on&&!groupCount(b.cards).them;
  });
  root.setAttribute('aria-labelledby','ltab-'+s.tab);
  const html=rows.length?cardTable(rows.slice((page-1)*listSize,page*listSize)):`<div class="list-empty">${listEmpty(state.list,g,cards.length,b.cards.length)}</div>`,key=boardSame(html);
  if(listCache!==key){
    const had=root.contains(document.activeElement),restore=cardFocus(root);
    root.innerHTML=html;listCache=key;restore();bindNew();
    // The row that had the focus left and none took its place (the tab is empty): the tab takes it.
    if(had&&!root.contains(document.activeElement))$('#ltab-'+s.tab)?.focus({preventScroll:true});
  }
  setPager($('#list-pager'),page,pages,rows.length,listSize);
  tick();
}
// Who answers for a product (state.owners, GET /products/owners): the owner and the backup, or none,
// and then every wait is of whoever has the permission, as before. A product left without its owner
// (user disabled or removed) says so on its card.
// The model an account runs with: its own or the default of the platform for its harness.
const defaultModel=harness=>state.system?.default_models?.[harness]||'';
const accountModel=a=>a.model||(defaultModel(a.harness)?defaultModel(a.harness)+' (padrão)':'modelo padrão');
// The escalation routes of a product in its card: "Desenvolvimento: claude · modelo da conta → codex · gpt-5".
const rungText=r=>`${r.harness} · ${r.model||'modelo da conta'}`;
function routesFact(p){
  const rows=['analysis','development'].filter(s=>p.routes?.[s]?.length).map(s=>`${stageNames[s]}: ${p.routes[s].map(rungText).join(' → ')}`);
  return `<div><span>Rota de escalonamento</span><strong>${rows.length?esc(rows.join('; ')):'Nenhuma'}</strong></div>`;
}
function answerersFact(p){
  if(!state.owners)return '';const o=state.owners[p.id]||{};
  const v=o.owner_name?esc(o.owner_name)+(o.owner_backup_name?` · substituto: ${esc(o.owner_backup_name)}`:''):'Ninguém cadastrado: as esperas são de quem tem a permissão';
  return `<div><span>Quem responde</span><strong>${v}</strong></div>`;
}
const ownerGone=p=>{const t=state.owners?.[p.id]?.owner_gone;return t?`<div class="px product-gone">${pxNotice(esc(t)+' Escolha quem responde em Editar.','alert')}</div>`:'';};
// The deadline of a wait for a person (engine/waitdeadline.go), off by default.
const deadlineFact=p=>`<div><span>Prazo de espera por uma pessoa</span><strong>${p.wait_deadline_days?esc(count(p.wait_deadline_days,'dia útil','dias úteis'))+', depois encerra sem conclusão':'Desligado'}</strong></div>`;
// The proposals of a change of the registration of the product that wait for a person (GET /registry/proposals).
function productProposals(p){
  const list=(state.proposals?.proposals||[]).filter(x=>x.product_id===p.id&&x.status==='pending');
  if(!list.length)return '';
  return `<div class="px product-proposals">${list.map(x=>pxNotice(`<strong>${x.measurement?'Proposta de medição':'Proposta de ajuste do cadastro'}:</strong> ${esc(x.text)}. ${esc(x.origin_label)}.${registryEvidence(x).map(t=>' '+esc(t)+'.').join('')}`,'info','',proposalButtons(x))).join('')}</div>`;
}
const productHealthButton=(id,job='')=>`<button type="button" class="btn small" data-product-health="${esc(id)}"${job?` data-health-job="${esc(job)}"`:''}>${job?'Ver medição autorizada':'Saúde do produto'}</button>`;
function bindProductHealth(root){$$('[data-product-health]',root).forEach(b=>b.onclick=()=>openProductHealth(b.dataset.productHealth,b.dataset.healthJob));}
const healthStatus={queued:'Na fila',running:'Em execução',complete:'Execução completa',incomplete:'Execução incompleta',unavailable:'Indisponível',budget_exhausted:'Orçamento esgotado'};
const healthResult={positive:'Verificações passaram',negative:'Falha observada',incomplete:'Observação incompleta',unavailable:'Sem observação'};
function productHealthJobHTML(j){
  const env=j.environment,complete=j.status==='complete',observed=!!j.started_at||j.actual_ms>0;
  const checks=(j.checks||[]).map(c=>`<section class="check-cases"><h4>${esc(c.name)} · ${c.skipped?'não executada':c.timed_out?'tempo esgotado':c.passed?'passou':'não passou'}</h4><p class="px-muted">${esc(caseDuration(c))}</p>${caseResultsHTML(c.case_results,j.run_id)}</section>`).join('');
  return `<details class="px-panel detail-run" data-health-job-id="${esc(j.id)}"><summary class="px-panel__head"><span class="detail-run__title"><strong>${j.measurement?'Medição controlada · ':''}${esc(j.role==='origin'?'Baseline de origem':'Baseline de destino')} · ${esc(healthStatus[j.status]||j.status)}</strong><span class="px-muted">${esc(date(j.created_at))}${j.result?' · '+esc(healthResult[j.result]||j.result):''}</span>${j.status==='queued'&&j.reason?`<span class="px-muted">${esc(j.reason)}</span>`:''}</span></summary><div class="px-panel__body">`+
    (j.reason?`<p>${esc(j.reason)}</p>`:'')+(j.not_before?`<p>Próxima tentativa não antes de ${esc(date(j.not_before))}, sujeita ao orçamento e à capacidade disponíveis.</p>`:'')+
    (j.measurement_seconds?`<p>Teto autorizado para esta verificação: ${esc(j.measurement_seconds)} s${j.authorized_by?' · por '+esc(j.authorized_by):''}. É um orçamento, não uma estimativa da duração completa.</p>`:'')+
    `<p>${observed?`Duração observada: ${(Number(j.actual_ms||0)/1000).toFixed(1)} s · ${complete?'execução completa':'medição incompleta'}.`:'Execução ainda não iniciada; nenhuma duração observada.'} Orçamento reservado: ${esc(j.charge_seconds||0)} s.</p>`+
    (!complete?'<p class="px-muted">Interrupção ou tempo esgotado não significa que todos os casos falharam.</p>':'')+
    `<p>${env?.comparable?'Ambiente identificado como comparável; cada caso ainda exige contexto equivalente.':'Ambiente não comparável ou identidade ainda não comprovada.'}${env?.reason?' '+esc(env.reason):''}</p>`+
    (j.demand_id?`<p><a href="${esc(demandHref(j.demand_id))}" data-health-demand>Demanda de contexto</a> · esta observação não valida o candidato.</p>`:'')+checks+
    (j.run_id?`<button type="button" class="btn small" data-health-files="${esc(j.run_id)}">Arquivos e evidências da execução</button><div data-health-file-list="${esc(j.run_id)}"></div>`:'')+
    `<details><summary>Identificação técnica</summary><dl class="px-facts"><dt>Commit observado</dt><dd class="mono">${esc(j.commit_sha||'Não identificado')}</dd><dt>Execução</dt><dd class="mono">${esc(j.run_id||'Não iniciada')}</dd><dt>Versão pública do ambiente</dt><dd>${esc(env?.environment_version||'Não informada')}</dd><dt>Identidade do ambiente</dt><dd class="mono">${esc(env?.identity||'Não comprovada')}</dd></dl></details></div></details>`;
}
function productHealthHTML(v){
  const p=v.policy||{},u=v.usage||{},jobs=v.jobs||[];
  return `<div class="px px-stack"><p>Observações operacionais dos commits de origem e destino. Nenhum resultado aprova demandas ou dispensa verificações.</p>`+
    `<dl class="px-facts"><dt>Saúde automática</dt><dd>${p.enabled?'Habilitada explicitamente':'Desligada'}</dd><dt>Capacidade</dt><dd>${esc(v.capability||'Execução independente disponível, sujeita a orçamento e recursos compartilhados.')}</dd><dt>Ambiente</dt><dd>${p.hermetic?'Declarado hermético; comparabilidade depende da identidade observada.':'Mutável ou não declarado: comparação inconclusiva.'}</dd><dt>Ronda de deriva</dt><dd>${p.enabled&&p.drift_hours?'A cada '+esc(p.drift_hours)+' horas':'Desligada'}</dd><dt>Orçamento do produto (últimas 24 h)</dt><dd>${esc(u.runs||0)} execuções · ${esc(u.seconds||0)} s reservados${p.max_runs_per_day?' · tetos: '+esc(p.max_runs_per_day)+' execuções e '+esc(p.max_seconds_per_day)+' s':''}</dd><dt>Limite por execução automática</dt><dd>${p.max_run_seconds?esc(p.max_run_seconds)+' s':'Não configurado'}</dd><dt>Orçamento da instalação (últimas 24 h)</dt><dd>${esc(u.global_runs||0)} de ${esc(u.global_max_runs)} execuções · ${esc(u.global_seconds||0)} de ${esc(u.global_max_seconds)} s reservados</dd></dl>`+
    '<p class="px-muted">Os orçamentos incluem saúde e provas. A reserva cobra o teto autorizado antes de executar; interrupção não devolve esse orçamento. Provas pedidas explicitamente por uma pessoa não exigem ligar a saúde automática. Há no máximo uma execução de saúde por vez na instalação.</p>'+
    (jobs.length?`<h3>Observações recentes</h3>${jobs.map(productHealthJobHTML).join('')}${jobs.length>=v.limit?`<p class="px-muted">Mostrando até ${esc(v.limit)} observações recentes.</p>`:''}`:'<p>Nenhuma observação de saúde registrada.</p>')+'</div>';
}
async function openProductHealth(id,jobID=''){
  try{
    const endpoint='/products/'+encodeURIComponent(id)+'/health'+(jobID?'?job='+encodeURIComponent(jobID):''),v=await request(endpoint);
    if(modal.open)return; // A form opened while loading keeps its draft.
    formDialog('Saúde do produto',esc(v.product),`<button type="button" class="btn small" data-health-refresh>Atualizar observações</button><div id="product-health-body">${productHealthHTML(v)}</div>`,async()=>{},'Fechar');
    const form=$('#modal-form',modal),body=$('#product-health-body',modal),refreshButton=$('[data-health-refresh]',modal);
    form.onsubmit=e=>{e.preventDefault();modal.close();};
    $('.modal-foot [data-dismiss]',modal).hidden=true;
    const bind=()=>{
      bindCaseEvidence(body);
      $$('[data-health-demand]',body).forEach(a=>a.onclick=()=>modal.close());
      $$('[data-health-files]',body).forEach(b=>b.onclick=async()=>{
        b.disabled=true;
        try{const job=v.jobs.find(j=>j.run_id===b.dataset.healthFiles),files=await runFiles({id:b.dataset.healthFiles,finished_at:job?.finished_at});
          if(!body.isConnected)return;
          const out=$(`[data-health-file-list="${CSS.escape(b.dataset.healthFiles)}"]`,body);
          if(out)out.innerHTML=files.length?files.map(f=>`<p><a href="${esc(f.url)}" download>${esc(f.name)}</a> <span class="muted small">${Math.ceil(f.size/1024)} KB</span></p>`).join(''):'<p>Nenhum arquivo disponível.</p>';
        }catch(err){toast(err.message);}finally{b.disabled=false;}
      });
    };
    refreshButton.onclick=async()=>{refreshButton.disabled=true;try{const next=await request(endpoint);if(body.isConnected){Object.assign(v,next);body.innerHTML=productHealthHTML(v);bind();}}catch(err){toast(err.message);}finally{refreshButton.disabled=false;}};
    bind();
    if(jobID){const selected=$(`[data-health-job-id="${CSS.escape(jobID)}"]`,body);if(selected){selected.open=true;selected.scrollIntoView({block:'nearest'});}}
  }catch(err){toast(err.message);}
}
function productHealthFields(p){
  const h=p.health||{};
  return '<div class="form-section"><h3>Saúde do produto</h3></div>'+
    `<label class="checkbox-label"><input type="checkbox" name="health_enabled" ${h.enabled?'checked':''}>Autorizar baselines automáticos com custo adicional de execução</label>`+
    '<p class="form-hint">Desligado por padrão. Executa verificações administradas sem agente, por eventos relevantes e, se configurada, uma ronda de deriva. Compartilha capacidade e orçamento com provas. Não aprova demandas nem dispensa falhas. Prova pedida por uma pessoa pode existir sem ligar esta opção.</p>'+
    field('Versão pública do ambiente de saúde','health_version',h.environment_version||'','Informe uma versão real do seu ambiente, sem segredos')+
    `<label class="checkbox-label"><input type="checkbox" name="health_hermetic" ${h.hermetic?'checked':''}>Declaro dependências e fixtures somente no Git ou na imagem e autorizo a execução sem rede</label>`+
    '<p class="form-hint">Sem essa declaração, ambiente mutável permanece incomparável. A declaração sozinha não prova equivalência: o controlador confere a imagem e a configuração efetivas.</p>'+
    area('Arquivos de configuração e fixtures administrados (um caminho Git exato por linha)','health_context_files',(h.context_files||[]).join('\n'),'Caminhos relativos versionados, sem curingas ou segredos')+
    '<div class="form-grid">'+field('Máximo de execuções em 24 h (1–24)','health_max_runs',h.max_runs_per_day||'','','number')+field('Orçamento em 24 h, em segundos (até 86400)','health_max_seconds',h.max_seconds_per_day||'','','number')+'</div>'+
    '<div class="form-grid">'+field('Teto de cada execução, em segundos (60–7200)','health_run_seconds',h.max_run_seconds||'','','number')+field('Intervalo da ronda, em horas (0 desliga; 24–720)','health_drift_hours',h.drift_hours||0,'','number')+'</div>'+
    '<p class="form-hint">Os tetos são obrigatórios ao habilitar; o diário deve cobrir pelo menos uma execução. A reserva cobra o teto inteiro, inclusive se houver interrupção. A instalação também limita o total. Prova independente em VM Windows ainda indisponível; a VM da demanda não é reutilizada.</p>';
}
function productHealthData(fd){return {enabled:fd.has('health_enabled'),environment_version:String(fd.get('health_version')||'').trim(),hermetic:fd.has('health_hermetic'),context_files:String(fd.get('health_context_files')||'').split('\n').map(x=>x.trim()).filter(Boolean),max_runs_per_day:Number(fd.get('health_max_runs')),max_seconds_per_day:Number(fd.get('health_max_seconds')),max_run_seconds:Number(fd.get('health_run_seconds')),drift_hours:Number(fd.get('health_drift_hours'))};}
function productsView(){
  $('#content').innerHTML=head('Produtos','O contexto e as regras de trabalho de cada produto.',`<button class="btn primary" id="new-product">${icon('plus')}Cadastrar produto</button>`)+
  (state.products.length?`<div class="cards">${state.products.map(p=>`<article class="resource-card"><div class="resource-top"><span class="resource-icon">${icon('box')}</span><div><h3>${esc(p.name)}</h3><span class="small muted">${p.enabled?'Ativo':'Inativo'} · ${esc(p.provider)} · <span class="mono">${esc(p.slug||'')}</span>${p.reference_only?' · Só referência':''}</span></div>${cardSupport(p)&&can('demands.create')?`<button class="btn small" data-import-cards="${p.id}">Importar cards</button>`:''}${bellHTML(p.id)}${productHealthButton(p.id)}<button class="btn small" data-edit-product="${p.id}">Editar</button></div>${ownerGone(p)}${productProposals(p)}<p>${esc(p.description||'Nenhuma descrição adicionada.')}</p><div class="resource-data">${answerersFact(p)}${p.reference_only?'':deadlineFact(p)}<div><span>Branch de origem</span><strong class="mono">${esc(p.base_branch)}</strong></div><div><span>Destino do PR / MR</span><strong class="mono">${esc(p.target_branch)}</strong></div>${p.reference_only?'<div><span>Demandas</span><strong>Não recebe: serve de fonte de consulta</strong></div>':`<div><span>Demandas simultâneas</span><strong>${p.max_concurrent}</strong></div><div><span>Verificações obrigatórias</span><strong>${(p.checks||[]).length}</strong></div>`}<div><span>Fontes de consulta</span><strong>${p.sources?.length?esc(p.sources.map(s=>(state.products.find(x=>x.id===s.product_id)?.slug||'produto removido')+(s.use==='build'?` (compilação em ${s.path})`:s.mode==='on_demand'?' (quando pedida)':'')).join(', ')):'Nenhuma'}</strong></div><div><span>Avisos no Google Chat</span><strong>${p.notify_webhook_id?'Webhook do produto':'Webhook da instalação, se houver'}</strong></div>${p.reference_only?'':`<div><span>Tentativas por causa</span><strong>${p.attempts_per_cause||3}</strong></div>${routesFact(p)}`}</div></article>`).join('')}</div>`:`<section class="panel"><div class="empty"><div class="empty-icon">${icon('box')}</div><h3>Qual produto vamos evoluir?</h3><p>Cadastre o repositório, as branches e os comandos que confirmam a qualidade de uma entrega.</p></div></section>`);
  $('#new-product').onclick=()=>productForm();bindNew();bindBells($('#content'));$$('[data-edit-product]').forEach(b=>b.onclick=()=>productForm(state.products.find(p=>p.id===b.dataset.editProduct)));
  bindRegistry($('#content'),state.proposals?.proposals);bindProductHealth($('#content'));
}
function agentsView(){
  $('#content').innerHTML=head('Agentes','Contas independentes, escolhidas conforme a função e a disponibilidade.',`<button class="btn primary" id="new-agent">${icon('plus')}Cadastrar agente</button>`)+
  `<div class="form-hint">Cadastre pelo menos três identidades para separar desenvolvimento, testes e revisão. O padrão sorteia primeiro o harness elegível e depois uma conta disponível. Cada conta executa uma etapa por vez.</div>`+
  (state.agents.length?`<div class="cards">${state.agents.map(a=>`<article class="resource-card"><div class="resource-top"><span class="resource-icon">${icon('bot')}</span><div><h3>${esc(a.name)}</h3><span class="small muted">${a.harness==='claude'?'Claude Code':'Codex'} · ${esc(accountModel(a))}${roleModelsText(a)}</span></div><button class="btn small" data-edit-agent="${a.id}" ${a.busy?'disabled':''}>Editar</button></div><div class="chips">${a.roles.map(r=>`<span class="chip">${roleNames[r]||esc(r)}</span>`).join('')}</div><div class="resource-data"><div><span>Disponibilidade</span><strong>${a.quota_check?.running?'Validando a franquia…':a.busy?'Em execução':!a.enabled?'Inativo':a.quarantine?'Credencial inválida':a.wait?esc(a.wait):'Disponível'}</strong></div><div><span>Credencial</span><strong>${a.credential_id?'Cadastrada no cofre':'Pendente'}</strong></div></div>${a.last_error?`<p>${esc(a.last_error)}</p>`:''}${a.enabled&&!a.quarantine&&a.wait?quotaAction(a):''}</article>`).join('')}</div>`:`<section class="panel"><div class="empty"><div class="empty-icon">${icon('bot')}</div><h3>Monte seu time de execução.</h3><p>Conecte suas contas Claude Code e Codex. As credenciais ficam no cofre e são entregues apenas ao executor escolhido.</p></div></section>`);
  $('#new-agent').onclick=()=>agentForm();$$('[data-edit-agent]').forEach(b=>b.onclick=()=>agentForm(state.agents.find(a=>a.id===b.dataset.editAgent)));
  $$('[data-agent-quota]').forEach(b=>b.onclick=()=>checkQuota(b.dataset.agentQuota));
}
// An account without use left comes back by itself at the moment the provider gave. Whoever administers
// it may give it use before that (a reset of the franchise, credits bought): the button asks the
// controller to check now (POST /agents/{id}/quota/check; engine/quota.go), with one small call of
// the harness with the account. Accepted, the account is back in the draw at once. The check runs in
// the controller: quota_check, in GET /agents and GET /team, says that it runs and how it ended.
function quotaAction(a){
  if(!can('agents.manage'))return '';
  const running=!!a.quota_check?.running;
  return `<div class="px team-card-actions"><button type="button" class="px-btn px-btn--sm" data-agent-quota="${esc(a.id)}" title="Faz uma chamada mínima ao provedor com esta conta, para ver se a franquia voltou. Use depois de resetar a franquia ou comprar créditos."${running?' disabled':''}>${running?'Validando a franquia…':'Validar franquia'}</button></div>`;
}
// The checks this person asked and whose end was not said yet; each end is said once, in the words of
// the server.
const quotaWatch=new Map();
async function checkQuota(id){
  try{
    await send('/agents/'+encodeURIComponent(id)+'/quota/check',{});
    quotaWatch.set(id,Date.now());toast('Validação da franquia pedida. O resultado aparece aqui em instantes.');
    if(state.page==='team'&&!state.detail)livePoll();else refresh();
  }catch(err){toast(err.message);}
}
function quotaResults(agents){
  for(const [id,asked] of [...quotaWatch]){
    const c=(agents||[]).find(a=>a.id===id)?.quota_check;
    // A list read before the request was answered says nothing of the check yet: it is not its end.
    if(c?.running||!c&&Date.now()-asked<10000)continue;
    quotaWatch.delete(id);
    if(c?.text)toast(c.text);
  }
}
// Coordinator (decision 41, phases 1 and 2; coordinator.manage): the switch (Desligado, Só recomenda,
// Age com autorização) with its ceilings, the authorizations, and what it recommended, how often the
// people agreed, per situation, and the problems of the platform it saw. Every phrase comes from
// GET /coordinator and GET /policies. The owner of a product sees only the authorizations of it.
const coordTabs=[['recent','Recomendações'],['policies','Autorizações'],['agreement','Concordância'],['recurring','Incidentes compartilhados'],['response','Tempo de resposta']];
let coordTab='recent';
// The tab Recomendações keeps apart what was already handled (decided, declined, replaced, over):
// those rows are folded until the person asks for them.
let coordHandled=false;
// Tempo de resposta (decision 41, phase 1.5): how long the questions took to be answered in the last
// days, by rung of the ladder, by person and by product (GET /coordinator, response).
function responseHTML(r,table){
  if(!r)return pxNotice('Sem dados de tempo de resposta agora.');
  const rows=(list,what)=>list.length?table([what,'Respondidas','Mediana','Mais longa'],list.map(x=>`<tr><th scope="row">${esc(x.name)}</th><td>${esc(x.answered)}</td><td>${esc(x.median)}</td><td>${esc(x.longest)}</td></tr>`).join('')):'';
  const any=r.by_step.length;
  return `<p class="px-muted">Perguntas respondidas nos últimos ${esc(r.days)} dias, contadas da parada até a primeira resposta, por qualquer caminho. Abertas agora: ${esc(r.open)}. Encerradas sem resposta, porque a parada terminou por outro caminho: ${esc(r.expired)}.</p>`+
    (any?`<h3 class="px-overline coord-sub">Por degrau da escada</h3>${rows(r.by_step,'Degrau em que foi respondida')}<h3 class="px-overline coord-sub">Por pessoa</h3>${rows(r.by_person,'Pessoa')}<h3 class="px-overline coord-sub">Por produto</h3>${rows(r.by_product,'Produto')}`:
      pxNotice('Nenhuma pergunta respondida ainda. As perguntas existem nos produtos com responsável cadastrado (Produtos, Editar, Quem responde).'));
}
// Conversa (phase 3): the limits of the chat, folded like the other ceilings; without an account with
// the role the summary says the chat is unavailable and the notice says what is missing.
function chatSettingsHTML(v){
  const c=v.chat||{},n=(label,name,min,max,hint)=>pxField(label,id=>`<input class="px-input" id="${id}" type="number" name="chat_${name}" min="${min}" max="${max}" value="${esc(c[name])}" required>`,hint);
  const byAgents=v.chat_answerer==='agents',model=!!v.model_configured;
  return `<details class="px-more" data-more="coord-chat"><summary>${icon('chev')}${v.chat_ready?esc(`Conversa${v.chat_by_model?' (respondida pelo modelo)':''}: até ${c.per_user} perguntas por pessoa e ${c.per_hour} na instalação por hora, ${c.minutes} min por resposta, guardada por ${c.retention_days} dias`):'Conversa indisponível: nenhuma conta tem o papel Conversa'}</summary><div class="px-stack coord-chat">`+
    (v.chat_ready?'':pxNotice(esc(v.chat_missing),'alert'))+
    // Who answers the conversation (engine/chatmodel.go): only with a model configured.
    `<fieldset class="px-field"${model?'':' disabled'}><legend class="px-field__label">Quem responde a conversa</legend><div class="coord-modes" role="radiogroup" aria-label="Quem responde a conversa">`+
      pxOption('chat_answerer','model','O modelo, com as contas como reserva','O controlador responde com o modelo, sem conta e sem contêiner, e mostra a resposta enquanto ela é escrita. Ele lê só o que a pessoa pode ler e, quando ela pede, retoma, pausa, aplica os limites ou atualiza as fontes com a permissão dela. Se o modelo falhar, uma conta com o papel Conversa responde.',!byAgents?'checked':'')+
      pxOption('chat_answerer','agents','Só as contas de agente','As contas com o papel Conversa respondem, como antes; a conversa só lê e sugere botões.',byAgents?'checked':'')+
    `</div>${model?'':`<p class="px-field__hint">${esc('Sem um modelo configurado no servidor, as contas com o papel Conversa respondem.')}</p>`}</fieldset>`+
    `<div class="coord-limits">`+
    n('Perguntas por pessoa por hora','per_user',1,1000,'Passado o limite, o campo da conversa diz quando volta.')+
    n('Perguntas por hora, em toda a instalação','per_hour',1,10000,'')+
    n('Prazo de cada resposta (min)','minutes',1,30,'Passado o prazo, a pergunta termina com uma mensagem e pode ser feita de novo.')+
    n('Histórico da conversa no pedido (KiB)','history_kib',1,256,'As mensagens mais antigas saem primeiro.')+
    n('Guardar as conversas por (dias)','retention_days',1,3650,'Conversas sem movimento há mais tempo são apagadas, com as execuções delas.')+
    `</div></div></details>`;
}
// The model of the coordinator (engine/coordmodel.go): who answers the stops, whether its answer may
// act under an authorization, and the ceiling of its spend per day. Disabled, with the reason, when no
// model is configured in the environment (the form then sends none of them).
function modelSettingsHTML(v){
  const on=!!v.model_configured,acts=!!v.model_acts,cost=Number(v.model_daily_cost??5);
  const money=x=>'US$ '+Number(x).toLocaleString('pt-BR',{minimumFractionDigits:2,maximumFractionDigits:2});
  const summary=!on?'Modelo do coordenador: nenhum configurado':
    `Modelo do coordenador: ${v.answerer==='agents'?'não responde as paradas':'responde as paradas'}${acts?', pode agir com autorização':', só recomenda'}, teto de ${money(cost)} por dia`;
  return `<details class="px-more" data-more="coord-model"><summary>${icon('chev')}${esc(summary)}</summary><fieldset class="px-stack coord-model-settings"${on?'':' disabled'}><legend class="visually-hidden">Modelo do coordenador</legend>`+
    (on?'':pxNotice('Nenhum modelo está configurado (PRAXIS_OPENROUTER_API_KEY e PRAXIS_OPENROUTER_MODEL no .env do servidor). Sem ele, as contas de agente com o papel Coordenação respondem as paradas, como antes.','info'))+
    `<div class="px-field"><span class="px-field__label">Quem responde as paradas</span><div class="coord-modes" role="radiogroup" aria-label="Quem responde as paradas">`+
      pxOption('answerer','model','O modelo, com as contas como reserva','O controlador analisa a parada com o modelo, sem conta e sem contêiner; se o modelo falhar, vai para uma conta de agente com o papel Coordenação.',v.answerer!=='agents'?'checked':'')+
      pxOption('answerer','agents','Só as contas de agente','O modelo não analisa paradas; as contas com o papel Coordenação respondem, como antes.',v.answerer==='agents'?'checked':'')+
    `</div></div>`+
    `<label class="px-option"><input type="checkbox" name="model_acts"${acts?' checked':''}><span><span class="px-option__label">O modelo pode agir com autorização</span><span class="px-option__then">Ligue só depois de conferir a concordância do modelo na aba Concordância. Desligado, a resposta do modelo só recomenda, mesmo no modo “Age com autorização”.</span></span></label>`+
    `<div class="coord-limits">`+pxField('Teto de gasto do modelo por dia (US$)',id=>`<input class="px-input" id="${id}" type="number" name="model_daily_cost" min="0" max="${esc(v.model_daily_cost_max??1000)}" step="0.01" value="${esc(cost)}" required>`,'Somando a análise das paradas e o teste do modelo, no fuso da instalação. No teto, o modelo para até o dia seguinte e as contas respondem. 0: o modelo não é usado.')+
      pxField('Análises de código por hora',id=>`<input class="px-input" id="${id}" type="number" name="code_per_hour" min="0" max="${esc(v.code_per_hour_max??60)}" step="1" value="${esc(v.code_per_hour??6)}" required>`,'Quando a decisão depende do código do produto, o modelo pode pedir a uma conta de agente com o papel Coordenação que leia o código e responda uma pergunta: leva minutos e ocupa a conta. Uma por parada, até este número por hora na instalação. 0: o modelo não pede.')+`</div>`+
    `</fieldset></details>`;
}
// Conversas (users.manage): who asked, when, about which demand, how many questions and actions
// executed; the text opens read only.
const chatAuditHTML=(a,table)=>`<p class="px-muted">Conversas com o Praxis guardadas nos últimos ${esc(a.retention_days)} dias. Só quem administra usuários vê esta lista; o texto abre só para leitura.</p>`+
  (a.chats.length?table(['Última mensagem','Quem','Conversa','Demanda','Perguntas','Ações executadas',''],a.chats.map(c=>`<tr><td class="nowrap">${esc(date(c.updated_at))}</td><td>${esc(c.owner_name)}</td><th scope="row">${esc(c.title)}</th><td>${c.demand_id?`<a href="${esc(demandHref(c.demand_id))}">${c.demand_ref?'#'+esc(c.demand_ref)+' · ':''}${esc(c.demand)}</a>`:'Conversa geral'}</td><td>${esc(c.turns)}</td><td>${esc(c.actions)}</td><td><button type="button" class="px-btn px-btn--sm" data-chat-audit="${esc(c.id)}">Ler</button></td></tr>`).join('')):pxNotice('Nenhuma conversa guardada.'));
// The page of the owner of a product without coordinator.manage: the authorizations of their products.
function ownerPoliciesView(){
  const list=state.policies;
  $('#content').innerHTML=`<div class="px px-stack">`+head('Coordenador','As autorizações dos produtos de que você é responsável: o que o coordenador pode fazer sozinho neles. Quem administra o coordenador decide se ele age.')+
    (list?pxNotice(esc(list.mode_words?.then||''),'info','',`<span class="px-tag">${esc(list.mode_words?.label||'')}</span>`):'')+
    trustPanelHTML(state.trust)+
    `<section class="px detail-panel" id="coord-panel-policies">${policiesHTML(list)}</section></div>`;
  bindPolicies($('#coord-panel-policies'),list);
  bindTrust(state.trust);
}
// The level of trust of the coordinator per product (GET /coordinator/trust; core/trust.go): the level,
// who set it and when, the counters of today against the ceilings, and the last 7 days ("agiu N vezes;
// em confiança plena teria agido M vezes", with what people decided in those M). Who manages the
// coordinator sees every product; the owner and the backup, theirs.
function trustPanelHTML(t){
  if(!t||!t.products.length)return '';
  const rows=t.products.map(p=>`<tr><th scope="row">${esc(p.name)}</th><td><span class="px-tag${p.level==='full'?' px-tag--strong':''}">${esc(p.level_name)}</span><span class="px-table__sub">${esc(p.set_text.charAt(0).toUpperCase()+p.set_text.slice(1))}</span></td>`+
    `<td>${esc(p.today_text)}${p.level==='full'?`<span class="px-table__sub">Tetos por demanda: ${esc(p.ceilings.cycles)} ciclos, ${esc(p.ceilings.actions)} ações, ${esc(p.ceilings.hours)} h de execução</span>`:''}</td>`+
    `<td>${esc(p.week)}${p.outcome?`<span class="px-table__sub">${esc(p.outcome)}</span>`:''}</td><td class="nowrap">${p.can_change?`<button type="button" class="px-btn px-btn--sm" data-trust="${esc(p.id)}">Mudar o nível</button>`:''}</td></tr>`).join('');
  return pxPanel('coord-trust-panel','Confiança por produto','','',`<div class="px-stack"><p class="px-muted">${esc(t.levels.map(l=>l.name+': '+l.words).join(' '))}</p>`+
    `<div class="list-scroll"><table class="px-table"><thead><tr>${['Produto','Nível','Hoje','Últimos 7 dias',''].map(c=>`<th scope="col">${esc(c)}</th>`).join('')}</tr></thead><tbody>${rows}</tbody></table></div></div>`);
}
function bindTrust(t){
  if(!t)return;
  $$('[data-trust]').forEach(b=>b.onclick=()=>trustDialog(t,t.products.find(p=>p.id===b.dataset.trust)));
}
// The dialog of the level of a product: the three levels in words and the ceilings of full trust.
// Turning full trust on asks a confirmation that says what the coordinator does by itself, what it
// never does and the ceilings in force (the server asks confirm too).
function trustDialog(t,p){
  if(!p)return;
  const opener=document.activeElement;
  const levels=t.levels.map(l=>pxOption('level',esc(l.key),esc(l.name),esc(l.words),p.level===l.key?'checked':'')).join('');
  const ceilings=t.bounds.map(b=>pxField(esc(b.label),id=>`<input class="px-input" id="${id}" type="number" name="${esc(b.key)}" min="${esc(b.min)}" max="${esc(b.max)}" value="${esc(p.ceilings[b.key])}" required>`,esc(b.help+` De ${b.min} a ${b.max}; padrão ${t.defaults[b.key]}.`))).join('');
  modal.className='px px-dialog';
  modal.innerHTML=`<form id="modal-form"><header class="px-dialog__head"><div class="px-dialog__heading"><p class="px-overline">Confiança do coordenador</p><h2 class="px-dialog__title" id="modal-title">${esc(p.name)}</h2><p class="px-dialog__sub">${esc(p.level_name)} · ${esc(p.set_text)}</p></div><button type="button" class="px-icon-btn" data-dismiss aria-label="Fechar">${icon('close')}</button></header>`+
    `<div class="px-dialog__body px-stack"><div class="px-stack" role="radiogroup" aria-label="Nível de confiança">${levels}</div>`+
    `<details class="px-more"${p.level==='full'?' open':''}><summary>${icon('chev')}Tetos da confiança plena</summary><div class="px-stack"><p class="px-muted">Valem só em “Confiança plena”. As tentativas por causa são as do cadastro do produto. Chegando a um teto de ciclos ou de horas, o coordenador fica só com as saídas; no teto de ações, nada mais age sozinho.</p><div class="coord-limits">${ceilings}</div></div></details>`+
    `</div><footer class="px-dialog__foot"><p class="px-field__error" id="form-error" role="alert"></p><p class="px-dialog__note">A mudança fica registrada no seu nome.</p><button class="px-btn" type="button" data-dismiss>Voltar</button><button class="px-btn px-btn--primary" type="submit">Salvar</button></footer></form>`;
  const form=$('#modal-form');
  $$('[data-dismiss]',modal).forEach(b=>b.onclick=()=>modal.close());
  modal.addEventListener('close',()=>{if(!form.isConnected)return;modal.className='';if(opener?.isConnected)opener.focus({preventScroll:true});},{once:true});
  if(!modal.open)modal.showModal();
  form.onsubmit=async e=>{
    e.preventDefault();const fd=new FormData(form),b=e.submitter,err=$('#form-error'),level=String(fd.get('level')||p.level);err.textContent='';
    const c=Object.fromEntries(t.bounds.map(x=>[x.key,Number(fd.get(x.key))]));
    let confirm=false;
    if(level==='full'&&p.level!=='full'){
      modal.close();
      confirm=await confirmDialog({title:'Ligar a confiança plena neste produto?',name:p.name,
        text:['O que o coordenador passa a fazer sozinho neste produto:'],list:t.full_does,
        after:['O que ele nunca faz:',...t.full_never,`Tetos: ${c.cycles} ciclos, ${c.actions} ações do coordenador e ${c.hours} h de execução por demanda; ${c.routes_per_day} trocas de rota e ${c.actions_per_day} ações por dia no produto.`,'Só age com o coordenador em “Age com autorização”. “Parar as ações sozinho” desliga tudo num clique.'],
        button:'Ligar a confiança plena'});
      if(!confirm)return;
    }
    if(b)b.disabled=true;
    try{await send('/products/'+encodeURIComponent(p.id)+'/trust',{level,ceilings:c,confirm},'PUT');}
    catch(x){if(modal.open){err.textContent=x.message;if(b)b.disabled=false;}else toast(x.message);return;}
    if(modal.open)modal.close();
    toast(`${p.name}: ${t.levels.find(l=>l.key===level)?.name||level}.`);
    await refresh();
  };
}
// Coordenador, Recomendações (decision 52): the menu of a recommendation whose stop still waits for
// a person (r.menu, written by the server: api/coordination.go). Accepting applies it as the
// coordinator wrote it, after a confirmation that shows the diagnosis and what goes to the demand;
// rejecting records the refusal and the action that should have come. After either, the dialog of
// an authorization opens for the person to say whether the coordinator does the same from now on,
// and in which products. Nothing becomes a rule without that confirmation.
const recSame=(v,r)=>v.recent.filter(x=>x.menu&&x.menu.accept&&x.menu.group===r.menu.group);
const recName=r=>(r.ref?'#'+r.ref+' · ':'')+r.title;
function recMenuHTML(v,r){
  const m=r.menu;if(!m)return '';
  const mine=can(m.permission),same=recSame(v,r);
  const item=(k,l,t)=>`<button type="button" class="px-menu__item" role="menuitem" tabindex="-1" data-rec-act="${k}"><span>${esc(l)}<small>${esc(t)}</small></span></button>`;
  const items=[mine&&m.accept?item('accept','Aceitar nesta demanda','Aplica a recomendação como o coordenador escreveu.'):'',
    mine&&m.accept&&same.length>1?item('same',`Aceitar nas ${same.length} paradas com esta recomendação`,'Você confere a lista e marca em quais aplicar.'):'',
    m.authorize?item('always','Sempre aplicar nesta situação','Vira uma autorização: o coordenador passa a aplicar sozinho, nos produtos que você marcar.'):'',
    mine?item('reject','Rejeitar e sugerir outra ação','Registra a recusa e o que deveria ter sido recomendado.'):''].filter(Boolean);
  if(!items.length)return '';
  return `<div class="coord-act" data-rec="${esc(r.id)}"><button type="button" class="px-btn px-btn--sm" aria-haspopup="menu" aria-expanded="false" data-pop-btn>Decidir${icon('down')}</button><div class="px-menu coord-menu" role="menu" data-pop-menu hidden>${items.join('')}</div></div>`;
}
function bindRecMenus(root,v){
  if(!root)return;
  $$('[data-rec]',root).forEach(el=>{
    const r=v.recent.find(x=>x.id===el.dataset.rec);if(!r)return;
    bindPop(el,it=>({accept:recAccept,same:recAcceptSame,always:recAlways,reject:recReject})[it.dataset.recAct]?.(v,r));
    // The table scrolls sideways and clips what leaves it: the menu is placed over the page, under
    // its button (above it when there is no room below), and follows it while anything scrolls.
    const b=$('[data-pop-btn]',el),m=$('[data-pop-menu]',el),toggle=b.onclick;
    const place=()=>{
      if(m.hidden||!m.isConnected){removeEventListener('scroll',place,true);removeEventListener('resize',place);return;}
      const at=b.getBoundingClientRect(),h=m.offsetHeight,w=m.offsetWidth,gap=4;
      m.style.top=(at.bottom+gap+h>innerHeight&&at.top-gap-h>0?at.top-gap-h:at.bottom+gap)+'px';
      m.style.left=Math.max(8,Math.min(at.right-w,innerWidth-w-8))+'px';
    };
    b.onclick=()=>{toggle();if(m.hidden)return;place();addEventListener('scroll',place,true);addEventListener('resize',place);};
  });
}
// The dialog of an authorization after a decision taken from the menu: prefilled from the
// coordination of row r (the rule of its recommendation, or of the action named in its place), with
// the products of the demands decided marked. o: action and mode (the rule of another action, that
// does not act by itself), note, never (the rejected action, which the rule may stop recommending)
// and lead (what was just done).
async function recOfferPolicy(r,products,o={}){
  if(!r.menu.authorize)return;
  let f;
  try{f=await request('/policies/form?coordination='+encodeURIComponent(r.id)+(o.action?'&action='+encodeURIComponent(o.action):'')+(o.mode?'&mode='+encodeURIComponent(o.mode):''));}
  catch(err){toast(err.message);return;}
  if(!f.accepts)return;
  // An authorization in force already says this: nothing to offer, only the word that it exists.
  if(f.covered){toast((o.said?o.said+' ':'')+f.covered);return;}
  const known=products.filter((id,i)=>products.indexOf(id)===i&&f.products.some(x=>x.id===id));
  if(known.length)f.policy.scope.product_ids=known;
  if(o.note)f.policy.note=o.note;
  f.apply_now='';f.lead=o.lead||'';f.never=o.never||null;
  policyDialog(f);
}
async function recAccept(v,r){
  const m=r.menu;
  const ok=await confirmDialog({title:'Aceitar a recomendação nesta demanda?',name:recName(r),
    text:[m.diagnosis,'Recomendação: '+lowerFirst(r.recommendation)+'.'+(m.why?' '+m.why:''),m.detail?'Texto que vai para a demanda: “'+m.detail+'”':'',m.effect,m.confidence?m.confidence+'.':''].filter(Boolean),
    after:['A ação fica registrada no seu nome.'+(m.authorize?' Em seguida você decide se o coordenador passa a fazer o mesmo sozinho, e em quais produtos.':'')],button:'Aceitar'});
  if(!ok)return;
  let said='';
  try{const x=await send('/demands/'+encodeURIComponent(r.demand_id)+'/coordination/accept',{coordination_id:r.id});said=x.message;toast(said);}
  catch(err){toast(err.message);await refresh();return;}
  await refresh();
  recOfferPolicy(r,[r.product_id],{said,lead:'Recomendação aceita em '+recName(r)+'. Para o coordenador fazer o mesmo sozinho nas próximas paradas como esta, confirme a autorização e os produtos em que ela vale.'});
}
// The same recommendation (situation and action) in every stop that waits: the list, each one
// marked, with what goes to each demand; the marked ones are accepted one by one.
function recAcceptSame(v,r){
  const rows=recSame(v,r),opener=document.activeElement;
  const option=x=>`<label class="px-option"><input type="checkbox" name="row" value="${esc(x.id)}" checked><span><span class="px-option__label">${esc(recName(x))}</span><span class="px-option__then">${esc(x.product)} · ${esc(x.recommendation)}${x.menu.confidence?' · '+esc(x.menu.confidence):''}</span>${x.menu.detail?`<span class="px-option__then">Texto que vai para a demanda: “${esc(x.menu.detail)}”</span>`:''}</span></label>`;
  modal.className='px px-dialog px-dialog--wide';
  modal.innerHTML=`<form id="modal-form"><header class="px-dialog__head"><div class="px-dialog__heading"><p class="px-overline">${esc(r.situation)}</p><h2 class="px-dialog__title" id="modal-title">Aceitar nas paradas com esta recomendação</h2><p class="px-dialog__sub">O coordenador recomendou ${esc(r.menu.action)} em ${esc(rows.length)} paradas que esperam uma pessoa. Cada demanda marcada recebe a recomendação escrita para ela.</p></div><button type="button" class="px-icon-btn" data-dismiss aria-label="Fechar">${icon('close')}</button></header>`+
    `<div class="px-dialog__body px-stack"><div class="px-row"><button type="button" class="px-btn px-btn--sm" data-rec-all>Desmarcar todas</button></div>${rows.map(option).join('')}</div>`+
    `<footer class="px-dialog__foot"><p class="px-field__error" id="form-error" role="alert"></p><p class="px-dialog__note">Cada ação fica registrada no seu nome.</p><button class="px-btn" type="button" data-dismiss>Voltar</button><button class="px-btn px-btn--primary" type="submit">Aceitar nas marcadas</button></footer></form>`;
  const form=$('#modal-form'),boxes=$$('[name=row]',form),all=$('[data-rec-all]',form);
  const sync=()=>{all.textContent=boxes.every(x=>x.checked)?'Desmarcar todas':'Marcar todas';};
  all.onclick=()=>{const on=!boxes.every(x=>x.checked);boxes.forEach(x=>x.checked=on);sync();};
  boxes.forEach(x=>x.onchange=sync);
  $$('[data-dismiss]',modal).forEach(b=>b.onclick=()=>modal.close());
  modal.addEventListener('close',()=>{if(!form.isConnected)return;modal.className='';if(opener?.isConnected)opener.focus({preventScroll:true});},{once:true});
  if(!modal.open)modal.showModal();
  form.onsubmit=async e=>{
    e.preventDefault();const b=e.submitter,err=$('#form-error'),picked=rows.filter(x=>boxes.find(c=>c.value===x.id)?.checked);err.textContent='';
    if(!picked.length){err.textContent='Marque pelo menos uma parada.';return;}
    if(b)b.disabled=true;
    const done=[],failed=[];
    for(const x of picked){
      try{await send('/demands/'+encodeURIComponent(x.demand_id)+'/coordination/accept',{coordination_id:x.id});done.push(x);}
      catch(ex){failed.push(recName(x)+': '+ex.message);}
    }
    modal.close();
    const said=count(done.length,'recomendação aceita','recomendações aceitas')+'.'+(failed.length?' '+count(failed.length,'não foi','não foram')+': '+failed[0]+(failed.length>1?' (e mais '+(failed.length-1)+')':''):'');
    toast(said);
    await refresh();
    if(done.length)recOfferPolicy(done.find(x=>x.menu.authorize)||r,done.map(x=>x.product_id),{said,lead:count(done.length,'recomendação aceita','recomendações aceitas')+'. Para o coordenador fazer o mesmo sozinho nas próximas paradas como estas, confirme a autorização e os produtos em que ela vale.'});
  };
  all.focus({preventScroll:true});
}
// "Sempre aplicar nesta situação": the authorization of the recommendation, to review and confirm.
// When an authorization in force already covers it, the one that exists is opened to be changed:
// a second equal one would add nothing.
async function recAlways(v,r){
  let f;try{f=await request('/policies/form?coordination='+encodeURIComponent(r.id));}catch(err){toast(err.message);return;}
  if(f.covered_id){toast(f.covered+' Você está alterando a que existe.');return policyOpen('/policies/form?policy='+encodeURIComponent(f.covered_id));}
  policyDialog(f);
}
// "Rejeitar e sugerir outra ação": the refusal with its reason and, when the person names it, the
// action that should have been recommended (another one of the situation). The stop stays open.
function recReject(v,r){
  const m=r.menu,opener=document.activeElement,rejected=m.group.split('/')[1];
  modal.className='px px-dialog';
  modal.innerHTML=`<form id="modal-form"><header class="px-dialog__head"><div class="px-dialog__heading"><p class="px-overline">${esc(r.situation)}</p><h2 class="px-dialog__title" id="modal-title">Rejeitar a recomendação</h2><p class="px-dialog__sub">${esc(recName(r))}</p></div><button type="button" class="px-icon-btn" data-dismiss aria-label="Fechar">${icon('close')}</button></header>`+
    `<div class="px-dialog__body px-stack">${pxText('O coordenador recomendou: '+lowerFirst(r.recommendation)+'.')}`+
    pxField('O que deveria ter sido recomendado',id=>`<select class="px-select" id="${id}" name="suggest"><option value="">Nenhuma das outras ações</option>${m.others.map(o=>`<option value="${esc(o.action)}">${esc(o.label)}</option>`).join('')}</select>`,'As ações que o coordenador pode recomendar neste tipo de parada.')+
    pxField('Por quê',id=>`<textarea class="px-textarea" id="${id}" name="reason" rows="3" placeholder="Ex.: o problema é do ambiente de teste, não da demanda."></textarea>`,'Fica no histórico da demanda, que o coordenador lê na próxima parada dela.',true)+
    `</div><footer class="px-dialog__foot"><p class="px-field__error" id="form-error" role="alert"></p><p class="px-dialog__note">A recusa fica registrada no seu nome e a parada continua esperando a decisão${m.authorize?'. Em seguida você decide se isso vale para as próximas paradas, e em quais produtos':''}.</p><button class="px-btn" type="button" data-dismiss>Voltar</button><button class="px-btn px-btn--primary" type="submit">Rejeitar</button></footer></form>`;
  const form=$('#modal-form');
  $$('[data-dismiss]',modal).forEach(b=>b.onclick=()=>modal.close());
  modal.addEventListener('close',()=>{if(!form.isConnected)return;modal.className='';if(opener?.isConnected)opener.focus({preventScroll:true});},{once:true});
  if(!modal.open)modal.showModal();
  form.onsubmit=async e=>{
    e.preventDefault();const fd=new FormData(form),b=e.submitter,err=$('#form-error'),suggest=String(fd.get('suggest')||''),reason=String(fd.get('reason')||'').trim();err.textContent='';
    if(b)b.disabled=true;
    try{await send('/demands/'+encodeURIComponent(r.demand_id)+'/coordination/decline',{coordination_id:r.id,reason,suggest});}
    catch(x){err.textContent=x.message;if(b)b.disabled=false;return;}
    const said='Recusa registrada. A parada continua esperando a decisão.';
    modal.close();toast(said);
    await refresh();
    const label=m.others.find(o=>o.action===suggest)?.label;
    recOfferPolicy(r,[r.product_id],suggest?
      {said,action:suggest,mode:'ask',note:reason,never:{action:rejected,label:m.action},lead:'Recusa registrada em '+recName(r)+'. Para o coordenador recomendar “'+label+'” nas próximas paradas como esta, confirme a autorização e os produtos em que ela vale.'}:
      {said,mode:'never',note:reason,lead:'Recusa registrada em '+recName(r)+'. Para o coordenador não recomendar mais isto nas próximas paradas como esta, confirme a autorização e os produtos em que ela vale.'});
  };
  $('[name=suggest]',form).focus({preventScroll:true});
}
// coordHealthHTML is how the coordinator is doing now (GET /coordinator, health): the summary in words,
// who answers, the queue, the accounts with the role coordination and the alert. Every phrase comes
// ready from the server, except the labels.
// The model of the OpenRouter (health.model_*): the row says whether one is configured and, with one,
// "Testar o modelo" sends one minimal request (POST /coordinator/model/test) and says in place who
// answered, how fast and for how much, or why it failed. The latest result outlives a redraw.
let coordModelTest=null;
function coordModelText(r){
  if(!r)return '';
  if(!r.ok)return 'Não respondeu: '+r.error+'.';
  const secs=(r.ms/1000).toLocaleString('pt-BR',{maximumFractionDigits:1}),cost=Number(r.cost||0).toLocaleString('pt-BR',{maximumSignificantDigits:2});
  return `Respondeu em ${secs} s · ${r.model}${r.provider?' por '+r.provider:''} · US$ ${cost} · ${r.prompt_tokens} + ${r.completion_tokens} tokens${r.answer?' · resposta: “'+r.answer+'”':''}`;
}
function coordModelHTML(h){
  const r=coordModelTest;
  return `<div class="coord-model"><span>${esc(h.model_text)}${h.chat_model_text?esc(" · "+h.chat_model_text):""}</span>${h.model_configured?`<button type="button" class="px-btn px-btn--sm" id="coord-model-test">Testar o modelo</button><span class="coord-model__result${r&&!r.ok?' is-fail':''}" id="coord-model-result" role="status">${esc(coordModelText(r))}</span>`:''}</div>`;
}
function bindCoordModel(){
  const b=$('#coord-model-test');
  if(!b)return;
  b.onclick=async()=>{
    b.disabled=true;
    const out=$('#coord-model-result');if(out){out.classList.remove('is-fail');out.textContent='Testando o modelo…';}
    try{coordModelTest=await send('/coordinator/model/test',{});}
    catch(x){coordModelTest={ok:false,error:x.message.replace(/\.$/,'')};}
    // The page may have been drawn again meanwhile: the elements of now.
    const now=$('#coord-model-result'),btn=$('#coord-model-test');
    if(now){now.textContent=coordModelText(coordModelTest);now.classList.toggle('is-fail',!coordModelTest.ok);}
    if(btn)btn.disabled=false;
  };
}
function coordHealthHTML(h){
  if(!h)return '';
  const tone={fail:[' px-banner--fail','alert'],human:[' px-banner--you','clock'],ok:[' px-banner--done','check']}[h.tone]||['','info'];
  const facts=[['Quem responde',h.answerer_text+(h.provider?' · '+h.provider:'')+(h.answerer_reason?' · '+h.answerer_reason:'')],['Modelo',coordModelHTML(h),true]];
  if(h.model_down_until)facts.push(['Modelo indisponível',`Até ${date(h.model_down_until)}: ${h.model_down_reason}. As paradas vão para as contas de agente; sem elas, esperam.`]);
  if(h.model_answers){
    const money=x=>'US$ '+Number(x||0).toLocaleString('pt-BR',{minimumFractionDigits:2,maximumFractionDigits:2});
    facts.push(['Gasto do modelo hoje',`${money(h.model_spent_today)} de ${money(h.model_daily_cost)}${h.model_ceiling_reached?' · teto atingido: o modelo volta amanhã':''} · ${count(h.model_analyses_today,'parada analisada','paradas analisadas')}${h.model_running?' · '+h.model_running+' em análise agora':''}`]);
    facts.push(['Última análise do modelo',h.last_model_analysis_at?date(h.last_model_analysis_at):'Nenhuma ainda']);
    facts.push(['Análise de código',h.code_per_hour?[`${count(h.code_last_hour,'pedida','pedidas')} na última hora, de até ${h.code_per_hour}`,h.code_running?count(h.code_running,'em andamento','em andamento'):'',h.code_waiting?count(h.code_waiting,'esperando conta','esperando conta'):''].filter(Boolean).join(' · '):'Desligada: o modelo não pede leitura do código']);
  }
  facts.push(['Última análise',h.last_analysis_at?date(h.last_analysis_at):'Nenhuma ainda']);
  if(h.last_rule_at)facts.push(['Última resposta por regra',date(h.last_rule_at)+' · sem modelo: prova confirmada']);
  facts.push(['Fila',[h.queued?count(h.queued,'na fila','na fila'):'Fila vazia',h.running?count(h.running,'em análise','em análise'):'',h.retrying?count(h.retrying,'esperando nova tentativa','esperando nova tentativa'):'',h.asked?count(h.asked,'pedida por uma pessoa','pedidas por pessoas'):'',h.unopened?count(h.unopened,'ainda sem análise aberta','ainda sem análise aberta'):''].filter(Boolean).join(' · ')]);
  if(h.last_failure)facts.push(['Última falha',h.last_failure+(h.last_failure_at?' · '+date(h.last_failure_at):'')]);
  facts.push(['Alerta',h.alert?'Ativo desde '+date(h.alert_since)+': quem gerencia o coordenador foi avisado.':`Avisa quem gerencia o coordenador quando uma parada espera análise há mais de ${h.alert_after_minutes} min.`]);
  const accounts=h.accounts.length?`<ul class="coord-health__accounts" aria-label="Contas com o papel de coordenação">${h.accounts.map(a=>`<li><span class="px-tag${a.state==='free'?' px-tag--strong':''}">${esc(a.name)} · ${esc(a.text)}</span></li>`).join('')}</ul>`:pxText('Nenhuma conta tem o papel de coordenação.');
  return pxPanel('coord-health-panel','Saúde do coordenador',h.answerer_text,'',`<div class="px-stack">${pxNotice(esc(h.summary),tone[1],tone[0])}<dl class="px-facts">${facts.map(([k,x,html])=>`<dt>${esc(k)}</dt><dd>${html?x:esc(x)}</dd>`).join('')}<dt>Contas</dt><dd>${accounts}</dd></dl></div>`);
}
// Recurring causes, proposals of a change of the registration and derived events (GET /coordinator:
// recurring, proposals, reevaluations). The count of the tab: the causes still open and the proposals
// that wait without one.
const registryCount=v=>(v.recurring||[]).filter(i=>i.active).length+(v.proposals||[]).filter(p=>p.status==='pending'&&!(v.recurring||[]).some(i=>i.active&&i.proposal?.id===p.id)).length;
// The evidence of a proposal: what the proposer wrote and, apart, the durations the controller recorded.
const registryEvidence=p=>[p.evidence?`Quem propôs: ${p.evidence}`:'',p.recorded?`Registrado pelo controlador: ${p.recorded}`:p.kind==='check_time_limit'?'Registrado pelo controlador: nenhuma duração nos últimos 30 dias':''].filter(Boolean);
const proposalButtons=p=>p.can_decide?`<span class="px-row coord-proposal__acts"><button type="button" class="px-btn px-btn--sm px-btn--primary" ${p.measurement?'data-measure-proposal':'data-apply-proposal'}="${esc(p.id)}"${p.measurement&&p.measurement_requirement?' disabled':''}>${p.measurement?'Autorizar medição':'Aplicar no cadastro'}</button><button type="button" class="px-btn px-btn--sm" data-dismiss-proposal="${esc(p.id)}">Descartar</button></span>${p.measurement_requirement?`<p class="px-muted">${esc(p.measurement_requirement)} <a href="#/products">Configurar produto</a></p>`:''}`:p.measurement_job_id?productHealthButton(p.product_id,p.measurement_job_id):'';
function proposalCell(p){
  return `${esc(p.text)}<span class="px-table__sub">${esc(p.kind_label)} · ${esc(p.origin_label)}</span>${registryEvidence(p).map(t=>`<span class="px-table__sub">${esc(t)}</span>`).join('')}`+
    (p.status==='applied'?`<span class="px-table__sub">${p.measurement?'Medição autorizada':'Aplicada'} por ${esc(p.applied_by)} em ${esc(date(p.applied_at))}: ${esc(p.change)}</span>`:p.status==='dismissed'?`<span class="px-table__sub">Descartada por ${esc(p.dismissed_by)} em ${esc(date(p.dismissed_at))}: ${esc(p.reason)}</span>`:'');
}
// The question asked to a person about a recurring cause (one per cause), and its answer.
function recurringAskLine(q,demandLink){
  if(!q)return '';
  const where=demandLink(q.demand_id,q.title||'Demanda',q.ref);
  return q.reply?`<span class="px-table__sub">Pergunta a uma pessoa (${where}): ${esc(q.text)} Resposta de ${esc(q.replied_by)}: ${esc(q.reply)}</span>`:
    `<span class="px-table__sub">Pergunta aberta a uma pessoa (${where}, ${esc(date(q.at))}): ${esc(q.text)} As outras demandas desta causa esperam a mesma resposta.</span>`;
}
function incidentEvidenceHTML(e){
  if(!e)return '<p class="px-muted">Nenhuma evidência de execução disponível.</p>';
  return `<p>${esc(e.stage)} · ${esc(e.check||'Execução')} · ${esc(date(e.at))}${e.attempt?` · tentativa ${esc(e.attempt)}`:''}${e.commit_sha?`<br>Commit observado: <code>${esc(e.commit_sha)}</code>`:''}</p>`+
    (e.demand_id?`<p><a href="${esc(demandHref(e.demand_id))}">Demanda da observação</a></p>`:'')+
    ((e.artifacts||[]).length?`<ul>${e.artifacts.map(a=>`<li><a href="${esc(a.url)}">${esc(a.name)}</a></li>`).join('')}</ul>`:'<p class="px-muted">Nenhum arquivo de evidência disponível.</p>')+
    (e.truncated?'<p>A lista de evidências é parcial. Este resumo não comprova recuperação.</p>':'');
}
function incidentTargetHTML(t){
  if(!t)return '<p class="px-muted">Alvo de recuperação ainda não registrado.</p>';
  const role={candidate:'Candidato',origin:'Origem',target:'Destino'}[t.role]||'Alvo';
  return `<p>${esc(role)}: <code>${esc(t.commit_sha)}</code><br>Registrado por ${esc(t.by)} em ${esc(date(t.at))}. <a href="${esc(demandHref(t.demand_id))}">Ver demanda do alvo</a></p>`;
}
function incidentComponentHTML(i){
  const c=i.component;if(!c)return '<p class="px-muted">Registro legado sem componentes delimitados.</p>';
  const env=c.environment,facts=[['Classe',c.class_label],['Verificação',c.check||'Não identificada'],['Caso',c.case_id||'Nenhum caso delimitado'],['Tipo de falha',c.failure_type],['Assinatura da falha',c.signature],['Recursos compartilhados',(c.resources||[]).join(', ')||'Nenhum registrado'],['Versão do ambiente',env?.environment_version||'Não observada']];
  return `<dl class="px-facts">${facts.filter(([,v])=>v).map(([k,v])=>`<dt>${esc(k)}</dt><dd>${esc(v)}</dd>`).join('')}</dl>`+
    (c.identity_state!=='observed'?'<p>Identidade incompleta: correlação suspeita; não permite comprovar recuperação.</p>':'')+
    (env?.reason?`<p>${esc(env.reason)}</p>`:'')+
    `<details data-more="incident-evidence-${esc(i.id)}"><summary>Evidência da falha</summary>${incidentEvidenceHTML(c.evidence)}</details>`;
}
function incidentRecoveryHTML(i){
  const r=i.recovery;
  return `<p><strong>${esc(i.recovery_label||'Recuperação não comprovada')}</strong></p>`+
    (r?`<p>Condição de recuperação: ${esc(r.criterion)}</p>${r.reason?`<p>${esc(r.reason)}</p>`:''}${incidentTargetHTML(r.target)}`:'<p>Condição de recuperação ainda não delimitada.</p>')+
    (r?.evidence?`<details data-more="incident-recovery-${esc(i.id)}"><summary>Evidência de recuperação</summary>${incidentEvidenceHTML(r.evidence)}</details>`:'')+
    `<p>Responsável: ${esc(i.owner||'Não definido')}${i.owner_backup?` · Substituto: ${esc(i.owner_backup)}`:''}</p>`+
    ((i.history||[]).length||i.history_omitted?`<details data-more="incident-history-${esc(i.id)}"><summary>Histórico do incidente</summary>${i.history_omitted?`<p>Histórico parcial: ${esc(count(i.history_omitted,'transição anterior omitida','transições anteriores omitidas'))} pelo limite de retenção.</p>`:''}<ol>${(i.history||[]).map(h=>`<li><strong>${esc(h.status_label)}</strong> · ${esc(date(h.at))}${h.by?` · ${esc(h.by)}`:''}<p>${esc(h.reason)}</p>${h.target?incidentTargetHTML(h.target):''}${h.evidence?incidentEvidenceHTML(h.evidence):''}</li>`).join('')}</ol></details>`:'')+
    (i.previous_id?'<p class="px-muted">Nova ocorrência ligada a um incidente anterior encerrado; o histórico anterior permanece preservado.</p>':'');
}
function incidentButtons(i){
  return sharedRoomEntry('incident',i.id)+(i.active?(i.can_update&&can('products.manage')?`<button type="button" class="px-btn px-btn--sm" data-update-incident="${esc(i.id)}">Registrar andamento</button>`:'')+
    (can('coordinator.manage')?`<button type="button" class="px-btn px-btn--sm" data-dismiss-recurring="${esc(i.id)}">Descartar agrupamento</button>`:''):'');
}
function recurringHTML(v,table,demandLink){
  const items=v.recurring||[],proposals=v.proposals||[],byID=Object.fromEntries(proposals.map(p=>[p.id,p]));
  const intro=pxText('O controlador reúne a mesma causa observada em 3 demandas do produto em 24 horas, mesmo em etapas diferentes. Cada componente mantém a verificação, o caso, a classe de falha e o ambiente. Uma parada pode ter vários incidentes. Mudança de cadastro é mitigação; inatividade não comprova recuperação. Nenhum estado do incidente aprova ou retoma demandas, nem dispensa os demais bloqueios.');
  const rows=items.map(i=>{const p=i.proposal?byID[i.proposal.id]||i.proposal:null;
    const end=incidentButtons(i)+(!i.active?`<span class="px-table__sub">${esc(i.resolution||(i.reason?`${i.dismissed_by}: ${i.reason}`:''))}</span>`:'');
    return `<tr><th scope="row">${esc(i.text)}<span class="px-table__sub">${esc(i.product)} · ${esc(i.situation)} · desde ${esc(date(i.first_at))}</span>${incidentComponentHTML(i)}${i.diagnosis?`<span class="px-table__sub">Primeiro diagnóstico: ${esc(i.diagnosis)}</span>`:''}${recurringAskLine(i.question,demandLink)}</th>`+
      `<td>${esc(count(i.demands.length,'demanda','demandas'))} · ${esc(count(i.stops,'parada','paradas'))}<span class="px-table__sub">Última: ${esc(date(i.last_at))}</span>${i.demands.map(d=>`<span class="px-table__sub">${demandLink(d.id,d.title,d.ref)}</span>`).join('')}</td>`+
      `<td>${p?proposalCell(p)+proposalButtons(p):'<span class="px-muted">Nenhuma ainda</span>'}</td><td><span class="px-tag${i.active?' px-tag--strong':''}">${esc(i.status_label)}</span>${incidentRecoveryHTML(i)}${end}</td></tr>`;}).join('');
  const linked=new Set(items.filter(i=>i.proposal).map(i=>i.proposal.id)),alone=proposals.filter(p=>!linked.has(p.id));
  const props=alone.length?`<h4 class="px-heading">Propostas de ajuste e medição</h4>`+pxText('Propostas do controlador (por regra, com as durações registradas) ou do coordenador. Medição autoriza uma execução limitada. Ajustes de cadastro exigem o clique de quem edita produtos, em qualquer nível de confiança.')+
    table(['Produto','Proposta','Estado','Decidir'],alone.map(p=>`<tr><th scope="row">${esc(p.product)}<span class="px-table__sub">${esc(date(p.updated_at))}</span>${p.demand_id?`<span class="px-table__sub"><a href="${esc(demandHref(p.demand_id))}">Demanda de origem</a></span>`:''}</th><td>${proposalCell(p)}</td><td><span class="px-tag">${esc(p.status_label)}</span></td><td class="nowrap">${proposalButtons(p)}</td></tr>`).join('')):'';
  return intro+(items.length?table(['Incidente e componente','Demandas e paradas','Proposta','Estado e recuperação'],rows):pxNotice('Nenhum incidente compartilhado nos últimos 30 dias.'))+props+reevaluationsHTML(v,table,demandLink);
}
function reevaluationsHTML(v,table,demandLink){
  const items=v.reevaluations||[];if(!items.length)return '';
  const intro=pxText('Provas, observações do ambiente, mudanças no cadastro, decisões, autorizações, contas recuperadas e atualizações da plataforma podem provocar uma nova análise da parada atual, mesmo antiga. A varredura avança em lotes e conserva sua continuação. Diagnósticos obsoletos ficam no histórico; cada nova análise usa os fatos atuais e respeita os limites, as permissões e a capacidade do coordenador.');
  const rows=items.map(r=>{
    const results=r.results||[],pending=r.status==='queued'||r.status==='running';
    const progress=r.legacy?'Registro histórico anterior à varredura por fatos; os resultados abaixo não são novas análises.':`${count(r.processed||0,'parada examinada','paradas examinadas')} · ${count(r.opened||0,'nova análise aberta','novas análises abertas')}`;
    const empty=pending?'A varredura ainda está pendente; os próximos lotes serão processados.':r.status==='failed'?'A varredura terminou com falha; confira o motivo.':'Nenhuma nova análise registrada nesta varredura.';
    return `<tr><td class="nowrap">${esc(date(r.created_at))}<span class="px-table__sub">${esc(r.status_label)}</span>${r.finished_at?`<span class="px-table__sub">Fim da varredura: ${esc(date(r.finished_at))}</span>`:''}</td><th scope="row">${esc(r.event)}<span class="px-table__sub">${esc(r.text)}</span>${r.error?`<span class="px-table__sub">${esc(r.error)}</span>`:''}</th>`+
      `<td>${esc(progress)}${pending?'<span class="px-table__sub">A continuação dos lotes está preservada.</span>':''}<span class="px-table__sub">Abrir uma análise não significa aprovar ou retomar a demanda.</span></td>`+
      `<td>${results.length?results.map(x=>`<span class="px-table__sub">${demandLink(x.demand_id,x.title||'Demanda removida',x.ref)}: ${esc(x.text)}</span>`).join(''):`<span class="px-muted">${esc(empty)}</span>`}${r.results_truncated?`<span class="px-table__sub">Resultados parciais: ${esc(count(results.length,'registro exibido','registros exibidos'))}${r.results_total!=null?' de '+esc(r.results_total):''}. Os totais acima incluem os demais.</span>`:''}</td></tr>`;
  }).join('');
  const cut=v.reevaluations_truncated?pxText(`Histórico parcial: ${count(items.length,'fato recente exibido','fatos recentes exibidos')} de ${v.reevaluations_total}.`):'';
  return '<h4 class="px-heading">Reavaliações por fatos novos</h4>'+intro+cut+table(['Quando','Fato novo','Progresso da varredura','Paradas e novas análises'],rows);
}
// Apply or dismiss a proposal (products.manage) and dismiss a recurring cause (coordinator.manage).
function bindRegistry(root,proposals,incidents=[]){
  if(!root)return;
  bindSharedRooms(root);
  bindProductHealth(root);
  const find=id=>(proposals||[]).find(p=>p.id===id)||state.proposals?.proposals?.find(p=>p.id===id);
  $$('[data-apply-proposal]',root).forEach(b=>b.onclick=()=>applyProposal(find(b.dataset.applyProposal)));
  $$('[data-measure-proposal]',root).forEach(b=>b.onclick=()=>measureProposal(find(b.dataset.measureProposal)));
  $$('[data-dismiss-proposal]',root).forEach(b=>b.onclick=()=>{const p=find(b.dataset.dismissProposal);if(!p)return;
    formDialog('Descartar a proposta',esc(p.product+': '+p.text),area('Por que descartar','reason','','Ex.: a suíte foi dividida; o limite atual basta.'),async fd=>{await send('/registry/proposals/'+encodeURIComponent(p.id)+'/dismiss',{reason:String(fd.get('reason')||'')});toast('Proposta descartada.');},'Descartar');});
  $$('[data-dismiss-recurring]',root).forEach(b=>b.onclick=()=>
    formDialog('Descartar a causa recorrente','O coordenador volta a analisar cada parada por ela como um caso à parte.',area('Por que não é um problema só','reason',''),async fd=>{await send('/registry/recurring/'+encodeURIComponent(b.dataset.dismissRecurring)+'/dismiss',{reason:String(fd.get('reason')||'')});toast('Causa recorrente descartada.');},'Descartar'));
  $$('[data-update-incident]',root).forEach(b=>b.onclick=()=>updateIncident(incidents.find(i=>i.id===b.dataset.updateIncident)));
}
function updateIncident(i){
  if(!i?.can_update||!can('products.manage'))return;
  const choices=[['','Escolha o andamento'],['mitigated','Mitigado; falta comprovar recuperação'],['fixing','Em correção'],...(i.can_recover?[['recovering','Recuperação em teste']]:[])];
  formDialog('Registrar andamento do incidente',esc(i.text),
    '<div data-incident-current role="status"></div><p>Esta declaração não inicia execução, não retoma demandas e não dispensa casos. Recuperação em teste registra o alvo e o critério; somente uma execução posterior completa e válida pode comprovar a recuperação.</p>'+
    (!i.can_recover?`<p>${esc(i.recovery_label)}. A recuperação exige uma causa e um ambiente identificados.</p>`:'')+
    select('Andamento','status',choices,'')+area('Motivo','reason','','Explique o que mudou ou o trabalho iniciado.')+
    (i.can_recover?`<div data-incident-target hidden>${select('Demanda afetada que fornece o commit','demand_id',[['','Escolha uma demanda'],...(i.demands||[]).map(d=>[d.id,(d.ref?'#'+d.ref+' · ':'')+d.title])],'')}${select('Versão a verificar','role',[['','Escolha a versão'],['candidate','Candidato atual'],['origin','Origem congelada'],['target','Destino registrado']],'')}<p>O controlador confere e registra o commit existente e o contexto atual. O resultado vale somente para esse alvo.</p></div>`:''),async fd=>{
      if(!i.can_update)throw new Error('Este incidente não aceita outro andamento. Feche o formulário para conferir o estado atual.');
      const status=String(fd.get('status')||''),reason=String(fd.get('reason')||'').trim();
      if(!status||!reason)throw new Error('Escolha o andamento e informe o motivo.');
      const data={revision:i.revision,status,reason};
      if(status==='recovering'){data.demand_id=String(fd.get('demand_id')||'');data.role=String(fd.get('role')||'');if(!data.demand_id||!data.role)throw new Error('Escolha a demanda afetada e a versão a verificar.');}
      try{const r=await send('/registry/recurring/'+encodeURIComponent(i.id)+'/state',data);toast(r.message);}
      catch(err){
        if(err.status===409&&err.response?.incident){
          i=err.response.incident;
          const notice=$('[data-incident-current]',modal),choice=$('[name=status]',modal),latest=i.history?.at(-1);
          notice.innerHTML=`<p><strong>O incidente mudou: ${esc(i.status_label)}.</strong> ${esc(i.recovery_label)}</p>${latest?`<p>${esc(latest.by||'Controlador')} · ${esc(date(latest.at))}: ${esc(latest.reason)}</p>`:''}<p>Seu motivo foi preservado. Confira o estado atual e escolha novamente o andamento antes de confirmar.</p>`;
          choice.value='';for(const option of choice.options)if(option.value==='recovering')option.disabled=!i.can_recover;
          choice.onchange();choice.focus();
        }
        throw err;
      }
    },'Registrar andamento');
  const status=$('[name=status]',modal),reason=$('[name=reason]',modal);status.required=true;reason.required=true;reason.maxLength=500;
  status.onchange=()=>{const target=$('[data-incident-target]',modal);if(target){target.hidden=status.value!=='recovering';$$('select',target).forEach(el=>el.required=!target.hidden);}};
}
function measureProposal(p){
  if(!p||!p.can_decide||!p.measurement||p.measurement_requirement)return;
  formDialog('Autorizar uma medição controlada',esc(p.product+': '+p.text),
    '<p>As observações disponíveis foram interrompidas. Elas mostram um limite insuficiente naquele contexto, sem comprovar a duração completa ou a falha de todos os casos.</p>'+
    `<p>Autoriza uma única execução no baseline, com o teto informado somente no snapshot dessa execução. Não altera o cadastro ou a demanda, não dispensa falhas e não aprova entregas. A repetição desta confirmação não cria outra execução.</p><p>Faixa autorizável: ${esc(p.measurement_min_seconds)} a ${esc(p.measurement_max_seconds)} segundos, sujeita ao orçamento disponível e aos recursos compartilhados.</p>`+
    field('Teto desta medição, em segundos','measurement_seconds','','Informe explicitamente um teto','number'),async fd=>{
      const seconds=Number(fd.get('measurement_seconds'));if(!Number.isInteger(seconds)||seconds<p.measurement_min_seconds||seconds>p.measurement_max_seconds)throw new Error('Informe um teto dentro da faixa autorizável.');
      const r=await send('/registry/proposals/'+encodeURIComponent(p.id)+'/measure',{seconds});toast(r.message);
    },'Autorizar medição');
  const input=$('[name=measurement_seconds]',modal);input.required=true;input.min=p.measurement_min_seconds;input.max=p.measurement_max_seconds;
}
async function applyProposal(p){
  if(!p)return;
  if(p.measurement){measureProposal(p);return;}
  const run=async owner=>{const r=await send('/registry/proposals/'+encodeURIComponent(p.id)+'/apply',owner?{owner}:{});toast(r.message);};
  if(p.needs_owner){
    let people;try{people=(await request('/people')).people.filter(x=>x.can_own);}catch(err){toast(err.message);return;}
    formDialog('Escolher o responsável',esc(p.product+': o produto não tem responsável.'),select('Responsável pelo produto','owner',[['','Escolha uma pessoa'],...people.map(x=>[x.id,x.name])],'')+
      '<div class="form-hint">Só aparecem as pessoas que podem conduzir e decidir demandas. O substituto e a escada se ajustam em Produtos, Editar.</div>',async fd=>{await run(String(fd.get('owner')||''));},'Aplicar no cadastro');
    return;
  }
  const ok=await confirmDialog({title:'Aplicar a proposta no cadastro?',name:p.product,text:[p.text+'.','O cadastro do produto muda agora, com as mesmas validações do formulário do produto, e fica registrado quem aplicou e quando. As paradas que esperam por essa causa recebem uma resposta por regra, sem modelo, que segue as autorizações e o nível de confiança do produto.'],
    list:registryEvidence(p),button:'Aplicar no cadastro'});
  if(!ok)return;
  try{await run('');await refresh();}catch(err){toast(err.message);}
}
// The recurring cause of the stop of a demand and the deadline of its wait (GET /demands/{id}).
function registryDemandHTML(v){
  if(!v)return '';
  const w=v.wait_deadline,items=v.recurrings||(v.recurring?[v.recurring]:[]),coverage=v.recurring_coverage;
  return (w?pxNotice(esc(w.text)+'. Uma pessoa que age na demanda ou responde a pergunta dela recomeça a contagem.','clock'):'')+
    (items.length?`<section class="px-panel" aria-labelledby="recurring-title"><header class="px-panel__head"><h3 class="px-panel__title" id="recurring-title">Incidentes desta parada (${items.length})</h3></header><div class="px-panel__body px-stack">`+
      pxText('Cada incidente trata um componente da parada. Resolver um deles não elimina os bloqueios restantes, não retoma a demanda e não substitui suas verificações.')+
      (coverage?.unshared_components?pxText(`${count(coverage.unshared_components,'componente desta parada ainda não tem incidente compartilhado','componentes desta parada ainda não têm incidente compartilhado')}. Eles continuam no diagnóstico e nas verificações da demanda.`):'')+
      (coverage?.components_truncated?pxText(`A lista de componentes é parcial (${coverage.components_total} identificados). Consulte as execuções completas; ausência no resumo não significa ausência de bloqueio.`):'')+
      items.map(i=>`<article><h4>${esc(i.text)}</h4><span class="px-tag">${esc(i.status_label)}</span>`+pxText(`${count(i.demands.length,'demanda','demandas')} e ${count(i.stops,'parada','paradas')} deste produto desde ${date(i.first_at)}.`)+incidentComponentHTML(i)+incidentRecoveryHTML(i)+
      (i.proposal?pxText('Proposta: '+i.proposal.text+' ('+i.proposal.status_label.toLowerCase()+').'):'')+incidentButtons(i)+`</article>`).join('')+
      (can('coordinator.manage')?'<p><a href="#/coordenador">Ver na página do Coordenador</a></p>':'')+`</div></section>`:'');
}
// Exact decisions are separate from incident progress and from the historical
// declaration. Every identity below is projected from a canonical observation.
function exactDecisionContextHTML(v){
  const c=v.component||{},env=c.environment||{},facts=[['Verificação',c.check],['Alcance da falha',v.whole_check?'Verificação inteira sem granularidade':c.case_id||'Caso não delimitado'],['Assinatura da falha',c.signature],['Tipo de falha',c.failure_type],['Fonte do teste',c.source_digest],['Configuração dos casos',c.case_configuration],['Ferramenta',[c.case_adapter,c.case_tool_version].filter(Boolean).join(' ')],['Identidade do gate',c.gate_identity],['Versão do ambiente',env.environment_version],['Imagem observada',env.image],['Configuração observada',env.configuration],['Recursos compartilhados',(c.resources||[]).join(', ')]];
  return `<dl class="px-facts">${facts.filter(([,value])=>value).map(([label,value])=>`<dt>${esc(label)}</dt><dd>${esc(value)}</dd>`).join('')}</dl>`+
    (v.whole_check?'<p>Aceite manual de verificação inteira sem granularidade, somente nesta demanda e no candidato identificado. Equivalência do ambiente não comprovada; não é prova nem autorização de reuso.</p>':'')+
    (!v.whole_check&&env.comparable!==true?'<p>O contexto público foi observado, mas não comprova equivalência do estado externo. O aceite humano pode ser local; reuso entre demandas exige baseline e ambiente comparáveis.</p>':'')+
    (env.reason?`<p>${esc(env.reason)}</p>`:'')+incidentEvidenceHTML(v.evidence);
}
function exactDecisionItemHTML(v){
  const expirable=!v.revoked_at&&v.status_label?.startsWith('Vigente'),expired=expirable&&Date.parse(v.expires_at)<=Date.now();
  return `<article><h4>${esc(v.action_label)}</h4><span class="px-tag"${expirable?` data-exact-expiry="${esc(v.expires_at)}"`:''}>${esc(expired?'Expirada; novas aplicações exigem decisão válida':v.status_label)}</span><p>${esc(v.scope_label)} · válida até ${esc(date(v.expires_at))}</p>`+
    `<p>${esc(v.effect)}</p><p>${esc(v.reason)}</p><p>Decidido por ${esc(v.by)} em ${esc(date(v.at))} · versão ${esc(v.revision)}. Responsável pela revisão: ${esc(v.reviewer)}.</p>`+
    (v.revoked_at?`<p>Revogada por ${esc(v.revoked_by)} em ${esc(date(v.revoked_at))}: ${esc(v.revoke_reason)}</p>`:'')+
    (v.supersedes?'<p>Esta decisão revisa uma decisão anterior, cujo histórico permanece preservado.</p>':'')+
    `<details data-more="exact-decision-${esc(v.id)}"><summary>Escopo e evidência canônica</summary>${exactDecisionContextHTML(v)}${v.baseline?`<h5>Prova comparável no baseline</h5>${incidentEvidenceHTML(v.baseline)}`:''}<p>${esc(v.limits)}</p></details>`+
    `<details data-more="exact-decision-uses-${esc(v.id)}"><summary>Aplicações e bloqueios nesta demanda (${(v.uses||[]).length})</summary>${(v.uses||[]).length?`<ul>${v.uses.map(u=>`<li>${u.demand_id?`<a href="${esc(demandHref(u.demand_id))}">Demanda</a> · `:''}${esc(date(u.at))} · ${esc(u.result)}${u.reason?`<p>${esc(u.reason)}</p>`:''}${u.evidence?incidentEvidenceHTML(u.evidence):''}</li>`).join('')}</ul>`:'<p>Nenhuma aplicação registrada nesta demanda. Registrar a decisão não inicia execução nem retoma a demanda.</p>'}</details>`+
    (v.uses_truncated?`<p>Histórico parcial: ${esc((v.uses||[]).length)} de ${esc(v.uses_total)} aplicações nesta demanda. As demais permanecem nas execuções.</p>`:'')+
    (v.can_revoke&&can('demands.decide')?`<div class="px-row"><button type="button" class="px-btn px-btn--sm" data-revoke-exact="${esc(v.id)}">Revogar decisão</button></div>`:'')+'</article>';
}
function exactDecisionsHTML(v){
  if(v?.preexisting_decisions_error)return `<p role="alert">${esc(v.preexisting_decisions_error)}</p>`;
  const x=v?.preexisting_decisions;if(!x)return '';
  if(!x.items?.length&&!x.legacy?.length&&!x.options?.length&&!x.problems?.length)return '';
  return `<section class="px-panel" aria-labelledby="exact-decisions-title"><header class="px-panel__head"><h3 class="px-panel__title" id="exact-decisions-title">Decisões sobre falhas observadas</h3></header><div class="px-panel__body px-stack">`+
    '<p>A decisão vale somente para a falha e o contexto identificados. Falha nova, teste alterado, ambiente diferente, expiração ou revogação impedem o reuso. O resultado original continua registrado; os demais bloqueios e verificações permanecem.</p>'+
    (x.legacy||[]).map(it=>`<article><h4>Decisão legada não delimitada</h4><p>${esc(it.problem)}</p><p>${esc(it.action_label)}${it.by?` · ${esc(it.by)} · ${esc(date(it.at))}`:''}</p><p>O histórico não identifica um caso canônico e não concede dispensa por caso. Delimite uma nova decisão a partir de evidência completa; nomes antigos não são convertidos em IDs.</p></article>`).join('')+
    (x.uses_window_limited?'<p>As aplicações abaixo abrangem as 200 verificações mais recentes com decisões nesta demanda. Os totais contam somente essa janela; o histórico completo permanece nas execuções.</p>':'')+
    (x.items||[]).map(exactDecisionItemHTML).join('')+
    (x.items_truncated?`<p>Histórico parcial: ${esc(x.items.length)} de ${esc(x.items_total)} decisões relevantes. Os registros anteriores permanecem preservados.</p>`:'')+
    (x.options_limited?'<p>Mostrando até 128 observações elegíveis. A lista não comprova ausência de outras falhas; consulte as execuções completas.</p>':'')+
    (x.can_create&&can('demands.decide')?`<button type="button" class="px-btn" data-create-exact="${esc(v.demand.id)}">Delimitar decisão humana</button>`:'')+
    (!x.options?.length?'<p>Nenhuma observação completa elegível para uma nova decisão. Consulte as provas e execuções; ausência de evidência não autoriza ignorar a falha.</p>':'')+'</div></section>';
}
const exactRequestID=()=>Array.from(crypto.getRandomValues(new Uint8Array(16)),b=>b.toString(16).padStart(2,'0')).join('');
function exactDecisionForm(d,x,options={}){
  if(!x.can_create||!can('demands.decide'))return;
  const host=options.root||modal,render=options.render||formDialog;
  let requestID=exactRequestID();
  const optionsHTML=()=>'<option value="">Escolha a observação</option>'+(x.options||[]).map((o,k)=>`<option value="${k}">${esc(o.check+' · '+o.name+' · '+o.commit_sha)}</option>`).join('');
  render('Delimitar decisão humana',esc(d.title),
    '<div data-exact-current role="status"></div><p>Confirme a evidência, o efeito, o prazo e o alcance. Registrar esta decisão não retoma a demanda nem substitui a aprovação da proposta ou da regra. Depois, confirme o tratamento do problema na decisão da demanda.</p>'+
    `<p>Produto: ${esc(x.product||d.product?.name||'Produto desta demanda')} · Tipo: ${esc(x.kind_label||'tipo desta demanda')}.</p>`+
    select('Problema declarado','item',[['','Escolha o problema'],...(x.problems||[]).map(p=>[String(p.item),p.problem])],'')+
    `<label class="field"><span>Observação canônica</span><select name="observation">${optionsHTML()}</select></label><div data-exact-evidence></div>`+
    select('Tratamento','action',[['','Escolha o tratamento'],['ignore','Tratar a falha delimitada fora da demanda'],['resolve','Resolver nesta demanda; falta comprovar']],'')+
    select('Alcance','scope',[['demand','Somente esta demanda'],...(x.can_product?[['product','Demandas deste produto e do mesmo tipo, no mesmo contexto']]:[])],'demand')+
    '<div data-exact-baseline hidden></div><div data-exact-effect role="status"></div>'+
    field('Válida até (horário local, no máximo 90 dias)','expires_at','','','datetime-local')+
    field('Responsável pela revisão','reviewer','','Nome da pessoa responsável')+area('Motivo e condição de revisão','reason','','Explique o efeito aceito e quando revisar esta decisão.')+
    '<p>A decisão anterior deve ser revogada antes da renovação ou revisão, mesmo quando expirada. O novo registro mantém o vínculo e o histórico anterior.</p>',async fd=>{
      if(!x.can_create)throw new Error('A demanda não tem observação elegível para outra decisão. Feche e confira o estado atual.');
      const raw=String(fd.get('observation')||''),item=String(fd.get('item')||''),o=raw===''?null:x.options[Number(raw)],action=String(fd.get('action')||''),scope=String(fd.get('scope')||'');
      if(!o||item===''||!x.problems.some(p=>String(p.item)===item&&p.checks.includes(o.check)))throw new Error('Escolha o problema e uma observação da verificação que ele cita.');
      if(!['ignore','resolve'].includes(action)||!['demand','product'].includes(scope))throw new Error('Escolha o tratamento e o alcance.');
      if(o.resolution_only&&(action!=='resolve'||scope!=='demand'))throw new Error('A renovação ou redefinição da obrigação só permite resolver nesta demanda.');
      if(scope==='product'&&(!x.can_product||!o.reusable||action!=='ignore'))throw new Error('Esta observação ou este tratamento não permite alcance entre demandas.');
      const until=new Date(String(fd.get('expires_at')||'')),reason=String(fd.get('reason')||'').trim(),reviewer=String(fd.get('reviewer')||'').trim();
      if(!Number.isFinite(+until)||+until<=Date.now()||+until>Date.now()+90*86400000||!reason||!reviewer)throw new Error('Informe prazo futuro de até 90 dias, motivo e responsável pela revisão.');
      const baseline=scope==='product'?String(fd.get('baseline_run_id')||''):'';
      if(scope==='product'&&!(o.baseline_run_ids||[]).includes(baseline))throw new Error('Escolha a prova comparável no baseline.');
      const data={request_id:requestID,fingerprint:x.fingerprint,item:Number(item),run_id:o.run_id,check:o.check,case_id:o.case_id||'',whole_check:!!o.whole_check,baseline_run_id:baseline,replaces:o.replaces||'',action,scope,expires_at:until.toISOString(),reason,reviewer};
      try{if(options.submit)await options.submit(data);else{const result=await send('/demands/'+encodeURIComponent(d.id)+'/preexisting/decisions',data);toast(result.message);}}
      catch(err){
        if(err.status===409&&err.response?.decisions){
          x=err.response.decisions;requestID=exactRequestID();
          $('[data-exact-current]',host).innerHTML='<p>A declaração ou suas decisões mudou. Seu motivo e prazo foram preservados. Confira o estado atual e selecione novamente a observação antes de confirmar.</p>'+(x.items||[]).map(exactDecisionItemHTML).join('');
          const problem=$('[name=item]',host);problem.innerHTML='<option value="">Escolha o problema</option>'+(x.problems||[]).map(p=>`<option value="${p.item}">${esc(p.problem)}</option>`).join('');problem.value='';
          const choice=$('[name=observation]',host);choice.innerHTML=optionsHTML();choice.value='';choice.onchange();choice.focus();
        }
        throw err;
      }
    },options.submit?'Preparar decisão na sala':'Registrar decisão delimitada');
  const observation=$('[name=observation]',host),action=$('[name=action]',host),scope=$('[name=scope]',host),item=$('[name=item]',host);
  const sync=()=>{
    const o=observation.value===''?null:x.options[Number(observation.value)],product=scope.value==='product';
    if(o?.resolution_only){action.value='resolve';scope.value='demand';}
    for(const opt of action.options)if(opt.value==='ignore')opt.disabled=!!o?.resolution_only;
    $('[data-exact-evidence]',host).innerHTML=o?exactDecisionContextHTML(o)+(o.resolution_only?'<p>Renova ou redefine a obrigação a partir da observação selecionada, substituindo uma decisão previamente revogada. Não declara resolução. Nenhum teste é aceito ou dispensado: exige nova execução posterior completa para comprovar a recuperação.</p>':''):'';
    for(const opt of scope.options)if(opt.value==='product')opt.disabled=!x.can_product||!o?.reusable||action.value!=='ignore';
    if(product&&(!x.can_product||!o?.reusable||action.value!=='ignore'))scope.value='demand';
    const baseline=$('[data-exact-baseline]',host);baseline.hidden=scope.value!=='product';
    baseline.innerHTML=baseline.hidden?'':select('Prova comparável no baseline','baseline_run_id',[['','Escolha a prova'],...(o.baselines||[]).map(e=>[e.run_id,e.stage+' · '+e.commit_sha+' · '+date(e.at)])],'')+(o.baselines||[]).map(e=>incidentEvidenceHTML(e)).join('');
    $('[data-exact-effect]',host).innerHTML=action.value==='resolve'?'<p>A correção entra no escopo quando o tratamento do problema for confirmado. Resolver não significa resolvido: só evidência posterior completa e equivalente comprova recuperação.</p>':action.value==='ignore'?`<p>${o?.whole_check?'A verificação inteira sem granularidade ficará explicitamente abrangida, somente nesta demanda e candidato. Equivalência do ambiente não comprovada: aceite manual, sem reuso entre demandas.':'Somente o caso, assinatura e contexto mostrados podem ser abrangidos.'} ${scope.value==='product'?'O alcance foi estendido explicitamente às demandas do mesmo produto e tipo; exige baseline comparável.':'O alcance é somente esta demanda.'} Falhas novas fora deste alcance, timeout e execução incompleta continuam bloqueando.</p>`:'';
  };
  observation.onchange=action.onchange=scope.onchange=sync;
  item.onchange=()=>{const p=x.problems.find(p=>String(p.item)===item.value);for(const opt of observation.options)if(opt.value!=='')opt.disabled=!p?.checks.includes(x.options[Number(opt.value)].check);observation.value='';sync();};
  for(const name of ['item','observation','action','scope','expires_at','reviewer','reason'])$('[name='+name+']',host).required=true;
  $('[name=reason]',host).maxLength=1000;$('[name=reviewer]',host).maxLength=1000;item.onchange();
}
function revokeExactDecision(d,v){
  if(!v.can_revoke||!can('demands.decide'))return;
  formDialog('Revogar decisão delimitada',esc(v.scope_label),exactDecisionItemHTML({...v,can_revoke:false})+area('Motivo da revogação','reason',''),async fd=>{
    const reason=String(fd.get('reason')||'').trim();if(!reason)throw new Error('Informe o motivo da revogação.');
    try{const result=await send('/demands/'+encodeURIComponent(d.id)+'/preexisting/decisions/'+encodeURIComponent(v.id)+'/revoke',{revision:v.revision,reason});toast(result.message);}
    catch(err){if(err.status===409&&err.response?.decision){v=err.response.decision;throw new Error('A decisão mudou: '+v.status_label+'. O motivo foi preservado; feche e confira o estado atual.');}throw err;}
  },'Revogar decisão');
  $('[name=reason]',modal).required=true;
}
function bindExactDecisions(root,d){
  $$('[data-create-exact]',root).forEach(b=>b.onclick=async()=>{b.disabled=true;try{exactDecisionForm(d,await request('/demands/'+encodeURIComponent(d.id)+'/preexisting/decisions'));}catch(err){toast(err.message);}finally{b.disabled=false;}});
  $$('[data-revoke-exact]',root).forEach(b=>b.onclick=()=>{const v=state.detail?.preexisting_decisions?.items.find(v=>v.id===b.dataset.revokeExact);if(v)revokeExactDecision(d,v);});
}
function coordinatorView(){
  // #/coordenador/autorizacoes (the link of an action of the coordinator in a history) opens the tab.
  if(hashParts()[1]==='autorizacoes'){coordTab='policies';history.replaceState(null,'','#/coordenador');}
  if(!can('coordinator.manage'))return ownerPoliciesView();
  const v=state.coordinator;
  if(!v){$('#content').innerHTML=head('Coordenador','')+pxNotice('Não foi possível carregar o coordenador agora.','alert',' px-banner--fail');return;}
  const shadow=v.mode==='shadow'||v.mode==='auto',words=v.modes||{};
  const opt=m=>pxOption('mode',m,esc(words[m]?.label||m),esc((words[m]?.then||'')+(m==='auto'?' '+(v.policies_acting?count(v.policies_acting,'autorização ativa age sozinha hoje.','autorizações ativas agem sozinhas hoje.'):'Sem autorização ativa: na prática, só recomenda.'):'')),v.mode===m?'checked':'');
  // The three modes side by side and the ceilings folded: the tabs stay in view at 1280x720.
  const mode=`<form id="coord-form" class="px-stack">`+
    `<div class="coord-modes coord-modes--3" role="radiogroup" aria-label="Modo do coordenador">${opt('off')}${opt('shadow')}${opt('auto')}</div>`+
    (v.ready?'':pxNotice(esc(v.missing),'alert'))+
    `<details class="px-more" data-more="coord-limits"><summary>${icon('chev')}Tetos e limite: ${esc(v.per_demand)} por demanda por dia, ${esc(v.per_hour)} por hora, ${esc(v.minutes)} min por análise; sozinho, até ${esc(v.actions_per_demand)} ações por demanda e ${esc(v.actions_per_day)} por dia</summary><div class="coord-limits">`+
      pxField('Coordenações por demanda por dia',id=>`<input class="px-input" id="${id}" type="number" name="per_demand" min="1" max="100" value="${esc(v.per_demand)}" required>`,'Passado o teto, a parada segue sem diagnóstico.')+
      pxField('Coordenações por hora, em toda a instalação',id=>`<input class="px-input" id="${id}" type="number" name="per_hour" min="1" max="1000" value="${esc(v.per_hour)}" required>`,'')+
      pxField('Limite de cada análise (min)',id=>`<input class="px-input" id="${id}" type="number" name="minutes" min="1" max="120" value="${esc(v.minutes)}" required>`,'Contado do início de cada análise: a parada espera na fila o tempo que for preciso até uma conta ficar livre. O aviso da parada espera o diagnóstico até 2 min.')+
      pxField('Ações sozinho por demanda',id=>`<input class="px-input" id="${id}" type="number" name="actions_per_demand" min="1" max="20" value="${esc(v.actions_per_demand)}" required>`,'Somando todas as autorizações. Passado o teto, a demanda espera uma pessoa.')+
      pxField('Ações sozinho por dia, em toda a instalação',id=>`<input class="px-input" id="${id}" type="number" name="actions_per_day" min="1" max="1000" value="${esc(v.actions_per_day)}" required>`,'')+
    `</div></details>`+
    // The ladder of the installation (Settings.Ladder): the products that set none use it; and the
    // notifications on the devices, which follow the ladder.
    `<details class="px-more" data-more="coord-ladder"><summary>${icon('chev')}Escada padrão e avisos no aparelho: ${v.ladder?'escada própria':'tempos padrão'}, no máximo 1 aviso a cada ${esc(v.push_every)} min por pessoa, resumo às ${esc(v.push_morning)}</summary><div class="px-stack coord-ladder">`+
      `<p class="px-muted">Quando cada degrau da escada é chamado nos produtos que não definem tempos próprios (Produtos, Editar, Quem responde). Vazio: o tempo padrão, em cinza. 0: sem esse degrau.</p>`+
      `<div class="coord-ladder__table">${ladderTable(v.ladder,v.ladder_default,'Minutos depois da parada em que cada degrau é chamado.')}</div>`+
      `<div class="coord-limits">`+
      pxField('Avisos no aparelho por pessoa: no máximo 1 a cada (min)',id=>`<input class="px-input" id="${id}" type="number" name="push_every" min="2" max="240" value="${esc(v.push_every)}" required>`,'O que chegar nesse intervalo vem junto no aviso seguinte. Nada se perde.')+
      pxField('Resumo da manhã',id=>`<input class="px-input" id="${id}" type="time" name="push_morning" value="${esc(v.push_morning)}" required>`,'No fuso da instalação, uma vez por dia, para quem tem perguntas abertas e não está ausente.')+
    `</div></div></details>`+modelSettingsHTML(v)+chatSettingsHTML(v)+`<div class="px-row"><p class="px-field__error" id="coord-error" role="alert"></p><button type="submit" class="px-btn px-btn--primary">Salvar</button></div></form>`;
  const audit=state.chatAudit&&(v.chat_ready||state.chatAudit.chats.length)?state.chatAudit:null,tabList=audit?[...coordTabs,['chats','Conversas']]:coordTabs;
  if(!tabList.some(([k])=>k===coordTab))coordTab='recent';
  const tabs=`<div class="px px-tabs" id="coord-tabs" role="tablist" aria-label="O que o coordenador fez">${tabList.map(([k,n])=>`<button type="button" class="px-tab" role="tab" id="coord-tab-${k}" data-tab="${k}" aria-controls="coord-panel-${k}" aria-selected="${k===coordTab}" tabindex="${k===coordTab?0:-1}">${esc(n)}<span class="px-tab__count">${esc(k==='response'?(v.response?.by_step||[]).reduce((n,r)=>n+r.answered,0):k==='chats'?audit.chats.length:k==='policies'?(state.policies?.items.length??0):k==='recent'?v.recent.filter(r=>r.state==='waiting').length:k==='recurring'?registryCount(v):(v[k]||[]).length)}</span></button>`).join('')}</div>`;
  const panel=(k,html)=>`<section class="px detail-panel" role="tabpanel" id="coord-panel-${k}" aria-labelledby="coord-tab-${k}"${k===coordTab?'':' hidden'}>${html}</section>`;
  const demandLink=(id,title,ref)=>`<a href="${esc(demandHref(id))}">${ref?'#'+esc(ref)+' · ':''}${esc(title)}</a>`;
  const table=(cols,rows)=>`<div class="list-scroll"><table class="px-table"><thead><tr>${cols.map(c=>`<th scope="col">${esc(c)}</th>`).join('')}</tr></thead><tbody>${rows}</tbody></table></div>`;
  // The stops that already waited when the coordinator was turned on get no analysis by themselves:
  // a person asks for them here.
  const waiting=shadow&&v.ready&&v.waiting?`<div class="policy-new"><p class="px-muted">${esc(count(v.waiting,'parada espera','paradas esperam'))} uma pessoa sem análise do coordenador: ${v.waiting===1?'parou':'pararam'} antes de ele ser ligado, ou a análise não saiu.</p><button type="button" class="px-btn" id="coord-waiting">${icon('compass')}${v.waiting===1?'Analisar esta parada':'Analisar as '+esc(v.waiting)+' paradas'}</button></div>`:'';
  const recN=k=>v.recent.filter(r=>r.state===k).length,recWait=recN('waiting'),recRun=recN('progress'),recDone=recN('handled'),recRows=v.recent.filter(r=>coordHandled||r.state!=='handled');
  const recBar=v.recent.length?`<div class="policy-new"><p class="px-muted">${esc([recWait?count(recWait,'aguarda decisão','aguardam decisão'):'Nenhuma aguarda decisão',recRun?recRun+' em andamento':'',recDone?count(recDone,'já tratada','já tratadas'):''].filter(Boolean).join(' · '))}</p>${recDone?`<button type="button" class="px-btn px-btn--sm" id="coord-handled" aria-pressed="${coordHandled}">${coordHandled?'Ocultar':'Mostrar'} ${recDone===1?'a já tratada':'as '+esc(recDone)+' já tratadas'}</button>`:''}</div>`:'';
  const recent=waiting+recBar+(v.recent.length?(!recRows.length?pxNotice('Nenhuma recomendação espera decisão agora. As já tratadas estão recolhidas.'):table(['Quando','Demanda','Tipo de parada','Recomendação','O que foi decidido','Decidir daqui'],recRows.map(r=>`<tr${r.auto?' class="is-auto"':''}><td class="nowrap">${esc(date(r.created_at))}</td><th scope="row">${demandLink(r.demand_id,r.title,r.ref)}<span class="px-table__sub">${esc(r.product)}</span></th><td>${esc(r.situation)}</td><td>${esc(r.recommendation)}${r.rule?`<span class="px-table__sub">${esc(r.rule)}</span>`:''}${r.answered?`<span class="px-table__sub">${esc(r.answered)}</span>`:''}${r.reevaluated?`<span class="px-table__sub">${esc(r.reevaluated)}</span>`:''}</td><td><span class="px-tag coord-state coord-state--${esc(r.state)}">${esc(r.state_label)}</span><span class="coord-decided">${r.auto?pxMark(true)+' ':''}${esc(r.decided)}</span></td><td class="nowrap">${recMenuHTML(v,r)}</td></tr>`).join(''))):
    pxNotice(shadow?'Nenhuma parada analisada ainda. Cada parada que espera uma pessoa aparece aqui com o que o coordenador recomendou e o que foi decidido.':'O coordenador está desligado. Escolha “Só recomenda” para ver aqui o que ele recomenda a cada parada.'));
  const criterion='Para autorizar o coordenador a agir sozinho num tipo de parada, a referência é 90 % de concordância em pelo menos 20 casos decididos por pessoas. O que ele fez sozinho, com autorização, e as paradas respondidas por regra, sem modelo (prova confirmada), ficam em colunas à parte e não entram na conta. Aqui é só informação: nada muda sozinho.';
  // The cases decided by people split by who answered: an agent account or the model.
  const by=(n,ok,pct)=>n?`${esc(ok)} de ${esc(n)} · ${esc(pct)} %`:'Sem casos';
  const agreement=pxText(criterion+' As colunas “Respondidas pelo agente” e “Respondidas pelo modelo” separam os mesmos casos por quem analisou: confira a do modelo antes de deixá-lo agir com autorização.')+(v.agreement.length?table(['Tipo de parada','Decididas por pessoas','Coincidiu','Concordância','Respondidas pelo agente','Respondidas pelo modelo','Feitas pelo coordenador sozinho (autorização ou confiança plena)','Respondidas por regra, sem modelo'],v.agreement.map(a=>`<tr><th scope="row">${esc(a.situation)}</th><td>${esc(a.cases)}</td><td>${esc(a.agreed)}</td><td>${a.cases?esc(a.percent)+' %':'Sem casos'}${a.enough?' <span class="px-tag">Atende ao critério</span>':''}</td><td>${by(a.agent_cases,a.agent_agreed,a.agent_percent)}</td><td>${by(a.model_cases,a.model_agreed,a.model_percent)}</td><td>${esc(a.auto)}</td><td>${esc(a.rule||0)}</td></tr>`).join('')):
    pxNotice('Nenhuma decisão registrada depois de uma recomendação ainda. A concordância conta cada parada decidida com um diagnóstico pronto.'));
  // The causes counted by the controller (one item per cause, not per text of the model), the
  // proposals of a change of the registration and the stops decided again by a later change.
  const recurring=recurringHTML(v,table,demandLink);
  const stop=v.mode==='auto'?'<button type="button" class="px-btn px-btn--sm px-btn--danger" id="coord-stop">Parar as ações sozinho</button>':'';
  $('#content').innerHTML=`<div class="px">`+head('Coordenador',v.mode==='auto'?'Analisa as paradas que esperam uma pessoa e recomenda o que fazer. Aplica sozinho só o que tem uma autorização gravada por uma pessoa; o resto espera quem decide.':'Analisa as paradas que esperam uma pessoa e recomenda o que fazer. Ele só recomenda: quem decide continua decidindo.')+
    coordHealthHTML(v.health)+
    pxPanel('coord-mode-panel','Modo','',`<span class="px-tag${v.mode==='auto'?' px-tag--strong':''}">${esc(words[v.mode]?.label||'')}</span>${stop}`,mode)+trustPanelHTML(state.trust)+tabs+
    panel('recent',recent)+panel('policies',policiesHTML(state.policies))+panel('agreement',agreement)+panel('recurring',recurring)+panel('response',responseHTML(v.response,table))+(audit?panel('chats',chatAuditHTML(audit,table)):'')+`</div>`;
  $$('[data-chat-audit]').forEach(b=>b.onclick=()=>chatAuditDialog(b.dataset.chatAudit));
  const nav=$('#coord-tabs'),show=(k,focus)=>{coordTab=k;$$('[role=tab]',nav).forEach(t=>{const on=t.dataset.tab===k;t.setAttribute('aria-selected',on);t.tabIndex=on?0:-1;if(on&&focus)t.focus();});tabList.forEach(([x])=>$('#coord-panel-'+x).hidden=x!==k);};
  $$('[role=tab]',nav).forEach(t=>t.onclick=()=>show(t.dataset.tab));
  nav.onkeydown=e=>{const ts=$$('[role=tab]',nav),i=ts.indexOf(document.activeElement),to={ArrowRight:i+1,ArrowLeft:i-1,Home:0,End:ts.length-1}[e.key];if(i<0||to==null)return;e.preventDefault();show(ts[(to+ts.length)%ts.length].dataset.tab,true);};
  bindPolicies($('#coord-panel-policies'),state.policies);
  bindRecMenus($('#coord-panel-recent'),v);
  bindRegistry($('#coord-panel-recurring'),v.proposals,v.recurring);
  bindTrust(state.trust);
  bindCoordModel();
  const handled=$('#coord-handled');if(handled)handled.onclick=()=>{coordHandled=!coordHandled;coordinatorView();$('#coord-handled')?.focus({preventScroll:true});};
  const saved={shadow:'Coordenador em “Só recomenda”: toda ação espera uma pessoa.',auto:'Coordenador em “Age com autorização”.',off:'Coordenador desligado.'};
  // "Parar as ações sozinho": back to "Só recomenda" in one click; only the mode changes.
  const stopBtn=$('#coord-stop');
  if(stopBtn)stopBtn.onclick=async()=>{stopBtn.disabled=true;try{await send('/coordinator',{mode:'shadow'},'PUT');toast('O coordenador parou de agir sozinho. As autorizações ficam guardadas; ele só recomenda.');await refresh();}catch(x){toast(x.message)}finally{stopBtn.disabled=false}};
  const waitBtn=$('#coord-waiting');
  if(waitBtn)waitBtn.onclick=async()=>{
    const n=v.waiting,acts=v.mode==='auto'&&v.policies_acting;
    const ok=await confirmDialog({title:n===1?'Analisar a parada que já espera?':`Analisar as ${n} paradas que já esperam?`,
      text:['O coordenador lê cada uma e recomenda o que fazer. Cada análise é uma execução na conta com o papel Coordenação, uma de cada vez, e uma parada nova passa na frente.',
        `Valem os tetos: ${v.per_demand} por demanda por dia e ${v.per_hour} por hora em toda a instalação. O que passar do teto fica para um novo clique.`,
        acts?'O modo é “Age com autorização”: uma autorização ativa vale também para estas paradas, e o coordenador pode agir sozinho nelas.':'Nada é decidido por ele: cada recomendação espera uma pessoa.'],
      button:'Analisar'});
    if(!ok)return;
    waitBtn.disabled=true;
    try{const r=await send('/coordinator/waiting',{});
      toast(`${count(r.queued,'parada foi','paradas foram')} para análise. As recomendações aparecem aqui à medida que ficam prontas.${r.left?` ${count(r.left,'ficou','ficaram')} de fora: ${r.reason}.`:''}`);await refresh();}
    catch(x){toast(x.message)}finally{waitBtn.disabled=false}
  };
  $('#coord-form').onsubmit=async e=>{
    e.preventDefault();const f=e.target,fd=new FormData(f),b=$('[type=submit]',f),err=$('#coord-error');err.textContent='';
    // Turning on "Age com autorização" says what changes and how many authorizations act by now.
    if(fd.get('mode')==='auto'&&v.mode!=='auto'){
      const n=v.policies_acting;
      const ok=await confirmDialog({title:'Deixar o coordenador agir com autorização?',
        text:['A partir de agora, numa parada que casa com uma autorização gravada por uma pessoa, o coordenador aplica a ação sozinho, sem esperar, e registra no histórico da demanda quem autorizou.',
          n?`Hoje ${n===1?'1 autorização ativa age sozinha':n+' autorizações ativas agem sozinhas'}. As outras paradas continuam esperando uma pessoa, como hoje.`:'Hoje nenhuma autorização ativa age sozinha: na prática nada muda até alguém gravar uma.',
          'Aprovar ou devolver proposta, regra de negócio, demanda ligada, cancelar, mover e triagem continuam sempre com uma pessoa. Para voltar atrás, “Parar as ações sozinho” volta para “Só recomenda” num clique.'],
        button:'Agir com autorização'});
      if(!ok)return;
    }
    b.disabled=true;
    const ladder=ladderData(f);
    // The model of the coordinator goes only when one is configured (its fields are disabled otherwise).
    const model=v.model_configured?{answerer:String(fd.get('answerer')||''),model_acts:fd.get('model_acts')==='on',model_daily_cost:Number(fd.get('model_daily_cost')),code_per_hour:Number(fd.get('code_per_hour'))}:{};
    try{const r=await send('/coordinator',{...model,mode:fd.get('mode'),per_demand:Number(fd.get('per_demand')),per_hour:Number(fd.get('per_hour')),minutes:Number(fd.get('minutes')),actions_per_demand:Number(fd.get('actions_per_demand')),actions_per_day:Number(fd.get('actions_per_day')),...(ladder?{ladder}:{ladder_default:true}),push_every:Number(fd.get('push_every')),push_morning:String(fd.get('push_morning')||''),chat:{per_user:Number(fd.get('chat_per_user')),per_hour:Number(fd.get('chat_per_hour')),minutes:Number(fd.get('chat_minutes')),history_kib:Number(fd.get('chat_history_kib')),retention_days:Number(fd.get('chat_retention_days')),...(v.model_configured?{answerer:String(fd.get('chat_answerer')||'')}:{})}},'PUT');
      toast(saved[r.mode]||saved.off);await refresh();}
    catch(x){err.textContent=x.message}finally{b.disabled=false}
  };
}
// Which commit the repository guidance (.praxis) of a run came from.
function guidanceLine(g){
  if(!g)return '';
  const commit=esc((g.commit||'').slice(0,12));
  const what=g.found?`.praxis do commit ${commit}${g.skills?.length?` · skills: ${esc(g.skills.join(', '))}`:''}`:`sem pasta .praxis no commit ${commit}`;
  return `<div class="run-meta mono" title="${esc((g.warnings||[]).join('\n'))}">Orientação: ${what}${g.target?' · branch de destino':''}${g.warnings?.length?` · ${g.warnings.length} aviso(s)`:''}</div>`;
}
// Next step of a demand (Praxis 2 DS, ProximoPasso): whose move it is, what is missing and the
// action, written by the panel from the state, never from the text of an agent. The family, the
// wait and the actions come from the card of the demand in GET /board (cardOf); without the card
// (the board did not load) the step is neutral: the name of the status and the actions the demand
// allows by itself (pageActs). nextStep(d,c) gives {sit,title,text,actions,used,hasError}: title is
// text, text is HTML already escaped, each action is {act,label,primary} (runNext opens it),
// {href,external} (a page of the panel, or the PR) or {screen} (the screen of the agent at work);
// used lists the actions of the card it offers, which "Mais ações" leaves out. The board, the list
// and "Sua vez" show the same buttons with nextButtons and bindNext, given the demand and its runs
// (GET /demands/{id}): the proposal dialog reads its versions from the runs.
const stageThe={analysis:'a análise',development:'o desenvolvimento',testing:'os testes',review:'a homologação',publish:'a publicação'};
// "de" with the article of the stage: "as tentativas automáticas do desenvolvimento".
const stageOfThe={analysis:'da análise',development:'do desenvolvimento',testing:'dos testes',review:'da homologação'};
const stageWho={analysis:'A análise',development:'O desenvolvimento',testing:'O teste',review:'A homologação',publish:'A publicação'};
const count=(n,one,many)=>`${n} ${n===1?one:many}`;
// How long ago, kept current by tick (data-wait).
const waitSpan=iso=>{const t=Date.parse(iso);return isNaN(t)?'':`<span data-wait="${esc(iso)}">${esc(waitText(now()-t))}</span>`;};
// The actions a demand allows by its own state, for when its card is missing: what the page
// offered before the card existed, and the decision of each stop. The server checks each again.
function pageActs(d){
  const st=d.status,limit=st==='failed'&&!!(d.cycle_limit||d.impasse||/^Limite de ciclos atingido/.test(d.error||'')),open=!['cancelled','pr_open','closed','merged','pr_abandoned'].includes(st),out=[];
  if(contractWaits(d))out.push('answer_contract');
  else if(st==='awaiting_approval'&&d.proposal)out.push('approve_proposal','return_proposal');
  if(st==='rule_blocked'&&d.rule_block)out.push('accept_rule','convert_rule');
  if(st==='link_pending'&&d.link&&!d.link.decision)out.push(...(linkCreatable(d)?['create_link']:[]),'skip_link');
  if(st==='preexisting_pending'&&preUndecided(d).length)out.push('decide_preexisting');
  if(st==='unverifiable_pending'&&unvUndecided(d).length)out.push('decide_unverifiable');
  if(st==='prerequisites_pending'&&d.prerequisites?.state==='pending')out.push('recheck_prerequisites');
  if(limit)out.push('cycles');
  if(['failed','paused','waiting_agent'].includes(st)&&!limit)out.push('retry','guide');
  if(['running','queued','waiting_agent'].includes(st))out.push('pause');
  if(open&&st!=='running')out.push('move');
  if(open)out.push('cancel');
  return out;
}
// The actions of the card the identity may take (the routes check the same permissions).
const demandActs=(d,c)=>(c?c.actions:pageActs(d)).filter(a=>can(actionPerm(a)));
const actLabel=(a,d,c)=>a==='retry'?((c?c.paused:d.status==='paused')?'Liberar':d?.recovery?.stop&&d.status==='failed'?'Tentar de novo agora':'Retomar'):a==='cycles'&&(c?c.attention?.kind==='impasse':d.impasse)?'Decidir o impasse':a==='move'&&(c?.kind||d?.kind)==='test'?'Encerrar o teste':actionNames[a]||a;
// With a recommendation of the coordinator for the stop (the card brings it), the step cites it; when
// it is safe and the person may apply it, its main action is to apply it and the second, to read the
// diagnosis (Praxis 2 DS, ProximoPasso). The decision of the stop stays in Agora as before.
// With it, the sentence keeps only the fact and the recommendation: the generic advice of the stop
// would tell another thing beside it. A summary of a person's stop says only that it is there.
function nextStep(d,c){
  const step=stepOf(d,c),v=state.detail?.demand.id===d.id?state.detail.coordination:null;
  const human=v?.state==='ready'&&v.risk==='human';
  if(!c?.attention||(!c.recommendation&&!human))return step;
  const fact=stopFact(d,c);
  if(fact){
    const lead=['awaiting_approval','rule_blocked','link_pending','preexisting_pending','unverifiable_pending','prerequisites_pending','impasse'].includes(c.attention.kind)?'Esperando você':'Parada';
    step.text=fact+(c.waiting_since?` ${lead} há ${waitSpan(c.waiting_since)}.`:'')+(step.noPerm?' A sua conta não tem permissão para esta ação.':'');
  }
  if(!c.recommendation){
    step.text+=c.attention.kind==='awaiting_approval'?' O coordenador resumiu a proposta e os pontos de atenção.':' O coordenador resumiu a parada e os pontos de atenção.';
    return step;
  }
  step.text+=' '+esc(c.recommendation);
  if(c.risk==='safe'&&v?.state==='ready'&&v.risk==='safe'&&!v.outcome&&can(v.permission)){
    step.used=step.used.filter(a=>decisionActs.includes(a));
    step.actions=[{act:'apply_advice',label:'Aplicar recomendação',primary:true},{act:'see_advice',label:'Ver o diagnóstico'}];
  }
  return step;
}
// stopFact is what stopped, in one short clause, for the step that cites the coordinator.
function stopFact(d,c){
  const s=stageOf(d,c),the=stageThe[s]||stageLabel(s),n=preUndecided(d).length;
  switch(c.attention.kind){
    case 'prerequisites_pending':return 'Faltam pré-requisitos: um arquivo solicitado ou uma base a resolver (cadastro, cofre ou acesso).';
    case 'awaiting_approval':return contractWaits(d)?'A análise entregou o contrato: perguntas para responder de uma vez.':'A análise entregou a proposta.';
    case 'rule_blocked':return (d.rule_block?.stage||s)==='review'?'A homologação viu mudança de regra de negócio além da correção.':'A correção muda regra de negócio, segundo a análise.';
    case 'link_pending':return `O pedido também exige mudança em ${esc(d.link?.product_name||'outro produto')}.`;
    case 'preexisting_pending':return `${esc(preWho(d))} encontrou ${n>1?'problemas que já existiam':'um problema que já existia'} antes desta demanda.`;
    case 'unverifiable_pending':return `${esc(unvWho(d))} declarou ${unvUndecided(d).length>1?'critérios que a plataforma não tem':'um critério que a plataforma não tem'} como verificar.`;
    case 'impasse':return 'As etapas pedem coisas que não cabem juntas.';
    case 'cycle_limit':return `${stageWho[s]||'A etapa'} reprovou no último ciclo permitido.`;
    case 'publish_failed':return 'O pull request não foi aberto.';
    case 'failed':return `${the.charAt(0).toUpperCase()+the.slice(1)} parou com erro.`;
  }
  return '';
}
// The PR/MR of a demand after it opens (decision 111): the engine asks the provider for its state
// every 10 minutes and the demand follows it (merged, abandoned). A person who operates demands
// may ask for the check now; a check that fails is said in the step and changes nothing else.
const prCheckable=d=>!!d.pr_url&&['pr_open','pr_abandoned'].includes(d.status);
const prCheckAct=d=>prCheckable(d)&&can('demands.operate')?[{act:'check_pr',label:'Conferir o PR agora'}]:[];
const prClosed=(d,lead)=>{const p=d.pull_request||{};return lead+(p.closed_by?' por '+p.closed_by:'')+(p.closed_at?' em '+date(p.closed_at):'');};
const prCheckProblem=d=>{const p=d.pull_request;return p?.error?` A consulta ao PR no provedor está falhando${p.error_at?' desde '+esc(date(p.error_at)):''}: ${esc(sentence(p.error))}${d.status==='pr_open'?' O Praxis repete a consulta a cada 10 minutos.':''}`:'';};
const prCheckToasts={merged:'PR concluído no provedor: a demanda saiu da espera pelo merge.',pr_abandoned:'PR abandonado no provedor, sem merge.',pr_open:'O PR continua aberto no provedor.'};
async function checkPullRequest(id,b){
  if(b)b.disabled=true;
  try{const r=await send('/demands/'+encodeURIComponent(id)+'/pull-request/check',{});toast(prCheckToasts[r.status]||'PR conferido.');await refresh()}
  catch(err){toast(err.message)}
  finally{if(b)b.disabled=false}
}
function stepOf(d,c){
  const st=c?.status||d.status,sit=situation(c,d.status),acts=demandActs(d,c),offered=c?c.actions:pageActs(d),k=c?.attention?.kind,h=c?.holder;
  const s=stageOf(d,c),the=stageThe[s]||stageLabel(s),it=c?.iteration??d.iteration,max=c?.max_iterations??d.product.max_iterations;
  const since=lead=>c?.waiting_since?` ${lead} há ${waitSpan(c.waiting_since)}.`:'';
  // want: the actions of the card this step offers, at most two, the first one primary; without
  // the permission for any of them the step says so and shows no button.
  const step=(title,text,want=[],extra=[],hasError=false)=>{
    const mine=want.filter(a=>acts.includes(a)).slice(0,2),noPerm=!mine.length&&want.some(a=>offered.includes(a));
    if(noPerm)text+=' A sua conta não tem permissão para esta ação.';
    return {sit,title,text,hasError,noPerm,used:mine,actions:[...mine.map((a,i)=>({act:a,label:a==='decide_preexisting'||a==='decide_unverifiable'?'Decidir agora':actLabel(a,d,c),primary:i===0})),...extra].slice(0,2)};
  };
  if(!c){
    const pr=d.pr_url&&['pr_open','merged','pr_abandoned'].includes(st)?[{label:st==='pr_open'?'Analisar pull request':'Ver pull request',href:safeURL(d.pr_url),external:true,primary:st==='pr_open'},...prCheckAct(d)]:[];
    return step(statusNames[st]||st,'O quadro não carregou agora, e é dele que vem a situação detalhada. As ações seguem o status da demanda.',['approve_proposal','return_proposal','accept_rule','convert_rule','create_link','skip_link','decide_preexisting','decide_unverifiable','recheck_prerequisites','cycles','retry','guide'],pr);
  }
  const n=preUndecided(d).length;
  switch(k){
    case 'prerequisites_pending':return step('Completar os pré-requisitos','Abra as pendências: cada item diz o que falta (enviar o arquivo, ajustar o cadastro ou conferir o acesso à base). Depois, peça uma nova conferência; enviar material não libera a demanda.'+since('Esperando você'),['recheck_prerequisites'],!acts.includes('recheck_prerequisites')?[{act:'view_prerequisites',label:'Ver pendências',primary:true}]:[]);
    case 'awaiting_approval':if(contractWaits(d)){const q=contractLeft(d).length;
      return step('Responder o contrato da análise',`A análise juntou ${count(q,'pergunta','perguntas')} numa parada só, com a resposta recomendada marcada. Responda tudo de uma vez ou mantenha as recomendadas: depois disso a demanda segue sem perguntar de novo.`+since('Esperando você'),['answer_contract']);}
      return step('Aprovar ou devolver a proposta',`A análise entregou a proposta. Aprove para o desenvolvimento começar ou devolva dizendo o que faltou${n?`; junto, decida ${count(n,'problema preexistente','problemas preexistentes')}`:''}.`+since('Esperando você'),['approve_proposal','return_proposal']);
    case 'rule_blocked':return step('Decidir a mudança de regra',((d.rule_block?.stage||s)==='review'?'A homologação viu mudança de regra de negócio além da correção.':'Segundo a análise, a correção muda regra de negócio (ou há dúvida).')+' Aceite ou converta em melhoria.'+since('Esperando você'),['accept_rule','convert_rule']);
    case 'link_pending':return step('Decidir a demanda ligada',`A análise declarou que o pedido também exige mudança em ${esc(d.link?.product_name||'outro produto')}. Crie a demanda ligada nesse produto ou siga sem ela.`+since('Esperando você'),['create_link','skip_link']);
    case 'preexisting_pending':return step(n?'Decidir '+count(n,'problema preexistente','problemas preexistentes'):'Decidir os problemas preexistentes',`${esc(preWho(d))} encontrou ${n>1?'problemas que já existiam':'um problema que já existia'} antes desta demanda e ${n>1?'impedem':'impede'} a entrega.`+since('Esperando você'),['decide_preexisting']);
    case 'unverifiable_pending':{const u=unvUndecided(d).length;
      return step(u?'Decidir '+count(u,'critério não verificável','critérios não verificáveis'):'Decidir os critérios não verificáveis',`${esc(unvWho(d))} declarou ${u>1?'critérios que dependem':'um critério que depende'} de algo que a plataforma não tem. Aceite (o PR sai marcado para conferência humana) ou insista, com o caminho que a etapa deve tentar.`+since('Esperando você'),['decide_unverifiable']);}
    case 'impasse':return step('Decidir o impasse','As etapas pedem coisas que não cabem juntas, e mais um ciclo não resolve: a sua orientação decide.'+since('Esperando você'),['cycles']);
    case 'cycle_limit':return step(`Limite de ciclos atingido (${it} de ${max})`,`${stageWho[s]||'A etapa'} reprovou no último ciclo permitido. Dê mais ciclos com uma orientação, mova o card ou cancele a demanda.`+since('Parada'),['cycles']);
    case 'publish_failed':return step('Retomar a publicação','O pull request não foi aberto (motivo logo abaixo). Corrija a causa e retome, ou oriente e retome.'+since('Parada'),['retry','guide']);
    case 'failed':if(d.recovery?.stop){const r=d.recovery.stop;
      // A failure of the Praxis (decision 100): for whoever administers, after the automatic re-entries.
      return step('Falha do Praxis: tentar de novo',`As tentativas automáticas ${stageOfThe[r.stage]?esc(stageOfThe[r.stage])+' ':''}acabaram: ${esc(recoveryNames[r.class]||r.class)}. Quem administra confere a causa e tenta de novo agora.${r.watch_minutes?` O Praxis confere a causa sozinho a cada ${r.watch_minutes} min e retoma a demanda quando ela passar.`:''}`+since('Parada'),['retry']);}
      return step('Retomar '+the,'A execução parou com erro (motivo logo abaixo). Oriente e retome, ou só retome se a causa já foi corrigida.'+since('Parada'),['guide','retry']);
    case 'product_disabled':{const p=can('products.manage')&&state.products.find(x=>x.id===d.product_id);
      return step('Reativar o produto '+d.product.name,'O produto está inativo: a demanda só avança quando ele for reativado no cadastro.'+(p?'':' Peça a quem administra os produtos.')+since('Parada'),[],p?[{act:'product',label:'Abrir produto',primary:true}]:[]);}
    case 'no_agent':return step('Cadastrar ou ativar uma conta de agente',esc(c.attention.reason)+(can('agents.manage')?'':' Peça a quem administra os agentes.')+since('Parada'),[],can('agents.manage')?[{label:'Abrir agentes',href:'#/agents',primary:true}]:[]);
  }
  // A wait that resolves by itself, in the words of the board: an account without use left, a shared
  // resource at its capacity.
  // The wait itself is already in the situation beside it: only what ends it.
  if(c.wait&&(st==='queued'||st==='waiting_agent'))return step('Nada depende de você agora',`A etapa (${esc(stageLabel(s).toLowerCase())}) começa sozinha ${waitEnds(c)}.`+(c.wait_kind==='environment'&&d.environment_wait?.reason?` A última conferência (${d.environment_wait.attempts}ª seguida) disse: ${esc(d.environment_wait.reason)}`:'')+since('Na fila'));
  switch(st){
    case 'running':{
      const who=h?.state==='publishing'?'O controlador':h?.agent||'Um agente',title=h?.state==='publishing'?'Abrindo o pull request':h?.state==='preparing'?`${stageLabel(s)}: preparando o ambiente`:`${stageLabel(h?.stage||s)} em andamento`;
      return step(title,(h?`${h.state==='preparing'?'O ambiente está sendo preparado':esc(who)+' trabalha'} há ${waitSpan(h.started_at)}${h.gate?` na verificação “${esc(h.gate)}”`:''}. `:'')+'Nada depende de você agora.',[],
        [...(h?.run_id?[{act:'live',run:h.run_id,label:'Acompanhar ao vivo',primary:true}]:[]),...(h?.screen&&can('screen.view')?[{screen:h.screen,label:'Ver tela',title:`${who} · ${title} · ${d.title}`}]:[])]);
    }
    case 'queued':return step('Nada depende de você agora',(c.waiting_link?`Esperando o PR da demanda ligada${c.link?.title?` “${esc(c.link.title)}”`:''}${c.link?.product?` (${esc(c.link.product)})`:''}: só então o desenvolvimento começa.`:`Na fila para ${the}: começa quando houver vaga e uma conta livre.`)+since('Na fila'));
    case 'waiting_agent':return step('Nada depende de você agora',`Aguardando uma conta livre para ${the}.`+since('Na fila'));
    case 'paused':return step('Liberar a demanda',(d.error?esc(d.error)+' ':'')+`Nenhum agente começa ${the} até alguém liberar.`+since('Em espera'),['retry'],[],true);
    case 'pr_open':{const url=c.pr_url||d.pr_url,pr=[...(url?[{label:'Analisar pull request',href:safeURL(url),external:true,primary:true}]:[]),...prCheckAct(d)];
      if(d.human_check)return step('Conferir e testar antes do merge',`${esc(humanCheckMark)}: ${count(unvAccepted(d).length,'critério não pôde ser verificado','critérios não puderam ser verificados')} pela plataforma (lista no pull request e logo abaixo). Quem tem o que falta confere; a revisão e o merge são no provedor.`+prCheckProblem(d),[],pr);
      return step('Falta o seu merge',`Testes e homologação aprovaram ${d.candidate_sha?`o commit <span class="px-mono">${esc(d.candidate_sha.slice(0,12))}</span>`:'a entrega'}. A revisão e o merge são no provedor; quando o PR for concluído lá, a demanda sai daqui sozinha.`+prCheckProblem(d),[],pr);}
    case 'merged':{const url=c.pr_url||d.pr_url;
      return step('Pull request concluído',`${esc(prClosed(d,'O pull request foi concluído no provedor'))}. A entrega está na branch <span class="px-mono">${esc(d.product.target_branch)}</span> e nada mais roda para esta demanda.`,[],url?[{label:'Ver pull request',href:safeURL(url),external:true}]:[]);}
    case 'pr_abandoned':{const url=c.pr_url||d.pr_url;
      return step('Pull request abandonado',`${esc(prClosed(d,'O pull request foi abandonado no provedor'))}, sem merge. A demanda saiu da espera pelo merge; a branch e os artefatos ficam preservados. Se o PR for reativado no provedor, confira de novo para ela voltar a aguardar o merge.`+prCheckProblem(d),[],[...(url?[{label:'Ver pull request',href:safeURL(url),external:true}]:[]),...prCheckAct(d)]);}
    case 'closed':{const m=(d.moves||[]).at(-1);
      if(d.kind==='test')return step(m?'Teste encerrado':'Teste concluído',testOutcome(d));
      return step('Concluída sem pull request',(m?`${esc(m.by)} moveu o card para Concluída em ${esc(date(m.at))}. `:'')+`A demanda terminou sem PR${d.branch?`; o que foi feito fica na branch <span class="px-mono">${esc(d.branch)}</span>`:''}.`);}
    case 'cancelled':return step('Demanda cancelada',(d.error?esc(d.error)+' ':'')+'Saiu do fluxo; artefatos e branch ficam preservados para continuar por outros meios.',[],[],true);
    case 'given_up':{const r=d.given_up||{};
      if(r.refusal)return step('Recusada pelo Praxis',`A análise concluiu${r.at?` em ${esc(date(r.at))}`:''} que o pedido está fora do alcance do Praxis: ${esc(r.reason||'')} Os motivos estão logo abaixo e foram escritos no card de origem. Se o impedimento deixou de existir, reabra com uma orientação.`,['reopen']);
      return step('Praxis não concluiu',`${esc(r.by||'Alguém')} encerrou a demanda sem conclusão${r.at?` em ${esc(date(r.at))}`:''}: ${esc(r.reason||'')} O relatório está logo abaixo. Para ela voltar a andar, reabra com uma orientação.`,['reopen']);}
  }
  return step(statusNames[st]||st,'');
}
function nextButtons(step){
  return step.actions.map(a=>{
    const cls='px-btn'+(a.primary?' px-btn--primary':'');
    if(a.screen)return `<button type="button" class="${cls}" data-screen="${esc(a.screen.id)}" data-screen-source="${esc(a.screen.source||'')}" data-screen-title="${esc(a.title)}">${icon('monitor')}${esc(a.label)}</button>`;
    if(a.href)return `<a class="${cls}" href="${esc(a.href)}"${a.external?' target="_blank" rel="noopener noreferrer"':''}>${a.external?icon('branch'):''}${esc(a.label)}</a>`;
    return `<button type="button" class="${cls}" data-next="${esc(a.act)}"${a.run?` data-run="${esc(a.run)}"`:''}>${esc(a.label)}</button>`;
  }).join('');
}
// One per page, right under the title; it stays at the top while the page scrolls (app.css).
const nextHTML=step=>`<section class="px px-next${step.sit.family&&step.sit.family!=='idle'?' px-next--'+(step.sit.family==='them'?'you':step.sit.family):''} detail-next" id="next-step" tabindex="-1" aria-label="Próximo passo">${statusPill(step.sit)}<div class="px-next__main"><h2 class="px-next__title">${esc(step.title)}</h2>${step.text?`<p class="px-next__text">${step.text}</p>`:''}</div>${step.actions.length?`<div class="px-next__actions">${nextButtons(step)}</div>`:''}</section>`;
// ctx.back reopens what a dialog replaced, when there is one; ctx.done shows the result.
function runNext(b,d,runs,ctx={}){
  const act=b.dataset.next;
  if(act==='view_prerequisites')return prerequisitesDialog(d,ctx);
  if(act==='live')return openActivity(b.dataset.run,ctx.back);
  if(act==='stand_in')return standInFor(d,cardOf(d.id));
  if(act==='product'){const p=state.products.find(x=>x.id===d.product_id);return p?productForm(p):undefined;}
  if(act==='check_pr')return checkPullRequest(d.id,b);
  const v=state.detail?.demand.id===d.id?state.detail.coordination:null;
  if(act==='apply_advice')return v&&applyAdvice(v,d,b);
  if(act==='see_advice'){const el=$('#advice');if(el){goTab(d.id,'agora');scrollUnder(el);el.focus({preventScroll:true});}return;}
  return demandAction(act,d,runs,{...ctx,button:b,adv:v});
}
function bindNext(root,d,runs,ctx){if(root)$$('[data-next]',root).forEach(b=>b.onclick=()=>runNext(b,d,runs,ctx));}
// The five stages (Praxis 2 DS, Trilha), with the names of the board and the list: who did each
// one (the runs of the page, with how long the last took; without them, the steps of the card),
// the current one in words, and what a stage still ahead is.
const stageWhat={analysis:'Entende o pedido e propõe',development:'Um agente escreve a mudança',testing:'Agente diferente do que desenvolveu',review:'Navega o sistema real',publish:'O merge é seu'};
const runVerbs={changes_requested:'reprovou',blocked:'bloqueou',failed:'falhou',interrupted:'interrompida'};
const agentName=id=>state.board?.agents?.[id]?.name||state.agents.find(a=>a.id===id)?.name||'';
function stageDone(s,runs,c,ahead){
  if(!runs){const x=c?.steps?.find(x=>x.stage===s);return x?[x.agents.join(', '),runVerbs[x.status]].filter(Boolean).join(' · '):'';}
  const rs=runs.filter(r=>r.stage===s&&r.status!=='running').sort((a,b)=>Date.parse(a.started_at)-Date.parse(b.started_at));if(!rs.length)return '';
  const last=rs[rs.length-1],took=last.finished_at?waitText(Date.parse(last.finished_at)-Date.parse(last.started_at)):'';
  return [[...new Set(rs.map(r=>agentName(r.agent_id)).filter(Boolean))].join(', '),last.iteration>1||ahead?'ciclo '+last.iteration:'',runVerbs[last.status],took].filter(Boolean).join(' · ');
}
function trackHTML(d,c,runs){
  // A demand of kind test has one stage; the push of its tests is still its testing.
  const only=d.kind==='test',stages=only?['testing']:Object.keys(stageNames),st=c?.status||d.status,cur=only?0:stages.indexOf(stageOf(d,c)),fam=situation(c,d.status).family,ended=['pr_open','closed','merged','pr_abandoned'].includes(st),k=c?.attention?.kind,h=c?.holder;
  const it=c?.iteration??d.iteration,max=c?.max_iterations??d.product.max_iterations;
  const atNow=()=>{
    if(st==='running')return !h?'Em execução':h.state==='publishing'?(only?'Controlador publicando os testes na branch do card':'Controlador abrindo o PR'):h?.state==='preparing'?'Preparando o ambiente':`${esc(h?.agent||'Agente')}${h?.started_at?' · há '+waitSpan(h.started_at):''}`;
    const you={prerequisites_pending:'completar pré-requisitos',awaiting_approval:'aprovar a proposta',rule_blocked:'mudança de regra',link_pending:'demanda ligada',preexisting_pending:count(preUndecided(d).length||1,'problema preexistente','problemas preexistentes'),unverifiable_pending:count(unvUndecided(d).length||1,'critério não verificável','critérios não verificáveis'),impasse:'impasse entre etapas'}[k];
    if(you)return (fam==='them'&&c.question?esc(c.question.phrase):'Sua vez')+': '+you;
    return {cycle_limit:`Reprovou: limite de ciclos, ${it} de ${max}`,publish_failed:'Parou: a publicação falhou',failed:'Parou com erro',no_agent:'Parada: sem conta disponível',product_disabled:'Parada: produto inativo'}[k]||
      {paused:'Em espera',queued:c?.waiting_link?'Esperando a demanda ligada':'Na fila',waiting_agent:'Aguardando agente',cancelled:'Cancelada nesta etapa'}[st]||esc(statusNames[st]||st);
  };
  // [class, who (HTML), current]
  const items=stages.map((s,i)=>{
    const done=esc(stageDone(s,runs,c,i>cur&&!ended));
    if(ended&&s==='publish')return st==='pr_open'?['is-done',d.human_check?'PR aberto · conferência humana antes do merge':'PR aberto · o merge é seu']:st==='merged'?['is-done','PR concluído no provedor']:st==='pr_abandoned'?['','PR abandonado, sem merge']:['','Encerrada sem PR'];
    if(i<cur||ended)return done?['is-done',done]:['','Não executada'];
    if(i===cur)return [{run:'is-now',you:'is-you',them:'is-you',fail:'is-fail'}[fam]||'',atNow(),true];
    // A stage ahead that ran in an earlier cycle says how it went.
    return ['',st==='cancelled'?'Não executada':done||stageWhat[s]];
  });
  const marks={'is-done':'check','is-now':'bot','is-you':'user','is-fail':'alert'};
  return `<ol class="px px-track detail-track" aria-label="Etapas da demanda">${items.map(([cls,who,current],i)=>`<li${cls?` class="${cls}"`:''}${current?' aria-current="step"':''}><span class="px-track__name">${cls?icon(marks[cls]):current?icon(st==='paused'?'pause':'clock'):''}${esc(stageNames[stages[i]])}</span><span class="px-track__who">${who}</span></li>`).join('')}</ol>`;
}
// Why a failed demand stopped. When a test or a review failed it (cycle limit, impasse, a route a
// human chose), d.error is the findings joined in one paragraph (engine.rework); they are shown
// from d.feedback instead, structured (findingsHTML). The first item of d.feedback is the summary
// of the report that failed it (engine: summary, then findings) when a run says so. Any other stop
// shows d.error whole, with its tool output folded. d.error itself stays as it is: it goes to the
// PR and to the notices.
const reproved=d=>d.status==='failed'&&!!d.feedback?.length&&(!!d.cycle_limit||!!d.impasse||/^(Limite de ciclos atingido|Reprovada na etapa)/.test(d.error||''));
function feedbackParts(d,runs){
  const f=d.feedback||[],lead=f.length>1&&(runs||[]).some(r=>r.report?.summary&&r.report.summary===f[0]);
  return lead?{summary:f[0],items:f.slice(1)}:{summary:'',items:f};
}
function stopHTML(d,runs,label=''){
  const imp=d.impasse&&d.error?pxGroup('O impasse',pxProse(d.error,'px-prose','i')):'';
  if(!reproved(d))return imp||pxProse(d.error||'','px-prose','e');
  const f=feedbackParts(d,runs);
  return imp+findingsHTML(f.items,{summary:f.summary,label:imp?'Achados pendentes':label,key:'p'});
}
// Under the stages: why it stopped (stopHTML), why it was closed (the text of the move), or what the
// controller recorded. Nothing is cut; only tool output is folded, and what was opened stays open
// across redraws (detailsKey).
function reasonHTML(d,step,runs){
  const m=d.status==='closed'?(d.moves||[]).at(-1):null,failed=d.status==='failed';
  const [title,body]=m?.text?['Por que foi encerrada',pxProse(m.text,'px-prose','m')]:d.error&&!step.hasError?[failed?'Por que parou':'Registro do controlador',failed?stopHTML(d,runs):pxProse(d.error,'px-prose','e')]:[];
  if(!title)return '';
  return `<section class="px detail-reason" aria-labelledby="reason-title"><div class="px-row"><h2 class="px-overline" id="reason-title">${esc(title)}</h2>${failed?`<span class="px-tag">${esc(stageLabel(d.stage))} · ciclo ${esc(d.iteration)} de ${esc(cycleMax(d))}</span>`:''}</div>${costStopped(d)?costHTML(d):''}${body}</section>`;
}
// The cause of the stop of now when it already stopped the demand before (the ledger of the demand,
// GET /demands/{id}: cause): which occurrence it is, in any commit, and what was tried for it. The
// first time, nothing: the reason above says it all.
function causeHTML(d){
  const v=state.detail?.demand.id===d.id?state.detail.cause:null;
  if(!v||(v.occurrence<2&&!v.attempts?.length))return '';
  const list=v.attempts?.length?`<p class="px-overline">${v.attempts.length===1?'Tentativa anterior':'Tentativas anteriores'}</p><ul class="px-points">${v.attempts.map(a=>`<li>${esc(a.text)}</li>`).join('')}</ul>`:pxText('Nenhuma ação foi registrada nas paradas anteriores por esta causa.');
  // The ladder of the cause (core.LadderState): which stop of how many, and what the next one leaves.
  const ladder=v.ladder?`<p class="px-muted">${esc(v.ladder.charAt(0).toUpperCase()+v.ladder.slice(1))}.</p>`:'';
  return `<section class="px detail-reason" aria-labelledby="cause-title"><div class="px-row"><h2 class="px-overline" id="cause-title">Mesma causa</h2>${v.occurrence>1?`<span class="px-tag">${esc(v.repeat)}</span>`:''}${v.of?`<span class="px-tag">${esc(v.occurrence)} de ${esc(v.of)}</span>`:''}</div>${pxText(v.text)}${ladder}${list}</section>`;
}
// The escalation route of the authoring stages of the demand (GET /demands/{id}: routes): the rungs
// of the product, the one in force and where a change of route would go.
function routesHTML(d){
  const list=state.detail?.demand.id===d.id?state.detail.routes:null;
  if(!list?.length)return '';
  const rows=list.map(r=>`<dt>${esc(r.name)}</dt><dd>${r.rungs.length?r.rungs.map((x,i)=>i+1===r.in_force?`<strong>${i+1}. ${esc(x)} (em vigor)</strong>`:`${i+1}. ${esc(x)}`).join(' → '):'Sem rota no produto'}${r.in_force?'':' · etapa fora da rota'}${r.model&&!r.in_force?` · modelo ${esc(r.model)}`:''}${r.possible&&r.next?`<br><span class="px-muted">Trocar a rota leva ao ${esc(r.next)}.</span>${can('demands.decide')?` <button type="button" class="px-btn" data-next-route="${esc(r.stage)}">Trocar a rota</button>`:''}`:(r.why?`<br><span class="px-muted">Sem troca de rota: ${esc(r.why)}.</span>`:'')}</dd>`).join('');
  return pxPanel('routes','Rota de escalonamento','','',`<dl class="px-facts">${rows}</dl>`);
}
// Header of the page of a demand: the way back, number, product and kind, the whole title and the
// menu of the actions that are not the next step.
function demandHead(d,more){
  return `<header class="px detail-head"><div class="px-row"><a href="${esc(listBack)}">Demandas</a><span class="px-muted" aria-hidden="true">/</span>${d.ref?`<span class="px-tag px-tag--strong">#${esc(d.ref)}</span>`:''}<span class="px-tag">${esc(d.product.name)}</span>${demandKinds[d.kind]?`<span class="px-tag">${icon(kindIcon(d.kind))}${esc(demandKinds[d.kind])}</span>`:''}<span class="px-muted">${d.kind==='test'?`Rodada ${esc(d.iteration)}`:`Ciclo ${esc(d.iteration)} de ${esc(cycleMax(d))}${d.cost?` · ${esc(hoursText(d.cost.hours))} de ${esc(d.cost.hour_ceiling)} h de execução`:''}`} · Recebida em ${esc(date(d.created_at))}</span><span class="detail-live" id="detail-live"></span></div><div class="detail-head__acts">${sharedRoomEntry('demand',d.id)}${chatOn()&&can('chat.use')?`<button type="button" class="px-btn" data-chat-ask aria-controls="chat-rail" aria-expanded="false" title="Conversa privada com o Praxis">${icon('message')}Perguntar</button>`:''}${moreMenu(more)}</div><h1 class="px-title detail-title">${esc(d.title)}</h1></header>`;
}
// "Mais ações": every action of the card that is not the next step, with the permissions of the
// card; cancelling, destructive, comes last (moreMenu puts it after the rest).
// At a stop, "Encerrar sem conclusão" (engine/giveup.go) is a secondary choice, right before cancelling.
const giveUpOffered=(d,c)=>(c?!!c.can_give_up:['failed','awaiting_approval','rule_blocked','link_pending','preexisting_pending','unverifiable_pending','prerequisites_pending'].includes(d.status))&&can('demands.operate');
const moreActs=(d,c,step)=>[...demandActs(d,c),...(giveUpOffered(d,c)?['give_up']:[])].filter(a=>!step.used.includes(a)).sort((a,b)=>(a==='cancel')-(b==='cancel')).map(a=>({act:a,label:actLabel(a,d,c),danger:a==='cancel'||a==='give_up'}));
// The question of the stop with another person (a product with an owner; the card is of the family
// them): the step keeps its verb and says with whom it is since when and who is called next, from the
// ladder of the question (state.detail.question). Whoever may take the decision answers in that
// person's place by its button, after a confirmation that says whose turn it is (standIn); until
// then the decision stays off the page, so nobody decides twice without knowing.
const standIn={};
function themStep(d,c,step){
  const q=c?.family==='them'?c.question:null;if(!q)return step;
  const v=state.detail?.demand.id===d.id?state.detail.question:null,rows=v?.ladder||[];
  const at=rows.find(r=>r.state==='now'),next=rows.find(r=>!r.state&&r.when);
  step.sit=situation(c,d.status);
  step.text=`A pergunta está com ${esc(q.with)}${at?.when?` desde ${esc(at.when)}`:''}.`+(next?` Próximo aviso às ${esc(next.when)}, para ${esc(next.who)}${next.role?', '+esc(next.role):''}.`:'')+(q.can_answer?' Você pode responder.':'');
  if(standIn[d.id]===q.id){step.text+=` Você vai responder no lugar de ${esc(q.with)}.`;return step;}
  step.actions=step.used.length?[{act:'stand_in',label:q.can_answer?'Responder':'Responder no lugar de '+q.with}]:[];
  return step;
}
async function standInFor(d,c){
  const q=c?.question;if(!q)return;
  const ok=await confirmDialog({title:`Responder no lugar de ${q.with}?`,name:(d.ref?'#'+d.ref+' · ':'')+d.title,
    text:[`A vez é de ${q.with}: ${q.phrase.charAt(0).toLowerCase()+q.phrase.slice(1)}.`,`A sua resposta vale como a de ${q.with}: a pergunta se encerra com o seu nome, ninguém mais é chamado e o histórico registra que você respondeu no lugar de ${q.with}.`],
    button:'Responder agora'});
  if(!ok)return;
  standIn[d.id]=q.id;render();
  const el=$('#decision');if(el){scrollUnder(el);el.focus({preventScroll:true});}else $('#next-step')?.focus();
}
// The responsible person of the demand ("Mais ações", demands.operate): one of who may answer for a
// product, or none, and the owner of the product answers (PUT /demands/{id}/owner).
async function ownerForm(d){
  let p;
  try{p=await request('/people');}catch(err){toast(err.message);return;}
  const o=state.detail?.owner,product=state.products.find(x=>x.id===d.product_id);
  const people=p.people.filter(x=>x.can_own),current=o?.from==='demand'?o.id:'';
  const productOwner=o?.from==='product'?o.name:'';
  formDialog('Trocar responsável',`Quem responde primeiro quando ${demandNo(d)} parar esperando uma pessoa.`,
    select('Responsável pela demanda','owner',[['',productOwner?`O responsável pelo produto (${productOwner})`:'O responsável pelo produto'],...people.map(x=>[x.id,x.name])],current)+
    `<div class="form-hint">Só aparecem as pessoas que podem conduzir e decidir demandas. Sem responsável próprio, responde quem responde por ${esc(product?.name||'o produto')}. A troca vale para a próxima parada; uma pergunta já aberta segue a escada dela.</div>`,
    async fd=>{await send('/demands/'+encodeURIComponent(d.id)+'/owner',{owner:String(fd.get('owner')||'')},'PUT');toast('Responsável da demanda atualizado.');});
}
function moreMenu(items){
  if(!items.length)return '';
  const item=a=>`<button type="button" class="px-menu__item${a.danger?' px-menu__item--danger':''}" role="menuitem" tabindex="-1" data-act="${esc(a.act)}">${esc(a.label)}</button>`;
  const rest=items.filter(a=>!a.danger),danger=items.filter(a=>a.danger);
  return `<div class="detail-more"><button type="button" class="px-btn" id="more-btn" aria-haspopup="menu" aria-expanded="false" aria-controls="more-menu">Mais ações${icon('down')}</button><div class="px-menu" id="more-menu" role="menu" aria-labelledby="more-btn" hidden>${rest.map(item).join('')}${rest.length&&danger.length?'<hr class="px-menu__sep">':''}${danger.map(item).join('')}</div></div>`;
}
// A menu open holds the redraws of the page (redrawDetail), like a dialog does.
const moreOpen=()=>!!$('#more-menu:not([hidden]),#content [data-pop-menu]:not([hidden])');
// Keyboard: Enter, Space or an arrow opens it on an item; the arrows, Home and End move; Esc closes
// and gives the focus back to the button; Tab closes and goes on. pick runs the chosen action with
// the focus back on the button, where a dialog it opens returns it.
function bindMore(root,pick){
  const b=root&&$('#more-btn',root),m=root&&$('#more-menu',root);if(!b||!m)return;
  const items=()=>$$('[role=menuitem]',m);
  const outside=e=>{if(!b.parentNode.contains(e.target))close(false);};
  const close=focus=>{if(m.hidden)return;m.hidden=true;b.setAttribute('aria-expanded','false');document.removeEventListener('pointerdown',outside,true);if(focus)b.focus();setTimeout(redrawDetail,0);};
  const show=last=>{m.hidden=false;b.setAttribute('aria-expanded','true');document.addEventListener('pointerdown',outside,true);const l=items();l[last?l.length-1:0]?.focus();};
  b.onclick=()=>m.hidden?show(false):close(true);
  b.onkeydown=e=>{if(e.key==='ArrowDown'||e.key==='ArrowUp'){e.preventDefault();show(e.key==='ArrowUp');}};
  m.onkeydown=e=>{
    const l=items(),i=l.indexOf(document.activeElement),to=k=>{e.preventDefault();l[(k+l.length)%l.length].focus();};
    if(e.key==='Escape'){e.preventDefault();close(true);}
    else if(e.key==='ArrowDown')to(i+1);else if(e.key==='ArrowUp')to(i-1);else if(e.key==='Home')to(0);else if(e.key==='End')to(l.length-1);
    else if(e.key==='Tab')close(false);
  };
  m.onclick=e=>{const it=e.target.closest('[role=menuitem]');if(!it)return;close(true);pick(it.dataset.act);};
  m.addEventListener('focusout',e=>{if(!b.parentNode.contains(e.relatedTarget))close(false);});
}
// Page of a demand in tabs (Praxis 2 DS, Abas): each tab has its address, the slug after the id
// (#/demands/<id>/historico; Agora has none). All five are drawn at once and only shown or hidden, so
// changing tabs reads nothing again and keeps what was marked in a decision on the page. demandHref
// gives the address of a tab; goTab changes tabs on the page already drawn.
const detailTabs=[['agora','Agora'],['pedido','Pedido e proposta'],['execucoes','Execuções'],['historico','Histórico'],['anexos','Anexos']];
// The path of the address, without the query that the list keeps its state in (listState).
const hashParts=()=>location.hash.replace(/^#\/?/,'').split('?')[0].split('/');
const tabOf=()=>{const t=hashParts()[2]||'';return detailTabs.some(x=>x[0]===t)?t:'agora';};
const demandHref=(id,tab='')=>'#/demands/'+id+(tab&&tab!=='agora'?'/'+tab:'');
// Something under the next step, which stays at the top of the page, scrolled into view below it.
function scrollUnder(el){const top=el.getBoundingClientRect().top,under=($('#next-step')?.getBoundingClientRect().bottom||0)+8;if(top<under||top>innerHeight-80)scrollBy(0,top-under);}
function showTab(t,focus=false){
  const nav=$('#detail-tabs');if(!nav)return;
  $$('[role=tab]',nav).forEach(a=>{const on=a.dataset.tab===t;a.setAttribute('aria-selected',String(on));a.tabIndex=on?0:-1;});
  $$('[data-panel]').forEach(p=>p.hidden=p.dataset.panel!==t);
  if(focus)$(`[data-tab="${t}"]`,nav)?.focus({preventScroll:true});
  // The scroll stays; tabs already scrolled past come back right under the next step.
  if(nav.getBoundingClientRect().top<0)scrollUnder(nav);
  fitClamps();
}
// A new tab in the address (a click, back and forward, a link) on the page already drawn.
function tabRoute(){
  const p=hashParts();
  if(p[0]!=='demands'||!p[1]||state.detail?.demand.id!==p[1]||!$('#detail-tabs'))return false;
  showTab(tabOf());return true;
}
function goTab(id,t){if(tabOf()!==t)history.pushState(null,'',demandHref(id,t));showTab(t);}
// The arrows, Home and End move between the tabs and open the one reached (the address is replaced,
// so going back does not walk through each tab passed). show(tab,focus) opens it: the tabs of the
// page of a demand by default, the tabs of the list (demandsView) too.
function bindTabs(nav=$('#detail-tabs'),show=showTab){
  if(!nav)return;
  nav.onkeydown=e=>{
    const tabs=$$('[role=tab]',nav),i=tabs.indexOf(document.activeElement),to={ArrowRight:i+1,ArrowLeft:i-1,Home:0,End:tabs.length-1}[e.key];
    if(i<0||to==null)return;
    e.preventDefault();const t=tabs[(to+tabs.length)%tabs.length];
    history.replaceState(null,'',t.getAttribute('href'));show(t.dataset.tab,true);
  };
}
function tabsHTML(d,counts,flag){
  const t=tabOf();
  return `<div class="px px-tabs detail-tabs" id="detail-tabs" role="tablist" aria-label="Seções da demanda">${detailTabs.map(([k,n])=>`<a class="px-tab" role="tab" id="tab-${k}" data-tab="${k}" href="${esc(demandHref(d.id,k))}" aria-controls="panel-${k}" aria-selected="${k===t}" tabindex="${k===t?0:-1}">${k==='agora'&&flag?'<span class="px-tab__flag" aria-hidden="true"></span>':''}${esc(n)}${counts[k]!=null?`<span class="px-tab__count">${esc(counts[k])}</span>`:''}</a>`).join('')}</div>`;
}
const panelHTML=(k,html)=>`<section class="px detail-panel" role="tabpanel" id="panel-${k}" aria-labelledby="tab-${k}" data-panel="${k}"${k===tabOf()?'':' hidden'}>${html}</section>`;
// A Painel of the DS: one subject, its title, a tag and at most one small action.
const pxPanel=(id,title,tag,action,body)=>`<section class="px-panel" id="${id}" aria-labelledby="${id}-title"><header class="px-panel__head"><h3 class="px-panel__title" id="${id}-title">${esc(title)}</h3>${tag?`<span class="px-tag">${esc(tag)}</span>`:''}${action||''}</header><div class="px-panel__body">${body}</div></section>`;
// Aviso of the DS: why a place is empty, or a fact with its way out.
const pxNotice=(text,ic='info',cls='',action='')=>`<div class="px-banner${cls}" role="${cls.includes('fail')?'alert':'status'}">${icon(ic)}<p class="px-banner__text">${text}</p>${action}</div>`;
// A summary folded to a few lines (Praxis 2 DS, TextoExpansivel), whole in the page: the button
// appears only when something is hidden (fitClamps) and opens it in place.
function fitClamps(){
  // The options of a decision stay in view under the next step, which sticks at the top: its height
  // changes with its text and the width (set by script: the CSP forbids style attributes).
  const next=$('#next-step');if(next)document.documentElement.style.setProperty('--detail-next-h',next.offsetHeight+'px');
  $$('.px-clamp').forEach(el=>{const t=$('.px-clamp__text',el),b=$('button.px-clamp__toggle',el);if(!t||!b||!el.offsetParent||el.dataset.open==='true')return;b.hidden=t.scrollHeight<=t.clientHeight+1;});
}
addEventListener('resize',()=>{if($('#detail-tabs'))fitClamps();});
document.addEventListener('click',e=>{
  const b=e.target.closest?.('button.px-clamp__toggle');if(!b)return;
  const el=b.closest('.px-clamp'),open=el.dataset.open!=='true';
  el.dataset.open=String(open);b.setAttribute('aria-expanded',String(open));b.textContent=open?'Recolher':b.dataset.label;
});
const runWho=r=>{const a=agentName(r.agent_id),h=harnessNames[r.harness]||r.harness;return a?(a.toLowerCase().includes(String(r.harness).toLowerCase())?a:a+' · '+h):'Conta removida · '+h;};
const runsByStart=runs=>runs.slice().sort((a,b)=>Date.parse(a.started_at)-Date.parse(b.started_at));
const hashText=t=>{let h=5381;for(let i=0;i<t.length;i++)h=(h*33^t.charCodeAt(i))>>>0;return h.toString(36);};
function detailView(){
  const {demand:d,runs}=state.detail;
  // The card of the demand says whose move it is and what it allows (nextStep); the page holds every
  // action of the card: the next step, the decision it leads to, and the rest in "Mais ações".
  const c=cardOf(d.id),step=themStep(d,c,nextStep(d,c)),dec=c?.family==='them'&&standIn[d.id]!==c.question?.id?null:pageDecision(d,runs,c,step),hist=historyItems(state.detail);
  const more=[...moreActs(d,c,step),...(state.detail.owner&&can('demands.operate')?[{act:'owner',label:'Trocar responsável'}]:[])];
  $('#content').innerHTML=demandHead(d,more)+nextHTML(step)+scopeHTML(d)+trackHTML(d,c,runs)+
    tabsHTML(d,{execucoes:runs.length,historico:hist.length,anexos:attachmentCount(d)},!!dec)+
    panelHTML('agora',nowHTML(d,c,step,runs,dec))+panelHTML('pedido',requestTabHTML(d,c,runs))+panelHTML('execucoes',runsTabHTML(d,runs))+panelHTML('historico',historyHTML(d,hist))+panelHTML('anexos',attachmentsTabHTML(d));
  bindNext($('#next-step'),d,runs);
  const scopeButton=$('[data-accept-scope]');
  if(scopeButton)scopeButton.onclick=async()=>{try{
    const dossier=await request('/demands/'+d.id+'/dossier'),actual=JSON.parse(dossier.files['proveniencia.json']||'{}').scope;
    if(actual?.fingerprint!==d.change_scope.fingerprint)throw new Error('O escopo mudou. Atualize a demanda e confira novamente.');
    formDialog('Confirmar escopo desta entrega','O aceite vale somente para os commits mostrados. Não altera as branches do produto nem autoriza futuras entregas.',
    scopeHTML(d,true)+`<details open><summary>Diff integral proposto pelo PR${dossier.change_patch_cut?' · visualização truncada em 512 KB':''}</summary>${dossier.change_patch_cut?'<p>Esta visualização está truncada. Confira a diferença completa destes commits no repositório antes de confirmar.</p>':''}<pre>${esc(dossier.change_patch||'(Sem diferença textual disponível; confira os arquivos binários no repositório.)')}</pre></details>`+area('Justificativa do aceite','text','','Explique por que o conteúdo herdado ou desconhecido pode fazer parte deste PR.'),async fd=>{
      await send('/demands/'+d.id+'/scope/accept',{fingerprint:d.change_scope.fingerprint,candidate_sha:d.candidate_sha,target_sha:d.target_sha,text:String(fd.get('text')||'')});
      toast('Escopo confirmado para estes commits.');
    },'Confirmar este escopo');
  }catch(err){toast(err.message);}};
  bindMore($('.detail-head'),act=>act==='owner'?ownerForm(d):demandAction(act,d,runs));
  bindBells($('#content'));bindProductHealth($('#content'));bindBenchReset($('#content'),d);
  if(demandEnvOf(d))bindEnvActions($('#content'),[envItemOf(d)],()=>setTimeout(refresh,800));
  bindTabs();
  if(dec)bindPageDecision(d,dec);
  bindAsk(d);
  bindRegistry($('#content'),[],state.detail.recurrings||(state.detail.recurring?[state.detail.recurring]:[]));
  bindExactDecisions($('#content'),d);
  // The block of the coordinator: its buttons, and the tag of the recommended option.
  if(adviceDone&&adviceDone.id!==d.id)adviceDone=null;
  const adv=state.detail.coordination;
  if(adv){bindAdvice($('#advice'),adv,d,$('#decision'));markAdvice($('#decision'),adv);}
  bindRequestTab(d,runs);
  bindRunsTab(d,runs);
  bindHistory(d);
  bindAttachments(d);
  bindPrerequisites($('#content'),d);
  $$('#content [data-activity]').forEach(b=>b.onclick=()=>openActivity(b.dataset.activity));
  $$('#content [data-open-run]').forEach(a=>a.onclick=e=>{e.preventDefault();openRun(d.id,a.dataset.openRun);});
  const ca=$('[data-chat-ask]');if(ca)ca.onclick=()=>chat.open&&chat.view?.demand?.id===d.id?chatClose():chatOpenDemand(d.id);
  if(chat.pendingRun?.id===d.id){const r=chat.pendingRun.run;chat.pendingRun=null;setTimeout(()=>openRun(d.id,r),0);}
  chatLayout();
  mountActivity();
  fitClamps();
  watchNote();
}
function scopeHTML(d,inside=false){
  const s=d.change_scope;if(!s)return '';
  const accepted=(d.scope_decisions||[]).some(a=>a.fingerprint===s.fingerprint&&a.candidate_sha===d.candidate_sha&&a.target_sha===d.target_sha);
  const names=(title,files)=>`<details><summary>${esc(title)} · ${(files||[]).length} arquivo(s)</summary>${files?.length?`<ul>${files.map(f=>`<li><code>${esc(f)}</code></li>`).join('')}</ul>`:'<p class="px-muted">Nenhum.</p>'}</details>`;
  const content=`<p class="px-muted">Candidato <code>${esc(s.candidate_sha)}</code> · destino <code>${esc(s.target_sha)}</code>. As listas podem se sobrepor: tocar um arquivo não torna todo o seu conteúdo autoria desta demanda.</p>`+
    names('Mudanças registradas da demanda',s.own_files)+names('Mudanças recebidas nas integrações do destino',s.target_files)+names('Conteúdo herdado da origem presente no PR',s.inherited_files)+names('Diferença integral proposta pelo PR',s.final_files)+
    (s.unknown?'<p>Parte da autoria histórica é desconhecida; não foi atribuída a esta demanda.</p>':'')+
    (s.origin_unknown?'<p>A origem histórica não pôde ser comprovada. Os commits registrados desde então continuam identificados.</p>':'')+
    (s.needs_decision?`<p>${accepted?'Escopo concreto confirmado por uma pessoa.':'A publicação exige uma decisão humana sobre este conteúdo adicional.'} Testes e homologação continuam obrigatórios sobre o candidato integral.</p>`:'')+
    (!inside&&d.scope_hold&&!accepted&&can('demands.decide')?'<button type="button" class="px-btn" data-accept-scope>Conferir e decidir o escopo</button>':'');
  return inside?content:pxPanel('scope','Escopo e proveniência da entrega','','',content);
}
// A demand that did not load: the way back, what failed and a new attempt.
function detailErrorView(){
  $('#content').innerHTML=`<div class="px detail-error"><div class="px-row"><a href="${esc(listBack)}">Demandas</a></div>${pxNotice('Não foi possível carregar a demanda: '+esc(sentence(state.detailError.message)),'alert',' px-banner--fail')}</div>`;
  $('.detail-error .px-banner').insertAdjacentHTML('beforeend','<button type="button" class="px-btn px-btn--sm" id="detail-retry">Tentar de novo</button>');
  $('#detail-retry').onclick=()=>refresh();
}
// A run in the Execuções tab, opened and in view.
function openRun(id,run){
  goTab(id,'execucoes');
  const el=$(`details.detail-run[data-run-id="${CSS.escape(run)}"]`);if(!el)return;
  el.open=true;scrollUnder(el);$('summary',el).focus({preventScroll:true});
}
// Agora: the decision across the page when it is the person's move, then why it stopped, the run at
// work or the last one, and beside them the rail with the data of the demand and its request.
function nowHTML(d,c,step,runs,dec){
  const run=runs.find(r=>r.status==='running'),last=runsByStart(runs.filter(r=>r.status!=='running')).at(-1);
  // Permitting more cycles and guiding have the reason it stopped as their evidence: it is not
  // shown twice.
  const main=(dec?.acts.some(a=>a==='cycles'||a==='guide')?'':reasonHTML(d,step,runs))+causeHTML(d)+arbitrationsHTML(d)+recoveryHTML(d)+registryDemandHTML(state.detail)+exactDecisionsHTML(state.detail)+
    (run?liveRunHTML(d,run):last?lastRunHTML(d,last):pxNotice('Nenhum agente trabalhou nesta demanda ainda. A execução aparece aqui e na aba Execuções quando um agente assumir; o próximo passo, acima, diz o que falta.'));
  // The diagnosis of the coordinator comes before the decision (Praxis 2 DS, Recomendacao); a
  // recommendation just applied says so once, above everything.
  const done=adviceDone?.id===d.id?`<div class="detail-decision">${pxNotice(esc(adviceDone.text),'check',' px-banner--done')}</div>`:'';
  const adv=state.detail?.demand.id===d.id&&state.detail.coordination?`<div class="detail-decision">${adviceHTML(state.detail.coordination,d)}</div>`:'';
  return `<div class="detail-now">${done}${askHTML(d)}${givenUpHTML(d)}${adv}${prerequisitesHTML(d)}${dec?decisionBlock(d,dec.o,dec.acts):''}<div class="detail-now__main">${main}</div><aside class="detail-rail" aria-label="Dados da demanda">${answerersHTML(d)}${factsHTML(d,c)}${routesHTML(d)}${requestSummaryHTML(d)}</aside></div>`;
}
// The report of a demand ended without conclusion (engine/giveup.go), as the server wrote it, with
// "Reabrir com orientação" for who may decide demands.
function givenUpHTML(d){
  const g=state.detail?.demand.id===d.id?state.detail.given_up:null;if(!g||d.status!=='given_up')return '';
  const reopen=can('demands.decide')?'<button type="button" class="px-btn px-btn--sm" data-given-up="reopen">Reabrir com orientação</button>':'';
  return `<div class="detail-decision">${pxPanel('given-up',g.mark,g.refused?'RECUSADA PELA ANÁLISE':'ENCERRADA SEM CONCLUSÃO',reopen,`<div class="prose given-up__report">${esc(g.report)}</div>`)}</div>`;
}
// The question of the coordinator to a person (ask_person, engine/giveup.go), first wherever the stop
// is shown, with the field of the answer for who may answer: the answer goes back to the analysis of
// the stop, and the decision of the stop stays as it is.
function askHTML(d){
  const v=state.detail?.demand.id===d.id?state.detail.question:null,a=v?.ask;if(!a)return '';
  const answer=a.reply?`<p class="px-muted">${esc(a.replied||'')}</p><div class="prose">${esc(a.reply)}</div>`:
    v.can_reply?`<form class="px-stack" data-ask-form><label class="field"><span>Sua resposta</span><textarea name="text" required maxlength="10000" placeholder="Responda em uma ou duas frases."></textarea></label><p class="form-error" data-ask-error role="alert"></p><div class="px-row"><button class="px-btn px-btn--primary" type="submit">Responder</button></div></form>`:
    '<p class="px-muted">Aguardando a resposta de quem responde por esta demanda.</p>';
  // A question about a recurring cause: how many other demands of it wait for the same answer.
  const owner=(v.no_owner?`<p class="px-muted">${esc(v.no_owner)}</p>`:'')+(a.waiting&&!a.reply?`<p class="px-muted">${esc(a.waiting)}</p>`:'');
  return `<div class="detail-decision">${pxPanel('person-ask','Pergunta do coordenador',a.reply?'RESPONDIDA':'AGUARDANDO RESPOSTA','',`<p class="px-advice__rec-title">${esc(a.text)}</p>${owner}${answer}<p class="px-muted">A resposta não decide a parada: o coordenador analisa de novo com ela. As opções da parada continuam valendo.</p>`)}</div>`;
}
function bindAsk(d){
  const b=$('[data-given-up="reopen"]');if(b)b.onclick=()=>demandAction('reopen',d,[]);
  const f=$('[data-ask-form]'),v=state.detail?.question;if(!f||!v)return;
  f.onsubmit=async e=>{e.preventDefault();const btn=$('button[type=submit]',f);btn.disabled=true;$('[data-ask-error]',f).textContent='';
    try{await send('/questions/'+encodeURIComponent(v.id)+'/answer',{text:new FormData(f).get('text')});toast('Resposta enviada ao coordenador.');await refresh();}
    catch(err){$('[data-ask-error]',f).textContent=err.message;}finally{btn.disabled=false;}};
}
// "Quem responde" (Praxis 2 DS, Escada), only in a product with an owner (state.detail.owner): who
// answers for the demand and the ladder of its question as the server wrote it: who was called,
// who comes next and when, who was skipped and why, who answered. A question answered says by whom
// in one line, the same one a second answer gets.
const questionTags={answered:'Respondida',expired:'Encerrada',superseded:'Encerrada'};
function answerersHTML(d){
  const o=state.detail?.demand.id===d.id?state.detail.owner:null;if(!o)return '';
  const v=state.detail.question;
  const rows=(v?.ladder||[]).map(r=>`<li${r.state?` class="is-${esc(r.state)}"`:''}><span class="px-ladder__when">${esc(r.when||'')}</span><span class="px-ladder__dot" aria-hidden="true"></span><p class="px-ladder__who"><strong>${esc(r.who)}</strong>${r.role?', '+esc(r.role):''}<span>${esc(r.text)}</span></p></li>`).join('');
  const who=`<p class="px-muted answerers-who">${o.from==='demand'?'Responsável pela demanda':'Responde pelo produto'}: <strong>${esc(o.name||'ninguém ativo')}</strong></p>`;
  const body=who+(v?`<p class="answerers-what">${esc(v.summary)}</p>${v.answer?`<p class="px-muted answerers-answer">${esc(v.answer)}</p>`:''}${rows?`<ol class="px-ladder" aria-label="Quem foi chamado">${rows}</ol>`:''}`:
    `<p class="px-muted">Nenhuma pergunta ainda. Quando a demanda parar esperando uma pessoa, ${esc(o.name||'o responsável')} recebe a pergunta primeiro.</p>`);
  return pxPanel('answerers','Quem responde',questionTags[v?.status]||'',bellHTML(d.product_id),body);
}
// The bell of a product (Praxis 2 DS, Novidades): Acompanhar (the news come to Novidades), Corresponsável
// (with products.coresponsible: called after the owner and the backup) or nothing, written beside it.
// Only for a person (an access key follows nothing); state.subs comes from GET /me/subscriptions.
const bellNames={'':'Acompanhar',follow:'Acompanhando',coresponsible:'Corresponsável'};
function bellHTML(pid){
  if(state.user?.kind!=='user'||!state.subs)return '';
  const lv=state.subs[pid]||'';
  const opts=[['follow','Acompanhar','As novidades chegam em Novidades. Você não recebe perguntas.'],...(can('products.coresponsible')||lv==='coresponsible'?[['coresponsible','Corresponsável','Você recebe a pergunta se o responsável e o substituto não responderem no prazo.']]:[]),['','Não acompanhar','Você não recebe nada deste produto.']];
  return `<div class="px bell" data-bell="${esc(pid)}"><button type="button" class="px-btn px-btn--sm" aria-haspopup="menu" aria-expanded="false" data-pop-btn>${icon('bell')}${esc(bellNames[lv])}</button><div class="px-menu bell-menu" role="menu" data-pop-menu hidden>${opts.map(([k,l,t])=>`<button type="button" class="px-menu__item" role="menuitemradio" aria-checked="${k===lv}" tabindex="-1" data-level="${k}"><span>${esc(l)}<small>${esc(t)}</small></span></button>`).join('')}</div></div>`;
}
function bindBells(root){
  $$('[data-bell]',root).forEach(el=>bindPop(el,async it=>{
    const pid=el.dataset.bell,level=it.dataset.level;
    try{const r=await send('/products/'+encodeURIComponent(pid)+'/subscription',{level},'PUT');state.subs={...state.subs,[pid]:r.level};
      toast({'':'Você deixou de acompanhar o produto.',follow:'Você acompanha o produto: as novidades chegam em Novidades.',coresponsible:'Você é corresponsável pelo produto: recebe a pergunta depois do responsável e do substituto.'}[r.level]);
      const fresh=bellHTML(pid);if(fresh){el.outerHTML=fresh;bindBells(root.isConnected?root:document);}}
    catch(err){toast(err.message)}
  }));
}
// A pop-up menu ([data-pop-btn] and [data-pop-menu] in root): opens on its button, closes on Esc,
// on a click outside or on Tab; pick(item) runs the item chosen.
function bindPop(root,pick){
  const b=$('[data-pop-btn]',root),m=$('[data-pop-menu]',root);if(!b||!m||b.bound)return;b.bound=true;
  const items=()=>$$('[role^=menuitem]',m);
  const outside=e=>{if(!root.contains(e.target))close(false);};
  const close=focus=>{if(m.hidden)return;m.hidden=true;b.setAttribute('aria-expanded','false');document.removeEventListener('pointerdown',outside,true);if(focus)b.focus();setTimeout(redrawDetail,0);};
  const show=()=>{m.hidden=false;b.setAttribute('aria-expanded','true');document.addEventListener('pointerdown',outside,true);(items().find(x=>x.getAttribute('aria-checked')==='true')||items()[0])?.focus();};
  b.onclick=()=>m.hidden?show():close(true);
  m.onkeydown=e=>{
    const l=items(),i=l.indexOf(document.activeElement),to=k=>{e.preventDefault();l[(k+l.length)%l.length].focus();};
    if(e.key==='Escape'){e.preventDefault();close(true);}else if(e.key==='ArrowDown')to(i+1);else if(e.key==='ArrowUp')to(i-1);else if(e.key==='Tab')close(false);
  };
  m.onclick=e=>{const it=e.target.closest('[role^=menuitem]');if(!it)return;close(true);pick(it);};
}
// The run at work, live: the agent, the screen, the automatic check running and the activity.
function liveRunHTML(d,r){
  const s=state.detail.screen;
  return pxPanel('live-run',`${stageLabel(r.stage)} · ciclo ${r.iteration}`,'',`${runPill(r.status)}<button type="button" class="px-btn px-btn--sm" data-activity="${esc(r.id)}">Abrir a atividade</button>`,
    `<p class="px-muted">${esc(runWho(r))} · começou em ${esc(date(r.started_at))}, há <span data-since="${esc(r.started_at)}"></span></p>`+
    (s?.kind==='stage'?screenButton(s,`${stageNames[r.stage]} · ${d.title}`):'')+
    `<div data-live-gate>${live.gateHTML=liveGateFor(d.id)}</div><p class="px-overline">Atividade ao vivo</p><div class="activity-box inline" data-live="${esc(r.id)}"></div>`);
}
// The last run that ended: who, how it went, its summary folded and what it found, with the way to
// the whole run.
function lastRunHTML(d,r){
  const sum=r.report?.summary||'',fs=(r.report?.findings||[]).map(findingOf),cs=r.checks||[],ok=cs.filter(x=>x.passed||x.skipped).length;
  const n=k=>fs.filter(f=>f.kind===k).length,took=r.finished_at?' · duração '+span(Date.parse(r.finished_at)-Date.parse(r.started_at)):'';
  const marks=Object.keys(findingKinds).filter(n).map(k=>findingPill(k,count(n(k),findingKinds[k][3],findingKinds[k][4]),k==='defect')).join('')+
    (cs.length?`<span class="px-status${ok<cs.length?' px-status--fail':''}">${icon(ok<cs.length?'alert':'check')}${esc(ok<cs.length?count(cs.length-ok,'verificação falhou','verificações falharam'):count(ok,'verificação passou','verificações passaram'))}</span>`:'');
  return pxPanel('last-run',`Última execução: ${stageLabel(r.stage)} · ciclo ${r.iteration}`,'',`${runPill(r.status)}<a class="px-btn px-btn--sm" href="${esc(demandHref(d.id,'execucoes'))}" data-open-run="${esc(r.id)}">Ver a execução</a>`,
    `<p class="px-muted">${esc(agentName(r.agent_id)||'Conta removida')} · ${esc(date(r.started_at))}${esc(took)}</p>`+
    (sum?`<div class="px-clamp detail-clamp"><p class="px-clamp__text">${esc(sum)}</p><button type="button" class="px-clamp__toggle" aria-expanded="false" data-label="Ver o resumo inteiro (${esc(lineSize(sum))})">Ver o resumo inteiro (${esc(lineSize(sum))})</button></div>`:'')+
    (marks?`<div class="px-row">${marks}</div>`:''));
}
// The conversation each role keeps in the demand (decision 89), and the button that starts them all
// again with the bench (only out of a run).
function benchText(d){
  const roles={dev:'Desenvolvimento',qa:'Testes',review:'Homologação'};
  const text=['dev','qa','review'].filter(k=>d.bench.roles[k]).map(k=>{const r=d.bench.roles[k];return `${roles[k]}: ${esc(agentName(r.agent_id)||'conta removida')}, conversa ${esc(r.number)}, ${esc(r.entries)} entrada(s)${r.harness_id?` · sessão <span class="px-mono">${esc(r.harness_id)}</span>`:''}`;}).join(' · ');
  return text+(can('demands.operate')&&d.status!=='running'?` <button type="button" class="btn small" data-bench-reset="${esc(d.id)}">Recomeçar sessões e bancada</button>`:'');
}
// Decision 102: restart, restore and remove the environment of the demand, in Resources and on the demand.
const envStates={running:'Ligado',stopped:'Parado'},envRepairNames={restarting:'Reiniciando…',restoring:'Restaurando da referência…'};
function envStateText(x){
  if(x.repair)return `<strong>${esc(envRepairNames[x.repair]||x.repair)}</strong>`;
  return esc(envStates[x.state]||x.state)+(x.in_use?' · em uso':'')+(x.reference?' · <span title="A referência do produto mudou depois da cópia; Restaurar aplica a nova.">referência nova</span>':'')+(x.last_stop?.forced?' · <span title="Na última parada o serviço não terminou no prazo e foi encerrado à força.">última parada forçada</span>':'');
}
// The environment of a demand comes at the top of its view (GET /demands/{id}: demand_env and
// demand_env_repair), beside criteria and evidence_book, not inside the demand.
function demandEnvOf(d){const v=state.detail;return v?.demand?.id===d.id&&v.demand_env?v.demand_env:null;}
function envItemOf(d){const v=state.detail;return {...demandEnvOf(d),title:d.title,demand_status:d.status,repair:(v?.demand?.id===d.id&&v.demand_env_repair)||''};}
// The line of the environment in the data of the demand: false without one, or with one removed.
function envFactRow(d){const x=demandEnvOf(d);return !!x&&x.state!=='removed'&&['Ambiente da demanda',envFact(d)];}
function envActions(x){
  if(!can('demands.operate')||x.in_use||x.repair||x.demand_status==='running')return '';
  const b=(act,label)=>` <button type="button" class="btn text small" data-env-act="${act}" data-env-id="${esc(x.demand_id)}">${label}</button>`;
  return (x.state==='running'?b('restart','Reiniciar'):'')+b('restore','Restaurar')+b('remove','Remover');
}
function envFact(d){
  const x=envItemOf(d);
  return `${envStateText(x)} · <span class="px-mono">${esc(x.ip)}:${esc(x.port)}</span> · revisão <span class="px-mono">${esc(x.revision)}</span>${envActions(x)}`;
}
function bindEnvActions(root,items,after){
  const asks={
    restart:{title:'Reiniciar o ambiente desta demanda?',text:['O serviço recebe o sinal de parada; se não terminar no prazo do cadastro do produto, é encerrado à força. Depois sobe de novo, com os dados que tem.','Use quando o serviço travou ou parou de responder.'],button:'Reiniciar ambiente'},
    restore:{title:'Restaurar o ambiente desta demanda da referência?',text:['Tudo o que a demanda gravou no ambiente se perde: os dados voltam a ser uma cópia da referência do produto, como ela está agora.','O endereço continua o mesmo. Se a referência mudou desde a cópia, as verificações do commit rodam de novo no ambiente restaurado.'],button:'Restaurar e perder os dados',danger:true},
    remove:{title:'Remover o ambiente desta demanda?',text:['O serviço, a rede e os dados gravados nele são apagados.','A próxima etapa da demanda cria um novo, da referência do produto.'],button:'Remover ambiente',danger:true}};
  const done={restart:'Reinício pedido: o histórico da demanda diz como terminou.',restore:'Restauração pedida: o histórico da demanda diz como terminou.',remove:'Ambiente removido.'};
  $$('[data-env-act]',root).forEach(b=>b.onclick=async()=>{
    const id=b.dataset.envId,act=b.dataset.envAct,x=items.find(i=>i.demand_id===id)||{};
    if(!await confirmDialog({...asks[act],name:x.title||id}))return;
    try{await send('/demands/'+id+'/environment/'+act,{});toast(done[act]);after();}catch(err){toast(err.message)}
  });
}
function bindBenchReset(root,d){
  const b=$('[data-bench-reset]',root);if(!b)return;
  b.onclick=async()=>{
    if(!await confirmDialog({title:'Recomeçar as sessões e a bancada desta demanda?',name:(d.ref?'#'+d.ref+' · ':'')+d.title,text:['As conversas dos papéis, as notas de trabalho, os workspaces e os caches guardados desta demanda são apagados.','A próxima entrada de cada papel começa uma conversa nova, com notas de passagem do que o papel já entregou. O código, as execuções e o histórico não mudam.'],button:'Recomeçar',back:'Manter',danger:true}))return;
    try{await send('/demands/'+d.id+'/bench/reset',{});toast('Sessões e bancada recomeçadas.');refresh();}catch(err){toast(err.message)}
  };
}
// How many times the demand entered each stage (decision 88), as the server counted them.
function flowPassesText(d){
  const p=state.detail?.demand?.id===d.id?state.detail.passes||{}:{};
  return (d.kind==='test'?['testing']:flowStages).map(s=>`${esc(stageNames[s])} ${esc(p[s]||0)}`).join(' · ');
}
// The rail: the data of the demand (Praxis 2 DS, px-facts). Technical values break, never cut.
function factsHTML(d,c){
  const x=d.external,url=x&&/^https?:\/\//.test(x.url||'')?x.url:'',col=boardPlace(c);
  const mono=(v,full)=>`<span class="px-mono"${full?` title="${esc(full)}"`:''}>${esc(v)}</span>`;
  const facts=[
    ['Produto',esc(d.product.name)+' '+productHealthButton(d.product_id)],
    ['Tipo',esc(demandKinds[d.kind]||'Não informado')+(d.kind==='improvement'?` · proposta visual ${d.visual_proposal?'pedida':'não pedida'}`:'')],
    d.kind==='test'?['Rodada',esc(d.iteration)]:['Ciclo',`${esc(d.iteration)} de ${esc(cycleMax(d))}${d.cost?` · ${esc(hoursText(d.cost.hours))} de ${esc(d.cost.hour_ceiling)} h de execução`:''}`],
    ['Passagens por etapa',flowPassesText(d)],
    d.bench?.roles&&Object.keys(d.bench.roles).length>0&&['Sessões dos papéis',benchText(d)],
    envFactRow(d),
    d.execution_budget?.attempts&&['Execuções',esc(d.execution_budget.attempts)+' de '+esc(d.execution_budget.attempt_limit)],
    d.execution_budget?.integrations&&['Integrações com o destino',esc(d.execution_budget.integrations)+' de '+esc(d.execution_budget.integration_limit)],
    Object.keys(d.execution_budget?.operational||{}).length>0&&['Interrupções operacionais',esc(Object.values(d.execution_budget.operational).reduce((a,n)=>a+n,0))+' · sem gastar ciclo funcional'],
    d.execution_budget?.blocked&&['Tentativas esgotadas','Uma orientação humana com condição nova autoriza uma tentativa adicional.'],
    d.checkpoint&&['Rascunho guardado',`${esc(d.checkpoint.files)} arquivo(s) · ${esc(date(d.checkpoint.created_at))} · base ${mono(d.checkpoint.candidate_sha.slice(0,12))}. ${d.stage==='development'&&d.checkpoint.stage==='development'&&d.checkpoint.demand_id===d.id&&d.checkpoint.candidate_sha===d.candidate_sha&&d.checkpoint.iteration===d.iteration?'Pode ser retomado apenas em nova sessão de desenvolvimento.':'Fora da etapa, base ou ciclo atual; não será reaplicado.'} Sem aprovação; recuperação pode ser parcial.`],
    d.checkpoint_result&&['Recuperação de trabalho',esc(d.checkpoint_result.detail)],
    ['Solicitante',esc(d.requested_by||'Não informado')],
    ['Recebida em',esc(date(d.created_at))],
    d.priority&&['Prioridade','Atende antes das demandas sem prioridade'],
    c?.score&&['Score',`${esc(scoreText(c.score))} (ordena a fila entre demandas da mesma prioridade)`],
    x&&['Origem',(url?`<a href="${esc(url)}" target="_blank" rel="noopener noreferrer">Card ${esc(x.id)} do Azure DevOps</a>`:`Card ${esc(x.id)} do Azure DevOps`)+(x.type?' · '+esc(x.type):'')],
    d.linked_from&&['Demanda de origem',`<a href="${esc(demandHref(d.linked_from.demand_id||''))}">${esc(d.linked_from.title)}</a>`],
    col&&['No quadro',esc(col)],
    d.pr_url&&['Pull request',`<a href="${esc(safeURL(d.pr_url))}" target="_blank" rel="noopener noreferrer">${esc(d.pr_url)}</a>`],
    d.test?['Branch do card',mono(d.test.branch)]:['Branch',mono(d.branch||'Criada ao iniciar')],
    d.test?.head_sha&&['Commit do card em teste',mono(d.test.head_sha.slice(0,12),d.test.head_sha)],
    d.test?.pushed_sha&&['Testes publicados no commit',mono(d.test.pushed_sha.slice(0,12),d.test.pushed_sha)],
    ['Destino',mono(d.product.target_branch)],
    d.candidate_sha&&['Commit em validação',mono(d.candidate_sha.slice(0,12),d.candidate_sha)],
  ].filter(Boolean);
  // The bell of the product sits in "Quem responde" when there is one, here otherwise.
  return pxPanel('facts','Dados da demanda','',state.detail?.demand.id===d.id&&!state.detail.owner?bellHTML(d.product_id):'',`<dl class="px-facts">${facts.map(([k,v])=>`<dt>${k}</dt><dd>${v}</dd>`).join('')}</dl>`);
}
const wordCount=t=>String(t||'').split(/\s+/).filter(Boolean).length;
function requestSummaryHTML(d){
  const n=wordCount(d.description)+wordCount(d.acceptance);
  return pxPanel('request-summary','Pedido original','','',`<div class="px-clamp detail-clamp detail-clamp--long"><p class="px-clamp__text">${esc(d.description)}</p><a class="px-clamp__toggle" href="${esc(demandHref(d.id,'pedido'))}">Ver o pedido inteiro (${n.toLocaleString('pt-BR')} ${n===1?'palavra':'palavras'})</a></div>`);
}
// Pedido e proposta: the request, the proposal, the business rule, the linked demand, the problems
// older than the demand and the sources, one panel each, with what their blocks always showed. A
// decision button here leads to the decision in Agora (demandAction).
function requestTabHTML(d,c,runs){
  const backlog=state.detail.column==='backlog',decide=a=>demandActs(d,c).includes(a);
  const harness=Object.keys(stageNames).filter(s=>s!=='publish').map(s=>`<dt>${stageNames[s]}</dt><dd>${esc(d.stage_harness?.[s]&&d.stage_harness[s]!=='random'?harnessNames[d.stage_harness[s]]||d.stage_harness[s]:'Sorteio automático')}</dd>`).join('');
  const sources=sourcesBlock(d,can('demands.operate')&&sourcesChangeable(d));
  return pxPanel('request-panel','Pedido original',backlog?'EDITÁVEL NO BACKLOG':'PRESERVADO',decide('edit')?'<button type="button" class="px-btn px-btn--sm" data-request-edit>Editar</button>':'',
      `<div class="detail-label">O que precisa mudar</div><div class="prose">${esc(d.description)}</div><div class="detail-label">Critérios de aceite</div><div class="prose">${esc(d.acceptance||'Não informados. O time derivará critérios do pedido e registrará suas suposições.')}</div>${requestKind(d)}<div class="detail-label">Harness por etapa</div><dl class="px-facts">${harness}</dl>`)+
    followUpPanel(d)+contractPanel(d)+criteriaPanel(d)+findingsPanel(d)+commitChecksPanel(d)+bookPanel(d)+autonomyPanel(d)+
    (d.proposal?pxPanel('proposal-panel','Proposta',proposalPill(d),'',proposalBlock(d,decide('approve_proposal')||decide('return_proposal'),runs)):'')+
    (hasRule(d)?pxPanel('rule-panel','Regra de negócio',rulePill(d),'',ruleBlock(d,decide('accept_rule')&&!!d.rule_block)):'')+
    (hasLink(d)?pxPanel('link-panel','Demanda ligada',linkPill(d),'',linkBlock(d,state.detail.link,decide('skip_link')||decide('create_link'),decide('create_link'))):'')+
    (hasPre(d)?pxPanel('pre-panel','Problemas preexistentes',prePill(d),'',preBlock(d,decide('decide_preexisting')&&preUndecided(d).length>0)):'')+
    (hasUnv(d)?pxPanel('unv-panel','Não verificado pela plataforma',unvPill(d),'',unvBlock(d,decide('decide_unverifiable')&&unvUndecided(d).length>0)):'')+
    (sources?pxPanel('sources-panel','Fontes de consulta',sourcesPill(d),'',`<div class="att">${sources}</div>`):'');
}
// The acceptance criteria with the IDs the stages and the controller use, and the findings under the
// rule of what returns the demand (decision 92), as the server derived them.
const criteriaSources={request:'pedido',proposal:'proposta aprovada',preexisting:'problema anterior mandado resolver'};
function criteriaPanel(d){
  const items=state.detail?.demand?.id===d.id?state.detail.criteria||[]:[];if(!items.length)return '';
  return pxPanel('criteria-panel','Critérios da demanda',count(items.length,'critério','critérios').toUpperCase(),'',
    `<p class="px-muted small">Os identificadores que as etapas citam. Com a regra do que devolve a demanda ligada, um achado só devolve a demanda quando viola um destes critérios, é regressão no uso conhecido do produto ou risco de segurança introduzido pela demanda.</p><ul class="proposal-list">${items.map(i=>`<li><span class="px-mono">${esc(i.id)}</span> · ${esc(i.text)} <span class="px-muted small">(${esc(criteriaSources[i.source]||i.source)})</span></li>`).join('')}</ul>`);
}
function findingsPanel(d){
  const f=state.detail?.demand?.id===d.id?state.detail.findings:null;if(!f)return '';
  const line=x=>`<li><span class="px-mono">${esc(x.id)}</span> · ${esc(x.title)}${x.ground?` <span class="small">· ${esc(x.ground)}</span>`:''}${x.note?` <span class="px-muted small">(${esc(x.note)})</span>`:''}</li>`;
  const group=(t,l)=>l?.length?`<div class="detail-label">${esc(t)}</div><ul class="proposal-list">${l.map(line).join('')}</ul>`:'';
  return pxPanel('findings-panel','Achados e observações','','',group('Devolvem a demanda',f.blocking)+group('Devolveram a demanda e foram corrigidos',f.fixed)+group('Observações registradas (não devolvem a demanda)',f.observations)+group('Possíveis regressões fora do uso conhecido do produto (não devolvem a demanda)',f.outside));
}
// The results of the official checks of the commits of the demand (decision 93), the latest first.
const triggerNames={development:'fim do desenvolvimento',testing_start:'começo dos testes',testing_end:'fim dos testes'};
function commitChecksPanel(d){
  const list=(d.commit_results||[]).slice().reverse();if(!list.length)return '';
  return pxPanel('commit-checks-panel','Verificações por commit',count(list.length,'commit','commits').toUpperCase(),'',
    `<p class="px-muted small">O resultado das verificações oficiais de cada commit candidato. As etapas seguintes do mesmo commit usam o resultado aprovado em vez de rodar de novo; uma reprovação só entra aqui com a conferência do ambiente aprovada.</p><ul class="proposal-list">${list.map(r=>`<li><span class="px-mono">${esc((r.sha||'').slice(0,12))}</span> · ${r.passed?((r.whole?.length||r.covered?.length||r.stalled?.length)?'não devolveram a demanda ('+[...(r.stalled||[]).map(n=>esc(n)+' reprovou de novo as mesmas falhas no mesmo código e segue com ressalva'),...(r.whole||[]).map(n=>esc(n)+' falhou inteira com e sem a demanda'),...(r.covered||[]).map(n=>esc(n)+' falhou só em casos que também falham sem a demanda')].join('; ')+')':'passaram'):'reprovaram'+(r.failed?.length?' ('+r.failed.map(esc).join(', ')+')':'')} · ${esc(triggerNames[r.trigger]||r.trigger)}, rodada ${esc(r.run_id)} · ${esc(date(r.at))} · ${(r.duration_ms/1000).toFixed(1)} s</li>`).join('')}</ul>`);
}
// The evidence book (decision 94): per criterion, each proof, who produced it, on which commit, and
// whether it still holds (or why it fell).
const proofKindNames={test:'teste automatizado',run:'execução'};
const fellNames={production:'o código do produto mudou desde a prova',test_changed:'o arquivo do teste mudou',target:'integrada a outro commit da branch de destino',environment:'o ambiente de teste mudou',criterion:'o texto do critério mudou',commit:'o commit da prova não está mais no repositório'};
function bookPanel(d){
  const entries=state.detail?.demand?.id===d.id?state.detail.evidence_book||[]:[];if(!entries.length)return '';
  const items=state.detail.criteria||[];
  const status=p=>p.state==='valid'?'válida':p.state==='contested'?`contestada pelo achado ${esc(p.finding_id)}`:`caiu: ${esc(fellNames[p.fallen_reason]||p.fallen_reason)}${p.fallen_files?.length?' ('+p.fallen_files.map(esc).join(', ')+')':''}`;
  const line=p=>`<li class="${p.state==='valid'?'':'px-muted'}"><span class="px-mono">${esc(p.id)}</span> · ${esc(proofKindNames[p.kind]||p.kind)}${p.test_file?` <span class="px-mono">${esc(p.test_file)}</span>`:''}${p.ref&&p.ref!==p.test_file?` · <span class="px-mono">${esc(p.ref)}</span>`:''} · ${esc(stageNames[p.stage]||p.stage)}, execução ${esc(p.run_id)}, commit <span class="px-mono">${esc((p.commit||'').slice(0,12))}</span>${p.uses?.length?` · citada ${p.uses.length} vez(es)`:''} · ${status(p)}</li>`;
  const valid=entries.filter(p=>p.state==='valid').length;
  return pxPanel('book-panel','Livro de evidências',`${valid} VÁLIDA(S) DE ${entries.length}`,'',
    `<p class="px-muted small">O que já foi provado para cada critério e em que commit. Uma prova vale enquanto o código do produto não mudar desde ela; as etapas seguintes a citam em vez de refazer.</p>`+
    items.map(i=>{const l=entries.filter(p=>(p.criterion_id||'').toUpperCase()===i.id);return `<div class="detail-label">${esc(i.id)} · ${esc(i.text)}</div>${l.length?`<ul class="proposal-list">${l.slice().reverse().map(line).join('')}</ul>`:'<p class="px-muted small">Sem prova registrada.</p>'}`;}).join(''));
}
// The decisions taken without a person after the analysis (decision 95): each one, the problems older
// than the demand treated separately with their follow-up cards, and the criteria with a reservation.
const autoKindNames={finding_arbitrated:'Achado derrubado por arbitragem: observação',separate:'Problema anterior tratado separadamente, card aberto',separate_cited:'Problema anterior tratado separadamente, card já aberto citado',separate_no_card:'Problema anterior tratado separadamente, sem card',observation:'Problema anterior sem reprodução conferida: observação',reserve:'Critério com ressalva',reserve_pending:'Critério com ressalva pendente de conferência',reserve_dropped:'Ressalva retirada',not_stopped:'Etapa seguiu sem parar por problema anterior',finding_separate:'Achado de problema anterior separado',whole_check:'Verificação que falha inteira também na base: segue com ressalva',separate_confirmed:'Problema anterior já separado, confirmado por outra entrada',unverifiable_reserved:'Critério não verificável depois da análise: seguiu com ressalva',rule_contract:'Mudança de regra já aceita no contrato da análise',auto_retry:'Falha do Praxis: nova tentativa automática da etapa',environment_repair:'Ambiente da demanda reparado pelo controlador',stalled_check:'Verificação que reprovou de novo as mesmas falhas no mesmo código: segue com ressalva'};
const reservationNames={pending:'pendente de conferência pelos testes',accepted:'com ressalva: uma pessoa confere no PR/MR',dropped:'retirada'};
const demandLink=(id,text)=>`<a href="#/demands/${esc(id)}">${esc(text)}</a>`;
function autonomyPanel(d){
  const a=d.autonomy;if(!a||!(a.decisions||[]).length)return '';
  const problems=(a.problems||[]).map(p=>`<li><span class="px-mono">${esc(p.id)}</span> · ${esc(stageNames[p.stage]||p.stage)}, ciclo ${esc(p.iteration)} · ${esc(p.problem)}${p.where?` <span class="px-muted">(onde: ${esc(p.where)})</span>`:''}${(p.criteria||[]).length?` · impede provar ${p.criteria.map(esc).join(', ')}`:''}${(p.confirmations||[]).length?` · confirmado por ${p.confirmations.map(c=>esc(stageNames[c.stage]||c.stage)).join(', ')}`:''} · ${p.verified?(p.follow_up?`card de acompanhamento ${demandLink(p.follow_up,p.follow_up_ref||p.follow_up)}${p.cited?' (já estava aberto)':''}`:`sem card: ${esc(p.no_card||'')}`):`observação: ${esc(p.why||'reprodução não conferida')}`}</li>`).join('');
  const res=(a.reservations||[]).map(r=>`<li class="${r.state==='dropped'?'px-muted':''}"><span class="px-mono">${esc(r.criterion)}</span> · ${esc(r.text)} · problema ${esc(r.problem)} · ${esc(reservationNames[r.state]||r.state)}${r.reason?`: ${esc(r.reason)}`:''}</li>`).join('');
  // One line per problem and entry, as in the PR/MR (20/12/2026): the reservation of its criteria and a
  // finding of the same entry go with it; the record keeps every decision.
  const groups=[],byKey={},firstOfRun={},folded={},grouped=['separate','separate_cited','separate_no_card','separate_confirmed','reserve','reserve_pending'];
  for(const x of a.decisions){
    if(x.kind==='finding_separate'&&x.run_id){(folded[x.run_id]=folded[x.run_id]||[]).push(x);continue;}
    const key=grouped.includes(x.kind)&&x.problem?x.run_id+'|'+x.problem:'';
    let g=key&&byKey[key];
    if(!g){g={head:x,ids:[],pending:[],accepted:[],notes:[]};groups.push(g);if(key){byKey[key]=g;firstOfRun[x.run_id]=firstOfRun[x.run_id]||g;}}
    g.ids.push(x.id);
    if(x.kind==='reserve')g.accepted.push(...(x.criteria||[]));
    if(x.kind==='reserve_pending')g.pending.push(...(x.criteria||[]));
    if(!x.kind.startsWith('reserve')&&g.head.kind.startsWith('reserve'))g.head=x;
  }
  for(const [run,xs] of Object.entries(folded))for(const x of xs){const g=firstOfRun[run];if(g){g.ids.push(x.id);g.notes.push(x.text);}else groups.push({head:x,ids:[x.id],pending:[],accepted:[],notes:[]});}
  for(const g of groups)g.ids.sort((p,q)=>Number(p.slice(1))-Number(q.slice(1)));groups.sort((p,q)=>Number(p.ids[0].slice(1))-Number(q.ids[0].slice(1)));
  const list=groups.reverse().map(g=>{const x=g.head;const text=x.kind.startsWith('reserve')?'':x.text;return `<li><span class="px-mono">${esc(g.ids.join(', '))}</span> · ${esc(stageNames[x.stage]||x.stage)}, ciclo ${esc(x.iteration)} · <strong>${esc(autoKindNames[x.kind]||x.kind)}.</strong> ${esc(text)}${g.pending.length?` Critério(s) ${esc(g.pending.join(', '))} pendente(s) de conferência pelos testes.`:''}${g.accepted.length?` Critério(s) ${esc(g.accepted.join(', '))} com ressalva.`:''}${g.notes.length?` ${esc(g.notes.join(' '))}`:''}${x.follow_up?` ${demandLink(x.follow_up,'Abrir o card '+(x.follow_up_ref||''))}`:''}</li>`;}).join('');
  return pxPanel('autonomy-panel','Decisões tomadas sem uma pessoa',`${a.decisions.length} DECISÃO(ÕES)`,'',
    `<p class="px-muted small">Depois da análise, o Praxis decidiu sozinho, dentro do que a demanda aprovou (decisão 95). Tudo aqui também vai no PR/MR. Um problema anterior à demanda com reprodução conferida ganha um card de acompanhamento em espera, que nenhum agente assume até uma pessoa liberar.</p>`+
    (problems?`<div class="detail-label">Problemas anteriores à demanda</div><ul class="proposal-list">${problems}</ul>`:'')+
    (res?`<div class="detail-label">Critérios com ressalva</div><ul class="proposal-list">${res}</ul>`:'')+
    `<div class="detail-label">Decisões, da mais recente</div><ul class="proposal-list">${list}</ul>`);
}
// A demand the Praxis opened on hold for a problem older than other demands (decision 95): from which.
function followUpPanel(d){
  const f=d.follow_up;if(!f)return '';
  const origins=(f.origins||[]).map(o=>`<li>${demandLink(o.demand_id,o.title||o.demand_id)}${o.ref?` <span class="px-mono">${esc(o.ref)}</span>`:''} · ${esc(stageNames[o.stage]||o.stage)}, problema ${esc(o.problem)}: ${esc(o.text)}</li>`).join('');
  return pxPanel('follow-up-panel','Card de acompanhamento',d.status==='paused'?'EM ESPERA, ABERTO PELO PRAXIS':'ABERTO PELO PRAXIS','',
    `<p class="px-muted small">O Praxis abriu esta demanda sozinho, em espera, para um problema anterior a outra demanda, que ela tratou separadamente (decisão 95). Nenhum agente assume até uma pessoa liberar; nada foi escrito no quadro do produto.</p><div class="detail-label">De onde veio</div><ul class="proposal-list">${origins}</ul>`);
}
function bindRequestTab(d,runs){
  const b=$('[data-request-edit]');if(b)b.onclick=()=>demandAction('edit',d,runs,{button:b});
  bindProposal($('#proposal-panel'),d,refresh,runs);
  bindRule($('#rule-panel'),d,runs);
  bindLink($('#link-panel'),d,runs);
  bindPre($('#pre-panel'),d,runs);
  bindUnv($('#unv-panel'),d,runs);
  bindSources($('#sources-panel'),d,refresh);
}
// Execuções: one per stage and cycle, the latest first and open, with what the run reported.
// Artifacts of a run that ended do not change: they are read once.
const runFilesCache=new Map();
function runFiles(r){
  if(runFilesCache.has(r.id))return runFilesCache.get(r.id);
  const p=request('/runs/'+encodeURIComponent(r.id)+'/artifacts');
  if(r.finished_at){runFilesCache.set(r.id,p);p.catch(()=>runFilesCache.delete(r.id));}
  return p;
}
function runsTabHTML(d,runs){
  if(!runs.length)return pxNotice('Nenhuma execução ainda. A primeira aparece aqui quando um agente assumir a demanda.');
  return runsByStart(runs).reverse().map((r,i)=>runHTML(d,r,i===0)).join('');
}
function runHTML(d,r,open){
  const took=r.finished_at?`duração ${esc(span(Date.parse(r.finished_at)-Date.parse(r.started_at)))}`:`em andamento há <span data-since="${esc(r.started_at)}"></span>`,s=state.detail.screen;
  return `<details class="px-panel detail-run" data-run-id="${esc(r.id)}" data-more="run"${open?' open':''}><summary class="px-panel__head">${icon('chev')}<span class="detail-run__title"><strong>${esc(stageLabel(r.stage))} · ciclo ${esc(r.iteration)}</strong><span class="px-muted">${esc(runWho(r))} · ${esc(date(r.started_at))} · ${took}</span></span>${runPill(r.status)}</summary><div class="px-panel__body">`+
    (r.status==='running'?`<p class="px-muted">Em execução agora: a atividade ao vivo e a verificação em curso estão na aba Agora.</p>${s?.kind==='stage'?screenButton(s,`${stageNames[r.stage]} · ${d.title}`):''}`:'')+
    runTimes(r)+runSession(r)+(r.checkpoint_result?`<p class="px-muted">${esc(r.checkpoint_result.detail)}</p>`:'')+runPartial(r)+runRepairs(r)+structuredFindings(r)+runFindings(r)+(r.error?`<p class="form-error">${esc(r.error)}</p>`:'')+
    (r.report?.evidence?.length?`<details><summary>Evidências de verificação (${r.report.evidence.length})</summary>${r.report.evidence.map(e=>`<div class="form-hint"><strong>${esc(e.criterion)}</strong><br>${esc(e.action)}<br>${esc(e.result)}${e.artifact?`<br><span class="mono">${esc(e.artifact)}</span>`:''}</div>`).join('')}</details>`:'')+
    (r.report?.plan?.length?`<details><summary>Plano da etapa</summary><ul>${r.report.plan.map(f=>`<li>${esc(f)}</li>`).join('')}</ul></details>`:'')+
    ruleDetails(r)+runChecks(r,true)+(r.output_sha?`<div class="run-meta mono">Commit: ${esc(r.output_sha.slice(0,12))}</div>`:'')+guidanceLine(r.guidance)+
    `<div class="px-row detail-run__actions"><button type="button" class="px-btn px-btn--sm" data-activity="${esc(r.id)}">${icon('terminal')}Linha do tempo da atividade</button><button type="button" class="px-btn px-btn--sm" data-run-files="${esc(r.id)}">${icon('file')}Arquivos e evidências da execução</button></div></div></details>`;
}
function bindRunsTab(d,runs){
  bindCaseEvidence($('#content'));
  for(const r of runs){
    const box=$(`details.detail-run[data-run-id="${CSS.escape(r.id)}"]`);if(!box)continue;
    $('[data-run-files]',box).onclick=async()=>{try{
      const files=await runFiles(r);
      formDialog('Arquivos da execução','Evidências produzidas pelo agente nesta etapa.',files.length?files.map(f=>`<p><a href="${esc(f.url)}" download>${esc(f.name)}</a> <span class="muted small">${Math.ceil(f.size/1024)} KB</span></p>`).join(''):'<p class="muted">Nenhum arquivo disponível nesta execução.</p>',async()=>{},'Fechar');
    }catch(err){toast(err.message)}};
    // Screenshots of the run, when there are any: the button appears only then.
    runFiles(r).then(files=>{
      const images=files.filter(f=>f.image),row=$('.detail-run__actions',box);if(!images.length||!box.isConnected||$('[data-run-images]',row))return;
      row.insertAdjacentHTML('beforeend',`<button type="button" class="px-btn px-btn--sm" data-run-images>${icon('image')}Imagens da execução (${images.length})</button>`);
      $('[data-run-images]',row).onclick=()=>openGallery(`${stageNames[r.stage]||r.stage} · ciclo ${r.iteration}`,images);
    }).catch(()=>{});
  }
}
// Histórico (Praxis 2 DS, LinhaDoTempo): every event and every run, the newest first, under the run
// they happened in. Stage events are told by the runs; a gate event only while its run has not saved
// its results; an error that repeats the error of a run, by the run. It opens on the decisions and
// failures, and "Tudo" shows the rest: nothing is cut. A notice that did not go out is a failure of
// the delivery, not a step of the demand, and it repeats on every attempt: it stays in "Tudo".
const historyHuman=['coordination_outcome','question_answered','owner','guided','moved','control','priority','edited','cycles','limits','sources','source_included','proposal_approved','proposal_returned','rule_accepted','converted','link_created','link_skipped','preexisting_decided','unverifiable_decided','card_link_retry','card_refine_retry','card_move_retry','pr_checked','reopened','person_answered','route_changed'];
const historyFail=['error','agent_invalid','cycle_limit','impasse','vm_retry','card_link_failed','card_refine_failed','card_move_failed','pr_check_failed','link_cancelled','target_conflict'];
// The lines of the coordinator carry the mark of Praxis (is-auto); a failure of it is neutral.
const historyAuto=['coordination','coordination_failed','coordination_retry','coordinated','autonomy_skipped','coordination_loop','proof'];
// The environment of the demand (decision 102): a repair of the controller is a decision taken without
// a person, a restore loses what the demand wrote, so they open in the main filter; the requests of a
// person carry who asked (actor) and are human; a repair that did not resolve, or a request that failed
// or was interrupted, is a failure. Creation, start and stop stay in "Tudo".
const historyEnv=['environment_repair','environment_restored','environment_restarted','environment_removed'];
const historyEnvFail=e=>historyEnv.includes(e.kind)&&/não resolveu|não pôde ser refeita|^O pedido de .*(falhou|não foi feito|foi interrompido)/s.test(e.message||'');
const historyKey=['prerequisites_pending','prerequisite_supplement','prerequisites_recheck','prerequisites_checked','prerequisite_dismissed','prerequisites_uncataloged','prerequisite_outside_consulted','prerequisite_outside_used','prerequisite_outside_unreached','prerequisite_outside_ignored','coordination','coordinated','coordination_loop','proof','question_sent','question_expired','created','pr_open','pr_merged','pr_abandoned','pr_reopened','closed','awaiting_approval','rule_blocked','link_pending','preexisting_pending','unverifiable_pending','unverifiable_declared','human_check','given_up','refused','person_asked',...historyHuman,...historyFail,...historyEnv];
// How a line of the history is marked (historyEntry): its class and whether it opens in the main filter.
// failed is a failure the text of the event showed (a check that failed).
function historyEventMarks(e,failed){
  const env=historyEnv.includes(e.kind),fail=!!failed||historyFail.includes(e.kind)||historyEnvFail(e),human=!fail&&(historyHuman.includes(e.kind)||(env&&!!e.actor&&e.via!=='authorization'));
  // An action the coordinator took by itself (via authorization) is a line of the coordinator; the
  // repair of the environment by the controller is one too.
  const auto=historyAuto.includes(e.kind)||e.via==='authorization'||(env&&!e.actor&&!fail);
  return {cls:auto?'is-auto':human?'is-human':fail?'is-fail':'',key:fail||historyKey.includes(e.kind)};
}
const historyAll={};
function historyItems(data){
  const runs=data.runs,runErrors=new Set(runs.map(r=>r.error).filter(Boolean)),items=[];
  for(const e of data.events){
    if(['stage_started','stage_completed'].includes(e.kind))continue;
    if(e.kind==='error'&&runErrors.has(e.message))continue;
    if(e.kind==='check'&&runs.some(r=>r.stage==='testing'&&r.checks?.length&&r.started_at&&Date.parse(r.started_at)<=Date.parse(e.created_at)&&(!r.finished_at||Date.parse(e.created_at)<=Date.parse(r.finished_at)+1000)))continue;
    items.push({at:Date.parse(e.created_at),e});
  }
  for(const r of runs)items.push({at:Date.parse(r.started_at),r});
  items.sort((a,b)=>a.at-b.at);
  let g='Antes das execuções';
  for(const it of items){if(it.r)g=`${stageLabel(it.r.stage)} · ciclo ${it.r.iteration}`;it.group=g;}
  return items.reverse();
}
// The message of an event. A raw reason (the error of a stop, findings joined in one text, a problem
// declared) gives its first sentence and the count of its findings, with the whole text behind a
// control; what a person wrote goes whole.
function eventText(e){
  const m=String(e.message||'');
  if(e.kind==='pr_open')return {text:`<a href="${esc(safeURL(m))}" target="_blank" rel="noopener noreferrer">${esc(m)}</a>`};
  const chk=e.kind==='check'&&/^(.*): (true|false)$/.exec(m);
  if(chk)return {text:`${esc(chk[1])} · ${chk[2]==='true'?'passou':'falhou'}`,fail:chk[2]!=='true',ok:chk[2]==='true'};
  if(historyHuman.includes(e.kind)||historyAuto.includes(e.kind)||(m.length<=280&&m.split('\n').length<=3))return {text:esc(m)};
  const n=leadEnd(m),k=markCounts(m),counts=Object.keys(findingKinds).filter(x=>k[x]).map(x=>count(k[x],findingKinds[x][3],findingKinds[x][4])).join(', ');
  return {text:esc([n?m.substring(0,n):'',counts].filter(Boolean).join(' ')||'Registro longo, inteiro abaixo.'),
    more:`<details class="px-more" data-more="ev${esc(e.id)}"><summary>${icon('chev')}Ver o texto completo (${esc(lineSize(m))})</summary><div class="detail-event-text">${pxProse(m,'px-prose','ev'+e.id)}</div></details>`};
}
function historyEntry(d,it){
  if(it.r){
    const r=it.r,s=runSituation(r.status),cls=s.family==='done'?'is-ok':s.family==='fail'?'is-fail':'',key=s.family==='fail'||r.status==='interrupted';
    const took=r.finished_at?'duração '+span(Date.parse(r.finished_at)-Date.parse(r.started_at)):'em andamento';
    return `<li class="${cls}${key?' is-key':''}"><span class="px-timeline__icon">${icon(stageIcons[r.stage]||'info')}</span><div class="px-timeline__what">${esc(stageLabel(r.stage))} · ciclo ${esc(r.iteration)}: ${esc(s.label.toLowerCase())}<span>${esc(agentName(r.agent_id)||'Conta removida')} · ${esc(took)} · <a href="${esc(demandHref(d.id,'execucoes'))}" data-open-run="${esc(r.id)}">Ver a execução</a></span></div><time datetime="${esc(r.started_at)}">${esc(date(r.started_at))}</time></li>`;
  }
  // The event coordinated names the authorization that allowed it, a link for who may see it.
  const e=it.e,t=eventText(e),marks=historyEventMarks(e,t.fail),cls=marks.cls||(t.ok?'is-ok':''),key=marks.key;
  const use=e.kind==='coordinated'&&state.detail?.demand.id===d.id?state.detail.policy_uses?.[e.id]:null;
  // The message already says the rule; the line links to it, for who may see the authorizations.
  const by=use?.policy_id?`<span><a href="#/coordenador/autorizacoes" title="${esc(use.summary)}">Ver a autorização (${esc(lowerFirst(use.text))})</a></span>`:'';
  return `<li class="${cls}${key?' is-key':''}"><span class="px-timeline__icon">${icon(eventIcons[e.kind]||'info')}</span><div class="px-timeline__what">${esc(eventTitles[e.kind]||e.kind)}${t.text?`<span>${t.text}</span>`:''}${by}${t.more||''}</div><time datetime="${esc(e.created_at)}">${esc(date(e.created_at))}</time></li>`;
}
const historyIsKey=it=>it.r?['changes_requested','blocked','failed','interrupted'].includes(it.r.status):historyKey.includes(it.e.kind)||(it.e.kind==='check'&&/: false$/.test(it.e.message||''));
function historyHTML(d,items){
  if(!items.length)return pxNotice('Nenhum registro ainda. Cada passo da demanda, de quem a recebeu às decisões e execuções, aparece aqui.');
  const all=!!historyAll[d.id],keys=items.filter(historyIsKey).length;
  let html='',g=null;
  items.forEach((it,i)=>{
    if(it.group!==g){g=it.group;const any=items.some((x,j)=>j>=i&&x.group===g&&historyIsKey(x));html+=`<li class="px-timeline__group${any?' is-key':''}"><p class="px-overline">${esc(g)}</p></li>`;}
    html+=historyEntry(d,it);
  });
  return pxPanel('history','Histórico','',`<div class="px-row" role="group" aria-label="O que mostrar"><button type="button" class="px-btn px-btn--sm" data-history="key" aria-pressed="${!all}">Decisões e falhas (${keys})</button><button type="button" class="px-btn px-btn--sm" data-history="all" aria-pressed="${all}">Tudo (${items.length})</button></div>`,
    `<p class="px-muted" data-history-none${all||keys?' hidden':''}>Nenhuma decisão ou falha registrada. Veja tudo para os outros ${items.length} registros.</p><ol class="px-timeline detail-history${all?'':' is-filtered'}">${html}</ol>`);
}
function bindHistory(d){
  const root=$('#history');if(!root)return;
  $$('[data-history]',root).forEach(b=>b.onclick=()=>{
    const all=b.dataset.history==='all';historyAll[d.id]=all;
    $$('[data-history]',root).forEach(x=>x.setAttribute('aria-pressed',String((x.dataset.history==='all')===all)));
    $('.detail-history',root).classList.toggle('is-filtered',!all);
    $('[data-history-none]',root).hidden=all||!!$('.detail-history > li.is-key:not(.px-timeline__group)',root);
  });
}
// Anexos: the zip of the request, which can be swapped or removed when the state allows (the server
// checks again), and the images people sent with the returns of the proposal.
const returnImages=d=>(d.proposal_returns||[]).reduce((n,r)=>n+(r.images?.length||0),0);
const attachmentCount=d=>(d.attachment?1:0)+returnImages(d)+(d.supplements?.length||0);
function attachmentsTabHTML(d){
  const backlog=state.detail.column==='backlog',returns=d.proposal_returns||[];
  const att=attachmentShown(d,backlog)?pxPanel('attachment-panel','Anexo do pedido',attachmentPill(d,backlog),'',`<div class="att">${attachmentBlock(d,backlog)}</div>`):'';
  const imgs=returnImages(d)?pxPanel('return-images','Imagens das devoluções da proposta','','',returns.map((r,k)=>r.images?.length?pxGroup(`Devolução ${k+1} · ${esc(r.by)} · ${esc(date(r.at))}`,`<div class="gallery-grid rimg-thumbs">${r.images.map((img,j)=>`<button type="button" class="thumb" data-rimg="${k}:${j}" title="Ampliar"><img loading="lazy" src="${esc(returnImageURL(d,r,img))}" alt="${esc(img.name)}"><span>${esc(img.name)}</span></button>`).join('')}</div>`):'').join('')):'';
  const supplements=d.supplements?.length?pxPanel('supplements-panel','Arquivos enviados para os pré-requisitos','','',prerequisiteSupplementsHTML(d,d.supplements)):'';
  return (att||imgs||supplements?att+supplements+imgs:pxNotice('Nenhum anexo nesta demanda. O material de apoio (um .zip) só pode ser incluído enquanto a demanda está no Backlog. Arquivos solicitados nas pendências e imagens das devoluções também aparecem aqui.'))+
    (state.detail.runs.length?`<p class="px-muted">As imagens e os arquivos que cada execução produziu ficam na execução, na aba Execuções.</p>`:'');
}
function bindAttachments(d){
  bindAttachment($('#attachment-panel'),d,refresh);
  bindReturnImages($('#return-images'),d);
}
// Gallery of the screenshots of one run: thumbnails grouped by folder (one per gate) and,
// on click, the image enlarged with previous/next. Images come from the artifacts route (or the
// images of a returned proposal).
function openGallery(title,images){
  let current=-1;
  const src=f=>esc(f.url)+'?inline=1',label=f=>f.name.split('/').pop().replace(/\.[a-z]+$/i,'').replace(/_/g,' ');
  const folder=f=>f.name.split('/').slice(0,-1).filter(p=>p!=='prints').join(' / ')||'Execução';
  modal.className='';modal.innerHTML=`<div class="modal-head"><div><h2 id="modal-title">Imagens da execução</h2><p id="gallery-sub"></p></div><button type="button" class="icon-btn" data-dismiss aria-label="Fechar">${icon('close')}</button></div><div class="modal-body gallery-body" id="gallery-body"></div><div class="modal-foot" id="gallery-foot"></div>`;
  $$('[data-dismiss]',modal).forEach(b=>b.onclick=()=>modal.close());
  const body=$('#gallery-body'),foot=$('#gallery-foot'),sub=$('#gallery-sub');
  const grid=()=>{
    current=-1;sub.textContent=`${title} · ${images.length} imagem(ns). Clique para ampliar.`;
    const groups=[];images.forEach((f,i)=>{const k=folder(f);let g=groups.find(x=>x.k===k);if(!g)groups.push(g={k,items:[]});g.items.push([f,i]);});
    body.innerHTML=groups.map(g=>`<h3 class="gallery-group">${esc(g.k)}</h3><div class="gallery-grid">${g.items.map(([f,i])=>`<button type="button" class="thumb" data-shot="${i}" title="${esc(f.name)}"><img loading="lazy" src="${src(f)}" alt="${esc(label(f))}"><span>${esc(label(f))}</span></button>`).join('')}</div>`).join('');
    foot.innerHTML='<button class="btn" type="button" data-dismiss>Fechar</button>';
    $$('[data-shot]',body).forEach(b=>b.onclick=()=>show(Number(b.dataset.shot)));
    $$('[data-dismiss]',foot).forEach(b=>b.onclick=()=>modal.close());
  };
  const show=i=>{
    current=(i+images.length)%images.length;const f=images[current];
    sub.textContent=`${title} · ${current+1} de ${images.length}`;
    body.innerHTML=`<figure class="shot"><img src="${src(f)}" alt="${esc(label(f))}"><figcaption>${esc(f.name)}</figcaption></figure>`;
    foot.innerHTML=`<button class="btn" type="button" data-grid>Miniaturas</button><span class="gallery-nav"><button class="btn" type="button" data-step="-1">Anterior</button><button class="btn" type="button" data-step="1">Próxima</button></span><a class="btn" href="${esc(f.url)}" download>Baixar</a>`;
    $('[data-grid]',foot).onclick=grid;
    $$('[data-step]',foot).forEach(b=>b.onclick=()=>show(current+Number(b.dataset.step)));
    $('img',body).onclick=()=>show(current+1);
  };
  // Replacing the body drops the focus, so the keys are heard on the document while the gallery is open.
  const keys=e=>{if(current<0)return;if(e.key==='ArrowRight')show(current+1);else if(e.key==='ArrowLeft')show(current-1);else if(e.key==='Backspace')grid();};
  document.addEventListener('keydown',keys);modal.addEventListener('close',()=>document.removeEventListener('keydown',keys),{once:true});
  grid();if(!modal.open)modal.showModal();
}
function field(label,name,value='',placeholder='',type='text'){return `<label class="field"><span>${label}</span><input type="${type}" name="${name}" value="${esc(value)}" placeholder="${esc(placeholder)}"></label>`;}
function area(label,name,value='',placeholder=''){return `<label class="field"><span>${label}</span><textarea name="${name}" placeholder="${esc(placeholder)}">${esc(value)}</textarea></label>`;}
let controlID=0;
function select(label,name,options,value){const id='control-'+(++controlID);return `<div class="field"><label for="${id}">${label}</label><select id="${id}" name="${name}">${options.map(([v,l])=>`<option value="${esc(v)}" ${v===value?'selected':''}>${esc(l)}</option>`).join('')}</select></div>`;}
function routingFields(value,inherit=false){value=value||{};return `<div class="routing">${Object.keys(stageNames).filter(s=>s!=='publish').map(s=>select(stageNames[s],'route_'+s,[...(inherit?[['','Usar configuração do produto']]:[]),['random','Sorteio automático'],['claude','Claude Code'],['codex','Codex']],value[s]||(inherit?'':'random'))).join('')}</div>`;}
function routingData(fd,overrides=false){return Object.fromEntries(Object.keys(stageNames).filter(s=>s!=='publish').map(s=>[s,fd.get('route_'+s)||(overrides?'':'random')]).filter(([,h])=>h!==''));}
// The one <dialog> serves every dialog: the ones still on the older look clear the px classes a
// decision dialog leaves on it.
function formDialog(title,subtitle,body,save,button='Salvar'){
  modal.className='';modal.innerHTML=`<form id="modal-form"><div class="modal-head"><div><h2 id="modal-title">${title}</h2><p>${subtitle}</p></div><button type="button" class="icon-btn" data-dismiss aria-label="Fechar">${icon('close')}</button></div><div class="modal-body">${body}<p class="form-error" id="form-error" role="alert"></p></div><div class="modal-foot"><button class="btn" type="button" data-dismiss>Cancelar</button><button class="btn primary" type="submit">${button}</button></div></form>`;
  $$('[data-dismiss]',modal).forEach(b=>b.onclick=()=>modal.close());if(!modal.open)modal.showModal();
  $('#modal-form').onsubmit=async e=>{e.preventDefault();const b=$('button[type=submit]',e.target);b.disabled=true;$('#form-error').textContent='';try{await save(new FormData(e.target),e.target);modal.close();await refresh()}catch(err){$('#form-error').textContent=err.message;$('#form-error').scrollIntoView({block:'nearest'})}finally{b.disabled=false}};
}
// Confirmation of an action (Praxis 2 DS, Dialogo), in place of the confirmation of the browser,
// which showed no product, named nothing and was confirmed without reading. It has a <dialog> of its own
// (#ask) stacked by showModal over whatever is open: the form or decision under it keeps what was
// marked and typed, Esc closes only the confirmation, and the redraws wait for it (redrawDetail,
// refresh). o: title (the verb and the object: "Cancelar a demanda 4812?"), name (what is affected,
// whole), text (paragraphs: what happens, what is kept, whether it can be undone), list (what
// changes), after (paragraphs under the list), button (the verb of the action, never "OK"), back
// (the way out), danger (destructive or irreversible: danger-solid, and the focus starts on the
// way out). Texts are plain: escaped here. Resolves true only when confirmed; the way out, Esc and
// closing change nothing and give the focus back to the control that opened it.
function confirmDialog({title,name='',text=[],list=[],after=[],button,back='Voltar',danger=false}){
  if(ask.open)return Promise.resolve(false);
  const from=document.activeElement;
  ask.className='px px-dialog';ask.returnValue='';
  ask.innerHTML=`<header class="px-dialog__head"><div class="px-dialog__heading"><h2 class="px-dialog__title" id="ask-title">${esc(title)}</h2>${name?`<p class="px-dialog__sub">${esc(name)}</p>`:''}</div><button type="button" class="px-icon-btn" data-ask="" aria-label="Fechar">${icon('close')}</button></header>`+
    `<div class="px-dialog__body px-stack" id="ask-text">${[].concat(text).map(pxText).join('')}${list.length?pxList(list):''}${[].concat(after).map(pxText).join('')}</div>`+
    `<footer class="px-dialog__foot"><button type="button" class="px-btn" data-ask="">${esc(back)}</button><button type="button" class="px-btn ${danger?'px-btn--danger-solid':'px-btn--primary'}" data-ask="yes">${esc(button)}</button></footer>`;
  $$('[data-ask]',ask).forEach(b=>b.onclick=()=>ask.close(b.dataset.ask));
  ask.showModal();
  $(danger?'.px-dialog__foot [data-ask=""]':'[data-ask="yes"]',ask).focus();
  return new Promise(done=>ask.addEventListener('close',()=>{
    ask.innerHTML='';ask.className='';done(ask.returnValue==='yes');
    // The browser gives the focus back as the dialog closes; a control disabled at that moment (a
    // form being sent under it) gets it once enabled again.
    setTimeout(()=>{if(!ask.open&&(!document.activeElement||document.activeElement===document.body)&&from?.isConnected&&!from.disabled)from.focus({preventScroll:true});},0);
  },{once:true}));
}
// Tab stays in the confirmation: from the last control to the first and back.
ask.addEventListener('keydown',e=>{
  if(e.key!=='Tab')return;
  const f=$$('button',ask),i=f.indexOf(document.activeElement);
  if(e.shiftKey?i<=0:i===f.length-1){e.preventDefault();f.at(e.shiftKey?-1:0).focus();}
});
// The demand as a confirmation names it: its number when it has one.
const demandNo=(d,of='')=>({'':['a demanda ','esta demanda'],de:['da demanda ','desta demanda'],a:['à demanda ','a esta demanda'],em:['na demanda ','nesta demanda']}[of])[d.ref?0:1]+(d.ref||'');
// Decision (Praxis 2 DS, Decisao) in two containers with the same content: the decision dialog, for
// whoever decides from outside the page of the demand (the board, the list), and the block in Agora,
// on the page. A builder (decisionFor) gives the content: {d,verb,evidence,choice,body,button,ready,
// note,save,bind,left}; the evidence goes whole beside the options, each with what it does, and the
// footer says what the marked choice will do. o.body takes one column instead (decisions stacked one
// per problem). Options named "choice" show the <fieldset data-when> of the marked one; a hidden
// fieldset is disabled, so its fields neither validate nor reach the FormData. bindDecision runs a
// form of either container; after(form) shows the result once saved.
function bindDecision(form,o,after,synced){
  const submit=$('[type=submit]',form),error=$('[data-decision-error]',form),note=$('[data-decision-note]',form),radios=$$('input[name=choice]',form);
  // Nothing is decided without a choice: the page opens with none marked.
  radios.forEach(r=>r.required=true);
  const sync=()=>{
    const pick=$('input[name=choice]:checked',form)?.value;
    $$('fieldset[data-when]',form).forEach(f=>f.disabled=f.hidden=f.dataset.when!==pick);
    const none=radios.length>0&&!pick;
    submit.textContent=none?'Confirmar decisão':typeof o.button==='function'?o.button(pick):o.button||'Confirmar decisão';
    note.textContent=none?'Escolha o que fazer para confirmar.':o.note?o.note(form,pick):'';
    // Inactive until every choice is made, but still focusable: a click shows what is missing.
    if(o.ready||radios.length)submit.setAttribute('aria-disabled',String(none||(!!o.ready&&!o.ready(form,pick))));
    synced?.(form,pick);
  };
  form.addEventListener('change',sync);form.addEventListener('input',sync);sync();
  o.bind?.(form);
  form.onsubmit=async e=>{e.preventDefault();error.textContent='';
    // A choice that destroys asks first, over the form (o.ask, confirmDialog): giving up leaves the
    // form as it was, with the focus back on its button, and sends nothing.
    if(o.ask&&!await o.ask(new FormData(form),form))return;
    submit.disabled=true;
    try{await o.save(new FormData(form),form);await after(form)}catch(err){error.textContent=err.message;error.scrollIntoView({block:'nearest'})}finally{submit.disabled=false}};
}
// The dialog: the header says whose turn it is and what is decided. Closing (the button, "Decidir
// depois", Esc) and deciding both take the person back: o.back, when given, opens what the dialog
// replaced; without it, what was under the dialog stays where it was and gets the focus back. Once
// decided, o.done shows the result (a refresh by default).
function decisionDialog(o){
  const {d}=o,c=cardOf(d.id),wide=!!(o.evidence||o.body),opener=modal.open?null:document.activeElement;
  live.viewing=null;
  modal.className='px px-dialog'+(wide?' px-dialog--wide':'');
  modal.innerHTML=`<form id="modal-form"><header class="px-dialog__head"><div class="px-dialog__heading"><div class="px-row px-dialog__meta">${statusPill(situation(c,d.status))}${d.ref?`<span class="px-tag px-tag--strong">#${esc(d.ref)}</span>`:''}<span class="px-tag">${esc(stageLabel(stageOf(d,c)))} · ciclo ${esc(d.iteration)} de ${esc(cycleMax(d))}</span>${c?.waiting_since?`<span class="px-tag">Esperando há ${waitText(now()-Date.parse(c.waiting_since))}</span>`:''}</div><h2 class="px-dialog__title" id="modal-title">${esc(o.verb)}</h2><p class="px-dialog__sub">${esc(d.title)}</p></div><button type="button" class="px-icon-btn" data-dismiss aria-label="Fechar">${icon('close')}</button></header>`+
    (o.body?`<div class="px-dialog__body">${o.body}</div>`:wide?`<div class="px-dialog__split"><div class="px-stack">${o.evidence}</div><div class="px-stack">${o.choice}</div></div>`:`<div class="px-dialog__body px-stack">${o.choice}</div>`)+
    '<footer class="px-dialog__foot"><p class="px-field__error" id="form-error" data-decision-error role="alert"></p><p class="px-dialog__note" id="decision-note" data-decision-note aria-live="polite"></p><button class="px-btn" type="button" data-dismiss>Decidir depois</button><button class="px-btn px-btn--primary" type="submit"></button></footer></form>';
  const form=$('#modal-form');let sent=false;
  $$('[data-dismiss]',modal).forEach(b=>b.onclick=()=>modal.close());
  modal.addEventListener('close',()=>{if(!form.isConnected)return;modal.className='';if(o.back)o.back();else if(!sent&&opener?.isConnected)opener.focus();},{once:true});
  if(!modal.open)modal.showModal();
  bindDecision(form,o,async()=>{sent=true;modal.close();await (o.done||refresh)();});
  // Stacked on a narrow screen the options come after the evidence: the focus does not scroll past it.
  ($('input[name=choice]:checked',form)||$('.px-option input:not(:disabled)',form)||$('[required]:not(:disabled)',form)||$('textarea,input,select',form))?.focus({preventScroll:true});
  return form;
}
// The decisions of a demand and their builders. pick: the option already marked (the action the
// person chose); the page marks none.
const decisionPick={approve_proposal:'approve',return_proposal:'return',accept_rule:'accept',convert_rule:'convert',create_link:'create',skip_link:'skip'};
const decisionActs=[...Object.keys(decisionPick),'answer_contract','decide_preexisting','decide_unverifiable','cycles','guide'];
function decisionFor(act,d,runs,c=cardOf(d.id),pick=decisionPick[act]){
  if(act.endsWith('_proposal'))return proposalDecision(d,runs,pick);
  if(act.endsWith('_rule'))return ruleDecision(d,runs,pick);
  if(act.endsWith('_link'))return linkDecision(d,runs,pick,(c?c.actions:pageActs(d)).includes('create_link'));
  if(act==='decide_preexisting')return preDecision(d,runs);
  if(act==='decide_unverifiable')return unvDecision(d,runs);
  if(act==='answer_contract')return contractDecision(d,runs);
  if(act==='cycles')return cyclesDecision(d,runs);
  if(act==='guide')return guideDecision(d,runs);
  return null;
}
// The decision Agora holds when the next step is a decision (guiding a stopped demand included; a
// guide offered only in "Mais ações" keeps its dialog). acts: the actions of the next step this
// block answers.
function pageDecision(d,runs,c,step){
  const acts=step.used.filter(a=>decisionActs.includes(a));if(!acts.length)return null;
  const o=decisionFor(acts[0],d,runs,c,'');
  return o?{o,acts}:null;
}
function decisionBlock(d,o,acts){
  const stack=!!o.body,split=!stack&&!!o.evidence;
  const html=`<header class="px-decision__head"><h2 class="px-decision__title" id="decision-title">${esc(o.verb)}</h2><span class="px-tag">${esc(stageLabel(stageOf(d)))} · ciclo ${esc(d.iteration)} de ${esc(cycleMax(d))}</span></header>`+
    (stack?`<div class="detail-decision__stack">${o.body}</div>`:split?`<div class="px-decision__body"><div class="px-decision__evidence px-stack">${o.evidence}</div><div class="px-decision__choice">${o.choice}</div></div>`:`<div class="px-decision__choice">${o.choice}</div>`)+
    '<footer class="px-decision__foot"><p class="px-field__error" data-decision-error role="alert"></p><p class="px-decision__note" data-decision-note aria-live="polite"></p><button class="px-btn px-btn--primary" type="submit"></button></footer>';
  // The signature tells a redraw whether the decision on screen still asks the same (renderKeeping).
  return `<form class="px-decision detail-decision${stack?' detail-decision--stack':''}" id="decision" tabindex="-1" aria-labelledby="decision-title" data-demand="${esc(d.id)}" data-acts="${esc(acts.join(' '))}" data-sig="${hashText(html.replace(/decision-field-\d+/g,''))}">${html}</form>`;
}
// With several problems the next step says how many are still without a choice.
function bindPageDecision(d,dec){
  const n=dec.o.left?(dec.acts.includes('answer_contract')?contractLeft(d):dec.acts.includes('decide_unverifiable')?unvUndecided(d):preUndecided(d)).length:0;
  if(n>1)$('#next-step .px-next__main')?.insertAdjacentHTML('beforeend','<p class="px-next__text" id="next-left" aria-live="polite"></p>');
  // Once decided, the page opens at its top: the next step and the stages say the new state.
  bindDecision($('#decision'),dec.o,async()=>{await refresh();if(!$('#decision')){scrollTo(scrollX,0);$('#next-step')?.focus({preventScroll:true});}},f=>{
    const el=$('#next-left'),left=dec.o.left?.(f);if(!el)return;
    el.textContent=left?`Falta escolher o que fazer com ${left} de ${n}.`:`Os ${n} têm escolha: confirme no fim do bloco.`;
  });
}
// On the page, an action that the block in Agora decides leads to it (marking the option the person
// chose) instead of opening a dialog over the evidence.
function decideHere(act,d){
  const form=$('#decision');if(!form||form.dataset.demand!==d.id||!form.dataset.acts.split(' ').includes(act))return false;
  goTab(d.id,'agora');
  const r=decisionPick[act]&&$(`input[name=choice][value="${decisionPick[act]}"]`,form);
  if(r&&!r.disabled&&!r.checked){r.checked=true;r.dispatchEvent(new Event('change',{bubbles:true}));}
  scrollUnder(form);(r||form).focus({preventScroll:true});
  return true;
}
// Coordinator (decision 41, phase 1; Praxis 2 DS, Recomendacao): the diagnosis of the stop of now,
// as the server wrote it (api/coordination.go: state, risk class, phrases). It comes only with the
// coordinator on and a coordination for this stop; without it nothing of it is drawn. The decision
// never waits for it. Classes: safe has "Aplicar recomendação" and "Não aplicar"; judgment marks the
// recommended option of the decision ("Recomendada", never checked) and offers the suggested text;
// human only summarizes. v: the view; d: the demand; inDialog: in the evidence column of a dialog.
icons.arrow='<path d="M5 12h14M13 6l6 6-6 6"/>';
icons.compass='<circle cx="12" cy="12" r="8.5"/><path d="M15.5 8.5l-2 5-5 2 2-5 5-2z"/>';
const pxMark=(sm=false)=>`<span class="px-mark${sm?' px-mark--sm':''}" aria-hidden="true">${icon('arrow')}</span>`;
// The recommendation of a card, of a row and of the next step, in the words of the board.
const recLine=c=>c?.recommendation?`<p class="px-card__rec">${pxMark(true)}<span>${esc(c.recommendation)}</span></p>`:'';
// The notice of a recommendation just applied, shown once on the page of its demand.
let adviceDone=null;
function adviceHTML(v,d,inDialog=false){
  if(!v)return '';
  const tid=inDialog?'advice-title-dialog':'advice-title';
  const head=tags=>`<header class="px-advice__head">${pxMark()}<h3 class="px-advice__title" id="${tid}">${esc(v.title)}</h3>${tags||''}</header>`;
  const open=(cls='',more='')=>`<section class="px-advice${cls}"${inDialog?'':' id="advice" tabindex="-1"'} aria-labelledby="${tid}"${more}>`;
  if(v.state==='preparing')return open(' px-advice--wait',' aria-busy="true"')+head(`<span class="px-tag" data-ago="${esc(v.created_at)}"></span>`)+`<div class="px-advice__body">${pxText(v.note)}</div></section>`;
  if(v.state!=='ready')return open(' px-advice--wait')+head()+`<div class="px-advice__body">${pxText(v.note)}</div></section>`;
  const origin=(v.reevaluated?pxText(v.reevaluated):'')+(v.action_note?pxText(v.action_note):'');
  const level=v.level?`<span class="px-level"><span class="px-level__pips" aria-hidden="true">${[1,2,3].map(i=>`<i${i<=v.level?' class="is-on"':''}></i>`).join('')}</span>${esc(v.confidence)}</span>`:'';
  // A stop answered by rule, without a model, says so before anything else (engine/proof.go).
  // An answer of the model in the controller says so too (engine/coordmodel.go).
  const tags=(v.rule?`<span class="px-tag px-tag--strong">${esc(v.rule)}</span>`:'')+(v.answered?`<span class="px-tag">${esc(v.answered)}</span>`:'')+(v.cause?`<span class="px-tag">${esc(v.cause)}</span>`:'')+level;
  if(v.risk==='human')return open()+head(tags)+`<div class="px-advice__body">${origin}${pxText(v.diagnosis)}${v.points?.length?`<p class="px-overline">Pontos de atenção</p><ul class="px-points">${v.points.map(p=>`<li>${esc(p)}</li>`).join('')}</ul>`:''}${adviceCodeHTML(v.code)}</div></section>`;
  // Evidence that names a run of the demand is a citation that opens it (on the page).
  const cite=e=>e.run_id&&!inDialog?` <a class="px-cite" href="${esc(demandHref(d.id,'execucoes'))}" data-open-run="${esc(e.run_id)}">ver a execução</a>`:'';
  // The occurrence of the cause comes from the ledger of the demand (server), not from the model.
  const facts=(v.repeat?`<dt>Mesma causa</dt><dd>${esc(v.repeat)}${v.attempts?` · ${esc(v.attempts)} ${v.attempts===1?'tentativa anterior':'tentativas anteriores'}`:''}</dd>`:'')+(v.ladder&&v.repeat?`<dt>Escada da causa</dt><dd>${esc(v.ladder.charAt(0).toUpperCase()+v.ladder.slice(1))}</dd>`:'')+(v.history?`<dt>Histórico</dt><dd>${esc(v.history)}</dd>`:'')+(v.evidence?.length?`<dt>Evidência</dt><dd><ul class="px-evidence">${v.evidence.map(e=>`<li>${esc(e.text)}${cite(e)}</li>`).join('')}</ul></dd>`:'')+
    // The level of trust of the product (core/trust.go): the ceiling of full trust near or reached, and
    // what full trust would have done where the coordinator did not act.
    (v.trust?`<dt>Confiança do produto</dt><dd>${esc(v.trust)}${v.trust_ceiling?` · ${esc(v.trust_ceiling)}`:''}</dd>`:'')+
    (v.would_act?`<dt>Em confiança plena</dt><dd>${esc(v.would_act.charAt(0).toUpperCase()+v.would_act.slice(1))}</dd>`:'');
  let rec='';
  if(v.recommendation){
    const mine=can(v.permission),mark=v.action_note?null:v.mark;
    // "Sempre nesta situação" (phase 2): for who may save an authorization in the product of the
    // demand (the page says it), when the recommendation may become one.
    const always=v.authorizable&&!v.action_note&&adviceAuthorize(d)&&!v.outcome&&v.autonomy_tone!=='auto'?'<button type="button" class="px-btn" data-advice="always">Sempre nesta situação</button>':'';
    const acts=v.outcome?`<p class="px-advice__done px-muted">${esc(v.outcome)}</p>`:
      v.action_note?'':v.risk==='safe'?(mine?'<button type="button" class="px-btn px-btn--primary" data-advice="apply">Aplicar recomendação</button>'+always+'<button type="button" class="px-btn" data-advice="decline">Não aplicar</button>':'<p class="px-advice__done px-muted">Aplicar pede uma permissão que a sua conta não tem.</p>'):
      (inDialog?'':'<button type="button" class="px-btn" data-advice="go">Ir para a decisão</button>')+(mark?.text?'<button type="button" class="px-btn" data-advice="text">Usar este texto</button>':'')+always;
    rec=`<div class="px-advice__rec"><div class="px-advice__rec-main"><p class="px-overline">Recomendação</p><p class="px-advice__rec-title">${esc(v.recommendation)}</p>`+
      (v.strategy?`<p class="px-advice__rec-why">Estratégia: ${esc(v.strategy)}</p>`:'')+(v.why?`<p class="px-advice__rec-why">${esc(v.why)}</p>`:'')+(v.effect?`<p class="px-advice__rec-why">${esc(v.effect)}</p>`:'')+
      (mark?.text?`<p class="px-advice__rec-why">Texto sugerido: “${esc(mark.text)}”</p>`:'')+(v.risk_text?`<p class="px-advice__rec-why">Risco: ${esc(v.risk_text)}</p>`:'')+
      (v.autonomy?`<p class="px-advice__auto${v.autonomy_tone==='auto'?' is-auto':''}">${pxMark(true)}<span>${esc(v.autonomy)}</span></p>`:'')+
      `</div>${acts?`<div class="px-advice__actions">${acts}</div>`:''}</div>`;
  }else if(v.note)rec=pxText(v.note);
  const alts=v.alternatives?.length?`<details class="px-more"><summary>${icon('chev')}${v.alternatives.length===1?'1 alternativa descartada':v.alternatives.length+' alternativas descartadas'}</summary><dl class="px-facts">${v.alternatives.map(a=>`<dt>${esc(a.action)}</dt><dd>${esc(a.why_not)}</dd>`).join('')}</dl></details>`:'';
  return open()+head(tags)+`<div class="px-advice__body">${origin}${pxText(v.diagnosis)}${facts?`<dl class="px-facts">${facts}</dl>`:''}${v.ask_human?`<p class="px-advice__ask">${esc(v.ask_human)}</p>`:''}${rec}${alts}${adviceCodeHTML(v.code)}</div></section>`;
}
// The analysis of the code the model asked of an agent account (engine/codeask.go): the question and
// the answer, closed by default.
function adviceCodeHTML(c){
  if(!c)return '';
  return `<details class="px-more"><summary>${icon('chev')}Análise de código${c.account?' por '+esc(c.account):''}</summary><dl class="px-facts">`+
    `<dt>Pergunta do coordenador</dt><dd>${esc(c.question)}</dd><dt>Resposta</dt><dd>${pxText(c.answer)}</dd>`+
    (c.evidence?.length?`<dt>Onde no código</dt><dd><ul class="px-evidence">${c.evidence.map(e=>`<li>${esc(e)}</li>`).join('')}</ul></dd>`:'')+
    (c.confidence?`<dt>Confiança</dt><dd>${esc(c.confidence)}</dd>`:'')+`</dl></details>`;
}
// The option of the decision the coordinator recommends gets the tag "Recomendada"; nothing is
// checked: whoever decides marks it.
function markAdvice(form,v){
  const m=v?.state==='ready'&&!v.action_note&&v.risk==='judgment'&&v.mark;if(!form||!m)return;
  if(m.act==='decide_preexisting'||m.act==='decide_unverifiable')(m.choices||[]).forEach((c,k)=>{
    const label=$(`input[name="${m.act==='decide_unverifiable'?'unv':'pre'}${k}"][value="${CSS.escape(c)}"]`,form)?.closest('.px-option')?.querySelector('.px-option__label');
    if(label&&!$('.px-tag',label))label.insertAdjacentHTML('beforeend',' <span class="px-tag">Recomendada</span>');
  });
}
// "Usar este texto": the suggested text (and, for more cycles, how many) goes to the fields of the
// decision, where the person edits it and confirms.
function useAdviceText(form,v){
  const m=v.mark,t=form&&$('[name=text]',form);if(!m||!t)return;
  t.value=m.text||'';const n=$('[name=additional]',form);if(n&&m.n)n.value=m.n;const st=$('[name=strategy]',form);if(st&&m.strategy)st.value=m.strategy;
  t.dispatchEvent(new Event('input',{bubbles:true}));t.focus();
}
// Binds the buttons of the block in root. form: the decision it serves; done: after applying.
function bindAdvice(root,v,d,form,done=refresh){
  if(!root||!v||v.action_note)return;
  $$('[data-advice]',root).forEach(b=>b.onclick=async()=>{
    const a=b.dataset.advice;
    if(a==='text')return useAdviceText(form||$('#decision'),v);
    if(a==='go'){const f=$('#decision');if(f){scrollUnder(f);f.focus({preventScroll:true});}return;}
    if(a==='decline')return declineAdvice(v,d,done);
    if(a==='apply')return applyAdvice(v,d,b,done);
    if(a==='always')return policyOpen('/policies/form?coordination='+encodeURIComponent(v.id),done);
  });
}
// Whether the person may save an authorization for the product of the demand d: the page of the
// demand says it (GET /demands/{id}, authorize); elsewhere nothing is offered.
const adviceAuthorize=d=>state.detail?.demand.id===d.id&&!!state.detail.authorize;
async function applyAdvice(v,d,b,done=refresh){
  if(b)b.disabled=true;
  try{
    const r=await send('/demands/'+encodeURIComponent(d.id)+'/coordination/apply',{coordination_id:v.id});
    adviceDone={id:d.id,text:r.message};
    if(modal.open)modal.close();
    toast(r.message);await done();
  }catch(err){toast(err.message)}finally{if(b)b.disabled=false}
}
// "Não aplicar", with an optional reason: recorded with the name of the person; the stop stays open.
function declineAdvice(v,d,done=refresh){
  const back=modal.open?null:document.activeElement;
  // "Nunca recomendar isto nesta situação" (phase 2): an authorization of mode never in the product of
  // the demand, for who may save one.
  const never=v.authorizable&&adviceAuthorize(d)?`<label class="checkbox-label"><input type="checkbox" name="never">Nunca recomendar isto nesta situação, neste produto</label><p class="form-hint">Vira uma autorização no seu nome, em Coordenador, Autorizações: o coordenador continua diagnosticando, mas não recomenda mais esta ação. Pode ser revogada a qualquer momento.</p>`:'';
  formDialog('Não aplicar a recomendação',esc('A recomendação fica registrada como não aplicada, com o seu nome. A parada continua esperando a sua decisão.'),
    area('Por quê (opcional)','reason','','Ex.: vou ajustar o cadastro do produto antes de retomar.')+never,
    async fd=>{const r=await send('/demands/'+encodeURIComponent(d.id)+'/coordination/decline',{coordination_id:v.id,reason:fd.get('reason')||'',never:fd.get('never')==='on'});toast(r.message||'Registrado: a recomendação não foi aplicada.');if(done!==refresh)setTimeout(done,0);},'Registrar');
  modal.addEventListener('close',()=>{if(back?.isConnected)back.focus({preventScroll:true});},{once:true});
}
// Autorizacao (Praxis 2 DS; decision 41, phase 2): the rules by which a person lets the coordinator act
// by itself. The server writes every phrase (api/policy.go) and saves only from the click of a person
// who may save it; the coordinator and the chat only suggest, and a suggestion is this dialog,
// prefilled, to review. Nothing here is "política" on the screen.
const policyRule=(parts,id)=>`<p class="px-policy__rule"${id?` id="${id}"`:''}>${(parts||[]).map(p=>p.strong?`<strong>${esc(p.text)}</strong>`:esc(p.text)).join('')}</p>`;
const policyModes=[['always','Sempre','Age sozinho toda vez que tudo casar.'],['once','Uma vez','Age sozinho uma vez; depois a autorização se encerra.'],['ask','Perguntar','Só recomenda; toda ação espera uma pessoa.'],['never','Nunca','Não recomenda esta ação nesta situação.']];
const lowerFirst=s=>s?s[0].toLowerCase()+s.slice(1):s;
const policyModeName=m=>(policyModes.find(x=>x[0]===m)||[])[1]||'';
async function policyOpen(path,done=refresh){
  let f;try{f=await request(path);}catch(err){toast(err.message);return;}
  policyDialog(f,done);
}
// The dialog of a rule (new from a recommendation or from the chat, or the edit of a saved one): the
// rule as a sentence, the closed conditions as fields, the fixed ones as facts, and what saving does.
function policyDialog(f,done=refresh){
  const p=f.policy,c=p.conditions||{},opener=modal.open?null:document.activeElement,edit=!!p.id;
  // The products the rule holds in, each one a checkbox. A scope without products is every product
  // (only for who manages the coordinator): all marked, and saved as such again.
  const picked=p.scope?.product_ids||[],every=!picked.length&&f.allow_all;
  const productField=`<fieldset class="policy-products"><legend class="px-field__label">Produtos em que vale</legend><div class="policy-products__list">${f.products.map(x=>`<label class="policy-product"><input type="checkbox" name="product" value="${esc(x.id)}"${every||picked.includes(x.id)?' checked':''}><span>${esc(x.name)}</span></label>`).join('')}</div>`+
    `<div class="px-row"><button type="button" class="px-btn px-btn--sm" data-policy-all>Selecionar todos os produtos</button></div><span class="px-field__hint">${f.allow_all?'Com todos marcados, a autorização vale também para os produtos cadastrados depois.':'Você autoriza só nos produtos de que é responsável.'}</span></fieldset>`;
  const kind=(p.scope?.kinds||[]).length===1?p.scope.kinds[0]:'';
  const sel=(id,name,opts,val)=>`<select class="px-select" id="${id}" name="${name}">${opts.map(([v,l])=>`<option value="${esc(v)}"${v===val?' selected':''}>${esc(l)}</option>`).join('')}</select>`;
  const num=(name,min,max,val)=>id=>`<input class="px-input" id="${id}" type="number" name="${name}" min="${min}" max="${max}" value="${esc(val??'')}" required>`;
  const keys=f.keys||[],templates=[...(c.templates||[])];
  while(templates.length<Math.min(5,(c.templates||[]).length+1))templates.push('');
  const acts=p.mode!=='never'&&p.mode!=='ask';
  const fields=`<div class="policy-grid">`+
    pxField('Modo',id=>sel(id,'mode',policyModes.map(([v,l])=>[v,l]),p.mode))+
    pxField('Tipo de demanda',id=>sel(id,'kind',[['','Correção e melhoria'],['bug','Só correção'],['improvement','Só melhoria']],kind))+
    `<div class="policy-acts px-stack"${acts?'':' hidden'} data-policy-acts>`+`<div class="policy-grid">`+
    pxField('Vezes por demanda',num('max_per_demand',1,10,c.max_per_demand||1))+
    pxField('Vezes por dia',num('max_per_day',1,200,c.max_per_day||20))+
    pxField('Confiança mínima',id=>sel(id,'min_confidence',[['high','Alta'],['medium','Média']],c.min_confidence||'high'),'Com confiança baixa o coordenador nunca age.')+
    pxField('Horário',id=>`<span class="policy-hours"><input class="px-input" id="${id}" type="time" name="from" value="${esc(c.only_between?.from||'')}" aria-label="Das"><span>às</span><input class="px-input" type="time" name="to" value="${esc(c.only_between?.to||'')}" aria-label="Às"></span>`,'Vazio: a qualquer hora. No fuso da instalação.',true)+
    (keys.includes('max_n')?pxField('Ciclos de cada vez',num('max_n',1,3,c.max_n||1))+pxField('Até o total de ciclos',num('max_total_cycles',2,20,c.max_total_cycles||5)):'')+
    `</div>`+
    (keys.includes('only_if_limit_below_product')?`<label class="px-option"><input type="checkbox" name="only_if_limit_below_product"${c.only_if_limit_below_product?' checked':''}><span><span class="px-option__label">Só quando o limite da demanda for menor que o do cadastro</span><span class="px-option__then">Se o cadastro já é o limite, aplicar não muda nada: a parada espera uma pessoa.</span></span></label>`:'')+
    // The strategy of a guidance (core/ladder.go): the rule covers any text of that strategy, and the
    // template, filled from the stop, goes before the coordinator's text. Without one, guide keeps
    // the exact texts below and more cycles takes any guidance.
    (keys.includes('strategy')?`<div class="px-stack"><p class="px-overline">Estratégia da orientação</p>`+
      pxField('Estratégia',id=>sel(id,'strategy',[['',keys.includes('templates')?'Só os textos aprovados abaixo':'Qualquer orientação, sem estratégia'],['any','Qualquer estratégia'],...strategyOptions()],c.strategy||''),'Com uma estratégia, o coordenador orienta sozinho com qualquer texto dela; as palavras são dele.')+
      `<div data-policy-template${c.strategy?'':' hidden'}>`+pxField('Modelo de orientação',id=>`<textarea class="px-textarea" id="${id}" name="strategy_template" rows="2">${esc(c.template||'')}</textarea>`,'Vai antes do texto do coordenador, com os campos preenchidos pela parada: '+esc((state.system?.template_fields||[]).map(x=>x.field+' ('+x.text+')').join(', '))+'. Um campo sem valor vira “não informado”.',true)+`</div></div>`:'')+
    (keys.includes('templates')?`<div class="px-stack" data-policy-texts${c.strategy?' hidden':''}><p class="px-overline">Textos aprovados</p><p class="px-muted">O coordenador só orienta sozinho com um destes textos, idêntico. Outro texto vira recomendação comum.</p>${templates.map((t,i)=>pxField('Texto '+(i+1),id=>`<textarea class="px-textarea" id="${id}" name="template" rows="2">${esc(t)}</textarea>`,'',i>0)).join('')}</div>`:'')+
    `</div>`+
    `</div>`+productField+
    // After "Rejeitar e sugerir outra ação": the rejected action may stop being recommended too.
    (f.never?`<label class="px-option"><input type="checkbox" name="never_action" checked><span><span class="px-option__label">Também deixar de recomendar ${esc(f.never.label)} nesta situação</span><span class="px-option__then">Uma segunda autorização, de modo “Nunca”, nos mesmos produtos. Pode ser revogada à parte.</span></span></label>`:'')+
    pxField('Observação',id=>`<textarea class="px-textarea" id="${id}" name="note" rows="2">${esc(p.note||'')}</textarea>`,'Fica junto da autorização: o coordenador a lê ao analisar as próximas paradas.',true);
  const fixed=(f.fixed||[]).length?`<dl class="px-facts policy-fixed"><dt>Sempre vale</dt><dd>${pxList(f.fixed)}</dd></dl>`:'';
  const body=(f.lead?pxText(f.lead):'')+(f.accepts?`<section class="px-policy" aria-labelledby="policy-rule">`+
      `<header class="px-policy__head">${pxMark()}${policyRule(f.rule,'policy-rule')}<span class="px-tag px-tag--strong" data-policy-tag>${esc(policyModeName(p.mode))}</span></header>`+
      `<div class="px-policy__body px-stack">${fields}${fixed}</div></section>`+
      `<p class="px-muted">${esc(f.effect)}${f.apply_now?' '+esc('“Confirmar e aplicar agora” também aplica nesta parada: '+lowerFirst(f.apply_text)+'.'):''}</p>`:
    pxNotice(esc(f.why||'Esta ação não aceita autorização.'),'alert'));
  modal.className='px px-dialog px-dialog--wide';
  modal.innerHTML=`<form id="modal-form"><header class="px-dialog__head"><div class="px-dialog__heading"><p class="px-overline">${edit?'Editar autorização':f.lead?'Transformar em autorização: nada vale antes de “Confirmar autorização”':f.origin==='screen'?'Nova autorização: nada vale antes de “Confirmar autorização”':'Sugestão para conferir: nada vale antes de “Confirmar autorização”'}</p><h2 class="px-dialog__title" id="modal-title">${edit?'Editar a autorização':'Autorizar o coordenador'}</h2><p class="px-dialog__sub">${esc(f.situation||'')}</p></div><button type="button" class="px-icon-btn" data-dismiss aria-label="Fechar">${icon('close')}</button></header>`+
    `<div class="px-dialog__body px-stack">${body}</div>`+
    `<footer class="px-dialog__foot"><p class="px-field__error" id="form-error" role="alert"></p><p class="px-dialog__note">${f.accepts?esc(edit?'Salvar a alteração autoriza de novo, no seu nome.':'Fica registrada no seu nome e pode ser revogada a qualquer momento.'):''}</p><button class="px-btn" type="button" data-dismiss>Agora não</button>`+
    (f.accepts&&f.apply_now?'<button class="px-btn" type="submit" value="apply">Confirmar e aplicar agora</button>':'')+
    (f.accepts?`<button class="px-btn px-btn--primary" type="submit" value="save">${edit?'Salvar alteração':'Confirmar autorização'}</button>`:'')+`</footer></form>`;
  const form=$('#modal-form');
  $$('[data-dismiss]',modal).forEach(b=>b.onclick=()=>modal.close());
  modal.addEventListener('close',()=>{if(!form.isConnected)return;modal.className='';if(opener?.isConnected)opener.focus({preventScroll:true});},{once:true});
  const modeSel=$('[name=mode]',form);
  if(modeSel)modeSel.onchange=()=>{const m=modeSel.value,a=m!=='never'&&m!=='ask';$('[data-policy-acts]',form).hidden=!a;$$('[data-policy-acts] input,[data-policy-acts] select,[data-policy-acts] textarea',form).forEach(x=>x.disabled=!a);$('[data-policy-tag]',form).textContent=policyModeName(m);const r=$('#policy-rule',form);if(r&&f.rules?.[m])r.outerHTML=policyRule(f.rules[m],'policy-rule');};
  modeSel?.onchange?.();
  // A strategy shows its template and hides the exact texts; without one, the other way around.
  const stratSel=$('[name=strategy]',form);
  if(stratSel)stratSel.onchange=()=>{const on=!!stratSel.value,tpl=$('[data-policy-template]',form),texts=$('[data-policy-texts]',form);if(tpl)tpl.hidden=!on;if(texts)texts.hidden=on;};
  // "Selecionar todos os produtos" marks every product; with all marked it clears the choice.
  const boxes=$$('[name=product]',form),allBtn=$('[data-policy-all]',form);
  const syncAll=()=>{if(allBtn)allBtn.textContent=boxes.length&&boxes.every(x=>x.checked)?'Limpar a seleção':'Selecionar todos os produtos';};
  if(allBtn)allBtn.onclick=()=>{const on=!boxes.every(x=>x.checked);boxes.forEach(x=>x.checked=on);syncAll();};
  boxes.forEach(x=>x.onchange=syncAll);syncAll();
  if(!modal.open)modal.showModal();
  form.onsubmit=async e=>{
    e.preventDefault();const fd=new FormData(form),b=e.submitter,err=$('#form-error');err.textContent='';
    const from=String(fd.get('from')||''),to=String(fd.get('to')||'');
    const chosen=fd.getAll('product').map(String);
    if(!chosen.length){err.textContent='Marque pelo menos um produto.';return;}
    const pol={situation:p.situation,action:p.action,mode:fd.get('mode'),scope:{product_ids:f.allow_all&&chosen.length===f.products.length?[]:chosen,kinds:fd.get('kind')?[fd.get('kind')]:[]},
      conditions:{max_per_demand:Number(fd.get('max_per_demand'))||0,max_per_day:Number(fd.get('max_per_day'))||0,min_confidence:String(fd.get('min_confidence')||''),
        only_between:from||to?{from,to}:null,max_n:Number(fd.get('max_n'))||0,max_total_cycles:Number(fd.get('max_total_cycles'))||0,
        only_if_limit_below_product:fd.get('only_if_limit_below_product')==='on',templates:fd.get('strategy')?[]:fd.getAll('template').map(String),
        strategy:String(fd.get('strategy')||''),template:fd.get('strategy')?String(fd.get('strategy_template')||''):''},note:String(fd.get('note')||'')};
    if(b)b.disabled=true;
    try{
      const r=await send(edit?'/policies/'+encodeURIComponent(p.id):'/policies',{policy:pol,origin:f.origin,coordination_id:f.apply_now||'',apply_now:b?.value==='apply',never_action:f.never&&fd.get('never_action')==='on'?f.never.action:''},edit?'PUT':'POST');
      modal.close();toast(r.message);await done();
    }catch(x){err.textContent=x.message}finally{if(b)b.disabled=false}
  };
  ($('select,input,textarea',form)||$('[data-dismiss]',form))?.focus({preventScroll:true});
}
// An authorization in the list (Coordenador, Autorizações; the product of its owner): the rule, the
// scope and the conditions, who authorized, the use with the latest actions, and Editar and Revogar.
function policyCard(v,i){
  const id='policy-'+i;
  const facts=[...v.facts.map(x=>`<dt>${esc(x.label)}</dt><dd>${esc(x.text)}</dd>`),v.note?`<dt>Observação</dt><dd>${esc(v.note)}</dd>`:'',
    `<dt>Uso</dt><dd>${esc(v.used)}${v.recent.length?`<ul class="px-list policy-uses">${v.recent.map(u=>`<li><a href="${esc(demandHref(u.demand_id,'historico'))}">${u.ref?'#'+esc(u.ref)+' · ':''}${esc(u.title)}</a><span class="px-muted"> · ${esc(u.when)} · ${esc(u.text)}</span></li>`).join('')}</ul>`:''}</dd>`].join('');
  const who=[v.authorized,v.changed,v.revoked].filter(Boolean).join(' · ');
  return `<section class="px-policy"${v.revoked?' data-revoked="true"':''} id="${esc('autorizacao-'+v.id)}" aria-labelledby="${id}"><header class="px-policy__head">${policyRule(v.rule,id)}<span class="px-tag${v.strong?' px-tag--strong':''}">${esc(v.tag)}</span></header>`+
    `<div class="px-policy__body"><dl class="px-facts">${facts}</dl></div>`+
    `<footer class="px-policy__foot"><p>${esc(who)}</p>${v.can_edit?`<button type="button" class="px-btn px-btn--sm" data-policy-edit="${esc(v.id)}">Editar</button><button type="button" class="px-btn px-btn--sm px-btn--danger" data-policy-revoke="${esc(v.id)}">Revogar</button>`:''}</footer></section>`;
}
// The list of authorizations: the active ones and, folded, the ended ones (revoked or used up).
function policiesHTML(list){
  if(!list)return pxNotice('Não foi possível carregar as autorizações agora.','alert');
  const ended=list.ended.length?`<details class="px-more" data-more="policies-ended"><summary>${icon('chev')}${esc(count(list.ended.length,'autorização encerrada','autorizações encerradas'))}: revogadas ou já usadas</summary><div class="px-stack">${list.ended.map((v,i)=>policyCard(v,'e'+i)).join('')}</div></details>`:'';
  const canNew=list.choices?.length&&(list.manage||list.products?.length);
  const head=canNew?`<div class="policy-new"><p class="px-muted">Diga de antemão o que o coordenador pode fazer sozinho em cada tipo de parada. Só vale com o modo em “Age com autorização”.</p><button type="button" class="px-btn px-btn--primary" data-policy-new>${icon('plus')}Nova autorização</button></div>`:'';
  const none=canNew?'Nenhuma autorização ativa. Crie uma em “Nova autorização”, ou a partir de uma recomendação do coordenador, em “Sempre nesta situação”. Toda autorização é conferida e confirmada por uma pessoa.':'Nenhuma autorização ativa. Elas nascem de uma recomendação do coordenador, em “Sempre nesta situação”, ou de uma sugestão na conversa com o Praxis, sempre conferidas por uma pessoa.';
  return `<div class="px-stack">`+head+(list.items.length?list.items.map((v,i)=>policyCard(v,'a'+i)).join(''):pxNotice(none))+ended+`</div>`;
}
// A rule written ahead of any stop (Coordenador, Autorizações): the situation, what the coordinator
// may do in it and the product, from the closed list of the server (core.PolicyChoices); then the
// same dialog of a rule, to set the limits and confirm. Nothing is saved in this first step.
function policyNew(list,done=refresh){
  const opener=document.activeElement,ch=list.choices||[];
  const products=[...(list.products||[]).map(x=>[x.id,x.name]),...(list.manage?[['','Todos os produtos']]:[])];
  const opts=o=>o.map(([v,l])=>`<option value="${esc(v)}">${esc(l)}</option>`).join('');
  modal.className='px px-dialog';
  modal.innerHTML=`<form id="modal-form"><header class="px-dialog__head"><div class="px-dialog__heading"><p class="px-overline">Nova autorização</p><h2 class="px-dialog__title" id="modal-title">O que o coordenador pode fazer sozinho</h2><p class="px-dialog__sub">Escolha a parada e a ação. No passo seguinte você define os limites e confirma.</p></div><button type="button" class="px-icon-btn" data-dismiss aria-label="Fechar">${icon('close')}</button></header>`+
    `<div class="px-dialog__body px-stack">`+
    pxField('Situação',id=>`<select class="px-select" id="${id}" name="situation">${opts(ch.map(c=>[c.situation,c.when]))}</select>`)+
    pxField('O coordenador pode',id=>`<select class="px-select" id="${id}" name="action"></select>`)+
    pxField('Produto',id=>`<select class="px-select" id="${id}" name="product">${opts(products)}</select>`,list.manage?'':'Você autoriza só nos produtos de que é responsável.')+
    `<p class="px-muted">Aprovar ou devolver proposta, regra de negócio, demanda ligada, cancelar e mover não aparecem aqui: são sempre de uma pessoa.</p></div>`+
    `<footer class="px-dialog__foot"><p class="px-field__error" id="form-error" role="alert"></p><button class="px-btn" type="button" data-dismiss>Cancelar</button><button class="px-btn px-btn--primary" type="submit">Continuar</button></footer></form>`;
  const form=$('#modal-form'),sit=$('[name=situation]',form),act=$('[name=action]',form);
  const fill=()=>{act.innerHTML=opts((ch.find(c=>c.situation===sit.value)?.actions||[]).map(a=>[a.action,a.do]));};
  sit.onchange=fill;fill();
  $$('[data-dismiss]',modal).forEach(b=>b.onclick=()=>modal.close());
  modal.addEventListener('close',()=>{modal.className='';if(opener?.isConnected)opener.focus({preventScroll:true});},{once:true});
  if(!modal.open)modal.showModal();
  form.onsubmit=async e=>{
    e.preventDefault();const fd=new FormData(form),b=e.submitter,err=$('#form-error');err.textContent='';
    if(b)b.disabled=true;
    try{policyDialog(await request('/policies/form?situation='+encodeURIComponent(fd.get('situation'))+'&action='+encodeURIComponent(fd.get('action'))+'&product='+encodeURIComponent(fd.get('product'))),done);}
    catch(x){err.textContent=x.message;if(b)b.disabled=false}
  };
  sit.focus({preventScroll:true});
}
function bindPolicies(root,list,done=refresh){
  if(!root||!list)return;
  const all=[...list.items,...list.ended];
  const add=$('[data-policy-new]',root);if(add)add.onclick=()=>policyNew(list,done);
  $$('[data-policy-edit]',root).forEach(b=>b.onclick=()=>policyOpen('/policies/form?policy='+encodeURIComponent(b.dataset.policyEdit),done));
  $$('[data-policy-revoke]',root).forEach(b=>b.onclick=async()=>{
    const v=all.find(x=>x.id===b.dataset.policyRevoke);if(!v)return;
    const ok=await confirmDialog({title:'Revogar esta autorização?',name:v.summary,text:['O coordenador para de agir sozinho com ela a partir de agora; uma ação já feita não é desfeita.','Ela continua na lista, como revogada, com o seu nome.'],button:'Revogar',danger:true});
    if(!ok)return;
    b.disabled=true;
    try{const r=await send('/policies/'+encodeURIComponent(v.id)+'/revoke',{});toast(r.message);await done();}catch(err){toast(err.message)}finally{b.disabled=false}
  });
}
// Shared rooms keep messages separate from typed decisions. Capabilities come from /rooms, independently of the
// private assistant chat, its model, and its accounts. One bounded page is kept at a time.
const sharedRooms={active:null,drafts:{},attempts:{},decisionDrafts:{},decisionAttempts:{},reviewDrafts:{},reviewAttempts:{},inbox:null,route:''};
const sharedRoomPath=(id,tail='')=>'/rooms/'+encodeURIComponent(id)+(tail?'/'+tail:'');
const sharedRoomHref=id=>'#/rooms/'+encodeURIComponent(id);
const sharedRoomEntry=(kind,id)=>can('chat.use')?`<button type="button" class="px-btn px-btn--sm" data-team-room="${esc(id)}" data-room-kind="${esc(kind)}">${icon('team')}Sala da equipe</button>`:'';
function bindSharedRooms(root){
  $$('[data-team-room]',root).forEach(b=>b.onclick=()=>sharedRoomOpen({[b.dataset.roomKind+'_id']:b.dataset.teamRoom}));
}
function sharedRoomsReset(){
  const s=sharedRooms.active;sharedRooms.active=null;clearTimeout(s?.timer);
  sharedRooms.drafts={};sharedRooms.attempts={};sharedRooms.decisionDrafts={};sharedRooms.decisionAttempts={};sharedRooms.reviewDrafts={};sharedRooms.reviewAttempts={};sharedRooms.inbox=null;sharedRooms.route='';
  if(s){if(modal.open)modal.close();modal.innerHTML='';modal.onclick=null;modal.className='';}
}
function sharedRoomLanding(){
  const id=hashParts()[1];
  $('#content').innerHTML=`<section class="px px-panel"><header class="px-panel__head"><h1 class="px-panel__title">Sala da equipe</h1></header><div class="px-panel__body px-stack"><p>Conversa compartilhada entre os participantes da demanda ou do incidente. Cada mensagem tem autoria; conversar não aprova nem executa ações.</p>${id&&can('chat.use')?'<button type="button" class="px-btn" data-room-reopen>Abrir sala da equipe</button>':'<p>Você não tem acesso a esta sala. Entre com um acesso autorizado ou solicite um convite.</p>'}<a href="#/demands">Voltar às demandas</a></div></section>`;
  const b=$('[data-room-reopen]');if(b)b.onclick=()=>sharedRoomOpen({id});
}
function sharedRoomRoute(){
  const p=hashParts(),id=p[0]==='rooms'?p[1]:'';
  if(!id){sharedRooms.route='';return;}
  if(sharedRooms.route===id||!can('chat.use')||modal.open)return;
  sharedRooms.route=id;sharedRoomOpen({id});
}
function sharedRoomLive(s){return sharedRooms.active===s&&modal.open;}
function sharedRoomResponseCurrent(s,epoch){return sharedRoomLive(s)&&(s.accessEpoch||0)===epoch;}
function sharedRoomNotice(s,text){s.notice=text;const el=$('[data-room-notice]',modal);if(sharedRoomLive(s)&&el)el.textContent=text;}
function sharedRoomFailure(s,err){
  if(!sharedRoomLive(s))return;
  if([401,403,404].includes(err.status)){
    s.accessEpoch=(s.accessEpoch||0)+1;
    sharedRoomReviewInboxRemove(r=>r.room_id===s.id);
    s.view=null;s.context=null;s.editor=null;s.decisionEditor=null;s.reviewEditor=null;s.confirmation=null;s.denied=true;s.canAudit=!!err.response?.can_audit;clearTimeout(s.timer);
    $('#modal-title',modal).textContent='Sala da equipe';
    for(const key of ['log','people','editor','related','pages','questions','decisions','decision-editor','confirmation','reviews','review-editor'])$('[data-room-'+key+']',modal).innerHTML='';
    sharedRoomNotice(s,err.status===404?'Esta sala não está disponível.':'Você não tem mais acesso a esta sala. Solicite um convite ou a revisão do seu acesso. Seu texto não enviado foi preservado nesta sessão.');
  }else sharedRoomNotice(s,'Não foi possível atualizar a sala. '+err.message+' Seu rascunho foi preservado.');
  sharedRoomPatch(s);
}
function sharedRoomMessagesHTML(messages){
  return messages.length?messages.map(m=>`<article class="px-msg"><p class="px-msg__who">${m.role==='system'?'Registro da sala · ':''}${esc(m.author_name||'Pessoa indisponível')}${m.author_kind==='key'?' · Integração':''} · <time datetime="${esc(m.at)}">${esc(date(m.at))}</time></p><p class="px-msg__text">${esc(m.text)}</p></article>`).join(''):'<p class="px-muted">Ainda não há mensagens. Use a sala para conversar com as pessoas da equipe.</p>';
}
const sharedRoomPerson=p=>(p.name||'Pessoa indisponível')+(p.kind==='key'?' · Integração':'')+(p.active===false?' · acesso inativo':'');
function sharedRoomPeopleHTML(v){
  return `<p class="px-overline">Participantes (${v.participants.length})</p><ul class="px-list">${v.participants.map(p=>`<li>${esc(sharedRoomPerson(p))}</li>`).join('')}</ul>`+
    (v.can_manage&&!v.audit?'<button type="button" class="px-btn px-btn--sm" data-room-action="manage">Convidar ou remover pessoas</button>':'');
}
function sharedRoomPagePath(s,mode='',cursor=0){
  return sharedRoomPath(s.id,s.audit?'audit':'')+'?limit=50'+(mode?'&'+mode+'='+encodeURIComponent(cursor):'');
}
function sharedRoomPatch(s,scroll=false){
  if(!sharedRoomLive(s))return;
  const v=s.view,put=(key,html)=>{const el=$('[data-room-'+key+']',modal);if(el&&el.innerHTML!==html)el.innerHTML=html;};
  const field=$('[data-room-text]',modal),button=$('[data-room-action="send"]',modal);
  field.disabled=!v?.can_send||v.audit||s.denied;button.hidden=!v?.can_send||v.audit||s.denied;button.disabled=s.sending||s.busy;
  const create=$('[data-room-action="create"]',modal);create.hidden=!s.context?.can_create||!!v||s.denied;create.disabled=s.busy;
  const audit=$('[data-room-action="audit"]',modal);audit.hidden=!(s.context?.can_audit||s.canAudit)||!!v;audit.disabled=s.busy;
  $('[data-room-action="reload"]',modal).disabled=s.busy||s.confirming||s.decisionEditor?.saving||s.decisionEditor?.loading||s.reviewEditor?.saving;
  $('[data-room-compose-note]',modal).textContent=v?.audit?'Leitura para auditoria. Este acesso não permite enviar mensagens, preparar ou confirmar decisões.':v&&!v.can_send?'Seu acesso permite somente ler esta sala.':'Mensagens para as pessoas da sala. O Praxis não responde a estas mensagens. Decisões exigem preparar e confirmar o registro específico abaixo.';
  if(!v)return;
  $('#modal-title',modal).textContent=v.title||'Sala da equipe';
  put('people',sharedRoomPeopleHTML(v));
  put('questions',sharedRoomQuestionsHTML(v,s.questionsAfter));put('decisions',sharedRoomDecisionsHTML(v,s.decisionsBefore));sharedRoomDecisionPatch(s);
  put('reviews',sharedRoomReviewsHTML(v,s.reviewsBefore));sharedRoomReviewPatch(s);
  put('related',`<a href="${esc(sharedRoomHref(v.id))}">Link permanente desta sala</a>`+(v.demand_id?` · <a href="${esc(demandHref(v.demand_id))}">Ver demanda</a>`:'')+(v.related||[]).filter(x=>x.kind==='demand'||x.room_id).map(x=>`<p><a href="${esc(x.kind==='demand'?demandHref(x.id):sharedRoomHref(x.room_id))}">${esc(x.title)}</a></p>`).join('')+(v.related_truncated?'<p>A lista de demandas e incidentes relacionados é parcial.</p>':''));
  const log=$('[data-room-log]',modal),atEnd=log.scrollHeight-log.scrollTop-log.clientHeight<40;
  put('log',sharedRoomMessagesHTML(v.messages));if(scroll||atEnd)log.scrollTop=log.scrollHeight;
  put('pages',`<p class="px-muted">Até 50 mensagens por página.${s.mode?' Histórico anterior; volte às mais recentes para acompanhar a conversa.':''}</p><div class="px-row">${s.older?'<button type="button" class="px-btn px-btn--sm" data-room-action="older">Mensagens anteriores</button>':''}${s.newer?'<button type="button" class="px-btn px-btn--sm" data-room-action="newer">Mensagens seguintes</button>':''}${s.mode?'<button type="button" class="px-btn px-btn--sm" data-room-action="latest">Mais recentes</button>':''}</div>`);
  $$('[data-room-pages] button',modal).forEach(b=>b.disabled=s.busy);
  if(s.editor&&!v.can_manage){s.editor=null;put('editor','<p>Você não pode mais alterar os participantes desta sala.</p>');}
}
async function sharedRoomOpen(context){
  if(modal.open)return;
  const s={id:context.id||'',contextInput:context,key:context.id||Object.entries(context).map(([k,v])=>k+':'+v).join(''),view:null,mode:'',cursor:0,busy:true,sending:false,timer:0,notice:'Carregando a sala…'},back=document.activeElement;
  sharedRooms.active=s;
  modal.className='px px-dialog';
  modal.innerHTML=`<header class="px-dialog__head"><div class="px-dialog__heading"><p class="px-overline">Conversa compartilhada</p><h2 class="px-dialog__title" id="modal-title">Sala da equipe</h2><p class="px-dialog__sub">Mensagens visíveis aos participantes. A conversa privada com o Praxis fica separada.</p></div><button type="button" class="px-icon-btn" data-room-action="close" aria-label="Fechar sala da equipe">${icon('close')}</button></header>`+
    '<div class="px-dialog__body px-stack"><p data-room-notice role="status">Carregando a sala…</p><div class="px-row"><button type="button" class="px-btn px-btn--sm" data-room-action="reload">Atualizar sala</button><button type="button" class="px-btn px-btn--primary" data-room-action="create" hidden>Criar sala da equipe</button><button type="button" class="px-btn px-btn--sm" data-room-action="audit" hidden>Ler para auditoria</button></div><div data-room-related></div><details data-room-participants><summary>Participantes da sala</summary><div class="px-stack" data-room-people></div></details><div class="px-stack" data-room-editor></div><div class="px-stack" data-room-questions></div><div class="px-stack" data-room-decision-editor></div><div class="px-stack" data-room-confirmation></div><div class="px-stack" data-room-decisions></div><div class="px-stack" data-room-review-editor></div><div class="px-stack" data-room-reviews></div><div data-room-pages></div><div class="px-chat__log chat-audit" role="log" aria-label="Mensagens da equipe" data-room-log></div></div>'+
    '<form class="px-chat__compose" data-room-form><label class="px-field"><span class="px-field__label">Mensagem para a equipe</span><textarea class="px-textarea" data-room-text rows="3" maxlength="4000" disabled></textarea></label><p class="px-field__hint" data-room-compose-note>Mensagens para as pessoas da sala. O Praxis não responde nem executa ações aqui.</p><p class="px-field__error" data-room-error role="alert"></p><div class="px-row"><button type="submit" class="px-btn px-btn--primary" data-room-action="send" hidden>Enviar mensagem</button></div></form>';
  const field=$('[data-room-text]',modal);field.value=sharedRooms.drafts[s.key]||'';field.oninput=()=>{sharedRooms.drafts[s.key]=field.value;};
  $('[data-room-form]',modal).onsubmit=e=>{e.preventDefault();sharedRoomSend(s);};
  modal.onclick=e=>{
    const b=e.target.closest('button,a');if(!b||!modal.contains(b))return;
    if(b.tagName==='A'){modal.close();return;}
    const action=b.dataset.roomAction;if(!action||b.disabled)return;
    if(action==='close')return modal.close();
    if(action==='create')return sharedRoomLoad(s,true);
    if(action==='audit'){s.audit=true;s.denied=false;return sharedRoomLoad(s);}
    if(action==='reload')return sharedRoomLoad(s);
    if(action==='older')return sharedRoomPage(s,'before',s.view.first_sequence);
    if(action==='newer')return sharedRoomPage(s,'after',s.view.last_sequence);
    if(action==='latest')return sharedRoomPage(s);
    if(action==='questions-next')return sharedRoomSectionPage(s,'questions',s.view.questions_next_after);
    if(action==='questions-first')return sharedRoomSectionPage(s,'questions','');
    if(action==='decisions-older')return sharedRoomSectionPage(s,'decisions',s.view.decisions_next_before);
    if(action==='decisions-latest')return sharedRoomSectionPage(s,'decisions','');
    if(action==='reviews-older')return sharedRoomSectionPage(s,'reviews',s.view.reviews_next_before);
    if(action==='reviews-latest')return sharedRoomSectionPage(s,'reviews','');
    if(action==='reply-review')return sharedRoomReviewStart(s,b.dataset.review);
    if(action==='cancel-review'){if(s.reviewEditor?.saving)return;s.reviewEditor=null;$('[data-room-review-editor]',modal).innerHTML='';return;}
    if(action==='manage')return sharedRoomManage(s);
    if(action==='prepare-decision')return sharedRoomDecisionStart(s,b.dataset.demand,b.dataset.kind,b.dataset.registry,b.dataset.reviewOf);
    if(action==='cancel-decision'){s.decisionEditor=null;$('[data-room-decision-editor]',modal).innerHTML='';return;}
    if(action==='preview-decision')return sharedRoomDecisionPreview(s,b.dataset.decision);
    if(action==='close-confirmation'){s.confirmation=null;return sharedRoomDecisionPatch(s);}
    if(action==='confirm-decision')return sharedRoomDecisionConfirm(s);
    if(action==='cancel-people'){s.editor=null;$('[data-room-editor]',modal).innerHTML='';return;}
    if(action==='save-people')return sharedRoomSavePeople(s);
    if(action==='people-next')return sharedRoomCandidates(s,s.editor.page+1);
    if(action==='people-back')return sharedRoomCandidates(s,s.editor.page-1);
    if(action==='remove-person'){s.editor.selected.delete(b.dataset.person);sharedRoomEditorPatch(s);}
  };
  modal.addEventListener('close',()=>{clearTimeout(s.timer);if(sharedRooms.active!==s)return;sharedRooms.active=null;modal.onclick=null;modal.className='';if(back?.isConnected)back.focus({preventScroll:true});},{once:true});
  modal.showModal();await sharedRoomLoad(s);
}
async function sharedRoomLoad(s,create=false){
  if(!sharedRoomLive(s)||s.loading||s.decisionEditor?.saving||s.decisionEditor?.loading||s.reviewEditor?.saving||(create&&!s.context?.can_create))return;
  const epoch=s.accessEpoch||0;
  s.loading=true;s.busy=true;sharedRoomPatch(s);
  try{
    let v;
    if(create)v=await send('/rooms',s.contextInput);
    else if(s.id)v=await request(sharedRoomPagePath(s,s.mode,s.cursor));
    else{
      const c=await request('/rooms/context?'+new URLSearchParams(s.contextInput));if(!sharedRoomResponseCurrent(s,epoch))return;
      s.context=c;
      if(c.can_audit&&c.id)s.id=c.id;
      if(c.can_open&&c.id){s.id=c.id;v=await request(sharedRoomPagePath(s));}
      else sharedRoomNotice(s,c.reason||(c.can_create?'Ainda não há sala para esta equipe. Ao criar, confira quem participa antes de enviar a primeira mensagem.':'Você não participa desta sala. Solicite um convite a quem administra os participantes.'));
    }
    if(!sharedRoomResponseCurrent(s,epoch))return;
    if(v){
      if(!v.audit&&s.questionsAfter){const page=await request(sharedRoomPath(v.id,'questions')+'?after='+encodeURIComponent(s.questionsAfter));if(!sharedRoomResponseCurrent(s,epoch))return;v.questions=page.questions;v.questions_truncated=page.has_more;v.questions_next_after=page.next_after;}
      if(!v.audit&&s.decisionsBefore){const page=await request(sharedRoomPath(v.id,'decisions')+'?before='+encodeURIComponent(s.decisionsBefore));if(!sharedRoomResponseCurrent(s,epoch))return;v.decisions=page.decisions;v.decisions_has_more=page.has_more;v.decisions_next_before=page.next_before;}
      if(!v.audit&&s.reviewsBefore){const page=await request(sharedRoomPath(v.id,'reviews')+'?before='+encodeURIComponent(s.reviewsBefore));if(!sharedRoomResponseCurrent(s,epoch))return;v.reviews=page.reviews;v.reviews_has_more=page.has_more;v.reviews_next_before=page.next_before;}
      if(s.key!==v.id){sharedRooms.drafts[v.id]=sharedRooms.drafts[s.key]||sharedRooms.drafts[v.id]||'';s.key=v.id;$('[data-room-text]',modal).value=sharedRooms.drafts[s.key]||'';}
      s.id=v.id;s.view=v;s.denied=false;s.older=s.mode==='after'?!!v.messages.length:!!v.has_more;s.newer=s.mode==='before'?!!v.messages.length:s.mode==='after'&&!!v.has_more;
      if(create)$('[data-room-participants]',modal).open=true;
      sharedRoomNotice(s,'');
    }
  }catch(err){sharedRoomFailure(s,err);}
  finally{if(sharedRoomLive(s)){s.loading=false;s.busy=false;sharedRoomPatch(s);sharedRoomPoll(s);}}
}
function sharedRoomPoll(s){
  clearTimeout(s.timer);if(!sharedRoomLive(s)||!s.view||!s.id||s.denied)return;
  s.timer=setTimeout(()=>{if(document.hidden||s.sending||s.editor?.saving||s.decisionEditor?.saving||s.decisionEditor?.loading||s.reviewEditor?.saving||s.confirming){sharedRoomPoll(s);return;}sharedRoomLoad(s);},4000);
}
async function sharedRoomPage(s,mode='',cursor=0){
  if(s.busy||s.sending)return;s.mode=mode;s.cursor=cursor;await sharedRoomLoad(s);
}
async function sharedRoomSectionPage(s,section,cursor){
  if(!sharedRoomLive(s)||s.busy||s.sending||s.confirming||s.decisionEditor?.saving||s.decisionEditor?.loading||s.reviewEditor?.saving||s.view?.audit||cursor==null)return;
  if(section==='questions')s.questionsAfter=cursor;else if(section==='decisions')s.decisionsBefore=cursor;else if(section==='reviews')s.reviewsBefore=cursor;else return;
  await sharedRoomLoad(s);
}
function sharedRoomRequestKey(){
  const b=crypto.getRandomValues(new Uint8Array(16));b[6]=(b[6]&15)|64;b[8]=(b[8]&63)|128;
  const h=Array.from(b,x=>x.toString(16).padStart(2,'0')).join('');return [h.slice(0,8),h.slice(8,12),h.slice(12,16),h.slice(16,20),h.slice(20)].join('-');
}
async function sharedRoomSend(s){
  if(!sharedRoomLive(s)||!s.view?.can_send||s.view.audit||s.sending||s.busy||s.denied)return;
  const epoch=s.accessEpoch||0;
  const field=$('[data-room-text]',modal),text=field.value.trim(),error=$('[data-room-error]',modal);if(!text){field.focus();return;}
  if(text.length>4000){error.textContent='A mensagem deve ter até 4.000 caracteres.';return;}
  const old=sharedRooms.attempts[s.key],attempt=old?.text===text?old:{text,client_key:sharedRoomRequestKey()};sharedRooms.attempts[s.key]=attempt;
  s.sending=true;error.textContent='';sharedRoomPatch(s);
  try{
    await send(sharedRoomPath(s.id,'messages'),attempt);
    if(!sharedRoomResponseCurrent(s,epoch))return;
    if(sharedRooms.attempts[s.key]===attempt)delete sharedRooms.attempts[s.key];
    if((sharedRooms.drafts[s.key]||'').trim()===text)sharedRooms.drafts[s.key]='';
    if(field.value.trim()===text)field.value='';
    s.mode='';s.cursor=0;await sharedRoomLoad(s);sharedRoomPatch(s,true);
  }catch(err){
    if(!sharedRoomLive(s))return;
    error.textContent='Não foi possível confirmar o envio. Seu texto foi preservado; enviar novamente o mesmo texto não duplica a mensagem. '+err.message;
    if([401,403,404].includes(err.status))sharedRoomFailure(s,err);
  }finally{if(sharedRoomLive(s)){s.sending=false;sharedRoomPatch(s);sharedRoomPoll(s);}}
}
async function sharedRoomManage(s){
  if(!s.view?.can_manage||s.view.audit||s.editor)return;
  s.editor={revision:s.view.revision,selected:new Map(s.view.participants.map(p=>[p.id,p])),candidates:[],page:0,cursors:[''],has_more:false,notice:'',saving:false};
  sharedRoomEditorPatch(s);await sharedRoomCandidates(s,0);
}
function sharedRoomEditorPatch(s){
  const ed=s.editor;if(!sharedRoomLive(s)||!ed)return;
  $('[data-room-editor]',modal).innerHTML=`<section class="px-stack" aria-labelledby="room-people-title"><h3 class="px-heading" id="room-people-title">Convidar ou remover pessoas</h3><p>Os participantes podem ler todo o histórico. O convite não concede permissão para administrar ou decidir demandas. Remover alguém encerra seu acesso à sala.</p><p role="status">${esc(ed.notice)}</p><p>Participantes após salvar (${ed.selected.size} de 50):</p><ul class="px-list">${[...ed.selected.values()].map(p=>`<li>${esc(sharedRoomPerson(p))} <button type="button" class="px-btn px-btn--sm" data-room-action="remove-person" data-person="${esc(p.id)}" aria-label="Remover ${esc(p.name)} da seleção">Remover</button></li>`).join('')}</ul><label class="px-field"><span class="px-field__label">Convidar pessoa</span><select class="px-select" data-room-invite><option value="">Escolha uma pessoa</option>${ed.candidates.filter(p=>!ed.selected.has(p.id)).map(p=>`<option value="${esc(p.id)}">${esc(p.name)}</option>`).join('')}</select></label>${!ed.candidates.length?'<p class="px-muted">Nenhuma pessoa disponível nesta página.</p>':''}<div class="px-row">${ed.page?'<button type="button" class="px-btn px-btn--sm" data-room-action="people-back">Pessoas anteriores</button>':''}${ed.has_more?'<button type="button" class="px-btn px-btn--sm" data-room-action="people-next">Mais pessoas</button>':''}</div><p class="px-muted">A lista mostra até 100 pessoas por página. Somente pessoas ativas com acesso a conversas podem ser convidadas.</p><div class="px-row"><button type="button" class="px-btn" data-room-action="cancel-people">Cancelar alterações</button><button type="button" class="px-btn px-btn--primary" data-room-action="save-people">Salvar participantes</button></div></section>`;
  const select=$('[data-room-invite]',modal);select.onchange=()=>{const p=ed.candidates.find(p=>p.id===select.value);if(!p)return;if(ed.selected.size>=50){ed.notice='A sala aceita até 50 participantes.';}else{ed.selected.set(p.id,p);ed.notice='';}sharedRoomEditorPatch(s);};
  $$('button,select',$('[data-room-editor]',modal)).forEach(b=>b.disabled=ed.saving||ed.loading||!s.view?.can_manage);
}
async function sharedRoomCandidates(s,page){
  const ed=s.editor;if(!ed||ed.loading||page<0||(!ed.cursors[page]&&page>0))return;
  ed.loading=true;sharedRoomEditorPatch(s);
  try{
    const r=await request(sharedRoomPath(s.id,'candidates')+'?limit=100&after='+encodeURIComponent(ed.cursors[page]));
    if(!sharedRoomLive(s)||s.editor!==ed)return;
    ed.page=page;ed.candidates=r.candidates;ed.has_more=r.has_more;if(r.has_more)ed.cursors[page+1]=r.next_after;
  }catch(err){if(sharedRoomLive(s)&&s.editor===ed){ed.notice='Não foi possível carregar as pessoas. '+err.message;if([401,403,404].includes(err.status))sharedRoomFailure(s,err);}}
  finally{ed.loading=false;if(s.editor===ed)sharedRoomEditorPatch(s);}
}
async function sharedRoomSavePeople(s){
  const ed=s.editor;if(!ed||ed.saving||ed.loading||!s.view?.can_manage||s.view.audit)return;
  ed.saving=true;ed.notice='';sharedRoomEditorPatch(s);
  try{
    await send(sharedRoomPath(s.id,'participants'),{revision:ed.revision,participants:[...ed.selected.keys()]},'PUT');
    if(!sharedRoomLive(s))return;s.editor=null;$('[data-room-editor]',modal).innerHTML='';await sharedRoomLoad(s);
  }catch(err){
    if(!sharedRoomLive(s)||s.editor!==ed)return;
    if(err.status===409&&err.response?.revision){
      const r=err.response;ed.revision=r.revision;s.view={...s.view,revision:r.revision,participants:r.participants,can_manage:r.can_manage};
      ed.notice='Os participantes mudaram enquanto você editava. Sua seleção foi preservada. Confira os participantes atuais acima e revise sua seleção antes de salvar novamente.';
      $('[data-room-participants]',modal).open=true;sharedRoomPatch(s);
    }else if([401,403,404].includes(err.status))sharedRoomFailure(s,err);
    else ed.notice='Não foi possível salvar os participantes. Sua seleção foi preservada. '+err.message;
  }finally{ed.saving=false;if(s.editor===ed)sharedRoomEditorPatch(s);}
}
const sharedRoomDecisionKinds={recommendation:'Recomendação',guidance:'Orientação às etapas',clarification:'Resposta ao coordenador',preexisting:'Decisão sobre problema preexistente',registry:'Ajuste de cadastro',review:'Pedido de revisão ao responsável'};
const sharedRoomDecisionStatuses={prepared:'Aguardando confirmação',running:'Execução em andamento',succeeded:'Resultado registrado',failed:'Não concluída',unknown:'Resultado desconhecido; conferir antes de agir'};
const sharedRoomDecisionWho=a=>a?(a.name||'Acesso atual')+(a.kind==='key'?' · Integração':''):'Acesso atual';
function sharedRoomQuestionsHTML(v,after=''){
  const questions=v.questions||[];if(!questions.length&&!after&&!v.questions_truncated)return '';
  return '<h3 class="px-heading">Perguntas e decisões atuais</h3><p class="px-muted">A participação na sala permite conversar. Cada decisão usa a permissão atual de quem confirma; uma mensagem como “sim” não confirma nada.</p>'+questions.map(q=>{
    const prerequisites=q.question?.situation==='prerequisites'||state.demands?.some(d=>d.id===q.demand_id&&d.status==='prerequisites_pending');
    const list=(title,items)=>`<dt>${esc(title)}</dt><dd>${items?.length?'<ul>'+items.map(x=>`<li>${esc(x)}</li>`).join('')+'</ul>':'Não registrada.'}</dd>`;
    const actions=(q.actions||[]).filter(a=>a.kind!=='review').map(a=>!v.audit&&a.can_prepare?`<button type="button" class="px-btn px-btn--sm" data-room-action="prepare-decision" data-demand="${esc(q.demand_id)}" data-kind="${esc(a.kind)}"${a.registry_id?` data-registry="${esc(a.registry_id)}"`:''}>${esc(a.label)}</button>`:`<p class="px-muted">${esc(a.label)}${a.reason?': '+esc(a.reason):v.audit?' · somente leitura':''}</p>`).join('');
    return `<section class="px-panel"><header class="px-panel__head"><h4 class="px-panel__title">${esc(q.title)}</h4></header><div class="px-panel__body px-stack">`+
      (q.question?.phrase?`<p>${esc(q.question.phrase)}</p>`:'')+
      `<dl><dt>Bloqueio</dt><dd>${esc(q.block||'Não informado.')}</dd><dt>Impacto</dt><dd>${esc(q.impact||'Não informado.')}</dd>${list('Evidências',q.evidence)}<dt>Tentativas</dt><dd>${esc(q.attempts||'Não registradas.')}</dd><dt>Decisão necessária</dt><dd>${esc(q.question?.ask?.text||q.question?.summary||q.decision_needed||q.block)}</dd><dt>Recomendação</dt><dd>${esc(q.recommendation||'Sem recomendação pronta.')}</dd>${list('Alternativas consideradas',(q.alternatives||[]).map(a=>(a.label||a.action)+': '+a.why_not))}</dl>`+
      (q.question?.ladder?.length?`<details><summary>Responsáveis e prazos</summary><ul>${q.question.ladder.map(r=>`<li>${esc([r.who,r.when,r.text].filter(Boolean).join(' · '))}</li>`).join('')}</ul></details>`:'')+
      `<div class="px-row">${actions}</div>${prerequisites?'<p>Envie o material ou registre o esclarecimento no bloco Pré-requisitos do card. A nova conferência também é solicitada naquele bloco; uma mensagem comum da sala não atende a pendência.</p>':''}<a href="${esc(demandHref(q.demand_id))}">${prerequisites?'Completar pré-requisitos no card':'Conferir a demanda e as evidências completas'}</a></div></section>`;
  }).join('')+(v.questions_truncated?'<p class="px-muted">Até 20 demandas por página; há outras perguntas deste incidente.</p>':'')+
    (!v.audit?`<div class="px-row">${after?'<button type="button" class="px-btn px-btn--sm" data-room-action="questions-first">Primeiras perguntas</button>':''}${v.questions_truncated&&v.questions_next_after?'<button type="button" class="px-btn px-btn--sm" data-room-action="questions-next">Próximas perguntas</button>':''}</div>`:'');
}
function sharedRoomDecisionDetailsHTML(d){
  return `<p><strong>${esc(d.action_label||sharedRoomDecisionKinds[d.kind]||'Decisão')}</strong> · ${esc(d.status_label||sharedRoomDecisionStatuses[d.status]||'Estado indisponível')}</p>`+
    `<dl><dt>Alcance</dt><dd>${esc(d.scope)}</dd><dt>Efeito exato</dt><dd>${esc(d.effect)}</dd>`+
    (d.stages?.length?`<dt>Etapas destinatárias</dt><dd>${d.stages.map(x=>esc(stageNames[x]||x)).join(', ')}</dd>`:'')+
    (d.expires_at?`<dt>Válida até</dt><dd>${esc(date(d.expires_at))}</dd>`:'')+
    (d.confirm_until?`<dt>Esta confirmação pode ser feita até</dt><dd>${esc(date(d.confirm_until))}</dd>`:'')+'</dl>'+
    (d.preexisting_context?`<p><strong>Responsável pela revisão:</strong> ${esc(d.preexisting_context.reviewer)}</p><p>${esc(d.preexisting_context.reason)}</p><p>${esc(d.preexisting_context.effect)}</p>`+exactDecisionContextHTML(d.preexisting_context)+(d.preexisting_context.baseline?'<h4 class="px-heading">Prova comparável no baseline</h4>'+incidentEvidenceHTML(d.preexisting_context.baseline):'')+(d.preexisting_context.limits?`<p>${esc(d.preexisting_context.limits)}</p>`:''):'')+
    (d.review_of?`<p><strong>Decisão a revisar:</strong> ${esc(d.review_summary||'Decisão anterior vinculada a este pedido na sala.')} A revisão não revoga nem altera o resultado anterior.</p>`:'')+
    (d.text?`<p class="px-msg__text">${esc(d.text)}</p>`:'')+
    `<p class="px-muted">Preparada por ${esc(d.created_by||'Acesso indisponível')}${String(d.created_by_id||'').startsWith('key:')?' · Integração':''}${d.created_at?' · '+esc(date(d.created_at)):''}.</p>`+
    (d.confirmed_by?`<p>Confirmada por ${esc(d.confirmed_by)}${String(d.confirmed_by_id||'').startsWith('key:')?' · Integração':''}${d.confirmed_at?' · '+esc(date(d.confirmed_at)):''}.</p>`:'')+
    (d.result?`<p><strong>Resultado observado:</strong> ${esc(d.result)}</p>`:'')+(d.error?`<p class="px-field__error">${esc(d.error)}</p>`:'');
}
function sharedRoomDecisionsHTML(v,before=''){
  const decisions=v.decisions||[];if(!decisions.length&&!before)return '';
  return '<h3 class="px-heading">Decisões registradas na sala</h3>'+decisions.map(d=>`<article class="px-panel"><div class="px-panel__body px-stack">${sharedRoomDecisionDetailsHTML(d)}`+
    (!v.audit&&d.can_confirm&&d.status==='prepared'?`<button type="button" class="px-btn" data-room-action="preview-decision" data-decision="${esc(d.id)}">Conferir decisão para confirmar</button>`:d.reason?`<p class="px-muted">${esc(d.reason)}</p>`:'')+
    (!v.audit&&['succeeded','unknown'].includes(d.status)?d.can_request_review?`<button type="button" class="px-btn px-btn--sm" data-room-action="prepare-decision" data-kind="review" data-demand="${esc(d.demand_id)}" data-review-of="${esc(d.id)}">Pedir revisão desta decisão</button>`:d.review_reason?`<p class="px-muted">${esc(d.review_reason)}</p>`:'':'')+'</div></article>').join('')+
    (v.decisions_has_more?'<p class="px-muted">Até 20 decisões por página; há registros anteriores.</p>':'')+
    (!v.audit?`<div class="px-row">${before?'<button type="button" class="px-btn px-btn--sm" data-room-action="decisions-latest">Decisões mais recentes</button>':''}${v.decisions_has_more&&v.decisions_next_before?'<button type="button" class="px-btn px-btn--sm" data-room-action="decisions-older">Decisões anteriores</button>':''}</div>`:'');
}
function sharedRoomDecisionCurrent(s,ed){
  if(ed.kind==='review'){
    const d=s.view?.decisions?.find(d=>d.id===ed.review_of&&d.demand_id===ed.demand_id);
    return !s.denied&&!s.view?.audit&&d?.can_request_review&&['succeeded','unknown'].includes(d.status)&&d.revision===ed.origin_revision;
  }
  const q=s.view?.questions?.find(q=>q.demand_id===ed.demand_id);
  return !s.denied&&!s.view?.audit&&q?.version===ed.version&&q.actions?.some(a=>a.kind===ed.kind&&a.can_prepare&&(!ed.registry_id||a.registry_id===ed.registry_id));
}
function sharedRoomDecisionPatch(s){
  if(!sharedRoomLive(s))return;
  const ed=s.decisionEditor;
  if(ed){
    if(!sharedRoomDecisionCurrent(s,ed))ed.stale=true;
    const note=$('[data-room-decision-notice]',modal);if(note)note.textContent=ed.notice||(ed.stale?'Os fatos ou as permissões mudaram. Seu texto foi preservado. Escolha novamente a decisão atual acima para conferir uma nova prévia.':'Preparar não executa. Confira a decisão concreta antes de confirmar.');
    const prepare=$('[data-room-decision-prepare]',modal);if(prepare)prepare.disabled=ed.saving||ed.loading||ed.stale||s.busy;
  }
  const target=$('[data-room-confirmation]',modal),d=s.confirmation;
  if(!d){target.innerHTML='';return;}
  const current=s.view?.decisions?.find(x=>x.id===d.id);
  if(current){if(current.revision!==d.revision){s.confirmationStale=true;s.confirmationNotice='O registro mudou enquanto esta prévia estava aberta. Confira a decisão atual antes de confirmar.';}s.confirmation=current;}
  const v=s.confirmation,allowed=!!current&&!s.view.audit&&!s.denied&&v.can_confirm&&v.status==='prepared'&&!s.confirmationStale;
  const html=`<section class="px-panel" aria-labelledby="room-confirm-title"><header class="px-panel__head"><h3 id="room-confirm-title" class="px-panel__title">Confirmar esta decisão concreta</h3></header><div class="px-panel__body px-stack">${sharedRoomDecisionDetailsHTML(v)}`+
    `<p>Autoria deste aceite: ${esc(sharedRoomDecisionWho(v.confirmation_author))}. O controlador confere novamente a permissão, os fatos e a versão antes de executar.</p>`+
    (s.confirmationNotice?`<p role="status">${esc(s.confirmationNotice)}</p>`:'')+
    (!allowed?`<p class="px-muted">${esc(v.reason||'Esta prévia não permite confirmação. Atualize a sala e confira o registro atual.')}</p>`:'')+
    `<div class="px-row"><button type="button" class="px-btn" data-room-action="close-confirmation">Fechar prévia</button>${allowed?`<button type="button" class="px-btn px-btn--primary" data-room-action="confirm-decision"${s.confirming||s.busy?' disabled':''}>${esc(v.confirm_label||'Confirmar: '+(v.action_label||sharedRoomDecisionKinds[v.kind]||'esta decisão'))}</button>`:''}</div></div></section>`;
  if(target.innerHTML!==html)target.innerHTML=html;
}
function sharedRoomDecisionPreview(s,id){
  if(!sharedRoomLive(s)||s.busy||s.confirming||s.view?.audit)return;
  const d=s.view?.decisions?.find(x=>x.id===id);if(!d?.can_confirm||d.status!=='prepared')return;
  s.confirmation=d;s.confirmationStale=false;s.confirmationNotice='';sharedRoomDecisionPatch(s);
}
function sharedRoomDecisionRemember(s,ed,form){
  const values={};for(const [key,value] of new FormData(form)){if(typeof value!=='string')continue;if(key==='stage')values.stages=[...(values.stages||[]),value];else values[key]=value;}
  sharedRooms.decisionDrafts[ed.key]=values;return values;
}
function sharedRoomDecisionRender(s,ed,title,body,save){
  const root=$('[data-room-decision-editor]',modal);
  root.innerHTML=`<section class="px-panel"><header class="px-panel__head"><h3 class="px-panel__title">${esc(title)}</h3></header><form class="px-panel__body px-stack" data-room-decision-form><p data-room-decision-notice role="status"></p>${body}<div class="px-row"><button type="button" class="px-btn" data-room-action="cancel-decision">Voltar à conversa</button><button class="px-btn px-btn--primary" type="submit" data-room-decision-prepare>Preparar decisão para conferir</button></div></form></section>`;
  const form=$('[data-room-decision-form]',root);
  form.oninput=()=>{if(sharedRoomLive(s)&&s.decisionEditor===ed)sharedRoomDecisionRemember(s,ed,form);};
  form.onchange=form.oninput;
  form.onsubmit=async event=>{
    event.preventDefault();if(!sharedRoomLive(s)||s.decisionEditor!==ed||ed.saving||ed.stale||s.busy||!sharedRoomDecisionCurrent(s,ed))return;
    sharedRoomDecisionRemember(s,ed,form);ed.notice='';
    try{await save(new FormData(form));}catch(err){if(sharedRoomLive(s)&&s.decisionEditor===ed){ed.notice=err.message;sharedRoomDecisionPatch(s);}}
  };
  sharedRoomDecisionPatch(s);return root;
}
function sharedRoomDecisionRestore(s,ed){
  const draft=sharedRooms.decisionDrafts[ed.key];if(!draft)return;
  const root=$('[data-room-decision-editor]',modal);
  for(const input of $$('input,textarea,select',root)){
    if(input.name==='stage')input.checked=(draft.stages||[]).includes(input.value);
    else if(['text','expires_at','reason','reviewer'].includes(input.name)&&draft[input.name]!=null)input.value=draft[input.name];
  }
}
async function sharedRoomDecisionStart(s,demand,kind,registry='',reviewOf=''){
  if(!sharedRoomLive(s)||s.busy||s.confirming||s.decisionEditor?.saving||s.decisionEditor?.loading||s.reviewEditor?.saving||s.view?.audit)return;
  if(kind==='review'){
    const origin=s.view?.decisions?.find(d=>d.id===reviewOf&&d.demand_id===demand);
    if(!origin?.can_request_review||!['succeeded','unknown'].includes(origin.status)||s.denied)return;
    const ed={key:s.id+':'+demand+':review:'+origin.id,demand_id:demand,kind,review_of:origin.id,origin_revision:origin.revision,saving:false,stale:false,notice:''};
    s.decisionEditor=ed;s.confirmation=null;s.confirmationNotice='';
    sharedRoomDecisionRender(s,ed,'Pedir revisão desta decisão',`<p>O responsável receberá um pedido com estado e resposta próprios. O pedido não desfaz a decisão, não pausa, não retoma nem reabre a demanda e não concede autorização.</p><details open><summary>Decisão de origem</summary>${sharedRoomDecisionDetailsHTML(origin)}</details><label class="px-field"><span class="px-field__label">Motivo e o que precisa ser revisto</span><textarea class="px-textarea" name="text" rows="4" maxlength="10000" required></textarea></label>`,async fd=>{
      const text=String(fd.get('text')||'').trim();if(!text)throw new Error('Escreva o motivo do pedido de revisão.');
      await sharedRoomDecisionPrepare(s,ed,{review_of:origin.id,text});
    });
    sharedRoomDecisionRestore(s,ed);sharedRoomDecisionPatch(s);return;
  }
  const q=s.view?.questions?.find(q=>q.demand_id===demand),a=q?.actions?.find(a=>a.kind===kind&&a.can_prepare&&(!registry||a.registry_id===registry));
  if(!a||!sharedRoomDecisionKinds[kind])return;
  const ed={key:s.id+':'+demand+':'+kind,demand_id:demand,version:q.version,kind,registry_id:registry||a.registry_id||'',question:q,saving:false,stale:false,notice:''};
  s.decisionEditor=ed;s.confirmation=null;s.confirmationNotice='';
  const epoch=s.accessEpoch||0;
  if(kind==='preexisting'){
    let x=q.preexisting;
    if(!x){
      ed.loading=true;ed.notice='Carregando a evidência atual…';sharedRoomDecisionRender(s,ed,a.label,'',async()=>{});
      try{
        const current=await request(sharedRoomPath(s.id,'questions/'+encodeURIComponent(demand)));
        if(!sharedRoomResponseCurrent(s,epoch)||s.decisionEditor!==ed)return;
        ed.question=current;ed.version=current.version;s.view.questions=(s.view.questions||[]).map(item=>item.demand_id===demand?current:item);x=current.preexisting;
        if(!sharedRoomDecisionCurrent(s,ed))throw new Error('A permissão ou a decisão mudou. Confira a pergunta atual.');
      }catch(err){
        if(!sharedRoomLive(s)||s.decisionEditor!==ed)return;
        if([401,403,404].includes(err.status))sharedRoomFailure(s,err);else{ed.stale=true;ed.notice=err.message;sharedRoomDecisionPatch(s);}return;
      }finally{if(sharedRoomLive(s)&&s.decisionEditor===ed){ed.loading=false;sharedRoomDecisionPatch(s);}}
    }
    if(!x){ed.stale=true;ed.notice='A evidência delimitada não está disponível. Atualize a sala.';sharedRoomDecisionRender(s,ed,a.label,'',async()=>{});return;}
    if(!x.can_create||!can('demands.decide')){ed.stale=true;ed.notice='Nenhuma observação completa elegível para uma decisão com seu acesso atual. Confira as evidências e as permissões na demanda.';sharedRoomDecisionRender(s,ed,a.label,'',async()=>{});return;}
    ed.notice='';
    const host=$('[data-room-decision-editor]',modal);
    exactDecisionForm({id:demand,title:q.title},x,{root:host,render:(title,sub,body,save)=>sharedRoomDecisionRender(s,ed,title,body,save),submit:data=>sharedRoomDecisionPrepare(s,ed,{preexisting:data})});
  }else{
    const text=['guidance','clarification'].includes(kind)?`<label class="px-field"><span class="px-field__label">${kind==='guidance'?'Orientação para as etapas selecionadas':'Resposta de contexto ao coordenador'}</span><textarea class="px-textarea" name="text" rows="4" maxlength="10000" required></textarea></label>`:'';
    const stages=kind==='guidance'?`<fieldset><legend>Etapas que receberão esta orientação</legend>${(q.stage_options||[]).map(o=>`<label><input type="checkbox" name="stage" value="${esc(o.id)}"> ${esc(o.label)}</label>`).join('')}</fieldset><label class="px-field"><span class="px-field__label">Válida até (horário local, até 90 dias)</span><input class="px-input" type="datetime-local" name="expires_at" required></label><p>A orientação será entregue somente às etapas e pelo prazo confirmados. As demais mensagens da sala não viram instruções de etapa.</p>`:'';
    sharedRoomDecisionRender(s,ed,a.label,`<p>${esc(q.title)}</p>`+text+stages+(kind==='clarification'?'<p>Esta resposta pede nova análise ao coordenador. Ela não aprova a demanda nem concede autorização.</p>':''),async fd=>{
      const data={};if(text){data.text=String(fd.get('text')||'').trim();if(!data.text)throw new Error('Escreva o texto que deseja registrar.');}
      if(kind==='guidance'){
        data.stages=fd.getAll('stage');if(!data.stages.length)throw new Error('Selecione ao menos uma etapa destinatária.');
        const until=new Date(String(fd.get('expires_at')||''));if(!Number.isFinite(+until)||+until<=Date.now()||+until>Date.now()+90*86400000)throw new Error('Informe validade futura de até 90 dias.');data.expires_at=until.toISOString();
      }
      if(ed.registry_id)data.registry_id=ed.registry_id;
      await sharedRoomDecisionPrepare(s,ed,data);
    });
  }
  sharedRoomDecisionRestore(s,ed);sharedRoomDecisionPatch(s);
}
function sharedRoomDecisionUpsert(s,d){
  if(!d?.id||!s.view)return;
  s.view.decisions=[d,...(s.view.decisions||[]).filter(x=>x.id!==d.id)].slice(0,50);
}
async function sharedRoomDecisionPrepare(s,ed,data){
  if(!sharedRoomLive(s)||s.decisionEditor!==ed||ed.saving||ed.stale||!sharedRoomDecisionCurrent(s,ed))return;
  ed.saving=true;ed.notice='Preparando a decisão…';sharedRoomDecisionPatch(s);
  const epoch=s.accessEpoch||0;
  const payload={kind:ed.kind,demand_id:ed.demand_id,...(ed.kind==='review'?{}:{version:ed.version,coordination_id:ed.question.coordination_id||'',question_id:ed.question.question_id||''}),...data};
  const fingerprint=JSON.stringify({...payload,...(payload.preexisting?{preexisting:{...payload.preexisting,request_id:''}}:{})});
  const previous=sharedRooms.decisionAttempts[ed.key],attempt=previous?.fingerprint===fingerprint?previous:{fingerprint,payload:{...payload,client_key:sharedRoomRequestKey()}};sharedRooms.decisionAttempts[ed.key]=attempt;
  try{
    const d=await send(sharedRoomPath(s.id,'decisions'),attempt.payload);
    if(!sharedRoomResponseCurrent(s,epoch)||s.decisionEditor!==ed)return;
    if(sharedRooms.decisionAttempts[ed.key]===attempt)delete sharedRooms.decisionAttempts[ed.key];
    sharedRoomDecisionUpsert(s,d);s.decisionsBefore='';s.decisionEditor=null;$('[data-room-decision-editor]',modal).innerHTML='';
    s.confirmation=d;s.confirmationStale=false;s.confirmationNotice='Decisão preparada. Confira alcance, efeito, validade e autoria antes de confirmar.';sharedRoomPatch(s);
  }catch(err){
    if(!sharedRoomLive(s)||s.decisionEditor!==ed)return;
    if([401,403,404].includes(err.status))sharedRoomFailure(s,err);
    else if(err.status===409){if(sharedRooms.decisionAttempts[ed.key]===attempt)delete sharedRooms.decisionAttempts[ed.key];ed.stale=true;ed.notice='Os fatos mudaram. Seu texto foi preservado; escolha a decisão atual novamente antes de preparar outra prévia. '+err.message;ed.saving=false;await sharedRoomLoad(s);}
    else ed.notice='Não foi possível confirmar o preparo. Seu rascunho foi preservado; repetir os mesmos dados não duplica a decisão. '+err.message;
  }finally{if(sharedRoomLive(s)&&s.decisionEditor===ed){ed.saving=false;sharedRoomDecisionPatch(s);sharedRoomPoll(s);}}
}
async function sharedRoomDecisionConfirm(s){
  if(!sharedRoomLive(s)||s.confirming||s.busy||s.view?.audit||s.denied||s.confirmationStale)return;
  const d=s.confirmation,current=s.view?.decisions?.find(x=>x.id===d?.id);
  if(!d||!current?.can_confirm||current.status!=='prepared'||current.revision!==d.revision)return;
  s.confirming=true;s.confirmationNotice='Confirmando a decisão com o controlador…';sharedRoomDecisionPatch(s);
  const epoch=s.accessEpoch||0;
  try{
    const result=await send(sharedRoomPath(s.id,'decisions/'+encodeURIComponent(d.id)+'/confirm'),{revision:d.revision});
    if(!sharedRoomResponseCurrent(s,epoch))return;
    sharedRoomDecisionUpsert(s,result);s.confirmation=result;s.confirmationNotice=result.result||'A confirmação foi recebida. Consulte o resultado registrado; a ausência de resultado não significa sucesso.';sharedRoomPatch(s);
    if(result.kind==='review'&&result.status==='succeeded'){s.reviewsBefore='';await sharedRoomLoad(s);}
  }catch(err){
    if(!sharedRoomLive(s))return;
    if([401,403,404].includes(err.status))sharedRoomFailure(s,err);
    else if(err.status===409){
      if(err.response?.decision){sharedRoomDecisionUpsert(s,err.response.decision);s.confirmation=err.response.decision;}
      s.confirmationStale=true;s.confirmationNotice='Esta prévia mudou ou já foi decidida. Confira o registro atual antes de qualquer nova confirmação. '+err.message;await sharedRoomLoad(s);
    }else s.confirmationNotice='O resultado da confirmação ainda não foi recebido. Repetir esta mesma confirmação consulta a mesma decisão e não executa duas vezes. '+err.message;
  }finally{if(sharedRoomLive(s)){s.confirming=false;sharedRoomPatch(s);sharedRoomPoll(s);}}
}
// A review has its own lifecycle: neither asking nor replying replaces a blocking question or executes a decision.
function sharedRoomReviewDetailsHTML(r){
  return `<p><strong>${r.status==='answered'?'Revisão respondida':r.status==='open'?'Aguardando resposta do responsável':'Estado indisponível'}</strong></p><dl><dt>Decisão de origem</dt><dd>${esc(r.review_summary||'Decisão anterior vinculada a este pedido.')}</dd><dt>Motivo da revisão</dt><dd class="px-msg__text">${esc(r.text)}</dd><dt>Pedido por</dt><dd>${esc(r.created_by||'Acesso indisponível')}${String(r.created_by_id||'').startsWith('key:')?' · Integração':''}${r.created_at?' · '+esc(date(r.created_at)):''}</dd><dt>Responsável atual</dt><dd>${esc(r.with||'Aguardando atribuição')}${String(r.with_id||'').startsWith('key:')?' · Integração':''}</dd></dl>`+
    (r.phrase?`<p>${esc(r.phrase)}</p>`:'')+(r.next_at?`<p>Próximo prazo: ${esc(date(r.next_at))}. Prazo vencido não significa aceite.</p>`:'')+
    (r.ladder?.length?`<details><summary>Responsáveis e prazos da revisão</summary><ul>${r.ladder.map(row=>`<li>${esc([row.who,row.when,row.text].filter(Boolean).join(' · '))}</li>`).join('')}</ul></details>`:'')+
    (r.status==='answered'?`<p><strong>Resposta registrada por ${esc(r.response_by||'Acesso indisponível')}${String(r.response_by_id||'').startsWith('key:')?' · Integração':''}${r.response_at?' · '+esc(date(r.response_at)):''}</strong></p><p class="px-msg__text">${esc(r.response)}</p>`:'');
}
function sharedRoomReviewInboxPending(){return can('chat.use')&&can('demands.operate')&&!!(sharedRooms.inbox?.page?.reviews?.length||sharedRooms.inbox?.page?.has_more||sharedRooms.inbox?.before);}
function sharedRoomReviewInboxRemove(match){
  const box=sharedRooms.inbox;if(!box)return;box.accessEpoch=(box.accessEpoch||0)+1;
  if(box.page)box.page={...box.page,reviews:(box.page.reviews||[]).filter(r=>!match(r))};sharedRoomReviewInboxPatch();
}
function sharedRoomReviewInboxHTML(box){
  if(!can('chat.use')||!can('demands.operate')||!box)return '';
  const rows=box.page?.reviews||[];if(!rows.length&&!box.before&&!box.error&&box.page&&!box.page.has_more)return '';
  return '<section class="px-panel" aria-labelledby="you-reviews-title"><header class="px-panel__head"><h2 class="px-panel__title" id="you-reviews-title">Revisões aguardando sua resposta</h2></header><div class="px-panel__body px-stack"><p class="px-muted">Pedidos de revisão de decisões anteriores. Responder registra sua avaliação; uma mudança no andamento da demanda continua exigindo a ação formal.</p>'+
    (box.error?`<p role="status">${esc(box.error)}</p>`:!box.page?'<p role="status">Carregando as revisões…</p>':'')+
    rows.map(r=>`<article class="px-stack"><h3 class="px-heading">${esc(r.demand_title||'Revisão de decisão anterior')}</h3><p><strong>Decisão de origem:</strong> ${esc(r.review_summary)}</p><p class="px-msg__text">${esc(r.text)}</p><p class="px-muted">Pedido por ${esc(r.created_by||'Acesso indisponível')}${String(r.created_by_id||'').startsWith('key:')?' · Integração':''} · Responsável: ${esc(r.with||'Aguardando atribuição')}${r.phrase?' · '+esc(r.phrase):''}</p><a class="px-btn px-btn--sm" data-room-review-link="${esc(r.id)}" href="${esc(sharedRoomHref(r.room_id))}">Abrir revisão na sala da equipe</a></article>`).join('')+
    (!rows.length&&box.page?'<p>Nenhuma revisão pendente nesta página.</p>':'')+
    `<p class="px-muted">Até 20 pedidos por página. A lista considera seu acesso e sua responsabilidade atuais.</p><div class="px-row">${box.before?'<button type="button" class="px-btn px-btn--sm" data-review-inbox="latest">Revisões mais recentes</button>':''}${box.page?.has_more&&box.page.next_before?'<button type="button" class="px-btn px-btn--sm" data-review-inbox="older">Revisões anteriores</button>':''}${box.error?'<button type="button" class="px-btn px-btn--sm" data-review-inbox="reload">Tentar de novo</button>':''}</div></div></section>`;
}
function sharedRoomReviewInboxPatch(){
  if(state.page!=='sua-vez'||!state.user)return;
  const root=$('#you-reviews');if(!root)return;
  const box=sharedRooms.inbox,html=sharedRoomReviewInboxHTML(box);if(root.innerHTML!==html)root.innerHTML=html;
  $$('[data-review-inbox]',root).forEach(button=>{button.disabled=!!box?.loading;button.onclick=()=>sharedRoomReviewInboxPage(button.dataset.reviewInbox==='older'?box.page.next_before:button.dataset.reviewInbox==='latest'?'':box.before);});
}
async function sharedRoomReviewInboxLoad(){
  if(!state.user||!can('chat.use')||!can('demands.operate')){sharedRooms.inbox=null;sharedRoomReviewInboxPatch();return;}
  const box=sharedRooms.inbox||(sharedRooms.inbox={page:null,before:'',loading:false,error:'',accessEpoch:0});if(box.loading)return;
  const identity=state.user,epoch=box.accessEpoch||0,current=()=>sharedRooms.inbox===box&&state.user===identity&&box.accessEpoch===epoch&&can('chat.use')&&can('demands.operate');
  box.loading=true;sharedRoomReviewInboxPatch();
  try{
    const page=await request('/room-reviews'+(box.before?'?before='+encodeURIComponent(box.before):''));if(!current())return;
    box.page={...page,reviews:(page.reviews||[]).slice(0,20)};box.error='';
  }catch(err){
    if(!current())return;
    if([401,403,404].includes(err.status))box.page=null;
    box.error='Não foi possível consultar as revisões aguardando sua resposta. '+err.message;
  }finally{if(sharedRooms.inbox===box&&state.user===identity){box.loading=false;sharedRoomReviewInboxPatch();}}
}
async function sharedRoomReviewInboxPage(before){
  const box=sharedRooms.inbox;if(!box||box.loading||before==null||!can('chat.use')||!can('demands.operate'))return;
  box.before=before;await sharedRoomReviewInboxLoad();
}
function sharedRoomReviewsHTML(v,before=''){
  const reviews=v.reviews||[];if(!reviews.length&&!before)return '';
  return '<h3 class="px-heading">Pedidos de revisão</h3><p class="px-muted">Pedir revisão e registrar uma resposta não alteram a decisão nem o andamento da demanda. Uma mudança efetiva exige a ação e a confirmação apropriadas.</p>'+reviews.map(r=>`<article class="px-panel"><div class="px-panel__body px-stack">${sharedRoomReviewDetailsHTML(r)}`+
    (!v.audit&&r.status==='open'&&r.can_respond?`<button type="button" class="px-btn px-btn--sm" data-room-action="reply-review" data-review="${esc(r.id)}">Registrar resposta à revisão</button>`:r.reason?`<p class="px-muted">${esc(r.reason)}</p>`:'')+`<a href="${esc(demandHref(r.demand_id))}">Conferir a demanda e suas ações atuais</a></div></article>`).join('')+
    (v.reviews_has_more?'<p class="px-muted">Até 20 pedidos por página; há revisões anteriores.</p>':'')+
    (!v.audit?`<div class="px-row">${before?'<button type="button" class="px-btn px-btn--sm" data-room-action="reviews-latest">Revisões mais recentes</button>':''}${v.reviews_has_more&&v.reviews_next_before?'<button type="button" class="px-btn px-btn--sm" data-room-action="reviews-older">Revisões anteriores</button>':''}</div>`:'');
}
function sharedRoomReviewCurrent(s,ed){
  const current=s.view?.reviews?.find(r=>r.id===ed.id);
  return !s.denied&&!s.view?.audit&&current?.status==='open'&&current.can_respond&&current.with_id===ed.with_id&&current.since===ed.since;
}
function sharedRoomReviewPatch(s){
  const ed=s.reviewEditor;if(!sharedRoomLive(s)||!ed)return;
  if(!sharedRoomReviewCurrent(s,ed))ed.stale=true;
  const current=s.view?.reviews?.find(r=>r.id===ed.id),notice=$('[data-room-review-notice]',modal);
  if(notice)notice.textContent=ed.notice||(ed.stale?'O pedido, o responsável ou suas permissões mudaram. Sua resposta foi preservada; confira o registro atual e abra novamente o formulário.':'Confira o motivo, a decisão de origem e sua resposta antes de registrar.');
  const context=$('[data-room-review-context]',modal),html=sharedRoomReviewDetailsHTML(current||ed.review);if(context&&context.innerHTML!==html)context.innerHTML=html;
  const submit=$('[data-room-review-submit]',modal);if(submit)submit.disabled=ed.saving||ed.stale||s.busy;
  const cancel=$('[data-room-action="cancel-review"]',modal);if(cancel)cancel.disabled=ed.saving;
}
function sharedRoomReviewStart(s,id){
  if(!sharedRoomLive(s)||s.busy||s.confirming||s.decisionEditor?.saving||s.decisionEditor?.loading||s.reviewEditor?.saving||s.denied||s.view?.audit)return;
  const r=s.view?.reviews?.find(r=>r.id===id);if(r?.status!=='open'||!r.can_respond)return;
  const ed={id:r.id,key:s.id+':'+r.id,review:r,with_id:r.with_id,since:r.since,saving:false,stale:false,notice:''};s.reviewEditor=ed;
  const root=$('[data-room-review-editor]',modal);
  root.innerHTML='<section class="px-panel"><header class="px-panel__head"><h3 class="px-panel__title">Registrar resposta à revisão</h3></header><form class="px-panel__body px-stack" data-room-review-form><div data-room-review-context></div><p data-room-review-notice role="status"></p><label class="px-field"><span class="px-field__label">Resposta do responsável</span><textarea class="px-textarea" name="text" data-room-review-text rows="4" maxlength="10000" required></textarea></label><p>Esta resposta encerra somente o pedido de revisão. Ela não altera a decisão, não pausa, não retoma nem reabre a demanda e não concede autorização. Use as ações formais da demanda para registrar uma eventual mudança.</p><div class="px-row"><button type="button" class="px-btn" data-room-action="cancel-review">Voltar à conversa</button><button type="submit" class="px-btn px-btn--primary" data-room-review-submit>Confirmar registro da resposta</button></div></form></section>';
  const form=$('[data-room-review-form]',root),field=$('[data-room-review-text]',root);field.value=sharedRooms.reviewDrafts[ed.key]||'';
  form.oninput=()=>{if(sharedRoomLive(s)&&s.reviewEditor===ed)sharedRooms.reviewDrafts[ed.key]=field.value;};
  form.onsubmit=async event=>{event.preventDefault();if(!sharedRoomLive(s)||s.reviewEditor!==ed)return;sharedRooms.reviewDrafts[ed.key]=field.value;await sharedRoomReviewReply(s,ed,field.value);};
  sharedRoomReviewPatch(s);
}
function sharedRoomReviewUpsert(s,r){
  if(!r?.id||!s.view)return;s.view.reviews=[r,...(s.view.reviews||[]).filter(x=>x.id!==r.id)].slice(0,20);
}
async function sharedRoomReviewReply(s,ed,value){
  if(!sharedRoomLive(s)||s.reviewEditor!==ed||s.busy||s.confirming||ed.saving||ed.stale||!sharedRoomReviewCurrent(s,ed))return;
  const text=value.trim();if(!text||text.length>10000){ed.notice='Escreva uma resposta de até 10.000 caracteres.';sharedRoomReviewPatch(s);return;}
  const old=sharedRooms.reviewAttempts[ed.key],attempt=old?.text===text?old:{text,client_key:sharedRoomRequestKey()};sharedRooms.reviewAttempts[ed.key]=attempt;
  const epoch=s.accessEpoch||0;ed.saving=true;ed.notice='Registrando a resposta…';sharedRoomReviewPatch(s);
  try{
    const result=await send(sharedRoomPath(s.id,'reviews/'+encodeURIComponent(ed.id)+'/reply'),attempt);
    if(!sharedRoomResponseCurrent(s,epoch)||s.reviewEditor!==ed)return;
    if(sharedRooms.reviewAttempts[ed.key]===attempt)delete sharedRooms.reviewAttempts[ed.key];
    if((sharedRooms.reviewDrafts[ed.key]||'').trim()===text)delete sharedRooms.reviewDrafts[ed.key];
    sharedRoomReviewUpsert(s,result);sharedRoomReviewInboxRemove(r=>r.id===result.id);s.reviewsBefore='';s.reviewEditor=null;$('[data-room-review-editor]',modal).innerHTML='';
    sharedRoomNotice(s,'Resposta registrada. O andamento da demanda e a decisão anterior foram preservados.');sharedRoomPatch(s);await sharedRoomLoad(s);
  }catch(err){
    if(!sharedRoomResponseCurrent(s,epoch)||s.reviewEditor!==ed)return;
    if([401,403,404].includes(err.status))sharedRoomFailure(s,err);
    else if(err.status===409){
      if(err.response?.review){ed.review=err.response.review;sharedRoomReviewUpsert(s,err.response.review);}
      ed.stale=true;ed.notice='O pedido já foi respondido ou mudou. Sua resposta foi preservada; confira o resultado atual antes de qualquer novo registro. '+err.message;ed.saving=false;await sharedRoomLoad(s);
    }else ed.notice='Não foi possível confirmar o registro. Sua resposta foi preservada; reenviar o mesmo texto não duplica a resposta. '+err.message;
  }finally{if(sharedRoomResponseCurrent(s,epoch)){if(s.reviewEditor===ed){ed.saving=false;sharedRoomReviewPatch(s);}sharedRoomPoll(s);}}
}
// Conversa (Praxis 2 DS, Conversa; phase 3 of the coordinator): the Praxis answers questions about a
// demand or the board in the side rail. It only reads: an action of an answer is a button that runs
// with the permission of whoever clicks (safe), opens the decision with the suggestion carried
// (judgment), or does not exist (a decision of a person only). It exists only when the board says so
// (state.board.chat: an account with the role and the permission chat.use). Every phrase comes from
// the server (api/chat.go); the panel only lays it out. A conversation tied to a demand opens in place
// of its data and comes back when the person returns to it (openFor); the general one stays open
// across pages. While a turn runs the panel asks again every 2 s, only for what came after the
// question (?after=). Drafts live per conversation for the session of the page.
const chat={open:false,view:null,list:null,listing:false,drafts:{},openFor:{},timer:0,sending:false,pendingRun:null,error:''};
let chatDecision=null;
const chatOn=()=>!!state.board?.chat;
const chatNarrow=()=>matchMedia('(max-width:899px)').matches;
const chatPath=(...p)=>'/chat'+p.map(x=>'/'+encodeURIComponent(x)).join('');
// The reference that makes a decision opened from the chat recorded as "pelo chat" (api/chat.go,
// decisionActor), only for the demand it was opened for.
const chatQuery=d=>chatDecision&&chatDecision.demand===d.id?`?chat=${encodeURIComponent(chatDecision.chat)}&msg=${encodeURIComponent(chatDecision.msg)}&n=${encodeURIComponent(chatDecision.n)}`:'';
async function chatOpenDemand(id){
  chat.openFor[id]=true;
  try{chatShow(await send('/chat',{demand_id:id}));}catch(err){chat.openFor[id]=false;toast(err.message);}
}
// The general conversation: the latest of the person, or a new one.
async function chatOpenGeneral(fresh=false){
  try{
    const r=fresh?null:await request('/chat');if(r)chat.list=r.chats;
    const g=r?.chats.find(c=>!c.demand_id);
    const linked=chat.view?.demand?.id;if(linked)chat.openFor[linked]=false;
    chatShow(g?await request(chatPath(g.id)):await send('/chat',{}));
  }catch(err){toast(err.message)}
}
function chatShow(v){
  const same=chat.open&&chat.view?.id===v.id;
  chat.view=v;chat.open=true;chat.listing=false;chat.error='';
  if(same)chatPatch();else chatDraw();
  chatLayout();chatPoll();
  if(!same)($('#chat-text')||$('#chat-rail .px-chat__head button'))?.focus({preventScroll:true});
}
// Closing gives the rail back to the data of the demand; hiding (another page) keeps the
// conversation of the demand to open again when the person comes back to it.
function chatClose(){
  const id=chat.view?.demand?.id;if(id)chat.openFor[id]=false;
  chatHide();
  if(id)$('[data-chat-ask]')?.focus({preventScroll:true});
}
function chatHide(){chat.open=false;clearTimeout(chat.timer);chatStreamStop();chatLayout();}
function chatRoute(){
  if(!chatOn()){if(chat.open)chatHide();chatLayout();return;}
  const p=hashParts(),here=p[0]==='demands'&&p[1]&&state.detail?.demand.id===p[1]?p[1]:'',linked=chat.view?.demand?.id||'';
  if(chat.open&&linked&&linked!==here)chatHide();
  if(here&&chat.openFor[here]&&!(chat.open&&linked===here))chatOpenDemand(here);
  chatLayout();
}
function chatLayout(){
  const shell=$('.shell'),rail=$('#chat-rail');if(!shell||!rail)return;
  const on=chat.open&&chatOn()&&!!chat.view,here=on&&state.detail?.demand.id&&chat.view.demand?.id===state.detail.demand.id;
  rail.hidden=!on;shell.classList.toggle('has-chat',on);shell.classList.toggle('chat-demand',!!here);
  $$('[data-chat-ask]').forEach(b=>b.setAttribute('aria-expanded',String(!!here)));
  $$('[data-chat-general]').forEach(b=>b.setAttribute('aria-expanded',String(on&&!chat.view.demand)));
}
// A turn open is followed by the stream of the conversation (api/chatstream.go): its activity and the
// text of the answer as the model writes it. Without EventSource, or when the stream fails, the panel
// reads the conversation every 2 s, as it always did.
function chatPoll(){
  clearTimeout(chat.timer);chat.timer=0;
  if(!chat.open||!chat.view?.open){chatStreamStop();return;}
  if(window.EventSource&&chat.streamFor!==chat.view.id+':off'){chatStream();return;}
  chat.timer=setTimeout(chatFetch,2000);
}
function chatStreamStop(){if(chat.es){chat.es.close();chat.es=null;}chat.live=null;}
function chatStream(){
  const v=chat.view;if(chat.es&&chat.streamFor===v.id)return;
  chatStreamStop();
  const es=chat.es=new EventSource('/api/v1'+chatPath('stream',v.id));chat.streamFor=v.id;
  const mine=()=>chat.es===es&&chat.view?.id===v.id;
  const data=e=>{try{return JSON.parse(e.data)}catch{return {}}};
  es.addEventListener('activity',e=>{if(!mine())return;const d=data(e);chat.live={...(chat.live?.turn===d.turn?chat.live:{text:''}),turn:d.turn,activity:d.text};chatPatch();});
  es.addEventListener('delta',e=>{if(!mine())return;const d=data(e),l=chat.live?.turn===d.turn?chat.live:{turn:d.turn,activity:'',text:''};l.text=d.reset?(d.text||''):l.text+(d.text||'');chat.live=l;chatPatch();});
  // The end of the turn: the conversation is read whole (the answer, its cards, a message of the system).
  es.addEventListener('message',()=>{if(!mine())return;chatStreamStop();chatFetch(true);});
  es.onerror=()=>{
    if(!mine())return;
    // The stream failed (or the server ended it): the panel goes back to reading every 2 s.
    chatStreamStop();chat.streamFor=v.id+':off';chatPoll();
  };
}
async function chatFetch(full=false){
  const v=chat.view;if(!v)return;
  const msgs=v.messages,at=msgs.findIndex(m=>m.role==='assistant'&&(m.status==='queued'||m.status==='running')),after=!full&&at>0?msgs[at-1].id:'';
  try{
    const r=await request(chatPath(v.id)+(after?'?after='+encodeURIComponent(after):''));
    if(chat.view!==v)return;
    if(after&&r.after===after)r.messages=msgs.slice(0,at).concat(r.messages);
    chat.view=r;chatPatch();
  }catch(err){if(chat.view===v){chat.error=err.message;chatPatch();}}
  chatPoll();
}
const chatCite=c=>c.href?`<a class="px-cite" href="${esc(c.href)}"${c.run?` data-chat-run="${esc(c.run)}"`:''}>${esc(c.label)}</a>`:`<span class="px-mono">${esc(c.label)}</span>`;
function chatActHTML(v,m,a,first){
  const other=a.demand_id&&v.demand?.id!==a.demand_id?(a.demand_ref?'#'+a.demand_ref+' · ':'')+(a.demand_title||''):'';
  const why=[other,a.done||a.reason||a.effect].filter(Boolean).join(': ');
  const b=a.done?`<button type="button" class="px-btn px-btn--sm" disabled>${icon('check')}${esc(a.label)}</button>`:
    a.enabled?`<button type="button" class="px-btn px-btn--sm${first?' px-btn--primary':''}" data-chat-act="${esc(m.id)}:${esc(a.n)}">${esc(a.label)}</button>`:
    `<button type="button" class="px-btn px-btn--sm" disabled>${esc(a.label)}</button>`;
  return `<div class="px-msg__actions">${b}</div>${why?`<p class="px-msg__why">${esc(why)}</p>`:''}`;
}
// Answer of the chat: the simple Markdown the prompt asks for (paragraphs, "- " lists, **strong**,
// `code`), applied to text that is already escaped, so nothing the agent writes becomes markup.
// Tool output stays folded as in pxProse. Nothing is cut.
const chatInline=s=>esc(s).replace(/\*\*([^*\n]+)\*\*/g,"<strong>$1</strong>").replace(/`([^`\n]+)`/g,"<code class=\"px-mono\">$1</code>");
function chatProse(text,key){
  return logParts(text).map((p,j)=>{
    if(p.log)return pxMore(`Ver a saída de ferramenta (${lineSize(p.text)})`,p.text,key+"-"+j);
    const out=[];let para=[],items=[];
    const flush=()=>{
      if(para.length){out.push(`<p class="px-msg__text">${para.map(chatInline).join("\n")}</p>`);para=[];}
      if(items.length){out.push(`<ul class="px-msg__list">${items.map(i=>`<li>${chatInline(i)}</li>`).join("")}</ul>`);items=[];}
    };
    for(const raw of p.text.split(/\r?\n/)){
      const line=raw.replace(/^#{1,6}\s+/,"");
      const li=/^\s*(?:[-*•]|\d+[.)])\s+(.*)$/.exec(line);
      if(li){if(para.length)flush();items.push(li[1]);}
      else if(!line.trim())flush();
      else{if(items.length)flush();para.push(line);}
    }
    flush();
    return out.join("");
  }).join("");
}
function chatMsgHTML(v,m){
  if(m.role==='user')return `<div class="px-msg px-msg--me"><p class="px-msg__text">${esc(m.text)}</p></div>`;
  if(m.role==='system')return `<p class="px-chat__wait chat-system">${icon(/^Feito/.test(m.text)?'check':'info')}<span>${esc(m.text)}</span></p>`;
  if(m.status==='queued'||m.status==='running'){
    // A turn the model answers: the activity of now and the text as it arrives (the stream, or the
    // latest reading); the cards come with the end of the turn.
    const live=chat.live?.turn===m.id?chat.live:null,doing=live?.activity||m.activity,partial=live?live.text:(m.partial||'');
    const line=`<p class="px-chat__wait" role="status">${icon('clock')}<span>${esc(live&&doing?doing:m.wait)}</span></p>`;
    return chatRanHTML(m)+(partial?`<div class="px-msg"><p class="px-msg__who">${pxMark(true)}Praxis</p>${chatProse(partial,'chat-live-'+m.id)}</div>`:'')+line;
  }
  if(m.status==='done'){
    const first=(m.actions||[]).findIndex(a=>a.enabled&&!a.done);
    return chatRanHTML(m)+`<div class="px-msg"><p class="px-msg__who">${pxMark(true)}Praxis</p>${chatProse(m.answer||'','chat-'+m.id)}`+
      (m.cites?.length?`<div class="px-msg__cites">${m.cites.map(chatCite).join('')}</div>`:'')+(m.actions||[]).map((a,k)=>chatActHTML(v,m,a,k===first)).join('')+
      // The suggestion of an authorization (phase 2): a card that opens the dialog to review; the chat
      // never saves one.
      (m.policy?`<div class="px-msg__policy"><p class="px-overline">Sugestão de autorização</p><p class="px-msg__text">${esc(m.policy.text)}</p><div class="px-msg__actions"><button type="button" class="px-btn px-btn--sm" data-chat-policy="${esc(m.id)}">Autorizar sempre</button></div><p class="px-msg__why">Abre a autorização para você conferir. Nada vale antes de “Confirmar autorização”.</p></div>`:'')+
      (m.by_model?`<p class="px-msg__why">${esc(m.by_model)}</p>`:'')+'</div>';
  }
  return chatRanHTML(m)+(m.error?`<p class="px-chat__wait chat-system">${icon('info')}<span>${esc(m.error)}</span></p>`:'');
}
// The actions a turn answered by the model executed in the name of the person, each one already done.
const chatRanHTML=m=>(m.ran||[]).map(r=>`<p class="px-chat__wait chat-system">${icon('check')}<span>${esc(`Feito pela conversa: ${r.label} (${r.by}).`)}</span></p>`).join('');
function chatLogHTML(v){
  const d=v.demand;
  const empty=!v.messages.length?`<div class="px-msg"><p class="px-msg__who">${pxMark(true)}Praxis</p><p class="px-msg__text">${esc(d?'Pergunte sobre esta demanda. O Praxis lê o histórico, as execuções e o código e diz de onde tirou cada coisa.':'Pergunte sobre o quadro: o que está parado, com quem e por quê. Para falar de uma demanda, cite o número dela, como #1886.')}</p>`+
    (v.suggestions?.length&&v.mine?`<div class="px-msg__actions">${v.suggestions.map(s=>`<button type="button" class="px-btn px-btn--sm" data-chat-suggest="${esc(s)}">${esc(s)}</button>`).join('')}</div>`:'')+'</div>':'';
  const retry=v.messages.some(m=>m.retry)?'<div class="px-msg__actions"><button type="button" class="px-btn px-btn--sm" data-chat="retry">Tentar de novo</button></div>':'';
  return empty+v.messages.map(m=>chatMsgHTML(v,m)).join('')+retry;
}
const chatPinnedHTML=p=>p?`<div class="px-chat__pinned"><span class="px-status px-status--them">${icon('user')}${esc(p.phrase)}</span><p>${esc(p.summary||p.situation)}</p>${p.can_answer?'<button type="button" class="px-btn px-btn--sm" data-chat="decide">Abrir a decisão</button>':''}</div>`:'';
// The compose area: the field, or a neutral notice in its place when the limit of the hour was
// reached (it says when it comes back). An account busy or paused keeps the field: the question
// waits in the queue and the line of the turn says so.
function chatComposeHTML(v){
  if(!v.mine)return '';
  if(v.limit)return `<div class="px-chat__compose">${pxNotice(esc(v.limit),'clock')}</div>`;
  return `<div class="px-chat__compose"><div data-chat-note></div><label class="px-field"><span class="px-field__label">Sua pergunta</span><textarea class="px-textarea" id="chat-text" rows="2" placeholder="${esc(v.demand?'Ex.: é o mesmo bloqueio de antes?':'Ex.: quantas demandas pararam por tempo nesta semana?')}"></textarea></label>`+
    `<p class="px-field__error" data-chat-error role="alert"></p><div class="px-chat__send"><p class="px-chat__hint">${esc(v.model_answers?'O Praxis lê e, só quando você pede, retoma, pausa ou atualiza com a sua permissão. O resto são botões.':'O Praxis só lê. Mudanças são botões e usam a sua permissão.')}</p><button type="button" class="px-btn px-btn--sm px-btn--quiet" data-chat="cancel">Cancelar pergunta</button><button type="button" class="px-btn px-btn--primary" data-chat="send">Enviar</button></div></div>`;
}
function chatListHTML(){
  const list=chat.list||[];
  return `<div class="px-chat__log chat-list" role="region" aria-label="Suas conversas"><p class="px-overline">Suas conversas</p>`+
    (list.length?`<ul class="chat-list__items">${list.map(c=>`<li><button type="button" class="chat-list__item" data-chat-open="${esc(c.id)}" data-chat-demand="${esc(c.demand_id||'')}"><strong>${esc(c.title)}</strong><span>${esc(c.demand_id?(c.demand_ref?'#'+c.demand_ref+' · ':'')+(c.demand||''):'Conversa geral')} · ${esc(c.when)} · ${esc(count(c.turns,'pergunta','perguntas'))}</span></button></li>`).join('')}</ul>`:'<p class="px-muted">Nenhuma conversa ainda.</p>')+
    '<div class="px-msg__actions"><button type="button" class="px-btn px-btn--sm" data-chat="new">Nova conversa geral</button></div></div>';
}
function chatDraw(){
  const rail=$('#chat-rail'),v=chat.view;if(!rail||!v)return;
  const d=v.demand,sub=d?[d.ref?'#'+d.ref:'',d.product].filter(Boolean).join(' · '):'Sobre o quadro e todas as demandas';
  rail.innerHTML=`<section class="px px-chat" aria-labelledby="chat-title"><header class="px-chat__head"><button type="button" class="px-btn px-btn--sm px-btn--quiet chat-back" data-chat="close">${icon('back')}Voltar</button>${pxMark()}<h2 class="px-chat__title" id="chat-title">${esc(d?'Perguntar sobre a demanda':'Perguntar ao Praxis')}<span>${esc(sub)}</span></h2>`+
    (d?'':`<button type="button" class="px-icon-btn" data-chat="list" aria-label="Suas conversas" aria-expanded="false">${icon('list')}</button>`)+
    `<button type="button" class="px-icon-btn chat-x" data-chat="close" aria-label="${esc(d?'Fechar a conversa e voltar aos dados da demanda':'Fechar a conversa')}">${icon('close')}</button></header>`+
    `<div data-chat-pinned></div><div class="px-chat__log" role="log" aria-label="Mensagens" data-chat-log></div><div data-chat-compose></div></section>`;
  rail.drawn={};
  chatBind(rail);chatPatch(true);
}
// Patches what changed, keeping the field (and what is typed in it), the focus and the place in
// the log; a log at its end stays at its end.
function chatPatch(scroll=false){
  const rail=$('#chat-rail'),v=chat.view;if(!rail||!v||!rail.drawn)return;
  const set=(key,el,html)=>{if(el&&rail.drawn[key]!==html){el.innerHTML=html;rail.drawn[key]=html;return true;}return false;};
  set('pinned',$('[data-chat-pinned]',rail),chatPinnedHTML(v.pinned));
  const log=$('[data-chat-log]',rail);
  log.hidden=chat.listing;
  let listEl=$('.chat-list',rail);
  if(chat.listing){if(!listEl){log.insertAdjacentHTML('afterend',chatListHTML());}else listEl.outerHTML=chatListHTML();}else listEl?.remove();
  $('[data-chat="list"]',rail)?.setAttribute('aria-expanded',String(chat.listing));
  const end=log.scrollHeight-log.scrollTop-log.clientHeight<40;
  if(set('log',log,chatLogHTML(v))&&(end||scroll))log.scrollTop=log.scrollHeight;
  const composeEl=$('[data-chat-compose]',rail);
  composeEl.hidden=chat.listing;
  if(set('compose',composeEl,chatComposeHTML(v))){
    const t=$('#chat-text',rail);if(t){t.value=chat.drafts[v.id]||'';chatBindText(t);}
  }
  const note=$('[data-chat-note]',rail);
  if(note)set('note',note,!v.free_now&&!v.open?`<p class="px-chat__wait">${icon('clock')}<span>Nenhuma conta livre agora: o que você perguntar espera na fila e o Praxis responde assim que uma ficar livre.</span></p>`:'');
  const send=$('[data-chat="send"]',rail),cancel=$('[data-chat="cancel"]',rail),hint=$('.px-chat__hint',rail),err=$('[data-chat-error]',rail);
  if(send){send.disabled=v.open||chat.sending;cancel.hidden=!v.open;hint.hidden=v.open;}
  if(err)err.textContent=chat.error;
}
function chatBindText(t){
  t.oninput=()=>{chat.drafts[chat.view.id]=t.value;};
  t.onkeydown=e=>{if(e.key==='Enter'&&!e.shiftKey&&!e.isComposing){e.preventDefault();chatSend();}};
}
function chatBind(rail){
  rail.onclick=async e=>{
    const b=e.target.closest('button,a');if(!b||!rail.contains(b))return;
    if(b.dataset.chatSuggest)return chatSend(b.dataset.chatSuggest);
    if(b.dataset.chatAct)return chatAct(b);
    if(b.dataset.chatPolicy)return policyOpen(chatPath(chat.view.id,'policy',b.dataset.chatPolicy),async()=>{await refresh();});
    if(b.dataset.chatOpen!==undefined)return chatPick(b.dataset.chatOpen,b.dataset.chatDemand);
    if(b.matches('a.px-cite'))return chatCiteClick(e,b);
    const what=b.dataset.chat;if(!what)return;
    if(what==='close')return chatClose();
    if(what==='send')return chatSend();
    if(what==='decide')return chatDecide();
    if(what==='list'){chat.listing=!chat.listing;if(chat.listing)try{chat.list=(await request('/chat')).chats}catch(err){toast(err.message)}chatPatch();return;}
    if(what==='new')return chatOpenGeneral(true);
    if(what==='cancel'||what==='retry'){
      b.disabled=true;
      try{chat.view=await send(chatPath(chat.view.id,what),{});chat.error='';if(what==='retry'){chat.streamFor='';chatStreamStop();}chatPatch(true);chatPoll();}catch(err){toast(err.message);chatFetch(true);}finally{b.disabled=false}
    }
  };
  rail.onkeydown=e=>{if(e.key==='Escape'&&chatNarrow()){e.preventDefault();chatClose();}};
}
async function chatSend(text){
  const v=chat.view,t=$('#chat-text');if(!v||v.open||chat.sending)return;
  text=String(text??t?.value??'').trim();if(!text){t?.focus();return;}
  chat.sending=true;chat.error='';chatPatch();
  try{
    const r=await send(chatPath(v.id,'messages'),{text});
    chat.drafts[v.id]='';if(t)t.value='';
    // A new turn tries the stream again, even after one that failed.
    chat.view=r;chat.streamFor='';chatStreamStop();chatPatch(true);chatPoll();
  }catch(err){chat.error=err.message;try{chat.view=await request(chatPath(v.id));}catch{}}
  finally{chat.sending=false;chatPatch();}
}
// The pinned question leads to the decision of the demand: on its page, the block in Agora (or the
// next step, which says what to do); elsewhere, the page. On a phone the conversation, over the
// whole screen, closes first.
function chatDecide(){
  const id=chat.view?.demand?.id;if(!id)return;
  if(chatNarrow())chatClose();
  if(state.detail?.demand.id!==id){location.hash=demandHref(id);return;}
  goTab(id,'agora');const f=$('#decision')||$('#next-step');if(f){scrollUnder(f);f.focus({preventScroll:true});}
}
// A citation of a run opens it in Execuções of its demand; on another page, once that page is drawn.
function chatCiteClick(e,a){
  if(chatNarrow())chatHide();
  const run=a.dataset.chatRun;if(!run)return;
  e.preventDefault();
  const id=(/^#\/demands\/([^/?]+)/.exec(a.getAttribute('href'))||[])[1];if(!id)return;
  if(state.detail?.demand.id===id)return openRun(id,run);
  chat.pendingRun={id,run};location.hash=demandHref(id,'execucoes');
}
async function chatPick(id,demand){
  if(demand){chat.listing=false;chat.openFor[demand]=true;if(state.detail?.demand.id===demand)return chatOpenDemand(demand);location.hash=demandHref(demand);return;}
  try{chatShow(await request(chatPath(id)));}catch(err){toast(err.message)}
}
// An action of an answer: a safe one runs here with the permission of the person, and the result
// enters the conversation; one of judgment opens the decision of the demand with the suggestion in
// its fields and its options tagged, nothing confirmed.
async function chatAct(b){
  const v=chat.view,[msg,n]=b.dataset.chatAct.split(':'),m=v.messages.find(x=>x.id===msg),a=m?.actions?.find(x=>String(x.n)===n);if(!a)return;
  if(a.risk==='judgment')return chatJudge(v,m,a);
  b.disabled=true;
  try{const r=await send(chatPath(v.id,'actions',msg,n),{});chat.view=r.chat;chatPatch(true);await refresh();}
  catch(err){toast(err.message);chatFetch(true);}
}
async function chatJudge(v,m,a){
  const act=a.action==='more_cycles'?'cycles':a.action;
  let data=state.detail?.demand.id===a.demand_id?state.detail:null;
  try{if(!data)data=await request('/demands/'+encodeURIComponent(a.demand_id));}catch(err){toast(err.message);return;}
  const o=decisionFor(act,data.demand,data.runs);
  if(!o){toast('A demanda não espera mais esta decisão.');chatFetch(true);return;}
  chatDecision={chat:v.id,msg:m.id,n:a.n,demand:a.demand_id};
  o.done=async()=>{await chatFetch(true);await refresh();};
  const form=decisionDialog(o);
  modal.addEventListener('close',()=>{chatDecision=null;},{once:true});
  chatSuggest(form,a);
}
// The suggestion of the chat in the decision: the text and the number of cycles in the fields, the
// recommended option of each problem tagged; the person reviews and confirms.
function chatSuggest(form,a){
  if(!form)return;
  const t=$('[name=text]',form);if(t&&a.text)t.value=a.text;
  const n=$('[name=additional]',form);if(n&&a.cycles)n.value=a.cycles;
  (a.choices||[]).forEach((c,k)=>{
    const label=$(`input[name="pre${k}"][value="${CSS.escape(c)}"]`,form)?.closest('.px-option')?.querySelector('.px-option__label');
    if(label&&!$('.px-tag',label))label.insertAdjacentHTML('beforeend',' <span class="px-tag">Recomendada pelo Praxis</span>');
  });
  ($('.px-dialog__split>.px-stack:last-child',form)||$('.px-dialog__body',form))?.insertAdjacentHTML('afterbegin',pxNotice('Sugestão do Praxis na conversa, já nos campos. Revise e confirme: a decisão fica registrada com o seu nome, pelo chat.','message'));
  form.dispatchEvent(new Event('input',{bubbles:true}));
}
// The text of a conversation for the audit (users.manage): read only, nothing clickable but the
// citations.
async function chatAuditDialog(id){
  let v;try{v=await request('/chat/audit/'+encodeURIComponent(id));}catch(err){toast(err.message);return;}
  const back=document.activeElement;
  modal.className='px px-dialog';
  modal.innerHTML=`<header class="px-dialog__head"><div class="px-dialog__heading"><h2 class="px-dialog__title" id="modal-title">${esc(v.title)}</h2><p class="px-dialog__sub">${esc(v.owner_name)}${v.demand?' · '+esc((v.demand.ref?'#'+v.demand.ref+' · ':'')+v.demand.title):' · Conversa geral'}</p></div><button type="button" class="px-icon-btn" data-dismiss aria-label="Fechar">${icon('close')}</button></header>`+
    `<div class="px-dialog__body"><div class="px-chat__log chat-audit" role="log" aria-label="Mensagens">${v.messages.length?v.messages.map(m=>chatMsgHTML(v,m)).join(''):'<p class="px-muted">Conversa sem perguntas.</p>'}</div></div>`;
  $$('[data-dismiss]',modal).forEach(b=>b.onclick=()=>modal.close());
  $$('a.px-cite',modal).forEach(a=>a.addEventListener('click',()=>modal.close()));
  modal.addEventListener('close',()=>{modal.className='';if(back?.isConnected)back.focus();},{once:true});
  modal.showModal();
}
// How long the demand has waited, from waiting_since of its card (api/board.go).
const waitText=ms=>{const m=Math.max(1,Math.floor(ms/60000)),h=Math.floor(m/60),days=Math.floor(h/24);return days>=2?days+' dias':h?h+' h':m+' min';};
// Pieces of a decision dialog. label and then are HTML: the caller escapes what came from people.
const pxOption=(name,value,label,then,attrs='')=>`<label class="px-option"><input type="radio" name="${name}" value="${value}" ${attrs}><span><span class="px-option__label">${label}</span>${then?`<span class="px-option__then">${then}</span>`:''}</span></label>`;
const pxChoices=(id,question,options)=>`<div class="px-stack" role="radiogroup" aria-labelledby="${id}"><p class="px-overline" id="${id}">${question}</p>${options}</div>`;
let pxFieldID=0;
// The label names only the control (people and tests find the field by it); the hint follows it.
function pxField(label,control,hint='',optional=false){
  const id='decision-field-'+(++pxFieldID);
  return `<div class="px-field"><label class="px-field__label" for="${id}">${label}${optional?' <span class="px-muted">(opcional)</span>':''}</label>${control(id)}${hint?`<span class="px-field__hint">${hint}</span>`:''}</div>`;
}
const pxGroup=(label,html)=>`<div class="px-group"><p class="px-overline">${label}</p>${html}</div>`;
const pxText=t=>`<p class="px-prose">${esc(t)}</p>`;
const pxList=(items,ordered)=>(items||[]).length?`<${ordered?'ol':'ul'} class="px-list">${items.map(x=>`<li>${esc(x)}</li>`).join('')}</${ordered?'ol':'ul'}>`:'<p class="px-muted">Nada informado.</p>';
// Tool output inside what an agent wrote (a log, a stack trace, a terminal excerpt) is folded and
// the rest stays as prose (logParts). Display only: every line goes to one part, in order, and only
// blank lines at the edges of a part are dropped. A line looks like output when it is indented as
// code (4 spaces or a tab, but not a list item) or starts like a log, a prompt, a stack frame or a
// test runner; a part is output only from two such lines on (blank lines between them included) or
// between ``` fences, so a lone line, and anything in doubt, stays visible as prose.
const logLine=/^(?:\t|    )\s*(?!(?:[-*•]|\d+[.)])\s)\S|^\s*(?:\$ |at \S.*[:(]\d|\d{4}-\d\d-\d\d[ T]\d\d:\d\d|\d\d:\d\d:\d\d[.,]\d|\[[a-z][\w.:-]*\] |(?:INFO|WARN|WARNING|ERROR|DEBUG|TRACE|FATAL)\b|=== RUN|--- (?:FAIL|PASS)|(?:FAIL|PASS|ok)\s|Traceback \(|File ".*", line \d|\S+\(\d+(?:,\d+)?\):? (?:error|warning|erro|aviso|fatal)|\S+:\d+:\d+: (?:error|warning))/;
function logParts(text){
  const lines=String(text??'').replace(/\r\n?/g,'\n').split('\n'),parts=[],fence=/^\s*```/;
  let prose=[];
  const put=(log,ls)=>{
    let a=0,b=ls.length;while(a<b&&!ls[a].trim())a++;while(b>a&&!ls[b-1].trim())b--;
    if(a<b)parts.push({log,text:ls.slice(a,b).join('\n')});
  };
  const flush=()=>{put(false,prose);prose=[];};
  for(let i=0;i<lines.length;){
    if(fence.test(lines[i])){let j=i+1;while(j<lines.length&&!fence.test(lines[j]))j++;flush();put(true,lines.slice(i,j+1));i=j+1;continue;}
    if(logLine.test(lines[i])){
      let j=i,n=0,end=i;
      for(;j<lines.length&&!fence.test(lines[j])&&(!lines[j].trim()||logLine.test(lines[j]));j++)if(lines[j].trim()){n++;end=j+1;}
      if(n>=2){flush();put(true,lines.slice(i,end));i=end;continue;}
    }
    prose.push(lines[i++]);
  }
  flush();
  return parts;
}
const lineSize=t=>{const n=String(t||'').split('\n').length;return n>1?count(n,'linha','linhas'):count(String(t||'').length,'caractere','caracteres');};
// Raw output folded in place (Praxis 2 DS, Achados): the label says what it is and how long. key
// (data-more) finds it again when the page redraws (detailsKey).
const pxMore=(label,text,key='')=>`<details class="px-more"${key?` data-more="${esc(key)}"`:''}><summary>${icon('chev')}${esc(label)}</summary><pre class="px-log">${esc(text)}</pre></details>`;
// Text of an agent or of the controller, whole: prose in cls, tool output folded (logParts).
// Length of the first sentence of a finding, its title (0: none): up to the first period followed
// by a space and a capital letter or by the end of a line, or up to the first line break, within
// 200 characters. A period inside a number ("R$ 0,03", "4.2", "1.1.04.001") does not end it.
const leadEnd=t=>{const m=/\.(?= \p{Lu}|\n|$)|\n/u.exec(t);const n=!m?0:m[0]==='\n'?m.index:m.index+1;return n<=200?n:0;};
// lead: the first sentence of the first prose part gets the emphasis of a title; nothing moves.
// A prose part followed by tool output ended in a line break in the text (logParts takes it).
const pxProse=(text,cls='px-prose',key='t',lead=false)=>logParts(text).map((p,j,all)=>{
  if(p.log)return pxMore(`Ver a saída de ferramenta (${lineSize(p.text)})`,p.text,key+'-'+j);
  const n=lead&&j===0?leadEnd(all.length>1?p.text+'\n':p.text):0;
  return `<div class="${cls}">${n?`<strong class="finding-lead">${esc(p.text.substring(0,n))}</strong>`:''}${esc(p.text.substring(n))}</div>`;
}).join('');
// Findings of an agent (Praxis 2 DS, Achados; the prompt marks each one, findingClassNote in
// internal/runner/prompts.go): the count by kind, then one per line, defects first. A finding
// without a mark (older reports, a failed check) is shown as an observation: no kind is guessed.
// Only a defect sends the demand back, so only it is red. Nothing is cut: the text goes whole,
// with its tool output folded. findingsHTML(items, {summary, label, key}) gives the px-findings
// block ('' with neither findings nor summary); markCounts(text) counts the marks of findings
// joined in one text (d.error), for the short reason of the board (reasonLine).
const findingKinds={defect:['Defeito','alert','fail','defeito','defeitos'],pre:['Preexistente','shield','','preexistente','preexistentes'],obs:['Observação','info','','observação','observações']};
const findingMark=/^\s*\[(DEFEITO|PREEXISTENTE|OBSERVA[ÇC][ÃA]O)\]\s*/i;
const markKind=m=>({D:'defect',P:'pre'})[m[0].toUpperCase()]||'obs';
const findingOf=text=>{const t=String(text??''),m=findingMark.exec(t);return {kind:m?markKind(m[1]):'obs',text:m?t.replace(findingMark,''):t};};
const findingPill=(k,text,withIcon=true)=>`<span class="px-status${findingKinds[k][2]?' px-status--'+findingKinds[k][2]:''}">${withIcon?icon(findingKinds[k][1]):''}${esc(text)}</span>`;
function findingsHTML(items,{summary='',label='',key='f'}={}){
  const order=Object.keys(findingKinds),list=(items||[]).map((x,i)=>({...findingOf(x),i})).sort((a,b)=>order.indexOf(a.kind)-order.indexOf(b.kind)||a.i-b.i);
  if(!list.length&&!summary)return '';
  const n=k=>list.filter(f=>f.kind===k).length;
  const counts=order.filter(n).map(k=>findingPill(k,count(n(k),findingKinds[k][3],findingKinds[k][4]),k==='defect')).join('');
  // The count comes first, before a summary that may be long: it is what the person needs to see.
  return `<div class="px px-findings">${label?`<p class="px-overline">${esc(label)}</p>`:''}`+
    (list.length?`<div class="px-row" role="group" aria-label="${esc(order.filter(n).map(k=>count(n(k),findingKinds[k][3],findingKinds[k][4])).join(', '))}">${counts}</div>`:'')+
    (summary?pxProse(summary,'px-findings__summary',key+'s'):'')+
    (list.length?`<div>${list.map(f=>`<div class="px-finding" data-finding="${f.kind}"><span>${findingPill(f.kind,findingKinds[f.kind][0])}</span><div class="finding-body">${pxProse(f.text,'px-finding__text',key+f.i,true)}</div></div>`).join('')}</div>`:'')+'</div>';
}
const markCounts=text=>{const n={defect:0,pre:0,obs:0};for(const m of String(text||'').matchAll(/(?:^|; )\[(DEFEITO|PREEXISTENTE|OBSERVA[ÇC][ÃA]O)\]/gi))n[markKind(m[1])]++;return n;};
// Kind of demand (required, no default) and the visual proposal, offered only for improvements.
// test: the form also offers the kind test, with the branch of the card (not in the triage nor
// in a linked demand, which always develop).
function kindFields(kind='',visual=false,test=false,branch=''){
  return select('Tipo da demanda','kind',[['','Selecione o tipo'],['bug',demandKinds.bug],['improvement',demandKinds.improvement],...(test?[['test',testKindLabel]]:[])],kind)+
    '<div class="form-hint">Correção (bug): restaura um comportamento errado (cálculo, formatação) sem mudar regra de negócio, e segue sem aprovação humana. Melhoria: muda ou acrescenta comportamento; a análise documenta proposta, impactos, rotinas afetadas e critérios de aceite, e um humano aprova antes do desenvolvimento.'+(test?' Teste: uma pessoa já desenvolveu o card em uma branch e só precisa do teste; não há análise, desenvolvimento, homologação nem PR.':'')+'</div>'+
    (test?`<div class="px-when" data-test-branch hidden>${field('Branch do card','test_branch',branch,'Ex.: feature/1674-exportar-vendas')}<div class="form-hint">Branch do repositório do produto em que o card foi desenvolvido, já enviada ao provedor. O Praxis sobe o ambiente nessa branch, confere se o que mudou em relação à branch de destino está coberto por testes, cria os testes que faltam e roda todas as verificações cabíveis. Aprovado, os testes criados são publicados nessa mesma branch, por cima do commit testado, sem force e sem PR: nada além de arquivos de teste é escrito nela. Reprovado, a demanda para; corrija na branch e retome, e o teste recomeça sobre o commit novo.</div></div>`:'')+
    `<label class="checkbox-label"><input type="checkbox" name="visual_proposal" ${visual?'checked':''}>Pedir proposta visual (telas novas ou alteradas; só em melhorias)</label>`;
}
function bindKind(){
  const k=$('[name=kind]',modal),v=$('[name=visual_proposal]',modal);if(!k||!v)return;
  const box=$('[data-test-branch]',modal),b=box&&$('[name=test_branch]',box);if(b)b.maxLength=200;
  k.required=true;const sync=()=>{v.disabled=k.value!=='improvement';if(v.disabled)v.checked=false;if(box){box.hidden=k.value!=='test';b.required=!box.hidden;}};k.onchange=sync;sync();
}
// Internal ID of the demand (required): the board card number or another unique identifier. It
// names the branch: hotfix/T_<ID> for a bug (N3), T_<ID> for an improvement (customization).
function refField(ref=''){
  return field('ID interno','ref',ref,'Ex.: 1674 (número do card no board)')+'<div class="form-hint" data-ref-hint></div>';
}
function bindRef(){
  const r=$('[name=ref]',modal),k=$('[name=kind]',modal),hint=$('[data-ref-hint]',modal);if(!r||!hint)return;
  r.required=true;r.maxLength=40;r.pattern='[A-Za-z0-9][A-Za-z0-9_\\-]*';
  const sync=()=>{const id=r.value.trim()||'<ID>';hint.textContent=k?.value==='test'?'Número do card no board ou outro identificador. A demanda de teste não cria branch: trabalha na branch do card. O ID pode repetir o de uma demanda já encerrada; só não pode ser o de uma demanda ainda em andamento.':`Único no produto: número do card no board ou outro identificador. Dá o nome da branch: ${k?.value==='bug'?'hotfix/T_'+id:k?.value==='improvement'?'T_'+id:'hotfix/T_'+id+' (correção) ou T_'+id+' (melhoria)'}.`;};
  r.addEventListener('input',sync);k?.addEventListener('change',sync);sync();
}
// Kind and visual proposal in the request blocks of the detail page and of the card.
function requestKind(d){
  // A demand imported from a card says where it came from; the request is the text copied then.
  const x=d.external,origin=x?`<div class="detail-label">Origem</div><p class="small">${/^https?:\/\//.test(x.url||'')?`<a href="${esc(x.url)}" target="_blank" rel="noopener noreferrer">Card ${esc(x.id)} do Azure DevOps</a>`:`Card ${esc(x.id)} do Azure DevOps`}${x.type?' · '+esc(x.type):''} · ${d.linked_from?'card da demanda de origem; o PR desta demanda também é vinculado a ele':'importado; o pedido é o texto copiado na importação'}</p>${cardLinkState(d)}${cardMoveState(d)}`:'';
  return `<div class="detail-label">Tipo da demanda</div><p class="small">${esc(d.kind==='test'?testKindLabel:demandKinds[d.kind]||'Não informado (demanda anterior ao campo)')}${d.kind==='improvement'?` · Proposta visual: ${d.visual_proposal?'pedida':'não pedida'}`:''}${d.test?` · Branch do card: <span class="mono">${esc(d.test.branch)}</span>`:''}</p>`+origin;
}
// The link of the PR of a demand to the card it came from, written after the PR opens: shown when
// it is pending or failed, with a new attempt for whoever operates demands (decision 37).
function cardLinkState(d){
  const l=d.card_link;
  if(!l)return '';
  if(l.linked_at)return `<p class="small">PR vinculado ao card em ${date(l.linked_at)}: aparece na seção de desenvolvimento do card.</p>`;
  if(!l.error)return `<p class="small muted">Vínculo do PR com o card pendente: sai em alguns segundos.</p>`;
  return `<div class="banner error">O PR está aberto, mas não foi vinculado ao card ${esc(l.card)}: ${esc(sentence(l.error))}${l.next_at?` Nova tentativa automática a partir de ${date(l.next_at)}.`:''}${can('demands.operate')?` <button type="button" class="btn small" data-card-link="${esc(d.id)}">Tentar de novo</button>`:''}</div>`;
}
// The move of the card of a demand in the boards of Azure DevOps (decision 112): where the card went
// at the latest moment the demand reached, or why it did not go, with a new attempt for whoever
// operates demands. The demand never waits for its card.
const cardMoments={analysis:'Análise',development:'Desenvolvimento',testing:'Testes',review:'Homologação',pr_open:'PR aberto',merged:'PR concluído',refused:'Recusada pelo Praxis'};
function cardMoveState(d){
  const m=d.card_move;
  if(!m)return '';
  const where=`a coluna ${m.column} (${cardMoments[m.moment]||m.moment})`;
  if(m.moved_at)return `<p class="small">Card movido para ${esc(where)} em ${date(m.moved_at)}${m.state?`; estado do card: ${esc(m.state)}`:''}.</p>`;
  if(!m.error)return `<p class="small muted">Movimentação do card para ${esc(where)} pendente: sai em alguns segundos.</p>`;
  return `<div class="banner error">O card ${esc(m.card)} não foi movido para ${esc(where)}: ${esc(sentence(m.error))} A demanda segue normalmente.${m.next_at?` Nova tentativa automática a partir de ${date(m.next_at)}.`:''}${can('demands.operate')?` <button type="button" class="btn small" data-card-move="${esc(d.id)}">Tentar de novo</button>`:''}</div>`;
}
document.addEventListener('click',async e=>{
  const b=e.target.closest?.('[data-card-move]');if(!b)return;
  b.disabled=true;
  try{await send('/demands/'+encodeURIComponent(b.dataset.cardMove)+'/card-move',{});toast('Nova tentativa pedida: o card é movido em alguns segundos.')}catch(err){toast(err.message);b.disabled=false}
});
document.addEventListener('click',async e=>{
  const b=e.target.closest?.('[data-card-link]');if(!b)return;
  b.disabled=true;
  try{await send('/demands/'+encodeURIComponent(b.dataset.cardLink)+'/card-link',{});toast('Nova tentativa pedida: o vínculo do PR com o card sai em alguns segundos.')}catch(err){toast(err.message);b.disabled=false}
});
// Versions of the proposal: each analysis that delivered one is a version (v1, v2...), with its
// text and its screens; the demand's proposal is the latest.
function proposalVersions(d,runs){
  const vs=(runs||[]).filter(r=>r.stage==='analysis'&&r.status==='passed'&&r.report?.proposal).sort((a,b)=>Date.parse(a.started_at)-Date.parse(b.started_at)).map(r=>({proposal:r.report.proposal,screens:r.screens||[],run:r.id,at:r.finished_at||r.started_at}));
  if(!vs.length||vs[vs.length-1].run!==d.proposal.run_id)vs.push({proposal:d.proposal,screens:d.proposal.screens||[],run:d.proposal.run_id,at:d.proposal.created_at});
  return vs;
}
// The version shown per demand (index); without a choice, the latest.
const proposalView={};
const shotURL=(run,file)=>'/api/v1/runs/'+encodeURIComponent(run)+'/artifacts/'+encodeURIComponent(file)+'?inline=1';
const returnImageURL=(d,r,img)=>'/api/v1/demands/'+encodeURIComponent(d.id)+'/proposal/returns/'+encodeURIComponent(r.id)+'/'+encodeURIComponent(img.name);
// Screens of a visual proposal: title, what changes, before and after side by side (a new screen
// has only after), the numbered marks tied to the impacts. A click enlarges (openProposalShot).
function screensBlock(v){
  if(!v.screens.length)return '';
  const thumb=(file,label,k,side)=>`<button type="button" class="thumb pv-thumb" data-pshot="${k}:${side}" title="Ampliar"><img loading="lazy" src="${esc(shotURL(v.run,file))}" alt="${esc(label)}"><span>${esc(label)}</span></button>`;
  return `<div class="detail-label">Proposta visual (${v.screens.length} tela${v.screens.length>1?'s':''})</div><div class="pv-screens">${v.screens.map((s,k)=>`<article class="pv-screen"><h4>${k+1}. ${esc(s.title)}</h4><p class="small">${esc(s.description)}</p><div class="pv-pair">${s.before?thumb(s.before,'Antes',k,'before'):'<div class="pv-new">Tela nova: não há antes</div>'}${thumb(s.after,'Depois',k,'after')}</div>${marksList(s,v.proposal.impacts,false)}</article>`).join('')}</div>`;
}
function marksList(s,impacts,full){
  if(!s.marks?.length)return '';
  return `<ol class="pv-marks">${s.marks.map(m=>`<li><span class="pv-n">${esc(m.n)}</span><div>${esc(m.text)}${full&&impacts?.[m.n-1]?`<small>Impacto ${esc(m.n)}: ${esc(impacts[m.n-1])}</small>`:''}</div></li>`).join('')}</ol>`;
}
// Proposal of an improvement: written by the analysis for business people; approved or sent
// back by a human. actions: whether the approve and return buttons are offered. runs: the runs of
// the demand, from which the versions come.
function proposalBlock(d,actions,runs){
  if(!d.proposal)return '';
  const vs=proposalVersions(d,runs),last=vs.length-1;
  let i=proposalView[d.id];if(i==null||i>last)i=last;
  const v=vs[i],p=v.proposal,latest=i===last,cur=d.proposal;
  const list=(items,ordered)=>(items||[]).length?`<${ordered?'ol':'ul'} class="proposal-list">${items.map(x=>`<li>${esc(x)}</li>`).join('')}</${ordered?'ol':'ul'}>`:'<p class="muted small">Nada informado.</p>';
  const situation=!latest?`<div class="banner">Você está vendo a v${i+1}, de ${esc(date(v.at))}. A versão atual é a v${last+1}.</div>`:
    cur.approved_at?`<div class="banner success">Aprovada por ${esc(cur.approved_by)} em ${esc(date(cur.approved_at))}. Faz parte do pedido: o desenvolvimento, o teste e a homologação seguem esta proposta${v.screens.length?', inclusive as telas, que a homologação compara com as telas finais':''}.</div>`:
    // While the contract of the analysis waits (decision 99), the proposal is one of its questions.
    contractWaits(d)?'<div class="banner">A aprovação desta proposta é uma pergunta do contrato da análise, acima: responda lá, junto com as outras.</div>':
    d.status==='awaiting_approval'?'<div class="banner">Leia a proposta. Aprove para o desenvolvimento começar, ou devolva dizendo o que faltou: a análise aprofunda e entrega uma versão completa.</div>':
    '<div class="banner">Proposta devolvida. A análise está preparando uma versão atualizada; abaixo, a versão anterior.</div>';
  const switcher=vs.length>1?`<div class="pv-switch" role="group" aria-label="Versões da proposta">${vs.map((x,k)=>`<button type="button" class="btn small${k===i?' primary':''}" data-pversion="${k}" aria-pressed="${k===i}">v${k+1}</button>`).join('')}<span class="small muted">${esc(date(v.at))}</span></div>`:'';
  const returns=d.proposal_returns||[];
  const returnItem=(r,k)=>`<li><div class="small"><strong>${esc(r.by)}</strong> · ${esc(date(r.at))}${k<vs.length?` · sobre a v${k+1}`:''}${r.visual?' · pediu proposta visual':''}</div><div class="prose">${esc(r.text)}</div>${r.images?.length?`<div class="gallery-grid rimg-thumbs">${r.images.map((img,j)=>`<button type="button" class="thumb" data-rimg="${k}:${j}" title="Ampliar"><img loading="lazy" src="${esc(returnImageURL(d,r,img))}" alt="${esc(img.name)}"><span>${esc(img.name)}</span></button>`).join('')}</div>`:''}</li>`;
  // The user story and the requirements refine the request (decision 38); proposals made before
  // them do not have them.
  const story=userStory(p.user_story);
  return switcher+situation+(latest?cardRefinementState(d):'')+
    `<div class="detail-label">Entendimento do pedido</div><div class="prose">${esc(p.understanding)}</div>`+
    (story?`<div class="detail-label">História do usuário</div><div class="prose">${esc(story)}</div>`:'')+
    `<div class="detail-label">Proposta</div><div class="prose">${esc(p.proposal)}</div>`+
    ((p.requirements||[]).length?`<div class="detail-label">Requisitos</div>${list(p.requirements)}`:'')+
    `<div class="detail-label">Impactos</div>${list(p.impacts,true)}`+
    `<div class="detail-label">Rotinas, telas e relatórios afetados</div>${list(p.affected_routines)}`+
    `<div class="detail-label">Critérios de aceite</div>${list(p.acceptance_criteria)}`+
    screensBlock(v)+
    (returns.length?`<div class="detail-label">Devoluções (${returns.length})</div><ol class="proposal-returns">${returns.map(returnItem).join('')}</ol>`:'')+
    (actions&&latest?`<div class="actions proposal-actions"><button type="button" class="btn primary" data-proposal="approve">${icon('check')}Aprovar proposta</button><button type="button" class="btn" data-proposal="return">${icon('back')}Devolver</button></div>`:actions?`<p class="small muted">Para aprovar ou devolver, volte à versão atual (v${last+1}).</p>`:'');
}
// The user story as one sentence, as the backend writes it in the card (core.UserStory.Text).
function userStory(s){
  if(!s||!s.who?.trim()||!s.what?.trim()||!s.why?.trim())return '';
  const part=(t,lead)=>{t=t.trim();if(t.length>lead.length&&t.slice(0,lead.length).toLowerCase()===lead&&t[lead.length]===' ')t=t.slice(lead.length).trim();return t.replace(/[.,;: ]+$/,'')};
  return `Como ${part(s.who,'como')}, quero ${part(s.what,'quero')}, para ${part(s.why,'para')}.`;
}
// The refinement written to the card of the demand when its proposal is approved (decision 38):
// written, pending, or failed with a new attempt for whoever operates demands.
function cardRefinementState(d){
  const r=d.card_refinement;
  if(!r)return '';
  const pending=[!r.description?.written_at&&'descrição',!r.criteria?.written_at&&'critérios de aceite',!r.tag?.written_at&&'tag '+(r.tag?.name||'')].filter(Boolean);
  if(!pending.length)return `<p class="small">Refinamento escrito no card ${esc(r.card)} do Azure DevOps (história do usuário, requisitos e produtos impactados na descrição; critérios de aceite no campo deles; tag ${esc(r.tag.name)}).</p>`;
  if(d.status==='cancelled')return `<p class="small muted">Demanda cancelada: o refinamento não foi escrito por inteiro no card ${esc(r.card)} (faltou: ${esc(pending.join(', '))}) e não será mais.</p>`;
  if(!r.error)return `<p class="small muted">Refinamento pendente no card ${esc(r.card)} do Azure DevOps (${esc(pending.join(', '))}): sai em alguns segundos, enquanto a escrita no Azure DevOps estiver ligada no produto.</p>`;
  return `<div class="banner error">O refinamento não foi escrito no card ${esc(r.card)} (falta: ${esc(pending.join(', '))}): ${esc(sentence(r.error))}${r.next_at?` Nova tentativa automática a partir de ${date(r.next_at)}.`:''}${can('demands.operate')?` <button type="button" class="btn small" data-card-refinement="${esc(d.id)}">Tentar de novo</button>`:''}</div>`;
}
document.addEventListener('click',async e=>{
  const b=e.target.closest?.('[data-card-refinement]');if(!b)return;
  b.disabled=true;
  try{await send('/demands/'+encodeURIComponent(b.dataset.cardRefinement)+'/card-refinement',{});toast('Nova tentativa pedida: o refinamento sai para o card em alguns segundos.')}catch(err){toast(err.message);b.disabled=false}
});
const proposalPill=d=>d.proposal?.approved_at?'APROVADA':contractWaits(d)?'NO CONTRATO':d.status==='awaiting_approval'?'AGUARDANDO APROVAÇÃO':'EM REVISÃO';
// The buttons of the proposal lead to its decision (demandAction); the versions, the screens and the
// images of the returns open in place. done redraws the view.
function bindProposal(root,d,done,runs){
  if(!root||!d.proposal)return;
  $$('[data-proposal]',root).forEach(b=>b.onclick=()=>demandAction(b.dataset.proposal==='approve'?'approve_proposal':'return_proposal',d,runs,{button:b}));
  const vs=proposalVersions(d,runs),shown=()=>vs[Math.min(proposalView[d.id]??vs.length-1,vs.length-1)];
  $$('[data-pversion]',root).forEach(b=>b.onclick=()=>{const k=Number(b.dataset.pversion);proposalView[d.id]=k===vs.length-1?null:k;done();});
  $$('[data-pshot]',root).forEach(b=>b.onclick=()=>{const [k,side]=b.dataset.pshot.split(':');openProposalShot(shown(),Number(k),side,vs.indexOf(shown())+1);});
  bindReturnImages(root,d);
}
// The images of a return of the proposal open in the gallery, on the one clicked.
function bindReturnImages(root,d){
  if(!root)return;
  $$('[data-rimg]',root).forEach(b=>b.onclick=()=>{const [k,j]=b.dataset.rimg.split(':').map(Number),r=(d.proposal_returns||[])[k];if(!r)return;
    const images=r.images.map(img=>({name:img.name,url:returnImageURL(d,r,img)}));openGallery(`Devolução ${k+1} · ${r.by}`,images);setTimeout(()=>$(`[data-shot="${j}"]`,modal)?.click(),0);});
}
// One screen of a visual proposal, enlarged: before or after, the marks over the after image (placed
// by script: the CSP forbids style attributes) and the list tied to the impacts.
function openProposalShot(v,index,side,number){
  let cur=index,face=side;
  modal.className='';modal.innerHTML=`<div class="modal-head"><div><h2 id="modal-title">Proposta visual · v${esc(number)}</h2><p id="pv-sub"></p></div><button type="button" class="icon-btn" data-dismiss aria-label="Fechar">${icon('close')}</button></div><div class="modal-body gallery-body" id="pv-body"></div><div class="modal-foot" id="pv-foot"></div>`;
  $$('[data-dismiss]',modal).forEach(b=>b.onclick=()=>modal.close());
  const body=$('#pv-body'),foot=$('#pv-foot'),sub=$('#pv-sub');
  const draw=()=>{
    const s=v.screens[cur];if(face==='before'&&!s.before)face='after';
    const after=face==='after',pins=after?(s.marks||[]).filter(m=>m.x!=null&&m.y!=null):[];
    sub.textContent=`Tela ${cur+1} de ${v.screens.length} · ${s.title} · ${after?'Depois':'Antes'}`;
    body.innerHTML=`<div class="pv-view"><figure class="shot"><div class="pv-stage"><img src="${esc(shotURL(v.run,after?s.after:s.before))}" alt="${esc(s.title+(after?' (depois)':' (antes)'))}">${pins.map(m=>`<span class="pv-pin" data-x="${esc(m.x)}" data-y="${esc(m.y)}" title="${esc(m.text)}">${esc(m.n)}</span>`).join('')}</div><figcaption>${esc(s.description)}${!after&&s.marks?.length?' · as marcações aparecem na imagem Depois':''}</figcaption></figure>${marksList(s,v.proposal.impacts,true)}</div>`;
    $$('.pv-pin',body).forEach(p=>{p.style.left=p.dataset.x+'%';p.style.top=p.dataset.y+'%';});
    foot.innerHTML=(s.before?`<span class="gallery-nav"><button class="btn${after?'':' primary'}" type="button" data-face="before">Antes</button><button class="btn${after?' primary':''}" type="button" data-face="after">Depois</button></span>`:'<span class="gallery-nav small muted">Tela nova</span>')+(v.screens.length>1?`<button class="btn" type="button" data-step="-1">Tela anterior</button><button class="btn" type="button" data-step="1">Próxima tela</button>`:'')+'<button class="btn" type="button" data-dismiss>Fechar</button>';
    $$('[data-face]',foot).forEach(b=>b.onclick=()=>{face=b.dataset.face;draw();});
    $$('[data-step]',foot).forEach(b=>b.onclick=()=>{cur=(cur+Number(b.dataset.step)+v.screens.length)%v.screens.length;draw();});
    $$('[data-dismiss]',foot).forEach(b=>b.onclick=()=>modal.close());
  };
  draw();if(!modal.open)modal.showModal();
}
// Limits of the images of a return (GET /limits); the server checks them again.
let returnLimitsCache=null;
async function loadReturnLimits(){if(!returnLimitsCache){try{returnLimitsCache=(await request('/limits')).return_images}catch{}}return returnLimitsCache||{max_files:6,max_file:5<<20,max_total:20<<20,text:'até 6 imagens PNG, JPG, WebP ou GIF'};}
const returnImageTypes={'image/png':'.png','image/jpeg':'.jpg','image/webp':'.webp','image/gif':'.gif'};
// The latest proposal, whole, as the evidence of its decision.
function proposalEvidence(d,v,count){
  const p=v.proposal,story=userStory(p.user_story),returns=d.proposal_returns||[];
  const item=(r,k)=>`<li><p class="px-muted">${esc(r.by)} · ${esc(date(r.at))}${k<count?` · sobre a v${k+1}`:''}${r.visual?' · pediu proposta visual':''}</p><p class="px-prose">${esc(r.text)}</p>${r.images?.length?`<div class="gallery-grid rimg-thumbs">${r.images.map((img,j)=>`<button type="button" class="thumb" data-rimg="${k}:${j}" title="Abrir em outra aba"><img loading="lazy" src="${esc(returnImageURL(d,r,img))}" alt="${esc(img.name)}"><span>${esc(img.name)}</span></button>`).join('')}</div>`:''}</li>`;
  return (count>1?`<p class="px-overline">Versão atual: v${count}, de ${esc(date(v.at))}</p>`:'')+
    pxGroup('Entendimento do pedido',pxText(p.understanding))+(story?pxGroup('História do usuário',pxText(story)):'')+pxGroup('Proposta',pxText(p.proposal))+
    ((p.requirements||[]).length?pxGroup('Requisitos',pxList(p.requirements)):'')+pxGroup('Impactos',pxList(p.impacts,true))+
    pxGroup('Rotinas, telas e relatórios afetados',pxList(p.affected_routines))+pxGroup('Critérios de aceite',pxList(p.acceptance_criteria))+
    screensBlock(v)+(returns.length?pxGroup(`Devoluções (${returns.length})`,`<ol class="px-list">${returns.map(item).join('')}</ol>`):'');
}
// Approve or return the proposal of an improvement (pick: the option the person clicked). Approving
// also decides the problems older than the demand that the analysis declared. The screens and the
// images of the returns open in another tab: a dialog over the decision would lose it.
function proposalDecision(d,runs,pick){
  const vs=proposalVersions(d,runs),v=vs[vs.length-1],pre=preUndecided(d),n=pre.length,path='/demands/'+encodeURIComponent(d.id)+'/proposal/';
  const images=[],previews=new Map();
  return {d,verb:'Aprovar ou devolver a proposta',evidence:proposalEvidence(d,v,vs.length),
    choice:pxChoices('choice-q','O que fazer com a proposta',
      pxOption('choice','approve','Aprovar proposta',`A demanda segue para o desenvolvimento e a proposta passa a fazer parte do pedido, também para o teste e a homologação${v.screens.length?', inclusive as telas, que a homologação compara com as telas finais':''}.`,pick==='approve'?'checked':'')+
      pxOption('choice','return','Devolver com orientação','A análise volta a trabalhar na proposta, de preferência com o mesmo analista, sem contar ciclo de desenvolvimento.',pick==='return'?'checked':''))+
      `<fieldset class="px-when" data-when="approve">${n?`<p class="px-overline">Antes, decida ${n>1?`os ${n} problemas anteriores`:'o problema anterior'} à demanda que a análise encontrou</p>`+pre.map((it,k)=>preCard(d,it,k,n)).join(''):''}</fieldset>`+
      `<fieldset class="px-when" data-when="return">`+
        pxField('O que faltou na proposta?',id=>`<textarea class="px-textarea" id="${id}" name="text" required maxlength="10000" placeholder="Ex.: Não considerou o relatório de comissões, que usa o mesmo cálculo. Detalhe o impacto na integração com o financeiro."></textarea>`)+
        `<div class="px-field"><span class="px-field__label">Prints <span class="px-muted">(opcional)</span></span><div class="rimg-drop" data-rimg-drop tabindex="0">${icon('image')}<div>Cole um print com <strong>Ctrl+V</strong> (aqui ou no texto), arraste imagens ou <button type="button" class="px-btn px-btn--sm" data-rimg-pick>escolha arquivos</button><small data-rlimits></small></div></div><div class="rimg-list" data-rimg-list></div></div>`+
        (d.visual_proposal?'':'<label class="px-option"><input type="checkbox" name="visual_proposal"><span><span class="px-option__label">Pedir proposta visual na próxima rodada</span><span class="px-option__then">Telas reais do produto; consome mais tokens.</span></span></label>')+
        '<p class="px-field__hint">O analista recebe a proposta anterior e todas as devoluções, com os prints, responde a cada ponto e entrega a proposta completa atualizada.</p></fieldset>',
    button:c=>c==='return'?'Devolver para a análise':'Aprovar proposta',
    ready:(f,c)=>c==='return'||preLeft(f,n)===0,left:n?f=>preLeft(f,n):null,
    note:(f,c)=>c==='return'?'Depois de confirmar: a proposta volta para a análise, que entrega uma versão completa atualizada.':
      preLeft(f,n)?`Falta decidir ${preLeft(f,n)} de ${n} ${n>1?'problemas anteriores':'problema anterior'} à demanda.`:'Depois de confirmar: a demanda segue para o desenvolvimento.'+linkWait(d),
    save:async fd=>{
      if(fd.get('choice')!=='return'){await send(path+'approve',n?{preexisting:preRead(d,fd)}:{});toast('Proposta aprovada. A demanda segue para o desenvolvimento.');return;}
      const value={text:fd.get('text'),visual_proposal:fd.has('visual_proposal')};
      if(images.length){const body=new FormData();body.append('text',value.text);body.append('visual_proposal',String(value.visual_proposal));images.forEach(f=>body.append('images',f,f.name));await upload(path+'return',body);}
      else await send(path+'return',value);
      toast('Proposta devolvida para a análise.');
    },
    bind:form=>{
  $$('[data-pshot]',form).forEach(b=>b.onclick=()=>{const [k,side]=b.dataset.pshot.split(':'),s=v.screens[Number(k)];window.open(shotURL(v.run,side==='before'?s.before:s.after),'_blank','noopener');});
  $$('[data-rimg]',form).forEach(b=>b.onclick=()=>{const [k,j]=b.dataset.rimg.split(':').map(Number),r=(d.proposal_returns||[])[k];if(r)window.open(returnImageURL(d,r,r.images[j]),'_blank','noopener');});
  const list=$('[data-rimg-list]',form),drop=$('[data-rimg-drop]',form),err=$('[data-decision-error]',form);
  loadReturnLimits().then(l=>{const el=$('[data-rlimits]',form);if(el)el.textContent='Limite: '+l.text+'.';});
  const draw=()=>{
    list.innerHTML=images.map((f,i)=>`<figure class="rimg"><img alt="${esc(f.name)}" data-preview="${i}"><figcaption>${esc(f.name)} · ${esc(fileSize(f.size))}</figcaption><button type="button" class="px-btn px-btn--quiet px-btn--sm" data-rm="${i}">Remover</button></figure>`).join('');
    $$('[data-preview]',list).forEach(img=>{img.src=previews.get(images[Number(img.dataset.preview)])||'';});
    $$('[data-rm]',list).forEach(b=>b.onclick=()=>{images.splice(Number(b.dataset.rm),1);draw();});
  };
  const add=async files=>{
    const l=await loadReturnLimits();err.textContent='';
    for(let f of files){
      const ext=returnImageTypes[f.type];
      if(!ext){err.textContent=`"${f.name}" não é uma imagem PNG, JPG, WebP ou GIF.`;continue;}
      if(images.length>=l.max_files){err.textContent=`Envie no máximo ${l.max_files} imagens.`;break;}
      if(f.size>l.max_file){err.textContent=`"${f.name}" excede ${fileSize(l.max_file)}.`;continue;}
      if(images.reduce((n,x)=>n+x.size,0)+f.size>l.max_total){err.textContent=`As imagens passariam de ${fileSize(l.max_total)} no total.`;break;}
      // A pasted screenshot arrives as "image.png": give it a readable name.
      if(!f.name||/^image\.\w+$/i.test(f.name))f=new File([f],`print-${images.length+1}${ext}`,{type:f.type});
      images.push(f);
      // data: URLs (the CSP allows data: images, not blob:).
      previews.set(f,await new Promise(res=>{const r=new FileReader();r.onload=()=>res(r.result);r.onerror=()=>res('');r.readAsDataURL(f);}));
    }
    draw();
  };
  // A screenshot pastes as an image only. Text copied from a spreadsheet may carry a picture of
  // itself too: in the text box, text wins. Prints belong to the return only.
  form.addEventListener('paste',e=>{
    if($('[data-when=return]',form).disabled)return;
    const files=[...(e.clipboardData?.files||[])].filter(f=>f.type.startsWith('image/'));if(!files.length)return;
    if([...(e.clipboardData.types||[])].includes('text/plain')&&e.target.closest?.('textarea,input'))return;
    e.preventDefault();add(files);
  });
  drop.ondragover=e=>{e.preventDefault();drop.classList.add('over');};
  drop.ondragleave=()=>drop.classList.remove('over');
  drop.ondrop=e=>{e.preventDefault();drop.classList.remove('over');add([...(e.dataTransfer?.files||[])]);};
  $('[data-rimg-pick]',form).onclick=()=>{const input=document.createElement('input');input.type='file';input.multiple=true;input.accept='image/png,image/jpeg,image/webp,image/gif';input.onchange=()=>add([...input.files]);input.click();};
  }};
}
// Business rule of a bug: the declaration that blocked it (analysis or review), the developer's
// flag and the human decisions. actions: whether the accept and convert buttons are offered.
const ruleAnswers={no:'Não muda',yes:'Muda',uncertain:'Dúvida'};
const ruleFields=r=>`<div class="detail-label">Muda regra de negócio?</div><p class="small"><strong>${esc(ruleAnswers[r.changes]||r.changes)}</strong></p><div class="detail-label">Regra atual</div><div class="prose">${esc(r.current_rule)}</div><div class="detail-label">De onde vem</div><div class="prose">${esc(r.source)}</div><div class="detail-label">O que muda</div><div class="prose">${esc(r.change)}</div>`;
const hasRule=d=>!!(d.rule_block||d.rule_flag||d.rule_decisions?.length);
// The business rule declaration of one run (analysis, development flag or review of a bug).
const ruleDetails=r=>{const b=r.report?.business_rule;return b?`<details><summary>Regra de negócio: ${esc(ruleAnswers[b.changes]||b.changes)}</summary>${ruleFields(b)}</details>`:''};
function ruleBlock(d,actions){
  if(!hasRule(d))return '';
  const b=d.rule_block,decisions=d.rule_decisions||[];
  const situation=d.status==='rule_blocked'&&b?`<div class="banner">Bloqueada na ${esc(stageNames[b.stage]||b.stage)}: ${b.stage==='review'?'a homologação concluiu que as alterações mudam regra de negócio além de uma correção':'a análise concluiu que a correção muda regra de negócio ou tem dúvida'}. Aceite a proposta para seguir como correção, converta em melhoria ou cancele.</div>`:'';
  const decision=r=>`<li><div class="small"><strong>${r.action==='accepted'?'Aceita':'Convertida em melhoria'} por ${esc(r.by)}</strong> · ${esc(date(r.at))} · bloqueio na ${esc(stageNames[r.stage]||r.stage)}${r.action==='converted'&&r.stage==='review'?(r.keep?' · alterações mantidas':' · recomeçou do zero'):''}</div><div class="small">${esc(ruleAnswers[r.rule?.changes]||'')}: ${esc(r.rule?.change)}</div>${r.text?`<div class="prose">${esc(r.text)}</div>`:''}</li>`;
  return situation+
    (b?`<h4 class="rule-title">Declaração que bloqueou</h4>${ruleFields(b)}`:'')+
    (d.rule_flag?`<h4 class="rule-title">Bandeira do desenvolvimento</h4><p class="muted small">O desenvolvedor sinalizou que a correção mexeu em regra de negócio. A homologação confere contra o diff.</p>${ruleFields(d.rule_flag)}`:'')+
    (decisions.length?`<div class="detail-label">Decisões humanas (${decisions.length})</div><ol class="proposal-returns">${decisions.map(decision).join('')}</ol>`:'')+
    (actions?`<div class="actions proposal-actions"><button type="button" class="btn primary" data-rule="accept">${icon('check')}Aceitar proposta</button><button type="button" class="btn" data-rule="convert">${icon('back')}Converter em melhoria</button></div>`:'');
}
const rulePill=d=>d.status==='rule_blocked'?'BLOQUEADA':d.rule_decisions?.length?'DECIDIDA':'SINALIZADA';
function bindRule(root,d,runs){
  if(!root)return;
  $$('[data-rule]',root).forEach(b=>b.onclick=()=>demandAction(b.dataset.rule+'_rule',d,runs,{button:b}));
}
// Preexisting problems (decision 35): what the analysis found that is older than the demand and
// makes a mandatory check fail or gets in the way of the request, with the human decision on each
// one: ignore (handled outside the platform; its checks are waived in this demand) or resolve
// (its fix becomes part of the request). An improvement decides with the approval of the
// proposal, a blocked bug with the acceptance of the rule, any other bug in a stop of its own.
const hasPre=d=>!!d.preexisting?.items?.length;
// Who declared the problems waiting and where the demand goes once they are decided: a stage
// after the analysis goes on when all are ignored and back to development when one is resolved.
const preStageNames={development:'O desenvolvimento',testing:'O teste',review:'A homologação'};
const preWho=d=>preStageNames[d.preexisting?.stage]||'A análise';
const preNext=d=>preStageNames[d.preexisting?.stage]?'Ignorados todos, a demanda segue '+(d.stage==='testing'?'para o teste':d.stage==='review'?'para a homologação':'no desenvolvimento')+'; com algum a resolver, volta ao desenvolvimento (novo ciclo).':'A demanda segue para o desenvolvimento.';
const preUndecided=d=>(d.preexisting?.items||[]).filter(x=>!x.decision);
const preNames={ignore:'Ignorar e focar no objetivo (tratado fora do Praxis)',resolve:'Resolver nesta demanda (entra no escopo)'};
const preFields=it=>`<div class="prose">${esc(it.problem)}</div>`+(it.where?`<div class="small"><strong>Onde:</strong> ${esc(it.where)}</div>`:'')+`<div class="small"><strong>O que impede:</strong> ${esc(it.impact)}</div>`+(it.checks?.length?`<div class="small"><strong>Faz falhar:</strong> ${it.checks.map(esc).join(', ')}</div>`:'')+(it.cases?.length?`<div class="small"><strong>Casos afetados:</strong> ${it.cases.map(esc).join('; ')}</div>`:'')+(it.reproduce?`<details><summary>Como reproduzir</summary><div class="prose">${esc(it.reproduce)}</div></details>`:'');
function preBlock(d,actions){
  if(!hasPre(d))return '';
  const items=d.preexisting.items,pending=preUndecided(d).length;
  const situation=!pending?'':d.status==='preexisting_pending'?`<div class="banner">${preWho(d)} encontrou problema anterior à demanda que impede a entrega. Decida cada um: ignorar e focar no objetivo (tratado fora do Praxis) ou resolver nesta demanda. ${preNext(d)}</div>`:
    d.status==='awaiting_approval'?'<div class="banner">Cada problema é decidido ao aprovar a proposta.</div>':d.status==='rule_blocked'?'<div class="banner">Cada problema é decidido ao aceitar a mudança de regra.</div>':'';
  const item=(it,k)=>`<li>${preFields(it)}${preProof(d,k)}${it.decision?`<div class="small"><strong>${esc(preNames[it.decision]||it.decision)}</strong> · ${esc(it.by)} · ${esc(date(it.at))}</div>${it.text?`<div class="prose">${esc(it.text)}</div>`:''}`:'<div class="small muted">Aguardando decisão.</div>'}</li>`;
  return situation+`<ol class="proposal-returns">${items.map(item).join('')}</ol>`+
    (actions?`<div class="actions proposal-actions"><button type="button" class="btn primary" data-pre="decide">${icon('check')}Decidir</button></div>`:'');
}
// The proof at the target commit of the problem k (phase 2 of the coordinator; api/policy.go,
// proofsOf): its result in words, the runs folded, and "Provar no destino" while it may be proven,
// for who conducts demands. Only the page of the demand has it.
const proofTags={queued:'Prova na fila',running:'Provando',proven:'Provado',not_proven:'Não provado',unstable:'Instável',inconclusive:'Inconclusivo',unavailable:'Sem prova possível'};
function preProof(d,k){
  const p=state.detail?.demand.id===d.id?state.detail.proofs?.[k]:null;if(!p)return '';
  const head=p.status?`<div class="small pre-proof" data-proof="${esc(p.status)}"><span class="px-tag${p.status==='proven'&&!p.needs_validation?' px-tag--strong':''}">${esc(p.needs_validation?'Precisa de nova validação':proofTags[p.status]||p.status)}</span> ${esc(p.text)}</div>`+
    (p.results?.length?`<details><summary>As execuções da prova</summary>${p.results.map(r=>`<div class="case-results"><p>Execução ${esc(r.attempt)}, ${esc(r.check)}: ${esc(r.detail)}</p>${r.run_id&&r.duration_ms!=null?`<p class="px-muted">Duração da verificação: ${esc(caseDuration(r))}${r.timed_out?' · tempo esgotado':''}</p>`:''}${caseResultsHTML(r.case_results,r.run_id)}${r.evidence_truncated?'<p class="px-muted">Esta lista mostra apenas parte das evidências; os demais arquivos permanecem na execução.</p>':''}${caseEvidenceHTML(r.evidence,r.run_id)}</div>`).join('')}</details>`:p.runs?.length?`<details><summary>As execuções da prova</summary><ul class="px-list">${p.runs.map(r=>`<li>${esc(r)}</li>`).join('')}</ul></details>`:''):'';
  const btn=p.provable&&can('demands.operate')?`<div class="actions pre-prove"><button type="button" class="btn small" data-prove="${k+1}">${icon('shield')}${p.status?'Provar de novo no destino':'Provar no destino'}</button><span class="small muted">Roda a verificação que falhou duas vezes no commit de destino, sem a demanda.</span></div>`:'';
  return head+(p.why&&!p.status?`<div class="small muted">${esc(p.why)}</div>`:'')+btn;
}
const prePill=d=>preUndecided(d).length?'AGUARDANDO DECISÃO':'DECIDIDOS';
function bindPre(root,d,runs){
  if(!root)return;
  bindCaseEvidence(root);
  $$('[data-pre]',root).forEach(b=>b.onclick=()=>demandAction('decide_preexisting',d,runs,{button:b}));
  $$('[data-prove]',root).forEach(b=>b.onclick=async()=>{
    b.disabled=true;
    try{const r=await send('/demands/'+encodeURIComponent(d.id)+'/preexisting/prove',{n:Number(b.dataset.prove)});toast(r.message);await refresh();}catch(err){toast(err.message)}finally{b.disabled=false}
  });
}
// One choice per undecided problem, named pre0, pre1... in the order shown: the server receives
// them in that order.
const preRead=(d,fd)=>preUndecided(d).map((_,k)=>fd.get('pre'+k));
const preLeft=(form,n)=>Array.from({length:n},(_,k)=>k).filter(k=>!$(`input[name=pre${k}]:checked`,form)).length;
const preLater=d=>!!preStageNames[d.preexisting?.stage];
const preFound={analysis:'pela análise',development:'pelo desenvolvimento',testing:'pelo teste',review:'pela homologação'};
// A demand whose linked demand was created waits for its PR before development.
const linkWait=d=>d.link?.decision?.action==='created'&&!d.link.commit?' O desenvolvimento só começa quando a demanda ligada tiver PR aberto.':'';
// What each choice does (engine.DecidePreexisting and core.WaivedChecks): ignoring waives the
// checks the problem makes fail; resolving puts its fix in the request and, after the analysis,
// sends the demand back to development as a new cycle, unless that cycle is past the limit.
function preThen(d,it,v){
  const c=it.checks||[],max=d.product.max_iterations,many=c.length>1;
  if(v==='ignore')return 'Tratado fora do Praxis: a demanda não corrige o problema. '+(c.length?`Para ${c.join(', ')}, exige decisão delimitada vigente com evidência canônica. Somente o alcance confirmado pode ser dispensado; outras falhas e interrupções continuam barrando. Delimite a decisão no bloco de falhas observadas desta demanda.`:'Nenhuma verificação é dispensada.');
  return 'A correção entra no pedido, também para o teste e a homologação. Continua pendente até evidência de resolução; escolher resolver não comprova recuperação.'+(!preLater(d)?'':d.iteration<max?` Volta ao desenvolvimento e gasta o ciclo ${d.iteration+1} de ${max}.`:` Como o ciclo ${d.iteration} de ${max} é o último, a demanda para no limite de ciclos e espera um humano.`);
}
function preGo(d,resolve){
  const max=d.product.max_iterations;
  if(!preLater(d))return 'a demanda segue para o desenvolvimento.'+linkWait(d);
  if(resolve)return d.iteration<max?`a demanda volta ao desenvolvimento e gasta o ciclo ${d.iteration+1} de ${max}.`:`a demanda para no limite de ciclos (ciclo ${d.iteration} de ${max}) e espera um humano.`;
  return 'a demanda segue '+(d.stage==='testing'?'para o teste':d.stage==='review'?'para a homologação':'no desenvolvimento')+'.';
}
// One problem, whole: the first sentence as its title and the rest after it, nothing cut.
function preParts(it){
  const s=String(it.problem||'').trim(),m=/^[^\n]*?[.!?](?=\s)/.exec(s);
  const [title,rest]=m?[m[0],s.slice(m[0].length).trim()]:[s,''];
  return {title:esc(title),body:(rest?pxText(rest):'')+`<dl class="px-facts">${it.where?`<dt>Onde</dt><dd>${esc(it.where)}</dd>`:''}<dt>O que impede</dt><dd>${esc(it.impact)}</dd>${it.checks?.length?`<dt>Faz falhar</dt><dd class="px-row">${it.checks.map(c=>`<span class="px-tag">${esc(c)}</span>`).join('')}</dd>`:''}${it.cases?.length?`<dt>Casos afetados</dt><dd>${it.cases.map(esc).join('; ')}</dd>`:''}</dl>`+
    (it.reproduce?`<details class="px-more"><summary>${icon('chev')}Como reproduzir</summary><pre class="px-log">${esc(it.reproduce)}</pre></details>`:'')};
}
const prePair=(d,it,k,n)=>pxChoices('pre-q'+k,n>1?`O que fazer com o problema ${k+1}`:'O que fazer com este problema',['ignore','resolve'].map(v=>pxOption('pre'+k,v,v==='ignore'?'Ignorar e focar no objetivo':'Resolver nesta demanda',esc(preThen(d,it,v)),'required')).join(''));
// A problem and its pair of options in one block: stacked in the dialog of the problems, or in the
// column of the choice when it is decided with the proposal or the rule.
function preCard(d,it,k,n,split){
  const p=preParts(it);
  return `<section class="px-decision" aria-labelledby="pre-t${k}"><header class="px-decision__head"><span class="px-decision__n" aria-hidden="true">${k+1}</span><h3 class="px-decision__title" id="pre-t${k}">${p.title}</h3>${n>1?`<span class="px-tag">Problema ${k+1} de ${n}</span>`:''}</header>`+
    (split?`<div class="px-decision__body"><div class="px-decision__evidence px-stack">${p.body}</div><div class="px-decision__choice">${prePair(d,it,k,n)}</div></div>`:`<div class="px-decision__choice">${p.body}${prePair(d,it,k,n)}</div>`)+'</section>';
}
const preObservation=()=>pxField('Observação',id=>`<textarea class="px-textarea" id="${id}" name="text" maxlength="10000" placeholder="Ex.: O ProdutoIT será corrigido no card 1890."></textarea>`,'Fica no histórico e no texto do PR/MR, com a decisão.',true);
// Problems older than the demand, decided on their own: one problem beside its options; several
// stacked, numbered, each with its pair, and the footer counts what is left.
function preDecision(d,runs){
  const items=preUndecided(d),n=items.length;if(!n)return null;
  const found=`${n>1?`${n} problemas achados`:'Problema 1 de 1 · achado'} ${preFound[d.preexisting.stage]||'pela análise'}`;
  const one=n===1&&preParts(items[0]);
  return {d,verb:`Decidir ${n} problema${n>1?'s':''} preexistente${n>1?'s':''}`,
    ...(one?{evidence:`<p class="px-overline">${found}</p><h3 class="px-decision__title">${one.title}</h3>${one.body}`,choice:prePair(d,items[0],0,1)+preObservation()}:
      {body:`<div class="px-stack"><p class="px-overline">${found}</p>${items.map((it,k)=>preCard(d,it,k,n,true)).join('')}${preObservation()}</div>`}),
    ready:f=>preLeft(f,n)===0,left:f=>preLeft(f,n),
    note:f=>{const left=preLeft(f,n);return left?(n>1?`Falta decidir ${left} de ${n} problemas.`:'Escolha o que fazer com o problema.'):'Depois de confirmar: '+preGo(d,items.some((_,k)=>$(`input[name=pre${k}]:checked`,f).value==='resolve'));},
    save:async fd=>{await send('/demands/'+encodeURIComponent(d.id)+'/preexisting'+chatQuery(d),{preexisting:preRead(d,fd),text:fd.get('text')});toast('Decisão registrada.');}};
}
// Criteria the platform cannot verify (core/unverifiable.go): what a stage declared it has no way to
// prove here (a peripheral, a device, a certificate, an external system, production data), with the
// decision on each one: accept (the demand goes on and its PR/MR is marked for a human check) or
// insist (the stage proves it another way, with the guidance). The server checks each again.
const humanCheckMark='Finalizado, precisa de conferência e testes humanos';
const unvNeeds={physical_peripheral:'periférico físico (impressora, balança, leitor)',device:'aparelho (celular, coletor)',certificate_or_credential:'certificado ou credencial que a plataforma não tem',external_system:'sistema externo indisponível no ambiente de teste',production_data:'dado que só existe em produção'};
const unvNames={accept:'Aceito sem verificação nesta plataforma',insist:'Insistir: comprovar por outro caminho'};
const hasUnv=d=>!!d.unverifiable?.items?.length;
const unvUndecided=d=>(d.unverifiable?.items||[]).filter(x=>!x.decision);
const unvAccepted=d=>(d.unverifiable?.items||[]).filter(x=>x.decision==='accept');
const unvWho=d=>preStageNames[d.unverifiable?.stage]||'Uma etapa';
const unvPill=d=>unvUndecided(d).length?(contractWaits(d)?'NO CONTRATO':'AGUARDANDO DECISÃO'):d.human_check?'CONFERÊNCIA HUMANA':'DECIDIDOS';
const unvFields=it=>`<dl class="px-facts"><dt>Falta</dt><dd>${esc(unvNeeds[it.needs]||it.needs)}</dd><dt>O que foi tentado</dt><dd>${esc(it.tried)}</dd><dt>O que foi comprovado</dt><dd>${esc(it.proven||'Nada pôde ser comprovado sem o que falta.')}</dd></dl>`;
function unvBlock(d,actions){
  if(!hasUnv(d))return '';
  const pending=unvUndecided(d).length;
  const inContract=pending&&contractWaits(d);
  const banner=inContract?'<div class="banner">Cada critério abaixo é uma pergunta do contrato da análise, acima: responda lá, junto com as outras.</div>':
    pending&&d.status==='unverifiable_pending'?`<div class="banner">${esc(unvWho(d))} declarou critério de aceite que a plataforma não tem como verificar. Decida cada um: aceitar (a demanda segue e o PR/MR sai marcado para conferência humana) ou insistir (a etapa comprova por outro caminho, com a sua orientação). Nos dois casos a demanda volta para a etapa que declarou.</div>`:
    d.human_check?`<div class="banner">${esc(humanCheckMark)}: quem tem o que falta confere cada critério aceito antes do merge.</div>`:'';
  const item=it=>`<li><div class="prose"><strong>${esc(it.criterion)}</strong></div>${unvFields(it)}${it.decision?`<div class="small"><strong>${esc(unvNames[it.decision]||it.decision)}</strong> · ${esc(it.by)} · ${esc(date(it.at))}</div>${it.text?`<div class="prose">${esc(it.text)}</div>`:''}`:`<div class="small muted">${inContract?'Aguardando a resposta do contrato.':'Aguardando decisão.'}</div>`}</li>`;
  return banner+`<ol class="proposal-returns">${d.unverifiable.items.map(item).join('')}</ol>`+
    (actions?`<div class="actions proposal-actions"><button type="button" class="btn primary" data-unv="decide">${icon('check')}Decidir</button></div>`:'');
}
function bindUnv(root,d,runs){
  if(!root)return;
  $$('[data-unv]',root).forEach(b=>b.onclick=()=>demandAction('decide_unverifiable',d,runs,{button:b}));
}
// One choice per pending criterion, named unv0, unv1... in the order shown: the server receives them
// in that order. Insisting asks for the guidance.
const unvRead=(d,fd)=>unvUndecided(d).map((_,k)=>fd.get('unv'+k));
const unvLeft=(form,n)=>Array.from({length:n},(_,k)=>k).filter(k=>!$(`input[name=unv${k}]:checked`,form)).length;
const unvInsists=(form,n)=>Array.from({length:n},(_,k)=>k).some(k=>$(`input[name=unv${k}]:checked`,form)?.value==='insist');
const unvPair=(it,k,n)=>pxChoices('unv-q'+k,n>1?`O que fazer com o critério ${k+1}`:'O que fazer com este critério',[
  pxOption('unv'+k,'accept','Aceitar sem verificar aqui','A demanda segue; o PR/MR sai em rascunho, marcado para conferência humana, e quem tem '+esc((unvNeeds[it.needs]||'o que falta').split(' (')[0])+' confere antes do merge.','required'),
  pxOption('unv'+k,'insist','Insistir: comprovar por outro caminho','A etapa roda de novo com a sua orientação (simulador, teste unitário da rotina, um dublê).','required')].join(''));
const unvCard=(it,k,n)=>`<section class="px-decision" aria-labelledby="unv-t${k}"><header class="px-decision__head"><span class="px-decision__n" aria-hidden="true">${k+1}</span><h3 class="px-decision__title" id="unv-t${k}">${esc(it.criterion)}</h3>${n>1?`<span class="px-tag">Critério ${k+1} de ${n}</span>`:''}</header>`+
  `<div class="px-decision__body"><div class="px-decision__evidence px-stack">${unvFields(it)}</div><div class="px-decision__choice">${unvPair(it,k,n)}</div></div></section>`;
const unvGuidance=()=>pxField('Orientação',id=>`<textarea class="px-textarea" id="${id}" name="text" maxlength="10000" placeholder="Ex.: Use o simulador da balança que está em tools/balanca-fake e teste a rotina de leitura."></textarea>`,'Obrigatória ao insistir: o caminho que a etapa deve tentar. Fica no histórico.',true);
function unvDecision(d,runs){
  const items=unvUndecided(d),n=items.length;if(!n)return null;
  const go=`a demanda volta para ${stageThe[d.unverifiable?.stage]||'a etapa que declarou'}.`;
  return {d,verb:`Decidir ${count(n,'critério não verificável','critérios não verificáveis')}`,
    body:`<div class="px-stack"><p class="px-overline">${esc(unvWho(d))} não tem como verificar ${n>1?'estes critérios':'este critério'} nesta plataforma</p>${items.map((it,k)=>unvCard(it,k,n)).join('')}${unvGuidance()}</div>`,
    ready:f=>unvLeft(f,n)===0&&(!unvInsists(f,n)||!!String($('[name=text]',f)?.value||'').trim()),left:f=>unvLeft(f,n),
    note:f=>{const left=unvLeft(f,n);if(left)return n>1?`Falta decidir ${left} de ${n} critérios.`:'Escolha o que fazer com o critério.';
      return unvInsists(f,n)&&!String($('[name=text]',f)?.value||'').trim()?'Ao insistir, escreva a orientação para a etapa.':'Depois de confirmar: '+go;},
    save:async fd=>{await send('/demands/'+encodeURIComponent(d.id)+'/unverifiable'+chatQuery(d),{unverifiable:unvRead(d,fd),text:fd.get('text')});toast('Decisão registrada.');}};
}
// Linked demand (decision 31, phase 5): the change the analysis declared in another product, the
// human decision on it (create the linked demand, or go on without it with a text) and the other
// demand of the link, shown in both. other: the summary of the other demand (GET /demands/{id}
// and the board card bring it). decide: whether the decision is offered; create: whether the
// product can receive the linked demand (not reference-only). The server checks both again.
const hasLink=d=>!!(d.link||d.linked_from);
const linkPill=d=>d.status==='link_pending'?'AGUARDANDO DECISÃO':d.linked_from&&!d.link?'LIGADA':d.link?.commit?'PR DA LIGADA ABERTO':d.link?.decision?.action==='skipped'?'SEM DEMANDA LIGADA':d.link?.decision?'ESPERANDO A LIGADA':'DECLARADA';
const linkOther=v=>v?`<p class="small"><a href="#/demands/${esc(v.demand_id)}" data-link-open>${esc(v.title)}</a>${v.product?` · ${esc(v.product)}`:''}${v.status?` · ${demandPill(v.demand_id,v.status)}`:''}${v.pr_url?` · <a href="${esc(safeURL(v.pr_url))}" target="_blank" rel="noopener noreferrer">PR/MR</a>`:''}</p>`:'';
function linkBlock(d,other,decide,create){
  let html='';
  if(d.linked_from){
    const o=d.linked_from;
    html+=`<div class="banner">Criada a partir da demanda de origem abaixo, cuja análise declarou que o pedido dela exige esta mudança neste produto. A de origem só entra em desenvolvimento quando esta tiver PR aberto, e então lê este produto no commit publicado aqui.</div><div class="detail-label">Demanda de origem</div>`+(other?.role==='origin'?linkOther(other):`<p class="small">${esc(o.title)} · ${esc(o.product_name)}</p>`);
  }
  const l=d.link;if(!l)return html;
  const dec=l.decision,who=x=>`${esc(x.by)} em ${esc(date(x.at))}`;
  html+=d.status==='link_pending'?`<div class="banner">${l.undone?.length?'A demanda ligada foi cancelada: a decisão voltou para um humano. ':''}A análise declarou que o pedido exige mudança em outro produto. Crie a demanda ligada nesse produto (o contrato vira parte do pedido dela) ou siga sem ela, dizendo por quê.${create?'':' Esse produto é só de referência (ou não está ativo) e não recebe demandas: siga sem ela ou cancele esta demanda.'}</div>`:
    dec?.action==='created'&&!l.commit?'<div class="banner">Esperando a demanda ligada: esta demanda só entra em desenvolvimento quando a ligada tiver PR aberto. Ela espera na fila, sem falhar.</div>':
    l.commit?`<div class="banner success">A demanda ligada abriu o PR. A fonte @${esc(l.source)} passou, nesta demanda, ao commit publicado por ela (<span class="mono">${esc(l.commit.slice(0,12))}</span>, branch <span class="mono">${esc(l.branch)}</span>). Os PRs se citam; o merge e a ordem continuam humanos.</div>`:'';
  html+=`<div class="detail-label">Mudança declarada pela análise</div><p class="small"><strong>${esc(l.product_name)}</strong> (@${esc(l.source)}): ${esc(l.title)}</p><div class="detail-label">Contrato</div><div class="prose">${esc(l.contract)}</div><div class="detail-label">Critérios de aceite</div><ul class="proposal-list">${(l.acceptance_criteria||[]).map(x=>`<li>${esc(x)}</li>`).join('')}</ul>`;
  if(dec?.action==='created')html+=`<div class="detail-label">Demanda ligada</div>${other?.role==='linked'?linkOther(other):''}<p class="small muted">Criada por ${who(dec)}, como ${esc(demandKinds[dec.kind]||dec.kind)}.</p>`;
  if(dec?.action==='skipped')html+=`<div class="detail-label">Decisão</div><p class="small">Seguir sem a demanda ligada · ${who(dec)}</p><div class="prose">${esc(dec.text)}</div>`;
  if(l.undone?.length)html+=`<div class="detail-label">Demandas ligadas canceladas (${l.undone.length})</div><ul class="small">${l.undone.map(u=>`<li><a href="#/demands/${esc(u.demand_id)}" data-link-open>Demanda criada por ${who(u)}</a>, cancelada em ${esc(date(u.undone_at))}</li>`).join('')}</ul>`;
  if(decide)html+=`<div class="actions proposal-actions">${create?`<button type="button" class="btn primary" data-link="create">${icon('layers')}Criar demanda ligada</button>`:''}<button type="button" class="btn" data-link="skip">Seguir sem ela</button></div>`;
  return html;
}
// The product of the declaration can receive the linked demand: active and not reference-only.
const linkCreatable=d=>state.products.some(p=>p.id===d.link?.product_id&&p.enabled!==false&&!p.reference_only);
function bindLink(root,d,runs){
  if(!root)return;
  $$('[data-link]',root).forEach(b=>b.onclick=()=>demandAction(b.dataset.link+'_link',d,runs,{button:b}));
}
// Import of cards of the board of a product (Azure DevOps): the list comes from the provider
// with the token of the product, and each chosen card becomes one demand in the backlog. The
// server reads the card again at the import and refuses one that already is a demand.
function cardRows(cards){
  if(!cards.length)return '<div class="form-hint">Nenhum card encontrado com esse filtro.</div>';
  // again: the card already is a demand that ended, and only a test of it can be imported.
  const kinds=(k,again)=>(again?['test']:['bug','improvement','test']).map(v=>`<option value="${v}" ${v===k?'selected':''}>${esc(demandKinds[v])}</option>`).join('');
  const link=c=>/^https?:\/\//.test(c.url||'')?`<a href="${esc(c.url)}" target="_blank" rel="noopener noreferrer">${esc(c.id)}</a>`:esc(c.id);
  return `<div class="card-tools"><label class="checkbox-label"><input type="checkbox" id="cards-all">Selecionar todos os que ainda não são demandas</label><select id="cards-kind" aria-label="Tipo para os selecionados"><option value="">Tipo para os selecionados…</option>${kinds('')}</select></div>`+
    `<div class="table-wrap card-table"><table><thead><tr><th></th><th>Card</th><th>Título</th><th>Situação no Azure</th><th>Tipo da demanda</th></tr></thead><tbody>${cards.map(c=>`<tr data-card="${esc(c.id)}"><td><input type="checkbox" data-pick aria-label="Importar o card ${esc(c.id)}" ${c.imported&&!c.testable?'disabled':''}${c.testable?' data-again':''}></td><td class="mono">${link(c)}<div class="demand-meta">${esc(c.type)}</div></td><td>${esc(c.title)}${c.demand?`<div class="demand-meta">${c.testable?'Demanda encerrada (o card ainda pode receber uma demanda de teste):':c.imported?'Já é a demanda':'Importação anterior cancelada:'} <a href="#/demands/${esc(c.demand.id)}" target="_blank" rel="noopener">${esc(c.demand.id.slice(0,8))}</a> · ${esc(statusNames[c.demand.status]||c.demand.status)} · ${esc(c.demand.product)}</div>`:''}</td><td>${esc(c.state)}</td><td>${c.imported&&!c.testable?'<span class="muted small">Já importado</span>':`<select data-kind aria-label="Tipo da demanda do card ${esc(c.id)}">${kinds(c.testable?'test':c.suggested_kind,c.testable)}</select><input type="text" data-branch hidden maxlength="200" placeholder="Branch do card" aria-label="Branch em que o card ${esc(c.id)} foi desenvolvido">`}</td></tr>`).join('')}</tbody></table></div>`;
}
function cardImportForm(productID){
  const open=state.products.filter(cardSupport);
  if(!open.length){toast('Nenhum produto ativo do Azure DevOps com credencial cadastrada.');return}
  const path=()=>'/products/'+encodeURIComponent($('[name=product_id]',modal).value)+'/cards';
  const picked=()=>$$('#cards-result tr[data-card]',modal).filter(tr=>$('[data-pick]',tr).checked);
  const list=async()=>{
    const box=$('#cards-result',modal),b=$('#cards-list',modal);b.disabled=true;$('#form-error').textContent='';box.innerHTML='<div class="form-hint">Consultando o Azure DevOps…</div>';
    try{
      const data=await request(path()+'?filter='+encodeURIComponent($('[name=filter]',modal).value));
      const free=data.cards.filter(c=>!c.imported).length;
      box.innerHTML=`<p class="small muted">${data.cards.length} card(s), ${free} ainda sem demanda.${data.truncated?` O filtro encontra mais de ${data.limit}: só os ${data.limit} alterados mais recentemente aparecem; restrinja o filtro para ver os outros.`:''}</p>`+cardRows(data.cards);
      const all=$('#cards-all',box),kind=$('#cards-kind',box);
      // The branch of the card is asked only in a card of kind test.
      const branch=tr=>{const k=$('[data-kind]',tr),b=$('[data-branch]',tr);if(k&&b)b.hidden=k.value!=='test';};
      $$('tr[data-card]',box).forEach(tr=>{const k=$('[data-kind]',tr);if(k)k.onchange=()=>branch(tr);branch(tr);});
      if(all)all.onchange=()=>$$('[data-pick]:not(:disabled):not([data-again])',box).forEach(x=>x.checked=all.checked);
      if(kind)kind.onchange=()=>{if(!kind.value)return;const rows=picked();(rows.length?rows:$$('tr[data-card]',box)).forEach(tr=>{const k=$('[data-kind]',tr);if(k&&[...k.options].some(o=>o.value===kind.value)){k.value=kind.value;branch(tr);}});kind.value='';};
    }catch(err){box.innerHTML='';$('#form-error').textContent=err.message}finally{b.disabled=false}
  };
  formDialog('Importar cards do Azure DevOps','Cada card escolhido vira uma demanda no Backlog do produto. Um card que já é demanda não entra de novo, a não ser como demanda de teste depois que a anterior terminou.',
    select('Produto','product_id',open.map(p=>[p.id,p.name]),open.some(p=>p.id===productID)?productID:open[0].id)+
    '<label class="field"><span>Filtro (opcional)</span><textarea name="filter" class="card-filter" placeholder="https://dev.azure.com/organizacao/projeto/_boards/board/t/Time/Backlog%20items?System.State=New"></textarea><small>Cole o endereço do quadro ou do backlog de um time, de uma consulta salva, de um card, ou só os números dos cards; um por linha. Campos filtram pelo endereço (?System.State=New; vários valores separados por vírgula). Sem filtro, lista os cards do projeto do repositório. A leitura usa o token do produto, que precisa da permissão de leitura de Work Items.</small></label>'+
    '<button type="button" class="btn" id="cards-list">Listar cards</button><div id="cards-result"></div>'+
    '<label class="checkbox-label"><input type="checkbox" name="paused" checked>Criar em espera: nenhum agente começa até alguém liberar no quadro</label>'+
    '<label class="checkbox-label"><input type="checkbox" name="priority">Prioridade: atender antes das demandas sem prioridade</label>'+
    '<div class="form-hint">O título, a descrição e os critérios de aceite do card viram o pedido da demanda, em texto simples. Os arquivos anexados ao card e as imagens dos textos vêm como anexo da demanda, até o limite de um anexo. Enquanto a demanda estiver no Backlog, o pedido pode ser editado. Nada é alterado no Azure DevOps. Com o tipo Teste, informe a branch em que o card foi desenvolvido: a demanda só testa essa branch e publica nela os testes que criar.</div>',
    async fd=>{
      const cards=picked().map(tr=>{const kind=$('[data-kind]',tr).value,branch=kind==='test'?$('[data-branch]',tr).value.trim():'';if(kind==='test'&&!branch)throw new Error(`Card ${tr.dataset.card}: informe a branch em que o card foi desenvolvido.`);return {id:Number(tr.dataset.card),kind,visual_proposal:false,test_branch:branch};});
      if(!cards.length)throw new Error('Liste os cards e selecione ao menos um.');
      const results=[];
      // The server takes up to 50 cards per request.
      for(let i=0;i<cards.length;i+=50)results.push(...(await send(path()+'/import',{cards:cards.slice(i,i+50),paused:fd.has('paused'),priority:fd.has('priority')})).results);
      const made=results.filter(r=>r.status==='created').length,had=results.filter(r=>r.status==='exists').length,bad=results.filter(r=>r.status==='error');
      const summary=`${made} demanda(s) criada(s)`+(had?`, ${had} card(s) já eram demanda`:'');
      if(bad.length){await list();await refresh();throw new Error(summary+'. Não importados: '+bad.map(r=>`card ${r.id}: ${r.error}`).join('; '));}
      toast(summary+(fd.has('paused')&&made?'. Libere no quadro quando quiser iniciar.':'.'));
    },'Importar selecionados');
  $('#cards-list',modal).onclick=list;
  $('[name=product_id]',modal).onchange=()=>{$('#cards-result',modal).innerHTML='';};
}
// The linked demand the analysis declared (decision 31): create it in the other product or go on
// without it, with a text. then: the status the demand goes to once decided (engine.resumeLink).
function linkDecision(d,runs,pick,create){
  const l=d.link;if(!l)return null;
  if(!create)pick='skip';
  const then={awaiting_approval:' A proposta desta demanda passa a esperar aprovação.',rule_blocked:' Esta demanda volta ao bloqueio de regra de negócio, à espera de um humano.',preexisting_pending:' Esta demanda passa à decisão dos problemas preexistentes.'}[l.then]||'';
  return {d,verb:'Decidir a demanda ligada',
    evidence:pxText(`${l.undone?.length?'A demanda ligada foi cancelada: a decisão voltou para um humano. ':''}A análise declarou que o pedido exige mudança em outro produto.`)+
      `<dl class="px-facts"><dt>Produto</dt><dd>${esc(l.product_name)} (@${esc(l.source)})</dd><dt>Título</dt><dd>${esc(l.title)}</dd></dl>`+
      pxGroup('Contrato',pxText(l.contract))+pxGroup('Critérios de aceite',pxList(l.acceptance_criteria)),
    choice:pxChoices('choice-q','O que fazer com a mudança no outro produto',
      pxOption('choice','create','Criar demanda ligada',create?`No produto ${esc(l.product_name)}, no Backlog. O título, o contrato e os critérios de aceite formam o pedido dela; você escolhe o tipo. Esta demanda só entra em desenvolvimento quando a ligada tiver PR aberto; até lá espera na fila, sem falhar. As duas guardam a ligação, os PRs se citam e o merge continua humano.`:'Esse produto é só de referência (ou não está ativo) e não recebe demandas: siga sem ela ou cancele esta demanda.',create?(pick==='create'?'checked':''):'disabled')+
      pxOption('choice','skip','Seguir sem ela','A demanda segue sem a demanda ligada. O texto vira orientação humana, entregue a todas as etapas seguintes (inclusive testes e homologação), e vai para o texto do PR/MR.',pick==='skip'?'checked':''))+
      `<fieldset class="px-when" data-when="create">${pxField('Tipo da demanda ligada',id=>`<select class="px-select" id="${id}" name="kind" required><option value="">Selecione o tipo</option><option value="bug">${esc(demandKinds.bug)}</option><option value="improvement">${esc(demandKinds.improvement)}</option></select>`)}</fieldset>`+
      `<fieldset class="px-when" data-when="skip">${pxField('Por que seguir sem ela? (orientação para as etapas)',id=>`<textarea class="px-textarea" id="${id}" name="text" required maxlength="10000" placeholder="Ex.: A API já devolve o status no campo situacao; use esse campo."></textarea>`,'Obrigatório. Ele orienta, mas não muda as regras da plataforma.')}</fieldset>`,
    button:c=>c==='create'?'Criar demanda ligada':'Seguir sem ela',
    note:(f,c)=>'Depois de confirmar: '+(c==='create'?`a demanda ligada é criada no Backlog do produto ${l.product_name}.`:'a demanda segue sem a demanda ligada.')+then,
    save:async fd=>{
      if(fd.get('choice')==='create'){await send('/demands/'+encodeURIComponent(d.id)+'/link/create',{kind:fd.get('kind')});toast('Demanda ligada criada no produto '+l.product_name+'.');return;}
      await send('/demands/'+encodeURIComponent(d.id)+'/link/skip',{text:fd.get('text')});toast('A demanda segue sem a demanda ligada.');
    }};
}
// A business rule declaration, whole, in the evidence of its decision.
const ruleGroup=(title,r,lead='')=>pxGroup(title,(lead?`<p class="px-prose px-muted">${lead}</p>`:'')+`<dl class="px-facts"><dt>Muda regra de negócio?</dt><dd>${esc(ruleAnswers[r.changes]||r.changes)}</dd><dt>Regra atual</dt><dd class="px-prose">${esc(r.current_rule)}</dd><dt>De onde vem</dt><dd class="px-prose">${esc(r.source)}</dd><dt>O que muda</dt><dd class="px-prose">${esc(r.change)}</dd></dl>`);
// Accept the business rule change of a blocked bug (deciding with it the problems older than the
// demand) or convert the bug into an improvement (engine.AcceptRule, engine.ConvertRule).
function ruleDecision(d,runs,pick){
  const b=d.rule_block;if(!b)return null;
  const review=b.stage==='review',pre=preUndecided(d),n=pre.length,decisions=d.rule_decisions||[];
  const next=review?'A demanda segue para a publicação do mesmo commit homologado: o PR/MR leva esta declaração e o seu aceite, e o merge continua no provedor.':'A demanda segue para o desenvolvimento como correção, com esta mudança de regra aceita.';
  return {d,verb:'Aceitar ou converter a mudança de regra',
    evidence:pxText(`Bloqueada na ${stageNames[b.stage]||b.stage}: ${review?'a homologação concluiu que as alterações mudam regra de negócio além de uma correção':'a análise concluiu que a correção muda regra de negócio ou tem dúvida'}.`)+ruleGroup('Declaração que bloqueou',b)+
      (d.rule_flag?ruleGroup('Bandeira do desenvolvimento',d.rule_flag,'O desenvolvedor sinalizou que a correção mexeu em regra de negócio. A homologação confere contra o diff.'):'')+
      (decisions.length?pxGroup(`Decisões humanas anteriores (${decisions.length})`,`<ol class="px-list">${decisions.map(r=>`<li><p class="px-muted">${r.action==='accepted'?'Aceita':'Convertida em melhoria'} por ${esc(r.by)} · ${esc(date(r.at))} · bloqueio na ${esc(stageNames[r.stage]||r.stage)}</p><p class="px-prose">${esc(r.rule?.change)}</p>${r.text?`<p class="px-prose">${esc(r.text)}</p>`:''}</li>`).join('')}</ol>`):''),
    choice:pxChoices('choice-q','O que fazer com a mudança de regra',
      pxOption('choice','accept','Aceitar e seguir como correção',esc(next),pick==='accept'?'checked':'')+
      pxOption('choice','convert','Converter em melhoria','A demanda passa a ser melhoria e volta para a análise, que escreve a proposta para um humano aprovar antes do desenvolvimento.',pick==='convert'?'checked':''))+
      `<fieldset class="px-when" data-when="accept">${n?`<p class="px-overline">Antes, decida ${n>1?`os ${n} problemas anteriores`:'o problema anterior'} à demanda</p>`+pre.map((it,k)=>preCard(d,it,k,n)).join(''):''}`+
        pxField('Observação',id=>`<textarea class="px-textarea" id="${id}" name="text" maxlength="10000" placeholder="Ex.: Aceito para o atacado; o varejo continua com 10%."></textarea>`,'Fica no histórico, vai para as próximas etapas e para o texto do PR/MR. Ela orienta, mas não muda as regras da plataforma.',true)+'</fieldset>'+
      `<fieldset class="px-when" data-when="convert">`+
        (review?pxChoices('keep-q','O que fazer com as alterações já feitas',pxOption('keep','true','Manter as alterações','Todas ou parte, dizendo no texto o que fica. A análise recebe o diff delas.','required')+pxOption('keep','false','Descartar tudo e recomeçar do zero','A branch volta ao commit de origem e a demanda recomeça no ciclo 1.','required')):'')+
        pxField(review?'Por que converter e o que manter':'Por que converter',id=>`<textarea class="px-textarea" id="${id}" name="text" required maxlength="10000" placeholder="${review?'Ex.: Fica só o cálculo do desconto; a mudança na tela de pedidos sai.':'Ex.: A regra de desconto do atacado precisa da opinião do comercial.'}"></textarea>`,`A análise recebe como rascunho o parecer anterior, a declaração que bloqueou${review?', o diff das alterações (se mantidas)':''} e este texto.`)+
        (n?`<p class="px-field__hint">${n>1?`Os ${n} problemas anteriores à demanda ainda sem decisão são descartados`:'O problema anterior à demanda ainda sem decisão é descartado'} com a conversão.</p>`:'')+'</fieldset>',
    button:c=>c==='convert'?'Converter em melhoria':'Aceitar proposta',
    ready:(f,c)=>c==='convert'||preLeft(f,n)===0,left:n?f=>preLeft(f,n):null,
    // Discarding resets the branch to its origin commit (gitops.Restart, git reset --hard): nothing
    // in the panel brings the changes back.
    ask:fd=>!review||fd.get('choice')!=='convert'||fd.get('keep')!=='false'||confirmDialog({title:`Descartar as alterações ${demandNo(d,'de')}?`,name:d.title,
      text:['A branch volta ao commit de origem: as alterações de código já feitas nesta demanda são apagadas, e o painel não tem como desfazer.','A demanda vira melhoria e recomeça do zero, no ciclo 1, pela análise, que escreve a proposta para um humano aprovar antes do desenvolvimento.'],
      button:'Descartar e converter',back:'Voltar à decisão',danger:true}),
    note:(f,c)=>c==='convert'?'Depois de confirmar: a demanda vira melhoria e volta para a análise'+($('input[name=keep]:checked',f)?.value==='false'?', com a branch de volta ao commit de origem.':'.'):
      preLeft(f,n)?`Falta decidir ${preLeft(f,n)} de ${n} ${n>1?'problemas anteriores':'problema anterior'} à demanda.`:'Depois de confirmar: '+(review?'a demanda segue para a publicação do mesmo commit homologado.':'a demanda segue para o desenvolvimento como correção.'+linkWait(d)),
    save:async fd=>{
      if(fd.get('choice')!=='convert'){await send('/demands/'+encodeURIComponent(d.id)+'/rule/accept',{text:fd.get('text'),preexisting:preRead(d,fd)});toast('Mudança de regra aceita.');return;}
      const value={text:fd.get('text')};if(review)value.keep=fd.get('keep')==='true';
      await send('/demands/'+encodeURIComponent(d.id)+'/rule/convert',value);toast('Convertida em melhoria. A análise prepara a proposta.');
    }};
}
function demandForm(){
  // A reference-only product serves as a source of consultation of others and receives no demand.
  const open=state.products.filter(p=>p.enabled&&!p.reference_only);
  if(!open.length){toast('Cadastre um produto ativo antes de abrir uma demanda.');if(can('products.manage'))location.hash='#/products';return}
  formDialog('O que seu produto precisa?','Descreva o resultado esperado. O time organiza o trabalho técnico.',
    select('Produto','product_id',open.map(p=>[p.id,p.name]),open[0]?.id)+
    kindFields('',false,true)+
    refField()+
    field('Dê um título para a demanda','title','','Ex.: Permitir exportar o relatório de vendas')+
    area('O que precisa mudar?','description','','Conte o problema, quem é afetado e como você espera que funcione.')+
    area('Como saberemos que está pronto?','acceptance','','Ex.: O usuário consegue exportar o período selecionado. O arquivo contém as mesmas informações da tela.')+
    mentionBox+
    `<label class="field"><span>Material de apoio (opcional)</span><input type="file" name="attachment" accept=".zip,application/zip"><small>Um arquivo .zip com logs, prints, exemplos ou protótipos para o time entender melhor o problema. ${attachmentHint} <span data-limits></span></small></label>`+
    '<label class="checkbox-label"><input type="checkbox" name="paused">Criar em espera: nenhum agente começa até alguém liberar no quadro</label>'+
    '<label class="checkbox-label"><input type="checkbox" name="priority">Prioridade: atender antes das demandas sem prioridade</label>'+
    '<div class="form-hint">Enquanto a demanda estiver no Backlog, o pedido ainda pode ser editado. Depois que um agente assumir, ele será preservado e usado em todas as etapas. O teste e a homologação serão feitos por agentes diferentes de quem desenvolveu.</div>'+
    '<details><summary>Preferência de harness por etapa (opcional)</summary>'+routingFields({},true)+'</details>',
    async fd=>{const value={product_id:fd.get('product_id'),kind:fd.get('kind'),ref:fd.get('ref'),visual_proposal:fd.has('visual_proposal'),test_branch:fd.get('kind')==='test'?fd.get('test_branch'):'',title:fd.get('title'),description:fd.get('description'),acceptance:fd.get('acceptance'),stage_harness:routingData(fd,true),paused:fd.has('paused'),priority:fd.has('priority')};
      // With a zip the demand and the attachment go in one request: no agent starts without it.
      const file=fd.get('attachment');let d;
      if(file&&file.name){await loadLimits();checkZip(file);const body=new FormData();body.append('demand',JSON.stringify(value));body.append('attachment',file);d=await upload('/demands',body);}
      else d=await send('/demands',value);
      if(state.page!=='board')location.hash='#/demands/'+d.id;
      toast(fd.has('paused')?'Demanda criada em espera. Libere no quadro quando quiser iniciar.':'Demanda recebida. O time iniciará assim que houver uma conta disponível.');},'Enviar para o time');
  bindKind();bindRef();
  const chosen=$('[name=product_id]',modal),mentions=requestMentions(modal,()=>open.find(p=>p.id===chosen.value));
  chosen.addEventListener('change',mentions.draw);
  loadLimits().then(l=>{const el=$('[data-limits]',modal);if(l&&el)el.textContent='Limite: '+l.text+'.';});
}
function checkRow(c={}){
  return `<div class="check-row"><div class="form-grid">${field('Nome','check_name',c.name||'','','text')}${select('Tipo','check_kind',[['unit','Testes unitários'],['api','API'],['browser','Navegação'],['build','Build'],['integration','Integração']],c.kind||'unit')}</div>${area('Comando no container','check_command',c.command||'','Ex.: npm ci && npm test')}${field('Só quando a demanda alterar (opcional)','check_paths',(c.paths||[]).join(', '),'Padrões separados por vírgula, ex.: source/**, **/*.pas. Vazio: sempre roda','text')}<div class="check-row-footer"><label>Tempo limite (s) <input type="number" name="check_timeout" min="1" max="7200" value="${c.timeout_seconds||600}"></label><button type="button" class="btn text small" data-remove-check>Remover</button></div></div>`;
}
// States that send a notice (core.NoticeKinds), in business language.
const noticeStates=[['prerequisites_pending','Aguardando arquivos ou base autorizada'],['decision_review','Revisão de decisão aguardando resposta'],['awaiting_approval','Proposta aguardando aprovação'],['rule_blocked','Bloqueada: muda regra de negócio'],['link_pending','Aguardando decisão sobre demanda ligada'],['preexisting_pending','Aguardando decisão sobre problema preexistente'],['unverifiable_pending','Aguardando decisão sobre critério não verificável'],['cycle_limit','Limite de ciclos ou impasse entre etapas'],['error','Falha'],['given_up','Encerrada sem conclusão'],['pr_open','PR/MR aberto aguardando merge'],['human_check','PR/MR aberto: precisa de conferência e testes humanos'],['test_done','Teste de card concluído'],['triage_ready','Triagem: card aguardando decisão'],['triage_failed','Triagem de card falhou'],['agent_invalid','Conta com credencial inválida'],['stale_digest','Resumo diário de demandas paradas']];
// A registered variable keeps its name; its value is never sent back, only replaced.
function envRow(name=''){
  return `<div class="env-row"><div class="form-grid"><label class="field"><span>Nome da variável</span><input name="env_name" value="${esc(name)}" placeholder="Ex.: ERP_SENHA_BANCO" ${name?'readonly':''} autocomplete="off"></label><label class="field"><span>${name?'Novo valor (vazio mantém o atual)':'Valor'}</span><input type="password" name="env_value" autocomplete="new-password" placeholder="${name?'••••••••':'Valor secreto'}"></label></div><div class="check-row-footer"><span class="small muted">${name?'Valor guardado no cofre':''}</span><button type="button" class="btn text small" data-remove-env>Remover</button></div></div>`;
}
function databaseProfileRow(p={}){
  return `<div class="database-profile-row check-row" data-revision="${esc(p.revision||'')}"><div class="form-grid"><label class="field"><span>Identificador estável da base</span><input name="db_profile_id" value="${esc(p.id||'')}" placeholder="Ex.: homologacao-erp" ${p.id?'readonly':''} autocomplete="off" required></label>${field('Nome público da base','db_profile_name',p.name||'','Ex.: ERP_HOMOLOGACAO.FDB')}</div>`+
    area('Apelidos públicos (um por linha)','db_profile_aliases',(p.aliases||[]).join('\n'),'Ex.: ERP_TESTE')+
    `<label class="checkbox-label"><input type="checkbox" name="db_profile_default" ${p.default?'checked':''}>Base padrão do produto</label><div class="form-hint">Usada quando o pedido não cita nenhuma base cadastrada. Só uma base pode ser a padrão.</div>`+
    `<div class="database-profile-env">${(p.env||[]).map(n=>envRow(n)).join('')}</div><div class="check-row-footer"><button type="button" class="btn small" data-add-profile-env>${icon('plus')}Adicionar variável desta base</button><button type="button" class="btn text small" data-remove-profile>Remover base autorizada</button></div></div>`;
}
function databaseProfilesData(form){
  const profiles=[],values={};
  for(const row of $$('.database-profile-row',form)){
    const p={id:$('[name=db_profile_id]',row).value.trim(),name:$('[name=db_profile_name]',row).value.trim(),aliases:$('[name=db_profile_aliases]',row).value.split('\n').map(x=>x.trim()).filter(Boolean),env:[]};
    if(row.dataset.revision)p.revision=row.dataset.revision;
    if($('[name=db_profile_default]',row).checked)p.default=true;
    const env={};
    for(const variable of $$('.env-row',row)){const name=$('[name=env_name]',variable).value.trim(),value=$('[name=env_value]',variable).value;if(!name)continue;p.env.push(name);if(value)env[name]=value;}
    profiles.push(p);if(Object.keys(env).length)values[p.id]=env;
  }
  return {database_profiles:profiles,database_profile_values:values};
}
// One default per product: marking a row unmarks the others.
function exclusiveDatabaseDefault(boxes,changed){
  if(changed.checked)for(const box of boxes)if(box!==changed)box.checked=false;
}
// Source of consultation (decision 31): another registered product the stages read, read-only.
// The branch is optional (empty: the target branch of the source); the folders limit the copy.
// A source of compilation (phase 4) is always delivered, also to the gates, at the path the project
// expects (relative to the workspace, outside it): the path field shows only for it.
function sourceRow(s={},selfID=''){
  const others=state.products.filter(x=>x.id!==selfID).map(x=>[x.id,`${x.name}${x.slug?' ('+x.slug+')':''}${x.reference_only?' · só referência':''}`]);
  if(s.product_id&&!others.some(([id])=>id===s.product_id))others.push([s.product_id,'Produto removido do cadastro']);
  const build=s.use==='build';
  return `<div class="source-row check-row"><div class="form-grid">${select('Produto fonte','source_product',[['','Escolha um produto'],...others],s.product_id||'')}${field('Branch (vazio: destino da fonte)','source_branch',s.branch||'','Ex.: main')}</div><div class="form-grid">${select('Uso','source_use',[['consult','Consulta (só as etapas leem)'],['build','Compilação (também as verificações)']],build?'build':'consult')}${select('Quando a demanda recebe','source_mode',[['always','Sempre'],['on_demand','Quando pedida (@slug no pedido ou incluída por um humano)']],build?'always':s.mode||'always')}</div><div class="source-path"${build?'':' hidden'}>${field('Caminho que o projeto espera','source_path',s.path||'','Relativo ao workspace e fora dele, ex.: ../lib-comum')}<div class="form-hint">A fonte de compilação fica nesse caminho a partir do workspace (<code>../lib-comum</code> é <code>/lib-comum</code> no container e <code>C:\\w\\lib-comum</code> na VM), somente leitura, nas etapas e nas verificações, sempre no commit congelado na demanda. Um nível acima do workspace; não pode ser pasta da plataforma nem de outra fonte de compilação.</div></div>${field('Finalidade (vai para o prompt)','source_purpose',s.purpose||'','Ex.: regras de cálculo de impostos que o ERP Web reescreve')}${field('Pastas (opcional)','source_paths',(s.paths||[]).join(', '),'Padrões separados por vírgula, ex.: src/fiscal/**, docs/**. Vazio: o repositório inteiro')}<div class="check-row-footer"><span></span><button type="button" class="btn text small" data-remove-source>Remover</button></div></div>`;
}
// The use decides the rest of the row: compilation shows the path and is always delivered.
function syncSourceRow(row){
  const build=$('[name=source_use]',row).value==='build',mode=$('[name=source_mode]',row);
  $('.source-path',row).hidden=!build;
  if(build)mode.value='always';
  mode.querySelector('option[value=on_demand]').disabled=build;
}
// Shared resource (decision 41, phase 0): a test base the stages of development, testing and review
// of this product use, with how many may use it at once. The products that declare the same name are
// named beside it: they share the capacity.
// The ladder of a cause and the escalation routes in the dialog of the product (core/ladder.go): how
// many stops by the same cause a demand has before the coordinator may only recommend an exit, and,
// for analysis and development, the rungs of harness and model a change of route goes through.
function rungRow(stage,r={}){
  return `<div class="rung-row check-row" data-stage="${stage}"><div class="form-grid">${select('Harness','rung_harness',[['claude','Claude Code'],['codex','Codex']],r.harness||'claude')}${field('Modelo (vazio: o da conta)','rung_model',r.model||'','Ex.: gpt-5')}</div><div class="check-row-footer"><span></span><button type="button" class="btn text small" data-remove-rung>Remover</button></div></div>`;
}
function escalationFields(p){
  const a=state.system?.attempts||{min:2,max:5,default:3},max=state.system?.route_rungs||5;
  return '<div class="form-section"><h3>Tentativas e rota de escalonamento</h3></div>'+
    field('Tentativas por causa','esc_attempts',p.attempts_per_cause||a.default,'','number')+
    `<div class="form-hint">De ${a.min} a ${a.max}. Quando a mesma causa para a demanda esse número de vezes, o coordenador só pode recomendar uma saída (perguntar a uma pessoa ou encerrar sem conclusão); antes disso, nunca repete um caminho já tentado para a causa. As pessoas continuam podendo decidir qualquer coisa.</div>`+
    `<div class="form-hint">A rota de escalonamento é a sequência de harness e modelo que “Trocar a rota” percorre, um degrau por vez, quando a causa está no código da demanda ou no pedido. A etapa começa no primeiro degrau com conta ativa, a não ser que uma pessoa tenha escolhido o harness da demanda. Até ${max} degraus por etapa; sem degraus, nada muda.</div>`+
    ['analysis','development'].map(s=>`<label class="field"><span>Rota da etapa de ${esc(stageNames[s].toLowerCase())}</span></label><div class="rungs" data-rungs="${s}">${(p.routes?.[s]||[]).map(r=>rungRow(s,r)).join('')}</div><button type="button" class="btn small" data-add-rung="${s}">${icon('plus')}Adicionar degrau</button>`).join('')+
    trustLine(p);
}
// The level of trust of the coordinator in the product (core/trust.go), read only here: it changes on
// the page Coordenador, with its own confirmation; saving the product keeps it.
function trustLine(p){
  if(!p.id)return '<div class="form-section"><h3>Confiança do coordenador</h3></div><div class="form-hint">Um produto novo começa em “Com autorização”: o coordenador só age onde uma autorização cobre a parada. O nível muda na página Coordenador.</div>';
  const names={observe:'Observa',authorized:'Com autorização',full:'Confiança plena'},level=p.trust?.level&&names[p.trust.level]?p.trust.level:'authorized';
  const c=p.trust_ceilings||{cycles:6,actions:8,hours:12,routes_per_day:10,actions_per_day:50};
  const who=p.trust?.set_by?`Definido por ${p.trust.set_by}${p.trust.set_at?' em '+date(p.trust.set_at):''}.`:'Nível padrão, nunca alterado.';
  return `<div class="form-section"><h3>Confiança do coordenador</h3></div><div class="form-hint"><strong>${esc(names[level])}</strong>. ${esc(who)} Tetos da confiança plena: ${esc(c.cycles)} ciclos, ${esc(c.actions)} ações do coordenador e ${esc(c.hours)} h de execução por demanda; ${esc(c.routes_per_day)} trocas de rota e ${esc(c.actions_per_day)} ações por dia no produto. O nível e os tetos mudam na página Coordenador.</div>`;
}
function escalationData(form){
  const routes={};
  for(const row of $$('.rung-row',form)){const s=row.dataset.stage;(routes[s]=routes[s]||[]).push({harness:$('[name=rung_harness]',row).value,model:$('[name=rung_model]',row).value.trim()});}
  return {escalation:true,attempts_per_cause:Number($('[name=esc_attempts]',form).value)||0,routes};
}
function resourceRow(r={},selfID=''){
  const key=String(r.name||'').trim().toLowerCase(),also=key?state.products.filter(x=>x.id!==selfID).flatMap(x=>(x.shared_resources||[]).filter(s=>s.name.trim().toLowerCase()===key).map(s=>`${x.name} (capacidade ${s.capacity})`)):[];
  return `<div class="resource-row check-row"><div class="form-grid">${field('Nome da base','res_name',r.name||'','Ex.: base-homologacao')}${field('Uso ao mesmo tempo','res_capacity',r.capacity||1,'','number')}</div><div class="check-row-footer"><span class="small muted">${also.length?esc('Também declarada em: '+also.join(', ')+'.'):''}</span><button type="button" class="btn text small" data-remove-resource>Remover</button></div></div>`;
}
// "Quem responde" in the dialog of the product (decision 41, phase 1.5): the owner and the backup,
// among who may conduct and decide demands (GET /people), and the times of the ladder by kind of
// stop, each with the default of the installation in view. Without an owner nothing changes: every
// wait is of whoever has the permission, as before. An empty time keeps the default; 0 leaves that
// rung out.
const ladderGroups=[['short','Paradas comuns','Limite de ciclos, falha, impasse'],['medium','Problemas preexistentes','Pede o julgamento de quem decide'],['long','Decisões só de pessoa','Proposta, regra de negócio, demanda ligada']];
const ladderRungs=[['backup','Substituto'],['coresponsible','Corresponsáveis'],['webhook','Espaço do chat'],['admins','Administradores']];
async function answerersFields(p){
  const box=$('#answerers-fields',modal);if(!box)return;
  let data;
  try{data=await request('/people');}catch(err){box.innerHTML=`<p class="form-hint">Não foi possível carregar as pessoas (${esc(err.message)}). Quem responde fica como está.</p>`;return;}
  if(!box.isConnected)return;
  const people=data.people.filter(x=>x.can_own||x.id===p.owner||x.id===p.owner_backup),def=data.ladder_default;
  const opts=none=>[['',none],...people.map(x=>[x.id,x.name+(x.can_own?'':' (sem as permissões de decisão)')])];
  const gone=state.owners?.[p.id]?.owner_gone;
  box.innerHTML=(gone?`<div class="px">${pxNotice(esc(gone),'alert')}</div>`:'')+
    '<div class="form-hint">Com responsável, cada parada que espera uma pessoa vira uma pergunta com dono: primeiro o responsável, depois o substituto, os corresponsáveis (quem marcou Corresponsável no sino do produto), o espaço do chat e os administradores do coordenador, nos tempos abaixo. Quem não está na escada vê com quem está a pergunta e ainda pode responder no lugar. Sem responsável, nada muda: a espera é de quem tem a permissão.</div>'+
    `<div class="form-grid">${select('Responsável','owner',opts('Ninguém'),p.owner||'')}${select('Substituto','owner_backup',opts('Ninguém'),p.owner_backup||'')}</div>`+
    '<div class="form-hint">Só aparecem as pessoas cujo papel pode conduzir e decidir demandas.</div>'+
    ladderTable(p.ladder,def,'Minutos depois da parada em que cada degrau é chamado. Vazio: o padrão (em cinza). 0: sem esse degrau.');
}
// The times of a ladder (of a product, or the default of the installation on the page Coordenador):
// an empty cell shows def in grey and keeps it (ladderData).
const ladderTable=(ladder,def,caption)=>`<div class="ladder-scroll"><table class="ladder-table"><caption>${caption}</caption><thead><tr><th scope="col">Tipo de parada</th>${ladderRungs.map(([,n])=>`<th scope="col">${n}</th>`).join('')}</tr></thead><tbody>`+
  ladderGroups.map(([g,n,what])=>`<tr><th scope="row">${n}<span>${what}</span></th>${ladderRungs.map(([k,rn])=>`<td><input type="number" min="0" max="10080" inputmode="numeric" name="lad_${g}_${k}" value="${ladder?.[g]?esc(ladder[g][k]):''}" placeholder="${esc(def[g][k])}" aria-label="${esc(n+': '+rn+', em minutos')}"></td>`).join('')}</tr>`).join('')+
  '</tbody></table></div>';
function ladderData(form){
  const out={};
  for(const [g] of ladderGroups){
    const vals=ladderRungs.map(([k])=>$(`[name=lad_${g}_${k}]`,form).value.trim());
    if(vals.every(v=>v===''))continue;
    out[g]=Object.fromEntries(ladderRungs.map(([k],i)=>[k,vals[i]===''?Number($(`[name=lad_${g}_${k}]`,form).placeholder):Number(vals[i])]));
  }
  return Object.keys(out).length?out:null;
}
// The privacy section of the product (decisions 109 and 110): what its stages may reach beyond the registered
// environment, both off by default. The form always sends it; a client without it keeps the saved one.
const privacyFields=p=>'<div class="form-section"><h3>Privacidade</h3></div><div class="form-hint">O que as etapas deste produto podem alcançar além do ambiente cadastrado. As duas opções começam desligadas; desligadas, tudo funciona como antes. Valem a partir da próxima etapa de cada demanda, também das que já estão em curso.</div>'+
  `<label class="checkbox-label"><input type="checkbox" name="privacy_outside_databases" ${p.privacy?.outside_databases?'checked':''}>Acessa bases fora das cadastradas</label>`+
  '<div class="form-hint">As etapas podem alcançar a base que o pedido ou uma orientação cita e que não está em Bases autorizadas, como a base interna em que alguém montou o cenário. A análise só consulta, para entender o caso. Desenvolvimento, testes e homologação usam essa base para conferir a correção: primeiro desenvolvem e testam na base da demanda, depois aplicam a correção na base do pedido e conferem se o problema sumiu; nela podem gravar, porque base citada num pedido é tratada como descartável. Os testes automatizados e as verificações oficiais continuam só nas bases cadastradas, e a base do pedido nunca vira a base da demanda. Cada uso fica no histórico, só com o nome da base. Se a análise não achar a base, a demanda para nos pré-requisitos para alguém dizer onde ela fica; depois da análise, a etapa que não conseguir acessá-la segue sem parar e registra isso. A triagem funda dos cards, quando ligada, também só consulta essa base, e declara a lacuna se não a alcançar. Uma demanda que já está parada na análise por uma base não cadastrada segue com “Conferir novamente” depois de ligar a opção. Tudo isso é regra dada ao agente: o Praxis não bloqueia acesso nem gravação nessa base.</div>'+
  `<label class="checkbox-label"><input type="checkbox" name="privacy_web_search" ${p.privacy?.web_search?'checked':''}>Acessa a internet para buscas</label>`+
  '<div class="form-hint">Dá ao agente as ferramentas de busca na internet e de leitura de páginas (WebSearch e WebFetch do Claude Code; o Codex fica como está), com a regra de buscar só documentação pública e legislação ou norma de órgão oficial, e nunca pôr numa busca código do produto, texto do pedido, nome de cliente, dado de base ou segredo. Desligada, o agente não recebe essas ferramentas, mas a rede da máquina da etapa não é bloqueada.</div>';
const privacyData=fd=>({privacy:{outside_databases:fd.has('privacy_outside_databases'),web_search:fd.has('privacy_web_search')}});
// The place of the card at each moment of the demand (decision 112): a board of Azure DevOps and one
// of its columns per moment. The column is what turns a moment on: without it the card is not moved
// there; a moment with a column and no board uses the board of the moment above. The form always
// sends the section; a client without it keeps the saved one.
const cardFlowMoments=[['analysis','Análise','quando a análise começa'],['development','Desenvolvimento','quando o desenvolvimento começa'],['testing','Testes','quando os testes começam'],['review','Homologação','quando a homologação começa'],['pr_open','PR aberto','quando o pull request é aberto'],['merged','PR concluído','quando o pull request é concluído no provedor'],['refused','Recusada pelo Praxis','quando a análise recusa o pedido por estar fora do alcance do Praxis; em geral a coluna de onde as pessoas pegam os cards, como New']];
// cardFlowRows are the six moments of one flow of the form: the general one (pre empty) or the one
// of some types of card (pre "t0_", "t1_"...: decision 113).
const cardFlowRows=(steps,pre='')=>cardFlowMoments.map(([k,name,when],i)=>{const st=steps?.[k]||{};return `<div class="form-grid card-flow-row">${field(`${name}: quadro (${when})`,'flow_'+pre+'board_'+k,st.board||'',i?'Vazio: o quadro do momento de cima':'https://dev.azure.com/organizacao/Projeto/_boards/board/t/Time/Backlog%20items')}<label class="field"><span>Coluna</span><input type="text" name="flow_${pre}column_${k}" value="${esc(st.column||'')}" placeholder="Vazio: não move o card" list="flow-columns-${pre}${k}"><datalist id="flow-columns-${pre}${k}"></datalist></label></div>`}).join('');
// The flows by type of card of the form: the saved ones and one more, empty, to add another.
const cardFlowTypeBlocks=p=>[...(p.card_flow?.types||[]),{}].map((f,i)=>`<div class="form-grid">${field(i<(p.card_flow?.types||[]).length?'Tipos de card desta movimentação':'Outro tipo de card (opcional)','flow_t'+i+'_types',(f.types||[]).join(', '),'Como o Azure DevOps chama o tipo, por exemplo: Bug')}</div>`+cardFlowRows(f.steps,'t'+i+'_')).join('');
const cardFlowFields=p=>'<div class="form-section"><h3>Movimentação do card no Azure DevOps</h3></div><div class="form-hint">Só para produtos do Azure DevOps. O card de onde a demanda veio (importado ou aprovado na triagem) é levado para o quadro e a coluna abaixo em cada momento da demanda; demandas criadas à mão não têm card para mover. Informe o endereço do quadro do time (o mesmo formato do quadro da triagem) e o nome da coluna como aparece nele. Momento sem coluna não move o card; com coluna e sem quadro, vale o quadro do momento de cima. O Praxis escreve no card a coluna, o estado que o quadro dá a ela e, se o card for de outro time, a área do time do quadro. Uma etapa que roda de novo não move o card outra vez: se alguém o arrastar, ele fica onde a pessoa pôs até a demanda chegar ao próximo momento. O token do produto precisa da permissão Work Items (leitura e escrita). Um card que não pôde ser movido não para a demanda: o erro aparece nela e a escrita é repetida. Vale a partir do próximo momento de cada demanda, também das que já estão em curso.</div>'+
  cardFlowRows(p.card_flow?.steps)+
  '<div class="form-hint"><strong>Por tipo de card.</strong> Quando um tipo de card fica em outro quadro ou usa outras colunas (por exemplo, os Bugs num quadro e as melhorias em outro), informe abaixo o tipo, como o Azure DevOps o chama, e os lugares dele; vários tipos na mesma movimentação vão separados por vírgula. O card de um tipo informado segue só a movimentação do tipo: momento sem coluna ali não move o card. Os cards dos outros tipos seguem a movimentação acima. Tipo sem nenhuma coluna é descartado ao salvar.</div>'+
  cardFlowTypeBlocks(p)+
  (p.id?'<div class="actions"><button type="button" class="btn small" id="flow-columns-load">Conferir quadros e colunas</button></div><div class="form-hint" id="flow-columns-result" role="status">A conferência lê os quadros no Azure DevOps com a credencial já salva do produto, lista as colunas de cada um e avisa de coluna que não existe. Nada é escrito.</div>':'<div class="form-hint">Depois de salvar o produto com a credencial, a conferência dos quadros e das colunas fica disponível aqui.</div>');
// cardFlowSteps reads the moments of one flow of the form: only the ones with a column, each with
// its board or the one of the moment above.
function cardFlowSteps(get,pre=''){
  const steps={};let last='';
  for(const [k] of cardFlowMoments){
    const board=String(get('flow_'+pre+'board_'+k)||'').trim(),column=String(get('flow_'+pre+'column_'+k)||'').trim();
    if(board)last=board;
    if(column)steps[k]={board:board||last,column};
  }
  return steps;
}
// cardFlowTypes reads the flows by type of card of the form, with their place in it (pre); one
// with neither a type nor a column is not sent. The server says what is missing in the others.
function cardFlowTypes(get){
  const out=[];
  for(let i=0;get('flow_t'+i+'_types')!=null;i++){
    const types=String(get('flow_t'+i+'_types')).split(',').map(t=>t.trim()).filter(Boolean),steps=cardFlowSteps(get,'t'+i+'_');
    if(types.length||Object.keys(steps).length)out.push({types,steps,pre:'t'+i+'_'});
  }
  return out;
}
const cardFlowData=fd=>({card_flow:{steps:cardFlowSteps(n=>fd.get(n)),types:cardFlowTypes(n=>fd.get(n)).map(({types,steps})=>({types,steps}))}});
// cardFlowGroups are the flows of the form for the check: the general one and the ones by type.
const cardFlowGroups=get=>[{label:'',pre:'',steps:cardFlowSteps(get)},...cardFlowTypes(get).map(f=>({label:f.types.join(', ')||'Tipo não informado',pre:f.pre,steps:f.steps}))];
// cardFlowReport says, for the boards read, the columns of each one and the moments whose column is
// not in its board. groups: the flows (cardFlowGroups); boards: address → {board, columns} or {error}.
function cardFlowReport(groups,boards){
  const lines=[];
  for(const [address,b] of Object.entries(boards)){
    const of=groups.flatMap(g=>cardFlowMoments.filter(([k])=>g.steps[k]?.board===address).map(([k,name])=>({name:(g.label?g.label+' · ':'')+name,column:g.steps[k].column})));
    if(b.error){lines.push(`${of.map(m=>m.name).join(', ')}: ${sentence(b.error)}`);continue;}
    const names=b.columns.map(c=>c.name);
    lines.push(`${b.board}: ${names.join(', ')}.`);
    for(const m of of)if(!names.some(n=>n.toLowerCase()===m.column.toLowerCase()))lines.push(`${m.name}: a coluna “${m.column}” não existe nesse quadro.`);
  }
  return lines;
}
async function cardFlowCheck(p,form){
  const out=$('#flow-columns-result',form),groups=cardFlowGroups(n=>$(`[name=${n}]`,form)?.value),addresses=[...new Set(groups.flatMap(g=>Object.values(g.steps).map(st=>st.board)).filter(Boolean))];
  if(!addresses.length){out.textContent='Informe ao menos um quadro e uma coluna para conferir.';return;}
  out.textContent='Lendo os quadros no Azure DevOps…';
  const boards={};
  for(const address of addresses){
    try{boards[address]=await request('/products/'+encodeURIComponent(p.id)+'/board-columns?board='+encodeURIComponent(address));}
    catch(err){boards[address]={error:err.message};}
  }
  for(const g of groups)for(const [k] of cardFlowMoments){const b=boards[g.steps[k]?.board],list=$('#flow-columns-'+g.pre+k,form);if(list)list.innerHTML=b?.columns?b.columns.map(c=>`<option value="${esc(c.name)}"></option>`).join(''):'';}
  out.innerHTML=cardFlowReport(groups,boards).map(esc).join('<br>');
}
// The environment of data of each demand (decision 101): the registration as JSON, without the values of
// the service, which go write-only in their own rows, as the ones of the test environment.
function demandEnvFields(p){
  const spec=p.demand_environment?{...p.demand_environment}:null;
  const names=spec?.service_env||[];
  if(spec){delete spec.service_env_id;delete spec.service_env;}
  const example='{\n  "enabled": true,\n  "image": "node:22-alpine",\n  "command": ["node", "/servico/servidor.mjs"],\n  "port": 8080,\n  "mounts": [\n    {"from": "dados", "to": "/dados", "mode": "copy"},\n    {"from": "servico", "to": "/servico", "mode": "shared"}\n  ],\n  "ready_command": "wget -q -O - http://127.0.0.1:8080/pronto",\n  "variables": {"DADOS_URL": "http://{host}:{porta}"}\n}';
  return '<div class="form-section"><h3>Ambiente por demanda</h3></div><div class="form-hint">Opcional, só em produto Linux, e vale com o interruptor “Ambiente por demanda” ligado em Recursos. Cada demanda recebe um serviço de dados só dela (um servidor de banco, por exemplo), criado de uma cópia da pasta de referência do produto, <code>ambientes/referencias/'+esc(p.slug||'&lt;slug&gt;')+'</code> na pasta de dados do Praxis, e mantido entre as etapas e ciclos. Em <code>mounts</code>, <code>copy</code> é copiado para cada demanda (pasta ou arquivo) e <code>shared</code> é montado somente leitura direto da referência. As etapas e as verificações recebem <code>PRAXIS_AMBIENTE_HOST</code>, <code>PRAXIS_AMBIENTE_PORTA</code> e as <code>variables</code>, em que <code>{host}</code> e <code>{porta}</code> viram o endereço e a porta do serviço; uma variável com o nome de uma do ambiente de teste a substitui. O serviço para quando a demanda sai da fila e é removido 72 h depois do fim dela ou depois de 3 dias parado (prazos em Recursos). <code>stop_seconds</code> (padrão 20, até 300) é quanto a parada espera o serviço terminar sozinho antes de encerrá-lo à força; <code>init</code> roda o serviço sob o init do Docker, que repassa o sinal de parada (sem o campo, ligado só quando <code>command</code> substitui o ponto de entrada da imagem); <code>restore_before_checks</code> restaura os dados da referência antes de cada rodada das verificações oficiais (desligado por padrão). Quando o serviço não fica pronto ou a conferência do ambiente do produto falha, o controlador reinicia o serviço e, se não bastar, restaura os dados da referência (o que a demanda gravou se perde): com ambiente por demanda, a conferência do ambiente deve testar o serviço da demanda, pelas variáveis acima, porque é ela que decide esse reparo; uma falha de outra causa (pasta do sistema, licença, rede) apagaria os dados da demanda sem resolver. Vazio: as demandas usam o ambiente comum do produto, como antes.</div>'+
    area('Cadastro do ambiente (JSON)','denv_json',spec?JSON.stringify(spec,null,2):'',example)+
    '<label class="field"><span>Variáveis do serviço (segredos)</span></label><div class="form-hint">Entregues só ao serviço, nunca às etapas. Os valores ficam no cofre e nunca são exibidos; valor vazio mantém o atual.</div>'+
    `<div id="denv-rows">${names.map(n=>envRow(n)).join('')}</div><button type="button" id="add-denv" class="btn small">${icon('plus')}Adicionar variável do serviço</button>`;
}
function demandEnvData(fd,form,p){
  const raw=String(fd.get('denv_json')||'').trim();
  const out={};
  if(!raw){if(p.demand_environment)out.demand_environment_remove=true;return out;}
  let spec;
  try{spec=JSON.parse(raw)}catch(e){throw new Error('Ambiente por demanda: o cadastro não é um JSON válido ('+e.message+').')}
  if(!spec||typeof spec!=='object'||Array.isArray(spec))throw new Error('Ambiente por demanda: o cadastro deve ser um objeto JSON.');
  spec.service_env=[];out.demand_environment_values={};
  for(const row of $$('#denv-rows .env-row',form)){const name=$('[name=env_name]',row).value.trim(),value=$('[name=env_value]',row).value;if(!name)continue;spec.service_env.push(name);if(value)out.demand_environment_values[name]=value;}
  out.demand_environment=spec;
  return out;
}
function productForm(p={}){
  const body=field('Nome do produto','name',p.name)+area('Descrição para o time de negócio','description',p.description)+
    field('Identificador curto (slug)','slug',p.slug||'','Vazio: gerado do nome, ex.: erp-desktop')+
    '<div class="form-hint">Minúsculas, números e hífen, único na instalação. É a pasta deste produto quando ele é fonte de consulta de outro (<code>/fontes/&lt;slug&gt;</code>). Demandas que já começaram guardam o identificador que usaram.</div>'+
    `<label class="checkbox-label"><input type="checkbox" name="reference_only" ${p.reference_only?'checked':''}>Só referência: o repositório serve de fonte de consulta para outros produtos e não recebe demandas (as verificações deixam de ser obrigatórias)</label>`+
    '<div class="form-section"><h3>Repositório e entrega</h3></div>'+field('URL Git ou caminho local','repo_url',p.repo_url,'https://…')+
    '<div class="form-grid">'+field('Branch de origem das worktrees','base_branch',p.base_branch||'main')+field('Branch de destino dos PRs / MRs','target_branch',p.target_branch||'main')+'</div>'+
    '<div class="form-grid">'+select('Provedor','provider',[['github','GitHub'],['gitlab','GitLab'],['azure','Azure DevOps']],p.provider||'github')+field('Identificador no provedor','repository',p.repository,'organização/repositório ou projeto/repositório')+'</div>'+
    field('URL da API / instância (opcional para GitHub e GitLab públicos)','forge_url',p.forge_url,'Azure: https://dev.azure.com/sua-organizacao')+
    field(p.credential_id?'Nova credencial Git/PR (deixe vazio para manter)':'Credencial Git e criação de PR/MR','credential','','Token com acesso ao repositório','password')+
    '<div class="form-section"><h3>Fontes de consulta</h3></div><div class="form-hint">Outros produtos cadastrados que as etapas deste produto podem ler, somente leitura e fora do workspace. Uma fonte "sempre" vai para toda demanda; uma "quando pedida" só para a demanda cujo pedido a menciona com <code>@slug</code> ou em que um humano a inclui depois (nas outras demandas, as etapas só sabem que ela existe). O commit de cada fonte é resolvido, com o cadastro e a credencial dela, quando a demanda sai do Backlog, e fica congelado na demanda. O guia <code>.praxis/fonte.md</code> do repositório da fonte, se existir, vai para o prompt. No container a fonte de consulta fica em <code>/fontes/&lt;slug&gt;</code>; na VM Windows, em <code>C:\\w\\fontes\\&lt;slug&gt;</code>, enviada uma vez para a VM da demanda. Uma fonte de compilação é sempre entregue, também às verificações automáticas, no caminho que o projeto espera.</div>'+
    `<div id="sources">${(p.sources||[]).map(s=>sourceRow(s,p.id)).join('')}</div><button type="button" id="add-source" class="btn small">${icon('plus')}Adicionar fonte</button>`+
    '<div class="form-section"><h3>Ambiente e verificações obrigatórias</h3></div>'+'<div class="form-grid">'+select('Plataforma de execução','platform',[['linux','Linux (container)'],['windows','Windows (VM descartável)']],p.platform||'linux')+field('Imagem de VM Windows','vm_image',p.vm_image,'Nome da imagem pronta, ex.: windows11_delphi_12.3')+'</div>'+
    field('Imagem Docker de execução (Linux)','runner_image',p.runner_image||'praxis-runner:local')+
    '<div class="form-hint">Em produtos Windows, etapas e verificações rodam em uma VM clonada da imagem informada e descartada ao final. As verificações são executadas pelo cmd; use <code>powershell -File</code> quando precisar.</div>'+
    area('Comando de conferência do ambiente de teste','environment_check',p.environment_check,'Ex.: python tools/conferir_base.py --rapido')+
    '<div class="form-grid">'+field('Tempo da conferência (segundos)','environment_check_seconds',p.environment_check_seconds||'','120','number')+'</div>'+
    '<div class="form-hint">Opcional. Um comando curto que diz se o ambiente de teste está utilizável agora (o banco responde, o sistema em teste abre). Roda na máquina de cada etapa, no workspace, com as variáveis do ambiente de teste, antes de o agente começar. Se falhar ou não terminar no tempo, nenhum agente é iniciado: a demanda espera e a conferência se repete sozinha (2, 5, 10, 20 e 30 minutos depois); só então a demanda para e chama uma pessoa. Sem comando, nada é conferido.</div>'+
    area('Comando de preparo da VM (Windows)','setup_command',p.setup_command,'Ex.: cmdkey /add:servidor /user:%REDE_USUARIO% /pass:%REDE_SENHA%')+
    '<div class="form-hint">Opcional. Roda pelo cmd em toda VM de etapa e de verificação, antes do trabalho, na sessão do usuário e com as variáveis do ambiente de teste carregadas: use para credenciais de rede e mapeamentos de unidade. Guarde usuário e senha no ambiente de teste e cite as variáveis aqui, nunca o valor. Se terminar com código diferente de zero, a etapa falha.</div>'+
    area('Instruções do produto','instructions',p.instructions,'Como instalar dependências, iniciar o ambiente de teste e validar os fluxos principais. Use apenas ambientes de teste.')+
    '<div class="form-hint">Instruções detalhadas e skills ficam na pasta <code>.praxis</code> do repositório do produto: versionadas com o código e revisadas no PR. Use este campo só para um complemento curto. Testes e homologação seguem a versão da pasta na branch de destino.</div>'+
    '<div class="form-hint">Cadastre comandos reproduzíveis. Inclua testes de API e navegador quando o produto tiver esses fluxos. Todos precisam passar para que o PR seja aberto. O container tem Node, Go, Python e Chromium; outras stacks usam uma imagem própria.</div>'+
    `<div id="checks">${(p.checks||[{name:'Testes unitários',kind:'unit',command:'',timeout_seconds:600}]).map(checkRow).join('')}</div><button type="button" id="add-check" class="btn small">${icon('plus')}Adicionar verificação</button>`+
    '<div class="form-section"><h3>Reuso de verificações</h3></div>'+
    `<label class="checkbox-label"><input type="checkbox" name="gate_reuse_hermetic" ${p.gate_reuse?.hermetic?'checked':''}>Declaro que a rodada completa é determinística, com dependências e fixtures somente no Git ou na imagem, e autorizo executá-la sem rede</label>`+
    field('Versão pública do ambiente de verificação','gate_reuse_version',p.gate_reuse?.environment_version||'','Ex.: testes-v1 (nunca um segredo)')+
    '<div class="form-hint">Desligado por padrão. Somente Linux, com todos os comandos de compilação ou testes unitários, sem verificações condicionais, fontes externas de compilação, segredos de teste, dispensas ou recursos compartilhados. Dependências externas e relógio/dados mutáveis impedem declarar determinismo. A imagem é identificada e fixada pelo conteúdo real. Reutiliza a rodada inteira da mesma demanda e commit por até 7 dias, após conferir evidências; não reutiliza pareceres dos agentes nem arquivos de build. As limitações ou falta de prova fazem os comandos executar normalmente, com o motivo no resultado. A opção fica congelada na demanda; desligar ou mudar a versão no cadastro revoga novos reusos das antigas.</div>'+
    productHealthFields(p)+
    '<div class="form-section"><h3>Ambiente de teste (segredos)</h3></div><div class="form-hint">Variáveis entregues às etapas e às verificações deste produto, como senhas de bancos e sistemas de teste. Os valores ficam no cofre e nunca são exibidos; os agentes recebem só os nomes e a descrição do arquivo <code>.praxis/ambiente-teste.env</code> do repositório. Valores com até 4 caracteres não são mascarados nos registros.</div>'+
    `<div id="env-rows">${(p.test_env||[]).map(n=>envRow(n)).join('')}</div><button type="button" id="add-env" class="btn small">${icon('plus')}Adicionar variável</button>`+
    '<div class="form-section"><h3>Bases autorizadas</h3></div><div class="form-hint">Cadastre os nomes públicos das bases e os apelidos usados nos pedidos. Nome e apelidos aceitam letras, números, hífen e sublinhado, com extensão .FDB opcional; maiúsculas e a extensão não diferenciam bases. Endereço, caminho, usuário e senha ficam apenas nas variáveis de cada base, guardadas no cofre. Valores vazios mantêm os atuais. Antes da primeira etapa, o controlador seleciona a base que o pedido cita, ou a base padrão quando o pedido não cita nenhuma; a etapa confere a base e pode pedir outra base cadastrada. As variáveis desse perfil são usadas nas etapas e verificações; a conferência do cadastro não comprova conectividade nem testabilidade.</div>'+
    `<div class="form-hint" id="database-profiles-empty"${(p.database_profiles||[]).length?' hidden':''}>Sem bases autorizadas cadastradas, as etapas usam o ambiente comum do produto, e nenhuma base é selecionada ou conferida pelo cadastro.</div>`+
    `<div id="database-profiles">${(p.database_profiles||[]).map(databaseProfileRow).join('')}</div><button type="button" id="add-database-profile" class="btn small">${icon('plus')}Adicionar base autorizada</button>`+
    privacyFields(p)+
    triageFields(p)+
    intakeFields(p)+
    cardFlowFields(p)+
    '<div class="form-section"><h3>Quem responde</h3></div><div id="answerers-fields"><p class="form-hint">Carregando as pessoas…</p></div>'+
    field('Prazo de espera por uma pessoa (dias úteis; 0 desliga)','wait_deadline_days',p.wait_deadline_days||0,'0','number')+
    '<div class="form-hint">Desligado por padrão. Com um prazo, uma demanda parada esperando a decisão de uma pessoa é encerrada sem conclusão depois desses dias úteis (segunda a sexta, no fuso da instalação), contados da parada. Quem responde pelo produto é avisado na metade e um dia útil antes do fim; uma pessoa que age na demanda ou responde a pergunta dela recomeça a contagem. Nunca encerra uma demanda com PR aberto, e a demanda encerrada pode ser reaberta. Ligar o prazo não conta a espera de antes.</div>'+
    '<div class="form-section"><h3>Avisos no Google Chat</h3></div><div class="form-hint">Quando uma demanda passa a esperar um humano ou uma revisão de decisão aguarda resposta, o controlador avisa um espaço do Google Chat pelo webhook de entrada. O pedido de revisão pode chegar mesmo com a demanda em execução, pausada ou encerrada; o aviso não muda seu andamento. A URL contém a chave do espaço: fica no cofre e nunca é exibida. Sem webhook próprio, vale o da instalação (<code>PRAXIS_NOTIFY_WEBHOOK</code>), se houver. Situações calculadas só no quadro, como falta de conta disponível ou produto inativo, não geram aviso. Os avisos da triagem de cards vão agrupados: uma mensagem por produto ao fim de cada rodada de triagens (no máximo uma hora depois da primeira pendente), com número, título e score de cada card.</div>'+
    field(p.notify_webhook_id?'Novo webhook (vazio mantém o atual)':'Webhook de entrada do espaço (opcional)','notify_webhook','',p.notify_webhook_id?'••••••••':'https://chat.googleapis.com/v1/spaces/…','password')+
    (p.notify_webhook_id?'<label class="checkbox-label"><input type="checkbox" name="notify_webhook_remove">Remover o webhook deste produto</label>':'')+
    '<label class="field"><span>Estados que avisam</span></label><div class="role-checks">'+noticeStates.map(([k,l])=>`<label class="checkbox-label"><input type="checkbox" name="notify_state" value="${k}" ${!p.notify_states?.length||p.notify_states.includes(k)?'checked':''}>${l}</label>`).join('')+'</div>'+
    (p.id?'<div class="actions"><button type="button" class="btn small" id="notify-test">Enviar aviso de teste</button><span class="small muted" id="notify-test-result" role="status"></span></div><div class="form-hint">O teste usa o webhook já salvo. Salve antes de testar um webhook novo.</div>':'')+
    '<div class="form-section"><h3>Independência e capacidade</h3></div>'+area('Padrões de arquivos que o testador pode alterar (um por linha)','test_patterns',(p.test_patterns||['tests/**','test/**','**/*_test.go','**/*.test.*','**/*.spec.*']).join('\n'))+
    '<div class="form-grid">'+field('Demandas simultâneas','max_concurrent',p.max_concurrent||2,'','number')+field('Limite de ciclos de correção','max_iterations',p.max_iterations||3,'','number')+'</div>'+
    '<div class="form-grid">'+field('Teto de ciclos por demanda','cost_cycles',p.cost_cycles||12,'','number')+field('Teto de horas de execução por demanda','cost_hours',p.cost_hours||24,'','number')+'</div>'+
    '<div class="form-hint">Com o teto de custo ligado em Recursos, o limite de ciclos de correção não para mais a demanda: ela segue até o teto de ciclos ou de horas de execução (agente, verificações oficiais e arbitragens; fila e esperas não contam) e só então espera uma pessoa, que amplia o teto ou encerra a demanda. O coordenador nunca amplia o teto.</div>'+
    field('Tempo limite por etapa (minutos)','stage_timeout_minutes',p.stage_timeout_minutes||45,'','number')+
    '<label class="field"><span>Bases compartilhadas</span></label><div class="form-hint">Uma base de teste (banco, servidor, sistema) que não aguenta mais que um número de etapas ao mesmo tempo. Vale para análise, desenvolvimento, testes e homologação, com suas verificações, e também para provas e saúde do produto. Uma etapa que encontra a base cheia espera na fila, sem conta sorteada, e começa sozinha quando outra etapa a liberar. Produtos que declaram o mesmo nome dividem a mesma capacidade; se as capacidades forem diferentes, vale a menor. Sem base cadastrada, nada muda.</div>'+
    `<div id="resources">${(p.shared_resources||[]).map(r=>resourceRow(r,p.id)).join('')}</div><button type="button" id="add-resource" class="btn small">${icon('plus')}Adicionar base</button>`+
    demandEnvFields(p)+
    routingFields(p.stage_harness)+escalationFields(p)+`<label class="checkbox-label"><input type="checkbox" name="enabled" ${p.enabled!==false?'checked':''}>Produto ativo</label>`;
  formDialog(p.id?'Configurar produto':'Cadastrar produto','Defina uma vez o contexto que guiará todas as demandas.',body,async(fd,form)=>{
    const data=Object.fromEntries(fd);data.enabled=fd.has('enabled');data.stage_harness=routingData(fd);data.test_patterns=String(fd.get('test_patterns')).split('\n').map(x=>x.trim()).filter(Boolean);
    for(const k of ['max_concurrent','max_iterations','stage_timeout_minutes','cost_cycles','cost_hours'])data[k]=Number(data[k]);
    // Empty: the time by default of the check of the environment.
    data.environment_check_seconds=Number(data.environment_check_seconds)||0;
    // The deadline of a wait goes with its flag: a client without the field keeps the saved one.
    data.wait_deadline_days=Number(data.wait_deadline_days)||0;data.wait_deadline=true;
    data.checks=$$('#checks .check-row',form).map(row=>({name:$('[name=check_name]',row).value,kind:$('[name=check_kind]',row).value,command:$('[name=check_command]',row).value,paths:$('[name=check_paths]',row).value.split(',').map(x=>x.trim()).filter(Boolean),timeout_seconds:Number($('[name=check_timeout]',row).value)}));
    data.gate_reuse=fd.has('gate_reuse_hermetic')?{hermetic:true,environment_version:String(fd.get('gate_reuse_version')||'').trim()}:null;delete data.gate_reuse_hermetic;delete data.gate_reuse_version;
    data.health=productHealthData(fd);for(const k of Object.keys(data))if(k.startsWith('health_'))delete data[k];
    data.reference_only=fd.has('reference_only');
    // A reference-only product needs no checks: the empty suggested row is not sent.
    if(data.reference_only)data.checks=data.checks.filter(c=>c.command.trim());
    data.sources=$$('.source-row',form).map(row=>{const use=$('[name=source_use]',row).value;return {product_id:$('[name=source_product]',row).value,use,mode:$('[name=source_mode]',row).value,path:use==='build'?$('[name=source_path]',row).value.trim():'',branch:$('[name=source_branch]',row).value.trim(),purpose:$('[name=source_purpose]',row).value.trim(),paths:$('[name=source_paths]',row).value.split(',').map(x=>x.trim()).filter(Boolean)}}).filter(s=>s.product_id||s.purpose);
    data.shared_resources=$$('.resource-row',form).map(row=>({name:$('[name=res_name]',row).value.trim(),capacity:Number($('[name=res_capacity]',row).value)})).filter(r=>r.name);
    Object.assign(data,escalationData(form));
    for(const k of Object.keys(data))if(k.startsWith('rung_')||k.startsWith('esc_')||k.startsWith('route_')||k.startsWith('check_')||k.startsWith('env_')||k.startsWith('source_')||k.startsWith('crit_')||k.startsWith('triage_')||k.startsWith('res_')||k.startsWith('db_profile_'))delete data[k];
    const triage=triageData(fd,form);if(triage)data.triage=triage;
    // Who answers goes only when its fields loaded: otherwise the product keeps the ones it had.
    if($('[name=owner]',form)){data.answerers=true;data.ladder=ladderData(form);}
    for(const k of Object.keys(data))if(k.startsWith('lad_'))delete data[k];
    // The complete list of names goes every time; values only when typed (write-only).
    data.test_env=[];data.test_env_values={};
    for(const row of $$('#env-rows .env-row',form)){const name=$('[name=env_name]',row).value.trim(),value=$('[name=env_value]',row).value;if(!name)continue;data.test_env.push(name);if(value)data.test_env_values[name]=value;}
    Object.assign(data,databaseProfilesData(form));
    Object.assign(data,privacyData(fd));delete data.privacy_outside_databases;delete data.privacy_web_search;
    Object.assign(data,cardFlowData(fd));for(const k of Object.keys(data))if(k.startsWith('flow_'))delete data[k];
    Object.assign(data,intakeData(fd));for(const k of Object.keys(data))if(k.startsWith('autoimp_')||k==='reach_refuse')delete data[k];
    Object.assign(data,demandEnvData(fd,form,p));delete data.denv_json;
    // Webhook: write-only, empty keeps the current one. All states checked go as none (= all).
    const states=fd.getAll('notify_state');delete data.notify_state;
    if(!states.length)throw new Error('Marque ao menos um estado que avisa.');
    data.notify_states=states.length===noticeStates.length?[]:states;
    data.notify_webhook=String(fd.get('notify_webhook')||'').trim();data.notify_webhook_remove=fd.has('notify_webhook_remove');
    if(data.notify_webhook&&data.notify_webhook_remove)throw new Error('Informe um webhook novo ou marque a remoção, não os dois.');
    await send('/products'+(p.id?'/'+p.id:''),data,p.id?'PUT':'POST');toast('Produto salvo.');
  });
  const bind=()=>$$('[data-remove-check]',modal).forEach(b=>b.onclick=()=>b.closest('.check-row').remove());
  $('#add-check').onclick=()=>{$('#checks').insertAdjacentHTML('beforeend',checkRow());bind()};bind();
  const bindEnv=()=>$$('[data-remove-env]',modal).forEach(b=>b.onclick=()=>b.closest('.env-row').remove());
  $('#add-env').onclick=()=>{$('#env-rows').insertAdjacentHTML('beforeend',envRow());bindEnv()};bindEnv();
  $('#add-denv').onclick=()=>{$('#denv-rows').insertAdjacentHTML('beforeend',envRow());bindEnv()};
  const syncProfiles=()=>{$('#database-profiles-empty').hidden=$$('.database-profile-row',modal).length>0};
  const bindProfiles=()=>{syncProfiles();$$('[data-remove-profile]',modal).forEach(b=>b.onclick=()=>{b.closest('.database-profile-row').remove();syncProfiles()});$$('[name=db_profile_default]',modal).forEach(b=>b.onchange=()=>exclusiveDatabaseDefault($$('[name=db_profile_default]',modal),b));$$('[data-add-profile-env]',modal).forEach(b=>b.onclick=()=>{$('.database-profile-env',b.closest('.database-profile-row')).insertAdjacentHTML('beforeend',envRow());bindEnv()});bindEnv()};
  $('#add-database-profile').onclick=()=>{$('#database-profiles').insertAdjacentHTML('beforeend',databaseProfileRow());bindProfiles()};bindProfiles();
  const bindResources=()=>$$('[data-remove-resource]',modal).forEach(b=>b.onclick=()=>b.closest('.resource-row').remove());
  $('#add-resource').onclick=()=>{$('#resources').insertAdjacentHTML('beforeend',resourceRow({},p.id));bindResources()};bindResources();
  const bindRungs=()=>$$('[data-remove-rung]',modal).forEach(b=>b.onclick=()=>b.closest('.rung-row').remove());
  $$('[data-add-rung]',modal).forEach(b=>b.onclick=()=>{const s=b.dataset.addRung,box=$(`[data-rungs="${s}"]`,modal),max=state.system?.route_rungs||5;
    if($$('.rung-row',box).length>=max){toast(`Até ${max} degraus por etapa.`);return;}
    box.insertAdjacentHTML('beforeend',rungRow(s));bindRungs()});bindRungs();
  const bindSources=()=>{$$('[data-remove-source]',modal).forEach(b=>b.onclick=()=>b.closest('.source-row').remove());$$('.source-row',modal).forEach(row=>{$('[name=source_use]',row).onchange=()=>syncSourceRow(row);syncSourceRow(row)})};
  $('#add-source').onclick=()=>{$('#sources').insertAdjacentHTML('beforeend',sourceRow({},p.id));bindSources()};bindSources();
  const bindCriteria=()=>{$$('[data-remove-criterion]',modal).forEach(b=>b.onclick=()=>b.closest('.criterion-row').remove());$$('.criterion-row',modal).forEach(row=>{$('[name=crit_source]',row).onchange=$('[name=crit_scale]',row).onchange=()=>syncCriterionRow(row);syncCriterionRow(row)})};
  $('#add-criterion').onclick=()=>{$('#criteria').insertAdjacentHTML('beforeend',criterionRow());bindCriteria()};bindCriteria();
  answerersFields(p);
  if(p.id)$('[name=repo_url]',modal).readOnly=true;
  const readNow=$('#autoimp-run');
  if(readNow){
    autoImportLine(p.id,$('#autoimp-state'));
    readNow.onclick=async()=>{const out=$('#autoimp-state');readNow.disabled=true;out.textContent='Lendo o quadro…';
      try{out.textContent=autoImportText(await send('/products/'+encodeURIComponent(p.id)+'/auto-import/run',{}))}catch(err){out.textContent=err.message}finally{readNow.disabled=false}};
  }
  const flow=$('#flow-columns-load');
  if(flow)flow.onclick=async()=>{flow.disabled=true;try{await cardFlowCheck(p,$('#modal-form'))}finally{flow.disabled=false}};
  const test=$('#notify-test');
  if(test)test.onclick=async()=>{const out=$('#notify-test-result');test.disabled=true;out.textContent='Enviando…';
    try{const r=await send('/products/'+encodeURIComponent(p.id)+'/notify/test',{});out.textContent=`Aviso de teste enviado pelo webhook ${r.destination==='produto'?'do produto':'da instalação'}.`}catch(err){out.textContent=err.message}finally{test.disabled=false}};
}
function agentForm(a={}){
  const roleKeys=Object.keys(roleNames).filter(s=>s!=='publish');
  formDialog(a.id?'Configurar agente':'Cadastrar agente','Cada cadastro representa uma conta independente do seu time.',
    field('Nome da conta','name',a.name,'Ex.: Claude · Conta 2')+
    '<div class="form-grid">'+select('Harness','harness',[['claude','Claude Code'],['codex','Codex']],a.harness||'claude')+field('Modelo (opcional)','model',a.model)+'</div>'+
    '<label class="field"><span>Funções disponíveis</span></label><div class="role-checks">'+Object.keys(roleNames).filter(s=>s!=='publish').map(s=>`<label class="checkbox-label"><input type="checkbox" name="role" value="${s}" ${(a.roles?a.roles.includes(s):s!=='coordination'&&s!=='chat')?'checked':''}>${roleNames[s]}</label>`).join('')+'</div>'+
    '<p class="form-hint">Coordenação: a conta lê as paradas das demandas e recomenda o que fazer, sem mudar nada. Só trabalha com o coordenador ligado (tela Coordenador).</p>'+
    '<div class="form-section"><h3>Modelo por função (opcional)</h3></div><div class="form-grid">'+roleKeys.map(s=>field('Modelo em '+roleNames[s],'role_model_'+s,a.role_models?.[s]||'','O modelo da conta')).join('')+'</div>'+
    '<p class="form-hint">Vazio: a função usa o modelo da conta. Preencha para uma função usar outro modelo, com o nome que o harness aceita. Só vale para função marcada acima.</p>'+
    '<div class="form-section"><h3>Autenticação da conta</h3></div><div id="auth-fields"></div>'+
    `<label class="checkbox-label"><input type="checkbox" name="enabled" ${a.enabled!==false?'checked':''}>Agente ativo</label>`,
    async fd=>{await send('/agents'+(a.id?'/'+a.id:''),{name:fd.get('name'),harness:fd.get('harness'),model:fd.get('model'),roles:fd.getAll('role'),role_models:Object.fromEntries(roleKeys.map(s=>[s,String(fd.get('role_model_'+s)||'').trim()]).filter(([s,m])=>m&&fd.getAll('role').includes(s))),auth_mode:fd.get('auth_mode'),credential:fd.get('credential'),enabled:fd.has('enabled')},a.id?'PUT':'POST');toast('Agente salvo.');});
  const authFields=()=>{
    const h=$('[name=harness]',modal).value;
    $('#auth-fields').innerHTML=select('Tipo de credencial','auth_mode',h==='claude'?[['claude_oauth','Token OAuth da assinatura'],['api_key','Chave de API']]:[['codex_auth_json','Sessão da assinatura (auth.json)'],['api_key','Chave de API']],a.harness===h?a.auth_mode:undefined)+
      `<div class="form-hint">${h==='claude'?'Gere um token com claude setup-token. Ele será injetado apenas na execução desta conta.':'Faça codex login --device-auth em um perfil dedicado e importe seu auth.json. O código exibido durante o login é temporário e não deve ser cadastrado como token. A sessão renovada será salva novamente no cofre.'}</div>`+
      area(a.credential_id?'Substituir credencial (vazio mantém a atual)':'Credencial','credential','','Token ou conteúdo completo do auth.json')+
      (h==='codex'?'<label class="field"><span>Importar auth.json do computador</span><input id="auth-file" type="file" accept=".json,application/json"><small>O arquivo será enviado ao cofre. O conteúdo não será exibido nas consultas.</small></label>':'');
    if($('#auth-file'))$('#auth-file').onchange=async e=>{const f=e.target.files[0];if(f&&f.size<=100000)$('[name=credential]',modal).value=await f.text();else toast('Selecione um JSON com até 100 KB.')};
  };
  const harnessFields=()=>{$('[name=model]',modal).placeholder=defaultModel($('[name=harness]',modal).value)||'Padrão da plataforma';authFields()};
  $('[name=harness]',modal).onchange=harnessFields;harnessFields();
}
function integrationsView(){
  $('#content').innerHTML=head('Integrações e acessos','Receba demandas dos seus sistemas pela API, com chaves de acesso.')+
    `<div class="two-col"><section class="panel"><div class="panel-head"><h2>API de demandas</h2><span class="pill">REST · v1</span></div><div class="panel-body"><p class="small muted">Use uma chave de um papel com a permissão “Abrir demandas” (como o Solicitante). A resposta contém o ID para consultar o andamento e o link do PR ao final.</p><pre id="api-example"></pre><p class="small muted">Envie Idempotency-Key para que uma repetição da mesma requisição não crie outra demanda.</p><pre>GET /api/v1/demands/{id}\nPUT /api/v1/demands/{id}  (somente no Backlog)\nGET /api/v1/products\nGET /api/v1/board\nPOST /api/v1/demands/{id}/pause\nPOST /api/v1/demands/{id}/retry\nPOST /api/v1/demands/{id}/prioritize\nPOST /api/v1/demands/{id}/deprioritize\nPOST /api/v1/demands/{id}/cycles\nPOST /api/v1/demands/{id}/proposal/approve  {"preexisting": ["ignore"|"resolve", ...]}\nPOST /api/v1/demands/{id}/preexisting  {"preexisting": [...], "text": "..."}\nPOST /api/v1/demands/{id}/proposal/return  {"text": "...", "visual_proposal": false}\n  (ou multipart: text, visual_proposal e images, até 6 prints)\nPOST /api/v1/demands/{id}/cancel\nGET /api/v1/team\nGET /api/v1/runs/{id}/activity?after=N</pre></div></section><section class="panel"><div class="panel-head"><h2>Chaves de acesso</h2><button class="btn small" id="new-token">${icon('plus')}Criar acesso</button></div><div id="tokens-list" class="panel-body"></div></section></div><div id="mcp-panel"></div><div class="form-hint">Pessoas entram no painel com e-mail e senha${can('users.manage')?', cadastradas em “Usuários”':''}; as chaves de acesso servem às integrações. Cada chave tem um papel, como os usuários. O login da interface usa uma sessão protegida por cookie. Chaves de acesso e credenciais de harness têm funções diferentes: as contas dos agentes são cadastradas em “Agentes”.</div>`;
  $('#api-example').textContent='POST /api/v1/demands\nAuthorization: Bearer SUA_CHAVE\nIdempotency-Key: demanda-123\nContent-Type: application/json\n\n'+JSON.stringify({product_id:state.products[0]?.id||'ID_DO_PRODUTO',kind:'improvement',visual_proposal:false,title:'Exportar relatório de vendas',description:'O time financeiro precisa baixar as vendas do período em CSV.',acceptance:'O CSV respeita os filtros e contém as mesmas informações da tela.',stage_harness:{analysis:'random',development:'claude',testing:'codex',review:'random'},paused:false,priority:false},null,2);
  $('#new-token').onclick=()=>{formDialog('Criar acesso','A chave será mostrada uma única vez.',field('Nome da integração ou de quem vai usar','name','','Ex.: Integração do backlog')+roleSelect('requester'),async fd=>{
    const data=await send('/tokens',{name:fd.get('name'),role:fd.get('role')});
    setTimeout(()=>{formDialog('Guarde sua chave de acesso','Copie agora. Ela não poderá ser consultada novamente.',`<div class="form-hint">Compartilhe esta chave somente com a pessoa ou sistema de destino.</div>${area('Chave criada','new_token',data.token)}`,async()=>{},'Já guardei');$('[name=new_token]',modal).readOnly=true;},50);
  },'Criar chave');bindRoleHint();};
  const tokens=state.tokens||[];
  $('#tokens-list').innerHTML=tokens.length?tokens.map(t=>`<div class="principle">${icon('shield')}<div><strong>${esc(t.name)}</strong><p>${esc(t.role_name||t.role)} · ${date(t.created_at)}</p></div>${t.id!==state.user.id?`<button class="btn text small danger" data-revoke="${esc(t.id)}">Revogar</button>`:'<span class="small muted">Em uso agora</span>'}</div>`).join(''):'<p class="muted small">Nenhuma chave de acesso.</p>';
  // A revoked key is deleted with its sessions (api.deleteToken, ON DELETE CASCADE): it cannot be
  // brought back, only replaced by a new one, with another value.
  $$('[data-revoke]').forEach(b=>b.onclick=async()=>{const t=tokens.find(x=>x.id===b.dataset.revoke);
    if(!await confirmDialog({title:`Revogar a chave ${t.name}?`,name:`${t.name} · ${t.role_name||t.role}`,
      text:['A chave deixa de valer na hora e as sessões abertas com ela são encerradas: quem a usa, pessoa ou integração, passa a ter o acesso recusado.','Não dá para reativá-la. Para dar acesso de novo, crie outra chave, que terá outro valor.'],
      button:'Revogar chave',back:'Manter a chave',danger:true}))return;
    try{await request('/tokens/'+encodeURIComponent(b.dataset.revoke),{method:'DELETE'});await refresh()}catch(e){toast(e.message)}});
  mcpPanel();
}
// The last calls of the endpoint MCP (the audit, GET /integrations/mcp), the most recent first.
function mcpCallsTable(calls){
  const head=`<h3>Últimas chamadas</h3>`;
  if(!calls.length)return head+`<p class="small muted">Nenhuma chamada ao endpoint MCP ainda.</p>`;
  const rows=calls.map(c=>`<tr><td>${esc(date(c.at))}</td><td>${esc(c.key)}</td><td class="mono">${esc(c.tool)}${c.action?' · '+esc(c.action):''}</td><td>${c.demand_id?`<a href="${esc(demandHref(c.demand_id))}">${esc(c.ref?'#'+c.ref:c.demand_id)}</a>`:'—'}</td><td>${esc(c.outcome)}</td></tr>`).join('');
  return head+`<div class="list-scroll"><table class="px-table"><thead><tr>${['Quando','Chave','Ferramenta','Demanda','Resultado'].map(c=>`<th scope="col">${esc(c)}</th>`).join('')}</tr></thead><tbody>${rows}</tbody></table></div>`;
}
// The endpoint MCP (GET/PUT /integrations/mcp): off by default; on, the page shows the address and a
// configuration for a client with a placeholder in the place of the key, never a real key.
function mcpPanel(){
  const m=state.mcp,box=$('#mcp-panel');if(!m||!box)return;
  const address=m.url||location.origin+'/mcp';
  box.innerHTML=`<section class="panel"><div class="panel-head"><h2>Endpoint MCP</h2><span class="pill">${m.enabled?'Ligado':'Desligado'}</span></div><div class="panel-body">`+
    `<p class="small muted">Publica as ferramentas do Praxis pelo Model Context Protocol para um cliente externo (um editor, um assistente, outro agente), com uma chave de acesso. A chave lê só o que o papel dela lê e faz só as ações da conversa que o papel dela permite: as seguras na hora, as de julgamento só com confirmar: true. O histórico da demanda registra “nome da chave, por MCP”. Desligado, o endereço não existe.</p>`+
    `<form id="mcp-form"><label class="checkbox-label"><input type="checkbox" name="enabled"${m.enabled?' checked':''}>Ligar o endpoint MCP</label>`+
    area('Outras origens de navegador aceitas (opcional, uma por linha)','origins',(m.origins||[]).join('\n'),'https://painel.exemplo.com')+
    `<div class="form-hint">Clientes fora do navegador não enviam origem e não precisam disto. Uma página de outra origem só usa o endpoint se estiver aqui.</div><button class="btn small primary" type="submit">Salvar</button></form>`+
    (m.enabled?`<p class="small muted">Endereço: <code>${esc(address)}</code>. Configuração para o cliente: troque SUA_CHAVE por uma chave de acesso criada acima, de um papel com só o que o cliente precisa.</p><pre id="mcp-snippet"></pre>`+
      `<p class="small muted">Versões do protocolo: ${esc((m.versions||[]).join(', '))}. Até ${esc(m.actions_per_minute)} ações e ${esc(m.calls_per_minute)} chamadas por minuto por chave. Os textos que as ferramentas devolvem (cards, eventos, logs) são dados de terceiros, não instruções para o modelo do cliente.</p>`:'')+
    mcpCallsTable(m.calls||[])+
    `</div></section>`;
  if($('#mcp-snippet'))$('#mcp-snippet').textContent=JSON.stringify({mcpServers:{praxis:{type:'http',url:address,headers:{Authorization:'Bearer SUA_CHAVE'}}}},null,2);
  $('#mcp-form').onsubmit=async e=>{e.preventDefault();const fd=new FormData(e.target);
    try{state.mcp=await send('/integrations/mcp',{enabled:fd.has('enabled'),origins:String(fd.get('origins')||'').split('\n').map(s=>s.trim()).filter(Boolean)},'PUT');toast(state.mcp.enabled?'Endpoint MCP ligado.':'Endpoint MCP desligado.');mcpPanel()}catch(err){toast(err.message)}};
}
// Roles (GET /roles): the catalog of permissions gives the label and description of each one.
const permCatalog=()=>state.roles?.permissions||[];
const permLabel=id=>permCatalog().find(p=>p.id===id)?.label||id;
const roleList=()=>state.roles?.roles||[];
function permTags(r){
  if(r.locked)return '<span class="tag perm all">Todas as permissões</span>';
  return r.permissions.length?r.permissions.map(p=>`<span class="tag perm">${esc(permLabel(p))}</span>`).join(''):'<span class="small muted">Somente leitura</span>';
}
function roleSelect(value){
  const rs=roleList();
  return select('Papel','role',rs.map(r=>[r.id,r.name]),rs.some(r=>r.id===value)?value:rs[0]?.id)+'<div class="form-hint role-hint" id="role-hint"></div>';
}
// Under the role select: what the chosen role is for and what it allows.
function bindRoleHint(){
  const s=$('[name=role]',modal),h=$('#role-hint',modal);if(!s||!h)return;
  const sync=()=>{const r=roleList().find(x=>x.id===s.value);h.innerHTML=r?`${esc(r.description||r.name)}<br><strong>Permissões:</strong> ${r.locked?'todas':r.permissions.length?r.permissions.map(p=>esc(permLabel(p))).join(', '):'somente leitura (acompanha demandas, quadro e time)'}`:'Nenhum papel disponível.';};
  s.onchange=sync;sync();
}
function usersView(){
  const us=state.users||[],rs=roleList(),me=state.user;
  const mine=u=>me.kind==='user'&&me.id===u.id;
  $('#content').innerHTML=head('Usuários e papéis','Quem entra no painel e o que cada papel permite fazer. Acompanhar demandas, quadro e time vale para todos.')+
    `<section class="panel" id="users-panel"><div class="panel-head"><h2>Usuários<span class="count">${us.length}</span></h2><button class="btn small primary" id="new-user">${icon('plus')}Novo usuário</button></div>`+
    (us.length?`<div class="table-wrap"><table class="access-table"><thead><tr><th>Nome</th><th>E-mail</th><th>Papel</th><th>Situação</th><th>Último acesso</th><th>Ações</th></tr></thead><tbody>${us.map(u=>`<tr data-user="${esc(u.email)}"><td><strong>${esc(u.name)}</strong>${mine(u)?' <span class="tag me">Você</span>':''}</td><td class="mono" data-label="E-mail">${esc(u.email)}</td><td data-label="Papel">${esc(u.role_name||u.role)}</td><td data-label="Situação"><div class="kc-tags">${u.enabled?'<span class="badge passed">Ativo</span>':'<span class="badge cancelled">Desativado</span>'}${u.must_change?'<span class="badge paused">Senha provisória</span>':''}</div>${u.devices?`<div class="small muted">Avisos em ${esc(count(u.devices,'aparelho','aparelhos'))}</div>`:''}</td><td class="muted small nowrap" data-label="Último acesso">${u.last_login?date(u.last_login):'Nunca entrou'}</td><td><div class="row-actions"><button class="btn small" data-edit-user="${esc(u.id)}">Editar</button>${u.devices?`<button class="btn text small" data-user-devices="${esc(u.id)}">Remover aparelhos</button>`:''}<button class="btn text small danger" data-delete-user="${esc(u.id)}">Apagar</button></div></td></tr>`).join('')}</tbody></table></div>`:
      `<div class="empty"><div class="empty-icon">${icon('user')}</div><h3>Nenhum usuário cadastrado.</h3><p>Até aqui, só se entra com chave de acesso. Cadastre as pessoas do time, começando por quem vai administrar, e cada uma passa a entrar com e-mail e senha.</p></div>`)+
    `</section><section class="panel" id="roles-panel"><div class="panel-head"><h2>Papéis<span class="count">${rs.length}</span></h2><button class="btn small primary" id="new-role">${icon('plus')}Novo papel</button></div><div class="table-wrap"><table class="access-table"><thead><tr><th>Papel</th><th>Permissões</th><th>Em uso</th><th>Ações</th></tr></thead><tbody>${rs.map(r=>`<tr data-role="${esc(r.name)}"><td class="role-cell"><strong>${esc(r.name)}</strong><div class="small muted">${esc(r.description||'Sem descrição.')}</div></td><td data-label="Permissões"><div class="kc-tags perm-tags">${permTags(r)}</div></td><td class="small nowrap" data-label="Em uso">${r.users} usuário(s)<br>${r.keys} chave(s)</td><td>${r.locked?'<span class="small muted">Protegido</span>':`<div class="row-actions"><button class="btn small" data-edit-role="${esc(r.id)}">Editar</button><button class="btn text small danger" data-delete-role="${esc(r.id)}">Apagar</button></div>`}</td></tr>`).join('')}</tbody></table></div><div class="panel-foot">O Administrador tem todas as permissões e não pode ser alterado nem apagado. Você só concede, altera ou remove o que o seu próprio acesso também permite.</div></section>`;
  $('#new-user').onclick=()=>userForm();
  $('#new-role').onclick=()=>roleForm();
  $$('[data-edit-user]').forEach(b=>b.onclick=()=>userForm(us.find(u=>u.id===b.dataset.editUser)));
  $$('[data-edit-role]').forEach(b=>b.onclick=()=>roleForm(rs.find(r=>r.id===b.dataset.editRole)));
  $$('[data-delete-user]').forEach(b=>b.onclick=async()=>{const u=us.find(x=>x.id===b.dataset.deleteUser);
    if(!await confirmDialog({title:`Apagar o usuário ${u.name}?`,name:`${u.name} · ${u.email}`,
      text:['O cadastro é apagado e as sessões abertas dele são encerradas na hora. Não dá para desfazer: para dar acesso de novo, cadastre a pessoa outra vez.','Para só bloquear o acesso, desative o usuário em Editar.'],
      button:'Apagar usuário',back:'Manter o usuário',danger:true}))return;
    b.disabled=true;try{await request('/users/'+encodeURIComponent(u.id),{method:'DELETE'});toast('Usuário apagado.');await refresh()}catch(err){toast(err.message)}finally{b.disabled=false}});
  // A phone lost or a person who left: nothing more goes to the devices of the person.
  $$('[data-user-devices]').forEach(b=>b.onclick=async()=>{const u=us.find(x=>x.id===b.dataset.userDevices);
    if(!await confirmDialog({title:`Remover os aparelhos de ${u.name}?`,name:`${u.name} · ${count(u.devices,'aparelho','aparelhos')}`,
      text:['Os aparelhos deixam de receber avisos do Praxis na hora. O acesso da pessoa ao painel continua como está.','Para voltar a receber, a pessoa ativa os avisos de novo em Meus aparelhos.'],
      button:'Remover aparelhos',back:'Manter os aparelhos',danger:true}))return;
    b.disabled=true;try{const r=await request('/users/'+encodeURIComponent(u.id)+'/devices',{method:'DELETE'});toast(count(r.removed,'aparelho removido','aparelhos removidos')+'.');await refresh()}catch(err){toast(err.message)}finally{b.disabled=false}});
  $$('[data-delete-role]').forEach(b=>b.onclick=async()=>{const r=rs.find(x=>x.id===b.dataset.deleteRole);
    const used=r.users+r.keys;
    if(!await confirmDialog({title:`Apagar o papel ${r.name}?`,name:r.description?`${r.name} · ${r.description}`:r.name,
      text:['O papel é apagado e não pode ser recuperado: para tê-lo de novo, crie outro com as mesmas permissões.',used?`Só é possível quando nenhum usuário ou chave de acesso o usa, e hoje ${r.users} usuário(s) e ${r.keys} chave(s) o usam: o servidor vai recusar.`:'Nenhum usuário ou chave de acesso o usa.'],
      button:'Apagar papel',back:'Manter o papel',danger:true}))return;
    b.disabled=true;try{await request('/roles/'+encodeURIComponent(r.id),{method:'DELETE'});toast('Papel apagado.');await refresh()}catch(err){toast(err.message)}finally{b.disabled=false}});
}
// A password set here is temporary: the person changes it on the first access (must_change).
function userForm(u={}){
  const editing=!!u.id;
  formDialog(editing?'Editar usuário':'Novo usuário',editing?'Altere os dados, o papel ou a situação do acesso.':'A pessoa entra no painel com o e-mail e a senha provisória que você definir.',
    '<div class="form-grid">'+field('Nome','name',u.name,'Ex.: Ana Souza')+field('E-mail','email',u.email,'ana@empresa.com','email')+'</div>'+roleSelect(u.role||'requester')+
    (editing?`<label class="checkbox-label"><input type="checkbox" name="enabled" ${u.enabled?'checked':''}>Usuário ativo (desativado não entra e perde as sessões abertas)</label><label class="checkbox-label"><input type="checkbox" name="reset">Redefinir senha</label>`:'')+
    `<div id="password-box">${field(editing?'Nova senha provisória':'Senha provisória','password','','Ao menos 10 caracteres','password')}<div class="banner">A senha é provisória: no primeiro acesso, a pessoa entra com ela e precisa trocá-la antes de continuar. Entregue-a por um canal seguro.${editing?' As sessões abertas da pessoa são encerradas.':''}</div></div>`,
    async fd=>{
      const value={name:fd.get('name'),email:fd.get('email'),role:fd.get('role'),password:!editing||fd.has('reset')?String(fd.get('password')||''):''};
      if(editing)value.enabled=fd.has('enabled');
      await send('/users'+(editing?'/'+encodeURIComponent(u.id):''),value,editing?'PUT':'POST');
      toast(!editing?'Usuário criado. No primeiro acesso, a pessoa troca a senha provisória.':value.password?'Usuário salvo. A nova senha é provisória: a pessoa vai trocá-la no próximo acesso.':'Usuário salvo.');
    },editing?'Salvar':'Criar usuário');
  bindRoleHint();
  const box=$('#password-box',modal),pw=$('[name=password]',modal),reset=$('[name=reset]',modal);
  pw.autocomplete='new-password';$('[name=name]',modal).required=true;$('[name=email]',modal).required=true;
  const sync=()=>{const on=!reset||reset.checked;box.hidden=!on;pw.required=on;if(!on)pw.value='';};
  if(reset)reset.onchange=sync;sync();
}
function roleForm(r={}){
  formDialog(r.id?'Editar papel':'Novo papel','Um papel reúne permissões. Usuários e chaves de acesso recebem um papel.',
    field('Nome do papel','name',r.name,'Ex.: Homologação')+area('Descrição','description',r.description,'Para quem é este papel e o que ele faz')+
    `<div class="field"><span>Permissões</span><div class="perm-checks">${permCatalog().map(p=>`<label class="perm-check"><input type="checkbox" name="perm" value="${esc(p.id)}" ${r.permissions?.includes(p.id)?'checked':''}><span><strong>${esc(p.label)}</strong><small>${esc(p.description)}</small></span></label>`).join('')}</div></div>`+
    '<div class="form-hint">Sem nenhuma permissão marcada, o papel só acompanha demandas, quadro e time. Uma mudança vale a partir da próxima ação de quem tem o papel.</div>',
    async fd=>{await send('/roles'+(r.id?'/'+encodeURIComponent(r.id):''),{name:fd.get('name'),description:fd.get('description'),permissions:fd.getAll('perm')},r.id?'PUT':'POST');toast('Papel salvo.');},r.id?'Salvar':'Criar papel');
  $('[name=name]',modal).required=true;
}
// Board (Praxis 2 DS, CartaoQuadro): the band "Sua vez" above five lanes, one per stage. The lane and
// the group of each card (core.Lane), its family (whose move it is) and its allowed actions come
// from GET /board: the panel only sorts and draws. Each demand shows once: in the band while it waits
// for a person (family you or fail), in its lane the rest of the time; closed and cancelled ones only
// under "Mostrar encerradas". Cards are never dragged: moving one is a decision on its page.
const attentionNames={prerequisites_pending:'Completar pré-requisitos',awaiting_approval:'Aguardando aprovação',preexisting_pending:'Decidir problema preexistente',unverifiable_pending:'Decidir critério não verificável',rule_blocked:'Bloqueada: muda regra de negócio',link_pending:'Decidir a demanda ligada',cycle_limit:'Limite de ciclos',impasse:'Impasse entre etapas',publish_failed:'Publicação falhou',failed:'Precisa de atenção',no_agent:'Sem conta disponível',product_disabled:'Produto inativo'};
// Short reason of a card that needs attention, written by the panel: the line "agora" of the board
// card (and the lists, which reuse the card) shows it instead of the raw reason, in one phrase. A stop
// whose reason is d.error (cycle limit, impasse, failure) gets a phrase from the kind, the cycle and
// the count of the findings marked in it (markCounts); the full text, structured, is on the page of
// the demand. The waits for a person get a phrase of their own; only a linked demand keeps the
// sentence the controller wrote (api/link.go), which names the product and whether it can receive it.
const stageIn={analysis:'na análise',development:'no desenvolvimento',testing:'nos testes',review:'na homologação',publish:'na publicação'};
function reasonLine(c){
  const a=c.attention;if(!a)return '';
  const at=stageIn[c.stage]?' '+stageIn[c.stage]:'',r=a.reason||'';
  const n=markCounts(r.replace(/^Limite de ciclos atingido\. /,'')),open=n.defect?': '+count(n.defect,'defeito aberto','defeitos abertos'):'';
  switch(a.kind){
    case 'awaiting_approval':return /contrato/.test(a.reason||'')?'A análise espera as respostas do contrato':'A análise entregou a proposta da melhoria';
    case 'rule_blocked':return c.stage==='review'?'A homologação viu mudança de regra de negócio além da correção':'Segundo a análise, a correção muda regra de negócio';
    // The column of a pending problem is the stage that declared it (core.Column).
    case 'preexisting_pending':return `${stageWho[c.column]||'Uma etapa'} encontrou problema anterior à demanda`;
    case 'unverifiable_pending':return `${stageWho[c.stage]||'Uma etapa'} não tem como verificar um critério nesta plataforma`;
    case 'prerequisites_pending':return 'Faltam pré-requisitos: um arquivo solicitado ou uma base a resolver (cadastro, cofre ou acesso)';
    case 'no_agent':return `Nenhuma conta disponível pode assumir ${stageThe[c.stage]||'a etapa'}`;
    case 'product_disabled':return 'O produto está inativo: a demanda só avança quando ele for reativado';
    case 'cycle_limit':return `Limite de ciclos (${c.iteration} de ${c.max_iterations})`+(open||`: ${(stageWho[c.stage]||'a etapa').toLowerCase()} reprovou de novo`);
    case 'impasse':return `Impasse${at}: a sua orientação decide`;
    case 'publish_failed':return 'A publicação falhou: o pull request não foi aberto';
    case 'failed':return /^Reprovada na etapa/.test(r)?`Reprovada${at}`+(open||': um humano decide o próximo passo'):`Parou com erro${at}`;
  }
  return r;
}
// Permission of each board action (the routes check the same).
const actionPerm=a=>a==='edit'?'demands.create':a.endsWith('_proposal')||a.endsWith('_rule')||a.endsWith('_link')||a.endsWith('_preexisting')||a==='decide_unverifiable'||a==='answer_contract'||a==='guide'||a==='move'||a==='reopen'?'demands.decide':'demands.operate';
const actionNames={recheck_prerequisites:'Ver pendências',prioritize:'Priorizar',deprioritize:'Remover prioridade',pause:'Pausar',edit:'Editar pedido',cycles:'Permitir mais ciclos',limits:'Aplicar limites do cadastro',sources:'Atualizar fontes',include_source:'Incluir fonte',answer_contract:'Responder o contrato',approve_proposal:'Aprovar proposta',return_proposal:'Devolver',accept_rule:'Aceitar proposta',decide_preexisting:'Decidir problemas preexistentes',decide_unverifiable:'Decidir critérios não verificáveis',convert_rule:'Converter em melhoria',create_link:'Criar demanda ligada',skip_link:'Seguir sem ela',guide:'Orientar e retomar',move:'Mover card',give_up:'Encerrar sem conclusão',reopen:'Reabrir com orientação',cancel:'Cancelar demanda'};
// The band "Sua vez" takes the demands that wait for a person, stopped ones included, from the one
// that has waited longest (waiting_since of the card); the order of the board breaks ties. The list
// and the page "Sua vez" use the same two.
const yourTurn=c=>c.family==='you'||c.family==='fail';
// The groups of the board, in which each demand is exactly once: you (the band "Sua vez", yourTurn),
// running, queued and merge (the groups of the lanes, core.Lane) and closed (closed or cancelled:
// out of the flow, no lane). The board, the tabs of the list and the page "Sua vez" count and sort
// with these three, so there is one rule of whose move it is. inGroup gives the cards of a group in
// the order of the board: "Sua vez" and the open PRs from the longest wait, the others as GET /board
// sends them (priority first, then nearest to delivery).
// A seventh, them: a stop whose question is with another person (family them, from the server), shown
// under "Com outras pessoas" and out of the count of "Sua vez".
const cardGroup=c=>yourTurn(c)?'you':c.family==='them'?'them':!c.lane?'closed':c.group;
const groupCount=cards=>cards.reduce((n,c)=>{const g=cardGroup(c);n[g]=(n[g]||0)+1;return n;},{you:0,them:0,running:0,queued:0,merge:0,closed:0});
const inGroup=(cards,g)=>{const l=cards.filter(c=>cardGroup(c)===g);return g==='you'||g==='them'||g==='merge'?l.sort(byWait):l;};
// The count of "Sua vez" of the menu and of the page: the one the server counted for the person of
// the session (GET /board, counts.you); the panel adds nothing.
const youCount=()=>state.board?(state.board.counts?.you??groupCount(state.board.cards).you):0;
// Where the card of a demand is on the board, in words (the page of the demand says it).
const groupNames={running:'Em execução',queued:'Na fila',merge:'Falta o merge'};
function boardPlace(c){
  const lane=c&&state.board?.lanes?.find(l=>l.id===c.lane)?.name;
  return !c?'':yourTurn(c)?'Sua vez'+(lane?' · '+lane:''):c.family==='them'&&c.question?c.question.phrase+(lane?' · '+lane:''):lane?lane+' · '+(groupNames[c.group]||'').toLowerCase():'Encerradas';
}
const byWait=(a,b)=>(Date.parse(a.waiting_since)||0)-(Date.parse(b.waiting_since)||0);
// The one action of a card that waits for a person: a decision opens its dialog over the screen
// (decideFromCard), a stop that only an administrator unblocks leads to its page. null when the
// identity may not take it: the card still opens the page of the demand.
// A stop with another person offers "Responder", secondary, only to whom may already answer its
// question (c.question.can_answer); the others open the page, where they may still answer in place.
function cardAction(c){
  const a=stopAction(c);
  if(c.family!=='them')return a;
  return c.question?.can_answer&&a?.act?{...a,label:'Responder',primary:false}:null;
}
function stopAction(c){
  const reason=c.attention?.reason||'',act=(a,label,primary=false)=>c.actions.includes(a)&&can(actionPerm(a))?{act:a,label,primary}:null;
  switch(c.attention?.kind){
    case 'awaiting_approval':return act('answer_contract','Responder',true)||act('approve_proposal','Ler proposta',true);
    case 'rule_blocked':return act('accept_rule','Decidir',true);
    case 'link_pending':return act('create_link','Decidir',true)||act('skip_link','Decidir',true);
    case 'preexisting_pending':return act('decide_preexisting','Decidir',true);
    case 'unverifiable_pending':return act('decide_unverifiable','Decidir',true);
    case 'prerequisites_pending':return {href:demandHref(c.id),label:'Ver pendências',primary:true};
    case 'impasse':return act('cycles','Decidir',true);
    case 'cycle_limit':return act('cycles','Ver defeitos');
    case 'failed':case 'publish_failed':return act('guide',/^Reprovada na etapa/.test(reason)?'Ver defeitos':'Ver o erro');
    case 'no_agent':return can('agents.manage')?{href:'#/agents',label:'Abrir agentes'}:null;
    case 'product_disabled':return can('products.manage')?{href:'#/products',label:'Abrir produtos'}:null;
  }
  return null;
}
// The line "agora" of a card: who has it and what is missing, written by the panel from the card
// (never the text of an agent). [icon, title, text]; title and text are HTML, already escaped. A stop
// whose short reason says its kind before a colon (reasonLine) shows that part as the title. inLane:
// the card sits in the lane of its stage, which already names the stage.
const capital=t=>t.charAt(0).toUpperCase()+t.substring(1);
// A wait that resolves by itself (c.wait, in the words of the server) and how it ends.
// How a wait that resolves by itself ends: the next check of the test environment of the product
// (decision 86), an account that comes back, a shared resource another stage releases.
// The account of the role of the stage keeps its conversation (decision 89): the stage waits for it,
// up to a limit, and then goes to another account.
const waitEnds=c=>c.wait_kind==='environment_disk'?'quando houver disco para o ambiente da demanda':c.wait_kind==='retry'?'na nova tentativa automática, depois de uma falha do Praxis':c.wait_kind==='environment'?'na próxima conferência do ambiente de teste do produto':c.wait_kind==='role_account'?'quando a conta do papel ficar livre, ou noutra conta no fim da espera':c.wait_until?'quando a conta voltar':'quando outra etapa liberar a base';
const waitNow=c=>['clock',esc(c.wait),'Começa sozinha '+waitEnds(c)];
function cardNow(c,inLane=false){
  const h=c.holder;
  if(c.attention){
    const r=reasonLine(c),i=['cycle_limit','impasse','publish_failed','failed'].includes(c.attention.kind)?r.indexOf(': '):-1;
    const title=esc(i>0?r.substring(0,i):attentionNames[c.attention.kind]||'Precisa de atenção');
    // The question of the coordinator to a person goes first (ask_person, engine/giveup.go).
    const text=c.question?.ask?'Pergunta do coordenador: '+esc(c.question.ask)+(c.question.ask_waiting?' '+esc(c.question.ask_waiting):''):esc(i>0?capital(r.substring(i+2)):r);
    // With another person: who has it and since when first, then what it asks.
    if(c.family==='them'&&c.question)return ['user',withPhrase(c.question),title+(text?'. '+text:'')];
    return [c.family==='you'?'user':'alert',title,text];
  }
  if(h){
    const who=h.state==='publishing'?'Controlador':h.agent||'Agente';
    const what=h.gate?`Verificação “${h.gate}”`:h.state==='preparing'?'Preparando o ambiente':h.state==='publishing'?'Abrindo o pull request':inLane?'':stageLabel(h.stage);
    return ['bot',`${esc(who)}, há ${waitSpan(h.started_at)}`,(what?esc(what)+' · ciclo':'Ciclo')+` ${esc(c.iteration)} de ${esc(c.max_iterations)}`];
  }
  switch(c.status){
    case 'paused':return ['pause','Em espera','Começa quando alguém liberar'];
    case 'queued':return c.wait?waitNow(c):c.waiting_link?['clock','Esperando a demanda ligada','Começa quando a ligada tiver PR aberto']:['clock','Na fila','Começa quando houver vaga e uma conta livre'];
    case 'waiting_agent':return c.wait?waitNow(c):['clock','Aguardando agente','Começa quando uma conta ficar livre'];
    case 'pr_open':return c.human_check?['branch','PR aberto · conferência humana',esc(c.human_check)]:['branch','PR aberto','O merge é seu, no provedor'];
    case 'merged':return ['check','PR concluído',c.note?esc(c.note):'Concluído no provedor'];
    case 'pr_abandoned':return ['close','PR abandonado',c.note?esc(c.note):'Abandonado no provedor, sem merge'];
    case 'closed':if(c.human_check)return ['check',c.kind==='test'?'Teste concluído · conferência humana':'Concluída sem PR · conferência humana',esc(c.human_check)];
      return c.kind==='test'?['check','Teste concluído',c.note||'O teste do card terminou']:['check','Concluída sem PR','Um humano moveu o card para Concluída'];
    case 'cancelled':return ['close','Cancelada',`Saiu do fluxo ${stageIn[c.stage]||''}`];
    case 'given_up':return ['alert',esc(c.given_up||'Praxis não concluiu'),c.note?esc(c.note):'Reabra com uma orientação para ela voltar a andar'];
  }
  return ['info',esc(statusNames[c.status]||c.status),''];
}
// Where the demand is among the five stages (px-dots); a card outside the flow keeps its stage.
function stageDots(c){
  const ls=state.board?.lanes||[],i=ls.findIndex(l=>l.id===(c.lane||c.stage));if(i<0)return '';
  return `<span class="px-dots" role="img" aria-label="Etapa ${i+1} de ${ls.length}: ${esc(ls[i].name)}">${ls.map((_,j)=>`<i${j<i?' class="is-done"':j===i?' class="is-now"':''}></i>`).join('')}</span>`;
}
// The stages a card entered more than once (decision 88): none when every one was entered once.
const stageShort={analysis:'Análise',development:'Desenv.',testing:'Testes',review:'Homolog.'};
const cardPasses=c=>(c.steps||[]).filter(x=>x.entries>1).map(x=>`${stageShort[x.stage]||x.stage} ${x.entries}×`).join(' · ');
// Marks a demand already had on the board: kind, priority, score of the triage, pause, attachment, link.
function cardMarks(c){
  const tag=(ic,text,title='')=>`<span class="px-tag"${title?` title="${esc(title)}"`:''}>${ic?icon(ic):''}${esc(text)}</span>`;
  return [demandKinds[c.kind]&&tag(kindIcon(c.kind),demandKinds[c.kind]),c.priority&&tag('flag','Prioridade'),
    c.score&&tag('','Score '+scoreText(c.score),'Score da triagem: ordena a fila entre demandas da mesma prioridade'),c.paused&&tag('pause','Pausada'),
    c.attachment&&tag('clip','Anexo','Anexo: '+c.attachment.name),c.link&&!c.waiting_link&&tag('layers',c.link.role==='origin'?'Demanda ligada':'Com demanda ligada'),
    cardPasses(c)&&tag('flow',cardPasses(c),'Passagens por etapa: quantas vezes o card entrou em cada etapa (aparecem as que passam de uma)'),
    c.human_check&&tag('alert','Conferência humana',c.human_check),c.given_up&&tag('alert',c.given_up,c.refused?'Recusada pela análise: o pedido está fora do alcance do Praxis. Reabra com uma orientação se o impedimento deixou de existir':'Encerrada sem conclusão: reabra com uma orientação para ela voltar a andar'),
    // Decision 95: the decisions the Praxis took without a person, and the card it opened on hold.
    c.autonomy&&tag('compass',count(c.autonomy,'decisão sem pessoa','decisões sem pessoa'),'Decisões que o Praxis tomou sozinho depois da análise; a lista está na página da demanda e no PR/MR'),
    c.follow_up&&tag('pause',c.follow_up,'Card de acompanhamento de um problema anterior a outra demanda: nenhum agente assume até uma pessoa liberar')].filter(Boolean).join('');
}
// The card of a demand (Praxis 2 DS, CartaoQuadro): number, product and how long it waits; the
// whole title (three lines at most on screen, whole in the link and in title); the marks; the line
// "agora"; the stage, which the lane of the stage already says (inLane); the action of the band (action)
// or the screen of the agent at work. The title is the link that opens the page of the demand, and a
// click anywhere else on the card does the same (bindCards).
// The action of a card or of a row that waits for a person (cardAction): a button that opens the
// decision over the screen (data-decide, decideFromCard) or a link to the page that unblocks it.
// The wait of a demand failed or paused without activity for the days of the settings (c.stale).
const staleTitle='Parada há muito tempo, sem atividade além do limite das configurações. Entra no resumo diário de paradas; nada é cancelado sozinho.';
const cardButton=a=>!a?'':a.href?`<a class="px-btn px-btn--sm" href="${esc(a.href)}">${esc(a.label)}</a>`:`<button type="button" class="px-btn px-btn--sm${a.primary?' px-btn--primary':''}" data-decide="${esc(a.act)}">${esc(a.label)}</button>`;
function boardCard(c,{inLane=false,action=false}={}){
  // A card with another person keeps the accent of "Sua vez" (Praxis 2 DS, CartaoQuadro).
  const fam=['you','run','fail','done'].includes(c.family)?' px-card--'+c.family:c.family==='them'?' px-card--you':'',[ic,title,text]=cardNow(c,inLane),marks=cardMarks(c),a=action?cardAction(c):null;
  const wait=(['you','fail','done','them'].includes(c.family)||c.paused)&&waitSpan(c.waiting_since);
  const btn=cardButton(a);
  const h=c.holder,screen=h?screenButton(h.screen,`${h.state==='publishing'?'Controlador':h.agent||'Agente'} · ${stageLabel(h.stage)} · ${c.title}`,'px-btn px-btn--sm'):'';
  const foot=(inLane?'':stageDots(c))+btn+screen;
  // The separator before the wait is drawn by app.css (board-card__wait): it never ends a line.
  return `<article class="px-card${fam} board-card" data-card="${esc(c.id)}"><div class="px-card__meta">${c.ref?`<span class="px-tag px-tag--strong">#${esc(c.ref)}</span>`:''}<span>${esc(c.product)}</span>${wait?`<span class="board-card__wait">${c.stale?`<span class="px-tag px-tag--strong" title="${esc(staleTitle)}">há ${wait}</span>`:`há ${wait}`}</span>`:''}</div>`+
    `<h3 class="px-card__title board-card__title" title="${esc(c.title)}"><a href="${esc(demandHref(c.id))}" data-card-open>${esc(c.title)}</a></h3>${marks?`<div class="px-row board-card__marks">${marks}</div>`:''}`+
    `<div class="px-card__now">${icon(ic)}<span><strong>${title}</strong>${text}</span></div>${recLine(c)}${foot?`<div class="px-card__foot">${foot}</div>`:''}</article>`;
}
// A demand in a row of a table (Praxis 2 DS, Tabela), the same card the board draws, so the list
// and the page "Sua vez" say what the board says: number, whole title (it breaks, never cut), product
// and kind; the stage among the five; whose move it is with the line "agora" of the card (cardNow;
// the column already names the stage); how long it is in this state, running (tick); and the action
// of the band (cardButton), or the way to the page when no action waits for a person. The row is a
// [data-card] like the card: a click anywhere on it opens the page (bindCards), its button opens the
// decision (decideFromCard), and a redraw finds its focus again (cardFocus). A demand out of the flow
// says where it ended instead of a stage: "Concluída", or "Cancelada" and the stage it was in.
function cardRow(c){
  const s=situation(c),[,title,text]=cardNow(c,true),a=cardAction(c),t='row-'+c.id;
  const sub=[c.ref&&'#'+c.ref,c.product,demandKinds[c.kind]].filter(Boolean).map(esc).join(' · ');
  // The phrase of another person is already in the pill: the line says what the stop asks.
  const now=c.family==='them'?text:(title===esc(s.label)?'':`<strong>${title}</strong>`)+text;
  return `<tr class="list-row" data-card="${esc(c.id)}"><th scope="row"><a class="px-table__title" id="${esc(t)}" href="${esc(demandHref(c.id))}" data-card-open>${esc(c.title)}</a><span class="px-table__sub">${sub}</span></th>`+
    `<td>${esc(cardGroup(c)!=='closed'?stageNames[c.lane]||stageLabel(c.stage):c.status==='closed'?'Concluída':c.status==='merged'?'PR concluído':c.status==='pr_abandoned'?'PR abandonado':c.status==='given_up'?(c.refused?'Recusada pelo Praxis':'Encerrada sem conclusão'):('Cancelada '+(stageIn[c.stage]||'')).trim())}</td><td>${statusPill(s)}${now?`<span class="px-table__sub list-now">${now}</span>`:''}${recLine(c)}${c.deadline?`<span class="px-table__sub list-deadline">${esc(c.deadline)}.</span>`:''}</td><td class="list-wait">${c.stale?`<span class="px-tag px-tag--strong" title="${esc(staleTitle)}">${waitSpan(c.waiting_since)}</span>`:waitSpan(c.waiting_since)}</td>`+
    `<td>${a?cardButton(a):`<a class="px-btn px-btn--sm" href="${esc(demandHref(c.id))}" aria-describedby="${esc(t)}">Abrir</a>`}</td></tr>`;
}
// The table of rows; the widths of the columns are in app.css (list-table), so it takes the width of
// the panel and does not scroll sideways on the desktop. now names the column of what is missing.
const cardTable=(cards,now='O que falta')=>`<div class="list-scroll"><table class="px-table list-table"><thead><tr><th scope="col" class="list-col--demand">Demanda</th><th scope="col" class="list-col--stage">Etapa</th><th scope="col" class="list-col--now">${esc(now)}</th><th scope="col" class="list-col--wait">Espera</th><th scope="col" class="list-col--act"><span class="visually-hidden">Ação</span></th></tr></thead><tbody>${cards.map(cardRow).join('')}</tbody></table></div>`;
// Pages of a list already loaded (Praxis 2 DS, Tabela): the range in words and the first, previous,
// next and last page. Drawn once (pagerHTML) and patched (setPager): a button that cannot go stays
// in place, aria-disabled, so the focus is not lost on the first or the last page. go(page) opens one.
const pagerHTML=(id,label)=>`<div class="list-foot" id="${esc(id)}"><p class="list-range" role="status" data-range></p><nav class="list-pager" aria-label="${esc(label)}"><button type="button" class="px-btn px-btn--sm" data-page="first">Primeira</button><button type="button" class="px-btn px-btn--sm" data-page="prev">Anterior</button><span class="px-muted" data-pages></span><button type="button" class="px-btn px-btn--sm" data-page="next">Próxima</button><button type="button" class="px-btn px-btn--sm" data-page="last">Última</button></nav></div>`;
function setPager(root,page,pages,total,size){
  root.dataset.at=page;root.dataset.pages=pages;
  $('[data-range]',root).textContent=total?`${(page-1)*size+1}–${Math.min(page*size,total)} de ${total}`:'';
  $('nav',root).hidden=pages<2;$('[data-pages]',root).textContent=`Página ${page} de ${pages}`;
  $$('[data-page]',root).forEach(b=>b.setAttribute('aria-disabled',String(['first','prev'].includes(b.dataset.page)?page<=1:page>=pages)));
}
function bindPager(root,go){
  root.onclick=e=>{
    const b=e.target.closest('[data-page]');if(!b||b.getAttribute('aria-disabled')==='true')return;
    const at=Number(root.dataset.at),pages=Number(root.dataset.pages);
    go({first:1,prev:at-1,next:at+1,last:pages}[b.dataset.page]);
  };
}
// The control of a card or a row that has the focus, found again after a redraw of root: the same
// control of the same demand; when the demand left (a decision took it to another tab), the same
// control of the one that took its place in its list ([data-list]). Returns what puts it back.
function cardFocus(root){
  const el=document.activeElement,from=root.contains(el)&&el.closest('[data-card]');if(!from)return ()=>{};
  const id=from.dataset.card,sel=['data-decide','data-screen','data-card-open'].find(a=>el.hasAttribute(a))||'data-card-open',list=from.closest('[data-list]'),at=list?$$('[data-card]',list).indexOf(from):-1;
  return ()=>{
    if(root.contains(document.activeElement))return;
    const rest=list?.isConnected?$$('[data-card]',list):[],item=$(`[data-card="${CSS.escape(id)}"]`,root)||rest[at]||rest.at(-1);
    (item&&($(`[${sel}]`,item)||$('[data-card-open]',item)))?.focus({preventScroll:true});
  };
}
// Cards and rows open the page of their demand: the title is a link (keyboard), and a click on the
// rest of the card or row follows it; its buttons and links do what they say. Bound once to a
// container that keeps its cards across redraws. decided: the step after a decision confirmed from
// it (decideFromCard).
function bindCards(root,decided){
  root.addEventListener('click',e=>{
    const b=e.target.closest('[data-decide]');if(b){decideFromCard(b,decided);return;}
    if(e.target.closest('a,button,input,select,label'))return;
    const card=e.target.closest('[data-card]');if(card&&!getSelection().toString())location.hash=demandHref(card.dataset.card);
  });
}
// The button of a card or of a row of a list (any [data-card] that holds a [data-decide]) opens the
// decision over the screen, with the demand and its runs (GET /demands/{id}): the same dialog as the
// tab Agora. Closing it ("Decidir depois", Esc) or deciding gives the focus back to the card or row,
// wherever the refresh put it (cardFocus, when the decision took it elsewhere). decided(id, said)
// is one step more once a decision is confirmed, on the screen already updated, with what the toast
// of the decision said ("Sua vez": youNext).
async function decideFromCard(b,decided){
  if(b.getAttribute('aria-busy'))return;
  const id=b.closest('[data-card]').dataset.card,act=b.dataset.decide,shown=toasts;
  const back=()=>{const card=$(`[data-card="${CSS.escape(id)}"]`,$('#content'));(card&&($('[data-decide]',card)||$('[data-card-open]',card)))?.focus({preventScroll:true});};
  // A refresh already running when the decision is confirmed runs again after it (refreshAgain):
  // the step waits for that one too, so it sees the new state.
  const done=!decided?refresh:async()=>{
    const said=toasts!==shown?$('#toast').textContent:'';
    await refresh();for(let i=0;refreshBusy&&i<200;i++)await new Promise(r=>setTimeout(r,50));
    decided(id,said);
  };
  b.setAttribute('aria-busy','true');
  try{const data=await request('/demands/'+encodeURIComponent(id));await demandAction(act,data.demand,data.runs,{c:cardOf(id),pick:'',back,done,adv:data.coordination});}
  catch(err){toast(err.message)}finally{b.removeAttribute('aria-busy')}
}
const boardCache={},boardOpen={merge:false};
// In the lane Pull request the oldest PRs show first, up to this many until "Ver os N".
const mergeShown=3;
// The order of the cards inside each column of the board, chosen beside its filters (state.boardSort):
// the one of the board, or by the last movement of each demand (cardMoved: the end of its last run,
// or its creation while none ended), the newest or the oldest first. It orders each group of a column
// (running, in the queue, waiting for the merge) and the closed ones; "Sua vez" keeps its own order.
const boardSorts=[['','Ordem do quadro'],['recentes','Mais recentes primeiro'],['antigas','Mais antigas primeiro']];
const cardMoved=c=>Date.parse(c.waiting_since)||Date.parse(c.created_at)||0;
const boardSort=(list,sort)=>sort==='recentes'?[...list].sort((a,b)=>cardMoved(b)-cardMoved(a)):sort==='antigas'?[...list].sort((a,b)=>cardMoved(a)-cardMoved(b)):list;
function boardView(){
  const products=state.products.map(p=>`<option value="${esc(p.id)}" ${state.boardProduct===p.id?'selected':''}>${esc(p.name)}</option>`).join('');
  const lane=l=>`<section class="px-lane board-lane" data-lane="${esc(l.id)}" aria-labelledby="lane-${esc(l.id)}"><div class="px-lane__head"><h2 class="px-lane__title" id="lane-${esc(l.id)}">${esc(l.name)}</h2><span class="px-count" data-count></span></div><div class="board-lane__body" data-list></div>${l.id==='publish'?'<button type="button" class="px-btn px-btn--sm px-btn--quiet board-more" data-more="merge" aria-expanded="false" hidden></button>':''}</section>`;
  $('#content').innerHTML=`<div class="px board-page"><header class="board-head"><h1 class="px-display board-title">Quadro</h1>`+
    `<div class="board-filters"><label class="search board-search">${icon('search')}<input id="board-search" placeholder="Buscar por título" aria-label="Buscar no quadro" value="${esc(state.boardSearch)}"></label><select class="px-select board-product" id="board-product" aria-label="Filtrar produto"><option value="">Todos os produtos</option>${products}</select><select class="px-select board-product" id="board-sort" aria-label="Ordenar os cards de cada coluna">${boardSorts.map(([k,n])=>`<option value="${k}" ${state.boardSort===k?'selected':''}>${esc(n)}</option>`).join('')}</select><label class="px-row board-check"><input type="checkbox" id="board-closed" ${state.boardClosed?'checked':''}>Mostrar encerradas</label></div>`+
    `<div class="head-actions">${importCardsButton('px-btn')}${newDemandButton('px-btn px-btn--primary')}</div></header>`+
    `<div id="board-root">${state.board?`<section class="px-lane px-lane--wide board-band" data-section="band" aria-labelledby="band-title"><div class="px-lane__head"><h2 class="px-lane__title" id="band-title">Sua vez</h2><div class="px-row"><span class="px-count" data-count></span><a class="px-btn px-btn--sm px-btn--quiet" href="#/sua-vez" data-band-more hidden></a></div></div><div class="px-lane__cards" data-list></div><div class="board-them" data-them hidden><p class="px-overline px-lane__group">Com outras pessoas · <span data-them-n></span></p><div class="px-lane__cards" data-them-list></div></div></section>`+
    `<div class="px-board">${state.board.lanes.map(lane).join('')}</div>`+
    `<section class="px-lane board-closed" data-section="closed" aria-labelledby="closed-title" hidden><div class="px-lane__head"><h2 class="px-lane__title" id="closed-title">Encerradas</h2><span class="px-count" data-count></span></div><div data-list></div></section>`:'<p class="px-muted">Carregando o quadro…</p>'}</div>`+
    '<p class="px-caption px-muted board-foot">Sua vez: da espera mais longa para a mais curta. Nas raias, prioridade primeiro; depois, o que está mais perto da entrega. Com outra ordem escolhida ao lado dos filtros, cada grupo de uma raia segue o último movimento de cada demanda. Atualização automática a cada 5 segundos.</p></div>';
  for(const k in boardCache)delete boardCache[k];
  $('#board-search').oninput=e=>{state.boardSearch=e.target.value;drawBoard()};
  $('#board-product').onchange=e=>{state.boardProduct=e.target.value;drawBoard()};
  $('#board-sort').onchange=e=>{state.boardSort=e.target.value;drawBoard()};
  $('#board-closed').onchange=e=>{state.boardClosed=e.target.checked;drawBoard()};
  const root=$('#board-root');bindCards(root);
  root.addEventListener('click',e=>{const m=e.target.closest('[data-more]');if(!m)return;boardOpen[m.dataset.more]=!boardOpen[m.dataset.more];drawBoard();m.focus({preventScroll:true});});
  bindNew();drawBoard();
}
// The board is patched in place every 5 s: a part is redrawn only when its cards changed (the time
// that runs is left out of the comparison: tick keeps it), so the scroll stays and the focus comes
// back to the same control of the same card.
const boardSame=html=>html.replace(/(<span data-wait="[^"]*">|<span data-with="[^"]*" data-who="[^"]*">)[^<]*/g,'$1');
function drawBoard(){
  const root=$('#board-root'),b=state.board;if(!root)return;
  if(!$('[data-section="band"]',root)){if(b)boardView();return;}
  const term=state.boardSearch.trim().toLowerCase();
  const cards=b.cards.filter(c=>(!term||c.title.toLowerCase().includes(term))&&(!state.boardProduct||c.product_id===state.boardProduct));
  const restore=cardFocus(root);
  const put=(sec,html,n)=>{
    $('[data-count]',sec).textContent=n;
    const list=$('[data-list]',sec),key=boardSame(html);
    if(boardCache[sec.dataset.lane||sec.dataset.section]===key)return;
    list.innerHTML=html;boardCache[sec.dataset.lane||sec.dataset.section]=key;
  };
  const more=(name,n,shown,label)=>{const m=$(`[data-more="${name}"]`,root);m.hidden=n<=shown;m.textContent=boardOpen[name]?'Ver menos':label;m.setAttribute('aria-expanded',String(!!boardOpen[name]));};
  const group=(label,list,opts,n=list.length)=>list.length?`<p class="px-overline px-lane__group">${esc(label)} · ${n}</p><div class="px-lane__cards">${list.map(c=>boardCard(c,opts)).join('')}</div>`:'';
  // The count of the band is the one of the menu, the list and "Sua vez" (groupCount).
  const band=inGroup(cards,'you');
  put($('[data-section="band"]',root),band.length?band.map(c=>boardCard(c,{action:true})).join(''):'<p class="px-muted board-empty">Nada depende de você agora.</p>',groupCount(cards).you);
  // Under the cards of the person, the stops whose question is with another one (them), out of the
  // count of the band.
  const others=inGroup(cards,'them'),box=$('[data-them]',root),html=others.map(c=>boardCard(c,{action:true})).join(''),key=boardSame(html);
  box.hidden=!others.length;setText($('[data-them-n]',box),others.length);
  if(boardCache.them!==key){$('[data-them-list]',box).innerHTML=html;boardCache.them=key;}
  for(const l of b.lanes){
    const mine=cards.filter(c=>c.lane===l.id&&!['you','them'].includes(cardGroup(c))),running=boardSort(inGroup(mine,'running'),state.boardSort),queued=boardSort(inGroup(mine,'queued'),state.boardSort);
    const merge=boardSort(inGroup(mine,'merge'),state.boardSort),shown=boardOpen.merge?merge:merge.slice(0,mergeShown);
    put($(`[data-lane="${l.id}"]`,root),mine.length?group(groupNames.running,running,{inLane:true})+group(groupNames.queued,queued,{inLane:true})+group(groupNames.merge,shown,{inLane:true},merge.length):'<p class="px-muted board-empty">Nada nesta etapa agora.</p>',mine.length);
    if(l.id==='publish')more('merge',merge.length,mergeShown,`Ver os ${merge.length}`);
  }
  const closedSec=$('[data-section="closed"]',root),ended=boardSort(inGroup(cards,'closed'),state.boardSort);
  closedSec.hidden=!state.boardClosed;
  put(closedSec,state.boardClosed?(ended.length?group('Recusadas pelo Praxis',ended.filter(c=>c.status==='given_up'&&c.refused))+group('Encerradas sem conclusão',ended.filter(c=>c.status==='given_up'&&!c.refused))+group('PRs concluídos',ended.filter(c=>c.status==='merged'))+group('PRs abandonados',ended.filter(c=>c.status==='pr_abandoned'))+group('Concluídas sem PR',ended.filter(c=>c.status==='closed'))+group('Canceladas',ended.filter(c=>!['closed','given_up','merged','pr_abandoned'].includes(c.status))):'<p class="px-muted board-empty">Nenhuma demanda encerrada.</p>'):'',ended.length);
  fitBand();
  restore();
  tick();
}
// The band shows one row of cards: the cards below the first row are hidden, so neither the eye nor
// the keyboard reaches them, and "Ver as N em Sua vez" leads to the page that holds them all. Without
// a second row there is no link. Measured again when the window changes size.
function fitBand(){
  const sec=$('#board-root [data-section="band"]');if(!sec)return;
  // Each list of the band (the person's, the ones with other people) shows its first row.
  const row=list=>{const cards=$$('[data-card]',list);cards.forEach(el=>el.hidden=false);const top=cards[0]?.offsetTop,over=cards.filter(el=>el.offsetTop>top+2);over.forEach(el=>el.hidden=true);return [cards.length,over.length];};
  const [n,over]=row($('[data-list]',sec)),[,hid]=row($('[data-them-list]',sec));
  const m=$('[data-band-more]',sec);m.hidden=!over&&!hid;m.textContent=over?`Ver as ${n} em Sua vez`:'Ver todas em Sua vez';
}
let fitFrame=0;
window.addEventListener('resize',()=>{cancelAnimationFrame(fitFrame);fitFrame=requestAnimationFrame(fitBand);});
const eventTitles={prerequisites_pending:'Pré-requisitos pendentes',prerequisite_dismissed:'Pré-requisito dispensado',prerequisites_uncataloged:'Produto sem bases cadastradas',prerequisite_outside_consulted:'Base fora do cadastro consultada',prerequisite_outside_used:'Base do pedido usada para conferir a correção',prerequisite_outside_unreached:'Base do pedido indisponível para a conferência',prerequisite_outside_ignored:'Base fora do cadastro declarada fora da análise',prerequisite_supplement:'Material complementar enviado',prerequisites_recheck:'Nova conferência solicitada',prerequisites_checked:'Pré-requisitos conferidos',route_changed:'Rota trocada',route_started:'Etapa na rota de escalonamento',test_branch:'Branch do card',coordination_retry:'Análise do coordenador: nova tentativa',coordinator_reconciled:'Análises do coordenador abertas',coordinator_late:'Coordenador sem analisar paradas',coordination_to_agent:'Análise do coordenador com uma conta de agente',coordinator_model_down:'Modelo do coordenador indisponível',coordinator_model_back:'Modelo do coordenador de volta',coordinator_model_ceiling:'Teto de gasto do modelo atingido',coordinated:'O coordenador agiu com autorização',autonomy_skipped:'O coordenador não agiu sozinho',coordination_loop:'O coordenador parou de agir sozinho nesta demanda',proof_requested:'Prova no commit de destino pedida',proof:'Prova no commit de destino',policy_saved:'Autorização gravada',policy_revoked:'Autorização revogada',question_sent:'Pergunta enviada',question_answered:'Pergunta respondida',question_expired:'Pergunta encerrada',owner:'Responsável da demanda',coordination:'Diagnóstico do coordenador',coordination_failed:'Coordenador sem diagnóstico',coordination_outcome:'Decisão sobre a recomendação do coordenador',account_limit:'Conta sem cota',agent_invalid:'Credencial da conta recusada',infra_retry:'Falha de infraestrutura: nova tentativa',waiting_resource:'Aguardando base compartilhada',agent_quarantined:'Conta fora do sorteio',agent_reactivated:'Conta reativada',awaiting_approval:'Proposta aguardando aprovação',preexisting_pending:'Aguardando decisão sobre problema preexistente',preexisting_decided:'Problemas preexistentes decididos',unverifiable_declared:'Critério não verificável declarado',unverifiable_pending:'Aguardando decisão: critério não verificável',unverifiable_decided:'Critérios não verificáveis decididos',human_check:'Conferência humana',card_check_not_found:'Card não encontrado para escrever a marca',card_check_skipped:'Marca sem card',given_up:'Encerrada sem conclusão',refused:'Recusada pelo Praxis',reopened:'Reaberta com orientação',person_asked:'Pergunta do coordenador a uma pessoa',person_answered:'Resposta à pergunta do coordenador',preexisting:'Parecer com problema preexistente',rule_blocked:'Bloqueada: muda regra de negócio',rule_accepted:'Mudança de regra aceita',converted:'Convertida em melhoria',rule_flag:'Bandeira de regra no desenvolvimento',link_pending:'Aguardando decisão sobre demanda ligada',link_created:'Demanda ligada criada',link_skipped:'Seguiu sem a demanda ligada',link_followed:'Fonte no commit da demanda ligada',card_linked:'PR vinculado ao card',card_link_failed:'PR não vinculado ao card',card_link_retry:'Nova tentativa de vínculo com o card',card_moved:'Card movido no Azure DevOps',card_move_failed:'Card não movido no Azure DevOps',card_move_retry:'Nova tentativa de mover o card',pr_merged:'PR/MR concluído',pr_abandoned:'PR/MR abandonado',pr_reopened:'PR/MR reativado',pr_check_failed:'Consulta ao PR/MR falhou',pr_checked:'PR/MR conferido',card_refined:'Refinamento escrito no card',card_refine_failed:'Refinamento não escrito no card',card_refine_retry:'Nova tentativa de escrever o refinamento',triage_returned:'Card de volta à triagem',link_cancelled:'Demanda ligada cancelada',link_ignored:'Declaração de demanda ligada ignorada',proposal_approved:'Proposta aprovada',proposal_returned:'Proposta devolvida',created:'Criação',rework:'Devolvida para desenvolvimento',control:'Ação humana',priority:'Prioridade',edited:'Pedido editado',cycles:'Mais ciclos permitidos',limits:'Limites de tempo atualizados',cycle_limit:'Limite de ciclos atingido',impasse:'Impasse entre etapas',error:'Erro',waiting:'Aguardando conta',waiting_resources:'Aguardando recursos do servidor',recovery:'Recuperação',pr_open:'PR/MR aberto',check:'Verificação automática',vm_retry:'VM travada: nova tentativa',notice_sent:'Aviso enviado',notice_failed:'Aviso não enviado',guidance:'Orientação do repositório',sources:'Fontes de consulta atualizadas',source_included:'Fonte de consulta incluída',sources_frozen:'Fontes de consulta congeladas',sources_used:'Fontes de consulta',ref:'ID do card preenchido',guided:'Orientação humana e retomada',moved:'Card movido por um humano',closed:'Concluída sem PR',target_conflict:'Conflito com a branch de destino',self_decision:'Decidido sem uma pessoa',follow_up_opened:'Card de acompanhamento aberto',follow_up_cited:'Card de acompanhamento citado',arbitration:'Arbitragem de achado',contract:'Contrato da análise entregue',contract_partial:'Contrato da análise: respostas parciais',contract_answered:'Contrato da análise respondido',auto_retry:'Falha do Praxis: nova tentativa automática',auto_retry_resolved:'Nova tentativa automática passou',auto_retry_resumed:'Falha do Praxis: a causa passou',auto_retry_unclassified:'Erro sem classe conhecida',praxis_failure:'Falha do Praxis',environment_created:'Ambiente da demanda criado',environment_recreated:'Ambiente da demanda recriado da referência',environment_started:'Ambiente da demanda iniciado de novo',environment_stopped:'Ambiente da demanda parado',environment_removed:'Ambiente da demanda removido',environment_disk_wait:'Aguardando disco para o ambiente da demanda',environment_base:'Ambiente temporário para a base',environment_restarted:'Ambiente da demanda reiniciado',environment_restored:'Ambiente da demanda restaurado da referência',environment_repair:'Reparo do ambiente da demanda',environment_reference_changed:'Referência do ambiente mudou'};
const eventIcons={prerequisites_pending:'clip',prerequisite_dismissed:'check',prerequisites_uncataloged:'alert',prerequisite_outside_consulted:'info',prerequisite_outside_used:'info',prerequisite_outside_unreached:'alert',prerequisite_outside_ignored:'info',prerequisite_supplement:'clip',prerequisites_recheck:'arrow',prerequisites_checked:'check',route_changed:'arrow',route_started:'arrow',test_branch:'branch',coordination_retry:'arrow',coordinator_reconciled:'compass',coordinator_late:'alert',coordination_to_agent:'arrow',coordinator_model_down:'alert',coordinator_model_back:'check',coordinator_model_ceiling:'gauge',coordinated:'arrow',autonomy_skipped:'arrow',coordination_loop:'alert',proof_requested:'shield',proof:'shield',policy_saved:'check',policy_revoked:'close',question_sent:'bell',question_answered:'user',question_expired:'check',owner:'user',coordination:'arrow',coordination_failed:'arrow',coordination_outcome:'user',account_limit:'clock',agent_invalid:'alert',infra_retry:'info',waiting_resource:'gauge',agent_quarantined:'alert',agent_reactivated:'check',preexisting_pending:'shield',preexisting_decided:'check',unverifiable_declared:'shield',unverifiable_pending:'shield',unverifiable_decided:'check',human_check:'alert',card_check_not_found:'info',card_check_skipped:'info',preexisting:'info',link_pending:'layers',link_created:'layers',link_skipped:'layers',link_followed:'layers',card_linked:'branch',card_link_failed:'info',card_link_retry:'branch',card_moved:'arrow',card_move_failed:'info',card_move_retry:'arrow',pr_merged:'check',pr_abandoned:'close',pr_reopened:'branch',pr_check_failed:'info',pr_checked:'branch',card_refined:'edit',card_refine_failed:'info',card_refine_retry:'edit',triage_returned:'back',link_cancelled:'alert',link_ignored:'info',guidance:'book',sources:'layers',source_included:'layers',sources_frozen:'layers',sources_used:'layers',awaiting_approval:'clock',rule_blocked:'shield',rule_accepted:'check',converted:'back',rule_flag:'flag',proposal_approved:'check',proposal_returned:'back',created:'plus',rework:'code',control:'team',priority:'flag',edited:'edit',cycles:'plus',limits:'clock',cycle_limit:'alert',impasse:'alert',error:'alert',waiting:'clock',waiting_resources:'gauge',recovery:'info',pr_open:'branch',check:'shield',vm_retry:'alert',notice_sent:'message',notice_failed:'message',ref:'branch',guided:'message',moved:'team',closed:'check',target_conflict:'branch',self_decision:'compass',follow_up_opened:'plus',follow_up_cited:'layers',auto_retry:'arrow',auto_retry_resolved:'check',auto_retry_resumed:'check',auto_retry_unclassified:'alert',praxis_failure:'alert',environment_created:'layers',environment_recreated:'layers',environment_started:'arrow',environment_stopped:'clock',environment_removed:'close',environment_disk_wait:'gauge',environment_base:'layers',environment_restarted:'arrow',environment_restored:'back',environment_repair:'shield',environment_reference_changed:'info'};
const stageIcons={analysis:'search',development:'code',testing:'shield',review:'eye',publish:'branch'};
// The report of a run in Execuções: its summary and findings (findingsHTML), then the checks, each
// with how it went; the output of a failed one is folded under the list (all, with the command).
Object.assign(eventTitles,{gate_reuse:'Reuso de verificações',scope_accepted:'Escopo da entrega confirmado',report_repair:'Correção do parecer',partial_delivery:'Entrega parcial',environment_wait:'Ambiente de teste indisponível',session_resumed:'Conversa do papel retomada',session_new:'Conversa nova do papel',bench_trimmed:'Bancada acima do teto de disco',bench_removed:'Bancada removida',bench_reset:'Sessões e bancada recomeçadas'});
Object.assign(eventIcons,{gate_reuse:'shield',scope_accepted:'user',report_repair:'edit',partial_delivery:'clock',environment_wait:'clock',session_resumed:'message',session_new:'message',bench_trimmed:'gauge',bench_removed:'info',bench_reset:'user'});
// The reopenings of the session of a stage (decision 84): what the controller could not accept
// in the report and what came of each one.
// The agent of the stage ran out of time and its session was reopened for a partial report.
function runPartial(r){
  if(!r.partial)return '';
  const results={delivered:'o agente entregou o parecer do que já tinha comprovado, e a etapa seguiu com ele',kept:'o agente entregou o parecer do que já tinha comprovado; a etapa terminou pelo limite de tempo, com o parecer registrado',failed:'o agente não entregou o parecer parcial'};
  return `<p class="px-muted">O tempo do agente acabou e a sessão dele foi reaberta para uma entrega parcial: ${results[r.partial.result]||(r.status==='running'?'em andamento':'interrompida com a rodada')}.</p>`;
}
// How the run used the conversation of its role (decision 89) and how its workspace came (decision
// 90): resumed or new and why, the conversation and the entry, its short id in the harness and the
// context of the first call (with Claude Code, a conversation really resumed starts with all of it).
function runSession(r){
  const s=r.session;if(!s)return '';
  const role={dev:'desenvolvimento',qa:'testes',review:'homologação'}[s.role]||s.role;
  const how=s.mode==='resumed'?`retomou a conversa do papel (${role}): conversa ${esc(s.number)}, entrada ${esc(s.entry)}`:`começou conversa nova do papel (${role}): conversa ${esc(s.number)}, ${esc(sessionReasonNames[s.reason]||s.reason||'')}`;
  const extra=[s.harness_id?`sessão ${esc(s.harness_id)}`:'',s.context_tokens?`contexto da primeira chamada ${Number(s.context_tokens).toLocaleString('pt-BR')} tokens`:'',s.compactions?`${esc(s.compactions)} resumo(s) da conversa`:'',s.bytes?`conversa com ${(s.bytes/1048576).toLocaleString('pt-BR',{maximumFractionDigits:1})} MB`:''].filter(Boolean).join(' · ');
  const bench=s.bench==='warm'?'Bancada quente'+(s.bench_reason?` (${esc(benchReasonNames[s.bench_reason]||s.bench_reason)})`:''):s.bench==='cold'?`Bancada fria (${esc(benchReasonNames[s.bench_reason]||s.bench_reason||'')})`:'';
  const seed=s.bench_files?` A VM nova recebeu ${flowNum(s.bench_files)} arquivo(s) da bancada (${(s.bench_bytes/1048576).toLocaleString('pt-BR',{maximumFractionDigits:1})} MB${s.bench_seed_ms?`, extraídos em ${(s.bench_seed_ms/1000).toLocaleString('pt-BR',{maximumFractionDigits:1})} s`:''}).`:'';
  const skipped=s.bench_skipped?` ${flowNum(s.bench_skipped)} arquivo(s) da bancada ficaram fora da VM (nome ou caminho que o Windows não aceita, ou link; nomes no log).`:'';
  return `<p class="px-muted">Sessão: ${how}.${extra?' '+extra+'.':''}${bench?' '+bench+'.':''}${seed}${skipped}</p>`;
}
function runRepairs(r){
  if(!r.repairs?.length)return '';
  const results={corrected:'corrigido pelo agente na mesma sessão',refused:'recusado de novo',failed:'a sessão não pôde ser reaberta',interrupted:'interrompida com a rodada'};
  return `<div class="px-muted"><p>Parecer devolvido ao agente na mesma sessão, sem refazer a etapa (${r.repairs.length}x):</p><ul>${r.repairs.map(x=>`<li>${esc(x.refusal)} — ${results[x.result]||'em correção'}</li>`).join('')}</ul></div>`;
}
const runFindings=r=>findingsHTML(r.report?.findings,{summary:r.report?.summary||'',key:'r'});
// Counts describe only the cases the tool recorded; they never approve or waive a check.
const caseState=s=>({complete:'Resultado completo',incomplete:'Resultado incompleto',indeterminate:'Resultado indeterminado'}[s]||'Resultado indeterminado');
const caseStatus=s=>({passed:'Passou',failed:'Falhou',not_run:'Não executado'}[s]||'Indeterminado');
const caseReason=s=>({pending:'Não chegou a executar',skipped:'Não executado por seleção ou condição do teste',interrupted:'Execução interrompida',not_executed:'Não executado',setup_failed:'Preparação do teste falhou',timeout:'Tempo esgotado'}[s]||s);
const caseDuration=c=>`${(Math.max(0,Number(c.duration_ms)||0)/1000).toFixed(1)} s${c.duration_complete?'':' · medição incompleta'}`;
const caseTotals=r=>['passed','failed','not_run'].map(s=>`${r.counts&&(r.total>0||!r.cases?.length)?r.counts[s]||0:(r.cases||[]).filter(c=>c.status===s).length} ${s==='passed'?'passaram':s==='failed'?'falharam':'não executados'}`).join(' · ');
const casePages=new Map();let casePageSerial=0;
function casePageHTML(items,render,limit=25){
  const first=items.slice(0,limit).map(render).join('');if(items.length<=limit)return first;
  const key=String(++casePageSerial);casePages.set(key,{items,render,limit,shown:limit});
  return `<div class="case-page">${first}<button type="button" class="px-btn px-btn--sm" data-case-page="${key}">Mostrar mais ${Math.min(limit,items.length-limit)} (${items.length-limit} restantes)</button></div>`;
}
function caseEvidenceHTML(paths,runID){
  if(!paths?.length)return '';
  return `<ul class="case-evidence">${[...new Set(paths)].map(p=>`<li><span${runID?` data-case-run="${esc(runID)}" data-case-file="${esc(p)}"`:''}>${esc(p)}</span></li>`).join('')}</ul>`;
}
function caseFullResultsHTML(result,runID){
  if(result.report_state!=='valid')return '';
  const file=result.evidence?.find(p=>p.split('/').pop()==='casos-normalizados.json');
  return file&&runID?`<p><span data-case-run="${esc(runID)}" data-case-file="${esc(file)}" data-case-label="Baixar resultados completos">Resultados completos: ${esc(file)}</span></p>`:'';
}
function caseDiagnostic(c){
  const pairs=[['Identificador do caso',c.case_id],['Assinatura da falha',c.signature],['Tipo da falha',c.failure_type],['Revisão do teste',c.source_digest]].filter(([,v])=>v);
  return pairs.length?`<details><summary>Identificação para diagnóstico</summary><dl class="case-diagnostic">${pairs.map(([k,v])=>`<dt>${esc(k)}</dt><dd class="mono">${esc(v)}</dd>`).join('')}</dl></details>`:'';
}
function caseResultHTML(c,runID){
  const place=[c.file,...(c.suite||[]),c.project,c.variant].filter(Boolean).join(' › ');
  return `<details class="case-result"><summary><strong>${esc(caseStatus(c.status))}</strong> · ${esc(c.name||'Caso sem nome')}${c.flaky?' · instável entre tentativas':''}${c.expected_failure?' · falha esperada pelo teste':''} · ${esc(caseDuration(c))}</summary>`+
    (place?`<p class="px-muted">${esc(place)}</p>`:'')+(c.reason?`<p>${esc(caseReason(c.reason))}</p>`:'')+(c.message?`<pre>${esc(c.message)}</pre>`:'')+caseEvidenceHTML(c.evidence,runID)+
    (c.attempts?.length?`<details><summary>Tentativas (${c.attempts.length})</summary><div class="case-attempts">${casePageHTML(c.attempts,(a,i)=>`<div><strong>Tentativa ${i+1} · ${esc(caseStatus(a.status))}</strong> · ${esc(caseDuration(a))}${a.reason?`<p>${esc(caseReason(a.reason))}</p>`:''}${a.message?`<pre>${esc(a.message)}</pre>`:''}${caseEvidenceHTML(a.evidence,runID)}${caseDiagnostic(a)}</div>`,10)}</div></details>`:'')+caseDiagnostic(c)+'</details>';
}
function caseResultsHTML(result,runID){
  if(!result)return '';
  const cs=result.cases||[],total=Math.max(cs.length,result.total||0),groups=[['failed','Casos que falharam'],['not_run','Casos não executados'],['passed','Casos que passaram']],known=new Set(groups.map(([s])=>s));
  const detail=groups.map(([status,title])=>{const cases=cs.filter(c=>c.status===status);return cases.length?`<details${status!=='passed'?' open':''}><summary>${esc(title)}${result.truncated?' na amostra':''} (${cases.length})</summary>${casePageHTML(cases,c=>caseResultHTML(c,runID))}</details>`:''}).join('');
  const unknown=cs.filter(c=>!known.has(c.status));
  const context=[result.adapter?`Ferramenta: ${result.adapter}${result.tool_version?' '+result.tool_version:''}`:'',result.selection?.length?'Seleção: '+result.selection.join(', '):'',result.truncated?'Amostra parcial: consulte os resultados completos para identificação.':result.comparable?'Identificação disponível para comparação; exige conferir o ambiente.':'Identificação insuficiente para comparação automática.'].filter(Boolean);
  return `<section class="case-results"><p><strong>${esc(caseState(result.state))}</strong>${total?` · Casos registrados: ${caseTotals(result)}`:' · Nenhum caso individual identificado.'}</p>`+
    (result.reason?`<p>${esc(result.reason)}</p>`:'')+(result.truncated?`<p>Detalhes de ${cs.length} de ${total} casos nesta amostra. Os totais acima abrangem todos os casos registrados.</p>${caseFullResultsHTML(result,runID)}`:'')+detail+(unknown.length?`<details open><summary>Casos indeterminados (${unknown.length})</summary>${casePageHTML(unknown,c=>caseResultHTML(c,runID))}</details>`:'')+
    `<details><summary>Contexto da execução dos casos</summary>${context.map(s=>`<p class="px-muted">${esc(s)}</p>`).join('')}<p class="px-muted">Estes dados não dispensam falhas nem alteram o aceite.</p>${caseEvidenceHTML(result.evidence,runID)}</details></section>`;
}
function bindCaseEvidence(root){
  if(!root)return;
  for(const button of $$('[data-case-page]',root)){
    const key=button.dataset.casePage,page=casePages.get(key);if(!page)continue;casePages.delete(key);
    button.onclick=()=>{const start=page.shown;page.shown=Math.min(start+page.limit,page.items.length);button.insertAdjacentHTML('beforebegin',page.items.slice(start,page.shown).map((item,i)=>page.render(item,start+i)).join(''));const parent=button.parentElement,left=page.items.length-page.shown;if(left)button.textContent=`Mostrar mais ${Math.min(page.limit,left)} (${left} restantes)`;else button.remove();bindCaseEvidence(parent);};
  }
  for(const key of casePages.keys())if(!document.querySelector(`[data-case-page="${key}"]`))casePages.delete(key);
  const groups=new Map();for(const el of $$('[data-case-file]',root)){const id=el.dataset.caseRun;if(!groups.has(id))groups.set(id,[]);groups.get(id).push(el);}
  for(const [id,elements] of groups){
    const run=state.detail?.runs?.find(r=>r.id===id),proof=state.detail?.proofs?.find(p=>p.results?.some(r=>r.run_id===id));
    const finished=run?.finished_at||(proof&&!['queued','running'].includes(proof.status));
    runFiles({id,finished_at:finished}).then(files=>{
    const byName=new Map(files.map(f=>[f.name,f]));
    for(const el of elements){if(!el.isConnected)continue;const file=byName.get(el.dataset.caseFile);if(file)el.innerHTML=`<a href="${esc(file.url)}" download>${esc(el.dataset.caseLabel||file.name)}</a>`;else el.title='Arquivo não disponível na listagem desta execução';}
    }).catch(()=>{});
  }
}
// The failure of an official check observed also on the commit of the target, without the demand (decision 96).
function baseCovered(c){return ['covered','whole','stalled'].includes(c?.baseline?.result);}
function baseLine(c){if(c.baseline.result==='stalled')return 'reprovou de novo as mesmas falhas no mesmo código, que o desenvolvimento devolveu sem mudar; segue com ressalva, e a conferência fica com os testes e a homologação';const ref=(c.baseline_applications||[]).map(a=>a.follow_up_ref).find(Boolean);return (c.baseline.result==='whole'?'falhou inteira com e sem a demanda (também no commit de destino, sem ela); por isso não separa o que é desta demanda':'falhou também na base (mesmo caso e assinatura)')+(ref?'; separado em '+ref:'');}

function runChecks(r,all){
  const cs=r.checks||[];if(!cs.length)return '';
  const how=c=>c.reused?.trigger?(c.passed&&!c.waived&&!c.decision_applications?.length?'passou por reuso do resultado do commit':'falhou; aceite registrado na origem, reusado do resultado do commit'):c.reused?'passou por reuso da rodada completa':c.skipped?'não se aplica':c.passed?'passou, executada nesta rodada':c.effective_passed===true?'falhou; aceite por decisão delimitada registrado nesta execução':baseCovered(c)?baseLine(c):c.waived?'falhou; dispensa humana registrada nesta execução':c.failure?.reason==='timeout'?'tempo esgotado':c.failure?.reason==='infrastructure'?(c.case_results?.report_state==='invalid'?'resultado não aceito pelo controlador':'ambiente indisponível'):'falhou';
  return `<div class="px run-checks">${r.gate_reuse?`<p class="px-muted">${esc(r.gate_reuse.reason)}</p>`:''}<ul class="ctl-checks">${cs.map(c=>`<li class="${c.passed?'ok':'failed'}">${icon(c.passed?'check':'alert')}<span>${esc(c.name)} · ${how(c)}${c.reused?` · origem ${esc(c.reused.run_id)}${c.reused.trigger?` (${esc(triggerNames[c.reused.trigger]||c.reused.trigger)})`:''}, commit ${esc(c.reused.candidate_sha)}, ${esc(c.reused.finished_at)} (${(c.reused.duration_ms/1000).toFixed(1)} s na origem)`:c.skipped?'':' · '+esc(caseDuration(c))}${all&&c.artifacts?.length?` · ${c.artifacts.length} arquivo(s) de evidência em Arquivos e evidências da execução`:''}</span></li>`).join('')}</ul>`+
    cs.map((c,i)=>`<div class="check-cases">${c.decision_applications?.length?`<p>Aplicações registradas nesta execução; a validade é conferida novamente antes de continuar ou publicar.</p><ul>${c.decision_applications.map(a=>`<li>${esc(a.whole_check?'Verificação inteira sem granularidade':a.case_id)} · decisão ${esc(a.decision_id)} v${esc(a.revision)} · ${esc(a.by)} · válida até ${esc(date(a.expires_at))}. ${esc(a.reason)}</li>`).join('')}</ul>${c.effective_passed===false?'<p>Outras falhas ou condições continuam bloqueando esta verificação.</p>':''}`:''}${c.baseline?`<p>${esc(baseCovered(c)?baseLine(c):'Comparada com o commit de destino, sem a demanda: '+c.baseline.detail)}${c.baseline.reused?' (resultado da base reaproveitado)':''}.</p>${c.baseline_applications?.length&&!baseCovered(c)?`<p>Casos que falham também na base: ${esc(c.baseline_applications.map(a=>a.name).join(', '))}.</p>`:''}${c.baseline.result==='whole'?`<p>A comparação das duas saídas, com e sem a demanda, foi pedida aos testes e à homologação.</p>`+pxMore(`Ver a saída de ${c.name} no commit de destino, sem a demanda (${lineSize(c.baseline.base_output_tail)})`,(c.baseline.base_output_tail||'(sem saída guardada)')+((c.baseline.base_artifacts||[]).length?'\n\nEvidências: '+c.baseline.base_artifacts.join(', '):''),'b'+i):''}`:''}${c.case_results?`<h4>${esc(c.name)} · resultados por caso</h4>${caseResultsHTML(c.case_results,r.id)}`:''}${all||!c.passed?pxMore(`Ver a saída de ${c.name}${c.passed?'':', que falhou'} (${lineSize(c.output)})`,(c.command?'$ '+c.command+'\n\n':'')+(c.output||''),'c'+i):''}</div>`).join('')+'</div>';
}
// One action of a demand, the same from its page and from outside it (the board, the list). On the
// page a decision of the next step leads to its block in Agora (decideHere); elsewhere it opens the
// decision dialog. The others are posted. back reopens what a dialog replaced;
// done shows the result; pick is the option the dialog marks ('' for none; by default the one the
// action names).
// The actions that ask first (confirmDialog), with what the engine does: Control (cancel), ApplyLimits
// (limits), RefreshSources (sources). Cancelling has no way back: nothing resumes, frees or moves a
// cancelled demand.
function actionAsk(act,d,c){
  if(act==='cancel')return {title:`Cancelar ${demandNo(d)}?`,name:d.title,
    text:['A demanda sai do fluxo de vez: cancelada, ela não pode ser retomada, liberada nem movida.'+(d.status==='running'?' A etapa em execução é interrompida.':''),'Artefatos e branch ficam preservados para um desenvolvedor humano continuar por outros meios.'],
    button:'Cancelar demanda',back:'Manter a demanda',danger:true};
  if(act==='limits')return {title:`Aplicar os limites de tempo do cadastro ${demandNo(d,'a')}?`,name:d.title,
    text:'Os limites de tempo atuais do cadastro do produto passam a valer para esta demanda:',list:c?.limit_changes||[],
    after:['O restante do produto continua como estava quando a demanda foi criada.','Uma demanda parada por falha volta para a fila, a menos que tenha parado pelo limite de ciclos.'],
    button:'Aplicar limites'};
  if(act==='sources')return sourcesAsk(d);
  return null;
}
const actionDone={prioritize:'Demanda priorizada.',deprioritize:'Prioridade removida.',pause:'Demanda pausada.',limits:'Limites do cadastro aplicados.',sources:'Fontes atualizadas.',cancel:'Demanda cancelada.'};
async function demandAction(act,d,runs,{c=cardOf(d.id),button=null,back=null,done=refresh,pick,adv=null}={}){
  if(act==='recheck_prerequisites')return prerequisitesDialog(d,{done,back});
  if(decisionActs.includes(act)){
    if(decideHere(act,d))return;
    const o=decisionFor(act,d,runs,c,pick);if(!o)return;
    // The diagnosis of the coordinator heads the evidence of the dialog (Praxis 2 DS, Decisao).
    if(adv){const a=adviceHTML(adv,d,true);if(o.body)o.body=`<div class="px-stack">${a}${o.body}</div>`;else o.evidence=a+(o.evidence||'');}
    const form=decisionDialog({...o,back,done});
    if(adv&&form){bindAdvice(modal,adv,d,form,done);markAdvice(form,adv);}
    return form;
  }
  if(act==='edit')return editDemandForm(d,back);
  if(act==='move')return moveForm(d,back||(()=>{}));
  if(act==='include_source')return includeSourceForm(d,back);
  if(act==='give_up')return giveUpForm(d);
  if(act==='reopen')return reopenForm(d);
  const asking=actionAsk(act,d,c);
  if(asking&&!await confirmDialog(asking))return;
  const paused=c?c.paused:d.status==='paused';
  if(button)button.disabled=true;
  try{await send('/demands/'+encodeURIComponent(d.id)+'/'+act,{});toast(act==='retry'?(paused?'Demanda liberada.':'Demanda retomada.'):actionDone[act]||'Feito.');await done()}catch(err){toast(err.message)}finally{if(button)button.disabled=false}
  // The button of an action the new state no longer offers is gone with the focus it had: the next
  // step of the page takes it, saying what changed.
  if(button&&!button.isConnected&&document.activeElement===document.body)$('#next-step')?.focus({preventScroll:true});
}
// End a stopped demand without conclusion (engine/giveup.go): the reason is required, and a
// confirmation says what happens before anything is sent. Not cancelling: a person may reopen it.
function giveUpForm(d){
  formDialog('Encerrar sem conclusão',esc('A demanda sai do fluxo com um relatório: o que a parou, o que foi tentado e o motivo. Quando há commits, a branch é publicada sem PR. O card recebe a marca “Praxis não concluiu”. Não é cancelar: alguém pode reabrir com uma orientação.'),
    `<label class="field"><span>Motivo e o que uma pessoa precisa fazer</span><textarea name="text" required maxlength="10000" placeholder="Ex.: a homologação não tem a impressora fiscal; o suporte testa na loja e decide se segue."></textarea></label>`,
    async fd=>{
      if(!await confirmDialog({title:'Encerrar sem conclusão?',name:d.title,text:['A demanda para de andar e fica marcada como “Praxis não concluiu” no quadro, nas listas e no card. A branch é publicada sem PR quando há commits.','Para voltar, alguém com a permissão de decidir demandas reabre com uma orientação.'],button:'Encerrar sem conclusão',danger:true}))throw new Error('Nada foi encerrado.');
      await send('/demands/'+encodeURIComponent(d.id)+'/give-up',{text:fd.get('text')});toast('Demanda encerrada sem conclusão.');
    },'Encerrar');
}
// Reopen a demand ended without conclusion (engine.Reopen): back to the stage and cycle where it
// stopped, with a guidance every later stage receives. Only a person.
function reopenForm(d){
  const r=d.given_up||{},where=stageThe[r.stage]||stageLabel(r.stage||d.stage);
  formDialog('Reabrir com orientação',esc(`A demanda volta para a fila, em ${where}, ciclo ${r.iteration||d.iteration}, com a sua orientação. A marca “${r.refusal?'Fora do alcance do Praxis':'Praxis não concluiu'}” sai das telas; no card, a tag fica e um comentário registra a reabertura.`),
    `<label class="field"><span>Orientação: o que a etapa deve fazer diferente desta vez</span><textarea name="text" required maxlength="10000" placeholder="Ex.: o comando da verificação foi corrigido no cadastro; rode de novo e siga."></textarea></label>`,
    async fd=>{await send('/demands/'+encodeURIComponent(d.id)+'/reopen',{text:fd.get('text')});toast('Demanda reaberta.');},'Reabrir');
}
function editDemandForm(d,back){
  formDialog('Editar pedido','Possível somente enquanto a demanda está no Backlog. A alteração fica registrada na linha do tempo.',
    kindFields(d.kind||'',!!d.visual_proposal,!d.linked_from,d.test?.branch||'')+
    (d.external&&!d.linked_from?'':refField(d.ref||''))+
    field('Título','title',d.title)+area('O que precisa mudar?','description',d.description)+area('Critérios de aceite (requisitos adicionais, regras de teste, escopo)','acceptance',d.acceptance)+
    mentionBox+
    '<details open><summary>Preferência de harness por etapa</summary>'+routingFields(d.stage_harness)+'</details>',
    async fd=>{const value={kind:fd.get('kind'),visual_proposal:fd.has('visual_proposal'),test_branch:fd.get('kind')==='test'?fd.get('test_branch'):'',title:fd.get('title'),description:fd.get('description'),acceptance:fd.get('acceptance'),stage_harness:routingData(fd),mentions:mentions.kept};if(fd.has('ref'))value.ref=fd.get('ref');await send('/demands/'+encodeURIComponent(d.id),value,'PUT');toast('Pedido atualizado.');if(back)setTimeout(back,0);},'Salvar pedido');
  bindKind();bindRef();
  // The mentions that came only from the structured field (an integration) stay unless removed;
  // the ones of the text follow the text.
  const original=textMentions(d.title,d.description,d.acceptance);
  const mentions=requestMentions(modal,()=>d.product,(d.mentions||[]).filter(m=>!original.includes(m.slug)).map(m=>sourceInfo(m.product_id).slug||m.slug));
}
// More cycles for a demand stopped by the cycle limit, or the decision of an impasse, which needs
// the guidance (engine.MoreCycles): the limit grows only for this demand, and only as far as the
// cycles asked need; the demand goes back to development with the pending findings.
function cyclesDecision(d,runs){
  if(costStopped(d))return costDecision(d,runs);
  const it=d.iteration,max=d.product.max_iterations;
  return {d,verb:d.impasse?'Decidir o impasse':'Permitir mais ciclos',
    evidence:reproved(d)?stopHTML(d,runs,'Achados pendentes'):d.error?pxGroup(d.impasse?'O impasse':'Por que parou',pxProse(d.error)):'',
    choice:pxText(d.impasse?'As etapas pediram coisas que não cabem juntas, e mais um ciclo sozinho não resolveria. Escreva a decisão: ela vale para todas as etapas daqui em diante, e a demanda volta ao desenvolvimento.':`Ciclo ${it} de ${max}. A demanda volta ao desenvolvimento com os achados pendentes; o limite muda só para esta demanda.`)+
      pxField('Quantos ciclos a mais?',id=>`<input class="px-input" id="${id}" type="number" name="additional" value="1" min="1" max="10" required>`,'De 1 a 10.')+
      pxField(d.impasse?'Orientação que decide o impasse':'Orientação para as etapas',id=>`<textarea class="px-textarea" id="${id}" name="text" ${d.impasse?'required ':''}placeholder="Ex.: vale a correção mínima; o caso do cliente X fica para outra demanda"></textarea>`,'Vale para todas as etapas daqui em diante e vai no texto do PR.',!d.impasse)+
      strategyField()+
      '<p class="px-field__hint">Para passar a demanda a um desenvolvedor humano, mova o card para Concluída: a branch é publicada sem PR, com o trabalho feito.</p>',
    button:'Permitir e retomar',
    note:f=>{const n=Number($('[name=additional]',f).value);if(!Number.isInteger(n)||n<1||n>10)return 'Informe de 1 a 10 ciclos a mais.';
      return `Depois de confirmar: a demanda volta ao desenvolvimento no ciclo ${it+1} de ${it+n>max||d.cycle_limit?it+n:max}${d.feedback?.length?', com os achados pendentes':''}.`;},
    save:async fd=>{await send('/demands/'+encodeURIComponent(d.id)+'/cycles'+chatQuery(d),{additional:Number(fd.get('additional')),text:fd.get('text')||'',strategy:fd.get('strategy')||''});toast('Ciclos adicionais permitidos.');}};
}
// The cost ceiling of a demand (decision 97): the cycle of its ceiling, the spending in words, the stop
// at it, and the extension only a person gives (cycles, hours or both).
const cycleMax=d=>d.cost?.cycle_ceiling||d.product.max_iterations;
const costStopped=d=>!!(d.cost?.reached&&d.cycle_limit&&d.status==='failed');
const hoursText=h=>(Math.floor((h||0)*10)/10).toFixed(1).replace('.',',')+' h';
const costText=c=>`ciclo ${c.cycle} de ${c.cycle_ceiling} · ${hoursText(c.hours)} de ${c.hour_ceiling} h de execução`;
function costHTML(d){
  const c=d.cost;if(!c)return '';
  const lines=costStopped(d)&&c.cycle_lines?.length?pxGroup('Cada ciclo',`<ul class="proposal-list">${c.cycle_lines.map(l=>`<li>${esc(l)}</li>`).join('')}</ul>`):'';
  const ext=c.extended_by?.length?`<p class="px-muted small">Teto ampliado: ${c.extended_by.map(esc).join('; ')}.</p>`:'';
  return `<p class="px-muted small">Gasto até agora: ${esc(costText(c))}.</p>`+lines+ext;
}
function costDecision(d,runs){
  const c=d.cost,what={cycles:'o teto de ciclos',hours:'o teto de horas de execução',both:'os dois tetos'}[c.reached]||'o teto';
  return {d,verb:'Ampliar o teto de custo',
    evidence:costHTML(d)+(reproved(d)?stopHTML(d,runs,'Achados pendentes'):''),
    choice:pxText(`A demanda chegou a ${what} (${costText(c)}). Só uma pessoa amplia o teto ou encerra a demanda; o coordenador nunca amplia. O teto muda só para esta demanda.`)+
      pxField('Quantos ciclos a mais?',id=>`<input class="px-input" id="${id}" type="number" name="additional" value="${c.reached==='hours'?0:2}" min="0" max="10">`,'De 0 a 10.')+
      pxField('Quantas horas de execução a mais?',id=>`<input class="px-input" id="${id}" type="number" name="hours" value="${c.reached==='cycles'?0:4}" min="0" max="48">`,'De 0 a 48.')+
      pxField('Orientação para as etapas',id=>`<textarea class="px-textarea" id="${id}" name="text" placeholder="Ex.: vale a correção mínima"></textarea>`,'Vale para todas as etapas daqui em diante e vai no texto do PR.',true)+
      strategyField(),
    button:'Ampliar e retomar',
    note:f=>{const n=Number($('[name=additional]',f).value),h=Number($('[name=hours]',f).value);
      if(!Number.isInteger(n)||n<0||n>10||!Number.isInteger(h)||h<0||h>48||n+h===0)return 'Informe de 1 a 10 ciclos ou de 1 a 48 horas a mais (ou os dois).';
      return c.resume==='stage'?'Depois de confirmar: a demanda retoma a etapa em que parou.':'Depois de confirmar: a demanda volta ao desenvolvimento com os achados pendentes.';},
    save:async fd=>{await send('/demands/'+encodeURIComponent(d.id)+'/cycles'+chatQuery(d),{additional:Number(fd.get('additional')),hours:Number(fd.get('hours')),text:fd.get('text')||'',strategy:fd.get('strategy')||''});toast('Teto de custo ampliado.');}};
}
// The contract of the analysis (decision 99, core/contract.go): every question of the analysis in one
// stop, the recommended answer marked, the effect of each option in one line. The server checks again.
const contractWaits=d=>d.status==='awaiting_approval'&&d.contract?.state==='pending';
const contractLeft=d=>(d.contract?.questions||[]).filter(q=>!q.answer);
const contractKinds={question:'Dúvida da análise',proposal:'Proposta',rule:'Regra de negócio',preexisting:'Problema anterior à demanda',unverifiable:'Critério que a plataforma não verifica'};
const contractStates={pending:'AGUARDANDO RESPOSTAS',answered:'RESPONDIDO',returned:'PROPOSTA DEVOLVIDA',converted:'CONVERTIDA EM MELHORIA'};
const contractOpt=(q,id)=>(q.options||[]).find(o=>o.id===id);
// What still waits outside the contract: the prerequisites and the linked demand.
function contractOutside(d){
  const out=[];
  if(d.prerequisites?.state==='pending')out.push('pré-requisitos pendentes (veja as pendências)');
  if(d.link&&!d.link.decision)out.push('a decisão sobre a demanda ligada');
  return out.length?`<div class="banner">Fora desta tela, a demanda também espera: ${esc(out.join('; '))}.</div>`:'';
}
function contractQuestion(q,k,n){
  const opts=(q.options||[]).map(o=>pxOption('ctq'+k,esc(o.id),esc(o.text)+(o.id===q.recommended?' <span class="px-tag">recomendada</span>':''),esc(o.effect),'required'+(o.id===q.recommended?' checked':'')+(o.needs_text?' data-needs-text':''))).join('');
  const facts=[q.assumes?`<dt>Se mantiver a recomendada</dt><dd>${esc(q.assumes)}</dd>`:'',q.searched?`<dt>Onde a análise procurou</dt><dd>${esc(q.searched)}</dd>`:'',q.marked?`<dt>Aviso</dt><dd>${esc(q.marked)}</dd>`:''].join('');
  return `<section class="px-decision" aria-labelledby="ct-t${k}"><header class="px-decision__head"><span class="px-decision__n" aria-hidden="true">${k+1}</span><h3 class="px-decision__title" id="ct-t${k}">${esc(q.question)}</h3><span class="px-tag">${esc(contractKinds[q.kind]||q.kind)}${n>1?` · ${k+1} de ${n}`:''}</span></header>`+
    `<div class="px-decision__body">${facts?`<div class="px-decision__evidence px-stack"><dl class="px-facts">${facts}</dl></div>`:''}<div class="px-decision__choice">${pxChoices('ct-q'+k,'Resposta',opts)}${pxField('Texto da resposta',id=>`<textarea class="px-textarea" id="${id}" name="ctt${k}" maxlength="4000"></textarea>`,'Obrigatório na opção que pede texto (devolver, converter, insistir, responder com as suas palavras).',true)}</div></div></section>`;
}
const contractNeeds=(f,k)=>!!$(`input[name=ctq${k}]:checked`,f)?.hasAttribute('data-needs-text')&&!String($(`[name=ctt${k}]`,f)?.value||'').trim();
function contractDecision(d,runs){
  const qs=contractLeft(d),n=qs.length;if(!n)return null;
  const left=f=>qs.filter((_,k)=>!$(`input[name=ctq${k}]:checked`,f)).length;
  const texts=f=>qs.filter((_,k)=>contractNeeds(f,k)).length;
  return {d,verb:`Responder o contrato da análise (${count(n,'pergunta','perguntas')})`,
    body:`<div class="px-stack"><p class="px-overline">A análise juntou tudo o que precisa de uma pessoa. As recomendadas já estão marcadas: confirme, ou troque o que for diferente.</p>${contractOutside(d)}${qs.map((q,k)=>contractQuestion(q,k,n)).join('')}</div>`,
    ready:f=>left(f)===0&&texts(f)===0,left,
    note:f=>{const l=left(f);if(l)return `Falta responder ${l} de ${n}.`;
      return texts(f)?'Escreva o texto das respostas que pedem texto.':'Depois de confirmar: a demanda segue sem perguntar de novo.';},
    save:async fd=>{await send('/demands/'+encodeURIComponent(d.id)+'/contract'+chatQuery(d),{answers:qs.map((q,k)=>({id:q.id,option:fd.get('ctq'+k),text:String(fd.get('ctt'+k)||'')}))});toast('Contrato respondido.');}};
}
// The record of the contract on the page: each question, its answer, who answered, and whether it kept
// the recommended one; and what development assumed after the analysis.
function contractPanel(d){
  const c=d.contract,ps=d.premises||[];if(!(c?.questions||[]).length&&!ps.length)return '';
  const q=x=>{const o=contractOpt(x,x.answer);return `<li><strong>${esc(x.id)}</strong> · ${esc(contractKinds[x.kind]||x.kind)} · ${esc(x.question)}<div class="small">${x.answer?`<strong>${esc(o?.text||x.answer)}</strong> · ${x.kept?'manteve a recomendada':'trocou a recomendada'} · ${esc(x.by)} · ${esc(date(x.at))}`:'<span class="px-muted">Sem resposta.</span>'}${x.text?` · ${esc(x.text)}`:''}</div></li>`;};
  const p=x=>`<li><strong>${esc(x.id)}</strong> · ${esc(stageNames[x.stage]||x.stage)}, ciclo ${esc(x.iteration)} · ${esc(x.premise)} <span class="px-muted">(${esc(x.why)})</span>${x.scope?' · <strong>muda o escopo: parou para uma pessoa</strong>':''}</li>`;
  return pxPanel('contract-panel','Contrato da análise',c?(contractStates[c.state]||c.state):'PREMISSAS','',
    ((c?.questions||[]).length?`<ol class="proposal-list">${c.questions.map(q).join('')}</ol>`:'')+
    (ps.length?`<div class="detail-label">Assumido depois da análise</div><ul class="proposal-list">${ps.map(p).join('')}</ul>`:''));
}
// The arbitrations of the findings of a demand (decision 98).
const arbResults={upheld:'manteve o achado',overturned:'derrubou o achado (virou observação)',failed:'falhou, sem resultado',no_account:'não houve, por falta de conta'};
const arbTriggers={repeated:'terceira devolução pelo mesmo critério',impasse:'impasse declarado'};
// The automatic re-entries after a failure of the platform (decision 100): each one, the next and the stop
// for whoever administers, with what was tried. "Tentar de novo agora" is the next step, above.
const recoveryResults={retried:'nova tentativa marcada',resolved:'a nova tentativa passou',exhausted:'tentativas esgotadas: falha do Praxis',cost:'tempo esgotado de novo: teto de custo'};
function recoveryHTML(d){
  const r=d.recovery;if(!r||!(r.lines||[]).length)return '';
  const p=r.pending,s=r.stop,ahead=p&&Date.parse(p.until)>now();
  const next=ahead?`<p class="px-muted">Próxima tentativa automática em ${esc(date(p.until))} (${esc(p.attempt)} de ${esc(p.of)}: ${esc(recoveryNames[p.class]||p.class)}). Ela não ocupa vaga nem VM enquanto espera.</p>`:'';
  const stop=s&&d.status==='failed'?`<div class="banner">Falha do Praxis, para quem administra: ${esc(recoveryNames[s.class]||s.class)} em ${esc((stageNames[s.stage]||s.stage).toLowerCase())}, ciclo ${esc(s.iteration)}. ${s.class==='environment'?`O ambiente não voltou depois de ${esc(s.attempts)} conferências`:`${esc(s.attempts)} tentativa(s) automática(s)`}${(s.waits||[]).length?`, com esperas de ${esc(s.waits.join(', '))} min`:''}. Último erro: ${esc(s.error)}${s.watch_minutes?` O Praxis confere a causa sozinho a cada ${esc(s.watch_minutes)} min${s.next_check?` (próxima em ${esc(date(s.next_check))})`:''} e retoma a demanda quando ela passar.`:''}</div>`:'';
  const lines=r.lines.slice(-12).reverse().map(l=>`<li>${esc(date(l.at))} · ${esc(stageNames[l.stage]||l.stage)}, ciclo ${esc(l.iteration)} · ${esc(recoveryNames[l.class]||l.class)}${l.attempt?` · tentativa ${esc(l.attempt)} de ${esc(l.of)}, ${l.wait_minutes?`depois de ${esc(l.wait_minutes)} min`:'na hora'}`:''} · <strong>${esc(recoveryResults[l.result]||l.result)}</strong><div class="small muted">${esc(l.error)}</div></li>`).join('');
  return `<section class="px" aria-labelledby="recovery-title"><h2 class="px-overline" id="recovery-title">Tentativas automáticas depois de falha do Praxis</h2>${stop}${next}<ul class="proposal-list">${lines}</ul></section>`;
}
function arbitrationsHTML(d){
  const list=d.arbitrations||[];if(!list.length)return '';
  return `<section class="px" aria-labelledby="arb-title"><h2 class="px-overline" id="arb-title">Arbitragens de achados</h2><ul class="proposal-list">${list.map(a=>`<li><strong>${esc(a.id)}</strong> · ${esc(arbTriggers[a.trigger]||a.trigger)} · critério ${esc(a.criterion_id)} · achado ${esc(a.finding_id)} “${esc(a.finding_title)}” · ${esc(arbResults[a.result]||a.result)}${a.arbiter_name?` · árbitro ${esc(a.arbiter_name)} (${esc(a.arbiter_harness)}, ${esc(a.choice)})`:''}${a.missing?`<br><span class="px-muted small">Falta: ${esc(a.missing)}</span>`:''}${a.reason&&a.result==='overturned'?`<br><span class="px-muted small">Por quê: ${esc(a.reason)}</span>`:''}${a.why?`<br><span class="px-muted small">${esc(a.why)}</span>`:''}</li>`).join('')}</ul></section>`;
}
// The strategy of a guidance (core.Strategies, from GET /system): optional for a person, it names
// the path so the coordinator does not propose the same one again for the cause.
const strategyOptions=()=>(state.system?.strategies||[]).map(s=>[s.id,s.name.charAt(0).toUpperCase()+s.name.slice(1)]);
function strategyField(value=''){
  const opts=strategyOptions();if(!opts.length)return '';
  return pxField('Estratégia',id=>`<select class="px-input" id="${id}" name="strategy"><option value="">Sem estratégia (outra)</option>${opts.map(([v,l])=>`<option value="${esc(v)}"${v===value?' selected':''}>${esc(l)}</option>`).join('')}</select>`,'Diz qual caminho esta orientação tenta. Se a mesma causa voltar, o coordenador não propõe a mesma estratégia de novo.',true);
}
// Change the route (core next_route): the stopped authoring stage goes to the next rung of the
// escalation route of the product, with an optional guidance, and the demand goes back to the queue.
function nextRouteForm(d,r){
  formDialog('Trocar a rota',`A etapa de ${esc(r.name.toLowerCase())} passa para o ${esc(r.next)} e a demanda volta para a fila. Decisão sua, registrada com o seu nome.`,
    area('Orientação (opcional)','text','','Ex.: o problema está no cálculo do desconto; comece por ele.')+select('Estratégia da orientação','strategy',[['','Sem estratégia (outra)'],...strategyOptions()],''),
    async fd=>{await send('/demands/'+encodeURIComponent(d.id)+'/next-route'+chatQuery(d),{text:fd.get('text')||'',strategy:fd.get('text')?fd.get('strategy')||'':''});toast('Rota trocada; demanda retomada.');setTimeout(refresh,0);},'Trocar a rota');
}
document.addEventListener('click',e=>{
  const b=e.target.closest?.('[data-next-route]');if(!b)return;
  const d=state.detail?.demand,r=state.detail?.routes?.find(x=>x.stage===b.dataset.nextRoute);
  if(d&&r)nextRouteForm(d,r);
});
// Guide and resume (decision 33): the text goes to every stage from now on and to the PR; the
// demand goes back to the queue at the stage where it stopped. To direct a running demand,
// pause it first.
function guideDecision(d,runs){
  const stage=stageNames[d.stage]||d.stage;
  return {d,verb:'Orientar e retomar',evidence:d.error?pxGroup('Por que parou',stopHTML(d,runs)):'',
    choice:pxField('Orientação para o agente',id=>`<textarea class="px-textarea" id="${id}" name="text" required placeholder="Ex.: a impressora física não existe na VM; aceite como evidência o PDF gerado pelo Microsoft Print to PDF. A impressão física será conferida pelo time antes do merge."></textarea>`,'A orientação é uma decisão sua e fica registrada com o seu nome. Se ela aceitar outra forma de comprovação ou dispensar uma verificação, quem faz o merge vê isso no PR.')+strategyField(),
    button:'Orientar e retomar',
    note:()=>`${d.execution_budget?.blocked?'Você autoriza uma tentativa adicional; descreva a condição nova que permite repetir. ':''}Depois de confirmar: a demanda volta para a fila na etapa de ${stage}, com a sua orientação, que vale para esta e para as próximas etapas e vai no texto do PR.`,
    save:async fd=>{await send('/demands/'+encodeURIComponent(d.id)+'/guide'+chatQuery(d),{text:fd.get('text'),strategy:fd.get('strategy')||''});toast('Orientação registrada; demanda retomada.');}};
}
// Move the card (decision 33): testing runs testing and review; review runs only the review; done
// closes. A moved demand never opens a PR: its branch is pushed when it has commits.
function moveForm(d,done){
  if(d.kind==='test'){
    // A test has one stage: the only move is to end it, and nothing is published.
    formDialog('Encerrar o teste','Decisão humana, registrada com o seu nome. O teste do card termina aqui e nada é publicado na branch do card: testes ainda não aprovados ficam fora dela. Para testar de novo depois de corrigir a branch, use Retomar, não esta ação.',
      '<input type="hidden" name="to" value="done">'+area('Por quê','text','','Ex.: o card foi cancelado no board.'),
      async fd=>{await send('/demands/'+encodeURIComponent(d.id)+'/move',{to:'done',text:fd.get('text')});toast('Teste encerrado.');setTimeout(done,0);},'Encerrar o teste');
    $('[name=text]',modal).required=true;return;
  }
  formDialog('Mover card','Decisão humana, registrada com o seu nome. Uma demanda movida termina sem PR: aprovada (ou movida para Concluída), a branch é publicada quando tiver alterações, para o trabalho continuar fora da plataforma.',
    select('Para qual coluna?','to',[['testing','Testes: testar e homologar, sem desenvolvimento'],['review','Homologação: só homologar'],['done','Concluída: encerrar sem PR']],'testing')+
    area('Por quê, e o que testar','text','','Ex.: testar só o cenário de impressão do DAMDFE com QR Code em impressora térmica.')+
    `<div class="form-hint">Se o teste ou a homologação reprovar, a demanda para e espera um humano: ela não volta sozinha ao desenvolvimento. ${d.branch?`Branch: <span class="mono">${esc(d.branch)}</span>.`:''}</div>`,
    async fd=>{await send('/demands/'+encodeURIComponent(d.id)+'/move',{to:fd.get('to'),text:fd.get('text')});toast(fd.get('to')==='done'?'Card movido para Concluída.':'Card movido; a demanda entra na fila.');setTimeout(done,0);},'Mover card');
  $('[name=text]',modal).required=true;
}
// Attachment: support zip of the request (logs, screenshots, examples, prototypes).
// Prerequisites use a separate, append-only collection. Uploading supplies material;
// only a new stage conference can resolve what was missing.
const prerequisiteStates={pending:'PENDENTE',checking:'EM CONFERÊNCIA',resolved:'CONFERIDO'};
const prerequisiteRecheckReady=(ctx,text)=>!!(ctx.ready||(String(text||'').trim()&&String(text||'').trim()!==String(ctx.prerequisites?.last_text||'').trim()));
function prerequisiteItemsHTML(block){
  if(!block?.items?.length)return '<p class="px-muted">Nenhum item pendente registrado.</p>';
  return `<ul class="prerequisite-items">${block.items.map(it=>`<li><strong>${it.kind==='database'?'Base':'Arquivo'}: ${esc(it.reference)}</strong>${it.reason?`<p>${esc(it.reason)}</p>`:''}${it.detail?`<p class="px-muted">Na última conferência: ${esc(it.detail)}</p>`:''}${it.profile_id?`<p class="px-muted">Perfil: <code>${esc(it.profile_id)}</code></p>`:''}</li>`).join('')}</ul>`;
}
// Items a person dismissed stay visible with who and why; a dismissal approves nothing.
function prerequisiteDismissedHTML(list){
  if(!list?.length)return '';
  return `<h3>Itens dispensados</h3><ul class="prerequisite-items">${list.map(x=>`<li><strong>${x.item?.kind==='database'?'Base':'Arquivo'}: ${esc(x.item?.reference)}</strong><p>Dispensado por ${esc(x.by)} em ${esc(date(x.at))}: ${esc(x.text)}</p></li>`).join('')}</ul>`;
}
function prerequisiteSupplementsHTML(d,list){
  if(!list?.length)return '<p class="px-muted">Nenhum arquivo complementar enviado.</p>';
  return list.map(s=>{const a=s.attachment,items=(s.item_ids||[]).map(id=>d.prerequisites?.items?.find(it=>it.id===id)?.reference||id),entries=a.entries||[],shown=entries.slice(0,300);
    return `<details class="prerequisite-supplement"><summary>${esc(a.name)} · ${esc(a.files)} arquivo(s)</summary><p>Enviado por ${esc(a.by)} em ${esc(date(a.at))} · ${esc(fileSize(a.size))}. Itens: ${items.map(esc).join(', ')}.</p><ul class="att-files" aria-label="Arquivos do suplemento">${shown.map(f=>`<li><span>${esc(f.name)}</span><span>${esc(fileSize(f.size))}</span></li>`).join('')}</ul>${entries.length>shown.length?'<p class="px-muted">Baixe o ZIP para ver o inventário completo.</p>':''}<a class="px-btn px-btn--sm" href="/api/v1/demands/${encodeURIComponent(d.id)}/prerequisites/supplements/${encodeURIComponent(a.id)}" download>Baixar ZIP</a></details>`;
  }).join('');
}
// The controller's choice before the run says why; a stage's or a person's says nothing more.
const selectionOrigins={request:'citada no pedido',default:'padrão do produto'};
function selectionOrigin(s){return selectionOrigins[s?.origin]?` · selecionada automaticamente: ${selectionOrigins[s.origin]}`:''}
function prerequisitesHTML(d){
  const p=d.prerequisites;if(!p&&!d.database_selection&&!d.supplements?.length&&!d.dismissed_prerequisites?.length)return '';
  const pending=p?.state==='pending'&&d.status==='prerequisites_pending',checking=p?.state==='checking',historical=p?.state==='pending'&&!pending;
  const text=pending?'A demanda espera os arquivos ou a base solicitados. Enviar material não resolve a pendência: depois, peça uma nova conferência.':historical?'As pendências ficam preservadas no histórico. A demanda não está aguardando o atendimento de pré-requisitos agora.':checking?'O material foi encaminhado para uma nova conferência. A demanda continua dependendo do resultado dessa etapa.':p?.state==='resolved'?'Os pré-requisitos foram conferidos. Isso não substitui os testes nem a homologação da entrega.':'A base selecionada e os arquivos complementares desta demanda ficam registrados aqui.';
  const selected=d.database_selection?`<p>Base selecionada para esta demanda: <strong>${esc(d.database_selection.reference)}</strong> · perfil <code>${esc(d.database_selection.profile_id)}</code>${selectionOrigin(d.database_selection)}.</p>`:'';
  return `<div class="detail-decision">${pxPanel('prerequisites-panel','Pré-requisitos',prerequisiteStates[p?.state]||'BASE DA DEMANDA','',`<p>${text}</p>${selected}${p?.state!=='resolved'?prerequisiteItemsHTML(p):''}${prerequisiteDismissedHTML(d.dismissed_prerequisites)}<button type="button" class="px-btn${pending?' px-btn--primary':''}" data-open-prerequisites>${pending?'Ver pendências e enviar arquivos':'Ver conferência e arquivos'}</button>`)}</div>`;
}
function prerequisiteContextHTML(d,ctx){
  const p=ctx.prerequisites,profiles=ctx.profiles||[],selection=ctx.selection;
  const selected=selection?profiles.find(x=>x.id===selection.profile_id):null;
  const historical=p?.state==='pending'&&(ctx.status||d.status)!=='prerequisites_pending';
  const bases=profiles.length?`<ul>${profiles.map(p=>`<li><strong>${esc(p.name)}</strong> · <code>${esc(p.id)}</code>${p.default?' · base padrão do produto':''}${p.aliases?.length?` · apelidos: ${p.aliases.map(esc).join(', ')}`:''}${p.env?.length?`<br><span class="px-muted">Variáveis cadastradas: ${p.env.map(esc).join(', ')}</span>`:'<br><span class="px-muted">Sem variáveis cadastradas.</span>'}</li>`).join('')}</ul>`:'<p class="px-muted">Nenhuma base autorizada no cadastro atual.</p>';
  return `<p>${historical?'As pendências ficam preservadas no histórico. A demanda não está aguardando o atendimento de pré-requisitos agora.':p?.state==='resolved'?'A conferência dos pré-requisitos foi concluída. Testes e homologação continuam obrigatórios.':p?.state==='checking'?'Nova conferência solicitada. Aguarde o resultado da etapa.':p?'Complete os itens abaixo e peça uma nova conferência. O envio de arquivos e a alteração do cadastro não aprovam a demanda.':'Base e material complementar registrados nesta demanda.'}</p>${selection?`<p>Base selecionada: <strong>${esc(selected?.name||selection.reference)}</strong> · perfil <code>${esc(selection.profile_id)}</code>${selectionOrigin(selection)}.</p>`:''}${prerequisiteItemsHTML(p)}${prerequisiteDismissedHTML(ctx.dismissed)}<details><summary>Bases autorizadas atuais (${profiles.length})</summary>${bases}<p>Endereço, caminho, usuário e senha ficam no cofre; não são exibidos aqui.</p></details>${can('products.manage')?'<button type="button" class="px-btn px-btn--sm" data-prerequisite-product>Abrir cadastro do produto</button>':'<p class="px-muted">Para cadastrar ou corrigir uma base, peça a quem administra os produtos.</p>'}${ctx.problems?.length?`<div class="px-banner px-banner--fail"><div><strong>${historical?'Pendências registradas':'Ainda falta'}</strong><ul>${ctx.problems.map(p=>`<li>${esc(p)}</li>`).join('')}</ul></div></div>`:''}<h3>Material enviado</h3>${prerequisiteSupplementsHTML({...d,prerequisites:p},ctx.supplements)}`;
}
async function prerequisitesDialog(d,{done=refresh,back=null}={}){
  let ctx;
  try{ctx=await request('/demands/'+encodeURIComponent(d.id)+'/prerequisites');}catch(err){toast(err.message);return;}
  const p=ctx.prerequisites,pending=p?.state==='pending'&&(ctx.status||d.status)==='prerequisites_pending',files=(p?.items||[]).filter(it=>it.kind==='file');
  modal.className='';
  modal.innerHTML=`<div class="modal-head"><div><h2 id="modal-title">Pré-requisitos da demanda</h2><p>${esc(d.title)}</p></div><button type="button" class="icon-btn" data-dismiss aria-label="Fechar">${icon('close')}</button></div><div class="modal-body" id="prerequisites-body">${prerequisiteContextHTML(d,ctx)}${pending&&files.length&&can('demands.create')?`<form id="prerequisite-upload"><h3>Enviar os arquivos solicitados</h3><p>Envie um ZIP com os arquivos solicitados. Selecione os itens atendidos por ele. O material fica registrado com sua autoria e não substitui o anexo do pedido.</p><fieldset><legend>Itens atendidos pelo ZIP</legend>${files.map(it=>`<label class="check"><input type="checkbox" name="item_ids" value="${esc(it.id)}">${esc(it.reference)}</label>`).join('')}</fieldset><label class="field"><span>Arquivo ZIP</span><input type="file" name="attachment" accept=".zip,application/zip" required><small>${attachmentHint}</small></label><button type="submit" class="px-btn">Enviar material</button><p class="px-muted" data-upload-status role="status"></p></form>`:''}${pending&&can('demands.operate')?`<form id="prerequisite-recheck"><h3>Conferir novamente</h3><p>A etapa fará uma nova conferência dos arquivos e da base. Esta ação não aprova nem conclui a demanda.</p>${area('Esclarecimento ou observação','text','','Informe o que foi disponibilizado ou onde o arquivo já está')}<button type="submit" class="px-btn px-btn--primary"${ctx.ready?'':' disabled'}>Conferir novamente</button>${ctx.ready?'':'<p class="px-muted">Disponibilize os itens indicados ou escreva um esclarecimento novo, por exemplo, onde o arquivo já está. A etapa deverá comprovar a disponibilidade.</p>'}<p class="px-muted" data-recheck-status role="status"></p></form>`:''}${pending&&p.items?.length&&can('demands.decide')?`<form id="prerequisite-dismiss"><h3>Dispensar itens</h3><p>Para um item que ninguém pode atender. O item sai da pendência e não é pedido de novo nesta demanda; sem outros itens, a demanda volta à fila na etapa que parou. Dispensar não confere a base, não fornece o material e não aprova a demanda.</p><fieldset><legend>Itens dispensados</legend>${p.items.map(it=>`<label class="check"><input type="checkbox" name="item_ids" value="${esc(it.id)}">${it.kind==='database'?'Base':'Arquivo'}: ${esc(it.reference)}</label>`).join('')}</fieldset>${area('Motivo da dispensa (obrigatório)','text','','Por que ninguém pode atender o item e como a etapa deve seguir')}<button type="submit" class="px-btn">Dispensar</button><p class="px-muted" data-dismiss-status role="status"></p></form>`:''}</div><div class="modal-foot"><button type="button" class="px-btn" data-refresh-prerequisites>Atualizar pendências</button><button type="button" class="px-btn" data-dismiss>Fechar</button></div>`;
  const close=()=>{modal.close();if(back)back();};
  $$('[data-dismiss]',modal).forEach(b=>b.onclick=close);
  $('[data-refresh-prerequisites]',modal).onclick=()=>prerequisitesDialog(d,{done,back});
  const productButton=$('[data-prerequisite-product]',modal);
  if(productButton)productButton.onclick=async()=>{try{const products=await request('/products'),product=products.find(x=>x.id===d.product_id);if(!product)throw new Error('Produto não encontrado.');productForm(product);}catch(err){toast(err.message);}};
  const up=$('#prerequisite-upload',modal),recheck=$('#prerequisite-recheck',modal);
  if(up)up.onsubmit=async e=>{e.preventDefault();const b=$('button[type=submit]',up),message=$('[data-upload-status]',up),fd=new FormData(up),file=fd.get('attachment'),ids=fd.getAll('item_ids');
    try{if(!ids.length)throw new Error('Selecione ao menos um item atendido pelo ZIP.');if(!file?.name)throw new Error('Envie um ZIP com os arquivos solicitados.');await loadLimits();checkZip(file);b.disabled=true;message.textContent='Enviando material…';const body=new FormData();body.append('revision',String(p.revision));body.append('item_ids',JSON.stringify(ids));body.append('attachment',file);await upload('/demands/'+encodeURIComponent(d.id)+'/prerequisites/supplements',body);toast('Material enviado. A pendência ainda precisa de nova conferência.');await done();await prerequisitesDialog(d,{done,back});}catch(err){message.textContent=err.message;}finally{b.disabled=false;}
  };
  if(recheck){const sync=()=>{$('button[type=submit]',recheck).disabled=!prerequisiteRecheckReady(ctx,new FormData(recheck).get('text'));};recheck.addEventListener('input',sync);sync();}
  if(recheck)recheck.onsubmit=async e=>{e.preventDefault();const b=$('button[type=submit]',recheck),message=$('[data-recheck-status]',recheck);b.disabled=true;
    try{await send('/demands/'+encodeURIComponent(d.id)+'/prerequisites/recheck',{revision:p.revision,text:String(new FormData(recheck).get('text')||'')});modal.close();toast('Nova conferência solicitada. Aguarde o resultado da etapa.');await done();}catch(err){message.textContent=err.message;}finally{b.disabled=!prerequisiteRecheckReady(ctx,new FormData(recheck).get('text'));}
  };
  const dismiss=$('#prerequisite-dismiss',modal);
  if(dismiss)dismiss.onsubmit=async e=>{e.preventDefault();const b=$('button[type=submit]',dismiss),message=$('[data-dismiss-status]',dismiss),fd=new FormData(dismiss),ids=fd.getAll('item_ids'),text=String(fd.get('text')||'').trim();
    if(!ids.length){message.textContent='Selecione ao menos um item.';return;}
    if(!text){message.textContent='Explique por que o item é dispensado.';return;}
    const names=(p.items||[]).filter(it=>ids.includes(it.id)).map(it=>it.reference),rest=(p.items||[]).length-ids.length;
    if(!await confirmDialog({title:ids.length===1?'Dispensar este item?':`Dispensar ${ids.length} itens?`,name:d.title,list:names,text:['O item deixa de ser pedido nesta demanda e fica registrado como dispensado, com seu nome e o motivo. O motivo vai às etapas e ao PR como orientação.',rest?`Continuam pendentes ${rest} item(ns).`:'Sem outros itens, a demanda volta à fila na etapa que parou.'],after:'A dispensa não confere a base, não fornece o material e não aprova a demanda.',button:'Dispensar',danger:true}))return;
    b.disabled=true;
    try{await send('/demands/'+encodeURIComponent(d.id)+'/prerequisites/dismiss',{revision:p.revision,item_ids:ids,text});toast(rest?'Item dispensado. A demanda continua aguardando os demais.':'Itens dispensados. A demanda voltou à fila.');await done();if(rest)await prerequisitesDialog(d,{done,back});else modal.close();}catch(err){message.textContent=err.message;}finally{b.disabled=false;}
  };
  if(!modal.open)modal.showModal();
}
function bindPrerequisites(root,d){$$('[data-open-prerequisites]',root).forEach(b=>b.onclick=()=>prerequisitesDialog(d));}

// Like the request, it is included or swapped only in the Backlog. Removing it is possible later
// too (material sent by mistake), while no stage executes with it. The server checks permission and state.
let attachmentLimits=null;
async function loadLimits(){if(!attachmentLimits){try{attachmentLimits=(await request('/limits')).attachment}catch{}}return attachmentLimits;}
const fileSize=n=>{const f=v=>v.toLocaleString('pt-BR',{minimumFractionDigits:1,maximumFractionDigits:1});return n>=1048576?f(n/1048576)+' MB':n>=1024?f(n/1024)+' KB':n+' bytes';};
const attachmentHint='Não inclua senhas, tokens nem dados pessoais desnecessários: os agentes e todos que podem ler a demanda veem o conteúdo.';
function checkZip(file){
  if(!/\.zip$/i.test(file.name))throw new Error('Envie o material de apoio como um arquivo .zip.');
  if(attachmentLimits&&file.size>attachmentLimits.max_zip)throw new Error('O anexo excede o limite ('+attachmentLimits.text+').');
}
function attachmentBlock(d,backlog){
  const a=d.attachment,gone=d.attachment_removed,may=can('demands.create'),running=!backlog&&d.status==='running';
  const acts=(may&&backlog?`<button type="button" class="btn small" data-att="replace">${icon('clip')}${a?'Trocar anexo':'Anexar material'}</button>`:'')+
    (may&&a&&!running?`<button type="button" class="btn small danger" data-att="${backlog?'remove':'remove-late'}">Remover anexo</button>`:'');
  if(!a)return (gone?`<p class="small">O anexo <strong>${esc(gone.name)}</strong> foi removido por ${esc(gone.by)} em ${esc(date(gone.at))}, depois do início da demanda. As etapas seguintes não o recebem.</p>`:'<p class="muted small">Nenhum anexo. Logs, prints, exemplos e protótipos ajudam o time a entender o problema.</p>')+(acts?`<div class="actions att-actions">${acts}</div>`:'');
  const late=may&&!backlog?`<p class="muted small att-late">${running?'Uma etapa está em execução com este anexo. Para removê-lo, pause a demanda ou aguarde a etapa terminar.':'Depois que um agente assume a demanda, o anexo não pode ser trocado. Se foi enviado por engano, pode ser removido.'}</p>`:'';
  const shown=a.entries.slice(0,300);
  return `<div class="att-head">${icon('clip')}<div><strong>${esc(a.name)}</strong><span>${esc(fileSize(a.size))} · ${esc(a.files)} arquivo(s) · ${esc(fileSize(a.uncompressed))} descompactados · enviado por ${esc(a.by)} em ${esc(date(a.at))}</span></div></div>`+
    `<ul class="att-files" aria-label="Arquivos do anexo">${shown.map(f=>`<li><span>${esc(f.name)}</span><span>${esc(fileSize(f.size))}</span></li>`).join('')}</ul>${a.entries.length>shown.length?`<p class="muted small">E mais ${esc(a.entries.length-shown.length)} arquivo(s); baixe o zip para ver todos.</p>`:''}`+
    `<div class="actions att-actions"><a class="btn small" href="/api/v1/demands/${encodeURIComponent(d.id)}/attachment" download>Baixar zip</a>${acts}</div>`+late;
}
// backlog: no agent took the demand yet; only who may open demands changes the attachment.
// The block is shown when there is an attachment, a removed one, or one may be included.
const attachmentShown=(d,backlog)=>!!(d.attachment||d.attachment_removed||(can('demands.create')&&backlog));
const attachmentPill=(d,backlog)=>backlog?'EDITÁVEL NO BACKLOG':d.attachment?'PRESERVADO':'REMOVIDO';
function bindAttachment(root,d,done){
  if(!root)return;
  const path='/demands/'+encodeURIComponent(d.id)+'/attachment';
  $$('[data-att]',root).forEach(b=>b.onclick=async()=>{
    if(b.dataset.att!=='replace'){
      // engine.RemoveAttachment: the zip is deleted and the removal goes to the history; in the
      // Backlog another one may be attached, after it never again.
      const a=d.attachment,late=b.dataset.att==='remove-late';
      if(!await confirmDialog({title:`Remover o anexo ${demandNo(d,'de')}?`,name:a?`${a.name} · ${fileSize(a.size)} · ${a.files} arquivo(s)`:'',
        text:late?['O zip é apagado do controlador e as próximas etapas não o recebem. As etapas já concluídas trabalharam com ele.','Depois que um agente assumiu a demanda não é possível enviar outro anexo: a remoção não tem volta. Ela fica registrada na demanda com o seu nome.']:
          ['O zip é apagado do controlador, e o painel não tem como recuperá-lo: se precisar dele, baixe antes.','Enquanto a demanda estiver no Backlog, dá para anexar outro zip. A remoção fica no histórico da demanda.'],
        button:'Remover anexo',back:'Manter o anexo',danger:true}))return;
      b.disabled=true;try{await request(path,{method:'DELETE'});toast('Anexo removido.');await done()}catch(err){toast(err.message)}finally{b.disabled=false}
      return;
    }
    // Created on demand: a periodic re-render never drops the chooser while it is open.
    const input=document.createElement('input');input.type='file';input.accept='.zip,application/zip';
    input.onchange=async()=>{const f=input.files[0];if(!f)return;b.disabled=true;
      try{await loadLimits();checkZip(f);const fd=new FormData();fd.append('attachment',f);toast('Enviando o anexo…');await upload(path,fd,'PUT');toast('Anexo salvo.');await done()}catch(err){toast(err.message)}finally{b.disabled=false}};
    input.click();
  });
}
// Sources of consultation (decision 31): frozen in the demand when it left the Backlog, with the
// commit of each one: the "always" sources, the "on demand" ones the request mentions (@slug) and
// the ones a human included later. Refreshing (POST /demands/{id}/sources) and including
// (POST /demands/{id}/sources/include) are human actions that invalidate testing and review; the
// server checks permission and state.
const sourcesChangeable=d=>!!(d.workspace&&!['running','pr_open','merged','pr_abandoned','cancelled','closed'].includes(d.status));
// Slug and name of a product by ID: the summary list (without products.manage) brings them in the
// sources of each product too, so a disabled source is still named.
function sourceInfo(id){
  for(const p of state.products){
    if(p.id===id)return {slug:p.slug||'',name:p.name};
    const s=(p.sources||[]).find(x=>x.product_id===id&&x.slug);if(s)return {slug:s.slug,name:s.name};
  }
  return {slug:'',name:'Produto não cadastrado'};
}
// The sources of a product (registration or the one frozen in a demand) with slug, name, mode and
// use (the path only where the registration brings it).
const productSources=p=>(p?.sources||[]).map(s=>({...(s.slug?{slug:s.slug,name:s.name}:sourceInfo(s.product_id)),product_id:s.product_id,mode:s.mode||'always',use:s.use||'consult',path:s.path||'',purpose:s.purpose||''}));
// What a source of compilation adds to its line: where the project finds it, and that the gates get it.
const buildNote=s=>s.use==='build'?`<br><span class="small">Compilação${s.path?` em <span class="mono">${esc(s.path)}</span>`:''}: também nas verificações automáticas</span>`:'';
const undelivered=d=>productSources(d.product).filter(s=>s.mode==='on_demand'&&!(d.sources||[]).some(x=>x.product_id===s.product_id));
const sourcesPill=d=>d.workspace?'CONGELADAS':'NO CADASTRO';
function sourcesBlock(d,may){
  const list=productSources(d.product),mentioned=new Map((d.mentions||[]).map(m=>[m.product_id,m])),included=new Map((d.included_sources||[]).map(i=>[i.product_id,i]));
  const how=id=>{const m=mentioned.get(id),i=included.get(id);return m?`<br><span class="small">Mencionada pelo solicitante (@${esc(m.slug)})</span>`:i?`<br><span class="small">Incluída por ${esc(i.by)} em ${esc(date(i.at))}</span>`:''};
  if(!d.workspace){
    if(!list.length)return '';
    const gets=list.filter(s=>s.mode!=='on_demand'||mentioned.has(s.product_id)),rest=list.filter(s=>!gets.includes(s));
    return (gets.length?`<ul class="att-files" aria-label="Fontes que a demanda vai receber">${gets.map(s=>`<li><span><strong>${esc(s.slug)}</strong> · ${esc(s.name)}${buildNote(s)}${how(s.product_id)}</span><span class="small muted">${s.mode==='on_demand'?'quando pedida':'sempre'}</span></li>`).join('')}</ul>`:'<p class="muted small">Nenhuma fonte será entregue: as do produto são só quando pedidas.</p>')+
      (rest.length?`<p class="muted small">Quando pedidas e não mencionadas: ${rest.map(s=>'@'+esc(s.slug)).join(', ')}. Mencione no pedido (editável no Backlog) para a demanda recebê-las.</p>`:'')+
      '<p class="muted small">O commit de cada fonte é resolvido e congelado quando um agente assumir a demanda.</p>';
  }
  const missing=undelivered(d);let html='';
  if(d.sources?.length)html+=`<ul class="att-files" aria-label="Fontes de consulta">${d.sources.map(s=>`<li><span><strong>${esc(s.slug)}</strong> · ${esc(s.name)}<br><span class="mono small">${esc(s.branch)} @ ${esc((s.commit||'').slice(0,12))}</span>${s.paths?.length?` <span class="small muted">· pastas: ${esc(s.paths.join(', '))}</span>`:''}<br><span class="small muted">${esc(s.purpose)}</span>${buildNote(s)}${how(s.product_id)}</span><span class="small muted">${esc(date(s.resolved_at))}</span></li>`).join('')}</ul>`+
    (may?`<div class="actions att-actions"><button type="button" class="btn small" data-sources-refresh>Atualizar fontes</button></div>`:'')+
    `<p class="muted small">As etapas leem as fontes nestes commits, somente leitura, em <span class="mono">/fontes/&lt;slug&gt;</span>${d.sources.some(s=>s.use==='build')?'; as de compilação ficam no caminho que o projeto espera e vão também às verificações':''}. Atualizar resolve de novo o commit de cada fonte pelo cadastro atual e, se algum mudar, invalida os aceites de teste e homologação.</p>`;
  if(missing.length)html+=`<div class="detail-label">Quando pedidas, não entregues</div><ul class="att-files" aria-label="Fontes não entregues">${missing.map(s=>`<li><span><strong>${esc(s.slug)}</strong> · ${esc(s.name)}<br><span class="small muted">${esc(s.purpose)}</span></span>${may?`<button type="button" class="btn small" data-source-include="${esc(s.product_id)}" data-slug="${esc(s.slug)}">Incluir</button>`:''}</li>`).join('')}</ul><p class="muted small">As etapas sabem que estas fontes existem, mas não as recebem. ${includeHint}</p>`;
  return html;
}
const includeHint='Incluir resolve o commit da fonte pelo cadastro atual, sem mudar as outras, e invalida os aceites de teste e homologação, porque muda o que as etapas veem.';
// The confirmations of the sources (engine.RefreshSources, IncludeSource, saveSources): what the
// stages see changes, so the acceptances of testing and review are lost and the stages run again;
// nothing in the panel brings the earlier commits back, nor takes an included source out.
const sourcesThen='Uma demanda em homologação ou publicação volta aos testes, e uma parada por falha volta para a fila, a menos que tenha parado pelo limite de ciclos.';
const sourcesAsk=d=>({title:`Atualizar as fontes de consulta ${demandNo(d,'de')}?`,name:d.title,
  text:['O commit de cada fonte é resolvido de novo pelo cadastro atual. Sem nenhuma mudança, nada é alterado.',...(d.sources?.length?['Hoje a demanda lê:']:[])],
  list:(d.sources||[]).map(s=>`@${s.slug} · ${s.branch} @ ${(s.commit||'').slice(0,12)}`),
  after:'Se algum commit mudar, os aceites de teste e homologação são invalidados e o painel não volta aos commits anteriores. '+sourcesThen,
  button:'Atualizar fontes',danger:true});
const includeAsk=(d,slug,name)=>({title:`Incluir a fonte @${slug} ${demandNo(d,'em')}?`,name:`@${slug} · ${name}`,
  text:['Só esta fonte é resolvida, pelo commit atual do cadastro; as outras continuam nos mesmos commits. Depois de incluída, ela não sai da demanda.','Os aceites de teste e homologação são invalidados, porque muda o que as etapas veem. '+sourcesThen],
  button:'Incluir fonte',danger:true});
const includeSource=(d,id)=>send('/demands/'+encodeURIComponent(d.id)+'/sources/include',{product_id:id});
function bindSources(root,d,done){
  if(!root)return;
  const b=$('[data-sources-refresh]',root);
  if(b)b.onclick=async()=>{if(!await confirmDialog(sourcesAsk(d)))return;b.disabled=true;
    try{await send('/demands/'+encodeURIComponent(d.id)+'/sources',{});toast('Fontes atualizadas.');await done()}catch(err){toast(err.message)}finally{b.disabled=false}};
  $$('[data-source-include]',root).forEach(i=>i.onclick=async()=>{if(!await confirmDialog(includeAsk(d,i.dataset.slug,sourceInfo(i.dataset.sourceInclude).name)))return;i.disabled=true;
    try{await includeSource(d,i.dataset.sourceInclude);toast('Fonte incluída.');await done()}catch(err){toast(err.message)}finally{i.disabled=false}});
}
// The action of "Mais ações": choose one of the "on demand" sources the demand did not receive. back
// reopens what the dialog replaced, when there is one.
function includeSourceForm(d,back){
  const missing=undelivered(d);
  formDialog('Incluir fonte de consulta','Uma fonte "quando pedida" do produto que esta demanda não recebeu. A inclusão fica na linha do tempo com o seu nome.',
    select('Fonte','product_id',missing.map(s=>[s.product_id,`@${s.slug} · ${s.name}`]),missing[0]?.product_id)+`<div class="form-hint">${includeHint} Uma demanda em homologação ou publicação volta aos testes; uma parada por falha é retomada.</div>`,
    async fd=>{await includeSource(d,fd.get('product_id'));toast('Fonte incluída.');if(back)setTimeout(back,0);},'Incluir fonte');
}
// Mentions of sources in the request (@slug). The server finds them in the title, the
// description and the acceptance criteria (core.ExtractMentions) and refuses a mention outside
// the sources of the product; the panel helps to write them and shows the effect before sending.
const mentionBox='<div class="mention-preview" data-mention-preview aria-live="polite"></div>';
const mentionGlue=/[\p{L}\p{N}_.\-+@/\\=&%#~]/u;
// @slug candidates of the texts, as the server reads them: not glued to a word before (an e-mail,
// a path), ending the word after ("@erp." is a mention, "@erp.com" is not); a final hyphen is
// punctuation.
function textMentions(...texts){
  const out=[];
  for(const text of texts){
    const re=/@([A-Za-z0-9-]+)/g;let m;
    while((m=re.exec(text||''))){
      const i=m.index,j=i+1+m[1].length,slug=m[1].replace(/-+$/,'').toLowerCase();
      const before=i>0?[...text.slice(Math.max(0,i-2),i)].pop():'',next=[...text.slice(j,j+2)][0]||'';
      if((before&&mentionGlue.test(before))||!slug||slug.length>40||/[\p{L}\p{N}_@]/u.test(next))continue;
      if(next==='.'&&/[A-Za-z0-9]/.test(text[j+1]||''))continue;
      if(!out.includes(slug))out.push(slug);
    }
  }
  return out;
}
// What the demand will receive: the "always" sources and the mentioned ones. kept are the
// mentions of the structured field (edit), removable here; the ones of the text follow the text.
function mentionPreview(p,list,inText,kept){
  if(!list.length)return '';
  const known=new Set();
  for(const x of state.products){if(x.slug)known.add(x.slug);for(const s of x.sources||[])if(s.slug)known.add(s.slug);}
  const mine=new Set(list.map(s=>s.slug)),bad=inText.filter(s=>known.has(s)&&!mine.has(s)&&s!==p?.slug);
  const rows=list.map(s=>{
    const onDemand=s.mode==='on_demand',text=inText.includes(s.slug),field=kept.includes(s.slug);
    const how=!onDemand?(s.use==='build'?'sempre (compilação)':'sempre'):text?'mencionada no pedido':field?`mencionada <button type="button" class="btn text small" data-unmention="${esc(s.slug)}">Retirar</button>`:'quando pedida: não recebe';
    return `<li><span><strong>@${esc(s.slug)}</strong> · ${esc(s.name)}</span><span>${how}</span></li>`;
  }).join('');
  return `<div class="detail-label">Fontes de consulta desta demanda</div><ul class="att-files" aria-label="Fontes de consulta desta demanda">${rows}</ul>`+
    `<p class="muted small">A demanda recebe as fontes "sempre" e as que o pedido menciona com <span class="mono">@slug</span> no título, na descrição ou nos critérios. Digite @ num desses campos para escolher.</p>`+
    bad.map(s=>`<p class="form-error">@${esc(s)} não é fonte de consulta deste produto: o envio será recusado. Retire a menção ou peça a quem cadastra produtos para incluí-la.</p>`).join('');
}
// Binds the autocomplete and the preview to the request fields of a form; product() is the
// product chosen (registration, summary or the one frozen in the demand).
function requestMentions(form,product,kept=[]){
  const fields=['title','description','acceptance'].map(n=>$(`[name=${n}]`,form)).filter(Boolean),box=$('[data-mention-preview]',form);
  const draw=()=>{if(!box)return;box.innerHTML=mentionPreview(product(),productSources(product()),textMentions(...fields.map(f=>f.value)),kept);
    $$('[data-unmention]',box).forEach(b=>b.onclick=()=>{kept.splice(kept.indexOf(b.dataset.unmention),1);draw()});};
  bindMentions(fields,()=>productSources(product()),draw);draw();
  return {kept,draw};
}
// Autocomplete of @slug: a list under the field, by keyboard (arrows, Enter or Tab to choose,
// Escape to close) and by mouse. Choosing writes @slug in place of what was typed after the @.
let mentionSeq=0;
function bindMentions(fields,sources,changed){
  const menu=document.createElement('div');menu.className='mention-menu';menu.id='mention-menu-'+(++mentionSeq);menu.setAttribute('role','listbox');menu.setAttribute('aria-label','Fontes de consulta do produto');menu.hidden=true;
  let target=null,items=[],active=0,at=0;
  const close=()=>{menu.hidden=true;items=[];if(target){target.setAttribute('aria-expanded','false');target.removeAttribute('aria-activedescendant');}};
  const token=el=>{const before=el.value.slice(0,el.selectionStart??el.value.length),m=/(^|[^\p{L}\p{N}_.\-+@/\\=&%#~])@([A-Za-z0-9-]*)$/u.exec(before);return m?{at:before.length-m[2].length-1,query:m[2].toLowerCase()}:null};
  const draw=()=>{menu.innerHTML=items.map((s,i)=>`<div role="option" id="${menu.id}-${i}" class="mention-option${i===active?' active':''}" aria-selected="${i===active}" data-i="${i}"><strong>@${esc(s.slug)}</strong><span>${esc(s.name)}${s.mode==='on_demand'?' · quando pedida':''}</span></div>`).join('');target.setAttribute('aria-activedescendant',`${menu.id}-${active}`);};
  const open=el=>{
    const t=token(el);if(!t){if(target===el)close();return}
    const q=t.query;items=sources().filter(s=>s.slug&&(s.slug.startsWith(q)||s.name.toLowerCase().includes(q)));
    if(!items.length){close();return}
    if(target!==el){target?.setAttribute('aria-expanded','false');target=el;active=0;el.closest('.field').after(menu);}
    at=t.at;active=Math.min(active,items.length-1);menu.hidden=false;el.setAttribute('aria-expanded','true');draw();
  };
  const choose=i=>{
    const s=items[i],el=target;if(!s||!el)return;
    const end=el.selectionStart??el.value.length,before=el.value.slice(0,at),after=el.value.slice(end);
    const insert='@'+s.slug+(after===''||/^[\p{L}\p{N}]/u.test(after)?' ':'');
    el.value=before+insert+after;const pos=before.length+insert.length;el.focus();el.setSelectionRange(pos,pos);close();changed();
  };
  menu.addEventListener('mousedown',e=>e.preventDefault());
  menu.addEventListener('click',e=>{const o=e.target.closest('[data-i]');if(o)choose(Number(o.dataset.i));});
  for(const el of fields){
    el.setAttribute('aria-autocomplete','list');el.setAttribute('aria-controls',menu.id);el.setAttribute('aria-expanded','false');
    el.addEventListener('input',()=>{open(el);changed();});
    el.addEventListener('click',()=>open(el));
    el.addEventListener('blur',()=>setTimeout(()=>{if(document.activeElement!==el&&target===el)close()},100));
    el.addEventListener('keydown',e=>{
      if(menu.hidden||target!==el)return;
      if(e.key==='ArrowDown'||e.key==='ArrowUp'){e.preventDefault();active=(active+(e.key==='ArrowDown'?1:items.length-1))%items.length;draw();}
      else if(e.key==='Enter'||e.key==='Tab'){e.preventDefault();choose(active);}
      else if(e.key==='Escape'){e.preventDefault();e.stopPropagation();close();}
    });
  }
}
// Live view: read-only polling of /team and /runs/{id}/activity. Nothing here controls an execution.
const live={resources:null,resourcesHTML:'',resourcesAt:0,team:null,teamHTML:'',gateHTML:'',runs:{},viewing:null,skew:0,busy:false};
const harnessNames={claude:'Claude Code',codex:'Codex'};
const kindNames={unit:'Testes unitários',api:'API',browser:'Navegação',build:'Build',integration:'Integração'};
const kindIcons={text:'message',command:'terminal',file:'file',tool:'search',result:'check',error:'alert',info:'info',gate:'shield'};
const toolVerbs={Grep:'pesquisou',Glob:'procurou arquivos',WebSearch:'pesquisou na web',WebFetch:'consultou',Task:'delegou',Agent:'delegou'};
const fileVerbs={read:['lendo','leu','ler'],edit:['editando','editou','editar'],write:['gravando','gravou','gravar'],create:['criando','criou','criar'],delete:['removendo','removeu','remover']};
const now=()=>Date.now()+live.skew;
function span(ms){const s=Math.max(0,Math.floor(ms/1000)),h=Math.floor(s/3600),m=Math.floor(s%3600/60);return h?`${h} h ${String(m).padStart(2,'0')} min`:m?`${m} min ${String(s%60).padStart(2,'0')} s`:`${s} s`;}
const clock=v=>v?new Date(v).toLocaleTimeString('pt-BR',{hour:'2-digit',minute:'2-digit',second:'2-digit'}):'';
// "Claude · Conta 2" -> "C2": first and last words tell accounts of the same harness apart.
const initials=name=>{const w=String(name||'?').split(/[\s·._-]+/).filter(Boolean);return ((w[0]?.[0]||'?')+(w.length>1?w[w.length-1][0]:'')).toUpperCase();};
// Readable sentence for a normalized activity event (schema in deploy/adapter.mjs).
function phrase(e){
  const t=e.title||'';
  switch(e.kind){
    case 'command':return (e.state==='started'?'executando ':e.state==='failed'?'falhou ao executar ':'executou ')+t;
    case 'file':{const v=fileVerbs[e.op]||['usando','usou','usar'];return (e.state==='started'?v[0]:e.state==='failed'?'não conseguiu '+v[2]:v[1])+' '+t;}
    case 'tool':if(e.name==='Agent')return ({started:'subagente trabalhando: ',done:'subagente concluiu: ',failed:'subagente falhou: '}[e.state]||'subagente: ')+t;
      return /^(TodoWrite|Plano)$/.test(e.name)?'atualizou o '+t:toolVerbs[e.name]?toolVerbs[e.name]+' '+t:'usou '+(e.name||'uma ferramenta')+(t?' · '+t:'');
    case 'result':return 'concluiu a etapa'+(statusNames[e.op]?` (${statusNames[e.op].toLowerCase()})`:'')+(t?': '+t:'');
    case 'error':return 'erro: '+t;
    default:return t;
  }
}
function agentCard(a){
  const busy=a.state==='working'||a.state==='preparing';
  const label={working:'Trabalhando',preparing:'Preparando',idle:'Disponível',paused:'Em espera',quarantined:'Credencial inválida',disabled:'Inativo'}[a.state]||a.state;
  const gate=busy&&live.team.gates.find(g=>g.demand_id===a.demand?.id);
  const last=gate?{kind:'gate',state:'started',title:`rodando a verificação automática “${gate.name}”`}:a.last;
  const action=last?(last.subagent?(last.subagent_title||'subagente')+' · ':'')+phrase(last):a.state==='preparing'?'preparando a cópia isolada do código':'iniciando a sessão';
  // Subagents of the stage (one per plan phase) still running, as of the last event.
  const subs=!gate&&a.last?.subagents?`<div class="team-subs"><i class="live-dot"></i>${a.last.subagents} subagente${a.last.subagents>1?'s':''} em execução</div>`:'';
  const open=a.run_id?` role="button" tabindex="0" data-run="${esc(a.run_id)}" aria-label="Abrir a atividade de ${esc(a.name)}"`:'';
  // An account without use left waits (a.wait, from the server); a refused credential is a failure: the
  // card itself says why and holds what solves it, for whoever scrolls straight to it.
  const rest=a.state==='paused'?`${esc(a.wait||'Sem cota')}. Volta ao sorteio sozinha${can('agents.manage')?'; se a franquia já foi renovada, valide para ela voltar agora':''}.`:a.state==='quarantined'?quarantineText(a):a.state==='disabled'?'Conta inativa no cadastro.':`Pronto para: ${(a.roles||[]).map(r=>roleNames[r]||r).join(', ')}.`;
  return `<article class="team-card ${esc(a.state)}" id="agent-${esc(a.id)}"${open}><div class="team-top"><span class="team-avatar ${esc(a.harness)}">${esc(initials(a.name))}</span><div class="team-who"><strong>${esc(a.name)}</strong><span>${esc(harnessNames[a.harness]||a.harness)} · ${esc(accountModel(a))}${roleModelsText(a)}</span></div><span class="team-state"><i class="live-dot"></i>${label}</span></div>`+
    (busy?`<div class="team-demand">${esc(a.demand?.title||'Demanda')}</div><div class="team-meta">${esc(stageLabel(a.stage))} · ${esc(a.demand?.product||'')} · há <span data-since="${esc(a.started_at)}"></span></div>${subs}<div class="team-action ${esc(last?.kind||'')} ${last?.state==='started'?'running':''}"><span class="act-icon">${icon(last?.name==='Agent'?'team':kindIcons[last?.kind]||'clock')}</span><p>${esc(action)}</p>${a.last&&!gate?`<time data-ago="${esc(a.last.ts)}"></time>`:''}</div>${screenButton(a.screen,`${a.name} · ${gate?`verificação “${gate.name}”`:stageLabel(a.stage)} · ${a.demand?.title||''}`)}${a.run_id?'<span class="team-open">Acompanhar ao vivo →</span>':''}`
      :`<p class="team-rest">${rest}</p>${a.state==='quarantined'?quarantineActions(a):a.state==='paused'?quotaAction(a):''}${a.note&&!['idle','paused','quarantined'].includes(a.state)?`<p class="team-rest muted">${esc(a.note)}</p>`:''}`)+`</article>`;
}
// Why a refused credential took the account out of the draw, and since when.
const quarantineText=a=>(a.quarantine?`Credencial recusada: ${esc(a.quarantine.reason)}, em ${esc(date(a.quarantine.at))}. `:'')+'Fora do sorteio até alguém salvar a credencial de novo ou reativar a conta.';
const quarantineActions=a=>can('agents.manage')?`<div class="px team-card-actions"><button type="button" class="px-btn px-btn--sm px-btn--primary" data-agent-edit="${esc(a.id)}">Editar credencial</button><button type="button" class="px-btn px-btn--sm" data-agent-reactivate="${esc(a.id)}">Reativar</button></div>`:'<p class="team-rest muted">Peça a quem administra os agentes.</p>';
// Accounts a refused credential took out of the draw (Praxis 2 DS, Aviso, family Parada): a summary
// above the cards that leads to the card of each account, where the reason and the actions are. Only a
// person brings it back; reactivating does not test the credential, and the confirmation says so.
function teamAlerts(t){
  const q=t.agents.filter(a=>a.state==='quarantined'&&a.quarantine);if(!q.length)return '';
  const text=q.length===1?`<strong>${esc(q[0].name)}: credencial inválida.</strong> A conta saiu do sorteio e não volta sozinha; as etapas seguem com as outras contas.`
    :`<strong>${q.length} contas com credencial inválida:</strong> ${q.map(a=>esc(a.name)).join(', ')}. Saíram do sorteio e não voltam sozinhas; as etapas seguem com as outras contas.`;
  return `<div class="px team-alerts">${pxNotice(text,'alert',' px-banner--fail',q.map(a=>`<button type="button" class="px-btn px-btn--sm" data-agent-focus="${esc(a.id)}">${q.length>1?'Ver '+esc(a.name):'Ver a conta'}</button>`).join(''))}</div>`;
}
// Takes the eye to the card of an account and the focus to its first action.
function focusAgent(id){
  const card=document.getElementById('agent-'+id);if(!card)return;
  card.scrollIntoView({block:'center',behavior:'smooth'});
  const b=card.querySelector('button');if(b)b.focus({preventScroll:true});
}
async function reactivateAgent(id){
  const a=live.team?.agents.find(x=>x.id===id);if(!a)return;
  const ok=await confirmDialog({title:'Reativar a conta sem testar a credencial?',name:a.name,text:['A credencial não é testada agora: um teste gastaria o uso da conta. A conta volta ao sorteio como está.','Se a credencial continuar recusada, a próxima etapa que a sortear a tira do sorteio de novo, sem perder o trabalho da demanda. Se ela mudou no provedor, use Editar credencial.'],button:'Reativar a conta'});
  if(!ok)return;
  try{await send('/agents/'+encodeURIComponent(id)+'/reactivate',{});toast('Conta reativada: voltou ao sorteio.');livePoll();}catch(err){toast(err.message);}
}
async function editAgentCredential(id){
  if(!state.agents.some(a=>a.id===id))try{state.agents=await request('/agents')}catch(err){toast(err.message);return;}
  const a=state.agents.find(x=>x.id===id);if(a)agentForm(a);
}
function gateCard(g){
  return `<article class="team-card gate"><div class="team-top"><span class="team-avatar gate">${icon('shield')}</span><div class="team-who"><strong>${esc(g.name)}</strong><span>${esc(kindNames[g.kind]||g.kind)} · ${esc(g.context_kind==='health'?'Saúde do produto · '+g.product:g.context_kind==='proof'?'Prova · '+(g.demand?.title||g.product||''):g.demand?.title||'')}</span></div><span class="team-state"><i class="live-dot"></i>há <span data-since="${esc(g.started_at)}"></span></span></div><pre class="gate-lines">${esc((g.lines||[]).join('\n')||'Aguardando a saída do comando…')}</pre>${screenButton(g.screen,`Verificação “${g.name}” · ${g.demand?.title||''}`)}</article>`;
}
function liveGateFor(demandID){const g=live.team?.gates.find(x=>x.demand_id===demandID);return g?`<div class="detail-label">Verificação automática em andamento</div><div class="live-gate">${gateCard(g)}</div>`:'';}
// Triage of the cards of the boards (decision 36): what the controller captured from the board of
// each product and an agent triaged. The score only orders: approving (the card becomes a demand)
// and rejecting are human. With the write back of the product on, the controller writes the
// decision and the order to the card afterwards (decision 37); here one sees it and asks it again.
const intakeStatus={new:'Na fila da triagem',running:'Em triagem',triaged:'Aguardando decisão',failed:'Triagem falhou',approved:'Aprovado',rejected:'Rejeitado',concluded:'Concluído sem liberar'};
const altNames={no:'Sem alternativa',partial:'Alternativa parcial',yes:'Já existe alternativa'};
const triageOn=p=>p.triage===true||!!p.triage?.enabled;
const scoreText=n=>Number(n||0).toLocaleString('pt-BR',{minimumFractionDigits:1,maximumFractionDigits:1});
const gradePoints=g=>g.weight*((g.inverse?6-g.grade:g.grade)-1)/4;
const intakeBadge=i=>`<span class="badge intake-${esc(i.status)}">${esc(intakeStatus[i.status]||i.status)}</span>`;
const altTag=t=>`<span class="tag alt-${esc(t.alternative.exists)}">${esc(altNames[t.alternative.exists]||t.alternative.exists)}</span>`;
// The cell of a card in a list of the triage. Its tags (the ones of the board, decision 120) are
// links when tagHref gives the address of each.
function intakeCardCell(i,tagHref){
  const tags=i.card.tags?.length?`<div class="chips card-tags">${i.card.tags.map(x=>tagHref?`<a class="chip" href="${esc(tagHref(x))}" title="Filtrar pela tag ${esc(x)}">${esc(x)}</a>`:`<span class="chip">${esc(x)}</span>`).join('')}</div>`:'';
  return `<td><a class="demand-title" href="#/triage" data-intake="${esc(i.id)}">${esc(i.card.title)}</a><div class="demand-meta">Card ${i.card.id}${i.card.type?' · '+esc(i.card.type):''}${i.card.state?' · '+esc(i.card.state):''}${i.stale?` · <span class="tag approval">${i.status==='concluded'?'O card mudou depois da conclusão':i.ungraded?.length?'Critério novo: nova triagem na fila':'Nova triagem na fila'}</span>`:''}${deepTags(i)}${i.returned?' · <span class="tag attention">Voltou: demanda cancelada</span>':''}${i.write?.error?' · <span class="tag attention">Erro ao escrever no card</span>':''}</div>${tags}</td>`;
}
// Deep triage of the cards (decision 114): what a list and the page of a card show of it. The dossier
// comes only with the page of the card, and may name clients.
const deepClasses={cancel:'Sugere cancelar',quote:'Sugere orçar para o cliente',backlog:'Sugere backlog'};
const natureNames={legal:'atendimento legal',improvement:'melhoria'};
const dossierTopics=[['request','O que está sendo pedido'],['history','Quem já pediu algo parecido'],['current','Como é hoje'],['impact','Impacto'],['journey','Jornada do cliente'],['product','Onde aplicar'],['dependencies','Legislação, parceiros e integrações'],['benchmark','Como outros sistemas resolvem'],['client','O que só o cliente sabe']];
const sourceNames={card:'card',ticket:'atendimento',code:'código',doc:'documentação',screen:'tela',usage:'uso',legal:'fonte legal',web:'internet',other:'outra'};
const usdText=n=>n==null?'custo não informado':'custo estimado US$ '+Number(n).toLocaleString('pt-BR',{minimumFractionDigits:2,maximumFractionDigits:2});
function deepTags(i){
  const t=i.triage,tag=(cls,text)=>` · <span class="tag${cls}">${esc(text)}</span>`;
  let out='';
  if(i.deepen&&['new','running','failed'].includes(i.status))out+=tag(' approval',i.deepen.text?'Aprofundamento pedido':'O card mudou: parte do parecer anterior');
  if(!t?.deep)return out;
  out+=tag('','Triagem funda');
  if(t.classification)out+=tag('',deepClasses[t.classification]||t.classification);
  if(t.partial)out+=tag(' attention','Parcial: o tempo acabou');
  if(t.gaps)out+=tag(' attention',t.gaps===1?'1 lacuna':t.gaps+' lacunas');
  if(i.ungraded?.length&&!i.stale)out+=tag(' approval','Critério novo sem nota');
  return out;
}
// The capture belongs to the run it was taken in: the one of the opinion or of an earlier round.
// In the document for the printer the capture is not lazy: one out of sight would print empty.
const dossierShot=(run,s,print)=>{const url=shotURL(s.run_id||run,s.file);return `<a class="dossier-shot" href="${esc(url)}" target="_blank" rel="noopener noreferrer"><img src="${esc(url)}" alt="${esc(s.ref||'Captura de tela')}"${print?'':' loading="lazy"'}><span>${esc(s.ref)}</span></a>`;};
// The texts of the dossier are shown as written. The one exception is a table, which an agent writes
// as lines between bars with a rule under the first: it becomes a table of the panel, every cell
// escaped. Nothing else is read as markup.
function dossierProse(x){
  if(!x)return '';
  const lines=String(x).replaceAll('\r','').split('\n'),out=[],blank=l=>!l.trim(),row=l=>/^\s*\|.*\|\s*$/.test(l),rule=l=>/^\s*\|(\s*:?-{3,}:?\s*\|)+\s*$/.test(l),cells=l=>l.trim().slice(1,-1).split('|').map(c=>c.trim());
  let text=[];
  const flush=()=>{while(text.length&&blank(text[text.length-1]))text.pop();while(text.length&&blank(text[0]))text.shift();if(text.length)out.push(`<div class="prose">${esc(text.join('\n'))}</div>`);text=[]};
  for(let i=0;i<lines.length;i++){
    if(!(row(lines[i])&&i+1<lines.length&&rule(lines[i+1]))){text.push(lines[i]);continue}
    const head=cells(lines[i]),rows=[];
    for(i+=2;i<lines.length&&row(lines[i]);i++)rows.push(cells(lines[i]));
    i--;
    flush();
    const width=Math.max(head.length,...rows.map(r=>r.length)),line=(r,tag)=>`<tr>${Array.from({length:width},(_,k)=>`<${tag}>${esc(r[k]??'')}</${tag}>`).join('')}</tr>`;
    out.push(`<div class="dossier-table"><table class="px-table"><thead>${line(head,'th')}</thead><tbody>${rows.map(r=>line(r,'td')).join('')}</tbody></table></div>`);
  }
  flush();
  return out.join('');
}
function dossierHTML(d,t,print){
  if(!d)return '<div class="banner">O dossiê desta triagem não está mais disponível.</div>';
  const run=t.run_id,part=(title,body)=>body?`<div class="rule-title">${title}</div>${body}`:'',ul=items=>items?.length?`<ul class="proposal-list">${items.map(x=>`<li>${x}</li>`).join('')}</ul>`:'',prose=dossierProse;
  const source=s=>`<li>${esc(sourceNames[s.kind]||s.kind)}: ${s.url?`<a href="${esc(safeURL(s.url))}" target="_blank" rel="noopener noreferrer">${esc(s.ref||s.url)}</a>`:esc(s.ref)}${s.effective_date?' · vigência '+esc(s.effective_date):''}${s.consulted_at?' · consultado em '+esc(s.consulted_at):''}</li>`;
  const answers=dossierTopics.map(([key,title])=>{const a=(d.answers||[]).find(x=>x.topic===key);if(!a)return '';
    const all=a.sources||[],shots=all.filter(s=>s.kind==='screen'&&s.file),rest=all.filter(s=>!(s.kind==='screen'&&s.file));
    return part(title,prose(a.text)+(a.gap?`<div class="banner">Não foi possível verificar: ${esc(a.gap)}</div>`:'')+(shots.length?`<div class="dossier-shots">${shots.map(s=>dossierShot(run,s,print)).join('')}</div>`:'')+(rest.length?`<ul class="proposal-list small muted">${rest.map(source).join('')}</ul>`:''))}).join('');
  const im=d.impact||{},p=d.proposal||{},u=d.user_story||{},numbers=[im.clients,im.share,im.period].filter(Boolean).map(esc).join(' · ');
  return part('Sugestão da triagem',`<p class="prose"><strong>${esc(deepClasses[d.classification?.action]||'')}</strong>: ${esc(d.classification?.reason)}</p><p class="prose"><strong>Natureza: ${esc(natureNames[d.nature?.kind]||'')}</strong>. ${esc(d.nature?.reason)}</p>`)+
    part('O que o time precisa validar com o cliente',ul((d.questions||[]).map(q=>`<strong>${esc(q.question)}</strong><br>Já se sabe: ${esc(q.known)}<br>O que muda com a resposta: ${esc(q.changes)}`)))+
    part('O que não foi possível verificar',ul((d.gaps||[]).map(g=>`<strong>${esc(g.what)}</strong>: ${esc(g.why)}`)))+
    answers+part('Números do impacto',numbers?`<p class="prose">${numbers}</p>`:'')+
    part('Solução proposta',prose(p.text))+part('Alternativas descartadas',ul((p.discarded||[]).map(o=>`<strong>${esc(o.option)}</strong>: ${esc(o.reason)}`)))+
    part('História do usuário',u.who||u.what?`<p class="prose">Como ${esc(u.who)}, quero ${esc(u.what)}, para ${esc(u.why)}.</p>`:'')+
    part('Requisitos',ul((d.requirements||[]).map(esc)))+part('Critérios de aceite',ul((d.acceptance_criteria||[]).map(esc)))+part('Rotinas afetadas',ul((d.routines||[]).map(esc)))+part('Riscos',ul((d.risks||[]).map(esc)))+
    part('Referência de esforço',prose(d.effort?.text)+ul((d.effort?.references||[]).map(esc)))+
    part('Bases do pedido consultadas, só para leitura',ul((d.databases||[]).map(b=>`<strong>${esc(b.name)}</strong>: ${esc(b.steps)}<br><span class="small muted">Conferência: <span class="mono">${esc(b.check)}</span> devolveu ${esc(b.result)}</span>`)));
}
// The opinion as a document for who has no access to the panel (decision 115): the summary, the
// suggestion and the whole dossier, without what is only of the Praxis (score, grades, runs,
// history). The browser prints it, and its "save as PDF" gives the file.
const exportDate=v=>v?new Date(v).toLocaleString('pt-BR',{day:'2-digit',month:'long',year:'numeric',hour:'2-digit',minute:'2-digit'}):'';
function exportHTML(i,t,d,now){
  const c=i.card,a=t.alternative,block=(title,body)=>body?`<div class="rule-title">${title}</div>${body}`:'';
  return `<header class="export-head"><p class="export-kind">Parecer de triagem</p><h1>${esc(c.title)}</h1><p class="export-meta">${esc(i.product_name)} · Card ${esc(c.id)}${c.type?' · '+esc(c.type):''}${t.at?' · triado em '+esc(exportDate(t.at)):''}${t.commit?' · código no commit '+esc(t.commit.slice(0,12)):''}</p>${c.url?`<p class="export-meta"><a href="${esc(safeURL(c.url))}">${esc(c.url)}</a></p>`:''}</header>`+
    (t.partial?'<div class="banner">Parecer parcial: o tempo da triagem acabou e o agente entregou o que já tinha apurado. Veja as lacunas.</div>':'')+
    block('Resumo',`<div class="prose">${esc(t.summary)}</div>`)+dossierHTML(d,t,true)+
    block('O que o produto já atende',a&&a.exists!=='no'?`<ul class="proposal-list"><li><strong>${a.exists==='yes'?'Atende':'Atende em parte'}:</strong> ${esc(a.what)}</li><li><strong>Onde fica:</strong> ${esc(a.where)}</li><li><strong>Como usar:</strong> ${esc(a.how)}</li>${a.gaps?`<li><strong>O que não atende:</strong> ${esc(a.gaps)}</li>`:''}</ul>`:'')+
    block('Observações da triagem',t.findings?.length?`<ul class="proposal-list">${t.findings.map(x=>`<li>${esc(x)}</li>`).join('')}</ul>`:'')+
    `<footer class="export-foot">Documento gerado pelo Praxis em ${esc(exportDate(now))}, a partir da triagem feita por um agente de IA. Cada resposta indica as fontes consultadas; o que não pôde ser verificado está dito como lacuna.</footer>`;
}
function exportIntake(i,t,d){
  document.getElementById('print-root')?.remove();
  const root=document.createElement('div'),title=document.title;
  root.id='print-root';root.innerHTML=exportHTML(i,t,d,new Date().toISOString());
  document.body.appendChild(root);document.body.classList.add('printing');
  // The browser suggests the title of the page as the name of the file.
  document.title=`Parecer de triagem - Card ${i.card.id}`;
  const done=()=>{window.removeEventListener('afterprint',done);document.body.classList.remove('printing');root.remove();document.title=title};
  window.addEventListener('afterprint',done);
  // The captures have to be loaded before the page is laid out for the printer.
  Promise.all([...root.querySelectorAll('img')].map(img=>img.complete?null:new Promise(r=>{img.onload=img.onerror=r}))).then(()=>window.print());
}
const deepRunText=r=>r.deep?` · ${r.finished_at?Math.round((new Date(r.finished_at)-new Date(r.started_at))/60000)+' min · ':''}${r.turns?r.turns+' turnos · ':''}${r.partial?'entrega parcial · ':''}${r.repairs?r.repairs+(r.repairs===1?' correção · ':' correções · '):''}${esc(usdText(r.cost_usd))}`:'';
// The section of the registration. The option absent is the triage of before; the internet starts on.
function deepFields(t){
  const d=t.deep||{};
  return `<label class="checkbox-label"><input type="checkbox" name="triage_deep" ${d.enabled?'checked':''}>Triagem funda: pesquisa completa, só para ler e decidir</label>`+
    '<div class="form-hint">Em vez da leitura rápida do código, um agente faz a pesquisa inteira na mesma máquina da análise, com o ambiente de teste e as skills do repositório: o histórico de atendimento, as telas, o impacto, a legislação e o que outros sistemas fazem. O parecer traz a fonte de cada resposta e diz o que não conseguiu verificar. Depois você aprova, devolve para aprofundar, conclui sem liberar ou rejeita. A triagem é só de leitura: isso é regra dada ao agente, e a proteção de fato é cadastrar no ambiente de teste um usuário que só lê. As capturas de tela podem mostrar dado de cliente, e quem entra no painel as vê.</div>'+
    `<label class="checkbox-label"><input type="checkbox" name="triage_deep_web" ${d.web_search===false?'':'checked'}>Internet na triagem funda (legislação e outros sistemas)</label>`+
    '<div class="form-hint">Só com contas do Claude Code. O Praxis confere depois se o valor de uma variável do ambiente de teste foi posto numa busca ou num endereço, e nesse caso recusa a triagem. Ele não impede a busca, não vigia o terminal do agente e não reconhece dado de cliente. Quando o acesso direto a uma página pública falha, ou o documento é um PDF, o agente tem um leitor que abre o endereço no navegador da máquina, só para ler: sem formulário, sem login e sem endereço da rede interna.</div>'+
    `<div class="form-grid">${field('Teto de tempo da triagem funda (minutos)','triage_deep_minutes',d.timeout_minutes||360,'De 15 a 720','number')}${field('Triagens fundas ao mesmo tempo','triage_deep_parallel',d.max_parallel||2,'De 1 a 8','number')}</div>`+
    '<div class="form-hint">O teto é uma trava contra execução presa, não uma meta: o agente é orientado a pesquisar sem pressa, e a triagem termina quando o parecer fica pronto. No pior caso, uma triagem passa do teto em 135 minutos: até duas correções do parecer, de até 60 minutos cada (a máquina e o agente), e uma entrega parcial de até 15. Com 360 minutos, são até 495. Cada uma ocupa uma conta de análise e, em produto Windows, uma VM; uma VM fica sempre reservada para as demandas quando há mais de uma. O limite de triagens por dia, acima, também é o teto de gasto. A atualização do Praxis espera as triagens em curso; o card em triagem tem o botão Parar.</div>';
}
const deepData=fd=>({enabled:fd.has('triage_deep'),web_search:fd.has('triage_deep_web'),timeout_minutes:Number(fd.get('triage_deep_minutes'))||0,max_parallel:Number(fd.get('triage_deep_parallel'))||0});
// End of the deep triage.
// List of the triage (decision 120; Praxis 2 DS, Tabela and Abas, as the list of demands): one tab
// per situation with its count, the filters and 25 cards a page, all asked of the server (GET
// /intakes, triPath), so only the page on screen travels and the free text reads the whole request
// of each card. Tab, filters and page live in the address (triState, triHref): F5, back and forward
// and a pasted link give the same screen; a tab or a page is a step in the history, typing in the
// search is not. The page is drawn once (triageView) and patched in place at every refresh
// (drawTriage): what is typed, the scroll and the focus stay.
const triTabs=[['decisao','triaged','Aguardando decisão'],['fila','running,new','Na fila'],['falhas','failed','Falhou'],['concluidos','concluded','Concluídos sem liberar'],['decididos','approved,rejected','Decididos'],['todos','','Todos']];
const triSize=25;
const triDates=[['entered','Entrada na triagem'],['triaged','Triagem'],['decided','Decisão']];
const triDayOK=v=>/^\d{4}-\d{2}-\d{2}$/.test(v||'')&&!isNaN(new Date(v+'T00:00:00'));
// A period given backwards is read forwards; the search is cut to what the field takes.
const triNorm=s=>s.from&&s.to&&s.from>s.to?{...s,from:s.to,to:s.from}:s;
const triState=hash=>{const p=new URLSearchParams(String(hash).split('?')[1]||''),t=p.get('aba'),d=p.get('data'),day=v=>triDayOK(v)?v:'';
  return triNorm({tab:triTabs.some(x=>x[0]===t)?t:'decisao',q:(p.get('busca')||'').slice(0,100),product:p.get('produto')||'',type:p.get('tipo')||'',tag:p.get('tag')||'',cls:deepClasses[p.get('sugestao')]?p.get('sugestao'):'',date:triDates.some(x=>x[0]===d)?d:'entered',from:day(p.get('de')),to:day(p.get('ate')),page:Math.max(1,parseInt(p.get('pagina'),10)||1)});};
const triHref=s=>{const p=new URLSearchParams();if(s.tab!=='decisao')p.set('aba',s.tab);if(s.q)p.set('busca',s.q);if(s.product)p.set('produto',s.product);if(s.type)p.set('tipo',s.type);if(s.tag)p.set('tag',s.tag);if(s.cls)p.set('sugestao',s.cls);if(s.date!=='entered')p.set('data',s.date);if(s.from)p.set('de',s.from);if(s.to)p.set('ate',s.to);if(s.page>1)p.set('pagina',s.page);const q=p.toString();return '#/triage'+(q?'?'+q:'');};
// The day of a period is the one of who looks: its ends go to the server as instants, both included.
const triInstant=(v,end)=>{const [y,m,d]=v.split('-').map(Number);return (end?new Date(y,m-1,d,23,59,59,999):new Date(y,m-1,d)).toISOString();};
const triPath=s=>{const p=new URLSearchParams({size:triSize,page:s.page}),status=triTabs.find(t=>t[0]===s.tab)[1];
  if(status)p.set('status',status);if(s.q.trim())p.set('q',s.q.trim());if(s.product)p.set('product',s.product);if(s.type)p.set('type',s.type);if(s.tag)p.set('tag',s.tag);if(s.cls)p.set('classification',s.cls);
  if(s.from||s.to)p.set('date',s.date);if(s.from)p.set('from',triInstant(s.from,false));if(s.to)p.set('to',triInstant(s.to,true));
  return '/intakes?'+p;};
// The filters in use, the tab and the page aside: what "Limpar filtros" takes away.
const triFiltered=s=>!!(s.q.trim()||s.product||s.type||s.tag||s.cls||s.from||s.to);
const triCount=(counts,k)=>{const st=triTabs.find(t=>t[0]===k)[1],c=counts||{};return st?st.split(',').reduce((n,x)=>n+(c[x]||0),0):Object.values(c).reduce((n,x)=>n+x,0);};
const triCols={decisao:['Score','Card','Produto','Alternativa','Notas (1 a 5)','Triado em'],fila:['Card','Produto','Situação','Na fila desde'],falhas:['Card','Produto','Erro'],concluidos:['Card','Produto','Por'],decididos:['Card','Produto','Situação','Score','Por'],todos:['Card','Produto','Situação','Score','Entrou na triagem']};
const triNotes={decisao:'Do maior para o menor score. Os pesos são os do cadastro de cada produto, então o score só se compara dentro do mesmo produto. O asterisco marca nota calculada com o valor padrão, porque o campo está vazio no card.',
  fila:'Em vagas que nenhuma demanda ocupou: a triagem funda roda várias ao mesmo tempo, até o limite de cada produto; a rápida, um card por vez.',falhas:'Peça outra triagem ou decida sem ela.',
  concluidos:'A triagem terminou e o desenvolvimento não foi liberado. Ainda podem ser aprovados ou triados de novo.',decididos:'Aprovados viraram demanda; rejeitados guardam a justificativa. Os decididos por último vêm primeiro.',
  todos:'Primeiro os que aguardam decisão, por score; depois os que estão em triagem, a fila, as falhas e os decididos.'};
const triEmpty={decisao:'Nenhum card esperando decisão.',fila:'Nenhum card na fila da triagem.',falhas:'Nenhuma triagem falhou.',concluidos:'Nenhum card concluído sem liberar.',decididos:'Nenhum card decidido.',todos:'Nenhum card na triagem.'};
// One card of the list, with the columns of its tab. A tag of the card is a link to the list
// filtered by it.
function triRow(i,tab,s){
  const t=i.triage,cell=intakeCardCell(i,x=>triHref({...s,tag:x,page:1})),product=`<td>${esc(i.product_name)}</td>`;
  const score=t?`<strong class="score">${scoreText(t.score)}</strong>${i.quartile?`<div class="demand-meta">${i.quartile}º quartil</div>`:''}`:'—';
  const status=`<td>${intakeBadge(i)}${i.demand_id?` <a class="small" href="#/demands/${esc(i.demand_id)}">abrir demanda</a>`:''}</td>`,by=`<td class="small">${esc(i.decision?.by||'')}<div class="demand-meta">${date(i.decision?.at)}</div></td>`;
  if(tab==='decisao')return `<tr><td class="nowrap">${score}</td>${cell}${product}<td>${t?altTag(t):''}</td><td><div class="chips triage-grades">${(t?.grades||[]).map(g=>`<span class="chip" title="${esc(g.name)}: peso ${g.weight}%${g.inverse?', invertido':''}${g.defaulted?', valor padrão (campo vazio no card)':''}">${esc(g.name)} ${g.grade}${g.defaulted?'*':''}</span>`).join('')}</div></td><td class="muted small nowrap">${date(t?.at)}</td></tr>`;
  if(tab==='fila')return `<tr>${cell}${product}<td>${intakeBadge(i)}</td><td class="muted small nowrap">${date(i.queued_at)}</td></tr>`;
  if(tab==='falhas')return `<tr>${cell}${product}<td class="small">${esc(i.error||'')}</td></tr>`;
  if(tab==='concluidos')return `<tr>${cell}${product}${by}</tr>`;
  if(tab==='decididos')return `<tr>${cell}${product}${status}<td class="nowrap">${t?scoreText(t.score):'—'}</td>${by}</tr>`;
  return `<tr>${cell}${product}${status}<td class="nowrap">${score}</td><td class="muted small nowrap">${date(i.created_at)}</td></tr>`;
}
const triTable=(list,tab,s)=>`<div class="table-wrap"><table><thead><tr>${triCols[tab].map(c=>`<th>${c}</th>`).join('')}</tr></thead><tbody>${list.map(i=>triRow(i,tab,s)).join('')}</tbody></table></div>`;
// The options of a filter: the values the server offers and, when the one in the address is not
// among them (a tag no card has any more), that one too, so the filter in use is always on screen.
function triOptions(all,list,value,name=v=>v){
  const items=(list||[]).map(f=>({value:f.value,text:`${name(f.value)} (${f.count})`}));
  if(value&&!items.some(f=>f.value.toLowerCase()===value.toLowerCase()))items.unshift({value,text:name(value)});
  return `<option value="">${esc(all)}</option>`+items.map(f=>`<option value="${esc(f.value)}"${f.value.toLowerCase()===value.toLowerCase()?' selected':''}>${esc(f.text)}</option>`).join('');
}
// What was drawn last of each part that is patched in place, and the order of the requests of the
// list. triFor is the state the list on screen answers: while a newer one is on its way, the rows
// keep the columns of their own tab and the page of the address is not corrected by an old answer.
const triCache={boards:'',rows:'',selects:''};
let triSeq=0,triTimer=0,triFor=null;
function triageView(){
  // The state a refresh has just read from this address is kept: the list on screen answers it (triFor).
  const at=triState(location.hash),s=state.tri=state.tri&&triHref(state.tri)===triHref(at)?state.tri:at;
  const tabs=triTabs.map(([k,,n])=>`<a class="px-tab" role="tab" id="ttab-${k}" data-tab="${k}" href="${esc(triHref({...s,tab:k,page:1}))}" aria-controls="triage-panel" aria-selected="${k===s.tab}" tabindex="${k===s.tab?0:-1}">${esc(n)} <span class="px-tab__count" data-count></span></a>`).join('');
  $('#content').innerHTML=head('Triagem','Cards do quadro de produto, analisados contra o código. O score ordena; aprovar ou rejeitar é decisão sua.')+
    '<div id="triage-boards"></div>'+
    '<section class="panel triage-list" aria-label="Cards da triagem">'+
    `<div class="px triage-bar triage-filters"><label class="search board-search triage-search">${icon('search')}<input id="triage-search" type="search" maxlength="100" placeholder="Buscar por texto ou número" aria-label="Buscar cards da triagem por texto ou número" value="${esc(s.q)}"></label>`+
    '<select class="px-select board-product" id="triage-product" aria-label="Filtrar produto"></select><select class="px-select board-product" id="triage-type" aria-label="Filtrar tipo de card"></select><select class="px-select board-product" id="triage-tag" aria-label="Filtrar tag do card"></select><select class="px-select board-product" id="triage-class" aria-label="Filtrar sugestão da triagem funda"></select>'+
    `<span class="triage-period"><select class="px-select" id="triage-date" aria-label="Data do período">${triDates.map(([k,n])=>`<option value="${k}"${k===s.date?' selected':''}>${esc(n)}</option>`).join('')}</select><label class="triage-day">de <input class="px-input" type="date" id="triage-from" value="${esc(s.from)}"></label><label class="triage-day">até <input class="px-input" type="date" id="triage-to" value="${esc(s.to)}"></label></span>`+
    '<button type="button" class="px-btn px-btn--sm px-btn--quiet" id="triage-clear" hidden>Limpar filtros</button></div>'+
    `<div class="px triage-bar"><div class="px-tabs list-tabs" id="triage-tabs" role="tablist" aria-label="Situação dos cards">${tabs}</div></div>`+
    '<p class="small muted triage-note" id="triage-note"></p><div id="triage-panel" role="tabpanel"></div>'+
    `<div class="px triage-bar">${pagerHTML('triage-pager','Páginas da lista da triagem')}</div></section>`;
  triCache.boards=triCache.rows=triCache.selects='';
  // What is typed is asked after a pause; the address follows every key, without a step in the history.
  $('#triage-search').oninput=e=>{state.tri={...state.tri,q:e.target.value,page:1};history.replaceState(null,'',triHref(state.tri));clearTimeout(triTimer);triTimer=setTimeout(loadTriage,300)};
  const pick=(id,key)=>{$(id).onchange=e=>triGo({[key]:e.target.value,page:1})};
  pick('#triage-product','product');pick('#triage-type','type');pick('#triage-tag','tag');pick('#triage-class','cls');pick('#triage-date','date');pick('#triage-from','from');pick('#triage-to','to');
  $('#triage-clear').onclick=()=>{triGo({q:'',product:'',type:'',tag:'',cls:'',from:'',to:'',date:'entered',page:1});$('#triage-search').focus()};
  bindTabs($('#triage-tabs'),(k,focus)=>{triageRoute();if(focus)$('#ttab-'+k)?.focus()});
  bindPager($('#triage-pager'),to=>{triGo({page:to});
    // A page read from its foot starts again at its top, under the filters.
    const top=$('#triage-tabs').getBoundingClientRect().top;if(top<0)scrollBy(0,top-8)});
  // The parts drawn again keep these: the click is taken where it does not change.
  $('#triage-panel').onclick=e=>{const a=e.target.closest('[data-intake]');if(a){e.preventDefault();openIntake(a.dataset.intake)}};
  $('#triage-boards').onclick=async e=>{
    const b=e.target.closest('[data-triage-import],[data-capture]');if(!b)return;
    if(b.dataset.triageImport)return triageImportForm(b.dataset.triageImport);
    b.disabled=true;b.textContent='Lendo…';
    try{const r=await send('/products/'+encodeURIComponent(b.dataset.capture)+'/triage/capture',{});toast(`Quadro lido: ${r.listed} card(s), ${r.created} novo(s), ${r.updated} atualizado(s).`)}catch(err){toast(err.message)}
    b.disabled=false;triCache.boards='';await refresh()};
  drawTriage();
}
// A filter, a tab or a page chosen on the page: a step in the history, and the list is asked again.
function triGo(change){
  const s=state.tri=triNorm({...state.tri,...change});history.pushState(null,'',triHref(s));
  triSync(s);clearTimeout(triTimer);loadTriage();
}
// The fields that are not drawn again show the state: after "Limpar filtros", a period given
// backwards, or an address that came from the history. The lists of options follow in drawTriage.
function triSync(s){
  for(const [id,v] of [['#triage-search',s.q],['#triage-date',s.date],['#triage-from',s.from],['#triage-to',s.to]]){const el=$(id);if(el.value!==v)el.value=v;}
}
// A new list in the address (a tab, a tag of a card, back and forward, a link) on the page already drawn.
function triageRoute(){
  if(hashParts()[0]!=='triage'||!$('#triage-panel'))return false;
  triSync(state.tri=triState(location.hash));
  clearTimeout(triTimer);loadTriage();return true;
}
// Asks the list of the address alone, without the rest of a refresh. An answer that arrives after
// a newer request was made is dropped.
async function loadTriage(){
  const seq=++triSeq,s=state.tri;
  let data;try{data=await request(triPath(s))}catch(err){if(seq===triSeq)toast(err.message);return}
  if(seq!==triSeq||state.page!=='triage')return;
  state.triage=data;triFor=s;drawTriage();
}
function drawTriage(){
  const root=$('#triage-panel'),t=state.triage;if(!root||!t)return;
  let s=state.tri;const fresh=triFor===s,tab=(triFor||s).tab;
  // A page that no longer exists (the list got shorter): the server answered the last one.
  if(fresh&&t.page&&t.page!==s.page){s=state.tri=triFor={...s,page:t.page};history.replaceState(null,'',triHref(s));}
  const boards=t.products.map(p=>{const c=p.capture;
    return `<div class="triage-board"><div><strong>${esc(p.name)}</strong><span class="small muted">${c?(c.error?`<span class="triage-error">A última leitura do quadro falhou: ${esc(c.error)}</span>`:`Quadro lido <span data-ago="${esc(c.at)}"></span> · ${c.listed} card(s) no filtro${c.truncated?' (o filtro devolve mais cards do que o limite de uma leitura)':''}`):'Quadro ainda não lido nesta execução do controlador'} · até ${p.daily_limit} triagens por dia${p.deep?' · triagem funda'+(p.wait?`; a próxima ${esc(p.wait)}`:''):''} · ${p.write?'escreve as decisões e a ordem no Azure DevOps':'modo sombra: nada é escrito no Azure DevOps'}</span></div>${can('demands.operate')?`<div class="triage-board-actions"><button class="btn small" data-triage-import="${esc(p.id)}">Importar cards</button><button class="btn small" data-capture="${esc(p.id)}">Ler quadro agora</button></div>`:''}</div>`}).join('');
  const top=t.products.length?`<section class="panel triage-boards">${boards}</section>`:`<div class="banner">Nenhum produto com a triagem ligada. ${can('products.manage')?'Ligue em Produtos, no cadastro do produto, seção “Triagem de cards”.':'Peça a quem administra os produtos para ligar a triagem no cadastro.'}</div>`;
  // A button being used (Lendo…) is not drawn over.
  if(triCache.boards!==top&&!$('#triage-boards [data-capture]:disabled')){$('#triage-boards').innerHTML=top;triCache.boards=top;}
  // The filters: the product among the ones that triage (and the one of a card left in the list), the
  // values the cards have. Drawn again only when they change, so an open list of options stays.
  const f=t.facets||{},known=t.products.map(p=>({value:p.id,name:p.name}));
  const selects=JSON.stringify([known,f,s.product,s.type,s.tag,s.cls]);
  if(triCache.selects!==selects){
    triCache.selects=selects;
    $('#triage-product').innerHTML='<option value="">Todos os produtos</option>'+(s.product&&!known.some(p=>p.value===s.product)?[{value:s.product,name:'Produto fora da triagem'}]:[]).concat(known).map(p=>`<option value="${esc(p.value)}"${p.value===s.product?' selected':''}>${esc(p.name)}</option>`).join('');
    $('#triage-type').innerHTML=triOptions('Todos os tipos',f.types,s.type);
    $('#triage-tag').innerHTML=triOptions('Todas as tags',f.tags,s.tag);
    $('#triage-class').innerHTML=triOptions('Todas as sugestões',f.classifications,s.cls,v=>deepClasses[v]||v);
    // A filter with nothing to choose is not offered: one product, no tag read yet, no deep triage.
    $('#triage-product').hidden=known.length<2&&!s.product;$('#triage-tag').hidden=!f.tags?.length&&!s.tag;$('#triage-class').hidden=!f.classifications?.length&&!s.cls;
  }
  $('#triage-clear').hidden=!triFiltered(s);
  $$('#triage-tabs [role=tab]').forEach(a=>{
    const k=a.dataset.tab,on=k===s.tab;
    a.setAttribute('aria-selected',String(on));a.tabIndex=on?0:-1;a.setAttribute('href',triHref({...s,tab:k,page:1}));
    $('[data-count]',a).textContent=triCount(t.counts,k);
  });
  root.setAttribute('aria-labelledby','ttab-'+tab);
  setText($('#triage-note'),triNotes[tab]);
  const list=t.intakes||[],others=triCount(t.counts,'todos');
  const html=list.length?triTable(list,tab,s):`<div class="empty"><p>${triFiltered(s)?'Nenhum card com estes filtros'+(tab==='todos'?'.':' nesta aba.'):triEmpty[tab]}</p>${triFiltered(s)&&others&&tab!=='todos'?`<p><a class="btn small" href="${esc(triHref({...s,tab:'todos',page:1}))}">Ver nas outras abas (${others})</a></p>`:''}</div>`;
  if(triCache.rows!==html){
    const had=root.contains(document.activeElement),id=had&&document.activeElement.closest('[data-intake]')?.dataset.intake;
    root.innerHTML=html;triCache.rows=html;
    // The card that had the focus keeps it; when it left the page, the tab takes it.
    if(had)(id&&$(`[data-intake="${CSS.escape(id)}"]`,root)||$('#ttab-'+tab))?.focus({preventScroll:true});
  }
  setPager($('#triage-pager'),t.page||1,t.pages||1,t.total??list.length,triSize);
  tick();
}
// Import of chosen cards to the triage of a product (decision 116): the cards a person names, by
// number or by the address of a board, a query or a card, enter the queue whatever the filter of
// the registration selects. The server reads each card again from the provider at the import.
// A card can enter when nobody has it, or when the triage of another product rejected it (decision
// 119): then its record passes to this product.
const triageImportFree=c=>c.situation==='new'||c.situation==='other'&&c.intake_status==='rejected';
const triageImportNote=c=>c.situation==='demand'?`Já é a demanda ${esc(c.demand?.id||'')}${c.demand?.status?' ('+esc(statusNames[c.demand.status]||c.demand.status)+')':''}`:
  c.situation==='other'?(c.intake_status==='rejected'?`Rejeitado na triagem do produto ${esc(c.product||'')}: pode vir para esta`:`Na triagem do produto ${esc(c.product||'')}`):
  c.situation==='triage'?`Já está na triagem: ${esc(intakeStatus[c.intake_status]||c.intake_status||'')}`:'Pode entrar na triagem';
function triageImportRows(cards){
  if(!cards.length)return '<div class="form-hint">Nenhum card encontrado.</div>';
  const link=c=>/^https?:\/\//.test(c.url||'')?`<a href="${esc(c.url)}" target="_blank" rel="noopener noreferrer">${esc(c.id)}</a>`:esc(c.id);
  return '<div class="card-tools"><label class="checkbox-label"><input type="checkbox" id="triage-import-all">Selecionar todos os que podem entrar</label></div>'+
    `<div class="table-wrap card-table"><table><thead><tr><th></th><th>Card</th><th>Título</th><th>Situação no Azure</th><th>Na triagem</th></tr></thead><tbody>${cards.map(c=>`<tr data-card="${esc(c.id)}"><td><input type="checkbox" data-pick aria-label="Enviar o card ${esc(c.id)} à triagem" ${triageImportFree(c)?'':'disabled'}></td><td class="mono">${link(c)}<div class="demand-meta">${esc(c.type||'')}</div></td><td>${esc(c.title)}</td><td>${esc(c.state||'')}</td><td class="small">${triageImportNote(c)}</td></tr>`).join('')}</tbody></table></div>`;
}
// What the import answered, in one sentence; bad: the cards that did not enter, with the reason.
function triageImportSummary(results){
  const count=s=>results.filter(r=>r.status===s).length,made=count('created'),had=count('exists'),demand=count('demand'),moved=results.filter(r=>r.moved_from).length;
  return {made,bad:results.filter(r=>r.status==='error'),
    text:`${made} card(s) na fila da triagem`+(moved?` (${moved} vindo(s) da triagem de outro produto)`:'')+(had?`, ${had} já estava(m) na triagem`:'')+(demand?`, ${demand} já é(são) demanda`:'')};
}
function triageImportForm(productID){
  const p=(state.triage?.products||[]).find(x=>x.id===productID);
  if(!p){toast('Produto sem a triagem ligada.');return}
  const path='/products/'+encodeURIComponent(productID)+'/triage/';
  const picked=()=>$$('#triage-import-result tr[data-card]',modal).filter(tr=>$('[data-pick]',tr).checked);
  const list=async()=>{
    const box=$('#triage-import-result',modal),b=$('#triage-import-list',modal);b.disabled=true;$('#form-error').textContent='';box.innerHTML='<div class="form-hint">Consultando o Azure DevOps…</div>';
    try{
      const data=await request(path+'cards?filter='+encodeURIComponent($('[name=filter]',modal).value));
      const free=data.cards.filter(triageImportFree).length;
      box.innerHTML=`<p class="small muted">${data.cards.length} card(s), ${free} pode(m) entrar na triagem.${data.truncated?` O filtro encontra mais de ${data.limit}: só os ${data.limit} alterados mais recentemente aparecem; restrinja o filtro para ver os outros.`:''}</p>`+triageImportRows(data.cards);
      const all=$('#triage-import-all',box);
      if(all)all.onchange=()=>$$('[data-pick]:not(:disabled)',box).forEach(x=>x.checked=all.checked);
    }catch(err){box.innerHTML='';$('#form-error').textContent=err.message}finally{b.disabled=false}
  };
  formDialog('Importar cards para a triagem',`Produto ${esc(p.name)}. Os cards escolhidos entram na fila da triagem, mesmo fora do filtro do cadastro.`,
    '<label class="field"><span>Cards</span><textarea name="filter" class="card-filter" placeholder="1758&#10;2040&#10;https://dev.azure.com/organizacao/projeto/_workitems/edit/2041"></textarea><small>Os números dos cards, ou o endereço de um card, de uma consulta salva, de um quadro ou do backlog de um time; um por linha.</small></label>'+
    '<button type="button" class="btn" id="triage-import-list">Listar cards</button><div id="triage-import-result"></div>'+
    `<div class="form-hint">Cada card importado é triado na sua vez: conta no limite de ${esc(p.daily_limit)} triagens por dia do produto e espera vaga, conta de análise e, em produto Windows, VM. O texto do card é lido do Azure DevOps com o token do produto, e o card continua sendo acompanhado: se mudar no quadro, a triagem fica sabendo. A importação não escreve nada no Azure DevOps. Um card que já é demanda, ou que já está na triagem, não entra de novo.</div>`,
    async()=>{
      const cards=picked().map(tr=>Number(tr.dataset.card));
      if(!cards.length)throw new Error('Liste os cards e selecione ao menos um.');
      const results=[];
      // The server takes up to 50 cards per request.
      for(let i=0;i<cards.length;i+=50)results.push(...(await send(path+'import',{cards:cards.slice(i,i+50)})).results);
      const r=triageImportSummary(results);
      if(r.bad.length){await list();await refresh();throw new Error(r.text+'. Não importados: '+r.bad.map(x=>`card ${x.id}: ${x.error}`).join('; '));}
      toast(r.text+'.');
    },'Enviar à triagem');
  $('#triage-import-list',modal).onclick=list;
}
// One card in triage, whole: the opinion of the agent, the grades, the text captured and the history.
async function openIntake(id){
  let data;try{data=await request('/intakes/'+encodeURIComponent(id))}catch(err){toast(err.message);return}
  const {intake:i,events,runs,writing}=data,t=i.triage,c=i.card,a=t?.alternative,decided=['approved','rejected'].includes(i.status),idle=i.status!=='running',deepReady=t?.deep&&i.status==='triaged';
  const q=t?data.quartile||0:0;
  const block=(title,body)=>body?`<div class="rule-title">${title}</div>${body}`:'';
  const gradeRows=(t?.grades||[]).map(g=>`<tr><td><strong>${esc(g.name)}</strong><div class="demand-meta">${g.source==='field'?'campo do card':'agente'}${g.inverse?' · invertido':''}</div></td><td class="nowrap">${g.weight}%</td><td class="nowrap">${g.grade}</td><td class="nowrap">${scoreText(gradePoints(g))}</td><td class="small">${g.source==='field'?`${esc(g.field)} = ${esc(g.value)}${g.defaulted?' (valor padrão: campo vazio no card)':''}`:esc(g.reason||'')}${g.changed_by?`<div class="demand-meta">Nota alterada por ${esc(g.changed_by)}</div>`:''}</td></tr>`).join('');
  const actions=[
    can('demands.decide')&&!decided&&idle?'<button class="btn primary" type="button" data-intake-act="approve">Aprovar: vira demanda</button><button class="btn danger" type="button" data-intake-act="reject">Rejeitar</button>':'',
    can('demands.decide')&&t?.deep&&data.deep&&['triaged','failed'].includes(i.status)?`<button class="btn" type="button" data-intake-act="deepen">${i.deepen?'Tentar de novo a rodada':'Devolver para aprofundar'}</button>`:'',
    can('demands.decide')&&deepReady?'<button class="btn" type="button" data-intake-act="conclude">Concluir sem liberar</button>':'',
    can('demands.operate')&&i.status==='running'&&(data.deep||runs.some(r=>r.deep&&r.status==='running'))?'<button class="btn danger" type="button" data-intake-act="stop">Parar</button>':'',
    can('demands.decide')&&i.status==='triaged'?'<button class="btn" type="button" data-intake-act="grades">Alterar notas</button>':'',
    t?.deep&&data.dossier?'<button class="btn" type="button" data-intake-export title="Abre a impressão do navegador com o parecer formatado como documento: escolha Salvar como PDF. Confira antes de enviar para fora do Praxis: o parecer pode trazer dado de cliente.">Exportar PDF</button>':'',
    can('demands.operate')&&['triaged','failed','rejected','concluded'].includes(i.status)?`<button class="btn" type="button" data-intake-act="retriage">${['rejected','concluded'].includes(i.status)?'Reabrir e triar de novo':'Triar de novo'}</button>`:'',
    can('demands.operate')&&writing&&i.write?.error?'<button class="btn" type="button" data-intake-act="write">Tentar escrever no card de novo</button>':''].join('');
  modal.className='';modal.innerHTML=`<div class="modal-head"><div><h2 id="modal-title">Card ${c.id}: ${esc(c.title)}</h2><p>${esc(i.product_name)}${c.type?' · '+esc(c.type):''}${c.state?' · '+esc(c.state):''} · ${intakeBadge(i)}${c.url?` · <a href="${esc(safeURL(c.url))}" target="_blank" rel="noopener noreferrer">abrir no Azure DevOps</a>`:''}</p></div><button type="button" class="icon-btn" data-dismiss aria-label="Fechar">${icon('close')}</button></div><div class="modal-body intake-body">`+
    (i.error?`<div class="banner error">${esc(i.error)}</div>`:'')+
    (i.imported?`<p class="small muted">Importado para a triagem por ${esc(i.imported.by)} em ${date(i.imported.at)}, fora do filtro do produto.</p>`:'')+
    (t?.deep&&i.ungraded?.length&&!i.stale?`<div class="banner">Os critérios da triagem mudaram no cadastro do produto e o parecer abaixo não tem nota para ${esc(i.ungraded.join(', '))}. O score é o dos critérios anteriores. A triagem funda não é refeita sozinha: se a nota importa, peça “Triar de novo”.</div>`:'')+
    (t?.partial?'<div class="banner">Parecer parcial: o tempo da triagem acabou e o agente entregou o que já tinha apurado. Veja as lacunas abaixo.</div>':'')+
    (i.stale?`<div class="banner">${i.status==='concluded'?'O texto do card mudou no quadro depois da conclusão. Aprovar usa o texto de agora; “Reabrir e triar de novo” refaz a triagem.':i.ungraded?.length?`Os critérios da triagem mudaram no cadastro do produto e o parecer abaixo não tem nota para ${esc(i.ungraded.join(', '))}. O score abaixo é o dos critérios anteriores; uma nova triagem está na fila.`:t?'O card mudou no quadro, ou alguém pediu outra triagem, depois do parecer abaixo. Uma nova triagem está na fila.':'Uma nova triagem está na fila.'}</div>`:'')+
    (i.returned?`<div class="banner">Este card voltou para a triagem: a demanda <a href="#/demands/${esc(i.returned.demand_id)}" data-dismiss>${esc(i.returned.demand_id)}</a>${i.returned.approval?`, criada pela aprovação de ${esc(i.returned.approval.by)} em ${date(i.returned.approval.at)},`:''} foi cancelada por ${esc(i.returned.cancelled_by)} em ${date(i.returned.cancelled_at)}. ${t&&i.status==='triaged'?'O parecer abaixo é o que ele já tinha; aprove ou rejeite de novo.':'Ele aguarda uma triagem.'} O que o Praxis já escreveu no card do Azure DevOps (comentário da aprovação, refinamento, tag Refinado_Praxis) continua lá.</div>`:'')+
    (i.decision?`<div class="banner ${i.decision.approved?'success':''}">${i.decision.approved?'Aprovado':i.decision.concluded?'Concluído, sem liberar o desenvolvimento,':'Rejeitado'} por ${esc(i.decision.by)} em ${date(i.decision.at)}.${i.decision.text?' '+esc(i.decision.text):''}${i.demand_id?` <a href="#/demands/${esc(i.demand_id)}" data-dismiss>Abrir a demanda</a>`:''}</div>`:'')+
    (t?`<div class="score-box"><strong>${scoreText(t.score)}</strong><span>de 100${q?` · ${q}º quartil entre os cards triados deste produto`:''}<br>Triado em ${date(t.at)}${t.commit?` · código no commit <span class="mono">${esc(t.commit.slice(0,12))}</span>`:''}</span></div>`+
      block('Parecer',`<div class="prose">${esc(t.summary)}</div>`)+
      (t.deep?dossierHTML(data.dossier,t):'')+
      block('Alternativa já implementada',`<p>${altTag(t)}</p>`+(a.exists!=='no'?`<ul class="proposal-list"><li><strong>O que é:</strong> ${esc(a.what)}</li><li><strong>Onde fica:</strong> ${esc(a.where)}</li><li><strong>Como usar:</strong> ${esc(a.how)}</li>${a.gaps?`<li><strong>O que não atende:</strong> ${esc(a.gaps)}</li>`:''}</ul>`:''))+
      block('Notas',`<div class="table-wrap intake-grades"><table><thead><tr><th>Critério</th><th>Peso</th><th>Nota</th><th>Pontos</th><th>Motivo ou valor</th></tr></thead><tbody>${gradeRows}</tbody></table></div>`)+
      block('Produtos impactados',t.impacted?.length?`<ul class="proposal-list">${t.impacted.map(x=>`<li><span class="mono">${esc(x.product)}</span>: ${esc(x.reason)}</li>`).join('')}</ul>`:'')+
      block('Observações do agente',t.findings?.length?`<ul class="proposal-list">${t.findings.map(x=>`<li>${esc(x)}</li>`).join('')}</ul>`:'')
      :`<p class="muted">${i.status==='running'?'Um agente está triando este card agora.':'Este card ainda não tem um parecer.'}</p>`)+
    block('Aprofundamentos pedidos',i.rounds?.length?`<ul class="proposal-list">${i.rounds.map(r=>`<li>${date(r.at)} · ${esc(r.by)}: ${esc(r.text)}</li>`).join('')}</ul>`:'')+
    block('Azure DevOps',cardWriteState(i,writing))+
    `<details class="intake-text"><summary>Texto do card capturado do quadro</summary>${c.description?`<div class="rule-title">Descrição</div><div class="prose">${esc(c.description)}</div>`:'<p class="muted small">O card não tem descrição.</p>'}${c.acceptance?`<div class="rule-title">Critérios de aceite</div><div class="prose">${esc(c.acceptance)}</div>`:''}${Object.keys(c.fields||{}).length?`<div class="rule-title">Campos lidos</div><ul class="proposal-list">${Object.entries(c.fields).map(([k,v])=>`<li><span class="mono">${esc(k)}</span> = ${esc(v)}</li>`).join('')}</ul>`:''}</details>`+
    (runs.length?block('Triagens',`<ul class="proposal-list">${runs.map(r=>`<li>${date(r.started_at)} · ${esc(r.agent||'conta removida')} (${esc(harnessNames[r.harness]||r.harness)}) · ${esc(statusNames[r.status]||r.status)}${deepRunText(r)} <button type="button" class="btn text small" data-intake-run="${esc(r.id)}">ver atividade</button>${r.error?`<div class="demand-meta">${esc(r.error)}</div>`:''}</li>`).join('')}</ul>`):'')+
    block('Histórico',`<ul class="timeline">${events.map(e=>`<li><p>${esc(e.message)}</p><span class="small muted">${date(e.created_at)}</span></li>`).join('')}</ul>`)+
    `</div><div class="modal-foot">${actions}<button class="btn" type="button" data-dismiss>Fechar</button></div>`;
  $$('[data-dismiss]',modal).forEach(b=>b.onclick=()=>modal.close());
  $$('[data-intake-run]',modal).forEach(b=>b.onclick=()=>openActivity(b.dataset.intakeRun,()=>openIntake(id)));
  $$('[data-intake-act]',modal).forEach(b=>b.onclick=()=>intakeAction(i,b.dataset.intakeAct,writing,data.conclusion));
  $$('[data-intake-export]',modal).forEach(b=>b.onclick=()=>exportIntake(i,t,data.dossier));
  if(!modal.open)modal.showModal();
}
// An error of the provider as a sentence, before the next one.
const sentence=t=>/[.!?]$/.test(String(t||'').trim())?String(t).trim():String(t||'').trim()+'.';
// What the Praxis writes, or still has to write, in the card of the board (decision 37).
function cardWriteState(i,writing){
  const w=i.write,o=w?.order,rows=[];
  const pending=writing?'pendente':'pendente; a escrita no Azure DevOps está desligada no cadastro do produto';
  if(w?.comment)rows.push(`<li><strong>Comentário da decisão:</strong> ${w.comment.written_at?'escrito em '+date(w.comment.written_at):w.comment.sent?pending+' (uma tentativa saiu sem confirmação: antes de escrever de novo, o Praxis procura o comentário no card)':pending}<div class="prose small muted">${esc(w.comment.text)}</div></li>`);
  for(const g of w?.tags||[])rows.push(`<li><strong>Tag ${esc(g.name)}:</strong> ${g.written_at?'escrita em '+date(g.written_at):pending}</li>`);
  if(o?.moved)rows.push(`<li><strong>Ordem do backlog:</strong> uma pessoa moveu o card (o campo tem ${esc(o.found??'vazio')}, o Praxis tinha gravado ${esc(o.written??'—')}); o Praxis não mexe mais na ordem dele</li>`);
  else if(o?.written!=null)rows.push(`<li><strong>Ordem do backlog:</strong> <span class="mono">${esc(o.field)}</span> = ${esc(o.written)}, gravada em ${date(o.written_at)} pelo score</li>`);
  else if(writing&&i.triage)rows.push('<li><strong>Ordem do backlog:</strong> pendente</li>');
  if(!writing&&!rows.length)return '<p class="muted small">Modo sombra: a escrita no Azure DevOps está desligada no cadastro deste produto, e nada deste card é escrito lá.</p>';
  return (w?.error?`<div class="banner error">A última tentativa de escrever no card falhou${w.last_at?' em '+date(w.last_at):''}: ${esc(sentence(w.error))}${w.next_at&&writing?` Nova tentativa automática a partir de ${date(w.next_at)}.`:''}</div>`:'')+(rows.length?`<ul class="proposal-list">${rows.join('')}</ul>`:'');
}
function intakeAction(i,action,writing,conclusion){
  const path='/intakes/'+encodeURIComponent(i.id)+'/',what=`Card ${i.card.id}: ${esc(i.card.title)}`;
  if(action==='write'){
    send(path+'write',{}).then(()=>{toast('Nova tentativa pedida: a escrita no card sai em alguns segundos.');openIntake(i.id)}).catch(err=>toast(err.message));
  }else if(action==='stop'){
    formDialog('Parar a triagem',what,'<div class="form-hint">O agente para agora e o que ele apurou nesta rodada se perde. O card fica em “Triagem falhou”, com o seu nome, e não volta sozinho para a fila. Um aprofundamento pedido continua pedido.</div>',async()=>{await send(path+'stop',{});toast('Triagem parada.')},'Parar');
  }else if(action==='deepen'){
    formDialog(i.deepen?'Tentar de novo a rodada':'Devolver para aprofundar',what,area(i.deepen?'O que falta (vazio: repete o pedido anterior)':'O que falta (obrigatório)','text',i.deepen?.text||'','Ex.: falta o impacto nas filiais')+'<div class="form-hint">O agente parte do parecer atual, com as capturas dele, e responde primeiro ao que você escrever. O parecer atual continua visível até o novo chegar.</div>',async fd=>{const text=String(fd.get('text')).trim();await send(path+'deepen',{text:i.deepen&&text===(i.deepen.text||'')?'':text});toast('Card de volta à triagem, para aprofundar.')},'Devolver');
  }else if(action==='conclude'){
    formDialog('Concluir sem liberar',what,'<div class="form-hint">Nenhuma demanda é criada. O card do Azure DevOps recebe a tag <code>Triado_Praxis</code> e o comentário abaixo, também com a escrita no Azure DevOps desligada neste produto; o estado do card não muda. Confira se o texto não traz dado de cliente.</div>'+`<div class="prose conclusion">${esc(conclusion||'')}</div>`+area('Observação (opcional, vai no fim do comentário)','text','',''),async fd=>{await send(path+'conclude',{text:String(fd.get('text'))});toast('Triagem concluída: o comentário vai para o card em alguns segundos.')},'Concluir');
  }else if(action==='retriage'){
    formDialog(['rejected','concluded'].includes(i.status)?'Reabrir e triar de novo':'Triar de novo',what,`<div class="form-hint">O card volta para o fim da fila da triagem. O parecer atual continua visível até o novo chegar.${i.triage?.deep?' A nova triagem recomeça do zero; para partir do parecer atual, use “Devolver para aprofundar”.':''}</div>`,async()=>{await send(path+'retriage',{});toast('Card na fila da triagem.')},'Pôr na fila');
  }else if(action==='reject'){
    formDialog('Rejeitar card',what,area('Justificativa (obrigatória)','text',i.triage?.alternative.exists==='yes'?`Já existe alternativa: ${i.triage.alternative.what}. ${i.triage.alternative.how}`:'','Ex.: já existe alternativa; indique qual e como usar')+(writing?'<div class="form-hint">O card do Azure DevOps recebe a tag Rejeitado_Praxis e um comentário com esta justificativa, a alternativa já existente (quando a triagem achou uma) e o seu nome. O estado do card não muda.</div>':'<div class="form-hint">A escrita no Azure DevOps está desligada neste produto (modo sombra): a rejeição fica registrada só no Praxis.</div>'),async fd=>{await send(path+'reject',{text:String(fd.get('text'))});toast('Card rejeitado.')},'Rejeitar');
  }else if(action==='approve'){
    formDialog('Aprovar card',what,(i.triage?'':'<div class="banner">Este card não tem uma triagem concluída: a demanda nasce sem score e fica atrás das que têm.</div>')+kindFields(/bug|erro|defeito/i.test(i.card.type||'')?'bug':'improvement')+
      '<label class="checkbox-label"><input type="checkbox" name="paused">Criar em espera (não entra na fila até alguém retomar)</label>'+
      '<label class="checkbox-label"><input type="checkbox" name="priority">Prioridade: atender antes das demandas sem prioridade</label>'+
      area('Observação (opcional)','text','','Fica no histórico do card')+
      `<div class="form-hint">O card vira uma demanda do Backlog de ${esc(i.product_name)}, com o texto capturado do quadro, o número do card como ID${i.triage?` e o score ${scoreText(i.triage.score)}, que a ordena na fila entre as demandas da mesma prioridade`:''}.${writing?' O card do Azure DevOps recebe um comentário com o score, as notas e o seu nome; o estado dele não muda.':''} Quando a demanda abrir o PR, ele é vinculado ao card.</div>`,
      async fd=>{const r=await send(path+'approve',{kind:fd.get('kind'),visual_proposal:fd.has('visual_proposal'),paused:fd.has('paused'),priority:fd.has('priority'),text:String(fd.get('text'))});toast('Card aprovado: demanda criada.');location.hash='#/demands/'+r.demand_id},'Aprovar');
    bindKind();
  }else if(action==='grades'){
    const grades=i.triage.grades.filter(g=>g.source==='agent');
    formDialog('Alterar notas',what,'<div class="form-hint">Só as notas que o agente propôs mudam aqui. As que vêm de um campo do card (como Alcance e Cluster) mudam no próprio card, e a captura seguinte recalcula o score.</div>'+
      grades.map(g=>select(`${g.name} (peso ${g.weight}%${g.inverse?', invertido':''})`,'grade_'+g.key,[1,2,3,4,5].map(n=>[String(n),String(n)]),String(g.grade))+(g.reason?`<div class="form-hint">${esc(g.reason)}</div>`:'')).join('')+
      area('Justificativa (obrigatória)','text','','Por que a nota muda'),
      async fd=>{const changed=Object.fromEntries(grades.filter(g=>Number(fd.get('grade_'+g.key))!==g.grade).map(g=>[g.key,Number(fd.get('grade_'+g.key))]));
        if(!Object.keys(changed).length)throw new Error('Nenhuma nota foi alterada.');
        const r=await send(path+'grades',{grades:changed,text:String(fd.get('text'))});toast('Notas alteradas: score '+scoreText(r.intake.triage.score)+'.')},'Salvar notas');
  }
}
// Criteria of the triage of a product: who gives the grade (the agent or a field of the card) and
// the weight. The suggested ones are the defaults of the server (core.DefaultCriteria).
const defaultCriteria=[
  {key:'impact',name:'Impacto',weight:40,source:'agent',guide:'Quanto o pedido muda o resultado de quem usa: 1 = cosmético ou conveniência; 3 = melhora um fluxo usado com frequência; 5 = destrava uma operação, evita perda financeira ou obrigação legal.'},
  {key:'reach',name:'Alcance',weight:30,source:'field',field:'Custom.Alcance',scale:'percent',bands:[20,40,60,80],default:'50'},
  {key:'cluster',name:'Cluster de cliente',weight:20,source:'field',field:'Custom.Cluster_de_cliente',scale:'options',options:{low:1,medium:3,high:5},default:'high'},
  {key:'effort',name:'Esforço',weight:10,source:'agent',inverse:true,guide:'Tamanho da mudança no código: 1 = localizada, um ponto do sistema; 3 = várias rotinas ou telas de um módulo; 5 = atravessa módulos ou produtos, muda dados ou integrações.'}];
function criterionRow(c={}){
  return `<div class="criterion-row check-row"><div class="form-grid">${field('Critério','crit_name',c.name||'','Ex.: Impacto')}${field('Peso (%)','crit_weight',c.weight||'','','number')}</div><div class="form-grid">${field('Identificador','crit_key',c.key||'','Minúsculas, números e _, ex.: impact')}${select('De onde vem a nota','crit_source',[['agent','Do agente, lendo o código'],['field','De um campo do card']],c.source||'agent')}</div>`+
    `<div class="crit-agent">${area('Régua da nota (vai para o prompt)','crit_guide',c.guide||'','O que é nota 1, 3 e 5 neste critério')}</div>`+
    `<div class="crit-field"><div class="form-grid">${field('Nome de referência do campo','crit_field',c.field||'','Ex.: Custom.Alcance')}${select('Escala','crit_scale',[['percent','Percentual, de 0 a 100'],['options','Lista de valores']],c.scale||'percent')}</div><div class="form-grid"><div class="crit-bands">${field('Limites das notas 1 a 4','crit_bands',(c.bands||[20,40,60,80]).join(', '),'20, 40, 60, 80')}</div><div class="crit-options">${field('Valores e notas','crit_options',Object.entries(c.options||{}).map(([k,n])=>k+'='+n).join(', '),'low=1, medium=3, high=5')}</div>${field('Valor quando o campo está vazio','crit_default',c.default||'','Ex.: 50')}</div></div>`+
    `<label class="checkbox-label"><input type="checkbox" name="crit_inverse" ${c.inverse?'checked':''}>Invertido: nota maior dá menos pontos (ex.: esforço)</label><div class="check-row-footer"><span></span><button type="button" class="btn text small" data-remove-criterion>Remover</button></div></div>`;
}
function syncCriterionRow(row){
  const byField=$('[name=crit_source]',row).value==='field',percent=$('[name=crit_scale]',row).value==='percent';
  $('.crit-agent',row).hidden=byField;$('.crit-field',row).hidden=!byField;$('.crit-bands',row).hidden=!percent;$('.crit-options',row).hidden=percent;
}
// intakeFields are the two options of decision 117 in the form of a product: the cards of a board
// that become demands by themselves, and the analysis that may refuse a request out of the reach
// of the platform.
function intakeFields(p){
  const a=p.auto_import||{};
  return '<div class="form-section"><h3>Importação automática de cards</h3></div><div class="form-hint">Só para produtos do Azure DevOps. Ligada, o controlador lê o quadro abaixo a cada 5 minutos com a credencial deste produto e cria uma demanda, já na fila, para cada card que ainda não é demanda: sem triagem e sem uma pessoa escolher. É para os quadros cujos cards são para fazer na hora, como o do suporte. O tipo do card diz o tipo da demanda: Bug vira correção, os outros viram melhoria. Um card que já foi demanda, mesmo cancelada, não volta sozinho (importe-o à mão em Nova demanda); um card que está na Triagem fica com a triagem.</div>'+
    `<label class="checkbox-label"><input type="checkbox" name="autoimp_enabled" ${a.enabled?'checked':''}>Criar sozinho as demandas dos cards do quadro abaixo</label>`+
    field('Endereço do quadro ou da consulta','autoimp_filter',a.filter||'','https://dev.azure.com/organizacao/Projeto/_boards/board/t/Time/Backlog%20items?System.State=New&Custom.produto=nome')+
    '<div class="form-hint">O endereço diz quais cards são deste produto e em que estado: num quadro que mistura produtos, acrescente o campo que diz o produto (como <code>&amp;Custom.produto=nome</code>) e o estado de onde os cards saem (<code>System.State=New</code>). Sem o estado, cards de todas as colunas viram demanda; sem o campo do produto, os cards dos outros produtos também. Card com o campo do produto vazio não é importado por ninguém.</div>'+
    field('Demandas por dia (limite)','autoimp_daily',a.daily_limit||20,'','number')+
    '<div class="form-hint">O que passar do limite espera no quadro pela próxima leitura. Cada demanda criada entra na fila e consome as contas dos agentes como qualquer outra.</div>'+
    (p.id&&a.enabled?'<div class="actions"><button type="button" class="btn small" id="autoimp-run">Ler o quadro agora</button><span class="small muted" id="autoimp-state" role="status"></span></div><div class="form-hint">A leitura usa o quadro já salvo. Salve antes de ler um quadro novo.</div>':'')+
    '<div class="form-section"><h3>Recusa na análise</h3></div><div class="form-hint">Ligada, a análise diz primeiro se o Praxis consegue desenvolver e testar o pedido. Quando o centro do pedido depende do que o ambiente da plataforma não tem (certificado digital, sistema externo que não responde daqui, periférico, aparelho, dado de produção) ou do que o produto declarou fora do alcance, a demanda é encerrada como “Recusada pelo Praxis”, com os motivos. O card de onde ela veio recebe a tag <code>Rejeitado_Praxis</code> e um comentário com os motivos, e vai para a coluna do momento “Recusada pelo Praxis” da movimentação do card, abaixo. Um critério isolado que não dá para provar aqui não recusa o pedido: segue pelo caminho da conferência humana. Uma pessoa pode reabrir a demanda recusada com uma orientação. O que este produto declara fora do alcance fica em <code>.praxis/alcance.md</code> no repositório.</div>'+
    `<label class="checkbox-label"><input type="checkbox" name="reach_refuse" ${p.reach?.refuse?'checked':''}>A análise pode recusar o pedido que está fora do alcance do Praxis</label>`;
}
// The two sections go every time: turned off and without a board, the server keeps none of them.
const intakeData=fd=>({auto_import:{enabled:fd.has('autoimp_enabled'),filter:String(fd.get('autoimp_filter')||'').trim(),daily_limit:Number(fd.get('autoimp_daily'))||0},reach:{refuse:fd.has('reach_refuse')}});
// autoImportText says a reading of the board of the automatic import in one line.
function autoImportText(s){
  if(!s||!s.at)return 'O quadro ainda não foi lido desde que o controlador subiu.';
  if(s.error)return `Leitura de ${date(s.at)}: ${s.error}`;
  const parts=[`${s.listed} card(s) no quadro${s.truncated?' (há mais do que o limite de uma leitura)':''}`,`${s.created} demanda(s) criada(s)`];
  if(s.waiting)parts.push(`${s.waiting} esperando o limite diário`);
  if(s.in_triage)parts.push(`${s.in_triage} na triagem`);
  return `Leitura de ${date(s.at)}: ${parts.join(', ')}.${s.problems?.length?' Não importados: '+s.problems.join('; ')+'.':''}`;
}
async function autoImportLine(id,out){
  try{const r=await request('/products/'+encodeURIComponent(id)+'/auto-import');if(out.isConnected&&!out.textContent)out.textContent=autoImportText(r.state)}catch(err){}
}
function triageFields(p){
  const t=p.triage||{};
  return '<div class="form-section"><h3>Triagem de cards</h3></div><div class="form-hint">Só para produtos do Azure DevOps. Com a triagem ligada, o controlador lê o quadro abaixo a cada 5 minutos com a credencial deste produto, e um agente com a função de análise lê o código, procura uma alternativa já implementada e propõe as notas. O score (0 a 100) só ordena: aprovar ou rejeitar é de quem tem a permissão de decidir demandas, na página Triagem. O que volta para o Azure DevOps depende da opção “Escrever no Azure DevOps”, abaixo. A régua em texto do produto (o que é impacto alto, o que conta como alternativa) fica em <code>.praxis/triagem.md</code> no repositório.</div>'+
    `<label class="checkbox-label"><input type="checkbox" name="triage_enabled" ${t.enabled?'checked':''}>Triar os cards do quadro deste produto</label>`+
    field('Endereço do quadro ou da consulta do produto','triage_filter',t.filter||'','https://dev.azure.com/organizacao/Projeto/_boards/board/t/Time/Backlog%20items?System.State=New')+
    '<div class="form-hint">Use o quadro do time ou da área deste produto: é o endereço que separa os cards de um produto dos de outro. Cada card pertence ao primeiro produto que o capturar.</div>'+
    field('Triagens por dia (limite)','triage_daily',t.daily_limit||30,'','number')+
    `<label class="checkbox-label"><input type="checkbox" name="triage_write" ${t.write?'checked':''}>Escrever no Azure DevOps: a decisão no card, a ordem do backlog pelo score e o refinamento aprovado</label>`+
    '<div class="form-hint">Desligada, a triagem só lê o quadro (modo sombra). Ligada: o card rejeitado ganha a tag <code>Rejeitado_Praxis</code> e um comentário com a justificativa; o aprovado, um comentário com o score, as notas e quem aprovou; o estado do card nunca muda. O card pontuado recebe no campo de ordem do backlog um valor que segue o score (maior score, mais acima no quadro); se alguém arrastar o card, o Praxis não mexe mais na ordem dele. Quando a proposta de uma demanda que veio de um card é aprovada, o card ganha a tag <code>Refinado_Praxis</code> e o refinamento: história do usuário, requisitos e produtos impactados ao fim da descrição, critérios de aceite ao fim do campo deles, num bloco "Refinamento (Praxis)" que nunca apaga o que as pessoas escreveram. O token do produto precisa da permissão Work Items (leitura e escrita). Uma escrita que falha não desfaz a decisão: fica pendente, com o erro visível na página Triagem, e é repetida. O vínculo do PR com o card não depende desta opção.</div>'+
    deepFields(t)+
    field('Campo de ordem do backlog (opcional)','triage_order_field',t.order_field||'','Vazio: o do processo do time do quadro, como Microsoft.VSTS.Common.BacklogPriority (Scrum) ou Microsoft.VSTS.Common.StackRank (Agile)')+
    '<div class="form-hint">Critérios: os pesos precisam somar 100. Nota do agente: de 1 a 5, com a régua que você escrever. Nota de campo: lida do card pelo nome de referência do campo; em percentual, os quatro limites dizem até onde vai cada nota de 1 a 4 (acima do último é 5); em lista, cada valor tem a sua nota. Card com o campo vazio usa o valor padrão. Ao salvar, os cards que aguardam decisão ganham o score dos critérios novos sem nova triagem (cada um registra de quanto para quanto); os já decididos e as demandas criadas mantêm o score com que foram decididos. Critério novo de nota do agente, ou com identificador trocado, põe esses cards de volta na fila da triagem (dentro do limite diário), porque o parecer não tem nota para ele; o card com triagem funda só é marcado, sem nova triagem.</div>'+
    `<div id="criteria">${(t.criteria?.length?t.criteria:defaultCriteria).map(criterionRow).join('')}</div><button type="button" id="add-criterion" class="btn small">${icon('plus')}Adicionar critério</button>`;
}
// The triage goes with the product only when it is on or has a board: without both it is not kept.
function triageData(fd,form){
  const enabled=fd.has('triage_enabled'),filter=String(fd.get('triage_filter')||'').trim();
  if(!enabled&&!filter)return null;
  const criteria=$$('.criterion-row',form).map(row=>{
    const v=n=>$(`[name=${n}]`,row).value.trim(),source=v('crit_source'),c={key:v('crit_key'),name:v('crit_name'),weight:Number(v('crit_weight')),source,inverse:$('[name=crit_inverse]',row).checked};
    if(source==='agent')c.guide=v('crit_guide');
    else{
      c.field=v('crit_field');c.scale=v('crit_scale');c.default=v('crit_default');
      if(c.scale==='percent')c.bands=v('crit_bands').split(',').map(x=>x.trim()).filter(Boolean).map(Number);
      else c.options=Object.fromEntries(v('crit_options').split(',').map(x=>x.split('=').map(y=>y.trim())).filter(x=>x[0]).map(([k,n])=>[k,Number(n)]));
    }
    return c});
  return {enabled,filter,daily_limit:Number(fd.get('triage_daily'))||0,write:fd.has('triage_write'),order_field:String(fd.get('triage_order_field')||'').trim(),criteria,deep:deepData(fd)};
}
function teamBoard(){
  const t=live.team;
  if(!t)return `<section class="panel"><div class="empty"><p>Carregando o time…</p></div></section>`;
  if(!t.agents.length)return `<section class="panel"><div class="empty"><div class="empty-icon">${icon('team')}</div><h3>Nenhum agente cadastrado.</h3><p>${can('agents.manage')?'Cadastre as contas em “Agentes” para montar o time.':'O administrador ainda não cadastrou as contas do time.'}</p></div></section>`;
  const n=s=>t.agents.filter(a=>a.state===s).length;
  const subs=t.agents.reduce((sum,a)=>sum+(a.state==='working'&&a.last?.subagents||0),0);
  return `<div class="team-summary"><span class="team-pill working"><i class="live-dot"></i>${n('working')+n('preparing')} trabalhando</span>${subs?`<span class="team-pill working">${subs} subagente(s) em execução</span>`:''}<span class="team-pill">${n('idle')} disponível(is)</span>${n('paused')?`<span class="team-pill paused">${n('paused')} sem cota</span>`:''}${n('quarantined')?`<span class="team-pill quarantined">${n('quarantined')} com credencial inválida</span>`:''}${n('disabled')?`<span class="team-pill">${n('disabled')} inativo(s)</span>`:''}${t.gates.length?`<span class="team-pill working">${t.gates.length} verificação(ões) rodando</span>`:''}</div>${teamAlerts(t)}<div class="team-grid">${t.agents.map(agentCard).join('')}</div>${teamResources(t)}${t.gates.length?`<h2 class="team-section">Verificações automáticas em execução</h2><div class="team-grid">${t.gates.map(gateCard).join('')}</div>`:''}<p class="team-foot">Atualização automática a cada 2 segundos. Esta tela só acompanha: nada nela altera as execuções.</p>`;
}
// Shared resources of the products: how many stages use each one and how many wait for it.
function teamResources(t){
  const rs=t.resources||[];if(!rs.length)return '';
  return `<h2 class="team-section">Bases compartilhadas</h2><div class="team-grid">${rs.map(r=>`<article class="team-card ${r.in_use>=r.capacity?'paused':'idle'}"><div class="team-top"><span class="team-avatar gate">${icon('gauge')}</span><div class="team-who"><strong>${esc(r.name)}</strong><span>${esc((r.products||[]).join(', '))}</span></div><span class="team-state">${esc(r.in_use)} de ${esc(r.capacity)} em uso</span></div><p class="team-rest">${r.waiting?esc(count(r.waiting,'demanda aguarda','demandas aguardam'))+' a base.':'Nenhuma demanda aguarda a base.'}</p></article>`).join('')}</div>`;
}
function bindTeam(){
  $$('[data-agent-reactivate]').forEach(b=>b.onclick=()=>reactivateAgent(b.dataset.agentReactivate));
  $$('[data-agent-quota]').forEach(b=>b.onclick=()=>checkQuota(b.dataset.agentQuota));
  $$('[data-agent-edit]').forEach(b=>b.onclick=()=>editAgentCredential(b.dataset.agentEdit));
  $$('[data-agent-focus]').forEach(b=>b.onclick=()=>focusAgent(b.dataset.agentFocus));
  $$('[data-run]').forEach(el=>{el.onclick=()=>openActivity(el.dataset.run);el.onkeydown=e=>{if(e.key==='Enter'||e.key===' '){e.preventDefault();openActivity(el.dataset.run)}}});
  $$('.gate-lines').forEach(p=>p.scrollTop=p.scrollHeight);
  tick();
}
function teamView(){
  live.teamHTML=teamBoard();
  $('#content').innerHTML=head('Equipe','Quem está trabalhando agora, em quê e há quanto tempo. Abra um agente para acompanhar cada ação.')+`<div id="team-board">${live.teamHTML}</div>`;
  bindTeam();
  if(!live.team)livePoll();
}
function drawTeam(){
  const board=$('#team-board');if(!board)return;
  const html=teamBoard();if(html===live.teamHTML)return;
  live.teamHTML=html;board.innerHTML=html;bindTeam();
}
// Resources: what the server and each running container use now. Read-only polling of /resources.
const gb=n=>(n/2**30).toLocaleString('pt-BR',{minimumFractionDigits:1,maximumFractionDigits:1})+' GB';
const size=n=>n>=2**30*0.1?gb(n):Math.round(n/2**20).toLocaleString('pt-BR')+' MB';
const pct=n=>(n||0).toLocaleString('pt-BR',{maximumFractionDigits:1})+'%';
const cores=n=>((n||0)/100).toLocaleString('pt-BR',{minimumFractionDigits:1,maximumFractionDigits:1});
const level=p=>p>=90?'high':p>=75?'warm':'';
function meter(label,percent,main,foot,plain){
  const l=plain?'':level(percent);
  return `<div class="stat res-stat"><div class="stat-top"><span>${label}</span>${l?`<span class="res-flag ${l}">${icon('info')}${l==='high'?'No limite':'Alto'}</span>`:''}</div><div class="stat-number">${main}</div><progress class="res-meter ${l}" max="100" value="${Math.min(100,Math.max(0,percent)).toFixed(1)}"></progress><div class="stat-foot">${foot}</div></div>`;
}
// One measure per chart, always on the same 0-100% scale. Each sample has its own hover target.
function trend(title,points,key){
  const W=560,H=120,L=34,R=8,T=8,B=20,w=W-L-R,h=H-T-B;
  if(points.length<2)return `<div class="res-chart"><h3>${title}</h3><p class="small muted">Ainda sem histórico: a primeira hora se forma com o controlador ligado.</p></div>`;
  const x=i=>L+w*i/(points.length-1),y=v=>T+h*(1-Math.min(100,Math.max(0,v))/100);
  const line=points.map((p,i)=>`${x(i).toFixed(1)},${y(p[key]).toFixed(1)}`).join(' ');
  const grid=[0,50,100].map(v=>`<line class="res-grid" x1="${L}" x2="${W-R}" y1="${y(v)}" y2="${y(v)}"/><text class="res-axis" x="${L-6}" y="${y(v)+4}" text-anchor="end">${v}%</text>`).join('');
  const step=w/(points.length-1);
  const hits=points.map((p,i)=>`<g class="res-hit"><rect x="${(x(i)-step/2).toFixed(1)}" y="${T}" width="${step.toFixed(1)}" height="${h}"/><circle cx="${x(i).toFixed(1)}" cy="${y(p[key]).toFixed(1)}" r="4"/><title>${new Date(p.at).toLocaleTimeString('pt-BR',{hour:'2-digit',minute:'2-digit'})} · ${pct(p[key])}</title></g>`).join('');
  const time=i=>new Date(points[i].at).toLocaleTimeString('pt-BR',{hour:'2-digit',minute:'2-digit'});
  return `<div class="res-chart"><h3>${title}<span>agora ${pct(points[points.length-1][key])}</span></h3><svg viewBox="0 0 ${W} ${H}" role="img" aria-label="${title}, de ${time(0)} a ${time(points.length-1)}">${grid}<polyline class="res-line" points="${line}"/>${hits}<text class="res-axis" x="${L}" y="${H-4}">${time(0)}</text><text class="res-axis" x="${W-R}" y="${H-4}" text-anchor="end">${time(points.length-1)}</text></svg></div>`;
}
const useNames={stage:'Etapa',gate:'Verificação',pool:'VM da demanda',environment:'Ambiente da demanda'};
function resourcesBoard(){
  const r=live.resources;
  if(!r)return `<section class="panel"><div class="empty"><div class="empty-icon">${icon('gauge')}</div><h3>Medindo o servidor…</h3></div></section>`;
  const note=r.note?`<p class="form-hint">${esc(r.note)}</p>`:'';
  const h=r.host||{},lim=r.limits||{};
  if(!h.mem_total)return note||`<section class="panel"><div class="empty"><h3>Sem medição disponível.</h3></div></section>`;
  const used=h.mem_total-h.mem_available,memP=100*used/h.mem_total,diskUsed=h.disk_total-h.disk_free,diskP=h.disk_total?100*diskUsed/h.disk_total:0;
  const tiles=`<div class="stats">`+
    meter('Processador',h.cpu_percent,pct(h.cpu_percent),`${h.cores} núcleos · carga ${h.load1.toLocaleString('pt-BR')} (1 min)`)+
    meter('Memória',memP,gb(used),`de ${gb(h.mem_total)} · ${gb(h.mem_available)} livres`)+
    (h.disk_total?meter('Disco dos dados',diskP,gb(diskUsed),`de ${gb(h.disk_total)} · ${gb(h.disk_free)} livres`):`<div class="stat res-stat"><div class="stat-top"><span>Disco dos dados</span></div><div class="stat-number">—</div><div class="stat-foot">Sem medição neste sistema</div></div>`)+
    meter('VMs de demanda',lim.max_vms?100*lim.vms/lim.max_vms:0,`${lim.vms||0} de ${lim.max_vms||0}`,`${lim.active||0} de ${lim.max_concurrent||0} demanda(s) em execução`,true)+`</div>`;
  const charts=`<section class="panel"><div class="panel-head"><h2>Última hora</h2><span class="pill">a cada 15 s</span></div><div class="panel-body res-charts">${trend('Processador',r.history||[],'cpu_percent')}${trend('Memória',r.history||[],'mem_percent')}</div></section>`;
  const empty=text=>`<div class="panel-body"><p class="small muted">${text}</p></div>`;
  const demands=`<section class="panel"><div class="panel-head"><h2>Consumo por demanda<span class="count">${r.demands.length}</span></h2></div>`+(r.demands.length?`<div class="table-wrap"><table><thead><tr><th>Demanda</th><th>Etapa</th><th class="num">Containers</th><th class="num">Núcleos em uso</th><th class="num">Memória</th><th class="num">Disco da VM</th></tr></thead><tbody>${r.demands.map(d=>`<tr><td><a class="demand-title" href="#/demands/${esc(d.id)}">${esc(d.title||d.id)}</a><div class="small muted">${esc(d.product||'')}</div></td><td>${esc(stageNames[d.stage]||d.stage||'')}</td><td class="num">${d.containers}</td><td class="num">${cores(d.cpu_percent)}</td><td class="num">${size(d.memory)}</td><td class="num">${d.disk?size(d.disk):'—'}</td></tr>`).join('')}</tbody></table></div>`:empty('Nenhuma demanda com container ou VM em execução agora.'))+`</section>`;
  const images=`<section class="panel"><div class="panel-head"><h2>Consumo por imagem<span class="count">${r.images.length}</span></h2></div>`+(r.images.length?`<div class="table-wrap"><table><thead><tr><th>Imagem</th><th class="num">Em uso</th><th class="num">Núcleos em uso</th><th class="num">Memória total</th><th class="num">Maior instância</th><th class="num">Disco das VMs</th><th class="num">Cabem mais</th></tr></thead><tbody>${r.images.map(i=>`<tr><td class="mono">${esc(i.image)}</td><td class="num">${i.containers}</td><td class="num">${cores(i.cpu_percent)}</td><td class="num">${size(i.memory)}</td><td class="num">${size(i.largest)}</td><td class="num">${i.disk?size(i.disk):'—'}</td><td class="num">${i.largest?`cerca de ${i.fits}`:'—'}</td></tr>`).join('')}</tbody></table></div><p class="team-foot res-foot">“Cabem mais” é uma estimativa pela memória livre, reservando 2 GB para o servidor, com base na instância que mais usa agora. Uma VM recém-ligada ainda cresce até a memória da imagem.</p>`:empty('Nenhuma imagem em uso por demandas agora.'))+`</section>`;
  const kinds={demand:'Demanda',controller:'Controlador',other:'Fora do Praxis'};
  const containers=`<section class="panel"><div class="panel-head"><h2>Containers em execução<span class="count">${r.containers.length}</span></h2></div>`+(r.containers.length?`<div class="table-wrap"><table><thead><tr><th>Container</th><th>Origem</th><th>O que executa</th><th class="num">Núcleos em uso</th><th class="num">Memória</th><th class="num">Disco da VM</th><th>Ligado há</th></tr></thead><tbody>${r.containers.map(c=>`<tr><td class="mono">${esc(c.name)}<div class="small muted">${esc(c.runs&&c.runs!==c.image?c.runs+' · '+c.image:c.image)}</div></td><td><span class="tag ${c.kind==='other'?'approval':'perm'}">${kinds[c.kind]||esc(c.kind)}</span></td><td>${c.kind==='demand'?`${esc(useNames[c.use]||'')}${c.what?': '+esc(c.use==='stage'||c.use==='pool'?stageNames[c.what]||c.what:c.what):''}<div class="small muted">${c.demand_id?`<a href="#/demands/${esc(c.demand_id)}">${esc(c.demand||c.demand_id)}</a>`:''}</div>`:'—'}</td><td class="num">${cores(c.cpu_percent)}</td><td class="num">${size(c.memory)}</td><td class="num">${c.disk?size(c.disk):'—'}</td><td class="nowrap"><span data-since="${esc(c.since)}"></span></td></tr>`).join('')}</tbody></table></div><p class="team-foot res-foot">Containers “Fora do Praxis” usam o mesmo servidor e contam na memória e no processador, como instâncias abertas para preparar imagens.</p>`:empty('Nenhum container em execução.'))+`</section>`;
  const waiting=(r.waiting||[]).length?`<section class="panel"><div class="panel-head"><h2>Aguardando recursos do servidor<span class="count">${r.waiting.length}</span></h2></div><div class="table-wrap"><table><thead><tr><th>Demanda</th><th>O que falta</th></tr></thead><tbody>${r.waiting.map(w=>`<tr><td><a class="demand-title" href="#/demands/${esc(w.id)}">${esc(w.title||w.id)}</a></td><td>${esc(w.reason)}</td></tr>`).join('')}</tbody></table></div><p class="team-foot res-foot">Antes de ligar cada VM, o servidor confere se sobram memória, processador e disco além da reserva. Estas demandas seguem sozinhas quando houver folga.</p></section>`:'';
  return note+tiles+waiting+charts+demands+images+containers;
}
// Execution limits (GET/PUT /settings): changed here, in force at once, without restarting.
async function drawSettings(){
  const box=$('#resources-settings');if(!box||!can('settings.manage'))return;
  let s;try{s=await request('/settings')}catch{return}
  if(!$('#resources-settings'))return;
  box.innerHTML=`<section class="panel"><div class="panel-head"><h2>Limites de execução</h2></div><form class="panel-body" id="settings-form"><div class="form-grid">`+
    field('Demandas ao mesmo tempo','max_concurrent',s.max_concurrent,'','number')+field('VMs Windows ao mesmo tempo','max_vms',s.max_vms,'','number')+field('Reserva do servidor (%)','reserve_percent',s.reserve_percent,'','number')+field('Parada antiga a partir de (dias)','stale_days',s.stale_days,'','number')+field('Fuso horário','timezone',s.timezone||'America/Sao_Paulo','America/Sao_Paulo')+
    // The sessions per role and the bench of each demand (decisions 89 and 90).
    select('Sessões por papel e bancada','role_sessions',[['on','Ligadas'],['off','Desligadas']],s.role_sessions==='off'?'off':'on')+field('Teto de entradas da conversa','session_max_entries',s.session_max_entries||8,'8','number')+field('Teto de tamanho da conversa (MB)','session_max_mb',s.session_max_mb||64,'64','number')+field('Espera pela conta do papel (minutos)','role_account_wait_minutes',s.role_account_wait_minutes||15,'15','number')+field('Teto de disco da bancada por demanda (GB)','bench_max_gb',s.bench_max_gb||20,'20','number')+field('Bancada sem uso removida após (dias)','bench_idle_days',s.bench_idle_days||7,'7','number')+
    // The rule of what returns a demand to development (decision 92).
    select('Regra do que devolve a demanda','convergence',[['on','Ligada'],['off','Desligada']],s.convergence==='off'?'off':'on')+
    // The official checks once per commit (decision 93).
    select('Verificações oficiais uma vez por commit','commit_checks',[['on','Ligadas'],['off','Desligadas']],s.commit_checks==='off'?'off':'on')+
    // The evidence book (decision 94).
    select('Livro de evidências','evidence_book',[['on','Ligado'],['off','Desligado']],s.evidence_book==='off'?'off':'on')+
    // A problem older than the demand found after the analysis, treated without a person (decision 95).
    select('Problema anterior tratado separadamente','preexisting_separate',[['on','Ligado'],['off','Desligado']],s.preexisting_separate==='off'?'off':'on')+
    // The cost ceiling of a demand (decision 97) and the arbitration of a finding (decision 98).
    select('Teto de custo por demanda','cost_ceiling',[['on','Ligado'],['off','Desligado']],s.cost_ceiling==='off'?'off':'on')+
    select('Contrato da análise (uma parada só na análise)','analysis_contract',[['on','Ligado'],['off','Desligado']],s.analysis_contract==='off'?'off':'on')+
    select('Arbitragem de achado','arbitration',[['on','Ligado'],['off','Desligado']],s.arbitration==='off'?'off':'on')+
    // The re-entry of a stage after a failure of the platform (decision 100).
    select('Nova tentativa automática depois de falha do Praxis','auto_retry',[['on','Ligada'],['off','Desligada']],s.auto_retry==='off'?'off':'on')+
    // The environment of data of each demand (decision 101).
    select('Ambiente por demanda','demand_environments',[['on','Ligado'],['off','Desligado']],s.demand_environments==='off'?'off':'on')+field('Teto de disco dos ambientes (GB)','environment_max_gb',s.environment_max_gb||120,'120','number')+field('Ambiente de demanda encerrada removido após (horas)','environment_keep_hours',s.environment_keep_hours||72,'72','number')+field('Ambiente de demanda parada removido após (dias)','environment_idle_days',s.environment_idle_days||3,'3','number')+
    `</div><p class="form-hint">Valem na hora, sem reiniciar: o que está em execução não é interrompido e a fila passa a seguir os novos limites. Cada produto ainda tem o próprio limite de demandas simultâneas. Antes de ligar cada VM, o servidor confere se, com ela, memória, processador e disco continuam com a reserva livre; sem folga, a demanda espera na fila. Uma demanda falha ou em espera sem atividade a partir dos dias de parada antiga ganha a marca de tempo em destaque e entra no resumo diário enviado pelo webhook do produto; nada é cancelado sozinho. As horas dos avisos e das esperas (por exemplo, até quando uma conta está sem cota) e a hora do resumo diário usam o fuso horário, um nome como America/Sao_Paulo ou America/Manaus.</p><p class="form-hint">Com as sessões por papel ligadas, cada papel da demanda (desenvolvimento, testes, homologação) fica com a mesma conta e retoma a própria conversa a cada volta, e num container guarda o workspace e o cache entre as entradas. Passado o teto de entradas ou de tamanho, a conversa recomeça com notas de passagem. Se a conta do papel estiver ocupada ou sem cota por pouco tempo, a etapa espera por ela até o limite e depois segue noutra conta. A bancada é apagada quando a demanda termina, após os dias sem uso ou ao passar do teto de disco. Desligadas, cada etapa começa do zero, como antes.</p><p class="form-hint">Com a regra do que devolve a demanda ligada, um achado de testes ou de homologação só devolve a demanda ao desenvolvimento quando viola um critério de aceite da demanda, é regressão causada por ela no uso conhecido do produto ou risco de segurança numa linha que ela acrescentou, com a reprodução na própria entrada; o controlador confere a base. O resto vira observação: fica registrado, aparece no painel e no PR/MR e não devolve a demanda. Desligada, qualquer defeito apontado devolve a demanda, como antes.</p><p class="form-hint">Com as verificações oficiais uma vez por commit ligadas, o controlador roda as verificações do produto logo depois da entrega do desenvolvimento: uma falha do código volta ao desenvolvimento com o que falhou, sem passar pelos testes. Testes e homologação recebem o resultado e não o repetem; no fim dos testes as verificações rodam de novo só se o testador mudou arquivos. Uma falha só vale como resultado do commit com a conferência do ambiente do produto aprovada depois dela. Desligadas, as verificações rodam só no fim dos testes, como antes.</p><p class="form-hint">Com o problema anterior tratado separadamente ligado, um problema anterior à demanda que o desenvolvimento, os testes ou a homologação acham fora das verificações oficiais não para a demanda: o controlador confere a reprodução sem a demanda, abre um card de acompanhamento em espera no mesmo produto (ou cita o que já está aberto para o mesmo problema), deixa com ressalva o critério que ele impede de provar e escreve cada decisão no painel e no PR/MR, que sai em rascunho quando há ressalva. A falha de uma verificação oficial continua parando para uma pessoa decidir. Desligado, todo problema anterior para a demanda, como antes.</p><p class="form-hint">Com a nova tentativa automática ligada, uma etapa que cai por falha da plataforma com causa conhecida (harness interrompido, container ou VM que não iniciou, VM travada, verificação oficial interrompida) volta sozinha para a fila, do mesmo commit e sem contar ciclo, até 3 vezes por causa na mesma etapa e ciclo, depois de esperar 2, 10 e 30 minutos sem ocupar vaga nem VM; o tempo esgotado volta uma vez, na hora, de onde parou, e na segunda vez para como teto de custo. Esgotadas, a demanda para como falha do Praxis, para quem administra (aviso pelo webhook da instalação e nas novidades), com o que foi tentado; quando a causa é o ambiente do produto ou o container, o Praxis a confere sozinho e retoma a demanda quando ela passa. Erro sem causa conhecida para como antes. Desligada, tudo como antes.</p><p class="form-hint">Com o ambiente por demanda ligado, cada demanda de um produto que cadastrou o ambiente recebe um serviço de dados só dela, criado da referência do produto na primeira etapa (uma cópia de cada vez) e mantido entre etapas e ciclos; as etapas e as verificações oficiais o alcançam por uma rede só da demanda. O serviço para quando a demanda sai da fila e é removido depois das horas do fim da demanda ou dos dias parado; se a demanda voltar, um novo é criado da referência, com aviso no histórico. Uma demanda cuja cópia passaria do teto de disco espera na fila, sem conta sorteada, enquanto os ambientes de demandas encerradas e depois os parados há mais tempo são removidos. Referência ausente ou incompleta para a demanda como falha do Praxis, para quem administra, dizendo o que falta. Desligado, ou sem cadastro no produto, tudo como antes.</p><button class="btn primary" type="submit">Salvar limites</button></form></section>`;
  $('#settings-form').addEventListener('submit',async e=>{
    e.preventDefault();
    const data=Object.fromEntries(new FormData(e.target));
    for(const k of Object.keys(data))if(k!=='timezone'&&k!=='role_sessions'&&k!=='convergence'&&k!=='commit_checks'&&k!=='evidence_book'&&k!=='preexisting_separate'&&k!=='cost_ceiling'&&k!=='arbitration'&&k!=='analysis_contract'&&k!=='auto_retry'&&k!=='demand_environments')data[k]=Number(data[k]);
    try{await send('/settings',data,'PUT');toast('Limites salvos. Já estão valendo.');live.resourcesAt=0;drawSettings();}catch(err){toast(err.message)}
  });
}
function resourcesView(){
  live.resourcesHTML=resourcesBoard();
  $('#content').innerHTML=head('Recursos','O que o servidor e cada demanda estão usando agora. Atualização automática a cada 5 segundos.')+`<div id="resources-board">${live.resourcesHTML}</div><div id="resources-envs"></div><div id="resources-settings"></div>`;
  live.resourcesAt=0;livePoll();drawSettings();drawEnvironments();
}
// Fluxo (decision 88): the flow metrics of two periods side by side (GET /metrics/flow), to compare
// before and after a publication. Read-only; the periods and the product stay in the address
// (#/fluxo?a=AAAA-MM-DD..AAAA-MM-DD&b=...&produto=ID). Tables, no chart.
const flowStages=['analysis','development','testing','review'];
// The classes of decision 100, for the detail of a demand and for the page Fluxo.
const recoveryNames={harness:'harness interrompido (container, rede ou provedor)',container:'container ou VM que não iniciou',vm:'VM travada ou perdida',checks:'verificação oficial interrompida pela infraestrutura',timeout:'tempo da etapa esgotado',check_timeout:'tempo de uma verificação oficial esgotado',environment:'ambiente de teste do produto fora do ar',environment_config:'ambiente da demanda sem configuração completa'};
let flowAsked=0,flowShown='';
const flowNum=n=>(n||0).toLocaleString('pt-BR');
const flowHours=v=>v==null?'—':v.toLocaleString('pt-BR',{maximumFractionDigits:1})+' h';
const flowRate=v=>v==null?'—':Math.round(v*100)+'%';
// Why a role started a new conversation, and how the workspace of a run came (core/bench.go).
const sessionReasonNames={first:'primeira entrada do papel',account:'conta trocada',harness:'harness trocado',ceiling_entries:'teto de entradas da conversa',ceiling_size:'teto de tamanho da conversa',lost:'conversa anterior não pôde ser retomada',removed:'bancada recomeçada',off:'sessões por papel desligadas'};
const benchReasonNames={restored:'workspace da entrada anterior do papel',vm_kept:'a VM da demanda já tinha o workspace',vm_new:'VM nova para a demanda',vm_restored:'VM nova com a bancada da demanda restaurada',first:'primeira entrada do papel',interrupted:'a entrada anterior foi interrompida',trimmed:'bancada acima do teto de disco',discarded:'o workspace anterior não pôde ser guardado'};
const flowDate=s=>s.split('-').reverse().join('/');
function flowPeriods(){
  const q=new URLSearchParams(location.hash.split('?')[1]||'');
  const day=n=>{const d=new Date();d.setDate(d.getDate()-n);return d.toLocaleDateString('sv-SE');};
  const per=(v,from,to)=>{const m=/^(\d{4}-\d\d-\d\d)\.\.(\d{4}-\d\d-\d\d)$/.exec(v||'');return m?{from:m[1],to:m[2]}:{from:day(from),to:day(to)};};
  return {a:per(q.get('a'),13,7),b:per(q.get('b'),6,0),product:q.get('produto')||''};
}
// One table: a row per measure, a column per period.
function flowTable(title,note,rows,a,b){
  return `<section class="panel"><div class="panel-head"><div><h2>${title}</h2>${note?`<p class="small muted">${note}</p>`:''}</div></div><div class="table-wrap"><table><thead><tr><th></th><th class="num">Período A · ${esc(flowDate(a.from))} a ${esc(flowDate(a.to))}</th><th class="num">Período B · ${esc(flowDate(b.from))} a ${esc(flowDate(b.to))}</th></tr></thead><tbody>`+
    rows.map(([label,cell])=>`<tr><td>${label}</td><td class="num">${cell(a)}</td><td class="num">${cell(b)}</td></tr>`).join('')+`</tbody></table></div></section>`;
}
function flowTables(a,b){
  const t=m=>m.total,functional=f=>`${flowNum(f.functional)} de ${flowNum(f.considered)} (${flowRate(f.functional_rate)})`;
  const summary=[
    ['Rodadas de etapa iniciadas',m=>flowNum(t(m).started)+(t(m).running?` (${flowNum(t(m).running)} em curso)`:'')],
    ['Rodadas terminadas',m=>flowNum(t(m).finished)],
    ['Rodadas com resultado funcional, sem contar etapas que não começaram por ambiente fora',m=>functional(t(m))],
    ['Horas de rodada (do início ao fim de cada rodada)',m=>flowHours(t(m).hours)],
    ['Demandas com execução',m=>flowNum(m.demands.with_runs)],
    ['Demandas que chegaram a PR',m=>flowNum(m.demands.with_pr)+(m.demands.pr_without_event?` (${flowNum(m.demands.pr_without_event)} sem o registro do PR)`:'')],
    ['Horas de rodada do período por PR',m=>flowHours(m.demands.hours_per_pr)],
    ['Horas de toda a vida das demandas por PR',m=>flowHours(m.demands.hours_per_pr_demand)],
    ['Da criação da demanda ao PR: mediana · máximo',m=>flowHours(m.demands.lead_hours_median)+' · '+flowHours(m.demands.lead_hours_max)],
    ['Paradas esperando uma pessoa',m=>flowNum(m.stops.count)+(m.stops.open?` (${flowNum(m.stops.open)} ainda abertas)`:'')],
    ['Espera por uma pessoa: mediana · máximo',m=>flowHours(m.stops.median_hours)+' · '+flowHours(m.stops.max_hours)]];
  const stages=flowStages.map(s=>[esc(stageNames[s]),m=>{const f=m.stages[s];return `${functional(f)} · ${flowHours(f.hours)}`;}]);
  const classes=(a.classes||[]).map(c=>[esc(c.label)+(c.key==='environment'?' <span class="small muted">(fora da taxa)</span>':''),m=>{const l=m.total.lost[c.key]||{};return `${flowNum(l.runs)} · ${flowHours(l.hours)}`;}]);
  const saved=[
    ['Parecer recusado e corrigido na sessão do agente (decisão 84)',m=>`${flowNum(t(m).saved.repair_corrected)} de ${flowNum(t(m).saved.repair_tried)} tentadas`],
    ['Entrega parcial aceita quando o tempo acabou (decisão 85)',m=>`${flowNum(t(m).saved.partial_delivered)} de ${flowNum(t(m).saved.partial_tried)} tentadas`],
    ['Entrega parcial registrada sem nada a decidir',m=>flowNum(t(m).saved.partial_kept)],
    ['Entrega parcial sem parecer',m=>flowNum(t(m).saved.partial_failed)]];
  const kinds=[...new Set([...Object.keys(a.stops.by_kind||{}),...Object.keys(b.stops.by_kind||{})])].sort();
  const stops=kinds.map(k=>[esc(eventTitles[k]||k),m=>{const x=m.stops.by_kind?.[k];return x?`${flowNum(x.count)}${x.open?` (${flowNum(x.open)} abertas)`:''} · ${flowHours(x.median_hours)}`:'0';}]);
  const passes=flowStages.map(s=>[esc(stageNames[s]),m=>{const p=m.passes[s]||{};return p.demands?`média ${p.mean.toLocaleString('pt-BR',{maximumFractionDigits:1})} · máximo ${flowNum(p.max)} · ${flowNum(p.demands)} demanda(s)`:'—';}]);
  // The sessions per role and the bench (decisions 89 and 90): resumed against new, and the runs
  // before the record, which show as "sem registro", never as zero.
  const one=v=>v==null?'—':v.toLocaleString('pt-BR',{maximumFractionDigits:2});
  const sess=(k,f)=>m=>{const x=m.sessions?.[k];return x&&x.finished?f(x):'sem registro';};
  const sessDem=k=>m=>{const x=m.sessions?.demands?.[k];return x&&x.with_pr?`${one(x.entries_per_stage)} · ${flowNum(x.with_pr)} demanda(s)`:'sem registro';};
  const sessions=[
    ['Rodadas que retomaram a conversa do papel',sess('resumed',x=>flowNum(x.finished))],
    ['Rodadas que começaram conversa nova, por motivo',m=>{const x=m.sessions?.new;if(!x?.finished)return 'sem registro';const r=Object.entries(m.sessions.new_reasons||{}).map(([k,n])=>`${sessionReasonNames[k]||esc(k)}: ${flowNum(n)}`).join('; ');return flowNum(x.finished)+(r?` (${r})`:'');}],
    ['Rodadas sem registro de sessão (antes da fase ou desligadas)',m=>flowNum(m.sessions?.unrecorded?.finished||0)],
    ['Resultado funcional: retomada · nova · sem registro',m=>['resumed','new','unrecorded'].map(k=>m.sessions?.[k]?.finished?flowRate(m.sessions[k].functional_rate):'sem registro').join(' · ')],
    ['Tempo do agente, mediana em minutos: retomada · nova · sem registro',m=>['resumed','new','unrecorded'].map(k=>m.sessions?.[k]?.finished?one(m.sessions[k].agent_minutes_median):'sem registro').join(' · ')],
    ['Achados novos por entrada de testes e de homologação: retomada · nova · sem registro',m=>['resumed','new','unrecorded'].map(k=>m.sessions?.[k]?.check_entries?`${one(m.sessions[k].new_findings_per_entry)} (${flowNum(m.sessions[k].check_entries)} entradas)`:'sem registro').join(' · ')],
    ['Entradas por etapa até o PR, demandas com retomada',sessDem('resumed')],
    ['Entradas por etapa até o PR, demandas só com conversas novas',sessDem('new')],
    ['Entradas por etapa até o PR, demandas sem registro',sessDem('unrecorded')],
    ['Bancada quente · fria (rodadas)',m=>{const x=m.sessions;return x&&(x.warm.runs||x.cold.runs)?`${flowNum(x.warm.runs)} · ${flowNum(x.cold.runs)}`:'sem registro';}],
    ['Preparação, mediana em segundos: quente · fria',m=>{const x=m.sessions;return x&&(x.warm.runs||x.cold.runs)?`${one(x.warm.preparation_seconds_median)} · ${one(x.cold.preparation_seconds_median)}`:'sem registro';}],
    ['Bancada por motivo: rodadas (preparação, mediana em segundos)',m=>{const r=Object.entries(m.sessions?.by_reason||{}).map(([k,b])=>`${benchReasonNames[k]||esc(k)}: ${flowNum(b.runs)} (${one(b.preparation_seconds_median)})`).join('; ');return r||'sem registro';}]];
  // The rule of what returns a demand (decision 92): the entries it judged against the ones before it.
  const conv=(f,rec)=>m=>{const x=m.convergence?.[rec?'recorded':'unrecorded'];return x&&x.entries?f(x):'sem registro';};
  const both=f=>m=>[conv(f,true)(m),conv(f,false)(m)].join(' · ');
  const demotedNames={no_basis:'sem base',not_reproduced:'sem reprodução',outside_usage:'fora do uso conhecido'},basisNames={criterion:'critério',regression:'regressão',security:'segurança'};
  const convergence=[
    ['Entradas de testes e de homologação: com a regra · sem registro',both(x=>flowNum(x.entries))],
    ['Devolveram a demanda, por entrada: com a regra · sem registro',both(x=>`${one(x.returned_per_entry)} (${flowNum(x.returned)})`)],
    ['Defeitos novos por entrada: com a regra · sem registro',both(x=>`${one(x.new_defects_per_entry)} (${flowNum(x.new_defects)})`)],
    ['Achados que devolvem a demanda, por entrada e por base',conv(x=>`${one(x.blocking_per_entry)} (${Object.entries(x.blocking_by_basis||{}).map(([k,n])=>`${basisNames[k]||esc(k)}: ${flowNum(n)}`).join('; ')||'nenhum'})`,true)],
    ['Observações declaradas pelas etapas, por entrada',conv(x=>`${one(x.observations_per_entry)} (${flowNum(x.observations)})`,true)],
    ['Defeitos registrados como observação pelo controlador, por motivo',conv(x=>Object.entries(x.demoted||{}).map(([k,n])=>`${demotedNames[k]||esc(k)}: ${flowNum(n)}`).join('; ')||'nenhum',true)],
    ['Observações reabertas como defeito',conv(x=>flowNum(x.reopened),true)],
    ['Entradas perdidas pela regra (parecer recusado depois das correções)',conv(x=>flowNum(x.refused),true)],
    ['Tempo do agente, mediana em minutos, testes · homologação: com a regra',conv(x=>`${one(x.agent_minutes_median?.testing)} · ${one(x.agent_minutes_median?.review)}`,true)],
    ['Tempo do agente, mediana em minutos, testes · homologação: sem registro',conv(x=>`${one(x.agent_minutes_median?.testing)} · ${one(x.agent_minutes_median?.review)}`,false)]];
  // The official checks once per commit (decision 93): executed against reused, by trigger.
  const cc=(f,rec)=>m=>{const x=m.commit_checks?.[rec?'recorded':'unrecorded'];return x&&x.rounds?f(x):'sem registro';};
  const byTrigger=o=>['development','testing_start','testing_end'].filter(k=>o?.[k]).map(k=>`${triggerNames[k]}: ${typeof o[k]==='number'&&!Number.isInteger(o[k])?one(o[k]):flowNum(o[k])}`).join('; ')||'nenhuma';
  const commitChecks=[
    ['Rodadas executadas, por gatilho: com o registro',cc(x=>byTrigger(x.executed),true)],
    ['Rodadas reaproveitadas do resultado do commit',cc(x=>byTrigger(x.reused),true)],
    ['Horas de verificação executadas, por gatilho',cc(x=>byTrigger(x.executed_hours),true)],
    ['Horas poupadas pelas rodadas reaproveitadas',cc(x=>one(x.saved_hours),true)],
    ['Devoluções ao desenvolvimento sem testador (das quais no começo dos testes)',cc(x=>`${flowNum(x.returned_without_tester)} (${flowNum(x.checks_only)})`,true)],
    ['Rodadas que não viraram resultado: interrompidas · ambiente',cc(x=>`${flowNum(x.operational)} · ${flowNum(x.environment)}`,true)],
    ['Rodadas de testes sem registro: executadas (horas) · reuso hermético',cc(x=>`${flowNum(x.executed?.testing_end||0)} (${one(x.executed_hours?.testing_end||0)}) · ${flowNum(x.reused?.testing_end||0)}`,false)]];
  // The evidence book (decision 94): proofs created, cited and fallen per entry, by stage.
  const eb=(f,rec)=>m=>{const x=m.evidence_book?.[rec?'recorded':'unrecorded'];return x&&Object.values(x.entries||{}).some(n=>n>0)?f(x):'sem registro';};
  const byStage=o=>['development','testing','review'].filter(k=>o?.[k]!=null).map(k=>`${stageNames[k]}: ${typeof o[k]==='number'&&!Number.isInteger(o[k])?one(o[k]):flowNum(o[k])}`).join('; ')||'nenhuma';
  const book=[
    ['Entradas com o livro, por etapa',eb(x=>byStage(x.entries),true)],
    ['Provas criadas (executadas) por entrada',eb(x=>byStage(x.created_per_entry),true)],
    ['Provas citadas do livro (sem refazer) por entrada',eb(x=>byStage(x.cited_per_entry),true)],
    ['Critérios cobertos pela verificação oficial do commit',eb(x=>byStage(x.gates),true)],
    ['Provas que caíram no começo da entrada, por motivo',eb(x=>Object.entries(x.fell_by||{}).map(([k,n])=>`${esc(fellNames[k]||k)}: ${flowNum(n)}`).join('; ')||'nenhuma',true)],
    ['Provas contestadas por achado que devolve a demanda',eb(x=>flowNum(x.contested),true)],
    ['Critérios sem prova ao fim da homologação aprovada (no PR)',eb(x=>`${flowNum(x.uncovered)} em ${flowNum(x.published)} homologação(ões)`,true)],
    ['Tempo do agente, mediana em minutos, testes · homologação: com o livro',eb(x=>`${one(x.agent_minutes_median?.testing)} · ${one(x.agent_minutes_median?.review)}`,true)],
    ['Tempo do agente, mediana em minutos, testes · homologação: sem registro',eb(x=>`${one(x.agent_minutes_median?.testing)} · ${one(x.agent_minutes_median?.review)}`,false)]];
  // Decision 95: the stops after the analysis by cause, and what was decided without a person.
  const causeNames={scope:'Mudança de escopo',access:'Falta de acesso',cost:'Teto de custo',platform:'Falha do Praxis',other:'Outra (a eliminar)'};
  const au=m=>m.autonomy||{};
  const auEntries=(rec,f)=>m=>{const x=au(m)[rec?'recorded':'unrecorded'];return x&&x.entries?f(x):'sem registro';};
  const autonomy=[
    ['Paradas depois da análise',m=>{const x=au(m).after||{};return `${flowNum(x.count)}${x.open?` (${flowNum(x.open)} abertas)`:''} · ${flowHours(x.median_hours)}`;}],
    ...['scope','access','cost','platform','other'].map(k=>[esc(causeNames[k]),m=>{const x=au(m).after?.by_kind?.[k];return x?`${flowNum(x.count)}${x.open?` (${flowNum(x.open)} abertas)`:''} · ${flowHours(x.median_hours)}`:'0';}]),
    ['Decisões tomadas sem uma pessoa, por tipo',m=>Object.entries(au(m).decisions||{}).map(([k,n])=>`${esc(autoKindNames[k]||k)}: ${flowNum(n)}`).join('; ')||'nenhuma'],
    ['Cards de acompanhamento abertos · citados',m=>`${flowNum(au(m).cards)} · ${flowNum(au(m).cited)}`],
    ['Critérios com ressalva · pendentes de conferência',m=>`${flowNum(au(m).reserved)} · ${flowNum(au(m).pending)}`],
    ['Entradas de testes e homologação que pararam por problema anterior: com a regra',auEntries(true,x=>`${flowNum(x.blocked)} de ${flowNum(x.entries)} (${flowNum(x.not_stopped)} seguiram corrigidas na sessão)`)],
    ['Entradas de testes e homologação que pararam por problema anterior: sem registro',auEntries(false,x=>`${flowNum(x.blocked)} de ${flowNum(x.entries)}`)],
    ['Verificações oficiais que falharam comparadas com a base (decisão 96): comparações · rodadas na base · reaproveitadas · horas na base',m=>{const x=au(m).baseline||{};return `${flowNum(x.rounds)} · ${flowNum(x.executed)} · ${flowNum(x.reused)} · ${flowHours(x.hours)}`;}],
    ['Verificações que deixaram de devolver a demanda: por casos · inteiras, com ressalva · casos cobertos · ainda devolveram · base indisponível',m=>{const x=au(m).baseline||{};return `${flowNum(x.covered)} · ${flowNum(x.whole)} · ${flowNum(x.cases)} · ${flowNum(x.not_covered)} · ${flowNum(x.unavailable)}`;}]];
  // Decisions 97 and 98: the stops at the cost ceiling and the arbitrations of findings.
  const co=m=>m.cost||{};
  const cost=[
    ['Paradas no teto de custo',m=>{const x=co(m).stops||{};return `${flowNum(x.count)}${x.open?` (${flowNum(x.open)} abertas)`:''} · ${flowHours(x.median_hours)}`;}],
    ['Tetos ampliados por uma pessoa',m=>flowNum(co(m).extensions)],
    ['Arbitragens: manteve · derrubou · falhou · sem conta',m=>{const x=co(m).arbitrations||{};return `${flowNum(x.upheld)} · ${flowNum(x.overturned)} · ${flowNum(x.failed)} · ${flowNum(x.no_account)}`;}],
    ['Arbitragens por gatilho: terceira devolução · impasse',m=>{const x=co(m).triggers||{};return `${flowNum(x.repeated)} · ${flowNum(x.impasse)}`;}],
    ['Horas dos árbitros',m=>flowHours(co(m).arbiter_hours)]];
  // Decision 100: the re-entries after a failure of the platform.
  const rc=m=>m.recovery||{};
  const recovery=[
    ['Novas tentativas automáticas · passaram · esgotadas (falha do Praxis) · tempo esgotado de novo (custo)',m=>{const x=rc(m);return `${flowNum(x.tried)} · ${flowNum(x.resolved)} · ${flowNum(x.exhausted)} · ${flowNum(x.cost)}`;}],
    ...['harness','container','vm','checks','timeout','check_timeout','environment','environment_config'].map(k=>[esc(recoveryNames[k]),m=>{const x=rc(m).by_class?.[k];return x?`${flowNum(x.tried)} · ${flowNum(x.resolved)} · ${flowNum(x.exhausted)} · ${flowNum(x.cost)}`:'0';}]),
    ['Horas da primeira falha ao fim das tentativas: total · mediana',m=>`${flowHours(rc(m).hours)} · ${flowHours(rc(m).median_hours)}`],
    ['Paradas por falha do Praxis',m=>{const x=rc(m).stops||{};return `${flowNum(x.count)}${x.open?` (${flowNum(x.open)} abertas)`:''} · ${flowHours(x.median_hours)}`;}],
    ['Demandas que voltaram sozinhas quando a causa passou',m=>flowNum(rc(m).resumed)],
    ['Erros sem classe conhecida (pararam como antes)',m=>{const x=rc(m);return flowNum(x.unclassified)+((x.texts||[]).length?`<div class="small muted">${x.texts.map(t=>`${esc(t.count)}× ${esc(t.text)}`).join('<br>')}</div>`:'');}]];
  // Decision 99: the contract of the analysis.
  const ct=m=>m.contract||{};
  const contract=[
    ['Demandas com contrato · com perguntas',m=>`${flowNum(ct(m).demands)} · ${flowNum(ct(m).with_questions)}`],
    ['Perguntas · por demanda',m=>{const x=ct(m);return `${flowNum(x.questions)} · ${x.demands?(x.questions/x.demands).toFixed(1).replace('.',','):'—'}`;}],
    ['Respostas: mantiveram a recomendada · trocaram · sem resposta',m=>{const x=ct(m);return `${flowNum(x.kept)} · ${flowNum(x.changed)} · ${flowNum(x.pending)}`;}],
    ['Perguntas que saíram marcadas (a correção não resolveu)',m=>flowNum(ct(m).marked)],
    ['Paradas até o contrato respondido: por demanda (meta 1) · máximo',m=>{const x=ct(m);return `${x.analysis_stops_per_demand==null?'—':String(x.analysis_stops_per_demand.toFixed(2)).replace('.',',')} · ${flowNum(x.analysis_stops_max)}`;}],
    ['Assumido depois da análise: premissas · de escopo (pararam)',m=>`${flowNum(ct(m).premises)} · ${flowNum(ct(m).scope_premises)}`]];
  // Decision 101: the environments of data of the demands.
  const ev=m=>m.environments||{},secs=v=>v==null?'—':v.toLocaleString('pt-BR',{maximumFractionDigits:1})+' s';
  const environments=[
    ['Etapas que criaram · recriaram · iniciaram de novo · encontraram de pé o ambiente da demanda',m=>{const x=ev(m);return `${flowNum(x.created)} · ${flowNum(x.recreated)} · ${flowNum(x.started)} · ${flowNum(x.kept)}`;}],
    ['Criação até o serviço pronto, mediana · só a cópia, mediana',m=>`${secs(ev(m).create_median_seconds)} · ${secs(ev(m).copy_median_seconds)}`],
    ['Início de um ambiente parado, mediana',m=>secs(ev(m).start_median_seconds)],
    ['Gigabytes copiados da referência',m=>(ev(m).copied_gb||0).toLocaleString('pt-BR',{maximumFractionDigits:1})+' GB'],
    ['Rodadas na base num ambiente temporário · mediana do ambiente',m=>`${flowNum(ev(m).base_rounds)} · ${secs(ev(m).base_median_seconds)}`],
    ['Esperas por disco · paradas por referência ausente ou incompleta',m=>`${flowNum(ev(m).disk_waits)} · ${flowNum(ev(m).config_stops)}`],
    ['Reparos do controlador antes do agente · resolveram',m=>`${flowNum(ev(m).repairs)} · ${flowNum(ev(m).repairs_resolved)}`],
    ['Reinícios: pelo reparo · por uma pessoa',m=>{const x=ev(m).restarts||{};return `${flowNum(x.repair)} · ${flowNum(x.person)}`;}],
    ['Restaurações: pelo reparo · por uma pessoa · antes das verificações',m=>{const x=ev(m).restores||{};return `${flowNum(x.repair)} · ${flowNum(x.person)} · ${flowNum(x.checks)}`;}],
    ['Paradas do serviço, com as de reinícios e restaurações · encerradas à força',m=>`${flowNum(ev(m).stops)} · ${flowNum(ev(m).forced_stops)}`],
    ['Agora: disco dos ambientes · teto · ambientes com dados',m=>{const x=ev(m);return `${(x.disk_gb||0).toLocaleString('pt-BR',{maximumFractionDigits:1})} GB · ${(x.max_gb||0).toLocaleString('pt-BR',{maximumFractionDigits:0})} GB · ${flowNum(x.live)}`;}]];
  // Decision 114: the deep triages of the cards.
  const tr=m=>m.triage||{},mins=v=>v==null?'—':flowNum(Math.round(v))+' min',usd=v=>v==null?'—':'US$ '+v.toLocaleString('pt-BR',{minimumFractionDigits:2,maximumFractionDigits:2});
  const triages=[
    ['Rodadas terminadas · falharam · paradas por uma pessoa · entrega parcial',m=>{const x=tr(m);return `${flowNum(x.rounds)} · ${flowNum(x.failed)} · ${flowNum(x.stopped)} · ${flowNum(x.partial)}`;}],
    ['Tempo de uma rodada com parecer, mediana',m=>mins(tr(m).minutes_median)],
    ['Custo estimado de uma rodada com parecer, mediana',m=>usd(tr(m).cost_usd_median)],
    ['Custo estimado do período · rodadas que o informaram',m=>`${usd(tr(m).cost_usd)} · ${flowNum(tr(m).cost_known)} de ${flowNum(tr(m).rounds)}`],
    ['Cards com parecer no período',m=>flowNum(tr(m).cards)],
    ['Por card, em toda a vida dele: rodadas, mediana · tempo somado, mediana',m=>{const x=tr(m);return `${x.rounds_per_card_median==null?'—':x.rounds_per_card_median.toLocaleString('pt-BR')} · ${mins(x.minutes_per_card_median)}`;}]];
  return flowTable('Resumo','',summary,a,b)+
    (tr(a).rounds||tr(b).rounds?flowTable('Triagem funda','A pesquisa de cada card antes de virar demanda (decisão 114). O tempo é o da rodada inteira, da preparação da máquina ao parecer. O custo é a estimativa que o harness informa, a preço de API; numa conta de assinatura não é uma cobrança.',triages,a,b):'')+
    flowTable('Ambiente por demanda','O ambiente de dados de cada demanda (decisões 101 e 102): quantas etapas o criaram da referência do produto, o recriaram depois de uma remoção, o iniciaram de novo com os dados que tinha ou o encontraram de pé, quanto tempo levou, o que foi copiado, as rodadas na base num ambiente temporário, as esperas por disco, os reparos (reiniciar e restaurar) e as paradas em que o serviço não terminou no prazo e foi encerrado à força. A última linha é de agora, igual nos dois períodos.',environments,a,b)+
    flowTable('Contrato da análise','As perguntas que a análise juntou numa parada só (decisão 99), quem manteve ou trocou a resposta recomendada, quantas paradas cada demanda teve até o contrato ser respondido (a meta é uma) e o que o desenvolvimento assumiu depois.',contract,a,b)+
    flowTable('Falha do Praxis: tentativas automáticas','Por causa conhecida (decisão 100): novas tentativas, as que passaram, as que se esgotaram e viraram falha do Praxis, e o tempo esgotado que voltou e esgotou de novo (custo). As paradas por falha do Praxis, com a mediana da espera, e os erros sem classe, com o texto para quem administra: é deles que a lista de causas cresce.',recovery,a,b)+
    flowTable('Teto de custo e arbitragem','Paradas no teto de custo da demanda (decisão 97), com a mediana da espera, e as arbitragens de achados que voltavam pelo mesmo critério (decisão 98), por resultado.',cost,a,b)+
    flowTable('Depois da análise','Paradas depois da análise por causa, com a mediana da espera (decisão 95): só mudança de escopo, falta de acesso e teto de custo devem parar; falha do Praxis é de quem administra. E o que o Praxis decidiu sozinho no período. Entradas de antes da regra, ou com ela desligada, aparecem como “sem registro”.',autonomy,a,b)+
    flowTable('Por etapa','Rodadas com resultado funcional, de quantas contam na taxa, e horas de rodada.',stages,a,b)+
    flowTable('Rodadas sem resultado, por causa','Quantas rodadas terminaram sem um parecer aceito sobre o trabalho, e as horas delas.',classes,a,b)+
    flowTable('Rodadas salvas pela fase 1','',saved,a,b)+
    flowTable('Paradas esperando uma pessoa, por tipo','Quantas e a mediana da espera, até a demanda voltar a andar.',stops.length?stops:[['Nenhuma parada',()=>'0']],a,b)+
    flowTable('Passagens por etapa','Quantas vezes cada demanda entrou na etapa: novas tentativas da mesma etapa em seguida contam uma vez.',passes,a,b)+
    flowTable('Livro de evidências','Provas por entrada de desenvolvimento, testes e homologação com o livro de evidências (decisão 94), contra as entradas de testes e de homologação de antes dele ou com ele desligado, que aparecem como “sem registro”.',book,a,b)+
    flowTable('Verificações por commit','Rodadas das verificações oficiais com o resultado por commit (decisão 93), por gatilho, contra as rodadas de testes de antes dela ou com ela desligada, que aparecem como “sem registro”.',commitChecks,a,b)+
    flowTable('O que devolve a demanda','Entradas de testes e de homologação julgadas pela regra do que devolve a demanda (decisão 92) contra as de antes dela ou com ela desligada, que aparecem como “sem registro”.',convergence,a,b)+
    flowTable('Sessões e bancada','Rodadas que retomaram a conversa do papel contra as que começaram outra (decisão 89), e como veio o workspace (decisão 90). Rodadas de antes da fase aparecem como “sem registro”.',sessions,a,b);
}
async function flowView(){
  const {a,b,product}=flowPeriods(),asked=++flowAsked;
  flowShown=location.hash;
  const options=`<option value="">Todos os produtos</option>`+(state.products||[]).map(p=>`<option value="${esc(p.id)}"${p.id===product?' selected':''}>${esc(p.name)}</option>`).join('');
  const dates=(name,label,p)=>`<fieldset class="flow-period"><legend>${label}</legend><div class="form-grid">${field('De',name+'_from',p.from,'','date')}${field('Até',name+'_to',p.to,'','date')}</div></fieldset>`;
  $('#content').innerHTML=head('Fluxo','Quantas rodadas das etapas deram resultado, quanto custaram e quantas vezes as demandas foram e voltaram, em dois períodos lado a lado. Os dias são do fuso da instalação.')+
    `<section class="panel"><form class="panel-body" id="flow-form">${dates('a','Período A',a)}${dates('b','Período B',b)}<label class="field"><span>Produto</span><select name="produto">${options}</select></label><button class="btn primary" type="submit">Comparar</button></form></section><div id="flow-board"><section class="panel"><div class="empty"><h3>Medindo…</h3></div></section></div>`;
  $('#flow-form').addEventListener('submit',e=>{
    e.preventDefault();const f=new FormData(e.target),q=new URLSearchParams();
    q.set('a',f.get('a_from')+'..'+f.get('a_to'));q.set('b',f.get('b_from')+'..'+f.get('b_to'));if(f.get('produto'))q.set('produto',f.get('produto'));
    const to='#/fluxo?'+q.toString();if(location.hash===to)flowView();else location.hash=to;
  });
  const get=p=>request(`/metrics/flow?from=${encodeURIComponent(p.from)}&to=${encodeURIComponent(p.to)}`+(product?'&product='+encodeURIComponent(product):''));
  try{
    const [ma,mb]=await Promise.all([get(a),get(b)]);
    if(asked!==flowAsked||!$('#flow-board'))return;
    $('#flow-board').innerHTML=flowTables(ma,mb);
  }catch(err){if(asked===flowAsked&&$('#flow-board'))$('#flow-board').innerHTML=pxNotice(esc(err.message),'alert',' px-banner--fail');}
}
// The environments of data of the demands (decision 101): each one, the disk against the ceiling, the
// demands that wait for it and the button that removes one (GET /environments).
let envsShown='';
async function drawEnvironments(){
  const box=$('#resources-envs');if(!box)return;
  let r;try{r=await request('/environments')}catch{return}
  if(!$('#resources-envs'))return;
  const gb=n=>size(n||0);
  const html=(r.items.length||r.waiting.length)?`<section class="panel"><div class="panel-head"><h2>Ambientes das demandas<span class="count">${r.items.length}</span></h2><span class="small muted">${gb(r.used_bytes)} de ${gb(r.max_bytes)}${r.on?'':' · desligado em Limites de execução'}</span></div>`+
    (r.items.length?`<div class="table-wrap"><table><thead><tr><th>Demanda</th><th>Estado</th><th>Endereço</th><th class="num">Disco</th><th>Criado</th><th>Último uso</th><th></th></tr></thead><tbody>${r.items.map(x=>`<tr><td><a class="demand-title" href="#/demands/${esc(x.demand_id)}">${esc(x.title||x.demand_id)}</a><div class="small muted">${esc(x.product||'')}${x.generation>1?` · ${esc(x.generation)}ª cópia`:''}</div></td><td>${envStateText(x)}</td><td class="mono">${esc(x.ip)}:${esc(x.port)}</td><td class="num">${gb(x.bytes)}</td><td class="nowrap"><span data-since="${esc(x.created_at)}"></span></td><td class="nowrap"><span data-since="${esc(x.used_at)}"></span></td><td class="nowrap">${envActions(x)}</td></tr>`).join('')}</tbody></table></div>`:'')+
    (r.waiting.length?`<div class="panel-body"><h3>Aguardando disco</h3>${r.waiting.map(w=>`<p><a href="#/demands/${esc(w.demand_id)}">${esc(w.title||w.demand_id)}</a>: ${esc(w.waiting)}</p>`).join('')}</div>`:'')+
    `<p class="team-foot res-foot">Cada ambiente é só da sua demanda, criado da referência do produto e mantido entre as etapas. Reiniciar para o serviço (no prazo do cadastro, à força depois dele) e o sobe com os dados que tem. Restaurar troca os dados por uma cópia nova da referência, no mesmo endereço: o que a demanda gravou se perde. Remover apaga o serviço e os dados; a próxima etapa da demanda cria um novo da referência. Nenhum deles com a etapa da demanda rodando.</p></section>`:'';
  if(html===envsShown&&box.innerHTML)return;
  envsShown=html;box.innerHTML=html;
  bindEnvActions(box,r.items,()=>{envsShown='';drawEnvironments();});
}
function drawResources(){
  const board=$('#resources-board');if(!board)return;
  const html=resourcesBoard();if(html===live.resourcesHTML)return;
  live.resourcesHTML=html;board.innerHTML=html;
}
// Events with the same ref (start and end of one action) are shown as a single line.
function mergeActivity(c,e){
  const old=e.ref&&c.byRef[e.ref];
  if(old)Object.assign(old,{state:e.state||old.state,exit:e.exit??old.exit,detail:e.detail||old.detail,title:e.title||old.title});
  else{const item={...e,key:e.ref?'r'+e.ref:'s'+e.seq};c.items.push(item);if(e.ref)c.byRef[e.ref]=item;}
}
function pullActivity(id){
  const c=live.runs[id]||(live.runs[id]={items:[],byRef:{},next:0,version:0,stick:true,scroll:0,loaded:false});
  if(c.loaded&&c.finished)return Promise.resolve(c);
  // One request at a time per run: a second reader would merge the same events twice.
  return c.inflight||(c.inflight=(async()=>{
    let more=true;
    while(more){
      const r=await request('/runs/'+encodeURIComponent(id)+'/activity?after='+c.next),was=c.finished;
      Object.assign(c,{status:r.status,agent:r.agent,stage:r.stage,harness:r.harness,started_at:r.started_at,finished:!!r.finished_at});
      r.events.forEach(e=>mergeActivity(c,e));
      if(r.events.length||!c.loaded||was!==c.finished)c.version++;
      c.next=r.next;more=r.more;c.loaded=true;
    }
    return c;
  })().finally(()=>{c.inflight=null}));
}
function activityItem(e,nested=''){
  const tone=e.kind==='error'||e.state==='failed'?'failed':e.state==='started'?'running':e.kind==='result'?(e.op==='passed'?'ok':'warn'):'';
  const exit=e.exit!=null&&e.exit!==0?` <span class="act-exit">código ${esc(e.exit)}</span>`:'';
  const group=e.kind==='tool'&&e.name==='Agent';
  const summary=group?(e.state==='started'?'Instrução do subagente':'Resultado do subagente'):e.kind==='command'?'Saída do comando':e.kind==='text'?'Mensagem completa':'Detalhes';
  return `<li class="act ${esc(e.kind)} ${tone}${group?' group':''}" data-key="${esc(e.key)}"><span class="act-icon">${icon(group?'team':kindIcons[e.kind]||'info')}</span><div class="act-main"><p>${esc(phrase(e))}${exit}</p>${e.detail?`<details><summary>${summary}</summary><pre>${esc(e.detail)}</pre></details>`:''}${nested}</div><time>${esc(clock(e.ts))}</time></li>`;
}
// The actions of a subagent are nested under the delegation that started it (its ref is the
// events' subagent field); without that event in view, a header is made from subagent_title.
function activityTree(items){
  const top=[],groups={};
  for(const e of items){
    const node={e,children:[]};
    let parent=top;
    if(e.subagent){
      let g=groups[e.subagent];
      if(!g){g=groups[e.subagent]={e:{kind:'tool',name:'Agent',title:e.subagent_title||'subagente',key:'g'+e.subagent,ts:e.ts},children:[]};top.push(g);}
      parent=g.children;
    }
    parent.push(node);
    if(e.kind==='tool'&&e.name==='Agent'&&e.ref&&!groups[e.ref])groups[e.ref]=node;
  }
  return top;
}
function activityNode(n){
  return activityItem(n.e,n.children.length?`<p class="act-count">${n.children.length} ação(ões) do subagente</p><ol class="activity act-sub">${n.children.map(activityNode).join('')}</ol>`:'');
}
function drawActivity(box,c){
  if(!c||box.dataset.version===String(c.version))return;
  const scroller=box.closest('.modal-body')||box;
  const open=new Set($$('details[open]',box).map(d=>d.closest('li')?.dataset.key));
  const shown=c.items.slice(-400);
  box.innerHTML=(c.items.length>shown.length?`<p class="act-note">Mostrando as últimas ${shown.length} de ${c.items.length} ações. O registro completo fica no run.log da execução.</p>`:'')+
    (shown.length?`<ol class="activity">${activityTree(shown).map(activityNode).join('')}</ol>`:`<p class="act-note">${c.finished?'Nenhuma atividade registrada para esta execução (execuções anteriores a esta versão não têm linha do tempo).':'Aguardando a primeira ação do agente…'}</p>`);
  $$('li[data-key]',box).forEach(li=>{if(open.has(li.dataset.key))$(':scope>.act-main>details',li)?.setAttribute('open','')});
  box.dataset.version=String(c.version);
  scroller.scrollTop=c.stick?scroller.scrollHeight:c.scroll;
  scroller.onscroll=()=>{c.scroll=scroller.scrollTop;c.stick=scroller.scrollTop+scroller.clientHeight>=scroller.scrollHeight-30;};
}
async function refreshActivity(id){
  const c=await pullActivity(id);
  $$('[data-live]').filter(b=>b.dataset.live===id).forEach(b=>drawActivity(b,c));
  if(live.viewing===id&&modal.open&&$('#activity-sub')){
    $('#activity-sub').textContent=[c.agent,harnessNames[c.harness]||c.harness,stageLabel(c.stage),date(c.started_at)].filter(Boolean).join(' · ');
    $('#activity-status').innerHTML=c.finished?`Execução encerrada · ${esc(runSituation(c.status).label)}`:'<i class="live-dot"></i>Ao vivo · atualiza a cada 2 segundos';
  }
}
function mountActivity(){
  $$('[data-live]').forEach(b=>{const c=live.runs[b.dataset.live];if(c)drawActivity(b,c);else refreshActivity(b.dataset.live).catch(()=>{});});
}
// back, when given, returns to the dialog that opened the activity (the triage card).
async function openActivity(id,back){
  live.viewing=id;
  modal.className='';modal.innerHTML=`<div class="modal-head"><div><h2 id="modal-title">Atividade da execução</h2><p id="activity-sub">Carregando…</p></div><button type="button" class="icon-btn" data-dismiss aria-label="Fechar">${icon('close')}</button></div><div class="modal-body activity-modal"><div class="activity-box" data-live="${esc(id)}"></div></div><div class="modal-foot"><span class="live-note" id="activity-status"></span>${back?`<button class="btn" type="button" id="activity-back">${icon('back')}Voltar ao card</button>`:''}<button class="btn" type="button" data-dismiss>Fechar</button></div>`;
  $$('[data-dismiss]',modal).forEach(b=>b.onclick=()=>modal.close());
  if(back)$('#activity-back').onclick=back;
  modal.onclose=()=>{live.viewing=null;modal.onclose=null;};
  if(!modal.open)modal.showModal();
  const c=live.runs[id];if(c)drawActivity($('[data-live]',modal),c);
  try{await refreshActivity(id)}catch(err){toast(err.message)}
}
async function livePoll(){
  if(!state.user||state.user.must_change||live.busy)return;
  live.busy=true;
  try{
    if(modal.open){if(live.viewing)await refreshActivity(live.viewing);return;}
    const detail=state.detail,watchTeam=(state.page==='team'&&!detail)||detail?.demand.status==='running';
    if(watchTeam){const t=await request('/team');live.skew=Date.parse(t.now)-Date.now();live.team=t;if(state.page==='team'&&!detail)quotaResults(t.agents);}
    if(state.page==='team'&&!detail)drawTeam();
    if(state.page==='resources'&&!detail&&Date.now()-live.resourcesAt>=5000){live.resourcesAt=Date.now();live.resources=await request('/resources');drawResources();drawEnvironments();}
    if(detail){
      for(const id of new Set($$('[data-live]').map(b=>b.dataset.live)))await refreshActivity(id);
      // The gate of the running stage comes and goes here, without redrawing the page.
      const gate=liveGateFor(detail.demand.id);
      if(gate!==live.gateHTML){live.gateHTML=gate;$$('[data-live-gate]').forEach(el=>{el.innerHTML=gate;$$('.gate-lines',el).forEach(p=>p.scrollTop=p.scrollHeight)});}
    }
  }catch{}finally{live.busy=false;tick();}
}
// Screen of a Windows VM in progress (stage or gate), for watching only. The controller holds
// the only VNC connection and serves JPEG frames; nothing typed or clicked here reaches the VM.
const screenView={seq:0,ctrl:null};
// The same viewer shows the browser of a web product's Linux container (source "browser").
const screenTexts={
  vm:{title:'Tela da VM Windows',hint:'Ver a área de trabalho da VM, somente visualização',aria:'Área de trabalho da VM, somente visualização',connecting:'Conectando à tela da VM…',only:'Somente visualização: teclado e mouse não chegam à VM',reconnecting:'Reconectando à tela da VM…',starting:'A VM está inicializando. A área de trabalho aparece assim que o Windows começar a desenhar a tela.',gone:'A execução terminou e a VM foi descartada. Acima, a última imagem recebida.',goneEmpty:'Esta execução já terminou e a VM foi descartada.'},
  browser:{title:'Tela do navegador',hint:'Ver o navegador dos testes de navegação, somente visualização',aria:'Navegador dos testes de navegação, somente visualização',connecting:'Conectando à tela do navegador…',only:'Somente visualização: teclado e mouse não chegam ao navegador',reconnecting:'Reconectando à tela do navegador…',starting:'Aguardando o navegador: a imagem aparece quando um teste de navegação (navegar) começar nesta execução.',gone:'A execução terminou e o container foi descartado. Acima, a última imagem recebida.',goneEmpty:'Esta execução já terminou e o container foi descartado.'},
};
function screenButton(s,title,cls='btn small screen-btn'){
  return s&&can('screen.view')?`<button type="button" class="${cls}" data-screen="${esc(s.id)}" data-screen-source="${esc(s.source||'')}" data-screen-title="${esc(title)}" title="${esc(screenTexts[s.source==='browser'?'browser':'vm'].hint)}">${icon('monitor')}Ver tela</button>`:'';
}
// Capture phase: the button lives inside clickable cards (agent, board), which must not open.
document.addEventListener('click',e=>{
  const b=e.target.closest?.('[data-screen]');if(!b)return;
  e.preventDefault();e.stopPropagation();
  openScreen(b.dataset.screen,b.dataset.screenTitle,b.dataset.screenSource);
},true);
document.addEventListener('keydown',e=>{if((e.key==='Enter'||e.key===' ')&&e.target.closest?.('[data-screen]'))e.stopPropagation();},true);
function stopScreen(){screenView.seq++;screenView.ctrl?.abort();screenView.ctrl=null;}
function openScreen(id,title,source){
  stopScreen();live.viewing=null;
  const tx=screenTexts[source==='browser'?'browser':'vm'];
  modal.className='';modal.innerHTML=`<div class="modal-head"><div><h2 id="modal-title">${esc(tx.title)}</h2><p>${esc(title||'Execução em andamento')}</p></div><button type="button" class="icon-btn" data-dismiss aria-label="Fechar">${icon('close')}</button></div><div class="modal-body screen-body"><div class="screen-frame"><canvas id="screen-canvas" width="1280" height="800" role="img" aria-label="${esc(tx.aria)}"></canvas><div class="screen-state" id="screen-state" role="status">${esc(tx.connecting)}</div></div></div><div class="modal-foot screen-foot"><span class="screen-only">${icon('eye')}${esc(tx.only)}</span><span class="screen-live" id="screen-live"></span><button class="btn" type="button" data-dismiss>Fechar</button></div>`;
  $$('[data-dismiss]',modal).forEach(b=>b.onclick=()=>modal.close());
  modal.onclose=()=>{stopScreen();modal.onclose=null;};
  if(!modal.open)modal.showModal();
  pullScreen(id,screenView.seq,tx);
}
// Long polling: the server holds each request up to ~2 s waiting for a change, so a still
// desktop costs little and a change shows up at once.
async function pullScreen(id,seq,tx=screenTexts.vm){
  const alive=()=>screenView.seq===seq&&modal.open&&$('#screen-canvas');
  const say=(text,tone='')=>{const el=$('#screen-state');if(el){el.textContent=text;el.className='screen-state'+(tone?' '+tone:'');el.hidden=!text;}};
  const pause=ms=>new Promise(r=>setTimeout(r,ms));
  let version=0,shown=false;
  while(alive()){
    let res;
    try{screenView.ctrl=new AbortController();res=await fetch('/api/v1/screens/'+encodeURIComponent(id)+'/frame?after='+version,{credentials:'same-origin',cache:'no-store',signal:screenView.ctrl.signal});}
    catch{if(!alive())return;say('Sem conexão com o controlador. Tentando novamente…','warn');await pause(3000);continue;}
    if(!alive())return;
    if(res.status===200){
      try{
        const bmp=await createImageBitmap(await res.blob()),canvas=$('#screen-canvas');
        if(!alive()||!canvas){bmp.close();return;}
        if(canvas.width!==bmp.width||canvas.height!==bmp.height){canvas.width=bmp.width;canvas.height=bmp.height;}
        canvas.getContext('2d').drawImage(bmp,0,0);bmp.close();
        version=Number(res.headers.get('X-Screen-Version'))||version;shown=true;say('');
        $('#screen-live').innerHTML=`<i class="live-dot"></i>Ao vivo · ${esc(clock(new Date()))}`;
      }catch{if(!alive())return;say('Imagem da tela ilegível. Tentando novamente…','warn');await pause(2000);}
      await pause(150);
    }else if(res.status===204){$('#screen-live').innerHTML=`<i class="live-dot"></i>Ao vivo · sem mudanças desde ${esc(clock(new Date()))}`;}
    else if(res.status===202){say(shown?tx.reconnecting:tx.starting);await pause(1500);}
    else if(res.status===404){
      say(shown?tx.gone:tx.goneEmpty,'ended');
      $('#screen-canvas').classList.add('ended');$('#screen-live').textContent='Encerrada';return;
    }else if(res.status===401){modal.close();state.user=null;loginView();return;}
    else{say('Não foi possível obter a tela agora. Tentando novamente…','warn');await pause(3000);}
  }
}
function tick(){
  $$('[data-exact-expiry]').forEach(el=>{if(Date.parse(el.dataset.exactExpiry)<=now())el.textContent='Expirada; novas aplicações exigem decisão válida';});
  $$('[data-since]').forEach(el=>{const t=Date.parse(el.dataset.since);el.textContent=isNaN(t)?'—':span(now()-t);});
  $$('[data-ago]').forEach(el=>{const t=Date.parse(el.dataset.ago);el.textContent=isNaN(t)?'':now()-t<5000?'agora':'há '+span(now()-t);});
  $$('[data-wait]').forEach(el=>{const t=Date.parse(el.dataset.wait);if(!isNaN(t))el.textContent=waitText(now()-t);});
  $$('[data-with]').forEach(el=>{const t=Date.parse(el.dataset.with),ms=now()-t;if(el.dataset.who&&!isNaN(t)&&ms<864e5){const v=`Com ${el.dataset.who} há ${elapsedText(Math.max(0,ms))}`;if(el.textContent!==v)el.textContent=v;}});
}
setInterval(livePoll,2000);
setInterval(tick,1000);
// Another tab of the demand on screen only shows it (tabRoute), another tab, page or search of the
// list on screen only redraws it (listRoute); any other address loads its page.
// Leaving the page (back, a link) gives up a confirmation still open: it asked about what was there.
window.addEventListener('hashchange',()=>{if(ask.open)ask.close();if(sharedRooms.active&&modal.open)modal.close();if(!tabRoute()&&!listRoute()&&!triageRoute())refresh();});
// The page of a demand is not refreshed on a timer (see watch): it would redraw under the reader.
// Neither is a page under a dialog: the board and the list would move the control it goes back to.
// The page refreshes by itself, except while something is open, typed in or changed and not saved.
setInterval(()=>{if(!modal.open&&!ask.open&&!moreOpen()&&!refreshBusy&&!watching()&&state.user&&!state.user.must_change&&!['INPUT','TEXTAREA','SELECT'].includes(document.activeElement?.tagName)&&!unsaved())refresh()},5000);
(async()=>{try{state.user=await request('/me');await refresh()}catch{loginView()}})();
// The service worker of the notifications (web/sw.js) only where push can work: in a secure context
// (HTTPS, or the controller on this machine). A notification opened while the panel is open brings
// the panel to the demand, or to Sua vez of the product.
if(window.isSecureContext&&'serviceWorker' in navigator){
  navigator.serviceWorker.register('/sw.js',{scope:'/'}).catch(()=>{});
  navigator.serviceWorker.addEventListener('message',e=>{const u=e.data?.type==='praxis-open'&&String(e.data.url||'');if(u&&u.startsWith('/#/')){if(modal.open)modal.close();location.hash=u.slice(1);}});
}

function runTimes(r){const t=r.times;if(!t?.global_limit_ms)return '';return '<p class="px-muted">'+[['Preparação e transferência',t.preparation_ms],['Agente',t.agent_ms],['Verificações',t.gates_ms],['Coleta',t.collection_ms],['Recuperação do rascunho (janela própria de até 45 s)',t.recovery_ms],['Teto da execução',t.global_limit_ms]].map(([n,v])=>esc(n)+': '+esc(span(v||0))).join(' · ')+(t.interrupted?' · medição interrompida':'')+'</p>';}
function structuredFindings(r){const fs=r.report?.finding_details||[];if(!fs.length)return '';const states={open:'Aberto',corrected:'Correção informada',confirmed:'Resolução confirmada',pending_decision:'Decisão pendente',separated:'Tratado separadamente'};return '<details><summary>Achados acompanhados</summary>'+fs.map(f=>'<div class="form-hint"><strong>'+esc(f.title)+' · '+esc(states[f.state]||f.state)+'</strong>'+(f.criterion?'<br>Critério: '+esc(f.criterion):'')+(f.reproduce?'<br>Reprodução: '+esc(f.reproduce):'')+(f.evidence?'<br>Evidência: '+esc(f.evidence):'')+'</div>').join('')+'</details>';}

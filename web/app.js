const $ = (s, root = document) => root.querySelector(s);
const $$ = (s, root = document) => [...root.querySelectorAll(s)];
const esc = value => String(value ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const stageNames = {analysis:'Análise',development:'Desenvolvimento',testing:'Testes independentes',review:'Revisão final',publish:'Pull request'};
const statusNames = {queued:'Na fila',running:'Em execução',waiting_agent:'Aguardando agente',paused:'Pausada',cancelled:'Cancelada',failed:'Precisa de atenção',pr_open:'PR disponível',passed:'Aprovado',changes_requested:'Correções solicitadas',blocked:'Bloqueado',interrupted:'Interrompido'};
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
 eye:'<path d="M2 12s3-7 10-7 10 7 10 7-3 7-10 7-10-7-10-7Z"/><circle cx="12" cy="12" r="3"/>'
};
const icon = name => `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${icons[name] || icons.file}</svg>`;
const badge = status => `<span class="badge ${esc(status)}">${esc(statusNames[status] || status)}</span>`;
const date = v => v ? new Date(v).toLocaleString('pt-BR',{day:'2-digit',month:'short',hour:'2-digit',minute:'2-digit'}) : '—';
const safeURL = v => {try{const u=new URL(v);return ['https:','http:'].includes(u.protocol)?u.href:'#'}catch{return '#'}};
let state = {user:null,products:[],agents:[],demands:[],page:'overview',detail:null,search:'',status:'',product:''};
let refreshBusy = false;
const modal = $('#modal');
async function request(path, options = {}) {
  const res = await fetch('/api/v1'+path, {credentials:'same-origin',...options,headers:{'Content-Type':'application/json',...options.headers}});
  const data = await res.json();
  if (!res.ok) { if(res.status===401 && path!=='/session'){state.user=null;loginView();} throw new Error(data.error || 'Não foi possível concluir a ação.'); }
  return data;
}
const send = (path, value, method='POST') => request(path,{method,body:JSON.stringify(value)});
function toast(text){$('#toast').textContent=text;$('#toast').classList.add('show');setTimeout(()=>$('#toast').classList.remove('show'),4500);}
const canWrite = () => state.user && state.user.role !== 'viewer';
const admin = () => state.user?.role === 'admin';
function brand(){return `<div class="brand"><span class="brandmark">${icon('layers')}</span><span>harness<span class="brand-sub">Orquestrador</span></span></div>`;}
function loginView(){
  $('#app').innerHTML=`<main class="login"><section class="login-story">${brand()}<h1>Uma demanda.<br>Um time inteiro<br>trabalhando nela.</h1><p>Da ideia ao código validado, com agentes independentes em cada etapa.</p><div class="login-steps"><span>Analisar</span><span>Desenvolver</span><span>Testar</span><span>Revisar</span></div></section><section class="login-form-wrap"><form class="login-form" id="login-form"><div class="eyebrow">Seu espaço de trabalho</div><h2>Bem-vindo ao Harness</h2><p>Entre para acompanhar entregas e transformar necessidades do produto em soluções.</p><label class="field"><span>Chave de acesso</span><input name="token" type="password" autocomplete="current-password" required placeholder="Sua chave de acesso"></label><p class="form-error" id="login-error"></p><button class="btn primary" type="submit">Entrar no espaço de trabalho</button><p class="login-help">Solicite seu acesso ao administrador. No primeiro uso, a chave inicial está no arquivo local data/bootstrap-token.txt.</p></form></section></main>`;
  $('#login-form').onsubmit=async e=>{e.preventDefault();const b=$('button',e.target);b.disabled=true;try{state.user=await send('/session',{token:new FormData(e.target).get('token')});await refresh();}catch(err){$('#login-error').textContent=err.message}finally{b.disabled=false}};
}
function route(){const parts=location.hash.replace(/^#\/?/,'').split('/');state.page=parts[0]||'overview';return parts;}
async function refresh(){
  if(refreshBusy||!state.user)return;refreshBusy=true;
  try{
    const paths=['/products','/demands'];if(admin())paths.push('/agents');
    const values=await Promise.all(paths.map(p=>request(p)));[state.products,state.demands]=values;state.agents=values[2]||[];
    const parts=route();state.detail=parts[0]==='demands'&&parts[1]?await request('/demands/'+encodeURIComponent(parts[1])):null;
    if(!modal.open)render();
  }catch(err){toast(err.message)}finally{refreshBusy=false}
}
function render(){
  const pageTitle=state.detail?'Detalhes da demanda':({overview:'Visão geral',demands:'Demandas',products:'Produtos',agents:'Agentes',integrations:'Integrações e acessos'}[state.page]||'Visão geral');
  const links=[['overview','grid','Visão geral'],['demands','list','Demandas'],...(admin()?[['products','box','Produtos'],['agents','bot','Agentes'],['integrations','plug','Integrações']]:[])];
  $('#app').innerHTML=`<div class="shell"><aside class="sidebar">${brand()}<div class="nav-label">Espaço de trabalho</div><nav>${links.map(([p,i,n])=>`<a class="nav-link ${state.page===p?'active':''}" href="#/${p}">${icon(i)}${n}</a>`).join('')}</nav><div class="side-bottom"><div class="side-note">${icon('shield')}<strong>Independência em cada etapa</strong>O aceite final continua com você, no pull request.</div><div class="user-panel"><span class="avatar">${esc(state.user.name.slice(0,2).toUpperCase())}</span><div><div class="user-name">${esc(state.user.name)}</div><div class="user-role">${{admin:'Administrador',requester:'Produto e negócio',viewer:'Consulta'}[state.user.role]}</div></div><button class="logout" id="logout" title="Sair" aria-label="Sair">${icon('logout')}</button></div></div></aside><main class="main"><header class="topbar"><div class="topbar-left">Espaço de trabalho <span>/</span> <strong>${pageTitle}</strong></div><div class="topbar-right"><span class="pill">WORKSPACE LOCAL</span>${icon('layers')}</div></header><div class="content" id="content"></div></main></div>`;
  $('#logout').onclick=async()=>{await request('/session',{method:'DELETE'});state.user=null;loginView()};
  if(state.detail)detailView();else if(state.page==='products'&&admin())productsView();else if(state.page==='agents'&&admin())agentsView();else if(state.page==='integrations'&&admin())integrationsView();else if(state.page==='demands')demandsView();else overviewView();
}
function head(title,subtitle,button=''){return `<div class="page-head"><div><h1>${title}</h1><p>${subtitle}</p></div>${button}</div>`;}
function newDemandButton(){return canWrite()?`<button class="btn primary" data-new-demand>${icon('plus')}Nova demanda</button>`:'';}
function bindNew(){$$('[data-new-demand]').forEach(b=>b.onclick=()=>demandForm());}
function flow(){
  return `<div class="hero-flow">${[['search','Análise'],['code','Código'],['shield','Testes'],['eye','Revisão']].map(([i,n],idx)=>`${idx?'<span class="flow-line"></span>':''}<div class="flow-node"><span class="flow-icon">${icon(i)}</span>${n}</div>`).join('')}</div>`;
}
function overviewView(){
  const total=state.demands.length,active=state.demands.filter(d=>['running','queued','waiting_agent'].includes(d.status)).length,ready=state.demands.filter(d=>d.status==='pr_open').length,attention=state.demands.filter(d=>d.status==='failed').length;
  $('#content').innerHTML=head('Seu time de agentes, em movimento.','Acompanhe o caminho entre uma necessidade e uma entrega validada.',newDemandButton())+
  `<section class="hero"><div><div class="eyebrow">Da intenção à entrega</div><h2>Você descreve o resultado. O time cuida da execução.</h2><p>Análise, desenvolvimento, testes e revisão independentes.<br>Uma branch por demanda. Seu aceite no pull request.</p></div>${flow()}</section><div class="stats">${[[total,'Demandas recebidas','list','Todo o espaço de trabalho'],[active,'Em andamento','clock','Na fila ou em execução'],[ready,'Prontas para seu aceite','branch','Pull requests disponíveis'],[attention,'Precisam de atenção','shield','Impedimentos de execução']].map(([n,t,i,note],idx)=>`<div class="stat ${idx===2?'ready':''}"><div class="stat-top">${t}${icon(i)}</div><div class="stat-number">${n}</div><div class="stat-note">${note}</div></div>`).join('')}</div><section class="panel"><div class="panel-head"><h2>Demandas recentes<span class="count">${total}</span></h2><a href="#/demands" class="small">Ver todas</a></div>${table(state.demands.slice(0,6))}</section><div class="two-col"><section class="panel"><div class="panel-head"><h2>Como sua demanda avança</h2></div><div class="panel-body"><div class="principle">${icon('list')}<div><strong>Um pedido claro, sem precisar falar código</strong><p>Descreva o problema, o comportamento esperado e o que define uma boa entrega.</p></div></div><div class="principle">${icon('shield')}<div><strong>Olhares independentes sobre a mesma entrega</strong><p>Quem testa recebe seu pedido e o código, sem as justificativas de quem desenvolveu.</p></div></div><div class="principle">${icon('branch')}<div><strong>Pronto para revisar, nunca integrado automaticamente</strong><p>O time abre o PR ou MR após as verificações. Você decide o merge no seu repositório.</p></div></div></div></section><section class="panel"><div class="panel-head"><h2>Seu espaço de trabalho</h2></div><div class="panel-body"><ul class="checklist"><li>${icon('box')}${state.products.length} produto(s) cadastrado(s)${admin()?'<a href="#/products">Configurar</a>':''}</li><li>${icon('bot')}${admin()?state.agents.filter(a=>a.enabled).length+' agente(s) ativo(s)':'Time gerenciado pelo administrador'}${admin()?'<a href="#/agents">Gerenciar</a>':''}</li><li>${icon('plug')}Demandas pela web e pela API${admin()?'<a href="#/integrations">Conectar</a>':''}</li></ul><p class="muted small" style="">Cada produto mantém suas regras de execução, branches e verificações obrigatórias.</p></div></section></div>`;
  bindNew();
}
function table(ds){
  if(!ds.length)return `<div class="empty"><div class="empty-icon">${icon('list')}</div><h3>Uma boa entrega começa com uma demanda.</h3><p>Descreva o que seu produto precisa. O time de agentes organiza e executa cada etapa.</p>${newDemandButton()}</div>`;
  return `<div class="table-wrap"><table><thead><tr><th>Demanda</th><th>Produto</th><th>Situação</th><th>Etapa</th><th>Recebida em</th></tr></thead><tbody>${ds.map(d=>`<tr><td><a class="demand-title" href="#/demands/${d.id}">${esc(d.title)}</a><div class="demand-meta">${d.id.slice(0,8)} · Ciclo ${d.iteration}</div></td><td>${esc(d.product.name)}</td><td>${badge(d.status)}</td><td class="stage-label">${stageNames[d.stage]}</td><td class="muted small">${date(d.created_at)}</td></tr>`).join('')}</tbody></table></div>`;
}
function demandsView(){
  $('#content').innerHTML=head('Demandas','Do pedido original ao pull request, com cada etapa registrada.',newDemandButton())+`<section class="panel"><div class="toolbar"><label class="search">${icon('search')}<input id="search" placeholder="Buscar por título ou descrição" aria-label="Buscar demandas" value="${esc(state.search)}"></label><select id="filter-product" aria-label="Filtrar produto"><option value="">Todos os produtos</option>${state.products.map(p=>`<option value="${p.id}" ${state.product===p.id?'selected':''}>${esc(p.name)}</option>`).join('')}</select><select id="filter-status" aria-label="Filtrar situação"><option value="">Todas as situações</option>${['queued','running','waiting_agent','pr_open','failed','paused','cancelled'].map(s=>`<option value="${s}" ${state.status===s?'selected':''}>${statusNames[s]}</option>`).join('')}</select></div><div id="demand-table"></div></section>`;
  const update=()=>{state.search=$('#search').value;state.product=$('#filter-product').value;state.status=$('#filter-status').value;const term=state.search.toLowerCase();const ds=state.demands.filter(d=>(!term||(d.title+' '+d.description).toLowerCase().includes(term))&&(!state.product||d.product_id===state.product)&&(!state.status||d.status===state.status));$('#demand-table').innerHTML=table(ds)+`<div class="panel-foot">${ds.length} demanda(s) · Atualização automática a cada 5 segundos</div>`;bindNew()};
  $('#search').oninput=update;$('#filter-product').onchange=update;$('#filter-status').onchange=update;update();
}
function productsView(){
  $('#content').innerHTML=head('Produtos','O contexto e as regras de trabalho de cada produto.',`<button class="btn primary" id="new-product">${icon('plus')}Cadastrar produto</button>`)+
  (state.products.length?`<div class="cards">${state.products.map(p=>`<article class="resource-card"><div class="resource-top"><span class="resource-icon">${icon('box')}</span><div><h3>${esc(p.name)}</h3><span class="small muted">${p.enabled?'Ativo':'Inativo'} · ${esc(p.provider)}</span></div><button class="btn small" data-edit-product="${p.id}">Editar</button></div><p>${esc(p.description||'Nenhuma descrição adicionada.')}</p><div class="resource-data"><div><span>Branch de origem</span><strong class="mono">${esc(p.base_branch)}</strong></div><div><span>Destino do PR / MR</span><strong class="mono">${esc(p.target_branch)}</strong></div><div><span>Demandas simultâneas</span><strong>${p.max_concurrent}</strong></div><div><span>Verificações obrigatórias</span><strong>${p.checks.length}</strong></div></div></article>`).join('')}</div>`:`<section class="panel"><div class="empty"><div class="empty-icon">${icon('box')}</div><h3>Qual produto vamos evoluir?</h3><p>Cadastre o repositório, as branches e os comandos que confirmam a qualidade de uma entrega.</p></div></section>`);
  $('#new-product').onclick=()=>productForm();$$('[data-edit-product]').forEach(b=>b.onclick=()=>productForm(state.products.find(p=>p.id===b.dataset.editProduct)));
}
function agentsView(){
  $('#content').innerHTML=head('Agentes','Contas independentes, escolhidas conforme a função e a disponibilidade.',`<button class="btn primary" id="new-agent">${icon('plus')}Cadastrar agente</button>`)+
  `<div class="form-hint">Cadastre pelo menos três identidades para separar desenvolvimento, testes e revisão. O padrão sorteia primeiro o harness elegível e depois uma conta disponível. Cada conta executa uma etapa por vez.</div>`+
  (state.agents.length?`<div class="cards">${state.agents.map(a=>`<article class="resource-card"><div class="resource-top"><span class="resource-icon">${icon('bot')}</span><div><h3>${esc(a.name)}</h3><span class="small muted">${a.harness==='claude'?'Claude Code':'Codex'} · ${esc(a.model||'Modelo padrão')}</span></div><button class="btn small" data-edit-agent="${a.id}" ${a.busy?'disabled':''}>Editar</button></div><div class="chips">${a.roles.map(r=>`<span class="chip">${stageNames[r]}</span>`).join('')}</div><div class="resource-data"><div><span>Disponibilidade</span><strong>${a.busy?'Em execução':!a.enabled?'Inativo':a.cooldown_until&&new Date(a.cooldown_until)>new Date()?'Em pausa por limite':'Disponível'}</strong></div><div><span>Credencial</span><strong>${a.credential_id?'Cadastrada no cofre':'Pendente'}</strong></div></div>${a.last_error?`<p>${esc(a.last_error)}</p>`:''}</article>`).join('')}</div>`:`<section class="panel"><div class="empty"><div class="empty-icon">${icon('bot')}</div><h3>Monte seu time de execução.</h3><p>Conecte suas contas Claude Code e Codex. As credenciais ficam no cofre e são entregues apenas ao executor escolhido.</p></div></section>`);
  $('#new-agent').onclick=()=>agentForm();$$('[data-edit-agent]').forEach(b=>b.onclick=()=>agentForm(state.agents.find(a=>a.id===b.dataset.editAgent)));
}
function detailView(){
  const {demand:d,runs,events}=state.detail;
  const controls=d.status==='pr_open'?`<a class="btn primary" href="${esc(safeURL(d.pr_url))}" target="_blank" rel="noopener noreferrer">${icon('branch')}Analisar pull request</a>`:canWrite()?`<div class="actions">${['failed','paused','waiting_agent'].includes(d.status)?'<button class="btn" data-control="retry">Retomar</button>':''}${['running','queued','waiting_agent'].includes(d.status)?'<button class="btn" data-control="pause">Pausar</button>':''}${!['cancelled','pr_open'].includes(d.status)?'<button class="btn danger" data-control="cancel">Cancelar demanda</button>':''}</div>`:'';
  const stages=Object.keys(stageNames),idx=stages.indexOf(d.stage);
  $('#content').innerHTML=`<div class="eyebrow"><a href="#/demands">Demandas</a> / ${esc(d.product.name)}</div>`+head(esc(d.title),`${badge(d.status)} <span class="small muted">Ciclo ${d.iteration} · Recebida em ${date(d.created_at)}</span>`,controls)+
  (d.error?`<div class="banner ${d.status==='failed'?'error':''}">${esc(d.error)}</div>`:'')+
  (d.pr_url?`<div class="banner success">Entrega validada e pull request criado. A aprovação e o merge continuam no seu repositório.</div>`:'')+
  `<section class="panel"><div class="workflow">${stages.map((s,i)=>`<div class="workflow-step ${i<idx||d.status==='pr_open'?'done':i===idx?'current':''}"><span class="flow-icon">${icon(i<idx||d.status==='pr_open'?'check':['search','code','shield','eye','branch'][i])}</span><span>${stageNames[s]}</span></div>`).join('')}</div></section><div class="detail-grid"><div><section class="panel"><div class="panel-head"><h2>Pedido original</h2><span class="pill">PRESERVADO</span></div><div class="panel-body"><div class="detail-label">O que precisa mudar</div><div class="prose">${esc(d.description)}</div><div class="detail-label">Critérios de aceite</div><div class="prose">${esc(d.acceptance||'Não informados. O time derivará critérios do pedido e registrará suas suposições.')}</div></div></section><section class="panel"><div class="panel-head"><h2>Execuções e evidências<span class="count">${runs.length}</span></h2></div>${runs.length?runs.map(r=>`<article class="run"><div class="run-head"><h3>${stageNames[r.stage]}</h3>${badge(r.status)}</div><div class="run-meta">${esc(r.harness)} · Agente ${esc(state.agents.find(a=>a.id===r.agent_id)?.name||r.agent_id.slice(0,8))} · Ciclo ${r.iteration} · ${date(r.started_at)}</div>${r.report?`<p>${esc(r.report.summary)}</p>`:''}${r.error?`<p class="form-error">${esc(r.error)}</p>`:''}${r.report?.evidence?.length?`<details><summary>Evidências de verificação (${r.report.evidence.length})</summary>${r.report.evidence.map(e=>`<div class="form-hint"><strong>${esc(e.criterion)}</strong><br>${esc(e.action)}<br>${esc(e.result)}${e.artifact?`<br><span class="mono">${esc(e.artifact)}</span>`:''}</div>`).join('')}</details>`:''}${r.report?.findings?.length?`<details><summary>Pontos encontrados</summary><ul>${r.report.findings.map(f=>`<li>${esc(f)}</li>`).join('')}</ul></details>`:''}${r.report?.plan?.length?`<details><summary>Plano da etapa</summary><ul>${r.report.plan.map(f=>`<li>${esc(f)}</li>`).join('')}</ul></details>`:''}${r.checks?.length?`<details><summary>Verificações automáticas (${r.checks.length})</summary>${r.checks.map(c=>`<p><strong>${esc(c.name)}</strong> · ${c.passed?'Passou':'Falhou'} · ${(c.duration_ms/1000).toFixed(1)}s</p><pre>${esc(c.command)}\n\n${esc(c.output)}</pre>`).join('')}</details>`:''}${r.output_sha?`<div class="run-meta mono">Commit: ${esc(r.output_sha.slice(0,12))}</div>`:''}</article>`).join(''):'<div class="empty"><p>As execuções aparecerão aqui assim que um agente assumir a demanda.</p></div>'}</section></div><aside><section class="panel"><div class="panel-head"><h2>Informações da entrega</h2></div><div class="panel-body"><div class="detail-label">Produto</div><p class="small">${esc(d.product.name)}</p><div class="detail-label">Branch da demanda</div><p class="mono">${esc(d.branch||'Criada ao iniciar')}</p><div class="detail-label">Destino</div><p class="mono">${esc(d.product.target_branch)}</p><div class="detail-label">Commit em validação</div><p class="mono">${esc(d.candidate_sha?.slice(0,12)||'—')}</p><div class="detail-label">Equipe por etapa</div>${Object.keys(stageNames).filter(s=>s!=='publish').map(s=>`<p class="small">${stageNames[s]}: <strong>${esc(d.stage_harness[s]&&d.stage_harness[s]!=='random'?d.stage_harness[s]:'Sorteio automático')}</strong></p>`).join('')}</div></section><section class="panel"><div class="panel-head"><h2>Linha do tempo</h2></div><div class="panel-body"><ol class="timeline">${events.slice().reverse().slice(0,25).map(e=>`<li><p>${esc(e.message)}</p><time>${date(e.created_at)}</time></li>`).join('')}</ol></div></section></aside></div>`;
  $$('[data-control]').forEach(b=>b.onclick=async()=>{if(b.dataset.control==='cancel'&&!confirm('Cancelar a execução desta demanda? Os artefatos serão preservados.'))return;try{await send('/demands/'+d.id+'/'+b.dataset.control,{});await refresh()}catch(err){toast(err.message)}});
  $$('.run').forEach((article,index)=>{
    const b=document.createElement('button');b.className='btn text small';b.textContent='Arquivos e evidências da execução';article.append(b);
    b.onclick=async()=>{try{
      const files=await request('/runs/'+runs[index].id+'/artifacts');
      formDialog('Arquivos da execução','Evidências produzidas pelo agente nesta etapa.',files.length?files.map(f=>`<p><a href="${esc(f.url)}" download>${esc(f.name)}</a> <span class="muted small">${Math.ceil(f.size/1024)} KB</span></p>`).join(''):'<p class="muted">Nenhum arquivo disponível nesta execução.</p>',async()=>{},'Fechar');
    }catch(err){toast(err.message)}};
  });
}
function field(label,name,value='',placeholder='',type='text'){return `<label class="field"><span>${label}</span><input type="${type}" name="${name}" value="${esc(value)}" placeholder="${esc(placeholder)}"></label>`;}
function area(label,name,value='',placeholder=''){return `<label class="field"><span>${label}</span><textarea name="${name}" placeholder="${esc(placeholder)}">${esc(value)}</textarea></label>`;}
let controlID=0;
function select(label,name,options,value){const id='control-'+(++controlID);return `<div class="field"><label for="${id}">${label}</label><select id="${id}" name="${name}">${options.map(([v,l])=>`<option value="${esc(v)}" ${v===value?'selected':''}>${esc(l)}</option>`).join('')}</select></div>`;}
function routingFields(value={},inherit=false){return `<div class="routing">${Object.keys(stageNames).filter(s=>s!=='publish').map(s=>select(stageNames[s],'route_'+s,[...(inherit?[['','Usar configuração do produto']]:[]),['random','Sorteio automático'],['claude','Claude Code'],['codex','Codex']],value[s]||(inherit?'':'random'))).join('')}</div>`;}
function routingData(fd,overrides=false){return Object.fromEntries(Object.keys(stageNames).filter(s=>s!=='publish').map(s=>[s,fd.get('route_'+s)||(overrides?'':'random')]).filter(([,h])=>h!==''));}
function formDialog(title,subtitle,body,save,button='Salvar'){
  modal.innerHTML=`<form id="modal-form"><div class="modal-head"><div><h2 id="modal-title">${title}</h2><p>${subtitle}</p></div><button type="button" class="icon-btn" data-dismiss aria-label="Fechar">${icon('close')}</button></div><div class="modal-body">${body}<p class="form-error" id="form-error" role="alert"></p></div><div class="modal-foot"><button class="btn" type="button" data-dismiss>Cancelar</button><button class="btn primary" type="submit">${button}</button></div></form>`;
  $$('[data-dismiss]',modal).forEach(b=>b.onclick=()=>modal.close());modal.showModal();
  $('#modal-form').onsubmit=async e=>{e.preventDefault();const b=$('button[type=submit]',e.target);b.disabled=true;$('#form-error').textContent='';try{await save(new FormData(e.target),e.target);modal.close();await refresh()}catch(err){$('#form-error').textContent=err.message;$('#form-error').scrollIntoView({block:'nearest'})}finally{b.disabled=false}};
}
function demandForm(){
  if(!state.products.filter(p=>p.enabled).length){toast('Cadastre um produto ativo antes de abrir uma demanda.');if(admin())location.hash='#/products';return}
  formDialog('O que seu produto precisa?','Descreva o resultado esperado. O time organiza o trabalho técnico.',
    select('Produto','product_id',state.products.filter(p=>p.enabled).map(p=>[p.id,p.name]),state.products[0]?.id)+
    field('Dê um título para a demanda','title','','Ex.: Permitir exportar o relatório de vendas')+
    area('O que precisa mudar?','description','','Conte o problema, quem é afetado e como você espera que funcione.')+
    area('Como saberemos que está pronto?','acceptance','','Ex.: O usuário consegue exportar o período selecionado. O arquivo contém as mesmas informações da tela.')+
    '<div class="form-hint">Seu pedido será preservado e usado em todas as etapas. O teste e a revisão serão feitos por agentes diferentes de quem desenvolveu.</div>'+
    '<details><summary>Preferência de harness por etapa (opcional)</summary>'+routingFields({},true)+'</details>',
    async fd=>{const d=await send('/demands',{product_id:fd.get('product_id'),title:fd.get('title'),description:fd.get('description'),acceptance:fd.get('acceptance'),stage_harness:routingData(fd,true)});location.hash='#/demands/'+d.id;toast('Demanda recebida. O time iniciará assim que houver uma conta disponível.');},'Enviar para o time');
}
function checkRow(c={}){
  return `<div class="check-row"><div class="form-grid">${field('Nome','check_name',c.name||'','','text')}${select('Tipo','check_kind',[['unit','Testes unitários'],['api','API'],['browser','Navegação'],['build','Build'],['integration','Integração']],c.kind||'unit')}</div>${area('Comando no container','check_command',c.command||'','Ex.: npm ci && npm test')}<div class="check-row-footer"><label>Tempo limite (s) <input type="number" name="check_timeout" min="1" max="7200" value="${c.timeout_seconds||600}"></label><button type="button" class="btn text small" data-remove-check>Remover</button></div></div>`;
}
function productForm(p={}){
  const body=field('Nome do produto','name',p.name)+area('Descrição para o time de negócio','description',p.description)+
    '<div class="form-section"><h3>Repositório e entrega</h3></div>'+field('URL Git ou caminho local','repo_url',p.repo_url,'https://…')+
    '<div class="form-grid">'+field('Branch de origem das worktrees','base_branch',p.base_branch||'main')+field('Branch de destino dos PRs / MRs','target_branch',p.target_branch||'main')+'</div>'+
    '<div class="form-grid">'+select('Provedor','provider',[['github','GitHub'],['gitlab','GitLab'],['azure','Azure DevOps']],p.provider||'github')+field('Identificador no provedor','repository',p.repository,'organização/repositório ou projeto/repositório')+'</div>'+
    field('URL da API / instância (opcional para GitHub e GitLab públicos)','forge_url',p.forge_url,'Azure: https://dev.azure.com/sua-organizacao')+
    field(p.credential_id?'Nova credencial Git/PR (deixe vazio para manter)':'Credencial Git e criação de PR/MR','credential','','Token com acesso ao repositório','password')+
    '<div class="form-section"><h3>Ambiente e verificações obrigatórias</h3></div>'+'<div class="form-grid">'+select('Plataforma de execução','platform',[['linux','Linux (container)'],['windows','Windows (VM descartável)']],p.platform||'linux')+field('Imagem de VM Windows','vm_image',p.vm_image,'Nome da imagem pronta, ex.: windows11_delphi_12.3')+'</div>'+
    field('Imagem Docker de execução (Linux)','runner_image',p.runner_image||'orquestrador-runner:local')+
    '<div class="form-hint">Em produtos Windows, etapas e verificações rodam em uma VM clonada da imagem informada e descartada ao final. As verificações são executadas pelo cmd; use <code>powershell -File</code> quando precisar.</div>'+
    area('Instruções do produto','instructions',p.instructions,'Como instalar dependências, iniciar o ambiente de teste e validar os fluxos principais. Use apenas ambientes de teste.')+
    '<div class="form-hint">Cadastre comandos reproduzíveis. Inclua testes de API e navegador quando o produto tiver esses fluxos. Todos precisam passar para que o PR seja aberto. O container tem Node, Go, Python e Chromium; outras stacks usam uma imagem própria.</div>'+
    `<div id="checks">${(p.checks||[{name:'Testes unitários',kind:'unit',command:'',timeout_seconds:600}]).map(checkRow).join('')}</div><button type="button" id="add-check" class="btn small">${icon('plus')}Adicionar verificação</button>`+
    '<div class="form-section"><h3>Independência e capacidade</h3></div>'+area('Padrões de arquivos que o testador pode alterar (um por linha)','test_patterns',(p.test_patterns||['tests/**','test/**','**/*_test.go','**/*.test.*','**/*.spec.*']).join('\n'))+
    '<div class="form-grid">'+field('Demandas simultâneas','max_concurrent',p.max_concurrent||2,'','number')+field('Limite de ciclos de correção','max_iterations',p.max_iterations||3,'','number')+'</div>'+
    field('Tempo limite por etapa (minutos)','stage_timeout_minutes',p.stage_timeout_minutes||45,'','number')+
    routingFields(p.stage_harness)+`<label class="checkbox-label"><input type="checkbox" name="enabled" ${p.enabled!==false?'checked':''}>Produto ativo</label>`;
  formDialog(p.id?'Configurar produto':'Cadastrar produto','Defina uma vez o contexto que guiará todas as demandas.',body,async(fd,form)=>{
    const data=Object.fromEntries(fd);data.enabled=fd.has('enabled');data.stage_harness=routingData(fd);data.test_patterns=String(fd.get('test_patterns')).split('\n').map(x=>x.trim()).filter(Boolean);
    for(const k of ['max_concurrent','max_iterations','stage_timeout_minutes'])data[k]=Number(data[k]);
    data.checks=$$('.check-row',form).map(row=>({name:$('[name=check_name]',row).value,kind:$('[name=check_kind]',row).value,command:$('[name=check_command]',row).value,timeout_seconds:Number($('[name=check_timeout]',row).value)}));
    for(const k of Object.keys(data))if(k.startsWith('route_')||k.startsWith('check_'))delete data[k];
    await send('/products'+(p.id?'/'+p.id:''),data,p.id?'PUT':'POST');toast('Produto salvo.');
  });
  const bind=()=>$$('[data-remove-check]',modal).forEach(b=>b.onclick=()=>b.closest('.check-row').remove());
  $('#add-check').onclick=()=>{$('#checks').insertAdjacentHTML('beforeend',checkRow());bind()};bind();
  if(p.id)$('[name=repo_url]',modal).readOnly=true;
}
function agentForm(a={}){
  formDialog(a.id?'Configurar agente':'Cadastrar agente','Cada cadastro representa uma conta independente do seu time.',
    field('Nome da conta','name',a.name,'Ex.: Claude · Conta 2')+
    '<div class="form-grid">'+select('Harness','harness',[['claude','Claude Code'],['codex','Codex']],a.harness||'claude')+field('Modelo (opcional)','model',a.model,'Padrão do harness')+'</div>'+
    '<label class="field"><span>Funções disponíveis</span></label><div class="role-checks">'+Object.keys(stageNames).filter(s=>s!=='publish').map(s=>`<label class="checkbox-label"><input type="checkbox" name="role" value="${s}" ${!a.roles||a.roles.includes(s)?'checked':''}>${stageNames[s]}</label>`).join('')+'</div>'+
    '<div class="form-section"><h3>Autenticação da conta</h3></div><div id="auth-fields"></div>'+
    `<label class="checkbox-label"><input type="checkbox" name="enabled" ${a.enabled!==false?'checked':''}>Agente ativo</label>`,
    async fd=>{await send('/agents'+(a.id?'/'+a.id:''),{name:fd.get('name'),harness:fd.get('harness'),model:fd.get('model'),roles:fd.getAll('role'),auth_mode:fd.get('auth_mode'),credential:fd.get('credential'),enabled:fd.has('enabled')},a.id?'PUT':'POST');toast('Agente salvo.');});
  const authFields=()=>{
    const h=$('[name=harness]',modal).value;
    $('#auth-fields').innerHTML=select('Tipo de credencial','auth_mode',h==='claude'?[['claude_oauth','Token OAuth da assinatura'],['api_key','Chave de API']]:[['codex_auth_json','Sessão da assinatura (auth.json)'],['api_key','Chave de API']],a.harness===h?a.auth_mode:undefined)+
      `<div class="form-hint">${h==='claude'?'Gere um token com claude setup-token. Ele será injetado apenas na execução desta conta.':'Faça codex login --device-auth em um perfil dedicado e importe seu auth.json. O código exibido durante o login é temporário e não deve ser cadastrado como token. A sessão renovada será salva novamente no cofre.'}</div>`+
      area(a.credential_id?'Substituir credencial (vazio mantém a atual)':'Credencial','credential','','Token ou conteúdo completo do auth.json')+
      (h==='codex'?'<label class="field"><span>Importar auth.json do computador</span><input id="auth-file" type="file" accept=".json,application/json"><small>O arquivo será enviado ao cofre. O conteúdo não será exibido nas consultas.</small></label>':'');
    if($('#auth-file'))$('#auth-file').onchange=async e=>{const f=e.target.files[0];if(f&&f.size<=100000)$('[name=credential]',modal).value=await f.text();else toast('Selecione um JSON com até 100 KB.')};
  };
  $('[name=harness]',modal).onchange=authFields;authFields();
}
async function integrationsView(){
  $('#content').innerHTML=head('Integrações e acessos','Receba demandas dos seus sistemas e compartilhe acesso com seu time.')+
    `<div class="two-col"><section class="panel"><div class="panel-head"><h2>API de demandas</h2><span class="pill">REST · v1</span></div><div class="panel-body"><p class="small muted">Use uma chave com o papel “Produto e negócio”. A resposta contém o ID para consultar o andamento e o link do PR ao final.</p><pre id="api-example"></pre><p class="small muted">Envie Idempotency-Key para que uma repetição da mesma requisição não crie outra demanda.</p><pre>GET /api/v1/demands/{id}\nGET /api/v1/products\nPOST /api/v1/demands/{id}/pause\nPOST /api/v1/demands/{id}/retry\nPOST /api/v1/demands/{id}/cancel</pre></div></section><section class="panel"><div class="panel-head"><h2>Chaves de acesso</h2><button class="btn small" id="new-token">${icon('plus')}Criar acesso</button></div><div id="tokens-list" class="panel-body">Carregando…</div></section></div><div class="form-hint">O login da interface usa uma sessão protegida por cookie. Tokens de API e credenciais de harness têm funções diferentes: as contas dos agentes são cadastradas em “Agentes”.</div>`;
  $('#api-example').textContent='POST /api/v1/demands\nAuthorization: Bearer SUA_CHAVE\nIdempotency-Key: demanda-123\nContent-Type: application/json\n\n'+JSON.stringify({product_id:state.products[0]?.id||'ID_DO_PRODUTO',title:'Exportar relatório de vendas',description:'O time financeiro precisa baixar as vendas do período em CSV.',acceptance:'O CSV respeita os filtros e contém as mesmas informações da tela.',stage_harness:{analysis:'random',development:'claude',testing:'codex',review:'random'}},null,2);
  $('#new-token').onclick=()=>formDialog('Criar acesso','A chave será mostrada uma única vez.',field('Nome da pessoa ou integração','name','','Ex.: Integração do backlog')+select('Papel','role',[['requester','Produto e negócio — cria demandas'],['viewer','Consulta — acompanha demandas'],['admin','Administrador — configura o sistema']],'requester'),async fd=>{
    const data=await send('/tokens',Object.fromEntries(fd));
    setTimeout(()=>{formDialog('Guarde sua chave de acesso','Copie agora. Ela não poderá ser consultada novamente.',`<div class="form-hint">Compartilhe esta chave somente com a pessoa ou sistema de destino.</div>${area('Chave criada','new_token',data.token)}`,async()=>{},'Já guardei');$('[name=new_token]',modal).readOnly=true;},50);
  },'Criar chave');
  try{const tokens=await request('/tokens');if(!$('#tokens-list'))return;
    $('#tokens-list').innerHTML=tokens.map(t=>`<div class="principle">${icon('shield')}<div><strong>${esc(t.name)}</strong><p>${{admin:'Administrador',requester:'Produto e negócio',viewer:'Consulta'}[t.role]} · ${date(t.created_at)}</p></div>${t.id!==state.user.id?`<button class="btn text small danger" data-revoke="${t.id}">Revogar</button>`:''}</div>`).join('');
    $$('[data-revoke]').forEach(b=>b.onclick=async()=>{if(!confirm('Revogar este acesso e encerrar suas sessões?'))return;try{await request('/tokens/'+b.dataset.revoke,{method:'DELETE'});await refresh()}catch(e){toast(e.message)}});
  }catch(e){toast(e.message)}
}
window.addEventListener('hashchange',()=>refresh());
setInterval(()=>{if(!modal.open&&state.user&&!['INPUT','TEXTAREA','SELECT'].includes(document.activeElement?.tagName))refresh()},5000);
(async()=>{try{state.user=await request('/me');await refresh()}catch{loginView()}})();

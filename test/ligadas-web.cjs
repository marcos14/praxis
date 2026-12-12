// Demandas ligadas no painel (decisão 31, fase 5), num Chromium de verdade. Roda por
// test/ligadas-web.sh, que sobe o controlador de teste, cadastra o "Chat" com as fontes @api
// (recebe demandas) e @regras (só referência) e deixa três correções à espera da decisão sobre
// a demanda ligada: CRIAR e SEGUIR declararam mudança em @api, REFERENCIA em @regras.
const {chromium}=require('@playwright/test');
const assert=require('node:assert/strict');
let page;
(async()=>{
  const token=process.env.PRAXIS_QA_TOKEN,base=process.env.TEST_URL,telas=process.env.TELAS;
  const {CRIAR,REFERENCIA,SEGUIR}=process.env;
  const browser=await chromium.launch({headless:true,args:['--no-sandbox']});
  page=await browser.newPage({viewport:{width:1440,height:1000}});
  const errors=[];
  page.on('pageerror',e=>errors.push(e.message));
  // The 401 before the login and the 400 of the decision without text are expected answers.
  page.on('console',m=>{if(m.type()==='error'&&!m.text().startsWith('Failed to load resource'))errors.push(m.text())});
  const shot=async name=>{if(telas)await page.screenshot({path:`${telas}/${name}.png`,fullPage:true})};
  const api=async path=>{const r=await page.request.get(base+'/api/v1'+path);assert.equal(r.status(),200,path);return r.json()};
  await page.goto(base);
  await page.getByRole('button',{name:'Entrar com chave de acesso'}).click();
  await page.getByLabel('Chave de acesso',{exact:true}).fill(token);
  await page.getByRole('button',{name:'Entrar no espaço de trabalho'}).click();
  // Entering lands on Sua vez, the home page: the three wait for a decision, with the count in the
  // menu and the button of the band and of the list.
  await page.getByRole('heading',{level:1,name:'3 demandas esperam você'}).waitFor();
  assert.equal(await page.locator('#side [data-badge]').innerText(),'3');
  for(const id of [CRIAR,REFERENCIA,SEGUIR])assert.equal(await page.locator(`[data-group="you"] tr[data-card="${id}"] [data-decide]`).innerText(),'Decidir');
  // The decision is made on the page of the demand, in the block of the Agora tab; the panels of
  // the request are in the tab Pedido e proposta.
  const decision=page.locator('#decision');
  const tab=name=>page.locator('#tab-'+name).click();
  const toast=text=>page.locator('#toast').getByText(text).waitFor();
  // The board: the band "Sua vez" above the five lanes; a card opens its page by the title.
  const card=id=>page.locator(`#board-root [data-card="${id}"]`);
  const band=id=>page.locator('[data-section="band"]').locator(`[data-card="${id}"]`);
  const lane=(name,id)=>page.locator('.px-board .px-lane',{has:page.getByRole('heading',{name,exact:true})}).locator(`[data-card="${id}"]`);
  const openCard=id=>card(id).locator('[data-card-open]').click();
  // The band shows one row of cards (all of them are on Sua vez): at 1440 px the three fit in it.

  // The board: the three wait for a human in the band, amber, with the reason and the decision.
  await page.getByRole('link',{name:'Quadro',exact:true}).click();
  await page.locator('[data-section="band"] [data-card]').first().waitFor();
  assert.equal(await page.locator('[data-section="band"] [data-count]').innerText(),'3');
  for(const id of [CRIAR,REFERENCIA,SEGUIR]){
    await band(id).waitFor();
    await card(id).locator('.px-card__now',{hasText:'Decidir a demanda ligada'}).waitFor();
    assert.equal(await card(id).getByRole('img',{name:'Etapa 1 de 5: Análise'}).count(),1);
    assert.equal(await card(id).locator('[data-decide]').innerText(),'Decidir');
  }
  assert.match(await card(CRIAR).locator('.px-card__now').innerText(),/API de Webhooks \(@api\): Contrato para a demanda de origem/);
  assert.match(await card(REFERENCIA).locator('.px-card__now').innerText(),/só de referência/);
  await shot('ligadas-quadro-decidir');
  // The button of the card opens the decision over the board; "Decidir depois" goes back to the card.
  await card(CRIAR).locator('[data-decide]').click();
  await page.locator('dialog[open]').getByRole('heading',{name:'Decidir a demanda ligada'}).waitFor();
  assert.ok(page.url().endsWith('#/board'),'the decision left the board');
  await page.locator('dialog[open]').getByRole('button',{name:'Decidir depois'}).click();
  await page.locator('dialog[open]').waitFor({state:'detached'});
  assert.equal(await page.evaluate(()=>document.activeElement?.closest('[data-card]')?.dataset.card),CRIAR,'the focus did not go back to the card');

  // 1. Create the linked demand: the board card opens the page, whose next step leads to the
  // decision in Agora, choosing its kind.
  await openCard(CRIAR);
  await page.waitForURL('**/#/demands/'+CRIAR);
  await decision.getByRole('heading',{name:'Decidir a demanda ligada'}).waitFor();
  await decision.getByText('Criar contrato.txt na raiz do repositório. [criar-arquivo:contrato.txt]').waitFor();
  assert.equal(await page.locator('#more-menu [data-act$="_link"]').count(),0,'decision among the other actions');
  await tab('pedido');
  const section=page.locator('#link-panel');
  assert.match(await section.innerText(),/AGUARDANDO DECISÃO/);
  await section.getByText('Criar contrato.txt na raiz do repositório. [criar-arquivo:contrato.txt]').waitFor();
  await page.locator('#next-step').getByRole('button',{name:'Criar demanda ligada'}).click();
  await decision.getByText('No produto API de Webhooks, no Backlog.').waitFor();
  assert.equal(await decision.locator('input[name=choice][value=create]').isChecked(),true,'the next step marks its option');
  // The kind is required: without it the form is not sent.
  await decision.getByRole('button',{name:'Criar demanda ligada'}).click();
  assert.equal(await decision.getByLabel('Tipo da demanda ligada').evaluate(s=>s.validity.valueMissing),true);
  await decision.getByLabel('Tipo da demanda ligada').selectOption('bug');
  await shot('ligadas-criar');
  await decision.getByRole('button',{name:'Criar demanda ligada'}).click();
  await toast('Demanda ligada criada no produto API de Webhooks.');
  // The page: waiting for the linked PR, with the linked demand named.
  await decision.waitFor({state:'detached'});
  await page.locator('#next-step').getByText('Esperando o PR da demanda ligada “Contrato para a demanda de origem” (API de Webhooks)').waitFor();
  const origin=(await api('/demands/'+CRIAR)).demand;
  const linkedID=origin.link.decision.demand_id;
  assert.equal(origin.link.decision.kind,'bug');
  assert.equal(origin.status,'queued');
  assert.equal(origin.stage,'development');
  await tab('pedido');
  await section.getByText('Esperando a demanda ligada: esta demanda só entra em desenvolvimento quando a ligada tiver PR aberto.').waitFor();
  await section.locator(`a[href="#/demands/${linkedID}"]`).first().waitFor();

  // The board: the origin waits in the queue of development, saying for what; the linked demand
  // shows where it came from.
  await page.getByRole('link',{name:'Quadro',exact:true}).click();
  await lane('Desenvolvimento',CRIAR).locator('.px-card__now',{hasText:'Esperando a demanda ligada'}).waitFor();
  await card(CRIAR).getByText('Começa quando a ligada tiver PR aberto').waitFor();
  await card(linkedID).locator('.px-tag',{hasText:'Demanda ligada'}).waitFor();
  await shot('ligadas-quadro-esperando');

  // 2. Both pages show the link; the linked one carries the contract in its request.
  await page.goto(base+'/#/demands/'+CRIAR+'/pedido');
  const panel=page.locator('#link-panel');
  await panel.getByText('ESPERANDO A LIGADA').waitFor();
  await panel.getByText('Criada por').waitFor();
  assert.match(await panel.innerText(),/Correção \(bug\)/);
  await shot('ligadas-origem');
  await panel.locator(`a[href="#/demands/${linkedID}"]`).click();
  await page.waitForURL('**/#/demands/'+linkedID);
  await page.locator('#facts').getByText('Demanda de origem',{exact:true}).waitFor();
  await tab('pedido');
  await page.locator('#link-panel').getByText('Demanda de origem',{exact:true}).waitFor();
  await page.locator('#request-panel').getByText('CONTRATO (o que precisa existir neste produto)').first().waitFor();
  await page.locator('#link-panel').locator(`a[href="#/demands/${CRIAR}"]`).waitFor();
  assert.equal(await page.locator('#link-panel [data-link]').count(),0,'decision offered on the linked demand');
  await shot('ligadas-ligada');

  // 3. A reference-only product: only going on without it, with a required text. The button of the
  // panel leads to the decision in Agora.
  await page.goto(base+'/#/demands/'+REFERENCIA+'/pedido');
  const ref=page.locator('#link-panel');
  await ref.getByText('AGUARDANDO DECISÃO').waitFor();
  await ref.getByText('Esse produto é só de referência').waitFor();
  assert.equal(await ref.getByRole('button',{name:'Criar demanda ligada'}).count(),0);
  await ref.getByRole('button',{name:'Seguir sem ela'}).click();
  await decision.getByRole('heading',{name:'Decidir a demanda ligada'}).waitFor();
  assert.ok(page.url().endsWith('/#/demands/'+REFERENCIA),'the decision is in Agora');
  const text=decision.getByLabel('Por que seguir sem ela? (orientação para as etapas)');
  await decision.getByRole('button',{name:'Seguir sem ela'}).click();
  assert.equal(await text.evaluate(t=>t.validity.valueMissing),true,'empty text sent');
  await text.fill('   ');
  await decision.getByRole('button',{name:'Seguir sem ela'}).click();
  await decision.locator('[data-decision-error]').getByText('explique a decisão').waitFor();
  await text.fill('As regras de imposto não mudam: use a alíquota que já existe.');
  await decision.getByRole('button',{name:'Seguir sem ela'}).click();
  await toast('A demanda segue sem a demanda ligada.');
  await decision.waitFor({state:'detached'});
  await tab('pedido');
  await ref.getByText('SEM DEMANDA LIGADA').waitFor();
  await ref.getByText('As regras de imposto não mudam: use a alíquota que já existe.').waitFor();
  await shot('ligadas-seguir-pagina');
  const skipped=(await api('/demands/'+REFERENCIA)).demand;
  assert.equal(skipped.link.decision.action,'skipped');
  assert.match(skipped.human_notes.at(-1).text,/use a alíquota que já existe/);

  // 4. Going on without it from the board: the card opens the page, the next step marks the option.
  await page.getByRole('link',{name:'Quadro',exact:true}).click();
  await openCard(SEGUIR);
  await page.locator('#next-step').getByRole('button',{name:'Seguir sem ela'}).click();
  await decision.getByLabel('Por que seguir sem ela? (orientação para as etapas)').fill('O rastreio já vem no campo situacao.');
  await decision.getByRole('button',{name:'Seguir sem ela'}).click();
  await toast('A demanda segue sem a demanda ligada.');
  await decision.waitFor({state:'detached'});
  await tab('pedido');
  await page.locator('#link-panel').getByText('SEM DEMANDA LIGADA').waitFor();
  assert.equal((await api('/demands/'+SEGUIR)).demand.link.decision.text,'O rastreio já vem no campo situacao.');

  // The origin keeps waiting while the linked demand runs (and stops at the publication: no forge).
  for(let i=0;i<150;i++){
    const l=(await api('/demands/'+linkedID)).demand;
    if(l.stage==='publish'||l.status==='failed')break;
    await page.waitForTimeout(2000);
  }
  const still=(await api('/demands/'+CRIAR)).demand;
  assert.equal(still.status,'queued');
  assert.equal((await api('/demands/'+CRIAR)).runs.length,1,'origin ran before the linked PR');
  await page.getByRole('link',{name:'Quadro',exact:true}).click();
  await page.reload();
  await lane('Desenvolvimento',CRIAR).locator('.px-card__now',{hasText:'Esperando a demanda ligada'}).waitFor();
  await shot('ligadas-quadro-ligada-parada');

  assert.deepEqual(errors,[]);
  await browser.close();
  console.log('PASS: decisão sobre a demanda ligada na página, a partir do card do quadro (criar escolhendo o tipo, seguir sem ela) e do painel do pedido (seguir sem ela, texto obrigatório; produto só referência só oferece seguir), ligação nas duas demandas e espera pelo PR da ligada no quadro.');
})().catch(async e=>{
  console.error(e.stack);
  if(page&&process.env.TELAS)await page.screenshot({path:process.env.TELAS+'/falha.png',fullPage:true}).catch(()=>{});
  process.exit(1);
});

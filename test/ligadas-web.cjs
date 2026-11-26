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
  await page.getByRole('heading',{name:'Seu time de agentes, em movimento.'}).waitFor();
  const dialog=page.locator('dialog');
  const toast=text=>page.locator('#toast').getByText(text).waitFor();
  const card=id=>page.locator(`[data-card="${id}"]`);
  const column=(name,id)=>page.locator('.board-col',{has:page.getByRole('heading',{name,exact:true})}).locator(`[data-card="${id}"]`);

  // The board: the three wait for a human in the analysis column, amber, with the reason.
  await page.getByRole('link',{name:'Quadro',exact:true}).click();
  for(const id of [CRIAR,REFERENCIA,SEGUIR]){
    await column('Análise de produto',id).waitFor();
    await card(id).locator('.tag.approval',{hasText:'Decidir a demanda ligada'}).waitFor();
    await card(id).getByText('Aguardando decisão humana').waitFor();
  }
  assert.match(await card(CRIAR).locator('.kc-reason').innerText(),/API de Webhooks \(@api\): Contrato para a demanda de origem/);
  assert.match(await card(REFERENCIA).locator('.kc-reason').innerText(),/só de referência/);
  await shot('ligadas-quadro-decidir');

  // 1. Create the linked demand from the board card, choosing its kind.
  await card(CRIAR).click();
  const section=dialog.locator('.card-section',{hasText:'Demanda ligada'});
  await section.waitFor();
  assert.match(await section.innerText(),/AGUARDANDO DECISÃO/);
  await dialog.getByText('Criar contrato.txt na raiz do repositório. [criar-arquivo:contrato.txt]').first().waitFor();
  assert.equal(await dialog.locator('.card-actions [data-act$="_link"]').count(),0,'decision buttons among the generic actions');
  await dialog.getByRole('button',{name:'Criar demanda ligada'}).click();
  await dialog.getByRole('heading',{name:'Criar a demanda ligada'}).waitFor();
  await dialog.getByText('No produto API de Webhooks, no Backlog.').waitFor();
  // The kind is required: without it the form is not sent.
  await dialog.getByRole('button',{name:'Criar demanda ligada'}).click();
  assert.equal(await dialog.getByLabel('Tipo da demanda ligada').evaluate(s=>s.validity.valueMissing),true);
  await dialog.getByLabel('Tipo da demanda ligada').selectOption('bug');
  await shot('ligadas-criar');
  await dialog.getByRole('button',{name:'Criar demanda ligada'}).click();
  await toast('Demanda ligada criada no produto API de Webhooks.');
  // Back to the card: waiting for the linked PR, with the linked demand named.
  await dialog.getByText('Esperando a demanda ligada: esta demanda só entra em desenvolvimento quando a ligada tiver PR aberto.').waitFor();
  const origin=(await api('/demands/'+CRIAR)).demand;
  const linkedID=origin.link.decision.demand_id;
  assert.equal(origin.link.decision.kind,'bug');
  assert.equal(origin.status,'queued');
  assert.equal(origin.stage,'development');
  await dialog.locator(`a[href="#/demands/${linkedID}"]`).first().waitFor();
  await page.keyboard.press('Escape');

  // The board: the origin waits for development with the tag and the note; the linked demand
  // shows where it came from.
  await column('Aguardando desenvolvimento',CRIAR).locator('.tag',{hasText:'Esperando a demanda ligada'}).waitFor();
  await card(CRIAR).getByText('Esperando o PR da ligada').waitFor();
  await card(linkedID).locator('.tag',{hasText:'Demanda ligada'}).waitFor();
  await shot('ligadas-quadro-esperando');
  await card(CRIAR).click();
  await dialog.locator('.banner',{hasText:'Esperando a demanda ligada: o desenvolvimento só começa quando “Contrato para a demanda de origem” (API de Webhooks) tiver PR aberto.'}).waitFor();
  await page.keyboard.press('Escape');

  // 2. Both pages show the link; the linked one carries the contract in its request.
  await page.goto(base+'/#/demands/'+CRIAR);
  const panel=page.locator('#link-panel');
  await panel.getByText('ESPERANDO A LIGADA').waitFor();
  await panel.getByText('Criada por').waitFor();
  assert.match(await panel.innerText(),/Correção \(bug\)/);
  await shot('ligadas-origem');
  await panel.locator(`a[href="#/demands/${linkedID}"]`).click();
  await page.waitForURL('**/#/demands/'+linkedID);
  await page.locator('#link-panel').getByText('Demanda de origem',{exact:true}).waitFor();
  await page.getByText('CONTRATO (o que precisa existir neste produto)').first().waitFor();
  await page.locator('#link-panel').locator(`a[href="#/demands/${CRIAR}"]`).waitFor();
  assert.equal(await page.locator('#link-panel [data-link]').count(),0,'decision offered on the linked demand');
  await shot('ligadas-ligada');

  // 3. A reference-only product: on the page, only going on without it, with a required text.
  await page.goto(base+'/#/demands/'+REFERENCIA);
  const ref=page.locator('#link-panel');
  await ref.getByText('AGUARDANDO DECISÃO').waitFor();
  await ref.getByText('Esse produto é só de referência').waitFor();
  assert.equal(await ref.getByRole('button',{name:'Criar demanda ligada'}).count(),0);
  await ref.getByRole('button',{name:'Seguir sem ela'}).click();
  await dialog.getByRole('heading',{name:'Seguir sem a demanda ligada'}).waitFor();
  const text=dialog.getByLabel('Por que seguir sem ela? (orientação para as etapas)');
  await dialog.getByRole('button',{name:'Seguir sem ela'}).click();
  assert.equal(await text.evaluate(t=>t.validity.valueMissing),true,'empty text sent');
  await text.fill('   ');
  await dialog.getByRole('button',{name:'Seguir sem ela'}).click();
  await dialog.locator('#form-error').getByText('explique a decisão').waitFor();
  await text.fill('As regras de imposto não mudam: use a alíquota que já existe.');
  await dialog.getByRole('button',{name:'Seguir sem ela'}).click();
  await toast('A demanda segue sem a demanda ligada.');
  await ref.getByText('SEM DEMANDA LIGADA').waitFor();
  await ref.getByText('As regras de imposto não mudam: use a alíquota que já existe.').waitFor();
  await shot('ligadas-seguir-pagina');
  const skipped=(await api('/demands/'+REFERENCIA)).demand;
  assert.equal(skipped.link.decision.action,'skipped');
  assert.match(skipped.human_notes.at(-1).text,/use a alíquota que já existe/);

  // 4. Going on without it from the board card.
  await page.getByRole('link',{name:'Quadro',exact:true}).click();
  await card(SEGUIR).click();
  await dialog.getByRole('button',{name:'Seguir sem ela'}).click();
  await dialog.getByLabel('Por que seguir sem ela? (orientação para as etapas)').fill('O rastreio já vem no campo situacao.');
  await dialog.getByRole('button',{name:'Seguir sem ela'}).click();
  await toast('A demanda segue sem a demanda ligada.');
  await dialog.locator('.card-section',{hasText:'SEM DEMANDA LIGADA'}).waitFor();
  await page.keyboard.press('Escape');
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
  await page.reload();
  await column('Aguardando desenvolvimento',CRIAR).locator('.tag',{hasText:'Esperando a demanda ligada'}).waitFor();
  await shot('ligadas-quadro-ligada-parada');

  assert.deepEqual(errors,[]);
  await browser.close();
  console.log('PASS: decisão sobre a demanda ligada no card (criar escolhendo o tipo, seguir sem ela) e na página (seguir sem ela, texto obrigatório; produto só referência só oferece seguir), ligação nas duas demandas e espera pelo PR da ligada no quadro.');
})().catch(async e=>{
  console.error(e.stack);
  if(page&&process.env.TELAS)await page.screenshot({path:process.env.TELAS+'/falha.png',fullPage:true}).catch(()=>{});
  process.exit(1);
});

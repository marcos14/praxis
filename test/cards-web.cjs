// Importação de cards do Azure DevOps no painel (decisão 32), num Chromium de verdade. Roda por
// test/cards-web.sh, que sobe o Azure de mentira (cards 1695 e 1696 em New, 1697 em Done), o
// controlador de teste e o produto "Loja" (Azure, com token) e o "Site" (GitHub).
const {chromium}=require('@playwright/test');
const assert=require('node:assert/strict');
let page;
(async()=>{
  const token=process.env.PRAXIS_QA_TOKEN,base=process.env.TEST_URL,telas=process.env.TELAS;
  const {AZURE,LOJA}=process.env;
  const browser=await chromium.launch({headless:true,args:['--no-sandbox']});
  page=await browser.newPage({viewport:{width:1440,height:1000}});
  const errors=[];
  page.on('pageerror',e=>errors.push(e.message));
  // The 401 before the login and the refusals of the filter are expected answers.
  page.on('console',m=>{if(m.type()==='error'&&!m.text().startsWith('Failed to load resource'))errors.push(m.text())});
  const shot=async name=>{if(telas)await page.screenshot({path:`${telas}/${name}.png`,fullPage:true})};
  const api=async path=>{const r=await page.request.get(base+'/api/v1'+path);assert.equal(r.status(),200,path);return r.json()};
  await page.goto(base);
  await page.getByRole('button',{name:'Entrar com chave de acesso'}).click();
  await page.getByLabel('Chave de acesso',{exact:true}).fill(token);
  await page.getByRole('button',{name:'Entrar no espaço de trabalho'}).click();
  // Entering lands on Sua vez, the home page; with no demand yet nothing waits for a person.
  await page.getByRole('heading',{level:1,name:'Nada depende de você agora'}).waitFor();
  const dialog=page.locator('#modal');
  const toast=text=>page.locator('#toast').getByText(text).waitFor();
  const row=id=>dialog.locator(`tr[data-card="${id}"]`);

  // 1. From the demands page: only the Azure product is offered.
  await page.getByRole('link',{name:'Demandas',exact:true}).click();
  await page.getByRole('button',{name:'Importar cards'}).click();
  await dialog.getByRole('heading',{name:'Importar cards do Azure DevOps'}).waitFor();
  assert.deepEqual(await dialog.getByLabel('Produto').locator('option').allInnerTexts(),['Loja']);
  // Importing before listing says what is missing.
  await dialog.getByRole('button',{name:'Importar selecionados'}).click();
  await dialog.getByText('Liste os cards e selecione ao menos um.').waitFor();
  // An address of another organization is refused: the token of the product does not go there.
  await dialog.getByLabel('Filtro (opcional)').fill('https://evil.example/acme/Loja/_boards/board/t/Dev%20N3/Backlog%20items');
  await dialog.getByRole('button',{name:'Listar cards'}).click();
  await dialog.getByText('o filtro precisa ser um endereço de '+AZURE).waitFor();
  // The board of a team with a field filter: only the two cards in New.
  await dialog.getByLabel('Filtro (opcional)').fill(AZURE+'/Loja/_boards/board/t/Dev%20N3/Backlog%20items?System.State=New');
  await dialog.getByRole('button',{name:'Listar cards'}).click();
  await dialog.getByText('2 card(s), 2 ainda sem demanda.').waitFor();
  assert.equal(await dialog.locator('tr[data-card]').count(),2);
  assert.match(await row(1695).innerText(),/1695\s+Bug\s+Total do pedido ignora o desconto\s+New/);
  assert.equal(await row(1695).locator('[data-kind]').inputValue(),'bug');
  assert.equal(await row(1696).locator('[data-kind]').inputValue(),'improvement');
  assert.equal(await row(1695).getByRole('link',{name:'1695'}).getAttribute('href'),AZURE+'/Loja/_workitems/edit/1695');
  await dialog.getByLabel('Selecionar todos os que ainda não são demandas').check();
  // The N3 board holds fixes whatever the work item type: one choice for the selected ones.
  await dialog.getByLabel('Tipo para os selecionados').selectOption('bug');
  assert.equal(await row(1696).locator('[data-kind]').inputValue(),'bug');
  await row(1696).locator('[data-kind]').selectOption('improvement');
  assert.equal(await dialog.getByLabel('Criar em espera: nenhum agente começa até alguém liberar no quadro').isChecked(),true);
  await shot('cards-listados');
  await dialog.getByRole('button',{name:'Importar selecionados'}).click();
  await toast('2 demanda(s) criada(s). Libere no quadro quando quiser iniciar.');
  // The list opens in "Sua vez"; created on hold, the two are in "Na fila", and "Todas" has every one.
  await page.getByRole('tab',{name:/^Todas/}).click();
  await page.getByRole('link',{name:'Total do pedido ignora o desconto'}).waitFor();
  await page.locator('#ltab-fila [data-count]').getByText('2',{exact:true}).waitFor();
  await page.getByRole('link',{name:'Exportar as vendas em CSV'}).waitFor();
  let demands=await api('/demands');
  assert.equal(demands.length,2);
  const bug=demands.find(d=>d.external.id===1695),pbi=demands.find(d=>d.external.id===1696);
  assert.equal(bug.kind,'bug');assert.equal(pbi.kind,'improvement');
  assert.equal(bug.status,'paused');assert.equal(bug.product_id,LOJA);
  assert.equal(bug.description,'O total do pedido ignora o desconto do cliente.\n\n- Pedido com desconto de 10%\n- Total sai cheio\n\nPassos para reproduzir:\nAbrir o pedido 10\n\nConferir o total');
  assert.equal(bug.acceptance,'Total = itens - desconto.');
  assert.equal(bug.external.url,AZURE+'/Loja/_workitems/edit/1695');

  // 2. The demand says where it came from.
  await page.getByRole('link',{name:'Total do pedido ignora o desconto'}).click();
  await page.getByRole('link',{name:'Card 1695 do Azure DevOps'}).waitFor();
  assert.equal(await page.getByRole('link',{name:'Card 1695 do Azure DevOps'}).getAttribute('href'),AZURE+'/Loja/_workitems/edit/1695');
  await shot('cards-demanda-origem');

  // 3. From the product: without a filter every card comes, and the imported ones cannot be chosen.
  await page.getByRole('link',{name:'Produtos',exact:true}).click();
  await page.getByRole('heading',{name:'Loja',exact:true}).waitFor();
  assert.equal(await page.getByRole('button',{name:'Importar cards'}).count(),1,'only the Azure product imports cards');
  await page.getByRole('button',{name:'Importar cards'}).click();
  await dialog.getByRole('button',{name:'Listar cards'}).click();
  await dialog.getByText('3 card(s), 1 ainda sem demanda.').waitFor();
  assert.equal(await row(1695).locator('[data-pick]').isDisabled(),true);
  assert.match(await row(1695).innerText(),/Já é a demanda .* Pausada · Loja[\s\S]*Já importado/);
  assert.equal(await row(1697).locator('[data-pick]').isDisabled(),false);
  await dialog.getByLabel('Selecionar todos os que ainda não são demandas').check();
  assert.equal(await row(1695).locator('[data-pick]').isChecked(),false);
  await shot('cards-ja-importados');
  await dialog.getByLabel('Criar em espera: nenhum agente começa até alguém liberar no quadro').uncheck();
  await dialog.getByRole('button',{name:'Importar selecionados'}).click();
  await toast('1 demanda(s) criada(s).');
  demands=await api('/demands');
  assert.equal(demands.length,3);
  const third=demands.find(d=>d.external.id===1697);
  assert.equal(third.status,'queued');assert.equal(third.description,'Mostrar o saldo de cada filial.');

  // 4. Card numbers as the filter; a cancelled demand lets its card in again.
  const cancel=await page.request.post(base+'/api/v1/demands/'+third.id+'/cancel',{headers:{Origin:base}});
  assert.equal(cancel.status(),200,await cancel.text());
  await page.getByRole('button',{name:'Importar cards'}).click();
  await dialog.getByLabel('Filtro (opcional)').fill('1697, 1695 9999');
  await dialog.getByRole('button',{name:'Listar cards'}).click();
  await dialog.getByText('2 card(s), 1 ainda sem demanda.').waitFor();
  assert.match(await row(1697).innerText(),/Importação anterior cancelada:/);
  await row(1697).locator('[data-pick]').check();
  await dialog.getByRole('button',{name:'Importar selecionados'}).click();
  await toast('1 demanda(s) criada(s). Libere no quadro quando quiser iniciar.');
  demands=await api('/demands');
  assert.equal(demands.filter(d=>d.external.id===1697).length,2);
  assert.equal(demands.length,4);

  assert.deepEqual(errors,[]);
  await browser.close();
  console.log('cards-web: ok');
})().catch(async e=>{console.error(e);try{if(process.env.TELAS&&page)await page.screenshot({path:process.env.TELAS+'/cards-falha.png',fullPage:true})}catch{}process.exit(1)});

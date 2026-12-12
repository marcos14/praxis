// Fontes de consulta no painel (decisão 31, fase 2), num Chromium de verdade. Roda por
// test/fontes-web.sh, que sobe o controlador de teste e cadastra o produto "ERP Web" (slug
// erp-web) com as fontes @erp (sempre), @api e @chat (quando pedidas), o produto @outro (só
// referência, fora da lista) e três agentes com o harness falso.
const {chromium}=require('@playwright/test');
const assert=require('node:assert/strict');
let page;
(async()=>{
  const token=process.env.PRAXIS_QA_TOKEN,base=process.env.TEST_URL,telas=process.env.TELAS;
  const browser=await chromium.launch({headless:true,args:['--no-sandbox']});
  page=await browser.newPage({viewport:{width:1440,height:1000}});
  const errors=[];
  page.on('pageerror',e=>errors.push(e.message));
  // The 401 before the login and the 400 of the refused mentions are expected answers.
  page.on('console',m=>{if(m.type()==='error'&&!m.text().startsWith('Failed to load resource'))errors.push(m.text())});
  const shot=async name=>{if(telas)await page.screenshot({path:`${telas}/${name}.png`,fullPage:true})};
  const api=async path=>{const r=await page.request.get(base+'/api/v1'+path);assert.equal(r.status(),200,path);return r.json()};
  const products=await (async()=>{
    await page.goto(base);
    await page.getByRole('button',{name:'Entrar com chave de acesso'}).click();
    await page.getByLabel('Chave de acesso',{exact:true}).fill(token);
    await page.getByRole('button',{name:'Entrar no espaço de trabalho'}).click();
    // Entering lands on Sua vez, the home page; with no demand yet nothing waits for a person.
    await page.getByRole('heading',{level:1,name:'Nada depende de você agora'}).waitFor();
    return api('/products');
  })();
  const id=slug=>products.find(p=>p.slug===slug).id;
  // The modal of forms; a confirmation opens over it in #ask.
  const dialog=page.locator('#modal');
  const menu=page.locator('.mention-menu:not([hidden])');
  const options=()=>menu.getByRole('option').allInnerTexts();
  const activeOption=()=>menu.locator('[aria-selected=true] strong').innerText();
  const preview=page.locator('[data-mention-preview]');
  // The lines of a source list wrap: none is wider than the list (the purpose and "Incluída por"
  // were cut when a nested span took the nowrap of the right column).
  const wraps=async root=>assert.deepEqual(await page.locator(root+' .att-files').evaluateAll(ls=>ls.filter(l=>l.scrollWidth>l.clientWidth+1).map(l=>l.innerText.slice(0,60))),[],root);
  const previewRow=slug=>preview.locator('li',{hasText:'@'+slug+' ·'});

  // Creation: the preview before any mention, then the autocomplete by keyboard.
  await page.getByRole('link',{name:'Demandas',exact:true}).click();
  await page.getByRole('button',{name:'Nova demanda',exact:true}).first().click();
  assert.equal(await page.getByLabel('Produto',{exact:true}).inputValue(),id('erp-web'),'only the product that receives demands is offered');
  await page.getByLabel('Tipo da demanda',{exact:true}).selectOption('bug');
  await page.getByLabel('ID interno',{exact:true}).fill('F-1');
  assert.match(await previewRow('erp').innerText(),/sempre/);
  assert.match(await previewRow('api').innerText(),/quando pedida: não recebe/);
  assert.match(await previewRow('chat').innerText(),/quando pedida: não recebe/);

  // By name: the accessible name of a field wrapped by its label includes the text typed in it.
  const title=dialog.locator('[name=title]'),description=dialog.locator('[name=description]'),acceptance=dialog.locator('[name=acceptance]');
  await description.click();
  await page.keyboard.type('Regra em @');
  await menu.waitFor();
  assert.deepEqual((await options()).map(o=>o.split('\n')[0]),['@erp','@api','@chat']);
  assert.match((await options())[1],/quando pedida/);
  assert.equal(await activeOption(),'@erp');
  assert.equal(await description.getAttribute('aria-expanded'),'true');
  for(const [key,want] of [['ArrowDown','@api'],['ArrowDown','@chat'],['ArrowDown','@erp'],['ArrowUp','@chat'],['ArrowUp','@api']]){
    await page.keyboard.press(key);
    assert.equal(await activeOption(),want,key);
  }
  await page.keyboard.press('Enter');
  await menu.waitFor({state:'hidden'});
  assert.equal(await description.inputValue(),'Regra em @api ');
  assert.equal(await description.getAttribute('aria-expanded'),'false');
  assert.match(await previewRow('api').innerText(),/mencionada no pedido/);

  // Escape closes the list without closing the dialog; typing again reopens it, filtered.
  await page.keyboard.type('e @');
  await menu.waitFor();
  await page.keyboard.press('Escape');
  await menu.waitFor({state:'hidden'});
  assert.ok(await dialog.isVisible(),'Escape in the list closed the dialog');
  assert.equal(await description.inputValue(),'Regra em @api e @');
  await page.keyboard.type('ch');
  await menu.waitFor();
  assert.deepEqual((await options()).map(o=>o.split('\n')[0]),['@chat']);
  await shot('fontes-autocompletar');
  // Mouse: the option is chosen by a click, and the focus stays in the field.
  await menu.getByRole('option',{name:/@chat/}).click();
  await menu.waitFor({state:'hidden'});
  assert.equal(await description.inputValue(),'Regra em @api e @chat ');
  assert.equal(await page.evaluate(()=>document.activeElement?.name),'description');
  assert.match(await previewRow('chat').innerText(),/mencionada no pedido/);

  // Enter in the title (a single-line input) chooses instead of submitting the form.
  await title.click();
  await page.keyboard.type('Somar com @er');
  await menu.waitFor();
  assert.deepEqual((await options()).map(o=>o.split('\n')[0]),['@erp']);
  await page.keyboard.press('Enter');
  await menu.waitFor({state:'hidden'});
  assert.ok(await dialog.isVisible(),'Enter in the title submitted the form');
  assert.equal(await title.inputValue(),'Somar com @erp ');
  // Tab chooses too, and the focus does not leave the field.
  await acceptance.click();
  await page.keyboard.type('Confere com @a');
  await menu.waitFor();
  await page.keyboard.press('Tab');
  await menu.waitFor({state:'hidden'});
  assert.equal(await acceptance.inputValue(),'Confere com @api ');
  assert.equal(await page.evaluate(()=>document.activeElement?.name),'acceptance');
  // Not a mention: an e-mail and a domain.
  await page.keyboard.type('fale com ana@api.com e veja @api.com');
  assert.ok(await menu.isHidden());

  // A product outside the list: warned in the preview, refused by the server with a clear error.
  await page.keyboard.type(' e @outro');
  assert.ok(await menu.isHidden(),'a product outside the list offered');
  await preview.getByText('@outro não é fonte de consulta deste produto').waitFor();
  await page.getByRole('button',{name:'Enviar para o time'}).click();
  await page.locator('#form-error').getByText('não é fonte de consulta do produto ERP Web').waitFor();
  assert.match(await page.locator('#form-error').innerText(),/@outro \(Outro sistema\).*@erp.*@api.*@chat|@outro \(Outro sistema\)/);
  assert.ok(await dialog.isVisible());
  await shot('fontes-mencao-recusada');
  await acceptance.fill('Confere com @api e o total bate.');
  assert.equal(await preview.locator('.form-error').count(),0);
  await page.getByText('Criar em espera',{exact:false}).click();
  await page.getByRole('button',{name:'Enviar para o time'}).click();
  await dialog.waitFor({state:'hidden'});
  await page.getByRole('heading',{name:'Somar com @erp'}).waitFor();
  const backlog=page.url().split('/').at(-1);
  let d=(await api('/demands/'+backlog)).demand;
  assert.deepEqual((d.mentions||[]).map(m=>m.slug).sort(),['api','chat','erp']);
  await shot('fontes-demanda-backlog');

  // Edit in the Backlog: the board card opens the page, whose "Mais ações" edits; the autocomplete
  // in the edit form, a refused mention.
  await page.getByRole('link',{name:'Quadro',exact:true}).click();
  await page.locator(`[data-card="${backlog}"] [data-card-open]`).click();
  await page.waitForURL('**/#/demands/'+backlog);
  await page.getByRole('button',{name:'Mais ações',exact:true}).click();
  await page.getByRole('menuitem',{name:'Editar pedido',exact:true}).click();
  const editDescription=description;
  assert.match(await previewRow('chat').innerText(),/mencionada no pedido/);
  await editDescription.fill('');
  await editDescription.click();
  await page.keyboard.type('Regra em @');
  await menu.waitFor();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Enter');
  assert.equal(await editDescription.inputValue(),'Regra em @api ');
  assert.match(await previewRow('chat').innerText(),/quando pedida: não recebe/);
  const editTitle=title;
  await editTitle.fill('Somar com @erp e @outro');
  await page.getByRole('button',{name:'Salvar pedido'}).click();
  await page.locator('#form-error').getByText('não é fonte de consulta do produto ERP Web').waitFor();
  await editTitle.fill('Somar com @erp');
  await page.getByRole('button',{name:'Salvar pedido'}).click();
  await page.locator('#toast').getByText('Pedido atualizado.').waitFor();
  d=(await api('/demands/'+backlog)).demand;
  assert.deepEqual((d.mentions||[]).map(m=>m.slug).sort(),['api','erp']);
  assert.equal(d.title,'Somar com @erp');
  await dialog.waitFor({state:'hidden'});
  await page.locator('#tab-pedido').click();
  await page.locator('#request-panel').getByText('Regra em @api').waitFor();

  // A demand that leaves the Backlog without mentions: it receives only @erp; a human includes
  // @api in the sources panel of the page and @chat from "Mais ações". The page of a demand has a
  // second link "Demandas" (back to the list): the one of the menu.
  await page.locator('nav').getByRole('link',{name:'Demandas',exact:true}).click();
  await page.getByRole('button',{name:'Nova demanda',exact:true}).first().click();
  await page.getByLabel('Tipo da demanda',{exact:true}).selectOption('bug');
  await page.getByLabel('ID interno',{exact:true}).fill('F-2');
  await title.fill('Dividir valores');
  await description.fill('Dividir dois valores.');
  await page.getByRole('button',{name:'Enviar para o time'}).click();
  await dialog.waitFor({state:'hidden'});
  await page.getByRole('heading',{name:'Dividir valores'}).waitFor();
  const flowing=page.url().split('/').at(-1);
  // Including a source resumes the demand stopped at the publication (no Git credential): it
  // waits until it stops there again with the sources expected.
  const settled=async(slugs)=>{
    for(let i=0;i<120;i++){
      d=(await api('/demands/'+flowing)).demand;
      if(d.stage==='publish'&&d.status==='failed'&&d.sources.map(s=>s.slug).sort().join()===slugs.join())return d;
      await page.waitForTimeout(1000);
    }
    throw new Error('a demanda não chegou ao bloqueio da publicação com as fontes '+slugs+': '+d.stage+' / '+d.status+' / '+(d.sources||[]).map(s=>s.slug)+' / '+(d.error||''));
  };
  d=await settled(['erp']);
  assert.deepEqual(d.sources.map(s=>s.slug),['erp']);
  await page.goto(base+'/#/demands/'+flowing+'/pedido');
  await page.reload();
  const panel=page.locator('#sources-panel');
  await panel.waitFor();
  await panel.getByText('Quando pedidas, não entregues').waitFor();
  assert.match(await panel.innerText(),/main @ [0-9a-f]{12}/);
  await shot('fontes-pagina-antes');
  await panel.locator('li',{hasText:'Backend de API'}).getByRole('button',{name:'Incluir'}).click();
  const ask=page.locator('#ask');
  await ask.getByRole('heading',{name:/^Incluir a fonte @api/}).waitFor();
  await ask.getByRole('button',{name:'Incluir fonte',exact:true}).click();
  await page.locator('#toast').getByText('Fonte incluída.').waitFor();
  await page.locator('#sources-panel li',{hasText:'Backend de API'}).getByText(/Incluída por/).waitFor();
  d=await settled(['api','erp']);
  await wraps('#sources-panel');
  assert.deepEqual(d.included_sources.map(s=>s.product_id),[id('api')]);
  await shot('fontes-pagina-incluida');

  await page.getByRole('link',{name:'Quadro',exact:true}).click();
  await page.locator(`[data-card="${flowing}"] [data-card-open]`).click();
  await page.waitForURL('**/#/demands/'+flowing);
  await page.getByRole('button',{name:'Mais ações',exact:true}).click();
  await page.getByRole('menuitem',{name:'Incluir fonte',exact:true}).click();
  const choice=page.getByLabel('Fonte',{exact:true});
  assert.deepEqual(await choice.locator('option').allInnerTexts(),['@chat · Chat de atendimento']);
  await page.getByRole('button',{name:'Incluir fonte'}).click();
  await page.locator('#modal').waitFor({state:'hidden'});
  await page.locator('#toast').getByText('Fonte incluída.').waitFor();
  d=await settled(['api','chat','erp']);
  const events=(await api('/demands/'+flowing)).events.filter(e=>e.kind==='source_included');
  assert.equal(events.length,2);
  await page.locator('#tab-pedido').click();
  await page.locator('#sources-panel li',{hasText:'Chat de atendimento'}).getByText(/Incluída por/).waitFor();
  await wraps('#sources-panel');
  await shot('fontes-mais-acoes');

  // Phase 4: a source of compilation in the product form. The use shows the path, forces
  // "always", and a path of the platform is refused with the reason; the card of the product, the
  // preview of a new demand and the page of a demand that left the Backlog say the use.
  for(let i=0;i<3&&await page.locator('dialog[open]').count();i++)await page.keyboard.press('Escape');
  await page.locator('dialog[open]').waitFor({state:'detached'});
  await page.getByRole('link',{name:'Produtos',exact:true}).click();
  await page.locator(`[data-edit-product="${id('erp-web')}"]`).click();
  await page.getByRole('button',{name:'Adicionar fonte'}).click();
  const row=dialog.locator('.source-row').last();
  await row.locator('[name=source_product]').selectOption(id('outro'));
  assert.ok(await row.locator('.source-path').isHidden(),'path shown for a source of consultation');
  await row.locator('[name=source_mode]').selectOption('on_demand');
  await row.getByLabel('Uso',{exact:true}).selectOption('build');
  assert.ok(await row.locator('.source-path').isVisible(),'path hidden for a source of compilation');
  assert.equal(await row.locator('[name=source_mode]').inputValue(),'always');
  assert.ok(await row.locator('[name=source_mode] option[value=on_demand]').isDisabled());
  await row.locator('[name=source_purpose]').fill('Componentes que o build usa');
  await row.locator('[name=source_path]').fill('../fontes');
  await shot('fontes-compilacao-cadastro');
  await page.getByRole('button',{name:'Salvar',exact:true}).click();
  await page.locator('#form-error').getByText('pasta da plataforma ou do sistema: fontes').waitFor();
  await row.locator('[name=source_path]').fill('..\\outro-comum');
  await page.getByRole('button',{name:'Salvar',exact:true}).click();
  await page.locator('#toast').getByText('Produto salvo.').waitFor();
  const saved=(await api('/products')).find(p=>p.slug==='erp-web');
  const build=saved.sources.find(s=>s.product_id===id('outro'));
  assert.deepEqual([build.use,build.path,build.mode],['build','../outro-comum','always']);
  await page.locator('.resource-card',{hasText:'ERP Web'}).getByText('outro (compilação em ../outro-comum)').waitFor();
  // Editing again shows the saved path.
  await page.locator(`[data-edit-product="${id('erp-web')}"]`).click();
  assert.equal(await dialog.locator('.source-row').last().locator('[name=source_path]').inputValue(),'../outro-comum');
  await page.keyboard.press('Escape');
  await dialog.waitFor({state:'hidden'});

  await page.getByRole('link',{name:'Demandas',exact:true}).click();
  await page.getByRole('button',{name:'Nova demanda',exact:true}).first().click();
  await page.getByLabel('Tipo da demanda',{exact:true}).selectOption('bug');
  await page.getByLabel('ID interno',{exact:true}).fill('F-3');
  assert.match(await previewRow('outro').innerText(),/sempre \(compilação\)/);
  await title.fill('Multiplicar valores');
  await description.fill('Multiplicar dois valores.');
  await page.getByRole('button',{name:'Enviar para o time'}).click();
  await dialog.waitFor({state:'hidden'});
  await page.getByRole('heading',{name:'Multiplicar valores'}).waitFor();
  const compiled=page.url().split('/').at(-1);
  for(let i=0;i<120;i++){
    d=(await api('/demands/'+compiled)).demand;
    if(d.stage==='publish'&&d.status==='failed')break;
    await page.waitForTimeout(1000);
  }
  assert.equal(d.stage,'publish',d.status+' '+(d.error||''));
  const frozenBuild=d.sources.find(s=>s.slug==='outro');
  assert.deepEqual([frozenBuild.use,frozenBuild.path],['build','../outro-comum']);
  const testing=(await api('/demands/'+compiled)).runs.find(r=>r.stage==='testing');
  assert.ok(testing.checks.every(c=>c.passed),'gates of the demand with a source of compilation');
  await page.goto(base+'/#/demands/'+compiled+'/pedido');
  await page.reload();
  const buildPanel=page.locator('#sources-panel');
  await buildPanel.locator('li',{hasText:'Outro sistema'}).getByText('Compilação em ../outro-comum: também nas verificações automáticas').waitFor();
  await buildPanel.getByText('as de compilação ficam no caminho que o projeto espera').waitFor();
  await wraps('#sources-panel');
  await shot('fontes-compilacao-demanda');

  assert.deepEqual(errors,[]);
  await browser.close();
  console.log('PASS: autocompletar do @ (setas, Enter, Tab, Esc, mouse), prévia, menção recusada na criação e na edição, edição no Backlog, inclusão de fonte no painel da página e em "Mais ações" (o card do quadro abre a página), fonte de compilação no cadastro, no card do produto, na prévia e na página da demanda.');
})().catch(async e=>{
  console.error(e.stack);
  if(page&&process.env.TELAS)await page.screenshot({path:process.env.TELAS+'/falha.png',fullPage:true}).catch(()=>{});
  process.exit(1);
});

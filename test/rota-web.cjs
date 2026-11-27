// Direção humana de uma demanda no painel (decisão 33), num Chromium de verdade. Roda por
// test/rota-web.sh, que sobe o controlador de teste e deixa três correções do produto "Loja":
// A em espera no Backlog, B parada na publicação (sem provedor de PR) e C em espera no Backlog.
const {chromium}=require('@playwright/test');
const assert=require('node:assert/strict');
let page;
(async()=>{
  const token=process.env.PRAXIS_QA_TOKEN,base=process.env.TEST_URL,telas=process.env.TELAS;
  const {A,B,C}=process.env;
  const browser=await chromium.launch({headless:true,args:['--no-sandbox']});
  page=await browser.newPage({viewport:{width:1440,height:1000}});
  const errors=[];
  page.on('pageerror',e=>errors.push(e.message));
  page.on('console',m=>{if(m.type()==='error'&&!m.text().startsWith('Failed to load resource'))errors.push(m.text())});
  const shot=async name=>{if(telas)await page.screenshot({path:`${telas}/${name}.png`,fullPage:true})};
  const api=async path=>{const r=await page.request.get(base+'/api/v1'+path);assert.equal(r.status(),200,path);return r.json()};
  const until=async(id,ok,what)=>{
    for(let i=0;i<150;i++){const d=await api('/demands/'+id);if(ok(d.demand,d))return d;await page.waitForTimeout(2000);}
    throw new Error('esperou demais: '+what);
  };
  await page.goto(base);
  await page.getByRole('button',{name:'Entrar com chave de acesso'}).click();
  await page.getByLabel('Chave de acesso',{exact:true}).fill(token);
  await page.getByRole('button',{name:'Entrar no espaço de trabalho'}).click();
  await page.getByRole('heading',{name:'Seu time de agentes, em movimento.'}).waitFor();
  const dialog=page.locator('dialog');
  const toast=text=>page.locator('#toast').getByText(text).waitFor();
  const card=id=>page.locator(`[data-card="${id}"]`);
  const column=(name,id)=>page.locator('.board-col',{has:page.getByRole('heading',{name,exact:true})}).locator(`[data-card="${id}"]`);
  // The move form: column and the required text.
  const move=async(to,text)=>{
    await dialog.getByLabel('Para qual coluna?',{exact:true}).selectOption(to);
    const submit=dialog.getByRole('button',{name:'Mover card',exact:true});
    await submit.click();
    assert.equal(await dialog.getByLabel('Por quê, e o que testar',{exact:true}).evaluate(e=>e.validity.valueMissing),true,'moved without a text');
    await dialog.getByLabel('Por quê, e o que testar',{exact:true}).fill(text);
    await submit.click();
  };

  // A: from the Backlog to done, on the card. Nothing was committed: closed at once.
  await page.getByRole('link',{name:'Quadro',exact:true}).click();
  await column('Backlog',A).click();
  await dialog.getByRole('button',{name:'Mover card',exact:true}).click();
  await move('done','Será resolvida fora da plataforma.');
  await toast('Card movido para Concluída.');
  const a=(await api('/demands/'+A)).demand;
  assert.equal(a.status,'closed');
  assert.equal(a.moves[0].to,'done');
  await page.keyboard.press('Escape');
  await page.reload();
  await column('Pronto',A).waitFor();
  await shot('rota-quadro-concluida');

  // B: stopped at the publication. Guide and resume on the demand page.
  await page.goto(base+'/#/demands/'+B);
  await page.getByRole('button',{name:'Orientar e retomar',exact:true}).click();
  await dialog.getByLabel('Orientação para o agente',{exact:true}).fill('A impressora física não existe na VM: aceite o PDF do Microsoft Print to PDF como evidência.');
  await shot('rota-orientar');
  await dialog.getByRole('button',{name:'Orientar e retomar',exact:true}).click();
  await toast('Orientação registrada; demanda retomada.');
  let b=(await api('/demands/'+B));
  assert.equal(b.demand.human_notes.length,1);
  assert.ok(b.events.some(e=>e.kind==='guided'&&e.message.includes('Microsoft Print to PDF')));
  b=await until(B,d=>d.status==='failed','a publicação de B falhar de novo');
  assert.equal(b.demand.stage,'publish');
  // Then moved to done: the branch is pushed without a PR.
  await page.reload();
  await page.getByRole('button',{name:'Mover card',exact:true}).click();
  await move('done','Homologação feita pelo time; o desenvolvimento continua fora.');
  await toast('Card movido para Concluída.');
  b=await until(B,d=>d.status==='closed','B concluída sem PR');
  assert.equal(b.demand.branch,'hotfix/T_B-2');
  assert.equal(b.demand.pr_url||'','');
  assert.ok(b.events.some(e=>e.kind==='closed'&&e.message.includes('hotfix/T_B-2')));
  await page.reload();
  await page.getByText('Concluída sem PR').first().waitFor();
  assert.equal(await page.getByRole('button',{name:'Mover card',exact:true}).count(),0);
  await shot('rota-pagina-concluida');

  // C: moved to testing with the scenario, without development. The fake tester finds no sum:
  // the demand stops in testing for a human, never back to development on its own.
  await page.getByRole('link',{name:'Quadro',exact:true}).click();
  await column('Backlog',C).click();
  await dialog.getByRole('button',{name:'Mover card',exact:true}).click();
  await move('testing','Testar só o cenário da soma de 2 e 3.');
  await toast('Card movido; a demanda entra na fila.');
  const c=await until(C,d=>d.status==='failed','o teste de C terminar');
  assert.equal(c.demand.stage,'testing');
  assert.ok(c.runs.every(r=>r.stage==='testing'),'C ran another stage');
  await page.keyboard.press('Escape');
  await page.reload();
  await column('Testando',C).click();
  await dialog.getByRole('button',{name:'Orientar e retomar',exact:true}).waitFor();
  await shot('rota-teste-parado');

  assert.deepEqual(errors,[]);
  await browser.close();
  console.log('PASS: mover para Concluída pelo card e pela página (sem PR, branch publicada quando há alterações), orientar e retomar pela página, mover para Testes sem desenvolvimento (reprovada, para à espera de um humano).');
})().catch(async e=>{
  console.error(e.stack);
  if(page&&process.env.TELAS)await page.screenshot({path:process.env.TELAS+'/falha.png',fullPage:true}).catch(()=>{});
  process.exit(1);
});

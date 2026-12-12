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
  // Entering lands on Sua vez, the home page: A and C wait on hold (nobody's move), B stopped at the
  // publication waits for a person, in the group "Paradas".
  await page.getByRole('heading',{level:1,name:'1 demanda espera você'}).waitFor();
  await page.locator(`[data-group="fail"] tr[data-card="${B}"]`).waitFor();
  assert.equal(await page.locator('#you-main tr[data-card]').count(),1);
  const dialog=page.locator('#modal');
  // A board card opens the page of the demand: moving is in "Mais ações", a decision in Agora.
  const decision=page.locator('#decision');
  const moreMove=async()=>{
    await page.getByRole('button',{name:'Mais ações',exact:true}).click();
    await page.getByRole('menuitem',{name:'Mover card',exact:true}).click();
  };
  const toast=text=>page.locator('#toast').getByText(text).waitFor();
  // The board: the band "Sua vez" above the five lanes, the closed ones under "Mostrar encerradas";
  // the title of a card is the link to its page.
  const lane=(name,id)=>page.locator('.px-board .px-lane',{has:page.getByRole('heading',{name,exact:true})}).locator(`[data-card="${id}"]`);
  const band=id=>page.locator('[data-section="band"]').locator(`[data-card="${id}"]`);
  const closed=id=>page.locator('[data-section="closed"]').locator(`[data-card="${id}"]`);
  const open=card=>card.locator('[data-card-open]').click();
  // The move form: column and the required text.
  const move=async(to,text)=>{
    await dialog.getByLabel('Para qual coluna?',{exact:true}).selectOption(to);
    const submit=dialog.getByRole('button',{name:'Mover card',exact:true});
    await submit.click();
    assert.equal(await dialog.getByLabel('Por quê, e o que testar',{exact:true}).evaluate(e=>e.validity.valueMissing),true,'moved without a text');
    await dialog.getByLabel('Por quê, e o que testar',{exact:true}).fill(text);
    await submit.click();
  };

  // A: from the Backlog to done, from the board. Nothing was committed: closed at once.
  await page.getByRole('link',{name:'Quadro',exact:true}).click();
  // On hold in the Backlog: in the queue of the lane Análise.
  await open(lane('Análise',A));
  await page.waitForURL('**/#/demands/'+A);
  await moreMove();
  await move('done','Será resolvida fora da plataforma.');
  await toast('Card movido para Concluída.');
  const a=(await api('/demands/'+A)).demand;
  assert.equal(a.status,'closed');
  assert.equal(a.moves[0].to,'done');
  await page.getByRole('link',{name:'Quadro',exact:true}).click();
  await page.reload();
  // Closed without a PR: out of the lanes, only under "Mostrar encerradas".
  await page.locator('[data-lane="publish"]').waitFor();
  assert.equal(await page.locator(`#board-root [data-card="${A}"]`).count(),0,'a closed demand in the lanes');
  await page.getByLabel('Mostrar encerradas',{exact:true}).check();
  await closed(A).getByText('Concluída sem PR').waitFor();
  await shot('rota-quadro-concluida');

  // B: stopped at the publication. Guide and resume on the demand page: the next step leads to the
  // decision in Agora, with why it stopped.
  await page.goto(base+'/#/demands/'+B);
  await page.locator('#next-step').getByRole('button',{name:'Orientar e retomar',exact:true}).click();
  await decision.getByText('Por que parou').waitFor();
  await decision.getByLabel('Orientação para o agente',{exact:true}).fill('A impressora física não existe na VM: aceite o PDF do Microsoft Print to PDF como evidência.');
  await shot('rota-orientar');
  await decision.getByRole('button',{name:'Orientar e retomar',exact:true}).click();
  await toast('Orientação registrada; demanda retomada.');
  let b=(await api('/demands/'+B));
  assert.equal(b.demand.human_notes.length,1);
  assert.ok(b.events.some(e=>e.kind==='guided'&&e.message.includes('Microsoft Print to PDF')));
  b=await until(B,d=>d.status==='failed','a publicação de B falhar de novo');
  assert.equal(b.demand.stage,'publish');
  // Then moved to done: the branch is pushed without a PR.
  await page.reload();
  // On the page, moving the card is not the next step: it is in "Mais ações".
  await moreMove();
  await move('done','Homologação feita pelo time; o desenvolvimento continua fora.');
  await toast('Card movido para Concluída.');
  b=await until(B,d=>d.status==='closed','B concluída sem PR');
  assert.equal(b.demand.branch,'hotfix/T_B-2');
  assert.equal(b.demand.pr_url||'','');
  assert.ok(b.events.some(e=>e.kind==='closed'&&e.message.includes('hotfix/T_B-2')));
  await page.reload();
  await page.getByText('Concluída sem PR').first().waitFor();
  // Closed, the demand allows no action: no "Mais ações" and no "Mover card".
  assert.equal(await page.getByRole('button',{name:'Mais ações',exact:true}).count(),0);
  assert.equal(await page.getByRole('menuitem',{name:'Mover card',exact:true}).count(),0);
  await shot('rota-pagina-concluida');

  // C: moved to testing with the scenario, without development. The fake tester finds no sum:
  // the demand stops in testing for a human, never back to development on its own.
  await page.getByRole('link',{name:'Quadro',exact:true}).click();
  await open(lane('Análise',C));
  await page.waitForURL('**/#/demands/'+C);
  await moreMove();
  await move('testing','Testar só o cenário da soma de 2 e 3.');
  await toast('Card movido; a demanda entra na fila.');
  const c=await until(C,d=>d.status==='failed','o teste de C terminar');
  assert.equal(c.demand.stage,'testing');
  assert.ok(c.runs.every(r=>r.stage==='testing'),'C ran another stage');
  await page.getByRole('link',{name:'Quadro',exact:true}).click();
  await page.reload();
  // Stopped for a human: in the band "Sua vez", at the stage of the tests.
  await band(C).getByRole('img',{name:'Etapa 3 de 5: Testes'}).waitFor();
  await open(band(C));
  await page.locator('#next-step').getByRole('button',{name:'Orientar e retomar',exact:true}).waitFor();
  await decision.getByRole('button',{name:'Orientar e retomar',exact:true}).waitFor();
  await shot('rota-teste-parado');

  assert.deepEqual(errors,[]);
  await browser.close();
  console.log('PASS: mover para Concluída a partir do quadro (o card abre a página) e pela página (sem PR, branch publicada quando há alterações), orientar e retomar pela página, mover para Testes sem desenvolvimento (reprovada, para à espera de um humano).');
})().catch(async e=>{
  console.error(e.stack);
  if(page&&process.env.TELAS)await page.screenshot({path:process.env.TELAS+'/falha.png',fullPage:true}).catch(()=>{});
  process.exit(1);
});

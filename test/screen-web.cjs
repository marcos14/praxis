// Browser side of the real browser-screen test (TestScreenRealBrowser in internal/api): logs in
// with the viewer key, waits for the navigation gate of the web product in Equipe, opens
// "Ver tela", captures the live browser in the panel, sends input from the panel (which must
// change nothing), and captures the end of the execution. Captures and metricas.json go to <out>.
//
//   npm install --prefix <pasta> playwright-core
//   NODE_PATH=<pasta>/node_modules CHROME=<chrome.exe> node test/screen-web.cjs <data> <url> <out>
const {chromium} = require('playwright-core');
const fs = require('node:fs');
const path = require('node:path');
const [data, base, out] = process.argv.slice(2);
fs.mkdirSync(out, {recursive: true});
const sleep = ms => new Promise(r => setTimeout(r, ms));
const log = (...a) => console.log(new Date().toISOString().slice(11, 23), ...a);
const chrome = process.env.CHROME || 'C:/Program Files/Google/Chrome/Application/chrome.exe';
const notes = {frames: 0};

async function waitFor(fn, ms, what) {
  const end = Date.now() + ms;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) throw new Error('tempo esgotado: ' + what);
    await sleep(500);
  }
}
const api = (page, p) => page.evaluate(async p => (await fetch('/api/v1' + p)).json(), p);

(async () => {
  const token = await waitFor(async () => fs.readFileSync(path.join(data, 'viewer-token.txt'), 'utf8').trim(), 120000, 'chave do viewer');
  const browser = await chromium.launch({executablePath: chrome, headless: true});
  const page = await browser.newPage({viewport: {width: 1440, height: 900}});
  const errors = [];
  page.on('pageerror', e => errors.push(e.message));
  page.on('response', r => { if (r.url().includes('/frame?') && r.status() === 200) notes.frames++; });
  await page.goto(base);
  await page.getByRole('button', {name: 'Entrar com chave de acesso'}).click();
  await page.getByLabel('Chave de acesso', {exact: true}).fill(token);
  await page.getByRole('button', {name: 'Entrar no espaço de trabalho'}).click();
  // Entering lands on Sua vez, the home page, whose title counts what waits for a person.
  await page.getByRole('heading', {level: 1, name: /^(Nada depende de você agora|\d+ demandas? esperam? você)$/}).waitFor();
  await page.goto(base + '/#/team');

  // The tester's stage runs navegar too: its screen shows the browser before the gate.
  const stage = await waitFor(async () => (await api(page, '/team')).agents.find(a => a.screen && a.stage === 'testing'), 20 * 60000, 'tela da etapa de testes');
  notes.stage_screen = stage.screen;
  log('tela da etapa', JSON.stringify(stage.screen));
  const gate = await waitFor(async () => (await api(page, '/team')).gates.find(g => g.screen), 20 * 60000, 'tela do gate');
  notes.gate_screen = gate.screen;
  log('tela do gate', JSON.stringify(gate.screen));
  const button = page.locator('.team-card.gate [data-screen]').first();
  await button.waitFor({timeout: 15000});
  await page.screenshot({path: path.join(out, '01-time-gate-com-ver-tela.png')});
  await button.click();
  await page.locator('#screen-canvas').waitFor();
  notes.title = await page.locator('#modal-title').textContent();
  notes.only = await page.locator('.screen-only').textContent();
  notes.first_state = await page.locator('#screen-state').textContent();
  await page.screenshot({path: path.join(out, '02-modal-aguardando.png')});
  await waitFor(async () => await page.locator('#screen-state').isHidden(), 120000, 'primeiro quadro');
  await sleep(2500);
  await page.screenshot({path: path.join(out, '03-tela-do-navegador-no-painel.png')});
  await sleep(2500);
  await page.screenshot({path: path.join(out, '04-tela-do-navegador-no-painel.png')});

  // Input from the panel reaches nothing: there is no route nor message for it.
  const box = await page.locator('#screen-canvas').boundingBox();
  for (const [fx, fy] of [[.3, .3], [.5, .5], [.8, .2]]) await page.mouse.click(box.x + box.width * fx, box.y + box.height * fy);
  await page.keyboard.type('entrada-pelo-painel');
  notes.input_probes = await page.evaluate(async id => {
    const res = {};
    for (const m of ['POST', 'PUT']) res[m] = (await fetch('/api/v1/screens/' + id + '/frame', {method: m, body: 'x'})).status;
    return res;
  }, gate.screen.id);
  log('entrada pelo painel', JSON.stringify(notes.input_probes));

  await waitFor(async () => (await page.locator('.screen-state.ended').count()) > 0, 15 * 60000, 'fim do gate');
  notes.end_state = await page.locator('#screen-state').textContent();
  await page.screenshot({path: path.join(out, '05-execucao-encerrada.png')});
  notes.errors = errors;
  fs.writeFileSync(path.join(out, 'metricas.json'), JSON.stringify(notes, null, 2));
  log('resumo', JSON.stringify(notes));
  await browser.close();
})().catch(e => { console.error(e); process.exit(1); });

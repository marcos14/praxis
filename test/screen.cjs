// Browser side of the real screen test (TestScreenRealVM in internal/api): logs in with the
// viewer key, finds "Ver tela" in Equipe, Quadro (card and card dialog) and the demand page,
// watches the VM, sends input from the panel (clicks, typing, wheel, POST/PUT with RFB input,
// a WebSocket), then the positive control straight on the VM's VNC port (test/rawvnc.cjs),
// a phone viewport and the end of the execution. Captures and metricas.json go to <out>.
//
//   npm install --prefix <pasta> playwright-core
//   NODE_PATH=<pasta>/node_modules CHROME=<chrome.exe> node test/screen.cjs <data> <url> <out>
//
// Expected: the gate output (data/gate-output.txt) counts only the positive control.
const {chromium} = require('playwright-core');
const fs = require('node:fs');
const path = require('node:path');
const {execFile, execFileSync} = require('node:child_process');
const [data, base, out] = process.argv.slice(2);
fs.mkdirSync(out, {recursive: true});
const sleep = ms => new Promise(r => setTimeout(r, ms));
const log = (...a) => console.log(new Date().toISOString().slice(11, 23), ...a);
const run = (cmd, args) => new Promise((ok, fail) => execFile(cmd, args, (err, stdout) => err ? fail(err) : ok(stdout.toString())));
const chrome = process.env.CHROME || 'C:/Program Files/Google/Chrome/Application/chrome.exe';
const frames = [], notes = {};

async function waitFor(fn, ms, what) {
  const end = Date.now() + ms;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) throw new Error('tempo esgotado: ' + what);
    await sleep(1000);
  }
}
async function login(page, token) {
  await page.goto(base);
  await page.getByRole('button', {name: 'Entrar com chave de acesso'}).click();
  await page.getByLabel('Chave de acesso', {exact: true}).fill(token);
  await page.getByRole('button', {name: 'Entrar no espaço de trabalho'}).click();
  // Entering lands on Sua vez, the home page, whose title counts what waits for a person.
  await page.getByRole('heading', {level: 1, name: /^(Nada depende de você agora|\d+ demandas? esperam? você)$/}).waitFor();
}
const api = (page, p) => page.evaluate(async p => (await fetch('/api/v1' + p)).json(), p);
const shot = async (page, name) => {
  const before = Date.now();
  await page.screenshot({path: path.join(out, name)});
  notes.shots = {...notes.shots, [name]: new Date((before + Date.now()) / 2).toISOString()};
};
// CPU seconds and memory of the controller process of the test (go test binary).
async function controller() {
  try {
    const o = (await run('powershell', ['-NoProfile', '-Command', "Get-Process api.test -ErrorAction Stop | Select-Object -First 1 | ForEach-Object { '{0} {1}' -f $_.CPU, $_.WorkingSet64 }"])).trim().split(' ');
    return {cpu: Number(o[0].replace(',', '.')), mem: Math.round(Number(o[1]) / 1048576)};
  } catch { return null; }
}
async function cpuOver(seconds) {
  const a = await controller(), start = Date.now(), n = frames.length;
  await sleep(seconds * 1000);
  const b = await controller(), got = frames.slice(n).filter(f => f.status === 200);
  return {seconds, cpu_percent: a && b ? +((b.cpu - a.cpu) / ((Date.now() - start) / 1000) * 100).toFixed(1) : null, mem_mb: b?.mem, frames: got.length, kb_per_s: Math.round(got.reduce((s, f) => s + f.size, 0) / 1024 / seconds)};
}

(async () => {
  const token = await waitFor(async () => fs.readFileSync(path.join(data, 'viewer-token.txt'), 'utf8').trim(), 120000, 'chave do viewer');
  const browser = await chromium.launch({executablePath: chrome, headless: true});
  const page = await browser.newPage({viewport: {width: 1440, height: 900}});
  const errors = [];
  page.on('pageerror', e => errors.push(e.message));
  page.on('requestfinished', async req => {
    if (!req.url().includes('/frame?')) return;
    const res = await req.response(), t = req.timing();
    frames.push({at: Date.now(), status: res.status(), size: Number((await res.allHeaders())['content-length'] || 0), ms: Math.round(t.responseEnd)});
  });
  await login(page, token);
  await page.goto(base + '/#/team');
  const team = await waitFor(async () => { const t = await api(page, '/team'); return t.agents.some(a => a.screen) && t; }, 40 * 60000, 'tela em /team');
  const agent = team.agents.find(a => a.screen), demandID = agent.demand.id, screenID = agent.screen.id;
  log('tela disponível', JSON.stringify(agent.screen));
  await page.getByRole('button', {name: 'Ver tela'}).first().waitFor({timeout: 15000});
  await shot(page, '01-time-com-ver-tela.png');
  notes.board_screen = (await api(page, '/board')).cards.find(c => c.id === demandID).holder?.screen?.id === screenID;
  notes.detail_screen = (await api(page, '/demands/' + demandID)).screen?.id === screenID;
  await page.goto(base + '/#/demands/' + demandID);
  await page.locator('[data-screen]').first().waitFor({timeout: 20000});
  await page.screenshot({path: path.join(out, '03-detalhe-com-ver-tela.png'), fullPage: true});

  // Quadro: the button inside the card opens the screen, not the page of the demand; then the card
  // opens the page, whose button opens the screen again.
  await page.goto(base + '/#/board');
  const cardButton = page.locator(`[data-card="${demandID}"] [data-screen]`);
  await cardButton.waitFor({timeout: 15000});
  await page.evaluate(id => document.querySelector(`[data-card="${id}"]`).scrollIntoView({inline: 'center', block: 'nearest'}), demandID);
  await shot(page, '02-quadro-com-ver-tela.png');
  await cardButton.click();
  await page.locator('#screen-canvas').waitFor();
  notes.first_state = await page.locator('#screen-state').textContent();
  if (!page.url().endsWith('#/board')) throw new Error('o card abriu a página junto com a tela');
  await shot(page, '04-modal-vm-iniciando.png');
  await waitFor(async () => await page.locator('#screen-state').isHidden(), 10 * 60000, 'primeiro quadro');
  await shot(page, '05-modal-boot-windows.png');
  await page.locator('[data-dismiss]').first().click();
  await page.locator(`[data-card="${demandID}"] h3`).click();
  await page.waitForURL('**/#/demands/' + demandID);
  await page.locator('[data-screen]:visible').first().click();
  await page.locator('#screen-canvas').waitFor();
  log('card abre a página, e a tela abre dela ok');

  await waitFor(async () => (await api(page, '/team')).gates.some(g => (g.lines || []).some(l => l.includes('janela aberta'))), 20 * 60000, 'janela do gate');
  await waitFor(async () => await page.locator('#screen-state').isHidden(), 30000, 'quadro');
  await sleep(4000);
  for (const n of [1, 2, 3]) { await shot(page, `06-tela-da-vm-no-painel-${n}.png`); await sleep(1500); }
  notes.watching = await cpuOver(30);

  // Input from the panel: clicks, typing, wheel, a POST/PUT with RFB input and a WebSocket.
  const box = await page.locator('#screen-canvas').boundingBox();
  for (const [fx, fy] of [[.5, .5], [.3, .4], [.7, .6], [.5, .2], [.2, .8]]) await page.mouse.click(box.x + box.width * fx, box.y + box.height * fy);
  await page.mouse.dblclick(box.x + box.width / 2, box.y + box.height / 2);
  await page.keyboard.type('entrada-pelo-painel');
  await page.keyboard.press('Enter');
  await page.mouse.wheel(0, 300);
  notes.input_probes = await page.evaluate(async id => {
    const out = {}, rfb = new Uint8Array([4, 1, 0, 0, 0, 0, 0, 0x61, 5, 1, 0, 10, 0, 10]);
    for (const m of ['POST', 'PUT']) for (const p of ['/frame', '/input', '']) out[m + ' ' + (p || '/')] = (await fetch('/api/v1/screens/' + id + p, {method: m, body: rfb})).status;
    out.websocket = await new Promise(ok => { const ws = new WebSocket(location.origin.replace('http', 'ws') + '/api/v1/screens/' + id + '/frame'); ws.onopen = () => { ok('aberto'); ws.close(); }; ws.onerror = () => ok('recusado'); setTimeout(() => ok('sem resposta'), 5000); });
    return out;
  }, screenID);
  log('entrada pelo painel', JSON.stringify(notes.input_probes));
  await sleep(4000);
  await shot(page, '07-apos-entrada-pelo-painel.png');

  // Positive control straight on the VNC port of the VM, bypassing the controller.
  const name = (await run('docker', ['ps', '--filter', 'name=vm-check', '--format', '{{.Names}}'])).split('\n').find(n => n.includes('-tela'));
  const port = (await run('docker', ['port', name, '5900/tcp'])).trim().split('\n')[0];
  notes.vm = {container: name, vnc_published: port, stats: (await run('docker', ['stats', '--no-stream', '--format', '{{.CPUPerc}} {{.MemUsage}}', name])).trim()};
  notes.positive_control = JSON.parse(await run('node', [path.join(__dirname, 'rawvnc.cjs'), port, 'vnc']));
  log('controle positivo', JSON.stringify(notes.positive_control));
  await sleep(3000);
  await shot(page, '08-controle-positivo-direto-no-vnc.png');

  // Nobody watching: the controller closes the VNC connection after 20 s.
  await page.locator('[data-dismiss]').first().click();
  await sleep(25000);
  notes.idle = await cpuOver(30);

  const phone = await browser.newPage({viewport: {width: 390, height: 844}, isMobile: true, hasTouch: true, deviceScaleFactor: 2});
  await login(phone, token);
  await phone.goto(base + '/#/team');
  await phone.getByRole('button', {name: 'Ver tela'}).first().click();
  await waitFor(async () => await phone.locator('#screen-state').isHidden(), 30000, 'quadro no celular');
  await sleep(1500);
  await phone.screenshot({path: path.join(out, '09-celular.png')});
  await phone.close();

  await page.goto(base + '/#/team');
  await page.getByRole('button', {name: 'Ver tela'}).first().click();
  log('aguardando o fim do gate');
  await waitFor(async () => (await page.locator('.screen-state.ended').count()) > 0, 30 * 60000, 'fim');
  await shot(page, '10-execucao-encerrada.png');
  const ok = frames.filter(f => f.status === 200), q = a => { a = [...a].sort((x, y) => x - y); return {p50: a[a.length >> 1], p90: a[Math.floor(a.length * .9)], max: a[a.length - 1]}; };
  const gaps = ok.slice(1).map((f, i) => f.at - ok[i].at);
  notes.frames = {ok: ok.length, unchanged_204: frames.filter(f => f.status === 204).length, kb: q(ok.map(f => Math.round(f.size / 1024))), request_ms: q(ok.map(f => f.ms)), interval_ms: q(gaps)};
  notes.errors = errors;
  fs.writeFileSync(path.join(out, 'metricas.json'), JSON.stringify(notes, null, 2));
  log('resumo', JSON.stringify(notes));
  await browser.close();
})().catch(e => { console.error(e); process.exit(1); });

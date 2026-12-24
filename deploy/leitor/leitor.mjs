#!/usr/bin/env node
// leitor: reads a public page, or a PDF, with the browser installed in the machine of the stage
// (decision 115). It is the second way of the deep triage: for the page the web tools of the
// harness cannot open (certificate chain, a page that only exists after its scripts run) and for
// the document in PDF. It only reads: it opens an address and writes what the page shows. It fills
// no form, clicks nothing, keeps no profile and saves no file but the PDF it was asked for.
// No dependency: it drives the browser by its debugging port with what Node already has.
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import dns from 'node:dns/promises';
import net from 'node:net';
import {spawn, spawnSync} from 'node:child_process';
import {fileURLToPath} from 'node:url';

const win = process.platform === 'win32';
const here = path.dirname(fileURLToPath(import.meta.url));
const usage = `leitor: lê uma página pública ou um PDF com o navegador da máquina. Só leitura.

  node leitor.mjs pagina <endereço> [--saida <arquivo.txt>] [--captura <arquivo.png>] [--espera <segundos>]
      Abre a página, espera ela terminar de montar e grava o texto que ela mostra e os links.
  node leitor.mjs pdf <endereço ou arquivo.pdf> [--paginas 1-10] [--pasta <pasta>] [--espera <segundos>]
      Baixa o PDF pelo navegador e converte as páginas pedidas em imagens, para ler uma a uma.
      Sem --paginas: as 10 primeiras. O total de páginas sai na resposta.

Os arquivos vão para a pasta web da saída da etapa. Cada endereço aberto fica em visitas.jsonl.`;

class Refusal extends Error {}
const fail = m => { throw new Refusal(m); };

// ---- what may be opened ----------------------------------------------------------------------
const privateV4 = a => { const [x, y] = a.split('.').map(Number); return x === 10 || x === 127 || x === 0 || (x === 172 && y >= 16 && y <= 31) || (x === 192 && y === 168) || (x === 169 && y === 254) || (x === 100 && y >= 64 && y <= 127); };
const privateAddress = a => net.isIPv4(a) ? privateV4(a) : /^(::1?$|f[cd]|fe[89ab])/i.test(a) || (/^::ffff:/i.test(a) && privateV4(a.replace(/^::ffff:/i, '')));
// The values of the test environment must not go out in an address (PRAXIS_LEITOR_VIGIA has the
// names, given by the adapter). Short values are left out: they match by chance.
function watched(text) {
  const low = [text, decodeSafe(text), text.replace(/\+/g, ' ')].map(s => s.toLowerCase());
  for (const name of String(process.env.PRAXIS_LEITOR_VIGIA || '').split(',').filter(Boolean)) {
    const value = String(process.env[name] || '').toLowerCase();
    if (value.length >= 8 && low.some(s => s.includes(value))) return name;
  }
  return '';
}
const decodeSafe = s => s.replace(/(%[0-9a-f]{2})+/gi, part => { try { return decodeURIComponent(part); } catch { return part; } });
// It checks the address asked for, not where the site sends the browser afterwards: it keeps the
// tool for the public internet, it is not a wall.
export async function allowed(raw) {
  let u;
  try { u = new URL(raw); } catch { fail('endereço inválido: escreva-o inteiro, com https://'); }
  if (u.protocol !== 'https:' && u.protocol !== 'http:') fail('só endereços http e https');
  if (u.username || u.password) fail('endereço com usuário ou senha não é aberto');
  const name = watched(raw);
  if (name) fail(`o endereço traz o valor da variável ${name} do ambiente de teste: não é aberto`);
  if (process.env.PRAXIS_LEITOR_TESTE === '1') return u; // the tool's own tests use a local server
  const host = u.hostname.replace(/^\[|\]$/g, '');
  if (host === 'localhost' || host.endsWith('.localhost') || host.endsWith('.local') || host.endsWith('.internal') || !host.includes('.') && !net.isIP(host)) fail('o leitor é para a internet pública: este endereço é da rede interna');
  let addresses = [host];
  if (!net.isIP(host)) {
    try { addresses = (await dns.lookup(host, {all: true})).map(a => a.address); } catch { fail('o nome do site não foi encontrado: ' + host); }
  }
  if (addresses.some(privateAddress)) fail('o leitor é para a internet pública: este endereço é da rede interna');
  return u;
}

// ---- the browser ------------------------------------------------------------------------------
export function findBrowser() {
  const given = process.env.PRAXIS_LEITOR_NAVEGADOR;
  if (given) return fs.existsSync(given) ? given : '';
  const list = [];
  if (win) {
    for (const root of [process.env['ProgramFiles(x86)'], process.env.ProgramFiles, process.env.LOCALAPPDATA].filter(Boolean)) {
      list.push(path.join(root, 'Microsoft', 'Edge', 'Application', 'msedge.exe'), path.join(root, 'Google', 'Chrome', 'Application', 'chrome.exe'));
    }
  } else {
    const kept = process.env.PLAYWRIGHT_BROWSERS_PATH || '/opt/playwright';
    try {
      for (const d of fs.readdirSync(kept).filter(n => /^chromium-\d+$/.test(n)).sort().reverse()) {
        list.push(path.join(kept, d, 'chrome-linux64', 'chrome'), path.join(kept, d, 'chrome-linux', 'chrome'));
      }
    } catch {}
    list.push('/usr/bin/chromium', '/usr/bin/chromium-browser', '/usr/bin/google-chrome', '/usr/bin/microsoft-edge');
  }
  return list.find(p => fs.existsSync(p)) || '';
}

const sleep = ms => new Promise(r => setTimeout(r, ms));

async function openBrowser() {
  const exe = findBrowser();
  if (!exe) fail('esta máquina não tem navegador instalado (Edge, Chrome ou Chromium)');
  const profile = fs.mkdtempSync(path.join(os.tmpdir(), 'leitor-'));
  // The browser asks a person before it opens a public site by plain http, and without a screen
  // that question is a refusal (net::ERR_BLOCKED_BY_CLIENT). Official sites still answer only by
  // http: the reader reads public pages and sends nothing, so it opens them.
  const features = ['HttpsFirstBalancedModeAutoEnable', 'HttpsFirstBalancedMode'];
  // The tool's own tests use local servers, which the browser does not let its network load.
  if (process.env.PRAXIS_LEITOR_TESTE === '1') features.push('LocalNetworkAccessChecks');
  const args = ['--headless=new', '--remote-debugging-port=0', '--user-data-dir=' + profile, '--no-first-run', '--no-default-browser-check',
    '--disable-features=' + features.join(','),
    '--disable-extensions', '--disable-sync', '--disable-gpu', '--mute-audio', '--hide-scrollbars', '--window-size=1280,1600', 'about:blank'];
  // A container has no user namespace for the sandbox of the browser; the stage is the isolation.
  if (!win) args.unshift('--no-sandbox', '--disable-dev-shm-usage');
  const child = spawn(exe, args, {stdio: 'ignore', windowsHide: true});
  let gone = false;
  child.on('exit', () => { gone = true; });
  child.on('error', () => { gone = true; });
  const close = async () => {
    if (!gone) {
      if (win) spawnSync('taskkill', ['/pid', String(child.pid), '/T', '/F'], {stdio: 'ignore', windowsHide: true});
      else child.kill('SIGKILL');
    }
    for (let i = 0; i < 20; i++) {
      try { fs.rmSync(profile, {recursive: true, force: true}); break; } catch { await sleep(250); }
    }
  };
  // The browser writes the port it took, and the path of its socket, in this file.
  const mark = path.join(profile, 'DevToolsActivePort');
  let ws = '';
  for (let i = 0; i < 240 && !ws && !gone; i++) {
    try {
      const [port, where] = fs.readFileSync(mark, 'utf8').trim().split('\n');
      if (port && where) ws = `ws://127.0.0.1:${port.trim()}${where.trim()}`;
    } catch {}
    if (!ws) await sleep(250);
  }
  if (!ws) { await close(); fail('o navegador não abriu em 60 segundos'); }
  let socket;
  try { socket = await connect(ws); } catch (e) { await close(); fail('o navegador abriu, mas não aceitou o controle: ' + e.message); }
  return {...socket, close: async () => { socket.end(); await close(); }};
}

// The debugging protocol of the browser: numbered calls and events, over one socket.
function connect(url) {
  return new Promise((resolve, reject) => {
    const socket = new WebSocket(url);
    const waiting = new Map(), listeners = new Set();
    let next = 0;
    socket.onerror = () => reject(new Error('conexão recusada'));
    socket.onclose = () => { for (const w of waiting.values()) w.reject(new Error('o navegador fechou')); waiting.clear(); };
    socket.onmessage = event => {
      const m = JSON.parse(event.data);
      if (m.id && waiting.has(m.id)) {
        const w = waiting.get(m.id);
        waiting.delete(m.id);
        m.error ? w.reject(new Error(m.error.message)) : w.resolve(m.result);
      } else if (m.method) for (const l of listeners) l(m);
    };
    socket.onopen = () => resolve({
      send: (method, params = {}, sessionId) => new Promise((ok, bad) => {
        const id = ++next;
        waiting.set(id, {resolve: ok, reject: bad});
        socket.send(JSON.stringify({id, method, params, ...(sessionId ? {sessionId} : {})}));
      }),
      on: l => { listeners.add(l); return () => listeners.delete(l); },
      end: () => { try { socket.close(); } catch {} },
    });
  });
}

// onlyHTTP is the hint for the site that refuses the secure connection: some official sites still
// answer only by plain http.
const onlyHTTP = (address, error) => String(address).startsWith('https:') && /ERR_(CONNECTION_(REFUSED|CLOSED|RESET|TIMED_OUT)|SSL_|CERT_|TIMED_OUT)/.test(String(error))
  ? '. Se o site só atende por http, peça o mesmo endereço começando com http://' : '';

// passing are the failures of a navigation worth trying again.
const passing = new Set(['net::ERR_ABORTED', 'net::ERR_CERT_VERIFIER_CHANGED', 'net::ERR_NETWORK_CHANGED']);

// visit opens one address in a new tab and waits for the page to settle: the load event and then
// a moment without requests, for the page that builds itself with scripts.
async function visit(browser, address, seconds) {
  const {targetId} = await browser.send('Target.createTarget', {url: 'about:blank'});
  const {sessionId} = await browser.send('Target.attachToTarget', {targetId, flatten: true});
  const call = (method, params) => browser.send(method, params, sessionId);
  // A page that answers with a file is not saved: the reader keeps only the PDF asked for.
  await browser.send('Browser.setDownloadBehavior', {behavior: 'deny'}).catch(() => {});
  await call('Page.enable');
  await call('Network.enable');
  const page = {call, status: 0, type: '', final: address, loaded: false, flying: new Set(), last: Date.now(), frame: '', why: '', tries: 0, stops: []};
  const off = browser.on(m => {
    if (m.sessionId !== sessionId) return;
    const p = m.params || {};
    if (m.method === 'Network.requestWillBeSent') { page.flying.add(p.requestId); page.last = Date.now(); }
    if (m.method === 'Network.loadingFinished' || m.method === 'Network.loadingFailed') { page.flying.delete(p.requestId); page.last = Date.now(); }
    // Why the document itself failed, for the message: the navigation only says that it stopped.
    if (m.method === 'Network.loadingFailed' && p.type === 'Document') page.why = [p.errorText, p.blockedReason, p.canceled ? 'cancelado' : ''].filter(Boolean).join(', ');
    if (m.method === 'Network.responseReceived' && p.type === 'Document' && (!page.frame || p.frameId === page.frame)) {
      page.status = p.response.status; page.type = String(p.response.mimeType || '').toLowerCase(); page.final = p.response.url;
    }
    if (m.method === 'Page.loadEventFired') page.loaded = true;
  });
  page.end = async () => { off(); await browser.send('Target.closeTarget', {targetId}).catch(() => {}); };
  let nav;
  const began = Date.now();
  for (;;) {
    page.tries++;
    nav = await call('Page.navigate', {url: address});
    page.frame = nav.frameId;
    // A navigation that only stopped is sometimes a passing thing, and it is tried again before
    // it is a failure, while the time given for the page lasts. Seen in the VMs with
    // net::ERR_ABORTED and net::ERR_CERT_VERIFIER_CHANGED: an address that opened seconds later.
    // When the machine is replacing its browser (the VM stops that, winvm.go) each try takes a
    // minute and the next one does no better: the time given is what ends them.
    if (!passing.has(nav.errorText) || page.type.includes('pdf') || page.tries >= 3 || Date.now() - began > seconds * 1000) break;
    page.stops.push([nav.errorText, page.why && page.why !== nav.errorText ? page.why : ''].filter(Boolean).join('; '));
    await sleep(3000 * page.tries);
    page.status = 0; page.type = ''; page.loaded = false; page.why = '';
  }
  // A PDF asked as a page is refused as a download (the browser would save it): it is not an error.
  if (nav.errorText && !(nav.errorText === 'net::ERR_ABORTED' && page.type.includes('pdf'))) {
    await page.end();
    const detail = [nav.errorText, page.why && page.why !== nav.errorText ? page.why : '', page.tries > 1 ? `em ${page.tries} tentativas` : ''].filter(Boolean).join('; ');
    fail(`o navegador não abriu o endereço (${detail})` + onlyHTTP(address, nav.errorText));
  }
  const limit = Date.now() + seconds * 1000;
  while (!page.loaded && Date.now() < limit && !page.type.includes('pdf')) await sleep(200);
  page.timedOut = !page.loaded && !page.type.includes('pdf');
  const quiet = Date.now() + 10000;
  while (page.loaded && Date.now() < Math.min(quiet, limit) && (page.flying.size > 0 || Date.now() - page.last < 800)) await sleep(200);
  return page;
}

// evaluate runs an expression in the page; a page that never answers does not hold the reader.
const evaluate = async (page, expression, seconds = 60) => {
  let timer;
  const late = new Promise((_, bad) => { timer = setTimeout(() => bad(new Error(`a página não respondeu em ${seconds} segundos`)), seconds * 1000); });
  try {
    const r = await Promise.race([page.call('Runtime.evaluate', {expression, returnByValue: true, awaitPromise: true}), late]);
    if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description || r.exceptionDetails.text || 'erro na página');
    return r.result.value;
  } finally { clearTimeout(timer); }
};

// ---- where the files go -----------------------------------------------------------------------
const outDir = () => path.join(process.env.PRAXIS_OUT || (win ? 'C:\\w\\out' : '/out'), 'web');
const slug = s => String(s).toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '').replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 60) || 'pagina';
function fresh(dir, base, ext) {
  fs.mkdirSync(dir, {recursive: true});
  for (let i = 1; ; i++) {
    const p = path.join(dir, `${base}${i > 1 ? '-' + i : ''}${ext}`);
    if (!fs.existsSync(p)) return p;
  }
}
function record(entry) {
  try {
    fs.mkdirSync(outDir(), {recursive: true});
    fs.appendFileSync(path.join(outDir(), 'visitas.jsonl'), JSON.stringify({at: new Date().toISOString(), ...entry}) + '\n');
  } catch {}
}

function options(args) {
  const o = {rest: []};
  for (let i = 0; i < args.length; i++) {
    const a = args[i];
    if (/^--(saida|captura|espera|paginas|pasta)$/.test(a)) {
      if (i + 1 >= args.length) fail(`falta o valor de ${a}`);
      o[a.slice(2)] = args[++i];
    } else if (a.startsWith('--')) fail(`opção desconhecida: ${a}`);
    else o.rest.push(a);
  }
  const seconds = o.espera === undefined ? 60 : Number(o.espera);
  if (!Number.isFinite(seconds) || seconds < 5 || seconds > 600) fail('--espera vai de 5 a 600 segundos');
  o.espera = seconds;
  return o;
}

// ---- pagina -----------------------------------------------------------------------------------
async function readPage(args) {
  const o = options(args);
  if (o.rest.length !== 1) fail('informe um endereço');
  const u = await allowed(o.rest[0]);
  const browser = await openBrowser();
  try {
    let page;
    try { page = await visit(browser, u.href, o.espera); } catch (e) { record({command: 'pagina', url: u.href, error: e.message}); throw e; }
    if (page.type.includes('pdf')) {
      await page.end();
      record({command: 'pagina', url: u.href, type: page.type, status: page.status});
      fail('este endereço é um PDF: use o comando pdf');
    }
    const seen = await evaluate(page, `(() => ({title: document.title, url: location.href, text: document.body ? document.body.innerText : '',
      links: [...document.links].map(a => ({t: (a.innerText || a.title || '').trim().replace(/\\s+/g, ' ').slice(0, 140), h: a.href})).filter(l => /^https?:/.test(l.h))}))()`);
    const file = o.saida ? path.resolve(o.saida) : fresh(outDir(), slug(u.hostname + '-' + (seen.title || u.pathname)), '.txt');
    const links = [], had = new Set();
    for (const l of seen.links) {
      if (had.has(l.h) || links.length >= 600) continue;
      had.add(l.h);
      links.push(`- ${l.t || '(sem texto)'}: ${l.h}`);
    }
    const text = String(seen.text || '').replace(/\r\n/g, '\n').replace(/\n{4,}/g, '\n\n\n').trim();
    fs.mkdirSync(path.dirname(file), {recursive: true});
    fs.writeFileSync(file, `Endereço pedido: ${u.href}\nEndereço final: ${seen.url}\nResposta: ${page.status || 'sem código'}\nTítulo: ${seen.title}\nLido em: ${new Date().toISOString()}\n\n==== TEXTO DA PÁGINA ====\n${text}\n\n==== LINKS DA PÁGINA (${links.length}) ====\n${links.join('\n')}\n`);
    let shot = '';
    if (o.captura) {
      shot = path.resolve(o.captura);
      const {data} = await page.call('Page.captureScreenshot', {format: 'png'});
      fs.mkdirSync(path.dirname(shot), {recursive: true});
      fs.writeFileSync(shot, Buffer.from(data, 'base64'));
    }
    await page.end();
    record({command: 'pagina', url: u.href, final: seen.url, status: page.status, type: page.type, chars: text.length, file, ...(page.tries > 1 ? {tries: page.tries, stops: page.stops} : {})});
    console.log(`Página lida${page.timedOut ? ' (não terminou de carregar no tempo dado: o texto pode estar incompleto)' : ''}.`);
    console.log(`Resposta: ${page.status || 'sem código'}${page.status >= 400 ? ' (o site recusou ou não achou a página: confira o texto antes de citar)' : ''}`);
    console.log(`Endereço final: ${seen.url}`);
    console.log(`Título: ${seen.title}`);
    console.log(`Texto: ${text.length} caracteres e ${links.length} links em ${file}`);
    if (shot) console.log(`Captura: ${shot}`);
    console.log(text.length ? `\nComeço do texto:\n${text.slice(0, 1200)}${text.length > 1200 ? '\n[...] leia o arquivo para o resto' : ''}` : '\nA página não mostrou texto.');
  } finally { await browser.close(); }
}

// ---- pdf --------------------------------------------------------------------------------------
const maxPDF = 64 << 20;
// The name the site gives the file (Content-Disposition), when it gives one.
export function givenName(disposition) {
  const star = /filename\*\s*=\s*[^']*'[^']*'([^;]+)/i.exec(disposition || ''), plain = /filename\s*=\s*("([^"]*)"|[^;]+)/i.exec(disposition || '');
  const raw = star ? decodeSafe(star[1]) : plain ? (plain[2] ?? plain[1]) : '';
  return raw.trim().replace(/\.pdf$/i, '');
}
// The file comes through a page of the same site, so it travels as the browser would fetch it:
// with the certificates the system trusts and the cookies the site sets on the way.
// download brings the document with the browser. The first page of its site is opened before, so
// the browser has the cookies a portal asks for, and the document is fetched from that page. A site
// whose first page does not open, or sends the browser to another site (from where the page may
// not fetch it), still has the document: the browser itself loads the address, with its cookies.
async function download(u, seconds) {
  const browser = await openBrowser();
  try {
    let page, got = null;
    try { page = await visit(browser, u.origin + '/', Math.min(seconds, 60)); } catch (e) {
      if (!(e instanceof Refusal)) throw e;
    }
    if (page) {
      got = await evaluate(page, `(async () => {
        const r = await fetch(${JSON.stringify(u.href)}, {credentials: 'include'});
        const head = {status: r.status, type: r.headers.get('content-type') || '', url: r.url, name: r.headers.get('content-disposition') || ''};
        if (Number(r.headers.get('content-length') || 0) > ${maxPDF}) return {...head, big: true, data: ''};
        const bytes = new Uint8Array(await r.arrayBuffer());
        if (bytes.length > ${maxPDF}) return {...head, big: true, data: ''};
        let s = '';
        for (let i = 0; i < bytes.length; i += 32768) s += String.fromCharCode.apply(null, bytes.subarray(i, i + 32768));
        return {...head, data: btoa(s)};
      })()`, Math.max(seconds, 120)).catch(() => null);
      if (got) got = {...got, bytes: Buffer.from(got.data, 'base64')};
    } else page = await visit(browser, 'about:blank', 15);
    if (!got) got = await load(page, u);
    await page.end();
    if (got.big) fail(`o documento passa de ${maxPDF >> 20} MB: não é baixado`);
    return got;
  } finally { await browser.close(); }
}

// load fetches an address by the network of the browser itself, whatever page is open.
async function load(page, u) {
  let r;
  try {
    r = (await page.call('Network.loadNetworkResource', {frameId: page.frame, url: u.href, options: {disableCache: false, includeCredentials: true}})).resource;
  } catch (e) { fail('o navegador não conseguiu baixar o documento: ' + String(e.message).split('\n')[0]); }
  const head = key => { for (const [name, value] of Object.entries(r.headers || {})) if (name.toLowerCase() === key) return String(value); return ''; };
  const got = {status: r.httpStatusCode || 0, type: head('content-type'), url: u.href, name: head('content-disposition'), big: false, bytes: Buffer.alloc(0)};
  if (!r.stream) {
    if (got.status) return got; // the site answered an error: who asked says it, with the status
    fail(`o navegador não conseguiu baixar o documento (${r.netErrorName || 'sem resposta do site'})` + onlyHTTP(u.href, r.netErrorName));
  }
  const parts = [];
  let size = 0;
  try {
    for (;;) {
      const part = await page.call('IO.read', {handle: r.stream, size: 1 << 20});
      const bytes = Buffer.from(part.data || '', part.base64Encoded ? 'base64' : 'utf8');
      size += bytes.length;
      if (size > maxPDF) { got.big = true; break; }
      parts.push(bytes);
      if (part.eof) break;
    }
  } finally { await page.call('IO.close', {handle: r.stream}).catch(() => {}); }
  got.bytes = Buffer.concat(parts);
  return got;
}

function range(text, total) {
  if (!text) return [1, Math.min(10, total)];
  const m = /^(\d+)(?:-(\d+))?$/.exec(String(text).trim());
  if (!m) fail('--paginas é uma página (7) ou um intervalo (5-12)');
  const from = Number(m[1]), to = Number(m[2] || m[1]);
  if (from < 1 || to < from) fail('--paginas é uma página (7) ou um intervalo (5-12)');
  if (from > total) fail(`o documento tem ${total} páginas`);
  if (to - from >= 40) fail('peça no máximo 40 páginas por vez');
  return [from, Math.min(to, total)];
}

const tool = name => { const r = spawnSync(win ? 'where' : 'which', [name], {encoding: 'utf8', windowsHide: true}); return r.status === 0 ? r.stdout.split(/\r?\n/)[0].trim() : ''; };

// pages turns the pages asked for into images: with the PDF reader of Windows, or with poppler
// where the image has it. It answers the total and the files, or why it could not.
function pages(file, dir, base, asked) {
  if (win) {
    const run = extra => spawnSync('powershell', ['-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass', '-File', path.join(here, 'pdf.ps1'), '-Arquivo', file, ...extra], {encoding: 'utf8', windowsHide: true, timeout: 600000});
    const first = run([]);
    const total = Number((/^paginas=(\d+)/m.exec(first.stdout || '') || [])[1] || 0);
    if (!total) return {total: 0, error: String(first.stderr || first.stdout || 'sem resposta').trim().split(/\r?\n/)[0]};
    const [from, to] = range(asked, total);
    const done = run(['-Pasta', dir, '-Nome', base, '-De', String(from), '-Ate', String(to)]);
    const files = [...String(done.stdout || '').matchAll(/^imagem=(.+)$/gm)].map(m => m[1].trim());
    const text = (/^texto=(.+)$/m.exec(done.stdout || '') || [])[1]?.trim() || '';
    return {total, from, to, files, text, error: files.length ? '' : String(done.stderr || done.stdout || 'sem resposta').trim().split(/\r?\n/)[0]};
  }
  const info = tool('pdfinfo'), ppm = tool('pdftoppm');
  if (!info || !ppm) return {total: 0, error: 'esta máquina não tem leitor de PDF (poppler)'};
  const total = Number((/^Pages:\s+(\d+)/m.exec(spawnSync(info, [file], {encoding: 'utf8'}).stdout || '') || [])[1] || 0);
  if (!total) return {total: 0, error: 'o leitor de PDF não abriu o arquivo'};
  const [from, to] = range(asked, total);
  const r = spawnSync(ppm, ['-png', '-r', '110', '-f', String(from), '-l', String(to), file, path.join(dir, base + '-p')], {encoding: 'utf8', timeout: 600000});
  const files = fs.readdirSync(dir).filter(n => n.startsWith(base + '-p') && n.endsWith('.png')).sort().map(n => path.join(dir, n));
  let text = '';
  const totext = tool('pdftotext');
  if (totext) {
    text = path.join(dir, base + '-texto.txt');
    if (spawnSync(totext, ['-layout', file, text], {encoding: 'utf8', timeout: 600000}).status !== 0) text = '';
  }
  return {total, from, to, files, text, error: files.length ? '' : String(r.stderr || 'sem resposta').trim().split('\n')[0]};
}

async function readPDF(args) {
  const o = options(args);
  if (o.rest.length !== 1) fail('informe o endereço ou o arquivo do PDF');
  const dir = o.pasta ? path.resolve(o.pasta) : outDir();
  fs.mkdirSync(dir, {recursive: true});
  let file = o.rest[0], from = '';
  if (/^https?:/i.test(file)) {
    const u = await allowed(file);
    let got;
    try { got = await download(u, o.espera); } catch (e) { record({command: 'pdf', url: u.href, error: e.message}); throw e; }
    if (got.bytes.subarray(0, 1024).indexOf('%PDF-') < 0) {
      record({command: 'pdf', url: u.href, final: got.url, status: got.status, type: got.type, bytes: got.bytes.length});
      fail(`o endereço não devolveu um PDF (resposta ${got.status}, tipo ${got.type || 'não informado'}): se for uma página, use o comando pagina`);
    }
    const name = slug(u.hostname + '-' + (givenName(got.name) || decodeSafe(u.pathname.split('/').pop() || '').replace(/\.pdf$/i, '') || 'documento'));
    file = fresh(dir, name, '.pdf');
    fs.writeFileSync(file, got.bytes);
    from = u.href;
    record({command: 'pdf', url: u.href, final: got.url, status: got.status, type: got.type, bytes: got.bytes.length, file});
    console.log(`PDF baixado: ${got.bytes.length} bytes em ${file}`);
  } else {
    file = path.resolve(file);
    if (!fs.existsSync(file)) fail('arquivo não encontrado: ' + file);
    const head = Buffer.alloc(1024);
    const fd = fs.openSync(file, 'r');
    fs.readSync(fd, head, 0, 1024, 0);
    fs.closeSync(fd);
    if (head.indexOf('%PDF-') < 0) fail('o arquivo não é um PDF');
  }
  const base = path.basename(file).replace(/\.pdf$/i, '');
  const r = pages(file, dir, base, o.paginas);
  if (!r.total) {
    console.log(`Não foi possível abrir as páginas: ${r.error}. O arquivo está em ${file}.`);
    process.exitCode = 3;
    return;
  }
  console.log(`O documento${from ? ' de ' + from : ''} tem ${r.total} páginas.`);
  if (r.error) { console.log(`As páginas ${r.from} a ${r.to} não foram convertidas: ${r.error}`); process.exitCode = 3; return; }
  console.log(`Páginas ${r.from} a ${r.to} em imagem. Leia cada uma com a ferramenta de leitura de arquivos:`);
  for (const f of r.files) console.log('  ' + f);
  if (r.text) console.log(`Texto aproximado dessas páginas, para localizar um trecho (confira na imagem antes de citar): ${r.text}`);
  if (r.to < r.total) console.log(`Para as seguintes: node ${path.join(here, 'leitor.mjs')} pdf "${file}" --paginas ${r.to + 1}-${Math.min(r.to + 10, r.total)}`);
}

async function main(argv) {
  const [command, ...args] = argv;
  if (command === 'pagina') return readPage(args);
  if (command === 'pdf') return readPDF(args);
  console.log(usage);
  if (command && command !== 'ajuda' && command !== '--help') process.exitCode = 2;
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main(process.argv.slice(2)).catch(e => {
    console.error(e instanceof Refusal ? 'leitor: ' + e.message : 'leitor: falhou: ' + (e.message || e));
    process.exitCode = e instanceof Refusal ? 2 : 1;
  });
}

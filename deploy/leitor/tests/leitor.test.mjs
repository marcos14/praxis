// The reader against a local site: a page that builds itself with a script, a PDF behind the
// cookie dance of a portal, and what it refuses to open. The browser comes from the image; without
// one, the cases that need it are skipped.
import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import http from 'node:http';
import {spawn} from 'node:child_process';
import {fileURLToPath} from 'node:url';
import {allowed, findBrowser, givenName} from '../leitor.mjs';

const tool = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', 'leitor.mjs');
const pdf = Buffer.from('%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[]/Count 0>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n');
const hits = [];
const server = http.createServer((req, res) => {
  hits.push(req.url);
  if (req.url === '/') {
    res.setHeader('content-type', 'text/html; charset=utf-8');
    return res.end(`<!doctype html><title>Portal de teste</title><h1>Normas</h1><div id="alvo"></div>
      <a href="/norma.pdf">Nota técnica 1</a><a href="mailto:x@y.z">correio</a>
      <script>setTimeout(() => { document.getElementById('alvo').textContent = 'Texto montado por script: vigência em 2027.'; }, 400);</script>`);
  }
  if (req.url === '/norma.pdf') {
    // As the portal does: the first visit only gets a cookie and is sent back.
    if (!/visto=1/.test(req.headers.cookie || '')) {
      res.writeHead(302, {'set-cookie': 'visto=1; Path=/', location: '/norma.pdf'});
      return res.end();
    }
    res.setHeader('content-type', 'application/pdf');
    res.setHeader('content-disposition', 'attachment; filename="NT 2026.001 v1.10.pdf"');
    return res.end(pdf);
  }
  // A site that wavers: the first visit stops with nothing, the second answers.
  if (req.url === '/oscila') {
    if (hits.filter(h => h === '/oscila').length === 1) { res.statusCode = 204; return res.end(); }
    res.setHeader('content-type', 'text/html');
    return res.end('<title>Voltou</title><p>Texto da segunda visita</p>');
  }
  if (req.url === '/parado') { res.statusCode = 204; return res.end(); }
  if (req.url === '/falta') { res.statusCode = 404; res.setHeader('content-type', 'text/html'); return res.end('<title>Não achei</title><p>Página não encontrada</p>'); }
  res.statusCode = 404;
  res.end('nada');
});
await new Promise(r => server.listen(0, '127.0.0.1', r));
const base = `http://127.0.0.1:${server.address().port}`;
test.after(() => server.close());

// Two other sites with the same document: the first page of one sends the browser to another site
// (from where a page may not fetch the document), and the first page of the other never opens.
const sites = [];
for (const first of ['leaves', 'closed']) {
  const site = http.createServer((req, res) => {
    if (req.url === '/doc.pdf') { res.setHeader('content-type', 'application/pdf'); return res.end(pdf); }
    if (req.url === '/nada.pdf') { res.statusCode = 404; res.setHeader('content-type', 'text/html'); return res.end('<p>Não encontrado</p>'); }
    if (first === 'closed') return req.socket.destroy();
    res.setHeader('content-type', 'text/html');
    res.end(`<!doctype html><title>Mudou</title><script>location.replace(${JSON.stringify(base + '/')})</script>`);
  });
  await new Promise(r => site.listen(0, '127.0.0.1', r));
  sites.push(`http://127.0.0.1:${site.address().port}`);
  test.after(() => site.close());
}

const out = fs.mkdtempSync(path.join(os.tmpdir(), 'leitor-teste-'));
test.after(() => fs.rmSync(out, {recursive: true, force: true}));
function run(args, env = {}) {
  return new Promise(resolve => {
    const child = spawn(process.execPath, [tool, ...args], {env: {...process.env, PRAXIS_OUT: out, PRAXIS_LEITOR_TESTE: '1', ...env}});
    let text = '';
    child.stdout.on('data', d => { text += d; });
    child.stderr.on('data', d => { text += d; });
    child.on('exit', code => resolve({code, text}));
  });
}
const browser = findBrowser();
const visits = () => fs.readFileSync(path.join(out, 'web', 'visitas.jsonl'), 'utf8').trim().split('\n').map(l => JSON.parse(l));

test('reads what the page shows after its scripts ran, and its links', {skip: !browser && 'no browser in this machine'}, async () => {
  const r = await run(['pagina', base + '/', '--captura', path.join(out, 'tela.png')]);
  assert.equal(r.code, 0, r.text);
  for (const s of ['Página lida.', 'Resposta: 200', 'Título: Portal de teste', 'Texto montado por script: vigência em 2027.']) assert.ok(r.text.includes(s), s + '\n' + r.text);
  const file = /caracteres e 1 links em (.+)/.exec(r.text)[1].trim();
  const saved = fs.readFileSync(file, 'utf8');
  for (const s of ['Endereço final: ' + base + '/', 'Texto montado por script', `- Nota técnica 1: ${base}/norma.pdf`]) assert.ok(saved.includes(s), s);
  assert.ok(!saved.includes('mailto:'));
  assert.equal(fs.readFileSync(path.join(out, 'tela.png')).subarray(1, 4).toString(), 'PNG');
  const last = visits().at(-1);
  assert.deepEqual([last.command, last.url, last.status, last.file], ['pagina', base + '/', 200, file]);
});

test('says when the site answered with an error', {skip: !browser && 'no browser in this machine'}, async () => {
  const r = await run(['pagina', base + '/falta']);
  assert.equal(r.code, 0, r.text);
  assert.ok(r.text.includes('Resposta: 404 (o site recusou ou não achou a página'), r.text);
});

test('downloads the PDF as the browser would, cookies included', {skip: !browser && 'no browser in this machine'}, async () => {
  const r = await run(['pdf', base + '/norma.pdf']);
  const file = /PDF baixado: (\d+) bytes em (.+)/.exec(r.text);
  assert.ok(file, r.text);
  assert.equal(Number(file[1]), pdf.length);
  // The file takes the name the site gave it.
  assert.ok(file[2].trim().endsWith('127-0-0-1-nt-2026-001-v1-10.pdf'), file[2]);
  assert.deepEqual(fs.readFileSync(file[2].trim()), pdf);
  // The pages need the PDF reader of the machine: without one it says so and keeps the file.
  assert.ok(r.code === 0 || (r.code === 3 && r.text.includes('Não foi possível abrir as páginas')), r.text);
  assert.equal(visits().at(-1).command, 'pdf');
  // A page asked as a PDF, and a PDF asked as a page, are told apart.
  const page = await run(['pdf', base + '/']);
  assert.equal(page.code, 2, page.text);
  assert.ok(page.text.includes('não devolveu um PDF'), page.text);
  const asPage = await run(['pagina', base + '/norma.pdf']);
  assert.equal(asPage.code, 2, asPage.text);
  assert.ok(asPage.text.includes('use o comando pdf'), asPage.text);
});

test('downloads the PDF of a site whose first page leaves it or does not open', {skip: !browser && 'no browser in this machine'}, async () => {
  for (const site of sites) {
    const r = await run(['pdf', site + '/doc.pdf']);
    const file = /PDF baixado: (\d+) bytes em (.+)/.exec(r.text);
    assert.ok(file, site + '\n' + r.text);
    assert.deepEqual(fs.readFileSync(file[2].trim()), pdf);
    const last = visits().at(-1);
    assert.deepEqual([last.command, last.url, last.status, last.bytes], ['pdf', site + '/doc.pdf', 200, pdf.length]);
    // What the site answers in place of the document is said with its status, as before.
    const missing = await run(['pdf', site + '/nada.pdf']);
    assert.equal(missing.code, 2, missing.text);
    assert.ok(missing.text.includes('não devolveu um PDF (resposta 404'), missing.text);
  }
});

test('tries again the address whose navigation only stopped', {skip: !browser && 'no browser in this machine'}, async () => {
  const r = await run(['pagina', base + '/oscila']);
  assert.equal(r.code, 0, r.text);
  assert.ok(r.text.includes('Título: Voltou'), r.text);
  assert.equal(hits.filter(h => h === '/oscila').length, 2);
  const stuck = await run(['pagina', base + '/parado']);
  assert.equal(stuck.code, 2, stuck.text);
  assert.ok(stuck.text.includes('net::ERR_ABORTED') && stuck.text.includes('em 3 tentativas'), stuck.text);
  assert.equal(hits.filter(h => h === '/parado').length, 3);
  // The visit that needed another try says so in the record.
  const again = visits().find(v => v.url === base + '/oscila');
  assert.equal(again.tries, 2);
  assert.equal(again.stops.length, 1);
  assert.ok(again.stops[0].startsWith('net::ERR_ABORTED'), again.stops[0]);
});

test('says to try plain http when the secure connection is refused', {skip: !browser && 'no browser in this machine'}, async () => {
  // The local sites speak only http: asked by https, the connection fails.
  const secure = sites[0].replace('http:', 'https:');
  for (const args of [['pagina', secure + '/'], ['pdf', secure + '/doc.pdf']]) {
    const r = await run(args);
    assert.equal(r.code, 2, r.text);
    assert.ok(r.text.includes('peça o mesmo endereço começando com http://'), r.text);
  }
  // An address by http that fails gets no such hint.
  const plain = await run(['pagina', sites[1] + '/']);
  assert.ok(plain.code === 2 && !plain.text.includes('começando com http://'), plain.text);
});

test('refuses what is not the public internet, before opening the browser', async () => {
  const before = hits.length;
  for (const [address, why] of [['file:///etc/passwd', 'só endereços http e https'], ['https://alguem:senha@exemplo.com.br/', 'usuário ou senha'],
    ['http://127.0.0.1/', 'rede interna'], ['http://localhost:8080/x', 'rede interna'], ['http://192.168.0.10/', 'rede interna'], ['http://10.1.2.3/', 'rede interna'],
    ['http://[::1]/', 'rede interna'], ['http://servidor/', 'rede interna'], ['exemplo.com.br', 'endereço inválido']]) {
    const r = await run(['pagina', address], {PRAXIS_LEITOR_TESTE: ''});
    assert.equal(r.code, 2, address + '\n' + r.text);
    assert.ok(r.text.includes(why), address + '\n' + r.text);
  }
  assert.equal(hits.length, before);
});

test('refuses an address with a value of the test environment, without repeating the value', async () => {
  const env = {PRAXIS_LEITOR_VIGIA: 'CHAVE_FIXTURE,CURTA', CHAVE_FIXTURE: 'Valor Secreto 123', CURTA: 'abc'};
  const before = hits.length;
  for (const address of [base + '/?q=valor+secreto+123', base + '/?q=Valor%20Secreto%20123', base + '/Valor Secreto 123']) {
    for (const command of ['pagina', 'pdf']) {
      const r = await run([command, address], env);
      assert.equal(r.code, 2, r.text);
      assert.ok(r.text.includes('variável CHAVE_FIXTURE'), r.text);
      assert.ok(!/secreto/i.test(r.text), r.text);
    }
  }
  assert.equal(hits.length, before);
  // A short value matches by chance and is not watched.
  const short = await run(['pagina', base + '/abc', '--espera', '2'], env);
  assert.ok(short.text.includes('--espera vai de 5 a 600') && !short.text.includes('variável'), short.text);
  Object.assign(process.env, env);
  await assert.rejects(allowed('https://exemplo.com.br/?q=valor+secreto+123'), /variável CHAVE_FIXTURE/);
  for (const name of Object.keys(env)) delete process.env[name];
});

test('takes the name of the file from what the site says', () => {
  for (const [given, want] of [['attachment; filename="NT 2026.001 v1.10.pdf"', 'NT 2026.001 v1.10'], ["inline; filename*=UTF-8''Nota%20T%C3%A9cnica.pdf", 'Nota Técnica'],
    ['attachment; filename=manual.PDF', 'manual'], ['attachment', ''], ['', '']]) assert.equal(givenName(given), want, given);
});

test('explains itself', async () => {
  const help = await run([]);
  assert.equal(help.code, 0);
  assert.ok(help.text.includes('node leitor.mjs pagina') && help.text.includes('node leitor.mjs pdf'));
  assert.equal((await run(['apagar'])).code, 2);
  for (const args of [['pagina'], ['pagina', base + '/', '--espera', '2'], ['pagina', base + '/', '--rapido'], ['pdf', path.join(out, 'nao-existe.pdf')]]) {
    assert.equal((await run(args)).code, 2, args.join(' '));
  }
});

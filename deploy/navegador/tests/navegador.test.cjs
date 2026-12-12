// Tests of navegar that need neither a browser nor Playwright: configuration merge, summary
// format (the same as the robo's) and the screenshot limit of the reporter.
//   node --test deploy/navegador/tests
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {montar} = require('../configuracao.cjs');
const resumo = require('../resumo.cjs');
const Relator = require('../relator.cjs');

const root = path.resolve(os.tmpdir(), 'produto');
const base = {
  testDir: 'e2e', timeout: 5000, retries: 1, reporter: 'list', outputDir: 'saida-do-produto',
  globalSetup: './setup.ts', snapshotPathTemplate: '__snapshots__/{testFilePath}/{arg}{ext}',
  use: {baseURL: 'http://localhost:4000', screenshot: 'off', trace: 'off', storageState: 'estado.json'},
  projects: [{name: 'chromium', use: {viewport: {width: 800, height: 600}, video: 'off'}}, {name: 'admin', testDir: 'e2e/admin'}],
  webServer: {command: 'npm start', url: 'http://localhost:4000'},
};
const run = extra => montar({base, dir: root, saida: '/ev', tmp: '/tmp/x', prints: 20, relator: '/kit/relator.cjs', ...extra});

test('the product configuration is kept, with its paths resolved against its folder', () => {
  const c = run({});
  assert.equal(c.testDir, path.join(root, 'e2e'));
  assert.equal(c.timeout, 5000);
  assert.equal(c.retries, 1);
  assert.equal(c.globalSetup, path.join(root, 'setup.ts'));
  assert.equal(c.snapshotPathTemplate, path.join(root, '__snapshots__/{testFilePath}/{arg}{ext}'));
  assert.equal(c.use.baseURL, 'http://localhost:4000');
  assert.equal(c.use.storageState, path.join(root, 'estado.json'));
  assert.deepEqual(c.webServer, {command: 'npm start', url: 'http://localhost:4000', cwd: root});
  assert.equal(c.projects[1].testDir, path.join(root, 'e2e/admin'));
  assert.deepEqual(c.projects[0].use.viewport, {width: 800, height: 600});
});

test('the platform sets reporters, output folders and evidence, also in projects', () => {
  const c = run({});
  assert.deepEqual(c.reporter.map(r => r[0]), ['/kit/relator.cjs', 'junit', 'html']);
  assert.equal(c.reporter[1][1].outputFile, path.join('/ev', 'xunit.xml'));
  assert.equal(c.reporter[2][1].outputFolder, path.join('/ev', 'relatorio'));
  assert.equal(c.outputDir, path.join('/tmp/x', 'resultados'));
  for (const use of [c.use, ...c.projects.map(p => p.use)]) {
    assert.equal(use.screenshot, 'on');
    assert.equal(use.trace, 'retain-on-failure');
    assert.equal(use.video, 'retain-on-failure');
    assert.equal(use.headless, undefined);
  }
  assert.equal(c.projects[0].outputDir, path.join('/tmp/x', 'resultados', 'chromium'));
  assert.equal(c.forbidOnly, true);
});

test('live screen runs headed in one window; slow motion is optional', () => {
  const c = run({tela: true, lento: 250});
  assert.equal(c.use.headless, false);
  assert.ok(c.use.launchOptions.args.includes('--window-position=0,0'));
  assert.equal(c.use.launchOptions.slowMo, 250);
  assert.equal(c.projects[0].use.headless, false);
});

test('without a product configuration: test folder, server and base URL from the options', () => {
  const c = montar({base: {}, dir: root, pasta: path.join(root, 'testes'), saida: '/ev', tmp: '/tmp/x', servidor: 'node servidor.js', url: 'http://127.0.0.1:3000', prints: 5, relator: '/kit/relator.cjs'});
  assert.equal(c.testDir, path.join(root, 'testes'));
  assert.equal(c.use.baseURL, 'http://127.0.0.1:3000');
  assert.equal(c.webServer.command, 'node servidor.js');
  assert.equal(c.webServer.cwd, root);
  assert.equal(c.reporter[0][1].prints, 5);
});

test('summary has the same format as the robo summary', () => {
  const d = fs.mkdtempSync(path.join(os.tmpdir(), 'resumo-'));
  fs.writeFileSync(path.join(d, 'xunit.xml'), '<testsuites/>');
  const cases = [{suite: 'a.spec.js > S', caso: 'A', situacao: 'aprovado', mensagem: ''},
    {suite: 'a.spec.js > S', caso: 'B', situacao: 'reprovado', mensagem: 'texto errado'}];
  const s = resumo.build(d, 1, cases, [{suite: 'a.spec.js > S', caso: 'B', arquivo: 'prints/02-B-FALHA.png'}], 3.21, 'navegar (Playwright 1.58.2)');
  assert.deepEqual([s.situacao, s.casos.aprovados, s.casos.falhas, s.xunit, s.relatorio, s.prints], ['reprovado', 1, 1, 'xunit.xml', undefined, 1]);
  assert.deepEqual(Object.keys(s).slice(0, 9), ['ferramenta', 'situacao', 'codigo_saida', 'casos', 'duracao_s', 'pasta', 'casos_detalhe', 'prints', 'xunit']);
  const text = resumo.write(d, s);
  assert.match(text, /Resultado: REPROVADO - 2 caso\(s\): 1 aprovado\(s\), 1 com falha, 0 ignorado\(s\) \(3,2 s\)/);
  assert.match(text, /print: prints\/02-B-FALHA\.png/);
  assert.match(text, /Relatório: xunit\.xml, resumo\.json; prints: 1 em prints\//);
  assert.ok(fs.existsSync(path.join(d, 'resumo.json')));
  assert.equal(resumo.build(d, 1, [], [], 0).situacao, 'erro');
  assert.equal(resumo.build(d, 0, cases.slice(0, 1), [], 0).situacao, 'aprovado');
});

test('reporter keeps every failure screenshot and caps the passing ones, also in the report', () => {
  const d = fs.mkdtempSync(path.join(os.tmpdir(), 'relator-'));
  const png = path.join(d, 'shot.png');
  fs.writeFileSync(png, 'png');
  const r = new Relator({saida: path.join(d, 'ev'), tmp: d, prints: 1});
  const write = process.stdout.write;
  const lines = [];
  process.stdout.write = s => { lines.push(String(s)); return true; };
  const tests = [];
  try {
    const kase = (title, status) => {
      const shot = {name: 'screenshot', contentType: 'image/png', path: png};
      const t = {title, expectedStatus: 'passed', location: {file: 'a.spec.js'}, titlePath: () => ['', 'a.spec.js', title], results: []};
      t.outcome = () => (t.results[0].status === 'passed' ? 'expected' : 'unexpected');
      const result = {status, duration: 1200, retry: 0, attachments: [shot], steps: [{attachments: [shot], steps: []}], error: status === 'passed' ? undefined : {message: '\u001b[31mError: expect failed\u001b[39m\n\nExpected: 1\nCall log:\n  - waiting'}};
      t.results.push(result);
      tests.push(t);
      r.onTestBegin(t, result);
      r.onStepEnd(t, result, {category: 'pw:api', title: 'Fill "s3nh4" getByLabel(\'Senha\')', duration: 10});
      r.onTestEnd(t, result);
      return result;
    };
    r.onBegin({workers: 1}, {allTests: () => tests});
    const first = kase('primeiro', 'passed');
    const second = kase('segundo', 'passed');
    const third = kase('terceiro', 'failed');
    r.onEnd({status: 'failed'});
    assert.equal(first.attachments.length, 1);
    assert.equal(second.attachments.length, 0);
    assert.equal(second.steps[0].attachments.length, 0);
    assert.equal(third.attachments.length, 1);
  } finally {
    process.stdout.write = write;
  }
  const out = lines.join('');
  assert.deepEqual(fs.readdirSync(path.join(d, 'ev', 'prints')).sort(), ['01-primeiro-final.png', '02-terceiro-FALHA.png']);
  assert.match(out, /\[navegar\] <- REPROVADO: terceiro \(1,2 s\): Error: expect failed \| Expected: 1\n/);
  assert.match(out, /Fill "\*\*\*" getByLabel\('Senha'\)/);
  assert.doesNotMatch(out, /s3nh4/);
  assert.match(out, /1 print\(s\) de casos aprovados ficaram de fora/);
  const run = JSON.parse(fs.readFileSync(path.join(d, 'casos.json'), 'utf8'));
  assert.deepEqual(run.cases.map(c => c.situacao), ['aprovado', 'aprovado', 'reprovado']);
  assert.equal(run.cases[2].mensagem, 'Error: expect failed | Expected: 1');
  assert.equal(run.shots.length, 2);
});

test('reporter prints the webServer output and the suite output, without color codes', () => {
  const lines = [];
  const write = process.stdout.write;
  process.stdout.write = s => { lines.push(String(s)); return true; };
  try {
    const r = new Relator({saida: '/ev', tmp: '/tmp/x'});
    r.onStdErr(Buffer.from('\u001b[31mservidor-api: FIREBIRD_SENHA não definida\u001b[0m\n\n'), undefined);
    r.onStdOut('linha 1\r\nlinha 2\n', {title: 'caso'});
  } finally {
    process.stdout.write = write;
  }
  assert.deepEqual(lines, [
    '[navegar] servidor: servidor-api: FIREBIRD_SENHA não definida\n',
    '[navegar]    saída: linha 1\n',
    '[navegar]    saída: linha 2\n',
  ]);
});

test('waived cases leave the run as whole titles, added to what the product leaves out', () => {
  const {dispensados, lerDispensados} = require('../configuracao.cjs');
  const c = run({dispensados: ['Cadastro > salva cliente (CPF)', 'lista pedidos']});
  assert.equal(c.grepInvert.length, 2);
  const out = t => c.grepInvert.some(r => r.test(t));
  assert.ok(out('chromium cadastro.spec.ts Cadastro salva cliente (CPF)'));
  assert.ok(out('chromium pedidos.spec.ts lista pedidos @lento'));
  assert.ok(!out('chromium pedidos.spec.ts lista pedidos vazios'), 'a longer title is another case');
  assert.ok(!out('chromium cadastro.spec.ts Cadastro salva cliente'));
  // A project with its own grepInvert would ignore the configuration's: it gets them too.
  const p = run({base: {...base, grepInvert: /@manual/, projects: [{name: 'a', grepInvert: /@lento/}, {name: 'b'}]}, dispensados: ['x']});
  assert.equal(p.grepInvert.length, 2);
  assert.equal(p.projects[0].grepInvert.length, 2);
  assert.equal(p.projects[1].grepInvert, undefined);
  assert.equal(run({}).grepInvert, undefined, 'without waived cases nothing changes');
  assert.deepEqual(dispensados(['  ', '']), []);
  const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'dispensados-')), 'waived.txt');
  fs.writeFileSync(file, 'caso um\r\ncaso dois\r\n');
  assert.deepEqual(lerDispensados({PRAXIS_WAIVED_CASES_FILE: file}, fs), ['caso um', 'caso dois']);
  assert.deepEqual(lerDispensados({PRAXIS_WAIVED_CASES: 'a\nb', PRAXIS_WAIVED_CASES_FILE: file}, fs), ['a', 'b']);
  assert.deepEqual(lerDispensados({PRAXIS_WAIVED_CASES_FILE: file + '.nao-existe'}, fs), []);
  fs.rmSync(path.dirname(file), {recursive: true, force: true});
});

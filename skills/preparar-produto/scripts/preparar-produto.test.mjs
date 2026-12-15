import {test} from 'node:test';
import assert from 'node:assert/strict';
import {execFileSync, spawnSync} from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import {fileURLToPath} from 'node:url';

const model = name => fs.readFileSync(new URL('../modelos/' + name, import.meta.url), 'utf8');
function repo(t, env = process.env) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'praxis-skill-'));
  t.after(() => fs.rmSync(root, {recursive: true, force: true}));
  const git = (...args) => execFileSync('git', ['-C', root, ...args], {encoding: 'utf8'});
  git('init', '-q');
  const write = (file, data) => fs.writeFileSync(path.join(root, file), data);
  function run(script, ...args) {
    const file = fileURLToPath(new URL(script + '.mjs', import.meta.url));
    const {status, stdout, stderr} = spawnSync(process.execPath, [file, root, ...args], {encoding: 'utf8', env});
    assert.equal(stderr, '');
    return {status, stdout};
  }
  return {root, git, write, run};
}

test('detecta preparação local ignorada e preserva a escolha de atualizar sem arquivos', t => {
  const {git, write, run} = repo(t);
  assert.match(run('levantar').stdout, /Modo sugerido: novo/);
  assert.match(run('levantar', '--modo', 'atualizar').stdout, /Modo sugerido: atualizar/);
  write('.git/info/exclude', 'cadastro-praxis.json\n');
  write('cadastro-praxis.json', '{}');
  assert.equal(git('status', '--porcelain'), '');
  assert.match(run('levantar', '--modo', 'novo').stdout, /Modo sugerido: atualizar/);
});

test('reconhece uma .praxis removida do histórico sem restaurar arquivos', t => {
  const {root, git, write, run} = repo(t);
  fs.mkdirSync(path.join(root, '.praxis'));
  write('.praxis/instrucoes.md', 'Regra do time');
  const commit = () => git('-c', 'user.name=Teste', '-c', 'user.email=teste@example.org',
    '-c', 'commit.gpgsign=false', 'commit', '-qm', 'ensaio');
  git('add', '.praxis');
  commit();
  git('rm', '-qr', '.praxis');
  commit();
  assert.match(run('levantar').stdout, /Modo sugerido: atualizar/);
  assert.equal(fs.existsSync(path.join(root, '.praxis')), false);
});

test('confere o limite de instruções em bytes com o mesmo padrão do controlador', t => {
  const env = {...process.env};
  delete env.PRAXIS_PROMPT_INSTRUCTIONS_KIB;
  const {root, write, run} = repo(t, env);
  fs.mkdirSync(path.join(root, '.praxis'));
  const check = text => {
    write('.praxis/instrucoes.md', text);
    const r = run('conferir');
    assert.equal(r.status, 0, r.stdout);
    return r.stdout;
  };
  const full = 'é'.repeat(32 * 1024);
  assert.doesNotMatch(check(full), /instrucoes.md passa de/);
  assert.match(check(full + 'a'), /instrucoes.md passa de 64 KiB/);
  env.PRAXIS_PROMPT_INSTRUCTIONS_KIB = '32';
  assert.match(check(full), /instrucoes.md passa de 32 KiB/);
  env.PRAXIS_PROMPT_INSTRUCTIONS_KIB = '256';
  assert.doesNotMatch(check(full + 'a'), /instrucoes.md passa de/);
  env.PRAXIS_PROMPT_INSTRUCTIONS_KIB = '257';
  assert.match(check(full + 'a'), /instrucoes.md passa de 64 KiB/);
});

test('os dois modelos de criação passam e dados do cofre não entram no JSON', t => {
  const {write, run} = repo(t);
  for (const platform of ['windows', 'linux']) {
    write('cadastro-praxis.json', model('cadastro-' + platform + '.json'));
    const r = run('conferir', '--modo', 'novo');
    assert.equal(r.status, 0, r.stdout);
  }
  for (const field of ['database_profile_values', 'notify_webhook', 'database_profiles']) {
    write('cadastro-praxis.json', JSON.stringify({...JSON.parse(model('cadastro-linux.json')), [field]: 'valor-sintetico'}));
    const r = run('conferir');
    assert.equal(r.status, 1);
    assert.ok(!r.stdout.includes('valor-sintetico'));
  }
});

test('valida identificadores, colisões, variáveis e sigilo dos perfis', t => {
  const {write, run} = repo(t);
  const profile = {id: 'erp-teste', name: 'ERP_TESTE.fdb', env: ['DB_NAME']};
  const check = profiles => {
    write('cadastro-praxis.md', '<!-- praxis:perfis -->\r\n```json\r\n' + JSON.stringify(profiles) + '\r\n```\r\n');
    return run('conferir', '--modo', 'atualizar');
  };
  assert.equal(check([profile]).status, 0);
  for (const item of [{id: 'ERP'}, {id: 'a'.repeat(65)}, {aliases: ['erp_teste']},
    {env: ['PATH']}, {env: ['DB_NAME', 'DB_NAME']}, {env: ['DB_NAME=valor-sintetico']},
    {env_id: 'valor-sintetico'}, {name: 'servidor/base.fdb'}]) {
    const r = check([{...profile, ...item}]);
    assert.equal(r.status, 1, r.stdout);
    assert.ok(!r.stdout.includes('valor-sintetico'));
  }
  assert.equal(check([profile, {id: 'outra', name: 'erp_teste'}]).status, 1);
  assert.equal(check([profile, {id: profile.id, name: 'outra'}]).status, 1);
});

test('atualização preserva proposta anterior e calcula a maturidade sem mascarar bloqueios', t => {
  const {root, write, run} = repo(t);
  fs.mkdirSync(path.join(root, '.praxis'));
  write('.praxis/instrucoes.md', 'Regra do time');
  write('cadastro-praxis.json', '{"legado":true}');
  write('cadastro-praxis.md', model('cadastro-praxis.md'));
  const check = report => {
    write('preparacao-praxis.md', report);
    return run('conferir', '--modo', 'atualizar', '--diagnostico');
  };
  const original = model('relatorio.md');
  assert.equal(check(original).status, 1);
  const report = original.replaceAll('{{estado}}', 'verificado').replace(/\{\{[^{}]+\}\}/g, 'resultado do ensaio')
    .replace('dependencias | verificado', 'dependencias | dispensado')
    .replace('cadastro | verificado', 'cadastro | pendente');
  const r = check(report);
  assert.equal(r.status, 0, r.stdout);
  assert.match(r.stdout, /pendente\. 6\/7/);
  const blocked = check(report.replace('bases | verificado', 'bases | bloqueado'));
  assert.match(blocked.stdout, /bloqueado\. 5\/7/);
  assert.equal(check(report.replace('bases | verificado', 'testes | verificado')).status, 1);
  assert.equal(check(report.replace('cadastro | pendente', 'cadastro | dispensado')).status, 1);
  assert.equal(fs.readFileSync(path.join(root, '.praxis/instrucoes.md'), 'utf8'), 'Regra do time');
  assert.equal(fs.readFileSync(path.join(root, 'cadastro-praxis.json'), 'utf8'), '{"legado":true}');
});

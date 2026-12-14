#!/usr/bin/env node
// Levantamento do repositório para a skill preparar-produto. Só lê: não altera nada.
// Uso: node levantar.mjs [pasta do repositório] [--modo novo|atualizar]
// Requer Node 18+ e git no PATH. Saída em Markdown no stdout.
import {execFileSync} from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';

const args = process.argv.slice(2);
const modeIndex = args.indexOf('--modo');
const requested = modeIndex < 0 ? 'auto' : args.splice(modeIndex, 2)[1];
if (!['novo', 'atualizar', 'auto'].includes(requested) || args.length > 1 || args[0]?.startsWith('--')) {
  console.error('Uso: node levantar.mjs [pasta] [--modo novo|atualizar]');
  process.exit(2);
}
const root = path.resolve(args[0] || '.');
const MAX_LIST = 40;          // itens mostrados por categoria
const SAMPLE_PER_EXT = 300;   // arquivos lidos por extensão na amostra de codificação
const SAMPLE_BYTES = 256 << 10;

function git(args, input) {
  return execFileSync('git', ['-C', root, '-c', 'core.quotepath=off', ...args], {encoding: 'utf8', maxBuffer: 1 << 30, input, stdio: ['pipe', 'pipe', 'pipe']});
}
function tryGit(args, input) {
  try { return git(args, input); } catch { return ''; }
}
const out = [];
const say = (s = '') => out.push(s);
const ext = f => { const b = path.posix.basename(f).toLowerCase(); const i = b.lastIndexOf('.'); return i > 0 ? b.slice(i) : '(sem extensão)'; };
const mb = n => (n / (1 << 20)).toFixed(1) + ' MB';

let top;
try { top = git(['rev-parse', '--show-toplevel']).trim(); } catch {
  console.error('Não é um repositório Git: ' + root);
  process.exit(2);
}
const head = tryGit(['rev-parse', '--verify', 'HEAD']).trim();
say('# Levantamento do repositório');
say();
say(`- Pasta: ${top}`);
say(`- Branch atual: ${tryGit(['branch', '--show-current']).trim() || '(destacada)'}`);
say(`- HEAD: ${head ? head.slice(0, 12) : '(sem commits)'}`);
const remote = tryGit(['remote', 'get-url', 'origin']).trim();
// Nunca mostrar credencial embutida na URL.
say(`- Remote origin: ${remote ? remote.split(/[?#]/)[0].replace(/\/\/[^/]*@/, '//***@') : '(nenhum)'}`);
const dirty = tryGit(['status', '--porcelain']).trim();
say(`- Árvore de trabalho: ${dirty ? `com alterações (${dirty.split('\n').length} entradas)` : 'limpa'}`);
say(`- Branches remotas: ${tryGit(['branch', '-r', '--format=%(refname:short)']).trim().split('\n').filter(Boolean).slice(0, 10).join(', ') || '(nenhuma)'}`);

// Arquivos versionados no HEAD, com modo e tamanho (o snapshot da plataforma sai do commit).
const entries = [];
if (head) {
  for (const rec of git(['ls-tree', '-r', '-l', '-z', '--full-tree', 'HEAD']).split('\0')) {
    const tab = rec.indexOf('\t');
    if (tab < 0) continue;
    const [mode, type, , size] = rec.slice(0, tab).split(/\s+/);
    entries.push({mode, type, size: Number(size) || 0, path: rec.slice(tab + 1)});
  }
}
const files = entries.filter(e => e.type === 'blob').map(e => e.path);
// Inclui propostas locais ignoradas pelo Git e remoções ainda não commitadas.
const markers = ['.praxis', 'cadastro-praxis.md', 'cadastro-praxis.json', 'preparacao-praxis.md'];
const local = markers.filter(f => fs.lstatSync(path.join(top, f), {throwIfNoEntry: false}));
const previous = head && !local.includes('.praxis') && tryGit(['log', '-1', '--format=%h', '--', ':(top).praxis']).trim();
const existing = local.length || previous || entries.some(e => e.path.startsWith('.praxis/'));
const mode = requested === 'atualizar' || existing ? 'atualizar' : 'novo';
say();
say('## Preparação do produto');
say(`- Modo sugerido: ${mode}`);
say(`- Evidências locais: ${local.join(', ') || 'nenhuma'}. Cadastro no painel não consultado.`);
if (previous) say(`- .praxis ausente com histórico em ${previous}. Não recrie automaticamente.`);
if (requested === 'novo' && existing) say('- Já há preparação anterior. Preserve as personalizações e confira a identidade do produto.');
const total = entries.reduce((s, e) => s + e.size, 0);
say();
say('## Tamanho');
say();
say(`- Arquivos versionados no HEAD: ${files.length}`);
say(`- Tamanho dos arquivos versionados: ${mb(total)}`);
const pack = tryGit(['count-objects', '-vH']).split('\n').find(l => l.startsWith('size-pack'));
if (pack) say(`- Repositório compactado (${pack.trim()})`);
const byExt = new Map();
for (const e of entries.filter(e => e.type === 'blob')) {
  const k = ext(e.path), v = byExt.get(k) || {n: 0, size: 0};
  v.n++; v.size += e.size; byExt.set(k, v);
}
say();
say('| Extensão | Arquivos | Tamanho |');
say('|---|---|---|');
for (const [k, v] of [...byExt].sort((a, b) => b[1].n - a[1].n).slice(0, 20)) say(`| ${k} | ${v.n} | ${mb(v.size)} |`);
const topDirs = new Map();
for (const f of files) { const d = f.includes('/') ? f.split('/')[0] + '/' : '(raiz)'; topDirs.set(d, (topDirs.get(d) || 0) + 1); }
say();
say('Pastas de primeiro nível (arquivos): ' + [...topDirs].sort((a, b) => b[1] - a[1]).slice(0, 25).map(([d, n]) => `${d} ${n}`).join(', '));

// Tecnologias pelas extensões.
const has = (...xs) => xs.some(x => byExt.has(x));
const tech = [];
if (has('.pas', '.dpr', '.dpk', '.dproj', '.dfm')) tech.push('Delphi/VCL (plataforma windows)');
if (has('.cs', '.csproj', '.sln')) tech.push('.NET/C# (conferir se é Windows: WinForms/WPF/.NET Framework)');
if (has('.go')) tech.push('Go');
if (has('.ts', '.tsx', '.js', '.jsx', '.mjs', '.cjs')) tech.push('JavaScript/TypeScript');
if (has('.java', '.kt')) tech.push('Java/Kotlin');
if (has('.py')) tech.push('Python');
if (has('.php')) tech.push('PHP');
if (has('.rb')) tech.push('Ruby');
if (has('.rs')) tech.push('Rust');
if (has('.sql', '.fdb')) tech.push('SQL / banco de dados');
say();
say('Tecnologias pelas extensões: ' + (tech.join('; ') || '(não identificadas)'));

// Bloqueios do snapshot: links e submódulos são recusados pela plataforma.
const links = entries.filter(e => e.mode === '120000').map(e => e.path);
const subs = entries.filter(e => e.mode === '160000').map(e => e.path);
say();
say('## Bloqueios e riscos do snapshot');
say();
say(`- Links simbólicos versionados (a plataforma recusa): ${links.length ? links.slice(0, MAX_LIST).join(', ') : 'nenhum'}`);
say(`- Submódulos (a plataforma recusa): ${subs.length ? subs.join(', ') : 'nenhum'}`);
const attrs = files.length ? tryGit(['check-attr', '--stdin', '-z', 'filter', 'export-ignore'], files.join('\0') + '\0').split('\0') : [];
const lfs = [], exportIgnore = [];
for (let i = 0; i + 2 < attrs.length; i += 3) {
  if (attrs[i + 1] === 'filter' && attrs[i + 2] === 'lfs') lfs.push(attrs[i]);
  if (attrs[i + 1] === 'export-ignore' && attrs[i + 2] === 'set') exportIgnore.push(attrs[i]);
}
say(`- Arquivos em Git LFS (podem chegar como ponteiros; não verificado na plataforma): ${lfs.length ? `${lfs.length}: ${lfs.slice(0, 10).join(', ')}` : 'nenhum'}`);
say(`- Arquivos com export-ignore (o snapshot vem de git archive e os omite): ${exportIgnore.length ? `${exportIgnore.length}: ${exportIgnore.slice(0, 10).join(', ')}` : 'nenhum'}`);
const ignoredTracked = tryGit(['ls-files', '-ci', '--exclude-standard', '-z']).split('\0').filter(Boolean);
say(`- Versionados que o .gitignore cobre (chegam ao disco, mas alteração neles não entra na entrega): ${ignoredTracked.length ? `${ignoredTracked.length}: ${ignoredTracked.slice(0, 10).join(', ')}` : 'nenhum'}`);
const envTracked = files.filter(f => /(^|\/)\.env(\.[^/]*)?$/i.test(f) && !/example|sample|template|exemplo|modelo/i.test(f));
say(`- Arquivos .env versionados (podem conter segredo; não copie valores): ${envTracked.length ? envTracked.join(', ') : 'nenhum'}`);
say(`- .gitignore na raiz: ${fs.existsSync(path.join(top, '.gitignore')) ? 'sim' : 'não'}; .gitattributes na raiz: ${fs.existsSync(path.join(top, '.gitattributes')) ? 'sim' : 'não'}`);

// Fim de linha no índice (i/) por extensão, pelo próprio git.
const eol = new Map();
for (const rec of tryGit(['ls-files', '--eol', '-z']).split('\0')) {
  const tab = rec.indexOf('\t');
  if (tab < 0) continue;
  const [idx] = rec.slice(0, tab).trim().split(/\s+/);
  const k = ext(rec.slice(tab + 1)), v = eol.get(k) || {};
  v[idx] = (v[idx] || 0) + 1; eol.set(k, v);
}
say();
say('## Fim de linha no repositório (git ls-files --eol, coluna i/)');
say();
say('| Extensão | Contagem por tipo |');
say('|---|---|');
for (const [k, v] of [...eol].sort((a, b) => Object.values(b[1]).reduce((x, y) => x + y) - Object.values(a[1]).reduce((x, y) => x + y)).slice(0, 20)) {
  say(`| ${k} | ${Object.entries(v).map(([t, n]) => `${t}: ${n}`).join(', ')} |`);
}
say();
say('Legenda: i/lf e i/crlf = texto com esse fim de linha no commit; i/mixed = misturado; -text = binário; none = sem quebra de linha.');

// Codificação por amostra, lendo do disco (árvore de trabalho).
const textExts = [...eol].filter(([, v]) => Object.keys(v).some(t => t !== 'i/-text')).map(([k]) => k);
const enc = new Map();
let binaryDfm = 0, textDfm = 0;
const decoder = new TextDecoder('utf-8', {fatal: true});
for (const k of textExts) {
  const sample = files.filter(f => ext(f) === k).slice(0, SAMPLE_PER_EXT);
  const v = {ascii: 0, 'utf-8': 0, 'utf-8 com BOM': 0, 'utf-16': 0, 'não UTF-8 (ANSI/ISO-8859-1?)': 0, ilegível: 0};
  for (const f of sample) {
    let buf;
    try {
      const fd = fs.openSync(path.join(top, f), 'r');
      buf = Buffer.alloc(SAMPLE_BYTES);
      const n = fs.readSync(fd, buf, 0, SAMPLE_BYTES, 0);
      fs.closeSync(fd);
      buf = buf.subarray(0, n);
      if (n === SAMPLE_BYTES) { const nl = buf.lastIndexOf(10); if (nl > 0) buf = buf.subarray(0, nl + 1); }
    } catch { v.ilegível++; continue; }
    if (k === '.dfm') { if (buf.subarray(0, 4).toString('latin1') === 'TPF0') binaryDfm++; else textDfm++; }
    if (buf[0] === 0xEF && buf[1] === 0xBB && buf[2] === 0xBF) { v['utf-8 com BOM']++; continue; }
    if ((buf[0] === 0xFF && buf[1] === 0xFE) || (buf[0] === 0xFE && buf[1] === 0xFF)) { v['utf-16']++; continue; }
    if (!buf.some(b => b > 0x7F)) { v.ascii++; continue; }
    try { decoder.decode(buf); v['utf-8']++; } catch { v['não UTF-8 (ANSI/ISO-8859-1?)']++; }
  }
  if (sample.length) enc.set(k, {n: sample.length, of: byExt.get(k)?.n || sample.length, v});
}
say();
say(`## Codificação (amostra de até ${SAMPLE_PER_EXT} arquivos por extensão, primeiros ${SAMPLE_BYTES >> 10} KB de cada)`);
say();
say('| Extensão | Amostra | Resultado |');
say('|---|---|---|');
for (const [k, {n, of, v}] of [...enc].sort((a, b) => b[1].of - a[1].of).slice(0, 20)) {
  say(`| ${k} | ${n} de ${of} | ${Object.entries(v).filter(([, c]) => c).map(([t, c]) => `${t}: ${c}`).join(', ')} |`);
}
say();
say('"ascii" não decide a codificação: o arquivo não tem acento na parte lida. Confirme os casos mistos abrindo arquivos com acento.');
if (binaryDfm + textDfm) say(`\n.dfm na amostra: ${textDfm} em texto, ${binaryDfm} binários (o robo só lê .dfm em texto).`);

// Arquivos de interesse por categoria.
const lower = files.map(f => [f, f.toLowerCase()]);
const pick = (...res) => lower.filter(([, l]) => !/(^|\/)(node_modules|vendor|\.git)\//.test(l) && res.some(r => r.test(l))).map(([f]) => f);
const cats = [
  ['Orientação para agentes já existente', pick(/(^|\/)(claude|agents|gemini)\.md$/, /^\.claude\//, /^\.cursor\//, /(^|\/)\.cursorrules$/, /(^|\/)\.windsurfrules$/, /^\.github\/copilot-instructions\.md$/, /^\.github\/(instructions|prompts)\//, /^\.codex\//, /^\.agents\//)],
  ['Pasta .praxis já versionada', pick(/^\.praxis\//)],
  ['CI e pipelines', pick(/^\.github\/workflows\//, /(^|\/)azure-pipelines[^/]*\.ya?ml$/, /^\.gitlab-ci\.yml$/, /(^|\/)jenkinsfile$/, /^bitbucket-pipelines\.yml$/, /^\.circleci\//, /^\.drone\.yml$/)],
  ['Build e dependências', pick(/(^|\/)(package\.json|go\.mod|pom\.xml|build\.gradle(\.kts)?|settings\.gradle(\.kts)?|makefile|cmakelists\.txt|pyproject\.toml|setup\.py|cargo\.toml|composer\.json|gemfile)$/, /(^|\/)requirements[^/]*\.txt$/, /\.(sln|csproj|groupproj|dproj|dpr|dpk|cbproj)$/, /(^|\/)(dockerfile[^/]*|[^/]*\.dockerfile|docker-compose[^/]*\.ya?ml|compose[^/]*\.ya?ml)$/)],
  ['Scripts na raiz ou em pastas de scripts', pick(/^[^/]+\.(sh|cmd|bat|ps1)$/, /^(scripts?|tools|build|ci)\/[^/]+\.(sh|cmd|bat|ps1|mjs|js|py)$/)],
  ['Testes existentes', pick(/(^|\/)(tests?|testes?|__tests__|spec|specs|e2e|cypress)\//, /(_test\.go|\.test\.[a-z0-9]+|\.spec\.[a-z0-9]+|(^|\/)test_[^/]*\.py|_test\.py|tests?\.dpr|tests?\.dproj)$/)],
  ['Suítes de navegação (Playwright, Robot, Cypress)', pick(/(^|\/)playwright\.config\.[a-z]+$/, /\.robot$/, /\.resource$/, /(^|\/)cypress\.config\.[a-z]+$/)],
  ['Configuração e variáveis de ambiente', pick(/(^|\/)\.env\.(example|sample|template|exemplo|modelo)$/, /(^|\/)[^/]*\.env\.(example|sample)$/, /(^|\/)appsettings[^/]*\.json$/, /^[^/]+\.ini$/, /^config\//)],
  ['Documentação de primeiro nível', pick(/^(readme|contributing|building|build|runbook|setup|install)[^/]*\.(md|txt|rst)$/, /^docs?\/[^/]+\.(md|txt)$/)],
];
say();
say('## Arquivos de interesse');
for (const [title, list] of cats) {
  say();
  say(`### ${title} (${list.length})`);
  if (!list.length) { say(); say('nenhum'); continue; }
  say();
  for (const f of list.slice(0, MAX_LIST)) say('- ' + f);
  if (list.length > MAX_LIST) say(`- ... e mais ${list.length - MAX_LIST}`);
}
// Manifestos npm sem arquivo de trava ao lado: `npm ci` falha neles.
const locks = new Set(files.filter(f => /(^|\/)(package-lock\.json|npm-shrinkwrap\.json|yarn\.lock|pnpm-lock\.yaml)$/.test(f)).map(f => path.posix.dirname(f)));
const unlocked = files.filter(f => /(^|\/)package\.json$/.test(f) && !/(^|\/)node_modules\//.test(f) && !locks.has(path.posix.dirname(f)));
if (unlocked.length) {
  say();
  say(`Atenção: package.json sem arquivo de trava (package-lock.json, yarn.lock, pnpm-lock.yaml) ao lado: ${unlocked.slice(0, 10).join(', ')}. \`npm ci\` falha sem a trava; confira se há dependências a instalar.`);
}
say();
say('Fim do levantamento. Ele não roda build nem testes: isso é com você, no passo de verificação.');
console.log(out.join('\n'));

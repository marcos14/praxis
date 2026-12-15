#!/usr/bin/env node
// Conferência do que a skill preparar-produto gerou, com as mesmas regras da plataforma.
// Só lê: não altera nada.
// Uso: node conferir.mjs [pasta do repositório] [--cadastro arquivo.json] [--padrao p ...] [--caminho p ...]
//   --cadastro  JSON proposto para POST /api/v1/products (padrão: cadastro-praxis.json na raiz)
//   --padrao    padrão de teste a conferir no lugar dos do JSON (repetível; serve antes de o JSON existir)
//   --caminho   caminho hipotético de arquivo para testar contra os padrões (repetível)
//   --diagnostico  exige o diagnóstico no relatório e resume a maturidade declarada
//   --modo atualizar  preserva a proposta de criação anterior sem usá-la como cadastro atual
// Sai com código 1 se houver erro; avisos não mudam o código de saída.
import {execFileSync} from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';

const args = process.argv.slice(2);
let root = '.', cadastroArg = '', extraPaths = [], givenPatterns = [], diagnostic = false, mode = 'novo';
for (let i = 0; i < args.length; i++) {
  if (args[i] === '--cadastro') cadastroArg = args[++i];
  else if (args[i] === '--diagnostico') diagnostic = true;
  else if (args[i] === '--modo') mode = args[++i];
  else if (args[i] === '--caminho') extraPaths.push(args[++i]);
  else if (args[i] === '--padrao') givenPatterns.push(args[++i]);
  else root = args[i];
}
if (!['novo', 'atualizar'].includes(mode)) {
  console.error('Escolha --modo novo ou --modo atualizar.');
  process.exit(2);
}
root = path.resolve(root);
const git = (a, input) => { try { return execFileSync('git', ['-C', root, '-c', 'core.quotepath=off', ...a], {encoding: 'utf8', maxBuffer: 1 << 30, input, stdio: ['pipe', 'pipe', 'pipe']}); } catch { return null; } };
const top = (git(['rev-parse', '--show-toplevel']) || '').trim();
if (!top) { console.error('Não é um repositório Git: ' + root); process.exit(2); }

const errors = [], warnings = [], notes = [];
const err = s => errors.push(s), warn = s => warnings.push(s), note = s => notes.push(s);
function regularFile(file) {
  const st = fs.lstatSync(file, {throwIfNoEntry: false});
  if (st && !st.isFile()) err(`${path.basename(file)} precisa ser arquivo regular, sem link.`);
  return st?.isFile();
}

// ---- Regras copiadas da plataforma (internal/core, internal/repoconfig e internal/runner) ----
const MAX_FILES = 200, MAX_FILE = 256 << 10, MAX_TOTAL = 2 << 20, MAX_PATH = 150, PROMPT_TRIAGE = 16 << 10;
const rawLimit = (process.env.PRAXIS_PROMPT_INSTRUCTIONS_KIB || '').trim();
const limitKiB = /^\+?\d+$/.test(rawLimit) ? Number(rawLimit) : 0;
const PROMPT_INSTR = limitKiB >= 1 && limitKiB <= MAX_FILE / 1024 ? limitKiB * 1024 : 64 * 1024;
const skillName = /^[a-z0-9][a-z0-9-]{0,63}$/;
const reservedName = /^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\..*)?$/i;
const envName = /^[A-Z_][A-Z0-9_]{0,63}$/;
const reservedEnv = new Set('PATH PATHEXT HOME USER USERNAME USERPROFILE APPDATA LOCALAPPDATA PROGRAMDATA PROGRAMFILES SYSTEMROOT SYSTEMDRIVE WINDIR COMSPEC TEMP TMP TMPDIR PWD SHELL LANG CI DISABLE_AUTOUPDATER SSL_CERT_FILE HTTP_PROXY HTTPS_PROXY NO_PROXY PSMODULEPATH PYTHONPATH PYTHONHOME GOROOT GOPATH GOFLAGS GOCACHE GOMODCACHE GOPROXY S RC ARC'.split(' '));
const reservedPrefixes = ['PRAXIS_', 'CLAUDE', 'ANTHROPIC_', 'OPENAI_', 'CODEX_', 'GIT_', 'NODE_', 'NPM_', 'DOCKER_', 'PLAYWRIGHT_', 'LD_'];
function envProblem(name) {
  if (!envName.test(name)) return 'nome inválido (maiúsculas, números e _, começando por letra ou _, até 64)';
  if (reservedEnv.has(name)) return 'nome reservado pela plataforma ou pelo sistema';
  const p = reservedPrefixes.find(x => name.startsWith(x));
  return p ? `prefixo ${p} reservado pela plataforma` : '';
}
function pathProblem(rel) {
  if ([...rel].length > MAX_PATH) return `caminho com mais de ${MAX_PATH} caracteres`;
  for (const part of rel.split('/')) {
    if (!part || part === '.' || part === '..' || /[\x00-\x1f<>:"\\|?*]/.test(part) || part.endsWith('.') || part.endsWith(' ') || reservedName.test(part)) return 'nome que o Windows não aceita';
  }
  return '';
}
const decoder = new TextDecoder('utf-8', {fatal: true});
function asText(buf) {
  let b = buf;
  if (b[0] === 0xEF && b[1] === 0xBB && b[2] === 0xBF) b = b.subarray(3);
  if (b.includes(0)) return null;
  try { return decoder.decode(b).replace(/\r\n/g, '\n'); } catch { return null; }
}
// Mesmo recorte de cabeçalho que repoconfig.frontmatter: só "chave: valor", aspas e blocos > |.
function frontmatter(s) {
  const meta = {};
  if (!s.startsWith('---\n')) return {meta, ok: false};
  const end = s.indexOf('\n---', 4);
  if (end < 0) return {meta, ok: false};
  let key = '';
  for (const line of s.slice(4, end).split('\n')) {
    if (key && /^[ \t]/.test(line)) { meta[key] = (meta[key] + ' ' + line.trim()).trim(); continue; }
    key = '';
    const c = line.indexOf(':');
    if (c < 0 || line.startsWith(' ')) continue;
    const k = line.slice(0, c).trim();
    let v = line.slice(c + 1).trim();
    if (['>', '|', '>-', '|-'].includes(v)) { key = k; v = ''; }
    else if (v.length >= 2 && (v[0] === '"' || v[0] === "'") && v.at(-1) === v[0]) v = v[0] === '"' ? (() => { try { return JSON.parse(v); } catch { return v.slice(1, -1); } })() : v.slice(1, -1).replace(/''/g, "'");
    meta[k] = v;
  }
  return {meta, ok: true};
}
// path.Match do Go: * e ? não atravessam "/", [classe] com ^ para negar.
function goMatch(pattern, name) {
  let re = '';
  for (let i = 0; i < pattern.length; i++) {
    const c = pattern[i];
    if (c === '*') re += '[^/]*';
    else if (c === '?') re += '[^/]';
    else if (c === '[') {
      const j = pattern.indexOf(']', i + 2);
      if (j < 0) return false; // padrão malformado: o Go não casa
      let cls = pattern.slice(i + 1, j), neg = false;
      if (cls[0] === '^') { neg = true; cls = cls.slice(1); }
      cls = cls.replace(/[\]\\^]/g, '\\$&');
      re += neg ? `[^/${cls}]` : `(?!/)[${cls}]`;
      i = j;
    } else re += c.replace(/[.+^${}()|\\]/g, '\\$&');
  }
  return new RegExp('^' + re + '$').test(name);
}
// core.TestPath
function testPath(patterns, file) {
  file = file.replaceAll('\\', '/');
  if (file.startsWith('/') || file.includes('..')) return false;
  for (const p of patterns) {
    if (p.endsWith('/**') && file.startsWith(p.slice(0, -2))) return true;
    if (p.startsWith('**/') && goMatch(p.slice(3), path.posix.basename(file))) return true;
    if (goMatch(p, file)) return true;
  }
  return false;
}

// ---- 1. Pasta .praxis da árvore de trabalho ----
const cfg = path.join(top, '.praxis');
const envNames = [];
let triageGuide = false;
const cfgStat = fs.lstatSync(cfg, {throwIfNoEntry: false});
if (cfgStat && !cfgStat.isDirectory()) {
  err('.praxis precisa ser uma pasta sem link simbólico.');
} else if (!cfgStat) {
  warn(fs.existsSync(path.join(top, '.orquestrador'))
    ? 'Não há pasta .praxis na raiz, e há uma .orquestrador (nome antigo): a plataforma só lê .praxis. Renomeie a pasta.'
    : 'Não há pasta .praxis na raiz.');
} else {
  const found = [];
  (function walk(dir) {
    for (const d of fs.readdirSync(dir, {withFileTypes: true})) {
      const full = path.join(dir, d.name), rel = path.relative(cfg, full).split(path.sep).join('/');
      const st = fs.lstatSync(full);
      if (st.isSymbolicLink()) { err(`.praxis/${rel}: link simbólico (a plataforma não lê)`); continue; }
      if (st.isDirectory()) { walk(full); continue; }
      found.push({rel, size: st.size, full});
    }
  })(cfg);
  found.sort((a, b) => a.rel.localeCompare(b.rel));
  let total = 0;
  for (const f of found) {
    const p = pathProblem(f.rel);
    if (p) err(`.praxis/${f.rel}: ${p}`);
    if (f.size > MAX_FILE) err(`.praxis/${f.rel}: ${Math.ceil(f.size / 1024)} KB, acima de ${MAX_FILE >> 10} KB (ficaria de fora)`);
    total += f.size;
  }
  if (found.length > MAX_FILES) err(`.praxis tem ${found.length} arquivos; a plataforma lê no máximo ${MAX_FILES}`);
  if (total > MAX_TOTAL) err(`.praxis soma ${(total / (1 << 20)).toFixed(2)} MB; a plataforma lê no máximo 2 MB`);
  note(`.praxis: ${found.length} arquivo(s), ${(total / 1024).toFixed(1)} KB.`);

  const instr = found.find(f => f.rel === 'instrucoes.md');
  if (!instr) warn('Falta .praxis/instrucoes.md.');
  else {
    const t = asText(fs.readFileSync(instr.full));
    if (t === null) err('instrucoes.md não é texto UTF-8 (a plataforma ignora).');
    else {
      if (Buffer.byteLength(t.trim()) > PROMPT_INSTR) warn(`instrucoes.md passa de ${PROMPT_INSTR >> 10} KiB. O prompt leva só o começo e aponta para o arquivo completo.`);
      if (!/regra de neg[oó]cio/i.test(t)) warn('instrucoes.md não tem a seção sobre o que é regra de negócio neste produto.');
    }
  }
  const skillDirs = new Set(found.filter(f => f.rel.startsWith('skills/')).map(f => f.rel.split('/')[1]));
  for (const name of skillDirs) {
    const file = found.find(f => f.rel === `skills/${name}/SKILL.md`);
    if (!file) { warn(`skills/${name}: sem SKILL.md (os arquivos são entregues, mas não viram skill)`); continue; }
    if (!skillName.test(name)) { err(`skills/${name}: nome de skill inválido (minúsculas, números e hífen; até 64)`); continue; }
    const t = asText(fs.readFileSync(file.full));
    if (t === null) { err(`skills/${name}/SKILL.md não é texto UTF-8 (a plataforma ignora a skill)`); continue; }
    const {meta, ok} = frontmatter(t);
    if (!ok) err(`skills/${name}/SKILL.md: o arquivo precisa começar com um cabeçalho entre linhas "---"`);
    else if (!meta.description) err(`skills/${name}/SKILL.md: sem description no cabeçalho`);
    if (ok && meta.name && meta.name !== name) warn(`skills/${name}/SKILL.md: name "${meta.name}" difere da pasta; a plataforma usa o nome da pasta`);
  }
  for (const f of found.filter(f => f.rel.startsWith('skills/') && f.rel.endsWith('/SKILL.md') && f.rel.split('/').length !== 3)) warn(`.praxis/${f.rel}: SKILL.md fora de skills/<nome>/ não vira skill`);
  note(`Skills: ${[...skillDirs].sort().join(', ') || 'nenhuma'}.`);

  const envFile = found.find(f => f.rel === 'ambiente-teste.env');
  if (envFile) {
    const t = asText(fs.readFileSync(envFile.full));
    if (t === null) err('ambiente-teste.env não é texto UTF-8 (a plataforma ignora).');
    else {
      let pendingNote = false;
      for (const raw of t.split('\n')) {
        const line = raw.trim();
        if (!line) { pendingNote = false; continue; }
        if (line.startsWith('#')) { pendingNote = true; continue; }
        const eq = line.replace(/^export /, '');
        const name = eq.split('=')[0].trim(), value = eq.includes('=') ? eq.slice(eq.indexOf('=') + 1).trim() : '';
        const p = envProblem(name);
        if (p) err(`ambiente-teste.env: ${p} (a plataforma ignora a linha)`);
        else envNames.push(name);
        if (value) err('ambiente-teste.env contém valor. Deixe os valores apenas no cofre.');
        if (!p && !pendingNote) warn(`ambiente-teste.env: ${name} sem comentário de descrição logo acima`);
        pendingNote = false;
      }
      if (envNames.length > 50) err('ambiente-teste.env: a plataforma aceita no máximo 50 variáveis no cadastro');
      note(`Variáveis descritas: ${envNames.join(', ') || 'nenhuma'}.`);
    }
  }
  // Orientação da triagem de cards (internal/core/triage.go, TriageGuideFile).
  const guideFile = found.find(f => f.rel === 'triagem.md');
  if (guideFile) {
    triageGuide = true;
    const t = asText(fs.readFileSync(guideFile.full));
    if (t === null) err('triagem.md não é texto UTF-8 (a triagem de cards ignora).');
    else {
      if (Buffer.byteLength(t.trim()) > PROMPT_TRIAGE) warn(`triagem.md passa de ${PROMPT_TRIAGE >> 10} KB: o prompt da triagem leva só o começo.`);
      if (/\{\{[^}]*\}\}/.test(t)) warn('triagem.md ainda tem marcadores {{...}} do modelo.');
      if (/RASCUNHO/.test(t)) note('triagem.md tem seções marcadas como RASCUNHO: o time de produto precisa revisar.');
    }
  }
  // Texto que não deve existir na orientação.
  for (const f of found) {
    const t = asText(fs.readFileSync(f.full));
    if (t === null) continue;
    t.split('\n').forEach((line, i) => {
      if (/(senha|password|passwd|token|secret|segredo|api[_-]?key)\s*[:=]\s*["']?[^\s"'<>{}]{4,}/i.test(line) && !/^\s*#/.test(line)) warn(`.praxis/${f.rel}:${i + 1}: parece conter um valor secreto`);
      if (/(imprim|mostr|exib|ecoe|echo|print|log).{0,40}(vari[aá]ve|%[A-Z_]{3,}%|\$\{?[A-Z_]{3,})/i.test(line) && !/nunca|não|nao/i.test(line)) warn(`.praxis/${f.rel}:${i + 1}: parece pedir para imprimir variável de ambiente (agentes tratam isso como defeito)`);
      if (/[\u2014\u2013]/.test(line)) warn(`.praxis/${f.rel}:${i + 1}: travessão; prefira dois-pontos, vírgula ou ponto`);
    });
  }
  const tracked = (git(['ls-files', '--', '.praxis']) || '').trim();
  note(tracked ? '.praxis já tem arquivos versionados; o que mudou ainda precisa de commit e merge.' : '.praxis ainda não está versionada: a plataforma só lê do commit (faça commit e merge na branch de destino).');
}

// ---- 2. Cadastro proposto (JSON) ----
const cadastro = path.resolve(top, cadastroArg || 'cadastro-praxis.json');
const tracked = (git(['ls-files', '-z']) || '').split('\0').filter(Boolean);
const DEFAULT_PATTERNS = ['tests/**', 'test/**', '**/*_test.go', '**/*.test.*', '**/*.spec.*'];
// Padrões de teste: validade, arquivos versionados que casam e caminhos hipotéticos.
function checkPatterns(patterns, origin) {
  for (const pat of patterns) if (pat.includes('..') || pat.startsWith('/') || pat.includes('\\')) err(`${origin}: padrão de teste inválido: ${pat}`);
  for (const pat of patterns) if (/.\*\*\/./.test(pat) && !pat.startsWith('**/')) warn(`${origin}: padrão "${pat}": "**" no meio não atravessa pastas na plataforma (vale como um nível só)`);
  const matched = tracked.filter(f => testPath(patterns, f));
  const suspicious = matched.filter(f => !/(^|\/)(tests?|testes?|__tests__|specs?|e2e|cypress|ui|navegacao|robo|fixtures?|mocks?)(\/|$)|test|spec|teste/i.test(f));
  note(`Padrões de teste (${origin}: ${patterns.join(', ')}) casam com ${matched.length} arquivo(s) versionado(s) hoje${matched.length ? ': ' + matched.slice(0, 8).join(', ') + (matched.length > 8 ? ', ...' : '') : ''}.`);
  if (suspicious.length) warn(`Padrões de teste casam com arquivos que não parecem de teste (confira se são código de produção): ${suspicious.slice(0, 15).join(', ')}`);
  for (const ep of extraPaths) note(`Caminho "${ep}": ${testPath(patterns, ep) ? 'o testador PODE alterar' : 'o testador NÃO pode alterar'}.`);
}
if (givenPatterns.length) checkPatterns(givenPatterns, '--padrao');
let product = null;
if (mode === 'atualizar' && !cadastroArg) note('Atualização incremental. JSON de criação desconsiderado.');
else if (!regularFile(cadastro)) (diagnostic ? err : warn)(`Não encontrei ${path.relative(top, cadastro) || cadastro}.`);
else {
  try { product = JSON.parse(fs.readFileSync(cadastro, 'utf8').replace(/^\uFEFF/, '')); }
  catch { err(`${path.basename(cadastro)} não é JSON válido`); }
  if (!product || typeof product !== 'object' || Array.isArray(product)) {
    err('A proposta deve ser um objeto JSON.');
    product = null;
  }
}
if (product) {
  const p = product, name = path.basename(cadastro);
  if (!String(p.name || '').trim() || !p.repo_url || !p.base_branch || !p.target_branch) err(`${name}: nome, repositório e branches são obrigatórios`);
  if (!['github', 'gitlab', 'azure'].includes(p.provider)) err(`${name}: provider deve ser github, gitlab ou azure`);
  if (!p.repository) err(`${name}: repository (identificador no provedor) é obrigatório`);
  const parts = String(p.repository || '').split('/');
  if (p.provider === 'github' && parts.length !== 2) err(`${name}: GitHub pede repository no formato organização/repositório`);
  if (p.provider === 'azure' && (!p.forge_url || parts.length !== 2)) err(`${name}: Azure pede forge_url https://dev.azure.com/organização e repository projeto/repositório`);
  if (p.forge_url && !/^https:\/\/[^/@?#]+(\/[^?#]*)?$/.test(p.forge_url)) err(`${name}: forge_url deve ser HTTPS, sem credenciais nem parâmetros`);
  if (/^http:\/\//.test(p.repo_url || '')) err(`${name}: repo_url com http://; use HTTPS`);
  if (/\/\/[^/]*@/.test(p.repo_url || '')) err(`${name}: repo_url com credencial; use o campo de credencial no painel`);
  if (/^git@|^ssh:\/\//.test(p.repo_url || '')) warn(`${name}: repo_url por SSH; a plataforma só injeta a credencial em URL HTTPS`);
  else if (p.repo_url && !/^https:\/\//.test(p.repo_url)) warn(`${name}: repo_url é um caminho local: só vale no disco do controlador e a demanda para na publicação (sem PR)`);
  if (/A-DEFINIR/.test(JSON.stringify(p))) warn(`${name}: há campos com o marcador A-DEFINIR; o cadastro não está pronto para ser enviado`);
  const platform = p.platform || 'linux';
  if (!['linux', 'windows'].includes(platform)) err(`${name}: platform deve ser linux ou windows`);
  if (platform === 'windows' && !/^[a-z0-9][a-z0-9._-]{0,63}$/.test(p.vm_image || '')) err(`${name}: produto Windows precisa de vm_image (minúsculas, números, ".", "-" ou "_")`);
  const range = (k, lo, hi, def) => { const v = p[k] ?? 0; if (v !== 0 && (!Number.isInteger(v) || v < lo || v > hi)) err(`${name}: ${k} deve estar entre ${lo} e ${hi}`); if (!v) note(`${k} ausente: a plataforma usa ${def}.`); };
  range('max_concurrent', 1, 16, 2); range('max_iterations', 1, 10, 3); range('stage_timeout_minutes', 1, 240, 45);
  const checks = Array.isArray(p.checks) ? p.checks : [];
  if (!checks.length && !p.reference_only) err(`${name}: cadastre pelo menos uma verificação obrigatória`);
  if (p.slug && !/^[a-z0-9]+(-[a-z0-9]+)*$/.test(p.slug) || String(p.slug || '').length > 40) err(`${name}: slug deve ter minúsculas, números e hífen, até 40 caracteres`);
  const sources = Array.isArray(p.sources) ? p.sources : [];
  for (const s of sources) {
    if (!String(s.product_id || '').trim() || !String(s.purpose || '').trim()) err(`${name}: cada fonte de consulta precisa de product_id (outro produto já cadastrado) e purpose`);
    if (s.mode && !['always', 'on_demand'].includes(String(s.mode).trim())) err(`${name}: mode de uma fonte de consulta deve ser always (sempre) ou on_demand (quando pedida)`);
    for (const pat of s.paths || []) if (pat.includes('..') || pat.startsWith('/') || pat.includes('\\')) err(`${name}: pasta inválida numa fonte de consulta: ${pat}`);
    const use = String(s.use || 'consult').trim(), way = String(s.path || '').trim().replaceAll('\\', '/');
    if (!['consult', 'build'].includes(use)) err(`${name}: use de uma fonte deve ser consult (consulta) ou build (compilação)`);
    if (use === 'consult' && way) err(`${name}: path só vale para uma fonte de compilação (use: build)`);
    if (use === 'build' && String(s.mode || 'always').trim() !== 'always') err(`${name}: uma fonte de compilação é sempre entregue: mode deve ser always`);
    if (use === 'build' && !/^\.\.\/[A-Za-z0-9_][A-Za-z0-9._-]*(\/[A-Za-z0-9_][A-Za-z0-9._-]*)*$/.test(way)) err(`${name}: path de uma fonte de compilação deve ser relativo ao workspace e um nível acima dele, como ../lib-comum`);
  }
  const seen = new Set();
  let gateSeconds = 0;
  for (const c of checks) {
    if (!String(c.name || '').trim() || !String(c.command || '').trim() || seen.has(c.name)) err(`${name}: verificação "${c.name}": precisa de nome único e comando`);
    seen.add(c.name);
    if (!['unit', 'api', 'browser', 'build', 'integration'].includes(c.kind)) err(`${name}: verificação "${c.name}": kind deve ser unit, api, browser, build ou integration`);
    const t = c.timeout_seconds ?? 0;
    if (t !== 0 && (!Number.isInteger(t) || t < 1 || t > 7200)) err(`${name}: verificação "${c.name}": timeout_seconds entre 1 e 7200`);
    gateSeconds += t || 600;
    if (c.paths !== undefined && (!Array.isArray(c.paths) || c.paths.some(x => typeof x !== 'string' || !x.trim()))) err(`${name}: verificação "${c.name}": paths deve ser uma lista de padrões de arquivo`);
    const cmd = String(c.command || '');
    if (platform === 'windows') {
      if (/(^|\n)\s*exit(?!\s*\/b)\b/i.test(cmd)) warn(`${name}: verificação "${c.name}": use "exit /b N" (o comando roda com call dentro de um .cmd)`);
      if (/(^|[\s&|])(robo|rsvars\.bat)\b/i.test(cmd) && !/call\s+("[^"]*rsvars\.bat"|\S*rsvars\.bat|robo)/i.test(cmd)) warn(`${name}: verificação "${c.name}": chame .bat/.cmd (rsvars.bat, robo) com call`);
      // Linhas de preparação (call rsvars, set, cd, rem) não decidem o resultado.
      const steps = cmd.split('\n').map(l => l.trim()).filter(l => l && !/^(@?echo|rem\b|::|set\s|cd\s|call\s+"?[^"]*rsvars\.bat"?\s*$)/i.test(l));
      if (steps.slice(0, -1).some(l => !/\|\|\s*exit\s+\/b/i.test(l))) warn(`${name}: verificação "${c.name}": linha sem "|| exit /b 1" antes da última; só o código da última linha decide`);
    } else {
      if (/\[\[|set -o pipefail|\bsource\s/.test(cmd)) warn(`${name}: verificação "${c.name}": o comando roda em /bin/sh (não bash); use bash -c '...' para recursos do bash`);
      const steps = cmd.split('\n').map(l => l.trim()).filter(l => l && !/^(#|cd\s|export\s)/.test(l));
      if (!/^\s*set -e/m.test(cmd) && steps.slice(0, -1).some(l => !/(&&|\|\|\s*exit\s+\d*)\s*$/.test(l))) warn(`${name}: verificação "${c.name}": linha sem "&&" ou "set -e" antes da última; só o código da última linha decide`);
    }
  }
  if (p.stage_timeout_minutes && gateSeconds / 60 > p.stage_timeout_minutes * 0.7) warn(`${name}: a soma dos limites das verificações (${Math.round(gateSeconds / 60)} min) ocupa mais de 70% do tempo da etapa (${p.stage_timeout_minutes} min), que também cobre o agente de testes e as cópias`);
  if (!givenPatterns.length && (!Array.isArray(p.test_patterns) || !p.test_patterns.length)) note('test_patterns ausente: a plataforma usa o padrão tests/**, test/**, **/*_test.go, **/*.test.*, **/*.spec.*.');
  if (!givenPatterns.length) checkPatterns(Array.isArray(p.test_patterns) && p.test_patterns.length ? p.test_patterns : DEFAULT_PATTERNS, name);
  // Triagem de cards (internal/core/triage.go, validateTriage; internal/forge/cards.go, parseCardLine).
  const tr = p.triage;
  if (tr !== undefined && tr !== null && (typeof tr !== 'object' || Array.isArray(tr))) err(`${name}: triage deve ser um objeto`);
  else if (tr) {
    const filter = String(tr.filter ?? '').trim(), fieldName = /^[A-Za-z][A-Za-z0-9]*(\.[A-Za-z0-9_]+)+$/;
    if (tr.enabled && p.provider !== 'azure') err(`${name}: triage: a triagem de cards só existe para produtos do Azure DevOps`);
    if (tr.enabled && p.reference_only) err(`${name}: triage: um produto só de referência não recebe demandas`);
    if (tr.enabled && !filter) err(`${name}: triage.filter: informe o endereço do quadro do produto`);
    if (filter.length > 2000 || /[\r\n]/.test(filter)) err(`${name}: triage.filter é uma linha só, de até 2.000 caracteres`);
    if (/A-DEFINIR/.test(filter)) { /* o aviso geral de A-DEFINIR já cobre */ }
    else if (/^https?:\/\//i.test(filter)) {
      const org = String(p.forge_url || '').replace(/\/+$/, '').toLowerCase();
      const clean = filter.split(/[?#]/)[0].toLowerCase();
      if (!org || !(clean + '/').startsWith(org + '/')) err(`${name}: triage.filter precisa ser um endereço da organização do forge_url (o token do produto só vai até ela)`);
      else if (clean.replace(/\/+$/, '') === org) err(`${name}: triage.filter não diz o projeto`);
      else {
        let tail = clean.slice(org.length + 1);
        try { tail = decodeURI(tail); } catch { /* fica como veio */ }
        const rest = tail.split('/').filter(Boolean).slice(1).join('/');
        if (rest && !/^(_boards\/board\/t\/[^/]+(\/[^/]+)?|_backlogs\/backlog\/[^/]+(\/[^/]+)?|_queries\/query(-edit)?\/[0-9a-f-]{36}|_workitems\/edit\/\d+)$/.test(rest)) err(`${name}: triage.filter não é o endereço de um quadro, de um backlog, de uma consulta salva nem do projeto`);
        if (/^_workitems\//.test(rest)) warn(`${name}: triage.filter aponta um card só; a triagem espera o quadro do time ou da área do produto`);
      }
    } else if (filter && !/^[\d\s,;]+$/.test(filter)) err(`${name}: triage.filter não reconhecido: use o endereço do quadro do produto`);
    const daily = tr.daily_limit ?? 0;
    if (daily !== 0 && (!Number.isInteger(daily) || daily < 1 || daily > 500)) err(`${name}: triage.daily_limit vai de 1 a 500`);
    const orderField = String(tr.order_field ?? '').trim();
    if (orderField && (!fieldName.test(orderField) || orderField.length > 120)) err(`${name}: triage.order_field é um nome de referência, como Microsoft.VSTS.Common.BacklogPriority`);
    const criteria = tr.criteria ?? [];
    let fields = ['Custom.Alcance', 'Custom.Cluster_de_cliente'];
    if (!Array.isArray(criteria)) err(`${name}: triage.criteria deve ser uma lista`);
    else if (criteria.length) {
      if (criteria.length > 12) err(`${name}: triage.criteria: no máximo 12 critérios`);
      const keys = new Set(), used = new Set();
      let total = 0;
      fields = [];
      for (const c of criteria) {
        const key = String(c?.key ?? '').trim(), label = String(c?.name ?? '').trim() || key || '(sem nome)';
        if (!/^[a-z][a-z0-9_]{0,31}$/.test(key) || keys.has(key)) err(`${name}: triage.criteria: identificador inválido ou repetido: "${key}" (minúsculas, números e _)`);
        keys.add(key);
        if (!String(c?.name ?? '').trim() || String(c.name).trim().length > 60) err(`${name}: triage.criteria: o critério ${key} precisa de um nome de até 60 caracteres`);
        if (!Number.isInteger(c?.weight) || c.weight < 1 || c.weight > 100) err(`${name}: triage.criteria: o peso de ${label} vai de 1 a 100`);
        else total += c.weight;
        if (String(c?.guide ?? '').trim().length > 2000) err(`${name}: triage.criteria: a orientação de ${label} aceita até 2.000 caracteres`);
        if (c?.source === 'agent') continue;
        if (c?.source !== 'field') { err(`${name}: triage.criteria: a nota de ${label} vem do agente (agent) ou de um campo do card (field)`); continue; }
        const field = String(c.field ?? '').trim();
        if (!fieldName.test(field) || field.length > 120) err(`${name}: triage.criteria: ${label} precisa do nome de referência do campo do card, como Custom.Alcance`);
        else if (used.has(field.toLowerCase())) err(`${name}: triage.criteria: o campo ${field} está em mais de um critério`);
        else { used.add(field.toLowerCase()); fields.push(field); }
        const def = String(c.default ?? '').trim();
        if (c.scale === 'percent') {
          const bands = c.bands ?? [];
          if (bands.length && (bands.length !== 4 || bands.some((b, i) => !Number.isInteger(b) || b < 0 || b > 100 || (i > 0 && b <= bands[i - 1])))) err(`${name}: triage.criteria: ${label} precisa de quatro limites de faixa crescentes, de 0 a 100`);
          const v = Number((def || '50').replace(/%$/, '').replace(',', '.'));
          if (!Number.isFinite(v) || v < 0 || v > 100) err(`${name}: triage.criteria: o valor padrão de ${label} não é um número de 0 a 100`);
        } else if (c.scale === 'options') {
          const options = Object.entries(c.options && typeof c.options === 'object' ? c.options : {});
          if (!options.length || options.length > 20) err(`${name}: triage.criteria: ${label} precisa de 1 a 20 opções com nota`);
          if (options.some(([value, grade]) => !value.trim() || value.trim().length > 60 || !Number.isInteger(grade) || grade < 1 || grade > 5)) err(`${name}: triage.criteria: cada opção de ${label} tem um valor e uma nota de 1 a 5`);
          if (!options.some(([value]) => value.trim().toLowerCase() === def.toLowerCase()) || !def) err(`${name}: triage.criteria: o valor padrão de ${label} precisa ser uma das opções`);
        } else err(`${name}: triage.criteria: a escala de ${label} é percent (0 a 100) ou options (lista de valores)`);
      }
      if (total !== 100) err(`${name}: triage.criteria: os pesos somam ${total}; precisam somar 100`);
    }
    if (tr.enabled) {
      note(`Triagem de cards ligada: quadro ${filter || '(sem endereço)'}; ${criteria.length ? criteria.length + ' critério(s) do cadastro' : 'os quatro critérios padrão'}.`);
      if (fields.length) note(`Campos do card que a triagem lê: ${fields.join(', ')}. Precisam existir no processo do Azure DevOps com esses nomes de referência (a plataforma não confere: card sem o campo usa o valor padrão).`);
      if (tr.write) warn(`${name}: triage.write ligado: o token do produto precisa de Work Items (leitura e escrita), e o Praxis passa a escrever nos cards. Comece com a escrita desligada, comparando as notas com a triagem manual.`);
      else note('Escrita no quadro desligada (modo sombra): o token precisa de Work Items (leitura).');
      if (!triageGuide) note('Sem .praxis/triagem.md: a triagem roda só com a régua dos critérios do cadastro.');
    }
  }
  if (triageGuide && !(tr && tr.enabled)) warn(`${name}: há .praxis/triagem.md, mas o cadastro não liga a triagem de cards (triage.enabled).`);
  const noticeStates = ['prerequisites_pending', 'awaiting_approval', 'rule_blocked', 'link_pending', 'preexisting_pending', 'unverifiable_pending', 'cycle_limit', 'error', 'given_up', 'pr_open', 'human_check', 'test_done', 'triage_ready', 'triage_failed', 'agent_invalid', 'stale_digest', 'decision_review'];
  if (Array.isArray(p.notify_states) && p.notify_states.length) {
    for (const st of p.notify_states) if (!noticeStates.includes(st)) warn(`${name}: notify_states: estado desconhecido: ${st}`);
    if (tr && tr.enabled && !p.notify_states.includes('triage_ready')) note('notify_states não inclui triage_ready: este produto não avisa quando há card aguardando decisão na triagem.');
  }
  for (const field of ['database_profiles', 'database_profile_values', 'test_env_id', 'credential_id', 'notify_webhook', 'notify_webhook_id']) {
    if (field in p) err(`${name}: omita ${field} da proposta de criação. Preencha o cofre no painel.`);
  }
  if ('credential' in p && p.credential) err(`${name}: tem credential; segredo não vai no arquivo (preencha no painel)`);
  if (p.test_env_values && Object.keys(p.test_env_values).length) err(`${name}: tem test_env_values; segredo não vai no arquivo (preencha no painel)`);
  if (Array.isArray(p.test_env) && p.test_env.some(n => !(p.test_env_values || {})[n])) err(`${name}: test_env com nome sem valor é recusado no POST ("informe o valor"; num PUT o nome sem valor mantém o atual); deixe test_env fora do JSON e cadastre as variáveis no painel`);
  // Variáveis descritas no repositório e citadas no cadastro.
  const text = JSON.stringify(p);
  for (const n of envNames) if (text.includes(n)) note(`Variável ${n} citada no cadastro (por nome): confira que nenhum valor aparece.`);
}

// Catálogo proposto no Markdown, sem valores nem referências internas do cofre.
function checkProfiles(text) {
  const parts = text.split('<!-- praxis:perfis -->');
  if (parts.length === 1) return;
  const block = parts[1].match(/^\s*`{3}json\s*\n([\s\S]*?)\n`{3}[ \t]*\r?(?:\n|$)/);
  if (!block || parts.length !== 2) return err('Use um único bloco JSON após o marcador de perfis.');
  let profiles;
  try { profiles = JSON.parse(block[1]); }
  catch { return err('JSON inválido no bloco de perfis do cadastro.'); }
  if (!Array.isArray(profiles) || profiles.length > 32) return err('Informe uma lista de até 32 bases autorizadas.');
  const ids = new Set(), aliases = new Set();
  for (const [i, p] of profiles.entries()) {
    const issue = msg => err(`Base ${i + 1}: ${msg}`);
    if (!p || typeof p !== 'object' || Array.isArray(p) ||
        Object.keys(p).some(k => !['id', 'name', 'aliases', 'env'].includes(k))) {
      issue('use apenas id, name, aliases e env, sem valores ou referências do cofre.');
      continue;
    }
    if (typeof p.id !== 'string' || !/^[a-z0-9][a-z0-9-]{0,63}$/.test(p.id))
      issue('identificador inválido. Use de 1 a 64 letras minúsculas, números ou hífens, sem hífen inicial.');
    else if (ids.has(p.id)) issue('identificador repetido.');
    ids.add(p.id);
    const {aliases: names = [], env = []} = p;
    if (!Array.isArray(names) || names.length > 20) issue('informe até 20 apelidos em uma lista.');
    else for (const n of [p.name, ...names]) {
      if (typeof n !== 'string' || !/^[a-z0-9][a-z0-9_-]{0,119}(\.fdb)?$/i.test(n)) {
        issue('nome ou apelido inválido. Use um nome público, sem caminho ou conexão.');
        continue;
      }
      const key = n.toLowerCase().replace(/\.fdb$/, '');
      if (aliases.has(key)) issue('nome ou apelido repetido. Maiúsculas e a extensão .FDB não diferenciam bases.');
      aliases.add(key);
    }
    if (!Array.isArray(env) || env.length > 50 || new Set(env).size !== env.length ||
        env.some(n => typeof n !== 'string' || envProblem(n))) issue('env deve listar até 50 nomes de variáveis válidos e distintos, sem valores.');
    else if (!env.length) warn(`Base ${i + 1}: confira como o kit escolhe a base sem variáveis específicas.`);
  }
}

// Resumo conservador das evidências declaradas, sem inferir execução pela presença de arquivos.
function checkDiagnostic() {
  const report = path.join(top, 'preparacao-praxis.md');
  if (!regularFile(report)) return err('Falta preparacao-praxis.md para avaliar a maturidade.');
  const rows = fs.readFileSync(report, 'utf8').split(/\r?\n/);
  const axes = ['repositorio', 'ambiente', 'bases', 'insumos', 'testes', 'homologacao', 'dependencias', 'cadastro'];
  const states = ['bloqueado', 'pendente', 'parcial', 'verificado', 'dispensado'];
  const results = new Map();
  const start = rows.findIndex(line => line.trim() === '<!-- praxis:maturidade -->');
  if (start < 0) return err('Falta a tabela de maturidade no relatório.');
  if (rows.slice(start + 1).some(line => line.trim() === '<!-- praxis:maturidade -->')) return err('Tabela de maturidade repetida.');
  for (const line of rows.slice(start + 1)) {
    if (!line.trim().startsWith('|')) break;
    const [axis, state, ...details] = line.trim().slice(1, -1).split('|').map(s => s.trim());
    if (axis === 'Eixo' || /^-+$/.test(axis)) continue;
    if (!axes.includes(axis) || results.has(axis)) {
      err('Eixo de maturidade desconhecido ou repetido.');
      continue;
    }
    if (!line.trim().endsWith('|') || !states.includes(state) || (state === 'dispensado' && ['repositorio', 'cadastro'].includes(axis)) ||
        details.length !== 3 || details.some(s => !s || /\{\{|^[-?]+$/.test(s))) {
      err(`Diagnóstico de ${axis} incompleto. Confira estado, evidência, impacto e ação.`);
      continue;
    }
    results.set(axis, state);
  }
  const missing = axes.filter(a => !results.has(a));
  if (missing.length) return err('Diagnóstico sem avaliação válida de ' + missing.join(', '));
  const values = [...results.values()];
  const count = state => values.filter(v => v === state).length;
  const summary = states.find(state => count(state));
  if (errors.length) return;
  note(`Maturidade declarada: ${summary}. ${count('verificado')}/${axes.length - count('dispensado')} eixos aplicáveis verificados. ${count('dispensado')} dispensado(s).`);
  if (summary !== 'verificado') warn('Há eixos de maturidade por resolver. Consulte preparacao-praxis.md.');
}

// ---- 3. Conferência declarada no cadastro em texto ----
const cadastroMd = path.join(top, 'cadastro-praxis.md');
if (regularFile(cadastroMd)) {
  const text = fs.readFileSync(cadastroMd, 'utf8');
  checkProfiles(text);
  const skipped = (text.match(/n[ãa]o executad[oa]/gi) || []).length;
  if (skipped) warn(`cadastro-praxis.md cita "não executado" ${skipped} vez(es). Confira os comandos pendentes no ambiente de teste do produto.`);
  if (/A-DEFINIR/.test(text)) warn('cadastro-praxis.md tem campos A-DEFINIR.');
} else if (diagnostic) err('Falta a proposta de cadastro-praxis.md.');

// ---- 4. Arquivos de proposta fora do Git ----
for (const f of ['cadastro-praxis.md', 'cadastro-praxis.json', 'preparacao-praxis.md']) {
  if (!fs.existsSync(path.join(top, f))) continue;
  if (tracked.includes(f)) err(`${f} está versionado; ele é proposta para o painel, não orientação do repositório`);
  else if (git(['check-ignore', '-q', f]) === null) warn(`${f} não está ignorado; inclua em ${(git(['rev-parse', '--git-path', 'info/exclude']) || '.git/info/exclude').trim()}`);
}

if (diagnostic) checkDiagnostic();
const print = (title, list) => { if (list.length) { console.log(`\n${title}`); for (const s of list) console.log('- ' + s); } };
console.log('# Conferência preparar-produto');
print('ERROS', errors);
print('AVISOS', warnings);
print('INFORMAÇÕES', notes);
console.log(`\n${errors.length} erro(s), ${warnings.length} aviso(s).`);
process.exit(errors.length ? 1 : 0);

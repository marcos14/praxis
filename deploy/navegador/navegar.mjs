// navegar: web navigation tests of Linux products, with Playwright and the evidence contract of
// the platform (the web counterpart of the robo of Windows products). The controller delivers
// this folder to every container (stages and gates) at /opt/praxis/navegador; the runner
// image brings Node, @playwright/test, Chromium and Xvnc, and a `navegar` launcher on the PATH.
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import {spawn} from 'node:child_process';
import {createRequire} from 'node:module';
import {fileURLToPath, pathToFileURL} from 'node:url';

const HERE = path.dirname(fileURLToPath(import.meta.url));
const require = createRequire(import.meta.url);
const resumo = require('./resumo.cjs');
const caseContract = require('./casos.cjs');
const PLATFORM_CONFIG = path.join(HERE, 'plataforma.config.cjs');
const GUIDE = path.join(HERE, 'GUIA.md');
const CONFIG_NAMES = ['playwright.config.ts', 'playwright.config.js', 'playwright.config.mts', 'playwright.config.mjs', 'playwright.config.cts', 'playwright.config.cjs'];
const DISPLAY = 99;
const VNC_PORT = 5900;

const USAGE = `navegar: testes de navegação em produtos web (Playwright, Chromium)

  navegar executar [opções] [PASTA_OU_ARQUIVO...] [opções do Playwright]
      Roda as suítes Playwright do produto com a configuração da plataforma: mostra o
      andamento passo a passo, grava as evidências e termina com código diferente de zero
      se algum caso falhou. Opções do Playwright passam direto (--grep, --project,
      --retries, --workers...).
      --config ARQUIVO   configuração do produto (padrão: playwright.config.* da pasta atual,
                         que a configuração da plataforma herda)
      --sem-config       ignora a configuração do produto
      --servidor "CMD"   sem configuração do produto: comando que sobe a aplicação em teste
      --url URL          endereço da aplicação (baseURL; com --servidor, espera por ele)
      --prints N         limite de prints de casos aprovados (padrão 20; falhas sempre têm)
      --saida PASTA      pasta das evidências
      --sem-tela         não mostra o navegador na tela ao vivo do painel
      --lento MS         pausa de MS milissegundos após cada ação do navegador (para assistir)
  navegar config         caminho da configuração da plataforma e como estendê-la
  navegar ajuda          esta ajuda

Sem configuração do produto, informe a pasta das suítes (ex.: navegar executar --servidor
"node servidor.js" --url http://127.0.0.1:3000 testes/navegacao).
Evidências (--saida; padrão: $PRAXIS_EVIDENCE ou ./navegar-evidencias): xunit.xml, relatorio/
(relatório HTML do Playwright, com trace e vídeo das falhas), prints/, resumo.json e
resumo.txt. Se a pasta já tiver uma execução, a nova vai para uma subpasta execucao-N.
Guia para escrever testes: ${GUIDE}
`;

function log(line) {
  process.stdout.write('[navegar] ' + line + '\n');
}

function fail(text) {
  // Even failure before the reporter is an incomplete structured observation,
  // never an old non-granular tool eligible for a broad legacy waiver.
  if (process.env.PRAXIS_EVIDENCE) {
    try { caseContract.seed(runFolder(path.resolve(process.env.PRAXIS_EVIDENCE))); } catch {}
  }
  process.stdout.write(text + '\n');
  process.exit(2);
}

// Playwright flags without a value; any other option takes the next argument as its value.
const FLAGS = new Set(['--list', '--pass-with-no-tests', '--fully-parallel', '--forbid-only', '--last-failed', '--only-changed',
  '--quiet', '-x', '--headed', '--debug', '--update-snapshots', '-u', '--ignore-snapshots', '--no-deps', '--fail-on-flaky-tests']);

function parse(args) {
  const o = {rest: []};
  for (let i = 0; i < args.length; i++) {
    const a = args[i];
    if (a === '--') {
      o.rest.push(...args.slice(i + 1));
      break;
    }
    const value = () => {
      if (i + 1 >= args.length) fail(`navegar: ${a} precisa de um valor`);
      return args[++i];
    };
    switch (a) {
      case '--saida': o.saida = value(); break;
      case '--config': o.config = value(); break;
      case '--sem-config': o.semConfig = true; break;
      case '--servidor': o.servidor = value(); break;
      case '--url': o.url = value(); break;
      case '--prints': o.prints = Number(value()); break;
      case '--sem-tela': o.semTela = true; break;
      case '--lento': o.lento = Number(value()); break;
      default: o.rest.push(a);
    }
  }
  return o;
}

function isDir(p) {
  try { return fs.statSync(p).isDirectory(); } catch { return false; }
}

// The first positional argument that is a folder is the test folder (no product configuration).
function takeFolder(rest) {
  for (let i = 0; i < rest.length; i++) {
    const prev = rest[i - 1] || '';
    const isValue = prev.startsWith('-') && !prev.includes('=') && !FLAGS.has(prev);
    if (!rest[i].startsWith('-') && !isValue && isDir(rest[i])) return path.resolve(rest.splice(i, 1)[0]);
  }
  return '';
}

function packageAt(file) {
  const dir = path.dirname(file);
  return {dir, version: JSON.parse(fs.readFileSync(file, 'utf8')).version};
}

// The @playwright/test that runs the suites must be the one the suites import. The product's own
// (installed in its node_modules) comes first; otherwise the platform's, from the image.
function playwright(cwd) {
  let platform = null;
  try { platform = packageAt(require.resolve('@playwright/test/package.json')); } catch {}
  let found = null;
  try { found = packageAt(require.resolve('@playwright/test/package.json', {paths: [cwd]})); } catch {}
  if (found && platform && found.dir !== platform.dir) return {...found, origin: 'do produto', platform};
  if (platform) return {...platform, origin: 'da plataforma', platform};
  if (found) return {...found, origin: 'do produto', platform: null};
  return null;
}

// The image has the Chromium of the platform's Playwright. A product that installed another
// version gets the Chromium of that version downloaded next to its dependencies, in
// node_modules/.cache (ignored by Git like node_modules; /tmp does not allow executables).
// It needs network and about 300 MB; keeping the image's version avoids it.
async function browserFor(pw) {
  if (!pw.platform || pw.platform.version === pw.version) return '';
  const dir = path.join(path.dirname(path.dirname(pw.dir)), '.cache', 'navegar-navegadores');
  let executable = '';
  try { executable = require(path.join(pw.dir, 'index.js')).chromium.executablePath(); } catch {}
  if (executable && fs.existsSync(executable)) return '';
  if (fs.existsSync(dir)) return dir; // downloaded by an earlier command of the same gate
  log(`O produto usa o Playwright ${pw.version} e a imagem traz o Chromium do ${pw.platform.version}: baixando o Chromium da versão do produto para esta execução (use a mesma versão da imagem para evitar).`);
  const rc = await new Promise(resolve => {
    const c = spawn(process.execPath, [path.join(pw.dir, 'cli.js'), 'install', 'chromium'], {env: {...process.env, PLAYWRIGHT_BROWSERS_PATH: dir}, stdio: ['ignore', 'inherit', 'inherit']});
    c.on('error', () => resolve(1));
    c.on('close', code => resolve(code));
  });
  if (rc !== 0) log('Não foi possível baixar o Chromium dessa versão: os casos devem falhar ao abrir o navegador.');
  return dir;
}

function runFolder(base) {
  if (!['resumo.json', 'xunit.xml', 'relatorio'].some(f => fs.existsSync(path.join(base, f)))) return base;
  let n = 2;
  while (fs.existsSync(path.join(base, `execucao-${n}`))) n++;
  return path.join(base, `execucao-${n}`);
}

function productConfig(o, cwd) {
  if (o.semConfig) return '';
  if (o.config) {
    const file = path.resolve(o.config);
    if (!fs.existsSync(file)) fail(`navegar: configuração não encontrada: ${o.config}`);
    return file;
  }
  const name = CONFIG_NAMES.find(n => fs.existsSync(path.join(cwd, n)));
  return name ? path.join(cwd, name) : '';
}

function which(cmd) {
  for (const dir of (process.env.PATH || '').split(path.delimiter)) {
    const file = path.join(dir, cmd);
    try {
      fs.accessSync(file, fs.constants.X_OK);
      return file;
    } catch {}
  }
  return '';
}

const pause = ms => new Promise(resolve => setTimeout(resolve, ms));

// Live screen: a virtual X screen that is also a VNC server (TigerVNC Xvnc), listening only on
// 127.0.0.1 inside the container, without password and refusing keyboard, mouse, clipboard and
// resize from any client. The controller reaches it through ponte.cjs (docker exec) and serves
// the panel JPEG images only. It is on when the controller registered a screen (PRAXIS_TELA=1).
async function startScreen(o) {
  if (process.env.PRAXIS_TELA !== '1') return null;
  if (o.semTela || process.env.NAVEGAR_TELA === '0') {
    log('Tela ao vivo desligada nesta execução.');
    return null;
  }
  const xvnc = which('Xvnc');
  if (!xvnc) {
    log('Tela ao vivo indisponível: a imagem do runner não tem o Xvnc. O navegador roda sem janela.');
    return null;
  }
  if (fs.existsSync(`/tmp/.X${DISPLAY}-lock`)) {
    log('Outra execução do navegar já usa a tela ao vivo; esta roda sem janela.');
    return null;
  }
  fs.mkdirSync('/tmp/.X11-unix', {recursive: true, mode: 0o1777});
  const args = [`:${DISPLAY}`, '-geometry', '1280x800', '-depth', '24', '-rfbport', String(VNC_PORT), '-localhost',
    '-SecurityTypes', 'None', '-AlwaysShared', '-AcceptKeyEvents=0', '-AcceptPointerEvents=0', '-AcceptCutText=0',
    '-SendCutText=0', '-AcceptSetDesktopSize=0', '-nolisten', 'tcp'];
  const proc = spawn(xvnc, args, {stdio: ['ignore', 'ignore', 'pipe']});
  let errors = '';
  proc.stderr.on('data', d => { errors = (errors + d).slice(-3000); });
  proc.on('error', e => { errors += e.message; });
  for (let waited = 0; waited < 10000 && proc.exitCode === null; waited += 100) {
    if (fs.existsSync(`/tmp/.X11-unix/X${DISPLAY}`)) {
      log('Tela ao vivo ligada: o navegador abre com janela numa tela virtual que o painel mostra (somente visualização).');
      return {display: `:${DISPLAY}`, stop: () => { try { proc.kill('SIGTERM'); } catch {} }};
    }
    await pause(100);
  }
  try { proc.kill('SIGKILL'); } catch {}
  const last = errors.trim().split('\n').slice(-3).join(' | ');
  log(`A tela ao vivo não iniciou; o navegador roda sem janela.${last ? ' Xvnc: ' + last : ''}`);
  return null;
}

function folderSize(dir) {
  let total = 0;
  for (const entry of fs.readdirSync(dir, {withFileTypes: true})) {
    const p = path.join(dir, entry.name);
    if (entry.isDirectory()) total += folderSize(p);
    else if (entry.isFile()) total += fs.statSync(p).size;
  }
  return total;
}

async function executar(args) {
  const o = parse(args);
  const cwd = process.cwd();
  const pw = playwright(cwd);
  if (!pw) fail('navegar: Playwright não encontrado. Use a imagem padrão do runner ou instale @playwright/test no produto.');
  const config = productConfig(o, cwd);
  const folderArg = config ? '' : takeFolder(o.rest);
  if (!config && !folderArg) fail('navegar executar: informe a pasta das suítes ou tenha um playwright.config na pasta atual.\n\n' + USAGE);
  if (o.servidor && !o.url) fail('navegar: --servidor precisa de --url (endereço que indica que a aplicação subiu).');
  const folder = runFolder(path.resolve(o.saida || process.env.PRAXIS_EVIDENCE || 'navegar-evidencias'));
  fs.mkdirSync(folder, {recursive: true});
  caseContract.seed(folder, pw.version);
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'navegar-'));
  const fromEnv = Number(process.env.NAVEGAR_PRINTS || 'x');
  const prints = Number.isInteger(o.prints) && o.prints >= 0 ? o.prints : Number.isInteger(fromEnv) && fromEnv >= 0 ? fromEnv : 20;

  log(`Evidências em ${folder}`);
  log(`Playwright ${pw.version} (${pw.origin})`);
  const browsers = await browserFor(pw);
  log(config ? `Configuração do produto: ${path.relative(cwd, config) || config} (herdada; relatórios, prints, trace e vídeo vêm da plataforma)` : `Suítes em ${path.relative(cwd, folderArg) || '.'} (sem configuração do produto)`);

  const screen = await startScreen(o);
  const env = {
    ...process.env, NAVEGAR_SAIDA: folder, NAVEGAR_TMP: tmp, NAVEGAR_CONFIG_PRODUTO: config, NAVEGAR_PASTA: folderArg,
    NAVEGAR_VERSION: pw.version, NAVEGAR_SELECTION: JSON.stringify(o.rest),
    NAVEGAR_SERVIDOR: o.servidor || '', NAVEGAR_URL: o.url || '', NAVEGAR_PRINTS: String(prints),
    NAVEGAR_TELA_ATIVA: screen ? '1' : '', NAVEGAR_LENTO: String(o.lento > 0 ? o.lento : process.env.NAVEGAR_LENTO || ''), NAVEGAR_PLAYWRIGHT: pw.dir, FORCE_COLOR: '0', PLAYWRIGHT_HTML_OPEN: 'never',
  };
  if (screen) env.DISPLAY = screen.display;
  if (browsers) env.PLAYWRIGHT_BROWSERS_PATH = browsers;
  if (pw.origin === 'da plataforma') {
    // ES module suites import the platform's @playwright/test too (resolver.mjs).
    env.NAVEGAR_GLOBAL = path.dirname(path.dirname(pw.dir));
    env.NODE_OPTIONS = `${process.env.NODE_OPTIONS || ''} --import=${pathToFileURL(path.join(HERE, 'resolver.mjs')).href}`.trim();
  }
  const started = Date.now();
  const child = spawn(process.execPath, [path.join(pw.dir, 'cli.js'), 'test', '--config', PLATFORM_CONFIG, ...o.rest], {cwd, env, stdio: 'inherit'});
  const stop = signal => {
    child.kill(signal);
    if (screen) screen.stop();
  };
  process.on('SIGTERM', () => stop('SIGTERM'));
  process.on('SIGINT', () => stop('SIGINT'));
  const rc = await new Promise(resolve => {
    child.on('error', e => { log('Falha ao iniciar o Playwright: ' + e.message); resolve(1); });
    child.on('close', code => resolve(code === null ? 1 : code));
  });
  if (screen) screen.stop();

  let run = {cases: [], shots: []};
  try { run = JSON.parse(fs.readFileSync(path.join(tmp, 'casos.json'), 'utf8')); } catch {}
  fs.rmSync(tmp, {recursive: true, force: true});
  const s = resumo.build(folder, rc, run.cases, run.shots, (Date.now() - started) / 1000, `navegar (Playwright ${pw.version})`);
  process.stdout.write(resumo.write(folder, s) + '\n');
  const size = folderSize(folder);
  if (size > 200 << 20) log(`Aviso: ${Math.round(size / 1048576)} MB de evidências. Reduza --prints, vídeos ou casos por gate.`);
  return rc === 0 && s.situacao !== 'aprovado' ? 1 : rc;
}

function config() {
  process.stdout.write(`Configuração da plataforma: ${PLATFORM_CONFIG}

navegar executar usa essa configuração e herda a do produto (playwright.config.* da pasta
atual ou --config): pasta de testes, projetos, webServer, baseURL, tempos, tentativas e
workers continuam os do produto. A plataforma define relatórios (xunit, HTML e resumo),
pastas de saída, prints, trace e vídeo. Não é preciso mudar a configuração nem as suítes.

Para rodar fora do navegar com as mesmas regras, chame o Playwright com a configuração da
plataforma e as variáveis que o navegar define:
  NAVEGAR_CONFIG_PRODUTO=$PWD/playwright.config.ts NAVEGAR_SAIDA=/tmp/ev NAVEGAR_TMP=/tmp/pw \\
  npx playwright test --config ${PLATFORM_CONFIG}
`);
  return 0;
}

const argv = process.argv.slice(2);
const command = (argv.shift() || 'ajuda').toLowerCase();
const commands = {executar: executar, run: executar, config};
if (!commands[command]) {
  process.stdout.write(USAGE);
  process.exit(['ajuda', 'help', '-h', '--help'].includes(command) ? 0 : 2);
}
process.exitCode = await commands[command](argv);

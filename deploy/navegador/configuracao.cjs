// Builds the Playwright configuration of one `navegar executar` run: the product's own
// configuration (when it has one) with the platform's evidence settings on top.
//
// From the product, everything is kept (test folder, projects, webServer, baseURL, timeouts,
// retries, workers, expect...). Relative paths of the product configuration are resolved
// against its folder, because this file lives elsewhere. The platform replaces only what makes
// the evidence contract: reporters, output folders, screenshot, trace and video, and the
// headed/headless mode when the live screen is on.
'use strict';
const path = require('node:path');

// Evidence defaults: one screenshot at the end of every case (its final state) and on every
// failure; trace and video kept only for failures. The reporter caps the screenshots of
// passing cases (NAVEGAR_PRINTS).
const EVIDENCE = {screenshot: 'on', trace: 'retain-on-failure', video: 'retain-on-failure'};

function resolver(dir) {
  return p => (typeof p === 'string' && p && !path.isAbsolute(p) ? path.resolve(dir, p) : p);
}

function lista(v) {
  return v === undefined ? undefined : Array.isArray(v) ? v : [v];
}

// The cases a human waived in the demand (PRAXIS_WAIVED_CASES, one per line), as Playwright
// matches them: the title path joined by spaces. A name is the case title or its path with " > "
// (as the summary of the reporter shows it); it matches only a whole title, never part of one.
function dispensados(nomes) {
  const escape = s => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  return (nomes || []).map(n => String(n).trim()).filter(Boolean)
    .map(n => new RegExp('(?:^|\\s)' + escape(n.split(/\s+>\s+/).join(' ')) + '(?:\\s@\\S+)*\\s*$'));
}

// Reads the waived cases of the gate: the variable (Linux) or the file it names (Windows, where a
// variable cannot hold a line break).
function lerDispensados(env, fs) {
  let text = env.PRAXIS_WAIVED_CASES || '';
  if (!text && env.PRAXIS_WAIVED_CASES_FILE) {
    try { text = fs.readFileSync(env.PRAXIS_WAIVED_CASES_FILE, 'utf8'); } catch { text = ''; }
  }
  return text.split(/\r?\n/).map(s => s.trim()).filter(Boolean);
}

// o: {base (product config object or {}), dir (product config folder or cwd), pasta (test
// folder when there is no product config), saida (evidence folder), tmp (scratch folder),
// servidor, url, tela (headed on the live screen), lento (slowMo in ms), prints, relator
// (reporter file)}.
function montar(o) {
  const base = o.base || {};
  const abs = resolver(o.dir);
  const cfg = {...base};
  cfg.testDir = abs(base.testDir) || o.pasta || o.dir;
  for (const k of ['snapshotDir', 'tsconfig']) if (base[k]) cfg[k] = abs(base[k]);
  for (const k of ['globalSetup', 'globalTeardown']) {
    if (base[k] !== undefined) cfg[k] = Array.isArray(base[k]) ? base[k].map(abs) : abs(base[k]);
  }
  if (typeof base.snapshotPathTemplate === 'string' && !base.snapshotPathTemplate.startsWith('{') && !path.isAbsolute(base.snapshotPathTemplate)) {
    cfg.snapshotPathTemplate = path.join(o.dir, base.snapshotPathTemplate);
  }
  // Scratch output (tmpfs): the reporters copy what is kept; navegar removes it at the end.
  cfg.outputDir = path.join(o.tmp, 'resultados');
  cfg.preserveOutput = 'always';
  cfg.forbidOnly = true;
  cfg.reporter = [
    [o.relator, {saida: o.saida, tmp: o.tmp, prints: o.prints}],
    ['junit', {outputFile: path.join(o.saida, 'xunit.xml')}],
    ['html', {outputFolder: path.join(o.saida, 'relatorio'), open: 'never'}],
  ];
  const forced = {...EVIDENCE};
  if (o.tela) forced.headless = false;
  const use = (u, root) => {
    const out = {...(u || {}), ...forced};
    if (root && o.url && !out.baseURL) out.baseURL = o.url;
    if (o.tela || o.lento) {
      const launch = {...((u || {}).launchOptions || {})};
      // One window at the top left of the virtual screen, the size of the screen.
      if (o.tela) launch.args = [...(launch.args || []), '--window-position=0,0', '--window-size=1280,800'];
      // A pause after every browser action, for people watching the live screen.
      if (o.lento) launch.slowMo = o.lento;
      out.launchOptions = launch;
    }
    if (typeof out.storageState === 'string') out.storageState = abs(out.storageState);
    return out;
  };
  cfg.use = use(base.use, true);
  if (Array.isArray(base.projects)) {
    cfg.projects = base.projects.map((p, i) => {
      const q = {...p, use: use(p.use, false)};
      if (p.testDir) q.testDir = abs(p.testDir);
      if (p.snapshotDir) q.snapshotDir = abs(p.snapshotDir);
      // A project folder relative to this file would land in the platform folder (read-only).
      q.outputDir = path.join(o.tmp, 'resultados', String(p.name || 'projeto-' + (i + 1)).replace(/[^\w.-]+/g, '-'));
      return q;
    });
  }
  let servers = lista(base.webServer);
  if (servers) {
    // The server starts in the product folder, as it would with the product configuration.
    servers = servers.map(s => ({...s, cwd: abs(s.cwd) || o.dir}));
  } else if (o.servidor) {
    servers = [{command: o.servidor, url: o.url, cwd: o.dir, reuseExistingServer: false, timeout: 120000}];
  }
  if (servers) cfg.webServer = servers.length === 1 ? servers[0] : servers;
  // Waived cases are left out of the run, added to what the product already leaves out. A project
  // with its own grepInvert ignores the one of the configuration, so it gets them too.
  const fora = dispensados(o.dispensados);
  if (fora.length) {
    cfg.grepInvert = [...(lista(base.grepInvert) || []), ...fora];
    if (cfg.projects) cfg.projects = cfg.projects.map(p => (p.grepInvert === undefined ? p : {...p, grepInvert: [...lista(p.grepInvert), ...fora]}));
  }
  return cfg;
}

module.exports = {montar, EVIDENCE, dispensados, lerDispensados};

'use strict';
// The reporter writes observations while the suite runs. Only the controller
// assigns CaseIDs and failure signatures after validating and masking them.
const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const VERSION = 'praxis-cases-v1';
const hash = b => crypto.createHash('sha256').update(b).digest('hex');
const relative = f => path.relative(process.cwd(), f).split(path.sep).join('/');

function seed(folder, version = '') {
  fs.mkdirSync(folder, {recursive:true});
  fs.writeFileSync(path.join(folder,'casos.json'),JSON.stringify({version:VERSION,adapter:'playwright',tool_version:version,
    configuration:'{}',selection:[],complete:false,reason:'a ferramenta não concluiu o preparo da suíte',expected:0,cases:[]}));
}

function identity(t) {
  const suite = [];
  for (let p = t.parent; p; p = p.parent) if (p.type === 'describe') suite.unshift(p.title);
  const file = relative(path.resolve(t.location.file));
  let source = '';
  try { source = hash(fs.readFileSync(t.location.file)); } catch {}
  return {file, suite, project: t.parent?.project?.()?.name || '', name: t.title,
    variant: t.repeatEachIndex ? `repeat:${t.repeatEachIndex}` : '', source_digest: source,
    status: 'not_run', reason: 'pending', expected_failure: false, attempts: [], evidence: []};
}

function configuration(config) {
  const omit = new Set(['reporter', 'outputDir', 'configFile']);
  const clean = value => {
    if (value instanceof RegExp) return String(value);
    if (typeof value === 'function') return String(value);
    if (Array.isArray(value)) return value.map(clean);
    if (value && typeof value === 'object') return Object.fromEntries(Object.keys(value).sort().filter(k => !omit.has(k)).map(k => [k, clean(value[k])]));
    return typeof value === 'string' ? value.split(process.cwd()).join('{workspace}') : value;
  };
  return JSON.stringify(clean(config));
}

class Cases {
  constructor(folder) { this.folder = folder; this.entries = new Map(); }
  begin(config, suite) {
    for (const t of suite.allTests()) this.entries.set(t, identity(t));
    this.report = {version: VERSION, adapter: 'playwright', tool_version: config.version || process.env.NAVEGAR_VERSION || '',
      configuration: configuration(config), selection: JSON.parse(process.env.NAVEGAR_SELECTION || '[]'),
      complete: false, reason: 'execução em andamento', expected: this.entries.size, cases: [...this.entries.values()]};
    this.write();
  }
  endTest(t, r, evidence) {
    if (!this.report) return;
    const c = this.entries.get(t); if (!c) { this.error(); this.write(); return; }
    const status = r.status === 'passed' ? 'passed' : r.status === 'skipped' || r.status === 'interrupted' ? 'not_run' : 'failed';
    const failure = status === 'failed';
    // Full assertion message: neither expected/received values nor numbers are
    // collapsed into a generic signature. Stack/call-log remain in the raw report.
    const message = (r.errors?.length ? r.errors : r.error ? [r.error] : []).map(e => String(e.message || e.value || '')).join('\n').replace(/\u001b\[[0-9;]*[A-Za-z]/g, '');
    const reason = r.status === 'skipped' ? 'skipped' : r.status === 'interrupted' ? 'interrupted' : '';
    c.attempts.push({status, reason, failure_type: failure ? (r.status === 'timedOut' ? 'timeout' : 'test_error') : '',
      message: failure ? message || r.status : '', duration_ms: Math.max(0, r.duration || 0), duration_complete: !['interrupted','timedOut'].includes(r.status), evidence});
    c.status = status; c.reason = reason; c.evidence = [...new Set([...c.evidence, ...evidence])];
    c.expected_failure = t.expectedStatus === 'failed' && r.status === 'failed';
    this.write();
  }
  end(result) {
    if (!this.report) return;
    this.report.complete = ['passed', 'failed'].includes(result.status) && this.report.cases.every(c => c.reason !== 'pending' && c.reason !== 'interrupted');
    // A per-test timeout is a completed observation of an incomplete duration.
    this.report.reason = this.report.complete ? '' : `execução ${result.status}`;
    this.write();
  }
  error() { this.globalError = true; if (this.report) { this.report.complete = false; this.report.reason = 'erro fora dos casos'; } }
  write() {
    if (this.globalError) { this.report.complete = false; this.report.reason = 'erro fora dos casos'; }
    fs.mkdirSync(this.folder, {recursive: true});
    const file = path.join(this.folder, 'casos.json');
    fs.writeFileSync(file + '.tmp', JSON.stringify(this.report));
    fs.renameSync(file + '.tmp', file);
  }
}
module.exports = {Cases, identity, configuration, seed};

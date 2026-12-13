// Playwright reporter of navegar: prints the progress in readable lines (they reach the live
// panel of Praxis while the suite runs), picks the screenshots that go to prints/ and
// records the result of every case for the summary (resumo.cjs, written by navegar.mjs).
//
// Screenshot volume: every failure keeps its screenshots; passing cases keep theirs up to the
// `prints` option (NAVEGAR_PRINTS, 20 by default). Past that limit the screenshot of a passing
// case is also left out of the HTML report: the attachment is removed here, before the HTML
// reporter (listed after this one) builds the report at the end.
'use strict';
const fs = require('node:fs');
const path = require('node:path');
const {Cases} = require('./casos.cjs');

const ANSI = /\u001b\[[0-9;]*[A-Za-z]/g;
// Steps written by the suite (test.step), assertions and browser actions; hooks and fixtures
// show their inner actions only.
const USER = new Set(['test.step', 'expect', 'pw:api']);
const SECRET = /senha|password|passwd|secret|segredo|token|chave/i;

function out(line) {
  process.stdout.write('[navegar] ' + line + '\n');
}

function seconds(ms) {
  return (Math.max(ms, 0) / 1000).toFixed(1).replace('.', ',') + ' s';
}

// message is the useful part of a Playwright error: the lines before the call log, joined.
function message(error) {
  if (!error) return '';
  const text = String(error.message || error.value || '').replace(ANSI, '');
  const lines = [];
  for (const line of text.split('\n')) {
    if (/^\s*Call log:/.test(line)) break;
    if (line.trim()) lines.push(line.trim());
  }
  const joined = lines.join(' | ');
  return joined.length > 500 ? joined.slice(0, 500) + '…' : joined;
}

// Values typed in fields that look like passwords are not shown.
function stepTitle(title) {
  const m = /^Fill "(.*)" (.+)$/s.exec(title);
  if (m && SECRET.test(m[2])) return `Fill "***" ${m[2]}`;
  return title.replace(/\s+/g, ' ');
}

function forget(steps, attachment) {
  for (const step of steps || []) {
    const i = (step.attachments || []).indexOf(attachment);
    if (i >= 0) step.attachments.splice(i, 1);
    forget(step.steps, attachment);
  }
}

function slug(text, n = 50) {
  const s = String(text).normalize('NFD').replace(/[̀-ͯ]/g, '').replace(/[^A-Za-z0-9]+/g, '-').replace(/^-+|-+$/g, '');
  return (s || 'caso').slice(0, n).replace(/-+$/, '');
}

class Relator {
  constructor(options = {}) {
    this.saida = options.saida;
    this.tmp = options.tmp;
    this.max = Number(options.prints) >= 0 ? Number(options.prints) : 20;
    this.kept = 0; // screenshots of passing cases kept
    this.trimmed = 0;
    this.seq = 0;
    this.shots = [];
    this.caseResults = new Cases(this.saida);
  }

  printsToStdio() {
    return true;
  }

  names(test) {
    const parts = test.titlePath().filter(Boolean);
    return {suite: parts.slice(0, -1).join(' > '), caso: test.title};
  }

  onBegin(config, suite) {
    this.suite = suite;
    this.caseResults.begin(config, suite);
    const tests = suite.allTests();
    const files = new Set(tests.map(t => t.location.file)).size;
    out(`${tests.length} caso(s) em ${files} arquivo(s); ${config.workers} navegador(es) em paralelo`);
  }

  onTestBegin(test, result) {
    out(`-> Caso: ${this.names(test).caso}${result.retry ? ` (nova tentativa ${result.retry})` : ''}`);
  }

  onStepEnd(test, result, step) {
    if (!USER.has(step.category)) return;
    // Fixture work (launching the browser, creating and closing pages) is not the suite's.
    for (let p = step.parent; p; p = p.parent) if (USER.has(p.category) || p.category === 'fixture') return;
    const mark = step.error ? 'FALHOU' : 'ok    ';
    const tail = step.error ? ': ' + message(step.error) : '';
    out(`   ${mark} ${stepTitle(step.title)} (${seconds(step.duration)})${tail}`);
  }

  onTestEnd(test, result) {
    const {suite, caso} = this.names(test);
    const failed = result.status !== test.expectedStatus;
    const lines = [];
    const evidence = [];
    for (let i = 0; i < result.attachments.length; i++) {
      const a = result.attachments[i];
      if (!/^image\//.test(a.contentType) || (!a.path && !a.body)) continue;
      if (!failed && this.kept >= this.max) {
        // The step that took it lists the same attachment: the HTML report looks it up there.
        result.attachments.splice(i--, 1);
        forget(result.steps, a);
        this.trimmed++;
        continue;
      }
      const tag = a.name === 'screenshot' ? (failed ? 'FALHA' : 'final') : slug(a.name.replace(/^confer[eê]ncia:\s*/i, 'conferencia-'), 40);
      const ext = a.contentType === 'image/jpeg' ? '.jpg' : '.png';
      const file = `prints/${String(++this.seq).padStart(2, '0')}-${slug(caso)}-${tag}${ext}`;
      try {
        fs.mkdirSync(path.join(this.saida, 'prints'), {recursive: true});
        if (a.path) fs.copyFileSync(a.path, path.join(this.saida, file));
        else fs.writeFileSync(path.join(this.saida, file), a.body);
      } catch (e) {
        lines.push(`          print não copiado (${e.message})`);
        continue;
      }
      if (!failed) this.kept++;
      this.shots.push({suite, caso, arquivo: file});
      evidence.push(file);
      lines.push(`          print: ${file}`);
    }
    const verdict = failed ? 'REPROVADO' : result.status === 'skipped' ? 'IGNORADO' : 'APROVADO';
    const tail = failed ? ': ' + (message(result.error) || result.status) : '';
    out(`<- ${verdict}: ${caso} (${seconds(result.duration)})${tail}`);
    for (const line of lines) out(line);
    this.caseResults.endTest(test, result, evidence);
  }

  onError(error) {
    this.caseResults.error();
    out('ERRO: ' + message(error));
  }

  // printsToStdio() true: Playwright hands all output to this reporter. Without these two the
  // output of the product's webServer (why the application did not start) and of console.log in
  // the suite would be lost. Server output has no test; suite output goes under its case.
  onStdOut(chunk, test) {
    this.stdio(chunk, test);
  }

  onStdErr(chunk, test) {
    this.stdio(chunk, test);
  }

  stdio(chunk, test) {
    const text = (Buffer.isBuffer(chunk) ? chunk.toString('utf8') : String(chunk)).replace(ANSI, '');
    const label = test ? '   saída: ' : 'servidor: ';
    for (const line of text.split(/\r?\n/)) if (line.trim()) out(label + line.trimEnd());
  }

  onEnd(result) {
    this.caseResults.end(result);
    const cases = (this.suite ? this.suite.allTests() : []).map(t => {
      const outcome = t.outcome();
      const last = t.results[t.results.length - 1];
      const {suite, caso} = this.names(t);
      const situacao = outcome === 'skipped' ? 'ignorado' : outcome === 'unexpected' ? 'reprovado' : 'aprovado';
      let mensagem = '';
      if (outcome === 'unexpected') mensagem = message(last && last.error) || (last ? last.status : 'não executado');
      if (outcome === 'flaky') mensagem = 'instável: passou numa nova tentativa';
      return {suite, caso, situacao, mensagem};
    });
    if (this.trimmed) out(`${this.trimmed} print(s) de casos aprovados ficaram de fora das evidências (limite de ${this.max}; NAVEGAR_PRINTS)`);
    fs.writeFileSync(path.join(this.tmp, 'casos.json'), JSON.stringify({status: result.status, cases, shots: this.shots}));
  }
}

module.exports = Relator;

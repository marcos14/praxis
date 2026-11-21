// Evidence summary of one run: resumo.json for machines and agents, resumo.txt for people.
// Same format as the summary of the robo (deploy/robo/uirobot/summary.py), so the controller,
// the agents and the people read both tools the same way.
//
// The evidence folder of a run holds: xunit.xml (result per case), relatorio/ (Playwright HTML
// report, with the trace and video of failures), prints/ (screenshots), resumo.json and
// resumo.txt.
'use strict';
const fs = require('node:fs');
const path = require('node:path');

const FILES = {relatorio: 'relatorio/index.html', xunit: 'xunit.xml'};

// cases: [{suite, caso, situacao: aprovado|reprovado|ignorado, mensagem}];
// shots: [{suite, caso, arquivo}] with arquivo relative to the folder.
function build(folder, rc, cases, shots, seconds, tool) {
  const byCase = new Map();
  for (const s of shots) {
    const key = s.suite + '\u0000' + s.caso;
    if (!byCase.has(key)) byCase.set(key, []);
    byCase.get(key).push(s.arquivo);
  }
  for (const c of cases) c.prints = byCase.get(c.suite + '\u0000' + c.caso) || [];
  const count = {
    total: cases.length,
    aprovados: cases.filter(c => c.situacao === 'aprovado').length,
    falhas: cases.filter(c => c.situacao === 'reprovado').length,
    ignorados: cases.filter(c => c.situacao === 'ignorado').length,
  };
  let verdict = 'erro'; // Playwright did not run the cases (invalid configuration, no case selected, interrupted)
  if (rc === 0 && count.total && !count.falhas) verdict = 'aprovado';
  else if (count.falhas) verdict = 'reprovado';
  const out = {
    ferramenta: tool || 'navegar (Playwright)', situacao: verdict, codigo_saida: rc, casos: count,
    duracao_s: Math.round(seconds * 10) / 10, pasta: path.resolve(folder), casos_detalhe: cases,
    prints: shots.length,
  };
  for (const [k, v] of Object.entries(FILES)) if (fs.existsSync(path.join(folder, v))) out[k] = v;
  return out;
}

function render(s) {
  const c = s.casos;
  const head = {aprovado: 'APROVADO', reprovado: 'REPROVADO', erro: 'ERRO'}[s.situacao];
  const lines = ['== Resumo do navegar',
    `Resultado: ${head} - ${c.total} caso(s): ${c.aprovados} aprovado(s), ${c.falhas} com falha, ` +
    `${c.ignorados} ignorado(s) (${String(s.duracao_s).replace('.', ',')} s)`];
  if (s.situacao === 'erro') lines.push(`O Playwright terminou com código ${s.codigo_saida} sem executar casos: veja as mensagens acima.`);
  const failed = s.casos_detalhe.filter(x => x.situacao === 'reprovado');
  if (failed.length) {
    lines.push('Falhas:');
    for (const x of failed) {
      lines.push(`  - ${x.suite} > ${x.caso}: ${x.mensagem}`);
      for (const p of x.prints.slice(-3)) lines.push(`    print: ${p}`);
    }
  }
  lines.push(`Pasta das evidências: ${s.pasta}`);
  const files = ['relatorio', 'xunit'].filter(k => s[k]).map(k => s[k]).concat('resumo.json');
  lines.push(`Relatório: ${files.join(', ')}; prints: ${s.prints} em prints/`);
  return lines.join('\n');
}

function write(folder, s) {
  fs.mkdirSync(folder, {recursive: true});
  fs.writeFileSync(path.join(folder, 'resumo.json'), JSON.stringify(s, null, 2));
  const text = render(s);
  fs.writeFileSync(path.join(folder, 'resumo.txt'), text + '\n');
  return text;
}

module.exports = {build, render, write, FILES};

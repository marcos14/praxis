# -*- coding: utf-8 -*-
"""Evidence summary of one run: resumo.json for machines and agents, resumo.txt for people.

The evidence folder of a run holds: xunit.xml (result per case), output.xml, log.html and
report.html (Robot reports), prints/ (screenshots), prints.jsonl (which case and step took each
screenshot), resumo.json and resumo.txt.
"""
import json
import os

FILES = {'relatorio': 'log.html', 'report': 'report.html', 'xunit': 'xunit.xml', 'output': 'output.xml'}


def read_prints(folder):
    shots = []
    try:
        with open(os.path.join(folder, 'prints.jsonl'), encoding='utf-8') as f:
            for line in f:
                line = line.strip()
                if line:
                    try:
                        shots.append(json.loads(line))
                    except ValueError:
                        pass
    except OSError:
        pass
    return shots


def build(folder, rc, cases, shots, seconds):
    """cases: list of dicts (suite, caso, situacao: aprovado|reprovado|ignorado, mensagem)."""
    by_case, by_name = {}, {}
    for s in shots:
        by_case.setdefault((s.get('suite', ''), s.get('caso', '')), []).append(s.get('arquivo', ''))
        by_name.setdefault(s.get('caso', ''), []).append(s.get('arquivo', ''))
    for c in cases:
        c['prints'] = by_case.get((c['suite'], c['caso'])) or by_name.get(c['caso'], [])
    count = {'total': len(cases), 'aprovados': sum(c['situacao'] == 'aprovado' for c in cases),
             'falhas': sum(c['situacao'] == 'reprovado' for c in cases), 'ignorados': sum(c['situacao'] == 'ignorado' for c in cases)}
    if rc == 0 and count['total'] and not count['falhas']:
        verdict = 'aprovado'
    elif count['falhas']:
        verdict = 'reprovado'
    else:
        verdict = 'erro'   # Robot did not run the cases (invalid suite, no case selected, interrupted)
    out = {'ferramenta': 'robo (Robot Framework + uirobot)', 'situacao': verdict, 'codigo_saida': rc, 'casos': count,
           'duracao_s': round(seconds, 1), 'pasta': os.path.abspath(folder), 'casos_detalhe': cases,
           'prints': len(shots)}
    out.update({k: v for k, v in FILES.items() if os.path.exists(os.path.join(folder, v))})
    return out


def from_output(folder, rc, seconds):
    """Summary from output.xml of the run (Robot API), or an error summary without it."""
    cases = []
    output = os.path.join(folder, 'output.xml')
    result = None
    if os.path.exists(output):
        from robot.api import ExecutionResult
        try:
            result = ExecutionResult(output)
        except Exception:
            result = None
    if result is not None:
        for t in result.suite.all_tests:
            cases.append({'suite': t.parent.full_name if t.parent else '', 'caso': t.name,
                          'situacao': {'PASS': 'aprovado', 'FAIL': 'reprovado', 'SKIP': 'ignorado'}.get(t.status, t.status.lower()),
                          'mensagem': t.message or ''})
    from . import cases as contract
    # Keep the listener's observations (including retry history) when available;
    # invalid XML never turns them into a complete execution.
    manifest = os.path.join(folder, 'casos.json')
    if not os.path.exists(manifest):
        contract.from_output(folder, result, rc)
    elif result is None or rc >= 250:
        try:
            with open(manifest, encoding='utf-8') as stream:
                observed = json.load(stream)
            observed.update(complete=False, reason='resultado Robot ausente, interrompido ou inválido')
            contract.write(folder, observed)
        except (OSError, ValueError):
            contract.from_output(folder, None, rc)
    return build(folder, rc, cases, read_prints(folder), seconds)


def render(s):
    c = s['casos']
    head = {'aprovado': 'APROVADO', 'reprovado': 'REPROVADO', 'erro': 'ERRO'}[s['situacao']]
    lines = ['== Resumo do robô',
             f'Resultado: {head} - {c["total"]} caso(s): {c["aprovados"]} aprovado(s), {c["falhas"]} com falha, '
             f'{c["ignorados"]} ignorado(s) ({str(s["duracao_s"]).replace(".", ",")} s)']
    if s['situacao'] == 'erro':
        lines.append(f'O Robot Framework terminou com código {s["codigo_saida"]} sem executar casos: veja as mensagens acima.')
    failed = [x for x in s['casos_detalhe'] if x['situacao'] == 'reprovado']
    if failed:
        lines.append('Falhas:')
        for x in failed:
            lines.append(f'  - {x["suite"]} > {x["caso"]}: {x["mensagem"]}')
            lines += [f'    print: {p}' for p in x['prints'][-3:]]
    lines.append(f'Pasta das evidências: {s["pasta"]}')
    files = [s[k] for k in ('relatorio', 'report', 'xunit') if k in s] + ['resumo.json']
    lines.append(f'Relatório: {", ".join(files)}; prints: {s["prints"]} em prints/')
    return '\n'.join(lines)


def write(folder, s):
    os.makedirs(folder, exist_ok=True)
    with open(os.path.join(folder, 'resumo.json'), 'w', encoding='utf-8') as f:
        json.dump(s, f, ensure_ascii=False, indent=2)
    text = render(s)
    with open(os.path.join(folder, 'resumo.txt'), 'w', encoding='utf-8') as f:
        f.write(text + '\n')
    return text

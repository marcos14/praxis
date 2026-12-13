# -*- coding: utf-8 -*-
"""The robo command: runs suites, inspects screens and shows help."""
import os
import shlex
import sys
import time

CORE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
GUIDE = os.path.join(CORE, 'GUIA.md')

USAGE = f"""robo: testes de navegação em programas Windows (Robot Framework + biblioteca uirobot)

  robo executar [--saida PASTA] [--fontes PASTA] [opções do Robot] SUÍTE_OU_PASTA...
      Roda as suítes .robot. Mostra o andamento passo a passo, grava as evidências e termina
      com código diferente de zero se algum caso falhou. Opções do Robot passam direto
      (--test, --include, --variable NOME:valor...).
  robo inspecionar [--abrir EXE [--args "ARGUMENTOS"] [--esperar S] | --pid N | --processo NOME]
                   [--janela TÍTULO_OU_CLASSE] [--todos] [--fontes PASTA] [--saida PASTA]
      Mostra o que o robô enxerga nas janelas abertas (ou no programa que --abrir abre e
      fecha): classe, nome, rótulo, campo, estado e texto de cada controle, abas, listas.
  robo mapa ARQUIVO.dfm      componentes de um .dfm, sem abrir o programa
  robo palavras              palavras-chave da biblioteca, com a ajuda de cada uma
  robo ajuda                 esta ajuda

Evidências (--saida; padrão: %PRAXIS_EVIDENCE% ou .\\robo-evidencias): xunit.xml, log.html,
report.html, output.xml, prints\\, prints.jsonl, resumo.json e resumo.txt. Se a pasta já tiver
uma execução, a nova vai para uma subpasta execucao-N.
Fontes (.dfm) para dar nome aos controles: --fontes, %ROBO_FONTES% ou a pasta atual.
Guia para escrever testes: {GUIDE}
"""


def _option(args, name, default=None, flag=False):
    """Removes --name [value] from args and returns the value (True for a flag)."""
    if name not in args:
        return default
    i = args.index(name)
    if flag:
        del args[i]
        return True
    if i + 1 >= len(args):
        raise SystemExit(f'robo: {name} precisa de um valor')
    value = args[i + 1]
    del args[i:i + 2]
    return value


def evidence_base(saida):
    return os.path.abspath(saida or os.environ.get('PRAXIS_EVIDENCE') or 'robo-evidencias')


def run_folder(base):
    """The folder of this run: base itself, or base/execucao-N when base already has a run."""
    if not any(os.path.exists(os.path.join(base, f)) for f in ('output.xml', 'log.html', 'resumo.json')):
        return base
    n = 2
    while os.path.exists(os.path.join(base, f'execucao-{n}')):
        n += 1
    return os.path.join(base, f'execucao-{n}')


def executar(args):
    from . import summary
    from . import cases
    saida = _option(args, '--saida')
    fontes = _option(args, '--fontes')
    folder = run_folder(evidence_base(saida))
    cases.write(folder, cases.report([], '[]', False, 'a ferramenta não concluiu o preparo da suíte'))
    if not args:
        print('robo executar: informe a suíte (.robot) ou a pasta das suítes.\n\n' + USAGE)
        return 2
    if fontes:
        os.environ['ROBO_FONTES'] = os.path.abspath(fontes)
    os.makedirs(folder, exist_ok=True)
    from robot import run_cli
    print(f'[robo] Evidências em {folder}', flush=True)
    print('[robo] Não use mouse e teclado da sessão enquanto os testes rodam.', flush=True)
    argv = ['--outputdir', folder, '--xunit', 'xunit.xml', '--pythonpath', CORE, '--pythonpath', os.getcwd(),
            '--listener', 'uirobot.progress.Progress', '--listener', 'uirobot.cases.Cases', '--console', 'quiet']
    import json
    os.environ['ROBO_CASES_DIR'] = folder
    os.environ['ROBO_CASES_CONFIG'] = json.dumps(args, ensure_ascii=False)
    # Cases a human waived in the demand leave the run (waived.py); a run left without cases is
    # not an error, the gate was waived.
    from .waived import names
    left_out = names()
    if left_out:
        print(f'[robo] Fora desta execução por decisão humana na demanda: {"; ".join(left_out)}', flush=True)
        argv += ['--prerunmodifier', 'uirobot.waived.Waived', '--runemptysuite']
    argv += args
    started = time.time()
    rc = run_cli(argv, exit=False)
    s = summary.from_output(folder, rc, time.time() - started)
    print(summary.write(folder, s), flush=True)
    if rc == 0 and s['situacao'] != 'aprovado':
        rc = 1
    return rc


def inspecionar(args):
    from . import inspection
    from .drivers import get_driver
    opened = _option(args, '--abrir')
    app_args = shlex.split(_option(args, '--args', ''), posix=False)
    wait = float(_option(args, '--esperar', '2'))
    pid = _option(args, '--pid')
    process = _option(args, '--processo')
    title = _option(args, '--janela')
    everything = _option(args, '--todos', flag=True)
    fontes = _option(args, '--fontes') or os.environ.get('ROBO_FONTES') or os.getcwd()
    saida = _option(args, '--saida')
    driver = get_driver(_option(args, '--driver', 'vcl'), fontes)
    if args:
        title = title or args[0]
    return inspection.run(driver, opened, pid, process, title, wait, evidence_base(saida), everything, app_args)


def mapa(args):
    from .dfm import label_for, read, walk
    if not args:
        print('robo mapa: informe o arquivo .dfm')
        return 2
    root, _ = read(args[0])
    print(f'{root.cls} {root.name} "{root.caption}"')
    for o in walk(root):
        if o is root or o.cls in ('TLabel', 'TStaticText'):
            continue
        extra = [f'rótulo="{label_for(o)}"' if label_for(o) else '', f'campo={o.data_field}' if o.data_field else '',
                 f'texto="{o.caption}"' if o.caption else '', f'dica="{o.hint}"' if o.hint else '',
                 'desabilitado' if o.flags.get('Enabled') == 'False' else '',
                 'oculto' if o.flags.get('Visible') == 'False' or o.flags.get('TabVisible') == 'False' else '']
        print(f'  {o.cls:<22} {o.path():<44} {" ".join(x for x in extra if x)}')
    return 0


def palavras(args):
    from robot.libdoc import LibraryDocumentation
    doc = LibraryDocumentation('uirobot.UIRobot')
    for kw in doc.keywords:
        print(f'{kw.name}    {"    ".join(str(a) for a in kw.args)}')
        print(f'    {kw.short_doc}')
    print(f'\nGuia: {GUIDE}')
    return 0


def main(argv=None):
    args = list(sys.argv[1:] if argv is None else argv)
    command = args.pop(0).lower() if args else 'ajuda'
    commands = {'executar': executar, 'run': executar, 'inspecionar': inspecionar, 'inspect': inspecionar,
                'mapa': mapa, 'palavras': palavras}
    if command not in commands:
        print(USAGE)
        return 0 if command in ('ajuda', 'help', '-h', '--help', '/?') else 2
    return commands[command](args)

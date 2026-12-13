# robo: núcleo genérico de testes de navegação

Testa programas Windows pela tela, com Robot Framework: a biblioteca `uirobot.UIRobot` e o
comando `robo` (executar suítes, inspecionar telas, ajuda). Guia de uso para agentes:
[GUIA.md](GUIA.md).

**Origem.** Derivado da automação de testes de um time de QA para o ERP
deles (Robot Framework + biblioteca Python que fala com o Windows por ctypes). Daqui vieram o
acesso ao Windows (janelas, controles, foco, mouse e teclado reais, prints, memória de outro
processo para barras e abas), a leitura de `.dfm` e o cruzamento por posição que dá nome aos
controles, o localizador por caminho no estilo TestComplete, as mensagens e os nomes das
palavras-chave em português, para que as suítes do QA migrem com pouco atrito. Ficaram de fora
as partes do ERP: login, abertura de tela por código (Ctrl+E), classes de form fixas, rastro de
telemetria, banco Firebird, config.ini, Painel de Testes e integração com Azure DevOps.

## Estrutura

| Arquivo | Papel |
|---|---|
| `robo.cmd`, `robo.py` | o comando; usa o Python, o Robot Framework e o Pillow da imagem |
| `uirobot/library.py` | palavras-chave (`uirobot.UIRobot`) e prints automáticos |
| `uirobot/drivers/__init__.py` | contrato entre palavras-chave e uma tecnologia de interface (`Driver`, `Element`) |
| `uirobot/drivers/vcl.py` | driver Delphi/VCL: janelas reais + `.dfm` (nome, rótulo, campo, caminho) |
| `uirobot/win32.py` | Windows por ctypes: janelas, foco, SendInput, prints, área de transferência, listas, abas |
| `uirobot/dfm.py` | leitura de `.dfm` em texto e índice de `.dfm` por classe nas fontes |
| `uirobot/app.py` | processo do programa: abrir com argumentos e ambiente, fechar |
| `uirobot/dialogs.py` | mensagens do Windows e diálogos desenhados (lidos por Ctrl+C) |
| `uirobot/paths.py` | sintaxe dos caminhos (`a/b`, `Window(...)`, `Processo(...)`) |
| `uirobot/progress.py` | ouvinte que imprime o andamento passo a passo |
| `uirobot/summary.py` | `resumo.json` e `resumo.txt` |
| `uirobot/cases.py` | `casos.json`: resultados versionados por caso, tentativas e completude |
| `uirobot/inspection.py` | `robo inspecionar` |
| `tests/` | testes sem área de trabalho (`.dfm`, localizador simulado, diálogos, resumo) |

Um driver novo (por exemplo, UI Automation para C#/WinForms/WPF) implementa `Driver` e
`Element` de `uirobot/drivers/__init__.py` e entra em `get_driver`; as palavras-chave não mudam.

## Entrega

O controlador embute esta pasta (deploy/embed.go) e a copia para `C:\w\robo` a cada boot de VM,
em etapas e verificações, com `robo` no PATH, `PRAXIS_ROBO` e `PRAXIS_EVIDENCE`. Mudar o núcleo não
exige imagem nova. Python 3.12, Robot Framework e Pillow vêm da imagem (prepare-runner.cmd).

O relatório `casos.json` usa o contrato `praxis-cases-v1`. O controlador valida seu
conteúdo, confere fontes e evidências e calcula identificadores e assinaturas; a saída do
produto não concede dispensa de falha. Falha no preparo da suíte, interrupção e casos não
executados permanecem distintos de uma reprovação funcional observada.

## Testes

```
python -m unittest discover -s deploy/robo/tests -v
```

Os testes do núcleo não precisam de área de trabalho nem do Robot Framework. Os testes
do contrato por caso executam suítes sintéticas com o Robot Framework instalado; sem ele
ficam explicitamente marcados como ignorados. Nenhum desses testes precisa de uma VM.
No host sem Python, para o núcleo:

```
docker run --rm -v "%CD%\deploy\robo:/robo:ro" python:3.12-slim python -m unittest discover -s /robo/tests -v
```

Para incluir o contrato por caso, instale `robotframework` no ambiente descartável de
validação. A fase 2A foi conferida com Robot Framework 7.5.1 e Python 3.12; isso não
substitui o teste de interação com a área de trabalho Windows.

O teste real (programa Delphi compilado e conduzido numa VM) é
`TestWindowsVMRobo` em internal/runner/winvm_real_test.go.

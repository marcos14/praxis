# Validação da primeira versão

Executada em 2026-11-20 no Windows, com Go 1.26.4 e Docker Desktop em modo Linux.
Os dados de teste ficam separados em data/qa-*. A instalação principal em :8095
foi entregue sem produtos, agentes ou demandas sintéticas.

## Verificações realizadas

| Verificação | Resultado |
|---|---|
| go test ./... | Aprovado |
| go vet ./... | Aprovado |
| Sintaxe de web/app.js e deploy/adapter.mjs | Aprovado |
| Build das imagens controller e runner | Aprovado |
| docker compose config e subida do controlador | Aprovado; health HTTP 200 |
| Pipeline nativo com Git e containers reais | Aprovado |
| Controlador Linux, fila/API e volumes do Windows | Aprovado |
| Navegação Playwright em desktop e celular | Aprovado |

O teste de pipeline usa CLIs determinísticas **somente na imagem runner:test**.
Passa pelos adaptadores Claude/Codex, aplica mudanças, acrescenta testes independentes,
executa node --test em container sem credenciais, revisa o mesmo commit e faz push
em um repositório Git temporário. Também inclui dependência ignorada com link simbólico,
como os links de node_modules/.bin.

O teste do controlador temporário percorre análise, desenvolvimento, testes e revisão
pela fila real. A publicação é bloqueada deliberadamente por falta de credencial de PR.
As APIs GitHub, GitLab e Azure DevOps são verificadas por servidores HTTP locais,
incluindo branch de destino, repetição idempotente e recusa de commit sem aceite.

O teste de interface cobre login, produto, conta inativa, demanda, detalhe, API
autenticada e cancelamento. Capturas ficam em data/qa-interface-3/screens/.
O layout de 390 pixels foi inspecionado e não tem transbordamento horizontal da página.

Os testes de backend incluem separação de contexto, identidades distintas, preservação
de especialista no sorteio, reaproveitamento da função em retrabalho, worktrees separadas,
troca de repositório sem redirecionar demandas antigas, reprovação de gate, alteração
indevida pelo testador, avanço da branch destino, autenticação, CSRF, revogação,
idempotência concorrente, criptografia, caminhos de evidência e limpeza de credenciais
temporárias após interrupção. O caso de symlink nativo pode ser pulado se o Windows
não autorizar a criação desse tipo de arquivo.

## Execução em Windows (2026-11-20)

Imagem de teste win11-runner: Windows 11 limpo mais prepare-runner.cmd, salva como
disco de sobreposição sobre win11-base. Sem Delphi instalado.

| Verificação | Resultado |
|---|---|
| Boot de VM com disco de sobreposição sobre imagem somente leitura | Aprovado; disco inicial de 96 MB |
| prepare-runner.cmd em Windows 11 limpo | Aprovado; cerca de 14 minutos |
| TestWindowsVMReal: gate em VM real, arquivos de ida e volta | Aprovado; 20 a 35 s por gate, boot incluído |
| VM nova a cada gate, código de saída do comando preservado | Aprovado |
| Adaptador iniciando Claude Code e Codex dentro da VM | Aprovado; provedores recusam a chave inválida do teste |
| SSH pela rede Docker interna, sem porta publicada | Aprovado (leitura do banner a partir de outro container) |
| Adaptador no caminho Linux com a CLI de teste | Aprovado para claude e codex |
| Testes unitários do executor, roteador, prompts e exclusões | Aprovado |

Não verificado nesta rodada: etapa completa com conta real em Windows; compilação
Delphi (nenhuma imagem com Delphi e prepare-runner juntos ainda); controlador em
Docker conduzindo uma demanda Windows de ponta a ponta; TestDockerPipeline após a
extração de stage/collect em runner (as imagens runner não estavam construídas).

Achado do teste real: o Codex recusa gravar o parecer no compartilhamento da VM
("path contains a reparse point"). Entrada, saída e credencial passaram a ser copiadas
para C:\w e devolvidas ao final.

### Demanda real em Delphi (2026-11-21)

Imagem delphi12-runner (Windows 11, Delphi 12, prepare-runner.cmd; 20,8 GB compactada),
controlador nativo, duas contas Claude e uma Codex, repositório Git local sem credencial
de PR. Demanda: aplicação VCL de cadastro de livros com SQLite em arquivo.

| Verificação | Resultado |
|---|---|
| TestWindowsVMCheck: dcc32, FireDAC/SQLite e DUnitX em VM descartável | Aprovado; 36 s com boot |
| Análise, desenvolvimento, testes e revisão com contas reais na VM | Executados; Claude e Codex |
| Gates do produto (build e testes DUnitX) em VM nova | Aprovados; 26 a 30 s cada |
| Patch aplicado e commit por etapa na worktree | Aprovado; 6 commits em 3 ciclos |
| Reprovação devolve achados ao desenvolvimento | Aprovado; teste (1x) e revisão (2x) |
| Limpeza de VMs e discos ao final | Aprovado |

A demanda terminou em "Limite de ciclos atingido": a revisão apontou um defeito novo a
cada ciclo. Publicação não foi exercitada. Etapas levaram de 2 a 5 minutos.

Achados corrigidos nesta rodada: o adaptador não liberava a ferramenta PowerShell do
Claude Code no Windows; a análise era recusada ao listar verificações planejadas como
não executadas; o prompt citava o hash do produto, ausente do Git sintético do snapshot;
o prompt não dizia onde registrar testes não executados nem avisava que a sessão SSH
não exibe janelas (sessão 0).

Não verificado: publicação com PR real; controlador em Docker com demanda Windows;
teste de interface gráfica, impossível pela sessão SSH.

### Canal de sessão (2026-11-21)

Imagem delphi12-session: disco de sobreposição sobre delphi12-runner (sem alterá-la) com
o prepare-runner.cmd atual (agente de sessão, Python 3.12.10, Robot Framework 7.5.1,
Pillow 13.0.0); 4,5 GB, ainda não compactada. prepare-runner levou 4 min na primeira
execução e 1,5 min na segunda (idempotente).

| Verificação | Resultado |
|---|---|
| Agente de sessão assume o trabalho na sessão 1 (console, usuário Docker) | Aprovado |
| Gate abre o Bloco de Notas visível e tira captura da tela 1280x800 (PowerShell e Pillow) que volta ao workspace | Aprovado |
| Gate simples com boot, canal session (delphi12-session) | Aprovado; 31 a 38 s |
| Gate simples com boot, canal ssh (delphi12-runner) | Aprovado; 20 a 22 s |
| Arquivos de ida e volta, VM nova a cada gate, código de saída preservado | Aprovado nos dois canais |
| Limite de tempo encerra a VM e remove o container | Aprovado nos dois canais |
| Saída ao vivo: linhas a cada 3 s chegam com 0,5 a 1,7 s de atraso, nos mesmos intervalos | Aprovado (2 execuções) |
| stdout e stderr separados; segredo cortado entre gravações mascarado | Aprovado (teste unitário com o protocolo de arquivos) |
| Adaptador lança Claude Code e Codex na sessão; provedores recusam a chave inválida | Aprovado; 58 a 60 s e 75 a 78 s com boot (ssh: 39 s e 58 s) |
| Imagem sem agente (delphi12-runner) no canal session | Falha em 3,4 min dizendo que falta o agente; o diagnóstico por SSH mostra a sessão 1 ativa e a tarefa inexistente |
| Gate que estoura o tempo no canal session | VM encerrada; diagnóstico por SSH mostra o PING.EXE do gate ainda em execução e o log do agente |

O atraso da saída ao vivo foi medido contra o relógio do convidado, que estava 3 horas à
frente do relógio do host (as respostas dos provedores tinham o horário da VM).

Demanda real no canal session (contas Claude e Codex, imagem delphi12-session): "Quantidade
de livros no título da janela" passou por análise, desenvolvimento, testes com gates e
revisão no primeiro ciclo, em 18,5 min, e parou na publicação por falta de credencial de
PR, como esperado. Análise, testes e revisão conferiram o título na janela real da
aplicação (MainWindowTitle e UI Automation), o que o canal ssh não permitia. As etapas de
teste e revisão levaram cerca de 6 min cada, contra 2 a 4 min na demanda anterior pelo
ssh: os agentes escreveram a automação de interface à mão, com tentativas falhas. Depois
desta rodada o canal session passou a ser o padrão.

Não verificado: controlador em Docker com o canal session; várias VMs de sessão
simultâneas; a imagem delphi12-session compactada.

### Robô de testes de navegação (2026-11-21)

Núcleo genérico em deploy/robo (comando `robo`, biblioteca `uirobot.UIRobot`), entregue pelo
controlador a cada boot; imagem delphi12-session sem alteração, canal session.

| Verificação | Resultado |
|---|---|
| Testes do núcleo sem área de trabalho (.dfm, localizador com janelas simuladas, diálogos, teclas, resumo): 14 casos | Aprovado no container python:3.12-slim e dentro da VM |
| Suítes validadas por `--dryrun` (Robot 7.5) no container antes da VM | Aprovado |
| TestWindowsVMRobo: aplicação VCL de exemplo (internal/runner/testdata/robo) compilada com dcc32 na VM, `robo inspecionar` e `robo executar` como gate do tipo browser | Aprovado; gate de 74 s com boot (suíte 24,9 s) |
| Mouse e teclado reais na sessão da VM: Preencher Campo (inclusive acentos), Clicar, Digitar, Selecionar Linha numa TListView | Aprovado |
| Localizador: rótulo por FocusControl e pela posição, nome do componente, texto do botão, caminho PageControl1/TabCadastro/EditCidade | Aprovado |
| Leitura de TListView (linhas e colunas), abas (TPageControl), estado habilitado | Aprovado |
| Caixa de mensagem do Windows (botões Sim/Não do Windows em português) e formulário de mensagem do Delphi (texto lido por Ctrl+C, botões Yes/No) | Aprovado |
| Caso propositalmente falho | Detectado: 6 aprovados, 1 com falha, gate reprovado, print da falha não vazio, xunit com failures="1" |
| Evidências como artefatos: inspeção, log.html, report.html, output.xml, xunit.xml, resumo.txt/json, 17 prints em gates/01-navegacao | Aprovado (26 arquivos) |
| Andamento ao vivo: a linha do primeiro caso chegou 31 s antes do fim do gate | Aprovado |
| Aplicação real de produto (Livros, branch codex/demand-ccce565eda29eda9b8c0e13b): suíte escrita só a partir de `robo inspecionar`, incluir, validar autor obrigatório, alterar, cancelar e confirmar exclusão, conferindo lista, título e mensagens | Aprovado: 6 de 6 casos, 16 prints; gate de 75 s com boot (suíte 23,5 s) |

Os prints e relatórios das duas execuções ficaram fora do repositório. Testes Go sem VM
cobrem a entrega do núcleo à VM (CRLF nos .cmd, PATH, ORCH_ROBO, ORCH_EVIDENCE), a coleta de
evidências (links descartados, resumo acrescentado uma vez à saída) e a listagem e o
download pela API de artefatos.

Não verificado: um gate de navegação dentro de uma demanda conduzida pelo controlador (a
coleta foi exercida pelo teste real e pelos testes do motor e da API, separadamente); um
agente usando o robo numa etapa; grades desenhadas pelo programa (TDBGrid, TStringGrid),
que o núcleo não lê; frames, barras de ferramentas e TSpeedButton numa aplicação real
(portados do RobotJunsoft e cobertos só pelo localizador simulado); diálogos de tarefa
(aplicações com tema), cujos botões não são janelas; outra resolução ou escala de tela.

## O que depende do cadastro real

- Autenticação e renovação junto às contas Claude/Codex do proprietário.
- Execução de uma demanda real de produto por modelos pagos.
- Abertura de PR/MR no repositório remoto e permissões das credenciais.
- Ambiente e comandos de teste de cada produto, incluindo API, navegador e serviços.

Nenhuma conta real foi consumida, credencial de outro projeto importada ou PR externo
aberto para esta validação. Os testes não demonstram qualidade de raciocínio dos modelos;
demonstram o funcionamento e as invariantes do controlador.

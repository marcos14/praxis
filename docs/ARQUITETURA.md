# Arquitetura e decisões

~~~mermaid
flowchart LR
    U[Produto e negócio] --> W[Interface web]
    I[Sistemas externos] --> A[API REST]
    W --> A
    A --> Q[Fila persistente / SQLite]
    Q --> C[Controlador]
    C --> G[Worktree por demanda]
    C --> R[Container novo por etapa]
    R --> H[Claude Code ou Codex]
    R --> E[Relatório e patch]
    E --> C
    C --> T[Gates sem credenciais]
    T --> C
    C --> P[PR / MR]
    P --> V[Aceite humano]
~~~

## Decisões centrais

O coordenador operacional é uma máquina de estados determinística. O papel de análise
é atribuído a um harness. Travas, segredos e invariantes de publicação ficam no código
do controlador, sem depender de o modelo lembrar uma instrução.

Go 1.26, SQLite WAL, interface sem build embutida no binário. Uma instância por pasta.

O banco tem uma só conexão: uma consulta longa segura todas as outras. As rotas que o painel
consulta sozinho (a visão de uma demanda a cada segundo, a equipe a cada 2 s, o quadro a cada 5 s)
não leem a lista inteira de execuções: usam `Store.Runs`, `Store.RunsWithStatus` e
`Store.RunsShared` (decisão 103).
Fila em disco, reservas em memória sob mutex e trava de sistema operacional impedindo
dois controladores. Até quatro demandas ativas, respeitando concorrência do produto.
Uma conta por execução simultânea.

## Modelo

- Product: origem, branches, provedor, checks, limites, imagem, instruções, nomes do
  ambiente de teste (valores no cofre, em test_env_id) e avisos (webhook no cofre, em
  notify_webhook_id; notify_states, vazio para todos), slug, reference_only e sources
  (fontes de consulta; veja "Fontes de consulta").
- Agent: conta, harness, funções, modelo e referência de credencial.
- Demand: pedido (editável só no Backlog), snapshot do produto, etapa, ciclo, worktree e
  hashes; priority, started_at (primeira reserva de agente) e cycle_limit (parada pelo
  limite de ciclos, com os achados pendentes em feedback); attachment (descrição do zip
  de apoio: nome, tamanhos, lista de arquivos, sha256, autor; o zip fica no disco); kind
  (bug ou improvement, obrigatório na criação; vazio nas demandas anteriores ao campo, que
  seguem o fluxo antigo), visual_proposal (só melhoria), proposal (proposta da análise de
  uma melhoria, com run, analista, screens da proposta visual e, depois de aprovada, quem
  aprovou e quando) e proposal_returns (devoluções: autor, data, texto e, quando houver,
  id, images com nome e tamanho e visual, todas mantidas); numa correção,
  rule_block (declaração de regra de negócio que bloqueou, com etapa, run e agente),
  rule_flag (bandeira do desenvolvimento) e rule_decisions (aceites e conversões: ação,
  etapa, declaração, autor, data, texto e, na conversão depois do desenvolvimento, keep);
  sources (fontes de consulta congeladas ao sair do Backlog, com o commit de cada uma),
  mentions (fontes que o pedido menciona com @slug: product_id e o slug como escrito; parte
  do pedido) e included_sources (fontes "quando pedida" incluídas por um humano depois do
  Backlog: product_id, slug, autor e data).
- Run: identidade, etapa, commit de entrada/saída, parecer, resultados dos gates e a
  origem da orientação do repositório (guidance: commit, destino ou não, skills, avisos) e,
  numa análise com proposta visual, as telas validadas (screens): cada análise que entregou
  proposta é uma versão dela.
  Em disco (data/runs/ID): run.log e activity.jsonl, gravados durante a execução.
- Event: trilha cronológica.
- secrets: AES-256-GCM, com ID como AAD.
- tokens/sessions: hashes dos acessos; sessão web expira em 12 horas.
- idempotency: unicidade por integração/chave e hash do pedido.

Schema inicial idempotente, user_version=1. Futuras mudanças devem usar migrações
versionadas, preservando dados e snapshots das demandas.

## Independência

| Etapa | Pedido | Plano da análise | Conversa do desenvolvedor | Código | Correções |
|---|---|---|---|---|---|
| Análise | sim | não | não | snapshot | não |
| Desenvolvimento | sim | sim | não | snapshot | se reprovado |
| Testes | sim | não | não | snapshot + diff (com a regra da decisão 92) | não |
| Revisão | sim | não | não | snapshot + diff | não |

O anexo do solicitante faz parte do pedido: as quatro etapas o recebem, inclusive o teste
independente.

Numa melhoria, a proposta aprovada por um humano também faz parte do pedido: o
desenvolvimento, o teste e a homologação a recebem numa seção "PROPOSTA APROVADA"
(runner.approvedProposalSection). É a única peça da análise que chega ao testador, e só por
ter sido validada por um humano; o plano em fases continua só com o desenvolvimento. A
proposta pendente e as devoluções vão somente à análise. O texto de uma devolução orienta a
proposta como o pedido, mas não redefine etapa, permissões nem regras. As telas aprovadas
da proposta visual seguem o mesmo caminho da proposta aprovada (input/proposta-visual nas
três etapas seguintes); as telas da versão pendente e os prints das devoluções
(input/devolucoes/N) vão só à análise seguinte.

Numa correção, a regra de negócio circula assim (runner/rule.go): a homologação recebe da
análise só a declaração `business_rule`, nunca o plano nem o resumo, além dos aceites
humanos e da bandeira do desenvolvimento; o desenvolvimento recebe os aceites humanos; o
testador não recebe nada disso. A análise de uma correção convertida em melhoria recebe,
até a proposta ser aprovada, o parecer da análise anterior, a declaração que bloqueou, o
texto de quem converteu e, se as alterações ficaram, o diff delas em change.patch. Os
textos humanos orientam como o pedido, sem redefinir etapa, permissões nem regras.

Parecer: o mesmo schema (runner.ReportSchema) serve às quatro etapas e aos dois harnesses.
Saída estruturada estrita exige todas as propriedades em required e additionalProperties
false; por isso `proposal` e `business_rule` são obrigatórias e anuláveis (anyOf null ou
objeto com todos os campos). `proposal` só vale na análise de uma melhoria;
`business_rule` (changes no/yes/uncertain, current_rule, source, change) só numa correção.
core.ValidateReport recebe o tipo da demanda e recusa a análise aprovada de uma melhoria
sem a proposta completa e a análise ou a homologação aprovadas de uma correção sem a
declaração completa. No desenvolvimento a declaração é opcional e nunca recusada.

O plano da análise sai em fases autocontidas (um item de plan por fase; trabalho pequeno é
uma fase). Com mais de uma fase, o prompt do desenvolvimento manda orquestrar: um subagente
por fase, só com o contexto daquela fase, e o desenvolvedor integra, roda as verificações e
responde pelo parecer; com uma fase, executa direto (runner.phasedDevelopmentNote). Os
subagentes são internos à etapa: mesma conta, mesmo container ou VM, mesmo snapshot e as
mesmas restrições. Para o motor continua sendo uma execução de um agente; a tabela acima, o
sorteio e a independência entre desenvolvedor, testador e revisor não mudam, e o schema do
parecer e core.ValidateReport também não por causa deles.

Cada snapshot é um novo repositório de um commit, sem remote, histórico ou sessões
anteriores. Relatórios ficam fora do código. Instruções versionadas do produto
continuam disponíveis por serem convenções do projeto. A orientação da pasta
`.praxis` segue o commit candidato em análise e desenvolvimento e o commit de
destino em testes e homologação (veja "Configuração do produto no repositório").

Conversa por papel (decisão 89): a análise e o desenvolvimento são uma conversa do papel
`dev`; os testes, uma do papel `qa`; a homologação, uma do papel `review`. Cada papel tem a sua
conta na demanda e retoma a própria conversa a cada volta, com um prompt de volta que traz só o
que mudou (runner.ReturnPrompt). A tabela acima continua valendo: o que um papel recebe de
outro chega pelo prompt (histórico, achados, diff), nunca pela conversa. A pasta da conversa
(`benches/<demanda>/<papel>/session`) só é montada na máquina de uma etapa do mesmo papel, não
guarda a credencial e não sai do controlador.

O que devolve a demanda (decisão 92; core/convergence.go, engine/convergence.go): os critérios
de aceite ganham identificador (`core.AcceptanceItems`: `CA<n>` do pedido, `CP<n>` da proposta
aprovada, `PE<n>` do problema anterior que uma pessoa mandou resolver), derivado a cada vez do
que uma pessoa escreveu ou aprovou; nenhuma etapa os reescreve. Um achado aberto de testes ou de
homologação só devolve a demanda com uma base que o controlador confere (`core.JudgeFindings`):
critério violado pelo identificador; regressão com `base_evidence` (um comando de `tests` ou um
arquivo da saída) e `usage` (trecho do pedido, arquivo da saída ou `arquivo:linha` existente no
commit base, lido do repositório do controlador); ou risco de segurança em `location`, uma linha
que `git diff -U0` da demanda acrescentou. Sempre com reprodução na própria entrada (teste
`failed` do parecer ou arquivo da saída). O resto vira observação (`demoted` e `demoted_note`,
escritos só pelo controlador). Um parecer que pede correções sem nenhum achado com base é
recusado por forma e corrigido na sessão (decisão 84). O desenvolvimento recebe só os achados
que devolvem a demanda (`core.BlockingFeedback`), com o critério ao lado, e as observações numa
seção à parte; o PR as lista. A conferência é do controlador, a mesma em container e em VM: o
que a VM devolve na pasta de saída é lido depois da coleta, e o Git é o do controlador. Com o
interruptor `convergence` desligado, nada disso acontece e o fluxo é o de antes.

Verificações oficiais uma vez por commit (decisão 93; engine/commitchecks.go, engine/checks.go):
a rodada das verificações do produto (`officialRound`, a mesma de antes, extraída do fim dos
testes) roda também logo depois do desenvolvimento, na execução dele, e o resultado fica na
demanda (`commit_results`) sob uma chave que cobre a árvore do commit, as verificações
congeladas, o ambiente em que rodam e as decisões sobre falhas. Uma reprovação funcional volta
ao desenvolvimento sem iniciar testador; o testador recebe o resultado (seção do prompt e
`input/verificacoes.json`) e, no fim dos testes, as verificações rodam de novo só se a chave
mudou (o testador gravou testes, uma decisão mudou), senão o resultado é copiado da rodada de
origem como reuso, com as evidências ligadas na saída da execução. Um commit que chega aos testes
sem resultado aprovado ganha uma rodada antes do agente. A homologação lê o resultado e não roda
verificação, como antes. Uma reprovação só vira resultado do commit depois de a conferência do
ambiente do produto (decisão 86) passar; tempo e infraestrutura nunca viram. O executor é o
mesmo dos testes: em container, uma cópia limpa do commit; na VM Windows, a VM mantida da
demanda. Com o interruptor `commit_checks` desligado, as verificações voltam a rodar só no fim
dos testes.

Livro de evidências (decisão 94; core/book.go, engine/book.go, runner/book.go): um registro do
controlador por demanda (`evidence_book` no banco, nunca só na VM ou na bancada) guarda, por
critério, cada prova (teste automatizado ou execução), quem a produziu, o commit e se ainda vale.
No começo de cada entrada de desenvolvimento, testes e homologação, o controlador derruba as
provas que não valem para o candidato: pelo diff entre o commit da prova e o candidato (qualquer
arquivo fora dos padrões de teste, ou o próprio arquivo do teste da prova), pelo commit da
branch de destino, pelo ambiente de teste e pelo texto do critério. A etapa recebe o livro
(seção do prompt e `input/livro.json`) e cita, em `evidence`, a prova válida em vez de refazer;
o controlador confere cada item (o comando de um teste aprovado da própria entrada, o arquivo de
teste no workspace, a prova do livro, ou a verificação oficial que passou no commit pela chave da
decisão 93) e recusa, para correção na sessão, a aprovação de testes ou de homologação que deixa
um critério sem prova. Um achado que devolve a demanda por um critério contesta as provas dele.
A tabela por critério vai para o PR/MR. Com o interruptor `evidence_book` desligado, nada disso
acontece.

Problema anterior à demanda tratado separadamente (decisão 95; core/autonomy.go,
engine/separate.go, runner/separate.go): depois da análise, um problema anterior que não nomeia
verificação oficial nem caso não para a etapa. O agente o declara em `preexisting` com os
critérios que ele impede de provar e o arquivo da saída que o reproduz sem a demanda; o
controlador confere que o critério existe, que o arquivo está na saída e que o lugar citado não é
um arquivo que a demanda alterou (senão é defeito, pela regra da decisão 92). Com a reprodução
conferida, abre um card de acompanhamento (demanda nova do mesmo produto, correção, em espera no
Backlog, que nenhum agente assume até uma pessoa liberar) ou cita o card aberto com o mesmo
problema; o critério que o problema impede de provar fica com ressalva e a entrega vira de
conferência humana. Cada decisão vai para `Demand.autonomy`, para o painel e para a seção
"Decisões tomadas sem uma pessoa" do PR/MR. O item que nomeia verificação oficial ou caso segue a
parada da decisão 35, e só ele dispensa verificação. Cada parada ganha uma causa
(`core.StopCause`: análise, escopo, acesso, custo, falha do Praxis ou outra) no registro de causas
e na medição. Com o interruptor `preexisting_separate` desligado, a parada é a de antes.

Verificação oficial que falha também sem a demanda (decisão 96; core/baseline.go,
engine/baseline.go): na rodada das verificações oficiais, a que falhou por resultado é comparada,
antes de virar falha da demanda, com a mesma verificação no commit de destino. Sem resultado
guardado para a chave (a árvore do destino e o ambiente, sem o que é de uma demanda), o
controlador roda só as que falharam, na mesma execução e com o mesmo executor; o resultado fica
por 24 horas para o produto. O caso que falha lá com a mesma identidade e a mesma assinatura é
anterior à demanda: não a devolve, vira problema separado com card de acompanhamento e linha no
PR/MR; o que passa lá é defeito da demanda e volta ao desenvolvimento, sem os casos anteriores. A
verificação sem casos que falha inteira dos dois lados segue com ressalva (PR/MR em rascunho). O
item que a etapa declara sobre uma verificação vira observação: a decisão é do controlador. Mesmo
interruptor `preexisting_separate`.

Teto de custo (decisão 97; core/cost.go, engine/cost.go): depois da análise, o limite de ciclos do
produto não para mais a demanda. Ela segue até o teto da demanda (ciclos ou horas de execução, por
produto): as horas somam agente, verificações oficiais, rodadas na base e recuperação de cada
execução de etapa, mais as arbitragens, sem fila, esperas nem preparação. No retrabalho e no começo
de cada etapa, o controlador confere o teto; atingido, a demanda para com a causa custo e uma
linha por ciclo, e só uma pessoa amplia (`POST /demands/{id}/cycles` com `hours`) ou encerra. O
coordenador nunca amplia: a recusa está em `run()`, antes de qualquer autorização ou nível de
confiança. Interruptor `cost_ceiling`.

Arbitragem de achado (decisão 98; core/arbitration.go, engine/arbitration.go,
runner/arbitration.go): na terceira devolução de testes ou homologação pelo mesmo critério, ou no
impasse, o controlador escolhe uma conta de coordenação livre que não agiu no achado (outro
harness primeiro, senão outra conta do mesmo) e roda, dentro do passo da etapa e com limite de 10
minutos, uma execução só leitura (o mesmo caminho da pergunta de código: fontes só leitura, diff
no dossiê, sem credencial de escrita) com parecer de esquema fechado. Mantido, o desenvolvimento
recebe o que falta; derrubado, o achado vira observação, decisão sem pessoa e linha no PR/MR, e o
controlador o rebaixa se voltar (`core.SameFinding`). Falha ou falta de conta não param a demanda.
Interruptor `arbitration`.

Contrato da análise (decisão 99; core/contract.go, engine/contract.go, runner/contract.go): no fim da
análise, `holdContract` junta numa só parada (`awaiting_approval`) as perguntas que antes eram
paradas separadas (proposta, regra de negócio, problema anterior, critério não verificável) e as
perguntas da própria análise (`report.questions`), cada uma com opções, efeito e recomendada. A
forma das perguntas é conferida dentro da correção de parecer (`repairReport`), uma vez e só com
correção sobrando; o que sobra vai marcado. `AnswerContract` grava resposta por resposta (quem,
quando, `kept`) e, com tudo respondido, `applyContract` aplica as decisões pelas funções de antes
(`core.DecidePreexisting`, `core.DecideUnverifiable`, o refinamento da proposta) e manda a demanda
ao desenvolvimento. As rotas de cada parte respondem a sua parte (`contractPart`). Com a decisão 95
ligada, o problema anterior que não impede critério nem verificação passa por `applySeparation` já
na análise. Depois dela (`contracted`): o não verificável com algo comprovado vira ressalva
(`contractUnverifiable`), a regra aceita não para a homologação (`contractRule`), e as premissas
do desenvolvimento (`core.RecordPremises`) vão para testes, homologação e PR/MR; a de escopo para.
`d.ContractRule` é calculado a cada passo: na análise, e depois só com o contrato respondido.
Desligado (`analysis_contract`), prompts, esquema e paradas são os de antes.

Falha do Praxis depois da análise (decisão 100; core/recovery.go, engine/recovery.go,
engine/flowrecovery.go): no laço de `Run`, depois das esperas da fase 1 (ambiente, conta, sem
recursos), `recoverStage` classifica o erro da etapa pela causa (`recoveryClass`: tipo de erro ou
assinatura fixa; nunca qualquer erro) e, com a classe, `reenter` devolve a demanda à fila com
`recovery.pending` (2, 10 e 30 minutos; tempo esgotado uma vez, na hora, com
`runner.TimeoutResumeSection`). O escalonador pula a demanda até a hora e o `Keeper` libera a VM
dela. A verificação oficial interrompida passa por `recoverChecks` dentro de `stopOperational`; o
ambiente que não voltou depois da decisão 86, por `environmentExhausted`. Esgotadas as tentativas,
`platformStop` para a demanda como falha do Praxis (aviso `praxis_failure` só no webhook da
instalação e novidade de quem administra); `watchRecovery`, no `Tick`, recoloca na fila a cada 30 ou
15 minutos a demanda cuja causa dá para conferir (ambiente, container), e `probeFailed` a devolve à
parada em silêncio se a causa continua. `settleRecovery` fecha a tentativa que passou. Erro sem
classe para como antes e vira evento `auto_retry_unclassified`. Desligado (`auto_retry`), o laço é o
de antes (`retryHungVM`, `retryInfra`, parada operacional e do ambiente).

Ambiente de dados de cada demanda (decisão 101; core/demandenv.go, engine/demandenv.go,
runner/demandenv.go, engine/flowenv.go): com o interruptor `demand_environments` e o cadastro
`demand_environment` do produto, `Step` chama `prepareEnv` depois de `executionEnvironment`, fora
do lock do motor e sob o lock do ambiente da demanda (`envLock`). Sem registro `demand_env` com
dados, `envCopy` copia a referência (`ambientes/referencias/<slug>`) para
`ambientes/demandas/<demanda>.novo` com `runner.CopyTree` (dono, modo e horas mantidos; links como
links), uma cópia por vez (`envCopyCh`), e renomeia; `envAddresses` toma o primeiro `/28` livre de
`PRAXIS_ENV_SUBNETS` contra as redes do Docker, os registros e as criações em curso; o
`runner.EnvService` (`Docker.EnvUp`) cria a rede `--internal` com `--ip-range` na segunda metade, o
container com `--ip .2 --network-alias ambiente`, os rótulos `praxis.use=environment` e as variáveis
do serviço por nome, e roda `ready_command` por `docker exec` até passar. O resultado (`envUse`)
vai no contexto: `Docker.container` liga o container da etapa e o de cada verificação à rede
(`runner.WithEnvNetwork`) antes do `start` e acrescenta as variáveis (`runner.WithEnvVars`), que
saem do `TestEnv`. `envDiskHold` (no `Tick`, antes do sorteio de conta) e `envDiskRoom` (na
criação) seguram a demanda cuja cópia passaria do teto e chamam a varredura; `envLeft` para o
serviço da demanda que saiu da fila; `sweepEnvs` (a cada 10 min, numa goroutine) para, remove pelo
tempo, remove órfãos e libera disco, sempre sob o lock do ambiente e pulando os marcados em uso
(`envMark`). `runBase` usa `baseEnv`, uma cópia temporária da referência. A classe
`environment_config` (decisão 100) para a demanda sem nova tentativa quando a referência está
incompleta. `Docker.Recover` não remove os containers de ambiente.

Reiniciar e restaurar (decisão 102; engine/demandenvrepair.go): `envRestartLocked` chama
`EnvStop` com `stop_seconds` (o `runner.Docker` lê depois o código de saída e o `OOMKilled`: 137
sem falta de memória é parada forçada, guardada em `last_stop`) e `EnvUp`. `envRestoreLocked` confere
o teto contando a cópia nova ao lado da atual, copia a referência para `<demanda>.novo`
(`envCopyNovo`, cancelável), e daí em diante, com um contexto que não cancela, para o serviço,
remove só o container (`EnvDiscard`; a rede fica), troca as pastas (`<demanda>` → `.velho`, `.novo`
→ `<demanda>`) e chama `EnvUp`, que cria o container de novo no endereço do registro. A escada
(`envLadderLocked`) roda em `prepareEnv`, quando o `EnvUp` de um ambiente que já existia termina em
`EnvironmentError` de serviço, e em `Step`, quando a conferência do ambiente falhou na máquina da
etapa (`envRepairAfterCheck`, que confere de novo pelo executor das verificações na rede da
demanda, `envCheckNow`, sobre uma cópia do código feita por `snapshot` em `runs/<execução>/envcheck`,
removida no fim; um comando que não rodou, `envCheckUnrunError`, para a escada depois do reinício);
`ladder_for` limita a uma por etapa e ciclo, e `envRepairedError` faz
`environmentDown` recolocar a demanda na fila na hora. `envBeforeChecks`, no começo de
`officialRound`, restaura quando o produto pede; `commitRound` recalcula a chave quando a revisão
mudou. Pela pessoa, `RestartEnv` e `RestoreEnv` conferem na hora e rodam numa goroutine sob o lock
do ambiente, com o estado de reparo em memória (`envRepairing`) e o cancelamento em `envOps`, que
`shutdown` chama junto com o das etapas. A restauração grava o registro logo depois da troca e só
então apaga o `.velho`; um `.velho` com os dados presentes é apagado antes do primeiro renome. A
restauração e a recriação gravam `reset_at` e `reset_by`, que `prepareEnv` passa a `envUse` e
`core.EnvSection` transforma no aviso do prompt. Cada operação entra em `ops` do registro, que a tela
Fluxo conta. Nada disso roda sob o `mu`.

Isso impede vazamento acidental de conversas; não garante ausência absoluta de viés.
O código pode refletir decisões do autor e modelos podem compartilhar limitações.
Gates e teste independente precisam desafiar as hipóteses da implementação.

## Integridade da entrega

- Patches são calculados contra o snapshot inicial, inclusive se o agente fizer commits.
- A configuração Git do snapshot é saneada antes de processá-la no controlador.
- Só o controlador aplica patches e cria commits na worktree canônica.
- Testador altera apenas padrões de testes administrados no produto.
- Análise/revisão não podem alterar arquivos versionáveis.
- Gates rodam no commit final, com testes independentes incluídos.
- candidate_sha = tested_sha = reviewed_sha é obrigatório para publicação.
- Avanço do destino invalida aceites e reinicia a validação após integração sem conflito.
- Push apenas para a branch da demanda, sem force: o nome publicado é `hotfix/T_<ref>`
  (correção) ou `T_<ref>` (melhoria) (core.BranchName), ou codex/demand-ID nas demandas sem
  ref; a worktree fica sempre na branch local codex/demand-ID (core.LocalBranch), e o push é
  `<commit>:refs/heads/<nome publicado>`. Uma demanda movida por um humano (core.Manual) nunca
  abre PR: gitops.PushBranch publica a branch sem exigir aceites. Nenhuma API de merge é chamada.
- O texto do PR/MR de uma correção (forge.ruleSection) traz as declarações de regra de
  negócio da análise e da homologação do commit publicado, a bandeira do desenvolvimento e
  as decisões humanas, para quem faz o merge ver a justificativa sem abrir o painel.
- O provedor é consultado antes da criação para evitar PRs duplicados.
- A branch destino ainda pode avançar depois da conferência: mantenha proteção de
  branch e CI exigindo atualização antes do merge humano.

## Isolamento

| Montagem no runner | Conteúdo |
|---|---|
| /workspace | snapshot da etapa |
| /input (leitura) | pedido, schema, configuração, diff permitido, anexo extraído (/input/anexos), orientação do repositório (/input/configuracao), telas da proposta (/input/proposta-visual) e prints das devoluções (/input/devolucoes/N) |
| /out | parecer e evidências |
| /auth | credencial da conta, apagada após uso |
| /home/agent e /tmp | tmpfs descartado ao encerrar |
| /opt/praxis/navegador (leitura) | ferramenta `navegar` de testes de navegação web, entregue a cada execução (também nos gates) |
| /opt/praxis/adapter.mjs (leitura) | o adaptador do controlador em execução (deploy.Adapter), entregue a cada trabalho de agente, sobre o que a imagem trouxer (decisão 87); os gates não o recebem |
| /session | a conversa do harness: a do papel da etapa (`benches/<demanda>/<papel>/session`, decisão 89) ou, com as sessões por papel desligadas, a da rodada (decisão 84); a credencial só visita |
| /progress | as notas do papel (`benches/<demanda>/<papel>/notas`) ou, desligadas, as da etapa |
| /cache | o cache do papel (decisão 90), com as variáveis de cache dos gerenciadores de pacote apontadas para ele |

Com ambiente por demanda (decisão 101), o container da etapa e o de cada verificação oficial
entram também na rede interna do ambiente da demanda, sem saída e só com o serviço dela; o
serviço não recebe montagem do workspace nem credencial.

Sem socket Docker, banco, credencial Git ou diretórios de outras contas.
O CLI precisa acessar sua própria credencial; não há promessa de escondê-la do processo
autenticado. Rede de saída é necessária para provedores e dependências. Repositórios
hostis exigem controle adicional de egress numa implantação dedicada.

O auth.json do Codex é renovado e salvo novamente no cofre. O código de dispositivo
serve só para concluir o login inicial.

## Execução em Windows

runner.Router escolhe o executor pela plataforma congelada no snapshot do produto:
runner.Docker (Linux) ou runner.WinVM. A máquina de estados não distingue os dois.

~~~mermaid
flowchart LR
    C[Controlador] -->|docker run| K[Container dockurr/windows + QEMU/KVM]
    I[(Imagem pronta, somente leitura)] -->|disco de sobreposição| K
    K --> W[Windows descartável]
    C -->|canal ssh: run.cmd / supervisão e diagnóstico| W
    W <-->|\\host.lan\Data| S[Pastas da execução]
    S -->|canal session: session.cmd antes do boot| W
~~~

- **Disco:** dentro do container, antes do boot, qemu-img cria /storage/data.qcow2
  com a imagem pronta como backing file, montada em /images como somente leitura.
  Imagens podem ser encadeadas (uma sobreposição salva como imagem de outra).
- **Configuração:** a imagem carrega o template.env com que foi instalada. Versão ou
  idioma diferentes fariam o container reinstalar o Windows em vez de iniciar.
- **Arquivos:** a pasta de controle da execução vira \\host.lan\Data; workspace,
  input (leitura), output e auth são montados abaixo dela. Um gate enxerga apenas
  o workspace. run.cmd copia tudo para C:\w (a entrada com robocopy /E, o que leva as
  subpastas, como input\anexos), executa e copia de volta workspace,
  evidências e sessão renovada do Codex. As CLIs não gravam direto no compartilhamento.
- **Canal session (padrão):** o comando roda na área de trabalho do
  usuário que o Windows loga no boot (sessão 1), onde janelas aparecem. A imagem só tem
  um bootstrap estável, session-agent.cmd (protocolo 1), instalado pelo prepare-runner
  como tarefa agendada no logon, interativa e com privilégio mais alto: espera o
  compartilhamento, e se houver session.cmd grava session.ready com a versão e o chama.
  session.cmd, run.cmd e o adaptador vêm do controlador a cada boot, então mudanças da
  plataforma não exigem imagem nova. session.cmd roda run.cmd com stdin vazio, stdout em
  session.out, stderr em session.err e, no fim, renomeia session.tmp para session.exit
  com o código de saída. O controlador lê os dois arquivos a cada segundo enquanto
  crescem (alimentando o mesmo runner.Stream, com buffers de linha separados) e termina
  quando session.exit existe. Sem session.ready até 3 minutos depois de o SSH responder
  (ou no limite de boot), o erro diz que a imagem não tem o agente de sessão. A saída bruta
  existe só na pasta de controle, apagada ao final e na recuperação.
- **Canal ssh (para imagens sem o agente de sessão):** o comando roda por SSH com senha, pela rede Docker do
  controlador ou por porta publicada só no loopback, na sessão 0 (sem área de trabalho).
  Sem chave de host fixa: a VM nasce e morre na mesma execução.
- **Supervisão por SSH:** o servidor SSH continua em todas as imagens. No canal session,
  quando o agente não assume, a etapa estoura o tempo ou termina sem código de saída, o
  controlador coleta por SSH, com prazo curto e sem falhar se não houver resposta,
  processos da sessão 1 com linha de comando, o compartilhamento, tarefa e log do agente
  e sessões (títulos de janela de outra sessão não são visíveis pelo SSH);
  o texto entra mascarado no run.log ou na saída do gate, e o erro aponta para ele.
  Não há reexecução automática pelo SSH: uma etapa que caísse em silêncio na sessão 0
  quebraria testes de interface de forma difícil de entender. A coleta tem prazo próprio
  (60 s de SSH, 20 s de Docker), independente do contexto da etapa: um estouro do limite
  de tempo da etapa também é diagnosticado; só o cancelamento pelo controlador (cancelar,
  pausar, desligar) não é. Ao fim do texto vem sempre o que o host vê do container
  (docker inspect: estado e pausado; docker stats: CPU, memória, processos; fim do docker
  logs), que responde mesmo com o convidado congelado, quando o SSH não responde.
- **Sinal de vida (canal session):** session.cmd copia alive.cmd (também gravado pelo
  controlador antes do boot) para C:\w e o inicia com `start "" /b`: no mesmo console,
  sem janela nova nem foco. O laço regrava `session.alive` a cada 5 s com um contador
  (mais data e hora do convidado, só para leitura humana) e termina quando session.exit
  existe. fileGuest lê o arquivo a cada segundo e só registra que o conteúdo mudou, com o
  relógio monotônico do controlador; nunca compara horários (o relógio da VM difere do
  host e para num congelamento). Leitura vazia conta como escrita em andamento. A contagem
  começa quando o agente assume (session.ready). Sinal parado por mais de WinVM.Hang
  (PRAXIS_VM_HANG_MINUTES, padrão 5) devolve runner.ErrVMHung, "VM travada: sem sinal de
  vida há N min", distinto de context.DeadlineExceeded; run diagnostica e destrói a VM.
  O canal ssh não tem sinal de vida.
- **Nova tentativa em VM travada:** engine.retryHungVM recoloca na fila uma etapa que
  falhou com ErrVMHung se for a primeira run com esse erro naquela etapa e ciclo
  (contagem nas runs gravadas, sem campo novo na demanda); a etapa recomeça do mesmo
  commit, sem incrementar Iteration, com evento vm_retry. Uma verificação com ErrVMHung é
  repetida uma vez na hora, no laço dos gates; a saída guardada avisa da primeira
  tentativa. Uma segunda travada falha a demanda (etapa) ou reprova a verificação (gate),
  como qualquer erro: não há laço.
- **Adaptador:** o mesmo deploy/adapter.mjs, embutido no binário e entregue a cada
  execução; no Windows resolve o alvo dos shims .cmd do npm para não passar por shell.
- **Capacidade:** os limites de demandas e de VMs simultâneas ficam no banco
  (core.Settings, página Recursos; PRAXIS_MAX_VMS só dá o valor inicial), além do limite
  por produto. Antes de cada VM subir, o guardião (monitor.Guard, runner.WinVM.Admit)
  confere a reserva de memória, processador e disco do servidor; sem folga a demanda
  espera na fila (runner.ErrNoResources nunca é falha).
- **VM da demanda** (internal/runner/pool.go, PRAXIS_VM_REUSE): uma VM serve todos os
  trabalhos de uma demanda. Ela roda um laço que espera `job.N.go` no compartilhamento;
  cada trabalho tem a pasta `job.N`. O controlador guarda o estado do workspace da VM
  (poolVM.files) e manda só o que difere do commit (syncIn); gitops.Snapshot recebe as
  datas dos arquivos que a VM já tem (runner.Keeper.Stamps). VMs à espera por imagem
  (Keeper.Warm, chamado a cada Tick) e devolução quando a demanda para (Keeper.Release).
- **Fontes de consulta:** chegam em C:\w\fontes\<slug>, fora do workspace, empacotadas como
  ele e uma vez por VM mantida (detalhes em "Fontes de consulta", Entrega na VM Windows). As
  de compilação chegam em C:\w\<pasta>, onde `..\<pasta>` do workspace leva, também nos gates
  (uma vez por VM de rodada de gates e por VM mantida).
- **Recuperação:** os containers das VMs levam o rótulo da instalação e são removidos
  com os demais; data/vms, data/pool e as pastas de controle (runs/*/vm, runs/*/vm-*) são
  apagados em seguida, com as partes de fontes que estivessem nelas.

O que muda em relação ao isolamento dos containers Linux: o container da VM precisa
de /dev/kvm, /dev/net/tun e NET_ADMIN, e o agente é administrador no Windows convidado.
A contenção passa a ser a VM. Continuam valendo: sem socket Docker, sem credencial Git,
sem banco do controlador, credencial da conta apagada ao final e gates sem credencial.

## Testes de navegação

O núcleo genérico de testes de interface é parte da plataforma (deploy/robo), derivado da
automação de testes de um time de QA, sem nada do ERP. O que é de um produto (suítes, palavras-chave
como entrar no sistema ou abrir uma tela, acesso ao banco de teste, instruções) fica no
repositório do produto e é importado pelas suítes.

~~~mermaid
flowchart LR
    S[Suíte .robot do produto] --> L[uirobot.UIRobot: palavras-chave]
    L --> D{Driver}
    D -->|vcl| V[Janelas Win32 + .dfm do snapshot]
    D -.->|futuro| U[UI Automation: C#, WinForms, WPF]
    L --> A[app.py: processo] & W[win32.py: SendInput, prints, área de transferência]
    L --> E[PRAXIS_EVIDENCE: xunit, resumo, log.html, prints]
~~~

- **Entrega:** como o adaptador, a pasta é embutida no binário (deploy.Robo) e copiada para
  o compartilhamento a cada execução; run.cmd a copia para C:\w\robo, põe no PATH e define
  PRAXIS_ROBO e PRAXIS_EVIDENCE. Evoluir o núcleo não exige imagem nova. A imagem traz só as
  dependências pesadas: Python 3.12, Robot Framework e Pillow (prepare-runner.cmd).
- **Comando único:** `robo executar` chama o Robot com pythonpath, pasta de saída, xunit e
  um ouvinte que imprime cada passo em linha legível (a saída ao vivo do gate), monta o
  resumo e sai com o código do Robot. `robo inspecionar` lista o que o robô enxerga nas
  janelas abertas (ou no programa que ele abre e fecha); `robo mapa` lê um .dfm;
  `robo palavras` lista as palavras-chave.
- **Drivers:** as palavras-chave falam só com `Driver` e `Element`
  (uirobot/drivers/__init__.py): achar um controle por chave ou caminho, listar os controles
  de uma tela, ler texto e estado, clicar, digitar, abas, linhas de lista e diálogos. O
  driver vcl cruza a posição das janelas reais com o .dfm do snapshot (nome, rótulo, campo
  de dados, caminho); componentes que não são janelas (TSpeedButton, TToolButton) são
  posicionados pelo .dfm. Processo, entrada de mouse e teclado, prints e área de
  transferência não dependem da tecnologia e ficam fora dos drivers. Um driver de UI
  Automation entra implementando as mesmas classes; não foi implementado.
- **Chamadas síncronas limitadas:** toda mensagem enviada ao programa tem prazo
  (SendMessageTimeout) e a troca de foco roda numa thread auxiliar com prazo, porque um
  OnExit ou um clique que abre janela modal prenderia o robô até alguém responder.
- **Mensagens:** caixas do Windows (#32770) são lidas pelos controles Static; diálogos que
  desenham o texto (formulário de mensagem do Delphi, diálogos de tarefa) são lidos por
  Ctrl+C, que todos eles copiam como texto. Botões aceitam o nome em português ou inglês.
- **Contrato de evidência:** independente de ferramenta. O gate recebe PRAXIS_EVIDENCE dentro
  do próprio workspace (core.EvidenceDir); depois de cada gate, runner.CollectEvidence move a
  pasta para output/gates/NN-nome da execução de testes, descartando links, e as rotas de
  artefatos passam a listá-la. O resumo.txt entra na saída do gate se a ferramenta não o
  imprimiu. A pasta é excluída do snapshot, então não conta como alteração versionável.
  Gates de interface usam o tipo existente "browser" (Navegação), sem regra por ferramenta.
- **Prompt:** no canal session, o prompt das etapas apresenta o robo, o guia e a pasta de
  evidências, e pede que testes de navegação o usem em vez de automação improvisada.

A pasta de configuração do produto no repositório está descrita abaixo. Próxima fase,
não implementada: o kit específico do ERP (login, abertura de telas por código, Firebird,
rastro de telemetria), construído sobre este núcleo, com a skill do time de QA e as
palavras-chave do produto migradas para o repositório dele.

## Configuração do produto no repositório

Regra: o que orienta e ajuda fica no repositório do produto (core.ConfigDir =
`.praxis`: `instrucoes.md`, `skills/<nome>/SKILL.md` e arquivos de apoio,
`ambiente-teste.env` só com nomes e descrições); o que fiscaliza (gates, padrões de
teste, limites, infraestrutura) e o que é segredo (valores do ambiente de teste) fica no
cadastro do produto. O kit de testes é código comum do repositório.

~~~mermaid
flowchart LR
    G[(Worktree da demanda)] -->|git ls-tree + cat-file| R[repoconfig.Read]
    R -->|análise e desenvolvimento: candidate_sha| C1[Config]
    R -->|testes e homologação: target_sha| C2[Config]
    C1 & C2 --> I[input/configuracao + skills-claude]
    C1 & C2 --> P[Prompt: ORIENTAÇÃO DO REPOSITÓRIO]
    V[(Cofre: ambiente de teste)] -->|cadastro atual| E[runner.TestEnv no contexto]
    E --> X[Etapa e gates: variáveis de ambiente]
    E --> M[Lista de segredos mascarados]
~~~

- **Commit por etapa (repoconfig.Source):** análise e desenvolvimento leem o commit
  candidato (o snapshot da etapa, com o que o desenvolvedor mudou em ciclos anteriores);
  testes e homologação leem o commit de destino da demanda (target_sha, atualizado quando
  a publicação integra o destino), nunca o candidato. Assim uma instrução escrita na
  demanda não orienta quem a fiscaliza: ela entra no diff, é revisada e só vale depois do
  merge. O código de teste (kit, suítes) vale do candidato, como qualquer código. A cópia da
  pasta que existe no workspace do testador é código em teste; o prompt diz isso.
- **Leitura:** pelo Git na worktree canônica, sem olhar arquivos de workspace. Só arquivos
  regulares (100644/100755); links, submódulos, nomes que o Windows não cria, arquivos acima
  de 256 KB e o que passar de 200 arquivos ou 2 MB ficam de fora com aviso. Instruções,
  SKILL.md e ambiente-teste.env precisam ser texto UTF-8. Pasta ausente: nada muda.
  A execução registra a origem (core.Run.Guidance) e a linha do tempo recebe um evento.
- **Entrega independente de harness:** runner.stageConfig copia a pasta para
  input/configuracao (montagem somente leitura no container; cópia local na VM, como os
  anexos) e runner.GuidanceSection acrescenta ao prompt instruções (64 KiB por padrão,
  de 1 a 256 KiB com `PRAXIS_PROMPT_INSTRUCTIONS_KIB`), skills (nome, descrição do
  cabeçalho, caminho) e o ambiente de teste (só nomes). Para Claude
  Code, as skills vão também para input/skills-claude, com o cabeçalho reduzido a name e
  description (repoconfig.NativeSkill: nada de allowed-tools, hooks ou model), e o
  adaptador as copia para CLAUDE_CONFIG_DIR/skills (skills pessoais; a documentação do
  Claude Code diz que todo caminho de ~/.claude passa para CLAUDE_CONFIG_DIR) e acrescenta
  `Skill` a --allowedTools. Para o Codex, a documentação não confirma o carregamento de
  skills pelo `codex exec` (as skills de usuário ficam em $HOME/.agents/skills, não em
  CODEX_HOME), então fica só arquivos e prompt.
- **Privacidade do produto (decisão 109):** Product.Privacy (core/privacy.go), nil por
  padrão. captureDemandEnvironment guarda a seção do cadastro atual em reservedEnvironment,
  junto com o catálogo: runner.PrerequisiteSection troca, na análise e na homologação, a
  proibição de bases citadas por endereço pela permissão delimitada (só leitura, declaração
  no item, nunca a base da demanda) e diz ao desenvolvimento e aos testes que a base do pedido
  não é deles; runner.Request.WebSearch vira `web_search` no request.json (runner/stage.go,
  o mesmo caminho do container e da VM) e o adaptador acrescenta WebSearch e WebFetch às
  ferramentas do Claude Code. evaluatePrerequisites relê o cadastro (currentProduct):
  outsideDatabase separa a base fora do catálogo antes da seleção e da regra de múltiplas
  bases; prerequisiteContext e RecheckPrerequisites não pedem cadastro para ela, e
  prerequisiteFacts conta a opção ligada como fato novo. Nada disso entra em
  healthConfiguration, InputBinding, TestEnvironmentRevision ou nas revisões dos perfis.
- **Triagem funda (decisão 114):** `Product.Triage.Deep` (core/dossier.go). Usa a fila da triagem
  (engine/triage.go, triageTick) e outra execução (engine/deeptriage.go): uma demanda sintética, com o
  id do card e nunca gravada, vai ao mesmo Executor com `Request.DeepTriage`, e a etapa continua
  `triage`, com `Run.TriageMode`. O workspace é um gitops.Snapshot do destino, apagado no fim; a
  VM volta ao pool por Keeper.Release. repairReport e partialDelivery servem também a ela. O
  dossiê fica só em Run.Report: o card e a demanda guardam o resumo dele (TriageResult), e a
  análise o recebe por Demand.TriageDossier, lido na hora e nunca gravado. O adaptador recebe em
  `watch_env` só os nomes das variáveis a procurar nas buscas e devolve só nomes. A medida é
  engine/flowtriage.go, em FlowReport.Triage.
- **Importação automática e recusa na análise (decisão 117):** `Product.AutoImport` e
  `Product.Reach` (core/refusal.go). A importação é do motor (engine/autoimport.go,
  autoImportTick no Tick, a cada 5 minutos, sob o mesmo captureMu da captura da triagem): lê
  os cards por `Engine.Cards` e cria cada demanda por `Engine.ImportCard`, que o servidor da
  API preenche com `Server.autoCardDemand` (api/cards.go), para a demanda nascer pelo caminho
  da importação de uma pessoa, sob importMu. A ordem das travas é captureMu, depois importMu,
  depois mu. `ExternalCard.Auto` marca a demanda, e o limite diário é contado das demandas
  gravadas, sem estado próprio. A última leitura de cada produto fica só na memória
  (`Engine.autoImports`). A recusa: Step põe a seção `reach` no prompt da análise
  (runner.ReachSection, com `.praxis/alcance.md` de repoconfig.Config.Reach) e
  `Request.Refusal`; o executor descarta `Report.OutOfReach` onde ninguém perguntou
  (runner/stage.go). Um parecer com o campo encerra a demanda dentro de Step
  (engine/refusal.go, refuse: status GivenUp e GiveUpReport.Refusal). O que é gravado depois
  da etapa, sob mu e sobre a demanda como está salva, é de settleRefusal (a nota do card com
  CardCheck.Explicit, que a escrita faz mesmo com a escrita da triagem desligada; o pedido de
  movimentação para core.CardAtRefused; o evento e o aviso), porque keepHuman repõe o que uma
  etapa nunca muda. A reabertura é a de uma demanda encerrada sem conclusão (engine/giveup.go).
- **Ambiente de teste:** cadastrado em Product.TestEnv (nomes) e um segredo JSON no cofre
  (TestEnvID). O motor lê o segredo do cadastro atual (não do snapshot), como a rotação da
  credencial Git, e o passa pelo contexto (runner.WithTestEnv) para Execute e Check, sem
  mudar o contrato do Executor. Docker: `--env NOME` com o valor no ambiente do cliente
  docker. VM: testenv.txt na pasta de controle da execução, lido por `for /f` linha inteira
  no run.cmd antes do trabalho (valores com %, ^, &, aspas e "=" chegam intactos; quebra de
  linha é recusada no cadastro) e apagado com a pasta. Os valores entram nos segredos do
  Stream (run.log, atividade, saída ao vivo e final dos gates), no parecer, nos arquivos
  de texto da saída da etapa e nas evidências de texto dos gates; envInPatch recusa
  entregas com um valor de 8 caracteres ou mais.

## Atividade ao vivo

~~~mermaid
flowchart LR
    H[Claude stream-json / Codex exec --json] --> A[adapter.mjs]
    A -->|stdout: saída bruta + linhas @@praxis-activity| S[runner.Stream]
    S -->|linha completa, mascarada| L[run.log]
    S -->|evento validado| J[activity.jsonl]
    J --> API[GET /runs/ID/activity, GET /team]
    API -->|consulta a cada 2 s| UI[Página Equipe e página da demanda]
~~~

- **Normalização:** só o adaptador conhece o formato de cada harness. Ele repassa a saída
  bruta em linhas inteiras e, a cada ação, escreve uma linha `@@praxis-activity {json}`
  no mesmo stdout. Campos: ts, kind (text, command, file, tool, result, error, info),
  title (uma linha, até 300 caracteres), detail (até 2.000; saídas guardam o final),
  state (started, done, failed), op (read, edit, create, write, delete; no result, o
  veredito), name (ferramenta), exit e ref (o mesmo ref atualiza a ação iniciada).
  O esquema está documentado no próprio deploy/adapter.mjs.
- **Subagentes:** campos opcionais, ausentes nas ações do agente da etapa. A delegação é um
  evento tool com name Agent, cujo ref identifica o subagente; fica started enquanto ele
  roda e termina done/failed com o resultado devolvido em detail. As ações do subagente
  trazem subagent (o ref da delegação) e subagent_title (a descrição da tarefa, em geral a
  fase do plano); todo evento traz subagents, a quantidade de subagentes em execução
  depois dele (ausente quando zero). No Claude, o adaptador segue o parent_tool_use_id das
  mensagens do stream-json; no Codex, o codex exec --json mostra só as chamadas
  collab_tool_call do agente da etapa (spawn_agent abre a delegação; wait, send_input e
  close_agent informam o estado de cada thread), não as ações dos subagentes. O painel
  aninha as ações sob a delegação (sem a delegação à vista, monta o cabeçalho com
  subagent_title) e o cartão da Equipe usa o subagents do último evento, sem ler o arquivo
  inteiro.
- **Transporte:** o stdout já chega em tempo real nos dois executores (docker start -a,
  sessão SSH da VM ou arquivos do canal de sessão lidos a cada segundo). stdout e stderr
  têm buffers de linha separados, porque são copiados em paralelo.
- **Mascaramento:** runner.Stream processa somente linhas completas; um segredo cortado
  entre duas leituras é mascarado inteiro. Eventos são decodificados antes do
  mascaramento de cada campo e só então limitados em tamanho. Linhas acima de 1 MiB são
  cortadas sem deixar o início de um segredo conhecido. Ao final, o run.log e o
  activity.jsonl passam de novo pela lista completa de segredos, incluindo a sessão
  Codex renovada, que só é conhecida no fim.
- **Limites:** run.log para de crescer em 16 MiB; activity.jsonl guarda até 5.000 eventos.
  O seq do evento é a linha no arquivo e o cursor da consulta incremental. O horário
  é o do controlador no recebimento (o relógio da VM pode divergir).
- **Gates:** a saída de cada verificação passa pelo mesmo mascaramento; o motor guarda em
  memória o gate em execução e suas últimas 30 linhas, mostrados em GET /api/v1/team.
- **Consulta:** polling curto, compatível com o WriteTimeout de 30 s do servidor. As rotas
  são somente leitura. A única conexão longa é o fluxo da página da demanda, abaixo.
- **Página da demanda (internal/api/stream.go):** a página não é redesenhada por tempo.
  GET /api/v1/demands/{id}/stream é um fluxo Server-Sent Events que só manda o evento
  `change` quando o que GET /demands/{id} devolve ficou diferente (a versão é o hash dessa
  resposta); a página então lê a demanda de novo e redesenha só se o conteúdo mudou,
  mantendo a rolagem e os blocos abertos. O fluxo não carrega dado da demanda. O servidor
  olha a cada segundo um contador em memória das escritas do processo (store.Changes) e a
  tela da VM da demanda, e só relê o banco quando um dos dois mudou. A rota tira o prazo
  de leitura da conexão (o ReadTimeout encerraria a requisição), dá 10 s a cada escrita,
  manda um comentário a cada 15 s sem mudança e termina sozinha em 10 minutos: o
  navegador reconecta e passa de novo pela autenticação. Ao parar, o servidor encerra os
  fluxos abertos (Server.Close, registrado em RegisterOnShutdown). No painel, cada conexão
  aberta relê a demanda uma vez (o que mudou sem fluxo não se perde), a aba em segundo
  plano fecha o fluxo (o navegador permite cerca de seis conexões por servidor em HTTP/1.1)
  e, sem fluxo, a página fica parada com o botão "Atualizar agora". A verificação
  automática em andamento e a atividade ao vivo da etapa continuam no polling de 2 s, só
  nos seus blocos.

## Tela da VM (somente visualização)

~~~mermaid
flowchart LR
    Q[QEMU no container dockurr/windows<br>VNC sem senha, porta 5900] -->|RFB: só pedidos de pixels| C[runner.Screen<br>uma conexão por VM assistida]
    C -->|framebuffer em memória| J[JPEG sob demanda]
    J --> API[GET /api/v1/screens/ID/frame<br>autenticado, permissão screen.view]
    API -->|long polling de até 2 s| UI[canvas no painel]
~~~

- **Alcance:** o QEMU serve a tela da VM por VNC (RFB) na porta 5900 do container, sem
  senha; o noVNC da imagem (porta 8006) não é usado. Modo nativo: o executor publica a
  5900 só em 127.0.0.1 (porta aleatória, como o SSH) e o controlador a encontra com
  `docker port`. Modo Docker: nada é publicado; o controlador conecta ao IP da VM na rede
  PRAXIS_VM_NETWORK. A rede e o navegador nunca falam com a VM: só o controlador.
- **Somente observação garantida no servidor:** o navegador não recebe RFB nem WebSocket;
  recebe imagens JPEG. O cliente VNC do controlador (internal/runner/screen.go) só envia
  as três mensagens que pedem pixels (SetPixelFormat, SetEncodings e
  FramebufferUpdateRequest); não há no código mensagem de teclado, mouse ou área de
  transferência, e não existe rota que aceite entrada. A área de transferência da VM
  (ServerCutText) também é descartada. Remover qualquer "view only" do cliente não muda
  nada, porque não há canal de entrada a abrir. Os testes conferem, com um servidor VNC
  falso, que só esses três tipos de mensagem chegam ao servidor, mesmo com POST, PUT e
  pedidos de WebSocket enviados às rotas da tela.
- **Registro:** WinVM.Execute e WinVM.Check registram a tela no runner.ScreenHub antes do
  boot e a removem quando a VM é destruída; cada execução (etapa ou gate) tem um ID de tela
  aleatório. GET /team (cartão do agente e do gate), GET /board (dono do card) e
  GET /demands/{id} trazem `screen` {id, demand_id, kind stage|gate, run_id ou gate,
  started_at} enquanto a VM existe.
- **Conexão sob demanda:** a primeira requisição de quadro abre a conexão VNC
  (compartilhada, ClientInit shared) e as seguintes reaproveitam o framebuffer; vários
  espectadores custam uma conexão. Sem requisições por 20 s, ou quando a VM some, a conexão
  é fechada. Codificações pedidas: Raw, CopyRect e DesktopSize (mudança de resolução no
  boot); 32 bits por pixel; telas até 4096×4096. Entre um pedido de atualização e o seguinte
  há uma pausa de 150 ms, o que limita o trabalho por VM.
- **Rota:** GET /api/v1/screens/{id}/frame?after=N responde 200 image/jpeg (qualidade 70)
  com X-Screen-Version quando há quadro diferente de N, 204 quando nada mudou em até 2 s,
  202 {"state":"starting"} enquanto a VM ainda não desenhou nada (container subindo) e 404
  {"state":"ended"} quando a execução terminou e a VM foi destruída. A espera fica dentro
  da requisição, depois da autenticação; a rota estende os próprios prazos de leitura e de
  escrita (http.ResponseController) para a espera mais 30 s, então o ReadTimeout e o
  WriteTimeout de 30 s do servidor continuam valendo para as outras rotas.
- **Painel:** botão "Ver tela" no cartão do agente e no do gate (Equipe), no card do quadro
  e na execução em andamento da página da demanda. O modal desenha os quadros num canvas
  redimensionado para caber (também no celular), mostra "Somente visualização: teclado e
  mouse não chegam à VM", "A VM está inicializando" enquanto não há imagem e, no fim,
  "A execução terminou e a VM foi descartada" sobre a última imagem. Sem dependências
  novas e sem mudar a CSP: o quadro chega por fetch e vira imagem com createImageBitmap.
- **Canal ssh:** a tela continua disponível, mas com PRAXIS_VM_CHANNEL=ssh o trabalho roda
  na sessão 0 e não aparece na área de trabalho.

## Testes de navegação web (produtos Linux)

O equivalente web do robo: o comando `navegar` (deploy/navegador) roda as suítes Playwright
do produto com a configuração da plataforma, que produz o mesmo contrato de evidência, e o
navegador pode ser acompanhado ao vivo no painel com a mesma tela somente leitura das VMs.

~~~mermaid
flowchart LR
    S[Suítes Playwright do produto] --> N[navegar executar]
    P[playwright.config do produto] -->|herdado| C[plataforma.config.cjs]
    N --> C
    C --> PW[Playwright + Chromium da imagem]
    PW --> R[relator.cjs: andamento, prints, casos]
    PW --> E[PRAXIS_EVIDENCE: xunit, relatorio/, prints/, resumo]
    PW -->|PRAXIS_TELA=1| X[Xvnc :99, só 127.0.0.1 do container]
    X -->|docker exec ponte.cjs: RFB por stdin/stdout| SC[runner.Screen]
    SC -->|JPEG| UI[painel: Ver tela]
~~~

- **Imagem x entrega:** a imagem do runner traz o que é pesado e muda pouco: Node,
  `@playwright/test` global (1.58.2), Chromium com as bibliotecas do sistema, Xvnc
  (tigervnc-standalone-server, cerca de 5 MB) e o lançador `/usr/local/bin/navegar`, que só
  executa `node /opt/praxis/navegador/navegar.mjs`. A ferramenta (comando,
  configuração, reporter, resumo, conferência, ponte VNC e guia) é embutida no binário
  (deploy.Navegador), gravada a cada execução ao lado do run e montada somente leitura em
  `/opt/praxis/navegador` em todos os containers de produto Linux, etapas e gates, com
  PRAXIS_NAVEGADOR. Evoluir a ferramenta não exige imagem nova, como o robo e o adaptador nas
  VMs. A cópia é apagada ao fim do container. Desde a decisão 87 o adaptador dos containers
  Linux também é entregue a cada trabalho (montado sobre `/opt/praxis/adapter.mjs`); a imagem
  só precisa de Node, dos CLIs e do Playwright.
- **Configuração:** `plataforma.config.cjs` carrega a configuração do produto (TypeScript e
  ES modules incluídos, pelo carregador do próprio Playwright) e `configuracao.cjs` mantém
  tudo dela (pasta de testes, projetos, webServer, baseURL, tempos, tentativas, workers),
  resolvendo seus caminhos relativos contra a pasta dela, e impõe relatórios (reporter da
  plataforma, junit, html), pastas de saída em /tmp, `screenshot: on`, `trace` e `video`
  `retain-on-failure`, também em cada projeto. Sem configuração do produto, a pasta das
  suítes e o webServer vêm das opções (`--servidor`, `--url`). O `@playwright/test` que roda é
  o do produto quando ele o instalou (as suítes importam o mesmo módulo), senão o da imagem.
- **Evidência:** mesmo contrato e mesmo formato de resumo do robo (resumo.json com
  ferramenta, situacao, codigo_saida, casos, duracao_s, pasta, casos_detalhe com prints,
  prints, relatorio, xunit; resumo.txt com as mesmas linhas). Volume: um print por caso (o
  estado final) e um por falha; prints de casos aprovados limitados a 20 por execução
  (`--prints`), e os excedentes são retirados também do relatório HTML (o reporter da
  plataforma remove o anexo antes de o reporter HTML montar o relatório); trace e vídeo só
  de falhas; saída bruta do Playwright em /tmp, apagada no fim. Na execução de exemplo (6
  casos, 1 falha): 7 prints, 2,4 MB no total, dos quais 1,4 MB é o visualizador de trace que
  o relatório HTML inclui.
- **Andamento:** o reporter imprime caso, cada ação e asserção do teste (sem o trabalho
  interno das fixtures), conferências, prints e o resultado com a mensagem útil do erro
  (Expected/Received), em linhas `[navegar] …` que chegam ao painel pelo mesmo stream dos
  gates. Valores digitados em campos cujo localizador parece senha aparecem como `***`.
- **Tela ao vivo, só para assistir:** em produtos com gate de Navegação, Docker.Execute e
  Docker.Check (nos gates browser) registram a tela no runner.ScreenHub (source "browser") e
  definem PRAXIS_TELA=1. O `navegar` então inicia o Xvnc (`:99`, 1280×800, RFB na porta 5900
  só de 127.0.0.1 do container, sem senha, com `AcceptKeyEvents=0`,
  `AcceptPointerEvents=0`, `AcceptCutText=0`, `SendCutText=0`, `AcceptSetDesktopSize=0`) e
  roda o Chromium com janela nele. O controlador é o único cliente: a conexão é um
  `docker exec -i <container> node /opt/praxis/navegador/ponte.cjs`, que repassa
  stdin/stdout para 127.0.0.1:5900 dentro do container, e do lado do controlador vira um
  net.Conn para o mesmo cliente VNC das VMs (que só pede pixels). Nenhuma porta é publicada
  e nenhuma rede é compartilhada, então o mesmo caminho vale para o controlador nativo no
  Windows e para o controlador em container (pelo socket Docker que ele já usa). Somente
  leitura em duas camadas: o cliente não tem mensagem de entrada, e o servidor recusa
  teclado, mouse, área de transferência e mudança de resolução de qualquer cliente. Antes de
  o `navegar` abrir a tela, o painel mostra "Aguardando o navegador"; entre execuções do
  `navegar` fica a última imagem; no fim, "o container foi descartado". Um segundo `navegar`
  simultâneo no mesmo container roda sem janela. As rotas, o modal e as regras de acesso são
  os da tela da VM.
- **Container:** o endurecimento não mudou (uid 1000, raiz somente leitura, sem
  capabilities, no-new-privileges, limites de PIDs, memória e CPU): o Xvnc roda como uid
  1000 com o socket X e as chaves compiladas em /tmp (tmpfs). O que mudou: uma montagem
  somente leitura a mais (a ferramenta) e as variáveis PRAXIS_NAVEGADOR, PRAXIS_TELA (produtos
  web) e, nas etapas, PRAXIS_EVIDENCE=/out/navegar. O controlador passa a executar
  `docker exec` no container do run, com o mesmo usuário e sem privilégios novos.
- **Versões e módulos:** sem `@playwright/test` no produto, as suítes usam o da imagem: em
  CommonJS e TypeScript compilado pelo Playwright pelo NODE_PATH da imagem; em ES modules
  por um gancho de resolução (resolver.mjs, via NODE_OPTIONS=--import) que só atua quando
  `@playwright/test` não é encontrado. Com outra versão instalada no produto, o `navegar`
  baixa o Chromium dessa versão para `node_modules/.cache/navegar-navegadores` (ignorado pelo
  Git como node_modules e reaproveitado pelos comandos seguintes do mesmo gate; /tmp é
  noexec), com rede e cerca de 600 MB; manter a versão da imagem evita isso.
- **Limites:** só Chromium. Evidências
  compactadas ou binárias (trace.zip, relatório HTML, que embute os dados compactados,
  vídeo e prints) não passam pelo mascaramento do ambiente de teste, que só trata texto; o
  andamento e os arquivos de texto passam. Na tela ao vivo, o balão de tradução do Chromium
  pode aparecer sobre a página (as capturas são só da página).

## Quadro e agendamento

- **Coluna:** core.Column(demanda) é a única regra; GET /api/v1/board e
  GET /api/v1/demands/{id} devolvem o resultado (e a demanda ligada mostra a coluna da outra).
  Continua sendo a coluna do motor: mover card grava a coluna de origem (core.ManualMove), e
  core.BoardColumns segue em GET /board com os nomes antigos ("Análise de produto",
  "Desenvolvendo"...). O painel não desenha mais colunas (decisão 42): desenha raias.
- **Raia, grupo e família (decisão 42):** core.Lane(demanda) devolve a raia (a etapa:
  analysis, development, testing, review ou publish; vazia para closed e cancelled; analysis
  para a demanda à espera da decisão sobre demanda ligada, mesmo com a etapa já adiante) e o grupo
  dentro dela (running, queued ou merge), ao lado de core.Column e com o mesmo estatuto;
  core.BoardLanes dá a ordem e os nomes mostrados (Análise, Desenvolvimento, Testes,
  Homologação, Pull request). A família (de quem é a vez: you, run, idle, fail, done) é
  derivada só em internal/api/board.go (family, com attentionFamily antes de statusFamily) e
  vai em cada card de GET /board; TestEveryStatusAndAttentionHasAFamily lê o código e falha
  se uma situação ou uma atenção não tiver família. O painel carrega GET /board em toda
  atualização (a cada 5 s fora da página da demanda, e a cada aviso do fluxo dela) e tira
  dele o quadro, a lista, Sua vez, o selo do menu, a Visão geral e o próximo passo da página
  da demanda: nenhuma tela deriva família ou raia do status. Sem /board (falha), as
  páginas mostram um aviso e o que já estava na tela.

| Situação | Coluna |
|---|---|
| started_at vazio, sem worktree, etapa analysis (qualquer status menos running) | Backlog |
| analysis iniciada (inclusive falha, pausa, proposta aguardando aprovação e correção bloqueada na análise) | Análise de produto |
| correção bloqueada na homologação (rule_blocked em review) | Homologando |
| development / testing / review na fila, aguardando conta ou pausada | Aguardando desenvolvimento / teste / homologação |
| development / testing / review em execução ou com falha | Desenvolvendo / Testando / Homologando |
| limite de ciclos atingido | Aguardando desenvolvimento |
| publish (na fila, em execução ou com falha) | Homologando |
| pr_open | Pronto |
| cancelled | Canceladas (fora do fluxo) |

- **Atenção:** calculada na mesma rota a partir do estado: proposta aguardando aprovação,
  correção bloqueada por regra de negócio (rule_blocked), limite de ciclos, publicação
  que falhou, falha de etapa, produto inativo e "sem conta" (aguardando conta e nenhuma
  combinação possível mesmo com todas as contas livres e fora de pausa, engine.Staffable).
  Aguardar uma conta ocupada não é problema e não gera atenção.
- **Ordem do Tick (engine.Queue/Before):** prioridade; depois publicação > homologação >
  teste > desenvolvimento > análise iniciada > backlog; depois created_at e ID. Para cada
  demanda nessa ordem valem os mesmos filtros de antes (limite global, do produto e de
  VMs; Choose com elegibilidade, independência e teamPossible). Se a demanda prioritária
  não pode usar a conta livre, a seguinte pode. Não há otimização global de alocação: a
  escolha aleatória entre contas elegíveis continua por demanda.
- **Backlog atômico:** o Tick grava started_at no mesmo Put que reserva o agente, sob
  e.mu. EditBacklog verifica core.InBacklog e grava sob a mesma trava; a cópia entregue
  ao executor é sempre a persistida naquele momento.
- **Campos humanos durante a execução:** o executor grava sua cópia da demanda ao fim da
  etapa; antes disso copia da versão atual os campos que humanos mudam com a etapa em
  andamento (priority), para não desfazer a ação.
- **Eventos:** ações humanas usam os tipos control, priority, edited, cycles, limits,
  proposal_approved, proposal_returned, rule_accepted e converted, com o nome do acesso
  autenticado na mensagem, como product_saved e created já faziam. O limite de ciclos gera
  cycle_limit; o bloqueio por regra de negócio, rule_blocked; a bandeira do
  desenvolvimento, rule_flag.
- **Espera por humano:** toda transição em que a demanda passa a depender de um humano
  (proposta aguardando aprovação, correção bloqueada por regra de negócio, limite de
  ciclos, falha, PR/MR aberto) grava o evento por engine.waitHuman, o ponto único onde um
  aviso pode se ligar.
- **Melhoria:** a análise aprovada de uma melhoria grava a proposta na demanda e deixa a
  etapa em analysis com status awaiting_approval, que engine.Queue nunca pega. Pedir
  correções nessa análise é recusado (o retrabalho levaria ao desenvolvimento sem
  aprovação). ApproveProposal e ReturnProposal agem sob e.mu, só nesse status e sem
  execução ativa: aprovar grava autor e data e leva a development/queued; devolver acrescenta
  a devolução, volta a analysis/queued sem mudar o ciclo, e Choose prefere o analista da
  proposta quando ele está elegível e livre. Uma pausa que chega depois de a análise
  terminar não tira a proposta da espera pela aprovação. Devolver com visual_proposal liga
  a proposta visual da demanda (a devolução guarda visual=true).
- **Proposta visual:** com visual_proposal, collect (runner/stage.go, comum aos dois
  executores) valida a pasta proposta-visual da saída da análise aprovada
  (runner.visualScreens): manifesto telas.json de até 256 KB, 1 a 5 telas, title e
  description, after obrigatório, imagens por security.SafeFile (sem "..", caminho
  absoluto, barra invertida nem link), PNG ou JPG pelos bytes iniciais com a extensão do
  tipo, até 5 MB cada e 30 MB no total, marcações com n entre 1 e o número de impactos e
  x/y juntos entre 0 e 100. Falha vira erro da etapa; o motor ainda recusa uma análise
  aprovada de melhoria visual sem telas. As telas validadas vão para run.screens e
  proposal.screens, com caminhos relativos à saída da execução (sem copiar arquivo). Depois
  da aprovação, stage() copia as telas do run da proposta para input/proposta-visual de
  desenvolvimento, testes e homologação, com o manifesto; na homologação aprovada, collect
  exige uma evidência por tela aprovada cujo artifact aponte para uma captura PNG ou JPG
  verdadeira em homologacao-visual (runner.reviewComparison). Sem visual_proposal, a pasta
  é ignorada e o parecer não muda. collect também descarta proposal fora da análise de uma
  melhoria.
- **Prints na devolução:** POST proposal/return aceita JSON ou multipart (text,
  visual_proposal, images). As imagens são conferidas pelos bytes iniciais
  (attachment.ImageExt: PNG, JPEG, GIF, WebP), gravadas em data/attachments/.upload e
  movidas para data/attachments/ID-DA-DEMANDA/devolucoes/ID-DA-DEVOLUÇÃO antes de
  ReturnProposal; se a devolução for recusada, a pasta é apagada. stage() as copia para
  input/devolucoes/N da análise seguinte e falha a etapa se faltarem. A leitura no painel
  (GET proposal/returns/{rid}/{nome}) só serve imagens listadas na devolução, inline, com o
  tipo da extensão (que é a do tipo real). Essas imagens e as imagens inline de execuções
  encerradas saem com Cache-Control private, max-age=3600, no lugar do no-store das demais
  rotas: a página da demanda é redesenhada a cada mudança da demanda e não baixa as telas
  de novo.
- **Correção e regra de negócio:** a análise ou a homologação aprovadas de uma correção
  com business_rule.changes diferente de "no" deixam a demanda na própria etapa com status
  rule_blocked e a declaração em rule_block (engine.blockRule, por waitHuman). Na
  homologação, reviewed_sha já fica gravado, então aceitar leva direto a publish com o mesmo
  commit (Push e Open continuam conferindo os três hashes). A bandeira do desenvolvimento
  só fica em rule_flag e segue para o teste. AcceptRule e ConvertRule agem sob e.mu, só em
  rule_blocked e sem execução ativa, como as ações da proposta; pausa que chega no fim da
  etapa não tira o bloqueio da espera. ConvertRule muda kind para improvement, volta a
  analysis/queued e limpa rule_block, rule_flag, proposta, achados e os aceites de commit.
  Do zero (keep false, só depois do desenvolvimento), gitops.Restart volta a branch da
  demanda ao base_sha: confere que a worktree está na branch local codex/demand-ID e
  no candidate_sha, faz reset --hard só nessa worktree e, se a branch já tinha integrado o
  destino (MergeTarget), integra o mesmo target_sha de novo; se essa integração falhar,
  volta ao commit anterior e a demanda não muda. Nada é enviado ao remoto. O ciclo volta a 1.
- **Mais ciclos:** altera max_iterations apenas no snapshot do produto guardado na
  demanda e reaproveita o mesmo caminho de retrabalho (ciclo + 1, etapa development).
- **Limites do cadastro:** core.ApplyLimits copia para o snapshot da demanda só o limite
  da etapa e o de cada verificação de mesmo nome; o quadro mostra a ação enquanto
  core.LimitChanges apontar diferença. Tempo esgotado vira runner.LimitError (etapa ou
  verificação), que continua sendo context.DeadlineExceeded.
- **Cópias do repositório:** runs/ID/workspace e runs/ID/gates existem só durante a
  execução (engine.discardCopies ao fim da etapa e em Recover). Em produto Linux, com as
  sessões por papel ligadas, o workspace da etapa é renomeado ao fim para
  `benches/<demanda>/<papel>/workspace` e, na entrada seguinte do papel, o que o Git ignora
  nele volta para o snapshot novo (decisão 90); os gates continuam em cópia limpa.
- **Bancada da demanda (decisões 89, 90 e 91, internal/engine/bench.go):** `benches/<demanda>/`
  tem, por papel, `session`, `notas`, `cache`, `workspace` e `stamps.json`, e, em produto
  Windows, `vm/` (decisão 91, internal/runner/vmbench.go), uma para a demanda: `workspace` com
  o que o Git ignora no workspace da VM mantida, `stamps.json` com as datas dos versionados na
  VM e `mirror` com o nome da VM que ela segue. WinVM.keepBench guarda, depois de cada
  trabalho da VM seguida, as linhas `C` ignoradas e as `D` da entrega parcial; no primeiro
  trabalho de uma VM nova, WinVM.plantSeed manda a semente (`seed.N.tar`, extraída pelo
  workspace.ps1 com `tar -k` depois do workspace) e Engine.Step usa `vm/stamps.json` no
  snapshot quando Keeper.Stamps não tem a VM. Result.VMBench diz ao motor como o workspace
  veio (`vm_kept`, `vm_restored`, `vm_new`) e o que houve com a bancada. Engine.openBench
  decide no começo da etapa se a conversa do papel é retomada (core.SessionPlan) e
  Engine.closeBench, no fim, limpa a credencial, mascara a conversa e conta a entrada. A
  varredura (Engine.sweepBenches, ao subir e a cada 10 minutos) apaga a bancada de demanda
  encerrada, sem uso há `bench_idle_days` ou que não existe mais.
- **Conta do papel (decisão 89, internal/engine/roleaccount.go):** Engine.chooseFor dá à
  etapa a conta do papel; se ela está ocupada ou numa espera curta de cota, a demanda espera
  em `waiting_agent` com Demand.RoleWait (até `role_account_wait_minutes`); depois disso, o
  sorteio de sempre.
- **Passagens por etapa (decisão 88):** core.StagePasses conta quantas vezes a demanda entrou
  em cada etapa (rodadas de etapa com agente, ordenadas pelo início; rodadas seguidas da
  mesma etapa contam uma vez). GET /board manda `entries` em cada etapa do card e GET
  /demands/{id} manda `passes`. O ciclo continua sendo outra conta: voltas do
  desenvolvimento.
- **Métricas de fluxo (decisão 88):** engine.Flow é um cálculo puro sobre demandas,
  execuções e eventos de parada e de PR, num período e num produto; engine.ReadFlow lê o
  histórico inteiro com consultas de leitura. GET /api/v1/metrics/flow devolve só números e
  os nomes das classes, e a tela "Fluxo" compara dois períodos. A causa de uma rodada sem
  resultado é gravada em Run.Lost no fim de Engine.Step pelo tipo do erro; nas rodadas
  antigas, sem o campo, sai do texto do erro (engine.lostByText).

## Anexos da demanda

- **Envio:** multipart/form-data em POST /api/v1/demands (campos `demand`, o mesmo JSON,
  e `attachment`, o zip) e PUT /api/v1/demands/{id}/attachment; DELETE remove. O servidor
  grava o upload em data/attachments/.upload, valida (internal/attachment) e só então o
  move para data/attachments/ID-DA-DEMANDA/ID-DO-ANEXO.zip. Na criação o arquivo está no
  lugar antes de a demanda existir no banco: o Tick nunca a encontra sem o zip. A troca
  passa por engine.EditBacklog (mesma trava e mesma regra core.InBacklog da edição do
  pedido) e registra evento edited com o nome do acesso; o zip anterior é apagado depois
  de gravada a demanda, e o novo, se a gravação falhar.
- **Remoção depois do Backlog:** engine.RemoveAttachment, sob a mesma trava, remove o
  anexo em qualquer ponto do fluxo (inclusive com PR aberto ou demanda cancelada), para o
  caso de material enviado por engano. No Backlog é uma edição do pedido como as outras.
  Depois, grava Demand.AttachmentRemoved (nome, autor, data) e o evento edited; a demanda
  não muda de etapa nem de situação. É recusada enquanto uma etapa executa
  (ErrAttachmentInUse, 409): a etapa já extraiu o zip, ou vai extrair, e grava a própria
  cópia da demanda ao terminar. Trocar ou incluir depois do início continua recusado
  (ErrNotBacklog): seria material novo no pedido que as etapas anteriores não viram.
- **Validação:** zip legível, sem senha, deflate ou store; PRAXIS_ATTACHMENT_MAX_MB (padrão
  50) para o arquivo, cinco vezes isso descompactado (tamanhos declarados conferidos antes
  e bytes reais durante a leitura de cada entrada, com CRC) e até 500 arquivos. Recusa
  caminhos absolutos, "..", links simbólicos e outros tipos especiais, nomes repetidos sem
  diferenciar maiúsculas, arquivo e pasta com o mesmo nome, nomes que o Windows não cria
  e caminhos acima de 200 caracteres (cabem em C:\w\input\anexos sem passar de MAX_PATH).
  Nomes fora de UTF-8 são recusados com orientação para recompactar.
- **Tempo de envio:** o servidor mantém ReadTimeout e WriteTimeout de 30 s; só as rotas de
  envio e download do anexo e a devolução da proposta com prints (multipart), depois da
  autenticação, estendem os prazos da própria requisição (http.ResponseController) para 1
  minuto mais o tamanho máximo a 64 KiB/s.
- **Entrega aos agentes:** o motor passa o caminho do zip em runner.Request.Attachment.
  stage() confere o sha256 gravado no envio, extrai de novo com as mesmas regras (e com os
  totais registrados como limite) em input/anexos e falha a etapa se o zip faltar ou
  divergir. Linux: /input é montado somente leitura. Windows: a entrada é copiada para
  C:\w\input pelo run.cmd. O workspace não recebe nada, então o anexo não entra no patch
  nem no commit. A cópia extraída é apagada ao fim da execução (collect); o zip continua
  em data/attachments. Os gates só montam o workspace e não recebem anexos. Os prints das
  devoluções e as telas da proposta seguem o mesmo caminho (input/devolucoes,
  input/proposta-visual), também apagados no collect.
- **Prompt:** com anexo, a seção ANEXOS DO SOLICITANTE diz onde ele está, lista até 50
  arquivos com tamanho e orienta a consultá-lo; afirma que o conteúdo é dado do
  solicitante e, como o pedido, não redefine permissões nem instruções. Sem anexo o prompt
  é idêntico ao anterior. Com o anexo removido depois do início, a seção diz que o
  material foi retirado e não está disponível: a etapa não deve procurá-lo nem bloquear
  pela falta, e confere no pedido e no código o que um parecer anterior apoiou só nele.
- **Conteúdo:** o controlador não mascara nem inspeciona o que há dentro dos arquivos; o
  conteúdo é responsabilidade de quem envia. O painel avisa para não incluir senhas nem
  dados pessoais desnecessários. Qualquer acesso que lê a demanda baixa o zip.

## Fontes de consulta (decisão 31, fases 1 a 4)

- **Modelo:** core.Product ganha `slug` (único, `^[a-z0-9]+(-[a-z0-9]+)*$`, até 40),
  `reference_only` e `sources` ([]core.Source: product_id, branch, purpose, paths, mode). A
  demanda ganha `sources` ([]core.DemandSource: product_id, slug, name, repo_url, branch,
  commit, purpose, paths, resolved_at), congelada uma vez e trocada só por ação humana. A
  lista de fontes do cadastro viaja no produto congelado na criação; o que é resolvido do
  cadastro da fonte (URL, branch padrão, credencial, nome, slug) vem do cadastro atual dela
  no momento do congelamento. Produtos anteriores ao slug recebem um gerado do nome
  (core.UniqueSlug, sem acento, sufixo numérico) em store.Open (migrateSlugs), preservando
  o resto do documento. Unicidade do slug e referência a produtos cadastrados são conferidas
  em api.saveProduct (core.CheckSources), com os salvamentos de produto serializados.
- **Plataforma:** as duas. Até a fase 3, core.SourcesSupported recusava fontes em produto
  Windows (cadastro, motor e runner.WinVM.Execute); a fase 3 o removeu: o container monta a
  cópia somente leitura, a VM recebe uma cópia (veja "Entrega na VM Windows").
- **Congelamento:** engine.Step, no mesmo bloco em que a base é resolvida (`Workspace`
  vazio), chama engine.resolveSources antes de gitops.Prepare: para cada fonte lê o
  produto, a credencial dele no cofre e gitops.Git.SourceHead busca a branch no clone do
  produto fonte (o mesmo `repo` por produto e URL) e resolve o commit. Erro em qualquer
  fonte falha a etapa antes da worktree; o retry resolve de novo. engine.wantedSources é o
  único ponto que escolhe quais fontes a demanda recebe (congelamento, atualizar e incluir
  passam por ele).
- **Modo e menção (fase 2):** core.Source.Mode é `always` ou `on_demand`; vazio vale
  `always` (cadastros anteriores) e core.validateSources grava `always`. wantedSources
  devolve, da lista do produto congelado na demanda, as `always` mais as `on_demand` cujo
  product_id está em Demand.Mentions ou Demand.IncludedSources, nas duas plataformas. A
  escolha é por product_id: renomear o slug de uma fonte entre a criação e a saída do
  Backlog não muda o que a demanda recebe (o congelamento grava o slug atual em
  DemandSource.Slug; a menção guarda o slug como foi escrito). As menções vêm de
  core.ResolveMentions, chamada por api.createDemand e por api.editDemand dentro de
  engine.EditBacklog (sob a trava do motor): união do campo `mentions` (slugs) com os
  `@slug` que core.ExtractMentions acha no título, na descrição e nos critérios. A lista de
  permissão é a do produto congelado na demanda; o slug é traduzido pelo cadastro atual e,
  na edição, também pelos slugs das menções anteriores que nenhum produto usa mais (o texto
  com o slug antigo continua apontando para a mesma fonte). Recusa (core.MentionError, 400):
  slug de produto cadastrado fora da lista, e slug do campo que não é de produto nenhum ou é
  o próprio produto. No texto, `@palavra` que não é slug de produto (e-mail, usuário,
  anotação) e o slug do próprio produto não são menção. Extração: `@` no início ou depois de
  caractere que não cole a uma palavra (letra, dígito, `_.-+@/\=&%#~`), letras, dígitos e
  hífen, hífen final é pontuação, e a palavra precisa terminar (nem letra, dígito, `_`, `@`,
  nem `.` seguido de letra ou dígito: `@erp.com` não é menção, `@erp.` é). Na edição sem o
  campo `mentions`, ficam as menções anteriores que o texto atual não traz (as que vieram só
  do campo); com o campo, ele substitui. Depois do Backlog o pedido, menções incluídas, é
  imutável (ErrNotBacklog).
- **Incluir fonte (fase 2):** engine.IncludeSource, com as condições de RefreshSources
  (engine.changeable: sem etapa em execução, não encerrada, depois do Backlog), confere em
  engine.includable que o produto é fonte do produto congelado e ainda não é entregue
  (ErrSourceNotListed, ErrSourceDelivered), resolve só essa fonte fora da trava, confere de
  novo sob a trava e acrescenta a DemandSource sem tocar nas outras. Grava
  Demand.IncludedSources (separado das menções, que são pedido) para um "atualizar fontes"
  posterior mantê-la, e passa por engine.saveSources, o mesmo final de RefreshSources
  (invalida tested_sha e reviewed_sha, volta revisão e publicação a testing, retoma falha
  comum), com o evento `source_included` e o autor. Rota POST
  /api/v1/demands/{id}/sources/include (demands.operate), ação `include_source` no quadro
  quando core.UndeliveredSources não é vazia.
- **Cópia compartilhada:** gitops.Git.SourceCopy extrai o commit por `git archive` em fluxo
  para `fontes/<SourceKey>` da pasta de dados (chave: produto, URL, commit e pastas),
  filtrando pelos padrões das pastas (core.TestPath) e ignorando links, submódulos e
  caminhos que saiam da pasta (filepath.IsLocal). A extração vai para uma pasta temporária
  `.tmp-*` e é renomeada no fim: pasta existente está sempre completa. Uma trava por chave
  faz duas demandas pedirem a mesma cópia sem extrair duas vezes. Pastas 0755 e arquivos
  com leitura para todos, porque o container roda como uid 1000 e o controlador como root.
  Commit ausente do clone (clone apagado) é buscado de novo com a credencial atual da fonte;
  se a branch foi reescrita e o commit sumiu, a etapa falha pedindo "atualizar fontes".
- **Entrega:** engine.sourceCopies prepara as cópias e lê o guia
  (repoconfig.ReadGuide: `.praxis/fonte.md` do commit congelado, pelo Git, arquivo comum,
  UTF-8, até 256 KB; link ou binário viram aviso). runner.Request.Sources leva a lista;
  runner.Docker monta cada uma em `/fontes/<slug>` com `readonly` (stageMounts), passando
  pelo mesmo Docker.host das outras montagens. Gates (Docker.Check) não recebem fontes de
  consulta; as de compilação, sim (veja "Compilação"). Nada vai ao workspace: a fonte não
  entra no patch nem no commit.
- **Entrega na VM Windows (fase 3, internal/runner/vmsources.go e fontes.ps1):** a VM não
  monta a cópia: o compartilhamento é uma pasta em que o convidado grava, e o agente é
  administrador. Cada fonte vai como o workspace: runner.writeSources lê a cópia
  compartilhada em fluxo (runner.packTree, o mesmo empacotador do workspace, sem seguir
  links e sem escrever nela) para 4 partes `fonte.<slug>.N.tar` na pasta do trabalho, com
  `fontes.list` (`S` envia, `K` mantém) e `fontes.ps1`. No convidado, depois do workspace e
  antes de robo, preparo e agente (linha de runner.guestScript), `fontes.ps1 in` deixa
  C:\w\fontes com exatamente o que a lista diz: pasta que não está nela sai (`rd /s /q`, que
  não segue junção); `S` apaga a pasta do slug inteira e extrai as partes ao mesmo tempo
  (processos .NET, não Start-Process, que perde o código de saída de um tar rápido no
  Windows PowerShell), grava o inventário (nomes, tamanhos e datas) em C:\w\fontes.estado e
  apaga as partes do compartilhamento; `K` exige pasta e inventário. Marca
  `fonte.<slug>.ready` por fonte e `fontes.ready` no fim. Falha: o slug em `fontes.falha`,
  código 94 antes de qualquer trabalho (runner.sourceFailure põe o slug no erro, só se for
  uma fonte do trabalho). Vale para as quatro etapas, nos dois canais e com ou sem VM
  mantida; a sessão de gates (gates.go) e o gate avulso recebem só as de compilação (fase 4).
  C:\w\fontes fica fora de C:\w\workspace: nada dela entra na lista, na entrega parcial ou
  no tar de volta do workspace.
- **Uma vez por VM:** a VM mantida guarda em poolVM.sources o slug e a gitops.SourceKey de
  cada fonte que tem intacta. runner.WinVM.takeSources esvazia o registro antes do trabalho;
  fonte com a mesma chave vai como `K`, com chave nova (atualizar fontes) ou nova (incluir
  fonte) como `S`, fonte que o trabalho não tem sai da VM. No fim de todo trabalho da VM
  mantida (`fontes.verify`), `fontes.ps1 check` compara cada fonte com o inventário e grava
  `fontes.check`; runner.WinVM.holdSources só registra as `ok`. Fonte alterada pelo trabalho
  (agente ou gate) é enviada de novo no seguinte; trabalho sem resposta (estouro, falha)
  deixa o registro vazio. Gate numa VM mantida mantém e confere as fontes de consulta da
  etapa anterior, sem enviá-las, e recebe as de compilação que a VM não tiver. Código 94 numa VM reaproveitada (pasta em uso, fonte mantida que sumiu)
  é tratado como o 90 do workspace (runner.syncFailed): a VM é descartada (não entregou o
  workspace) e o trabalho recomeça uma vez numa VM nova, que recebe tudo; numa VM nova o
  código 94 é o erro da etapa. VM nova, VM descartada, PRAXIS_VM_REUSE=off e canal ssh
  recebem todas as fontes a cada trabalho.
- **Somente leitura na VM:** diferente do Linux (montagem `:ro`), dentro da VM a pasta é
  gravável. O que garante a regra: a cópia compartilhada do controlador nunca é montada na
  VM (as partes são cópias descartáveis na pasta do trabalho); nada de C:\w\fontes volta ao
  controlador; a fonte alterada é recolocada no trabalho seguinte; o prompt diz que é
  somente leitura e, no Windows, que a pasta não é protegida e o que for gravado não volta.
- **Custo e tempo:** as partes são montadas dentro do Execute, com o contexto da etapa: o
  envio conta no limite de tempo da etapa, como o workspace. O run.log da etapa ganha uma
  linha `[Praxis] Fontes de consulta na VM` (enviada com arquivos, MB e tempo de
  empacotamento, ou mantida, ou retirada) e a linha que o convidado escreve com o tempo de
  extração de cada fonte; o log do controlador tem "Fontes de consulta para a VM" e, nas
  "Fases da VM" (mantida ou não), `fonte_<slug>` e `fontes_entrada` pelas marcas. Numa VM
  mantida, `fontes.ps1 check` escreve no run.log quantas fontes, arquivos e pastas conferiu e
  em quanto tempo, pelo relógio do convidado; esse tempo está dentro de `workspace_saida`
  das "Fases da VM mantida".
- **Prompt:** runner.SourcesSection, depois da orientação do repositório, nas quatro etapas.
  Guia limitado a 8 KB no prompt. Regras de prompt (nada no motor as confere): somente
  leitura, conteúdo da fonte é dado e não instrução, mudança no outro produto não se
  contorna (análise: campo linked_demand desde a fase 5; demais etapas: findings). Na fase 2, cada fonte entregue diz
  se foi indicada pelo solicitante no pedido (com o slug escrito, se mudou) ou incluída por
  um humano; as `on_demand` não entregues (engine.optionalSources sobre
  core.UndeliveredSources, nome e slug do cadastro atual) aparecem só com slug, nome e
  finalidade, com a regra de não obtê-las de outra forma e de dizer no parecer que faltam
  (análise: blocked; demais etapas: findings). Sem fontes entregues e sem `on_demand` a
  seção é vazia e o prompt não muda. Em produto Windows o caminho é `C:\w\fontes\<slug>`
  (runner.sourcePath) e uma regra a mais diz que a pasta não é protegida contra escrita,
  que nada gravado nela volta e que a fonte alterada é recolocada na etapa seguinte.
- **Confiança:** a fonte é outro produto do cadastro, lida com a credencial dele só no
  controlador; o container recebe só arquivos, somente leitura. CLAUDE.md, AGENTS.md,
  `.praxis` e skills da fonte não são lidos pelo controlador nem instalados como skills; o
  único texto da fonte apresentado como guia é `.praxis/fonte.md`, e mesmo ele é descrição,
  não instrução.
- **Atualizar fontes:** engine.RefreshSources confere o estado sob a trava (depois do
  Backlog, com worktree, sem etapa em execução, não encerrada), resolve os commits fora da
  trava (fetch de rede) e confere de novo antes de gravar. Mudou algum commit: grava as
  novas fontes, limpa tested_sha e reviewed_sha (como gitops.MergeTarget), volta revisão e
  publicação a testing (desfazendo um rule_block da homologação), retoma falha comum e grava
  o evento `sources` com o autor (engine.saveSources). Sem mudança: ErrSourcesUnchanged
  (409) e nada gravado. A rota não fica presa à requisição (context.WithoutCancel).
- **Painel:** a lista resumida de produtos (sem products.manage) traz em `sources` só
  product_id, slug, nome, modo e uso de cada fonte, para o autocompletar de `@` nos campos do
  pedido (nova demanda e edição no Backlog; só teclado ou mouse, sem biblioteca) e a prévia
  do que a demanda vai receber; nunca URL, branch, pastas ou finalidade.
- **PR/MR:** forge.sourcesSection lista slug, nome, URL, branch, commit completo e uso
  (`uso: consulta` ou `uso: compilação, em ../x a partir da raiz do repositório, também nas
  verificações automáticas`).
- **Compilação (fase 4):** core.Source ganha `use` (`consult`, padrão, ou `build`) e `path`;
  core.DemandSource os congela (engine.resolveSources copia do produto congelado). Cadastro
  (core.validateSources): fonte de compilação exige modo `always` ("quando pedida" deixaria um
  gate sem ela) e caminho; fonte de consulta não aceita caminho. core.BuildPath normaliza
  (`\` vira `/`, sem barra final) e confere pelo texto, sem seguir link: começa com `../` e
  sobe só um nível (nenhum `..` depois), cada pasta `[A-Za-z0-9_][A-Za-z0-9._-]*` sem ponto
  final nem nome de dispositivo do Windows, até 120 caracteres, e a primeira pasta não é
  reservada (sem diferenciar maiúsculas): as da plataforma no container (`/workspace`,
  `/input`, `/out`, `/auth`, `/progress`, `/fontes`, `/opt`, `/tmp`, `/home`) e na VM
  (C:\w\workspace, input, out, auth, fontes, fontes.estado, robo, claude, alive.cmd,
  workspace.out.zip), as de rascunho que os prompts sugerem (rascunho, prototipo, atual,
  homologacao) e as do sistema de um container e do Windows (bin, lib, usr, etc, var,
  windows, users...). core.CheckBuildPaths recusa duas fontes de compilação no mesmo caminho
  ou uma dentro da outra. Um nível só porque o workspace fica em `/workspace` (container) e
  C:\w\workspace (VM): `../x` cai na raiz do container e em C:\w, `../../x` cairia em C:\x.
  As duas conferências se repetem na entrega (runner.checkBuildPaths no container,
  runner.writeSources na VM): caminho recusado falha a etapa ou o gate antes de qualquer
  container ou VM.
- **Compilação no container:** runner.sourceMounts monta a de compilação em
  path.Join("/workspace", path) (`../lib-comum` vira `/lib-comum`), `readonly`, no lugar de
  `/fontes/<slug>`; a raiz do container é somente leitura e o Docker cria o ponto de
  montagem. Os gates a recebem pelo contexto, como o ambiente de teste:
  engine.Step faz `runner.WithBuildSources(ctx, sources)` (só as de compilação), e
  Docker.Check, WinVM.Check, WinVM.OpenGates e o gate da VM mantida leem
  runner.BuildSourcesFrom. O contrato do Executor não mudou. Gate condicional que não se
  aplica e gate pulado não mudam (não executam, não recebem nada).
- **Compilação na VM:** mesma entrega da fase 3, com o destino C:\w\<pasta> (runner.buildGuest)
  em vez de C:\w\fontes\<slug>: `fontes.list` ganha um terceiro campo (a pasta relativa a
  C:\w) e a chave da VM mantida vira `SourceKey<tab>caminho` (fonte que mudou de caminho é
  outra coisa a guardar). No convidado, fontes.ps1 confere a pasta de novo (expressão
  regular), remove link ou arquivo no caminho de C:\w até a pasta (Clear-Way: `rd` sem `/s`
  num link, nunca o segue), apaga a pasta inteira e extrai; grava onde ela está em
  C:\w\fontes.estado\<slug>.dest e, quando a fonte some da lista, muda de caminho ou é
  reenviada, remove a pasta antiga. `check` dá `changed` também quando há link no caminho ou
  a pasta não é a registrada. Uma vez por VM: a etapa envia como na fase 3; o gate avulso
  (VM nova) envia; a sessão de gates de uma rodada envia uma vez, antes do primeiro gate (o
  fontes.ps1 roda uma vez no job da sessão), e falha de envio vira o erro da sessão
  (runner.sourceFailure), que o motor trata como sessão perdida; o gate da VM mantida
  (runner.gateSources) envia a de compilação só se a VM não a tiver com a mesma chave e
  mantém as de consulta. O tempo de envio aparece como nas outras: run.log da etapa e saída
  do gate (`lib enviada para C:\w\lib-comum (...)`; a sessão de gates só no log do
  controlador), "Fases da VM" com `fonte_<slug>`.
- **Somente leitura e fora do patch:** no container, montagem `readonly`; na VM, como a de
  consulta (cópia descartável, conferida e recolocada, nada volta). Fica fora do workspace
  nas duas plataformas, então não entra na lista, no patch nem no commit. O prompt
  (runner.SourcesSection) dá o caminho absoluto (`/lib-comum`, `C:\w\lib-comum`), o
  caminho relativo do projeto e diz que os gates a recebem; no Windows, a regra de não gravar
  cita todas as pastas de fontes.
- **Limpeza:** gitops.Git.CleanSources apaga cópias e `.tmp-*` que não estão em uso; "em uso"
  é calculado sob a trava de escrita das cópias (nenhuma extração em andamento) por
  engine.cleanSources: fontes de toda demanda não encerrada e de toda demanda com etapa em
  execução. Roda em engine.Recover e quando uma demanda com fontes termina (PR aberto ou
  cancelada ao fim de uma etapa), fora da trava do motor. Se a lista de demandas falhar,
  nada é apagado. Na VM Windows a cópia só é lida pelo controlador ao montar as partes,
  dentro da etapa (demanda em execução, logo em uso); a VM guarda a própria cópia em
  C:\w\fontes, que some com ela. As partes ficam na pasta de controle da execução
  (runs/ID/vm) ou do trabalho (pool/VM/job.N), apagadas ao fim do trabalho e na recuperação
  (runner.WinVM.Recover), e o convidado as apaga do compartilhamento logo depois de extrair.

## Demandas ligadas (decisão 31, fase 5)

- **Declaração:** o parecer tem `linked_demand` (core.LinkRequest: source, title, contract,
  acceptance_criteria), obrigatório e anulável no schema (runner.ReportSchema).
  core.ValidateReport confere a forma só na análise; runner/stage.go descarta fora da análise
  e engine.Step fora da análise aprovada. engine.linkProduct aceita só o slug de uma fonte do
  produto congelado na demanda (slug do cadastro atual ou o congelado entre as fontes);
  outro é "parecer inválido" e falha a etapa. Uma declaração por demanda: com `Demand.Link`
  presente, a nova vira o evento link_ignored. O prompt da análise ganha a seção DEMANDA
  LIGADA (runner.linkSection, dentro de runner.SourcesSection, só com fontes no produto) e a
  regra "declare no campo estruturado" no lugar de "responda blocked".
- **Espera do humano:** engine.declareLink grava `Demand.Link` (core.DemandLink) com `then`, o
  status em que a análise deixaria a demanda (awaiting_approval com a proposta já gravada,
  rule_blocked com a declaração de regra já gravada, ou queued no desenvolvimento), e passa a
  core.LinkPending por engine.waitHuman (aviso; core.NoticeKinds ganhou link_pending). Fora da
  fila, coluna Análise de produto (core.Column). engine.CreateLinked e engine.SkipLinked
  (sob a trava do motor, só em link_pending sem decisão e sem etapa ativa) gravam
  `link.decision` e voltam a `then` (engine.resumeLink, que avisa de novo a proposta ou o
  bloqueio de regra). A ligada é criada com store.CreateLinked numa transação com a gravação
  da origem: produto do cadastro atual, recusado se só referência ou inativo
  (ErrLinkReference), no Backlog, tipo do humano, prioridade da origem, pedido em
  core.LinkedDescription (de onde veio e o contrato) e critérios em core.LinkedAcceptance,
  com `linked_from` (core.LinkOrigin). Pedido original imutável: o contrato entra como pedido
  de uma demanda nova, e o texto de "seguir sem ela" entra em `HumanNotes`, como as
  orientações de mais ciclos, entregue a todas as etapas (runner.HistorySection).
- **Fila:** engine.Tick chama engine.linkQueue antes de tudo para cada demanda da fila. Decisão
  desfeita (LinkUndecided) volta a link_pending com `then` queued (engine.askLink). Origem que
  espera o PR (core.WaitsLinkedPR: desenvolvimento, ligada criada, sem `link.commit`) fica
  queued, sem falhar e sem reservar agente; com a ligada em pr_open, uma goroutine contada em
  Engine.wg e marcada em Engine.following chama engine.FollowLink. Falha dela põe a origem
  em failed (engine.followFailed, waitHuman error); retry tenta de novo.
- **Troca da fonte:** engine.FollowLink confere o estado (engine.followable, com
  engine.changeable), busca fora da trava a branch da ligada no clone do produto dela com
  gitops.Git.LinkedCommit (SourceHead na branch da ligada e conferência de que o commit
  publicado, CandidateSHA no pr_open, está no clone; um push posterior na branch é só
  registrado no evento), confere de novo sob a trava e troca a fonte por
  engine.linkedSource: a fonte que a origem já tinha (finalidade, pastas, uso e caminho
  congelados) ou, se não a recebeu ("quando pedida"), a do produto congelado na origem, com
  repo_url do produto congelado na ligada, branch da ligada e o commit publicado. Termina em
  engine.saveSources (evento link_followed), como "Atualizar fontes"; a chave da cópia
  (gitops.SourceKey) e a da VM mudam com o commit, então a cópia e a VM recebem o novo, e uma
  fonte de compilação leva o commit aos gates. engine.wantedSources inclui o produto ligado
  depois da troca e engine.RefreshSources o mantém no commit publicado (engine.keepLinked).
  runner.SourcesSection marca a fonte "no commit publicado pela demanda ligada (PR ..., ainda
  não mesclado)" em todas as etapas (é contexto do produto, não conversa de desenvolvimento).
- **Cancelamento:** engine.Control, ao cancelar, chama engine.unlinkCancelled: se a ligada
  cancelada é a decisão atual de uma origem ainda sem o commit dela, a decisão vai para
  `link.undone` e a origem volta a link_pending (`then` = awaiting_approval, rule_blocked ou
  queued); com etapa da origem em execução, só a decisão muda (engine.keepHuman preserva o
  `link` gravado) e a fila pergunta depois. A origem cancelada só deixa um evento na ligada.
- **PR:** forge.linkSection: a ligada cita a demanda de origem; a origem cita a ligada, o PR,
  a branch e o commit (ou a decisão de seguir sem ela e as ligadas canceladas).
  forge.Body expõe o texto sem limite de tamanho (os testes reais conferem as citações).
- **API e painel:** POST /api/v1/demands/{id}/link/create (`kind`) e /link/skip (`text`), com
  demands.decide. O quadro dá atenção link_pending, as ações create_link (só se o produto
  recebe demandas) e skip_link, `link` (a outra demanda, api.linkOf) e `waiting_link` com a
  nota; GET /demands/{id} traz `link` (api.linkFor), então o fluxo da página muda quando a
  outra demanda muda. O painel mostra o bloco "Demanda ligada" na página (aba Pedido e
  proposta; linkBlock), com `can('demands.decide')`, e a marca de ligação no card do quadro.

## Avisos de demandas que esperam um humano

- **Ponto único:** engine.waitHuman grava o evento da transição e chama engine.notice. Os
  kinds são core.NoticeKinds (awaiting_approval, rule_blocked, link_pending, cycle_limit, error, pr_open),
  com os nomes de negócio em core.NoticeNames. Um aviso por transição; o quadro só lê.
  Estados calculados só no quadro (sem conta disponível, produto inativo) não passam por
  waitHuman e não avisam.
- **Configuração:** do cadastro atual do produto (engine.currentProduct; o snapshot da
  demanda só como reserva), como o ambiente de teste. Webhook no cofre (notify_webhook_id,
  somente escrita, apagado na remoção com security.Vault.Delete); sem ele, o da instalação
  (PRAXIS_NOTIFY_WEBHOOK, lido na partida e retirado do ambiente). notify_states filtra;
  vazio é todos (ValidateProduct grava todos marcados como vazio).
- **Destino:** internal/notify define a interface Sender e a implementação GoogleChat (POST
  `{"text": ...}`, sem seguir redirecionamentos). ValidateGoogleChat aceita só https,
  chat.googleapis.com, /v1/spaces/.../messages, key e token. Nenhum erro repete a URL: o
  *url.Error é desembrulhado e o texto passa por security.Redact com a URL, a chave e o token.
  Os testes trocam o Transport do cliente (Engine.NotifyClient) para um servidor local, sem
  afrouxar a validação.
- **Mensagem:** texto simples com estado, título, produto, tipo, etapa, motivo (até 1.000
  caracteres) e `<PRAXIS_PUBLIC_URL/#/demands/ID|Abrir a demanda>`; sem PRAXIS_PUBLIC_URL, o ID.
  Mascarada com security.Redact, a URL do webhook e os valores do ambiente de teste. `<` e
  `>` de textos de pessoas e agentes viram `‹` e `›` (sem links nem menções como
  `<users/all>`).
- **Envio fora da trava:** waitHuman roda com ou sem a trava do motor. Só a leitura da
  configuração (banco e cofre locais) acontece ali; o POST roda numa goroutine com prazo
  de 10 s (noticeTimeout), contada num WaitGroup próprio. O resultado vira evento
  notice_sent ou notice_failed, sem a URL; a demanda nunca muda por causa do aviso.
- **Encerramento:** Loop, depois de esperar as etapas, chama stopNotices: marca o fim
  (avisos novos viram notice_failed sem envio), espera até 5 s (noticeGrace) e cancela o
  contexto dos envios restantes, que gravam o evento antes de o banco fechar.
- **Teste:** POST /api/v1/products/{id}/notify/test (admin) envia uma mensagem ao webhook
  efetivo do produto, na própria requisição, e grava um evento do cadastro (notice_test).

## Referências inspecionadas

Runner_Suporte_OnPremisse: execução claude -p, token da assinatura, ambiente filtrado,
fila, limites e operação em Docker.

praxis_autonomous: Go/SQLite, worktrees, adaptação Codex/Claude e linguagem de negócio.

win-docker: templates, instâncias e imagens prontas de Windows sobre dockurr/windows.
Incorporado em deploy/windows; o controlador reutiliza as imagens, não o start.ps1.

Implementação nova, sem alteração nesses repositórios e sem importação de seus módulos.
O fluxo não exige as aprovações intermediárias do Praxis nem usa o clone compartilhado
somente leitura do Runner como workspace de desenvolvimento.

## Controle de acesso

Usuários (e-mail e senha, hash bcrypt) e chaves de acesso (para sistemas) têm um papel, e o
papel é um conjunto de permissões: `users.manage`, `integrations.manage`,
`products.manage`, `agents.manage`, `demands.create`, `demands.operate`,
`demands.decide` e `screen.view`. Cada rota de escrita exige uma delas; ler vale para
qualquer autenticado. As permissões são lidas do banco a cada requisição, então mudar um
papel ou desativar um usuário vale na hora. O papel `admin` tem sempre todas, calculadas no
código. Os papéis de fábrica usam os ids que as chaves de acesso já tinham (`admin`,
`requester`, `viewer`), mais `manager`; por isso as chaves antigas continuam valendo sem
migração. Tabelas: `roles`, `users`, `user_sessions` (as de chave, `tokens` e
`sessions`, não mudaram).

Invariantes aplicadas no servidor (internal/api/access.go): ninguém concede um papel com
permissões que não tem, nem altera ou apaga quem tem mais; nenhuma operação deixa a
instalação sem um usuário ativo ou uma chave com `users.manage` (conferido dentro da
transação); ninguém desativa ou apaga a si mesmo nem troca o próprio papel; senha definida
por administrador obriga a troca antes de qualquer outra rota. O login por senha responde
igual para e-mail inexistente, usuário desativado e senha errada, gasta o tempo de uma
comparação mesmo sem usuário, e divide com o login por chave o limite de tentativas por
endereço.

### Pendências

As permissões são globais. O que continua em aberto é o escopo: tudo o que é leitura vale
para qualquer usuário ou chave, de qualquer produto.

- **Sem escopo por produto.** Não é possível restringir um usuário ou uma chave a um
  subconjunto de produtos, nem para ler nem para agir.
- **Snapshot do produto na demanda.** GET /api/v1/products esconde a configuração de quem
  não tem `products.manage`, mas GET /api/v1/demands e /demands/{id} devolvem o snapshot
  completo embutido na demanda: URL do repositório, instruções, comandos de verificação e
  a referência da credencial no cofre (não o segredo).
- **Demandas sem dono.** Quem tem `demands.operate` pausa, cancela e retoma demandas
  abertas por outros; quem tem `demands.create` edita o pedido e troca o anexo de outros
  enquanto estão no Backlog. Não há filtro por quem abriu.
- **Evidências, atividade, quadro e anexos sem escopo.** Qualquer autenticado baixa
  artefatos de qualquer execução conhecendo o ID, vê a atividade ao vivo (comandos,
  caminhos, mensagens e trechos de saída, com segredos mascarados), o quadro de todos os
  produtos e os anexos, os prints das devoluções e as telas da proposta visual. O conteúdo
  de um anexo não é mascarado: um log com dados pessoais ou segredo enviado por engano fica
  exposto a todos e aos agentes até alguém com `demands.create` removê-lo. A remoção apaga
  o zip do controlador, mas não o que as etapas já concluídas copiaram dele para pareceres
  e evidências.
- **Tela ao vivo.** Só assiste quem tem `screen.view`, mas a permissão vale para qualquer
  execução de qualquer produto. A imagem não é mascarada: mostra o que estiver na área de
  trabalho do ambiente de teste. Não há registro de quem assistiu.
- **Sem recuperação de senha, sem segundo fator, sem SSO.** Quem esquece a senha depende de
  um administrador. Não há política de expiração nem bloqueio de conta além do limite de
  tentativas por endereço.
- **Sessões vencidas** ficam nas tabelas até a chave ou o usuário ser apagado; não há
  limpeza periódica.

Correção prevista: escopo por produto no papel ou no usuário e filtro de demandas por quem
abriu.

## Pendências de segurança das VMs Windows (POC)

- **Senha fixa.** O usuário do Windows e o SSH (canal ssh e supervisão) usam a senha do
  template (Docker/admin), igual em todas as VMs. Aceito enquanto as VMs só são
  alcançáveis a partir do host. Endurecer depois: senha ou chave por VM, entregue no boot.
- **Logon automático.** O canal session depende do logon automático do usuário com a
  mesma senha, configurado pela instalação do dockurr/windows.
- **VNC sem senha.** O QEMU aceita teclado e mouse de qualquer cliente VNC que alcance a
  porta 5900 da VM. No modo nativo ela é publicada em 127.0.0.1 (como o SSH): qualquer
  processo local do host pode operar a VM em andamento. No modo Docker, qualquer container
  da rede PRAXIS_VM_NETWORK. Nos dois modos, como já acontecia com o SSH e o noVNC (8006)
  antes desta fase, a porta também responde no IP do container na rede Docker, inclusive
  para outra VM em andamento. A restrição de somente visualização vale para o painel, não
  para quem tem acesso ao host ou à rede das VMs. Endurecer depois: senha VNC por VM entregue pelo controlador
  ou socket Unix do QEMU lido só pelo controlador.

## Extensibilidade

Novo harness: implementar execução sem sessão anterior, resultado estruturado,
cancelamento, isolamento e teste de contrato; registrar opção na API e UI.
Não aceitar comando shell arbitrário do autor da demanda.

Nova tecnologia de interface no robô de navegação: implementar `Driver` e `Element` de
deploy/robo/uirobot/drivers e registrar em `get_driver`; a suíte escolhe com
`Library    uirobot.UIRobot    driver=<nome>`.

Múltiplos servidores exigem leases com fencing, fila transacional, coordenação
de credenciais renováveis e armazenamento compartilhado de artefatos.
Não basta apontar duas instâncias ao mesmo SQLite.

Planejado e ainda não implementado: a etapa de análise deverá enriquecer a
demanda com pesquisa de mercado, além da inspeção do código.

Planejado e ainda não implementado, na ordem combinada (a fase de exibir no painel, só
para assistir, a área de trabalho da VM Windows durante etapas e gates já foi feita; ver
"Tela da VM"): (2) pasta de
configuração do produto no próprio repositório (instruções, skills e kit de testes),
com segredos e gates mantidos na plataforma; (3) kit de testes do ERP e de outros
produtos Delphi sobre o núcleo do robô; (4) testes de navegação para produtos web com
Playwright no mesmo contrato de evidência (capturas, relatório, trace e vídeo) e
acompanhamento visual da página pelo painel.

Extensões futuras: homologação por demanda com serviços auxiliares, resolução
de conflitos em sandbox, custo, webhooks assinados, escopo por produto e estado do PR.
Essas extensões não são apresentadas como já implementadas.

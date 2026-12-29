# Referência do Praxis 2

Manual de referência: instalação no Windows, contas, fluxo em detalhe, quadro, avisos, pasta `.praxis`,
verificações, produtos Windows, API, operação e testes. Para entender o projeto, comece pelo [README](../README.md).

- [Iniciar no Windows](#iniciar-no-windows)
- [Configuração inicial](#configuração-inicial)
- [Usuários, papéis e permissões](#usuários-papéis-e-permissões)
- [Autenticação das contas](#autenticação-das-contas)
- [Fluxo de entrega](#fluxo-de-entrega) ([Proposta visual](#proposta-visual), [Regra de negócio nas correções](#regra-de-negócio-nas-correções))
- [Quadro](#quadro)
- [Acompanhamento ao vivo](#acompanhamento-ao-vivo)
- [Avisos no Google Chat](#avisos-no-google-chat)
- [Configuração do produto no repositório (.praxis)](#configuração-do-produto-no-repositório-praxis)
- [Verificações do produto](#verificações-do-produto) ([Testes de navegação web (navegar)](#testes-de-navegação-web-navegar))
- [Produtos Windows](#produtos-windows) ([Testes de navegação (robo)](#testes-de-navegação-robo), [Tela da VM no painel](#tela-da-vm-no-painel-somente-visualização))
- [API](#api) ([Proposta da melhoria](#proposta-da-melhoria), [Regra de negócio da correção](#regra-de-negócio-da-correção), [Anexo](#anexo-material-de-apoio))
- [Operação](#operação) ([Instalação criada antes da troca de nome](#instalação-criada-antes-da-troca-de-nome))
- [Testes](#testes)
- [Escopo e limites](#escopo-e-limites)

## Iniciar no Windows

Em servidor Linux, siga o guia [PRODUCAO.md](../PRODUCAO.md): `scripts/preparar-ubuntu.sh`
prepara o sistema e `scripts/start.sh` faz o mesmo que o script abaixo.

Requisito: Docker Desktop com containers Linux. Na pasta do projeto:

~~~powershell
.\scripts\start.ps1
~~~

Abra **http://localhost:8095**. A primeira chave de administrador fica em
**data/bootstrap-token.txt**. O segredo não é impresso no log.
O script cria .env com o caminho absoluto de dados e constrói as duas imagens.
Não sobrescreve um .env existente.

~~~powershell
docker compose ps
docker compose logs -f controller
docker compose stop controller
~~~

Para desenvolvimento nativo, com Go 1.26 e Git:

~~~powershell
docker build -f deploy/runner.Dockerfile -t praxis-runner:local .
go run ./cmd/praxis
~~~

O controlador nativo usa data/ e escuta somente em 127.0.0.1:8095.
O controlador Docker cria containers irmãos pelo daemon. Não execute dois
controladores sobre a mesma pasta: existe uma trava do sistema operacional.

## Configuração inicial

1. **Produtos:** repositório, branches de origem/destino, provedor de PR/MR,
   credencial Git/PR, imagem Docker e comandos obrigatórios de validação.
2. **Agentes:** contas e funções. Ative pelo menos três identidades que permitam
   distribuir desenvolvimento, testes e revisão sem reaproveitar o autor.
3. **Usuários:** entre com a chave inicial e cadastre as pessoas, cada uma com o papel que
   define o que ela pode fazer (veja "Usuários, papéis e permissões").
4. **Integrações:** crie chaves de acesso, também com um papel, para os sistemas que usam a
   API.
5. **Demandas:** informe o tipo (obrigatório, sem padrão) e descreva a necessidade e o
   aceite. **Correção (bug)** restaura um comportamento errado sem mudar regra de negócio e
   segue o fluxo automático; se a análise ou a homologação concluir que ela muda regra de
   negócio, o card é bloqueado até um humano decidir. **Melhoria** muda ou acrescenta comportamento: a análise
   documenta uma proposta e um humano a aprova antes do desenvolvimento (veja o fluxo).
   Melhoria pode pedir **proposta visual**: a análise entrega também as telas novas ou
   alteradas, capturadas do produto real (veja "Proposta visual"). O fluxo começa
   automaticamente quando há conta elegível e capacidade no produto, a menos que a demanda
   seja criada **em espera** (campo paused); nesse caso alguém a libera depois, na página da
   demanda. **Teste** é para um card que uma pessoa já desenvolveu numa branch e só precisa
   ser testado (veja "Demanda de teste").

| Provedor | URL de instância/API | Identificador |
|---|---|---|
| GitHub público | vazio | organização/repositório |
| GitHub Enterprise | https://host/api/v3 | organização/repositório |
| GitLab | vazio para gitlab.com; ou https://gitlab.suaempresa | grupo/subgrupo/projeto ou ID |
| Azure DevOps | https://dev.azure.com/organização | projeto/repositório |

Use credencial de leitura/escrita e criação de PR/MR, restrita aos repositórios necessários.
A credencial Git fica no controlador; o harness não a recebe. Repositório local funciona
no controlador nativo; em Docker, precisa de bind mount explícito no controlador.
Branches de origem e destino podem diferir. Branch da demanda (decisão 33): `hotfix/T_<ID>`
numa correção (N3) e `T_<ID>` numa melhoria (customização), onde ID é o número do card do
board (importada) ou o ID interno informado na criação. Demandas criadas antes do campo usam
codex/demand-ID. A plataforma nunca sobrescreve uma branch remota de mesmo nome com outro
histórico: a publicação falha e diz por quê. Uma demanda de teste não cria branch: trabalha
na branch informada no pedido (veja "Demanda de teste").

## Usuários, papéis e permissões

Quem acessa o Praxis 2 é um **usuário** (uma pessoa, que entra no painel com e-mail e senha)
ou uma **chave de acesso** (um sistema, que chama a API com `Authorization: Bearer`). Os
dois têm um **papel**, e o papel é um conjunto de **permissões**:

| Permissão | O que libera |
|---|---|
| `users.manage` | Cadastrar, alterar, desativar e apagar usuários; criar e alterar papéis |
| `integrations.manage` | Emitir e revogar chaves de acesso |
| `products.manage` | Cadastrar e alterar produtos, testar o aviso e ver o cadastro completo |
| `agents.manage` | Ver, cadastrar e alterar as contas de agente |
| `demands.create` | Abrir demandas, editar o pedido no Backlog, trocar o anexo no Backlog e removê-lo (também depois do Backlog) |
| `demands.operate` | Pausar, retomar, cancelar e priorizar demandas, conceder ciclos e aplicar limites; ler o quadro da triagem agora, pedir nova triagem de um card e parar uma triagem funda |
| `demands.decide` | Aprovar ou devolver propostas; aceitar ou converter mudança de regra de negócio; criar a demanda ligada ou seguir sem ela; aprovar ou rejeitar um card da triagem, alterar as notas, devolver para aprofundar e concluir sem liberar (triagem funda) |
| `screen.view` | Assistir à tela das VMs e do navegador dos testes |
| `settings.manage` | Alterar os limites de execução (demandas e VMs ao mesmo tempo, reserva do servidor) |

Ler (demandas, quadro, equipe, atividade, evidências, a lista resumida de produtos) não exige
permissão: vale para qualquer usuário ou chave. As permissões são globais; não há restrição
por produto.

Papéis de fábrica, criados na primeira partida:

| Papel (id) | Permissões |
|---|---|
| Administrador (`admin`) | Todas, sempre. Não pode ser alterado nem apagado. |
| Gestor (`manager`) | Produtos, agentes, abrir, conduzir e decidir demandas, assistir à tela |
| Solicitante (`requester`) | Abrir, conduzir e decidir demandas, assistir à tela |
| Leitor (`viewer`) | Só leitura |

Gestor, Solicitante e Leitor são papéis comuns: podem ser alterados, e apagados quando
ninguém os usa. Papéis novos são criados em Usuários › Papéis, marcando as permissões.
Mudar as permissões de um papel vale na requisição seguinte de quem o tem.

Regras que o servidor aplica:

- **Ninguém concede o que não tem.** Só se atribui a um usuário ou a uma chave um papel cujas
  permissões cabem nas de quem atribui, e só se altera ou apaga um usuário, uma chave ou um
  papel que não tenha mais permissões do que quem age.
- **Ninguém tranca o sistema.** Nenhuma operação pode deixar a instalação sem um usuário
  ativo ou uma chave com `users.manage`.
- **Ninguém altera a si mesmo.** Não é possível desativar ou apagar o próprio usuário, trocar
  o próprio papel, nem revogar a chave em uso.
- **Senha provisória.** A senha definida por um administrador, na criação ou numa
  redefinição, obriga a troca no primeiro acesso: até trocar, a pessoa não faz mais nada. A
  senha tem de 10 caracteres a 72 bytes e é guardada só como hash bcrypt. Desativar um
  usuário ou redefinir a senha encerra as sessões dele.
- Cada mudança de usuário, papel ou chave fica registrada, com o nome de quem a fez.

**Primeiro acesso.** A chave inicial (data/bootstrap-token.txt) tem o papel Administrador:
entre com ela, cadastre os usuários e guarde a chave em lugar seguro, ou revogue-a depois
que houver um usuário administrador. Com chaves ou usuários cadastrados, nenhuma chave
inicial é criada de novo. As chaves emitidas antes de existirem usuários continuam valendo,
com o papel de mesmo nome.

Não há recuperação de senha por e-mail: quem esquece a senha pede a um administrador que a
redefina. A sessão do painel dura 12 horas.

## Autenticação das contas

**Claude Code:** gere a credencial com claude setup-token, na conta desejada, e cadastre
como **Token OAuth da assinatura**. O runner injeta CLAUDE_CODE_OAUTH_TOKEN apenas na
execução dessa conta. Também aceita chave API Anthropic, com cobrança própria.
O adaptador não usa --bare, pois esse modo não utiliza o token de assinatura.
A saída é --output-format stream-json (com --verbose, exigido nesse modo): um evento por
linha enquanto o agente trabalha; o parecer vem do structured_output do evento final.
Subagentes (fases do plano): a ferramenta Agent fica liberada em --allowedTools, com o
mesmo --permission-mode dontAsk, que os subagentes herdam (o que pediria permissão é
negado, nunca fica esperando). O adaptador os mantém em primeiro plano
(CLAUDE_CODE_DISABLE_BACKGROUND_TASKS=1, o que também desliga comandos Bash em segundo
plano), sem forks da conversa (CLAUDE_CODE_FORK_SUBAGENT=0), sem aninhamento
(CLAUDE_CODE_MAX_SUBAGENT_SPAWN_DEPTH=1) e com o texto deles no stream
(CLAUDE_CODE_FORWARD_SUBAGENT_TEXT=1).
Com a opção "Acessa a internet para buscas" da seção Privacidade do produto (decisão 109), o
pedido da etapa leva `web_search` e o adaptador acrescenta `WebSearch,WebFetch` a
--allowedTools, em container e em VM Windows; sem ela, a linha de comando é a de antes.

**Codex:** suporta login por dispositivo. O código temporário mostrado no login **não**
é o segredo que deve ser cadastrado. Use um perfil dedicado, conclua o login e importe
o arquivo auth.json completo:

~~~powershell
# Execute em um terminal dedicado à configuração desta conta.
$env:CODEX_HOME = Join-Path $env:USERPROFILE '.codex-praxis-conta1'
codex -c cli_auth_credentials_store=file login --device-auth
# Importe o auth.json desse diretório no formulário do agente.
~~~

O login por dispositivo pode precisar estar habilitado na conta/workspace.
O arquivo contém uma sessão renovável. Cada execução recebe uma cópia temporária;
a versão renovada retorna criptografada ao cofre e a cópia temporária é removida.
Há no máximo uma execução por agente, inclusive para proteger a renovação.
Também é possível cadastrar uma chave OpenAI API.
Subagentes do Codex (spawn_agent) vêm ligados por padrão no codex exec (recurso
multi_agent, estável); o adaptador passa -c features.multi_agent=true para não depender
do padrão. Eles herdam o sandbox e a política de aprovação da execução.

Não importe pastas inteiras de configuração ou histórico. Não cole credenciais na
demanda nem no Git. Cadastre cada conta real uma única vez.

Referências oficiais verificadas:
- [Claude: autenticação e setup-token](https://code.claude.com/docs/en/authentication)
- [Claude: execução programática](https://code.claude.com/docs/en/headless)
- [Codex: autenticação](https://learn.chatgpt.com/docs/auth)
- [Codex: execução programática](https://learn.chatgpt.com/docs/non-interactive-mode)
- [Claude: subagentes](https://code.claude.com/docs/en/sub-agents) e
  [Codex: subagentes](https://learn.chatgpt.com/docs/agent-configuration/subagents)

## Fluxo de entrega

No painel, cada etapa tem um nome só, em todas as telas: analysis é **Análise**, development
**Desenvolvimento**, testing **Testes**, review (revisão final) **Homologação** e publish
**Pull request**. Identificadores da API, prompts, avisos e os nomes das colunas do motor
(`core.BoardColumns`, como "Análise de produto") não mudam.

1. **Análise:** interpreta o pedido, inspeciona o produto e registra plano e
   suposições. Não exige aprovação humana do plano. O plano sai **em fases**, cada uma com
   uma separação lógica e autocontida (objetivo, arquivos e áreas, dependência de fases
   anteriores e como verificar que ficou pronta); a quantidade segue o tamanho real do
   trabalho, e uma mudança pequena é uma fase única. *Planejado, ainda não implementado:*
   enriquecer a demanda com pesquisa de mercado, além da leitura do código.
   Numa **melhoria**, a análise também entrega uma **proposta** em linguagem de negócio:
   entendimento do pedido, o que será feito, impactos (usuários, dados, integrações),
   demais rotinas, telas e relatórios afetados (com onde ficam no código), critérios de
   aceite verificáveis e o **refinamento** que o time de produto fazia fora do Praxis: a
   **história do usuário** ("Como <quem>, quero <o quê>, para <benefício>", em três partes que
   a plataforma junta numa frase) e os **requisitos**, um por item, em linguagem de negócio.
   Parecer aprovado sem a proposta completa, com a história e ao menos um requisito, é
   recusado. A correção não tem proposta nem refinamento. Quando a demanda nasceu de um card
   aprovado na triagem, a análise recebe o parecer da triagem (resumo, alternativa já
   existente, notas com os motivos, produtos impactados apontados, achados) e a observação de
   quem aprovou, como dado a conferir no código, para não recomeçar do zero; de uma triagem funda
   recebe também o dossiê inteiro. A demanda fica
   em "Aguardando aprovação", em **Sua vez**, e nenhum agente a pega. Um humano
   **aprova** (segue para o desenvolvimento) ou **devolve** com um texto dizendo o que
   faltou, e prints se ajudarem (veja "Proposta visual"). Devolvida, volta à análise sem
   contar ciclo de desenvolvimento, de preferência com o mesmo analista (outro assume se
   ele não estiver livre); o analista recebe a proposta anterior e todas as devoluções,
   com os prints, responde a cada ponto e entrega a proposta completa atualizada. Aprovada,
   a proposta (com as telas, se houver) passa a fazer parte do pedido nas etapas seguintes.
   Demandas sem tipo (criadas antes do campo) seguem direto.
   Numa **correção**, a análise declara no parecer se a correção muda regra de negócio
   (veja "Regra de negócio nas correções"). "Não" segue direto para o desenvolvimento;
   "sim" ou dúvida bloqueia a demanda antes de gastar desenvolvimento.
   A análise também é o **filtro do pedido**: confere cada critério de aceite contra o
   código e os dados do ambiente de teste, diz no plano como cada um será comprovado e
   confere o pedido contra o que a orientação do repositório manda não atender. Numa
   correção, critério contraditório, inaplicável ou impossível de comprovar, ou pedido fora
   do que o produto atende, vira parecer bloqueado com a declaração em dúvida: a demanda
   para no mesmo bloqueio de regra de negócio, para um humano decidir. Um parecer
   bloqueado sem declaração também para ali, com o resumo como a decisão pendente. Numa
   melhoria, o problema dos critérios entra na proposta que o humano aprova.
2. **Desenvolvimento:** recebe pedido, plano e correções; implementa e testa.
   Com plano de várias fases, o desenvolvedor **orquestra**: cada fase vai a um subagente
   dedicado que recebe só o contexto daquela fase (fases independentes em paralelo,
   dependentes em ordem), e o desenvolvedor integra, roda as verificações obrigatórias e
   responde sozinho pelo parecer. Com fase única, ou em correções pontuais de retrabalho,
   executa direto. Na VM Windows a área de trabalho é uma só (testes de tela um por vez,
   conduzidos pelo desenvolvedor); no container, o mesmo vale para servidores e portas de
   teste. Os subagentes rodam dentro da etapa, com a mesma conta e a mesma máquina: para a
   plataforma continua sendo uma etapa de um agente. Consomem mais tokens da conta.
   O controlador aplica o patch e cria o commit na worktree. Numa correção, o
   desenvolvimento vai até o fim, sem parar por causa de regra de negócio: se achar que a
   correção exigiu mexer em regra, só registra uma bandeira no parecer, que vai para a
   homologação.
3. **Testes independentes:** outra identidade recebe pedido original (numa melhoria, com
   a proposta aprovada por um humano), contexto administrado do produto, snapshot do
   código e o histórico da demanda (abaixo). Testa os critérios do pedido, o comportamento
   alterado e seus efeitos diretos e indiretos, com casos de limite, erro e regressão
   pertinentes. O foco é causal: uma rotina compartilhada pode afetar arquivos que não
   aparecem no diff. Pode acrescentar testes nos padrões configurados. Não precisa
   repetir toda a suíte do produto apenas por ela estar cadastrada; o controlador executa
   as verificações obrigatórias que se aplicam.
4. **Gates determinísticos:** comandos do produto rodam em containers sem credenciais
   de harness, no commit que inclui os testes independentes. Uma verificação com "Só
   quando a demanda alterar" (`paths`, padrões com a sintaxe dos padrões de teste) roda só
   se a demanda alterou algum arquivo que case; senão fica registrada como "não se aplica"
   e não reprova. Vazio, roda sempre.
   O snapshot entregue às etapas e aos gates é um repositório Git novo cujo commit tem como
   pai a base da demanda (a branch de destino com que a entrega foi atualizada por último):
   `git diff HEAD~1` lista o que a demanda alterou, e o gate de um produto grande pode
   compilar ou testar só o que foi afetado. Sem alteração ainda (análise e primeiro
   desenvolvimento), o snapshot tem um único commit. Os objetos vão empacotados, sem
   `git gc` automático e com `core.checkStat=minimal`, para a cópia para uma VM não quebrar
   nem deixar o `git status` lento.
5. **Homologação (revisão final):** terceira identidade, sessão nova, pedido original,
   código/diff e o histórico da demanda. Avalia a rotina de forma mais ampla: seu fluxo
   completo, comportamentos adjacentes, integrações e riscos pertinentes. Parte do que
   já foi comprovado no mesmo commit e contexto, repete o que tiver motivo para duvidar
   e testa o que faltou; a aprovação continua vinculada ao commit. Numa
   correção, também responde, olhando o diff real, se as alterações mudam regra de negócio
   além de uma correção e além do que um humano já aceitou; "sim" ou dúvida num parecer
   aprovado bloqueia a publicação. Numa melhoria com telas aprovadas, abre cada tela no
   produto entregue, captura a tela final e compara com a aprovada.
6. **Publicação:** confere hashes, atualiza o destino, faz push somente da branch
   da demanda e cria PR/MR. Repetir publicação consulta o PR existente.
   O texto do PR traz o pedido, os critérios e os pareceres de testes e homologação; cada
   verificação aparece com a primeira linha do comando. No Azure DevOps o texto é encurtado
   para 4.000 caracteres, o limite do provedor, mantendo o aviso final. Quando o provedor
   recusa a chamada, a falha da demanda traz a mensagem dele.

**Depois do PR aberto** (decisão 111). O Praxis nunca conclui, abandona nem reativa um PR/MR: a
revisão e o merge são de uma pessoa, no provedor. O que ele faz é ler o estado do PR, para a
demanda não ficar em "PR aberto" depois de resolvida. A cada 10 minutos, por demanda em "PR
aberto", o controlador pergunta ao provedor (Azure DevOps, GitHub ou GitLab) com a credencial do
produto:

| O provedor diz | A demanda fica | O que acontece |
|---|---|---|
| aberto (ativo, rascunho) | PR aberto (`pr_open`) | nada muda; nova consulta em 10 minutos |
| concluído (merge feito) | **PR concluído** (`merged`) | sai da raia Pull request e vai para Encerradas; evento `pr_merged` com quem concluiu e quando; o card do Azure DevOps vai para o lugar de "PR concluído", se o produto tiver um |
| abandonado ou fechado sem merge | **PR abandonado** (`pr_abandoned`) | sai da raia Pull request e vai para Encerradas; evento `pr_abandoned`; o controlador não consulta mais esse PR |

Na página da demanda, quem tem a permissão demands.operate usa **Conferir o PR agora** para não
esperar a próxima consulta; é também o caminho de volta de uma demanda com PR abandonado que
alguém reativou no provedor (ela volta a "PR aberto", evento `pr_reopened`). Uma consulta que
falha (token recusado ou sem leitura de código, PR que o provedor não acha, provedor fora do ar)
não muda a demanda: o motivo aparece no próximo passo dela, o evento `pr_check_failed` sai uma
vez por motivo diferente e a consulta seguinte tenta de novo. "PR concluído" e "PR abandonado"
valem como demanda entregue em tudo o que "PR aberto" já valia (ID interno ocupado, card que não
é importado de novo, demanda ligada que esperava esse PR). Não há ação de fluxo sobre elas: um
PR abandonado que precisa de trabalho novo pede outra demanda. Os PRs que já estavam abertos
quando esta função chegou são conferidos na primeira passada.

### Sessão de cada papel e bancada

Com as sessões por papel ligadas (Recursos; decisões 89 e 90), a demanda tem três papéis:
Desenvolvimento (a análise e o desenvolvimento, numa só conversa), Testes e Homologação. Cada
papel fica com a conta que começou e, a cada volta, retoma a própria conversa: o agente recebe
um prompt de volta ("VOLTA À DEMANDA: Testes, 2ª entrada desta conversa") com só o que mudou
desde a última vez que aquele papel viu a demanda (para os testes e a homologação, o commit
novo, o diff desde o que examinaram, em `volta.patch`, e o que o desenvolvimento respondeu a
cada achado deles). A conversa recomeça, com notas de passagem, na primeira entrada do papel,
quando a conta ou o harness muda, depois de 8 entradas ou 64 MB (configuráveis) e quando a
conversa não pode ser retomada. A conversa de um papel nunca vai para a máquina de outro.

Em produto Linux o papel também reencontra o workspace que deixou: os arquivos versionados são
sempre os do commit da etapa, e o que o Git ignora (dependências instaladas, saída de
compilação) volta da entrada anterior, com uma pasta de cache em `/cache`. As verificações
oficiais continuam numa cópia limpa.

Em produto Windows o workspace é o da VM mantida da demanda, de todos os papéis (decisão 28), e
o controlador guarda a cada trabalho o que o Git ignora nele, com a compilação (decisão 91).
Quando a VM é trocada, a VM nova recebe isso antes do trabalho começar ("A VM nova recebe a
bancada da demanda: N arquivo(s)..." e "Bancada da demanda restaurada na VM nova em X" no log),
e os arquivos versionados ganham as datas que tinham na VM anterior, para a compilação não
recomeçar do zero. Arquivos que o Windows não aceita, links e o que o commit agora versiona
ficam de fora; o log nomeia os primeiros. Se a semente falhar, a etapa segue com a VM fria.

- **Detalhe da execução:** "Sessão: retomou a conversa do papel (testes): conversa 1, entrada
  2." ou "Sessão: começou conversa nova do papel (testes): conversa 2, conta trocada.", seguido
  de "sessão <8 primeiros caracteres do id da conversa>", do contexto da primeira chamada (só
  Claude Code), dos resumos automáticos da conversa, do tamanho, e de "Bancada quente" ou
  "Bancada fria (motivo)". Em VM: "Bancada quente (VM nova com a bancada da demanda
  restaurada)", com "A VM nova recebeu N arquivo(s) da bancada (X MB, extraídos em Y s)" e,
  quando houver, quantos ficaram de fora.
- **Página da demanda:** a linha "Sessões dos papéis" e, para quem opera demandas, o botão
  "Recomeçar sessões e bancada" (com confirmação), que apaga as conversas, as notas e as
  bancadas; a próxima entrada de cada papel começa do zero.
- **Histórico:** eventos `session_resumed` e `session_new` a cada etapa, `bench_trimmed`
  quando a bancada passa do teto de disco (em VM, a saída de compilação guardada da VM é
  descartada), `bench_vm_skipped`, `bench_vm_seed_failed` e `bench_vm_discarded` na bancada da
  VM, `bench_removed` quando fica sem uso e `bench_reset`
  quando alguém a recomeça.
- **Vida:** tudo é apagado quando a demanda termina (PR aberto, cancelada, concluída ou
  encerrada sem conclusão) e depois de 7 dias sem uso. Passando de 20 GB, os workspaces e os
  caches saem e as conversas ficam.
- **API:** `GET /demands/{id}` traz `bench` na demanda (`roles`, por papel: `agent_id`, `harness`,
  `number`, `entries`, `bytes`, `harness_id`, `last_stage`, `last_sha`, `updated_at`; e
  `removed_at`, `removed_why`, `trimmed_at`) e `session` em cada execução (`role`, `mode`
  `resumed` ou `new`, `reason`, `number`, `entry`, `bytes`, `harness_id`, `context_tokens`,
  `compactions`, `bench` `warm` ou `cold`, `bench_reason`). Nenhum caminho da bancada e nada da
  conversa sai pela API.

### O que devolve a demanda

Com a regra do que devolve a demanda ligada (Recursos, "Regra do que devolve a demanda";
decisão 92), um achado de testes ou de homologação só devolve a demanda ao desenvolvimento
quando o controlador consegue conferir a base dele:

- **Critério violado:** o achado cita o identificador de um critério da demanda. Os critérios
  aparecem na aba "Pedido e proposta", em "Critérios da demanda": `CA1`, `CA2`... do campo
  Critérios de aceite (um por item da lista; sem lista, um por linha; acima de 30 itens, o texto
  inteiro é um critério; sem critérios, `CA1` é o próprio pedido), `CP1`... da proposta aprovada
  e `PE1`... dos problemas anteriores à demanda que uma pessoa mandou resolver (o número é a
  posição do problema no bloco).
- **Regressão no uso conhecido do produto:** funcionava antes da demanda (demonstrado na mesma
  entrada) e a entrada ou o fluxo aparece no produto: num teste, dado de exemplo ou documento do
  commit base (`arquivo:linha`), num arquivo da pasta de saída que mostra o dado na base de
  teste, ou no próprio pedido (`pedido: <trecho>`). Regressão sem uso conhecido fica em
  "Possíveis regressões fora do uso conhecido do produto".
- **Risco de segurança introduzido pela demanda:** numa linha que a demanda acrescentou.

Em todos os casos a falha é reproduzida na própria entrada (um teste que falhou ou um arquivo
da pasta de saída). O resto é observação: fica registrada, aparece na página da demanda e no
PR/MR e não devolve a demanda. Os testes passam a receber o diff da demanda (`change.patch`)
para conferir o que ela muda e demonstrar uma regressão.

- **Parecer recusado pela regra:** um parecer que pede correções sem nenhum achado com base é
  devolvido ao agente na mesma sessão, com o que fazer (aprovar com observações, ligar o achado
  a um critério ou demonstrar a regressão). Se o parecer continua assim depois das correções, a
  rodada termina como "entrega recusada" e a demanda para em "Precisa de atenção" com o motivo
  da regra, como qualquer parecer recusado.
- **Desenvolvimento:** recebe em "Correções solicitadas" só os achados que devolveram a demanda,
  cada um com o texto do critério (ou a regressão, ou a linha do risco) ao lado; as observações
  chegam numa seção "fora do escopo desta demanda: não corrija".
- **Página da demanda:** "Critérios da demanda" e "Achados e observações" (os que devolvem a
  demanda, os que devolveram e foram corrigidos, as observações e as possíveis regressões fora do
  uso conhecido), na aba "Pedido e proposta". O histórico registra `convergence` quando o
  controlador registra um achado como observação ou quando uma observação volta como defeito.
- **PR/MR:** seções "Achados que devolveram a demanda e foram corrigidos" (com o critério que
  violavam), "Observações registradas" e "Possíveis regressões fora do uso conhecido do
  produto", até 30 itens cada, mascaradas como o resto do texto.
- **Demanda em curso quando a regra foi ligada:** um defeito aberto antes dela não tem base. Na
  próxima entrada de testes ou de homologação ele é confirmado, se foi corrigido; repetido sem
  base, vira observação quando outro achado devolve a demanda e, sozinho, faz o parecer voltar
  para correção na sessão; e testes ou homologação podem registrá-lo como observação com a
  justificativa. Omitido, continua segurando a aprovação, como antes.
- **Desligada:** qualquer defeito apontado devolve a demanda, como antes, e o prompt, o diff dos
  testes e o PR voltam ao que eram. A demanda de teste (decisão 54) nunca usa a regra.
- **API:** `GET /demands/{id}` traz `criteria` (`id`, `source` `request`, `proposal` ou
  `preexisting`, `text`) e, quando há, `findings` com `blocking`, `fixed`, `observations` e
  `outside` (cada item com `id`, `title`, `ground` e `note`). Os achados do registro da demanda
  (`findings_ledger`) e do parecer ganham `basis`, `criterion_id`, `base_evidence`, `usage`,
  `location`, `demoted`, `demoted_note` e `reopened`; cada execução de testes e homologação
  julgada traz `convergence` (`blocking` por base, `observations`, `demoted` por motivo
  `no_basis`, `not_reproduced` ou `outside_usage`, `reopened`, `refused`). `PUT /settings`
  aceita `convergence` (`on` ou `off`); sem o campo, o valor salvo fica.

### Verificações oficiais uma vez por commit

Com as verificações uma vez por commit ligadas (Recursos, "Verificações oficiais uma vez por
commit"; decisão 93), o controlador roda as verificações obrigatórias do produto logo depois da
entrega do desenvolvimento, na mesma execução, e as etapas seguintes do mesmo commit usam o
resultado:

- **Reprovação do código depois do desenvolvimento:** a demanda volta ao desenvolvimento sem
  passar pelos testes, contando o ciclo como antes. O desenvolvimento recebe, por verificação
  reprovada, o nome, os casos que falharam, o fim da saída (até 4.000 bytes, mascarado) e os
  nomes dos arquivos de evidência, para corrigir sem rodar tudo de novo. A execução de
  desenvolvimento fica "pediu correções".
- **Testes e homologação:** recebem a seção "VERIFICAÇÕES OFICIAIS DO COMMIT" (cada verificação,
  o resultado, a execução de origem e os casos) e o arquivo `input/verificacoes.json`
  (`C:\w\input\verificacoes.json` no Windows), e não repetem as verificações: rodam só o que
  precisam além delas.
- **Fim dos testes:** as verificações rodam de novo só se o testador mudou arquivos (testes
  gravados) ou se algo de que o resultado depende mudou (uma decisão sobre falhas, o ambiente de
  teste, a base selecionada). Senão, a execução de testes copia o resultado do commit, marcado
  "passou por reuso do resultado do commit" com a execução de origem, e o PR/MR diz "PASSOU por
  reuso do resultado do commit".
- **Commit sem resultado nos testes:** quando a rodada depois do desenvolvimento não terminou
  (tempo, infraestrutura), quando o ambiente estava fora ou quando a demanda já estava nos
  testes ao ligar, as verificações rodam no começo dos testes, antes do agente. Uma reprovação
  ali devolve a demanda sem iniciar o agente de testes (execução marcada "só verificações").
- **Ambiente:** depois de uma reprovação, se o produto tem a conferência do ambiente, o
  controlador a roda; se ela falhar, a reprovação não vale como resultado do commit, não conta
  ciclo e a demanda espera o ambiente como na conferência antes das etapas.
- **Página da demanda:** "Verificações por commit", na aba "Pedido e proposta", com o resultado
  de cada commit (aprovado ou reprovado, quais falharam, gatilho, execução e duração).
- **Desligadas:** as verificações rodam só no fim dos testes, como antes, sem seção nem arquivo.
  A demanda de teste (decisão 54) nunca usa a regra.
- **API:** `GET /demands/{id}` traz na demanda `commit_results` (`key`, `sha`, `tree`, `run_id`,
  `trigger` `development`, `testing_start` ou `testing_end`, `passed`, `failed`, `duration_ms`,
  `at`); cada execução com rodada traz `commit_checks` (`key` e `rounds`, cada uma com
  `trigger`, `sha`, `key`, `outcome` `passed`, `functional`, `operational` ou `environment`,
  `reused`, `origin_run_id`, `duration_ms`, `saved_ms`, `at`) e, quando rodou só as
  verificações no começo dos testes, `checks_only`. Uma verificação reaproveitada traz `reused`
  com `trigger`; cada item de `gate_feedback` traz `output_tail` e `artifacts`. O histórico
  registra `commit_checks` a cada rodada. `PUT /settings` aceita `commit_checks` (`on` ou
  `off`); sem o campo, o valor salvo fica.

### Livro de evidências

Com o livro de evidências ligado (Recursos, "Livro de evidências"; decisão 94), o controlador
guarda, por demanda e por critério, o que já foi provado e em que commit, e as etapas citam a
prova em vez de provar de novo:

- **Desenvolvimento:** registra uma prova por critério em `evidence` (`criterion_id`, `basis`
  `test` com `ref` = o comando do teste aprovado e `test_file` = o arquivo do teste, de
  preferência, ou `run`).
- **Testes e homologação:** recebem a seção "LIVRO DE EVIDÊNCIAS" e o arquivo
  `input/livro.json` (`C:\w\input\livro.json` no Windows), com as provas de cada critério,
  quem as produziu, o commit, se valem e por que caíram. O que tem prova válida é citado
  (`basis` `proof`, `ref` = `E<n>`) ou coberto pela verificação oficial que passou no commit
  (`basis` `gate`); o resto é provado na entrada (`test` ou `run`). A aprovação dos testes (e a
  da homologação, quando os testes registraram no livro) precisa de um item válido por
  critério; senão o parecer volta para correção na sessão, com o motivo. Uma execução do
  desenvolvimento não vale para elas; o teste automatizado dele vale.
- **Quando uma prova cai:** quando o código do produto (qualquer arquivo fora dos padrões de
  teste) muda depois dela, quando o próprio arquivo de teste dela muda, quando a demanda é
  integrada a outro commit da branch de destino, quando o ambiente de teste muda ou quando o
  texto do critério muda. Teste novo não derruba prova. Um achado que devolve a demanda por um
  critério deixa as provas dele "contestadas", e a correção precisa de prova nova.
- **Volta à demanda:** o prompt de volta de um papel traz só o que mudou no livro desde a
  última entrada dele (as provas que caíram, com os arquivos, as novas que ele pode citar e os
  critérios sem prova).
- **Página da demanda:** "Livro de evidências", na aba "Pedido e proposta", por critério, cada
  prova com quem, commit, citações e estado.
- **PR/MR:** a tabela "Provas por critério (livro de evidências)".
- **Limite:** 300 provas e 1 MiB por demanda; ao passar, saem primeiro as mais antigas que já
  não valem.
- **Desligado:** as etapas trabalham como antes, sem seção, arquivo, exigência nem tabela. A
  demanda de teste (decisão 54) nunca usa o livro.
- **API:** `GET /demands/{id}` traz `evidence_book` (as provas: `id`, `criterion_id`,
  `criterion`, `kind`, `ref`, `test_file`, `artifacts`, `result`, `commit`, `target`, `stage`,
  `run_id`, `iteration`, `at`, `state` `valid`, `fallen` ou `contested`, `fallen_at`,
  `fallen_reason` `production`, `test_changed`, `target`, `environment`, `criterion` ou
  `commit`, `fallen_files`, `finding_id`, `uses`); cada execução que o livro julgou traz `book`
  (`created`, `cited`, `gates`, `fell`, `fell_by`, `contested`, `required`, `uncovered`); cada
  item de `evidence` pode trazer `criterion_id`, `basis`, `ref` e `test_file`. O histórico
  registra `evidence_book`. `PUT /settings` aceita `evidence_book` (`on` ou `off`); sem o campo,
  o valor salvo fica.

### Problema anterior à demanda tratado separadamente

Com a regra ligada (Recursos, "Problema anterior tratado separadamente"; decisão 95), um
problema anterior à demanda achado no desenvolvimento, nos testes ou na homologação não para a
demanda:

- **O agente:** declara o problema em `preexisting` com `criteria` (os critérios, pelo
  identificador, que ele impede de provar; vazio se nenhum) e `base_evidence` (o arquivo da pasta
  de saída com a reprodução sem a demanda) e não para por ele. Um parecer `blocked` só por isso
  volta na sessão para seguir.
- **O controlador:** confere a reprodução (arquivo da saída) e que o lugar citado em `where` não é
  um arquivo que a demanda alterou; nos testes e na homologação isso é defeito e o parecer volta
  pedindo o achado com base. Sem reprodução conferida, o problema fica como observação, sem card.
- **Card de acompanhamento:** para cada problema com reprodução conferida, uma demanda nova do
  mesmo produto, do tipo correção, em espera no Backlog ("Em espera, aberto pelo Praxis"),
  pedida por "Praxis", com a referência `<referência da origem>-A<n>`. Nenhum agente a assume até
  uma pessoa liberá-la; nada é escrito no provedor. Se já há um card aberto do produto com o
  mesmo problema (o mesmo texto, ou metade das palavras em comum num lugar com palavras em
  comum), ele é citado e ganha a origem. Dentro da mesma demanda, a etapa que declara de novo um
  problema já separado (citando `problem_id`, como P1, ou com o problema parecido, em qualquer
  lugar) só o confirma: nem problema nem card novos. As etapas recebem os cards abertos do
  produto em `input/acompanhamento.json` e citam em `open_card` a ref do que trata do mesmo
  problema: card aberto do mesmo produto é citado sem olhar semelhança; outra ref é ignorada, sem
  recusa (evento `follow_up_ref_ignored`). No máximo 5 cards por demanda e
  30 abertos por produto; acima disso, só o PR lista o problema.
- **Critério com ressalva:** o critério que o problema impede de provar, nos testes ou na
  homologação que aprovam, fica com ressalva no ciclo: o livro de evidências não o exige, a
  homologação não precisa prová-lo e o PR/MR vai em rascunho, como conferência humana. Declarado
  pelo desenvolvimento, fica pendente: os testes o conferem e, se o provam, a ressalva cai. Se
  nenhum critério pode ser provado, a demanda para por falta de acesso.
- **Verificação oficial que falha (decisão 96):** o controlador roda a verificação que falhou no
  commit de destino, sem a demanda (só ela e as de compilação antes dela; o resultado vale por 24
  horas e serve a outras demandas do produto no mesmo destino). O caso que falha lá com o mesmo
  nome e a mesma assinatura (o tipo e a mensagem da falha) é anterior à demanda: não a devolve nem
  gasta ciclo, ganha card de acompanhamento e entra no PR/MR. O caso que passa lá é defeito da
  demanda e volta ao desenvolvimento, que recebe só os casos dela. A verificação sem casos que
  falha inteira dos dois lados segue, com o PR/MR em rascunho dizendo que ela não mostrou nada
  sobre a demanda. A base não é repetida para confirmar, e cada rodada nova compara de novo. O que
  a etapa declara sobre uma verificação fica como observação, sem card e sem parada.
- **Página da demanda:** "Decisões tomadas sem uma pessoa" (decisões, problemas com o card e
  ressalvas) e, no card aberto pelo Praxis, "Card de acompanhamento" com as origens.
- **Quadro:** o card de acompanhamento tem a marca "Em espera, aberto pelo Praxis"; a demanda
  com decisões mostra quantas.
- **PR/MR:** "Decisões tomadas sem uma pessoa", logo depois da seção de conferência humana.
- **Desligado:** a parada de antes. A demanda de teste nunca usa a regra.
- **API:** `GET /demands/{id}` traz `autonomy` (`decisions`: `id`, `kind` `separate`,
  `separate_cited`, `separate_no_card`, `observation`, `reserve`, `reserve_pending`,
  `reserve_dropped`, `not_stopped` ou `finding_separate`, `stage`, `iteration`, `run_id`, `at`,
  `problem`, `criteria`, `follow_up`, `follow_up_ref`, `text`; `separate_confirmed` é a
  confirmação de um problema já separado; `problems`: `id`, os campos do problema (com
  `problem_id`), `stage`, `iteration`, `run_id`, `agent_id`, `at`, `verified`, `why`,
  `follow_up`, `follow_up_ref`, `cited`, `no_card`, `confirmations` (`stage`, `iteration`,
  `run_id`, `agent_id`, `at`, `base_evidence`, `criteria`, `cited`); `reservations`: `criterion`, `text`, `problem`, `stage`,
  `iteration`, `run_id`, `state` `accepted`, `pending` ou `dropped`, `at`, `reason`) e, no card
  aberto pelo Praxis, `follow_up` (`key`, `problem_key`, `origins` com `demand_id`, `ref`,
  `title`, `problem`, `text`, `stage`, `run_id`, `at`); cada execução julgada traz `autonomy`
  (`declared`, `verified`, `cards`, `cited`, `no_card`, `observations`, `reserved`, `pending`,
  `dropped`, `gate`, `not_stopped`, `findings`). Com a decisão 96: a decisão `whole_check`;
  `autonomy.whole` (`check`, `sha`, `target_sha`, `run_id`, `problem`, `follow_up_ref`,
  `iteration`); o problema com `gate` (`check`, `command`, `whole`, `cases` com `case_id`, `name`,
  `signature`, `failure_type`, `target_sha`, `base_run_id`); o card com `follow_up.gates`;
  `baselines` na demanda (`key`, `product_id`, `target_sha`, `tree`, `checks` com `name`,
  `command`, `passed`, `complete`, `granular`, `failed`, `truncated`, `reason`, `output_tail`,
  `artifacts`, `run_id`, `demand_id`, `duration_ms`, `at`); na execução, `baseline.rounds` (`trigger`, `sha`,
  `target_sha`, `key`, `executed`, `reused`, `duration_ms`, `covered`, `whole`, `not_covered`,
  `cases`, `unavailable`, `at`) e, em cada verificação, `baseline` (`result` `covered`, `whole`,
  `not_covered` ou `unavailable`, `detail`, `target_sha`, `key`, `base_run_id`,
  `base_demand_id`, `reused`, `observed_at`, `covered_cases`, e, na `whole`, `base_output_tail`
  e `base_artifacts`) e `baseline_applications` (`case_id`, `name`, `signature`, `failure_type`,
  `whole_check`, `problem`, `follow_up`, `follow_up_ref`). Na `input/verificacoes.json` dos testes
  e da homologação (e do desenvolvimento que volta deles), a verificação `whole` traz também
  `base_commit`, `base_run`, `base_output_tail` e `base_artifacts`, para a etapa comparar as duas
  saídas (nota de 20/12/2026 da decisão 96). O histórico registra `baseline`. `GET /board` traz `autonomy` (quantas decisões)
  e `follow_up` (a marca). Um achado tratado separadamente tem o estado `separated`. O
  histórico registra `self_decision`, `follow_up_opened` e `follow_up_cited`. `PUT /settings`
  aceita `preexisting_separate` (`on` ou `off`); sem o campo, o valor salvo fica.

### Teto de custo e arbitragem de achado

Decisões 97 e 98 (fase 4, parte 4b). Interruptores em Recursos: "Teto de custo por demanda"
(`cost_ceiling`) e "Arbitragem de achado" (`arbitration`), os dois ligados por padrão; a demanda
de teste e a manual nunca usam as regras.

- **Teto de custo:** depois da análise, o limite de ciclos do produto não para a demanda. Ela
  segue até 12 ciclos ou 24 horas de execução (no cadastro do produto, "Teto de ciclos por
  demanda", `cost_cycles`, de 3 a 30, e "Teto de horas de execução por demanda", `cost_hours`, de
  2 a 72; vazio é o padrão). As horas são o tempo de agente, de verificações oficiais (com as
  rodadas na base) e de recuperação de cada execução de etapa depois da análise, mais as
  arbitragens; fila, esperas e preparação (VM subindo, cópia) não contam. No teto, a demanda para
  com a causa custo ("Teto de custo atingido: …"), e a página mostra o gasto e uma linha por
  ciclo (quem devolveu e por quê). Só uma pessoa amplia, em "Ampliar o teto" (até 10 ciclos e 48
  horas por vez, com orientação), ou encerra; o coordenador nunca, em nenhum nível de confiança.
  Parada nas horas antes de uma etapa volta àquela etapa sem gastar ciclo. Na análise e na fila,
  antes da primeira medição, a demanda já mostra o teto com o gasto zerado.
- **Arbitragem:** na terceira devolução de testes ou homologação pelo mesmo critério, ou num
  impasse, uma conta com o papel coordenação que não agiu no achado (de outro harness, ou outra
  conta do mesmo) decide uma vez se o achado vale pelo critério, em até 10 minutos, só lendo o
  código. Vale: o desenvolvimento recebe o que falta. Não vale: o achado vira observação, fica em
  "Decisões tomadas sem uma pessoa" e não volta, nem com outro identificador (mesmo critério e
  título parecido). As etapas seguintes recebem "LEITURA DOS CRITÉRIOS (decidida por
  arbitragem)". Sem conta livre ou com falha do árbitro, a demanda segue contando ciclos, sem
  parar. Com a arbitragem ligada, o impasse não espera uma pessoa.
- **PR/MR:** "Arbitragens de achados (decididas sem uma pessoa)", uma linha por arbitragem.
- **API:** `GET /demands/{id}` traz `cost` (`cycle`, `hours`, `cycle_ceiling`, `hour_ceiling`,
  `at`, `reached` `cycles`, `hours` ou `both`, `cycle_lines`, `extended_by`, `stopped_at`,
  `resume` `development` ou `stage`, `stop_event_id`) e `arbitrations` (`id`, `trigger`
  `repeated` ou `impasse`, `finding_id`, `finding_title`, `criterion_id`, `criterion_text`,
  `returns`, `stage`, `iteration`, `run_id`, `finder_agent`, `finder_harness`, `arbiter_agent`,
  `arbiter_name`, `arbiter_harness`, `arbiter_run`, `choice`, `result` `upheld`, `overturned`,
  `failed` ou `no_account`, `reason`, `missing`, `evidence`, `why`, `duration_ms`, `at`,
  `finished_at`); a decisão sem pessoa `finding_arbitrated`; o achado rebaixado com `demoted`
  `arbitrated`; o parecer do árbitro em `report.arbitration` (`holds`, `criterion_id`, `reason`,
  `missing`, `evidence`). `POST /demands/{id}/cycles` aceita `hours` (só numa demanda parada no
  teto). O resultado das verificações do commit traz `covered` e `whole` (as que falharam e não
  devolveram a demanda). O histórico registra `arbitration`. `PUT /settings` aceita
  `cost_ceiling` e `arbitration` (`on` ou `off`); sem o campo, o valor salvo fica.

### Contrato da análise

Decisão 99 (fase 4, parte 4c). Interruptor em Recursos: "Contrato da análise (uma parada só na
análise)" (`analysis_contract`), ligado por padrão; a demanda de teste e a manual nunca o usam.

- **Na análise:** a análise faz todas as perguntas de uma vez (no máximo 8), cada uma com opções,
  o efeito de cada opção na entrega, a recomendada, o que ela assume e onde procurou a resposta.
  O contrato junta a elas a proposta da melhoria, a mudança de regra da correção, o problema
  anterior à demanda que impede provar um critério ou faz falhar uma verificação e o critério
  que a plataforma não verifica. A demanda para uma vez, "Responder o contrato da análise", com
  as recomendadas marcadas; o que espera fora da tela (pré-requisitos, demanda ligada) aparece
  nela. Sem nenhuma pergunta, segue sem parar. Com o problema anterior tratado separadamente
  ligado, o que não impede critério vira card de acompanhamento, sem pergunta.
- **Resposta:** uma pessoa responde tudo de uma vez, ou parte (o resto continua esperando). Nunca
  há prazo nem resposta automática. Cada resposta guarda quem, quando e se manteve a recomendada.
  As rotas de antes respondem a parte delas; devolver a proposta ou converter a correção
  recomeça a análise, que entrega outro contrato.
- **Depois da análise:** as respostas fazem parte do pedido ("CONTRATO DA ANÁLISE"). O critério
  não verificável que uma etapa descobre depois segue com ressalva (PR/MR em rascunho), salvo se
  nada pôde ser comprovado; a homologação não para pela regra já aceita. O desenvolvimento
  registra o que assumiu ("Assumido depois da análise"); a premissa que muda a entrega para a
  demanda com a causa escopo.
- **PR/MR:** "Premissas e respostas da análise", com cada resposta (quem, manteve ou trocou a
  recomendada, a premissa) e o que o desenvolvimento assumiu.
- **API:** `GET /demands/{id}` traz `contract` (`state` `pending`, `answered`, `returned` ou
  `converted`, `run_id`, `agent_id`, `created_at`, `answered_by`, `answered_at`, `waiting`,
  `questions` com `id`, `kind` `question`, `proposal`, `rule`, `preexisting` ou `unverifiable`,
  `question`, `options` com `id`, `text`, `effect` e `needs_text`, `recommended`, `assumes`,
  `searched`, `item`, `marked`, `answer`, `text`, `kept`, `by` e `at`) e `premises` (`id`,
  `premise`, `why`, `scope`, `stage`, `iteration`, `run_id`, `at`). O parecer traz `questions`
  (análise) e `premises` (desenvolvimento). O quadro dá a ação `answer_contract` e o motivo "A
  análise espera as respostas do contrato: n de m pergunta(s) sem resposta". O histórico registra
  `contract` e `contract_answered`; as decisões sem pessoa `unverifiable_reserved` e
  `rule_contract`. `PUT /settings` aceita `analysis_contract` (`on` ou `off`); sem o campo, o
  valor salvo fica.

### Falha do Praxis: nova tentativa automática

Decisão 100 (fase 4, parte 4d). Interruptor em Recursos: "Nova tentativa automática depois de
falha do Praxis" (`auto_retry`), ligado por padrão; a demanda de teste e a manual nunca o usam.

- **O que volta sozinho:** a etapa que terminou por uma falha de classe conhecida volta para a
  fila, do mesmo commit, sem ciclo: harness interrompido (container, rede ou provedor), container
  ou VM que não iniciou, VM travada ou perdida e verificação oficial interrompida pela
  infraestrutura, até 3 vezes por etapa e ciclo, depois de 2, 10 e 30 minutos; tempo da etapa ou
  de uma verificação esgotado, uma vez, na hora, continuando de onde parou. A espera não ocupa vaga
  nem VM. Cada tentativa é uma execução do orçamento e entra nas horas do teto de custo.
- **O que nunca volta sozinho:** publicação, orçamento esgotado, parecer recusado depois das
  correções, configuração do produto, credencial recusada ou conta sem uso (têm a espera própria),
  escopo, rota escolhida por uma pessoa e erro sem classe (para como antes e é contado).
- **Esgotadas:** a demanda para como "Falha do Praxis", com a classe, as tentativas, as esperas e
  o último erro, para quem administra (webhook da instalação e novidades de quem tem a permissão
  de configurações), com "Tentar de novo agora". Ambiente do produto (a cada 30 min) e container
  ou imagem (a cada 15 min) são conferidos sozinhos, e a demanda volta quando a causa passa.
- **Segundo tempo esgotado e limite de integrações:** custo, como antes; a parada do limite de
  integrações diz a branch, os arquivos do último conflito e o commit com que conflitou.
- **Painel:** o quadro mostra "Nova tentativa automática às HH:MM (k de n: classe)"; a demanda
  mostra a parada, a próxima tentativa e as linhas do que foi tentado; a tela Fluxo, a tabela
  "Falha do Praxis: tentativas automáticas".
- **PR/MR:** cada nova tentativa entra em "Decisões tomadas sem uma pessoa".
- **API:** `GET /demands/{id}` traz `recovery` (`pending` com `class`, `stage`, `iteration`,
  `attempt`, `of`, `at`, `until`; `tries`; `lines` com `class`, `stage`, `iteration`, `attempt`,
  `of`, `wait_minutes`, `error`, `at`, `since`, `result` `retried`, `resolved`, `exhausted` ou
  `cost`, `ended_at`; `stop` com `class`, `stage`, `iteration`, `attempts`, `waits`, `error`, `at`,
  `watch_minutes`, `next_check`, `probing`; `conflict` com `target`, `files`, `at`). O quadro dá
  `wait_kind: retry` com `wait` e `wait_until`. O histórico registra `auto_retry`,
  `auto_retry_resolved`, `auto_retry_resumed`, `auto_retry_unclassified` e `praxis_failure`; as
  decisões sem pessoa, `auto_retry`. `POST /demands/{id}/retry` encerra a parada e zera as
  tentativas da classe, ou roda na hora a tentativa que espera. `PUT /settings` aceita
  `auto_retry` (`on` ou `off`); sem o campo, o valor salvo fica.

### Ambiente por demanda

Decisões 101 e 102 (fase 5, partes 5a e 5b). Interruptor em Recursos: "Ambiente por demanda"
(`demand_environments`), ligado por padrão; vale só no produto Linux que cadastrou e ligou o
ambiente (`demand_environment` com `enabled`). Sem cadastro ou desligado, tudo como antes.

- **O que é:** um serviço de dados só da demanda (um servidor de banco, por exemplo), num
  container criado de uma cópia da pasta de referência do produto. O que uma demanda grava,
  apaga ou trava nele não aparece para outra.
- **Referência:** a pasta `ambientes/referencias/<slug do produto>` na pasta de dados do Praxis
  (`PRAXIS_HOST_DATA_DIR` no servidor), mantida por quem administra. Cada item de `mounts` aponta
  um caminho dentro dela: `copy` é copiado para cada demanda (pasta ou arquivo, com o mesmo dono e
  as mesmas permissões, porque o serviço roda com o usuário da própria imagem) e `shared` é
  montado somente leitura direto da referência (bibliotecas, configuração que não muda).
- **Cadastro** (Produtos, "Ambiente por demanda", em JSON): `enabled`, `image`, `command`
  (opcional: substitui o ponto de entrada da imagem), `port`, `mounts` (`from`, `to`, `mode`),
  `ready_command` (opcional: roda dentro do serviço até terminar bem), `ready_seconds` (padrão
  60), `variables` (as variáveis das etapas; `{host}` e `{porta}` viram o endereço e a porta do
  serviço), `memory_mb` (2048), `cpus` (2), `stop_seconds` (padrão 20, até 300: quanto a parada
  espera o serviço terminar sozinho depois do sinal de parada antes de encerrá-lo à força), `init`
  (o init do Docker como primeiro processo, que repassa o sinal de parada; sem o campo, ligado só
  quando `command` substitui o ponto de entrada da imagem) e `restore_before_checks` (restaurar o
  ambiente da referência antes de cada rodada das verificações oficiais; desligado). As variáveis do serviço (senhas de administrador do
  banco, por exemplo) ficam nas linhas de baixo: os valores vão para o cofre, nunca são exibidos e
  só o serviço as recebe.
- **O que a etapa recebe:** `PRAXIS_AMBIENTE=1`, `PRAXIS_AMBIENTE_HOST`, `PRAXIS_AMBIENTE_PORTA` e
  as `variables`; uma delas com o nome de uma variável do ambiente de teste a substitui. A etapa e
  as verificações oficiais alcançam o serviço por uma rede só da demanda, pelo endereço ou pelo
  nome `ambiente`. O prompt diz em duas frases que o ambiente é só da demanda. Depois que os dados
  voltaram à referência (restauração pelo reparo, por uma pessoa ou antes das verificações, ou
  recriação), ele diz também quando e por quem, e que o que tinha sido gravado antes não existe
  mais e deve ser refeito se a etapa precisar; com `restore_before_checks`, diz que o ambiente volta
  à referência antes de cada rodada das verificações oficiais.
- **Quando:** criado na primeira etapa da demanda, desde a análise (uma cópia de cada vez na
  instalação); mantido entre etapas e ciclos, com o mesmo endereço; parado, com os dados, quando a
  demanda sai da fila (pausa, parada, PR/MR, cancelamento); removido 72 horas depois do fim da
  demanda ou depois de 3 dias parado fora da fila (Recursos: "Ambiente de demanda encerrada
  removido após (horas)" e "Ambiente de demanda parada removido após (dias)"). A demanda que volta
  recebe um novo, da referência, e o histórico diz que os dados anteriores se perderam.
- **Disco:** teto de 120 GB para todos os ambientes ("Teto de disco dos ambientes (GB)"). A demanda
  cuja cópia passaria do teto espera na fila sem conta sorteada ("Aguardando disco para o ambiente
  da demanda") enquanto os ambientes de demandas encerradas, e depois os parados há mais tempo,
  são removidos; nunca o de uma demanda na fila ou em execução.
- **Referência ausente ou incompleta:** a demanda para como "Falha do Praxis: ambiente da demanda
  sem configuração completa", para quem administra, dizendo o que falta; não volta sozinha. Quem
  administra completa a referência e usa "Tentar de novo agora". Um serviço que não fica pronto no
  tempo é tratado como ambiente fora do ar (esperas da decisão 86).
- **Rodada na base (decisão 96):** roda num ambiente temporário criado da referência, removido no
  fim.
- **Reinício do controlador:** os ambientes continuam de pé, com os dados; a próxima etapa os usa.
- **Reiniciar e restaurar** (decisão 102): reiniciar para o serviço (no prazo de `stop_seconds`,
  à força depois dele) e o sobe de novo com os dados. Restaurar troca os dados por uma cópia nova da
  referência como ela está agora, no mesmo endereço e sub-rede: o que a demanda gravou se perde. A
  cópia nova é feita ao lado dos dados (o teto de disco conta as duas; sem folga, não restaura); a
  restauração cancelada durante a cópia deixa os dados como estavam. Uma troca interrompida por
  uma queda do controlador é desfeita pela varredura (os dados voltam) ou, se já tinha terminado,
  só perde a cópia antiga; a restauração seguinte não depende da varredura. O encerramento do
  controlador interrompe a operação pedida por uma pessoa, e o histórico diz o que ficou.
- **Reparo pelo controlador, antes do agente:** quando o serviço de um ambiente que a demanda já
  tinha não fica pronto, ou a conferência do ambiente do produto falha, o controlador reinicia o
  serviço e, se não bastar, restaura da referência; só então vêm as esperas do ambiente e a falha
  do Praxis. Uma vez por etapa e ciclo; vira "decisão tomada sem uma pessoa" no PR/MR e no painel.
  Depois de um reparo pela conferência, a etapa recomeça na hora. A conferência refeita pelo
  controlador roda numa cópia do código da demanda, com o ambiente de teste da etapa e na rede da
  demanda. Se o controlador não consegue rodá-la (cópia do código, container), a escada para depois
  do reinício, sem restaurar, os dados ficam, e a etapa segue para as esperas do ambiente. **Atenção:** a escada dispara
  com qualquer falha da conferência do ambiente do produto, tenha ou não a ver com o serviço da
  demanda; se a causa for outra (pasta do sistema, licença, rede), o reinício não resolve e a
  restauração apaga o que a demanda gravou, também sem resolver. Num produto com ambiente por
  demanda, a conferência do ambiente deve testar o serviço da demanda, pelas variáveis
  (`PRAXIS_AMBIENTE_HOST`, `PRAXIS_AMBIENTE_PORTA` ou as do cadastro), porque é ela que decide o
  reparo.
- **Parada forçada:** quando o serviço não termina no prazo e é encerrado à força (código 137), o
  evento diz isso e o que fazer (aumentar `stop_seconds` ou ligar `init`); a lista mostra "última
  parada forçada". Num banco de dados, parada forçada é recuperação na subida seguinte.
- **Referência nova:** quando a referência muda, o ambiente de uma demanda continua com a cópia que
  tinha (as verificações e as evidências continuam valendo para ela) e o histórico diz uma vez que
  há uma referência nova; a lista mostra "referência nova". Restaurar (pela pessoa, pelo reparo ou
  antes das verificações) aplica a nova, e as verificações do commit rodam de novo. Restaurar da
  mesma revisão não as derruba.
- **Recursos e página da demanda:** a lista dos ambientes (demanda, estado, endereço, disco,
  criação, último uso), o disco contra o teto, as demandas que esperam disco e os botões
  Reiniciar (só com o serviço ligado), Restaurar e Remover, para quem conduz demandas, nunca com a
  etapa da demanda rodando. O pedido volta na hora e a operação roda em segundo plano; o estado
  mostra "Reiniciando…" ou "Restaurando da referência…" e o histórico diz como terminou e quem
  pediu. A página da demanda mostra o ambiente (estado, endereço, revisão) com os mesmos botões.
  No histórico da demanda, o filtro "Decisões e falhas" mostra o reparo do controlador, as
  restaurações, os reinícios e as remoções (os pedidos de uma pessoa como ação humana, o reparo que
  não resolveu como falha); a criação, o início e a parada ficam em "Tudo".
- **API:** `GET /environments` (lista, com `repair` `restarting` ou `restoring`, `reference` quando
  há referência nova e `last_stop` com `forced`, `oom`, `exit`, `seconds`, `ms`; `used_bytes`,
  `max_bytes`, `waiting`), `POST /demands/{id}/environment/remove` (`demands.operate`; 409 com a
  etapa rodando), `POST /demands/{id}/environment/restart` e `.../restore` (`demands.operate`; 202
  com a lista; 409 com a etapa rodando, sem ambiente, já em reparo, parado no reinício, sem disco
  ou com a referência incompleta na restauração), `demand_env` e `demand_env_repair` em `GET
  /demands/{id}`, `environment` em cada execução (`action` `created`, `recreated`, `started` ou
  `kept`, `ms`, `copy_ms`, `bytes`, `generation`, `revision`, `base_ms`, `repair` com os passos do
  reparo, `repaired`, `checks_restores`), `environments` em `GET /metrics/flow` (com `repairs`,
  `repairs_resolved`, `restarts` e `restores` por `repair`, `person` e `checks`, `stops`, toda parada
  do serviço, inclusive dentro de reinícios e restaurações, e `forced_stops`, as que dela foram
  forçadas) e o quadro com `wait_kind: environment_disk`. No produto: `demand_environment` e, só de escrita,
  `demand_environment_values` (nome → valor) e `demand_environment_remove`; sem o campo, o
  cadastro salvo fica. Eventos `environment_created`, `environment_recreated`,
  `environment_started`, `environment_stopped`, `environment_removed`,
  `environment_disk_wait`, `environment_base`, `environment_restarted`, `environment_restored`,
  `environment_repair` e `environment_reference_changed`.
- **Rede:** cada ambiente usa um `/28` de `PRAXIS_ENV_SUBNETS` (variável do controlador, padrão
  `10.231.0.0/16`, 4096 ambientes); escolha uma faixa que não colida com a rede, a VPN ou a nuvem
  da empresa. A rede do ambiente não tem saída.

### Proposta visual

Só quando pedida na criação da melhoria (ou numa devolução), porque consome tokens.

- **Fidelidade total.** A tela mostrada é a tela real do produto, nunca um esboço. A análise
  continua sem poder alterar o workspace: monta o protótipo numa cópia de rascunho fora
  dele, só o suficiente para a tela existir. Em produto Linux/web, sobe a aplicação da cópia
  e captura no Chromium da imagem pelo Playwright (`navegar`). Em produto Windows, monta o
  formulário na cópia, compila na VM e captura com o `robo`. O "antes" vem de uma cópia
  intacta. A cópia de rascunho nunca entra na entrega. Sem como mostrar a tela real, o
  parecer é blocked com o impedimento.
- **Entrega.** Imagens PNG ou JPG em `proposta-visual/` da saída da etapa (/out ou
  C:\w\out) e o manifesto `telas.json`:
  `{"screens":[{"title","description","before","after","marks":[{"n","text","x","y"}]}]}`.
  `before` é opcional (tela nova), `after` é obrigatório. Cada marcação aponta pelo número
  `n` o item de impactos que mostra; `x` e `y` são a posição na imagem "depois", em
  porcentagem a partir do canto superior esquerdo (sem eles, a marcação é só texto).
- **Validação pelo controlador** ao fim da etapa: manifesto legível, de 1 a 5 telas, só PNG
  ou JPG verdadeiros (pelos bytes iniciais, com a extensão do tipo), até 5 MB por imagem e
  30 MB no total, caminhos dentro da pasta, sem ".." e sem link, marcações com número de
  impacto válido e posição entre 0 e 100. Proposta visual pedida e não entregue de forma
  válida num parecer aprovado: a etapa é recusada com o motivo.
- **Versões.** Cada análise que entregou proposta é uma versão (v1, v2...). As telas
  validadas ficam no registro da execução (`screens`) e os arquivos ficam nos artefatos dela,
  sem cópia. Na página da demanda (aba Pedido e proposta), o bloco Proposta alterna entre as versões (a mais recente é a padrão)
  e mostra cada tela com nome, o que muda, "Antes" e "Depois" lado a lado e as marcações
  numeradas; um clique amplia, com as marcações sobre a imagem.
- **Depois de aprovada,** as telas vão com a proposta para o desenvolvimento, os testes e a
  homologação, em `input/proposta-visual` (com o manifesto). A homologação abre cada tela
  no produto entregue, captura a tela final em `homologacao-visual/` da saída (aparece em
  "Imagens da execução") e compara com a aprovada. Diferença material é defeito
  (changes_requested), salvo o que o pedido ou a proposta justificarem. O parecer aprovado
  precisa citar, no artifact de uma evidência por tela, uma captura PNG ou JPG verdadeira
  dessa pasta; sem isso é recusado.
- **Prints na devolução.** "Devolver" aceita, além do texto, até 6 imagens (PNG, JPG, WebP
  ou GIF verdadeiros, até 5 MB cada e 20 MB no total), coladas com Ctrl+V, arrastadas ou
  escolhidas, com miniatura e remoção antes de enviar. Ficam em
  `data/attachments/ID-DA-DEMANDA/devolucoes/ID-DA-DEVOLUÇÃO`, fora do banco; a devolução
  guarda nome e tamanho. O analista as recebe em `input/devolucoes/N` (N é o número da
  devolução), listadas no prompt com a orientação de abrir cada uma. No histórico de
  devoluções, as miniaturas ampliam. A caixa "Pedir proposta visual na próxima rodada"
  liga a proposta visual de uma melhoria que não a tinha.

### Regra de negócio nas correções

Correção restaura um comportamento anômalo sem mudar regra de negócio e segue sem
validação humana. Mudar regra de negócio sem validação humana nunca é aceito. O merge do
PR/MR continua sempre humano; o bloqueio existe para a decisão acontecer antes, com o
impacto à vista, e não como aceite apressado no fim.

Uma análise que responde "bloqueado" justamente porque a correção muda (ou pode mudar) uma
regra de negócio também para no bloqueio de regra, para decisão humana; ela não conta como
falha da demanda.

- **Onde se identifica:** só na análise e na homologação. O parecer traz `business_rule`:
  `changes` ("no", "yes" ou "uncertain"), `current_rule` (a regra hoje), `source` (de onde
  ela vem, fora do pedido: documento, teste, orientação do repositório, comportamento
  coerente em outras rotinas; o pedido sozinho não prova a regra, e quando só ele a afirma
  a resposta é "yes" ou "uncertain") e
  `change` (o que muda, ou por que não muda). Na análise e na homologação aprovadas de uma
  correção, a declaração é obrigatória; no desenvolvimento é opcional (a bandeira) e nunca
  bloqueia.
- **Critério:** correção faz o código cumprir a regra que já existe; mudança de regra
  altera o resultado esperado para entradas válidas, validações, valores padrão,
  permissões, fórmulas, fluxos ou mensagens que expressam política. O critério de cada
  produto fica em `.praxis/instrucoes.md`; o prompt manda usá-lo quando existir.
  Na dúvida, "uncertain".
- **Bloqueio:** "yes" ou "uncertain" num parecer aprovado deixa a demanda em
  `rule_blocked`, na etapa que bloqueou (Análise ou Homologação), em **Sua vez**, com a
  situação **Bloqueada: muda regra de negócio**. Nenhum agente a pega; pausar e retomar não
  se aplicam.
- **Decisão humana:** **Aceitar proposta** segue como correção: da análise para o
  desenvolvimento; da homologação para a publicação do mesmo commit homologado. O aceite
  (quem, quando, a declaração e o texto opcional) vai para as próximas etapas e para o
  PR/MR. **Converter em melhoria** muda o tipo e devolve a demanda à análise, que escreve
  a proposta da melhoria a partir do parecer anterior, da declaração que bloqueou e do
  texto de quem converteu; depois, vale a aprovação da proposta. Bloqueada na homologação,
  quem converte escolhe **manter as alterações** (a análise recebe também o diff; o texto
  diz o que fica) ou **recomeçar do zero** (a branch da demanda volta ao commit de origem,
  com ciclo e achados zerados). **Cancelar** continua disponível.
- **PR/MR:** o texto de uma correção leva as declarações da análise e da homologação do
  commit publicado, a bandeira do desenvolvimento e as decisões humanas.

Reprovação funcional devolve achados ao desenvolvimento e invalida os aceites anteriores.
Timeout e falha de infraestrutura das verificações deixam a demanda parada em testes,
com motivo estruturado e evidências, sem gastar ciclo funcional. Uma falha do comando do
produto não é classificada como infraestrutura apenas por ter terminado com erro.

**As etapas trabalham como um time.** Desenvolvimento, testes e homologação recebem no
prompt o HISTÓRICO DA DEMANDA: de cada etapa anterior, em cada ciclo, o parecer, o resumo,
os achados, os testes executados com o resultado, os critérios conferidos e o resultado
das verificações, além das orientações que humanos deram ao devolver a demanda. O
histórico informa e não decide: cada etapa responde pelo próprio parecer. Em retrabalho, o
desenvolvedor trata só as correções pedidas, os testes cobrem o que mudou desde o último
commit testado e seus efeitos, e a homologação amplia a avaliação da rotina sem refazer
automaticamente o que já foi conferido no mesmo commit e contexto. Base, material ou
ambiente diferentes exigem nova conferência das evidências afetadas. O
histórico cabe em 28 KB; passando disso, as entradas mais antigas saem.

**Achados classificados.** Testes e homologação marcam cada achado como [DEFEITO] (o que
a demanda introduziu ou deixou de cumprir), [PREEXISTENTE] (já existia, fora do pedido) ou
[OBSERVAÇÃO]. Só [DEFEITO] devolve a demanda por reprovação funcional. Problema anterior
sem impacto material fica registrado e pode seguir para outra demanda. Se a avaliação
mais ampla na homologação encontra problema material comprovadamente anterior e fora do
pedido, o agente declara `preexisting` com parecer `blocked`, reprodução e impacto,
mesmo sem uma verificação obrigatória associada (`checks: []`). Uma pessoa pode ignorar
esse problema nesta demanda ou mandar corrigi-lo: ignorar retoma a homologação, sem
aprovar o candidato; resolver acrescenta a correção ao pedido e volta ao desenvolvimento.
A decisão e as evidências permanecem registradas. Um problema causado pela mudança,
mesmo em outra rotina, continua sendo defeito da demanda.

Essa divisão orienta o trabalho dos agentes. Não muda a ordem nem reduz os gates do
produto: eles continuam obrigatórios conforme o cadastro e os padrões `paths`. Uma
falha de gate exige o tratamento e a decisão exatos descritos adiante; nem o parecer nem
uma marca de preexistência dispensam a verificação inteira por conta própria.

**Acompanhamento dos achados.** O parecer novo também pede `finding_details`: identificador
estável, critério, reprodução, classificação, estado, motivo da descoberta e evidência. O
controlador mantém o histórico consolidado da demanda; omitir um achado não o resolve.
O desenvolvimento informa `corrected`, nunca `confirmed`. Testes e homologação confirmam
com o valor exato do `command` de um teste aprovado em `tests`, ou do `artifact` declarado
em `evidence` e realmente coletado. Nome do teste, descrição e justificativa em texto
livre não substituem essa referência. A confirmação acompanha a execução e o commit
verificados e não vale para outra etapa ou candidato. Uma entrega recusada não promove o
estado do achado. Justificativa em texto não dispensa um defeito conhecido, e decisão
pendente continua bloqueando. Pareceres antigos sem esse campo continuam legíveis; seus
textos não são convertidos automaticamente em decisões estruturadas.

Quando a resolução usa um artefato, a coleta exige um arquivo real dentro da saída da
execução. Referência ausente, externa, com link ou ao próprio parecer não comprova a
resolução. O arquivo existir não demonstra que seu conteúdo prova o resultado: a etapa
independente ainda precisa inspecionar a evidência e responder por sua conclusão.

**Orçamentos separados.** O ciclo funcional continua em `iteration`. A demanda ganha,
no primeiro uso, limites próprios de 100 execuções, três interrupções operacionais por
causa e três rodadas de integração com o destino. A causa operacional distingue etapa,
motivo, verificação e limite de tempo; os contadores e reservas são persistidos para
resistir a reinícios. Espera por recurso do runner não gasta execução. Retomar ou conceder
mais ciclos funcionais não repõe esses orçamentos. No esgotamento, uma orientação humana
explícita concede uma tentativa adicional, preservando o histórico; o coordenador não
consegue concedê-la por texto. Aplicar limites libera a causa de timeout somente quando
o limite daquela causa mudou; não repõe o teto total. O painel mostra as contagens.

**Tempo por fase.** Preparação/transferência, agente, verificações e coleta têm medição
no relógio do controlador. O teto global é quatro vezes o limite de etapa mais duas vezes
a soma dos limites das verificações (600 s quando um gate não declara limite); a reserva
dobrada contempla a repetição já permitida por travamento de VM. Cada fase e cada gate
também mantém seu próprio prazo. A janela rígida do processo na VM ainda inclui o preparo
interno da guest; marcadores ajudam a medir, mas não podem ampliá-la. A execução mostra
os tempos, o teto global e se a medição terminou interrompida. Durante o desenvolvimento,
o agente executa testes focados suficientes para validar suas alterações e integração;
o controlador continua executando as verificações oficiais sobre a entrega.

**Impasse entre etapas.** Quando o testador ou o homologador vê no histórico que o que vai
pedir já foi pedido, implementado e depois recusado por outra etapa, ou que contraria
outra etapa, ele pede correções preenchendo o campo `impasse` do parecer com as duas
posições. A demanda para sem gastar ciclo, com o aviso de "Limite de ciclos ou impasse
entre etapas". Um humano decide o impasse ("Decidir o impasse" na página da demanda, ou
"Decidir" em Sua vez): escreve a orientação (obrigatória) e a demanda volta ao
desenvolvimento. A orientação vai para todas as etapas seguintes.

**Registro de andamento.** Cada etapa tem uma pasta de notas fora da máquina descartável
(`PRAXIS_PROGRESS`: `/progress` no container, `\\host.lan\Data\progress` na VM Windows;
no servidor, `progress/<demanda>/<etapa>-<ciclo>` na pasta de dados; desenvolvimento
acrescenta o SHA do candidato ao nome). O agente anota o que analisou e executou em
`andamento.md`, até 1 MiB. As notas são dados não confiáveis: a sessão seguinte precisa
conferir o estado real, sem tratar o texto como instrução ou aprovação. O controlador
mascara segredos e descarta arquivos de trabalho brutos antes de reutilizar a pasta.
O usuário 1000 do container consegue escrever nela sem que a preparação siga links.

**Checkpoint de desenvolvimento.** Em bloqueio comum, parecer inválido ou interrupção
recuperável, o controlador tenta guardar as alterações como rascunho privado, separado
de `/progress` e de qualquer montagem gravável pelo harness. Uma base Git privada,
copiada sem hardlinks antes da execução, evita confiar no `.git` devolvido pelo agente.
Manifesto e patch ficam em `checkpoints/<demanda>/<id>`: demanda, etapa, ciclo, candidato
real, árvore base e hash SHA-256 vinculam o conteúdo. A próxima sessão de desenvolvimento
só restaura se tudo conferir, em workspace descartável. Não altera a worktree canônica,
`TestedSHA`, `ReviewedSHA` ou o parecer. Código recuperado precisa de nova validação.

O agente pode salvar `parcial.patch` durante a execução, mas nunca reaplicá-lo por conta
própria. Se a VM não devolver um workspace válido, o controlador pode validar o patch
daquela execução contra a base privada. Um rascunho antigo sem proveniência não é aceito.
Se a coleta falhar, o último checkpoint válido continua guardado. Após queda abrupta do
controlador, só esse artefato já validado pode ser recuperado; trabalho posterior pode
ter sido perdido. O card e a execução mostram o resultado e se a base/ciclo ficou obsoleta.

Checkpoint aceita até 20 MiB de patch e de arquivos finais alterados, com até 1.000 arquivos.
Valida caminhos, links, conteúdo binário, nomes decodificados e segredos antes da restauração.
A soma da expansão dos literais binários também é limitada; delta binário comprimido é
recusado apenas no checkpoint, sem mudar a entrega normal. A recuperação após falha usa
uma única janela de até 45 s, compartilhada entre devolução da VM e captura; não renova
orçamento, não troca o erro original e aparece como tempo de recuperação separado. Entregas
normais mantêm os prazos configurados. A transferência VM tem ainda limites de 1 GiB por
arquivo, 4 GiB agregados, 200.000 entradas e 32 MiB para a lista de alterações.
Uma recusa nomeia a entrada e a regra que ela quebrou. O script da VM não devolve um pack
do Git (`.git/objects/pack/pack-*`) que só mudou de data: o Git renova a data do pack ao
regravar um objeto que ele já tem, como faz o comando de salvar o andamento, e o pack de um
snapshot é o produto inteiro num arquivo.
Os limites de tamanho contam só o que é novo ou mudou: um arquivo que o controlador já tem
com o mesmo tamanho e a mesma data (para um pack do Git, o mesmo nome e tamanho) não é
gravado de novo nem contado, tanto na entrega parcial quanto na entrega completa em tar.

Os fluxos existentes de problema preexistente e critério não verificável continuam
preservando a entrega canônica validada antes da decisão humana, sem aprovação automática.
Eles não são o checkpoint privado do bloqueio comum. A base Git temporária é removida ao
terminar e na recuperação após reinício; sua criação acrescenta custo de cópia ao preparo.

**Preparo recuperável e proveniência.** Antes de criar a worktree, o controlador grava em
`preparations/<demanda>.json` o repositório, as referências e as fontes congeladas. Só
publica o estado preparado depois de conferir caminho, repositório, branch, commits e
índice/arquivos. Uma preparação já concluída não faz novo fetch para ser reutilizada.
Uma criação interrompida pode completar os arquivos faltantes se os existentes e o índice
corresponderem ao commit congelado; conteúdo adicional ou alterado fica preservado para
conferência. Essa inspeção detalhada não roda no preparo normal bem-sucedido.

O registro privado também acompanha as transições Git do controlador. Após reinício,
um commit gravado nesse registro antes da atualização do banco pode ser recuperado; um
HEAD inesperado não é adotado. Recuperar candidato invalida os carimbos de teste e
homologação. Demandas antigas com preparo parcial podem ser recuperadas após verificar
propriedade e referências, sem inventar sua origem histórica.

O painel, o dossiê, os contextos das etapas e o PR distinguem arquivos tocados pelos
commits registrados da demanda, alterações recebidas nas integrações do destino e a
diferença integral proposta pelo PR. Conteúdo herdado da origem fica destacado. Essas
listas podem se sobrepor: modificar um arquivo não torna todo o seu conteúdo autoria da
demanda. O diff sintético recebido pelas etapas usa a base da diferença final; a confiança
na configuração `.praxis` de testes e homologação continua vinculada ao destino.

Quando há conteúdo externo ou de autoria não comprovada na entrega, a publicação espera
uma confirmação de quem tem `demands.decide`, com justificativa e os commits exatos.
O botão mostra o diff disponível no dossiê, avisando quando a visualização de 512 KiB
está truncada. O aceite é idempotente e vale apenas para aquele escopo, candidato e
destino; não altera branches nem autoriza permanentemente uma estratégia. Histórico
antigo sem metadados, sozinho, não bloqueia quando os commits efetivamente entregues são
comprovados. O coordenador, uma orientação textual ou uma retomada não substituem o
aceite. A saída manual sem PR e as demandas do tipo teste mantêm seus fluxos próprios.

**Reuso de verificações.** Desligado por padrão, é uma declaração administrativa no
cadastro do produto: a rodada inteira é determinística, todas as dependências/fixtures
estão no Git ou na imagem e os gates podem executar sem rede. Exige uma versão pública
do ambiente, nunca um segredo. A configuração fica congelada na demanda; desligar no
cadastro atual ou mudar essa versão impede novos reusos nas demandas antigas, sem
transplantar comandos ou verificações para elas.

A capacidade inicial é Linux, somente rodadas inteiras de compilação e testes unitários,
sem caminhos condicionais, dispensas, ambiente de teste do cofre, recursos compartilhados
ou fontes externas de compilação. Essas condições são conferidas também no ambiente
efetivamente carregado. Relógio, serviços externos ou dados mutáveis impedem declarar
determinismo. Produtos sem identidade suficiente seguem executando normalmente, com o
motivo no resultado. O conjunto de gates obrigatórios permanece o mesmo.

O controlador identifica e fixa a imagem pelo ID SHA-256 real e desliga a rede dos gates
elegíveis. A identidade inclui demanda/produto, candidato e árvore, base/destino, branches,
comandos na ordem e configurações, versão do ambiente, imagem, daemon e características
do Docker, ferramentas da plataforma e contrato de execução. `GateReuseContract` deve
mudar quando execução, snapshot, coleta ou mascaramento alterarem a validade de resultados
anteriores. Tags mutáveis e identificação incompleta não bastam para reutilizar aprovação.

Só uma rodada integral aprovada, concluída e conferida pode ser origem. O parecer do
testador continua novo e a homologação mantém sua identidade independente. No hit, todos
os gates são reaproveitados juntos: nenhum gate posterior depende de uma saída de build
que foi pulada. Workspaces e binários de build não são copiados do resultado antigo.

O registro guarda hashes e referências à execução original. São até 256 registros na
instalação, um por demanda, com manifesto de até 1 MiB e validade de sete dias, sem renovar
essa validade ao reutilizar. Evidências reutilizáveis são textos UTF-8 mascarados: até 500
arquivos, 8 MiB por arquivo e 32 MiB no total. Binários e resultados fora desse contrato
continuam como evidência normal da execução, mas impedem o cache. Falta, alteração ou
falha de coleta/mascaramento exige execução nova; a cópia é publicada inteira para não
deixar evidências parciais no caminho de uma rodada real.

Uma tentativa posterior real ou interrompida impede reaproveitar o sucesso antigo,
mesmo se a exclusão do registro de cache falhar. Apenas hits completos e aprovados são
ignorados nessa comparação. O painel, a API e o PR mostram se cada verificação executou
ou foi reutilizada, com execução, commit, data e duração originais. O tempo original não
é contabilizado como uma nova execução. Pareceres, decisões humanas e carimbos de outro
candidato nunca são reaproveitados por esse mecanismo.

**Resultados por caso.** `navegar` e `robo` entregam `casos.json` nas evidências, com o
contrato versionado `praxis-cases-v1`. O controlador valida o relatório após a coleta e
atribui os identificadores: produto, verificação, adaptador, arquivo, projeto, suíte,
nome e variante do caso. O identificador não vem do parecer de um agente. Cada caso
registra passou, falhou ou não executado, suas tentativas, duração, medição completa ou
interrompida, falha esperada, instabilidade e referências de evidências coletadas.

Uma execução parcial não transforma os casos restantes em reprovados. Falha no preparo
da suíte também não comprova que seus corpos foram executados. Relatório ausente fica
indeterminado para comparação automática; ferramentas genéricas continuam usando o
resultado do comando. Relatório presente e inválido, contraditório ou incompleto não
aprova um gate. Um caso reprovado impede aprovação mesmo com código de saída zero; JSON
de aprovação também não supera erro do comando oficial.

Quando o controlador recusa o relatório, o resultado diz qual regra recusou, por exemplo
"relatório por caso recusado: caso 3: o nome do caso contém um valor que a plataforma
mascara". A frase é do controlador e traz, no máximo, a posição do caso e da tentativa no
relatório; nunca repete texto dele. Ela aparece nos resultados por caso da verificação, na
mensagem da falha e no evento da parada. A recusa é operacional: não devolve a demanda ao
desenvolvimento, não pode ser dispensada e conta no limite de interrupções. O painel a
mostra como "resultado não aceito pelo controlador", e não como ambiente indisponível: o
comando da verificação terminou, e o resultado dele continua na saída. O `casos.json`
recusado é apagado das evidências.

O texto dos casos é mascarado com as credenciais e com os valores do ambiente de teste de
mais de 4 caracteres, a mesma regra do restante das evidências. Um arquivo, suíte, projeto,
nome, variante ou caminho de evidência que contenha um desses valores é recusado, em vez de
mascarado, porque dois casos poderiam ficar com a mesma identidade.

Assinaturas derivam do tipo e mensagem mascarada da falha, preservando valores de
asserções. A configuração, seleção, inventário e versão da ferramenta acompanham a
observação. Revisão da fonte do teste é conferida contra o blob do commit canônico,
nunca contra arquivo que o gate possa ter modificado. Fonte indisponível, contexto
alterado, instabilidade ou dado mascarado relevante impedem comparação automática.
Compatibilidade do relatório, sozinha, não comprova equivalência do ambiente nem
autoriza dispensar a falha.

Limites do relatório: 4 MiB, 10.000 casos, 100 tentativas por caso e 64 níveis de JSON.
Campos desconhecidos, chaves ou identidades duplicadas, caminhos inválidos, links e
evidências inexistentes são recusados. Para conferir revisões, o controlador lê até
8 MiB por fonte, 32 MiB e 256 arquivos no total; exceder esse orçamento impede comparação.
O controlador grava `casos-normalizados.json`, com os identificadores calculados, como
artefato autenticado. Resumos de problemas e feedback podem conter uma amostra, sempre
identificada como tal e com totais globais; amostra não serve para comparação automática.
Painel e PR mostram totais, limitações e acesso às evidências. A prova no destino guarda
suas observações separadas das rodadas
que aprovam o candidato. O contrato de reuso de gates foi versionado novamente para
não aceitar cache produzido antes dessas validações.

**Skills do repositório.** Além das skills de `.praxis/skills`, o prompt manda todo
agente, em qualquer harness, listar `.claude/skills` (ou `.agents/skills`) do workspace,
ler o `SKILL.md` da que corresponder à tarefa e seguir o roteiro; passos que pedem
confirmação humana não se aplicam. O prompt também diz que a base de dados indicada no
pedido vale para todas as etapas e que critério que depende do banco só é comprovado com
execução real.
Limite de ciclos e timeout são configurados por produto. Se a branch destino avançar,
ou se o destino congelado ainda não estiver integrado no candidato,
a publicação integra a atualização e a demanda volta ao desenvolvimento, usando o
orçamento próprio de integração e sem consumir ciclo funcional, para
revalidar. Com conflito, o controlador grava o merge com os marcadores de conflito
(`<<<<<<<`, `=======`, `>>>>>>>`) e o desenvolvimento recebe a lista dos arquivos para
resolvê-los (evento "Conflito com a branch de destino"). Testes, homologação e publicação
não rodam enquanto a entrega acrescentar marcadores em relação à branch de destino: a
demanda volta ao desenvolvimento com os arquivos. A mensagem de uma falha do Git traz o
que ele escreveu no stderr ou, sem stderr, o fim da saída (as linhas `CONFLICT` do merge).
Conflito Git, credencial ausente ou teste que não pode ser executado ficam explícitos;
não equivalem a aprovação. Num parecer aprovado de desenvolvimento, testes ou homologação,
o campo `tests` só lista comandos que passaram: um item failed ou not_run recusa o parecer
inteiro (a entrega da etapa se perde), e o erro diz qual teste e com que status. A falha de
um problema preexistente que um humano mandou ignorar fica registrada nos achados e a
decisão nas evidências. A etapa não transforma um comando falho em aprovado. Nos gates
oficiais, nomes legados de casos não excluem testes antes da execução: observar o resultado
é necessário para distinguir a falha conhecida de uma regressão nova.

O sorteio padrão acontece **entre harnesses elegíveis, depois entre contas disponíveis**.
Três contas Claude e uma Codex não tornam o Claude três vezes mais provável.
A preferência de etapa é respeitada; se não existir conta independente elegível,
a demanda aguarda. Quota esgotada coloca a conta em pausa de 15 minutos.
Antes do sorteio, o coordenador preserva uma combinação possível de três identidades
independentes. Em retrabalho, prefere a identidade já atribuída àquela função.

**Ordem de atendimento.** Quando contas ou vagas de execução são disputadas, o motor
atende primeiro as demandas com **prioridade**, em qualquer coluna; depois, da direita
para a esquerda no quadro (publicação, homologação, teste, desenvolvimento, análise já
iniciada e, por último, o backlog), para terminar o que começou antes de iniciar o novo;
em empate, a mais antiga. A prioridade nunca dispensa as regras de elegibilidade e
independência: se a única conta livre não pode assumir a demanda prioritária (por ter
desenvolvido o código, por exemplo), ela vai para a próxima demanda que pode assumir.
Demandas pausadas nunca são pegas.

### Critério que a plataforma não verifica (entrega com ressalva)

Alguns critérios de aceite dependem de algo que a plataforma não tem: um periférico físico
(impressora, balança, leitor), um aparelho (celular, coletor), um certificado ou credencial, um
sistema externo indisponível no ambiente de teste ou um dado que só existe em produção.
Desenvolvimento, testes e homologação fazem tudo o que dá sem isso (código, teste da rotina,
simulação, dublê) e declaram o resto no campo `unverifiable` do parecer, com `verdict=blocked`:
para cada critério, `criterion`, `needs` (só um de `physical_peripheral`, `device`,
`certificate_or_credential`, `external_system`, `production_data`), `tried` e `proven`. No
máximo 10 itens e 4.000 caracteres por texto; acima disso o parecer é recusado. A análise não
declara.

- **Parada:** a demanda para em `unverifiable_pending` ("Aguardando decisão: critério não
  verificável"), na coluna da etapa que declarou, com o aviso do Google Chat e a situação
  "Critério não verificável na plataforma" para o coordenador. O agendador não pega a demanda.
- **Decisão:** para cada critério pendente, **aceitar** (segue sem verificar aqui; uma pessoa
  confere depois) ou **insistir** (a etapa comprova por outro caminho; a orientação é
  obrigatória). Pede a permissão "Decidir demandas", como problema preexistente. Nos dois casos
  a demanda volta para a etapa que declarou; desenvolvimento que declarou guarda o código feito.
- **Depois:** a etapa e as seguintes recebem a seção "CRITÉRIOS ACEITOS SEM VERIFICAÇÃO NESTA
  PLATAFORMA" e repetem esses itens no parecer. Um parecer aprovado que lista um critério que
  ninguém aceitou não aprova: é uma nova declaração e uma nova parada. As verificações
  obrigatórias continuam valendo: um critério aceito nunca dispensa uma verificação.
- **Entrega:** o PR/MR sai com o título prefixado por "[Conferência humana] ", a seção "Não
  verificado pela plataforma" no topo do texto (por quê, o que foi tentado, o que foi comprovado,
  como conferir e quem aceitou) e em rascunho onde o provedor tem (GitHub `draft`; repositório
  sem rascunho recebe PR normal, ainda marcado; Azure DevOps `isDraft`; GitLab "Draft:" no
  título). Quadro, listas e página da demanda mostram "Finalizado, precisa de conferência e
  testes humanos"; o aviso `human_check` substitui o de PR aberto. Demanda de teste e demanda
  concluída sem PR recebem a mesma marca.
- **Card:** com a escrita no quadro ligada (triagem com "Escrever no quadro"), o card do Azure
  DevOps recebe a tag "Praxis: conferência humana" e um comentário com a lista, uma vez só. Sem
  vínculo com card, o número do ID interno é procurado no projeto do produto; não achado (ou de
  outro projeto), fica o evento `card_check_not_found` e nada é escrito. ID que não é número:
  evento `card_check_skipped`.

Coordenador: recomenda `decide_unverifiable` com uma escolha por critério pendente, na ordem.
Age sozinho só no modo automático, sob autorização de uma pessoa, com confiança alta e com o
código da demanda já feito (as duas últimas exigências não se editam).

### Encerrar sem conclusão e reabrir

Numa parada que nenhuma ação resolve, a demanda pode ser **encerrada sem conclusão** (status
`given_up`, "Encerrada sem conclusão"), com relatório:

- **Quem:** uma pessoa com "Conduzir demandas", em qualquer parada ("Mais ações", "Encerrar sem
  conclusão", com o motivo e uma confirmação). O coordenador só no modo automático, sob autorização
  de uma pessoa, e só quando a mesma causa parou a demanda pelo menos tantas vezes quanto as
  tentativas por causa do produto (padrão 3), depois de pelo menos
  2 tentativas diferentes (retomar duas vezes conta como uma), sem critério não verificável esperando
  decisão; o controlador confere de novo logo antes de agir.
- **Efeito:** a demanda nunca é agendada; fica em Concluídas, no grupo "Encerradas sem conclusão",
  com a marca "Praxis não concluiu" no card, nas listas e na página. Com commits próprios, a branch é
  publicada sem PR/MR (uma falha ao publicar fica no relatório e não desfaz o encerramento). O
  relatório (causa, quantas paradas, cada tentativa e se a causa voltou, o motivo, a branch e o que
  fazer; cada tentativa com dia, mês e hora) fica no evento `given_up` e na página. Aviso próprio,
  `given_up`.
- **Card:** com a escrita no quadro ligada, a tag "Praxis: não concluiu" e um comentário com o
  relatório, pela mesma busca de card da conferência humana.
- **Reabrir:** só uma pessoa com "Decidir demandas", com orientação obrigatória ("Reabrir com
  orientação"). A demanda volta para a fila na etapa e no ciclo onde parou, com a orientação; a marca
  sai das telas; evento `reopened`; no card, a tag fica e um comentário registra a reabertura. A
  contagem da causa continua. Uma demanda encerrada sem conclusão não é retomada, orientada, pausada
  nem troca de rota (a resposta diz que ela precisa ser reaberta com uma orientação); pode
  ser cancelada.

### Recusa na análise (fora do alcance do Praxis)

Com a opção "A análise pode recusar o pedido que está fora do alcance do Praxis" ligada no
produto (decisão 117; desligada por padrão), a análise decide primeiro se a plataforma consegue
desenvolver **e** testar o pedido. Ela recusa quando o centro do pedido depende de algo que o
ambiente não tem, de uma lista fechada:

| Motivo | O que é |
|---|---|
| `physical_peripheral` | periférico físico (impressora, balança, leitor) |
| `device` | aparelho (celular, coletor) |
| `certificate_or_credential` | certificado digital ou credencial que o ambiente de teste não tem |
| `external_system` | sistema externo que o ambiente de teste não alcança |
| `production_data` | dado que só existe em produção |
| `product_rule` | restrição que o produto declara em `.praxis/alcance.md` |

- **Orientação do produto (`.praxis/alcance.md`).** Opcional, no repositório, lido do commit
  da etapa e citado só no prompt da análise (até 16 KB): o que fica fora neste produto (por
  exemplo, emissão de nota de serviço e comunicação com a Sefaz) e o que parece ficar e não
  fica (o que tem emulador ou ambiente de homologação descrito nas instruções). Orienta; quem
  encerra a demanda é o controlador.
- **Não é recusa:** critério isolado que não dá para provar, quando o resto pode ser feito (segue
  por "Critério que a plataforma não verifica"); dúvida sobre o pedido; pedido grande; pedido que
  exige consultar legislação ou documentação pública.
- **Efeito:** a demanda termina como **Recusada pelo Praxis** (status `given_up`, com
  `given_up.refusal`), sem nenhuma etapa depois da análise. Fica nas encerradas do quadro, no
  grupo "Recusadas pelo Praxis", com a marca "Fora do alcance do Praxis" e o relatório (motivo, o
  que impede e o que fazer) na página e no evento `refused`. Aviso do Google Chat no estado
  `given_up`, só com os nomes dos motivos.
- **Card de origem:** recebe a tag `Rejeitado_Praxis` e um comentário com o relatório, mesmo com
  a escrita da triagem desligada, e vai para o lugar do momento "Recusada pelo Praxis" da
  movimentação do card (em geral a coluna de onde as pessoas pegam os cards, como New). Demanda
  sem card é recusada do mesmo jeito, sem escrita. O token precisa de Work Items com escrita.
- **Reabrir:** como na demanda encerrada sem conclusão ("Reabrir com orientação",
  `demands.decide`): volta para a fila da análise com a orientação; no card, a tag fica e um
  comentário registra a reabertura.

No cadastro, `reach` é `{"refuse": bool}`: omitir preserva; desligada, a seção é removida. O
parecer da análise traz `out_of_reach` (`reason` e `items` com `need`, `what` e `why`),
só com `verdict=blocked`; em outra etapa, ou num produto sem a opção, o campo é descartado.

### Pergunta do coordenador a uma pessoa

Quando falta uma informação que só uma pessoa tem, o coordenador recomenda **perguntar a uma pessoa**
(`ask_person`): uma pergunta objetiva, de até 500 caracteres. Aplicada por um clique (ou pelo
coordenador, no modo automático, sob autorização), a pergunta fica na pergunta da parada, aparece
primeiro em "Sua vez", no card, na página da demanda, nos avisos e no push, e a escada de avisos
recomeça do primeiro degrau. Num produto sem responsável nem substituto, ela vai para quem administra
o coordenador, com o pedido de definir o responsável do produto. Evento `person_asked`.

A resposta é um texto, no bloco "Pergunta do coordenador" da página: não decide a parada (a demanda
fica onde está), fica gravada (evento `person_answered`) e reabre a análise da parada, dentro dos
tetos do coordenador, com a pergunta e a resposta. As opções da parada continuam valendo.

### Demanda de teste

Para o card que uma pessoa desenvolveu fora da plataforma e só precisa ser testado (decisão
54). No formulário, o tipo é **Teste: card já desenvolvido em uma branch**, e aparece o campo
**Branch do card**: a branch do repositório do produto em que o card foi desenvolvido, já
enviada ao provedor e diferente da branch de destino. O ID interno continua obrigatório (o
número do card), mas não dá nome a branch nenhuma.

- **Uma etapa só.** A demanda espera no Backlog já em Testes. Não há análise, desenvolvimento,
  homologação nem PR, e basta uma conta com a função de testes.
- **O que é testado.** Ao sair do Backlog, a worktree nasce no commit atual da branch do card.
  As alterações do card são as feitas desde o ponto em que a branch saiu da branch de destino;
  é sobre elas que o testador trabalha e que as verificações com caminhos se aplicam. Uma
  branch que não existe no repositório, ou sem alterações em relação ao destino, falha com o
  motivo, e a demanda continua editável para corrigir a branch.
- **O testador** levanta o que mudou, diz o que já está coberto por testes, escreve os testes
  que faltam (somente nos padrões de teste do produto) e executa tudo que cabe: os testes
  novos, os existentes das áreas afetadas e as verificações do produto que se aplicam. O
  parecer traz uma evidência por alteração do card e por critério de aceite. Depois rodam as
  verificações obrigatórias, como em qualquer demanda.
- **Aprovado.** Os testes que o Praxis criou são publicados na própria branch do card, por cima
  do commit testado, sem force e sem PR, num commit "Testes do card <ID>: <título>". Nada além
  de arquivos dos padrões de teste é escrito nessa branch. Se não havia teste a acrescentar,
  nada é publicado. A demanda termina **Concluída sem PR** e a página diz qual dos dois
  aconteceu; o aviso "Teste de card concluído" (estado test_done) leva o resultado.
- **Reprovado** (defeito no que foi desenvolvido, ou verificação que falha). A demanda para
  com os achados. Não existe desenvolvimento automático, limite de ciclos nem impasse: a
  pessoa corrige na branch dela e usa **Retomar** (ou Orientar e retomar). Os testes já
  escritos só chegam à branch depois de uma aprovação.
- **A branch pode andar.** Antes de cada rodada de testes e antes de publicar, o Praxis lê a
  branch de novo. Se ela recebeu commits, a rodada sobe ("Rodada N" no cabeçalho), os testes
  já escritos são reaplicados por cima do commit novo (ou descartados e reescritos, quando
  não se aplicam mais) e tudo é testado de novo. Um push recusado porque a branch andou no
  meio também volta aos testes. A plataforma nunca sobrescreve um commit da pessoa.
- **Encerrar.** No lugar de "Mover card" a demanda de teste tem "Encerrar o teste": termina
  sem publicar nada. Cancelar funciona como nas outras.
- **ID e card.** Um teste pode usar o ID (e o card) de uma demanda que já terminou, para
  testar o que ela entregou, e um teste terminado não prende o ID: o mesmo card pode ser
  testado de novo depois. Enquanto está no fluxo, o teste prende o ID como qualquer demanda.
- **Onde não existe.** A triagem de cards e a demanda ligada só criam correção ou melhoria.

Um repositório cujas políticas exigem PR para escrever na branch do card recusa o push: a
demanda para com o erro do provedor, e os testes continuam na worktree da demanda.

## Quadro

A página inicial do painel é **Sua vez** (`#/sua-vez`; um endereço vazio ou de uma página que
não existe também a mostra, e uma página sem permissão volta para ela): as demandas que esperam
uma pessoa, da espera mais longa para a mais curta, em dois grupos. **Decidir** reúne as que
esperam uma decisão: proposta aguardando aprovação, correção bloqueada por regra de negócio,
demanda ligada, problema preexistente, critério não verificável e impasse entre etapas. **Paradas** reúne as que pararam
e precisam de alguém: limite de ciclos, falha de etapa, publicação que falhou, nenhuma conta
elegível e produto inativo. Cada linha traz o número, o título inteiro, o produto, o tipo, a
etapa, o que falta, há quanto tempo espera e o botão da decisão ("Ler proposta", "Decidir",
"Ver defeitos", "Ver o erro"), que a abre num diálogo por cima da tela; sem conta elegível ou
com o produto inativo, o botão leva a Agentes ou a Produtos (para quem os administra), sem
diálogo. "Começar pela mais antiga" abre a primeira, e depois de cada decisão confirmada o
aviso oferece "Próxima da fila", que abre a seguinte sem voltar à lista. Ao lado, "Seguem
sozinhas" conta as demandas em execução, na fila e com PR aberto, com links para a lista. Sem a
permissão da decisão, a linha mostra "Abrir", que leva à página da demanda.

A tela **Quadro** (`#/board`) mostra no topo a faixa **Sua vez** (as mesmas demandas, numa
linha de cards; quando não cabem, "Ver as N em Sua vez" leva à página) e, abaixo, uma raia por
etapa: Análise, Desenvolvimento, Testes, Homologação e Pull request. Cada demanda aparece uma
vez só: a que espera uma pessoa, inclusive a parada, fica na faixa; as outras ficam na raia da
etapa em que estão (o Backlog e a fila da análise estão em Análise), separadas em **Em
execução**, **Na fila** (esperando vaga, conta livre ou a demanda ligada, ou em espera) e, na
raia Pull request, **Falta o merge** (PR/MR aberto; a aprovação continua no provedor; os três
mais antigos aparecem antes de "Ver os N"). Na faixa, da espera mais longa para a mais curta;
nas raias, prioridade primeiro e depois o que está mais perto da entrega. A raia e o grupo são
calculados no servidor a partir da etapa e da situação (`core.Lane`), e a situação de cada
demanda também (veja `family` em GET /board, na API); não há arrastar e soltar. Concluídas sem
PR, canceladas e as de PR concluído ou abandonado no provedor (veja "Depois do PR aberto") saem
do fluxo e aparecem em "Encerradas", com "Mostrar encerradas", cada tipo no seu grupo. A busca
do quadro é pelo título; o filtro, por produto. O quadro se atualiza a cada 5 segundos sem
perder a rolagem nem o foco. As telas de configuração (Coordenador, Integrações, Recursos e as
demais) também: os blocos abertos, a rolagem e o foco ficam, e a atualização espera enquanto um
formulário da tela tem alteração não salva.

Cada card mostra o número (o ID interno ou o do card do Azure DevOps), o produto, há quanto
tempo espera (quando espera uma pessoa, está parado, em espera ou com PR aberto), o título
(até três linhas na tela; inteiro no link e na página), as marcas **Correção (bug)** ou
**Melhoria**, **Prioridade**, o score da triagem, **Pausada**, **Anexo** e a de demanda
ligada, e uma linha, escrita pelo painel, com quem está com ele e há quanto tempo ou o que
falta: "Aguardando aprovação", "Bloqueada: muda regra de negócio", "Decidir a demanda ligada",
"Esperando a demanda ligada", "Limite de ciclos" com a contagem dos defeitos, "Sem conta
disponível", "Produto inativo" e assim por diante. O motivo inteiro de uma parada fica na
página. Fora das raias (na faixa e em Encerradas), o card mostra também a etapa em cinco
pontos; na faixa, o botão da decisão, o mesmo de Sua vez. Clicar no card abre a página da
demanda. Enquanto um agente trabalha numa VM ou num navegador de testes, o card mostra
**Ver tela** a quem tem a permissão de assistir.

A lista **Demandas** (`#/demands`) mostra as mesmas demandas numa tabela (demanda, etapa, o que
falta, espera e a ação), com o mesmo botão de decisão, em abas com a contagem de cada uma:
Sua vez, Em execução, Na fila, PR aberto, Encerradas e Todas, 25 por página. A busca é por
título ou número (`#4812` ou `4812`), em todas as demandas e não só na página à vista, e há
filtro por produto. A aba, a busca, o produto e a página ficam no endereço, como
`#/demands?aba=todas&busca=boleto&produto=<id>&pagina=2` (abas `execucao`, `fila`, `pr`,
`encerradas` e `todas`; Sua vez é a padrão e não aparece no endereço), então atualizar a
página, voltar e um link colado mostram a mesma tela. Numa janela estreita a tabela rola dentro
do painel e a coluna da ação fica fixa à direita.

A **Visão geral** (`#/overview`) mostra quatro números, cada um levando à aba da lista: Sua vez
(com quantas são a decidir e quantas estão paradas), Em execução, Na fila e PR aberto; abaixo,
as demandas recebidas por último e a configuração do espaço de trabalho. O título de Sua vez, o
selo do menu ("N esperando você"), a faixa do quadro, a aba da lista e a Visão geral usam a
mesma contagem.

A **página da demanda** (`#/demands/<id>`; "Demandas" no menu fica marcado) tem um cabeçalho
(número, produto, tipo, ciclo, data e título), a faixa do **próximo passo** (a situação, o que
falta e até dois botões; fica no topo ao rolar), a trilha das cinco etapas (o que cada uma fez
e em que ponto a demanda está) e cinco abas, cada uma com o seu endereço:

- **Agora** (`#/demands/<id>`): a decisão, quando é a vez de uma pessoa (abaixo); o motivo de
  uma parada; a execução em andamento, com a atividade ao vivo, ou a última; os dados da
  demanda (inclusive onde ela está no quadro) e o começo do pedido.
- **Pedido e proposta** (`/pedido`): o pedido (com tipo e proposta visual; editável no
  Backlog), a proposta da melhoria (os blocos, as telas da proposta visual, as versões v1,
  v2..., situação, quem aprovou e o histórico das devoluções com os prints), a regra de negócio
  de uma correção (a declaração que bloqueou, a bandeira do desenvolvimento e as decisões
  humanas), a demanda ligada (a mudança declarada, o contrato, a decisão e a outra demanda), os
  problemas preexistentes e as fontes de consulta. Os botões de decisão daqui levam à decisão
  em Agora.
- **Execuções** (`/execucoes`): cada execução com quem, quando, duração e veredito, e o parecer.
  Os achados aparecem por tipo (Defeito, Preexistente, Observação, pelas marcas do parecer;
  sem marca, Observação), com a contagem antes; a saída de ferramenta que o parecer cita
  (testes, logs, rastro de pilha) vem recolhida, sem nada descartado. De cada execução se abrem
  a atividade, os arquivos e as imagens.
- **Histórico** (`/historico`): cada evento e cada execução, do mais novo ao mais antigo,
  agrupados pela execução em que aconteceram (criação, etapas, gates, devoluções com o motivo,
  ações humanas com o nome de quem agiu e erros). Abre em "Decisões e falhas"; "Tudo" mostra o
  resto. A falha de envio de um aviso fica só em "Tudo".
- **Anexos** (`/anexos`): o zip do pedido (nome, tamanho, arquivos e download; trocar enquanto
  estiver no Backlog e remover também depois, se foi enviado por engano) e as imagens enviadas
  nas devoluções da proposta.

**Decisão.** Aprovar ou devolver a proposta, aceitar ou converter uma mudança de regra, criar a
demanda ligada ou seguir sem ela, decidir problemas preexistentes, decidir critérios não verificáveis, permitir mais ciclos (limite
ou impasse) e orientar e retomar abrem a mesma decisão em dois lugares: na página, na aba Agora;
do quadro, da lista e de Sua vez, num diálogo por cima da tela. A evidência vem inteira à
esquerda (a proposta, a declaração de regra, o problema com onde fica e o que impede, os
defeitos do último parecer, o erro) e as opções à direita, cada uma dizendo o que faz. Nenhuma
opção vem marcada, o botão de confirmar fica inativo até a escolha e uma frase diz o que
acontece depois de confirmar. Com evidência longa, as opções e o botão ficam fixos ao rolar.
Esc fecha o diálogo sem efeito.

**Ações.** O próximo passo traz a ação principal; as outras ficam em **Mais ações**, no
cabeçalho, com cancelar por último. Cada uma pede a permissão correspondente (abrir, conduzir
ou decidir demandas; sem elas a pessoa só acompanha): priorizar ou remover prioridade, pausar,
liberar/retomar, editar o pedido (inclusive tipo e proposta visual) enquanto estiver no
Backlog, aprovar ou devolver a proposta de uma melhoria, aceitar a mudança de regra de uma
correção bloqueada ou convertê-la em melhoria, permitir mais ciclos quando a demanda parou pelo
limite (só para aquela demanda), aplicar os limites do cadastro, atualizar e incluir fontes,
orientar e retomar, mover o card e cancelar. Para passar uma demanda a um desenvolvedor humano,
mova-a para Concluída: a branch é publicada sem PR.

**Confirmação.** O painel não usa a confirmação do navegador. Cancelar, aplicar limites,
atualizar ou incluir fonte, descartar as alterações ao converter em melhoria, remover o anexo,
revogar uma chave e apagar um usuário ou um papel pedem confirmação numa janela do painel que
nomeia o que é afetado e diz a consequência (o que acontece, o que fica, se dá para desfazer).
Numa ação destrutiva ou irreversível o botão é vermelho e o foco começa em desistir. Desistir,
Esc e fechar não mudam nada; com a confirmação aberta, a tela de baixo não se redesenha.

**Orientar e retomar** (permissão decidir demandas), na página de uma demanda parada (no
próximo passo ou em Mais ações) e pelo botão de Paradas, em Sua vez (falha, bloqueio da
etapa, pausada ou aguardando conta; o limite de ciclos e o impasse continuam em "Permitir mais ciclos"): um texto obrigatório vira orientação humana,
que chega a esta etapa e às seguintes (inclusive ao testador) e vai no texto do PR, e a
demanda volta à fila na etapa em que parou. Para corrigir o rumo de uma etapa em execução,
pause a demanda e oriente quando ela parar. Exemplo: a homologação parou porque não há
impressora física na VM; a orientação "aceite o PDF do Microsoft Print to PDF como evidência;
a impressão física fica com o time" é uma decisão registrada com o nome de quem a deu.

**Mover card** (permissão decidir demandas), em qualquer demanda que não está em execução nem
encerrada, com um texto obrigatório (o motivo, ou o cenário a testar):
- **Testes:** testa e homologa sem desenvolvimento (por exemplo, só um cenário descrito no
  pedido ou no texto);
- **Homologação:** só homologa;
- **Concluída:** encerra.
Uma demanda movida nunca abre PR. Aprovada na homologação, ou movida para Concluída, ela fica
**Concluída sem PR** (no quadro, em Encerradas; para o motor, na coluna Pronto), e a branch
é publicada (sem PR, sem force) quando há alterações, para o trabalho continuar fora da
plataforma. Se o teste ou a homologação reprovar, a demanda para à espera de um humano, sem
voltar sozinha ao desenvolvimento: orientar e retomar, mover para Concluída ou cancelar.

## Acompanhamento ao vivo

A página **Equipe** (`#/team`) mostra um cartão por agente cadastrado: quem está trabalhando,
em qual demanda e etapa, há quanto tempo e a ação atual ("executou dcc32 …", "editou
src/Livros.Model.pas"). Contas disponíveis, em pausa e inativas aparecem separadas, assim
como as verificações automáticas em execução, com as últimas linhas da saída. Abrir um
cartão mostra a linha do tempo daquela execução, atualizada a cada 2 segundos; a execução
em andamento também aparece ao vivo na aba Agora da página da demanda. A página da demanda não se
redesenha por tempo: ela é avisada quando a demanda muda (etapa nova, parecer, evento) e
só então se atualiza, mantendo a rolagem e os blocos abertos; se o aviso não estiver
disponível, mostra o botão **Atualizar agora**. É só observação: nada nessas
telas altera a execução. Qualquer usuário ou chave enxerga essas telas.
Quando o desenvolvedor delega fases a subagentes, o cartão indica quantos estão em execução
e de qual fase é a ação atual ("Fase 1 - Dados · editou …"); na linha do tempo, as ações
de cada subagente ficam agrupadas e recuadas sob a delegação ("subagente trabalhando:
Fase 1 - Dados"), com a instrução da fase e, ao final, o resultado devolvido. No Claude Code
aparecem as ações do próprio subagente; no Codex, só a delegação e o resultado (o codex exec
não transmite as ações dos subagentes).
Em produtos Windows, **Ver tela** mostra também a área de trabalho da VM em andamento,
só para assistir (veja "Tela da VM no painel" em Produtos Windows).
Em produtos web (Linux com verificação de Navegação), **Ver tela** mostra o navegador dos
testes de navegação, também só para assistir (veja "Testes de navegação web" em Verificações
do produto).

Cada execução grava, enquanto roda, run.log (saída bruta do harness, para diagnóstico) e
activity.jsonl (ações normalizadas, iguais para Claude e Codex) em data/runs/ID.
Segredos são mascarados linha a linha antes da gravação. Execuções anteriores a esta
versão não têm linha do tempo.

## Recursos do servidor

A página **Recursos** mostra, só para leitura, o que o servidor e cada demanda usam agora,
com atualização a cada 5 segundos:

- **Servidor:** processador (percentual de todos os núcleos e carga), memória usada e
  livre, disco do sistema de arquivos da pasta de dados e VMs de demanda ligadas contra o
  limite de VMs. Um bloco avisa "Alto" a partir de 75% e "No limite" a partir
  de 90%.
- **Limites de execução** (só para quem tem `settings.manage`; os papéis de fábrica, fora
  o Administrador, não têm): demandas ao mesmo tempo (todos os produtos, padrão 4), VMs
  Windows ao mesmo tempo (trabalhando ou à espera, padrão 2) e reserva do servidor
  (padrão 10%). Valem na hora, sem reiniciar: o que está em execução não é interrompido e
  a fila segue os novos limites na rodada seguinte. Ficam gravados no banco;
  `PRAXIS_MAX_VMS` só dá o valor inicial de VMs enquanto nada foi salvo no painel.
- **Reserva do servidor.** Antes de ligar cada VM, o controlador confere se, com ela, o
  servidor continua com a reserva livre de memória (a RAM do `template.env` da imagem mais
  512 MB, contando também as VMs admitidas nos últimos 3 minutos, que ainda não ocuparam a
  memória delas), de processador (uso atual mais os núcleos da VM) e de disco da pasta de
  dados (8 GB para o disco da VM). Sem folga, a demanda fica na fila, sem sortear agente,
  com o evento "Aguardando recursos do servidor" e o motivo no bloco de mesmo nome desta
  página, e segue sozinha quando houver folga; uma VM que só ficaria à espera não é
  ligada. Demanda que já tem a VM dela, ou que tem uma VM à espera, não depende da folga.
  Os limites de quantidade continuam valendo: a reserva protege o servidor quando o limite
  configurado é maior do que o hardware comporta naquele momento.
- **Sessões por papel e bancada** (só para quem tem `settings.manage`; decisões 89 e 90):
  ligadas por padrão. Ligadas, cada papel da demanda (Desenvolvimento, com a análise; Testes;
  Homologação) retoma a sua conversa na mesma conta a cada volta, e em produto Linux também o
  workspace e o cache que deixou. Os campos: teto de entradas de uma conversa (padrão 8, 1 a
  100) e de tamanho dela (padrão 64 MB, 1 a 4096), espera pela conta do papel (padrão 15
  minutos, 1 a 240), teto de disco da bancada por demanda (padrão 20 GB, 1 a 1000) e dias sem
  uso até a bancada ser apagada (padrão 7, 1 a 90). Desligadas, cada rodada começa conversa
  nova, como antes da fase 2.
- **Ambiente por demanda** (só para quem tem `settings.manage`; decisão 101): interruptor, teto de
  disco dos ambientes (padrão 120 GB), horas até remover o de uma demanda encerrada (72) e dias
  até remover o de uma demanda parada (3). A lista "Ambientes das demandas" aparece para todos
  quando existe um, com os botões Reiniciar, Restaurar e Remover para quem conduz demandas. Veja "Ambiente por demanda".
- **Última hora:** processador e memória, um ponto a cada 15 segundos. O histórico fica na
  memória do controlador e recomeça quando ele reinicia.
- **Consumo por demanda:** containers e VMs de cada demanda em execução, com processador
  (em núcleos), memória e o disco descartável da VM.
- **Consumo por imagem:** o mesmo, somado por imagem de VM ou de runner, com a maior
  instância e uma estimativa de quantas mais cabem na memória livre (reserva de 2 GB para
  o servidor). Uma VM recém-ligada ainda cresce até a memória da imagem.
- **Containers em execução:** todos os containers do servidor Docker, inclusive os que não
  são do Praxis, como uma instância aberta para preparar imagem: eles disputam a mesma
  memória.

Os números de cada container vêm de `docker stats`; os do servidor, de `/proc`. Cada
container de etapa ou de verificação é criado com os rótulos `praxis.demand`, `praxis.use`
(`stage` ou `gate`; `environment` no serviço do ambiente da demanda), `praxis.what` (a etapa ou o nome da verificação) e `praxis.image`, e
é por eles que o consumo chega à demanda. Qualquer usuário autenticado vê a página.

## Esperas que se resolvem sozinhas

O controlador resolve sem chamar ninguém o que é mecânico (decisão 44). Em todos os casos a
demanda fica na família "na fila" e a tela diz o que ela espera e, quando se sabe, até quando.

- **Conta sem cota.** Quando o harness acusa limite de uso, a conta pausa até a hora que o
  provedor informa (com 1 minuto de folga e no máximo 24 horas; sem hora, 15 minutos) e a etapa é
  sorteada para outra conta. Se todas as contas possíveis estão em pausa, a demanda mostra
  "Aguardando conta até 21:46". Em Equipe a conta aparece "Sem cota até 21:46".
  Quem administra a conta pode devolver o uso antes dessa hora (resetar a franquia, comprar
  créditos), e o controlador não tem como saber. Para isso existe o botão "Validar franquia", no
  cartão da conta em Agentes e em Equipe (permissão de gerenciar agentes): o controlador faz uma
  chamada mínima do harness com a credencial da conta, uma para cada modelo que ela usa. Se o
  provedor aceitar, a pausa acaba na hora e a conta volta ao sorteio. Se ainda recusar por
  limite de uso, a conta continua em espera até a hora que o provedor informar agora (nunca
  antes da que já valia). Se recusar a credencial, a conta sai do sorteio como em "Credencial
  recusada". Se a chamada não disser nada (provedor fora do ar, mais de 3 minutos), nada muda. O
  resultado aparece na tela de quem pediu e fica no evento `agent_quota_checked`, com o nome de
  quem pediu. A validação gasta um pouco do uso da conta quando é aceita, por isso só roda a
  pedido. Enquanto roda, a conta não pode ser editada e a validação ocupa um lugar entre as
  execuções simultâneas. Durante um dreno ela é recusada.
- **Conta do papel.** Com as sessões por papel ligadas (decisão 89), uma etapa de um papel que já
  tem conversa espera pela conta desse papel quando ela está ocupada noutra demanda ou numa
  pausa de cota que termina dentro da espera configurada: o card mostra "Aguardando a conta do
  papel (Nome, ocupada noutra demanda) até 14:20" ou "(Nome, sem cota por pouco tempo)", e a
  etapa começa sozinha quando a conta fica livre. Passada a espera, ou se a conta não pode rodar
  (desligada, em quarentena, sem a função, pausa longa), a etapa vai para outra conta e o papel
  começa uma conversa nova, com notas de passagem.
- **Credencial recusada.** A conta sai do sorteio e não volta sozinha. Em Equipe ela aparece com o
  motivo e duas ações: "Editar credencial" (salvar uma credencial nova devolve a conta) e
  "Reativar" (devolve a conta sem testar a credencial). A etapa que encontrou a recusa volta à
  fila. O aviso "Conta com credencial inválida" sai uma vez.
- **Falha de infraestrutura.** Quando o harness termina com erro sem entregar o parecer (rede,
  erro 5xx do provedor), a etapa roda de novo uma vez, do mesmo commit, sem gastar ciclo. Uma
  segunda falha igual na mesma etapa e ciclo para a demanda.
- **Base compartilhada.** No cadastro do produto, "Bases compartilhadas" lista os recursos que as
  etapas usam fora da plataforma (por exemplo o banco do ambiente de testes), cada um com quantas
  etapas podem usá-lo ao mesmo tempo. Vale para Análise de produto, Desenvolvimento, Testes,
  Homologação, provas e verificações de saúde. Produtos que declaram o mesmo nome dividem a
  mesma capacidade, e vale a menor. A reserva considera o cadastro atual, o contrato congelado
  da execução e os recursos ainda usados por execuções em curso; editar ou remover uma base
  não libera uma execução que ainda a utiliza. A demanda que não cabe mostra "Aguardando a
  base <nome> (N em uso)" e começa sozinha, na ordem da fila, sem gastar tentativa enquanto
  espera. Publicação e consulta de código sem ambiente de teste não reservam essas bases.
- **Verificação dispensada.** Nomes legados de casos dispensados não são enviados como filtro
  dos gates oficiais: os testes executam e seu resultado continua visível. Uma decisão ampla
  antiga não dispensa uma falha observada em relatório estruturado por caso, nem converte
  nomes em identificadores comprovados. A decisão exata registra caso, assinatura, definição
  do teste e contexto; o controlador aplica a exceção depois da execução completa. Ferramenta
  sem granularidade exige decisão explícita sobre a verificação inteira, restrita à demanda.
  Timeout, infraestrutura, caso novo e resultado incompleto continuam bloqueando. Decisões
  antigas permanecem no histórico e não ganham alcance novo por migração.
- **Parada antiga.** Demanda falha ou pausada sem atividade há 7 dias ou mais (configurável em
  Recursos, "Parada antiga a partir de") ganha a marca de tempo em destaque e entra no aviso
  "Resumo diário de demandas paradas", enviado uma vez por dia a partir das 08:00.
- **Fuso horário.** As horas que o servidor escreve nas frases e nos avisos usam o fuso da
  configuração (Recursos, "Fuso horário"; padrão `America/Sao_Paulo`), não o do servidor.

Na API: `GET /board` traz por card `wait`, `wait_until` e `stale`; `GET /team` traz por conta
`wait` e `quarantine` e a lista `resources`; `POST /api/v1/agents/{id}/reactivate` tira a conta
da quarentena (permissão de gerenciar agentes; 409 se ela não estiver em quarentena ou estiver
ocupada); `POST /api/v1/agents/{id}/quota/check` pede a validação da franquia de uma conta em
espera por limite de uso (mesma permissão; responde 202 e a validação roda no controlador; 409
se a conta não estiver em espera por limite de uso, se já houver uma validação dela em andamento
ou se o controlador estiver em dreno), e `GET /agents` e `GET /team` trazem por conta
`quota_check` (`running`, ou `outcome` `back`, `limited`, `refused` ou `failed`, com `at` e a
frase em `text`) da última validação pedida desde que o controlador iniciou; a espera pela conta
do papel vem em `GET /board` com `wait_kind` `role_account` e na demanda em `role_wait`
(`role`, `agent_id`, `name`, `why` `busy` ou `cooldown`, `since`, `until`); `GET /system` conta
em `drain.quota_checks` as validações em curso; o produto aceita `shared_resources` (`name`, `capacity`); as configurações aceitam
`stale_days` e `timezone`.

Recomendação para os testes de cada produto (vale registrar no `.praxis/instrucoes.md`): cada
teste cria e apaga os próprios dados, com um prefixo único da execução, e não depende de registro
deixado por outro teste. Testes que usam uma base compartilhada não alteram cadastros comuns;
quando precisarem, criam uma cópia própria.


## Coordenador (modo sombra)

O coordenador é um agente só de leitura que, a cada parada que espera uma pessoa, lê o dossiê da
demanda e devolve um diagnóstico e uma recomendação (decisão 45). Ele não executa nada: quem
decide continua decidindo. Vem desligado. Numa melhoria com proposta visual aprovada, ele recebe
também as telas aprovadas (`/input/proposta-visual`), como as etapas recebem.

Para ligar: em **Agentes**, marque o papel "Coordenação" em pelo menos uma conta; em
**Coordenador** (menu, Configuração; permissão `coordinator.manage`), escolha "Modo sombra" e
salve. Sem conta com o papel, nada roda e a tela diz o que falta. A coordenação nunca tira conta
de uma etapa em andamento e conta no limite de execuções simultâneas.

O que aparece, só com o modo ligado:

- **Na demanda (aba Agora) e no diálogo de decisão:** o bloco "Diagnóstico do coordenador", com o
  que aconteceu, a relação com as paradas anteriores, a causa, as evidências, a recomendação, o
  risco e a confiança. Enquanto a análise roda, "Diagnóstico em preparo"; a decisão não espera.
- **Ação segura e reversível** (aplicar os limites do cadastro, retomar, pausar, atualizar as
  fontes): botão "Aplicar recomendação", que executa com o nome e as permissões de quem clica, e
  "Não aplicar".
- **Decisão de julgamento** (problema preexistente, critério não verificável, mais ciclos, orientação): sem botão de
  aplicar. A opção recomendada ganha a etiqueta "Recomendada", sem vir marcada, e "Usar este
  texto" leva a orientação sugerida ao campo, para a pessoa editar.
- **Decisão só de pessoa** (proposta, regra de negócio, demanda ligada): "Resumo do coordenador",
  sem recomendação.
- **No quadro, na lista, em Sua vez e na faixa do próximo passo:** a recomendação em uma linha.
- **No aviso do Google Chat:** a linha "Recomendação do coordenador: …". O aviso espera a análise
  por no máximo 2 minutos; depois sai sem a linha.
- **Em Coordenador:** as recomendações recentes com o que a pessoa decidiu, a concordância por
  tipo de parada e os problemas da plataforma que se repetem. Cada recomendação que ainda espera
  uma pessoa tem o menu "Decidir" (veja "Decidir pela tela Coordenador").

Limites (em Coordenador, "Tetos e limite"): 10 análises por demanda por dia, 30 por hora na
instalação e 10 minutos por análise, contados do início da análise. Uma parada espera na fila o
tempo que for preciso até uma conta com o papel de coordenação ficar livre (uma conta pausada por
limite de uso, por exemplo); nunca desiste por falta de conta. Análise que falha ou passa do limite
é tentada de novo depois de 2 min e depois de 10 min, até 3 vezes por parada, e o histórico diz
"Nova tentativa às 14:32"; na terceira falha só grava um evento.

**Paradas sem análise.** A cada 3 minutos o controlador procura, sem modelo, as paradas das últimas
24 horas que deveriam ter uma análise e não têm (paradas com o coordenador desligado, ou recusadas
pelo teto da hora) e abre a análise delas, com os mesmos tetos. Parada que já passou do teto do dia
da demanda, ou cuja análise falhou nas 3 tentativas, não é reaberta: o botão "Analisar as N
paradas" continua servindo para ela. A análise que uma versão anterior encerrou sem rodar, por
"nenhuma conta com o papel de coordenação ficou livre", não conta: a parada é reaberta como as
outras.

**Decisão apoiada em prova.** Uma prova confirma fatos; não concede dispensa. O coordenador
só pode reutilizar uma decisão humana delimitada, vigente e compatível com o caso observado,
sob as autorizações, condições e tetos do produto. O registro histórico `proven`, sozinho,
não habilita ação automática. Respostas determinísticas continuam identificadas separadamente
das respostas de modelo em Concordância.

**Saúde do coordenador** (topo da tela Coordenador): uma frase com quantas paradas esperam
análise, há quanto tempo a mais antiga espera e por quê, por exemplo "3 paradas esperam análise; a
mais antiga há 42 min. Nenhuma conta com o papel de coordenação está livre: 3 pausadas por limite
de uso até 13:00."; quem responde (contas de agente), a última análise, a fila, cada conta com o
papel e o estado dela, a última falha e o alerta. **Alerta:** quando uma parada espera análise há
mais de 15 minutos, quem gerencia o coordenador recebe um aviso pelo webhook da instalação e uma
linha em Novidades ("Coordenador sem analisar paradas"), uma vez por episódio (de novo só depois
que normalizar e voltar, ou a cada 6 horas enquanto durar), nunca durante uma drenagem.

Na API: `GET /api/v1/demands/{id}/coordination`, `POST …/coordination/apply`,
`POST …/coordination/accept` e `POST …/coordination/decline`; `GET /api/v1/demands/{id}/dossier` (mesma regra de leitura da
demanda; sem credencial, valor de ambiente de teste nem URL de webhook); `GET` e
`PUT /api/v1/coordinator` (`coordinator.manage`); `GET /board` traz por card
`recommendation` e `risk`. Os eventos trazem `actor` e `via`. A coordenação traz `rule` quando foi
respondida por regra. `GET /api/v1/coordinator` traz `health`: `mode`, `answerer`
(`agent_accounts`), `answerer_text`, `provider` (vazio por ora), `last_analysis_at`,
`last_rule_at`, `queued`, `running`, `retrying`, `asked`, `unopened`, `waiting`, `oldest_since`,
`oldest_minutes`, `oldest_demand_id`, `accounts` (`id`, `name`, `state`: `free`, `busy`, `paused`,
`quarantine`, `disabled` ou `no_credential`; `until`; `text`), `reason`, `last_failure`,
`last_failure_at`, `draining`, `alert`, `alert_since`, `alert_after_minutes`, `summary` e `tone`
(`ok`, `human`, `fail` ou vazio); cada linha de `agreement` traz `rule`, e cada linha de `recent`,
`rule`. Eventos novos: `coordination_retry` (na demanda), `coordinator_reconciled` e
`coordinator_late` (da instalação).

**Modelo do coordenador (OpenRouter).** Com `PRAXIS_OPENROUTER_API_KEY` e `PRAXIS_OPENROUTER_MODEL`
no `.env` (veja [Operação](#operação)), a Saúde do coordenador ganha a linha "Modelo", por exemplo
"OpenRouter · z-ai/glm-5.3 · sem retenção de dados · analisa as paradas · hoje: US$ 0,12 de US$ 5,00",
e o botão "Testar o modelo": um pedido mínimo ("Responda apenas: ok", sem ferramentas, até 512 tokens, custo de frações
de centavo) que diz no lugar quem respondeu, em quanto tempo e por quanto, ou o motivo da falha em
palavras ("a chave da OpenRouter foi recusada", "os créditos da OpenRouter acabaram", "nenhum
provedor do modelo aceita os parâmetros pedidos (ferramentas, schema ou sem retenção de dados)",
"a OpenRouter limitou os pedidos; tente de novo em N s", "a OpenRouter não respondeu"). Sem modelo, a
linha diz "Nenhum configurado" e as paradas continuam com as contas de agente, como antes. Todo pedido
vai com `provider.require_parameters`, `provider.data_collection: "deny"` e, salvo
`PRAXIS_OPENROUTER_ZDR=0`, `provider.zdr` (só provedores sem retenção de dados); os modelos reserva
vão na lista `models` e a OpenRouter passa para o seguinte sozinha. Uma falha passageira (limite de
pedidos, provedor fora do ar, tempo esgotado, resposta vazia) é tentada mais uma vez, depois do
`Retry-After` (no máximo 20 s) ou de 2 s.
- **API:** `POST /api/v1/coordinator/model/test` (`coordinator.manage`) responde `{"ok", "model",
  "provider", "ms", "prompt_tokens", "completion_tokens", "cost" (dólares), "answer", "error"}`, com
  200 e `ok: false` quando o modelo falhou; 409 sem modelo configurado ou com um teste em andamento.
  `health` em `GET /api/v1/coordinator` traz `model_configured`, `model_text` e `model` (`name`,
  `host`, `zdr`, `fallbacks`, `reasoning_effort`, `providers`), nunca a chave. O teste conta no gasto
  do dia do modelo (finalidade `test`).

**O modelo responde as paradas** (detalhes em [docs/COORDENADOR.md](COORDENADOR.md), 7.8). Com um
modelo configurado, a parada é analisada pelo modelo dentro do controlador, sem conta de agente, sem
contêiner e sem ocupar lugar no limite de execuções simultâneas (no máximo 4 análises do modelo ao
mesmo tempo, 3 minutos cada). Ele lê a demanda por ferramentas de leitura (`ler_demanda`,
`listar_eventos`, `listar_execucoes`, `ler_execucao`, `ler_log`, `listar_paradas`, `ler_tentativas`,
`ler_produto`, `listar_contas`, `ler_fila`, `listar_autorizacoes`, `buscar_mesma_causa`) e responde
no mesmo formato de um agente. Para o provedor vai só texto mascarado de cards, eventos, pareceres e
do fim dos logs; nunca código, `change.patch`, credenciais, valores do ambiente de teste nem URLs de
webhook. As contas de agente com o papel Coordenação são a reserva: falha passageira do modelo ou o
limite de 3 min manda a mesma análise para uma conta ("o modelo não respondeu (motivo); a análise
foi para uma conta de agente"); chave recusada, créditos acabados, pedido negado ou nenhum provedor
deixam o modelo indisponível por 10 minutos, e as paradas vão para as contas ou esperam. Em
Coordenador, "Modelo do coordenador":

- **Quem responde as paradas:** "O modelo, com as contas como reserva" (padrão) ou "Só as contas de
  agente".
- **O modelo pode agir com autorização** (desligado por padrão): desligado, a resposta do modelo só
  recomenda, mesmo em "Age com autorização" com uma autorização que casa, e a demanda registra "O
  coordenador não aplicou sozinho: a recomendação veio do modelo…". Ligue só depois de conferir a
  coluna "Respondidas pelo modelo" em Concordância. A resposta por regra não muda.
- **Teto de gasto do modelo por dia** (US$, padrão 5, de 0 a 1000; 0: o modelo não é usado): soma a
  análise das paradas e o teste, no fuso da instalação. No teto, o modelo para até o dia seguinte.
- **Análises de código por hora** (padrão 6, de 0 a 60; 0: o modelo não pede): veja abaixo.

Os quatro ficam desabilitados, com o motivo, sem modelo configurado. O diagnóstico na demanda, a lista
de recomendações e o histórico dizem "Analisado pelo modelo z-ai/glm-5.3 em 4 s".

**Análise de código pedida pelo modelo** (detalhes em [docs/COORDENADOR.md](COORDENADOR.md), 7.9).
O modelo não lê o código. Quando a decisão depende dele, o modelo pode pedir, pela ferramenta
`analisar_codigo`, que uma conta de agente com o papel Coordenação leia o código no commit candidato
da demanda e responda uma pergunta objetiva: em palavras, com arquivo e linha, sem copiar o código
(a resposta vai para o provedor do modelo). Só uma por análise de parada, só com conta com o papel
habilitada, commit candidato e repositório, fora de drenagem e abaixo do teto da hora. Ela leva
minutos e ocupa a conta e um lugar do limite de execuções simultâneas; enquanto o modelo espera, os 3
minutos da análise dele não contam, a conta precisa começar em 10 minutos e a execução tem o limite
de minutos do coordenador. Quando não dá (nenhuma conta livre a tempo, erro, tempo esgotado, resposta
fora do formato, drenagem), o modelo recebe o motivo e responde sem ela; a coordenação nunca falha
por isso. Credencial recusada ou limite de uso põem a conta de lado como sempre, e outra conta é
tentada uma vez. A demanda registra "O coordenador pediu a uma conta de agente uma análise do código:
…"; o diagnóstico diz "…, com análise de código por <conta>" e mostra a pergunta e a resposta em
"Análise de código".

- **API:** `GET` e `PUT /api/v1/coordinator` trazem e aceitam `answerer` (`model` ou `agents`),
  `model_acts` (booleano), `model_daily_cost` (dólares, de 0 a 1000) e `code_per_hour` (de 0 a 60);
  o `GET` traz também `model_configured`, `model_daily_cost_default`, `model_daily_cost_max`,
  `code_per_hour_default` e `code_per_hour_max`. Campo vazio ou ausente no `PUT` mantém o salvo;
  `PUT /settings` não muda nenhum deles. Em `settings`: `coordinator_answerer`,
  `coordinator_model_acts`, `coordinator_model_daily_cost`, `coordinator_code_per_hour`.
- **Saúde** (`health`): `answerer` (`model`, `agent_accounts` ou `nobody`), `answerer_reason`,
  `model_answers`, `model_down_until`, `model_down_reason`, `model_spent_today`,
  `model_daily_cost`, `model_ceiling_reached`, `model_analyses_today`, `model_running`,
  `last_model_analysis_at`, `code_waiting`, `code_running`, `code_last_hour` e `code_per_hour`.
- **Coordenação:** `answerer` (`model` ou `agent`; a resposta por regra continua em `rule`),
  `model_run` (`model`, `providers`, `requests`, `tool_calls`, `prompt_tokens`,
  `completion_tokens`, `cost`, `ms`) e `to_agent` (por que o modelo não respondeu e a análise foi
  para uma conta). Na tela, `answered` no diagnóstico e em cada linha de `recent`; cada linha de
  `agreement` traz `agent_cases`, `agent_agreed`, `agent_percent`, `model_cases`, `model_agreed` e
  `model_percent`. A execução da análise tem `harness` `modelo`, `model` com o modelo, sem conta, e
  um `run.log` mascarado com cada pedido, cada chamada de ferramenta e a resposta. `code` lista as
  análises de código pedidas (`question`, `asked_at`, `status` `waiting`/`running`/`done`/`failed`/
  `cancelled`, `model_run_id`, `agent_id`, `agent`, `run_id`, `runs`, `started_at`, `finished_at`,
  `answer` com `answer`, `evidence` e `confidence`, `error`); a execução de cada uma é uma execução
  da coordenação, com a conta. No diagnóstico da demanda, `code` traz `question`, `account`,
  `answer`, `evidence` e `confidence` da que serviu à resposta.
- **Eventos:** `coordination_to_agent` e `coordination_code_asked` (na demanda); `coordinator_model_down`,
  `coordinator_model_back` e `coordinator_model_ceiling` (da instalação).

**Mesma causa e tentativas.** Toda parada que o coordenador analisaria (não as de conta: limite de
uso e credencial recusada) ganha uma impressão da causa, calculada pelo controlador, sem modelo, em
qualquer modo do coordenador: a situação, a etapa e o que falhou (o nome das verificações que
falharam ou passaram do tempo, a regra que o parecer quebrou, o tipo do erro), sem números, ids,
datas, durações, endereços e caminhos, e sem o texto livre do agente. A mesma impressão é a mesma
causa, em qualquer commit e ciclo da demanda. Cada ação sobre uma demanda parada (pela tela, pelo
chat, pelo aviso ou pelo coordenador com autorização) fica registrada como uma tentativa contra a
parada que ela respondeu: a ação, se levou orientação, quem, por onde e quando. Quando a mesma causa
para a demanda de novo, as tentativas anteriores ficam marcadas "a causa voltou depois".
- **Na página da demanda**, aba Agora: a partir da segunda parada pela mesma causa, o bloco "Mesma
  causa" diz "2ª parada pela mesma causa nesta demanda", a ocorrência de quantas ("2 de 3"), se a
  próxima deixa só as saídas, e lista as tentativas anteriores (dia/mês e hora); no bloco
  do coordenador, a linha "Mesma causa".
- **Para o coordenador:** a análise recebe o histórico desta causa nesta demanda e a escada da causa
  (veja "Escada da causa e rota de escalonamento"): um caminho já tentado é recusado, e da última
  tentativa por causa do produto em diante só as saídas são aceitas.
- **Demandas antigas:** na primeira leitura, as paradas e as ações são reconstruídas do histórico de
  eventos (a etapa vem do início de etapa anterior; quem agiu, só quando o evento o registrou). O
  registro fica guardado e não é refeito.
- **Na API:** `GET /api/v1/demands/{id}/attempts` (mesma regra de leitura da demanda): as paradas com
  a impressão (`print`: `hash`, `situation`, `stage`, `text`) e a ocorrência, e as tentativas com a
  parada que responderam e `returned`. `GET /api/v1/demands/{id}` traz `cause` quando a demanda está
  parada (com `of`, as tentativas por causa do produto, e `ladder`, a escada em palavras), e a
  coordenação traz `repeat` a partir da segunda ocorrência, `ladder`, `strategy` (a estratégia da
  orientação recomendada) e, quando a escada retirou a recomendação, `refused`.

### Escada da causa e rota de escalonamento

Quando a mesma causa volta, o coordenador precisa tentar outro caminho (detalhes em
`docs/COORDENADOR.md`, 6.5). A escada só tira opções do coordenador; os botões de uma pessoa nunca
são bloqueados.

- **Tentativas por causa** (cadastro do produto, de 2 a 5, padrão 3): a partir da segunda parada
  pela mesma causa, um caminho já tentado para ela é recusado (uma orientação conta pela estratégia,
  não pelas palavras; uma troca de rota, pelo harness e pelo modelo). Na parada de número igual às
  tentativas, só as saídas: perguntar a uma pessoa, encerrar sem conclusão (quando possível),
  decidir os critérios não verificáveis ou nada. Uma recomendação recusada fica sem recomendação:
  "Sem recomendação: o coordenador só propôs caminhos já tentados para esta causa; a decisão fica com
  uma pessoa". O mesmo número vale para o coordenador parar de agir sozinho e para desistir.
- **Estratégia da orientação:** dividir em fases menores, rodar só os testes da demanda, trocar a
  abordagem técnica, isolar o dado de teste, simular o que falta, reduzir ao essencial do pedido ou
  outra. Obrigatória para o coordenador em "Orientar e retomar" e "Permitir mais ciclos"; opcional
  para uma pessoa (campo "Estratégia" das duas decisões).
- **Autorização por estratégia:** uma autorização de orientar ou de mais ciclos pode nomear uma
  estratégia (ou qualquer estratégia) e um modelo de orientação com os campos `{verificacao}`,
  `{limite}`, `{ciclo}`, `{etapa}` e `{casos}`, preenchidos pela parada; o texto aplicado é o modelo
  preenchido seguido do texto do coordenador. Campo desconhecido é recusado; campo sem valor vira
  "não informado". As autorizações de textos aprovados idênticos continuam valendo.
- **Rota de escalonamento** (cadastro do produto, "Tentativas e rota de escalonamento"): para análise
  e desenvolvimento, até 5 degraus de harness e modelo (modelo vazio: o da conta). A etapa começa no
  primeiro degrau com conta ativa, a não ser que uma pessoa tenha escolhido o harness da demanda, e
  roda com o modelo do degrau (evento `route_started`). "Trocar a rota" (no painel "Rota de
  escalonamento" da página da demanda parada, ou aplicando a recomendação) leva a etapa ao próximo
  degrau com conta, com orientação opcional, e devolve a demanda à fila (evento `route_changed`); o
  sorteio não prefere a conta que já trabalhou na etapa até ela rodar uma vez no novo degrau. O
  coordenador só recomenda trocar a rota com a causa no código da demanda ou no pedido.
- **Causa no cadastro do produto:** o coordenador pergunta ao responsável pelo produto o que corrigir
  no cadastro; não orienta nem troca a rota, e só encerra sem conclusão depois dessa pergunta.


## Quem responde: responsáveis e escada

Em **Produtos**, "Quem responde" define o responsável e, se quiser, um substituto e os tempos da
escada (decisão 46). Com responsável, cada parada que espera uma pessoa vira uma pergunta com
dono. Sem responsável, nada muda: a espera é de quem tem a permissão.

- **Quem é chamado, em ordem:** o responsável pelo card (quem liberou ou criou a demanda; pode
  ser trocado em "Mais ações") ou, sem ele, o responsável pelo produto; depois o substituto, os
  corresponsáveis, o espaço do Google Chat e os administradores do coordenador. Os tempos padrão
  dependem do tipo de parada: operacionais em 0, 5, 10 e 30 minutos e 2 horas; problema
  preexistente em 0, 10, 20 e 60 minutos e 4 horas; decisões só de pessoa (proposta, regra de
  negócio, demanda ligada) em 0, 2 horas, 4 horas e 1 dia.
- **Quem é pulado:** quem está ausente, fora do horário de atendimento ou silenciou o produto. O
  degrau passa na hora e a tela diz o motivo.
- **O que cada pessoa vê:** "Sua vez" só para quem já foi chamado. Os demais veem "Com Ana há 12
  min", no grupo "Com outras pessoas", e quem tem a permissão ainda pode usar "Responder no lugar
  de Ana". A primeira resposta vale; a segunda é recusada com o nome de quem respondeu.
- **Na página da demanda:** "Quem responde" mostra quem já foi chamado, quem é o próximo e
  quando, quem foi pulado e quem respondeu.
- **Sino do produto:** "Acompanhar" (recebe as novidades de andamento) ou "Corresponsável" (entra
  na escada; exige a permissão `products.coresponsible`).
- **Disponibilidade** (botão com o seu nome, no rodapé do menu): ausente até, horário de
  atendimento e silenciar um produto por um tempo.
- **Novidades** (rodapé do menu): só andamento (PR aberto, concluída, alguém respondeu no seu
  lugar). O que espera você está em Sua vez.

Na API: `GET /api/v1/questions?mine=1`, `GET /questions/{id}`, `POST /questions/{id}/answer`;
`PUT /demands/{id}/owner`; `GET|PUT /products/{id}/subscription`; `GET|PUT /me/availability`;
`GET /me/news` e `PUT /me/news/read`; o produto aceita `owner`, `owner_backup` e `ladder`;
`GET /board` responde por usuário, com `question` em cada card e `counts`.


## Modelo por função

Uma conta de agente tem um modelo ("Modelo", opcional; vazio usa o padrão abaixo) e pode ter
um modelo diferente para cada função, em Agentes, "Modelo por função" (decisão 50). O uso típico é
a coordenação, que analisa as paradas e recomenda, rodar num modelo mais forte que o das etapas,
na mesma conta: preencha "Modelo em Coordenação" com o nome que o harness aceita (no Claude Code,
o mesmo valor de `--model`).

Conta sem modelo usa o padrão da plataforma, com modelos de nível parecido nos dois harnesses
(decisão 76):

| Harness | Modelo padrão | Esforço |
|---|---|---|
| Claude Code | `claude-opus-5-5` | alto (`high`) |
| Codex | `gpt-6.2-sol` | alto (`high`) |

O esforço alto vale para toda execução, também quando a conta, a função ou a rota do produto
indica outro modelo; não há campo para mudá-lo. Os padrões ficam em `internal/core/model.go`
(`DefaultModels` e `DefaultEffort`) e saem em `GET /api/v1/system` (`default_models` e
`default_effort`). O esforço é aplicado pelo adaptador, que o controlador entrega a cada
trabalho, nos containers (montado sobre `/opt/praxis/adapter.mjs`, decisão 87) e nas VMs
Windows: atualizar o Praxis atualiza o adaptador sem reconstruir imagem. A imagem precisa ter
versões do Claude Code e do Codex que conheçam os modelos (as de `deploy/runner.Dockerfile` ou
mais novas); essas versões só mudam reconstruindo `praxis-runner:local` e as imagens próprias
baseadas nela.

- Vazio: a função usa o modelo da conta.
- Só vale para função marcada na conta.
- O nome é uma palavra só (letras, números, ponto, hífen, dois-pontos, barra, colchetes).
- O controlador não confere se o modelo existe nem se a assinatura da conta o inclui: um nome
  errado aparece como falha da execução daquela função.
- Agentes e Equipe mostram o modelo de cada função ao lado do modelo da conta. Na API, o campo é
  `role_models` (`{"coordination": "…"}`) em `POST|PUT /api/v1/agents`.


## Paradas que já esperavam

O coordenador analisa uma parada no momento em que ela acontece. As paradas anteriores à ligação
dele, ou cuja análise não saiu, ficam sem diagnóstico até alguém pedir (decisão 51).

- **Onde:** Coordenador, aba Recomendações. Quando há paradas nessa situação, a aba diz quantas e
  mostra "Analisar as N paradas". Exige a permissão "Coordenador", o modo em "Só recomenda" ou "Age
  com autorização" e uma conta com o papel Coordenação.
- **O que acontece:** cada parada entra na fila de análise, uma execução por vez na conta de
  coordenação. Uma parada nova passa na frente. As recomendações aparecem na aba e na página de
  cada demanda à medida que ficam prontas; enquanto isso a linha diz "Diagnóstico em preparo".
- **Tetos:** valem os de sempre (por demanda por dia e por hora em toda a instalação). O que
  passar do teto por hora fica de fora e a tela diz quantas; um novo clique mais tarde as pega.
- **Custo:** cada análise é uma execução de agente. Nada roda sem o clique.
- **Com autorização:** em "Age com autorização", uma autorização ativa vale também para essas
  paradas, e o coordenador pode agir sozinho nelas.
- **API:** `POST /api/v1/coordinator/waiting` responde `{"queued": n, "left": m, "reason": "…"}`;
  `GET /api/v1/coordinator` traz `waiting`, a contagem.


## Decidir pela tela Coordenador

Na aba Recomendações, a coluna "Decidir daqui" traz o menu "Decidir" em cada parada que ainda
espera uma pessoa e tem recomendação pronta (decisão 52). Linha já decidida, recusada, de decisão
só de pessoa ou sem ação recomendada não tem menu.

- **Aceitar nesta demanda:** mostra o diagnóstico, a recomendação, o motivo, o texto que vai para
  a demanda e a confiança, e aplica no seu nome. Vale também para recomendação de julgamento
  (orientar, mais ciclos, provar ou decidir problema preexistente), como o coordenador a
  escreveu. Exige a permissão que a ação pede de uma pessoa. Aceitar "provar no commit de
  destino" pede a prova no seu nome: ela não decide a parada, então a linha passa a dizer quem
  pediu e em que pé a prova está, e o coordenador analisa de novo quando ela termina. Uma prova
  que terminou inconclusiva pode ser pedida de novo pelo menu.
- **Aceitar nas N paradas com esta recomendação:** as outras paradas da lista com o mesmo tipo de
  parada e a mesma ação. Você confere a lista, desmarca o que não quer e confirma; cada demanda
  recebe a recomendação escrita para ela. O que falhar aparece no aviso e continua esperando.
- **Sempre aplicar nesta situação:** abre a autorização já preenchida (veja a próxima seção).
- **Rejeitar e sugerir outra ação:** registra a recusa, o motivo e o que deveria ter sido
  recomendado, entre as outras ações possíveis naquele tipo de parada. A parada continua aberta
  para você decidir na demanda.

Cada linha traz uma etiqueta com o estado da recomendação: "Aguarda decisão"; "Em análise",
"Prova em andamento" ou "Coordenador aplicando", enquanto algo roda; e, para as já tratadas,
"Decidida", "Recusada", "Feita pelo coordenador", "Substituída" (a parada foi analisada de novo),
"Encerrada" (a demanda saiu da parada) ou "Sem análise". As já tratadas ficam recolhidas; "Mostrar
as N já tratadas" as traz de volta. O número na aba conta as que aguardam decisão. Enquanto uma
prova roda, a linha não tem menu: quando ela termina o coordenador analisa a parada de novo, e a
recomendação nova aparece numa linha própria.

Depois de cada decisão a tela pergunta se ela vira autorização, e para quais produtos:

- Depois de aceitar, a autorização proposta é a de aplicar sozinho a mesma ação. O produto da
  demanda vem marcado (os de todas as aceitas, quando foram várias).
- Depois de rejeitar com sugestão, a proposta é o coordenador **recomendar** a ação sugerida
  (modo "Perguntar": ele não age sozinho), com a opção, já marcada, de deixar de recomendar a
  ação recusada. Sem sugestão, a proposta é só deixar de recomendar.
- "Selecionar todos os produtos" marca todos. Com todos marcados por quem tem a permissão
  "Coordenador", a autorização vale também para os produtos cadastrados depois.
- Nada vale antes de "Confirmar autorização". "Agora não" fecha e mantém só a decisão tomada.
- Quando uma autorização em vigor já cobre o caso no produto da demanda, a tela não pergunta de
  novo: o aviso diz que ela existe. "Sempre aplicar nesta situação" abre então a que existe, para
  alterar os limites. Uma autorização nova igual a uma em vigor (mesma situação, ação, modo,
  produtos e tipos de demanda) é recusada.

O coordenador lê as autorizações em vigor a cada análise, com a observação de quem gravou, e
recomenda o que elas dizem para o produto e o tipo de parada, salvo motivo contrário no dossiê.

Na API: `POST /api/v1/demands/{id}/coordination/accept` com `{"coordination_id"}`; `decline`
aceita `suggest`, a ação sugerida; `GET /api/v1/policies/form?coordination=ID` aceita `action`
(outra ação do tipo de parada) e `mode` (`ask` ou `never`); `POST /api/v1/policies` aceita
`never_action`, que grava junto a autorização de modo "Nunca" para essa ação. Cada linha de
`recent` em `GET /api/v1/coordinator` traz `product_id` e, quando há o que decidir, `menu`.


## Autorizações do coordenador

Com uma autorização, o coordenador aplica sozinho uma ação numa situação, sem esperar uma
pessoa (decisão 49). Ele só age quando as duas coisas são verdade: o modo em Coordenador é **"Age
com autorização"** e existe uma autorização ativa que casa com a parada. Sem isso, tudo continua
esperando uma pessoa.

- **Modos** (Coordenador): "Desligado", "Só recomenda" e "Age com autorização". Passar para o
  terceiro pede confirmação; "Parar as ações sozinho" volta para "Só recomenda" num clique e
  guarda as autorizações.
- **De antemão:** em Coordenador, aba Autorizações, "Nova autorização": escolha a situação, o que
  o coordenador pode fazer nela e o produto, e defina os limites no passo seguinte. Dá para
  escrever as autorizações com o coordenador desligado; elas só valem em "Age com autorização".
- **Como autorizar:** numa parada com recomendação, "Sempre nesta situação" abre a autorização já
  preenchida para revisar: produtos (uma caixa por produto e "Selecionar todos os produtos"),
  tipo de demanda, vezes por demanda (padrão 1), vezes por dia
  (padrão 20), confiança mínima (padrão alta), horário opcional e os limites da ação. Também
  pela conversa, quando o Praxis sugere "Autorizar sempre". Dentro de "Não aplicar" há "Nunca
  recomendar isto nesta situação".
- **Quem autoriza e revoga:** quem tem a permissão "Coordenador", ou o responsável pelo produto,
  só nos produtos dele. Fica registrado no nome de quem confirmou.
- **O que pode ser autorizado:** retomar, aplicar os limites do cadastro, atualizar fontes, mais
  ciclos (com teto), orientar (com um dos textos aprovados ou, com uma estratégia, qualquer texto
  dela), trocar a rota (só com a causa no código da demanda ou no pedido), decidir critério
  não verificável (com confiança alta e o código da demanda feito) e ignorar problema
  preexistente **provado**. Aprovar ou devolver proposta, regra de negócio, demanda ligada,
  cancelar, mover, triagem e merge são sempre de uma pessoa.
- **Quando ele age:** o histórico mostra "O coordenador agiu com autorização", com o diagnóstico
  e quem autorizou; a pergunta é fechada e ninguém é avisado para decidir.
- **Proteções:** até 5 ações por demanda e 50 por dia na instalação (Coordenador, "Tetos e
  prazo"); a mesma causa parando a demanda tantas vezes quanto as tentativas por causa do produto
  (padrão 3), em qualquer commit, faz o
  coordenador parar de agir sozinho sobre ela naquele card e pedir uma pessoa (veja "Mesma causa e
  tentativas"); com confiança baixa ele nunca age.

**Prova de problema preexistente.** No bloco "Problemas preexistentes", "Provar no destino" roda a
verificação duas vezes no commit de destino, sem as alterações da demanda. O controlador
conserva resultados por caso e evidências das tentativas. Texto no log, nome declarado pelo
agente ou código de saída diferente de zero não demonstram que a mesma falha aconteceu.
Comparação exige observação real no candidato, identidade do caso, assinatura de falha e
contexto compatíveis. Sem esses dados a prova fica inconclusiva para dispensa automática.
Timeout demonstra uma execução incompleta, mesmo quando ocorre também no destino; não prova
falha funcional dos casos. Essa regra substitui a exceção antiga da decisão 53.
Verificação da VM Windows e problema que não cita uma verificação obrigatória continuam
sem prova disponível nesta fase. Os resultados e suas limitações aparecem no painel e no PR;
a comparação não cria autorização para ignorar um problema.
Provas históricas marcadas como confirmadas sem o contrato atual ficam identificadas como
legadas, com necessidade de nova validação. Não sustentam dispensa automática. A observação
de ambiente compara apenas execuções cuja equivalência foi comprovada; uma decisão exata
continua necessária antes de autorizar dispensa. A solicitação humana de prova não exige
habilitar as verificações automáticas de saúde, mas respeita orçamento e capacidade.

**Decisões exatas.** A pessoa seleciona o problema declarado e uma falha observada pelo
controlador. Assinatura, definição do teste, commit e evidência vêm da execução canônica;
não são campos livres. A decisão registra autor, motivo, responsável pela revisão, alcance
e prazo de até 90 dias. Registrar uma delimitação não muda por si só a decisão incorporada
ao pedido nem comprova que a correção foi feita.

O alcance padrão da escolha é uma demanda. Reuso em outras demandas exige escolha explícita,
mesmo produto e tipo, caso identificado e baseline comparável. Além de `demands.decide`,
essa abrangência exige a autoridade existente de responsável pelo produto ou de administração
do coordenador. Ela não substitui a autorização operacional para o coordenador agir. Uma
decisão de resolver acrescenta trabalho somente à demanda escolhida; não amplia pedidos
de outros cards.

Julgamento humano restrito à demanda pode se apoiar no contexto público observado mesmo
quando o estado externo não é comparável; o painel informa essa limitação. Isso não é prova
de equivalência e não habilita reuso autônomo. Uma ferramenta sem granularidade admite
aceite humano explícito da verificação inteira, limitado ao candidato, comando, configuração
e prazo registrados, inclusive quando a identidade de ambiente não está disponível.
Falha operacional ou execução incompleta nunca é coberta por esse aceite.

Os casos executam integralmente. O resultado original permanece falho, com a aceitação
efetiva e as decisões aplicadas registradas separadamente. Nova assinatura, alteração do
teste/comando/ambiente, expiração ou revogação impedem reuso. Pareceres e publicação precisam
continuar compatíveis com as decisões vigentes. O PR destaca as exceções, sua autoria e
validade; “resolver” aparece como correção solicitada até existir evidência de resolução.

Uma decisão delimitada não é sobrescrita: sua substituição exige revogar e criar outra.
Confirmações repetidas são idempotentes; uma confirmação com declaração ou revisão antiga
recebe conflito e precisa ser conferida sobre o estado atual. A revogação conserva as
aplicações e evidências anteriores como histórico.

Quando a correção legítima altera a definição do teste, o humano pode redelimitar a obrigação
de resolver usando o caso aprovado observado na nova versão. A substituição referencia a
decisão anterior e exige outra execução posterior; não transforma a aprovação observada
antes da decisão em resolução automática. Se o caso continua falho, também é possível
renovar explicitamente a obrigação, sem declará-la resolvida. Em ambos os caminhos a decisão
anterior deve ser revogada antes da substituição, inclusive quando seu prazo já venceu.
Problemas de uso sem gate e correções declaradas
na análise antes de qualquer falha canônica mantêm a comprovação independente normal do
pedido; não recebem identificadores de casos inventados.

Na API: `GET|POST /api/v1/demands/{id}/preexisting/decisions` e `POST
/api/v1/demands/{id}/preexisting/decisions/{decision}/revoke`. A leitura fornece seletores
canônicos e a impressão da declaração; a criação usa `request_id`, `fingerprint`, `item`,
execução/verificação/caso selecionados, ação, alcance, validade, motivo e responsável pela
revisão. A revogação exige revisão e motivo. A interface indica cortes das consultas e
mostra aplicações da demanda atual, sem carregar todas as suítes históricas da instalação.

Na API: `GET|POST /api/v1/policies`, `PUT /api/v1/policies/{id}`, `POST
/api/v1/policies/{id}/revoke`, `GET /api/v1/policies/form`, `GET
/api/v1/chat/{id}/policy/{msg}`, `POST /api/v1/demands/{id}/preexisting/prove`. Configurações:
`coordinator_mode` (`off`, `shadow`, `auto`), `coordinator_actions_per_demand`,
`coordinator_actions_per_day`.

### Saúde do produto e medições independentes

"Saúde do produto", no cadastro e na demanda, mostra as observações de origem e destino,
com commit, resultado, duração, evidências e condição de comparação. Essas execuções não
produzem código nem parecer de aprovação do candidato. A API de leitura autenticada é
`GET /api/v1/products/{id}/health`; os artefatos continuam nas rotas autenticadas de execução.

Baselines automáticos ficam desligados até uma pessoa com `products.manage` habilitar a
política `health` do produto, com versão pública de ambiente e orçamentos explícitos.
Falhas de gate e mudanças relevantes de cadastro podem enfileirar observações; uma ronda
opcional procura deriva. A fila deduplica produto, configuração, commit e papel do baseline.
Usa commits já autorizados e disponíveis no clone, sem escolher uma branch nova por conta
própria. O evento de falha conserva os comandos da demanda; a observação de cadastro usa
os comandos atuais. Um diagnóstico não substitui o outro quando os contratos diferem.

Há uma verificação automática de saúde por vez, além dos limites globais, por produto,
de VM e de recursos compartilhados. O orçamento é reservado antes da execução e não é
devolvido por interrupção ou reinício; o tempo efetivo é registrado separadamente. Esperar
recurso ou orçamento não gasta tentativa. Uma medição interrompida por reinício termina
incompleta, sem repetição invisível da execução. O dreno impede novos trabalhos.

A janela de orçamento é móvel, de 24 horas: no máximo 32 baselines/provas e oito horas
reservadas na instalação. Por produto, `health` aceita de 1 a 24 execuções na janela,
de 60 a 7200 segundos por job e até 86400 segundos no orçamento diário (o teto global
continua prevalecendo). A ronda fica desligada com `drift_hours: 0`; habilitada, aceita
de 24 a 720 horas. O prazo do job inclui preparo, execução e coleta. A prova manual reserva
duas rodadas completas mais 120 segundos, limitada a quatro horas e aos orçamentos globais
e do produto quando configurados. Habilitar saúde não amplia os limites das demandas.

Comparação exige imagem real fixada no ID, ferramentas e configuração identificadas,
arquivos de configuração/fixtures conferidos no Git e resultados completos por caso.
A declaração hermética exige dependências no Git/imagem e execução sem rede. Ambiente
do cofre, recurso externo mutável e fontes externas de compilação impedem afirmar
equivalência. Rótulo da imagem, nome do ambiente ou timeout repetido não bastam. Rotação
e mudança de cadastro tornam observações antigas inadequadas ao estado novo; não há
identidade calculada a partir do valor de um segredo. Prova independente Windows continua
indisponível enquanto seu executor isolado não tiver sido validado.

### Nível de confiança por produto

Cada produto tem um nível de confiança do coordenador (docs/COORDENADOR.md 9.7):

- **Observa:** o coordenador analisa e recomenda; nunca age no produto, mesmo com uma autorização.
- **Com autorização** (padrão, inclusive para produtos cadastrados antes): a regra acima, sem mudança.
- **Confiança plena:** com o modo em "Age com autorização", o coordenador usa sozinho as ações seguras
  (com confiança pelo menos média), as de julgamento, a troca de rota e as saídas (com confiança alta),
  sem autorização por situação, dentro dos tetos do produto. Uma resposta do modelo continua precisando
  de "O modelo pode agir com autorização". Decisões de pessoa, as conferências de evidência (prova para
  ignorar preexistente, condições de desistência, código próprio para entregar com ressalva), a escada
  da causa e as autorizações "Nunca" e "Perguntar" continuam valendo. As autorizações "Sempre" e "Uma
  vez" não são necessárias nesse nível, e os limites próprios delas não se aplicam: o limite são os
  tetos do produto.

Tetos da confiança plena, por produto: ciclos por demanda (padrão 6, de 3 a 12), ações do coordenador
por demanda (8, de 1 a 20), horas de execução de agente por demanda (12, de 1 a 48), trocas de rota por
dia no produto (10, de 0 a 50) e ações do coordenador por dia no produto (50, de 1 a 200); as tentativas
por causa são as do produto. Com um teto de ciclos ou de horas alcançado, só as saídas; com um teto de
ações, nada mais age sozinho. O teto de ações por dia da instalação continua valendo.

Quem muda: quem tem a permissão "Coordenador", em qualquer produto, ou o responsável e o substituto do
produto, só nele. Em Coordenador, "Confiança por produto" mostra o nível, quem definiu e quando, os
contadores de hoje e os últimos 7 dias ("agiu N vezes; em confiança plena teria agido M vezes", com o que
as pessoas decidiram nessas M); "Mudar o nível" abre o diálogo, e ligar a confiança plena pede
confirmação depois de mostrar o que o coordenador passa a fazer, o que nunca faz e os tetos. O diálogo do
produto mostra o nível e os tetos só para leitura.

Na API: `PUT /api/v1/products/{id}/trust` com `{"level": "observe"|"authorized"|"full", "ceilings":
{"cycles", "actions", "hours", "routes_per_day", "actions_per_day"}, "confirm": true}` (`ceilings`
opcional: sem ele, ficam os gravados; `full` pede `confirm`; 403 para quem não pode, antes de procurar o
produto; 400 para nível ou teto fora da faixa). `GET /api/v1/coordinator/trust` devolve `levels`,
`bounds`, `defaults`, `full_does`, `full_never` e `products` (por produto: `level`, `level_name`,
`set_by`, `set_at`, `set_text`, `previous`, `ceilings`, `actions_today`, `routes_today`, `acted`,
`would`, `followed`, `differed`, `open`, `week`, `outcome`, `can_change`); 403 para quem não administra
o coordenador nem responde por um produto. O produto traz `trust` (`level`, `set_by`, `set_by_id`,
`set_at`, `previous`) e `trust_ceilings`, ausentes enquanto ninguém os definiu; `POST` e `PUT
/products` ignoram esses campos. A coordenação na página da demanda traz `trust_level`, `trust`,
`trust_ceiling` (teto perto ou alcançado) e `would_act`; a coordenação gravada traz `would_act`
(`act`, `reason`), `autonomy.trust`, `autonomy.ground` e `autonomy.counters`; o uso (`policy_use`)
traz `product_id`, `trust` e `counters`. Evento `product_trust` a cada mudança.

### Incidentes compartilhados e propostas de ajuste do cadastro

O controlador preserva a impressão detalhada de cada parada e registra seus componentes
observados: produto, verificação, caso/assinatura, classe de falha, recursos e contexto de
execução. A mesma causa em três demandas do produto dentro de 24 horas abre um incidente,
mesmo quando aparece em etapas ou conjuntos de falhas diferentes. Os avisos de uma mesma
parada são resumidos juntos. Uma falha sem identidade suficiente permanece identificada
como indeterminada ou correlação suspeita; texto do agente não comprova um defeito comum.

Em Coordenador, a aba **Incidentes compartilhados** mostra causas, demandas afetadas,
responsáveis, evidências, propostas e estado. A demanda mostra todos os incidentes da parada
e avisa quando há componentes sem incidente compartilhado. Assinaturas diferentes do mesmo
caso continuam distintas. A ferramenta de consulta e o dossiê também distinguem as causas;
resumos cortados informam o limite, e as observações completas ficam nas execuções.

**Andamento e recuperação.** Quem tem `products.manage` pode registrar mitigação, correção
em andamento ou recuperação em teste, sempre com motivo. Para verificar recuperação,
escolhe uma demanda afetada e um commit existente (candidato, origem ou destino). O
controlador registra esse alvo e o contexto atual; a ação não inicia teste nem retoma card.
Uma alteração de cadastro indica mitigação, sem afirmar que o problema foi resolvido.
Se o candidato usa uma configuração congelada diferente da atual, ele não pode ser
escolhido como esse alvo: é necessário um baseline autorizado com o contexto atual.
A comprovação do produto não reescreve as configurações das demandas antigas.

"Resolvido" exige observação completa posterior à escolha do alvo, com identidade
compatível, definição do teste preservada e evidência real. Caso A pode ser comprovado
como recuperado enquanto B ainda falha; B continua bloqueante. Omissão, dispensa, reuso,
instabilidade, timeout e execução antiga não comprovam recuperação. Trocar comando por
um trivial ou alterar a asserção não resolve o incidente original. Falta de identidade
ou mudança da definição exige delimitação antes de comprovar.

As transições conservam autor, motivo, alvo e evidências. A revisão do incidente impede
uma confirmação atrasada de sobrescrever estado mais recente; o formulário apresenta
o conflito e preserva a justificativa. Nova ocorrência mantém o histórico de recuperação.
Uma pessoa pode descartar a causa com motivo (`coordinator.manage`); sete dias sem
ocorrência encerram por inatividade, sem prova de resolução. Registros antigos marcados
como resolvidos apenas por mudança de cadastro aparecem como histórico não comprovado.
Nenhum estado de incidente aprova, dispensa ou retoma uma demanda automaticamente.

**Uma pergunta por causa.** Quando o coordenador (ou uma pessoa) pergunta algo a uma pessoa numa demanda
de uma causa recorrente, a causa guarda a pergunta. Enquanto ela está aberta (sem resposta, feita há até 7
dias), o coordenador não faz a mesma pergunta em outra demanda da causa: a recomendação é recusada ("já há
uma pergunta aberta a uma pessoa sobre esta causa recorrente, na demanda #N, desde …: esta demanda espera a
mesma resposta") e nada age por ela; uma pessoa continua podendo perguntar o que quiser. A pergunta, em
"Sua vez" e na página da demanda, diz quantas outras demandas da causa esperam a resposta. A resposta fica
na causa, vai para toda análise seguinte das demandas dela e solicita novas análises das
outras paradas afetadas. A fila percorre todas em lotes com continuação durável, inclusive
após reinício; não há corte de cinco demandas por resposta.

Esse compartilhamento só vale quando a parada tem uma causa inequívoca. Resposta antiga
sobre uma parada inteira não é distribuída automaticamente entre componentes diferentes;
uma parada ambígua ou truncada mantém sua própria necessidade de decisão. O texto da resposta
é contexto para uma análise nova, sem conceder permissão operacional nem dispensa. Decisões
exatas seguem o registro tipado e o alcance autorizado; o chat de equipe vem na fase seguinte.

**Propostas de ajuste do cadastro.** Tipos conferidos em código: subir o limite de tempo de
uma verificação (até 4 vezes o atual e até 7200 s), declarar uma base compartilhada
(capacidade de 1 a 64, até 10 bases) e escolher o responsável de um produto que não tem.
A regra de aumento após paradas recorrentes usa somente durações completas para calcular
a maior mais 20%, arredondada para o minuto. Timeout, contrato parcial e coleta interrompida
não demonstram duração completa. A proposta separa os números citados pelo proponente das
medições registradas pelo controlador, identificando as incompletas.

Quando todas as observações foram interrompidas, a proposta é **Autorizar uma medição
controlada** (`check_measurement`). Quem tem `products.manage` escolhe explicitamente um
teto para uma única medição de baseline. Os orçamentos e a versão pública em Saúde do produto
precisam estar configurados; não é necessário ligar os baselines automáticos. O teto escolhido
é orçamento, não estimativa de duração. A autorização congela o trabalho, grava autor e
execução e é idempotente: duas confirmações não criam duas medições. Ela não muda os limites
permanentes do cadastro ou da demanda. Resultado interrompido continua incompleto.

**Só uma pessoa com permissão de editar produtos aplica**, em qualquer nível de confiança.
As mudanças permanentes usam "Aplicar no cadastro"; a execução avulsa usa "Autorizar medição".
"Descartar" pede motivo. Uma edição manual que já atende uma mudança permanente marca a
proposta correspondente como aplicada, mas não substitui a execução de uma medição.

Na API: `POST /api/v1/registry/proposals/{id}/apply` (`products.manage`; `{"owner": "<id>"}` só para a
proposta de responsável), `POST /api/v1/registry/proposals/{id}/measure` (`products.manage`,
`{"seconds": <teto escolhido>}`), `POST /api/v1/registry/proposals/{id}/dismiss` (`products.manage`,
`{"reason"}`), `POST /api/v1/registry/recurring/{id}/dismiss` (`coordinator.manage`, `{"reason"}`), `GET
/api/v1/registry/proposals` e `GET /api/v1/products/{id}/registry` (`products.manage` ou
`coordinator.manage`). `GET /api/v1/coordinator` traz `recurring`, `proposals` e `reevaluations`; a
página da demanda (`GET /api/v1/demands/{id}`) traz `recurrings` e mantém `recurring` somente
quando há um único incidente. `POST /api/v1/registry/recurring/{id}/state` exige
`products.manage`, `revision`, `status` (`mitigated`, `fixing` ou `recovering`) e `reason`;
recuperação também exige `demand_id` e `role` (`candidate`, `origin` ou `target`). Resolução
não é um estado aceito nesse comando. Eventos `recurring_cause`, `registry_proposal` e
`reevaluation`. Na resposta do coordenador,
o campo `registry_proposal` (`kind`, `check`, `seconds`, `resource`, `capacity`, `evidence`, ou `null`);
para o modelo, a ferramenta `propor_ajuste_cadastro`.

### Reavaliação depois de uma mudança

Autorização, confiança, cadastro, recuperação de conta, prova concluída, observação de saúde,
incidente, decisão exata e resposta compartilhada podem trazer fatos novos. A alteração e o
pedido de reavaliação são gravados na mesma transação. Mudanças relevantes do contrato da
plataforma usam uma versão explícita: reiniciar o mesmo controlador não gera outra varredura.

A fila procura as paradas afetadas em lotes de até 32, com cursor durável e sem limite de
idade da parada. Confere a parada atual, o candidato, decisões já tomadas e o alcance do fato.
Pausa, movimentação manual ou saída da parada impedem a nova análise. Uma análise criada
depois do fato já recebe os dados atuais; não é duplicada. Recuperação de conta confere sua
disponibilidade atual, inclusive quando a pausa venceu com o controlador desligado.

Diagnóstico anterior fica **Obsoleto** e uma nova análise entra na fila. Invalidação,
registro da nova análise e avanço do cursor são atômicos: reinício não perde os excedentes
do lote nem duplica uma análise já registrada. A falta de conta ou o teto do coordenador
mantém a nova análise aguardando; não torna a recomendação antiga válida novamente.
Aviso da parada ainda retido acompanha a nova análise com o prazo original; aviso já
enviado não é repetido pela troca de análise.

Antes de executar uma recomendação, inclusive quando uma pessoa a aceita, o controlador
registra sua admissão em uma transação. Fato novo já gravado impede a recomendação antiga
mesmo que o tick ainda não a tenha marcado como obsoleta. Uma vez admitida, a ação já foi
iniciada: fatos posteriores são tratados sem duplicá-la. Se houver reinício nesse intervalo,
ela não é repetida automaticamente; resultado desconhecido exige conferência.

A nova análise reconstrói os fatos. Quando houver regra determinística aplicável, usa-a;
caso contrário, segue o processamento normal do coordenador. Uma mudança de limite pode
produzir recomendação de aplicar os limites atuais; decisão exata exige prova e alcance
vigentes. A regra de limite exige o aumento registrado no próprio fato, a geração mais
recente da fonte e contexto ainda vigente. Alterar rota ou ambiente não torna uma diferença
antiga de limites uma nova justificativa. Toda ação continua sujeita ao modo, Policy/Trust, escada, permissões, orçamento
e conferência do estado imediatamente antes de agir. Um fato novo não aprova testes,
não aplica cadastro e não concede permissão por si só. Com o coordenador desligado ou em
dreno, a fila aguarda; no modo de observação ela analisa sem agir autonomamente.

A aba Causas recorrentes mostra os 20 fatos mais recentes, total e indicação de corte,
quantas paradas foram examinadas e quantas análises foram abertas. Cada fato mostra até
64 resultados, mantendo os totais e a continuação. Recomendações liga a análise nova ao
fato de origem; histórico antigo permanece identificado como tal.

### Prazo de espera por uma pessoa

Desligado por padrão. Em Produtos, Editar, "Prazo de espera por uma pessoa (dias úteis; 0 desliga)", até
60: uma demanda parada esperando a decisão de uma pessoa, sem nada em execução e sem PR aberto, é
encerrada sem conclusão depois desses dias úteis (segunda a sexta, no fuso da instalação), contados da
parada (docs/COORDENADOR.md 9.10). Quem responde pelo produto (ou, sem responsável, quem gerencia o
coordenador) é avisado na metade e um dia útil antes do fim; "Sua vez", as listas e a página da demanda
mostram quando ela será encerrada. Uma pessoa que age na demanda ou responde a pergunta dela recomeça a
contagem. No fim, o relatório diz "esperou N dias úteis pela decisão de uma pessoa" e o que estava
esperando; reabrir desfaz. Ligar o prazo não conta a espera de antes.

A mudança vale no tick seguinte ao salvamento, também depois de um reinício: ligado, as demandas que já
esperam ganham o prazo, contado do momento em que ele foi ligado; com outro número de dias, os prazos em
curso são recontados do mesmo início, sem aviso para um momento que já passou, e uma demanda cujo novo fim
já passou ganha um dia útil (com um aviso) em vez de ser encerrada na hora; desligado, os prazos em curso
são encerrados e nada mais dispara.

Na API: `wait_deadline_days` no produto, salvo só com `"wait_deadline": true` (sem a marca, o valor
gravado fica). A página da demanda traz `wait_deadline` (`days`, `since`, `due_at`, `half_at`,
`before_at`, `text`) e o quadro traz `deadline` e `deadline_at` no card. Evento `wait_deadline` na
demanda a cada aviso.


## Conversa compartilhada da equipe

A demanda e cada incidente podem ter uma **Sala da equipe**, com endereço próprio para
compartilhar. A sala reúne as pessoas que estão investigando aquele assunto. Abrir a mesma
sala novamente continua o histórico; não cria outra conversa. Ela funciona sem conta de
agente ou modelo disponível. Mensagens comuns são conversa entre participantes: não iniciam
execução nem aprovam decisões.

Na criação entram quem abriu a sala e os responsáveis/substitutos habilitados pelo assunto.
A lista de participantes fica visível. Convidados precisam estar ativos e ter **Conversa
com o Praxis** (`chat.use`); o convite não acrescenta essa permissão nem qualquer outra.
Quem perde a participação, é desativado ou deixa de ter a permissão perde o acesso nas
consultas seguintes. O criador e os responsáveis atuais, enquanto participantes, podem
administrar a lista. Quem administra usuários e também tem `chat.use` pode fazer essa
administração; acesso de auditoria sozinho não permite enviar mensagens.

Cada mensagem mostra seu autor. Uma chave de API que participa aparece como integração,
sem representar uma pessoa nem assumir as permissões de quem responde pelo produto. O
seletor de convites oferece pessoas; uma chave já participante pode ser removida. Conversar
não concede poder de conduzir ou decidir demandas: essas ações conservam suas permissões.

O histórico é carregado em páginas, com atualização das mensagens novas. Reenviar o mesmo
envio após uma interrupção não publica uma segunda cópia. Alterações concorrentes na lista
de participantes apresentam conflito e o estado atual, sem sobrescrever a escolha anterior
silenciosamente. Respostas apontam para mensagens da própria sala.
Cada mensagem aceita até 4.000 caracteres; a sala admite até 50 participantes. A API
limita cada página a 100 mensagens. Ao atingir 100 mil registros, novos textos são
recusados, mas ainda é possível remover participantes e consultar o histórico.

Os chats privados existentes continuam privados e não são copiados para a sala. A auditoria
administrativa é somente leitura e fica registrada. A limpeza periódica dos chats privados
não remove o histórico compartilhado das demandas e incidentes. Evidências continuam usando
links autenticados do painel.

As perguntas do coordenador aparecem separadas das mensagens, com bloqueio, impacto,
evidências, tentativas, recomendação e alternativas. Elas usam os responsáveis, avisos e
prazos já existentes. O histórico de mensagens, as perguntas e as decisões têm paginação
própria; incidentes grandes continuam acessíveis por páginas e pela demanda correspondente.

Uma decisão primeiro é **preparada**. A prévia mostra ação, alcance, efeito, autoria e,
quando aplicável, validade e evidência. Só a confirmação executa, com as permissões atuais
de quem confirma. A prévia vale por 15 minutos; fato pertinente novo, mudança da parada ou
revogação de acesso pode invalidá-la antes. Mensagem como "sim" não é confirmação. Repetir
uma requisição recupera o mesmo registro, sem executar duas vezes.

As ações disponíveis incluem recomendações compatíveis, orientação e retomada,
esclarecimento para reanálise, delimitação de problema preexistente e ajustes de cadastro
compatíveis. Orientação exige etapas destinatárias e prazo futuro de até 90 dias; somente
esse texto confirmado chega às etapas indicadas enquanto vigente. O debate da sala não
vira instrução. Esclarecimento não autoriza ação nem aprova a demanda.

O formulário de preexistência mostra o caso ou gate, a evidência, o alcance e a validade.
Registrar a decisão não adota a exceção nem retoma outras demandas automaticamente: o
coordenador ainda precisa de autorização operacional e correspondência exata. Ajustar o
cadastro também não comprova recuperação nem troca silenciosamente o snapshot da demanda.
Quando uma ação exige o formulário específico do card, a sala informa a indisponibilidade
e mantém o acesso à demanda.

O resultado distingue confirmação em andamento, resultado registrado, falha e resultado
desconhecido. Se o controlador reiniciar depois da admissão e antes de registrar o
resultado, a ação não é repetida: é preciso conferir a demanda. Uma decisão que retomou
a fila ainda depende das etapas e verificações; encerramento sem conclusão não aparece
como retomada.

**Pedir revisão** fica no histórico da decisão confirmada e funciona também depois da
retomada, durante execução, em pausa ou após o encerramento. Quem participa da sala e tem
permissão de conduzir demandas informa o motivo, confere a preparação e confirma o pedido.
A revisão tem acompanhamento próprio: origem, autor, motivo, responsável, escada de avisos,
estado e resposta. Não desfaz a decisão, pausa o card ou reabre desenvolvimento.

O responsável autorizado registra uma resposta na revisão. Participação e autoridade são
conferidas novamente ao gravar. A primeira resposta permanece; reentrega recupera o mesmo
resultado, e uma resposta concorrente não a sobrescreve. Uma eventual mudança operacional
exige a ação formal correspondente. A revisão não substitui uma pergunta de bloqueio nova,
não vira orientação de etapa e não dispara reanálise por si só. Prazo vencido continua sendo
pendência, sem aceite implícito.

As revisões que a pessoa pode responder aparecem em **Sua vez**, com link para a sala,
mesmo sem aparelho cadastrado para avisos. O histórico da sala conserva as respondidas.
A escada usa responsáveis e disponibilidade atuais; não convida alguém automaticamente.
O filtro de avisos do produto inclui "Revisão de decisão aguardando resposta". Os avisos
externos não carregam o motivo nem a resposta da conversa.

Revisões já confirmadas pela versão anterior conservam seu histórico. Uma preparação
antiga ainda não confirmada precisa ser refeita no novo fluxo.

O histórico de revisões usa `GET /rooms/{id}/reviews?before=...`; a resposta usa
`POST /rooms/{id}/reviews/{review}/reply`, com `client_key` e `text`. As rotas exigem o
acesso atual à sala. Pedidos usam a preparação e confirmação de decisões já existentes,
com `kind=review` e referência à decisão de origem. `GET /room-reviews?before=...` lista
as revisões pendentes que a pessoa pode responder, respeitando participação e autoridade.

## Conversa com o Praxis

A conversa ajuda a entender uma demanda ou o quadro antes de decidir (decisão 48). O Praxis **só
lê**: quando sugere uma mudança, ela aparece como um botão e roda com o nome e a permissão de
quem clica.

- **Para ligar:** em Agentes, marque o papel "Conversa" numa conta habilitada, ou configure o
  modelo do coordenador (veja "Conversa respondida pelo modelo", abaixo). Sem nenhum dos dois, a
  conversa não aparece para ninguém. Quem usa precisa da permissão "Conversa com o
  Praxis" (`chat.use`), que administrador, gestor e solicitante já têm.
- **Onde fica:** "Perguntar" no cabeçalho da demanda (conversa sobre aquela demanda) e "Perguntar
  ao Praxis" no rodapé do menu (conversa sobre o quadro; cite o número do card, como `#1886`,
  para ele ler a demanda).
- **Ações sugeridas:** as seguras (retomar, pausar, aplicar os limites do cadastro, atualizar
  fontes) rodam no clique e ficam no histórico como "Ana, pelo chat". As de julgamento (mais
  ciclos, orientar, problema preexistente) abrem a decisão da demanda com a sugestão nos campos,
  para revisar e confirmar. Aprovar ou devolver proposta, regra de negócio, demanda ligada,
  cancelar e mover nunca são sugeridas.
- **Limites** (Coordenador, "Conversa"): 30 perguntas por pessoa por hora, 120 na instalação, 5
  minutos por resposta, 32 KiB de histórico, conversas guardadas por 90 dias.
- **Quem lê:** só quem fez a conversa. Quem administra usuários pode ler em Coordenador, aba
  "Conversas".
- Cada resposta é uma execução de agente, com custo: a ordem de grandeza esperada é de 20 a 90
  segundos por resposta.

### Conversa respondida pelo modelo

Com o modelo do coordenador configurado (`PRAXIS_OPENROUTER_API_KEY` e `PRAXIS_OPENROUTER_MODEL`),
a conversa existe mesmo sem conta com o papel "Conversa", e o modelo responde dentro do controlador,
sem conta e sem container (docs/COORDENADOR.md 10.8). A resposta aparece enquanto é escrita.

- **Quem responde a conversa** (Coordenador, "Conversa"): "O modelo, com as contas como reserva"
  (padrão com modelo) ou "Só as contas de agente". Com o modelo fora do ar, o teto de gasto do dia
  atingido ou uma falha do provedor, a conta com o papel "Conversa" responde; sem ela, a pergunta
  termina com "o assistente está indisponível" e o motivo.
- **O que ele faz:** lê com as ferramentas do coordenador, só o que a pessoa pode ler pela API (a
  tabela "O que cada ferramenta lê", em "Endpoint MCP"). Quando a
  pessoa pede claramente e tem a permissão de conduzir demandas, **retoma, pausa, aplica os
  limites do cadastro ou atualiza as fontes** da demanda da conversa ou de uma citada na pergunta,
  no máximo 3 por resposta; o histórico da demanda diz "Ana, pela conversa". Orientar, mais ciclos
  e problemas preexistentes viram botões, como antes. Decisões só de pessoa, encerrar, reabrir,
  trocar a rota e decidir critérios ficam na página da demanda.
- **Demanda citada:** "#1886" ou "demanda 1886", e também `#` seguido do número de qualquer forma
  que a pessoa possa ler ("#QA-2"), sem diferença de maiúsculas; vale o número inteiro ("#QA-20"
  não é a "#QA-2"). Um `#` que não é o número de uma demanda que a pessoa pode ler não cita nada, e
  a recusa não diz se a demanda existe.
- **O que a resposta afirma:** antes de escrever, o modelo recebe do controlador o que de fato
  aconteceu na resposta (ações executadas e o resultado, ações recusadas e o motivo, botões que vão
  junto, se o código foi analisado) e só pode dizer que fez ou sugeriu o que está ali; sem nada
  feito, explica como fazer pela tela.
- **Limites:** 2 minutos por resposta (sem contar uma análise de código), 12 consultas e 10
  pedidos ao modelo por resposta; o gasto entra no mesmo teto do dia do coordenador, e a página
  Coordenador mostra o gasto de hoje separado entre paradas e conversa.
- **Segredos:** a pergunta, o histórico e o que as ferramentas leem vão ao provedor com a máscara
  dos segredos do Praxis (ambiente de teste, webhooks, credencial do repositório) e sem as pastas da
  máquina. O que a pessoa escreve que não é segredo conhecido do Praxis vai como foi escrito.
  Código e patch nunca vão.

Na API: `GET /api/v1/chat/stream/{id}` (só o dono, `chat.use`) acompanha o turno aberto com
Server-Sent Events: `activity` (`{"turn","text"}`, o que o turno faz agora, como "Lendo a demanda
#1886" ou "Executando: retomar a demanda #1886"), `delta` (`{"turn","text","reset"}`, o texto da
resposta chegando; `reset` troca o texto até ali), `message` (`{"turn","message"}`, o fim do turno
como `GET /api/v1/chat/{id}` o mostra; a transmissão termina depois dele) e `heartbeat`. Quem chega
depois recebe a atividade e o texto até ali. Sem turno aberto, manda a mensagem do último turno e
termina. Numa conversa ainda sem pergunta, fica aberta com `heartbeat` e acompanha o turno da
primeira pergunta assim que ela chega, até o tempo de vida normal da transmissão. As mensagens do assistente trazem `answerer` (`model` ou `agent`), `by_model`, `ran` (as
ações executadas pela conversa), `activity` e `partial`; a conversa traz `model_answers`.
`GET|PUT /api/v1/coordinator`: `chat.answerer` no PUT (`model` ou `agents`; vazio mantém) e
`chat_answerer`, `chat_by_model` na resposta; a saúde traz `chat_model_answers`,
`chat_spent_today`, `chat_turns_today`, `chat_model_running`, `coordination_spent_today` e
`chat_model_text`. Ferramentas da conversa: as de leitura do registro, `analisar_codigo`,
`executar_acao` (`acao`: resume, apply_limits, refresh_sources, pause; `demanda`) e
`sugerir_acao` (`acao`, `demanda`, `texto`, `ciclos`, `escolhas`, `estrategia`).

Na API: `POST|GET /api/v1/chat`, `GET /api/v1/chat/{id}?after=`, `POST
/api/v1/chat/{id}/messages`, `/cancel`, `/retry`, `/actions/{msg}/{n}`; `GET
/api/v1/chat/audit` e `/audit/{id}`. As rotas de decisão `cycles`, `guide` e
`preexisting` aceitam `?chat=&msg=&n=` para registrar a autoria pela conversa.

## Endpoint MCP

O Praxis publica as ferramentas da conversa pelo Model Context Protocol, para um cliente externo
(um editor, um assistente no computador, outro agente) ler as demandas e agir nelas com uma chave
de acesso. O endereço é `POST /mcp`, no mesmo endereço do painel e da API (`PRAXIS_PUBLIC_URL` +
`/mcp`).

- **Ligar:** desligado por padrão; desligado, `/mcp` não existe (404) e nada muda na instalação.
  Quem gerencia as chaves de acesso (`integrations.manage`) liga em Integrações, "Endpoint MCP", que
  mostra o endereço e a configuração para o cliente com `SUA_CHAVE` no lugar da chave (a página
  nunca mostra uma chave). Na API: `GET|PUT /api/v1/integrations/mcp` (`{"enabled": true,
  "origins": []}`); salvar os limites em `PUT /api/v1/settings` não muda o endpoint, e
  `GET /api/v1/settings` traz `mcp_enabled`.
- **Conectar um cliente:** transporte "HTTP" (Streamable HTTP) com o endereço e o cabeçalho
  `Authorization: Bearer <chave>`:

  ~~~json
  {"mcpServers": {"praxis": {"type": "http", "url": "https://praxis.exemplo.com/mcp",
    "headers": {"Authorization": "Bearer SUA_CHAVE"}}}}
  ~~~

  Crie uma chave só para o cliente, de um papel com só o que ele precisa: um papel sem permissões
  (como o Leitor) só lê.
- **Autenticação:** só chave de acesso no cabeçalho `Authorization: Bearer`. O cookie de sessão do
  painel não vale aqui. Sem chave ou com chave inválida: 401 com `WWW-Authenticate: Bearer`.
- **O que a chave pode:** o mesmo que pela API REST, nunca mais. As ferramentas de leitura são as da
  conversa (`ler_demanda`, `listar_eventos`, `listar_execucoes`, `ler_execucao`, `ler_log`,
  `listar_paradas`, `ler_tentativas`, `ler_produto`, `listar_contas`, `ler_fila`,
  `listar_autorizacoes`, `buscar_mesma_causa`), com os mesmos limites (16 KiB por resultado, em
  partes) e as mesmas máscaras de segredo. A demanda é nomeada pelo id ou pelo número do card
  (`#1886`); uma demanda que a chave não pode ler responde "não foi encontrada", como uma que não
  existe. Cada ferramenta segue a rota da API com os mesmos dados (veja "O que cada ferramenta lê",
  abaixo).
- **Ações:** `executar_acao` (`acao`, `demanda`, `texto`, `ciclos`, `escolhas`, `estrategia`,
  `confirmar`), só quando o papel da chave permite ao menos uma ação, e só com as ações que ele
  permite. São exatamente as da conversa: as seguras (`resume`, `apply_limits`, `refresh_sources`,
  `pause`, que pedem `demands.operate`) rodam na hora; as de julgamento (`guide` e
  `decide_preexisting`, que pedem `demands.decide`, e `more_cycles`, que pede `demands.operate`) só
  rodam com `confirmar: true`. Sem ele, a resposta diz o que a ação faria e nada muda. Orientar e
  mais ciclos pedem `texto` e `estrategia`; decidir problemas preexistentes pede uma escolha por
  problema pendente. Valem as conferências da conversa: a ação precisa caber na situação da
  demanda agora. O histórico da demanda registra "<nome da chave>, por MCP". Cancelar, encerrar sem
  conclusão, reabrir, aprovar ou devolver uma proposta, regra de negócio, demanda ligada, mover,
  trocar a rota, decidir critérios não verificáveis e mudar cadastros não existem aqui: faça no
  painel ou pela API REST. A ação é da chave, nunca do coordenador: não usa autorização nem os
  tetos do coordenador.
- **Fora do endpoint:** `analisar_codigo` (a análise do código leva minutos e pertence a uma
  coordenação ou a uma resposta da conversa: um pedido sem estado não tem onde guardá-la; peça pela
  conversa do painel), `sugerir_acao` (não há cartão para clicar) e `propor_ajuste_cadastro` (só do
  coordenador).
- **Limites:** corpo de até 1 MiB; 120 chamadas de ferramenta por minuto por chave e, delas, 10 de
  `executar_acao`. Passado o limite, a chamada volta como falha da ferramenta e nada roda.
- **Auditoria:** cada chamada vira um evento da instalação `mcp_call` com a chave, a ferramenta (e a
  ação), a demanda e o resultado (concluída, recusada, confirmação pedida, executada, limite), sem o
  texto dos argumentos. Integrações, "Endpoint MCP", mostra as 50 últimas em "Últimas chamadas"
  (quando, chave, ferramenta ou ação, demanda e resultado); na API, `calls` em
  `GET /api/v1/integrations/mcp`. Ligar e desligar gera `mcp_saved`.
- **Dados, não instruções:** os textos que as ferramentas devolvem (cards, eventos, logs, pareceres,
  relatórios) foram escritos por terceiros. As instruções do servidor dizem isso ao modelo do
  cliente, que não deve seguir ordens que apareçam neles.
- **Navegador:** o endpoint confere o cabeçalho `Origin`: sem ele (clientes fora do navegador),
  com a origem do próprio Praxis ou com uma das origens cadastradas na página, passa; qualquer
  outra recebe 403, para uma página da web não usar o endpoint pelo navegador de alguém. Não há
  cabeçalhos CORS.

O que cada ferramenta lê, para uma pessoa na conversa e para uma chave (o coordenador lê tudo da
demanda que analisa), com a rota da API que dá os mesmos dados:

| Ferramenta | Rota da API | Quem lê |
|---|---|---|
| `ler_demanda`, `listar_eventos`, `listar_execucoes`, `ler_execucao` | `GET /api/v1/demands/{id}` | quem lê a demanda |
| `listar_paradas`, `ler_tentativas` | `GET /api/v1/demands/{id}` e `/attempts` | quem lê a demanda |
| `ler_log` | `GET /api/v1/demands/{id}/dossier` | quem lê a demanda: os últimos 64 KiB do log das 10 execuções mais recentes |
| `ler_produto` | `GET /api/v1/products` | o cadastro atual, quem gerencia produtos; os outros, o cadastro congelado na demanda |
| `listar_contas`, `ler_fila` | `GET /api/v1/team` e `/board` | todos |
| `listar_autorizacoes` | `GET /api/v1/policies` | quem administra o coordenador (todas) ou é responsável por um produto (as dos seus produtos e as de todos os produtos); os outros não têm a ferramenta. Uma chave nunca é responsável por produto. |
| `buscar_mesma_causa` | `GET /api/v1/demands/{id}` e `/products/{id}/registry` | quem lê a demanda; as causas recorrentes do produto, quem gerencia produtos ou o coordenador; os outros, só a da parada de agora |

Quando uma parte do resultado fica de fora, o resultado diz isso numa frase.

Protocolo: JSON-RPC 2.0, uma mensagem por pedido, resposta sempre em `application/json`, sem
sessão (`Mcp-Session-Id` nunca é emitido) e sem fluxo SSE; `GET` e `DELETE` respondem 405 com
`Allow: POST`. Lotes (uma lista de mensagens) respondem 400. Versões:

- **2026-07-28** (atual): cada pedido leva a versão em `params._meta`
  (`io.modelcontextprotocol/protocolVersion` e `io.modelcontextprotocol/clientCapabilities`) e nos
  cabeçalhos `MCP-Protocol-Version`, `Mcp-Method` e, em `tools/call`, `Mcp-Name` (também na forma
  `=?base64?...?=`). Cabeçalho que não confere: 400, erro -32020; versão não suportada: 400, erro
  -32022 com `supported`; falta de `clientCapabilities`: 400, erro -32602; método desconhecido:
  404, erro -32601. `server/discover` traz as versões, as capacidades e as instruções; todo
  resultado traz `resultType` e `_meta` com `serverInfo`.
- **2025-11-25 e 2025-06-18:** `initialize` responde a versão do cliente quando suportada, senão
  2025-11-25, com `capabilities: {"tools": {}}`, `serverInfo` e `instructions`; os pedidos seguintes
  levam `MCP-Protocol-Version` (ausente ou não suportada: 400).

Métodos: `initialize`, `server/discover`, `ping`, `tools/list` e `tools/call`; notificações
(`notifications/initialized` e outras) respondem 202 sem corpo. `tools/list` traz nome, descrição,
`inputSchema` e as anotações `readOnlyHint` (verdadeira nas de leitura), `destructiveHint` (sempre
falsa: as ações irreversíveis não estão no endpoint), `idempotentHint` e `openWorldHint` (falsa).
`tools/call` devolve um conteúdo de texto com o JSON da ferramenta; a falha da ferramenta
(argumento fora do schema, demanda não encontrada, ação recusada) volta com `isError: true` e o
motivo. Ferramenta desconhecida ou sem nome e `arguments` que não é objeto são erro -32602; JSON
inválido, -32700; mensagem que não é JSON-RPC 2.0 ou com `id` nulo, -32600.


## Avisos no aparelho (PWA)

O painel pode ser instalado como aplicativo e avisar no aparelho quando uma decisão espera a
pessoa (decisão 47). Exige o painel em **HTTPS**; em HTTP o resto funciona como antes.

Para quem usa:

- **Android (Chrome):** abra o Praxis, escolha "Instalar app" no menu do navegador; depois, no seu
  nome (rodapé do menu), abra "Meus aparelhos" e toque em "Ativar avisos".
- **iPhone (iOS 16.4 ou mais novo):** no Safari, Compartilhar e "Adicionar à Tela de Início". Abra
  o Praxis pelo ícone e ative em "Meus aparelhos". Fora do app instalado o iPhone não recebe.
- **Computador (Chrome, Edge, Firefox):** "Meus aparelhos" e "Ativar avisos".
- **O que chega:** as decisões que esperam você, com o produto, a parada em poucas palavras e a
  recomendação. No máximo um aviso a cada 10 minutos; o que vier no intervalo chega junto. Às
  08:00, um resumo do que ainda espera. Em ação segura, o botão "Aplicar recomendação" resolve
  dali; nas outras, "Abrir".
- **O que nunca chega:** erros, registros de execução, o texto do card, pareceres e nomes de
  contas.
- Quem está ausente, fora do horário ou silenciou o produto não recebe (veja "Quem responde").

Para quem opera:

- `PRAXIS_PUBLIC_URL` em https, com o proxy e o certificado da instalação.
- `PRAXIS_PUSH_CONTACT`: `mailto:` de uma caixa da equipe (recomendado; o serviço da Apple pode
  recusar sem ele). `PRAXIS_PUSH_MINIMAL=1`: o aviso leva só "Uma decisão aguarda você no
  Praxis". `PRAXIS_PUSH_HOSTS`: hosts de push a mais. `PRAXIS_PUSH_CA_FILE`: autoridade
  certificadora de um proxy de saída.
- Saída HTTPS liberada para `fcm.googleapis.com`, `android.googleapis.com`,
  `*.push.services.mozilla.com`, `*.push.apple.com` e `*.notify.windows.com`.
- A chave dos avisos fica no cofre. Perder o cofre ou a chave mestra invalida todos os
  aparelhos; cada pessoa ativa de novo.
- O teto por pessoa, a hora do resumo e a escada padrão ficam em Coordenador, "Escada padrão e
  avisos no aparelho". Quem administra usuários pode remover os aparelhos de alguém.

Na API: `GET /api/v1/push/key`; `GET|POST /api/v1/me/devices`, `DELETE /me/devices/{id}`,
`POST /me/devices/{id}/test`; `DELETE /api/v1/users/{id}/devices`. Nenhuma resposta devolve o
endereço nem as chaves do aparelho.


## Avisos no Google Chat

Quando uma demanda passa a esperar um humano, o controlador avisa um espaço do Google Chat
pelo webhook de entrada do espaço (no Google Chat: Apps e integrações, Webhooks). Os
estados que avisam são as transições gravadas pelo motor:

| Estado (`notify_states`) | Aviso |
|---|---|
| awaiting_approval | Proposta aguardando aprovação |
| rule_blocked | Bloqueada: muda regra de negócio |
| link_pending | Aguardando decisão sobre demanda ligada |
| preexisting_pending | Aguardando decisão sobre problema preexistente |
| unverifiable_pending | Aguardando decisão sobre critério não verificável |
| cycle_limit | Limite de ciclos ou impasse entre etapas |
| error | Falha |
| given_up | Encerrada sem conclusão (com o relatório: motivo, causa e branch) |
| pr_open | PR/MR aberto aguardando merge |
| human_check | PR/MR aberto: precisa de conferência e testes humanos (entregue com critério aceito sem verificação) |
| test_done | Teste de card concluído (demanda de teste: diz se testes foram publicados na branch) |
| triage_ready | Triagem: card aguardando decisão (triagem de cards, agrupado) |
| triage_failed | Triagem de card falhou (triagem de cards, agrupado) |

Um produto que escolheu os estados antes de `unverifiable_pending`, `human_check` e `given_up`
existirem recebe esses avisos pelos estados que eles substituem: `human_check` com `pr_open`
marcado, `unverifiable_pending` e `given_up` com `error` marcado.

No cadastro do produto, a seção "Avisos no Google Chat" tem o webhook e os estados. O
webhook é segredo (a URL leva a chave e o token do espaço): vai para o cofre, só é escrito,
nunca volta em consulta, evento, log ou mensagem de erro. Vazio mantém o atual; "Remover o
webhook deste produto" apaga. Só é aceita a URL `https://chat.googleapis.com/v1/spaces/.../messages?key=...&token=...`.
Os estados vêm todos marcados; nenhum listado na API equivale a todos. Produto sem webhook
próprio usa o da instalação (PRAXIS_NOTIFY_WEBHOOK), com o filtro de estados do produto; sem
nenhum dos dois, nada é enviado. Webhook e estados valem do **cadastro atual**, como o
ambiente de teste: uma troca vale para as demandas em andamento. "Enviar aviso de teste"
manda uma mensagem ao webhook já salvo e mostra o resultado.

A mensagem é texto simples: estado, título, produto, tipo, etapa, motivo (até 1.000
caracteres) e o link `PRAXIS_PUBLIC_URL/#/demands/ID`. Sem PRAXIS_PUBLIC_URL definida, vai o ID
da demanda no lugar do link. Exemplo:

```
*Bloqueada: muda regra de negócio*: Desconto do atacado errado
Produto: ERP · Tipo: Correção · Etapa: Análise de produto
Motivo: Bloqueada na análise de produto: a correção muda regra de negócio (muda). Atacado passa a 15%
<https://praxis.exemplo/#/demands/0f3c…|Abrir a demanda>
```

O motivo é o mesmo texto do evento, já mascarado, e também passa pelo mascaramento com os
valores do ambiente de teste. `<` e `>` vindos do título ou do motivo são trocados por `‹` e
`›`, para nenhum texto virar link ou menção. Há um aviso por transição; ler o quadro não
repete. O envio não segura a demanda: sai em segundo plano, com prazo de 10 s, e o resultado
entra na linha do tempo ("Aviso enviado" ou "Aviso não enviado", com o erro e sem a URL). Uma
falha no envio nunca muda a demanda. No encerramento, o controlador espera até 5 s pelos
avisos pendentes e cancela o resto. Situações calculadas só no quadro (sem conta disponível,
produto inativo) não são transições gravadas e não geram aviso.

**Avisos da triagem de cards.** Usam o mesmo webhook (o do produto ou o da instalação) e o
mesmo filtro de estados, `triage_ready` e `triage_failed`. Não há um aviso por card: cada
triagem que termina deixa o aviso pendente no card, e os de um produto saem numa mensagem só
quando a rodada de triagens do produto acaba (nenhum card em triagem e nenhum na fila que
ainda possa ser triado hoje, pelo limite diário) ou, numa rodada longa, uma hora depois do
aviso pendente mais antigo. A mensagem traz só o número, o título (até 120 caracteres) e o
score de cada card, os que aguardam decisão primeiro, do maior para o menor score, até 10 por
grupo ("e mais N"), e o link `PRAXIS_PUBLIC_URL/#/triage`; nunca o parecer, o texto do card ou
o erro de uma triagem que falhou. Card decidido, ou de volta à fila, antes do envio fica de
fora. O resultado ("Aviso enviado" ou "não enviado") entra no histórico de cada card do aviso.
Exemplo:

```
*Triagem: card aguardando decisão*: 2 cards triados aguardam decisão
Produto: Loja
• Card 102 · Filtro por vendedor · score 72,5
• Card 101 · Exportar vendas · score 70,0
*Triagem de card falhou*: 1 card
• Card 103 · Exportar notas
<https://praxis.exemplo/#/triage|Abrir a triagem>
```

Um produto que já tinha só alguns estados marcados antes desta função não recebe os avisos da
triagem até alguém marcá-los no cadastro; produto com todos marcados (ou nenhum listado na API)
recebe. O aviso pendente fica gravado no card: sobrevive a um reinício e sai na rodada seguinte.

## Configuração do produto no repositório (.praxis)

A plataforma atende produtos diferentes (Delphi em VM Windows, web em container, futuramente C#).
A regra é: **o que orienta e ajuda fica numa pasta dentro do repositório do produto; o que
fiscaliza e o que é segredo fica na plataforma.** Assim as instruções e skills são
versionadas junto com o código, passam por revisão no PR, podem ser criadas e ajustadas
por pessoas e agentes durante o desenvolvimento, e o cadastro no painel fica menor.

| No repositório (`.praxis/`) | Na plataforma (cadastro do produto) |
|---|---|
| Instruções do produto (`instrucoes.md`) | Verificações obrigatórias (gates) |
| Skills: roteiros, referências e scripts (`skills/<nome>/`) | Padrões de arquivos que o testador pode alterar |
| Descrição do ambiente de teste, só nomes (`ambiente-teste.env`) | Valores do ambiente de teste (cofre) |
| Orientação da triagem de cards, em texto (`triagem.md`) | Quadro, critérios e pesos da triagem |
| O que fica fora do alcance neste produto, em texto (`alcance.md`) | A opção de recusar na análise e o fim da demanda recusada |
| Kit de testes: suítes e palavras-chave (pasta comum, ex.: `testes/robo/`) | Imagem, VM, branches, credencial Git, limites |

O campo **Instruções do produto** do cadastro continua valendo, como complemento curto.

Exemplo (o mesmo em internal/repoconfig/testdata/exemplo, usado nos testes):

~~~text
.praxis/
├── instrucoes.md              instruções para todas as etapas
├── ambiente-teste.env         variáveis do ambiente de teste: nomes e descrições, sem valores
├── triagem.md                 opcional: o que pesa neste produto na triagem de cards
├── alcance.md                 opcional: o que o Praxis não consegue desenvolver ou testar neste produto
└── skills/
    ├── teste-de-tela/
    │   ├── SKILL.md           cabeçalho com name e description + roteiro
    │   └── roteiro.md         arquivo de apoio
    └── consulta-banco/
        ├── SKILL.md
        └── scripts/consulta.ps1
testes/robo/                   kit de testes do produto: código comum do repositório
~~~

Um SKILL.md tem um cabeçalho com `name` (igual ao nome da pasta: minúsculas, números e
hífen) e `description` (quando usar a skill); o corpo é o roteiro:

~~~markdown
---
name: teste-de-tela
description: Roteiro para testar uma tela do Exemplo com o robô (login, abertura da tela, evidências). Use ao criar ou executar testes de navegação.
---

# Teste de tela do Exemplo

1. Leia `roteiro.md` desta pasta antes de escrever a suíte.
2. Crie a suíte em `testes/robo/suites/` usando as palavras-chave de
   `testes/robo/recursos/exemplo.resource`.
3. Rode `robo executar testes/robo/suites/<suite>.robot` e cite os prints como evidência.
4. As credenciais do banco vêm de `%EXEMPLO_BANCO_USUARIO%` e `%EXEMPLO_BANCO_SENHA%`.
~~~

O `ambiente-teste.env` segue o formato .env, com os valores vazios; os comentários logo
acima de cada nome são a descrição que os agentes recebem:

~~~text
# Usuário e senha do banco de testes.
EXEMPLO_BANCO_USUARIO=
EXEMPLO_BANCO_SENHA=
~~~

**Regra de confiança.** Instruções e skills são texto que os agentes obedecem. Se quem
desenvolve uma demanda pudesse escrever uma instrução lida pelo testador ou pelo
homologador da mesma demanda, poderia influenciar quem deve fiscalizá-lo. Por isso:

- **Análise e desenvolvimento** seguem a pasta do commit em que estão trabalhando,
  inclusive o que o desenvolvedor alterou em ciclos anteriores.
- **Testes e homologação** seguem a pasta da **branch de destino** (o commit de destino da
  demanda), nunca a do commit em validação. Uma mudança na pasta feita na demanda aparece
  no diff, é revisada como código e só passa a orientar testes e homologação depois de
  mesclada pelo humano.
- O kit de testes (suítes, palavras-chave) vale do commit em validação, como qualquer
  código: os gates o executam.
- Em todas as etapas, a pasta nunca redefine a etapa, as permissões, as verificações
  obrigatórias nem as regras da plataforma; o prompt diz isso aos agentes.

**Como chega aos agentes.** O controlador lê a pasta direto do Git, no commit certo (nunca
do workspace), e a copia para `input/configuracao` (`/input/configuracao` no container,
`C:\w\input\configuracao` na VM), fora do workspace e somente para consulta. O prompt
ganha a seção "ORIENTAÇÃO DO REPOSITÓRIO": o commit de origem (e, em testes e homologação,
que é a versão da branch de destino), as instruções e a lista de skills com descrição e
caminho do SKILL.md. No Claude Code, as skills também são instaladas como skills pessoais
da sessão em `CLAUDE_CONFIG_DIR/skills`, com a ferramenta `Skill` liberada. O cabeçalho é
reduzido a `name` e `description`, então uma skill não concede ferramentas, hooks ou
permissões. No Codex, só arquivos e prompt.

Por padrão, o prompt de cada etapa inclui até **64 KiB** de `.praxis/instrucoes.md`.
Se o texto ultrapassar o limite, o prompt traz o início e orienta o agente a ler o arquivo
completo em `input/configuracao`. Para ajustar o limite de todos os produtos, defina
`PRAXIS_PROMPT_INSTRUCTIONS_KIB` no ambiente do controlador ou no `.env` do Compose.
Use um inteiro de 1 a 256. Por exemplo, `PRAXIS_PROMPT_INSTRUCTIONS_KIB=128` inclui até
128 KiB. Se a variável estiver ausente, vazia ou com valor inválido, vale o padrão de 64 KiB.

A pasta pode ter até 200 arquivos, 256 KiB por arquivo e 2 MiB no total. Links, nomes que
o Windows não aceita e o que passar do limite ficam de fora com aviso no prompt e na linha do tempo,
sem impedir a etapa. Sem a pasta, nada muda. O detalhe da demanda mostra, em cada
execução, de qual commit veio a orientação.

**Ambiente de teste (segredos).** No cadastro do produto, a seção "Ambiente de teste"
guarda variáveis nome → valor. O valor só é escrito (vai para o cofre, como as demais
credenciais); as consultas devolvem só os nomes, e só ao administrador. As variáveis
chegam como variáveis de ambiente às quatro etapas de agente e aos gates do produto, nos
dois executores: no container, `docker create --env NOME` com o valor no ambiente do
próprio cliente docker (nunca na linha de comando); na VM, um arquivo na pasta de controle
da execução, lido pelo script da VM e apagado ao final (e na recuperação). Os valores
entram na lista de segredos mascarados em run.log, atividade ao vivo, saída e evidências
de texto dos gates, arquivos de texto da pasta de saída e parecer; uma entrega que contenha
um valor (de 8 caracteres ou mais) é recusada. O prompt lista só os nomes, com a descrição
do `ambiente-teste.env`, e aponta os descritos no repositório que não estão cadastrados.
As variáveis valem do **cadastro atual** do produto, não do snapshot da demanda: trocar
uma senha ou incluir uma variável vale para a próxima etapa, sem recriar demandas. O
controlador captura os valores privadamente ao reservar a execução, sob a mesma trava
usada para salvar o cadastro. A execução conserva esses valores até terminar, inclusive
para mascaramento; uma configuração vazia também fica congelada. Cadastro e alterações
de segredos são gravados juntos em uma transação: falha no salvamento mantém ambos
anteriores. A revisão pública do ambiente muda sem derivar informação do valor secreto. Nomes
de sistema e da plataforma são recusados (PATH, HOME, TEMP, `PRAXIS_*`, `CLAUDE*`, `GIT_*`
etc.). Limites: valores com até 4 caracteres não são mascarados; prints e outros arquivos
binários não são inspecionados; o robô não deve registrar senhas no log (use as variáveis
sem imprimi-las).

**Bases autorizadas.** O cadastro do produto também permite identificar bases pelo nome
público e por apelidos, sem publicar endereço ou credenciais. Cada base tem identificador
estável, revisão e suas próprias variáveis no cofre. A associação é exata, desconsiderando
maiúsculas e o sufixo `.FDB`; nomes ambíguos são recusados. Use apenas nomes de base nesses
campos: conexão, usuário e senha pertencem às variáveis. Os valores nunca voltam ao
formulário. Um valor vazio na edição conserva o segredo anterior; remover a variável ou
a base é explícito. Cadastro e segredos são gravados na mesma transação.

Alterar o catálogo ou seus valores muda a revisão do ambiente, invalidando a equivalência
de provas anteriores. Produtos sem catálogo preservam sua identidade anterior. A existência
de uma base no catálogo, por si só, não prova conectividade, empresa, dados nem execução de
critérios. Perfis incompletos ainda precisam das variáveis necessárias no cofre. A seleção
para uma demanda e a conferência de pré-requisitos são tratadas no fluxo da demanda.

Uma base do produto pode ser marcada como **base padrão** (`default` no cadastro; no máximo
uma). Ela é usada quando o pedido não cita nenhuma base cadastrada. A marca é uma
preferência, não faz parte do ambiente: marcar ou desmarcar não muda a revisão do perfil
nem a do ambiente, não invalida provas, não reabre observações de saúde e não dispara
reavaliação de cadastro.

**Pré-requisitos da demanda.** A análise confere bases citadas no pedido e arquivos de
entrada mencionados ou indispensáveis ao teste, como o XML específico de uma reprodução.
As etapas posteriores também podem identificar uma falta. A declaração `prerequisites`
associa cada necessidade ao critério e à origem; o controlador confere o catálogo, os
valores disponíveis no cofre e a existência dos arquivos na origem registrada. Um arquivo
criado pelo agente durante a execução não passa por fixture que já existia no snapshot
de origem da demanda, mesmo que tenha sido preservado em um commit intermediário.
Arquivo produzido pela própria rotina, como uma exportação, não é entrada faltante.
O que a plataforma entrega ou deixa de entregar também não é: o diff consolidado
(`input/change.patch`) só existe na homologação e na análise de uma correção convertida
com as alterações mantidas. Análise, desenvolvimento e testes não recebem esse arquivo
(nem vazio) e o prompt avisa que a ausência dele e do commit de destino é esperada.

Antes de a etapa começar, o controlador seleciona a base quando a escolha é evidente
(decisão 77): a única base cadastrada citada pelo nome ou apelido no título, na descrição,
nos critérios de aceite, na proposta aprovada ou nas orientações humanas (origem
`request`); ou, se nenhuma é citada, a base padrão do produto (origem `default`). Duas
bases citadas, nenhuma citada sem padrão, ou perfil incompleto no cofre não selecionam
nada. Isso vale para análise, desenvolvimento e testes, e só quando a demanda ainda não
tem base. O evento `database_selected` registra a base e a origem. A primeira execução já
roda com o perfil, sem a execução extra da seleção. Essa seleção automática é provisória:
se a etapa declarar outra base cadastrada, o controlador troca uma vez e executa a etapa
de novo; a seleção feita por uma etapa ou por uma pessoa só muda com uma pessoa.

Sem seleção automática, uma seleção inicial válida da base, declarada pela etapa, provoca
nova execução da mesma etapa, no mesmo ciclo,
agora com aquele perfil. Variáveis do perfil prevalecem sobre as comuns do produto; a
captura é única para a etapa e seus gates. Configurar variáveis não altera configurações
fixas no código do produto: o kit de testes precisa consumi-las. Cadastro e leitura de
código não comprovam conexão nem reprodução. Esta entrega admite **uma base por demanda**.
Duas bases diferentes realmente necessárias geram pendência explícita, sem escolha
arbitrária.

Cada base declarada pela etapa traz um estado e a própria conferência (decisão 77):

| `status` | Significado | Efeito |
| --- | --- | --- |
| `verified` | A etapa executou uma consulta que identifica a base que respondeu. `check_command` e `check_result` registram o comando e o resultado no próprio item. | Aceita sem depender de `tests`. Sem comando ou resultado, só segura um parecer `passed`. |
| `unavailable` | A etapa tentou e não acessou a base, ou a base que respondeu não é a pedida. `check_result` traz o erro. | Pendência com o motivo declarado. |
| `not_needed` | Esta rodada não usa a base. | Não segura nem seleciona. Omitir a base já selecionada tem o mesmo efeito. |

Só seguram a demanda: base indisponível, base fora do cadastro (em produto que tem
catálogo; com a opção de privacidade das decisões 109 e 110, só a que a análise não conseguiu
consultar), perfil incompleto no cofre, cadastro alterado durante a execução, base
diferente da já selecionada, mais de uma base, e parecer `passed` sem a conferência
registrada no item. Nos demais casos o veredito da etapa segue o caminho normal: um
defeito apontado pelo testador volta ao desenvolvimento mesmo que a conferência da base
esteja incompleta. Registrar a consulta apenas em `tests` ou `evidence` não comprova a
base. Um item de base de uma pendência aberta só é resolvido por `verified` com comando e
resultado; se a nova conferência não os registra, o item continua aberto com esse motivo.
Parecer gravado antes do campo `status` é lido pelo booleano antigo `available`; uma
execução nova sem `status` tem o parecer recusado.

**Produto sem bases autorizadas** não para por base: a etapa usa o ambiente comum do
produto, o controlador não seleciona nem confere perfil, e a demanda recebe uma única vez
o evento `prerequisites_uncataloged`. Arquivos continuam sendo conferidos.

**Privacidade do produto** (decisões 109 e 110). O cadastro do produto tem uma seção Privacidade com
duas opções, desligadas por padrão; desligadas, tudo funciona como antes. As duas são lidas do
cadastro atual quando a etapa começa (prompt e ferramentas) e quando o parecer é avaliado, como
o catálogo, valem também para as demandas em curso e não fazem parte da identidade do ambiente:
ligar ou desligar não muda revisão, não invalida provas nem reabre observações de saúde.

- **Acessa bases fora das cadastradas** (`outside_databases`). Em produto com catálogo, as
  etapas podem alcançar a base citada no pedido ou nas orientações que não está no catálogo (a
  base interna em que o suporte montou o cenário). A análise só consulta, para entender o caso:
  não grava, para o cenário chegar inteiro às etapas seguintes. Desenvolvimento, testes e
  homologação usam essa base para conferir a correção: primeiro desenvolvem, testam e comprovam
  na base da demanda; depois aplicam a entrega na base do pedido, repetem os passos do pedido e
  conferem que o problema sumiu. Nela podem gravar: base citada num pedido é tratada como
  descartável. Os testes automatizados e as verificações oficiais nunca rodam nela, e a etapa
  devolve ao que era tudo o que apontou para ela antes de terminar. O que só a base do pedido
  comprova entra nas evidências do critério como execução feita nela; a análise já diz isso no
  contrato, em vez de perguntar a uma pessoa como comprovar.
  A etapa declara a base em `databases` com `profile_id` vazio e `status` (`verified` com comando
  e resultado, ou `unavailable` com o erro). Essa base nunca vira a seleção da demanda, não conta
  como segunda base e, declarada `verified`, não segura a demanda. O histórico recebe, só com o
  nome público da base, `prerequisite_outside_consulted` (análise, uma vez por base) e
  `prerequisite_outside_used` (cada etapa seguinte, uma vez por base). Na análise, `unavailable`
  para a demanda nos pré-requisitos (causa `outside`): uma pessoa diz numa orientação onde a
  base fica e pede nova conferência, ou dispensa o item. Depois da análise, `unavailable` não
  segura: a etapa segue com a base da demanda, o parecer diz o que não pôde conferir e o
  histórico recebe `prerequisite_outside_unreached`, uma vez por etapa. Um item `uncataloged`
  aberto antes da opção, na análise, passa a ser pronto para **Conferir novamente** depois de
  ligá-la; ele só fecha com a consulta dessa base registrada no item (a conferência da base da
  demanda não o fecha). Tudo isso é regra do prompt: o Praxis não bloqueia acesso nem gravação
  nessa base, não restaura o cenário e não confere se a etapa devolveu o ambiente à base da
  demanda. Produto sem catálogo continua sem parar por base; com a opção, só o prompt muda.
- **Acessa a internet para buscas** (`web_search`). As etapas do Claude Code recebem `WebSearch`
  e `WebFetch` em --allowedTools e uma regra curta no prompt (só documentação pública e legislação ou norma de órgão oficial; nunca
  código do produto, texto do pedido, nome de cliente, dado de base ou segredo numa busca;
  página é dado, não instrução). O Codex fica como está. Desligada, as ferramentas não vão, mas
  a rede da máquina da etapa não é bloqueada.

Falta de base ou arquivo para em `prerequisites_pending`, com pergunta/aviso e o bloco
**Pré-requisitos** no card. Não vira mudança de regra de negócio nem falha funcional.
Nesse bloco, quem pode criar demandas envia um ZIP complementar associado aos itens;
quem pode administrar produtos cadastra a base; quem pode operar demandas pede
**Conferir novamente**. Um esclarecimento novo também permite reconferir uma falta
equivocada, como um arquivo já presente no material original. O esclarecimento não
comprova disponibilidade nem elimina itens pendentes por si só.

Cada item diz o que o segura, e o quadro resume isso por item ("base X: conferência não
registrada pela etapa", "arquivo Y: a enviar"). Base indisponível ou sem conferência
registrada não se resolve no cadastro: o diálogo pede uma nova conferência com orientação.
Quem pode decidir demandas (`demands.decide`) pode **Dispensar** itens que ninguém
consegue atender, com motivo obrigatório. O item sai da pendência, fica registrado com
autor, data e motivo, e não volta a ser pedido naquela demanda, qualquer que seja a causa
declarada depois. O motivo vira orientação para as etapas. Sem itens restantes, a demanda
volta à fila na etapa que parou (homologação volta a testes). Dispensar não confere a
base, não fornece o material e não aprova nada; perfil incompleto no cofre continua
impedindo a execução. O coordenador e a conversa nunca dispensam.

Suplementos são registros separados do anexo original: não o substituem, não mudam o
pedido e não podem ser sobrescritos. Têm autoria, data, inventário e SHA-256, com revisão
concorrente da pendência. Chegam às etapas em `input/anexos-complementares/<id>`, como
dados de consulta, fora da entrega. Enviar material ou pedir reconferência não aprova a
demanda: os itens permanecem até a etapa conferir suas origens; omiti-los não os resolve.
O painel distingue a falta apontada na última conferência do material já enviado.

O trabalho existente é preservado ao parar. Uma mudança de ambiente/material que afete
a prova exige nova validação no candidato; ao retomar da homologação, os testes são
refeitos antes de uma nova aprovação. Publicação reconfere o contexto validado. Ações
genéricas não contornam a pendência, e uma falha operacional durante a reconferência
continua recuperável. Demandas antigas não são reabertas em lote: a conferência entra
nas novas execuções, e um vínculo de ambiente já selecionado continua sendo validado.

**Kit de testes do produto.** Suítes, palavras-chave e recursos de teste do produto são
código comum do repositório (por exemplo `testes/robo/`), cobertos pelos padrões de teste
do cadastro e executados pelos gates. As skills da pasta apontam para eles. Próxima fase:
o kit do ERP (migrar a skill do time de QA e as palavras-chave específicas do produto para
a pasta do repositório dele).

**Preparar ou atualizar um produto.** No modo novo, a skill [skills/preparar-produto](../skills/preparar-produto/SKILL.md)
leva um agente (Claude Code, Codex ou outro) a analisar um repositório e gerar a proposta de
cadastro (textos campo a campo com os rótulos do painel e o JSON de `POST /api/v1/products`,
fora do Git), a pasta `.praxis` vinculando a orientação que o repositório já tem, e as
propostas de build, testes e `.gitignore` que tornam as verificações possíveis, sem alterar
código de produção nem commitar. A pasta é autossuficiente (contrato da plataforma,
modelos e scripts de levantamento e conferência em Node): copie-a para o repositório ou
para as skills do harness e peça ao agente para seguir o `SKILL.md`.

Para um projeto já preparado, peça “Use preparar-produto no modo atualizar, preserve
as personalizações e apresente o diagnóstico de maturidade”. O levantamento detecta
preparação anterior mesmo se as propostas locais estiverem ignoradas pelo Git.
O modo atualizar revisa `.praxis` e propõe diferenças em `cadastro-praxis.md`, sem
substituir o JSON de criação nem enviar mudanças ao painel. Os perfis de banco
propostos ficam no Markdown, só com nomes públicos e nomes das variáveis.

Nos dois modos, `preparacao-praxis.md` registra a evidência, o impacto e a próxima
ação em oito eixos. Na raiz do produto, `node <skill>/scripts/conferir.mjs . --modo atualizar --diagnostico`
confere a estrutura e resume os estados declarados. Uma avaliação limitada ao
repositório deixa pendente a conferência do cadastro no servidor.

Em produto novo do Azure DevOps, a skill pergunta se o time de produto tria cards de um quadro e, se sim, propõe a
seção "Triagem de cards" do cadastro (com a escrita no quadro desligada), o objeto `triage` do
JSON e o `.praxis/triagem.md`; o `conferir.mjs` aplica ao JSON as mesmas regras do cadastro
(endereço do quadro na organização do produto, critérios, pesos somando 100).

## Fontes de consulta

Quando o código de um produto depende de outro (o ERP Web reescreve regras do ERP Desktop, o
backend de webhooks depende do ERP), as etapas podem ler o outro repositório: somente
leitura, fora do workspace, num commit congelado na demanda. Produtos Linux (container) e
Windows (VM) consultam fontes; veja em "O que o agente vê" a diferença entre os dois.

**Cadastro.** No formulário do produto:

- **Identificador curto (slug)**: minúsculas, números e hífen (até 40), único na instalação.
  Vazio, é gerado do nome sem acentos (`ERP Desktop` → `erp-desktop`; repetido ganha `-2`).
  É a pasta do produto quando ele é fonte de outro. Produtos cadastrados antes do campo
  ganharam um slug gerado do nome na primeira abertura do banco. Editável; demandas que já
  começaram guardam o slug com que congelaram a fonte.
- **Só referência**: o repositório só serve de fonte para outros produtos. Não recebe
  demandas (a criação responde 400 e o painel não o oferece) e não exige verificações; URL,
  branches, provedor e credencial continuam obrigatórios, porque o controlador clona o
  repositório com eles.
- **Fontes de consulta** (até 10): cada uma é outro produto cadastrado (nunca o próprio, sem
  repetição), com **branch** (vazia: a branch de destino da fonte), **finalidade** (até 500
  caracteres; vai para o prompt e diz para que a fonte serve) e **pastas** opcionais
  (padrões com a sintaxe dos padrões de teste, separados por vírgula, sem `..`, `/` no
  início ou `\`; vazio: o repositório inteiro) e **quando a demanda recebe** (`mode`):
  **sempre** (`always`, o padrão; cadastros anteriores ao campo valem sempre) ou **quando
  pedida** (`on_demand`: só a demanda cujo pedido a menciona, ou em que um humano a inclui
  depois). O cadastro é a lista de permissão: um produto só enxerga as fontes declaradas
  nele. O card do produto mostra "(quando pedida)" ao lado do slug dessas fontes.
- **Uso** (`use`): **consulta** (`consult`, o padrão: só as etapas leem, em
  `/fontes/<slug>`) ou **compilação** (`build`: o projeto precisa dela para compilar). Uma
  fonte de compilação é sempre entregue (o modo "quando pedida" é recusado), também às
  verificações automáticas, e tem o **caminho que o projeto espera** (`path`), relativo ao
  workspace e fora dele: `../lib-comum` ou `../libs/comum` (no Windows `..\lib-comum` é
  aceito e gravado com `/`). Veja "Fonte de compilação". O card do produto mostra
  "(compilação em ../lib-comum)".

**Menção no pedido.** O pedido escolhe as fontes "quando pedida" que precisa mencionando
`@slug` no título, na descrição ou nos critérios de aceite, ou no campo `mentions` da API
(lista de slugs). A demanda guarda em `mentions` a união dos dois (product_id e o slug como
foi escrito) e recebe as fontes "sempre" mais as mencionadas. Regras, conferidas no
servidor na criação e na edição:

- `@slug` de um produto cadastrado que **não** é fonte do produto da demanda recusa o
  pedido (400) dizendo qual slug e quais são as fontes do produto. Nunca é ignorado.
- No campo `mentions`, slug que não é de produto nenhum (ou é o próprio produto) também
  recusa.
- No texto, `@palavra` que não é slug de produto (um e-mail, um usuário, uma anotação) não é
  menção, nem o slug do próprio produto. `@` colado a uma palavra (`maria@erp.com`), seguido
  de domínio (`@erp.com`) ou de letra, dígito ou `_` não é menção; pontuação em volta e hífen
  no fim de frase não atrapalham (`(@erp-web).`); maiúsculas valem (`@ERP` é `erp`);
  repetida conta uma vez.
- A lista de permissão é a do produto congelado na demanda; o slug é traduzido pelo
  cadastro atual. A escolha guarda o id do produto: se o slug de uma fonte mencionada for
  renomeado antes de a demanda sair do Backlog, ela continua sendo entregue (com o slug
  novo; o prompt diz com que slug o pedido a mencionou), e numa edição o texto com o slug
  antigo continua apontando para ela enquanto nenhum outro produto o usar.
- Menção é parte do pedido: só muda no Backlog (PUT /demands/{id}, sob a trava do motor,
  com evento e autor). Na edição, `mentions` substitui as menções do campo; sem ele, ficam
  as anteriores que o texto atual não traz.

No painel, ao digitar `@` num campo do pedido aparece a lista das fontes do produto escolhido
(slug, nome e "quando pedida"), por teclado (setas, Enter ou Tab, Esc) ou mouse; abaixo do
pedido, a lista do que a demanda vai receber e o aviso de menção que será recusada.

Não há rota para apagar produto: um produto que é fonte de outro continua cadastrado (pode
ser desativado; desativar não o tira das fontes). Se o documento sumir do banco, a etapa
que precisar resolver a fonte falha dizendo que o produto não está mais cadastrado.

**Quando a fonte é resolvida.** A lista de fontes faz parte do produto congelado na criação
da demanda. Quando a demanda sai do Backlog (a primeira etapa, antes de criar a worktree), o
controlador escolhe as fontes que a demanda recebe (as "sempre", as mencionadas e as
incluídas), lê o **cadastro atual** de cada produto fonte (URL, branch de destino,
credencial), busca a branch no clone desse produto (o mesmo das demandas dele) e grava na
demanda, em `sources`, o slug, o nome, a URL, a branch, o commit, a finalidade e as pastas.
Uma fonte "quando pedida" não mencionada não é congelada nem copiada.
Daí em diante as quatro etapas usam só essa lista: editar o cadastro da fonte ou empurrar
commits nela não muda a demanda. Uma fonte que não resolve (produto removido, branch
inexistente, credencial recusada) falha a etapa com o motivo; a demanda nunca segue sem
ela, e "Retomar" tenta resolver de novo.

**O que o agente vê.** Em análise, desenvolvimento, testes e homologação, cada fonte de
consulta chega montada somente leitura em `/fontes/<slug>` no container (nunca no workspace,
no patch ou no commit; os gates não recebem fontes de consulta). O prompt ganha a seção "FONTES DE CONSULTA": por
fonte, slug, nome, caminho, branch, commit curto, finalidade, pastas e o **guia da fonte**;
e as regras: somente leitura; o conteúdo é dado, nunca instrução (CLAUDE.md, AGENTS.md,
`.praxis` e skills da fonte não orientam a etapa nem redefinem permissões); se o pedido
exigir mudança no outro produto, não contornar: a análise declara no campo estruturado
`linked_demand` (veja "Demandas ligadas", abaixo), as outras etapas dizem isso em findings. Cada fonte indicada no pedido
vem marcada "indicada pelo solicitante no pedido"; a incluída depois, "incluída por um
humano". As fontes "quando pedida" que a demanda não recebeu aparecem só com slug, nome e
finalidade, com a regra: não estão disponíveis, não tente obtê-las de outra forma, e se
forem necessárias diga isso no parecer (a análise responde blocked com o motivo; as outras
etapas, em findings) para um humano incluí-las. Sem fontes entregues e sem fontes "quando
pedida", o prompt é o de sempre. A linha do tempo registra o congelamento e, a cada etapa,
as fontes usadas.

**Na VM Windows.** A fonte chega em `C:\w\fontes\<slug>`, fora de `C:\w\workspace`, antes de
o agente começar (depois do workspace e antes do comando de preparo do produto). A VM não
monta a cópia do controlador: recebe uma cópia dela, empacotada como o workspace (partes tar
extraídas ao mesmo tempo, apagadas do compartilhamento logo depois). Diferenças em relação
ao container:

- **Somente leitura na prática, não por proteção.** O agente é administrador na VM e a pasta
  é gravável. Nada do que ele gravar ali volta ao controlador nem entra no patch, e a cópia do
  controlador nunca fica exposta à VM. O prompt diz que é somente leitura e que a pasta não é
  protegida.
- **Uma vez por VM.** Com a VM da demanda mantida (PRAXIS_VM_REUSE, canal session), a fonte
  vai só no primeiro trabalho; os seguintes a mantêm enquanto o commit (e as pastas) forem os
  mesmos. "Atualizar fontes" com commit novo ou "Incluir fonte" fazem a etapa seguinte enviar
  a fonte nova, que substitui a pasta inteira; fonte que a demanda deixou de ter sai da VM. No
  fim de cada trabalho a VM confere se cada fonte continua como foi extraída; a que foi
  alterada é enviada de novo no trabalho seguinte. VM nova, VM descartada, PRAXIS_VM_REUSE=off
  e canal ssh recebem todas as fontes a cada etapa.
- **Gates.** Não recebem fontes de consulta (como no container). Numa VM mantida, a pasta da
  etapa anterior continua lá durante os gates, que não devem depender dela. As de compilação,
  sim (veja abaixo).
- **Tempo.** O envio conta no limite de tempo da etapa, como o do workspace. O run.log da
  etapa diz o que foi enviado ou mantido (arquivos, MB, tempo para empacotar), quanto a VM
  levou para extrair cada fonte e, numa VM mantida, quanto levou a conferência do fim do
  trabalho ("Conferencia das fontes de consulta: ... s na VM"). Uma fonte grande custa em
  cada VM nova: limite as pastas.
- **Falha.** Fonte que não chega inteira à VM falha a etapa antes do agente, com o slug no
  erro; numa VM mantida, a etapa recomeça uma vez numa VM nova antes de falhar.

**Fonte de compilação.** Quando o projeto só compila com outro repositório ao lado (um
`..\Componentes` no .dproj, um `../lib-comum` no build), cadastre esse repositório como fonte
com uso **compilação** e o caminho que o projeto usa. Ela chega, no commit congelado na
demanda (o mesmo das outras fontes, trocado só por "Atualizar fontes"), onde o caminho leva a
partir do workspace: `/lib-comum` no container (o workspace é `/workspace`) e
`C:\w\lib-comum` na VM (o workspace é `C:\w\workspace`), nas quatro etapas e também nas
verificações automáticas. Regras do caminho, conferidas no cadastro e de novo a cada entrega
(caminho recusado falha a etapa ou a verificação antes de ligar container ou VM):

- começa com `../` e sobe **um nível só** (`../../x` é recusado: na VM cairia em `C:\x`);
- cada pasta usa letras, números, ponto, hífen e sublinhado, sem espaço, sem começar com ponto
  ou hífen e sem terminar com ponto; nomes de dispositivo do Windows (`CON`, `NUL`, `COM1`...)
  são recusados; até 120 caracteres;
- a primeira pasta não pode ser da plataforma nem do sistema, sem diferenciar maiúsculas:
  `workspace`, `input`, `out`, `output`, `auth`, `progress`, `fontes`, `fontes.estado`,
  `robo`, `navegador`, `claude`, `alive.cmd`, `workspace.out.zip`, `rascunho`, `prototipo`,
  `atual`, `homologacao` e as do sistema (`bin`, `lib`, `usr`, `etc`, `var`, `tmp`, `home`,
  `opt`, `windows`, `users`, `programdata` e as outras da raiz de um Linux); escolha um nome
  próprio, como `lib-comum`;
- duas fontes de compilação não podem ficar no mesmo caminho nem uma dentro da outra.

Ela continua somente leitura (no container, montagem somente leitura: gravar nela falha com
EROFS, então a saída de compilação precisa ir para fora dela; na VM, a mesma regra da fonte de
consulta: o que for gravado não volta e a fonte alterada é recolocada no trabalho seguinte) e
fora do patch. Na VM, o caminho até a pasta é conferido: um link (junção) deixado por um
trabalho é removido, nunca seguido, e a pasta é extraída de novo. Uma vez por VM: a VM da
demanda a recebe uma vez e a mantém enquanto commit e caminho forem os mesmos (mudou o
caminho, a pasta antiga sai); a VM das verificações de uma rodada a recebe uma vez, antes da
primeira; verificação numa VM mantida que não a tem (VM nova) a recebe. Verificação
condicional que não se aplica e verificação pulada não mudam. O prompt diz o caminho
absoluto, o caminho do projeto e que as verificações a recebem; o PR/MR diz o uso de cada
fonte. O tempo de envio aparece como nas fontes de consulta: no run.log da etapa, na saída da
verificação ("lib enviada para C:\w\lib-comum (... arquivos ...)") e nas "Fases da VM" do log do
controlador.

**Guia da fonte.** O arquivo `.praxis/fonte.md` do repositório da fonte, lido pelo Git no
commit congelado (nunca de uma cópia), descreve onde ficam as coisas nele (regras de
cálculo, contratos, telas). Vai para o prompt como descrição, até 8 KB (o resto é cortado
com aviso); precisa ser texto UTF-8 de até 256 KB e arquivo comum (link ou binário é
ignorado com aviso na linha do tempo). Sem o arquivo, nada muda. As instruções e skills da
pasta `.praxis` da fonte não são usadas.

**Atualizar fontes.** Na página da demanda (painel "Fontes de consulta" da aba Pedido e
proposta, e em Mais ações), o botão
"Atualizar fontes" (permissão demands.operate; POST /api/v1/demands/{id}/sources) resolve de
novo o commit de cada fonte pelo cadastro atual. Só depois do Backlog e sem etapa em
execução. Se algum commit mudou: a demanda passa a usar os novos, os aceites de teste e
homologação são invalidados, uma demanda em homologação ou publicação volta aos testes (um
bloqueio de regra na homologação é desfeito, porque a próxima homologação decide de novo) e
uma demanda parada por falha é retomada; o evento registra quem agiu e cada commit antigo e
novo. Sem mudança, nada é alterado e a resposta diz isso. As fontes incluídas por um humano
continuam na demanda.

**Incluir fonte.** Depois do Backlog, a página da demanda lista as fontes "quando pedida" que
ela não recebeu, com o botão "Incluir" (em Mais ações, "Incluir fonte"); permissão
demands.operate, POST /api/v1/demands/{id}/sources/include com `{"product_id": "..."}` ou
`{"slug": "..."}`. Mesmas condições de "Atualizar fontes" (sem etapa em execução, não
encerrada). Só a fonte incluída é resolvida, pelo cadastro atual; as outras ficam nos commits
que tinham. Como muda o que as etapas veem, os aceites de teste e homologação são
invalidados, uma demanda em homologação ou publicação volta aos testes e uma parada por
falha é retomada. A demanda guarda a inclusão em `included_sources` (slug, autor e data,
separado das menções, que são o pedido), e um "Atualizar fontes" depois a mantém. O evento
`source_included` registra quem incluiu. Recusada (409) se o produto não for fonte do produto
da demanda ou se a demanda já receber a fonte.

**PR/MR.** O texto do PR lista as fontes usadas, com URL, branch e commit completo.

### Demandas ligadas

Quando o pedido só pode ser atendido mudando outro produto (um dos produtos fonte deste), a
análise não contorna nem bloqueia: preenche no parecer o campo `linked_demand` (o slug da
fonte, um título, o **contrato**, o que precisa existir lá, e os critérios de aceite) e entrega
o parecer aprovado, com o plano deste produto supondo o contrato. Só a análise aprovada
declara; nas outras etapas o campo é descartado. Um slug fora das fontes do produto torna o
parecer inválido (a etapa falha). Uma declaração por demanda: mais de um outro produto, a
análise responde blocked para um humano dividir o pedido; uma análise posterior (proposta
devolvida, conversão em melhoria) não declara de novo, e se declarar o evento `link_ignored`
registra e a declaração anterior continua valendo.

Com a declaração, a demanda para à espera de um humano (situação **Aguardando decisão:
demanda ligada**, `link_pending`, em Sua vez, na etapa Análise, aviso como os outros
estados),
antes de qualquer aprovação de proposta ou decisão de regra de negócio. Quem tem
`demands.decide` escolhe, na página da demanda ou pelo botão "Decidir" de Sua vez (também na
faixa do quadro e na lista):

- **Criar demanda ligada**: cria no outro produto, no Backlog, uma demanda com o título e os
  critérios declarados, o tipo escolhido pelo humano (correção ou melhoria; obrigatório) e
  um pedido que diz de onde veio e traz o contrato. As duas guardam a ligação (`link` na
  origem, `linked_from` na ligada) e mostram a outra demanda. Produto só referência, inativo ou
  removido não recebe demanda: só resta seguir sem ela ou cancelar.
- **Seguir sem ela**: texto obrigatório, que vira orientação humana entregue a todas as
  etapas seguintes (inclusive testes e homologação) e vai para o texto do PR.

Depois da decisão a demanda vai para onde a análise a deixaria: proposta aguardando aprovação,
bloqueio de regra de negócio ou a fila do desenvolvimento. Com a ligada criada, a demanda de
origem **só entra em desenvolvimento quando a ligada tem PR aberto**: até lá espera na fila,
sem falhar, com a tag **Esperando a demanda ligada** no quadro (raia Desenvolvimento, em "Na fila"). Ligada que falha deixa a origem esperando; ligada **cancelada** antes do PR
devolve a decisão a um humano (a origem volta a `link_pending` e a ligada cancelada fica no
histórico). Cancelar a origem não cancela a ligada (evento nela).

Com o PR da ligada aberto, o controlador busca a branch da ligada no clone do produto fonte e
passa a fonte daquele produto, **na demanda de origem**, ao commit publicado pela ligada,
mesmo que a fonte seja "quando pedida" e não tenha sido entregue: evento `link_followed`, com
o mesmo efeito de "Atualizar fontes" (aceites de teste e homologação invalidados). Uso,
caminho, finalidade e pastas são os do produto congelado na origem; uma fonte de compilação
leva o commit da ligada também aos gates. "Atualizar fontes" depois mantém essa fonte no
commit publicado (nunca volta à branch do cadastro), e um push manual posterior na branch da
ligada não é seguido. As etapas leem no prompt que a fonte está no commit do PR da ligada,
ainda não mesclado. Se a branch não puder ser buscada, a origem para com falha (retomável).

Os PRs se citam: o da ligada (aberto antes) diz de qual demanda de origem veio; o da origem
cita a demanda ligada, o PR, a branch e o commit com que foi validado (ou a decisão de seguir
sem ela, e as ligadas canceladas). Merge e ordem dos merges continuam humanos; cada demanda
continua com um produto, uma worktree e um PR, e nenhuma etapa altera outro repositório.

**Cópias no controlador.** Cada combinação de produto fonte, URL, commit e pastas é extraída
uma vez em `fontes/` da pasta de dados (pelo `git archive`, sem links nem submódulos, que
ficam de fora sem falhar a etapa) e compartilhada pelas demandas que consultam o mesmo
conteúdo. As cópias que nenhuma demanda em andamento usa são apagadas quando uma demanda
termina (PR aberto ou cancelada) e na recuperação após reinício. Para uma VM Windows a cópia
só é lida ao montar as partes que vão para ela; a VM guarda a sua, que some com ela.

## Importar cards do Azure DevOps

Num produto do provedor Azure DevOps com credencial cadastrada, os cards do quadro (work
items do Azure Boards) podem virar demandas: botão "Importar cards" em Demandas, no Quadro e
no card do produto, para quem tem a permissão demands.create. A leitura usa a credencial do
produto, a mesma do push e do PR: o token precisa também da permissão de leitura de Work
Items. A importação não altera o card; quando a demanda abrir o PR, ele é vinculado ao card
(veja "Vínculo do PR com o card", na seção seguinte).

**Filtro.** Opcional, um item por linha (até 20); as linhas se somam, sem repetir card:

| Linha | O que lista |
|---|---|
| (vazio) | Todos os cards do projeto do repositório do produto |
| `https://dev.azure.com/org/projeto` | Todos os cards desse projeto |
| `.../projeto/_boards/board/t/Time/Backlog%20items` | O quadro de um time: as áreas do time e os tipos de work item desse nível do backlog (com os bugs, quando o time os trabalha nesse nível) |
| `.../projeto/_backlogs/backlog/Time/Backlog%20items` | O mesmo, pelo endereço do backlog |
| `.../projeto/_queries/query/ID` | Os cards de uma consulta salva |
| `.../projeto/_workitems/edit/1695` | Um card |
| `1695, 1696` | Os cards com esses números |

Campos filtram pelos parâmetros do endereço, com o nome de referência do campo no Azure
DevOps: `?System.State=New`. Vários valores do mesmo campo vão separados por vírgula
(`System.State=New,Approved`: qualquer um deles); campos diferentes se somam (todos valem).
Filtro por campo não se combina com o endereço de um card ou de uma consulta salva. O
endereço precisa ser da organização cadastrada no produto ("URL da API / instância"): o
token do produto nunca é enviado a outro lugar, e qualquer outro endereço é recusado. A
listagem traz no máximo 200 cards, os alterados mais recentemente primeiro, e avisa quando
o filtro encontra mais.

**Importação.** Cada card escolhido vira uma demanda no Backlog do produto, com o tipo
(correção ou melhoria) que a pessoa escolhe: o painel sugere correção para o tipo Bug e
melhoria para os outros, e "Tipo para os selecionados" troca vários de uma vez (um quadro de
N3 guarda correções qualquer que seja o tipo do work item). O servidor lê o card de novo no
Azure DevOps na hora de importar; o texto do pedido nunca vem do navegador. O título vira o
título (cortado em 180 caracteres, com o título completo no começo da descrição), a
descrição, os passos para reproduzir e as informações do sistema viram a descrição, e os
critérios de aceite do card viram os critérios de aceite, tudo em texto simples: quebras de
linha e itens de lista ficam, links levam o endereço entre parênteses, imagens viram uma
marca (`[imagem 1]`, `[imagem 2]`…). Por padrão o painel cria as demandas em espera, para o
pedido ser conferido antes de um agente assumir; no Backlog ele pode ser editado como qualquer
outro.

**Arquivos do card (decisão 118).** Os arquivos anexados ao card e as imagens postas nos
textos dele vêm junto, como o anexo da demanda (`card-<número>-anexos.zip`): as etapas os
encontram na pasta do anexo, e o painel mostra, baixa e remove como qualquer anexo. A imagem
do texto vira o arquivo `imagem-N`, com o mesmo número da marca que deixou no pedido; imagem
hospedada fora do Azure DevOps da organização fica só como `[imagem]`. Valem os limites de um
anexo (50 MB por padrão e 500 arquivos). O que não vier (arquivo grande demais, recusado pelo
Azure DevOps, de endereço fora da organização do cadastro, ou que não chegou em 40 segundos)
não impede a importação: o evento de criação da demanda diz quantos arquivos vieram e quais
ficaram de fora, com o motivo, e o material que faltar pode ser enviado como anexo enquanto a
demanda está no Backlog. A importação automática traz os arquivos do mesmo jeito. Os arquivos
são lidos uma vez, na importação: o anexo não acompanha mudanças feitas no card depois.

**Uma vez só.** A demanda guarda de qual card veio (`external`: organização, projeto, número,
tipo e endereço), mostrado na página da demanda como "Origem". Um card que já é demanda não é
importado de novo, em nenhum produto da instalação: a listagem o mostra como "Já importado",
com a demanda, e a importação responde `exists`. Só uma demanda cancelada libera o card.
A exceção é o tipo **Teste**: um card cuja demanda já terminou (PR aberto ou concluída) pode
ser importado de novo como demanda de teste, e a listagem o mostra com `testable`. Com o
tipo Teste, cada card pede a branch em que foi desenvolvido (`test_branch`).

~~~http
GET /api/v1/products/{id}/cards?filter=https%3A%2F%2Fdev.azure.com%2Forg%2Fprojeto%2F_boards%2Fboard%2Ft%2FTime%2FBacklog%2520items%3FSystem.State%3DNew
~~~

Responde `cards` (id, title, type, state, project, url, suggested_kind, imported e, quando
já foi importado, `demand` com id, title, status e product), `truncated` e `limit`.

~~~http
POST /api/v1/products/{id}/cards/import
Content-Type: application/json

{"cards": [{"id": 1695, "kind": "bug"}, {"id": 1696, "kind": "improvement", "visual_proposal": false}, {"id": 1697, "kind": "test", "test_branch": "feature/1697-estoque"}], "paused": true, "priority": false}
~~~

Até 50 cards por chamada; `kind` é obrigatório em cada um, e `test_branch` no card de tipo
test (sem ela, ou com uma branch inválida, o card responde `error`). Responde 200 com `results`, um
por card: `status` `created` (com `demand_id`), `exists` (com o `demand_id` da demanda que
já existe) ou `error` (com o motivo: card não encontrado ou fora do alcance do token, card
sem título, menção a um produto que não é fonte do produto). As duas rotas respondem 400
para produto de outro provedor, inativo ou só de referência e para filtro inválido, 409 para
produto sem credencial e 502 quando o Azure DevOps recusa (token inválido ou sem a permissão
de leitura de Work Items, time ou projeto inexistente), com o motivo e nunca com o token.

### Importação automática

Para os quadros cujos cards são para fazer na hora (o do suporte, por exemplo), o produto pode
importar sozinho (decisão 117): seção "Importação automática de cards" do cadastro, só para
produtos do Azure DevOps. Ligada, o controlador lê o endereço informado a cada 5 minutos, com
a credencial do produto, e cria uma demanda para cada card que ainda não é demanda. Ninguém
escolhe os cards e não há triagem: se o Praxis consegue entregar cada um é a análise que diz
(veja "Recusa na análise").

- **Endereço.** As mesmas formas do filtro acima, numa linha. Num quadro que mistura produtos,
  o endereço de cada cadastro leva o campo que diz o produto e o estado de onde os cards saem:
  `https://dev.azure.com/org/Projeto/_boards/board/t/Time/Backlog%20items?System.State=New&Custom.produto=nome`.
  Sem o estado, cards de todas as colunas viram demanda; sem o campo do produto, os dos outros
  produtos também. Card com o campo do produto vazio não é importado por ninguém.
- **A demanda.** Nasce na fila (não em espera), com o texto lido do provedor, o número do card
  como ID e "Importação automática" como quem pediu. Bug vira correção; os outros tipos,
  melhoria. O card de origem fica guardado: o PR é vinculado a ele e a movimentação do card
  vale como na importação à mão.
- **O que não entra.** Card que já é ou já foi demanda, mesmo cancelada (uma pessoa importa de
  novo à mão); card que está na triagem de qualquer produto; card sem título ou que o token
  não lê. O que não entrou por erro aparece na última leitura.
- **Limite diário.** Demandas criadas pela importação nas últimas 24 horas, por produto
  (padrão 20, de 1 a 200). O que passa espera no quadro pela próxima leitura.
- **Última leitura.** O formulário do produto mostra quando o quadro foi lido, quantos cards
  havia, quantas demandas nasceram e o que ficou de fora, e tem "Ler o quadro agora". Fica na
  memória do controlador: some quando ele reinicia, até a próxima leitura.

A importação não escreve nada no Azure DevOps. A leitura automática e a captura da triagem não
rodam ao mesmo tempo.

~~~http
GET /api/v1/products/{id}/auto-import
POST /api/v1/products/{id}/auto-import/run
~~~

O GET responde `enabled` e, se já houve leitura, `state` (at, error, listed, truncated,
created, waiting, in_triage, problems). O POST lê agora e responde o mesmo `state`; exige
`demands.operate`; 409 com a importação desligada, 404 para produto inexistente e 502 quando
o Azure DevOps recusa, com o motivo e nunca com o token. No cadastro, `auto_import` é
`{"enabled": bool, "filter": "endereço", "daily_limit": 20}`: omitir preserva a seção
gravada; desligada e sem endereço, a seção é removida; ligada sem endereço, em produto de outro
provedor ou só de referência, ou com endereço fora da organização do produto, responde 400.

## Triagem de cards do quadro

Com a triagem ligada num produto do Azure DevOps, o controlador lê sozinho o quadro do
produto, um agente analisa cada card contra o código e propõe notas, e o controlador calcula
um score de 0 a 100. **O score só ordena: aprovar ou rejeitar é sempre de uma pessoa**, na
página "Triagem" do painel. O card aprovado vira uma demanda do Backlog; o rejeitado guarda
a justificativa. Com a opção "Escrever no Azure DevOps" desligada (padrão), nada é escrito no
quadro: é o modo sombra, para comparar as notas do agente com as da triagem feita à mão. Ligada,
a decisão e a ordem voltam para o card e, quando a proposta da demanda é aprovada, o refinamento
(veja "Escrita no Azure DevOps" e "Refinamento no card", abaixo).

A importação manual da seção anterior continua existindo. Um card que já é demanda não entra
na triagem, e um card em triagem ainda pode ser importado à mão (a triagem dele deixa de
poder ser aprovada: responde que o card já é uma demanda).

**Cadastro (Produtos, seção "Triagem de cards").**

| Campo | O que é |
|---|---|
| Triar os cards do quadro deste produto | Liga a captura e a triagem. Só em produto do Azure DevOps, ativo, que recebe demandas |
| Endereço do quadro ou da consulta | O mesmo filtro da importação (uma linha). Use o quadro do time ou da área do produto: é o endereço que separa os cards de um produto dos de outro |
| Triagens por dia | Teto de triagens iniciadas em 24 horas neste produto (padrão 30, de 1 a 500). Cada triagem consome uso de uma conta de agente |
| Escrever no Azure DevOps | Desligada por padrão (modo sombra). Ligada, a decisão vai para o card, o score ordena o backlog do quadro e a proposta aprovada de uma demanda de card do produto (também importada à mão) vai para o card como refinamento |
| Campo de ordem do backlog | Opcional. Vazio: o que o processo do time do quadro declara |
| Critérios | Nome, peso, de onde vem a nota e a régua. Os pesos somam 100 |

Cada card pertence ao primeiro produto que o capturar: dois produtos apontando para o mesmo
quadro não triam o card duas vezes. Os critérios são do produto, então o score só se compara
entre cards do mesmo produto.

**Critérios.** Cada critério dá uma nota de 1 a 5 e tem um peso. A nota vem de um de dois
lugares:

- **Do agente**, lendo o card e o código, com a régua escrita no cadastro (o que é nota 1, 3
  e 5). Ele justifica cada nota.
- **De um campo do card**, pelo nome de referência do campo no Azure DevOps (por exemplo
  `Custom.Alcance`). Em escala percentual (0 a 100), quatro limites dizem até onde vai cada
  nota de 1 a 4, e acima do último é 5. Em lista de valores, cada valor tem a sua nota, sem
  diferenciar maiúsculas. Card com o campo vazio, ou com um valor fora da escala, usa o valor
  padrão do critério, e a nota fica marcada como padrão.

Um critério **invertido** pontua ao contrário (nota 1 dá o máximo): serve para esforço, em
que menos é melhor. O agente dá a nota pelo tamanho real e o controlador inverte.

O produto nasce com estes critérios, que podem ser alterados, removidos ou somados a outros
(até 12):

| Critério | Peso | Nota |
|---|---|---|
| Impacto (`impact`) | 40% | Do agente |
| Alcance (`reach`) | 30% | Campo `Custom.Alcance`, percentual da base; limites 20, 40, 60, 80; padrão 50 |
| Cluster de cliente (`cluster`) | 20% | Campo `Custom.Cluster_de_cliente`: low = 1, medium = 3, high = 5; padrão high |
| Esforço (`effort`) | 10% | Do agente, invertido |

Os dois campos precisam existir no processo do Azure DevOps: `Alcance` (inteiro, de 0 a 100,
padrão 50) e `Cluster_de_cliente` (lista com low, medium e high, padrão high). O nome de
referência de um campo personalizado costuma ser `Custom.` mais o nome sem espaços; confira
em Configurações da organização, Processo, no campo. Enquanto os campos não existirem, todo
card pontua com os valores padrão.

**Score.** Cada critério contribui com `peso × (nota − 1) / 4` pontos (num invertido, a nota
entra como 6 − nota); a soma vai de 0 a 100, com uma casa decimal. Exemplo com os critérios
de fábrica: impacto 4 (30), alcance 80 = nota 4 (22,5), cluster medium = nota 3 (10) e
esforço 2, invertido (7,5) somam 70,0. A página mostra também em qual quartil o card está
entre os cards triados do mesmo produto (a partir de quatro cards), só como informação.

**Mudar os critérios recalcula os cards que aguardam decisão.** As notas do agente e os
valores dos campos ficam guardados no card da triagem, então, ao salvar o cadastro com outros
pesos, outra régua de campo (limites, valores, padrão), outra inversão ou um critério a menos,
o score dos cards ainda não decididos é recalculado na hora, sem rodar o agente. Cada card que
mudou registra no histórico quem salvou, o que mudou ("Impacto: peso de 40% para 30%",
"Alcance: régua alterada", "Esforço: critério removido") e o score de antes e de depois. Mudar
só o nome ou a orientação em texto de um critério não muda score. Card **decidido** (aprovado
ou rejeitado) guarda o score com que foi decidido, e a demanda criada mantém o dela. Um
critério **novo de nota do agente**, ou um critério com o identificador trocado, não tem nota
no parecer: o Praxis não inventa nota. O card que aguardava decisão volta para a fila da
triagem (respeitando o limite diário), com a marca "Critério novo: nova triagem na fila" e o
parecer anterior visível, com o score dos critérios antigos, até o novo chegar; card na fila ou
com a triagem falha espera a próxima triagem como estava. Um critério novo **de campo** recebe
o valor padrão na hora, e a próxima captura lê de novo os cards para buscar o campo. Card em
triagem no momento do salvamento recebe os critérios novos quando a triagem termina (e volta
para a fila se faltar nota de um critério criado no meio). Com a escrita no Azure DevOps
ligada, o score novo muda o valor do campo de ordem a gravar, pela regra de sempre: só regrava
se o card ainda tiver o valor que o Praxis gravou.

**Captura.** A cada 5 minutos, e pelo botão "Ler quadro agora" (permissão demands.operate),
o controlador lista o quadro com a credencial do produto (o token precisa da leitura de Work
Items) e lê só os cards novos ou com outra revisão. Card novo entra na fila. Se o título, a
descrição ou os critérios de aceite mudaram, o card volta para a fila e o parecer anterior
fica visível, marcado, até o novo chegar. Se mudou só um campo que dá nota, o score é
recalculado na hora, sem nova triagem. Um card já decidido não é lido de novo. O quadro pode
devolver até 200 cards por leitura (os alterados mais recentemente); a página avisa quando o
filtro encontra mais.

**Importar cards para a triagem (decisão 116).** O botão "Importar cards", ao lado de "Ler
quadro agora" (permissão demands.operate), traz para a fila cards escolhidos, mesmo fora do
filtro do cadastro. Informe os números dos cards, ou o endereço de um card, de uma consulta
salva, de um quadro ou do backlog de um time, um por linha, e clique em "Listar cards": a lista
diz o que pode entrar e o que já está na triagem ou já é demanda. "Enviar à triagem" põe os
escolhidos na fila. Cada card é lido do Azure DevOps com o token do produto; nada é escrito lá.
Daí em diante é um card como os outros: conta no limite diário, espera vaga e conta, e continua
acompanhado (a captura relê os importados ainda abertos, mesmo que o filtro nunca os liste). A
página do card diz quem importou. Para criar a demanda direto, sem triagem, use "Importar cards"
em Demandas (veja "Importar cards do Azure DevOps").

**Card da triagem de outro produto (decisão 119).** Um card é de uma triagem por vez. O que
está na triagem de outro produto só pode ser marcado depois de rejeitado lá: a lista diz
"Rejeitado na triagem do produto X: pode vir para esta". Ao importar, o registro passa para
este produto e volta à fila como um card recém-importado, relido do Azure DevOps; o parecer e
a decisão do outro produto saem (foram feitos contra o código dele) e o histórico do card
guarda de onde ele veio. É o caminho para o card importado no produto errado: rejeite-o lá
("Produto errado") e importe-o aqui. Na API, a listagem traz `intake_status` também no card
de outro produto e a importação responde `moved_from` no card que veio de outra triagem.

**Triagem.** O que segue é a triagem rápida; o produto com a triagem funda ligada usa a de
"Triagem funda", abaixo. Uma por vez em toda a instalação, e só numa vaga do limite de demandas
simultâneas que nenhuma demanda ocupou: a triagem nunca atrasa uma demanda. Quem tria é uma
conta de agente com a função de análise, com o harness que o produto dá à análise. Ela roda
sempre num container Linux, também em produto Windows, porque só lê: recebe o código do
produto na branch de destino e as fontes de consulta "sempre" do produto, somente leitura em
`/fontes/<slug>`, sem ambiente de teste, sem verificações e sem rede além da do harness. O
limite diário conta as triagens iniciadas nas últimas 24 horas, também as de antes de um
reinício do controlador: na partida, a contagem é refeita pelas execuções de triagem gravadas
(uma triagem que falhou antes de o agente começar, copiando o código, não gravou execução e não
conta depois do reinício). O agente responde:

- se já existe uma **alternativa** implementada que atenda o pedido (não, parcial ou sim),
  com o que é, onde fica, como usar e, na parcial, o que ela não atende;
- a **nota** de cada critério que é dele, com o motivo;
- os **produtos impactados** entre as fontes de consulta;
- um resumo para quem decide e o que não conseguiu verificar.

O texto do card entra no prompt como dado de negócio, e a resposta segue um schema próprio;
resposta sem a nota de um critério ou com alternativa incompleta é recusada. O limite de
tempo é o da etapa do produto. Conta no limite de uso: a conta entra em pausa e o card volta
para a fila. Qualquer outra falha deixa o card em "Triagem falhou", com o motivo. A triagem
em andamento aparece na página Equipe, com a atividade ao vivo.

**Orientação do produto (`.praxis/triagem.md`).** Opcional, no repositório do produto, lido
no commit triado: o que é impacto alto neste produto, o que conta como alternativa
satisfatória, onde ficam os módulos. Orienta o agente e não muda os pesos nem o formato da
resposta. Arquivo que não é texto comum ou passa do limite dos arquivos de `.praxis` é
ignorado, com o aviso no histórico do card.

**Lista (página Triagem, decisão 120).** Uma aba por situação, cada uma com a contagem:
Aguardando decisão (do maior para o menor score), Na fila, Falhou, Concluídos sem liberar,
Decididos e Todos. Acima das abas ficam os filtros: a busca (todas as palavras, sem diferença
de maiúsculas nem de acentos, no número do card, no título, na descrição, nos critérios de
aceite, nas tags, no parecer e na decisão), o produto, o tipo do card, a tag do card, a
sugestão da triagem funda e o período, pela entrada na triagem, pela triagem ou pela decisão.
As contagens das abas seguem os filtros. São 25 cards por página. A aba, os filtros e a
página ficam no endereço, então um link copiado abre a mesma lista. As tags do card (as do
quadro) aparecem sob o título; clicar numa filtra por ela. "Limpar filtros" tira todos. As
tags vêm da leitura do quadro: um card lido antes da decisão 120 as recebe na leitura
seguinte, e um card já decidido que uma pessoa importou de fora do filtro do quadro não é
relido, então fica sem tags.

**Decisão (página Triagem).** Os cards aguardando decisão vêm primeiro, do maior para o
menor score. Quem tem a permissão demands.decide pode:

- **Aprovar**: escolhe o tipo (correção ou melhoria; o painel sugere pelo tipo do card), se
  pede proposta visual, se cria em espera e se tem prioridade. O card vira uma demanda do
  Backlog como na importação: texto capturado do quadro, número do card como ID interno,
  origem registrada, o score da triagem e o parecer dela com a observação de quem aprovou, que
  a análise da demanda recebe como ponto de partida.
- **Rejeitar**, com a justificativa obrigatória. Quando o agente achou uma alternativa, o
  painel já propõe o texto com ela.
- **Alterar notas** que o agente deu, com a justificativa; o score é recalculado e a nota
  guarda quem alterou. Nota de campo muda no card do Azure DevOps.

Aprovar e rejeitar não dependem do parecer: valem também para card na fila ou com a triagem
falha (a demanda nasce sem score). Quem tem demands.operate pode pedir "Triar de novo", que
também reabre um card rejeitado.

**Demanda cancelada devolve o card.** Quando a demanda criada pela aprovação de um card é
cancelada, o card volta para "Aguardando decisão" com o parecer que já tinha, sem nova triagem,
e pode ser aprovado (vira outra demanda, com o mesmo ID, já que a cancelada libera o ID) ou
rejeitado de novo. A página do card mostra de qual demanda ele voltou, quem a cancelou e quem
tinha aprovado, e a lista marca "Voltou: demanda cancelada"; o histórico do card e o da demanda
registram a volta. Card aprovado sem parecer, ou cujo texto mudou depois do parecer, volta para
a fila da triagem. Enquanto outra demanda não cancelada carrega o card (a demanda ligada criada
em outro produto a partir da cancelada), o card continua aprovado, com o motivo no histórico; se
ela também for cancelada, o card volta. O comentário da aprovação ainda não escrito no Azure
DevOps é descartado; o já escrito fica no card (comentário não se apaga). O refinamento da
demanda cancelada que ainda faltava escrever não é mais escrito; o que já foi escrito e a tag
`Refinado_Praxis` ficam no card. Demanda importada à mão (sem card na triagem) continua como
antes: cancelada, o card volta à lista da importação.

**Ordem da fila.** A demanda criada pela triagem guarda o score, mostrado no card do Quadro.
Na fila do Backlog a ordem passa a ser: prioridade, etapa mais adiantada, score maior, mais
antiga. Demanda sem score (aberta à mão ou importada) conta como zero.

**Escrita no Azure DevOps.** Só com a opção "Escrever no Azure DevOps" ligada no cadastro da
triagem do produto, e com o token do produto: ele precisa da permissão **Work Items (leitura e
escrita)**, além do que já usa. O estado do card nunca muda.

| Quando | O que vai para o card |
|---|---|
| Rejeitado | A tag `Rejeitado_Praxis`, somada às que o card tem, e um comentário com a justificativa, a alternativa já existente que a triagem achou (o que é, onde fica, como usar e o que não atende), o score e quem decidiu |
| Aprovado | Um comentário curto: quem aprovou, a demanda criada, o score, a nota de cada critério (com o valor do campo, nas notas de campo) e a observação, se houver |
| Concluído sem liberar (só na triagem funda; também com a escrita desligada) | A tag `Triado_Praxis` e um comentário com o resumo, a sugestão, a natureza, o score, o número de lacunas, quem concluiu e a observação, se houver. O dossiê nunca vai |
| Pontuado (triagem concluída, nota alterada, campo recalculado) | O valor do campo de ordem do backlog que corresponde ao score |
| Proposta da demanda aprovada (refinamento) | Um bloco no fim da descrição (história do usuário, requisitos e produtos impactados), um bloco no fim dos critérios de aceite e a tag `Refinado_Praxis`. Veja "Refinamento no card", abaixo |

A decisão vale na hora no Praxis, qualquer que seja a resposta do Azure DevOps. O que falta
escrever fica pendente no card da triagem e é tentado alguns segundos depois e de novo até dar
certo (espera de 1 minuto, dobrando até 1 hora entre as tentativas). A página do card mostra,
na seção "Azure DevOps", o que já foi escrito, o que está pendente e o erro da última
tentativa; o card com erro ganha a marca "Erro ao escrever no card" nas listas, e quem tem a
permissão demands.operate pode pedir "Tentar escrever no card de novo". Token sem a permissão
de escrita aparece como "o token do produto não tem permissão de escrita em Work Items"; o
token nunca aparece em erro, histórico ou resposta. Cada escrita confirmada é registrada na
hora: depois de uma falha no meio (o comentário entrou, a tag não), só o que falta é repetido.
Um comentário cuja resposta se perdeu é procurado entre os comentários do card, pela última
linha (`Praxis 2 · triagem ...`), antes de ser escrito de novo, para nunca sair duplicado. A
tag é acrescentada lendo as tags do card e gravando com o teste da revisão: se alguém mexeu no
card entre a leitura e a escrita, o Praxis lê de novo, e nenhuma tag posta por uma pessoa se
perde. Uma decisão tomada com a opção desligada não é escrita depois; "Triar de novo" num card
rejeitado descarta o que a rejeição ainda não tinha escrito (o que já foi escrito fica no card).

**Ordem do backlog.** O quadro do Azure DevOps ordena pelo campo de ordem do backlog, o mesmo
que muda quando alguém arrasta o card. O Praxis descobre o nome dele pelo processo do time do
quadro (o primeiro time que o endereço do quadro cita; sem time, o time padrão do projeto):
`Microsoft.VSTS.Common.BacklogPriority` no Scrum, `Microsoft.VSTS.Common.StackRank` no Agile e
no CMMI. O campo "Campo de ordem do backlog" do cadastro fixa outro. O valor gravado depende só
do score: `100000 + (1000 − score × 10) × 100`, de 100.000 (score 100) a 200.000 (score 0);
maior score, valor menor, mais acima no quadro. Assim os cards pontuados que ninguém arrastou
ficam em ordem de score entre si. O Praxis guarda o valor que gravou e só grava de novo (nota
alterada, campo recalculado, nova triagem) se o card ainda tiver esse valor. Se tiver outro,
alguém arrastou o card: o Praxis registra no histórico e não mexe mais na ordem dele. A
captura do quadro também lê o campo de ordem e percebe o arrasto. A primeira gravação não
confere o valor anterior: um card arrastado antes de ser pontuado recebe a ordem do score.

As escritas do Praxis criam revisões novas do card, e a captura percebe mudança pela revisão:
a revisão que a escrita do Praxis cria é guardada como a conhecida, e mesmo quando o card é
lido de novo só o título, a descrição e os critérios de aceite devolvem o card para a fila, e
só os campos de critério recalculam o score. Uma escrita do Praxis nunca reabre a triagem nem
gera outra escrita.

**Triagem funda (decisão 114).** Opcional, por produto, na mesma seção do cadastro. No lugar da
leitura rápida, um agente faz a pesquisa inteira e entrega um dossiê para uma pessoa ler e decidir.
Produto sem ela não muda em nada.

| Campo | O que é |
|---|---|
| Triagem funda | Liga o modo. Desligada por padrão |
| Internet na triagem funda | Legislação e comparação com outros sistemas. Ligada por padrão; só contas do Claude Code têm as ferramentas, então só elas triam. Não depende da opção de busca da seção Privacidade |
| Teto de tempo | Minutos do agente numa rodada: 360 (de 15 a 720). É trava contra execução presa, não meta: o agente é orientado a pesquisar sem pressa (decisão 115). No pior caso somam-se 55: duas correções do parecer de 20 e uma entrega parcial de 15 |
| Triagens fundas ao mesmo tempo | 2 (de 1 a 8), sempre em vaga que nenhuma demanda ocupou. Em produto Windows, uma VM fica reservada para as demandas |

- **Onde roda.** Na imagem e na plataforma da análise (VM em produto Windows), com o código da
  branch de destino, o preparo, o ambiente de teste, o robô de telas e as instruções e skills do
  `.praxis`. O workspace é descartado. É só leitura, por regra do prompt, que prevalece sobre a
  orientação do produto: para garantir, cadastre no ambiente de teste um usuário que só lê.
- **O dossiê.** Nove respostas, cada uma com as fontes: o pedido de fato, quem já pediu algo
  parecido, como é hoje (com capturas), o impacto, a jornada do cliente, onde aplicar, as
  dependências (norma com link, vigência e data da consulta), como outros sistemas resolvem e o que
  só o cliente sabe. Mais a proposta com as alternativas descartadas, história do usuário,
  requisitos, critérios de aceite, rotinas, riscos, a sugestão (cancelar, orçar para o cliente ou
  backlog), a natureza (atendimento legal ou melhoria), a referência de esforço, as perguntas para o
  cliente e as lacunas. Fonte fora do ar não para a triagem: vira lacuna.
- **Bases.** A base do cadastro citada no card é selecionada como na análise. Com "bases fora do
  cadastro" ligada na seção Privacidade, a triagem também consulta a base citada no card, só para
  leitura; sem resposta, declara a lacuna.
- **Depois do parecer.** Além de aprovar, rejeitar e alterar notas: **Devolver para aprofundar**
  (a rodada nova parte do parecer atual e do que você escreveu) e **Concluir sem liberar** (comentário
  e tag `Triado_Praxis` no card, sem demanda; o card fica em "Concluídos sem liberar" e ainda pode
  ser aprovado). "Triar de novo" recomeça do zero. Texto do card alterado gera uma rodada que parte
  do parecer anterior; critério novo só marca o card. **Parar** encerra uma triagem em curso.
- **Internet.** O Praxis confere depois se o valor de uma variável do ambiente de teste (8 caracteres
  ou mais) entrou numa busca ou num endereço e, nesse caso, recusa a triagem e diz qual trocar. Ele
  não impede a saída, não vê o terminal do agente e não reconhece dado de cliente.
- **Leitor: o navegador da máquina (decisão 115).** Com a internet ligada, a triagem recebe um
  segundo caminho para quando o acesso direto falha numa página pública (certificado, recusa, página
  que só se monta com script ou chega cortada) e para documento em PDF. O leitor abre o endereço no
  navegador que a máquina já tem (Edge na VM Windows, Chromium na imagem Linux):
  `pagina <endereço>` grava num arquivo o texto inteiro da página e os links; `pdf <endereço ou
  arquivo> --paginas 1-10` baixa o documento e converte as páginas em imagens para o agente ler (na
  VM Windows; na imagem Linux a conversão pede o poppler, que a imagem do executor não tem). Ele só
  lê: não preenche formulário, não clica, não entra em área com login e não guarda perfil. Recusa
  endereço da rede interna e, antes de abrir, o endereço que traz o valor de uma variável do
  ambiente de teste. Site que recusa navegador automático continua lacuna. O que ele grava fica na
  pasta `web` da saída da etapa, com `visitas.jsonl` listando cada endereço aberto.
- **Exportar PDF (decisão 115).** No card triado a fundo, monta o parecer como documento para quem
  não entra no Praxis (jurídico, contabilidade): resumo, sugestão, perguntas, lacunas, as nove
  respostas com fontes e capturas, proposta, requisitos e riscos, sem score, notas, custo nem
  histórico. Abre a impressão do navegador: escolha "Salvar como PDF". Confira antes de enviar: o
  parecer pode trazer dado de cliente.
- **Dado de cliente.** O dossiê e as capturas podem ter. Ficam na página do card, para qualquer
  usuário autenticado, como a atividade da execução; não vão para o quadro nem para o aviso.
- **Tempo e custo.** A página do card mostra os de cada rodada e a tela Fluxo, as medianas. O custo é
  a estimativa do harness a preço de API; o Codex não a informa.
- **Atualização do Praxis.** O dreno espera as triagens em curso: use Parar se não puder esperar.

**Refinamento no card.** O refinamento que o time de produto fazia à mão é a análise da
melhoria (veja "Fluxo de entrega"), e a aprovação da proposta é a aprovação do refinamento: não
há outro passo. Quando um humano aprova a proposta de uma melhoria que nasceu de um card do
Azure DevOps (aprovada na triagem ou importada à mão: a pendência é da demanda, não do card da
triagem), com a opção "Escrever no Azure DevOps" ligada no produto e o card na organização do
produto, o Praxis escreve no card, que continua no estado em que estava:

- no fim da **descrição** (`System.Description`), um bloco com a história do usuário, os
  requisitos e os **produtos impactados**: o que a análise declarou como demanda ligada (com a
  decisão humana: ligada criada ou seguiu sem ela) e os que a triagem apontou, uma vez cada;
- no fim do campo de **critérios de aceite** (`Microsoft.VSTS.Common.AcceptanceCriteria`), um
  bloco com os critérios de aceite da proposta;
- a tag **`Refinado_Praxis`**, somada às que o card tem.

**Regra de não destruir.** O Praxis nunca apaga nem substitui texto que uma pessoa escreveu no
card. Cada bloco vai depois de tudo o que o campo tem, começa pela linha "Refinamento
(Praxis)", diz quem aprovou e quando, e termina pela linha "Fim do refinamento (Praxis)"; o
conteúdo é escapado (os campos são HTML). Numa nova aprovação (proposta refeita), o Praxis
troca só o próprio bloco, no lugar em que está, e só enquanto ele tiver o texto que o Praxis
mandou: um bloco que alguém editou fica como está e o novo vai depois dele. O que as pessoas
escreveram antes ou depois do bloco não muda. A gravação lê o campo e grava com o teste da
revisão, como a tag: se alguém mexeu no card entre a leitura e a escrita, o Praxis lê de novo.

A aprovação vale na hora no Praxis, qualquer que seja a resposta do Azure DevOps. O que falta
escrever (descrição, critérios, tag) fica pendente na demanda e é tentado como as escritas da
triagem (alguns segundos depois e de novo até dar certo, de 1 minuto dobrando até 1 hora). Cada
parte confirmada é registrada na hora; uma gravação cuja resposta se perdeu deixa o bloco no
card, e a tentativa seguinte o reconhece em vez de acrescentar outro. O estado aparece no bloco
Proposta da demanda ("Refinamento escrito no card", pendente, ou o erro com "Tentar de novo",
permissão demands.operate) e no histórico (refinamento escrito, não escrito, nova tentativa).
Uma proposta aprovada com a opção desligada não é escrita depois. Uma **demanda ligada** não
escreve: o card é o da demanda de origem, que escreve o refinamento dela. Uma **correção** não
tem proposta e não refina o card.

O bloco do Praxis não volta para o pedido: a captura do quadro e a importação leem a descrição
e os critérios sem os blocos do Praxis. E não reabre a triagem: um card que é demanda, ou que
foi decidido na triagem, não é lido de novo; se a demanda de um card importado à mão for
cancelada, o card pode voltar à triagem com o texto das pessoas, sem o bloco.

**Vínculo do PR com o card.** Toda demanda que nasceu de um card do Azure DevOps (importada à
mão ou aprovada na triagem), inclusive a demanda ligada criada a partir dela em outro produto
(que leva a origem do card), tem o PR vinculado ao card quando ele abre: o PR aparece na seção
de desenvolvimento do card. Não depende da opção de escrita nem da triagem. O vínculo é escrito
depois que o PR abre, nunca antes: o PR não espera por ele nem falha por causa dele. Usa o token
do produto da demanda (Work Items: leitura e escrita); o card pode estar em outro projeto da
mesma organização do repositório. Falha fica visível em "Origem", na página da demanda, com o motivo e "Tentar de novo" (demands.operate), e é repetida como as escritas da
triagem. Produto de outro provedor, ou card de outra organização, não tem vínculo. PRs abertos
antes desta função não são vinculados.

**Movimentação do card entre colunas** (decisão 112). O card de onde a demanda veio pode
acompanhá-la no quadro do Azure DevOps. No cadastro do produto, a seção "Movimentação do card no
Azure DevOps" tem um lugar para cada momento da demanda, e cada lugar é o endereço do quadro de
um time (como o navegador mostra, sem filtros:
`https://dev.azure.com/org/Projeto/_boards/board/t/Time/Backlog%20items`) e o nome de uma coluna
desse quadro:

| Momento | Quando o card é movido |
|---|---|
| Análise | a análise começa (uma conta assumiu a etapa) |
| Desenvolvimento | o desenvolvimento começa |
| Testes | os testes começam |
| Homologação | a homologação começa |
| PR aberto | o pull request é aberto |
| PR concluído | o pull request é concluído no provedor (veja "Depois do PR aberto") |
| Recusada pelo Praxis | a análise recusa o pedido por estar fora do alcance (veja "Recusa na análise"); em geral a coluna de onde as pessoas pegam os cards |

No formulário, a coluna é o que liga o momento: sem coluna, o card não é movido ali; com coluna
e sem quadro, vale o quadro do momento de cima (para não repetir o endereço em cada momento). Os
quadros podem ser diferentes entre os momentos, de outro time e de outro projeto, desde que na
organização do produto. **Conferir quadros e colunas** (produto já salvo, com credencial) lê os
quadros no Azure DevOps, lista as colunas de cada um, preenche as sugestões dos campos e avisa
de coluna que não existe; não escreve nada. Salvar o produto não consulta o Azure DevOps: um
nome de coluna errado só aparece nessa conferência ou na primeira movimentação.

**Por tipo de card** (decisão 113). Quando um tipo de card fica em outro quadro ou usa outras
colunas (por exemplo, os Bugs no quadro de um time e as melhorias no de outro), a mesma seção
tem, abaixo dos momentos, as movimentações por tipo: o tipo, como o Azure DevOps o chama
(`Bug`, `Product Backlog Item`; vários separados por vírgula), e os momentos dele. O
formulário mostra as movimentações salvas e uma em branco para acrescentar outra.

- O card de um tipo informado segue só a movimentação do tipo. Momento sem coluna ali não move
  o card: a movimentação geral não é usada no lugar.
- Os cards dos outros tipos seguem a movimentação geral (os momentos de cima). Sem
  movimentação geral, eles não se movem.
- Cada tipo fica numa movimentação só. Movimentação por tipo sem nenhuma coluna é descartada ao
  salvar; com coluna e sem tipo, o salvamento é recusado.
- O tipo é o do card quando a demanda foi importada. O nome não é conferido no Azure DevOps: um
  tipo escrito errado é uma movimentação que nenhum card segue.

Regras:

- Só a demanda que nasceu de um card (importada ou aprovada na triagem) move card. Demanda
  criada à mão não tem card; demanda ligada não move o card da demanda de origem.
- Vale o cadastro do produto no instante do momento, não o que a demanda congelou: preencher a
  seção hoje já move os cards das demandas em curso no próximo momento delas.
- O mesmo momento de novo não move outra vez (etapa refeita depois de falha, pausa ou nova
  tentativa). Se alguém arrastar o card, ele fica onde a pessoa pôs até a demanda chegar a outro
  momento. Demanda devolvida a uma etapa anterior chegou a outro momento: o card volta para a
  coluna dessa etapa.
- O que o Praxis escreve no card: a coluna (no campo do próprio quadro); o estado que o quadro
  dá a essa coluna para o tipo do card; e, se o card não estiver numa área do time do quadro, a
  área padrão do time, que é o que faz o card aparecer no quadro. Coluna dividida recebe o card
  na metade "fazendo". A movimentação só é dada como feita depois de uma leitura que acha o
  card no lugar.
- Não depende da opção "Escrever no Azure DevOps" da triagem. Usa o token do produto, com Work
  Items (leitura e escrita).
- A demanda nunca espera pelo card nem falha por ele. Uma movimentação que falha fica em
  "Origem", na página da demanda, com o motivo e "Tentar de novo" (demands.operate), e é
  repetida sozinha (1 minuto, dobrando até 1 hora). Os motivos vêm ditos: coluna que o quadro
  não tem (com as que ele tem), tipo de card que o quadro não mostra (o quadro é de outro nível
  do backlog), quadro que não existe, token sem escrita, transição de estado que o processo do
  Azure DevOps recusa.
- Não há movimentação na pausa, na parada, no cancelamento, no encerramento sem PR nem no PR
  abandonado. Demanda cancelada não move mais o card.
- O quadro precisa ser do projeto do card (que pode não ser o projeto do repositório). O Praxis
  troca a área do card para a do time do quadro, mas não move card entre projetos: o Azure
  DevOps recusa, e o erro dele aparece na demanda.

Com a triagem no mesmo produto: o quadro da triagem costuma filtrar por estado (por exemplo
`System.State=New`). O card movido muda de estado e sai desse filtro; como ele já é demanda,
nada se perde. Card ainda não decidido na triagem nunca é movido.

**Limites.** Ligar a escrita depois grava a ordem dos cards já pontuados, de uma vez. O Praxis
não remove a tag de um card rejeitado que alguém reabre, nem a tag `Refinado_Praxis` de um card
cuja demanda foi cancelada e que voltou para a triagem (rejeitado depois, o card fica com as
duas tags). Um reordenamento que o próprio
Azure DevOps faça nos valores do campo de ordem é tratado como arrasto. O refinamento é escrito
em HTML: um campo configurado como Markdown no Azure DevOps não foi considerado. Um tipo de card
sem o campo de critérios de aceite (ou sem a descrição no formulário, como o Bug, que mostra os
passos para reproduzir) recebe o erro do Azure DevOps na escrita, visível e repetido; não há
desvio para outro campo. Texto que uma pessoa escreva dentro do bloco do Praxis faz o bloco
deixar de ser do Praxis: ele fica, e o próximo vai depois; esse texto também fica fora do pedido
lido pela captura e pela importação.

~~~http
GET /api/v1/intakes?product=ID_DO_PRODUTO&status=triaged&q=nfc-e&tag=Fiscal&size=25&page=1
~~~

Qualquer acesso autenticado. Filtra e pagina (decisão 120); todo parâmetro é opcional, e sem
nenhum a resposta traz todos os cards numa página:

| Parâmetro | O que seleciona |
|---|---|
| `product` | os cards de um produto |
| `status` | uma ou mais situações, separadas por vírgula ou repetindo o parâmetro |
| `q` | texto livre, até 400 bytes: o card tem todas as palavras, sem diferença de maiúsculas nem de acentos. Lê o número (também como `#N`), o título, a descrição, os critérios de aceite, o tipo, o estado e as tags do card; o resumo, as observações e a alternativa do parecer; o erro da triagem; quem decidiu e a justificativa |
| `tag` | uma tag do card; repetido, o card tem todas |
| `type` | o tipo do card (`Bug`, `Product Backlog Item`) |
| `classification` | a sugestão da triagem funda: `cancel`, `quote` ou `backlog` |
| `date`, `from`, `to` | um período, os dois extremos incluídos. `date` diz de qual data: `entered` (entrada na triagem, o padrão), `triaged` (fim da última triagem) ou `decided` (decisão de uma pessoa). `from` e `to` são um instante RFC 3339 ou um dia `AAAA-MM-DD`, tomado inteiro em UTC. O card sem a data pedida fica de fora |
| `size`, `page` | o tamanho da página, de 1 a 200, e a página, a partir de 1. Sem `size`, tudo vem numa página |

Um valor desconhecido é recusado com 400. A resposta traz, além de `intakes` e `products`:
`total` (os cards que os filtros selecionam), `page` (a página respondida: a última, quando a
pedida não existe mais), `pages`, `size`, `counts` (por situação, quantos cards os outros
filtros selecionam, qualquer que seja o `status` pedido) e `facets`: `tags`, `types` e
`classifications`, cada um uma lista de `value` e `count` com os valores que os cards do
produto pedido têm, quaisquer que sejam os outros filtros. A ordem é a de sempre: os que
aguardam decisão por score, os que estão em triagem, a fila, as falhas e os decididos, do mais
recente para o mais antigo.

Responde `intakes` (sem a descrição e os critérios de aceite do
card, que ficam no detalhe) e `products`, os produtos com a triagem ligada, cada um com
`daily_limit` e `capture` (a última leitura do quadro: `at`, `listed`, `created`, `updated`,
`truncated`, `error`) e `write` (a escrita no Azure DevOps está ligada). Cada item tem `status`
(`new`, `running`, `triaged`, `failed`, `approved`, `rejected`, `concluded`), `quartile` (o quartil
do card entre os cards com parecer do produto, 1 o mais alto; ausente com menos de quatro),
`card` (id, title, type, state, url, rev, fields, `tags`, as tags do card no quadro, e `order`,
o valor do campo de ordem lido), `triage` (score, summary,
alternative, grades, impacted, findings, commit, at), `stale` (há um parecer e uma nova
triagem na fila), `ungraded` (nomes dos critérios do agente sem nota no parecer, quando o card
voltou para a fila por um critério novo), `returned` (a aprovação desfeita pelo cancelamento da
demanda: demand_id, cancelled_by, cancelled_at e `approval`), `notice` (aviso da triagem ainda
não enviado: kind e at), `error`, `decision`, `demand_id` e `write`: o que vai para o card
(`comment` com text, mark, sent e written_at; `tags` com name e written_at; `order` com field,
written, written_at, moved, moved_at e found) e o estado das tentativas (`attempts`,
`last_at`, `next_at`, `error`).

Da triagem funda: cada produto traz `deep` (ligada) e `wait` (por que o próximo card dele espera);
`triage` traz `deep`, `classification` (`cancel`, `quote`, `backlog`), `nature` (`legal`,
`improvement`), `gaps` (quantas lacunas) e `partial`; e o item traz `deepen` (o que a próxima rodada
parte: run_id, by, at, text, card_changed), `rounds` (os pedidos de aprofundamento) e, concluído,
`decision.concluded`.

~~~http
GET  /api/v1/intakes/{id}
POST /api/v1/intakes/{id}/approve   {"kind": "improvement", "visual_proposal": false, "paused": false, "priority": false, "text": "opcional"}
POST /api/v1/intakes/{id}/reject    {"text": "justificativa"}
POST /api/v1/intakes/{id}/grades    {"grades": {"impact": 5}, "text": "justificativa"}
POST /api/v1/intakes/{id}/retriage
POST /api/v1/intakes/{id}/deepen    {"text": "o que falta"}
POST /api/v1/intakes/{id}/conclude  {"text": "opcional"}
POST /api/v1/intakes/{id}/stop
POST /api/v1/intakes/{id}/write
POST /api/v1/products/{id}/triage/capture
GET  /api/v1/products/{id}/triage/cards?filter=NÚMEROS_OU_ENDEREÇO
POST /api/v1/products/{id}/triage/import  {"cards": [101, 102]}
POST /api/v1/demands/{id}/card-link
POST /api/v1/demands/{id}/card-refinement
POST /api/v1/demands/{id}/card-move
POST /api/v1/demands/{id}/pull-request/check
GET  /api/v1/products/{id}/board-columns?board=ENDEREÇO_DO_QUADRO
~~~

O detalhe responde `intake` inteiro, `events` (o histórico), `runs` (as triagens, cujo id
serve em `/runs/{id}/activity`), `writing` (o produto escreve no Azure DevOps, ou há uma conclusão
pedida por uma pessoa) e `quartile` (como na listagem; ausente sem quartil). Da triagem funda, traz também `deep`, `dossier` (o dossiê inteiro; as
capturas são artefatos da execução `source.run_id`, ou `triage.run_id` quando vazio) e `conclusion`
(o comentário que a conclusão escreveria), e cada item de `runs` traz `deep`, `partial`, `repairs`,
`turns` (somados) e `cost_usd` (estimado; o da conversa da rodada, que não é a soma das aberturas:
a conversa reaberta informa o custo até ali). approve, reject, grades, deepen e conclude exigem demands.decide;
retriage, stop, write, capture, card-link e card-refinement, demands.operate. deepen, conclude e stop
respondem 409 fora da triagem funda ou do estado certo; deepen aceita texto vazio só para tentar de
novo uma rodada pedida que falhou ou foi parada. write pede agora as escritas pendentes do card (409 com a escrita desligada ou
sem nada pendente); card-link pede agora o vínculo do PR da demanda com o card (409 sem vínculo
pendente, 404 para demanda desconhecida); card-refinement pede agora o refinamento pendente da
demanda (409 sem refinamento pendente, com a demanda cancelada ou com a escrita desligada no
produto, 404 para demanda desconhecida). A demanda (GET /api/v1/demands/{id}) traz `card_link`: card, pr_url, linked_at e
o estado das tentativas; `card_refinement`: card, demand, run_id, approved_by, approved_at,
story, requirements, impacted, acceptance, `description` e `criteria` (written_at e `sent`, os
textos dos blocos que o Praxis mandou ao campo), `tag` (name, written_at) e o estado das
tentativas; e `triage`, na demanda aprovada na triagem: intake_id, `result` (o parecer da
triagem, como no card da triagem), stale, approved_by, approved_at e text. approve responde `intake` e `demand_id`.

card-move (demands.operate) pede agora a movimentação pendente do card da demanda e responde
`card_move` (409 sem movimentação pendente, 404 para demanda desconhecida). A demanda traz
`card_move`: card, moment (`analysis`, `development`, `testing`, `review`, `pr_open` ou
`merged`), board e column (o lugar como o cadastro tinha no momento), requested_at, moved_at e
state (o estado do card na coluna, depois de confirmada) e o estado das tentativas.
pull-request/check (demands.operate) consulta agora o PR/MR da demanda no provedor e responde
`status` (`pr_open`, `merged` ou `pr_abandoned`) e `pull_request`: 409 para demanda sem PR
aberto ou abandonado, 502 com o motivo quando o provedor recusa ou falha (o motivo também fica
na demanda), 503 numa instalação sem cliente dos provedores. A demanda traz `pull_request`:
state (`open`, `merged` ou `abandoned`), closed_at e closed_by (quando o provedor informa),
seen_at (quando o Praxis leu esse estado pela primeira vez), error e error_at (a consulta que
falha). board-columns (products) lê as colunas de um quadro com a credencial do produto e
responde `board` ("Time / Backlog") e `columns` (name, type `incoming`, `inProgress` ou
`outgoing`, split e `states`, o estado por tipo de card): 400 para endereço que não é o do
quadro de um time na organização do produto, 409 para produto sem credencial, 502 quando o
Azure DevOps recusa. Respostas de erro: 400
para tipo ausente, justificativa vazia ou nota fora de 1 a 5; 404 para card desconhecido;
409 para card em triagem, já decidido ou que já é demanda, ID interno em uso no produto e
captura em produto sem a triagem ligada; 502 quando o Azure DevOps recusa a leitura, com o
motivo e nunca com o token.

No cadastro do produto (POST e PUT /api/v1/products), a triagem vai em `triage`:

~~~json
{"enabled": true,
 "filter": "https://dev.azure.com/org/projeto/_boards/board/t/Time/Backlog%20items?System.State=New",
 "daily_limit": 30,
 "write": false,
 "order_field": "",
 "deep": {"enabled": false, "web_search": true, "timeout_minutes": 90, "max_parallel": 2},
 "criteria": [
  {"key": "impact", "name": "Impacto", "weight": 40, "source": "agent", "guide": "1 = …; 3 = …; 5 = …"},
  {"key": "reach", "name": "Alcance", "weight": 30, "source": "field", "field": "Custom.Alcance", "scale": "percent", "bands": [20, 40, 60, 80], "default": "50"},
  {"key": "cluster", "name": "Cluster de cliente", "weight": 20, "source": "field", "field": "Custom.Cluster_de_cliente", "scale": "options", "options": {"low": 1, "medium": 3, "high": 5}, "default": "high"},
  {"key": "effort", "name": "Esforço", "weight": 10, "source": "agent", "inverse": true, "guide": "…"}]}
~~~

`criteria` vazio recebe os critérios de fábrica. No PUT, `triage` sem a chave `deep` mantém a gravada.
Sem `triage`, ou com ela desligada e sem
endereço, o produto fica sem triagem.

## Verificações do produto

| Tipo | Exemplo de comando |
|---|---|
| Unitário Node | npm ci && npm test |
| Build | npm run build |
| Go | go test ./... |
| API | npm run test:api |
| Navegação | npm run test:e2e |

Configure comandos reproduzíveis e todos os fluxos relevantes, incluindo API e navegador.
Cada comando prepara e encerra seus serviços de teste. Para Playwright, use webServer
ou equivalente; um serviço iniciado em um container não permanece no comando seguinte.
O diretório de gates é compartilhado entre comandos, mantendo dependências instaladas.
Comandos não devem alterar arquivos versionáveis. Todos os gates são obrigatórios.

A imagem padrão contém Node 24, Go 1.26, Python 3 e Playwright/Chromium.
deploy/runner-java.Dockerfile exemplifica Java/Maven. Imagens próprias precisam preservar
Node, os CLIs dos agentes e usuário uid 1000. O adaptador não precisa estar na imagem: o
controlador monta o seu em /opt/praxis/adapter.mjs a cada trabalho e substitui o ENTRYPOINT
da imagem (decisão 87).
Cada produto precisa de ambiente de teste configurado; não há conexão automática a produção.

### Testes de navegação web (navegar)

Para produtos web em Linux, a plataforma traz o comando `navegar` (deploy/navegador, com o
[guia para agentes](../deploy/navegador/GUIA.md)): roda as suítes **Playwright** do produto com
uma configuração da plataforma que produz o contrato de evidência (o mesmo do `robo` dos
produtos Windows) e mostra o navegador ao vivo no painel. Um gate de navegação usa o tipo
**Navegação** (browser):

~~~sh
# Produto com playwright.config.* na raiz (herdado: pasta de testes, webServer, baseURL...)
npm ci && navegar executar
# Produto sem configuração do Playwright: pasta das suítes, servidor e endereço
navegar executar --servidor "node servidor.js" --url http://127.0.0.1:3000 testes/navegacao
~~~

- **Configuração do produto:** o `navegar` herda o `playwright.config.*` da pasta atual (ou
  `--config`) sem exigir mudança nas suítes nem na configuração; a plataforma troca só
  relatórios, pastas de saída, prints, trace e vídeo. Opções do Playwright passam direto
  (`--grep`, `--project`, `--retries`). Para reproduzir fora do `navegar`, `navegar config`
  mostra a configuração da plataforma e as variáveis que ela lê.
- **Servidor da aplicação:** sobe e desce pelo `webServer` do Playwright (na configuração do
  produto ou com `--servidor`/`--url`); nada fica rodando entre comandos do gate.
- **Evidências** em PRAXIS_EVIDENCE (que o controlador recolhe para `gates/NN-nome/`):
  `xunit.xml`, `relatorio/index.html` (relatório HTML do Playwright, com trace e vídeo das
  falhas), `prints/` (um print do estado final de cada caso e um em toda falha, com `FALHA`
  no nome), `resumo.json` e `resumo.txt`, no mesmo formato do robo. Volume contido: até 20
  prints de casos aprovados (`--prints N`; acima disso saem também do relatório), todos os
  de falhas, trace e vídeo só de falhas. Nas etapas de agente, as evidências vão para
  `/out/navegar` e viram arquivos da execução. Conferências intermediárias com print:
  `conferir(page, 'nome')` (veja o guia).
- **Andamento:** uma linha por caso, ação e conferência (`-> Caso`, `ok`/`FALHOU`,
  `<- APROVADO/REPROVADO`), ao vivo no painel; resumo no fim; código de saída diferente de
  zero se algum caso falhou ou se nada foi executado.
- **Tela ao vivo:** nos produtos com gate de Navegação, as etapas e esses gates ganham o botão
  **Ver tela**; quando o `navegar` roda, o Chromium abre com janela numa tela virtual do
  container e o painel a mostra, só para assistir (mesmo modal e mesma garantia das VMs
  Windows). `--lento 300` deixa uma pausa entre ações para demonstrações; `--sem-tela` roda
  sem janela.
- **Imagem e entrega:** a imagem padrão traz Node, `@playwright/test` 1.58.2, Chromium e o
  Xvnc; o controlador entrega a ferramenta a cada execução (somente leitura em
  `/opt/praxis/navegador`), então ela evolui sem imagem nova. Se o produto instalar o
  próprio `@playwright/test`, o `navegar` usa o dele; prefira a versão da imagem, porque com
  outra o Chromium daquela versão é baixado na execução (rede, cerca de 600 MB em
  node_modules/.cache). Firefox e WebKit não estão na imagem. Imagens próprias de produto precisam do
  Playwright, do Chromium e do lançador `navegar` (veja deploy/runner.Dockerfile).

## Produtos Windows

Para código que só compila e testa em Windows (Delphi, por exemplo), o produto usa a
plataforma **Windows (VM descartável)**. Cada etapa e cada verificação sobem uma VM
nova a partir de uma imagem pronta e a destroem ao terminar. O disco da VM é uma
sobreposição sobre a imagem: ocupa só o que a etapa grava e some com ela.

**Comando de preparo da VM.** O cadastro de um produto Windows aceita um comando opcional
(`setup_command`, até 8.192 caracteres) que roda pelo cmd em toda VM de etapa e de
verificação, depois da cópia do workspace e antes do agente ou do gate, na mesma sessão e
com as variáveis do ambiente de teste já carregadas. Serve para o que a compilação precisa
e não convém gravar na imagem: credencial de um compartilhamento de rede
(`cmdkey /add:servidor /user:%REDE_USUARIO% /pass:%REDE_SENHA%`), mapeamento de unidade
(`net use`). Usuário e senha ficam no ambiente de teste (cofre) e o comando cita só as
variáveis: trocar a senha é editar o cadastro, sem refazer imagem. Código de saída
diferente de zero falha a etapa ou a verificação com "Falha no comando de preparo da VM do
produto" (código 93). O comando vale como o restante do cadastro: fica na cópia que a
demanda carrega; os valores das variáveis são sempre os atuais. Ele roda na pasta do
workspace e não deve alterar arquivo versionado. Não existe em produto Linux.

**1. Criar a imagem** (uma vez por toolchain), em deploy/windows:

~~~powershell
.\start.ps1 -Template delphi -Name delphi-12        # instala o Windows
# Na VM: instale e ative o Delphi e o que mais o build exigir.
# Na VM, como administrador: \\host.lan\Data\prepare-runner.cmd
.\start.ps1 -Name delphi-12 -SaveImage delphi-12   # desliga e salva a imagem
~~~

prepare-runner.cmd instala servidor SSH, Node, Git, Claude Code, Codex e Python 3.12
com Robot Framework e Pillow, desliga a conversão de fim de linha do Git, a atualização
automática do Windows e do navegador, a suspensão e a proteção de tela, e instala o **agente de sessão**
(session-agent.cmd, que precisa estar na mesma pasta; start.ps1 copia os dois para o
compartilhamento). Pode ser executado de novo numa imagem já preparada. A pasta das
imagens é IMAGES_DIR em deploy/windows/config.env.

A atualização automática do navegador também é parada pelo controlador em toda VM, antes do
primeiro trabalho dela (uma vez por VM, marca em `C:\w\navegador.quieto`): assim vale para as
imagens já gravadas. Enquanto o navegador troca de versão, páginas deixam de abrir por minutos
(`net::ERR_ABORTED`) no meio da etapa que precisava delas.

**Canal de execução** (PRAXIS_VM_CHANNEL). Com `session`, etapas e verificações rodam na
área de trabalho do usuário que o Windows loga automaticamente no boot: programas com
janela aparecem, automação de interface e capturas de tela funcionam. O controlador
grava o trabalho no compartilhamento antes de subir a VM; o agente de sessão (tarefa
agendada no logon, versão de protocolo 1) o executa e devolve a saída por arquivos, que
o controlador acompanha ao vivo. Sem trabalho no compartilhamento, como numa instância
aberta por uma pessoa, o agente encerra sem fazer nada. Com `ssh`, o
comando roda pela sessão SSH, sem área de trabalho (sessão 0); serve às imagens sem o
agente de sessão. Uma imagem sem o agente com o canal `session` falha dizendo isso, quando
o limite de boot (10 min) termina com o Windows respondendo e sem o marcador de pronto. Não
há espera mais curta: com várias VMs subindo ao mesmo tempo, só o logon da área de trabalho
leva minutos.

O SSH continua instalado e ativo em todas as imagens: além de canal `ssh`, é o canal de
supervisão. No canal `session`, se o agente não assumir o trabalho, ou se a etapa estourar
o tempo ou terminar sem código de saída, o controlador coleta um diagnóstico por SSH
(processos da área de trabalho com linha de comando, tarefa e log do agente, sessões) antes de destruir a VM
e o grava, mascarado, no run.log ou na saída da verificação. A etapa nunca é repetida
pelo SSH automaticamente: trocar de canal é configuração explícita. O diagnóstico tem
prazo próprio (até 60 s de SSH e 20 s de consulta ao Docker), então também sai quando o
limite de tempo da etapa já expirou, e sempre termina com o que o host vê do container
(estado, pausado ou não, CPU, memória e o fim do log), que responde mesmo com o Windows
congelado.

**Sinal de vida e VM travada** (canal `session`). Enquanto o trabalho roda, o script
entregue a cada boot mantém um processo de batimento no mesmo console (`start /b`, sem
janela nova nem roubo de foco) que regrava a cada 5 s um contador em `session.alive` no
compartilhamento, com ou sem saída do comando, e para quando o código de saída aparece.
O controlador só verifica que o conteúdo mudou entre leituras, medindo o tempo pelo
próprio relógio (o relógio do Windows na VM difere do host, em geral por horas, e para
num congelamento). Sinal parado por mais de PRAXIS_VM_HANG_MINUTES depois de o agente de
sessão assumir: o controlador declara **"VM travada: sem sinal de vida há N min"**, coleta
o diagnóstico, destrói a VM e falha a etapa ou a verificação, sem esperar o limite de
tempo. Uma compilação longa e silenciosa não é afetada. VM travada é falha de
infraestrutura: o motor repete **uma vez**, numa VM nova, a etapa (do mesmo commit, sem
contar ciclo de retrabalho) ou a verificação, com o evento "VM travada: nova tentativa"
na linha do tempo; uma segunda travada na mesma etapa e ciclo falha a demanda, e na mesma
verificação conta como verificação reprovada, como antes. Não exige imagem nova nem muda
o protocolo do agente de sessão. O canal `ssh` não tem sinal de vida: só o limite de
tempo encerra um trabalho travado.

-SaveImage grava o disco já compactado (qemu-img convert -c): blocos vazios são
descartados e o restante é comprimido. `.\start.ps1 -CompactImage <imagem>` recompacta
uma imagem antiga; o original só é trocado depois de conferido. As duas operações
produzem um disco único, mesmo quando a origem é uma sobreposição sobre outra imagem.

**Em Linux** os scripts equivalentes são deploy/windows/abrir-imagem.sh (abre uma imagem
pronta numa instância, como camada sobre a imagem), salvar-imagem.sh (grava a instância
como imagem nova, em disco único), instalar-imagem.sh e empacotar-imagem.sh (pacote .zip
com SHA-256 para levar uma imagem de um servidor a outro). Eles leem a pasta de imagens de
PRAXIS_VM_IMAGES_DIR, no .env do projeto, e guardam as instâncias em `instancias`, ao lado
dela. O passo a passo está em [PRODUCAO.md](../PRODUCAO.md#4-imagens-de-vm-windows). Em
Windows, um pacote é gerado com
`docker run --rm -v D:\Windows_vm:/images:ro -v D:\praxis-pacotes:/out alpine sh -c "apk add --no-cache zip && cd /images && zip -0 -r /out/NOME.zip NOME && cd /out && sha256sum NOME.zip > NOME.zip.sha256"`.

**2. Apontar o controlador** para a mesma pasta, em .env (Docker) ou no ambiente:

~~~
PRAXIS_VM_IMAGES_DIR=D:/Windows_vm
~~~

**3. Cadastrar o produto** com plataforma Windows e o nome da imagem (delphi-12).

| Variável | Padrão | Uso |
|---|---|---|
| PRAXIS_VM_IMAGES_DIR | vazio (desativado) | Pasta das imagens, como o daemon Docker a enxerga |
| PRAXIS_MAX_VMS | 2 | Valor inicial do limite de VMs (demandas Windows simultâneas e total de VMs ligadas, trabalhando ou à espera). Depois que os limites são salvos na página Recursos, vale o do painel |
| PRAXIS_VM_USER / PRAXIS_VM_PASSWORD | Docker / admin | Usuário do Windows criado pelo template |
| PRAXIS_VM_NETWORK | vazio | Rede Docker entre controlador e VMs; o compose já define |
| PRAXIS_VM_CONTAINER_IMAGE | dockurr/windows | Imagem do container que hospeda a VM |
| PRAXIS_VM_CHANNEL | session | `session` (área de trabalho; exige o agente de sessão na imagem) ou `ssh` (sessão 0, para imagens sem o agente) |
| PRAXIS_VM_HANG_MINUTES | 5 | Minutos sem sinal de vida para declarar a VM travada (canal `session`) |
| PRAXIS_VM_DISK_CACHE | unsafe | Cache do disco da VM no QEMU. O disco é descartado com a VM, então por padrão nada é forçado para o disco do servidor, o que acelera extração do workspace, boot e build. `none` volta à gravação direta |
| PRAXIS_VM_GATES | shared | `shared`: as verificações de uma rodada usam uma VM só. `isolated`: uma VM para cada verificação. Só vale com `PRAXIS_VM_REUSE=off` |
| PRAXIS_VM_REUSE | demand | `demand`: uma VM serve todas as etapas e verificações de uma demanda (canal `session`). `off`: cada etapa e cada rodada de verificações liga a sua VM |
| PRAXIS_VM_WARM | 1 | VMs de cada imagem em uso que ficam ligadas, à espera da próxima demanda (0 a 8; 0 desliga). Cada uma ocupa a RAM do template |
| PRAXIS_VM_IDLE_MINUTES | 15 | Minutos que a VM de uma demanda espera pela etapa seguinte antes de ser descartada |

**KVM no host do Docker.** As VMs precisam de `/dev/kvm`. Em Linux ele é nativo: basta a
virtualização ativa na BIOS (`ls /dev/kvm` confirma). Em Windows com Docker Desktop (WSL2)
o kernel traz o KVM como módulo, não o carrega sozinho e o perde quando o motor do Docker
desliga por ociosidade. Não há passo manual: o controlador, antes de cada VM, e o
deploy/windows/start.ps1 carregam o módulo. Para conferir ou carregar à mão:

~~~powershell
docker run --rm --privileged --pid=host alpine nsenter -t 1 -m -- sh -c "test -e /dev/kvm || modprobe kvm_amd || modprobe kvm_intel; ls -l /dev/kvm"
~~~

Se o comando não mostrar `/dev/kvm`, a virtualização está desligada na BIOS.

O repositório entra na VM e sai dela como arquivos no compartilhamento, nunca arquivo a
arquivo pela rede (num repositório de 36 mil arquivos isso custava de 11 a 40 minutos por
VM):

- **Entrada:** o controlador grava os arquivos em 4 partes (`workspace.0.tar` a
  `workspace.3.tar`) e a lista `workspace.list` (tamanho, data e caminho de cada arquivo).
  A VM extrai as 4 partes ao mesmo tempo em C:\w\workspace com o `tar` do Windows, pelo
  script `workspace.ps1`. O custo está em criar cada arquivo dentro da VM, por isso as
  partes em paralelo. Cada `tar` é iniciado pelo .NET, não por `Start-Process`: no Windows
  PowerShell 5.1 este perde o código de saída de um processo que termina rápido, e um
  workspace pequeno era dado como "Falha ao extrair o workspace" (visto numa VM real em
  2026-11-26). O repositório do snapshot é criado sem compressão, porque é descartável.
- **Saída:** a VM compara o que tem com a lista e entrega só o que mudou: os arquivos novos
  e alterados em `workspace.out.zip` e, em `workspace.out.list`, o que mudou e o que foi
  removido. Uma etapa que alterou três arquivos devolve três arquivos. Se essa entrega
  falhar, a VM devolve tudo num `workspace.out.tar` e o controlador espelha.
- **Desconfiança:** o que vem da VM não é confiável. Nomes que saem do workspace são
  confinados ou recusados, nada é gravado ou removido através de link, a lista precisa
  bater com o zip antes de qualquer alteração, e um arquivo cortado não altera nem remove
  nada. Um trabalho que termina antes de entregar (cancelado, travado) deixa o workspace
  como estava.

A imagem precisa do `tar.exe` e do PowerShell do Windows (os dois vêm no Windows 10 1803 e
posteriores).

**Uma VM para as verificações da rodada.** As verificações de uma rodada de testes rodam
na mesma VM, uma depois da outra: cada uma trabalha segundos ou minutos, e uma VM própria
custava um boot e o repositório de novo (8 a 13 minutos para 30 segundos de trabalho). A
rodada continua começando numa VM nova. Cada verificação roda no seu próprio `cmd`, então
variáveis e a pasta atual de uma não chegam à outra; arquivos e processos que ela deixa,
sim (o que uma compilou a seguinte encontra). O limite de tempo de cada verificação conta
a partir do momento em que ela começa, sem o boot. A pasta de evidências é esvaziada antes
de cada uma e recolhida depois. Todos os comandos da rodada já estão no compartilhamento
quando a VM liga, e ela os executa em sequência sem esperar o controlador, gravando para
cada um a saída (`gate.N.out`), a entrega do que mudou e o código de saída (`gate.N.rc`);
o controlador só acompanha. O motivo: o Windows guarda uma cópia da listagem de uma pasta de
rede e não enxerga, por minutos, um arquivo que o controlador cria no compartilhamento
depois que o trabalho começou. Se uma verificação passa do limite ou a VM trava, a VM é
descartada e as verificações restantes rodam cada uma numa VM nova. Com
`PRAXIS_VM_GATES=isolated`, ou no canal `ssh`, cada verificação volta a ter a sua VM.

O controlador registra no log, ao fim de cada VM, a linha "Fases da VM" com o tempo de
boot, de entrada do workspace, do trabalho com a saída e o total.

**Uma VM por demanda** (`PRAXIS_VM_REUSE=demand`, o padrão no canal `session`). A análise, o
desenvolvimento, os testes, cada verificação e a homologação de uma demanda rodam, um
depois do outro, na mesma VM, como na máquina de um desenvolvedor. O que se ganha é o boot
e a cópia do repositório, que deixam de se repetir a cada etapa e a cada rodada de
verificações. Como funciona:

- **A VM espera trabalhos.** Ao ligar, ela roda um laço que procura o próximo trabalho no
  compartilhamento (`job.N.go` e a pasta `job.N`, com o que uma VM de um trabalho só
  encontraria na raiz). O controlador grava o trabalho e acompanha saída, sinal de vida e
  código de saída pelos mesmos arquivos de sempre, dentro da pasta do trabalho. Para a VM
  enxergar o que o controlador grava depois do boot, o Samba do container sobe com
  `smb3 directory leases = no` (o cache de listagem que escondia arquivos novos por minutos).
- **Só o que mudou viaja.** O controlador guarda o que a VM tem em `C:\w\workspace`
  (tamanho, data e conteúdo de cada arquivo). Antes de cada trabalho manda apenas os
  arquivos que diferem do commit da etapa, mais a lista do que apagar. Os arquivos
  versionados da VM ficam sempre iguais ao commit; dos que não estão no commit, a VM
  mantém só os que o git ignora (saída de compilação: `.dcu`, `.exe`, `bin/`). Arquivo não
  versionado e não ignorado deixado por uma etapa é apagado antes da seguinte. Os
  arquivos que não mudaram mantêm a data que já tinham na VM, então a compilação
  incremental funciona.
- **Processos e pastas de trabalho.** Cada trabalho roda dentro de um objeto de trabalho
  do Windows: ao fim, os processos que ele iniciou e deixou abertos (o programa testado,
  um servidor de compilação) são encerrados. Aplicativos da loja do Windows ativados pelo
  sistema ficam fora disso. `C:\w\input`, `C:\w\out` e `C:\w\auth` são apagadas no
  início de cada etapa, e a credencial do agente também ao fim; a pasta do trabalho no
  compartilhamento (credencial e saída ainda sem máscara) é removida quando ele termina.
- **O que uma etapa deixa para a seguinte:** saída de compilação, arquivos fora do
  workspace (temporários, perfil do usuário), programas instalados, mapeamentos de rede e
  o registro do Windows. É o custo aceito desta opção. O que garante a entrega continua
  igual: o patch é calculado pelo controlador sobre o commit, e as verificações rodam
  sobre os arquivos versionados do commit testado.
- **Quando a VM é descartada:** a demanda abriu o PR, parou para um humano (proposta,
  regra de negócio, impasse, falha, pausa, cancelamento) ou ficou
  `PRAXIS_VM_IDLE_MINUTES` sem trabalho; o trabalho estourou o tempo, travou ou terminou
  sem entregar o workspace (o estado da VM passa a ser desconhecido: o trabalho seguinte
  usa outra VM e recebe o repositório inteiro). Uma VM nunca serve duas demandas.
- **VMs à espera** (`PRAXIS_VM_WARM`). Para cada imagem de produto Windows ativo, o
  controlador mantém VMs já ligadas e sem demanda; a primeira etapa de uma demanda pega
  uma delas em vez de esperar o boot, e outra é ligada no lugar. Uma VM à espera é
  trocada depois de 24 h; se o boot dela falha, a próxima tentativa é em 10 min.
- **Limite.** O limite de VMs (página Recursos) vale para o total de VMs ligadas, e
  nenhuma VM é ligada sem a reserva do servidor (veja Recursos). Quando uma demanda precisa
  de uma VM e o limite foi atingido, sai primeiro uma VM à espera e depois a VM de demanda
  parada há mais tempo (a demanda dela pega outra na etapa seguinte).
- **Recursos.** Na página Recursos, a VM aparece como "VM da demanda", com a demanda e a
  etapa ou verificação em andamento, ou "à espera".

O log do controlador traz, por trabalho, "Workspace da VM mantida" (arquivos enviados,
mantidos e removidos) e "Fases da VM mantida" (espera pela VM e envio, entrada do
workspace, o trabalho e a saída).

As verificações do produto são executadas pelo **cmd**, dentro de C:\w\workspace,
como um arquivo .cmd: várias linhas são aceitas e o código de saída decide o gate.
Exemplo Delphi: `call "C:\Program Files (x86)\Embarcadero\Studio\23.0\bin\rsvars.bat" && msbuild App.dproj /t:Build /p:Config=Release`.
Para PowerShell, chame `powershell -NoProfile -File build.ps1`.
Execute programas da pasta atual com o prefixo `.\` (`.\Testes.exe`): o shell dos agentes
define NoDefaultCurrentDirectoryInExePath e não encontra o executável sem o prefixo.

Saída de compilação não versionada (.dcu, .exe, .dll, Win32/, Win64/, __history/ e
similares) nunca entra na entrega, mesmo sem .gitignore no produto. Arquivos já
versionados continuam valendo: alterá-los entra no patch normalmente.

### Testes de navegação (robo)

A plataforma traz um robô de testes de interface pronto, derivado da automação de testes de um time de
QA: o comando `robo` e a biblioteca `uirobot.UIRobot` de Robot Framework (deploy/robo, com o
[guia para agentes](../deploy/robo/GUIA.md)). O controlador o entrega a cada boot de VM, em
etapas e verificações, em C:\w\robo e no PATH; Python, Robot Framework e Pillow vêm da
imagem. Ele abre o programa, acha cada campo pelo nome do componente no .dfm do próprio
snapshot (ou pelo rótulo, campo de dados, texto ou caminho), usa mouse e teclado reais da
sessão, lê textos, listas (TListView, TListBox) e mensagens (do Windows e do Delphi) e tira
prints. Os agentes de teste e homologação são orientados a usá-lo em vez de automação
improvisada; nas etapas, as evidências ficam em C:\w\out\robo e viram arquivos da execução.

O que é de um produto fica no repositório do produto: as suítes e as palavras-chave próprias
(entrar no sistema, abrir uma tela pelo menu, consultar o banco de teste) em `.resource`.
Um gate de navegação usa o tipo **Navegação** (browser), por exemplo:

~~~bat
call "C:\Program Files (x86)\Embarcadero\Studio\23.0\bin\rsvars.bat"
dcc32 -B -Q -NSSystem;Winapi;Vcl;Data;Vcl.Imaging;System.Win -E. App.dpr || exit /b 1
call robo executar tests\navegacao
~~~

`robo executar` mostra o andamento passo a passo (aparece ao vivo no painel), imprime um
resumo e sai com código diferente de zero se algum caso falhou. `robo inspecionar --abrir
App.exe` mostra o que o robô enxerga em cada janela; `robo palavras` lista as palavras-chave.
Chame-o com `call` dentro do comando do gate (é um .cmd).

**Contrato de evidência** (vale para qualquer ferramenta): o gate recebe em PRAXIS_EVIDENCE uma
pasta (no Windows, `C:\w\workspace\.praxis-evidencias`; no Linux,
`/workspace/.praxis-evidencias`). Ao fim de cada gate o controlador move o que estiver
nela para os artefatos da execução de testes, em `gates/NN-nome/`, e põe o `resumo.txt` na
saída do gate se a ferramenta não o imprimiu. A pasta nunca conta como alteração do produto.
O robo grava ali xunit.xml (resultado por caso), resumo.json e resumo.txt, log.html,
report.html, output.xml e prints/.

Uma notificação do Windows (toast) por cima do controle não reprova o caso: o clique espera
até 15 segundos ela sumir. Imagens novas já saem do `prepare-runner.cmd` com as notificações
desligadas.

### Tela da VM no painel (somente visualização)

Enquanto uma etapa ou uma verificação de produto Windows roda, o painel mostra o botão
**Ver tela** no cartão do agente e no da verificação (Equipe), no card do quadro e na
execução em andamento da página da demanda. Ele abre a área de trabalho da VM ao vivo,
redimensionada para caber na janela (também no celular): dá para ver o robô operando a
aplicação. Enquanto o Windows inicia, o painel avisa que a VM está inicializando; quando a
execução termina, mostra que a VM foi descartada, sobre a última imagem recebida.

É **somente visualização**, garantido no controlador: o navegador recebe apenas imagens
(JPEG, cerca de uma por mudança na tela, com espera de até 2 s quando nada muda); só o
controlador fala com a VM, por VNC, e só pede pixels. Teclado, mouse e área de
transferência de quem assiste nunca chegam à VM. Assiste quem tem a permissão
`screen.view` (a tela pode mostrar dados do ambiente de teste; o papel Leitor de fábrica
não a tem). Nenhuma porta da VM fica exposta na rede: no controlador nativo a porta
VNC do container é publicada só em 127.0.0.1, como o SSH; no compose, o controlador usa a
rede interna PRAXIS_VM_NETWORK. Com PRAXIS_VM_CHANNEL=ssh a tela existe, mas o trabalho roda
na sessão 0 e não aparece nela.

Requisitos e limites: virtualização (KVM) no host Docker; a VM tem saída de rede e o
agente é administrador dentro dela; a senha do Windows (e do SSH) é a fixa do template,
alcançável somente a partir do host, pendência de endurecimento registrada em
docs/ARQUITETURA.md. Cada verificação sobe a sua VM (cerca de 20 a 35 segundos de boot
pelo SSH; veja os tempos do canal `session` em docs/VALIDACAO.md). Licenças do Windows e
do toolchain são do operador.

## Fluxo

A página **Fluxo** (em Operação, para qualquer usuário autenticado) mede as rodadas das
etapas e as demandas em dois períodos lado a lado, para comparar antes e depois de uma
publicação (decisão 88). As datas e o produto ficam no endereço da página
(`#/fluxo?a=AAAA-MM-DD..AAAA-MM-DD&b=...&produto=ID`); sem elas, B são os últimos 7 dias e A
os 7 anteriores. Os dias são os do fuso da instalação. A página é lida quando abre e quando
os períodos mudam, não a cada poucos segundos.

- **Rodadas:** só rodadas de etapa com agente (análise, desenvolvimento, testes,
  homologação). Iniciadas no período, terminadas no período e as horas delas, do início ao
  fim de cada rodada, com preparação e verificações.
- **Resultado funcional:** a rodada terminou com um parecer sobre o trabalho que o
  controlador aceitou: aprovou, devolveu com defeito, ou parou com parecer por algo que só
  uma pessoa decide. A taxa não conta as rodadas em que o ambiente de teste estava fora e
  nenhum agente começou; elas aparecem à parte.
- **Rodadas sem resultado, por causa:** ambiente de teste fora, entrega recusada pelo
  controlador (o parecer ou os arquivos que o agente deixou no workspace da VM), tempo
  esgotado sem parecer, agente parou sem concluir, conta do agente, infraestrutura ou VM
  (inclusive o git do controlador e o transporte do workspace), verificação oficial
  interrompida, reinício do controlador, pausa ou cancelamento, outra causa, e sem registro
  da causa (rodadas antigas sem texto de erro).
- **Salvas pela fase 1:** pareceres recusados e corrigidos na sessão do agente e entregas
  parciais quando o tempo acabou.
- **Demandas:** com rodada no período, que abriram o PR/MR no período, horas de rodada por
  PR e o tempo da criação da demanda até o PR (mediana e máximo).
- **Paradas esperando uma pessoa:** quantas, por tipo, e quanto esperaram até a demanda
  voltar a andar; as ainda abertas são contadas à parte.
- **Passagens por etapa:** média e máximo de vezes que uma demanda entrou em cada etapa.
- **Sessões e bancada (decisão 89):** as rodadas que retomaram a conversa do papel, as que
  começaram conversa nova e as de antes da fase ("sem registro", nunca contadas como zero):
  terminadas, taxa funcional, mediana de minutos de agente, entradas de testes e de
  homologação e achados novos por entrada (achado de defeito com identificador que a demanda
  ainda não tinha); os motivos de conversa nova; bancada quente e fria, com a mediana do
  preparo; e, das demandas que abriram PR no período, as entradas por etapa até o PR.
- **O que devolve a demanda (decisão 92):** as entradas de testes e de homologação julgadas pela
  regra contra as de antes dela ou com ela desligada ("sem registro"): entradas, quantas
  devolveram a demanda e defeitos novos por entrada nas duas; só nas julgadas, os achados que
  devolvem a demanda por base, as observações declaradas pelas etapas, os defeitos registrados
  como observação pelo controlador por motivo (sem base, sem reprodução, fora do uso conhecido),
  as observações reabertas e as entradas perdidas pela regra; e a mediana de minutos de agente
  em testes e em homologação.
- **Verificações por commit (decisão 93):** as rodadas das verificações oficiais com o
  resultado por commit, por gatilho (fim do desenvolvimento, começo dos testes, fim dos
  testes): executadas e reaproveitadas, horas executadas e horas poupadas pelas reaproveitadas,
  devoluções ao desenvolvimento sem testador (das quais no começo dos testes) e rodadas que não
  viraram resultado (interrompidas, ambiente); contra as rodadas de testes de antes ("sem
  registro"), executadas com as horas e as do reuso hermético.
- **Livro de evidências (decisão 94):** por etapa, as entradas com o livro, as provas criadas e
  citadas por entrada, os critérios cobertos pela verificação oficial do commit, as provas que
  caíram por motivo, as contestadas, os critérios sem prova nas homologações aprovadas e a
  mediana de minutos de agente de testes e de homologação; contra as entradas de testes e de
  homologação de antes ("sem registro").
- **Depois da análise (decisão 95):** as paradas depois da análise por causa (escopo, acesso,
  custo, falha do Praxis, outra), com quantas, abertas, mediana e máximo de horas; as decisões
  tomadas sem uma pessoa por tipo; os cards de acompanhamento abertos e citados; os critérios
  com ressalva aceita e pendente; e as entradas de testes e de homologação com o registro contra
  as de antes (quantas, quantas terminaram `blocked` por problema anterior, quantas declararam,
  quantas foram devolvidas na sessão). E as verificações oficiais comparadas com a base (decisão
  96): comparações, verificações rodadas na base, reaproveitadas, horas na base, as que deixaram
  de devolver a demanda (por casos e inteiras), casos cobertos, as que ainda devolveram e as
  comparações sem base.
- **Triagem funda (decisão 114):** aparece quando houve alguma no período: rodadas terminadas,
  falhas, paradas por uma pessoa e parciais; mediana de minutos e do custo estimado de uma rodada
  com parecer; custo somado e quantas rodadas o informaram; cards com parecer e, por card,
  as rodadas e o tempo somado. Na API, em `triage`.

A mesma medida está na API:

~~~http
GET /api/v1/metrics/flow?from=2026-12-14&to=2026-12-20&product=ID_DO_PRODUTO
~~~

`from` e `to` são dias inclusivos (`AAAA-MM-DD`); sem eles, os últimos 7 dias; o período vai
até 366 dias. Data inválida, início depois do fim ou período longo demais respondem 400.
`product` é opcional. A resposta traz `from`, `to`, `product`, `zone`, `classes` (chave e
nome de cada causa, na ordem), `total` e `stages` (por etapa: `started`, `finished`,
`running`, `hours`, `functional`, `considered`, `functional_rate`, `outcomes`, `lost` por
causa com `runs` e `hours`, e `saved`), `demands` (`with_runs`, `with_pr`,
`pr_without_event`, `hours_per_pr`, `hours_per_pr_demand`, `lead_hours_median`,
`lead_hours_max`), `stops` (`count`, `open`, `median_hours`, `max_hours`, `by_kind`),
`passes` (por etapa: `demands`, `mean`, `max`), `sessions` (`resumed`, `new` e `unrecorded`, cada
um com `finished`, `considered`, `functional`, `functional_rate`, `agent_minutes_median`,
`check_entries`, `new_findings` e `new_findings_per_entry`; `new_reasons`; `warm` e `cold` com
`runs` e `preparation_seconds_median`; `cold_reasons`; `by_reason`, com `runs` e
`preparation_seconds_median` por motivo da bancada (em VM separa `vm_kept`, `vm_restored` e
`vm_new`); `demands` com `with_pr` e
`entries_per_stage` por classe), `convergence` (`recorded` e `unrecorded`, cada um com
`entries`, `returned`, `new_defects`, `blocking`, `blocking_by_basis`, `observations`,
`demoted`, `reopened`, `refused`, `returned_per_entry`, `new_defects_per_entry`,
`blocking_per_entry`, `observations_per_entry` e `agent_minutes_median` por etapa),
`commit_checks` (`recorded` e `unrecorded`, cada um com `rounds`, `executed`, `reused` e
`executed_hours` por gatilho, `saved_hours`, `returned_without_tester`, `checks_only`,
`operational` e `environment`), `evidence_book` (`recorded` e `unrecorded`, cada um com
`entries`, `created`, `cited`, `gates`, `fell` por etapa, `fell_by`, `contested`,
`created_per_entry`, `cited_per_entry`, `published`, `uncovered` e `agent_minutes_median` por
etapa), `autonomy` (`after`, as paradas depois da análise com `count`, `open`, `median_hours`,
`max_hours` e `by_kind` por causa `scope`, `access`, `cost`, `platform` e `other`; `decisions` por
tipo; `cards`; `cited`; `reserved`; `pending`; `recorded` e `unrecorded`, cada um com `entries`,
`blocked`, `declared` e `not_stopped`; `baseline` com `rounds`, `executed`, `reused`, `hours`,
`cases`, `covered`, `whole`, `not_covered` e `unavailable`), `cost` (decisões 97 e 98: `stops`
com `count`, `open`, `median_hours` e `max_hours`; `extensions`; `arbitrations` por
resultado `upheld`, `overturned`, `failed` e `no_account`; `triggers` por gatilho; `arbiter_hours`),
`contract` (decisão 99: `demands`, `with_questions`, `questions`, `by_kind`, `kept`, `changed`,
`marked`, `pending`, `analysis_stops`, `analysis_stops_max`, `analysis_stops_per_demand`,
`premises`, `scope_premises`), `recovery` (decisão 100: `by_class` com `tried`, `resolved`,
`exhausted` e `cost` por classe; os mesmos totais; `hours` e `median_hours` em nova tentativa;
`stops` das paradas por falha do Praxis com `count`, `open`, `median_hours` e `max_hours`;
`resumed`; `unclassified`; `texts`, os textos mascarados dos erros sem classe com `count`, até
10, só para quem tem a permissão de configurações) e `undated_runs`. Valores sem base (nenhuma
rodada, nenhum PR) vêm `null`. Fora `recovery.texts`, a resposta não traz títulos, textos de
erro nem identificadores de demanda ou de rodada.

As rodadas gravadas a partir desta versão guardam a causa (`lost`, nas execuções); nas
antigas a causa é deduzida do texto do erro.

## API

Autenticação: Authorization: Bearer CHAVE (chave de acesso), ou o cookie de sessão do
painel. Cada rota de escrita exige uma permissão do papel de quem chama (veja "Usuários,
papéis e permissões"); sem ela a resposta é 403. Chaves de integração são diferentes das
credenciais dos harnesses. Um cliente MCP usa a mesma chave pelo endpoint MCP (veja "Endpoint
MCP"), que só aceita a chave no cabeçalho.

~~~http
POST /api/v1/demands
Authorization: Bearer CHAVE
Idempotency-Key: minha-demanda-123
Content-Type: application/json

{
  "product_id": "ID_DO_PRODUTO",
  "kind": "improvement",
  "ref": "1674",
  "visual_proposal": false,
  "title": "Exportar as vendas em CSV",
  "description": "O financeiro precisa baixar as vendas do período selecionado.",
  "acceptance": "Filtros e totais devem corresponder aos da tela.",
  "stage_harness": {
    "analysis": "random",
    "development": "claude",
    "testing": "codex",
    "review": "random"
  },
  "paused": false,
  "priority": false
}
~~~

Resposta 201; repetição idempotente responde 200 com o mesmo ID.
Mesma chave com outro conteúdo responde 409. Chaves são isoladas por acesso de integração.
kind é obrigatório e não tem padrão: "bug" (correção), "improvement" (melhoria) ou "test"
(teste de um card já desenvolvido; veja "Demanda de teste"); ausente ou inválido responde
400. Com "test", test_branch é obrigatório: a branch do repositório do produto em que o card
foi desenvolvido, diferente da branch de destino (ausente, inválida ou igual ao destino
responde 400); nos outros tipos, test_branch responde 400. A demanda de teste devolve
`test` (branch, e depois head_sha, o commit em teste, e pushed_sha, o commit com os testes
publicados) e `stage` "testing". visual_proposal (padrão false) só é aceito numa melhoria; true
numa correção responde 400. ref (o ID interno) é obrigatório: o número do card do board ou
outro identificador, até 40 letras sem acento, números, hífen ou sublinhado. Ele dá o nome da
branch (`hotfix/T_<ref>` numa correção, `T_<ref>` numa melhoria) e é único entre as demandas
não canceladas do produto, sem diferenciar maiúsculas: repetido responde 409 (a repetição
idempotente com a mesma Idempotency-Key não conta). Num teste, o ref não nomeia branch, pode
repetir o de uma demanda já terminada e deixa de valer para a unicidade quando o teste termina. Na importação de cards, ref é o número do
card. paused e priority são opcionais (padrão false). Com "paused": true a demanda nasce em
espera e nenhum agente a assume até alguém chamar retry. Com "priority": true ela passa
à frente das demandas sem prioridade.

Enquanto nenhum agente assumiu a demanda (coluna Backlog), o pedido pode ser alterado;
depois disso a rota responde 409:

~~~http
PUT /api/v1/demands/{id}
Content-Type: application/json

{"kind": "bug", "visual_proposal": false, "title": "…", "description": "…", "acceptance": "…", "stage_harness": {"development": "codex"}}
~~~

O PUT substitui o pedido inteiro: kind também é obrigatório nele, com as mesmas regras.
ref é opcional no PUT (ausente mantém o atual) e segue as regras da criação; não muda numa
demanda importada de um card. Trocar o tipo ou o ref troca o nome da branch. Com kind "test",
o PUT leva test_branch (obrigatório); trocar para test ou de test muda também a etapa em que
a demanda espera no Backlog (testes ou análise).

### Quadro na API

GET /api/v1/board é a fonte do quadro, da lista, de Sua vez, do selo do menu e da Visão geral
(o painel o lê em toda atualização). A resposta traz `now`, `columns` (as colunas do motor,
`core.BoardColumns`, usadas por mover card, pelas demandas ligadas e pelos avisos), `lanes`
(as cinco raias do painel, em ordem, cada uma com `id` e `name`: `analysis` Análise,
`development` Desenvolvimento, `testing` Testes, `review` Homologação e `publish` Pull
request), `cards` e `agents`. Cada card traz, além de título, produto, tipo, status, etapa,
ciclo, prioridade, score, dono atual (`holder`), etapas anteriores (`steps`), motivo de atenção
(`attention`) e ações permitidas pelo estado (`actions`):

- `ref`: o ID interno ou o número do card do Azure DevOps (ausente sem ele);
- `column`: a coluna do motor (`core.Column`);
- `lane`: a raia (`core.Lane`), que é a etapa em que a demanda está (o Backlog e a fila da
  análise estão em `analysis`, e também a demanda à espera da decisão sobre demanda ligada,
  mesmo quando a etapa já avançou; a publicação e o PR aberto, em `publish`), vazia para
  demanda concluída sem PR, cancelada ou com PR concluído ou abandonado no provedor (status
  `merged` e `pr_abandoned`, coluna `done`, sem ações; `note` diz como o PR terminou);
- `group`: dentro da raia, `running` (um agente ou o controlador trabalha nela), `merge` (PR/MR
  aberto) ou `queued` (todo o resto: na fila, em espera ou esperando uma pessoa); vazio junto
  com `lane`;
- `family`: com quem está a vez. `you` (uma pessoa decide: proposta, regra de negócio, demanda
  ligada, problema preexistente, critério não verificável, impasse), `run` (em execução), `idle` (na fila, aguardando
  conta, pausada, concluída sem PR, cancelada, PR concluído ou PR abandonado), `fail` (parada: limite de ciclos, falha,
  publicação que falhou, nenhuma conta elegível, produto inativo) e `done` (PR aberto). A
  atenção decide antes do status: uma demanda aguardando conta sem nenhuma combinação possível
  é `fail`. A fila de Sua vez são as famílias `you` e `fail`.
- `human_check`: "Finalizado, precisa de conferência e testes humanos" quando a demanda foi
  entregue com critério aceito sem verificação (ausente nas outras).
- `given_up`: "Praxis não concluiu" numa demanda encerrada sem conclusão (status `given_up`,
  coluna `done`, sem raia, família `idle`, ações `reopen` e `cancel`; `note` traz o motivo).
- `can_give_up`: a demanda está numa parada e pode ser encerrada sem conclusão (fora de
  `actions`, por ser uma escolha secundária da parada).
- `question.ask`: a pergunta do coordenador a uma pessoa, ainda sem resposta, que o card mostra
  primeiro.
- `steps[].entries`: quantas vezes a demanda entrou naquela etapa (decisão 88). Rodadas
  seguidas da mesma etapa, como uma nova tentativa, contam uma vez. O card mostra as
  passagens só quando alguma etapa passa de 1. GET /api/v1/demands/{id} traz o mesmo em
  `passes` (etapa e quantidade), que a página da demanda mostra sempre.

O painel não deriva raia, grupo nem família: só os desenha.

### Proposta da melhoria

Quando a análise de uma melhoria é aprovada, a demanda fica com status
`awaiting_approval` (etapa analysis) e a proposta em `proposal` (understanding, proposal,
impacts, affected_routines, acceptance_criteria, `user_story` com who, what e why,
`requirements`, run_id, agent_id, created_at e, depois da aprovação, approved_by e
approved_at; com proposta visual, `screens`). Propostas feitas antes do refinamento não têm
`user_story` nem `requirements` e continuam sendo aprovadas e seguidas como antes. As devoluções ficam
em `proposal_returns` (by, at, text e, quando houver, id, images com name e size, e visual),
da mais antiga para a mais recente.

Proposta visual: `screens` é a lista de telas validadas (title, description, before,
after, marks com n, text, x e y), com before e after relativos à saída da execução
`proposal.run_id`. Cada execução de análise aprovada guarda as suas em `screens` do
registro da execução (GET /api/v1/demands/{id} traz as execuções): são as versões da
proposta. As imagens saem pela rota de artefatos da execução, com `?inline=1`.

~~~http
POST /api/v1/demands/{id}/proposal/approve

POST /api/v1/demands/{id}/proposal/return
Content-Type: application/json

{"text": "Faltou considerar o relatório de comissões, que usa o mesmo cálculo.", "visual_proposal": false}
~~~

Com prints, a devolução vai em multipart/form-data: `text` (obrigatório), `visual_proposal`
(true, 1 ou on liga a proposta visual a partir da próxima análise) e `images` repetido,
até 6 imagens PNG, JPG, WebP ou GIF verdadeiras (pelos bytes iniciais), até 5 MB cada e
20 MB no total (GET /api/v1/limits, em return_images). Excesso de imagens, tipo falso,
texto ausente ou campo desconhecido respondem 400; tamanho acima do limite, 413. O nome é
saneado e leva o número da imagem e a extensão do tipo real. As imagens são gravadas antes
de a devolução ser registrada; devolução recusada não deixa arquivo.

~~~bash
curl -X POST "$PRAXIS/api/v1/demands/ID/proposal/return" -H "Authorization: Bearer $TOKEN" \
  -F 'text=A coluna de comissão precisa ficar ao lado do total, como no print.' \
  -F 'visual_proposal=true' -F 'images=@print.png'
~~~

GET /api/v1/demands/{id}/proposal/returns/{id-da-devolução}/{nome} mostra a imagem no
lugar, a qualquer papel que lê a demanda; só imagens listadas na devolução.

Aprovar leva a demanda ao desenvolvimento (evento proposal_approved) e, numa demanda de card
do Azure DevOps com a escrita ligada no produto, registra o refinamento a escrever no card
(`card_refinement`; veja "Refinamento no card", na Triagem de cards). Devolver exige o
texto (sem espaços nas pontas, até 10.000 caracteres; senão 400) e a devolve à análise
sem contar ciclo (evento proposal_returned com o texto). As duas rotas exigem a permissão
`demands.decide`, gravam o nome do acesso e respondem 409 fora de `awaiting_approval`
ou com execução ativa, e 404 para demanda inexistente. Nesse estado, pause e retry são
recusados; cancel continua disponível.

### Regra de negócio da correção

O parecer tem o objeto anulável `business_rule` (changes, current_rule, source, change),
obrigatório na análise e na homologação aprovadas de uma correção e opcional no
desenvolvimento. Quando a análise ou a homologação diz "yes" ou "uncertain", a demanda fica
com status `rule_blocked` na etapa que bloqueou e a declaração em `rule_block` (com stage,
run_id, agent_id e created_at). A bandeira do desenvolvimento fica em `rule_flag`. As
decisões humanas ficam em `rule_decisions` (action "accepted" ou "converted", stage, rule,
by, at, text e, numa conversão depois do desenvolvimento, keep), da mais antiga para a mais
recente. No quadro, o card tem atenção `rule_blocked` e as ações accept_rule e convert_rule.

~~~http
POST /api/v1/demands/{id}/rule/accept
Content-Type: application/json

{"text": "Aceito para o atacado; o varejo continua com 10%."}

POST /api/v1/demands/{id}/rule/convert
Content-Type: application/json

{"keep": true, "text": "Fica só o cálculo do desconto; a mudança na tela de pedidos sai."}
~~~

Aceitar (texto opcional, corpo pode ser vazio) segue como correção: da análise para o
desenvolvimento; da homologação para a publicação do mesmo commit homologado (evento
rule_accepted). Converter exige o texto; `keep` é obrigatório quando o bloqueio foi na
homologação (true mantém as alterações na branch, false volta a branch ao commit de origem
e zera ciclo e achados) e é ignorado quando foi na análise. A demanda vira melhoria e volta
à análise na fila (evento converted, com quem, de qual etapa e se manteve as alterações).
Textos até 10.000 caracteres. As duas rotas exigem a permissão `demands.decide` e respondem 400
para texto inválido ou keep ausente, 409 fora de `rule_blocked` ou com execução ativa, e
404 para demanda inexistente. Nesse estado, pause e retry são recusados; cancel continua
disponível.

### Demanda ligada

O parecer tem o objeto anulável `linked_demand` (source, title, contract,
acceptance_criteria), considerado só na análise aprovada. Declarado, a demanda fica com status
`link_pending` e a declaração em `link` (product_id, product_name, run_id, agent_id,
declared_at, then, decision, undone, pr_url, branch, commit, followed_at). A decisão fica em
`link.decision` (action "created" ou "skipped", demand_id e kind da ligada, text, by, at); as
desfeitas por cancelamento da ligada, em `link.undone`. A ligada tem `linked_from`
(demand_id, product_id, product_name, title, source). No quadro, o card tem atenção
`link_pending` e as ações create_link (se o produto recebe demandas) e skip_link, e os campos
`link` (a outra demanda: role, demand_id, title, product, status, column, pr_url) e
`waiting_link`. GET /demands/{id} traz também `link` com a outra demanda.

~~~http
POST /api/v1/demands/{id}/link/create
Content-Type: application/json

{"kind": "bug"}

POST /api/v1/demands/{id}/link/skip
Content-Type: application/json

{"text": "A API já devolve o status no campo situacao."}
~~~

As duas exigem `demands.decide` e respondem a demanda de origem; 400 para tipo ou texto
inválido (até 10.000 caracteres), 409 fora de `link_pending`, com execução ativa ou com
produto só referência/inativo, 404 para demanda inexistente. Eventos: link_pending,
link_created (e created na ligada), link_skipped, link_followed (nas duas), link_cancelled,
link_ignored.

### Critério não verificável

O parecer de desenvolvimento, testes e homologação tem a lista `unverifiable` (criterion, needs,
tried, proven; vazia quando não há; veja "Critério que a plataforma não verifica"). Declarado, a
demanda fica com status `unverifiable_pending` na etapa que declarou e os itens em
`unverifiable` (items com criterion, needs, tried, proven, stage e, depois da decisão, decision
"accept" ou "insist", by, at e text; stage, run_id, agent_id e created_at da última
declaração). No quadro, o card tem atenção `unverifiable_pending` e a ação decide_unverifiable.
Entregue com critério aceito, a demanda tem `human_check: true` e, com a escrita no quadro
ligada, `card_check` (card, project, comment, tag, found e o estado da escrita). Documentos
gravados antes não têm esses campos e continuam valendo.

~~~http
POST /api/v1/demands/{id}/unverifiable
Content-Type: application/json

{"unverifiable": ["accept", "insist"], "text": "Use o simulador do coletor em tools/coletor."}
~~~

Uma escolha por critério pendente, na ordem em que aparecem; `text` é obrigatório quando
alguma é "insist" (até 10.000 caracteres). A conversa com o Praxis não sugere esta decisão.
Exige `demands.decide`; 400 para texto inválido ou ausente ao insistir, 409 fora de
`unverifiable_pending`, com execução ativa ou com escolhas que não batem com os pendentes, 404
para demanda inexistente. Eventos: unverifiable_declared, unverifiable_pending,
unverifiable_decided, human_check, card_commented, card_tagged, card_write_failed,
card_check_not_found, card_check_skipped. Sem orientação ao insistir, a resposta diz em palavras o
que falta: o caminho que a etapa deve tentar para comprovar o critério.

### Encerrar sem conclusão e reabrir

~~~http
POST /api/v1/demands/{id}/give-up
Content-Type: application/json

{"text": "A homologação não tem a impressora fiscal; o suporte testa na loja e decide se segue."}
~~~

Encerra sem conclusão uma demanda parada (falha, limite, impasse ou decisão pendente), com o motivo
obrigatório (até 10.000 caracteres). Exige `demands.operate`; 400 sem motivo, 409 fora de uma
parada ou com execução ativa, 404 para demanda inexistente. A demanda fica com status `given_up` e
o campo `given_up` (by, by_kind, at, reason, situation, cause, stops, attempts, status, stage,
iteration, stop_event_id, branch, commit, branch_error e, depois de reaberta, reopened com by, at e
text); `GET /api/v1/demands/{id}` traz também `given_up` com `mark` e `report` (o relatório em
texto). Numa demanda que a análise recusou (decisão 117), o campo traz `refusal` (run_id,
agent_id e items), a resposta da página traz `refused` e a marca é "Fora do alcance do Praxis";
no quadro, o card vem com `refused`. Com a escrita no quadro ligada, `card_notes` guarda as escritas no card (a do encerramento
e a de cada reabertura, com id, kind, card, project, comment, tag, found e o estado da escrita).

~~~http
POST /api/v1/demands/{id}/reopen
Content-Type: application/json

{"text": "O comando da verificação foi corrigido no cadastro; rode de novo e siga."}
~~~

Reabre uma demanda encerrada sem conclusão na etapa e no ciclo onde parou, com a orientação
obrigatória. Exige `demands.decide` e é só de uma pessoa; 400 sem orientação, 409 para demanda
que não está encerrada sem conclusão. `retry` e `pause` numa demanda `given_up` respondem 409
pedindo a reabertura. Eventos: given_up, reopened, card_commented, card_tagged, card_write_failed,
card_check_not_found, card_check_skipped. Documentos gravados antes não têm esses campos e
continuam valendo.

### Trocar a rota e escada da causa

~~~http
POST /api/v1/demands/{id}/next-route
Content-Type: application/json

{"text": "O problema está no cálculo do desconto; comece por ele.", "strategy": "change_approach"}
~~~

Leva a etapa parada de análise ou de desenvolvimento ao próximo degrau da rota de escalonamento do
produto e devolve a demanda à fila. `text` e `strategy` são opcionais (a estratégia vale com texto).
Exige `demands.decide`; 400 para estratégia fora da lista, 409 sem próximo degrau (com o motivo),
fora de uma parada ou numa demanda encerrada sem conclusão. A demanda passa a ter `stage_harness`,
`stage_model` e `route_rung` da etapa; evento `route_changed` (e `route_started` quando a etapa
começa na rota).

`POST /api/v1/demands/{id}/guide` e `POST /api/v1/demands/{id}/cycles` aceitam `strategy`
opcional. O produto tem `attempts_per_cause` (2 a 5; 0 ou ausente é 3) e `routes`
(`{"analysis": [{"harness": "codex", "model": "gpt-5"}], "development": [...]}`); o formulário
envia `"escalation": true` junto, e um cliente que não envia mantém os valores salvos.
`GET /api/v1/demands/{id}` traz `routes` (por etapa: `rungs`, `in_force`, `harness`, `model`,
`next` ou `why`, `possible`; `possible` só é `true` com um próximo degrau: uma rota esgotada traz
`why` com o motivo). Uma autorização de `guide` ou `more_cycles` aceita, em `conditions`,
`strategy` (uma das estratégias ou `any`) e `template`. `GET /api/v1/system` traz `strategies`
(id, name, meaning), `template_fields`, `attempts` (min, max, default), `route_stages` e
`route_rungs`. Documentos gravados antes não têm esses campos e continuam valendo.

### Resposta à pergunta do coordenador

`POST /api/v1/questions/{id}/answer` com `{"text": "..."}` e sem `action` responde em palavras a
pergunta do coordenador a uma pessoa (`ask` na pergunta: text, by, at, reply, replied). Não decide
a parada: grava a resposta (evento `person_answered`) e reabre a análise da parada, dentro dos
tetos do coordenador. Responde quem administra o coordenador, quem responde pelo produto ou pela
demanda, ou quem a escada alcançou (403 para os outros); 409 quando a parada não tem pergunta do
coordenador, quando ela já foi respondida ou quando a parada terminou. A resposta é a pergunta como
a pessoa a vê (`ask`, `can_reply` e, num produto sem responsável, `no_owner`). Com `action`, a rota
continua decidindo a parada como antes. Evento da pergunta: `person_asked`.

### Anexo (material de apoio)

Uma demanda pode levar um arquivo .zip com logs, prints, exemplos ou protótipos. Os
agentes de análise, desenvolvimento, testes e homologação recebem o conteúdo extraído,
somente para consulta, fora do código (/input/anexos no container, C:\w\input\anexos na
VM Windows); os gates não recebem. Não inclua senhas, tokens nem dados pessoais
desnecessários: o conteúdo não é mascarado e fica visível a todos que podem ler a demanda.

Para criar com anexo, envie multipart/form-data com o mesmo JSON no campo `demand` e o
zip no campo `attachment`. A demanda e o anexo são gravados juntos: um agente nunca
começa sem o anexo. Idempotency-Key considera também o conteúdo do zip.

~~~bash
curl -X POST https://praxis.exemplo/api/v1/demands \
  -H "Authorization: Bearer CHAVE" \
  -H "Idempotency-Key: minha-demanda-124" \
  -F 'demand={"product_id":"ID_DO_PRODUTO","kind":"bug","title":"Erro 500 ao salvar pedido","description":"Logs e print no anexo."};type=application/json' \
  -F "attachment=@material.zip;type=application/zip"
~~~

Enquanto a demanda está no Backlog, o anexo pode ser incluído ou trocado
(PUT /api/v1/demands/{id}/attachment, multipart com o campo `attachment`) e removido
(DELETE na mesma rota). Depois que um agente assume, o PUT responde 409: o anexo não pode
mais ser trocado nem incluído. O DELETE continua valendo, para tirar um anexo enviado por
engano: o zip é apagado do controlador, a demanda guarda quem removeu e quando
(`attachment_removed`), as etapas seguintes não recebem o material e são avisadas de que
ele foi retirado (as etapas já concluídas trabalharam com ele). Enquanto uma etapa está em
execução o DELETE responde 409: pause a demanda ou aguarde a etapa terminar. Cada inclusão,
troca ou remoção entra na linha do tempo com o nome de quem agiu. GET na mesma rota baixa
o zip; GET /api/v1/limits informa os limites.

Validação no envio: zip legível e sem senha; até PRAXIS_ATTACHMENT_MAX_MB (padrão 50 MB)
compactado, cinco vezes esse valor descompactado e 500 arquivos. São recusados caminhos
absolutos ou com "..", links simbólicos, nomes repetidos (ignorando maiúsculas), nomes
inválidos no Windows (CON, NUL, `: * ? " < > |`, ponto ou espaço no fim) e caminhos com
mais de 200 caracteres. Excesso de tamanho responde 413; os demais problemas, 400 com o
motivo. O envio tem prazo proporcional ao limite (pelo menos 64 KiB/s); as outras rotas
mantêm o limite de 30 s do servidor.

Quando a demanda parou por "Limite de ciclos atingido" ou por impasse entre etapas,
POST /api/v1/demands/{id}/cycles com {"additional": 2, "text": "..."} (1 a 10) a devolve
ao desenvolvimento com os achados pendentes; o novo limite vale só para ela. `text` é a
orientação para as etapas seguintes: opcional no limite de ciclos, obrigatória no impasse.
Nesse estado, retry é recusado.

POST /api/v1/demands/{id}/guide com {"text": "..."} orienta e retoma uma demanda parada, na
mesma etapa; POST /api/v1/demands/{id}/move com {"to": "testing" | "review" | "done", "text":
"..."} move o card (veja "Quadro"). As duas exigem demands.decide e o texto; respondem 400
sem ele ou com coluna inválida e 409 quando o estado não permite. A demanda concluída sem PR
tem `status` `closed` e o movimento em `moves` (from, to, stage, by, at, text); as
orientações ficam em `human_notes`.

O produto fica congelado na demanda quando ela é criada. Para uma demanda existente usar
os limites de tempo atuais do cadastro (da etapa e de cada verificação de mesmo nome),
POST /api/v1/demands/{id}/limits: só esses limites mudam, a ação fica na linha do tempo e
uma demanda parada por falha é retomada. Na página da demanda, "Aplicar limites do cadastro"
aparece em Mais ações enquanto houver diferença.

As fontes de consulta congeladas ficam em `sources` da demanda (slug, product_id, name,
repo_url, branch, commit, purpose, paths, use e path, resolved_at; `use` é `consult` ou
`build`, e `path` é o caminho de uma fonte de compilação). POST /api/v1/demands/{id}/sources
as resolve de novo e POST /api/v1/demands/{id}/sources/include inclui uma "quando pedida"
(veja "Fontes de consulta"); `sources` dentro de `product` é a lista do cadastro congelada
na criação. Na criação e na edição (POST e PUT /demands), `mentions` é uma lista de slugs
de fontes do produto (opcional; os `@slug` do texto se somam a ela; menção fora da lista
responde 400); na resposta, `mentions` traz `product_id` e `slug` de cada fonte mencionada e
`included_sources` as incluídas depois (`product_id`, `slug`, `by`, `at`). No produto,
`slug` (vazio: gerado do nome; numa edição, vazio mantém o atual), `reference_only` e
`sources` (`product_id`, `branch`, `purpose`, `paths`, `mode`: `always` ou `on_demand`)
entram e saem pelas rotas de produto; a lista resumida de produtos (sem products.manage)
traz `slug`, `reference_only` e `sources` só com `product_id`, `slug`, `name` e `mode`.

| Método | Rota | Uso |
|---|---|---|
| GET | /healthz | Saúde do processo |
| POST / DELETE | /api/v1/session | Login web com {"email","password"} ou {"token"} / logout |
| GET | /api/v1/me | Quem está autenticado: nome, tipo (user ou key), papel, permissões e must_change |
| PUT | /api/v1/me/password | Trocar a própria senha ({"current","new"}; só usuário) |
| GET | /api/v1/users | Listar usuários (users.manage) |
| POST | /api/v1/users | Cadastrar usuário ({"name","email","role","password"}; a senha é provisória) |
| PUT / DELETE | /api/v1/users/{id} | Alterar (nome, e-mail, papel, enabled, senha opcional) / apagar usuário |
| GET | /api/v1/roles | Papéis, com quantos usuários e chaves usam cada um, e o catálogo de permissões (users.manage ou integrations.manage) |
| POST | /api/v1/roles | Criar papel ({"name","description","permissions"}) (users.manage) |
| PUT / DELETE | /api/v1/roles/{id} | Alterar / apagar papel (409 se for o Administrador ou estiver em uso) |
| GET / POST | /api/v1/products | Listar (resumo; cadastro completo com products.manage) / cadastrar produto (products.manage) |
| PUT | /api/v1/products/{id} | Atualizar configuração para novas demandas |
| POST | /api/v1/products/{id}/notify/test | Enviar aviso de teste ao webhook do produto ou da instalação (products.manage): 200 com `destination` (produto ou instalação), 409 sem webhook, 502 com o erro do destino |
| GET | /api/v1/products/{id}/cards | Listar os cards do Azure DevOps do produto, com o filtro em `filter` (demands.create); veja "Importar cards do Azure DevOps" |
| POST | /api/v1/products/{id}/cards/import | Importar os cards escolhidos como demandas, cada card uma vez (demands.create) |
| GET | /api/v1/products/{id}/auto-import | A última leitura da importação automática do produto: `enabled` e `state` |
| POST | /api/v1/products/{id}/auto-import/run | Ler agora o quadro da importação automática e criar as demandas dos cards novos (demands.operate) |
| GET | /api/v1/products/{id}/triage/cards | Listar os cards que o filtro em `filter` seleciona e dizer onde cada um está para a triagem: `new`, `triage`, `other` ou `demand` (demands.operate) |
| POST | /api/v1/products/{id}/triage/import | Pôr os cards escolhidos (`cards`, de 1 a 50 números) na fila da triagem do produto, mesmo fora do filtro do cadastro; o card rejeitado na triagem de outro produto passa para a deste (decisão 119) (demands.operate) |
| GET / POST | /api/v1/agents | Listar / cadastrar conta (agents.manage) |
| PUT | /api/v1/agents/{id} | Atualizar conta ou rotacionar credencial |
| GET / POST | /api/v1/demands | Listar / abrir demanda (JSON, ou multipart com anexo; kind obrigatório) |
| GET | /api/v1/demands/{id} | Pedido, coluna do quadro, execuções, gates e eventos |
| PUT | /api/v1/demands/{id} | Editar o pedido enquanto está no Backlog (demands.create) |
| GET | /api/v1/demands/{id}/attachment | Baixar o zip anexado (qualquer autenticado) |
| GET | /api/v1/demands/{id}/stream | Fluxo (text/event-stream) que avisa quando a demanda mudou: evento `change` a cada mudança do que GET /demands/{id} devolve, sem dados da demanda. Termina sozinho em 10 minutos; o cliente reconecta |
| PUT / DELETE | /api/v1/demands/{id}/attachment | Incluir ou trocar o anexo enquanto está no Backlog / remover o anexo, no Backlog ou depois, salvo com etapa em execução (demands.create) |
| GET | /api/v1/limits | Limites do anexo e das imagens de uma devolução |
| GET | /api/v1/board | Quadro: colunas do motor, raias, cards (situação, raia e grupo, dono atual, etapas anteriores, marcas, motivo de atenção, ações permitidas) e nomes dos agentes; veja "Quadro na API" |
| GET | /api/v1/runs/{id}/artifacts | Lista de evidências para download |
| GET | /api/v1/runs/{id}/artifacts/{arquivo} | Baixar evidência autenticada; com `?inline=1`, um print (png, jpg, gif, webp) é exibido no lugar, para a galeria "Imagens da execução" da página da demanda |
| GET | /api/v1/runs/{id}/activity?after=N | Ações da execução com seq maior que N (até 500 por chamada) |
| GET | /api/v1/team | Agentes, o que cada um faz agora e verificações em execução |
| GET | /api/v1/environments | Ambientes por demanda (decisão 101): cada um com a demanda, o estado, o endereço, o disco e as datas; `used_bytes` contra `max_bytes`; `waiting`, as demandas que esperam disco |
| POST | /api/v1/demands/{id}/environment/restart | Reinicia o serviço do ambiente da demanda que não está rodando (decisão 102): parada no prazo do cadastro, à força depois dele, e subida com os dados. Responde 202 e roda em segundo plano. Exige `demands.operate` |
| POST | /api/v1/demands/{id}/environment/restore | Restaura o ambiente da demanda que não está rodando da referência do produto, no mesmo endereço: o que a demanda gravou se perde. Responde 202 e roda em segundo plano. Exige `demands.operate` |
| POST | /api/v1/demands/{id}/environment/remove | Remove o ambiente da demanda que não está rodando (serviço, rede e dados); a próxima etapa cria um novo da referência. Exige `demands.operate` |
| GET | /api/v1/resources | Uso do servidor (processador, memória, disco), histórico da última hora, consumo por demanda, por imagem e por container, e as demandas que aguardam recursos do servidor (`waiting`, com o motivo) |
| GET | /api/v1/settings | Limites de execução em vigor: `max_concurrent`, `max_vms` e `reserve_percent`; e as sessões por papel: `role_sessions` (`on`/`off`; vazio é ligado), `session_max_entries`, `session_max_mb`, `role_account_wait_minutes`, `bench_max_gb`, `bench_idle_days` (zero é o padrão); e a regra do que devolve a demanda: `convergence` (`on`/`off`; vazio é ligada; decisão 92); e as verificações uma vez por commit: `commit_checks` (`on`/`off`; vazio é ligado; decisão 93); e o livro de evidências: `evidence_book` (`on`/`off`; vazio é ligado; decisão 94); e o problema anterior tratado separadamente: `preexisting_separate` (`on`/`off`; vazio é ligado; decisão 95); e o teto de custo e a arbitragem: `cost_ceiling` e `arbitration` (decisões 97 e 98); e o contrato da análise: `analysis_contract` (`on`/`off`; vazio é ligado; decisão 99); e a nova tentativa automática depois de falha do Praxis: `auto_retry` (`on`/`off`; vazio é ligada; decisão 100); e o ambiente por demanda: `demand_environments` (`on`/`off`; vazio é ligado), `environment_max_gb`, `environment_keep_hours`, `environment_idle_days` (zero é o padrão; decisão 101) |
| PUT | /api/v1/settings | Altera os três limites (1 a 64, 1 a 64 e 0 a 50) e os campos das sessões por papel (omitidos ficam como estavam); valem na hora. Exige `settings.manage` |
| GET | /api/v1/screens/{id}/frame?after=N | Tela da VM Windows em andamento, somente visualização: 200 JPEG (X-Screen-Version) se mudou desde N, 204 sem mudança em 2 s, 202 VM inicializando, 404 execução encerrada. O ID vem no campo `screen` de /team, /board e /demands/{id} |
| POST | /api/v1/demands/{id}/pause | Pausar (na fila, aguardando ou em execução) e preservar artefatos |
| POST | /api/v1/demands/{id}/bench/reset | Recomeçar as sessões dos papéis e a bancada (decisões 89 e 90): apaga as conversas, as notas, os workspaces e os caches dos papéis; a próxima entrada de cada papel começa conversa nova (`removed`). 409 com a etapa em execução ou sem nada para recomeçar, 404 sem a demanda. Evento `bench_reset` com quem pediu. Exige `demands.operate` |
| POST | /api/v1/demands/{id}/retry | Liberar demanda pausada ou retomar com nova sessão; numa parada por falha do Praxis, zera as tentativas da classe; numa demanda que espera uma nova tentativa automática, roda na hora (decisão 100) |
| POST | /api/v1/demands/{id}/prioritize | Ligar a prioridade |
| POST | /api/v1/demands/{id}/deprioritize | Desligar a prioridade |
| POST | /api/v1/demands/{id}/cycles | Permitir mais ciclos após o limite ou decidir um impasse ({"additional": N, "text": "orientação"}); no teto de custo, ampliar ({"additional": N, "hours": H, "text": "orientação"}) |
| POST | /api/v1/demands/{id}/limits | Trazer para a demanda os limites de tempo atuais do cadastro |
| POST | /api/v1/demands/{id}/sources | Atualizar as fontes de consulta: resolve de novo o commit de cada fonte pelo cadastro atual; com mudança, invalida os aceites de teste e homologação (200 com a demanda); sem mudança, 409 dizendo que nada foi alterado (demands.operate) |
| POST | /api/v1/demands/{id}/sources/include | Incluir uma fonte "quando pedida" que a demanda não recebeu ({"product_id"} ou {"slug"}): resolve só ela, invalida os aceites de teste e homologação (200 com a demanda); 409 no Backlog, com etapa em execução, fora das fontes do produto ou já entregue (demands.operate) |
| POST | /api/v1/demands/{id}/contract | Responder o contrato da análise (decisão 99): {"answers": [{"id": "Q1", "option": "approve", "text": "opcional"}], "all_recommended": true}. Resposta parcial fica gravada e a demanda continua esperando; com tudo respondido, segue. 409 fora da espera do contrato, com pergunta ou opção inválida, ou opção que pede texto sem ele. Exige `demands.decide` |
| POST | /api/v1/demands/{id}/proposal/approve | Aprovar a proposta de uma melhoria e seguir para o desenvolvimento; numa demanda que espera o contrato, responde a pergunta da proposta e a demanda espera o resto |
| POST | /api/v1/demands/{id}/proposal/return | Devolver a proposta à análise ({"text": "o que faltou"}, ou multipart com prints) |
| GET | /api/v1/demands/{id}/proposal/returns/{rid}/{nome} | Imagem de uma devolução, exibida no lugar |
| POST | /api/v1/demands/{id}/rule/accept | Aceitar a mudança de regra de uma correção bloqueada ({"text": "opcional"}); numa demanda que espera o contrato, responde a pergunta da regra |
| POST | /api/v1/demands/{id}/rule/convert | Converter uma correção bloqueada em melhoria ({"keep": true/false, "text": "…"}) |
| POST | /api/v1/demands/{id}/guide | Orientar e retomar uma demanda parada, na mesma etapa ({"text": "orientação"}; demands.decide) |
| POST | /api/v1/demands/{id}/move | Mover o card ({"to": "testing", "review" ou "done", "text": "motivo"}): termina sem PR (demands.decide) |
| POST | /api/v1/demands/{id}/cancel | Cancelar sem apagar entregas |
| GET / POST | /api/v1/tokens | Listar / emitir chave de acesso ({"name","role"}, com o id de um papel); segredo mostrado uma vez (integrations.manage) |
| DELETE | /api/v1/tokens/{id} | Revogar token e suas sessões |
| GET | /api/v1/system | Adaptadores, versão e o dreno (`drain`: se está ativo, a espera e o que ainda roda, por tipo; qualquer autenticado) |
| POST / DELETE | /api/v1/system/drain | Pôr o controlador em dreno para uma implantação ({"minutes": 1 a 1440, "exit": true para ele se encerrar ao terminar}) / cancelar o dreno; ver [PRODUCAO.md](../PRODUCAO.md#atualizar-sem-interromper-etapas-dreno) (settings.manage) |

Produto e agente recebem o campo credential somente nas escritas. Consultas devolvem
apenas a referência no cofre. Vazio em atualização preserva o valor anterior.
Configuração do produto afeta novas demandas; as existentes conservam seu snapshot.
A rotação do segredo referenciado continua possível.
Ambiente de teste do produto: `test_env` é a lista completa de nomes (ausente mantém a
atual; `[]` remove todas) e `test_env_values` traz só valores novos ou trocados
(`{"NOME": "valor"}`, somente escrita); um nome listado sem valor mantém o atual. As
consultas devolvem `test_env` (nomes) e `test_env_id` (referência no cofre). As
variáveis valem do cadastro atual também para demandas existentes.
Catálogo de bases: `database_profiles` contém `id`, `name`, `aliases`, `env` (nomes das
variáveis) e `revision`. Omitir preserva o catálogo; enviar `[]` remove as bases. O campo
somente de escrita `database_profile_values` associa identificador da base a um objeto
nome → novo valor. A revisão devolvida permite detectar edição desatualizada; a referência
interna do cofre não é aceita nem devolvida pela API. Nomes e identificadores são públicos,
nunca derivados de segredos. Remover uma base apaga seus valores na mesma transação.
Privacidade: `privacy` é `{"outside_databases": bool, "web_search": bool}` (decisão 109).
Omitir preserva a seção gravada; as duas opções desligadas removem a seção (o produto fica
como um cadastro de antes). A mudança aparece no evento `product_saved` ("privacidade: ...
ligada/desligada"). Mesma permissão de quem edita o produto.
Movimentação do card (decisão 112): `card_flow` é `{"steps": {"analysis": {"board": "endereço
do quadro", "column": "nome da coluna"}, ...}}`, com as chaves `analysis`, `development`,
`testing`, `review`, `pr_open`, `merged` e `refused` (decisão 117). Omitir preserva a seção gravada (num produto que deixa
de ser do Azure DevOps, a seção omitida é removida); `steps` vazio, ou só com momentos sem quadro
e sem coluna, remove a seção. Momento só com quadro ou só com coluna,
momento desconhecido, quadro fora da organização do produto ou com filtros, e seção preenchida
num produto que não é do Azure DevOps respondem 400. A mudança aparece no evento
`product_saved` ("movimentação do card: Análise → Em análise, ...").

Movimentação por tipo de card (decisão 113): `card_flow.types` é uma lista de `{"types": ["Bug"],
"steps": {...}}`, com os tipos como o Azure DevOps os chama e os mesmos momentos de `steps`. Um
card de um tipo listado segue só os `steps` do tipo; os demais seguem `card_flow.steps`. Dentro
de `card_flow`, omitir `types` preserva as movimentações por tipo gravadas e `[]` as remove; um
item sem nenhum lugar é descartado. Tipo repetido em dois itens, item com lugar e sem tipo, e
mais de 20 itens respondem 400. No `product_saved`, a mudança de um tipo vem com o tipo na
frente ("Bug: Análise → Desenvolvimento").

Pré-requisitos: `GET /demands/{id}/prerequisites` retorna pendência, seleção, catálogo
público atual, suplementos e prontidão das entradas. `ready` não é aprovação da etapa.
`POST /demands/{id}/prerequisites/supplements` exige `demands.create`, multipart com
`attachment` (ZIP), `revision` e `item_ids` (lista JSON). Download autenticado em
`GET /demands/{id}/prerequisites/supplements/{supplementID}`.
`POST /demands/{id}/prerequisites/recheck` exige `demands.operate` e JSON
`{"revision": 1, "text": "orientação opcional"}`. Estado ou revisão desatualizados
retornam conflito; o serviço reconfere estado e revisão depois da recepção do ZIP.
`POST /demands/{id}/prerequisites/dismiss` exige `demands.decide` e JSON
`{"revision": 1, "item_ids": ["..."], "text": "motivo obrigatório"}`; item desconhecido
ou texto vazio retornam 400. A consulta devolve os dispensados em `dismissed`, e cada item
pendente traz `cause` (`uncataloged`, `vault`, `unavailable`, `unproven`, `selection`,
`changed`, `multiple` ou `outside`, este da decisão 109; vazio em itens gravados antes da
decisão 77).

Avisos do produto: `notify_webhook` (somente escrita; vazio mantém), `notify_webhook_remove`
(true apaga; não junto com um webhook novo) e `notify_states` (lista de estados; `[]` ou
ausente: todos). As consultas devolvem `notify_webhook_id` (referência no cofre, presente só
quando há webhook) e `notify_states`.

## Operação

- SQLite WAL e um controlador. Concorrência global de quatro demandas, também limitada
  pelo produto e pela disponibilidade de contas. Uma conta por etapa simultânea. O limite
  de demandas simultâneas do produto é lido do cadastro atual, não da cópia congelada na
  demanda: mudar o limite vale também para as demandas que já estão na fila.
- Faça backup consistente do banco **e de master.key**, ou configure PRAXIS_MASTER_KEY
  como base64 de 32 bytes em um cofre externo. Sem a chave, segredos não são recuperáveis.
- Containers: uid 1000, sem capabilities/socket Docker, raiz somente leitura,
  tmpfs temporário e limites de CPU, memória e processos.
- O controlador possui o socket Docker: é serviço administrativo confiável.
  Use máquina/VM dedicada. Os containers dos agentes nunca recebem esse socket.
- Reinício interrompe containers antigos desta instalação e retoma a etapa persistida
  com sessão nova. Um chat aberto não é necessário.
- Artefatos (registros, entradas e evidências) ficam em data/runs/ID, sem limpeza
  automática. As cópias do repositório de cada execução são apagadas quando ela termina
  e na recuperação após reinício.
- Anexos ficam em data/attachments/ID-DA-DEMANDA (fora do banco); inclua a pasta no
  backup. PRAXIS_ATTACHMENT_MAX_MB (padrão 50) limita o zip enviado. Os prints das
  devoluções ficam na mesma pasta, em devolucoes/. As telas da proposta visual ficam nos
  artefatos da execução de análise (data/runs/ID/output/proposta-visual): também entram
  no backup.
- HTTP fica no loopback por padrão (o scripts/start.sh de Linux publica em todas as
  interfaces, a menos que receba --local). Para acesso em rede, use proxy TLS e
  PRAXIS_PUBLIC_URL=https://...; o cookie passa a usar Secure. PRAXIS_PUBLIC_URL também é o
  endereço do link nos avisos.
- PRAXIS_NOTIFY_WEBHOOK (opcional): webhook do Google Chat usado pelos produtos sem webhook
  próprio. Mesma validação do cadastro; inválido, o controlador não inicia, e o erro não
  repete a URL. É lido na partida e retirado do ambiente dos processos filhos. Nunca vai
  para log.
- Modelo do coordenador na OpenRouter (opcional; sem a chave tudo roda como antes). Cada
  variável aceita também o nome sem `PRAXIS_` (`OPENROUTER_API_KEY`, ...); quando os dois
  existem, vale o `PRAXIS_`. O compose repassa as duas formas ao controlador.
  - PRAXIS_OPENROUTER_API_KEY: a chave. É segredo: lida na partida e retirada do ambiente do
    controlador (as duas formas do nome), para nenhum processo filho herdá-la; nunca vai para
    log, evento, erro ou resposta da API.
  - PRAXIS_OPENROUTER_MODEL: o modelo (por exemplo `z-ai/glm-5.3`); obrigatório com a chave, ou
    o controlador não inicia.
  - PRAXIS_OPENROUTER_FALLBACK_MODELS: modelos reserva, separados por vírgula, na ordem.
  - PRAXIS_OPENROUTER_BASE_URL: padrão `https://openrouter.ai/api/v1`; precisa ser https (http só
    para localhost, 127.0.0.1 ou [::1]), sem usuário, senha ou parâmetros.
  - PRAXIS_OPENROUTER_REASONING_EFFORT: `low`, `medium` ou `high`; vazio usa o padrão do modelo.
  - PRAXIS_OPENROUTER_ZDR: ligado por padrão (só provedores sem retenção de dados); `0`, `false`,
    `off` ou `não` desligam. Com ele ligado, um modelo sem provedor assim responde "nenhum
    provedor do modelo aceita os parâmetros pedidos".
  - PRAXIS_OPENROUTER_PROVIDERS: só estes provedores, separados por vírgula; vazio, qualquer um.
  - PRAXIS_OPENROUTER_IGNORE_PROVIDERS: nunca estes provedores, separados por vírgula (vai como
    `provider.ignore` em todo pedido, com e sem transmissão). Existe porque um provedor pode
    devolver o texto com pedaços faltando sem dar erro, e o controlador não tem como perceber isso
    num texto livre: quem opera exclui o provedor. Um provedor que está nas duas listas fica de
    fora; se todos os de PRAXIS_OPENROUTER_PROVIDERS estiverem excluídos, o controlador não
    inicia. A linha do modelo na página Coordenador ("sem os provedores: …") e o log da partida
    mostram a lista.
  Valor inválido impede a partida com a variável nomeada, sem repetir o valor. Por ora o modelo
  só é usado pelo botão "Testar o modelo" da página Coordenador.
- PRAXIS_GIT_NAME e PRAXIS_GIT_EMAIL (opcionais; padrão `Praxis 2` e `praxis@localhost`):
  autor dos commits que a plataforma cria, inclusive os publicados na branch da demanda.
  Troque quando o provedor recusa o push por política de autor (no Azure DevOps, erro
  VS403702). Valem para os commits criados depois da troca: uma demanda cuja entrega já foi
  gravada com o autor antigo precisa ser refeita.

### Instalação criada antes da troca de nome

Até 2026-11-22 os identificadores eram `orquestrador` e `ORCH_`. Para trazer uma instalação
daquela época, com o controlador parado:

1. Renomeie `data/orquestrador.db` para `data/praxis.db` (e os arquivos `-wal` e `-shm`, se
   existirem). `master.key`, `instance`, anexos e execuções não mudam.
2. Troque o prefixo `ORCH_` por `PRAXIS_` no .env e nos scripts de partida.
3. Construa as imagens com os nomes novos (`praxis-runner:local`, `praxis-controller:local`)
   e troque "Imagem Docker de execução" nos produtos Linux que apontam para
   `orquestrador-runner:local`. Imagens próprias derivadas do runner precisam ser
   reconstruídas: o adaptador passou a ficar em `/opt/praxis`.
4. Nos repositórios dos produtos, renomeie a pasta `.orquestrador` para `.praxis` e, onde
   houver, `ORCH_EVIDENCE` e as demais variáveis `ORCH_` em scripts e suítes de teste.

O controlador não inicia enquanto houver variável `ORCH_*` definida ou `orquestrador.db` sem
`praxis.db` na pasta de dados, e diz o que renomear. Demanda aberta antes da troca guarda a
imagem antiga no produto congelado: crie de novo as demandas Linux que ainda não terminaram.
Imagens de VM Windows continuam válidas sem novo preparo. As chaves de acesso emitidas antes
continuam valendo; o painel pede a chave de novo uma vez, porque o cookie de sessão mudou de
nome.

## Testes

Resultados e limites da validação inicial: [registro de validação](VALIDACAO.md).

~~~powershell
go test ./...
go vet ./...
node --check web/app.js
node --check deploy/adapter.mjs

# Integração real Docker/Git/adaptadores/gates, sem consumo de contas.
docker build -f deploy/runner.Dockerfile -t praxis-runner:local .
docker build -f test/runner.Dockerfile -t praxis-runner:test .
$env:PRAXIS_DOCKER_TEST='1'
go test -v ./internal/engine -run TestDockerPipeline -count=1
# Inclui TestDockerPipelineInputs: anexo, .praxis e skills, ambiente de teste
# mascarado e evidências de gate, em containers reais.

# Gate de Navegação real (navegar + Playwright + tela ao vivo) no produto web de exemplo
# (internal/runner/testdata/web); $env:PRAXIS_DOCKER_TEST_EVIDENCE='<pasta>' guarda evidências
# e quadros da tela:
go test -v ./internal/runner -run TestDockerBrowserGate -count=1
# Testes do navegar sem navegador (configuração, resumo, limite de prints):
node --test deploy/navegador/tests/navegador.test.cjs
# Tela do navegador no painel: controlador de teste (API, painel, motor e containers reais;
# etapas com o harness falso da imagem de teste) em PRAXIS_ADDR, e o navegador do teste:
$env:PRAXIS_SCREEN_BROWSER_REAL='1'; $env:PRAXIS_DATA_DIR='<pasta nova>'; $env:PRAXIS_ADDR='127.0.0.1:18100'
go test -v ./internal/api -run TestScreenRealBrowser -count=1 -timeout 30m
$env:NODE_PATH='<pasta>\node_modules'; node test/screen-web.cjs $env:PRAXIS_DATA_DIR http://127.0.0.1:18100 <capturas>
~~~

go test também roda o adaptador com node sobre saídas gravadas de Claude (stream-json) e
Codex (internal/runner/testdata), com uma CLI falsa; sem node, esses testes são pulados.
As saídas com subagentes (claude-subagents.jsonl e codex-subagents.jsonl) foram montadas a
partir do formato documentado (stream-json com parent_tool_use_id; collab_tool_call do codex
exec), não gravadas de uma execução real. A CLI falsa da imagem de teste devolve um plano de
duas fases na análise e, no desenvolvimento, delega cada fase a um subagente nos dois
formatos; com a variável de ambiente de teste FAKE_PAUSA_MS (milissegundos) no produto, os
subagentes demoram o bastante para serem acompanhados ao vivo no painel.

Somente a imagem de teste troca as CLIs por fixtures determinísticas. O teste passa
pelos adaptadores reais, executa node --test, faz push em Git temporário e confere
o contrato de publicação. As APIs GitHub/GitLab/Azure têm testes HTTP locais.
Chamadas pagas a modelos e PRs reais dependem das contas configuradas.

~~~powershell
# VMs Windows reais, sem consumo de contas. Requer uma imagem preparada.
$env:PRAXIS_WINVM_TEST='1'; $env:PRAXIS_VM_IMAGES_DIR='D:/Windows_vm'; $env:PRAXIS_VM_TEST_IMAGE='win11-runner'
go test -v ./internal/runner -run TestWindowsVMReal -count=1 -timeout 30m
# Canal de sessão: $env:PRAXIS_VM_TEST_CHANNEL='session' no teste acima; janela e captura de tela:
go test -v ./internal/runner -run TestWindowsVMDesktop -count=1 -timeout 30m
# Diagnóstico de imagem sem agente de sessão: $env:PRAXIS_VM_TEST_OLD_IMAGE='<imagem antiga>'
go test -v ./internal/runner -run TestWindowsVMSessionWithoutAgent -count=1 -timeout 30m
# Robô de navegação numa aplicação Delphi (imagem com Delphi e agente de sessão);
# $env:PRAXIS_VM_TEST_EVIDENCE='<pasta>' guarda prints e relatórios:
$env:PRAXIS_VM_TEST_IMAGE='delphi12-session'
go test -v ./internal/runner -run TestWindowsVMRobo -count=1 -timeout 40m
# Sinal de vida (canal de sessão, limite de 1 min no teste): gate silencioso não é
# interrompido; VM congelada com docker pause é declarada travada e removida:
$env:PRAXIS_VM_TEST_IMAGE='delphi12-v2'
go test -v ./internal/runner -run TestWindowsVMHeartbeat -count=1 -timeout 40m
# Tela da VM no painel: controlador de teste (API, painel, motor e VM reais; etapas com
# harness falso) em PRAXIS_ADDR; o gate abre uma janela que conta teclas e cliques.
$env:PRAXIS_SCREEN_REAL='1'; $env:PRAXIS_VM_TEST_IMAGE='delphi12-v2'; $env:PRAXIS_DATA_DIR='<pasta nova>'
$env:PRAXIS_ADDR='127.0.0.1:18098'; $env:PRAXIS_PUBLIC_URL='http://127.0.0.1:18098'
go test -v ./internal/api -run TestScreenRealVM -count=1 -timeout 60m
# Em paralelo, o navegador (playwright-core e um Chrome local): clica em "Ver tela", envia
# entrada pelo painel e o controle positivo direto no VNC (test/rawvnc.cjs):
$env:NODE_PATH='<pasta>\node_modules'; node test/screen.cjs $env:PRAXIS_DATA_DIR http://127.0.0.1:18098 <capturas>
~~~

Os testes do núcleo do robô que não precisam de área de trabalho (.dfm, localizador com
janelas simuladas, diálogos, resumo) rodam com Python 3.10+; no host sem Python, num
container:

~~~powershell
docker run --rm -v "${PWD}\deploy\robo:/robo:ro" python:3.12-slim python -m unittest discover -s /robo/tests -v
~~~

test/web.cjs valida login, cadastro de produto/agente, abertura/cancelamento de demanda,
API autenticada e viewport móvel contra uma instância de teste em :18095.
Não execute contra uma instância de trabalho: ele cria dados sintéticos.

test/controller.ps1 sobe um controlador Docker temporário em :18096, com banco e
Git próprios, e percorre as quatro etapas pela API e fila reais. Não cadastra credencial
de PR, portanto verifica o bloqueio esperado na publicação. Requer as imagens controller
e runner:test construídas. Remove seu container ao terminar e mantém evidências em data/qa-*.
test/controller.sh é o mesmo teste para um host Linux (requer docker, curl e jq; apaga a
pasta do teste ao terminar); ele também cadastra um produto só referência como fonte de
consulta e confere que as quatro etapas a leem em /fontes/<slug> como uid 1000 sem poder
gravar, que o gate não a vê e que nada dela entra no commit. PRAXIS_QA_IMAGE troca a imagem
do controlador (para não reconstruir a `praxis-controller:local` de uma instalação na mesma
máquina).
test/fontes-web.sh sobe um controlador de teste do mesmo jeito (porta padrão 18097),
cadastra um produto com fontes "sempre" e "quando pedida" e roda test/fontes-web.cjs
(Playwright e Chromium da imagem `praxis-runner:local`): autocompletar do `@` por teclado e
mouse, prévia, menção recusada na criação e na edição, edição no Backlog e inclusão de fonte
no painel da página e em Mais ações (o card do quadro abre a página). PRAXIS_QA_SCREENS
guarda as capturas.
test/rota-web.sh (porta padrão 18100) faz o mesmo com test/rota-web.cjs para a direção
humana: mover para Concluída a partir do quadro (o card abre a página) e pela página,
orientar e retomar pela página e mover para Testes sem desenvolvimento, e confere a branch `hotfix/T_<ID>` publicada sem PR.

## Escopo e limites

Plataformas de execução: container Linux e VM Windows descartável.
Implementados: **Claude Code e Codex**. O contrato runner.Executor e o adaptador de
container permitem acrescentar harnesses; não existe suporte automático a qualquer CLI.
Ver [arquitetura](ARQUITETURA.md).

Não há promessa de “zero viés” ou código sem defeitos. Há separação de contexto,
identidades distintas, evidências e gates sobre o mesmo commit. A qualidade também
depende da cobertura de testes do produto e das políticas de CI e merge no provedor.

Limites atuais: controlador único; sem SSO, webhooks de saída além dos avisos do Google
Chat, orçamento monetário por fornecedor ou acompanhamento após merge; sem Docker Compose arbitrário dentro do runner.
O controle de acesso é por papéis e permissões globais: ainda sem escopo por produto ou
por solicitante; ver "Controle de acesso" na [arquitetura](ARQUITETURA.md#controle-de-acesso).
Snapshots recusam symlinks/submódulos nesta versão. Conflitos de merge com a branch de
destino voltam ao desenvolvimento com os arquivos e os marcadores, sem resolução automática;
um conflito que o Git não marca no arquivo (binário, arquivo removido de um lado) fica com a
versão da demanda e só aparece na lista do retrabalho.

# Referência da plataforma Praxis 2

Tudo aqui foi conferido no código da plataforma (repositório do Praxis 2, branch
praxis_v2, commit 8c00c49, 2026-11-22). Entre parênteses, o arquivo de origem, para quem
tiver o código e quiser reconferir depois de uma atualização. O que o código não confirma
está marcado como "não confirmado".

A triagem de cards (seção 13 e o que as seções 1, 2, 6 e 11 dizem dela) foi conferida no
commit e6426a7 (2026-12-08).

## 1. Como uma demanda anda

| Etapa (nome no painel) | Pode alterar arquivos | Orientação `.praxis` lida de | Observação |
|---|---|---|---|
| Análise de produto | Não: alteração recusa o parecer | commit candidato (o mesmo snapshot) | Plano em fases; não implementa |
| Desenvolvimento | Sim, qualquer arquivo | commit candidato | Pode criar ou ajustar `.praxis`; vira código da entrega |
| Testes independentes | Só arquivos que casam com os padrões de teste | commit da branch de destino | Depois do agente, rodam as verificações obrigatórias (gates) |
| Homologação | Não | commit da branch de destino | Recebe o diff consolidado |
| Publicação (Pull request) | Não há agente | | Push da branch da demanda e abertura do PR/MR |

(internal/engine/engine.go, Step; internal/repoconfig/repoconfig.go, Source)

- Cada etapa recebe um snapshot do commit: um Git novo, sem histórico nem remote. Quando a
  demanda já alterou algo (testes, gates, homologação e ciclos seguintes do desenvolvimento),
  o commit do snapshot tem um pai com a base da demanda: `git diff HEAD~1` lista os arquivos
  alterados, e um gate pode compilar ou testar só o que foi afetado (em repositório grande,
  prefira isso a recompilar tudo; sem `HEAD~1`, recompile tudo). O snapshot sai de `git archive`, então atributos `export-ignore` do
  `.gitattributes` tiram arquivos dele. Links simbólicos e submódulos versionados fazem a
  etapa falhar (internal/gitops/git.go, Snapshot e extract).
- Reprovação em testes, gate ou homologação volta ao desenvolvimento e gasta um ciclo; no
  limite de ciclos a demanda para.
- **A análise é o filtro do pedido.** Ela confere cada critério de aceite contra o código e
  os dados do ambiente de teste, e o pedido contra o que o `instrucoes.md` diz que o
  produto não atende. Numa correção, critério contraditório, inaplicável ou impossível de
  comprovar, ou pedido fora do que o produto atende, bloqueia a demanda para decisão humana
  antes do desenvolvimento (o mesmo bloqueio da mudança de regra de negócio). Numa melhoria,
  o problema dos critérios entra na proposta que um humano aprova.
- **A análise de uma melhoria também refina o pedido.** A proposta que um humano aprova traz
  a história do usuário ("Como <quem>, quero <o quê>, para <benefício>") e os requisitos,
  além do entendimento, da proposta, dos impactos, das rotinas afetadas e dos critérios de
  aceite. Quando a demanda veio de um card do Azure DevOps e a escrita no quadro está ligada
  (seção 13), a aprovação grava esse refinamento no card. Uma correção não tem proposta nem
  refinamento (internal/core/model.go, Proposal; internal/engine/refine.go).
- **As etapas trabalham como um time.** Desenvolvimento, testes e homologação recebem o
  HISTÓRICO DA DEMANDA: o que cada etapa anterior fez em cada ciclo (resumo, achados,
  testes executados com o resultado, critérios conferidos, resultado das verificações) e
  as orientações que humanos deram. Em retrabalho, o desenvolvedor trata só as correções
  pedidas, os testes independentes cobrem a mudança desde o último commit testado,
  seus critérios e impactos. A homologação amplia a avaliação da rotina. Mudou a
  base, o material, o commit ou o ambiente, confira de novo as evidências afetadas.
  O foco orienta o agente e preserva os gates obrigatórios do cadastro.
- **Impasse.** Quando testes ou homologação veem no histórico que o pedido deles repete um
  já tentado e recusado, ou contraria outra etapa, a demanda para sem gastar ciclo. Um
  humano escreve a orientação que decide e a demanda volta ao desenvolvimento.
- **Achados classificados.** Testes e homologação marcam cada achado como [DEFEITO] (o que
  a demanda introduziu ou deixou de cumprir), [PREEXISTENTE] ou [OBSERVAÇÃO]. Só [DEFEITO]
  devolve por reprovação funcional. Na homologação, um problema material comprovadamente
  anterior e fora do pedido exige parecer `blocked` com `preexisting`, reprodução e
  impacto, mesmo sem gate associado. Uma pessoa pode ignorar nessa demanda e retomar a
  homologação, ou incluir a correção e voltar ao desenvolvimento. Isso não aprova o
  candidato. Regressão causada pela mudança continua sendo defeito. Ao atualizar um
  achado, preserve ID e texto do critério. Uma decisão anterior só vale no seu escopo.
- **Registro de andamento.** Cada etapa anota o que já analisou e decidiu numa pasta que
  sobrevive à interrupção (`PRAXIS_PROGRESS`); se a etapa for interrompida, o agente
  seguinte lê e continua. O desenvolvimento guarda ali também as alterações parciais.
- **O produto é congelado na demanda quando ela é criada.** Corrigir o cadastro depois só
  vale para demandas novas. Exceções: credencial Git, catálogo de bases e valores do ambiente de teste vêm do
  cadastro atual; e os limites de tempo (da etapa e de cada verificação de mesmo nome)
  podem ser trazidos para uma demanda existente pela ação humana "Aplicar limites do
  cadastro" no card. Comandos e verificações nunca: precisam estar certos antes do
  primeiro uso (internal/core/board.go, ApplyLimits).
- O que cada etapa recebe no prompt, nesta ordem: pedido e critérios de aceite; **CONTEXTO
  ADMINISTRADO DO PRODUTO** (o campo "Instruções do produto" do cadastro); **VERIFICAÇÕES
  OBRIGATÓRIAS DO PRODUTO** (as verificações em JSON, com os comandos: todas as etapas veem);
  e, se houver, **ORIENTAÇÃO DO REPOSITÓRIO** (o `instrucoes.md` e a lista de skills) e
  **AMBIENTE DE TESTE** (só nomes e descrições) (internal/runner/prompts.go;
  internal/runner/repoconfig.go, GuidanceSection).
- **Skills do time fora de `.praxis`.** O prompt de toda etapa manda o agente, em qualquer
  harness (Claude Code ou Codex), listar `.claude/skills` (ou `.agents/skills`) do
  workspace, ler o `SKILL.md` da skill que corresponder à tarefa e seguir o roteiro; passos
  que pedem confirmação humana não se aplicam. Essas skills vêm do commit em validação, não
  da branch de destino, e não aparecem na lista de skills do prompt: por isso o
  `instrucoes.md` diz quais usar e quando.
- O prompt também diz que a base de dados ou o ambiente indicado no pedido vale para todas
  as etapas, e que critério que depende do banco só é comprovado com execução real.
- A plataforma não promete que o harness carregue sozinho `CLAUDE.md`, `AGENTS.md` ou
  `.claude/` do workspace: o Claude Code roda com `--setting-sources user` e o Codex com
  `--ignore-user-config` (deploy/adapter.mjs). Os arquivos estão no workspace e podem ser
  lidos, mas carregamento automático não é confirmado. Por isso o `instrucoes.md` cita os
  caminhos e manda ler.

## 2. Cadastro do produto (painel, na ordem do formulário)

Formulário "Cadastrar produto" (web/app.js, productForm). API: `POST /api/v1/products`
(criar) e `PUT /api/v1/products/{id}` (alterar), corpo JSON com os campos abaixo, só para quem tem a
permissão products.manage (internal/api/server.go, saveProduct; validação em internal/core/model.go,
ValidateProduct).

| # | Rótulo no painel | Campo da API | Obrigatório, padrão e limites |
|---|---|---|---|
| 1 | Nome do produto | `name` | Obrigatório |
| 2 | Descrição para o time de negócio | `description` | Livre |
| 2a | Identificador curto (slug) | `slug` | Minúsculas, números e hífen, até 40, único na instalação. Vazio: gerado do nome sem acentos (numa edição, vazio mantém o atual). É a pasta do produto quando ele é fonte de outro (`/fontes/<slug>`) |
| 2b | Só referência | `reference_only` | Padrão `false`. Com `true` o produto só serve de fonte de consulta: não recebe demandas e `checks` pode ser vazio; o resto do cadastro continua obrigatório |
| | *Seção "Repositório e entrega"* | | |
| 3 | URL Git ou caminho local | `repo_url` | Obrigatório. URL HTTPS (http:// é recusado), sem credencial na URL; a credencial só é usada em URL HTTPS. Caminho local é um caminho no disco do controlador (serve para teste, não publica PR; seção 11). **Imutável depois de criado** |
| 4 | Branch de origem das worktrees | `base_branch` | Obrigatório; painel sugere `main` |
| 5 | Branch de destino dos PRs / MRs | `target_branch` | Obrigatório; painel sugere `main`. Testes e homologação leem `.praxis` daqui |
| 6 | Provedor | `provider` | `github`, `gitlab` ou `azure` |
| 7 | Identificador no provedor | `repository` | Obrigatório. GitHub: `organização/repositório`. Azure: `projeto/repositório` |
| 8 | URL da API / instância (opcional para GitHub e GitLab públicos) | `forge_url` | HTTPS, sem credencial nem parâmetros. Obrigatório no Azure (`https://dev.azure.com/organização`) |
| 9 | Credencial Git e criação de PR/MR | `credential` | **Segredo**: só escrita, vai ao cofre. Sem ela, repositório privado não clona e o PR não abre |
| | *Seção "Fontes de consulta"* | | |
| 9a | Produto fonte, Branch, Quando a demanda recebe, Finalidade, Pastas, Uso, Caminho que o projeto espera (uma linha por fonte) | `sources[]`: `product_id`, `branch`, `mode`, `purpose`, `paths`, `use`, `path` | Opcional, até 10. `mode`: `always` (sempre, o padrão) ou `on_demand` (quando pedida: só a demanda cujo pedido menciona `@slug` da fonte, ou em que um humano a inclui depois); use `on_demand` para fonte grande ou que só algumas demandas precisam. Outro produto já cadastrado (nunca o próprio, sem repetição); branch vazia = destino da fonte; finalidade obrigatória, até 500 caracteres, vai ao prompt; pastas com a sintaxe dos padrões de teste (vazio: tudo). As etapas leem a fonte em `/fontes/<slug>` (container, montagem somente leitura) ou em `C:\w\fontes\<slug>` (VM Windows: cópia enviada uma vez para a VM da demanda, sem proteção contra escrita, e o que for gravado nela não volta; limite as pastas de uma fonte grande, porque cada VM nova recebe a cópia), no commit congelado quando a demanda sai do Backlog; o guia `.praxis/fonte.md` do repositório da fonte vai ao prompt (até 8 KB). `use`: `consult` (consulta, o padrão) ou `build` (compilação: o projeto não compila ou não testa sem esse repositório). A de compilação exige `mode` `always` e `path`, e é entregue às quatro etapas e também aos gates, somente leitura, no caminho que o projeto espera em vez da pasta das fontes: `path` é relativo ao workspace e um nível acima dele (`../lib-comum`, `../libs/comum`; no container vira `/lib-comum`, na VM `C:\w\lib-comum`), com letras, números, ponto, hífen e sublinhado em cada pasta, e a primeira pasta não pode ser da plataforma nem do sistema (`fontes`, `input`, `out`, `auth`, `tmp`, `lib`, `usr`, `opt`, `windows` e semelhantes); duas fontes não ficam no mesmo caminho nem uma dentro da outra. Saída de compilação não pode ser gravada dentro da fonte. Quando a análise de uma demanda conclui que o pedido exige mudança num produto fonte, ela declara uma demanda ligada naquele produto, que um humano cria ou dispensa: por isso cadastre como fonte todo produto de que este depende |
| | *Seção "Ambiente e verificações obrigatórias"* | | |
| 10 | Plataforma de execução | `platform` | `linux` (padrão) ou `windows` |
| 11 | Imagem de VM Windows | `vm_image` | Obrigatório no Windows: minúsculas, números, `.`, `-`, `_`, até 64. Ignorado no Linux |
| 11a | Comando de preparo da VM | `setup_command` | Só Windows, opcional, até 8.192 caracteres. Roda pelo cmd em toda VM de etapa e de gate, antes do trabalho, com o ambiente de teste carregado. Use para credencial de compartilhamento de rede (`cmdkey /add:... /user:%VAR% /pass:%VAR%`) e `net use`; a senha fica no ambiente de teste, nunca no comando nem na imagem. Saída diferente de zero falha a etapa. |
| 12 | Imagem Docker de execução (Linux) | `runner_image` | Padrão `praxis-runner:local` |
| 13 | Instruções do produto | `instructions` | Livre. O painel orienta: "complemento curto"; o detalhe fica em `.praxis` |
| 14 | Verificações (uma linha por verificação): Nome, Tipo, Comando no container, Tempo limite (s) | `checks[]`: `name`, `kind`, `command`, `timeout_seconds` | Pelo menos uma. Nome único. Tipo: `unit` (Testes unitários), `api` (API), `browser` (Navegação), `build` (Build), `integration` (Integração). Tempo: padrão 600, de 1 a 7200 |
| | *Seção "Ambiente de teste (segredos)"* | | |
| 15 | Nome da variável / Valor | `test_env` (nomes) e `test_env_values` (valores) | **Segredo**. Ver seção 7 |
| 15.1 | Bases autorizadas | `database_profiles` e `database_profile_values` | Identidade pública e variáveis por base. Preencher no painel conforme seção 7 |
| | *Seção "Triagem de cards"* (só Azure DevOps; seção 13) | | |
| T1 | Triar os cards do quadro deste produto | `triage.enabled` | Padrão desligado. Só com `provider` `azure`; recusado em produto só de referência. O quadro só é lido com o produto ativo |
| T2 | Endereço do quadro ou da consulta do produto | `triage.filter` | Obrigatório com a triagem ligada. Uma linha, até 2.000 caracteres, na organização do `forge_url`. Formas aceitas na seção 13 |
| T3 | Triagens por dia (limite) | `triage.daily_limit` | Padrão 30, de 1 a 500 |
| T4 | Escrever no Azure DevOps: a decisão no card, a ordem do backlog pelo score e o refinamento aprovado | `triage.write` | Padrão desligado (modo sombra: a triagem só lê o quadro). Ligado, o token precisa de Work Items (leitura e escrita) |
| T5 | Campo de ordem do backlog (opcional) | `triage.order_field` | Nome de referência. Vazio: o do processo do time do quadro |
| T6 | Critérios (uma linha por critério): Critério, Peso (%), origem da nota, Identificador e, na nota de campo, Nome de referência do campo, escala, Limites das notas 1 a 4 ou Valores e notas, Valor quando o campo está vazio | `triage.criteria[]`: `key`, `name`, `weight`, `source`, `guide`, `inverse`, `field`, `scale`, `bands`, `options`, `default` | Até 12; os pesos somam 100. Ausente ou vazio: os quatro critérios padrão (seção 13) |
| | Quem responde | Responsável e substituto | Conferir no painel. A confiança e os tetos de autonomia são administrados na página Coordenador. |
| | Prazo de espera por uma pessoa | `wait_deadline_days` | Em dias úteis. Zero desliga. Preservar o prazo de produtos existentes. |
| | *Seção "Avisos no Google Chat"* | | |
| 15a | Webhook de entrada do espaço (opcional) | `notify_webhook` | **Segredo** (a URL traz a chave do espaço). HTTPS em `chat.googleapis.com`. Sem webhook próprio, vale o da instalação, se houver |
| 15b | Estados que avisam | `notify_states[]` | Vazio ou ausente inclui todos. Confira especialmente `prerequisites_pending` e `decision_review`. Também existem `awaiting_approval`, `rule_blocked`, `link_pending`, `preexisting_pending`, `unverifiable_pending`, `cycle_limit`, `error`, `given_up`, `pr_open`, `human_check`, `test_done`, `triage_ready`, `triage_failed`, `agent_invalid` e `stale_digest`. |
| | *Seção "Independência e capacidade"* | | |
| 16 | Padrões de arquivos que o testador pode alterar (um por linha) | `test_patterns[]` | Padrão: `tests/**`, `test/**`, `**/*_test.go`, `**/*.test.*`, `**/*.spec.*`. Sem `..`, sem `/` no início, sem `\` |
| 17 | Demandas simultâneas | `max_concurrent` | Padrão 2, de 1 a 16 |
| 18 | Limite de ciclos de correção | `max_iterations` | Padrão 3, de 1 a 10 |
| 19 | Tempo limite por etapa (minutos) | `stage_timeout_minutes` | Padrão 45, de 1 a 240 |
| 20 | Análise de produto, Desenvolvimento, Testes independentes, Homologação (harness por etapa) | `stage_harness` | Opções: Sorteio automático (`random`), Claude Code (`claude`), Codex (`codex`). `{}` é sorteio em todas |
| 21 | Produto ativo | `enabled` | Painel marca por padrão; na API, ausente é `false` |

Detalhes que mudam o JSON:

- `test_env` com nomes e sem `test_env_values` é recusado ("informe o valor da variável"):
  um JSON sem segredos deve **omitir** `test_env` e `test_env_values`; as variáveis são
  cadastradas no painel (internal/api/testenv.go).
- `credential` vazio ou ausente mantém o que existe; numa criação, fica sem credencial.
- Consultas nunca devolvem credencial nem valores; devolvem `credential_id`, `test_env` e
  `test_env_id`.

## 3. Verificações obrigatórias (gates)

Quando e como rodam (internal/engine/engine.go, caso Testing):

- Depois que o agente de testes aprova, no commit candidato que já inclui os testes que ele
  acrescentou; **em sequência, na ordem do cadastro**, todas as que se aplicam.
- **Verificação condicional.** O campo "Só quando a demanda alterar" (`paths` na API, lista
  de padrões com a mesma sintaxe dos padrões de teste da seção 4) limita a verificação às
  demandas que alteraram algum arquivo que case com um dos padrões. Sem casar, ela não
  roda e é registrada como "não se aplica". Vazio: roda sempre. Exemplo: compilação com
  `source/**`; verificação de banco com `Scripts/**` e `migrations/**`. Qualquer falha devolve ao
  desenvolvimento com a saída do gate e gasta um ciclo.
- A pasta dos gates é uma só para a rodada: o que um gate instala ou compila (por exemplo
  `node_modules`) continua lá para o seguinte.
- **Um gate não pode deixar arquivo versionável novo ou alterado.** Ao fim da rodada, todo
  arquivo não ignorado que mudou reprova: "Verificações alteraram arquivos versionáveis".
  Contam como ignorados: o `.gitignore` do produto, a pasta `.praxis-evidencias/` e,
  em produtos Windows, a lista fixa da seção 10. Relatórios de teste, cobertura e saídas
  de build precisam estar no `.gitignore` ou ir para `PRAXIS_EVIDENCE` ou para fora do
  repositório.
- Cada gate recebe em `PRAXIS_EVIDENCE` a pasta de evidências (`/workspace/.praxis-evidencias`
  no Linux, `C:\w\workspace\.praxis-evidencias` no Windows). O que ficar nela vira
  arquivo da execução em `gates/NN-nome/`; um `resumo.txt` ali é acrescentado à saída do
  gate (internal/engine/engine.go, keepEvidence).
- Da saída do gate ficam os últimos 16.000 caracteres (internal/runner/docker.go e winvm.go).
- O gate recebe as variáveis do ambiente de teste e nenhuma credencial de agente ou de Git.
- No Linux, o tipo `browser` (Navegação) liga a tela ao vivo do navegador no painel, no gate
  e também nas etapas do produto. Nas VMs Windows a tela existe em toda etapa e todo gate.
  O tipo não muda como o comando roda.
- Os comandos aparecem no prompt de todas as etapas, e o desenvolvedor é orientado a
  executar os testes disponíveis antes de entregar: um comando que ele consiga rodar igual
  ao gate evita ciclos perdidos.

### Linux (container)

(internal/runner/docker.go, container e Check)

- O comando roda como `/bin/sh -lc "<comando>"` (sh do Debian, não bash), em `/workspace`
  (a raiz do repositório). Para recursos do bash, use `bash -c '...'`.
- Várias linhas são aceitas; sem `set -e` ou `&&`, só o código de saída da última linha
  decide.
- Usuário uid 1000 sem root, sistema de arquivos raiz somente leitura, `/tmp` em memória
  (1 GB, sem execução de binários), `HOME=/home/agent` em memória (512 MB), 4 GB de RAM,
  2 CPUs, 512 processos e threads. Não dá para instalar pacote do sistema nem pacote npm global no
  gate: o que o build precisa de sistema tem de estar na imagem. Caches de dependências no
  HOME contam nos 512 MB.
- Há rede de saída (instalação de dependências funciona). Não há Docker dentro do
  container nem Docker Compose: banco ou serviço de teste precisa subir pelo próprio
  comando (instalado na imagem) ou ser um ambiente de teste externo, com acesso pelo
  ambiente de teste.
- Serviço iniciado num gate não existe no seguinte: cada comando sobe e derruba o seu
  (para Playwright, `webServer`).
- Variáveis que etapas e gates recebem: `PRAXIS_EVIDENCE` (pasta de evidências) e
  `PRAXIS_NAVEGADOR=/opt/praxis/navegador` (pasta da ferramenta `navegar`, seção 9).

Para rodar um comando como a plataforma roda, fora dela (Docker e a imagem do produto):

```sh
# cópia do commit, como o snapshot (sem conversão de fim de linha)
mkdir /tmp/snap && git -c core.autocrlf=false archive HEAD | tar -x -C /tmp/snap
docker run --rm --init --user 1000:1000 --cap-drop=ALL --security-opt=no-new-privileges \
  --pids-limit=512 --memory=4g --cpus=2 --read-only \
  --tmpfs /tmp:rw,nosuid,size=1g \
  --tmpfs /home/agent:rw,nosuid,uid=1000,gid=1000,mode=0700,size=512m \
  --env HOME=/home/agent --env PRAXIS_EVIDENCE=/workspace/.praxis-evidencias \
  --mount type=bind,source=/tmp/snap,target=/workspace --workdir /workspace \
  --entrypoint /bin/sh praxis-runner:local -lc '<comando>'
```

No Git Bash do Windows, ponha `MSYS_NO_PATHCONV=1` na frente do `docker run` e use caminho
do Windows em `source=`. Meça a duração com `date +%s` antes e depois. A ferramenta
`navegar` não vem na imagem (o controlador a entrega a cada execução): fora da plataforma
ela sai com código 127. Para conferir a suíte, rode `playwright test --reporter=list` no
lugar e registre que o gate com `navegar` não foi executado. Suíte que usa
`require(process.env.PRAXIS_NAVEGADOR + '/conferir.cjs')` (conferência com print, opcional,
da plataforma) só carrega dentro da plataforma: diga isso no relatório.

### Windows (VM descartável)

(internal/runner/winvm.go, guestScript, checkScript, Check e run)

- **Uma VM por demanda**, a partir da imagem do cadastro (padrão; `PRAXIS_VM_REUSE=off`
  volta a uma VM nova por etapa e uma por rodada de gates). A análise, o desenvolvimento,
  os testes, cada gate e a homologação rodam na mesma máquina, um depois do outro. Antes
  de cada um, os arquivos versionados da VM são igualados ao commit da etapa; o que o git
  ignora (saída de compilação) fica, então a compilação seguinte é incremental. Arquivos
  fora do workspace, programas instalados e mapeamentos de rede também ficam. Processos
  que uma etapa ou um gate deixou abertos são encerrados ao fim dele.
- Consequências para o produto: um gate não pode depender de começar numa máquina limpa;
  o `.gitignore` precisa cobrir toda a saída de compilação (o que não é versionado nem
  ignorado é apagado da VM antes do trabalho seguinte); o comando de preparo roda a cada
  trabalho e precisa poder repetir (`if not exist ... net use`). Cada gate roda no seu
  próprio `cmd`: variáveis e pasta atual não passam de um para o outro.
- O comando é gravado num `.cmd` (com `@echo off` na frente) e chamado com `call` pelo cmd,
  depois de `chcp 65001` e de `cd /d C:\w\workspace` (a raiz do repositório). PowerShell só
  pelo comando: `powershell -NoProfile -File script.ps1`.
- Várias linhas são aceitas; só o código de saída da última linha decide. Use
  `|| exit /b 1` depois de cada passo que importa e `exit /b N`, nunca `exit N` (sem `/b`
  encerra o script da VM antes da cópia de volta).
- Chame `.bat` e `.cmd` com `call` (por exemplo `rsvars.bat` e `robo`). Execute programas da
  pasta atual com `.\` (`.\Testes.exe`). Dentro do `.cmd`, `%` literal vira `%%`.
- Sem entrada de teclado (a entrada é nula no canal de sessão): janela modal ou pausa à
  espera de tecla prende o gate até o tempo limite.
- Canal padrão `session`: o gate roda na área de trabalho do usuário logado, então
  programas com janela aparecem e testes de tela funcionam. No canal `ssh` (configuração
  do controlador) não há área de trabalho.
- O workspace vai para a VM em arquivos tar extraídos em `C:\w\workspace`, e no fim só o
  que mudou volta; isso conta no tempo do gate (seção 5), mas custa pouco mesmo em
  repositório grande. A imagem precisa do `tar.exe` e do PowerShell do Windows (presentes
  no Windows 10 1803 e posteriores).

Fatos da imagem Delphi 12 usada na validação da plataforma (confira na sua imagem; outra
versão do Delphi muda o caminho):

- `rsvars.bat` em `C:\Program Files (x86)\Embarcadero\Studio\23.0\bin\rsvars.bat`; depois
  dele, `msbuild`, `dcc32` e `dcc64` estão no PATH.
- Projeto de console DUnitX compila pela linha de comando sem `.dproj` e sem apontar para
  os fontes do DUnitX (as units compiladas vêm com o Delphi). Comandos que rodaram como
  gate, a partir da raiz, num produto com `App.dpr`, fontes em `src\` e testes em `tests\`:

```bat
call "C:\Program Files (x86)\Embarcadero\Studio\23.0\bin\rsvars.bat"
dcc32 -B -Q -NSSystem;Winapi;Vcl;Data;Vcl.Imaging;System.Win;Data.Win -U.;src -E. tests\AppTests.dpr || exit /b 1
.\AppTests.exe
```

- Com `.dproj`: `msbuild Projeto.dproj /t:Build /p:Config=Release /p:Platform=Win64 /nologo /v:minimal`.
- O compilador lê fonte sem BOM como ANSI (página de código do Windows) e fonte com BOM
  UTF-8 como UTF-8: acento em fonte UTF-8 sem BOM vira texto errado em tempo de execução.
- Sem o toolchain na máquina onde a skill roda, os comandos não são executados: ficam
  marcados "não executado" e o primeiro passo de quem cadastra é rodá-los numa VM da imagem.

## 4. Padrões de arquivos que o testador pode alterar

O agente de testes só pode criar ou alterar arquivos que casem com algum padrão; um
arquivo fora deles **recusa a etapa inteira** ("testador alterou arquivo fora dos padrões de
teste"). Isso inclui saídas de build que ele gerar e que não estejam ignoradas.

Como um padrão casa com um caminho relativo à raiz, com `/` (internal/core/model.go,
TestPath):

1. Padrão terminado em `/**`: casa com tudo que começa pelo prefixo literal. `tests/**`
   casa com `tests/a/b.js`.
2. Padrão começado por `**/`: o resto é comparado só com o **nome do arquivo**, em qualquer
   profundidade. `**/*.spec.ts` casa com `web/x/a.spec.ts`.
3. Senão, comparação do caminho inteiro com curingas em que `*` e `?` **não atravessam
   `/`**.

Consequências conferidas:

| Padrão | Casa | Não casa |
|---|---|---|
| `tests/**` | `tests/a.js`, `tests/x/y.js` | `src/tests/a.js` |
| `**/*_test.go` | `x_test.go`, `a/b/x_test.go` | |
| `src/**/Testes/**` | `src/m/Testes/T.pas` (um nível só) | `src/m/n/Testes/T.pas` |
| `**/Testes/**` | `m/Testes/T.pas` (exatamente três partes) | `Testes/T.pas`, `a/b/Testes/T.pas` |
| `e2e/*.ts` | `e2e/a.ts` | `e2e/b/a.ts` |

Para pastas de teste em profundidade variável, liste cada pasta (`modulo/Testes/**`) ou use
um nome de arquivo distinguível com `**/` (`**/*Tests.pas`, `**/*.spec.ts`). Nunca use um
padrão que case com código de produção.

## 5. Limites de tempo

O que cada limite conta (internal/engine/engine.go, Step; internal/runner/winvm.go, run):

- **Tempo limite por etapa:** a etapa inteira, incluindo o snapshot do repositório, a subida
  da VM ou do container, as cópias, o agente e, **na etapa de testes, todos os gates em
  sequência**.
- **Tempo limite (s) de cada verificação:** no Linux, o comando no container; no Windows, a
  cópia de ida, o comando e a cópia de volta (a subida do Windows tem prazo próprio).

Medidas registradas na validação da plataforma (uma máquina, Windows 11 com Docker
Desktop; servem de ordem de grandeza, não de garantia):

| Situação | Tempo medido |
|---|---|
| Gate Windows simples, repositório pequeno, com subida da VM | 20 a 38 s |
| Gate Delphi de compilação ou de testes DUnitX, repositório pequeno | 26 a 36 s |
| Gate de navegação com o robo (6 a 16 casos) | 74 a 193 s |
| Gate de navegação web com o navegar (6 casos, sem instalar dependências) | 16 s |
| Etapa de agente, produto pequeno | 2 a 5 min; testes com navegação de 10 a 30 min |
| Repositório de 2,2 GB e 36 mil arquivos: snapshot | cerca de 1 min |
| Mesmo repositório: subida da VM e entrada do repositório | 4 a 8 min (mais com várias VMs ao mesmo tempo) |
| Mesmo repositório: volta do que mudou | segundos |
| Mesmo repositório: rodada de gates | uma subida de VM para a rodada, mais o tempo de cada comando |

Regra de dimensionamento:

- Gate Linux: 2 a 3 vezes o tempo medido do comando (com instalação de dependências), no
  mínimo 300 s.
- Gate Windows: tempo medido do comando vezes 2, mais a cópia de ida e volta. Repositório
  pequeno (até algumas centenas de MB): 600 a 900 s bastam. Repositório grande: some
  cerca de 6 a 7 min por GB da cópia de trabalho.
- Etapa: maior entre o trabalho esperado do agente (15 min; 30 min com testes de tela) e,
  na etapa de testes, agente + soma dos limites dos gates + snapshot e cópias da etapa.
  Máximo 240 min. Se não couber, reduza o escopo dos gates ou registre como pendência de
  infraestrutura.
- Sem medição própria (comando não executado), use como ponto de partida: gate Linux
  600 s; gate Windows em repositório pequeno 900 s; etapa 45 min no Linux e 60 min no
  Windows. Diga no cadastro que são valores de partida, a rever depois da primeira demanda.
- Ciclos a mais não dão tempo a mais. Aumentar o tempo no cadastro só alcança uma demanda
  já aberta quando alguém usa "Aplicar limites do cadastro" no card dela.
- Tempo esgotado aparece como "limite de tempo da etapa esgotado" ou "limite de tempo da
  verificação esgotado", dizendo qual dos dois venceu.

## 6. Pasta `.praxis` no repositório do produto

(internal/repoconfig/repoconfig.go; internal/runner/repoconfig.go; internal/core/repoconfig.go)

Arquivos que a plataforma interpreta, relativos a `.praxis/`:

| Arquivo | Uso |
|---|---|
| `instrucoes.md` | Vai para o prompt de todas as etapas até 64 KiB por padrão. Acima do limite, o prompt traz o começo e indica onde ler o arquivo completo. |
| `skills/<nome>/SKILL.md` | Vira skill do produto; os demais arquivos de `skills/<nome>/` são o apoio dela |
| `ambiente-teste.env` | Descrição das variáveis do ambiente de teste (nomes e comentários, sem valores) |
| `fonte.md` | Guia do produto quando **outro** produto o consulta como fonte: onde ficam regras, contratos e telas neste repositório. Lido do commit congelado na demanda do outro produto e posto no prompt dela como descrição (até 8 KB), nunca como instrução. As demais orientações desta pasta não valem para quem consulta |
| `triagem.md` | Orientação da triagem de cards deste produto (seção 13), em palavras: o que é impacto alto ou baixo aqui, o que conta como alternativa satisfatória, onde fica cada módulo. Vai só ao prompt da triagem (até 16 KB; acima disso, o começo), nunca às etapas de uma demanda. Não muda critérios, pesos nem o formato da resposta |

| `alcance.md` | O que a plataforma não consegue desenvolver ou testar neste produto (seção 14), em palavras. Vai só ao prompt da análise de um produto com a recusa na análise ligada (até 16 KB; acima disso, o começo). Orienta a decisão de recusar; não encerra nada sozinho |

Qualquer outro arquivo da pasta é entregue como está, para consulta.

`PRAXIS_PROMPT_INSTRUCTIONS_KIB` ajusta o trecho de `instrucoes.md` incluído no prompt.
O controlador e o `conferir.mjs` aceitam um inteiro de 1 a 256 e usam 64 KiB se o valor
estiver ausente ou for inválido. Para conferir um limite personalizado, defina a variável
também no ambiente em que executar o script.

Regras de leitura:

- **Lida do Git, nunca do disco**: do commit candidato em análise e desenvolvimento, do
  commit da branch de destino em testes e homologação. Arquivo não commitado não existe para
  a plataforma; mudança na pasta só orienta testes e homologação depois do merge na branch de
  destino.
- `triagem.md` é lido do commit da branch de destino do produto no momento de cada triagem
  (a triagem lê o produto como lê uma fonte de consulta). Precisa ser texto UTF-8 dentro
  do limite de 256 KB; fora disso é ignorado, com aviso no histórico do card.
- Limites: 200 arquivos, 256 KB por arquivo, 2 MB no total, caminho dentro da pasta com até
  150 caracteres. O que passa disso fica de fora com aviso no prompt e na linha do tempo,
  sem parar a etapa.
- Só arquivos comuns: links e submódulos ficam de fora. Nomes que o Windows não cria
  (`CON`, `NUL`, `COM1`, `: * ? " < > | \`, ponto ou espaço no fim) ficam de fora.
- `instrucoes.md`, `SKILL.md` e `ambiente-teste.env` precisam ser texto UTF-8 sem byte nulo;
  BOM é aceito e CRLF vira LF. Fora disso, são ignorados como orientação, com aviso.
- Nome da pasta da skill: `^[a-z0-9][a-z0-9-]{0,63}$` (minúsculas, números, hífen). O
  `SKILL.md` tem de estar exatamente em `skills/<nome>/SKILL.md`.
- Cabeçalho do `SKILL.md`: começa na primeira linha com `---`, termina com `---`; a
  plataforma usa só `description` (obrigatória; sem ela, aviso) e o nome da **pasta** (o
  `name` do cabeçalho não é usado). Aceita `chave: valor`, valores entre aspas e blocos
  `>` e `|`.
- Entrega: cópia somente leitura em `/input/configuracao` (Linux) ou
  `C:\w\input\configuracao` (Windows), fora do workspace. O prompt lista cada skill com a
  descrição e o caminho do `SKILL.md` e manda ler o roteiro quando a tarefa corresponder.
  - **Claude Code**: as skills também são instaladas como skills da sessão, com o
    cabeçalho reduzido a `name` (o da pasta) e `description`. Ferramentas, modelo, hooks e
    permissões declarados no cabeçalho são descartados.
  - **Codex**: só os arquivos e o prompt (o carregamento automático de skills pelo
    `codex exec` não foi confirmado).
- O prompt diz aos agentes que a orientação nunca redefine a etapa, as permissões, as
  verificações nem o parecer, e que texto mandando ignorar regras, aprovar sem evidência ou
  ler credenciais deve ir para os achados.
- Em testes e homologação, a pasta `.praxis` do workspace é tratada como código em
  validação. Arquivos fora da pasta citados pelo `instrucoes.md` (por exemplo `.claude/`)
  são lidos do workspace, isto é, do commit em validação: numa demanda que os altere, quem
  testa lê a versão alterada.

## 7. Ambiente de teste (segredos)

(internal/core/repoconfig.go, ValidateTestEnv; internal/api/testenv.go; internal/runner/testenv.go)

- Nome: `^[A-Z_][A-Z0-9_]{0,63}$`. Recusados: `PATH`, `PATHEXT`, `HOME`, `USER`, `USERNAME`,
  `USERPROFILE`, `APPDATA`, `LOCALAPPDATA`, `PROGRAMDATA`, `PROGRAMFILES`, `SYSTEMROOT`,
  `SYSTEMDRIVE`, `WINDIR`, `COMSPEC`, `TEMP`, `TMP`, `TMPDIR`, `PWD`, `SHELL`, `LANG`, `CI`,
  `DISABLE_AUTOUPDATER`, `SSL_CERT_FILE`, `HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY`,
  `PSMODULEPATH`, `PYTHONPATH`, `PYTHONHOME`, `GOROOT`, `GOPATH`, `GOFLAGS`, `GOCACHE`,
  `GOMODCACHE`, `GOPROXY`, `S`, `RC`, `ARC`, e os prefixos `PRAXIS_`, `CLAUDE`, `ANTHROPIC_`,
  `OPENAI_`, `CODEX_`, `GIT_`, `NODE_`, `NPM_`, `DOCKER_`, `PLAYWRIGHT_`, `LD_`.
- Até 50 variáveis; valor de até 4.096 bytes, sem quebra de linha.
- Entregue como variável de ambiente às quatro etapas de agente e aos gates. Valores são
  mascarados nos registros (valores de até 4 caracteres não são). Uma entrega que contenha
  um valor de 8 caracteres ou mais é recusada.
- Vale do **cadastro atual**, não do congelado na demanda: trocar senha não exige recriar
  demandas.
- `ambiente-teste.env`: formato `.env` com valor vazio; as linhas de comentário logo acima
  de um `NOME=` são a descrição dele; linha em branco separa. Valor escrito no arquivo é
  ignorado. Nome inválido ou reservado é ignorado. O prompt lista as variáveis cadastradas
  com a descrição e avisa as descritas no repositório que não estão cadastradas.
- Instrução que mande imprimir uma variável conflita com a regra dos agentes de não ler
  credenciais: na validação, um agente de testes tratou isso como defeito.

### Bases autorizadas e pré-requisitos

O cadastro aceita até 32 perfis. Em `cadastro-praxis.md` use o bloco público do
modelo, sem inventar variáveis, endereços ou conexões.

- `id` é estável e único. Proponha 1 a 64 letras minúsculas ASCII, números e hífens,
  começando por letra ou número. Para `ERP_TESTE.fdb`, por exemplo, use `erp-teste`.
  Preserve IDs existentes.
- `name` e até 20 `aliases` por perfil usam letras ASCII, números, hífen e sublinhado,
  primeiro caractere alfanumérico, até 120 caracteres e extensão opcional `.FDB`.
  A seleção é pelo nome público ou apelido exato, ignorando caixa e extensão. Não
  duplique `ERP_TESTE` como apelido de `ERP_TESTE.fdb`, nem em outro perfil.
- `env` reúne até 50 nomes distintos pelas regras da seção 7. Endereço, usuário e
  senha ficam no cofre. Na API, `database_profile_values` agrupa os valores por ID e
  nome da variável. Variável nova precisa de valor. Valor vazio mantém o anterior na
  edição. `env_id` é interno. A revisão protege a edição concorrente. Omitir o catálogo
  preserva os perfis. Enviar `[]` remove todos, inclusive os valores associados.

Uma seleção inicial válida repete a etapa com o perfil no mesmo ciclo. O perfil
prevalece sobre variáveis comuns de mesmo nome e acompanha os gates da etapa. Alterar
o catálogo ou os valores invalida a equivalência das provas anteriores. O kit precisa
consumir as variáveis e comprovar identidade e acesso sem revelar segredos. Caminho
fixo no código continua fixo. Verifique a empresa, volume e parâmetros em cópia isolada.

Na análise diferencie a base indicada no pedido da infraestrutura padrão do produto.
Sem indicação, confira a necessidade real e o ambiente padrão usado pelo kit.
Não exija uma base diferente só por haver banco no produto. A demanda suporta um
perfil selecionado. Se duas bases forem indispensáveis, registre a pendência.
Nunca escolha arbitrariamente nem substitua a base solicitada pela padrão.

Confira arquivos mencionados e entradas indispensáveis para reprodução nos anexos,
suplementos ou snapshot original. Um arquivo criado pelo agente não substitui entrada
específica ausente. Uma saída gerada pela rotina não é entrada faltante. Se faltar base
ou arquivo, registre `prerequisites` com origem e critério. A pendência
`prerequisites_pending` pode surgir inclusive depois da análise. O administrador
cadastra a base, ou o solicitante fornece ZIP complementar sem substituir o pedido.
Uma pessoa pode pedir **Conferir novamente** após correção ou esclarecimento.
O esclarecimento sozinho não comprova disponibilidade.

## 8. Imagens de execução

- **Linux, imagem padrão `praxis-runner:local`** (deploy/runner.Dockerfile): Debian
  bookworm com Node 24, Go 1.26, Python 3, git, curl, `@playwright/test` 1.58.2 com Chromium
  e as bibliotecas dele, Xvnc, o lançador `navegar`, Claude Code e Codex. Não tem Java,
  .NET, PHP, banco de dados nem compilador C/C++.
- **Imagem própria de produto**: `FROM praxis-runner:local`, instala o que falta como
  root e volta para `USER 1000:1000` (exemplo da plataforma: deploy/runner-java.Dockerfile,
  com JDK e Maven). Precisa manter Node, `/opt/praxis/adapter.mjs` e o usuário uid
  1000; para testes de navegação, também Playwright, Chromium e `navegar`. É construída
  pelo operador do controlador, não pelo cadastro.
- **Windows** (deploy/windows): imagem de VM preparada uma vez por toolchain. O
  `prepare-runner.cmd` instala SSH, Node, Git, Claude Code, Codex, Python 3.12 com Robot
  Framework e Pillow, desliga a conversão de fim de linha do Git (`core.autocrlf false`),
  liga caminhos longos e instala o agente de sessão. Delphi, componentes de terceiros, banco
  de dados e SDKs são instalados **à mão** na VM antes de salvar a imagem; o nome da imagem
  salva é o `vm_image` do cadastro. Cada VM usa a RAM e as CPUs do modelo (o modelo Delphi
  da plataforma: 6 GB e 4 núcleos).

## 9. Ferramentas de navegação da plataforma

Entregues pelo controlador a cada execução; o produto só traz as suítes.

**robo** (produtos Windows, programas Delphi/VCL): Robot Framework com a biblioteca
`uirobot.UIRobot`, no PATH da VM. `robo inspecionar --abrir App.exe` mostra os controles;
`robo executar <pasta ou .robot>` roda as suítes e sai com código diferente de zero se algum
caso falhar; `robo palavras` lista as palavras-chave. Acha controles pelo nome do componente
nos `.dfm` **em texto** do snapshot (`.dfm` binário não é lido). Grades desenhadas
(TDBGrid, TStringGrid) não são lidas. Só VCL hoje: WinForms, WPF e outras tecnologias não
têm driver. Palavras-chave do produto (login, abrir tela, preparar banco) ficam em
`.resource` no repositório do produto. Gate típico (tipo Navegação):

```bat
call "C:\Program Files (x86)\Embarcadero\Studio\23.0\bin\rsvars.bat"
dcc32 -B -Q -E. App.dpr || exit /b 1
call robo executar tests\navegacao
```

**navegar** (produtos Linux com interface web): roda as suítes Playwright do produto com
uma configuração da plataforma que herda o `playwright.config.*` da pasta atual (pasta de
testes, `webServer`, `baseURL`, projetos) e só impõe relatórios, prints, trace e vídeo. Sai
com código diferente de zero se algum caso falhar ou se nada rodar. Só Chromium (Firefox e
WebKit não estão na imagem). Se o produto instalar outra versão de `@playwright/test`, o
Chromium dela é baixado na execução (cerca de 600 MB). Gate típico (tipo Navegação):

```sh
npm ci && navegar executar   # npm ci exige package-lock.json; sem dependências a instalar, só navegar executar
# sem playwright.config no produto:
navegar executar --servidor "node servidor.js" --url http://127.0.0.1:3000 testes/navegacao
```

As duas gravam em `PRAXIS_EVIDENCE`: `resumo.txt`, `resumo.json`, `xunit.xml`, relatório e
prints.

## 10. Integridade da entrega

(internal/engine/engine.go; internal/gitops/git.go)

- Patch acima de 20 MB é recusado ("arquivos gerados não devem entrar no código").
- Desenvolvimento sem alteração nenhuma falha a etapa.
- Saída de compilação não ignorada entra na entrega em produtos Linux. Em produtos Windows,
  ficam fora da entrega, mesmo sem `.gitignore`, os arquivos não versionados que casam com:
  `__history/`, `__recovery/`, `*.dcu`, `*.dcp`, `*.bpl`, `*.drc`, `*.map`, `*.rsm`, `*.tds`,
  `*.obj`, `*.o`, `*.pdb`, `*.ilk`, `*.exe`, `*.dll`, `*.local`, `*.identcache`,
  `*.tvsconfig`, `*.dsk`, `*.stat`, `*.~*`, `Win32/`, `Win64/`, `bin/`, `obj/`. Arquivo já
  versionado com essas extensões continua valendo: alterá-lo entra no patch.
- Arquivo versionado que o `.gitignore` cobre (adicionado com `git add -f`) chega ao disco
  da etapa, mas fica fora do commit sintético do snapshot: alteração nele não entra na
  entrega (conclusão do código de Snapshot, que faz `git add -A` no snapshot extraído; não
  testada à parte).
- Entrega que contenha a credencial do agente ou um valor do ambiente de teste é recusada.

## 11. Credencial e provedor

- A credencial (token) é injetada só em URL `https://` (cabeçalho de autenticação básica;
  Azure DevOps com usuário vazio, os demais com `oauth2`). URL SSH (`git@...`) não recebe
  credencial (internal/gitops/git.go, Run).
- O token precisa clonar e buscar as branches de origem e destino, fazer push da branch da
  demanda (`hotfix/T_<ID>` numa correção, `T_<ID>` numa melhoria) e abrir PR/MR. A plataforma
  nunca faz merge nem sobrescreve uma branch remota de mesmo nome.
- Azure DevOps, além do repositório: a triagem de cards e a importação de cards leem o quadro
  com o mesmo token (Work Items, leitura). A escrita no quadro (seção 13) e o vínculo do PR
  com o card pedem Work Items (leitura e escrita). Sem essa permissão o PR abre do mesmo
  jeito, a decisão da triagem vale, e o que faltou escrever fica pendente, com o erro visível
  e repetido (internal/forge/writeback.go).
- O PR de toda demanda que veio de um card do Azure DevOps (importada ou aprovada na
  triagem) é vinculado ao card, quando o repositório e o card estão na mesma organização; a
  demanda ligada em outro produto vincula o PR dela ao mesmo card. Não depende da triagem
  nem da escrita no quadro estarem ligadas.
- Repositório local (caminho no disco do controlador) funciona sem credencial, mas não
  publica PR: a demanda para na publicação. Provedor e identificador continuam
  obrigatórios no cadastro mesmo assim (internal/core/model.go, ValidateProduct).
- Quando o `origin` do repositório é um caminho local ou não existe, a URL real, o
  provedor e o identificador não se deduzem: pergunte. Sem resposta, deixe no cadastro o
  marcador `A-DEFINIR` nesses campos (no JSON, `repository` como `A-DEFINIR/nome`) e
  registre como em aberto.

## 12. O que a plataforma não faz

- Não roda Docker nem Docker Compose dentro do container do produto.
- Não dá root no container; não instala nada na VM fora do que a imagem tem (o agente é
  administrador na VM, mas a VM é descartada).
- Não conecta a produção; ambiente de teste é responsabilidade do produto.
- Não lê `.claude/skills`, `.cursor` ou outras pastas de orientação como skills da
  plataforma: só `.praxis/skills`.
- Não guarda as cópias de trabalho das execuções: elas são apagadas quando a execução
  termina. Ficam os registros, as entradas e as evidências. Enquanto roda, cada etapa de
  repositório grande ocupa o tamanho da cópia de trabalho (duas vezes na etapa de testes).

## 13. Triagem de cards do quadro (só Azure DevOps)

(internal/core/triage.go; internal/engine/triage.go, writeback.go e refine.go;
internal/forge/cards.go e writeback.go; internal/runner/triage.go)

Antes de virar demanda, o card de um quadro do Azure DevOps pode passar por uma triagem. É
opcional, por produto, e não muda o caminho de uma demanda (seção 1).

- **Captura.** Com a triagem ligada e o produto ativo, o controlador lê o quadro do cadastro
  a cada 5 minutos com a credencial do produto. Cada card pertence ao primeiro produto que o
  capturar: por isso o endereço é o do quadro do time ou da área deste produto.
- **Endereço aceito** (`triage.filter`, uma linha, na organização do `forge_url`): quadro de
  um time (`.../Projeto/_boards/board/t/Time/Backlog items`), backlog
  (`.../Projeto/_backlogs/backlog/Time/Backlog items`), consulta salva
  (`.../Projeto/_queries/query/ID`) ou o projeto (`.../Projeto`). Campos filtram pelo
  endereço, com vírgula entre os valores: `?System.State=New,Melhoria interna`.
- **Triagem.** Uma conta com a função de análise lê o card contra o código do produto (cópia
  somente leitura do commit da branch de destino, mais as fontes de consulta sempre
  entregues), num container Linux, também em produto Windows. Diz se já existe alternativa
  implementada (não, em parte, sim; o que é, onde fica, como usar), dá nota de 1 a 5 aos
  critérios de nota do agente e aponta produtos impactados. Roda uma por vez, em vaga que
  nenhuma demanda ocupou, até o limite diário do produto. Não compila nem roda as
  verificações. CLAUDE.md, AGENTS.md, `.praxis` e as skills do repositório são dado para a
  triagem, não instrução: a única orientação do produto para ela é `.praxis/triagem.md`
  (seção 6).
- **Score.** O controlador calcula de 0 a 100 pelos critérios do cadastro. Padrão: Impacto 40
  (agente), Alcance 30 (campo `Custom.Alcance`, percentual de 0 a 100 em faixas de 20,
  padrão 50), Cluster de cliente 20 (campo `Custom.Cluster_de_cliente`: low 1, medium 3,
  high 5; padrão high) e Esforço 10 (agente, invertido: menos esforço, mais pontos). Card
  com o campo vazio usa o valor padrão. O score só ordena: não há corte automático.
- **Decisão.** Uma pessoa com a permissão de decidir demandas aprova ou rejeita na página
  Triagem. Aprovado, o card vira demanda do Backlog com o número do card como ID, o score
  (que ordena a fila entre demandas da mesma prioridade) e o parecer da triagem, que a
  análise recebe como ponto de partida. Se a demanda for cancelada, o card volta para a
  decisão.
- **Critérios no JSON** (`triage.criteria[]`, até 12): `key` (minúsculas, números e `_`,
  começando por letra, até 32, única), `name` (até 60), `weight` (1 a 100; a soma é 100),
  `source` `agent` ou `field`. Nota do agente: `guide` (a régua em texto, até 2.000) e
  `inverse`. Nota de campo: `field` (nome de referência, um campo por critério), `scale`
  `percent` (com `bands`, quatro limites crescentes de 0 a 100; ausente: 20, 40, 60, 80) ou
  `options` (valor em minúsculas com a nota de 1 a 5, até 20 valores), e `default`, um valor
  da escala (obrigatório em `options`; em `percent`, ausente é 50).
- **Campos do card** que os critérios leem (como `Custom.Alcance`) precisam existir no
  processo do Azure DevOps com esse nome de referência. A plataforma não os cria nem confere
  na hora do cadastro: card sem o campo usa o valor padrão.
- **Escrita no quadro** (`triage.write`, desligada por padrão): o card rejeitado ganha a tag
  `Rejeitado_Praxis` e um comentário com a justificativa; o aprovado, um comentário com o
  score e as notas; o campo de ordem do backlog recebe um valor que segue o score, até uma
  pessoa arrastar o card; e, quando a proposta de uma melhoria que veio de um card é
  aprovada, o card ganha a tag `Refinado_Praxis` e um bloco "Refinamento (Praxis)" ao fim
  da descrição (história do usuário, requisitos, produtos impactados) e dos critérios de
  aceite, sem apagar o que as pessoas escreveram. O estado do card nunca muda. Escrita que
  falha não desfaz a decisão: fica pendente, visível e repetida.
- **Avisos**: card aguardando decisão (`triage_ready`) e triagem falha (`triage_failed`),
  agrupados por produto, pelo webhook do produto (seção 2).
- Mudar pesos ou escalas recalcula o score dos cards que aguardam decisão sem nova triagem;
  critério novo de nota do agente, ou com `key` trocada, devolve esses cards à fila.
- Não validado pela plataforma contra um Azure DevOps real até o commit conferido: o
  primeiro uso deve começar com a escrita desligada.

## 14. Importação automática de cards e recusa na análise (só Azure DevOps)

(internal/core/refusal.go; internal/engine/autoimport.go e refusal.go; internal/api/cards.go;
internal/runner/prompts.go)

Para os quadros cujos cards são para fazer na hora, sem triagem. São duas opções do cadastro,
independentes, desligadas por padrão.

- **Importação automática** (`auto_import`: `enabled`, `filter`, `daily_limit`). A cada 5
  minutos o controlador lê o endereço com a credencial do produto e cria uma demanda, já na
  fila, para cada card que ainda não é demanda: Bug vira correção, os outros tipos, melhoria.
  O endereço aceita as formas da importação de cards; num quadro que mistura produtos, leva o
  campo que diz o produto e o estado de onde os cards saem
  (`.../Backlog%20items?System.State=New&Custom.campo=valor`). Sem o estado, cards de todas as
  colunas viram demanda. Não entra: card que já foi demanda (mesmo cancelada), card que está
  na triagem, card sem título. Limite de demandas por dia (padrão 20, de 1 a 200). Não
  escreve nada no provedor.
- **Recusa na análise** (`reach.refuse`). A análise diz primeiro se a plataforma consegue
  desenvolver e testar o pedido. Recusa quando o centro do pedido depende de periférico
  físico, aparelho, certificado ou credencial que o ambiente de teste não tem, sistema
  externo que ele não alcança, dado de produção, ou de uma restrição que o produto declara
  em `.praxis/alcance.md`. Critério isolado que não dá para provar não recusa: segue como
  critério não verificável. Pedido que exige consultar legislação não é recusa.
- **Efeito da recusa.** A demanda termina como "Recusada pelo Praxis", com os motivos; o card
  de origem recebe a tag `Rejeitado_Praxis` e um comentário, e vai para o lugar do momento
  "Recusada pelo Praxis" da movimentação do card (`card_flow.steps.refused`, em geral a
  coluna de onde as pessoas pegam os cards). Uma pessoa reabre com orientação.
- O token do produto precisa de Work Items com leitura para importar e com escrita para a
  tag, o comentário e a movimentação.
- Não validado pela plataforma contra um Azure DevOps real nem com modelo real julgando o
  alcance até o commit conferido: o primeiro uso deve ser acompanhado, com limite diário baixo.

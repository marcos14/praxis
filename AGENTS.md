# Praxis 2

Projeto independente da StackPonno, do Runner de Suporte e do Praxis anterior (versão 1).
Nunca alterar esses projetos ou suas credenciais como efeito colateral de trabalho aqui.

Projeto de código aberto de Marcos Agnes (github.com/marcos14/praxis), criado em parceria com
a Junsoft. A parceira só é citada aqui e na linha de autoria do README: não ponha o nome dela
em caminho de módulo, código, comentário, exemplo ou registro de validação.

Nome: Praxis 2 no painel, nas mensagens e na documentação; `praxis` nos identificadores
técnicos: módulo Go `github.com/marcos14/praxis`, binário `praxis` (cmd/praxis), banco
`praxis.db`, imagens `praxis-runner` e `praxis-controller`, variáveis `PRAXIS_`, pasta
`.praxis` dos produtos, `/opt/praxis` nos containers, containers e VMs `praxis-<instância>-...`,
cookie `praxis_session`, chaves de acesso `praxis_...` e a tarefa "Praxis Sessao" das imagens
de VM. Até 2026-11-22 o projeto se chamava "Orquestrador Harness" e esses nomes eram
`orquestrador`, `ORCH_` e `oh`. Do nome antigo o código conhece só o necessário para não
perder dados nem expor segredo: o controlador se recusa a iniciar com variável `ORCH_*`
definida ou com `orquestrador.db` na pasta de dados sem `praxis.db` (cmd/praxis/legacy.go),
e as chaves de acesso emitidas antes (`oh_...`) continuam válidas e mascaradas nos
registros. Não há leitura da pasta `.orquestrador`: repositório preparado antes renomeia a
pasta. Imagem de VM preparada antes continua válida (o controlador acha a tarefa do agente
de sessão pelo que ela executa, não pelo nome).

O Praxis versão 1 também se chama `praxis.exe` e pode estar rodando como serviço na mesma
máquina (outra pasta, outra porta, dados em `%LOCALAPPDATA%\praxis`). Nunca encerre processo
pelo nome da imagem (`taskkill /im praxis.exe`): encerre o controlador desta pasta pelo PID
ou pelo terminal que o iniciou.

## Objetivo
Receber demandas de negócio pela web/API e conduzir análise, desenvolvimento, testes
independentes e revisão final até abrir PR/MR. O humano decide o merge; depois de aberto o PR/MR,
o Praxis só lê o estado dele no provedor, para a demanda sair de "PR aberto" quando ele é concluído
ou abandonado (decisão 111). Cada papel
(desenvolvimento, que inclui a análise; testes; homologação) tem a sua própria conversa e a sua
conta na demanda, retomadas a cada volta (decisões 89 e 90).

## Arquitetura
Go 1.26, SQLite com WAL, API HTTP e frontend sem build embutido no binário.
Um controlador por diretório de dados; concorrência dentro desse controlador.
Docker é obrigatório para executar código de produtos e harnesses. Os containers de
etapa não recebem socket Docker, credenciais Git, banco do controlador ou outros agentes.
Produtos Windows usam uma VM descartável por etapa, com as mesmas restrições de dados.
Cada demanda tem worktree própria; cada etapa recebe um snapshot Git sem histórico.

## Invariantes
- Pedido original é imutável depois que um agente assume a demanda; antes disso (Backlog),
  humanos podem editá-lo, sob a mesma trava do agendamento. Depois, o tipo só muda quando um
  humano converte uma correção bloqueada por regra de negócio em melhoria, e o anexo só pode
  ser removido (nunca trocado ou incluído; decisão 30). Suplementos de pré-requisitos são
  registros separados, imutáveis e sujeitos a nova conferência (decisão 73). Produto é congelado na criação
  (só os limites de tempo podem ser trazidos do cadastro depois, por ação humana).
- Testador recebe pedido original + snapshot (numa melhoria, também a proposta aprovada por um
  humano, com as telas da proposta visual; numa correção, também a mudança de regra que um
  humano aceitou: ambas passam a fazer parte do pedido); não recebe plano, bandeira, as
  devoluções ou conversa de desenvolvimento. Do livro de evidências (decisão 94) recebe, das
  provas do desenvolvimento, só o arquivo de teste, o comando e o commit.
- Desenvolvedor, testador e revisor final têm identidades distintas por demanda.
- A conversa de um papel nunca é montada na máquina de outro papel, nunca guarda a
  credencial e nunca entra em artefato, log, evento ou resposta da API (decisão 89).
- Resultado oficial não depende de bancada quente: as verificações do controlador rodam em
  cópia limpa do commit (decisão 90).
- Sorteio ocorre entre harnesses elegíveis e depois entre contas disponíveis.
- Apenas o controlador cria commits na worktree canônica, faz push e abre PR/MR.
- Nenhum merge automático. Publicação exige gates e pareceres sobre o mesmo commit. Demanda
  movida por um humano para outra coluna nunca abre PR/MR (decisão 33). O Praxis nunca conclui,
  abandona nem reativa um PR/MR: só lê o estado dele (decisão 111).
- O que o Praxis escreve num card do Azure DevOps nunca segura nem reprova a demanda: comentário,
  tag, ordem, refinamento, vínculo do PR (decisões 37 e 38) e a movimentação do card entre colunas
  (decisão 112) são pendências repetidas até darem certo, com o erro visível.
- Segredos são AES-GCM em repouso, nunca retornados pela API, nem enviados no prompt. A URL
  do webhook de avisos é segredo: também nunca vai para log, evento, mensagem ou erro.
- Falta de agente, credencial, teste ou evidência não equivale a aprovação.
- Novos adaptadores implementam o contrato do runner; não aceitar comando arbitrário do solicitante.
- Testes podem acrescentar arquivos somente nos padrões administrados do produto.

## Desenvolvimento
Comandos: go test ./... ; go vet ./... ; go build ./cmd/praxis.
Frontend: node --check web/app.js. Docker: docker compose config --quiet.
Teste real do pipeline usa harness falso explícito em imagem de teste, sem simular aprovação
em produção. Não fazer chamadas pagas nem abrir PRs remotos para testar sem necessidade.

## Decisões
1. 2026-11-20: reaproveitar os padrões de fila, adaptação de CLI, worktrees e credenciais
   dos projetos de referência; implementação independente, sem importar dependências deles.
2. Isolamento reduz compartilhamento de contexto; não é promessa de ausência absoluta de
   viés. Testes determinísticos e evidências complementam os pareceres dos modelos.
   Revisto na decisão 27: as etapas continuam em identidades e sessões separadas, mas
   recebem o histórico da demanda.
3. Codex aceita sessão auth.json renovável ou API key. Código de dispositivo é temporário
   para login, não uma credencial permanente. Claude aceita setup-token ou API key.
4. SQLite atende uma instalação com controlador único. Distribuição entre servidores
   exigirá leases/fencing distribuídos e um armazenamento central antes de escalar.
5. A UI separa abertura de demandas (linguagem de negócio) de administração técnica.
6. Clones são separados por produto e URL do repositório. Editar um produto nunca
   redireciona as worktrees de demandas existentes para outro remote.
7. Reserva de conta e edição de credencial compartilham a mesma trava. Evidências
   só podem ser baixadas por acesso autenticado, sem seguir links do filesystem.
8. O sorteio preserva uma atribuição viável de três identidades independentes;
   retrabalho prefere a identidade anterior para não esgotar o time sem necessidade.
   Revisto na decisão 89: o papel fica com a conta que começou a conversa dele e espera
   por ela; o sorteio só vale para a primeira entrada do papel e para a troca de conta.
9. Links versionados e submódulos são recusados. Dependências ignoradas pelo Git,
   incluindo links em node_modules/.bin, podem existir no ambiente descartável.
   Após interrupção abrupta, a recuperação remove credenciais temporárias abandonadas.
10. Produtos Windows rodam em VM descartável por etapa e por gate (runner.WinVM), com
    disco de sobreposição sobre uma imagem pronta. Uma VM fixa por produto foi descartada:
    não paraleliza e guardaria sessão e credencial entre etapas. A senha SSH é a do
    template, aceita enquanto as VMs só são alcançáveis a partir do host (POC).
    Revisto na decisão 89: a conversa do papel passa de uma etapa à outra do mesmo papel,
    guardada no controlador (fora da VM) e sem a credencial.
11. Saída de compilação não versionada fica fora da entrega em produtos Windows por
    exclusão no snapshot (gitops.WindowsBuildOutput), sem depender do .gitignore do produto.
12. Verificações de produtos Windows rodam pelo cmd; PowerShell é chamado pelo comando.
13. 2026-11-21: atividade ao vivo. O formato de cada harness fica só no adaptador, que
    emite eventos normalizados (`@@praxis-activity {json}`) no mesmo stdout da saída bruta.
    O controlador grava run.log e activity.jsonl por linha completa e mascarada (nunca
    por bloco de leitura) e repete o mascaramento no fim com a credencial renovada.
    O painel consulta por polling curto; as rotas são somente leitura e abertas a qualquer autenticado.
    Claude roda com --output-format stream-json --verbose. A página da demanda é a exceção
    ao polling (decisão 30).
14. 2026-11-21: canal de sessão nas VMs Windows (PRAXIS_VM_CHANNEL=session|ssh). Etapas e
    gates rodam na área de trabalho do usuário logado no boot, por arquivos no
    compartilhamento. A imagem guarda só um bootstrap versionado (session-agent.cmd,
    tarefa no logon); script da etapa e adaptador vêm do controlador a cada boot. O SSH
    fica em todas as imagens como canal antigo selecionável e como supervisão: em falha
    do canal de sessão, diagnóstico por SSH vai mascarado para o log. Nunca reexecutar a
    etapa pelo SSH automaticamente; trocar de canal é configuração explícita.
15. 2026-11-21: quadro de demandas. A coluna é derivada só no backend (core.Column) a
    partir de etapa e status; o painel não arrasta cards. Agendamento (engine.Before):
    prioridade primeiro em qualquer coluna, depois da direita para a esquerda (publicação,
    homologação, teste, desenvolvimento, análise iniciada, backlog), depois a mais antiga;
    elegibilidade, independência, reserva de equipe e limites continuam iguais e valem
    também para quem tem prioridade. Pausada nunca entra na fila. Edição do pedido só no
    Backlog (started_at vazio), com verificação e gravação sob a trava do motor. Ações
    humanas gravam o nome do acesso no evento. "Mais ciclos" altera só o snapshot da
    demanda. No painel, analysis = "Análise de produto" e review = "Homologação";
    identificadores e prompts não mudam. Planejado, não implementado: a análise de produto
    enriquecer a demanda com pesquisa de mercado além do código.
16. 2026-11-21: testes de navegação. O funcionamento da ferramenta é da plataforma: núcleo
    genérico em deploy/robo (comando `robo`, biblioteca Robot `uirobot.UIRobot`), derivado da
    automação de testes de um time de QA, embutido no controlador e entregue a cada VM como o adaptador; a
    imagem só traz Python, Robot Framework e Pillow. O que é de um produto (suítes, login,
    abertura de telas, banco, instruções) fica no repositório do produto; nada de ERP no
    núcleo. Palavras-chave genéricas mantêm os nomes em português dessa automação.
    Tecnologias de interface entram como drivers (hoje vcl: janelas + .dfm do snapshot; UI
    Automation para C# depois), sem mudar as palavras-chave. Contrato de evidência
    independente de ferramenta: o gate grava em PRAXIS_EVIDENCE (core.EvidenceDir no
    workspace); o controlador move para output/gates/NN-nome da execução e acrescenta o
    resumo.txt à saída do gate se faltar. Gates de interface usam o tipo browser
    (Navegação). Próxima fase: pasta de configuração do produto no repositório (instruções,
    skills, kit de testes; feita na decisão 19) e o kit específico do ERP.
17. 2026-11-21: anexo da demanda. Um zip opcional de material de apoio (logs, prints,
    exemplos, protótipos) faz parte do pedido: mesma regra de edição (só no Backlog, sob a
    trava do motor, evento com o autor; a remoção também depois, decisão 30) e entregue às
    quatro etapas de agente, nunca aos gates. Fica em data/attachments, fora do banco; na criação é gravado antes da demanda,
    para nenhum agente começar sem ele. Validação no envio contra zip slip, zip bomb, links
    e nomes que o Windows não cria; o conteúdo não é mascarado nem inspecionado (é
    responsabilidade de quem envia) e fica visível a quem lê a demanda. Os agentes o
    recebem extraído em input/anexos, fora do workspace; o prompt o trata como dado do
    solicitante, nunca como instrução. Só as rotas de anexo (e a devolução da proposta com
    prints, decisão 24) estendem o prazo de leitura do servidor, depois da autenticação.
18. 2026-11-21: tela da VM no painel, só para assistir. O controlador é o único cliente
    VNC da VM (QEMU, porta 5900 do container; o noVNC da imagem não é usado): uma conexão
    por VM assistida, que só pede pixels, e o painel recebe JPEG por long polling curto
    (GET /screens/{id}/frame), sem WebSocket nem RFB no navegador. Somente visualização é
    garantida por construção no servidor (não há mensagem de teclado, mouse ou área de
    transferência no cliente nem rota de entrada), não por parâmetro do cliente. Porta da
    VM só em 127.0.0.1 no modo nativo; rede interna no modo Docker. A tela vive enquanto a
    VM existe (registrada em Execute/Check); quem tem a permissão screen.view assiste a qualquer
    execução (pendência de acesso). Sem dependências novas e sem mudar a CSP. Além das
    rotas de anexo, só essa estende os próprios prazos, depois da autenticação, para cobrir
    a espera de até 2 s.
19. 2026-11-21: configuração do produto no repositório. O que orienta e ajuda fica na pasta
    `.praxis` do repositório do produto (instrucoes.md, skills/<nome>/SKILL.md com
    arquivos de apoio, ambiente-teste.env só com nomes e descrições); o que fiscaliza (gates,
    padrões de teste, limites, infraestrutura) e o que é segredo fica no cadastro. O kit de
    testes é código comum do repositório. O campo de instruções do cadastro continua como
    complemento. Regra de confiança: análise e desenvolvimento seguem a pasta do commit
    candidato; testes e homologação seguem a do commit de destino da demanda, nunca a do
    candidato (uma mudança na pasta só orienta quem fiscaliza depois de mesclada). Lida pelo
    Git (nunca do workspace), com limites; entregue em input/configuracao e numa seção do
    prompt que nunca redefine etapa, permissões ou regras. No Claude Code as skills também
    vão para CLAUDE_CONFIG_DIR/skills com cabeçalho reduzido a name e description (ferramenta
    Skill liberada); no Codex, só arquivos e prompt (carregamento pelo exec não confirmado
    na documentação). Ambiente de teste: nome → valor no cofre, somente escrita, entregue
    como variável de ambiente às etapas e aos gates (docker --env NOME; arquivo na pasta de
    controle da VM, apagado ao final), mascarado como credencial, lido do cadastro atual
    (rotação sem recriar demandas). Próxima fase: o kit do ERP (skill do time de QA e
    palavras-chave do produto migradas para o repositório dele).
20. 2026-11-21: testes de navegação web em produtos Linux. Ferramenta da plataforma
    `navegar` (deploy/navegador): roda as suítes Playwright do produto com uma configuração
    da plataforma que herda o playwright.config do produto (sem exigir mudança nas suítes nem
    na configuração) e impõe só relatórios, saídas, prints, trace e vídeo; mesmo contrato de
    evidência e mesmo formato de resumo do robo. Volume: print do estado final de cada caso e
    de toda falha, no máximo 20 de casos aprovados por execução (excedentes saem também do
    relatório HTML), trace e vídeo só de falhas. A imagem do runner traz o pesado (Node,
    @playwright/test, Chromium, Xvnc e um lançador estável); a ferramenta é embutida no
    controlador e montada somente leitura em /opt/praxis/navegador em todo container
    Linux, etapas e gates, a cada execução, como o robo nas VMs. Tela ao vivo nos produtos
    com gate de Navegação: o navegar roda o Chromium com janela num Xvnc que escuta só em
    127.0.0.1 do container e recusa entrada de qualquer cliente; o controlador é o único
    cliente, por `docker exec` de uma ponte stdin/stdout, com o mesmo cliente VNC somente
    leitura, rotas e modal das VMs. Descartadas a porta publicada em 127.0.0.1 e a rede
    compartilhada (a rede das VMs exporia SSH e VNC delas aos containers de produto): o exec
    vale igual nos modos nativo e Docker, sem porta nem rede. O endurecimento do container
    não mudou.
21. 2026-11-21: plano em fases e desenvolvimento com subagentes. A análise divide o plano em
    fases com separação lógica, uma por item de plan (objetivo, arquivos, dependência, como
    verificar), na quantidade que o trabalho pede; trabalho pequeno é uma fase. Com mais de
    uma fase, o desenvolvedor executa fase a fase, cada uma num subagente com só o contexto
    dela (independentes em paralelo, dependentes em ordem), integra, roda as verificações e
    responde sozinho pelo parecer; com fase única ou correção pontual de retrabalho, executa
    direto; sem subagentes no harness, fase a fase validando cada uma. Testes de tela na VM
    e servidores/portas no container, um por vez, conduzidos pelo desenvolvedor. Subagentes
    são internos à etapa (mesma conta, máquina e snapshot): schema do parecer, ValidateReport,
    sorteio e independência não mudam. Claude Code: ferramenta Agent em --allowedTools com
    dontAsk (herdado pelos subagentes), em primeiro plano (CLAUDE_CODE_DISABLE_BACKGROUND_TASKS,
    que também desliga Bash em segundo plano; um -p descarta subagente de fundo após 10 min
    ocioso), sem fork (copiaria a conversa inteira), sem aninhamento e com o texto deles no
    stream. Codex: multi_agent já é padrão no exec e fica explícito; o exec --json só mostra
    as chamadas spawn_agent/wait (collab_tool_call), não as ações dos subagentes, então o
    painel mostra delegação e resultado, sem o passo a passo. Atividade: campos opcionais
    subagent, subagent_title e subagents; o painel agrupa por delegação e o Time mostra os
    subagentes em execução. Custo: subagentes consomem mais tokens da conta (contexto
    próprio por fase, resumo de volta); por isso não se força divisão em demanda pequena.
22. 2026-11-21: sinal de vida da VM (canal session). O script entregue a cada boot
    (session.cmd + alive.cmd) mantém, no mesmo console e sem janela (`start /b`), um contador
    regravado a cada 5 s em session.alive; o controlador só detecta que mudou, pelo próprio
    relógio, nunca compara horários com o da VM. Sinal parado por mais de
    PRAXIS_VM_HANG_MINUTES (padrão 5) depois de o agente assumir: "VM travada", diagnóstico
    (SSH e o que o host vê do container) e VM destruída, sem esperar o limite da etapa. O
    diagnóstico tem prazo próprio, então também sai no estouro de tempo; só o cancelamento
    pelo controlador não é diagnosticado. VM travada é falha de infraestrutura: o motor
    repete uma vez, numa VM nova, a etapa (mesmo commit, sem ciclo, evento vm_retry; a
    contagem vem das runs da etapa e ciclo) ou o gate; a segunda travada segue o caminho
    normal de erro. Sem imagem nova nem mudança no protocolo do agente de sessão; o canal
    ssh fica sem sinal de vida.
23. 2026-11-22: repositório grande (teste com o ERP, 34 mil arquivos). O snapshot extrai o
    `git archive` em fluxo, sem carregá-lo na memória. O KVM é conferido antes de cada VM
    (o Docker Desktop desliga o motor quando ocioso e o módulo some). As cópias do
    repositório de uma execução (runs/ID/workspace e runs/ID/gates) são descartadas quando
    ela termina, com sucesso ou não, e na recuperação após reinício; registros, entradas e
    evidências ficam. Tempo esgotado diz qual limite venceu ("limite de tempo da etapa" ou
    "da verificação"), continuando a ser context.DeadlineExceeded para o código. Limites de
    tempo do cadastro chegam a uma demanda existente só pela ação humana `limits`: copia o
    limite da etapa e o de cada verificação de mesmo nome para o snapshot da demanda, nada
    mais (comandos, verificações e ciclos continuam congelados), grava evento com o autor e
    retoma a demanda parada por falha. Os limites da verificação e da etapa contam a
    transferência do repositório para dentro e para fora da VM. Em 2026-11-25 ela deixou de
    ser arquivo a arquivo (robocopy pelo compartilhamento: 11 min por VM no ERP e 40 min
    com três VMs ao mesmo tempo): entra em 4 partes tar extraídas em paralelo e volta só o
    que mudou, num zip com a lista de alterados e removidos (internal/runner/workspace.go
    e workspace.ps1); o controlador desconfia do que vem da VM. O disco da VM usa cache
    de escrita (PRAXIS_VM_DISK_CACHE) e o snapshot é criado sem compressão. Os gates de
    uma rodada usam uma VM só (internal/runner/gates.go, PRAXIS_VM_GATES): cada gate
    trabalhava de 30 s a 3 min e gastava de 8 a 13 min ligando a própria VM. Continua em aberto: escopo parcial por produto.
24. 2026-11-22: tipo de demanda e aprovação humana da proposta, em três fases (todas
    implementadas; veja o fim do item). Pedido do proprietário:
    - Na criação, a demanda informa o tipo: correção (bug, as chamadas N3) ou melhoria
      (work item). Melhoria pode pedir proposta visual.
    - Correção restaura um comportamento anômalo (cálculo errado, formatação errada) sem
      mudar regra de negócio e segue sem validação humana, porque o volume não comporta
      SLA com um humano em cada uma. Se a correção mudar regra de negócio, o card é
      bloqueado e um humano decide: aceita a proposta ou transforma o card em melhoria.
      Mudar regra de negócio sem validação humana nunca é aceito.
    - Melhoria: a análise entende o pedido e documenta no card a proposta, os impactos (o
      que muda), as demais rotinas afetadas e os critérios de aceite. Um humano aprova ou
      devolve com um texto dizendo o que faltou; o analista aprofunda e complementa.
      Aprovada, segue para desenvolvimento e o fluxo continua como hoje.
    - Proposta visual (telas novas ou alteradas) só quando pedida na criação, porque
      consome tokens e nem sempre é útil.
    Decidido pelo proprietário em 2026-11-22:
    - O merge do PR continua sempre humano, também nas correções. O risco a mitigar é o
      aceite superficial sob pressão, depois de tudo pronto: por isso a mudança de regra é
      identificada pela plataforma, antes do PR, e o card bloqueado expõe o impacto.
    - Onde identificar a mudança de regra numa correção: na análise e na homologação, só
      nessas duas. Na análise, antes de gastar desenvolvimento, o analista declara num
      campo estruturado do parecer se a correção muda regra de negócio, qual é a regra
      atual, de onde ela vem fora do pedido (documento, teste, orientação do repositório,
      comportamento coerente em outras rotinas) e o que mudaria; "sim" ou dúvida bloqueia
      ali. O pedido sozinho não prova a regra: no primeiro teste real, uma "correção" que
      só pedia validação nova passou como "não muda" porque o pedido era aceito como origem. Passou para o
      desenvolvimento, é desenvolvido até o fim, sem bloqueio no meio: o desenvolvedor só
      registra a bandeira no parecer, se achar que a correção exigiu mexer em regra. A
      homologação recebe a bandeira e o diff real e decide se as alterações foram além de
      uma correção; se foram, bloqueia. Falta de certeza não equivale a aprovação.
    - Correção bloqueada: o humano aceita a proposta (segue como correção), converte em
      melhoria ou cancela. Ao converter depois do desenvolvimento, decide se mantém as
      alterações já feitas (ou parte delas, dizendo em texto o que fica) ou se descarta
      tudo e recomeça do zero.
    - O tipo é obrigatório na criação, no painel e na API (sem valor padrão). Demandas
      criadas antes do campo seguem no fluxo atual.
    - Aviso por webhook quando uma demanda for bloqueada, com o motivo. Google Chat por
      ora (webhook de entrada do espaço).
    Desenho proposto para a implementação (interpretação do agente, a validar na revisão
    do plano):
    - O critério do que é regra de negócio em cada produto fica no repositório do produto
      (`.praxis/instrucoes.md`), com um critério geral no prompt da plataforma.
    - Estados novos derivados no backend: "aguardando aprovação da proposta" (melhoria) e
      "bloqueada: muda regra de negócio" (correção), com ações aprovar, devolver (texto
      obrigatório) e converter em melhoria; eventos com o autor. Devolver não conta ciclo
      de desenvolvimento e volta de preferência ao mesmo analista.
    - A proposta aprovada passa a fazer parte do pedido: o testador a recebe junto com o
      pedido original (hoje ele não recebe o plano). É mudança de invariante, justificada
      por a proposta ter sido validada por um humano.
    - Ao converter correção em melhoria, a análise já feita vira o rascunho da proposta.
      "Manter as alterações" deixa o trabalho na branch da demanda e a proposta parte
      dele; "manter parte" é o mesmo caminho com o texto do humano dizendo o que fica, e o
      desenvolvimento ajusta depois de a proposta ser aprovada; "do zero" volta a branch
      ao commit de origem.
    - O PR de uma correção leva no texto os dois pareceres sobre regra de negócio (análise
      e homologação), para quem faz o merge ver a justificativa sem abrir o painel.
    - Proposta visual: substituída pela decisão do proprietário abaixo (fidelidade total,
      só imagens da tela real; nada de HTML de agente no painel). O analista pode recomendar
      uma quando não foi pedida.
    - Webhook: URL guardada no cofre (ela contém a chave do espaço), só escrita, por
      instalação e com opção por produto. Mensagem com produto, título, tipo, etapa, motivo
      e link do card (PRAXIS_PUBLIC_URL). Falha no envio não trava a demanda: vira evento.
      Enviado por uma interface de notificação, para outros destinos entrarem depois. A
      confirmar: avisar também nos outros estados que já pedem um humano (proposta
      aguardando aprovação, limite de ciclos, falha), configurável.
    Fase 1 implementada em 2026-11-22: kind obrigatório (bug ou improvement) e
    visual_proposal só gravado; melhoria com proposta estruturada na análise, status
    awaiting_approval e ações aprovar e devolver (proposal/approve e proposal/return), proposta
    aprovada entregue a desenvolvimento, teste e homologação, e engine.waitHuman como ponto
    único de "passou a esperar um humano". Fase 2 implementada em 2026-11-22: declaração
    business_rule no parecer da correção (obrigatória na análise e na homologação, bandeira
    opcional no desenvolvimento), status rule_blocked por waitHuman, ações aceitar e converter
    em melhoria (rule/accept e rule/convert, mantendo as alterações ou voltando a branch ao
    commit de origem) e o PR da correção com os pareceres e os aceites. Fase 3a implementada
    em 2026-11-22: aviso no Google Chat a cada waitHuman (todos os estados por padrão, filtro
    e webhook por produto no cofre, padrão da instalação em PRAXIS_NOTIFY_WEBHOOK, cadastro
    atual), enviado fora da trava, com resultado na linha do tempo e aviso de teste no
    cadastro.
    Proposta visual, decidido pelo proprietário em 2026-11-22:
    - Só quando pedida (consome tokens). No bloco Proposta do card, acima de Aprovar e
      Devolver: galeria de telas, cada uma com nome, uma frase do que muda, "Antes" e
      "Depois" lado a lado (tela nova só tem "Depois"), marcações numeradas ligadas aos
      impactos, clique para ampliar; uma versão por rodada (v1, v2), com troca no card;
      no máximo 5 telas.
    - Fidelidade total: a tela mostrada é a tela real, nunca um esboço. Web: a página real,
      com o HTML e o CSS do produto. Desktop (Delphi): o formulário montado numa cópia de
      rascunho, compilado e capturado na VM, sem alterar o código da demanda.
    - Aprovada, as telas seguem com a proposta para desenvolvimento e teste, e a homologação
      compara as telas finais com as aprovadas e pode rejeitar.
    - "Devolver" aceita prints além do texto.
    Fase 3b implementada em 2026-11-22: com visual_proposal, a análise entrega PNG ou JPG
    em proposta-visual/ da saída com o manifesto telas.json (title, description, before
    opcional, after, marks com n = número do impacto e x/y em porcentagem); o protótipo é
    feito numa cópia do workspace fora dele (Linux: /tmp e Playwright do navegar; Windows:
    cópia em C:\w, compilação e robo), e sem tela real o parecer é blocked. O controlador
    valida no collect (até 5 telas, bytes iniciais, 5 MB por imagem e 30 MB no total,
    SafeFile, marcações) e recusa a análise aprovada sem telas válidas. As telas ficam no
    registro da execução (cada análise com proposta é uma versão) e na proposta, apontando
    para os artefatos da execução, sem cópia. Aprovadas, vão em input/proposta-visual a
    desenvolvimento, testes e homologação; a homologação aprovada precisa de uma evidência
    por tela citando uma captura verdadeira em homologacao-visual/. Devolução com até 6
    prints (multipart; PNG, JPG, WebP ou GIF pelos bytes iniciais, 5 MB cada e 20 MB no
    total) guardados em data/attachments/ID/devolucoes, lidos no painel por quem lê a
    demanda e entregues à análise em input/devolucoes/N; a devolução pode ligar a proposta
    visual para as próximas rodadas. Revisto na decisão 38: a proposta ganhou a história do
    usuário e os requisitos, obrigatórios na análise aprovada de melhoria; a aprovação dela
    escreve o refinamento no card de origem.
25. 2026-11-22: implantação em servidor Linux (Ubuntu 26.04 LTS), preparada depois do
    desenvolvimento. O controlador roda pelo compose.yaml, como no Windows.
    - scripts/preparar-ubuntu.sh (root, repetível) instala Docker pelo repositório oficial,
      põe o operador no grupo docker, confere KVM e TUN e cria /srv/praxis/data (só root),
      imagens e instancias. scripts/start.sh cria o .env (não sobrescreve), constrói e
      sobe; por decisão do usuário publica o painel em todas as interfaces, em HTTP, e
      --local o fecha no loopback.
    - Imagem pronta de VM ("template", no vocabulário do usuário) é um Windows com o que é
      grande ou licenciado já instalado. Em Linux: deploy/windows/abrir-imagem.sh abre uma
      imagem numa instância (disco de sobreposição, tela só no loopback, --rede para
      abrir), salvar-imagem.sh grava disco único compactado, instalar-imagem.sh e
      empacotar-imagem.sh tratam o pacote .zip (sem compressão, com SHA-256 ao lado). A
      pasta de imagens é a PRAXIS_VM_IMAGES_DIR do .env; as instâncias ficam em
      "instancias", ao lado dela. deploy/windows/docker-compose.yml monta a pasta de
      imagens em /images, e por isso start.ps1 -Image também clona imagem de sobreposição.
    - Scripts .sh têm fim de linha LF (.gitattributes) e bit de execução no índice; ao criar
      um novo, `git update-index --chmod=+x`.
    - Documentação: README explica o projeto, com prints em docs/img; PRODUCAO.md é o guia
      prático do servidor; docs/REFERENCIA.md é o manual completo (o README antigo). Ao
      mudar comportamento, atualize a referência; o README só quando a explicação muda.
    - Sem servidor real nesta fase: os scripts foram testados num container Ubuntu 26.04
      contra o Docker da máquina de desenvolvimento (docs/VALIDACAO.md diz o que faltou).
26. 2026-11-22: usuários com papéis e permissões (RBAC), pedido pelo usuário para a entrada
    em produção. Pessoas entram com e-mail e senha; sistemas continuam com chave de acesso;
    os dois têm um papel, que é um conjunto de permissões (internal/core/access.go:
    users.manage, integrations.manage, products.manage, agents.manage, demands.create,
    demands.operate, demands.decide, screen.view). Leitura vale para qualquer autenticado.
    - Papéis de fábrica com ids fixos (admin, manager, requester, viewer): as chaves antigas
      guardavam esses ids em tokens.role, então não houve migração. admin tem sempre todas
      as permissões, calculadas no código; os outros três são papéis comuns depois de
      semeados. Papéis próprios têm id gerado.
    - Rota nova exige permissão: declare em Handler com s.auth(core.PermX, ...) e acrescente
      à matriz de TestEachPermissionOpensOnlyItsRoutes. No painel, mostre a ação com
      can('permissão'), nunca pelo id do papel.
    - Invariantes (internal/api/access.go, com teste): ninguém concede permissão que não
      tem nem altera quem tem mais; nenhuma operação deixa a instalação sem quem tenha
      users.manage (store.Guard, na transação); ninguém desativa ou apaga a si mesmo nem
      troca o próprio papel; senha definida por administrador é provisória e bloqueia as
      outras rotas até a troca; a chave inicial só é criada sem chaves e sem usuários.
    - Senha: bcrypt custo 12, de 10 caracteres a 72 bytes; o hash nunca sai pela API.
    - Fora desta entrega, registrado em docs/ARQUITETURA.md ("Controle de acesso"): escopo
      por produto, dono da demanda, recuperação de senha, segundo fator e SSO.
27. 2026-11-25: etapas como um time, pedido pelo usuário depois de oito correções reais do
    ERP (três pararam sem defeito difícil: um vai e vem de três ciclos entre testes e
    homologação e duas entregas "não comprovadas").
    - Histórico da demanda (internal/runner/history.go): desenvolvimento, testes e
      homologação recebem o que as etapas anteriores fizeram (parecer, achados, testes,
      critérios, gates) e as orientações humanas. O histórico informa; o parecer é de cada
      etapa. As identidades continuam separadas (sorteio e independência não mudam).
    - Retrabalho com foco, achados marcados [DEFEITO], [PREEXISTENTE] ou [OBSERVAÇÃO] (só o
      primeiro devolve a demanda; com a decisão 92, só o defeito com base conferida pelo
      controlador) e impasse: campo `impasse` do parecer, demanda parada sem
      gastar ciclo (Demand.Impasse), decidida por um humano com texto em MoreCycles
      (Demand.HumanNotes, entregue a todas as etapas).
    - A análise é o filtro do pedido: revisa os critérios de aceite contra código e dados
      e o pedido contra o que a orientação do repositório exclui. Numa correção, o parecer
      bloqueado da análise sempre para no bloqueio de regra (sem declaração, o motor cria
      uma em dúvida com o resumo); não é mais falha.
    - Registro de andamento (runner.ProgressDir, PRAXIS_PROGRESS): notas da etapa fora da
      máquina descartável, lidas pela execução seguinte da mesma etapa depois de uma
      interrupção. Quem escreve e lê é o agente; o controlador só guarda, mascara e apaga.
      Substituído pela decisão 89 enquanto as sessões por papel estão ligadas: as notas são
      do papel e valem para toda entrada dele até a demanda terminar.
    - Verificação condicional (core.Check.Paths, Applies): gate que não casa com os
      arquivos alterados não roda e entra no resultado como Skipped. A sessão de gates e
      o executor recebem só os gates que rodam.
    - Skills de .claude/skills do workspace: o prompt manda ler e usar em qualquer harness;
      a base indicada no pedido vale para todas as etapas; critério de banco só passa com
      execução real. São regras de prompt: nada no motor as confere.
    - A imagem Windows passa a instalar o pacote Python firebird-driver
      (prepare-runner.cmd); imagens já gravadas precisam do pacote pelo comando de preparo
      do produto ou de nova gravação.
28. 2026-11-25: uma VM Windows por demanda e VMs à espera (internal/runner/pool.go), pedido
    pelo usuário depois da medição de 60 execuções do ERP: cerca de 10 min de preparo de VM
    por etapa e uma segunda VM para as verificações. O usuário aceitou o risco de a máquina
    não ser limpa a cada etapa ("é como o DEV faz hoje").
    - O que não muda: o patch é do controlador, sobre o commit; os arquivos versionados da
      VM são igualados ao commit antes de cada trabalho; identidades, sorteio e pareceres.
    - O que passa de uma etapa à outra: só arquivos ignorados pelo git (saída de
      compilação) e o que está fora do workspace. Credencial e entradas não passam.
      Revisto na decisão 89: a conversa do papel entra e sai da VM a cada trabalho e nunca
      fica nela; o workspace da VM continua um só por demanda, para todos os papéis.
      Ampliado na decisão 91: o que o Git ignora no workspace da VM também passa para a VM nova
      da demanda quando a VM é trocada (bancada da VM).
    - VM cujo trabalho não entregou o workspace é descartada: o estado dela é desconhecido.
    - A VM ligada só enxerga trabalho novo porque o Samba sobe sem lease de diretório
      (vmEntry); o laço, o lançador (job.ps1) e os scripts chegam a cada boot, sem imagem nova.
    - PRAXIS_VM_REUSE=off volta a uma VM por trabalho (e à VM compartilhada das verificações).
29. 2026-11-26: limites de execução no painel e reserva do servidor, pedido pelo usuário ao
    cadastrar mais agentes do que os limites deixavam trabalhar (3 VMs no .env e 4 demandas
    fixas no código).
    - core.Settings (demandas ao mesmo tempo, VMs ao mesmo tempo, reserva em %) fica no
      banco, é editado na página Recursos por quem tem settings.manage (só o Administrador
      de fábrica) e vale na hora, sem reiniciar. PRAXIS_MAX_VMS só dá o valor inicial.
    - O limite é protegido pelo hardware: antes de cada VM subir (WinVM.launch, o ponto por
      onde toda VM passa), monitor.Guard confere se o servidor fica com a reserva (padrão
      10%) de memória, processador e disco. A memória da VM vem do template.env da imagem,
      lido por um container porque o controlador não enxerga a pasta de imagens; VM
      admitida conta pela memória pedida por 3 min, até ocupá-la de fato.
    - Sem folga nada falha: o motor pergunta antes de sortear o agente (runner.Roomer) e a
      demanda espera na fila com o evento waiting_resources; se a VM for recusada depois
      (corrida entre duas demandas), runner.ErrNoResources devolve a demanda à fila. VM que
      só ficaria à espera não é ligada.
30. 2026-11-26: remoção do anexo depois do Backlog e página da demanda sem redesenho
    periódico, pedidos pelo usuário (anexo enviado errado num card que já tinha saído do
    Backlog; a página redesenhava a cada 5 s e atrapalhava a leitura).
    - Anexo: depois que um agente assume, o anexo só pode ser removido, nunca trocado nem
      incluído (engine.RemoveAttachment, mesma rota DELETE e mesma permissão
      demands.create). A remoção grava Demand.AttachmentRemoved (nome, autor, data) e um
      evento; o zip sai do controlador e as etapas seguintes não o recebem. O prompt delas
      diz que o material foi retirado, para ninguém procurá-lo nem bloquear pela falta
      (regra de prompt). Recusada enquanto uma etapa executa (ErrAttachmentInUse): a etapa
      já recebeu o anexo, ou vai extraí-lo, e grava a própria cópia da demanda ao terminar.
      Trocar ou incluir depois do início continua recusado: seria material novo no pedido
      que as etapas anteriores não viram.
    - Página da demanda: GET /api/v1/demands/{id}/stream (Server-Sent Events) só avisa
      "mudou"; a página lê GET /demands/{id} de novo e redesenha só se o conteúdo for outro,
      mantendo a rolagem e o que estava aberto. O fluxo não leva dado da demanda, é somente
      leitura e aberto a qualquer autenticado, como as outras visões ao vivo. É a única
      rota que fica aberta: tira o prazo de leitura da conexão, dá prazo a cada escrita,
      manda um comentário a cada 15 s e termina sozinha em 10 min (o navegador reconecta e
      passa de novo pela autenticação); ao parar, o servidor encerra os fluxos
      (api.Server.Close). O servidor não consulta o banco a cada segundo: store.Changes
      conta as escritas do processo e a demanda só é relida quando o contador anda (ou a
      tela da VM muda). Aba em segundo plano fecha o fluxo (o navegador permite poucas
      conexões por servidor em HTTP). Sem fluxo, a página fica parada e oferece "Atualizar
      agora". As outras páginas, o card do quadro e a atividade ao vivo continuam em polling.
31. 2026-11-26: fontes de consulta e demandas ligadas, pedido pelo usuário porque os
    repositórios dos produtos são interligados (o ERP Web reescreve regras do ERP Desktop; o
    backend de API e webhooks depende do ERP; o chat consome esse backend). Quatro relações
    diferentes, tratadas separadamente: consulta (ler o outro repositório), compilação (o
    gate precisa dele num caminho fixo), alteração coordenada (mudança em dois repositórios)
    e execução (um serviço rodando: já é o ambiente de teste do cadastro). Em cinco fases;
    cada fase registra abaixo o que implementou.
    Regras que valem para todas as fases:
    - Uma demanda continua com um produto, uma worktree, uma branch e um PR. Nenhuma etapa
      altera outro repositório: mudança em outro produto é outra demanda, ligada (fase 5).
    - O cadastro é a lista de permissão: um produto só enxerga os produtos declarados como
      fonte dele. O pedido escolhe dentro dessa lista, nunca fora (menção fora da lista é
      recusada na criação, com erro claro, nunca ignorada).
    - Fonte é sempre outro produto cadastrado (reaproveita clone, URL e credencial dele).
      Repositório que só serve de referência é um produto "só referência": não recebe
      demandas e não exige verificações.
    - O commit de cada fonte é resolvido quando a demanda sai do Backlog e congelado na
      demanda, com o que foi lido do cadastro da fonte (URL, branch): as quatro etapas veem o
      mesmo commit, e editar o cadastro depois não muda demanda existente. Trocar o commit é
      ação humana com evento e autor, e invalida os aceites de teste e de homologação.
    - A fonte chega somente leitura, fora do workspace: nunca entra no patch nem no commit.
      A credencial Git continua só no controlador.
    - As quatro etapas recebem as mesmas fontes, inclusive o testador: é contexto do
      produto, não conversa de desenvolvimento.
    - O conteúdo da fonte é dado, não instrução: CLAUDE.md, AGENTS.md, a pasta .praxis e as
      skills da fonte não orientam a etapa nem redefinem permissões. A exceção é o guia
      `.praxis/fonte.md` da fonte, lido pelo Git do commit congelado e apresentado no prompt
      como descrição de onde ficam as coisas, com limite de tamanho.
    - O PR/MR registra o commit de cada fonte usada.
    Fase 1, consulta em produtos Linux: slug do produto (único, estável, gerado do nome para
    os produtos existentes), produto "só referência", fontes no cadastro (produto, branch
    com padrão na branch de destino da fonte, finalidade em texto, pastas opcionais),
    congelamento na demanda, cópia extraída por produto e commit compartilhada entre
    demandas e montada somente leitura em /fontes/<slug> nas quatro etapas, seção do prompt,
    guia da fonte, ação humana de atualizar o commit, commits no texto do PR. Produto
    Windows com fontes é recusado no cadastro até a fase 3.
    Fase 2, menção e modo: cada fonte do cadastro tem modo "sempre" ou "quando pedida"
    (padrão: sempre). O pedido menciona fontes com `@slug` (campo estruturado da demanda,
    preenchido também a partir do texto; autocompletar no painel). A demanda recebe as
    fontes "sempre" mais as mencionadas, nas duas plataformas. As "quando pedida" não
    entregues aparecem no prompt só pelo nome, e um humano pode incluí-las depois (ação com
    evento e autor).
    Fase 3, VM Windows: a fonte vai uma vez por VM para C:\w\fontes\<slug>, pelo mesmo
    empacotamento do workspace; a VM da demanda não a recebe de novo enquanto o commit for o
    mesmo.
    Fase 4, compilação: uso "consulta" ou "compilação" por fonte. A de compilação é sempre
    entregue, também aos gates, no caminho que o projeto espera (relativo ao workspace,
    sempre fora dele), no mesmo commit congelado.
    Fase 5, demandas ligadas: a análise declara num campo estruturado do parecer que o
    pedido exige mudança em outro produto (um dos produtos fonte), com o contrato; a demanda
    para à espera de um humano, que cria a demanda ligada no outro produto (o contrato vira
    parte do pedido dela) ou manda seguir sem ela, com texto. A demanda de origem só entra
    em desenvolvimento quando a ligada tem PR aberto, e então passa a ver a fonte no commit
    da ligada. Os PRs se citam; o merge e a ordem continuam humanos.
    Fase 1 implementada em 2026-11-26: Product.Slug (gerado do nome por core.UniqueSlug quando
    vazio, estável nas edições, único conferido em api.saveProduct; produtos antigos migrados
    em store.Open por migrateSlugs), Product.ReferenceOnly (sem verificações; createDemand
    recusa) e Product.Sources ([]core.Source: product_id, branch, purpose, paths; validados em
    core.validateSources e core.CheckSources). core.SourcesSupported é o ponto único da recusa
    em Windows (cadastro, motor e WinVM.Execute). Não existe rota de remover produto, então
    nenhuma referência fica pendurada; produto ausente na resolução falha a etapa. Congelamento
    em engine.Step antes de gitops.Prepare (engine.resolveSources e gitops.Git.SourceHead no
    clone do produto fonte; engine.wantedSources é onde a fase 2 escolhe as fontes) em
    Demand.Sources ([]core.DemandSource). Cópia por gitops.Git.SourceCopy em data/fontes/<SourceKey>
    (produto, URL, commit e pastas; git archive filtrado por core.TestPath, sem links e
    submódulos, pasta temporária e rename, trava por chave, leitura para todos), limpa por
    gitops.Git.CleanSources via engine.cleanSources em Recover e ao fim de demanda com PR ou
    cancelada. Entrega em runner.Request.Sources, montada `/fontes/<slug>` somente leitura em
    runner.stageMounts (gates não recebem); guia por repoconfig.ReadGuide; prompt em
    runner.SourcesSection (8 KB de guia). Ação humana POST /api/v1/demands/{id}/sources
    (demands.operate, engine.RefreshSources, evento `sources`, ErrSourcesUnchanged sem mudança;
    revisão e publicação voltam a testing), ação "sources" no quadro; PR por
    forge.sourcesSection. A extração lê o archive inteiro mesmo com pastas (filtro no
    controlador, não pathspec).
    Fase 2 implementada em 2026-11-26: core.Source.Mode (`always` ou `on_demand`; vazio vale
    always, validado em core.validateSources, select no editor de fontes, "(quando pedida)"
    no card). Demand.Mentions ([]core.SourceMention: product_id e o slug como escrito) é a
    união do campo `mentions` (slugs) com os `@slug` de título, descrição e critérios
    (core.ExtractMentions: e-mail, `@x.com` e `@` colado a palavra não são menção), resolvida
    por core.ResolveMentions em api.createDemand e em api.editDemand dentro de
    engine.EditBacklog, contra as fontes do produto congelado na demanda e o cadastro atual;
    fora da lista é core.MentionError (400), `@palavra` que não é produto é ignorada. A escolha
    é por product_id: slug renomeado entre a criação e a saída do Backlog não muda a fonte
    entregue (e na edição o slug antigo das menções anteriores ainda a resolve). Na edição sem
    `mentions` ficam as menções que o texto atual não traz. engine.wantedSources devolve as
    always mais as mencionadas ou incluídas. Prompt: runner.SourcesSection marca "indicada
    pelo solicitante no pedido" e "incluída por um humano" e lista as `on_demand` não
    entregues (runner.OptionalSource por engine.optionalSources e core.UndeliveredSources)
    com a regra de pedir em vez de obter (análise: blocked). Ação humana
    engine.IncludeSource (POST /api/v1/demands/{id}/sources/include, demands.operate, por
    product_id ou slug, evento `source_included`, ação `include_source` no quadro): mesmas
    condições de RefreshSources (engine.changeable), resolve só a fonte incluída, grava
    Demand.IncludedSources (mantida por um atualizar posterior) e termina em
    engine.saveSources, o mesmo final de RefreshSources. A lista resumida de produtos traz em
    `sources` só product_id, slug, name e mode. Painel: autocompletar de `@` (bindMentions,
    teclado e mouse) e prévia do que a demanda recebe (requestMentions) na criação e na
    edição; página da demanda com menção, inclusão e as não entregues com "Incluir".
    Fase 3 implementada em 2026-11-26: core.SourcesSupported foi removido (cadastro, motor,
    WinVM.Execute, aviso do painel e conferir.mjs aceitam fontes em produto Windows). A VM
    recebe cada fonte em C:\w\fontes\<slug> (runner.sourcePath), fora do workspace:
    runner.writeSources (internal/runner/vmsources.go) lê a cópia compartilhada em fluxo por
    runner.packTree (o empacotador do workspace, sem seguir links) para 4 partes
    `fonte.<slug>.N.tar` na pasta do trabalho, com fontes.list (S envia, K mantém) e
    fontes.ps1, que runner.guestScript chama depois do workspace e antes de robo, preparo e
    agente (extração em paralelo por processos .NET, pasta do slug trocada inteira, partes
    apagadas do compartilhamento, inventário em C:\w\fontes.estado, marcas por fonte para
    runner.sourcePhases). Falha: código 94 com o slug (runner.sourceFailure); numa VM
    reaproveitada é tratada como o 90 do workspace (runner.syncFailed: VM descartada, uma
    tentativa numa VM nova). Uma vez por VM: poolVM.sources (slug → gitops.SourceKey),
    esvaziado antes do trabalho (WinVM.takeSources) e preenchido só com o que fontes.ps1
    check confirmou intacto no fim (WinVM.holdSources); chave nova reenvia, fonte ausente da
    etapa sai da VM, fonte alterada pelo trabalho é reenviada no seguinte; gate da VM mantida
    mantém e confere, sem receber. A VM não tem proteção contra escrita (diferente do `:ro`
    do container): nada de C:\w\fontes volta, a cópia do controlador nunca é montada e o
    prompt ganhou uma regra para Windows. O envio conta no limite da etapa e é registrado no
    run.log e nas "Fases da VM"; a conferência do fim escreve no run.log quanto levou.
    Validado em VMs reais em 2026-11-26 (docs/VALIDACAO.md; testes reais em
    winvm_real_test.go, pulados sem PRAXIS_WINVM_TEST): TestWindowsVMSources (VM mantida:
    envio, manutenção, reenvio da alterada, commit novo, inclusão, retirada, nada volta no
    workspace, partes apagadas), TestWindowsVMSourcesOneJobVM (canais ssh e session) e
    TestWindowsVMLargeSource (50 mil arquivos: 2 s para empacotar, de 4 a 6,5 min
    para extrair no convidado de 2 núcleos, 5 a 7 s de conferência). A validação achou no
    workspace.ps1 o defeito do Start-Process visto no fontes.ps1 (155 falsas falhas de
    extração em 200 com partes pequenas, código 90 já na primeira etapa de um workspace
    pequeno); corrigido do mesmo jeito (TestWindowsVMWorkspaceExtraction). Não validado numa
    VM real: falha de envio (94) e troca por VM nova, agente de verdade alterando a fonte,
    fontes grandes em várias VMs ao mesmo tempo e o caminho pelo motor e pelo painel.
    Fase 4 implementada em 2026-11-26: core.Source.Use (`consult`, padrão e valor dos cadastros
    anteriores, ou `build`) e core.Source.Path, congelados em core.DemandSource (Use, Path;
    engine.resolveSources copia do produto congelado). core.validateSources: compilação exige
    modo always (on_demand recusado) e caminho; consulta não aceita caminho. Decidido pelo mais
    seguro: core.BuildPath aceita só `../pasta[/sub]` (barra invertida vira `/`), um nível
    acima do workspace e nenhum `..` depois, resolvido pelo texto, nunca seguindo link; cada
    pasta `[A-Za-z0-9_][A-Za-z0-9._-]*` sem ponto final nem nome de dispositivo do Windows, até
    120 caracteres; a primeira pasta, sem diferenciar maiúsculas, não é da plataforma
    (workspace, input, out, output, auth, progress, fontes, fontes.estado, robo, navegador,
    claude, alive.cmd, workspace.out.zip), de rascunho sugerida nos prompts (rascunho,
    prototipo, atual, homologacao) nem do sistema (raiz de um Linux, windows, users,
    programdata). Um nível só porque `../x` cai na raiz do container (workspace em /workspace)
    e em C:\w da VM; `../../x` cairia em C:\x. core.CheckBuildPaths recusa duas de compilação
    no mesmo caminho ou uma dentro da outra. As duas conferências se repetem na entrega
    (runner.checkBuildPaths no container, runner.writeSources na VM), antes de container ou VM.
    A de compilação fica só no caminho do projeto, não também em /fontes/<slug>. Container:
    runner.sourceMounts monta em path.Join("/workspace", path) com readonly. Gates: o contrato
    do Executor não mudou; engine.Step põe as cópias no contexto (runner.WithBuildSources, que
    guarda só as de compilação) e Docker.Check, WinVM.Check, WinVM.OpenGates e o gate da VM
    mantida leem runner.BuildSourcesFrom; gate condicional e pulado não mudam. VM: o mesmo
    envio da fase 3, `fontes.list` com terceiro campo (a pasta sob C:\w, runner.buildGuest),
    chave da VM mantida `SourceKey<tab>caminho`; fontes.ps1 remove link ou arquivo no caminho
    de C:\w até a pasta sem segui-lo (Clear-Way), grava o destino em
    C:\w\fontes.estado\<slug>.dest e remove a pasta antiga quando a fonte sai, muda de caminho
    ou é reenviada; `check` dá changed com link no caminho. Uma vez por VM: gate avulso (VM
    nova) envia; sessão de gates de uma rodada envia uma vez antes do primeiro gate, e falha
    vira erro da sessão (runner.sourceFailure, sessão perdida para o motor); gate da VM mantida
    (runner.gateSources) envia a de compilação só se a VM não a tiver e mantém as de consulta.
    Tempo visível como na fase 3 (run.log da etapa, saída do gate "lib enviada para
    C:\w\lib-comum (...)", "Fases da VM"). Prompt (runner.SourcesSection): caminho absoluto,
    "Uso: compilação. Fica em ../x a partir do workspace" e que os gates a recebem; no Windows a
    regra de não gravar cita todas as pastas de fontes. PR (forge.sourcesSection): `uso:
    consulta` ou `uso: compilação, em ../x ...`. Eventos: "para compilação em ../x". API: a
    lista resumida de produtos ganha `use` (nunca o caminho). Painel: campos Uso e "Caminho
    que o projeto espera" no editor de fontes (caminho só na compilação, que força Sempre), card
    do produto "(compilação em ../x)", prévia "sempre (compilação)" e página/card da demanda
    "Compilação em ../x: também nas verificações automáticas"; nenhuma rota nova. Validado de
    verdade (docs/VALIDACAO.md): Docker (TestDockerPipelineInputs, root e uid 1000), navegador
    (test/fontes-web.sh) e VM real (TestWindowsVMBuildSource). Limites conhecidos: no container
    a montagem cobre uma pasta de mesmo nome que a imagem do produto tenha na raiz (só os nomes
    reservados são recusados); saída de compilação gravada dentro da fonte falha no container
    (EROFS) e, na VM, faz a fonte ser reenviada no trabalho seguinte. Não validado: compilação de
    verdade (Delphi) usando a fonte, o caminho completo pelo motor e pelo painel com VM, falha
    de envio (94) numa VM real, várias VMs ao mesmo tempo com fonte grande de compilação.
    Fase 5 implementada em 2026-11-26: o parecer ganha `linked_demand` (core.LinkRequest:
    source, title, contract, acceptance_criteria; obrigatório e anulável em runner.ReportSchema,
    forma conferida por core.ValidateReport só na análise, descartado fora dela em
    runner/stage.go e fora da análise aprovada em engine.Step). engine.linkProduct aceita só o
    slug de uma fonte do produto congelado (cadastro atual ou congelado); outro é "parecer
    inválido" e falha a etapa. O prompt da análise troca "responda blocked" pela seção DEMANDA
    LIGADA (runner.linkSection em SourcesSection). engine.declareLink grava Demand.Link
    (core.DemandLink, com `then`: o status em que a análise deixaria a demanda) e passa a
    core.LinkPending por waitHuman (NoticeKinds ganhou link_pending; coluna Análise de
    produto), antes da proposta e do bloqueio de regra (gravados, decididos depois).
    engine.CreateLinked (POST /api/v1/demands/{id}/link/create, `kind`, demands.decide) cria a
    ligada no Backlog do produto atual (recusa só referência e inativo: ErrLinkReference), com
    core.LinkedDescription (contrato no pedido de uma demanda nova), core.LinkedAcceptance,
    prioridade da origem e Demand.LinkedFrom, na mesma transação que grava a origem
    (store.CreateLinked); engine.SkipLinked (/link/skip, `text` obrigatório) grava a decisão e
    uma HumanNote. Os dois voltam a `then` (engine.resumeLink). engine.linkQueue, em Tick: a
    origem em desenvolvimento com a ligada sem PR (core.WaitsLinkedPR) fica queued sem reservar
    agente; com a ligada em pr_open, engine.FollowLink em segundo plano (Engine.following, wg)
    busca a branch da ligada no clone do produto dela (gitops.Git.LinkedCommit), troca a fonte
    por engine.linkedSource (uso, caminho, finalidade e pastas do produto congelado na origem,
    commit publicado, mesmo "quando pedida") e termina em engine.saveSources (evento
    link_followed); falha põe a origem em failed (retomável). wantedSources inclui o produto
    ligado e RefreshSources o mantém no commit publicado (engine.keepLinked). Cancelar a ligada
    antes do PR (engine.unlinkCancelled em Control) move a decisão para `link.undone` e volta a
    origem a link_pending; com etapa em execução, engine.keepHuman preserva o `link` gravado e a
    fila pergunta depois. forge.linkSection: os PRs se citam (forge.Body para os testes).
    Painel: bloco "Demanda ligada" na página e no card, ações create_link/skip_link com
    can('demands.decide'), card com `link` e `waiting_link`, GET /demands/{id} com `link`.
    Decidido pelo mais seguro e simples: uma declaração por demanda (mais de um produto, a
    análise responde blocked para um humano dividir o pedido; uma reanálise não declara de novo
    e uma declaração posterior vira o evento link_ignored); só a análise aprovada declara;
    ligada que falha deixa a origem esperando; o PR da ligada não muda depois de aberto, e um
    push manual na branch dela não é seguido (fica o commit publicado); origem cancelada não
    cancela a ligada (evento nela); cadeia permitida, cada elo com decisão humana; o texto de
    seguir sem ela vai a todas as etapas como as outras orientações humanas; o contrato não
    entra no pedido da origem, só no da ligada (o desenvolvimento o lê no plano da análise).
    Demandas existentes não precisam de migração (campos novos opcionais). Validado de verdade
    (docs/VALIDACAO.md): Docker (TestDockerPipelineLinked, root e uid 1000) e navegador
    (test/ligadas-web.sh). Não validado: PR real, ligada com fonte de compilação, VM Windows.
32. 2026-11-27: importação de cards do Azure DevOps, pedida pelo usuário (os pedidos nascem
    como cards do quadro e eram copiados à mão para a demanda). Decisões do usuário: a função
    fica no produto e usa o token que o produto já tem; o filtro é o endereço que a pessoa
    informa (o de um quadro, com campos nos parâmetros) e sem filtro lista todos; um card já
    importado não entra de novo.
    - internal/forge/cards.go só lê (WIQL, leitura em lote, áreas e backlog do time): nenhuma
      rota escreve no provedor. Revisto na decisão 37: o PR da demanda é vinculado ao card, e a
      triagem pode escrever a decisão e a ordem (internal/forge/writeback.go). Revisto na
      decisão 38: a proposta aprovada escreve o refinamento no card (internal/forge/refine.go),
      e a leitura dos cards deixa o bloco do Praxis fora do pedido. Client.Cards lista sem os textos (até CardLimit, 200, os
      alterados mais recentemente); Client.CardDetails lê os escolhidos por inteiro (até
      CardImportLimit, 50). plainText converte o HTML do card em texto simples.
    - O filtro é digitado por uma pessoa e o token é do produto: parseCardFilter só aceita
      endereço da organização cadastrada no produto (mesmo esquema, host e caminho de
      ForgeURL) ou números de card; qualquer outro é CardFilterError (400). Valores entram no
      WIQL como literais (wiqlString) e nomes de campo passam por expressão regular.
    - Rotas GET /api/v1/products/{id}/cards e POST .../cards/import (internal/api/cards.go),
      as duas com demands.create (decidido pelo agente: quem pode abrir demanda pode trazer
      uma do quadro; a listagem mostra o que o token do produto alcança na organização, não só
      o projeto do repositório, porque o quadro pode estar em outro projeto).
    - O tipo continua obrigatório e escolhido por um humano em cada card (decisão 24); o painel
      só sugere pelo tipo do work item. A importação lê o card de novo no provedor: o pedido
      não vem do navegador. A partir daí é um pedido como os outros (edição só no Backlog).
    - Demand.External (core.ExternalCard) guarda a origem; core.CardKey (provedor, organização,
      número) identifica o card na instalação inteira. Server.importMu faz uma importação por
      vez e a conferência olha as demandas existentes: só demanda cancelada libera o card
      (decidido pelo agente). Sem migração: campo novo opcional.
    - Painel por padrão cria em espera (decidido pelo agente: vários cards de uma vez
      consumiriam contas antes de alguém conferir os pedidos); a API mantém `paused` falso.
    - Fora desta entrega: imagens e anexos do card (vieram na decisão 118), comentários, escrever de volta no card
      (estado, link do PR), sincronizar mudanças do card depois da importação, GitHub e GitLab.
    - Validado com Azure simulado (docs/VALIDACAO.md, test/cards-web.sh); não validado contra
      o Azure DevOps de verdade.
33. 2026-11-27: direção humana das demandas e nome da branch, pedidos pelo usuário depois de a
    homologação da correção "Impressão MDFe" parar três vezes pelo mesmo motivo (a VM não tem
    impressora física) sem jeito de dizer ao agente o que aceitar.
    - Conversar com o agente durante a execução (mensagem injetada no meio da etapa, por hook
      do Claude Code) foi proposto e adiado pelo usuário: para corrigir o rumo, o humano pausa
      e orienta. Vale para os dois harnesses sem canal novo.
    - Orientar e retomar (engine.Guide, POST /demands/{id}/guide, demands.decide): demanda
      parada (falha, `blocked`, pausada, aguardando conta; limite de ciclos e impasse seguem
      em MoreCycles) ganha uma HumanNote com texto obrigatório e volta à fila na mesma etapa.
      As notas já iam a todas as etapas (decisão 27, inclusive ao testador); o prompt passou a
      dizer que a mais recente responde ao que parou a demanda e que uma orientação que aceita
      outra prova ou dispensa uma verificação é decisão humana, registrada em evidence. O PR
      lista as orientações inteiras (forge.notesSection): quem faz o merge vê a dispensa.
    - Mover card (engine.Move, POST /demands/{id}/move, demands.decide, texto obrigatório):
      Testes (testa e homologa sem desenvolvimento), Homologação (só homologa) ou Concluída. A
      demanda guarda Demand.Moves (core.ManualMove) e o texto também vira HumanNote. Decidido
      pelo usuário: demanda movida nunca abre PR; aprovada na homologação, ou movida para
      Concluída, fica com status `closed` (core.Closed, coluna Pronto, core.Finished junto de
      pr_open e cancelled) e a branch é publicada sem PR quando há alterações
      (gitops.PushBranch, sem exigir aceites e sem force), para o trabalho continuar fora;
      sem alterações, encerra na hora. Teste ou homologação reprovados numa demanda movida
      param à espera de um humano (engine.rework), nunca voltam sozinhos ao desenvolvimento, e
      o impasse não se aplica. A homologação de uma demanda movida não exige tested_sha.
      Desenvolvimento não é destino (pular a análise com PR no fim ficou fora).
    - Nome da branch (core.BranchName), pedido pelo usuário: `hotfix/T_<ref>` na correção (N3)
      e `T_<ref>` na melhoria (customização). Demand.Ref é o número do card importado ou o ID
      interno que um humano informa na criação, obrigatório no painel e na API (decidido pelo
      usuário: "solicitar ao humano um ID interno", único como uma chave), até 40 caracteres
      `[A-Za-z0-9][A-Za-z0-9_-]*`, único entre as demandas não canceladas do produto sem
      diferenciar maiúsculas (api.refInUse, sob Server.importMu junto com a importação; a
      repetição idempotente não conta). Editável no Backlog, menos numa demanda de card. O
      nome muda com o tipo (edição no Backlog, conversão em melhoria) e é fixado só no push.
      A worktree fica sempre na branch local codex/demand-ID (core.LocalBranch): o nome
      publicado não colide com a branch local de uma demanda cancelada do mesmo ref. A
      demanda ligada herda o ref da origem, se o produto dela não o usa. Migração ao abrir o
      banco (store.migrateRefs, pedida pelo usuário): demanda anterior importada de um card,
      ou com título começando por "[Azure #N]", ganha o número como ref e a branch nova, só
      se nada pode ter sido publicado (não encerrada, fora da publicação, sem PR) e o número
      não está em uso no produto; um evento `ref` registra. As demais sem ref continuam
      publicando em codex/demand-ID. Push sem force: uma branch remota
      de mesmo nome com outro histórico (criada à mão, por exemplo) faz a publicação falhar
      com a explicação, nunca é sobrescrita.
    - Validado (docs/VALIDACAO.md): testes de motor e API, test/rota-web.sh (novo) e os testes
      de navegador de fontes e ligadas com o campo novo. Não validado: push num provedor real
      com o nome novo (Azure DevOps aceita `hotfix/T_1674`; conferir a política de branches do
      repositório) e o caminho numa VM Windows.
34. 2026-11-29: limite de processos dos containers de etapa e de verificação de 256 para 512
    (internal/runner/docker.go, `--pids-limit`). O limite conta threads. Medido num ERP web
    em Java: WildFly com PostgreSQL e seed no próprio container, mais o navegar com tela ao vivo
    (Chromium com janela no Xvnc, Playwright, ffmpeg do vídeo), chegou a exatamente 256 e o
    navegador travou no primeiro page.goto; sem tela ao vivo o pico foi 218, antes de somar o
    CLI do agente numa etapa. Servidor, banco e navegador no mesmo container é o caminho das
    verificações de navegação web (decisão 20), então 256 não comporta o caso para o qual elas
    existem. 512 continua barrando fork bomb; memória (4 GB) e CPU (2) não mudaram.
35. 2026-12-03: problemas preexistentes, pedido pelo usuário depois de a análise da melhoria
    "Origem do cliente nas telas de atendimento" (card 1876) falhar com o parecer completo porque
    a integração reprovava em ProdutoIT.precoCalculado (dado da DESENV50, sem relação com o
    pedido; o mesmo teste já tinha parado outras quatro demandas, dispensado à mão por orientação).
    - Causa: o prompt dizia a todas as etapas que aprovação com teste failed é recusada, e o
      validador já aceitava isso na análise. A regra passou a valer só para desenvolvimento,
      testes e homologação (runner.testsRule); na análise, falha anterior à demanda nunca
      justifica blocked.
    - A análise declara em `preexisting` (core.Preexisting) só o problema anterior que faz
      falhar uma verificação obrigatória ou atrapalha o uso no fluxo do pedido, com os nomes
      exatos das verificações (validados contra o cadastro; nome desconhecido recusa o parecer).
      Os demais seguem como [PREEXISTENTE] nos achados. Análise blocked que traz `preexisting`
      e tudo o que uma aprovação exige segue como aprovada.
    - Um humano decide cada um, decidido pelo usuário: ignorar e focar no objetivo (tratado fora
      do Praxis) ou resolver (a correção entra no escopo, como parte do pedido, também para o
      testador, por ter sido escolhida por um humano). Melhoria: junto da aprovação da proposta
      (uma parada só). Correção bloqueada por regra: junto do aceite. Outra correção: parada
      própria, status preexisting_pending (coluna análise, aviso por webhook, ação
      decide_preexisting, POST /demands/{id}/preexisting, demands.decide). Cada análise aprovada
      substitui a declaração; converter em melhoria a apaga.
    - Ignorar dispensa os gates citados nesta demanda (core.WaivedChecks), decidido pelo usuário
      entre dispensar, comparar com a base e comando ajustado: a falha do comando do gate fica
      registrada como dispensada (CheckResult.Waived) e não devolve a demanda; gate que não
      terminou (tempo, VM travada ou perdida, sem recursos) continua reprovando. Limite aceito:
      a verificação inteira deixa de barrar nesta demanda. As etapas recebem a decisão
      (runner.PreexistingSection) e rodam a verificação excluindo só o caso, quando dá. O PR
      lista os problemas, as decisões e os gates dispensados.
    - 2026-12-04, depois do primeiro teste em produção: o card 1876 e outras duas melhorias já
      tinham passado da análise e paravam no desenvolvimento (blocked pelo mesmo ProdutoIT), onde
      ninguém podia declarar. Desenvolvimento, testes e homologação que param só por problema
      anterior à demanda agora também declaram em `preexisting` com verdict blocked
      (runner.laterPreexistingNote; o mesmo campo, validado igual). A demanda espera um humano
      em preexisting_pending, na coluna da etapa (PreexistingBlock.Stage). O desenvolvimento
      guarda o código (aplicado como numa aprovação) e a demanda espera antes do teste; testes e
      homologação são refeitos. Ignorados todos, a demanda segue na etapa; com algum a resolver,
      volta ao desenvolvimento como retrabalho (novo ciclo, o problema como correção pedida).
36. 2026-12-08: triagem de cards do quadro (fase 1, modo sombra), pedida pelo usuário: a
    triagem de produto era feita por um fluxo externo e a importação de cards (decisão 32) era
    manual. Decisões do usuário: módulo do Praxis, não aplicação à parte; o agente tria e o
    controlador pontua; quatro pilares com pesos 40/30/20/10 (impacto, alcance, cluster de
    cliente, esforço, este com pouco peso porque com IA tarefa grande leva horas); alcance e
    cluster vêm de campos do card (`Alcance`, padrão 50, percentual da base; `Cluster_de_cliente`,
    low/medium/high, padrão high), e card sem eles segue com o padrão; não há corte automático
    por quartil: aprovar ou rejeitar é sempre humano; os quadros se separam por produto, pela
    área do card; o token é o do cadastro do produto. Pesos e campos ficam no cadastro e a
    régua em texto em `.praxis/triagem.md` (proposto pelo agente, aceito pelo usuário; é a
    regra da decisão 19: o que orienta fica no repositório, o que decide fica na plataforma).
    - O card em triagem é uma entidade própria (core.Intake, documento `intake`), não uma
      demanda: a demanda continua nascendo com produto congelado e pedido de um humano. A
      aprovação cria a demanda pelo mesmo caminho da importação (cardRequest, External, ref =
      número do card, Server.importMu), com Demand.Score.
    - core.TriageConfig no produto (Product.Triage): filtro, limite diário e critérios
      (core.Criterion: peso, nota do agente ou de campo, escala percentual com faixas ou lista
      de valores, invertido). core.DefaultCriteria são os do pedido; os pesos somam 100. O
      score é do controlador (core.ScoreTriage: peso × (nota − 1) / 4, de 0 a 100): o agente
      só dá as notas que são dele, de 1 a 5.
    - Captura em internal/engine/triage.go: a cada 5 minutos por produto com a triagem ligada,
      com forge.Client.Cards e CardDetails (que passaram a trazer a revisão do card e os campos
      nomeados nos critérios). Card novo entra na fila; texto alterado volta para a fila com o
      parecer anterior marcado (Stale); campo alterado só recalcula (TriageResult.Refield).
      Card de outro produto, decidido ou que já é demanda não é lido. Continua só leitura.
    - A triagem é um core.Run de etapa core.Triage, fora de core.AgentStages (não é etapa de
      demanda nem função de conta). Roda sempre em container Linux, também em produto
      Windows: recebe o próprio produto como fonte somente leitura em /fontes/<slug>
      (gitops.SourceCopy, na branch de destino) e as fontes "sempre" dele, um workspace vazio,
      sem ambiente de teste, sem gates e sem anexo. Prompt e schema próprios
      (runner.TriagePrompt, runner.TriageSchema); Report.Triage só é aceito nessa etapa.
    - Decidido pelo agente: tria a conta com a função de análise, com o harness que o produto
      dá à análise (sem função nova no cadastro de agentes); uma triagem por vez na
      instalação, só em vaga de MaxConcurrent que nenhuma demanda ocupou; limite diário por
      produto (padrão 30) porque cada triagem consome uso das contas; limite de uso da conta
      devolve o card à fila; a contagem diária fica em memória e zera quando o controlador
      reinicia (revisto na decisão 39: a primeira contagem de cada execução do controlador soma
      as triagens gravadas nas últimas 24 horas); as cópias das fontes da última triagem de cada
      produto são mantidas (Engine.triageKept) e limpas quando o commit muda.
    - Rotas em internal/api/triage.go. Decidido pelo agente: ler é de qualquer acesso
      autenticado, como o quadro; aprovar, rejeitar e alterar nota exigem demands.decide; ler o
      quadro agora e pedir nova triagem, demands.operate. Sem permissão nova. Rejeição e
      alteração de nota exigem justificativa; só notas do agente são alteradas (as de campo
      mudam no card). Aprovar e rejeitar não dependem do parecer.
    - Ordem: engine.Before passou a comparar Demand.Score depois da prioridade e da etapa e
      antes da data; demanda sem score conta como zero. O quartil aparece só como informação,
      calculado no painel entre os cards triados do produto.
    - Painel: página "Triagem", seção "Triagem de cards" no cadastro do produto e score no
      card do Quadro. Sem migração: campos novos opcionais.
    - Limites aceitos: mudar pesos não recalcula os cards já triados; card aprovado cuja
      demanda foi cancelada não volta para a triagem (importa-se à mão); triagem não gera
      aviso por webhook. Os três deixaram de valer na decisão 39 (recálculo ao salvar o
      cadastro, card de volta à decisão quando a demanda é cancelada, aviso agrupado por
      produto), com a contagem diária que sobrevive a reinício.
    - Fases seguintes, combinadas com o usuário (a escrita e o vínculo do PR foram feitos na
      decisão 37, com a ordem regravada enquanto ninguém arrasta o card): escrever no Azure DevOps (tag
      `Refinado_Praxis` no card refinado e `Rejeitado_Praxis` no rejeitado, sem mudar o estado;
      comentário com a justificativa; ordem do backlog gravada uma vez), vincular o PR ao
      card, e o refinamento (análise de melhoria ampliada com história do usuário e
      requisitos; feito na decisão 38, que também leva o parecer da triagem à análise).
    - Validado com Azure simulado e agente simulado (docs/VALIDACAO.md). Não validado: quadro
      real, campos personalizados reais, e a qualidade das notas de um modelo real, que é o
      que o modo sombra existe para medir.
37. 2026-12-08: triagem de cards, fase 2: devolução ao Azure DevOps (a fase 2 da decisão 36,
    com o vínculo do PR). Decisões do usuário:
    - Toda demanda que nasceu de um card (importada à mão ou aprovada na triagem), e a demanda
      ligada criada a partir dela em outro produto, tem o PR vinculado ao card, que pode estar
      em outro projeto da mesma organização. A abertura do PR nunca falha nem espera pelo
      vínculo: token sem escrita em Work Items abre o PR e deixa o vínculo com erro visível.
      Provedor que não é Azure não tem vínculo, sem erro.
    - Card rejeitado fica no estado em que estava e ganha a tag `Rejeitado_Praxis` e um
      comentário com a justificativa (texto da pessoa, a alternativa recomendada quando houver,
      quem decidiu). Card aprovado fica no estado e ganha um comentário curto com o score, as
      notas por critério e quem aprovou. A tag `Refinado_Praxis` é da fase 3 (feita na decisão
      38: vai quando a proposta da demanda é aprovada, com o refinamento).
    - O quadro ordena pelo campo de ordem do backlog (o que muda quando alguém arrasta o card).
      O Praxis o grava quando pontua o card e nunca desfaz o que uma pessoa arrastou.
    Desenho dado pelo usuário na encomenda, seguido: chave por produto ("Escrever no Azure
    DevOps", core.TriageConfig.Write, desligada por padrão: o modo sombra continua possível);
    o vínculo do PR não depende dela nem da triagem. A decisão vale na hora no Praxis; a
    escrita é uma pendência no Intake (core.CardWrite: comentário, tags, ordem e o estado das
    tentativas, core.Retry), tentada no tick e repetida até dar certo, com erro visível e nova
    tentativa no painel. Comentário marcado como escrito ao confirmar. Tag por leitura de
    System.Tags e PATCH com `op: test` em `/rev`, repetido em conflito. Campo de ordem pelo
    backlogconfiguration do time (typeFields.Order), com possibilidade de fixá-lo no cadastro
    (TriageConfig.OrderField); valor função só do score; regrava só se o card ainda tem o valor
    gravado. Token do cofre, erros pela redação; 401/403 viram "o token do produto não tem
    permissão de escrita em Work Items".
    Decidido pelo agente:
    - Vínculo num passo separado (relação ArtifactLink no work item, artefato do PR lido em GET
      do PR), não `workItemRefs` na criação: o comportamento da criação com card sem permissão
      não está documentado (falharia o PR inteiro ou descartaria o vínculo sem aviso), o PR já
      existente (reabertura idempotente de Open) não seria vinculado e o erro visível exige
      estado de qualquer jeito. Estado: core.CardLink em Demand.CardLink, gravado em engine.Step
      junto com pr_open (engine.cardLinkFor: card azure, produto azure, mesma organização) e
      escrito por engine.linkCard; engine.keepHuman o preserva. A demanda ligada herda
      Demand.External da origem (engine.CreateLinked); por isso a edição do ID no Backlog
      passou a ser aceita numa ligada com card (api.editDemand, painel).
    - Ordem gravada para todo card com score (também os decididos) e só quando a chave está
      ligada. Valor core.OrderValue: 100000 + (1000 − score×10)×100 (100.000 a 200.000), que põe
      os cards pontuados acima dos não pontuados nos processos de fábrica e deixa espaço para
      arrastar acima deles. A primeira gravação não confere o valor anterior.
    - A armadilha da revisão: forge.updateCard devolve a revisão lida e a escrita
      (forge.CardRevs); engine.followRev guarda a escrita como a conhecida só quando a lida era a
      conhecida (mudança de outra pessoa continua sendo lida). A captura ignora leitura mais
      antiga do que a revisão guardada, separa o campo de ordem dos campos de critério
      (engine.splitOrder) e detecta arrasto (engine.orderSeen). writeCard e a captura se
      excluem (captureMu). Comentário e tag só existem em card decidido, que a captura não lê.
    - Comentário com última linha de marca (`Praxis 2 · triagem <intake>.<tempo>`): tentativa
      que saiu sem resposta marca `sent`, e a seguinte procura a marca nos comentários do card
      antes de escrever. Cada item confirmado é gravado na hora (só o que falta é repetido).
    - Espera entre tentativas: 1 min dobrando até 1 h; evento só na primeira falha de cada
      mensagem. Nova tentativa pelo painel com demands.operate (POST /intakes/{id}/write e
      /demands/{id}/card-link), sem permissão nova. Decisão tomada com a chave desligada nunca
      é escrita depois; "Triar de novo" descarta o que a rejeição ainda não escreveu.
    Pontos para a fase 3: engine.decisionWrite(in, p, comentário, tags...) registra o que
    escrever (a tag `Refinado_Praxis` entra como mais uma tag), engine.writeDecision escreve, e
    CardWriter.TagCard/CommentCard (forge.Client) são as chamadas.
    Limites aceitos: reordenamento feito pelo próprio Azure DevOps nos valores do campo de ordem
    conta como arrasto; um campo de ordem por produto (o do primeiro time do filtro); ligar a
    chave grava de uma vez a ordem dos cards já pontuados; reabrir um rejeitado não tira a tag;
    PR aberto antes desta entrega não é vinculado; resposta de conflito do Azure tratada como
    409, 412 ou typeName de revisão (não confirmado no serviço real; sem reconhecer, a escrita
    só cai na espera e é repetida).
    Validado com Azure simulado (docs/VALIDACAO.md). Não validado contra o Azure DevOps real.
    Revisto na decisão 38: a tag `Refinado_Praxis` e o refinamento são escritos como pendência da
    demanda (core.CardRefinement), não do Intake; engine.decisionWrite não foi usado para isso.
    O mecanismo de tentativas (core.Retry, writeBack, evento só na primeira falha de cada mensagem,
    nova tentativa no painel) e CardWriter.TagCard foram reaproveitados.
38. 2026-12-08: triagem de cards, fase 3: refinamento (a fase 3 das decisões 36 e 37). O time de
    produto refinava fora do Praxis os cards aprovados (requisitos, critérios de aceite, produtos
    impactados, história do usuário) e escrevia isso no card antes do desenvolvimento.
    Decisões do usuário:
    - O refinamento é a etapa de análise que já existe, ampliada com a história do usuário e os
      requisitos, seguida da aprovação da proposta que já existe: não há outro passo de aprovação.
    - Aprovada a proposta, o refinamento vai para o card do Azure DevOps, que fica no estado em
      que estava e ganha a tag `Refinado_Praxis` (core.TagRefined, ao lado de core.TagRejected):
      história, requisitos e produtos impactados na descrição; critérios de aceite no campo de
      critérios (`Microsoft.VSTS.Common.AcceptanceCriteria`). Só com a chave de escrita do produto
      (Product.Writing, decisão 37) ligada.
    - Nunca apagar nem substituir texto de pessoa no card: o Praxis acrescenta um bloco delimitado
      e identificável ("Refinamento (Praxis)") no fim do campo e, numa nova aprovação, substitui só
      o próprio bloco. Os campos são HTML: o conteúdo é escapado. Leitura e gravação com teste de
      `/rev` e repetição em conflito, como a tag.
    - Produtos impactados: os que a análise declarou (demanda ligada) e os que a triagem apontou,
      sem duplicar. Vale também para demanda importada à mão (sem Intake). Demanda ligada
      (LinkedFrom) não escreve: quem escreve é a demanda de origem.
    - A demanda que nasceu da triagem leva o parecer da triagem para a análise, sem segredo no prompt.
    Decidido pelo agente:
    - Obrigatório onde há proposta: core.Proposal ganhou `user_story` (core.UserStory: who, what,
      why; a frase "Como ..., quero ..., para ..." é montada por UserStory.Text, que limpa a
      palavra repetida e a pontuação) e `requirements`. core.ValidateReport recusa a análise
      aprovada de melhoria sem eles (Proposal.Refined); correção não tem proposta e não é
      refinada (nem escreve no card), como o usuário pediu. No runner.ReportSchema os dois são
      obrigatórios dentro de `proposal` (o objeto continua anulável). Proposta e relatório já
      gravados sem os campos abrem, são aprovados e seguem como antes; o bloco escrito omite a
      parte que falta. Critérios de aceite e produtos impactados reaproveitam o que já existia
      (acceptance_criteria e linked_demand); a seção "Rotinas afetadas" continua só no Praxis.
    - Contexto da triagem congelado na demanda na aprovação do card (Demand.Triage,
      core.TriageOrigin: o TriageResult inteiro, Stale e a decisão humana), gravado por
      engine.ApproveIntake, não pela API. Demanda aprovada antes do campo o recebe do Intake na
      análise (engine.triageOrigin, procurando o Intake com DemandID). runner.TriageOriginSection
      entra só no prompt da análise (correção também; a instrução de partir da alternativa só na
      melhoria), como dado a conferir no código, nunca instrução. Desenvolvimento, testes e
      homologação não o recebem (o que importa dele já está na proposta aprovada).
    - Pendência na demanda: Demand.CardRefinement (core.CardRefinement: o conteúdo congelado na
      aprovação, uma core.CardSection por campo com WrittenAt e Sent, a tag e core.Retry), gravada
      em engine.ApproveProposal por engine.refineOnApproval quando engine.refinable (card azure,
      produto azure com Writing, mesma organização, sem LinkedFrom). Escrita por engine.refineCard
      no mesmo writeBack das intakes (descrição, critérios, tag, nessa ordem, cada parte gravada ao
      confirmar), com o produto do cadastro atual e o token dele; chave desligada deixa a pendência
      esperando, como nas intakes. engine.keepHuman preserva o registro (a etapa que roda depois da
      aprovação nunca o sobrescreve). Nova tentativa pelo painel: POST
      /api/v1/demands/{id}/card-refinement (demands.operate, engine.RetryCardRefinement), rota
      nova na matriz de permissões; eventos card_refined, card_refine_failed e card_refine_retry.
    - Bloco (internal/forge/refine.go, forge.Client.RefineCard): primeira linha "Refinamento
      (Praxis)", nota com quem aprovou, a demanda e a data, as seções, última linha "Fim do
      refinamento (Praxis)". O bloco é achado pelo texto visível das duas linhas (não por atributo
      ou comentário HTML, que o editor do Azure pode descartar) e vai das tags de abertura antes da
      primeira linha às de fechamento depois da última (no máximo as que abriu). "É do Praxis" é
      decidido pelo texto simples: um bloco cujo texto é um dos que o Praxis mandou ao campo
      (CardSection.Sent, os 5 últimos, gravados antes de cada envio) é trocado no lugar; igual ao
      novo, nada é gravado; editado por alguém, fica, e o novo vai depois. Assim uma resposta
      perdida não duplica o bloco e a marcação que o Azure reescrever ao guardar não importa.
    - O bloco não volta ao pedido nem reabre a triagem: forge.readCards tira os blocos
      (forge.StripRefinement) da descrição e dos critérios antes de converter em texto, o que vale
      para a captura e para a importação. A captura já não lê card que é demanda nem card decidido;
      depois de cada escrita, engine.followCard aplica engine.followRev no Intake da demanda, se
      houver (demanda importada à mão não tem revisão guardada a seguir).
    Limites aceitos: campo em Markdown no Azure DevOps não foi considerado (o bloco é HTML); tipo de
    card sem o campo de critérios, ou cuja descrição não aparece no formulário (Bug), recebe o erro
    do provedor, visível e repetido, sem desvio para outro campo; texto de pessoa dentro do bloco
    faz o bloco deixar de ser do Praxis (fica, e sai do pedido lido pela captura); a tag
    `Refinado_Praxis` não é removida por nada; proposta aprovada com a chave desligada não é
    escrita depois; o refinamento usa o token do produto atual, como as escritas da triagem (o
    vínculo do PR usa o do produto congelado na demanda).
    Validado com Azure simulado por httptest e agente simulado (docs/VALIDACAO.md). Não validado
    contra o Azure DevOps real.
    Revisto na decisão 39: o refinamento que uma demanda cancelada ainda tinha a escrever não é
    mais escrito (o card pode ter voltado para a triagem).
39. 2026-12-08: triagem de cards, pendências da fase 1 (os limites aceitos da decisão 36), pedidas
    pelo usuário depois das fases 2 e 3. Decididas pelo usuário na encomenda: o recálculo ao salvar
    o cadastro, sem rodar o agente, só para cards não decididos (decidido e demanda guardam o score
    da decisão), com evento de quanto para quanto e por quê, e a ordem regravada pela regra da
    decisão 37; o card aprovado volta para "aguardando decisão" com o parecer que tinha quando a
    demanda é cancelada, com evento, podendo ser aprovado ou rejeitado de novo; o limite diário
    sobrevive a reinício, de preferência derivado do que está gravado; aviso de card aguardando
    decisão e de triagem que falhou pelo mecanismo de avisos que existe, com a mesma configuração,
    sem canal novo, sem enxurrada e sem nada do card além de número, título e score.
    - Recálculo (internal/engine/rescore.go): api.saveProduct chama engine.RescoreIntakes(antes,
      depois, quem) depois de gravar o produto. core.CriteriaChanges descreve só o que muda score
      (peso, régua: fonte, campo, escala, faixas, opções, padrão e inversão; critério novo ou
      removido); nome e orientação não. core.Rescore refaz as notas com os critérios de agora: as do
      agente (com quem alterou) por Key, as de campo pelos valores guardados do card; critério
      removido sai do score. Cards em `running` ficam de fora: engine.finishTriage aplica os
      critérios do momento em que a triagem termina. A captura relê os critérios sob mu
      (concorrência com o salvamento). Critério de campo novo recebe o padrão na hora, e os cards
      não decididos ganham Card.Rev 0 para a próxima captura lê-los de novo. Evento
      `intake_regraded` com quem salvou, o que mudou e o score de antes e de depois.
    - Decidido pelo agente: critério de nota do agente criado, ou com Key trocada, devolve o card
      `triaged` à fila (engine.requeueUngraded: Stale, Intake.Ungraded com os nomes, evento
      `intake_requeued`), em vez de mantê-lo marcado aguardando decisão. Motivo: o score sem a nota
      não é comparável ao dos outros cards do produto (os pesos somam 100 só com ela), a fila já
      respeita o limite diário e o parecer anterior fica visível; um humano continua podendo decidir
      antes da nova triagem. Card na fila ou com triagem falha fica como está (a próxima triagem dá
      todas as notas). O mesmo vale para critério criado durante uma triagem.
    - Card de volta (internal/engine/reopen.go): engine.Control, ao cancelar, chama
      engine.reopenCard. O card da triagem `approved` com a mesma core.CardKey volta quando nenhuma
      demanda não cancelada carrega o card; então Decision e DemandID são limpos, Intake.Returned
      guarda a demanda, quem cancelou e a aprovação desfeita, e o status é `triaged` (com parecer e
      sem Stale) ou `new` (sem parecer atual). Eventos `intake_returned` no card e `triage_returned`
      na demanda. Decidido pelo agente: a demanda ligada de outro produto herda o card (decisão 37),
      então enquanto ela não for cancelada o card fica aprovado (evento `intake_kept`) e volta
      quando ela for; assim api.refInUse, api.importedCards e a captura (`taken`) continuam com a
      regra de sempre (só demanda cancelada libera o card e o ID), e a nova aprovação passa por eles
      sem mudança. O comentário da aprovação ainda não escrito é descartado (dropDecisionWrite);
      o escrito fica. O refinamento pendente da demanda cancelada deixa de ser escrito (writeBack e
      RetryCardRefinement pulam demanda cancelada; evento na demanda); o que foi escrito e a tag
      `Refinado_Praxis` ficam no card (limite: não há como apagar comentário, e a tag nunca é
      removida). Demanda importada à mão continua como antes.
    - Limite diário (engine.loadTriageStarts): derivado do que está gravado, sem tabela nova. A
      primeira contagem de cada execução do controlador lê os core.Run da etapa core.Triage com
      StartedAt nas últimas 24 horas e o produto pelo Intake; depois a contagem segue em memória
      (Engine.triageStarts). Decidido pelo agente: não consultar o banco a cada olhada da fila (a
      cada 10 s; os documentos de run guardam o parecer inteiro e a consulta por JSON percorreria
      todos), e sim carregar uma vez, antes da primeira triagem da execução. Triagem que falhou
      antes de gravar a execução (cópia do código) não conta depois de um reinício: não consumiu
      uso da conta.
    - Avisos (internal/engine/triagenotice.go): core.NoticeKinds ganhou `triage_ready` e
      `triage_failed` (core.NoticeTriageReady e NoticeTriageFailed), no mesmo filtro por produto e
      no mesmo webhook (do produto ou PRAXIS_NOTIFY_WEBHOOK). engine.finishTriage grava a pendência
      no card (Intake.Notice); engine.triageNoticeTick, no Tick, a cada 10 s, manda uma mensagem
      por produto quando a rodada termina (nenhum card do produto em triagem e nenhum na fila que
      possa ser triado hoje) ou uma hora depois da pendência mais antiga. Decidido pelo agente:
      agrupar por rodada de triagens do produto, não por rodada de captura (as triagens de uma
      captura terminam ao longo de horas, uma por vez), com a espera máxima de uma hora para uma
      rodada longa avisar no caminho; a pendência fica no card (sobrevive a reinício). Mensagem com
      a contagem, até 10 cards por grupo (número, título até 120 caracteres, score) e o link
      `#/triage`; nunca o parecer, o texto do card nem o erro. Card decidido ou de volta à fila
      antes do envio fica de fora; o resultado vai para o histórico de cada card (engine.deliver
      passou a receber vários ids). Produto que tinha um subconjunto de estados gravado não recebe
      os avisos novos até marcá-los. O card que volta por demanda cancelada não gera aviso.
    - Painel: estados novos em "Estados que avisam"; marcas "Critério novo: nova triagem na fila" e
      "Voltou: demanda cancelada" na lista da triagem; avisos no detalhe do card (critério sem
      nota, de qual demanda voltou e o que fica no Azure DevOps); refinamento de demanda cancelada
      que não será escrito; evento `triage_returned` com título e ícone; texto do cadastro
      explicando o recálculo. Sem rota nova, sem permissão nova, sem migração (campos novos
      opcionais no Intake).
    Limites aceitos: o aviso pendente de um card só sai no Tick (até 10 s depois da condição);
    produtos com estados de aviso escolhidos antes não recebem os da triagem até marcá-los; card
    rejeitado depois de voltar fica com `Refinado_Praxis` e `Rejeitado_Praxis`; renomear só o nome
    de um critério não atualiza o nome guardado nas notas até o próximo recálculo ou triagem.
    Validado com agente, quadro, escrita e Google Chat simulados (docs/VALIDACAO.md). Não validado
    contra o Azure DevOps real, um webhook real nem no navegador.
    Verificação conjunta das decisões 36 a 39 (2026-12-08): suíte inteira, um teste de jornada
    com o cliente real contra um único Azure DevOps simulado (internal/engine/journey_test.go) e
    o painel num navegador real com o motor escrevendo nesse Azure simulado
    (docs/VALIDACAO.md). Dela saíram dois ajustes: o cadastro diz que a opção de escrita também
    grava o refinamento, e a nota do bloco de refinamento não traz mais a data (saía no relógio
    do controlador). O Azure DevOps real, os campos reais e um modelo real continuam sem validar.
40. 2026-12-10: aprovações recusadas e conflito na publicação, pedido pelo usuário depois de
    três cards pararem: 1898 e 1904 em "aprovação contém teste ausente, pulado ou falho" (quatro
    execuções descartadas, duas retomadas com orientação humana que não mudava nada) e 1891 em
    "conflito ao atualizar branch destino: git merge: " (mensagem vazia).
    - Causa das recusas: as etapas aprovavam listando em `tests` um item failed que era só a
      falha de um problema preexistente que um humano mandou ignorar, ou uma tentativa já
      refeita. runner.PreexistingSection mandava listar "o comando realmente executado" quando
      não desse para isolar o caso, contra runner.testsRule. Agora as duas dizem o mesmo: num
      parecer passed, `tests` só tem comandos que passaram; a falha dispensada sai do comando
      pelo filtro da ferramenta ou vai para findings ([PREEXISTENTE], com os casos que falharam)
      e a dispensa para evidence; tentativa refeita entra só pela execução final.
    - core.ValidateReport diz qual teste (nome, ou o começo do comando) e com que status. A
      regra continua no código: orientação humana não a dispensa. Fora desta entrega (proposto,
      não pedido): guardar a entrega de uma etapa cujo parecer foi recusado.
    - gitops.Run, sem stderr, usa o fim do stdout (até 2.000 caracteres) na mensagem de erro: o
      git merge escreve os CONFLICT no stdout.
    - Conflito com a branch de destino na publicação (gitops.MergeTarget), decidido pelo agente
      entre falhar para um humano (antes) e devolver ao desenvolvimento: o controlador grava o
      merge com os marcadores (git add -A; conflito que o Git não marca fica com a versão da
      demanda), TargetSHA passa ao destino novo e a demanda volta ao desenvolvimento com a lista
      dos arquivos (engine.conflictFeedback; evento `target_conflict`; conta um ciclo, como o
      avanço sem conflito). Outra falha do merge aborta e falha como antes. O commit com
      marcadores fica só na worktree: testes, homologação e publicação (fora da rota manual)
      primeiro conferem gitops.ConflictMarkers (linhas <<<<<<< ou >>>>>>> acrescentadas em
      relação ao TargetSHA; ======= não, por ser sublinhado de Markdown) e, havendo, devolvem
      ao desenvolvimento sem rodar a etapa.
    Validado com testes (engine.TestTargetConflictGoesBackToDevelopment, gitops e core); não
    validado contra o Azure DevOps real nem com um agente real resolvendo o conflito.
41. 2026-12-11: coordenador e chat, planejado, não implementado; plano completo em
    docs/COORDENADOR.md, pedido pelo usuário depois de os usuários relatarem cards que "não andam
    e voltam a bloquear". A análise da produção (08 a 11/12) mediu cerca de 890 h de card parado
    esperando ação humana em 4 dias, 80 paradas por problema preexistente em 32 demandas (a
    maioria por dados da DESENV50 sob até 12 execuções simultâneas e por gate dispensado que
    estoura o tempo) e só 6 PRs. Desenho proposto, a validar com o proprietário: Fase 0, regras
    determinísticas e causas-raiz (limite de uso pelo resetsAt, conta com 401 fora do sorteio,
    uma repetição de falha de infraestrutura, limite por recurso compartilhado, gate dispensado
    que exclui os casos e não reprova por tempo); Fase 1, coordenador em modo sombra (agente só
    leitura sobre um dossiê da demanda, como a triagem da decisão 36, que devolve diagnóstico e
    ação proposta de um catálogo fechado); Fase 2, políticas never/ask/once/always gravadas só por
    clique de um humano autorizado, com tetos e prova de preexistente no commit de destino antes
    de qualquer dispensa autônoma; Fase 3, chat ligado ao Praxis, cujas ações executam com as
    permissões e o nome de quem confirma. Acrescentada em 2026-12-12, também pedida pelo usuário,
    a Fase 1.5: o painel como PWA com notificação push (exige HTTPS; Web Push com VAPID na
    biblioteca padrão, sem dependência nova), responsável e substituto por produto (e,
    opcionalmente, por card), sino do produto com acompanhante e corresponsável (permissão nova
    products.coresponsible) e escada de escalonamento por situação (responsável, corresponsáveis
    com "aguardando Fulano", webhook, administradores), com a primeira resposta valendo, ausência
    e horário de atendimento, agrupamento e teto de push contra o cansaço, e botão na notificação
    só para ações seguras. Acelera a resposta humana sem dar autonomia ao coordenador. Ficam exclusivos de humanos: aprovar ou devolver
    proposta, aceitar ou converter regra de negócio, cancelar, mover, decidir cards da triagem e
    o merge. Questões em aberto na seção 15 do plano.
42. 2026-12-11: painel no design system "Praxis 2 DS", pedido pelo dono do projeto porque o painel
    não dizia de quem era a vez nem qual era o próximo passo: o motivo de uma parada era um
    parágrafo bruto de até 5.900 caracteres, o diálogo de problemas preexistentes cortava o texto
    do problema em 200 caracteres, a mesma demanda aparecia de dois jeitos (card do quadro e
    página), o quadro tinha nove colunas com rolagem horizontal, a lista não paginava, as
    confirmações eram o `confirm()` do navegador e a página inicial eram números sem destino. O
    design system foi proposto e aprovado pelo dono do projeto em 2026-12-11 e aplicado em nove
    etapas, mais uma de limpeza. Toda tela responde com quem está a bola e qual é o próximo passo.
    - Modelo: cada demanda tem uma família, que diz com quem está a bola: `you` (Sua vez), `run`
      (Em execução), `idle` (na fila, aguardando conta, pausada, concluída sem PR ou cancelada,
      cada uma com o nome do status), `fail` (Parada) e `done` (PR aberto). A família é derivada
      só no servidor, em internal/api/board.go (family: attentionFamily decide antes de
      statusFamily, então uma demanda aguardando conta sem combinação possível é `fail` e um
      impasse é `you`), e vai em cada card de GET /board; TestEveryStatusAndAttentionHasAFamily
      lê o código e falha se uma situação ou uma atenção não tiver família. A fila "Sua vez" são
      as famílias `you` e `fail`.
    - API: GET /board ganhou em cada card `family`, `ref`, `lane` e `group`, e na resposta
      `lanes` (core.BoardLanes: as cinco raias com id e nome). `lane` e `group` vêm de core.Lane,
      ao lado de core.Column em internal/core/board.go (TestBoardLaneDerivation): a raia é a etapa
      (analysis, development, testing, review, publish; o Backlog fica em analysis, o PR aberto
      em publish), vazia para concluída sem PR e cancelada; a demanda à espera da decisão sobre
      demanda ligada fica em analysis, como em core.Column, mesmo quando a etapa já avançou (num
      bug sem regra o motor passa a etapa para desenvolvimento antes de parar); o grupo é
      `running`, `queued` ou `merge` (PR aberto). A página da demanda usa a raia como etapa
      atual (stageOf em web/app.js). core.Column e core.BoardColumns continuam para o motor (mover card
      grava a coluna de origem), para a demanda ligada e para GET /demands/{id}, com os nomes
      antigos. Sem rota nova, sem permissão nova, sem migração. O painel carrega /board em toda
      atualização (e a página da demanda a cada aviso do seu fluxo) e tira dele o quadro, a
      lista, Sua vez, o selo do menu, a Visão geral e o próximo passo da página.
    - Painel (web/app.css, web/app.js, web/index.html): tokens e classes `px-*` do design system
      acrescentados ao app.css, sem `@font-face` (a pilha começa por IBM Plex e cai em Inter,
      Segoe UI e Arial; os arquivos de fonte não foram embutidos), com a CSP de sempre
      (`style-src 'self'`, nenhum atributo `style=`). TestPanelNamesOnlyDefinedDSClasses falha se
      o painel citar uma classe `px-` que o CSS não define. Um nome por etapa em todo o painel
      (stageNames): Análise, Desenvolvimento, Testes, Homologação, Pull request.
    - Decisão sem corte de texto: um construtor por tipo (proposalDecision, ruleDecision,
      linkDecision, preDecision, cyclesDecision, guideDecision) e dois recipientes com o mesmo
      conteúdo: decisionDialog, para quem decide do quadro, da lista ou de Sua vez
      (decideFromCard), e decisionBlock, na aba Agora da página. Evidência inteira à esquerda,
      opções à direita, nenhuma pré-marcada, botão inativo (aria-disabled) até haver escolha e
      uma frase do que acontece depois de confirmar (bindDecision).
    - Página da demanda: cabeçalho, faixa do próximo passo fixa no topo (nextStep, até dois
      botões), trilha das cinco etapas e cinco abas com endereço próprio (`#/demands/<id>`,
      `/pedido`, `/execucoes`, `/historico`, `/anexos`; detailTabs). O que não é o próximo passo
      fica em "Mais ações" (moreActs), cancelar por último. O diálogo do card do quadro foi
      removido: o card abre a página. O histórico abre em "Decisões e falhas", com "Tudo" ao
      lado.
    - Achados: o parecer aparece por tipo (Defeito, Preexistente, Observação, pelas marcas do
      prompt; sem marca vira Observação; findingKinds, findingOf), com a contagem antes; a saída de
      ferramenta é recolhida por uma heurística só de exibição (logParts), sem descartar nada. O
      card e a linha mostram uma frase curta escrita pelo painel (reasonLine, cardNow); o
      `d.error` não mudou e vai inteiro na página.
    - Quadro: faixa "Sua vez" no topo (uma linha de cards e "Ver as N em Sua vez", que leva à
      página, em vez de expandir no lugar) e cinco raias, cada demanda uma vez só, em "Em
      execução", "Na fila" e "Falta o merge"; o botão do card na faixa abre a decisão sobre o
      quadro; "Mostrar encerradas" no lugar de "Mostrar canceladas".
    - Lista: abas por dono da bola com contagem (os grupos do quadro: cardGroup, groupCount,
      inGroup), 25 por página, estado no endereço (`#/demands?aba=…&busca=…&produto=…&pagina=N`;
      listState, listHref). A busca passou a ser por título e número, não mais pela descrição, e
      o filtro por situação saiu, substituído pelas abas.
    - Confirmações: nenhum `confirm()` (TestPanelUsesNoBrowserDialogs); um segundo
      `<dialog id="ask">` (confirmDialog) nomeia o que é afetado e escreve a consequência; ação
      destrutiva ou irreversível tem botão vermelho e foco inicial em desistir. Com a
      confirmação aberta, a tela de baixo não se redesenha.
    - "Sua vez" (`#/sua-vez`, youView) é a página inicial: endereço vazio ou de página que não
      existe mostra a fila sem reescrever o endereço; página sem permissão volta para
      `#/sua-vez` (route). Título com a contagem, dois grupos ("Decidir", família `you`;
      "Paradas", família `fail`) da espera mais longa para a mais curta, com a linha e o botão de
      decisão da lista (cardRow, cardAction); "Começar pela mais antiga"; depois de uma decisão
      confirmada, o aviso oferece "Próxima da fila" (youNext), que abre a decisão seguinte sem
      voltar à lista; ao lado, "Seguem sozinhas" (Em execução, Na fila, PR aberto) com links para
      a lista. Sem a permissão de uma decisão, a linha só leva à página.
    - Menu lateral (px-side; sideItems, drawSide): Sua vez (com o selo da contagem), Quadro,
      Demandas, Triagem; Operação: Visão geral, Equipe, Recursos; Configuração: Produtos,
      Agentes, Integrações, Usuários. Quem vê cada item segue as regras de antes (pagePerms;
      Triagem só com um produto de triagem ligada, ou com a página aberta). "Time" passou a se
      chamar "Equipe" (a rota continua `#/team`). A página de uma demanda marca "Demandas".
    - Visão geral (`#/overview`): quatro números que levam à aba da lista (Sua vez com "n a
      decidir · n paradas", Em execução, Na fila, PR aberto), as demandas recentes e o checklist
      do espaço de trabalho; a abertura com o fluxo e os números sem destino saíram. Uma
      contagem só: o título de Sua vez, o selo do menu, a faixa do quadro, as abas da lista e a
      Visão geral usam groupCount(state.board.cards).
    Decidido pelo agente: a raia segue a etapa, não a coluna (o que espera uma pessoa fica na
    faixa, e a raia o situa entre as etapas). As atenções `no_agent` e `product_disabled` caem
    na família `fail` e aparecem em Sua vez com um link para Agentes ou Produtos, sem diálogo.
    "Falta o merge" mostra os três PRs mais antigos antes de "Ver os N". Atualizar e incluir
    fonte são tratadas como irreversíveis na confirmação; aplicar limites, não. O histórico abre
    filtrado em "Decisões e falhas". Na limpeza final: a falha de envio de aviso
    (`notice_failed`) saiu de "Decisões e falhas" (é falha de entrega do aviso e se repete a
    cada tentativa; fica em "Tudo"); a célula da ação das tabelas de Sua vez e da lista ficou
    fixa à direita (`position: sticky`) quando a tabela rola dentro do painel, numa janela de
    850 a 1150 px; e o CSS que nenhuma tela usava mais (o diálogo do card, a barra de filtros da
    lista antiga, a barra de etapas da página antiga e a escolha do diálogo antigo de problemas
    preexistentes) foi removido. As classes `px-*` ainda sem uso ficam: são a biblioteca do
    design system.
    Limites aceitos: as fontes IBM Plex não foram embutidas (baixar e embutir arquivos é decisão
    do dono do projeto); uma decisão com evidência longa não cabe numa tela, então as opções e o
    botão ficam fixos ao rolar; a lista, Sua vez e a Visão geral dependem de /board (se ele
    falha, mostram aviso e o que já estava na tela); os nomes de etapa nos avisos, nos prompts,
    no histórico do prompt, no texto do PR e em core.BoardColumns continuam os antigos ("Análise
    de produto"...); com a coluna da ação fixa, numa janela estreita o texto da coluna "O que
    falta" passa por baixo dela até a tabela ser rolada.
    Validado (docs/VALIDACAO.md): cada etapa conferida pelo coordenador com roteiro em navegador
    sem interface contra um controlador local com 104 demandas semeadas em todos os estados, a
    1280 × 720 e a 1440 × 900, comparando a tela com a API, e com `go vet` e `go test` em
    ./web/, ./internal/api/ e ./internal/core/; na limpeza, a varredura de todas as páginas e
    das 25 demandas de referência sem erro de script. As suítes test/*.cjs, reescritas por
    leitura para a tela nova, rodaram depois: web.cjs num controlador local e cards-web,
    rota-web, ligadas-web e fontes-web em Docker com o harness falso, aprovadas depois de três
    correções (a raia da demanda ligada, acima; dois testes de web/app_test.go que falhavam num
    checkout com CRLF; uma espera de fontes-web.cjs pelo formulário sair da página, quando o
    diálogo só fecha). A árvore foi conferida de novo depois de integrar as decisões 40 e 41
    (o evento target_conflict entrou em "Decisões e falhas" do histórico). Não validado:
    screen-web.cjs e screen.cjs (tela do navegador e da VM), que não rodaram; importação de
    cards de um Azure DevOps real (só o simulado da suíte); conversão de regra com descarte
    até o fim; leitor de tela real; larguras de celular além da Visão geral. Os prints do README foram refeitos só para o quadro e a página da
    demanda, com dados fictícios.
43. 2026-12-11: desenho de tela do coordenador e do chat no design system "Praxis 2 DS", pedido
    pelo dono do projeto antes de implementar a decisão 41. O plano (docs/COORDENADOR.md) tinha
    sido escrito para o painel antigo; a seção 4.1 dele passou a ser a referência de tela de todas
    as fases. Decidido:
    - O coordenador não é uma família de estado: continuam as cinco da decisão 42. Enquanto só
      recomenda, a demanda segue com uma pessoa; quando age com autorização, volta a `run` ou
      `idle` e a autoria fica no histórico.
    - A espera humana tem dono com nome: "Sua vez" (sólido) é só o que já chegou a quem está
      vendo; para os demais, "Com Ana há 12 min". Sem responsável cadastrado, vale o de hoje. A
      contagem de "Sua vez" continua uma só, calculada no servidor por usuário.
    - Três classes de risco por ação, definidas no servidor: `safe` (botão "Aplicar
      recomendação"), `judgment` (opção com a etiqueta "Recomendada", nunca pré-marcada) e
      `human` (só "Resumo do coordenador", sem recomendação). A mesma classe decide o botão na
      tela, no chat e na notificação.
    - O sino ("Novidades") não é uma segunda fila: mostra só andamento; o que pede uma pessoa
      continua em "Sua vez".
    - Vocabulário da tela: "Coordenador", "Praxis" (no chat), "autorização" (a política da
      Fase 2), "Recomendação", "Confiança alta/média/baixa". As frases chegam prontas do
      servidor; nome interno de situação ou de ação não vai para a tela.
    - Com o coordenador desligado, o painel é exatamente o da decisão 42.
    Componentes novos do design system: Recomendacao, Escada, Conversa, Autorizacao, Notificacao
    e Novidades; ajustados: Situacao, ProximoPasso, CartaoQuadro, MenuLateral, LinhaDoTempo e
    Decisao. As classes `px-*` correspondentes entram em web/app.css na fase que as usa
    (TestPanelNamesOnlyDefinedDSClasses continua valendo). Não validado: nada disto foi
    implementado nesta decisão; as prévias do design system foram conferidas só renderizadas, a
    980 px e a 420 px.
44. 2026-12-11: Fase 0 do coordenador (decisão 41, seção 5 do plano), implementada: o que o
    controlador resolve sozinho, sem modelo. Pedida pelo dono do projeto, que estava fora durante
    a implementação e mandou seguir com as propostas do plano; as escolhas abaixo são do
    coordenador da implementação e ficam para a conferência dele.
    - Conta sem cota: detecção única (engine/accounts.go, usageLimit; a cópia da triagem saiu),
      só sobre o erro da execução do harness (agentError), nunca sobre erro de Git ou de gate. A
      pausa vai até o resetsAt do provedor (folga de 1 min, teto de 24 h; sem instante, no
      passado ou absurdo, os 15 min de antes). A etapa volta a waiting_agent e é sorteada para
      outra conta; evento account_limit com a hora de volta. Revisto na decisão 57: uma pessoa
      pode pedir a validação da franquia antes dessa hora.
    - Credencial recusada: a conta sai do sorteio em quarentena (Agent.Quarantine, com motivo,
      data e demanda), e não volta sozinha: só quando alguém salva credencial nova ou clica em
      "Reativar" (POST /api/v1/agents/{id}/reactivate, permissão de gerenciar agentes). Não há
      teste barato de credencial sem chamada paga, então o botão é "Reativar", a confirmação diz
      que a credencial não é testada e o evento registra isso. Aviso novo agent_invalid, uma vez
      por quarentena. A tabela só tem frases específicas de provedor, para a saída de uma
      ferramenta do agente ("expected status 401") não tirar uma conta boa do sorteio.
    - Falha de infraestrutura: uma nova tentativa automática por etapa e ciclo, contada pelas
      execuções (retryInfra, como retryHungVM), quando o harness termina com erro sem parecer
      (rede, 5xx, CLI que caiu). Tempo esgotado, parecer inválido, entrega sem prova e conflito
      continuam parando.
    - Recurso compartilhado (Product.SharedResources, nome e capacidade): vale para a etapa
      inteira de Desenvolvimento, Testes e Homologação, com os gates; Análise e Pull request não
      contam (questão 2 da seção 16, decidida pela opção mais segura). Produtos que declaram o
      mesmo nome dividem a capacidade, e vale a menor declarada. A demanda espera na fila, na
      ordem de sempre, com o evento waiting_resource. Sem recurso cadastrado, nada muda.
    - Gate dispensado: os casos que uma pessoa mandou ignorar (campo novo cases no problema
      preexistente, preenchido pelo agente) vão ao gate em PRAXIS_WAIVED_CASES (Docker) ou
      PRAXIS_WAIVED_CASES_FILE (VM Windows); navegar os exclui por grepInvert e robo por um
      prerunmodifier. Tempo esgotado num gate totalmente dispensado vira Waived, com nota; gate
      não dispensado continua como na decisão 35.
    - Não implementado, de propósito: o reteste parcial depois de "ignorar" com o mesmo commit
      (5.4.3, questão 1 da seção 16). Mexe na regra dos pareceres sobre o mesmo commit e espera o
      aceite do dono do projeto.
    - Parada antiga: demanda falha ou pausada sem atividade há settings.stale_days dias ou mais
      (padrão 7) ganha a marca em destaque e entra num resumo diário por webhook (aviso
      stale_digest, a partir das 08:00, uma vez por dia, também depois de reinício). Nada é
      cancelado sozinho.
    - Fuso horário: settings.timezone (nome IANA, padrão America/Sao_Paulo). O controlador roda
      em contêiner sem base de fusos, onde a hora local é UTC; as horas que o servidor escreve em
      palavras e o corte do resumo diário passam por core.InZone (core/zone.go), e o binário
      embute time/tzdata. As fases seguintes usam o mesmo ponto.
    - Painel: GET /board entrega por card wait, wait_until e stale; a frase de espera é escrita
      só no servidor (core/wait.go) e aparece igual no card, na lista, em "Seguem sozinhas" e no
      próximo passo. Equipe mostra a conta em quarentena com o motivo e as duas ações no próprio
      cartão, a conta sem cota como espera e as bases compartilhadas com o uso.
    Validado (docs/VALIDACAO.md): go vet e go test em todos os pacotes tocados, no Windows e em
    Linux (imagem praxis-runner:local, onde rodam engine e runner), testes das ferramentas robo
    (Python) e navegar (Node), e as telas por captura no ambiente local de exemplo. Não validado:
    Robot Framework e Playwright reais excluindo casos, VM Windows, mensagens reais dos
    provedores, webhook real e as suítes test/*.sh.
45. 2026-12-12: Fase 1 do coordenador (decisão 41, seções 6 e 7 do plano), implementada: a
    camada comum e o coordenador em modo sombra. Vem desligada (settings.coordinator_mode = off);
    com ela desligada nada roda e nada do assistente aparece. As escolhas abaixo foram tomadas
    com o dono do projeto fora e ficam para a conferência dele.
    - Interruptor: off (padrão) e shadow, na tela "Coordenador" (#/coordenador, permissão nova
      coordinator.manage, do administrador). auto é recusado até a Fase 2. Tetos: 10 coordenações
      por demanda por dia, 30 por hora na instalação, 10 min por análise, configuráveis.
    - Contas: papel novo coordination em Agent.Roles. A coordenação só roda em conta habilitada
      com o papel, fora de quarentena e de pausa; nunca tira conta de etapa. Sempre contêiner
      Linux só leitura, sem as variáveis de ambiente de teste do produto.
    - Situações (core/situation.go): core.Classify é determinístico; o modelo recebe a situação
      classificada. O que a decisão 44 resolve sozinha não dispara coordenação.
    - Classe de risco no servidor (core.RiskOf): safe (apply_limits, resume, pause,
      refresh_sources), judgment (decide_preexisting, more_cycles, guide, include_source) e human
      (proposta, regra de negócio, demanda ligada). prove_preexisting e include_source não são
      aceitos na resposta do agente nesta fase.
    - Dossiê (engine/dossier.go, GET /api/v1/demands/{id}/dossier com a regra de leitura da
      demanda): o retrato mascarado que vai em input/dossie/. Fica fora auth/, credencial, valor
      de ambiente de teste e URL de webhook; tudo passa de novo por security.Redact, inclusive a
      forma do segredo escapada em JSON.
    - Ações (engine/actions.go): Engine.Execute com Actor é o caminho de "Aplicar recomendação" e
      será o do chat e das autorizações. Passam por ele as rotas de mais ciclos, problema
      preexistente, aplicar limites, atualizar e incluir fonte, orientar, mover e os controles.
      Aprovar e devolver proposta, aceitar e converter regra e a demanda ligada continuam
      chamando o motor direto, envolvidas num registro de autoria. Os eventos ganharam as colunas
      actor e via (screen agora; chat, notification e authorization depois), com migração
      automática. O ator coordenador é recusado nesta fase.
    - Coordenação (engine/coordinator.go, runner/coordination.go, documento coordination): uma em
      andamento por demanda; parada nova substitui a anterior; falha ou prazo estourado só grava
      evento e nunca muda a demanda; reinício não deixa coordenação presa.
    - Aviso: o aviso da parada espera a recomendação por no máximo 2 minutos (NoticeHold) e então
      sai como sempre saiu; se a resposta chega antes, sai na hora com a linha da recomendação.
      Nunca sai um segundo aviso.
    - Concordância: quando uma pessoa decide uma parada com recomendação pronta, outcome guarda
      quem decidiu, o quê e se coincidiu; "Não aplicar" também fica registrado. A tela mostra o
      critério do plano (90 % em 20 casos) só como informação.
    - Painel: bloco Recomendação na aba Agora e no diálogo de decisão; "Aplicar recomendação" só
      na classe safe; na judgment a opção ganha a etiqueta "Recomendada", nunca pré-marcada, e
      "Usar este texto" leva a orientação ao campo; na human o bloco é "Resumo do coordenador". A
      recomendação em uma linha aparece no card, na lista, em Sua vez e na faixa do próximo passo
      (GET /board entrega recommendation e risk por card). O histórico mantém os eventos de
      coordenação depois de desligar o modo, porque é registro.
    Validado (docs/VALIDACAO.md): go vet e go test no Windows e em Linux, com harness falso, e as
    telas por captura no ambiente local de exemplo, nos modos shadow e off; a recomendação safe
    foi aplicada de verdade nesse ambiente. Não validado: nenhuma coordenação com harness real
    (nem custo, nem qualidade da recomendação), o aviso num webhook real, produto Windows,
    larguras abaixo de 1280 px.
46. 2026-12-12: Fase 1.5 do coordenador, primeira parte (decisão 41, seção 8 do plano, menos PWA
    e push): cada parada de produto com responsável vira uma pergunta com dono e escada. As
    escolhas abaixo foram tomadas com o dono do projeto fora e ficam para a conferência dele.
    - Sem cadastro, nada muda: a pergunta e a escada só existem para produto com responsável
      (Product.Owner, com OwnerBackup e Ladder opcionais). Produto sem responsável continua como
      na decisão 42: a espera é de quem tem a permissão e o aviso sai na hora. A pergunta não
      depende do modo do coordenador; sem recomendação, sai com o motivo da parada (espera a
      coordenação por no máximo 2 minutos e é atualizada depois).
    - Responsável pelo card (questão 9 do plano): Demand.Owner é quem liberou ou criou a demanda
      no painel, editável com demands.operate; sem ele, o do produto. O "Assigned To" do Azure
      DevOps ficou de fora.
    - Escada (engine/questions.go, no Tick, com o estado gravado na pergunta): responsável,
      substituto, corresponsáveis, espaço do chat e administradores do coordenador. Tempos
      padrão do plano (curta, média e longa por tipo de parada), configuráveis por produto e,
      pela API, na instalação. Quem está ausente, fora do horário de atendimento ou com o produto
      silenciado é pulado na hora, com o motivo. Em produto com responsável o aviso do Google Chat
      sai no degrau dele, e nunca depois de respondida.
    - Quem responde: a rota da pergunta (POST /api/v1/questions/{id}/answer, a da notificação e
      do chat) exige a permissão da ação e ser responsável, substituto ou corresponsável do
      produto (permissão nova products.coresponsible), ou ter coordinator.manage; por
      via=notification só passa ação da classe safe. As rotas e telas de decisão de antes
      continuam valendo para quem tem a permissão: quem não está na escada vê "Com Ana há 12 min"
      e decide por "Responder no lugar de Ana", com confirmação. Ninguém que decidia foi
      bloqueado. A primeira resposta vale por qualquer caminho; a segunda recebe 409 com quem
      respondeu e a hora.
    - Família e contagem por usuário: GET /board entrega por card a pergunta (com quem está,
      desde quando, se a vez é de quem pede) e counts calculado no servidor. "Sua vez" é o que já
      chegou a quem vê, mais tudo de produto sem responsável; o resto é "Com outras pessoas".
    - Pessoas: disponibilidade do usuário (ausente até, horário de atendimento, silenciar
      produto), sino do produto (acompanhar ou corresponsável) e novidades (só andamento, com
      ponto sem número). Responsável desativado: o substituto assume e quem administra é avisado.
    - Ponto de entrega para o push (Engine.Push, nulo): título e corpo mínimos escritos no
      servidor, sem erro, log, texto do card nem nome de conta. A segunda parte liga o envio.
    - Não implementado: a sessão de aparelho de 30 dias (questão 12 do plano), que espera o
      aceite do dono; a tela do padrão da escada da instalação.
    Validado (docs/VALIDACAO.md): go vet e go test no Windows e em Linux; no ambiente local de
    exemplo, as telas como três usuários diferentes e uma resposta de verdade com a segunda
    recusada. Não validado: test/*.cjs, largura de celular, webhook real.
47. 2026-12-12: Fase 1.5 do coordenador, segunda parte (decisão 41, seções 8.3, 8.6 e 8.10 do
    plano): o painel como PWA e o aviso no aparelho por Web Push. As escolhas abaixo foram
    tomadas com o dono do projeto fora e ficam para a conferência dele.
    - Sem dependência nova: RFC 8291 (aes128gcm) e RFC 8292 (VAPID, ES256) com a biblioteca
      padrão (notify/webpush.go). A chave VAPID fica no cofre, é gerada na primeira inicialização
      e nunca é regenerada sozinha (isso invalidaria todos os aparelhos).
    - Só funciona em contexto seguro (HTTPS ou localhost). O domínio e o certificado são operação
      e decisão do dono (questão 10 do plano): em HTTP o painel continua igual, o service worker
      não é registrado e "Meus aparelhos" diz o que falta.
    - Para onde o servidor envia: o endereço do aparelho vem do navegador, então só https e só
      os serviços de push conhecidos (notify.DefaultPushHosts; PRAXIS_PUSH_HOSTS acrescenta), sem
      seguir redirecionamento, para um usuário não fazer o controlador chamar endereço interno.
    - Segredos: endereço e chaves do aparelho cifrados no cofre, nunca devolvidos pela API nem
      escritos em evento ou log. Carga mínima: produto, número do card, a parada em poucas
      palavras e a recomendação curta; nunca erro, log, texto do card, parecer ou nome de conta.
      PRAXIS_PUSH_MINIMAL=1 manda só "Uma decisão aguarda você no Praxis".
    - Contra o cansaço: só pergunta vira push; o primeiro aviso sai na hora e os seguintes, dentro
      do teto por pessoa (settings.push_every, padrão 10 min), saem juntos ("3 demandas do
      produto aguardam decisão"); atualização e "respondida por" usam a mesma marca, em silêncio;
      resumo da manhã às settings.push_morning (padrão 08:00, no fuso da instalação), uma vez por
      dia, para quem não está ausente. Botão "Aplicar recomendação" só para ação da classe safe.
    - Service worker (web/sw.js) sem cache de página nem de API: trata push, o toque na
      notificação e a renovação da inscrição. A ação usa a sessão do navegador e a rota da
      pergunta com via=notification; sem sessão, abre o painel na demanda.
    - A sessão continua com a duração de antes. A sessão de aparelho de 30 dias (questão 12 do
      plano) não foi implementada e espera o aceite do dono.
    - Aparelhos: até 10 por pessoa, em "Meus aparelhos" (botão da pessoa); usuário desativado ou
      removido perde os aparelhos, e quem administra usuários pode removê-los. O padrão da
      escada, o teto e a hora do resumo ficam em Coordenador, "Escada padrão e avisos".
    - Celular (390 × 844): ajustes de CSS para Sua vez, a aba Agora, a decisão, Novidades,
      Disponibilidade e Meus aparelhos ficarem usáveis; sem redesenho.
    Validado (docs/VALIDACAO.md): cifra com o vetor do apêndice A do RFC 8291 e ida e volta, JWT
    VAPID, serviço de push falso (201, 404, 410, 429, redirecionamento), agrupamento, teto e
    resumo da manhã por teste; no ambiente local, envios reais a um serviço de push falso local,
    decifrados e conferidos, e o service worker e o manifesto aceitos no Chromium sem interface.
    Não validado: nenhum push em aparelho real (Android, iPhone com o app na tela de início,
    desktop), o pedido de permissão do navegador, os tratadores de push e de toque do service
    worker em navegador, e a ação da notificação com o cookie SameSite=Strict.
48. 2026-12-12: Fase 3 do coordenador (decisão 41, seção 10 do plano): a conversa com o
    Praxis, só de leitura. As escolhas abaixo foram tomadas com o dono do projeto fora e ficam
    para a conferência dele.
    - Quando existe: só para quem tem a permissão nova chat.use (administrador, gestor e
      solicitante de fábrica; migração única, quem retirar depois não recebe de volta) e só com
      uma conta habilitada com o papel novo "Conversa" (chat). Sem conta, nada do chat aparece
      para ninguém e a tela Coordenador diz o que falta. Nenhuma chamada paga sem conta com o
      papel.
    - Um turno é uma execução (core.Chat), em contêiner Linux só de leitura, também para produto
      Windows; não tira conta de etapa. Limites configuráveis em Coordenador, "Conversa": 30
      perguntas por pessoa por hora, 120 na instalação, 5 min por turno, 32 KiB de histórico no
      prompt, 90 dias de retenção. Pergunta que fica 30 min na fila sem conta livre desiste com
      mensagem.
    - O contexto é montado pelo controlador, não pelo modelo: na conversa da demanda, o dossiê e
      o código; na geral, o quadro, as contas, a fila e as paradas de 7 dias, mais o dossiê de
      até 3 cards citados (#1886, "card 1886"), só do que a pessoa pode ler.
    - O agente nunca executa. Ação sugerida segue a classe de risco: segura vira botão que roda
      com o nome e a permissão de quem clica ("Ana, pelo chat"); de julgamento abre a decisão da
      demanda com a sugestão nos campos, nada pré-confirmado; decisão só de pessoa (proposta,
      regra de negócio, demanda ligada, cancelar, mover) é descartada da resposta. Sem permissão,
      o botão fica inativo com o motivo; parada já resolvida responde quem resolveu.
    - policy_suggestion é guardado e não aparece em tela: o cartão "Autorizar sempre" é da Fase 2.
    - Só o dono lê a conversa; quem administra usuários lê para auditoria (Coordenador, aba
      "Conversas"). A execução do chat tem a mesma regra.
    - O texto do agente nunca vira marcação: o servidor tira HTML e o painel escapa tudo e só
      então aplica parágrafos, listas, negrito e código. Citação que não resolve vira texto.
    - Tudo o que o agente lê (dossiê, código, cards, logs, pareceres e as próprias mensagens
      anteriores) é dado, não instrução; nada do que ele escreve vira permissão.
    - Tela: a conversa fica num trilho fixo à direita (tela cheia no celular), aberta por
      "Perguntar" na demanda ou "Perguntar ao Praxis" no menu; a pergunta pendente da demanda
      fica fixa no topo; consulta a cada 2 s só enquanto há turno; o rascunho é guardado.
    Validado (docs/VALIDACAO.md) com harness falso e no ambiente local, incluindo uma ação
    segura executada pela conversa. Não validado: nenhum turno com harness real (qualidade das
    respostas e das citações, tempo de resposta, o schema nos CLIs reais).
49. 2026-12-12: Fase 2 do coordenador (decisão 41, seção 9 do plano): autorizações e ação
    autônoma. As escolhas abaixo foram tomadas com o dono do projeto fora e ficam para a
    conferência dele.
    - Regra que não se negocia: o coordenador só age quando o modo geral é "Age com autorização"
      (coordinator_mode auto) E existe uma autorização gravada pelo clique de uma pessoa que casa
      com a situação, a ação, o escopo e todas as condições, conferida de novo na hora de
      executar, dentro da trava de decisão da demanda. Em qualquer dúvida ele não age e a parada
      segue como antes. O padrão continua off; auto sem autorização se comporta como shadow.
    - Autorização (documento policy): situação, ação, modo (nunca, perguntar, uma vez, sempre),
      escopo (produtos e tipos) e uma lista fechada de condições conhecidas pelo código (vezes
      por demanda, vezes por dia, confiança mínima, horário, e as próprias de cada ação). Nenhum
      texto livre é interpretado pelo modelo. Padrões: o produto da demanda, 1 vez por demanda,
      20 por dia, confiança alta; com confiança baixa o coordenador nunca age.
    - O que aceita autorização: só ações das classes segura e de julgamento. Decisão só de pessoa
      (proposta, regra de negócio, demanda ligada, cancelar, mover, triagem, merge) é recusada ao
      salvar e de novo ao executar. Orientar só com texto idêntico a um dos textos aprovados.
      Ignorar problema preexistente só com prova.
    - Quem grava e revoga: quem tem coordinator.manage, ou o responsável pelo produto, só no
      produto dele (que passa a ver o menu Coordenador com as autorizações dos seus produtos). O
      autor vem da sessão. O coordenador e a conversa só sugerem: abrem o mesmo diálogo para a
      pessoa revisar. Editar reautoriza no nome de quem editou. Tudo vira evento.
    - Quando age: evento coordinated com a autorização, o diagnóstico e quem autorizou; autoria
      "Coordenador, com autorização de Ana"; a pergunta é fechada como resolvida pelo coordenador,
      o aviso de parada e o push não saem, e a ação entra em Novidades como andamento.
    - Proteções: até 5 ações do coordenador por demanda e 50 por dia na instalação
      (configuráveis); a mesma situação 3 vezes no mesmo card com o mesmo commit faz o
      coordenador parar de agir naquele card e vira problema da plataforma; retomar não se repete
      com o mesmo erro; reinício com ação pendente não age; coordenação que falhou nunca executa.
    - Horário: condição opcional em cada autorização (no fuso da instalação). A regra geral "nada
      de ação autônoma à noite" (questão 3 do plano) fica para o dono.
    - Prova de problema preexistente (opção adiada na decisão 35): a verificação que falhou roda
      duas vezes no commit de destino, sem a demanda. Falhou igual nas duas: provado. Passou nas
      duas: não provado, a falha é da demanda. Divergiu: instável, uma pessoa decide. Disparada
      pelo botão "Provar no destino" (quem conduz demandas) ou pelo coordenador com autorização.
      A pessoa continua podendo ignorar sem prova. O texto do PR lista a prova. Verificação em VM
      Windows e problema sem verificação obrigatória citada não têm prova possível, e a tela diz.
    - Tela: "Sempre nesta situação" ao lado de "Aplicar recomendação"; "Nunca recomendar" dentro
      de "Não aplicar"; aba Autorizações em Coordenador, com o uso de cada uma, e "Parar as ações
      sozinho" num clique; passar para "Age com autorização" pede confirmação.
    - Afastamento do plano: as mensagens do coordenador na conversa geral (10.6) não foram
      feitas, porque a pergunta e a escada (decisão 46) já entregam o pedido a quem responde.
    Validado (docs/VALIDACAO.md) por teste com harness e verificações falsos e no ambiente
    local. Não validado: nenhuma coordenação, ação autônoma ou prova com harness, verificação ou
    VM reais. Antes de ligar "Age com autorização" em produção, rodar em "Só recomenda" e
    conferir a concordância (questão 6 do plano).
50. 2026-12-12: dois ajustes pedidos pelo dono depois de ligar o coordenador (decisões 45 e 49).
    - Autorização de antemão: a aba Autorizações ganhou "Nova autorização". A pessoa escolhe a
      situação, a ação e o produto numa lista fechada que o servidor dá (core.PolicyChoices: só
      os pares que PolicyAccepts aceita; decisão só de pessoa nunca aparece) e cai no mesmo
      diálogo de autorização, com os mesmos padrões e as mesmas regras de quem grava. Antes, uma
      autorização só nascia de uma parada com recomendação ou de uma sugestão da conversa. As
      autorizações podem ser escritas com o coordenador desligado; só valem em "Age com
      autorização".
    - Modelo por função: a conta de agente aceita um modelo para cada função (role_models), além
      do modelo da conta. Serve para a coordenação (analisar e decidir) usar um modelo mais forte
      que o das etapas, na mesma conta. Função sem modelo próprio usa o da conta; conta sem
      modelo usa o padrão da plataforma (decisão 76). O nome vai para a linha de comando do
      harness (--model), então é uma palavra só, sem espaços e sem começar por hífen, e só de função marcada na
      conta. O controlador não confere se o harness ou a assinatura aceitam o modelo: um nome
      errado aparece como falha da execução.
    Validado por teste (núcleo, API e motor) e no ambiente local. Não validado: nenhuma execução
    com harness real usando um modelo por função.
51. 2026-12-12: análise das paradas que já esperavam, pedida pelo dono ao ligar o coordenador em
    produção. Uma coordenação só é aberta quando a parada é registrada (decisão 45), então as
    paradas anteriores à ligação, ou cuja análise falhou, ficavam sem diagnóstico. A tela
    Coordenador, aba Recomendações, diz quantas são e oferece "Analisar as N paradas"
    (POST /api/v1/coordinator/waiting, permissão Coordenador; engine/waiting.go).
    - Cada uma vira uma coordenação comum, sob os mesmos tetos por demanda por dia e por hora; o
      que passa do teto por hora fica para um novo clique.
    - A coordenação fica marcada (waited, asked_by): não segura aviso (o da parada já saiu), o
      prazo conta do início da execução e não da fila, porque muitas entram de uma vez, e uma
      parada nova passa na frente delas.
    - Nada roda sem o clique: ligar o coordenador não dispara análise de parada antiga, porque
      cada análise é uma execução paga.
    - No modo que age, uma autorização ativa vale para essas paradas como para qualquer outra; a
      confirmação do botão diz isso.
    - Correção no mesmo dia, achada no primeiro pedido em produção (19 paradas, uma conta com o
      papel, uma análise por vez: 17 responderam e 2 falharam): a coordenação de uma melhoria com
      telas aprovadas falhava sempre com "telas da proposta sem a pasta da execução que as
      produziu", porque a demanda levava as telas e o pedido ao executor não dizia a pasta delas.
      A coordenação passa a receber as telas aprovadas em input/proposta-visual, como as etapas, e
      o prompt as lista. O dono escolheu entregar as telas em vez de rodar sem elas.
    - A conversa tinha o mesmo defeito, achado no mesmo dia quando o dono perguntou sobre uma
      melhoria com telas aprovadas e o turno ficou sem resposta, duas vezes: o pedido da conversa
      também passa a levar a pasta das telas, e o prompt dela as lista.
    Validado por teste (motor e API) e, até a confirmação, no ambiente local; a correção, por
    teste (motor e executor) e em produção no mesmo dia: as duas paradas que tinham falhado
    foram analisadas de novo e responderam. Os agentes receberam as telas e não as abriram; a
    leitura delas pelo coordenador segue sem exercício real.
52. 2026-12-12: decidir a recomendação na própria tela Coordenador, pedido pelo dono depois da
    primeira análise em produção (19 recomendações, todas "Sem decisão ainda"). Na aba
    Recomendações, cada parada que ainda espera uma pessoa ganha o menu "Decidir", e toda decisão
    tomada por ele abre em seguida o pedido de confirmação para virar autorização (decisão 49),
    com os produtos em que ela vale.
    - "Aceitar nesta demanda": a confirmação mostra o diagnóstico, a recomendação, o motivo, o
      texto que vai para a demanda e a confiança; a ação roda pelo catálogo, no nome e com a
      permissão de quem clica (POST …/coordination/accept). Desvio consciente da decisão 45: por
      este caminho a pessoa aplica também uma recomendação de julgamento (orientar, mais ciclos,
      provar ou decidir problema preexistente) como o coordenador a escreveu, sem editar. O
      botão "Aplicar recomendação" da página da demanda continua só para a classe segura, e a
      decisão só de pessoa nunca é aceita por aqui.
      Aceitar "provar no commit de destino" só pede a prova: ela não decide a parada, e a linha
      passa a dizer quem pediu e o estado dela.
    - "Aceitar nas N paradas com esta recomendação": as outras linhas mostradas com a mesma
      situação e a mesma ação. A pessoa confere a lista, desmarca o que não quer, e cada demanda
      recebe a recomendação escrita para ela.
    - "Sempre aplicar nesta situação": o diálogo da autorização, já preenchido.
    - "Rejeitar e sugerir outra ação": registra a recusa, o motivo e a ação que deveria ter
      vindo, entre as outras da mesma situação (outcome.suggested); a parada continua aberta. A
      autorização proposta é de modo "Perguntar" para a ação sugerida e pode levar junto uma
      segunda, de modo "Nunca", para a ação recusada (never_action). Sem sugestão, propõe só a
      de modo "Nunca".
    - O diálogo da autorização troca o produto único por uma caixa por produto e o botão
      "Selecionar todos os produtos". Todos marcados por quem tem a permissão Coordenador vale
      para todo produto, também os cadastrados depois; o responsável de produto marca só os
      dele. Nada vira regra sem "Confirmar autorização"; "Agora não" deixa só a decisão.
    - Para a regra orientar de fato a próxima análise, o prompt do coordenador passa a mandar
      seguir a autorização em vigor para o produto e a situação (politicas.json), salvo motivo
      contrário no dossiê, dito em recommendation.why. Antes ele só recebia as regras como
      contexto. O que roda sozinho continua decidido pelo controlador (modo, condições, tetos).
    - A linha traz do servidor tudo o que o menu e a confirmação mostram (menu em
      GET /api/v1/coordinator); o painel não decide nada.
    - Ajustes no mesmo dia, depois do primeiro uso em produção (11 recomendações aceitas pelo
      menu; o dono confirmou a autorização oferecida a cada aceite e ficou com 7, várias iguais;
      e as linhas já tratadas continuavam na lista como as outras):
      - cada linha diz em que pé está (state, state_label): "Aguarda decisão", "Em análise",
        "Prova em andamento", "Coordenador aplicando", "Decidida", "Recusada", "Feita pelo
        coordenador", "Substituída", "Encerrada" ou "Sem análise". As já tratadas ficam
        recolhidas atrás de "Mostrar as N já tratadas", e o número da aba conta só as que
        aguardam decisão. Enquanto uma prova roda a linha não tem menu;
      - uma autorização nova igual a uma em vigor (mesma situação, ação, modo, produtos, tipos e
        textos aprovados) é recusada: os limites se alteram na que existe. Depois de um aceite
        ou de uma recusa, a tela não oferece autorização quando uma em vigor já cobre o caso, e
        "Sempre aplicar nesta situação" abre a que existe para alterar.
    Validado por teste (motor, API e prompt) e num Chromium contra um controlador de teste com
    dados de exemplo, em 1440 e 390 px. Não validado: com harness real, se o coordenador passa
    a recomendar o que uma autorização "Perguntar" diz.
53. 2026-12-12: prova de problema preexistente que é o próprio limite de tempo, pedida pelo dono
    depois das primeiras provas em produção. Sete das oito provas pedidas repetiam a verificação
    "Navegação e API", que na demanda parou por não caber nos 20 min do cadastro; no commit de
    destino ela estoura o mesmo limite, e a prova lia isso como "não terminou" (inconclusiva):
    esse tipo de problema nunca seria provado.
    - A execução da prova que estoura o limite da própria verificação conta como a mesma falha
      quando essa verificação, na última vez em que rodou na demanda, também terminou pelo
      limite dela. Duas execuções assim provam o problema, como qualquer falha repetida.
    - Se o problema cita casos, eles precisam estar no que a verificação escreveu antes do
      limite; senão a execução continua inconclusiva.
    - Sem o estouro na demanda nada muda: tempo no destino continua inconclusivo, como VM
      travada, sessão perdida e falta de recurso.
    - O resultado de cada verificação passa a guardar se ela terminou pelo limite (timed_out);
      nos registros antigos vale o texto do limite na saída.
    - Risco aceito: carga da máquina pode causar o estouro nas duas execuções. A exigência do
      mesmo estouro na demanda e das duas execuções o reduz, e a decisão de ignorar continua
      registrada com a prova à vista.
    Validado por teste (motor). Não validado: uma prova real com estouro de limite.
54. 2026-12-12: demanda do tipo teste, pedida pelo dono. Pessoas desenvolvem um card do Azure
    DevOps fora da plataforma e precisam de ajuda só para testar: o Praxis sobe o ambiente na
    branch informada, confere se o que foi desenvolvido está coberto por testes, cria os testes
    que faltam a partir das alterações e roda todas as opções de teste cabíveis.
    - Decidido pelo dono: os testes que o Praxis cria são entregues **direto na branch do card**,
      por cima do commit testado, sem force e sem PR (as opções recusadas eram um PR para a
      branch do card e uma branch separada). É a única situação em que a plataforma escreve numa
      branch que não é dela, e só com arquivos de teste.
    - Tipo novo, `kind: "test"` (core/testkind.go), com o campo obrigatório `test_branch`: a
      branch do repositório do produto em que o card foi desenvolvido, diferente da branch de
      destino. O ID interno continua obrigatório, mas não nomeia branch nenhuma. Criada pelo
      painel, pela API e pela importação de cards (tipo Teste, com a branch por card). A triagem
      de cards e a demanda ligada continuam só com correção e melhoria: elas sempre desenvolvem.
    - Uma etapa só. A demanda espera no Backlog já na etapa de testes; não há análise,
      desenvolvimento, homologação nem PR. Basta um testador elegível (teamPossible).
    - Ao sair do Backlog (gitops.PrepareTest), a worktree nasce no commit atual da branch da
      pessoa, na branch local do controlador. O commit de referência (TargetSHA) é o ponto em que
      a branch saiu da branch de destino (merge-base): o snapshot da etapa tem esse commit como
      pai, então `git diff HEAD~1` mostra as alterações do card, as verificações com caminhos se
      aplicam ao que o card mudou e a orientação do repositório (.praxis) vem do destino. Branch
      inexistente ou sem alterações em relação ao destino falha com o motivo e deixa a demanda
      ainda editável, para corrigir a branch no pedido.
    - O testador (runner/prompts.go, testOnlyNote) levanta o que mudou, diz o que já está
      coberto, escreve os testes que faltam só nos padrões de teste do produto e executa tudo que
      cabe; as verificações obrigatórias rodam depois, como em qualquer demanda. Defeito no que a
      pessoa desenvolveu reprova o teste.
    - Aprovada (testador e verificações), o controlador publica os commits de teste na branch do
      card (gitops.PushTests) e a demanda termina **Concluída sem PR**, com o aviso novo
      test_done ("Teste de card concluído"). Sem teste novo a escrever, nada é publicado e a
      demanda termina do mesmo jeito, dizendo que já estava coberto. PushTests recusa qualquer
      arquivo fora dos padrões de teste, merge, commit não aprovado e branch fora do escopo.
    - Reprovada, a demanda para (falha) com os achados: não existe desenvolvimento automático,
      limite de ciclos nem impasse. A pessoa corrige na branch e retoma; os testes já escritos
      ficam só na worktree até uma aprovação.
    - A branch é lida de novo antes de cada rodada de testes e antes da publicação
      (gitops.SyncTest). Se recebeu commits, a rodada sobe (o cabeçalho mostra "Rodada N"), os
      testes já escritos são reaplicados por cima do commit novo (ou descartados, quando não se
      aplicam mais, para serem reescritos) e nada aprovado antes vale: testa de novo. Um push
      recusado porque a branch andou no meio também volta aos testes. Nunca há force.
    - Uma pessoa só pode encerrar um teste (Mover card vira "Encerrar o teste"), e encerrar não
      publica nada.
    - Decidido pelo agente: uma demanda de teste encerrada não prende o ID nem o card, e um teste
      novo pode usar o ID e o card de uma demanda já encerrada (PR aberto, concluída), porque
      testar o que foi entregue e testar de novo depois de mais alterações é o uso do tipo
      (core.Holds). Um teste ainda no fluxo prende os dois como qualquer demanda. A mensagem do
      commit publicado é "Testes do card <ID>: <título>", com o autor da plataforma.
    Validado (docs/VALIDACAO.md) por teste (núcleo, git, motor, prompt e API) e no ambiente
    local (formulários e página no painel). Não validado: nenhuma demanda de teste com harness
    real, nem o push numa branch de um Azure DevOps real (políticas de branch que exigem PR
    recusam o push, e a demanda para com o erro do provedor); a tabela de importação de cards no
    navegador contra um Azure real.
55. 2026-12-12: coordenador ativo (plano em docs/COORDENADOR-ATIVO.md), pedido pelo dono do
    projeto depois da análise da produção de 12/12: o coordenador diagnosticava bem e destravava
    pouco (nenhuma ação sozinho, 14 paradas sem análise por falta de conta, 31% das paradas
    sendo a segunda ou mais da mesma causa na demanda). O dono pediu um coordenador capaz de
    operar o Praxis, de desistir quando não há o que fazer e de entregar com ressalva o que a
    plataforma não consegue comprovar, e mandou implementar todas as fases do plano, uma de cada
    vez. As decisões da seção 10 do plano foram tomadas pelo coordenador da implementação com o
    que o plano recomenda e ficam para a conferência do dono; nada novo age sozinho sem ser
    ligado por uma pessoa. Cada parte abaixo entra quando está implementada e conferida.
    - Fase A, primeira parte: contas e implantação.
      - Limite de uso (engine/accounts.go, usageLimit e usageWindows): a pausa da conta vai até o
        reset da janela que recusou (status rejected ou uso cheio), nunca até o de uma janela que
        ainda permite. O erro real traz a janela de 5 horas recusada e a de 7 dias permitida, e
        o aviso da semana (rate_limit_info com allowed_warning) vinha no mesmo texto: a leitura
        antiga, sem reconhecer a janela recusada num fim de log cortado, ficava com o reset mais
        tardio e pausava as contas até o dia seguinte. Sem saber qual janela recusou, vale o
        reset futuro mais próximo; depois o "try again in"; sem nada, os 15 min de antes.
        usageUntil não mudou.
      - Dreno para implantação (engine/drain.go): o controlador para de começar trabalho
        (etapas, coordenações, triagens e leitura dos quadros, provas, turnos de conversa,
        escritas nos cards, VM de espera) e espera o que roda terminar, no máximo pela espera
        pedida (1 min a 24 h). O estado das demandas não muda: a fila fica como está. A API
        continua respondendo e o painel avisa em todas as páginas. POST e DELETE
        /api/v1/system/drain (permissão dos limites de execução), GET /api/v1/system com o campo
        drain, e o subcomando `praxis drain [-espera 2h] [-sair] [-cancelar]`, que lê a chave só
        de PRAXIS_TOKEN.
      - Decidido pelo agente: o dreno não usa sinal (SIGTERM já quer dizer "pare agora" e o
        stop_grace_period mataria a espera). No Docker o controlador não se encerra sozinho,
        porque o restart o traria de volta com a imagem antiga: scripts/start.sh --dreno
        constrói as imagens, drena pelo container em execução e só então recria o controlador
        (start.ps1 -Dreno faz o mesmo). `-sair` é para a execução nativa: o controlador se
        encerra ao esvaziar ou ao vencer a espera, e o que ainda roda é recuperado no próximo
        início, como em qualquer parada. A primeira atualização para esta versão não drena: o
        binário antigo não conhece o subcomando, o script para sem trocar o container.
    - Fase A, segunda parte: impressão da causa e registro de tentativas (seção 3.3 do plano).
      - core.PrintStop (core/stopprint.go) calcula em código, nunca por modelo, a impressão da
        causa de uma parada: situação, etapa de onde a parada veio e o que falhou, normalizado
        (verificações que falharam ou estouraram o tempo, regra que o parecer quebrou, classe do
        erro sem números, ids, hashes, datas, durações, URLs e caminhos). O texto que um agente
        escreveu nunca entra. A função é pura: a parada de agora, a reconstrução pelos eventos e
        a reprodução sobre eventos exportados usam o mesmo código.
      - Toda parada grava a impressão no registro da demanda (documento cause_ledger, um por
        demanda), em qualquer modo do coordenador e abra ou não uma coordenação. Limite de uso e
        credencial recusada não são causa e ficam fora. Toda ação aplicada a uma demanda parada
        (pessoa na tela, conversa, aviso, autorização) vira uma tentativa ligada à parada, com a
        ação, o que define a estratégia, quem e por onde. Quando a mesma impressão volta, as
        tentativas anteriores ficam marcadas com "a causa voltou depois".
      - Muda a regra da decisão 49: a repetição deixa de ser "a mesma situação no mesmo commit"
        e passa a ser a ocorrência da mesma causa na demanda inteira, em qualquer commit. Na
        terceira ocorrência o coordenador deixa de agir sozinho naquela causa (loopRepeats
        continua 3). As saídas da seção 3.4 do plano entram na fase C.
      - Demandas antigas têm o registro reconstruído dos eventos na primeira vez em que ele é
        preciso (paradas sempre; tentativas quando o evento da ação permite), marcado como
        reconstruído.
      - O coordenador recebe o histórico da causa na entrada da análise (qual ocorrência é e o
        que já foi tentado) e uma regra a mais: depois que a causa voltou, repetir a mesma ação
        exige dizer por que desta vez terminaria diferente. O schema da resposta não mudou.
      - GET /api/v1/demands/{id}/attempts, a causa no detalhe da demanda e o bloco "Mesma causa"
        na página, a partir da segunda ocorrência.
      - Decidido pelo agente: o código de saída faz parte da causa de uma falha de
        infraestrutura (1 e 137 são causas diferentes); a execução de testes passa a ser gravada
        antes do retrabalho, para as verificações que falharam entrarem na impressão de um limite
        de ciclos; um problema preexistente é identificado pelo conjunto de verificações que ele
        faz falhar, então conjuntos diferentes são causas diferentes.
    - Fase A, terceira parte: fila durável, reconciliador, resposta por regra e saúde (seção
      3.8 do plano).
      - Fila durável (engine/coordinator.go): uma coordenação na fila não falha mais por falta
        de conta. Ela espera enquanto a parada for a atual e o coordenador estiver ligado. O
        limite de minutos passa a contar do início da execução, não da parada. O aviso retido
        continua saindo depois de NoticeHold.
      - Nova tentativa: execução que termina com erro do harness, estoura o tempo ou devolve
        resposta fora das regras volta para a fila com espera de 2 e depois 10 min; a terceira
        falha encerra a coordenação como falha. As tentativas e os motivos ficam no documento
        (Tries, Failures, NotBefore) e sobrevivem ao reinício. Credencial recusada e limite de
        uso continuam devolvendo à fila sem contar tentativa. As três execuções contam como uma
        coordenação nos tetos.
      - Reconciliador (engine/health.go), em código e sem modelo: a cada 3 min procura paradas
        das últimas 24 h cuja parada atual não tem coordenação na fila, rodando, respondida ou
        falha, e abre a análise pelo mesmo caminho de sempre (modo, conta e tetos valem). Quando
        não falta nada, custa uma consulta. Não roda durante o dreno.
      - Resposta por regra (engine/proof.go, core/ruleanswer.go): quando a prova no commit de
        destino confirma todos os problemas preexistentes pendentes, o controlador escreve a
        resposta da coordenação ele mesmo, sem modelo e sem conta: recomenda ignorar cada item,
        com confiança alta e causa "unknown". O documento fica marcado (Rule: proof_confirmed) e
        segue o caminho de qualquer resposta. A regra da decisão 49 não muda: ele só age no modo
        "Age com autorização" e com autorização gravada por pessoa que cubra a situação e a ação.
        Prova instável, inconclusiva, impossível ou parcial continua indo para o agente.
      - Saúde (GET /api/v1/coordinator, campo health, e o bloco "Saúde do coordenador" no topo da
        página): quem responde, última análise, fila, paradas que esperam e há quanto tempo, o
        motivo em palavras, o estado de cada conta com o papel e o alerta.
      - Alerta: parada esperando análise há mais de 15 min gera um evento coordinator_late (em
        Novidades para quem gerencia o coordenador) e um aviso no webhook da instalação, uma vez
        por episódio e de novo depois de 6 h enquanto durar. O episódio é gravado, então um
        reinício não repete o aviso. Não dispara durante o dreno.
      - Decidido pelo agente: o reinício que corta uma execução conta como uma das três
        tentativas (proteção contra execução que derruba o controlador); o reconciliador só olha
        paradas das últimas 24 h, as mais antigas ficam com o botão "Analisar as N paradas";
        parada de demanda que bateu o teto do dia recebe uma coordenação falha sem execução, que
        explica o motivo na página e não conta em teto; respostas por regra e falhas sem execução
        não contam nos tetos e ficam numa coluna à parte na tabela de concordância; o limiar do
        alerta é constante (15 min), sem aviso no aparelho.
      - Limite conhecido: Novidades só existe para usuário com login. Quem administra por chave
        de acesso vê o alerta só na página Coordenador e no webhook da instalação, se houver.
    - Fase B, primeira parte: cliente do modelo (seção 3.1 do plano).
      - Pacote internal/llm: cliente HTTP da API de chat da OpenRouter (compatível com OpenAI),
        só com a biblioteca padrão, com chamada de ferramentas, saída com schema e streaming. O
        pacote internal/llm/llmtest é o servidor de modelo falso dos testes; nenhum teste chama
        o serviço real.
      - Variáveis: PRAXIS_OPENROUTER_API_KEY, _MODEL, _FALLBACK_MODELS, _BASE_URL,
        _REASONING_EFFORT, _ZDR e _PROVIDERS. Cada uma aceita também o nome sem o prefixo
        PRAXIS_ (OPENROUTER_API_KEY etc.). Sem chave, tudo roda como antes. Chave sem modelo ou
        valor inválido impede a partida, com erro que nomeia a variável e nunca repete o valor.
        A chave é segredo: sai do ambiente do processo depois de lida e não aparece em log,
        evento nem erro.
      - Todo pedido leva provider.require_parameters, data_collection "deny" e, salvo desligado,
        zdr (sem retenção de dados). Nunca envia parallel_tool_calls nem max_completion_tokens.
      - Regra medida com o modelo real em 2026-12-12 e imposta pelo cliente: ferramentas e schema
        de resposta não vão no mesmo pedido enquanto o modelo ainda pode chamar ferramentas. Com
        os dois juntos o modelo repetiu a mesma chamada depois do resultado, 5 vezes em 5. Quem
        usa o cliente faz a fase de ferramentas sem schema e depois um pedido final só com o
        schema.
      - Falha temporária (limite de pedidos, provedor fora, tempo esgotado, resposta vazia) é
        repetida uma vez dentro do cliente. Chave recusada, créditos, pedido inválido e "nenhum
        provedor" voltam na hora, com o motivo em palavras para a tela. Redirecionamento nunca é
        seguido, para o cabeçalho de autorização não ir a outro servidor.
      - Página Coordenador: linha "Modelo" na saúde e o botão "Testar o modelo" (POST
        /api/v1/coordinator/model/test, permissão de gerenciar o coordenador), que faz um pedido
        mínimo e mostra modelo, provedor, tempo e custo, ou o motivo da falha.
    - Fase B, segunda parte: o modelo analisa as paradas (seções 3.1 e 3.2 do plano).
      - Com modelo configurado, a parada é analisada pelo modelo dentro do controlador, sem
        conta de agente e sem container (engine/coordmodel.go). A resposta é a mesma de um
        agente (core.CoordinationAnswer) e segue o mesmo caminho: validação, máscara,
        autorizações, eventos, pergunta e aviso. As contas de agente viram reserva. Sem modelo
        configurado, nada muda.
      - Registro único de ferramentas (engine/tools.go), que a conversa e o endpoint MCP vão
        reusar: ler_demanda, listar_eventos, listar_execucoes, ler_execucao, ler_log,
        listar_paradas, ler_tentativas, ler_produto, listar_contas, ler_fila,
        listar_autorizacoes e buscar_mesma_causa. Todas só leem. O coordenador lê só a demanda da
        parada. Cada resultado é JSON, limitado a 16 KiB e mascarado como o dossiê. Erro de
        argumento volta como texto para o modelo, nunca encerra a análise.
      - Vai para o provedor: texto de cards, eventos, pareceres e fim de log, mascarados. Nunca
        vai: código-fonte, change.patch, auth/, credenciais e valores do ambiente de teste.
      - A análise tem duas fases, pela regra da primeira parte: leitura com ferramentas (até 12
        consultas e 10 pedidos) e um pedido final com o schema. Resposta fora das regras ganha um
        pedido de reparo; a segunda recusa segue o caminho da resposta recusada de um agente.
        Limite de 3 min por análise e no máximo 4 ao mesmo tempo, fora do limite de execuções.
      - O modelo só recomenda até uma pessoa ligar "O modelo pode agir com autorização"
        (coordinator_model_acts, desligado por padrão). Desligado, a resposta do modelo nunca
        vira ação, mesmo no modo "Age com autorização" com autorização que cubra. Ligado, vale a
        regra da decisão 49, sem mudança. A resposta por regra não depende dessa chave.
      - Configurações novas: quem responde (coordinator_answerer: modelo com as contas de
        reserva, ou só contas) e teto de gasto por dia (coordinator_model_daily_cost, padrão
        US$ 5; 0 desliga o modelo). O uso fica registrado por dia (pedidos, tokens e custo).
      - Falhas: a temporária manda a mesma análise para uma conta de agente, se houver, senão
        entra nas novas tentativas da fila; chave recusada, créditos e "nenhum provedor" marcam
        o modelo como indisponível por 10 min, sem contar tentativa da parada, com um evento ao
        cair e outro ao voltar.
      - Tela: seção "Modelo do coordenador" nas configurações, saúde com quem responde, gasto do
        dia e indisponibilidade, e a tabela de concordância separada por quem respondeu (agente,
        modelo, regra), que é a base para decidir ligar a chave.
      - Decidido pelo agente: o teto de gasto é conferido só antes de começar uma análise; a
        coordenação é aberta mesmo com o modelo indisponível ou no teto, e espera.
      - Desvio do plano: não há reprocessamento das paradas já decididas. O dossiê de uma parada
        passada não pode ser refeito com fidelidade (a demanda guarda só o estado atual). A
        comparação com as decisões de pessoas vem da tabela de concordância por quem respondeu e
        do botão "Analisar as N paradas", que já existia.
    - Fase B, terceira parte: análise de código por encomenda (seção 3.2 do plano).
      - Ferramenta analisar_codigo (engine/codeask.go, runner/codequestion.go): o modelo faz uma
        pergunta objetiva sobre o código; o controlador aloca uma conta com o papel de
        coordenação, que lê o código no commit candidato, só leitura, como a coordenação por
        agente sempre fez, e a resposta volta ao modelo, que conclui a análise. É o único caminho
        caro, com tetos próprios: uma por análise e coordinator_code_per_hour por hora na
        instalação (padrão 6; 0 desliga).
      - A ferramenta só é oferecida quando existe conta habilitada com o papel, a demanda tem
        commit candidato e repositório, e o teto da hora não foi atingido. Enquanto espera, o
        limite de 3 min da análise do modelo não conta; a conta precisa começar em até 10 min e a
        execução tem o limite de minutos do coordenador.
      - A encomenda nunca faz a coordenação falhar: sem conta a tempo, com erro do harness,
        tempo esgotado ou resposta fora do schema, o modelo recebe o motivo e conclui sem ela. O
        dreno responde na hora as que não começaram. O reinício fecha a encomenda e devolve a
        coordenação à fila, contando tentativa.
      - O agente recebe a ordem de não colar código: cita arquivo e linha e descreve. Blocos de
        código que vierem na resposta são retirados antes de ela ir ao provedor do modelo.
      - Caminhos da instalação não vão ao provedor (engine/scrub.go): a pasta de dados vira
        <dados> e a pasta pessoal do usuário do processo vira <pasta-pessoal>, em todo texto
        enviado ao modelo. Motivo: num teste real, o erro de um git clone levou o caminho da
        pasta de dados, com o nome do usuário do sistema.
      - Fim da leitura: o modelo responde só "PRONTO" quando leu o que precisa, e a resposta
        completa vem no pedido final. Antes ele escrevia a análise duas vezes.
      - Corrigido no dossiê do agente: o texto era cortado antes de ser mascarado, e um corte no
        meio de um segredo deixava parte dele passar. Agora mascara antes de cortar e mascara a
        borda do corte.
    - Fase C, primeira parte: entrega com ressalva (seção 3.5 do plano). É a única exceção nova
      à regra de publicação, e só vale para critério declarado e aceito item a item.
      - Declaração: desenvolvimento, testes e homologação podem declarar no parecer critérios de
        aceite que a plataforma não tem como verificar (core/unverifiable.go). Cada item traz o
        critério, o que falta (lista fechada: periférico físico, aparelho, certificado ou
        credencial, sistema externo, dado de produção), o que foi tentado e o que foi comprovado.
        Até 10 itens; acima do limite o parecer é recusado, nunca cortado.
      - Parada própria: status unverifiable_pending e situação unverifiable. A demanda para até
        alguém decidir cada item: aceitar sem verificação nesta plataforma, ou insistir, com
        orientação obrigatória do caminho a tentar. A etapa que declarou roda de novo. Critério
        já aceito não para a demanda outra vez.
      - O que não muda: verificações obrigatórias, portões e independência das etapas. A etapa
        só deixa de reprovar pelo critério aceito; o resto decide como sempre.
      - Publicação: com item aceito, o PR/MR sai em rascunho (GitHub draft, Azure isDraft, GitLab
        "Draft:"), com o título prefixado "[Conferência humana]" e uma seção no topo do corpo
        com cada critério, o que falta e o que foi comprovado. Se o repositório recusar rascunho,
        sai PR normal com a mesma marca. A demanda leva a marca no quadro, na lista e na página,
        e o aviso é human_check, no lugar de pr_open.
      - Card de origem: com a escrita no card ligada no produto, o card recebe a tag "Praxis:
        conferência humana" e um comentário com os critérios. Só Azure DevOps. Demanda sem
        vínculo com o card é achada pelo número (ref) no projeto do produto; se não achar,
        registra evento e segue. Com a escrita desligada, só a demanda e o PR levam a marca.
      - Coordenador: a ação decide_unverifiable é de julgamento. Ele a recomenda item a item e
        só age em modo automático, com autorização de uma pessoa (decisão 49), confiança alta e
        commit próprio na demanda. A conversa não oferece essa ação.
      - Precedência: parecer que declara problema preexistente e critério não verificável segue
        pelo preexistente primeiro.
    - Fase C, segunda parte: desistência e pergunta a uma pessoa (seções 3.6 e 3.7 do plano).
      - Desistência: ação give_up e status given_up ("Encerrada sem conclusão"). A demanda sai
        da fila e vai para as encerradas, com a marca "Praxis não concluiu". Se tem commits, o
        branch é publicado sem PR; falha na publicação entra no relatório e não desfaz o
        encerramento. O relatório é montado pelo controlador a partir do registro de tentativas
        (causa, número de paradas, cada tentativa, motivo, branch, o que uma pessoa precisa
        fazer), nunca de texto livre do modelo.
      - Quem desiste: uma pessoa com demands.operate, em qualquer parada. O coordenador só em
        modo automático, com autorização de uma pessoa (decisão 49), e com três condições
        conferidas em código antes de agir e antes de aceitar a recomendação: a mesma causa
        parou a demanda pelo menos N vezes; pelo menos duas tentativas diferentes foram feitas
        para ela e a causa voltou; não há critério não verificável esperando decisão (aí a saída
        certa é a entrega com ressalva).
      - Reabertura: ação reopen, só de pessoa (demands.decide), com orientação obrigatória. A
        demanda volta à etapa e ao ciclo em que parou; o registro de tentativas continua a
        contar.
      - Card de origem: tag "Praxis: não concluiu" e comentário com o relatório, pelo mesmo
        mecanismo da conferência humana (Demand.CardNotes). A reabertura só comenta; a tag fica.
      - Pergunta a uma pessoa: ação ask_person, segura. Grava a pergunta objetiva do coordenador
        na pergunta da parada, mostrada antes do texto genérico, e reinicia a escada da decisão
        46. Produto sem responsável: vai para quem administra o coordenador, com o pedido de
        definir o responsável.
      - Resposta em palavras: a pessoa responde na própria pergunta. A resposta não move a
        demanda; abre na hora uma nova análise da parada, que recebe a pergunta e a resposta. Os
        botões da parada continuam valendo.
      - As duas saídas não são oferecidas nas situações que só uma pessoa decide, nem pela
        conversa.
      - Classe de causa nova: product_registry ("cadastro do produto"). Motivo: o modelo
        respondia "causa não identificada" em parada por endereço de repositório errado.
      - O modelo cita a evidência em palavras (o evento e a data, a execução e a etapa), nunca
        por nome de arquivo, de ferramenta ou de campo.
    - Fase C, terceira parte: escada da causa, rota de escalonamento e modelos de orientação
      (seção 3.4 do plano). A escada só tira opções do coordenador; nunca bloqueia os botões de
      uma pessoa nem deixa o coordenador fazer mais.
      - Tentativas por causa: número do produto (attempts_per_cause, 2 a 5, padrão 3). Vale para
        a escada, para a regra de repetição da decisão 49 e para as condições da desistência.
      - Escada, conferida em código para toda resposta do coordenador (core/ladder.go): na
        primeira parada por uma causa, como antes. Da segunda em diante, um caminho já tentado
        para aquela causa é recusado. Na última tentativa, só as saídas: perguntar a uma pessoa,
        encerrar sem conclusão, decidir os critérios não verificáveis ou nenhuma ação.
      - Caminho repetido: o modelo recebe um pedido de outro caminho na mesma conversa, uma vez;
        a resposta de um agente é gravada sem a recomendação. Se repetir de novo, a análise fica
        "sem recomendação" e a decisão é de uma pessoa. Resposta recusada nunca age sozinha.
      - Caminho diferente pela causa-raiz: código da demanda ou pedido pouco claro podem trocar
        a rota; ambiente, dado compartilhado, suíte e limite da plataforma nunca trocam a rota
        (outro modelo não conserta ambiente); cadastro do produto pede uma pessoa antes de
        qualquer desistência.
      - Estratégias de orientação: lista fechada de sete nomes (dividir em fases, rodar só os
        testes da demanda, trocar a abordagem, isolar o dado de teste, simular o que falta,
        reduzir ao essencial, outra). O coordenador informa a estratégia ao orientar ou dar
        ciclos; duas orientações se distinguem pela estratégia, e não pelas palavras.
      - Autorização por estratégia e modelo de texto: a autorização de orientar deixa de exigir
        texto idêntico. Ela nomeia a estratégia (ou qualquer uma) e pode ter um modelo com
        campos que o controlador preenche na hora ({verificacao}, {limite}, {ciclo}, {etapa},
        {casos}). Autorização antiga, de texto exato, continua valendo.
      - Rota de escalonamento: por produto, para análise e desenvolvimento, uma lista ordenada
        de até 5 degraus de harness e modelo. A demanda guarda o degrau e o modelo da etapa
        (stage_model, route_rung). Testes e homologação não têm rota, porque ainda não se sabe
        qual harness está calibrado nelas.
      - Ação next_route ("Trocar a rota"), segura, demands.decide: leva a etapa ao próximo
        degrau com conta ativa e retoma. Depois da troca, o sorteio não prefere a conta que já
        fez a etapa. O mesmo harness e modelo não se repete para a mesma causa. O nome do
        modelo é texto livre: as contas não têm lista de modelos para conferir.
      - Limite conhecido: com 2 tentativas por causa, a desistência ainda exige duas tentativas
        diferentes que não resolveram, e na prática só fica disponível da terceira parada em
        diante.
    - Fase D, primeira parte: nível de confiança por produto (seção 3.9 do plano). É a segunda
      forma de o coordenador agir sozinho, ao lado da autorização por situação da decisão 49.
      - Três níveis por produto (core/trust.go): "Observa" (nunca age, mesmo com autorização),
        "Com autorização" (a regra da decisão 49, sem mudança) e "Confiança plena" (usa as ações
        seguras e de julgamento, a troca de rota e as saídas sem autorização por situação,
        dentro dos tetos).
      - Produto sem nível gravado se comporta como "Com autorização". O plano previa "Observa"
        como padrão; ficou assim para nenhuma instalação mudar de comportamento ao atualizar.
      - Quem muda o nível: quem administra o coordenador, em qualquer produto, e o responsável e
        o reserva, no próprio. Ligar a confiança plena exige confirmação explícita, com a lista
        do que o coordenador passa a fazer, do que nunca faz e dos tetos. Fica gravado quem
        ligou e quando.
      - O que a confiança plena não dispensa, tudo conferido em código antes da ação: modo
        automático na instalação e a chave "o modelo pode agir" para resposta do modelo;
        decisões só de pessoa; autorização "nunca" e "perguntar"; a escada e a resposta
        recusada por ela; as conferências de evidência (ignorar só com prova no destino,
        condições das saídas); confiança alta para julgamento e saídas, média para ação segura.
        Nível alterado entre o diagnóstico e a ação: a ação não roda.
      - Tetos por produto, contados de fatos gravados: ciclos por demanda (6), ações do
        coordenador por demanda (8), horas de execução por demanda (12), trocas de rota por dia
        (10) e ações por dia (50). No teto de ciclos ou de horas sobram as saídas; no de ações
        nada mais age sozinho; o de trocas de rota só impede trocar a rota sozinho. Teto
        atingido não abre pergunta de autorização.
      - Simulação: toda análise em que o coordenador não agiu grava se a confiança plena teria
        agido e por quê. A tela Coordenador mostra, por produto e nos últimos 7 dias, quantas
        vezes ele agiu, quantas teria agido e o que as pessoas decidiram nesses casos. É a
        medida para decidir ligar o nível.
      - Cada ação sozinha leva no evento o diagnóstico, a evidência, o fundamento (qual
        autorização, ou a confiança plena e quem a ligou) e os contadores dos tetos.
      - Resposta do modelo: o controlador preenche o identificador da demanda. Antes o modelo
        copiava, e um provedor o devolveu truncado.
    - Fase D, segunda parte: causa recorrente, propostas de ajuste do cadastro, eventos
      derivados e prazo de espera por pessoa (seções 3.7 e 3.8 do plano).
      - Causa recorrente (core/registry.go, engine/recurring.go): a mesma impressão da causa em
        3 demandas diferentes do mesmo produto em 24 h vira um item só, contado em código, com
        um aviso a quem administra o coordenador. Substitui a lista que agrupava pelo texto do
        modelo. As análises seguintes recebem o item, com a ordem de não repetir o diagnóstico.
        O item fecha sozinho depois de 7 dias sem parada nova.
      - Uma pergunta por causa recorrente: enquanto há pergunta aberta a uma pessoa sobre a
        causa, nova pergunta do coordenador em outra demanda do item é recusada, como um caminho
        repetido da escada. A resposta fica no item, entra nas análises seguintes e reabre a
        análise das outras paradas em espera (até 5). Pessoa nunca é bloqueada.
      - Propostas de ajuste do cadastro: lista fechada (subir o limite de tempo de uma
        verificação, declarar recurso compartilhado, definir o responsável). O coordenador só
        propõe: ferramenta propor_ajuste_cadastro para o modelo, campo da resposta para o
        agente. O controlador confere a proposta e mostra as durações que ele mesmo gravou, não
        as que o modelo citou.
      - Proposta por regra, sem modelo: verificação que estourou o tempo em pelo menos 3
        execuções, uma no commit de destino quando há prova, gera a proposta de limite com a
        maior duração mais 20%, arredondada para o minuto.
      - O cadastro só muda pelo clique de uma pessoa com permissão no produto, em qualquer nível
        de confiança. Decisão do dono: sempre por clique.
      - Eventos derivados (engine/reevaluate.go), em fila durável e sem chamar o modelo:
        autorização criada ou alterada e nível de confiança alterado refazem a decisão de agir
        sobre a resposta já gravada das paradas em espera, com as mesmas conferências de uma
        resposta nova; só para resposta de até 24 h, de parada que ninguém decidiu.
      - Cadastro alterado: as paradas daquela verificação são respondidas por regra,
        recomendando aplicar os limites do cadastro, e seguem a decisão de agir normal. Limite
        que mudou conta como caminho novo na escada. Conta que volta faz a fila da coordenação
        ser olhada na hora.
      - Prazo de espera por pessoa (core/waitdeadline.go): por produto, em dias úteis,
        desligado por padrão. Avisa o responsável na metade e um dia útil antes; no fim, encerra
        a demanda sem conclusão por regra, dizendo quanto esperou e o quê. Não vale para demanda
        com PR aberto. Reinicia quando uma pessoa age na demanda ou responde a pergunta. É
        reversível pela reabertura.
      - O prazo acompanha o cadastro no tick seguinte: ligar cobre as paradas que já esperavam;
        mudar o número recalcula sem avisos retroativos; se o novo fim já passou, a demanda
        ganha um dia útil e um aviso, em vez de ser encerrada na hora; desligar limpa tudo.
    - Fase E, primeira parte: conversa respondida pelo modelo, com streaming (seção 6 do plano).
      - Quem responde (engine/chatmodel.go): com o modelo configurado, o turno da conversa é
        respondido por ele, sem conta de agente e sem ocupar vaga de execução. A configuração
        "Quem responde a conversa" volta às contas com o papel Conversa. Sem modelo, nada muda.
      - Mesmo laço e mesmo registro de ferramentas do coordenador: fase de ferramentas sem
        schema, palavra PRONTO, resposta final em pedido separado. As ferramentas de leitura
        valem só para o que a pessoa pode ler. A demanda é resolvida em código, pelo id ou pela
        referência que as pessoas veem.
      - A conversa nunca faz mais do que a pessoa faria pelos botões. executar_acao roda uma
        ação segura no nome da pessoa, só na demanda da conversa ou numa citada naquela
        pergunta, com a permissão dela, até 3 por turno. O evento diz "<pessoa>, pela conversa".
        sugerir_acao vira botão para as ações de julgamento. Não conta como ação do coordenador:
        sem uso de autorização e sem tetos de confiança.
      - Fora da conversa, como antes: as duas saídas, reabrir, decidir o que a plataforma não
        verifica, trocar a rota e mudar o cadastro. O modelo aponta a página da demanda.
      - Menção: além de "#1886", "card 1886" e "demanda 1886", vale "#<referência>" quando é
        exatamente a referência de uma demanda que a pessoa pode ler, com letras ou hífen.
      - Fatos do turno: antes da resposta final, o controlador entrega ao modelo o que foi
        executado, o que foi recusado e os botões criados; ele só pode afirmar o que está ali.
        Um teste real mostrou o modelo dizendo que sugeriu um botão que não existia.
      - Streaming: a conversa é a segunda exceção ao polling da decisão 13, depois da página da
        demanda (decisão 30), com os mesmos prazos daquele fluxo. GET /api/v1/chat/stream/{id}
        (SSE, só o dono) manda a atividade, o texto conforme chega e a mensagem final; aberto
        antes da primeira pergunta, espera por ela. O painel cai na leitura a cada 2 s quando o
        fluxo falha. O caminho /chat/{id}/stream conflita com /chat/audit/{id} no roteador.
      - Falha do provedor ou resposta fora das regras: o turno passa para uma conta com o
        papel Conversa, se houver. Turno que já executou uma ação não é refeito depois de um
        reinício, para a ação não rodar duas vezes.
      - Gasto da conversa: no mesmo teto diário do coordenador, mostrado separado na saúde.
      - Provedores excluídos: PRAXIS_OPENROUTER_IGNORE_PROVIDERS vai em provider.ignore. Existe
        porque um provedor do modelo de teste devolve texto com pedaços faltando, com e sem
        streaming, e o controlador não tem como detectar isso em texto livre.
      - Encomenda de análise de código feita pela conversa: mesma execução só de leitura, com
        abertura própria no prompt, no mesmo teto por hora da coordenação.
    - Fase E, segunda parte: endpoint MCP para clientes externos (seção 6 do plano).
      - POST /mcp no mesmo listener, desligado por padrão (mcp_enabled): desligado, o endereço
        responde 404. Quem gerencia integrações liga na página Integrações, que mostra o
        endereço, a configuração para o cliente com um marcador no lugar da chave e as últimas
        50 chamadas.
      - Protocolo escrito à mão, sem dependência nova, sem sessão e sem fluxo aberto pelo
        servidor. Versões aceitas: 2026-07-28 (sem initialize, com server/discover e a versão
        em cada pedido) e 2025-11-25 e 2025-06-18 (com initialize). A 2025-03-26 é recusada
        porque permitia lotes; pedido sem o cabeçalho de versão cairia nela e também é recusado.
      - Acesso: só chave de acesso (Bearer), nunca o cookie de sessão. Origem de navegador
        estranha recebe 403; sem cabeçalhos de CORS. Corpo de até 1 MiB.
      - Ferramentas: as de leitura do registro, com o que a chave pode ler, e uma de ação.
        Ficam de fora sugerir_acao, propor_ajuste_cadastro e analisar_codigo; a análise de
        código se pede pela conversa, porque um pedido sem sessão não tem onde guardá-la.
      - executar_acao cobre exatamente as ações que a conversa oferece. As seguras rodam com a
        permissão do papel da chave; as de julgamento só com a permissão e confirmar: true, e
        sem ele a resposta diz o que a ação faria. Saídas, reabrir, trocar a rota, aprovar
        proposta e mudar o cadastro não estão no endpoint. O evento diz "<chave>, por MCP". Não
        conta como ação do coordenador.
      - Limites por chave: 120 chamadas e 10 ações por minuto. Cada chamada vira o evento
        mcp_call (chave, ferramenta, demanda, resultado), sem o texto dos argumentos.
      - Ferramentas de leitura para pessoa ou chave seguem a rota REST do mesmo dado, no
        registro, então vale também para a conversa. Um teste real mostrou listar_autorizacoes
        entregando a uma chave do papel Leitor o que GET /policies nega.
        - listar_autorizacoes: só para quem administra o coordenador ou é responsável por um
          produto, que vê só as dos produtos dele.
        - ler_produto: sem a permissão de produtos, devolve o cadastro congelado na demanda.
        - buscar_mesma_causa: sem permissão de produtos ou do coordenador, só a causa
          recorrente da parada atual.
        - ler_log: para pessoa ou chave, o mesmo trecho que o dossiê da demanda já entrega.
      - Pendente de decisão do dono: GET /demands/{id}/dossier e a conversa respondida por
        conta de agente continuam entregando autorizações, contas e fila a qualquer
        autenticado. São anteriores a esta fase e não foram alterados.
56. 2026-12-13: telas que se atualizam sozinhas não fecham o que está aberto, relatado pelo dono
    em produção. Na seção Modo do Coordenador, um bloco expandido se fechava em segundos: fora
    do quadro, das listas e da página da demanda, a atualização a cada 5 s redesenhava a tela
    inteira, o que fechava os blocos e trazia de volta os valores salvos por cima do que tinha
    sido alterado e ainda não salvo. O defeito é anterior à decisão 55.
    - A tela que já está aberta é redesenhada no lugar: blocos abertos, rolagem e foco ficam,
      como na página da demanda (decisão 30). Uma tela que não estava aberta nasce do topo.
    - A atualização por tempo espera enquanto um formulário da tela tem alteração não salva.
      Salvar redesenha na hora e ela volta.
    - Risco aceito: com uma alteração não salva esquecida, a tela fica parada até salvar ou
      recarregar. Uma ação na mesma tela ainda redesenha e descarta a alteração, como antes.
    Validado no painel de uma instalação de teste. Não validado: produção.
57. 2026-12-13: validação da franquia de uma conta sem cota, pedida pelo dono. A conta que bate no
    limite de uso fica em pausa até a hora que o provedor informou (decisões 44 e 55), e isso
    continua certo. Mas quem administra a conta pode devolver o uso antes (resetar a franquia,
    comprar créditos) e o controlador não tinha como saber: a conta ficava parada à toa.
    - Botão "Validar franquia" no cartão da conta em pausa, em Agentes e em Equipe (permissão de
      gerenciar agentes). POST /api/v1/agents/{id}/quota/check só registra o pedido (202); a
      rodada seguinte da fila faz a validação (engine/quota.go).
    - A validação é uma execução mínima do harness (runner/probe.go: prompt e schema próprios,
      parecer que ninguém valida), em container Linux com a imagem da plataforma, com a credencial
      da conta e uma vez para cada modelo que ela usa nos seus papéis. É o mesmo caminho de uma
      etapa: o que o provedor responde a ela é o que responderia a uma etapa.
    - Resultado: aceita, a pausa acaba na hora; ainda recusada por limite de uso, a pausa vai até
      a hora que o provedor informa agora, nunca antes da que já valia; credencial recusada, a
      conta sai do sorteio como numa etapa; qualquer outro fim (provedor fora, mais de 3 min),
      nada muda. A frase do resultado vem do servidor (quota_check em GET /agents e GET /team),
      aparece para quem pediu e fica no evento agent_quota_checked com o nome de quem pediu.
    - Enquanto roda, a validação reserva a conta (nenhuma etapa é sorteada para ela e o cadastro
      não é editado) e ocupa um lugar entre as execuções simultâneas. Não grava execução nem
      deixa pasta em runs. O dreno não começa validação e conta as que estão em curso.
    - Decidido pelo agente: validar com uma chamada real em vez de só tirar a pausa. Tirar a
      pausa sem testar faria uma etapa de demanda descobrir que a conta continua sem cota, com
      uma execução falha no histórico dela. A chamada gasta um pouco do uso da conta quando é
      aceita, por isso só roda a pedido de uma pessoa, nunca sozinha. A decisão 44 não testava a
      credencial em "Reativar" pelo mesmo custo; isso não mudou.
    - Decidido pelo agente: todos os modelos da conta precisam responder para ela voltar, porque
      o limite do provedor pode ser de um modelo e a pausa é da conta inteira.
    - Fora desta entrega: validar sozinho de tempos em tempos, validar várias contas de uma vez
      e o modelo do coordenador (OpenRouter), que tem a própria espera.
    Validado (docs/VALIDACAO.md): testes do motor, do runner e da API, e o clique numa instância
    de teste, até o provedor recusar uma credencial falsa. Não validado: uma conta real que
    recuperou a franquia, Codex e o controlador em container.
58. 2026-12-13: o reconciliador reabre a análise que falhou por falta de conta, pedido pelo dono
    depois da conferência da produção com a decisão 55 implantada. As 15 coordenações de 12/12
    que terminaram em "não começou dentro do prazo de 10 min (nenhuma conta com o papel de
    coordenação ficou livre)" contavam como análise da parada: o reconciliador não as reabria,
    e as paradas ficavam só com o botão, mesmo com o modelo já respondendo sem conta.
    - Uma coordenação `failed` sem execução (sem run_id) cujo motivo traz core.CoordNoAccount não
      conta como análise da parada em store.StopsWithoutCoordination. O reconciliador abre outra
      coordenação para a mesma parada, pelo caminho de sempre (modo, tetos, janela de 24 h), e a
      saúde conta a parada como sem análise até lá. A coordenação antiga fica no histórico.
    - Só as versões anteriores à fila durável gravavam esse motivo: desde a decisão 55 uma
      coordenação na fila espera a conta e não falha por isso. A regra existe para o que ficou
      gravado antes.
    - Não muda: falha depois das 3 tentativas e falha pelo teto do dia da demanda continuam sem
      reabertura, com o botão "Analisar as N paradas". A coordenação reaberta que falhar nas
      tentativas também não volta.
    - Decidido pelo agente: reconhecer a falha pelo texto do motivo, porque o documento antigo
      não tem outro campo que a distinga da falha pelo teto da demanda (as duas não têm
      execução); manter a janela de 24 h do reconciliador, contada da parada, então as paradas
      de 12/12 só são reabertas se a versão for implantada antes de completarem 24 h.
    Validado: teste da consulta (store) e do motor com harness falso. Não validado: produção.
59. 2026-12-13: autonomia e fluidez das demandas, plano em
    docs/PLANO-AUTONOMIA-E-FLUXO.md. O dono autorizou implementar as fases que não dependam
    dele, uma por vez, com agentes dedicados e contexto restrito, validando tudo antes da
    próxima. A meta é 80% das demandas com PR pronto para revisão humana; entregas com
    ressalva são medidas separadamente. Apoio humano começa pelo chat interno compartilhado,
    seguido de Google Chat. Cada parte só é registrada como implementada depois de integrada
    e validada; autorizar código não habilita ações autônomas em produção nem decide regras
    de negócio dos produtos.
    - Fase 0, prontidão local: suíte completa, vet e build em Linux; build Windows; sintaxe do
      painel e configuração Compose; pipeline real em Docker com harness falso (entradas,
      isolamento, fontes, demandas ligadas e pareceres sobre o mesmo commit). O teste de
      entradas deixou de usar syscall.Stat_t em arquivo comum: diagnóstico de dono Unix e
      ausência de UID POSIX nos demais sistemas ficam em helpers por plataforma. As
      verificações de conteúdo e imutabilidade são as mesmas.
    - Inventário de produção somente leitura: versão pela API não identifica o commit;
      cadastro ainda sem recursos compartilhados e responsáveis. Medição de suítes reais,
      decisão de responsáveis, isolamento dos produtos e revisão dos cancelamentos/PRs
      permanecem trabalhos operacionais externos, não condições para corrigir o motor local.
    Validado: docs/VALIDACAO.md. Nenhuma configuração, credencial ou demanda de produção foi
    alterada; nenhuma chamada paga ou PR remoto foi usado nos testes.
60. 2026-12-13: fase 1A do plano de autonomia, implementada e validada antes de iniciar 1B.
    - Orçamentos separados: iteration continua funcional; ExecutionBudget persiste 100
      execuções, três interrupções por etapa/motivo/verificação/limite e três integrações.
      Reservas precedem execução e merge; esperar recurso não gasta tentativa. Retomar e
      mais ciclos não repõem os limites. Orientação humana no esgotamento concede uma
      tentativa, sem apagar histórico; coordenador não concede por texto. Aplicar limites
      libera só a causa de timeout cujo próprio limite mudou, preservando o teto total.
    - Timeout/infraestrutura de gate não provoca retrabalho funcional nem dispensa uma
      execução que nem ocorreu. Feedback estruturado aponta a execução e suas evidências;
      não repete erro bruto nem inventa casos individuais (contrato por caso fica em 2A).
    - Tempo medido no host: preparação, agente, gates e coleta. Teto global conservador
      4 x limite da etapa + 2 x soma dos gates (600 s quando ausente). Na VM o prazo rígido
      do processo ainda inclui preparo interno; marcadores graváveis só medem, não ampliam
      a janela. Diagnóstico de falha permanece no erro e no log mascarado.
    - finding_details complementa findings sem invalidar documentos antigos: IDs estáveis,
      critério, reprodução, estado, classificação e evidência. Só entrega validada promove
      o registro; testes/homologação reconfirmam por rodada, execução e commit. Omissão não
      resolve, texto não dispensa defeito e decisão pendente impede aprovação. O
      desenvolvimento valida alterações e integração com testes focados; gates oficiais
      continuam com o controlador, sobre o candidato que será publicado.
    - Revisto pela decisão 93: com as verificações uma vez por commit, os gates oficiais rodam
      também sobre o commit que o desenvolvimento entrega, logo depois dele, e os testes copiam
      esse resultado quando o testador não muda arquivos; a homologação e a publicação continuam
      presas ao candidato testado.
    - A bateria completa revelou leitura inconsistente entre cadastro, reserva e resultado
      de franquia. SnapshotAgents lê os três sob a trava do motor para /agents e /team.
    Validado: suíte completa Linux, vet/build, build Windows, API/frontend/núcleo Windows,
    Node, Compose, pipeline e navegação Docker com harness falso, testes de corrida dos
    temporizadores/reservas/franquia. Detalhes e limitações em docs/VALIDACAO.md. Sem VM
    real, chamada paga, PR remoto ou mudança de produção.
61. 2026-12-13: fase 1B, checkpoint de desenvolvimento sem aprovação. Captura no bloqueio
    comum, parecer inválido ou interrupção recuperável; mantém o último válido se a nova
    coleta falhar. O artefato privado em checkpoints/<demanda>/<id> tem manifesto, hash do
    patch, demanda/etapa/ciclo, CandidateSHA real e árvore base. Só uma sessão nova de
    desenvolvimento na mesma base o restaura, no workspace descartável, sem alterar a
    worktree canônica ou os carimbos de teste/homologação. Os fluxos existentes de problema
    preexistente e critério não verificável preservam a entrega canônica como antes.
    - Base Git privada copiada antes do harness, sem hardlinks: a captura não confia no .git
      da etapa. Limites de 20 MiB de patch/conteúdo final/literais expandidos e 1.000 arquivos;
      links, caminhos, segredos em nomes e blobs, inclusive binários, são conferidos. Delta
      binário é recusado apenas no checkpoint. O Git privado também habilita longpaths.
    - /progress é gravável por UID 1000 sem seguir links no chown. Desenvolvimento inclui o
      candidato no nome da pasta (substituído pela decisão 89 com as sessões por papel
      ligadas: uma pasta de notas por papel, que atravessa os commits); notas são dados não
      confiáveis, limitadas a 1 MiB e mascaradas. Só parcial.patch da execução atual pode servir à recuperação, sempre
      validado pelo controlador; o agente nunca reaplica um patch. Arquivos brutos são
      removidos após a coleta e antes de remontar a pasta.
    - Recuperação tem uma janela lazy compartilhada de até 45 s, sem renovar prazo por
      camada e sem gastá-la no preparo descartado por retry. Entrega normal mantém o prazo
      normal. Erro/medição originais são congelados antes do salvage; wrappers, diagnósticos
      e classificação da conta permanecem. RecoveryMS é mostrado separadamente. A devolução
      VM valida paths/links e limita 1 GiB por arquivo, 4 GiB total, 200.000 entradas e lista
      de 32 MiB; VM reutilizável e entrega válida são estados diferentes.
    - Corrigido na fase 2 do pivot (2026-12-20): a restauração (`CheckpointBase.Restore`)
      deixa o workspace gravável pela etapa (`gitops.StageWritable`, como o snapshot). Antes,
      com o controlador como root, o `git apply` gravava o trabalho recuperado como root 0644
      e a etapa (uid 1000) não conseguia editá-lo em container.
    - Reinício limpa checkpoint-base e nunca promove patch bruto depois de perder a máquina
      e as credenciais da execução: conserva só último artefato validado. Tick persiste o
      checkpoint sem sobrescrever pausa/cancelamento humano. UI informa resultado e base
      obsoleta. Copiar o Git privado acrescenta custo ao preparo.
    Validado: suíte completa Linux/vet/build, Windows/API/core/frontend/build, Node/Compose,
    pipeline/navegação/checkpoint/progress Docker com harness falso, escrita POSIX UID 1000,
    caminho Windows acima de 300 caracteres e testes de corrida. Sem VM real, modelos pagos,
    PR remoto ou mudança de produção. Evidência e limites em docs/VALIDACAO.md.
62. 2026-12-13: fase 1C, preparo recuperável e proveniência da entrega.
    - Manifesto privado em preparations/<demanda>.json congela referências/fontes antes
      da worktree. Preparo completo confere caminho/repositório/branch/HEAD/índice e não
      refaz fetch. Criação interrompida só completa arquivos que faltam depois de conferir
      os existentes; extras, alterações e índice divergente são preservados e recusados.
      A inspeção por arquivo não roda em uma criação normal bem-sucedida.
    - Legado parcial, inclusive Workspace sem CandidateSHA, migra após comprovar propriedade
      e commits disponíveis, sem inventar origem. Metadado recente sem manifesto não é
      legado; branch e proveniência copiadas de outra demanda são recusadas sem mutação.
      Commits/integrações registrados antes da atualização do banco podem ser recuperados;
      Recover não adota HEAD arbitrário. Novo candidato perde teste/homologação anteriores.
    - Escopo distingue commits próprios registrados, integrações do destino e diff integral
      do PR, destacando conteúdo herdado. Base comum não vira autoria. Histórico legado
      desconhecido sozinho não bloqueia quando os commits entregues são comprovados;
      integração sem mudança não legitima um commit desconhecido. Listas podem se sobrepor.
      Snapshot mostra o diff final; configuração confiável continua vindo do destino.
    - Publicação integra destino ainda não incorporado, mesmo que ele já estivesse adiantado
      no preparo, e exige nova validação usando o orçamento de integração. Conteúdo externo
      ou desconhecido material espera aceite tipado em scope/accept com demands.decide,
      fingerprint/candidato/destino exatos e justificativa. Concorrência é idempotente,
      autoria e pergunta seguem o serviço de decisões; o coordenador, retry e guia não
      concedem esse aceite. UI mostra diff e corte de 512 KiB. Não altera estratégia de
      branches. PR inclui o escopo e o aceite; resumos limitam listas, dossiê mantém totais.
    - Saída manual sem PR, teste de branch, Restart, FollowLink e reabertura preservam seus
      fluxos; reabrir não dispensa a conferência de escopo na publicação.
    Validado: suíte completa Linux/vet/build, Windows/API/core/web/build, Node/Compose,
    pipeline/navegação/checkpoints Docker, concorrência com race e revisão independente.
    Detalhes e limitações em docs/VALIDACAO.md. Sem VM real, produção ou chamadas pagas.
63. 2026-12-13: fase 1D, reuso administrativo de rodada integral hermética.
    - GateReuse fica desligado por padrão e congelado na demanda: declaração de determinismo,
      dependências/fixtures somente no Git ou imagem e versão pública do ambiente. Linux,
      todos os gates build/unit, sem Paths, dispensas, TestEnv, recursos compartilhados ou
      fontes externas de compilação. Cadastro atual pode revogar, nunca habilitar por si
      só uma demanda antiga. Identidade incompleta segue execução normal com motivo.
    - Imagem inspecionada e fixada no ID SHA-256, gates sem rede; fingerprint inclui daemon,
      CPU/kernel/arquitetura/driver/versões, ferramentas montadas, candidato/árvore,
      base/destino/branches, comandos/ordem/configuração e versão do ambiente, sem valores
      de segredo. Campo opcional Config.Volumes usa index; Env não é lido. Volumes implícitos
      impedem reuso. GateReuseContract deve mudar quando execução, snapshot, coleta ou
      mascaramento alterarem a validade dos resultados (inclusive novas regras de resultado).
    - Somente rodada completa aprovada e conferida vira origem. Hit pula todos os gates,
      preservando dependências entre build e unit sem copiar binários/workspace antigo.
      Testador tem sessão/parecer novo (revisto na decisão 89: o testador retoma a conversa do
      papel, mas o parecer continua novo e do candidato); testes/homologação/publicação
      continuam vinculados ao candidato correto. Resultado mostra origem, commit, data e duração originais,
      sem cobrar essa duração como execução nova; painel e PR distinguem reuso de execução.
    - Um manifesto por demanda, até 256 na instalação, 1 MiB cada e sete dias de validade,
      sem renovação por hit. Evidências de texto UTF-8 mascaradas: 500 arquivos, 8 MiB por
      arquivo e 32 MiB total; hashes, caminhos e conteúdo conferidos antes da cópia integral.
      Falha/coleta incompleta/mascaramento/arquivo ausente/alterado/binário impede cache.
      Evicção só remove metadados, não histórico/evidência. Falha no cache não vira aprovação.
    - Barreira durável usa ordem de inserção das runs, não relógio: tentativa posterior
      real ou interrompida impede sucesso antigo mesmo se Delete falhar. Só hits completos,
      aprovados e sem erro são ignorados; nenhum hit se torna origem ou renova TTL.
    Validado: suíte completa Linux/vet/build, Windows/API/core/web/build, Node/Compose,
    race, Docker falso e conjunto Docker completo. Hit real com nova sessão do testador,
    gates dependentes offline e evidência íntegra comprovado no pipeline. Revisão sem
    bloqueantes; docs/VALIDACAO.md registra correções e limites. Sem ativação em produção,
    modelo pago, VM real, PR remoto ou promessa de ganho já medido nos produtos.
64. 2026-12-13: fase 2A, resultado observado por caso e evidência preservada.
    - navegar/Playwright e robo/Robot emitem casos.json, contrato praxis-cases-v1. O
      controlador valida e atribui IDs por produto/gate/adaptador/arquivo/projeto/suíte/
      nome/variante. Registra passou, falhou, não executado, tentativas, instabilidade,
      falha esperada, tipo/assinatura, duração completa ou interrompida e evidência real.
      Log com nome de teste não é prova; ausência de granularidade fica indeterminada.
    - Normalização depois da coleta e antes da máscara genérica: campos livres e JSON
      interno são mascarados semanticamente antes de assinatura; números, versão e
      estrutura não são reescritos por flag curta. Metadados livres sensíveis são
      recusados. Fonte é conferida no blob do SHA canônico, nunca na cópia alterável do
      gate; falta de fonte/contexto/estabilidade impede comparação. Comparabilidade de
      formato não comprova ambiente nem concede permissão.
    - Relatório até 4 MiB, 10 mil casos e 100 tentativas; recusa chaves/IDs duplicados,
      contradições, paths/links e referência não coletada. Conferência de fontes limitada
      a 8 MiB por blob, 32 MiB e 256 arquivos. Resultado incompleto/contrato inválido/
      coleta falha são operacionais, preservando casos efetivamente observados; exit
      diferente de zero nunca é superado por JSON e caso falho não passa com exit zero.
    - casos-normalizados.json é escrito pelo controlador e servido pelas rotas de
      artefatos autenticadas; arquivo reservado fornecido pela execução não é aceito.
      Feedback e itens de prova usam resumos limitados com totais/corte explícitos;
      resumo truncado nunca serve à comparação. Painel pagina casos/tentativas, PR
      mostra amostra limitada, e o conjunto completo permanece na run e no artefato.
    - Prova mantém run documental de etapa proof, propriedade do ProofDoc, ligada à
      demanda por esse documento: não entra como rodada Testing do candidato. Conserva
      logs/evidências e remove cópia descartável também no erro/reinício. Ferramentas,
      citações e atividade resolvem a demanda real. Medições da mesma prova não são
      multiplicadas pelo número de problemas que a citam.
    - Revisão das decisões 35/41/53: nomes legados não filtram casos antes da execução;
      dispensa ampla não cobre resultado granular ou declaração de casos particulares.
      Decisão humana explícita de gate inteiro continua para ferramenta sem granularidade.
      Timeout nunca é dispensado por FullyWaived nem prova falha funcional. Histórico
      proven antigo é preservado, mas não autoriza dispensa automática; a validade
      depende da equivalência de ambiente e escopo exatos das fases 2B/2C. Nenhuma
      migração inventa IDs ou autorização. Cache de gates passa ao contrato v2-cases-v1.
    Validado: suíte completa Linux/vet/build, Windows/API/core/web/build, Node/Compose,
    conjunto Docker completo, navegador real, Robot Framework real em container e race
    das provas. Revisão independente sem bloqueantes; docs/VALIDACAO.md registra evidências
    e limites. Sem VM Windows real, produção, modelo pago ou PR remoto.
65. 2026-12-13: fase 2B, saúde por produto e execução consistente de diagnósticos.
    - Health é opt-in administrativo, desligado por padrão. Fila product_health durável,
      deduplicada por configuração/commit/papel, com evento de falha, cadastro e ronda
      limitada; varredura em lotes com cursor. Origem/destino são commits autorizados já
      disponíveis, sem fetch implícito. Falha conserva gates congelados da demanda;
      observação de cadastro usa os atuais. Uma saúde por vez, orçamento global de
      32 execuções e oito horas reservadas nas últimas 24 h, com tetos próprios do produto.
      Provas entram no orçamento; espera não cobra e reinício não devolve nem repete.
    - Análise, desenvolvimento, teste/gates, homologação, prova e saúde compartilham as
      reservas, considerando cadastro atual, contrato congelado e limites ainda em uso.
      Remover/rebatizar recurso não libera quem o usa. Consulta de código continua sem
      TestEnv/setup/gates e fora dessas reservas. Saúde conta no dreno e na concorrência;
      parar a demanda cancela sua prova documental sem perder orçamento/evidência.
    - Reserva captura valores de TestEnv privadamente sob a trava do motor, inclusive
      ambiente vazio. Rotação vale para próximas execuções; a atual usa e mascara com
      o snapshot em memória. API prepara cadastro/segredos sem escrita intermediária e
      Vault.PutDocumentSecrets publica tudo numa transação SQLite, preservando IDs.
      Falha mantém cadastro e segredos anteriores. Revisão pública aleatória invalida
      observações sem derivar hash de segredo. Job enfileirado com revisão velha não roda.
    - Prova e saúde usam runBaseline: clone Git privado, snapshot limpo por tentativa,
      logs/evidências preservados e cópias descartadas. Prova executa rodada completa
      para manter pré-requisitos; compara só o que foi pedido. Imagem real fixada e
      configuração/fixtures conferidas no Git; equivalência só hermética, sem entradas
      externas mutáveis. Enabled governa automação, não a declaração de ambiente de uma
      prova manual. Observação não relaxa rede nem troca imagem fixada pelo cache; contrato
      de reuso agora hermetic-round-v3-observation-v1. Windows independente indisponível.
    - Duração completa é conferida após normalização/coleta, não só pelo exit. Provas
      anteriores e pré-requisitos vêm de ProofDoc/Run, com consulta limitada, dedup e
      fallback legado sem run. Só medições completas justificam maior duração +20%.
      Todas cortadas geram proposta check_measurement: pessoa products.manage escolhe
      teto para um job, com prefixo de gates até o medido e só seu timeout alterado.
      Autorização e job são atômicos/idempotentes; cadastro/demanda ficam iguais. Não
      precisa habilitar automação, mas os orçamentos devem estar configurados.
    - Painel/GET products/{id}/health mostram observações, limites, espera, comparação,
      autor/teto e evidências autenticadas; consulta por job conserva histórico antigo.
      DTO não expõe Product congelado nem referências do cofre. Prova factual não concede
      dispensa: Proven legado continua sem autorizar, até decisões exatas da fase 2C.
    Validado: suíte completa Linux/vet/build, Windows/API/core/web/build, Node/Compose,
    Docker completo, baseline real, preservação de binding, race e revisão independente.
    docs/VALIDACAO.md registra cenários e limites. Sem VM Windows real, inspeção visual
    do painel, produção, modelo pago ou PR remoto.
66. 2026-12-13: fase 2C1, incidentes compartilhados por componente observado. A impressão
    completa da parada continua na auditoria e nas autorizações antigas; componentes
    praxis-incident-v1 distinguem produto, gate/comando, caso, assinatura, fonte, adaptador,
    configuração, recursos e ambiente. Etapa e outras falhas não mudam a identidade.
    Três demandas em 24 h abrem o incidente; recaída conserva vínculo com o episódio anterior.
    Ausência de identidade é explícita, infraestrutura genérica não é agrupada, e legado
    não ganha casos inventados. Até 128 componentes/64 KiB por parada, evidência resumida,
    histórico de 100 transições/64 KiB e indicação de cortes; Run conserva os fatos completos.
    - Pessoa com products.manage declara mitigado, em correção ou recuperação em teste,
      com motivo e revisão concorrente. A última opção escolhe commit existente de demanda
      afetada e captura configuração/revisão atuais, autor e barreira durável de execuções.
      Não inicia execução. Candidato com configuração congelada diferente é recusado;
      baseline autorizado pode provar o contexto atual sem reescrever a demanda antiga.
    - Só observação posterior, completa e comparável comprova recuperação. Mesmo caso,
      fonte, adaptador, configuração e comando; não vale omissão, instabilidade, dispensa,
      reuso, timeout, execução anterior ou artefato sem dono. Caso A pode recuperar enquanto
      B ainda falha. Timeout sem casos só recupera com gate aprovado; falha genérica que
      terminou cedo não comprova execução completa da suíte.
    - Ordem de inserção da execução e início posterior ao alvo impedem resultado antigo
      de vencer observação nova, inclusive incompleta. Etapa, saúde e prova alimentam a
      mesma observação, mantendo propriedade documental e sem produzir aprovação. Reinício
      persiste o Run interrompido antes de observar; recaída não duplica episódio já aberto
      pela parada. Alteração de cadastro é mitigação; inatividade não é resolução comprovada.
    - Painel/dossiê mostram todos os incidentes da parada e componentes restantes. Evidência
      usa as rotas autenticadas existentes. POST registry/recurring/{id}/state confere RBAC
      e revisão; conflito devolve estado atual e o formulário preserva o motivo. Pergunta
      antiga só é compartilhada em causa inequívoca, nunca espalhada entre componentes.
    - Nenhum estado aprova, dispensa ou retoma demanda. Decisão exata e reavaliação durável
      permanecem nas próximas partes; PreexistingItem.Proven continua sem conceder exceção.
    Validações e limites desta parte constam em docs/VALIDACAO.md. Não houve implantação,
    alteração de produto real, chamada paga nem PR remoto.
67. 2026-12-13: fase 2C2, decisões exatas sobre problemas preexistentes. Documento
    preexisting_decision/praxis-preexisting-decision-v1 registra julgamento humano, não
    outra autorização operacional: autor/id/permissão, problema declarado, caso/assinatura,
    fonte/comando/contexto canônicos, motivo, responsável pela revisão, validade de até
    90 dias e escopo explícito. Criação usa chave idempotente e impressão da declaração;
    revogação usa revisão. Documento, vínculo e evento são gravados na mesma transação.
    - Alcance normal é a demanda. Produto e mesmo tipo exigem demands.decide mais a
      autoridade existente do responsável/coordenador, caso granular e baseline comparável.
      Outra demanda só adota pela ação existente, humana ou por Policy/Trust; o gate não
      toma uma decisão global por conta própria. Resposta determinística confere prova
      canônica atual e decisão vigente. Proven legado continua sem conceder autoridade.
    - Julgamento humano local admite contexto público observado sem equivalência de estado
      externo comprovada, identificado como limitação. WholeCheck exige aceite explícito
      do gate inteiro sem granularidade, só nesta demanda/SHA/comando/configuração/prazo,
      inclusive sem executor de observação; nunca vira prova ou autorização automática.
      Dispensa ampla legada fica no histórico e exige delimitação, sem fabricar IDs/prazo.
    - Todos os casos executam. Passed, assinatura e evidências originais são preservados;
      EffectivePassed e DecisionApplications registram o aceite separado. Caso novo,
      falha diferente, fonte/contexto alterado, timeout ou coleta incompleta bloqueiam.
      Matcher valida gate/decisões uma vez e indexa por caso. Cache exclui exceções e usa
      hermetic-round-v4-decisions-v1, sem reutilizar carimbo de dispensa como teste aprovado.
    - Tests failed do parecer podem citar decision_ids, preservando a falha original.
      Referência do agente não concede dispensa: documento/comando são conferidos, e os
      gates canônicos atuais precisam confirmar cada exceção antes do aceite independente.
      Prompts não mandam filtrar casos nem esconder testes falhos. PR destaca decisões e
      validade antes do pedido, inclusive sob corte do provedor; legado não aparece PASSOU.
    - Resolver é obrigação. Cada alvo delimitado exige observação completa posterior;
      resolver A não exige remover a dispensa válida de B no mesmo gate. Mudança legítima
      da definição pode ser redelimitada por humano a partir de caso aprovado, referindo
      a decisão revogada e exigindo nova rodada. Problema sem gate e correção da análise
      sem falha canônica anterior mantêm comprovação independente normal, sem inventar caso.
    - Revogação/expiração/contexto são reconferidos ao testar, homologar e publicar,
      incluindo entrega só de testes. Invalidade limpa carimbos e volta internamente a
      Testes, sem marcar movimentação manual ou gastar ciclo funcional. Barreira por
      produto protege envio sem segurar a trava global durante Git/HTTP; edição conflitante
      retorna indisponibilidade imediata e produtos independentes continuam operando.
    - API/painel usam projeções explícitas, evidência autenticada, limite/corte e conflitos
      que preservam rascunho. Seletores não seguram o agendamento: leituras limitadas de
      runs/baselines, índices e memoização por consulta; usos não carregam casos completos.
    Validações, cenários e limites desta parte constam em docs/VALIDACAO.md. A autorização
    de implementação não ativou políticas nem alterou demandas de produção.
68. 2026-12-13: fase 2D, fatos novos reabrem análise sem reaplicar resposta antiga.
    - A fila reevaluation recebe fato na mesma transação que altera sua fonte: cadastro
      e cofre, autorização, conta disponível, prova concluída, saúde, recuperação de
      incidente, decisão exata e resposta a pergunta compartilhada. Projeções semânticas
      excluem logs, segredos e contadores incidentais; salvar diagnóstico não cria loop.
      Cada alteração tem ID próprio, mesmo na sequência A → B → A. Contrato de plataforma
      explícito só gera fato ao mudar de versão, nunca a cada reinício.
    - Varredura por ordem de inserção, até 32 cards por tick, com cursor/barreiras duráveis
      e sem idade máxima da parada. Invalidação, nova coordenação e cursor são atômicos.
      Parada/candidato/decisão humana atuais são conferidos; pausa e movimento manual
      permanecem soberanos. Conta com cooldown só fixa a abrangência quando o prazo vence,
      incluindo paradas abertas durante a pausa e retomada após controlador desligado.
    - Coordenação antiga fica superseded/InvalidatedBy e perde a recomendação acionável.
      Aviso ainda retido passa atomicamente à nova, com prazo original; aviso já enviado
      não é repetido. A nova reconstrói os dados; regra determinística quando cabível,
      modelo no fluxo normal caso contrário. Modo off e dreno mantêm fila aguardando;
      shadow não age. Falta de conta
      ou teto não descarta cards nem revive resposta antiga. Tetos de análise são cobrados
      na admissão, separados da criação da espera durável.
      Regra de aumento exige delta do próprio fato, geração material mais recente da
      fonte e projeção semântica ainda vigente. Alterar dono/rota/ambiente não transforma
      uma diferença antiga de limites em justificativa nova; legado sem versão pede
      análise normal. Evidência separa a edição do cadastro do efeito no snapshot.
    - Resposta compartilhada continua exigindo causa inequívoca e é contexto, nunca poder
      de decisão. Todos os cards afetados passam pela fila, sem o corte antigo de cinco.
      Fonte/prova/saúde não concede dispensa, aprovação nem alteração do cadastro.
    - Recomendação tem admissão durável de execução, também no aceite humano. Uma
      transação confere os fatos posteriores, coordenação/parada/candidato e ausência de
      admissão anterior. Fato gravado antes impede resposta velha mesmo antes do tick;
      fato posterior concorre com ação já iniciada. A admissão não segura travas globais
      durante Git/HTTP. Reinício não repete uma ação admitida de resultado desconhecido.
      Ações humanas diretas conservam suas permissões e não dependem de recomendação.
    - Painel distingue histórico obsoleto e nova análise, sem recuar a uma resposta ainda
      mais antiga da mesma parada. Consulta recente mostra 20 fatos e até 64 resultados
      por fato, com totais e cortes; metadados internos não são expostos no DTO.
    Validado: suíte completa Linux/vet/build, Windows/API/core/web/build, Docker completo,
    race, Node/Compose e revisão independente. docs/VALIDACAO.md registra as regressões
    corrigidas e o teardown da VM simulada, sem mudanças do executor de produção.
    A implementação não modifica políticas ou cards de produção.
69. 2026-12-13: fase 3A, conversa compartilhada por demanda ou incidente. Sala humana
    usa ChatDoc com scope=shared e identidade determinada pela entidade, sem copiar a
    conversa privada nem executar modelo. Mensagens comuns não decidem nem orientam etapas.
    - Criador e responsáveis/suplentes atuais habilitados entram inicialmente. Acesso
      exige participação e chat.use atuais; autoria vem da sessão, com identidade técnica
      key:<id> explicitamente apresentada como integração. Não se atribui a mensagem da
      chave a uma pessoa. Candidatos a convite são pessoas ativas com chat.use.
    - Criador participante, responsável/suplente atual participante ou users.manage com
      chat.use administra participantes. A permissão de conversar não concede autorização
      de negócio. Auditoria administrativa é leitura explícita registrada, sem convite
      implícito nem escrita. Alterar participantes usa revisão concorrente.
    - Criação, sequência, autoria e mensagem são duráveis; envio usa chave idempotente por
      autor/sala, recusando repetição com outro conteúdo. Resposta cita só mensagem da
      mesma sala. Histórico é paginado; limite de mensagens não impede remover acesso.
      Permissão e participação são reconferidas na transação de escrita e nas leituras.
    - Rotas, worker, atividade, ações e retenção do chat privado excluem salas compartilhadas.
      O painel oferece endereço estável, autoria, participantes, histórico e consulta
      periódica; abertura não depende de modelo configurado. Conversa não muda pedido,
      snapshot, decisões ou evidências. Perguntas e confirmações tipadas ficam para a 3B.
    Validações e limitações desta parte constam em docs/VALIDACAO.md. Nenhuma integração
    externa ou conversa de produção foi criada.
70. 2026-12-13: fase 3B, perguntas e decisões nas salas compartilhadas. O painel projeta
    as perguntas/coordenações duráveis existentes, com bloqueio, impacto, evidências,
    tentativas e opções atuais. Conversar não depende de o coordenador poder agir.
    - room_decision guarda uma preparação tipada, imutável, com origem, autor, alcance,
      efeito e validade. Confirmar é outra operação, pela identidade e autoridade atuais
      de quem confirma. Participar da sala não concede permissão de operar ou decidir.
      Preparo idempotente recusa reutilizar a chave com dados diferentes.
    - Admissão durável confere participação, permissão, versões da demanda/pergunta/
      coordenação, fatos pertinentes e validade. Git/HTTP não executam em transação do
      banco. Confirmações concorrentes e reentregas não repetem o efeito. Após reinício,
      admissão sem resultado conhecido exige conferir o estado; não é reexecutada.
    - Recomendação, orientação, esclarecimento, decisão exata e ajuste de cadastro usam
      os serviços existentes. Delimitar uma falha ou editar cadastro não é adotar uma
      exceção, aprovar a parada nem comprovar recuperação. Esclarecimento é contexto para
      nova análise. Decisão de produto conserva Policy/Trust e correspondência exata.
    - Orientações da sala têm autor, decisão de origem, etapas e prazo explícitos. Notas
      antigas conservam sua compatibilidade; as novas são filtradas no prompt e nos dados
      da etapa. Debate e mensagens comuns não são enviados como instrução. Pedido original,
      snapshot, limites de permissão e evidências independentes continuam obrigatórios.
    - Nesta parte, discordância é pedido explícito de revisão ligado à decisão anterior
      enquanto a demanda está parada. Reabre pergunta ao responsável pelos mecanismos
      existentes, sem revogar decisão ou autorização por texto. Revisão depois de retomada
      ou em pausa fica na subfase 3C; esta parte não oferece essa capacidade. Resultado
      registrado distingue retomada, encerramento, pendência e falha.
      Histórico e perguntas são paginados; DTOs excluem dados internos da admissão.
    Validações e limitações desta parte constam em docs/VALIDACAO.md. A implementação local
    não habilita automações ou altera conversas e demandas da produção.
71. 2026-12-13: fase 3C, revisão de decisão depois da retomada. O pedido tipado da sala
    passa a criar room_review, com origem, motivo, autor, responsável, escada e resposta
    próprios. Vale na fila, execução, pausa e encerramento, além da demanda parada.
    - Reutiliza a estrutura e a escada das perguntas, em outro tipo documental. Não ocupa
      CurrentQuestion, não substitui uma parada nova, não fecha a pergunta de bloqueio e
      não entra no contexto de coordenação ou das etapas. Pedir ou responder não muda a
      demanda, carimbos, tentativas, autorização ou decisão de origem.
    - Preparação confirma uma origem imutável, não o estado transitório da execução.
      Confirmação grava pedido, resultado e entrada da sala numa transação, com identidade
      e participação atuais. Resposta confere também a responsabilidade atual e a permissão
      de conduzir demandas; ter recebido aviso antes não conserva autoridade revogada.
      A primeira resposta permanece. Reentrega idêntica recupera o resultado; outra resposta
      conflita, sem sobrescrever. Não há efeito operacional a repetir no reinício.
    - Escada e notificações conservam seus mecanismos e limites. Revisão pendente aparece
      em Sua vez para quem pode responder e acessar a sala, inclusive sem aparelho de push.
      Avisos agrupados levam a esse destino. Conteúdo da conversa não vira texto externo
      do aviso. Convite e participação não são concedidos pela escada.
    - Prazo vencido continua pendente. A resposta humana encerra somente a revisão;
      eventual alteração exige o serviço e a confirmação formais correspondentes.
      Revisões já confirmadas antes da 3C conservam o histórico. Preparações antigas sem
      vínculo imutável exigem novo preparo, sem executar o caminho antigo de pergunta.
    Validações e limites estão em docs/VALIDACAO.md. Nenhuma conversa, produto ou demanda
    de produção foi alterada pela implementação local.
72. 2026-12-14: catálogo de bases autorizadas por produto, primeira parte dos pré-requisitos
    solicitados pelo proprietário após a análise de casos reais. `DatabaseProfiles` tem
    identificador estável, nome e apelidos públicos, nomes das variáveis e revisão aleatória.
    Valores ficam em um segredo por perfil; referências do cofre não saem nas respostas ou
    dossiês. Nome corresponde exatamente, ignorando caixa e o sufixo `.FDB`; aliases
    ambíguos, endpoints e caminhos nesses campos são recusados.
    - Cadastro e valores são persistidos atomicamente com o produto. Omissão preserva o
      catálogo; lista vazia o remove. Remoção limpa valores na mesma transação; rotação
      muda revisão individual e geral, sem modificar valores do ambiente padrão.
    - Identidades legadas permanecem idênticas sem catálogo. Catálogo com ambiente mutável
      impede equivalência/reuso hermético; mudança ou remoção não ressuscita prova antiga.
      Consulta de código continua sem acesso aos perfis.
    - Nesta primeira parte, o cadastro não seleciona ambiente de execução nem declara
      conectividade ou testabilidade. Perfis sem variáveis ainda são incompletos. O fluxo
      de seleção e conferência da demanda é a parte seguinte.
    Validação e limites são registrados em docs/VALIDACAO.md antes de avançar de fase.
73. 2026-12-14: pré-requisitos de bases e arquivos, pedidos pelo proprietário. A análise
    confere as bases mencionadas e os arquivos de entrada necessários; desenvolvimento,
    testes e homologação também podem declarar uma falta. `Report.Prerequisites` identifica
    base/perfil/disponibilidade e arquivo/origem/caminho. Novas execuções recebem contrato
    obrigatório; registros antigos continuam legíveis, sem reabrir demandas em lote.
    - O controlador valida perfil contra nome/apelido público, cofre e origem dos arquivos.
      Primeira seleção repete a etapa no mesmo ciclo com o perfil capturado, sem aprovar
      aquele parecer. A etapa deve conferir acesso à base efetiva e declarar indisponibilidade.
      Uma base por demanda nesta entrega; múltiplas bases necessárias pedem intervenção,
      nunca uma escolha arbitrária. Variáveis do perfil prevalecem sobre as comuns, com
      captura única por execução e gates; segredos não entram no prompt ou na API.
    - Falta para em prerequisites_pending, com pergunta, aviso e bloco próprio. Não é
      regra de negócio, preexistência dispensável nem defeito funcional. Material presente
      no cadastro não significa teste aprovado. Omissão de item pendente não o resolve.
    - Exceção delimitada à proibição de material novo da decisão 30: humano com
      demands.create pode acrescentar ZIP complementar somente à pendência de arquivo
      aberta, sob revisão e trava. O anexo original e o pedido continuam imutáveis.
      Suplementos têm inventário, hash, autor e data, não substituem os anteriores e são
      entregues às etapas fora do workspace, em input/anexos-complementares/<id>.
      São dados do solicitante, nunca instruções; não chegam às consultas de coordenação,
      chat ou código, nem mudam automaticamente o contrato de entrada dos gates.
    - demands.operate permite pedir nova conferência com entradas disponíveis ou
      esclarecimento novo. Upload, cadastro e texto não aprovam nem satisfazem o item:
      a etapa reconfere origem/conteúdo. A falta material pode bloquear mesmo depois da
      remoção de um anexo, revendo a instrução antiga de nunca bloquear por sua ausência.
    - Código produzido é preservado ao parar; mudança de contexto exige novas provas,
      mantendo a proposta aprovada. Identidade pública registra perfil/revisões/material,
      sem prometer equivalência do estado mutável do banco. Publicação confere esse vínculo.
      Ações genéricas não saltam a conferência; falha operacional durante checking pode
      ser recuperada na mesma etapa. Encerramento humano não equivale a aprovação.
    Validações e limites desta parte constam em docs/VALIDACAO.md. Configuração real de
    bases e adaptação de kits com conexão fixa continuam dependências operacionais.
74. 2026-12-14: foco dos testes e alcance da homologação, pedido pelo proprietário.
    Testes independentes cobrem o pedido, a mudança e seus efeitos diretos e indiretos;
    não se limitam à lista de arquivos do diff. Homologação avalia o fluxo completo da
    rotina, comportamentos adjacentes e riscos pertinentes, aproveitando evidência válida
    do mesmo commit e contexto sem repetir automaticamente toda a suíte.
    - Problema material comprovadamente anterior e fora do pedido, encontrado na avaliação
      mais ampla, usa a decisão de preexistência existente, mesmo com checks vazio.
      Ignorar retoma a homologação sem aprovar; resolver acrescenta trabalho ao pedido e
      retorna ao desenvolvimento. Falha causada pela mudança continua sendo defeito.
      Arquivo fora do diff, timeout ou ambiente indisponível não comprovam preexistência.
    - A divisão é orientação das etapas, sem mudar agendamento, comandos ou obrigatoriedade
      dos gates. Suas regras de paths continuam valendo. Prompts e mensagens não prometem
      dispensa ampla: os casos executam e eventual aceite exige decisão exata válida.
    - A referência da resolução de achados é o command exato de teste aprovado ou artifact
      declarado e coletado, não nome do teste nem prosa. Desenvolvimento informa corrected;
      somente testes/homologação podem confirmar. Não há enfraquecimento do validador nem
      interpretação automática de texto livre como prova ou decisão.
      Coleta confere a existência e o isolamento do artefato usado para resolver achado,
      sem aceitar o próprio report.json como evidência da resolução.
    Validação e limites constam em docs/VALIDACAO.md. Nenhum cadastro ou produto de produção
    é alterado por esta orientação; kits e bases reais continuam exigindo configuração.
75. 2026-12-14: diff só para quem o recebe, pedido pelo proprietário depois de uma demanda
    real parar em testes com o pré-requisito de arquivo "diff integral". O controlador gravava
    `input/change.patch` vazio nas etapas que não recebem o diff; o testador leu o arquivo
    de zero bytes como material faltante e abriu uma pendência que ninguém podia enviar.
    - `runner.DiffDelivered` é a regra única: homologação e análise de correção convertida
      com alterações mantidas. Motor, pasta de entrada e prompt seguem essa função. As
      demais etapas não recebem o arquivo e o prompt diz que isso é esperado. Execuções
      que não são etapa (coordenação, conversa, pergunta sobre o código) não mudam.
    - A seção de pré-requisitos declara que entregas da plataforma (diff, histórico e
      commits do Git, pareceres e evidências de outras etapas) nunca são pré-requisito de
      arquivo. É regra de prompt: nada no motor recusa um item assim.
    - Não muda quem recebe o diff nem a regra de que omitir item pendente não o resolve:
      uma pendência de arquivo já aberta por esse motivo continua exigindo ação humana.
    - Ampliado pela decisão 89: a entrada que retoma a conversa do papel (desenvolvimento,
      testes ou homologação) recebe `input/volta.patch`, o diff desde o commit que aquele
      papel viu por último. O `change.patch` continua com a regra desta decisão.
    - Revisto pela decisão 92: com a regra do que devolve a demanda ligada, os testes também
      recebem o `change.patch`.
    Validação em docs/VALIDACAO.md. Nenhuma demanda de produção foi alterada.
76. 2026-12-16: modelo e esforço padrão dos dois harnesses, pedidos pelo proprietário: algo
    similar ao Opus 5.5 com esforço alto em ambos. Antes, conta sem modelo usava o padrão de
    cada harness, que muda com a versão dele e com a conta, e o esforço era o padrão do modelo.
    - Padrões (core.DefaultModels, core.DefaultEffort): `claude-opus-5-5` no Claude Code e
      `gpt-6.2-sol` no Codex, com esforço `high`. O modelo da função, o da conta e o da rota
      continuam valendo antes do padrão; o cadastro da conta continua vazio.
    - Por que o Sol e não o Astra: ele é o modelo de trabalho principal do Codex, como o
      Opus 5.5 é o do Claude Code, e está no catálogo do Codex fixado na imagem. O Astra custa
      cerca do dobro do Opus 5.5 por token, e a página da OpenAI dá o Astra 6.3 no plano Plus só
      com os esforços leve e médio. Equivalência exata não existe: comparações publicadas por
      terceiros dão vantagem ao Opus 5.5 em programação.
    - O esforço vale para toda execução, com qualquer modelo, e não tem campo no cadastro. Se
      valesse só para o modelo padrão, um degrau de escalonamento para um modelo mais forte
      rodaria com esforço menor que o do degrau anterior.
    - No Claude Code o esforço vai pela variável CLAUDE_CODE_EFFORT_LEVEL, não por --effort: uma
      versão antiga numa imagem de VM ignora a variável, mas recusaria a opção. No Codex vai
      por model_reasoning_effort.
    - Ao trocar um padrão, confira se as versões de deploy/runner.Dockerfile e das imagens de VM
      conhecem o modelo. O adaptador faz parte da imagem do container: mudança nele exige
      reconstruir praxis-runner:local e as imagens derivadas.
    Validação em docs/VALIDACAO.md. Não validado: execução paga com contas reais, e se a
    assinatura de cada conta inclui o modelo padrão.
77. 2026-12-16: conferência de base que não segura por engano, pedida pelo proprietário
    depois do diagnóstico em docs/DIAGNOSTICO-BASES.md: desde a decisão 73, 19 paradas em
    "Aguardando pré-requisitos" em 15 demandas, nenhuma por falha real de conexão. Itens 1,
    2, 3, 4 e 6 daquele plano. As escolhas de desenho abaixo foram decididas pelo agente; o
    proprietário pediu a implementação do plano, não cada detalhe.
    - A prova de acesso fica no próprio item da base. `databases[]` troca `available` por
      `status` (`verified`, `unavailable`, `not_needed`), `check_command` e `check_result`.
      A regra antiga exigia `available=true` e algum item de `tests` aprovado com comando:
      análise que registrou a consulta em `evidence`, testador que reprovou o único teste e
      rodada que não usou a base eram seguradas com a base acessível. Parecer antigo é lido
      pelo booleano; execução nova sem `status` é recusada na coleta.
    - Só seguram: base indisponível, base fora do cadastro em produto com catálogo, cofre ou
      cadastro incompleto, cadastro alterado na execução, base diferente da selecionada,
      mais de uma base, e parecer `passed` com `verified` sem comando e resultado. Fora
      disso o veredito segue seu caminho: `changes_requested` volta ao desenvolvimento.
      `not_needed` e a omissão da base já selecionada não seguram. A aprovação continua
      dependendo dos gates e das evidências da etapa; nada aqui dispensa prova.
    - Item de base de pendência aberta só se resolve com `verified`, comando e resultado. O
      que a execução resolveu sai da lista (`holdEvaluated`); o que ficou aberto com o
      cadastro já corrigido passa a dizer que falta a conferência, não o motivo antigo.
    - Cada item tem `cause`, e as mensagens do item, do diálogo e do quadro dizem o que
      fazer (`core.PrerequisiteBrief`). `ready` deixa de ser verdadeiro para base
      indisponível ou sem conferência registrada: pede-se nova conferência com orientação.
    - Dispensar item: `POST /demands/{id}/prerequisites/dismiss`, `demands.decide`, motivo
      obrigatório, só pessoa pela tela ou API (nunca coordenador nem conversa), fora do
      catálogo de ações, por `Engine.Decide` como o aceite de escopo. O item dispensado não
      volta naquela demanda, qualquer que seja a causa declarada depois, e o motivo vira
      orientação. Não confere base, não fornece arquivo e não aprova; cofre incompleto
      continua impedindo a execução porque o ambiente não é montado.
    - Produto sem bases autorizadas não para por base: usa o ambiente comum, e a demanda
      recebe uma vez o evento `prerequisites_uncataloged`. O contrato da decisão 73 valeu
      antes de existir cadastro, e 15 das 19 paradas foram "base ausente".
    - Seleção antes da execução: `preselectDatabase` roda no `Tick`, sob a trava do
      agendador, antes da captura do ambiente, em análise, desenvolvimento e testes. Escolhe
      a única base cadastrada citada no pedido ou nas orientações humanas, ou a base padrão
      do produto (`default` no perfil, no máximo uma) quando nenhuma é citada. Homologação
      fica de fora: uma seleção nova ali devolve a demanda a testes. A seleção automática
      (`origin` `request` ou `default`) é provisória: a etapa pode trocá-la uma vez por
      outra base cadastrada; a de etapa ou de pessoa só muda com uma pessoa, como antes.
    - A marca de padrão não faz parte da identidade do ambiente
      (`core.DatabaseCatalogIdentity`): não gira revisão do perfil nem do ambiente, não
      fecha observação de saúde e não dispara reavaliação.
    - Fora desta decisão: a conferência da base feita pelo próprio controlador (item 5 do
      plano), que mexe em reservas, orçamentos e VMs e pede escolhas do proprietário, e as
      mudanças nos produtos e nos cadastros reais.
    Validação e limites em docs/VALIDACAO.md. Nenhuma demanda, cadastro ou produto de
    produção foi alterado; pendências já abertas continuam exigindo "Conferir novamente" ou
    a dispensa. Não validado: modelo real diante do novo contrato, Firebird e VM reais.
78. 2026-12-16: entrega da VM Windows que não devolve o pack do Git por causa da data,
    pedida pelo proprietário depois da análise de uma demanda parada em produção.
    - Causa: o repositório de um snapshot tem um pack só, sem compressão (produto de 2 GB:
      pack de cerca de 2 GB). O comando de salvar o andamento do desenvolvimento
      (`git add -A -N .`) grava o blob vazio; quando o produto tem arquivo vazio, o blob já
      está no pack e o Git só renova a data do pack. O script da VM compara tamanho e data,
      tomava o pack por alterado e o devolvia inteiro, e a devolução recusa arquivo acima de
      1 GiB (limite da decisão dos checkpoints, de 13/12). De 14 a 16/12, 19 etapas de
      desenvolvimento do produto Windows terminaram com parecer e perderam a entrega; as 20
      execuções do período que não salvaram andamento não tiveram recusa.
    - `workspace.ps1` deixa fora da entrega o arquivo `.git/objects/pack/pack-*` que tem o
      nome e o tamanho da lista do controlador: o nome de um pack vem do conteúdo. Pack novo
      ou de outro tamanho continua entregue, e continua sujeito ao limite.
    - A recusa de `applyDelta` passa a nomear a entrada e a regra (não é arquivo comum,
      acima de 1 GB com o tamanho, repetida), com o nome citado e cortado em 200 caracteres.
      O texto "arquivo inválido no workspace devolvido pela VM" continua no início.
    - Fora desta decisão: a entrega completa em tar, usada quando o script falha, continua
      inviável para um produto cujo pack passa de 1 GiB; e o ponto de recuperação desses
      produtos segue "indisponível" por causa não investigada.
    Validação em docs/VALIDACAO.md. Não validado em VM Windows real: a regra foi exercitada
    com o script em PowerShell 7 num container Linux, não em Windows PowerShell 5.1.
79. 2026-12-16: a devolução da VM não conta nos limites o que o controlador já tem,
    aprovada pelo proprietário no lugar de aumentar o limite de 1 GiB por arquivo. Fecha o
    primeiro item deixado fora da decisão 78.
    - Os limites da decisão 61 existem para a VM não fazer o controlador guardar dados sem
      medida. Um arquivo que o workspace do controlador já tem não é gravado de novo e não
      entra na conta de 1 GiB por arquivo nem na de 4 GiB (`delivery.held`); o limite de
      200.000 entradas continua contando tudo.
    - "Já tem" é arquivo comum, sob pastas reais, com o mesmo tamanho e a mesma data
      (tolerância de 2 s, a regra que já decidia não regravar). Para um pack do Git
      (`.git/objects/pack/pack-*`) bastam nome e tamanho. Tamanho igual sozinho não vale
      para os demais: uma edição pode manter o tamanho.
    - Entrega completa em tar (`unpackWorkspace`): era recusada para qualquer produto cujo
      pack passa de 1 GiB ou cuja cópia de trabalho com o pack passa de 4 GiB. Agora só
      conta o que mudou ou é novo.
    - Entrega parcial em zip (`applyDelta`): um pack acima do limite que o workspace já tem
      com aquele tamanho é aceito e ignorado, caso o script da VM o mande mesmo assim.
    - A recusa por arquivo grande passa a citar o nome e o tamanho também no tar.
    - `maxDeliveryFile` e `maxDeliveryBytes` viraram variáveis só para o teste alcançá-las
      sem gravar gigabytes; os valores não mudaram.
    Validação em docs/VALIDACAO.md. Não validado em VM Windows real.
80. 2026-12-16: comando de salvar o andamento no Windows sem redirecionamento, aprovado
    pelo proprietário depois de a análise mostrar que nenhum ponto de recuperação do
    produto Windows foi guardado (22 tentativas; no produto Linux, 16 guardados e 6
    recuperados no mesmo período).
    - Quando o workspace não volta da VM, o controlador depende do `parcial.patch` gravado
      pelo agente. O prompt mandava `git add -A -N . && git diff --binary > arquivo`: o
      Windows PowerShell 5.1 não tem `&&` e grava em UTF-16 o que um comando nativo imprime,
      e o patch regravado não é aceito pelo `git apply`.
    - No Windows o comando passa a ser `git add -A -N . ; git diff --binary
      --output="...\parcial.patch"`: o Git grava o arquivo, byte a byte. O prompt avisa para
      não redirecionar. O comando do Linux não muda.
    - Fora desta decisão: em 2 execuções o workspace voltou e o rascunho não foi validado
      mesmo assim; a causa não foi identificada, porque exige ler os dados de produção.
    Validação em docs/VALIDACAO.md. Não validado em VM Windows real nem com modelo real.
81. 2026-12-17: relatório por caso recusado por valor curto do ambiente de teste, aprovado
    pelo proprietário depois da análise do card 2106, parado três vezes em testes com o robô
    aprovando 14 de 14 casos.
    - Causa: `runner.MaskCaseText` mascarava valores do ambiente de teste de qualquer tamanho,
      e `NormalizeCases` recusa a identidade de caso que muda ao ser mascarada. O produto
      Windows tem um valor de 1 caractere, que faz parte do nome de qualquer suíte
      (`MFA001.robot`): todo relatório era recusado. Desde a decisão 64, as 6 rodadas de
      navegação do produto falharam assim, e o card 1608 foi encerrado sem conclusão com 4 de
      4 casos aprovados.
    - `MaskCaseText` deixa de mascarar valores de até 4 caracteres, como `security.Redact` e
      `RedactFiles`, e como a referência já dizia do ambiente de teste. Revê a decisão 64 neste
      ponto: um valor curto passa a aparecer em mensagens, configuração e seleção dos casos, e
      não tira mais a comparabilidade. Identidade que contém um valor longo continua recusada.
    - A recusa diz a regra (`runner.CaseReportError`): uma frase do controlador e, no máximo,
      a posição do caso e da tentativa, nunca texto do relatório. Vai para
      `case_results.reason`, para a mensagem da falha e para o evento da parada.
    - A recusa continua operacional (motivo `infrastructure`: sem retrabalho funcional, sem
      dispensa, dentro do limite de interrupções), mas a mensagem deixa de ser "Ambiente de
      execução indisponível", e o painel mostra "resultado não aceito pelo controlador". O
      coordenador leu a mensagem antiga como perda do ambiente e retomou o card duas vezes.
    - Decidido pelo agente: manter o motivo interno `infrastructure` em vez de criar outro,
      porque orçamento, incidentes e prova tratam esse valor; o `casos.json` recusado continua
      apagado, porque pode trazer valor não mascarado; `GateReuseContract` não muda, porque não
      há reuso de rodada em produto com ambiente de teste.
    - Fora desta decisão: o diagnóstico de erro de etapa (`runner/stage.go`) e as notas de
      andamento (`runner/progress.go`) ainda mascaram valores curtos, o que só deforma o texto
      ("MFA00[REDACTED]"); o resultado por caso incompleto continua com a mensagem de ambiente
      indisponível; demanda parada por esta causa no limite de interrupções precisa de
      orientação humana para ganhar outra tentativa.
    Validação em docs/VALIDACAO.md. Não validado em VM Windows real nem em produção.
82. 2026-12-19: o prompt avisa que o critério de um achado conhecido não muda, pedido pelo
    proprietário depois de o card 2106 perder duas rodadas de testes seguidas (85 e 130 min)
    com "o critério do achado ... não pode ser trocado".
    - Causa: `core.ConsolidateFindings` recusa o parecer que repete um achado conhecido com
      outro `criterion`, comparando o texto inteiro, e o prompt só mandava preservar os
      identificadores. O agente redigia o critério de novo (na segunda rodada, sem as aspas e
      sem duas palavras) e o parecer inteiro era recusado.
    - `runner.findingDetailsNote` e o título de ACHADOS CONHECIDOS (internal/runner/prompts.go)
      passam a dizer a regra: copiar o `criterion` como está, entendimento novo vai em
      `justification`, critério diferente é outro achado, com outro identificador.
    - O validador não muda: a comparação continua exata e o controlador não reescreve o
      critério pelo agente.
    - Fora desta decisão: a mensagem da recusa continua sem dizer a regra, e o coordenador a
      leu como decisão de escopo e perguntou a uma pessoa.
    Validação em docs/VALIDACAO.md. Não validado com agente real.
83. 2026-12-19: o controlador guarda o que está registrado em vez de recusar o parecer por
    duas regras de forma dos achados. Primeira mudança da branch `praxis_v3` (fase 1 do pivot
    aprovado pelo proprietário em 19/12/2026: parar de perder rodadas).
    - Motivo: de 14/12 a 19/12 nenhuma das 49 rodadas de testes passou, e boa parte das
      falhas era recusa de forma do parecer com o trabalho feito. O aviso da decisão 82 não
      bastou: o agente continuou podendo redigir o critério de novo.
    - Critério de achado conhecido: `core.ConsolidateFindings` deixa de recusar ("o critério
      do achado ... não pode ser trocado") e mantém no registro o critério já registrado,
      qualquer que seja o texto que a rodada mandou. O resto do achado (título, estado,
      evidência, justificativa) continua vindo da rodada. O prompt diz isso
      (`runner.findingDetailsNote`). Substitui o item "o validador não muda" da decisão 82.
    - Confirmação por quem não confirma: um parecer de análise ou desenvolvimento que traz um
      achado como `confirmed` deixa de ser recusado ("só testes ou homologação confirmam a
      resolução de um achado"); o achado entra no registro como `corrected`. A regra não
      muda: a aprovação dos testes continua exigindo a confirmação de quem testa.
    - Não muda: um defeito conhecido não vira observação, reclassificar exige justificativa,
      a evidência de uma resolução precisa citar um teste aprovado ou um artefato do parecer.
      Revisto pela decisão 92: com a regra do que devolve a demanda, testes e homologação podem
      registrar um defeito conhecido como observação, com justificativa, e o controlador o faz
      quando o defeito não tem base.
    Validação em docs/VALIDACAO.md. Não validado com agente real.
84. 2026-12-19: o parecer que o controlador não pode aceitar por forma é corrigido pelo
    agente na sessão da própria etapa, em vez de custar a etapa. Fase 1 do pivot `praxis_v3`.
    - Motivo: a etapa rodava horas, o agente entregava, e uma recusa de forma (evidência de
      achado que não cita arquivo da saída, aprovação que lista teste falho, artefato fora da
      pasta, arquivo alterado fora do permitido) descartava a rodada inteira. No card 2106
      foram 4,1 h em três rodadas de testes assim.
    - Sessão da etapa: o adaptador (deploy/adapter.mjs) recebe uma pasta de sessão
      (`PRAXIS_SESSION`) que sobrevive ao processo do harness. Etapa nova esvazia a pasta e
      começa uma conversa; reabertura (`resume` em request.json) continua a conversa gravada
      nela. Claude Code: `--session-id` na etapa e `--resume` na reabertura, com
      `CLAUDE_CONFIG_DIR` dentro da pasta. Codex: `CODEX_HOME` dentro da pasta e
      `codex exec resume`; a credencial só visita a pasta (copiada antes, devolvida à pasta de
      autenticação e apagada dela ao fim). Sem a pasta, nada é guardado, como antes
      (triagem, coordenação, chat e conferência de conta rodam assim).
    - A pasta guarda a conversa crua do agente, sem máscara. Em container é
      `runs/<rodada>/session`, montada em `/session`; existe só enquanto a rodada dura (o
      motor a remove com as cópias da rodada, e também ao subir depois de uma interrupção) e
      não entra em artefato, log nem resposta da API. Em VM mantida é `C:\w\session`, dentro
      da VM; cada etapa nova a esvazia, então a conversa de uma etapa nunca fica para a
      seguinte (independência entre desenvolvimento, testes e homologação).
    - Reabertura (`runner.Repairer`, internal/runner/repair.go): em container, um segundo
      container da mesma rodada, com o mesmo workspace, a mesma saída e a mesma sessão; em VM
      mantida, um trabalho a mais na VM que rodou a etapa, com um roteiro que preserva
      `C:\w\out`. Nunca liga outra VM nem pega outra: sem a sessão, devolve
      `runner.ErrNoSession`. VM de uso único não reabre.
    - Motor (internal/engine/repair.go): depois da etapa, `reportRefusal` confere a entrega
      com as mesmas funções que o passo usa para recusar; havendo recusa de forma,
      `repairReport` reabre a sessão com o motivo (`runner.RepairPrompt`) e valida de novo o
      que voltar. No máximo `runner.MaxRepairs` (2) reaberturas por rodada, cada uma com até
      `runner.RepairMinutes` (60) minutos para a máquina e o agente juntos, numa fase própria
      do orçamento ("correção do parecer"), fora do tempo do agente. Eram 20 minutos: em VM
      Windows sob carga, colocar o trabalho da reabertura na máquina levou de 20 segundos a
      mais de 10 minutos, e uma em cada quatro reaberturas de um lote de triagens fundas
      acabou no limite antes de o agente corrigir, com o parecer perdido. As regras de
      validação não mudam: o que continuar recusado falha a etapa com a última recusa, como
      antes.
    - É recusa de forma: o que `runner.collect` recusa depois de o harness entregar
      (`runner.ReportRefusal`), as decisões e os achados do parecer, os problemas
      preexistentes declarados, credencial ou valor do ambiente de teste na entrega, código
      alterado por etapa de leitura, arquivo fora dos padrões de teste alterado pelo testador
      e análise que pede correções. Não é: falha de máquina, de conta ou de tempo, parecer
      `blocked` e verificação obrigatória reprovada.
    - Reabertura que falha (sem sessão, erro do harness, tempo dela) não muda o resultado:
      vale a recusa original. Em VM mantida, a VM cuja reabertura falhou é descartada.
    - Registro: cada reabertura fica em `Run.Repairs` (motivo e resultado) e em eventos
      `report_repair` da demanda; o painel mostra os dois. O log e a atividade da rodada
      continuam os mesmos arquivos, com a numeração dos eventos seguida.
    - Fora desta decisão: entrega parcial quando o tempo do agente acaba (decisão 85),
      sessão mantida entre rodadas e entre etapas do mesmo papel, e reaproveitamento de
      evidência.
    - Revisto na decisão 89 (com as sessões por papel ligadas): a pasta de sessão é a do
      papel, `benches/<demanda>/<papel>/session`, e dura enquanto a demanda dura; etapa nova
      do papel retoma a conversa em vez de esvaziar a pasta. Em VM mantida a conversa entra
      em `C:\w\session` no começo do trabalho e volta ao controlador no fim; não fica na VM.
      A reabertura desta decisão e a entrega parcial da 85 continuam na mesma conversa.
    - Ajustado em 20/12/2026 (fase 4, parte 4a1), depois do lote da parte 3c: uma homologação
      perdeu a rodada por três recusas de forma seguidas, cada uma descoberta só depois de a
      anterior ser corrigida, e esgotou as duas correções. As conferências independentes do
      parecer (o que `runner.collect` recusou, decisões, regra da decisão 92, achados, problemas
      anteriores, credencial ou valor do ambiente na entrega, código alterado por etapa de
      leitura, arquivo fora dos padrões de teste, a declaração da decisão 95 e, depois dela, o
      livro da 94) rodam todas e as recusas voltam juntas, numeradas, numa correção só
      (`engine.reportRefusals`). Continuam em sequência: o que depende de outra conferência (o
      livro espera a declaração da 95, que define as ressalvas) e o que para no primeiro erro
      dentro de um mesmo validador (`core.ValidateReport`, `core.ValidateFindings`). Quando o
      parecer nem chegou (JSON inválido, ausente), só essa recusa volta.
    Validação em docs/VALIDACAO.md. Não validado: `codex exec resume` com o Codex real e
    conta real, a reabertura numa VM Windows real e um agente real corrigindo uma recusa
    real.
85. 2026-12-20: quando o tempo do agente acaba, a sessão dele é reaberta para uma entrega
    parcial, em vez de a etapa terminar sem nada. Fase 1 do pivot `praxis_v3`.
    - Motivo: uma etapa que estourava o tempo perdia tudo o que o agente já tinha comprovado
      (no card 2106, uma rodada de testes de 4 h; na produção desde 10/12, cerca de 23 h em
      rodadas assim). O agente era cortado sem poder dizer o que achou.
    - Motor (internal/engine/repair.go, `partialDelivery`): se a etapa terminou só porque o
      tempo do agente acabou (não por pausa, parada do controlador, limite da rodada inteira
      nem falha de máquina), o orçamento da rodada ganha um contexto vivo de novo
      (`runner.ExtendAfterAgent`) e a sessão é reaberta com `runner.PartialPrompt`: o agente
      é avisado de que foi interrompido, não começa trabalho novo e entrega o parecer do que
      já comprovou. A reabertura tem `runner.PartialMinutes` (15) minutos, na fase "correção
      do parecer" do orçamento; ao agente são ditos 10. Só o prazo do agente é levantado: os
      limites das fases seguintes, o da rodada inteira e o cancelamento por uma pessoa
      continuam valendo.
    - O que acontece com o parecer parcial:
      - `changes_requested` (testes ou homologação já acharam defeito): a etapa segue com
        ele, como qualquer devolução. O defeito volta ao desenvolvimento sem refazer a etapa.
      - `passed`: segue como qualquer aprovação, com as mesmas validações e verificações. O
        prompt só admite se tudo o que a aprovação exige já estava comprovado.
      - `blocked` com problema preexistente ou item não verificável: segue para a decisão
        humana, como sempre.
      - `blocked` sem nada a decidir: a etapa termina pelo limite de tempo, exatamente como
        antes, e o parecer fica registrado na rodada para quem continuar.
      O parecer parcial passa pelas mesmas validações de qualquer parecer, inclusive a
      correção de forma da decisão 84.
    - Sem parecer parcial (sem sessão, harness que não responde, tempo da reabertura) nada
      muda: a etapa termina pelo limite de tempo.
    - Container: o container da etapa é encerrado pelo limite, como antes; a pasta de sessão
      e a saída ficam no host e um segundo container reabre a conversa.
    - VM mantida: o controlador encerra o harness e não o trabalho. Ele grava `agent.stop` na
      pasta do trabalho; o adaptador vê o arquivo (`PRAXIS_STOP`), encerra o harness e o que
      ele iniciou (`taskkill /t /f`) e sai com 124; o roteiro da etapa devolve a saída e o
      workspace como em qualquer trabalho. Se o trabalho termina em até 5 minutos
      (`stopGrace`), a VM fica, com o workspace conhecido e a sessão da etapa, e o orçamento
      não é congelado. Se não termina, vale o comportamento anterior: a falha é congelada e a
      VM é descartada. Efeito colateral desejado: a VM e o que foi compilado nela deixam de
      ser jogados fora a cada tempo esgotado, e o workspace volta mesmo sem parecer parcial.
    - Registro: `Run.Partial` (`delivered`, `kept` ou `failed`) e eventos `partial_delivery`
      da demanda; o painel mostra os dois.
    - Fora desta decisão: aumentar ou repartir o tempo das etapas, e a sessão mantida entre
      rodadas (fase seguinte do plano).
    Validação em docs/VALIDACAO.md. Não validado: a interrupção numa VM Windows real
    (`taskkill` na árvore do harness, entrega do workspace depois dela) e um agente real
    entregando o parecer parcial dentro do Praxis; o Claude Code real foi conferido fora do
    Praxis (processo morto no meio de um comando e sessão reaberta com `--resume`).
86. 2026-12-20: o controlador confere o ambiente de teste do produto antes de iniciar o
    agente de cada etapa; ambiente fora não gasta agente nem conta como falha do trabalho.
    Fase 1 do pivot `praxis_v3`.
    - Motivo: ambiente quebrado (base travada, pasta do sistema em teste com arquivos
      incompatíveis, servidor fora) só era descoberto pelo agente, depois de horas, e a
      rodada terminava como falha ou bloqueio da demanda. No card 2106 foram duas rodadas
      de testes assim (3,9 h).
    - Cadastro: o produto ganha `environment_check` (um comando) e
      `environment_check_seconds` (5 a 900; 120 quando vazio). Opcional: sem comando, nada
      muda. O comando deve ser curto e dizer só se o ambiente está utilizável agora (o banco
      responde, o sistema em teste abre); não é verificação da demanda.
    - Onde roda: no adaptador (deploy/adapter.mjs), na máquina da etapa (container ou VM),
      no workspace, com o ambiente de teste do produto carregado e sem a credencial do
      agente, antes de o harness começar. Vale o cadastro do momento em que a etapa começa,
      não o congelado na demanda. Reabertura de sessão (decisões 84 e 85) não confere.
      Triagem, coordenação, chat e conferência de conta também não.
    - Falhou ou não terminou no tempo: nenhum harness é iniciado. O adaptador grava
      `environment.json` na pasta de saída e sai com 94. `runner.collect` só trata como
      falha da conferência a etapa que tinha comando, não era reabertura e cujo trabalho
      terminou com 94: aí lê o arquivo, remove-o (não é artefato) e devolve
      `runner.EnvironmentError` com o fim da saída do comando, mascarada com os segredos da
      rodada. Arquivo ilegível ou ausente com saída 94 ainda é ambiente fora, sem o detalhe.
      Um `environment.json` deixado por um agente, sem a saída 94, é arquivo comum da etapa. Em VM mantida esse trabalho terminou
      sozinho: o orçamento da rodada não é congelado e a VM fica para a próxima conferência.
    - Motor (internal/engine/environment.go): a rodada fica registrada como falha, com o
      motivo. A demanda volta para a fila com `EnvironmentWait` e a etapa recomeça sozinha,
      do mesmo commit, depois de 2, 5, 10, 20 e 30 minutos (uma espera a cada conferência
      que falha em sequência). Não conta ciclo, devolve a tentativa do limite de execução,
      não entra na contagem de falhas operacionais nem na nova tentativa de infraestrutura e
      não chama pessoa nem coordenador. Na sexta falha seguida a demanda para como erro, com
      o que a conferência disse, e aí segue o caminho normal de uma parada.
    - Qualquer etapa que passa da conferência zera a espera. Pausar ou retomar a demanda
      também: a liberação confere na hora.
    - Ampliado pela decisão 89: a espera pela conta do papel usa o mesmo mecanismo do quadro,
      com `wait_kind: role_account`. A entrada que retoma a conversa do papel confere o
      ambiente como uma etapa nova; só a reabertura (84 e 85) não confere.
    - Painel: o quadro mostra "Aguardando o ambiente de teste até HH:MM" entre as esperas que
      se resolvem sozinhas (`wait_kind: environment`), a demanda mostra o que a última
      conferência disse, e o histórico tem os eventos `environment_wait`.
    - Revisto pela decisão 93: com as verificações uma vez por commit ligadas, o controlador
      também roda a conferência logo depois de uma verificação oficial reprovar por falha
      funcional, pelo executor das verificações; se ela falhar, a reprovação não vira resultado
      do commit e a demanda entra nesta mesma espera, sem ciclo.
    - O que esta decisão não faz: não conserta o ambiente (reiniciar a base, restaurar a
      pasta); isso é a recuperação automática da fase 5 do plano. Não confere antes das
      verificações oficiais do controlador. E não substitui o limite de tempo por comando no
      banco, que o ensaio de 19/12 mostrou não resolver a trava conhecida (o
      `StatementTimeout` de 20 s não interrompeu a recursão sem fim de um gatilho da base).
    Validação em docs/VALIDACAO.md. Não validado: o comando rodando numa VM Windows real
    (`cmd /d /c` no arquivo gerado e `taskkill` no tempo esgotado) e um produto real com o
    comando cadastrado.
87. 2026-12-20: em container, o adaptador que roda é sempre o do controlador em execução,
    entregue a cada trabalho, e não o que a imagem do produto trouxe quando foi construída.
    Fase 0 do pivot `praxis_v3`.
    - Motivo: o adaptador (deploy/adapter.mjs) era copiado para dentro de `praxis-runner:local`
      e as imagens dos produtos Linux derivam dela e são reconstruídas à mão, raramente. Depois
      da publicação da fase 1, duas imagens de produto continuavam com o adaptador antigo, sem
      a conferência do ambiente nem a parada e a reabertura de sessão: as decisões 84, 85 e 86
      não valiam para esses produtos. Nas VMs Windows isso já não acontecia, porque o
      controlador grava `deploy.Adapter` em cada trabalho.
    - Mecanismo (internal/runner/adapter.go e `Docker.execute`): antes de criar o container, o
      controlador grava o `deploy.Adapter` embutido em `runs/<id>/adapter/adapter.mjs`, dentro da
      pasta da rodada que já é mapeada para o caminho do host (`HostRoot`), e monta esse arquivo
      só leitura sobre `/opt/praxis/adapter.mjs`. O comando do container passa a ser
      `node /opt/praxis/adapter.mjs` com `--entrypoint node`, como já era. A cópia é apagada ao
      fim do trabalho e também pela limpeza de uma rodada interrompida (`cleanupAuth`).
    - Vale para todo trabalho de agente em container, porque todos passam por `Docker.execute`:
      etapa, reabertura de sessão (decisões 84 e 85), triagem, coordenação, chat, conferência
      de conta e pergunta de código. As verificações oficiais rodam `/bin/sh -lc` e não usam o
      adaptador; nada muda nelas.
    - Imagem de produto sem `/opt/praxis/adapter.mjs`, sem a pasta `/opt` ou com ENTRYPOINT
      próprio: o adaptador é montado mesmo assim (o Docker cria o ponto de montagem) e o
      `--entrypoint` do controlador substitui o da imagem. A imagem continua precisando de
      `node` e dos CLIs dos agentes.
    - O `COPY` do adaptador em deploy/runner.Dockerfile fica só para quem roda a imagem à mão.
      Uma mudança no adaptador deixa de exigir reconstruir `praxis-runner:local` e as imagens
      derivadas: substitui a última frase do item "Ao trocar um padrão" da decisão 76.
    - A ferramenta de navegação (deploy/navegador) já era entregue a cada execução, e o núcleo
      de testes de interface (deploy/robo) só vai para as VMs Windows. Os testes de test/ não
      entram nas imagens dos produtos.
    - Risco conhecido e não resolvido: as imagens dos produtos continuam acopladas às versões
      do que é instalado nelas (Claude Code 2.1.330, Codex 0.171.0, Playwright 1.58.2, Node 24,
      Go e Python da base). Um adaptador novo que dependa de uma opção nova de um CLI só vale
      depois de reconstruir as imagens; isso continua manual e sem aviso.
    Validação em docs/VALIDACAO.md. Não validado: as imagens reais dos produtos (não foram
    abertas nem reconstruídas) e um Docker com remapeamento de usuário ou rootless.
88. 2026-12-20: o controlador calcula as métricas de fluxo (a régua das fases do pivot) e as
    passagens de cada demanda por etapa. Fase 0 do pivot `praxis_v3`: a medição nas demandas
    substitui o replay de cards reais do plano original.
    - Motivo: o plano mede cada fase por rodadas com resultado funcional, horas de agente por
      PR, demandas que chegam a PR e paradas que esperam pessoa, e o proprietário pediu para
      saber quantas vezes o card foi e voltou em cada etapa. Até aqui os números eram tirados à
      mão, por script, da API.
    - Cálculo puro (internal/engine/flow.go, `engine.Flow`), sobre demandas, execuções e
      eventos, num período [de, até) e opcionalmente num produto. Conta só rodadas de etapa
      com agente (`core.StageRun`: análise, desenvolvimento, testes, homologação). Iniciada é
      `StartedAt` no período; terminada é `FinishedAt` no período; horas são o relógio da rodada
      (`FinishedAt - StartedAt`, com preparação e verificações), o único dado que cobre todo o
      histórico.
    - Resultado funcional (`core.Functional`): `passed`, `changes_requested`, ou `blocked` com
      parecer (`Run.Report`), isto é, um parecer sobre o trabalho que o controlador aceitou. A
      taxa é funcionais sobre as terminadas menos as da classe `environment` (nenhum agente
      começou, decisão 86); essas aparecem à parte, com quantidade e horas.
    - Rodadas sem resultado, numa lista fechada (`core.LostClasses`): `environment`, `refused`
      (entrega recusada pelo controlador: o parecer, inclusive depois das correções da decisão
      84, ou os arquivos que o agente deixou no workspace da VM, como nome, tipo, repetição ou
      tamanho que o controlador não aceita), `timeout` (tempo esgotado sem parecer),
      `unfinished` (o agente parou sem concluir e sem nada para uma pessoa decidir), `account`
      (credencial ou cota), `infrastructure` (container, boot e preparo da VM, transporte do
      workspace de e para a VM quebrado, comando git do controlador, falta de recurso, sessão
      das verificações perdida), `gates_interrupted`, `restart` (reinício do controlador),
      `cancelled` (pausa, cancelamento ou parada), `other` e `unrecorded` (sem registro da
      causa). Rodada `blocked` sem parecer (parada antes do agente) é `other`.
    - Daqui para frente a classe é gravada na rodada (`Run.Lost`, opcional) no fim de
      `Engine.Step`, pelo tipo do erro (`errors.As`/`errors.Is`: `runner.EnvironmentError`,
      `runner.ReportRefusal`, `context.DeadlineExceeded`, `runner.InfrastructureError` e os
      sentinelas de VM, o erro do agente, `unfinished`), sem mudar como a etapa roda; o
      ramo operacional das verificações grava `gates_interrupted` e `Recover` grava `restart`.
      Para o histórico, sem o campo, a classe sai do texto de `Run.Error` e do `Status`
      (`engine.lostByText`): os prefixos e formatos são os das mensagens do código (o git do
      controlador pelo formato `git <comando>: ...` de internal/gitops; a VM mantida que não
      ficou pronta e o transporte do workspace não têm tipo, e também na rodada nova saem do
      texto). O que não casa com nenhuma regra fica em `other`; falha sem texto e sem marca das
      verificações fica em `unrecorded`. Nada é reescrito no banco.
    - Histórico da instalação em 20/12/2026, medido pelo orquestrador com o gancho abaixo
      (127 demandas, 1.284 execuções, 1.035 rodadas de etapa terminadas, 681 funcionais, taxa
      0,66), antes do ajuste das regras de texto: `refused` 63, `timeout` 57, `unfinished` 55,
      `cancelled` 62, `account` 35, `restart` 25, `infrastructure` 14, `gates_interrupted` 6,
      `other` 37, `unrecorded` 0, `environment` 0. Os 37 de `other` eram sobretudo erros do
      git do controlador, boot de VM mantida e arquivos recusados no workspace devolvido pela
      VM. Com as regras atuais, no mesmo histórico: `refused` 82, `infrastructure` 31 e
      `other` 1; as outras classes não mudaram.
    - Rodadas salvas pela fase 1: tentativas e sucessos da correção na sessão (`Run.Repairs`,
      decisão 84) e da entrega parcial (`Run.Partial`, decisão 85).
    - Demandas: com rodada iniciada no período; com o primeiro `pr_open` no período (sem o
      evento, uma demanda com `PRURL` usa o fim da sua última rodada e é contada à parte);
      horas de rodada do período por PR; horas da vida inteira dessas demandas por PR; e da
      criação da demanda ao PR, mediana e máximo.
    - Paradas esperando pessoa: os eventos de `core.StopKinds` no período, por tipo. A espera
      vai até o evento seguinte da demanda que encerra uma parada (`stopEnders`, a mesma regra
      do dossiê do coordenador); sem ele a parada é contada como aberta e fica fora das horas.
    - Passagens (`core.StagePasses`): quantas vezes a demanda entrou na etapa, com as rodadas
      ordenadas pelo início e rodadas seguidas da mesma etapa contadas uma vez (nova tentativa
      não é volta). No período: média e máximo entre as demandas que entraram na etapa.
    - API: `GET /api/v1/metrics/flow?from=AAAA-MM-DD&to=AAAA-MM-DD&product=<id>`, com a mesma
      permissão de leitura do quadro. Dias no fuso da instalação; sem datas, os últimos 7
      dias; até 366 dias. A resposta traz só números e os nomes das classes: nenhum título,
      texto de erro ou identificador de demanda ou rodada.
    - Painel: tela "Fluxo", em Operação, com dois períodos lado a lado e datas editáveis
      (na URL), por produto, em tabelas. O quadro manda `entries` em cada etapa do card e o
      card mostra as passagens só quando alguma passa de 1; o detalhe da demanda recebe
      `passes` e mostra sempre a linha "Passagens por etapa". O ciclo (`Iteration`) continua
      como antes: ciclo conta voltas do desenvolvimento, passagem conta entradas em cada etapa.
    - Para conferir a classificação num histórico real sem ler os dados, há o teste
      `TestFlowOfAHistory` (internal/engine/flow_history_test.go): só roda com
      `PRAXIS_FLOW_DB=<cópia do praxis.db>`, abre o arquivo só leitura, não pede a chave do
      cofre e imprime só agregados e, para `other` e `unrecorded`, os 25 começos de erro mais
      frequentes (60 caracteres, dígitos trocados por `#`).
    - Fora desta decisão: mudar limites de ciclo, mexer em como as etapas rodam, gráficos e
      exportação.
    Validação em docs/VALIDACAO.md. Não validado: a classificação pelo tipo do erro
    (`Run.Lost`) numa rodada real e a tela num navegador.
89. 2026-12-20: cada papel da demanda tem a sua conversa e a sua conta, e cada volta retoma a
    conversa em vez de começar outra. Fase 2 do pivot `praxis_v3`, parte 2a.
    - Motivo: cada rodada começava do zero (conta sorteada, sessão nova). Na linha de base da
      fase, com quatro cards pequenos, os dois que não convergiram foram assim: o testador e o
      homologador, sem lembrar o que já tinham examinado, acharam defeitos novos a cada ciclo
      (1, depois 3, depois 6), cada vez mais longe do pedido, e o desenvolvedor, também do zero,
      corrigia um e abria outro. O proprietário pediu a mesma sessão por papel, com
      desenvolvimento e testes separados.
    - Papéis (`core.RoleOf`): `dev` (análise e desenvolvimento, na mesma conversa), `qa`
      (testes) e `review` (homologação). Publicação, triagem, coordenação e chat não têm papel
      e rodam como antes. A conversa de um papel nunca é montada na máquina de outro.
    - Onde fica: `benches/<demanda>/<papel>/session` na pasta de dados do controlador, fora do
      container e da VM; `PRAXIS_SESSION` aponta para ela como na decisão 84. Em container é
      montada em `/session`; em VM mantida o trabalho copia a pasta para `C:\w\session` no
      começo e de volta no fim (`robocopy /MIR`), e o controlador só troca a pasta do papel
      quando a cópia voltou inteira (`session.failed` ausente); senão a pasta fica como estava
      antes do trabalho. VM de uso único monta a pasta do papel no compartilhamento. A conversa
      nunca fica na VM.
    - Conta fixa por papel (internal/engine/roleaccount.go, `chooseFor`): a etapa de um papel
      que já tem conversa pega a conta dele sempre que ela pode rodar e a independência entre
      papéis (decisão 8, `teamPossible`) continua possível. Se a conta está ocupada noutra
      demanda, ou numa espera de cota que termina dentro do prazo, a demanda espera por ela
      até `role_account_wait_minutes` (15) desde o começo da espera: fica em
      `waiting_agent` com `Demand.RoleWait` e o quadro mostra "Aguardando a conta do papel
      (Nome, ocupada noutra demanda|sem cota por pouco tempo) até HH:MM"
      (`wait_kind: role_account`, o mecanismo da decisão 86). Passado o prazo, ou se a conta
      não pode rodar de jeito nenhum (desligada, em quarentena, sem a função, espera de cota
      mais longa), o sorteio de sempre escolhe outra e o papel começa conversa nova com o
      motivo `account`. Uma rota nova pedida por pessoa (`RouteFresh`) também sorteia. A
      análise sem conversa prefere, sem obrigar, uma conta que também possa desenvolver.
    - Quando a conversa recomeça (`core.SessionPlan`, nesta ordem): bancada removida
      (`removed`), primeira entrada (`first`), harness trocado (`harness`), conta trocada
      (`account`), teto de entradas (`ceiling_entries`, `session_max_entries`, 8), teto de
      tamanho da conversa (`ceiling_size`, `session_max_mb`, 64 MiB) e pasta sem conversa
      (`lost`). Troca de modelo no mesmo harness continua a conversa.
    - Tamanho da conversa (correção de 20/12/2026, achada com agentes reais: a pasta do Codex
      tinha 41 a 43 MB depois de uma entrada, quase tudo cache do próprio Codex):
      `runner.SessionBytes` conta só as pastas de conversa de cada harness, `claude/projects/`
      (Claude Code) e `codex/sessions/` e `codex/archived_sessions/` (rollouts do Codex; nomes
      conferidos nas cadeias do binário do Codex 0.171, sem rodá-lo). Configuração, estado e
      cache do harness não contam; o teto, o registro (`bytes`) e o painel usam esse número. Os
      caches do Codex (`codex/plugins/`, `codex/cache/`) ficam guardados, porque a retomada pode
      usá-los, e a máscara não os percorre; ela continua passando por todo o resto da pasta
      (conversas, `history.jsonl`, logs, `.claude.json`). Limite conhecido: arquivos binários do
      harness (os SQLite de estado e de log do Codex) não são mascarados, porque a máscara só
      reescreve texto UTF-8 válido; e, em VM, os caches vão e voltam com a conversa a cada
      trabalho.
    - Prompt de volta (internal/runner/volta.go, `ReturnPrompt`): começa com "VOLTA À
      DEMANDA: <papel>, <n>ª entrada desta conversa" e traz só o que mudou desde a última
      entrada daquele papel: o ambiente (quente ou refeito, e por quê), a passagem da análise
      para o desenvolvimento, as partes do pedido e das regras que mudaram (por hash de cada
      seção do prompt completo, `StablePrompt`), a recuperação de trabalho, e por papel: para
      o desenvolvimento, as etapas que entregaram desde então, o diff, as orientações
      humanas novas e as correções pedidas; para testes e homologação, o commit novo, o
      `git diff --stat` e `input/volta.patch` desde o commit que aquele papel examinou por
      último, "RESPOSTA A CADA ACHADO QUE VOCÊ ABRIU" com o estado e a resposta do
      desenvolvimento a cada achado dele (e a regra de não reabrir com outro nome um achado
      corrigido), os outros achados conhecidos, "FOCO DESTA ENTRADA" (defeito novo só conta se
      reproduzido nesta entrada e no que o diff mudou, ou se for regressão do que o papel viu
      funcionando; o resto vai como observação) e um lembrete do formato do parecer. É regra
      de prompt: a validação dos pareceres não muda.
    - Conversa nova (primeira entrada ou recomeço) recebe o prompt completo de sempre e, quando
      o papel já teve conversa, "NOTAS DE PASSAGEM" (`HandoffSection`): o que o papel já
      entregou, os achados abertos e confirmados e onde estão as notas dele. Não há turno
      extra na conversa velha para resumir.
    - Notas do papel: `benches/<demanda>/<papel>/notas`, montadas como `PRAXIS_PROGRESS`, lidas
      e estendidas por toda entrada do papel até a demanda terminar ("NOTAS DO SEU PAPEL"). As
      notas de andamento de antes (decisão 27) são copiadas uma vez para a pasta do papel. O
      `parcial.patch` do checkpoint (decisão 61) continua só da execução atual: sai quando a
      etapa entrega e na recuperação depois de um reinício.
    - Retomada que falha (deploy/adapter.mjs): se a retomada termina com erro antes de qualquer
      trabalho (nenhuma ferramenta usada, nenhum resultado), o adaptador põe a conversa de lado
      (`.anterior`), avisa "A conversa do papel não pôde ser retomada; o agente tenta uma
      conversa nova com o prompt completo" e roda uma conversa nova com `input/prompt-full.txt`.
      Se a nova trabalha, a velha é apagada e a rodada fica como conversa nova com motivo
      `lost`; se a nova também não trabalha, a velha volta e vale o erro original da retomada
      ("A conversa nova também não começou: vale o erro da retomada da conversa do papel").
      A segunda tentativa é parte da mesma rodada: não conta rodada nem passagem.
    - O que o adaptador diz (`out/praxis-session.json`, lido e apagado pelo controlador):
      `mode` (`new`/`resumed`), `fallback`, `harness_id` (8 primeiros caracteres do id da
      conversa), `context_tokens` (o contexto da primeira chamada, só Claude Code),
      `compactions` (resumos automáticos do Claude Code) e `worked`. Só uma entrada que
      trabalhou (e, em VM, cuja conversa voltou) conta como entrada da conversa.
    - Segurança da conversa: a credencial só visita a pasta, como na decisão 84
      (`CleanSession` apaga `codex/auth.json` e `claude/.credentials.json` depois de cada
      entrada e na varredura). Depois de cada entrada a conversa guardada é mascarada pelos
      valores exatos da credencial, da renovada e do ambiente de teste
      (`security.RedactValues`, o mesmo piso de mais de 4 caracteres do log), linha a linha; numa
      linha de JSON só as strings que contêm um valor são reescritas, e todo o resto da linha fica
      byte a byte. A pasta nunca é servida nem copiada para a rodada, e nenhum caminho dela vai
      para evento, erro ou resposta da API.
    - Máscara sem padrão genérico (correção de 20/12/2026, vista em produção): a máscara usava
      `security.Redact`, que além dos valores exatos troca o padrão genérico de chaves
      (`sk-` e 16 caracteres, sem caixa, e os outros de `secretPattern`). O rollout do Codex
      guarda o raciocínio cifrado em `encrypted_content`, base64 url-safe com `-` e `_`, onde
      "sk-" seguido de 16 caracteres aparece por acaso (uns 15% a cada 10 mil caracteres): a
      máscara trocava o trecho por `[REDACTED]`, o servidor recusava a conversa inteira ("The
      encrypted content for item rs_... could not be verified") e a retomada caía na conversa
      nova (`lost`). Agora a conversa guardada só perde os valores exatos, e o que o provedor
      verifica nunca é alterado: o valor de `encrypted_content` e de `signature` em qualquer
      lugar, e inteiros os blocos `reasoning` do Codex (o resumo volta com o conteúdo cifrado)
      e `thinking`/`redacted_thinking` do Claude Code. Log, artefatos e o resto do projeto
      continuam com `security.Redact`. Limite conhecido: um valor exato que o agente tenha
      escrito dentro de um desses blocos fica na conversa guardada, porque alterá-lo custa a
      conversa; a pasta é 0700, nunca servida e apagada com a demanda. O CLI falso do Codex e
      do Claude Code grava em cada turno um bloco selado com "Sk-" e 20 caracteres e recusa a
      retomada se ele mudou, para os testes de Docker pegarem esse defeito. O valor exato é
      procurado cru e como fica dentro de uma string JSON, nas duas formas: a do Go, que escapa
      `<`, `>` e `&`, e a dos harnesses (`JSON.stringify`), que não escapa esses três; sem a
      segunda, um segredo com `"` ou `\` e um desses três ficava na conversa.
    - Registro: `Run.Session` (`role`, `mode` `resumed`/`new`, `reason`, `number`, `entry`,
      `bytes`, `harness_id`, `context_tokens`, `compactions`, `bench`, `bench_reason`),
      `Demand.Bench.Roles` (conta, harness, número da conversa, entradas, tamanho, último
      commit e rodada do papel) e eventos `session_resumed`/`session_new` por rodada. O
      detalhe da rodada mostra "Sessão: retomou a conversa do papel" ou "começou conversa
      nova (motivo)", com o id curto, o contexto da primeira chamada e a bancada; a demanda
      mostra "Sessões dos papéis" e o botão "Recomeçar sessões e bancada"
      (`POST /demands/{id}/bench/reset`, `demands.operate`, recusado enquanto a etapa roda,
      evento `bench_reset` com quem pediu).
    - Medição (decisão 88): `sessions` em `GET /metrics/flow` e na tela Fluxo separa as
      rodadas que retomaram, as que começaram conversa nova e as de antes da fase ("sem
      registro"): taxa funcional, mediana de minutos de agente, achados novos por entrada de
      testes e de homologação, motivos de conversa nova, bancada quente e fria com a mediana
      do preparo, e por demanda com PR as entradas por etapa até o PR.
    - Interruptor: `role_sessions: "off"` em Recursos volta exatamente ao comportamento de
      antes (sessão da rodada, notas da etapa, prompt completo, sorteio). Ligado por padrão;
      configurações salvas antes valem como ligado com os padrões.
    - Compatibilidade: demanda em curso sem `bench` começa conversa nova com motivo `first`
      na próxima etapa; registros antigos carregam como antes.
    - O que esta decisão substitui: o "retrabalho prefere a identidade anterior" da decisão 8
      (o papel fica com a sua conta); "guardaria sessão ... entre etapas" da decisão 10 (a
      conversa do papel passa entre etapas, fora da VM, sem credencial); o registro de
      andamento por etapa da decisão 27; a pasta de notas por candidato da decisão 61; "o
      testador tem sessão nova" da decisão 63; a pasta de sessão que dura a rodada da decisão
      84. Amplia a 75 (`volta.patch`) e a 86 (`wait_kind: role_account`).
    - Fora desta decisão: limitar o que conta como defeito (fases 3 e 4 do plano) e a bancada
      da VM Windows sobrevivendo à troca de VM (decisão 91, parte 2b).
    Validação em docs/VALIDACAO.md. Não validado: a retomada com o Claude Code e o Codex reais
    (`--resume` e `codex exec resume` numa entrada seguinte, conta real), a cópia da conversa
    numa VM Windows real e a espera pela conta do papel numa instalação com várias demandas.
90. 2026-12-20: em container, o workspace e o cache de cada papel passam de uma entrada do
    papel à seguinte. Fase 2 do pivot `praxis_v3`, parte 2a.
    - Motivo: cada entrada refazia o workspace do zero e reinstalava dependências e
      recompilava. Com a conversa retomada (decisão 89), o agente espera achar o ambiente que
      deixou.
    - Onde fica: `benches/<demanda>/<papel>/workspace`, `cache` e `stamps.json`, só em produto
      Linux. Em VM o workspace continua o da VM mantida da demanda, um só para todos os papéis
      (decisão 28); a decisão 91 (parte 2b) faz ele sobreviver à troca de VM.
    - Começo da entrada (internal/engine/bench.go, `restore`): o controlador faz o snapshot do
      commit candidato como sempre, com os carimbos de data dos arquivos versionados que não
      mudaram (`stamps.json`), e move para dentro dele, do workspace que o papel deixou, só o
      que o Git ignora no snapshot novo (`git check-ignore --no-index`, por nível: uma pasta
      ignorada vai inteira). O resto do workspace velho é descartado: os arquivos versionados
      são sempre os do commit. A rodada registra bancada `warm` (`restored`) ou `cold`
      (`first`, `interrupted`, `trimmed`, `discarded`).
    - Cache: `cache` montada em `/cache`, com `PRAXIS_CACHE`, `XDG_CACHE_HOME` e as pastas de
      cache de npm, yarn, Go, pip e NuGet apontadas para ela.
    - Fim da entrada (`keepWorkspace`): o workspace da rodada é renomeado para a bancada do
      papel (mesmo disco, sem cópia), também quando a etapa falhou. Entrada cortada por um
      reinício do controlador não guarda o workspace: a seguinte vem fria (`interrupted`).
    - As verificações oficiais do controlador continuam rodando em cópia limpa do commit, como
      antes: resultado oficial não depende de bancada quente.
    - Vida: a bancada inteira (conversas, notas, workspaces, caches) é apagada quando a demanda
      termina (PR aberto, cancelada, concluída, desistida), depois de `bench_idle_days` (7)
      sem entrada, pelo botão "Recomeçar sessões e bancada" e pela varredura (ao subir e a cada
      10 minutos), que também apaga bancada de demanda que não existe mais. Demanda reaberta
      depois disso começa conversa nova com o motivo `removed`. Evento `bench_removed` quando
      não é o fim da demanda.
    - Teto de disco: `bench_max_gb` (20) por demanda. Passou, o controlador apaga os workspaces,
      caches e carimbos de todos os papéis da demanda (as conversas e as notas ficam), registra
      `bench_trimmed` e a próxima entrada vem fria com o motivo `trimmed`.
    - Fora desta decisão: VM Windows (parte 2b, decisão 91) e pastas de compilação fora do
      workspace (`Product.BenchPaths`, não feito: a compilação do ERP fica numa pasta ignorada
      dentro do workspace).
    Validação em docs/VALIDACAO.md. Não validado: um produto Linux real com dependências
    pesadas e o ganho de tempo medido com agentes reais.
91. 2026-12-20: em VM Windows, o que o Git ignora no workspace da VM da demanda (a saída de
    compilação) sobrevive à troca de VM. Fase 2 do pivot `praxis_v3`, parte 2b.
    - Motivo: a VM mantida guarda a compilação só enquanto é a mesma VM (decisão 28); numa
      demanda real a VM foi trocada três vezes num dia e cada troca recompilou o sistema
      (uns 2 minutos por biblioteca, dezenas delas).
    - Onde fica: `benches/<demanda>/vm/`, uma por demanda, de todos os papéis, como o
      workspace da VM: `workspace/` (só o que o Git ignora, como a VM deixou no último
      trabalho), `stamps.json` (as datas que a VM tinha para os arquivos versionados iguais ao
      commit) e `mirror` (o nome da VM que a bancada segue). O controlador abre a pasta no
      começo da etapa com as sessões por papel ligadas; sem a pasta o executor não guarda nada.
      A conversa de cada papel continua em `benches/<demanda>/<papel>/session` e vai e volta a
      cada trabalho (decisão 89).
    - Guardar (internal/runner/vmbench.go, `keepBench`): depois de cada trabalho da VM que a
      bancada segue (etapa ou verificação) cuja entrega parcial veio completa, entram as linhas
      `C` da lista devolvida que o Git ignora no workspace do trabalho (link físico para o
      arquivo entregue quando o disco deixa, cópia senão, nunca através de um link) e saem as
      linhas `D`; depois, `stamps.json`. Não passa nada novo pela VM: é a entrega que ela já
      fazia. Falha ao guardar não custa a etapa: a bancada é descartada (evento
      `bench_vm_discarded`) e a próxima VM nova vem fria (`discarded`).
    - Semente (`plantSeed`): no primeiro trabalho de uma VM nova para a demanda, numa etapa ou
      verificação com a bancada ligada, o controlador escolhe da bancada só arquivos comuns que
      o Git ignora no commit do trabalho, que o snapshot não tem em nenhuma caixa de letras,
      que não ficam sob um arquivo do commit e que o Windows aceita. Nome reservado (`CON`,
      `AUX`, `COM1`...), caractere inválido, ponto ou espaço no fim de uma parte, caminho acima
      de 259 caracteres em `C:\w\workspace` e links ficam de fora: contados na rodada,
      nomeados no log, evento `bench_vm_skipped`. Os arquivos vão em `seed.N.tar` e entram na
      lista do workspace; o `workspace.ps1` extrai depois do workspace com `tar -k` (nunca
      substitui um arquivo) e grava `seed.ok` com o tempo. A bancada passa a ter só o que a VM
      recebeu e a seguir a VM nova.
    - Semente que falha não custa a etapa: a VM apaga os arquivos da semente que estão como a
      semente os trouxe, grava `seed.failed` e o trabalho segue frio. O controlador descarta a
      bancada (a próxima VM não cai na mesma falha) e a VM serve só esse trabalho, porque a
      extração pode ter deixado um arquivo cortado. Evento `bench_vm_seed_failed`.
    - Datas: quando a VM da demanda não existe mais (`Keeper.Stamps` vazio), o snapshot usa
      `stamps.json`: um versionado com o mesmo blob ganha a data que tinha na VM anterior e a
      saída de compilação da semente, que mantém as datas dela, não parece velha. Versionado de
      conteúdo diferente ganha a data do snapshot, mais nova, e é recompilado.
    - Registro: bancada quente `vm_restored` ("VM nova com a bancada da demanda restaurada"),
      ao lado de `vm_kept`, e fria `vm_new`, `trimmed` ou `discarded`. O que vale é o que o
      executor viu (a VM pode ter sido trocada ou a semente pode ter falhado). A rodada guarda
      `bench_files`, `bench_bytes`, `bench_skipped` e `bench_seed_ms`, que o detalhe da rodada
      mostra; a tela Fluxo ganhou "Bancada por motivo" (`sessions.by_reason`, rodadas e
      mediana da preparação por motivo).
    - Teto e vida: a bancada da VM conta no `bench_max_gb` da demanda. Passou, depois do passo
      ela é descartada (`Bench.vm_lost: trimmed`, evento `bench_trimmed`); as conversas ficam;
      a VM em uso continua com o workspace dela, mas a bancada deixa de segui-la, e a próxima
      VM nova vem fria (`trimmed`). É apagada com o resto da bancada da demanda (decisão 90).
    - Verificações oficiais: continuam no workspace da VM mantida, como na decisão 28. A semente
      só reproduz numa VM nova o estado que a anterior tinha (o que o Git ignora como ela
      deixou, os versionados do commit, as datas da VM anterior só para conteúdo igual), então
      a verificação vê o que veria se a VM não tivesse sido trocada. Ela pode dar resultado
      diferente de uma VM fria só se a ferramenta de compilação confiar numa saída velha, o que
      já vale hoje para a VM mantida; o que fica de fora da semente só pode faltar, e falta
      força compilação. Para um produto em que isso não seja aceitável: desligar as sessões
      por papel em Recursos ou recomeçar a bancada da demanda.
    - Revê a decisão 28 (o que o Git ignora passa para a VM nova da demanda) e completa a 90.
    - Limites: só o workspace (`Product.BenchPaths` não foi feito: a montagem do sistema de
      teste e a compilação que ficam fora do workspace são refeitas na VM nova); a VM que já
      existia quando a fase foi publicada não é seguida (a primeira VM nova depois disso começa
      fria e passa a ser seguida); a verificação que é o primeiro trabalho de uma VM nova não dá
      as datas dos versionados (só a etapa sabe que o workspace é o do commit), então só os que
      uma etapa enviou têm carimbo; o prompt de volta diz "quente" quando a semente está
      planejada, e se ela falhar o agente só sabe pela compilação (o log da rodada diz).
    Validação em docs/VALIDACAO.md. Não validado: o ERP real (DCUs, MSBuild) numa troca de VM
    e o ganho de tempo com agentes reais.
92. 2026-12-20: o que devolve a demanda ao desenvolvimento passa a ser uma regra que o
    controlador confere, os critérios de aceite ganham identificador e os testes recebem o diff.
    Fase 3 do pivot `praxis_v3`, parte 3a (a regra de convergência veio da fase 4 para cá).
    - Motivo: no produto de teste, um card de uma linha acumulou 13 achados em 5 ciclos
      (precisão numérica, notação científica, corpo nulo, saldo infinito), nenhum violando um
      critério do card nem sendo regressão do diff; a homologação abriu achados novos depois de
      os testes aprovarem; média de 1,25 achado novo por entrada. Até aqui o que devolvia a
      demanda era a marca [DEFEITO] que o próprio agente escolhia (decisão 27).
    - Critérios com identificador (`core.AcceptanceItems`, internal/core/convergence.go): `CA<n>`
      do campo Critérios de aceite (um por item de lista, marcador com linha de continuação; sem
      marcador, um por linha; um cabeçalho terminado em ":" antes do primeiro item fica de fora;
      acima de 30 itens, o texto inteiro), `CP<n>` da proposta aprovada, `PE<n>` do problema
      anterior que uma pessoa mandou resolver (a posição no bloco). Sem critérios, `CA1` é o
      pedido. Derivados a cada vez do que uma pessoa escreveu ou aprovou (o pedido é imutável
      depois que um agente assume a demanda), então os identificadores não mudam; nenhuma etapa
      os reescreve. Todas as etapas recebem "CRITÉRIOS DA DEMANDA"; o desenvolvimento prova cada
      um pelo identificador.
    - O que devolve (`core.JudgeFindings`, engine/convergence.go): em testes e homologação, um
      achado `kind=defect`, `state=open`, com uma base e reproduzido na própria entrada
      (`evidence` é o comando de um teste `failed` do parecer ou um arquivo da pasta de saída):
      `basis=criterion` com `criterion_id` de um critério da demanda; `basis=regression` com
      `base_evidence` (comando de `tests` ou arquivo da saída que mostra a base funcionando) e
      `usage` (`pedido: <trecho>` conferido no título, na descrição ou nos critérios, sem
      diferença de caixa e de espaços; um arquivo da saída; ou `arquivo:linha` que existe no
      commit base da demanda, lido do repositório do controlador); `basis=security` com
      `location` numa linha que `git diff -U0` da demanda acrescentou. Achado conhecido mantém a
      base registrada (como o critério, decisão 83).
    - O resto vira observação: o controlador muda o achado para `kind=observation` e grava
      `demoted` (`no_basis`, `not_reproduced`, `outside_usage`) e `demoted_note`; um evento
      `convergence` diz quais. Regressão demonstrada sem uso conhecido (`outside_usage`, também
      quando a própria etapa a registra como observação com `basis=regression`) fica num grupo à
      parte, "Possíveis regressões fora do uso conhecido do produto". Num `passed` ou `blocked`
      a mudança é silenciosa; num `changes_requested` sem nenhum achado que devolva, o parecer é
      recusado por forma ("parecer inválido: pela regra de convergência...", identificadores
      entre aspas curvas para a impressão da parada ser estável) e corrigido na sessão
      (decisão 84), com as quatro saídas escritas na recusa. O impasse segue a mesma regra.
      `demoted`, `demoted_note` e `reopened` só o controlador escreve: a coleta os apaga do
      parecer.
    - Recusa esgotada: depois das `MaxRepairs` (2) correções, a rodada termina com
      `lost=refused` e `convergence.refused` com o motivo; a demanda para com "error" e o motivo
      da regra no evento e no painel, como qualquer parecer recusado (situação
      `report_rejected` para o coordenador). Não há contador novo: a repetição da mesma parada
      conta como as outras no registro de tentativas por causa, e a partir de
      `Product.AttemptsPerCause` (3 por padrão) paradas pela mesma causa, com tentativas
      diferentes entre elas, desistir da demanda passa a ser possível.
    - Problema anterior à demanda: `kind=preexisting` nunca devolve pela porta do critério (só
      `kind=defect` é julgado); o fluxo de `blocked` com `preexisting` e a decisão humana
      "resolver ou ignorar" não mudam (são da fase 4). Um problema que uma pessoa mandou
      resolver vira o critério `PE<n>`.
    - Desenvolvimento: recebe em CORREÇÕES SOLICITADAS só os achados que devolvem a demanda
      (`core.BlockingFeedback`), cada um com o texto do critério, a demonstração da regressão
      (base e uso) ou a linha do risco; as observações chegam em "OBSERVAÇÕES REGISTRADAS (fora
      do escopo desta demanda: não corrija)". O histórico da demanda (`runner.HistorySection`),
      que repete o texto dos achados do agente, diz em cada entrada quais o controlador registrou
      como observação.
    - Testes e homologação: "O QUE DEVOLVE A DEMANDA", com exemplos inventados (desconto de
      cliente ouro; busca com nomes de um dado de exemplo contra um alfabeto que o produto não
      usa), substitui as marcas da decisão 27 e o pedido de listar todos os defeitos materiais;
      "OBSERVAÇÕES JÁ REGISTRADAS (não devolvem a demanda)", que só voltam como defeito com base
      nova e válida, contada em `reopened`; ACHADOS CONHECIDOS sem as observações. O prompt de
      volta (decisão 89) lista as observações e o FOCO diz a regra; o item 4 do FOCO deixa de ser
      só texto, porque o controlador faz a regra valer. Os testes recebem `change.patch` (revê a
      decisão 75). Nada da 3b nem da 3c no prompt.
    - Parecer: com a regra, o schema (`runner.ConvergenceReportSchema`) acrescenta a cada item de
      `finding_details` `basis`, `criterion_id`, `base_evidence`, `usage` e `location`,
      obrigatórios para a saída estrita do Codex e vazios quando não se aplicam. Análise e
      desenvolvimento os deixam vazios; o controlador apaga a base de achado novo dessas etapas.
    - Registros antigos: a demanda e a rodada antigas carregam sem os campos. Um defeito aberto
      antes da regra não tem base: na próxima entrada de testes ou de homologação ele é
      confirmado se foi corrigido; repetido aberto sem base, vira observação quando outro achado
      devolve a demanda e, sozinho, faz o parecer voltar para correção na sessão; testes e
      homologação podem registrá-lo como observação com justificativa (revê o "um defeito
      conhecido não vira observação" da decisão 83 só para essas etapas, só com a regra e só para
      defeito sem base: um defeito com base registrada é confirmado ou fica aberto, e nenhum
      defeito conhecido vira problema preexistente por esse caminho);
      omitido de uma aprovação, continua segurando-a, e a recusa diz as saídas. A próxima entrada
      do desenvolvimento recebe o `Feedback` já gravado, no formato de antes.
    - PR/MR (`forge.convergenceSection`): "Achados que devolveram a demanda e foram corrigidos",
      cada um com o critério que violava (ou a regressão, ou a linha), "Observações registradas"
      e "Possíveis regressões fora do uso conhecido do produto", até 30 por grupo, passadas por
      `security.Redact`.
    - Painel: na aba "Pedido e proposta", "Critérios da demanda" e "Achados e observações"
      (`criteria` e `findings` em `GET /demands/{id}`); em Recursos, o interruptor; na tela Fluxo,
      "O que devolve a demanda" (`convergence` em `GET /api/v1/metrics/flow`, das entradas
      julgadas contra as de antes, com devoluções e defeitos novos por entrada nas duas, base dos
      que devolvem, observações declaradas e registradas pelo controlador por motivo, reabertas,
      perdidas pela regra e minutos de agente por etapa). Com a regra, os "achados novos por
      entrada" das sessões (decisão 89) contam só os defeitos que sobraram depois do julgamento.
    - Interruptor: `Settings.convergence` (`on`/`off`, vazio é ligado; `PUT /settings` sem o campo
      mantém o salvo), lido a cada passo (`Demand.Convergence`, nunca gravado). Desligado: sem
      julgamento, sem critérios no prompt, sem diff para os testes, schema e prompts de antes,
      `Feedback` com o resumo e todos os achados, PR sem as seções novas. O registro que já foi
      gravado (observações, bases) fica. A demanda de teste (decisão 54) nunca usa a regra.
    - Revê as decisões 27 (a marca [DEFEITO] escolhida pelo agente bastava para devolver), 75
      (os testes não recebiam o diff), 83 (defeito conhecido nunca virava observação) e o item 4
      do FOCO da decisão 89 (era só prompt).
    - Não faz: o livro de evidências e as verificações oficiais por commit (partes 3b e 3c), um
      árbitro para o achado contestado que vai e volta (fase 4; aqui só a métrica de reaberturas
      e o limite de ciclos), separar a observação em outro card (fase 4).
    - Ajustado em 20/12/2026, depois do primeiro lote com agentes reais (5 demandas, regra ligada):
      3 aprovações foram recusadas porque o agente listou em `tests`, como `failed`, a rodada do
      teste novo na base sem a correção (a contraprova de que ele detecta o defeito), e cada uma
      gastou uma correção do parecer. Com a regra, desenvolvimento, testes e homologação recebem
      "RODADA NA BASE, PARA COMPARAR" (`runner.baseRunNote`): `tests` traz o que rodou sobre a
      entrega; uma rodada na base que falha como esperado vai para um arquivo da pasta de saída,
      citado em `evidence`; na regressão (testes e homologação), a rodada na base é a que passa e
      pode ir em `tests` como passed, citada em `base_evidence`. A recusa de `core.ValidateReport`
      diz o mesmo; quando ela recusa não mudou.
    - Ajustado em 20/12/2026 (fase 4, parte 4a1): uma observação (`kind=observation`) não devolve
      a demanda e passa a exigir só identificador e título (`core.ValidateFindings`); critério,
      reprodução e evidência, quando vêm, são guardados, e estado e descoberta vazios ficam os de
      antes do achado ou `open` e `observation`. A evidência referenciada (teste aprovado ou
      artefato da saída) deixa de ser exigida da observação resolvida
      (`core.ConsolidateFindingsKeep`, `runner.findingArtifacts`). Defeito e problema anterior
      exigem tudo, como antes. Motivo: "achado ... precisa de título, critério e reprodução" foi a
      correção de parecer mais frequente nos três lotes da fase 3 (6 em 84 rodadas), quase sempre
      numa observação. O painel e o PR já omitiam critério e reprodução vazios da observação.
    Validação em docs/VALIDACAO.md. Não validado: agentes reais (o lote do orquestrador mostra se
    Codex e Claude preenchem a base, a taxa de recusas pela regra e se a convergência melhora);
    produto em VM Windows de verdade (o julgamento é do controlador, o mesmo código; só os
    caminhos do prompt mudam); o painel num navegador (só `node --check`).
93. 2026-12-20: as verificações oficiais do produto rodam uma vez por commit candidato, logo
    depois do desenvolvimento, e as etapas seguintes usam o resultado. Fase 3 do pivot
    `praxis_v3`, parte 3b.
    - Motivo: as verificações rodavam só no fim dos testes, depois do agente de testes, e uma
      falha do código só aparecia ali, com o testador já pago; num produto real em VM Windows
      cada rodada de testes recompilava o sistema e repetia os testes de banco e a navegação
      inteira, e testes e homologação repetiam o que as verificações já tinham mostrado.
    - Chave (`engine.commitKey`, internal/engine/commitchecks.go): sha256 do contrato
      `commit-checks/1`, da árvore do commit (`rev-parse <commit>^{tree}`: um merge ou rebase que
      termina nos mesmos arquivos é o mesmo código), das verificações congeladas na demanda (nome,
      tipo, comando e caminhos, sem o tempo limite) e das que se aplicam aos arquivos alterados,
      da plataforma, das imagens (runner e VM), do comando de preparo, do vínculo do ambiente de
      teste (revisão comum, perfil e revisão da base, material dos pré-requisitos), da base
      selecionada, das fontes de compilação (commit de cada uma), dos complementos e das decisões
      sobre falhas (verificações e casos dispensados, decisões exatas da demanda e do produto com
      ID, revisão, ação, escopo, validade e revogação, e os problemas anteriores com a decisão de
      cada um). Qualquer um mudar faz as verificações rodarem de novo.
    - Onde fica: `Demand.CommitResults` (`commit_results`), um por chave, até 20 (o mais antigo
      sai): chave, commit, árvore, rodada, gatilho, aprovado ou não, verificações reprovadas e
      duração. Os resultados de cada verificação ficam na `Run.Checks` da rodada que as rodou;
      `Run.CommitChecks` (`commit_checks`) guarda as rodadas daquela execução (gatilho, commit,
      chave, resultado, executada ou reaproveitada, rodada de origem, duração e tempo poupado) e a
      chave das `Checks` atuais. O livro de evidências (parte 3c) poderá citar esse registro.
    - Quando roda (`commitRound`, com a rodada de sempre extraída para `engine.officialRound`,
      internal/engine/checks.go):
      - Fim do desenvolvimento, na mesma execução, depois de gravar o commit. Aprovada: a
        demanda segue para testes. Reprovada por falha funcional: a execução do desenvolvimento
        fica `changes_requested`, o `GateFeedback` é gravado e a demanda volta ao
        desenvolvimento pelo `rework` de sempre (conta ciclo e respeita o limite de ciclos), sem
        iniciar testador. Interrompida (tempo da verificação, infraestrutura): a demanda segue
        para testes sem resultado, sem ciclo e sem contar falha operacional. Ambiente fora: a
        demanda vai para testes e entra na espera da decisão 86.
      - Começo dos testes, antes do agente, só quando o commit não tem resultado aprovado para a
        chave (rodada anterior interrompida, ambiente que voltou, demanda em curso quando a regra
        chegou, interruptor ligado no meio). Reprovada: a execução fica `checks_only`,
        `changes_requested`, e a demanda volta ao desenvolvimento sem o agente de testes começar.
        Interrompida: a parada operacional de sempre (`stopOperational`). Ambiente fora: erro de
        ambiente da etapa, que não gasta tentativa.
      - Fim dos testes. Se esta execução já rodou as verificações no começo sobre o mesmo commit e
        a mesma chave, vale aquele resultado. Se o commit tem resultado aprovado para a chave (o
        testador não mudou arquivos e nada de que o resultado depende mudou), as verificações são
        copiadas da rodada de origem com `reused` (rodada, commit, data, duração original e
        `trigger`), e as evidências da origem são ligadas na saída da execução (hard link, ou
        cópia), para os caminhos continuarem válidos. Senão rodam de novo, como antes, com o reuso
        hermético da decisão 63, que só vale aqui: as rodadas do fim do desenvolvimento e do
        começo dos testes rodam como rodava uma rodada inelegível a ele (com a imagem do cadastro
        e com rede), mesmo num produto com gates herméticos. Depois, o caminho de sempre:
        `validateDecisionRound` confere as decisões exatas sobre as cópias, `TestedSHA` é gravado.
      - Homologação e publicação não rodam verificação: continuam exigindo `TestedSHA` igual ao
        candidato e a validação das decisões, o que agora é o resultado aprovado do commit,
        executado ou reaproveitado.
    - O que é resultado do commit: aprovado, ou reprovado por falha funcional com o ambiente
      conferido. Depois de uma reprovação funcional, quando o produto tem `environment_check` (o
      cadastro atual), o controlador roda o comando como a verificação "conferência do ambiente",
      pelo mesmo executor (container, ou a VM mantida da demanda), com o ambiente de teste; se
      ela falhar, nada é gravado e o erro é um `runner.EnvironmentError` com `AfterChecks`, que
      leva à espera da decisão 86. Tempo esgotado e infraestrutura nunca são resultado. Só o
      aprovado é reaproveitado; o reprovado fica para o painel e para a medição.
    - O que o desenvolvimento recebe numa reprovação: em "RESULTADOS ESTRUTURADOS DAS
      VERIFICAÇÕES", por verificação reprovada, o nome, os casos que falharam, `output_tail` (os
      últimos 4.000 bytes da saída já mascarada, mascarados de novo) e `artifacts` (até 20 nomes
      de arquivos de evidência), no prompt completo e no prompt de volta da conversa do papel
      (decisão 89).
    - Prompts (runner/commitchecks.go), seção "VERIFICAÇÕES OFICIAIS DO COMMIT": no
      desenvolvimento, que elas rodam logo depois da entrega e que uma falha funcional volta com
      o que falhou; em testes e homologação, que já rodaram e passaram sobre o commit (cada uma
      com o resultado, a rodada de origem, o gatilho e os casos), que o detalhe está em
      `input/verificacoes.json` (`C:\w\input\verificacoes.json` no Windows), que não devem ser
      repetidas e que a etapa roda só o que precisar além delas; nos testes, também que depois da
      entrega elas só rodam de novo se o testador mudar arquivos. O arquivo traz o commit, a
      rodada de origem, o gatilho e, por verificação, o resultado, a duração, os casos, os casos
      reprovados, os artefatos e o fim da saída (4.000 bytes). Etapa sem resultado não recebe
      seção nem arquivo.
    - VM: as verificações do fim do desenvolvimento usam o mesmo `Runner.Check` e `OpenGates` de
      antes, logo rodam na VM mantida da demanda, e a bancada da decisão 91 continua seguindo a
      VM (conferido com o executor da VM e um `Launch` falso: desenvolvimento, verificações do
      commit e testes na mesma VM, com a saída de compilação do desenvolvimento). Nenhum arquivo
      da parte 2b mudou de comportamento; `runner.Request` (docker.go) só ganhou o campo do
      arquivo novo, que `runner.stage` grava para container e VM.
    - Decisão exata: uma reprovação do fim do desenvolvimento pode ser a observação de origem de
      uma decisão exata (`decisionSourceFromRun` aceita a execução de desenvolvimento com
      `commit_checks`); a rodada canônica da publicação continua sendo a dos testes.
    - Medição: `commit_checks` em `GET /api/v1/metrics/flow` e a tabela "Verificações por
      commit" na tela Fluxo. Com o registro (`recorded`): rodadas executadas e reaproveitadas por
      gatilho, horas de verificação executadas por gatilho, horas poupadas pelas reaproveitadas,
      devoluções ao desenvolvimento sem testador (das quais `checks_only` no começo dos testes),
      rodadas interrompidas e de ambiente. Sem registro (`unrecorded`): as rodadas de testes de
      antes, executadas com as horas, e as do reuso hermético. Uma execução `checks_only` conta
      também como rodada de testes nas tabelas por etapa e de passagens.
    - Painel: "Verificações por commit" na aba "Pedido e proposta"; na execução, "passou por reuso
      do resultado do commit" com a origem e o gatilho; em Recursos, o interruptor. PR/MR: "PASSOU
      por reuso do resultado do commit; origem <rodada> (fim do desenvolvimento), commit ...,
      concluída em ...".
    - Interruptor: `Settings.commit_checks` (`on`/`off`, vazio é ligado; `PUT /settings` sem o
      campo mantém o salvo), lido a cada passo (`Demand.CommitChecks`, nunca gravado). Desligado:
      verificações só no fim dos testes, sem rodada depois do desenvolvimento nem no começo dos
      testes, sem reuso por commit, sem seção nem arquivo, `GateFeedback` sem `output_tail` e
      `artifacts`, sem conferência do ambiente depois da reprovação. O que já foi gravado fica. A
      demanda de teste (decisão 54) nunca usa a regra.
    - Demanda em curso: em desenvolvimento, as verificações rodam no fim dele; em testes sem
      resultado, no começo dos testes; já em homologação, a seção traz as verificações da
      execução de testes que aprovou o commit.
    - Revê as decisões 60 (os gates oficiais rodavam só nos testes, sobre o candidato publicado) e
      86 (a conferência do ambiente não rodava junto das verificações oficiais). Convive com a
      63 (o reuso hermético segue no fim dos testes) e com a 44 (o reteste parcial por caso
      continua fora; uma decisão nova muda a chave e as verificações rodam inteiras).
    - Não faz: o livro de evidências e a prova por critério (parte 3c); reuso entre demandas;
      reuso de uma reprovação; deixar a navegação só para depois dos testes (fica como opção por
      produto, se o lote mostrar custo).
    Validação em docs/VALIDACAO.md. Não validado: agentes reais (o lote do orquestrador mostra se
    testes e homologação deixam de repetir as verificações e quanto tempo isso poupa); produto em
    VM Windows de verdade (a rodada do fim do desenvolvimento na VM mantida só foi exercitada com
    o executor falso); o custo de uma rodada a mais em cada ciclo devolvido pelos testes num
    produto com navegação; o painel num navegador (só `node --check`).
94. 2026-12-20: livro de evidências da demanda: o que já foi provado para um critério, num
    código que não mudou, não é provado de novo por ninguém. Fase 3 do pivot `praxis_v3`, parte
    3c.
    - Motivo: testes e homologação refaziam a cada entrada o que o desenvolvimento e a entrada
      anterior já tinham provado, inclusive depois de uma volta que não tocou o código daquele
      critério, e o parecer só aceitava evidência produzida na própria rodada.
    - Onde mora: registro próprio no banco do controlador, `evidence_book` por demanda
      (`core.EvidenceBook`: `entries`, `next`, `dropped`), nunca só na VM nem na bancada de um
      papel: sobrevive à troca de VM, à sessão perdida e à troca de conta. Cada prova
      (`core.BookEntry`): identificador `E<n>`, critério (`criterion_id` e o texto de quando foi
      provada), tipo (`test`: teste automatizado no repositório, com `test_file`; `run`: comando
      executado ou arquivo da pasta de saída), `ref`, artefatos, resultado, commit, commit da
      branch de destino, impressão do ambiente de teste, etapa, execução e ciclo, data, estado
      (`valid`, `fallen` com motivo e arquivos, `contested` com o achado) e as citações (até 20).
      `ref`, resultado e arquivo passam por `security.Redact` com as credenciais da execução e os
      valores do ambiente de teste. Teto: 300 provas e 1 MiB; ao estourar, sai primeiro a prova
      mais antiga que já não vale, depois a mais antiga, e `dropped` conta quantas saíram (o
      painel e a medição continuam com o resto; um critério que perdeu a prova é provado de novo).
    - Quando uma prova cai (`engine.refreshBook`, no começo de cada entrada de desenvolvimento,
      testes e homologação, antes do prompt): o texto do critério mudou ou ele sumiu (`criterion`);
      a demanda foi integrada a outro commit da branch de destino (`target`); o ambiente de teste
      mudou (`environment`: revisão do ambiente do produto, vínculo das entradas reservadas, base
      selecionada, commits das fontes de compilação); o commit da prova não está mais no
      repositório (`commit`); entre o commit da prova e o candidato, `git diff --name-status -M`
      mostra qualquer arquivo fora dos padrões de teste do produto (`production`, com os arquivos);
      ou o próprio arquivo de teste da prova foi alterado, apagado ou renomeado (`test_changed`).
      Arquivo de teste novo não derruba nada. Não há cobertura declarada pelo agente: a queda é
      por qualquer arquivo de produção, o que o controlador sabe sozinho. Derruba mais do que
      precisa quando a volta muda um arquivo que não tem relação com o critério (outro módulo,
      documentação, configuração de build) e, num produto sem padrões de teste, em qualquer
      mudança. Um evento `evidence_book` diz o que caiu e por quê.
    - O parecer (`core.JudgeBook`, no conserto da sessão da decisão 84 e de novo na consolidação):
      cada item de `evidence` pode ter `criterion_id`, `basis` (`test`, `run`, `proof`, `gate` ou
      vazio numa leitura), `ref` e `test_file`. O controlador confere: `test` exige `ref` igual ao
      comando de um teste `passed` de `tests` e `test_file` existente no workspace entregue e nos
      padrões de teste; `run` exige o comando de um teste `passed` ou um arquivo da pasta de saída;
      `proof` exige uma prova do livro do mesmo critério, válida e que a etapa pode citar, cujo
      arquivo de teste a entrada não alterou; `gate` exige uma verificação oficial que passou no
      commit (o resultado da decisão 93, pela chave dela, sem cópia no livro: vale enquanto a chave
      valer). Testes podem citar o que os testes provaram e os testes automatizados do
      desenvolvimento; homologação, o que testes e homologação provaram e os testes automatizados
      do desenvolvimento; uma execução (`run`) do desenvolvimento nunca vale para elas, e o
      desenvolvimento não cita. O que não confere é ignorado, com o motivo.
    - Exigência: a aprovação dos testes, e a da homologação quando os testes que aprovaram o
      candidato registraram no livro, precisa de um item válido para cada critério, salvo os que
      uma pessoa aceitou como não verificáveis; senão o parecer volta para correção na sessão
      (decisão 84) com cada critério, o motivo de cada item recusado e a saída. No
      desenvolvimento, nada é recusado: o que confere é registrado. Os testes aceitam pela
      leitura a prova `test` do desenvolvimento (o prompt pede que leiam o teste): o controlador
      não confere que a suíte oficial executa aquele teste nem que ele prova o critério, e esse é
      o risco aceito.
    - Registro (`engine.recordBook`): as provas novas de uma entrada aceita, com o commit
      entregue, e a citação das que ela usou. Um `changes_requested` de testes ou de homologação
      com achado que devolve a demanda por critério (decisão 92) contesta as provas válidas
      daquele critério (`contested`, com o achado): uma prova válida não impede um achado com base
      e reprodução, e a correção exige prova nova. `Run.Book` (`book`) guarda, por entrada,
      provas criadas, citadas, critérios pela verificação do commit, quedas no começo da entrada
      por motivo, contestações, se a exigência valia e, na homologação aprovada, os critérios sem
      prova (`uncovered`).
    - Achados: um defeito confirmado num commit cujo código de produção não mudou desde então
      continua confirmado na entrada seguinte de testes ou de homologação
      (`core.ConsolidateFindingsKeep`); antes, toda confirmação voltava a `corrected` a cada
      entrada.
    - Prompts (runner/book.go): seção "LIVRO DE EVIDÊNCIAS" em desenvolvimento, testes e
      homologação e `input/livro.json` (`C:\w\input\livro.json` no Windows), por critério, com as
      provas, quem produziu, o commit, se valem, por que caíram e se a etapa pode citar. Do
      desenvolvimento, testes e homologação recebem o teste, o comando e o commit, sem o texto que
      ele escreveu. Desenvolvimento: registre uma prova por critério, de preferência teste
      automatizado. Testes e homologação: o que tem prova válida você cita e não refaz; confira o
      que não tem prova válida, o que caiu e o que o diff mudou; uma prova válida não impede um
      achado. O texto da etapa de testes ("mapeie cada critério ... contra o livro") e o da
      homologação ("decida pela leitura do diff, do livro e dos riscos: execute só o que não tem
      prova válida nem verificação oficial do commit") trocam o pedido de provar tudo de novo. O
      prompt de volta (decisão 89) não repete a seção: "LIVRO DE EVIDÊNCIAS: O QUE MUDOU" traz as
      provas que caíram ou foram contestadas desde a última entrada daquele papel (com os
      arquivos), as provas novas que ele pode citar e os critérios sem prova; o lembrete do
      parecer diz a forma dos itens. Schema: `runner.BookReportSchema` e
      `runner.ConvergenceBookReportSchema` acrescentam os quatro campos a cada item de `evidence`,
      todos em `required` (Codex), vazios quando não se aplicam.
    - PR/MR (`forge.bookSection`): "Provas por critério (livro de evidências)", tabela com, por
      critério, a prova que vale no commit publicado (até duas), quem a produziu, o commit e o
      estado, ou a verificação oficial citada, ou "sem prova válida no commit publicado". Fica ao
      lado das seções de antes, que não mudam.
    - Painel: "Livro de evidências" na aba "Pedido e proposta" (`evidence_book` em
      `GET /demands/{id}`), por critério, cada prova com quem, commit, citações e estado; em
      Recursos, o interruptor; na tela Fluxo, a tabela "Livro de evidências".
    - Medição: `evidence_book` em `GET /api/v1/metrics/flow`. Com o registro (`recorded`), por
      etapa: entradas, provas criadas e citadas (total e por entrada), critérios pela verificação
      do commit, quedas por motivo, contestações, critérios sem prova nas homologações aprovadas e
      a mediana de minutos de agente de testes e de homologação. Sem registro (`unrecorded`): as
      entradas de testes e de homologação de antes ou com o livro desligado, com a mediana de
      minutos.
    - Interruptor: `Settings.evidence_book` (`on`/`off`, vazio é ligado; `PUT /settings` sem o
      campo mantém o salvo), lido a cada passo (`Demand.EvidenceBook`, nunca gravado). Desligado:
      sem seção, arquivo, schema, exigência, registro, queda ou contestação; confirmação de
      achado como antes; PR sem a tabela. O que já foi gravado fica. A demanda de teste (decisão
      54) nunca usa o livro.
    - Demanda em curso: o livro começa vazio; os testes provam ou citam cada critério na próxima
      entrada; uma homologação cujos testes aprovaram antes do livro não é obrigada a cobrir os
      critérios.
    - VM: o livro é do controlador; `input/livro.json` vai pelo mesmo `runner.stage` para
      container e VM (conferido com `Launch` falso). Nenhum arquivo da parte 2b mudou.
    - Revê as decisões 60 (testes e homologação reconfirmavam por rodada: agora a confirmação e a
      prova valem enquanto o código de produção não muda), 74 (a homologação aproveitava
      evidência do mesmo commit: agora, a prova válida do livro de qualquer commit cujo código não
      mudou) e o invariante do testador (ele recebe, do desenvolvimento, o teste e o comando que
      provam cada critério, sem o texto dele). Convive com a 44 (as verificações oficiais seguem
      inteiras por commit, sem reteste parcial), a 92 (o achado com base contesta a prova) e a 93
      (a verificação do commit é prova citável). Mantém a regra de que os testes executam algum
      comando (`tests` não vazio).
    - Não faz: cobertura declarada pelo agente (a queda é pelo diff); conferir que a suíte oficial
      executa o teste citado; separar a observação em outro card (fase 4).
    Validação em docs/VALIDACAO.md. Não validado: agentes reais (o lote do orquestrador mostra se
    Claude Code e Codex preenchem `criterion_id` e `basis`, quantas aprovações voltam pela
    exigência, se testes e homologação deixam de refazer o que tem prova e quanto tempo isso
    poupa); produto em VM Windows de verdade (só `Launch` falso); o painel num navegador (só
    `node --check`).
95. 2026-12-20: o problema anterior à demanda achado depois da análise não para a demanda: o
    controlador confere, registra, abre o card de acompanhamento em espera e escreve a decisão no
    PR. Toda parada passa a ter uma causa. Fase 4 do pivot `praxis_v3`, parte 4a1.
    - Motivo: em dezembro, 102 paradas `preexisting_pending` (mediana de 3,6 h de espera, máximo
      78 h), 74 delas no desenvolvimento; nos lotes da fase 3, 3 de 19 e depois 1 de 11 entradas
      de testes e homologação terminaram `blocked` por um problema anterior e esperaram uma
      pessoa, quase sempre telas que não abrem no ambiente de teste, sem relação com a entrega. O
      proprietário quer que, depois da análise, a demanda só pare por mudança de escopo, falta de
      acesso ou teto de custo.
    - Dois caminhos convivem (`core.SplitPreexisting`): o item que declara `checks` ou `cases`
      (uma verificação oficial que falha) segue o caminho da decisão 35, com a parada e a decisão
      humana, até a parte 4a2; o item sem eles (`core.AgentPreexisting`) é do agente e segue por
      esta decisão. Só `Demand.Preexisting` dispensa verificação (decisão 35) ou entra na chave da
      decisão 93, e o caminho novo nunca grava nela: o registro dele é `Demand.Autonomy`. Os itens
      do caminho de hoje vão para a declaração sem os campos novos, então a impressão de cada item
      não muda. Uma aprovação com verificação oficial que falha continua recusada pelo controlador.
    - Declarar sem parar (prompts em runner/separate.go): desenvolvimento, testes e homologação
      recebem "PROBLEMA ANTERIOR À DEMANDA" reescrita (`separateLaterNote` no lugar de
      `laterPreexistingNote`, e `separateClassNote` no lugar de `preexistingClassNote`): declare o
      problema em `preexisting`, com `criteria` (os critérios que ele impede de provar, pelo
      identificador) e `base_evidence` (arquivo da pasta de saída com a reprodução sem a demanda),
      e não pare por ele. Os dois campos entram em `required` no schema (Codex). Bytes, com a
      regra ligada contra desligada: desenvolvimento 11.499 contra 11.730; testes 12.192 contra
      12.375 (15.732 contra 15.915 com a regra da decisão 92); homologação 14.104 contra 14.666
      (17.747 contra 18.309).
    - Conferência do controlador (`engine.separation`, no conserto da sessão da decisão 84 e de
      novo na consolidação): critério que não existe é recusado; `where` que cita um arquivo que
      a demanda alterou (`git diff --name-only` desde a base, mais o que a entrada mudou) é, em
      testes e homologação, recusado como defeito (a recusa pede o achado em `finding_details`
      com a base da decisão 92) e, no desenvolvimento, vira observação sem card; `base_evidence`
      vazio ou que não é arquivo regular da saída também vira observação sem card. Parecer
      `blocked` só por itens do agente, sem critério não verificável e fora da entrega parcial
      (decisão 85), é devolvido na sessão ("problema anterior à demanda não para a etapa") e, se
      a correção falhar, recusado. Achado `preexisting` que esperava decisão vira `separated`.
    - Registro (`core.AutoDecisions` em `Demand.autonomy`): problemas `P<n>` (o item mascarado
      com as credenciais e os valores do ambiente, etapa, execução, agente, se a reprodução
      confere e por quê, o card), ressalvas por critério e decisões `D<n>` por tipo (`separate`,
      `separate_cited`, `separate_no_card`, `observation`, `reserve`, `reserve_pending`,
      `reserve_dropped`, `not_stopped`, `finding_separate`), até 200. O mesmo problema declarado
      de novo na demanda reaproveita o `P`. `Run.autonomy` resume a entrada; evento
      `self_decision`.
    - Card de acompanhamento (`engine.followUpCard`): para cada problema com reprodução conferida,
      afete ou não um critério, uma demanda nova do mesmo produto, correção (`bug`), na análise,
      `paused` (o Backlog a mostra "Em espera, aberto pelo Praxis"; a fila nunca pega `paused`,
      então nenhum agente a assume até uma pessoa liberar), pedida por "Praxis", ref
      `<ref da origem>-A<n>` (ou o começo do identificador), sem nada escrito no provedor nem
      webhook; descrição com a origem, o problema, onde, a reprodução, o impacto e o arquivo da
      prova; critério "o problema deixa de acontecer, pelo mesmo passo a passo". `follow_up`
      guarda a chave e as origens. Teto: 5 cards por demanda e 30 abertos por produto; acima
      dele, só o PR lista o problema (`separate_no_card`).
    - Duplicado (`core.SameProblem`): um card aberto do produto (nem concluído nem desistido)
      com o mesmo `where` normalizado (caixa, espaços, barras, pontuação nas pontas, `./`) e o
      mesmo problema normalizado ou metade das palavras de 4 letras ou mais em comum; sem
      `where` nos dois, só o problema igual. É citado (`separate_cited`), ganha a origem e os dois
      recebem `follow_up_cited`. Escapa: o mesmo problema descrito em outro lugar ("Tela de
      relatórios" e "src/relatorios/tela.js") ou com outras palavras; um card já concluído não é
      reaberto, abre outro.
    - Ressalva por critério: o problema que impede provar um critério, declarado por testes ou
      homologação que aprovam, dá ressalva aceita (`accepted`) para o ciclo: o livro (decisão 94)
      dispensa o critério (como o não verificável aceito), a homologação recebe "CRITÉRIOS COM
      RESSALVA" e não precisa prová-lo, e a entrega é de conferência humana (PR em rascunho,
      título, aviso e retorno ao card da decisão 55, com o critério e o problema). Declarada pelo
      desenvolvimento, é pendente de conferência: os testes recebem "RESSALVAS PENDENTES DE
      CONFERÊNCIA" e conferem eles mesmos; se provam o critério (o livro o cobre), a ressalva cai
      (`reserve_dropped`); se acham defeito, é achado com base; se confirmam o problema, declaram
      de novo e a ressalva é aceita. A ressalva vale no ciclo em que foi aceita
      (`Demand.Iteration`), porque o commit muda com o que os testes aplicam. No livro, o
      critério aparece "com ressalva" na tabela do PR, sem prova inventada.
    - Falta de acesso: se nenhum critério tem prova (todos com ressalva ou não verificáveis
      aceitos, ao menos uma ressalva), a aprovação não vale e a demanda para com
      "Falta de acesso: nenhum critério de aceite pôde ser provado ...", causa `access`.
    - Causa de cada parada (`core.StopCause`, gravada em `LedgerStop.cause` e calculada na
      medição): `analysis` (dentro da análise, a aprovação da proposta e o vínculo), `scope`
      (regra de negócio), `access` (pré-requisito, conta, credencial, ambiente de teste do
      produto, o prefixo acima), `cost` (limite de ciclos, de tentativas, de tempo da etapa e da
      verificação), `platform` (falha do Praxis: parecer recusado, harness, container) e `other`
      (problema anterior pelo caminho de hoje, não verificável, impasse, entrega não comprovada,
      conflito com o destino). Só registra e mede; não muda nenhuma parada.
    - PR/MR (`core.AutonomySection`, `forge.body`): "Decisões tomadas sem uma pessoa" logo depois
      da seção de conferência humana, antes do corte de tamanho e mascarada: as últimas 30
      decisões, com etapa, ciclo, tipo, problema, onde e o card. PR em rascunho só quando há
      ressalva por critério.
    - Painel: na demanda, "Card de acompanhamento" (no card aberto pelo Praxis: a marca e as
      origens com link) e "Decisões tomadas sem uma pessoa" (decisões, problemas com o card e as
      ressalvas), a parada e as idas e voltas por etapa como antes; no quadro, a marca do card de
      acompanhamento e a contagem de decisões; em Recursos, o interruptor; na tela Fluxo, a tabela
      "Depois da análise".
    - Medição: `autonomy` em `GET /api/v1/metrics/flow`: paradas depois da análise por causa
      (quantas, abertas, mediana e máximo de horas), decisões por tipo, cards abertos e citados,
      critérios com ressalva aceita e pendente, e entradas de testes e homologação registradas
      contra as de antes (quantas, quantas `blocked` por problema anterior, quantas declararam,
      quantas foram devolvidas na sessão).
    - Interruptor: `Settings.preexisting_separate` (`on`/`off`, vazio é ligado; `PUT /settings`
      sem o campo mantém o salvo), lido a cada passo (`Demand.Separate`, nunca gravado). Vale em
      qualquer nível de confiança do produto: é regra do controlador, não ação do coordenador.
      Desligado: prompt, schema, parada e registro de antes. A demanda de teste (decisão 54) nunca
      usa a regra.
    - Demanda em curso: a que já espera em `preexisting_pending` continua esperando e a decisão
      humana funciona como antes; a próxima entrada usa a regra. Registros antigos carregam sem
      `autonomy` nem `follow_up` e se comportam como antes.
    - Revê as decisões 35 (problema anterior achado depois da análise parava a demanda: agora só
      o que nomeia uma verificação oficial, até a 4a2), 55 (a resposta por regra do coordenador
      pedia a prova no commit de destino para decidir o problema anterior: o caminho do agente não
      passa pelo coordenador nem dispensa nada; e a conferência humana do não verificável, com PR
      em rascunho, ganha a ressalva por critério), 92 (o problema anterior nunca vira defeito pela
      porta do critério, e o que cita arquivo alterado é defeito) e 94 (a ressalva dispensa o
      critério do livro no ciclo). Mantém a 35 inteira para a análise.
    - Nota de 20/12/2026, depois do lote com agentes reais (o mesmo problema anterior, declarado
      pelo desenvolvimento, pelos testes e pela homologação da mesma demanda com o `where` escrito
      de três jeitos, abriu três cards e onze decisões): (1) dentro da demanda, a declaração casa
      com o problema que a demanda já separou pelo identificador citado no campo novo
      `problem_id` (opcional; identificador que não existe conta como nenhum, sem recusa) ou pelo
      problema normalizado igual ou com metade das palavras em comum, sem olhar o `where`; casou,
      não nasce `P` nem card: a entrada vira `confirmations` do problema (etapa, execução, agente,
      a `base_evidence` dela, os critérios) e os critérios se somam; decisão `separate_confirmed`,
      uma por problema e entrada. "PROBLEMAS ANTERIORES JÁ TRATADOS SEPARADAMENTE" pede a
      repetição com `problem_id`, que entra em `required` no schema. (2) Entre demandas,
      `core.SameProblem` deixa de exigir o `where` igual: o problema normalizado igual casa
      sozinho; senão, problemas com metade das palavras (4 letras ou mais) em comum e lugares que
      têm em comum ao menos metade das palavras do mais curto. Sem lugar num dos lados, só o
      problema igual. (3) A ressalva de uma entrada é uma decisão com a lista de critérios; no PR/MR
      e no painel, as decisões de uma entrada sobre um problema (separação ou confirmação,
      ressalva, achado registrado como separado) são uma linha, o problema é descrito só na
      primeira linha que o cita e o registro guarda todas; a medição conta os critérios. (4) O
      critério da proposta que só repete um do pedido (as mesmas palavras, na mesma ordem, depois
      de um "CA<n>" opcional; o modelo da decisão 92 não liga CP a CA) aparece junto dele numa
      linha só na conferência humana do PR/MR, no texto do retorno ao card e no evento
      `human_check` ("CA3 (e CP1, que o repete)"). A tabela do livro continua com uma linha por
      critério. (5) No Azure DevOps (4.000 caracteres), quando a conferência humana e as decisões
      deixariam menos de 1.200 caracteres para o resto, as decisões vão sem a descrição de cada
      problema; o corte continua sendo do fim do texto (execuções, livro, fontes), nunca dessas
      duas seções. Registros gravados antes carregam e aparecem como estão (sem migração).
    - Nota de 20/12/2026, segunda correção, depois da repetição do cenário real (dentro da demanda
      certo; entre demandas, o card aberto para o mesmo defeito não foi citado e nasceu outro: os
      dois textos, de execuções diferentes, não têm palavras bastantes em comum, e quem sabe dizer
      que é o mesmo defeito é a etapa que o vê): (1) desenvolvimento, testes e homologação
      recebem `input/acompanhamento.json` com os cards de acompanhamento abertos do produto (`ref`,
      `problem`, `where`, `origin`, `origin_title`, `opened_at`), os mais novos primeiro, até 30,
      sem os que a própria demanda abriu (estão na seção dela, pelo `P<n>`) e sem os de verificação
      oficial; o card guarda agora `follow_up.problem` e `follow_up.where`, e um card de antes os
      dá a partir da descrição. Sem cards abertos, nem arquivo, nem frase, nem campo no schema.
      (2) No item de `preexisting`, o campo opcional `open_card` com a ref do card aberto do mesmo
      problema (não é o `problem_id`, que é da própria demanda); a seção PROBLEMA ANTERIOR À
      DEMANDA pede, numa frase, ler o arquivo antes de declarar e citar a ref. (3) O controlador
      confere a ref: card de acompanhamento aberto do mesmo produto, que não seja de verificação
      oficial, é citado sem olhar semelhança (`separate_cited`, `card_cited` no problema, "a etapa
      citou o card" no PR/MR); de outro produto, encerrado, cancelado ou inexistente vale como
      vazia, sem recusa, com o evento `follow_up_ref_ignored`, e segue a semelhança. A reprodução
      sem a demanda (`base_evidence`) continua exigida igual. Dentro da demanda, `open_card` igual
      ao card de um problema dela é confirmação desse problema. (4) A regra de semelhança fica como
      estava. (5) A seção diz que o teste que só falha pelo problema declarado fica fora de `tests`,
      com a saída num arquivo citado em `base_evidence` ou `evidence`, e a recusa da aprovação que
      lista um teste que falhou diz o mesmo quando o parecer tem `preexisting`.
    - Não faz: rodada na base para as verificações que falharam (4a2), árbitro do achado
      contestado e teto de custo (4b), juntar as perguntas na análise (fases seguintes), escrever
      o card de acompanhamento no provedor.
    Validação em docs/VALIDACAO.md. Não validado: agentes reais (o lote do orquestrador mostra se
    Claude Code e Codex declaram `criteria` e `base_evidence`, quantas entradas param ou voltam
    por isso, quantos cards duplicados escapam da regra e se as ressalvas são justas); produto em
    VM Windows de verdade (os caminhos são os mesmos do controlador; só o prompt muda); o painel
    num navegador (só `node --check`).
96. 2026-12-20: a verificação oficial que falha também no commit de destino, sem a demanda, não
    devolve nem para a demanda: o controlador compara a falha com a base, separa o que falha lá do
    mesmo jeito e escreve a decisão no PR. Fase 4 do pivot `praxis_v3`, parte 4a2.
    - Motivo: depois da 4a1, o único problema anterior à demanda que ainda parava era o que faz
      falhar uma verificação oficial (decisão 35): a etapa declarava `checks` ou `cases` e
      esperava uma pessoa, e a verificação que falhava por um caso antigo devolvia a demanda ao
      desenvolvimento a cada rodada (decisão 93). O proprietário quer que, depois da análise, só
      escopo, acesso e custo parem.
    - Onde (engine/baseline.go, chamado por `officialRound`): depois do laço das verificações, as
      que falharam por resultado (`failure.reason` `functional`, fora do que uma decisão exata
      aceita) são comparadas com o commit de destino (`TargetSHA`, ou `BaseSHA`) antes de virar
      falha da demanda. A sessão de VM da rodada é fechada antes. Tempo esgotado, infraestrutura e
      relatório recusado não são comparados: continuam operacionais.
    - Rodada da base: sem resultado guardado para a chave, o controlador roda só as verificações
      que falharam (e as de compilação, `kind` `build`, que vêm antes delas na ordem do produto),
      na mesma execução, com o mesmo executor e o mesmo ambiente (o contexto da rodada: binding,
      fontes, base de dados). A cópia é `runs/<id>/base`, sem commit pai, com os tempos que a VM
      da demanda já tem; as evidências vão para `output/base` (a de uma rodada anterior vai para
      `base-anterior-N`). O executor recebe uma cópia da demanda cujo candidato é o destino: numa
      VM mantida (decisão 91) é o que faz ela receber os arquivos do destino, e não os do
      candidato. Compilação que falha na base marca as seguintes como "nada a dizer". O custo só
      existe quando algo falha.
    - Chave do resultado da base (`baselineKey`): `baseline/1`, produto, árvore do destino,
      verificações congeladas (nome, tipo, comando, caminhos), plataforma, imagens, preparação,
      revisão do ambiente de teste, binding reservado, base de dados selecionada, fontes de
      compilação e material complementar. Fica de fora o que é de uma demanda (arquivos
      alterados, verificações aplicáveis, decisões, dispensas, problemas declarados): por isso
      uma segunda demanda do mesmo produto no mesmo destino reaproveita. Guardado em
      `baseline_result` (por chave) e nas duas últimas de `Demand.baselines`; vale 24 horas, e
      só a observação completa (terminou, relatório aceito).
    - Regra da mesma assinatura (`core.CompareWithBase`): o caso tem a mesma identidade dos dois
      lados (`core.StableCaseID`: produto, verificação, ferramenta, arquivo, projeto, suíte, nome e
      variante, sem a impressão do arquivo), falhou na base e tem o mesmo `failure_type` e a mesma
      `signature` (o tipo e a mensagem mascarada da última tentativa). Não é coberto: caso que
      passou na base, que falhou lá com outra assinatura, que não está entre as falhas guardadas
      (até 100 por verificação), que é instável (`flaky`) ou sem assinatura no candidato, suíte do
      candidato incompleta ou cortada, base sem casos com o candidato com casos e o contrário. O
      caso que não terminou no candidato (o limite de tempo do próprio caso) é comparado como os
      outros desde a decisão 106.
      Caso aceito por decisão exata (decisão 67) não precisa da base. A base nunca é repetida
      para "confirmar": falha intermitente que passou uma vez na base é da demanda.
    - Resultado por verificação (`CheckResult.baseline`, `baseline_applications`, de
      controlador e desta rodada, nunca de produto): `covered` (todos os casos falhos cobertos)
      não devolve a demanda; `not_covered` devolve como antes, e a falha que volta ao
      desenvolvimento perde os casos cobertos e diz quais são anteriores ("não são para corrigir
      aqui"); `unavailable` (base que não terminou) fica como antes. A verificação sem casos que
      falha inteira dos dois lados (`whole`) segue com ressalva: o PR/MR vai em rascunho, como
      conferência humana, e diz em palavras simples que ela não mostrou nada sobre a demanda
      porque já falhava antes dela (`AutoDecisions.whole`, por SHA do candidato; `HumanCheck`).
      `EffectivePassed` não muda: ele é das decisões humanas exatas.
    - Banco mutável: a cobertura vale só para a rodada em que foi observada e para o resultado do
      commit daquela chave (decisão 93: verificação coberta conta como não reprovada, o resultado
      é `passed` e o fim dos testes reaproveita). Cada rodada nova que falha compara de novo com
      o resultado da base da chave atual; nunca é dispensa permanente.
    - Ciclo: verificação coberta não gasta ciclo nem volta ao desenvolvimento, nem no fim do
      desenvolvimento (decisão 93) nem no fim dos testes (com a decisão 93 ou sem ela).
    - Cada problema coberto: item `separated` (`SeparatedProblem.gate`: verificação, casos com
      assinatura, destino e execução da base), decisão em `autonomy`, card de acompanhamento com
      o caminho da 4a1 e linha no PR/MR. Duplicado deste caminho: o card aberto do produto que já
      tem o trio verificação, caso e assinatura (`FollowUp.gates`) é citado e ganha os trios que
      faltam; dentro da demanda, o mesmo trio reaproveita o `P`.
    - Item declarado pela etapa: com a comparação, o item com `checks` ou `cases` sai do caminho
      da decisão 35. É validado contra as verificações do produto e vira observação (não libera
      nem para nada); um parecer `blocked` só por ele volta na sessão. A seção "PROBLEMA ANTERIOR À
      DEMANDA" troca a exceção por "o controlador roda a verificação que falhou no commit de
      destino": a etapa não declara nem para, e pode aprovar sem listar como `failed` o comando
      que só falha num caso anterior comprovado (a verificação oficial é sempre do controlador).
      Bytes: +257 em desenvolvimento, testes e homologação.
    - Painel e PR/MR: a verificação aparece "falhou também na base (mesmo caso e assinatura);
      separado em <ref>" (execução, PR/MR, `verificacoes.json` e histórico das etapas); a parcial
      lista os casos anteriores. Na tela Fluxo, duas linhas em "Depois da análise".
    - Medição (`autonomy.baseline` em `GET /api/v1/metrics/flow`): comparações, verificações
      rodadas na base, reaproveitadas, horas na base, casos cobertos, verificações que deixaram de
      devolver (por casos e inteiras), as que ainda devolveram e as comparações sem base.
      `Run.baseline` guarda cada comparação com o gatilho.
    - VM Windows: a rodada na VM mantida foi exercitada com `Launch` falso. Depois de uma
      verificação a VM não garante o conteúdo do que recebeu (decisão 91, `syncIn`), então a base
      recebe os arquivos do destino com o tempo da extração, e a volta ao candidato reenvia tudo
      com tempo mais novo que a saída de compilação da base: a compilação incremental nunca usa
      uma saída da base no candidato. Custo: uma compilação completa na base e outra na volta. Por
      isso não há campo calculado desligando a parte nos produtos Windows.
    - Interruptor: o mesmo `preexisting_separate` da decisão 95 (`Demand.BaseCompare`, calculado
      a cada passo: a regra ligada e o produto com verificações). Desligado, nenhuma base roda e o
      caminho é o de antes.
    - Demanda em curso: a que espera em `preexisting_pending` continua esperando e a decisão humana
      vale; a próxima rodada de verificações compara. Registros antigos carregam sem os campos
      novos e se comportam como antes.
    - Revê as decisões 35 (a verificação oficial que falha por problema anterior não para mais
      para uma pessoa depois da análise; a análise continua como era), 64 a 67 (um caminho
      paralelo do controlador, com padrão mais fraco e declarado, "anterioridade observada"; a
      prova humana e as decisões exatas continuam como eram e têm precedência), 93 (verificação
      coberta não devolve e o resultado do commit é `passed`) e 95 (o item que nomeia verificação
      deixa de parar). `core.BaselineCapability` continua valendo para a prova da decisão 49.
    - Não faz: árbitro do achado contestado e teto de custo (4b); repetir a base para confirmar;
      comparar verificação que esgotou o tempo; escrever o card no provedor.
    - Nota de 20/12/2026 (ajuste da verificação que falha inteira dos dois lados): uma ferramenta
      sem casos com a branch de destino vermelha falha inteira em toda demanda do produto, e o
      texto dizia "não é desta demanda", o que era falso: ela só não mostra nada sobre a demanda, e
      uma demanda que quebrasse outro teste passaria. Agora: (1) nenhum texto diz isso para
      `whole`; seção, `verificacoes.json`, evento, painel e PR/MR dizem que ela falha inteira com e
      sem a demanda e por isso não separa o que é desta demanda; (2) a observação da base guarda,
      só para verificação sem casos que falhou, o fim da saída (mesmo corte e máscara da do
      candidato) e os nomes das evidências (`BaselineCheck.output_tail`, `artifacts`, com o prefixo
      `base/` sob a saída da execução), e a verificação coberta inteira os leva
      (`CheckBaseline.base_output_tail`, `base_artifacts`); na `verificacoes.json` ela traz
      `base_commit`, `base_run`, `base_output_tail` (sempre presente, vazio num resultado da base
      anterior ao ajuste) e `base_artifacts`; (3) só quando o commit tem uma verificação assim,
      testes e homologação recebem a instrução de comparar as duas saídas: o que aparece só com a
      demanda é defeito dela e pede `changes_requested`, com a regra da decisão 92 como regressão
      (os dois trechos gravados em arquivos da saída como `base_evidence` e `evidence`, e em
      `usage` o arquivo:linha do teste do produto no commit base); saídas que não bastam, a etapa
      diz e segue; nunca roda a verificação de novo nos dois commits. A base de regressão da 92
      serve como está (arquivo da saída e linha do commit base já são aceitos); o que ela não
      confere é se os trechos gravados pela etapa são os da `verificacoes.json`; (4) o
      desenvolvimento que volta dos testes ou da homologação recebe a mesma `verificacoes.json` (do
      commit mais novo que passou, que é o que eles viram) e uma frase na seção; no commit seguinte
      a verificação volta a ser coberta sem rodar a base de novo, os testes comparam de novo, e o
      limite de ciclos vale como antes; o livro de evidências do desenvolvimento não recebe essas
      verificações; (5) a linha do PR/MR diz que ela não mostrou nada sobre a demanda e que a
      comparação foi pedida aos testes e à homologação, sem dizer que alguém comparou. Sem
      verificação inteira, os bytes da seção, da `verificacoes.json` e do histórico são os de antes.
    Validação em docs/VALIDACAO.md. Não validado: agentes reais (quantas rodadas na base, quanto
    tempo custam, se as assinaturas reais se repetem entre a base e o candidato e se as etapas
    deixam de declarar a verificação); VM Windows de verdade (só `Launch` falso); o painel num
    navegador (só `node --check`).
97. 2026-12-20: o limite de ciclos do produto deixa de parar a demanda; ela segue até o teto de
    custo da demanda, e só uma pessoa amplia o teto ou encerra. Fase 4 do pivot `praxis_v3`,
    parte 4b.
    - Motivo: o proprietário quer mais ciclos, sabendo quantas vezes o card foi e voltou, e que,
      depois da análise, só escopo, acesso e custo parem. Em dezembro, `cycle_limit` parou 60
      vezes (mediana 1,2 h), e o coordenador em confiança plena já liberava ciclos sozinho.
    - Teto (core/cost.go): 12 ciclos ou 24 horas de execução por demanda, os dois por produto
      (`Product.cost_cycles`, de 3 a 30; `Product.cost_hours`, de 2 a 72; zero é o padrão). O
      `max_iterations` do produto continua gravado e volta a valer com o interruptor desligado.
      Tentativa de integração com o destino não conta ciclo, como antes.
    - Regra das horas (`engine/cost.go`, `costHours`): soma, em cada execução de etapa da demanda
      depois da análise, o tempo do agente (com as reaberturas da sessão), das verificações
      oficiais (com as rodadas na base da decisão 96) e da recuperação depois de um limite de
      tempo (`Run.times`: `agent_ms + gates_ms + recovery_ms`), mais a duração de cada
      arbitragem (decisão 98). Não conta: fila, espera por pessoa, por conta ou pelo ambiente de
      teste, preparação (VM subindo, cópia do repositório) e coleta. Execução sem os tempos por
      fase conta pelo relógio (início ao fim); execução em curso conta até agora. Demanda em curso
      quando a regra liga conta o que já gastou.
    - Onde para: no retrabalho (`rework` → `costRework`), no lugar do limite de ciclos, quando o
      ciclo seguinte passaria do teto de ciclos ou as horas chegaram ao teto; e no começo de
      desenvolvimento, testes ou homologação (`costBeforeStage`) quando as horas já chegaram ao
      teto (a execução que já começou termina; o teto é conferido antes da seguinte). A parada é a de limite de ciclos
      (`status failed`, `cycle_limit`, evento `cycle_limit`, causa `cost` na medição), com o
      texto "Teto de custo atingido: …" e `Demand.cost` (ciclo, horas, tetos, o que foi
      atingido, onde retoma, quando parou, uma linha por ciclo: quem devolveu, por qual
      critério ou verificação, e as horas daquele ciclo).
    - Só uma pessoa amplia: o coordenador não amplia nem encerra, em nenhum nível de confiança e
      com nenhuma autorização (`run()` recusa a ação do coordenador numa demanda parada no teto,
      e a recusa vira `autonomy_skipped` com o motivo; só "perguntar a uma pessoa" e a prioridade
      continuam). A pessoa usa o mesmo `POST /demands/{id}/cycles` com `hours` além de
      `additional` (até 10 ciclos e 48 horas por vez): ciclos sobem a partir do ciclo atual e
      horas a partir do que já foi gasto; ampliar o que não foi atingido é recusado. Parada nas
      horas antes de uma etapa volta àquela etapa sem gastar ciclo; parada nos ciclos volta ao
      desenvolvimento, como antes. A orientação da pessoa vai para `HumanNotes`.
    - Painel: o cabeçalho da demanda mostra "ciclo n de m · x h de y h de execução"; na parada, a
      seção do motivo traz o gasto, as linhas por ciclo e o botão de ampliar (ciclos, horas,
      orientação). Cadastro do produto ganha os dois campos; Recursos, "Teto de custo por
      demanda". Na tela Fluxo, "Teto de custo e arbitragem": paradas no teto (quantas, mediana
      de horas, abertas) e ampliações (`cost` em `GET /api/v1/metrics/flow`). O quadro, o
      prompt do coordenador, a conversa e a escada mostram "ciclo n de <teto>" (`CycleCeiling`:
      o teto medido, ou o limite do produto sem ele).
    - Interruptor `cost_ceiling` (Recursos), ligado por padrão; vale para demanda que não é de
      teste nem manual. Desligado, o limite de ciclos é o de antes, sem nenhum campo novo.
      Registros antigos carregam sem `cost` e se comportam como antes.
    - Correção de texto feita junto: o evento `commit_checks`, a seção das verificações do commit
      e o painel diziam "passaram" quando uma verificação tinha falhado e estava coberta pela base
      (decisão 96). Agora dizem "não devolveram a demanda: <nome> falhou inteira com e sem a
      demanda" ou "<nome> falhou só em casos que também falham sem a demanda" (`CommitResult`
      ganha `covered` e `whole`). O reaproveitamento no fim dos testes não usava a palavra.
    - Revê as decisões 60 (o limite de ciclos para a demanda; o orçamento de execuções e
      tentativas não muda), 55 na fase D (o coordenador em confiança plena dava ciclos; no teto
      de custo não dá mais, e o teto de ciclos da confiança plena deixa de ter o que liberar
      enquanto a regra está ligada) e 49 (a autorização de "mais ciclos" não vale no teto).
      A decisão 88 não muda: as passagens por etapa continuam como eram.
    Validação em docs/VALIDACAO.md. Não validado: agentes reais (quantos ciclos as demandas usam
    sem o limite antigo, quanto custa uma hora de execução real); o painel num navegador (só
    `node --check`).
98. 2026-12-20: o achado que volta pelo mesmo critério, e o impasse, são decididos por um árbitro,
    uma vez por achado, sem esperar uma pessoa. Fase 4 do pivot `praxis_v3`, parte 4b.
    - Motivo: nos lotes da fase 3, uma demanda voltou quatro vezes pelo mesmo critério, um defeito
      por entrada, e o último era discutível frente ao texto do critério; o controlador confere
      que o critério existe e que há reprodução, não se a leitura está certa. O impasse (decisão
      27) esperava uma pessoa.
    - Gatilhos (engine/arbitration.go, no retorno de testes ou homologação, dentro da execução que
      devolveu): a terceira devolução pelo mesmo critério (`core.ArbitrationReturns`), contada
      desde a última arbitragem decidida naquele critério e incluindo a entrada atual; e o
      impasse declarado (sem esperar a terceira). O achado arbitrado é o primeiro defeito aberto,
      com base no critério (decisão 92), que ainda não foi arbitrado.
    - Mesmo achado (`core.SameFinding`): o mesmo identificador; ou o mesmo critério e o título com
      a mesma chave do card de acompanhamento (`FollowUpKey`) ou com as mesmas palavras de
      problema (a semelhança da decisão 95). É assim que um achado derrubado não volta com outro
      identificador.
    - Quem arbitra (`chooseArbiter`): uma conta com o papel coordenação, livre, que não achou o
      achado, não é autora da demanda e não devolveu a demanda por aquele critério; de outro
      harness quando houver, senão outra conta do mesmo harness (em ordem de nome). Sem nenhuma:
      não há arbitragem, o motivo fica gravado uma vez por achado (`no_account`) e a demanda
      segue contando ciclos até o teto da decisão 97; não é erro nem parada.
    - Execução: conversa nova, prompt próprio (`runner.ArbitrationPrompt`), parecer de esquema
      fechado (`report.arbitration`: `holds`, `criterion_id`, `reason`, `missing`, `evidence`),
      limite de 10 minutos (`arbitrationTimeout`), dona `<demanda>#A<n>` (não aparece entre as
      execuções da demanda; aparece na arbitragem). Recebe: o critério com o texto, o achado com
      reprodução e evidência, até 5 arquivos da evidência (64 KB cada, mascarados, em
      `input/dossie/achado`), o diff (`change.patch`), as devoluções por aquele critério e as
      entregas depois delas (até 12 linhas) e as provas do critério no livro de evidências (até
      10). Sem credencial de escrita: código em `/fontes` só leitura e `/workspace` uma pasta de
      rascunho vazia, descartada. Prompt: uns 3 KB num caso típico, 26 KB no limite de tudo.
    - Resultado: `upheld` (vale) diz o que falta ao critério em termos que o desenvolvimento
      executa, e o desenvolvimento recebe esse texto junto dos achados (gasta ciclo, como toda
      volta). `overturned` (não vale) diz por quê, com critério e evidência: o achado vira
      observação (`demoted: arbitrated` no parecer e no livro de achados), a decisão vai para
      `autonomy` (`finding_arbitrated`) e para o PR/MR, e o controlador rebaixa o mesmo achado se
      ele voltar (`JudgeFindings`). Se nada mais devolve a demanda, a mesma etapa roda de novo sem
      gastar ciclo. Depois de arbitrado, uma nova devolução pelo mesmo achado só gasta ciclo.
    - Falha do árbitro (tempo, parecer fora do formato, sem cota, credencial recusada): sem
      resultado (`failed`, com o motivo); a demanda segue como se não houvesse arbitragem, a
      conta entra em quarentena ou pausa como em qualquer execução, e a próxima devolução tenta
      de novo. Só um parecer válido conta como a arbitragem do achado.
    - Impasse com a arbitragem ligada: depois da tentativa de arbitragem, a demanda volta ao
      desenvolvimento gastando ciclo, sem esperar uma pessoa (ou a etapa roda de novo, se o
      árbitro derrubou o que devolvia).
    - Prompts: com uma arbitragem decidida, desenvolvimento, testes e homologação recebem "LEITURA
      DOS CRITÉRIOS (decidida por arbitragem)" com uma linha por arbitragem; testes e homologação
      ouvem que achado derrubado não volta. A volta (`ReturnPrompt`) a leva fora da base estável.
      Sem arbitragem decidida, ou com o interruptor desligado, os bytes são os de antes (teste).
    - PR/MR: seção "Arbitragens de achados (decididas sem uma pessoa)", uma linha por arbitragem
      (gatilho, critério, achado, resultado, motivo, conta e harness do árbitro); a derrubada
      também em "Decisões tomadas sem uma pessoa". Painel: as arbitragens no detalhe da demanda,
      evento "Arbitragem de achado". Tela Fluxo e `cost.arbitrations` / `cost.triggers` /
      `cost.arbiter_hours` na rota de fluxo: disparadas, mantidas, derrubadas, falhas e não feitas
      por falta de conta.
    - Interruptor `arbitration` (Recursos), ligado por padrão; vale com a regra da decisão 92
      ligada, em demanda que não é de teste nem manual. Desligado, o impasse para como antes e
      nada muda. Demanda em curso: as devoluções anteriores contam para a terceira; um impasse
      que já espera uma pessoa continua esperando. Registros antigos carregam sem `arbitrations`.
    - Revê as decisões 27 (impasse decidido por uma pessoa), 92 (o item "árbitro do achado
      contestado fica para a fase 4") e 55 (o coordenador não é o árbitro: o modelo dele só
      recomenda; a arbitragem é uma execução de agente com prova no código).
    - Não faz: o campo para o desenvolvimento contestar um achado (o gatilho é a repetição e o
      impasse); arbitrar achado de regressão ou de segurança; arbitragem fora do passo da etapa.
    Validação em docs/VALIDACAO.md. Não validado: agentes reais (se o árbitro lê bem o critério,
    se a semelhança reconhece o mesmo achado reescrito, quanto tempo leva); o painel num
    navegador (só `node --check`).
99. 2026-12-20: a análise entrega um contrato: todas as perguntas numa parada só, respondidas de
    uma vez, e depois dela a demanda não pergunta mais. Fase 4 do pivot `praxis_v3`, parte 4c.
    - Motivo: o proprietário quer que o Praxis pergunte tudo na análise e depois "se vire". Hoje a
      análise podia parar até quatro vezes (demanda ligada, regra de negócio, problema anterior e,
      na melhoria, a proposta), e as etapas seguintes paravam de novo pelo critério que a
      plataforma não verifica. Em dezembro, 76 paradas foram de aprovação da proposta.
    - O que a análise entrega (core/contract.go, engine/contract.go): `questions`, cada uma com
      a pergunta, de 2 a 5 opções (`id`, `text`, `effect`: o que muda na entrega), a recomendada,
      o que assume se a pessoa a mantiver (`assumes`) e onde procurou a resposta antes de
      perguntar (`searched`); no máximo 8. Pode declarar também o critério que a plataforma não
      verifica (a lista fechada da decisão 55), que antes só as etapas seguintes declaravam.
    - O contrato junta, nesta ordem: a proposta da melhoria (aprovar ou devolver), a mudança de
      regra da correção (aceitar ou converter em melhoria), o problema anterior que impede provar
      um critério ou faz falhar uma verificação (tratar separadamente ou resolver), o critério
      não verificável (aceitar ou insistir) e as perguntas da análise. A recomendada vem marcada.
      Sem nenhuma, a demanda segue para o desenvolvimento sem parar (a correção já seguia assim).
      A demanda ligada (decisão 31) continua sendo decidida antes; os pré-requisitos (decisão 73)
      continuam com a sua tela. Uma parada `awaiting_approval`, situação `analysis`.
    - Recusa das perguntas (adjust. e do orquestrador): sem recomendada entre as opções, opção sem
      `effect` (não muda a entrega: é premissa), sem `assumes` ou `searched`, mais de 8, ou a
      recomendada com 4 palavras ou mais escrita igual no pedido, nos critérios ou nas instruções
      do repositório. O controlador pede a correção na mesma sessão uma vez só, e só se ainda
      houver correção de parecer disponível; o que a correção não resolveu vai à pessoa como
      veio, marcado ("Marcada pelo controlador: …"), em vez de perder a rodada.
    - Resposta: `POST /api/v1/demands/{id}/contract` com `answers` (`id`, `option`, `text`) e
      `all_recommended`. Cada resposta grava quem, quando e se manteve a recomendada (`kept`). A
      resposta parcial fica gravada e a demanda continua esperando; nunca há prazo nem resposta
      automática: sem resposta, espera. Opção que pede texto (devolver, converter, insistir,
      responder com texto) recusa sem ele. Com tudo respondido: proposta aprovada (com o
      refinamento no card, decisão 38) ou devolvida (a análise refaz e entrega outro contrato);
      regra aceita ou convertida (volta à análise como melhoria); problemas e critérios decididos
      como pelas rotas de antes; a demanda vai para o desenvolvimento, evento `contract_answered`.
    - Rotas de antes numa demanda que espera o contrato: `proposal/approve`, `rule/accept`,
      `preexisting` e `unverifiable` respondem a sua parte (as escolhas na ordem) e a demanda
      espera o resto; sem pergunta daquele tipo no contrato, recusam dizendo para usar
      `/contract`. `proposal/return` e `rule/convert` funcionam como antes e encerram o contrato.
      Numa demanda parada antes da regra, todas funcionam como antes.
    - Problema anterior com a decisão 95 ligada: na análise, o que não impede critério nem faz
      falhar verificação não é pergunta: com a reprodução conferida (arquivo `base_evidence` na
      pasta de saída, a mesma prova das etapas seguintes, porque o card nasce do que o
      controlador conferiu) vira card de acompanhamento em espera, ou cita o aberto; sem ela, fica
      como observação. O que impede um critério ou faz falhar uma verificação vira pergunta com
      "tratar separadamente" recomendado.
    - Depois da análise: as etapas recebem "CONTRATO DA ANÁLISE" (respostas e premissas) como
      parte do pedido. O critério não verificável que uma etapa descobre depois segue com ressalva
      decidida pelo controlador (`unverifiable_reserved`, PR em rascunho para conferência humana)
      e a etapa roda de novo; se nada pôde ser comprovado (`proven` vazio), continua parando, como
      falta de acesso. A homologação que sinaliza de novo a regra aceita no contrato segue
      (`rule_contract`). As duas vão para "Decisões tomadas sem uma pessoa".
    - Premissas (adjust. c): o desenvolvimento registra em `premises` o que assumiu para dúvidas
      que só apareceram depois (`premise`, `why`, `scope`), até 10 por parecer. Não param: vão
      para testes e homologação ("ASSUMIDO DEPOIS DA ANÁLISE", a que contraria critério ou
      resposta do contrato é defeito) e para o PR/MR ("Premissas e respostas da análise", com
      "Assumido depois da análise"). A que muda o que a demanda entrega (`scope: true`) para a
      demanda com a causa escopo ("Mudança de escopo: …").
    - Medição: `contract` em `GET /api/v1/metrics/flow` e na tela Fluxo: demandas com contrato e
      com perguntas, perguntas por tipo, respostas que mantiveram ou trocaram a recomendada,
      perguntas marcadas, paradas até o contrato respondido por demanda (meta 1) e premissas.
    - Interruptor `analysis_contract` (Recursos), ligado por padrão; vale em demanda que não é de
      teste nem manual. Desligado, prompts, esquema e paradas são os de antes, byte a byte
      (teste). Demanda em curso: a que já espera numa parada de antes continua nela; a que já
      passou da análise segue as regras de antes (as regras depois da análise só valem com o
      contrato respondido). Registros antigos carregam sem `contract` e sem `premises`.
    - Revê as decisões 24 (a aprovação da proposta é uma pergunta do contrato; a correção sem
      perguntas continua sem parada), 24 na parte da regra de negócio (a parada própria da
      análise vira pergunta; a da homologação só para se a regra não foi aceita no contrato), 35
      (o problema anterior visto na análise vira pergunta ou card) e 55 na parte do critério não
      verificável (a análise também declara; depois dela, vira ressalva).
    - Junto, acerto da decisão 97 pedido depois da 4b: enquanto a demanda sob o teto está na
      análise ou na fila, `cost` vinha nulo e a tela mostrava o limite antigo do produto. A API
      (`GET /demands`, `GET /demands/{id}` e o `max_iterations` do quadro) passa a mostrar o teto e
      o gasto zerado antes da primeira medição (`core.CostPreview`), sem gravar nada. Demanda de
      teste, manual, encerrada ou com a regra desligada vem como antes.
    - Não faz: a análise que prova que dá para testar (cortada no reescopo da 4c); as paradas de
      falha do Praxis (parte 4d); prazo para a resposta.
    Validação em docs/VALIDACAO.md. Não validado: agentes reais (quantas perguntas a análise faz,
    se a recusa por "já está no pedido" acerta, se o desenvolvimento usa premissas e com que
    critério marca escopo); o painel num navegador (só `node --check`).
100. 2026-12-20: a falha do Praxis depois da análise não espera uma pessoa enquanto o controlador
    pode tentar de novo: a etapa volta sozinha para a fila, com espera, e só para quando as
    tentativas acabam, como falha do Praxis, para quem administra. Fase 4 do pivot `praxis_v3`,
    parte 4d.
    - Motivo: a fase 1 já corrige o parecer na sessão (84), entrega o parcial quando o tempo
      acaba (85) e espera o ambiente (86), mas o que sobrava terminava em `error` esperando uma
      pessoa: o harness que caía repetia uma vez (decisão 41) e a VM travada uma vez (22); a
      verificação interrompida parava na terceira (60); o ambiente que não voltava parava na
      sexta conferência (86); o tempo esgotado parava sempre. Em dezembro, 228 paradas `error`.
    - Classe pela causa, nunca pelo texto livre (core/recovery.go, engine/recovery.go,
      `recoveryClass`): `harness` (o harness terminou com erro sem parecer, a assinatura de
      `infraRun` da decisão 41), `container` (`runner.InfrastructureError`: o container ou a VM
      não iniciou), `vm` (`ErrVMHung`, `ErrGateSessionLost`), `checks` (verificação oficial
      interrompida pela infraestrutura), `timeout` (tempo da etapa), `check_timeout` (tempo de
      uma verificação oficial) e `environment` (`runner.EnvironmentError`, depois das esperas da
      decisão 86). Erro sem classe para como antes e é contado com o seu texto (evento
      `auto_retry_unclassified`, tela Fluxo), para a lista crescer pelo que aparece.
    - Nunca volta sozinha: publicação (pode ter enviado ou aberto algo; push e abertura de PR são
      idempotentes, `Publisher.Open` acha o PR que já existe, então "tentar de novo" de uma pessoa
      é seguro), orçamento de execuções esgotado, parecer recusado depois das correções na sessão,
      configuração do produto (ferramenta de verificação que entrega os casos num formato que o
      controlador recusa), credencial recusada ou conta sem uso (já tratadas pelas contas, decisão
      41), escopo herdado e rota escolhida por uma pessoa (demanda manual).
    - Limites: até 3 novas tentativas por classe, etapa e ciclo, depois de 2, 10 e 30 minutos;
      tempo esgotado tem uma só, na hora, e continua de onde parou (abaixo). Cada tentativa é uma
      execução do `ExecutionBudget` (decisão 60) e entra nas horas do teto de custo (decisão 97);
      não conta ciclo nem falha operacional (a contagem operacional fica como estava antes da
      etapa). Orçamento esgotado: a parada de antes.
    - Espera: a demanda fica na fila com `recovery.pending` (classe, tentativa, hora); o
      escalonador não a pega antes da hora, então ela não ocupa vaga nem conta; a VM mantida da
      demanda é liberada na espera (o `Keeper` a solta como quando a demanda sai da fila) e a
      nova tentativa pega outra, como uma etapa nova; tempo esgotado volta na hora e mantém a
      VM. A nova tentativa reaproveita o workspace da demanda, a conversa do papel (decisão 89),
      as notas de andamento, o ponto de retomada e o cache da bancada; recomeça a etapa do mesmo
      commit.
    - Tempo esgotado (revê 85 nessa parte): depois da entrega parcial, quando a etapa ainda
      terminou pelo limite, ela volta uma vez por etapa e ciclo, na hora, com "RETOMADA DEPOIS
      DO LIMITE DE TEMPO" no prompt (`runner.TimeoutResumeSection`): o parecer parcial e as
      notas estão no histórico, e o agente continua sem refazer o que já comprovou. O segundo
      tempo esgotado é custo e para como antes ("limite de tempo", causa custo): uma pessoa
      amplia o limite. O mesmo vale para o tempo de uma verificação oficial (`check_timeout`).
    - Esgotadas as tentativas (revê 22, 41, 60 na parte da verificação interrompida e 86 na
      parada final): a demanda para em `failed` com "Falha do Praxis: <classe>. <Etapa>, ciclo
      N: K tentativa(s) automática(s) não resolveram (esperas de ...). Último erro: ... Quem
      administra confere a causa e usa “Tentar de novo agora”." (`core.PlatformStopText`, causa
      `platform`). Vai para quem administra: aviso `praxis_failure` só no webhook da instalação
      e novidade para quem tem a permissão de configurações, de qualquer produto; não chama o
      dono, o coordenador nem o prazo de espera. "Tentar de novo agora" (a rota `retry` de
      sempre) zera as tentativas daquela classe; numa demanda que espera uma nova tentativa,
      roda na hora.
    - Volta sozinha quando a causa passa: ambiente do produto (conferido a cada 30 min) e
      container ou imagem (a cada 15 min). A conferência é a própria etapa, cujo primeiro passo
      é a conferência do ambiente ou a criação do container; se falha de novo pela mesma
      classe, a demanda volta à parada em silêncio (sem evento, aviso nem execução gasta); se
      passa, segue (evento `auto_retry_resumed`). Conta e franquia já voltam sozinhas (decisão
      41). Harness, VM travada e tempo esgotado não têm detecção: uma pessoa tenta de novo.
    - Conflito com a branch de destino (revê 60 na mensagem): as três integrações continuam; a
      parada no limite diz a branch, se ela mudou de novo (e para qual commit), os arquivos do
      último conflito e o commit da branch com que conflitou (`core.IntegrationStopText`). É
      custo, não escopo nem falha do Praxis: o pedido ainda pode ser atendido como aprovado, cada
      integração gasta uma execução, e uma pessoa decide autorizar mais uma ou combinar a mudança
      concorrente.
    - Registro: `recovery` na demanda (`pending`, `tries`, `lines` com classe, etapa, ciclo,
      tentativa, espera, erro mascarado, resultado `retried`/`resolved`/`exhausted`/`cost`;
      `stop`; `conflict`), eventos `auto_retry`, `auto_retry_resolved`, `auto_retry_resumed`,
      `auto_retry_unclassified` e `praxis_failure`. Cada nova tentativa entra em "Decisões tomadas
      sem uma pessoa" (`auto_retry`) no PR/MR e no painel.
    - Painel: o quadro mostra "Nova tentativa automática às HH:MM (k de n: classe)" entre as
      esperas que se resolvem sozinhas (`wait_kind: retry`); o detalhe mostra a parada, a próxima
      tentativa e as linhas do que foi tentado; a parada tem o botão "Tentar de novo agora". Tela
      Fluxo e `recovery` em `GET /api/v1/metrics/flow`: por classe, tentadas, resolvidas,
      esgotadas e que viraram custo; horas em nova tentativa; paradas por falha do Praxis com a
      mediana da espera; retomadas sozinhas; erros sem classe, com o texto mascarado só para quem
      tem a permissão de configurações (a rota de fluxo não trazia texto de erro).
    - Interruptor `auto_retry` (Recursos), ligado por padrão; vale em demanda que não é de teste
      nem manual. Desligado, a nova tentativa única da decisão 41, a da VM travada (22), a
      parada operacional (60) e a parada do ambiente (86) são as de antes, sem `recovery` (teste).
      Demanda em curso: a que já espera uma pessoa continua esperando; a próxima falha dela segue
      a regra. Registros antigos carregam sem `recovery`.
    - Não faz: consertar o ambiente, reiniciar a VM ou trocar a conta (fase 5 do plano);
      classificar um container de verificação morto como infraestrutura (a saída nunca prova
      infraestrutura, decisão 93: continua falha funcional); nova tentativa da publicação.
    - Corrigido em 21/12/2026, depois do lote com agentes reais: o tempo esgotado com parecer
      parcial (decisão 85) que terminava a etapa pelo veredito do agente ("agente não conseguiu
      comprovar a entrega") caía em "erro sem classe" e parava; só o tempo esgotado sem parcial
      era classificado. Agora a classe vem do registro da execução, não do texto: execução com
      `partial` que terminou sem aprovar é `timeout` (volta uma vez, na hora, com a nota da
      retomada); o segundo tempo esgotado na mesma etapa e ciclo, com ou sem parcial, é custo, e a
      parada diz "Limite de tempo da etapa esgotado de novo…". Etapa com parcial que aprovou não
      muda. Continuam nunca voltando, mesmo com parcial: orçamento, publicação, acesso e
      configuração. E o veredito do próprio agente sem parcial (`lost` `unfinished`) e o parecer
      recusado (`refused`) deixam de entrar em "erros sem classe": param como antes, sem o evento
      `auto_retry_unclassified`. No mesmo acerto: a parada por falha do Praxis ficou fora do
      coordenador também no reconciliador (que abria a análise da parada sem coordenação) e na
      lista de paradas à espera de análise, e uma ação do coordenador nela é recusada por
      autorização ou por confiança plena (`core.PlatformStopped`); e o detalhe diz "as tentativas
      automáticas do desenvolvimento" com a contração de cada etapa.
    Validação em docs/VALIDACAO.md. Não validado: agentes reais; VM Windows de verdade (VM
    travada, sessão de verificação perdida, boot que não termina); o painel num navegador (só
    `node --check`).
101. 2026-12-21: cada demanda tem o seu ambiente de dados, criado de uma referência do produto e
    só dela, quando o produto adere. Fase 5 do pivot `praxis_v3`, parte 5a (container Linux).
    - Motivo: as demandas de um produto dividiam o mesmo servidor de banco de teste, com fila por
      capacidade (recurso compartilhado, decisão 72): o que uma demanda gravava, sujava ou
      travava aparecia para as outras, e a espera pela base era a maior causa de demanda parada
      sem trabalho. O proprietário aceitou em 19/12 o custo de disco e de cópia.
    - Cadastro do produto `demand_environment` (core/demandenv.go): `enabled`, `image`,
      `command` (substitui o ponto de entrada da imagem; vazio, a imagem como foi construída),
      `port`, `mounts` (`from` relativo à pasta de referência, pasta ou arquivo; `to` absoluto no
      serviço; `mode` `copy`, copiado para cada demanda e gravável, ou `shared`, montado somente
      leitura direto da referência; ao menos um `copy`), `ready_command` (roda no serviço,
      `sh -c`, até terminar bem, por `ready_seconds`, padrão 60; sem comando, pronto quando o
      container fica de pé 2 s), `service_env` (nomes; os valores ficam no cofre sob
      `service_env_id`, só de escrita, como o ambiente de teste), `variables` (as das etapas, com
      `{host}` e `{porta}`), `memory_mb` (2048) e `cpus` (2). Só produto Linux nesta parte; sem
      senha gerada: usuário e senha do banco continuam no ambiente de teste do produto.
    - Pasta de referência: `ambientes/referencias/<slug do produto>` na pasta de dados (sem slug,
      o ID), mantida por quem administra; as cópias ficam em `ambientes/demandas/<demanda>`. A
      revisão da referência é um resumo do cadastro do serviço e dos caminhos, tamanhos, modos,
      donos e horas dos arquivos; ela entra nas chaves das verificações por commit (93), do
      livro (94) e da base (96) só quando a demanda tem ambiente (sem ele, as chaves são os bytes
      de antes, com teste).
    - Rede: cada ambiente tem uma rede Docker interna (sem saída) cortada em `/28` de
      `PRAXIS_ENV_SUBNETS` (padrão `10.231.0.0/16`), com o serviço no endereço fixo `.2` e a
      segunda metade da sub-rede para os outros containers (`--ip-range`), então o endereço é o
      mesmo depois de parar, reiniciar ou recriar o container. A etapa e as verificações oficiais
      da demanda entram nessa rede antes de começar (`docker network connect`), mantendo a saída
      pela rede padrão; alcançam o serviço por `ambiente` ou pelo endereço; outra demanda não.
    - Variáveis entregues à etapa e às verificações: `PRAXIS_AMBIENTE=1`,
      `PRAXIS_AMBIENTE_HOST`, `PRAXIS_AMBIENTE_PORTA` e as `variables` do cadastro. Não são
      segredo: vão na linha do docker e substituem a variável do ambiente de teste de mesmo nome
      (o host do banco compartilhado, por exemplo), que sai do mapa mascarado. O prompt ganha
      duas frases ("AMBIENTE DA DEMANDA"): o serviço é só da demanda e o que as variáveis são (a
      seção inteira, com a ferramenta, é da parte 5c).
    - Ciclo de vida (engine/demandenv.go, `prepareEnv`): na preparação de cada etapa, desde a
      análise, fora do lock do motor. Sem ambiente: copia a referência para `<demanda>.novo` e
      renomeia no fim, uma cópia de cada vez na instalação, mantendo dono, modo e horas de cada
      arquivo (o serviço roda com o usuário da própria imagem); depois rede, container e
      prontidão. Com ambiente: inicia o container parado ou recria o container que sumiu, com os
      dados que tinha. Mantido entre etapas e ciclos; parado (dados mantidos) quando a demanda
      sai da fila (`envLeft`, depois da etapa, e a varredura a cada 10 min para a que saiu por
      uma pessoa); removido 72 h depois do fim da demanda (`environment_keep_hours`) ou depois
      de 3 dias parado fora da fila (`environment_idle_days`); a demanda que volta recebe um novo
      da referência, com evento. Cancelada no meio da criação, não fica pasta `.novo`, container,
      rede nem registro.
    - Sobra com o mesmo nome: antes de cada cópia nova, o container e a rede com o nome do ambiente
      da demanda que ainda existam sem registro (o desfazer cuja remoção falhou, um banco
      restaurado de um backup anterior ao ambiente) são removidos; a remoção que falha é falha de
      infraestrutura e nada é copiado. Com registro e dados, a rede com outra sub-rede é refeita
      com a do registro, e o serviço com ela, mantendo os dados (evento `environment_started`).
    - Disco: teto de 120 GB (`environment_max_gb`) para todos os ambientes. A demanda cuja cópia
      passaria do teto espera na fila antes de sortear agente (`envDiskHold` no `Tick`; espera
      `environment_disk` no quadro, evento `environment_disk_wait`), e a varredura remove, até
      caber, os ambientes de demandas encerradas e depois os parados há mais tempo; nunca o de
      uma demanda na fila ou em execução. O disco de um ambiente é medido na cópia e quando ele
      para.
    - Referência ausente ou incompleta (pasta, um `from` ou o valor de uma variável do serviço):
      erro de configuração `environment_config` (decisão 100 com zero tentativas e sem
      conferência sozinha): a demanda para como "Falha do Praxis", para quem administra, dizendo
      o que falta; a etapa não gasta execução. Serviço que não fica pronto no tempo é
      `runner.EnvironmentError` (`Service`): as esperas da decisão 86 e depois a classe
      `environment`.
    - Reinício do controlador: `Docker.Recover` deixa os containers com `praxis.use=environment`;
      a próxima etapa encontra o serviço de pé (ou o inicia) com os dados. A varredura remove os
      órfãos: container ou rede de ambiente sem registro, pasta sem registro, `.novo` e cópias da
      base que ninguém usa.
    - Rodada na base (decisão 96): roda num ambiente temporário criado da referência como ela
      está agora (`ambientes/base/<execução>`, rede própria), removido no fim da rodada. Os
      resultados da base são do produto, compartilhados por chave entre as demandas, e o ambiente
      de uma demanda tem o que as etapas dela gravaram: não pode servir de base.
    - Reuso de rodada de verificações (gate reuse) é recusado com ambiente por demanda (o ambiente
      muda).
    - Registro: `demand_env` por demanda (sub-rede, endereço, porta, revisão, bytes, estado
      `running`/`stopped`/`removed`, geração, criação, último uso, parada, remoção e motivo);
      `Run.Environment` (`created`, `recreated`, `started` ou `kept`, ms até pronto, ms da cópia,
      bytes copiados, geração, revisão, ms do ambiente da base); eventos `environment_created`,
      `environment_recreated`, `environment_started`, `environment_stopped`,
      `environment_removed`, `environment_disk_wait` e `environment_base`. Nenhum valor de
      `service_env` em registro, evento, erro ou API (as saídas do docker são mascaradas).
    - Painel e API: Recursos lista os ambientes (demanda, estado, endereço, disco, criação, último
      uso), o disco contra o teto, as demandas que esperam disco e o botão Remover (`POST
      /demands/{id}/environment/remove`, `demands.operate`, recusado com a etapa rodando);
      `GET /environments`; `demand_env` no detalhe da demanda; a tela Fluxo e `environments` em
      `GET /metrics/flow` medem criações, recriações, inícios, a mediana até o serviço pronto e da
      cópia, gigabytes copiados, rodadas na base, esperas por disco, paradas por referência e o
      disco de agora. Reiniciar e Restaurar ficam para a 5b.
    - Interruptor `demand_environments` (Recursos), ligado por padrão, e adesão do produto
      (`demand_environment.enabled`). Desligado, ou produto sem cadastro: nenhuma chamada ao
      Docker, nenhuma pasta, prompts, chaves, registros e containers como antes (teste). Demanda em
      curso de um produto que adere depois: a próxima etapa dela cria o ambiente da referência
      (evento) e as chaves das verificações mudam, então a verificação do commit roda de novo no
      ambiente novo; a etapa que já está rodando termina como começou. Registros antigos carregam
      sem nada novo.
    - Não faz nesta parte: reiniciar ou restaurar pelo agente ou pela pessoa e a escada de reparo
      (5b), a seção do prompt com a ferramenta (5c), VM Windows (5d); prova no commit de destino
      (proof.go) e saúde do produto continuam no ambiente comum do produto.
    Validação em docs/VALIDACAO.md.
102. 2026-12-21: o ambiente da demanda é reiniciado e restaurado da referência pelo controlador, antes
    do agente, quando não fica pronto ou a conferência do ambiente falha, e por uma pessoa no painel;
    a parada diz quando foi forçada. Fase 5 do pivot `praxis_v3`, parte 5b.
    - Motivo: na 5a, um serviço travado ou com os dados quebrados só tinha as esperas da decisão 86 e
      a parada da decisão 100, embora o remédio seja mecânico (reiniciar; se não bastar, voltar à
      referência). E a parada do serviço era sempre de 20 s e, quando o serviço não terminava, o
      evento dizia só "parado": num servidor de banco, parada forçada é recuperação na subida
      seguinte.
    - Reiniciar: o sinal de parada, depois de `stop_seconds` (cadastro, padrão 20, até 300) o
      encerramento à força, e o serviço sobe de novo com os dados. Restaurar: a referência como está
      agora é copiada ao lado dos dados (`<demanda>.novo`; o teto de disco conta as duas cópias;
      sem folga, não restaura), o serviço para, o container é removido (a rede fica), as pastas são
      trocadas e o serviço é criado de novo no mesmo endereço e sub-rede. O que a demanda gravou se
      perde, e o evento e o diálogo dizem isso. Cancelada durante a cópia, a restauração deixa os
      dados como estavam e nenhum `.novo`; terminada a cópia, a troca termina mesmo se a etapa for
      cancelada. O registro passa a dizer a revisão nova logo depois da troca, antes de apagar a
      cópia antiga (`<demanda>.velho`).
    - Troca interrompida por uma queda do controlador: (a) entre os dois renomes (`<demanda>`
      ausente, `.velho` presente, registro com dados), a varredura devolve os dados, e o registro,
      ainda com a revisão anterior, confere com eles; se a preparação de uma etapa chega antes da
      varredura, ela não acha os dados e recria o ambiente da referência (ação `recreated`, rede e
      sub-rede novas), e a varredura depois apaga o `.velho`: o resultado é o da restauração que
      estava em curso, o que é aceitável (a restauração tinha sido pedida). (b) Depois da troca
      (`<demanda>` e `.velho` presentes), o `.velho` é lixo: a varredura o apaga, e a restauração
      seguinte o apaga antes do primeiro renome, com o lock do ambiente na mão, sem esperar a
      varredura. (c) `.novo` sozinho sai na varredura.
    - O encerramento do controlador cancela as operações pedidas por uma pessoa em curso (como as
      etapas e as análises pelo modelo), em vez de esperar uma cópia de gigabytes: cancelada na
      cópia, a restauração deixa os dados como estavam; com a troca já feita, ela termina e o serviço
      sobe na próxima etapa. O evento `environment_repair` diz que o pedido foi interrompido pelo
      encerramento do controlador e o que ficou. Pedidos novos depois do encerramento são recusados.
    - O prompt da etapa avisa quando os dados voltaram à referência: a seção "AMBIENTE DA DEMANDA"
      ganha uma frase com a última vez (`reset_at`, `reset_by` no registro: reparo do controlador,
      pessoa, antes das verificações ou recriação) e que o que foi gravado antes disso não existe
      mais e deve ser refeito se a etapa precisar; com `restore_before_checks`, uma frase fixa: o
      ambiente volta à referência antes de cada rodada das verificações oficiais, não conte com
      dados gravados por etapas anteriores nem pelas suas preparações. O resto da seção é da 5c.
    - Toda parada (saída da fila, reinício, restauração) lê o código de saída do container: 137
      sem falta de memória é parada forçada (`last_stop.forced`), e o evento diz que o serviço não
      terminou no prazo e foi encerrado à força, com o que fazer (aumentar `stop_seconds` ou ligar o
      init). Falta de memória é dita à parte.
    - Init do Docker (`init`): ligado sozinho só quando `command` substitui o ponto de entrada da
      imagem (o processo do produto vira o primeiro do container e não repassa o sinal; medido: o
      serviço em node sem tratador leva os 20 s e sai com 137; com o init, 0,4 s e 143); sem
      `command` fica desligado, porque a imagem pode ter um ponto de entrada que precisa ser o
      primeiro processo (a do Firebird já roda o `tini` e encerra em 0,4 s). O campo liga ou desliga
      à mão. Vale para containers criados a partir de agora (criação, recriação e restauração).
    - Escada de reparo do controlador, antes do agente (engine/demandenvrepair.go): quando o serviço
      de um ambiente que a demanda já tinha não fica pronto (na preparação da etapa) ou quando a
      conferência do ambiente do produto (decisão 86) falha na máquina da etapa: reiniciar; se o
      serviço não ficar pronto ou a conferência, rodada de novo pelo controlador na rede da demanda,
      falhar, restaurar da referência; se ainda falhar, as esperas da decisão 86 e depois a classe
      `environment` da decisão 100. Uma vez por etapa e ciclo (`ladder_for`). Na preparação, a etapa
      segue no mesmo passo; depois da conferência, a demanda volta à fila na hora, sem espera nem
      ciclo. Um ambiente recém-copiado que não fica pronto não tem escada (o defeito é da
      referência). Eventos `environment_repair` (início, o que resolveu ou que não resolveu),
      `environment_restarted` e `environment_restored`; `Run.environment.repair` com cada passo e
      `repaired`. É decisão tomada sem uma pessoa. A execução interrompida pela conferência fica
      registrada com o erro e `environment.repair`, e não conta ciclo nem tentativa da decisão 100
      (a demanda volta à fila antes da classificação). O evento "não resolveu" diz também que os
      dados gravados antes se perderam, quando houve restauração.
    - A escada pela conferência do ambiente dispara com qualquer falha da conferência do produto na
      máquina da etapa, tenha ou não a ver com o serviço da demanda. Se a causa for outra (pasta do
      sistema quebrada, licença, rede), o reinício não resolve, a restauração apaga o que a demanda
      gravou e também não resolve, uma vez por etapa e ciclo. Por isso, num produto com ambiente por
      demanda, a conferência do ambiente deve testar o serviço da demanda (pelas variáveis entregues à
      etapa, como `PRAXIS_AMBIENTE_HOST` e `PRAXIS_AMBIENTE_PORTA`), porque é ela que decide o
      reparo. Sem opção nova por enquanto; o evento "não resolveu" lembra isso.
    - A conferência refeita pelo controlador roda nas condições da máquina da etapa, tanto quanto dá:
      numa cópia do código da demanda feita como a da rodada oficial (`runs/<execução>/envcheck`,
      pasta própria, refeita a cada conferência e removida no fim, para não atrapalhar a rodada
      oficial que vem depois; um produto pode ter a conferência como script do repositório), com o
      ambiente de teste da etapa e na rede da demanda. Na medição da 5b com o executor de verdade,
      ela rodava com a pasta `gates`, que antes do agente ainda não existe, e o Docker recusava a
      montagem; o executor falso dos testes não montava nada. Corrigido em 21/12/2026, com o teste
      de container de verdade que faltava.
    - "A conferência não pôde ser rodada" não é "a conferência rodou e reprovou". Só conta como
      rodada a conferência cujo comando o executor rodou: terminou, saiu com código de erro ou passou
      do tempo. A cópia do código que falha, o container que não é criado ou não começa (erro de
      infraestrutura do executor) e qualquer outro erro antes do comando não contam. Sem resultado
      da conferência depois do reinício, a escada para ali e não restaura, porque restaurar apaga o
      que a demanda gravou e não há sinal de que os dados sejam a causa. O evento diz que o reinício
      foi feito, que a conferência não pôde ser refeita pelo controlador e que os dados foram
      mantidos. A etapa segue pelo caminho da falha da conferência na máquina da etapa, que rodou e
      reprovou: as esperas da decisão 86 e depois a classe `environment` da decisão 100. O
      cancelamento segue como cancelamento. Se a conferência deixa de rodar só depois da
      restauração, o evento diz que a restauração foi feita e os dados se perderam, sem confirmação.
    - Depois de uma escada na preparação, o evento `environment_started` diz com que dados o
      ambiente ficou pronto: "pronto depois do reparo do controlador, com os dados da referência do
      produto (revisão …; o que a demanda tinha gravado se perdeu)" quando houve restauração, "(reinício),
      com os dados que tinha" quando só o reinício bastou, com o tempo total. A ação da execução
      continua `started`, e `Run.environment.repair` diz o que foi feito.
    - Por uma pessoa (`demands.operate`), em Recursos e na página da demanda: Reiniciar (só com o
      serviço ligado), Restaurar e Remover, com o diálogo do painel; recusados com a etapa da demanda
      rodando, com o ambiente em uso ou já em reparo. A resposta vem na hora (202) e a operação roda
      em segundo plano; a lista e a demanda mostram "Reiniciando…" ou "Restaurando da referência…",
      e os eventos levam quem pediu. Uma etapa que começa nesse meio espera a operação terminar
      (lock do ambiente) e usa o ambiente que ficou. Restaurar um ambiente parado não o liga.
    - A página da demanda lê o ambiente do topo da visão (`demand_env` e `demand_env_repair` em `GET
      /demands/{id}`, ao lado de `criteria` e `evidence_book`), não de dentro de `demand`. Até a
      correção de 21/12/2026 o painel lia de `demand` e a página não mostrava o ambiente nem os
      botões (visto num navegador contra a instalação); o teste agora monta a visão pela própria API.
    - Histórico da demanda, filtro "Decisões e falhas": `environment_repair`,
      `environment_restored`, `environment_restarted` e `environment_removed` entram, porque o
      reparo é decisão tomada sem uma pessoa e a restauração apaga o que a demanda gravou. O reparo
      do controlador tem a marca do Praxis; o pedido de uma pessoa (o evento leva `actor`; a remoção
      passou a levar também) é ação humana; o reparo que não resolveu, a conferência que não pôde
      ser refeita e o pedido que falhou, não foi feito ou foi interrompido são falha.
      `environment_created`, `environment_started` e `environment_stopped` ficam só em "Tudo".
    - Restaurar antes das verificações oficiais (`restore_before_checks` no cadastro, desligado por
      padrão): antes de cada rodada das verificações oficiais da etapa (`officialRound`), o ambiente
      volta à referência, e o resultado do commit é sempre o da referência com o commit. Sem disco
      para a cópia ao lado, a rodada roda nos dados como estão e o evento diz isso.
    - Referência nova num ambiente que existe: a preparação da etapa nota a revisão nova, grava em
      `reference` e escreve uma vez `environment_reference_changed`. O ambiente continua com a cópia
      que tinha, e as chaves das verificações por commit (93) e do livro (94) continuam as da
      revisão copiada: restaurar da mesma revisão não as derruba. Quem troca é uma pessoa
      (Restaurar), a escada de reparo ou a opção de restaurar antes das verificações, que copiam a
      referência como está; então a revisão do ambiente muda, as chaves mudam e as verificações do
      commit rodam de novo (a rodada que restaurou já grava o resultado na chave nova). A rodada na
      base (96) sempre usa a referência atual.
    - `Run.environment` passa a ser gravado logo depois da preparação (a página da demanda mostra a
      ação durante a etapa), e as execuções contam `checks_restores`.
    - Textos com vírgula decimal (`0,7 s`, `1,5 GB`), como o resto do painel.
    - Medida (`environments` em `GET /metrics/flow`, tabela "Ambiente por demanda" do Fluxo):
      reparos do controlador e quantos resolveram; reinícios pelo reparo e por uma pessoa;
      restaurações pelo reparo, por uma pessoa e antes das verificações; paradas do serviço e quantas
      foram forçadas. Vêm das operações guardadas no registro do ambiente (`ops`, até 100) e das
      execuções. As paradas contam toda parada do serviço (saída da fila e as de dentro de reinícios
      e restaurações de um serviço ligado, `ops[].stopped`), e as forçadas são sempre uma parte
      delas; até a correção de 21/12/2026, `stops` contava só a saída da fila e `forced_stops` contava
      todas (medido: 12 e 6, para 6 forçadas de verdade). Registros de antes da correção não têm
      `stopped`: neles, reinício ou restauração conta como parada só quando foi forçada.
    - Registros antigos carregam sem os campos novos; um produto sem `stop_seconds` usa 20.
    - Não faz nesta parte: a ferramenta do agente para reiniciar e restaurar o seu ambiente e a seção
      inteira do prompt (5c); VM Windows (5d).
    Validação em docs/VALIDACAO.md.
103. 2026-12-21: o painel deixa de reler todas as execuções do banco a cada consulta. Achado no
     primeiro dia de demandas reais na v3: com seis etapas rodando e o painel aberto, toda resposta
     da API passou a levar de 9 a 29 s.
    - Causa: `Store.Runs(id)` lia e decodificava todas as execuções da instalação para devolver
      as de uma demanda, e o banco tem uma só conexão. A página de uma demanda pede a visão dela a
      cada segundo enquanto algo é gravado (o fluxo), a tela da equipe a cada 2 s (`GET /team`) e o
      quadro a cada 5 s (`GET /board`), os três lendo todas as execuções. Com cerca de 1.500
      execuções (as dos lotes de teste do pivot e as conversas do coordenador entram na conta),
      cada leitura custava perto de 0,8 s: uma página de demanda aberta já ocupava a conexão.
    - `Store.Runs(id)` e `Store.RunsWithStatus(status)` consultam só o que foi pedido, por dois
      índices parciais (`run_demand` e `run_status`, sobre o `demand_id` e o `status` do documento,
      onde `kind='run'`). A ordem é a de `List`. `GET /team` pede só as execuções em andamento.
    - `Store.RunsShared()` é a lista de todas as execuções para quem só lê (o quadro): enquanto
      nenhuma execução foi gravada, lê só um número. O número é a geração das execuções
      (`generations`), contada por três gatilhos do banco em toda inserção, alteração e remoção de
      um documento `run`, qualquer que seja o caminho de gravação: nenhuma escrita deixa uma
      execução antiga na lista. Quando o número anda, a execução cujo texto guardado é o que já
      estava decodificado não é decodificada de novo. Quem chama pode reordenar a lista que
      recebe, mas não altera uma execução.
    - Medido com 1.500 execuções de 25 KB: todas, 777 ms; as de uma demanda, 2,9 ms; as em
      andamento, 2,5 ms; a lista compartilhada sem gravação, 0,5 ms, e 368 ms logo depois de uma.
    - Um binário anterior abre o mesmo banco: ignora os índices, a tabela e os gatilhos.
    - Não faz: mais de uma conexão de leitura; a mesma economia para a lista de demandas do
      quadro; a remoção das execuções de cards encerrados.
    Validação em docs/VALIDACAO.md.
104. 2026-12-21: o quadro oferece a ordem dos cards dentro das colunas. Pedido do dono no primeiro
     dia de demandas reais na v3: a raia do pull request tinha 114 cards esperando o merge, da espera
     mais longa para a mais curta, e os PRs do dia ficavam no fim, atrás de "Ver os 114".
    - Ao lado dos filtros do quadro (busca, produto), um seletor: "Ordem do quadro" (a de sempre:
      prioridade, depois o que está mais perto da entrega; no grupo do merge, a espera mais longa),
      "Mais recentes primeiro" e "Mais antigas primeiro".
    - As duas ordens novas seguem o último movimento de cada demanda: o fim da última execução dela
      ou, enquanto nenhuma terminou, a criação (`waiting_since` de `GET /board`). Valem dentro de
      cada grupo de uma raia (em execução, na fila, falta o merge) e nas encerradas; os grupos e as
      contagens não mudam. "Sua vez" continua da espera mais longa para a mais curta.
    - A escolha é da tela (como a busca e o produto do quadro): resiste à atualização automática
      de 5 s e volta à ordem do quadro quando a página é recarregada. Nada muda no controlador nem
      na fila dos agentes.
    - Não faz: ordenação na lista de Demandas; ordem por número ou por produto; guardar a escolha
      entre sessões.
    Validação em docs/VALIDACAO.md.
105. 2026-12-21: a verificação oficial que a parada da etapa interrompe não vira resultado. Visto na
     publicação das decisões 103 e 104, com quatro etapas rodando: a verificação em curso devolveu o
     erro da parada e o histórico registrou "<verificação>: false"; a execução guardou a verificação
     como reprovada (causa "funcional" numa VM, "infraestrutura" num container); uma rodada na base
     ficou como "não terminou" e a comparação escreveu "são da demanda". Nada disso decidiu coisa
     alguma (a rodada terminava com erro, o commit não ganhava resultado e a etapa voltava à fila),
     mas o histórico e a execução diziam o que não aconteceu, a cada reinício.
    - Parada da etapa: o controlador encerrando, a pausa ou o cancelamento da demanda. Um limite de
      tempo da etapa não é parada: ele encerra o contexto com a própria causa e continua com o
      resultado que já tinha ("tempo esgotado").
    - Verificação interrompida pela parada: o evento diz "interrompida pela parada do controlador,
      antes de terminar; não é um resultado da verificação" (ou "pela pausa ou pelo cancelamento da
      demanda"); a execução não guarda a verificação, nada é comparado com a base nem decidido, e a
      rodada termina ali. A próxima entrada da etapa roda de novo.
    - Rodada na base interrompida pela parada: o evento diz que não é uma observação da base; as
      verificações que terminaram na base antes da parada ficam guardadas para reaproveitar; a
      comparação não é feita, nenhuma falha vira "da demanda" e nenhum card de acompanhamento é
      aberto por ela.
    - Não muda: a execução interrompida continua fechada como falha, na classe "Interrompida por
      pausa, cancelamento ou parada" (decisão 88); a verificação que terminou antes da parada vale;
      o aviso de ponto de recuperação não validado, que a parada também provoca.
    Validação em docs/VALIDACAO.md.
106. 2026-12-21: a verificação oficial que reprova as mesmas falhas no mesmo código não devolve a
     demanda outra vez. Visto no primeiro dia de demandas reais na v3: quatro demandas ficaram horas
     dando voltas dentro do desenvolvimento, uma delas no ciclo 5. O código de cada uma estava
     pronto; a verificação de navegação do fim do desenvolvimento reprovava por falhas que não eram
     da demanda, o controlador a devolvia, o desenvolvedor respondia que não tinha o que corrigir
     sem mudar o commit, e a mesma verificação rodava de novo, até o teto de ciclos. Duas causas, e
     uma regra para cada.
    - Caso que não termina dos dois lados (ajusta a decisão 96). Num produto, um caso da suíte
      esgotava o limite de tempo do próprio caso, igual com e sem a demanda; a regra da mesma
      assinatura nunca cobria o caso que "não terminou no candidato", e esse único caso devolvia
      toda demanda do produto. Agora ele é comparado como os outros: coberto quando falhou na base
      com o mesmo `failure_type` e a mesma `signature` (o passo em que ficou esperando). Continuam
      fora: o caso instável (`flaky`), o caso sem assinatura, a suíte que não terminou ou foi
      cortada.
    - Mesmas falhas no mesmo código (`engine/stalled.go`). Uma rodada que reprova pelo código
      devolve a demanda, como antes. Se a rodada seguinte roda sobre a mesma árvore do commit e não
      acha nada novo (cada falha que devolveria a demanda já estava no último resultado dessa
      árvore, que também reprovou), outra volta não muda nada e a rodada não devolve: as
      verificações seguem com ressalva, pelo caminho da verificação que falha inteira dos dois
      lados (decisão 96). `CheckResult.baseline.result` fica `stalled`, o resultado do commit
      guarda as verificações em `stalled`, o candidato vira conferência humana (PR/MR em rascunho,
      `Demand.autonomy.whole` com `stalled`, os casos e as identidades das falhas) e a decisão
      `stalled_check` entra na seção das decisões tomadas sem uma pessoa.
    - Quem julga: os testes e a homologação recebem a seção "VERIFICAÇÃO REPROVADA QUE SEGUE COM
      RESSALVA", com os casos que a base não cobriu e o pedido de dizer se a falha é da demanda
      (`changes_requested`, com a reprodução) ou do ambiente e de algo anterior a ela (`preexisting`).
      Nenhum texto diz que a falha não é da demanda: a ressalva só diz que outra volta ao
      desenvolvimento não mudaria o resultado. Nenhum problema anterior é separado e nenhum card de
      acompanhamento é aberto por ela.
    - As mesmas falhas continuam com a ressalva nas rodadas seguintes da demanda (o fim dos testes,
      no commit com os testes que o testador gravou), sem decisão nova. Uma falha nova devolve a
      demanda, como antes, e só a rodada que a repetir é liberada.
    - Nunca liberado por esta regra: a compilação (`kind` `build`) que falha só com a demanda, a
      verificação que não terminou (limite de tempo, infraestrutura), a suíte que não terminou ou
      foi cortada, a rodada em que as verificações alteraram arquivos versionáveis, o ambiente do
      produto fora do ar depois da reprovação (decisão 86).
    - Muda o que a decisão 96 dizia: a verificação que passa na base e falha com a demanda era
      "nunca liberada". A comparação com a base continua sem liberá-la; a segunda reprovação igual
      do mesmo código agora segue com a ressalva, para quem testa e homologa julgar, em vez de dar
      voltas até o teto de ciclos.
    - Não validado: uma VM Windows de verdade, agentes reais julgando a ressalva, e o efeito sobre
      a qualidade dos PRs de um produto real.
    Validação em docs/VALIDACAO.md.
107. 2026-12-21: a mesma falha não vira falha nova pelo ruído da mensagem. Visto na primeira rodada
     das demandas reais depois da decisão 106: a regra do caso que não termina funcionou, e duas
     demandas voltaram ao desenvolvimento mesmo assim. A suíte de navegação do produto falha em
     casos que não são das demandas, e a mensagem de um mesmo caso muda de uma execução para outra:
     o registro de chamadas da ferramenta conta as tentativas enquanto ela esperava ("19 ×" na
     base, "18 ×" na rodada) e mostra o elemento que o localizador achou naquele instante, com o
     que a página já tinha carregado. O conjunto de casos que falha também varia de rodada para
     rodada (de 2 a 6 no mesmo código). Como a assinatura era o resumo da mensagem inteira e a
     regra das mesmas falhas olhava só o último resultado, a mesma falha virou "outra assinatura".
    - Assinatura (`runner.signatureText`): `CaseAttempt.signature` é calculada sobre a mensagem sem
      o contador de repetições no começo de uma linha (vira `N ×`) e sem o retrato do elemento
      numa linha `locator resolved to <...>`. A mensagem guardada e mostrada continua inteira. O
      erro, o passo em que a ferramenta esperava, o esperado e o recebido continuam na assinatura,
      e também o elemento que o próprio erro cita.
    - `core.BaselineContract` passa a `baseline/2`: o resultado da base guardado com as assinaturas
      de antes não casaria com as novas, então a base roda de novo na primeira reprovação depois
      da publicação.
    - Regra das mesmas falhas (ajusta a decisão 106, `engine/stalled.go`): a identidade de uma
      falha passa a ser o caso da verificação, sem a assinatura (`stalledKey`). No mesmo código,
      uma mensagem diferente é o tempo da execução, não outra falha.
    - A regra passa a ler todas as rodadas anteriores do mesmo código que devolveram a demanda (as
      execuções da demanda cuja última rodada tem a mesma chave do resultado do commit), e não só o
      último resultado, e conta todo caso que falhou nelas, também o que a base cobriu na hora. A
      rodada é liberada quando cada falha que devolveria a demanda é de um caso que já falhou
      nesse código, mesmo que nenhuma rodada anterior tenha tido todos de uma vez.
    - Continua devolvendo a demanda: o caso que nunca tinha falhado nesse código e a verificação
      sem casos que nunca tinha reprovado nele. O que a decisão 106 nunca libera continua igual.
    - A decisão de uma pessoa e o card de acompanhamento continuam usando a assinatura
      (`core.GateKey`): os gravados com a assinatura de antes deixam de casar com um caso cuja
      mensagem tem esse ruído, e a falha é julgada de novo.
    - Não validado: outras ferramentas de teste com outro ruído na mensagem (só o formato visto
      foi tratado na assinatura; a identidade pelo caso cobre o resto na segunda rodada); o efeito
      nas demandas reais depois da publicação.
    Validação em docs/VALIDACAO.md.
108. 2026-12-21: a entrega do workspace de uma VM Windows não entra em link de pasta, e a bancada
     gravada de outro jeito é descartada (ajusta a decisão 91). Visto na primeira troca de VM de uma
     demanda real de um produto Windows: a compilação oficial, que passava, reprovou na VM nova com
     o erro do próprio script de build do produto ("a pasta de saída é uma pasta real e a pasta do
     perfil já existe"). O produto guarda a saída da compilação atrás de uma junção (a pasta de
     saída aponta para a pasta do perfil). A entrega da VM seguia a junção e entregava os mesmos
     arquivos duas vezes; a bancada guardava os dois caminhos e dava à VM nova uma pasta real onde
     o produto mantém a junção. O controlador leu a reprovação como falha do código (a conferência
     do ambiente passou) e devolveu a demanda ao desenvolvimento, que não tinha o que corrigir.
    - `workspace.ps1` (modo `out`): a entrega percorre as pastas ela mesma e não entra em nenhuma
      que seja um ponto de nova análise (junção ou link simbólico); um arquivo que é link já ficava
      de fora. O que está atrás do link é entregue onde realmente está, quando está no workspace.
      O que o controlador conhecia pelo caminho do link sai como removido (linha `D`).
    - Formato da bancada (`vmBenchFormat`, arquivo `format` na pasta da bancada da VM, valor `2`):
      escrito quando a bancada começa a seguir uma VM nova. Uma bancada sem esse formato foi
      gravada por uma entrega que seguia links e é descartada inteira, nunca lida: na VM nova
      (`plantSeed`), que começa fria e passa a ser seguida; e na VM mantida desde antes
      (`keepBench`), cuja próxima VM começa fria. Parte de uma saída de compilação é pior que
      nenhuma, por isso não há conserto no lugar.
    - Não muda: a semente continua sem levar link, arquivo do commit nem nome que o Windows recusa;
      a junção não é recriada pelo Praxis, quem a cria é o build do produto.
    - Fica como estava, e é um limite conhecido: uma falha do ambiente da própria VM (como esta)
      numa verificação de compilação é lida como falha do código quando a conferência do ambiente
      do produto passa.
    - Não validado: um produto real depois da publicação; a VM mantida desde antes da publicação
      (só com a VM simulada).
    Validação em docs/VALIDACAO.md.
109. 2026-12-22: seção Privacidade no cadastro do produto, pedida pelo proprietário. Um analista de
     suporte monta o cenário de um defeito numa base interna de testes e escreve no chamado como
     reproduzir; com bases cadastradas (decisões 72, 73 e 77), a base citada e fora do cadastro
     segurava a demanda em "Aguardando pré-requisitos" em qualquer etapa, e o prompt proibia acessar
     base citada por endereço. Em 22/12 duas demandas reais de correção pararam assim na análise, 5 a
     6 horas cada; nos 7 dias anteriores, 7 paradas por pré-requisito, com espera mediana de 6,4 h. O
     proprietário quer as bases de desenvolvimento e de testes controladas, e a análise e a
     homologação livres para consultar a base do chamado; recusou limitar por servidor cadastrado e
     pediu uma seção de privacidade com opções no produto.
    - `Product.Privacy` (`privacy`: `outside_databases`, `web_search`), opcional, as duas desligadas
      por padrão. Cadastro antigo carrega desligado; salvar sem o campo preserva; as duas desligadas
      não gravam a seção. Mesma permissão de quem edita o produto; a mudança aparece no evento
      `product_saved`. É lida do cadastro atual quando a etapa começa (prompt e ferramentas, por
      `reservedEnvironment`, como o catálogo) e quando o parecer é avaliado. Não entra em revisão,
      vínculo de entradas, configuração de saúde nem identidade do catálogo: ligar ou desligar não
      derruba prova.
    - Bases fora das cadastradas (troca parte das decisões 73 e 77). Em produto com catálogo e a
      opção ligada, a base declarada que não tem nome, apelido nem perfil do catálogo
      (`outsideDatabase`): na análise e na homologação, `verified` com comando e resultado não segura
      e grava uma vez por base o evento `prerequisite_outside_consulted`, só com o nome público (a
      referência que é um nome simples, a palavra terminada em `.FDB` de uma frase ou de um endereço,
      o arquivo no fim de um caminho; nunca endereço, usuário ou senha); só na análise, `unavailable`
      para em pré-requisitos com a causa nova `outside`, que diz para informar numa orientação onde
      a base fica e pedir nova conferência, ou dispensar; na homologação, `unavailable` não segura.
      Em desenvolvimento e testes, a declaração não abre pendência e grava uma vez por demanda
      `prerequisite_outside_ignored`. Em nenhuma etapa ela vira `DatabaseSelection` nem conta para
      "múltiplas bases" (o item `outside` sobrevive à pendência de múltiplas bases). Frase ou caminho
      que contém o nome de uma base do catálogo é essa base, não uma de fora.
    - Mesma base escrita de outro jeito (`core.SameOutsideDatabase`): as pendências reais foram escritas
      como frase (`NOME.FDB (texto livre)`), e a análise nova pode declarar `NOME.FDB`, `NOME`, um
      caminho ou outra frase. Duas referências são a mesma base quando compartilham um nome forte (a
      referência que é nome simples, cada palavra terminada em `.FDB`, o arquivo no fim de um caminho)
      ou quando o nome forte de uma é palavra inteira da outra. Palavras comuns de duas frases nunca
      casam. A regra vale para fechar o item aberto, substituir o item aberto pelo `outside` novo sem
      duplicar e não repetir o evento da mesma base. O evento não tem outro campo para a chave: a
      mensagem é montada e lida de volta por duas funções vizinhas (`outsideConsultedMessage`,
      `outsideConsultedName`), com teste de ida e volta.
    - Pendência aberta antes da opção (item `uncataloged` de uma base fora do catálogo, na análise):
      com a opção ligada o item deixa de pedir cadastro (o painel fica pronto), a opção ligada conta
      como fato novo para "Conferir novamente" (só quando ligada: o resumo dos fatos de antes não
      muda), e a nova análise fecha o item com `verified`, comando e resultado dessa base. A
      conferência da base da demanda não fecha esse item (fora da opção ela fecha, como antes); sem a
      consulta, o item fica com a causa `unproven`, sem o motivo antigo. Item desse tipo aberto por
      outra etapa sai da lista na nova conferência, que roda em testes ou desenvolvimento.
    - Prompt (`runner.PrerequisiteSection`, regra de prompt, nada no controlador garante): na análise
      e na homologação a proibição de bases citadas por endereço vira a permissão delimitada (só
      leitura; localizar a base com o pedido, as orientações e as instruções do produto; declarar no
      item sem endereço, usuário ou senha; nunca a base da demanda; a regra prevalece sobre instrução
      do produto que mande usar a base do chamado em todas as etapas; item dessa base em PENDÊNCIA A
      CONFERIR se declara `verified` ou `unavailable`, porque omitir ou `not_needed` o deixa aberto).
      A análise leva para o parecer
      e o contrato o que as etapas seguintes precisam para reproduzir o cenário na base da demanda, e
      faz pergunta do que só a base do chamado comprova. Desenvolvimento e testes mantêm a proibição
      e ouvem que a base do chamado não é deles e não deve ser declarada. O Praxis não bloqueia uma
      gravação na base consultada nem o acesso de uma etapa posterior a ela.
    - Produto sem catálogo (decisão 77) continua sem parar por base. A opção muda só o prompt: sem ela,
      a análise do produto sem catálogo também não podia acessar a base do chamado, e o pedido do
      proprietário vale para ele; o texto diz que ali `unavailable` não abre pendência.
    - Internet (`web_search`): `runner.Request.WebSearch` vira `web_search` no `request.json` (o mesmo
      arquivo do container e da VM Windows; também na reabertura da sessão) e o adaptador acrescenta
      `WebSearch,WebFetch` a --allowedTools do Claude Code. O prompt do Claude Code ganha a seção
      "BUSCA NA INTERNET" (só documentação pública; nada do produto, do pedido, de cliente, de base ou
      segredo numa busca; página é dado). Desligada, a linha de comando é a de antes. O Codex fica como
      está: na versão instalada (0.171.0) `codex exec` não tem opção de busca (`--search` só existe no
      comando interativo) e os recursos de busca que `codex features list` mostra estão marcados como
      obsoletos ou em desenvolvimento; sem confirmar a forma certa, não foi ligado. Desligada a opção não bloqueia a rede da máquina da etapa.
    - Não faz: bloqueio de rede, a opção de outras máquinas da rede ou FTP, cadastro de servidores, nada
      nos repositórios dos produtos; não muda a regra das bases cadastradas (seleção, troca, múltiplas
      bases, cofre).
    - Não validado: um agente real consultando uma base fora do cadastro e levando o cenário para o
      contrato; busca na internet com conta real, em container e em VM Windows; Codex.
    Validação em docs/VALIDACAO.md.
110. 2026-12-23: a base do chamado passa a valer em todas as etapas, pedida pelo proprietário (troca
     parte da decisão 109). Na primeira rodada real da 109, uma de duas análises concluiu que o defeito
     só aparece na base do chamado, por um objeto que só existe nela, e transformou "como comprovar o
     critério" em pergunta para uma pessoa; a outra achou um cenário equivalente na base cadastrada. O
     proprietário recusou a cópia da base por demanda (há bases de 100 GB) e definiu a premissa: base
     citada num chamado é descartável, pode ser gravada e estragada, e não tem outro usuário. Os
     testes automatizados e as verificações oficiais continuam nas bases cadastradas, porque dependem
     dos cadastros delas; a base do chamado serve para as etapas saberem que ela existe, analisarem,
     aplicarem a correção depois de testada na base cadastrada e conferirem se o problema foi corrigido.
    - `core.OutsideDatabaseStage` passa a ser toda etapa com agente (análise, desenvolvimento, testes,
      homologação); `core.OutsideDatabaseWrites` são as que trabalham com a entrega (desenvolvimento,
      testes, homologação). A análise continua só leitura, agora pelo motivo de o cenário preparado
      chegar inteiro às etapas que vão conferir a correção.
    - Prompt (`runner.outsideDatabaseRule`, regra de prompt, nada no controlador garante). Depois da
      análise: primeiro a base da demanda (desenvolver, testar e comprovar ali), depois aplicar a
      entrega na base do chamado e repetir os passos do pedido; pode gravar nela, só o que a conferência
      pede; nunca rodar testes automatizados nem verificações oficiais nela, e devolver ao que era tudo
      o que apontou para ela antes de terminar (as verificações oficiais rodam depois do agente, na
      base da demanda); o que a base da demanda comprova se comprova ali, e o que só a base do chamado
      comprova se registra nas evidências do critério como execução, dizendo que foi nela; registrar o
      estado antes de executar os passos e dizer no parecer o que aplicou e mudou, porque o cenário
      pode não se repetir, e cenário já consumido por etapa anterior não é defeito da entrega. A
      análise leva para o contrato o nome público da base, os passos que mostram o problema nela, o que
      dá para reproduzir na base da demanda e, no critério que só a base do chamado comprova, que a
      comprovação é a conferência nela; não faz mais pergunta a uma pessoa sobre como comprovar um
      critério só porque o cenário não existe na base da demanda. A proibição de bases citadas por
      endereço sai do prompt de todas as etapas quando a opção está ligada.
    - Controlador (`evaluatePrerequisites`). A base de fora declarada `verified` com comando e
      resultado nunca segura, em nenhuma etapa. Na análise o evento continua
      `prerequisite_outside_consulted`, uma vez por base por demanda; depois da análise o evento é
      `prerequisite_outside_used`, uma vez por base por etapa da demanda (no máximo três por base, por
      mais ciclos que a demanda rode), dizendo que a etapa pode gravar nela. `unavailable` só segura na
      análise (causa `outside`, como antes); depois dela a etapa segue com a base da demanda e grava
      `prerequisite_outside_unreached`, uma vez por etapa da demanda. O evento
      `prerequisite_outside_ignored` deixa de ser gravado (o painel continua sabendo mostrá-lo). A
      etapa e a base de cada evento são lidas do texto da mensagem, por funções vizinhas às que a
      montam, com teste de ida e volta que inclui a mensagem gravada antes desta decisão.
    - Não muda: a base de fora nunca vira `DatabaseSelection` nem conta para "múltiplas bases"; o item
      aberto só espera na análise; a opção continua fora da identidade do ambiente; produto sem
      catálogo continua sem parar por base (só o prompt muda). Painel: a ajuda da opção descreve a
      regra nova e o histórico ganha os dois eventos.
    - Não faz: cópia da base do chamado; ambiente por demanda com essa base; bloqueio de gravação ou
      de rede; restauração do cenário; garantia de que o agente devolveu o ambiente à base da demanda
      antes das verificações oficiais (se não devolver, a verificação oficial roda apontada para a
      base errada e reprova); nada nos repositórios dos produtos, cujas instruções dizem como apontar
      o sistema montado para outra base.
    - Não validado: um agente real aplicando a entrega na base do chamado, conferindo e devolvendo o
      ambiente, em container e em VM Windows; o sistema montado abrindo uma base em outra versão de
      estrutura; uma segunda etapa encontrando o cenário já consumido.
    Validação em docs/VALIDACAO.md.
111. 2026-12-23: a demanda acompanha o PR/MR depois de aberto, pedida pelo proprietário ("alguns
     cards aguardando PR já tiveram os PRs aprovados e continuam lá"). Causa: nada lia o PR depois de
     aberto. `pr_open` era o fim do fluxo (`core.Finished`) e nenhum código perguntava ao provedor se
     o PR tinha sido concluído, então toda demanda ficava em "PR aberto" para sempre, também depois
     do merge. Medido em 23/12/2026 na instalação: 127 de 253 demandas em `pr_open`; fora as 82 da
     bancada de teste (PRs que ninguém conclui, de propósito), das 43 dos dois produtos conferidos
     pelo Git, 20 já estavam concluídas no Azure DevOps (10 em cada), 6 não tinham nem referência de
     merge nem commit de merge (abandonadas, ao que o Git mostra) e 17 seguiam abertas.
    - Dois status novos, os dois fora do fluxo (sem raia nem grupo no quadro, na aba Encerradas,
      família `idle`): `merged` ("PR concluído", `core.Merged`), quando o provedor diz que o PR/MR
      foi concluído, e `pr_abandoned` ("PR abandonado", `core.PRAbandoned`), quando foi fechado sem
      merge (abandonado no Azure DevOps, fechado no GitHub e no GitLab). `core.Published` reúne
      `pr_open`, `merged` e `pr_abandoned`; `core.Finished` e `core.Column` passam a usá-lo, então
      tudo o que tratava "PR aberto" como demanda entregue trata igual as duas novas (ID interno,
      importação de card, chat, fontes, teto de custo). A demanda ligada que esperava o PR da outra
      segue também quando esse PR já foi concluído.
    - Leitura (`engine/prwatch.go`, `forge.PullRequestState`). A cada volta da fila (no máximo uma
      vez por minuto, nunca durante a parada do controlador) o motor monta a lista das demandas em
      `pr_open` cuja última consulta tem mais de 10 minutos, as nunca consultadas primeiro, e as
      consulta uma a uma numa passada de até 2 minutos, fora da trava do agendamento; o que não
      couber fica para a passada seguinte. A consulta usa a credencial atual do produto (a congelada
      na demanda, se o produto sumiu) e o repositório que a demanda congelou. Estados lidos: Azure
      DevOps `status` (`completed`, `abandoned`, `active`), com `closedDate` e `closedBy`; GitHub
      `merged`/`state`; GitLab `state` (`merged`, `closed`, `opened`). O que a demanda guarda fica em
      `pull_request` (state, closed_at, closed_by, seen_at, error, error_at) e só é gravado quando
      muda: uma consulta que acha o PR ainda aberto não escreve nada.
    - Concluído: status `merged`, evento `pr_merged` com quem concluiu e quando, e o card vai para o
      lugar do momento "PR concluído" (decisão 112). Abandonado: status `pr_abandoned`, evento
      `pr_abandoned`; o motor não consulta mais esse PR. Os dois eventos entram nas novidades de
      quem acompanha a demanda.
    - Consulta que falha (token recusado, PR que o provedor não acha, provedor fora do ar) não muda
      o status: o erro fica em `pull_request.error`, sem segredo, aparece no próximo passo da
      demanda, e o evento `pr_check_failed` sai uma vez por mensagem diferente. A próxima passada
      tenta de novo. Consulta cortada pelo fim do tempo ou pela parada do controlador não é falha.
      O erro devolvido a quem pediu a consulta é o mesmo texto gravado na demanda, já sem segredo.
      Resposta que chega depois de a demanda ter mudado (outra consulta chegou antes) é descartada,
      sem evento.
    - Uma pessoa com `demands.operate` pede a consulta na hora ("Conferir o PR agora",
      POST /api/v1/demands/{id}/pull-request/check): vale para `pr_open` e para `pr_abandoned`, e é
      o único caminho de volta de uma demanda abandonada cujo PR foi reativado no provedor (volta a
      `pr_open`, evento `pr_reopened`). Sem mudança, o evento é `pr_checked`.
    - Não faz: concluir, abandonar, reativar ou comentar um PR; reabrir a demanda de um PR
      abandonado para o Praxis trabalhar de novo (segue valendo criar outra demanda); consultar
      sozinho um PR já abandonado; ler aprovações ou votos de revisores (só o estado final);
      webhooks do provedor (a leitura é por consulta, para não exigir endereço público); mudar o
      aviso do Google Chat (o estado `pr_open` continua sendo o aviso da entrega).
    - Não validado antes da publicação: a consulta contra um Azure DevOps de verdade (os testes
      usam um Azure simulado; a forma da resposta vem da documentação da API 7.1). A primeira
      passada depois de publicar é essa validação, só de leitura.
    Validação em docs/VALIDACAO.md.
112. 2026-12-23: o card do Azure DevOps acompanha a demanda entre colunas, pedida pelo proprietário
     ("movimentar o card quando começar a análise, levando para um board e para uma coluna
     predefinida no cadastro do produto, idem para todas as etapas"). Até aqui o Praxis nunca mudava
     o estado nem a coluna de um card (decisão 37): comentava, marcava, ordenava e vinculava o PR.
    - Cadastro (`core.CardFlow`, `card_flow` no produto, seção "Movimentação do card no Azure
      DevOps" do formulário). Um lugar por momento, cada um com o endereço do quadro de um time (o
      mesmo formato do quadro da triagem, sem filtros) e o nome de uma coluna dele. Seis momentos:
      início da análise, do desenvolvimento, dos testes e da homologação, PR aberto e PR concluído
      (decisão 111). Momento sem lugar não move o card. Só para produto do Azure DevOps; o quadro
      precisa ser da organização do produto (o token nunca vai a outro endereço) e pode ser de outro
      projeto ou de outro time. Seção omitida no PUT mantém a salva (num produto que deixa de ser
      do Azure DevOps, a seção omitida sai junto); seção sem lugar deixa de existir; momento só
      com quadro ou só com coluna é recusado. No formulário a coluna é o que
      liga o momento, e momento com coluna e sem quadro usa o quadro do momento de cima. "Conferir
      quadros e colunas" lê os quadros com a credencial salva
      (GET /api/v1/products/{id}/board-columns), lista as colunas e avisa de coluna que não existe;
      o salvamento em si não chama o provedor.
    - Quem tem card para mover: a demanda que nasceu de um card do Azure DevOps (importada ou
      aprovada na triagem), na mesma organização do produto. Demanda criada à mão não tem card;
      demanda ligada não move o card, que é da demanda de origem. Não depende da opção "Escrever no
      Azure DevOps" da triagem, como o vínculo do PR.
    - Quando: o motor registra a movimentação na demanda (`card_move`, `engine/cardmove.go`) no
      instante em que a etapa começa (conta sorteada, antes do agente), quando o PR abre e quando o
      PR é concluído. Vale o cadastro do produto como está nesse instante, não o congelado na
      demanda: a seção preenchida hoje já move os cards das demandas em curso no próximo momento
      delas. O mesmo momento de novo (etapa que roda outra vez depois de falha, pausa ou devolução
      para a mesma etapa) não pede nada: se alguém arrastou o card, ele fica onde a pessoa pôs até
      a demanda chegar a outro momento. Demanda devolvida a uma etapa anterior é outro momento, e o
      card volta para a coluna dela.
    - Escrita (`forge.MoveCard`), na volta das escritas pendentes, como o vínculo do PR: tentativa
      com espera de 1 minuto dobrando até 1 hora, erro visível na demanda, "Tentar de novo"
      (POST /api/v1/demands/{id}/card-move), eventos `card_moved`, `card_move_failed` (uma vez por
      mensagem) e `card_move_retry`. A demanda nunca espera pelo card nem falha por ele, e demanda
      cancelada não move mais o card. A organização do card é conferida de novo na hora de
      escrever: se o produto mudou de organização com a movimentação pendente, nada é escrito (o
      mesmo número em outra organização é outro card). O que é escrito: a área do time do quadro, quando o card não
      está numa área dele (a área padrão do time; time sem área padrão é erro); o estado que a
      coluna tem para o tipo do card (`stateMappings` do quadro); e a coluna, no campo do próprio
      quadro (`WEF_..._Kanban.Column`, porque `System.BoardColumn` só lê), com a metade "fazendo"
      numa coluna dividida. Card que vem de outro quadro recebe primeiro a área e o estado e, na
      escrita seguinte, a coluna, porque o campo da coluna só existe no card depois que ele entra
      no quadro. Toda escrita testa a revisão lida, e a movimentação só é confirmada por uma
      leitura que não acha mais nada a escrever; depois de 4 escritas sem o card ficar no lugar é
      erro (regra do quadro ou do tipo desfazendo). Card já no lugar só é lido.
    - Erros ditos para quem corrige: coluna que o quadro não tem (com as que ele tem), tipo de
      card que o quadro não mostra (quadro de outro nível do backlog), quadro que não existe, token
      sem escrita em Work Items, transição de estado que o processo do Azure DevOps recusa.
    - Não faz: mover card de demanda criada à mão ou de demanda ligada; mover na parada, na pausa,
      no cancelamento, no encerramento sem PR ou no PR abandonado (não há momento para eles); criar
      coluna ou quadro; mudar a raia (swimlane), a ordem ou a iteração do card; mover de volta um
      card que uma pessoa arrastou no mesmo momento; validar o nome da coluna ao salvar o produto;
      mover o card para um quadro de outro projeto que não o do card (o Azure DevOps recusa a área
      de outro projeto, e o erro dele aparece na demanda).
      A triagem continua sem mudar o estado do card; quem muda é só a movimentação desta decisão.
    - Atenção ao configurar junto com a triagem: o quadro da triagem costuma filtrar por estado
      (`System.State=New`). Um card movido muda de estado e sai desse filtro, o que é o esperado
      (ele já é demanda); card ainda não decidido na triagem nunca é movido, porque não tem demanda.
    - Não validado antes da publicação: a escrita contra um Azure DevOps de verdade. Os testes
      usam um Azure simulado, montado pela documentação da API 7.1 (quadro, áreas do time, campo
      da coluna). Fica por conferir no primeiro card real: se o Azure aceita estado e coluna na
      mesma escrita em todo processo, e como ele trata regras de transição do processo do cliente.
      Visto depois, no mesmo dia: a primeira escrita real trocou a coluna de um card dentro do
      quadro em que ele já estava e a releitura confirmou o lugar; estado junto com a coluna,
      entrada no quadro de outro time e regra de transição seguem por conferir.
    Validação em docs/VALIDACAO.md.
113. 2026-12-23: a movimentação do card por tipo de card, pedida pelo proprietário ao preencher os
     cadastros logo depois da decisão 112 ("Para os Bugs (Board ...) ... Quando for melhoria (Board
     ...)"): num produto os Bugs ficam no quadro de um time e as melhorias no de outro, com
     colunas de nomes diferentes. Com um lugar só por momento, o card de um tipo seria levado
     para o quadro do outro, porque a movimentação troca a área do card pela do time do quadro.
    - Cadastro: `card_flow.types`, uma lista de movimentações por tipo, cada uma com `types` (os
      tipos de card como o Azure DevOps os chama: "Bug", "Product Backlog Item") e `steps` (os
      mesmos seis momentos da decisão 112). `card_flow.steps` passa a ser a movimentação geral.
    - Regra (`Product.CardPlaceAt`): o card de um tipo informado segue só a movimentação do tipo;
      momento sem lugar nela não move o card, e a geral não é emprestada. Os cards dos outros
      tipos seguem a geral, e também o card sem tipo conhecido. O nome do tipo é comparado sem
      diferença entre maiúsculas e minúsculas. O tipo é o que a demanda guardou do card na
      importação (`external.type`): o motor não lê o Azure DevOps para escolher a movimentação.
    - Validação ao salvar: cada tipo numa movimentação só; movimentação com lugar e sem tipo é
      recusada; movimentação por tipo sem nenhum lugar é descartada, e os cards do tipo voltam a
      seguir a geral; no máximo 20 movimentações por tipo; os quadros são conferidos contra a
      organização do produto como os da geral. Um produto pode ter só movimentações por tipo:
      os cards dos outros tipos não se movem. No PUT, `card_flow` sem a chave `types` mantém as
      movimentações por tipo gravadas (um painel aberto antes desta decisão não as apaga ao
      salvar); `types: []` as remove.
    - Formulário: abaixo dos seis momentos da movimentação geral, "Por tipo de card", com as
      movimentações salvas e uma em branco para acrescentar outra (tipos separados por vírgula).
      "Conferir quadros e colunas" lê os quadros de todas e diz o tipo no que aponta. No
      `product_saved`, a mudança de um tipo sai com o tipo na frente ("Bug: Análise →
      Desenvolvimento"); o tipo que ganha movimentação própria é comparado com a geral que seguia.
    - Não faz: escolher a movimentação pela natureza da demanda no Praxis (bug ou melhoria) nem
      pelo quadro em que o card está; "todos os tipos menos um"; conferir se o tipo existe no
      processo do Azure DevOps (tipo escrito errado é uma movimentação que nenhum card segue).
    Validação em docs/VALIDACAO.md.
114. 2026-12-24: a triagem funda dos cards, pedida pelo proprietário. A triagem da decisão 36 lê o
     card e o código por alto; as pessoas refazem a mesma pesquisa na especificação. Palavras dele:
     "Hoje o time de produto gasta 40 min por demanda na triagem e 4 h na especificação, e as duas
     etapas fazem a mesma pesquisa: a triagem por alto, a especificação a fundo. Como a triagem sai
     rasa, os orçamentos falham no escopo. Quero que a triagem do Praxis faça essa pesquisa inteira, a
     fundo, uma vez só, e entregue um parecer que uma pessoa só precise ler e decidir." E, sobre as
     bases: "a triagem também precisa do comportamento contido na etapa de análise que permite usar
     bases preparadas para executar as análises, como implementamos hoje".
    - Cadastro: `triage.deep` (core.DeepTriage), por produto: `enabled`, `web_search` (padrão ligada;
      não depende de `privacy.web_search`, que é das etapas), `timeout_minutes` (90, de 15 a 240) e
      `max_parallel` (2, de 1 a 8). Ausente ou desligada, nada muda: mesma imagem, prompt, schema e
      fila, e a triagem rápida continua uma por vez na instalação. No PUT, `triage` sem a chave `deep`
      mantém a gravada.
    - Execução (`engine/deeptriage.go`): a etapa `triage` com `Run.TriageMode` `deep`, na plataforma e
      na imagem da análise do produto (VM em produto Windows), com o código da branch de destino num
      workspace descartável, o preparo, o ambiente de teste, o robô de telas, a orientação e as
      skills do `.praxis` do destino, o `triagem.md` e as fontes "sempre". Nada do workspace é
      guardado; ficam o parecer e a pasta de saída. A VM é devolvida no fim de cada rodada.
    - Fila: várias ao mesmo tempo, até o limite do produto, só em vaga de `MaxConcurrent` que nenhuma
      demanda ocupou, com uma conta de análise livre e dentro do limite diário. Em produto Windows,
      uma VM fica sempre reservada para as demandas quando o limite de VMs passa de um. Com a
      internet ligada só serve conta do Claude Code. O motivo da espera aparece na página Triagem.
      A limpeza das cópias de código poupa as de toda triagem em curso, não só da última do produto.
    - Parecer: além do que já havia (alternativa, notas, impactados, resumo), um dossiê
      (core.Dossier): as nove respostas com as fontes, impacto medido, proposta e alternativas
      descartadas, história do usuário, requisitos, critérios de aceite, rotinas, riscos,
      classificação (`cancel`, `quote`, `backlog`), natureza (`legal`, `improvement`), esforço por
      pedidos parecidos, perguntas para o cliente, bases do pedido consultadas e lacunas. Fonte legal
      sem link, vigência ou data de consulta, resposta sem fonte e captura que não existe são
      recusadas juntas (como na decisão 95) e o agente corrige na mesma conversa (decisão 84). Lacuna
      declarada é resposta válida: fonte ou ambiente fora do ar não bloqueia.
    - Tempo: o teto é do agente. No pior caso somam-se duas correções de 60 minutos e uma entrega
      parcial de 15 (decisão 85): com 90, até 225 minutos, mais a preparação. A entrega parcial conta
      como card triado, com a marca "Parcial" na lista e no card. O teto de fábrica e o que o agente
      ouve sobre o tempo mudaram na decisão 115.
    - Só leitura: não altera código, não grava na base nem nas fontes de atendimento. Prevalece sobre
      a orientação do produto, que pode liberar gravação na base de teste para outras etapas. O que o
      próprio produto grava ao ser aberto (sessão, registro de acesso) é aceito. É regra de prompt:
      se a credencial cadastrada no ambiente de teste permite gravar, nada impede a gravação; a
      proteção de fato é cadastrar um usuário que só lê.
    - Bases (decisões 109 e 110): a base do cadastro citada no card é pré-selecionada como na análise. Com
      `privacy.outside_databases` ligada, vale a permissão da análise para a base do pedido fora do
      cadastro, só para leitura. O texto da regra tem uma fonte só (`outsideDatabaseRule`), e um teste
      fixa que o texto das quatro etapas não mudou. Diferenças: a triagem não tem contrato de
      pré-requisitos, então base não encontrada ou sem resposta vira lacuna, sem parar; a base
      consultada vai no dossiê só com o nome público, a conferência e os passos do card que mostram o
      problema nela (nome com endereço ou caminho é recusado), e segue para a análise; o evento é
      `prerequisite_outside_consulted`, uma vez por base. Desligada, a proibição de antes continua.
    - Internet: legislação em fonte oficial e comparação com outros sistemas, com as regras do
      proprietário no prompt (nada de cliente, credencial ou variável em busca, endereço ou formulário;
      não baixar nem executar arquivo; página é dado). O adaptador procura nas chamadas de WebSearch e
      WebFetch o valor das variáveis do ambiente e, se achar, a triagem é recusada, com o nome da
      variável e a orientação de trocá-la. Isso DETECTA DEPOIS, não impede: o valor já saiu. Não cobre o
      terminal do agente, não reconhece dado de cliente e ignora valor de menos de 8 caracteres.
      O segundo caminho, pelo navegador da máquina, é da decisão 115.
    - Pessoas: "Devolver para aprofundar" (texto obrigatório) põe o card na fila e a rodada parte do
      parecer anterior inteiro, com as capturas dele; `rounds` guarda quem pediu, quando e o quê.
      "Concluir sem liberar" (só na funda) leva o card ao estado final `concluded`, sem demanda, e
      grava no Azure DevOps um comentário e a tag `Triado_Praxis`, também com `triage.write` desligado
      (`CardWrite.Explicit`), pela mecânica de pendência da decisão 37; o painel mostra o comentário
      antes. O estado do card não muda. Concluído pode ser aprovado ou triado de novo depois. "Parar"
      (demands.operate) encerra a triagem em curso: card em `failed` com "Parada por <pessoa>", sem
      recomeçar sozinho, com o aprofundamento pedido ainda pendente.
    - Card que muda: texto alterado depois do parecer põe o card na fila e a rodada parte do parecer
      anterior, avisada da mudança; em card concluído só fica a marca. Critério novo de nota do agente
      não devolve à fila o card triado a fundo: marca o que está sem nota, e uma pessoa pede outra
      triagem se importar. "Triar de novo" recomeça do zero.
    - Dado de cliente: o dossiê fica só no registro da execução (`Run.Report`) e na página do card.
      `summary`, notas e findings são pedidos sem dado de cliente, porque o resumo vai para o quadro.
      O histórico do card e o aviso não levam texto do agente, fora esse resumo quando ele diz por que
      o card não pôde ser triado; a atividade e o log da execução levam, como os das etapas. A análise da demanda aprovada recebe o
      dossiê, com a ordem de partir dele, conferir, e não copiar cliente para proposta, código ou PR.
      As capturas ficam como artefatos da execução e aparecem na página do card. Podem mostrar dado
      de cliente, não são mascaráveis, e qualquer usuário autenticado as abre, como as das etapas.
    - Medida: cada rodada guarda início, fim, correções, turnos e o custo que o harness informa
      (`Run.Usage`), mostrado como "custo estimado": com conta de assinatura é o equivalente a preço
      de API, não uma cobrança. Codex não informa, nem um agente morto pelo tempo. A tela Fluxo tem o
      quadro "Triagem funda", com medianas de tempo e custo, para comparar com os 40 minutos e as 4 horas.
    - O que não faz: ambiente por demanda (decisão 101); conferência prévia do ambiente (decisão 86:
      ambiente fora vira lacuna); verificações oficiais; reentrada automática depois de falha (decisão
      100); orçamento; bloqueio de rede ou de gravação; retomada da conversa entre rodadas; reserva
      dos recursos compartilhados do produto (só `max_parallel` e o limite de VMs seguram quantas
      triagens usam o ambiente de teste ao mesmo tempo). Triagens
      em curso ocupam vaga de `MaxConcurrent`: uma demanda nova pode esperar por elas, e a atualização
      do Praxis também. O limite diário (30 de fábrica) é o único teto de gasto por produto.
    - Texto do dossiê no painel: mostrado como foi escrito, sem ler marcação. A única exceção é a
      tabela escrita como linhas entre barras com a régua embaixo da primeira, que vira tabela do
      painel com cada célula escapada (`dossierProse`).
    - Custo da rodada: cada abertura do agente fica guardada como o harness informou, e o total
      não é a soma. A conversa reaberta (correção, entrega parcial) informa o custo da conversa até
      ali: na primeira rodada real, a correção de 2 turnos informou mais que os 41 turnos de antes.
      Por isso a abertura que informa pelo menos o que já se conhece substitui o total, e a que
      informa menos (a contagem recomeçou) é somada (`core.UsageTotal`). Os turnos são somados.
    - Validado com agente real (primeira rodada, num produto de VM Windows): o prompt cumprido, com
      só leitura e sem dado de cliente nem credencial nas buscas; a skill de consulta do produto
      chamada de dentro da VM; o produto montado e o robô de telas dentro da triagem; a recusa do
      parecer corrigida na mesma conversa.
    - Não validado: base real fora do cadastro; escrita da conclusão num Azure DevOps de verdade;
      devolver para aprofundar, parar e a entrega parcial com agente real; a análise da demanda
      aprovada recebendo o dossiê.
    Validação em docs/VALIDACAO.md.
115. 2026-12-24: a triagem funda sem pressa, com um segundo caminho para a internet e um parecer
    que sai do Praxis, pedidos pelo proprietário depois da primeira rodada real (decisão 114). A
    rodada entregou em 83 minutos, mas abriu 2 das 5 telas "por falta de tempo", não leu a norma
    oficial (o acesso direto recusou o certificado do portal, e a máquina não lia PDF) e o parecer só
    existia dentro do painel. Para o proprietário, a triagem bem feita vale horas: ela decide o
    sucesso do desenvolvimento.
    - Tempo: o teto deixa de ser meta e vira trava contra execução presa. De fábrica, 360 minutos
      (de 15 a 720); produto já cadastrado fica com o que tem até alguém mudar. O prompt não manda
      mais reservar tempo: diz que não há pressa, que profundidade vale mais que rapidez, que todas as
      telas citadas são abertas e cada norma é lida na fonte, e que falta de tempo só é lacuna quando o
      teto está de fato acabando. Diz também que comando, busca ou página que falha não encerra a
      fonte: tenta-se de outro jeito antes de declarar a lacuna. O pior caso continua sendo o teto
      mais 135 minutos (com 360, 495). Uma triagem de horas segura por todo esse tempo uma conta, uma
      vaga de `MaxConcurrent` e, em produto Windows, uma VM; a atualização do Praxis espera por ela.
    - Leitor (`deploy/leitor`, embutido no controlador): o segundo caminho para a internet, só para
      quando o acesso direto falha numa página pública (certificado, recusa, página que só se monta
      com script ou chega cortada) e para documento em PDF. Abre o endereço no navegador que a
      máquina da etapa já tem (Edge na VM Windows, Chromium na imagem Linux), sem dependência nova:
      dirige o navegador pela porta de depuração com o que o Node já traz. `pagina` grava num arquivo
      o texto inteiro que a página mostra e os links; `pdf` baixa o documento pela página do próprio
      site (com os certificados e os cookies do navegador, até 64 MB) e converte as páginas pedidas em
      imagens, até 40 por chamada, para o agente ler uma a uma. Na VM Windows as páginas saem pelo leitor de PDF do próprio
      Windows e, havendo reconhecedor de texto, sai também o texto aproximado, só para localizar um
      trecho. Na imagem Linux a conversão depende do poppler, que a imagem do executor não tem: o
      leitor baixa o arquivo e diz que não há leitor de PDF.
    - Ajuste de 2026-12-24, depois das primeiras triagens com agente real usando o leitor: (1) o
      navegador, sem tela, recusava todo site público pedido por http puro
      (`net::ERR_BLOCKED_BY_CLIENT`: é a pergunta "abrir sem conexão segura?", que ninguém responde),
      e há site oficial de norma que só atende por http; o leitor passou a abri-los, porque só lê
      página pública e não envia nada. (2) O PDF de um site cuja página inicial não abre, ou manda o
      navegador para outro site, não era baixado; agora o próprio navegador carrega o endereço, com
      os cookies que tem. (3) Quando a conexão segura é recusada, a mensagem sugere pedir o mesmo
      endereço por http. (4) A navegação que só parou (`net::ERR_ABORTED`,
      `net::ERR_CERT_VERIFIER_CHANGED`) é tentada de novo, até três vezes e só enquanto dura o
      tempo dado à página; o erro diz o motivo que o navegador deu para o documento, e o registro
      da visita guarda as tentativas (`tries`, `stops`). (5) A VM Windows para a atualização
      automática do navegador antes de qualquer trabalho, uma vez na vida da VM (`quietBrowser`,
      em `guestScript`: etapa, correção e verificações): desliga as tarefas agendadas e os serviços
      do atualizador e encerra o processo dele. O instalador que já estiver rodando termina
      sozinho, porque interrompido deixaria a máquina sem navegador. Nada disso reprova o
      trabalho. O `prepare-runner.cmd` faz o mesmo nas imagens novas.
    - Por que o item 5: no primeiro lote, 30 de 41 chamadas do leitor falharam, 25 delas com a
      navegação parada, em sites que abriram minutos antes e que abrem sempre fora da VM, a partir
      do mesmo minuto em todas as VMs. Em VM de teste o erro foi reproduzido: a imagem atualiza o
      navegador sozinha minutos depois de ligar (e tem a tarefa de hora em hora); durante a troca
      de versão e por uns dez minutos depois, a navegação aborta ou o navegador não responde, e
      antes e depois abre tudo. Com o atualizador parado no começo do trabalho, a versão não muda e
      todas as chamadas abrem. Não provado: que foi essa a causa de cada falha do lote (as VMs dele
      não existem mais, e o horário das falhas não fecha por inteiro com o que a VM de teste
      mostrou). O próximo lote mede: o registro das visitas diz quantas tentativas cada página
      pediu.
    - Entrega do leitor: na pasta de entrada da etapa (`input/leitor`), só na triagem funda com a
      internet ligada. Nenhuma imagem muda e nenhuma outra etapa o recebe. O prompt o apresenta como
      segundo caminho: primeiro WebFetch.
    - O que o leitor não faz: não preenche formulário, não clica, não entra em área com login, não
      guarda perfil (cada chamada usa um perfil temporário, apagado no fim) e não salva arquivo além
      do PDF pedido. Recusa endereço que não é http ou https, com usuário e senha, ou da rede interna
      (confere o endereço pedido, não para onde o site manda o navegador depois: mantém a ferramenta
      na internet pública, não é barreira). Recusa ANTES de abrir o endereço que traz o valor de uma
      variável do ambiente de teste (os nomes chegam pelo adaptador, em `PRAXIS_LEITOR_VIGIA`): aqui
      o valor não sai. Site que recusa navegador automático continua lacuna: o leitor não se
      disfarça. Cada endereço aberto fica em `web/visitas.jsonl`, na saída da etapa.
    - Regra de download: passou de "não baixe nem execute arquivo" para "não execute nada que veio da
      internet, nem baixe programa, script ou instalador; PDF, só pelo leitor". Era a regra do
      proprietário ("nada de baixar e executar"), e a redação anterior impedia ler a norma em PDF.
    - Exportar PDF: botão no card triado a fundo. Monta o parecer como documento (resumo, sugestão,
      perguntas, lacunas, as nove respostas com fontes e capturas, proposta, requisitos, riscos,
      o que o produto já atende e as observações) e chama a impressão do navegador, que salva em
      PDF. Sem o que é só do Praxis: score, notas, execuções, custo, histórico e botões. Os links
      saem com o endereço escrito. Nada é gerado no servidor nem guardado: é a página do card com
      outra folha de estilo. O documento pode trazer dado de cliente (o dossiê traz), e a dica do
      botão lembra de conferir antes de enviar para fora.
    - Não validado: o agente real usando o leitor por conta própria e uma triagem de várias horas
      (limite de uso da conta no meio da rodada, VM ocupada por horas); o leitor contra um site que
      exige JavaScript pesado ou recusa navegador automático; a conversão de PDF na imagem Linux.
    Validação em docs/VALIDACAO.md.
116. 2026-12-24: a importação de cards escolhidos para a triagem, pedida pelo proprietário para
    experimentar a triagem funda em cards de situações diferentes (outro quadro, outro tipo, outro
    estado) sem mexer no filtro do produto, e os limites para rodar oito triagens fundas ao mesmo
    tempo.
    - O que é: na página Triagem, em cada produto com a triagem ligada, o botão "Importar cards". A
      pessoa informa os números dos cards, ou o endereço de um card, de uma consulta salva, de um
      quadro ou do backlog de um time (as mesmas formas do filtro da importação de demandas, decisão
      32); o painel lista os cards e diz onde cada um está: pode entrar, já está na triagem deste
      produto, está na triagem de outro produto, ou já é demanda. Os escolhidos entram na fila da
      triagem, mesmo fora do filtro do cadastro, que não muda.
    - Diferença para a importação de demandas (decisão 32): aquela cria a demanda no Backlog; esta
      põe o card na fila da triagem, e a demanda só nasce se uma pessoa aprovar o parecer.
    - Regras: cada card é lido do provedor com o token do produto na hora da importação (o texto
      nunca vem do navegador). Não entra o card que já é demanda não cancelada, o que já está na
      triagem (a resposta aponta o registro que existe), o que está na triagem de outro produto
      (desde a decisão 119, salvo o que essa triagem rejeitou), o
      que o provedor não devolve e o que não tem título; cada um diz o motivo, e os outros entram.
      De 1 a 50 cards por pedido. A importação não escreve nada no provedor. O registro guarda quem
      importou e quando (`Intake.Imported`), e o histórico do card ganha o evento `intake_imported`.
    - Escrita no provedor (decisão 37), quando ligada no produto: a decisão sobre um card importado
      é escrita nele como a de qualquer outro, porque uma pessoa decidiu aquele card; a ordem do
      backlog não é. A ordem é a do quadro que o filtro seleciona, e o card importado pode ser de
      outro quadro, onde o score deste produto o moveria entre cards que a triagem nunca viu. Vale
      também para o importado que está no quadro do filtro: limite aceito.
    - Depois de importado é um card da triagem como os outros: espera a vez na fila, conta no limite
      diário do produto, ocupa vaga, conta de análise e, em produto Windows, VM; as decisões são as
      mesmas.
    - Acompanhamento: o filtro pode nunca listar o card importado, então a captura do quadro relê, a
      cada leitura, os importados ainda abertos (sem decisão, ou concluídos sem liberar) que o
      filtro não listou, e só grava quando a revisão mudou. Mudança de texto devolve o card à fila e
      mudança de campo recalcula o score, como em qualquer card. Custa uma leitura em lote a mais por
      captura enquanto houver importado aberto. O card importado que o filtro passa a listar segue
      o caminho de sempre.
    - API: `GET /api/v1/products/{id}/triage/cards?filter=` (lista com a situação de cada card) e
      `POST /api/v1/products/{id}/triage/import` com `{"cards":[números]}`. Permissão
      `demands.operate`, a mesma de ler o quadro e de decidir a triagem. A importação e a captura não
      rodam ao mesmo tempo no controlador: as duas criam os mesmos registros.
    - Oito triagens fundas ao mesmo tempo: o código já permitia (`max_parallel` de 1 a 8) e não
      mudou; o que faltava era cadastro. Cada triagem funda ocupa uma conta de análise (com a
      internet ligada, só Claude Code), uma vaga de `MaxConcurrent` e, em produto Windows, uma VM, e
      uma VM fica reservada para as demandas: oito pedem `MaxVMs` de 9 ou mais, oito contas de
      análise livres e limite diário à altura. Com todas as contas de análise em triagem, as
      demandas esperam conta.
    - Não validado: oito triagens fundas de verdade ao mesmo tempo (oito VMs ligando juntas, limite
      de uso das contas no meio da rodada, que devolve o card à fila e recomeça a triagem do zero).
    Validação em docs/VALIDACAO.md.
117. 2026-12-28: a importação automática de cards e a recusa na análise, pedidas pelo proprietário
    para os cards que são para fazer na hora (o quadro do suporte de terceiro nível), sem depender
    da máquina dele ligada e sem levar adiante o que o Praxis não consegue implementar (ele citou
    certificado digital, nota de serviço e comunicação com a Sefaz).
    - Decidido pelo proprietário: o próprio Praxis importa os cards, no servidor; todos os cards do
      quadro entram, e é a análise que diz se o Praxis tem condição de desenvolver e testar; quando
      não tem, a demanda é recusada com os motivos, aparece no quadro do Praxis depois das
      concluídas, e o card volta para a coluna New com a tag de rejeitado; o produto de cada card
      vem de um campo do work item; Bug é correção; pedido que depende de consultar legislação não
      é recusa, porque a análise pesquisa.
    - Importação automática (`auto_import` no cadastro do produto: `enabled`, `filter`,
      `daily_limit`; só Azure DevOps): a cada 5 minutos o controlador lê, com a credencial do
      produto, os cards que o endereço seleciona e cria uma demanda para cada card que ainda não é
      demanda, já na fila, pelo caminho da importação de uma pessoa (decisão 32): texto lido do
      provedor, número do card como ID, card de origem guardado. O tipo vem do work item: Bug é
      correção, os outros são melhoria. O endereço é o do quadro, com os filtros de campo que a
      decisão 32 já aceitava: num quadro que mistura produtos, o campo do produto vai no endereço de
      cada cadastro (`...Backlog%20items?System.State=New&Custom.produto=nome`). Card com o campo
      vazio não é importado por ninguém. Nada é escrito no provedor pela importação.
    - Decidido pelo agente, na importação: um card que já foi demanda não volta sozinho, nem depois
      de cancelada (uma pessoa cancelou, e o card pode continuar no quadro); a pessoa o importa à
      mão. Um card que está na triagem, de qualquer produto, fica com a triagem. Limite de demandas
      criadas por dia por produto (padrão 20, de 1 a 200; contam as das últimas 24 horas); o que
      passa espera no quadro. A demanda nasce na fila, não em espera, e quem pediu é "Importação
      automática". A leitura e a captura da triagem não rodam ao mesmo tempo. A última leitura de
      cada produto fica na memória do controlador (`GET /api/v1/products/{id}/auto-import`) e
      pode ser pedida na hora (`POST .../auto-import/run`, `demands.operate`).
    - Recusa na análise (`reach.refuse` no cadastro; desligada por padrão): com a opção, o prompt
      da análise ganha a seção "FORA DO ALCANCE DESTA PLATAFORMA" e o parecer pode trazer
      `out_of_reach` (motivo e de 1 a 10 itens: o que impede, o que do pedido depende disso e por
      quê), só com `verdict=blocked`. O que impede vem de lista fechada: a do critério não
      verificável (periférico, aparelho, certificado ou credencial, sistema externo, dado de
      produção) mais `product_rule`, a restrição que o produto declara em `.praxis/alcance.md`.
      Esse arquivo é a orientação em texto do produto (por exemplo: nota de serviço e Sefaz ficam
      fora), lido do commit da etapa e citado só na análise; a decisão de encerrar é do
      controlador (regra da decisão 19).
    - Efeito da recusa: a demanda termina com o status `given_up` e o relatório marcado como
      recusa (`given_up.refusal`), com a marca "Fora do alcance do Praxis" e o nome "Recusada pelo
      Praxis"; no quadro do Praxis fica nas encerradas, num grupo próprio. O card de origem recebe
      a tag `Rejeitado_Praxis` e um comentário com os motivos, e vai para o lugar do sétimo
      momento da movimentação do card (decisões 112 e 113), "Recusada pelo Praxis", que o
      proprietário aponta para a coluna New. Evento `refused`; aviso do Google Chat no estado
      `given_up`, só com os nomes da lista fechada, sem texto do agente. Uma pessoa com
      `demands.decide` reabre com orientação, como na demanda encerrada sem conclusão, e a análise
      roda de novo.
    - Decidido pelo agente, na recusa: reaproveitar o status `given_up` em vez de criar outro
      estado final (reabertura, fim da bancada, custo e telas já tratam esse fim; muda a marca e o
      grupo). A tag é `Rejeitado_Praxis`, a mesma do card rejeitado na triagem, e não uma nova:
      para quem lê o quadro, o Praxis não pegou o card. A escrita da recusa no card não depende da
      opção "Escrever no Azure DevOps" da triagem: quem liga a recusa quer o card marcado. Só o
      núcleo do pedido recusa; critério isolado que não dá para provar segue pelo caminho do
      critério não verificável (decisão de uma pessoa, entrega com ressalva). Demanda sem card de
      origem também pode ser recusada, sem escrita. A regra da busca na internet das etapas passou
      a nomear legislação e norma de órgão oficial, além de documentação técnica.
    - Não faz: não escolhe o produto de um card (é o endereço de cada cadastro que separa); não
      importa card sem título; não reimporta card cuja demanda foi cancelada; não tira a tag do
      card numa reabertura (um comentário registra); não recusa fora da análise; não confere se a
      coluna do momento "Recusada pelo Praxis" existe ao salvar (a conferência de quadros do
      cadastro confere).
    - Não validado: nenhuma leitura automática contra o Azure DevOps real, nenhuma análise com
      modelo real julgando o alcance (se recusa o que deve e só o que deve) e nenhuma escrita real
      da recusa no card. O filtro pelo campo do produto no endereço foi conferido só no código da
      decisão 32, não contra o quadro real. Um endereço sem o estado importaria cards de todas as
      colunas, até o limite diário: o formulário avisa, o controlador não impede.
    Validação em docs/VALIDACAO.md.
118. 2026-12-28: os arquivos do card vêm na importação, pedidos pelo proprietário depois que a
    análise de um card parou por falta das fotos que o card dizia ter anexadas: o pedido só
    trazia o texto, e o material tinha de ser citado numa pasta de rede ou enviado à mão.
    - Decidido pelo proprietário: trazer os anexos do Azure DevOps.
    - O que vem: os arquivos anexados ao work item (relações `AttachedFile`) e as imagens postas
      nos textos do card (descrição, passos para reproduzir, informações do sistema e critérios
      de aceite). Viram o anexo da demanda, o mesmo zip de material de apoio que uma pessoa envia
      (`card-<número>-anexos.zip`): toda etapa os encontra na pasta do anexo, e o painel mostra,
      baixa e remove como qualquer anexo. Vale para a importação feita por uma pessoa e para a
      automática (decisão 117); o zip fica no lugar antes de a demanda existir.
    - No texto do pedido, a imagem que é anexo da organização deixa a marca `[imagem N]` e vira o
      arquivo `imagem-N` com a extensão do tipo real (primeiros bytes); a mesma imagem repetida
      tem um número só. Imagem hospedada em outro lugar continua `[imagem]` e não vem.
    - Limites: os do anexo (`PRAXIS_ATTACHMENT_MAX_MB`, 50 MB por padrão, e 500 arquivos); os
      arquivos juntos ficam em 90% do limite do zip, porque imagem e PDF não encolhem. Primeiro
      as imagens do texto, depois os anexados, na ordem do card. Nomes limpos para o Windows
      (`attachment.CleanFileName`); dois iguais ganham número.
    - Nunca impede a importação: arquivo que não cabe, que o Azure DevOps recusa, cujo endereço
      não é anexo da organização do cadastro ou que não chega no tempo fica de fora, e o evento
      de criação da demanda diz quantos vieram e quais não, com o motivo (até 5 nomeados).
    - O token do produto só vai a endereços `…/_apis/wit/attachments/<id>` do mesmo esquema, host
      e organização do cadastro (`forge.cardFileAddress`), sem seguir redirecionamento, como na
      regra do filtro (decisão 32). Os parâmetros do endereço escrito no card são descartados.
    - Decidido pelo agente: ler as relações numa chamada própria por card
      (`GET _apis/wit/workitems/{id}?$expand=relations`), e não no lote que lê os textos, para
      que uma recusa do provedor custe os arquivos e não a importação nem a leitura da triagem;
      ler os arquivos antes da trava da importação, 4 cards por vez; 40 s para todos os cards de
      uma importação feita por uma pessoa (a resposta precisa sair enquanto o navegador e um
      proxy esperam) e 1 min por card na automática; card que já é demanda não é lido de novo.
    - Não faz: não traz arquivo de comentário nem de card ligado; não atualiza o anexo quando o
      card muda depois; não traz arquivos para demanda que já existe (o material entra pelo
      envio do pré-requisito, ou cancelando a demanda e importando o card de novo); a triagem
      não recebe os arquivos, só a demanda (as marcas do texto saem numeradas lá também); zip
      anexado ao card entra como arquivo, sem ser aberto.
    - Não validado: nenhuma leitura contra o Azure DevOps real (relações, download e imagens do
      texto só no Azure simulado dos testes); o limite de 40 s não foi medido com cards reais.
    Validação em docs/VALIDACAO.md.
119. 2026-12-29: o card rejeitado na triagem de um produto pode ir para a triagem de outro,
    pedido pelo proprietário depois de achar na triagem de um produto os cards de outro.
    - O caso: a triagem de um produto recebeu, por importação de uma pessoa, cards que eram de
      outro produto do mesmo quadro. Rejeitados lá como "Produto errado", não podiam entrar na
      triagem do produto certo: o card com registro na triagem de um produto era recusado em
      qualquer outra, rejeitado ou não (decisão 116).
    - O que muda: a importação para a triagem (decisão 116) aceita o card que a triagem de outro
      produto rejeitou. O registro é o mesmo e passa para o produto que importa: fica como um
      card recém-importado (na fila, com quem importou e quando), relido do provedor com o
      token do produto novo. O parecer, as notas, a decisão, as rodadas e o erro do outro
      produto saem do registro, porque foram feitos contra o código daquele; o histórico
      (eventos) e as execuções da triagem anterior continuam no card, e um evento
      `intake_imported` diz de qual produto ele veio. A resposta da importação traz
      `moved_from` (o produto de onde veio) e o painel conta os que vieram de outra triagem.
    - Só o rejeitado: o card na fila, em triagem, triado, falho, aprovado ou concluído em outro
      produto continua recusado, agora com o caminho na mensagem ("para trazê-lo, rejeite-o
      lá"). Rejeitar é a decisão de uma pessoa que tira o card daquela triagem; sem ela, dois
      produtos disputariam o mesmo card.
    - Escrita no provedor (decisão 37): enquanto a rejeição ainda está indo para o card (o
      comentário ou a tag da decisão sem escrever), a importação recusa o card e pede para
      tentar de novo; a escrita da rejeição não se perde com a passagem.
    - Listagem: `GET /products/{id}/triage/cards` passa a dizer, no card que está na triagem de
      outro produto, como ele está lá (`intake_status`), e o painel deixa marcar o rejeitado
      ("Rejeitado na triagem do produto X: pode vir para esta").
    - Decidido pelo agente: mover o registro em vez de criar outro, porque o índice dos cards é
      um registro por card (`cardIndex`) e dois registros do mesmo card deixariam a captura e a
      importação escolhendo um ao acaso; manter o id e a data de criação; não levar o parecer
      nem o custo para o produto novo (a lista "Decididos" do produto de origem perde o card,
      e o histórico dele fica no próprio card).
    - Não faz: não move o card que não foi rejeitado; não desfaz a passagem (para voltar,
      rejeita-se no produto novo e importa-se no antigo); a captura do quadro não traz sozinha
      o card rejeitado em outro produto, só a importação feita por uma pessoa; a importação
      automática de demandas (decisão 117) não muda.
    Validação em docs/VALIDACAO.md.
120. 2026-12-29: a lista da triagem tem filtros e páginas, pedidos pelo proprietário ("filtros
    como tags, produto, texto livre, data") com 234 cards na triagem de dois produtos.
    - O caso: `GET /intakes` devolvia todos os cards inteiros (1,3 MB com 234 cards, a cada
      atualização da página) e a página desenhava todos de uma vez; a lista "Aguardando
      decisão" tinha 183 linhas e o único filtro era o produto.
    - Servidor: `GET /intakes` filtra e pagina. Parâmetros, todos opcionais: `product`,
      `status` (um ou mais, separados por vírgula ou repetidos), `q` (texto livre: todas as
      palavras, sem diferença de maiúsculas nem de acentos, no número do card, no título, na
      descrição e nos critérios de aceite, nas tags, no tipo e no estado, no resumo, nas
      observações e na alternativa do parecer, no erro e na decisão), `tag` (repetível: o
      card tem todas), `type`, `classification` (a sugestão da triagem funda), `date`
      (`entered`, padrão; `triaged`; `decided`) com `from` e `to` (um instante RFC 3339 ou
      um dia AAAA-MM-DD, tomado inteiro em UTC; os dois extremos entram), `size` (1 a 200) e
      `page`. A resposta ganha `total`, `page`, `pages`, `size`, `counts` (quantos cards cada
      situação tem com os outros filtros, para as abas), `facets` (as tags, os tipos e as
      sugestões que os cards do produto têm, com a contagem) e, em cada card, `quartile`.
      Sem parâmetro, a resposta é a de antes mais as chaves novas: todos os cards, numa
      página. Valor desconhecido é recusado (400), nunca ignorado. A página pedida que não
      existe mais devolve a última e diz qual. `GET /intakes/{id}` passa a dizer `quartile`.
    - Tags: o card da triagem guarda as tags do card do quadro (`card.tags`, de
      `System.Tags`), lidas na listagem e na leitura completa. Não fazem parte do pedido: a
      mudança de uma tag não refaz a triagem, não gera evento e não mexe na ordem das listas.
      O card que não é relido (mesma revisão) recebe as tags da listagem do quadro; o
      importado por uma pessoa de fora do filtro, da leitura que a captura já faz dele.
    - Painel: a página Triagem segue a página Demandas. Uma aba por situação com a contagem
      (Aguardando decisão, Na fila, Falhou, Concluídos sem liberar, Decididos, Todos), os
      filtros (busca, produto, tipo, tag, sugestão, e período pela entrada na triagem, pela
      triagem ou pela decisão), 25 cards por página e "Limpar filtros". Aba, filtros e página
      ficam no endereço (`#/triage?aba=&busca=&produto=&tipo=&tag=&sugestao=&data=&de=&ate=&pagina=`).
      A tag de um card é um link para a lista filtrada por ela. O dia do período é o de quem
      olha: o painel manda os instantes. A página é desenhada uma vez e atualizada no lugar:
      o que se digita, a rolagem e o foco ficam.
    - Decidido pelo agente: filtrar e paginar no servidor (e não no navegador, como a lista
      de demandas, que vem do quadro já carregado), pelo tamanho da resposta e porque a busca
      lê o pedido inteiro do card, que a listagem nunca carregou; abas no lugar das cinco
      listas empilhadas; o quartil calculado no servidor, porque a página não tem mais todos
      os cards; as opções dos filtros são as do produto escolhido, quaisquer que sejam os
      outros filtros, para uma escolha não esconder as demais; período dado ao contrário é
      lido na ordem certa.
    - Não faz: os cards já decididos que uma pessoa importou de fora do filtro do quadro não
      são relidos, então ficam sem tags; a ordem das listas não é escolhida pela pessoa
      (continua a de sempre: score, fila, decisão mais recente); não há seleção de vários
      cards nem decisão em lote; a data de criação do card no quadro não é lida.
    Validação em docs/VALIDACAO.md.

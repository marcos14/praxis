# Praxis 3: plano para ficar funcional, fluido, autônomo e confiável

Plano do pivot pedido pelo proprietário em 19/12/2026, na branch `praxis_v3`. A `praxis_v2`
fica como estava, para preservar o que existia.

Este documento tem três partes: o plano como foi aprovado, o que já foi feito e o que ainda
espera a revisão do proprietário. As decisões técnicas de cada fase entram no `AGENTS.md`
quando a fase é implementada (a fase 1 são as decisões 83 a 86; a fase 0, as 87 e 88; a parte
2a da fase 2, as 89 e 90; a 2b, a 91; as partes 3a, 3b e 3c da fase 3, a 92, a 93 e a 94; as partes 4a1 e 4a2 da fase 4, a 95 e a 96).

## Situação

| Fase | O que entrega | Tamanho | Situação em 20/12/2026 |
|---|---|---|---|
| 0 | Base de comparação | pequena | Implementada (decisões 87 e 88): medição nas demandas em vez do replay |
| 1 | Parar de perder rodadas | pequena | Implementada (decisões 83 a 86) e em uso na instalação desde 20/12 |
| 2 | Bancada e sessão persistentes | média | Implementada (decisões 89, 90 e 91) |
| 3 | Livro de evidências e novos papéis das etapas | grande | Desenho aprovado em três partes. 3a publicada e medida com agentes reais (decisão 92): 5 PRs em 5 demandas de teste, contra 4 em 5 antes, com metade do tempo de agente; 3b publicada e medida (decisão 93): as verificações rodaram depois do desenvolvimento nas 5 demandas de teste e o fim dos testes reaproveitou o resultado sempre que o testador não mudou arquivos; 3c publicada e medida (decisão 94): o desenvolvimento registra uma prova por critério e a homologação cita em média 9 provas por entrada em vez de refazer |
| 4 | Análise como contrato e autonomia | grande | Desenho aprovado em partes (4a1, 4a2, 4b, depois 4c e 4d). 4a1 publicada e medida (decisão 95): num cenário com agentes reais em que o defeito chega pelo destino depois da análise, as três etapas declararam o problema e a demanda foi publicada sem uma pessoa, com a ressalva no PR; 4a2 publicada e medida (decisão 96): num cenário com agentes reais em que o destino recebe um teste que falha, a verificação foi comparada com o destino em segundos e a demanda foi publicada sem uma pessoa, com conferência humana no PR; 4b publicada (decisões 97 e 98): o lote de sempre passou sem regressão, mas o teto e a arbitragem não apareceram com agentes reais e seguem validados só por teste com container; 4c publicada e medida (decisão 99): com agentes reais, um card com dúvidas parou uma vez só na análise, com cinco perguntas, e chegou ao PR sem outra parada, sem custo a mais nos cards simples; 4d publicada e medida (decisão 100): com agentes reais, o harness morto no meio da etapa e a imagem ausente voltaram sozinhos e as demandas chegaram ao PR sem uma pessoa; a entrega parcial fora da classe do tempo esgotado foi corrigida depois do cenário. Fase 4 completa |
| 5 | Ambiente isolado | média | Parte 5a publicada e medida (decisão 101): um container de serviço por demanda, criado de uma referência, em rede própria; lote de 5 PRs em 5 no ciclo 1, isolamento e reinício do controlador conferidos. Parte 5b publicada e medida (decisão 102): reiniciar e restaurar pelo controlador (escada de reparo antes do agente) e por uma pessoa, parada forçada dita, restaurar antes das verificações como opção; três defeitos plantados consertados sozinhos, 5 PRs em 5 no ciclo 1; a medição achou dois defeitos (a conferência refeita pelo controlador e a página da demanda), corrigidos e conferidos de novo. Faltam 5c (ferramenta do agente) e 5d (VM Windows), paradas por decisão do dono em 21/12/2026 para rodar demandas reais; no mesmo dia entraram a decisão 103 (o painel não relê todas as execuções), a 104 (ordem dos cards nas colunas do quadro), a 105 (a verificação interrompida pela parada não vira resultado) a 106 (as mesmas falhas no mesmo código não devolvem a demanda outra vez: as demandas reais davam voltas no desenvolvimento), a 107 (a mesma falha não vira falha nova pelo ruído da mensagem) e a 108 (a entrega de uma VM Windows não entra em link de pasta: a bancada quebrava a compilação na troca de VM); em 22/12/2026, a pedido do dono, a decisão 109 (seção Privacidade do produto: a análise e a homologação podem consultar a base do chamado fora do cadastro, só leitura, e as etapas do Claude Code podem receber as ferramentas de busca na internet; as duas opções desligadas por padrão; publicada em 23/12/2026 às 00:15 UTC, sem etapa rodando; decisão 110 (a base do chamado em todas as etapas: a análise lê, e desenvolvimento, testes e homologação conferem nela a correção, com gravação), pedida pelo dono em 23/12/2026 e publicada no mesmo dia às 12:21 UTC, sem etapa rodando; decisões 111 (a demanda acompanha o PR depois de aberto: sai de "PR aberto" quando ele é concluído ou abandonado no provedor) e 112 (o card do Azure DevOps vai para o quadro e a coluna que o cadastro do produto dá a cada momento da demanda), pedidas pelo dono em 23/12/2026 e publicadas no mesmo dia às 13:52 UTC (26 demandas saíram de "PR aberto" na primeira passada); decisão 113 (movimentação do card por tipo de card), pedida pelo dono em 23/12/2026 e publicada no mesmo dia às 15:14 UTC, com os dois produtos reais cadastrados; primeira escrita real num card às 23:18 UTC, na abertura de um PR) |
| 6 | Limpeza | média | Espera revisão |

## O que os números de produção diziam em 19/12/2026

- 123 demandas, 1.004 execuções, 517 horas de agente; 30 PRs abertos; 312 horas em demandas
  canceladas.
- Desde 14/12: 33 demandas tiveram execução e nenhuma chegou a PR. Nenhuma das 49 rodadas de
  teste aprovou.
- Rodadas que terminam com resultado funcional caíram: testes de 62% para 22%,
  desenvolvimento de 38% para 19%.
- Três causas: o controlador recusa a rodada inteira por forma do parecer; cada etapa recomeça
  do zero; o ambiente quebrado só é descoberto pelo agente depois de horas.

## Como o Praxis passa a funcionar

- **Bancada por demanda.** Uma VM ou container com volume próprio, da análise ao PR:
  workspace, sistema compilado, cache e a sessão de cada papel (sem a credencial).
- **Sessão por papel, retomada a cada volta.** Dev faz análise e desenvolvimento na mesma
  sessão; QA tem a sua, separada; o card continua andando entre as colunas.
- **Prova por critério, uma vez por commit.** Um livro de evidências liga critério, prova,
  commit e arquivos. Só se retesta o que o diff novo afeta.
- **Cada etapa testa uma coisa diferente.** Dev prova os critérios e deixa os testes
  automatizados. QA não repete o provado: confere o diff contra o pedido e ataca o que ficou
  descoberto. Homologação lê diff, evidências e riscos; só executa se faltar prova.
- **Verificações oficiais uma vez por commit**, rodadas pelo controlador e usadas por todas as
  etapas.
- **Controlador ajuda, não reprova forma.** Valida o parecer com a sessão viva e devolve o
  erro para correção; preenche o que já sabe (o critério pelo ID). Recusa nunca encerra a
  rodada.
- **Perguntas só na análise.** A análise entrega um contrato: critérios verificáveis, base e
  dados de teste, todas as perguntas de uma vez e o que o agente pode decidir sozinho.
- **Análise prova que dá para testar.** Abre o sistema, acha o dado e faz a fumaça antes de o
  desenvolvimento começar.
- **Depois da análise, o agente se vira.** Pode reiniciar ou restaurar a base da demanda,
  recompilar, trocar dado de teste por equivalente e separar defeito anterior em outro card.
- **Parada humana vira exceção curta:** mudar o escopo, falta de acesso ou teto de custo. O
  resto é decidido, registrado e mostrado no PR.
- **Ambiente é do Praxis.** Conferência pelo controlador antes de cada etapa, base isolada por
  demanda e recuperação automática.

## O que não muda

- Dev e QA independentes: quem escreveu o código não aprova o próprio trabalho.
- Só o controlador faz commit, push e PR. Merge é humano.
- Segredo fora do prompt.

## Fase 1, feita: parar de perder rodadas

| Decisão | O que mudou | Perda que ataca |
|---|---|---|
| 83 | O controlador guarda o critério registrado de um achado conhecido em vez de recusar o parecer que o reescreveu | Rodada inteira recusada por uma palavra trocada |
| 84 | Parecer recusado por forma volta para a mesma sessão do agente corrigir, com a máquina ainda viva (até 2 correções de 60 minutos, máquina e agente) | Trabalho feito e jogado fora no fechamento |
| 85 | Quando o tempo do agente acaba, a sessão é reaberta e o agente entrega um parecer do que já comprovou | Horas de trabalho sem nenhum resultado |
| 86 | O produto cadastra um comando curto de conferência do ambiente de teste. Se falhar, nenhum agente começa: a demanda espera e confere de novo sozinha depois de 2, 5, 10, 20 e 30 minutos, e só então chama uma pessoa | Agente gastando horas num ambiente quebrado |

No card 2106, essas perdas foram 6 das 10 rodadas de testes medidas em 19/12: 12 das 15
horas.

O quinto item previsto, limite de tempo por comando no banco, foi ensaiado e não resolve: o
limite do servidor não interrompeu a recursão sem fim do gatilho que travava a base. O que
resolve é corrigir o gatilho, o que é do ambiente do produto e não do Praxis.

O que foi verificado e o que não foi está em `docs/VALIDACAO.md`. Em resumo: suíte completa,
containers de verdade com agentes falsos e a retomada de sessão com o Claude Code real
passaram; nada foi verificado ainda numa VM Windows real nem com um agente real entregando
parecer parcial dentro do Praxis. A primeira etapa de um produto Windows depois da
publicação é a verificação que falta.

## Fase 0, feita: a régua das fases

O plano original repetia de 6 a 8 cards reais na branch nova para comparar. Com a
`praxis_v3` em uso direto na instalação de teste desde 20/12, a comparação passou a ser
medida nas próprias demandas, sem replay (que custaria dezenas de horas de agente).

| Decisão | O que mudou |
|---|---|
| 87 | Em container, o adaptador que roda é sempre o do controlador, montado a cada trabalho. Antes, imagens de produto construídas antes da fase 1 continuavam com o adaptador antigo e as decisões 84 a 86 não valiam para elas |
| 88 | O controlador calcula as métricas do plano por período e produto: rodadas com resultado funcional e as perdidas por causa, horas, demandas com PR, horas por PR, tempo até o PR, paradas esperando pessoa e passagens por etapa. Tela "Fluxo" com dois períodos lado a lado, e as passagens no card e na demanda |

Para comparar uma fase, abra "Fluxo" com o período antes da publicação em A e o período
depois em B, no produto de teste.

## O que falta revisar

Cada fase abaixo troca uma regra que hoje vale. É isso que precisa do aceite do
proprietário; o resto é implementação.

### Fase 2: bancada e sessão persistentes

- **Entrega:** volume por demanda fora da VM (workspace, sistema compilado, cache e sessão de
  cada papel, sem a credencial); a mesma conta de agente por papel dentro da demanda; cada
  volta retoma a sessão em vez de começar outra; teto de tamanho, depois do qual a sessão
  recomeça com notas de passagem.
- **Regra que muda:** hoje cada rodada sorteia a conta e começa sessão nova de propósito.
- **Ganho esperado:** a volta de uma etapa deixa de custar a recompilação e a releitura de
  tudo. No card 2106 a VM foi trocada três vezes num dia e cada troca recompilou o sistema.
- **Risco:** sessão longa perde precisão; por isso o teto. Conta do papel sem cota: a sessão
  recomeça em outra conta, com as notas.
- **Parte 2a, implementada (decisões 89 e 90):** três papéis por demanda (`dev` com análise e
  desenvolvimento, `qa`, `review`), cada um com a sua conversa guardada no controlador e a sua
  conta; cada volta retoma a conversa com um prompt de volta que diz só o que mudou; teto de 8
  entradas ou 64 MiB, depois do qual a conversa recomeça com notas de passagem; espera de até
  15 minutos pela conta do papel; em container, o workspace (o que o Git ignora) e o cache de
  cada papel passam de uma entrada à seguinte; tudo apagado quando a demanda termina, depois de
  7 dias sem uso ou pelo botão "Recomeçar sessões e bancada"; teto de 20 GB por demanda; a tela
  Fluxo compara as rodadas que retomaram, as novas e as de antes da fase. Interruptor em
  Recursos volta ao comportamento anterior.
- **Parte 2b, implementada (decisão 91):** a bancada da VM Windows sobrevive à troca de VM. O
  controlador guarda em `benches/<demanda>/vm`, a cada trabalho, o que o Git ignora do que a VM
  já entregava (linhas `C` e `D` da lista devolvida) e as datas dos versionados
  (`stamps.json`); a primeira VM nova da demanda recebe essa semente depois do workspace, sem
  arquivo do commit, link ou nome que o Windows recusa, e o snapshot dá aos versionados as
  datas da VM anterior. Semente ou gravação que falham não custam a etapa. A rodada registra
  `vm_restored` e a tela Fluxo compara por motivo da bancada. Limite conhecido: só o
  workspace; a montagem do sistema de teste e pastas de compilação fora dele são refeitas.

### Fase 3: livro de evidências e novos papéis das etapas

- **Entrega:** registro que liga critério, prova, commit e arquivos; uma prova vale enquanto
  o diff novo não tocar o que ela cobre; verificações oficiais rodam uma vez por commit;
  homologação decide por leitura do diff, das evidências e dos riscos, e só executa o que
  não tiver prova.
- **Regras que mudam:** hoje o parecer só aceita evidência produzida na própria rodada, e o
  reteste parcial está registrado como não implementado de propósito. Hoje testes e
  homologação reexecutam tudo.
- **Ganho esperado:** acabar com o "testa tudo três vezes".
- **Risco:** prova reaproveitada pode esconder regressão; a suíte oficial continua rodando a
  cada commit e a prova cai quando o arquivo coberto muda.
- **Regra trazida da fase 4 (o que bloqueia):** um achado de testes ou de homologação só
  devolve a demanda quando viola um critério de aceite ou é regressão causada pelo diff; o
  resto vira observação, registrada e mostrada no PR. Motivo: no produto de teste, um card de
  uma linha acumulou 13 achados em 5 ciclos, nenhum violando critério nem sendo regressão.
- **Partes, na ordem do maior ganho com o menor risco, publicadas e medidas uma a uma, cada
  uma com o seu interruptor em Recursos:**
  - **3a, publicada e medida (decisão 92):** critérios com identificador (`CA`, `CP`, `PE`) em todas
    as etapas e no painel; a regra do que devolve a demanda, conferida pelo controlador
    (critério violado pelo identificador, regressão demonstrada na base e no uso conhecido do
    produto, ou risco de segurança numa linha acrescentada pelo diff, sempre com reprodução na
    entrada); o resto vira observação, mostrada no painel e no PR, e as regressões fora do uso
    conhecido ficam num grupo próprio; o desenvolvimento recebe só o que devolve a demanda, com
    o critério ao lado; os testes passam a receber o diff; a tela Fluxo compara as entradas
    julgadas com as de antes. Interruptor `convergence`. No lote com agentes reais, as paradas
    que sobraram foram a do problema anterior à demanda (três entradas esperaram uma pessoa) e a
    demanda que volta várias vezes pelo mesmo critério: as duas são da fase 4.
  - **3b, publicada e medida (decisão 93):** as verificações oficiais rodam uma vez por commit
    candidato, logo depois do desenvolvimento e na mesma execução: uma falha do código volta ao
    desenvolvimento com o nome, os casos, o fim da saída e os arquivos de evidência, sem iniciar
    testador; testes e homologação recebem o resultado (seção "VERIFICAÇÕES OFICIAIS DO COMMIT" e
    `input/verificacoes.json`) e não o repetem; no fim dos testes as verificações rodam de novo
    só se o testador mudou arquivos, senão o resultado do commit é copiado como reuso. Uma
    reprovação só vale como resultado do commit com a conferência do ambiente do produto aprovada
    depois dela. A tela Fluxo compara as rodadas executadas e reaproveitadas por gatilho com as de
    antes. Interruptor `commit_checks`.
  - **3c, publicada e medida (decisão 94):** o livro de evidências, registro do controlador por
    demanda: por critério, a prova (teste automatizado ou execução), quem a produziu, o commit e
    se ainda vale. A prova cai quando o diff desde ela toca código do produto ou o próprio teste
    dela, quando a demanda vai para outro commit da branch de destino, quando o ambiente de teste
    muda ou quando o critério muda. Testes e homologação recebem o livro e citam a prova válida
    em vez de refazer; a aprovação precisa de uma prova por critério (do livro, da verificação
    oficial do commit ou da própria entrada), conferida pelo controlador; um achado que devolve a
    demanda contesta a prova do critério. O PR traz a tabela por critério e a tela Fluxo compara
    provas criadas, citadas e caídas por entrada com as entradas de antes. Interruptor
    `evidence_book`.

### Fase 4: análise como contrato e autonomia

- **Entrega:** a análise faz todas as perguntas de uma vez e entrega o contrato (critérios
  verificáveis, base e dados de teste, o que o agente pode decidir sozinho); ela mesma prova
  que dá para testar antes de liberar o desenvolvimento; depois disso o coordenador decide
  dentro do contrato; toda decisão tomada sem pessoa aparece no PR.
- **Regra que muda:** hoje qualquer etapa pode parar e perguntar. Passam a parar só mudança
  de escopo, falta de acesso e teto de custo.
- **Exemplo:** um defeito anterior à demanda (telas que não abrem no ambiente de teste, sem
  relação com a entrega) hoje para o card e espera uma pessoa. Passaria a ser separado em
  outro card pelo próprio Praxis, com a demanda seguindo e o fato escrito no PR.
- **Risco:** mais liberdade ao agente. A conferência do proprietário passa a ser no PR.
- **Partes, publicadas e medidas uma a uma, cada uma com o seu interruptor em Recursos, ligado
  por padrão e valendo em qualquer nível de confiança do produto:**
  - **4a1, publicada e medida (decisão 95):** o problema anterior à demanda achado no desenvolvimento,
    nos testes ou na homologação, sem verificação oficial ou caso nomeado, não para a demanda: o
    agente declara os critérios que ele impede de provar e o arquivo que o reproduz sem a
    demanda; o controlador confere; com a reprodução conferida, abre o card de acompanhamento (em
    espera no Backlog, que nenhum agente assume até uma pessoa liberar) ou cita o aberto; o
    critério impedido fica com ressalva e o PR vai em rascunho; nada provado é falta de acesso.
    Toda decisão sem pessoa vai para o painel e para "Decisões tomadas sem uma pessoa" no PR;
    toda parada ganha uma causa (escopo, acesso, custo, falha do Praxis, outra), medida na tela
    Fluxo. O problema que nomeia uma verificação oficial segue parando, como na decisão 35.
    Junto, o ajuste da forma do parecer: a observação pede só identificador e título, e as recusas
    independentes voltam juntas numa correção. Interruptor `preexisting_separate`.
  - **4a2, publicada e medida (decisão 96):** a verificação oficial que falha é comparada pelo
    controlador com o commit de destino, sem a demanda, rodando só as que falharam (o resultado
    serve 24 horas a outras demandas do produto no mesmo destino). O caso que falha lá com a mesma
    assinatura não devolve nem para a demanda: vira problema separado, com card de acompanhamento
    e linha no PR; o que passa lá é defeito da demanda, como antes. A verificação sem casos que
    falha inteira dos dois lados segue com ressalva (PR em rascunho). O item que a etapa declara
    sobre uma verificação vira observação. Mesmo interruptor.
  - **4b, publicada (decisões 97 e 98):** o limite de ciclos do produto deixa de parar; a
    demanda segue até o teto de custo (12 ciclos ou 24 horas de execução, por produto), para com
    a causa custo e mostra uma linha por ciclo, e só uma pessoa amplia ou encerra (o coordenador
    nunca, em nenhum nível). A terceira devolução pelo mesmo critério, e o impasse, vão a um
    árbitro: uma conta de coordenação de outro harness (ou outra conta do mesmo), conversa nova,
    só leitura, 10 minutos, uma vez por achado; derrubado, o achado vira observação e decisão sem
    pessoa no PR; mantido, o desenvolvimento recebe o que falta. Sem conta livre, não há
    arbitragem e a demanda segue contando ciclos. Interruptores `cost_ceiling` e `arbitration`.
  - **4c, publicada e medida (decisão 99):** a análise entrega um contrato: a proposta, a mudança de
    regra, o problema anterior que impede provar um critério, o critério que a plataforma não
    verifica e as perguntas dela, cada uma com opções, efeito e a resposta recomendada marcada,
    numa parada só, respondida de uma vez (`POST /demands/{id}/contract`, com "manter as
    recomendadas"); cada resposta grava quem e se manteve a recomendada, e sem resposta a demanda
    espera. O controlador recusa uma vez a pergunta sem recomendada, sem efeito ou já respondida
    no pedido; o que sobra vai marcado. Depois dela, o critério não verificável descoberto tarde
    vira ressalva, a regra aceita não para a homologação, e o desenvolvimento registra premissas
    (no PR; a que muda a entrega para por escopo). A análise que prova que dá para testar foi
    cortada no reescopo. Interruptor `analysis_contract`.
  - **4d, publicada e medida (decisão 100):** a falha do Praxis com classe conhecida (harness
    interrompido, container ou VM que não iniciou, VM travada, verificação interrompida) volta
    sozinha para a fila até 3 vezes por etapa e ciclo, depois de 2, 10 e 30 minutos, sem vaga nem
    VM; o tempo esgotado volta uma vez, na hora, continuando de onde parou, e o segundo é custo.
    Esgotadas, a demanda para como "Falha do Praxis", para quem administra, com "Tentar de novo
    agora"; ambiente e container são conferidos sozinhos (30 e 15 min) e a demanda volta quando a
    causa passa. Erro sem classe para como antes e é contado. O limite de integrações diz o
    conflito e é custo. Interruptor `auto_retry`. Validada só por testes, com containers de
    verdade; falta o lote com agentes reais.

### Fase 5: ambiente isolado

- **Entrega:** base de teste por demanda, restaurada de uma cópia de referência; o agente
  pode reiniciar ou restaurar a sua base; recuperação automática quando a conferência do
  ambiente (decisão 86) falha.
- **Regra que muda:** hoje as demandas dividem a mesma base, com fila por capacidade.
- **Custo:** mais disco e o tempo de cópia. Já aceito pelo proprietário em 19/12.
- **Desenho aprovado em 21/12, em quatro partes:** um container de serviço por demanda,
  criado de uma referência do produto, numa rede interna só da demanda (o ensaio mediu 14 s
  para copiar 3,6 GB, 1,5 a 3 s até o banco aceitar conexão e 11 s para restaurar).
  - **5a, publicada e medida com agentes reais (decisão 101):** cadastro `demand_environment` do produto
    (imagem, comando, porta, montagens `copy`/`shared` da referência, prontidão, variáveis do
    serviço no cofre, variáveis das etapas com `{host}` e `{porta}`); ambiente criado desde a
    análise, uma cópia de cada vez, mantido entre etapas e ciclos, parado quando a demanda sai
    da fila e removido 72 h depois do fim ou 3 dias parado; teto de disco de 120 GB com espera
    sem agente; o reinício do controlador mantém os ambientes; referência ausente ou incompleta
    para como falha do Praxis, para quem administra; a rodada na base roda num ambiente
    temporário. Interruptor `demand_environments`. No produto de teste: 5 PRs em 5 no ciclo 1,
    criação em 2,9 s, etapas seguintes em 0,2 s; isolamento de rede e reinício do controlador
    conferidos (`docs/VALIDACAO.md`).
  - **5b, publicada e medida (decisão 102):** reiniciar (parada no prazo `stop_seconds` do
    cadastro, dizendo quando foi forçada) e restaurar da referência no mesmo endereço, pelo
    controlador, como escada de reparo antes do agente quando o serviço não fica pronto ou a
    conferência do ambiente falha (reiniciar, restaurar, depois as esperas da decisão 86 e a falha
    do Praxis; uma vez por etapa e ciclo; decisão tomada sem uma pessoa), e por uma pessoa em
    Recursos e na página da demanda; restaurar antes das verificações oficiais como opção do
    produto (`restore_before_checks`); referência nova aplicada só por uma restauração; medida no
    Fluxo. Medida com agentes reais e corrigida no mesmo dia (docs/VALIDACAO.md).
  - **5c:** a ferramenta do agente para reiniciar e restaurar o seu ambiente e a seção inteira
    do prompt.
  - **5d:** VM Windows ligada à rede da demanda.

### Fase 6: limpeza

- **Entrega:** remover as regras que param a demanda sem ganho medido; aumentar o limite de
  ciclos (cada volta fica barata depois das fases 2 e 3); reescrever o `AGENTS.md` para o
  desenho novo.
- **Como decidir o que sai:** pelos números de cada regra (quantas vezes parou e quantas
  dessas paradas evitaram um defeito).

### Ordem proposta

Fase 2, depois 3, depois 4. A fase 5 pode vir antes da 4 se o ambiente continuar sendo a
maior causa de parada. A fase 6 fecha.

## Decisões já tomadas pelo proprietário

- 19/12: aceita base de teste por demanda.
- 19/12: QA pode gravar testes automatizados no repositório do produto.
- 19/12: começar pela fase 1 enquanto o resto é revisado.
- 19/12: a instalação atual é de teste; pode ser resetada, preservando o cadastro de
  produtos e de agentes.
- 20/12: pôr a `praxis_v3` em uso na instalação atual.

## Como saber se deu certo

- Metas: 80% das rodadas com resultado funcional; o card 2106 da análise ao PR sem
  intervenção depois da análise; horas por PR em queda; no fim, 80% das demandas com PR.
- Cada fase é medida contra a anterior nas demandas que rodarem, na tela "Fluxo" (decisão
  88). Fase que piorar os números volta.

## Riscos aceitos e como são segurados

- Reaproveitar prova pode deixar passar regressão: a suíte oficial roda a cada commit.
- Sessão longa perde precisão: teto de tamanho e recomeço com notas.
- Mais liberdade ao agente: toda decisão dele aparece no PR para conferência.

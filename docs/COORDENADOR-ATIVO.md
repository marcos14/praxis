# Coordenador ativo: plano de mudanças

Proposta de 2026-12-12, a validar com o dono do projeto. Nada aqui está implementado nem
registrado no AGENTS.md. Complementa o docs/COORDENADOR.md (decisões 41 a 53) e muda três
pontos dele, listados na seção 2.

Revisada no mesmo dia com três ajustes do dono (nível de confiança por produto, escada
configurável com rota de harness e modelo, eventos no lugar da ronda) e com os dados de
produção lidos pela API, só em consulta (seção 1.3).

## 1. Onde estamos e o que foi pedido

### 1.1 O que a produção mostrou em 12/12

| Achado | Efeito |
|---|---|
| O coordenador roda em conta de agente; as três contas pausaram juntas e a leitura do reset pegou a janela errada | 9 paradas sem análise; a primeira ação autônoma possível foi perdida |
| 0 ações autônomas; 11 decisões, todas de pessoa, todas seguindo a recomendação | Ele diagnostica, mas quem destrava é a pessoa |
| 5 dos 11 cards destravados pararam de novo, pelo mesmo motivo ou por um vizinho | A ação repete o caminho que já falhou (um card está no ciclo 15) |
| 17 das 26 análises apontam a mesma causa (verificação de 1637 a 1740 s com limite de 1200 s) | A causa é do cadastro e o coordenador não tem como propor a mudança |
| 6 cards em que a resposta certa é "falta uma pessoa" ou "a plataforma não alcança" | Esperam há até 289 h, sem saída prevista |
| 8 reinícios do controlador, 19 execuções refeitas do zero | 13 etapas concluídas no dia, contra 49 e 50 nos dias anteriores |

### 1.2 Requisitos

1. O coordenador opera o Praxis: tem as ferramentas para analisar o que bloqueia e toma as
   decisões que fazem o card andar.
2. Ele sabe encerrar. Duas saídas novas:
   - **Entrega com ressalva**: o que falta depende de periférico ou acesso que a plataforma não
     oferece. O PR abre, e a demanda e o card do Azure DevOps levam a marca "Finalizado, precisa
     de conferência e testes humanos".
   - **Desistência**: tentou mais de três vezes e o resultado é o mesmo. Encerra dizendo por quê.
3. Na segunda vez que o mesmo bloqueio aparece pelo mesmo motivo, o coordenador orienta um
   caminho diferente, para a terceira não acontecer.
4. Ativo o tempo todo: não depende de conta de agente livre.
5. Modelo da OpenRouter definido no `.env`; análise de código continua indo para um harness.
6. Confiança por produto: um produto pode dar acesso total ao coordenador, limitado só por
   tetos de custo (ciclos e outros).
7. A escada tem tamanho configurável e pode trocar harness e modelo entre as tentativas.
8. O gatilho é o evento; a ronda, se existir, só complementa.

### 1.3 O que os dados de produção mostram

Lidos pela API em 12/12, 16:45: 109 demandas desde 24/11, 850 execuções, 5.196 eventos. Os logs
do controlador não foram lidos (a API não os expõe).

**Resultado.** 30 demandas com PR, 48 canceladas, 7 concluídas sem PR por uma pessoa, 24
abertas. Das abertas, 23 estão paradas e 1 em execução.

**Paradas e espera.**

| Medida | Valor |
|---|---|
| Paradas | 415 (3,8 por demanda); 331 sem contar as que são só de pessoa |
| Espera por uma pessoa | 2.904 h no total; mediana 1,1 h; um quarto passa de 10,8 h |
| Espera por classe (mediana) | entrega não comprovada 12,2 h; regra de negócio 22 h; preexistente 3,7 h |
| Paradas que eram a 3ª ou mais da mesma classe na demanda | 100 de 331 (30%), com 861 h de espera |
| O mesmo, pela impressão da causa (seção 3.3, já implementada e reproduzida sobre as 415 paradas) | 54 causas; das 297 paradas em que o coordenador pode agir, 93 (31%) eram a 2ª ou mais da mesma causa na demanda e 48 (16%) a 3ª ou mais |
| Espera por conta livre para a etapa | 231 vezes; mediana 17 min; 261 h no total |

**A ação escolhida decide se a parada volta.** Vezes em que a parada seguinte foi da mesma
classe:

| Parada e ação | Voltou igual |
|---|---|
| Tempo da etapa esgotado, retomar | 33 de 45 (73%) |
| Entrega não comprovada, retomar | 16 de 24 (67%) |
| Entrega não comprovada, orientar | 3 de 10 (30%) |
| Preexistente, decidir | 25 de 78 (32%) |
| Limite de ciclos, mais ciclos | 6 de 34 (18%) |
| Tempo da etapa esgotado, aplicar os limites do cadastro | 1 de 9 (11%) |

**Causas.** Das 331 paradas, 191 (58%) são de ambiente, cadastro ou conta: preexistente 89,
tempo da etapa 56, conta 34, conflito com o destino 12. No produto WEB, a verificação de
integração na base compartilhada reprova em 63 de 85 execuções (74%) e a de navegação em 50 de
83 (60%).

**Harness.**

| Medida | Claude | Codex |
|---|---|---|
| Homologação que aprova | 57 de 66 | 0 de 27 |
| Testes que aprovam | 140 de 215 | 5 de 54 |
| Desenvolvimento que entrega | 110 de 263 | 31 de 108 |

As 30 demandas com PR tiveram a última homologação feita por Claude. Nenhuma conta de etapa
tem modelo definido: todas usam o padrão do harness, e a rota de todos os produtos é sorteio.
No retrabalho, o desenvolvimento voltou para o mesmo harness em 77% das vezes e para a mesma
conta em 46%.

**Ciclos.** 17 demandas passaram do ciclo 3. Nenhum PR saiu depois do ciclo 6; as que foram
além (ciclos 9 e 15) continuam paradas.

**Coordenador.** Das 42 coordenações recentes, 16 ficaram sem análise, 14 delas por falta de
conta: todas as paradas depois das 12:56. As 11 decisões de pessoas seguiram a recomendação.
A lista de problemas da plataforma tem 26 itens com uma ocorrência cada; pelo menos 17
descrevem a mesma causa com palavras diferentes.

**Contas.** O erro de limite de uso traz duas janelas: a de 5 horas, recusada, e a de 7 dias,
permitida (49% usada). A pausa das três contas de coordenação termina no reset da janela de 7
dias, o que confirma o defeito da leitura (seção 4). Em 11/12, 26 paradas vieram de uma conta
Codex com a credencial invalidada e 8 de limite de uso; são anteriores à fase 0 (decisão 44),
que hoje tira a conta do sorteio e devolve a etapa à fila.

**A demanda de exemplo (b314574d).** Correção de um documento fiscal que sai todo preto na
impressora do cliente. O código compilou e as três verificações passaram duas vezes; nenhuma
homologação achou defeito no patch final. Ela parou quatro vezes na homologação, no mesmo
commit, por não haver impressora física na VM de teste, e foi retomada três vezes sem
orientação. Espera há 219 h. O coordenador diagnosticou em 12/12, com confiança alta, que
nenhum agente consegue fazer essa prova e escreveu o teste que uma pessoa precisa fazer. É o
caso da entrega com ressalva (seção 3.5).

Das 23 demandas que pararam por entrega não comprovada, 10 pararam duas vezes ou mais; 9
foram canceladas e 3 concluídas sem PR.

## 2. O que muda nas regras atuais

Três regras escritas hoje não comportam o pedido. Cada mudança precisa do aceite do dono.

| Regra de hoje | Mudança proposta | O que continua valendo |
|---|---|---|
| "Publicação exige gates e pareceres sobre o mesmo commit" (invariante) | O parecer de testes e de homologação pode aprovar **com ressalva**: critérios que a plataforma não consegue exercitar ficam listados como não verificados, depois de aceitos um a um | Os gates rodam no mesmo commit; a homologação continua revisando; o PR diz o que não foi verificado; ninguém faz merge sozinho |
| "O coordenador só age com uma autorização que casa com a situação e a ação" (decisão 49) | Um **nível de confiança por produto** (seção 3.9). No nível pleno, ligado pelo clique de quem administra o coordenador ou responde pelo produto, ele usa todas as ações seguras e de julgamento e as duas saídas, dentro de tetos | A autoridade ainda nasce do clique de uma pessoa; autorização "nunca" vence o nível; confiança baixa nunca age |
| "A mesma situação 3 vezes no mesmo commit faz o coordenador parar de agir" (decisão 49) | A repetição é contada pela **causa**, não pelo commit, e leva a uma saída em vez de só parar | O teto de ações por demanda e por dia |

Não mudam: proposta, regra de negócio, demanda ligada, cancelar, mover, triagem e merge são só
de pessoa. Segredos não vão para o modelo. Nada do que o modelo escreve vira permissão: toda
ação passa por `Engine.Execute`, e as condições de cada uma são conferidas em código.

## 3. Desenho

```
evento: parada, prova concluída, autorização ou cadastro alterado, conta de volta, prazo vencido
        │
        ▼
  Fila durável (tenta de novo até tratar; o reconciliador reemite o que se perdeu)
        │
        ▼
  Regras sem modelo ──► resolve (conta, infraestrutura, prova + autorização)
        │ não resolveu
        ▼
  Impressão da causa ──► 1ª vez: ação de menor custo
        │                2ª vez: caminho diferente, obrigatório (pela causa: rota, cadastro, pessoa)
        │                última: só saídas
        ▼
  Coordenador (modelo da OpenRouter, no controlador, com ferramentas)
        │  lê sob demanda · encomenda análise de código ao harness · pede prova
        ▼
  Ação proposta ──► conferida em código ──► Execute(ação, coordenador + nível de confiança)
        │
        ├─ segue no fluxo (retomar, orientar, ciclos, decidir preexistente)
        ├─ entrega com ressalva ──► testes e homologação ──► PR marcado
        ├─ desistência ──► branch publicada, relatório, card marcado
        └─ pergunta a uma pessoa (escada), com prazo
```

### 3.1 Cérebro fora das contas

- Pacote novo `internal/llm`: cliente HTTP compatível com OpenAI, só com a biblioteca padrão,
  com chamada de ferramentas, saída estruturada e streaming.
- `.env`: `PRAXIS_OPENROUTER_API_KEY`, `PRAXIS_OPENROUTER_MODEL`, e opcionais
  `PRAXIS_OPENROUTER_FALLBACK_MODELS` e `PRAXIS_OPENROUTER_BASE_URL`. A chave é segredo: fora de
  log, evento e erro, como a URL do webhook. O compose repassa as variáveis ao controlador.
- Pedido com `provider.require_parameters` (só provedores que aceitam ferramentas e schema),
  `provider.data_collection: "deny"` e `provider.zdr` (sem retenção), conforme a documentação
  de roteamento da OpenRouter.
- Vai para a OpenRouter: texto de cards, eventos, pareceres e fim de log, mascarados por
  `security.Redact`. Não vai: código-fonte, `change.patch`, `auth/`, valores de ambiente de teste.
- Sem chave no `.env`, tudo roda como hoje (coordenação em conta de agente).
- OpenRouter fora do ar ou com 429: uma repetição, depois o modelo reserva, depois a coordenação
  em harness, se houver conta com o papel. Sem nenhum, a parada segue com a pessoa, como hoje.

### 3.2 Ferramentas do coordenador

Um registro único (`internal/engine/tools.go`): nome, schema, classe de risco, permissão e
função. O coordenador o usa direto; o chat e o endpoint MCP (seção 6) usam o mesmo.

| Grupo | Ferramentas | Custo |
|---|---|---|
| Ler | demanda, eventos, execução, fim do log, verificações, paradas e tentativas anteriores, cadastro do produto, contas, fila, autorizações, paradas de outras demandas com a mesma causa | nenhum |
| Diagnosticar | `prove_preexisting` (já existe); `analisar_codigo` (execução em harness só de leitura com `/fontes`, a coordenação de hoje, com uma pergunta objetiva) | tempo de máquina ou conta |
| Agir no fluxo | `resume`, `apply_limits`, `refresh_sources`, `guide`, `more_cycles`, `decide_preexisting` | pelo catálogo |
| Sair | `decide_unverifiable` (ressalva), `give_up` (desistência), `ask_person` (pergunta com escada e prazo) | pelo catálogo |
| Propor | `propose_registry_change` (limite de verificação, recurso compartilhado, responsável): vira um item que uma pessoa aplica num clique | nenhum |

As respostas das ferramentas de leitura são paginadas e limitadas. O laço tem teto de chamadas
por análise (padrão 12), de tempo (2 min sem encomenda) e de gasto por dia.

### 3.3 Impressão da causa e registro de tentativas

Hoje `Engine.repeats` conta a mesma situação no mesmo commit. O desenvolvimento muda o commit a
cada ciclo e a contagem zera, enquanto a verificação estoura o mesmo limite de novo.

- `core.StopPrint`: situação + etapa + o que falhou, normalizado (nomes das verificações que
  falharam, casos citados, classe do erro sem números, ids e durações). Calculada em código.
- Cada parada guarda a impressão. Cada ação aplicada entra no registro de tentativas da demanda:
  impressão, ação, estratégia, quem, quando e se a mesma impressão voltou depois.
- A contagem vale para a demanda inteira, em qualquer commit.

### 3.4 Escada de estratégia

| Ocorrência da mesma impressão | O que o coordenador pode fazer | Quem garante |
|---|---|---|
| 1ª | A ação de menor custo da situação | como hoje |
| 2ª | Um caminho ainda não tentado para essa impressão: orientação de outra estratégia, prova, análise de código, proposta de ajuste do cadastro, pergunta a uma pessoa | O controlador recusa a recomendação que repete ação e estratégia do registro de tentativas e pede outra, uma vez; se vier igual, vai para uma pessoa |
| Última (padrão: 3ª) | Só saídas: entrega com ressalva, se couber; senão desistência; ou pergunta a uma pessoa quando o que falta é uma informação | O controlador tira as outras ações da lista |

O número de tentativas por causa é configurável por produto (padrão 3, de 2 a 5). Com mais de
três, os degraus do meio seguem a regra do segundo: cada um exige um caminho ainda não tentado.

Além da repetição, a demanda tem um orçamento: ciclos concedidos, horas de execução e ações do
coordenador. Orçamento esgotado leva à mesma linha das saídas.

**O caminho diferente depende da causa.** O coordenador já classifica a causa da parada, e é
ela que diz o que muda na segunda tentativa:

| Causa | Caminho diferente |
|---|---|
| Código da demanda | Trocar a rota do desenvolvimento (abaixo), com a orientação do que já falhou |
| Pedido pouco claro | Pergunta a uma pessoa |
| Ambiente de teste, dado compartilhado, suíte, limite da plataforma | Aplicar os limites do cadastro, propor o ajuste do cadastro, prova no destino ou saída. Não troca o modelo |
| Conta | Regra sem modelo: outra conta ou espera. Não conta como tentativa |

Trocar o modelo só ajuda quando a causa está no código. Em produção, 58% das paradas são de
ambiente, cadastro ou conta (seção 1.3), e nelas um modelo mais forte gasta a cota mais cara
sem mudar o resultado.

**Rota de escalada.** Cada produto define, por etapa de autoria (análise e desenvolvimento),
uma lista ordenada de degraus, cada um com harness e modelo. Exemplo: Claude com o modelo
médio, Claude com o modelo mais forte, Codex.

- A demanda ganha o modelo por etapa (`stage_model`), ao lado do harness por etapa que já
  existe (`stage_harness`). O modelo precisa estar na lista de modelos da conta.
- No degrau seguinte, o sorteio deixa de preferir a conta que já fez a etapa. Hoje ele prefere
  (`Choose`), e por isso o retrabalho volta ao mesmo harness em 77% das vezes.
- O controlador recusa repetir, para a mesma causa, a mesma combinação de ação, harness e
  modelo. Sem conta livre para o degrau, usa o seguinte; sem nenhum, a parada vai para as saídas.
- A independência continua: autor, testador e homologador são contas diferentes.
- A troca para um modelo mais caro conta no teto do nível de confiança (seção 3.9).

A rota vale para as etapas de autoria. Em testes e homologação a troca de harness muda o
rigor, não a abordagem: o Codex não aprovou nenhuma das 27 homologações e aprovou 5 de 54
testes, contra 57 de 66 e 140 de 215 do Claude. Qual dos dois está certo é uma pergunta à parte
(seção 10); até ela ser respondida, a escada não troca o harness dessas etapas.

A orientação deixa de ser texto livre preso a um card. A autorização aprova **modelos de
orientação** com campos que o controlador preenche (verificação, limite, casos), e cada modelo
tem uma estratégia: "dividir em fases", "rodar só os testes da demanda", "trocar a abordagem",
"isolar o dado de teste". É a estratégia que o registro de tentativas compara.

### 3.5 Entrega com ressalva

Segue o molde do problema preexistente (decisão 35): declarar, decidir item a item, seguir.

1. **Declarar.** O parecer de desenvolvimento, testes ou homologação ganha `unverifiable`: para
   cada critério, o que falta (`needs`, lista fechada: periférico físico, aparelho,
   certificado ou credencial, sistema externo, dado que só existe em produção), o que foi tentado
   e o que foi comprovado mesmo assim. Um `blocked` com essa lista completa para a demanda em
   `unverifiable_pending`, situação nova `unverifiable`. Sem a lista, continua `not_proven`.
2. **Decidir.** Ação nova `decide_unverifiable`, uma escolha por item: `accept` (segue sem
   comprovar este critério) ou `insist` (comprovar por outro caminho, com orientação: simulador,
   teste de unidade do trecho, dublê do periférico). Classe de julgamento.
3. **Seguir.** A etapa roda de novo sabendo dos itens aceitos. `core.ValidateReport` aceita
   `passed` com critérios não verificados somente se cada um foi aceito. As verificações
   obrigatórias rodam no mesmo commit. A homologação revisa sabendo da ressalva.
4. **Publicar.** `Publisher.Open` recebe a ressalva: título com "[Conferência humana]", seção
   "Não verificado pela plataforma" com cada critério, o motivo e como conferir, PR em rascunho
   quando o provedor aceita. A demanda fica em PR aberto com a marca "Finalizado, precisa de
   conferência e testes humanos" e aviso próprio.
5. **Card.** Se a demanda veio de um card e a escrita do produto está ligada, o card recebe a
   tag e um comentário com a mesma lista (`CardWriter.TagCard` e `CommentCard`, já usados na
   triagem). Com a escrita desligada, só o PR e a demanda levam a marca.

Dois pontos da produção que este passo precisa resolver:

- Nenhum produto tem a escrita no card ligada hoje. A marca no card depende de ligar a escrita
  e de a credencial do produto poder alterar o card.
- Demandas importadas antes da importação de cards não guardam o vínculo com o card
  (`external` vazio), só o número em `ref`. A demanda de exemplo é uma delas, e
  `cardLinkFor` hoje exige o vínculo. A escrita passa a achar o card pelo `ref` quando o
  provedor do produto é o Azure DevOps.

O coordenador aceita um item sozinho quando: o produto está no nível de confiança pleno com a
ressalva ligada; o `needs` está na lista fechada; a declaração veio de uma etapa; a análise
dele concorda, com confiança alta; e a demanda tem commit próprio. Fora disso, pergunta a uma
pessoa.

**A demanda de exemplo.** A homologação da b314574d já escreve o que a regra pede: o critério
central (impressão em impressora física), o motivo (a VM só tem impressora em PDF) e o que foi
comprovado. Com o campo `unverifiable`, a primeira parada dela viraria a decisão do item, sem
as três retomadas. O PR sairia com o teste humano que o coordenador descreveu e com o aviso de
que a causa da folha preta continua hipótese.

### 3.6 Desistência

- Ação nova `give_up`, com o relatório: o que foi pedido, o que foi tentado (do registro de
  tentativas), o que se repetiu, o que uma pessoa precisaria fazer para a demanda andar.
- Condições conferidas em código, nunca só a vontade do modelo: terceira ocorrência da mesma
  impressão com um caminho diferente já tentado, ou orçamento esgotado, ou prazo de uma pergunta
  vencido (3.7); e a entrega com ressalva não cabe.
- Efeito: status novo `given_up` ("Encerrada sem conclusão"); a branch é publicada sem PR quando
  há commits, como em `Engine.close`; evento com o relatório; marca na demanda; tag "Praxis não
  concluiu" e comentário no card, pela mesma escrita.
- Reversível: uma pessoa com `demands.decide` reabre com uma orientação, e a demanda volta ao
  ponto em que parou. É a diferença para cancelar.

### 3.7 Quando falta uma pessoa

- `ask_person` cria a pergunta da decisão 46 com a pergunta objetiva do coordenador.
- Produto sem responsável: a pergunta vai para quem administra o coordenador, com o pedido de
  definir o responsável.
- Prazo de espera por pessoa (padrão proposto: 5 dias úteis, configurável, pode ficar
  desligado). Vencido, a demanda sai por desistência dizendo que esperou a decisão de alguém.

### 3.8 Ativo o tempo todo

O gatilho é o evento. A entrada já funciona assim: toda parada abre a coordenação no instante
em que é gravada (`waitHuman`, `coordinate`). O que falha hoje é o tratamento: a coordenação
espera uma conta, falha ao vencer o prazo de 10 min e ninguém tenta de novo. As 14 paradas sem
análise de 12/12 foram eventos que dispararam na hora e se perderam.

- **Fila durável.** O tratamento de um evento não falha por prazo: fica na fila e é tentado de
  novo, com espera crescente, até ser tratado ou a parada acabar. Um reinício devolve à fila o
  que estava em tratamento.
- **Eventos que hoje não existem.** Passam a reavaliar as paradas em espera: autorização ou
  nível de confiança criado ou alterado (hoje a autorização só é conferida quando a resposta
  da análise chega), limite ou recurso do cadastro alterado, conta de volta da pausa, prova
  concluída, resposta de uma pessoa.
- **Prazo é evento.** O tempo não dispara nada sozinho: uma demanda parada há 298 h não gera
  evento. Cada espera grava o seu prazo (pergunta sem resposta, análise atrasada, demanda na
  fila além do esperado), e o vencimento é um evento, como a escada de perguntas já faz.
- **Agrupar pela causa.** Paradas com a mesma impressão em demandas diferentes aproveitam a
  análise da primeira por um período, em vez de uma análise por evento.
- **Regras sem modelo, antes do modelo**: prova confirmada com autorização ou nível de confiança
  que permite ignorar com prova age direto. Hoje `endProof` abre outra coordenação para ler a
  prova. Limite de uso e credencial recusada já são tratados assim desde a fase 0 (decisão 44).
- **Reconciliador**, no lugar da ronda: código, sem modelo, a cada poucos minutos. Procura
  parada sem análise aberta nem concluída e prazo vencido sem evento, e reemite o evento. É a
  rede para o evento que se perdeu; quando não acha nada, custa uma consulta ao banco.
- **Causa recorrente**: a mesma impressão em três demandas diferentes em 24 h vira um item só,
  para o administrador, com a proposta de ajuste do cadastro. A contagem é pela impressão,
  calculada em código: a lista de hoje agrupa pelo texto do modelo e tem 26 itens com uma
  ocorrência cada para a mesma causa. As análises seguintes citam o item em vez de repetir o
  diagnóstico.
- **Saúde**: a tela Coordenador mostra a última análise, a fila e o provedor em uso. Parada
  esperando análise há mais de 15 min gera aviso ao administrador. Em 12/12 ele ficou mudo das
  12:56 em diante sem que ninguém fosse avisado.

### 3.9 Nível de confiança por produto

Hoje o modo do coordenador e os tetos valem para a instalação inteira, e a permissão é uma
regra por situação e ação. Cada produto passa a ter um nível:

| Nível | O que o coordenador faz |
|---|---|
| Observa | Analisa e recomenda; uma pessoa decide |
| Com autorização | Age só no que uma autorização cobre, como hoje |
| Confiança plena | Usa todas as ações seguras e de julgamento, a rota de escalada e as duas saídas, sem autorização por situação, dentro dos tetos |

- O nível é gravado pelo clique de quem administra o coordenador ou responde pelo produto, com
  quem ligou e quando. O padrão de um produto é "Observa".
- **Tetos da confiança plena**, por produto, com padrão e todos configuráveis:

| Teto | Padrão proposto | Base |
|---|---|---|
| Ciclos totais por demanda | 6 | nenhum PR saiu depois do ciclo 6 |
| Tentativas por causa | 3 | seção 3.4 |
| Ações do coordenador por demanda | 8 | hoje 5, na instalação |
| Horas de execução de agente por demanda | 12 | as concluídas sem PR gastaram de 2 a 7 h |
| Trocas para modelo mais caro por dia | 10 | cota das contas |
| Ações por dia no produto | 50 | hoje 50, na instalação |

- Teto atingido leva às saídas (seção 3.4), não a uma pergunta de autorização.
- O controlador ainda não guarda tokens nem custo por execução. Os tetos começam como
  contagens e horas; gravar o uso que o harness informa permite um teto em tokens depois.
- **O que a confiança plena não dispensa**: as decisões só de pessoa (seção 2); as conferências
  de evidência em código, como ignorar um problema preexistente só com prova no destino e as
  condições das saídas; a confiança alta para julgamento e saídas, e média para ações seguras.
- As autorizações de hoje viram exceções: "nunca" vence o nível; "sempre" com limites próprios
  continua valendo no nível "Com autorização".
- "Parar as ações sozinho" continua desligando tudo num clique.
- Todo evento de ação leva o diagnóstico, a evidência, o nível do produto e quem o ligou.

A confiança tira a espera pelo clique. Em 12/12 as 11 decisões seguiram a recomendação, mas 5
das ações aceitas pararam de novo: quem evita a ação que não resolve é a escada.

## 4. O que não depende da arquitetura e deve vir antes

| Item | Onde | Quem |
|---|---|---|
| Leitura do reset do limite de uso: usar a janela recusada (`five_hour`, `status: rejected`) e não a de 7 dias, que vem como permitida; sem saber qual, o reset futuro mais próximo. O texto real de produção serve de caso de teste | `engine/accounts.go`, `usageLimit` | código |
| Reativar as três contas pausadas até 13/12 | tela de contas | pessoa |
| Ligar a escrita no card nos produtos que vêm do Azure DevOps | cadastro do produto | dono |
| Limite de "Navegação e API" abaixo da duração da suíte | cadastro do produto | dono |
| DESENV50 como recurso compartilhado | cadastro do produto | dono |
| Responsável por produto | cadastro do produto | dono |
| Implantação que não mata etapa: modo dreno (para de agendar, espera as etapas em curso, sai) | `cmd/praxis`, `scripts/start.sh` | código |

## 5. Entrega em fases

| Fase | Conteúdo | Depende de | Como se valida |
|---|---|---|---|
| A | Seção 4 (código), impressão da causa e registro de tentativas, fila durável e reconciliador, regra sem modelo depois da prova, saúde e aviso | nada | testes do motor; reprocessar as 415 paradas de produção e conferir as impressões e a contagem por causa |
| B | `internal/llm`, registro de ferramentas, coordenação pelo modelo da OpenRouter em "Só recomenda" | A | servidor de modelo falso nos testes; reprocessar as 26 coordenações respondidas e comparar com as 11 decisões de pessoas |
| C | Escada de estratégia pela causa, rota de escalada (modelo por etapa na demanda), modelos de orientação, entrega com ressalva, desistência, escrita no card pelo `ref` | A (B para rodar sem conta) | testes de núcleo, motor, publicação e escrita simulada; uma demanda real de cada saída em produto de teste |
| D | Nível de confiança por produto com os tetos, eventos de autorização, cadastro, conta e prazo, causa recorrente, propostas de ajuste do cadastro, prazo de espera por pessoa | B e C | testes; uma semana em "Observa" com a confiança plena simulada, medindo o que ele teria feito |
| E | Chat com streaming e as mesmas ferramentas; endpoint MCP | B | como na proposta anterior |

A fase C pode ser desenvolvida em paralelo com a B: status, validação do parecer, publicação e
escrita no card não dependem do modelo.

## 6. Chat e MCP

Sem mudança em relação à proposta de 12/12: o chat usa o mesmo laço e o mesmo registro, com
resposta em streaming; ação segura roda no nome da pessoa, julgamento vira cartão para
confirmar; `/mcp` publica o registro para clientes externos com chave de acesso. Ficam por
último porque o gargalo medido é a coordenação, não a conversa.

## 7. Métricas

A linha de base é a da seção 1.3.

- Paradas resolvidas sem pessoa, por situação. Hoje: nenhuma.
- Reincidência: a mesma impressão voltando depois de uma ação do coordenador. Hoje, com
  pessoas: 73% depois de retomar um tempo esgotado, 67% depois de retomar uma entrega não
  comprovada.
- Paradas que são a terceira ou mais da mesma causa. Hoje: 16% pela impressão da causa (48 de
  297); 30% pela classe, que junta etapas e verificações diferentes.
- Horas de card esperando pessoa. Hoje: 2.904 h em 381 paradas, mediana 1,1 h.
- Paradas sem análise. Hoje: 16 de 42.
- PRs com ressalva recusados na conferência humana, e por quê.
- Desistências reabertas por pessoa (sinal de desistência errada).
- Custo por análise e por dia.

## 8. Riscos

| Risco | Proteção |
|---|---|
| Desistir cedo demais | Condições em código; exige um caminho diferente já tentado; reabrir é um clique; métrica de reabertura |
| Ressalva virar atalho para não testar | `needs` em lista fechada; item a item; os gates continuam obrigatórios; a etapa precisa dizer o que tentou; o PR expõe cada item |
| Modelo mais fraco que o do harness decidindo | Reprocessamento contra decisões de pessoas antes de agir; confiança alta para julgamento e saídas; análise de código em harness quando precisar |
| Texto de card ou log induzindo ação | Ferramentas devolvem dados; cada ação tem pré-condição em código; decisão só de pessoa não existe como ferramenta |
| OpenRouter fora do ar | Modelo reserva, harness, depois pessoa; aviso de saúde |
| Custo | Leitura sob demanda, tetos por análise e por dia, uso registrado |

## 9. Técnicas de mercado adotadas

- Detecção de laço por impressão, e não por contagem de iterações, que se mostrou grosseira
  demais: "Building Effective AI Coding Agents for the Terminal"
  (https://arxiv.org/pdf/2603.05344).
- Persistir demais e desistir cedo são as duas falhas a calibrar; daí as condições em código e
  a métrica de reabertura: "Knowing When to Stop: The Evidence-Action Gap in Coding Agents"
  (https://arxiv.org/pdf/2610.31895).
- Supervisor que revê o andamento e corrige o rumo ou para:
  https://openrouter.ai/docs/cookbook/building-agents/detect-agent-loops-with-scaledown.md
- Quando uma verificação não pode rodar, parar, explicar e abrir PR em rascunho com o que rodou,
  os riscos e as decisões que restam a uma pessoa:
  https://addyosmani.com/blog/human-judgment-doesnt-leave-the-software/
- Rascunho, patch aceito e entrega verificada são resultados diferentes e devem ser nomeados
  assim: https://vercel.com/i/what-is-an-ai-software-factory
- Teste instável em quarentena continua rodando e reportando, sem bloquear, e com prazo:
  https://mergify.com/learn/test-quarantine e
  https://handbook.gitlab.com/handbook/engineering/testing/quarantine-process/
- Roteamento por provedor na OpenRouter (`require_parameters`, `data_collection`, `zdr`):
  https://openrouter.ai/docs/guides/routing/provider-selection

## 10. Decisões do dono

1. Aceitar a aprovação com ressalva como exceção à regra de publicação (seção 2).
2. Nível de confiança por produto (seção 3.9), com as autorizações como exceção, e quais
   produtos começam em confiança plena.
3. Texto das marcas: "Finalizado, precisa de conferência e testes humanos" e "Praxis não concluiu".
4. Os tetos da confiança plena (tabela da seção 3.9) e o número de tentativas por causa.
5. Prazo de espera por pessoa antes da desistência: ligado, com quantos dias, ou desligado.
6. Texto de cards e logs indo para a OpenRouter; código e patch só no harness.
7. Ajuste de limite de verificação: sempre por clique de pessoa, ou a confiança plena pode
   subir até um teto.
8. Na confiança plena, manter as conferências de evidência em código (ignorar preexistente só
   com prova no destino). Recomendado: manter.
9. A rota de escalada de cada produto: quais modelos e em que ordem. Hoje nenhuma conta de
   etapa tem modelo definido.
10. Testes e homologação: o Codex quase nunca aprova e o Claude aprova quase sempre. Antes de
    a escada trocar o harness dessas etapas, alguém precisa conferir uma amostra dos pedidos de
    mudança do Codex e dizer qual dos dois está calibrado.
11. Ligar a escrita no card nos produtos do Azure DevOps, sem a qual a marca fica só na
    demanda e no PR.

## 11. O que este plano não conferiu

- Os logs do controlador: a API não os expõe e o servidor não aceitou acesso por chave. A
  análise usa eventos, execuções e pareceres.
- Se os pedidos de mudança do Codex em testes e homologação procedem (decisão 10).
- Se a credencial dos produtos pode escrever tag e comentário no card do Azure DevOps.
- Se os provedores do modelo escolhido aceitam ferramentas e schema com `require_parameters`.
- As classes de parada da seção 1.3 foram tiradas do texto dos eventos por expressão regular.
  Os totais por classe podem ter pequenos erros; a impressão da causa (seção 3.3) os substitui.

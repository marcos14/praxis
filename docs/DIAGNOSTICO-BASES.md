# Diagnóstico: paradas por "acesso à base de dados" (16/12/2026)

Levantamento feito em 16/12/2026 sobre o commit `9e771bc` da branch `praxis_v2`, a pedido do
proprietário, que relatou problemas de acesso à base de dados nas demandas havia alguns dias.
O plano abaixo foi escrito como **proposta**, sem alterar demanda, cadastro ou produto.

**Situação em 16/12/2026:** os itens 1, 2, 3, 4 e 6 do plano do Praxis (seção 4) foram
implementados e estão registrados na decisão 77 do `AGENTS.md`, com a validação em
`docs/VALIDACAO.md`. O item 5 (conferência feita pelo controlador) e o plano dos produtos
(seção 5) continuam em aberto. O texto abaixo descreve o comportamento anterior à
decisão 77.

Este documento fica num repositório público. Por isso não traz nomes de pessoas, de clientes
ou da empresa parceira, endereços internos, nomes de variáveis dos produtos nem trechos de
registros da produção. Os produtos aparecem como "ERP Web" (Linux), "ERP Desktop" (Windows) e
"terceiro produto" (Linux).

## 1. Como foi levantado

- Leitura da API de produção, só com GET: quadro, cadastro dos produtos, as 119 demandas com
  eventos e execuções, e o bloco de pré-requisitos da demanda parada.
- Leitura do código do controlador (`internal/engine/prerequisites.go`,
  `internal/engine/engine.go`, `internal/runner/prerequisites.go`) e das decisões 72 a 75 do
  AGENTS.md.
- Leitura de um clone local do ERP Web, de 30/11/2026. Não foi possível buscar a versão atual
  (sem credencial do provedor na máquina), e não havia clone do ERP Desktop.

## 2. Resumo

A base está acessível. Desde 14/12 os agentes conectam e consultam a base de testes
normalmente, e nenhum parecer do período traz erro real de conexão (os últimos são de 08 a
10/12, de uma VM Windows que não resolvia o nome do servidor).

O que para as demandas é a conferência de pré-requisitos que entrou em produção em 14/12
(decisões 72 e 73): o contrato passou a valer antes de existir o cadastro das bases, e a regra
que decide se a etapa "comprovou o acesso" recusa pareceres que acessaram a base de verdade.

Números de 14/12 a 16/12:

| Medida | Valor |
|---|---|
| Paradas em "Aguardando pré-requisitos" | 19, em 15 demandas |
| Motivo "base ausente, ambígua ou diferente do nome solicitado" | 15 |
| Motivo "a etapa não comprovou acesso à base solicitada" | 4 |
| Destino das 15 demandas | 11 canceladas, 1 encerrada sem conclusão, 1 em falha, 1 ainda parada, 1 avançou |
| PRs abertos desde 13/12 | 0 (nem tudo por esta causa; veja a seção 7) |

## 3. Causas

### 3.1 Contrato obrigatório antes do cadastro

A exigência de declarar e conferir bases valeu para toda etapa a partir da tarde de 14/12
(`req.RequirePrerequisites = true`, `engine.go`). A primeira base autorizada só foi cadastrada
na noite do mesmo dia. No intervalo, toda etapa que citou a base de testes parou com "base
ausente": 12 demandas em cerca de quatro horas.

"Conferir novamente" não ajudava: a etapa rodava de novo, declarava a mesma base e parava
igual (uma demanda passou por isso três vezes).

O terceiro produto continua sem catálogo: a primeira demanda dele que declarar uma base vai
parar pelo mesmo motivo.

### 3.2 Regra de prova que recusa acesso real

`evaluatePrerequisites` (`internal/engine/prerequisites.go`, linhas 464 a 470) só aceita a
base como conferida quando o parecer traz `available=true` **e**
`prerequisiteQueryRecorded` (linha 516) encontra em `tests` algum item com `command`
preenchido e `status` igual a `passed`. Qualquer outro caso vira a pendência "a etapa não
comprovou acesso à base solicitada; confira o cadastro e a disponibilidade".

Falsos negativos vistos na produção:

| Card | Etapa | O que o agente fez | Por que foi recusado |
|---|---|---|---|
| 2106 | análise | Consultou a base (identidade e metadados) e registrou em `evidence`; `tests` vazio, porque análise não roda testes | Nenhum item `passed` em `tests` |
| 1924 (duas vezes) | testes | Rodou a suíte de navegação contra a base (leitura e gravação), achou um defeito real e respondeu `changes_requested` | O único item de `tests` estava `failed` |
| 1608 | testes | Declarou `available=false` com o motivo "esta rodada não precisou da base; acesso comprovado nas anteriores" | `available=false` |

Efeitos agravantes:

- A pendência é avaliada antes do veredito (`engine.go`, linhas 2091 e 2188). No card 1924, um
  defeito legítimo, que devolveria a demanda ao desenvolvimento, virou pendência de base.
- Depois da seleção, toda execução de toda etapa precisa declarar e provar a base de novo
  (linhas 472 e 473: "o parecer não conferiu a base selecionada nesta execução"), mesmo
  quando a rodada não usa o banco.
- A regra também é fraca no sentido contrário: qualquer comando aprovado (uma compilação, por
  exemplo) vale como prova de acesso.
- A mensagem manda conferir "o cadastro e a disponibilidade". Pessoas e coordenador passaram a
  procurar um problema de conexão que não existia. No card 2106, o bloco de pré-requisitos
  responde `ready: true` e sem problemas, com a demanda parada.
- O prompt (`internal/runner/prerequisites.go`, linha 35) pede "registre comando e resultado
  em tests/evidence". O agente que escolhe `evidence` cumpre o prompt e é recusado.
- Não há teste cobrindo esses três casos (`internal/engine/prerequisites_test.go`). A
  validação da decisão 73 registra que não houve conexão real nem modelo real.

### 3.3 Pendência que não fecha

`holdPrerequisites` (linhas 311 a 321) recoloca na pendência os itens antigos que a execução
atual não listou como faltantes, com o texto antigo. Consequências:

- Um card mostrava "base ausente" em 15/12, com a base já cadastrada e declarada disponível
  pela etapa.
- O item de arquivo "diff integral" (causa corrigida na decisão 75) continuou aberto. Ninguém
  pode enviar esse material e não existe ação humana que dispense um item. A única saída foi
  cancelar a demanda.

### 3.4 A primeira seleção custa uma etapa inteira

Demanda sem base selecionada roda a etapa, declara a base, tem o parecer descartado e roda a
etapa outra vez com o perfil ("Base autorizada selecionada ... será executada novamente"). No
card 2106 foram 25 minutos de uma conta e mais 9 de outra, e foi o segundo parecer, mais
curto, que caiu na regra da seção 3.2.

Na primeira execução o agente já alcança a base pelo ambiente comum do produto: a repetição
não acrescenta acesso, só o vínculo com o perfil.

### 3.5 Cadastro e kits dos produtos

- **ERP Web, conexão fixa.** No clone de 30/11, o perfil de teste da API tem o endereço da
  base de testes escrito no arquivo de configuração e só lê do ambiente a senha. O script de
  consulta da skill de banco também assume essa base por padrão. Uma segunda base autorizada
  foi cadastrada com host, banco, porta e usuário, mas o kit não lê essas variáveis: uma
  demanda que selecione essa base rodaria os testes na base padrão, com o Praxis registrando
  outra. A conferir na versão atual do repositório.
- **ERP Web, nomes.** Uma pessoa orientou "tente na base X" e um agente pediu a base "y"; as
  duas grafias não são nome nem apelido de nenhuma base cadastrada.
- **ERP Desktop.** A base cadastrada só tem uma variável de senha, e o manual interno indica
  que o kit usa outras variáveis, do ambiente comum. Se for assim, a variável do perfil é
  decorativa: existe para cumprir "ao menos uma variável". Não conferido no repositório.
- **Terceiro produto.** Sem catálogo (seção 3.1).
- **Base compartilhada e mutável.** Em 14/12 alguém alterou um parâmetro de faturamento na
  base de testes, e quatro demandas reprovaram na integração por isso (1904, 1895, 1892,
  1897). Os agentes não podem corrigir dado (as regras do produto proíbem DML fora das
  migrations) e a decisão humana "resolver" virou "agente não conseguiu comprovar a entrega".

## 4. Plano proposto no Praxis

Em ordem. Os itens 1 a 3 são pequenos e destravam o fluxo; 4 e 5 são a correção estrutural.

1. **Corrigir a prova de acesso.**
   - `core.DatabaseNeed` e o schema (`runner.prerequisiteReportSchema`): trocar o booleano
     `available` por um estado (`verified`, `unavailable`, `not_needed`) e acrescentar o
     comando e o resultado da conferência no próprio item. Registros antigos continuam
     legíveis (`available` mapeado para o estado).
   - `evaluatePrerequisites`: só `unavailable` e problema de cadastro ou cofre seguram a
     demanda. `verified` exige comando e resultado no item, sem depender de `tests`.
     `not_needed` não segura. Remover `prerequisiteQueryRecorded`.
   - `engine.Step`: com veredito `changes_requested`, ou `blocked` por outro motivo, o
     veredito segue o caminho normal quando nenhuma base foi declarada `unavailable`.
   - A decidir: se a exigência de reconferir a base em toda execução (linhas 472 e 473)
     continua, ou vale só para a etapa que aprova critério de banco.
2. **Mensagens específicas** por motivo (base não cadastrada, cofre incompleto, declarada
   indisponível pelo agente, conferência sem comando), em `evaluatePrerequisites`, em
   `core.PrerequisiteMessage` e no bloco do painel. O prompt passa a dizer exatamente onde
   registrar a conferência.
3. **Fechar pendências.**
   - `holdPrerequisites`: item que a execução atual declarou e o controlador validou sai da
     lista em vez de voltar com o texto antigo.
   - Ação humana "dispensar item" (`demands.decide`, texto obrigatório, evento com o autor),
     para itens que ninguém pode atender. Rota nova entra na matriz de permissões.
4. **Selecionar a base antes da primeira execução.** Pelo apelido citado no pedido (a mesma
   leitura de `restorePublicDatabaseNeed`) ou por uma base marcada como padrão no cadastro.
   Sem correspondência única, continua como hoje.
5. **Conferência feita pelo controlador.** Um comando de identidade por base no cadastro,
   executado no container ou na VM com o ambiente do perfil antes da etapa. Passou: a etapa
   recebe o resultado como fato. Falhou: incidente compartilhado do produto (decisão 66), não
   uma pendência em cada card. Substitui a autodeclaração do agente por evidência
   determinística, na linha da decisão 2.
6. **Implantação segura.** Produto sem nenhuma base cadastrada não para por "base ausente":
   registra o aviso e segue no modo anterior. O painel avisa no cadastro do produto.
7. **Testes e registro.** Regressão com os três casos da seção 3.2 e os dois da 3.3; decisão
   nova no AGENTS.md; `docs/VALIDACAO.md` e `docs/REFERENCIA.md` atualizados.

## 5. Plano proposto nos produtos

- **ERP Web.** Parametrizar o perfil de teste da API, o script de consulta da skill e o
  script que sobe a API nos testes de navegação pelas variáveis de host, porta, banco e
  usuário, com a base de testes atual como valor padrão. Atualizar a descrição do ambiente de
  teste e a skill em `.praxis`. Cadastrar como apelido as grafias que as pessoas usam. Só
  depois disso a segunda base cadastrada passa a ter efeito.
- **ERP Desktop.** Conferir o que o script de conexão da skill e a montagem do ERP de teste
  leem; mover para o perfil da base o que muda de uma base para outra.
- **Terceiro produto.** Cadastrar a base antes da próxima demanda.
- **Todos.** Um comando curto de identidade da base (qual banco respondeu), para o item 5 da
  seção 4.
- **Dados.** Os testes ajustam e restauram os parâmetros de que dependem, ou o Praxis passa a
  usar uma cópia dedicada da base, cadastrada como perfil próprio. A segunda opção depende da
  parametrização acima.

## 6. Contorno até a correção

Para a demanda parada em "não comprovou acesso": "Conferir novamente" com um texto de
orientação pedindo que a etapa registre a consulta de identidade da base em `tests`, com
status `passed`. Sem texto novo a reconferência é recusada (os fatos do cadastro não mudaram).
A etapa inteira roda de novo, e o resultado ainda depende do parecer.

## 7. Não verificado e fora do escopo

Não verificado:

- A versão atual dos repositórios dos produtos (seção 3.5).
- O horário exato em que a primeira base foi cadastrada (inferido da primeira seleção).

Fora do escopo, mas visto no mesmo período e também parando demandas:

- Recusas do registro de achados ("o critério do achado não pode ser trocado", 7 vezes; mais
  evidência, artefato, classificação e quem confirma a resolução): 12 ocorrências.
- "Arquivo inválido no workspace devolvido pela VM": 9 ocorrências no ERP Desktop.
- Card 1608: a verificação de navegação terminou com 4 de 4 casos aprovados e foi classificada
  como "ambiente de execução indisponível" (relatório por caso inválido), três vezes, até a
  demanda ser encerrada sem conclusão.
- Várias execuções com `context canceled` em 15/12, entre 19:37 e 20:32, coincidindo com
  reinícios do controlador.

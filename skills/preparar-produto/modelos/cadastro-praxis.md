# Proposta de cadastro do produto {{PRODUTO}} no Praxis 2

Gerado pela skill preparar-produto em {{data}}, a partir do commit {{hash curto}} da branch {{branch}}.
Este arquivo é proposta para quem administra o painel: fica fora do Git (`.git/info/exclude`).
Os campos seguem a ordem e os rótulos do formulário "Cadastrar produto". Copie cada bloco
para o campo de mesmo nome. Campos marcados **SEGREDO** são preenchidos só no painel.

Confira os comandos antes da primeira demanda. Elas preservam as verificações e ciclos
da criação. Um humano pode aplicar os limites de tempo do cadastro. O catálogo de bases
e os valores do cofre são consultados na execução. Uma pendência exige nova conferência.

## Nome do produto

```text
{{nome}}
```

## Descrição para o time de negócio

```text
{{uma ou duas frases sem jargão técnico}}
```

## Identificador curto (slug)

```text
{{minúsculas, números e hífen, ex.: portal-pedidos; vazio: gerado do nome}}
```

## Só referência

{{Não, para um produto que recebe demandas. Sim só quando o repositório serve apenas de fonte de consulta para outros produtos: aí não recebe demandas e as verificações deixam de ser obrigatórias.}}

## Repositório e entrega

### URL Git ou caminho local

```text
{{https://...}}
```

{{Se o remote é SSH, diga que foi convertido para HTTPS (a credencial só vale em HTTPS). Imutável depois de criado.}}

### Branch de origem das worktrees

```text
{{main}}
```

### Branch de destino dos PRs / MRs

```text
{{main}}
```

### Provedor

```text
{{GitHub | GitLab | Azure DevOps}}
```

### Identificador no provedor

```text
{{organização/repositório}}
```

### URL da API / instância (opcional para GitHub e GitLab públicos)

```text
{{vazio, ou https://dev.azure.com/organização, ou a URL do GitLab próprio}}
```

### Credencial Git e criação de PR/MR (SEGREDO)

Preencha no painel: token com leitura das branches de origem e destino, push de branches
novas e criação de PR/MR {{escopos exatos do provedor, se souber}}. Nunca neste arquivo.
{{Azure DevOps com triagem de cards ou com demandas importadas de cards: acrescente Work Items (leitura). Para a escrita no quadro e para vincular o PR ao card: Work Items (leitura e escrita).}}

## Fontes de consulta

{{Outros produtos já cadastrados que as etapas devem ler (somente leitura, em /fontes/<slug> no container ou C:\w\fontes\<slug> na VM Windows), um por linha: produto, branch (vazio: destino da fonte), quando a demanda recebe (sempre, ou quando pedida com @slug no pedido), finalidade (vai ao prompt), pastas opcionais e uso: consulta (o padrão) ou compilação, com o caminho que o projeto espera (../pasta). Use compilação só quando as verificações não compilam ou não rodam sem esse repositório ao lado: ela é sempre entregue, também às verificações automáticas. Nenhuma, se o código não depende de outro repositório. Em produto Windows, prefira limitar as pastas de uma fonte grande: a VM recebe uma cópia dela. Se este repositório for fonte de outro, proponha um .praxis/fonte.md dizendo onde ficam regras, contratos e telas.}}

## Ambiente e verificações obrigatórias

### Plataforma de execução

```text
{{Linux (container) | Windows (VM descartável)}}
```

### Imagem de VM Windows

```text
{{nome da imagem pronta, ou vazio no Linux}}
```

### Imagem Docker de execução (Linux)

```text
{{praxis-runner:local, ou a imagem própria proposta}}
```

### Instruções do produto

```text
{{Complemento curto. Fatos do ambiente ligados à imagem e às verificações, que não mudam com o código: plataforma e toolchain da imagem, o que a imagem não tem, escopo coberto pelos gates, e "Orientação detalhada em .praxis/instrucoes.md". Sem segredos, sem pedir para imprimir variáveis.}}
```

### Verificações obrigatórias

Uma subseção por verificação, na ordem em que devem rodar (rodam em sequência, na mesma
pasta: a primeira pode instalar dependências para as seguintes).

#### Verificação 1

- Nome: `{{Compilar}}`
- Tipo: `{{Build | Testes unitários | API | Navegação | Integração}}`
- Tempo limite (s): `{{900}}`
- Só quando a demanda alterar: `{{vazio (sempre roda) ou padrões, ex.: source/**}}`
- Comando no container:

```text
{{comando exato; em Windows, linhas de cmd com || exit /b 1}}
```

{{Conferência: "executado em {{onde}} em {{data}}: código de saída 0 em {{tempo}}" ou "não executado: {{motivo}}". Arquivos não ignorados que o comando criou: {{nenhum ou lista}}.}}

#### Verificação 2

{{Repita o bloco.}}

## Ambiente de teste (segredos)

{{Se não houver, escreva "Nenhuma variável".}} Adicione no painel cada variável abaixo com o
valor do ambiente de teste (**SEGREDO**: o valor nunca vai para arquivo). As descrições estão
em `.praxis/ambiente-teste.env`.

| Nome da variável | Para que serve | Quem fornece o valor |
|---|---|---|
| `{{NOME}}` | {{descrição}} | {{time ou sistema}} |

## Bases autorizadas

{{Se inaplicável, remova o exemplo com o marcador e explique o motivo. Se houver perfis,
substitua o exemplo pelos dados públicos confirmados. Use um só bloco com o marcador.
Indique se a lista é parcial. Para cada perfil registre finalidade, consumo pelo kit,
responsável pelos valores e teste de identidade. Se o cadastro não foi consultado,
indique quais perfis ainda precisam de confirmação.}}

<!-- praxis:perfis -->
```json
[
  {"id":"erp-teste","name":"ERP_TESTE.fdb","aliases":["ERP_QA"],"env":["DB_HOST","DB_NAME","DB_PASSWORD"]}
]
```

Preencha no painel o identificador estável (`id`), nome público (`name`), apelidos
públicos (`aliases`, um por linha) e nomes das variáveis (`env`). Informe os valores
somente no cofre. A extensão `.fdb` e as maiúsculas não distinguem nomes públicos.
Não envie este bloco isoladamente à API.

## Triagem de cards

{{Só para produto do Azure DevOps cujo time de produto tria cards de um quadro antes de virarem demanda. Se não for o caso, escreva "Não usa" e apague os blocos abaixo.}}

### Triar os cards do quadro deste produto

{{Marcado | Desmarcado}}

### Endereço do quadro ou da consulta do produto

```text
{{https://dev.azure.com/organização/Projeto/_boards/board/t/Time/Backlog%20items?System.State=New}}
```

{{O quadro do time ou da área deste produto: cada card pertence ao primeiro produto que o capturar. Diga quem informou o endereço.}}

### Triagens por dia (limite)

```text
{{30}}
```

### Escrever no Azure DevOps: a decisão no card, a ordem do backlog pelo score e o refinamento aprovado

{{Desmarcado para começar (modo sombra): a triagem só lê o quadro, e o time compara as notas com a triagem manual. Marcado, o Praxis grava no card a tag e o comentário da decisão, a ordem do backlog pelo score e o refinamento aprovado, sem mudar o estado do card.}}

### Campo de ordem do backlog (opcional)

```text
{{vazio: o do processo do time do quadro}}
```

### Critérios

Os pesos somam 100. Sem mudança, valem os quatro padrão da plataforma.

| Critério | Peso (%) | Origem da nota | Campo do card e escala, ou régua do agente | Valor quando o campo está vazio |
|---|---|---|---|---|
| Impacto | 40 | Agente | {{régua padrão, ou a do produto}} | |
| Alcance | 30 | Campo do card | `Custom.Alcance`, percentual de 0 a 100 (limites 20, 40, 60, 80) | 50 |
| Cluster de cliente | 20 | Campo do card | `Custom.Cluster_de_cliente`: low 1, medium 3, high 5 | high |
| Esforço | 10 | Agente, invertido | {{régua padrão, ou a do produto}} | |

{{Confirme com quem administra o processo do Azure DevOps o nome de referência de cada campo. A orientação em texto para o agente fica em `.praxis/triagem.md`.}}

## Quem responde

{{Indique quem responde pelo produto e quem cobre sua ausência, quando confirmado.
Registre qual equipe trata cadastro de bases e qual decide questões de negócio.}}

### Prazo de espera por uma pessoa (dias úteis, 0 desliga)

{{Preserve o atual. No produto novo, mantenha desligado salvo decisão explícita.
Um prazo pode encerrar sem conclusão demandas que aguardam resposta.}}

## Avisos no Google Chat

### Webhook de entrada do espaço (opcional)

**SEGREDO**: cole no painel a URL do webhook de entrada do espaço do Google Chat que deve
receber os avisos deste produto. Em branco, vale o webhook da instalação, se houver.

### Estados que avisam

```text
Todos por padrão. Ao revisar filtros, confira Pré-requisitos ausentes e Revisão de decisão aguardando resposta.
```

## Independência e capacidade

### Padrões de arquivos que o testador pode alterar (um por linha)

```text
{{tests/**}}
```

{{Por que esses padrões, e a conferência: arquivos versionados que casam hoje e caminho de um teste novo testado.}}

### Demandas simultâneas

```text
{{2}}
```

### Limite de ciclos de correção

```text
{{3}}
```

### Tempo limite por etapa (minutos)

```text
{{45}}
```

{{Conta: trabalho do agente + soma dos limites dos gates + snapshot e cópias. Mostre os números usados.}}

### Harness por etapa (Análise de produto, Desenvolvimento, Testes independentes, Homologação)

```text
Sorteio automático nas quatro etapas
```

### Produto ativo

{{Marque depois de preencher a credencial e o ambiente de teste e de conferir os comandos.}}

## Pré-requisitos de infraestrutura

{{O que precisa existir antes da primeira demanda e não depende do repositório: campos do card que a triagem lê, criados no processo do Azure DevOps (quando houver triagem); imagem Docker própria (com o Dockerfile proposto), imagem de VM com toolchain e componentes de terceiros, banco ou serviço de teste acessível, licenças. "Nenhum além da imagem padrão" se for o caso.}}

## JSON de criação

`cadastro-praxis.json`, para `POST /api/v1/products` com uma chave de acesso cujo papel tenha a permissão de produtos.
Preencha no painel a credencial, o ambiente de teste e os perfis de banco após criar
o produto. A API recusa variáveis novas sem valor. O JSON vem com
`"enabled": false`; ative no painel depois de completar os segredos.

```sh
curl -X POST {{URL do Praxis 2}}/api/v1/products -H "Authorization: Bearer <chave de acesso com a permissão de produtos>" -H "Content-Type: application/json" --data-binary @cadastro-praxis.json
```

No PowerShell do Windows, use `curl.exe`. A resposta traz o `id` do produto.
Não use a proposta de criação para atualizar o cadastro existente.

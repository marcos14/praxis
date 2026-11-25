# {{PRODUTO}}: orientação do repositório

{{Uma ou duas frases: o que o produto é, para quem, tecnologia principal e plataforma de execução (Linux em container ou Windows em VM).}}

## Orientação que já existe neste repositório

{{Apague a seção se não houver nada. Um item por fonte, com o caminho a partir da raiz e o que ler. Não copie o conteúdo para cá.}}

- Guia do projeto: `{{CLAUDE.md ou AGENTS.md ou docs/...}}`. Leia {{a visão geral e a parte do módulo em que a demanda toca}}.
- Regras de código: `{{.claude/rules/...}}` ({{assunto de cada pasta ou arquivo}}). Consulte as que se aplicam à mudança.
- {{Outras fontes: docs de arquitetura, guia de contribuição, runbook de build.}}

## Skills do time

{{Apague a seção se o repositório não tem skills fora de `.praxis/skills`.}}
As skills do time ficam em `{{.claude/skills}}`. Elas valem em qualquer harness (Claude Code ou Codex): quando a tarefa corresponder à descrição de uma delas, leia o `SKILL.md` e siga o roteiro, mesmo que o harness não a carregue sozinho.

- `{{nome}}`: {{quando usar, em uma linha}}.
- Não use nas etapas: {{skills de deploy, publicação, commit ou fluxo pessoal}}.

Passos de uma skill que pedem confirmação ou escolha de uma pessoa não se aplicam aqui: {{o que é permitido sem perguntar e o que nunca é feito}}.

## Escopo

{{Repositório pequeno: "Todo o repositório é o produto." Repositório grande: delimite. Exemplo: "O repositório tem N módulos em source/. Trabalhe só na pasta do módulo pedido e nas bibliotecas de que ele depende; não percorra o repositório inteiro. As verificações obrigatórias cobrem {{módulo}}."}}

## Como compilar e testar

- Compilar: `{{comando único, a partir da raiz}}` {{(o mesmo da verificação "Nome do gate")}}.
- Testes automatizados: `{{comando}}`. Ficam em `{{pasta}}`; um teste novo vai em `{{pasta/padrão de nome}}`.
- {{Windows: chame .bat com call, programas da pasta atual com .\, nenhum teste pode abrir janela modal nem esperar tecla.}}
- {{Regras do build tiradas do CI ou do README, com a fonte. Exemplo: "Nunca use /t:Clean nem /t:Rebuild: apagam arquivos .res versionados (azure-pipelines.yml)."}}
- Não versione saída de compilação nem relatórios de teste ({{extensões e pastas reais}}).

## Convenções que valem para todo arquivo

- Codificação e fim de linha: {{regra conferida no levantamento, por tipo de arquivo. Exemplo: ".pas e .dfm: UTF-8 com BOM na maioria, mas há arquivos ISO-8859-1 sem BOM; detecte e preserve a codificação e o fim de linha de cada arquivo que editar, e não reformate o que não faz parte da mudança." Se for uniforme, diga qual é.}}
- {{Idioma de mensagens ao usuário, nomes, outras convenções verificadas no código.}}

## Testes de navegação

{{Apague a seção se o produto não tem interface.}}
{{Windows/VCL: "As suítes ficam em `tests\ui\` e usam o comando `robo` da plataforma. Palavras-chave próprias do produto em `tests\ui\recursos\*.resource`. Antes de abrir o programa: {{preparação real, por exemplo apagar o banco de teste}}."}}
{{Linux/web: "As suítes Playwright ficam em `{{pasta}}`, com `playwright.config.{{ext}}` na raiz. Rode com `navegar executar` da plataforma; a aplicação sobe pelo webServer da configuração."}}

## Ambiente de teste

{{Apague se não houver variáveis.}}
As variáveis descritas em `.praxis/ambiente-teste.env` chegam como variáveis de ambiente. Use-as pelo nome ({{`%NOME%` no cmd, `$NOME` no sh, `process.env.NOME`...}}) e nunca imprima nem copie os valores.

## Banco de dados de teste

{{Apague a seção se o produto não tem banco.}}

- Consultar e aplicar: {{skill ou ferramenta, com o comando conferido}}.
- Base padrão: {{nome do ambiente, sem credencial; a conexão vem das variáveis do ambiente de teste}}.
- Base do pedido: quando o pedido indicar uma base preparada para o caso, ela é a base da demanda em todas as etapas, e o cenário preparado nela é o primeiro teste.
- Permitido para comprovar um critério: {{o que a etapa pode gravar e aplicar na base de teste: procedures, triggers e views alteradas pela demanda, dados de teste}}. Diga nos achados o que aplicou ou gravou e em qual base.
- Nunca: {{bases de produção, e o que mais for proibido}}.
- Critério de aceite que depende do banco só é aprovado com a consulta ou a rotina executada; leitura de código não comprova.

## Pedidos que este produto não atende

{{Apague a seção se não houver. A análise bloqueia estes pedidos para decisão humana, antes do desenvolvimento.}}

- Não atende: {{tipos de pedido, com a fronteira clara. Exemplo: "o que depende de provedor externo: rejeições, layout, inclusão de município".}}
- Atende: {{o que fica do lado de dentro. Exemplo: "correção ou melhoria na rotina que não muda a comunicação com o provedor".}}

## O que é regra de negócio neste produto

RASCUNHO gerado automaticamente a partir do código; precisa de revisão humana antes de valer como critério. Uma correção de defeito que mude regra de negócio deve ser apontada nos achados para decisão humana.

- É regra de negócio: {{cálculos, validações e estados do domínio que o código mostra. Exemplos com caminho: "cálculo de impostos em src/fiscal/", "regras de aprovação de pedido em ...".}}
- Não é regra de negócio: {{texto de mensagem sem efeito, layout, desempenho sem mudança de resultado, refatoração sem mudança de comportamento, testes.}}
- Na dúvida, trate como regra de negócio e registre nos achados.

# Preparação de {{PRODUTO}} para o Orquestrador

Skill preparar-produto, {{data}}, commit {{hash curto}} da branch {{branch}}. Fora do Git
(`.git/info/exclude`). Nada foi commitado.

## O que foi criado

| Arquivo | O que é |
|---|---|
| `.orquestrador/instrucoes.md` | {{resumo}} |
| `.orquestrador/ambiente-teste.env` | {{N variáveis, só nomes}} |
| `.orquestrador/skills/{{nome}}/` | {{origem: nova, ou cópia de .claude/skills/x}} |
| `cadastro-orquestrador.md` | Textos do cadastro, campo a campo (fora do Git) |
| `cadastro-orquestrador.json` | JSON para POST /api/v1/products, sem segredos (fora do Git) |
| `preparacao-orquestrador.md` | Este relatório (fora do Git) |
| `.git/info/exclude` | Acrescentados os três arquivos de proposta |

Tire da tabela as linhas do que não foi criado (por exemplo, `ambiente-teste.env` quando
não há variáveis).

Orientação existente vinculada (não copiada): {{lista de caminhos}}.
Skills existentes não levadas e por quê: {{lista}}.

## O que foi conferido

| Item | Como | Resultado |
|---|---|---|
| Comando de build | {{executado onde, versão do toolchain}} | {{código de saída, tempo, arquivos não ignorados criados}} |
| Comando de testes | {{...}} | {{...}} |
| Codificação e fim de linha | {{levantamento + arquivos abertos}} | {{regra registrada}} |
| Padrões de teste | {{conferir.mjs, caminhos testados}} | {{...}} |
| Pasta .orquestrador | {{conferir.mjs}} | {{0 erros}} |

## O que você precisa fazer

1. Revisar e commitar `.orquestrador/` (por PR) e fazer o merge na branch de origem e na de
   destino do produto antes da primeira demanda: a plataforma lê a pasta do commit, e testes
   e homologação leem a da branch de destino.
2. Revisar a seção "O que é regra de negócio" do `instrucoes.md` (rascunho).
3. Cadastrar o produto no painel com `cadastro-orquestrador.md`, ou pela API com
   `cadastro-orquestrador.json`.
4. Preencher no painel: a credencial Git e de PR/MR e os valores do ambiente de teste
   ({{nomes}}).
5. {{Infraestrutura: imagem Docker própria ou imagem de VM com {{componentes}}; banco ou serviço de teste.}}
6. Marcar "Produto ativo" e abrir uma demanda pequena para validar o cadastro.

## Propostas que precisam da sua aprovação

Nada abaixo foi aplicado. Cada item tem o motivo e a mudança exata.

### {{1. .gitignore}}

Motivo: {{por exemplo: "o comando de testes cria coverage/, que não está ignorado: o gate reprovaria com 'Verificações alteraram arquivos versionáveis' e o testador teria a etapa recusada"}}.

```diff
{{linhas}}
```

### {{2. Comando único de build e testes / projeto de testes de console / CI / imagem própria}}

{{motivo e conteúdo}}

## Em aberto

- {{decisões que dependem de pessoas: escopo, módulo, ambiente de teste, imagem}}

## Não foi possível verificar

- {{o que não rodou e por quê: "build Delphi não executado: esta máquina não tem o RAD Studio"; tempos estimados sem medição; etc.}}

# Preparação de {{PRODUTO}} para o Praxis 2

Skill preparar-produto, {{data}}, commit {{hash curto}} da branch {{branch}}. Fora do Git
(`.git/info/exclude`). Nada foi commitado.

Modo {{novo ou atualizar}}. Escopo {{módulos e rotinas}}. Cadastro {{fonte e data ou não consultado}}.

## Diagnóstico de maturidade

{{Manter o marcador e as oito linhas. Preencher cada célula conforme diagnostico.md.}}

<!-- praxis:maturidade -->
| Eixo | Estado | Evidência | Impacto | Próxima ação e responsável |
|---|---|---|---|---|
| repositorio | {{estado}} | {{commit e branches}} | {{impacto}} | {{ação}} |
| ambiente | {{estado}} | {{imagem e duração}} | {{impacto}} | {{ação}} |
| bases | {{estado}} | {{perfil e cenário}} | {{impacto}} | {{ação}} |
| insumos | {{estado}} | {{origem e verificação}} | {{impacto}} | {{ação}} |
| testes | {{estado}} | {{casos e resultados}} | {{impacto}} | {{ação}} |
| homologacao | {{estado}} | {{rotina e gates}} | {{impacto}} | {{ação}} |
| dependencias | {{estado}} | {{recurso e disponibilidade}} | {{impacto}} | {{ação}} |
| cadastro | {{estado}} | {{conferência no painel}} | {{impacto}} | {{ação}} |

{{Resumo do estado e eixos verificados/aplicáveis. Comparar com o diagnóstico anterior quando disponível.}}

## Prioridades e validação

| Prioridade | Produto, plataforma ou dependência externa | Evidência e impacto | Correção proposta | Como validar e quem valida |
|---|---|---|---|---|
| {{ordem}} | {{origem}} | {{frequência e caso}} | {{ação}} | {{teste e responsável}} |

{{Piloto, dados necessários, resultado esperado, sinal de falha e evidência a conferir.}}

## O que foi criado, alterado e preservado

| Arquivo | O que é |
|---|---|
| `.praxis/instrucoes.md` | {{resumo}} |
| `.praxis/ambiente-teste.env` | {{N variáveis, só nomes}} |
| `.praxis/triagem.md` | {{Orientação da triagem de cards; a parte de negócio é rascunho}} |
| `.praxis/alcance.md` | {{O que fica fora do alcance do Praxis neste produto; só quando a recusa na análise vai ser ligada}} |
| `.praxis/skills/{{nome}}/` | {{origem: nova, ou cópia de .claude/skills/x}} |
| `cadastro-praxis.md` | Textos do cadastro, campo a campo (fora do Git) |
| `cadastro-praxis.json` | JSON para POST /api/v1/products, sem segredos (fora do Git) |
| `preparacao-praxis.md` | Este relatório (fora do Git) |
| `.git/info/exclude` | Acrescentados os três arquivos de proposta |

Tire da tabela as linhas do que não foi criado (por exemplo, `ambiente-teste.env` quando
não há variáveis, `triagem.md` quando o produto não usa a triagem de cards).

Orientação existente vinculada (não copiada): {{lista de caminhos}}.
Skills existentes não levadas e por quê: {{lista}}.

## O que foi conferido

| Item | Como | Resultado |
|---|---|---|
| Comando de build | {{executado onde, versão do toolchain}} | {{código de saída, tempo, arquivos não ignorados criados}} |
| Comando de testes | {{...}} | {{...}} |
| Codificação e fim de linha | {{levantamento + arquivos abertos}} | {{regra registrada}} |
| Padrões de teste | {{conferir.mjs, caminhos testados}} | {{...}} |
| Pasta .praxis | {{conferir.mjs}} | {{0 erros}} |
| Triagem de cards | {{conferir.mjs: critérios e endereço do quadro; quem informou o quadro e os campos}} | {{pesos somam 100; campos a criar}} |

## O que você precisa fazer

{{Adapte à situação real. Em atualização, retire as instruções de criação e ativação.
Liste somente as diferenças do cadastro, a revisão do kit e a verificação nos cards existentes.}}

1. Revisar e commitar `.praxis/` (por PR) e fazer o merge na branch de origem e na de
   destino do produto antes da primeira demanda: a plataforma lê a pasta do commit, e testes
   e homologação leem a da branch de destino.
2. Revisar a seção "O que é regra de negócio" do `instrucoes.md` (rascunho).
3. Cadastrar o produto no painel com `cadastro-praxis.md`, ou pela API com
   `cadastro-praxis.json`.
4. Preencher no painel: a credencial Git e de PR/MR e os valores do ambiente de teste
   ({{nomes}}).
5. {{Triagem de cards, se usada: criar no processo do Azure DevOps os campos {{nomes de referência}}; dar ao token Work Items (leitura, e escrita quando ligar a escrita no quadro); revisar `.praxis/triagem.md` com o time de produto; ligar a triagem com a escrita no quadro desligada e comparar as notas com a triagem manual antes de ligá-la. Tire este item se o produto não usa.}}
6. {{Infraestrutura: imagem Docker própria ou imagem de VM com {{componentes}}; banco ou serviço de teste.}}
7. Marcar "Produto ativo" e abrir uma demanda pequena para validar o cadastro.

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

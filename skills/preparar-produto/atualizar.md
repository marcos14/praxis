# Atualizar produto existente

O objetivo é produzir uma revisão incremental, inclusive quando só há acesso ao
repositório. A etapa seguinte é uma conferência humana no painel.

## Antes de editar

1. Identifique o produto, o escopo e as branches de origem e destino. Confira o estado
   local com `git status --porcelain` e as diferenças locais em `.praxis`. Verifique
   a pasta nas referências Git disponíveis, incluindo a de destino. A falta de uma
   referência local deixa a comparação pendente. Se o histórico mostrar remoção
   intencional ou a pasta tiver sido apagada localmente, não a recrie automaticamente.
2. Inventarie as seções, skills, regras aprovadas, variáveis por nome, comandos, testes,
   triagem, fontes e exceções que o time personalizou. Preserve alterações locais e
   arquivos extras. Se houver links simbólicos, arquivos de proposta versionados ou
   segredos em material anterior, não siga links nem replique conteúdo sensível.
   Registre a pendência pelo caminho e mantenha o trabalho independente.
3. Separe o que veio do Git, da proposta local e de uma consulta ou exportação pública
   autorizada do cadastro. Se houver dados do painel, confirme a identidade do produto
   pelo repositório e pelas branches antes de comparar. Se faltarem, marque o cadastro
   como pendente de conferência. Uma proposta antiga não comprova o estado do servidor.

## Aplique os passos comuns como revisão

- Compare cada requisito dos passos 2 a 7 com a configuração encontrada. Mantenha escolhas
  atuais de plataforma, módulos, triagem, escrita no quadro, fontes, permissões, limites,
  responsáveis, confiança, harnesses e verificações. Proponha ajustes só com motivo,
  evidência e impacto. Não substitua uma regra aprovada pelo rascunho dos modelos.
- Edite em `.praxis` apenas trechos incompatíveis ou ausentes. Preserve codificação,
  convenções, notas e adaptações locais de skills copiadas. Se houver conflito de
  intenções, registre a alternativa e a decisão necessária. Não remova arquivos por
  estarem fora do modelo. Não sobrescreva uma edição paralela.
- No passo 8, atualize `cadastro-praxis.md` por seção, preservando anotações úteis.
  Quando faltar, crie apenas a proposta de mudanças. Marque explicitamente que se
  refere a produto existente. Use uma linha por diferença.

| Campo ou arquivo | Atual e fonte | Proposto | Impacto e motivo | Quem aplica | Como verificar |
|---|---|---|---|---|---|
| {{campo}} | {{valor público ou desconhecido}} | {{mudança mínima}} | {{risco}} | {{papel}} | {{teste}} |

- Não gere, substitua nem envie JSON de criação durante a atualização. Um
  `cadastro-praxis.json` antigo permanece como histórico local. Não o use como PUT ou
  como fonte de segredos. Passe `--modo atualizar` ao `conferir.mjs` para desconsiderar
  o JSON de criação. Sua ausência é normal neste modo. Identifique no Markdown os
  perfis mantidos, propostos e os que ainda precisam de confirmação. Nunca deduza
  exclusões a partir de uma lista incompleta.
- Registre em `preparacao-praxis.md` o diagnóstico anterior e o atual quando houver
  evidências comparáveis. Preserve notas humanas. Atualize as seções existentes sem
  acumular tabelas ou duplicar entradas em `info/exclude`. Se nada mudou, informe
  isso sem regravar arquivos só para trocar data ou ordem.

## Valide a atualização

Confira o diff, os arquivos novos e os três arquivos locais ignorados. Compare as
personalizações com o inventário inicial. Liste separadamente o que depende de merge
em cada branch, o que o administrador precisa conferir no painel e o que continua
congelado nas demandas antigas. Para uma pendência de base ou arquivo, recomende
`Conferir novamente` em um card piloto depois de corrigir o requisito. Peça evidência
do perfil e do cenário efetivos. Não prometa a retomada dos demais cards.

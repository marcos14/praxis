# Orientação da triagem de cards de {{PRODUTO}}

<!-- Lido só pela triagem de cards do Praxis 2: as etapas de uma demanda não recebem este
arquivo. Orienta as notas e a busca por alternativa. Não muda critérios, pesos nem o
formato da resposta, que ficam no cadastro do produto. Mantenha curto: o prompt leva até
16 KB. Lido da branch de destino. Apague este comentário e os marcadores ao preencher. -->

## O que este produto faz e para quem

{{Duas ou três frases: quem usa, para quê, como é o dia a dia. Fonte: README e telas.}}

## Onde fica cada coisa

{{Mapa curto dos módulos, para a triagem achar o que já existe. Só caminhos conferidos com git ls-files.}}

| Assunto | Onde está no código | Onde aparece para o usuário |
|---|---|---|
| {{Relatórios de vendas}} | {{src/vendas/relatorios/}} | {{Menu Vendas > Relatórios}} |

## O que conta como alternativa satisfatória

RASCUNHO: revisar com o time de produto.

- Conta: {{a função existe, está em uso e resolve o pedido com poucos passos a mais.}}
- Não conta: {{exportar e tratar fora do sistema; função desligada por configuração na maioria dos clientes; caminho que exige suporte.}}

## Impacto (nota de 1 a 5)

RASCUNHO: revisar com o time de produto.

- 5: {{obrigação legal, perda financeira ou operação parada.}}
- 3: {{melhora um fluxo que os usuários fazem toda semana.}}
- 1: {{conveniência ou acabamento.}}

## Esforço (nota de 1 a 5)

{{O que encarece uma mudança neste produto, conferido no código: módulos que atravessam produtos, mudança de dados, integrações com terceiros, telas sem teste automatizado.}}

## O que costuma envolver outro produto

{{Pedidos que normalmente exigem mudança em outro produto cadastrado, citado pelo slug com @ (por exemplo @api-vendas), para a triagem apontar em produtos impactados. "Nenhum" se não houver.}}

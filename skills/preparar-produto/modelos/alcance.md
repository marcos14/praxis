# O que fica fora do alcance do Praxis em {{PRODUTO}}

<!-- Lido só pela análise de uma demanda do Praxis 2, e só quando o cadastro do produto liga
"A análise pode recusar o pedido que está fora do alcance do Praxis". Diz, em palavras, o que
a plataforma não consegue desenvolver ou testar neste produto. Não encerra nada sozinho: a
análise decide pedido a pedido, e só recusa quando o centro do pedido depende do que está
aqui. Mantenha curto: o prompt leva até 16 KB. Lido do commit da etapa. Apague este
comentário e os marcadores ao preencher. -->

## Fica fora

RASCUNHO: revisar com quem conhece o ambiente de teste.

{{Uma linha por assunto, com o motivo. Só o que de fato não há como exercitar no ambiente de teste.}}

- {{Assunto que depende de certificado digital do cliente}}: {{o ambiente de teste não tem certificado, e a rotina só responde com um.}}
- {{Assunto que depende de um serviço externo}}: {{não há ambiente de homologação alcançável daqui.}}
- {{Assunto que depende de equipamento}}: {{não há emulador.}}

## Parece ficar fora, e não fica

{{O que tem como desenvolver e testar aqui, apesar de parecer que não: rotina com emulador, serviço com ambiente de homologação descrito no instrucoes.md, regra fiscal que é só cálculo.}}

- {{Cálculo de imposto}}: {{é regra no código, com teste automatizado; a legislação a análise consulta.}}
- {{Impressão}}: {{o instrucoes.md descreve o emulador.}}

## Como reconhecer no código

{{Caminhos conferidos com git ls-files das rotinas que ficam fora, para a análise não precisar adivinhar.}}

| Assunto | Onde está no código |
|---|---|
| {{Transmissão de documento fiscal de serviço}} | {{src/fiscal/servico/}} |

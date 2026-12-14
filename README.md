# Praxis 2

O Praxis 2 recebe demandas de produto, pela web ou pela API, e as conduz com um time de
agentes de IA (Claude Code e Codex) até um pull request pronto para revisão: análise,
desenvolvimento, testes independentes, verificações automáticas e homologação. Cada etapa roda
numa sessão nova, numa máquina descartável (container Docker para produtos Linux, VM Windows
para produtos como Delphi). **O merge é sempre de uma pessoa: o sistema nunca faz merge
automático.**

É para equipes que querem tirar do caminho o trabalho repetitivo de correções e melhorias
pequenas e médias sem abrir mão do controle: quem pede escreve em linguagem de negócio,
acompanha cada etapa no painel e decide nos pontos que importam (aprovar uma proposta, aceitar
uma mudança de regra, fazer o merge).

Feito em Go, com banco SQLite e painel web embutido num único binário. É uma prova de conceito
em uso: veja [Segurança e limites](#segurança-e-limites) antes de expor a uma rede.

## Como uma demanda anda

Quem pede informa o produto, o tipo (correção, melhoria ou teste), o que precisa mudar e os critérios
de aceite. Pode anexar um zip com material de apoio (logs, prints, exemplos), criar a demanda
em espera ou marcá-la como prioridade. A partir daí o fluxo é este:

| Etapa | Quem faz | O que acontece |
|---|---|---|
| Análise de produto | um agente | Lê o pedido e o código, registra o plano (em fases, quando o trabalho pede) e as suposições. Numa melhoria, escreve a proposta para um humano aprovar. |
| Aprovação da proposta | **uma pessoa** | Só em melhorias: aprova, ou devolve dizendo o que faltou (texto e prints). |
| Desenvolvimento | outro agente | Implementa e testa. Com várias fases, delega cada uma a um subagente e integra o resultado. |
| Testes independentes | um terceiro agente | Recebe só o pedido (e a proposta aprovada), nunca a conversa ou as justificativas de quem desenvolveu. Pode acrescentar testes. |
| Verificações automáticas | a plataforma | Roda os comandos obrigatórios do produto (build, testes, navegação) no commit final. |
| Homologação | outro agente, sessão nova | Confere pedido, código e diff sem as conclusões do desenvolvedor. |
| Pull request | a plataforma | Faz push só da branch da demanda e abre o PR/MR no GitHub, GitLab ou Azure DevOps. |
| Merge | **uma pessoa** | No provedor, como qualquer outro PR. |

Desenvolvedor, testador e homologador são sempre identidades diferentes. A plataforma sorteia
primeiro entre as ferramentas (Claude Code ou Codex) e depois entre as contas cadastradas, e
espera quando não há uma combinação independente disponível. Reprovação nos testes, nas
verificações ou na homologação devolve a demanda ao desenvolvimento com os achados, até o
limite de ciclos do produto. Falta de agente, credencial, teste ou evidência fica explícita na
demanda: nunca conta como aprovação.

### Correção ou melhoria

O tipo é obrigatório porque os dois caminhos são diferentes:

- **Correção (bug)** restaura um comportamento errado sem mudar regra de negócio e segue sem
  esperar ninguém, porque o volume não comporta uma pessoa validando cada uma. Mas mudar regra
  sem validação humana nunca é aceito: a análise declara se a correção muda alguma regra, de
  onde vem a regra atual e o que mudaria; a homologação olha o diff real e responde de novo.
  "Sim" ou dúvida bloqueia a demanda, com o impacto à vista, e uma pessoa decide: aceita a
  mudança, converte a correção em melhoria ou cancela. O texto do PR leva essas declarações e
  decisões, para quem faz o merge ver a justificativa sem abrir o painel.
- **Melhoria** muda ou acrescenta comportamento. A análise entrega uma proposta em linguagem de
  negócio (entendimento do pedido, o que será feito, impactos, rotinas e telas afetadas,
  critérios de aceite) e a demanda espera. Aprovada, a proposta passa a fazer parte do pedido:
  desenvolvimento, testes e homologação trabalham sobre ela. Devolvida, volta à análise, de
  preferência com o mesmo analista, que responde a cada ponto.
- **Teste** é para o card que uma pessoa já desenvolveu, numa branch dela, e só precisa ser
  testado. A demanda informa essa branch e tem uma etapa só: o testador confere se o que mudou
  está coberto por testes, escreve os que faltam e roda tudo que cabe, e as verificações do
  produto rodam em seguida. Aprovado, os testes criados vão para a própria branch do card (sem
  force e sem PR). Reprovado, a demanda para; a pessoa corrige na branch e retoma.

### Proposta visual

Uma melhoria pode pedir, na criação ou numa devolução, que a proposta venha com as telas novas
ou alteradas. A tela mostrada é a **tela real do produto**, nunca um esboço: num produto web, a
análise sobe a aplicação numa cópia de rascunho e captura no navegador; num produto Delphi,
monta o formulário numa cópia, compila na VM e captura com o robô de testes. Cada tela vem com
"Antes" e "Depois" lado a lado e marcações numeradas ligadas aos impactos da proposta. Depois
da aprovação, a homologação abre cada tela no produto entregue e compara com a aprovada. Como
consome mais tokens, só é feita quando pedida.

## O que se vê no painel

Toda tela responde a duas perguntas: com quem está a vez e qual é o próximo passo. Cada
demanda está numa de cinco situações, com o mesmo nome e a mesma cor no quadro, na lista e na
página: **Sua vez** (uma pessoa decide), **Em execução**, espera (com o nome de cada uma: na
fila, aguardando agente, pausada; as encerradas também ficam nesta), **Parada** (precisa de
alguém para destravar) e **PR aberto**. As etapas têm um nome só em todo o painel: Análise,
Desenvolvimento, Testes, Homologação e Pull request.

### Sua vez, Quadro e Demandas

![Quadro com a faixa Sua vez no topo (uma demanda parada no limite de ciclos com o botão Ver defeitos, uma proposta aguardando aprovação com Ler proposta e uma correção bloqueada por regra de negócio com Decidir) e, abaixo, as raias Análise, Desenvolvimento, Testes, Homologação e Pull request, com demandas em execução, na fila e com PR aberto; dados de exemplo](docs/img/quadro.png)

*Quadro: a faixa Sua vez com o que espera uma pessoa e uma raia por etapa (dados de exemplo
do ambiente local).*

A página inicial, **Sua vez**, é a fila do que espera uma pessoa, da espera mais longa para a
mais curta: em "Decidir", proposta para aprovar, mudança de regra para aceitar, demanda ligada
ou problema preexistente para decidir e impasse entre etapas; em "Paradas", limite de ciclos,
falha, publicação que falhou, falta de conta de agente e produto inativo. O botão de cada linha
abre a decisão por cima da tela; depois de confirmar, "Próxima da fila" abre a seguinte. O menu
mostra quantas demandas esperam, e "Seguem sozinhas" conta as que estão em execução, na fila
ou com PR aberto.

O **Quadro** mostra a mesma faixa "Sua vez" no topo e, abaixo, uma raia por etapa, com cada
demanda uma vez só, separada em "Em execução", "Na fila" e "Falta o merge". A raia e a
situação são calculadas pela plataforma; não há arrastar e soltar, porque quem move as
demandas é o motor. O que espera uma pessoa, inclusive uma demanda parada, fica na faixa, e
não na raia. Cada card mostra o número, o produto, o título, marcas como **Melhoria**,
**Prioridade**, **Pausada** e **Anexo** e uma linha com quem está com ela e há quanto tempo,
ou o que falta. O card abre a página da demanda.

A lista **Demandas** traz as mesmas demandas em tabela, com abas por situação (Sua vez, Em
execução, Na fila, PR aberto, Encerradas e Todas), busca por título ou número, filtro por
produto e 25 por página. A **Visão geral** resume os mesmos números, cada um levando à aba da
lista.

### Uma demanda por dentro

![Página de uma correção parada nos testes por um problema anterior a ela: a faixa do próximo passo "Decidir 1 problema preexistente" com o botão Decidir agora, a trilha das cinco etapas com Análise e Desenvolvimento concluídas e Testes esperando uma pessoa, as abas Agora, Pedido e proposta, Execuções, Histórico e Anexos e, na aba Agora, o problema inteiro à esquerda e as opções Ignorar e focar no objetivo e Resolver nesta demanda à direita, nenhuma marcada; dados de exemplo](docs/img/demanda.png)

*Uma correção à espera de uma decisão sobre um problema preexistente (dados de exemplo do
ambiente local).*

A página da demanda começa pelo **próximo passo**: com quem está a vez, o que falta e o botão
da ação principal, numa faixa que fica no topo ao rolar. Abaixo vêm a trilha das cinco etapas,
com o que cada uma fez, e cinco abas com endereço próprio:

- **Agora:** a decisão, quando é a vez de uma pessoa, com a evidência inteira ao lado das
  opções; nenhuma opção vem marcada, o botão só confirma depois da escolha e uma frase diz o
  que acontece em seguida. Também o motivo de uma parada, a execução em andamento (ao vivo)
  ou a última, e os dados da demanda.
- **Pedido e proposta:** o pedido original (que não muda depois que um agente assume), a
  proposta e suas versões, quem aprovou, o histórico de devoluções, a regra de negócio de uma
  correção, a demanda ligada, os problemas preexistentes e as fontes de consulta.
- **Execuções:** o parecer de cada etapa em cada ciclo.
- **Histórico:** abre nas decisões e falhas; "Tudo" mostra cada registro.
- **Anexos:** o zip do pedido e as imagens enviadas nas devoluções.

As ações que não são o próximo passo (priorizar, pausar, editar o pedido no Backlog, orientar
e retomar, mover o card, cancelar e outras) ficam em **Mais ações**. Uma ação destrutiva ou
irreversível pede confirmação numa janela que nomeia a demanda e diz a consequência.

![Bloco Proposta visual com a tela Cadastro de clientes em Antes e Depois, duas marcações numeradas e, abaixo, as duas devoluções com o texto de quem pediu e os prints anexados](docs/img/proposta-visual.png)

*Proposta visual: a tela real antes e depois, as marcações ligadas aos impactos e as devoluções
com prints.*

![Seção Execuções e evidências com os pareceres aprovados de homologação, testes independentes e desenvolvimento, e a linha do tempo da demanda ao lado](docs/img/demanda-pareceres.png)

*Pareceres de cada etapa, com evidências e verificações, e a linha do tempo completa (produto
Livros, em Delphi).*

Cada etapa deixa um parecer com o veredito, o resumo, as evidências e o commit avaliado, além
dos arquivos e prints da execução. Os achados aparecem por tipo (Defeito, Preexistente,
Observação), com a contagem antes, e a saída de ferramentas citada no parecer vem recolhida,
sem nada descartado. O Histórico registra tudo em ordem: etapas, verificações, devoluções,
ações humanas com o nome de quem agiu e erros.

### Acompanhar o trabalho ao vivo

A página **Equipe** mostra um cartão por conta de agente: quem está trabalhando, em qual demanda e
etapa, há quanto tempo e a ação atual ("executou dcc32", "editou src/Livros.Model.pas").
Abrir um cartão, ou uma execução na página da demanda, mostra a atividade passo a passo,
atualizada a cada 2 segundos, para Claude Code e Codex no mesmo formato. Quando o
desenvolvedor delega fases a subagentes, as ações aparecem agrupadas por fase.

![Janela Atividade da execução de uma etapa de desenvolvimento no Claude Code: comandos executados, arquivos lidos, mensagens do agente e a conclusão aprovada](docs/img/atividade-da-execucao.png)

*Atividade de uma etapa de desenvolvimento numa VM Windows: comandos, leituras, mensagens e a
conclusão.*

Enquanto uma etapa ou verificação roda, o botão **Ver tela** mostra a área de trabalho da VM
Windows, ou o navegador dos testes de navegação num produto web, ao vivo e **só para
assistir**: teclado e mouse de quem assiste nunca chegam à máquina. Os prints que os agentes e
o robô de testes tiram ficam na execução, em "Imagens da execução".

![Imagem de uma execução de testes: área de trabalho do Windows da VM com a aplicação Cadastro de Livros aberta, mostrando dois livros na lista](docs/img/tela-da-vm.png)

*Print tirado pelo robô de testes dentro da VM descartável, durante os testes independentes de
uma demanda do produto Livros.*

### Produtos, agentes, integrações e usuários

![Formulário Configurar produto na seção Ambiente e verificações obrigatórias: plataforma Linux (container), imagem Docker de execução, instruções do produto e a primeira verificação obrigatória](docs/img/produto.png)

*Cadastro de um produto: plataforma de execução, imagem, instruções e verificações
obrigatórias.*

Na administração ficam o cadastro dos **produtos** (repositório, branches, provedor de PR,
plataforma, verificações obrigatórias, limites e avisos), das **contas de agente** (Claude Code
por token da assinatura ou chave de API; Codex pela sessão de login ou chave de API) e das
**integrações** (chaves de acesso para os sistemas que usam a API). Credenciais são só
escritas: o painel e a API nunca as devolvem.

![Página Usuários e papéis: lista de usuários com e-mail, papel, situação e último acesso, e a lista de papéis com as permissões de cada um](docs/img/usuarios.png)

*Usuários e papéis (dados de exemplo): cada pessoa tem um papel, e o papel reúne as
permissões.*

Cada pessoa entra com e-mail e senha e só vê e faz o que as permissões do papel dela
liberam: gerenciar usuários, produtos, agentes ou chaves; abrir, conduzir ou decidir
demandas; assistir à tela. Há quatro papéis prontos (Administrador, Gestor, Solicitante e
Leitor) e é possível criar outros marcando as permissões. Ninguém concede uma permissão que
não tem.

Quando uma demanda passa a esperar uma pessoa (proposta para aprovar, correção bloqueada,
limite de ciclos, falha ou PR aberto), o Praxis 2 pode avisar um espaço do Google Chat, com o
motivo e o link da demanda.

## Produtos Linux e Windows

- **Linux (container):** cada etapa e cada verificação rodam num container Docker novo, a
  partir de uma imagem com Node, Go, Python e Chromium (ou uma imagem própria do produto). Para
  testes de navegação em produtos web, a plataforma traz o comando `navegar`, que roda as
  suítes Playwright do produto e guarda prints e relatórios como evidência.
- **Windows (VM descartável):** para código que só compila e testa no Windows, como Delphi.
  Cada demanda usa uma VM, ligada a partir de uma imagem pronta (com a ferramenta de build
  instalada): as etapas e as verificações rodam nela, uma depois da outra, e a VM é
  destruída quando a demanda para ou abre o PR. A plataforma traz o robô de testes
  de interface `robo`, que abre o programa, preenche campos, lê mensagens e tira prints.

Nos dois casos a máquina da etapa recebe uma cópia do código sem histórico e não recebe a
credencial Git, o banco do controlador nem o acesso ao Docker. Só o controlador cria commits,
faz push e abre o PR.

## O que fica no repositório do produto

A regra é: **o que orienta fica no repositório do produto; o que fiscaliza e o que é segredo
fica na plataforma.** Na pasta `.praxis` do repositório ficam as instruções para os agentes
(`instrucoes.md`), skills com roteiros e scripts e a descrição das variáveis do ambiente de
teste (só os nomes). Assim a orientação é versionada com o código e revisada no PR. No cadastro
do produto ficam as verificações obrigatórias, os limites e os valores secretos do ambiente de
teste, guardados no cofre.

Para que quem desenvolve não influencie quem fiscaliza, análise e desenvolvimento seguem a
pasta do commit em que trabalham, enquanto testes e homologação seguem a versão da branch de
destino: uma mudança na pasta só passa a orientar a fiscalização depois do merge.

A skill [preparar-produto](skills/preparar-produto/SKILL.md) prepara um produto novo ou
atualiza uma integração existente preservando as personalizações. Nos dois modos, gera
um diagnóstico de maturidade com evidências e ações para o repositório, o ambiente de
testes e o painel. As mudanças no servidor ficam a cargo de quem administra o produto.

## Segurança e limites

- Segredos (credenciais das contas, credencial Git, ambiente de teste, webhook de avisos) ficam
  criptografados no cofre, nunca voltam pela API, não vão no prompt dos agentes e são
  mascarados nos registros.
- O merge é sempre humano, inclusive nas correções. Publicar exige verificações e pareceres
  aprovados sobre o mesmo commit.
- Isolamento reduz o compartilhamento de contexto entre agentes, mas não promete ausência de
  viés nem código sem defeitos: a qualidade também depende dos testes do produto e da
  proteção de branch no provedor.
- É uma prova de conceito: um controlador por instalação, sem alta disponibilidade, sem SSO e
  com permissões globais (um papel vale para todos os produtos). O controlador não faz TLS: no
  Windows de desenvolvimento escuta só no endereço local, e no servidor Linux o script de
  produção o publica na rede interna em HTTP; para qualquer outra rede, use um proxy com HTTPS. A
  tela ao vivo pode mostrar dados do ambiente de teste a quem tem a permissão de assistir. As VMs Windows usam a
  senha fixa da imagem, alcançável só a partir do host. O controlador controla o Docker do
  host: rode-o numa máquina dedicada.

Detalhes e pendências em [docs/ARQUITETURA.md](docs/ARQUITETURA.md).

## Começar

### No Windows, para desenvolvimento

Requisito: Docker Desktop com containers Linux. Na pasta do projeto:

~~~powershell
.\scripts\start.ps1
~~~

O script cria o `.env` (sem sobrescrever um existente), constrói as imagens e sobe o
controlador. Abra **http://localhost:8095**, escolha "Entrar com chave de acesso"
e use a chave inicial, que fica em
`data/bootstrap-token.txt`. Para acompanhar e parar:

~~~powershell
docker compose ps
docker compose logs -f controller
docker compose stop controller
~~~

Depois, cadastre um produto, pelo menos três contas de agente (para haver identidades
independentes nas etapas) e abra a primeira demanda. O passo a passo, a autenticação das
contas e o desenvolvimento nativo com Go estão na [referência](docs/REFERENCIA.md#iniciar-no-windows).

### Em servidor Linux

O guia [PRODUCAO.md](PRODUCAO.md) cobre o servidor Ubuntu: preparar a máquina, subir o
controlador, criar as imagens de VM Windows, a configuração inicial e o uso da skill
`preparar-produto`.

## Documentação

| Documento | Para quê |
|---|---|
| [PRODUCAO.md](PRODUCAO.md) | Instalar e operar em servidor Linux, passo a passo. |
| [docs/REFERENCIA.md](docs/REFERENCIA.md) | Manual de referência: contas, fluxo em detalhe, quadro, avisos, `.praxis`, verificações, produtos Windows, API, variáveis, operação e testes. |
| [docs/ARQUITETURA.md](docs/ARQUITETURA.md) | Como o sistema é construído, decisões, isolamento e pendências de segurança. |
| [docs/VALIDACAO.md](docs/VALIDACAO.md) | O que foi testado de verdade, com resultados e limites. |
| [AGENTS.md](AGENTS.md) | Regras, invariantes e decisões para quem desenvolve o Praxis 2 (pessoas e agentes). |
| [skills/preparar-produto](skills/preparar-produto/SKILL.md) | Skill que prepara um repositório para virar produto. |

## Autoria

Projeto de código aberto de Marcos Agnes ([github.com/marcos14/praxis](https://github.com/marcos14/praxis)),
criado em parceria com a Junsoft.

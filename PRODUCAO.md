# Praxis 2 em produção

Guia prático para pôr o Praxis 2 para rodar num servidor Linux e deixá-lo pronto para
receber demandas. Só o necessário, na ordem em que se faz:

1. [O servidor](#1-o-servidor)
2. [Preparar o sistema](#2-preparar-o-sistema)
3. [Subir o Praxis](#3-subir-o-praxis)
4. [Imagens de VM Windows](#4-imagens-de-vm-windows) (só para produtos Windows, como Delphi)
5. [Configuração inicial no painel](#5-configuração-inicial-no-painel)
6. [Preparar o repositório de um produto](#6-preparar-o-repositório-de-um-produto)
7. [Operação do dia a dia](#7-operação-do-dia-a-dia)
8. [Problemas comuns](#8-problemas-comuns)

O que o projeto é e como trabalha está no [README](README.md). O detalhe de cada recurso
está na [referência](docs/REFERENCIA.md).

## 1. O servidor

- **Ubuntu Server 26.04 LTS, 64 bits (amd64)**, numa máquina dedicada. O controlador comanda
  o Docker do servidor, então quem administra o Praxis administra a máquina.
- **Virtualização ligada**, se houver produto Windows: na BIOS (Intel VT-x ou AMD-V) ou, se
  o servidor for uma VM, virtualização aninhada habilitada no hipervisor. Produtos Linux
  não precisam disso.
- **Memória e processador.** O Praxis conduz até quatro demandas ao mesmo tempo. Cada etapa
  em container usa até 4 GB e 2 processadores. Cada VM Windows usa o que a imagem pede (a
  imagem Delphi deste guia: 6 GB e 4 processadores) e por padrão sobem até duas ao mesmo
  tempo, contando a que fica ligada à espera da próxima demanda (`PRAXIS_VM_WARM`). Para dois produtos Windows e alguns Linux em paralelo, pense em 32 GB e 8
  processadores ou mais.
- **Disco.** Reserve 100 GB ou mais para `/srv/praxis`. Uma imagem Windows com Delphi ocupa
  cerca de 22 GB, o pacote dela ocupa outro tanto enquanto é instalado, e os registros das
  execuções se acumulam.
- **Rede.** Saída para a internet (imagens Docker, Claude, Codex e o provedor Git). Entrada
  só na porta do painel (8095), a partir da rede interna.

## 2. Preparar o sistema

Entre no servidor com um usuário que tenha `sudo` e baixe o projeto:

~~~bash
sudo apt-get update && sudo apt-get install -y git
sudo mkdir -p /opt/praxis && sudo chown "$USER": /opt/praxis
git clone -b praxis_v2 git@github.com:marcos14/praxis.git /opt/praxis
cd /opt/praxis
~~~

Troque a branch se a versão publicada estiver em outra. Depois, prepare o sistema:

~~~bash
sudo ./scripts/preparar-ubuntu.sh
~~~

O script pode ser executado de novo a qualquer momento. Ele:

- instala o Docker Engine com Compose e Buildx, pelo repositório oficial do Docker (se já
  houver um Docker completo, mantém);
- põe o seu usuário no grupo `docker`, para operar sem `sudo`;
- confere o KVM e o TUN, usados pelas VMs Windows, e os deixa carregados no boot;
- cria `/srv/praxis/data` (dados do controlador), `/srv/praxis/imagens` (imagens de VM
  Windows) e `/srv/praxis/instancias` (VMs abertas para preparar imagens);
- avisa se o disco ou a memória estão curtos.

Leia o **Resumo** no fim. `KVM: nao` significa que os produtos Windows não vão funcionar
até a virtualização ser ligada; os produtos Linux funcionam assim mesmo.

**Saia da sessão e entre de novo** antes de continuar, para o grupo `docker` valer.
`docker ps` sem `sudo` tem de responder.

Outra pasta base: `sudo ./scripts/preparar-ubuntu.sh --base /dados/praxis`. Nesse caso,
informe as pastas também no passo seguinte (`--dados` e `--imagens`).

## 3. Subir o Praxis

~~~bash
cd /opt/praxis
./scripts/start.sh --url http://NOME-OU-IP-DO-SERVIDOR:8095
~~~

`--url` é o endereço que as pessoas vão digitar no navegador; ele também vai nos links dos
avisos. Na primeira vez o script grava o `.env`, constrói as duas imagens (controlador e
runner dos produtos Linux; leva alguns minutos) e inicia o controlador. Ao final ele mostra
o endereço do painel e onde está a primeira chave:

~~~bash
sudo cat /srv/praxis/data/bootstrap-token.txt
~~~

Abra o painel, escolha "Entrar com chave de acesso", entre com essa chave e siga para o
passo 5. Guarde a chave: ela é a do
administrador inicial.

O que saber:

- O painel fica acessível a toda a rede do servidor, em **HTTP sem criptografia**: a chave
  de acesso trafega em claro. Use só em rede interna confiável. Para fechar, ponha um proxy
  com HTTPS na frente, troque no `.env` `PRAXIS_BIND=127.0.0.1` e
  `PRAXIS_PUBLIC_URL=https://...` e execute o `start.sh` de novo. Para subir já fechado,
  use `./scripts/start.sh --local`.
- Se o firewall do Ubuntu estiver ativo: `sudo ufw allow 8095/tcp`.
- As opções do `start.sh` só valem quando o `.env` ainda não existe. Depois, edite o `.env`
  e execute o script de novo.
- O controlador volta sozinho quando o servidor reinicia.

## 4. Imagens de VM Windows

Pule esta seção se só houver produtos Linux.

Um produto Windows roda cada demanda numa VM descartável, criada a partir de uma **imagem
pronta**: um Windows com tudo o que é grande ou depende de licença já instalado (Delphi,
componentes, banco). Preparar a imagem uma vez é o que faz cada etapa começar em um ou dois
minutos. Os scripts ficam em `deploy/windows`.

### 4.1 Instalar a imagem que veio empacotada

Copie para o servidor o pacote e o arquivo de conferência (`delphi12-v3.zip` e
`delphi12-v3.zip.sha256`), por exemplo com
`scp delphi12-v3.zip* usuario@servidor:/srv/praxis/`, e instale:

~~~bash
cd /opt/praxis/deploy/windows
./instalar-imagem.sh /srv/praxis/delphi12-v3.zip
~~~

O script confere o SHA-256, extrai para `/srv/praxis/imagens/delphi12-v3` e diz o nome a
usar no cadastro do produto, no campo **Imagem de VM Windows**: `delphi12-v3`. Depois
disso o `.zip` pode ser apagado.

### 4.2 Criar uma imagem nova a partir de uma pronta

Quando um produto precisa de mais alguma coisa instalada (outra versão do Delphi, um
componente, um cliente de banco):

~~~bash
cd /opt/praxis/deploy/windows
./abrir-imagem.sh delphi12-v3 delphi13     # imagem de origem, nome da instância
~~~

A VM abre em instantes: o disco dela é uma camada sobre a imagem de origem, que não é
alterada. O script mostra como acessar. Por padrão a tela só é publicada no próprio
servidor; do seu computador, abra o túnel que ele imprime e use o navegador:

~~~bash
ssh -L 8006:127.0.0.1:8006 -L 3389:127.0.0.1:3389 usuario@servidor
# navegador: http://localhost:8006        (ou Área de Trabalho Remota em localhost:3389)
~~~

Com `--rede` a tela fica aberta para toda a rede do servidor. Ela não pede senha: quem
abrir o endereço controla a VM. Use só se a rede for confiável.

Dentro do Windows:

1. Instale e ative o que for preciso. A pasta `deploy/windows/shared` do servidor aparece
   como `\\host.lan\Data`: é por ela que os instaladores entram.
2. Se o preparo do Praxis mudou desde que a imagem de origem foi feita, execute
   `\\host.lan\Data\prepare-runner.cmd` **como administrador**. Ele pode ser executado
   quantas vezes for preciso. Numa imagem que nunca foi preparada, esse passo é obrigatório.

Para interromper e continuar outro dia: `./abrir-imagem.sh --parar delphi13` e depois
`./abrir-imagem.sh delphi13`. Ao terminar, salve:

~~~bash
./salvar-imagem.sh delphi13 delphi13       # instância, nome da imagem nova
./abrir-imagem.sh --remover delphi13       # apaga a instância, que não é mais necessária
~~~

A imagem salva é um disco único e compactado, independente da imagem de origem. Informe o
nome dela no cadastro do produto. `./abrir-imagem.sh --listar` mostra imagens e instâncias.

### 4.3 Levar uma imagem para outro servidor

~~~bash
./empacotar-imagem.sh delphi13 /srv/praxis      # gera delphi13.zip e delphi13.zip.sha256
~~~

No outro servidor, o passo 4.1.

## 5. Configuração inicial no painel

1. **Usuários.** Entre com a chave inicial (opção "Entrar com chave de acesso") e, em
   **Usuários**, cadastre cada pessoa com nome, e-mail, papel e uma senha provisória, que ela
   troca no primeiro acesso. Comece por você mesmo, como Administrador, e passe a entrar com
   o seu e-mail. Os papéis de fábrica:

   | Papel | Pode |
   |---|---|
   | Administrador | Tudo, inclusive usuários, papéis e chaves de acesso |
   | Gestor | Cadastrar produtos e agentes; abrir, conduzir e decidir demandas; assistir à tela |
   | Solicitante | Abrir, conduzir e decidir demandas; assistir à tela |
   | Leitor | Só acompanhar |

   Se precisar de outra combinação (por exemplo, alguém que só aprova propostas), crie um
   papel em Usuários › Papéis, marcando as permissões. Ninguém consegue conceder uma
   permissão que não tem. Guarde a chave inicial num cofre, ou revogue-a em Integrações
   depois de entrar como administrador: ela dá acesso total. Não há recuperação de senha por
   e-mail; quem esquece pede a um administrador que redefina.
2. **Integrações.** Para cada sistema que vai usar a API, crie uma chave de acesso com o
   papel adequado. Pessoas usam usuário e senha, não chave.
3. **Agentes.** Cadastre pelo menos três contas, para que desenvolvimento, testes e
   homologação nunca fiquem com a mesma identidade. O ideal é misturar Claude Code e Codex.
   As credenciais são geradas em qualquer computador que tenha as CLIs:

   ~~~bash
   # Claude Code: na conta desejada. Cadastre o resultado como "Token OAuth da assinatura".
   claude setup-token

   # Codex: um perfil separado por conta. Cadastre o arquivo auth.json inteiro.
   export CODEX_HOME="$HOME/.codex-praxis-conta1"
   codex -c cli_auth_credentials_store=file login --device-auth
   cat "$CODEX_HOME/auth.json"
   ~~~

   Também é possível cadastrar chaves de API da Anthropic e da OpenAI, com cobrança
   própria. Cada conta real é cadastrada uma única vez. Detalhes em
   [Autenticação das contas](docs/REFERENCIA.md#autenticação-das-contas).
4. **Produtos.** Um por repositório. O jeito recomendado de chegar ao cadastro é o passo 6.
5. **Avisos (opcional).** Para avisar um espaço do Google Chat quando uma demanda passa a
   esperar uma pessoa, cole o webhook do espaço no cadastro do produto. A URL é um segredo:
   só no painel, nunca em arquivo. Detalhes em
   [Avisos no Google Chat](docs/REFERENCIA.md#avisos-no-google-chat).
6. **Endpoint MCP (opcional).** Para um cliente externo (um editor, um assistente, outro
   agente) ler as demandas e fazer as ações da conversa com uma chave de acesso, ligue em
   Integrações, "Endpoint MCP". Ele fica no mesmo endereço do painel (`/mcp`), na mesma porta,
   sem nada novo para abrir no firewall; desligado, o endereço não existe. Atrás de um proxy,
   nada muda: é um `POST` comum com resposta JSON (sem fluxo SSE), e o proxy precisa só repassar
   o cabeçalho `Authorization`. Crie uma chave só para o cliente, de um papel com só o que ele
   precisa. Detalhes em [Endpoint MCP](docs/REFERENCIA.md#endpoint-mcp).

## 6. Preparar o repositório de um produto

O Praxis precisa saber como compilar e testar o produto, e os agentes precisam de
orientação que fique junto do código. A skill `preparar-produto` faz esse levantamento com
um agente, no seu computador, em cima de um clone do repositório do produto.

1. **Ponha a skill ao alcance do agente.** Ela está em `skills/preparar-produto` deste
   projeto e é autossuficiente. Para o Claude Code, copie a pasta para as skills pessoais:

   ~~~bash
   mkdir -p ~/.claude/skills
   cp -r /caminho/do/praxis/skills/preparar-produto ~/.claude/skills/
   ~~~

   Para o Codex ou outro agente, basta a pasta existir em algum lugar do computador.
2. **Peça o preparo**, com o agente aberto na raiz do repositório do produto:
   - Claude Code: `Prepare este repositório para virar produto do Praxis 2.`
   - Codex ou outro:
     `Siga o roteiro de /caminho/preparar-produto/SKILL.md para preparar este repositório.`
3. **Leia o que ele entrega.** O agente não altera código de produção nem faz commit. Ele
   cria:
   - a pasta `.praxis/` (instruções para os agentes, skills do produto e os nomes das
     variáveis do ambiente de teste);
   - `preparacao-praxis.md`: o relatório, com o que foi conferido, o que falta, e as
     mudanças de build e de testes que ele **propõe** e só aplica se você aprovar;
   - `cadastro-praxis.md` e `cadastro-praxis.json`: o cadastro do produto, campo a campo.

   Esses três últimos ficam fora do Git de propósito: são para quem administra o painel.
4. **Leve a `.praxis` para o repositório.** Faça o commit da pasta e o merge nas branches de
   origem e de destino do produto. Testes e homologação seguem a versão que está na branch
   de destino, então a orientação só vale por inteiro depois do merge.
5. **Cadastre o produto.** No painel, em Produtos, preencha os campos seguindo o
   `cadastro-praxis.md`, que usa os mesmos rótulos da tela. Ou envie o JSON pela API e
   complete no painel:

   ~~~bash
   curl -X POST http://SERVIDOR:8095/api/v1/products \
     -H "Authorization: Bearer UMA-CHAVE-COM-A-PERMISSAO-DE-PRODUTOS" \
     -H "Content-Type: application/json" -d @cadastro-praxis.json
   ~~~

6. **Preencha os segredos e ative.** O JSON chega desativado e sem segredos. No painel,
   informe a credencial Git/PR (leitura, escrita e criação de PR, restrita ao repositório),
   os valores do ambiente de teste e, se quiser, o webhook de avisos. Em produto Windows,
   confira o nome da imagem (passo 4). Então ative o produto.
7. **Abra uma demanda pequena** para validar: uma correção simples, com critério de aceite
   claro. Acompanhe pelo Quadro. Se uma verificação obrigatória falhar por causa do
   ambiente (comando, tempo limite, ferramenta que falta na imagem), ajuste o cadastro e
   retome a demanda.

## 7. Operação do dia a dia

Todos os comandos em `/opt/praxis`.

| Para | Comando |
|---|---|
| Ver se está no ar | `docker compose ps` |
| Acompanhar o log | `docker compose logs -f controller` |
| Parar | `docker compose stop controller` |
| Iniciar de novo | `docker compose start controller` |
| Atualizar para a versão nova | `git pull && ./scripts/start.sh` |
| Atualizar sem interromper etapas | `git pull && ./scripts/start.sh --dreno` ([dreno](#atualizar-sem-interromper-etapas-dreno)) |
| Mudar a configuração | editar `.env` e executar `./scripts/start.sh` |

- **Atualização e reinício** interrompem as etapas em andamento; ao voltar, o controlador
  retoma cada demanda do começo da etapa em que ela estava, numa sessão nova. Para não perder
  esse trabalho, atualize com o dreno (abaixo).
- **Backup.** Tudo o que importa está em `/srv/praxis/data`: o banco, a chave do cofre
  (`master.key`), os anexos e os registros das execuções. Sem `master.key` as credenciais
  cadastradas não são recuperáveis. Com o controlador parado, para a cópia sair consistente:

  ~~~bash
  docker compose stop controller
  sudo tar -C /srv/praxis -czf /caminho/do/backup/praxis-data-$(date +%F).tar.gz data
  docker compose start controller
  ~~~

  As imagens de VM não entram nesse backup: guarde os pacotes `.zip` delas.
- **Disco.** Os registros e evidências das execuções ficam em `/srv/praxis/data/runs` e não
  são apagados sozinhos. Acompanhe com `sudo du -sh /srv/praxis/*` e `docker system df`.
- **Variáveis** que valem a pena conhecer no `.env` (lista completa na
  [referência](docs/REFERENCIA.md)): `PRAXIS_MAX_VMS` (valor inicial de VMs Windows ao mesmo
  tempo, padrão 2; depois o limite é o da página Recursos) e `PRAXIS_NOTIFY_WEBHOOK` (webhook de avisos para os produtos sem webhook próprio).
- **Modelo do coordenador** (opcional): `PRAXIS_OPENROUTER_API_KEY` e `PRAXIS_OPENROUTER_MODEL`
  ligam um modelo da OpenRouter (o `.env` também aceita os nomes sem `PRAXIS_`, como
  `OPENROUTER_API_KEY`). A chave é segredo: o controlador a lê na partida, a retira do próprio
  ambiente e nunca a escreve em log ou erro. Sem a chave tudo roda como antes. Por ora o modelo
  ainda não analisa paradas: a página Coordenador mostra se ele está configurado e o botão
  "Testar o modelo" manda um pedido mínimo e diz quem respondeu, em quanto tempo e por quanto, ou
  por que falhou. As demais variáveis estão na [referência](docs/REFERENCIA.md#operação). Depois de
  mudar o `.env`, execute `./scripts/start.sh` de novo.
- **Provedor que corrompe o texto:** um provedor do modelo pode devolver o texto com pedaços
  faltando (um id de demanda cortado, frases truncadas) sem dar erro, e o controlador não tem como
  perceber isso num texto livre. Quando isso acontecer, exclua o provedor em
  `PRAXIS_OPENROUTER_IGNORE_PROVIDERS` (os nomes dos provedores na OpenRouter, separados por
  vírgula; vai como `provider.ignore` em todo pedido). A linha do modelo na página Coordenador e o
  log da partida mostram os provedores excluídos.

### Atualizar sem interromper etapas (dreno)

A atualização comum recria o container na hora: uma etapa que estava rodando havia uma hora
recomeça do zero. Com o dreno, o controlador para de começar trabalho novo, espera o que está
rodando terminar e só então é trocado:

~~~bash
cd /opt/praxis
git pull
read -rs PRAXIS_TOKEN && export PRAXIS_TOKEN    # cole a chave e tecle Enter
./scripts/start.sh --dreno --espera 2h
unset PRAXIS_TOKEN
~~~

O script constrói as imagens novas com o controlador ainda no ar e então:

1. põe o controlador em dreno: nada novo começa (etapas, coordenações, triagens, provas,
   turnos de conversa, leitura e escrita nos quadros). O painel continua no ar, com um aviso
   em todas as telas que diz quantas execuções faltam. As pessoas seguem decidindo, e o que
   elas mandam fazer entra na fila, que fica como está;
2. espera as execuções em curso terminarem, mostrando quantas faltam, no máximo pela
   `--espera` (padrão 2 h, até 24 h);
3. recria o container com a versão nova, que retoma a fila de onde ela parou.

Se a espera vencer com algo ainda rodando, a troca acontece assim mesmo e o que rodava
recomeça do começo da etapa, como numa atualização comum. Escolha a espera pelo limite de
tempo das etapas mais longas dos produtos.

- **A chave.** Crie em Integrações uma chave com um papel que tenha a permissão "Limites de
  execução" (o Administrador tem). Ela vai pelo ambiente, nunca na linha de comando, e o
  `read -rs` a mantém fora do histórico do shell.
- **Desistir no meio.** `Ctrl+C` interrompe só a espera do script; o controlador continua em
  dreno e a versão antiga continua no ar. Para voltar ao normal sem atualizar:
  `docker compose exec -T -e PRAXIS_TOKEN controller praxis drain -cancelar`.
- **Acompanhar de fora.** `GET /api/v1/system` traz o campo `drain`, com a espera e o que
  ainda roda, por tipo. Qualquer pessoa autenticada lê; pedir e cancelar o dreno
  (`POST` e `DELETE /api/v1/system/drain`) exige a permissão "Limites de execução".
- **A primeira vez.** A versão em execução precisa conhecer o dreno: a primeira atualização
  para a versão que o traz é uma atualização comum, sem `--dreno`.
- **Se o processo morrer mesmo assim** (queda do servidor, `docker compose stop` no meio), nada
  se perde além do trabalho em curso: o controlador recupera as etapas interrompidas ao
  voltar, como sempre.
- **Fora do Docker** (desenvolvimento no Windows, `go run ./cmd/praxis`): com o controlador
  rodando num terminal, em outro defina `PRAXIS_TOKEN` (e `PRAXIS_ADDR`, se mudou a porta) e
  execute `go run ./cmd/praxis drain -espera 2h -sair`: com `-sair` o próprio controlador se
  encerra quando o dreno termina. No Docker Desktop, `.\scripts\start.ps1 -Dreno -Espera 2h`
  faz o mesmo que o `start.sh --dreno`.

## 8. Problemas comuns

| Sintoma | O que fazer |
|---|---|
| `start.sh` diz que o Docker não respondeu | Saia da sessão e entre de novo (grupo `docker`), ou confira `systemctl status docker`. |
| O painel não abre de outro computador | Confira o `PRAXIS_BIND` no `.env` (`0.0.0.0` para a rede), o firewall (`sudo ufw allow 8095/tcp`) e `docker compose ps`. |
| Etapa de produto Windows falha com "KVM indisponível" | Virtualização desligada na BIOS ou no hipervisor. `sudo ./scripts/preparar-ubuntu.sh` mostra o diagnóstico. |
| Etapa de produto Windows diz que a imagem não foi encontrada | O nome no cadastro do produto tem de ser o de uma pasta de `/srv/praxis/imagens` (`./deploy/windows/abrir-imagem.sh --listar`), e `PRAXIS_VM_IMAGES_DIR` tem de estar no `.env`. |
| A demanda para em "credencial Git/PR não cadastrada" | Falta a credencial no cadastro do produto (passo 6). Cadastre e retome a demanda. |
| A demanda fica esperando agente | Não há conta livre que mantenha as etapas independentes. Cadastre mais contas ou aguarde. |
| Esqueci a senha | Um administrador redefine em Usuários. Se ninguém mais entra, a chave inicial continua em `/srv/praxis/data/bootstrap-token.txt`, se não foi revogada. |
| "troque a senha para continuar" | A senha é provisória: troque-a na tela que o painel mostra ao entrar. |
| "seu acesso não permite esta ação" | O papel do usuário ou da chave não tem a permissão. Um administrador ajusta em Usuários. |

O que já foi testado deste roteiro, e o que não foi, está em
[docs/VALIDACAO.md](docs/VALIDACAO.md). Para rodar num Windows com Docker Desktop
(ambiente de desenvolvimento), veja o [README](README.md#começar) e
[Produtos Windows](docs/REFERENCIA.md#produtos-windows) na referência, que explica o KVM
nesse caso.

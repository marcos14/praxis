# Harness — Orquestrador

Aplicação independente para transformar demandas de produto e negócio em pull requests
verificados por um time de agentes. Entrada pela web ou API, execução em Docker,
uma worktree por demanda e sessões novas para análise, desenvolvimento, testes e revisão.
O humano aprova o PR/MR no provedor. **O sistema nunca executa merge automático.**

## Iniciar no Windows

Requisito: Docker Desktop com containers Linux. Na pasta do projeto:

~~~powershell
.\scripts\start.ps1
~~~

Abra **http://localhost:8095**. A primeira chave de administrador fica em
**data/bootstrap-token.txt**. O segredo não é impresso no log.
O script cria .env com o caminho absoluto de dados e constrói as duas imagens.
Não sobrescreve um .env existente.

~~~powershell
docker compose ps
docker compose logs -f controller
docker compose stop controller
~~~

Para desenvolvimento nativo, com Go 1.26 e Git:

~~~powershell
docker build -f deploy/runner.Dockerfile -t orquestrador-runner:local .
go run ./cmd/orquestrador
~~~

O controlador nativo usa data/ e escuta somente em 127.0.0.1:8095.
O controlador Docker cria containers irmãos pelo daemon. Não execute dois
controladores sobre a mesma pasta: existe uma trava do sistema operacional.

## Configuração inicial

1. **Produtos:** repositório, branches de origem/destino, provedor de PR/MR,
   credencial Git/PR, imagem Docker e comandos obrigatórios de validação.
2. **Agentes:** contas e funções. Ative pelo menos três identidades que permitam
   distribuir desenvolvimento, testes e revisão sem reaproveitar o autor.
3. **Integrações:** crie acessos com papel requester para negócio e integrações.
4. **Demandas:** descreva a necessidade e o aceite. O fluxo começa automaticamente
   quando há conta elegível e capacidade no produto.

| Provedor | URL de instância/API | Identificador |
|---|---|---|
| GitHub público | vazio | organização/repositório |
| GitHub Enterprise | https://host/api/v3 | organização/repositório |
| GitLab | vazio para gitlab.com; ou https://gitlab.suaempresa | grupo/subgrupo/projeto ou ID |
| Azure DevOps | https://dev.azure.com/organização | projeto/repositório |

Use credencial de leitura/escrita e criação de PR/MR, restrita aos repositórios necessários.
A credencial Git fica no controlador; o harness não a recebe. Repositório local funciona
no controlador nativo; em Docker, precisa de bind mount explícito no controlador.
Branches de origem e destino podem diferir. Branch da demanda: codex/demand-ID.

## Autenticação das contas

**Claude Code:** gere a credencial com claude setup-token, na conta desejada, e cadastre
como **Token OAuth da assinatura**. O runner injeta CLAUDE_CODE_OAUTH_TOKEN apenas na
execução dessa conta. Também aceita chave API Anthropic, com cobrança própria.
O adaptador não usa --bare, pois esse modo não utiliza o token de assinatura.

**Codex:** suporta login por dispositivo. O código temporário mostrado no login **não**
é o segredo que deve ser cadastrado. Use um perfil dedicado, conclua o login e importe
o arquivo auth.json completo:

~~~powershell
# Execute em um terminal dedicado à configuração desta conta.
$env:CODEX_HOME = Join-Path $env:USERPROFILE '.codex-orquestrador-conta1'
codex -c cli_auth_credentials_store=file login --device-auth
# Importe o auth.json desse diretório no formulário do agente.
~~~

O login por dispositivo pode precisar estar habilitado na conta/workspace.
O arquivo contém uma sessão renovável. Cada execução recebe uma cópia temporária;
a versão renovada retorna criptografada ao cofre e a cópia temporária é removida.
Há no máximo uma execução por agente, inclusive para proteger a renovação.
Também é possível cadastrar uma chave OpenAI API.

Não importe pastas inteiras de configuração ou histórico. Não cole credenciais na
demanda nem no Git. Cadastre cada conta real uma única vez.

Referências oficiais verificadas:
- [Claude: autenticação e setup-token](https://code.claude.com/docs/en/authentication)
- [Claude: execução programática](https://code.claude.com/docs/en/headless)
- [Codex: autenticação](https://learn.chatgpt.com/docs/auth)
- [Codex: execução programática](https://learn.chatgpt.com/docs/non-interactive-mode)

## Fluxo de entrega

1. **Análise:** interpreta o pedido, inspeciona o produto e registra plano e suposições.
   Não exige aprovação humana do plano.
2. **Desenvolvimento:** recebe pedido, plano e correções; implementa e testa.
   O controlador aplica o patch e cria o commit na worktree.
3. **Testes independentes:** outra identidade recebe pedido original, contexto
   administrado do produto e snapshot do código. Sem conversa, plano ou justificativas
   do desenvolvedor. Pode acrescentar testes nos padrões configurados.
4. **Gates determinísticos:** comandos do produto rodam em containers sem credenciais
   de harness, no commit que inclui os testes independentes.
5. **Revisão final:** terceira identidade, sessão nova, pedido original e código/diff.
   Confere requisitos e riscos sem as conclusões do desenvolvedor.
6. **Publicação:** confere hashes, atualiza o destino, faz push somente da branch
   da demanda e cria PR/MR. Repetir publicação consulta o PR existente.

Reprovação devolve achados ao desenvolvimento e invalida os aceites anteriores.
Limite de ciclos e timeout são configurados por produto. Se a branch destino avançar,
integra a atualização quando não há conflito e reinicia a validação.
Conflito Git, credencial ausente ou teste que não pode ser executado ficam explícitos;
não equivalem a aprovação.

O sorteio padrão acontece **entre harnesses elegíveis, depois entre contas disponíveis**.
Três contas Claude e uma Codex não tornam o Claude três vezes mais provável.
A preferência de etapa é respeitada; se não existir conta independente elegível,
a demanda aguarda. Quota esgotada coloca a conta em pausa de 15 minutos.
Antes do sorteio, o coordenador preserva uma combinação possível de três identidades
independentes. Em retrabalho, prefere a identidade já atribuída àquela função.

## Verificações do produto

| Tipo | Exemplo de comando |
|---|---|
| Unitário Node | npm ci && npm test |
| Build | npm run build |
| Go | go test ./... |
| API | npm run test:api |
| Navegação | npm run test:e2e |

Configure comandos reproduzíveis e todos os fluxos relevantes, incluindo API e navegador.
Cada comando prepara e encerra seus serviços de teste. Para Playwright, use webServer
ou equivalente; um serviço iniciado em um container não permanece no comando seguinte.
O diretório de gates é compartilhado entre comandos, mantendo dependências instaladas.
Comandos não devem alterar arquivos versionáveis. Todos os gates são obrigatórios.

A imagem padrão contém Node 24, Go 1.26, Python 3 e Playwright/Chromium.
deploy/runner-java.Dockerfile exemplifica Java/Maven. Imagens próprias precisam preservar
Node, o adaptador /opt/orchestrator/adapter.mjs e usuário uid 1000.
Cada produto precisa de ambiente de teste configurado; não há conexão automática a produção.

## API

Autenticação: Authorization: Bearer CHAVE. Papéis: admin, requester e viewer.
Chaves de integração são diferentes das credenciais dos harnesses.

~~~http
POST /api/v1/demands
Authorization: Bearer CHAVE
Idempotency-Key: minha-demanda-123
Content-Type: application/json

{
  "product_id": "ID_DO_PRODUTO",
  "title": "Exportar as vendas em CSV",
  "description": "O financeiro precisa baixar as vendas do período selecionado.",
  "acceptance": "Filtros e totais devem corresponder aos da tela.",
  "stage_harness": {
    "analysis": "random",
    "development": "claude",
    "testing": "codex",
    "review": "random"
  }
}
~~~

Resposta 201; repetição idempotente responde 200 com o mesmo ID.
Mesma chave com outro conteúdo responde 409. Chaves são isoladas por acesso de integração.

| Método | Rota | Uso |
|---|---|---|
| GET | /healthz | Saúde do processo |
| POST / DELETE | /api/v1/session | Login web / logout |
| GET | /api/v1/me | Acesso autenticado |
| GET / POST | /api/v1/products | Listar / cadastrar produto |
| PUT | /api/v1/products/{id} | Atualizar configuração para novas demandas |
| GET / POST | /api/v1/agents | Listar / cadastrar conta |
| PUT | /api/v1/agents/{id} | Atualizar conta ou rotacionar credencial |
| GET / POST | /api/v1/demands | Listar / abrir demanda |
| GET | /api/v1/demands/{id} | Pedido, execuções, gates e eventos |
| GET | /api/v1/runs/{id}/artifacts | Lista de evidências para download |
| GET | /api/v1/runs/{id}/artifacts/{arquivo} | Baixar evidência autenticada |
| POST | /api/v1/demands/{id}/pause | Pausar e preservar artefatos |
| POST | /api/v1/demands/{id}/retry | Retomar com nova sessão |
| POST | /api/v1/demands/{id}/cancel | Cancelar sem apagar entregas |
| GET / POST | /api/v1/tokens | Administrar acessos; segredo mostrado uma vez |
| DELETE | /api/v1/tokens/{id} | Revogar token e suas sessões |
| GET | /api/v1/system | Adaptadores e versão |

Produto e agente recebem o campo credential somente nas escritas. Consultas devolvem
apenas a referência no cofre. Vazio em atualização preserva o valor anterior.
Configuração do produto afeta novas demandas; as existentes conservam seu snapshot.
A rotação do segredo referenciado continua possível.

## Operação

- SQLite WAL e um controlador. Concorrência global de quatro demandas, também limitada
  pelo produto e pela disponibilidade de contas. Uma conta por etapa simultânea.
- Faça backup consistente do banco **e de master.key**, ou configure ORCH_MASTER_KEY
  como base64 de 32 bytes em um cofre externo. Sem a chave, segredos não são recuperáveis.
- Containers: uid 1000, sem capabilities/socket Docker, raiz somente leitura,
  tmpfs temporário e limites de CPU, memória e processos.
- O controlador possui o socket Docker: é serviço administrativo confiável.
  Use máquina/VM dedicada. Os containers dos agentes nunca recebem esse socket.
- Reinício interrompe containers antigos desta instalação e retoma a etapa persistida
  com sessão nova. Um chat aberto não é necessário.
- Artefatos ficam em data/runs/ID. Não há limpeza automática nesta versão.
- HTTP fica no loopback por padrão. Para acesso em rede, use proxy TLS e
  ORCH_PUBLIC_URL=https://...; o cookie passa a usar Secure.

## Testes

Resultados e limites da validação inicial: [registro de validação](docs/VALIDACAO.md).

~~~powershell
go test ./...
go vet ./...
node --check web/app.js
node --check deploy/adapter.mjs

# Integração real Docker/Git/adaptadores/gates, sem consumo de contas.
docker build -f deploy/runner.Dockerfile -t orquestrador-runner:local .
docker build -f test/runner.Dockerfile -t orquestrador-runner:test .
$env:ORCH_DOCKER_TEST='1'
go test -v ./internal/engine -run TestDockerPipeline -count=1
~~~

Somente a imagem de teste troca as CLIs por fixtures determinísticas. O teste passa
pelos adaptadores reais, executa node --test, faz push em Git temporário e confere
o contrato de publicação. As APIs GitHub/GitLab/Azure têm testes HTTP locais.
Chamadas pagas a modelos e PRs reais dependem das contas configuradas.

test/web.cjs valida login, cadastro de produto/agente, abertura/cancelamento de demanda,
API autenticada e viewport móvel contra uma instância de teste em :18095.
Não execute contra uma instância de trabalho: ele cria dados sintéticos.

test/controller.ps1 sobe um controlador Docker temporário em :18096, com banco e
Git próprios, e percorre as quatro etapas pela API e fila reais. Não cadastra credencial
de PR, portanto verifica o bloqueio esperado na publicação. Requer as imagens controller
e runner:test construídas. Remove seu container ao terminar e mantém evidências em data/qa-*.

## Escopo e limites

Implementados: **Claude Code e Codex**. O contrato runner.Executor e o adaptador de
container permitem acrescentar harnesses; não existe suporte automático a qualquer CLI.
Ver [arquitetura](docs/ARQUITETURA.md).

Não há promessa de “zero viés” ou código sem defeitos. Há separação de contexto,
identidades distintas, evidências e gates sobre o mesmo commit. A qualidade também
depende da cobertura de testes do produto e das políticas de CI e merge no provedor.

Limites atuais: controlador único; sem SSO, webhooks de saída, orçamento monetário por
fornecedor ou acompanhamento após merge; sem Docker Compose arbitrário dentro do runner.
Snapshots recusam symlinks/submódulos nesta versão. Conflitos de merge bloqueiam
a publicação com causa explícita, sem resolução destrutiva.

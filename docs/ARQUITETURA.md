# Arquitetura e decisões

~~~mermaid
flowchart LR
    U[Produto e negócio] --> W[Interface web]
    I[Sistemas externos] --> A[API REST]
    W --> A
    A --> Q[Fila persistente / SQLite]
    Q --> C[Controlador]
    C --> G[Worktree por demanda]
    C --> R[Container novo por etapa]
    R --> H[Claude Code ou Codex]
    R --> E[Relatório e patch]
    E --> C
    C --> T[Gates sem credenciais]
    T --> C
    C --> P[PR / MR]
    P --> V[Aceite humano]
~~~

## Decisões centrais

O coordenador operacional é uma máquina de estados determinística. O papel de análise
é atribuído a um harness. Travas, segredos e invariantes de publicação ficam no código
do controlador, sem depender de o modelo lembrar uma instrução.

Go 1.26, SQLite WAL, interface sem build embutida no binário. Uma instância por pasta.
Fila em disco, reservas em memória sob mutex e trava de sistema operacional impedindo
dois controladores. Até quatro demandas ativas, respeitando concorrência do produto.
Uma conta por execução simultânea.

## Modelo

- Product: origem, branches, provedor, checks, limites, imagem e instruções.
- Agent: conta, harness, funções, modelo e referência de credencial.
- Demand: pedido imutável, snapshot do produto, etapa, ciclo, worktree e hashes.
- Run: identidade, etapa, commit de entrada/saída, parecer e resultados dos gates.
- Event: trilha cronológica.
- secrets: AES-256-GCM, com ID como AAD.
- tokens/sessions: hashes dos acessos; sessão web expira em 12 horas.
- idempotency: unicidade por integração/chave e hash do pedido.

Schema inicial idempotente, user_version=1. Futuras mudanças devem usar migrações
versionadas, preservando dados e snapshots das demandas.

## Independência

| Etapa | Pedido | Plano da análise | Conversa do desenvolvedor | Código | Correções |
|---|---|---|---|---|---|
| Análise | sim | não | não | snapshot | não |
| Desenvolvimento | sim | sim | não | snapshot | se reprovado |
| Testes | sim | não | não | snapshot | não |
| Revisão | sim | não | não | snapshot + diff | não |

Cada snapshot é um novo repositório de um commit, sem remote, histórico ou sessões
anteriores. Relatórios ficam fora do código. Instruções versionadas do produto
continuam disponíveis por serem convenções do projeto.

Isso impede vazamento acidental de conversas; não garante ausência absoluta de viés.
O código pode refletir decisões do autor e modelos podem compartilhar limitações.
Gates e teste independente precisam desafiar as hipóteses da implementação.

## Integridade da entrega

- Patches são calculados contra o snapshot inicial, inclusive se o agente fizer commits.
- A configuração Git do snapshot é saneada antes de processá-la no controlador.
- Só o controlador aplica patches e cria commits na worktree canônica.
- Testador altera apenas padrões de testes administrados no produto.
- Análise/revisão não podem alterar arquivos versionáveis.
- Gates rodam no commit final, com testes independentes incluídos.
- candidate_sha = tested_sha = reviewed_sha é obrigatório para publicação.
- Avanço do destino invalida aceites e reinicia a validação após integração sem conflito.
- Push apenas para codex/demand-ID, sem force. Nenhuma API de merge é chamada.
- O provedor é consultado antes da criação para evitar PRs duplicados.
- A branch destino ainda pode avançar depois da conferência: mantenha proteção de
  branch e CI exigindo atualização antes do merge humano.

## Isolamento

| Montagem no runner | Conteúdo |
|---|---|
| /workspace | snapshot da etapa |
| /input (leitura) | pedido, schema, configuração e diff permitido |
| /out | parecer e evidências |
| /auth | credencial da conta, apagada após uso |
| /home/agent e /tmp | tmpfs descartado ao encerrar |

Sem socket Docker, banco, credencial Git ou diretórios de outras contas.
O CLI precisa acessar sua própria credencial; não há promessa de escondê-la do processo
autenticado. Rede de saída é necessária para provedores e dependências. Repositórios
hostis exigem controle adicional de egress numa implantação dedicada.

O auth.json do Codex é renovado e salvo novamente no cofre. O código de dispositivo
serve só para concluir o login inicial.

## Execução em Windows

runner.Router escolhe o executor pela plataforma congelada no snapshot do produto:
runner.Docker (Linux) ou runner.WinVM. A máquina de estados não distingue os dois.

~~~mermaid
flowchart LR
    C[Controlador] -->|docker run| K[Container dockurr/windows + QEMU/KVM]
    I[(Imagem pronta, somente leitura)] -->|disco de sobreposição| K
    K --> W[Windows descartável]
    C -->|SSH: run.cmd| W
    W <-->|\\host.lan\Data| S[Pastas da execução]
~~~

- **Disco:** dentro do container, antes do boot, qemu-img cria /storage/data.qcow2
  com a imagem pronta como backing file, montada em /images como somente leitura.
  Imagens podem ser encadeadas (uma sobreposição salva como imagem de outra).
- **Configuração:** a imagem carrega o template.env com que foi instalada. Versão ou
  idioma diferentes fariam o container reinstalar o Windows em vez de iniciar.
- **Arquivos:** a pasta de controle da execução vira \\host.lan\Data; workspace,
  input (leitura), output e auth são montados abaixo dela. Um gate enxerga apenas
  o workspace. run.cmd copia tudo para C:\w, executa e copia de volta workspace,
  evidências e sessão renovada do Codex. As CLIs não gravam direto no compartilhamento.
- **Comando:** SSH com senha, pela rede Docker do controlador ou por porta publicada
  só no loopback. Sem chave de host fixa: a VM nasce e morre na mesma execução.
- **Adaptador:** o mesmo deploy/adapter.mjs, embutido no binário e entregue a cada
  execução; no Windows resolve o alvo dos shims .cmd do npm para não passar por shell.
- **Capacidade:** ORCH_MAX_VMS limita demandas Windows simultâneas, além dos limites
  global e por produto.
- **Recuperação:** os containers das VMs levam o rótulo da instalação e são removidos
  com os demais; data/vms é apagado em seguida.

O que muda em relação ao isolamento dos containers Linux: o container da VM precisa
de /dev/kvm, /dev/net/tun e NET_ADMIN, e o agente é administrador no Windows convidado.
A contenção passa a ser a VM. Continuam valendo: sem socket Docker, sem credencial Git,
sem banco do controlador, credencial da conta apagada ao final e gates sem credencial.

## Referências inspecionadas

Runner_Suporte_OnPremisse: execução claude -p, token da assinatura, ambiente filtrado,
fila, limites e operação em Docker.

praxis_autonomous: Go/SQLite, worktrees, adaptação Codex/Claude e linguagem de negócio.

win-docker: templates, instâncias e imagens prontas de Windows sobre dockurr/windows.
Incorporado em deploy/windows; o controlador reutiliza as imagens, não o start.ps1.

Implementação nova, sem alteração nesses repositórios e sem importação de seus módulos.
O fluxo não exige as aprovações intermediárias do Praxis nem usa o clone compartilhado
somente leitura do Runner como workspace de desenvolvimento.

## Pendências de controle de acesso (POC)

Aceitas enquanto a instalação é uma prova de conceito com poucos usuários confiáveis.
Precisam ser resolvidas antes de abrir o sistema a solicitantes de áreas diferentes.

- **Snapshot do produto visível a todos os papéis.** GET /api/v1/products esconde a
  configuração de quem não é admin, mas GET /api/v1/demands e /demands/{id} devolvem
  o snapshot completo embutido na demanda: URL do repositório, instruções, comandos
  de verificação e a referência da credencial no cofre (não o segredo).
- **Demandas sem dono.** Qualquer acesso requester lista, pausa, cancela e retoma
  demandas abertas por outros solicitantes. Não há filtro por requested_by.
- **Evidências sem escopo.** Qualquer acesso autenticado, inclusive viewer, baixa
  artefatos de qualquer execução conhecendo o ID.
- **Sem escopo por produto.** Papéis são globais; não é possível restringir um acesso
  a um subconjunto de produtos.

Correção prevista: escopo por produto no token, filtro de demandas e controles por
solicitante para o papel requester, e projeção reduzida do produto fora do admin.

## Extensibilidade

Novo harness: implementar execução sem sessão anterior, resultado estruturado,
cancelamento, isolamento e teste de contrato; registrar opção na API e UI.
Não aceitar comando shell arbitrário do autor da demanda.

Múltiplos servidores exigem leases com fencing, fila transacional, coordenação
de credenciais renováveis e armazenamento compartilhado de artefatos.
Não basta apontar duas instâncias ao mesmo SQLite.

Extensões futuras: homologação por demanda com serviços auxiliares, resolução
de conflitos em sandbox, custo, webhooks assinados, escopo por produto e estado do PR.
Essas extensões não são apresentadas como já implementadas.

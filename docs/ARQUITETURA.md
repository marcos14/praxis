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

## Referências inspecionadas

Runner_Suporte_OnPremisse: execução claude -p, token da assinatura, ambiente filtrado,
fila, limites e operação em Docker.

praxis_autonomous: Go/SQLite, worktrees, adaptação Codex/Claude e linguagem de negócio.

Implementação nova, sem alteração nesses repositórios e sem importação de seus módulos.
O fluxo não exige as aprovações intermediárias do Praxis nem usa o clone compartilhado
somente leitura do Runner como workspace de desenvolvimento.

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

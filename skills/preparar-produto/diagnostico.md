# Diagnóstico de maturidade

Avalie o produto no escopo escolhido e registre o commit, a origem das informações
de cadastro e o ambiente das medições. Use a tabela de `modelos/relatorio.md`. Avalie
o que existe agora. Propostas ainda não aplicadas ficam na coluna de próxima ação.

| Eixo | O que comprovar |
|---|---|
| repositorio | Snapshot sem impedimentos, orientação versionada nas branches necessárias, escopo e regras de negócio revisados. |
| ambiente | Imagem e dependências reproduzíveis, build executado com sucesso e limites compatíveis com as durações medidas. |
| bases | Perfil autorizado, seleção real pelo kit e gates, identidade e acesso confirmados, isolamento e dados do cenário disponíveis. |
| insumos | Entradas específicas identificadas, origem e disponibilidade conferidas, procedimento para obter material ausente e preparar dados. |
| testes | Execução focal que reproduz o problema e cobre efeitos da mudança, padrões seguros e comandos que retornam erro quando devem. |
| homologacao | Cenários ampliados da rotina, gates obrigatórios, evidência independente, distinção entre regressão e problema anterior. |
| dependencias | Impressora, certificado, serviço externo ou licença necessários, ambiente de teste permitido e responsável por eventual validação humana. |
| cadastro | Produto correto no painel, branches, verificações, perfis, capacidade e responsáveis compatíveis com o repositório. Sem valores do cofre. |

Escolha um estado por eixo. O resumo é o primeiro estado aplicável na ordem abaixo.

1. **bloqueado** quando uma falta ou falha comprovada impede executar ou validar um
   cenário necessário. Cite o cenário e a evidência.
2. **pendente** quando faltam acesso, confirmação ou medição para avaliar o requisito.
   Sem acesso ao cadastro, por exemplo, não afirme que falta o perfil.
3. **parcial** quando há execução comprovada e lacuna conhecida que limita cobertura ou
   repetibilidade sem impedir o cenário essencial.
4. **verificado** quando há evidência atual e suficiente no escopo declarado.
5. **dispensado** só para eixo inaplicável, com justificativa. Repositório e cadastro
   são sempre aplicáveis. Ausência de teste necessário é lacuna, nunca dispensa.

Em cada linha cite um caminho, comando e resultado, execução, ou a fonte ausente.
Informe o impacto e uma ação verificável com responsável. Para itens dispensados,
registre em que situação reavaliar. Use texto simples sem barras verticais nas células.
O script valida a estrutura e resume os estados declarados. Cabe ao agente conferir
a qualidade das evidências. Corrija inconsistências antes de apresentar o resumo.

Informe quantos eixos aplicáveis foram verificados. Essa contagem não estima a taxa
de demandas atendidas. Um PR pronto para revisão humana e uma entrega com ressalva
são resultados distintos. Não marque uma entrega como comprovada por maturidade.

Priorize impedimentos concretos e recorrentes. Separe ajustes do produto, configuração
da plataforma e dependências externas. Para cada prioridade indique o menor teste que
confirmaria a correção. Se o cenário for impossível no ambiente disponível, explicite
o limite e quem decide entre validação externa, outro ambiente ou encerrar sem conclusão.
Se houver diagnóstico anterior, compare evidências do mesmo escopo e registre regressões,
pendências e resoluções comprovadas.

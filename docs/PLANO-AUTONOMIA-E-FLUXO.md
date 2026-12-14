# Praxis 2: autonomia do coordenador e fluidez das demandas

Plano de 13/12/2026. Estado: implementação autorizada pelo proprietário, uma fase por vez,
com agente dedicado e validação completa antes de avançar. Executar as partes que não
dependam de decisões ou recursos externos do proprietário. Duas definições confirmadas
pelo proprietário nesta conversa: a meta é **80% das demandas com PR pronto para revisão
humana**, medindo entregas com ressalva separadamente; o apoio de várias pessoas começa
pelo **chat interno compartilhado**, seguido de Google Chat.

Complementa [COORDENADOR.md](COORDENADOR.md) e [COORDENADOR-ATIVO.md](COORDENADOR-ATIVO.md).
A implementação existente foi conferida no checkout `1579250`, incluindo as decisões
55 a 58 de [AGENTS.md](../AGENTS.md). Os planos anteriores contêm descrições de quando
ainda não estavam implementados; para o estado atual prevalecem código e decisões posteriores.
O andamento abaixo distingue código implementado, validação e pendências operacionais.

### Andamento da implementação

| Parte | Estado | Validação e pendências |
|---|---|---|
| Fase 0 — inventário e baseline | Prontidão local validada; operação externa parcial | Consulta somente leitura, suíte completa Linux, build Windows e pipeline Docker falso aprovados; falta medir/ajustar os produtos reais |
| Fase 1A — orçamentos e execução | Implementada e validada | Suíte completa Linux, vet/build, Windows, Docker, navegação e testes de corrida; decisão 60 |
| Fase 1B — checkpoints e andamento | Implementada e validada | Revisão de segurança, suíte completa, Docker, POSIX, Windows e testes de corrida; decisão 61 |
| Fase 1C — preparo e proveniência | Implementada e validada | Recuperação, identidade Git, escopo e decisão tipada; suíte completa, Windows, Docker e concorrência; decisão 62 |
| Fase 1D — reuso de verificações | Implementada e validada | Rodada Linux hermética opt-in, identidade/evidências/barreira duráveis; suíte completa e hit real Docker; decisão 63 |
| Fase 2A — resultados por caso | Implementada e validada | Contrato/artefatos, revisão de dispensas legadas, suíte completa Linux/Windows, Docker e Robot reais; decisão 64 |
| Fase 2B — saúde e recursos | Implementada e validada | Saúde durável, reservas e cadastro atômico; suíte Linux/Windows, Docker real e race; decisão 65 |
| Fase 2C1 — incidentes compartilhados | Implementada e validada | Componentes, recuperação observada, concorrência e recaída; suíte Linux/Windows, Docker e race; decisão 66 |
| Fase 2C2 — decisões exatas | Implementada e validada | Decisões tipadas, reuso via Policy/Trust, resolução e PR; suíte Linux/Windows, Docker e race; decisão 67 |
| Fase 2D — reação a fatos novos | Implementada e validada | Fila e admissão atômicas, continuidade e avisos; suíte Linux/Windows, Docker, race e revisão; decisão 68 |
| Fase 3A — conversas compartilhadas | Implementada e validada | Sala por demanda/incidente, autoria e acesso; suíte Linux/Windows, Docker, race e revisão; decisão 69 |
| Fase 3B — decisões na conversa | Implementada e validada | Perguntas, confirmações tipadas, orientações com escopo e autoridade atual; bateria completa e navegador registrados em VALIDACAO.md |
| Fase 3C — revisão após retomada | Implementada e validada | Ciclo independente, inbox e avisos; suíte Linux/Windows, Docker, race, navegador e revisão; decisão 71 |
| Fase 4A — fatos e ações viáveis | Aguardando retomada | Apenas levantamento inicial, sem código parcial; considerar a 3C e a retomada de pré-requisitos de 14/12 já validadas |
| Fase 4B — avaliação reproduzível | Aguardando validação da 4A | Casos anonimizados, snapshots e reprodução sem gasto de modelo |
| Fase 4C — testabilidade e saída | Pré-requisitos antecipados e validados em 14/12 | Catálogo de bases, material complementar e reconferência entregues; restante de testabilidade, evidência externa e encerramento ainda depende da sequência 4A/4B |
| Frente P — produtos | Dependências externas em levantamento | Nenhum repositório de produto alterado |
| Fase 5 — Google Chat | Depende do chat interno e configuração externa | Nenhuma integração externa criada |

### Retomada — pré-requisitos e alcance dos testes, 14/12/2026

Depois da análise dos casos de produção, o proprietário autorizou antecipar parte da
testabilidade da fase 4C: a análise deve conferir as bases mencionadas no pedido contra
o cadastro e o cofre, e identificar arquivos citados ou necessários à reprodução que
não foram fornecidos. Faltas devem pedir material ou cadastro a uma pessoa, antes do
desenvolvimento. O pedido original permanece preservado; material complementar precisa
de autoria, registro e nova conferência. Nenhuma base padrão substitui silenciosamente
a base solicitada. Cadastro no cofre comprova disponibilidade da configuração, não
conectividade nem aprovação de um teste.

A sequência desta retomada é independente da 4A e será validada uma parte por vez:

1. Catálogo de bases de teste por produto, identificadores públicos e variáveis no cofre,
   cadastro no painel, rotação atômica e invalidação de provas anteriores pertinentes.
2. Declaração estruturada de pré-requisitos pela análise, conferência pelo controlador,
   seleção do ambiente, pendência humana e envio de material complementar com retomada.
3. Testes focados no pedido e nos efeitos da mudança; homologação com avaliação mais ampla
   da rotina. Regressão causada pela demanda exige correção; problema comprovadamente
   anterior e fora do escopo segue para decisão humana pelos mecanismos existentes.

Não há mudança automática nos cadastros ou nas demandas de produção nesta implementação.
O alcance comprovado de cada parte e suas limitações serão registrados após a validação.

Parte 1 concluída e validada no commit `b2da3d3`: catálogo, cofre, painel e preservação
de identidades legadas. Passaram suíte completa Linux, vet/build, Windows, integrações
Docker, navegador e revisão independente. Parte 2 concluída e validada no commit `13f48ae`: pendência,
seleção, suplementos e reconferência, com suíte Linux completa, vet/build, Windows,
Docker, race, navegador e revisão independente. Parte 3 concluída e validada: foco dos
testes, homologação mais ampla, decisão humana para problema material anterior e
conferência física dos artefatos usados para resolver achados. Passaram suíte completa
Linux, vet/build, Windows, Docker e revisão independente; detalhes em VALIDACAO.md.
A separação de foco das etapas não muda por conta própria os gates administrativos.

Esta retomada está fechada, sem código parcial. Antes do uso real, implantar a versão,
cadastrar os perfis das bases com valores no cofre e conferir se o kit do produto consome
essas variáveis, sem conexão fixa. Não houve implantação, mudança de cards, acesso real
Firebird ou alteração de repositório de produto nesta retomada. Nesta entrega há uma
base selecionada por demanda; casos que realmente exigem várias bases pedem intervenção.

### Ponto de interrupção e retomada — 13/12/2026

Por solicitação do proprietário, o trabalho para no fechamento da **fase 3C**. O último
commit de implementação é **ac8c0b9**, na branch `praxis_v2`. Todas as partes de 1A a 3C
foram concluídas com validação entre elas; a fase 0 conserva as pendências operacionais
indicadas na tabela. A bateria final da 3C passou: suíte completa Linux, vet/build,
Windows/API/core/web/cmd/build, testes Docker, race, Node/Compose e navegador. Os detalhes
e os limites de comprovação estão em [VALIDACAO.md](VALIDACAO.md).

A 4A foi apenas estudada: seus agentes foram interrompidos antes de editar código.
Não existe implementação parcial para integrar, descartar ou terminar. A retomada deve
começar pela **4A**, com agente dedicado e revisão independente; concluir a bateria e
registrar o commit antes de iniciar 4B, 4C, a parte independente da frente P e a fase 5.
Não é necessário reimplementar ou revalidar indiscriminadamente as fases concluídas.

Orientação técnica do levantamento da 4A, ainda não implementada:

- Uma projeção factual limitada deve alimentar dossiê, entrada do modelo e ferramentas
  de consulta/simulação, sem alterar estado, reconstruir histórico gravando dados,
  reservar contas ou consumir orçamento de execução.
- Referências estruturadas precisam conferir demanda, execução, commit e propriedade
  da evidência. Execução de ProofDoc não pertence diretamente à demanda. Timeout ou
  coleta incompleta não comprovam aprovação; checkpoint exige artefato íntegro real.
- Recomendação precisa passar pelo mesmo controle factual ao registrar e antes de agir,
  inclusive no aceite humano de recomendação, Policy e Trust. Preservar admissão da 2D,
  permissões e serviços existentes. Texto legado continua legível, sem dispensar as
  condições para uma aplicação nova. Recusar uma recomendação não deve exigir que ela
  seja executável.
- Conferir opções indisponíveis, fontes ausentes, orçamentos e preservação das identidades
  de teste/homologação. Horários vêm do controlador no fuso configurado. Não prescrever
  alteração de código como fato confirmado sem evidência; usar codeask quando necessário.

Código concluído não significa implantação concluída: não houve alteração da produção,
execução por modelos pagos nem ajuste de repositórios de produtos. Ainda será necessário
um piloto para medir redução de bloqueios e a aproximação dos 80%; PR com ressalva continua
fora do indicador principal. Ativação do Google Chat e testes com recursos físicos ou
credenciais reais permanecem dependências externas.

## 1. Diagnóstico e alcance da meta

A autonomia precisa transformar uma parada em uma destas saídas: executar uma ação já
autorizada e verificar seu efeito; obter uma decisão humana que falta; encaminhar uma
melhoria do produto ou da plataforma; ou encerrar com uma entrega honesta do que foi possível.

O relatório fornecido cobre a produção de 24/11 a 13/12, com instantâneo às 08:50 de Brasília.
Seus dados agregados mostram:

| Medida | Valor no relatório | Implicação |
|---|---:|---|
| Cards reais com alguma execução | 77 | Denominador histórico, deduplicado por card |
| Cards com PR aberto | 29, ou 38% | Aproximação disponível; ainda não comprova que todos estavam prontos para revisão |
| Concluídos manualmente sem PR | 7 | Trabalho aproveitado, fora da meta de PR |
| PR sem parada além da aprovação da proposta | 6, ou 8% | Medida de autonomia, distinta da meta principal |
| Cards reais bloqueados analisados | 22 | Outros dois dos 24 eram testes da plataforma |
| Bloqueados com causa principal de plataforma, cadastro ou ambiente | 17 de 22 | Aumentar ciclos ou trocar modelo isoladamente não remove essas causas |
| Horas em demandas bloqueadas | 224 de 447 | Cerca de metade do esforço está acumulada nas paradas |
| Cards reais cancelados com execução | 19 | Não estudados a fundo; essenciais para explicar o restante do funil |

Esses números vêm do relatório, não de uma nova consulta à produção. A conferência local
valida mecanismos do código, não a versão implantada, as execuções nem as inferências das fichas.
Os nomes, endereços, logs e fichas de produção permanecem fora deste documento versionável.

Resolver os 17 bloqueados por causas externas à demanda levaria, hipoteticamente, de 29
para 46 PRs entre 77 cards: cerca de 60%. Não é uma previsão de conversão. A meta exige
também entender cancelamentos, falhas de publicação, qualidade dos PRs e demandas ainda não
executadas. Não há evidência para prometer 80% apenas com a liberação dos cards atuais.

### Como medir sem favorecer artificialmente o resultado

- Acompanhar coortes por data de entrada, produto e tipo, deduplicando recriações do mesmo card.
  Congelar a coorte e publicar também sua idade, pendências e tempo até PR.
- Numerador principal: PR pronto, com verificações e pareceres exigidos sobre a versão final,
  sem pendência de comprovação humana aceita como ressalva. Merge continua humano.
- Denominador principal proposto: todas as demandas reais de desenvolvimento recebidas na
  coorte. Desistência, cancelamento e impossibilidade não saem do denominador depois do resultado.
  Demandas de teste da plataforma e investigações explicitamente abertas como investigação
  têm funis separados. Publicar também o total geral de entradas para tornar essa separação visível.
- A taxa histórica de 38% usa apenas cards com execução; levantar a série desde a entrada
  antes de comparar com a nova taxa. Não apresentar denominadores diferentes como evolução.
- Mostrar separadamente: PR com ressalva, investigação respondida, transferência ao time,
  encerrada sem conclusão, cancelada e ainda em execução/espera.
- Métricas auxiliares: intervenções humanas por PR, minutos humanos, reincidência da mesma
  causa, tempo de espera, horas e custo por resultado, ações autônomas que realmente resolveram
  a causa, aceitação dos PRs, retrabalho após revisão humana e regressões após merge.

## 2. O que já existe e o que falta

| Capacidade | Estado no checkout | Trabalho necessário |
|---|---|---|
| Autorizações por situação, escopo e ação; confiança por produto | Implementadas | Decisões aplicáveis à causa concreta, com validade e resultado observado |
| Registro de tentativas e escada contra repetição | Implementados | Reconhecer a causa através de etapas e conjuntos diferentes de falhas |
| Troca de harness/modelo | Implementada em análise e desenvolvimento | Usar quando há dificuldade de execução ou raciocínio; não para tentar obter aprovação |
| Causas recorrentes e propostas de cadastro | Implementadas | Agrupar por componentes da falha; propostas não dependerem de um agrupamento exato raro |
| Prova de preexistência | Implementada para Linux | Identificar a falha efetiva por caso; distinguir timeout de defeito; projetar prova Windows |
| Chat e perguntas a responsáveis | Implementados | Conversa compartilhada por demanda/incidente; decisão estruturada e reutilizável |
| Entrega com ressalva e desistência | Implementadas | Detectar limites na análise; esclarecer saídas antigas e impedimentos definitivos |
| Dreno e recuperação de contas | Implementados | Uso operacional, recuperação de estados antigos e comprovação de eficácia |
| Reavaliação após eventos | Implementada parcialmente | Cobertura durável de todo fato novo relevante, mesmo em paradas antigas |
| Recursos compartilhados | Implementados | Cadastro correto e cobertura dos demais consumidores da mesma infraestrutura |

Pontos conferidos que orientam a implementação:

1. [resource.go](../internal/core/resource.go), `FullyWaived`, considera todo item que não
   seja `ignore` como impeditivo, sem estado de resolução comprovada. `cases` é opcional em
   [preexisting.go](../internal/core/preexisting.go). A filtragem já existe; falta alimentá-la
   e dar significado preciso à decisão em todo o caminho.
2. [proof.go](../internal/engine/proof.go), `proofRun`, procura nomes no texto de saída; sem
   casos, uma falha de comando pode contar como a falha declarada. Timeout correspondente
   também pode contar. Isso não prova que um caso funcional específico falhou.
3. [stopprint.go](../internal/core/stopprint.go) inclui situação, etapa e conjunto de
   verificações. [recurring.go](../internal/engine/recurring.go) exige a mesma impressão.
   A mesma verificação pode, portanto, ficar dividida entre vários grupos.
4. [registry.go](../internal/engine/registry.go), `ruleProposal`, exige incidente classificado
   como timeout de verificação. O mesmo timeout apresentado como limite de ciclos ou problema
   preexistente não chega por esse caminho. `RuleCheckLimit` usa durações interrompidas: 1.200 s
   é um limite inferior, não a duração completa que justificaria um novo teto.
5. [engine.go](../internal/engine/engine.go) devolve falhas ao retrabalho e ao orçamento de
   iterações; desenvolvimento `blocked` comum retorna antes de aplicar o patch. Preexistente
   e critério não verificável já têm preservação específica e devem continuar funcionando.
6. O preparo usa `Workspace` vazio como condição para executar; em
   [git.go](../internal/gitops/git.go), os campos são preenchidos em momentos diferentes.
   A retomada precisa validar a preparação completa, não apenas a existência do caminho.
7. Revisão, lista de arquivos tocados e dossiê usam diferenças a partir de `TargetSHA`.
   Se origem e destino divergem, mistura-se mudança da demanda com diferença entre branches.
8. O chat é vinculado a `Owner`, em [chat.go](../internal/core/chat.go) e
   [api/chat.go](../internal/api/chat.go). O acesso de auditoria não o transforma em sala de equipe.
9. O reconciliador de [health.go](../internal/engine/health.go) tem janela de 24 h. Entretanto,
   `endProof` já tenta reabrir a coordenação por evento. É preciso testar os caminhos de teto,
   falha, reinício e versões antigas; seria incorreto dizer que falta todo gatilho após prova.

## 3. Como o coordenador deve decidir

```mermaid
flowchart TD
    A[Parada ou fato novo] --> B[Identificar causa e reunir evidências]
    B --> C{Há decisão válida para este caso?}
    C -->|Sim| D[Conferir condições, permissões e orçamento]
    D --> E[Executar ação e observar resultado]
    E -->|Resolveu| F[Retomar e registrar efeito]
    E -->|Não resolveu| G[Atualizar tentativa e escolher próximo caminho]
    C -->|Não| H{É possível superar o bloqueio?}
    H -->|Com ação operacional autorizada| D
    H -->|Falta decisão ou conhecimento| I[Conversa compartilhada com humanos]
    H -->|Exige melhoria do ambiente ou produto| J[Incidente e trabalho de melhoria ligado]
    H -->|Não há caminho viável| K[Conferência humana ou encerramento sem conclusão]
    I --> B
    J -->|Condição corrigida e verificada| B
    G --> H
```

### Matriz de ações

| Situação | Caminho do coordenador | Condição para avançar |
|---|---|---|
| Limite atualizado no cadastro | Aplicar limites à demanda coberta pela autorização | Comparar snapshot e cadastro; verificar resultado da nova execução |
| Falha conhecida e dispensada por humano | Reaplicar a decisão exata e válida | Mesma falha, escopo, ambiente e condição; casos restantes continuam obrigatórios |
| Falha transitória de infraestrutura | Repetição limitada, no orçamento operacional | Sinal concreto de transitoriedade; sem repetição ilimitada |
| Defeito reproduzido com correção viável | Mais ciclo com plano objetivo | Evidência do defeito, mudança de abordagem e orçamento disponível |
| Dificuldade do agente em análise/desenvolvimento | Próximo degrau de harness/modelo | Rota viável, identidades independentes e tentativa diferente registrada |
| Base ou suíte quebrada para vários cards | Incidente do produto e proposta de correção | Suspender somente trabalho dependente; provar recuperação antes de liberar a fila |
| Contradição de regra ou critério de aceite | Pergunta ao responsável, em conversa compartilhada | Decisão humana explícita; versão aceita incorporada ao pedido pelas ações permitidas |
| Falta de impressora, certificado ou integração acessível | Verificação externa, ressalva ou encerramento | Plano real de comprovação, responsável e prazo; ausência de teste nunca vira aprovação |
| Falta de dado sintético ou instalação mal preparada | Trabalho de preparação do produto | Não classificar como impossível algo que o produto pode preparar |
| Impedimento definitivo ou tentativas esgotadas | Encerrar sem conclusão e entregar o que existe | Motivo, evidências, trabalho preservado e condição de reabertura |

O modelo escolhe entre opções. O controlador determina se a opção existe e se pode executá-la.
A confirmação humana de um comando no chat usa a identidade de quem confirma. Ação autônoma
usa a autorização correspondente. Texto lembrado pelo modelo não concede permissão.

### Memória operacional de decisões

Estender autorizações e causas existentes, sem criar outro mecanismo concorrente de permissão.
Separar **decisão de domínio** (o que deve acontecer), **autorização operacional** (o que pode
ser feito automaticamente) e **evidência** (o que aconteceu). Uma não substitui a outra.

Uma decisão reutilizável deve registrar:

- Autor autorizado, data, conversa de origem, motivo e versão; responsável pela revisão.
- Produto, tipo de demanda, causa, verificação e casos envolvidos; abrangência entre demandas
  somente quando explicitamente concedida. Decisão de negócio particular não se torna regra global.
- Ação autorizada, parâmetros, etapa de destino, tetos, validade, revogação e condições de invalidação.
- Evidências vinculadas a commits, versão da suíte, imagem e ambiente; resultado das aplicações.
- Tratamento quando uma nova falha aparece: excluir somente o que a decisão cobre e pedir
  decisão para o restante. Sem correspondência inequívoca, propor associação para uma pessoa.

Exemplo: uma pessoa autoriza temporariamente tratar fora da demanda o caso X, cuja falha foi
reproduzida no baseline comparável. Outro card com a mesma falha pode usar a decisão dentro
do escopo autorizado. Um novo erro no caso X, alteração no teste ou expiração invalida o reuso.
A revisão da autorização não apaga seu histórico nem os resultados antigos.

### Causas de demanda e incidentes de produto

Manter a impressão detalhada para auditoria e acrescentar componentes: recurso compartilhado,
verificação, caso, classe de erro e versão do ambiente. Uma parada pode ter várias causas.
O agrupamento de incidentes não pode unir todas as falhas de uma suíte como se fossem iguais.
Falhas diferentes continuam separadas para dispensa, mesmo que compartilhem o mesmo incidente.

O incidente reúne cards afetados, impacto, responsável, conversa, decisões, mitigação e critério
de recuperação. Estado sugerido: aberto, mitigado, em correção, recuperação em teste, resolvido.
Ausência de novas execuções não prova recuperação. Encerramento por inatividade deve ser
distinguido de resolução comprovada.

## 4. Plano de entrega

Cada fase termina com uma demonstração observável e pode ser entregue em PRs menores. A tabela
é ordem de dependências, não compromisso de prazo. O tamanho do isolamento de dados e da
compilação desktop precisa de investigação nos repositórios dos produtos.

| Fase | Resultado | Responsável principal | Depende de |
|---|---|---|---|
| 0 | Baseline confiável e mitigação operacional dos bloqueios | Operação, donos dos produtos e QA | Inventário atual |
| 1 | Execuções convergem, preservam trabalho e gastam o orçamento correto | Time do Praxis 2 | Fase 0 para validar casos reais |
| 2 | Causas conhecidas e decisões humanas são reutilizadas com evidência | Time do Praxis 2 | Contratos da fase 1 |
| 3 | Vários humanos resolvem o mesmo bloqueio no chat interno | Time do Praxis 2 e donos dos produtos | Identificadores e decisões da fase 2 |
| 4 | Autonomia graduada, avaliação do modelo e saídas antecipadas | Time do Praxis 2, QA e negócio | Fases 1 a 3 |
| P | Produtos preparados para execução repetível e testável | Times de cada produto | Começa na fase 0; evolui junto das demais |
| 5 | Google Chat como outro canal da mesma conversa | Time do Praxis 2 e administração Workspace | Chat interno e decisões estáveis |

### Fase 0 — confirmar o estado e reduzir o desperdício atual

1. Conferir versão implantada, cadastro atual, snapshots, autorizações, responsáveis e paradas.
   O instantâneo não autoriza aplicar em lote ações que podem ter ficado obsoletas.
2. Medir uma execução controlada da suíte web. O relatório sugere 2.400 s para navegação e
   180 min para etapa; para compilação desktop ampla, 10.800 s e 360 min. São mitigações
   candidatas, não valores definitivos. Ajustar à medição e aplicar os limites nos cards
   identificados, sem aumentar ciclos indiscriminadamente.
3. Cadastrar o mesmo recurso compartilhado nos produtos que usam a mesma base. Começar com
   capacidade conservadora, conferir operações em curso e coordenar outros consumidores
   externos ao Praxis 2. A trava atual usa o cadastro vigente para novas etapas, mas não
   interrompe etapas em andamento e não inclui análise/provas em todos os caminhos.
4. Preparar dados de teste rastreáveis e limpeza restrita ao que os testes criaram. Na base
   compartilhada, não apagar registros pela aparência ou por um comando genérico de limpeza.
5. Alinhar instruções de instalação de scripts e migrations com o mecanismo real do produto.
   `Aplicar limites` copia somente tempos. Instrução, gate ou branch do cadastro não é
   transplantado silenciosamente para uma demanda iniciada; usar orientação autorizada no
   card e, para mudança estrutural incompatível, novo fluxo com vínculo ao anterior.
6. Usar o dreno já implementado nas implantações. Recuperar paradas antigas de conta e de
   preparo pelo caminho apropriado, sem editar diretamente o banco para fazê-las parecer prontas.
7. Conferir as 19 demandas reais canceladas e os PRs publicados, em especial a diferença
   efetiva entre origem e destino. O levantamento complementa o relatório, ainda não foi feito.

**Aceite:** cada card real parado tem causa, próximo passo, responsável e condição de retomada;
uma suíte controlada mede a duração completa; nenhuma retomada é justificada apenas por
"vamos tentar de novo". Os cards de teste da plataforma não entram no indicador de cobertura.

### Fase 1 — execução, orçamento e integridade da entrega

**1A. Separar os orçamentos.** Retrabalho funcional, repetição operacional e integração com
a branch de destino têm contadores próprios. Timeout, queda de ambiente e avanço do destino
não gastam ciclo funcional. Continuam limitados por tentativas, horas, custo e tempo de espera.
Mesma causa sem condição nova não reabre desenvolvimento por reflexo. Uma correção que não
muda o código também não pode escapar dos tetos repetindo pareceres.

Separar tempo do agente, preparação/transferência, gates e coleta, mantendo teto global
explícito. Devolver o motivo estruturado, casos reprovados e referências da evidência, com
log como complemento. Trocar a instrução de repetir toda suíte por testes focados suficientes
durante o desenvolvimento; o controlador continua responsável pelas verificações oficiais.
Uma alteração de suíte/gate obrigatório exige o processo normal do produto.

Apontamentos de testes e homologação recebem identificador estável, critério afetado,
reprodução e estado: aberto, corrigido, confirmado ou decisão pendente. Cada rodada consolida
os defeitos conhecidos e distingue regressão nova, descoberta tardia e observação. Rebaixar
ou promover um apontamento exige justificativa; a rodada em que foi descoberto não elimina
um defeito real. Esse contrato dá ao coordenador uma base para reconhecer impasse sem arbitrar
o aceite pelo número de aprovações de cada harness.

**1B. Preservar andamento sem aprová-lo.** Guardar checkpoint de desenvolvimento em fim
bloqueado, parecer inválido e interrupção recuperável. Usar coleta com prazo próprio e
validações de caminhos, tamanho, links, segredos e base; na VM, tratar tudo como dado não
confiável. Timeout ou máquina perdida podem impedir a coleta: mostrar o último checkpoint
disponível, sem prometer recuperação integral.

Checkpoint é artefato de trabalho não aprovado, restrito à demanda e etapa. O controlador
decide sua aplicação em sessão nova de desenvolvimento; não atribui `TestedSHA` ou
`ReviewedSHA`, nem fornece aprovação anterior a código modificado. Corrigir e verificar
a permissão de `/progress` nos modos nativo, container e VM. Dreno evita perda nas
implantações; pontos de recuperação limitam a perda em falhas abruptas.

**1C. Preparo e integração.** Tornar preparo idempotente e validado por estado completo.
Separar três visões: mudanças próprias da demanda, mudanças recebidas do destino e diferença
final que o PR efetivamente propõe. Usar base congelada e proveniência dos commits/merges;
trocar simplesmente tudo por `merge-base` não elimina commits alheios trazidos pela origem.
Se a estratégia de branches carrega mudanças de outras demandas, exigir decisão do dono do
produto sobre a estratégia, sem alterar branches existentes por conta própria.

Após integração ou resolução de conflito, validar o novo candidato. Pareceres de outro
commit não autorizam publicar. Reaproveitamento de verificações fica restrito ao item abaixo.

**1D. Reuso de verificações.** Começar por builds/testes determinísticos. A chave inclui
árvore/commit candidato, base relevante, comando e configuração, versão da suíte, imagem,
dependências, fixtures, versão do ambiente e decisões de dispensa. Nunca incluir valores de
segredo na chave ou log. Banco compartilhado mutável e dependência externa impedem o reuso
até haver isolamento e identidade suficiente. Resultado interrompido não é cache de sucesso.

**Áreas:** `internal/engine/engine.go`, `internal/runner/`, `internal/gitops/`,
`internal/core/`, armazenamento de execuções e `scripts/start.*`.

**Aceite:** falha operacional não consome ciclo funcional; uma retomada recupera trabalho
válido sem promovê-lo a aprovado; preparo interrompido converge; nova falha continua barrando;
conflito exige validação do resultado; cache não reaproveita resultado após mudança de ambiente.

### Fase 2 — evidência, incidentes e decisões reutilizáveis

**2A. Contrato de resultado por caso.** Introduzir resultado normalizado dos adaptadores:
identificador estável do caso, passou/falhou/não executado, tipo e assinatura de falha,
duração e referência de evidência. Texto aparecendo no log não comprova reprovação. Sem
identificação adequada, manter o resultado como indeterminado para dispensa automática.
Ferramentas sem granularidade admitem somente decisão humana explícita sobre o alcance.

**2B. Saúde por produto.** Rodar baseline a partir de evento relevante, com deduplicação,
limite de custo e concorrência; uma ronda limitada detecta deriva. Registrar baseline de
origem quando necessário e destino para integração, sempre com commits e ambiente comparáveis.
Comparação explica onde a falha existe; não muda a política de aceite automaticamente.

Toda execução que acessa recurso compartilhado precisa da mesma reserva: etapas, gates,
provas e verificações de saúde, incluindo análise quando ela usa esse recurso. Não basta
conter a fila de demandas se o diagnóstico dispara suítes concorrentes por outro caminho.

Timeout reproduzido prova insuficiência de orçamento naquele contexto, não falha de todos
os testes da suíte. Durações cortadas entram como medições incompletas. Propor nova medição
controlada quando todas as observações terminam no teto. Planejar prova Windows em ambiente
isolado, com a mesma reserva de recursos e sem interferir na VM da demanda.

**2C. Incidente comum e decisão exata.** Usar os componentes de causa da seção 3. Estados
de um problema distinguem declaração, decisão e resolução comprovada. Item mandado resolver
só deixa de bloquear depois da evidência de resolução; "resolver" não significa "resolvido".
Uma decisão válida chega ao filtro do gate, ao contexto das etapas, ao validador e ao PR.
Caso novo ou regressão nova continua bloqueando. Migração de decisões antigas amplas não
inventa casos que nunca foram registrados: mantém o histórico e solicita delimitação quando necessária.

Execução dividida em duas entregas sequenciais, ambas com bateria completa: **2C1** reúne
componentes em incidentes e exige evidência de recuperação; **2C2** acrescenta decisões
exatas, sua validade, aplicação e migração das dispensas. A primeira não concede dispensa.

**2D. Reação a fatos novos.** Ampliar a fila durável existente: prova concluída, ambiente
restaurado, cadastro alterado, decisão humana, autorização, conta recuperada ou atualização
relevante da plataforma podem reavaliar a parada atual, mesmo antiga. Invalidar diagnóstico
obsoleto e reconstruir os fatos; não executar resposta velha automaticamente.
Usar chave do evento e versão da parada para não repetir ação após reinício. Percorrer todos
os cards afetados em lotes com continuação, sem perder os excedentes do primeiro lote.

**Áreas:** `core/preexisting.go`, `core/resource.go`, `core/stopprint.go`, `core/registry.go`,
`engine/proof.go`, `engine/recurring*.go`, `engine/registry.go`, `engine/reevaluate.go`,
`engine/policy.go`, store e adaptadores de `deploy/navegador` e `deploy/robo`.

**Aceite:** uma falha comum em várias etapas gera um incidente, sem unir falhas diferentes;
uma decisão é reutilizada apenas onde cabe; um erro novo permanece visível e bloqueante;
parada antiga recebe reavaliação quando a condição muda; teste Windows sem capacidade de
prova aparece como indisponível, nunca como recomendação executável.

### Fase 3 — chat interno compartilhado

Execução em entregas sequenciais, com bateria completa em cada uma: **3A** estabelece
as conversas de equipe, autoria, participação e histórico; **3B** liga as perguntas do
coordenador, confirmações tipadas e orientações às etapas, com revisão na parada atual;
**3C** acrescenta o pedido de revisão depois de uma ação já ter retomado a demanda,
inclusive quando ela foi pausada. Essa separação técnica conserva o objetivo completo:
discordar não desfaz uma ação nem interrompe execução implicitamente. Mensagem comum
não executa ação.

Uma conversa por demanda e uma por incidente comum, ligadas entre si. Preservar chats
privados atuais como privados. Participantes e leitura de evidências seguem permissões
explícitas; convidar alguém à conversa não concede administração nem acesso a segredos.

O coordenador abre uma pergunta contendo: bloqueio, impacto, evidências, tentativas,
decisão necessária, alternativas e sua recomendação. Reutilizar responsáveis, substitutos,
corresponsáveis, avisos e prazos já existentes. Várias pessoas podem investigar e responder;
a decisão final é de quem tem permissão, não uma votação nem a última mensagem enviada.

Fluxo de exemplo:

1. Coordenador: "O caso X bloqueia seis demandas. A falha reproduziu no baseline. Podemos
   tratar X fora delas até a correção do teste? Os outros casos continuarão obrigatórios."
2. QA acrescenta evidência; o responsável do produto esclarece o impacto.
3. O coordenador prepara uma decisão com escopo, prazo e ação. A pessoa autorizada confirma
   no próprio chat: só este card, ou as demandas abrangidas pela situação delimitada.
4. O controlador grava a decisão, aplica onde permitido e devolve resultados: retomou,
   continua bloqueada por outra causa ou precisa de nova evidência.

Mensagens são conversa; decisões são registros tipados. Discordância reabre a decisão para
o responsável. Confirmação concorrente ou atrasada recebe o estado atual, sem sobrescrever
o que já foi decidido. Confirmações executam uma única vez. Ação segura explicitamente
pedida pode seguir o comportamento atual do chat; alteração de regra, escopo, ressalva,
cadastro e autorização permanente exige a confirmação da decisão concreta.

Orientações passam a ter destinatário de etapa, validade, origem e relação com a decisão.
A etapa recebe o resumo estruturado pertinente, não todo o debate indiscriminadamente.
Manter identidades independentes e o compartilhamento de histórico já definido na decisão 27.

**Áreas:** `core/chat.go`, `core/question.go`, `engine/chat*.go`, `engine/questions.go`,
`engine/actions.go`, `store/chat.go`, `api/chat*.go`, `api/questions.go` e `web/app.js`.

**Aceite:** duas pessoas conversam no mesmo bloqueio; apenas a pessoa autorizada decide;
duas confirmações não duplicam ação; a decisão chega aos cards afetados; um participante
sem permissão não ganha acesso administrativo pelo contexto ou pela resposta do modelo.

**Complemento 3C:** uma pessoa pode pedir revisão de uma decisão anterior mesmo quando
a demanda já voltou à fila, está executando, foi pausada ou encerrou seu fluxo. O pedido
tem autor, motivo, decisão de origem, responsável e estado próprios; não desfaz o efeito,
não aprova nada e não pausa nem reabre desenvolvimento implicitamente. Deve conservar as
perguntas de bloqueio atuais, inclusive quando há nova parada durante a revisão, e usar os
avisos e permissões existentes. O responsável registra a resposta; eventual mudança efetiva
continua exigindo o serviço e a confirmação apropriados. Reinício e reentrega não duplicam
pedido ou efeito. Prazo vencido não equivale a aceite.

### Fase 4 — autonomia graduada, testabilidade e saída

**4A. Entrada do modelo baseada em fatos.** Entregar histórico da causa, decisões vigentes,
limites congelados versus atuais, durações completas versus interrompidas, trabalho realmente
persistido, provas anteriores, dependências, orçamento e opções executáveis. Expor simulação
da ação antes da recomendação. Evidências referenciam entidades existentes e horários são
formatados pelo controlador no fuso configurado. A confiança declarada pelo modelo não basta.

Recusar ações inexistentes ou inviáveis, inclusive prova Windows ainda indisponível e
atualização de fontes quando não há fonte cadastrada. Análise de código por encomenda,
já existente, serve às dúvidas técnicas; o modelo não prescreve correção de código como
fato confirmado quando não o examinou.

**4B. Avaliar antes de ampliar.** Montar casos anonimizados das paradas e avaliações humanas,
com os fatos disponíveis no instante da decisão. O estado atual não reconstrói fielmente
todas as paradas antigas; marcar casos incompletos e começar a guardar snapshots de decisão.
Separar casos de calibração de casos de avaliação. Medir ação aplicável, evidência correta,
escalonamento adequado, custo e resolução posterior, não apenas concordância com uma ação humana.

Reproduzir com ferramentas falsas e sem gasto de modelo nos testes. Comparação paga entre
modelos é uma execução operacional posterior com orçamento explícito. O relatório de 13
análises justifica cautela naquele cenário, mas não estabelece superioridade universal de harness.

Liberar inicialmente ações determinísticas e autorizações estreitas. Depois, mais ciclos e
troca de rota em análise/desenvolvimento, por produto e classe de causa. Teste e homologação
não trocam de identidade para procurar um parecer favorável. Uma segunda avaliação de impasse
deve ser explícita, auditada e preservar o defeito registrado até sua resolução.

**4C. Testabilidade já na análise.** Cada critério indica método, evidência esperada e recurso
necessário: automatizável agora; automatizável após preparar o produto; depende de conferência
externa; ou inviável nas condições disponíveis. Falta de fixture não é automaticamente impossibilidade.
Periférico, certificado e integração reais podem exigir participação humana; simulador não
prova a interação real quando essa interação é o próprio critério.

Três saídas distintas:

- **Conferência humana planejada:** responsável executa o teste externo sobre a versão e
  artefato identificados; evidência traz resultado e autoria. Até lá é pendência de comprovação.
- **PR com ressalva:** escopo tecnicamente útil, demais verificações satisfeitas e decisão
  autorizada sobre o que falta. Permanece identificado, separado do indicador principal.
  Defeito conhecido e reproduzível não vira "não verificável" para usar essa saída.
- **Encerramento sem conclusão:** critério central sem caminho viável ou tentativas razoáveis
  esgotadas. Relatório com causa, trabalho preservado, evidência, responsável para recebê-lo e
  condição de reabertura. Não forçar tentativas inúteis apenas para alcançar um contador.

Revisar a condição atual de desistência quando há critério não verificável pendente, sem
aceitar o critério por tabela. Propor encerramento antecipado por impedimento definitivo
com confirmação humana; eventual autonomia exige política própria e verificação objetiva.
Prazo de espera não atendido nunca significa aceitação.

Investigações têm resultado "resposta entregue" e critério de completude próprio, mesmo
quando confirmam defeito. Não convertem automaticamente uma rota manual em desenvolvimento,
nem geram PR em demanda movida por humano.

**Áreas:** `engine/coordmodel.go`, `engine/tools.go`, `engine/dossier.go`, `core/coordination.go`,
`core/ladder.go`, `engine/route.go`, `engine/trust.go`, `core/unverifiable.go`,
`engine/unverifiable.go`, `engine/testkind.go`, prompts, API e painel.

**Aceite:** o coordenador pede uma decisão quando ela falta, troca rota só quando isso pode
ajudar, não repete ação sem condição nova, e encerra honestamente o que não consegue concluir.
No piloto, nenhuma recomendação de efeito material sem evidência válida pode executar.

### Frente P — preparar os projetos para o Praxis 2

| Prioridade | Produto web | Produto desktop | Entrega verificável |
|---|---|---|---|
| P0 | Conter concorrência na base; fixtures por execução; busca por ID criado; limpeza idempotente | Instalação de teste com base explícita; scripts/procedures com aplicação e conferência documentadas | Duas execuções não alteram o resultado uma da outra |
| P1 | Base isolada por execução ou partição segura por teste, antes de paralelizar suítes | Pacote repetível de montagem; XMLs e dados sintéticos por cenário; versão do schema conferida | Restaurar ambiente e executar cenário do zero sem configuração manual |
| P1 | Separar unitários, integração e navegação, com resultados por caso e seleção administrada | Compilar dependências afetadas; medir compilação incremental; separar saída de cada execução | Gate identifica falha real, ambiente e duração; nenhum artefato de outro card contamina o teste |
| P2 | Contratos e simuladores de serviços externos com testes reais complementares | Captura de PDF/QR e impressão virtual; roteiro de impressora física; ambiente próprio para certificado de teste | Cada critério tem evidência adequada ao que afirma comprovar |
| P2 | Medições de desempenho com carga definida e tolerância fundamentada | Limpeza de processos entre agente e gates; isolamento do diretório de build | Execuções repetidas em condições equivalentes produzem resultado consistente |

Base exclusiva do Praxis 2 restaurada periodicamente é mitigação, não isolamento por execução.
Só permite paralelismo após demonstrar ausência de interferência. Printer virtual não prova
saída em hardware específico. Certificado de cliente não entra na imagem; quando permitido,
credenciais de teste usam cofre e entrega restrita, ou a conferência ocorre fora da plataforma.

Melhorias de ambiente e testes viram trabalho próprio, ligado ao incidente e aos cards que
dependem delas. O coordenador prepara título, evidência, impacto, critério de aceite e
prioridade pelo número de cards e horas afetados. Criação automática exige autorização de
escopo; merge segue humano. Corrigir a base compartilhada não vira obrigação implícita de
toda demanda de funcionalidade. A orientação `.praxis` continua pertencendo ao repositório
do produto, com a regra de confiança entre candidato e destino já existente.

**Aceite da frente:** cenário novo pode ser preparado sem dados particulares não disponíveis;
fixtures não dependem da contagem global da base; scripts de reset têm escopo de teste;
builds são reproduzíveis; suíte pode ser paralelizada somente após comprovar isolamento.

### Fase 5 — Google Chat

Usar o mesmo incidente, conversa e serviço de decisões do chat interno. Mapear espaço/thread
externo à conversa; vincular identidade externa à pessoa e às permissões no Praxis 2;
autenticar eventos e deduplicar reentregas. Publicar somente o conteúdo permitido para os
participantes daquele espaço; evidência restrita continua como link autenticado no painel.

O webhook atual é de saída: ele não recebe respostas ou interações. A conversa exige um
aplicativo do Google Chat. Essa distinção é confirmada na
[documentação oficial de webhooks](https://developers.google.com/workspace/chat/quickstart/webhooks).
O canal recebe interações e envia a resposta posterior pela API quando necessário, conforme
[interações do Google Chat](https://developers.google.com/workspace/chat/receive-respond-interactions).
A conexão deve validar a origem das requisições segundo a
[documentação de verificação](https://developers.google.com/workspace/chat/verify-requests-from-chat).

Ações que ainda não tenham confirmação segura no canal abrem a decisão concreta no painel.
Falha do Google Chat não perde a pergunta nem bloqueia o chat interno. Credencial do bot
não representa a autoridade de todos os participantes. Não criar outro coordenador no canal.

**Aceite:** resposta e confirmação externa aparecem na conversa interna, uma ação executa
uma vez e com o autor correto; evento não autenticado é recusado; indisponibilidade externa
mantém a decisão acessível no Praxis 2.

## 5. Ajustes em relação às sugestões do relatório

| Sugestão | Tratamento neste plano |
|---|---|
| Falhou na base: já entra dispensado | Baseline produz evidência; dispensa exige decisão válida e alcance delimitado |
| Mesmo commit: reutilizar todo gate | Reuso só com contexto equivalente; base mutável e dependência externa invalidam a premissa |
| Apontamento tardio não deve reprovar | Registrar por que é novo e se afeta o aceite; defeito real continua exigindo tratamento |
| Trocar diff pela base comum | Separar autoria, integração e diff real do PR; base comum sozinha não remove mudanças alheias |
| Aumentar todos os limites e ciclos | Mitigação medida, tetos distintos e condição nova antes de repetir |
| Ignorar suposto erro preexistente de script do agente | Rodar o comando oficial e corrigir a classificação antes de dispensar o gate |
| Aceitar defeito de interface porque a API barra | Corrigir ou obter decisão explícita de escopo; não usar falta de testabilidade como justificativa |
| Coordenador alterar cadastro sozinho | Preservar a decisão 55: propor ajuste e aplicar por confirmação humana; depois automatizar aplicação dos limites autorizados |
| Anexar material novo após início | Respeitar imutabilidade: preparar fixture permitida ou fluxo novo vinculado; não ampliar o anexo congelado |

## 6. Validação e implantação

Conjuntos mínimos de cenários de regressão, com dados sintéticos e harness falso:

1. Mesmo timeout aparece em várias etapas e cards: um incidente, sem consumir ciclo funcional.
2. Caso dispensado reaparece com texto diferente: decisão válida reaplicada; falha nova não é dispensada.
3. Caso mandado resolver passa de fato: estado atualizado; mera decisão não o declara resolvido.
4. Timeout no baseline: não comprova defeito funcional; medição truncada não é duração completa.
5. Checkpoint com segredo, link ou base errada é recusado; checkpoint válido retoma só desenvolvimento.
6. Cadastro atualizado, prova nova ou conta recuperada acorda parada antiga uma vez, inclusive após reinício.
7. Duas pessoas confirmam a mesma ação: uma execução; identidade sem permissão é recusada.
8. Origem difere do destino: alterações alheias não são atribuídas à demanda e aparecem no controle da publicação.
9. Impressora/certificado indisponível: preparo, conferência externa, ressalva e encerramento têm resultados distintos.
10. Modelo recomenda ação inexistente ou inventa evidência: controlador recusa; resposta útil chega ao humano.

Na implementação, executar as verificações do projeto conforme o escopo: `go test ./...`,
`go vet ./...`, `go build ./cmd/praxis`, `node --check web/app.js` e
`docker compose config --quiet`; exercitar mudanças de runner no ambiente Linux/Windows
correspondente. A elaboração inicial foi documental. Os testes executados durante a
implementação ficam registrados em [VALIDACAO.md](VALIDACAO.md), por parte, incluindo
limites de comprovação. A autorização não inclui implantação ou alteração da produção.

Liberar por produto e classe de causa, primeiro observando, depois em piloto autorizado.
Proposta de critério de avanço: pelo menos 20 situações avaliadas por classe com zero ação
material indevida, verificação humana da qualidade e redução observada de reincidência e
esforço. É um mínimo de piloto, não prova estatística de segurança nem garantia dos 80%.
Preservar botão de desligar ações autônomas, migrações compatíveis e implantação com dreno.

Antes de ampliar, registrar: o que melhorou, o que voltou a parar, custo por resultado e
regressões. Distinguir "a ação foi aceita pela API" de "o bloqueio foi superado". Cadastro
alterado só encerra incidente como resolvido quando a recuperação foi efetivamente comprovada.

## 7. Decisões e limites desta proposta

Confirmado pelo proprietário: meta de PR pronto, ressalvas separadas, chat interno compartilhado
antes de Google Chat e implementação das fases independentes dele, em sequência, com agentes
dedicados e testes entre fases. Escolhas técnicas seguem as recomendações deste plano e são
registradas nas decisões de implementação.

Preservar: merge humano; decisões de negócio humanas; identidades independentes;
controle de segredos; isolamento de execução; snapshots e pedido original; gates e pareceres
sobre o candidato correto; restrições de escrita dos testes e de rotas escolhidas por pessoa.

Decisões de implementação a registrar: semântica dos novos orçamentos; reuso de gates; alcance
de decisões entre demandas; estados de resolução e encerramento antecipado; incorporação de
evidência externa; novo fluxo de investigação. A autorização para implementar não habilita
ações autônomas em produção nem decide as regras de negócio dos cards atuais.

O inventário de produção foi consultado somente para leitura na fase 0; a versão da API
não identifica o commit implantado. Ainda faltam a conferência do código e das suítes dos
produtos, causas dos cancelamentos, conteúdo/aceitação dos PRs, comportamento real dos novos
contratos de evidência e condições de instalação do aplicativo Google Chat. São pendências
operacionais da fase 0, da frente P e da ativação do canal externo.

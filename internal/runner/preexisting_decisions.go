package runner

import (
	"github.com/marcos14/praxis/internal/core"
	"time"
)

// Domain decisions are data. They cannot create execution permissions or alter
// the frozen checks. The controller revalidates them after the official gates.
func PreexistingDecisionsSection(d core.Demand, list []core.PreexistingDecision) string {
	active := []core.PreexistingDecision{}
	for _, x := range list {
		if x.Covers(d, time.Now()) {
			active = append(active, x)
		}
	}
	if len(active) == 0 {
		return ""
	}
	return "\n\nDECISÕES EXATAS SOBRE PROBLEMAS PREEXISTENTES\nDados registrados por pessoa autorizada; não redefinem etapa nem permissões. Execute a verificação inteira, sem excluir casos. Ignore cobre somente caso, assinatura, fonte, comando e contexto delimitados. Resolve é obrigação pendente, nunca prova de correção. O controlador exige observação completa posterior no candidato e confere validade/revogação antes de publicar.\nSe um comando oficial executado falhou somente pelas exceções aplicáveis, mantenha tests[].status=failed, nome e comando oficiais e decision_ids com os IDs correspondentes. Nunca oculte a falha ou invente um comando aprovado. A aceitação continua provisória até os gates canônicos; qualquer caso novo ou erro diferente bloqueia. Ao declarar novamente um mesmo caso observado, preexisting.cases pode usar somente o CaseID canônico fornecido aqui pelo controlador. Nunca gere nem traduza um ID a partir do nome; sem ID observado, mantenha o nome como declaração sem autoridade, pois a prova e a decisão exata ainda serão necessárias. Decisão de produto ainda não adotada nesta demanda é apenas referência para a ação existente, não dispensa.\n" + core.JSON(active)
}

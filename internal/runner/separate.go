package runner

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/marcos14/praxis/internal/core"
)

// The prompts and the schema of a problem older than the demand found after the analysis, treated
// without a person (decision 95; core/autonomy.go, engine/separate.go).

// separatePrompt says whether the stage of d declares under the rule.
func separatePrompt(d core.Demand, stage core.Stage) bool {
	return d.Separate && core.SeparateApplies(d) && core.SeparateStage(stage)
}

// separateLaterNote replaces laterPreexistingNote under the rule: the problem does not stop the stage,
// only the failure of an official check still does.
const separateLaterNote = "\n\nPROBLEMA ANTERIOR À DEMANDA\nUm problema comprovadamente anterior à demanda, sem relação causal com o que ela muda, não para a etapa nem espera uma pessoa: não o corrija, não o esconda e não peça correção ao desenvolvimento por ele. Termine o trabalho e entregue o parecer com o verdict que ele merece (passed ou changes_requested), declarando o problema em preexisting: problem (o que está errado), where (onde ocorre: tela, rotina, teste ou dado; um arquivo que esta demanda alterou nunca é lugar de problema anterior), reproduce (passo a passo e resultado observado), impact (o que ele atrapalha nesta demanda), criteria (os identificadores, como CA2, dos critérios que ele impede de provar; vazia se nenhum), base_evidence (o nome do arquivo que você gravou na pasta de saída com a reprodução sem as alterações da demanda, por exemplo no commit base), problem_id (vazio, ou o identificador P1, P2… quando é um problema de PROBLEMAS ANTERIORES JÁ TRATADOS SEPARADAMENTE) e checks e cases vazios. O controlador confere a reprodução, abre um card de acompanhamento em espera e escreve a decisão no PR/MR; o critério que o problema impede de provar segue com ressalva, para uma pessoa conferir. Sem base_evidence o problema fica só como observação, e o critério precisa ser provado. Um teste que só falha pelo problema que você declarou fica fora de tests: grave a saída num arquivo da pasta de saída e cite-o em base_evidence ou evidence. Arquivo não alterado, área diferente ou descoberta tardia não provam anterioridade; falha causada ou agravada pela demanda é [DEFEITO] e pede changes_requested." + separateGateStop + " Timeout, execução incompleta e falta de pré-requisito não são problema anterior. Problema que já está em PROBLEMAS PREEXISTENTES DECIDIDOS POR UM HUMANO não é declarado de novo. Fora desses casos, deixe preexisting vazio."

// separateGateStop is the exception of separateLaterNote without the comparison with the base: the
// failure of an official check still stops for a person (decision 35).
const separateGateStop = " A exceção, que ainda para a etapa para uma pessoa decidir, é uma verificação obrigatória do produto que falha por um problema anterior: use verdict=blocked, entregue o resto do trabalho e preencha checks (os nomes exatos, como em VERIFICAÇÕES OBRIGATÓRIAS DO PRODUTO) e cases (os casos observados; vazia se não der para separá-los); preserve falhas e evidências, não filtre casos, e só DECISÕES EXATAS delimita o aceite de uma falha."

// separateGateBase replaces separateGateStop with the comparison with the base (decision 96): the
// controller decides the failure of an official check, and the stage neither declares it nor stops.
const separateGateBase = " A falha de uma verificação obrigatória do produto também não para a etapa e não é declarada aqui: o controlador roda a verificação que falhou no commit de destino, sem a demanda; o caso que falha lá do mesmo jeito é anterior à demanda e é separado, e o que passa lá é defeito desta demanda e volta ao desenvolvimento. Se o que você conferiu da demanda está certo e só falha um caso de verificação obrigatória que você comprovou falhar também sem a demanda, aprove: não liste esse comando em tests como failed, grave a saída num arquivo da pasta de saída e cite-o em evidence. Preserve falhas e evidências e não filtre casos; só DECISÕES EXATAS delimita o aceite de uma falha."

// separateClassNote replaces preexistingClassNote under the rule.
func separateClassNote(stage core.Stage) string {
	wide := ""
	if stage == core.Review {
		wide = ", mesmo fora do pedido ou em rotina adjacente,"
	}
	return "Um problema material comprovadamente anterior à demanda" + wide + " vai em preexisting, como diz a seção PROBLEMA ANTERIOR À DEMANDA, e a avaliação segue até o fim: o que ele impede de provar vai em criteria. Não pare por ele nem peça retrabalho por ele; preferência de estilo ou melhoria opcional é [OBSERVAÇÃO]."
}

// laterPreexisting is the section of the stages after the analysis about a problem older than the demand.
func laterPreexisting(d core.Demand, stage core.Stage) string {
	if !separatePrompt(d, stage) {
		return laterPreexistingNote
	}
	note := separateLaterNote
	if d.BaseCompare {
		note = strings.Replace(note, separateGateStop, separateGateBase, 1)
	}
	if d.OpenFollowUps > 0 {
		// The open follow-up cards of the product (20/12/2026): only when there are some.
		note = strings.Replace(note, separateCardsAt, fmt.Sprintf(separateCards, stagePath(d, "input", core.OpenFollowUpsFile))+separateCardsAt, 1)
	}
	return note
}

// separateCardsAt is where the sentence about the open follow-up cards goes in separateLaterNote.
const separateCardsAt = " O controlador confere a reprodução"

// separateCards tells the stage to read the open follow-up cards of the product before it declares.
const separateCards = " Antes de declarar, leia %s, os cards de acompanhamento abertos do produto: se o problema é o de um deles, mesmo descrito com outras palavras, preencha open_card com a ref dele (vazio se nenhum)."

// preexistingClassFor is preexistingClassNote, or its replacement under the rule.
func preexistingClassFor(d core.Demand, stage core.Stage) string {
	if separatePrompt(d, stage) {
		return separateClassNote(stage)
	}
	return preexistingClassNote(stage)
}

// findingClassFor is findingClassNote with the class of a problem older than the demand of the rule.
func findingClassFor(d core.Demand, stage core.Stage) string {
	if separatePrompt(d, stage) {
		return strings.TrimSuffix(findingClassNote(stage), preexistingClassNote(stage)) + separateClassNote(stage)
	}
	return findingClassNote(stage)
}

// SeparatedSection gives the stages after the analysis the problems already treated separately in the
// demand and the reservations of its criteria: testing checks the pending ones itself; review does not
// reprove a criterion with a reservation for not proving it.
func SeparatedSection(d core.Demand, stage core.Stage) string {
	if !separatePrompt(d, stage) || d.Autonomy == nil {
		return ""
	}
	b := strings.Builder{}
	verified := []core.SeparatedProblem{}
	for _, p := range d.Autonomy.Problems {
		if p.Verified {
			verified = append(verified, p)
		}
	}
	if len(verified) > 0 {
		b.WriteString("\n\nPROBLEMAS ANTERIORES JÁ TRATADOS SEPARADAMENTE\nO controlador já tratou estes problemas anteriores à demanda, sem uma pessoa. Não peça correção por eles. Se um deles impede você de provar um critério nesta entrada, declare-o de novo em preexisting com problem_id igual ao identificador dele (por exemplo P1), criteria e o base_evidence desta entrada: o controlador registra a sua confirmação no mesmo problema e não abre outro card.\n")
		for _, p := range verified {
			card := "sem card"
			if p.FollowRef != "" {
				card = "card " + p.FollowRef
			}
			fmt.Fprintf(&b, "- %s (%s, %s): %s. Onde: %s.\n", p.ID, strings.ToLower(core.StageNames[p.Stage]), card, oneLineClip(p.Problem, 400), oneLineClip(p.Where, 200))
		}
	}
	pending := core.PendingReservations(d)
	if stage == core.Testing && len(pending) > 0 {
		b.WriteString("\n\nRESSALVAS PENDENTES DE CONFERÊNCIA\nUma entrada anterior declarou que um problema anterior à demanda impede provar os critérios abaixo. Confira cada um você mesmo: se conseguir provar, a prova vai em evidence e a ressalva cai; se o problema de fato impede, declare-o em preexisting com o critério em criteria e o seu base_evidence, e o critério segue com ressalva; se o que impede é defeito desta demanda, é achado com a base do critério.\n")
		for _, r := range pending {
			fmt.Fprintf(&b, "- %s: %s (problema %s, declarado por %s)\n", r.Criterion, oneLineClip(r.Text, 400), r.Problem, strings.ToLower(core.StageNames[r.Stage]))
		}
	}
	reserved := core.ReservedCriteria(d)
	if stage == core.Review && len(reserved) > 0 {
		b.WriteString("\n\nCRITÉRIOS COM RESSALVA\nOs testes aprovaram sem provar os critérios abaixo, por um problema anterior à demanda; uma pessoa vai conferi-los no PR/MR. Não reprove nem bloqueie por não prová-los; se conseguir provar algum, a prova vai em evidence.\n")
		for _, r := range reserved {
			fmt.Fprintf(&b, "- %s: %s (problema %s)\n", r.Criterion, oneLineClip(r.Text, 400), r.Problem)
		}
	}
	return b.String()
}

// separateSchemas caches the report schemas with the fields of the rule, by the schema they extend.
var separateSchemas sync.Map

// separateSchema is base with criteria and base_evidence in each item of preexisting, required as
// the strict output asks.
func separateSchema(base string, compare, cards bool) string {
	cache := fmt.Sprint(compare, cards) + base
	if s, ok := separateSchemas.Load(cache); ok {
		return s.(string)
	}
	var schema map[string]any
	if err := json.Unmarshal([]byte(base), &schema); err != nil {
		panic(err)
	}
	pre := schema["properties"].(map[string]any)["preexisting"].(map[string]any)
	pre["description"] = "Em desenvolvimento, testes ou homologação (seção PROBLEMA ANTERIOR À DEMANDA): problemas comprovadamente anteriores à demanda; não param a etapa, salvo o de uma verificação obrigatória que falha (checks preenchida, com verdict=blocked). Regressão causada ou agravada pela demanda nunca é anterior; nos demais casos, lista vazia."
	if compare {
		pre["description"] = "Em desenvolvimento, testes ou homologação (seção PROBLEMA ANTERIOR À DEMANDA): problemas comprovadamente anteriores à demanda, fora das verificações obrigatórias (checks e cases vazias); não param a etapa. A falha de uma verificação obrigatória o controlador compara com o commit de destino. Regressão causada ou agravada pela demanda nunca é anterior; nos demais casos, lista vazia."
	}
	items := pre["items"].(map[string]any)
	props := items["properties"].(map[string]any)
	props["criteria"] = map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Os identificadores (CA1, CA2…) dos critérios que o problema impede de provar; vazia se nenhum."}
	props["base_evidence"] = map[string]any{"type": "string", "description": "O arquivo da pasta de saída com a reprodução sem as alterações da demanda; vazio sem ela."}
	props["problem_id"] = map[string]any{"type": "string", "description": "O identificador (P1, P2…) do problema já tratado separadamente nesta demanda que este repete; vazio se é outro."}
	required := append(items["required"].([]any), "criteria", "base_evidence", "problem_id")
	if cards {
		props["open_card"] = map[string]any{"type": "string", "description": "A ref do card de acompanhamento aberto do produto (acompanhamento.json) que trata deste mesmo problema; vazio se nenhum."}
		required = append(required, "open_card")
	}
	items["required"] = required
	out := core.JSON(schema)
	separateSchemas.Store(cache, out)
	return out
}

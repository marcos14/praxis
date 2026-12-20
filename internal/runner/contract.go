package runner

import (
	"encoding/json"
	"fmt"
	"sync"

	"github.com/marcos14/praxis/internal/core"
)

// The prompts and the schema of the contract of the analysis (decision 99; core/contract.go,
// engine/contract.go): the analysis asks every question at once; development records what it assumed
// after it.

// contractPrompt says whether the stage of d writes under the contract.
func contractPrompt(d core.Demand, stage core.Stage) bool {
	return d.ContractRule && (stage == core.Analysis || stage == core.Development)
}

// contractSeparate says whether the analysis of d declares a problem older than the demand with the
// criteria it keeps from being proved (decision 99 with the rule of decision 95 on).
func contractSeparate(d core.Demand, stage core.Stage) bool {
	return stage == core.Analysis && d.ContractRule && d.Separate && core.SeparateApplies(d)
}

// analysisContractNote asks the analysis for the questions of the contract.
const analysisContractNote = "\n\nCONTRATO DA DEMANDA\nDepois desta análise ninguém pergunta mais nada a uma pessoa: o desenvolvimento, os testes e a homologação seguem o que esta etapa deixar respondido. Por isso, pergunte agora, em questions, toda dúvida cuja resposta mudaria a entrega e que o pedido, os critérios, as instruções do repositório e o código não respondem. Cada pergunta traz: question (a dúvida, em palavras de negócio); options (de 2 a 5, cada uma com id curto, text e effect: o que muda na entrega com ela, em uma linha); recommended (o id da opção que você recomenda); assumes (o que você assume se a pessoa mantiver a recomendada); searched (onde procurou a resposta antes de perguntar: pedido, critérios, instruções, código, base). No máximo " + "8" + " perguntas. Não pergunte o que já está escrito, nem o que não muda a entrega: isso vai em assumptions. Sem dúvida assim, questions fica vazia e a demanda segue sem parar. Um critério de aceite que depende de algo que a plataforma não tem (periférico físico, aparelho, certificado ou credencial, sistema externo, dado de produção) vai em unverifiable, com os campos da lista fechada (criterion, needs, tried, proven): a pessoa decide junto com as perguntas."

// analysisSeparateNote replaces preexistingNote in the analysis under the contract with the rule of
// decision 95 on: a problem that keeps no criterion from being proved is a follow-up card, never a
// question; one that keeps a criterion from being proved is a question.
const analysisSeparateNote = "\n\nPROBLEMAS PREEXISTENTES\nUm problema que já existe no snapshot, anterior à demanda e fora do que o pedido manda fazer, não impede a análise e nunca justifica verdict=blocked. Quando ele faz falhar uma verificação obrigatória ou atrapalha o fluxo do pedido, entregue o parecer completo (verdict=passed) e declare-o em preexisting: problem, where, reproduce, impact, checks e cases (as verificações e os casos que ele faz falhar; vazias se nenhum), criteria (os identificadores, como CA2, dos critérios que ele impede de provar; vazia se nenhum), base_evidence (o arquivo que você gravou na pasta de saída com a reprodução no snapshot) e problem_id vazio. O que não impede critério nem faz falhar verificação não é pergunta: o controlador confere a reprodução e abre um card de acompanhamento em espera. O que impede um critério ou faz falhar uma verificação vai à pessoa junto das perguntas do contrato. Sem base_evidence, o problema sem critério fica só como observação. Não inclua a correção dele no plano."

// premisesNote asks development for what it assumed after the analysis.
const premisesNote = "\n\nASSUMIDO DEPOIS DA ANÁLISE\nNinguém responde perguntas depois da análise. Uma dúvida que só aparece agora e que o CONTRATO DA ANÁLISE, o pedido e os critérios não resolvem, você decide e registra em premises: premise (o que assumiu), why (por quê) e scope (true só se a premissa muda o que a demanda entrega, fora do pedido aprovado: isso para a demanda para uma pessoa). Nunca assuma o contrário de um critério ou de uma resposta do contrato. Sem dúvida assim, premises fica vazia."

// contractNote is the section of the contract for the stage of d.
func contractNote(d core.Demand, stage core.Stage) string {
	if !contractPrompt(d, stage) {
		return ""
	}
	if stage == core.Analysis {
		return analysisContractNote
	}
	return premisesNote
}

// analysisPreexistingNote is the section of the problems older than the demand of the analysis of d.
func analysisPreexistingNote(d core.Demand) string {
	if contractSeparate(d, core.Analysis) {
		note := analysisSeparateNote
		if d.OpenFollowUps > 0 {
			note += fmt.Sprintf(separateCards, inputPath(d, "acompanhamento.json"))
		}
		return note
	}
	return preexistingNote
}

// inputPath is a file of the input folder of the run of d, as the agent sees it.
func inputPath(d core.Demand, name string) string {
	if d.Product.Windows() {
		return `C:\w\input\` + name
	}
	return "/input/" + name
}

var contractSchemas sync.Map

// contractSchema is base with questions (analysis) or premises (development), required as the strict
// output asks.
func contractSchema(base string, stage core.Stage) string {
	cache := string(stage) + base
	if s, ok := contractSchemas.Load(cache); ok {
		return s.(string)
	}
	var schema map[string]any
	if err := json.Unmarshal([]byte(base), &schema); err != nil {
		panic(err)
	}
	props := schema["properties"].(map[string]any)
	text := map[string]any{"type": "string"}
	if stage == core.Analysis {
		option := map[string]any{"type": "object", "additionalProperties": false, "required": []any{"id", "text", "effect"}, "properties": map[string]any{"id": text, "text": text, "effect": text}}
		props["questions"] = map[string]any{"description": "Seção CONTRATO DA DEMANDA: as perguntas para uma pessoa, todas de uma vez; vazia sem dúvida que mude a entrega.", "type": "array", "items": map[string]any{"type": "object", "additionalProperties": false, "required": []any{"question", "options", "recommended", "assumes", "searched"}, "properties": map[string]any{"question": text, "options": map[string]any{"type": "array", "items": option}, "recommended": text, "assumes": text, "searched": text}}}
		schema["required"] = append(schema["required"].([]any), "questions")
		if u, ok := props["unverifiable"].(map[string]any); ok {
			u["description"] = "Na análise (seção CONTRATO DA DEMANDA) e em desenvolvimento, testes ou homologação: critérios de aceite que dependem de algo que esta plataforma não tem; nos demais casos, lista vazia."
		}
	} else {
		props["premises"] = map[string]any{"description": "Seção ASSUMIDO DEPOIS DA ANÁLISE: o que o desenvolvimento assumiu; vazia sem dúvida assim.", "type": "array", "items": map[string]any{"type": "object", "additionalProperties": false, "required": []any{"premise", "why", "scope"}, "properties": map[string]any{"premise": text, "why": text, "scope": map[string]any{"type": "boolean"}}}}
		schema["required"] = append(schema["required"].([]any), "premises")
	}
	out := core.JSON(schema)
	contractSchemas.Store(cache, out)
	return out
}

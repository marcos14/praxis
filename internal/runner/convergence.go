package runner

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// The rule of what returns a demand to development (decision 92, core/convergence.go), as the stages
// read it: the criteria with their IDs, the ground a finding needs to return the demand and the
// observations already on record.

// ConvergenceReportSchema is ReportSchema with the ground of each finding: strict structured output
// needs every property in required, so the ones a finding without a ground does not use are empty.
var ConvergenceReportSchema = convergenceSchema(ReportSchema)

func convergenceSchema(base string) string {
	var schema map[string]any
	if err := json.Unmarshal([]byte(base), &schema); err != nil {
		panic(err)
	}
	items := schema["properties"].(map[string]any)["finding_details"].(map[string]any)["items"].(map[string]any)
	props := items["properties"].(map[string]any)
	props["basis"] = map[string]any{"type": "string", "enum": []string{"", core.BasisCriterion, core.BasisRegression, core.BasisSecurity}, "description": "Só em defeito aberto que devolve a demanda (seção O QUE DEVOLVE A DEMANDA): criterion, regression ou security; vazio nos demais."}
	props["criterion_id"] = map[string]any{"type": "string", "description": "Com basis=criterion: o ID do critério violado (CRITÉRIOS DA DEMANDA); vazio nos demais."}
	props["base_evidence"] = map[string]any{"type": "string", "description": "Com basis=regression: tests[].command deste parecer ou arquivo da pasta de saída que mostra que funcionava na base; vazio nos demais."}
	props["usage"] = map[string]any{"type": "string", "description": "Com basis=regression: onde a entrada aparece no produto (arquivo:linha do commit base, arquivo da pasta de saída, ou \"pedido: <trecho do pedido>\"); vazio nos demais."}
	props["location"] = map[string]any{"type": "string", "description": "Com basis=security: arquivo:linha de uma linha acrescentada pelo diff; vazio nos demais."}
	required := items["required"].([]any)
	for _, name := range []string{"basis", "criterion_id", "base_evidence", "usage", "location"} {
		required = append(required, name)
	}
	items["required"] = required
	return core.JSON(schema)
}

// criteriaSection lists the acceptance criteria of the demand with their IDs, for every stage.
func criteriaSection(d core.Demand, stage core.Stage) string {
	items := core.AcceptanceItems(d)
	var b strings.Builder
	b.WriteString("\n\nCRITÉRIOS DA DEMANDA (com identificador)\nOs critérios de aceite do pedido, um por linha, com o identificador que o controlador usa. Eles vêm do pedido do solicitante (CA), da proposta aprovada por uma pessoa (CP) e dos problemas anteriores à demanda que uma pessoa mandou resolver (PE); nenhuma etapa os reescreve.\n")
	for _, it := range items {
		fmt.Fprintf(&b, "- %s: %s\n", it.ID, oneLineClip(it.Text, 1200))
	}
	switch stage {
	case core.Analysis:
		b.WriteString("No plano, diga como cada critério, pelo identificador, será comprovado.\n")
	case core.Development:
		if booked(d, stage) {
			// The form of the proof is in LIVRO DE EVIDÊNCIAS (decision 94).
			b.WriteString("Comprove cada critério, pelo identificador, de preferência com um teste automatizado nos padrões de teste do produto, e registre a prova como diz LIVRO DE EVIDÊNCIAS.\n")
			break
		}
		b.WriteString("Comprove cada critério, pelo identificador, de preferência com um teste automatizado nos padrões de teste do produto, e execute-o. Em evidence, um item por critério, com criterion começando pelo identificador (por exemplo \"CA1: ...\").\n")
	case core.Testing, core.Review:
		if booked(d, stage) {
			b.WriteString("Em evidence, um item por critério, com criterion começando pelo identificador, o criterion_id e a basis, como diz LIVRO DE EVIDÊNCIAS.\n")
			break
		}
		b.WriteString("Em evidence, um item por critério, com criterion começando pelo identificador (por exemplo \"CA1: ...\"), dizendo como você o conferiu.\n")
	}
	return b.String()
}

// convergenceNote replaces findingClassNote for testing and review: what returns the demand, in plain
// words, with invented examples, and what becomes an observation.
const convergenceNote = `

O QUE DEVOLVE A DEMANDA
Um achado só devolve a demanda ao desenvolvimento quando o controlador consegue conferir a base dele. Há três bases, e o achado precisa de uma delas e de reprodução nesta entrada:
1. Critério violado (basis=criterion, criterion_id com o identificador de CRITÉRIOS DA DEMANDA). Um critério está violado quando o comportamento que ele descreve não acontece com entradas do tipo que o pedido descreve. Entrada que o pedido não menciona (outro tipo de dado, valor extremo que o pedido não trata, corpo malformado quando o pedido fala de uma regra de negócio) não viola o critério: é observação, a não ser que seja regressão demonstrada no uso conhecido do produto (base 2). Exemplo inventado: o critério diz "pedido de cliente ouro recebe 10% de desconto". Um pedido de cliente ouro de R$ 200,00 que sai por R$ 200,00 viola o critério. O mesmo cálculo com quantidade negativa, com valor de 10^30 ou com o corpo da requisição em formato inválido não viola: o pedido não fala dessas entradas, e o achado vai como observação.
2. Regressão no uso conhecido do produto (basis=regression). Algo que funcionava antes da demanda e deixou de funcionar por causa dela, demonstrado nesta entrada: base_evidence é o tests[].command deste parecer ou o arquivo da pasta de saída que mostra o comportamento na base (o diff da demanda está em input/change.patch: aplique-o ao contrário numa cópia para rodar a base), e usage diz onde aquela entrada ou aquele fluxo aparece no produto: arquivo:linha de um teste, dado de exemplo ou documento que já existe no commit base; um arquivo da pasta de saída que mostre o dado na base de teste do produto; ou "pedido: <trecho do pedido>". Exemplo inventado: uma busca de clientes que deixou de achar "JOÃO" ao procurar "joão", com nomes assim em dados/clientes-exemplo.csv:12, bloqueia; a mesma busca que deixou de funcionar com letras de um alfabeto que nenhum teste, dado ou documento do produto usa é observação, no grupo "Possíveis regressões fora do uso conhecido do produto".
3. Risco de segurança introduzido pelo diff (basis=security, location=arquivo:linha de uma linha que o diff da demanda acrescentou): exposição de dado ou credencial, injeção, falha de autorização.
Reprodução nesta entrada: evidence é o tests[].command de um teste failed deste parecer que reproduz a falha, ou o nome de um arquivo da pasta de saída que a mostra.
Achado que devolve a demanda pede changes_requested, com reprodução. Todo o resto é observação (kind=observation): limitação, risco, sugestão, caso fora do pedido, defeito que o código já tinha. Observação fica registrada, aparece no painel e no PR/MR para quem faz o merge e não devolve a demanda; não precisa ser corrigida nesta demanda. Achado sem base válida ou sem reprodução vira observação pelo controlador. Se nenhum achado devolve a demanda, o parecer é passed, com as observações. Problema comprovadamente anterior à demanda segue a seção PROBLEMA ANTERIOR À DEMANDA e nunca é defeito por critério.
Em findings, comece cada item por [DEFEITO] (só o que tem uma das três bases), [PREEXISTENTE] ou [OBSERVAÇÃO]. Antes do parecer, avalie todos os critérios e o diff, e liste de uma vez todos os achados que devolvem a demanda: cada ciclo de correção é limitado.`

// convergenceDetailsNote completes findingDetailsNote with the fields of the ground.
const convergenceDetailsNote = "Em cada achado de finding_details preencha também basis, criterion_id, base_evidence, usage e location conforme O QUE DEVOLVE A DEMANDA, ou deixe-os vazios quando o achado não devolve a demanda.\n"

// baseRunNote says where a run on the base goes (adjustment of decision 92 after the first batch with
// real agents): tests holds what ran on the delivery, so a run without the changes of the demand that
// fails as expected (the proof that a new test detects the defect) goes to a file of the output,
// never as a failed test of an approval; for a regression the run on the base is the one that passes.
func baseRunNote(stage core.Stage) string {
	note := "\nRODADA NA BASE, PARA COMPARAR\nO campo tests traz o que rodou sobre a entrega desta etapa. Uma rodada feita na base, sem as alterações da demanda, só para comparar (por exemplo, para mostrar que o teste novo falha sem a correção) não é teste reprovado da entrega: quando ela falha como esperado, grave a saída num arquivo da pasta de saída e cite esse arquivo em evidence (campo artifact); não a liste em tests de um parecer passed."
	if stage != core.Development {
		note += " Na regressão (basis=regression) a rodada na base mostra o contrário: que funcionava antes da demanda. Essa rodada passa; pode ir em tests como passed e ser citada pelo comando em base_evidence, ou ficar num arquivo da pasta de saída citado em base_evidence."
	}
	return note + "\n"
}

// observationsSection lists the observations already on record, for a stage of the demand: for
// development they are out of the scope of the demand; for testing and review they never return it
// again unless a new, valid ground appears.
func observationsSection(d core.Demand, stage core.Stage) string {
	observations, outside := core.Observations(d.FindingsLedger)
	if len(observations)+len(outside) == 0 {
		return ""
	}
	var b strings.Builder
	switch stage {
	case core.Development:
		b.WriteString("\nOBSERVAÇÕES REGISTRADAS (fora do escopo desta demanda: não corrija)\nAs etapas de testes e homologação registraram o que segue como observação. Não devolve a demanda e não é correção pedida: não mude o código por causa delas.\n")
	default:
		b.WriteString("\nOBSERVAÇÕES JÁ REGISTRADAS (não devolvem a demanda)\nJá estão no registro e aparecem no PR/MR. Não as abra de novo, nem com outro nome ou identificador. Reabrir uma como defeito só com base nova e válida (O QUE DEVOLVE A DEMANDA), com o mesmo identificador; a reabertura é contada.\n")
	}
	write := func(list []core.Finding) {
		for i, f := range list {
			if i == 30 {
				fmt.Fprintf(&b, "- (mais %d)\n", len(list)-i)
				break
			}
			line := fmt.Sprintf("- %s: %s", f.ID, oneLineClip(f.Title, 200))
			if f.DemotedNote != "" {
				line += " (registrada pelo controlador: " + oneLineClip(f.DemotedNote, 200) + ")"
			}
			b.WriteString(line + "\n")
		}
	}
	write(observations)
	if len(outside) > 0 {
		b.WriteString(core.OutsideUsageTitle + ":\n")
		write(outside)
	}
	return b.String()
}

// knownFindings is the ledger the stages receive as ACHADOS CONHECIDOS: under the rule, without the
// observations, which observationsSection lists apart.
func knownFindings(d core.Demand) []core.Finding {
	if !d.Convergence {
		return d.FindingsLedger
	}
	out := []core.Finding{}
	for _, f := range d.FindingsLedger {
		if f.Kind != "observation" {
			out = append(out, f)
		}
	}
	return out
}

func oneLineClip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

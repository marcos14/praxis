package core

import (
	"fmt"
	"strings"
)

// Answers by rule (docs/COORDENADOR-ATIVO.md 3.8, "Regras sem modelo, antes do modelo"). When the
// evidence of a stop is a proof, the controller writes the answer of the coordination itself, with
// no model and no account: the same answer, in the same schema, an agent would have to give, marked
// by the rule that wrote it (CoordinationDoc.Rule). It then follows the path of any answer: the
// authorizations, their conditions and the ceilings decide whether the coordinator acts by itself.

// maxRuleEvidence bounds the lines of evidence of an answer by rule (ValidateCoordination refuses
// more than maxCoordEvidence).
const maxRuleEvidence = maxCoordEvidence

// ProvenAnswer is the answer by rule of the stop of d in situation sit when every undecided
// preexisting problem of it is proven at the target commit (ProofProven: the same failure in both
// runs, without the demand): the diagnosis says the proof confirmed it, the evidence points at the
// runs of each proof, and the recommendation ignores every pending problem, with high confidence.
// The cause stays unknown: the proof says the failure is older than the demand, not where it comes
// from. False when one undecided problem is not proven, or none is undecided.
func ProvenAnswer(d Demand, sit Situation) (*CoordinationAnswer, bool) {
	if d.Preexisting == nil {
		return nil, false
	}
	pending := []PreexistingItem{}
	for _, it := range d.Preexisting.Items {
		if it.Decision != "" {
			continue
		}
		if !it.Proven() {
			return nil, false
		}
		pending = append(pending, it)
	}
	if len(pending) == 0 {
		return nil, false
	}
	evidence := []string{}
	targets := []string{}
	for _, it := range pending {
		p := it.Proof
		if short := shortSHA(p.TargetSHA); short != "" && !Contains(targets, short) {
			targets = append(targets, short)
		}
		problem := clipWords(it.Problem, 120)
		for _, r := range p.Runs {
			line := fmt.Sprintf("Prova no commit de destino %s, “%s”: verificação %s, execução %d de %d: %s", shortSHA(p.TargetSHA), problem, r.Check, r.Attempt, ProofAttempts, r.Detail)
			if r.Seconds > 0 {
				line += fmt.Sprintf(" (%d s)", r.Seconds)
			}
			evidence = append(evidence, line)
		}
		if len(p.Runs) == 0 {
			evidence = append(evidence, fmt.Sprintf("Prova no commit de destino %s, “%s”: %s", shortSHA(p.TargetSHA), problem, ProofText(p)))
		}
	}
	if len(evidence) > maxRuleEvidence {
		left := len(evidence) - maxRuleEvidence + 1
		evidence = append(evidence[:maxRuleEvidence-1], fmt.Sprintf("e mais %d %s das provas", left, plural(left, "execução", "execuções")))
	}
	at := ""
	if len(targets) > 0 {
		at = " (" + strings.Join(targets, ", ") + ")"
	}
	n := len(pending)
	what := "O problema preexistente pendente"
	if n > 1 {
		what = fmt.Sprintf("Os %d problemas preexistentes pendentes", n)
	}
	diagnosis := fmt.Sprintf("%s %s no commit de destino%s, sem as mudanças da demanda: a prova rodou a verificação %d vezes e a mesma falha apareceu em todas. %s a demanda.",
		what, plural(n, "acontece", "acontecem"), at, ProofAttempts, plural(n, "A falha não é desta demanda: ela existia antes", "As falhas não são desta demanda: elas existiam antes"))
	choices := make([]string, n)
	for i := range choices {
		choices[i] = PreexistingIgnore
	}
	return &CoordinationAnswer{
		Situation: sit,
		Diagnosis: diagnosis,
		History:   "Resposta por regra, sem modelo: a prova no commit de destino confirmou cada problema pendente.",
		RootCause: RootCause{Kind: "unknown", Explanation: "A prova mostra que a falha acontece sem a demanda; de onde ela vem (ambiente, dado, suíte ou código antigo) não foi analisado.", Evidence: evidence},
		Recommendation: Recommendation{
			Action:   CoordAction{Action: ActDecidePreexisting, DemandID: d.ID, Choices: choices},
			Why:      fmt.Sprintf("A falha acontece no commit de destino sem a demanda, nas %d execuções da prova.", ProofAttempts),
			Expected: "Os problemas ficam registrados como preexistentes, com a prova, e a demanda segue sem que essas falhas a reprovem.",
			Risk:     "Uma falha de dado instável pode ter se repetido nas duas execuções por acaso; a prova roda duas vezes para reduzir esse risco.",
		},
		Alternatives: []Discarded{},
		Confidence:   "high",
	}, true
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// clipWords is a text in one line, at most n characters.
func clipWords(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

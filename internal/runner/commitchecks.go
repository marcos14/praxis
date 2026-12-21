package runner

import (
	"fmt"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// What the stages receive of the official checks once per commit (decision 93): development, that
// they run right after its delivery and what comes back to it on a failure; testing and review, the
// result of the commit they work on, in a section of the prompt and in input/verificacoes.json.

// CommitChecksFileName is the file of the result in the input folder of the stage.
const CommitChecksFileName = "verificacoes.json"

// CommitChecksInput is the result of the checks of the commit of the stage: the run that holds it,
// what made it run and its checks, the output of each already cut to its end and masked.
type CommitChecksInput struct {
	SHA, RunID, Trigger, At string
	Checks                  []core.CheckResult
}

// committed says whether the stage receives what decision 93 adds to the prompt.
func committed(d core.Demand, stage core.Stage) bool {
	return d.CommitChecks && !core.TestOnly(d) && (stage == core.Development || stage == core.Testing || stage == core.Review)
}

// CommitChecksSection is the section of the prompt; empty when the stage has none.
func CommitChecksSection(d core.Demand, stage core.Stage, in *CommitChecksInput) string {
	if !committed(d, stage) {
		return ""
	}
	if stage == core.Development {
		return "\n\nVERIFICAÇÕES OFICIAIS DO COMMIT\nAs verificações oficiais do produto (VERIFICAÇÕES OBRIGATÓRIAS DO PRODUTO) rodam logo depois da sua entrega, sobre o commit que o controlador gravar, antes de qualquer teste. Uma falha funcional volta para você, sem passar pelos testes, com o nome de cada verificação reprovada, os casos que falharam, o fim da saída e os nomes dos arquivos de evidência em RESULTADOS ESTRUTURADOS DAS VERIFICAÇÕES: corrija a partir disso, rodando de novo só o que falhou e os testes focados no que mudou.\n" + wholeSection(d, stage, in)
	}
	if in == nil {
		return ""
	}
	var b strings.Builder
	outcome := "passaram"
	for _, c := range in.Checks {
		if !c.Passed && c.BaseCovered() {
			// A check covered by the base (decision 96) failed: they did not return the demand.
			outcome = "não devolveram a demanda"
		}
	}
	fmt.Fprintf(&b, "\n\nVERIFICAÇÕES OFICIAIS DO COMMIT\nAs verificações oficiais do produto já rodaram sobre o commit %s e %s (rodada %s, %s):\n", short(in.SHA), outcome, in.RunID, core.TriggerNames[in.Trigger])
	for _, c := range in.Checks {
		fmt.Fprintf(&b, "- %s: %s\n", c.Name, checkLine(c))
	}
	fmt.Fprintf(&b, "O resultado de cada uma, com os casos, o fim da saída e os arquivos de evidência, está em %s. Não as repita: elas já valem para este commit. Rode só o que precisar além delas.", stagePath(d, "input", CommitChecksFileName))
	if stage == core.Testing {
		b.WriteString(" Depois da sua entrega, o controlador só roda as verificações de novo se você tiver mudado arquivos (testes gravados no repositório); sem mudança, este resultado vale para a sua etapa.")
	}
	b.WriteString("\n")
	b.WriteString(wholeSection(d, stage, in))
	b.WriteString(stalledSection(d, stage, in))
	return b.String()
}

// stalledSection hands to testing and review the checks that reproved the same failures of the same
// code again and were not returned to development once more (decision 106): they judge whether the
// failures are of the demand. Empty without such a check: the prompt is the one of before.
func stalledSection(d core.Demand, stage core.Stage, in *CommitChecksInput) string {
	if in == nil || stage != core.Testing && stage != core.Review {
		return ""
	}
	var b strings.Builder
	for _, c := range in.Checks {
		if !c.BaseStalled() {
			continue
		}
		if b.Len() == 0 {
			b.WriteString("\nVERIFICAÇÃO REPROVADA QUE SEGUE COM RESSALVA\n")
		}
		fmt.Fprintf(&b, "- %s: reprovou no commit %s", c.Name, short(in.SHA))
		if _, rest := core.UncoveredCases(c); len(rest) > 0 {
			fmt.Fprintf(&b, " nos casos: %s", strings.Join(clipNames(rest, 12), "; "))
		}
		b.WriteString(".\n")
	}
	if b.Len() == 0 {
		return ""
	}
	fmt.Fprintf(&b, "O desenvolvimento recebeu essas falhas, devolveu o mesmo código dizendo não ter o que corrigir, e elas se repetiram iguais; a comparação com o commit de destino, sem a demanda, não as explicou. O controlador não as devolveu de novo, porque outra volta não mudaria nada: cabe a você julgar. Em %s estão os casos que falharam (failed_cases), o fim da saída (output_tail) e os arquivos de evidência (artifacts). Se a falha é causada pelo que esta demanda alterou, é defeito dela e pede verdict=changes_requested, com a reprodução. Se ela vem do ambiente de teste ou de algo anterior à demanda (o mesmo erro em casos que a demanda não toca, um teste novo da demanda barrado antes de chegar ao que ele testa), siga com a sua etapa e declare o problema em preexisting, com o que ele impede de provar. Não repita a verificação inteira para confirmar: rode só o caso que precisar.\n", stagePath(d, "input", CommitChecksFileName))
	return b.String()
}

// clipNames keeps at most max names and says how many were left out.
func clipNames(names []string, max int) []string {
	if len(names) <= max {
		return names
	}
	return append(append([]string{}, names[:max]...), fmt.Sprintf("e mais %d", len(names)-max))
}

// wholeChecks are the checks of in without cases that failed whole on the candidate and on the commit
// of the target (decision 96): they cannot tell what is of the demand.
func wholeChecks(in *CommitChecksInput) []core.CheckResult {
	out := []core.CheckResult{}
	if in == nil {
		return out
	}
	for _, c := range in.Checks {
		if c.Baseline != nil && c.Baseline.Result == core.BaseWhole {
			out = append(out, c)
		}
	}
	return out
}

// HasWholeCheck says whether a check of in failed whole with and without the demand.
func HasWholeCheck(in *CommitChecksInput) bool { return len(wholeChecks(in)) > 0 }

// wholeSection asks testing and review to compare the two outputs of a check that failed whole with and
// without the demand, and tells development, back from them, where the two outputs are (adjustment of
// 4a2). Empty without such a check: the prompt is the one of before.
func wholeSection(d core.Demand, stage core.Stage, in *CommitChecksInput) string {
	whole := wholeChecks(in)
	if len(whole) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nVERIFICAÇÃO QUE FALHOU INTEIRA COM E SEM A DEMANDA\n")
	for _, c := range whole {
		fmt.Fprintf(&b, "- %s: falhou inteira no commit %s e também no commit de destino %s, sem a demanda.\n", c.Name, short(in.SHA), short(c.Baseline.TargetSHA))
	}
	file := stagePath(d, "input", CommitChecksFileName)
	if stage == core.Development {
		fmt.Fprintf(&b, "Ela não separa o que é desta demanda. Em %s está o fim da saída dela com a demanda (output_tail) e no commit de destino, sem ela (base_output_tail), com os nomes das evidências (artifacts, base_artifacts): use os dois para o achado que a cita e corrija o que falha só com a demanda; o que falha igual nas duas não é para corrigir aqui. Depois da sua entrega ela roda de novo e, se falhar inteira dos dois lados outra vez, os testes comparam as saídas de novo.\n", file)
		return b.String()
	}
	fmt.Fprintf(&b, "Por isso ela não separa o que é desta demanda: isso não quer dizer que a falha não seja dela. Em %s ela traz o fim da saída neste commit (output_tail, artifacts) e no commit de destino (base_commit, base_output_tail, base_artifacts). Compare as duas saídas: um teste ou erro que aparece só com a demanda é defeito desta demanda e pede verdict=changes_requested", file)
	if d.Convergence {
		b.WriteString("; registre-o como regressão (basis=regression): grave os dois trechos em arquivos da sua pasta de saída, use o do commit de destino em base_evidence e o deste commit em evidence, e em usage o arquivo:linha desse teste do produto no commit base (o teste que passa sem a demanda)")
	} else {
		b.WriteString(", com os dois trechos na reprodução")
	}
	b.WriteString(". O que falha igual nas duas saídas não é achado desta demanda. Se as saídas não bastarem para comparar (cortadas, sem os nomes dos testes), diga isso em summary e siga; não conclua além do que elas mostram. Não rode a verificação de novo nos dois commits: compare o que recebeu.\n")
	return b.String()
}

// checkLine says the result of one check in a line.
func checkLine(c core.CheckResult) string {
	text := "passou"
	switch {
	case c.Skipped:
		return "não se aplica aos arquivos alterados"
	case c.EffectivePassed != nil && *c.EffectivePassed:
		text = "falhou, aceita por decisão exata registrada"
	case c.BaseCovered():
		text = "falhou, " + core.BaselineLine(c)
		if c.Baseline.Result == core.BaseCovered {
			text += "; não é desta demanda"
		}
	case c.Waived:
		text = "falhou, dispensada por decisão humana"
	case !c.Passed:
		text = "falhou"
	}
	if cr := c.CaseResults; cr != nil && cr.Total > 0 {
		text += fmt.Sprintf(" (%d caso(s): %d passaram, %d falharam, %d não rodaram)", cr.Total, cr.Counts.Passed, cr.Counts.Failed, cr.Counts.NotRun)
	}
	return text
}

// CommitChecksFile is input/verificacoes.json; nil when the stage has no result.
func CommitChecksFile(d core.Demand, stage core.Stage, in *CommitChecksInput) []byte {
	if !committed(d, stage) || in == nil || stage == core.Development && !HasWholeCheck(in) {
		return nil
	}
	type check struct {
		Name        string           `json:"name"`
		Kind        string           `json:"kind"`
		Command     string           `json:"command"`
		Result      string           `json:"result"`
		DurationMS  int64            `json:"duration_ms"`
		Cases       *core.CaseCounts `json:"cases,omitempty"`
		FailedCases []string         `json:"failed_cases,omitempty"`
		Artifacts   []string         `json:"artifacts,omitempty"`
		OutputTail  string           `json:"output_tail"`
		// The check that failed whole with and without the demand: the commit of the target, the run
		// of the base, the end of its output there and its evidence (decision 96, adjustment of 4a2).
		BaseCommit     string   `json:"base_commit,omitempty"`
		BaseRun        string   `json:"base_run,omitempty"`
		BaseOutputTail *string  `json:"base_output_tail,omitempty"`
		BaseArtifacts  []string `json:"base_artifacts,omitempty"`
	}
	file := struct {
		Commit      string  `json:"commit"`
		OriginRun   string  `json:"origin_run"`
		Trigger     string  `json:"trigger"`
		TriggerName string  `json:"trigger_name"`
		FinishedAt  string  `json:"finished_at"`
		Checks      []check `json:"checks"`
	}{Commit: in.SHA, OriginRun: in.RunID, Trigger: in.Trigger, TriggerName: core.TriggerNames[in.Trigger], FinishedAt: in.At, Checks: []check{}}
	for _, c := range in.Checks {
		x := check{Name: c.Name, Kind: c.Kind, Command: c.Command, Result: checkLine(c), DurationMS: c.DurationMS, Artifacts: c.Artifacts, OutputTail: c.Output}
		if c.Reused != nil {
			x.DurationMS = c.Reused.DurationMS
		}
		if cr := c.CaseResults; cr != nil {
			counts := cr.Counts
			x.Cases, x.FailedCases = &counts, cr.FailedIDs()
		}
		if b := c.Baseline; b != nil && b.Result == core.BaseWhole {
			tail := b.BaseOutput
			x.BaseCommit, x.BaseRun, x.BaseOutputTail, x.BaseArtifacts = b.TargetSHA, b.BaseRunID, &tail, b.BaseArtifacts
		}
		file.Checks = append(file.Checks, x)
	}
	return []byte(core.JSON(file))
}

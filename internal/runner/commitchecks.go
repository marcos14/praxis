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
		return "\n\nVERIFICAÇÕES OFICIAIS DO COMMIT\nAs verificações oficiais do produto (VERIFICAÇÕES OBRIGATÓRIAS DO PRODUTO) rodam logo depois da sua entrega, sobre o commit que o controlador gravar, antes de qualquer teste. Uma falha funcional volta para você, sem passar pelos testes, com o nome de cada verificação reprovada, os casos que falharam, o fim da saída e os nomes dos arquivos de evidência em RESULTADOS ESTRUTURADOS DAS VERIFICAÇÕES: corrija a partir disso, rodando de novo só o que falhou e os testes focados no que mudou.\n"
	}
	if in == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n\nVERIFICAÇÕES OFICIAIS DO COMMIT\nAs verificações oficiais do produto já rodaram sobre o commit %s e passaram (rodada %s, %s):\n", short(in.SHA), in.RunID, core.TriggerNames[in.Trigger])
	for _, c := range in.Checks {
		fmt.Fprintf(&b, "- %s: %s\n", c.Name, checkLine(c))
	}
	fmt.Fprintf(&b, "O resultado de cada uma, com os casos, o fim da saída e os arquivos de evidência, está em %s. Não as repita: elas já valem para este commit. Rode só o que precisar além delas.", stagePath(d, "input", CommitChecksFileName))
	if stage == core.Testing {
		b.WriteString(" Depois da sua entrega, o controlador só roda as verificações de novo se você tiver mudado arquivos (testes gravados no repositório); sem mudança, este resultado vale para a sua etapa.")
	}
	b.WriteString("\n")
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
		text = "falhou, " + core.BaselineLine(c) + "; não é desta demanda"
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
	if !committed(d, stage) || stage == core.Development || in == nil {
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
		file.Checks = append(file.Checks, x)
	}
	return []byte(core.JSON(file))
}

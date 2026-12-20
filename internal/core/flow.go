package core

import (
	"sort"
	"time"
)

// Flow of the demands (decision 88): what a round of a stage gave, and how many times a demand
// entered each stage. The calculation of the metrics is in engine/flow.go; this file holds what
// the board and the page of a demand also use.

// The classes of a stage run that ended without a result on the work. A run has a result when
// the controller accepted a report on the work: an approval, a return with defects, or a stop
// for something only a person decides. Every other finished run falls in exactly one class.
const (
	LostEnvironment    = "environment"       // the check of the test environment failed: no agent started (decision 86)
	LostRestart        = "restart"           // the controller restarted while it ran
	LostCancelled      = "cancelled"         // a pause, a cancellation or a stop of the controller
	LostRefused        = "refused"           // the controller could not accept the report
	LostTimeout        = "timeout"           // a time limit ended it without a report
	LostAccount        = "account"           // the credential or the use left of the account
	LostInfrastructure = "infrastructure"    // the container, the VM, the network or the provider
	LostGates          = "gates_interrupted" // an official check ended by time or infrastructure
	LostUnfinished     = "unfinished"        // the agent stopped without finishing and nothing for a person to decide
	LostOther          = "other"             // any other error
	LostUnrecorded     = "unrecorded"        // an old record that does not say why
)

// LostClass is a class with the words every screen uses.
type LostClass struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// LostClasses lists the classes in the order the screens show them.
var LostClasses = []LostClass{
	{LostEnvironment, "Ambiente de teste fora (a etapa não começou)"},
	{LostRefused, "Entrega recusada pelo controlador (parecer ou arquivos)"},
	{LostTimeout, "Tempo esgotado sem parecer"},
	{LostUnfinished, "Agente parou sem concluir, sem decisão para uma pessoa"},
	{LostAccount, "Conta do agente (credencial ou cota)"},
	{LostInfrastructure, "Falha de infraestrutura ou de VM"},
	{LostGates, "Verificação oficial interrompida"},
	{LostRestart, "Interrompida por reinício do controlador"},
	{LostCancelled, "Interrompida por pausa, cancelamento ou parada"},
	{LostOther, "Outra causa"},
	{LostUnrecorded, "Sem registro da causa (histórico)"},
}

// StageRun reports a run of one of the four stages by an account: not a triage, a coordination,
// a turn of the chat, the check of an account nor a measurement of the controller.
func StageRun(r Run) bool { return IsStage(r.Stage) && r.AgentID != "" }

// Functional reports a finished run whose report on the work the controller accepted.
func Functional(r Run) bool {
	switch r.Status {
	case "passed", "changes_requested":
		return true
	case "blocked":
		// A stop before the agent (a prerequisite held at the start) has no report.
		return r.Report != nil
	}
	return false
}

// StageEntry is one entry of a demand into a stage: the runs of the stage in a row, from At.
type StageEntry struct {
	Stage Stage
	At    string
}

// StageEntries are the entries of a demand into its stages, in order, from its runs: a run of a
// stage after a run of another one is a new entry; runs of the same stage in a row (a new
// attempt, another account, the environment checked again) are the same entry.
func StageEntries(runs []Run) []StageEntry {
	list := []Run{}
	for _, r := range runs {
		if StageRun(r) {
			list = append(list, r)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return runBefore(list[i].StartedAt, list[j].StartedAt) })
	out := []StageEntry{}
	for _, r := range list {
		if n := len(out); n == 0 || out[n-1].Stage != r.Stage {
			out = append(out, StageEntry{Stage: r.Stage, At: r.StartedAt})
		}
	}
	return out
}

// StagePasses is how many times the demand entered each stage (StageEntries); a stage it never
// entered is absent.
func StagePasses(runs []Run) map[Stage]int {
	out := map[Stage]int{}
	for _, e := range StageEntries(runs) {
		out[e.Stage]++
	}
	return out
}

// runBefore compares two Now() instants as times: RFC3339Nano drops trailing zeros, so the
// strings do not always sort.
func runBefore(a, b string) bool {
	ta, errA := time.Parse(time.RFC3339Nano, a)
	tb, errB := time.Parse(time.RFC3339Nano, b)
	if errA != nil || errB != nil {
		return a < b
	}
	return ta.Before(tb)
}

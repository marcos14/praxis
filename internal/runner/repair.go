package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// The session of a stage (decision 84). The harness keeps its conversation in a folder that
// outlives its process, so a stage whose report the controller cannot accept is not lost: the
// controller reopens the same conversation, on the same machine, with what it refused, and the
// agent corrects the report instead of doing the stage again.
//
// SessionDir is the folder under runs/<run> a container of the stage mounts at sessionMount; a
// kept VM uses guestSession. The folder holds the raw conversation, not masked: it exists only
// while the run lasts (the engine removes it with the copies of the run) and never leaves the
// machine that ran the stage.
const (
	SessionDir   = "session"
	sessionMount = "/session"
	guestSession = `C:\w\session`
	sessionMark  = "session-id" // written by the adapter (deploy/adapter.mjs)
)

// The time of the reopenings of one run. The correction is short: the work is done, only the
// report (or a file it cites) is corrected. The reopening is not always: it is one more job in
// the machine of the stage, and a Windows VM under load took from 20 seconds to more than 10
// minutes to place it before the agent started. With 20 minutes for both, one reopening in four
// of a lot of deep triages ended at its limit before the agent could correct, and the report it
// was to correct was lost. RepairMinutes holds the machine and the agent. The budget of the run
// (budget.go) holds all the reopenings apart from the time of the agent, so a stage that used
// its whole time can still correct a report.
const (
	MaxRepairs    = 2
	RepairMinutes = 60
	// PartialMinutes is the time of the reopening that asks for the partial report of a stage
	// whose agent ran out of time (decision 85): the transfers and the agent, which is told
	// it has partialAgentMinutes.
	PartialMinutes      = 15
	partialAgentMinutes = 10
)

// ReportRefusal is a report the controller could not accept for its form: the stage ran, the
// agent delivered, and what is wrong is in the report itself or in a file it cites. Only such
// a refusal is worth reopening the session for.
type ReportRefusal struct{ err error }

func (e *ReportRefusal) Error() string { return e.err.Error() }
func (e *ReportRefusal) Unwrap() error { return e.err }

// Refused marks err as such a refusal; nil stays nil.
func Refused(err error) error {
	if err == nil {
		return nil
	}
	return &ReportRefusal{err}
}

// ErrNoSession: the session of the stage cannot be reopened, because the executor kept none or
// the machine that held it is gone. The refusal that asked for the reopening stands.
var ErrNoSession = errors.New("a sessão do agente desta etapa não está mais disponível")

// Repairer is an executor that can reopen the session of the stage it has just run. message
// is the whole prompt of the reopening. The result is the one of a stage: the report delivered
// again, validated as the first one was.
type Repairer interface {
	Repair(ctx context.Context, r Request, message string) (Result, error)
}

// keepsSession: only a stage and a deep triage (decision 114) have a report worth a reopening. The
// triage of decision 36, a coordination, a turn of the chat and the check of an account run without
// a session, as before.
func keepsSession(r Request) bool {
	return (core.IsStage(r.Run.Stage) || r.DeepTriage) && !r.Probe && !r.CodeQuestion
}

type repairKey struct{}

// agentPhase is the phase of the budget the harness runs in: its own for a reopening.
func agentPhase(ctx context.Context) string {
	if ctx.Value(repairKey{}) != nil {
		return "repair"
	}
	return "agent"
}

func repairLimit(minute time.Duration) time.Duration {
	// The engine ends each reopening at its own time; the phase only bounds them all.
	return time.Duration(PartialMinutes+MaxRepairs*RepairMinutes+10) * minute
}

// Repair reopens the session the container of the stage left in the folder of the run.
func (d *Docker) Repair(ctx context.Context, r Request, message string) (Result, error) {
	if !keepsSession(r) {
		return Result{}, ErrNoSession
	}
	if _, err := os.Stat(filepath.Join(d.sessionDir(r), sessionMark)); err != nil {
		return Result{}, ErrNoSession
	}
	r.Prompt, r.resume = message, true
	return d.execute(context.WithValue(ctx, repairKey{}, true), r)
}

// Repair reopens the session in the VM of the demand, if it is still the one that ran the stage.
func (w *WinVM) Repair(ctx context.Context, r Request, message string) (Result, error) {
	if !keepsSession(r) || !w.kept() || !w.holdsSession(r.Demand.ID, r.Run.ID) {
		return Result{}, ErrNoSession
	}
	r.Prompt, r.resume = message, true
	return w.execute(context.WithValue(ctx, repairKey{}, true), r)
}

func (x *Router) Repair(ctx context.Context, r Request, message string) (Result, error) {
	if e, ok := x.pick(r.Demand.Product).(Repairer); ok {
		return e.Repair(ctx, r, message)
	}
	return Result{}, ErrNoSession
}

// holdsSession: the demand has a free VM that ran the stage of this run last.
func (w *WinVM) holdsSession(demand, run string) bool {
	w.pmu.Lock()
	defer w.pmu.Unlock()
	for _, c := range w.pool {
		if c.demand == demand && !c.busy && !c.doomed && c.session == run {
			return true
		}
	}
	return false
}

// acquireSession takes the VM of the demand only while it holds the session of the run: a
// reopening never boots a VM nor takes another one, which would have no conversation to reopen.
func (w *WinVM) acquireSession(ctx context.Context, demand, run string) (*poolVM, error) {
	w.pmu.Lock()
	var v *poolVM
	for _, c := range w.pool {
		if c.demand == demand && !c.busy && !c.doomed && c.session == run && w.healthy(c) {
			v = c
			break
		}
	}
	if v == nil {
		w.pmu.Unlock()
		return nil, ErrNoSession
	}
	v.busy = true
	w.pmu.Unlock()
	if err := alive(ctx, v.name); err != nil {
		w.release(v, false)
		return nil, err
	}
	return v, nil
}

// appendRunStream continues run.log and activity.jsonl of a run: a reopening adds to what the
// stage wrote, and the events keep their numbering (the cursor of whoever follows the run).
func appendRunStream(root string, secrets []string) (*Stream, error) {
	log, err := os.OpenFile(filepath.Join(root, "run.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	activity, err := os.OpenFile(filepath.Join(root, "activity.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		log.Close()
		return nil, err
	}
	s := &Stream{secrets: secrets, log: log, activity: activity, closers: []io.Closer{log, activity}}
	if info, err := log.Stat(); err == nil {
		s.logSize = int(info.Size())
		s.logFull = s.logSize >= maxLog
	}
	if b, err := os.ReadFile(filepath.Join(root, "activity.jsonl")); err == nil {
		s.events = bytes.Count(b, []byte("\n"))
	}
	return s, nil
}

// RepairPrompt is the whole message of a reopening of the session of a stage (repair.go): the
// controller could not accept the report, and the agent corrects it without doing the stage
// again. refusal is the reason, as the controller words it.
func RepairPrompt(refusal string, attempt int) string {
	return fmt.Sprintf(`CORREÇÃO DO PARECER (%d de %d)

O controlador do Praxis conferiu o parecer que você acabou de entregar nesta etapa e não pôde aceitá-lo. O motivo:

%s

Nada do que você fez foi perdido: o workspace, os arquivos de evidência na pasta de saída e esta conversa estão como você os deixou. A etapa não recomeça.

O que fazer agora:
- Não refaça o trabalho da etapa nem repita testes que já passaram.
- Corrija só o que a recusa aponta. Se ela fala do parecer (um campo, um achado, uma evidência citada, um veredito que não combina com os testes), corrija o parecer. Se ela fala de um arquivo (um artefato que não existe na pasta de saída, um arquivo alterado fora do permitido, um valor que não pode ir na entrega), corrija esse arquivo e nada além dele.
- Entregue o parecer de novo, completo, no mesmo formato: todos os campos, não só o que mudou.
- O parecer continua dizendo só o que foi comprovado. Se a recusa mostra que algo não foi de fato comprovado, mude o veredito para o que os fatos sustentam (changes_requested ou blocked) em vez de manter a aprovação.
`, attempt, MaxRepairs, strings.TrimSpace(refusal))
}

// agentStop is the file of the job folder that tells the adapter to end the harness.
const agentStop = "agent.stop"

// stopGrace is how long a job has, after its harness was told to stop, to deliver the output
// and the workspace and end. Tests shorten it.
var stopGrace = 5 * time.Minute

// agentTimedOut reports a context the deadline of the agent ended, and nothing else.
func agentTimedOut(ctx context.Context) bool {
	var cause phaseTimeout
	b, ok := ctx.Value(phaseKey{}).(*PhaseBudget)
	if !ok || ctx.Err() == nil || !errors.As(context.Cause(ctx), &cause) || cause.name != agentDeadline {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.finished
}

// stopAgent ends the harness of a job whose agent ran out of time, without ending the job
// (decision 85): the adapter sees the file, ends the harness and exits, and the job goes on to
// deliver the output and the workspace. It reports whether the job ended within stopGrace: the
// VM then holds a workspace the controller knows and the session of the stage, to be reopened
// for the partial report. Otherwise the job is given up, as before.
func stopAgent(job string, out io.Writer) bool {
	mark := filepath.Join(job, agentStop)
	if err := os.WriteFile(mark+".tmp", []byte("1\r\n"), 0600); err != nil {
		return false
	}
	if err := os.Rename(mark+".tmp", mark); err != nil {
		return false
	}
	io.WriteString(out, "\n[Praxis] O tempo do agente acabou. O controlador interrompeu o processo do agente na VM e espera o trabalho devolver a saída e o workspace.\n")
	deadline := time.Now().Add(stopGrace)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filepath.Join(job, "session.exit")); err == nil {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	io.WriteString(out, "[Praxis] O trabalho não terminou em "+roughly(stopGrace)+" depois da interrupção; a VM é descartada.\n")
	return false
}

// PartialPrompt is the whole message of the reopening of a stage whose agent ran out of time
// (decision 85): the process was cut in the middle of the work, and the agent says in a report
// what it had proved until then, instead of the stage ending with nothing.
func PartialPrompt(stage core.Stage) string {
	verdict := `- Veredito: changes_requested se você já encontrou defeito que precisa de correção (liste cada achado com a evidência que já tem); blocked se nenhum defeito foi encontrado mas faltou comprovar algo que a aprovação exige; passed só se tudo o que a aprovação exige já estava comprovado antes da interrupção.`
	if stage == core.Development || stage == core.Analysis {
		verdict = `- Veredito: passed só se o trabalho desta etapa já estava completo e comprovado antes da interrupção; blocked em qualquer outro caso. O que você já alterou no workspace fica guardado para a próxima rodada.`
	}
	return fmt.Sprintf(`O TEMPO DESTA ETAPA ACABOU: ENTREGA PARCIAL

O limite de tempo do agente nesta etapa terminou e o controlador do Praxis interrompeu o processo no meio do trabalho. Um comando que estava rodando foi cortado: não conte com o resultado dele.

Esta conversa, o workspace e a pasta de saída estão como ficaram. Você tem até %d minutos para entregar o parecer; depois disso a etapa é encerrada sem ele e o que você comprovou se perde.

O que fazer agora:
- Não comece trabalho novo e não rode nada demorado (compilação, suíte de testes, robô de tela). Um comando curto, para conferir um arquivo ou um estado, é aceitável.
- Entregue o parecer completo, no formato de sempre, dizendo só o que foi de fato comprovado até a interrupção. No resumo, diga o que foi feito, o que faltou e por onde quem continuar deve começar.
%s
- Cite como evidência só arquivos que já existem na pasta de saída e testes que já terminaram.
`, partialAgentMinutes, verdict)
}

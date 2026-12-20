package engine

import (
	"errors"
	"fmt"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// Drain: a deployment that does not kill a stage. While the controller drains it starts nothing new
// (stages, coordinations, triages and captures of the boards, proofs, turns of the chat, writes in
// the cards) and waits for what runs to end, at most until a deadline. Nothing of the state changes
// because of it: what waits in the queue stays there and the next controller takes it. The API keeps
// answering, and the actions of people that only queue work are accepted. A drain asked to end the
// controller ends the loop when nothing runs or the deadline passes (Loop; what still runs then is
// interrupted and recovered by the next start, as after any stop); otherwise the controller stays
// idle until it is stopped, or the drain is cancelled.

// DrainCeiling is the longest wait a drain may ask.
const DrainCeiling = 24 * time.Hour

// ErrNotDraining refuses to cancel a drain that is not in course.
var ErrNotDraining = errors.New("o controlador não está em dreno")

type drainState struct {
	since, deadline time.Time
	by              string
	exit            bool
	// done: nothing runs any more; expired: the deadline passed with work still running. Each one is
	// recorded once, with its event.
	done, expired bool
}

// DrainStatus is the drain as the panel and the API show it, with what still runs, by kind.
type DrainStatus struct {
	Active        bool   `json:"active"`
	Since         string `json:"since,omitempty"`
	Deadline      string `json:"deadline,omitempty"`
	By            string `json:"by,omitempty"`
	Exit          bool   `json:"exit"`
	Done          bool   `json:"done"`
	Expired       bool   `json:"expired"`
	Running       int    `json:"running"`
	Stages        int    `json:"stages"`
	Triages       int    `json:"triages"`
	Coordinations int    `json:"coordinations"`
	Proofs        int    `json:"proofs"`
	Health        int    `json:"health"`
	Chats         int    `json:"chats"`
	Boards        int    `json:"boards"`       // captures of the boards and writes in the cards
	QuotaChecks   int    `json:"quota_checks"` // checks of the franchise of accounts (quota.go)
}

// Drain puts the controller in drain for at most wait; exit asks it to end when the drain is over.
// Asked again while it drains, the new wait and exit replace the old ones.
func (e *Engine) Drain(wait time.Duration, exit bool, by string) (DrainStatus, error) {
	if wait <= 0 || wait > DrainCeiling {
		return DrainStatus{}, fmt.Errorf("a espera do dreno vai de 1 minuto a %d horas", int(DrainCeiling.Hours()))
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	if e.drain == nil {
		e.drain = &drainState{since: now}
	}
	e.drain.deadline, e.drain.by, e.drain.exit, e.drain.expired = now.Add(wait), by, exit, false
	// An analysis of code that has not started is answered now as not possible, so the analysis by
	// the model that waits for it ends and does not hold the drain (codeask.go).
	e.drainCode()
	s := e.drainStatus()
	end := "e o controlador fica parado até ser encerrado"
	if exit {
		end = "e o controlador se encerra"
	}
	e.Store.Event("", "drain_started", fmt.Sprintf("%s · dreno para implantação: nada novo começa; %s em curso; espera até %s, %s. As demandas na fila continuam na fila.", by, executions(s.Running), core.ClockText(e.drain.deadline, now), end))
	return s, nil
}

// ResumeDrain ends a drain in course: the controller starts work again from its next round.
func (e *Engine) ResumeDrain(by string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.drain == nil {
		return ErrNotDraining
	}
	e.drain = nil
	e.Store.Event("", "drain_cancelled", by+" · dreno cancelado; o controlador volta a começar trabalho.")
	return nil
}

// Draining returns the drain as it is now; Active false when there is none.
func (e *Engine) Draining() DrainStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.drainStatus()
}

// drainStatus counts what runs, by kind. The caller holds mu.
func (e *Engine) drainStatus() DrainStatus {
	s := DrainStatus{}
	for _, a := range e.active {
		switch {
		case a.triage:
			s.Triages++
		case a.coordination, a.arbitration:
			s.Coordinations++
		case a.proof:
			s.Proofs++
		case a.health:
			s.Health++
		case a.chat:
			s.Chats++
		case a.quota:
			s.QuotaChecks++
		default:
			s.Stages++
		}
	}
	// The analyses by the model hold no place (coordmodel.go), but a drain waits for them too.
	s.Coordinations += len(e.modelRuns)
	// So do the turns of the chat the model answers (chatmodel.go).
	s.Chats += len(e.chatModelRuns)
	if e.capturing {
		s.Boards++
	}
	if e.writing {
		s.Boards++
	}
	s.Running = s.Stages + s.Triages + s.Coordinations + s.Proofs + s.Health + s.Chats + s.Boards + s.QuotaChecks
	if d := e.drain; d != nil {
		s.Active, s.By, s.Exit, s.Done, s.Expired = true, d.by, d.exit, d.done && s.Running == 0, d.expired
		s.Since, s.Deadline = d.since.UTC().Format(time.RFC3339), d.deadline.UTC().Format(time.RFC3339)
	}
	return s
}

// drainOver records, once each, that a drain emptied or that its deadline passed, and reports whether
// the loop ends now: a drain asked to end the controller, over.
func (e *Engine) drainOver() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	d := e.drain
	if d == nil {
		return false
	}
	now := time.Now()
	s := e.drainStatus()
	switch {
	case s.Running == 0:
		if !d.done {
			d.done = true
			e.Store.Event("", "drain_done", "Dreno concluído: nenhuma execução em curso. "+drainNext(d.exit))
		}
	case !d.expired && !now.Before(d.deadline):
		d.expired = true
		e.Store.Event("", "drain_expired", fmt.Sprintf("A espera do dreno venceu com %s em curso. %s O que ainda roda é interrompido ao encerrar e retomado do começo da etapa no próximo início.", executions(s.Running), drainNext(d.exit)))
	}
	return d.exit && (d.done || d.expired)
}

func drainNext(exit bool) string {
	if exit {
		return "O controlador se encerra agora."
	}
	return "O controlador pode ser encerrado."
}

// executions names a count of executions in words.
func executions(n int) string {
	switch n {
	case 0:
		return "nenhuma execução"
	case 1:
		return "1 execução"
	}
	return fmt.Sprintf("%d execuções", n)
}

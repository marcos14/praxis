package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/store"
)

// Human direction of a demand (decision 33): guide a stopped demand and resume it, or move the
// card to another column. Both leave the text as a human note, which every later stage
// receives (runner.HistorySection) and the PR/MR lists.

// Guidable reports whether a human can guide the demand and resume it (Guide): stopped by a
// failure or a block, paused, or waiting for an account. A demand stopped by the cycle limit
// or an impasse is decided by MoreCycles, which takes the same text.
func Guidable(d core.Demand) bool {
	return (!d.ScopeHold || core.Manual(d)) && core.Contains([]string{"failed", "paused", "waiting_agent"}, d.Status) && !core.CycleLimitReached(d)
}

// Movable reports whether a human can move the card (Move): not finished, not given up (it is
// reopened first, giveup.go) and not running.
func Movable(d core.Demand) bool {
	return !core.Finished(d) && d.Status != "running" && d.Status != core.GivenUp
}

// Guide records a human guidance and puts the stopped demand back in the queue, at the stage
// it was in. To direct a demand that is running, a human pauses it first.
func (e *Engine) Guide(id, text, by string) (core.Demand, error) {
	return e.guide(id, text, "", by, true)
}

// guide is Guide with the strategy of the guidance (core.Strategies; empty: none), named in the event.
func (e *Engine) guide(id, text, strategy, by string, humanBudget ...bool) (core.Demand, error) {
	return e.guideNote(id, text, strategy, by, nil, humanBudget...)
}

func (e *Engine) guideNote(id, text, strategy, by string, note *core.HumanNote, humanBudget ...bool) (core.Demand, error) {
	text, err := core.CleanDecisionText(text, true)
	if err != nil {
		return core.Demand{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if _, ok := e.active[id]; ok {
		return d, errors.New("aguarde o encerramento da execução atual: pause a demanda e oriente quando ela parar")
	}
	if d.Status == core.GivenUp {
		return d, ErrGivenUpReopen
	}
	if core.CycleLimitReached(d) {
		return d, errors.New("a demanda parou por limite de ciclos ou impasse: use “Permitir mais ciclos”, que também recebe a orientação")
	}
	if !Guidable(d) {
		return d, errors.New("só uma demanda parada (falha, bloqueio, pausada ou aguardando conta) pode ser orientada e retomada")
	}
	if d.ExecutionBudget.Exhausted() && (len(humanBudget) == 0 || !humanBudget[0]) {
		return d, ErrExecutionBudget
	}
	if grantAttempt(&d) {
		e.Store.Event(id, "attempts_granted", by+" autorizou uma tentativa adicional com orientação: "+text)
	}
	n := core.HumanNote{By: by, At: core.Now(), Text: text}
	if note != nil {
		n = *note
		n.By, n.At, n.Text = by, core.Now(), text
	}
	d.HumanNotes = append(d.HumanNotes, n)
	d.Status, d.Error = "queued", ""
	d.UpdatedAt = core.Now()
	if err := e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	return d, e.Store.Event(id, "guided", fmt.Sprintf("%s orientou e retomou a demanda na etapa de %s%s: %s", by, stageName(d.Stage), strategyClause(strategy), text))
}

// strategyClause names the strategy of a guidance in an event: " (estratégia: dividir em fases
// menores)"; empty without one.
func strategyClause(strategy string) string {
	if name := core.StrategyNames[strategy]; name != "" {
		return " (estratégia: " + name + ")"
	}
	return ""
}

var moveStages = map[string]core.Stage{core.MoveTesting: core.Testing, core.MoveReview: core.Review}

// Move puts the card in another column by a human decision, with a text saying why (or, for
// testing, the scenario to test). Testing runs testing and review; review runs only the review;
// done closes the demand. A moved demand never opens a PR/MR: approved, or moved to done, it
// is closed, and its branch is pushed when it has commits, so the work can go on outside.
func (e *Engine) Move(id, to, text, by string) (core.Demand, error) {
	text, err := core.CleanDecisionText(text, true)
	if err != nil {
		return core.Demand{}, err
	}
	name, ok := core.MoveNames[to]
	if !ok {
		return core.Demand{}, errors.New("coluna inválida: use testing, review ou done")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if _, ok := e.active[id]; ok {
		return d, errors.New("uma etapa está em execução: pause a demanda e mova quando ela parar")
	}
	if !Movable(d) {
		return d, errors.New("a demanda já saiu do fluxo ou está em execução")
	}
	if core.PrerequisitesOpen(d) && to != core.MoveDone {
		return d, ErrPrerequisiteNotReady
	}
	if core.TestOnly(d) && to != core.MoveDone {
		return d, errors.New("uma demanda de teste só tem a etapa de testes: retome-a para testar de novo, ou mova para Concluída para encerrar")
	}
	move := core.ManualMove{From: core.Column(d), To: to, Stage: d.Stage, By: by, At: core.Now(), Text: text}
	d.Moves = append(d.Moves, move)
	d.ScopeHold = false
	d.HumanNotes = append(d.HumanNotes, core.HumanNote{By: by, At: move.At, Text: fmt.Sprintf("Card movido para %s, sem PR no fim: %s", name, text)})
	d.Error, d.CycleLimit, d.Impasse = "", false, false
	d.Feedback = []string{}
	d.TestedSHA, d.ReviewedSHA = "", ""
	message := fmt.Sprintf("%s moveu o card para %s; a demanda termina sem PR. %s", by, name, text)
	switch {
	case to != core.MoveDone:
		d.Stage, d.Status = moveStages[to], "queued"
	case core.TestOnly(d):
		// A test closed by a person publishes nothing: tests not approved stay out of the branch.
		d.Status = core.Closed
		message = fmt.Sprintf("%s encerrou o teste do card sem publicar nada na branch %s. %s", by, d.Test.Branch, text)
		if k, ok := e.Runner.(runner.Keeper); ok {
			k.Release(id)
		}
		os.RemoveAll(filepath.Join(e.Root, "progress", id))
	case d.Workspace == "" || d.CandidateSHA == "" || d.CandidateSHA == d.BaseSHA:
		// Nothing was committed: closed now, with nothing to push.
		d.Status = core.Closed
		message += " Nenhuma alteração para publicar."
		if k, ok := e.Runner.(runner.Keeper); ok {
			k.Release(id)
		}
		os.RemoveAll(filepath.Join(e.Root, "progress", id))
	default:
		// The branch is pushed by the scheduler, outside the lock (close).
		d.Stage, d.Status = core.Publish, "queued"
	}
	d.UpdatedAt = core.Now()
	if err := e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	return d, e.Store.Event(id, "moved", message)
}

// close ends a demand a human moved (Move) where the normal flow would publish: the branch is
// pushed under its name, without a PR/MR, when the demand has commits of its own.
func (e *Engine) close(ctx context.Context, d *core.Demand, token string) error {
	message := "Concluída sem PR por decisão humana."
	if d.Workspace != "" && d.CandidateSHA != "" && d.CandidateSHA != d.BaseSHA {
		if err := e.Git.PushBranch(ctx, *d, token); err != nil {
			return err
		}
		message += fmt.Sprintf(" Branch %s publicada no commit %s, sem PR, para o trabalho continuar fora da plataforma.", d.Branch, short(d.CandidateSHA))
	}
	d.Status, d.Error = core.Closed, ""
	os.RemoveAll(filepath.Join(e.Root, "progress", d.ID))
	e.Store.Event(d.ID, "closed", message)
	// Criteria accepted without verification go with the branch too (unverifiable.go).
	e.humanCheck(d, closedWhere(*d))
	return nil
}

// closedWhere names, for the human check, where a demand closed without a PR/MR left its work.
func closedWhere(d core.Demand) string {
	if d.Test != nil {
		return fmt.Sprintf("Branch %s, commit %s, sem PR/MR", d.Test.Branch, short(d.CandidateSHA))
	}
	if d.CandidateSHA != "" && d.CandidateSHA != d.BaseSHA {
		return fmt.Sprintf("Branch %s, commit %s, sem PR/MR", d.Branch, short(d.CandidateSHA))
	}
	return "Concluída sem PR/MR"
}

// refUsed reports whether a demand of the product, not cancelled, uses the ref.
func (e *Engine) refUsed(productID, ref string) bool {
	ds, err := store.List[core.Demand](e.Store, "demand")
	if err != nil {
		return true
	}
	for _, d := range ds {
		if d.ProductID == productID && d.Status != "cancelled" && strings.EqualFold(d.Ref, ref) {
			return true
		}
	}
	return false
}

func stageName(s core.Stage) string {
	if s == core.Publish {
		return "publicação"
	}
	return stageLabels[s]
}

package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
)

// Demands of kind Test (decision 54, core/testkind.go): a person developed a card outside the
// platform and asks only for its test. The demand starts in the testing, on the head of the
// branch of the person; the tester checks whether what was developed is covered, writes the
// tests that are missing and runs everything that applies, and the gates run as in any demand.
// Approved, the tests written are pushed onto that same branch, without force and without a
// PR/MR, and the demand ends closed. Reproved, it stops for the person: there is no development
// stage, so nothing goes back by itself. Every run of the testing first brings what the branch
// received meanwhile, which is how the person asks for the test again after a fix.

// testStep is what a demand of kind Test does before its stage runs. fresh: the worktree has
// just been created at the head of the branch. done reports that the step is over (the demand
// was closed, sent back to the testing, or failed).
func (e *Engine) testStep(ctx context.Context, d *core.Demand, token string, fresh bool) (done bool, err error) {
	switch {
	case fresh:
		e.Store.Event(d.ID, "test_branch", fmt.Sprintf("Teste do card na branch %s, commit %s. As alterações do card são as feitas desde o commit %s da branch de destino %s.", d.Test.Branch, short(d.Test.HeadSHA), short(d.TargetSHA), d.Product.TargetBranch))
	case d.Stage == core.Testing || d.Stage == core.Publish:
		moved, dropped, err := e.Git.SyncTest(ctx, d, token)
		if err != nil {
			return true, err
		}
		if moved {
			d.Iteration++
			message := fmt.Sprintf("A branch %s avançou para o commit %s: o teste recomeça sobre ele (rodada %d).", d.Test.Branch, short(d.Test.HeadSHA), d.Iteration)
			if dropped {
				message += " Os testes criados antes não se aplicam mais ao código novo e foram descartados; a etapa de testes os escreve de novo."
			} else if d.CandidateSHA != d.Test.HeadSHA {
				message += " Os testes criados antes foram mantidos por cima do commit novo."
			}
			e.Store.Event(d.ID, "test_branch", message)
			if d.Stage == core.Publish {
				// What was approved is another commit: nothing is published before a new testing.
				d.Stage, d.Status = core.Testing, "queued"
				return true, nil
			}
		}
	}
	switch d.Stage {
	case core.Testing:
		return false, nil
	case core.Publish:
		return true, e.finishTest(ctx, d, token)
	}
	return true, errors.New("demanda de teste fora da etapa de testes")
}

// finishTest ends an approved demand of kind Test: the tests the platform wrote, if any, are
// pushed onto the branch of the person, and the demand is closed. A branch that moved between
// the sync and the push sends the demand back to the testing, which syncs again.
func (e *Engine) finishTest(ctx context.Context, d *core.Demand, token string) error {
	if d.CandidateSHA == "" || d.TestedSHA != d.CandidateSHA {
		d.Stage, d.Status = core.Testing, "queued"
		return nil
	}
	files, err := gitops.TestFiles(ctx, *d)
	if err != nil {
		return err
	}
	barrier := e.decisionBarrier(d.ProductID)
	barrier.RLock()
	defer barrier.RUnlock()
	if err := e.validateInputPublication(d); err != nil {
		return nil
	}
	if err := e.validateDecisionPublication(d); err != nil {
		invalidateDecisionValidation(d)
		return err
	}
	if len(files) > 0 {
		if err = e.Git.PushTests(ctx, *d, token); errors.Is(err, gitops.ErrBranchMoved) {
			e.Store.Event(d.ID, "test_branch", fmt.Sprintf("A branch %s recebeu commits enquanto os testes eram publicados: nada foi publicado, e o teste recomeça sobre o commit novo.", d.Test.Branch))
			d.Stage, d.Status = core.Testing, "queued"
			return nil
		}
		if err != nil {
			return err
		}
		d.Test.PushedSHA = d.CandidateSHA
	}
	d.Status, d.Error = core.Closed, ""
	os.RemoveAll(filepath.Join(e.Root, "progress", d.ID))
	outcome := core.TestOutcome(*d)
	if len(files) > 0 {
		outcome += " Arquivos: " + strings.Join(files, ", ") + "."
	}
	e.Store.Event(d.ID, "closed", outcome)
	// Criteria accepted without verification (unverifiable.go): the branch of the person needs a
	// human check, and that notice says so; otherwise whoever asked for the test learns how it ended.
	if e.humanCheck(d, closedWhere(*d)) {
		return nil
	}
	e.notice(*d, core.NoticeTestDone, outcome)
	return nil
}

// testCommitMessage is the message of the commit of tests a demand of kind Test adds to the
// branch of the person.
func testCommitMessage(d core.Demand) string {
	title := strings.Join(strings.Fields(d.Title), " ")
	if len(title) > 120 {
		title = strings.ToValidUTF8(title[:120], "") + "…"
	}
	if d.Ref != "" {
		return fmt.Sprintf("Testes do card %s: %s", d.Ref, title)
	}
	return "Testes do card: " + title
}

// reproveTest stops a demand of kind Test whose testing or gates failed. There is no development
// to go back to: the person fixes the branch and resumes the demand, and the next testing starts
// from the new head of the branch (testStep).
func (e *Engine) reproveTest(d *core.Demand, feedback []string) {
	d.Status = "failed"
	d.Error = fmt.Sprintf("Teste do card reprovado na branch %s (commit %s). Corrija na branch e retome a demanda: o Praxis busca o commit novo e testa de novo. %s", d.Test.Branch, short(d.Test.HeadSHA), strings.Join(feedback, "; "))
	e.waitHuman(*d, "error", d.Error)
}

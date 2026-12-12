package core

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Test is the kind of a demand that only tests a card a person developed outside the platform
// (decision 54): the worktree starts at the head of the branch the person worked on, the only
// stage is the testing (with the gates), and the tests the tester adds are pushed onto that same
// branch, without force and without a PR/MR. Nothing is analysed, developed or reviewed.
const Test = "test"

// TestScope is what a demand of kind Test tests.
type TestScope struct {
	// Branch is the branch of the repository of the product where the person developed the card.
	Branch string `json:"branch"`
	// HeadSHA is the commit of Branch the demand works on: the head when it left the backlog, or
	// the one the latest sync brought (gitops.SyncTest). Empty in the backlog.
	HeadSHA string `json:"head_sha,omitempty"`
	// PushedSHA is the commit with the tests of the platform published on Branch; empty when
	// nothing was published (no test was needed, or the demand has not ended).
	PushedSHA string `json:"pushed_sha,omitempty"`
}

// TestOnly reports a demand that only tests the branch of a person.
func TestOnly(d Demand) bool { return d.Kind == Test }

// FirstStage is the stage a demand starts in: the testing for a demand of kind Test, the
// analysis for every other one.
func FirstStage(d Demand) Stage {
	if TestOnly(d) {
		return Testing
	}
	return Analysis
}

// testBranch is a branch name a person gives: it goes to git as refs/heads/<name>.
var testBranch = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$`)

// CleanTestBranch checks the branch of a demand of kind Test against its product: a plain
// branch name, other than the target branch (which has no change of the card to test).
func CleanTestBranch(p Product, branch string) (string, error) {
	branch = strings.TrimSpace(branch)
	branch = strings.TrimPrefix(branch, "refs/heads/")
	if branch == "" {
		return "", errors.New("informe a branch em que o card foi desenvolvido: a demanda de teste parte dela")
	}
	if !testBranch.MatchString(branch) || strings.Contains(branch, "..") || strings.Contains(branch, "//") || strings.HasSuffix(branch, "/") || strings.HasSuffix(branch, ".") || strings.HasSuffix(branch, ".lock") {
		return "", errors.New("branch do card inválida: use o nome da branch como está no repositório (letras sem acento, números, '.', '_', '-' e '/'), até 200 caracteres")
	}
	if branch == p.TargetBranch {
		return "", fmt.Errorf("a branch do card é a própria branch de destino do produto (%s): não há alteração do card a testar", p.TargetBranch)
	}
	return branch, nil
}

// ValidateRequestKind checks the kind of a new or edited request: a bug or an improvement
// (ValidateKind), or a test, which has no visual proposal. Only a test names a branch.
func ValidateRequestKind(kind string, visual bool, branch string) error {
	if kind == Test {
		if visual {
			return errors.New("proposta visual só pode ser pedida numa melhoria")
		}
		return nil
	}
	if kind != Bug && kind != Improvement {
		return errors.New("informe o tipo da demanda: bug (correção), improvement (melhoria) ou test (teste de um card já desenvolvido)")
	}
	if strings.TrimSpace(branch) != "" {
		return errors.New("a branch do card só existe na demanda de teste; correção e melhoria publicam na branch que o ID interno nomeia")
	}
	return ValidateKind(kind, visual)
}

// SetTestBranch makes the demand a test of branch (already checked by CleanTestBranch), or
// clears the scope of a demand that is no longer a test, and names its branch again.
func (d *Demand) SetTestBranch(branch string) {
	if d.Kind == Test {
		d.Test = &TestScope{Branch: branch}
	} else {
		d.Test = nil
		d.Branch = ""
	}
	d.NameBranch()
}

// Holds reports whether demand d keeps its ID (ref) and its card from a new demand of kind kind.
// A cancelled demand holds nothing. A test that ended holds nothing either, and a new test may
// take the ID and the card of any demand that ended: testing a card already delivered, or
// testing it again after more changes, is what the kind is for. A test still in the flow holds
// them like any other demand.
func Holds(d Demand, kind string) bool {
	if d.Status == "cancelled" {
		return false
	}
	if !Finished(d) {
		return true
	}
	return d.Kind != Test && kind != Test
}

// TestOutcome says how a closed demand of kind Test ended, for the panel and the notice.
func TestOutcome(d Demand) string {
	if !TestOnly(d) || d.Test == nil || d.Status != Closed {
		return ""
	}
	if len(d.Moves) > 0 {
		return "Teste encerrado por decisão humana, sem publicar nada na branch " + d.Test.Branch + "."
	}
	if d.Test.PushedSHA != "" {
		return fmt.Sprintf("Teste aprovado. Os testes criados foram publicados na branch %s (commit %.12s), sem PR.", d.Test.Branch, d.Test.PushedSHA)
	}
	return fmt.Sprintf("Teste aprovado. O que foi desenvolvido na branch %s (commit %.12s) já estava coberto: nenhum teste novo foi publicado.", d.Test.Branch, d.Test.HeadSHA)
}

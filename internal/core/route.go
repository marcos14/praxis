package core

import (
	"fmt"
	"regexp"
	"strings"
)

// Closed is the status of a demand a human ended without a PR/MR (decision 33): moved to
// done, or moved to testing or review and approved there. Nothing runs for it again.
const Closed = "closed"

// Finished reports a demand that left the flow for good: PR/MR open, merged or abandoned
// (decision 111), cancelled or closed.
func Finished(d Demand) bool {
	return Published(d) || d.Status == "cancelled" || d.Status == Closed
}

// Targets of a human move of a card (engine.Move), with their names in the panel.
const (
	MoveTesting = "testing"
	MoveReview  = "review"
	MoveDone    = "done"
)

var MoveNames = map[string]string{MoveTesting: "Testes", MoveReview: "Homologação", MoveDone: "Concluída sem PR"}

// ManualMove is a human decision that put the demand in another column. A demand with one
// never opens a PR/MR: it ends closed, with its branch pushed when it has commits.
type ManualMove struct {
	From  string `json:"from"` // the column the demand was in (Column)
	To    string `json:"to"`   // MoveTesting, MoveReview or MoveDone
	Stage Stage  `json:"stage"`
	By    string `json:"by"`
	At    string `json:"at"`
	Text  string `json:"text"`
}

// Manual reports a demand whose route a human changed (ManualMove): it ends without a PR/MR.
func Manual(d Demand) bool { return len(d.Moves) > 0 }

// refPattern is the internal ID of a demand: it goes into the branch name (BranchName).
var refPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,39}$`)

// CleanRef checks the ID a human gives to a demand that does not come from a board card.
func CleanRef(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", fmt.Errorf("informe o ID interno da demanda (o número do card no board, ou outro identificador único): ele dá o nome da branch")
	}
	if !refPattern.MatchString(ref) {
		return "", fmt.Errorf("ID interno inválido: use até 40 letras sem acento, números, hífen ou sublinhado, começando por letra ou número")
	}
	return ref, nil
}

// BranchName is the branch a demand publishes to (decision 33): hotfix/T_<ref> for a bug (N3),
// T_<ref> for an improvement (customization). Empty without a ref: the demand keeps the
// branch of the controller (LocalBranch), as before the field existed.
func BranchName(kind, ref string) string {
	// A test publishes on the branch of the person (TestScope.Branch), never on one of its own.
	if ref == "" || kind == Test {
		return ""
	}
	if kind == Bug {
		return "hotfix/T_" + ref
	}
	return "T_" + ref
}

// NameBranch sets the published branch of a demand with a ref from its kind and ref. Called
// at creation and whenever the kind can change (backlog edit, conversion into improvement):
// nothing is pushed before the PR or the closing, so renaming costs nothing.
func (d *Demand) NameBranch() {
	if d.Kind == Test {
		// The branch of a test is the one the person developed on, whatever the ref.
		if d.Test != nil {
			d.Branch = d.Test.Branch
		}
		return
	}
	if name := BranchName(d.Kind, d.Ref); name != "" {
		d.Branch = name
	}
}

// LocalBranch is the branch of the demand's worktree in the controller's clone. It never
// changes: the published name (Demand.Branch) may be another one, and a cancelled demand's
// local branch does not collide with a new demand of the same ref.
func LocalBranch(id string) string { return "codex/demand-" + id }

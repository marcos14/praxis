package core

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// The arbitration of a finding (decision 98, phase 4b). A finding that returns the demand by a
// criterion for the third time, or the impasse a tester or a reviewer declares, goes to an arbiter
// before the demand goes back to development: a run that only reads, by an account with the role
// coordination, in a new conversation, of another harness than the one that found it when there is
// one, or else of another account than the ones that found and corrected it. The arbiter answers one
// thing, with a closed schema: the finding holds (and what exactly the criterion still misses, in
// terms development can execute) or it does not (and why, citing the criterion and the evidence).
//
// A finding that does not hold becomes an observation, written as a decision taken without a person,
// and whoever checks cannot raise it again on the same ground (SameFinding). A finding that holds goes
// to development with the text of the arbiter. A finding is arbitrated once: a later return by it only
// spends a cycle. An arbitration that gave no result (time, invalid report, account without use)
// leaves the demand as if there were none, and does not count as the one of the finding.

// ArbitrationReturns is the return by the same criterion that calls the arbiter.
const ArbitrationReturns = 3

// Results of an arbitration.
const (
	ArbUpheld     = "upheld"     // the finding holds
	ArbOverturned = "overturned" // it does not: an observation
	ArbFailed     = "failed"     // no result: as if there were none
	ArbNoAccount  = "no_account" // no account could arbitrate: as if there were none
)

// ArbResultNames are the results in words.
var ArbResultNames = map[string]string{ArbUpheld: "manteve o achado", ArbOverturned: "derrubou o achado", ArbFailed: "falhou, sem resultado", ArbNoAccount: "não houve, por falta de conta"}

// Triggers of an arbitration.
const (
	ArbRepeated = "repeated" // the third return by the same criterion
	ArbImpasse  = "impasse"  // the impasse declared by testing or review
)

// ArbTriggerNames are the triggers in words.
var ArbTriggerNames = map[string]string{ArbRepeated: "terceira devolução pelo mesmo critério", ArbImpasse: "impasse declarado"}

// DemotedArbitrated: the arbiter decided the finding does not hold (decision 98).
const DemotedArbitrated = "arbitrated"

// Arbitration is one arbitration of a finding of d: what called it, the finding and its criterion,
// who found it and who arbitrated, the result and the text of the arbiter.
type Arbitration struct {
	ID            string `json:"id"` // A1, A2...
	Trigger       string `json:"trigger"`
	FindingID     string `json:"finding_id"`
	FindingTitle  string `json:"finding_title"`
	CriterionID   string `json:"criterion_id"`
	CriterionText string `json:"criterion_text"`
	Returns       int    `json:"returns"`
	Stage         Stage  `json:"stage"`
	Iteration     int    `json:"iteration"`
	RunID         string `json:"run_id"`
	FinderAgent   string `json:"finder_agent,omitempty"`
	FinderHarness string `json:"finder_harness,omitempty"`
	// The arbiter: the account, its harness, its run, and why it was chosen ("outro harness" or
	// "outra conta do mesmo harness").
	ArbiterAgent   string `json:"arbiter_agent,omitempty"`
	ArbiterName    string `json:"arbiter_name,omitempty"`
	ArbiterHarness string `json:"arbiter_harness,omitempty"`
	ArbiterRun     string `json:"arbiter_run,omitempty"`
	Choice         string `json:"choice,omitempty"`
	Result         string `json:"result"`
	// Reason is why (the criterion and the evidence); Missing, for a finding that holds, what the
	// criterion still misses; Why, for no result, why there was none.
	Reason     string   `json:"reason,omitempty"`
	Missing    string   `json:"missing,omitempty"`
	Evidence   []string `json:"evidence,omitempty"`
	Why        string   `json:"why,omitempty"`
	DurationMS int64    `json:"duration_ms,omitempty"`
	At         string   `json:"at"`
	FinishedAt string   `json:"finished_at,omitempty"`
}

// Decided says the arbitration gave a result: the one of its finding.
func (a Arbitration) Decided() bool { return a.Result == ArbUpheld || a.Result == ArbOverturned }

// ArbitrationAnswer is what the arbiter answers (the schema of runner/arbitration.go).
type ArbitrationAnswer struct {
	Holds       bool     `json:"holds"`
	CriterionID string   `json:"criterion_id"`
	Reason      string   `json:"reason"`
	Missing     string   `json:"missing"`
	Evidence    []string `json:"evidence"`
}

// ValidateArbitrationAnswer checks an answer of the arbiter about the criterion id.
func ValidateArbitrationAnswer(a *ArbitrationAnswer, id string) error {
	if a == nil {
		return errors.New("parecer sem arbitration")
	}
	if !strings.EqualFold(strings.TrimSpace(a.CriterionID), id) {
		return fmt.Errorf("arbitration.criterion_id deve ser %s, o critério arbitrado", id)
	}
	if len([]rune(strings.TrimSpace(a.Reason))) < 20 {
		return errors.New("arbitration.reason precisa dizer por quê, citando o critério e a evidência")
	}
	if a.Holds && len([]rune(strings.TrimSpace(a.Missing))) < 20 {
		return errors.New("arbitration.missing precisa dizer o que falta para o critério, em termos que o desenvolvimento execute")
	}
	if len(a.Evidence) == 0 {
		return errors.New("arbitration.evidence precisa citar ao menos uma evidência (arquivo:linha, teste ou arquivo da execução)")
	}
	if len(a.Reason) > 6000 || len(a.Missing) > 6000 || len(a.Evidence) > 20 {
		return errors.New("arbitration longa demais")
	}
	return nil
}

// SameFinding says that f is the finding a decided: the same identifier, or, on the same criterion,
// the same title or half of its words in common. That is how a tester raising again a finding the
// arbiter overturned is recognized, whatever identifier it gives it.
func SameFinding(a Arbitration, f Finding) bool {
	if f.ID == a.FindingID {
		return true
	}
	if f.Basis != BasisCriterion || !strings.EqualFold(strings.TrimSpace(f.CriterionID), a.CriterionID) {
		return false
	}
	if key := FollowUpKey(f.Title); key != "" && key == FollowUpKey(a.FindingTitle) {
		return true
	}
	return similarWords(problemWords(f.Title), problemWords(a.FindingTitle))
}

// ArbitrationOf is the decided arbitration of f in d, nil when none.
func ArbitrationOf(d Demand, f Finding) *Arbitration {
	for i := range d.Arbitrations {
		if a := d.Arbitrations[i]; a.Decided() && SameFinding(a, f) {
			return &d.Arbitrations[i]
		}
	}
	return nil
}

// Overturned is the arbitration that overturned f in d, nil when none.
func Overturned(d Demand, f Finding) *Arbitration {
	if a := ArbitrationOf(d, f); a != nil && a.Result == ArbOverturned {
		return a
	}
	return nil
}

// NextArbitration is the next identifier A<n> of d.
func NextArbitration(d Demand) string {
	n := 0
	for _, a := range d.Arbitrations {
		if x, err := strconv.Atoi(strings.TrimPrefix(a.ID, "A")); err == nil && x > n {
			n = x
		}
	}
	return "A" + strconv.Itoa(n+1)
}

// ReturnedCriteria are the criteria of the findings by which a run of testing or review returned the
// demand, as the rule of decision 92 judged its report: the open defects with the basis criterion (a
// finding the arbiter overturned is an observation in it).
func ReturnedCriteria(r Run) []string {
	if r.Status != "changes_requested" || r.Report == nil || r.Convergence == nil || r.Convergence.Blocking[BasisCriterion] == 0 {
		return nil
	}
	out := []string{}
	for _, f := range r.Report.FindingDetails {
		if f.Kind == "defect" && f.State == "open" && f.Basis == BasisCriterion && f.CriterionID != "" {
			out = Add(out, strings.ToUpper(strings.TrimSpace(f.CriterionID)))
		}
	}
	sort.Strings(out)
	return out
}

// ArbitrationLine is an arbitration in one line, for the PR/MR and the panel.
func ArbitrationLine(a Arbitration) string {
	head := fmt.Sprintf("%s (%s, critério %s, achado %s “%s”)", a.ID, ArbTriggerNames[a.Trigger], a.CriterionID, a.FindingID, clipRunes(oneLine(a.FindingTitle), 160))
	switch a.Result {
	case ArbUpheld:
		return head + ": o árbitro manteve o achado. Falta: " + clipRunes(oneLine(a.Missing), 400)
	case ArbOverturned:
		return head + ": o árbitro derrubou o achado, que ficou como observação. Por quê: " + clipRunes(oneLine(a.Reason), 400)
	case ArbNoAccount:
		return head + ": não houve arbitragem (" + oneLine(a.Why) + "); a demanda seguiu contando ciclos"
	}
	return head + ": a arbitragem não deu resultado (" + oneLine(a.Why) + "); a demanda seguiu como sem ela"
}

// ArbitrationSection is the section of the PR/MR with the arbitrations of d; empty without one.
func ArbitrationSection(d Demand) string {
	if len(d.Arbitrations) == 0 {
		return ""
	}
	b := "## Arbitragens de achados (decididas sem uma pessoa)\n\nUm árbitro decidiu, uma vez, se um achado que voltava pelo mesmo critério valia (decisão 98). Confira antes do merge.\n"
	for _, a := range d.Arbitrations {
		b += "\n- " + ArbitrationLine(a)
		if a.ArbiterName != "" {
			b += fmt.Sprintf(" Árbitro: conta %s (%s, %s).", a.ArbiterName, a.ArbiterHarness, a.Choice)
		}
	}
	return b + "\n"
}

// arbitrated is the arbitration that overturned f in d when the arbitration governs d, nil otherwise.
func arbitrated(d Demand, f Finding) *Arbitration {
	if !d.Arbitrate {
		return nil
	}
	return Overturned(d, f)
}

package core

import "strings"

// The official checks once per commit (decision 93). The controller runs the checks of the product on
// a candidate commit once, right after development delivers it, and the stages after it use that
// result: testing reuses it when the tester changed nothing, review reads it. A result is the
// result of the commit only when it passed, or failed for the code with the environment of the
// product checked after the failure; a time limit, a failure of the infrastructure or an environment
// that is down is never one.

// CommitChecksOn reads the switch: on unless the settings say "off".
func (s Settings) CommitChecksOn() bool { return s.CommitChecks != "off" }

// CommitChecksApply says whether the checks once per commit govern the demand: every demand but a
// test of a card (testkind.go), whose only stage is its testing.
func CommitChecksApply(d Demand) bool { return d.Kind != Test }

// What made a round of the official checks run.
const (
	// TriggerDevelopment: right after development delivered the commit, in its own run.
	TriggerDevelopment = "development"
	// TriggerTestingStart: at the start of testing, before the agent, when the commit had no result
	// (a round after development that did not end, a demand in course when this rule came).
	TriggerTestingStart = "testing_start"
	// TriggerTestingEnd: at the end of testing, on the commit with the tests the tester wrote.
	TriggerTestingEnd = "testing_end"
)

// TriggerNames are the names of the triggers for people.
var TriggerNames = map[string]string{TriggerDevelopment: "fim do desenvolvimento", TriggerTestingStart: "começo dos testes", TriggerTestingEnd: "fim dos testes"}

// What a round found.
const (
	RoundPassed      = "passed"
	RoundFunctional  = "functional"  // a check failed for the code, with the environment checked
	RoundOperational = "operational" // a time limit or the infrastructure: proves nothing on the code
	RoundEnvironment = "environment" // a check failed and the check of the environment failed after it
)

// MaxCommitResults is how many results of commits a demand keeps; the oldest goes first.
const MaxCommitResults = 20

// CommitResult is the result of the official checks of one commit of a demand. Key is what the
// result depends on (the tree of the commit, the checks as frozen, the environment, the decisions
// on failures: engine/commitchecks.go); RunID is the run whose Checks hold it. Only a passed result
// is ever reused.
type CommitResult struct {
	Key     string   `json:"key"`
	SHA     string   `json:"sha"`
	Tree    string   `json:"tree"`
	RunID   string   `json:"run_id"`
	Trigger string   `json:"trigger"`
	Passed  bool     `json:"passed"`
	Failed  []string `json:"failed,omitempty"`
	// Covered and Whole are the checks that failed and did not return the demand, covered by the base
	// by cases or failed whole with and without it (decision 96; 20/12/2026); empty before it.
	Covered []string `json:"covered,omitempty"`
	Whole   []string `json:"whole,omitempty"`
	// Stalled are the checks that failed and did not return the demand because the same code had
	// already failed the same way and development changed nothing (decision 106): a reservation.
	Stalled    []string `json:"stalled,omitempty"`
	DurationMS int64    `json:"duration_ms"`
	At         string   `json:"at"`
}

// NotReturnedText says which checks failed and did not return the demand, covered by the base or under
// the reservation of decision 106 (stalled): empty when none.
func NotReturnedText(covered, whole, stalled []string) string {
	parts := []string{}
	for _, n := range stalled {
		parts = append(parts, n+" reprovou de novo as mesmas falhas no mesmo código e segue com ressalva")
	}
	for _, n := range whole {
		parts = append(parts, n+" falhou inteira com e sem a demanda")
	}
	for _, n := range covered {
		parts = append(parts, n+" falhou só em casos que também falham sem a demanda, no commit de destino")
	}
	return strings.Join(parts, "; ")
}

// RunCommitChecks are the rounds of the official checks of one run under decision 93, in order.
// Key is the key of the round whose results are in Run.Checks (the last one that ran or was
// reused); a later stage reuses them only under that key.
type RunCommitChecks struct {
	Key    string        `json:"key,omitempty"`
	Rounds []CommitRound `json:"rounds"`
}

// CommitRound is one round: executed in the run, or the result of another run reused (OriginRunID,
// SavedMS the time it took there). DurationMS is the time of the checks executed in this round.
type CommitRound struct {
	Trigger     string `json:"trigger"`
	SHA         string `json:"sha"`
	Key         string `json:"key"`
	Outcome     string `json:"outcome"`
	Reused      bool   `json:"reused,omitempty"`
	OriginRunID string `json:"origin_run_id,omitempty"`
	DurationMS  int64  `json:"duration_ms"`
	SavedMS     int64  `json:"saved_ms,omitempty"`
	At          string `json:"at"`
}

// PassedResult is the passed result of the commit under key, nil when there is none.
func PassedResult(d Demand, key string) *CommitResult {
	for i := len(d.CommitResults) - 1; i >= 0; i-- {
		if r := d.CommitResults[i]; r.Key == key && r.Passed {
			return &d.CommitResults[i]
		}
	}
	return nil
}

// LatestResult is the latest result of the commit sha, passed or not; nil when there is none.
func LatestResult(d Demand, sha string) *CommitResult {
	for i := len(d.CommitResults) - 1; i >= 0; i-- {
		if d.CommitResults[i].SHA == sha {
			return &d.CommitResults[i]
		}
	}
	return nil
}

// RecordResult keeps a result of a commit: it replaces the one of the same key and drops the
// oldest past MaxCommitResults.
func RecordResult(d *Demand, r CommitResult) {
	kept := []CommitResult{}
	for _, old := range d.CommitResults {
		if old.Key != r.Key {
			kept = append(kept, old)
		}
	}
	kept = append(kept, r)
	if n := len(kept); n > MaxCommitResults {
		kept = kept[n-MaxCommitResults:]
	}
	d.CommitResults = kept
}

// OutputTail is the end of the output of a check, where a tool says what failed, at most max bytes
// on a rune boundary. The caller passes an output already masked.
func OutputTail(output string, max int) string {
	output = strings.TrimSpace(strings.ToValidUTF8(output, "?"))
	if len(output) <= max {
		return output
	}
	cut := output[len(output)-max:]
	for len(cut) > 0 && !utf8Start(cut[0]) {
		cut = cut[1:]
	}
	return "[…]" + cut
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

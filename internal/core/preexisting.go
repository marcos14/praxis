package core

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Preexisting problems (decision 35). The analysis that finds, in the snapshot, a problem older
// than the demand that makes a mandatory check fail or gets in the way of the flow of the request
// does not stop the demand for it: it delivers the plan (and the proposal) and declares each such
// problem in its report (preexisting). A human then chooses, for each one, to ignore it (it is
// handled separately; any failed check still requires a valid, scoped decision) or to
// resolve it (its fix becomes part of the request). In an improvement the choice is made with the
// approval of the proposal; in a bug blocked by a business rule, with the acceptance; in any
// other bug, in a stop of its own (PreexistingPending). Other problems older than the demand
// stay as [PREEXISTENTE] findings and hold nothing. Development, testing and review that stop
// only for such a problem (verdict blocked) declare it the same way and the demand waits for
// a human in their stage (development keeps its code and the demand waits before testing):
// ignored, the stage goes on; resolved, the demand goes back to development.

// PreexistingPending is the status of a bug whose analysis declared preexisting problems that
// wait for a human decision. The scheduler never takes it.
const PreexistingPending = "preexisting_pending"

// Decisions on a preexisting problem.
const (
	PreexistingIgnore  = "ignore"  // handled separately; does not itself waive checks
	PreexistingResolve = "resolve" // its fix becomes part of the request
)

// PreexistingNames are the decisions as the panel and the events show them.
var PreexistingNames = map[string]string{PreexistingIgnore: "ignorar e tratar fora do Praxis", PreexistingResolve: "resolver nesta demanda"}

// Limits of the declaration.
const (
	MaxPreexisting     = 10
	MaxPreexistingText = 4000 // characters of each text field
)

// Preexisting is one problem the analysis declares.
type Preexisting struct {
	Problem   string `json:"problem"`
	Where     string `json:"where"`
	Reproduce string `json:"reproduce"`
	// Impact says how the problem gets in the way of the request (the check that fails, the
	// use that breaks).
	Impact string `json:"impact"`
	// Checks are the names of the mandatory checks of the product it makes fail; empty when it
	// affects the use but no check.
	Checks []string `json:"checks"`
	// Cases are the test cases that fail because of the problem, as the tool of the check names
	// them; empty when they cannot be told apart. Names alone do not authorize an exception;
	// every case still runs and only exact validated decisions can affect acceptance.
	Cases []string `json:"cases,omitempty"`
	// Criteria are the acceptance criteria (CA<n>) the problem keeps a later stage from proving, and
	// BaseEvidence the file of the output of the run that reproduces it without the demand (decision
	// 95, autonomy.go). Only a stage after the analysis writes them, with the rule on; empty in the
	// declarations before it, and left out of the fingerprint of an item when empty.
	Criteria     []string `json:"criteria,omitempty"`
	BaseEvidence string   `json:"base_evidence,omitempty"`
	// ProblemID is, in a declaration under decision 95, the identifier (P1, P2...) of a problem the
	// demand already separated that this one repeats (20/12/2026, autonomy.go); empty otherwise, and
	// left out of the fingerprint.
	ProblemID string `json:"problem_id,omitempty"`
	// OpenCard is, in a declaration under decision 95, the ref of an open follow-up card of the product
	// (input/acompanhamento.json) the stage says is about this same problem (20/12/2026): the
	// controller cites it when it is an open card of the product, and ignores it otherwise. Not the
	// ProblemID, which is of the demand itself; left out of the fingerprint.
	OpenCard string `json:"open_card,omitempty"`
}

// Limits of the cases of one problem.
const (
	MaxPreexistingCases = 50
	MaxCaseName         = 300
)

// PreexistingItem is a declared problem with the human decision on it.
type PreexistingItem struct {
	DecisionIDs []string               `json:"decision_ids,omitempty"`
	Resolution  *PreexistingResolution `json:"resolution,omitempty"`
	Preexisting
	Decision string `json:"decision,omitempty"`
	By       string `json:"by,omitempty"`
	At       string `json:"at,omitempty"`
	Text     string `json:"text,omitempty"`
	// Proof is the proof in the target commit (phase 2, docs/COORDENADOR.md 9.5); nil when nobody
	// asked one. Only a proven problem may be ignored under an authorization; a person may still
	// ignore one without it.
	Proof *Proof `json:"proof,omitempty"`
}

// Proof of a preexisting problem: the controller runs the gates the problem cites at the target
// commit, without the demand, in the same environment, twice, with no agent. The same failure in
// both runs proves the problem older than the demand.
type Proof struct {
	ID          string     `json:"id"`
	Status      string     `json:"status"`
	TargetSHA   string     `json:"target_sha,omitempty"`
	Runs        []ProofRun `json:"runs,omitempty"`
	Reason      string     `json:"reason,omitempty"` // why it is inconclusive or unavailable
	By          string     `json:"by"`
	RequestedAt string     `json:"requested_at"`
	At          string     `json:"at,omitempty"`
}

// ProofRun is one gate in one of the two runs of a proof.
type ProofRun struct {
	Attempt           int          `json:"attempt"`
	Check             string       `json:"check"`
	Result            string       `json:"result"` // passed, same (the failure of the problem), other (another failure), inconclusive
	Detail            string       `json:"detail,omitempty"`
	Seconds           int          `json:"seconds,omitempty"`
	RunID             string       `json:"run_id,omitempty"`
	CaseResults       *CaseResults `json:"case_results,omitempty"`
	Evidence          []string     `json:"evidence,omitempty"`
	EvidenceTruncated bool         `json:"evidence_truncated,omitempty"`
	DurationMS        int64        `json:"duration_ms,omitempty"`
	DurationComplete  bool         `json:"duration_complete"`
	TimedOut          bool         `json:"timed_out,omitempty"`
}

// Statuses of a proof.
const (
	ProofQueued       = "queued"
	ProofRunning      = "running"
	ProofProven       = "proven"       // the same failure in both runs: older than the demand
	ProofNotProven    = "not_proven"   // passed in both: the failure is of the demand
	ProofUnstable     = "unstable"     // failed in one run and passed in the other
	ProofInconclusive = "inconclusive" // time, infrastructure or another failure: a person decides
	ProofUnavailable  = "unavailable"  // nothing to run at the target
)

// Results of a ProofRun.
const (
	ProofPassed = "passed"
	ProofSame   = "same"
	ProofOther  = "other"
	ProofNone   = "inconclusive"
)

// ProofAttempts is how many times the gates run at the target.
const ProofAttempts = 2

// ProofKind is the kind of the documents of the proofs that wait or run (engine/proof.go); the
// result goes to each item (PreexistingItem.Proof).
const ProofKind = "proof"
const ProofStage Stage = "proof"

// ProofDoc is one proof of one or more problems of a demand (Items: their indexes in
// Preexisting.Items), asked at the stop StopEventID.
type ProofDoc struct {
	ProductID     string   `json:"product_id,omitempty"`
	Product       *Product `json:"product,omitempty"`
	ChargeSeconds int      `json:"charge_seconds,omitempty"`
	ActualMS      int64    `json:"actual_ms,omitempty"`
	ID            string   `json:"id"`
	DemandID      string   `json:"demand_id"`
	Items         []int    `json:"items"`
	Status        string   `json:"status"` // queued, running, done
	By            string   `json:"by"`
	TargetSHA     string   `json:"target_sha"`
	StopEventID   int64    `json:"stop_event_id"`
	RequestedAt   string   `json:"requested_at"`
	StartedAt     string   `json:"started_at,omitempty"`
	FinishedAt    string   `json:"finished_at,omitempty"`
}

// ProofDone marks a ProofDoc that ended (its result is in the items).
const ProofDone = "done"

// Proven means authority for an automatic exception, not merely a historical
// label. Old "proven" records came from text/whole-gate/timeout inference. Phase
// 2A keeps those records but cannot authorize them: environment equivalence and
// exact incident/decision scope must be established by phases 2B/2C first.
func (it PreexistingItem) Proven() bool { return false }

// ProofOpen reports whether a proof of the item waits or runs.
func (it PreexistingItem) ProofOpen() bool {
	return it.Proof != nil && (it.Proof.Status == ProofQueued || it.Proof.Status == ProofRunning)
}

// ClassifyProof gives the status of a proof from its runs: each attempt is inconclusive when a gate
// did not finish, passed when every gate passed, the same failure when a gate failed with it, and
// another failure otherwise. Two same → proven; two passed → not proven; one same and one passed →
// unstable; anything else → inconclusive, with why.
func ClassifyProof(runs []ProofRun) (status, reason string) {
	attempts := map[int]string{}
	for _, r := range runs {
		now := attempts[r.Attempt]
		switch {
		case r.Result == ProofNone || now == ProofNone:
			attempts[r.Attempt] = ProofNone
		case r.Result == ProofOther || now == ProofOther:
			attempts[r.Attempt] = ProofOther
		case r.Result == ProofSame || now == ProofSame:
			attempts[r.Attempt] = ProofSame
		default:
			attempts[r.Attempt] = ProofPassed
		}
	}
	if len(attempts) != ProofAttempts {
		return ProofInconclusive, "a verificação não rodou as duas vezes"
	}
	count := map[string]int{}
	for _, a := range attempts {
		count[a]++
	}
	switch {
	case count[ProofNone] > 0:
		return ProofInconclusive, "faltam observações completas e comparáveis para provar o problema no commit de destino"
	case count[ProofSame] == ProofAttempts:
		return ProofProven, ""
	case count[ProofPassed] == ProofAttempts:
		return ProofNotProven, ""
	case count[ProofSame] == 1 && count[ProofPassed] == 1:
		return ProofUnstable, ""
	}
	return ProofInconclusive, "a verificação falhou no commit de destino, mas não pelo problema declarado"
}

// ProofText is the proof of an item in words, for the block of the problem, the dossier and the
// text of the PR.
func ProofText(p *Proof) string {
	if p == nil {
		return ""
	}
	short := p.TargetSHA
	if len(short) > 7 {
		short = short[:7]
	}
	at := ""
	if short != "" {
		at = " no commit de destino " + short
	}
	switch p.Status {
	case ProofQueued:
		return "Prova na fila: a verificação vai rodar duas vezes no commit de destino, sem a demanda."
	case ProofRunning:
		return "Provando: a verificação roda duas vezes no commit de destino, sem a demanda."
	case ProofProven:
		return "Provado: acontece sem a demanda (2 de 2 execuções" + at + ")."
	case ProofNotProven:
		return "Não provado: passou sem a demanda (2 de 2 execuções" + at + "), a falha é desta demanda."
	case ProofUnstable:
		return "Instável (1 de 2): falhou numa execução" + at + " e passou na outra. Uma pessoa decide."
	case ProofInconclusive:
		return "Inconclusivo: " + p.Reason + ". Uma pessoa decide."
	case ProofUnavailable:
		return "Não é possível provar: " + p.Reason + "."
	}
	return ""
}

// PreexistingBlock is the declaration of the latest approved analysis of the demand, with the
// problems a later stage declared after it.
type PreexistingBlock struct {
	Items     []PreexistingItem `json:"items"`
	RunID     string            `json:"run_id"`
	AgentID   string            `json:"agent_id"`
	CreatedAt string            `json:"created_at"`
	// Stage is the stage of the latest declaration: empty (or analysis) when only the analysis
	// declared; development, testing or review when that stage stopped for a problem older
	// than the demand and the demand waits for a human there.
	Stage Stage `json:"stage,omitempty"`
}

// PreexistingLater reports whether the latest declaration came from a stage after the analysis.
func PreexistingLater(d Demand) bool {
	return d.Preexisting != nil && d.Preexisting.Stage != "" && d.Preexisting.Stage != Analysis
}

// ValidatePreexisting checks the declaration of a report against the checks of the product and
// writes each check name as the product registers it (the analysis may change its case).
func ValidatePreexisting(list []Preexisting, checks []Check) error {
	if len(list) > MaxPreexisting {
		return fmt.Errorf("parecer declara %d problemas preexistentes; o máximo é %d", len(list), MaxPreexisting)
	}
	for i := range list {
		p := &list[i]
		for _, f := range []struct{ name, value string }{{"problem", p.Problem}, {"impact", p.Impact}} {
			if strings.TrimSpace(f.value) == "" {
				return fmt.Errorf("problema preexistente %d sem %s", i+1, f.name)
			}
		}
		for _, v := range []string{p.Problem, p.Where, p.Reproduce, p.Impact} {
			if utf8.RuneCountInString(v) > MaxPreexistingText {
				return fmt.Errorf("problema preexistente %d com texto acima de %d caracteres", i+1, MaxPreexistingText)
			}
		}
		names := []string{}
		for _, name := range p.Checks {
			found := ""
			for _, c := range checks {
				if strings.EqualFold(strings.TrimSpace(name), c.Name) {
					found = c.Name
				}
			}
			if found == "" {
				return fmt.Errorf("problema preexistente %d cita a verificação %q, que não é uma verificação obrigatória do produto", i+1, name)
			}
			if !Contains(names, found) {
				names = append(names, found)
			}
		}
		p.Checks = names
		// One case per line reaches the gate: a name is one line, and a repeated one goes once.
		if len(p.Cases) > MaxPreexistingCases {
			return fmt.Errorf("problema preexistente %d cita %d casos de teste; o máximo é %d", i+1, len(p.Cases), MaxPreexistingCases)
		}
		cases := []string{}
		for _, name := range p.Cases {
			name = strings.TrimSpace(name)
			if name == "" || Contains(cases, name) {
				continue
			}
			if strings.ContainsAny(name, "\r\n") || utf8.RuneCountInString(name) > MaxCaseName {
				return fmt.Errorf("problema preexistente %d: cada caso de teste é um nome numa linha, com até %d caracteres", i+1, MaxCaseName)
			}
			cases = append(cases, name)
		}
		if p.Cases = cases; len(cases) == 0 {
			p.Cases = nil
		}
	}
	return nil
}

// PreexistingUndecided reports whether the demand has a declared problem without a decision.
func PreexistingUndecided(d Demand) bool {
	if d.Preexisting == nil {
		return false
	}
	for _, it := range d.Preexisting.Items {
		if it.Decision == "" {
			return true
		}
	}
	return false
}

// WaivedChecks are the checks a human waived in the demand by ignoring a preexisting problem,
// each with the problems that waived it.
func WaivedChecks(d Demand) map[string][]string {
	out := map[string][]string{}
	if d.Preexisting == nil {
		return out
	}
	for _, it := range d.Preexisting.Items {
		if it.Decision != PreexistingIgnore {
			continue
		}
		for _, c := range it.Checks {
			out[c] = append(out[c], it.Problem)
		}
	}
	return out
}

// DecidePreexisting records the human choices, one per undecided problem in order, with an
// optional text. It returns the part of the event that describes them.
func DecidePreexisting(d *Demand, choices []string, text, by string) (string, error) {
	if !PreexistingUndecided(*d) {
		if len(choices) > 0 {
			return "", errors.New("a demanda não tem problema preexistente aguardando decisão")
		}
		return "", nil
	}
	pending := 0
	for _, it := range d.Preexisting.Items {
		if it.Decision == "" {
			pending++
		}
	}
	if len(choices) != pending {
		return "", fmt.Errorf("decida cada problema preexistente: %d aguardam decisão (ignore ou resolve), %d recebidos", pending, len(choices))
	}
	for _, c := range choices {
		if c != PreexistingIgnore && c != PreexistingResolve {
			return "", fmt.Errorf("decisão inválida sobre problema preexistente: %q (use ignore ou resolve)", c)
		}
	}
	at, parts, k := Now(), []string{}, 0
	for i := range d.Preexisting.Items {
		it := &d.Preexisting.Items[i]
		if it.Decision != "" {
			continue
		}
		it.Decision, it.By, it.At, it.Text = choices[k], by, at, text
		k++
		part := fmt.Sprintf("“%s”: %s", firstSentence(it.Problem), PreexistingNames[it.Decision])
		if it.Decision == PreexistingIgnore && len(it.Checks) > 0 {
			part += " (verificações relacionadas: " + strings.Join(it.Checks, ", ") + "; falhas exigem decisão delimitada válida, sem omitir a execução dos casos)"
		}
		parts = append(parts, part)
	}
	message := "Problemas preexistentes decididos por " + by + ": " + strings.Join(parts, "; ") + "."
	if text != "" {
		message += " " + text
	}
	return message, nil
}

// firstSentence shortens a problem for an event.
func firstSentence(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 160 {
		return string(r[:160]) + "…"
	}
	return s
}

// ProofDetail is ProofText without its leading label, for a screen that already shows the result
// as a tag beside it: "Acontece sem a demanda (2 de 2 execuções no commit de destino e7cc838)."
func ProofDetail(p *Proof) string {
	t := ProofText(p)
	if i := strings.Index(t, ": "); i >= 0 {
		t = t[i+2:]
	}
	r, n := utf8.DecodeRuneInString(t)
	if n == 0 {
		return t
	}
	return string(unicode.ToUpper(r)) + t[n:]
}

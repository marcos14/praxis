package core

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Preexisting problems (decision 35). The analysis that finds, in the snapshot, a problem older
// than the demand that makes a mandatory check fail or gets in the way of the flow of the request
// does not stop the demand for it: it delivers the plan (and the proposal) and declares each such
// problem in its report (preexisting). A human then chooses, for each one, to ignore it (it is
// handled outside the platform: the checks it makes fail are waived in this demand) or to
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
	PreexistingIgnore  = "ignore"  // handled outside the platform; its checks are waived here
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
	// them; empty when they cannot be told apart. Ignored, the gate leaves them out (WaivedCases).
	Cases []string `json:"cases,omitempty"`
}

// Limits of the cases of one problem.
const (
	MaxPreexistingCases = 50
	MaxCaseName         = 300
)

// PreexistingItem is a declared problem with the human decision on it.
type PreexistingItem struct {
	Preexisting
	Decision string `json:"decision,omitempty"`
	By       string `json:"by,omitempty"`
	At       string `json:"at,omitempty"`
	Text     string `json:"text,omitempty"`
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
			part += " (dispensa " + strings.Join(it.Checks, ", ") + ")"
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

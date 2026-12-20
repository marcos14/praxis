package core

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The rule of what returns a demand to development (decision 92). A finding of testing or review
// sends the demand back only when it has a ground the controller can check and was reproduced in
// the entry that reports it: it violates an acceptance criterion of the demand (by its ID), it is a
// regression the diff caused in a known use of the product, or it is a security risk in a line the
// diff added. Everything else is an observation: recorded, shown in the panel and in the PR, and
// never a reason for another cycle.

// ConvergenceOn reads the switch of the rule: on unless the settings say "off".
func (s Settings) ConvergenceOn() bool { return s.Convergence != "off" }

// ConvergenceApplies says whether the rule governs the demand: every demand but a test of a card
// (testkind.go), whose tester answers to a person and has no development to send work to.
func ConvergenceApplies(d Demand) bool { return d.Kind != Test }

// AcceptanceItem is one acceptance criterion of a demand with its stable ID: CA<n> from the request
// (Acceptance), CP<n> from the approved proposal, PE<n> from a preexisting problem a person decided to
// resolve (n is its place in the block). Source says which.
type AcceptanceItem struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Text   string `json:"text"`
}

// The bases of a finding that returns the demand.
const (
	BasisCriterion  = "criterion"
	BasisRegression = "regression"
	BasisSecurity   = "security"
)

// Why the controller made an open defect an observation.
const (
	DemotedNoBasis       = "no_basis"
	DemotedNotReproduced = "not_reproduced"
	// DemotedOutsideUsage: a regression shown at the base, but not in a known use of the product. These
	// are listed apart: "Possíveis regressões fora do uso conhecido do produto".
	DemotedOutsideUsage = "outside_usage"
)

// OutsideUsageTitle is the heading of the group of the regressions outside the known use.
const OutsideUsageTitle = "Possíveis regressões fora do uso conhecido do produto"

// maxAcceptanceItems: a request with more items than this is one criterion, the whole text.
const maxAcceptanceItems = 30

var itemMarker = regexp.MustCompile(`^\s*(?:[-*•·▪◦]|\d{1,3}[.)]|[a-z][)])\s+(?:\[[ xX]\]\s+)?(.*)$`)

// AcceptanceItems are the acceptance criteria of d, with their IDs. They are derived each time from
// what a person wrote or approved (the request is immutable once an agent takes the demand, the
// proposal once approved, the decisions on the problems once taken), so the IDs stay the same; the
// analysis never writes them. A request without acceptance criteria has one: the request itself.
func AcceptanceItems(d Demand) []AcceptanceItem {
	out := []AcceptanceItem{}
	request := splitAcceptance(d.Acceptance)
	if len(request) == 0 {
		request = []string{"O comportamento pedido no título e na descrição da demanda: " + strings.TrimSpace(d.Title)}
	}
	for i, text := range request {
		out = append(out, AcceptanceItem{ID: fmt.Sprintf("CA%d", i+1), Source: "request", Text: text})
	}
	if d.Approved() {
		n := 0
		for _, text := range d.Proposal.AcceptanceCriteria {
			if text = strings.TrimSpace(text); text != "" {
				n++
				out = append(out, AcceptanceItem{ID: fmt.Sprintf("CP%d", n), Source: "proposal", Text: text})
			}
		}
	}
	if d.Preexisting != nil {
		for i, it := range d.Preexisting.Items {
			if it.Decision == PreexistingResolve {
				out = append(out, AcceptanceItem{ID: fmt.Sprintf("PE%d", i+1), Source: "preexisting", Text: "Problema anterior à demanda que uma pessoa mandou resolver: " + strings.TrimSpace(it.Problem)})
			}
		}
	}
	return out
}

// splitAcceptance breaks the acceptance text in items. A line with a marker (bullet, number, letter)
// starts an item and the lines after it continue it; a text without any marker has one item per
// line. A leading line that ends with ":" is a heading, not an item. More than maxAcceptanceItems
// items, or a text that cannot be told apart: the whole text is one item.
func splitAcceptance(text string) []string {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	marked := false
	for _, l := range lines {
		if itemMarker.MatchString(l) {
			marked = true
			break
		}
	}
	items := []string{}
	started := false
	for _, l := range lines {
		l = strings.TrimSpace(l)
		switch m := itemMarker.FindStringSubmatch(l); {
		case l == "":
		case !marked:
			items = append(items, l)
		case m != nil:
			items = append(items, strings.TrimSpace(m[1]))
			started = true
		case !started:
			// Before the first item: a heading ("Critérios de aceite:") is not one.
			if !strings.HasSuffix(l, ":") {
				items = append(items, l)
			}
		default:
			items[len(items)-1] += " " + l
		}
	}
	clean := []string{}
	for _, it := range items {
		if it != "" {
			clean = append(clean, it)
		}
	}
	if len(clean) == 0 || len(clean) > maxAcceptanceItems {
		return []string{text}
	}
	return clean
}

// AcceptanceItemOf is the item of the ID, compared without case and spaces.
func AcceptanceItemOf(items []AcceptanceItem, id string) (AcceptanceItem, bool) {
	id = strings.ToUpper(strings.TrimSpace(id))
	for _, it := range items {
		if it.ID == id {
			return it, true
		}
	}
	return AcceptanceItem{}, false
}

// RunConvergence is what the rule did with the findings of one entry of testing or review: the ones
// that return the demand, by basis; the observations the stage declared new; the defects it made
// observations, by why; the observations that came back as defects with a valid ground; and, when
// the entry was lost to the rule after the corrections in the session, the refusal.
type RunConvergence struct {
	Blocking     map[string]int `json:"blocking,omitempty"`
	Observations int            `json:"observations,omitempty"`
	Demoted      map[string]int `json:"demoted,omitempty"`
	Reopened     int            `json:"reopened,omitempty"`
	Refused      string         `json:"refused,omitempty"`
}

// BlockingCount is how many findings of the entry return the demand.
func (c *RunConvergence) BlockingCount() int {
	if c == nil {
		return 0
	}
	n := 0
	for _, v := range c.Blocking {
		n += v
	}
	return n
}

// ConvergenceFacts are what the rule asks of the world outside the report: a file of the output of
// the entry, a line the diff of the demand added, a line of a file at the base commit.
type ConvergenceFacts interface {
	OutputFile(name string) bool
	AddedLine(path string, line int) bool
	BaseLine(path string, line int) bool
}

// ConvergenceRefusal is a report of testing or review that asks for corrections with no finding that
// returns the demand: a refusal of form, corrected by the agent in its session (decision 84).
type ConvergenceRefusal struct{ Text string }

func (e *ConvergenceRefusal) Error() string { return e.Text }

var lineRef = regexp.MustCompile(`^(.+?):(\d{1,7})$`)

// ClearControllerFields drops what only the controller writes from the findings of a report.
func ClearControllerFields(fs []Finding) {
	for i := range fs {
		fs[i].Demoted, fs[i].DemotedNote, fs[i].Reopened = "", "", 0
	}
}

// JudgeFindings applies the rule to the report of an entry of testing or review of d. Every open
// defect either returns the demand (a valid ground and a reproduction in this entry) or becomes an
// observation, with the reason. A report that asks for corrections with none that returns the demand
// is refused for its form (ConvergenceRefusal), with what to do. The ground of a known finding is the
// registered one, as its criterion (decision 83).
func JudgeFindings(d Demand, r Report, facts ConvergenceFacts) (Report, *RunConvergence, error) {
	items := AcceptanceItems(d)
	known := map[string]Finding{}
	for _, f := range d.FindingsLedger {
		known[f.ID] = f
	}
	commands, failed := map[string]bool{}, map[string]bool{}
	for _, t := range r.Tests {
		if strings.TrimSpace(t.Command) == "" {
			continue
		}
		commands[t.Command] = true
		if t.Status == "failed" {
			failed[t.Command] = true
		}
	}
	out := r
	out.FindingDetails = append([]Finding(nil), r.FindingDetails...)
	ClearControllerFields(out.FindingDetails)
	rec := &RunConvergence{}
	type miss struct {
		index      int
		code, note string
	}
	misses := []miss{}
	for i := range out.FindingDetails {
		f := &out.FindingDetails[i]
		old, isKnown := known[f.ID]
		if f.Kind == "observation" && f.Basis == BasisRegression && !knownUsage(d, items, f.Usage, facts) {
			// A regression the stage itself left out of the corrections, outside the known use of the
			// product: listed with the ones the controller made observations, apart.
			f.Demoted, f.DemotedNote = DemotedOutsideUsage, "regressão registrada pela etapa como observação, sem uso conhecido do produto"
			if !isKnown || old.Demoted != DemotedOutsideUsage {
				if rec.Demoted == nil {
					rec.Demoted = map[string]int{}
				}
				rec.Demoted[DemotedOutsideUsage]++
			}
			continue
		}
		if f.Kind == "observation" && !isKnown {
			rec.Observations++
		}
		if f.Kind != "defect" || f.State != "open" {
			continue
		}
		if a := arbitrated(d, *f); a != nil {
			// The arbiter decided it does not hold (decision 98): not raised again on the same ground.
			misses = append(misses, miss{i, DemotedArbitrated, fmt.Sprintf("a arbitragem %s decidiu que este achado não vale pelo critério %s (%s); não o levante de novo", a.ID, a.CriterionID, clipLine(a.Reason, 300))})
			continue
		}
		if isKnown && old.Basis != "" && old.Demoted == "" {
			f.Basis, f.CriterionID, f.BaseEvidence, f.Usage, f.Location = old.Basis, old.CriterionID, old.BaseEvidence, old.Usage, old.Location
		}
		code, note := groundFault(d, items, *f, commands, failed, facts)
		if code == "" {
			if rec.Blocking == nil {
				rec.Blocking = map[string]int{}
			}
			rec.Blocking[f.Basis]++
			if isKnown && old.Kind == "observation" {
				rec.Reopened++
				f.Reopened = old.Reopened + 1
			} else if isKnown {
				f.Reopened = old.Reopened
			}
			continue
		}
		misses = append(misses, miss{i, code, note})
	}
	if r.Verdict == "changes_requested" && rec.BlockingCount() == 0 {
		lines := []string{}
		for _, m := range misses {
			lines = append(lines, fmt.Sprintf("achado “%s”: %s", out.FindingDetails[m.index].ID, m.note))
		}
		text := "parecer inválido: pela regra de convergência, nenhum achado deste parecer devolve a demanda ao desenvolvimento"
		if len(lines) > 0 {
			text += " (" + strings.Join(lines, "; ") + ")"
		} else {
			text += " (não há achado em finding_details com kind=defect e state=open)"
		}
		rec.Refused = text
		return r, rec, &ConvergenceRefusal{Text: text + ". " + convergenceWayOut(items)}
	}
	for _, m := range misses {
		f := &out.FindingDetails[m.index]
		f.Kind, f.Demoted, f.DemotedNote = "observation", m.code, m.note
		if rec.Demoted == nil {
			rec.Demoted = map[string]int{}
		}
		rec.Demoted[m.code]++
	}
	return out, rec, nil
}

// convergenceWayOut is what the refusal asks the agent to do, in its words.
func convergenceWayOut(items []AcceptanceItem) string {
	ids := []string{}
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	return "Faça uma destas coisas, no mesmo parecer: (1) se nada viola um critério de aceite nem é regressão no uso conhecido do produto, entregue verdict=passed, com esses achados como kind=observation (justification diz por quê; numa regressão, mantenha basis, base_evidence e usage) e as evidências dos critérios; (2) para um critério violado, use basis=criterion, criterion_id com um destes IDs: " + strings.Join(ids, ", ") + ", e evidence igual ao tests[].command de um teste failed deste parecer que reproduz a falha, ou ao nome de um arquivo da pasta de saída que a mostra; (3) para uma regressão, use basis=regression, base_evidence (um tests[].command deste parecer ou um arquivo da pasta de saída que mostra que funcionava na base), usage (onde a entrada ou o fluxo aparece no produto: arquivo:linha de um teste, dado de exemplo ou documento do commit base; um arquivo da pasta de saída com o dado na base de teste do produto; ou \"pedido: <trecho do pedido>\") e evidence com a reprodução no candidato; (4) para um risco de segurança que o diff introduziu, use basis=security, location=arquivo:linha de uma linha acrescentada pelo diff, e evidence com a reprodução. Problema anterior à demanda segue a seção PROBLEMA ANTERIOR À DEMANDA."
}

// groundFault says why an open defect does not return the demand ("" when it does), with a note for
// the agent and the panel.
func groundFault(d Demand, items []AcceptanceItem, f Finding, commands, failed map[string]bool, facts ConvergenceFacts) (string, string) {
	reproduced := func() bool {
		ev := strings.TrimSpace(f.Evidence)
		return ev != "" && (failed[ev] || facts.OutputFile(ev))
	}
	switch strings.TrimSpace(f.Basis) {
	case BasisCriterion:
		if strings.TrimSpace(f.CriterionID) == "" {
			return DemotedNoBasis, "basis=criterion sem criterion_id"
		}
		if _, ok := AcceptanceItemOf(items, f.CriterionID); !ok {
			return DemotedNoBasis, fmt.Sprintf("o critério “%s” não é um dos critérios da demanda", clipLine(f.CriterionID, 40))
		}
	case BasisRegression:
		base := strings.TrimSpace(f.BaseEvidence)
		if base == "" || !(commands[base] || facts.OutputFile(base)) {
			return DemotedNoBasis, "regressão sem base_evidence deste parecer (um tests[].command ou um arquivo da pasta de saída que mostra que funcionava na base)"
		}
		if !reproduced() {
			return DemotedNotReproduced, "sem reprodução nesta entrada: evidence não é um teste failed deste parecer nem um arquivo da pasta de saída"
		}
		if !knownUsage(d, items, f.Usage, facts) {
			return DemotedOutsideUsage, "regressão demonstrada, mas usage não mostra a entrada no uso conhecido do produto (arquivo:linha do commit base, arquivo da pasta de saída ou \"pedido: <trecho do pedido>\")"
		}
		return "", ""
	case BasisSecurity:
		m := lineRef.FindStringSubmatch(strings.TrimSpace(f.Location))
		if m == nil {
			return DemotedNoBasis, "basis=security sem location no formato arquivo:linha"
		}
		line, _ := strconv.Atoi(m[2])
		if !facts.AddedLine(cleanRepoPath(m[1]), line) {
			return DemotedNoBasis, fmt.Sprintf("a linha “%s” não foi acrescentada pelo diff da demanda", clipLine(f.Location, 120))
		}
	default:
		return DemotedNoBasis, "sem base: basis vazio ou desconhecido (criterion, regression ou security)"
	}
	if !reproduced() {
		return DemotedNotReproduced, "sem reprodução nesta entrada: evidence não é um teste failed deste parecer nem um arquivo da pasta de saída"
	}
	return "", ""
}

// knownUsage checks where a regression's input appears in the product: a quote of the request, a file
// of the output of the entry, or a line of a file at the base commit.
func knownUsage(d Demand, items []AcceptanceItem, usage string, facts ConvergenceFacts) bool {
	usage = strings.TrimSpace(usage)
	if usage == "" {
		return false
	}
	lower := strings.ToLower(usage)
	if strings.HasPrefix(lower, "pedido:") || strings.HasPrefix(lower, "pedido -") {
		quote := normalQuote(usage[len("pedido:"):])
		if utf8.RuneCountInString(quote) < 4 {
			return false
		}
		texts := []string{d.Title, d.Description, d.Acceptance}
		for _, it := range items {
			texts = append(texts, it.Text)
		}
		return strings.Contains(normalQuote(strings.Join(texts, "\n")), quote)
	}
	if facts.OutputFile(usage) {
		return true
	}
	if m := lineRef.FindStringSubmatch(usage); m != nil {
		line, _ := strconv.Atoi(m[2])
		return line > 0 && facts.BaseLine(cleanRepoPath(m[1]), line)
	}
	return false
}

// normalQuote is a text compared with the request: lower case, one space, no quotes around.
func normalQuote(s string) string {
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	return strings.Trim(s, " \"'“”«»`.")
}

// cleanRepoPath is a path of the repository as an agent writes it: without "./", the workspace or
// backslashes.
func cleanRepoPath(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), `\`, "/")
	for _, prefix := range []string{"/workspace/", "C:/w/workspace/", "c:/w/workspace/", "./"} {
		p = strings.TrimPrefix(p, prefix)
	}
	return p
}

// clipLine is s in one line, at most n runes.
func clipLine(s string, n int) string { return clipRunes(strings.Join(strings.Fields(s), " "), n) }

// Blocking reports a finding of the ledger that returns the demand under the rule: an open defect with
// a ground (the controller kept only the ones it checked).
func Blocking(f Finding) bool {
	return f.Kind == "defect" && f.State == "open" && f.Basis != "" && f.Demoted == ""
}

// GroundText says, for a person and for the developer, on what ground a finding returned the demand:
// the criterion with its text, the regression with its demonstration, the line of the risk.
func GroundText(items []AcceptanceItem, f Finding) string {
	switch f.Basis {
	case BasisCriterion:
		if it, ok := AcceptanceItemOf(items, f.CriterionID); ok {
			return fmt.Sprintf("viola o critério %s: “%s”", it.ID, clipLine(it.Text, 400))
		}
		return "viola o critério " + clipLine(f.CriterionID, 40)
	case BasisRegression:
		return fmt.Sprintf("regressão causada pela mudança: funcionava na base (%s), no uso conhecido do produto (%s)", clipLine(f.BaseEvidence, 200), clipLine(f.Usage, 200))
	case BasisSecurity:
		return "risco de segurança introduzido pelo diff em " + clipLine(f.Location, 200)
	}
	return ""
}

// BlockingFeedback is what development receives from an entry that returned the demand: the summary
// and each finding that returns it, with its ground beside it. Observations never go here.
func BlockingFeedback(d Demand, summary string, fs []Finding) []string {
	items := AcceptanceItems(d)
	out := []string{summary}
	for _, f := range fs {
		if !Blocking(f) {
			continue
		}
		line := fmt.Sprintf("[DEFEITO] %s: %s. %s.", f.ID, clipLine(f.Title, 300), GroundText(items, f))
		if r := clipLine(f.Reproduce, 800); r != "" {
			line += " Reprodução: " + r + "."
		}
		if e := clipLine(f.Evidence, 300); e != "" {
			line += " Evidência: " + e + "."
		}
		out = append(out, line)
	}
	return out
}

// Observations are the findings of the ledger that never return the demand: the ones the stages
// declared as observations and the defects the controller made observations. Outside are the
// regressions outside the known use of the product, listed apart.
func Observations(ledger []Finding) (observations, outside []Finding) {
	for _, f := range ledger {
		if f.Kind != "observation" {
			continue
		}
		if f.Demoted == DemotedOutsideUsage {
			outside = append(outside, f)
		} else {
			observations = append(observations, f)
		}
	}
	return
}

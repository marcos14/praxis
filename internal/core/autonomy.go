package core

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Decisions taken without a person (decision 95, phase 4a1). After the analysis, a problem older
// than the demand that a stage finds outside the official checks no longer stops the demand: the
// stage declares it in preexisting with the criteria it keeps from being proved and the file of
// its output that reproduces it without the demand (base_evidence), and goes on. The controller
// checks what it can (the file exists; the place of the problem is not a file the demand changed),
// treats the problem separately (a follow-up card of the same product, on hold, opened by the
// Praxis itself, or the card already open for it), keeps the criteria it keeps from being proved
// with a reservation, and writes every such decision here, in the panel and in the PR/MR. An item
// that names an official check or its cases (checks, cases) still follows decision 35: the stop
// and the decision of a person, until part 4a2.

// SeparateOn reads the switch: on unless the settings say "off".
func (s Settings) SeparateOn() bool { return s.PreexistingSeparate != "off" }

// SeparateApplies says whether the rule governs the demand: every demand but a test of a card.
func SeparateApplies(d Demand) bool { return d.Kind != Test }

// SeparateStage says whether a stage declares under the rule: the stages after the analysis.
func SeparateStage(s Stage) bool { return s == Development || s == Testing || s == Review }

// Limits of the follow-up cards: per demand of origin and open per product. Above them the problem
// is only in the PR/MR.
const (
	MaxFollowUpsPerDemand  = 5
	MaxOpenFollowUps       = 30
	MaxAutonomyDecisions   = 200
	MaxAutonomyInPR        = 30
	FollowUpRefSuffix      = "-A"
	FollowUpRequestedBy    = "Praxis"
	FollowUpMark           = "Em espera, aberto pelo Praxis"
	AccessStopPrefix       = "Falta de acesso: "
	ScopeStopPrefix        = "Mudança de escopo: "
	SeparateRefusalHeading = "PROBLEMA ANTERIOR À DEMANDA"
)

// Kinds of the decisions taken without a person.
const (
	AutoSeparate        = "separate"              // a verified problem, with a follow-up card opened for it
	AutoSeparateCited   = "separate_cited"        // a verified problem, with the follow-up card already open for it
	AutoSeparateNoCard  = "separate_no_card"      // a verified problem above the limits of the cards: only the PR/MR
	AutoObservation     = "observation"           // a problem the controller could not verify: an observation of the PR/MR
	AutoReserve         = "reserve"               // a criterion the approval did not prove for a verified problem: a person checks it
	AutoReservePending  = "reserve_pending"       // the same, declared by a stage that did not approve: the next testing checks it
	AutoReserveDropped  = "reserve_dropped"       // a reserved criterion a later stage proved
	AutoNotStopped      = "not_stopped"           // a stage that stopped only for such a problem was asked, in its session, to go on
	AutoFindingSeparate = "finding_separate"      // a finding of a problem older than the demand: no decision of a person holds it
	AutoConfirm         = "separate_confirmed"    // a later entry declared again a problem the demand had already separated
	AutoWhole           = "whole_check"           // a check without cases that failed whole on the base too: a person checks it (decision 96)
	AutoArbitrated      = "finding_arbitrated"    // the arbiter decided a finding does not hold: an observation (decision 98)
	AutoUnverifiable    = "unverifiable_reserved" // a criterion a stage could not verify after the analysis goes on with a reservation (decision 99)
	AutoRuleContract    = "rule_contract"         // review flagged the rule change a person accepted in the contract (decision 99)
	AutoRetried         = "auto_retry"            // a stage that failed by the platform was queued again by itself (decision 100)
	AutoEnvRepair       = "environment_repair"    // the controller restarted or restored the environment of the demand (decision 102)
	AutoStalled         = "stalled_check"         // a check that reproved the same failures of the same code again: a reservation (decision 106)
)

// AutonomyKinds are the kinds in the order the panel and the measure show them, with their names.
var AutonomyKinds = []string{AutoSeparate, AutoSeparateCited, AutoSeparateNoCard, AutoObservation, AutoReserve, AutoReservePending, AutoReserveDropped, AutoConfirm, AutoWhole, AutoNotStopped, AutoFindingSeparate, AutoArbitrated, AutoUnverifiable, AutoRuleContract, AutoRetried, AutoEnvRepair, AutoStalled}

var AutonomyNames = map[string]string{
	AutoSeparate:        "problema anterior tratado separadamente, com card de acompanhamento aberto",
	AutoSeparateCited:   "problema anterior tratado separadamente, citando o card de acompanhamento já aberto",
	AutoSeparateNoCard:  "problema anterior tratado separadamente, sem card (limite de cards)",
	AutoObservation:     "problema anterior sem reprodução conferida: registrado como observação",
	AutoReserve:         "critério com ressalva: não provado por causa de um problema anterior",
	AutoReservePending:  "critério com ressalva pendente de conferência pelos testes",
	AutoReserveDropped:  "ressalva retirada: o critério foi provado",
	AutoNotStopped:      "etapa que parou só por problema anterior seguiu, corrigida na sessão",
	AutoFindingSeparate: "achado de problema anterior registrado como separado, sem decisão de uma pessoa",
	AutoWhole:           "verificação sem casos que falha inteira também na base: segue com ressalva",
	AutoConfirm:         "problema anterior já separado, confirmado por outra entrada",
	AutoArbitrated:      "achado derrubado por arbitragem: registrado como observação",
	AutoUnverifiable:    "critério não verificável depois da análise: seguiu com ressalva",
	AutoRuleContract:    "mudança de regra já aceita no contrato da análise",
	AutoRetried:         "falha do Praxis: nova tentativa automática da etapa",
	AutoEnvRepair:       "ambiente da demanda reparado pelo controlador (reiniciado ou restaurado da referência)",
	AutoStalled:         "verificação que reprovou de novo as mesmas falhas no mesmo código: segue com ressalva",
}

// States of a reservation of a criterion.
const (
	ReservationPending  = "pending"  // declared by development or by an entry that did not approve: testing checks it
	ReservationAccepted = "accepted" // declared by an approval of testing or review: a person checks it in the PR/MR
	ReservationDropped  = "dropped"  // a later stage proved the criterion
)

// AutoDecisions is the record of the decisions taken without a person in a demand, the problems they
// treated separately and the reservations of its criteria. Nil in the demands before it.
type AutoDecisions struct {
	Decisions    []AutoDecision         `json:"decisions,omitempty"`
	Problems     []SeparatedProblem     `json:"problems,omitempty"`
	Reservations []CriterionReservation `json:"reservations,omitempty"`
	// Whole are the checks without cases that failed whole on a candidate and on the base (decision 96):
	// the one of the current candidate makes the delivery a human check.
	Whole []WholeCoverage `json:"whole,omitempty"`
}

// AutoDecision is one decision taken without a person.
type AutoDecision struct {
	ID        string   `json:"id"` // D1, D2...
	Kind      string   `json:"kind"`
	Stage     Stage    `json:"stage"`
	Iteration int      `json:"iteration"`
	RunID     string   `json:"run_id,omitempty"`
	At        string   `json:"at"`
	Problem   string   `json:"problem,omitempty"`  // P<n> of the problem it is about
	Criteria  []string `json:"criteria,omitempty"` // the criteria it is about
	FollowUp  string   `json:"follow_up,omitempty"`
	FollowRef string   `json:"follow_up_ref,omitempty"`
	Text      string   `json:"text"`
}

// SeparatedProblem is a problem older than the demand a stage declared under the rule.
type SeparatedProblem struct {
	ID string `json:"id"` // P1, P2...
	Preexisting
	Stage     Stage  `json:"stage"`
	Iteration int    `json:"iteration"`
	RunID     string `json:"run_id"`
	AgentID   string `json:"agent_id,omitempty"`
	At        string `json:"at"`
	// Verified: the controller found base_evidence in the output of the run and the place of the
	// problem cites no file the demand changed. Why says why it did not, when it did not.
	Verified bool   `json:"verified"`
	Why      string `json:"why,omitempty"`
	// The follow-up card: created for this problem, or the one already open for it (Cited); NoCard
	// says why there is none for a verified problem.
	FollowUp  string `json:"follow_up,omitempty"`
	FollowRef string `json:"follow_up_ref,omitempty"`
	Cited     bool   `json:"cited,omitempty"`
	// CardCited says the card was found by the ref the stage cited in open_card (20/12/2026), not by
	// the similarity.
	CardCited bool   `json:"card_cited,omitempty"`
	NoCard    string `json:"no_card,omitempty"`
	// Gate is, for a problem the controller found by comparing a failed official check with the base
	// (decision 96), the check and the cases; nil for the problems a stage declared.
	Gate *GateProblem `json:"gate,omitempty"`
	// Confirmations are the later entries of the demand that declared this same problem again
	// (20/12/2026): no new problem nor card, their criteria added to the ones of the problem.
	Confirmations []ProblemConfirmation `json:"confirmations,omitempty"`
}

// ProblemConfirmation is an entry that declared again a problem the demand had already separated:
// the stage, the run, the agent, its reproduction and the criteria it named.
type ProblemConfirmation struct {
	Stage        Stage    `json:"stage"`
	Iteration    int      `json:"iteration"`
	RunID        string   `json:"run_id"`
	AgentID      string   `json:"agent_id,omitempty"`
	At           string   `json:"at"`
	BaseEvidence string   `json:"base_evidence,omitempty"`
	Criteria     []string `json:"criteria,omitempty"`
	Cited        bool     `json:"cited,omitempty"` // by problem_id, not by the duplicate rule
}

// CriterionReservation is a criterion of the demand not proved because of a verified problem.
type CriterionReservation struct {
	Criterion string `json:"criterion"` // CA<n>
	Text      string `json:"text"`
	Problem   string `json:"problem"` // P<n>
	Stage     Stage  `json:"stage"`
	Iteration int    `json:"iteration"`
	RunID     string `json:"run_id"`
	State     string `json:"state"`
	At        string `json:"at"`
	Reason    string `json:"reason,omitempty"` // why it was dropped
}

// RunAutonomy is what the rule did with one entry: the items of problems older than the demand it
// declared, how many the controller verified, the cards opened and cited, the observations, the
// reservations, the items that followed decision 35 (Gate) and whether the entry had stopped only for
// such a problem and went on, corrected in its session (NotStopped).
type RunAutonomy struct {
	Declared     int      `json:"declared"`
	Verified     int      `json:"verified"`
	Cards        int      `json:"cards"`
	Cited        int      `json:"cited"`
	NoCard       int      `json:"no_card,omitempty"`
	Observations int      `json:"observations"`
	Reserved     []string `json:"reserved,omitempty"`
	Pending      []string `json:"pending,omitempty"`
	Dropped      []string `json:"dropped,omitempty"`
	Gate         int      `json:"gate,omitempty"`
	NotStopped   bool     `json:"not_stopped,omitempty"`
	Findings     int      `json:"findings,omitempty"`
}

// FollowUp marks a demand opened by the Praxis to treat a problem older than other demands: on hold
// until a person releases it. Key is the normalized place of the problem, the rule of duplicates.
type FollowUp struct {
	Key        string           `json:"key"`
	ProblemKey string           `json:"problem_key,omitempty"`
	Origins    []FollowUpOrigin `json:"origins"`
	// Gates are the failures of an official check the card is about (decision 96): check, case and
	// signature (GateProblem.Keys), the rule of duplicates of that path.
	Gates []string `json:"gates,omitempty"`
	// Problem and Where are the problem and the place as the stage that opened the card wrote them,
	// for the stages of other demands to recognize it (20/12/2026); empty in a card from before,
	// whose description has them.
	Problem string `json:"problem,omitempty"`
	Where   string `json:"where,omitempty"`
}

// OpenFollowUpsFile is the input file of a stage with the open follow-up cards of the product.
const OpenFollowUpsFile = "acompanhamento.json"

// OpenFollowUp is an open follow-up card of the product as a stage receives it: the ref it cites in
// open_card, the problem and the place, the demand it came from and when it was opened.
type OpenFollowUp struct {
	Ref         string `json:"ref"`
	Problem     string `json:"problem"`
	Where       string `json:"where"`
	Origin      string `json:"origin"`
	OriginTitle string `json:"origin_title"`
	OpenedAt    string `json:"opened_at"`
}

// OpenFollowUpOf is the card x as a stage receives it; the problem and the place of a card from before
// come from its description.
func OpenFollowUpOf(x Demand) OpenFollowUp {
	o := OpenFollowUp{Ref: x.Ref, OpenedAt: x.CreatedAt}
	if x.FollowUp != nil {
		o.Problem, o.Where = x.FollowUp.Problem, x.FollowUp.Where
		if len(x.FollowUp.Origins) > 0 {
			first := x.FollowUp.Origins[0]
			o.Origin, o.OriginTitle = first.Ref, first.Title
			if o.Origin == "" {
				o.Origin = first.DemandID
			}
		}
	}
	between := func(from, to string) string {
		i := strings.Index(x.Description, from)
		if i < 0 {
			return ""
		}
		rest := x.Description[i+len(from):]
		if j := strings.Index(rest, to); j >= 0 {
			rest = rest[:j]
		}
		return strings.TrimSpace(rest)
	}
	if o.Problem == "" {
		o.Problem = between("\n\nProblema: ", "\n\nOnde: ")
	}
	if o.Where == "" {
		o.Where = between("\n\nOnde: ", "\n\nComo reproduzir: ")
	}
	if o.Problem == "" {
		o.Problem = strings.TrimPrefix(x.Title, "Problema anterior: ")
	}
	return o
}

// FollowUpOrigin is a demand that declared the problem of a follow-up card.
type FollowUpOrigin struct {
	DemandID string `json:"demand_id"`
	Ref      string `json:"ref,omitempty"`
	Title    string `json:"title"`
	Problem  string `json:"problem"` // P<n> in the demand of origin
	Text     string `json:"text"`    // the problem as that demand wrote it
	Stage    Stage  `json:"stage"`
	RunID    string `json:"run_id"`
	At       string `json:"at"`
}

// AgentPreexisting reports an item that names no official check and no case: the one the rule
// treats. The others follow decision 35.
func AgentPreexisting(p Preexisting) bool { return len(p.Checks) == 0 && len(p.Cases) == 0 }

// SplitPreexisting separates the items of the official checks (gate) from the others (agent).
func SplitPreexisting(list []Preexisting) (gate, agent []Preexisting) {
	for _, p := range list {
		if AgentPreexisting(p) {
			agent = append(agent, p)
		} else {
			gate = append(gate, p)
		}
	}
	return gate, agent
}

// ReservedCriteria are the reservations that hold for the demand now: accepted in its current cycle.
func ReservedCriteria(d Demand) []CriterionReservation {
	out := []CriterionReservation{}
	if d.Autonomy == nil {
		return out
	}
	for _, r := range d.Autonomy.Reservations {
		if r.State == ReservationAccepted && r.Iteration == d.Iteration {
			out = append(out, r)
		}
	}
	return out
}

// PendingReservations are the reservations testing has to check.
func PendingReservations(d Demand) []CriterionReservation {
	out := []CriterionReservation{}
	if d.Autonomy == nil {
		return out
	}
	for _, r := range d.Autonomy.Reservations {
		if r.State == ReservationPending {
			out = append(out, r)
		}
	}
	return out
}

// criterionReserved says that a reservation holds for the criterion id now.
func criterionReserved(d Demand, id string) bool {
	for _, r := range ReservedCriteria(d) {
		if strings.EqualFold(r.Criterion, id) {
			return true
		}
	}
	return false
}

// FollowUpKey is the normalized text of the duplicate rule: lower case, the separators of paths as
// slashes, without a leading "./", the punctuation at the ends and the repeated spaces.
func FollowUpKey(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, `\`, "/"))
	s = strings.TrimPrefix(strings.Join(strings.Fields(s), " "), "./")
	return strings.TrimFunc(s, func(r rune) bool { return unicode.IsPunct(r) && r != '/' && r != '_' })
}

// problemWords are the words of a problem the duplicate rule compares: four letters or more.
func problemWords(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len([]rune(w)) >= 4 {
			out[w] = true
		}
	}
	return out
}

// SameProblem is the duplicate rule between demands of a product (decision 95, revised on
// 20/12/2026): the same normalized problem; or problems with at least half of their words of four
// letters or more in common (Jaccard) in places that share at least half of the words of the shorter
// one (the place is written in many ways: a later wording of the same screen, file and line still
// matches). Without a place on either side, only the same normalized problem. The same place with
// another problem, and a similar problem in a place without words in common, are not the same.
func SameProblem(f FollowUp, where, problem string) bool {
	pkey := FollowUpKey(problem)
	if pkey != "" && f.ProblemKey == pkey {
		return true
	}
	if FollowUpKey(where) == "" || f.Key == "" {
		return false
	}
	return similarWords(problemWords(problem), problemWords(f.ProblemKey)) && placeWords(problemWords(where), problemWords(f.Key))
}

// SameDemandProblem is the rule inside one demand: a later entry that declares a problem the demand
// already separated, by the same normalized problem or half of the words in common, whatever place it
// writes (20/12/2026). The identifier it cites (problem_id) is checked before, by the caller.
func SameDemandProblem(old SeparatedProblem, problem string) bool {
	pkey := FollowUpKey(problem)
	if pkey != "" && FollowUpKey(old.Problem) == pkey {
		return true
	}
	return similarWords(problemWords(problem), problemWords(old.Problem))
}

// similarWords: at least half of the words of the two in common (Jaccard).
func similarWords(a, b map[string]bool) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	common := 0
	for w := range a {
		if b[w] {
			common++
		}
	}
	return float64(common)*2 >= float64(len(a)+len(b)-common)
}

// placeWords: at least half of the words of the shorter place in the other one.
func placeWords(a, b map[string]bool) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	common := 0
	for w := range a {
		if b[w] {
			common++
		}
	}
	return common*2 >= min(len(a), len(b))
}

// RepeatOf is the criterion of the request that a criterion of the proposal only repeats: the same
// words, in the same order, after an optional "CA<n>" at its start (quotes, punctuation and case do
// not count). The model of decision 92 has no link from CP to CA; this is only to show them together.
func RepeatOf(d Demand, id string) (string, bool) {
	items := AcceptanceItems(d)
	it, ok := AcceptanceItemOf(items, id)
	if !ok || it.Source != "proposal" {
		return "", false
	}
	words := criterionWords(it.Text)
	if len(words) > 0 && len(words[0]) > 2 && words[0][:2] == "ca" && strings.Trim(words[0][2:], "0123456789") == "" {
		words = words[1:]
	}
	text := strings.Join(words, " ")
	for _, x := range items {
		if x.Source == "request" && text != "" && strings.Join(criterionWords(x.Text), " ") == text {
			return x.ID, true
		}
	}
	return "", false
}

func criterionWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// CriteriaNames are criteria ids as a line shows them: a criterion of the proposal that only repeats
// one of the request goes with it, "CA3 (e CP3, que o repete)", and not alone.
func CriteriaNames(d Demand, ids []string) []string {
	in := map[string]bool{}
	for _, id := range ids {
		in[id] = true
	}
	repeats := map[string][]string{}
	skip := map[string]bool{}
	for _, id := range ids {
		if ca, ok := RepeatOf(d, id); ok && in[ca] {
			repeats[ca] = append(repeats[ca], id)
			skip[id] = true
		}
	}
	out := []string{}
	for _, id := range ids {
		if skip[id] {
			continue
		}
		if r := repeats[id]; len(r) > 0 {
			id += " (e " + strings.Join(r, ", ") + ", que o repete)"
		}
		out = append(out, id)
	}
	return out
}

// FollowUpOpen says whether a follow-up card can still receive another origin: not finished.
func FollowUpOpen(d Demand) bool { return d.FollowUp != nil && !Finished(d) && d.Status != GivenUp }

// SeparateFindings records a finding of a problem older than the demand that waited for the
// decision of a person (pending_decision) as treated separately: under the rule no decision of a
// person holds it. It returns the list changed and the IDs of the findings it changed.
func SeparateFindings(fs []Finding) ([]Finding, []string) {
	if len(fs) == 0 {
		return fs, nil
	}
	out := make([]Finding, len(fs))
	changed := []string{}
	for i, f := range fs {
		if f.Kind == "preexisting" && f.State == "pending_decision" {
			f.State = FindingSeparated
			changed = append(changed, f.ID)
		}
		out[i] = f
	}
	return out, changed
}

// FindingSeparated is the state of a finding of a problem older than the demand treated separately.
const FindingSeparated = "separated"

// AddAutoDecision appends a decision to the record of d, with its ID, up to the limit.
func AddAutoDecision(d *Demand, x AutoDecision) AutoDecision {
	if d.Autonomy == nil {
		d.Autonomy = &AutoDecisions{}
	}
	x.ID = fmt.Sprintf("D%d", len(d.Autonomy.Decisions)+1)
	if len(d.Autonomy.Decisions) < MaxAutonomyDecisions {
		d.Autonomy.Decisions = append(d.Autonomy.Decisions, x)
	}
	return x
}

// AutonomySection is the section of the PR/MR with the decisions taken without a person, in
// Markdown, after the human check: a cut of the body never takes it out. Empty without decisions.
func AutonomySection(d Demand) string { return autonomySection(d, false) }

// AutonomySectionShort is the section without the description and the place of each problem, for a
// PR/MR whose provider limits the size (forge.body): the decisions themselves are never the ones cut.
func AutonomySectionShort(d Demand) string { return autonomySection(d, true) }

// autonomyLine is one line of the section: the decisions of one entry about one problem (the
// separation or the confirmation and the reservation of its criteria), or one decision alone.
type autonomyLine struct {
	head     AutoDecision
	ids      []string
	pending  []string
	accepted []string
	findings []string
}

// autonomyLines groups the decisions (20/12/2026): one line per problem and per entry, with the
// criteria of its reservation in a list; a finding recorded as separated in the same entry goes with
// that line. The record keeps every decision.
func autonomyLines(d Demand) []*autonomyLine {
	grouped := map[string]bool{AutoSeparate: true, AutoSeparateCited: true, AutoSeparateNoCard: true, AutoConfirm: true, AutoReserve: true, AutoReservePending: true}
	lines := []*autonomyLine{}
	byKey := map[string]*autonomyLine{}
	firstOfRun := map[string]*autonomyLine{}
	findings := map[string][]AutoDecision{}
	for _, x := range d.Autonomy.Decisions {
		if x.Kind == AutoFindingSeparate && x.RunID != "" {
			findings[x.RunID] = append(findings[x.RunID], x)
			continue
		}
		key := ""
		if grouped[x.Kind] && x.Problem != "" {
			key = x.RunID + "|" + x.Problem
		}
		l := byKey[key]
		if l == nil || key == "" {
			l = &autonomyLine{head: x}
			lines = append(lines, l)
			if key != "" {
				byKey[key] = l
				if firstOfRun[x.RunID] == nil {
					firstOfRun[x.RunID] = l
				}
			}
		}
		l.ids = append(l.ids, x.ID)
		switch x.Kind {
		case AutoReserve:
			l.accepted = append(l.accepted, x.Criteria...)
		case AutoReservePending:
			l.pending = append(l.pending, x.Criteria...)
		}
		if (x.Kind != AutoReserve && x.Kind != AutoReservePending) && (l.head.Kind == AutoReserve || l.head.Kind == AutoReservePending) {
			l.head = x
		}
	}
	for run, list := range findings {
		l := firstOfRun[run]
		for _, x := range list {
			if l == nil {
				lines = append(lines, &autonomyLine{head: x, ids: []string{x.ID}})
				continue
			}
			l.ids = append(l.ids, x.ID)
			l.findings = append(l.findings, x.Text)
		}
	}
	for _, l := range lines {
		sort.SliceStable(l.ids, func(i, j int) bool { return decisionNumber(l.ids[i]) < decisionNumber(l.ids[j]) })
	}
	sort.SliceStable(lines, func(i, j int) bool { return decisionNumber(lines[i].ids[0]) < decisionNumber(lines[j].ids[0]) })
	return lines
}

func decisionNumber(id string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(id, "D"))
	return n
}

func autonomySection(d Demand, short bool) string {
	if d.Autonomy == nil || len(d.Autonomy.Decisions) == 0 {
		return ""
	}
	b := strings.Builder{}
	b.WriteString("## Decisões tomadas sem uma pessoa\n\n")
	b.WriteString("O Praxis decidiu sozinho, dentro do que a demanda aprovou (decisão 95). Confira cada uma antes do merge; os cards de acompanhamento estão em espera no Praxis, abertos por ele, e nenhum agente os assume até uma pessoa liberar.\n\n")
	problems := map[string]SeparatedProblem{}
	for _, p := range d.Autonomy.Problems {
		problems[p.ID] = p
	}
	lines := autonomyLines(d)
	extra := 0
	if len(lines) > MaxAutonomyInPR {
		extra, lines = len(lines)-MaxAutonomyInPR, lines[len(lines)-MaxAutonomyInPR:]
	}
	described := map[string]bool{}
	for _, l := range lines {
		x := l.head
		text := x.Text
		if x.Kind == AutoReserve || x.Kind == AutoReservePending {
			text = ""
		}
		fmt.Fprintf(&b, "- **%s · %s, ciclo %d · %s.**", strings.Join(l.ids, ", "), StageNames[x.Stage], x.Iteration, AutonomyNames[x.Kind])
		if text != "" {
			b.WriteString(" " + clipLine(text, 600))
		}
		if len(l.pending) > 0 {
			fmt.Fprintf(&b, " Critério(s) %s não provado(s) nesta entrada: os testes os conferem.", strings.Join(CriteriaNames(d, l.pending), ", "))
		}
		if len(l.accepted) > 0 {
			fmt.Fprintf(&b, " Critério(s) %s com ressalva, sem prova: o PR/MR sai em rascunho, para uma pessoa conferir.", strings.Join(CriteriaNames(d, l.accepted), ", "))
		}
		if len(l.findings) > 0 {
			b.WriteString(" " + clipLine(strings.Join(l.findings, " "), 300))
		}
		if p, ok := problems[x.Problem]; ok && x.Kind != AutoReserveDropped {
			switch {
			case described[p.ID] || short:
				fmt.Fprintf(&b, " Problema %s.", p.ID)
			default:
				fmt.Fprintf(&b, " Problema %s: %s", p.ID, clipLine(p.Problem, 300))
				if w := clipLine(p.Where, 200); w != "" {
					b.WriteString(" (onde: " + w + ")")
				}
				b.WriteString(".")
			}
			described[p.ID] = true
		}
		if x.FollowRef != "" {
			fmt.Fprintf(&b, " Card de acompanhamento: %s (em espera, aberto pelo Praxis).", x.FollowRef)
		}
		b.WriteString("\n")
	}
	if extra > 0 {
		fmt.Fprintf(&b, "- e mais %d linha(s) de decisões anteriores, no painel da demanda.\n", extra)
	}
	return b.String()
}

// ReservationSection lists, in the section of the human check, the criteria that hold a reservation.
func reservationLines(d Demand) []string {
	out := []string{}
	problems := map[string]SeparatedProblem{}
	if d.Autonomy != nil {
		for _, p := range d.Autonomy.Problems {
			problems[p.ID] = p
		}
	}
	for _, r := range ShownReservations(d) {
		line := fmt.Sprintf("**%s: %s** (com ressalva, decidido sem uma pessoa)", r.Criterion, oneLine(r.Text))
		if p, ok := problems[r.Problem]; ok {
			line += fmt.Sprintf("\n   - Por quê: o problema anterior à demanda %s impede prová-lo aqui: %s", p.ID, clipLine(p.Problem, 300))
			line += "\n   - Reprodução sem a demanda: arquivo " + clipLine(p.BaseEvidence, 200) + " da execução " + p.RunID + "."
			if p.FollowRef != "" {
				line += "\n   - Card de acompanhamento: " + p.FollowRef + "."
			}
		}
		line += "\n   - Como conferir: confira o critério à mão antes do merge, ou depois que o problema for resolvido."
		out = append(out, line)
	}
	return out
}

// ShownReservations are the reservations that hold, as the PR/MR and the notices show them: a
// criterion of the proposal that only repeats a reserved one of the request goes in its line
// (Criterion becomes "CA3 (e CP3, que o repete)").
func ShownReservations(d Demand) []CriterionReservation {
	reserved := ReservedCriteria(d)
	ids := []string{}
	for _, r := range reserved {
		ids = append(ids, r.Criterion)
	}
	names := CriteriaNames(d, ids)
	out := []CriterionReservation{}
	for _, r := range reserved {
		if name, ok := criterionName(names, r.Criterion); ok {
			r.Criterion = name
			out = append(out, r)
		}
	}
	return out
}

// criterionName is the name of id among names (CriteriaNames): false when it goes in another line.
func criterionName(names []string, id string) (string, bool) {
	for _, n := range names {
		if n == id || strings.HasPrefix(n, id+" (") {
			return n, true
		}
	}
	return "", false
}

// stalledLine is, in the section of the human check, a check that reproved the same failures of the same
// code again and went on (decision 106): what failed, why it was not returned once more, how to check.
func stalledLine(w WholeCoverage) string {
	line := fmt.Sprintf("**Verificação %s** (reprovada, seguiu com ressalva, decidido sem uma pessoa)", oneLine(w.Check))
	what := "a verificação reprovou"
	if len(w.Cases) > 0 {
		what = "a verificação reprovou nos casos " + oneLine(strings.Join(w.Cases, "; "))
	}
	line += fmt.Sprintf("\n   - Por quê: %s, no commit %.12s. O desenvolvimento recebeu essas falhas, devolveu o mesmo código sem ter o que mudar, e elas se repetiram iguais; a comparação com o commit de destino, sem a demanda, não as explicou. Outra volta ao desenvolvimento não mudaria nada, então a demanda seguiu e os testes e a homologação receberam o pedido de conferir se a falha é desta demanda.", what, w.SHA)
	line += "\n   - Como conferir: rode esses casos à mão, com e sem a demanda, antes do merge. Esta ressalva não diz que a falha não é da demanda."
	return line
}

// wholeLines list, in the section of the human check, the checks without cases that failed whole on
// the base too (decision 96): in simple words, they showed nothing about this demand. The checks of
// decision 106 come in the same list, each with its own words.
func wholeLines(d Demand) []string {
	out := []string{}
	for _, w := range WholeCovered(d) {
		if w.Stalled {
			out = append(out, stalledLine(w))
			continue
		}
		line := fmt.Sprintf("**Verificação %s** (falhou inteira também sem a demanda, decidido sem uma pessoa)", oneLine(w.Check))
		line += fmt.Sprintf("\n   - Por quê: esta verificação não mostrou nada sobre esta demanda: ela falha inteira com e sem a demanda (também no commit de destino, %.12s, sem ela) e não separa casos, então não dá para saber por ela se a demanda quebrou mais alguma coisa que ela verifica. A comparação das duas saídas, com e sem a demanda, foi pedida aos testes e à homologação.", w.TargetSHA)
		if w.FollowRef != "" {
			line += "\n   - Card de acompanhamento: " + w.FollowRef + "."
		}
		line += "\n   - Como conferir: rode à mão o que a verificação cobre, na parte que a demanda alterou, antes do merge."
		out = append(out, line)
	}
	return out
}

// Causes of a stop (decision 95): what a stop after the analysis is for. Only scope, access and
// cost are causes the phase keeps; platform is a failure of the Praxis, for whoever administers it;
// other is what the phase still has to remove. A stop before development is of the analysis, where
// the questions are asked.
const (
	CauseAnalysis = "analysis"
	CauseScope    = "scope"
	CauseAccess   = "access"
	CauseCost     = "cost"
	CausePlatform = "platform"
	CauseOther    = "other"
)

// StopCauses are the causes in the order of the screens, with their names.
var StopCauses = []string{CauseScope, CauseAccess, CauseCost, CausePlatform, CauseOther, CauseAnalysis}

var StopCauseNames = map[string]string{CauseAnalysis: "na análise", CauseScope: "mudança de escopo", CauseAccess: "falta de acesso", CauseCost: "teto de custo", CausePlatform: "falha do Praxis", CauseOther: "outra (a eliminar)"}

// StopCause is the cause of a stop event of kind with message; afterAnalysis says the demand had
// already left the analysis. It reads the texts the engine writes, like Classify.
func StopCause(kind, message string, afterAnalysis bool) string {
	if !afterAnalysis || kind == AwaitingApproval || kind == LinkPending {
		return CauseAnalysis
	}
	if strings.HasPrefix(message, PlatformStopPrefix) {
		// A failure of the Praxis whose automatic re-entries ran out (decision 100), whatever its last error says.
		return CausePlatform
	}
	lower := strings.ToLower(message)
	switch kind {
	case RuleBlocked:
		return CauseScope
	case PrerequisitesPending:
		return CauseAccess
	case "cycle_limit":
		return CauseCost
	case "impasse", PreexistingPending, UnverifiablePending:
		return CauseOther
	}
	if strings.HasPrefix(lower, strings.ToLower(ScopeStopPrefix)) {
		return CauseScope
	}
	if strings.HasPrefix(lower, strings.ToLower(AccessStopPrefix)) || strings.Contains(lower, "pré-requisito") || strings.Contains(lower, "ambiente de teste do produto") {
		return CauseAccess
	}
	if strings.Contains(lower, "limite de ciclos") || strings.Contains(lower, "limite de tentativas") {
		return CauseCost
	}
	switch Classify(Demand{Status: "failed"}, message, nil) {
	case SitStageTimeout, SitCheckTimeout:
		return CauseCost
	case SitUsageLimit, SitCredential:
		return CauseAccess
	case SitNotProven, SitTargetConflict:
		return CauseOther
	}
	return CausePlatform
}

// SortedCriteria returns the IDs in order, upper case, without repetition.
func SortedCriteria(ids []string) []string {
	out := []string{}
	for _, id := range ids {
		id = strings.ToUpper(strings.TrimSpace(id))
		if id != "" && !Contains(out, id) {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// NothingProved says that no criterion of the demand can have a proof here: each one holds a
// reservation or was accepted as one the platform cannot verify, and at least one holds a
// reservation. That is the stop of decision 95, for lack of access.
func NothingProved(d Demand) bool {
	reserved := false
	for _, it := range AcceptanceItems(d) {
		switch {
		case criterionReserved(d, it.ID):
			reserved = true
		case unverifiableAccepted(d, it):
		default:
			return false
		}
	}
	return reserved
}

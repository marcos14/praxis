package core

import (
	"fmt"
	"sort"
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
	SeparateRefusalHeading = "PROBLEMA ANTERIOR À DEMANDA"
)

// Kinds of the decisions taken without a person.
const (
	AutoSeparate        = "separate"         // a verified problem, with a follow-up card opened for it
	AutoSeparateCited   = "separate_cited"   // a verified problem, with the follow-up card already open for it
	AutoSeparateNoCard  = "separate_no_card" // a verified problem above the limits of the cards: only the PR/MR
	AutoObservation     = "observation"      // a problem the controller could not verify: an observation of the PR/MR
	AutoReserve         = "reserve"          // a criterion the approval did not prove for a verified problem: a person checks it
	AutoReservePending  = "reserve_pending"  // the same, declared by a stage that did not approve: the next testing checks it
	AutoReserveDropped  = "reserve_dropped"  // a reserved criterion a later stage proved
	AutoNotStopped      = "not_stopped"      // a stage that stopped only for such a problem was asked, in its session, to go on
	AutoFindingSeparate = "finding_separate" // a finding of a problem older than the demand: no decision of a person holds it
)

// AutonomyKinds are the kinds in the order the panel and the measure show them, with their names.
var AutonomyKinds = []string{AutoSeparate, AutoSeparateCited, AutoSeparateNoCard, AutoObservation, AutoReserve, AutoReservePending, AutoReserveDropped, AutoNotStopped, AutoFindingSeparate}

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
	NoCard    string `json:"no_card,omitempty"`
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

// SameProblem is the duplicate rule (decision 95): the same normalized place (where) and, of the
// words of four letters or more of the two problems, at least half in common (Jaccard), or the
// same normalized problem. Without a place, only the same normalized problem. It escapes the same
// problem written with another place (a file in one, a screen in the other) and with other words;
// it joins two problems of the same place with the same words.
func SameProblem(f FollowUp, where, problem string) bool {
	key, pkey := FollowUpKey(where), FollowUpKey(problem)
	if key == "" || f.Key == "" {
		return pkey != "" && f.ProblemKey == pkey
	}
	if key != f.Key {
		return false
	}
	if pkey != "" && f.ProblemKey == pkey {
		return true
	}
	a, b := problemWords(problem), problemWords(f.ProblemKey)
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
func AutonomySection(d Demand) string {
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
	list := d.Autonomy.Decisions
	extra := 0
	if len(list) > MaxAutonomyInPR {
		extra, list = len(list)-MaxAutonomyInPR, list[len(list)-MaxAutonomyInPR:]
	}
	for _, x := range list {
		fmt.Fprintf(&b, "- **%s · %s, ciclo %d · %s.** %s", x.ID, StageNames[x.Stage], x.Iteration, AutonomyNames[x.Kind], clipLine(x.Text, 600))
		if p, ok := problems[x.Problem]; ok && x.Kind != AutoReserveDropped {
			fmt.Fprintf(&b, " Problema %s: %s", p.ID, clipLine(p.Problem, 300))
			if w := clipLine(p.Where, 200); w != "" {
				b.WriteString(" (onde: " + w + ")")
			}
			b.WriteString(".")
		}
		if x.FollowRef != "" {
			fmt.Fprintf(&b, " Card de acompanhamento: %s (em espera, aberto pelo Praxis).", x.FollowRef)
		}
		b.WriteString("\n")
	}
	if extra > 0 {
		fmt.Fprintf(&b, "- e mais %d decisão(ões) anteriores, no painel da demanda.\n", extra)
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
	for _, r := range ReservedCriteria(d) {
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

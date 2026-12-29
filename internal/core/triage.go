package core

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Triage of the cards of the board of a product (decision 36): the controller captures the cards
// the filter of the product selects, an agent reads each one against the code (is there an
// alternative already built? how much does it weigh in each criterion?), the controller computes
// the score and a human approves or rejects. An approved card becomes a demand; until then it is
// an Intake, never a demand: nothing of the pipeline sees it.

// Triage is the stage of the run of a triage. It is not a stage of a demand (AgentStages): the
// accounts that analyze are the ones that triage.
const Triage Stage = "triage"

// Sources of the grade of a criterion.
const (
	CriterionAgent = "agent" // the triage grades it, from 1 to 5, reading the card and the code
	CriterionField = "field" // a field of the card gives it
)

// Scales of a criterion that comes from a field of the card.
const (
	ScalePercent = "percent" // a number from 0 to 100, turned into a grade by Bands
	ScaleOptions = "options" // one of Options
)

// Criterion is one of the weighted criteria of the triage of a product.
type Criterion struct {
	// Key identifies the criterion in the report of the agent and in the stored grades.
	Key  string `json:"key"`
	Name string `json:"name"`
	// Weight is the share of the criterion in the score, in percent; the weights of a product add up to 100.
	Weight int    `json:"weight"`
	Source string `json:"source"`
	// Guide tells the agent (CriterionAgent) what each grade means in this product.
	Guide string `json:"guide,omitempty"`
	// Inverse: the larger the grade of the agent, the less the criterion favors the card (effort).
	Inverse bool `json:"inverse,omitempty"`
	// Field is the reference name of the field of the card (CriterionField), as Custom.Alcance.
	Field string `json:"field,omitempty"`
	Scale string `json:"scale,omitempty"`
	// Bands are the four upper limits of the grades 1 to 4 of a ScalePercent (above the last: 5).
	Bands []int `json:"bands,omitempty"`
	// Options are the values of a ScaleOptions, in lowercase, with the grade of each (1 to 5).
	Options map[string]int `json:"options,omitempty"`
	// Default is the value of a card whose field is empty or unknown.
	Default string `json:"default,omitempty"`
}

// TriageConfig is the triage of the cards of a product, in its registration: what decides the
// priority (criteria, weights, fields) is here, never in the repository of the product; the
// guidance in words for the agent is the file TriageGuideFile of the repository.
type TriageConfig struct {
	Enabled bool `json:"enabled"`
	// Filter is the address of the board of the product (the filter of the import of cards).
	Filter   string      `json:"filter"`
	Criteria []Criterion `json:"criteria"`
	// DailyLimit is the most triages of the product an agent runs in 24 hours; the other cards wait.
	DailyLimit int `json:"daily_limit"`
	// Write turns on the write back to the board (decision 37): the comment and the tag of each
	// decision and the order of the backlog by the score. Off, the triage only reads (shadow mode).
	Write bool `json:"write,omitempty"`
	// OrderField is the reference name of the field of the order of the backlog; empty: the one
	// the process of the team of the board declares.
	OrderField string `json:"order_field,omitempty"`
	// Deep is the deep triage of the product (dossier.go, decision 114); nil or off: the triage of
	// decision 36, unchanged.
	Deep *DeepTriage `json:"deep,omitempty"`
}

// Writing reports whether the decisions and the order of the cards of p go to the board.
func (p Product) Writing() bool { return p.Triaging() && p.Triage.Write }

// TriageGuideFile is the file of ConfigDir, in the repository of the product, that tells the
// triage in words what weighs in this product.
const TriageGuideFile = "triagem.md"

const (
	DefaultTriageDaily = 30
	maxCriteria        = 12
)

var (
	criterionKey  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	cardFieldName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*(\.[A-Za-z0-9_]+)+$`)
)

// DefaultBands are the limits of a ScalePercent without its own: twenty points a grade.
var DefaultBands = []int{20, 40, 60, 80}

// DefaultCriteria are the criteria a product starts with when its triage is turned on.
func DefaultCriteria() []Criterion {
	return []Criterion{
		{Key: "impact", Name: "Impacto", Weight: 40, Source: CriterionAgent, Guide: "Quanto o pedido muda o resultado de quem usa: 1 = cosmético ou conveniência; 3 = melhora um fluxo usado com frequência; 5 = destrava uma operação, evita perda financeira ou obrigação legal."},
		{Key: "reach", Name: "Alcance", Weight: 30, Source: CriterionField, Field: "Custom.Alcance", Scale: ScalePercent, Bands: append([]int{}, DefaultBands...), Default: "50"},
		{Key: "cluster", Name: "Cluster de cliente", Weight: 20, Source: CriterionField, Field: "Custom.Cluster_de_cliente", Scale: ScaleOptions, Options: map[string]int{"low": 1, "medium": 3, "high": 5}, Default: "high"},
		{Key: "effort", Name: "Esforço", Weight: 10, Source: CriterionAgent, Inverse: true, Guide: "Tamanho da mudança no código: 1 = localizada, um ponto do sistema; 3 = várias rotinas ou telas de um módulo; 5 = atravessa módulos ou produtos, muda dados ou integrações."},
	}
}

// validateTriage checks and normalizes the triage of a product.
func validateTriage(p *Product) error {
	t := p.Triage
	if t == nil {
		return nil
	}
	t.Filter, t.OrderField = strings.TrimSpace(t.Filter), strings.TrimSpace(t.OrderField)
	if t.OrderField != "" && (!cardFieldName.MatchString(t.OrderField) || len(t.OrderField) > 120) {
		return errors.New("triagem: o campo de ordem do backlog é um nome de referência, como Microsoft.VSTS.Common.BacklogPriority")
	}
	if !t.Enabled && t.Filter == "" && len(t.Criteria) == 0 {
		p.Triage = nil
		return nil
	}
	if t.Enabled {
		if p.ReferenceOnly {
			return errors.New("triagem: um produto só de referência não recebe demandas")
		}
		if p.Provider != "azure" {
			return errors.New("triagem: só existe para produtos do Azure DevOps")
		}
		if t.Filter == "" {
			return errors.New("triagem: informe o endereço do quadro do produto")
		}
	}
	if len(t.Filter) > 2000 || strings.ContainsAny(t.Filter, "\r\n") {
		return errors.New("triagem: o endereço do quadro é uma linha só, de até 2.000 caracteres")
	}
	if err := validateDeepTriage(t.Deep); err != nil {
		return err
	}
	if t.DailyLimit == 0 {
		t.DailyLimit = DefaultTriageDaily
	}
	if t.DailyLimit < 1 || t.DailyLimit > 500 {
		return errors.New("triagem: o limite diário vai de 1 a 500")
	}
	if len(t.Criteria) == 0 {
		t.Criteria = DefaultCriteria()
	}
	if len(t.Criteria) > maxCriteria {
		return fmt.Errorf("triagem: no máximo %d critérios", maxCriteria)
	}
	keys, fields, total, agent := map[string]bool{}, map[string]bool{}, 0, 0
	for i := range t.Criteria {
		c := &t.Criteria[i]
		c.Key, c.Name, c.Guide, c.Field, c.Default = strings.TrimSpace(c.Key), strings.TrimSpace(c.Name), strings.TrimSpace(c.Guide), strings.TrimSpace(c.Field), strings.TrimSpace(c.Default)
		if !criterionKey.MatchString(c.Key) || keys[c.Key] {
			return fmt.Errorf("triagem: identificador de critério inválido ou repetido: %q (minúsculas, números e _)", c.Key)
		}
		keys[c.Key] = true
		if c.Name == "" || len(c.Name) > 60 {
			return fmt.Errorf("triagem: o critério %s precisa de um nome de até 60 caracteres", c.Key)
		}
		if c.Weight < 1 || c.Weight > 100 {
			return fmt.Errorf("triagem: o peso de %s vai de 1 a 100", c.Name)
		}
		total += c.Weight
		if len(c.Guide) > 2000 {
			return fmt.Errorf("triagem: a orientação de %s aceita até 2.000 caracteres", c.Name)
		}
		switch c.Source {
		case CriterionAgent:
			agent++
			c.Field, c.Scale, c.Bands, c.Options, c.Default = "", "", nil, nil, ""
		case CriterionField:
			c.Inverse = false
			if !cardFieldName.MatchString(c.Field) || len(c.Field) > 120 {
				return fmt.Errorf("triagem: o critério %s precisa do nome de referência do campo do card, como Custom.Alcance", c.Name)
			}
			if fields[strings.ToLower(c.Field)] {
				return fmt.Errorf("triagem: o campo %s está em mais de um critério", c.Field)
			}
			fields[strings.ToLower(c.Field)] = true
			if err := validateScale(c); err != nil {
				return err
			}
		default:
			return fmt.Errorf("triagem: a nota de %s vem do agente (agent) ou de um campo do card (field)", c.Name)
		}
	}
	if total != 100 {
		return fmt.Errorf("triagem: os pesos somam %d; precisam somar 100", total)
	}
	return nil
}

// validateScale checks the scale of a criterion that comes from a field.
func validateScale(c *Criterion) error {
	switch c.Scale {
	case ScalePercent:
		c.Options = nil
		if len(c.Bands) == 0 {
			c.Bands = append([]int{}, DefaultBands...)
		}
		if len(c.Bands) != 4 {
			return fmt.Errorf("triagem: %s precisa de quatro limites de faixa (os das notas 1 a 4)", c.Name)
		}
		for i, b := range c.Bands {
			if b < 0 || b > 100 || (i > 0 && b <= c.Bands[i-1]) {
				return fmt.Errorf("triagem: os limites de faixa de %s vão de 0 a 100, em ordem crescente", c.Name)
			}
		}
		if c.Default == "" {
			c.Default = "50"
		}
	case ScaleOptions:
		c.Bands = nil
		if len(c.Options) == 0 || len(c.Options) > 20 {
			return fmt.Errorf("triagem: %s precisa de 1 a 20 opções com nota", c.Name)
		}
		options := map[string]int{}
		for value, grade := range c.Options {
			value = strings.ToLower(strings.TrimSpace(value))
			if value == "" || len(value) > 60 || grade < 1 || grade > 5 {
				return fmt.Errorf("triagem: cada opção de %s tem um valor e uma nota de 1 a 5", c.Name)
			}
			if _, repeated := options[value]; repeated {
				return fmt.Errorf("triagem: opção repetida em %s: %s", c.Name, value)
			}
			options[value] = grade
		}
		c.Options = options
		c.Default = strings.ToLower(c.Default)
	default:
		return fmt.Errorf("triagem: a escala de %s é percent (0 a 100) ou options (lista de valores)", c.Name)
	}
	if _, ok := c.fieldGrade(c.Default); !ok {
		return fmt.Errorf("triagem: o valor padrão de %s não é um valor da escala", c.Name)
	}
	return nil
}

// fieldValue is the grade a criterion of a field gives to a card: the value the card holds or,
// when it has no valid one, the default of the criterion (defaulted).
func (c Criterion) fieldValue(fields map[string]string) (value string, grade int, defaulted bool) {
	value = strings.TrimSpace(fields[c.Field])
	grade, ok := c.fieldGrade(value)
	if !ok {
		value, defaulted = c.Default, true
		grade, _ = c.fieldGrade(c.Default)
	}
	return value, grade, defaulted
}

// fieldGrade turns the value of the field of a card into the grade of the criterion.
func (c Criterion) fieldGrade(raw string) (int, bool) {
	raw = strings.TrimSpace(raw)
	switch c.Scale {
	case ScalePercent:
		v, err := strconv.ParseFloat(strings.Replace(strings.TrimSuffix(raw, "%"), ",", ".", 1), 64)
		if err != nil || math.IsNaN(v) || v < 0 || v > 100 {
			return 0, false
		}
		grade := 1
		for _, b := range c.Bands {
			if v > float64(b) {
				grade++
			}
		}
		return grade, true
	case ScaleOptions:
		grade, ok := c.Options[strings.ToLower(raw)]
		return grade, ok
	}
	return 0, false
}

// TriageFields are the reference names of the fields of the card the criteria of p read.
func TriageFields(p Product) []string {
	out := []string{}
	if p.Triage == nil {
		return out
	}
	for _, c := range p.Triage.Criteria {
		if c.Source == CriterionField {
			out = append(out, c.Field)
		}
	}
	return out
}

// Triaging reports whether the cards of the product are captured and triaged now.
func (p Product) Triaging() bool {
	return p.Triage != nil && p.Triage.Enabled && p.Enabled && !p.ReferenceOnly && p.Provider == "azure"
}

// Alternative answers of a triage.
const (
	AlternativeNo      = "no"
	AlternativePartial = "partial"
	AlternativeYes     = "yes"
)

// Alternative says whether the product already attends the request of the card some other way.
type Alternative struct {
	Exists string `json:"exists"` // AlternativeNo, AlternativePartial or AlternativeYes
	// What it is, Where it is (screen, routine, file) and How the requester uses it.
	What  string `json:"what"`
	Where string `json:"where"`
	How   string `json:"how"`
	// Gaps is what the request asks and the alternative does not deliver.
	Gaps string `json:"gaps"`
}

// AgentGrade is the grade the triage gives to one criterion, with its reason.
type AgentGrade struct {
	Criterion string `json:"criterion"`
	Grade     int    `json:"grade"`
	Reason    string `json:"reason"`
}

// Impacted is another product the request would also change, one of the sources of the product.
type Impacted struct {
	Product string `json:"product"` // slug
	Reason  string `json:"reason"`
}

// TriageReport is what the agent of a triage answers (runner.TriageSchema).
type TriageReport struct {
	Alternative Alternative  `json:"alternative"`
	Grades      []AgentGrade `json:"grades"`
	Impacted    []Impacted   `json:"impacted"`
	// Dossier is the research of a deep triage (dossier.go); nil in the triage of decision 36.
	Dossier *Dossier `json:"dossier,omitempty"`
}

// validateTriageReport checks the form of the report of an approved triage; that every criterion
// of the product was graded is checked with the registration (ScoreTriage).
func validateTriageReport(t *TriageReport) error {
	if problems := triageReportProblems(t); len(problems) > 0 {
		return errors.New(problems[0])
	}
	return nil
}

// triageReportProblems is every reason validateTriageReport refuses the report for.
func triageReportProblems(t *TriageReport) []string {
	if t == nil {
		return []string{"triagem sem o parecer estruturado (alternativa e notas)"}
	}
	out := []string{}
	a := t.Alternative
	if !Contains([]string{AlternativeNo, AlternativePartial, AlternativeYes}, a.Exists) {
		out = append(out, "triagem: alternative.exists é no, partial ou yes")
	} else if a.Exists != AlternativeNo && (strings.TrimSpace(a.What) == "" || strings.TrimSpace(a.Where) == "" || strings.TrimSpace(a.How) == "") {
		out = append(out, "triagem: uma alternativa existente precisa dizer o que é, onde fica e como usar")
	}
	if a.Exists == AlternativePartial && strings.TrimSpace(a.Gaps) == "" {
		out = append(out, "triagem: uma alternativa parcial precisa dizer o que ela não atende")
	}
	for _, g := range t.Grades {
		if strings.TrimSpace(g.Criterion) == "" || g.Grade < 1 || g.Grade > 5 || strings.TrimSpace(g.Reason) == "" {
			out = append(out, "triagem: cada nota tem o critério, um valor de 1 a 5 e o motivo")
			break
		}
	}
	for _, i := range t.Impacted {
		if strings.TrimSpace(i.Product) == "" || strings.TrimSpace(i.Reason) == "" {
			out = append(out, "triagem: cada produto impactado tem o identificador e o motivo")
			break
		}
	}
	return out
}

// Grade is the grade of one criterion of a triaged card, as it entered the score.
type Grade struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Weight int    `json:"weight"`
	Source string `json:"source"`
	// Grade is the grade from 1 to 5: the one of the agent, or the one the value of the field gives.
	Grade int `json:"grade"`
	// Inverse: the grade enters the score upside down (6 - Grade).
	Inverse bool `json:"inverse,omitempty"`
	// Reason of the agent, or of the human who changed the grade.
	Reason string `json:"reason,omitempty"`
	// Field and Value are the field of the card and what it held; Defaulted: the card had no valid
	// value and the default of the criterion was used.
	Field     string `json:"field,omitempty"`
	Value     string `json:"value,omitempty"`
	Defaulted bool   `json:"defaulted,omitempty"`
	// ChangedBy is the human who replaced the grade of the agent.
	ChangedBy string `json:"changed_by,omitempty"`
}

// Points is how much the grade adds to the score (0 to Weight).
func (g Grade) Points() float64 {
	grade := g.Grade
	if g.Inverse {
		grade = 6 - grade
	}
	return float64(g.Weight) * float64(grade-1) / 4
}

// Score is the weighted score of a set of grades, from 0 to 100, with one decimal.
func Score(grades []Grade) float64 {
	total := 0.0
	for _, g := range grades {
		total += g.Points()
	}
	return math.Round(total*10) / 10
}

// ScoreTriage grades a card by the criteria of the product: the ones of the agent from its
// report, the ones of fields from the values of the card (the default of the criterion when the
// card has none). A criterion of the agent without a grade is an error: the report is incomplete.
func ScoreTriage(criteria []Criterion, report *TriageReport, fields map[string]string) ([]Grade, float64, error) {
	byKey := map[string]AgentGrade{}
	if report != nil {
		for _, g := range report.Grades {
			byKey[strings.ToLower(strings.TrimSpace(g.Criterion))] = g
		}
	}
	grades := []Grade{}
	for _, c := range criteria {
		g := Grade{Key: c.Key, Name: c.Name, Weight: c.Weight, Source: c.Source, Inverse: c.Inverse}
		if c.Source == CriterionAgent {
			a, ok := byKey[c.Key]
			if !ok {
				return nil, 0, fmt.Errorf("triagem sem a nota do critério %s (%s)", c.Key, c.Name)
			}
			g.Grade, g.Reason = a.Grade, strings.TrimSpace(a.Reason)
		} else {
			g.Field = c.Field
			g.Value, g.Grade, g.Defaulted = c.fieldValue(fields)
		}
		grades = append(grades, g)
	}
	return grades, Score(grades), nil
}

// Rescore applies the criteria of the registration, as they are now, to a finished triage: the
// weights, the scales and the inversions of now, the grades the agent (or a human) gave and the
// values of the fields of the card, without running the agent again (decision 39). A criterion
// that left the registration leaves the score. A criterion of the agent the triage has no grade for
// (created, or whose key changed, after it) is never invented: Rescore returns the triage as it was
// and the names of those criteria, and the card needs another triage.
func Rescore(t TriageResult, criteria []Criterion, fields map[string]string) (TriageResult, []string) {
	before := map[string]Grade{}
	for _, g := range t.Grades {
		before[g.Key] = g
	}
	grades, missing := []Grade{}, []string{}
	for _, c := range criteria {
		g := Grade{Key: c.Key, Name: c.Name, Weight: c.Weight, Source: c.Source, Inverse: c.Inverse}
		if c.Source == CriterionAgent {
			old, ok := before[c.Key]
			if !ok || old.Source != CriterionAgent {
				missing = append(missing, c.Name)
				continue
			}
			g.Grade, g.Reason, g.ChangedBy = old.Grade, old.Reason, old.ChangedBy
		} else {
			g.Field = c.Field
			g.Value, g.Grade, g.Defaulted = c.fieldValue(fields)
		}
		grades = append(grades, g)
	}
	if len(missing) > 0 {
		return t, missing
	}
	t.Grades, t.Score = grades, Score(grades)
	return t, nil
}

// CriteriaChanges describes, for the events of the cards, what changed in the criteria of a
// triage that can change a score: criteria created or removed, weights, and the scale, the
// inversion or the source of a criterion. Names and guides change no score and are left out.
func CriteriaChanges(before, after []Criterion) []string {
	old := map[string]Criterion{}
	for _, c := range before {
		old[c.Key] = c
	}
	scale := func(c Criterion) Criterion {
		c.Name, c.Weight, c.Guide = "", 0, ""
		return c
	}
	out, kept := []string{}, map[string]bool{}
	for _, c := range after {
		o, ok := old[c.Key]
		if !ok {
			out = append(out, fmt.Sprintf("%s: critério novo, peso %d%%", c.Name, c.Weight))
			continue
		}
		kept[c.Key] = true
		if o.Weight != c.Weight {
			out = append(out, fmt.Sprintf("%s: peso de %d%% para %d%%", c.Name, o.Weight, c.Weight))
		}
		if !reflect.DeepEqual(scale(o), scale(c)) {
			out = append(out, c.Name+": régua alterada")
		}
	}
	for _, c := range before {
		if !kept[c.Key] {
			out = append(out, c.Name+": critério removido")
		}
	}
	return out
}

// Status of an Intake.
const (
	IntakeNew      = "new"      // captured, waiting for the triage
	IntakeRunning  = "running"  // an agent is triaging it
	IntakeTriaged  = "triaged"  // triaged, waiting for the decision of a human
	IntakeFailed   = "failed"   // the triage failed; a human asks for another or decides without it
	IntakeApproved = "approved" // became a demand
	IntakeRejected = "rejected"
	// IntakeConcluded: a person closed the deep triage without releasing the development (decision
	// 114). It made no demand; it may still be approved, or triaged again.
	IntakeConcluded = "concluded"
)

// IntakeCard is the card as captured: the request an approved Intake hands to its demand.
type IntakeCard struct {
	Provider string `json:"provider"`
	Base     string `json:"base"`
	Project  string `json:"project,omitempty"`
	ID       int    `json:"id"`
	Type     string `json:"type,omitempty"`
	State    string `json:"state,omitempty"`
	URL      string `json:"url,omitempty"`
	// Rev is the revision of the card when it was last read; zero: the provider gave none.
	Rev   int    `json:"rev,omitempty"`
	Title string `json:"title"`
	// Description and Acceptance are plain text (forge.plainText).
	Description string `json:"description,omitempty"`
	Acceptance  string `json:"acceptance,omitempty"`
	// Fields are the fields the criteria read, by reference name, as the card held them.
	Fields map[string]string `json:"fields,omitempty"`
	// Tags are the tags of the card as last read (decision 120): the listing filters by them. They
	// are not part of the request: a change of them is no change of the card for the triage. A card
	// read before the decision has none until it is read again.
	Tags []string `json:"tags,omitempty"`
	// Order is the value of the field of the order of the backlog as last read, when the write
	// back of the product is on (decision 37); nil: not read or empty.
	Order *float64 `json:"order,omitempty"`
}

// MaxCardText bounds each text of a captured card, in bytes, like the request of a demand.
const MaxCardText = 80000

// CutText shortens text to at most max bytes, on a character boundary, ending with mark.
func CutText(text string, max int, mark string) string {
	if len(text) <= max {
		return text
	}
	end := max - len(mark)
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + mark
}

// Key is the CardKey of the card.
func (c IntakeCard) Key() string { return CardKey(c.Provider, c.Base, c.ID) }

// Request is what the triage read of the card: a triage answers for this text.
func (c IntakeCard) Request() string {
	return c.Title + "\x00" + c.Description + "\x00" + c.Acceptance
}

// TriageResult is a finished triage of a card.
type TriageResult struct {
	RunID   string `json:"run_id"`
	AgentID string `json:"agent_id"`
	At      string `json:"at"`
	// Commit of the product the agent read.
	Commit      string      `json:"commit,omitempty"`
	Summary     string      `json:"summary"`
	Alternative Alternative `json:"alternative"`
	Grades      []Grade     `json:"grades"`
	Score       float64     `json:"score"`
	Impacted    []Impacted  `json:"impacted,omitempty"`
	Findings    []string    `json:"findings,omitempty"`
	// What the lists show of a deep triage (decision 114). The dossier itself stays only in the
	// report of the run RunID: the cards and the demands are read whole at every round of the queue
	// and of the panel. Gaps counts what the triage could not verify; Partial: its time ended and the
	// agent delivered what it had found.
	Deep           bool   `json:"deep,omitempty"`
	Classification string `json:"classification,omitempty"`
	Nature         string `json:"nature,omitempty"`
	Gaps           int    `json:"gaps,omitempty"`
	Partial        bool   `json:"partial,omitempty"`
}

// IntakeDecision is what a human decided about a card.
type IntakeDecision struct {
	Approved bool   `json:"approved"`
	By       string `json:"by"`
	At       string `json:"at"`
	Text     string `json:"text,omitempty"`
	// Concluded: neither approved nor rejected (IntakeConcluded).
	Concluded bool `json:"concluded,omitempty"`
}

// IntakeDeepen is what the next round of a deep triage starts from instead of starting over: the
// opinion of the run RunID and what a person asked to deepen (By, Text), the change of the text of
// the card after it (CardChanged), or both.
type IntakeDeepen struct {
	RunID       string `json:"run_id"`
	By          string `json:"by,omitempty"`
	At          string `json:"at"`
	Text        string `json:"text,omitempty"`
	CardChanged bool   `json:"card_changed,omitempty"`
}

// MaxRounds bounds Intake.Rounds, keeping the latest.
const MaxRounds = 50

// Intake is a card of the board of a product in triage: captured by the controller, triaged by
// an agent and decided by a human. Approved, it becomes the demand DemandID.
type Intake struct {
	ID          string     `json:"id"`
	ProductID   string     `json:"product_id"`
	ProductName string     `json:"product_name"`
	Card        IntakeCard `json:"card"`
	Status      string     `json:"status"`
	// Triage is the latest finished triage. Stale: the text of the card changed after it and
	// another triage is on its way.
	Triage *TriageResult `json:"triage,omitempty"`
	Stale  bool          `json:"stale,omitempty"`
	// Error is why the latest triage failed.
	Error    string          `json:"error,omitempty"`
	Decision *IntakeDecision `json:"decision,omitempty"`
	DemandID string          `json:"demand_id,omitempty"`
	// Write is what goes, or went, to the card of the board (decision 37); nil: nothing to write.
	Write *CardWrite `json:"write,omitempty"`
	// Ungraded are the criteria of the agent the latest triage has no grade for, created or renamed
	// in the registration after it: the card went back to the queue for another triage (decision 39).
	Ungraded []string `json:"ungraded,omitempty"`
	// Returned is the approval undone because its demand was cancelled: the card went back to the
	// decision of a human with the opinion it had (decision 39).
	Returned *IntakeReturn `json:"returned,omitempty"`
	// Deepen is what the next deep triage starts from (decision 114); nil: from scratch. It stays
	// while the round fails. Rounds are the requests of people to deepen, in order.
	Deepen *IntakeDeepen  `json:"deepen,omitempty"`
	Rounds []IntakeDeepen `json:"rounds,omitempty"`
	// Notice is the notice of the end of the latest triage still to send, grouped by product.
	Notice *IntakeNotice `json:"notice,omitempty"`
	// Imported is who brought the card to the triage by hand, whatever the filter of the product
	// selects (decision 116); nil: the capture of the board brought it. The capture keeps reading such
	// a card while it is open, since the filter may never list it.
	Imported *IntakeImport `json:"imported,omitempty"`
	// QueuedAt is when the card last entered the queue of the triage.
	QueuedAt  string `json:"queued_at"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// IntakeImport is the import of a card to the triage by a person.
type IntakeImport struct {
	By string `json:"by"`
	At string `json:"at"`
}

// IntakeReturn is an approval undone: the demand it made was cancelled and no other demand carries
// the card, so the card went back to the triage.
type IntakeReturn struct {
	DemandID    string `json:"demand_id"`
	CancelledBy string `json:"cancelled_by"`
	CancelledAt string `json:"cancelled_at"`
	// Approval is the decision undone.
	Approval *IntakeDecision `json:"approval,omitempty"`
}

// Kinds of the notice of a triage (NoticeKinds).
const (
	NoticeTriageReady  = "triage_ready"  // triaged, waiting for the decision of a human
	NoticeTriageFailed = "triage_failed" // the triage failed
)

// IntakeNotice is the notice of the end of a triage of a card, not sent yet: the notices of a
// product go grouped, one message for the cards of a round of triages.
type IntakeNotice struct {
	Kind string `json:"kind"` // NoticeTriageReady or NoticeTriageFailed
	At   string `json:"at"`
}

// TriageOrigin is, in a demand approved in the triage, what the triage of its card answered and
// what the human who approved it wrote (decision 38). The analysis receives it as context, so it
// does not start from scratch, and the products it pointed out go to the refinement of the card.
type TriageOrigin struct {
	IntakeID string `json:"intake_id"`
	// Result is the latest finished triage; nil: the card was approved without one. Stale: the
	// text of the card changed after it.
	Result     *TriageResult `json:"result,omitempty"`
	Stale      bool          `json:"stale,omitempty"`
	ApprovedBy string        `json:"approved_by,omitempty"`
	ApprovedAt string        `json:"approved_at,omitempty"`
	Text       string        `json:"text,omitempty"`
}

// TriageOriginOf is the TriageOrigin of an approved card.
func TriageOriginOf(in Intake) *TriageOrigin {
	o := &TriageOrigin{IntakeID: in.ID, Result: in.Triage, Stale: in.Stale && in.Triage != nil}
	if d := in.Decision; d != nil {
		o.ApprovedBy, o.ApprovedAt, o.Text = d.By, d.At, d.Text
	}
	return o
}

// Decided reports whether a human already approved, rejected or concluded the card.
func (i Intake) Decided() bool {
	return i.Status == IntakeApproved || i.Status == IntakeRejected || i.Status == IntakeConcluded
}

// IntakeBefore orders the cards for whoever decides: the ones waiting for a decision first, by
// score (the highest first); then the ones in triage, the queue, the failures and the decided.
func IntakeBefore(a, b Intake) bool {
	rank := map[string]int{IntakeTriaged: 0, IntakeRunning: 1, IntakeNew: 2, IntakeFailed: 3, IntakeApproved: 4, IntakeRejected: 4, IntakeConcluded: 4}
	if rank[a.Status] != rank[b.Status] {
		return rank[a.Status] < rank[b.Status]
	}
	switch a.Status {
	case IntakeTriaged:
		if as, bs := intakeScore(a), intakeScore(b); as != bs {
			return as > bs
		}
	case IntakeApproved, IntakeRejected, IntakeConcluded:
		if a.UpdatedAt != b.UpdatedAt {
			return a.UpdatedAt > b.UpdatedAt
		}
	}
	if a.QueuedAt != b.QueuedAt {
		return a.QueuedAt < b.QueuedAt
	}
	return a.ID < b.ID
}

func intakeScore(i Intake) float64 {
	if i.Triage == nil {
		return -1
	}
	return i.Triage.Score
}

// SortIntakes orders a list by IntakeBefore.
func SortIntakes(list []Intake) {
	sort.SliceStable(list, func(i, j int) bool { return IntakeBefore(list[i], list[j]) })
}

// Refield recomputes the grades that come from fields of the card, after the card or the
// registration changed them, and the score. The grades of the agent stay; a criterion that left
// the registration keeps the grade it had.
func (t *TriageResult) Refield(criteria []Criterion, fields map[string]string) {
	byKey := map[string]Criterion{}
	for _, c := range criteria {
		byKey[c.Key] = c
	}
	grades := append([]Grade{}, t.Grades...)
	for i, g := range grades {
		c, ok := byKey[g.Key]
		if !ok || g.Source != CriterionField || c.Source != CriterionField {
			continue
		}
		g.Field = c.Field
		g.Value, g.Grade, g.Defaulted = c.fieldValue(fields)
		grades[i] = g
	}
	t.Grades, t.Score = grades, Score(grades)
}

// MaxDecisionText bounds the text of a decision of a triage, in characters.
const MaxDecisionText = 4000

// ChangeGrades replaces grades of the agent by the ones a human gives (key to grade, 1 to 5) and
// recomputes the score. Grades that come from fields of the card change in the card.
func (t *TriageResult) ChangeGrades(changes map[string]int, reason, by string) error {
	if t == nil {
		return errors.New("o card ainda não foi triado")
	}
	if len(changes) == 0 {
		return errors.New("informe ao menos uma nota")
	}
	grades := append([]Grade{}, t.Grades...)
	for key, grade := range changes {
		found := false
		for i := range grades {
			if grades[i].Key != key {
				continue
			}
			found = true
			if grades[i].Source != CriterionAgent {
				return fmt.Errorf("a nota de %s vem do campo %s do card: altere o card", grades[i].Name, grades[i].Field)
			}
			if grade < 1 || grade > 5 {
				return fmt.Errorf("a nota de %s vai de 1 a 5", grades[i].Name)
			}
			grades[i].Grade, grades[i].Reason, grades[i].ChangedBy = grade, reason, by
		}
		if !found {
			return fmt.Errorf("critério desconhecido: %s", key)
		}
	}
	t.Grades, t.Score = grades, Score(grades)
	return nil
}

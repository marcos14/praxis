package core

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
	"time"
	"unicode/utf8"
)

// Deep triage of the cards of a product (decision 114): instead of the quick reading of decision
// 36, one agent does the whole research the team did by hand, in the machine of the analysis (the
// screens of the product, its test environment, the skills of its repository, the internet), and
// delivers a dossier a person only reads and decides. It is on by product (TriageConfig.Deep);
// the products without it keep the triage they had.

// TriageDeep is the Run.TriageMode of a deep triage.
const TriageDeep = "deep"

// Limits and defaults of DeepTriage. The ceiling of time is a guard against a run that hangs, not a
// goal: the agent is told to research without hurry (decision 115), so the default is long.
const (
	DefaultDeepMinutes  = 360
	MinDeepMinutes      = 15
	MaxDeepMinutes      = 720
	DefaultDeepParallel = 2
	MaxDeepParallel     = 8
)

// DeepTriage is the deep triage of a product, in its registration.
type DeepTriage struct {
	Enabled bool `json:"enabled"`
	// WebSearch gives the triage the internet; nil: on, as the owner asked. It does not depend on the
	// privacy section, which is of the stages.
	WebSearch *bool `json:"web_search,omitempty"`
	// TimeoutMinutes is the time of the agent of one round. The corrections of the report and the
	// partial delivery come on top of it (runner/repair.go).
	TimeoutMinutes int `json:"timeout_minutes"`
	// MaxParallel is how many deep triages of the product run at once.
	MaxParallel int `json:"max_parallel"`
}

// Web reports whether the deep triage has the internet.
func (d *DeepTriage) Web() bool { return d != nil && (d.WebSearch == nil || *d.WebSearch) }

// DeepTriaging reports whether the cards of p get the deep triage.
func (p Product) DeepTriaging() bool {
	return p.Triaging() && p.Triage.Deep != nil && p.Triage.Deep.Enabled
}

// KeepDeepTriage keeps the deep triage of old in p when a registration is saved by who does not
// know the section: absent means unchanged, like the privacy section.
func KeepDeepTriage(p *Product, old Product) {
	if p.Triage != nil && p.Triage.Deep == nil && old.Triage != nil {
		p.Triage.Deep = old.Triage.Deep
	}
}

func validateDeepTriage(d *DeepTriage) error {
	if d == nil {
		return nil
	}
	if d.WebSearch == nil {
		on := true
		d.WebSearch = &on
	}
	if d.TimeoutMinutes == 0 {
		d.TimeoutMinutes = DefaultDeepMinutes
	}
	if d.TimeoutMinutes < MinDeepMinutes || d.TimeoutMinutes > MaxDeepMinutes {
		return fmt.Errorf("triagem funda: o teto de tempo vai de %d a %d minutos", MinDeepMinutes, MaxDeepMinutes)
	}
	if d.MaxParallel == 0 {
		d.MaxParallel = DefaultDeepParallel
	}
	if d.MaxParallel < 1 || d.MaxParallel > MaxDeepParallel {
		return fmt.Errorf("triagem funda: de 1 a %d triagens ao mesmo tempo", MaxDeepParallel)
	}
	return nil
}

// Topics of the answers of a dossier: the nine things the triage has to answer, in order.
var DossierTopics = []string{"request", "history", "current", "impact", "journey", "product", "dependencies", "benchmark", "client"}

// DossierTopicNames are the topics in words, for people and for the refusals.
var DossierTopicNames = map[string]string{
	"request": "o pedido", "history": "a história do pedido", "current": "como é hoje", "impact": "o impacto",
	"journey": "a jornada do cliente", "product": "onde aplicar", "dependencies": "as dependências",
	"benchmark": "o benchmark", "client": "o que só o cliente sabe",
}

// Kinds of the source of an answer.
const (
	SourceCard   = "card"
	SourceTicket = "ticket"
	SourceCode   = "code"
	SourceDoc    = "doc"
	SourceScreen = "screen" // File is a capture in the output of the run
	SourceUsage  = "usage"
	SourceLegal  = "legal" // an official source of a rule, with its address and dates
	SourceWeb    = "web"
	SourceOther  = "other"
)

var DossierSourceKinds = []string{SourceCard, SourceTicket, SourceCode, SourceDoc, SourceScreen, SourceUsage, SourceLegal, SourceWeb, SourceOther}

// Suggested classification and nature of a request.
const (
	ClassCancel   = "cancel"
	ClassQuote    = "quote"
	ClassBacklog  = "backlog"
	NatureLegal   = "legal"
	NatureImprove = "improvement"
)

// DossierSource is where an answer came from.
type DossierSource struct {
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
	URL  string `json:"url"`
	// EffectiveDate is when a rule takes effect; ConsultedAt, the day the page was read (AAAA-MM-DD).
	EffectiveDate string `json:"effective_date"`
	ConsultedAt   string `json:"consulted_at"`
	File          string `json:"file"`
	// RunID is the earlier round a capture of a deepened triage belongs to; only the controller
	// writes it. Empty: the capture is of the run of the dossier.
	RunID string `json:"run_id,omitempty"`
}

// DossierAnswer answers one topic. Gap says what could not be verified and why.
type DossierAnswer struct {
	Topic   string          `json:"topic"`
	Text    string          `json:"text"`
	Gap     string          `json:"gap"`
	Sources []DossierSource `json:"sources"`
}

type DossierImpact struct {
	Clients string `json:"clients"`
	Share   string `json:"share"`
	Period  string `json:"period"`
}

type DiscardedOption struct {
	Option string `json:"option"`
	Reason string `json:"reason"`
}

type DossierProposal struct {
	Text      string            `json:"text"`
	Discarded []DiscardedOption `json:"discarded"`
}

type DossierClass struct {
	Action string `json:"action"`
	Reason string `json:"reason"`
}

type DossierNature struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
}

type DossierEffort struct {
	Text       string   `json:"text"`
	References []string `json:"references"`
}

// ClientQuestion is a question only the client answers: ready to ask, with what is already known
// and what changes in the solution with the answer.
type ClientQuestion struct {
	Question string `json:"question"`
	Known    string `json:"known"`
	Changes  string `json:"changes"`
}

type DossierGap struct {
	What string `json:"what"`
	Why  string `json:"why"`
}

// DossierDatabase is a database the card names, outside the catalog, that answered the triage: its
// public name, the query that identified it and what it returned, and the steps of the card that
// show the problem in it (privacy section, decisions 109 and 110).
type DossierDatabase struct {
	Name   string `json:"name"`
	Check  string `json:"check"`
	Result string `json:"result"`
	Steps  string `json:"steps"`
}

// Dossier is the research of a deep triage. It may name clients: it stays in the report of the
// run and is never copied to an event, a notice, a list or a card.
type Dossier struct {
	Answers            []DossierAnswer  `json:"answers"`
	Impact             DossierImpact    `json:"impact"`
	Proposal           DossierProposal  `json:"proposal"`
	UserStory          UserStory        `json:"user_story"`
	Requirements       []string         `json:"requirements"`
	AcceptanceCriteria []string         `json:"acceptance_criteria"`
	Routines           []string         `json:"routines"`
	Risks              []string         `json:"risks"`
	Classification     DossierClass     `json:"classification"`
	Nature             DossierNature    `json:"nature"`
	Effort             DossierEffort    `json:"effort"`
	Questions          []ClientQuestion `json:"questions"`
	Gaps               []DossierGap     `json:"gaps"`
	// Databases are the ones outside the catalog the triage consulted, only to read.
	Databases []DossierDatabase `json:"databases,omitempty"`
}

// RunUsage is what the harness informed at the end of one opening of the agent. Phase is
// "execution", "repair" or "partial". The cost is the estimate of the harness at the prices of the
// API, also for a subscription account; nil: it informed none. It is kept as informed: in an
// opening that reopens the conversation it usually includes the openings before (UsageTotal).
type RunUsage struct {
	Phase   string   `json:"phase"`
	Turns   int      `json:"turns,omitempty"`
	CostUSD *float64 `json:"cost_usd,omitempty"`
}

// UsageTotal gives the turns and the estimated cost of a run from its openings; cost is nil when
// none of them informed it, which is not zero. The turns of the openings add up. The cost does
// not: the openings of a run are of one conversation, and the harness that reopens it informs
// the cost of the conversation so far (a correction of 2 turns informs more than the 41 turns
// before it). So an opening that informs at least what is known until then replaces it; one that
// informs less started the count again (the conversation went to another machine without its
// count), and is added.
func UsageTotal(list []RunUsage) (turns int, cost *float64) {
	for _, u := range list {
		turns += u.Turns
		switch {
		case u.CostUSD == nil:
		case cost == nil:
			first := *u.CostUSD
			cost = &first
		case *u.CostUSD >= *cost:
			*cost = *u.CostUSD
		default:
			*cost += *u.CostUSD
		}
	}
	return turns, cost
}

const (
	maxDossierText = 12000 // characters of a text
	maxDossierLine = 2000  // characters of a reference, a requirement, an address
	maxDossierList = 80    // items of a list
	// clockSlack forgives the clock of the machine of the triage, which may differ from ours.
	clockSlack = 48 * time.Hour
)

// GapCount is how many things the dossier says it could not verify.
func (d *Dossier) GapCount() int {
	if d == nil {
		return 0
	}
	n := len(d.Gaps)
	for _, a := range d.Answers {
		if strings.TrimSpace(a.Gap) != "" {
			n++
		}
	}
	return n
}

// ValidateDeepReport checks what makes the report of a deep triage readable at all; the rest,
// which the agent corrects together, is TriageProblems and ValidateDossier.
func ValidateDeepReport(r Report) error {
	if !Contains([]string{"passed", "blocked"}, r.Verdict) || strings.TrimSpace(r.Summary) == "" {
		return errors.New("parecer da triagem sem veredito (passed ou blocked) ou sem resumo")
	}
	if r.Verdict == "passed" && r.Triage == nil {
		return errors.New("triagem sem o parecer estruturado (triage)")
	}
	return nil
}

// TriageProblems are the refusals of the part of the report every triage has: the alternative,
// the impacted products and the grade of each criterion of the agent.
func TriageProblems(criteria []Criterion, t *TriageReport) []string {
	out := triageReportProblems(t)
	if t == nil {
		return out
	}
	for _, c := range criteria {
		if c.Source != CriterionAgent {
			continue
		}
		found := false
		for _, g := range t.Grades {
			found = found || strings.ToLower(strings.TrimSpace(g.Criterion)) == c.Key
		}
		if !found {
			out = append(out, fmt.Sprintf("triage.grades: falta a nota do critério %s (%s)", c.Key, c.Name))
		}
	}
	return out
}

// ValidateDossier returns every reason the form of a dossier is not accepted, so the agent corrects
// all of them at once. It checks the form, never the truth. A declared gap is a valid answer: a
// source that is down does not stop a triage. No refusal quotes a text of the dossier. Whether
// the captures exist is checked by who has the output of the run (Screens).
func ValidateDossier(d *Dossier, now time.Time) []string {
	if d == nil {
		return []string{"triage.dossier não veio: entregue o dossiê completo"}
	}
	out := []string{}
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	empty := func(s string) bool { return strings.TrimSpace(s) == "" }
	text := func(where, s string, limit int) {
		if utf8.RuneCountInString(s) > limit {
			add("%s passa de %d caracteres", where, limit)
		}
	}
	size := func(where string, n int) {
		if n > maxDossierList {
			add("%s tem mais de %d itens", where, maxDossierList)
		}
	}
	list := func(where string, items []string) {
		size(where, len(items))
		for i, s := range items {
			if empty(s) {
				add("%s[%d] está vazio", where, i)
			}
			text(fmt.Sprintf("%s[%d]", where, i), s, maxDossierLine)
		}
	}
	answers := map[string]*DossierAnswer{}
	for i := range d.Answers {
		a := &d.Answers[i]
		if !Contains(DossierTopics, a.Topic) {
			add("answers[%d]: tópico desconhecido", i)
			continue
		}
		where := fmt.Sprintf("answers %s (%s)", a.Topic, DossierTopicNames[a.Topic])
		if answers[a.Topic] != nil {
			add("%s aparece mais de uma vez", where)
			continue
		}
		answers[a.Topic] = a
		if empty(a.Text) {
			add("%s está sem texto", where)
		}
		text(where, a.Text, maxDossierText)
		text(where+" gap", a.Gap, maxDossierText)
		size(where+" sources", len(a.Sources))
		if len(a.Sources) == 0 && empty(a.Gap) && a.Topic != "client" {
			add("%s está sem fonte: cite de onde a resposta veio ou diga em gap o que não foi possível verificar e por quê", where)
		}
		for j, s := range a.Sources {
			at := fmt.Sprintf("%s, fonte %d", where, j+1)
			if !Contains(DossierSourceKinds, s.Kind) {
				add("%s: tipo de fonte desconhecido", at)
				continue
			}
			if empty(s.Ref) {
				add("%s: falta a referência (ref)", at)
			}
			text(at+" ref", s.Ref, maxDossierLine)
			text(at+" url", s.URL, maxDossierLine)
			if s.Kind == SourceLegal || s.Kind == SourceWeb {
				if !secureURL(s.URL) {
					add("%s: precisa do endereço https da página", at)
				}
				if empty(s.ConsultedAt) {
					add("%s: falta a data da consulta (consulted_at)", at)
				}
			}
			if s.Kind == SourceLegal && empty(s.EffectiveDate) && empty(a.Gap) {
				add("%s: falta a data de vigência (effective_date); se a fonte não a informa, diga isso em gap", at)
			}
			if s.Kind == SourceScreen && !imageName(s.File) {
				add("%s: cite em file a captura de tela (png, jpg ou webp) gravada na pasta de saída", at)
			}
			if !empty(s.ConsultedAt) {
				if t, err := time.Parse("2006-01-02", strings.TrimSpace(s.ConsultedAt)); err != nil {
					add("%s: consulted_at precisa ser uma data AAAA-MM-DD", at)
				} else if t.After(now.Add(clockSlack)) {
					add("%s: consulted_at está no futuro", at)
				}
			}
			if !empty(s.EffectiveDate) {
				if _, err := time.Parse("2006-01-02", strings.TrimSpace(s.EffectiveDate)); err != nil {
					add("%s: effective_date precisa ser uma data AAAA-MM-DD", at)
				}
			}
		}
	}
	for _, topic := range DossierTopics {
		if answers[topic] == nil {
			add("falta a resposta de %s (%s)", topic, DossierTopicNames[topic])
		}
	}
	count := func(topic, kind string) int {
		n := 0
		if a := answers[topic]; a != nil {
			for _, s := range a.Sources {
				if s.Kind == kind {
					n++
				}
			}
		}
		return n
	}
	noGap := func(topic string) bool { return answers[topic] != nil && empty(answers[topic].Gap) }
	if noGap("current") && count("current", SourceScreen) == 0 {
		add("answers current: falta ao menos uma captura de tela (fonte screen); se a tela não pôde ser aberta, diga em gap por quê")
	}
	if noGap("benchmark") && count("benchmark", SourceWeb) < 2 {
		add("answers benchmark: cite ao menos dois sistemas com o endereço da documentação pública, ou diga em gap que não achou nada confiável")
	}
	if empty(d.Impact.Period) && (answers["impact"] == nil || empty(answers["impact"].Gap)) {
		add("impact.period está vazio: diga o período medido, ou em answers impact (gap) por que não foi possível medir")
	}
	text("impact.clients", d.Impact.Clients, maxDossierLine)
	text("impact.share", d.Impact.Share, maxDossierLine)
	text("impact.period", d.Impact.Period, maxDossierLine)
	if !Contains([]string{ClassCancel, ClassQuote, ClassBacklog}, d.Classification.Action) || empty(d.Classification.Reason) {
		add("classification precisa de action (cancel, quote ou backlog) e do motivo")
	}
	if !Contains([]string{NatureLegal, NatureImprove}, d.Nature.Kind) || empty(d.Nature.Reason) {
		add("nature precisa de kind (legal ou improvement) e do motivo")
	}
	if d.Nature.Kind == NatureLegal && noGap("dependencies") && count("dependencies", SourceLegal) == 0 {
		add("answers dependencies: um atendimento legal cita a norma em fonte oficial (fonte legal), ou diz em gap por que não foi possível")
	}
	text("classification.reason", d.Classification.Reason, maxDossierText)
	text("nature.reason", d.Nature.Reason, maxDossierText)
	text("proposal.text", d.Proposal.Text, maxDossierText)
	size("proposal.discarded", len(d.Proposal.Discarded))
	for i, o := range d.Proposal.Discarded {
		if empty(o.Option) || empty(o.Reason) {
			add("proposal.discarded[%d] precisa da alternativa e do motivo de descartar", i)
		}
		text(fmt.Sprintf("proposal.discarded[%d]", i), o.Option+o.Reason, maxDossierText)
	}
	// A request to cancel has nothing to build: the proposal and what follows from it may be empty.
	if d.Classification.Action != ClassCancel {
		if empty(d.Proposal.Text) {
			add("proposal.text está vazio")
		}
		if len(d.Proposal.Discarded) == 0 {
			add("proposal.discarded está vazio: diga ao menos uma alternativa descartada e o motivo")
		}
		if !d.UserStory.Complete() {
			add("user_story precisa de quem, o quê e para quê")
		}
		if len(d.Requirements) == 0 {
			add("requirements está vazio")
		}
		if len(d.AcceptanceCriteria) == 0 {
			add("acceptance_criteria está vazio")
		}
		if len(d.Routines) == 0 {
			add("routines está vazio: diga as rotinas afetadas")
		}
		if len(d.Risks) == 0 {
			add("risks está vazio: diga os riscos e o que pode mudar para outros clientes")
		}
	}
	text("user_story", d.UserStory.Who+d.UserStory.What+d.UserStory.Why, maxDossierText)
	list("requirements", d.Requirements)
	list("acceptance_criteria", d.AcceptanceCriteria)
	list("routines", d.Routines)
	list("risks", d.Risks)
	list("effort.references", d.Effort.References)
	if empty(d.Effort.Text) {
		add("effort.text está vazio: dê a referência de esforço por pedidos parecidos, ou diga que não achou nenhum")
	}
	text("effort.text", d.Effort.Text, maxDossierText)
	size("questions", len(d.Questions))
	for i, q := range d.Questions {
		if empty(q.Question) || empty(q.Known) || empty(q.Changes) {
			add("questions[%d] precisa da pergunta pronta, do que já foi apurado e do que muda conforme a resposta", i)
		}
		text(fmt.Sprintf("questions[%d]", i), q.Question+q.Known+q.Changes, maxDossierText)
	}
	size("gaps", len(d.Gaps))
	for i, g := range d.Gaps {
		if empty(g.What) || empty(g.Why) {
			add("gaps[%d] precisa do que não foi verificado e do porquê", i)
		}
		text(fmt.Sprintf("gaps[%d]", i), g.What+g.Why, maxDossierText)
	}
	size("databases", len(d.Databases))
	for i, b := range d.Databases {
		if name := strings.TrimSpace(b.Name); name == "" || OutsideDatabaseName(name) != name {
			add("databases[%d].name precisa ser só o nome público da base, sem endereço, caminho, usuário nem senha", i)
		}
		if empty(b.Check) || empty(b.Result) {
			add("databases[%d] precisa da consulta que identificou a base (check) e do que ela devolveu (result); se a base não respondeu, tire-a da lista e declare a lacuna", i)
		}
		if empty(b.Steps) {
			add("databases[%d].steps está vazio: diga os passos do card que mostram o problema nessa base, ou que ele não apareceu nela", i)
		}
		text(fmt.Sprintf("databases[%d]", i), b.Check+b.Result+b.Steps, maxDossierText)
	}
	return out
}

func secureURL(s string) bool {
	u, err := url.Parse(strings.TrimSpace(s))
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && !strings.ContainsAny(s, " \r\n\t")
}

func imageName(s string) bool {
	return Contains([]string{".png", ".jpg", ".jpeg", ".webp"}, strings.ToLower(path.Ext(strings.TrimSpace(s))))
}

// EvidenceName is the name of a file of the output of a run as an agent cites it (relative, or
// under /out or C:\w\out), relative and with slashes; empty when it leaves the folder.
func EvidenceName(name string) string {
	name = strings.ReplaceAll(strings.TrimSpace(name), `\`, "/")
	if low := strings.ToLower(name); strings.HasPrefix(low, "/out/") {
		name = name[len("/out/"):]
	} else if strings.HasPrefix(low, "c:/w/out/") {
		name = name[len("c:/w/out/"):]
	}
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, ":") {
		return ""
	}
	name = path.Clean(name)
	if name == "." || name == ".." || strings.HasPrefix(name, "../") {
		return ""
	}
	return name
}

// Screens calls each with every source of the dossier that is a capture, to be checked or changed.
func (d *Dossier) Screens(each func(topic string, s *DossierSource)) {
	if d == nil {
		return
	}
	for i := range d.Answers {
		for j := range d.Answers[i].Sources {
			if s := &d.Answers[i].Sources[j]; s.Kind == SourceScreen {
				each(d.Answers[i].Topic, s)
			}
		}
	}
}

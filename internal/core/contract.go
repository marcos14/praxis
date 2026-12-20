package core

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// The contract of the analysis (decision 99, phase 4c). The analysis asks every question that would
// change the delivery at once, each with the answer it recommends and what it assumes if nobody
// changes it; the proposal, the business rule, the problems older than the demand that keep a
// criterion from being proved and the criteria the platform cannot verify become questions of the
// same stop. A person answers all of them in one go (or keeps the recommended ones), and the answers
// are the contract the later stages follow: after the analysis nobody asks a person again, except
// for scope, access and cost. A person is never dispensed with: without an answer the demand waits.

// ContractOn says whether the analysis delivers a contract.
func (s Settings) ContractOn() bool { return s.AnalysisContract != "off" }

// ContractApplies says whether a demand works under the contract: not a test nor a manual demand.
func ContractApplies(d Demand) bool { return d.Kind != Test && !Manual(d) }

// Kinds of a question of the contract.
const (
	QuestionAsked        = "question"     // a doubt of the analysis
	QuestionProposal     = "proposal"     // the proposal of an improvement
	QuestionRule         = "rule"         // the change of a business rule a fix makes
	QuestionPreexisting  = "preexisting"  // a problem older than the demand that keeps a criterion from being proved
	QuestionUnverifiable = "unverifiable" // a criterion the platform cannot verify
)

// QuestionKindNames are the kinds in the screens.
var QuestionKindNames = map[string]string{QuestionAsked: "Dúvida da análise", QuestionProposal: "Proposta", QuestionRule: "Regra de negócio", QuestionPreexisting: "Problema anterior à demanda", QuestionUnverifiable: "Critério que a plataforma não verifica"}

// States of a contract.
const (
	ContractPending   = "pending"   // waits for a person
	ContractAnswered  = "answered"  // answered, or nothing to ask
	ContractReturned  = "returned"  // the proposal went back to the analysis
	ContractConverted = "converted" // the fix became an improvement
)

// Options of the questions the controller writes.
const (
	OptApprove = "approve"
	OptReturn  = "return"
	OptAccept  = "accept"
	OptConvert = "convert"
	OptIgnore  = PreexistingIgnore
	OptResolve = PreexistingResolve
	OptInsist  = UnverifiableInsist
)

// QuestionRefusalHead starts the refusal of the questions; ContractActor is who decides by the contract
// without a person.
const (
	QuestionRefusalHead = "perguntas da análise (CONTRATO DA DEMANDA)"
	ContractActor       = "Praxis (contrato da análise)"
)

// Bounds of the questions of an analysis.
const (
	MaxQuestions      = 8
	MaxQuestionOpts   = 5
	MaxQuestionText   = 1500
	MaxContractAnswer = 4000
	MaxPremises       = 10
)

// QuestionOption is a possible answer and what it changes in the delivery.
type QuestionOption struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Effect string `json:"effect"`
	// NeedsText says the person writes why or how with this option.
	NeedsText bool `json:"needs_text,omitempty"`
}

// ReportQuestion is a question as the analysis writes it.
type ReportQuestion struct {
	Question    string           `json:"question"`
	Options     []QuestionOption `json:"options"`
	Recommended string           `json:"recommended"`
	// Assumes is what the analysis assumes when the person keeps the recommended answer.
	Assumes string `json:"assumes"`
	// Searched is where the analysis looked for the answer before asking (the request, the criteria,
	// the guidance of the repository, the code).
	Searched string `json:"searched"`
}

// ReportPremise is what development assumed for a doubt that only appeared after the analysis.
type ReportPremise struct {
	Premise string `json:"premise"`
	Why     string `json:"why"`
	// Scope says the premise changes what the demand delivers: it stops for a person.
	Scope bool `json:"scope"`
}

// ContractQuestion is a question of the contract with its answer.
type ContractQuestion struct {
	ID          string           `json:"id"`
	Kind        string           `json:"kind"`
	Question    string           `json:"question"`
	Options     []QuestionOption `json:"options"`
	Recommended string           `json:"recommended"`
	Assumes     string           `json:"assumes,omitempty"`
	Searched    string           `json:"searched,omitempty"`
	// Item is the index of the item of the problem or of the criterion the question decides.
	Item int `json:"item,omitempty"`
	// Marked is why the controller would have refused the question, when the corrections of the report
	// ran out: it goes to the person as it came.
	Marked string `json:"marked,omitempty"`
	Answer string `json:"answer,omitempty"`
	Text   string `json:"text,omitempty"`
	// Kept says the person kept the recommended answer.
	Kept bool   `json:"kept,omitempty"`
	By   string `json:"by,omitempty"`
	At   string `json:"at,omitempty"`
}

// Contract is what the analysis asked and a person answered.
type Contract struct {
	State      string             `json:"state"`
	RunID      string             `json:"run_id,omitempty"`
	AgentID    string             `json:"agent_id,omitempty"`
	CreatedAt  string             `json:"created_at"`
	Questions  []ContractQuestion `json:"questions"`
	AnsweredBy string             `json:"answered_by,omitempty"`
	AnsweredAt string             `json:"answered_at,omitempty"`
	// Waiting is what the demand also waits for outside the contract (the linked demand).
	Waiting string `json:"waiting,omitempty"`
}

// Premise is what a stage after the analysis assumed, recorded in the demand.
type Premise struct {
	ID        string `json:"id"`
	Premise   string `json:"premise"`
	Why       string `json:"why"`
	Scope     bool   `json:"scope,omitempty"`
	Stage     Stage  `json:"stage"`
	Iteration int    `json:"iteration"`
	RunID     string `json:"run_id"`
	At        string `json:"at"`
}

// ContractAnswer is the answer of a person to one question.
type ContractAnswer struct {
	ID     string `json:"id"`
	Option string `json:"option"`
	Text   string `json:"text,omitempty"`
}

// ContractWaiting says that d waits for the answers of its contract.
func ContractWaiting(d Demand) bool {
	return d.Contract != nil && d.Contract.State == ContractPending && d.Status == AwaitingApproval
}

// Unanswered are the questions of c without an answer.
func (c Contract) Unanswered() []ContractQuestion {
	out := []ContractQuestion{}
	for _, q := range c.Questions {
		if q.Answer == "" {
			out = append(out, q)
		}
	}
	return out
}

// Option is the option id of q, if any.
func (q ContractQuestion) Option(id string) (QuestionOption, bool) {
	for _, o := range q.Options {
		if o.ID == id {
			return o, true
		}
	}
	return QuestionOption{}, false
}

// QuestionRefusals are the reasons the controller asks the analysis to correct its questions, one
// per question that has one, with the number of the question. The request, the criteria and the
// guidance of the repository of d are where an answer may already be.
func QuestionRefusals(d Demand, qs []ReportQuestion) map[int]string {
	out := map[int]string{}
	if len(qs) > MaxQuestions {
		out[MaxQuestions] = fmt.Sprintf("a análise fez %d perguntas; o máximo é %d: junte as que tratam da mesma coisa e assuma como premissa o que não muda a entrega", len(qs), MaxQuestions)
	}
	known := plainWords(d.Title + " " + d.Description + " " + d.Acceptance + " " + d.Product.Instructions)
	for i, q := range qs {
		why := []string{}
		if strings.TrimSpace(q.Question) == "" {
			why = append(why, "sem o texto da pergunta")
		}
		if len(q.Options) < 2 {
			why = append(why, "precisa de pelo menos duas opções de resposta")
		}
		if len(q.Options) > MaxQuestionOpts {
			why = append(why, fmt.Sprintf("tem %d opções; o máximo é %d", len(q.Options), MaxQuestionOpts))
		}
		ids, recommended := map[string]bool{}, false
		for _, o := range q.Options {
			id := strings.TrimSpace(o.ID)
			if id == "" || ids[id] {
				why = append(why, "cada opção precisa de um id próprio")
				break
			}
			ids[id] = true
			if strings.TrimSpace(o.Effect) == "" {
				why = append(why, "a opção “"+id+"” não diz o que muda na entrega (effect): pergunta que não muda a entrega é premissa, não pergunta")
				break
			}
			recommended = recommended || id == strings.TrimSpace(q.Recommended)
		}
		if !recommended {
			why = append(why, "sem resposta recomendada entre as opções (recommended)")
		}
		if strings.TrimSpace(q.Assumes) == "" {
			why = append(why, "sem o que a análise assume se a pessoa mantiver a recomendada (assumes)")
		}
		if strings.TrimSpace(q.Searched) == "" {
			why = append(why, "sem dizer onde a análise procurou a resposta antes de perguntar (searched)")
		}
		if recommended {
			for _, o := range q.Options {
				if o.ID == strings.TrimSpace(q.Recommended) && answeredIn(known, o.Text) {
					why = append(why, "a resposta recomendada (“"+lineOf(o.Text, 80)+"”) já está no pedido, nos critérios ou nas instruções do repositório: assuma-a, sem perguntar")
				}
			}
		}
		if len(why) > 0 {
			out[i] = fmt.Sprintf("a pergunta %d (“%s”) %s", i+1, lineOf(q.Question, 80), strings.Join(why, "; "))
		}
	}
	return out
}

// QuestionRefusalText is the refusal of the questions for the reopening of the session.
func QuestionRefusalText(refusals map[int]string) string {
	if len(refusals) == 0 {
		return ""
	}
	keys := []int{}
	for i := range refusals {
		keys = append(keys, i)
	}
	sort.Ints(keys)
	parts := []string{}
	for _, i := range keys {
		parts = append(parts, refusals[i])
	}
	return QuestionRefusalHead + ": " + strings.Join(parts, "; ") + ". Corrija as perguntas em questions, ou tire as que não mudam a entrega, e mantenha o resto do parecer"
}

// answeredIn says that the text of an answer is, word for word, in the known texts: an answer of
// at least four words already written in the request is no question.
func answeredIn(known, answer string) bool {
	words := plainWords(answer)
	if len(strings.Fields(words)) < 4 {
		return false
	}
	return strings.Contains(" "+known+" ", " "+words+" ")
}

// plainWords is s in lower case with only its letters and digits, one space between words.
func plainWords(s string) string {
	f := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return strings.Join(f, " ")
}

func lineOf(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// ContractQuestionsOf are the questions of the analysis as the contract keeps them: from Q<first>,
// with the mark of the ones the corrections did not fix.
func ContractQuestionsOf(qs []ReportQuestion, refusals map[int]string, first int) []ContractQuestion {
	out := []ContractQuestion{}
	for i, q := range qs {
		if i >= MaxQuestions {
			break
		}
		c := ContractQuestion{ID: fmt.Sprintf("Q%d", first+len(out)), Kind: QuestionAsked, Question: clipRunes(q.Question, MaxQuestionText), Recommended: strings.TrimSpace(q.Recommended), Assumes: clipRunes(q.Assumes, MaxQuestionText), Searched: clipRunes(q.Searched, MaxQuestionText), Marked: refusals[i]}
		for _, o := range q.Options {
			if len(c.Options) == MaxQuestionOpts {
				break
			}
			c.Options = append(c.Options, QuestionOption{ID: strings.TrimSpace(o.ID), Text: clipRunes(o.Text, MaxQuestionText), Effect: clipRunes(o.Effect, MaxQuestionText)})
		}
		if len(c.Options) == 0 {
			// A question that came without options still has an answer: the person writes it.
			c.Options = []QuestionOption{{ID: "resposta", Text: "Responder com texto", Effect: "o desenvolvimento segue a resposta escrita", NeedsText: true}}
		}
		if _, ok := c.Option(c.Recommended); !ok {
			c.Recommended = ""
		}
		out = append(out, c)
	}
	return out
}

// AnswerContract records the answers of by in the contract of d; recommended fills the questions
// left without an answer with their recommended answer. It says nothing of the effects: the engine
// applies them when every question has an answer.
func AnswerContract(d *Demand, answers []ContractAnswer, recommended bool, by string) error {
	if d.Contract == nil || d.Contract.State != ContractPending {
		return errors.New("a demanda não está esperando as respostas do contrato da análise")
	}
	if len(answers) == 0 && !recommended {
		return errors.New("responda ao menos uma pergunta, ou use all_recommended para manter as respostas recomendadas")
	}
	at := Now()
	seen := map[string]bool{}
	for _, a := range answers {
		id := strings.ToUpper(strings.TrimSpace(a.ID))
		i := contractQuestion(d.Contract, id)
		if i < 0 {
			return fmt.Errorf("a pergunta %q não é do contrato desta demanda", a.ID)
		}
		if seen[id] {
			return fmt.Errorf("a pergunta %s foi respondida duas vezes", id)
		}
		seen[id] = true
		q := &d.Contract.Questions[i]
		opt, ok := q.Option(strings.TrimSpace(a.Option))
		if !ok {
			names := []string{}
			for _, o := range q.Options {
				names = append(names, o.ID)
			}
			return fmt.Errorf("resposta inválida para %s: %q (opções: %s)", id, a.Option, strings.Join(names, ", "))
		}
		text := strings.TrimSpace(a.Text)
		if len([]rune(text)) > MaxContractAnswer {
			return fmt.Errorf("o texto da resposta de %s passa de %d caracteres", id, MaxContractAnswer)
		}
		if opt.NeedsText && text == "" {
			return fmt.Errorf("a opção “%s” de %s pede um texto: escreva o que falta ou o caminho a seguir", opt.Text, id)
		}
		q.Answer, q.Text, q.Kept, q.By, q.At = opt.ID, text, opt.ID == q.Recommended, by, at
	}
	if recommended {
		for i := range d.Contract.Questions {
			q := &d.Contract.Questions[i]
			if q.Answer != "" {
				continue
			}
			opt, ok := q.Option(q.Recommended)
			if !ok {
				return fmt.Errorf("a pergunta %s não tem resposta recomendada: responda-a", q.ID)
			}
			if opt.NeedsText {
				return fmt.Errorf("a resposta recomendada de %s pede um texto: responda-a", q.ID)
			}
			q.Answer, q.Kept, q.By, q.At = opt.ID, true, by, at
		}
	}
	return nil
}

func contractQuestion(c *Contract, id string) int {
	for i, q := range c.Questions {
		if q.ID == id {
			return i
		}
	}
	return -1
}

// AnswersOf are the answers of the questions of kind, in order.
func (c Contract) AnswersOf(kind string) []ContractQuestion {
	out := []ContractQuestion{}
	for _, q := range c.Questions {
		if q.Kind == kind {
			out = append(out, q)
		}
	}
	return out
}

// ContractSummary is the answer in one line for the history.
func ContractSummary(c Contract) string {
	kept, changed, marked := 0, 0, 0
	for _, q := range c.Questions {
		if q.Kept {
			kept++
		} else if q.Answer != "" {
			changed++
		}
		if q.Marked != "" {
			marked++
		}
	}
	s := fmt.Sprintf("%d pergunta(s): %d com a resposta recomendada, %d com outra", len(c.Questions), kept, changed)
	if marked > 0 {
		s += fmt.Sprintf(", %d marcada(s) pelo controlador", marked)
	}
	return s
}

// answerText is the answer of q in words.
func answerText(q ContractQuestion) string {
	opt, _ := q.Option(q.Answer)
	s := opt.Text
	if opt.Effect != "" {
		s += " (" + opt.Effect + ")"
	}
	if q.Text != "" {
		s += ". " + q.Text
	}
	return s
}

// ContractSection gives the stages after the analysis the contract: the answers a person gave and
// what the analysis assumed. Empty without answered questions.
func ContractSection(d Demand) string {
	if d.Contract == nil || d.Contract.State != ContractAnswered || len(d.Contract.Questions) == 0 {
		return ""
	}
	b := strings.Builder{}
	b.WriteString("\n\nCONTRATO DA ANÁLISE\nUma pessoa respondeu as perguntas da análise antes do desenvolvimento. As respostas fazem parte do pedido: siga-as e não pergunte de novo. Testes e homologação conferem a entrega contra elas também; o que as contraria é defeito, pelo critério que a resposta afeta.\n")
	for _, q := range d.Contract.Questions {
		fmt.Fprintf(&b, "- %s (%s) %s Resposta: %s.", q.ID, strings.ToLower(QuestionKindNames[q.Kind]), lineOf(q.Question, 400), lineOf(answerText(q), 600))
		if q.Kept && q.Assumes != "" {
			fmt.Fprintf(&b, " Premissa: %s.", lineOf(q.Assumes, 400))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// PremisesSection gives testing and review what development assumed after the analysis.
func PremisesSection(d Demand, stage Stage) string {
	if len(d.Premises) == 0 || (stage != Testing && stage != Review) {
		return ""
	}
	b := strings.Builder{}
	b.WriteString("\n\nASSUMIDO DEPOIS DA ANÁLISE\nO desenvolvimento assumiu o que segue, para dúvidas que só apareceram depois da análise. Confira cada premissa: a que contraria um critério de aceite ou uma resposta do CONTRATO DA ANÁLISE é defeito, pelo critério que ela contraria; as outras seguem e vão no PR/MR.\n")
	for _, p := range d.Premises {
		fmt.Fprintf(&b, "- %s (ciclo %d): %s Por quê: %s\n", p.ID, p.Iteration, lineOf(p.Premise, 400), lineOf(p.Why, 400))
	}
	return b.String()
}

// ContractPRSection is the section of the PR/MR with the answers and the premises.
func ContractPRSection(d Demand) string {
	answered := d.Contract != nil && d.Contract.State == ContractAnswered && len(d.Contract.Questions) > 0
	if !answered && len(d.Premises) == 0 {
		return ""
	}
	b := strings.Builder{}
	b.WriteString("## Premissas e respostas da análise\n\n")
	if answered {
		fmt.Fprintf(&b, "Respondidas por %s em %s (%s).\n\n", d.Contract.AnsweredBy, d.Contract.AnsweredAt, ContractSummary(*d.Contract))
		for _, q := range d.Contract.Questions {
			mark := "manteve a recomendada"
			if !q.Kept {
				mark = "trocou a recomendada"
			}
			fmt.Fprintf(&b, "- %s · %s: %s Resposta: %s (%s, %s).", q.ID, QuestionKindNames[q.Kind], lineOf(q.Question, 300), lineOf(answerText(q), 400), q.By, mark)
			if q.Kept && q.Assumes != "" {
				fmt.Fprintf(&b, " Premissa: %s.", lineOf(q.Assumes, 300))
			}
			if q.Marked != "" {
				b.WriteString(" Marcada pelo controlador: " + lineOf(q.Marked, 300) + ".")
			}
			b.WriteString("\n")
		}
	}
	if len(d.Premises) > 0 {
		if answered {
			b.WriteString("\n")
		}
		b.WriteString("Assumido depois da análise (pelo desenvolvimento, sem uma pessoa):\n\n")
		for _, p := range d.Premises {
			fmt.Fprintf(&b, "- %s (ciclo %d): %s Por quê: %s\n", p.ID, p.Iteration, lineOf(p.Premise, 300), lineOf(p.Why, 300))
		}
	}
	return b.String()
}

// RecordPremises adds the premises of a report of development to d; it returns the ones that change
// what the demand delivers.
func RecordPremises(d *Demand, list []ReportPremise, runID string) []Premise {
	scope := []Premise{}
	for _, p := range list {
		if strings.TrimSpace(p.Premise) == "" || len(d.Premises) >= MaxPremises*4 {
			continue
		}
		x := Premise{ID: fmt.Sprintf("PD%d", len(d.Premises)+1), Premise: clipRunes(p.Premise, MaxQuestionText), Why: clipRunes(p.Why, MaxQuestionText), Scope: p.Scope, Stage: d.Stage, Iteration: d.Iteration, RunID: runID, At: Now()}
		d.Premises = append(d.Premises, x)
		if p.Scope {
			scope = append(scope, x)
		}
	}
	return scope
}

// ValidatePremises checks the premises of a report: only development writes them, and at most
// MaxPremises.
func ValidatePremises(stage Stage, list []ReportPremise) error {
	if len(list) == 0 {
		return nil
	}
	if stage != Development {
		return errors.New("premises é só do desenvolvimento: nas outras etapas, lista vazia")
	}
	if len(list) > MaxPremises {
		return fmt.Errorf("o parecer traz %d premissas; o máximo é %d", len(list), MaxPremises)
	}
	for i, p := range list {
		if strings.TrimSpace(p.Premise) == "" || strings.TrimSpace(p.Why) == "" {
			return fmt.Errorf("a premissa %d precisa de premise (o que foi assumido) e why (por quê)", i+1)
		}
	}
	return nil
}

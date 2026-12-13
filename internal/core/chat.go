package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Chat of the coordinator (decision 41, phase 3; docs/COORDENADOR.md 10). A person asks about a
// demand or about the board, and a read-only agent answers in the schema of runner.ChatSchema,
// from the context the controller builds: the dossier of the demand, or the board, the accounts and
// the queue. The agent never executes anything: when the answer suggests an action of the catalog,
// the panel shows a button, and the action runs with the name and the permissions of who clicks
// (engine.Execute, Via chat). Only the owner reads a conversation; users.manage reads it for audit.

// Chat is the run of one turn of a conversation (engine/chat.go). It is no stage of a demand: it
// never enters AgentStages, and an account takes it only with this role.
const Chat Stage = "chat"

// Kinds of the documents of the chat: the conversation and each of its messages.
const (
	ChatKind        = "chat"
	ChatMessageKind = "chat_message"
)

// Roles of a message.
const (
	ChatUser      = "user"
	ChatAssistant = "assistant"
	ChatSystem    = "system"
)

// Statuses of a turn (the message of the assistant).
const (
	TurnQueued    = "queued"    // waits for an account and a place
	TurnRunning   = "running"   // an agent reads the context
	TurnDone      = "done"      // the answer is valid and recorded
	TurnFailed    = "failed"    // no answer: a message of the system says why
	TurnCancelled = "cancelled" // the person cancelled it
)

// ChatDoc is one conversation. Owner is who opened it: the id of the user, or "key:<id>" for an
// access key; DemandID, when it is tied to a demand. Turns counts the questions, Actions the
// actions executed from it, for the list of the audit.
type ChatDoc struct {
	Scope        string            `json:"scope,omitempty"`
	IncidentID   string            `json:"incident_id,omitempty"`
	Participants []ChatParticipant `json:"participants,omitempty"`
	Revision     int               `json:"revision,omitempty"`
	Sequence     int64             `json:"sequence,omitempty"`
	ID           string            `json:"id"`
	Owner        string            `json:"owner"`
	OwnerName    string            `json:"owner_name"`
	DemandID     string            `json:"demand_id,omitempty"`
	Title        string            `json:"title"`
	Turns        int               `json:"turns"`
	Actions      int               `json:"actions"`
	CreatedAt    string            `json:"created_at"`
	UpdatedAt    string            `json:"updated_at"`
}

// ChatCite is a citation of an answer: what it points to (a demand, a run, a gate, an event, a file
// of the dossier or an evidence), its reference and a label.
type ChatCite struct {
	Kind  string `json:"kind"`
	Ref   string `json:"ref"`
	Label string `json:"label"`
}

// ChatAnswer is the answer of the agent (docs/COORDENADOR.md 10.4). Actions are actions of the
// catalog in the shape of the recommendation of a coordination; PolicySuggestion is kept as it
// came (an object or null) for phase 2, and shown nowhere before it.
type ChatAnswer struct {
	Answer           string          `json:"answer"`
	Cites            []ChatCite      `json:"cites"`
	Actions          []CoordAction   `json:"actions"`
	PolicySuggestion json.RawMessage `json:"policy_suggestion"`
}

// ChatExecuted is an action of an answer that a person executed from the conversation.
type ChatExecuted struct {
	N      int    `json:"n"`
	Action string `json:"action"`
	By     string `json:"by"`
	Via    string `json:"via"`
	At     string `json:"at"`
	Result string `json:"result"`
}

// ChatMessage is one message of a conversation. The question of a person (user) carries the
// demands it mentions that the person may read (Mentions, at most ChatMaxMentions); the turn of the
// assistant carries its status, the run, the answer and the stop each action was suggested at
// (Stops, by demand), so an action of a stop already resolved is refused; a message of the system
// says what happened (an action done, a turn that failed).
type ChatMessage struct {
	Sequence   int64            `json:"sequence,omitempty"`
	AuthorID   string           `json:"author_id,omitempty"`
	AuthorName string           `json:"author_name,omitempty"`
	ClientKey  string           `json:"client_key,omitempty"`
	ID         string           `json:"id"`
	ChatID     string           `json:"chat_id"`
	Role       string           `json:"role"`
	Text       string           `json:"text,omitempty"`
	Mentions   []string         `json:"mentions,omitempty"`
	ReplyTo    string           `json:"reply_to,omitempty"`
	Status     string           `json:"status,omitempty"`
	AgentID    string           `json:"agent_id,omitempty"`
	RunID      string           `json:"run_id,omitempty"`
	Error      string           `json:"error,omitempty"`
	Answer     *ChatAnswer      `json:"answer,omitempty"`
	Stops      map[string]int64 `json:"stops,omitempty"`
	Executed   []ChatExecuted   `json:"executed,omitempty"`
	// Dropped are the actions of the answer the validation took out (a decision of a person, a
	// demand out of the context), for the audit; the text of the answer stays.
	Dropped    []string `json:"dropped,omitempty"`
	CreatedAt  string   `json:"created_at"`
	StartedAt  string   `json:"started_at,omitempty"`
	FinishedAt string   `json:"finished_at,omitempty"`
	// The turn answered by the model (engine/chatmodel.go): Answerer says who answered (ChatByModel or
	// ChatByAgent; empty in the turns before it existed: an agent); ToAgent, why the model did not answer
	// this turn, which then goes to an account with the role chat; Ran, the actions the conversation ran
	// in the name of the person (executar_acao), each recorded as soon as it ran; Code, the analysis of
	// code it commissioned; ModelRun, what the model used.
	Answerer string         `json:"answerer,omitempty"`
	ToAgent  string         `json:"to_agent,omitempty"`
	Ran      []ChatRan      `json:"ran,omitempty"`
	Code     []CodeAnalysis `json:"code,omitempty"`
	ModelRun *CoordModelRun `json:"model_run,omitempty"`
}

// Who answered a turn (ChatMessage.Answerer).
const (
	ChatByModel = "model"
	ChatByAgent = "agent"
)

// ChatRan is an action the conversation ran in the name of the person who asked, in a turn answered
// by the model (engine/chatmodel.go, executar_acao): what, on which demand, by whom ("Ana, pela
// conversa"), when, and the result in words.
type ChatRan struct {
	Action    string `json:"action"`
	DemandID  string `json:"demand_id"`
	DemandRef string `json:"demand_ref,omitempty"`
	Label     string `json:"label"`
	By        string `json:"by"`
	At        string `json:"at"`
	Result    string `json:"result"`
}

// Limits of the chat: what is longer is refused, never cut.
const (
	ChatMaxQuestion = 4000
	ChatMaxAnswer   = 20000
	ChatMaxActions  = 3
	ChatMaxCites    = 20
	ChatMaxMentions = 3
)

var chatCiteKinds = []string{"demand", "run", "gate", "event", "file", "evidence"}

// htmlTag is a tag of HTML (or a comment) in the text of an answer. The panel escapes every text,
// so a tag would show as text; it is taken out so the answer reads as plain Markdown. Only the
// names of elements are matched: "List<String>" in a sentence about code stays.
var htmlTag = regexp.MustCompile(`(?is)<!--.*?-->|</?(?:a|abbr|b|blockquote|body|br|button|code|del|details|div|em|embed|font|form|h[1-6]|head|hr|html|i|iframe|img|input|ins|kbd|label|li|link|mark|meta|object|ol|option|p|pre|s|script|section|select|small|span|strong|style|sub|summary|sup|svg|table|tbody|td|textarea|tfoot|th|thead|title|tr|u|ul|video|audio|source|base|frame|frameset|math|noscript|template)\b[^>]*>`)

// StripHTML takes the tags of HTML out of a text of the agent.
func StripHTML(s string) string { return htmlTag.ReplaceAllString(s, "") }

// ValidateChat checks and normalizes the answer of a turn (docs/COORDENADOR.md 10.4): the text
// without HTML, the citations of the kinds of the schema, and the actions that may become a button.
// An action of a person only (approve, return, rule, link, cancel, move), out of the catalog, for a
// demand out of the context of the turn (readable) or with parameters out of the rules is dropped,
// never executed: the text stays, and dropped says what was taken out, for the log. pending gives
// the undecided preexisting problems of a demand, for the choices of decide_preexisting.
func ValidateChat(a *ChatAnswer, readable func(demandID string) bool, pending func(demandID string) int) (dropped []string, err error) {
	if a == nil {
		return nil, errors.New("conversa sem resposta")
	}
	a.Answer = strings.TrimSpace(StripHTML(a.Answer))
	if a.Answer == "" {
		return nil, errors.New("resposta sem texto")
	}
	if len([]rune(a.Answer)) > ChatMaxAnswer {
		return nil, fmt.Errorf("resposta com mais de %d caracteres", ChatMaxAnswer)
	}
	cites := []ChatCite{}
	for _, c := range a.Cites {
		c.Kind, c.Ref, c.Label = strings.TrimSpace(c.Kind), strings.TrimSpace(c.Ref), strings.TrimSpace(StripHTML(c.Label))
		if !Contains(chatCiteKinds, c.Kind) || c.Ref == "" || len(cites) == ChatMaxCites {
			continue
		}
		if c.Label == "" {
			c.Label = c.Ref
		}
		cites = append(cites, c)
	}
	a.Cites = cites
	actions := []CoordAction{}
	for _, act := range a.Actions {
		reason := chatAction(&act, readable, pending)
		if reason == "" && len(actions) == ChatMaxActions {
			reason = fmt.Sprintf("mais de %d ações", ChatMaxActions)
		}
		if reason != "" {
			dropped = append(dropped, fmt.Sprintf("%s (%s): %s", act.Action, act.DemandID, reason))
			continue
		}
		actions = append(actions, act)
	}
	a.Actions = actions
	// The suggestion of a policy is of phase 2: kept only when it is an object.
	if s := strings.TrimSpace(string(a.PolicySuggestion)); s == "" || s == "null" || !strings.HasPrefix(s, "{") || !json.Valid([]byte(s)) {
		a.PolicySuggestion = nil
	}
	return dropped, nil
}

// chatUnavailable are the actions of the catalog, out of the decisions of a person only, that the
// conversation never offers: the proof is of phase 2; including a source needs a product the schema
// does not carry; the criteria the platform cannot verify are decided on the page of the demand, item
// by item; giving up and asking a person are exits of the coordination of a stop (giveup.go); the
// change of route is decided on the page of the demand, which shows the rung it goes to.
var chatUnavailable = []string{ActProvePreexisting, ActIncludeSource, ActDecideUnverifiable, ActGiveUp, ActAskPerson, ActNextRoute}

// ChatOffers reports whether the conversation may offer action: an action of the catalog of the class
// safe or judgment that is not in chatUnavailable. The model of the conversation runs or suggests only
// these (engine/chatmodel.go), exactly the buttons an answer of an agent may carry.
func ChatOffers(action string) bool {
	_, ok := ActionPerm[action]
	return ok && RiskOf(action) != RiskHuman && !Contains(chatUnavailable, action)
}

// ChatActions are the actions ChatOffers allows, in a fixed order.
func ChatActions() []string {
	out := []string{}
	for _, a := range []string{ActResume, ActApplyLimits, ActRefreshSources, ActPause, ActGuide, ActMoreCycles, ActDecidePreexisting} {
		if ChatOffers(a) {
			out = append(out, a)
		}
	}
	return out
}

// ChatActionProblem checks one action as the conversation would offer it and normalizes its
// parameters (chatAction); the reason it may not be offered, or empty.
func ChatActionProblem(act *CoordAction, readable func(string) bool, pending func(string) int) string {
	return chatAction(act, readable, pending)
}

// chatAction checks one action of an answer and normalizes its parameters as ValidateCoordination
// does; the reason it is dropped, or empty.
func chatAction(act *CoordAction, readable func(string) bool, pending func(string) int) string {
	act.Action, act.DemandID = strings.TrimSpace(act.Action), strings.TrimSpace(act.DemandID)
	if act.Action == ActNone || act.Action == "" {
		return "nenhuma ação"
	}
	if _, ok := ActionPerm[act.Action]; !ok {
		return "fora do catálogo"
	}
	if RiskOf(act.Action) == RiskHuman {
		return "decisão só de uma pessoa"
	}
	if !ChatOffers(act.Action) {
		return "indisponível pela conversa"
	}
	strategy, err := CleanStrategy(act.Strategy, false)
	if err != nil {
		return err.Error()
	}
	act.Strategy = ""
	if act.Action == ActGuide || act.Action == ActMoreCycles {
		act.Strategy = strategy
	}
	if act.DemandID == "" || readable == nil || !readable(act.DemandID) {
		return "demanda fora do contexto da conversa"
	}
	switch act.Action {
	case ActMoreCycles:
		if act.N < 1 || act.N > 3 {
			return "more_cycles: n de 1 a 3"
		}
		text, err := CleanDecisionText(act.Text, true)
		if err != nil {
			return err.Error()
		}
		act.Text, act.Choices = text, nil
	case ActGuide:
		text, err := CleanDecisionText(act.Text, true)
		if err != nil {
			return err.Error()
		}
		act.Text, act.N, act.Choices = text, 0, nil
	case ActDecidePreexisting:
		n := 0
		if pending != nil {
			n = pending(act.DemandID)
		}
		if n == 0 || len(act.Choices) != n {
			return fmt.Sprintf("decide_preexisting: uma escolha para cada um dos %d problemas pendentes", n)
		}
		for _, c := range act.Choices {
			if c != PreexistingIgnore && c != PreexistingResolve {
				return fmt.Sprintf("decide_preexisting: escolha %q inválida", c)
			}
		}
		text, err := CleanDecisionText(act.Text, false)
		if err != nil {
			return err.Error()
		}
		act.Text, act.N = text, 0
	default:
		act.N, act.Text, act.Choices = 0, "", nil
	}
	return ""
}

// chatMention finds the demands a question names: "#1886", "card 1886", "demanda 1886" (also
// "demandas", with or without "nº"). The number is the ref of the demand.
var chatMention = regexp.MustCompile(`(?i)(?:#|\b(?:card|cards|demanda|demandas)\s+(?:n[º°o.]?\s*)?#?)(\d{1,9})\b`)

// ChatMentions are the refs a question names, in order, without repetition.
func ChatMentions(text string) []string {
	out := []string{}
	for _, m := range chatMention.FindAllStringSubmatch(text, -1) {
		if !Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

// CleanQuestion checks the question of a person: not empty, not over the limit.
func CleanQuestion(text string) (string, error) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if text == "" {
		return "", errors.New("escreva a pergunta")
	}
	if len([]rune(text)) > ChatMaxQuestion {
		return "", fmt.Errorf("a pergunta passa de %d caracteres", ChatMaxQuestion)
	}
	return text, nil
}

// ChatTitle is the title of a conversation, from its first question: the first line, up to 80
// characters.
func ChatTitle(question string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(question), "\n")
	if r := []rune(line); len(r) > 80 {
		line = strings.TrimSpace(string(r[:79])) + "…"
	}
	return line
}

// ChatSuggestions are the questions offered in an empty conversation, by the situation of the
// demand (empty: the general conversation, or a demand that is not stopped).
func ChatSuggestions(d *Demand, sit Situation) []string {
	if d == nil {
		return []string{"O que está parado e por quê?", "Quais demandas esperam uma decisão minha?", "Alguma conta está sem cota ou fora do sorteio?"}
	}
	switch sit {
	case SitCycleLimit:
		return []string{"Por que esta demanda está parada?", "O que o testador reprovou?", "É o mesmo bloqueio de antes?"}
	case SitPreexisting:
		return []string{"Por que esta demanda está parada?", "Esses problemas acontecem sem a demanda?", "É o mesmo bloqueio de antes?"}
	case SitUnverifiable:
		return []string{"O que falta para verificar estes critérios?", "O que a etapa conseguiu comprovar?", "Há outro caminho para comprovar?"}
	case SitAwaitingApproval:
		return []string{"O que a proposta muda?", "Algum critério de aceite parece incompleto?", "Quais rotinas a proposta afeta?"}
	case SitRuleBlocked:
		return []string{"Qual regra de negócio muda?", "O que acontece se eu aceitar a mudança?", "É o mesmo bloqueio de antes?"}
	case SitLinkPending:
		return []string{"O que precisa mudar no outro produto?", "O que acontece se seguir sem a demanda ligada?"}
	case "":
		return []string{"Em que pé está esta demanda?", "O que cada etapa já fez?", "Quanto tempo ela levou até agora?"}
	}
	return []string{"Por que esta demanda está parada?", "É o mesmo bloqueio de antes?", "O que a última execução tentou?"}
}

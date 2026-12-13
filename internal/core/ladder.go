package core

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// The ladder of the strategy of a cause (docs/COORDENADOR.md 6.5; docs/COORDENADOR-ATIVO.md 3.4).
// When the same cause stops a demand again, the coordinator must try another path, never the same one
// with other words: at the Kth stop by a cause (K > 1) a recommendation of a path already tried for it
// is refused, and once K reaches the attempts per cause of the product (N) only the exits are left.
// Paths are told apart by code: the strategy of a guidance (Strategies), the action itself, the rung of
// the escalation route (harness and model) or the choices of a decision. The ladder only ever takes
// options away from the coordinator; a person's buttons are never blocked by it.

// The strategies of a guidance (guide, more_cycles and the text of next_route).
const (
	StrategySplitPhases        = "split_phases"
	StrategyOnlyDemandTests    = "only_demand_tests"
	StrategyChangeApproach     = "change_approach"
	StrategyIsolateTestData    = "isolate_test_data"
	StrategySimulateDependency = "simulate_dependency"
	StrategyNarrowScope        = "narrow_scope"
	StrategyOther              = "other"
)

// Strategies is the closed list of strategies, in the order of the screens.
var Strategies = []string{StrategySplitPhases, StrategyOnlyDemandTests, StrategyChangeApproach, StrategyIsolateTestData, StrategySimulateDependency, StrategyNarrowScope, StrategyOther}

// StrategyNames name the strategies for a person ("Orientação: dividir em fases menores").
var StrategyNames = map[string]string{
	StrategySplitPhases: "dividir em fases menores", StrategyOnlyDemandTests: "rodar só os testes da demanda",
	StrategyChangeApproach: "trocar a abordagem técnica", StrategyIsolateTestData: "isolar o dado de teste",
	StrategySimulateDependency: "simular o que falta", StrategyNarrowScope: "reduzir ao essencial do pedido",
	StrategyOther: "outra estratégia",
}

// StrategyMeanings say what each strategy means, for the coordinator and for the screens.
var StrategyMeanings = map[string]string{
	StrategySplitPhases:        "a etapa entrega uma parte do pedido por vez, cada parte comprovada antes da seguinte",
	StrategyOnlyDemandTests:    "a etapa valida o que a demanda mudou rodando só os testes dela, quando a suíte inteira não cabe no limite",
	StrategyChangeApproach:     "outra forma técnica de fazer o que o pedido pede, sem repetir a que falhou",
	StrategyIsolateTestData:    "dados de teste próprios da demanda, sem depender do que está na base compartilhada",
	StrategySimulateDependency: "dublê, simulador ou teste de unidade no lugar do que o ambiente não tem",
	StrategyNarrowScope:        "entregar o que os critérios de aceite pedem, sem extras",
	StrategyOther:              "nenhuma das anteriores; o texto da orientação diz qual",
}

// CleanStrategy checks the strategy of a guidance: one of Strategies. Empty is refused when
// required (the coordinator) and is other for a person.
func CleanStrategy(name string, required bool) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		if required {
			return "", errors.New("diga a estratégia da orientação (strategy): " + strings.Join(Strategies, ", "))
		}
		return "", nil
	}
	if !Contains(Strategies, name) {
		return "", fmt.Errorf("estratégia %q fora da lista: %s", name, strings.Join(Strategies, ", "))
	}
	return name, nil
}

// The attempts per cause of a product: how many stops by the same cause a demand has before only the
// exits are left (and the stops giving up asks).
const (
	DefaultAttempts = GiveUpRepeats
	MinAttempts     = 2
	MaxAttempts     = 5
)

// AttemptsOf is the attempts per cause of p; a product saved before the field has the default.
func AttemptsOf(p Product) int {
	if p.AttemptsPerCause < MinAttempts || p.AttemptsPerCause > MaxAttempts {
		return DefaultAttempts
	}
	return p.AttemptsPerCause
}

// RouteRung is one rung of an escalation route: the harness and its model (empty: the model of the
// account for the role).
type RouteRung struct {
	Harness string `json:"harness"`
	Model   string `json:"model,omitempty"`
}

// MaxRouteRungs bounds a route.
const MaxRouteRungs = 5

// RouteStages are the stages with an escalation route: the authoring ones. Testing and review keep
// their independence rules and have none.
var RouteStages = []Stage{Analysis, Development}

// Authoring reports whether s is a stage with an escalation route (RouteStages).
func Authoring(s Stage) bool { return s == Analysis || s == Development }

// RungText is a rung in words: "codex · gpt-5" or "claude · modelo da conta".
func RungText(r RouteRung) string {
	model := r.Model
	if model == "" {
		model = "modelo da conta"
	}
	return r.Harness + " · " + model
}

// validateEscalation checks the attempts per cause and the routes of p, and normalizes them.
func validateEscalation(p *Product) error {
	if p.AttemptsPerCause == 0 {
		p.AttemptsPerCause = DefaultAttempts
	}
	if p.AttemptsPerCause < MinAttempts || p.AttemptsPerCause > MaxAttempts {
		return fmt.Errorf("tentativas por causa: de %d a %d", MinAttempts, MaxAttempts)
	}
	routes := map[Stage][]RouteRung{}
	for stage, rungs := range p.Routes {
		if !Authoring(stage) {
			return fmt.Errorf("rota de escalonamento só existe nas etapas de análise e de desenvolvimento, não em %q", stage)
		}
		name := strings.ToLower(StageNames[stage])
		if len(rungs) > MaxRouteRungs {
			return fmt.Errorf("a rota da etapa de %s aceita até %d degraus", name, MaxRouteRungs)
		}
		seen := map[RouteRung]bool{}
		clean := []RouteRung{}
		for i, r := range rungs {
			r.Harness, r.Model = strings.TrimSpace(r.Harness), strings.TrimSpace(r.Model)
			if r.Harness != "claude" && r.Harness != "codex" {
				return fmt.Errorf("rota da etapa de %s, degrau %d: harness deve ser claude ou codex", name, i+1)
			}
			if r.Model != "" && !modelName.MatchString(r.Model) {
				return fmt.Errorf("rota da etapa de %s, degrau %d: modelo inválido (uma palavra, sem espaços)", name, i+1)
			}
			if seen[r] {
				return fmt.Errorf("rota da etapa de %s: o degrau %d repete outro (%s)", name, i+1, RungText(r))
			}
			seen[r] = true
			clean = append(clean, r)
		}
		if len(clean) > 0 {
			routes[stage] = clean
		}
	}
	p.Routes = nil
	if len(routes) > 0 {
		p.Routes = routes
	}
	return nil
}

// RouteOption is the change of route a stop may have: the stage, the rung in force (From, from 1; 0:
// none) and the next one (To and Rung; To 0: none, and Reason says why in words).
type RouteOption struct {
	Stage  Stage     `json:"stage,omitempty"`
	From   int       `json:"from,omitempty"`
	To     int       `json:"to,omitempty"`
	Rung   RouteRung `json:"rung"`
	Reason string    `json:"reason,omitempty"`
}

// StopOptions are the facts of a stop the ladder reads, computed by the controller: the situation, the
// occurrence of the cause (K, from the ledger; 0: unknown, no ladder), the attempts per cause of the
// product (N), the attempts already made for the cause, the conditions of giving up and the change of
// route possible.
type StopOptions struct {
	Situation  Situation
	Occurrence int
	Attempts   int
	Tried      []Attempt
	GiveUp     GiveUpCheck
	Route      RouteOption
	// Ceiling is the ceiling of the full trust of the product reached (trust.go), in words: like the last
	// rung, only the exits are left. Empty in the other levels and when none is reached.
	Ceiling string
	// Limits are the time limits of the registration of the product now (LimitsKey): applying them is a
	// path already tried only when an attempt applied these same ones.
	Limits string
}

// LimitsKey identifies the time limits of a registration (the stage and each check), so that applying
// them after a change is told apart from applying them again.
func LimitsKey(p Product) string {
	parts := []string{fmt.Sprintf("etapa=%d", p.StageTimeoutMinutes)}
	for _, c := range p.Checks {
		parts = append(parts, fmt.Sprintf("%s=%d", strings.ToLower(strings.TrimSpace(c.Name)), CurrentLimit(c)))
	}
	sort.Strings(parts[1:])
	return TextHash(strings.Join(parts, ";"))
}

// Exits reports whether only the exits are left: the cause stopped the demand N times or more.
func (o StopOptions) Exits() bool { return o.Occurrence > 0 && o.Occurrence >= o.Attempts }

// exitsLeft reports whether only the exits are left, by the ladder or by a ceiling of full trust.
func (o StopOptions) exitsLeft() bool { return o.Exits() || o.Ceiling != "" }

// exitsOnly are the actions left when Exits: deciding the unverifiable criteria (when the situation
// has them), giving up (when its conditions hold), asking a person and none.
func (o StopOptions) exitsOnly(a string) bool {
	switch a {
	case ActDecideUnverifiable, ActAskPerson, ActNone:
		return true
	case ActGiveUp:
		return o.GiveUp.Allowed
	}
	return false
}

// Actions are the actions the coordinator may recommend at the stop, none last: the ones of the
// situation, without a change of route the stage cannot have, and only the exits when Exits.
func (o StopOptions) Actions() []string {
	out := []string{}
	for _, a := range SituationActions(o.Situation) {
		if a == ActNextRoute && o.Route.To == 0 {
			continue
		}
		if o.exitsLeft() && !o.exitsOnly(a) {
			continue
		}
		out = append(out, a)
	}
	return out
}

// StrategyOf is the strategy of an action as it is recorded and compared: the action, its parameters,
// the hash of its text and the strategy of its guidance. The rung of a change of route is set by who
// applies it.
func StrategyOf(act CoordAction) Strategy {
	s := Strategy{Action: act.Action, Guided: strings.TrimSpace(act.Text) != "", TextHash: TextHash(act.Text)}
	switch act.Action {
	case ActMoreCycles:
		s.N = act.N
	case ActDecidePreexisting, ActDecideUnverifiable:
		s.Choices = append([]string{}, act.Choices...)
	}
	if act.Action == ActGuide || act.Action == ActMoreCycles || act.Action == ActNextRoute || act.Action == ActReopen {
		s.Name = act.Strategy
	}
	return s
}

// RepeatKey is what makes two attempts the same path for the ladder; empty for the actions that are
// never a repeat (none, prove_preexisting, give_up, decide_unverifiable). A guidance is its strategy
// (other when it has none: a person's guidance without one), never its words; resume, apply_limits and
// refresh_sources are the action; a change of route is the harness and the model it went to; a decision
// of preexisting problems, its choices; a question to a person, its text normalized.
func RepeatKey(s Strategy) string {
	switch s.Action {
	case ActNone, ActProvePreexisting, ActGiveUp, ActDecideUnverifiable, "":
		return ""
	case ActGuide, ActMoreCycles:
		name := s.Name
		if name == "" {
			name = StrategyOther
		}
		return s.Action + "|" + name
	case ActNextRoute:
		return s.Action + "|" + s.Harness + "|" + s.Model
	case ActDecidePreexisting:
		return s.Action + "|" + strings.Join(s.Choices, ",")
	case ActAskPerson:
		return s.Action + "|" + s.TextHash
	case ActApplyLimits:
		// The limits of the registration it applied: after a change of them, applying again is another
		// path (an attempt recorded before the field has none, and is a path of its own).
		if s.Limits != "" {
			return s.Action + "|" + s.Limits
		}
	}
	return s.Action
}

// routeCauses are the kinds of root cause a change of route may answer: the code of the demand and an
// unclear request. Another harness and model face any other cause the same way.
var routeCauses = []string{"demand_code", "request_unclear"}

// Refusal is why the ladder refuses the recommendation a at the stop (rootKind: the kind of the root
// cause the coordinator gave), or empty when it may stand. rung is the rung a change of route would go
// to (the next one of o.Route). The rules, in order: a change of route needs a next rung and a cause in
// the code of the demand or in the request; a cause in the registration of the product is answered by
// asking its owner, never by another guidance or route, and is given up only after a person was asked;
// once Exits, only the exits; at a stop by a cause that came back (K > 1), a path already tried for it.
func (o StopOptions) Refusal(a CoordAction, rootKind string) string {
	if a.Action == ActNone || a.Action == "" {
		return ""
	}
	if a.Action == ActNextRoute {
		if o.Route.To == 0 {
			reason := o.Route.Reason
			if reason == "" {
				reason = "esta etapa não tem próximo degrau na rota de escalonamento do produto"
			}
			return "trocar a rota não é possível: " + reason + ". Recomende outro caminho ou uma saída"
		}
		if !Contains(routeCauses, rootKind) {
			return fmt.Sprintf("trocar a rota só vale quando a causa está no código da demanda ou no pedido; com a causa em %s, outro harness e outro modelo encontrariam o mesmo problema. Recomende outro caminho ou uma saída", causeName(rootKind))
		}
	}
	if rootKind == "product_registry" {
		switch a.Action {
		case ActGuide, ActMoreCycles, ActNextRoute:
			return "a causa está no cadastro do produto: outra orientação ou outra rota não corrigem o cadastro. Pergunte ao responsável pelo produto (ask_person) o que precisa ser corrigido no cadastro"
		case ActGiveUp:
			if !o.asked() {
				return "a causa está no cadastro do produto e ninguém foi perguntado ainda: antes de encerrar, pergunte ao responsável pelo produto (ask_person) o que precisa ser corrigido no cadastro"
			}
		}
	}
	if o.Exits() && !o.exitsOnly(a.Action) {
		return fmt.Sprintf("esta é a %dª parada por esta causa, e o produto permite %d tentativas por causa: só as saídas são possíveis agora (%s). Recomende uma delas", o.Occurrence, o.Attempts, strings.Join(o.exitNames(), ", "))
	}
	if o.Ceiling != "" && !o.exitsOnly(a.Action) {
		return fmt.Sprintf("a demanda chegou a um teto da confiança plena do produto (%s): só as saídas são possíveis agora (%s). Recomende uma delas", o.Ceiling, strings.Join(o.exitNames(), ", "))
	}
	if o.Occurrence > 1 || a.Action == ActAskPerson {
		s := StrategyOf(a)
		if a.Action == ActNextRoute {
			s.Harness, s.Model = o.Route.Rung.Harness, o.Route.Rung.Model
		}
		if a.Action == ActApplyLimits {
			s.Limits = o.Limits
		}
		if key := RepeatKey(s); key != "" {
			for _, t := range o.Tried {
				if RepeatKey(t.Strategy) == key {
					return "esta ação já foi tentada para esta causa e a causa voltou: " + strings.ToLower(StrategyText(t.Strategy)) + ". Recomende um caminho ainda não tentado ou uma saída"
				}
			}
		}
	}
	return ""
}

// asked reports whether a person was asked about the cause (an ask_person among the attempts).
func (o StopOptions) asked() bool {
	for _, t := range o.Tried {
		if t.Strategy.Action == ActAskPerson {
			return true
		}
	}
	return false
}

// exitNames are the exits possible at the stop, as the prompt names them.
func (o StopOptions) exitNames() []string {
	out := []string{}
	for _, a := range SituationActions(o.Situation) {
		if a != ActNone && o.exitsOnly(a) {
			out = append(out, a)
		}
	}
	return append(out, ActNone)
}

func causeName(kind string) string {
	if name := CauseNames[kind]; name != "" {
		return name
	}
	return "outro lugar"
}

// LadderText is the state of the ladder of the cause, for the coordinator: which stop of how many, what
// was already tried, what was not, and what the ladder allows now. Empty when the occurrence is
// unknown (no ledger).
func (o StopOptions) LadderText() string {
	ceiling := ""
	if o.Ceiling != "" {
		ceiling = fmt.Sprintf("TETO DA CONFIANÇA PLENA: a demanda chegou a um teto do produto (%s). Só as saídas são possíveis agora (%s); qualquer outra ação é recusada pelo controlador.\n", o.Ceiling, strings.Join(o.exitNames(), ", "))
	}
	if o.Occurrence < 1 {
		return ceiling
	}
	var b strings.Builder
	b.WriteString(ceiling)
	fmt.Fprintf(&b, "ESCADA DESTA CAUSA: esta é a %dª parada por esta causa, de %d tentativas por causa que o produto permite.\n", o.Occurrence, o.Attempts)
	tried := []string{}
	for _, t := range o.Tried {
		if RepeatKey(t.Strategy) == "" && t.Strategy.Action != ActGiveUp {
			continue
		}
		line := strings.ToLower(StrategyText(t.Strategy))
		if !Contains(tried, line) {
			tried = append(tried, line)
		}
	}
	if len(tried) == 0 {
		b.WriteString("Já tentado para esta causa: nada.\n")
	} else {
		b.WriteString("Já tentado para esta causa: " + strings.Join(tried, "; ") + ".\n")
	}
	if o.Exits() {
		fmt.Fprintf(&b, "A escada chegou ao fim: a causa voltou %d vezes. Só as saídas são possíveis agora (%s); qualquer outra ação é recusada pelo controlador, porque repetir caminhos não resolve uma causa que já voltou depois deles.\n", o.Occurrence-1, strings.Join(o.exitNames(), ", "))
		return b.String()
	}
	if o.Ceiling != "" {
		// The ceiling already said what is left.
		return b.String()
	}
	if untried := o.Untried(); len(untried) > 0 {
		b.WriteString("Ainda não tentado: " + strings.Join(untried, "; ") + ".\n")
	} else {
		b.WriteString("Ainda não tentado: nenhum caminho da situação; restam as saídas.\n")
	}
	if o.Occurrence > 1 {
		b.WriteString("Regra: um caminho já tentado para esta causa é recusado pelo controlador (uma orientação conta pela estratégia, não pelas palavras). Recomende um caminho ainda não tentado ou uma saída.\n")
	}
	if o.Occurrence+1 >= o.Attempts {
		b.WriteString("Se esta causa parar a demanda de novo, só as saídas ficam possíveis.\n")
	}
	return b.String()
}

// Untried are the paths of the stop not yet tried for the cause, in words: each action of the
// situation not tried, the strategies of a guidance not tried and the next rung of the route.
func (o StopOptions) Untried() []string {
	seen := map[string]bool{}
	for _, t := range o.Tried {
		if k := RepeatKey(t.Strategy); k != "" {
			seen[k] = true
		}
	}
	out := []string{}
	for _, a := range o.Actions() {
		switch a {
		case ActNone, ActAskPerson, ActGiveUp, ActDecideUnverifiable, ActProvePreexisting, ActDecidePreexisting:
			continue
		case ActGuide, ActMoreCycles:
			names := []string{}
			for _, s := range Strategies {
				if !seen[a+"|"+s] {
					names = append(names, s)
				}
			}
			if len(names) > 0 {
				out = append(out, a+" com a estratégia "+strings.Join(names, ", "))
			}
		case ActNextRoute:
			out = append(out, fmt.Sprintf("next_route para o degrau %d (%s)", o.Route.To, RungText(o.Route.Rung)))
		case ActApplyLimits:
			if !seen[RepeatKey(Strategy{Action: a, Limits: o.Limits})] {
				out = append(out, a)
			}
		default:
			if !seen[a] {
				out = append(out, a)
			}
		}
	}
	return out
}

// LadderState is the ladder of the cause in words, for a person ("Mesma causa"): which stop of how
// many, and what the next stop by it leaves. Empty without an occurrence.
func LadderState(k, n int) string {
	if k < 1 {
		return ""
	}
	switch {
	case k >= n:
		return fmt.Sprintf("%dª parada por esta causa de %d tentativas por causa: o coordenador só pode recomendar uma saída (perguntar a uma pessoa, encerrar sem conclusão ou decidir os critérios)", k, n)
	case k+1 == n:
		return fmt.Sprintf("%dª parada por esta causa de %d tentativas por causa: se a causa voltar, o coordenador só poderá recomendar uma saída", k, n)
	}
	return fmt.Sprintf("%dª parada por esta causa de %d tentativas por causa", k, n)
}

// RefusedText is the answer of a coordination whose recommendation the ladder took out: the
// diagnosis stays, nothing is recommended, a person decides.
func RefusedText(reason string) string {
	if strings.Contains(reason, "já foi tentada") {
		return "Sem recomendação: o coordenador só propôs caminhos já tentados para esta causa; a decisão fica com uma pessoa."
	}
	return "Sem recomendação: " + strings.TrimSuffix(leadSentence(reason), ".") + "; a decisão fica com uma pessoa."
}

// leadSentence is the first sentence of s.
func leadSentence(s string) string {
	if i := strings.Index(s, ". "); i > 0 {
		return s[:i]
	}
	return s
}

// The fields of an authorization template (Policy.Conditions.Template): filled from the stop at the
// moment the coordinator acts.
const (
	FieldCheck = "verificacao"
	FieldLimit = "limite"
	FieldCycle = "ciclo"
	FieldStage = "etapa"
	FieldCases = "casos"
)

// TemplateFields are the fields a template may use, with what each one becomes.
var TemplateFields = []string{FieldCheck, FieldLimit, FieldCycle, FieldStage, FieldCases}

// TemplateFieldNames say what each field becomes, for the form.
var TemplateFieldNames = map[string]string{
	FieldCheck: "as verificações que falharam na parada", FieldLimit: "o limite de tempo que se esgotou",
	FieldCycle: "o ciclo da demanda (ex.: 2 de 3)", FieldStage: "a etapa em que a demanda parou",
	FieldCases: "os casos de teste que falharam",
}

// NotInformed is the value of a field the stop has no value for.
const NotInformed = "não informado"

var templateField = regexp.MustCompile(`\{([^{}]*)\}`)

// CleanTemplate checks a template: at most MaxReturnText characters, and only known fields.
func CleanTemplate(text string) (string, error) {
	text, err := CleanDecisionText(text, false)
	if err != nil {
		return "", fmt.Errorf("modelo de orientação: %w", err)
	}
	for _, m := range templateField.FindAllStringSubmatch(text, -1) {
		if !Contains(TemplateFields, m[1]) {
			return "", fmt.Errorf("modelo de orientação: o campo {%s} não existe; use %s", m[1], fieldList())
		}
	}
	return text, nil
}

func fieldList() string {
	out := []string{}
	for _, f := range TemplateFields {
		out = append(out, "{"+f+"}")
	}
	return strings.Join(out, ", ")
}

// FillTemplate fills the fields of a template with values; a field without a value becomes
// NotInformed.
func FillTemplate(text string, values map[string]string) string {
	return templateField.ReplaceAllStringFunc(text, func(m string) string {
		if v := strings.TrimSpace(values[m[1:len(m)-1]]); v != "" {
			return v
		}
		return NotInformed
	})
}

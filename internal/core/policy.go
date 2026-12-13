package core

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Authorizations of the coordinator (decision 41, phase 2; docs/COORDENADOR.md 9). A person gives
// the coordinator a rule, by a click, under which it may act by itself in one situation: the
// situation, the action of the catalog, the scope (products and kinds of demand) and a closed list
// of conditions the code knows, by action. Nothing written by the model reads as a condition: the
// coordinator and the chat only suggest a rule, and a person reviews and saves it. In the panel the
// rule is an "autorização" (never "política").
//
// The coordinator acts only when the mode of the installation is auto and one active rule covers
// the stop and allows the action under every condition, checked again at the moment it runs
// (engine/policy.go). In any doubt it does not act: the recommendation waits for a person.

// PolicyKind and PolicyUseKind are the kinds of the documents of the rules and of each action the
// coordinator took under one.
const (
	PolicyKind    = "policy"
	PolicyUseKind = "policy_use"
)

// Modes of a rule (docs/COORDENADOR.md 9.1).
const (
	PolicyNever  = "never"  // the coordinator does not even recommend the action in the situation
	PolicyAsk    = "ask"    // it recommends and waits for a person, as in shadow mode
	PolicyOnce   = "once"   // it acts once by itself; the rule is used up when it does
	PolicyAlways = "always" // it acts by itself every time the conditions allow
)

// PolicyModeNames are the modes as the panel tags them.
var PolicyModeNames = map[string]string{PolicyNever: "Nunca", PolicyAsk: "Perguntar", PolicyOnce: "Uma vez", PolicyAlways: "Sempre"}

// PolicyScope says where a rule holds: the products (empty: every product, only for who manages the
// coordinator) and the kinds of demand (empty: both).
type PolicyScope struct {
	ProductIDs []string `json:"product_ids"`
	Kinds      []string `json:"kinds"`
}

// PolicyWindow is the hours in which a rule may act, in the zone of the installation (HH:MM to
// HH:MM; a window over midnight, such as 22:00 to 07:00, holds across it). Empty: at any hour.
type PolicyWindow struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// PolicyConditions is the closed list of conditions (docs/COORDENADOR.md 9.1). Each applies only
// to the actions PolicyConditionKeys gives; the others stay zero.
type PolicyConditions struct {
	MaxPerDemand  int    `json:"max_per_demand,omitempty"`
	MaxPerDay     int    `json:"max_per_day,omitempty"`
	MinConfidence string `json:"min_confidence,omitempty"`
	// OnlyBetween is optional on any rule.
	OnlyBetween *PolicyWindow `json:"only_between,omitempty"`
	// more_cycles: at most MaxN cycles at once, and never a limit of cycles above MaxTotalCycles.
	MaxN           int `json:"max_n,omitempty"`
	MaxTotalCycles int `json:"max_total_cycles,omitempty"`
	// apply_limits: only when a time limit of the demand is below the one of the registration.
	OnlyIfLimitBelowProduct bool `json:"only_if_limit_below_product,omitempty"`
	// decide_preexisting: ignoring a problem asks a proof in the target commit. Always true, not
	// editable.
	RequireProof bool `json:"require_proof,omitempty"`
	// guide: the approved texts; the coordinator's text must be one of them, exactly. The rule of the
	// rules saved before Strategy, and of a guide rule without one.
	Templates []string `json:"templates,omitempty"`
	// guide and more_cycles: the strategy of the guidance the rule allows (one of Strategies, or
	// StrategyAny), whatever its words; Template, optional, is a text with fields (TemplateFields)
	// filled from the stop when the coordinator acts, put before the coordinator's own text. Empty
	// Strategy: guide keeps the exact texts and more_cycles takes any guidance, as before.
	Strategy string `json:"strategy,omitempty"`
	Template string `json:"template,omitempty"`
}

// StrategyAny is the strategy of a rule that allows a guidance of any strategy.
const StrategyAny = "any"

// Policy is one rule (docs/COORDENADOR.md 9.1). AuthorizedBy is the person whose click saved it;
// Origin, where the suggestion came from (a coordination, a conversation, the screen).
type Policy struct {
	ID             string           `json:"id"`
	Situation      Situation        `json:"situation"`
	Action         string           `json:"action"`
	Mode           string           `json:"mode"`
	Scope          PolicyScope      `json:"scope"`
	Conditions     PolicyConditions `json:"conditions"`
	AuthorizedBy   string           `json:"authorized_by"`
	AuthorizedByID string           `json:"authorized_by_id,omitempty"`
	AuthorizedAt   string           `json:"authorized_at"`
	Origin         string           `json:"origin,omitempty"`
	Note           string           `json:"note,omitempty"`
	Enabled        bool             `json:"enabled"`
	RevokedBy      string           `json:"revoked_by,omitempty"`
	RevokedAt      string           `json:"revoked_at,omitempty"`
	// ChangedBy and ChangedAt are the latest edit; UsedAt is when a rule of the mode once was used up.
	ChangedBy string `json:"changed_by,omitempty"`
	ChangedAt string `json:"changed_at,omitempty"`
	UsedAt    string `json:"used_at,omitempty"`
}

// PolicyUse is one action the coordinator took by itself: the demand, the coordination whose answer it
// followed, the action as it ran and the event that records it. The ground is a rule (PolicyID) or the
// full trust of the product (Trust TrustFull, PolicyID empty; trust.go). ProductID is the product of the
// demand (empty in the uses recorded before it), for the ceilings per product; Counters, the counters of
// the ceilings when it acted.
type PolicyUse struct {
	ID             string         `json:"id"`
	PolicyID       string         `json:"policy_id"`
	DemandID       string         `json:"demand_id"`
	CoordinationID string         `json:"coordination_id"`
	Action         CoordAction    `json:"action"`
	Text           string         `json:"text"`
	AuthorizedBy   string         `json:"authorized_by"`
	EventID        int64          `json:"event_id,omitempty"`
	At             string         `json:"at"`
	ProductID      string         `json:"product_id,omitempty"`
	Trust          string         `json:"trust,omitempty"`
	Counters       *TrustCounters `json:"counters,omitempty"`
}

// Defaults of a new rule (the smallest scope: the product of the demand of origin).
const (
	DefaultPolicyPerDemand   = 1
	DefaultPolicyPerDay      = 20
	DefaultPolicyConfidence  = "high"
	DefaultPolicyMaxN        = 1
	DefaultPolicyTotalCycles = 5
	MaxPolicyTemplates       = 5
	maxPolicyNote            = 1000
)

// Active reports whether the rule is in force: enabled, not revoked and, when once, not used.
func (p Policy) Active() bool {
	return p.Enabled && p.RevokedAt == "" && !(p.Mode == PolicyOnce && p.UsedAt != "")
}

// Acts reports whether the rule lets the coordinator act by itself (once or always).
func (p Policy) Acts() bool { return p.Mode == PolicyOnce || p.Mode == PolicyAlways }

// PolicyConditionKeys are the conditions each action takes (the closed list), besides the ones of
// every action that acts (max_per_demand, max_per_day, min_confidence, only_between).
var PolicyConditionKeys = map[string][]string{
	ActMoreCycles:        {"max_n", "max_total_cycles", "strategy", "template"},
	ActApplyLimits:       {"only_if_limit_below_product"},
	ActDecidePreexisting: {"require_proof"},
	ActGuide:             {"templates", "strategy", "template"},
}

// PolicyAccepts reports whether an action may be the action of a rule in the situation: only the
// classes safe and judgment, only an action the coordinator may recommend in the situation, never
// in a situation of a person only. Why says it when not.
func PolicyAccepts(sit Situation, action string) (bool, string) {
	if RiskOf(action) == RiskHuman {
		name := ActionVerbs[action]
		if name == "" {
			name = "Esta decisão"
		}
		return false, Capitalize(name) + " é sempre de uma pessoa: não aceita autorização."
	}
	if sit.HumanOnly() || !sit.Coordinated() || SituationWhen[sit] == "" {
		return false, "Nesta situação só uma pessoa decide: não aceita autorização."
	}
	if !Contains(offered(sit), action) {
		return false, "Esta ação não é possível nesta situação."
	}
	return true, ""
}

// NormalizePolicy checks a rule as a person sends it and fills the defaults: what is not of its
// action is cleared, require_proof is set, the texts are cleaned. Revocation, authorship and use are
// not of the request: the caller sets them.
func NormalizePolicy(p *Policy) error {
	p.Action = strings.TrimSpace(p.Action)
	if ok, why := PolicyAccepts(p.Situation, p.Action); !ok {
		return errors.New(why)
	}
	if PolicyModeNames[p.Mode] == "" {
		return errors.New("modo da autorização: use never, ask, once ou always")
	}
	ids := []string{}
	for _, id := range p.Scope.ProductIDs {
		if id = strings.TrimSpace(id); id != "" && !Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	p.Scope.ProductIDs = ids
	kinds := []string{}
	for _, k := range p.Scope.Kinds {
		if k != Bug && k != Improvement {
			return fmt.Errorf("tipo de demanda %q: use bug ou improvement", k)
		}
		if !Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	if len(kinds) == 2 {
		kinds = nil
	}
	p.Scope.Kinds = kinds
	note := strings.TrimSpace(p.Note)
	if len([]rune(note)) > maxPolicyNote {
		return fmt.Errorf("observação com mais de %d caracteres", maxPolicyNote)
	}
	p.Note = note
	c := &p.Conditions
	if !p.Acts() {
		// Never and ask do not act: no condition applies.
		*c = PolicyConditions{}
		return nil
	}
	keys := PolicyConditionKeys[p.Action]
	if c.MaxPerDemand == 0 {
		c.MaxPerDemand = DefaultPolicyPerDemand
	}
	if c.MaxPerDay == 0 {
		c.MaxPerDay = DefaultPolicyPerDay
	}
	if c.MinConfidence == "" {
		c.MinConfidence = DefaultPolicyConfidence
	}
	switch {
	case c.MaxPerDemand < 1 || c.MaxPerDemand > 10:
		return errors.New("vezes por demanda: informe de 1 a 10")
	case c.MaxPerDay < 1 || c.MaxPerDay > 200:
		return errors.New("vezes por dia: informe de 1 a 200")
	case c.MinConfidence != "high" && c.MinConfidence != "medium":
		return errors.New("confiança mínima: alta ou média (com confiança baixa o coordenador nunca age)")
	}
	if w := c.OnlyBetween; w != nil {
		w.From, w.To = strings.TrimSpace(w.From), strings.TrimSpace(w.To)
		switch {
		case w.From == "" && w.To == "":
			c.OnlyBetween = nil
		case !clock.MatchString(w.From) || !clock.MatchString(w.To):
			return errors.New("horário: informe o início e o fim (HH:MM)")
		case w.From == w.To:
			return errors.New("horário: o início e o fim são iguais; deixe vazio para qualquer hora")
		}
	}
	if !Contains(keys, "max_n") {
		c.MaxN, c.MaxTotalCycles = 0, 0
	} else {
		if c.MaxN == 0 {
			c.MaxN = DefaultPolicyMaxN
		}
		if c.MaxTotalCycles == 0 {
			c.MaxTotalCycles = DefaultPolicyTotalCycles
		}
		if c.MaxN < 1 || c.MaxN > 3 {
			return errors.New("ciclos de cada vez: informe de 1 a 3")
		}
		if c.MaxTotalCycles < 2 || c.MaxTotalCycles > 20 {
			return errors.New("limite total de ciclos: informe de 2 a 20")
		}
	}
	if !Contains(keys, "only_if_limit_below_product") {
		c.OnlyIfLimitBelowProduct = false
	}
	// Ignoring a preexisting problem by a rule always asks a proof: not editable.
	c.RequireProof = Contains(keys, "require_proof")
	if !Contains(keys, "strategy") {
		c.Strategy, c.Template = "", ""
	} else {
		c.Strategy = strings.TrimSpace(c.Strategy)
		if c.Strategy != "" && c.Strategy != StrategyAny && !Contains(Strategies, c.Strategy) {
			return fmt.Errorf("estratégia %q fora da lista", c.Strategy)
		}
		if c.Strategy == "" && strings.TrimSpace(c.Template) != "" {
			return errors.New("o modelo de orientação vale com uma estratégia: escolha uma, ou qualquer estratégia")
		}
		template, err := CleanTemplate(c.Template)
		if err != nil {
			return err
		}
		c.Template = template
	}
	if !Contains(keys, "templates") || c.Strategy != "" {
		// A rule with a strategy matches by the strategy, not by the words.
		c.Templates = nil
	} else {
		texts := []string{}
		for _, t := range c.Templates {
			if strings.TrimSpace(t) == "" {
				continue
			}
			clean, err := CleanDecisionText(t, true)
			if err != nil {
				return fmt.Errorf("texto aprovado: %w", err)
			}
			if !Contains(texts, clean) {
				texts = append(texts, clean)
			}
		}
		if len(texts) == 0 {
			return errors.New("orientar sozinho pede pelo menos um texto aprovado: o coordenador só usa um deles, idêntico")
		}
		if len(texts) > MaxPolicyTemplates {
			return fmt.Errorf("no máximo %d textos aprovados", MaxPolicyTemplates)
		}
		c.Templates = texts
	}
	return nil
}

// Covers reports whether the rule is about this situation and action and holds for the product and
// the kind of the demand. It does not look at the mode nor at whether the rule is active.
func (p Policy) Covers(sit Situation, action, productID, kind string) bool {
	return p.Situation == sit && p.Action == action && (len(p.Scope.ProductIDs) == 0 || Contains(p.Scope.ProductIDs, productID)) &&
		(len(p.Scope.Kinds) == 0 || Contains(p.Scope.Kinds, kind))
}

// PolicyFacts are what the engine knows of a stop when it looks for a rule: the recommendation,
// how much the rule was used, and the facts its conditions ask.
type PolicyFacts struct {
	Situation  Situation
	Action     CoordAction
	Confidence string
	ProductID  string
	Kind       string
	// Now is the moment of the decision; the window is read in the zone of the installation.
	Now time.Time
	// UsesOnDemand and UsesToday count the actions under this rule (in the demand; in the day of the
	// zone).
	UsesOnDemand, UsesToday int
	// LimitBelow: a time limit of the demand is below the one of the registration (apply_limits).
	LimitBelow bool
	// Iteration is the cycle of the demand now: more cycles make its limit Iteration+N (more_cycles).
	Iteration int
	// SameError: the error of this stop is the same as the one of the stop before (resume).
	SameError bool
	// Unproven counts the problems the action ignores without a proof in the target commit.
	Unproven int
	// OwnCode: the demand has a commit of its own over its base (decide_unverifiable).
	OwnCode bool
	// GiveUp is why the conditions of giving up do not hold on this stop (GiveUpConditions, computed
	// by the controller from the ledger); empty when they hold (give_up).
	GiveUp string
}

var confidenceRank = map[string]int{"low": 1, "medium": 2, "high": 3}

// Refuse says why the rule does not let the coordinator act on this stop, in words; empty when it
// does. Every condition is checked; the first that fails is the reason.
func (p Policy) Refuse(f PolicyFacts) string {
	switch {
	case !p.Active():
		if p.RevokedAt != "" {
			return "a autorização foi revogada"
		}
		if p.UsedAt != "" {
			return "a autorização de uma vez já foi usada"
		}
		return "a autorização está desativada"
	case !p.Acts():
		return "a autorização não deixa o coordenador agir sozinho"
	case !p.Covers(f.Situation, f.Action.Action, f.ProductID, f.Kind):
		return "a autorização não cobre esta parada (situação, ação, produto ou tipo de demanda)"
	}
	if ok, why := PolicyAccepts(p.Situation, p.Action); !ok {
		return strings.TrimSuffix(lowerFirst(why), ".")
	}
	c := p.Conditions
	switch {
	case confidenceRank[f.Confidence] < confidenceRank[c.MinConfidence] || confidenceRank[f.Confidence] < 2:
		return fmt.Sprintf("a confiança do diagnóstico (%s) está abaixo da mínima da autorização (%s)", ConfidenceWords[f.Confidence], ConfidenceWords[c.MinConfidence])
	case c.MaxPerDemand > 0 && f.UsesOnDemand >= c.MaxPerDemand:
		return fmt.Sprintf("a autorização já foi usada %d %s nesta demanda (o limite é %d)", f.UsesOnDemand, plural(f.UsesOnDemand, "vez", "vezes"), c.MaxPerDemand)
	case c.MaxPerDay > 0 && f.UsesToday >= c.MaxPerDay:
		return fmt.Sprintf("a autorização já foi usada %d %s hoje (o limite é %d por dia)", f.UsesToday, plural(f.UsesToday, "vez", "vezes"), c.MaxPerDay)
	case c.OnlyBetween != nil && !c.OnlyBetween.Holds(f.Now):
		return fmt.Sprintf("fora do horário da autorização (%s às %s)", c.OnlyBetween.From, c.OnlyBetween.To)
	}
	a := f.Action
	switch p.Action {
	case ActApplyLimits:
		if c.OnlyIfLimitBelowProduct && !f.LimitBelow {
			return "o limite de tempo da demanda não é menor que o do cadastro"
		}
	case ActMoreCycles:
		if a.N > c.MaxN {
			return fmt.Sprintf("a recomendação pede %d ciclos e a autorização permite %d de cada vez", a.N, c.MaxN)
		}
		if f.Iteration+a.N > c.MaxTotalCycles {
			return fmt.Sprintf("o limite de ciclos passaria de %d, o máximo da autorização", c.MaxTotalCycles)
		}
		if why := c.strategyRefusal(a); why != "" {
			return why
		}
	case ActResume:
		if f.SameError {
			return "o último erro é igual ao anterior: retomar de novo repetiria a parada"
		}
	case ActDecidePreexisting:
		if f.Unproven > 0 {
			return "ignorar um problema preexistente pede a prova no commit de destino, e falta a prova"
		}
	case ActGuide:
		if c.Strategy != "" {
			if why := c.strategyRefusal(a); why != "" {
				return why
			}
		} else if !Contains(c.Templates, a.Text) {
			return "o texto da orientação não é idêntico a nenhum dos textos aprovados"
		}
	case ActDecideUnverifiable:
		// Accepting a criterion without verification by a rule asks more than the rule says: not editable.
		if f.Confidence != "high" {
			return "decidir critérios não verificáveis sozinho pede confiança alta no diagnóstico"
		}
		if !f.OwnCode {
			return "a demanda ainda não tem código próprio: decidir critérios não verificáveis sozinho pede a entrega feita"
		}
	case ActGiveUp:
		// The conditions of giving up hold whatever the rule says: not editable.
		if f.GiveUp != "" {
			return f.GiveUp
		}
	}
	return ""
}

// strategyRefusal is why the strategy of the guidance a does not match the strategy of the rule;
// empty when it does, or when the rule names none.
func (c PolicyConditions) strategyRefusal(a CoordAction) string {
	switch {
	case c.Strategy == "" || c.Strategy == StrategyAny:
		return ""
	case a.Strategy != c.Strategy:
		got := StrategyNames[a.Strategy]
		if got == "" {
			got = "sem estratégia"
		}
		return fmt.Sprintf("a estratégia da orientação (%s) não é a da autorização (%s)", got, StrategyNames[c.Strategy])
	}
	return ""
}

// PolicyText is the guidance the coordinator applies under the rule p: with a template, the template
// filled from the stop (values; FillTemplate) followed by the coordinator's own text; without one, the
// coordinator's text.
func PolicyText(p Policy, a CoordAction, values map[string]string) string {
	if p.Conditions.Template == "" || (p.Action != ActGuide && p.Action != ActMoreCycles) {
		return a.Text
	}
	filled := FillTemplate(p.Conditions.Template, values)
	if strings.TrimSpace(a.Text) == "" {
		return filled
	}
	return filled + "\n" + a.Text
}

// StrategyChoiceName is the strategy of a rule in words.
func StrategyChoiceName(s string) string {
	if s == StrategyAny {
		return "qualquer estratégia"
	}
	return StrategyNames[s]
}

// Holds reports whether the moment t is inside the window, in the zone of the installation.
func (w PolicyWindow) Holds(t time.Time) bool {
	at := InZone(t).Format("15:04")
	if w.From < w.To {
		return at >= w.From && at < w.To
	}
	return at >= w.From || at < w.To
}

// The phrases of the screen (Praxis 2 DS, Autorizacao): the panel shows them as they come.

// SituationWhen is each situation as the rule says it: "Quando a etapa esgota o tempo, ...".
var SituationWhen = map[Situation]string{
	SitStageTimeout: "a etapa esgota o tempo", SitCheckTimeout: "uma verificação esgota o tempo", SitCycleLimit: "o limite de ciclos é atingido",
	SitPreexisting: "uma etapa declara um problema preexistente", SitUnverifiable: "uma etapa declara um critério que a plataforma não verifica", SitReportRejected: "o parecer de uma etapa é recusado",
	SitNotProven: "o agente não comprova a entrega", SitInfra: "a falha de infraestrutura se repete", SitOther: "a demanda para por outro motivo",
}

// ActionDo is each action as the rule says it: "... o coordenador pode aplicar os limites ...".
var ActionDo = map[string]string{
	ActApplyLimits: "aplicar os limites de tempo do cadastro e retomar", ActResume: "retomar a etapa como está", ActRefreshSources: "atualizar as fontes de consulta",
	ActPause: "pausar a demanda", ActMoreCycles: "permitir mais ciclos, com a orientação que escrever", ActGuide: "orientar e retomar com um dos textos aprovados",
	ActDecidePreexisting: "decidir os problemas preexistentes (ignorar só o que tiver prova)", ActProvePreexisting: "provar no commit de destino se o problema já existia",
	ActIncludeSource: "incluir uma fonte de consulta", ActDecideUnverifiable: "decidir os critérios não verificáveis (só com confiança alta e com o código da demanda feito)",
	ActAskPerson: "fazer uma pergunta objetiva a uma pessoa e recomeçar a escada de avisos",
	ActGiveUp:    "encerrar a demanda sem conclusão, com relatório (só quando a mesma causa voltou depois de duas tentativas diferentes)",
	ActNextRoute: "trocar a rota da etapa para o próximo degrau do produto e retomar",
}

// policyDo is the action of the rule p as its sentence says it: a guidance with a strategy names it.
func policyDo(p Policy) string {
	do := ActionDo[p.Action]
	if s := p.Conditions.Strategy; s != "" && p.Acts() {
		switch p.Action {
		case ActGuide:
			do = "orientar e retomar com " + StrategyChoiceName(s)
		case ActMoreCycles:
			do = "permitir mais ciclos, com uma orientação de " + StrategyChoiceName(s)
		}
		if p.Conditions.Template != "" {
			do += " (a partir do modelo de orientação)"
		}
	}
	return do
}

// ActionVerbs name the decisions of a person only, for why they take no rule.
var ActionVerbs = map[string]string{
	ActApproveProposal: "aprovar proposta", ActReturnProposal: "devolver proposta", ActAcceptRule: "aceitar mudança de regra de negócio",
	ActConvertRule: "converter em melhoria", ActCreateLink: "criar demanda ligada", ActSkipLink: "seguir sem a demanda ligada",
	ActCancel: "cancelar a demanda", ActMove: "mover o card", ActPrioritize: "priorizar", ActDeprioritize: "tirar a prioridade",
}

// CoordinatorModeWords are the modes of the coordinator as the switch of the panel names them, with
// what each one does.
var CoordinatorModeWords = map[string]string{
	CoordinatorOff:    "Desligado: nenhuma parada recebe diagnóstico. As autorizações ficam guardadas, sem efeito.",
	CoordinatorShadow: "Só recomenda: cada parada recebe diagnóstico e recomendação. Toda ação espera uma pessoa.",
	CoordinatorAuto:   "Age com autorização: aplica sozinho o que tem autorização. O resto continua esperando uma pessoa.",
}

// ConfidenceWords are the confidences inside a sentence.
var ConfidenceWords = map[string]string{"high": "alta", "medium": "média", "low": "baixa", "": "sem confiança"}

// RulePart is a piece of the sentence of a rule; Strong marks the situation and the action.
type RulePart struct {
	Text   string `json:"text"`
	Strong bool   `json:"strong,omitempty"`
}

// PolicyRule is the rule as one sentence, in parts.
func PolicyRule(p Policy) []RulePart {
	when, do := SituationWhen[p.Situation], policyDo(p)
	// A rule that does not act names the action without the terms of acting by itself.
	plain := do
	if s := actionPlain[p.Action]; s != "" && (p.Mode == PolicyNever || p.Mode == PolicyAsk) {
		plain = s
	}
	switch p.Mode {
	case PolicyNever:
		return []RulePart{{Text: "Quando "}, {Text: when, Strong: true}, {Text: ", o coordenador não recomenda "}, {Text: plain, Strong: true}, {Text: "."}}
	case PolicyAsk:
		return []RulePart{{Text: "Quando "}, {Text: when, Strong: true}, {Text: ", o coordenador recomenda "}, {Text: plain, Strong: true}, {Text: " e espera uma pessoa."}}
	case PolicyOnce:
		return []RulePart{{Text: "Quando "}, {Text: when, Strong: true}, {Text: ", o coordenador pode "}, {Text: do, Strong: true}, {Text: " uma vez, sem perguntar."}}
	}
	return []RulePart{{Text: "Quando "}, {Text: when, Strong: true}, {Text: ", o coordenador pode "}, {Text: do, Strong: true}, {Text: ", sem perguntar."}}
}

// RuleText is the sentence of a rule as plain text.
func RuleText(p Policy) string {
	var b strings.Builder
	for _, part := range PolicyRule(p) {
		b.WriteString(part.Text)
	}
	return b.String()
}

// PolicyFact is one line of the facts of a rule (a dt and a dd).
type PolicyFact struct {
	Label string `json:"label"`
	Text  string `json:"text"`
}

// PolicyFactsOf are the scope and the conditions of a rule in words; products names the products
// of the installation by id.
func PolicyFactsOf(p Policy, products map[string]string) []PolicyFact {
	out := []PolicyFact{{Label: "Onde", Text: PolicyWhere(p, products)}}
	if !p.Acts() {
		return out
	}
	c := p.Conditions
	out = append(out, PolicyFact{Label: "Limites", Text: fmt.Sprintf("até %d %s por demanda e %d por dia", c.MaxPerDemand, plural(c.MaxPerDemand, "vez", "vezes"), c.MaxPerDay)})
	out = append(out, PolicyFact{Label: "Confiança mínima", Text: Capitalize(ConfidenceWords[c.MinConfidence])})
	if w := c.OnlyBetween; w != nil {
		out = append(out, PolicyFact{Label: "Horário", Text: fmt.Sprintf("Só das %s às %s, no fuso da instalação", w.From, w.To)})
	} else {
		out = append(out, PolicyFact{Label: "Horário", Text: "A qualquer hora"})
	}
	switch p.Action {
	case ActApplyLimits:
		if c.OnlyIfLimitBelowProduct {
			out = append(out, PolicyFact{Label: "Só quando", Text: "O limite da demanda for menor que o do cadastro."})
		}
	case ActMoreCycles:
		out = append(out, PolicyFact{Label: "Ciclos", Text: fmt.Sprintf("Até %d de cada vez, sem passar de %d no total", c.MaxN, c.MaxTotalCycles)})
		out = append(out, strategyFacts(c)...)
	case ActResume:
		out = append(out, PolicyFact{Label: "Não retoma", Text: "Se o último erro for igual ao anterior. Não editável."})
	case ActDecidePreexisting:
		out = append(out, PolicyFact{Label: "Exige", Text: "Prova no commit de destino (2 de 2 execuções) para ignorar um problema. Não editável."})
	case ActDecideUnverifiable:
		out = append(out, PolicyFact{Label: "Exige", Text: "Confiança alta e o código da demanda já feito. Não editável."})
	case ActGiveUp:
		out = append(out, PolicyFact{Label: "Exige", Text: fmt.Sprintf("A mesma causa parou a demanda pelo menos as tentativas por causa do produto (%d por padrão) e voltou depois de pelo menos %d tentativas diferentes, sem critério não verificável esperando decisão. Não editável.", DefaultAttempts, GiveUpTries)})
	case ActGuide:
		if c.Strategy != "" {
			out = append(out, strategyFacts(c)...)
		} else {
			out = append(out, PolicyFact{Label: "Textos aprovados", Text: strings.Join(quoted(c.Templates), " · ")})
		}
	}
	return out
}

// strategyFacts are the strategy and the template of a rule in words.
func strategyFacts(c PolicyConditions) []PolicyFact {
	if c.Strategy == "" {
		return nil
	}
	out := []PolicyFact{{Label: "Estratégia", Text: Capitalize(StrategyChoiceName(c.Strategy)) + ", com o texto do coordenador"}}
	if c.Template != "" {
		out = append(out, PolicyFact{Label: "Modelo de orientação", Text: "“" + c.Template + "”, preenchido com os dados da parada e seguido do texto do coordenador"})
	}
	return out
}

func quoted(list []string) []string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = "“" + s + "”"
	}
	return out
}

// PolicyWhere is the scope of a rule in words: "ERP Desktop · correção e melhoria".
func PolicyWhere(p Policy, products map[string]string) string {
	names := []string{}
	for _, id := range p.Scope.ProductIDs {
		name := products[id]
		if name == "" {
			name = "produto removido"
		}
		names = append(names, name)
	}
	where := "Todos os produtos"
	if len(names) > 0 {
		where = Names(names)
	}
	kinds := "correção e melhoria"
	if len(p.Scope.Kinds) == 1 {
		kinds = map[string]string{Bug: "só correção", Improvement: "só melhoria"}[p.Scope.Kinds[0]]
	}
	return where + " · " + kinds
}

// PolicySummary is the rule in one line, for the dossier, the chat and the history: "Quando a etapa
// esgota o tempo, o coordenador pode ... · ERP Desktop · correção e melhoria · até 1 vez por demanda
// e 20 por dia · confiança alta · autorizada por Ana em 12 dez".
func PolicySummary(p Policy, products map[string]string) string {
	parts := []string{strings.TrimSuffix(RuleText(p), "."), PolicyWhere(p, products)}
	if p.Acts() {
		c := p.Conditions
		parts = append(parts, fmt.Sprintf("até %d %s por demanda e %d por dia", c.MaxPerDemand, plural(c.MaxPerDemand, "vez", "vezes"), c.MaxPerDay), "confiança "+ConfidenceWords[c.MinConfidence])
		if w := c.OnlyBetween; w != nil {
			parts = append(parts, "só das "+w.From+" às "+w.To)
		}
	}
	if t, err := time.Parse(time.RFC3339Nano, p.AuthorizedAt); err == nil {
		parts = append(parts, "autorizada por "+p.AuthorizedBy+" em "+ShortDate(t))
	}
	return strings.Join(parts, " · ")
}

// PolicyTag is the tag of a rule: its mode, or its end.
func PolicyTag(p Policy) string {
	switch {
	case p.RevokedAt != "":
		return "Revogada"
	case p.Mode == PolicyOnce && p.UsedAt != "":
		return "Usada"
	}
	return PolicyModeNames[p.Mode]
}

// Capitalize is s with its first letter in capital.
func Capitalize(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

func lowerFirst(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToLower(string(r[0])) + string(r[1:])
}

// DraftPolicy is the rule a recommendation suggests, with the smallest scope: the product and the
// kind of the demand, the defaults of the conditions and, for a guidance with a strategy, that
// strategy (not its words); for a guidance without one (an answer saved before the strategies), the
// text recommended as the only approved one.
func DraftPolicy(sit Situation, act CoordAction, d Demand) Policy {
	p := Policy{Situation: sit, Action: act.Action, Mode: PolicyAlways, Scope: PolicyScope{ProductIDs: []string{d.ProductID}}, Enabled: true}
	switch {
	case (act.Action == ActGuide || act.Action == ActMoreCycles) && act.Strategy != "":
		p.Conditions.Strategy = act.Strategy
	case act.Action == ActGuide && act.Text != "":
		p.Conditions.Templates = []string{act.Text}
	}
	if act.Action == ActApplyLimits {
		p.Conditions.OnlyIfLimitBelowProduct = true
	}
	return p
}

// actionPlain names an action in a rule that does not act (never, ask), without the conditions of
// acting by itself.
var actionPlain = map[string]string{
	ActMoreCycles: "permitir mais ciclos", ActGuide: "orientar e retomar", ActDecidePreexisting: "decidir os problemas preexistentes",
	ActDecideUnverifiable: "decidir os critérios não verificáveis",
	ActAskPerson:          "fazer uma pergunta a uma pessoa",
	ActGiveUp:             "encerrar a demanda sem conclusão",
	ActNextRoute:          "trocar a rota da etapa",
}

// PlainAction is the action in words without the conditions of acting by itself.
func PlainAction(action string) string {
	if s := actionPlain[action]; s != "" {
		return s
	}
	return ActionDo[action]
}

// PolicyChoice is a situation a rule may be written for ahead of any stop (Coordenador,
// Autorizações, "Nova autorização"), with the actions it accepts there, in the words of the rule.
type PolicyChoice struct {
	Situation Situation            `json:"situation"`
	When      string               `json:"when"`
	Actions   []PolicyChoiceAction `json:"actions"`
}

// PolicyChoiceAction is an action a rule may take in a situation.
type PolicyChoiceAction struct {
	Action string `json:"action"`
	Do     string `json:"do"`
}

// policySituations is the order the situations are offered in: the ones that stop demands the most first.
var policySituations = []Situation{SitStageTimeout, SitCheckTimeout, SitCycleLimit, SitPreexisting, SitUnverifiable, SitReportRejected, SitNotProven, SitInfra, SitOther}

// PolicyChoices are the situations and actions a rule accepts (PolicyAccepts): the closed list a
// person chooses from. A decision of a person only is never in it.
func PolicyChoices() []PolicyChoice {
	out := []PolicyChoice{}
	for _, sit := range policySituations {
		c := PolicyChoice{Situation: sit, When: "Quando " + SituationWhen[sit], Actions: []PolicyChoiceAction{}}
		for _, a := range offered(sit) {
			if ok, _ := PolicyAccepts(sit, a); ok && ActionDo[a] != "" {
				c.Actions = append(c.Actions, PolicyChoiceAction{Action: a, Do: Capitalize(ActionDo[a])})
			}
		}
		if len(c.Actions) > 0 {
			out = append(out, c)
		}
	}
	return out
}

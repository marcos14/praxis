package core

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// The level of trust of the coordinator per product (docs/COORDENADOR-ATIVO.md 3.9; docs/COORDENADOR.md
// 9.7). A person who manages the coordinator, or who answers for the product, sets one of three levels:
//
//   - observe: the coordinator analyses and recommends; a person decides everything, even where an
//     authorization would cover the stop;
//   - authorized: it acts only where an authorization covers the stop and the action, exactly the rule
//     of decision 49 (a product saved before the levels has this one, and so does a new product);
//   - full: it may take every safe and judgment action of its situation, the change of route and the
//     exits without an authorization per situation, inside the ceilings of the product.
//
// Full trust replaces only "an authorization recorded by a person covers this situation and action".
// The switches of the installation (the mode auto, the model allowed to act), the decisions of a person
// only, the checks of evidence in code, the ladder of the cause, a high confidence for judgment and the
// exits (at least medium for safe actions) and an authorization of mode never or ask still hold; the
// controller checks them right before the action (engine/trust.go).

// The levels of trust of a product.
const (
	TrustObserve    = "observe"
	TrustAuthorized = "authorized"
	TrustFull       = "full"
)

// TrustLevels are the levels, in the order of the screens.
var TrustLevels = []string{TrustObserve, TrustAuthorized, TrustFull}

// TrustNames name the levels on the screens.
var TrustNames = map[string]string{TrustObserve: "Observa", TrustAuthorized: "Com autorização", TrustFull: "Confiança plena"}

// TrustWords say what the coordinator does in each level.
var TrustWords = map[string]string{
	TrustObserve:    "O coordenador analisa e recomenda; uma pessoa decide tudo neste produto, mesmo onde uma autorização cobriria a parada.",
	TrustAuthorized: "O coordenador age sozinho só onde uma autorização gravada por uma pessoa cobre a parada e a ação; o resto espera uma pessoa.",
	TrustFull:       "O coordenador usa sozinho as ações seguras e de julgamento da parada, a troca de rota e as saídas, sem autorização por situação, dentro dos tetos do produto.",
}

// Trust is the level of a product with who set it, when, and the level before.
type Trust struct {
	Level    string `json:"level"`
	SetBy    string `json:"set_by,omitempty"`
	SetByID  string `json:"set_by_id,omitempty"`
	SetAt    string `json:"set_at,omitempty"`
	Previous string `json:"previous,omitempty"`
}

// TrustCeilings are the ceilings of full trust in a product. Cycles is the most cycles of a demand
// (counting the ones the coordinator gives); Actions, the most actions of the coordinator on one demand;
// Hours, the most hours of agent execution of one demand (the sum of the durations of its stage runs);
// RoutesPerDay, the most changes of route by the coordinator per day in the product (0: none);
// ActionsPerDay, the most actions of the coordinator per day in the product. The attempts per cause are
// the product's attempts_per_cause (ladder.go), not a second number.
type TrustCeilings struct {
	Cycles        int `json:"cycles"`
	Actions       int `json:"actions"`
	Hours         int `json:"hours"`
	RoutesPerDay  int `json:"routes_per_day"`
	ActionsPerDay int `json:"actions_per_day"`
}

// DefaultTrustCeilings are the ceilings of a product that saved none.
var DefaultTrustCeilings = TrustCeilings{Cycles: 6, Actions: 8, Hours: 12, RoutesPerDay: 10, ActionsPerDay: 50}

// TrustBound is the range of one ceiling, for the form and the validation.
type TrustBound struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Min   int    `json:"min"`
	Max   int    `json:"max"`
	Help  string `json:"help"`
}

// TrustBounds are the ceilings with their ranges, in the order of the screens.
var TrustBounds = []TrustBound{
	{Key: "cycles", Label: "Ciclos por demanda", Min: 3, Max: 12, Help: "Contando os ciclos que o coordenador concede."},
	{Key: "actions", Label: "Ações do coordenador por demanda", Min: 1, Max: 20, Help: "Somando todas as ações que ele toma sozinho na demanda."},
	{Key: "hours", Label: "Horas de execução de agente por demanda", Min: 1, Max: 48, Help: "Soma da duração das etapas da demanda."},
	{Key: "routes_per_day", Label: "Trocas de rota por dia no produto", Min: 0, Max: 50, Help: "Trocas para outro harness ou modelo feitas pelo coordenador. 0: nenhuma."},
	{Key: "actions_per_day", Label: "Ações do coordenador por dia no produto", Min: 1, Max: 200, Help: "Somando todas as demandas do produto."},
}

func (c TrustCeilings) value(key string) int {
	switch key {
	case "cycles":
		return c.Cycles
	case "actions":
		return c.Actions
	case "hours":
		return c.Hours
	case "routes_per_day":
		return c.RoutesPerDay
	}
	return c.ActionsPerDay
}

// Validate checks every ceiling against its range.
func (c TrustCeilings) Validate() error {
	for _, b := range TrustBounds {
		if v := c.value(b.Key); v < b.Min || v > b.Max {
			return fmt.Errorf("%s: informe de %d a %d", strings.ToLower(b.Label[:1])+b.Label[1:], b.Min, b.Max)
		}
	}
	return nil
}

// ValidTrustLevel reports a known level.
func ValidTrustLevel(level string) bool { return TrustNames[level] != "" }

// TrustLevel is the level of p in force: authorized when none was ever set (a product saved before the
// levels, or a new one).
func (p Product) TrustLevel() string {
	if p.Trust == nil || !ValidTrustLevel(p.Trust.Level) {
		return TrustAuthorized
	}
	return p.Trust.Level
}

// Ceilings are the ceilings of full trust of p in force: the defaults when none were saved.
func (p Product) Ceilings() TrustCeilings {
	if p.TrustCeilings == nil {
		return DefaultTrustCeilings
	}
	return *p.TrustCeilings
}

// TrustSetText is who set the level of p and when ("ligada por Ana em 12 dez, 14:02"); the default when
// nobody did.
func TrustSetText(p Product) string {
	if p.Trust == nil || p.Trust.SetBy == "" {
		return "nível padrão, nunca alterado"
	}
	text := "definido por " + p.Trust.SetBy
	if t, err := time.Parse(time.RFC3339Nano, p.Trust.SetAt); err == nil {
		text += " em " + ShortMoment(t)
	}
	return text
}

// TrustCounters are the facts the ceilings of full trust are checked against, counted by the controller
// from what is recorded (runs, uses of the coordinator), never from the word of a model.
type TrustCounters struct {
	// Cycle is the cycle the demand is in.
	Cycle int `json:"cycle"`
	// Actions are the actions of the coordinator by itself on the demand, any ground.
	Actions int `json:"actions"`
	// Hours are the hours of agent execution of the demand.
	Hours float64 `json:"hours"`
	// RoutesToday and ActionsToday are the changes of route and the actions of the coordinator by itself
	// today in the product, any ground.
	RoutesToday  int `json:"routes_today"`
	ActionsToday int `json:"actions_today"`
}

// Names of the ceilings inside a sentence.
const (
	CeilingCycles        = "cycles"
	CeilingHours         = "hours"
	CeilingActions       = "actions"
	CeilingActionsPerDay = "actions_per_day"
	CeilingRoutesPerDay  = "routes_per_day"
)

// CeilingNames name each ceiling after "teto de".
var CeilingNames = map[string]string{
	CeilingCycles: "ciclos", CeilingHours: "horas de execução", CeilingActions: "ações do coordenador nesta demanda",
	CeilingActionsPerDay: "ações do coordenador por dia no produto", CeilingRoutesPerDay: "trocas de rota por dia no produto",
}

// CeilingReached is the ceiling of full trust the counters n reached, with the fact in words, that
// leaves only the exits: the cycles, the hours, the actions on the demand or the actions of the day in the
// product (the changes of route are RouteCeiling). Empty when none. Acting reports whether the exits
// may still act by themselves: a ceiling of cycles or hours calls for an exit, while a ceiling of actions
// stops every action by itself, the exits included (each one would be one more action).
func (c TrustCeilings) CeilingReached(n TrustCounters) (key, reason string, acting bool) {
	switch {
	case n.Actions >= c.Actions:
		return CeilingActions, fmt.Sprintf("teto de ações do coordenador nesta demanda: %d de %d", n.Actions, c.Actions), false
	case n.ActionsToday >= c.ActionsPerDay:
		return CeilingActionsPerDay, fmt.Sprintf("teto de ações do coordenador por dia no produto: %d de %d hoje", n.ActionsToday, c.ActionsPerDay), false
	case n.Cycle >= c.Cycles:
		return CeilingCycles, fmt.Sprintf("teto de ciclos: a demanda está no ciclo %d de %d", n.Cycle, c.Cycles), true
	case n.Hours >= float64(c.Hours):
		return CeilingHours, fmt.Sprintf("teto de horas de execução: %s de %d h", HoursText(n.Hours), c.Hours), true
	}
	return "", "", true
}

// RouteCeiling is why the coordinator may not change the route by itself today in the product; empty
// when it may.
func (c TrustCeilings) RouteCeiling(n TrustCounters) string {
	if n.RoutesToday >= c.RoutesPerDay {
		return fmt.Sprintf("teto de trocas de rota por dia no produto: %d de %d hoje", n.RoutesToday, c.RoutesPerDay)
	}
	return ""
}

// CeilingNear is the ceiling the counters are one step from (the next action, cycle or hour reaches it),
// in words; empty when none is near. Reached ceilings are CeilingReached.
func (c TrustCeilings) CeilingNear(n TrustCounters) string {
	switch {
	case n.Actions+1 >= c.Actions:
		return fmt.Sprintf("teto de ações do coordenador nesta demanda perto: %d de %d", n.Actions, c.Actions)
	case n.ActionsToday+1 >= c.ActionsPerDay:
		return fmt.Sprintf("teto de ações do coordenador por dia no produto perto: %d de %d hoje", n.ActionsToday, c.ActionsPerDay)
	case n.Cycle+1 >= c.Cycles:
		return fmt.Sprintf("teto de ciclos perto: ciclo %d de %d", n.Cycle, c.Cycles)
	case n.Hours+1 >= float64(c.Hours):
		return fmt.Sprintf("teto de horas de execução perto: %s de %d h", HoursText(n.Hours), c.Hours)
	case c.RoutesPerDay > 0 && n.RoutesToday+1 >= c.RoutesPerDay:
		return fmt.Sprintf("teto de trocas de rota por dia no produto perto: %d de %d hoje", n.RoutesToday, c.RoutesPerDay)
	}
	return ""
}

// CountersText is the counters against the ceilings in one line, for the event of an action and the
// coordination: "ação 3 de 8 nesta demanda; ciclo 4 de 6; 5,5 h de 12 h; 7 de 50 ações hoje no produto;
// 1 de 10 trocas de rota hoje".
func CountersText(c TrustCeilings, n TrustCounters) string {
	return fmt.Sprintf("%d de %d ações do coordenador nesta demanda; ciclo %d de %d; %s de %d h de execução; %d de %d ações hoje no produto; %d de %d trocas de rota hoje no produto",
		n.Actions, c.Actions, n.Cycle, c.Cycles, HoursText(n.Hours), c.Hours, n.ActionsToday, c.ActionsPerDay, n.RoutesToday, c.RoutesPerDay)
}

// HoursText is an amount of hours with one decimal, in the words of the panel ("5,5 h").
func HoursText(h float64) string {
	return strings.Replace(fmt.Sprintf("%.1f h", h), ".", ",", 1)
}

// exitAction reports the exits of a stop: asking a person, giving up and the delivery with a
// reservation (deciding the criteria a stage cannot verify).
func exitAction(a string) bool {
	return a == ActAskPerson || a == ActGiveUp || a == ActDecideUnverifiable
}

// IsExit reports the exits of a stop (exitAction), for the engine.
func IsExit(a string) bool { return exitAction(a) }

// TrustMinConfidence is the least confidence full trust asks for action a: high for a judgment action
// and for the exits, medium for a safe one.
func TrustMinConfidence(a string) string {
	if RiskOf(a) == RiskJudgment || exitAction(a) {
		return "high"
	}
	return "medium"
}

// FullTrustRefuse is why full trust does not let the coordinator take the recommendation of f by itself,
// in words; empty when it does. It is the part of the rule that does not depend on the ceilings nor on the
// switches of the installation: the decisions of a person only, the confidence, and the checks of
// evidence each action has whatever any rule says (the limit below the registration, the same error
// twice, a proof to ignore a preexisting problem, the code of the demand done to decide a criterion, the
// conditions of giving up).
func FullTrustRefuse(f PolicyFacts) string {
	a := f.Action.Action
	if ok, why := PolicyAccepts(f.Situation, a); !ok {
		return strings.TrimSuffix(lowerFirst(why), ".")
	}
	if min := TrustMinConfidence(a); confidenceRank[f.Confidence] < confidenceRank[min] {
		kind := "uma ação segura"
		switch {
		case exitAction(a):
			kind = "uma saída"
		case RiskOf(a) == RiskJudgment:
			kind = "uma ação de julgamento"
		}
		return fmt.Sprintf("confiança %s numa %s (a confiança plena pede %s)", ConfidenceWords[f.Confidence], strings.TrimPrefix(kind, "uma "), ConfidenceWords[min])
	}
	switch a {
	case ActApplyLimits:
		if !f.LimitBelow {
			return "o limite de tempo da demanda não é menor que o do cadastro"
		}
	case ActResume:
		if f.SameError {
			return "o último erro é igual ao anterior: retomar de novo repetiria a parada"
		}
	case ActDecidePreexisting:
		if f.Unproven > 0 {
			return "ignorar um problema preexistente pede a prova no commit de destino, e falta a prova"
		}
	case ActDecideUnverifiable:
		if !f.OwnCode {
			return "a demanda ainda não tem código próprio: decidir critérios não verificáveis sozinho pede a entrega feita"
		}
	case ActGiveUp:
		if f.GiveUp != "" {
			return f.GiveUp
		}
	}
	return ""
}

// WouldAct is what full trust would have done with an answered coordination of a product in another
// level, where the coordinator did not act: the simulation the owner measures the level with before
// turning it on. It supposes the mode that acts and the model allowed to act.
type WouldAct struct {
	Act    bool   `json:"act"`
	Reason string `json:"reason"`
}

// WouldActText is a simulation in words: "agiria: retomar" or "não agiria: …".
func WouldActText(w *WouldAct) string {
	if w == nil {
		return ""
	}
	if w.Act {
		return "agiria: " + w.Reason
	}
	return "não agiria: " + w.Reason
}

// ErrTrustLevel: the level is not one of the three.
var ErrTrustLevel = errors.New("nível de confiança: use observe, authorized ou full")

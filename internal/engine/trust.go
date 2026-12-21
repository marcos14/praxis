package engine

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/notify"
)

// The level of trust of the coordinator per product (core/trust.go; docs/COORDENADOR.md 9.7). A
// product in observe never sees the coordinator act; in authorized (the default, and every product
// saved before the levels) the rule of the authorizations holds as it was (policy.go); in full the
// coordinator may take the safe and judgment actions of the stop, the change of route and the exits
// without an authorization per situation, inside the ceilings of the product. Everything full trust
// lets through is checked again here right before the action, under policyMu and the decision lock,
// from what is recorded (the registration of the product, the uses, the runs, the ledger).

// ErrTrustForbidden: only who manages the coordinator, or who answers for the product (its owner or
// its backup), changes its level of trust.
var ErrTrustForbidden = errors.New("só quem gerencia o coordenador, ou o dono do produto e o substituto, muda o nível de confiança do produto")

// ErrTrustConfirm: turning full trust on asks the person to confirm, after reading what it lets the
// coordinator do.
var ErrTrustConfirm = errors.New("para ligar a confiança plena, confirme que leu o que o coordenador passa a fazer sozinho e os tetos")

// productTrust is the product of d as registered now, with its level of trust in force.
func (e *Engine) productTrust(d core.Demand) (core.Product, string) {
	p := e.currentProduct(d)
	return p, p.TrustLevel()
}

// SetProductTrust records the level of trust of product id, and its ceilings when given (nil keeps
// the saved ones), set by a person (by, byID). Under policyMu: an action of full trust checked before
// the change runs first; one checked after sees the new level. Every change is an event with who
// changed it, from what to what.
func (e *Engine) SetProductTrust(id, level string, ceilings *core.TrustCeilings, by, byID string) (core.Product, error) {
	if !core.ValidTrustLevel(level) {
		return core.Product{}, core.ErrTrustLevel
	}
	if ceilings != nil {
		if err := ceilings.Validate(); err != nil {
			return core.Product{}, err
		}
	}
	e.policyMu.Lock()
	defer e.policyMu.Unlock()
	var p core.Product
	if err := e.Store.Get("product", id, &p); err != nil {
		return p, ErrNoProduct
	}
	before, beforeCeilings := p.TrustLevel(), p.Ceilings()
	changedLevel := p.Trust == nil || p.Trust.Level != level
	changedCeilings := ceilings != nil && *ceilings != beforeCeilings
	if !changedLevel && !changedCeilings {
		return p, nil
	}
	if changedLevel {
		p.Trust = &core.Trust{Level: level, SetBy: by, SetByID: byID, SetAt: core.Now(), Previous: before}
	}
	if ceilings != nil {
		c := *ceilings
		p.TrustCeilings = &c
	}
	if err := e.Store.Put("product", p.ID, p); err != nil {
		return p, err
	}
	msg := ""
	if changedLevel {
		msg = fmt.Sprintf("%s mudou o nível de confiança do coordenador no produto %s de %s para %s.", by, p.Name, core.TrustNames[before], core.TrustNames[level])
	}
	if changedCeilings {
		c := p.Ceilings()
		msg = strings.TrimSpace(msg + fmt.Sprintf(" %s alterou os tetos da confiança plena do produto %s: %d ciclos, %d ações e %d h de execução por demanda; %d trocas de rota e %d ações por dia no produto.",
			by, p.Name, c.Cycles, c.Actions, c.Hours, c.RoutesPerDay, c.ActionsPerDay))
	}
	e.Store.Event("", "product_trust", msg)
	if changedLevel {
		// The stops of the product that wait with a current answer are decided again, in the new level
		// (reevaluate.go).
		e.TrustChanged(p, by)
	}
	return p, nil
}

// ErrNoProduct: the product does not exist.
var ErrNoProduct = errors.New("produto não encontrado")

// TrustCountersOf are the counters of the ceilings of full trust of demand d now, from what is
// recorded: the cycle of the demand, the actions of the coordinator by itself on it (any ground), the
// hours of its stage runs, and the changes of route and actions by itself today in its product.
func (e *Engine) TrustCountersOf(d core.Demand) core.TrustCounters {
	return e.trustCounters(d, policyClock())
}

func (e *Engine) trustCounters(d core.Demand, now time.Time) core.TrustCounters {
	n := core.TrustCounters{Cycle: d.Iteration}
	n.Actions, _ = e.Store.PolicyUsesSince("", d.ID, "")
	n.Hours = e.runHours(d.ID, now)
	n.ActionsToday, n.RoutesToday = e.productUsesToday(d.ProductID, now)
	return n
}

// runHours is the time of agent execution of demand id: the sum of the durations of its stage runs (a
// run still going counts until now). The coordinations are not stage runs.
func (e *Engine) runHours(id string, now time.Time) float64 {
	runs, err := e.Store.Runs(id)
	if err != nil {
		return 0
	}
	total := time.Duration(0)
	for _, r := range runs {
		if r.Stage == core.Coordination {
			continue
		}
		start := parseStamp(r.StartedAt)
		if start.IsZero() {
			continue
		}
		end := parseStamp(r.FinishedAt)
		if end.IsZero() {
			if r.Status != "running" {
				continue
			}
			end = now
		}
		if end.After(start) {
			total += end.Sub(start)
		}
	}
	return total.Hours()
}

// productUsesToday counts the actions of the coordinator by itself today (any ground) in product id,
// and how many of them changed the route. A use recorded before uses carried the product is counted
// by the product of its demand. An unreadable store counts as the ceilings reached, never as room.
func (e *Engine) productUsesToday(id string, now time.Time) (actions, routes int) {
	return e.ProductUsesSince(id, dayStart(now))
}

// ProductUsesToday is productUsesToday now, for the screens.
func (e *Engine) ProductUsesToday(id string) (actions, routes int) {
	return e.productUsesToday(id, policyClock())
}

// ProductUsesSince counts the actions of the coordinator by itself (any ground) in product id at or
// after since (RFC 3339), and how many of them changed the route.
func (e *Engine) ProductUsesSince(id, since string) (actions, routes int) {
	uses, err := e.Store.PolicyUsesFrom(since)
	if err != nil {
		// Unreadable: counted as the ceiling reached, never as room.
		return 1 << 20, 1 << 20
	}
	products := map[string]string{}
	for _, u := range uses {
		pid := u.ProductID
		if pid == "" {
			if have, ok := products[u.DemandID]; ok {
				pid = have
			} else {
				var d core.Demand
				if e.Store.Get("demand", u.DemandID, &d) == nil {
					pid = d.ProductID
				}
				products[u.DemandID] = pid
			}
		}
		if pid != id {
			continue
		}
		actions++
		if u.Action.Action == core.ActNextRoute {
			routes++
		}
	}
	return actions, routes
}

// trustCeiling is the ceiling of the full trust of the product p that leaves only the exits on d now,
// in words, for the ladder (StopOptions.Ceiling); empty when none is reached or the product is in
// another level.
func (e *Engine) trustCeiling(d core.Demand, p core.Product) string {
	if p.TrustLevel() != core.TrustFull {
		return ""
	}
	_, reason, _ := p.Ceilings().CeilingReached(e.trustCounters(d, policyClock()))
	return reason
}

// fullCeilings is why a ceiling stops the coordinator from taking the recommendation of c on d by
// itself under the full trust of p: the ceiling of actions per day of the installation, the ceilings of
// the product (which replace the installation's per demand), the changes of route of the day, and the
// same cause repeated in the demand (as under an authorization: only asking a person or giving up).
func (e *Engine) fullCeilings(c core.CoordinationDoc, d core.Demand, p core.Product, set core.Settings, now time.Time) string {
	rec := c.Answer.Recommendation.Action.Action
	_, perDay := set.CoordinatorActionCeilings()
	if n, err := e.Store.PolicyUsesSince("", "", dayStart(now)); err != nil || n >= perDay {
		return fmt.Sprintf("o coordenador já agiu sozinho %d vezes hoje, o teto da instalação", perDay)
	}
	ceilings, n := p.Ceilings(), e.trustCounters(d, now)
	if _, reason, acting := ceilings.CeilingReached(n); reason != "" && (!acting || !core.IsExit(rec)) {
		return reason
	}
	if rec == core.ActNextRoute {
		if reason := ceilings.RouteCeiling(n); reason != "" {
			return reason
		}
	}
	if rec == core.ActMoreCycles {
		if limit := d.Iteration + c.Answer.Recommendation.Action.N; limit > ceilings.Cycles {
			return fmt.Sprintf("mais ciclos levariam a demanda a %d, acima do teto de ciclos do produto (%d)", limit, ceilings.Cycles)
		}
	}
	if c.Loop && !loopExit(c) {
		return fmt.Sprintf("a mesma causa parou esta demanda %d vezes, em commits quaisquer; uma pessoa precisa olhar", e.repeats(c))
	}
	return ""
}

// askPolicy is the authorization of mode ask in force that covers the recommendation of c on d: a
// person said to recommend and wait, and full trust does not pass over it.
func (e *Engine) askPolicy(c core.CoordinationDoc, d core.Demand) (core.Policy, bool) {
	rec := c.Answer.Recommendation.Action.Action
	list, _ := e.Store.Policies()
	for _, p := range list {
		if p.Mode == core.PolicyAsk && p.Active() && p.Covers(c.Situation, rec, d.ProductID, d.Kind) {
			return p, true
		}
	}
	return core.Policy{}, false
}

// fullRefuse is why the full trust of p does not let the coordinator take the recommendation of c on d
// by itself now, in words; empty when it does. The switches of the installation are not part of it
// (matchFull and authorizeFull check them; the simulation supposes them on).
func (e *Engine) fullRefuse(c core.CoordinationDoc, d core.Demand, p core.Product, set core.Settings, now time.Time) string {
	if c.Answer == nil {
		return "não há recomendação"
	}
	rec := c.Answer.Recommendation.Action
	switch {
	case rec.Action == core.ActNone:
		return "o coordenador não recomendou nenhuma ação"
	case c.Situation.HumanOnly() || core.RiskOf(rec.Action) == core.RiskHuman:
		return "esta decisão é sempre de uma pessoa"
	case c.Suppressed != "":
		return "uma autorização diz para não recomendar esta ação nesta situação"
	case c.Refused != "":
		return "a escada da causa recusou a recomendação"
	}
	if q, ok := e.askPolicy(c, d); ok {
		return "a autorização de " + q.AuthorizedBy + " diz para recomendar e esperar uma pessoa nesta situação"
	}
	if reason := core.FullTrustRefuse(e.facts(c, d, core.Policy{}, now)); reason != "" {
		return reason
	}
	return e.fullCeilings(c, d, p, set, now)
}

// matchFull decides, in autonomy, whether the coordinator takes the recommendation of c on d by itself
// under the full trust of p: the mode acts, the model may act when it answered, and fullRefuse finds
// nothing. It returns why not ("" when there is nothing to say: no recommendation, a person only, an
// authorization of mode never, the ladder refused it, or the mode does not act).
func (e *Engine) matchFull(c core.CoordinationDoc, d core.Demand, p core.Product, set core.Settings, now time.Time) (bool, string) {
	if c.Answer == nil {
		return false, ""
	}
	rec := c.Answer.Recommendation.Action.Action
	if rec == core.ActNone || c.Situation.HumanOnly() || c.Suppressed != "" || c.Refused != "" || !set.Auto() {
		return false, ""
	}
	if reason := modelMayNotAct(c, set); reason != "" {
		return false, reason
	}
	if reason := e.fullRefuse(c, d, p, set, now); reason != "" {
		return false, reason
	}
	return true, ""
}

// wouldAct is the simulation of full trust on the answer of c of d in a product of another level, where
// the coordinator did not act: what full trust would have done, with the mode that acts and the model
// allowed to act supposed. Nil without an answer or where a person only decides.
func (e *Engine) wouldAct(c core.CoordinationDoc, d core.Demand, p core.Product, set core.Settings, now time.Time) *core.WouldAct {
	if c.Answer == nil || c.Situation.HumanOnly() {
		return nil
	}
	if reason := e.fullRefuse(c, d, p, set, now); reason != "" {
		return &core.WouldAct{Act: false, Reason: reason}
	}
	return &core.WouldAct{Act: true, Reason: core.PlainAction(c.Answer.Recommendation.Action.Action)}
}

// authorizeFull checks, inside the decision lock of the demand and under policyMu, that the coordinator
// may take action a now under the full trust of the product: the mode is auto, the coordination is the
// one of the stop of now and nobody decided it, its action is the one recommended, the product is still
// in full trust as it was set when the answer arrived, the model may act when it answered, and
// fullRefuse finds nothing. It returns the counters before the action.
func (e *Engine) authorizeFull(a Action, actor Actor) (core.CoordinationDoc, core.Product, core.TrustCounters, error) {
	no := func(reason string) (core.CoordinationDoc, core.Product, core.TrustCounters, error) {
		return core.CoordinationDoc{}, core.Product{}, core.TrustCounters{}, notAuthorized{reason}
	}
	if core.RiskOf(a.Kind) == core.RiskHuman {
		return no("esta decisão é sempre de uma pessoa")
	}
	set := LoadSettings(e.Store, core.DefaultSettings)
	if !set.Auto() {
		return no("o coordenador não está no modo que age sozinho")
	}
	var d core.Demand
	if err := e.Store.Get("demand", a.Demand, &d); err != nil {
		return no("a demanda não foi encontrada")
	}
	if core.PlatformStopped(d) {
		return no(core.PlatformStopReason)
	}
	c, ok := e.CurrentCoordination(d)
	if !ok || c.ID != actor.Coordination || c.Status != core.CoordDone || c.Answer == nil {
		return no("a parada mudou desde o diagnóstico")
	}
	if c.Outcome != nil {
		return no("uma pessoa já decidiu esta parada")
	}
	if au := c.Autonomy; au == nil || au.Status != core.AutonomyPending || au.Trust != core.TrustFull || au.PolicyID != "" {
		return no("a ação não estava liberada pela confiança plena no diagnóstico")
	}
	p, level := e.productTrust(d)
	if level != core.TrustFull || actor.Trust == nil || p.Trust.SetAt != actor.Trust.SetAt || p.Trust.SetAt != c.Autonomy.TrustAt {
		return no("o nível de confiança do produto mudou desde o diagnóstico")
	}
	if _, err := e.recommendationFactBoundary(c, d); err != nil {
		return no("há fatos novos ou uma ação já iniciada desde o diagnóstico")
	}
	rec := c.Answer.Recommendation.Action
	if rec.Action != a.Kind || rec.N != a.N || rec.Strategy != a.Strategy || rec.Text != a.Text || strings.Join(rec.Choices, ",") != strings.Join(a.Choices, ",") {
		return no("a ação não é a recomendada")
	}
	if c.Suppressed != "" {
		return no("uma autorização diz para não recomendar esta ação nesta situação")
	}
	if c.Refused != "" {
		return no("a escada da causa tirou a recomendação: " + strings.TrimSuffix(c.Refused, "."))
	}
	if reason := modelMayNotAct(c, set); reason != "" {
		return no(reason)
	}
	now := policyClock()
	if reason := e.fullRefuse(c, d, p, set, now); reason != "" {
		return no(reason)
	}
	return c, p, e.trustCounters(d, now), nil
}

// fullGround is the ground of an action under the full trust of p, in words.
func fullGround(p core.Product) string {
	ground := "confiança plena do produto"
	if p.Trust != nil && p.Trust.SetBy != "" {
		ground += ", ligada por " + p.Trust.SetBy
		if t := parseStamp(p.Trust.SetAt); !t.IsZero() {
			ground += " em " + core.ShortMoment(t)
		}
	}
	return ground
}

// evidenceText is the evidence of the root cause of an answer in one line, for the event of an action
// by itself.
func evidenceText(a *core.CoordinationAnswer) string {
	if a == nil || len(a.RootCause.Evidence) == 0 {
		return ""
	}
	list := a.RootCause.Evidence
	if len(list) > 5 {
		list = list[:5]
	}
	parts := []string{}
	for _, ev := range list {
		if t := notify.Clip(strings.TrimSuffix(strings.TrimSpace(ev), "."), 200); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "; ")
}

// actedFull records, under policyMu and the decision lock, the action the coordinator just took under
// the full trust of p on coordination c: the use (with the product and the counters, the action
// included), the event coordinated with the diagnosis, the evidence, the ground and the counters, and
// the coordination marked acted with the same. Its held notice is not sent: the stop ended by itself.
func (e *Engine) actedFull(c core.CoordinationDoc, p core.Product, n core.TrustCounters, a Action) {
	now := core.Now()
	n.Actions++
	n.ActionsToday++
	if a.Kind == core.ActNextRoute {
		n.RoutesToday++
	}
	ground := fullGround(p)
	by := ""
	if c.Rule != "" {
		by = " " + core.RuleNames[c.Rule] + "."
	}
	msg := fmt.Sprintf("O coordenador aplicou sozinho: %s.%s Diagnóstico: %s (%s).", lowerFirst(c.Text), by, strings.TrimRight(c.Answer.Diagnosis, "."), strings.ToLower(core.ConfidenceNames[c.Answer.Confidence]))
	if ev := evidenceText(c.Answer); ev != "" {
		msg += " Evidências: " + ev + "."
	}
	msg += " Fundamento: " + ground + ". Tetos: " + core.CountersText(p.Ceilings(), n) + "."
	eid, _ := e.Store.EventID(c.DemandID, "coordinated", msg)
	if eid > 0 {
		e.Store.MarkEvents(c.DemandID, eid-1, []string{"coordinated"}, CoordinatorName, core.ViaAuthorization)
	}
	by = ""
	if p.Trust != nil {
		by = p.Trust.SetBy
	}
	counters := n
	use := core.PolicyUse{ID: core.ID(), DemandID: c.DemandID, CoordinationID: c.ID, Text: c.Text, AuthorizedBy: by, EventID: eid, At: now,
		ProductID: p.ID, Trust: core.TrustFull, Counters: &counters,
		Action: core.CoordAction{Action: a.Kind, DemandID: a.Demand, N: a.N, Text: a.Text, Choices: a.Choices, Strategy: a.Strategy}}
	if err := e.Store.Put(core.PolicyUseKind, use.ID, use); err != nil {
		slog.Error("ação da confiança plena não gravada", "produto", p.ID, "erro", err)
	}
	e.coordMu.Lock()
	defer e.coordMu.Unlock()
	var fresh core.CoordinationDoc
	if e.Store.Get(core.CoordinationKind, c.ID, &fresh) == nil && fresh.Autonomy != nil {
		fresh.Autonomy.Status, fresh.Autonomy.At = core.AutonomyActed, now
		fresh.Autonomy.Ground, fresh.Autonomy.Counters = ground, &counters
		var d core.Demand
		if e.Store.Get("demand", fresh.DemandID, &d) == nil && core.Stopped(d) && e.currentStop(d.ID) == fresh.StopEventID {
			// The demand stays at the stop (a proof, the sources): the notice goes after, from
			// actByPolicy, saying what the coordinator did.
		} else {
			fresh.Notice = nil
		}
		e.Store.Put(core.CoordinationKind, fresh.ID, fresh)
	}
}

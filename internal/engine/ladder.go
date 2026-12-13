package engine

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

// The ladder of the strategy of a cause and the escalation route (core/ladder.go;
// docs/COORDENADOR.md 6.5). The controller computes, for each stop it calls the coordinator for, what
// the ladder allows: the occurrence of the cause (K) against the attempts per cause of the product
// (N), what was tried for the cause and the next rung of the route of the stopped stage. The answer of
// the coordinator (a model or an agent) is checked against it: a path already tried, a path the ladder
// does not allow at this stop, or a change of route the cause does not call for is refused. The model is
// asked once, in the same conversation, for another path (coordmodel.go); an agent's answer is kept
// with the recommendation taken out (recordAnswer). A person's buttons are never checked by it.
//
// The route of a stage (Product.Routes) is a list of rungs of harness and model. A demand of a product
// with one starts each authoring stage at its first rung with an account, unless a person chose the
// harness of the stage; next_route (NextRoute) moves the stopped stage to the next rung.

// attemptsOf is the attempts per cause of the current registration of the product of d (N).
func (e *Engine) attemptsOf(d core.Demand) int { return core.AttemptsOf(e.currentProduct(d)) }

// routeStage is the stage of d an escalation route may change: the stage it is in, when it is an
// authoring one; empty otherwise.
func routeStage(d core.Demand) core.Stage {
	if core.Authoring(d.Stage) {
		return d.Stage
	}
	return ""
}

// stageModel is the model the stage of d runs with on account a over the account's: the one the route
// set, when a has its harness; empty otherwise.
func stageModel(d core.Demand, a core.Agent) string {
	if !core.Authoring(d.Stage) {
		return ""
	}
	if m := d.StageModel[d.Stage]; m != "" && d.StageHarness[d.Stage] == a.Harness {
		return m
	}
	return ""
}

// dropStage is list without s.
func dropStage(list []core.Stage, s core.Stage) []core.Stage {
	out := []core.Stage{}
	for _, x := range list {
		if x != s {
			out = append(out, x)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// hasAccount reports whether an enabled account with the role of stage exists for harness: one that
// may take it one day (busy or cooling down is fine; quarantined or without a credential is not).
func hasAccount(agents []core.Agent, stage core.Stage, harness string) bool {
	for _, a := range agents {
		if a.Enabled && a.CredentialID != "" && a.Quarantine == nil && a.Harness == harness && stageIn(a.Roles, stage) {
			return true
		}
	}
	return false
}

// stageIn reports whether s is in list.
func stageIn(list []core.Stage, s core.Stage) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// startRoute puts the stage d is about to start on the first rung of the route of product p with an
// account, when the stage is an authoring one reached for the first time (analysis: it never ran;
// development: no author yet), the product has a route for it and no person chose its harness (the
// harness of the demand is the one of the registration). It reports whether it did.
func startRoute(d *core.Demand, p core.Product, agents []core.Agent) bool {
	stage := routeStage(*d)
	rungs := p.Routes[stage]
	if stage == "" || len(rungs) == 0 || d.RouteRung[stage] > 0 {
		return false
	}
	if (stage == core.Analysis && d.StartedAt != "") || (stage == core.Development && len(d.Authors) > 0) {
		return false
	}
	if d.StageHarness[stage] != p.StageHarness[stage] {
		// A person chose the harness of this stage: the route does not override it.
		return false
	}
	for i, r := range rungs {
		if !hasAccount(agents, stage, r.Harness) {
			continue
		}
		setRung(d, stage, i+1, r)
		return true
	}
	return false
}

// setRung puts stage of d on rung n (from 1) of its route.
func setRung(d *core.Demand, stage core.Stage, n int, r core.RouteRung) {
	if d.StageHarness == nil {
		d.StageHarness = map[core.Stage]string{}
	}
	if d.StageModel == nil {
		d.StageModel = map[core.Stage]string{}
	}
	if d.RouteRung == nil {
		d.RouteRung = map[core.Stage]int{}
	}
	d.StageHarness[stage], d.RouteRung[stage] = r.Harness, n
	if r.Model != "" {
		d.StageModel[stage] = r.Model
	} else {
		delete(d.StageModel, stage)
	}
}

// routeStartedMessage is the event of a stage that started on the route of its product.
func routeStartedMessage(d core.Demand) string {
	stage := d.Stage
	n := d.RouteRung[stage]
	r := core.RouteRung{Harness: d.StageHarness[stage], Model: d.StageModel[stage]}
	return fmt.Sprintf("A etapa de %s começa no degrau %d da rota de escalonamento do produto (%s).", stageName(stage), n, core.RungText(r))
}

// rungTried reports whether harness and model r were already tried for the cause (an attempt of
// next_route that went to it).
func rungTried(r core.RouteRung, tried []core.Attempt) bool {
	for _, t := range tried {
		if t.Strategy.Action == core.ActNextRoute && t.Strategy.Harness == r.Harness && t.Strategy.Model == r.Model {
			return true
		}
	}
	return false
}

// routeOption is the change of route the stop of d may have: the next rung of the route of the stage
// after the one in force, skipping the rungs with no account with the role for their harness, the one
// the stage is already on and the ones tried for the cause; To 0 when none, with why in words.
func routeOption(d core.Demand, p core.Product, agents []core.Agent, tried []core.Attempt) core.RouteOption {
	stage := routeStage(d)
	o := core.RouteOption{Stage: stage}
	if stage == "" {
		o.Reason = "a parada não é de uma etapa de análise ou de desenvolvimento, as únicas com rota de escalonamento"
		return o
	}
	rungs := p.Routes[stage]
	name := strings.ToLower(core.StageNames[stage])
	if len(rungs) == 0 {
		o.Reason = "o produto não tem rota de escalonamento para a etapa de " + name
		return o
	}
	o.From = d.RouteRung[stage]
	current := core.RouteRung{Harness: d.StageHarness[stage], Model: d.StageModel[stage]}
	noAccount := 0
	for i := o.From; i < len(rungs); i++ {
		r := rungs[i]
		if r == current || rungTried(r, tried) {
			continue
		}
		if !hasAccount(agents, stage, r.Harness) {
			noAccount++
			continue
		}
		o.To, o.Rung = i+1, r
		return o
	}
	o.Reason = "a rota de escalonamento da etapa de " + name + " já foi toda usada"
	if noAccount > 0 {
		o.Reason += fmt.Sprintf(" (%d %s sem conta ativa com o papel para o harness)", noAccount, plural(noAccount, "degrau ficou", "degraus ficaram"))
	}
	return o
}

// AttemptsOf is the attempts per cause of the product of d, for the screens.
func (e *Engine) AttemptsOf(d core.Demand) int { return e.attemptsOf(d) }

// NextRouteOf is the change of route the demand d may have now (its stop, when stopped): the next
// rung of the route of its stage, or why none.
func (e *Engine) NextRouteOf(d core.Demand) core.RouteOption {
	var tried []core.Attempt
	if core.Stopped(d) {
		_, tried, _ = e.CauseOf(d.ID, e.currentStop(d.ID))
	}
	return routeOption(d, e.currentProduct(d), e.agentList(), tried)
}

// agentList is the accounts of the installation (nil when the store fails: no rung has an account).
func (e *Engine) agentList() []core.Agent {
	agents, _ := store.List[core.Agent](e.Store, "agent")
	return agents
}

// stopOptions are the facts of the ladder at the stop of c of d.
func (e *Engine) stopOptions(c core.CoordinationDoc, d core.Demand) core.StopOptions {
	p := e.currentProduct(d)
	s, tried, ok := e.CauseOf(d.ID, c.StopEventID)
	o := core.StopOptions{Situation: c.Situation, Attempts: core.AttemptsOf(p)}
	if ok {
		o.Occurrence, o.Tried = s.Occurrence, tried
	}
	o.GiveUp = core.GiveUpConditionsN(d, s, tried, ok, o.Attempts)
	o.Route = routeOption(d, p, e.agentList(), tried)
	// A ceiling of the full trust of the product reached leaves only the exits, like the last rung
	// (trust.go); in the other levels the ceilings do not apply.
	o.Ceiling = e.trustCeiling(d, p)
	o.Limits = core.LimitsKey(p)
	return o
}

// ladderContext is the state of the ladder of the cause for the input of the analysis of the stop of
// c (the agent's prompt and the model's brief); empty when the cause is not known.
func (e *Engine) ladderContext(c core.CoordinationDoc, d core.Demand) string {
	if !c.Situation.Coordinated() || c.Situation.HumanOnly() {
		return ""
	}
	text := e.stopOptions(c, d).LadderText()
	if text == "" {
		return ""
	}
	return "\n" + text
}

// ladderActions are the actions the coordinator may recommend at the stop of c of d (the list of the
// prompt): the ones of the situation, as the ladder leaves them.
func (e *Engine) ladderActions(c core.CoordinationDoc, d core.Demand) []string {
	if d.ScopeHold && !core.Manual(d) {
		return []string{core.ActAskPerson}
	}
	if c.Situation.HumanOnly() {
		return core.SituationActions(c.Situation)
	}
	return e.stopOptions(c, d).Actions()
}

// ladderRefusal is why the ladder refuses the recommendation of answer a at the stop of c of d; empty
// when it stands. Nothing is refused where a person only decides. A question to a person while the
// recurring cause of the stop already has one open at another demand is refused like a path already
// tried (recurringask.go).
func (e *Engine) ladderRefusal(c core.CoordinationDoc, d core.Demand, a *core.CoordinationAnswer) string {
	if d.ScopeHold && !core.Manual(d) && a != nil && a.Recommendation.Action.Action != core.ActAskPerson {
		return ErrScopeDecision.Error()
	}
	if a == nil || c.Situation.HumanOnly() {
		return ""
	}
	if reason := e.stopOptions(c, d).Refusal(a.Recommendation.Action, a.RootCause.Kind); reason != "" {
		return reason
	}
	return e.recurringAskRefusal(c, d, a)
}

// ladderRepair is the request of another path to the model whose answer the ladder refused.
func ladderRepair(reason string) string {
	return "O controlador recusou a recomendação: " + strings.TrimSuffix(reason, ".") + ". Responda de novo no mesmo formato JSON, com o mesmo diagnóstico se ele continua valendo e outra recomendação."
}

// refusedLine is the answer of a coordination whose recommendation the ladder took out, with why in a
// few words: "Sem recomendação: …; a decisão fica com uma pessoa (esta ação já foi tentada …)."
func refusedLine(reason string) string {
	text := core.RefusedText(reason)
	if !strings.Contains(reason, "já foi tentada") {
		return text
	}
	why := reason
	if i := strings.Index(why, ". "); i > 0 {
		why = why[:i]
	}
	return strings.TrimSuffix(text, ".") + " (" + strings.TrimSuffix(why, ".") + ")."
}

// ErrNoRoute: the stopped stage has no next rung to move to.
var ErrNoRoute = errors.New("não há próximo degrau na rota de escalonamento desta etapa")

// NextRoute moves the stopped authoring stage of demand id to the next rung of the route of its product
// (another harness and model), with an optional guidance (text, with its strategy) every later stage
// receives, and puts the demand back in the queue. Rungs without an account with the role for their
// harness are skipped, and so are the ones already tried for the cause of the stop. The account that
// worked on the stage is not preferred in the next draw (Choose).
func (e *Engine) NextRoute(id, text, strategy string, actor Actor) (core.Demand, error) {
	text, err := core.CleanDecisionText(text, false)
	if err != nil {
		return core.Demand{}, err
	}
	if strategy, err = core.CleanStrategy(strategy, false); err != nil {
		return core.Demand{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	stop := e.currentStop(id)
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if _, ok := e.active[id]; ok {
		return d, errors.New("aguarde o encerramento da execução atual: pause a demanda e troque a rota quando ela parar")
	}
	if d.Status == core.GivenUp {
		return d, ErrGivenUpReopen
	}
	if !Guidable(d) {
		return d, errors.New("só uma demanda parada (falha, pausada ou aguardando conta) na etapa de análise ou de desenvolvimento pode trocar de rota")
	}
	_, tried, _ := e.CauseOf(id, stop)
	o := routeOption(d, e.currentProduct(d), e.agentList(), tried)
	if o.To == 0 {
		return d, fmt.Errorf("%w: %s", ErrNoRoute, o.Reason)
	}
	stage := o.Stage
	from := "fora da rota (" + core.RungText(core.RouteRung{Harness: harnessName(d.StageHarness[stage]), Model: d.StageModel[stage]}) + ")"
	if o.From > 0 {
		from = fmt.Sprintf("do degrau %d (%s)", o.From, core.RungText(core.RouteRung{Harness: d.StageHarness[stage], Model: d.StageModel[stage]}))
	}
	setRung(&d, stage, o.To, o.Rung)
	if !stageIn(d.RouteFresh, stage) {
		d.RouteFresh = append(d.RouteFresh, stage)
	}
	by := actor.By()
	message := fmt.Sprintf("%s trocou a rota da etapa de %s %s para o degrau %d (%s) e retomou a demanda.", by, stageName(stage), from, o.To, core.RungText(o.Rung))
	if text != "" {
		d.HumanNotes = append(d.HumanNotes, core.HumanNote{By: by, At: core.Now(), Text: text})
		message += " Orientação" + strategyClause(strategy) + ": " + text
	}
	d.Status, d.Error = "queued", ""
	d.UpdatedAt = core.Now()
	if err := e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	return d, e.Store.Event(id, "route_changed", message)
}

// harnessName is the harness of a stage in words: random when none was chosen.
func harnessName(h string) string {
	if h == "" || h == "random" {
		return "qualquer harness"
	}
	return h
}

// templateValues are the fields of an authorization template (core.TemplateFields) at the stop of c
// of d: the checks that failed in the latest run, the time limit that ran out, the cycle, the stage and
// the test cases of the undecided preexisting problems. A field without a value is left out (filled as
// core.NotInformed).
func (e *Engine) templateValues(c core.CoordinationDoc, d core.Demand) map[string]string {
	v := map[string]string{
		core.FieldCycle: fmt.Sprintf("%d de %d", d.Iteration, d.Product.MaxIterations),
		core.FieldStage: stageName(d.Stage),
	}
	runs, _ := e.Store.Runs(d.ID)
	var last *core.Run
	for i := range runs {
		if last == nil || earlier(last.StartedAt, runs[i].StartedAt) {
			last = &runs[i]
		}
	}
	failed, limit := []string{}, ""
	if last != nil {
		for _, ch := range last.Checks {
			if ch.Passed || ch.Waived || ch.Skipped {
				continue
			}
			failed = append(failed, ch.Name)
			if ch.HitLimit() && limit == "" {
				for _, pc := range d.Product.Checks {
					if pc.Name == ch.Name && pc.TimeoutSeconds > 0 {
						limit = minutesText(time.Duration(pc.TimeoutSeconds) * time.Second)
					}
				}
			}
		}
	}
	if len(failed) > 0 {
		v[core.FieldCheck] = strings.Join(failed, ", ")
	}
	if limit == "" && c.Situation == core.SitStageTimeout && d.Product.StageTimeoutMinutes > 0 {
		limit = minutesText(time.Duration(d.Product.StageTimeoutMinutes) * time.Minute)
	}
	if limit != "" {
		v[core.FieldLimit] = limit
	}
	cases := []string{}
	if d.Preexisting != nil {
		for _, it := range d.Preexisting.Items {
			if it.Decision == "" {
				cases = append(cases, it.Cases...)
			}
		}
	}
	if len(cases) > 0 {
		v[core.FieldCases] = strings.Join(cases, ", ")
	}
	return v
}

// minutesText is a duration in whole minutes ("45 min"), or seconds under a minute.
func minutesText(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d s", int(d.Seconds()))
	}
	return fmt.Sprintf("%d min", int(d.Minutes()))
}

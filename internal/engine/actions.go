package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// Catalog of actions (decision 41; docs/COORDENADOR.md 6.3). Every action a person, the chat or a
// policy may take on a demand is one of these, and each maps to the function of the engine that
// already validates the state, takes the lock and writes the event. Execute is the one way in: it
// checks that the actor may take the action, runs it, records who acted and by which way in the
// events it wrote (core.Event Actor and Via) and, when the demand was at a stop with a coordination
// ready, whether the decision matched the recommendation (recordOutcome).

// Action is one action of the catalog on one demand, with its parameters.
type Action struct {
	Revision int64  `json:"revision,omitempty"`
	Kind     string `json:"action"`
	Demand   string `json:"demand_id"`
	N        int    `json:"n,omitempty"`
	// Hours are the hours of execution more of more_cycles at the cost ceiling (decision 97).
	Hours   int      `json:"hours,omitempty"`
	Text    string   `json:"text,omitempty"`
	Choices []string `json:"choices,omitempty"`
	// Product is the source to include (include_source); To, the column of a move.
	Product string `json:"product_id,omitempty"`
	To      string `json:"to,omitempty"`
	// Strategy is the strategy of a guidance (guide, more_cycles, next_route; core.Strategies);
	// empty: a person's guidance without one.
	Strategy string `json:"strategy,omitempty"`
}

// Kinds of actor.
const (
	ActorHuman       = "human"
	ActorCoordinator = "coordinator"
)

// Actor is who takes an action: a person (with the permissions of the session) or, in phase 2,
// the coordinator under a policy. Via is the way it came: the screen, the chat, a notification or
// an authorization (core.Via*).
type Actor struct {
	// admit is a controller-only durable room confirmation, never request data.
	admit       func() error
	note        *core.HumanNote
	Kind        string
	Name        string
	Via         string
	Permissions []string
	// Policy names the authorization a coordinator acts under (phase 2), AuthorizedBy the person who
	// saved it and Coordination the coordination whose recommendation it takes (policy.go).
	Policy       string
	AuthorizedBy string
	Coordination string
	// Trust is the full trust of the product the coordinator acts under instead of an authorization
	// (trust.go): the level as it was set, with who set it and when. Nil for any other actor.
	Trust *core.Trust
	// UserID is the user of the session (empty for an access key): the question of the stop
	// records who answered and whether the ladder had reached the person (questions.go).
	UserID string
	// Question is the question this action answers (POST /questions/{id}/answer): the decision
	// runs only while it is still open (the first answer is the one that counts).
	Question string
	// Conversation: the conversation answered by the model ran the action in the name of the person
	// (engine/chatmodel.go, executar_acao); Via is chat, and the events say "Ana, pela conversa".
	Conversation bool
}

// By is the author as the events write it: "Ana" from the screen, "Ana, pelo chat" from a button of
// the chat, "Ana, pela conversa" when the conversation ran it in her name (docs/COORDENADOR.md 4.1,
// rule 5), "Integração, por MCP" when an access key ran it through the endpoint MCP.
func (a Actor) By() string {
	switch a.Via {
	case core.ViaChat:
		if a.Conversation {
			return a.Name + ", pela conversa"
		}
		return a.Name + ", pelo chat"
	case core.ViaNotification:
		return a.Name + ", pela notificação"
	case core.ViaMCP:
		return a.Name + ", por MCP"
	case core.ViaAuthorization:
		if a.Trust != nil && a.Policy == "" {
			return a.Name + ", em confiança plena do produto (ligada por " + a.Trust.SetBy + ")"
		}
		return a.Name + ", com autorização de " + a.AuthorizedBy
	}
	return a.Name
}

var (
	// ErrForbidden: the actor lacks the permission the action asks of a person.
	ErrForbidden = errors.New("sem permissão para esta ação")
	// ErrUnknownAction: the action is not in the catalog.
	ErrUnknownAction = errors.New("ação fora do catálogo")
	// ErrCoordinatorActs: the coordinator acts only under an authorization, and never on a decision
	// of a person; otherwise it only recommends.
	ErrCoordinatorActs = errors.New("o coordenador só recomenda: uma pessoa aplica a ação")
)

// actionEvents are the kinds of the events each action writes, which get the actor and the way.
var actionEvents = map[string][]string{
	core.ActRecheckPrerequisites: {"prerequisites_recheck"},
	core.ActDismissPrerequisites: {"prerequisite_dismissed"},
	"accept_scope":               {"scope_accepted"},
	core.ActResume:               {"control"}, core.ActPause: {"control"}, core.ActCancel: {"control"},
	core.ActPrioritize: {"priority"}, core.ActDeprioritize: {"priority"},
	core.ActApplyLimits: {"limits"}, core.ActMoreCycles: {"cycles"}, core.ActGuide: {"guided"},
	core.ActDecidePreexisting: {"preexisting_decided"}, core.ActRefreshSources: {"sources"}, core.ActIncludeSource: {"source_included"},
	core.ActProvePreexisting: {"proof_requested"}, core.ActDecideUnverifiable: {"unverifiable_decided"},
	core.ActMove: {"moved"}, core.ActApproveProposal: {"proposal_approved", "contract_partial", "contract_answered", "rule_accepted", "preexisting_decided", "unverifiable_decided"}, core.ActReturnProposal: {"proposal_returned"},
	core.ActAcceptRule: {"rule_accepted"}, core.ActConvertRule: {"converted"}, core.ActCreateLink: {"link_created"}, core.ActSkipLink: {"link_skipped"},
	core.ActGiveUp: {"given_up"}, core.ActReopen: {"reopened"}, core.ActAskPerson: {"person_asked"},
	core.ActNextRoute: {"route_changed"},
}

// controlActions are the actions of Control, by the name the route of the panel uses.
var controlActions = map[string]string{core.ActResume: "retry", core.ActPause: "pause", core.ActCancel: "cancel", core.ActPrioritize: "prioritize", core.ActDeprioritize: "deprioritize"}

// ControlAction is the action of the catalog of a control of the panel (POST /demands/{id}/
// {retry,pause,cancel,prioritize,deprioritize}); empty for any other.
func ControlAction(control string) string {
	for k, v := range controlActions {
		if v == control {
			return k
		}
	}
	return ""
}

// Execute runs an action of the catalog as actor. A person needs the permission the route of the
// action needs; the coordinator acts only under an authorization (policy.go), checked again inside
// the decision lock right before the action, and never on a decision of a person. The errors are
// the ones of the function of the engine that runs it, as they are.
func (e *Engine) Execute(ctx context.Context, a Action, actor Actor) (core.Demand, error) {
	if a.Kind == core.ActDecidePreexisting && actor.Kind == ActorCoordinator {
		var current core.Demand
		if err := e.Store.Get("demand", a.Demand, &current); err != nil {
			return current, err
		}
		barrier := e.decisionBarrier(current.ProductID)
		barrier.RLock()
		defer barrier.RUnlock()
	}
	perm, ok := core.ActionPerm[a.Kind]
	if !ok || actionEvents[a.Kind] == nil {
		return core.Demand{}, ErrUnknownAction
	}
	if actor.Kind == ActorCoordinator {
		// The ground is an authorization or, without one, the full trust of the product (trust.go).
		if (actor.Policy == "" && (actor.Trust == nil || actor.Trust.Level != core.TrustFull)) || actor.Coordination == "" || actor.Via != core.ViaAuthorization || core.RiskOf(a.Kind) == core.RiskHuman {
			return core.Demand{}, ErrCoordinatorActs
		}
	} else if !core.Contains(actor.Permissions, perm) {
		return core.Demand{}, ErrForbidden
	}
	strategy, err := core.CleanStrategy(a.Strategy, false)
	if err != nil {
		return core.Demand{}, err
	}
	a.Strategy = ""
	if a.Kind == core.ActGuide || a.Kind == core.ActMoreCycles || a.Kind == core.ActNextRoute {
		a.Strategy = strategy
	}
	decision := core.Decision(a.Kind, a.Demand, a.N, a.Text, a.Choices)
	decision.Strategy = a.Strategy
	var d core.Demand
	err = e.Decide(a.Demand, actor, decision, func() error {
		if actor.Kind != ActorCoordinator {
			if actor.Coordination != "" {
				c, err := e.readyRecommendation(a.Demand, actor.Coordination)
				if err != nil {
					return err
				}
				var current core.Demand
				if err = e.Store.Get("demand", a.Demand, &current); err != nil {
					return err
				}
				finish, err := e.claimRecommendation(c, current)
				if err != nil {
					return err
				}
				defer finish()
			}
			return e.run(ctx, a, actor, &d)
		}
		// The authorization is checked and the action taken under policyMu: a revocation waits for
		// it, or comes first and is seen.
		e.policyMu.Lock()
		defer e.policyMu.Unlock()
		if actor.Policy == "" {
			// Full trust: every check again, from what is recorded, right before the action.
			c, p, counters, err := e.authorizeFull(a, actor)
			if err != nil {
				return err
			}
			var current core.Demand
			if err = e.Store.Get("demand", a.Demand, &current); err != nil {
				return err
			}
			finish, err := e.claimRecommendation(c, current)
			if err != nil {
				return err
			}
			defer finish()
			if err = e.run(ctx, a, actor, &d); err == nil {
				e.actedFull(c, p, counters, a)
			}
			return err
		}
		c, p, err := e.authorize(a, actor)
		if err != nil {
			return err
		}
		var current core.Demand
		if err = e.Store.Get("demand", a.Demand, &current); err != nil {
			return err
		}
		finish, err := e.claimRecommendation(c, current)
		if err != nil {
			return err
		}
		defer finish()
		if err = e.run(ctx, a, actor, &d); err == nil {
			e.actedByPolicy(c, p, a)
		}
		return err
	})
	return d, err
}

// run runs action a as actor, the result in d.
func (e *Engine) run(ctx context.Context, a Action, actor Actor, d *core.Demand) error {
	var current core.Demand
	if actor.Kind == ActorCoordinator && e.Store.Get("demand", a.Demand, &current) == nil && core.CostStopped(current) && !core.Contains([]string{core.ActAskPerson, core.ActPrioritize, core.ActDeprioritize}, a.Kind) {
		// Only a person extends the cost ceiling or ends the demand (decision 97), at any trust.
		return notAuthorized{ErrCostCoordinator.Error()}
	}
	if e.Store.Get("demand", a.Demand, &current) == nil && core.PrerequisitesOpen(current) && a.Kind == core.ActMoreCycles {
		return ErrPrerequisiteNotReady
	}
	if e.Store.Get("demand", a.Demand, &current) == nil && core.PrerequisitesOpen(current) && current.Prerequisites.State != "checking" && !core.Contains([]string{core.ActRecheckPrerequisites, core.ActReopen, core.ActCancel, core.ActGiveUp, core.ActPrioritize, core.ActDeprioritize, core.ActMove}, a.Kind) {
		return ErrNoPrerequisites
	}
	if e.Store.Get("demand", a.Demand, &current) == nil && current.ScopeHold && !core.Manual(current) && !core.Contains([]string{core.ActCancel, core.ActMove, core.ActGiveUp, core.ActReopen, core.ActAskPerson, core.ActPrioritize, core.ActDeprioritize}, a.Kind) {
		return ErrScopeDecision
	}
	{
		var err error
		by := actor.By()
		switch a.Kind {
		case core.ActRecheckPrerequisites:
			*d, err = e.RecheckPrerequisites(a.Demand, a.Revision, a.Text, by)
		case core.ActResume, core.ActPause, core.ActCancel, core.ActPrioritize, core.ActDeprioritize:
			if err = e.Control(a.Demand, controlActions[a.Kind], by); err == nil {
				err = e.Store.Get("demand", a.Demand, d)
			}
		case core.ActApplyLimits:
			*d, err = e.ApplyLimits(a.Demand, by)
		case core.ActMoreCycles:
			*d, err = e.moreCycles(a.Demand, a.N, a.Hours, a.Text, a.Strategy, by)
		case core.ActGuide:
			*d, err = e.guideNote(a.Demand, a.Text, a.Strategy, by, actor.note, actor.Kind != ActorCoordinator)
		case core.ActNextRoute:
			*d, err = e.NextRoute(a.Demand, a.Text, a.Strategy, actor)
		case core.ActDecidePreexisting:
			*d, err = e.DecidePreexisting(a.Demand, a.Choices, a.Text, by)
		case core.ActDecideUnverifiable:
			*d, err = e.DecideUnverifiable(a.Demand, a.Choices, a.Text, by)
		case core.ActRefreshSources:
			*d, err = e.RefreshSources(ctx, a.Demand, by)
		case core.ActIncludeSource:
			*d, err = e.IncludeSource(ctx, a.Demand, a.Product, by)
		case core.ActMove:
			*d, err = e.Move(a.Demand, a.To, a.Text, by)
		case core.ActProvePreexisting:
			*d, err = e.RequestProof(a.Demand, a.N, by)
		case core.ActGiveUp:
			*d, err = e.GiveUp(ctx, a.Demand, a.Text, actor)
		case core.ActReopen:
			*d, err = e.Reopen(a.Demand, a.Text, by)
		case core.ActAskPerson:
			*d, err = e.AskPerson(a.Demand, a.Text, actor)
		default:
			// The decisions of a person only (proposal, rule, link) keep their own routes, which
			// call Decide around them.
			err = ErrUnknownAction
		}
		return err
	}
}

// Decide runs a decision of actor on the demand id (run) and, once it succeeded, records who
// took it and by which way in the events it wrote and, when the demand was at a stop with a ready
// coordination, the outcome of that coordination; on a stopped demand, the attempt against its stop in
// the ledger of the causes (attempts.go). The routes of the decisions of a person only
// (proposal, business rule, linked demand) call it around their function; Execute, around every
// other.
func (e *Engine) Decide(id string, actor Actor, act core.CoordAction, run func() error) error {
	// The decisions of one demand go one at a time, whatever the way: the first answer to its
	// question is the one that counts, and the second finds the question answered (questions.go).
	unlock := e.deciding(id)
	defer unlock()
	if actor.admit != nil {
		if err := actor.admit(); err != nil {
			return err
		}
	}
	q, asked := e.openQuestion(id)
	if actor.Question != "" && (!asked || q.ID != actor.Question) {
		return e.questionClosed(actor.Question)
	}
	before, _ := e.Store.LastEventID(id)
	var d core.Demand
	ready, hasReady := core.CoordinationDoc{}, false
	// The stop this decision answers, for the ledger of attempts (attempts.go): it exists before the
	// action runs, so a rebuild never takes the events of this action for an old attempt.
	var stop int64
	if e.Store.Get("demand", id, &d) == nil {
		if c, ok := e.CurrentCoordination(d); ok && c.Status == core.CoordDone {
			ready, hasReady = c, true
		}
		if core.Stopped(d) && act.Action != core.ActPrioritize && act.Action != core.ActDeprioritize {
			stop = e.currentStop(id)
			e.ensureLedger(id)
		}
		// Reopening a demand given up answers the stop it was given up at (giveup.go): when the same
		// cause stops it again, the reopening is one more attempt after which it came back.
		if d.Status == core.GivenUp && act.Action == core.ActReopen && d.GivenUp != nil {
			stop = d.GivenUp.StopEventID
			e.ensureLedger(id)
		}
	}
	if err := run(); err != nil {
		// A demand given up says so: it is reopened, not guided nor resumed.
		if errors.Is(err, ErrGivenUpReopen) {
			return err
		}
		if !asked {
			// Someone else answered the stop a moment ago: say who, not the state error.
			if late := e.answeredMeanwhile(id); late != nil {
				return late
			}
		}
		return err
	}
	if kinds := actionEvents[act.Action]; len(kinds) > 0 && actor.Via != "" {
		e.Store.MarkEvents(id, before, kinds, actor.Name, actor.Via)
	}
	if stop > 0 {
		e.recordAttempt(id, stop, actor, act)
	}
	// A proof does not decide the stop: the decision is still to be taken, with it.
	// Nor does a reopening: the stop was decided by the give-up (giveup.go).
	if hasReady && act.Action != core.ActProvePreexisting && act.Action != core.ActReopen {
		e.recordOutcome(ready.ID, actor, act, false, "", "")
	}
	if asked {
		e.answered(q.ID, actor, act)
	}
	// A person acted on the demand: the deadline of its wait counts again when it still waits at the
	// same stop (waitdeadline.go).
	if stop > 0 && actor.Kind != ActorCoordinator {
		e.deadlineTouched(id, stop)
	}
	return nil
}

var (
	// ErrNoRecommendation: the demand has no ready coordination with a recommendation for its stop.
	ErrNoRecommendation = errors.New("não há recomendação do coordenador pronta para esta parada")
	// ErrStaleRecommendation: the recommendation shown is not the one of the stop of now.
	ErrStaleRecommendation = errors.New("a recomendação mudou: a parada não é mais a mesma; leia a demanda de novo")
	// ErrNotSafe: only an action of the class safe is applied by a click; the others are decided
	// in the decision of the stop.
	ErrNotSafe = errors.New("esta recomendação pede o julgamento de quem decide: escolha a opção na decisão da parada")
)

// readyRecommendation is the ready coordination of the stop of the demand with a recommendation;
// coordID, when given, must be it.
func (e *Engine) readyRecommendation(id, coordID string) (core.CoordinationDoc, error) {
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return core.CoordinationDoc{}, err
	}
	c, ok := e.CurrentCoordination(d)
	if !ok || c.Status != core.CoordDone || !recommends(c) {
		return c, ErrNoRecommendation
	}
	if coordID != "" && coordID != c.ID {
		return c, ErrStaleRecommendation
	}
	if _, err := e.recommendationFactBoundary(c, d); err != nil {
		if errors.Is(err, errFactOverflow) {
			return c, err
		}
		return c, ErrStaleRecommendation
	}
	return c, nil
}

// ApplyRecommendation applies, as a person, the recommendation of the ready coordination coordID
// of the demand: only an action of the class safe, with the permission the action asks of a
// person (Execute).
func (e *Engine) ApplyRecommendation(ctx context.Context, id, coordID string, actor Actor) (core.Demand, error) {
	return e.takeRecommendation(ctx, id, coordID, actor, false)
}

// AcceptRecommendation applies, as a person, the recommendation of the ready coordination coordID
// of the demand as it was recommended, also one of the class judgment (the orientation, the cycles
// and the choices the coordinator wrote): the person read them in the confirmation that names each
// one (Coordenador, Recomendações, "Aceitar"). A decision of a person only is never recommended,
// so never accepted. The coordination must be named: what was read is what is applied.
func (e *Engine) AcceptRecommendation(ctx context.Context, id, coordID string, actor Actor) (core.Demand, error) {
	if coordID == "" {
		return core.Demand{}, ErrStaleRecommendation
	}
	return e.takeRecommendation(ctx, id, coordID, actor, true)
}

func (e *Engine) takeRecommendation(ctx context.Context, id, coordID string, actor Actor, judgment bool) (core.Demand, error) {
	c, err := e.readyRecommendation(id, coordID)
	if err != nil {
		return core.Demand{}, err
	}
	rec := c.Answer.Recommendation.Action
	if risk := core.RiskOf(rec.Action); risk != core.RiskSafe && !(judgment && risk == core.RiskJudgment) {
		return core.Demand{}, ErrNotSafe
	}
	actor.Coordination = c.ID
	return e.Execute(ctx, Action{Kind: rec.Action, Demand: id, N: rec.N, Text: rec.Text, Choices: rec.Choices, Strategy: rec.Strategy}, actor)
}

// DeclineRecommendation records that the person did not apply the recommendation ("Não aplicar"),
// with an optional reason. Nothing else changes: the decision of the stop stays open. It needs
// the permission the recommended action asks of a person.
func (e *Engine) DeclineRecommendation(id, coordID, reason string, actor Actor) error {
	return e.DeclineSuggesting(id, coordID, reason, "", actor)
}

// ErrNotSuggestible: the action named in place of the recommendation is not another action the
// coordinator may recommend in the situation of the stop.
var ErrNotSuggestible = errors.New("a ação sugerida não é outra ação possível nesta situação")

// DeclineSuggesting is DeclineRecommendation naming the action the coordinator should have
// recommended (suggested; empty: none): another action of the situation of the stop. It is only
// recorded, in the outcome and in the history, which the next coordination of the demand reads;
// what holds for other demands is an authorization, saved by a person.
func (e *Engine) DeclineSuggesting(id, coordID, reason, suggested string, actor Actor) error {
	c, err := e.readyRecommendation(id, coordID)
	if err != nil {
		return err
	}
	rec := c.Answer.Recommendation.Action.Action
	if !core.Contains(actor.Permissions, core.ActionPerm[rec]) {
		return ErrForbidden
	}
	if suggested != "" && (suggested == rec || suggested == core.ActNone || !core.Contains(core.SituationActions(c.Situation), suggested)) {
		return ErrNotSuggestible
	}
	reason, err = core.CleanDecisionText(reason, false)
	if err != nil {
		return err
	}
	e.recordOutcome(c.ID, actor, core.CoordAction{}, true, reason, suggested)
	return nil
}

// recordOutcome records on a ready coordination what the person did with its stop: the action
// taken (declined: "Não aplicar", with its reason) and whether it matched the recommendation, with
// an event that the timeline shows under the line of the coordination. suggested is the action a
// person who declined named in its place.
func (e *Engine) recordOutcome(id string, actor Actor, act core.CoordAction, declined bool, reason, suggested string) {
	e.coordMu.Lock()
	defer e.coordMu.Unlock()
	var c core.CoordinationDoc
	if e.Store.Get(core.CoordinationKind, id, &c) != nil || c.Status != core.CoordDone || c.Answer == nil {
		return
	}
	o := c.Outcome
	if o == nil {
		o = &core.CoordinationOutcome{}
	}
	o.DecidedBy, o.Via, o.DecidedAt = actor.Name, actor.Via, core.Now()
	if actor.Kind == ActorCoordinator {
		o.AppliedByPolicy = actor.Policy
		if actor.Policy == "" && actor.Trust != nil {
			o.AppliedByTrust = actor.Trust.SetBy
			if o.AppliedByTrust == "" {
				o.AppliedByTrust = "uma pessoa"
			}
		}
	}
	rec := c.Answer.Recommendation.Action
	rc := recommends(c)
	if declined {
		o.Declined, o.Reason, o.Suggested, o.Action = true, reason, suggested, core.CoordAction{}
		agreed := false
		o.Agreed = &agreed
	} else {
		o.Action, o.Agreed = act, nil
		if rc {
			agreed := core.Agrees(rec, act)
			o.Agreed = &agreed
		}
	}
	c.Outcome = o
	if err := e.Store.Put(core.CoordinationKind, c.ID, c); err != nil {
		return
	}
	if !rc || actor.Kind == ActorCoordinator {
		// The coordinator's own action is in its event coordinated (policy.go).
		return
	}
	var d core.Demand
	e.Store.Get("demand", c.DemandID, &d)
	text := e.recommendation(c, d)
	var message string
	switch {
	case declined && reason != "":
		message = fmt.Sprintf("%s não aplicou a recomendação do coordenador: “%s”.", actor.By(), reason)
	case declined:
		message = actor.By() + " não aplicou a recomendação do coordenador."
	case *o.Agreed:
		message = actor.By() + " seguiu a recomendação do coordenador."
	default:
		message = fmt.Sprintf("%s decidiu diferente da recomendação do coordenador, que era: %s.", actor.By(), lowerFirst(text))
	}
	if declined && suggested != "" {
		message += " Sugeriu no lugar: " + core.PlainAction(suggested) + "."
	}
	before, _ := e.Store.LastEventID(c.DemandID)
	e.Store.Event(c.DemandID, "coordination_outcome", message)
	if actor.Via != "" {
		e.Store.MarkEvents(c.DemandID, before, []string{"coordination_outcome"}, actor.Name, actor.Via)
	}
}

// recommends reports whether a done coordination recommends an action: not in a situation of a
// person only, not none, not one an authorization of mode never took out and not one the ladder of
// the cause refused (ladder.go).
func recommends(c core.CoordinationDoc) bool {
	return c.Answer != nil && !c.Situation.HumanOnly() && c.Answer.Recommendation.Action.Action != core.ActNone && c.Suppressed == "" && c.Refused == ""
}

// lowerFirst is a sentence that goes on after a colon.
func lowerFirst(s string) string {
	if s == "" {
		return "outra ação"
	}
	r := []rune(s)
	return strings.ToLower(string(r[0])) + string(r[1:])
}

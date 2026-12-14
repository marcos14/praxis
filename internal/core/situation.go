package core

import "strings"

// Situations and actions of the coordinator (decision 41, phase 1; docs/COORDENADOR.md 6.2 and
// 6.3). Every stop that calls a human is classified, by code and never by the model, in one
// situation; the coordinator argues inside it and may only recommend an action that the
// situation allows. Each action has a risk class, which tells the panel how to offer it: safe
// (a button applies it), judgment (the person marks the recommended option) or human (nothing
// is recommended). The panel receives the class and the phrases ready; it derives nothing.

// Coordination is the read-only run that diagnoses a stop (engine/coordinator.go). It is no
// stage of a demand: it never enters AgentStages, and an account takes it only with this role.
const Coordination Stage = "coordination"

// IsRole reports whether s is a role an account may have: a stage of the demands, the
// coordination or the chat (chat.go).
func IsRole(s Stage) bool { return IsStage(s) || s == Coordination || s == Chat }

type Situation string

const (
	SitUsageLimit       Situation = "usage_limit"        // account without use left (phase 0 solves it)
	SitCredential       Situation = "credential_invalid" // credential refused (phase 0 solves it)
	SitInfra            Situation = "infra_failure"      // harness died on the network or the provider (phase 0 repeats it once)
	SitStageTimeout     Situation = "stage_timeout"      // time limit of the stage
	SitCheckTimeout     Situation = "check_timeout"      // time limit of a check
	SitCycleLimit       Situation = "cycle_limit"        // cycle limit or impasse
	SitPreexisting      Situation = "preexisting"        // preexisting_pending
	SitUnverifiable     Situation = "unverifiable"       // unverifiable_pending
	SitReportRejected   Situation = "report_rejected"    // report invalid or refused
	SitNotProven        Situation = "not_proven"         // the agent did not prove the delivery
	SitTargetConflict   Situation = "target_conflict"    // conflict with the target branch
	SitAwaitingApproval Situation = "awaiting_approval"  // human only
	SitRuleBlocked      Situation = "rule_blocked"       // human only
	SitLinkPending      Situation = "link_pending"       // human only
	SitOther            Situation = "other"
	SitPrerequisites    Situation = "prerequisites"
)

// Actions of the catalog (engine/actions.go). The coordinator recommends only those its
// situation allows; a person runs any of them with the permission of its route.
const (
	ActNone              = "none"
	ActResume            = "resume"
	ActPause             = "pause"
	ActApplyLimits       = "apply_limits"
	ActMoreCycles        = "more_cycles"
	ActGuide             = "guide"
	ActDecidePreexisting = "decide_preexisting"
	ActProvePreexisting  = "prove_preexisting"
	ActRefreshSources    = "refresh_sources"
	ActIncludeSource     = "include_source"
	ActPrioritize        = "prioritize"
	ActDeprioritize      = "deprioritize"
	ActCancel            = "cancel"
	ActMove              = "move"
	// The decisions that only a person takes: never recommended, never by a policy.
	ActApproveProposal = "approve_proposal"
	ActReturnProposal  = "return_proposal"
	ActAcceptRule      = "accept_rule"
	ActConvertRule     = "convert_rule"
	ActCreateLink      = "create_link"
	ActSkipLink        = "skip_link"
)

// ActDecideUnverifiable decides the criteria a stage cannot verify here (unverifiable.go).
const ActDecideUnverifiable = "decide_unverifiable"

// The two exits of a stop that no action of its situation solves (giveup.go;
// docs/COORDENADOR-ATIVO.md 3.6 and 3.7): ask one objective question to a person, and give the demand
// up with a report. Reopening a demand given up is a decision of a person only.
const (
	ActAskPerson = "ask_person"
	ActGiveUp    = "give_up"
	ActReopen    = "reopen"
)

// ActNextRoute moves the stopped authoring stage to the next rung of the escalation route of the
// product (another harness and model; ladder.go) and resumes the demand, with an optional guidance.
const ActNextRoute = "next_route"

// Risk classes (docs/COORDENADOR.md 4.1).
const (
	RiskSafe     = "safe"
	RiskJudgment = "judgment"
	RiskHuman    = "human"
)

// ActionRisk is the class of each action a coordinator may recommend. An action outside it is
// of a person only (RiskHuman).
var ActionRisk = map[string]string{
	ActApplyLimits: RiskSafe, ActResume: RiskSafe, ActRefreshSources: RiskSafe, ActPause: RiskSafe,
	ActDecidePreexisting: RiskJudgment, ActMoreCycles: RiskJudgment, ActGuide: RiskJudgment, ActProvePreexisting: RiskJudgment, ActIncludeSource: RiskJudgment,
	ActDecideUnverifiable: RiskJudgment, ActAskPerson: RiskSafe, ActGiveUp: RiskJudgment, ActNextRoute: RiskSafe,
}

// RiskOf is the class of an action; none and the decisions of a person are human.
func RiskOf(action string) string {
	if r := ActionRisk[action]; r != "" {
		return r
	}
	return RiskHuman
}

// ActionPerm is the permission a person needs for each action: the one of its route.
var ActionPerm = map[string]string{
	ActRecheckPrerequisites: PermDemandsOperate,
	ActResume:               PermDemandsOperate, ActPause: PermDemandsOperate, ActApplyLimits: PermDemandsOperate, ActMoreCycles: PermDemandsOperate,
	ActProvePreexisting: PermDemandsOperate, ActRefreshSources: PermDemandsOperate, ActIncludeSource: PermDemandsOperate,
	ActPrioritize: PermDemandsOperate, ActDeprioritize: PermDemandsOperate, ActCancel: PermDemandsOperate,
	ActGuide: PermDemandsDecide, ActDecidePreexisting: PermDemandsDecide, ActMove: PermDemandsDecide,
	ActApproveProposal: PermDemandsDecide, ActReturnProposal: PermDemandsDecide, ActAcceptRule: PermDemandsDecide,
	ActConvertRule: PermDemandsDecide, ActCreateLink: PermDemandsDecide, ActSkipLink: PermDemandsDecide,
	ActDecideUnverifiable: PermDemandsDecide,
	// Giving up asks what cancelling asks; asking a person, what conducting a demand asks; reopening a
	// demand given up, what deciding a stop asks.
	ActGiveUp: PermDemandsOperate, ActAskPerson: PermDemandsOperate, ActReopen: PermDemandsDecide,
	// Changing the route asks what guiding asks.
	ActNextRoute: PermDemandsDecide,
}

// situationActions are the actions the coordinator may recommend in each situation, besides
// none (docs/COORDENADOR.md 6.2). Pausing is in the catalog but in no stop: the engine pauses only
// a demand in the queue or running. Proving a preexisting problem is of phase 2, and including a
// source needs a product the schema of the answer does not carry. A situation without an entry
// is answered with none only.
// Changing the route (next_route) is in the situations an authoring stage may stop in; the controller
// offers it only when the stage has a next rung (engine/ladder.go).
var situationActions = map[Situation][]string{
	SitStageTimeout:   {ActApplyLimits, ActResume, ActGuide, ActNextRoute},
	SitCheckTimeout:   {ActResume, ActGuide, ActApplyLimits, ActNextRoute},
	SitCycleLimit:     {ActMoreCycles},
	SitPreexisting:    {ActDecidePreexisting, ActProvePreexisting},
	SitUnverifiable:   {ActDecideUnverifiable},
	SitReportRejected: {ActResume, ActGuide, ActNextRoute},
	SitNotProven:      {ActResume, ActGuide, ActNextRoute},
	SitInfra:          {ActResume, ActGuide},
	SitOther:          {ActResume, ActGuide, ActRefreshSources, ActNextRoute},
}

// exitActions are the exits possible in every coordinated situation that is not of a person only,
// after the actions of the situation: asking a person, and giving up when the conditions of
// GiveUpConditions hold (checked by the controller, never by the word of the model).
var exitActions = []string{ActAskPerson, ActGiveUp}

// offered are the actions the coordinator may recommend in s, besides none.
func offered(s Situation) []string {
	out := append([]string{}, situationActions[s]...)
	if s.Coordinated() && !s.HumanOnly() {
		out = append(out, exitActions...)
	}
	return out
}

// SituationActions are the actions possible in s, none last.
func SituationActions(s Situation) []string {
	return append(offered(s), ActNone)
}

// HumanOnly reports a situation in which the coordinator only summarizes: a person decides.
func (s Situation) HumanOnly() bool {
	return s == SitAwaitingApproval || s == SitRuleBlocked || s == SitLinkPending || s == SitPrerequisites
}

// Coordinated reports whether a stop in s calls the coordinator: phase 0 already settles an
// account without use left and a refused credential, with no human.
func (s Situation) Coordinated() bool { return s != SitUsageLimit && s != SitCredential && s != "" }

// Classify gives the situation of a stopped demand from its status and the error that stopped
// it (lastErr, or the error of lastRun when empty). It reads the texts the engine and the runner
// write (runner/limit.go, engine.go); a stop it cannot tell is other.
func Classify(d Demand, lastErr string, lastRun *Run) Situation {
	if d.Status == PrerequisitesPending {
		return SitPrerequisites
	}
	switch d.Status {
	case AwaitingApproval:
		return SitAwaitingApproval
	case RuleBlocked:
		return SitRuleBlocked
	case LinkPending:
		return SitLinkPending
	case PreexistingPending:
		return SitPreexisting
	case UnverifiablePending:
		return SitUnverifiable
	}
	if CycleLimitReached(d) {
		return SitCycleLimit
	}
	text := lastErr
	if text == "" {
		text = d.Error
	}
	if text == "" && lastRun != nil {
		text = lastRun.Error
	}
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(lower, "limite de tempo da verificação"):
		return SitCheckTimeout
	case strings.Contains(lower, "limite de tempo de verificações"):
		return SitCheckTimeout
	case strings.Contains(lower, "limite de tempo da etapa"), strings.Contains(lower, "limite de tempo de execução"), strings.Contains(lower, "limite de tempo de preparação"), strings.Contains(lower, "limite de tempo de coleta"):
		return SitStageTimeout
	case strings.Contains(lower, "não conseguiu comprovar a entrega"):
		return SitNotProven
	case strings.Contains(lower, "parecer inválido") || strings.Contains(lower, "parecer ausente"):
		return SitReportRejected
	case strings.Contains(lower, "marcadores de conflito") || strings.Contains(lower, "conflito com a branch de destino"):
		return SitTargetConflict
	case accountText(lower, usageWords):
		return SitUsageLimit
	case accountText(lower, credentialWords):
		return SitCredential
	case strings.Contains(lower, "terminou com erro"):
		// The harness died: phase 0 tries once more by itself, so a person sees it the second time.
		return SitInfra
	case strings.Contains(lower, "ambiente de execução indisponível"), strings.Contains(lower, "vm travada"):
		return SitInfra
	}
	return SitOther
}

// The words of a usage limit and of a refused credential, the ones the detection of phase 0
// (engine/accounts.go) starts from. A stop with them is rare (the stage goes to another account),
// but it is never coordinated.
var (
	usageWords      = []string{"usage limit", "usage_limit_reached", "hit your limit", "hit your usage limit", "rate limit", "rate_limit", "insufficient_quota", "quota exceeded", "hour limit reached", "weekly limit reached"}
	credentialWords = []string{"invalidated oauth token", "oauth token has expired", "invalid api key", "invalid x-api-key", "invalid_api_key", "authentication_error", "unexpected status 401", "api error: 401"}
)

func accountText(lower string, words []string) bool {
	for _, w := range words {
		if strings.Contains(lower, w) {
			return true
		}
	}
	return false
}

// StopKinds are the kinds of the events of a stop that calls the coordinator (docs/COORDENADOR.md
// 7.2): a failure, the cycle limit, the impasse and the waits of a person.
var StopKinds = []string{PrerequisitesPending, "error", "cycle_limit", "impasse", AwaitingApproval, RuleBlocked, LinkPending, PreexistingPending, UnverifiablePending}

// StoppedStatuses are the statuses a stop event leaves (Stopped).
var StoppedStatuses = []string{PrerequisitesPending, "failed", AwaitingApproval, RuleBlocked, LinkPending, PreexistingPending, UnverifiablePending}

// Stopped reports a demand in a stop the coordinator diagnoses: the status a stop event leaves.
func Stopped(d Demand) bool {
	return Contains(StoppedStatuses, d.Status)
}

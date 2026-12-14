package core

import (
	"errors"
	"fmt"
	"strings"
)

// Coordination of a stop (decision 41, phase 1; docs/COORDENADOR.md 7). When a demand stops for a
// person, a read-only agent reads its dossier and answers, in the schema of runner.
// CoordinationSchema, what happened, how it relates to the stops before it and which action of
// its situation it recommends. In shadow mode nothing is applied by the coordinator: the person
// still decides, and the controller records whether the decision matched the recommendation.

// CoordinationKind is the kind of the documents of the coordinations.
const CoordinationKind = "coordination"

// Statuses of a coordination.
const (
	CoordQueued     = "queued"     // waits for an account and a place
	CoordRunning    = "running"    // an agent reads the dossier
	CoordDone       = "done"       // the answer is valid and recorded
	CoordFailed     = "failed"     // no answer: the stop stays with the person, as before
	CoordSuperseded = "superseded" // a new stop (or its end) came first
)

// CoordNoAccount is in the error of a coordination that failed without a run because no account with
// the role coordination became free before the deadline of the queue. Only the versions before the
// durable queue (decision 55) wrote it: a queued coordination now waits for an account as long as
// its stop lasts. Such a failure is no analysis of the stop: the reconciler (engine/health.go) opens
// another (store.StopsWithoutCoordination).
const CoordNoAccount = "nenhuma conta com o papel de coordenação ficou livre"

// CoordAction is an action of the catalog as the coordinator recommends it and as Execute runs it.
type CoordAction struct {
	Action   string   `json:"action"`
	DemandID string   `json:"demand_id"`
	N        int      `json:"n"`
	Text     string   `json:"text"`
	Choices  []string `json:"choices"`
	// Strategy is the strategy of a guidance (Strategies) in guide, more_cycles and next_route:
	// required of the coordinator in guide and more_cycles; a person's may be empty (other). Empty in
	// every other action and in an answer saved before it.
	Strategy string `json:"strategy,omitempty"`
}

type RootCause struct {
	Kind        string   `json:"kind"`
	Explanation string   `json:"explanation"`
	Evidence    []string `json:"evidence"`
}

type Recommendation struct {
	Action   CoordAction `json:"action"`
	Why      string      `json:"why"`
	Expected string      `json:"expected"`
	Risk     string      `json:"risk"`
}

// Discarded is an action the coordinator considered and left out, with why.
type Discarded struct {
	Action string `json:"action"`
	WhyNot string `json:"why_not"`
}

// CoordinationAnswer is the answer of the agent (docs/COORDENADOR.md 7.3). PlatformIssue is
// required in the schema, empty when there is none: every property is required in the strict
// schemas of the harnesses.
type CoordinationAnswer struct {
	Situation      Situation      `json:"situation"`
	Diagnosis      string         `json:"diagnosis"`
	History        string         `json:"history"`
	RootCause      RootCause      `json:"root_cause"`
	Recommendation Recommendation `json:"recommendation"`
	Alternatives   []Discarded    `json:"alternatives"`
	Confidence     string         `json:"confidence"`
	AskHuman       string         `json:"ask_human"`
	PlatformIssue  string         `json:"platform_issue"`
	// RegistryProposal is the proposal of a change of the registration of the product an agent attached
	// to its answer (null: none): it only creates a proposal a person applies (engine/registry.go). The
	// model proposes through its tool instead.
	RegistryProposal *RegistryProposalInput `json:"registry_proposal,omitempty"`
	// Findings are the findings of the report that carried the answer, kept in the document
	// (CoordinationDoc.Findings), never part of the answer itself.
	Findings []string `json:"-"`
}

// CoordinationOutcome is what the person did with the stop after the coordination was ready.
type CoordinationOutcome struct {
	DecidedBy string      `json:"decided_by"`
	Via       string      `json:"via"`
	DecidedAt string      `json:"decided_at"`
	Action    CoordAction `json:"action"`
	// Agreed: the decision matched the recommendation (the same action; in decide_preexisting the
	// same choices; in more_cycles any n). Nil in a situation of a person only, where nothing is
	// recommended.
	Agreed *bool `json:"agreed,omitempty"`
	// Declined: the person said "Não aplicar", with an optional reason. A decision after it is
	// recorded over it and keeps the refusal.
	Declined bool   `json:"declined,omitempty"`
	Reason   string `json:"reason,omitempty"`
	// AppliedByPolicy names the policy that applied it (phase 2); empty when a person did.
	// AppliedByTrust is who set the full trust of the product the coordinator applied it under
	// (trust.go); empty when a person or an authorization did.
	AppliedByPolicy string `json:"applied_by_policy"`
	AppliedByTrust  string `json:"applied_by_trust,omitempty"`
	// Never names the rule of mode never a person saved with "Não aplicar".
	Never string `json:"never,omitempty"`
	// Suggested is the action the person who declined said the coordinator should have recommended
	// (Coordenador, Recomendações, "Rejeitar e sugerir outra ação"); empty when none was named.
	Suggested string `json:"suggested,omitempty"`
}

// ByCoordinator reports an outcome the coordinator applied by itself: under an authorization or under
// the full trust of the product.
func (o CoordinationOutcome) ByCoordinator() bool {
	return o.AppliedByPolicy != "" || o.AppliedByTrust != ""
}

// HeldNotice is the notice of a stop kept until its coordination ends, so it goes with the
// recommendation in one line (engine/coordinator.go). Sent or given up, it is cleared.
type HeldNotice struct {
	// Since preserves the original notice deadline when a new fact replaces the
	// queued diagnosis. Empty on older records: the coordination's creation.
	Since  string `json:"since,omitempty"`
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
}

// Autonomy is the action by itself of a coordination: the rule that matched when the answer came,
// and how it ended.
type Autonomy struct {
	PolicyID string `json:"policy_id"`
	Status   string `json:"status"` // pending, acted, skipped
	Reason   string `json:"reason,omitempty"`
	At       string `json:"at,omitempty"`
	// Trust is TrustFull when the ground is the full trust of the product (trust.go) instead of an
	// authorization (PolicyID empty), with who set it and when (TrustBy, TrustAt): the action runs only
	// while the level is still the one set then. Ground is the ground in words and Counters the counters
	// of the ceilings when the coordinator acted.
	Trust    string         `json:"trust,omitempty"`
	TrustBy  string         `json:"trust_by,omitempty"`
	TrustAt  string         `json:"trust_at,omitempty"`
	Ground   string         `json:"ground,omitempty"`
	Counters *TrustCounters `json:"counters,omitempty"`
	// Reevaluation is the derived event (reevaluation.go) that decided this again after the answer: an
	// authorization, the level of trust or the registration changed. Empty: decided when it arrived.
	Reevaluation string `json:"reevaluation,omitempty"`
}

// Statuses of an Autonomy.
const (
	AutonomyPending = "pending"
	AutonomyActed   = "acted"
	AutonomySkipped = "skipped"
)

// CoordinationDoc is the document of one coordination, tied to the demand and to the event of
// its stop (docs/COORDENADOR.md 7.6).
type CoordinationDoc struct {
	// Reevaluation ties this fresh analysis to a fact. Admission is reserved under
	// the normal coordinator ceilings before spending on an account or model.
	Reevaluation       string    `json:"reevaluation,omitempty"`
	AdmittedAt         string    `json:"admitted_at,omitempty"`
	InvalidatedBy      string    `json:"invalidated_by,omitempty"`
	ActionClaim        string    `json:"action_claim,omitempty"`
	ActionStartedAt    string    `json:"action_started_at,omitempty"`
	ActionFinishedAt   string    `json:"action_finished_at,omitempty"`
	ActionFactBoundary int64     `json:"action_fact_boundary,omitempty"`
	ID                 string    `json:"id"`
	DemandID           string    `json:"demand_id"`
	StopEventID        int64     `json:"stop_event_id"`
	StopKind           string    `json:"stop_kind"`
	Situation          Situation `json:"situation"`
	// Pending is how many preexisting problems waited for a decision at the stop: the choices of
	// a recommendation must be as many.
	Pending  int                 `json:"pending,omitempty"`
	RunID    string              `json:"run_id,omitempty"`
	AgentID  string              `json:"agent_id,omitempty"`
	Status   string              `json:"status"`
	Error    string              `json:"error,omitempty"`
	Answer   *CoordinationAnswer `json:"answer,omitempty"`
	Findings []string            `json:"findings,omitempty"` // of the report: the points of attention of a summary
	// Text is the recommendation in one sentence as it was when the coordination answered: applying
	// the limits changes what it would say later.
	Text    string               `json:"text,omitempty"`
	Outcome *CoordinationOutcome `json:"outcome,omitempty"`
	Notice  *HeldNotice          `json:"notice,omitempty"`
	// Waited: the stop already waited when a person asked for its analysis (engine/waiting.go),
	// AskedBy. Many are asked at once, so a stop that has just happened goes before it.
	Waited  bool   `json:"waited,omitempty"`
	AskedBy string `json:"asked_by,omitempty"`
	// The durable queue (engine/coordinator.go): a queued coordination waits for an account as long as
	// its stop lasts. Tries counts the runs that failed for a reason that may pass (the harness ended
	// with an error, the run ran out of its time, the answer broke the rules), Failures keeps why each
	// one failed, and NotBefore is the moment the next run may start (empty: at once). An account
	// without use left or with a refused credential is no try.
	Tries     int            `json:"tries,omitempty"`
	Failures  []CoordFailure `json:"failures,omitempty"`
	NotBefore string         `json:"not_before,omitempty"`
	// Rule names the rule that answered the stop without a model and without an account (RuleProof);
	// empty when an agent answered.
	Rule string `json:"rule,omitempty"`
	// Answerer is who answered (AnswererModel or AnswererAgent); empty in an answer by rule, before
	// the answer, and in the coordinations answered before it existed (an agent). ModelRun is the use
	// of the model in its latest analysis of this stop (engine/coordmodel.go): which model, the
	// providers that answered, the requests, the calls of tools, the tokens, the cost and the time.
	// ToAgent is why the model did not answer and the analysis went to an agent account; while it is
	// set and an account with the role exists, the next run of this coordination is an agent's.
	Answerer string         `json:"answerer,omitempty"`
	ModelRun *CoordModelRun `json:"model_run,omitempty"`
	ToAgent  string         `json:"to_agent,omitempty"`
	// Code are the analyses of the code of the product the model commissioned to an agent account
	// while it analysed this stop (engine/codeask.go), one per analysis by the model at most, the
	// latest last.
	Code []CodeAnalysis `json:"code,omitempty"`
	// Phase 2 (engine/policy.go). CandidateSHA is the commit of the demand at the stop (only a record:
	// the repetition is counted by the cause, on any commit). Print is the fingerprint of the cause of
	// the stop (PrintStop) and Occurrence how many stops of the demand, this one included, share it
	// (engine/attempts.go). Autonomy is what the coordinator did with an authorization: pending between
	// the answer and the action, then acted or skipped, with the rule and why. Suppressed names the
	// rule of mode never that took the recommendation out. Loop: the same cause stopped the demand
	// loopRepeats times, so the coordinator no longer acts by itself on it.
	CandidateSHA string     `json:"candidate_sha,omitempty"`
	Print        *StopPrint `json:"print,omitempty"`
	Occurrence   int        `json:"occurrence,omitempty"`
	Autonomy     *Autonomy  `json:"autonomy,omitempty"`
	Suppressed   string     `json:"suppressed,omitempty"`
	Loop         bool       `json:"loop,omitempty"`
	// Refused is why the ladder of the cause took the recommendation out (ladder.go): the coordinator
	// proposed only paths already tried for this cause, or a path the ladder does not allow at this
	// stop; RefusedAction, the action it proposed. The diagnosis stays; nothing is recommended and the
	// coordinator never acts on it.
	Refused       string `json:"refused,omitempty"`
	RefusedAction string `json:"refused_action,omitempty"`
	// WouldAct is what full trust would have done with this answer in a product of another level, where
	// the coordinator did not act (trust.go): the simulation of the level. Nil in full trust, before the
	// answer and in the answers before it existed.
	WouldAct   *WouldAct `json:"would_act,omitempty"`
	CreatedAt  string    `json:"created_at"`
	StartedAt  string    `json:"started_at,omitempty"`
	FinishedAt string    `json:"finished_at,omitempty"`
}

// Who answered a coordination (CoordinationDoc.Answerer).
const (
	AnswererModel = "model"
	AnswererAgent = "agent"
)

// ModelHarness is the harness of the run of a coordination answered by the model in the controller,
// with no account and no container (Run.Harness; the model is in Run.Model).
const ModelHarness = "modelo"

// CoordModelRun is the use of the model in one analysis of a stop: the model asked for, the providers
// that answered (one per request, in order, without repetition), the requests and the calls of tools,
// the tokens and the cost in dollars as the API reported them, and the time of the analysis.
type CoordModelRun struct {
	Model            string   `json:"model"`
	Providers        []string `json:"providers"`
	Requests         int      `json:"requests"`
	ToolCalls        int      `json:"tool_calls"`
	PromptTokens     int      `json:"prompt_tokens"`
	CompletionTokens int      `json:"completion_tokens"`
	Cost             float64  `json:"cost"`
	MS               int64    `json:"ms"`
}

// ModelRunText is the analysis by the model in one short clause ("Analisado pelo modelo
// z-ai/glm-5.3 em 4 s"); empty without one.
func ModelRunText(m *CoordModelRun) string {
	if m == nil || m.Model == "" {
		return ""
	}
	secs := (m.MS + 500) / 1000
	if secs < 1 {
		secs = 1
	}
	return fmt.Sprintf("Analisado pelo modelo %s em %d s", m.Model, secs)
}

// CodeAnalysis is one analysis of the code of the product that the model commissioned during its
// analysis of a stop (engine/codeask.go): the question, when it was asked, its state, the account
// and the run that answered it, and the answer or why there is none. ModelRunID is the run of the
// analysis by the model that asked it.
type CodeAnalysis struct {
	Question   string      `json:"question"`
	AskedAt    string      `json:"asked_at"`
	Status     string      `json:"status"`
	ModelRunID string      `json:"model_run_id,omitempty"`
	AgentID    string      `json:"agent_id,omitempty"`
	Agent      string      `json:"agent,omitempty"` // the name of the account, as it was then
	RunID      string      `json:"run_id,omitempty"`
	Runs       []string    `json:"runs,omitempty"` // every run of it, the latest last (another account after a refusal)
	StartedAt  string      `json:"started_at,omitempty"`
	FinishedAt string      `json:"finished_at,omitempty"`
	Answer     *CodeAnswer `json:"answer,omitempty"`
	Error      string      `json:"error,omitempty"`
}

// States of a CodeAnalysis.
const (
	CodeWaiting   = "waiting"   // waits for an account and a place
	CodeRunning   = "running"   // an account reads the code
	CodeDone      = "done"      // answered
	CodeFailed    = "failed"    // no answer: the model went on without it
	CodeCancelled = "cancelled" // the stop changed or its analysis ended first
)

// Open reports whether the analysis of code still waits or runs.
func (a CodeAnalysis) Open() bool { return a.Status == CodeWaiting || a.Status == CodeRunning }

// CodeAnswer is the answer of an agent account to a question about the code (runner.CodeAnswerSchema):
// in words, with the file and the line of each fact, never the code itself.
type CodeAnswer struct {
	Answer     string   `json:"answer"`
	Evidence   []string `json:"evidence"`
	Confidence string   `json:"confidence"`
}

// Bounds of an answer about the code: longer texts are cut, never refused (the run cost minutes).
const (
	maxCodeAnswer   = 6000
	maxCodeEvidence = 20
	maxCodeCite     = 400
)

// ValidateCodeAnswer checks the answer of an analysis of code and normalizes it: the texts trimmed and
// cut to their bounds, the empty evidence left out.
func ValidateCodeAnswer(a *CodeAnswer) error {
	if a == nil {
		return errors.New("análise de código sem resposta")
	}
	a.Answer = clipRunes(strings.TrimSpace(a.Answer), maxCodeAnswer)
	if a.Answer == "" {
		return errors.New("análise de código sem resposta")
	}
	if !Contains(confidences, a.Confidence) {
		return fmt.Errorf("confiança %q fora da lista", a.Confidence)
	}
	evidence := []string{}
	for _, e := range a.Evidence {
		if e = clipRunes(strings.TrimSpace(e), maxCodeCite); e != "" && len(evidence) < maxCodeEvidence {
			evidence = append(evidence, e)
		}
	}
	a.Evidence = evidence
	return nil
}

// ValidateCodeReport checks the report of a run that answers a question about the code: it answers
// (passed, with code_answer) or says why it cannot (blocked).
func ValidateCodeReport(r Report) error {
	if (r.Verdict != "passed" && r.Verdict != "blocked") || strings.TrimSpace(r.Summary) == "" {
		return errors.New("parecer da análise de código ausente ou inválido: responda (passed) ou explique o impedimento (blocked)")
	}
	if r.Verdict == "passed" {
		return ValidateCodeAnswer(r.CodeAnswer)
	}
	return nil
}

func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n])) + "…"
	}
	return s
}

// CodeAnalysisText is the analysis of code that served the answer of the coordination, in one short
// clause ("com análise de código por Conta C"); empty when none answered.
func CodeAnalysisText(c CoordinationDoc) string {
	a, ok := c.ServedCode()
	if !ok {
		return ""
	}
	if a.Agent == "" {
		return "com análise de código por uma conta de agente"
	}
	return "com análise de código por " + a.Agent
}

// ServedCode is the analysis of code done for the run that gave the answer of the coordination (an
// earlier try cut by a restart or a failure does not count).
func (c CoordinationDoc) ServedCode() (CodeAnalysis, bool) {
	if c.Answer == nil || c.RunID == "" {
		return CodeAnalysis{}, false
	}
	for i := len(c.Code) - 1; i >= 0; i-- {
		if a := c.Code[i]; a.Status == CodeDone && a.ModelRunID == c.RunID {
			return a, true
		}
	}
	return CodeAnalysis{}, false
}

// CoordFailure is one run of a coordination that failed, and why, in words.
type CoordFailure struct {
	At     string `json:"at"`
	Reason string `json:"reason"`
}

// Rules that answer a stop without a model (CoordinationDoc.Rule).
const (
	// RuleProof: every undecided preexisting problem of the stop was proven at the target commit
	// (ProvenAnswer).
	RuleProof = "proof_confirmed"
	// RuleRegistry: the registration of the product changed what stopped the demand (a time limit of a
	// check, a shared resource) after the stop (engine/reevaluate.go).
	RuleRegistry = "registry_changed"
)

// RuleNames say on the screen how a stop was answered by rule.
var RuleNames = map[string]string{RuleProof: "Respondida por regra, sem modelo: prova confirmada",
	RuleRegistry: "Respondida por regra, sem modelo: o cadastro do produto mudou"}

// Ways an action reaches the engine (Event.Via, CoordinationOutcome.Via).
const (
	ViaScreen        = "screen"
	ViaChat          = "chat"
	ViaNotification  = "notification"
	ViaAuthorization = "authorization"
	// ViaMCP: an access key through the endpoint MCP (api/mcp.go, engine/mcp.go).
	ViaMCP = "mcp"
)

// Limits of an answer: what is longer is refused, never cut.
const (
	maxCoordText     = MaxReturnText
	maxCoordEvidence = 20
)

var (
	// RootKinds are the kinds of root cause an answer may give. product_registry came later: an old
	// saved answer never has it, and every old kind stays.
	rootKinds   = []string{"demand_code", "test_environment", "shared_data", "test_suite", "platform_limit", "product_registry", "account", "request_unclear", "unknown"}
	confidences = []string{"high", "medium", "low"}
)

// ValidateCoordination checks the answer of a coordination against its stop (docs/COORDENADOR.md
// 7.3) and normalizes it: texts trimmed, parameters an action does not take cleared, the text of
// a guidance cleaned as a person's. The demand is the one of the stop; pending, its undecided
// preexisting problems.
func ValidateCoordination(a *CoordinationAnswer, sit Situation, demandID string, pending int) error {
	return ValidateCoordinationWith(a, sit, demandID, pending, GiveUpCheck{Reason: "desistir ainda não é possível: o controlador não calculou as condições desta parada"})
}

// ValidateCoordinationWith is ValidateCoordination with the conditions of giving up of the stop, as the
// controller computed them from the ledger (GiveUpConditions): give_up is refused, with the reason,
// when they do not hold.
func ValidateCoordinationWith(a *CoordinationAnswer, sit Situation, demandID string, pending int, giveUp GiveUpCheck) error {
	if a == nil {
		return errors.New("coordenação sem resposta")
	}
	trim := func(s *string, name string, required bool) error {
		*s = strings.TrimSpace(*s)
		if required && *s == "" {
			return fmt.Errorf("resposta sem %s", name)
		}
		if len([]rune(*s)) > maxCoordText {
			return fmt.Errorf("%s com mais de %d caracteres", name, maxCoordText)
		}
		return nil
	}
	if a.Situation != sit {
		return fmt.Errorf("a resposta trata da situação %q, e a parada é %q", a.Situation, sit)
	}
	for _, f := range []struct {
		s        *string
		name     string
		required bool
	}{{&a.Diagnosis, "diagnóstico", true}, {&a.History, "histórico", false}, {&a.RootCause.Explanation, "explicação da causa", false},
		{&a.Recommendation.Why, "motivo da recomendação", false}, {&a.Recommendation.Expected, "resultado esperado", false},
		{&a.Recommendation.Risk, "risco", false}, {&a.AskHuman, "pergunta", false}, {&a.PlatformIssue, "problema da plataforma", false}} {
		if err := trim(f.s, f.name, f.required); err != nil {
			return err
		}
	}
	if !Contains(rootKinds, a.RootCause.Kind) {
		return fmt.Errorf("causa %q fora da lista", a.RootCause.Kind)
	}
	if !Contains(confidences, a.Confidence) {
		return fmt.Errorf("confiança %q fora da lista", a.Confidence)
	}
	if len(a.RootCause.Evidence) > maxCoordEvidence {
		return fmt.Errorf("mais de %d evidências", maxCoordEvidence)
	}
	evidence := []string{}
	for _, e := range a.RootCause.Evidence {
		if err := trim(&e, "evidência", false); err != nil {
			return err
		}
		if e != "" {
			evidence = append(evidence, e)
		}
	}
	a.RootCause.Evidence = evidence
	if len(a.Alternatives) > 3 {
		return errors.New("mais de 3 alternativas")
	}
	for i := range a.Alternatives {
		if err := trim(&a.Alternatives[i].Action, "alternativa", true); err != nil {
			return err
		}
		if err := trim(&a.Alternatives[i].WhyNot, "motivo da alternativa", false); err != nil {
			return err
		}
	}
	act := &a.Recommendation.Action
	if act.DemandID != demandID {
		return fmt.Errorf("a recomendação aponta para a demanda %q, e a parada é da %q", act.DemandID, demandID)
	}
	if sit.HumanOnly() && act.Action != ActNone {
		return errors.New("nesta situação só uma pessoa decide: a ação recomendada deve ser none")
	}
	if !Contains(SituationActions(sit), act.Action) {
		return fmt.Errorf("a ação %q não é possível na situação %q", act.Action, sit)
	}
	strategy := strings.TrimSpace(act.Strategy)
	act.Strategy = ""
	switch act.Action {
	case ActMoreCycles:
		if act.N < 1 || act.N > 3 {
			return errors.New("more_cycles: n de 1 a 3")
		}
		text, err := CleanDecisionText(act.Text, true)
		if err != nil {
			return fmt.Errorf("more_cycles: %w", err)
		}
		if act.Strategy, err = CleanStrategy(strategy, true); err != nil {
			return fmt.Errorf("more_cycles: %w", err)
		}
		act.Text, act.Choices = text, nil
	case ActGuide:
		text, err := CleanDecisionText(act.Text, true)
		if err != nil {
			return fmt.Errorf("guide: %w", err)
		}
		if act.Strategy, err = CleanStrategy(strategy, true); err != nil {
			return fmt.Errorf("guide: %w", err)
		}
		act.Text, act.N, act.Choices = text, 0, nil
	case ActNextRoute:
		// The guidance is optional: the stage changes harness and model; with a text, the strategy
		// says what else changes.
		text, err := CleanDecisionText(act.Text, false)
		if err != nil {
			return fmt.Errorf("next_route: %w", err)
		}
		if text != "" {
			if act.Strategy, err = CleanStrategy(strategy, false); err != nil {
				return fmt.Errorf("next_route: %w", err)
			}
		}
		act.Text, act.N, act.Choices = text, 0, nil
	case ActDecidePreexisting:
		if pending == 0 || len(act.Choices) != pending {
			return fmt.Errorf("decide_preexisting: uma escolha para cada um dos %d problemas pendentes", pending)
		}
		for _, c := range act.Choices {
			if c != PreexistingIgnore && c != PreexistingResolve {
				return fmt.Errorf("decide_preexisting: escolha %q inválida", c)
			}
		}
		text, err := CleanDecisionText(act.Text, false)
		if err != nil {
			return fmt.Errorf("decide_preexisting: %w", err)
		}
		act.Text, act.N = text, 0
	case ActDecideUnverifiable:
		// pending is, in this situation, the number of undecided unverifiable criteria.
		if pending == 0 || len(act.Choices) != pending {
			return fmt.Errorf("decide_unverifiable: uma escolha para cada um dos %d critérios pendentes", pending)
		}
		for _, c := range act.Choices {
			if c != UnverifiableAccept && c != UnverifiableInsist {
				return fmt.Errorf("decide_unverifiable: escolha %q inválida", c)
			}
		}
		text, err := CleanUnverifiableText(act.Text, act.Choices)
		if err != nil {
			return fmt.Errorf("decide_unverifiable: %w", err)
		}
		act.Text, act.N = text, 0
	case ActProvePreexisting:
		// The proof runs every pending problem that cites a gate (engine/proof.go).
		if pending == 0 {
			return errors.New("prove_preexisting: nenhum problema preexistente pendente")
		}
		act.N, act.Text, act.Choices = 0, "", nil
	case ActGiveUp:
		if !giveUp.Allowed {
			return fmt.Errorf("give_up: %s; recomende outra ação", strings.TrimSuffix(giveUp.Reason, "."))
		}
		text, err := CleanGiveUpText(act.Text)
		if err != nil {
			return fmt.Errorf("give_up: %w", err)
		}
		act.Text, act.N, act.Choices = text, 0, nil
	case ActAskPerson:
		text, err := CleanAskText(act.Text)
		if err != nil {
			return fmt.Errorf("ask_person: %w", err)
		}
		act.Text, act.N, act.Choices = text, 0, nil
	default:
		act.N, act.Text, act.Choices = 0, "", nil
	}
	return nil
}

// Agrees reports whether the action a person took is the one recommended (docs/COORDENADOR.md 7.1):
// the same action; in decide_preexisting, the same choices; in more_cycles, any number.
func Agrees(recommended, taken CoordAction) bool {
	if recommended.Action != taken.Action {
		return false
	}
	if taken.Action == ActDecidePreexisting || taken.Action == ActDecideUnverifiable {
		if len(recommended.Choices) != len(taken.Choices) {
			return false
		}
		for i := range taken.Choices {
			if recommended.Choices[i] != taken.Choices[i] {
				return false
			}
		}
	}
	return true
}

// The phrases of the screen: the panel shows them as they come (docs/COORDENADOR.md 4.1, rule 6).

// SituationNames name each situation for a person.
var SituationNames = map[Situation]string{
	SitPrerequisites: "Pré-requisitos ausentes",
	SitUsageLimit:    "Conta sem cota", SitCredential: "Credencial recusada", SitInfra: "Falha de infraestrutura repetida",
	SitStageTimeout: "Tempo da etapa esgotado", SitCheckTimeout: "Tempo de uma verificação esgotado", SitCycleLimit: "Limite de ciclos ou impasse",
	SitPreexisting: "Problema preexistente", SitUnverifiable: "Critério não verificável na plataforma", SitReportRejected: "Parecer recusado", SitNotProven: "Entrega não comprovada",
	SitTargetConflict: "Conflito com a branch de destino", SitAwaitingApproval: "Proposta aguardando aprovação",
	SitRuleBlocked: "Mudança de regra de negócio", SitLinkPending: "Demanda ligada", SitOther: "Outra parada",
}

// CauseNames name the kinds of root cause.
var CauseNames = map[string]string{
	"demand_code": "código da demanda", "test_environment": "ambiente de teste", "shared_data": "dados da base compartilhada",
	"test_suite": "suíte de testes", "platform_limit": "limite da plataforma", "product_registry": "cadastro do produto", "account": "conta do agente",
	"request_unclear": "pedido pouco claro", "unknown": "não identificada",
}

// ConfidenceNames are the confidence in words.
var ConfidenceNames = map[string]string{"high": "Confiança alta", "medium": "Confiança média", "low": "Confiança baixa"}

// RecommendationText is the recommendation in one sentence, for the card, the next step and the
// notice; empty when nothing is recommended. limits are the changes that applying the limits of
// the registration makes (LimitChanges), when known.
func RecommendationText(a CoordAction, limits []string) string {
	switch a.Action {
	case ActApplyLimits:
		if len(limits) > 0 {
			return "Aplicar os limites de tempo do cadastro (" + strings.Join(limits, "; ") + ") e retomar"
		}
		return "Aplicar os limites de tempo do cadastro e retomar"
	case ActResume:
		return "Retomar a etapa como está"
	case ActRefreshSources:
		return "Atualizar as fontes de consulta para os commits atuais"
	case ActPause:
		return "Pausar a demanda"
	case ActMoreCycles:
		if name := StrategyNames[a.Strategy]; name != "" && a.Strategy != StrategyOther {
			return fmt.Sprintf("Permitir mais %d %s com uma orientação (%s)", a.N, plural(a.N, "ciclo", "ciclos"), name)
		}
		return fmt.Sprintf("Permitir mais %d %s com uma orientação", a.N, plural(a.N, "ciclo", "ciclos"))
	case ActGuide:
		if name := StrategyNames[a.Strategy]; name != "" && a.Strategy != StrategyOther {
			return "Orientar e retomar (" + name + ") com o texto sugerido"
		}
		return "Orientar e retomar com o texto sugerido"
	case ActNextRoute:
		if a.Text != "" {
			return "Trocar a rota da etapa (outro harness e modelo) e retomar com uma orientação"
		}
		return "Trocar a rota da etapa (outro harness e modelo) e retomar"
	case ActDecidePreexisting:
		ignore, resolve := 0, 0
		for _, c := range a.Choices {
			if c == PreexistingIgnore {
				ignore++
			} else {
				resolve++
			}
		}
		switch {
		case len(a.Choices) == 1 && ignore == 1:
			return "Ignorar o problema preexistente e focar no objetivo"
		case len(a.Choices) == 1:
			return "Resolver o problema preexistente nesta demanda"
		case resolve == 0:
			return fmt.Sprintf("Ignorar os %d problemas preexistentes e focar no objetivo", ignore)
		case ignore == 0:
			return fmt.Sprintf("Resolver os %d problemas preexistentes nesta demanda", resolve)
		}
		return fmt.Sprintf("Ignorar %d e resolver %d dos problemas preexistentes", ignore, resolve)
	case ActDecideUnverifiable:
		accept := 0
		for _, c := range a.Choices {
			if c == UnverifiableAccept {
				accept++
			}
		}
		insist := len(a.Choices) - accept
		switch {
		case len(a.Choices) == 1 && accept == 1:
			return "Aceitar o critério sem verificação nesta plataforma (o PR/MR sai marcado para conferência humana)"
		case len(a.Choices) == 1:
			return "Insistir: a etapa comprova o critério por outro caminho"
		case insist == 0:
			return fmt.Sprintf("Aceitar os %d critérios sem verificação nesta plataforma (o PR/MR sai marcado para conferência humana)", accept)
		case accept == 0:
			return fmt.Sprintf("Insistir nos %d critérios: a etapa os comprova por outro caminho", insist)
		}
		return fmt.Sprintf("Aceitar %d e insistir em %d dos critérios não verificáveis", accept, insist)
	case ActProvePreexisting:
		return "Provar no commit de destino se o problema já existia"
	case ActAskPerson:
		return "Perguntar a uma pessoa: " + a.Text
	case ActGiveUp:
		return "Encerrar a demanda sem conclusão, com relatório"
	}
	return ""
}

// RecommendationEffect says, before applying it, what happens once a safe action is applied: the
// panel shows it beside the button.
func RecommendationEffect(a CoordAction, stage Stage) string {
	the := strings.ToLower(StageNames[stage])
	switch a.Action {
	case ActApplyLimits:
		return "A demanda passa a usar os limites de tempo atuais do cadastro e volta para a fila na etapa de " + the + "."
	case ActResume:
		return "A demanda volta para a fila na etapa de " + the + ", sem orientação nova."
	case ActNextRoute:
		return "A etapa passa para o próximo degrau da rota do produto (outro harness e modelo) e a demanda volta para a fila."
	case ActRefreshSources:
		return "As fontes de consulta passam aos commits atuais do cadastro; a demanda segue parada até alguém retomá-la."
	case ActPause:
		return "Nenhum agente começa a etapa até alguém liberar a demanda."
	case ActProvePreexisting:
		return "O controlador roda a verificação duas vezes no commit de destino, sem a demanda; a decisão continua com uma pessoa."
	case ActAskPerson:
		return "A pergunta fica em destaque na parada e a escada de avisos recomeça do primeiro degrau. A demanda segue parada; a resposta reabre a análise desta parada."
	}
	return ""
}

// StageNames name the stages as the panel does (app.js stageNames).
var StageNames = map[Stage]string{Analysis: "Análise", Development: "Desenvolvimento", Testing: "Testes", Review: "Homologação", Publish: "Pull request"}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// Decision is the action of a person on a stop as the agreement is measured, from the route
// that took it: kind of the action and its parameters.
func Decision(action, demandID string, n int, text string, choices []string) CoordAction {
	return CoordAction{Action: action, DemandID: demandID, N: n, Text: text, Choices: choices}
}

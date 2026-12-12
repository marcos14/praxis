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

// CoordAction is an action of the catalog as the coordinator recommends it and as Execute runs it.
type CoordAction struct {
	Action   string   `json:"action"`
	DemandID string   `json:"demand_id"`
	N        int      `json:"n"`
	Text     string   `json:"text"`
	Choices  []string `json:"choices"`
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
	AppliedByPolicy string `json:"applied_by_policy"`
	// Never names the rule of mode never a person saved with "Não aplicar".
	Never string `json:"never,omitempty"`
	// Suggested is the action the person who declined said the coordinator should have recommended
	// (Coordenador, Recomendações, "Rejeitar e sugerir outra ação"); empty when none was named.
	Suggested string `json:"suggested,omitempty"`
}

// HeldNotice is the notice of a stop kept until its coordination ends, so it goes with the
// recommendation in one line (engine/coordinator.go). Sent or given up, it is cleared.
type HeldNotice struct {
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
	ID          string    `json:"id"`
	DemandID    string    `json:"demand_id"`
	StopEventID int64     `json:"stop_event_id"`
	StopKind    string    `json:"stop_kind"`
	Situation   Situation `json:"situation"`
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
	// AskedBy. Many are asked at once, so its time counts from the start of the run, not from the
	// queue, and a stop that has just happened goes before it.
	Waited  bool   `json:"waited,omitempty"`
	AskedBy string `json:"asked_by,omitempty"`
	// Phase 2 (engine/policy.go). CandidateSHA is the commit of the demand at the stop, to see the
	// same situation repeat on the same code. Autonomy is what the coordinator did with an
	// authorization: pending between the answer and the action, then acted or skipped, with the rule
	// and why. Suppressed names the rule of mode never that took the recommendation out. Loop: the
	// same situation repeated on the same commit, so the coordinator no longer acts by itself on it.
	CandidateSHA string    `json:"candidate_sha,omitempty"`
	Autonomy     *Autonomy `json:"autonomy,omitempty"`
	Suppressed   string    `json:"suppressed,omitempty"`
	Loop         bool      `json:"loop,omitempty"`
	CreatedAt    string    `json:"created_at"`
	StartedAt    string    `json:"started_at,omitempty"`
	FinishedAt   string    `json:"finished_at,omitempty"`
}

// Ways an action reaches the engine (Event.Via, CoordinationOutcome.Via).
const (
	ViaScreen        = "screen"
	ViaChat          = "chat"
	ViaNotification  = "notification"
	ViaAuthorization = "authorization"
)

// Limits of an answer: what is longer is refused, never cut.
const (
	maxCoordText     = MaxReturnText
	maxCoordEvidence = 20
)

var (
	rootKinds   = []string{"demand_code", "test_environment", "shared_data", "test_suite", "platform_limit", "account", "request_unclear", "unknown"}
	confidences = []string{"high", "medium", "low"}
)

// ValidateCoordination checks the answer of a coordination against its stop (docs/COORDENADOR.md
// 7.3) and normalizes it: texts trimmed, parameters an action does not take cleared, the text of
// a guidance cleaned as a person's. The demand is the one of the stop; pending, its undecided
// preexisting problems.
func ValidateCoordination(a *CoordinationAnswer, sit Situation, demandID string, pending int) error {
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
	switch act.Action {
	case ActMoreCycles:
		if act.N < 1 || act.N > 3 {
			return errors.New("more_cycles: n de 1 a 3")
		}
		text, err := CleanDecisionText(act.Text, true)
		if err != nil {
			return fmt.Errorf("more_cycles: %w", err)
		}
		act.Text, act.Choices = text, nil
	case ActGuide:
		text, err := CleanDecisionText(act.Text, true)
		if err != nil {
			return fmt.Errorf("guide: %w", err)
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
	case ActProvePreexisting:
		// The proof runs every pending problem that cites a gate (engine/proof.go).
		if pending == 0 {
			return errors.New("prove_preexisting: nenhum problema preexistente pendente")
		}
		act.N, act.Text, act.Choices = 0, "", nil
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
	if taken.Action == ActDecidePreexisting {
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
	SitUsageLimit: "Conta sem cota", SitCredential: "Credencial recusada", SitInfra: "Falha de infraestrutura repetida",
	SitStageTimeout: "Tempo da etapa esgotado", SitCheckTimeout: "Tempo de uma verificação esgotado", SitCycleLimit: "Limite de ciclos ou impasse",
	SitPreexisting: "Problema preexistente", SitReportRejected: "Parecer recusado", SitNotProven: "Entrega não comprovada",
	SitTargetConflict: "Conflito com a branch de destino", SitAwaitingApproval: "Proposta aguardando aprovação",
	SitRuleBlocked: "Mudança de regra de negócio", SitLinkPending: "Demanda ligada", SitOther: "Outra parada",
}

// CauseNames name the kinds of root cause.
var CauseNames = map[string]string{
	"demand_code": "código da demanda", "test_environment": "ambiente de teste", "shared_data": "dados da base compartilhada",
	"test_suite": "suíte de testes", "platform_limit": "limite da plataforma", "account": "conta do agente",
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
		return fmt.Sprintf("Permitir mais %d %s com uma orientação", a.N, plural(a.N, "ciclo", "ciclos"))
	case ActGuide:
		return "Orientar e retomar com o texto sugerido"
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
	case ActProvePreexisting:
		return "Provar no commit de destino se o problema já existia"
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
	case ActRefreshSources:
		return "As fontes de consulta passam aos commits atuais do cadastro; a demanda segue parada até alguém retomá-la."
	case ActPause:
		return "Nenhum agente começa a etapa até alguém liberar a demanda."
	case ActProvePreexisting:
		return "O controlador roda a verificação duas vezes no commit de destino, sem a demanda; a decisão continua com uma pessoa."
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

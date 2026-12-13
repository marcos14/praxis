package core

import (
	"fmt"
	"strings"
)

// A durable fact invalidates obsolete diagnoses and schedules fresh analysis of
// the current stop, regardless of age. The fact worker never calls a model;
// normal coordination admission preserves its ceilings and authorization rules.

// ReevaluationKind is the kind of the documents of the queue of the derived events.
const ReevaluationKind = "reevaluation"

// What started a re-evaluation (Reevaluation.Event).
const (
	ReevalPolicy   = "authorization"
	ReevalTrust    = "trust"
	ReevalRegistry = "registry"
	ReevalAccount  = "account"
	ReevalProof    = "proof"
	ReevalHealth   = "health"
	ReevalIncident = "incident"
	ReevalDecision = "decision"
	ReevalPlatform = "platform"
)

// ReevalEventNames say each event for a person.
var ReevalEventNames = map[string]string{ReevalPolicy: "Autorização criada ou alterada", ReevalTrust: "Nível de confiança do produto alterado",
	ReevalRegistry: "Cadastro do produto alterado", ReevalAccount: "Conta de agente de volta", ReevalProof: "Prova concluída", ReevalHealth: "Nova observação de saúde", ReevalIncident: "Novo fato do incidente", ReevalDecision: "Decisão ou resposta humana", ReevalPlatform: "Contrato da plataforma atualizado"}

// States of a re-evaluation.
const (
	ReevalQueued  = "queued"
	ReevalRunning = "running"
	ReevalDone    = "done"
	ReevalFailed  = "failed"
)

// LimitChange is a time limit of a product that went up: of a check (Check, in seconds) or of the
// stages (Stage, in minutes).
type LimitChange struct {
	Check string `json:"check,omitempty"`
	Stage bool   `json:"stage,omitempty"`
	From  int    `json:"from"`
	To    int    `json:"to"`
}

// LimitChangeText says a change of a limit ("o limite da verificação e2e subiu de 1200 para 2100 s").
func LimitChangeText(c LimitChange) string {
	if c.Stage {
		return fmt.Sprintf("o limite de tempo da etapa subiu de %d para %d min", c.From, c.To)
	}
	return fmt.Sprintf("o limite da verificação %s subiu de %d para %d s", c.Check, c.From, c.To)
}

// ResourceChangeText says a change of a shared resource.
func ResourceChangeText(c ResourceChange) string {
	if c.From == 0 {
		return fmt.Sprintf("o recurso compartilhado %s foi declarado, com até %d etapa(s) ao mesmo tempo", c.Resource, c.To)
	}
	return fmt.Sprintf("a capacidade do recurso compartilhado %s mudou de %d para %d", c.Resource, c.From, c.To)
}

// RegistryChanges are the time limits that went up and the shared resources declared or changed from
// old to p (a check is matched by its name, case aside).
func RegistryChanges(old, p Product) ([]LimitChange, []ResourceChange) {
	limits := []LimitChange{}
	if p.StageTimeoutMinutes > old.StageTimeoutMinutes && old.StageTimeoutMinutes > 0 {
		limits = append(limits, LimitChange{Stage: true, From: old.StageTimeoutMinutes, To: p.StageTimeoutMinutes})
	}
	for _, c := range p.Checks {
		if before, ok := FindCheck(old, c.Name); ok && CurrentLimit(c) > CurrentLimit(before) {
			limits = append(limits, LimitChange{Check: c.Name, From: CurrentLimit(before), To: CurrentLimit(c)})
		}
	}
	resources := []ResourceChange{}
	for _, r := range p.SharedResources {
		from := 0
		for _, b := range old.SharedResources {
			if ResourceKey(b.Name) == ResourceKey(r.Name) {
				from = b.Capacity
			}
		}
		if from != r.Capacity {
			resources = append(resources, ResourceChange{Resource: r.Name, From: from, To: r.Capacity})
		}
	}
	return limits, resources
}

// ResourceChange is a shared resource of a product declared or with another capacity.
type ResourceChange struct {
	Resource string `json:"resource"`
	From     int    `json:"from"`
	To       int    `json:"to"`
}

// ReevalResult is what a re-evaluation did with one stop.
type ReevalResult struct {
	DemandID       string `json:"demand_id"`
	CoordinationID string `json:"coordination_id,omitempty"`
	// Acted: the coordinator acted by itself; Answered: the stop got an answer by rule.
	Acted    bool   `json:"acted,omitempty"`
	Answered bool   `json:"answered,omitempty"`
	Text     string `json:"text"`
}

// RegistryAnswer is the answer by rule, without a model (RuleRegistry), of the stop of d in situation sit
// after the registration of its product changed what stopped it: change says the change in words, with
// when and by whom ("o limite da verificação e2e subiu de 1200 para 2100 s em 10 dez, 14:00, por Ana"),
// and evidence the limits of the registration and of the demand. A time limit raised recommends applying
// the limits of the registration (apply_limits); a shared resource declared, resuming (resume).
func RegistryAnswer(d Demand, sit Situation, action, change string, evidence []string) *CoordinationAnswer {
	a := &CoordinationAnswer{
		Situation:    sit,
		History:      "Resposta por regra, sem modelo: o cadastro do produto mudou depois desta parada.",
		RootCause:    RootCause{Kind: "product_registry", Explanation: "O que parou a demanda estava no cadastro do produto, e o cadastro foi corrigido depois da parada.", Evidence: evidence},
		Alternatives: []Discarded{},
		Confidence:   "high",
	}
	switch action {
	case ActApplyLimits:
		what := "a verificação"
		if sit == SitStageTimeout {
			what = "a etapa"
		}
		a.Diagnosis = Capitalize(strings.TrimSuffix(change, ".")) + ". A demanda parou por esse limite: o cadastro permite uma nova tentativa com mais tempo, sem comprovar que " + what + " terminará dentro dele."
		a.Recommendation = Recommendation{Action: CoordAction{Action: ActApplyLimits, DemandID: d.ID},
			Why:      "O cadastro do produto agora dá mais tempo ao que parou a demanda, e a demanda ainda tem o limite antigo.",
			Expected: "A demanda recebe os limites do cadastro e é retomada; " + what + " termina dentro do limite novo.",
			Risk:     "Se " + what + " passar também do limite novo, a demanda para de novo pela mesma causa."}
	default:
		a.Diagnosis = Capitalize(strings.TrimSuffix(change, ".")) + ". A demanda parou pela causa que esse recurso compartilhado controla: as etapas que o usam agora esperam a vez umas das outras."
		a.Recommendation = Recommendation{Action: CoordAction{Action: ActResume, DemandID: d.ID},
			Why:      "O cadastro do produto agora controla o recurso que as demandas disputavam.",
			Expected: "A demanda é retomada e espera a vez do recurso, sem disputá-lo com outra etapa.",
			Risk:     "Se a causa não era a disputa pelo recurso, a demanda para de novo pela mesma causa."}
	}
	return a
}

// Reevaluation is one derived event in the durable queue.
type Reevaluation struct {
	// Source identifies a durable fact, not a recommendation. The cursor traverses
	// only demands/stops existing when it was committed, independently of age.
	SourceKind       string `json:"source_kind,omitempty"`
	SourceID         string `json:"source_id,omitempty"`
	SourceVersion    string `json:"source_version,omitempty"`
	DemandID         string `json:"demand_id,omitempty"`
	StopEventID      int64  `json:"stop_event_id,omitempty"`
	CandidateSHA     string `json:"candidate_sha,omitempty"`
	Cursor           int64  `json:"cursor,omitempty"`
	Boundary         int64  `json:"boundary,omitempty"`
	EventBoundary    int64  `json:"event_boundary,omitempty"`
	Processed        int    `json:"processed,omitempty"`
	Opened           int    `json:"opened,omitempty"`
	ResultsTruncated bool   `json:"results_truncated,omitempty"`
	General          bool   `json:"general,omitempty"`
	ID               string `json:"id"`
	Event            string `json:"event"`
	// Text is the event in words ("Ana criou a autorização …"); By who did it.
	Text      string `json:"text"`
	By        string `json:"by,omitempty"`
	ProductID string `json:"product_id,omitempty"`
	PolicyID  string `json:"policy_id,omitempty"`
	// TrustAt records the change's provenance. New analysis always reconstructs
	// the current trust, and action admission checks it again.
	TrustAt   string           `json:"trust_at,omitempty"`
	Limits    []LimitChange    `json:"limits,omitempty"`
	Resources []ResourceChange `json:"resources,omitempty"`
	// ProposalID is the proposal whose application changed the registration, when one did.
	ProposalID string         `json:"proposal_id,omitempty"`
	Status     string         `json:"status"`
	Tries      int            `json:"tries,omitempty"`
	NotBefore  string         `json:"not_before,omitempty"`
	Error      string         `json:"error,omitempty"`
	Results    []ReevalResult `json:"results"`
	CreatedAt  string         `json:"created_at"`
	FinishedAt string         `json:"finished_at,omitempty"`
}

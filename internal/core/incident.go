package core

// IncidentContract distinguishes observed components from the historical whole-stop
// fingerprint. Neither a component nor an incident grants permission to waive a gate.
const IncidentContract = "praxis-incident-v1"

const (
	RecurringMitigated  = "mitigated"
	RecurringFixing     = "fixing"
	RecurringRecovering = "recovering"
)

// CauseComponent is deliberately independent of the stage and of other failing
// gates/cases. Unknown identity is explicit; labels and log text never enter ID.
type CauseComponent struct {
	ID                string                  `json:"id"`
	ProductID         string                  `json:"product_id"`
	Class             string                  `json:"class"`
	Check             string                  `json:"check,omitempty"`
	GateIdentity      string                  `json:"gate_identity,omitempty"`
	CaseID            string                  `json:"case_id,omitempty"`
	Signature         string                  `json:"signature,omitempty"`
	FailureType       string                  `json:"failure_type,omitempty"`
	SourceDigest      string                  `json:"source_digest,omitempty"`
	CaseConfiguration string                  `json:"case_configuration,omitempty"`
	CaseAdapter       string                  `json:"case_adapter,omitempty"`
	CaseToolVersion   string                  `json:"case_tool_version,omitempty"`
	Resources         []string                `json:"resources,omitempty"`
	Source            string                  `json:"source"`
	IdentityState     string                  `json:"identity_state"`
	Environment       *ObservationEnvironment `json:"environment,omitempty"`
	Groupable         bool                    `json:"groupable"`
	Text              string                  `json:"text"`
	Evidence          IncidentEvidence        `json:"evidence"`
}

type IncidentEvidence struct {
	RunID      string   `json:"run_id"`
	DemandID   string   `json:"demand_id,omitempty"`
	DocumentID string   `json:"document_id,omitempty"`
	Stage      Stage    `json:"stage"`
	Check      string   `json:"check,omitempty"`
	Attempt    int      `json:"attempt,omitempty"`
	CommitSHA  string   `json:"commit_sha,omitempty"`
	At         string   `json:"at"`
	Artifacts  []string `json:"artifacts,omitempty"`
	Truncated  bool     `json:"truncated,omitempty"`
}

// RecoveryTarget is a human-selected existing commit and the current public
// configuration, captured before a new run. It can intentionally differ from the
// original environment. Evidence only proves this target, not frozen older cards.
type RecoveryTarget struct {
	RunBoundary         int64  `json:"run_boundary"`
	DemandID            string `json:"demand_id"`
	Role                string `json:"role"`
	CommitSHA           string `json:"commit_sha"`
	Configuration       string `json:"configuration"`
	EnvironmentRevision string `json:"environment_revision,omitempty"`
	At                  string `json:"at"`
	By                  string `json:"by"`
}

type IncidentRecovery struct {
	LastRunSequence int64                   `json:"last_run_sequence,omitempty"`
	LastRunID       string                  `json:"last_run_id,omitempty"`
	Criterion       string                  `json:"criterion"`
	Target          *RecoveryTarget         `json:"target,omitempty"`
	Evidence        *IncidentEvidence       `json:"evidence,omitempty"`
	Environment     *ObservationEnvironment `json:"environment,omitempty"`
	Reason          string                  `json:"reason,omitempty"`
}

type IncidentTransition struct {
	Status   string            `json:"status"`
	At       string            `json:"at"`
	By       string            `json:"by,omitempty"`
	Reason   string            `json:"reason"`
	Target   *RecoveryTarget   `json:"target,omitempty"`
	Evidence *IncidentEvidence `json:"evidence,omitempty"`
}

type IncidentUpdate struct {
	Revision int    `json:"revision"`
	Status   string `json:"status"`
	Reason   string `json:"reason"`
	DemandID string `json:"demand_id,omitempty"`
	Role     string `json:"role,omitempty"`
}

func (r RecurringCause) RecoveryLabel() string {
	if r.Version != IncidentContract || r.Component == nil {
		return "Histórico legado: recuperação não comprovada; causa precisa de delimitação"
	}
	if r.Status == RecurringResolved && r.Recovery != nil && r.Recovery.Evidence != nil {
		return "Recuperação comprovada somente no alvo registrado; demandas mantêm suas verificações"
	}
	if r.Status == RecurringClosed {
		return "Encerrado por inatividade; recuperação não comprovada"
	}
	if r.Component.IdentityState != "observed" {
		return "Identidade do ambiente incompleta: correlação suspeita, recuperação não comprovada"
	}
	return "Recuperação não comprovada"
}

// MatchesStop is for reading evidence, never for borrowing a decision or answer.
func (r RecurringCause) MatchesStop(s LedgerStop) bool {
	if r.Version == IncidentContract && r.Component != nil {
		for _, c := range s.Components {
			if c.ID == r.Component.ID {
				return true
			}
		}
		return false
	}
	return s.ComponentVersion == "" && r.Print == s.Print.Hash
}

// UnambiguousStop preserves the old question sharing only for a single cause.
func (r RecurringCause) UnambiguousStop(s LedgerStop) bool {
	return r.MatchesStop(s) && (s.ComponentVersion == "" || len(s.Components) == 1 && !s.ComponentsTruncated)
}

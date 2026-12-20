package core

// ExecutionBudget is persisted with the demand. Functional cycles remain in Iteration.
// Operational limits are frozen independently: MoreCycles never replenishes them.
type ExecutionBudget struct {
	Attempts          int            `json:"attempts"`
	AttemptLimit      int            `json:"attempt_limit"`
	Operational       map[string]int `json:"operational,omitempty"`
	OperationalLimits map[string]int `json:"operational_limits,omitempty"`
	Integrations      int            `json:"integrations"`
	IntegrationLimit  int            `json:"integration_limit"`
	Blocked           string         `json:"blocked,omitempty"`
}

func (b *ExecutionBudget) Init() {
	if b.AttemptLimit == 0 {
		b.AttemptLimit = 100
	}
	if b.IntegrationLimit == 0 {
		b.IntegrationLimit = 3
	}
	if b.Operational == nil {
		b.Operational = map[string]int{}
	}
	if b.OperationalLimits == nil {
		b.OperationalLimits = map[string]int{}
	}
}

func (b ExecutionBudget) Exhausted() bool { return b.Blocked != "" }

// PhaseTimes measures time on the controller clock, including incomplete observations.
type PhaseTimes struct {
	PreparationMS int64 `json:"preparation_ms"`
	AgentMS       int64 `json:"agent_ms"`
	GatesMS       int64 `json:"gates_ms"`
	CollectionMS  int64 `json:"collection_ms"`
	RecoveryMS    int64 `json:"recovery_ms,omitempty"`
	GlobalLimitMS int64 `json:"global_limit_ms"`
	Interrupted   bool  `json:"interrupted,omitempty"`
}

// CheckFailure describes the controller's result. It never infers failed cases from a log.
// Cases is empty when the tool did not provide case-level results.
type CheckFailure struct {
	DecisionApplications []DecisionApplication `json:"decision_applications,omitempty"`
	Reason               string                `json:"reason"`
	Check                string                `json:"check"`
	Message              string                `json:"message"`
	Cases                []string              `json:"cases,omitempty"`
	Evidence             []string              `json:"evidence,omitempty"`
	EvidenceTruncated    bool                  `json:"evidence_truncated,omitempty"`
	RunID                string                `json:"run_id"`
	CaseResults          *CaseResults          `json:"case_results,omitempty"`
	// OutputTail is the end of the output of the check, masked, and Artifacts the names of its evidence
	// files: what development needs to correct a failure without running everything again (decision
	// 93). Empty with the checks once per commit off.
	OutputTail string   `json:"output_tail,omitempty"`
	Artifacts  []string `json:"artifacts,omitempty"`
}

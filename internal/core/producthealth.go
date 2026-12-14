package core

import (
	"errors"
	"path"
	"strings"
)

const HealthKind = "product_health"
const HealthStage Stage = "health"
const ObservationContract = "praxis-environment-v1"

// HealthPolicy authorizes bounded, agent-free baseline executions. No existing
// product opts in implicitly. Hermetic authorizes disabling the gate network and
// declares that ContextFiles enumerate the versioned configuration and fixtures.
type HealthPolicy struct {
	Enabled            bool     `json:"enabled"`
	EnvironmentVersion string   `json:"environment_version"`
	Hermetic           bool     `json:"hermetic"`
	ContextFiles       []string `json:"context_files,omitempty"`
	MaxRunsPerDay      int      `json:"max_runs_per_day"`
	MaxSecondsPerDay   int      `json:"max_seconds_per_day"`
	MaxRunSeconds      int      `json:"max_run_seconds"`
	DriftHours         int      `json:"drift_hours,omitempty"`
}

func ValidateHealth(p *HealthPolicy) error {
	if p == nil || !p.Enabled {
		return nil
	}
	if !environmentVersion.MatchString(p.EnvironmentVersion) {
		return errors.New("saúde exige uma versão pública do ambiente, sem segredos")
	}
	if p.MaxRunsPerDay < 1 || p.MaxRunsPerDay > 24 || p.MaxRunSeconds < 60 || p.MaxRunSeconds > 7200 || p.MaxSecondsPerDay < p.MaxRunSeconds || p.MaxSecondsPerDay > 86400 {
		return errors.New("saúde exige limites explícitos: 1 a 24 execuções/dia, 60 a 7200 s por execução e orçamento diário até 86400 s")
	}
	if p.DriftHours != 0 && (p.DriftHours < 24 || p.DriftHours > 720) {
		return errors.New("ronda de saúde: desligada (0) ou intervalo de 24 a 720 horas")
	}
	if len(p.ContextFiles) > 256 || p.Hermetic && len(p.ContextFiles) == 0 {
		return errors.New("saúde hermética exige arquivos de configuração e fixtures administrados (até 256)")
	}
	seen := map[string]bool{}
	for _, f := range p.ContextFiles {
		if f == "" || len(f) > 1024 || path.IsAbs(f) || path.Clean(f) != f || strings.HasPrefix(f, "../") || f == ".." || strings.ContainsAny(f, "\\:*?[]\x00\r\n") || seen[f] {
			return errors.New("arquivo de contexto da saúde inválido ou repetido; informe caminhos exatos relativos ao Git")
		}
		for _, part := range strings.Split(f, "/") {
			if strings.EqualFold(part, ".git") {
				return errors.New("contexto de saúde não pode ler .git")
			}
		}
		seen[f] = true
	}
	return nil
}

// ObservationEnvironment contains public, controller-observed identity. Commit
// is provenance, excluded from Identity: application changes may be compared.
// Mutable environments remain indeterminate, even with the same image tag/ID.
type ObservationEnvironment struct {
	InputBinding        *InputBinding `json:"input_binding,omitempty"`
	EnvironmentRevision string        `json:"environment_revision,omitempty"`
	Version             string        `json:"version"`
	Identity            string        `json:"identity,omitempty"`
	Runtime             string        `json:"runtime,omitempty"`
	Image               string        `json:"image,omitempty"`
	Configuration       string        `json:"configuration,omitempty"`
	Sources             string        `json:"sources,omitempty"`
	EnvironmentVersion  string        `json:"environment_version,omitempty"`
	CommitSHA           string        `json:"commit_sha"`
	ObservedAt          string        `json:"observed_at"`
	Comparable          bool          `json:"comparable"`
	Reason              string        `json:"reason,omitempty"`
}

func EquivalentEnvironment(a, b *ObservationEnvironment) bool {
	return a != nil && b != nil && a.Version == ObservationContract && b.Version == ObservationContract && a.Comparable && b.Comparable && a.Identity != "" && a.Identity == b.Identity
}

// HealthJob belongs to a product. DemandID only records the source of the frozen
// authorized commits, never candidate approval or ownership of its run.
type HealthJob struct {
	MeasurementProposalID string                  `json:"measurement_proposal_id,omitempty"`
	AuthorizedBy          string                  `json:"authorized_by,omitempty"`
	AuthorizedByID        string                  `json:"authorized_by_id,omitempty"`
	ID                    string                  `json:"id"`
	RunID                 string                  `json:"run_id,omitempty"`
	ProductID             string                  `json:"product_id"`
	DemandID              string                  `json:"demand_id"`
	Product               Product                 `json:"product"`
	CommitSHA             string                  `json:"commit_sha"`
	Role                  string                  `json:"role"`
	EventKey              string                  `json:"event_key"`
	Configuration         string                  `json:"configuration"`
	Status                string                  `json:"status"`
	Result                string                  `json:"result,omitempty"` // positive, negative, incomplete, unavailable
	Reason                string                  `json:"reason,omitempty"`
	Environment           *ObservationEnvironment `json:"environment,omitempty"`
	ChargeSeconds         int                     `json:"charge_seconds"` // reserved ceiling, never reset or refunded after interruption
	ActualMS              int64                   `json:"actual_ms"`
	CreatedAt             string                  `json:"created_at"`
	StartedAt             string                  `json:"started_at,omitempty"`
	FinishedAt            string                  `json:"finished_at,omitempty"`
	NotBefore             string                  `json:"not_before,omitempty"`
}

// BaselineCapability is deliberately conservative for Windows: an independent
// VM executor must be validated before offering a runnable action.
func BaselineCapability(p Product) string {
	if p.Windows() {
		return "não é possível provar este tipo de verificação: prova independente em VM Windows ainda não validada; a VM da demanda nunca é reutilizada"
	}
	if len(p.Checks) == 0 {
		return "produto sem verificações administradas"
	}
	return ""
}

// CompareCaseFailure is a fact, never permission. Incomplete or mutable
// observations cannot prove either presence or absence of a failure.
func CompareCaseFailure(id string, baseline, candidate *CaseResults, baseEnv, candidateEnv *ObservationEnvironment) (string, string) {
	if !EquivalentEnvironment(baseEnv, candidateEnv) {
		return ProofNone, "ambiente equivalente não comprovado"
	}
	if !ComparableCases(baseline, candidate) {
		return ProofNone, "suíte ou configuração diferente, incompleta ou indeterminada"
	}
	var a, b *CaseResult
	for i := range baseline.Cases {
		if baseline.Cases[i].CaseID == id {
			a = &baseline.Cases[i]
		}
	}
	for i := range candidate.Cases {
		if candidate.Cases[i].CaseID == id {
			b = &candidate.Cases[i]
		}
	}
	if a == nil || b == nil || b.Status != "failed" || b.Flaky || b.ExpectedFailure || b.Signature == "" || !b.DurationComplete || !a.DurationComplete || a.Flaky || a.ExpectedFailure {
		return ProofNone, "caso falho estável não identificado nas duas observações"
	}
	if a.Status == "passed" {
		return ProofPassed, "o caso passou no baseline comparável"
	}
	if a.Status == "failed" && a.Signature == b.Signature && a.FailureType == b.FailureType {
		return ProofSame, "mesmo caso e assinatura no baseline comparável; nenhuma dispensa concedida"
	}
	if a.Status == "failed" {
		return ProofOther, "outra assinatura de falha no baseline"
	}
	return ProofNone, "caso não executado no baseline"
}

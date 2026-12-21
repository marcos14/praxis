package core

import (
	"errors"
	"regexp"
)

// GateReusePolicy is an administrative declaration that the entire ordered round
// is deterministic with inputs only from Git and its Docker image. It is frozen
// with the demand. Hermetic also authorizes disabling the gates' network.
type GateReusePolicy struct {
	Hermetic           bool   `json:"hermetic"`
	EnvironmentVersion string `json:"environment_version"`
}

// GateReuseResult describes the round, independently from the new tester's report.
type GateReuseResult struct {
	Status       string `json:"status"` // executed, reused, ineligible
	Reason       string `json:"reason"`
	SourceRunID  string `json:"source_run_id,omitempty"`
	CandidateSHA string `json:"candidate_sha,omitempty"`
}

type ReusedCheck struct {
	RunID        string `json:"run_id"`
	CandidateSHA string `json:"candidate_sha"`
	FinishedAt   string `json:"finished_at"`
	DurationMS   int64  `json:"duration_ms"` // original measurement, not this run's duration
	// Trigger is set when the result of the commit (decision 93) was reused: the round of the origin
	// (core.TriggerDevelopment...). Empty for the hermetic reuse of a whole round (decision 63).
	Trigger string `json:"trigger,omitempty"`
}

var environmentVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func ValidateGateReuse(p *GateReusePolicy) error {
	if p != nil && p.Hermetic && !environmentVersion.MatchString(p.EnvironmentVersion) {
		return errors.New("reuso hermético exige uma versão pública do ambiente (1 a 64 letras, números, ponto, hífen ou sublinhado; nunca um segredo)")
	}
	return nil
}

// GateReuseIneligible never guesses determinism from a gate's name or command.
func GateReuseIneligible(p Product) string {
	if p.GateReuse == nil || !p.GateReuse.Hermetic {
		return "reuso não habilitado no produto congelado"
	}
	if ValidateGateReuse(p.GateReuse) != nil {
		return "versão pública do ambiente ausente ou inválida"
	}
	if p.Windows() || p.Platform != "linux" {
		return "reuso disponível somente para rodadas Linux herméticas"
	}
	if len(p.TestEnv) != 0 || p.TestEnvID != "" {
		return "ambiente de teste do cofre sem identidade segura para reuso"
	}
	if len(p.DatabaseProfiles) != 0 {
		return "catálogo de bases autorizadas sem identidade segura para reuso"
	}
	if len(p.SharedResources) != 0 {
		return "recurso compartilhado mutável impede reuso"
	}
	if p.DemandEnvOn() {
		return "ambiente por demanda mutável impede reuso"
	}
	for _, s := range p.Sources {
		if s.Use == "build" {
			return "fontes externas de compilação ainda não admitem reuso"
		}
	}
	if len(p.Checks) == 0 {
		return "rodada sem verificações"
	}
	for _, c := range p.Checks {
		if c.Kind != "build" && c.Kind != "unit" {
			return "reuso exige rodada inteira de compilação e testes unitários"
		}
		if len(c.Paths) != 0 {
			return "verificações condicionais não admitem reuso da rodada inteira"
		}
	}
	return ""
}

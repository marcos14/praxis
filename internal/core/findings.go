package core

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Finding is the optional structured companion of the legacy findings strings. IDs are
// scoped to the demand and retained across rounds; absence never means resolution.
type Finding struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Criterion     string `json:"criterion"`
	Reproduce     string `json:"reproduce"`
	Kind          string `json:"kind"`
	State         string `json:"state"`
	Discovery     string `json:"discovery"`
	Justification string `json:"justification"`
	Evidence      string `json:"evidence"`
	RunID         string `json:"run_id,omitempty"`
	CandidateSHA  string `json:"candidate_sha,omitempty"`
}

var findingID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

func ValidateFindings(fs []Finding) error {
	if len(fs) > 100 {
		return errors.New("parecer contém mais de 100 achados estruturados")
	}
	seen := map[string]bool{}
	for _, f := range fs {
		if !findingID.MatchString(f.ID) || seen[f.ID] {
			return errors.New("achado precisa de identificador único e estável")
		}
		seen[f.ID] = true
		if strings.TrimSpace(f.Title) == "" || strings.TrimSpace(f.Criterion) == "" || strings.TrimSpace(f.Reproduce) == "" {
			return fmt.Errorf("achado %s precisa de título, critério e reprodução", f.ID)
		}
		if !Contains([]string{"defect", "preexisting", "observation"}, f.Kind) || !Contains([]string{"open", "corrected", "confirmed", "pending_decision"}, f.State) || !Contains([]string{"regression", "late_discovery", "observation"}, f.Discovery) {
			return fmt.Errorf("achado %s tem classificação ou estado inválido", f.ID)
		}
		if (f.State == "corrected" || f.State == "confirmed") && strings.TrimSpace(f.Evidence) == "" {
			return fmt.Errorf("achado %s precisa de evidência da correção", f.ID)
		}
	}
	return nil
}

// ConsolidateFindings refuses silent demotion and preserves findings omitted by a round.
// It does not interpret prose from older harnesses as a structured decision. The criterion
// of a known finding is the registered one, whatever the round wrote, and a resolution
// "confirmed" by a stage that cannot confirm is recorded as corrected.
func ConsolidateFindings(previous []Finding, r Report, stage Stage) ([]Finding, error) {
	if err := ValidateFindings(r.FindingDetails); err != nil {
		return nil, err
	}
	result := append([]Finding(nil), previous...)
	// A confirmation from a previous round is history, not proof for the next commit.
	if stage == Testing || stage == Review {
		for i := range result {
			if result[i].Kind == "defect" && result[i].State == "confirmed" {
				result[i].State = "corrected"
			}
		}
	}
	for _, f := range r.FindingDetails {
		if f.State == "confirmed" || f.State == "corrected" {
			found := false
			for _, test := range r.Tests {
				found = found || (test.Command == f.Evidence && test.Status == "passed")
			}
			for _, evidence := range r.Evidence {
				found = found || (evidence.Artifact != "" && evidence.Artifact == f.Evidence)
			}
			if !found {
				return nil, fmt.Errorf("evidência do achado %s precisa referenciar um teste aprovado ou artefato deste parecer", f.ID)
			}
		}
		if f.State == "confirmed" && stage != Testing && stage != Review {
			// Only testing and review confirm a resolution. A stage before them that says
			// "confirmed" means it corrected the finding and saw it work: that is what goes on
			// record, and whoever tests still has to confirm it (decision 83).
			f.State = "corrected"
		}
		index := -1
		for i, old := range result {
			if old.ID == f.ID {
				index = i
				if old.Kind == "defect" && f.Kind != "defect" {
					return nil, fmt.Errorf("achado %s é defeito conhecido: uma justificativa não dispensa sua resolução", f.ID)
				}
				// The criterion of a known finding belongs to the ledger: a round that words it
				// again does not change it and is not refused for it (decision 83).
				f.Criterion = old.Criterion
				if (old.Kind != f.Kind || old.Discovery != f.Discovery || (old.State == "confirmed" && f.State != "confirmed")) && strings.TrimSpace(f.Justification) == "" {
					return nil, fmt.Errorf("reclassificação do achado %s precisa de justificativa", f.ID)
				}
				break
			}
		}
		if index < 0 {
			result = append(result, f)
		} else {
			result[index] = f
		}
	}
	if len(result) > 100 {
		return nil, errors.New("demanda contém mais de 100 achados estruturados")
	}
	if r.Verdict == "passed" && (stage == Testing || stage == Review) {
		for _, f := range result {
			if f.State == "pending_decision" || (f.Kind == "defect" && f.State != "confirmed") {
				return nil, fmt.Errorf("achado %s ainda não tem resolução confirmada", f.ID)
			}
		}
	}
	return result, nil
}

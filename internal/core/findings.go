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
	// The ground on which an open defect of testing or review returns the demand (decision 92;
	// convergence.go): Basis is BasisCriterion (CriterionID names an item of AcceptanceItems),
	// BasisRegression (BaseEvidence shows it worked at the base, Usage where the input appears in the
	// product) or BasisSecurity (Location is a line the diff of the demand added). Empty in the
	// findings recorded before them and in the ones without a ground.
	Basis        string `json:"basis,omitempty"`
	CriterionID  string `json:"criterion_id,omitempty"`
	BaseEvidence string `json:"base_evidence,omitempty"`
	Usage        string `json:"usage,omitempty"`
	Location     string `json:"location,omitempty"`
	// Demoted and DemotedNote are written by the controller only: why a defect the stage reported
	// became an observation (DemotedNoBasis, DemotedNotReproduced, DemotedOutsideUsage). Reopened counts
	// the times an observation came back as a defect with a valid ground. A report cannot set them.
	Demoted     string `json:"demoted,omitempty"`
	DemotedNote string `json:"demoted_note,omitempty"`
	Reopened    int    `json:"reopened,omitempty"`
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
		if f.Kind == "observation" {
			// An observation returns nothing (decision 92): a record for whoever reads the PR/MR, with its
			// identifier and title; what else it brings is kept (adjustment of the form of the report, 4a1).
			if strings.TrimSpace(f.Title) == "" {
				return fmt.Errorf("observação %s precisa de título", f.ID)
			}
			if (f.State != "" && !Contains([]string{"open", "corrected", "confirmed", "pending_decision", FindingSeparated}, f.State)) || (f.Discovery != "" && !Contains([]string{"regression", "late_discovery", "observation"}, f.Discovery)) {
				return fmt.Errorf("achado %s tem classificação ou estado inválido", f.ID)
			}
			continue
		}
		if strings.TrimSpace(f.Title) == "" || strings.TrimSpace(f.Criterion) == "" || strings.TrimSpace(f.Reproduce) == "" {
			return fmt.Errorf("achado %s precisa de título, critério e reprodução", f.ID)
		}
		if !Contains([]string{"defect", "preexisting", "observation"}, f.Kind) || !Contains([]string{"open", "corrected", "confirmed", "pending_decision", FindingSeparated}, f.State) || !Contains([]string{"regression", "late_discovery", "observation"}, f.Discovery) {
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
	return ConsolidateFindingsRule(previous, r, stage, false)
}

// ConsolidateFindingsRule is ConsolidateFindings with the rule of what returns the demand (decision
// 92) on or off. On, testing and review may make a known defect an observation with a justification
// (it never had a ground, it was the stage's own judgment, or development disputed it), the
// controller makes one an observation when it has no ground (JudgeFindings sets Demoted), and the
// ground and the demotion of a known finding stay when a later round does not write them.
func ConsolidateFindingsRule(previous []Finding, r Report, stage Stage, convergence bool) ([]Finding, error) {
	return ConsolidateFindingsKeep(previous, r, stage, convergence, nil)
}

// ConsolidateFindingsKeep is ConsolidateFindingsRule that keeps the confirmations listed in kept: with
// the evidence book (decision 94), a defect confirmed on a commit whose code of the product did not
// change since stays confirmed, like any proof of the book.
func ConsolidateFindingsKeep(previous []Finding, r Report, stage Stage, convergence bool, kept []string) ([]Finding, error) {
	if err := ValidateFindings(r.FindingDetails); err != nil {
		return nil, err
	}
	result := append([]Finding(nil), previous...)
	// A confirmation from a previous round is history, not proof for the next commit.
	if stage == Testing || stage == Review {
		for i := range result {
			if result[i].Kind == "defect" && result[i].State == "confirmed" && !Contains(kept, result[i].ID) {
				result[i].State = "corrected"
			}
		}
	}
	for _, f := range r.FindingDetails {
		if stage != Testing && stage != Review {
			// Only testing and review give a finding the ground that returns the demand (decision 92);
			// a known one keeps the registered ground below.
			f.Basis, f.CriterionID, f.BaseEvidence, f.Usage, f.Location = "", "", "", "", ""
		}
		if f.Kind == "observation" {
			// Adjustment of the form of the report (4a1): an observation needs no referenced evidence,
			// and a state or a discovery it left empty is the one it had, or the one of an observation.
			state, discovery := "open", "observation"
			for _, old := range result {
				if old.ID == f.ID {
					state, discovery = old.State, old.Discovery
				}
			}
			if f.State == "" {
				f.State = state
			}
			if f.Discovery == "" {
				f.Discovery = discovery
			}
		}
		if (f.State == "confirmed" || f.State == "corrected") && f.Kind != "observation" {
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
				// Under the rule, testing and review take out of the corrections only a known defect
				// that has no ground (recorded before the rule, or never grounded), as an observation
				// with a justification; the controller does it when the ground fails. A grounded
				// defect is resolved, and none becomes a preexisting problem this way.
				checking := convergence && (stage == Testing || stage == Review)
				reclassified := checking && f.Kind == "observation" && (f.Demoted != "" || (old.Basis == "" && strings.TrimSpace(f.Justification) != ""))
				if old.Kind == "defect" && f.Kind != "defect" && !reclassified {
					if checking && f.Kind == "observation" && old.Basis != "" {
						return nil, fmt.Errorf("achado %s é defeito conhecido com base registrada (%s): confirme a correção (state=confirmed) ou mantenha-o aberto com a reprodução desta entrada", f.ID, old.Basis)
					}
					if checking && f.Kind == "observation" {
						return nil, fmt.Errorf("achado %s é defeito conhecido: para tirá-lo das correções desta demanda, explique em justification por que ele não viola critério de aceite nem é regressão no uso conhecido do produto", f.ID)
					}
					return nil, fmt.Errorf("achado %s é defeito conhecido: uma justificativa não dispensa sua resolução", f.ID)
				}
				if f.Basis == "" {
					f.Basis, f.CriterionID, f.BaseEvidence, f.Usage, f.Location = old.Basis, old.CriterionID, old.BaseEvidence, old.Usage, old.Location
				}
				if f.Demoted == "" && f.Kind == "observation" && old.Kind == "observation" {
					f.Demoted, f.DemotedNote = old.Demoted, old.DemotedNote
				}
				if f.Reopened == 0 {
					f.Reopened = old.Reopened
				}
				// The criterion of a known finding belongs to the ledger: a round that words it
				// again does not change it and is not refused for it (decision 83).
				f.Criterion = old.Criterion
				// Under the rule, a demotion is the controller's and a ground is the reason of a reopening.
				explained := strings.TrimSpace(f.Justification) != "" || (convergence && (f.Demoted != "" || (f.Kind == "defect" && f.Basis != "")))
				if (old.Kind != f.Kind || old.Discovery != f.Discovery || (old.State == "confirmed" && f.State != "confirmed")) && !explained {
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
				if convergence && f.State != "pending_decision" {
					return nil, fmt.Errorf("achado %s ainda não tem resolução confirmada: confirme a correção (state=confirmed, com a evidência deste parecer) ou, se ele não viola critério de aceite nem é regressão no uso conhecido do produto, mande-o como kind=observation com a justificativa em justification", f.ID)
				}
				return nil, fmt.Errorf("achado %s ainda não tem resolução confirmada", f.ID)
			}
		}
	}
	return result, nil
}

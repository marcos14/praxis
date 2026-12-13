package core

import (
	"fmt"
	"strings"
	"time"
)

const PreexistingDecisionKind = "preexisting_decision"
const PreexistingDecisionContract = "praxis-preexisting-decision-v1"

// DecisionActor is built by the authenticated application, never decoded from a
// request. ProductAuthority is the existing coordinator/owner authority.
type DecisionActor struct {
	ID               string
	Name             string
	Permission       string
	ProductAuthority bool
}

type PreexistingDecisionInput struct {
	Replaces      string `json:"replaces,omitempty"`
	RequestID     string `json:"request_id"`
	Fingerprint   string `json:"fingerprint"`
	Item          *int   `json:"item"`
	RunID         string `json:"run_id"`
	Check         string `json:"check"`
	CaseID        string `json:"case_id,omitempty"`
	WholeCheck    bool   `json:"whole_check,omitempty"`
	BaselineRunID string `json:"baseline_run_id,omitempty"`
	Action        string `json:"action"`
	Scope         string `json:"scope"`
	ExpiresAt     string `json:"expires_at"`
	Reason        string `json:"reason"`
	Origin        string `json:"origin,omitempty"`
	Reviewer      string `json:"reviewer"`
}

// PreexistingDecision records domain intent, not permission for the coordinator
// to act. Targets are taken from canonical observations, never model assertions.
// Revisions are immutable except for revocation; a replacement is a new record.
type PreexistingDecision struct {
	RunBoundary      int64             `json:"run_boundary"`
	Replaces         string            `json:"replaces,omitempty"`
	ID               string            `json:"id"`
	Version          string            `json:"version"`
	Revision         int               `json:"revision"`
	RequestID        string            `json:"request_id"`
	RequestDigest    string            `json:"request_digest"`
	ProductID        string            `json:"product_id"`
	Kind             string            `json:"kind"`
	DemandID         string            `json:"demand_id"`
	Item             int               `json:"item"`
	ItemFingerprint  string            `json:"item_fingerprint"`
	Problem          string            `json:"problem"`
	Action           string            `json:"action"`
	Scope            string            `json:"scope"`
	WholeCheck       bool              `json:"whole_check,omitempty"`
	Configuration    string            `json:"configuration"`
	Component        CauseComponent    `json:"component"`
	Evidence         IncidentEvidence  `json:"evidence"`
	Baseline         *IncidentEvidence `json:"baseline,omitempty"`
	By               string            `json:"by"`
	ByID             string            `json:"by_id"`
	Permission       string            `json:"permission"`
	ProductAuthority bool              `json:"product_authority,omitempty"`
	At               string            `json:"at"`
	ExpiresAt        string            `json:"expires_at"`
	Reason           string            `json:"reason"`
	Origin           string            `json:"origin,omitempty"`
	Reviewer         string            `json:"reviewer"`
	RevokedAt        string            `json:"revoked_at,omitempty"`
	RevokedBy        string            `json:"revoked_by,omitempty"`
	RevokedByID      string            `json:"revoked_by_id,omitempty"`
	RevocationReason string            `json:"revocation_reason,omitempty"`
}

// The declaration fingerprint prevents an index from silently changing meaning
// when a later analysis replaces the declarations.
func PreexistingItemFingerprint(d Demand, item int) string {
	if d.Preexisting == nil || item < 0 || item >= len(d.Preexisting.Items) {
		return ""
	}
	return CaseDigest([]any{d.ID, item, d.Preexisting.Items[item].Preexisting})
}

func PreexistingDecisionFingerprint(d Demand) string {
	return CaseDigest([]any{d.ID, d.ProductID, d.Kind, d.Stage, d.Status, d.CandidateSHA, d.Preexisting})
}

func (x PreexistingDecision) Active(now time.Time) bool {
	expires, err := time.Parse(time.RFC3339Nano, x.ExpiresAt)
	at, atErr := time.Parse(time.RFC3339Nano, x.At)
	return x.Version == PreexistingDecisionContract && x.Revision > 0 && x.ByID != "" && x.Permission == PermDemandsDecide && x.RevokedAt == "" && err == nil && atErr == nil && !now.Before(at) && now.Before(expires) && Contains([]string{PreexistingIgnore, PreexistingResolve}, x.Action) && Contains([]string{"demand", "product"}, x.Scope) && (x.Action != PreexistingResolve || x.Scope == "demand")
}

func (x PreexistingDecision) Covers(d Demand, now time.Time) bool {
	if !x.Active(now) || x.ProductID != d.ProductID || x.Kind != d.Kind {
		return false
	}
	if x.DemandID == d.ID {
		return x.ItemFingerprint != "" && x.ItemFingerprint == PreexistingItemFingerprint(d, x.Item)
	}
	return x.Scope == "product" && x.Action == PreexistingIgnore && x.ProductAuthority && x.Baseline != nil && !x.WholeCheck
}

// DecisionApplication records an acceptance separately from the original failed
// observation. A stored application must be revalidated, never used as authority.
type DecisionApplication struct {
	Reason     string `json:"reason"`
	Scope      string `json:"scope"`
	DecisionID string `json:"decision_id"`
	Revision   int    `json:"revision"`
	Action     string `json:"action"`
	CaseID     string `json:"case_id,omitempty"`
	Signature  string `json:"signature,omitempty"`
	WholeCheck bool   `json:"whole_check,omitempty"`
	At         string `json:"at"`
	By         string `json:"by"`
	ExpiresAt  string `json:"expires_at"`
}

type PreexistingResolution struct {
	DecisionID      string           `json:"decision_id,omitempty"`
	ItemFingerprint string           `json:"item_fingerprint"`
	Evidence        IncidentEvidence `json:"evidence"`
}

// PreexistingDecisionOptions supplies canonical selectors and the CAS token to
// the form. The engine repeats every check when the selection is saved.
type PreexistingDecisionOptions struct {
	Truncated   bool                        `json:"truncated,omitempty"`
	Fingerprint string                      `json:"fingerprint"`
	Options     []PreexistingDecisionOption `json:"options"`
}
type PreexistingDecisionOption struct {
	ResolutionOnly bool               `json:"resolution_only,omitempty"`
	Replaces       string             `json:"replaces,omitempty"`
	Component      CauseComponent     `json:"component"`
	Evidence       IncidentEvidence   `json:"evidence"`
	Baselines      []IncidentEvidence `json:"baselines,omitempty"`
	RunID          string             `json:"run_id"`
	Check          string             `json:"check"`
	CaseID         string             `json:"case_id,omitempty"`
	WholeCheck     bool               `json:"whole_check,omitempty"`
	Name           string             `json:"name"`
	CommitSHA      string             `json:"commit_sha"`
	BaselineRunIDs []string           `json:"baseline_run_ids,omitempty"`
	Reusable       bool               `json:"reusable"`
}

func DecisionApplicationsText(c CheckResult) string {
	var out []string
	for _, a := range c.DecisionApplications {
		target := a.CaseID
		if a.WholeCheck {
			target = "verificação inteira, sem granularidade"
		}
		out = append(out, fmt.Sprintf("decisão %s v%d, %s, %s, por %s, válida até %s", a.DecisionID, a.Revision, a.Action, target, a.By, a.ExpiresAt))
	}
	return strings.Join(out, "; ")
}

// ValidateReportWithDecisionTests is called only with controller-validated test
// indexes. The original report retains failed; ordinary ValidateReport never
// trusts decision IDs supplied by a model.
func ValidateReportWithDecisionTests(kind string, stage Stage, report Report, accepted map[int]bool) error {
	copy := report
	copy.Tests = append([]TestEvidence(nil), report.Tests...)
	for i := range copy.Tests {
		if accepted[i] && copy.Tests[i].Status == "failed" {
			copy.Tests[i].Status = "passed"
		}
	}
	return ValidateReport(kind, stage, copy)
}

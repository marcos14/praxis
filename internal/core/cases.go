package core

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

// CaseContract describes observations, never permission to waive a failure. IDs are
// assigned by the controller, not a model or the guest. Version changes are explicit.
const CaseContract = "praxis-cases-v1"

type CaseResults struct {
	Total         int          `json:"total"`
	Counts        CaseCounts   `json:"counts"`
	Truncated     bool         `json:"truncated,omitempty"`
	Version       string       `json:"version"`
	State         string       `json:"state"`        // complete, incomplete, indeterminate
	ReportState   string       `json:"report_state"` // absent, valid, invalid
	Reason        string       `json:"reason,omitempty"`
	Adapter       string       `json:"adapter,omitempty"`
	ToolVersion   string       `json:"tool_version,omitempty"`
	Configuration string       `json:"configuration,omitempty"` // digest of masked configuration and official command
	Inventory     string       `json:"inventory,omitempty"`     // digest of identities and suite source revisions
	Selection     []string     `json:"selection,omitempty"`
	Cases         []CaseResult `json:"cases,omitempty"`
	Evidence      []string     `json:"evidence,omitempty"`
	// Comparable describes only the result contract. A baseline comparison must also
	// establish the same execution environment and an authorized decision scope.
	Comparable bool `json:"comparable"`
}

type CaseCounts struct {
	Passed int `json:"passed"`
	Failed int `json:"failed"`
	NotRun int `json:"not_run"`
}

// Summary bounds copies in demand feedback and proof items. The complete
// observations stay in the run and its authenticated normalized artifact.
func (r *CaseResults) Summary() *CaseResults {
	if r == nil {
		return nil
	}
	out := *r
	out.Cases = nil
	if head, _ := json.Marshal(out); len(head) > 8<<10 {
		out.Selection = nil
		out.Truncated = true
		out.Comparable = false
	}
	if head, _ := json.Marshal(out); len(head) > 8<<10 {
		out.Evidence = nil
		out.Reason = "resumo de metadados limitado; consulte a execução"
	}
	var cases []CaseResult
	for _, c := range r.Cases {
		if c.Status == "failed" && len(cases) < 20 {
			cases = append(cases, c)
		}
	}
	for _, c := range r.Cases {
		if c.Status != "failed" && len(cases) < 20 {
			cases = append(cases, c)
		}
	}
	out.Cases = cases
	for {
		b, _ := json.Marshal(out)
		if len(b) <= 32<<10 || len(out.Cases) == 0 {
			break
		}
		out.Cases = out.Cases[:len(out.Cases)-1]
	}
	out.Truncated = out.Truncated || r.Truncated || len(out.Cases) < r.Total
	if out.Truncated {
		out.Comparable = false
	}
	return &out
}

type CaseResult struct {
	CaseID           string        `json:"case_id"`
	File             string        `json:"file"`
	Suite            []string      `json:"suite"`
	Project          string        `json:"project,omitempty"`
	Variant          string        `json:"variant,omitempty"`
	Name             string        `json:"name"`
	SourceDigest     string        `json:"source_digest"`
	Status           string        `json:"status"` // passed, failed, not_run
	Reason           string        `json:"reason,omitempty"`
	FailureType      string        `json:"failure_type,omitempty"`
	Signature        string        `json:"signature,omitempty"`
	Message          string        `json:"message,omitempty"`
	DurationMS       int64         `json:"duration_ms"`
	DurationComplete bool          `json:"duration_complete"`
	Flaky            bool          `json:"flaky,omitempty"`
	ExpectedFailure  bool          `json:"expected_failure,omitempty"`
	Attempts         []CaseAttempt `json:"attempts,omitempty"`
	Evidence         []string      `json:"evidence,omitempty"`
}

type CaseAttempt struct {
	Status           string   `json:"status"`
	Reason           string   `json:"reason,omitempty"`
	FailureType      string   `json:"failure_type,omitempty"`
	Signature        string   `json:"signature,omitempty"`
	Message          string   `json:"message,omitempty"`
	DurationMS       int64    `json:"duration_ms"`
	DurationComplete bool     `json:"duration_complete"`
	Evidence         []string `json:"evidence,omitempty"`
}

func CaseDigest(v any) string {
	b, _ := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func StableCaseID(product, check, adapter, file, project string, suite []string, name, variant string) string {
	return CaseContract + ":" + CaseDigest([]any{product, check, adapter, file, project, suite, name, variant})
}

// ComparableCases is deliberately stricter than matching labels or error text.
// It does not establish an equivalent environment or authorize an exception.
func ComparableCases(a, b *CaseResults) bool {
	return a != nil && b != nil && !a.Truncated && !b.Truncated && a.Comparable && b.Comparable && a.State == "complete" && b.State == "complete" &&
		a.Version == CaseContract && b.Version == CaseContract && a.Adapter == b.Adapter &&
		a.ToolVersion == b.ToolVersion && a.Configuration != "" && a.Configuration == b.Configuration &&
		a.Inventory != "" && a.Inventory == b.Inventory
}

func (r *CaseResults) FailedIDs() []string {
	var ids []string
	if r != nil {
		for _, c := range r.Cases {
			if c.Status == "failed" && !c.ExpectedFailure {
				ids = append(ids, c.CaseID)
			}
		}
	}
	return ids
}

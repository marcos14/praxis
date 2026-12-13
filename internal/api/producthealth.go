package api

import (
	"errors"
	"net/http"

	"github.com/marcos14/praxis/internal/core"
)

// Public observations deliberately omit the frozen Product, event keys, commands
// and credential references. Evidence continues through the authenticated run routes.
type healthCheckView struct {
	Name             string            `json:"name"`
	Passed           bool              `json:"passed"`
	Skipped          bool              `json:"skipped,omitempty"`
	TimedOut         bool              `json:"timed_out,omitempty"`
	DurationMS       int64             `json:"duration_ms"`
	DurationComplete *bool             `json:"duration_complete,omitempty"`
	CaseResults      *core.CaseResults `json:"case_results,omitempty"`
}

type healthJobView struct {
	Measurement        bool                         `json:"measurement,omitempty"`
	MeasurementSeconds int                          `json:"measurement_seconds,omitempty"`
	AuthorizedBy       string                       `json:"authorized_by,omitempty"`
	ID                 string                       `json:"id"`
	RunID              string                       `json:"run_id,omitempty"`
	DemandID           string                       `json:"demand_id,omitempty"`
	CommitSHA          string                       `json:"commit_sha"`
	Role               string                       `json:"role"`
	Status             string                       `json:"status"`
	Result             string                       `json:"result,omitempty"`
	Reason             string                       `json:"reason,omitempty"`
	Environment        *core.ObservationEnvironment `json:"environment,omitempty"`
	ChargeSeconds      int                          `json:"charge_seconds"`
	ActualMS           int64                        `json:"actual_ms"`
	CreatedAt          string                       `json:"created_at"`
	StartedAt          string                       `json:"started_at,omitempty"`
	FinishedAt         string                       `json:"finished_at,omitempty"`
	NotBefore          string                       `json:"not_before,omitempty"`
	Checks             []healthCheckView            `json:"checks"`
}

func (s *Server) readableHealth(r *http.Request, job core.HealthJob) bool {
	var p core.Product
	if job.ID == "" || s.Store.Get("product", job.ProductID, &p) != nil {
		return false
	}
	if job.DemandID == "" {
		return true
	}
	var d core.Demand
	return s.Store.Get("demand", job.DemandID, &d) == nil && d.ProductID == job.ProductID && s.Engine.Readable(chatOwner(r), d)
}

func (s *Server) healthRunJob(run core.Run) (core.HealthJob, bool) {
	var job core.HealthJob
	ok := run.Stage == core.HealthStage && s.Store.Get(core.HealthKind, run.DemandID, &job) == nil && job.ID == run.DemandID && job.RunID == run.ID
	return job, ok
}

func (s *Server) productHealth(w http.ResponseWriter, r *http.Request) {
	var p core.Product
	if s.Store.Get("product", r.PathValue("id"), &p) != nil {
		problem(w, 404, errors.New("produto não encontrado"))
		return
	}
	jobs := []healthJobView{}
	observations := s.Engine.ProductHealth(p.ID)
	if id := r.URL.Query().Get("job"); id != "" {
		var requested core.HealthJob
		if s.Store.Get(core.HealthKind, id, &requested) != nil || requested.ID != id || requested.ProductID != p.ID || !s.readableHealth(r, requested) {
			problem(w, 404, errors.New("observação não encontrada"))
			return
		}
		// Applied measurement history keeps its observation reachable even after
		// it leaves the recent list. The same product and demand ACLs still apply.
		selected := []core.HealthJob{requested}
		for _, job := range observations {
			if job.ID != id && len(selected) < 100 {
				selected = append(selected, job)
			}
		}
		observations = selected
	}
	for _, job := range observations {
		if !s.readableHealth(r, job) {
			continue
		}
		v := healthJobView{Measurement: job.MeasurementProposalID != "", ID: job.ID, DemandID: job.DemandID, CommitSHA: job.CommitSHA, Role: job.Role, Status: job.Status, Result: job.Result, Reason: job.Reason, Environment: job.Environment, ChargeSeconds: job.ChargeSeconds, ActualMS: job.ActualMS, CreatedAt: job.CreatedAt, StartedAt: job.StartedAt, FinishedAt: job.FinishedAt, NotBefore: job.NotBefore, Checks: []healthCheckView{}}
		if v.Measurement {
			v.AuthorizedBy = job.AuthorizedBy
			var proposal core.RegistryProposal
			if s.Store.Get(core.RegistryProposalKind, job.MeasurementProposalID, &proposal) == nil &&
				proposal.ID == job.MeasurementProposalID && proposal.Kind == core.ProposeCheckMeasurement &&
				proposal.Status == core.ProposalApplied && proposal.ProductID == job.ProductID && proposal.MeasurementJobID == job.ID &&
				proposal.Seconds > 0 && proposal.Seconds <= core.MaxCheckTimeout {
				if measured, ok := core.FindCheck(job.Product, proposal.Check); ok && measured.TimeoutSeconds == proposal.Seconds {
					v.MeasurementSeconds = proposal.Seconds
				}
			}
		}
		var run core.Run
		if job.RunID != "" && s.Store.Get("run", job.RunID, &run) == nil && s.runReadable(r, run) {
			if owner, ok := s.healthRunJob(run); ok && owner.ID == job.ID {
				v.RunID = run.ID
				for _, c := range run.Checks {
					v.Checks = append(v.Checks, healthCheckView{Name: c.Name, Passed: c.Passed, Skipped: c.Skipped, TimedOut: c.HitLimit(), DurationMS: c.DurationMS, DurationComplete: c.DurationComplete, CaseResults: c.CaseResults.Summary()})
				}
			}
		}
		jobs = append(jobs, v)
	}
	runs, seconds := s.Engine.HealthUsage(p.ID)
	globalRuns, globalSeconds := s.Engine.HealthUsage("")
	// Only public policy limits are needed for reading observations. Context paths
	// remain in the administrative product form.
	policy := map[string]any{"enabled": false}
	if h := p.Health; h != nil {
		policy = map[string]any{"enabled": h.Enabled, "hermetic": h.Hermetic, "max_runs_per_day": h.MaxRunsPerDay, "max_seconds_per_day": h.MaxSecondsPerDay, "max_run_seconds": h.MaxRunSeconds, "drift_hours": h.DriftHours}
		validated := *h
		validated.Enabled = true
		if core.ValidateHealth(&validated) == nil {
			policy["environment_version"] = h.EnvironmentVersion
		}
	}
	respond(w, 200, map[string]any{"product_id": p.ID, "product": p.Name, "policy": policy, "capability": s.Engine.HealthCapability(p), "jobs": jobs, "limit": 100,
		"usage": map[string]int{"runs": runs, "seconds": seconds, "global_runs": globalRuns, "global_seconds": globalSeconds, "global_max_runs": 32, "global_max_seconds": 28800}})
}

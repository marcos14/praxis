package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/security"
)

// Incident views expose observed identity and authenticated evidence, never the
// frozen product, gate commands, credential references or controller paths.
type incidentArtifactView struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type incidentEvidenceView struct {
	RunID     string                 `json:"run_id"`
	DemandID  string                 `json:"demand_id,omitempty"`
	Stage     string                 `json:"stage"`
	Check     string                 `json:"check,omitempty"`
	Attempt   int                    `json:"attempt,omitempty"`
	CommitSHA string                 `json:"commit_sha,omitempty"`
	At        string                 `json:"at"`
	Artifacts []incidentArtifactView `json:"artifacts"`
	Truncated bool                   `json:"truncated,omitempty"`
}

type incidentComponentView struct {
	Class         string                       `json:"class"`
	ClassLabel    string                       `json:"class_label"`
	Check         string                       `json:"check,omitempty"`
	CaseID        string                       `json:"case_id,omitempty"`
	FailureType   string                       `json:"failure_type,omitempty"`
	Signature     string                       `json:"signature,omitempty"`
	Resources     []string                     `json:"resources,omitempty"`
	IdentityState string                       `json:"identity_state"`
	Environment   *core.ObservationEnvironment `json:"environment,omitempty"`
	Evidence      *incidentEvidenceView        `json:"evidence,omitempty"`
}

type incidentRecoveryView struct {
	Criterion   string                       `json:"criterion"`
	Target      *core.RecoveryTarget         `json:"target,omitempty"`
	Evidence    *incidentEvidenceView        `json:"evidence,omitempty"`
	Environment *core.ObservationEnvironment `json:"environment,omitempty"`
	Reason      string                       `json:"reason,omitempty"`
}

type incidentTransitionView struct {
	Status      string                `json:"status"`
	StatusLabel string                `json:"status_label"`
	At          string                `json:"at"`
	By          string                `json:"by,omitempty"`
	Reason      string                `json:"reason"`
	Target      *core.RecoveryTarget  `json:"target,omitempty"`
	Evidence    *incidentEvidenceView `json:"evidence,omitempty"`
}

type incidentProjectionKey struct{}
type incidentRunProjection struct {
	Run       core.Run
	ProductID string
	DemandID  string
	Readable  bool
}
type incidentProjection struct {
	Runs  map[string]incidentRunProjection
	Files map[string]bool
}

func withIncidentProjection(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), incidentProjectionKey{}, &incidentProjection{Runs: map[string]incidentRunProjection{}, Files: map[string]bool{}}))
}

// Cache only within one response, including negative ACL and file checks.
func (s *Server) incidentRun(r *http.Request, id string) incidentRunProjection {
	cache, _ := r.Context().Value(incidentProjectionKey{}).(*incidentProjection)
	if cache != nil {
		if v, ok := cache.Runs[id]; ok {
			return v
		}
	}
	v := incidentRunProjection{}
	defer func() {
		if cache != nil {
			cache.Runs[id] = v
		}
	}()
	if s.Store.Get("run", id, &v.Run) != nil || !s.runReadable(r, v.Run) {
		return v
	}
	v.DemandID = s.runDemandID(v.Run)
	if v.Run.Stage == core.HealthStage {
		if job, ok := s.healthRunJob(v.Run); ok {
			v.ProductID, v.Readable = job.ProductID, true
		}
	} else {
		var d core.Demand
		if s.Store.Get("demand", v.DemandID, &d) == nil && s.Engine.Readable(chatOwner(r), d) {
			v.ProductID, v.Readable = d.ProductID, true
		}
	}
	return v
}

func (s *Server) incidentEvidence(r *http.Request, product string, e *core.IncidentEvidence) *incidentEvidenceView {
	if e == nil || e.RunID == "" {
		return nil
	}
	observed := s.incidentRun(r, e.RunID)
	if !observed.Readable || observed.ProductID != product {
		return nil
	}
	run := observed.Run
	v := &incidentEvidenceView{RunID: run.ID, DemandID: observed.DemandID, Stage: core.StageNames[run.Stage], Check: e.Check, Attempt: e.Attempt, CommitSHA: e.CommitSHA, At: e.At, Truncated: e.Truncated, Artifacts: []incidentArtifactView{}}
	if run.Stage == core.HealthStage {
		v.Stage = "Saúde do produto"
	} else if run.Stage == core.ProofStage {
		v.Stage = "Prova de baseline"
	}
	root := filepath.Join(s.Engine.Root, "runs", run.ID, "output")
	cache, _ := r.Context().Value(incidentProjectionKey{}).(*incidentProjection)
	for _, name := range e.Artifacts {
		key, safe, known := run.ID+"\x00"+name, false, false
		if cache != nil {
			safe, known = cache.Files[key]
		}
		if !known {
			_, err := security.SafeFile(root, name)
			safe = err == nil
			if cache != nil {
				cache.Files[key] = safe
			}
		}
		if safe {
			v.Artifacts = append(v.Artifacts, incidentArtifactView{Name: name, URL: "/api/v1/runs/" + url.PathEscape(run.ID) + "/artifacts/" + url.PathEscape(name)})
		}
	}
	return v
}

func (s *Server) incidentFields(r *http.Request, v *recurringView, it core.RecurringCause) {
	v.Version, v.Legacy, v.PreviousID = it.Version, it.Version != core.IncidentContract || it.Component == nil, it.PreviousID
	v.Revision = it.Revision
	v.HistoryOmitted = it.HistoryOmitted
	v.RecoveryLabel = it.RecoveryLabel()
	v.Owner, v.OwnerBackup = s.Store.UserName(it.Owner), s.Store.UserName(it.OwnerBackup)
	v.CanUpdate = who(r).Can(core.PermProducts) && it.Active()
	v.CanRecover = !v.Legacy && it.Component.IdentityState == "observed" && it.Component.Groupable
	if v.Legacy && it.Status == core.RecurringResolved {
		v.StatusLabel = "Histórico: cadastro alterado; recuperação não comprovada"
	}
	if c := it.Component; c != nil {
		v.Component = &incidentComponentView{Class: c.Class, Check: c.Check, CaseID: c.CaseID, FailureType: c.FailureType, Signature: c.Signature, Resources: c.Resources, IdentityState: c.IdentityState, Environment: c.Environment, Evidence: s.incidentEvidence(r, it.ProductID, &c.Evidence)}
		v.Component.ClassLabel = map[string]string{"timeout": "Tempo esgotado", "infrastructure": "Infraestrutura", "case_failure": "Falha de caso", "unidentified_gate_failure": "Falha sem identidade de caso"}[c.Class]
		if v.Component.ClassLabel == "" {
			v.Component.ClassLabel = "Causa não delimitada"
		}
	}
	if rec := it.Recovery; rec != nil {
		v.Recovery = &incidentRecoveryView{Criterion: rec.Criterion, Target: rec.Target, Evidence: s.incidentEvidence(r, it.ProductID, rec.Evidence), Environment: rec.Environment, Reason: rec.Reason}
	}
	for _, h := range it.History {
		label := core.RecurringStateNames[h.Status]
		if v.Legacy && h.Status == core.RecurringResolved {
			label = "Histórico: cadastro alterado; recuperação não comprovada"
		}
		v.History = append(v.History, incidentTransitionView{Status: h.Status, StatusLabel: label, At: h.At, By: h.By, Reason: h.Reason, Target: h.Target, Evidence: s.incidentEvidence(r, it.ProductID, h.Evidence)})
	}
}

// A declaration records progress and an optional recovery target. It cannot
// declare resolution, waive a case, start an execution or resume a demand.
func (s *Server) updateIncident(w http.ResponseWriter, r *http.Request) {
	var in core.IncidentUpdate
	if !decode(w, r, &in) {
		return
	}
	it, err := s.Engine.UpdateIncident(r.PathValue("id"), in, who(r).Name)
	switch {
	case errors.Is(err, engine.ErrNoRecurring):
		problem(w, 404, err)
	case errors.Is(err, engine.ErrIncidentConflict):
		respond(w, 409, map[string]any{"error": err.Error(), "incident": s.recurringViewOf(withIncidentProjection(r), it, s.productNames())})
	case err != nil:
		problem(w, 400, err)
	default:
		respond(w, 200, map[string]any{"id": it.ID, "status": it.Status, "message": "Estado do incidente registrado. Nenhuma execução foi iniciada e as demandas mantêm seus bloqueios e verificações."})
	}
}

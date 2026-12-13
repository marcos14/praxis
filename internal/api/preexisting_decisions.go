package api

import (
	"database/sql"
	"errors"
	"net/http"
	"sort"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
)

// Explicit projections keep actor identifiers, request digests, private origins,
// frozen products and vault references out of decisions visible to readers.
type exactComponentView struct {
	incidentComponentView
	GateIdentity      string `json:"gate_identity,omitempty"`
	SourceDigest      string `json:"source_digest,omitempty"`
	CaseConfiguration string `json:"case_configuration,omitempty"`
	CaseAdapter       string `json:"case_adapter,omitempty"`
	CaseToolVersion   string `json:"case_tool_version,omitempty"`
}

type exactDecisionUseView struct {
	DemandID string                `json:"demand_id"`
	At       string                `json:"at"`
	Result   string                `json:"result"`
	Reason   string                `json:"reason,omitempty"`
	Evidence *incidentEvidenceView `json:"evidence,omitempty"`
}

type exactDecisionView struct {
	ID            string                 `json:"id"`
	Revision      int                    `json:"revision"`
	Action        string                 `json:"action"`
	ActionLabel   string                 `json:"action_label"`
	StatusLabel   string                 `json:"status_label"`
	Scope         string                 `json:"scope"`
	ScopeLabel    string                 `json:"scope_label"`
	WholeCheck    bool                   `json:"whole_check"`
	Effect        string                 `json:"effect"`
	Limits        string                 `json:"limits"`
	Reason        string                 `json:"reason"`
	Reviewer      string                 `json:"reviewer"`
	By            string                 `json:"by"`
	At            string                 `json:"at"`
	ExpiresAt     string                 `json:"expires_at"`
	RevokedAt     string                 `json:"revoked_at,omitempty"`
	RevokedBy     string                 `json:"revoked_by,omitempty"`
	RevokeReason  string                 `json:"revoke_reason,omitempty"`
	Supersedes    string                 `json:"supersedes,omitempty"`
	CanRevoke     bool                   `json:"can_revoke"`
	Component     exactComponentView     `json:"component"`
	Evidence      *incidentEvidenceView  `json:"evidence,omitempty"`
	Baseline      *incidentEvidenceView  `json:"baseline,omitempty"`
	Uses          []exactDecisionUseView `json:"uses"`
	UsesTotal     int                    `json:"uses_total"`
	UsesTruncated bool                   `json:"uses_truncated"`
}

type exactDecisionOptionView struct {
	Replaces       string                  `json:"replaces,omitempty"`
	ResolutionOnly bool                    `json:"resolution_only,omitempty"`
	RunID          string                  `json:"run_id"`
	Check          string                  `json:"check"`
	CaseID         string                  `json:"case_id,omitempty"`
	WholeCheck     bool                    `json:"whole_check"`
	Name           string                  `json:"name"`
	CommitSHA      string                  `json:"commit_sha"`
	Reusable       bool                    `json:"reusable"`
	BaselineRunIDs []string                `json:"baseline_run_ids"`
	Component      exactComponentView      `json:"component"`
	Evidence       *incidentEvidenceView   `json:"evidence,omitempty"`
	Baselines      []*incidentEvidenceView `json:"baselines"`
}

type exactProblemView struct {
	Item        int      `json:"item"`
	Problem     string   `json:"problem"`
	Checks      []string `json:"checks"`
	ActionLabel string   `json:"action_label,omitempty"`
	By          string   `json:"by,omitempty"`
	At          string   `json:"at,omitempty"`
}

type exactDecisionsView struct {
	Product           string                    `json:"product"`
	KindLabel         string                    `json:"kind_label"`
	Fingerprint       string                    `json:"fingerprint"`
	Items             []exactDecisionView       `json:"items"`
	Options           []exactDecisionOptionView `json:"options"`
	Problems          []exactProblemView        `json:"problems"`
	Legacy            []exactProblemView        `json:"legacy"`
	CanCreate         bool                      `json:"can_create"`
	CanProduct        bool                      `json:"can_product"`
	ItemsTotal        int                       `json:"items_total"`
	ItemsTruncated    bool                      `json:"items_truncated"`
	OptionsLimited    bool                      `json:"options_limited"`
	UsesWindowLimited bool                      `json:"uses_window_limited"`
}

func exactComponent(c core.CauseComponent) exactComponentView {
	return exactComponentView{incidentComponentView: incidentComponentView{Class: c.Class, Check: c.Check, CaseID: c.CaseID, FailureType: c.FailureType, Signature: c.Signature, Resources: c.Resources, IdentityState: c.IdentityState, Environment: c.Environment}, GateIdentity: c.GateIdentity, SourceDigest: c.SourceDigest, CaseConfiguration: c.CaseConfiguration, CaseAdapter: c.CaseAdapter, CaseToolVersion: c.CaseToolVersion}
}

func exactKindLabel(kind string) string {
	label := map[string]string{"bug": "correção", "improvement": "melhoria", "test": "teste"}[kind]
	if label == "" {
		label = "tipo original"
	}
	return label
}

func (s *Server) exactDecisionActor(r *http.Request, product string) core.DecisionActor {
	return core.DecisionActor{ID: chatOwner(r), Name: who(r).Name, Permission: core.PermDemandsDecide, ProductAuthority: s.rightsOf(r).onProduct(product)}
}

func (s *Server) exactDecisionView(r *http.Request, d core.Demand, x core.PreexistingDecision, uses exactDecisionUses, productAuthority bool) exactDecisionView {
	v := exactDecisionView{ID: x.ID, Revision: x.Revision, Action: x.Action, Scope: x.Scope, WholeCheck: x.WholeCheck, Reason: x.Reason, Reviewer: x.Reviewer, By: x.By, At: x.At, ExpiresAt: x.ExpiresAt, RevokedAt: x.RevokedAt, RevokedBy: x.RevokedBy, RevokeReason: x.RevocationReason, Component: exactComponent(x.Component), Evidence: s.incidentEvidence(r, x.ProductID, &x.Evidence), Baseline: s.incidentEvidence(r, x.ProductID, x.Baseline), Uses: []exactDecisionUseView{}}
	v.Supersedes = x.Replaces
	v.ActionLabel = "Tratar a falha delimitada fora da demanda"
	v.Effect = "A falha original permanece registrada; somente a identidade e o contexto delimitados podem ser dispensados."
	if x.WholeCheck {
		v.Effect = "Aceite manual da verificação inteira sem granularidade, somente nesta demanda e candidato. A equivalência do ambiente não foi comprovada; não é prova nem autorização de reuso."
	}
	if x.Action == core.PreexistingResolve {
		v.ActionLabel = "Resolver nesta demanda"
		v.Effect = "Correção solicitada; permanece pendente até evidência posterior completa e equivalente. Resolver não significa resolvido."
	}
	v.ScopeLabel = "Somente a demanda de origem"
	if x.Scope == "product" {
		v.ScopeLabel = "Demandas de " + d.Product.Name + " do tipo " + exactKindLabel(x.Kind) + " com falha e contexto equivalentes"
	}
	v.Limits = "Não retoma demandas, não autoriza o coordenador, não aprova proposta ou regra. Falha nova, fonte/configuração/ambiente diferentes, timeout e execução incompleta continuam bloqueando."
	v.StatusLabel = "Vigente; cada aplicação exige contexto equivalente"
	if x.WholeCheck {
		v.StatusLabel = "Vigente somente nesta demanda e candidato; ambiente não comprovado"
	} else if x.Scope == "demand" && (x.Component.Environment == nil || !x.Component.Environment.Comparable) {
		v.StatusLabel = "Vigente nesta demanda; equivalência do estado externo não comprovada"
	}
	switch {
	case x.RevokedAt != "":
		v.StatusLabel = "Revogada; não permite novas aplicações"
	case !x.Active(time.Now()):
		v.StatusLabel = "Expirada ou inválida; precisa de nova decisão"
	case !x.Covers(d, time.Now()):
		v.StatusLabel = "Declaração ou escopo mudou; precisa de nova delimitação"
	}
	v.CanRevoke = x.RevokedAt == "" && who(r).Can(core.PermDemandsDecide) && (x.Scope != "product" || productAuthority)
	if uses.Items != nil {
		v.Uses = uses.Items
	}
	v.UsesTotal = uses.Total
	v.UsesTruncated = uses.Total > len(v.Uses)
	return v
}

type exactDecisionUses struct {
	Items []exactDecisionUseView
	Total int
}

func (s *Server) exactDecisionUses(r *http.Request, d core.Demand, runs []core.Run) map[string]exactDecisionUses {
	out := map[string]exactDecisionUses{}
	readable := s.Engine.Readable(chatOwner(r), d)
	cache, _ := r.Context().Value(incidentProjectionKey{}).(*incidentProjection)
	for _, run := range runs {
		if !readable || run.DemandID != d.ID || run.Stage != core.Testing {
			continue
		}
		// DecisionUseRuns is a canonical metadata projection. Seed the response
		// cache so projecting an evidence link does not reload every case blob.
		if cache != nil {
			if _, ok := cache.Runs[run.ID]; !ok {
				cache.Runs[run.ID] = incidentRunProjection{Run: run, ProductID: d.ProductID, DemandID: d.ID, Readable: true}
			}
		}
		for _, check := range run.Checks {
			for _, use := range check.DecisionApplications {
				history := out[use.DecisionID]
				history.Total++
				if len(history.Items) >= 50 {
					out[use.DecisionID] = history
					continue
				}
				result := "Falha original registrada; aplicação da decisão nesta execução"
				if !check.Passed && !check.Waived && (check.EffectivePassed == nil || !*check.EffectivePassed) {
					result += "; outros bloqueios permanecem"
				} else {
					result += "; aceite efetivo registrado somente para essa verificação"
				}
				sha := run.OutputSHA
				if sha == "" {
					sha = run.InputSHA
				}
				if check.Environment != nil && check.Environment.CommitSHA != "" {
					sha = check.Environment.CommitSHA
				}
				ev := core.IncidentEvidence{RunID: run.ID, DemandID: d.ID, Stage: run.Stage, Check: check.Name, CommitSHA: sha, At: run.FinishedAt}
				history.Items = append(history.Items, exactDecisionUseView{DemandID: d.ID, At: use.At, Result: result, Reason: use.Reason, Evidence: s.incidentEvidence(r, d.ProductID, &ev)})
				out[use.DecisionID] = history
			}
		}
	}
	return out
}

func (s *Server) exactDecisions(r *http.Request, d core.Demand) (exactDecisionsView, error) {
	r = withIncidentProjection(r)
	v := exactDecisionsView{Product: d.Product.Name, KindLabel: exactKindLabel(d.Kind), Items: []exactDecisionView{}, Options: []exactDecisionOptionView{}, Problems: []exactProblemView{}, Legacy: []exactProblemView{}, CanCreate: who(r).Can(core.PermDemandsDecide)}
	v.CanProduct = v.CanCreate && s.rightsOf(r).onProduct(d.ProductID)
	options, err := s.Engine.PreexistingDecisionOptions(d.ID)
	if err != nil {
		return v, err
	}
	// The option fingerprint and the displayed problem indices must come from
	// the same declaration. A concurrent new analysis cannot pair its fresh CAS
	// token with the labels of the previous declaration.
	if err = s.Store.Get("demand", d.ID, &d); err != nil {
		return v, err
	}
	if core.PreexistingDecisionFingerprint(d) != options.Fingerprint {
		return v, engine.ErrPreexistingDecisionConflict
	}
	v.Fingerprint = options.Fingerprint
	v.OptionsLimited = options.Truncated
	for _, o := range options.Options {
		evidence := s.incidentEvidence(r, d.ProductID, &o.Evidence)
		if evidence == nil {
			continue
		}
		option := exactDecisionOptionView{RunID: o.RunID, Check: o.Check, CaseID: o.CaseID, WholeCheck: o.WholeCheck, Name: o.Name, CommitSHA: o.CommitSHA, Component: exactComponent(o.Component), Evidence: evidence, BaselineRunIDs: []string{}, Baselines: []*incidentEvidenceView{}}
		option.Replaces, option.ResolutionOnly = o.Replaces, o.ResolutionOnly
		for _, b := range o.Baselines {
			if ev := s.incidentEvidence(r, d.ProductID, &b); ev != nil {
				option.Baselines = append(option.Baselines, ev)
				option.BaselineRunIDs = append(option.BaselineRunIDs, ev.RunID)
			}
		}
		option.Reusable = o.Reusable && len(option.Baselines) > 0
		v.Options = append(v.Options, option)
	}
	if d.Preexisting != nil {
		for n, it := range d.Preexisting.Items {
			p := exactProblemView{Item: n, Problem: it.Problem, Checks: it.Checks, ActionLabel: core.PreexistingNames[it.Decision], By: it.By, At: it.At}
			v.Problems = append(v.Problems, p)
			if it.Decision != "" && len(it.DecisionIDs) == 0 {
				v.Legacy = append(v.Legacy, p)
			}
		}
	}
	v.CanCreate = v.CanCreate && core.Stopped(d) && len(v.Problems) > 0 && len(v.Options) > 0
	items, err := s.Engine.PreexistingDecisions(d.ID)
	if err != nil {
		return v, err
	}
	v.ItemsTotal = len(items)
	v.ItemsTruncated = len(items) > 100
	if len(items) == 0 {
		return v, nil
	}
	runs, limited, err := s.Store.DecisionUseRuns(d.ID)
	if err != nil {
		return v, err
	}
	v.UsesWindowLimited = limited
	uses := s.exactDecisionUses(r, d, runs)
	now := time.Now()
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i].Active(now), items[j].Active(now)
		if a != b {
			return a
		}
		return items[i].At > items[j].At
	})
	if len(items) > 100 {
		items = items[:100]
	}
	for _, x := range items {
		v.Items = append(v.Items, s.exactDecisionView(r, d, x, uses[x.ID], v.CanProduct))
	}
	return v, nil
}

func (s *Server) exactDecisionDemand(w http.ResponseWriter, r *http.Request) (core.Demand, bool) {
	var d core.Demand
	if s.Store.Get("demand", r.PathValue("id"), &d) != nil || !s.Engine.Readable(chatOwner(r), d) {
		problem(w, 404, errNoDemand)
		return d, false
	}
	return d, true
}

func (s *Server) preexistingDecisions(w http.ResponseWriter, r *http.Request) {
	d, ok := s.exactDecisionDemand(w, r)
	if !ok {
		return
	}
	v, err := s.exactDecisions(r, d)
	if err != nil {
		if errors.Is(err, engine.ErrPreexistingDecisionConflict) {
			problem(w, 409, err)
			return
		}
		problem(w, 500, err)
		return
	}
	respond(w, 200, v)
}

func (s *Server) createPreexistingDecision(w http.ResponseWriter, r *http.Request) {
	d, ok := s.exactDecisionDemand(w, r)
	if !ok {
		return
	}
	var in core.PreexistingDecisionInput
	if !decode(w, r, &in) {
		return
	}
	a := s.exactDecisionActor(r, d.ProductID)
	if in.Scope == "product" && !a.ProductAuthority {
		problem(w, 403, errPolicyForbidden)
		return
	}
	// This is an explicit panel/API confirmation, not a private chat transcript.
	in.Origin = "panel"
	x, err := s.Engine.CreatePreexistingDecision(d.ID, in, a)
	if errors.Is(err, engine.ErrPreexistingDecisionConflict) || errors.Is(err, engine.ErrDecisionPublicationBusy) {
		s.Store.Get("demand", d.ID, &d)
		current, readErr := s.exactDecisions(r, d)
		if readErr != nil {
			problem(w, 500, readErr)
			return
		}
		respond(w, 409, map[string]any{"error": err.Error(), "decisions": current})
		return
	}
	if err != nil {
		problem(w, 400, err)
		return
	}
	message := "Decisão delimitada registrada. Confirme o tratamento do problema na decisão da demanda; nenhuma execução foi iniciada."
	if d.Preexisting != nil && x.Item >= 0 && x.Item < len(d.Preexisting.Items) && d.Preexisting.Items[x.Item].Decision != "" {
		message = "Decisão delimitada registrada; o tratamento anterior permanece. Use a próxima ação do card para solicitar nova validação; nenhuma execução foi iniciada."
		if d.Status == "failed" {
			message = "Decisão delimitada registrada; o tratamento anterior permanece. Retome a demanda para nova validação; nenhuma execução foi iniciada."
		}
	}
	respond(w, 200, map[string]any{"decision": s.exactDecisionView(withIncidentProjection(r), d, x, exactDecisionUses{}, a.ProductAuthority), "message": message})
}

func (s *Server) revokePreexistingDecision(w http.ResponseWriter, r *http.Request) {
	d, ok := s.exactDecisionDemand(w, r)
	if !ok {
		return
	}
	var x core.PreexistingDecision
	if s.Store.Get(core.PreexistingDecisionKind, r.PathValue("decision"), &x) != nil || x.ProductID != d.ProductID || x.Kind != d.Kind || (x.Scope != "product" && x.DemandID != d.ID) {
		problem(w, 404, errors.New("decisão não encontrada"))
		return
	}
	a := s.exactDecisionActor(r, d.ProductID)
	if x.Scope == "product" && !a.ProductAuthority {
		problem(w, 403, errPolicyForbidden)
		return
	}
	var in struct {
		Revision int    `json:"revision"`
		Reason   string `json:"reason"`
	}
	if !decode(w, r, &in) {
		return
	}
	previous := x
	x, err := s.Engine.RevokePreexistingDecision(x.ID, in.Revision, in.Reason, a)
	if errors.Is(err, engine.ErrPreexistingDecisionConflict) || errors.Is(err, engine.ErrDecisionPublicationBusy) {
		if x.ID == "" {
			x = previous
		}
		respond(w, 409, map[string]any{"error": err.Error(), "decision": s.exactDecisionView(withIncidentProjection(r), d, x, exactDecisionUses{}, a.ProductAuthority)})
		return
	}
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, engine.ErrNoPreexistingDecision) {
		problem(w, 404, errors.New("decisão não encontrada"))
		return
	}
	if err != nil {
		problem(w, 400, err)
		return
	}
	respond(w, 200, map[string]any{"decision": s.exactDecisionView(withIncidentProjection(r), d, x, exactDecisionUses{}, a.ProductAuthority), "message": "Decisão revogada. O histórico e as observações originais permanecem; novas aplicações exigem decisão válida."})
}

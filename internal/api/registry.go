package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/store"
)

// The recurring causes, the proposals of a change of the registration of a product, the derived events
// and the deadline of a wait for a person (engine/recurring.go, engine/registry.go,
// engine/reevaluate.go, engine/waitdeadline.go), as the pages show them. A proposal is applied or
// dismissed only by a person who edits products (products.manage), at any level of trust of the
// coordinator, with the validations of the form of the product; a recurring cause is dismissed by who
// manages the coordinator.

type recurringView struct {
	ID             string                   `json:"id"`
	Version        string                   `json:"version,omitempty"`
	Revision       int                      `json:"revision"`
	Legacy         bool                     `json:"legacy"`
	Component      *incidentComponentView   `json:"component,omitempty"`
	Recovery       *incidentRecoveryView    `json:"recovery,omitempty"`
	RecoveryLabel  string                   `json:"recovery_label"`
	Owner          string                   `json:"owner,omitempty"`
	OwnerBackup    string                   `json:"owner_backup,omitempty"`
	History        []incidentTransitionView `json:"history,omitempty"`
	HistoryOmitted int                      `json:"history_omitted,omitempty"`
	PreviousID     string                   `json:"previous_id,omitempty"`
	CanUpdate      bool                     `json:"can_update"`
	CanRecover     bool                     `json:"can_recover"`
	ProductID      string                   `json:"product_id"`
	Product        string                   `json:"product"`
	Text           string                   `json:"text"`
	Situation      string                   `json:"situation"`
	Demands        []coordinatorDemand      `json:"demands"`
	Stops          int                      `json:"stops"`
	FirstAt        string                   `json:"first_at"`
	LastAt         string                   `json:"last_at"`
	Status         string                   `json:"status"`
	StatusLabel    string                   `json:"status_label"`
	Active         bool                     `json:"active"`
	Diagnosis      string                   `json:"diagnosis,omitempty"`
	Proposal       *proposalView            `json:"proposal,omitempty"`
	// Question is the question asked to a person about the cause, with its answer (engine/recurringask.go).
	Question *core.RecurringQuestion `json:"question,omitempty"`
	// The end: what resolved it, or who dismissed it and why.
	Resolution  string `json:"resolution,omitempty"`
	DismissedBy string `json:"dismissed_by,omitempty"`
	Reason      string `json:"reason,omitempty"`
	EndedAt     string `json:"ended_at,omitempty"`
}

type proposalView struct {
	ID          string `json:"id"`
	ProductID   string `json:"product_id"`
	Product     string `json:"product"`
	Kind        string `json:"kind"`
	KindLabel   string `json:"kind_label"`
	Text        string `json:"text"`
	Evidence    string `json:"evidence,omitempty"`
	Cited       []int  `json:"cited,omitempty"`
	Recorded    string `json:"recorded,omitempty"`
	RecordedN   int    `json:"recorded_n"`
	Origin      string `json:"origin"`
	OriginLabel string `json:"origin_label"`
	DemandID    string `json:"demand_id,omitempty"`
	RecurringID string `json:"recurring_id,omitempty"`
	Status      string `json:"status"`
	StatusLabel string `json:"status_label"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
	AppliedBy   string `json:"applied_by,omitempty"`
	AppliedAt   string `json:"applied_at,omitempty"`
	Change      string `json:"change,omitempty"`
	DismissedBy string `json:"dismissed_by,omitempty"`
	DismissedAt string `json:"dismissed_at,omitempty"`
	Reason      string `json:"reason,omitempty"`
	// CanDecide: the person may apply or dismiss it (products.manage, and it waits); NeedsOwner: applying
	// it asks who will be the responsible person.
	CanDecide              bool   `json:"can_decide"`
	NeedsOwner             bool   `json:"needs_owner,omitempty"`
	Measurement            bool   `json:"measurement,omitempty"`
	MeasurementMinSeconds  int    `json:"measurement_min_seconds,omitempty"`
	MeasurementMaxSeconds  int    `json:"measurement_max_seconds,omitempty"`
	MeasurementRequirement string `json:"measurement_requirement,omitempty"`
	MeasurementJobID       string `json:"measurement_job_id,omitempty"`
}

type reevalResultView struct {
	DemandID string `json:"demand_id"`
	Title    string `json:"title"`
	Ref      string `json:"ref,omitempty"`
	Text     string `json:"text"`
	Acted    bool   `json:"acted,omitempty"`
	Answered bool   `json:"answered,omitempty"`
}

type reevalView struct {
	ID               string             `json:"id"`
	Event            string             `json:"event"`
	Text             string             `json:"text"`
	Status           string             `json:"status"`
	StatusLabel      string             `json:"status_label"`
	CreatedAt        string             `json:"created_at"`
	FinishedAt       string             `json:"finished_at,omitempty"`
	Error            string             `json:"error,omitempty"`
	Processed        int                `json:"processed"`
	Opened           int                `json:"opened"`
	ResultsTotal     int                `json:"results_total"`
	ResultsTruncated bool               `json:"results_truncated"`
	Legacy           bool               `json:"legacy,omitempty"`
	Results          []reevalResultView `json:"results"`
}

var originNames = map[string]string{core.ProposedByRule: "O controlador, por regra, sem modelo", core.ProposedByModel: "O coordenador (modelo)", core.ProposedByAgent: "O coordenador (conta de agente)"}

var proposalStatusNames = map[string]string{core.ProposalPending: "Aguardando uma pessoa", core.ProposalApplied: "Aplicada", core.ProposalDismissed: "Descartada"}

var reevalStatusNames = map[string]string{core.ReevalQueued: "Varredura na fila", core.ReevalRunning: "Varredura em andamento", core.ReevalDone: "Varredura concluída", core.ReevalFailed: "Varredura falhou"}

// reevalViewMax bounds the derived events the Coordenador page lists.
const reevalViewMax = 20

func (s *Server) proposalView(p core.RegistryProposal, names map[string]string, canDecide bool) proposalView {
	v := proposalView{ID: p.ID, ProductID: p.ProductID, Product: names[p.ProductID], Kind: p.Kind, KindLabel: core.ProposalKindNames[p.Kind], Text: core.Capitalize(core.ProposalText(p)),
		Evidence: p.Evidence, Cited: p.Cited, Recorded: core.RecordedText(p.Recorded), RecordedN: len(p.Recorded), Origin: p.Origin, OriginLabel: originNames[p.Origin],
		DemandID: p.DemandID, RecurringID: p.RecurringID, Status: p.Status, StatusLabel: proposalStatusNames[p.Status], CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
		AppliedBy: p.AppliedBy, AppliedAt: p.AppliedAt, Change: p.Change, DismissedBy: p.DismissedBy, DismissedAt: p.DismissedAt, Reason: p.Reason,
		CanDecide: canDecide && p.Status == core.ProposalPending, NeedsOwner: p.Kind == core.ProposeOwner}
	if p.Kind == core.ProposeCheckMeasurement {
		v.Measurement = true
		v.MeasurementMinSeconds, v.MeasurementMaxSeconds = p.Current+1, core.MaxCheckTimeout
		v.MeasurementJobID = p.MeasurementJobID
		var product core.Product
		if s.Store.Get("product", p.ProductID, &product) != nil {
			v.MeasurementRequirement = "Produto não encontrado."
		} else if product.Health == nil {
			v.MeasurementRequirement = "Configure a versão do ambiente e os orçamentos de Saúde do produto; não é preciso habilitar baselines automáticos."
		} else {
			h := *product.Health
			h.Enabled = true
			v.MeasurementMaxSeconds = min(core.MaxCheckTimeout, h.MaxRunSeconds)
			if err := core.ValidateHealth(&h); err != nil {
				v.MeasurementRequirement = err.Error()
			} else if why := s.Engine.HealthCapability(product); why != "" {
				v.MeasurementRequirement = why
			} else if v.MeasurementMinSeconds > v.MeasurementMaxSeconds {
				v.MeasurementRequirement = "O orçamento por execução precisa ser maior que o limite observado. Configure Saúde do produto."
			}
		}
		if p.Status == core.ProposalApplied {
			v.StatusLabel = "Medição autorizada"
		}
	}
	return v
}

// A human authorizes one bounded observation. This never edits a product limit.
func (s *Server) measureProposal(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Seconds int `json:"seconds"`
	}
	if !decode(w, r, &in) {
		return
	}
	job, err := s.Engine.AuthorizeMeasurement(r.PathValue("id"), in.Seconds, who(r).Name, ownerOf(r))
	switch {
	case errors.Is(err, engine.ErrNoProposalDoc):
		problem(w, 404, err)
	case err != nil:
		problem(w, 400, err)
	default:
		respond(w, 200, map[string]any{"job_id": job.ID, "product_id": job.ProductID, "message": "Medição autorizada para uma execução. Os limites do cadastro e da demanda permanecem iguais."})
	}
}

// proposalViews are the proposals of a product (empty: every product): the pending ones and the ones
// decided in the last 30 days.
func (s *Server) proposalViews(r *http.Request, productID string) []proposalView {
	names := s.productNames()
	can := who(r).Can(core.PermProducts)
	since := time.Now().AddDate(0, 0, -issueDays).UTC().Format(time.RFC3339Nano)
	out := []proposalView{}
	for _, p := range s.Engine.RegistryProposals(productID) {
		if p.Status != core.ProposalPending && p.UpdatedAt < since {
			continue
		}
		out = append(out, s.proposalView(p, names, can))
	}
	return out
}

// recurringViews are the recurring causes of a product (empty: every product), the open first, then
// the ones that ended in the last 30 days.
func (s *Server) recurringViews(r *http.Request, productID string) []recurringView {
	since := time.Now().AddDate(0, 0, -issueDays).UTC().Format(time.RFC3339Nano)
	return s.recurringViewsSince(r, productID, since)
}

func (s *Server) recurringViewsSince(r *http.Request, productID, since string) []recurringView {
	r = withIncidentProjection(r)
	names := s.productNames()
	out := []recurringView{}
	for _, it := range s.Engine.RecurringCauses() {
		if (productID != "" && it.ProductID != productID) || (!it.Active() && it.Ended() < since) {
			continue
		}
		out = append(out, s.recurringViewOf(r, it, names))
	}
	return out
}

func (s *Server) recurringViewOf(r *http.Request, it core.RecurringCause, names map[string]string) recurringView {
	v := recurringView{ID: it.ID, ProductID: it.ProductID, Product: names[it.ProductID], Text: it.Text, Situation: core.SituationNames[it.Situation], Demands: []coordinatorDemand{},
		Stops: len(it.Stops), FirstAt: it.FirstAt, LastAt: it.LastAt, Status: it.Status, StatusLabel: core.RecurringStateNames[it.Status], Active: it.Active(), Diagnosis: it.Diagnosis,
		Resolution: it.Resolution, DismissedBy: it.DismissedBy, Reason: it.Reason, EndedAt: it.Ended(), Question: it.Question}
	s.incidentFields(r, &v, it)
	for _, id := range it.Demands {
		var d core.Demand
		if s.Store.Get("demand", id, &d) == nil {
			v.Demands = append(v.Demands, coordinatorDemand{ID: d.ID, Title: d.Title, Ref: d.Ref})
		}
	}
	var p core.RegistryProposal
	if it.ProposalID != "" && s.Store.Get(core.RegistryProposalKind, it.ProposalID, &p) == nil {
		pv := s.proposalView(p, names, false)
		v.Proposal = &pv
	}
	return v
}

// reevaluationViews are the latest derived events, the most recent first.
func (s *Server) reevaluationViews() ([]reevalView, int, error) {
	list, total, err := s.Store.ReevaluationsRecent(reevalViewMax)
	if err != nil {
		return nil, 0, err
	}
	out := []reevalView{}
	demands := map[string]core.Demand{}
	for _, re := range list {
		v := reevalView{ID: re.ID, Event: core.ReevalEventNames[re.Event], Text: re.Text, Status: re.Status, StatusLabel: reevalStatusNames[re.Status], CreatedAt: re.CreatedAt,
			FinishedAt: re.FinishedAt, Error: re.Error, Processed: re.Processed, Opened: re.Opened, ResultsTotal: max(re.Opened, len(re.Results)),
			ResultsTruncated: re.ResultsTruncated || len(re.Results) > store.ReevaluationResults, Legacy: re.Opened == 0 && len(re.Results) > 0, Results: []reevalResultView{}}
		for i, x := range re.Results {
			if i == store.ReevaluationResults {
				break
			}
			d, ok := demands[x.DemandID]
			if !ok {
				s.Store.Get("demand", x.DemandID, &d)
				demands[x.DemandID] = d
			}
			v.Results = append(v.Results, reevalResultView{DemandID: x.DemandID, Title: d.Title, Ref: d.Ref, Text: x.Text, Acted: x.Acted, Answered: x.Answered})
		}
		out = append(out, v)
	}
	return out, total, nil
}

// listProposals: GET /registry/proposals, the proposals of every product (the pending ones and the ones
// decided in the last 30 days), for the page Produtos.
func (s *Server) listProposals(w http.ResponseWriter, r *http.Request) {
	respond(w, 200, map[string]any{"proposals": s.proposalViews(r, "")})
}

// productRegistry: GET /products/{id}/registry, the proposals and the recurring causes of a product and
// its deadline of a wait for a person, for the page of the product.
func (s *Server) productRegistry(w http.ResponseWriter, r *http.Request) {
	var p core.Product
	if err := s.Store.Get("product", r.PathValue("id"), &p); err != nil {
		problem(w, 404, errors.New("produto não encontrado"))
		return
	}
	respond(w, 200, map[string]any{"proposals": s.proposalViews(r, p.ID), "recurring": s.recurringViews(r, p.ID), "wait_deadline_days": p.WaitDeadlineDays,
		"wait_deadline_max": core.MaxWaitDeadlineDays, "wait_deadline_at": p.WaitDeadlineAt})
}

// applyProposal: POST /registry/proposals/{id}/apply applies a proposal of a change of the registration,
// by the click of a person who edits products, with the validations of the form of the product (owner:
// who will be the responsible person, for a proposal of one).
func (s *Server) applyProposal(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Owner string `json:"owner"`
	}
	if !decode(w, r, &in) {
		return
	}
	s.productMu.Lock()
	defer s.productMu.Unlock()
	products, err := store.List[core.Product](s.Store, "product")
	if err != nil {
		problem(w, 500, err)
		return
	}
	p, product, err := s.Engine.ApplyRegistryProposal(r.PathValue("id"), strings.TrimSpace(in.Owner), who(r).Name, ownerOf(r), func(p *core.Product) error {
		return s.validateProduct(p, products)
	})
	switch {
	case errors.Is(err, engine.ErrNoProposalDoc):
		problem(w, 404, err)
	case err != nil:
		problem(w, 400, err)
	default:
		s.Store.Event("", "product_saved", who(r).Name+" · "+product.Name)
		respond(w, 200, map[string]any{"proposal": s.proposalView(p, s.productNames(), true), "message": "Cadastro do produto " + product.Name + " ajustado: " + p.Change + "."})
	}
}

// dismissProposal: POST /registry/proposals/{id}/dismiss dismisses a proposal, with a reason.
func (s *Server) dismissProposal(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
	}
	if !decode(w, r, &in) {
		return
	}
	p, err := s.Engine.DismissRegistryProposal(r.PathValue("id"), in.Reason, who(r).Name)
	switch {
	case errors.Is(err, engine.ErrNoProposalDoc):
		problem(w, 404, err)
	case err != nil:
		problem(w, 400, err)
	default:
		respond(w, 200, map[string]any{"proposal": s.proposalView(p, s.productNames(), true), "message": "Proposta descartada."})
	}
}

// dismissRecurring: POST /registry/recurring/{id}/dismiss ends a recurring cause by the decision of who
// manages the coordinator, with a reason.
func (s *Server) dismissRecurring(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
	}
	if !decode(w, r, &in) {
		return
	}
	it, err := s.Engine.DismissRecurring(r.PathValue("id"), in.Reason, who(r).Name)
	switch {
	case errors.Is(err, engine.ErrNoRecurring):
		problem(w, 404, err)
	case err != nil:
		problem(w, 400, err)
	default:
		respond(w, 200, map[string]any{"id": it.ID, "status": it.Status, "message": "Causa recorrente descartada."})
	}
}

// demandRegistry adds to the view of the page of a demand the recurring cause of its stop and the
// deadline of its wait, when there are.
func (s *Server) demandRegistry(r *http.Request, view map[string]any, d core.Demand) {
	if !core.Stopped(d) {
		return
	}
	if stop, _ := s.Store.LastEventID(d.ID, core.StopKinds...); stop > 0 {
		r = withIncidentProjection(r)
		names := s.productNames()
		items := []recurringView{}
		components := map[string]bool{}
		for _, it := range s.Engine.RecurringsOf(d, stop) {
			items = append(items, s.recurringViewOf(r, it, names))
			if it.Component != nil {
				components[it.Component.ID] = true
			}
		}
		view["recurrings"] = items
		if len(items) == 1 {
			view["recurring"] = items[0]
		}
		if cause, _, ok := s.Engine.CauseOf(d.ID, stop); ok && cause.ComponentVersion != "" {
			unshared := 0
			for _, c := range cause.Components {
				if !components[c.ID] {
					unshared++
				}
			}
			view["recurring_coverage"] = map[string]any{"components_total": cause.ComponentsTotal, "components_truncated": cause.ComponentsTruncated, "unshared_components": unshared}
		}
	}
	if w, ok := s.Engine.WaitDeadlineOf(d); ok {
		view["wait_deadline"] = deadlineView(w)
	}
}

// deadlineView is the deadline of a wait for the screens: when the demand will be ended, in words.
func deadlineView(w core.WaitDeadline) map[string]any {
	return map[string]any{"days": w.Days, "since": w.Since, "due_at": w.DueAt, "half_at": w.HalfAt, "before_at": w.BeforeAt, "text": core.DeadlineText(w, time.Now())}
}

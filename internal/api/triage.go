package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/store"
)

// Triage of the cards of the boards (decision 36): what the controller captured and an agent
// triaged is read here, and a human with demands.decide approves (the card becomes a demand, as
// in the import of cards), rejects or changes a grade. Reading is open to anyone authenticated,
// like the board. Nothing here writes to the provider: the engine writes the decisions and the order to
// the cards afterwards, when the write back of the product is on (engine/writeback.go), and here
// one asks it to try again.

// triageFilter checks the address of the board in the triage of a product.
func triageFilter(p core.Product) error {
	if p.Triage == nil || p.Triage.Filter == "" {
		return nil
	}
	if err := forge.CheckCardFilter(p, p.Triage.Filter); err != nil {
		return errors.New("triagem: " + err.Error())
	}
	return nil
}

// triageProduct is what the page of the triage shows of a product whose triage is on.
type triageProduct struct {
	ID         string               `json:"id"`
	Name       string               `json:"name"`
	DailyLimit int                  `json:"daily_limit"`
	Capture    *engine.CaptureState `json:"capture,omitempty"`
	// Write: the decisions and the order of the cards go to the board (decision 37).
	Write bool `json:"write"`
	// Deep: the cards get the deep triage (decision 114); Wait is why the next one did not start.
	Deep bool   `json:"deep,omitempty"`
	Wait string `json:"wait,omitempty"`
}

// intakes lists the cards in triage, the ones waiting for a decision first, by score, filtered and
// in pages as the address asks (triagelist.go). The long texts of the cards stay in the detail.
func (s *Server) intakes(w http.ResponseWriter, r *http.Request) {
	q, err := parseIntakeQuery(r.URL.Query())
	if err != nil {
		problem(w, 400, err)
		return
	}
	list, err := store.List[core.Intake](s.Store, "intake")
	if err != nil {
		problem(w, 500, err)
		return
	}
	out := listIntakes(list, q)
	products, err := store.List[core.Product](s.Store, "product")
	if err != nil {
		problem(w, 500, err)
		return
	}
	captures, waits := s.Engine.Captures(), s.Engine.TriageWaits()
	on := []triageProduct{}
	for _, p := range products {
		if !p.Triaging() {
			continue
		}
		t := triageProduct{ID: p.ID, Name: p.Name, DailyLimit: p.Triage.DailyLimit, Write: p.Writing(), Deep: p.DeepTriaging(), Wait: waits[p.ID]}
		if c, ok := captures[p.ID]; ok {
			t.Capture = &c
		}
		on = append(on, t)
	}
	respond(w, 200, struct {
		intakeListing
		Products []triageProduct `json:"products"`
	}{out, on})
}

// intakeRun is a triage of the card as its page lists it.
type intakeRun struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	Agent      string `json:"agent"`
	Harness    string `json:"harness"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
	Error      string `json:"error,omitempty"`
	// Of a deep triage (decision 114): the time ended and the agent delivered what it had, the
	// corrections of the report, and what the harness informed of every opening of the agent.
	// CostUSD is an estimate, at the prices of the API; absent when it informed none.
	Deep    bool     `json:"deep,omitempty"`
	Partial bool     `json:"partial,omitempty"`
	Repairs int      `json:"repairs,omitempty"`
	Turns   int      `json:"turns,omitempty"`
	CostUSD *float64 `json:"cost_usd,omitempty"`
}

// intake answers one card in triage, whole, with its history and its triages.
func (s *Server) intake(w http.ResponseWriter, r *http.Request) {
	var in core.Intake
	if err := s.Store.Get("intake", r.PathValue("id"), &in); err != nil {
		problem(w, 404, engine.ErrIntakeMissing)
		return
	}
	events, err := s.Store.Events(in.ID, 0)
	if err != nil {
		problem(w, 500, err)
		return
	}
	all, err := s.Store.Runs(in.ID)
	if err != nil {
		problem(w, 500, err)
		return
	}
	runs := []intakeRun{}
	for _, run := range all {
		var agent core.Agent
		s.Store.Get("agent", run.AgentID, &agent)
		item := intakeRun{ID: run.ID, Status: run.Status, Agent: agent.Name, Harness: run.Harness, StartedAt: run.StartedAt, FinishedAt: run.FinishedAt, Error: run.Error}
		if run.TriageMode == core.TriageDeep {
			item.Deep, item.Partial, item.Repairs = true, run.Partial != nil, len(run.Repairs)
			item.Turns, item.CostUSD = core.UsageTotal(run.Usage)
		}
		runs = append(runs, item)
	}
	var p core.Product
	known := s.Store.Get("product", in.ProductID, &p) == nil
	writing := known && p.Writing() || in.Write != nil && in.Write.Explicit
	answer := map[string]any{"intake": in, "events": events, "runs": runs, "writing": writing, "deep": known && p.DeepTriaging()}
	if in.Triage != nil {
		// The quartile is of the card among the others of its product: the page of the card has no list.
		if all, err := store.List[core.Intake](s.Store, "intake"); err == nil {
			if n := intakeQuartiles(all)[in.ID]; n > 0 {
				answer["quartile"] = n
			}
		}
	}
	if in.Triage != nil && in.Triage.Deep {
		// The dossier stays in the run of the opinion; the captures it cites, in the artifacts of the runs.
		var run core.Run
		if s.Store.Get("run", in.Triage.RunID, &run) == nil && run.Report != nil && run.Report.Triage != nil {
			answer["dossier"] = run.Report.Triage.Dossier
		}
		if in.Status == core.IntakeTriaged {
			answer["conclusion"] = engine.ConclusionComment(in, who(r).Name, "")
		}
	}
	respond(w, 200, answer)
}

// intakeProblem answers a refused action on a card in triage.
func intakeProblem(w http.ResponseWriter, err error) {
	var ref refError
	var mention *core.MentionError
	switch {
	case errors.Is(err, engine.ErrIntakeMissing):
		problem(w, 404, err)
	case errors.Is(err, engine.ErrIntakeRunning), errors.Is(err, engine.ErrIntakeDecided), errors.As(err, &ref), errors.Is(err, errCardTaken), errors.Is(err, engine.ErrWriteOff), errors.Is(err, engine.ErrNothingToWrite),
		errors.Is(err, engine.ErrNotDeep), errors.Is(err, engine.ErrDeepOff), errors.Is(err, engine.ErrNotTriaging), errors.Is(err, engine.ErrStopShallow):
		problem(w, 409, err)
	case errors.As(err, &mention):
		problem(w, 400, err)
	default:
		problem(w, 400, err)
	}
}

var errCardTaken = errors.New("este card já é uma demanda")

// approveIntake approves a card: it becomes a demand of the backlog of its product, with the
// text captured from the board (never one sent by the browser), the number of the card as its
// ref and the score of the triage, which orders it in the queue.
func (s *Server) approveIntake(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind           string `json:"kind"` // bug or improvement, required like in any demand
		VisualProposal bool   `json:"visual_proposal"`
		Paused         bool   `json:"paused"`
		Priority       bool   `json:"priority"`
		Text           string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := core.ValidateKind(in.Kind, in.VisualProposal); err != nil {
		problem(w, 400, err)
		return
	}
	by := who(r).Name
	// The check that the card is not a demand yet and its creation are one step, as in the import.
	s.importMu.Lock()
	defer s.importMu.Unlock()
	intake, d, err := s.Engine.ApproveIntake(r.PathValue("id"), in.Text, by, func(card core.Intake) (core.Demand, error) {
		var p core.Product
		if err := s.Store.Get("product", card.ProductID, &p); err != nil || !p.Enabled || p.ReferenceOnly {
			return core.Demand{}, fmt.Errorf("o produto %s não está mais cadastrado, está inativo ou é só de referência: não recebe demandas", card.ProductName)
		}
		imported, err := s.importedCards()
		if err != nil {
			return core.Demand{}, err
		}
		if old, ok := imported[card.Card.Key()]; ok && core.Holds(old, in.Kind) {
			return old, errCardTaken
		}
		c := card.Card
		title, description, acceptance := cardRequest(forge.Card{ID: c.ID, Title: c.Title, Description: c.Description, Acceptance: c.Acceptance})
		mentions, err := s.mentions(p, nil, nil, title, description, acceptance)
		if err != nil {
			return core.Demand{}, err
		}
		d := newDemand(p, title, description, acceptance, in.Kind, in.VisualProposal, routing(p, nil), mentions, by, in.Paused, in.Priority)
		d.Owner = ownerOf(r)
		d.External = &core.ExternalCard{Provider: c.Provider, Base: c.Base, Project: c.Project, ID: c.ID, Type: c.Type, URL: c.URL}
		d.Ref = strconv.Itoa(c.ID)
		d.NameBranch()
		message := fmt.Sprintf("Demanda criada pela triagem do card %d (%s), aprovado por %s, %s", c.ID, c.Type, by, kindNames[in.Kind])
		if card.Triage != nil {
			d.Score = card.Triage.Score
			message += ", score " + strings.Replace(strconv.FormatFloat(d.Score, 'f', 1, 64), ".", ",", 1)
		} else {
			message += ", sem triagem concluída"
		}
		if other, err := s.refInUse(p.ID, d.Ref, "", in.Kind); err != nil || other != nil {
			if err == nil {
				err = refConflict(d.Ref, *other)
			}
			return core.Demand{}, err
		}
		if d, _, err = s.Store.CreateDemand(d, "", ""); err != nil {
			return core.Demand{}, err
		}
		if in.VisualProposal {
			message += ", com pedido de proposta visual"
		}
		if in.Paused {
			message += ", em espera"
		}
		if in.Priority {
			message += ", com prioridade"
		}
		if len(d.Mentions) > 0 {
			message += ", mencionando as fontes de consulta " + core.MentionList(d.Mentions)
		}
		s.Store.Event(d.ID, "created", message+".")
		return d, nil
	})
	if err != nil {
		intakeProblem(w, err)
		return
	}
	respond(w, 200, map[string]any{"intake": intake, "demand_id": d.ID})
}

// rejectIntake rejects a card, with the reason.
func (s *Server) rejectIntake(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	intake, err := s.Engine.RejectIntake(r.PathValue("id"), in.Text, who(r).Name)
	if err != nil {
		intakeProblem(w, err)
		return
	}
	respond(w, 200, map[string]any{"intake": intake})
}

// gradeIntake replaces grades of the agent by the ones of a human, with the reason.
func (s *Server) gradeIntake(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Grades map[string]int `json:"grades"`
		Text   string         `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	intake, err := s.Engine.GradeIntake(r.PathValue("id"), in.Grades, in.Text, who(r).Name)
	if err != nil {
		intakeProblem(w, err)
		return
	}
	respond(w, 200, map[string]any{"intake": intake})
}

// retriage sends a card back to the queue of the triage.
func (s *Server) retriage(w http.ResponseWriter, r *http.Request) {
	intake, err := s.Engine.Retriage(r.PathValue("id"), who(r).Name)
	if err != nil {
		intakeProblem(w, err)
		return
	}
	respond(w, 200, map[string]any{"intake": intake})
}

// deepenIntake sends a card back to the deep triage with what is missing (decision 114).
func (s *Server) deepenIntake(w http.ResponseWriter, r *http.Request) {
	s.intakeText(w, r, s.Engine.DeepenIntake)
}

// concludeIntake closes the deep triage of a card without making a demand.
func (s *Server) concludeIntake(w http.ResponseWriter, r *http.Request) {
	s.intakeText(w, r, s.Engine.ConcludeIntake)
}

func (s *Server) intakeText(w http.ResponseWriter, r *http.Request, act func(id, text, by string) (core.Intake, error)) {
	var in struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	intake, err := act(r.PathValue("id"), in.Text, who(r).Name)
	if err != nil {
		intakeProblem(w, err)
		return
	}
	respond(w, 200, map[string]any{"intake": intake})
}

// stopIntake stops the deep triage of a card that runs now.
func (s *Server) stopIntake(w http.ResponseWriter, r *http.Request) {
	intake, err := s.Engine.StopIntake(r.PathValue("id"), who(r).Name)
	if err != nil {
		intakeProblem(w, err)
		return
	}
	respond(w, 200, map[string]any{"intake": intake})
}

// captureCards reads the board of a product now, without waiting for the next capture.
func (s *Server) captureCards(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), cardTime)
	defer cancel()
	state, err := s.Engine.CaptureCards(ctx, r.PathValue("id"))
	switch {
	case errors.Is(err, engine.ErrTriageOff):
		problem(w, 409, err)
	case err != nil && state.Error == "produto não encontrado":
		problem(w, 404, err)
	case err != nil:
		respond(w, http.StatusBadGateway, map[string]string{"error": state.Error})
	default:
		respond(w, 200, state)
	}
}

// retryCardWrite asks for the writes still pending in the card to be tried now.
func (s *Server) retryCardWrite(w http.ResponseWriter, r *http.Request) {
	intake, err := s.Engine.RetryCardWrite(r.PathValue("id"), who(r).Name)
	if err != nil {
		intakeProblem(w, err)
		return
	}
	respond(w, 200, map[string]any{"intake": intake})
}

// retryCardLink asks for the link of the PR of a demand to its card to be tried now.
func (s *Server) retryCardLink(w http.ResponseWriter, r *http.Request) {
	d, err := s.Engine.RetryCardLink(r.PathValue("id"), who(r).Name)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		problem(w, 404, errors.New("demanda não encontrada"))
	case errors.Is(err, engine.ErrNoCardLink):
		problem(w, 409, err)
	case err != nil:
		problem(w, 500, err)
	default:
		respond(w, 200, map[string]any{"card_link": d.CardLink})
	}
}

// retryCardRefinement asks for the refinement of a demand still pending in its card (decision 38)
// to be written now.
func (s *Server) retryCardRefinement(w http.ResponseWriter, r *http.Request) {
	d, err := s.Engine.RetryCardRefinement(r.PathValue("id"), who(r).Name)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		problem(w, 404, errors.New("demanda não encontrada"))
	case errors.Is(err, engine.ErrNoCardRefinement), errors.Is(err, engine.ErrWriteOff):
		problem(w, 409, err)
	case err != nil:
		problem(w, 500, err)
	default:
		respond(w, 200, map[string]any{"card_refinement": d.CardRefinement})
	}
}

package api

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/store"
)

// refInUse returns the demand of the product, not cancelled, that already uses the ref (the
// board number or the internal ID that names the branch). Letter case does not tell refs apart:
// some providers do not tell branches apart by it. except is a demand that does not count.
func (s *Server) refInUse(productID, ref, except, kind string) (*core.Demand, error) {
	if ref == "" {
		return nil, nil
	}
	ds, err := store.List[core.Demand](s.Store, "demand")
	if err != nil {
		return nil, err
	}
	for _, d := range ds {
		if d.ProductID == productID && d.ID != except && core.Holds(d, kind) && strings.EqualFold(d.Ref, ref) {
			return &d, nil
		}
	}
	return nil, nil
}

// refError is a refused ref (in use, or of a card): a conflict, not a server failure.
type refError struct{ error }

var errRefFromCard = refError{errors.New("o ID de uma demanda importada de um card é o número do card e não muda")}

func refConflict(ref string, other core.Demand) error {
	return refError{fmt.Errorf("o ID %s já é usado pela demanda “%s” (%s) deste produto; o ID dá o nome da branch e não pode se repetir (só uma demanda cancelada libera o ID; uma demanda de teste também pode usar o ID de uma demanda já encerrada)", ref, other.Title, other.ID)}
}

// guide records a human guidance and resumes a stopped demand (engine.Guide).
func (s *Server) guide(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text     string `json:"text"`
		Strategy string `json:"strategy"` // optional: core.Strategies; empty is other
	}
	if !decode(w, r, &in) {
		return
	}
	if _, err := core.CleanDecisionText(in.Text, true); err != nil {
		problem(w, 400, err)
		return
	}
	if _, err := core.CleanStrategy(in.Strategy, false); err != nil {
		problem(w, 400, err)
		return
	}
	a, done, ok := s.decisionActor(w, r, core.ActGuide)
	if !ok {
		return
	}
	d, err := s.Engine.Execute(r.Context(), engine.Action{Kind: core.ActGuide, Demand: r.PathValue("id"), Text: in.Text, Strategy: in.Strategy}, a)
	if err == nil {
		act := core.Decision(core.ActGuide, d.ID, 0, in.Text, nil)
		act.Strategy = in.Strategy
		done(act)
	}
	decided(w, d, err)
}

// strategyChoices are the strategies of a guidance, each with its name and meaning, for the forms.
func strategyChoices() []map[string]string {
	out := []map[string]string{}
	for _, s := range core.Strategies {
		out = append(out, map[string]string{"id": s, "name": core.StrategyNames[s], "meaning": core.StrategyMeanings[s]})
	}
	return out
}

// templateFieldChoices are the fields of an authorization template, each with what it becomes.
func templateFieldChoices() []map[string]string {
	out := []map[string]string{}
	for _, f := range core.TemplateFields {
		out = append(out, map[string]string{"field": "{" + f + "}", "text": core.TemplateFieldNames[f]})
	}
	return out
}

// nextRoute moves the stopped authoring stage to the next rung of the route of the product and
// resumes the demand, with an optional guidance (engine.NextRoute): POST /demands/{id}/next-route.
func (s *Server) nextRoute(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text     string `json:"text"`
		Strategy string `json:"strategy"`
	}
	if !decode(w, r, &in) {
		return
	}
	if _, err := core.CleanDecisionText(in.Text, false); err != nil {
		problem(w, 400, err)
		return
	}
	if _, err := core.CleanStrategy(in.Strategy, false); err != nil {
		problem(w, 400, err)
		return
	}
	a, done, ok := s.decisionActor(w, r, core.ActNextRoute)
	if !ok {
		return
	}
	d, err := s.Engine.Execute(r.Context(), engine.Action{Kind: core.ActNextRoute, Demand: r.PathValue("id"), Text: in.Text, Strategy: in.Strategy}, a)
	if err == nil {
		act := core.Decision(core.ActNextRoute, d.ID, 0, in.Text, nil)
		act.Strategy = in.Strategy
		done(act)
	}
	decided(w, d, err)
}

// giveUp ends a stopped demand without conclusion, with the reason (engine.GiveUp): POST
// /demands/{id}/give-up.
func (s *Server) giveUp(w http.ResponseWriter, r *http.Request) {
	s.exit(w, r, core.ActGiveUp, core.CleanGiveUpText)
}

// reopen puts a demand ended without conclusion back where it stopped, with a guidance (engine.Reopen):
// POST /demands/{id}/reopen. Only a person.
func (s *Server) reopen(w http.ResponseWriter, r *http.Request) {
	s.exit(w, r, core.ActReopen, core.CleanReopenText)
}

// exit runs give_up or reopen, whose text is required, by the catalog (engine.Execute).
func (s *Server) exit(w http.ResponseWriter, r *http.Request, action string, clean func(string) (string, error)) {
	var in struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	text, err := clean(in.Text)
	if err != nil {
		problem(w, 400, err)
		return
	}
	a, done, ok := s.decisionActor(w, r, action)
	if !ok {
		return
	}
	d, err := s.Engine.Execute(r.Context(), engine.Action{Kind: action, Demand: r.PathValue("id"), Text: text}, a)
	if err == nil {
		done(core.Decision(action, d.ID, 0, text, nil))
	}
	decided(w, d, err)
}

// move puts the card in another column by a human decision (engine.Move).
func (s *Server) move(w http.ResponseWriter, r *http.Request) {
	var in struct {
		To   string `json:"to"` // testing, review or done
		Text string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	if _, ok := core.MoveNames[in.To]; !ok {
		problem(w, 400, errors.New("coluna inválida: use testing, review ou done"))
		return
	}
	if _, err := core.CleanDecisionText(in.Text, true); err != nil {
		problem(w, 400, err)
		return
	}
	d, err := s.Engine.Execute(r.Context(), engine.Action{Kind: core.ActMove, Demand: r.PathValue("id"), To: in.To, Text: in.Text}, actor(r))
	decided(w, d, err)
}

func decided(w http.ResponseWriter, d core.Demand, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		problem(w, 404, errors.New("demanda não encontrada"))
	case err != nil:
		problem(w, 409, err)
	default:
		respond(w, 200, d)
	}
}

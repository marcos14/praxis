package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

// Import of chosen cards to the triage of a product (decision 116): the listing says, of each card
// a filter selects, whether it can enter the triage, and the import puts the chosen ones in the
// queue. The filter here is the one of the person, with the same forms the import of demands
// takes (an address of a board, of a query, of a card, or the numbers); the filter of the
// registration of the product is not changed.

// triageCards lists the cards a filter selects and where each one stands for the triage.
func (s *Server) triageCards(w http.ResponseWriter, r *http.Request) {
	p, token, ok := s.cardProduct(w, r)
	if !ok {
		return
	}
	if !p.Triaging() {
		problem(w, 409, engine.ErrTriageOff)
		return
	}
	filter := r.URL.Query().Get("filter")
	if len(filter) > 8000 {
		problem(w, 400, errors.New("filtro excede 8.000 caracteres"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), cardTime)
	defer cancel()
	list, err := s.cardClient().Cards(ctx, p, token, filter)
	if err != nil {
		cardProblem(w, err, token)
		return
	}
	demands, err := s.importedCards()
	if err != nil {
		problem(w, 500, err)
		return
	}
	intakes, err := store.List[core.Intake](s.Store, "intake")
	if err != nil {
		problem(w, 500, err)
		return
	}
	known := map[string]core.Intake{}
	for _, in := range intakes {
		known[in.Card.Key()] = in
	}
	type view struct {
		forge.Card
		// Situation: new (it can be imported), triage (it already is in the triage of this product),
		// other (in the triage of another product: IntakeStatus says how it is there, and one
		// rejected there can be imported, decision 119) or demand (it is a demand not cancelled).
		Situation    string      `json:"situation"`
		IntakeID     string      `json:"intake_id,omitempty"`
		IntakeStatus string      `json:"intake_status,omitempty"`
		Product      string      `json:"product,omitempty"`
		Demand       *cardDemand `json:"demand,omitempty"`
	}
	cards := []view{}
	for _, c := range list.Cards {
		v, key := view{Card: c, Situation: "new"}, core.CardKey("azure", p.ForgeURL, c.ID)
		if d, ok := demands[key]; ok && d.Status != "cancelled" {
			v.Situation, v.Demand = "demand", &cardDemand{ID: d.ID, Title: d.Title, Status: d.Status, Product: d.Product.Name}
		} else if in, ok := known[key]; ok && in.ProductID != p.ID {
			v.Situation, v.Product, v.IntakeStatus = "other", in.ProductName, in.Status
		} else if ok {
			v.Situation, v.IntakeID, v.IntakeStatus = "triage", in.ID, in.Status
		}
		cards = append(cards, v)
	}
	respond(w, 200, map[string]any{"cards": cards, "truncated": list.Truncated, "limit": forge.CardLimit})
}

// importTriageCards puts the chosen cards in the queue of the triage of the product.
func (s *Server) importTriageCards(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Cards []int `json:"cards"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.Cards) == 0 || len(in.Cards) > forge.CardImportLimit {
		problem(w, 400, fmt.Errorf("informe de 1 a %d cards por importação", forge.CardImportLimit))
		return
	}
	seen := map[int]bool{}
	for _, id := range in.Cards {
		if id <= 0 || seen[id] {
			problem(w, 400, fmt.Errorf("card inválido ou repetido: %d", id))
			return
		}
		seen[id] = true
	}
	p, token, ok := s.cardProduct(w, r)
	if !ok {
		return
	}
	if !p.Triaging() {
		problem(w, 409, engine.ErrTriageOff)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), cardTime)
	defer cancel()
	results, err := s.Engine.ImportCards(ctx, p.ID, in.Cards, who(r).Name)
	switch {
	case errors.Is(err, engine.ErrTriageOff):
		problem(w, 409, err)
	case err != nil:
		respond(w, http.StatusBadGateway, map[string]string{"error": security.Redact(err.Error(), security.CredentialValues(token)...)})
	default:
		respond(w, 200, map[string]any{"results": results})
	}
}

package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/security"
)

// The card of a demand follows the demand in the boards of Azure DevOps (decision 112), and the
// demand follows its PR/MR after it opens (decision 111). Here: the check of the section of the
// registration of the product, the columns of a board for the form to offer, and what a person may
// ask for in a demand (move the card again now, check the PR/MR now).

// cardFlow checks the addresses of the boards of the section of p against its organization; the
// rest of the section is checked by core.CleanCardFlow.
func cardFlow(p core.Product) error {
	if p.CardFlow == nil {
		return nil
	}
	check := func(steps map[string]core.CardPlace, types []string) error {
		for _, moment := range core.CardMoments {
			place, ok := steps[moment]
			if !ok {
				continue
			}
			if err := forge.CheckBoard(p, place.Board); err != nil {
				return errors.New(core.CardFlowLabel(types) + " em " + core.CardMomentNames[moment] + ": " + err.Error())
			}
		}
		return nil
	}
	if err := check(p.CardFlow.Steps, nil); err != nil {
		return err
	}
	// The flows of the cards of some types (decision 113).
	for _, flow := range p.CardFlow.Types {
		if err := check(flow.Steps, flow.Types); err != nil {
			return err
		}
	}
	return nil
}

// boardColumns lists the columns of a board of the organization of the product, for the form of
// the registration to offer them. It reads the provider with the credential of the product.
func (s *Server) boardColumns(w http.ResponseWriter, r *http.Request) {
	var p core.Product
	if err := s.Store.Get("product", r.PathValue("id"), &p); err != nil {
		problem(w, 404, errors.New("produto não encontrado"))
		return
	}
	address := r.URL.Query().Get("board")
	if len(address) > 1000 {
		problem(w, 400, errors.New("endereço de quadro excede 1.000 caracteres"))
		return
	}
	if err := forge.CheckBoard(p, address); err != nil {
		problem(w, 400, err)
		return
	}
	if p.CredentialID == "" {
		problem(w, 409, errors.New("o produto não tem credencial cadastrada: salve o token do Azure DevOps no cadastro do produto antes de ler o quadro"))
		return
	}
	token, err := s.Vault.Get(p.CredentialID)
	if err != nil {
		problem(w, 500, errors.New("não foi possível ler a credencial do produto"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), cardTime)
	defer cancel()
	columns, err := s.cardClient().BoardColumns(ctx, p, token, address)
	if err != nil {
		cardProblem(w, err, token)
		return
	}
	respond(w, 200, map[string]any{"board": forge.BoardName(p, address), "columns": columns})
}

// retryCardMove asks for the pending move of the card of a demand to be tried now.
func (s *Server) retryCardMove(w http.ResponseWriter, r *http.Request) {
	d, err := s.Engine.RetryCardMove(r.PathValue("id"), who(r).Name)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		problem(w, 404, errors.New("demanda não encontrada"))
	case errors.Is(err, engine.ErrNoCardMove):
		problem(w, 409, err)
	case err != nil:
		problem(w, 500, err)
	default:
		respond(w, 200, map[string]any{"card_move": d.CardMove})
	}
}

// checkPullRequest asks the provider now for the state of the PR/MR of a demand and answers what
// the demand became. A failure of the provider is a 502 with its message, recorded in the demand too.
func (s *Server) checkPullRequest(w http.ResponseWriter, r *http.Request) {
	d, err := s.Engine.CheckPullRequest(r.Context(), r.PathValue("id"), who(r).Name)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		problem(w, 404, errors.New("demanda não encontrada"))
	case errors.Is(err, engine.ErrNoPullRequest):
		problem(w, 409, err)
	case errors.Is(err, engine.ErrNoPullRequestReader):
		problem(w, 503, err)
	case err != nil:
		respond(w, http.StatusBadGateway, map[string]string{"error": security.Redact(err.Error())})
	default:
		respond(w, 200, map[string]any{"status": d.Status, "pull_request": d.PR})
	}
}

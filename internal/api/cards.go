package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

// Cards of the board of a product (decision 32): listing the cards of Azure DevOps Boards with
// the credential of the product and importing the chosen ones as demands, each card only once.
// The card is read again from the provider at the import: the text of the request never comes
// from the browser. Nothing here writes to the provider.

// cardTime bounds the calls to the provider of one request, inside the write deadline of the server.
const cardTime = 25 * time.Second

func (s *Server) cardClient() *forge.Client {
	if s.Forge != nil {
		return s.Forge
	}
	return forge.New()
}

// cardProduct is the product of a card route with its token, or the refusal already answered.
func (s *Server) cardProduct(w http.ResponseWriter, r *http.Request) (core.Product, string, bool) {
	var p core.Product
	if err := s.Store.Get("product", r.PathValue("id"), &p); err != nil {
		problem(w, 404, errors.New("produto não encontrado"))
		return p, "", false
	}
	if _, _, err := forge.CardBase(p); err != nil {
		problem(w, 400, err)
		return p, "", false
	}
	if !p.Enabled || p.ReferenceOnly {
		problem(w, 400, fmt.Errorf("o produto %s está inativo ou é só de referência: não recebe demandas", p.Name))
		return p, "", false
	}
	if p.CredentialID == "" {
		problem(w, 409, errors.New("o produto não tem credencial cadastrada: o token do Azure DevOps fica no cadastro do produto"))
		return p, "", false
	}
	token, err := s.Vault.Get(p.CredentialID)
	if err != nil {
		problem(w, 500, errors.New("não foi possível ler a credencial do produto"))
		return p, "", false
	}
	return p, token, true
}

// cardProblem answers a failure of the provider (502) or a filter to fix (400), never with the token.
func cardProblem(w http.ResponseWriter, err error, token string) {
	status := http.StatusBadGateway
	var filter *forge.CardFilterError
	if errors.As(err, &filter) {
		status = http.StatusBadRequest
	}
	respond(w, status, map[string]string{"error": security.Redact(err.Error(), security.CredentialValues(token)...)})
}

// cardDemand is the demand a card became, as the listing shows it.
type cardDemand struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Product string `json:"product"`
}

// importedCards maps the key of each imported card to the demand it became: the one that holds
// the card when there is one (core.Holds: the card cannot be imported again), then a demand that
// ended, else the latest cancelled.
func (s *Server) importedCards() (map[string]core.Demand, error) {
	ds, err := store.List[core.Demand](s.Store, "demand")
	if err != nil {
		return nil, err
	}
	out := map[string]core.Demand{}
	for _, d := range ds {
		if d.External == nil {
			continue
		}
		key := d.External.Key()
		if old, ok := out[key]; !ok || cardRank(d) > cardRank(old) || cardRank(d) == cardRank(old) && d.CreatedAt > old.CreatedAt {
			out[key] = d
		}
	}
	return out, nil
}

// cardRank orders the demands of one card for importedCards: in the flow, ended (a test last, as
// it holds nothing), cancelled.
func cardRank(d core.Demand) int {
	switch {
	case d.Status == "cancelled":
		return 0
	case !core.Finished(d):
		return 3
	case d.Kind == core.Test:
		return 1
	}
	return 2
}

// cardKind suggests the kind of demand from the type of the card; the person decides.
func cardKind(workItemType string) string {
	if strings.EqualFold(workItemType, "Bug") {
		return core.Bug
	}
	return core.Improvement
}

// listCards lists the cards the filter selects (every card of the project without one) and says
// which ones are already demands.
func (s *Server) listCards(w http.ResponseWriter, r *http.Request) {
	p, token, ok := s.cardProduct(w, r)
	if !ok {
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
	imported, err := s.importedCards()
	if err != nil {
		problem(w, 500, err)
		return
	}
	type view struct {
		forge.Card
		SuggestedKind string `json:"suggested_kind"`
		// Imported: the card is a demand that was not cancelled and cannot be imported again, except,
		// when Testable, as a demand of kind test (the demand it became has ended: core.Holds).
		Imported bool        `json:"imported"`
		Testable bool        `json:"testable,omitempty"`
		Demand   *cardDemand `json:"demand,omitempty"`
	}
	cards := []view{}
	for _, c := range list.Cards {
		v := view{Card: c, SuggestedKind: cardKind(c.Type)}
		if d, ok := imported[core.CardKey("azure", p.ForgeURL, c.ID)]; ok {
			v.Imported = d.Status != "cancelled"
			v.Testable = v.Imported && !core.Holds(d, core.Test)
			v.Demand = &cardDemand{ID: d.ID, Title: d.Title, Status: d.Status, Product: d.Product.Name}
		}
		cards = append(cards, v)
	}
	respond(w, 200, map[string]any{"cards": cards, "truncated": list.Truncated, "limit": forge.CardLimit})
}

// cutBytes shortens text to at most max bytes, on a character boundary, ending with mark.
func cutBytes(text string, max int, mark string) string {
	if len(text) <= max {
		return text
	}
	end := max - len(mark)
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + mark
}

// cardRequest is the request of the demand a card becomes: its title, texts and criteria.
func cardRequest(c forge.Card) (title, description, acceptance string) {
	title, description = c.Title, c.Description
	if len(title) > 180 {
		description = strings.TrimSpace("Título completo: " + title + "\n\n" + description)
		title = cutBytes(title, 180, "…")
	}
	if description == "" {
		description = "O card não tem descrição: o pedido é o título."
	}
	const mark = "\n[…] (texto cortado na importação; o card tem o restante)"
	return title, cutBytes(description, 80000, mark), cutBytes(c.Acceptance, 80000, mark)
}

// importCards creates one demand, in the backlog, for each chosen card that is not a demand yet.
func (s *Server) importCards(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Cards []struct {
			ID             int    `json:"id"`
			Kind           string `json:"kind"` // bug, improvement or test, required like in any demand
			VisualProposal bool   `json:"visual_proposal"`
			// TestBranch, required in a card of kind test, is the branch the card was developed on.
			TestBranch string `json:"test_branch"`
		} `json:"cards"`
		Paused   bool `json:"paused"`
		Priority bool `json:"priority"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.Cards) == 0 || len(in.Cards) > forge.CardImportLimit {
		problem(w, 400, fmt.Errorf("informe de 1 a %d cards por importação", forge.CardImportLimit))
		return
	}
	ids, seen := []int{}, map[int]bool{}
	for _, c := range in.Cards {
		if c.ID <= 0 || seen[c.ID] {
			problem(w, 400, fmt.Errorf("card inválido ou repetido: %d", c.ID))
			return
		}
		if err := core.ValidateRequestKind(c.Kind, c.VisualProposal, c.TestBranch); err != nil {
			problem(w, 400, fmt.Errorf("card %d: %w", c.ID, err))
			return
		}
		seen[c.ID] = true
		ids = append(ids, c.ID)
	}
	p, token, ok := s.cardProduct(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), cardTime)
	defer cancel()
	cards, err := s.cardClient().CardDetails(ctx, p, token, ids)
	if err != nil {
		cardProblem(w, err, token)
		return
	}
	type result struct {
		ID       int    `json:"id"`
		Status   string `json:"status"` // created, exists or error
		DemandID string `json:"demand_id,omitempty"`
		Error    string `json:"error,omitempty"`
	}
	results := []result{}
	// One import at a time: the check that the card is not a demand yet and its creation are one step.
	s.importMu.Lock()
	defer s.importMu.Unlock()
	imported, err := s.importedCards()
	if err != nil {
		problem(w, 500, err)
		return
	}
	for _, chosen := range in.Cards {
		res := result{ID: chosen.ID, Status: "error"}
		card, found := cards[chosen.ID]
		external := core.ExternalCard{Provider: "azure", Base: strings.TrimRight(p.ForgeURL, "/"), Project: card.Project, ID: card.ID, Type: card.Type, URL: card.URL}
		old, exists := imported[core.CardKey("azure", p.ForgeURL, chosen.ID)]
		switch {
		case exists && core.Holds(old, chosen.Kind):
			res.Status, res.DemandID = "exists", old.ID
		case !found:
			res.Error = "card não encontrado, ou o token do produto não tem acesso a ele"
		case card.Title == "":
			res.Error = "card sem título"
		default:
			title, description, acceptance := cardRequest(card)
			mentions, err := s.mentions(p, nil, nil, title, description, acceptance)
			if err != nil {
				res.Error = security.Redact(err.Error())
				break
			}
			d := newDemand(p, title, description, acceptance, chosen.Kind, chosen.VisualProposal, routing(p, nil), mentions, who(r).Name, in.Paused, in.Priority)
			d.Owner = ownerOf(r)
			d.External = &external
			// The card number is the ref of the demand and names its branch (core.BranchName).
			d.Ref = strconv.Itoa(card.ID)
			branch := ""
			if chosen.Kind == core.Test {
				if branch, err = core.CleanTestBranch(p, chosen.TestBranch); err != nil {
					res.Error = err.Error()
					break
				}
			}
			d.SetTestBranch(branch)
			if other, err := s.refInUse(p.ID, d.Ref, "", chosen.Kind); err != nil || other != nil {
				if err == nil {
					err = refConflict(d.Ref, *other)
				}
				res.Error = security.Redact(err.Error())
				break
			}
			if d, _, err = s.Store.CreateDemand(d, "", ""); err != nil {
				res.Error = security.Redact(err.Error())
				break
			}
			imported[external.Key()] = d
			res.Status, res.DemandID = "created", d.ID
			message := fmt.Sprintf("Demanda importada do Azure DevOps por %s (card %d, %s), %s", who(r).Name, card.ID, card.Type, kindNames[chosen.Kind])
			if d.Test != nil {
				message += " na branch " + d.Test.Branch
			}
			if chosen.VisualProposal {
				message += " com pedido de proposta visual"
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
		}
		results = append(results, res)
	}
	respond(w, 200, map[string]any{"results": results})
}

package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/security"
)

// Import of chosen cards to the triage (decision 116). The capture brings the cards the filter of
// the product selects; the import brings the ones a person names, whatever the filter says, so the
// triage can be tried on cards of other boards, types and states without changing the registration.
// The card is read from the provider with the token of the product: its text never comes from the
// browser. Nothing here writes to the provider. From then on the card is one more card of the
// triage: it waits for its turn in the queue, counts in the daily limit and follows the board
// (the capture reads it again while it is open).
//
// A card is of one triage at a time. The one the triage of another product rejected can be
// imported (decision 119): the usual reason of that rejection is the card being of this product.

// What became of a card asked to be imported (CardImport.Status).
const (
	ImportCreated = "created" // it entered the queue of the triage
	ImportExists  = "exists"  // it already was in the triage of this product
	ImportDemand  = "demand"  // it already is a demand
	ImportError   = "error"
)

// CardImport is the answer for one card.
type CardImport struct {
	ID       int    `json:"id"`
	Status   string `json:"status"`
	IntakeID string `json:"intake_id,omitempty"`
	// IntakeStatus is the status of the card that already was in the triage.
	IntakeStatus string `json:"intake_status,omitempty"`
	// MovedFrom is the product whose triage had rejected the card that now entered this one
	// (decision 119): the record is the same and passed to this product.
	MovedFrom string `json:"moved_from,omitempty"`
	Error     string `json:"error,omitempty"`
}

// ImportCards brings the cards of these numbers to the triage of a product, in the order given.
func (e *Engine) ImportCards(ctx context.Context, productID string, ids []int, by string) ([]CardImport, error) {
	// One reading of the board at a time: the capture and the import create the same records.
	e.captureMu.Lock()
	defer e.captureMu.Unlock()
	var p core.Product
	if err := e.Store.Get("product", productID, &p); err != nil {
		return nil, errors.New("produto não encontrado")
	}
	if !p.Triaging() {
		return nil, ErrTriageOff
	}
	if e.Cards == nil {
		return nil, errors.New("a leitura de cards não está disponível neste controlador")
	}
	if p.CredentialID == "" {
		return nil, errors.New("o produto não tem credencial cadastrada: o token do Azure DevOps fica no cadastro do produto")
	}
	token, err := e.Vault.Get(p.CredentialID)
	if err != nil {
		return nil, errors.New("não foi possível ler a credencial do produto")
	}
	ctx, cancel := context.WithTimeout(ctx, captureTime)
	defer cancel()
	fields, orderField := e.cardFields(p)
	details := map[int]forge.Card{}
	for start := 0; start < len(ids); start += forge.CardImportLimit {
		chunk, err := e.Cards.CardDetails(ctx, p, token, ids[start:min(start+forge.CardImportLimit, len(ids))], fields...)
		if err != nil {
			// An answer of the provider may repeat the token.
			return nil, errors.New(security.Redact(err.Error(), security.CredentialValues(token)...))
		}
		for id, c := range chunk {
			details[id] = c
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	known, taken, err := e.cardIndex()
	if err != nil {
		return nil, err
	}
	results, created := []CardImport{}, false
	for _, id := range ids {
		res := CardImport{ID: id, Status: ImportError}
		key := core.CardKey("azure", p.ForgeURL, id)
		c, found := details[id]
		switch in, exists := known[key]; {
		case taken[key]:
			res.Status = ImportDemand
		case exists && in.ProductID != p.ID && in.Status != core.IntakeRejected:
			res.Error = fmt.Sprintf("o card já está na triagem do produto %s; para trazê-lo, rejeite-o lá", in.ProductName)
		case exists && in.ProductID == p.ID:
			res.Status, res.IntakeID, res.IntakeStatus = ImportExists, in.ID, in.Status
		case !found:
			res.Error = "card não encontrado, ou o token do produto não tem acesso a ele"
		case strings.TrimSpace(c.Title) == "":
			res.Error = "card sem título"
		case exists && in.Write.DecisionPending():
			// The rejection is still on its way to the card of the board: it goes first.
			res.Error = fmt.Sprintf("a rejeição do card na triagem do produto %s ainda está sendo escrita no card; tente de novo em instantes", in.ProductName)
		case exists:
			// Rejected in the triage of another product (decision 119), usually because it is of this
			// one: the record passes to this product and waits for the triage as a card just
			// imported. Its history stays; the opinion and the decision of the other product, made
			// against the code of that one, do not.
			now, from := core.Now(), in.ProductName
			moved := core.Intake{ID: in.ID, ProductID: p.ID, ProductName: p.Name, Card: intakeCard(p, c, orderField), Status: core.IntakeNew,
				Imported: &core.IntakeImport{By: by, At: now}, QueuedAt: now, CreatedAt: in.CreatedAt, UpdatedAt: now}
			if err = e.Store.Put("intake", moved.ID, moved); err != nil {
				return results, err
			}
			e.Store.Event(moved.ID, "intake_imported", fmt.Sprintf("Card %d, rejeitado na triagem do produto %s, passou para a triagem do produto %s por %s; aguarda a triagem.", id, from, p.Name, by))
			known[key] = moved
			res.Status, res.IntakeID, res.MovedFrom, created = ImportCreated, moved.ID, from, true
		default:
			now := core.Now()
			in = core.Intake{ID: core.ID(), ProductID: p.ID, ProductName: p.Name, Card: intakeCard(p, c, orderField), Status: core.IntakeNew,
				Imported: &core.IntakeImport{By: by, At: now}, QueuedAt: now, CreatedAt: now, UpdatedAt: now}
			if err = e.Store.Put("intake", in.ID, in); err != nil {
				return results, err
			}
			e.Store.Event(in.ID, "intake_imported", fmt.Sprintf("Card %d importado para a triagem do produto %s por %s; aguarda a triagem.", id, p.Name, by))
			known[key] = in
			res.Status, res.IntakeID, created = ImportCreated, in.ID, true
		}
		results = append(results, res)
	}
	if created {
		// The queue is looked at in the next round, not at its own pace.
		e.queueChecked = time.Time{}
	}
	return results, nil
}

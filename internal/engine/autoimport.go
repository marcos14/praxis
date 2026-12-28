package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

// The automatic import of the cards of a board (decision 117; core/refusal.go). On a timer, the
// controller reads the cards the filter of each product with the import on selects and creates a
// demand, already in the queue, for each one that never was a demand and is not in the triage. No
// person chooses the cards (decision 32) and no triage grades them (decision 36): it is for the
// boards whose cards are to be done at once. Whether the platform can deliver each one is said by
// its analysis, which may refuse it (refusal.go).
//
// A card is imported once: any demand of it, also a cancelled one, keeps it from coming again by
// itself (a person cancelled it, and the card may still be in the board); a person imports it by
// hand then. A card in the triage is of the triage. Nothing here writes to the provider.

// autoImportEvery is the time between two readings of the boards of the automatic import.
const autoImportEvery = 5 * time.Minute

// maxImportProblems bounds the cards whose failure a reading keeps for the panel.
const maxImportProblems = 10

// ErrAutoImportOff: the product does not import its cards by itself.
var ErrAutoImportOff = errors.New("a importação automática de cards não está ligada neste produto")

// CardDemander creates the demand of a card imported without a person, by the same path as the
// import of a person (api.Server). created is false, without an error, when the card already is
// a demand: the check and the creation are one step there.
type CardDemander func(p core.Product, card forge.Card, kind string) (d core.Demand, created bool, err error)

// AutoImportState is the latest automatic reading of the board of a product, for the panel.
type AutoImportState struct {
	At    string `json:"at"`
	Error string `json:"error,omitempty"`
	// Listed is how many cards the filter selected; Truncated: there were more than the limit.
	Listed    int  `json:"listed"`
	Truncated bool `json:"truncated,omitempty"`
	// Created are the demands the reading created; Waiting, the cards the daily limit left in the
	// board for a later reading.
	Created int `json:"created"`
	Waiting int `json:"waiting,omitempty"`
	// InTriage are the cards left to the triage, which already has them.
	InTriage int `json:"in_triage,omitempty"`
	// Problems are the cards that did not become a demand, each with its reason.
	Problems []string `json:"problems,omitempty"`
}

// AutoImports returns the latest automatic reading of each product.
func (e *Engine) AutoImports() map[string]AutoImportState {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]AutoImportState{}
	for id, s := range e.autoImports {
		out[id] = s
	}
	return out
}

// AutoImportCards reads the board of a product now and creates the demands of the cards that are
// none yet.
func (e *Engine) AutoImportCards(ctx context.Context, productID string) (AutoImportState, error) {
	// One reading of the boards at a time: the capture of the triage creates the records this one
	// looks at.
	e.captureMu.Lock()
	defer e.captureMu.Unlock()
	state := AutoImportState{At: core.Now()}
	secrets, err := e.autoImport(ctx, productID, &state)
	if err != nil {
		if len(secrets) > 0 {
			// An answer of the provider may repeat the token.
			err = errors.New(security.Redact(err.Error(), secrets...))
		}
		state.Error = err.Error()
	}
	e.mu.Lock()
	e.autoImports[productID] = state
	e.mu.Unlock()
	return state, err
}

// autoImport does the work of AutoImportCards; it returns the values to mask in an error.
func (e *Engine) autoImport(ctx context.Context, productID string, state *AutoImportState) ([]string, error) {
	var p core.Product
	if err := e.Store.Get("product", productID, &p); err != nil {
		return nil, errors.New("produto não encontrado")
	}
	if !p.AutoImporting() {
		return nil, ErrAutoImportOff
	}
	if e.Cards == nil || e.ImportCard == nil {
		return nil, errors.New("a leitura de cards não está disponível neste controlador")
	}
	if p.CredentialID == "" {
		return nil, errors.New("o produto não tem credencial cadastrada: o token do Azure DevOps fica no cadastro do produto")
	}
	token, err := e.Vault.Get(p.CredentialID)
	if err != nil {
		return nil, errors.New("não foi possível ler a credencial do produto")
	}
	secrets := security.CredentialValues(token)
	ctx, cancel := context.WithTimeout(ctx, captureTime)
	defer cancel()
	list, err := e.Cards.Cards(ctx, p, token, p.AutoImport.Filter)
	if err != nil {
		return secrets, err
	}
	state.Listed, state.Truncated = len(list.Cards), list.Truncated
	e.mu.Lock()
	held, triaged, today, err := e.autoImportIndex(p.ID)
	e.mu.Unlock()
	if err != nil {
		return secrets, err
	}
	want := []int{}
	for _, c := range list.Cards {
		key := core.CardKey("azure", p.ForgeURL, c.ID)
		switch {
		case held[key]:
		case triaged[key]:
			state.InTriage++
		default:
			want = append(want, c.ID)
		}
	}
	// The daily limit: what does not fit waits in the board for a later reading.
	if room := max(p.AutoImport.DailyLimit-today, 0); len(want) > room {
		state.Waiting = len(want) - room
		want = want[:room]
	}
	details := map[int]forge.Card{}
	for start := 0; start < len(want); start += forge.CardImportLimit {
		chunk, err := e.Cards.CardDetails(ctx, p, token, want[start:min(start+forge.CardImportLimit, len(want))])
		if err != nil {
			return secrets, err
		}
		for id, c := range chunk {
			details[id] = c
		}
	}
	problem := func(id int, why string) {
		if len(state.Problems) < maxImportProblems {
			state.Problems = append(state.Problems, fmt.Sprintf("card %d: %s", id, why))
		}
	}
	for _, id := range want {
		if ctx.Err() != nil {
			return secrets, ctx.Err()
		}
		c, found := details[id]
		switch {
		case !found:
			problem(id, "não foi lido: o token do produto não tem acesso a ele, ou ele deixou de existir")
			continue
		case strings.TrimSpace(c.Title) == "":
			problem(id, "sem título")
			continue
		}
		_, created, err := e.ImportCard(p, c, core.AutoImportKind(c.Type))
		switch {
		case err != nil:
			problem(id, security.Redact(err.Error(), secrets...))
		case created:
			state.Created++
		}
	}
	return secrets, nil
}

// autoImportIndex answers, for the automatic import of product id: the keys of the cards that are
// or were a demand (held: a cancelled one counts), the ones in the triage of any product, and how
// many demands the import created for the product in the last 24 hours. The caller holds mu.
func (e *Engine) autoImportIndex(id string) (held, triaged map[string]bool, today int, err error) {
	demands, err := store.List[core.Demand](e.Store, "demand")
	if err != nil {
		return nil, nil, 0, err
	}
	intakes, err := store.List[core.Intake](e.Store, "intake")
	if err != nil {
		return nil, nil, 0, err
	}
	held, triaged = map[string]bool{}, map[string]bool{}
	since := time.Now().Add(-24 * time.Hour)
	for _, d := range demands {
		if d.External == nil {
			continue
		}
		held[d.External.Key()] = true
		if created, perr := time.Parse(time.RFC3339Nano, d.CreatedAt); d.ProductID == id && d.External.Auto && perr == nil && created.After(since) {
			today++
		}
	}
	for _, in := range intakes {
		triaged[in.Card.Key()] = true
	}
	return held, triaged, today, nil
}

// autoImportTick starts the reading of the boards of the automatic import when it is due. The
// caller holds mu.
func (e *Engine) autoImportTick(ctx context.Context) {
	every := e.AutoImportEvery
	if every <= 0 {
		every = autoImportEvery
	}
	if e.Cards == nil || e.ImportCard == nil || e.autoImporting || time.Since(e.autoImported) < every {
		return
	}
	e.autoImporting, e.autoImported = true, time.Now()
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.autoImportAll(ctx)
		e.mu.Lock()
		e.autoImporting = false
		e.mu.Unlock()
	}()
}

// autoImportAll reads the board of every product whose automatic import is on.
func (e *Engine) autoImportAll(ctx context.Context) {
	products, err := store.List[core.Product](e.Store, "product")
	if err != nil {
		slog.Warn("importação automática: produtos não lidos", "erro", err)
		return
	}
	for _, p := range products {
		if ctx.Err() != nil {
			return
		}
		if !p.AutoImporting() {
			continue
		}
		if _, err := e.AutoImportCards(ctx, p.ID); err != nil && ctx.Err() == nil {
			slog.Warn("importação automática: quadro não lido", "produto", p.Name, "erro", err)
		}
	}
}

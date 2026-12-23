package core

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// The card of a demand follows the demand in the boards of Azure DevOps (decision 112). The
// registration of the product says, for each moment of a demand, the board and the column its card
// goes to; when the demand reaches the moment, the engine moves the card (engine/cardmove.go). A
// moment without a place moves nothing, and a product without the section works as before. Only a
// demand that came from a card of Azure DevOps has a card to move.

// Moments of a demand a card may be moved at: the start of each stage an agent runs, the opening
// of the PR/MR and its merge (decision 111).
const (
	CardAtAnalysis    = string(Analysis)
	CardAtDevelopment = string(Development)
	CardAtTesting     = string(Testing)
	CardAtReview      = string(Review)
	CardAtPROpen      = "pr_open"
	CardAtMerged      = Merged
)

// CardMoments lists the moments in the order of the flow.
var CardMoments = []string{CardAtAnalysis, CardAtDevelopment, CardAtTesting, CardAtReview, CardAtPROpen, CardAtMerged}

// CardMomentNames are the moments as the registration and the events say them.
var CardMomentNames = map[string]string{CardAtAnalysis: "Análise", CardAtDevelopment: "Desenvolvimento", CardAtTesting: "Testes", CardAtReview: "Homologação", CardAtPROpen: "PR aberto", CardAtMerged: "PR concluído"}

// CardMomentHints say when each moment happens, in the registration of the product.
var CardMomentHints = map[string]string{CardAtAnalysis: "quando a análise começa", CardAtDevelopment: "quando o desenvolvimento começa", CardAtTesting: "quando os testes começam", CardAtReview: "quando a homologação começa", CardAtPROpen: "quando o PR é aberto", CardAtMerged: "quando o PR é concluído (merge) no Azure DevOps"}

// CardPlace is where a card goes: the address of a board of a team (the one the browser shows,
// .../_boards/board/t/Time/Backlog items) and the name of one of its columns.
type CardPlace struct {
	Board  string `json:"board"`
	Column string `json:"column"`
}

// CardFlow is the section of the registration of a product with the place of the card at each
// moment; a moment that is not in Steps moves nothing.
type CardFlow struct {
	Steps map[string]CardPlace `json:"steps,omitempty"`
}

// CardPlaceAt is the place the card of a demand of p goes to at the moment, when p has one.
func (p Product) CardPlaceAt(moment string) (CardPlace, bool) {
	if p.CardFlow == nil {
		return CardPlace{}, false
	}
	place, ok := p.CardFlow.Steps[moment]
	return place, ok && place.Board != "" && place.Column != ""
}

const (
	maxCardBoard  = 1000
	maxCardColumn = 255
)

// CleanCardFlow normalizes the section of p and checks what does not depend on the provider: known
// moments, a board and a column in each, sizes. A moment with neither is dropped, and a section
// without moments is no section, as a registration from before it existed. The address of each
// board is checked against the organization of the product by the caller (forge.CheckBoard).
func CleanCardFlow(p *Product) error {
	if p.CardFlow == nil {
		return nil
	}
	steps := map[string]CardPlace{}
	for moment, place := range p.CardFlow.Steps {
		name, known := CardMomentNames[moment]
		if !known {
			return fmt.Errorf("movimentação do card: momento desconhecido: %s", moment)
		}
		place.Board, place.Column = strings.TrimSpace(place.Board), strings.TrimSpace(place.Column)
		if place.Board == "" && place.Column == "" {
			continue
		}
		if place.Board == "" || place.Column == "" {
			return fmt.Errorf("movimentação do card em %s: informe o quadro e a coluna, ou deixe os dois vazios", name)
		}
		control := func(r rune) bool { return r < ' ' || r == 0x7f }
		if len(place.Board) > maxCardBoard || len(place.Column) > maxCardColumn || strings.ContainsFunc(place.Board, control) || strings.ContainsFunc(place.Column, control) {
			return fmt.Errorf("movimentação do card em %s: quadro ou coluna inválidos", name)
		}
		steps[moment] = place
	}
	if len(steps) == 0 {
		p.CardFlow = nil
		return nil
	}
	if p.Provider != "azure" {
		return errors.New("a movimentação do card só existe para produtos do Azure DevOps")
	}
	p.CardFlow = &CardFlow{Steps: steps}
	return nil
}

// CardFlowChanges are the moments whose place a save changed, for the record of the save.
func CardFlowChanges(old, p Product) []string {
	var out []string
	for _, moment := range CardMoments {
		before, _ := old.CardPlaceAt(moment)
		after, has := p.CardPlaceAt(moment)
		switch {
		case before == after:
		case !has:
			out = append(out, CardMomentNames[moment]+" sem movimentação")
		default:
			out = append(out, CardMomentNames[moment]+" → "+after.Column)
		}
	}
	sort.Strings(out)
	return out
}

// CardMove is the move of the card of a demand to the place of the moment the demand reached
// (decision 112): written after the demand gets there, never before, and tried again until it
// works, like the other writes in the card (writeback.go). Only the latest one is kept: a demand
// that reaches another moment before the card moved asks only for the new place. The demand never
// waits for the card nor fails because of it.
type CardMove struct {
	Card   int    `json:"card"`
	Moment string `json:"moment"`
	// Board and Column are the place as the registration had it when the demand reached the moment.
	Board       string `json:"board"`
	Column      string `json:"column"`
	RequestedAt string `json:"requested_at"`
	// MovedAt is when the provider confirmed the card in the place; State is the workflow state
	// the card has there.
	MovedAt string `json:"moved_at,omitempty"`
	State   string `json:"state,omitempty"`
	Retry
}

// Pending reports a move the provider did not confirm yet.
func (m *CardMove) Pending() bool { return m != nil && m.MovedAt == "" }

// Same reports whether m already is the move to place at the moment: the demand reached the
// moment before (the stage runs again) and nothing new is asked.
func (m *CardMove) Same(moment string, place CardPlace) bool {
	return m != nil && m.Moment == moment && m.Board == place.Board && m.Column == place.Column
}

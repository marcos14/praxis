package core

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// The card of a demand follows the demand in the boards of Azure DevOps (decision 112). The
// registration of the product says, for each moment of a demand, the board and the column its card
// goes to; when the demand reaches the moment, the engine moves the card (engine/cardmove.go). A
// moment without a place moves nothing, and a product without the section works as before. Only a
// demand that came from a card of Azure DevOps has a card to move. The cards of some types may have
// a flow of their own (decision 113).

// Moments of a demand a card may be moved at: the start of each stage an agent runs, the opening
// of the PR/MR and its merge (decision 111), and the refusal of the demand by its analysis
// (CardAtRefused, decision 117: the card goes back to where people take it from).
const (
	CardAtAnalysis    = string(Analysis)
	CardAtDevelopment = string(Development)
	CardAtTesting     = string(Testing)
	CardAtReview      = string(Review)
	CardAtPROpen      = "pr_open"
	CardAtMerged      = Merged
)

// CardMoments lists the moments in the order of the flow.
var CardMoments = []string{CardAtAnalysis, CardAtDevelopment, CardAtTesting, CardAtReview, CardAtPROpen, CardAtMerged, CardAtRefused}

// CardMomentNames are the moments as the registration and the events say them.
var CardMomentNames = map[string]string{CardAtAnalysis: "Análise", CardAtDevelopment: "Desenvolvimento", CardAtTesting: "Testes", CardAtReview: "Homologação", CardAtPROpen: "PR aberto", CardAtMerged: "PR concluído", CardAtRefused: "Recusada pelo Praxis"}

// CardMomentHints say when each moment happens, in the registration of the product.
var CardMomentHints = map[string]string{CardAtAnalysis: "quando a análise começa", CardAtDevelopment: "quando o desenvolvimento começa", CardAtTesting: "quando os testes começam", CardAtReview: "quando a homologação começa", CardAtPROpen: "quando o PR é aberto", CardAtMerged: "quando o PR é concluído (merge) no Azure DevOps", CardAtRefused: "quando a análise recusa o pedido por estar fora do alcance do Praxis"}

// CardPlace is where a card goes: the address of a board of a team (the one the browser shows,
// .../_boards/board/t/Time/Backlog items) and the name of one of its columns.
type CardPlace struct {
	Board  string `json:"board"`
	Column string `json:"column"`
}

// CardFlow is the section of the registration of a product with the place of the card at each
// moment; a moment that is not in Steps moves nothing. Types are the flows of the cards of some
// types (decision 113): a team that keeps its bugs in one board and the rest in another.
type CardFlow struct {
	Steps map[string]CardPlace `json:"steps,omitempty"`
	Types []CardTypeFlow       `json:"types,omitempty"`
}

// CardTypeFlow is the flow of the cards of some types, named as the provider names the type of a
// work item ("Bug", "Product Backlog Item"). A card of one of the types follows only this flow: a
// moment that is not in its Steps moves nothing. The cards of the other types follow CardFlow.Steps.
type CardTypeFlow struct {
	Types []string             `json:"types"`
	Steps map[string]CardPlace `json:"steps"`
}

// sameCardType compares two names of a type of card as the provider does: without case.
func sameCardType(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// stepsOf are the places of the cards of a type: the flow of the type, when the registration has
// one, or the general one. A card whose type is not known follows the general one.
func (f *CardFlow) stepsOf(cardType string) map[string]CardPlace {
	if f == nil {
		return nil
	}
	if strings.TrimSpace(cardType) != "" {
		for _, flow := range f.Types {
			for _, name := range flow.Types {
				if sameCardType(name, cardType) {
					return flow.Steps
				}
			}
		}
	}
	return f.Steps
}

// CardPlaceAt is the place the card of a demand of p goes to at the moment, when p has one for
// the type of the card.
func (p Product) CardPlaceAt(moment, cardType string) (CardPlace, bool) {
	place, ok := p.CardFlow.stepsOf(cardType)[moment]
	return place, ok && place.Board != "" && place.Column != ""
}

const (
	maxCardBoard  = 1000
	maxCardColumn = 255
	// maxCardType is the longest name of a type of card; maxCardTypeFlows, how many flows by type a
	// product may have.
	maxCardType      = 128
	maxCardTypeFlows = 20
)

// cleanCardSteps normalizes the places of one flow: known moments, a board and a column in each,
// sizes; a moment with neither is dropped. where names the flow in an error.
func cleanCardSteps(in map[string]CardPlace, where string) (map[string]CardPlace, error) {
	steps := map[string]CardPlace{}
	control := func(r rune) bool { return r < ' ' || r == 0x7f }
	for moment, place := range in {
		name, known := CardMomentNames[moment]
		if !known {
			return nil, fmt.Errorf("%s: momento desconhecido: %s", where, moment)
		}
		place.Board, place.Column = strings.TrimSpace(place.Board), strings.TrimSpace(place.Column)
		if place.Board == "" && place.Column == "" {
			continue
		}
		if place.Board == "" || place.Column == "" {
			return nil, fmt.Errorf("%s em %s: informe o quadro e a coluna, ou deixe os dois vazios", where, name)
		}
		if len(place.Board) > maxCardBoard || len(place.Column) > maxCardColumn || strings.ContainsFunc(place.Board, control) || strings.ContainsFunc(place.Column, control) {
			return nil, fmt.Errorf("%s em %s: quadro ou coluna inválidos", where, name)
		}
		steps[moment] = place
	}
	return steps, nil
}

// CardFlowLabel names a flow in a message: the general one, or the one of some types.
func CardFlowLabel(types []string) string {
	if len(types) == 0 {
		return "movimentação do card"
	}
	return "movimentação do card (" + strings.Join(types, ", ") + ")"
}

// CleanCardFlow normalizes the section of p and checks what does not depend on the provider: known
// moments, a board and a column in each, sizes, and each type of card in one flow only. A moment
// with neither board nor column is dropped; so is a flow by type without a place (its cards follow
// the general flow), and a section without a place is no section, as a registration from before it
// existed. The address of each board is checked against the organization of the product by the
// caller (forge.CheckBoard).
func CleanCardFlow(p *Product) error {
	if p.CardFlow == nil {
		return nil
	}
	steps, err := cleanCardSteps(p.CardFlow.Steps, CardFlowLabel(nil))
	if err != nil {
		return err
	}
	if len(p.CardFlow.Types) > maxCardTypeFlows {
		return fmt.Errorf("movimentação do card: no máximo %d movimentações por tipo de card", maxCardTypeFlows)
	}
	var flows []CardTypeFlow
	var taken []string
	control := func(r rune) bool { return r < ' ' || r == 0x7f }
	for _, flow := range p.CardFlow.Types {
		var types []string
		for _, name := range flow.Types {
			name = strings.TrimSpace(name)
			if name == "" || slices.ContainsFunc(types, func(other string) bool { return sameCardType(other, name) }) {
				continue
			}
			if len(name) > maxCardType || strings.ContainsFunc(name, control) || strings.Contains(name, ",") {
				return errors.New("movimentação do card por tipo: tipo de card inválido")
			}
			if slices.ContainsFunc(taken, func(other string) bool { return sameCardType(other, name) }) {
				return fmt.Errorf("movimentação do card por tipo: o tipo %s está em mais de uma movimentação", name)
			}
			types = append(types, name)
		}
		label := CardFlowLabel(types)
		if len(types) == 0 {
			label = "movimentação do card por tipo"
		}
		own, err := cleanCardSteps(flow.Steps, label)
		if err != nil {
			return err
		}
		if len(own) == 0 {
			continue
		}
		if len(types) == 0 {
			return errors.New("movimentação do card por tipo: informe o tipo de card (como o Azure DevOps o chama, por exemplo Bug) da movimentação que tem quadro e coluna")
		}
		taken = append(taken, types...)
		flows = append(flows, CardTypeFlow{Types: types, Steps: own})
	}
	if len(steps) == 0 && len(flows) == 0 {
		p.CardFlow = nil
		return nil
	}
	if p.Provider != "azure" {
		return errors.New("a movimentação do card só existe para produtos do Azure DevOps")
	}
	if len(steps) == 0 {
		steps = nil
	}
	p.CardFlow = &CardFlow{Steps: steps, Types: flows}
	return nil
}

// cardFlowTypes are the types of card with a flow of their own in f, in the order of the registration.
func (f *CardFlow) cardFlowTypes() []string {
	if f == nil {
		return nil
	}
	var out []string
	for _, flow := range f.Types {
		out = append(out, flow.Types...)
	}
	return out
}

// CardFlowChanges are the moments whose place a save changed, for the record of the save: the ones
// of the general flow by the name of the moment, the ones of a type of card after the type.
func CardFlowChanges(old, p Product) []string {
	var out []string
	compare := func(cardType, prefix string) {
		for _, moment := range CardMoments {
			before, _ := old.CardPlaceAt(moment, cardType)
			after, has := p.CardPlaceAt(moment, cardType)
			switch {
			case before == after:
			case !has:
				out = append(out, prefix+CardMomentNames[moment]+" sem movimentação")
			default:
				out = append(out, prefix+CardMomentNames[moment]+" → "+after.Column)
			}
		}
	}
	compare("", "")
	var types []string
	for _, name := range append(old.CardFlow.cardFlowTypes(), p.CardFlow.cardFlowTypes()...) {
		if !slices.ContainsFunc(types, func(other string) bool { return sameCardType(other, name) }) {
			types = append(types, name)
		}
	}
	general := len(out)
	for _, name := range types {
		compare(name, name+": ")
	}
	sort.Strings(out[:general])
	sort.Strings(out[general:])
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

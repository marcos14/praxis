package core

import (
	"strings"
	"testing"
)

const testBoard = "https://dev.azure.com/acme/Loja/_boards/board/t/Fabrica/Backlog%20items"

// The section of the product with the place of the card at each moment (decision 112): a moment
// without board and column is dropped, one with only one of them is refused, and a section
// without moments is no section.
func TestCleanCardFlow(t *testing.T) {
	p := Product{Provider: "azure", CardFlow: &CardFlow{Steps: map[string]CardPlace{
		CardAtAnalysis:    {Board: "  " + testBoard + " ", Column: " Em análise "},
		CardAtDevelopment: {},
		CardAtMerged:      {Board: testBoard, Column: "Concluído"},
	}}}
	if err := CleanCardFlow(&p); err != nil {
		t.Fatal(err)
	}
	if len(p.CardFlow.Steps) != 2 || p.CardFlow.Steps[CardAtAnalysis] != (CardPlace{Board: testBoard, Column: "Em análise"}) {
		t.Fatal(p.CardFlow.Steps)
	}
	if place, ok := p.CardPlaceAt(CardAtMerged); !ok || place.Column != "Concluído" {
		t.Fatal(place, ok)
	}
	if _, ok := p.CardPlaceAt(CardAtDevelopment); ok {
		t.Fatal("a moment without a place moves nothing")
	}
	if _, ok := (Product{}).CardPlaceAt(CardAtAnalysis); ok {
		t.Fatal("a product without the section moves nothing")
	}

	empty := Product{Provider: "github", CardFlow: &CardFlow{Steps: map[string]CardPlace{CardAtTesting: {Board: " ", Column: ""}}}}
	if err := CleanCardFlow(&empty); err != nil || empty.CardFlow != nil {
		t.Fatal(err, empty.CardFlow)
	}
	none := Product{}
	if err := CleanCardFlow(&none); err != nil || none.CardFlow != nil {
		t.Fatal(err)
	}
	for name, steps := range map[string]map[string]CardPlace{
		"informe o quadro e a coluna": {CardAtTesting: {Board: testBoard}},
		"Homologação":                 {CardAtReview: {Column: "Homologando"}},
		"momento desconhecido":        {"publish": {Board: testBoard, Column: "X"}},
		"inválidos":                   {CardAtPROpen: {Board: testBoard, Column: "linha\nquebrada"}},
	} {
		bad := Product{Provider: "azure", CardFlow: &CardFlow{Steps: steps}}
		if err := CleanCardFlow(&bad); err == nil || !strings.Contains(err.Error(), name) {
			t.Fatal(name, err)
		}
	}
	other := Product{Provider: "github", CardFlow: &CardFlow{Steps: map[string]CardPlace{CardAtAnalysis: {Board: testBoard, Column: "X"}}}}
	if err := CleanCardFlow(&other); err == nil || !strings.Contains(err.Error(), "Azure DevOps") {
		t.Fatal(err)
	}
	long := Product{Provider: "azure", CardFlow: &CardFlow{Steps: map[string]CardPlace{CardAtAnalysis: {Board: testBoard, Column: strings.Repeat("c", maxCardColumn+1)}}}}
	if err := CleanCardFlow(&long); err == nil {
		t.Fatal("a column name longer than the provider takes")
	}
}

// Every moment has a name and a hint, in the order of the flow; the save of a product records the
// moments whose place changed.
func TestCardMomentsAndChanges(t *testing.T) {
	if len(CardMoments) != 6 || CardMoments[0] != "analysis" || CardMoments[4] != "pr_open" || CardMoments[5] != "merged" {
		t.Fatal(CardMoments)
	}
	for _, moment := range CardMoments {
		if CardMomentNames[moment] == "" || CardMomentHints[moment] == "" {
			t.Fatal("moment without a name or a hint:", moment)
		}
	}
	old := Product{CardFlow: &CardFlow{Steps: map[string]CardPlace{CardAtAnalysis: {testBoard, "Em análise"}, CardAtTesting: {testBoard, "Testando"}}}}
	now := Product{CardFlow: &CardFlow{Steps: map[string]CardPlace{CardAtAnalysis: {testBoard, "Em análise"}, CardAtDevelopment: {testBoard, "Fazendo"}}}}
	if got := strings.Join(CardFlowChanges(old, now), "; "); got != "Desenvolvimento → Fazendo; Testes sem movimentação" {
		t.Fatal(got)
	}
	if got := CardFlowChanges(old, old); len(got) != 0 {
		t.Fatal(got)
	}
}

// A move is pending until the provider confirms it, and the same moment with the same place is the
// same move: a stage that runs again asks nothing new.
func TestCardMovePendingAndSame(t *testing.T) {
	var none *CardMove
	if none.Pending() || none.Same(CardAtAnalysis, CardPlace{}) {
		t.Fatal("no move")
	}
	place := CardPlace{Board: testBoard, Column: "Fazendo"}
	m := &CardMove{Card: 7, Moment: CardAtDevelopment, Board: place.Board, Column: place.Column, RequestedAt: Now()}
	if !m.Pending() || !m.Same(CardAtDevelopment, place) || m.Same(CardAtTesting, place) || m.Same(CardAtDevelopment, CardPlace{Board: testBoard, Column: "Outra"}) {
		t.Fatal(m)
	}
	m.MovedAt = Now()
	if m.Pending() || !m.Same(CardAtDevelopment, place) {
		t.Fatal("a move the provider confirmed is still the move of its moment")
	}
}

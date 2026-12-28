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
	if place, ok := p.CardPlaceAt(CardAtMerged, "Bug"); !ok || place.Column != "Concluído" {
		t.Fatal(place, ok)
	}
	if _, ok := p.CardPlaceAt(CardAtDevelopment, ""); ok {
		t.Fatal("a moment without a place moves nothing")
	}
	if _, ok := (Product{}).CardPlaceAt(CardAtAnalysis, "Bug"); ok {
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

// The cards of some types have a flow of their own (decision 113): a card of one of the types
// follows only that flow, the others follow the general one, and each type is in one flow only.
func TestCardFlowByType(t *testing.T) {
	bugs := "https://dev.azure.com/acme/Loja/_boards/board/t/Suporte/Backlog%20items"
	p := Product{Provider: "azure", CardFlow: &CardFlow{
		Steps: map[string]CardPlace{CardAtAnalysis: {testBoard, "Desenv"}, CardAtPROpen: {testBoard, "Ag. QA"}, CardAtMerged: {testBoard, "Feito"}},
		Types: []CardTypeFlow{
			{Types: []string{" Bug ", "bug", "", "Impediment"}, Steps: map[string]CardPlace{CardAtAnalysis: {" " + bugs, "Desenvolvimento "}, CardAtPROpen: {bugs, "Ag. QA"}, CardAtTesting: {}}},
			// A flow by type without a place is dropped: its cards follow the general flow.
			{Types: []string{"Epic"}, Steps: map[string]CardPlace{CardAtReview: {}}},
			{},
		},
	}}
	if err := CleanCardFlow(&p); err != nil {
		t.Fatal(err)
	}
	if len(p.CardFlow.Types) != 1 || strings.Join(p.CardFlow.Types[0].Types, "|") != "Bug|Impediment" || len(p.CardFlow.Types[0].Steps) != 2 {
		t.Fatalf("%+v", p.CardFlow.Types)
	}
	for _, c := range []struct {
		kind, moment, board, column string
	}{
		{"Bug", CardAtAnalysis, bugs, "Desenvolvimento"},
		{"BUG", CardAtPROpen, bugs, "Ag. QA"},
		{" impediment ", CardAtAnalysis, bugs, "Desenvolvimento"},
		// A moment the flow of the type does not have moves nothing: the general one is not borrowed.
		{"Bug", CardAtMerged, "", ""},
		{"Product Backlog Item", CardAtAnalysis, testBoard, "Desenv"},
		{"Product Backlog Item", CardAtMerged, testBoard, "Feito"},
		{"Epic", CardAtPROpen, testBoard, "Ag. QA"},
		// A card whose type is not known follows the general flow.
		{"", CardAtAnalysis, testBoard, "Desenv"},
	} {
		place, ok := p.CardPlaceAt(c.moment, c.kind)
		if ok != (c.column != "") || place.Board != c.board || place.Column != c.column {
			t.Fatalf("%q at %s: %+v %v", c.kind, c.moment, place, ok)
		}
	}
	// Only flows by type: the other cards do not move.
	only := Product{Provider: "azure", CardFlow: &CardFlow{Types: []CardTypeFlow{{Types: []string{"Bug"}, Steps: map[string]CardPlace{CardAtAnalysis: {bugs, "Desenvolvimento"}}}}}}
	if err := CleanCardFlow(&only); err != nil || only.CardFlow == nil || only.CardFlow.Steps != nil {
		t.Fatal(err, only.CardFlow)
	}
	if _, ok := only.CardPlaceAt(CardAtAnalysis, "Product Backlog Item"); ok {
		t.Fatal("a card of another type has no place")
	}
	if place, ok := only.CardPlaceAt(CardAtAnalysis, "bug"); !ok || place.Column != "Desenvolvimento" {
		t.Fatal(place, ok)
	}
	place := map[string]CardPlace{CardAtAnalysis: {bugs, "Desenvolvimento"}}
	for name, types := range map[string][]CardTypeFlow{
		"informe o tipo de card":                  {{Steps: place}},
		"o tipo bug está em mais de uma":          {{Types: []string{"Bug"}, Steps: place}, {Types: []string{"Task", "bug"}, Steps: place}},
		"tipo de card inválido":                   {{Types: []string{"Bug\tX"}, Steps: place}},
		"(Bug, Task) em Testes: informe o quadro": {{Types: []string{"Bug", "Task"}, Steps: map[string]CardPlace{CardAtTesting: {Board: bugs}}}},
		"(Bug): momento desconhecido":             {{Types: []string{"Bug"}, Steps: map[string]CardPlace{"publish": {bugs, "X"}}}},
	} {
		bad := Product{Provider: "azure", CardFlow: &CardFlow{Types: types}}
		if err := CleanCardFlow(&bad); err == nil || !strings.Contains(err.Error(), name) {
			t.Fatal(name, err)
		}
	}
	many := Product{Provider: "azure", CardFlow: &CardFlow{Types: make([]CardTypeFlow, maxCardTypeFlows+1)}}
	if err := CleanCardFlow(&many); err == nil || !strings.Contains(err.Error(), "no máximo") {
		t.Fatal(err)
	}
	other := Product{Provider: "gitlab", CardFlow: &CardFlow{Types: []CardTypeFlow{{Types: []string{"Bug"}, Steps: place}}}}
	if err := CleanCardFlow(&other); err == nil || !strings.Contains(err.Error(), "Azure DevOps") {
		t.Fatal(err)
	}

	// The record of a save: the general flow by the moment, the flow of a type after the type; a
	// type that gains a flow is compared with the general one it followed (the open PR keeps the
	// name of the column and changes of board).
	before := Product{CardFlow: &CardFlow{Steps: map[string]CardPlace{CardAtAnalysis: {testBoard, "Desenv"}, CardAtPROpen: {testBoard, "Ag. QA"}}}}
	if got := strings.Join(CardFlowChanges(before, p), "; "); got != "PR concluído → Feito; Bug: Análise → Desenvolvimento; Bug: PR aberto → Ag. QA; Impediment: Análise → Desenvolvimento; Impediment: PR aberto → Ag. QA" {
		t.Fatal(got)
	}
	if got := strings.Join(CardFlowChanges(p, before), "; "); got != "PR concluído sem movimentação; Bug: Análise → Desenv; Bug: PR aberto → Ag. QA; Impediment: Análise → Desenv; Impediment: PR aberto → Ag. QA" {
		t.Fatal(got)
	}
	if got := CardFlowChanges(p, p); len(got) != 0 {
		t.Fatal(got)
	}
}

// Every moment has a name and a hint, in the order of the flow; the save of a product records the
// moments whose place changed.
func TestCardMomentsAndChanges(t *testing.T) {
	// The seventh is the refusal of the analysis (decision 117): the card goes back to where people take it from.
	if len(CardMoments) != 7 || CardMoments[0] != "analysis" || CardMoments[4] != "pr_open" || CardMoments[5] != "merged" || CardMoments[6] != CardAtRefused {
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

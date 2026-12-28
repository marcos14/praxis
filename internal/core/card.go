package core

import (
	"strconv"
	"strings"
)

// ExternalCard is the card of an external board a demand was imported from (forge/cards.go):
// where the request came from, never the request itself, which is the text copied at the
// import and follows the rules of any other request.
type ExternalCard struct {
	Provider string `json:"provider"` // azure
	// Base is the address of the organization the card belongs to, as registered in the product.
	Base    string `json:"base"`
	Project string `json:"project,omitempty"`
	ID      int    `json:"id"`
	Type    string `json:"type,omitempty"` // work item type, as the provider names it
	URL     string `json:"url,omitempty"`
	// Auto: the automatic import of the product created the demand (decision 117), not a person.
	Auto bool `json:"auto,omitempty"`
}

// CardKey identifies one card in the installation: the same card is never imported twice while
// the demand it became is not cancelled. Work item IDs are unique in an organization.
func CardKey(provider, base string, id int) string {
	return provider + " " + strings.ToLower(strings.TrimRight(strings.TrimSpace(base), "/")) + " " + strconv.Itoa(id)
}

// Key is the CardKey of the card.
func (c ExternalCard) Key() string { return CardKey(c.Provider, c.Base, c.ID) }

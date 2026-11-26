package core

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Linked demands (decision 31, phase 5). The analysis declares in its report (linked_demand)
// that the request needs a change in another product, one of the sources of this one, with the
// contract of that change. The demand stops for a human (LinkPending), before any approval of a
// proposal, who creates the linked demand in the other product (its request carries the
// contract) or sends the demand on without it, with a text that becomes human guidance. The
// demand of origin enters development only when the linked one has an open PR; then the source
// of that product moves, in the demand of origin, to the commit the linked demand published.
// Each demand keeps one product, one worktree and one PR; merge and order stay human.

// LinkPending is the status of a demand whose analysis declared that the request needs a change
// in another product, or whose linked demand was cancelled: it waits for a human who creates the
// linked demand or sends it on without it. The scheduler never takes it.
const LinkPending = "link_pending"

// Limits of a declaration of a linked demand.
const (
	MaxLinkTitle    = 180   // characters, as the title of a demand
	MaxLinkContract = 20000 // characters
	MaxLinkCriteria = 30
)

// LinkRequest is what the analysis declares: the change the request needs in another product.
type LinkRequest struct {
	// Source is the slug of the source of this product that has to change.
	Source string `json:"source"`
	Title  string `json:"title"`
	// Contract says what has to exist in the other product (interface, behavior, data).
	Contract           string   `json:"contract"`
	AcceptanceCriteria []string `json:"acceptance_criteria"`
}

// ValidateLinkRequest checks a declaration on its own; that the slug is a source of the product
// is checked by the engine, against the registration.
func ValidateLinkRequest(l *LinkRequest) error {
	if l == nil {
		return nil
	}
	if ValidateSlug(strings.TrimPrefix(strings.TrimSpace(l.Source), "@")) != nil {
		return errors.New("demanda ligada sem o identificador curto (slug) de uma fonte do produto")
	}
	if t := strings.TrimSpace(l.Title); t == "" || utf8.RuneCountInString(t) > MaxLinkTitle {
		return fmt.Errorf("demanda ligada sem título (até %d caracteres)", MaxLinkTitle)
	}
	if c := strings.TrimSpace(l.Contract); c == "" || utf8.RuneCountInString(c) > MaxLinkContract {
		return fmt.Errorf("demanda ligada sem contrato (até %d caracteres)", MaxLinkContract)
	}
	if len(l.AcceptanceCriteria) == 0 || len(l.AcceptanceCriteria) > MaxLinkCriteria {
		return fmt.Errorf("demanda ligada sem critérios de aceite (de 1 a %d)", MaxLinkCriteria)
	}
	for _, c := range l.AcceptanceCriteria {
		if strings.TrimSpace(c) == "" {
			return errors.New("demanda ligada com critério de aceite vazio")
		}
	}
	return nil
}

// Human decisions on a declared linked demand.
const (
	LinkCreated = "created" // the linked demand was created in the other product
	LinkSkipped = "skipped" // the demand goes on without it; Text is human guidance
)

// LinkDecision is what a human decided on a declared linked demand.
type LinkDecision struct {
	Action   string `json:"action"`
	DemandID string `json:"demand_id,omitempty"` // the linked demand, when created
	Kind     string `json:"kind,omitempty"`      // the kind the human chose for it
	Text     string `json:"text,omitempty"`      // required to go on without it
	By       string `json:"by"`
	At       string `json:"at"`
	// UndoneAt is when the linked demand was cancelled, which gave the decision back to a human.
	UndoneAt string `json:"undone_at,omitempty"`
}

// DemandLink is the declaration kept in the demand of origin, with the product it names (from
// the registration when declared), the human decision and, once the linked demand has an open
// PR, the commit it published, which the source of that product uses from then on.
type DemandLink struct {
	LinkRequest
	ProductID   string `json:"product_id"`
	ProductName string `json:"product_name"`
	RunID       string `json:"run_id"`
	AgentID     string `json:"agent_id"`
	DeclaredAt  string `json:"declared_at"`
	// Then is the status the demand goes to when a human decides: the one the analysis would
	// have left it in (awaiting approval of the proposal, blocked by a business rule, queued).
	Then     string        `json:"then,omitempty"`
	Decision *LinkDecision `json:"decision,omitempty"`
	// Undone are the earlier decisions whose linked demand was cancelled, oldest first.
	Undone []LinkDecision `json:"undone,omitempty"`
	// The open PR of the linked demand and the commit it published: the source of the product.
	PRURL      string `json:"pr_url,omitempty"`
	Branch     string `json:"branch,omitempty"`
	Commit     string `json:"commit,omitempty"`
	FollowedAt string `json:"followed_at,omitempty"`
}

// LinkOrigin is kept in a linked demand: the demand whose analysis asked for it.
type LinkOrigin struct {
	DemandID    string `json:"demand_id"`
	ProductID   string `json:"product_id"`
	ProductName string `json:"product_name"`
	Title       string `json:"title"`
	// Source is the slug of this product as a source of the product of origin.
	Source string `json:"source"`
}

// LinkUndecided reports a declared linked demand that waits for a human decision.
func LinkUndecided(d Demand) bool { return d.Link != nil && d.Link.Decision == nil }

// WaitsLinkedPR reports a demand of origin that a human linked to a new demand and that may not
// enter development yet: the linked demand has no open PR. It waits in the queue, not failed.
func WaitsLinkedPR(d Demand) bool {
	return d.Stage == Development && d.Link != nil && d.Link.Decision != nil && d.Link.Decision.Action == LinkCreated && d.Link.Commit == ""
}

// LinkedDescription is the request of a linked demand: where it comes from and the contract.
func LinkedDescription(origin Demand, l LinkRequest) string {
	return fmt.Sprintf("Demanda ligada: a análise da demanda “%s” do produto %s (demanda %s) concluiu que o pedido dela exige esta mudança neste produto. A demanda de origem só entra em desenvolvimento quando esta tiver PR aberto, e então passa a ler este produto no commit publicado aqui.\n\nCONTRATO (o que precisa existir neste produto)\n%s", origin.Title, origin.Product.Name, origin.ID, strings.TrimSpace(l.Contract))
}

// LinkedAcceptance is the acceptance criteria of a linked demand, one per line.
func LinkedAcceptance(l LinkRequest) string {
	lines := []string{}
	for _, c := range l.AcceptanceCriteria {
		lines = append(lines, "- "+strings.TrimSpace(c))
	}
	return strings.Join(lines, "\n")
}

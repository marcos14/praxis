package core

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// The refusal of a demand by its analysis (decision 117). Some requests cannot be developed and
// tested by the platform at all: their core depends on a digital certificate, on an external
// system the test environment does not reach, on a peripheral, on a device or on data that only
// exists in production. In a product that turned the refusal on (Reach), the analysis says so in
// its report (out_of_reach), with the reasons from a closed list, instead of planning; the
// controller then ends the demand as refused (status GivenUp with a Refusal in its report), writes
// the reasons and the tag TagRejected to its card and moves the card to the place of the moment
// CardAtRefused. A person reopens a refused demand with a guidance, as any demand given up.
//
// A criterion or two that cannot be verified here is no refusal: that is the delivery with a
// reservation (unverifiable.go). Nor is a doubt (a question of the contract) or a large request.

// Reach is the section of the registration of a product about what the platform can deliver for
// it. Refuse: its analysis may refuse a request out of reach. What is out of reach in this product,
// in words, is the file ReachFile of its repository; what decides stays here.
type Reach struct {
	Refuse bool `json:"refuse"`
}

// ReachFile is the file of ConfigDir, in the repository of the product, that tells the analysis in
// words what the platform cannot develop or test in this product.
const ReachFile = "alcance.md"

// Refusing says the analysis of the demands of p may refuse a request out of reach.
func (p Product) Refusing() bool { return p.Reach != nil && p.Reach.Refuse }

// CleanReach drops a section with the option off: the registration stays as before it existed.
func CleanReach(p *Product) {
	if p.Reach != nil && !p.Reach.Refuse {
		p.Reach = nil
	}
}

// NeedProductRule is what a request out of reach needs when the guidance of the product names it
// (ReachFile) and none of UnverifiableNeeds says it.
const NeedProductRule = "product_rule"

// OutOfReachNeeds is the closed list of the reasons of a refusal: what the platform does not have
// (UnverifiableNeeds) and the restriction the guidance of the product declares.
var OutOfReachNeeds = append(append([]string{}, UnverifiableNeeds...), NeedProductRule)

// OutOfReachNeedName says a reason of a refusal in words.
func OutOfReachNeedName(need string) string {
	if need == NeedProductRule {
		return "restrição declarada na orientação do produto"
	}
	return NeedNames[need]
}

// OutOfReachItem is one thing the request needs that keeps it out of reach.
type OutOfReachItem struct {
	// Need is one of OutOfReachNeeds.
	Need string `json:"need"`
	// What of the request depends on it, citing the request or the code.
	What string `json:"what"`
	// Why it cannot be developed or tested here, and what the analysis checked.
	Why string `json:"why"`
}

// OutOfReach is the refusal the analysis declares in its report (Report.OutOfReach).
type OutOfReach struct {
	// Reason, for whoever asked: why the platform cannot deliver this request.
	Reason string           `json:"reason"`
	Items  []OutOfReachItem `json:"items"`
}

// MaxOutOfReach bounds the items of a refusal.
const MaxOutOfReach = 10

// ValidateOutOfReach checks the form of a refusal: the reason, from one to MaxOutOfReach items, each
// with a need of the closed list, what depends on it and why.
func ValidateOutOfReach(o *OutOfReach) error {
	if o == nil {
		return nil
	}
	if strings.TrimSpace(o.Reason) == "" {
		return errors.New("out_of_reach sem o motivo (reason): diga, para quem pediu, por que a plataforma não consegue entregar o pedido")
	}
	if len(o.Items) == 0 || len(o.Items) > MaxOutOfReach {
		return fmt.Errorf("out_of_reach precisa de 1 a %d itens, um por impedimento", MaxOutOfReach)
	}
	if utf8.RuneCountInString(o.Reason) > MaxUnverifiableText {
		return fmt.Errorf("out_of_reach: o motivo passa de %d caracteres", MaxUnverifiableText)
	}
	for i, it := range o.Items {
		if !Contains(OutOfReachNeeds, it.Need) {
			return fmt.Errorf("out_of_reach, item %d: need precisa ser um de %s", i+1, strings.Join(OutOfReachNeeds, ", "))
		}
		if strings.TrimSpace(it.What) == "" || strings.TrimSpace(it.Why) == "" {
			return fmt.Errorf("out_of_reach, item %d: diga o que do pedido depende disso (what) e por que não há como desenvolver ou testar aqui (why)", i+1)
		}
		if utf8.RuneCountInString(it.What) > MaxUnverifiableText || utf8.RuneCountInString(it.Why) > MaxUnverifiableText {
			return fmt.Errorf("out_of_reach, item %d: cada texto tem até %d caracteres", i+1, MaxUnverifiableText)
		}
	}
	return nil
}

// Refusal is, in the report of a demand given up, what makes it a refusal of the analysis: the run
// that declared it and its items. The reason is the Reason of the report.
type Refusal struct {
	RunID   string           `json:"run_id"`
	AgentID string           `json:"agent_id,omitempty"`
	Items   []OutOfReachItem `json:"items"`
}

// The words of a refused demand: the name of its end, the mark of the screens, the kind of its note
// in the card (CardCheck.Kind) and the moment of the move of its card (CardFlow). Its tag is
// TagRejected, the one of a card a person rejects in the triage: for whoever reads the board, the
// Praxis did not take the card.
const (
	RefusedName     = "Recusada pelo Praxis"
	RefusedMark     = "Fora do alcance do Praxis"
	RefusedBy       = "Praxis (análise)"
	RefusedByKind   = "analysis"
	CardNoteRefused = "refused"
	CardAtRefused   = "refused"
)

// Refused says the demand ended because its analysis refused it.
func Refused(d Demand) bool {
	return d.Status == GivenUp && d.GivenUp != nil && d.GivenUp.Refusal != nil
}

// Mark is the mark of a demand given up on the screens: refused by the analysis, or not concluded.
func (r *GiveUpReport) Mark() string {
	if r != nil && r.Refusal != nil {
		return RefusedMark
	}
	return GivenUpMark
}

// Tag is the tag the card of a demand given up received.
func (r *GiveUpReport) Tag() string {
	if r != nil && r.Refusal != nil {
		return TagRejected
	}
	return GivenUpTag
}

// RefusalNeeds are the reasons of a refusal in words, once each, in the order of the closed list:
// what a notice may say of it without any text the agent wrote.
func RefusalNeeds(items []OutOfReachItem) string {
	var names []string
	for _, need := range OutOfReachNeeds {
		for _, it := range items {
			if it.Need == need {
				names = append(names, OutOfReachNeedName(need))
				break
			}
		}
	}
	return strings.Join(names, "; ")
}

// RefusalText is the report of a refusal in plain text, for the event, the card and the page of the
// demand: the title, the reason, each thing that keeps the request out of reach and what to do.
func RefusalText(title string, r GiveUpReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s.\n", RefusedName, strings.TrimSuffix(strings.Join(strings.Fields(title), " "), "."))
	b.WriteString("A análise concluiu que o Praxis não tem como desenvolver e testar este pedido.\n")
	fmt.Fprintf(&b, "Motivo: %s\n", strings.TrimSpace(r.Reason))
	if r.Refusal != nil && len(r.Refusal.Items) > 0 {
		b.WriteString("O que impede:\n")
		for _, it := range r.Refusal.Items {
			fmt.Fprintf(&b, "- %s: %s %s\n", Capitalize(OutOfReachNeedName(it.Need)), sentenceEnd(it.What), sentenceEnd(it.Why))
		}
	}
	b.WriteString("O que fazer: atender o pedido fora do Praxis, ou reabrir a demanda com uma orientação que resolva o que impede (Reabrir com orientação).\n")
	who := RefusedBy
	if t, err := time.Parse(time.RFC3339Nano, r.At); err == nil {
		who += " em " + MomentText(t)
	}
	fmt.Fprintf(&b, "Recusada por %s.", who)
	return b.String()
}

// sentenceEnd is a text of a report as a sentence: trimmed, ending with a period.
func sentenceEnd(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasSuffix(s, ".") || strings.HasSuffix(s, "!") || strings.HasSuffix(s, "?") {
		return s
	}
	return s + "."
}

// The automatic import of the cards of a board (decision 117): the controller reads, on a timer,
// the cards the filter of the product selects and creates a demand for each one that is no demand
// yet, without a person choosing them (the import of decision 32) and without the triage (decision
// 36). It is for the boards whose cards are to be done at once, as the ones of support: whether the
// platform can deliver each one is said by its analysis (Reach).

// AutoImport is the section of the registration of a product with the automatic import of its
// cards; nil or off: cards only come by a person (decisions 32 and 36).
type AutoImport struct {
	Enabled bool `json:"enabled"`
	// Filter is the address of the board whose cards become demands (the filter of the import of
	// cards, with fields in its parameters: ?System.State=New&Custom.produto=nome).
	Filter string `json:"filter"`
	// DailyLimit is the most demands the import creates for the product in 24 hours; the other
	// cards wait in the board.
	DailyLimit int `json:"daily_limit"`
}

// DefaultAutoImportDaily is the daily limit of a product that gives none.
const DefaultAutoImportDaily = 20

// AutoImporting reports whether the cards of the board of p become demands by themselves now.
func (p Product) AutoImporting() bool {
	return p.AutoImport != nil && p.AutoImport.Enabled && p.Enabled && !p.ReferenceOnly && p.Provider == "azure"
}

// validateAutoImport checks and normalizes the automatic import of a product. A section turned off
// and empty is no section.
func validateAutoImport(p *Product) error {
	a := p.AutoImport
	if a == nil {
		return nil
	}
	a.Filter = strings.TrimSpace(a.Filter)
	if !a.Enabled && a.Filter == "" {
		p.AutoImport = nil
		return nil
	}
	if a.Enabled {
		if p.ReferenceOnly {
			return errors.New("importação automática: um produto só de referência não recebe demandas")
		}
		if p.Provider != "azure" {
			return errors.New("importação automática: só existe para produtos do Azure DevOps")
		}
		if a.Filter == "" {
			return errors.New("importação automática: informe o endereço do quadro; sem filtro, todo card do projeto viraria demanda")
		}
	}
	if len(a.Filter) > 2000 || strings.ContainsAny(a.Filter, "\r\n") {
		return errors.New("importação automática: o endereço do quadro é uma linha só, de até 2.000 caracteres")
	}
	if a.DailyLimit == 0 {
		a.DailyLimit = DefaultAutoImportDaily
	}
	if a.DailyLimit < 1 || a.DailyLimit > 200 {
		return errors.New("importação automática: o limite diário vai de 1 a 200")
	}
	return nil
}

// IntakeChanges are what a save changed in how cards come in and go out without a person: the
// automatic import turned on or off, its board, and the refusal of the analysis; for the record of
// the save.
func IntakeChanges(old, p Product) []string {
	var out []string
	onOff := map[bool]string{true: " ligada", false: " desligada"}
	if old.AutoImporting() != p.AutoImporting() {
		out = append(out, "importação automática"+onOff[p.AutoImporting()])
	} else if p.AutoImporting() && old.AutoImport.Filter != p.AutoImport.Filter {
		out = append(out, "quadro da importação automática alterado")
	}
	if old.Refusing() != p.Refusing() {
		out = append(out, "recusa na análise"+onOff[p.Refusing()])
	}
	return out
}

// AutoImportKind is the kind of the demand of a card imported without a person: a Bug is a fix, any
// other type an improvement (whose proposal a person still approves).
func AutoImportKind(workItemType string) string {
	if strings.EqualFold(strings.TrimSpace(workItemType), "Bug") {
		return Bug
	}
	return Improvement
}

// AutoImportBy names the automatic import where a person would be named: who created the demand.
const AutoImportBy = "Importação automática"

package engine

import (
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

// Recurring causes (docs/COORDENADOR.md 9.8; core/registry.go). The same print of a cause (PrintStop,
// computed by the controller, never the text of a model) in core.RecurringMinDemands different demands
// of the same product within core.RecurringWindow is one problem: one item (core.RecurringCause) that
// grows with each new stop by it, one notice to who manages the coordinator when it opens, and one block
// in the input of every analysis of a stop by it, so the coordinator does not diagnose it again. It ends
// when a change of the registration answers it, when a person dismisses it with a reason, or by itself
// after core.RecurringQuiet without a stop.

var (
	// recurringClock is the clock of the window and of the end of the items; recurringEvery, between two
	// looks at the items that stopped happening. Tests change them.
	recurringClock = time.Now
	recurringEvery = 10 * time.Minute
)

// ErrNoRecurring: the recurring cause does not exist, or is no longer open.
var ErrNoRecurring = fmt.Errorf("a causa recorrente não existe ou já foi encerrada")

// recurringStop looks, after the stop of event id of d is in the ledger, for the same cause in other
// demands of the product: an item of it that is open grows; otherwise, at the third demand within the
// window, one opens. It may run under any lock but ledgerMu and registryMu.
func (e *Engine) recurringStop(d core.Demand, id int64) {
	s, _, ok := e.CauseOf(d.ID, id)
	if !ok || s.Print.Hash == "" || s.Print.Situation.HumanOnly() || !s.Print.Situation.Coordinated() {
		return
	}
	if s.ComponentVersion == core.IncidentContract {
		e.componentRecurringStop(d, s)
		return
	}
	now := recurringClock()
	e.registryMu.Lock()
	item, opened, ok := e.recurringAdd(d, s, now)
	e.registryMu.Unlock()
	if !ok {
		return
	}
	if opened {
		e.recurringNotice(item)
	}
	// The rule of the time limit of a check that ran out (registry.go): the durations on record may
	// justify a proposal, which only waits for a person.
	e.ruleProposal(item)
}

// recurringAdd adds the stop s of d to the open item of its print, or opens one when the rule holds.
// Under registryMu.
func (e *Engine) recurringAdd(d core.Demand, s core.LedgerStop, now time.Time) (core.RecurringCause, bool, bool) {
	items, err := e.Store.RecurringCauses(d.ProductID)
	if err != nil {
		return core.RecurringCause{}, false, false
	}
	after := ""
	for _, it := range items {
		if it.Version != "" || it.Print != s.Print.Hash {
			continue
		}
		if it.Active() {
			if !addRecurringStop(&it, d, s) {
				return it, false, false
			}
			e.saveRecurring(it)
			return it, false, true
		}
		if end := it.Ended(); end > after {
			after = end
		}
	}
	stops := e.productStops(d.ProductID, s.Print.Hash)
	demands := core.RecurringDemandsOf(stops, d.ProductID, s.Print.Hash, now, after)
	if len(demands) < core.RecurringMinDemands {
		return core.RecurringCause{}, false, false
	}
	p := e.currentProduct(d)
	item := core.RecurringCause{ID: core.ID(), ProductID: d.ProductID, Print: s.Print.Hash, Key: s.Print.Key, Text: s.Print.Text, Situation: s.Print.Situation, Stage: s.Print.Stage,
		Stops: []core.RecurringStop{}, Demands: []string{}, Status: core.RecurringOpen, CreatedAt: core.Now()}
	for _, name := range core.PrintChecks(s.Print) {
		if c, ok := core.FindCheck(p, name); ok {
			item.Checks = append(item.Checks, c.Name)
		} else {
			item.Checks = append(item.Checks, name)
		}
	}
	since := now.Add(-core.RecurringWindow).UTC().Format(time.RFC3339Nano)
	for _, st := range stops {
		if core.Contains(demands, st.DemandID) && st.At >= since && (after == "" || st.At > after) {
			item.Stops = append(item.Stops, st)
		}
	}
	sort.SliceStable(item.Stops, func(i, j int) bool { return item.Stops[i].At < item.Stops[j].At })
	for _, st := range item.Stops {
		item.Demands = core.Add(item.Demands, st.DemandID)
	}
	item.FirstAt, item.LastAt = item.Stops[0].At, item.Stops[len(item.Stops)-1].At
	item.Diagnosis, item.DiagnosisCoordination = e.firstDiagnosis(item)
	item.NoticeAt = core.Now()
	e.saveRecurring(item)
	return item, true, true
}

// addRecurringStop adds the stop s of d to it; false when it already has it.
func addRecurringStop(it *core.RecurringCause, d core.Demand, s core.LedgerStop) bool {
	for _, st := range it.Stops {
		if st.DemandID == d.ID && st.EventID == s.EventID {
			return false
		}
	}
	it.Stops = append(it.Stops, core.RecurringStop{DemandID: d.ID, ProductID: d.ProductID, EventID: s.EventID, Print: s.Print.Hash, At: s.At})
	it.Demands = core.Add(it.Demands, d.ID)
	if s.At > it.LastAt {
		it.LastAt = s.At
	}
	return true
}

// productStops are the stops of the demands of a product with the print, from their ledgers (a ledger
// not built yet is left out: its demand stopped before the ledger existed).
func (e *Engine) productStops(productID, print string) []core.RecurringStop {
	demands, err := e.Store.ProductDemands(productID)
	if err != nil {
		return nil
	}
	out := []core.RecurringStop{}
	for _, d := range demands {
		var l core.CauseLedger
		if e.Store.Get(core.LedgerKind, d.ID, &l) != nil {
			continue
		}
		for _, s := range l.Stops {
			if s.ComponentVersion == "" && s.Print.Hash == print {
				out = append(out, core.RecurringStop{DemandID: d.ID, ProductID: productID, EventID: s.EventID, Print: print, At: s.At})
			}
		}
	}
	return out
}

// firstDiagnosis is the diagnosis of the first analysis of a stop of the item that has one, and its
// coordination.
func (e *Engine) firstDiagnosis(item core.RecurringCause) (string, string) {
	for _, st := range item.Stops {
		list, _ := e.Store.Coordinations(st.DemandID, core.CoordDone)
		for i := len(list) - 1; i >= 0; i-- {
			if c := list[i]; c.StopEventID == st.EventID && c.Answer != nil && c.Answer.Diagnosis != "" {
				return c.Answer.Diagnosis, c.ID
			}
		}
	}
	return "", ""
}

// recurringDiagnosis gives the open item of the print of c its diagnosis when it has none yet: c just
// answered. Under any lock but registryMu and ledgerMu.
func (e *Engine) recurringDiagnosis(c core.CoordinationDoc, productID string) {
	if c.Answer == nil || c.Answer.Diagnosis == "" || c.Print == nil || c.Rule != "" {
		return
	}
	e.registryMu.Lock()
	defer e.registryMu.Unlock()
	items, _ := e.Store.RecurringCauses(productID)
	for _, it := range items {
		if it.Version == "" && it.Active() && it.Print == c.Print.Hash && it.Diagnosis == "" {
			it.Diagnosis, it.DiagnosisCoordination = c.Answer.Diagnosis, c.ID
			e.saveRecurring(it)
		}
	}
}

func (e *Engine) saveRecurring(it core.RecurringCause) {
	it.Revision++
	boundIncidentHistory(&it)
	if err := e.Store.Put(core.RecurringKind, it.ID, it); err != nil {
		slog.Error("persistência de causa recorrente", "id", it.ID, "erro", err)
	}
}

// recurringNotice tells who manages the coordinator that an item opened: a system event the news shows
// them, and a push to their devices. Once per item.
func (e *Engine) recurringNotice(it core.RecurringCause) {
	var p core.Product
	e.Store.Get("product", it.ProductID, &p)
	msg := fmt.Sprintf("Causa recorrente no produto %s: %s, em %d demandas desde %s. É um problema só: o coordenador não vai diagnosticar de novo cada parada por ela.",
		p.Name, strings.TrimSuffix(it.Text, "."), len(it.Demands), core.ShortMoment(parseStamp(it.FirstAt)))
	e.Store.Event("", "recurring_cause", msg)
	e.notifyManagers(PushMessage{Tag: "recurring-" + it.ID, Title: p.Name, ProductID: p.ID, URL: "/#/coordenador",
		Body: notifyClip(fmt.Sprintf("Causa recorrente: %s (%d demandas).", strings.TrimSuffix(it.Text, "."), len(it.Demands)), 200)})
}

// notifyManagers sends m to the devices of each person who manages the coordinator.
func (e *Engine) notifyManagers(m PushMessage) {
	people, err := e.Store.People()
	if err != nil {
		return
	}
	for id, person := range people {
		if person.Can(core.PermCoordinator) {
			m.UserID = id
			e.push(m, "")
		}
	}
}

// RecurringOf is the item that is open, or the latest one, of the print of the stop of event stop of
// the demand id; false without one.
func (e *Engine) RecurringOf(d core.Demand, stop int64) (core.RecurringCause, bool) {
	s, _, ok := e.CauseOf(d.ID, stop)
	if !ok {
		return core.RecurringCause{}, false
	}
	if s.ComponentVersion != "" {
		items := e.RecurringsOf(d, stop)
		if len(items) == 1 && items[0].UnambiguousStop(s) {
			return items[0], true
		}
		return core.RecurringCause{}, false
	}
	items, _ := e.Store.RecurringCauses(d.ProductID)
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		if it.Version != "" || it.Print != s.Print.Hash {
			continue
		}
		for _, st := range it.Stops {
			if st.DemandID == d.ID && st.EventID == stop {
				return it, true
			}
		}
		if it.Active() {
			return it, true
		}
	}
	return core.RecurringCause{}, false
}

// RecurringCauses are the items of every product, the open first and then the most recent.
func (e *Engine) RecurringCauses() []core.RecurringCause {
	items, _ := e.Store.RecurringCauses("")
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Active() != items[j].Active() {
			return items[i].Active()
		}
		return items[i].LastAt > items[j].LastAt
	})
	return items
}

// DismissRecurring ends the item id by the decision of a person (by), with a reason: it is not one
// problem. Its proposal that waits stays for a person to decide apart.
func (e *Engine) DismissRecurring(id, reason, by string) (core.RecurringCause, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return core.RecurringCause{}, fmt.Errorf("diga por que esta causa recorrente é descartada")
	}
	if len([]rune(reason)) > 500 {
		return core.RecurringCause{}, fmt.Errorf("o motivo aceita até 500 caracteres")
	}
	e.registryMu.Lock()
	defer e.registryMu.Unlock()
	var it core.RecurringCause
	if e.Store.Get(core.RecurringKind, id, &it) != nil || !it.Active() {
		return it, ErrNoRecurring
	}
	e.incidentTransition(&it, core.RecurringDismissed, reason, by)
	it.DismissedBy, it.DismissedAt, it.Reason = by, core.Now(), reason
	e.saveRecurring(it)
	e.Store.Event("", "recurring_cause", fmt.Sprintf("%s descartou a causa recorrente “%s”: %s", by, strings.TrimSuffix(it.Text, "."), reason))
	return it, nil
}

// resolveRecurring marks the item resolved by a change of the registration (text says which, by whom).
// Under registryMu.
func (e *Engine) resolveRecurring(it core.RecurringCause, text string) {
	e.incidentTransition(&it, core.RecurringMitigated, text, "")
	it.Resolution = "Cadastro alterado; recuperação ainda não comprovada: " + text
	e.saveRecurring(it)
	e.Store.Event("", "recurring_cause", fmt.Sprintf("A causa recorrente “%s” recebeu mitigação no cadastro, sem prova de recuperação: %s.", strings.TrimSuffix(it.Text, "."), strings.TrimSuffix(text, ".")))
}

// recurringTick, under mu, closes the items without a new stop for core.RecurringQuiet.
func (e *Engine) recurringTick() {
	now := recurringClock()
	if now.Sub(e.recurringLooked) < recurringEvery {
		return
	}
	e.recurringLooked = now
	e.registryMu.Lock()
	defer e.registryMu.Unlock()
	items, err := e.Store.RecurringCauses("")
	if err != nil {
		return
	}
	for _, it := range items {
		if !it.Active() {
			continue
		}
		if last := parseStamp(it.LastAt); !last.IsZero() && now.Sub(last) >= core.RecurringQuiet {
			e.incidentTransition(&it, core.RecurringClosed, "nenhuma nova ocorrência na janela; ausência de execução não comprova recuperação", "")
			it.ClosedAt = core.Now()
			e.saveRecurring(it)
			e.Store.Event("", "recurring_cause", fmt.Sprintf("A causa recorrente “%s” foi encerrada por inatividade: nenhuma parada por ela em %d dias; recuperação não comprovada.", strings.TrimSuffix(it.Text, "."), int(core.RecurringQuiet.Hours()/24)))
		}
	}
}

// recurringContext is the item of the cause of the stop of c, for the input of its analysis: the
// cause, how many demands and stops, the proposal and the state, and the instruction not to diagnose it
// again. Empty when the cause is no recurring one.
func (e *Engine) recurringContext(c core.CoordinationDoc, d core.Demand) string {
	items := e.RecurringsOf(d, c.StopEventID)
	modern := false
	for _, it := range items {
		modern = modern || it.Version == core.IncidentContract
	}
	if modern {
		var text strings.Builder
		text.WriteString("\nINCIDENTES POR COMPONENTE (observações do controlador; não são dispensas)\n")
		for _, it := range items[:min(len(items), 20)] {
			fmt.Fprintf(&text, "%s. %s.\n", e.recurringLine(it), it.RecoveryLabel())
		}
		if len(items) > 20 {
			text.WriteString("Lista limitada; consulte as evidências dos componentes restantes.\n")
		}
		text.WriteString("Cada componente continua independente; não use a declaração, o silêncio ou um incidente resolvido para aprovar/retomar a demanda.\n")
		if it, ok := e.RecurringOf(d, c.StopEventID); ok {
			text.WriteString(e.recurringAskContext(it, d))
		}
		return text.String()
	}
	it, ok := e.RecurringOf(d, c.StopEventID)
	if !ok || !it.Active() {
		return ""
	}
	return "\nCAUSA RECORRENTE (contada pelo controlador)\n" + core.Capitalize(e.recurringLine(it)) + ".\n" +
		"Não repita o diagnóstico desta causa: diga que é a mesma causa recorrente e o que esta demanda precisa agora.\n" +
		e.recurringAskContext(it, d)
}

// recurringLine is the item in one line, with its proposal in words.
func (e *Engine) recurringLine(it core.RecurringCause) string {
	proposal := ""
	if it.ProposalID != "" {
		var r core.RegistryProposal
		if e.Store.Get(core.RegistryProposalKind, it.ProposalID, &r) == nil {
			proposal = core.ProposalText(r) + " (" + strings.ToLower(proposalStateNames[r.Status]) + ")"
		}
	}
	line := core.RecurringText(it, proposal)
	if it.Diagnosis != "" {
		line += "; diagnóstico da primeira análise: " + strings.TrimSuffix(it.Diagnosis, ".")
	}
	return line
}

// proposalStateNames say the states of a proposal.
var proposalStateNames = map[string]string{core.ProposalPending: "Aguardando uma pessoa", core.ProposalApplied: "Aplicada", core.ProposalDismissed: "Descartada"}

// listProducts is every product (nil when the store fails).
func (e *Engine) listProducts() []core.Product {
	list, _ := store.List[core.Product](e.Store, "product")
	return list
}

package engine

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

func boundIncidentHistory(it *core.RecurringCause) {
	for len(it.History) > 1 {
		b, _ := json.Marshal(it.History)
		if len(it.History) <= 100 && len(b) <= 64<<10 {
			break
		}
		it.History = it.History[1:]
		it.HistoryOmitted++
	}
}

func (e *Engine) componentRecurringStop(d core.Demand, s core.LedgerStop) {
	e.registryMu.Lock()
	items, err := e.Store.RecurringCauses(d.ProductID)
	if err != nil {
		e.registryMu.Unlock()
		return
	}
	ids := []string{}
	for _, c := range s.Components {
		if c.Groupable {
			ids = append(ids, c.ID)
		}
	}
	stops, err := e.Store.ComponentStops(d.ProductID, ids, recurringClock().Add(-core.RecurringWindow).UTC().Format(time.RFC3339Nano))
	if err != nil {
		e.registryMu.Unlock()
		return
	}
	openedItems, changed := []core.RecurringCause{}, []core.RecurringCause{}
	for _, c := range s.Components {
		if !c.Groupable {
			continue
		}
		it, opened, ok := e.addComponentIncident(d, s, c, items, stops[c.ID])
		if !ok {
			continue
		}
		if opened {
			openedItems = append(openedItems, it)
		}
		changed = append(changed, it)
	}
	e.registryMu.Unlock()
	if len(openedItems) == 1 {
		e.recurringNotice(openedItems[0])
	} else if len(openedItems) > 1 {
		msg := fmt.Sprintf("%d incidentes por componentes observados no produto %s; cada causa e suas evidências permanecem separadas.", len(openedItems), d.Product.Name)
		_ = e.Store.Event("", "recurring_cause", msg)
		e.notifyManagers(PushMessage{Tag: "recurring-stop-" + d.ID, Title: d.Product.Name, ProductID: d.ProductID, URL: "/#/coordenador", Body: notifyClip(msg, 200)})
	}
	for _, it := range changed {
		if it.Component != nil && it.Component.Class == "timeout" {
			e.ruleProposal(it)
		}
	}
}

// The existing recurrence threshold controls incident creation and notices. Once
// known, one new occurrence after closure starts a linked episode immediately.
func (e *Engine) addComponentIncident(d core.Demand, s core.LedgerStop, c core.CauseComponent, items []core.RecurringCause, stops []core.RecurringStop) (core.RecurringCause, bool, bool) {
	after, previous := "", ""
	for _, it := range items {
		if it.Version != core.IncidentContract || it.Component == nil || it.Component.ID != c.ID {
			continue
		}
		if it.Active() {
			if !addComponentStop(&it, d, s, c) {
				return it, false, false
			}
			if it.Status == core.RecurringRecovering {
				it.Status = core.RecurringOpen
				it.History = append(it.History, core.IncidentTransition{Status: it.Status, At: core.Now(), Reason: "nova ocorrência; recuperação continua sem prova"})
				if it.Recovery != nil {
					it.Recovery.Target = nil
					it.Recovery.Evidence = nil
				}
			}
			e.saveRecurring(it)
			return it, false, true
		}
		if end := it.Ended(); end > after {
			after, previous = end, it.ID
		}
	}
	demands := []string{}
	filtered := []core.RecurringStop{}
	for _, st := range stops {
		if after != "" && st.At <= after {
			continue
		}
		demands = core.Add(demands, st.DemandID)
		filtered = append(filtered, st)
	}
	if len(filtered) == 0 || previous == "" && len(demands) < core.RecurringMinDemands {
		return core.RecurringCause{}, false, false
	}
	p := e.currentProduct(d)
	it := core.RecurringCause{ID: core.ID(), Version: core.IncidentContract, ProductID: d.ProductID, Component: &c, Print: s.Print.Hash, Key: s.Print.Key, Text: c.Text, Situation: s.Print.Situation, Stage: s.Print.Stage, Checks: []string{c.Check}, Stops: filtered, Demands: demands, FirstAt: filtered[0].At, LastAt: filtered[len(filtered)-1].At, Status: core.RecurringOpen, CreatedAt: core.Now(), NoticeAt: core.Now(), Owner: p.Owner, OwnerBackup: p.OwnerBackup, PreviousID: previous, Recovery: &core.IncidentRecovery{Criterion: incidentCriterion(c), Reason: "selecione o alvo antes de uma nova execução para comprovar recuperação"}}
	it.History = []core.IncidentTransition{{Status: it.Status, At: it.CreatedAt, Reason: "recorrência observada pelo controlador; nenhuma dispensa concedida"}}
	e.saveRecurring(it)
	return it, true, true
}

func addComponentStop(it *core.RecurringCause, d core.Demand, s core.LedgerStop, c core.CauseComponent) bool {
	for _, old := range it.Stops {
		if old.DemandID == d.ID && old.EventID == s.EventID {
			return false
		}
	}
	ref := c.Evidence
	it.Stops = append(it.Stops, core.RecurringStop{DemandID: d.ID, ProductID: d.ProductID, EventID: s.EventID, Print: s.Print.Hash, At: s.At, ComponentID: c.ID, Evidence: &ref})
	it.Demands = core.Add(it.Demands, d.ID)
	if s.At > it.LastAt {
		it.LastAt = s.At
	}
	return true
}

// RecurringsOf contains all components of this stop, without transferring the
// old whole-stop question/answer to any component.
func (e *Engine) RecurringsOf(d core.Demand, stop int64) []core.RecurringCause {
	s, _, ok := e.CauseOf(d.ID, stop)
	if !ok {
		return nil
	}
	items, _ := e.Store.RecurringCauses(d.ProductID)
	out := []core.RecurringCause{}
	for _, it := range items {
		if !it.MatchesStop(s) {
			continue
		}
		for _, st := range it.Stops {
			if st.DemandID == d.ID && st.EventID == stop {
				out = append(out, it)
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Active() != out[j].Active() {
			return out[i].Active()
		}
		return out[i].CreatedAt > out[j].CreatedAt
	})
	return out
}

// incidentSummaries is bounded for dossiers/tools while full observations stay in
// their document and authenticated run, including a declared truncation count.
func (e *Engine) incidentSummaries(d core.Demand, stop int64) map[string]any {
	items := e.RecurringsOf(d, stop)
	out := []any{}
	for _, it := range items[:min(len(items), 20)] {
		out = append(out, map[string]any{"id": it.ID, "version": it.Version, "text": it.Text, "status": it.Status, "status_label": core.RecurringStateNames[it.Status], "recovery_label": it.RecoveryLabel(), "component": it.Component, "recovery": it.Recovery, "affected_demands": len(it.Demands), "stops": len(it.Stops), "owner": it.Owner, "owner_backup": it.OwnerBackup, "proposal_id": it.ProposalID, "previous_id": it.PreviousID})
	}
	return map[string]any{"total": len(items), "truncated": len(items) > len(out), "items": out, "effect": "incidentes não aprovam nem retomam demandas"}
}

func (e *Engine) incidentTransition(it *core.RecurringCause, status, reason, by string) {
	it.Status = status
	it.History = append(it.History, core.IncidentTransition{Status: status, At: core.Now(), Reason: reason, By: by, Target: incidentTarget(*it)})
	if it.Recovery != nil && status != core.RecurringRecovering {
		it.Recovery.Target = nil
		it.Recovery.Evidence = nil
		it.Recovery.Environment = nil
		it.Recovery.Reason = reason
	}
}

func (e *Engine) incidentResolution(it *core.RecurringCause, ref core.IncidentEvidence, environment *core.ObservationEnvironment) {
	it.Status, it.ResolvedAt = core.RecurringResolved, core.Now()
	it.Resolution = fmt.Sprintf("Recuperação observada na execução %s, commit %s; limitada ao alvo registrado, sem aprovar demandas", ref.RunID, ref.CommitSHA)
	it.Recovery.Evidence, it.Recovery.Environment, it.Recovery.Reason = &ref, environment, ""
	it.History = append(it.History, core.IncidentTransition{Status: it.Status, At: it.ResolvedAt, Reason: it.Resolution, Target: it.Recovery.Target, Evidence: &ref})
	e.saveRecurring(*it)
	_ = e.Store.Event("", "recurring_cause", it.Resolution)
}

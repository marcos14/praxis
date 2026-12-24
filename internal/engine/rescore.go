package engine

import (
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

// Rescore of the cards in triage when the criteria of the product change (decision 39). The score
// is the controller's: the grades of the agent and the values of the fields of the card are kept
// in the intake, so new weights or scales give the new score without running the agent again. A
// decided card keeps the score it was decided with, and its demand keeps its own.

// RescoreIntakes applies the criteria of the product just saved (after; before is the registration
// it replaced) to its cards not decided yet, and records in each changed card what changed, from
// which score to which and who saved. A criterion of the agent the triage of a card has no grade
// for sends the card back to the queue of the triage, which respects the daily limit; nothing
// invents the grade. A card in triage now gets the criteria of now when its triage ends
// (finishTriage). It returns how many cards changed.
func (e *Engine) RescoreIntakes(before, after core.Product, by string) (int, error) {
	if after.Triage == nil {
		return 0, nil
	}
	var old []core.Criterion
	if before.Triage != nil {
		old = before.Triage.Criteria
	}
	changes := core.CriteriaChanges(old, after.Triage.Criteria)
	if len(changes) == 0 {
		return 0, nil
	}
	// A field a criterion reads now and did not read before is not in the cards as captured: the
	// next capture reads them again (a card of revision 0 is always read).
	read, unread := core.TriageFields(before), false
	for _, f := range core.TriageFields(after) {
		unread = unread || !core.Contains(read, f)
	}
	why := fmt.Sprintf("Critérios da triagem alterados por %s no cadastro do produto (%s)", by, strings.Join(changes, "; "))
	e.mu.Lock()
	defer e.mu.Unlock()
	intakes, err := store.List[core.Intake](e.Store, "intake")
	if err != nil {
		return 0, err
	}
	changed := 0
	for _, in := range intakes {
		if in.ProductID != after.ID || in.Decided() || in.Status == core.IntakeRunning {
			continue
		}
		touched := false
		if unread && in.Card.Rev != 0 {
			in.Card.Rev, touched = 0, true
		}
		if in.Triage != nil {
			next, missing := core.Rescore(*in.Triage, after.Triage.Criteria, in.Card.Fields)
			if len(missing) == 0 && in.Status == core.IntakeTriaged && len(in.Ungraded) > 0 {
				in.Ungraded, touched = nil, true // a deep one that waited for nobody
			}
			switch {
			case len(missing) > 0 && in.Status == core.IntakeTriaged && in.Triage.Deep:
				// Another deep triage costs hours: the card says what it has no grade for and a person asks
				// for another one if it matters (decision 114).
				if !reflect.DeepEqual(in.Ungraded, missing) {
					in.Ungraded, touched = missing, true
					e.Store.Event(in.ID, "intake_ungraded", fmt.Sprintf("%s, e o parecer não tem nota para %s. O score continua o dos critérios anteriores; a triagem funda não é refeita sozinha.", why, strings.Join(missing, ", ")))
				}
			case len(missing) > 0 && in.Status == core.IntakeTriaged:
				e.requeueUngraded(&in, missing, fmt.Sprintf("%s, e o parecer não tem nota para %s", why, strings.Join(missing, ", ")))
				touched = true
			case len(missing) > 0:
				// Already in the queue, or failed and waiting for a human: the next triage grades every
				// criterion of now.
			case !reflect.DeepEqual(next.Grades, in.Triage.Grades):
				was := in.Triage.Score
				in.Triage, touched = &next, true
				if next.Score != was {
					e.Store.Event(in.ID, "intake_regraded", fmt.Sprintf("%s: score de %s para %s, recalculado sem nova triagem (mesmas notas do agente e mesmos campos do card).", why, scoreText(was), scoreText(next.Score)))
				}
			}
		}
		if !touched {
			continue
		}
		in.UpdatedAt = core.Now()
		if err = e.Store.Put("intake", in.ID, in); err != nil {
			return changed, err
		}
		changed++
	}
	if changed > 0 {
		// A new score is a new order of the backlog, written where the rule allows (writeback.go:
		// only while the card holds the value the Praxis wrote); a card back in the queue is seen
		// in the next round.
		e.writeChecked, e.queueChecked = time.Time{}, time.Time{}
	}
	return changed, nil
}

// requeueUngraded sends back to the queue of the triage a card whose triage has no grade for the
// criteria missing; the opinion it had stays visible until the new one arrives. The caller holds
// mu and saves the card.
func (e *Engine) requeueUngraded(in *core.Intake, missing []string, why string) {
	now := core.Now()
	in.Status, in.Stale, in.Ungraded, in.QueuedAt, in.Notice = core.IntakeNew, true, missing, now, nil
	e.queueChecked = time.Time{}
	score := "sem score"
	if in.Triage != nil {
		score = "score " + scoreText(in.Triage.Score) + ", com os critérios anteriores"
	}
	e.Store.Event(in.ID, "intake_requeued", fmt.Sprintf("%s. Nota do agente não é inventada: o card voltou para a fila da triagem, que respeita o limite diário do produto. O parecer anterior (%s) continua visível até o novo chegar.", why, score))
}

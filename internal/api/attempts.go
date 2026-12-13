package api

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/marcos14/praxis/internal/core"
)

// The ledger of the causes of the stops of a demand (engine/attempts.go): which occurrence of its cause
// the stop of now is and what was tried for it, on the page of the demand, and the whole ledger in a
// route of reading, under the rule of reading of the demand.

// causeView is the cause of the stop of now as the page of the demand shows it.
type causeView struct {
	Hash       string        `json:"hash"`
	Text       string        `json:"text"`
	Occurrence int           `json:"occurrence"`
	Repeat     string        `json:"repeat"`
	Attempts   []attemptView `json:"attempts"`
	// Of is the attempts per cause of the product; Ladder, the ladder of the cause in words
	// (core.LadderState): which stop of how many, and what the next one leaves.
	Of     int    `json:"of"`
	Ladder string `json:"ladder,omitempty"`
}

type attemptView struct {
	At       string `json:"at"`
	Action   string `json:"action"`
	By       string `json:"by,omitempty"`
	Returned bool   `json:"returned,omitempty"`
	Text     string `json:"text"`
}

func attemptsView(list []core.Attempt) []attemptView {
	out := []attemptView{}
	for _, a := range list {
		out = append(out, attemptView{At: a.At, Action: a.Strategy.Action, By: a.By, Returned: a.Returned, Text: core.AttemptText(a)})
	}
	return out
}

// causeOf is the cause of the stop d is in now; nil when it is not stopped or its stop is no cause
// (the ledger has it only for the stops the coordinator is called for).
func (s *Server) causeOf(d core.Demand) *causeView {
	if s.Engine == nil || !core.Stopped(d) {
		return nil
	}
	stop, _ := s.Store.LastEventID(d.ID, core.StopKinds...)
	ls, attempts, ok := s.Engine.CauseOf(d.ID, stop)
	if !ok {
		return nil
	}
	n := s.Engine.AttemptsOf(d)
	return &causeView{Hash: ls.Print.Hash, Text: ls.Print.Text, Occurrence: ls.Occurrence, Repeat: core.RepeatText(ls.Occurrence), Attempts: attemptsView(attempts),
		Of: n, Ladder: core.LadderState(ls.Occurrence, n)}
}

// demandAttempts: GET /demands/{id}/attempts, the ledger of the demand: each stop with the print of its
// cause and its occurrence, and each attempt with the stop it answered and whether the cause came back.
func (s *Server) demandAttempts(w http.ResponseWriter, r *http.Request) {
	l, err := s.Engine.Ledger(r.PathValue("id"))
	switch {
	case errors.Is(err, sql.ErrNoRows):
		problem(w, 404, errNoDemand)
		return
	case err != nil:
		problem(w, 500, err)
		return
	}
	stops := []map[string]any{}
	for _, st := range l.Stops {
		stops = append(stops, map[string]any{"event_id": st.EventID, "kind": st.Kind, "at": st.At, "print": st.Print, "occurrence": st.Occurrence,
			"repeat": core.RepeatText(st.Occurrence), "candidate_sha": st.CandidateSHA, "iteration": st.Iteration, "rebuilt": st.Rebuilt})
	}
	attempts := []map[string]any{}
	for _, a := range l.Attempts {
		attempts = append(attempts, map[string]any{"id": a.ID, "stop_event_id": a.StopEventID, "print": a.Print, "strategy": a.Strategy, "by": a.By,
			"via": a.Via, "at": a.At, "returned": a.Returned, "returned_event_id": a.ReturnedEventID, "rebuilt": a.Rebuilt, "text": core.AttemptText(a)})
	}
	respond(w, 200, map[string]any{"demand_id": r.PathValue("id"), "stops": stops, "attempts": attempts, "rebuilt": l.Rebuilt})
}

package api

import (
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/security"
	"io"
	"net/http"
	"time"
)

// The page of a demand does not redraw on a timer: it holds a stream (Server-Sent Events)
// that only says "the demand changed", and reads GET /demands/{id} again when told. The
// stream carries no data of the demand, is read-only and open to any authenticated access,
// like the other live views. It is the one route that stays open: it lifts the
// connection's read deadline and gives each write its own.

var (
	// streamPoll is how often an open stream looks for a change. The look is a counter kept
	// in memory (store.Changes) and the VM screen of the demand; the database is read only
	// when something was written.
	streamPoll = time.Second
	// streamBeat is the silence after which a comment is sent: proxies drop quiet connections,
	// and a write is how a client that went away is noticed.
	streamBeat = 15 * time.Second
	// streamLife ends the stream: the browser opens another one, which passes through the
	// authentication again (a revoked access stops receiving within this time).
	streamLife = 10 * time.Minute
	// streamWrite is how long one write may take to reach the client.
	streamWrite = 10 * time.Second
)

// demandView is what the page of a demand shows: GET /demands/{id}.
func (s *Server) demandView(id string, after int64) (map[string]any, error) {
	var d core.Demand
	if err := s.Store.Get("demand", id, &d); err != nil {
		return nil, errNoDemand
	}
	runs, err := s.Store.Runs(d.ID)
	if err != nil {
		return nil, err
	}
	events, err := s.Store.Events(d.ID, after)
	if err != nil {
		return nil, err
	}
	// link: the other demand of a link (decision 31, phase 5), so the page follows it too.
	// The ceiling of cost from the start (decision 97): a view, nothing saved.
	d = core.CostPreview(d, engine.LoadSettings(s.Store, s.Defaults).CostCeilingOn())
	view := map[string]any{"demand": d, "column": core.Column(d), "runs": runs, "events": events, "screen": s.Screens.ForDemand(d.ID), "link": s.linkFor(d)}
	// How many times the demand entered each stage (decision 88), counted here, not on the page.
	view["passes"] = core.StagePasses(runs)
	// The coordination of the stop of now (coordination.go): only with the coordinator on and one
	// for this stop, so with the mode off the page is the one of before.
	if c := s.coordinationOf(d); c != nil {
		view["coordination"] = c
	}
	// The cause of the stop of now in the ledger of the demand (attempts.go): which occurrence of it
	// this is and what was tried for it, in any mode of the coordinator.
	if c := s.causeOf(d); c != nil {
		view["cause"] = c
	}
	// The acceptance criteria with their IDs and the findings by what they do to the demand (decision
	// 92): the panel shows them as the server derived them.
	view["criteria"] = core.AcceptanceItems(d)
	// The evidence book (decision 94): the proofs of each criterion, as the controller keeps them.
	var book core.EvidenceBook
	if s.Store.Get("evidence_book", d.ID, &book) == nil && len(book.Entries) > 0 {
		view["evidence_book"] = book.Entries
	}
	// The environment of data of the demand (decision 101), when it has or had one.
	var env core.DemandEnv
	if s.Store.Get(core.DemandEnvKind, d.ID, &env) == nil {
		env.Ops = nil
		view["demand_env"] = env
		if s.Engine != nil {
			if repair := s.Engine.EnvRepair(d.ID); repair != "" {
				view["demand_env_repair"] = repair
			}
		}
	}
	if f := findingsView(d); f != nil {
		view["findings"] = f
	}
	// The proofs of the preexisting problems at the target commit (engine/proof.go), by problem.
	if p := proofsOf(d); p != nil {
		view["proofs"] = p
	}
	// The report of a demand ended without conclusion (engine/giveup.go), in the words of its event,
	// and its mark, until a person reopens it.
	if d.Status == core.GivenUp && d.GivenUp != nil {
		given := map[string]string{"mark": d.GivenUp.Mark(), "report": core.GiveUpText(d.Title, *d.GivenUp)}
		if core.Refused(d) {
			// Refused by its analysis (decision 117): the page names the end as a refusal.
			given["refused"] = core.RefusedName
		}
		view["given_up"] = given
	}
	// Who answers for the demand (questions.go): its own responsible person or, without one, the
	// owner of the product; nothing in a product without an owner.
	var p core.Product
	found := s.Store.Get("product", d.ProductID, &p) == nil
	// The escalation route of each authoring stage and the rung in force (engine/ladder.go).
	if found {
		if r := s.routesOf(d, p); len(r) > 0 {
			view["routes"] = r
		}
	}
	if found && (p.Owner != "" || d.Owner != "") {
		owner := map[string]string{"id": d.Owner, "name": s.Store.UserName(d.Owner), "from": "demand"}
		if owner["name"] == "" {
			owner = map[string]string{"id": p.Owner, "name": s.Store.UserName(p.Owner), "from": "product"}
		}
		view["owner"] = owner
	}
	return view, nil
}

var errNoDemand = errors.New("demanda não encontrada")

// routeView is the escalation route of an authoring stage of a demand as its page shows it: the rungs
// of the product, the one in force (0: the stage is not on the route), the harness and the model the
// stage runs with, and the next rung a change of route would go to, or why there is none.
type routeView struct {
	Stage   core.Stage `json:"stage"`
	Name    string     `json:"name"`
	Rungs   []string   `json:"rungs"`
	InForce int        `json:"in_force"`
	Harness string     `json:"harness,omitempty"`
	Model   string     `json:"model,omitempty"`
	Next    string     `json:"next,omitempty"`
	Why     string     `json:"why,omitempty"`
	// Possible: the stage is the one stopped now and has a next rung, so "Trocar a rota" may move it
	// (Next). A stopped stage without one has Why instead.
	Possible bool `json:"possible,omitempty"`
}

// routesOf are the routes of the authoring stages of d with a route in product p, or with a rung or a
// model set on the demand.
func (s *Server) routesOf(d core.Demand, p core.Product) []routeView {
	out := []routeView{}
	next := core.RouteOption{}
	if s.Engine != nil {
		next = s.Engine.NextRouteOf(d)
	}
	for _, st := range core.RouteStages {
		rungs := p.Routes[st]
		if len(rungs) == 0 && d.RouteRung[st] == 0 && d.StageModel[st] == "" {
			continue
		}
		v := routeView{Stage: st, Name: core.StageNames[st], Rungs: []string{}, InForce: d.RouteRung[st], Harness: d.StageHarness[st], Model: d.StageModel[st]}
		for _, r := range rungs {
			v.Rungs = append(v.Rungs, core.RungText(r))
		}
		if next.Stage == st && core.Stopped(d) && engine.Guidable(d) {
			// Possible only with a next rung: a route used up says why, next to it, and offers nothing.
			if next.To > 0 {
				v.Next = fmt.Sprintf("degrau %d (%s)", next.To, core.RungText(next.Rung))
				v.Possible = true
			} else {
				v.Why = next.Reason
			}
		}
		out = append(out, v)
	}
	return out
}

// demandVersion identifies the content of demandView: equal while the page would be the same.
func (s *Server) demandVersion(id string) (string, error) {
	view, err := s.demandView(id, 0)
	if err != nil {
		return "", err
	}
	// A product-scoped decision can be revoked without changing this demand.
	// Include only its digest in the stream version; no decision or private
	// authoring context is emitted by the stream.
	if s.Engine != nil {
		if decisions, decisionErr := s.Engine.PreexistingDecisions(id); decisionErr == nil {
			view["exact_decisions_version"] = security.Hash(core.JSON(decisions))
		}
	}
	return security.Hash(core.JSON(view)), nil
}

// screenOf is the VM screen the page of the demand offers now ("" without one). It lives in
// memory, so it changes without a write in the store.
func (s *Server) screenOf(id string) string {
	if info := s.Screens.ForDemand(id); info != nil {
		return info.ID
	}
	return ""
}

// demandStream answers GET /demands/{id}/stream with text/event-stream: an event "change"
// each time what GET /demands/{id} returns became different, and comments in between.
func (s *Server) demandStream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	changes, screen := s.Store.Changes(), s.screenOf(id)
	version, err := s.demandVersion(id)
	if err != nil {
		status := 500
		if errors.Is(err, errNoDemand) {
			status = 404
		}
		problem(w, status, err)
		return
	}
	rc := http.NewResponseController(w)
	// Nothing else is read from a GET; without this the server's ReadTimeout would end the
	// request in the middle of the stream.
	rc.SetReadDeadline(time.Time{})
	last := time.Now()
	send := func(text string) bool {
		rc.SetWriteDeadline(time.Now().Add(streamWrite))
		if _, err := io.WriteString(w, text); err != nil {
			return false
		}
		last = time.Now()
		return rc.Flush() == nil
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("X-Accel-Buffering", "no") // a proxy must not hold the events
	// The browser waits this long before opening the stream again.
	if !send("retry: 3000\n\n") {
		return
	}
	tick := time.NewTicker(streamPoll)
	defer tick.Stop()
	end := time.NewTimer(streamLife)
	defer end.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.closing:
			return
		case <-end.C:
			return
		case <-tick.C:
		}
		if c, sc := s.Store.Changes(), s.screenOf(id); c != changes || sc != screen {
			changes, screen = c, sc
			next, err := s.demandVersion(id)
			if err != nil {
				return
			}
			if next != version {
				version = next
				if !send("event: change\ndata: " + version + "\n\n") {
					return
				}
				continue
			}
		}
		if time.Since(last) >= streamBeat && !send(": ok\n\n") {
			return
		}
	}
}

// Close ends the open streams, so that stopping the server does not wait for them.
func (s *Server) Close() {
	s.closeOnce.Do(func() {
		if s.closing != nil {
			close(s.closing)
		}
	})
}

// findingView is a finding of the ledger as the page of the demand lists it.
type findingView struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Ground string `json:"ground,omitempty"`
	Note   string `json:"note,omitempty"`
}

// findingsView groups the ledger of d by what each finding does to the demand under the rule of what
// returns it (decision 92); nil when no finding has a ground nor is an observation.
func findingsView(d core.Demand) map[string][]findingView {
	items := core.AcceptanceItems(d)
	groups := map[string][]findingView{}
	for _, f := range d.FindingsLedger {
		v := findingView{ID: f.ID, Title: f.Title, Ground: core.GroundText(items, f), Note: f.DemotedNote}
		switch {
		case f.Kind == "observation" && f.Demoted == core.DemotedOutsideUsage:
			groups["outside"] = append(groups["outside"], v)
		case f.Kind == "observation":
			if v.Note == "" {
				v.Note = f.Justification
			}
			groups["observations"] = append(groups["observations"], v)
		case core.Blocking(f):
			groups["blocking"] = append(groups["blocking"], v)
		case f.Kind == "defect" && f.State == "confirmed" && f.Basis != "":
			groups["fixed"] = append(groups["fixed"], v)
		}
	}
	if len(groups) == 0 {
		return nil
	}
	return groups
}

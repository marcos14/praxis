package api

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/marcos14/praxis/internal/core"
)

// resetBench starts again the sessions of the roles and the bench of a demand that is not running
// (decision 89): POST /demands/{id}/bench/reset. The next entry of each role starts a new
// conversation, with notes of passage, and a new workspace.
func (s *Server) resetBench(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	before, _ := s.Store.LastEventID(id)
	if err := s.Engine.ResetBench(id, who(r).Name); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			problem(w, 404, errors.New("demanda não encontrada"))
		} else {
			problem(w, 409, err)
		}
		return
	}
	s.Store.MarkEvents(id, before, []string{"bench_reset"}, who(r).Name, core.ViaScreen)
	var d core.Demand
	if err := s.Store.Get("demand", id, &d); err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, 200, d)
}

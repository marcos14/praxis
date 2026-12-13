package api

import (
	"database/sql"
	"errors"
	"net/http"
)

func (s *Server) acceptScope(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Fingerprint string `json:"fingerprint"`
		Candidate   string `json:"candidate_sha"`
		Target      string `json:"target_sha"`
		Text        string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	d, err := s.Engine.AcceptScope(r.Context(), r.PathValue("id"), in.Fingerprint, in.Candidate, in.Target, in.Text, actor(r))
	if err != nil {
		code := 409
		if errors.Is(err, sql.ErrNoRows) {
			code = 404
		}
		problem(w, code, err)
		return
	}
	respond(w, 200, d)
}

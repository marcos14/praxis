package api

import (
	"database/sql"
	"errors"
	"github.com/marcos14/praxis/internal/core"
	"net/http"
)

// Linked demands (decision 31, phase 5): the human decision on a change the analysis declared in
// another product, and the link both demands show.

// createLinked creates the linked demand in the other product with the kind the human chose.
func (s *Server) createLinked(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind string `json:"kind"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := core.ValidateKind(in.Kind, false); err != nil {
		problem(w, 400, err)
		return
	}
	var d core.Demand
	err := s.decideAround(r, core.ActCreateLink, func() (err error) {
		d, _, err = s.Engine.CreateLinked(r.PathValue("id"), in.Kind, who(r).Name)
		return err
	})
	linkResult(w, d, err)
}

// skipLinked sends the demand on without the linked demand; the text is required.
func (s *Server) skipLinked(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	text, err := core.CleanDecisionText(in.Text, true)
	if err != nil {
		problem(w, 400, err)
		return
	}
	var d core.Demand
	err = s.decideAround(r, core.ActSkipLink, func() (err error) {
		d, err = s.Engine.SkipLinked(r.PathValue("id"), text, who(r).Name)
		return err
	})
	linkResult(w, d, err)
}

func linkResult(w http.ResponseWriter, d core.Demand, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		problem(w, 404, errors.New("demanda não encontrada"))
	case err != nil:
		problem(w, 409, err)
	default:
		respond(w, 200, d)
	}
}

// linkView is the other demand of a link, as both demands show it: the linked demand of a demand of
// origin, or the demand of origin of a linked one.
type linkView struct {
	Role      string `json:"role"` // linked (the other one is the linked demand) or origin
	DemandID  string `json:"demand_id"`
	Title     string `json:"title"`
	Product   string `json:"product"`
	Status    string `json:"status"`
	Column    string `json:"column"`
	PRURL     string `json:"pr_url,omitempty"`
	Cancelled bool   `json:"cancelled,omitempty"`
}

// linkOf finds the other demand of the link of d in demands (by ID), or nil.
func linkOf(d core.Demand, byID map[string]core.Demand) *linkView {
	id, role := "", ""
	switch {
	case d.Link != nil && d.Link.Decision != nil && d.Link.Decision.DemandID != "":
		id, role = d.Link.Decision.DemandID, "linked"
	case d.LinkedFrom != nil:
		id, role = d.LinkedFrom.DemandID, "origin"
	default:
		return nil
	}
	o, ok := byID[id]
	if !ok {
		return &linkView{Role: role, DemandID: id, Title: "Demanda não encontrada"}
	}
	return &linkView{Role: role, DemandID: o.ID, Title: o.Title, Product: o.Product.Name, Status: o.Status, Column: core.Column(o), PRURL: o.PRURL, Cancelled: o.Status == "cancelled"}
}

// linkFor reads the other demand of the link of d from the store.
func (s *Server) linkFor(d core.Demand) *linkView {
	byID := map[string]core.Demand{}
	for _, id := range []string{linkedID(d), originID(d)} {
		var o core.Demand
		if id != "" && s.Store.Get("demand", id, &o) == nil {
			byID[id] = o
		}
	}
	return linkOf(d, byID)
}

func linkedID(d core.Demand) string {
	if d.Link != nil && d.Link.Decision != nil {
		return d.Link.Decision.DemandID
	}
	return ""
}

func originID(d core.Demand) string {
	if d.LinkedFrom != nil {
		return d.LinkedFrom.DemandID
	}
	return ""
}

// linkAttention explains a demand waiting for a decision on a linked demand; reference is whether
// the product it names is reference-only (or no longer registered), which leaves only going on
// without it or cancelling.
func linkAttention(d core.Demand, reference bool) *boardAttention {
	l := d.Link
	reason := "A análise declarou que o pedido exige mudança no produto " + l.ProductName + " (@" + l.Source + "): " + l.Title + ". Um humano cria a demanda ligada nesse produto ou manda seguir sem ela, com uma orientação."
	if len(l.Undone) > 0 {
		reason = "A demanda ligada no produto " + l.ProductName + " foi cancelada. Um humano cria outra demanda ligada ou manda seguir sem ela, com uma orientação."
	}
	if reference {
		reason = "A análise declarou que o pedido exige mudança no produto " + l.ProductName + " (@" + l.Source + "), que é só de referência e não recebe demandas. Um humano manda seguir sem ela, com uma orientação, ou cancela esta demanda."
	}
	return &boardAttention{core.LinkPending, reason}
}

// linkReference reports whether the product a declaration names cannot receive a demand now.
func linkReference(d core.Demand, registered map[string]core.Product) bool {
	p, ok := registered[d.Link.ProductID]
	return !ok || p.ReferenceOnly
}

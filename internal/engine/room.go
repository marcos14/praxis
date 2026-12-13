package engine

import (
	"fmt"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

// RoomSubject resolves only public entity metadata and the existing responsible
// people. Discussion never enters a model prompt, dossier, decision or stage.
func (e *Engine) RoomSubject(owner, demandID, incidentID string) (string, []string, error) {
	if (demandID == "") == (incidentID == "") || len(demandID) > 128 || len(incidentID) > 128 {
		return "", nil, fmt.Errorf("%w: informe uma demanda ou um incidente", store.ErrRoomInput)
	}
	var p core.Product
	people := []string{}
	title := ""
	if demandID != "" {
		var d core.Demand
		if e.Store.Get("demand", demandID, &d) != nil || !e.Readable(owner, d) {
			return "", nil, store.ErrRoomNotFound
		}
		title = d.Title
		people = append(people, d.Owner)
		e.Store.Get("product", d.ProductID, &p)
	} else {
		var it core.RecurringCause
		if e.Store.Get(core.RecurringKind, incidentID, &it) != nil {
			return "", nil, store.ErrRoomNotFound
		}
		// A shared discussion can refer to every affected card; fail closed when
		// an installation restricts any of those cards for the caller.
		for _, id := range it.Demands {
			var d core.Demand
			if e.Store.Get("demand", id, &d) == nil && !e.Readable(owner, d) {
				return "", nil, store.ErrRoomNotFound
			}
		}
		title = it.Text
		people = append(people, it.Owner, it.OwnerBackup)
		e.Store.Get("product", it.ProductID, &p)
	}
	people = append(people, p.Owner, p.OwnerBackup)
	return core.ChatTitle(title), people, nil
}

func (e *Engine) OpenRoom(owner, demandID, incidentID string) (core.ChatDoc, error) {
	title, people, err := e.RoomSubject(owner, demandID, incidentID)
	if err != nil {
		return core.ChatDoc{}, err
	}
	// Responsible people must themselves be able to read the entity.
	initial := []string{}
	for _, id := range people {
		if id == "" || strings.HasPrefix(id, "key:") {
			continue
		}
		if _, _, err = e.RoomSubject(id, demandID, incidentID); err == nil {
			initial = append(initial, id)
		}
	}
	return e.Store.OpenRoom(core.SharedRoomID(demandID, incidentID), demandID, incidentID, title, owner, initial)
}

func (e *Engine) Room(owner, id string, audit bool) (core.ChatDoc, store.Actor, error) {
	c, a, err := e.Store.Room(id, owner, audit)
	if err != nil {
		return c, a, err
	}
	_, _, err = e.RoomSubject(owner, c.DemandID, c.IncidentID)
	return c, a, err
}

func (e *Engine) SendRoomMessage(owner, id, text, key, reply string) (core.ChatMessage, bool, error) {
	if _, _, err := e.Room(owner, id, false); err != nil {
		return core.ChatMessage{}, false, err
	}
	return e.Store.SendRoomMessage(id, owner, text, key, reply)
}

func (e *Engine) SetRoomParticipants(owner, id string, revision int, ids []string) (core.ChatDoc, error) {
	if len(ids) < 1 || len(ids) > core.RoomMaxParticipants {
		return core.ChatDoc{}, store.ErrRoomInput
	}
	// An administrator may explicitly change membership without reading the room.
	var c core.ChatDoc
	if e.Store.Get(core.ChatKind, id, &c) != nil || !c.Shared() {
		return c, store.ErrRoomNotFound
	}
	if _, _, err := e.RoomSubject(owner, c.DemandID, c.IncidentID); err != nil {
		return c, err
	}
	for _, person := range ids {
		if !c.HasParticipant(person) {
			if _, _, err := e.RoomSubject(person, c.DemandID, c.IncidentID); err != nil {
				return c, store.ErrRoomForbidden
			}
		}
	}
	return e.Store.SetRoomParticipants(id, owner, revision, ids)
}

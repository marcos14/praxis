package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

var (
	ErrRoomNotFound    = errors.New("sala não encontrada")
	ErrRoomForbidden   = errors.New("você não participa desta sala ou não tem permissão; peça um convite")
	ErrRoomConflict    = errors.New("a sala mudou; atualize os participantes antes de salvar")
	ErrRoomKeyConflict = errors.New("esta chave de envio já foi usada com outro conteúdo")
	ErrRoomInput       = errors.New("dados da sala inválidos")
	ErrRoomLimit       = errors.New("a sala atingiu o limite de mensagens")
)

func roomGet(q actorReader, id string) (core.ChatDoc, error) {
	var c core.ChatDoc
	var b string
	err := q.QueryRow("SELECT body FROM documents WHERE kind=? AND id=?", core.ChatKind, id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrRoomNotFound
	}
	if err != nil {
		return c, err
	}
	if err = json.Unmarshal([]byte(b), &c); err != nil {
		return c, err
	}
	if !c.Shared() {
		return c, ErrRoomNotFound
	}
	return c, nil
}

func roomActor(q actorReader, id string) (Actor, error) {
	a, err := ownerActor(q, id)
	if err != nil || a.MustChange || !a.Can(core.PermChat) {
		return a, ErrRoomForbidden
	}
	return a, nil
}

func (s *Store) RoomManager(c core.ChatDoc, id string, a Actor) bool {
	return roomManager(s.DB, c, id, a)
}

func roomManager(q actorReader, c core.ChatDoc, id string, a Actor) bool {
	if !a.Can(core.PermChat) {
		return false
	}
	if a.Can(core.PermUsers) {
		return true
	}
	if !c.HasParticipant(id) {
		return false
	}
	if c.Owner == id {
		return true
	}
	if a.Kind != "user" {
		return false
	}
	get := func(kind, id string, v any) bool {
		var b string
		return q.QueryRow("SELECT body FROM documents WHERE kind=? AND id=?", kind, id).Scan(&b) == nil && json.Unmarshal([]byte(b), v) == nil
	}
	product := ""
	if c.DemandID != "" {
		var d core.Demand
		if !get("demand", c.DemandID, &d) {
			return false
		}
		if d.Owner == id {
			return true
		}
		product = d.ProductID
	}
	if c.IncidentID != "" {
		var it core.RecurringCause
		if !get(core.RecurringKind, c.IncidentID, &it) {
			return false
		}
		if it.Owner == id || it.OwnerBackup == id {
			return true
		}
		product = it.ProductID
	}
	var p core.Product
	return get("product", product, &p) && (p.Owner == id || p.OwnerBackup == id)
}

func roomPut(tx *sql.Tx, kind, id string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO documents(kind,id,body,created) VALUES(?,?,?,?) ON CONFLICT(kind,id) DO UPDATE SET body=excluded.body", kind, id, string(b), core.Now())
	return err
}

// OpenRoom serializes competing creators in the same transaction as initial
// membership. Existing rooms never silently invite the caller.
func (s *Store) OpenRoom(id, demandID, incidentID, title, owner string, initial []string) (core.ChatDoc, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return core.ChatDoc{}, err
	}
	defer tx.Rollback()
	a, err := roomActor(tx, owner)
	if err != nil {
		return core.ChatDoc{}, err
	}
	c, err := roomGet(tx, id)
	if err == nil {
		if c.DemandID != demandID || c.IncidentID != incidentID {
			return c, ErrRoomConflict
		}
		if !c.HasParticipant(owner) {
			return c, ErrRoomForbidden
		}
		return c, nil
	}
	if !errors.Is(err, ErrRoomNotFound) {
		return c, err
	}
	// Distinguish a hash collision with an existing private conversation.
	var exists int
	if err = tx.QueryRow("SELECT count(*) FROM documents WHERE kind=? AND id=?", core.ChatKind, id).Scan(&exists); err != nil {
		return c, err
	}
	if exists != 0 {
		return c, ErrRoomConflict
	}
	now := core.Now()
	c = core.ChatDoc{ID: id, Scope: core.ChatShared, Owner: owner, OwnerName: a.Name, DemandID: demandID, IncidentID: incidentID, Title: title, Revision: 1, CreatedAt: now, UpdatedAt: now, Participants: []core.ChatParticipant{{ID: owner, Name: a.Name}}}
	for _, id := range initial {
		if id == "" || c.HasParticipant(id) {
			continue
		}
		person, err := roomActor(tx, id)
		if err != nil || person.Kind != "user" {
			continue
		}
		if len(c.Participants) == core.RoomMaxParticipants {
			return c, ErrRoomInput
		}
		c.Participants = append(c.Participants, core.ChatParticipant{ID: id, Name: person.Name})
	}
	if err = roomPut(tx, core.ChatKind, id, c); err != nil {
		return c, err
	}
	if err = tx.Commit(); err == nil {
		s.changes.Add(1)
	}
	return c, err
}

func (s *Store) Room(id, owner string, audit bool) (core.ChatDoc, Actor, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return core.ChatDoc{}, Actor{}, err
	}
	defer tx.Rollback()
	c, err := roomGet(tx, id)
	if err != nil {
		return c, Actor{}, err
	}
	a, err := ownerActor(tx, owner)
	if err != nil || a.MustChange {
		return c, a, ErrRoomForbidden
	}
	if audit {
		if !a.Can(core.PermUsers) {
			return c, a, ErrRoomForbidden
		}
	} else if !a.Can(core.PermChat) || !c.HasParticipant(owner) {
		return c, a, ErrRoomForbidden
	}
	return c, a, nil
}

// Roster edits are CAS; they leave a durable system message in the same commit.
func (s *Store) SetRoomParticipants(id, owner string, revision int, ids []string) (core.ChatDoc, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return core.ChatDoc{}, err
	}
	defer tx.Rollback()
	c, err := roomGet(tx, id)
	if err != nil {
		return c, err
	}
	a, err := roomActor(tx, owner)
	if err != nil || !roomManager(tx, c, owner, a) {
		return c, ErrRoomForbidden
	}
	if revision != c.Revision {
		return c, ErrRoomConflict
	}
	if len(ids) == 0 || len(ids) > core.RoomMaxParticipants {
		return c, fmt.Errorf("%w: informe de 1 a %d participantes", ErrRoomInput, core.RoomMaxParticipants)
	}
	slices.Sort(ids)
	people := []core.ChatParticipant{}
	for i, id := range ids {
		if id == "" || i > 0 && ids[i-1] == id {
			return c, ErrRoomInput
		}
		person, err := roomActor(tx, id)
		if err != nil || person.Kind != "user" {
			// An inactive member or the creator key can remain, but cannot be invited anew.
			if !c.HasParticipant(id) {
				return c, fmt.Errorf("%w: participante sem acesso ativo à conversa", ErrRoomInput)
			}
			for _, p := range c.Participants {
				if p.ID == id {
					people = append(people, p)
				}
			}
		} else {
			people = append(people, core.ChatParticipant{ID: id, Name: person.Name})
		}
	}
	previous := []string{}
	for _, p := range c.Participants {
		previous = append(previous, p.ID)
	}
	slices.Sort(previous)
	if slices.Equal(previous, ids) {
		return c, nil
	}
	added, removed := []string{}, []string{}
	for _, p := range people {
		if !c.HasParticipant(p.ID) {
			added = append(added, p.Name)
		}
	}
	for _, p := range c.Participants {
		if !slices.Contains(ids, p.ID) {
			removed = append(removed, p.Name)
		}
	}
	text := "Participantes atualizados."
	if len(added) > 0 {
		text += " Incluídos: " + strings.Join(added, ", ") + "."
	}
	if len(removed) > 0 {
		text += " Removidos: " + strings.Join(removed, ", ") + "."
	}
	c.Participants, c.Revision, c.Sequence, c.UpdatedAt = people, c.Revision+1, c.Sequence+1, core.Now()
	m := core.ChatMessage{ID: core.ID(), ChatID: id, Role: core.ChatSystem, Sequence: c.Sequence, AuthorID: owner, AuthorName: a.Name, Text: text, CreatedAt: c.UpdatedAt}
	if err = roomPut(tx, core.ChatMessageKind, m.ID, m); err != nil {
		return c, err
	}
	if err = roomPut(tx, core.ChatKind, id, c); err != nil {
		return c, err
	}
	if err = tx.Commit(); err == nil {
		s.changes.Add(1)
	}
	return c, err
}

var roomClientKey = regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`)

func (s *Store) RecordRoomAudit(id, owner string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	c, err := roomGet(tx, id)
	if err != nil {
		return err
	}
	a, err := ownerActor(tx, owner)
	if err != nil || a.MustChange || !a.Can(core.PermUsers) {
		return ErrRoomForbidden
	}
	_, err = tx.Exec("INSERT INTO events(demand_id,kind,message,created,actor,via) VALUES(?,?,?,?,?,?)", c.DemandID, "room_audit", "Leitura administrativa da sala "+c.ID+" por "+owner, core.Now(), a.Name, "room_audit")
	if err != nil {
		return err
	}
	if err = tx.Commit(); err == nil {
		s.changes.Add(1)
	}
	return err
}

func (s *Store) RoomIncidents(demandID string, limit int) ([]core.RecurringCause, error) {
	return scanDocs[core.RecurringCause](s, "SELECT body FROM documents WHERE kind=? AND EXISTS(SELECT 1 FROM json_each(documents.body,'$.demands') d WHERE d.value=?) ORDER BY created DESC,id LIMIT ?", core.RecurringKind, demandID, limit)
}

func (s *Store) SendRoomMessage(id, owner, text, key, reply string) (core.ChatMessage, bool, error) {
	var m core.ChatMessage
	clean, err := core.CleanQuestion(text)
	if err != nil || !roomClientKey.MatchString(key) {
		return m, false, fmt.Errorf("%w: texto ou chave de envio inválidos", ErrRoomInput)
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return m, false, err
	}
	defer tx.Rollback()
	c, err := roomGet(tx, id)
	if err != nil {
		return m, false, err
	}
	a, err := roomActor(tx, owner)
	if err != nil || !c.HasParticipant(owner) {
		return m, false, ErrRoomForbidden
	}
	var b string
	err = tx.QueryRow("SELECT body FROM documents WHERE kind=? AND json_extract(body,'$.chat_id')=? AND json_extract(body,'$.author_id')=? AND json_extract(body,'$.client_key')=?", core.ChatMessageKind, id, owner, key).Scan(&b)
	if err == nil {
		if err = json.Unmarshal([]byte(b), &m); err != nil {
			return m, false, err
		}
		if m.Text != clean || m.ReplyTo != reply {
			return core.ChatMessage{}, false, ErrRoomKeyConflict
		}
		return m, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return m, false, err
	}
	if reply != "" {
		var chatID string
		if err = tx.QueryRow("SELECT json_extract(body,'$.chat_id') FROM documents WHERE kind=? AND id=?", core.ChatMessageKind, reply).Scan(&chatID); err != nil || chatID != id {
			return m, false, fmt.Errorf("%w: resposta deve citar mensagem desta sala", ErrRoomInput)
		}
	}
	if c.Sequence >= core.RoomMaxMessages {
		return m, false, ErrRoomLimit
	}
	c.Sequence, c.UpdatedAt = c.Sequence+1, core.Now()
	m = core.ChatMessage{ID: core.ID(), ChatID: id, Role: core.ChatUser, Sequence: c.Sequence, AuthorID: owner, AuthorName: a.Name, ClientKey: key, Text: clean, ReplyTo: reply, CreatedAt: c.UpdatedAt}
	if err = roomPut(tx, core.ChatMessageKind, m.ID, m); err != nil {
		return m, false, err
	}
	if err = roomPut(tx, core.ChatKind, id, c); err != nil {
		return m, false, err
	}
	if err = tx.Commit(); err == nil {
		s.changes.Add(1)
	}
	return m, false, err
}

func (s *Store) RoomMessages(id string, before, after int64, limit int) ([]core.ChatMessage, bool, error) {
	if limit < 1 || limit > core.RoomMaxPage || before < 0 || after < 0 || before > 0 && after > 0 {
		return nil, false, ErrRoomInput
	}
	q, args := "SELECT body FROM documents WHERE kind=? AND json_extract(body,'$.chat_id')=?", []any{core.ChatMessageKind, id}
	if before > 0 {
		q += " AND json_extract(body,'$.sequence')<?"
		args = append(args, before)
	}
	if after > 0 {
		q += " AND json_extract(body,'$.sequence')>?"
		args = append(args, after)
	}
	q += " ORDER BY json_extract(body,'$.sequence')"
	if after == 0 {
		q += " DESC"
	}
	q += " LIMIT ?"
	args = append(args, limit+1)
	msgs, err := scanDocs[core.ChatMessage](s, q, args...)
	if err != nil {
		return nil, false, err
	}
	more := len(msgs) > limit
	if more {
		msgs = msgs[:limit]
	}
	if after == 0 {
		slices.Reverse(msgs)
	}
	return msgs, more, nil
}

// Candidate lookup exposes names and stable identities only, never e-mail or role.
func (s *Store) RoomCandidates(after string, limit int) ([]core.ChatParticipant, bool, error) {
	if limit < 1 || limit > core.RoomMaxPage {
		return nil, false, ErrRoomInput
	}
	rows, err := s.DB.Query("SELECT u.id,u.name FROM users u WHERE u.enabled=1 AND u.must_change=0 AND u.id>? AND (u.role_id=? OR EXISTS(SELECT 1 FROM roles r,json_each(r.permissions) p WHERE r.id=u.role_id AND p.value=?)) ORDER BY u.id LIMIT ?", after, core.AdminRole, core.PermChat, limit+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []core.ChatParticipant{}
	for rows.Next() {
		var p core.ChatParticipant
		if err = rows.Scan(&p.ID, &p.Name); err != nil {
			return nil, false, err
		}
		out = append(out, p)
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	return out, more, rows.Err()
}

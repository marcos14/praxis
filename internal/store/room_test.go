package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

func roomStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rooms.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	for _, id := range []string{"ana", "bia"} {
		if _, err = s.DB.Exec("INSERT INTO users(id,name,email,password,role_id,enabled,must_change,created) VALUES(?,?,?,?,?,1,0,?)", id, id, id+"@example.test", "unused", "requester", core.Now()); err != nil {
			t.Fatal(err)
		}
	}
	return s, path
}

func TestRoomConcurrentCreationAndIdempotentDelivery(t *testing.T) {
	s, path := roomStore(t)
	id := core.SharedRoomID("d", "")
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			c, err := s.OpenRoom(id, "d", "", "Demanda", "ana", []string{"bia"})
			if err != nil || c.ID != id || len(c.Participants) != 2 {
				t.Errorf("open: %+v %v", c, err)
			}
		})
	}
	wg.Wait()
	results := make(chan core.ChatMessage, 20)
	for range 20 {
		wg.Go(func() {
			m, _, err := s.SendRoomMessage(id, "ana", "Mesmo envio", "request_123", "")
			if err != nil {
				t.Error(err)
			}
			results <- m
		})
	}
	wg.Wait()
	close(results)
	message := ""
	for m := range results {
		if message == "" {
			message = m.ID
		}
		if m.ID != message || m.Sequence != 1 || m.AuthorName != "ana" {
			t.Errorf("duplicate: %+v", m)
		}
	}
	if _, _, err := s.SendRoomMessage(id, "ana", "Alterado", "request_123", ""); !errors.Is(err, ErrRoomKeyConflict) {
		t.Fatal(err)
	}
	if _, _, err := s.SendRoomMessage(id, "ana", "Mesmo envio", "request_123", "another"); !errors.Is(err, ErrRoomKeyConflict) {
		t.Fatal(err)
	}
	if _, _, err := s.SendRoomMessage(id, "bia", "Mesmo envio", "request_123", message); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SendRoomMessage(id, "ana", "Resposta", "request_456", "private-message"); !errors.Is(err, ErrRoomInput) {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	m, replayed, err := reopened.SendRoomMessage(id, "ana", "Mesmo envio", "request_123", "")
	if err != nil || !replayed || m.ID != message {
		t.Fatal(m, replayed, err)
	}
	msgs, more, err := reopened.RoomMessages(id, 0, 0, 10)
	if err != nil || more || len(msgs) != 2 {
		t.Fatal(msgs, more, err)
	}
}

func TestRoomMembershipCASRevocationAndPagination(t *testing.T) {
	s, _ := roomStore(t)
	c, err := s.OpenRoom(core.SharedRoomID("d", ""), "d", "", "Demanda", "ana", []string{"bia"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if _, _, err = s.SendRoomMessage(c.ID, "bia", fmt.Sprint(i), fmt.Sprintf("request_%d", i), ""); err != nil {
			t.Fatal(err)
		}
	}
	msgs, more, err := s.RoomMessages(c.ID, 0, 0, 2)
	if err != nil || !more || len(msgs) != 2 || msgs[0].Sequence != 4 || msgs[1].Sequence != 5 {
		t.Fatal(msgs, more, err)
	}
	msgs, more, err = s.RoomMessages(c.ID, 4, 0, 2)
	if err != nil || !more || msgs[0].Sequence != 2 || msgs[1].Sequence != 3 {
		t.Fatal(msgs, more, err)
	}
	msgs, more, err = s.RoomMessages(c.ID, 0, 2, 2)
	if err != nil || !more || msgs[0].Sequence != 3 || msgs[1].Sequence != 4 {
		t.Fatal(msgs, more, err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, ids := range [][]string{{"ana"}, {"bia"}} {
		wg.Go(func() { _, err := s.SetRoomParticipants(c.ID, "ana", 1, ids); errs <- err })
	}
	wg.Wait()
	close(errs)
	ok, conflict := 0, 0
	for err := range errs {
		if err == nil {
			ok++
		} else if errors.Is(err, ErrRoomConflict) || errors.Is(err, ErrRoomForbidden) {
			conflict++
		} else {
			t.Fatal(err)
		}
	}
	if ok != 1 || conflict != 1 {
		t.Fatal(ok, conflict)
	}
	var saved core.ChatDoc
	s.Get(core.ChatKind, c.ID, &saved)
	removed := "bia"
	if saved.HasParticipant("bia") {
		removed = "ana"
	}
	if _, _, err = s.SendRoomMessage(c.ID, removed, "não entra", "request_revoked", ""); !errors.Is(err, ErrRoomForbidden) {
		t.Fatal(err)
	}
	if _, _, err = s.Room(c.ID, removed, false); !errors.Is(err, ErrRoomForbidden) {
		t.Fatal(err)
	}
	active := saved.Participants[0].ID
	if _, err = s.DB.Exec("UPDATE users SET enabled=0 WHERE id=?", active); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.SendRoomMessage(c.ID, active, "não entra", "request_disabled", ""); !errors.Is(err, ErrRoomForbidden) {
		t.Fatal(err)
	}
}

func TestRoomRetentionAndFullHistoryDoNotPreventRevocation(t *testing.T) {
	s, _ := roomStore(t)
	c, err := s.OpenRoom(core.SharedRoomID("d", ""), "d", "", "Demanda", "ana", []string{"bia"})
	if err != nil {
		t.Fatal(err)
	}
	c.Sequence = core.RoomMaxMessages
	c.UpdatedAt = "2000-01-01T00:00:00Z"
	s.Put(core.ChatKind, c.ID, c)
	p := core.ChatDoc{ID: "private", Owner: "ana", DemandID: "d", UpdatedAt: c.UpdatedAt}
	s.Put(core.ChatKind, p.ID, p)
	if _, _, err = s.SendRoomMessage(c.ID, "bia", "limite", "request_limit", ""); !errors.Is(err, ErrRoomLimit) {
		t.Fatal(err)
	}
	if _, err = s.SetRoomParticipants(c.ID, "ana", 1, []string{"ana"}); err != nil {
		t.Fatalf("ACL revocation blocked by content limit: %v", err)
	}
	list, err := s.Chats("ana", "d")
	if err != nil || len(list) != 1 || list[0].ID != p.ID {
		t.Fatal(list, err)
	}
	n, _, err := s.DeleteChatsBefore("2100-01-01T00:00:00Z")
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if _, _, err = s.Room(c.ID, "ana", false); err != nil {
		t.Fatal("shared history was deleted", err)
	}
}

func TestRoomLimitsCandidatesAndPrivateTurnQueries(t *testing.T) {
	s, _ := roomStore(t)
	c, err := s.OpenRoom(core.SharedRoomID("d", ""), "d", "", "Demanda", "ana", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"", strings.Repeat("ç", core.ChatMaxQuestion+1)} {
		if _, _, err = s.SendRoomMessage(c.ID, "ana", text, "request_limit", ""); !errors.Is(err, ErrRoomInput) {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"", "short", strings.Repeat("x", 129), "request/key"} {
		if _, _, err = s.SendRoomMessage(c.ID, "ana", "texto", key, ""); !errors.Is(err, ErrRoomInput) {
			t.Fatal(key, err)
		}
	}
	for _, ids := range [][]string{nil, {"ana", "ana"}, make([]string, core.RoomMaxParticipants+1), {"missing"}, {"key:missing"}} {
		if _, err = s.SetRoomParticipants(c.ID, "ana", 1, ids); !errors.Is(err, ErrRoomInput) {
			t.Fatal(ids, err)
		}
	}
	for _, limit := range []int{0, 101} {
		if _, _, err = s.RoomMessages(c.ID, 0, 0, limit); !errors.Is(err, ErrRoomInput) {
			t.Fatal(err)
		}
	}
	if _, _, err = s.RoomMessages(c.ID, 1, 1, 10); !errors.Is(err, ErrRoomInput) {
		t.Fatal(err)
	}
	candidates, more, err := s.RoomCandidates("", 1)
	if err != nil || !more || len(candidates) != 1 || candidates[0].ID != "ana" {
		t.Fatal(candidates, more, err)
	}
	candidates, more, err = s.RoomCandidates("ana", 1)
	if err != nil || more || len(candidates) != 1 || candidates[0].ID != "bia" {
		t.Fatal(candidates, more, err)
	}
	s.DB.Exec("UPDATE users SET must_change=1 WHERE id='bia'")
	candidates, more, err = s.RoomCandidates("ana", 100)
	if err != nil || more || len(candidates) != 0 {
		t.Fatal(candidates, more, err)
	}
	// Even an internally malformed assistant document cannot turn a team room
	// into the private model queue or consume a person's model quota.
	m := core.ChatMessage{ID: "malformed-turn", ChatID: c.ID, Role: core.ChatAssistant, Status: core.TurnQueued, CreatedAt: core.Now()}
	s.Put(core.ChatMessageKind, m.ID, m)
	turns, err := s.Turns(core.TurnQueued)
	if err != nil || len(turns) != 0 {
		t.Fatal(turns, err)
	}
	n, err := s.TurnsSince("2000-01-01T00:00:00Z", "ana")
	if err != nil || n != 0 {
		t.Fatal(n, err)
	}
	at, err := s.TurnAskedSince("2000-01-01T00:00:00Z", "ana", 0)
	if err != nil || at != "" {
		t.Fatal(at, err)
	}
}

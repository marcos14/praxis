package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
)

// The stream of a conversation (docs/REFERENCIA.md, "Conversa"): GET /chat/stream/{id} follows the
// turn open in the conversation with Server-Sent Events, only for its owner, as the page of a demand
// follows the demand (stream.go: same headers, same deadlines, same end with the server):
//
//   - activity: what the turn is doing now, in words ({"turn", "text"}): "Lendo a demanda #1886",
//     "Executando: retomar a demanda #1886", or, for a turn an account answers, its activity;
//   - delta: the text of the answer as the model writes it ({"turn", "text", "reset"}); reset: the
//     text so far is replaced by this one (the mask changed what was already sent);
//   - message: the end of the turn, as GET /chat/{id} shows it ({"turn", "message"}), answered,
//     failed or cancelled; the stream ends after it;
//   - heartbeat: an empty event in the silence.
//
// Who arrives late gets the activity and the text so far at once. Without an open turn the stream
// sends the message of the latest turn and ends. A conversation without a question yet keeps the
// stream open, with heartbeats, and the turn of its first question is followed as soon as it is
// asked, up to the usual lifetime of the stream: the panel may connect when the conversation opens.
// The routes of reading (GET /chat/{id}) keep working as before: the panel goes back to them when the
// stream fails.

// chatEvent writes one event of the stream.
func chatEvent(name string, data any) string {
	b, _ := json.Marshal(data)
	return "event: " + name + "\ndata: " + string(b) + "\n\n"
}

// chatStream answers GET /chat/stream/{id}.
func (s *Server) chatStream(w http.ResponseWriter, r *http.Request) {
	if !s.Engine.ChatReady() {
		chatProblem(w, engine.ErrChatUnavailable)
		return
	}
	c, err := s.chatOf(r)
	if err != nil {
		chatProblem(w, err)
		return
	}
	// Empty while the conversation has no question yet: look waits for one.
	turn := s.followedTurn(c.ID)
	watch, stop := s.Engine.WatchChat()
	defer stop()
	rc := http.NewResponseController(w)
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
	w.Header().Set("X-Accel-Buffering", "no")
	if !send("retry: 3000\n\n") {
		return
	}
	activity, text, epoch := "", "", -1
	// look sends what changed in the turn; false ends the stream (its end was sent, or the client left).
	look := func() bool {
		if turn == "" {
			if turn = s.followedTurn(c.ID); turn == "" {
				return true
			}
		}
		var t core.ChatMessage
		if s.Store.Get(core.ChatMessageKind, turn, &t) != nil {
			return false
		}
		if t.Status != core.TurnQueued && t.Status != core.TurnRunning {
			v, err := s.chatView(r, c, "", true)
			if err != nil {
				return false
			}
			for _, m := range v.Messages {
				if m.ID == turn {
					send(chatEvent("message", map[string]any{"turn": turn, "message": m}))
					return false
				}
			}
			return false
		}
		now, partial, liveEpoch := "", "", epoch
		if live, ok := s.Engine.TurnLive(turn); ok {
			now, partial, liveEpoch = live.Activity, live.Text, live.Epoch
		} else if t.Status == core.TurnRunning {
			now = s.Engine.ChatActivity(t.RunID)
			if now == "" {
				now = "Começando a ler o contexto"
			}
		} else {
			now = "Na fila"
			if t.ToAgent != "" || !s.Engine.ChatFreeNow() {
				now = "Na fila: o Praxis responde assim que uma conta ficar livre"
			}
		}
		if now != activity {
			activity = now
			if !send(chatEvent("activity", map[string]string{"turn": turn, "text": now})) {
				return false
			}
		}
		switch {
		case partial == text && (liveEpoch == epoch || text == ""):
			epoch = liveEpoch
		default:
			ev := map[string]any{"turn": turn}
			if liveEpoch == epoch && strings.HasPrefix(partial, text) {
				ev["text"] = partial[len(text):]
			} else {
				ev["text"], ev["reset"] = partial, true
			}
			text, epoch = partial, liveEpoch
			if !send(chatEvent("delta", ev)) {
				return false
			}
		}
		return true
	}
	if !look() {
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
		case <-watch:
		case <-tick.C:
		}
		if !look() {
			return
		}
		if time.Since(last) >= streamBeat && !send(chatEvent("heartbeat", map[string]string{})) {
			return
		}
	}
}

// followedTurn is the turn the stream of the conversation follows: the open one, else the latest.
func (s *Server) followedTurn(chatID string) string {
	msgs, err := s.Store.ChatMessages(chatID)
	if err != nil {
		return ""
	}
	latest := ""
	for _, m := range msgs {
		if m.Role != core.ChatAssistant {
			continue
		}
		if m.Status == core.TurnQueued || m.Status == core.TurnRunning {
			return m.ID
		}
		latest = m.ID
	}
	return latest
}

package api

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/llm/llmtest"
	"github.com/marcos14/praxis/internal/store"
)

// chatModelFixture is chatFixture with the fake model configured and no account with the role chat:
// the model answers the conversation.
func chatModelFixture(t *testing.T) (*httptest.Server, *store.Store, *Server, *llmtest.Server) {
	t.Helper()
	ts, s, a := chatFixture(t)
	srv := llmtest.New(t)
	a.Engine.LLM = srv.Client()
	return ts, s, a, srv
}

// openChatStream opens the stream of the conversation id as role; the lines that are not empty
// arrive on the channel, closed at the end of the stream.
func openChatStream(t *testing.T, ts *httptest.Server, id, role string) (*http.Response, <-chan string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	r, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/api/v1/chat/stream/"+id, nil)
	r.Header.Set("Authorization", "Bearer "+role+"-test-token")
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	lines := make(chan string, 256)
	go func() {
		defer close(lines)
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if sc.Text() != "" {
				lines <- sc.Text()
			}
		}
	}()
	return resp, lines
}

type chatStreamEvent struct {
	name string
	data map[string]any
}

// nextChatEvent is the next event of the stream (the line retry and the heartbeats left out); ok is
// false when the stream ended or nothing came in wait.
func nextChatEvent(t *testing.T, lines <-chan string, wait time.Duration) (chatStreamEvent, bool) {
	t.Helper()
	ev := chatStreamEvent{}
	for {
		line, ok := next(lines, wait)
		if !ok {
			return ev, false
		}
		switch {
		case strings.HasPrefix(line, "event: "):
			ev.name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev.data); err != nil {
				t.Fatal(line, err)
			}
			if ev.name != "heartbeat" {
				return ev, true
			}
			ev = chatStreamEvent{}
		}
	}
}

// The stream of a conversation follows its open turn, only for its owner: the activity in words, the
// text as the model writes it, and the end, as GET /chat/{id} shows it; then it ends. Who arrives late
// gets what the turn does now at once. Reading by GET keeps working.
func TestChatStreamFollowsTheTurn(t *testing.T) {
	shortStream(t)
	ts, _, a, srv := chatModelFixture(t)
	code, body := req(t, ts, "POST", "/chat", "conversa", `{}`, nil)
	if code != 200 && code != 201 {
		t.Fatal(code, body)
	}
	var c struct{ ID string }
	json.Unmarshal([]byte(body), &c)
	if code, body := req(t, ts, "POST", "/chat/"+c.ID+"/messages", "conversa", `{"text":"Quantas demandas estão paradas?"}`, nil); code != 200 && code != 201 {
		t.Fatal(code, body)
	}
	if code, _ := req(t, ts, "GET", "/chat/stream/"+c.ID, "", "", nil); code != 401 {
		t.Fatal("stream without access", code)
	}
	if code, _ := req(t, ts, "GET", "/chat/stream/"+c.ID, "admin", "", nil); code != 404 {
		t.Fatal("stream of another person", code)
	}
	srv.Add(llmtest.Text("PRONTO").Wait(400*time.Millisecond), llmtest.Text("Nenhuma demanda está parada agora.").Pieces(5, false).Wait(600*time.Millisecond))
	resp, lines := openChatStream(t, ts, c.ID, "conversa")
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") || resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatal(resp.StatusCode, resp.Header)
	}
	if line, ok := next(lines, 5*time.Second); !ok || line != "retry: 3000" {
		t.Fatal(line)
	}
	if ev, ok := nextChatEvent(t, lines, 5*time.Second); !ok || ev.name != "activity" || ev.data["text"] != "Na fila" {
		t.Fatal(ev)
	}
	go a.Engine.Tick(context.Background())
	seen := []string{}
	text := ""
	var end chatStreamEvent
	late := false
	for {
		ev, ok := nextChatEvent(t, lines, 10*time.Second)
		if !ok {
			t.Fatalf("the stream ended without the message: %v", seen)
		}
		switch ev.name {
		case "activity":
			seen = append(seen, ev.data["text"].(string))
			if ev.data["text"] == "Escrevendo a resposta" && !late {
				late = true
				_, other := openChatStream(t, ts, c.ID, "conversa")
				next(other, 5*time.Second)
				if got, ok := nextChatEvent(t, other, 5*time.Second); !ok || got.name != "activity" || got.data["text"] != "Escrevendo a resposta" {
					t.Fatal("late join:", got)
				}
			}
		case "delta":
			if ev.data["reset"] == true {
				text = ev.data["text"].(string)
			} else {
				text += ev.data["text"].(string)
			}
		case "message":
			end = ev
		}
		if end.name != "" {
			break
		}
	}
	if strings.Join(seen, " | ") != "Lendo a pergunta | Escrevendo a resposta" {
		t.Fatal(seen)
	}
	if text != "" && !strings.HasPrefix("Nenhuma demanda está parada agora.", text) {
		t.Fatal(text)
	}
	m, _ := end.data["message"].(map[string]any)
	if m["answer"] != "Nenhuma demanda está parada agora." || m["answerer"] != "model" || m["by_model"] == nil {
		t.Fatal(end.data)
	}
	if _, ok := next(lines, 5*time.Second); ok {
		t.Fatal("the stream goes on after the message")
	}
	_, body = req(t, ts, "GET", "/chat/"+c.ID, "conversa", "", nil)
	if v := chatOf(t, body); v.Open || v.Messages[v.last(t, "assistant")].Answer != "Nenhuma demanda está parada agora." {
		t.Fatal(body)
	}
}

// Stopping the server ends the streams of the conversations.
func TestChatStreamEndsWithTheServer(t *testing.T) {
	shortStream(t)
	ts, _, a, _ := chatModelFixture(t)
	_, body := req(t, ts, "POST", "/chat", "conversa", `{}`, nil)
	var c struct{ ID string }
	json.Unmarshal([]byte(body), &c)
	req(t, ts, "POST", "/chat/"+c.ID+"/messages", "conversa", `{"text":"Oi?"}`, nil)
	_, lines := openChatStream(t, ts, c.ID, "conversa")
	if line, ok := next(lines, 5*time.Second); !ok || line != "retry: 3000" {
		t.Fatal(line)
	}
	a.Close()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-lines:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("the stream did not end with the server")
		}
	}
}

// Who answers the conversation is set on the screen Coordenador: model (the default with a model) or
// agents; PUT /settings does not change it.
func TestChatAnswererSetting(t *testing.T) {
	ts, s, _, _ := chatModelFixture(t)
	if _, body := req(t, ts, "GET", "/coordinator", "admin", "", nil); !strings.Contains(body, `"chat_answerer":"model"`) || !strings.Contains(body, `"chat_ready":true`) || !strings.Contains(body, `"chat_by_model":true`) {
		t.Fatal(body)
	}
	if code, body := req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"off","chat":{"answerer":"talvez"}}`, nil); code != 400 {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"off","chat":{"answerer":"agents"}}`, nil); code != 200 || !strings.Contains(body, `"chat_answerer":"agents"`) {
		t.Fatal(code, body)
	}
	_, body := req(t, ts, "GET", "/coordinator", "admin", "", nil)
	if !strings.Contains(body, `"chat_answerer":"agents"`) || !strings.Contains(body, `"chat_ready":false`) || !strings.Contains(body, "o modelo não responde a conversa") {
		t.Fatal(body)
	}
	var msg string
	s.DB.QueryRow("SELECT message FROM events WHERE kind='settings_saved' ORDER BY id DESC LIMIT 1").Scan(&msg)
	if !strings.Contains(msg, "quem responde a conversa: as contas com o papel Conversa") {
		t.Fatal(msg)
	}
	// The limits of the chat sent alone keep who answers.
	req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"off","chat":{"per_user":2}}`, nil)
	if _, body := req(t, ts, "GET", "/coordinator", "admin", "", nil); !strings.Contains(body, `"chat_answerer":"agents"`) {
		t.Fatal(body)
	}
}

// A stream opened before the first question stays open with heartbeats and follows the turn of the
// question as soon as it is asked, with the same events; with no question it ends at its lifetime.
func TestChatStreamBeforeTheFirstQuestion(t *testing.T) {
	poll, beat, life := streamPoll, streamBeat, streamLife
	t.Cleanup(func() { streamPoll, streamBeat, streamLife = poll, beat, life })
	ts, _, a, srv := chatModelFixture(t)
	open := func() string {
		_, body := req(t, ts, "POST", "/chat", "conversa", `{}`, nil)
		var c struct{ ID string }
		json.Unmarshal([]byte(body), &c)
		return c.ID
	}

	// No question: heartbeats, then the end at the lifetime.
	streamPoll, streamBeat, streamLife = 10*time.Millisecond, 50*time.Millisecond, 400*time.Millisecond
	resp, lines := openChatStream(t, ts, open(), "conversa")
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatal(resp.StatusCode, resp.Header)
	}
	beats := 0
	for line := range lines {
		switch {
		case line == "event: heartbeat":
			beats++
		case strings.HasPrefix(line, "event: "), strings.Contains(line, "erro"):
			t.Fatal("an event before any question:", line)
		}
	}
	if beats == 0 {
		t.Fatal("no heartbeat while waiting for the question")
	}

	// The question arrives while the stream waits: its turn is followed to the end.
	streamPoll, streamBeat, streamLife = 10*time.Millisecond, 50*time.Millisecond, time.Hour
	id := open()
	_, lines = openChatStream(t, ts, id, "conversa")
	if line, ok := next(lines, 5*time.Second); !ok || line != "retry: 3000" {
		t.Fatal(line)
	}
	if line, ok := next(lines, 5*time.Second); !ok || line != "event: heartbeat" {
		t.Fatal("waiting:", line)
	}
	if line, ok := next(lines, 5*time.Second); !ok || line != "data: {}" {
		t.Fatal("waiting:", line)
	}
	srv.Add(llmtest.Text("PRONTO"), llmtest.Text("Nenhuma demanda está parada agora.").Pieces(3, false))
	if code, body := req(t, ts, "POST", "/chat/"+id+"/messages", "conversa", `{"text":"Quantas demandas estão paradas?"}`, nil); code != 200 && code != 201 {
		t.Fatal(code, body)
	}
	if ev, ok := nextChatEvent(t, lines, 5*time.Second); !ok || ev.name != "activity" || ev.data["text"] != "Na fila" {
		t.Fatal(ev)
	}
	go a.Engine.Tick(context.Background())
	for {
		ev, ok := nextChatEvent(t, lines, 10*time.Second)
		if !ok {
			t.Fatal("the stream ended without the message")
		}
		if ev.name == "message" {
			if m, _ := ev.data["message"].(map[string]any); m["answer"] != "Nenhuma demanda está parada agora." {
				t.Fatal(ev.data)
			}
			break
		}
	}
	if _, ok := next(lines, 5*time.Second); ok {
		t.Fatal("the stream goes on after the message")
	}
}

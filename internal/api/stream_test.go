package api

import (
	"bufio"
	"context"
	"github.com/marcos14/praxis/internal/core"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// openStream connects to the stream of a demand and delivers each line it sends.
func openStream(t *testing.T, ts *httptest.Server, id, role string) (*http.Response, <-chan string, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	r, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/api/v1/demands/"+id+"/stream", nil)
	if role != "" {
		r.Header.Set("Authorization", "Bearer "+role+"-test-token")
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	lines := make(chan string, 64)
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
	return resp, lines, cancel
}

// next waits for a line of the stream; ok is false when the stream ended or stayed silent.
func next(lines <-chan string, wait time.Duration) (string, bool) {
	select {
	case line, ok := <-lines:
		return line, ok
	case <-time.After(wait):
		return "", false
	}
}

func shortStream(t *testing.T) {
	t.Helper()
	poll, beat, life := streamPoll, streamBeat, streamLife
	streamPoll, streamBeat, streamLife = 10*time.Millisecond, time.Hour, time.Hour
	t.Cleanup(func() { streamPoll, streamBeat, streamLife = poll, beat, life })
}

// The page of a demand is told when the demand changed, and only then: a write that does not
// change what the page shows (another demand) sends nothing.
func TestDemandStreamTellsOnlyWhenTheDemandChanged(t *testing.T) {
	shortStream(t)
	ts, s := apiFixture(t)
	d := core.Demand{ID: "d1", Title: "Erro ao salvar", Status: "queued", Stage: core.Analysis, CreatedAt: core.Now()}
	s.Put("demand", d.ID, d)
	s.Put("demand", "d2", core.Demand{ID: "d2", Title: "Outra", Status: "queued", Stage: core.Analysis, CreatedAt: core.Now()})
	if code, _ := req(t, ts, "GET", "/demands/d1/stream", "", "", nil); code != 401 {
		t.Fatal("stream without access", code)
	}
	if code, _ := req(t, ts, "GET", "/demands/nao-existe/stream", "viewer", "", nil); code != 404 {
		t.Fatal(code)
	}
	resp, lines, _ := openStream(t, ts, d.ID, "viewer")
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatal(resp.StatusCode, resp.Header)
	}
	if line, ok := next(lines, 5*time.Second); !ok || line != "retry: 3000" {
		t.Fatal("stream did not start", line, ok)
	}
	// Nothing changed, then another demand changed: silence.
	s.Event("d2", "control", "Pausada por Ana.")
	s.Put("agent", "a1", core.Agent{ID: "a1", Name: "Conta 1"})
	if line, ok := next(lines, 300*time.Millisecond); ok {
		t.Fatal("event without a change of the demand:", line)
	}
	changed := func(what string) string {
		t.Helper()
		event, ok := next(lines, 5*time.Second)
		data, ok2 := next(lines, 5*time.Second)
		if !ok || !ok2 || event != "event: change" || !strings.HasPrefix(data, "data: ") || len(data) < 20 {
			t.Fatal(what, "not announced:", event, data)
		}
		if line, ok := next(lines, 150*time.Millisecond); ok {
			t.Fatal(what, "announced twice:", line)
		}
		return data
	}
	s.Event(d.ID, "control", "Pausada por Ana.")
	first := changed("event of the demand")
	d.Status, d.UpdatedAt = "paused", core.Now()
	s.Put("demand", d.ID, d)
	second := changed("demand")
	s.Put("run", "r1", core.Run{ID: "r1", DemandID: d.ID, Stage: core.Analysis, Status: "running", StartedAt: core.Now()})
	third := changed("run of the demand")
	if first == second || second == third {
		t.Fatal("version did not change", first, second, third)
	}
	// Saving the same content again is not a change of the page.
	s.Put("demand", d.ID, d)
	if line, ok := next(lines, 300*time.Millisecond); ok {
		t.Fatal("event for an identical demand:", line)
	}
}

// The stream outlives the server's read and write timeouts, sends a comment while nothing
// changes and ends by itself, so that the browser connects (and authenticates) again.
func TestDemandStreamOutlivesTheTimeoutsAndEndsByItself(t *testing.T) {
	poll, beat, life := streamPoll, streamBeat, streamLife
	streamPoll, streamBeat, streamLife = 10*time.Millisecond, 100*time.Millisecond, 900*time.Millisecond
	t.Cleanup(func() { streamPoll, streamBeat, streamLife = poll, beat, life })
	_, s := apiFixture(t)
	a := &Server{Store: s, Web: http.NotFoundHandler()}
	ts := httptest.NewUnstartedServer(a.Handler())
	ts.Config.ReadTimeout, ts.Config.WriteTimeout = 200*time.Millisecond, 200*time.Millisecond
	ts.Start()
	t.Cleanup(ts.Close)
	d := core.Demand{ID: "d1", Title: "Erro ao salvar", Status: "queued", Stage: core.Analysis, CreatedAt: core.Now()}
	s.Put("demand", d.ID, d)
	started := time.Now()
	_, lines, _ := openStream(t, ts, d.ID, "viewer")
	if line, ok := next(lines, 5*time.Second); !ok || line != "retry: 3000" {
		t.Fatal("stream did not start", line, ok)
	}
	time.Sleep(450 * time.Millisecond) // past both timeouts of the server
	d.Status = "paused"
	s.Put("demand", d.ID, d)
	beats, change := 0, false
	for {
		line, ok := next(lines, 5*time.Second)
		if !ok {
			break
		}
		switch {
		case line == ": ok":
			beats++
		case line == "event: change":
			change = true
		}
	}
	if !change || beats < 2 {
		t.Fatal("after the server's timeouts: change", change, "comments", beats)
	}
	if lived := time.Since(started); lived < 800*time.Millisecond || lived > 4*time.Second {
		t.Fatal("stream lived", lived)
	}
	// Stopping the server ends the open streams at once.
	streamLife = time.Hour
	_, lines, _ = openStream(t, ts, d.ID, "viewer")
	if line, ok := next(lines, 5*time.Second); !ok || line != "retry: 3000" {
		t.Fatal("stream did not start", line, ok)
	}
	closed := time.Now()
	a.Close()
	for {
		if _, ok := next(lines, 5*time.Second); !ok {
			break
		}
	}
	if time.Since(closed) > 3*time.Second {
		t.Fatal("stream still open after Close")
	}
}

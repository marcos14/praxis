package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/engine"
)

// "praxis drain" asks the drain with the key of PRAXIS_TOKEN, in a header, and waits until the
// controller says nothing runs; it needs the key, and "-cancelar" cancels the drain.
func TestDrainCommandAsksAndWaits(t *testing.T) {
	poll := drainPoll
	t.Cleanup(func() { drainPoll = poll })
	drainPoll = 10 * time.Millisecond
	var mu sync.Mutex
	asked, looks, cancelled := "", 0, false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer chave-de-teste-nao-real" {
			w.WriteHeader(401)
			io.WriteString(w, `{"error":"não autenticado"}`)
			return
		}
		status := engine.DrainStatus{Active: true, Deadline: time.Now().Add(time.Hour).UTC().Format(time.RFC3339), Running: 2, Stages: 1, Coordinations: 1}
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/system/drain":
			b, _ := io.ReadAll(r.Body)
			asked = string(b)
			json.NewEncoder(w).Encode(status)
		case "GET /api/v1/system":
			looks++
			if looks >= 2 {
				status.Running, status.Stages, status.Coordinations, status.Done = 0, 0, 0, true
			}
			json.NewEncoder(w).Encode(map[string]any{"drain": status})
		case "DELETE /api/v1/system/drain":
			cancelled = true
			json.NewEncoder(w).Encode(engine.DrainStatus{})
		default:
			w.WriteHeader(404)
		}
	}))
	defer ts.Close()

	t.Setenv("PRAXIS_TOKEN", "")
	if err := drainCommand([]string{"-url", ts.URL}, io.Discard); err == nil || !strings.Contains(err.Error(), "PRAXIS_TOKEN") {
		t.Fatal("drain without a key", err)
	}
	t.Setenv("PRAXIS_TOKEN", "chave-errada")
	if err := drainCommand([]string{"-url", ts.URL}, io.Discard); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatal("refused key", err)
	}
	t.Setenv("PRAXIS_TOKEN", "chave-de-teste-nao-real")
	if err := drainCommand([]string{"-url", ts.URL, "-espera", "30s"}, io.Discard); err == nil {
		t.Fatal("a wait under a minute")
	}
	var out strings.Builder
	if err := drainCommand([]string{"-url", ts.URL, "-espera", "90m", "-sair"}, &out); err != nil {
		t.Fatal(err, out.String())
	}
	if asked != `{"exit":true,"minutes":90}` {
		t.Fatal(asked)
	}
	if text := out.String(); !strings.Contains(text, "2 execuções em curso (1 etapa, 1 coordenação)") || !strings.Contains(text, "Dreno concluído") || strings.Contains(text, "chave-de-teste") {
		t.Fatal(text)
	}
	if err := drainCommand([]string{"-url", ts.URL, "-cancelar"}, io.Discard); err != nil || !cancelled {
		t.Fatal(err, cancelled)
	}
}

func TestDrainCommandCallsTheLocalAddress(t *testing.T) {
	for addr, want := range map[string]string{"0.0.0.0:8095": "http://127.0.0.1:8095", ":9000": "http://127.0.0.1:9000", "127.0.0.1:18100": "http://127.0.0.1:18100", "[::]:8095": "http://127.0.0.1:8095"} {
		if got := localURL(addr); got != want {
			t.Error(addr, got, want)
		}
	}
}

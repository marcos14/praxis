package api

import (
	"github.com/junsoft/orquestrador-harness/internal/core"
	"github.com/junsoft/orquestrador-harness/internal/engine"
	"github.com/junsoft/orquestrador-harness/internal/runner"
	"github.com/junsoft/orquestrador-harness/internal/security"
	"github.com/junsoft/orquestrador-harness/internal/store"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Evidence a gate left in ORCH_EVIDENCE is listed and downloaded with the run's artifacts.
func TestGateEvidenceIsAnArtifactOfTheRun(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	v, err := security.NewVault(s, dir, "")
	if err != nil {
		t.Fatal(err)
	}
	s.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", "viewer", "viewer", security.Hash("viewer-test-token"), "viewer", core.Now())
	ts := httptest.NewServer((&Server{Store: s, Vault: v, Engine: engine.New(s, v, nil, nil, nil, dir), Web: http.NotFoundHandler()}).Handler())
	defer ts.Close()
	s.Put("run", "r1", core.Run{ID: "r1", DemandID: "d1", Stage: core.Testing, Status: "changes_requested"})

	gates := filepath.Join(dir, "runs", "r1", "gates")
	os.MkdirAll(filepath.Join(gates, core.EvidenceDir, "prints"), 0700)
	os.WriteFile(filepath.Join(gates, core.EvidenceDir, "resumo.json"), []byte(`{"situacao":"reprovado"}`), 0600)
	os.WriteFile(filepath.Join(gates, core.EvidenceDir, "prints", "001_FALHA.png"), []byte("png"), 0600)
	if _, _, err := runner.CollectEvidence(gates, filepath.Join(dir, "runs", "r1", "output"), 1, "navegacao"); err != nil {
		t.Fatal(err)
	}
	code, body := req(t, ts, "GET", "/runs/r1/artifacts", "viewer", "", nil)
	if code != 200 || !strings.Contains(body, `"gates/01-navegacao/prints/001_FALHA.png"`) || !strings.Contains(body, "gates/01-navegacao/resumo.json") {
		t.Fatal(code, body)
	}
	code, body = req(t, ts, "GET", "/runs/r1/artifacts/gates%2F01-navegacao%2Fresumo.json", "viewer", "", nil)
	if code != 200 || !strings.Contains(body, "reprovado") {
		t.Fatal(code, body)
	}
	// A screenshot is flagged in the list and shown in place only when asked; anything else,
	// and an SVG (which can carry script), is always a download.
	os.WriteFile(filepath.Join(dir, "runs", "r1", "output", "gates", "01-navegacao", "tela.svg"), []byte("<svg/>"), 0600)
	_, body = req(t, ts, "GET", "/runs/r1/artifacts", "viewer", "", nil)
	if !strings.Contains(body, `001_FALHA.png","image":true`) || strings.Contains(body, `tela.svg","image"`) || strings.Contains(body, `resumo.json","image"`) {
		t.Fatal(body)
	}
	header := func(path string) (string, string) {
		r, _ := http.NewRequest("GET", ts.URL+"/api/v1/runs/r1/artifacts/"+path, nil)
		r.Header.Set("Authorization", "Bearer viewer-test-token")
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.Header.Get("Content-Type"), res.Header.Get("Content-Disposition")
	}
	shot := "gates%2F01-navegacao%2Fprints%2F001_FALHA.png"
	if kind, disposition := header(shot + "?inline=1"); kind != "image/png" || !strings.HasPrefix(disposition, "inline") {
		t.Fatal(kind, disposition)
	}
	for _, path := range []string{shot, "gates%2F01-navegacao%2Ftela.svg?inline=1", "gates%2F01-navegacao%2Fresumo.json?inline=1"} {
		if kind, disposition := header(path); kind != "application/octet-stream" || !strings.HasPrefix(disposition, "attachment") {
			t.Fatal(path, kind, disposition)
		}
	}
}

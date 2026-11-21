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
}

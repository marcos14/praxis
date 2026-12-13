package api

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

func TestProofCasesKeepStructuredAndLegacyViews(t *testing.T) {
	results := &core.CaseResults{Version: core.CaseContract, State: "incomplete", Cases: []core.CaseResult{{CaseID: "case-id", Name: "Consulta", Status: "failed", Signature: "signature", DurationComplete: false}}}
	d := core.Demand{Preexisting: &core.PreexistingBlock{Items: []core.PreexistingItem{{Proof: &core.Proof{Status: core.ProofInconclusive, Runs: []core.ProofRun{
		{Attempt: 1, Check: "Navegação", Detail: "interrompida", RunID: "proof-id", CaseResults: results, Evidence: []string{"gates/01-check/casos.json"}},
		{Attempt: 2, Check: "Navegação", Detail: "registro antigo"},
	}}}}}}
	views := proofsOf(d)
	if len(views) != 1 || len(views[0].Runs) != 2 || len(views[0].Results) != 2 || !strings.Contains(views[0].Runs[1], "registro antigo") {
		t.Fatalf("legacy proof lost: %+v", views)
	}
	b, err := json.Marshal(views)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"case_id":"case-id"`, `"signature":"signature"`, `"duration_complete":false`, `"run_id":"proof-id"`, `"state":"incomplete"`} {
		if !strings.Contains(string(b), want) {
			t.Fatal("missing structured result", want, string(b))
		}
	}
}

func TestProofCasesQualifyHistoricalProofWithoutCurrentAuthority(t *testing.T) {
	d := core.Demand{Preexisting: &core.PreexistingBlock{Items: []core.PreexistingItem{{Proof: &core.Proof{Status: core.ProofProven, Runs: []core.ProofRun{{Attempt: 1, Result: core.ProofSame}, {Attempt: 2, Result: core.ProofSame}}}}}}}
	v := proofsOf(d)[0]
	if !v.NeedsValidation || v.Status != core.ProofProven || !strings.Contains(v.Text, "Prova legada") || !strings.Contains(v.Text, "nova validação para decisão automática") {
		t.Fatalf("historical proof presented as current authority: %+v", v)
	}
	for i := range d.Preexisting.Items[0].Proof.Runs {
		d.Preexisting.Items[0].Proof.Runs[i].CaseResults = &core.CaseResults{Version: core.CaseContract, State: "complete", Comparable: true}
	}
	v = proofsOf(d)[0]
	if !v.NeedsValidation || !strings.Contains(v.Text, "validação de escopo e ambiente") {
		t.Fatalf("case metadata granted automatic authority: %+v", v)
	}
}

func TestProofCaseArtifactsAndCitationsFollowDemandAccess(t *testing.T) {
	ts, s, srv := chatFixture(t)
	d := core.Demand{ID: core.ID(), Title: "Demanda sintética"}
	p := core.ProofDoc{ID: core.ID(), DemandID: d.ID, Status: core.ProofDone}
	run := core.Run{ID: p.ID, DemandID: p.ID, Stage: core.ProofStage, Status: "inconclusive", FinishedAt: core.Now()}
	for _, record := range []struct {
		kind, id string
		value    any
	}{{"demand", d.ID, d}, {core.ProofKind, p.ID, p}, {"run", run.ID, run}} {
		if err := s.Put(record.kind, record.id, record.value); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(srv.Engine.Root, "runs", run.ID, "output")
	file := filepath.Join(root, "gates", "01-check", "casos.json")
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`{"state":"incomplete"}`), 0600); err != nil {
		t.Fatal(err)
	}
	base := "/runs/" + run.ID
	for _, endpoint := range []string{base + "/artifacts", base + "/artifacts/gates%2F01-check%2Fcasos.json", base + "/activity"} {
		if code, body := req(t, ts, "GET", endpoint, "", "", nil); code != 401 {
			t.Fatal("unauthenticated proof", code, body)
		}
		if code, body := req(t, ts, "GET", endpoint, "viewer", "", nil); code != 200 {
			t.Fatal("proof unavailable to reader", code, body)
		}
	}
	_, activity := req(t, ts, "GET", base+"/activity", "viewer", "", nil)
	if !strings.Contains(activity, `"demand_id":"`+d.ID+`"`) {
		t.Fatal("proof activity lost demand", activity)
	}
	for _, name := range []string{"missing.png", "%2E%2E%2Foutside.txt"} {
		if code, body := req(t, ts, "GET", base+"/artifacts/"+name, "viewer", "", nil); code != 404 {
			t.Fatal("invalid artifact", code, body)
		}
	}
	cites := []core.ChatCite{{Kind: "run", Ref: run.ID, Label: "prova"}}
	if resolved := srv.chatCites(cites, "owner"); resolved[0].Href != "#/demands/"+d.ID+"/pedido" || resolved[0].Run != "" {
		t.Fatalf("proof citation does not open proof block: %+v", resolved)
	}
	outside := filepath.Join(srv.Engine.Root, "outside.txt")
	if err := os.WriteFile(outside, []byte("outside evidence"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link.txt")); err == nil {
		if code, body := req(t, ts, "GET", base+"/artifacts/link.txt", "viewer", "", nil); code != 404 {
			t.Fatal("followed artifact link", code, body)
		}
	}
	srv.Engine.CanRead = func(_ string, demand core.Demand) bool { return demand.ID != d.ID }
	if resolved := srv.chatCites(cites, "owner"); resolved[0].Href != "" {
		t.Fatal("proof citation bypassed access", resolved)
	}
	for _, endpoint := range []string{base + "/artifacts", base + "/artifacts/gates%2F01-check%2Fcasos.json", base + "/activity"} {
		if code, body := req(t, ts, "GET", endpoint, "viewer", "", nil); code != 404 {
			t.Fatal("proof bypassed access", code, body)
		}
	}
	srv.Engine.CanRead = nil
	run.DemandID = "missing-proof"
	if err := s.Put("run", run.ID, run); err != nil {
		t.Fatal(err)
	}
	if code, body := req(t, ts, "GET", base+"/artifacts", "viewer", "", nil); code != 404 {
		t.Fatal("orphan proof exposed", code, body)
	}
}

func TestCaseManifestStaysReachableInBoundedArtifactListing(t *testing.T) {
	ts, s, root := liveFixture(t)
	id := core.ID()
	manifest := "gates/02-check/" + runner.CaseNormalized
	run := core.Run{ID: id, Stage: core.Testing, Checks: []core.CheckResult{{CaseResults: &core.CaseResults{ReportState: "valid", Evidence: []string{manifest, "missing/" + runner.CaseNormalized}}}}}
	if err := s.Put("run", id, run); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(root, "runs", id, "output")
	if err := os.MkdirAll(filepath.Join(output, "gates", "02-check"), 0700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 500; i++ {
		if err := os.WriteFile(filepath.Join(output, fmt.Sprintf("a-%03d.txt", i)), []byte("evidence"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(output, filepath.FromSlash(manifest)), []byte(`{"state":"complete"}`), 0600); err != nil {
		t.Fatal(err)
	}
	code, body := req(t, ts, "GET", "/runs/"+id+"/artifacts", "viewer", "", nil)
	var artifacts []struct {
		Name string `json:"name"`
	}
	if code != 200 || json.Unmarshal([]byte(body), &artifacts) != nil || len(artifacts) != 500 || artifacts[0].Name != manifest || strings.Contains(body, "missing/") {
		t.Fatalf("manifest missing or listing unbounded: %d %s", code, body)
	}
}

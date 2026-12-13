package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

func TestProductHealthPublicObservationsAndEvidenceOwnership(t *testing.T) {
	ts, s, srv := chatFixture(t)
	p := core.Product{ID: core.ID(), Name: "Produto observado", Enabled: true, RepoURL: "private-repository", CredentialID: "private-credential", NotifyWebhookID: "private-webhook", TestEnv: []string{"PRIVATE_ENV"}, Instructions: "private-instructions", Health: &core.HealthPolicy{Enabled: true, EnvironmentVersion: "fixture-v1", ContextFiles: []string{"private-context"}, MaxRunsPerDay: 2, MaxSecondsPerDay: 600, MaxRunSeconds: 300}}
	d := core.Demand{ID: core.ID(), ProductID: p.ID}
	job := core.HealthJob{ID: core.ID(), ProductID: p.ID, Product: p, DemandID: d.ID, CommitSHA: "observed-commit", Role: "target", EventKey: "private-event-key", Status: "incomplete", ChargeSeconds: 300, ActualMS: 1200, CreatedAt: core.Now()}
	job.RunID = job.ID
	complete := false
	cases := &core.CaseResults{Version: core.CaseContract, State: "incomplete", Total: 100, Counts: core.CaseCounts{Failed: 100}}
	for i := 0; i < 100; i++ {
		cases.Cases = append(cases.Cases, core.CaseResult{Name: "Caso", Status: "failed"})
	}
	run := core.Run{ID: job.RunID, DemandID: job.ID, Stage: core.HealthStage, Status: "incomplete", Checks: []core.CheckResult{{Name: "Navegação", Command: "private-command", Output: "private-output", DurationMS: 1200, DurationComplete: &complete, TimedOut: true, CaseResults: cases}}}
	for _, record := range []struct {
		kind, id string
		value    any
	}{{"product", p.ID, p}, {"demand", d.ID, d}, {core.HealthKind, job.ID, job}, {"run", run.ID, run}} {
		if err := s.Put(record.kind, record.id, record.value); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(srv.Engine.Root, "runs", run.ID, "output", "gates", "01-nav", "casos-normalizados.json")
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`{"state":"incomplete"}`), 0600); err != nil {
		t.Fatal(err)
	}
	path := "/products/" + p.ID + "/health"
	if code, body := req(t, ts, "GET", path, "", "", nil); code != 401 {
		t.Fatal(code, body)
	}
	code, body := req(t, ts, "GET", path, "viewer", "", nil)
	if code != 200 {
		t.Fatal(code, body)
	}
	for _, secret := range []string{"private-", "PRIVATE_ENV", "credential_id", "notify_webhook_id", "repo_url", "event_key", "context_files"} {
		if strings.Contains(body, secret) {
			t.Fatal("administrative data leaked", secret, body)
		}
	}
	var view struct {
		Jobs  []healthJobView `json:"jobs"`
		Usage map[string]int  `json:"usage"`
	}
	if err := json.Unmarshal([]byte(body), &view); err != nil {
		t.Fatal(err)
	}
	if len(view.Jobs) != 1 || view.Jobs[0].RunID != run.ID || view.Jobs[0].DemandID != d.ID || !view.Jobs[0].Checks[0].CaseResults.Truncated || view.Jobs[0].Checks[0].CaseResults.Total != 100 || view.Jobs[0].Checks[0].DurationComplete == nil || *view.Jobs[0].Checks[0].DurationComplete {
		t.Fatal("observation lost", body)
	}
	base := "/runs/" + run.ID
	for _, endpoint := range []string{base + "/activity", base + "/artifacts", base + "/artifacts/gates%2F01-nav%2Fcasos-normalizados.json"} {
		if code, body := req(t, ts, "GET", endpoint, "viewer", "", nil); code != 200 {
			t.Fatal(endpoint, code, body)
		}
	}
	_, activity := req(t, ts, "GET", base+"/activity", "viewer", "", nil)
	if !strings.Contains(activity, `"demand_id":"`+d.ID+`"`) || !strings.Contains(activity, `"context_kind":"health"`) {
		t.Fatal("owner shown as demand", activity)
	}
	srv.Engine.CanRead = func(_ string, demand core.Demand) bool { return demand.ID != d.ID }
	if code, body := req(t, ts, "GET", base+"/artifacts", "viewer", "", nil); code != 404 {
		t.Fatal("demand ACL bypass", code, body)
	}
	if _, body := req(t, ts, "GET", path, "viewer", "", nil); strings.Contains(body, job.ID) {
		t.Fatal("unreadable health listed", body)
	}
	srv.Engine.CanRead = nil
	job.DemandID = ""
	s.Put(core.HealthKind, job.ID, job)
	if code, body := req(t, ts, "GET", base+"/activity", "viewer", "", nil); code != 200 || !strings.Contains(body, `"demand_id":""`) {
		t.Fatal("product-only observation", code, body)
	}
	run.DemandID = "missing-owner"
	s.Put("run", run.ID, run)
	if code, body := req(t, ts, "GET", base+"/artifacts", "viewer", "", nil); code != 404 {
		t.Fatal("orphan exposed", code, body)
	}
	if _, body := req(t, ts, "GET", path, "viewer", "", nil); strings.Contains(body, `"run_id"`) {
		t.Fatal("forged run linked", body)
	}
	job.CreatedAt = "2000-01-01T00:00:00Z"
	job.NotBefore = "2099-01-01T00:00:00Z"
	job.Reason = "Aguardando orçamento"
	s.Put(core.HealthKind, job.ID, job)
	for range 100 {
		recent := core.HealthJob{ID: core.ID(), ProductID: p.ID, Status: "queued", CreatedAt: core.Now()}
		s.Put(core.HealthKind, recent.ID, recent)
	}
	if _, body := req(t, ts, "GET", path, "viewer", "", nil); strings.Contains(body, job.ID) {
		t.Fatal("recent list unbounded")
	}
	if code, body := req(t, ts, "GET", path+"?job="+job.ID, "viewer", "", nil); code != 200 || !strings.Contains(body, job.ID) || !strings.Contains(body, `"not_before":"2099`) {
		t.Fatal("historical measurement lost", code, body)
	}
	foreign := core.HealthJob{ID: core.ID(), ProductID: "other-product"}
	s.Put(core.HealthKind, foreign.ID, foreign)
	if code, body := req(t, ts, "GET", path+"?job="+foreign.ID, "viewer", "", nil); code != 404 {
		t.Fatal("cross-product observation exposed", code, body)
	}
}

func TestProductHealthPolicyRequiresExplicitSaveAndPreservesOldClient(t *testing.T) {
	ts, s := apiFixture(t)
	code, body := req(t, ts, "POST", "/products", "admin", productJSON(), nil)
	var p core.Product
	if code != 200 || json.Unmarshal([]byte(body), &p) != nil || p.Health != nil {
		t.Fatal("default enabled", code, body)
	}
	path := "/products/" + p.ID
	p.Health = &core.HealthPolicy{Enabled: true}
	if code, body := req(t, ts, "PUT", path, "admin", core.JSON(p), nil); code != 400 {
		t.Fatal("missing ceilings accepted", code, body)
	}
	p.Health = &core.HealthPolicy{Enabled: true, EnvironmentVersion: "fixture-v1", MaxRunsPerDay: 2, MaxSecondsPerDay: 600, MaxRunSeconds: 300}
	if code, body := req(t, ts, "PUT", path, "viewer", core.JSON(p), nil); code != 403 {
		t.Fatal("reader changed policy", code, body)
	}
	if code, body := req(t, ts, "PUT", path, "admin", core.JSON(p), nil); code != 200 {
		t.Fatal(code, body)
	}
	p.Health = nil
	if code, body := req(t, ts, "PUT", path, "admin", core.JSON(p), nil); code != 200 {
		t.Fatal(code, body)
	}
	var saved core.Product
	s.Get("product", p.ID, &saved)
	if saved.Health == nil || !saved.Health.Enabled {
		t.Fatal("old client disabled policy")
	}
	p.Health = &core.HealthPolicy{Enabled: false}
	if code, body := req(t, ts, "PUT", path, "admin", core.JSON(p), nil); code != 200 {
		t.Fatal(code, body)
	}
	s.Get("product", p.ID, &saved)
	if saved.Health.Enabled {
		t.Fatal("explicit disable ignored")
	}
	p.Health.EnvironmentVersion = "private invalid version"
	if code, body := req(t, ts, "PUT", path, "admin", core.JSON(p), nil); code != 200 {
		t.Fatal(code, body)
	}
	if _, body := req(t, ts, "GET", path+"/health", "viewer", "", nil); strings.Contains(body, "private invalid version") {
		t.Fatal("unvalidated administrative version exposed", body)
	}
}

func TestMeasurementProposalAPIIsExplicitAndDoesNotApplyALimit(t *testing.T) {
	ts, s := apiFixture(t)
	p := core.Product{ID: core.ID(), Name: "Produto", Enabled: true, Checks: []core.Check{{Name: "unit", Kind: "unit", Command: "unit-test", TimeoutSeconds: 600}}}
	proposal := core.RegistryProposal{ID: core.ID(), ProductID: p.ID, Kind: core.ProposeCheckMeasurement, Check: "unit", Current: 600, Status: core.ProposalPending, Origin: core.ProposedByRule, CreatedAt: core.Now(), UpdatedAt: core.Now(), Recorded: []core.RecordedDuration{{Seconds: 600, TimedOut: true, DurationComplete: false}}}
	s.Put("product", p.ID, p)
	s.Put(core.RegistryProposalKind, proposal.ID, proposal)
	path := "/registry/proposals/" + proposal.ID + "/measure"
	if code, body := req(t, ts, "POST", path, "viewer", `{"seconds":900}`, nil); code != 403 {
		t.Fatal("reader authorized measurement", code, body)
	}
	if code, body := req(t, ts, "POST", path, "admin", `{"seconds":900}`, nil); code != 400 {
		t.Fatal("unconfigured budget accepted", code, body)
	}
	_, body := req(t, ts, "GET", "/registry/proposals", "admin", "", nil)
	if !strings.Contains(body, `"measurement":true`) || !strings.Contains(body, "não é preciso habilitar baselines automáticos") || !strings.Contains(body, "esgotou o limite") {
		t.Fatal("measurement requirement lost", body)
	}
	var saved core.RegistryProposal
	s.Get(core.RegistryProposalKind, proposal.ID, &saved)
	if saved.Status != core.ProposalPending || saved.Seconds != 0 {
		t.Fatal("failed authorization consumed proposal", saved)
	}
	p.Platform = "windows"
	p.Health = &core.HealthPolicy{Enabled: false, EnvironmentVersion: "fixture-v1", MaxRunsPerDay: 2, MaxSecondsPerDay: 1200, MaxRunSeconds: 1200}
	s.Put("product", p.ID, p)
	_, body = req(t, ts, "GET", "/registry/proposals", "admin", "", nil)
	if !strings.Contains(body, "Windows ainda não validada") || !strings.Contains(body, `"measurement_max_seconds":1200`) {
		t.Fatal("unavailable Windows action offered", body)
	}
	// Retrying an already recorded authorization returns only its public identity.
	job := core.HealthJob{ID: core.CaseDigest([]string{"measurement", proposal.ID})[:24], ProductID: p.ID, Product: core.Product{CredentialID: "private-credential"}, MeasurementProposalID: proposal.ID, Status: "queued"}
	s.Put(core.HealthKind, job.ID, job)
	proposal.Status, proposal.MeasurementJobID = core.ProposalApplied, job.ID
	s.Put(core.RegistryProposalKind, proposal.ID, proposal)
	for range 2 {
		if code, body := req(t, ts, "POST", path, "admin", `{"seconds":900}`, nil); code != 200 || !strings.Contains(body, job.ID) || strings.Contains(body, "private-credential") {
			t.Fatal("authorization retry", code, body)
		}
	}
	var current core.Product
	s.Get("product", p.ID, &current)
	if current.Checks[0].TimeoutSeconds != 600 || current.Health.Enabled {
		t.Fatal("measurement changed registration", current)
	}
	_, body = req(t, ts, "GET", "/registry/proposals", "admin", "", nil)
	if !strings.Contains(body, "Medição autorizada") {
		t.Fatal("authorization presented as applied product limit", body)
	}
}

func TestProductHealthMeasurementKeepsAuthorAndLimitAfterBuildPrefix(t *testing.T) {
	ts, s := apiFixture(t)
	p := core.Product{ID: core.ID(), Name: "Produto", Enabled: true, Checks: []core.Check{
		{Name: "build", Kind: "build", Command: "build-test", TimeoutSeconds: 60},
		{Name: "unit", Kind: "unit", Command: "unit-test", TimeoutSeconds: 600},
	}}
	proposal := core.RegistryProposal{ID: core.ID(), ProductID: p.ID, Kind: core.ProposeCheckMeasurement, Check: "unit", Current: 600, Seconds: 900, Status: core.ProposalApplied}
	frozen := p
	frozen.Checks = append([]core.Check{}, p.Checks...)
	frozen.Checks[1].TimeoutSeconds = proposal.Seconds
	job := core.HealthJob{ID: core.ID(), ProductID: p.ID, Product: frozen, MeasurementProposalID: proposal.ID, AuthorizedBy: "Ana", Status: "queued", CreatedAt: core.Now()}
	proposal.MeasurementJobID = job.ID
	for _, record := range []struct {
		kind, id string
		value    any
	}{{"product", p.ID, p}, {core.RegistryProposalKind, proposal.ID, proposal}, {core.HealthKind, job.ID, job}} {
		if err := s.Put(record.kind, record.id, record.value); err != nil {
			t.Fatal(err)
		}
	}
	path := "/products/" + p.ID + "/health?job=" + job.ID
	read := func() healthJobView {
		t.Helper()
		code, body := req(t, ts, "GET", path, "viewer", "", nil)
		var result struct {
			Jobs []healthJobView `json:"jobs"`
		}
		if code != 200 || json.Unmarshal([]byte(body), &result) != nil || len(result.Jobs) != 1 {
			t.Fatal(code, body)
		}
		return result.Jobs[0]
	}
	if got := read(); got.AuthorizedBy != "Ana" || got.MeasurementSeconds != 900 {
		t.Fatalf("prefix hid the authorized measurement: %+v", got)
	}
	proposal.MeasurementJobID = "another-job"
	if err := s.Put(core.RegistryProposalKind, proposal.ID, proposal); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.AuthorizedBy != "Ana" || got.MeasurementSeconds != 0 {
		t.Fatalf("unrelated proposal supplied the budget: %+v", got)
	}
}

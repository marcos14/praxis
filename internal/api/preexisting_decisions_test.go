package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
)

func TestExactDecisionAPIUsesCanonicalEvidenceAndFreshConfirmation(t *testing.T) {
	var e *engine.Engine
	ts, s := apiFixtureWith(t, func(x *engine.Engine) { e = x })
	p := core.Product{ID: core.ID(), Name: "Produto", Platform: "linux", CredentialID: "private-vault-reference", SetupCommand: "private-setup-command", Checks: []core.Check{{Name: "Navegação", Command: "official-test-command"}}}
	d := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Kind: "bug", Status: core.PreexistingPending, Stage: core.Testing, CandidateSHA: "candidate-sha", Preexisting: &core.PreexistingBlock{Items: []core.PreexistingItem{{Preexisting: core.Preexisting{Problem: "Falha anterior", Checks: []string{"Navegação"}}}}}}
	complete := true
	cases := &core.CaseResults{Version: core.CaseContract, State: "complete", ReportState: "valid", Comparable: true, Total: 1, Counts: core.CaseCounts{Failed: 1}, Adapter: "playwright", ToolVersion: "1", Configuration: "suite-config", Inventory: "suite-inventory", Evidence: []string{"cases.json", "../private.txt", "missing.txt"}, Cases: []core.CaseResult{{CaseID: "canonical-case", Name: "Cenário A", Status: "failed", Signature: "failure-signature", FailureType: "assertion", SourceDigest: "source-digest", DurationComplete: true}}}
	environment := &core.ObservationEnvironment{Version: core.ObservationContract, Identity: "observed-env", Comparable: true, Runtime: "docker", Image: "fixed-image", Configuration: "observed-configuration", EnvironmentVersion: "env-v1", CommitSHA: d.CandidateSHA}
	run := core.Run{ID: core.ID(), DemandID: d.ID, Stage: core.Testing, InputSHA: d.CandidateSHA, StartedAt: core.Now(), FinishedAt: core.Now(), Status: "failed", Checks: []core.CheckResult{{Name: "Navegação", Command: "official-test-command", DurationComplete: &complete, CaseResults: cases, Environment: environment}}}
	for _, doc := range []struct {
		kind, id string
		v        any
	}{{"product", p.ID, p}, {"demand", d.ID, d}, {"run", run.ID, run}} {
		if err := s.Put(doc.kind, doc.id, doc.v); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(e.Root, "runs", run.ID, "output")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "cases.json"), []byte(`{"complete":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	path := "/demands/" + d.ID + "/preexisting/decisions"
	if code, _ := req(t, ts, "GET", path, "", "", nil); code != 401 {
		t.Fatal("unauthenticated decision read", code)
	}
	code, body := req(t, ts, "GET", path, "viewer", "", nil)
	var page exactDecisionsView
	if err := json.Unmarshal([]byte(body), &page); err != nil || code != 200 || len(page.Options) != 1 || page.CanCreate || page.CanProduct {
		t.Fatal(code, err, body)
	}
	option := page.Options[0]
	if option.CaseID != "canonical-case" || option.Component.Signature != "failure-signature" || option.Component.SourceDigest != "source-digest" || option.Reusable || option.Evidence == nil || len(option.Evidence.Artifacts) != 1 {
		t.Fatalf("canonical projection: %+v", option)
	}
	for _, private := range []string{"private-vault-reference", "private-setup-command", "official-test-command", "../private.txt", "missing.txt"} {
		if strings.Contains(body, private) {
			t.Fatal("private data in DTO", private, body)
		}
	}
	if code, _ := req(t, ts, "GET", "/runs/"+run.ID+"/artifacts/cases.json", "", "", nil); code != 401 {
		t.Fatal("unauthenticated evidence", code)
	}
	item := 0
	in := core.PreexistingDecisionInput{RequestID: "confirmation-one", Fingerprint: page.Fingerprint, Item: &item, RunID: run.ID, Check: option.Check, CaseID: option.CaseID, Action: core.PreexistingIgnore, Scope: "demand", ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano), Reason: "Corrigir fora desta demanda", Reviewer: "Ana", Origin: "private-conversation-content"}
	if code, _ := req(t, ts, "POST", path, "viewer", core.JSON(in), nil); code != 403 {
		t.Fatal("reader created", code)
	}
	in.Scope = "product"
	if code, _ := req(t, ts, "POST", path, "requester", core.JSON(in), nil); code != 403 {
		t.Fatal("demand permission widened scope", code)
	}
	combined := addKey(t, s, "demand-and-products", addRole(t, s, "demand-and-products", core.PermDemandsDecide, core.PermProducts))
	if code, body := call(t, ts, "POST", path, combined, nil, core.JSON(in)); code != 403 {
		t.Fatal("product editor granted decision authority", code, body)
	}
	in.Scope = "demand"
	code, body = req(t, ts, "POST", path, "requester", core.JSON(in), nil)
	var result struct {
		Decision exactDecisionView `json:"decision"`
	}
	if err := json.Unmarshal([]byte(body), &result); code != 200 || err != nil || result.Decision.ID == "" {
		t.Fatal(code, err, body)
	}
	id := result.Decision.ID
	if code, body = req(t, ts, "POST", path, "requester", core.JSON(in), nil); code != 200 || !strings.Contains(body, id) {
		t.Fatal("retry was not idempotent", code, body)
	}
	var saved core.PreexistingDecision
	if err := s.Get(core.PreexistingDecisionKind, id, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.By != "requester" || saved.Permission != core.PermDemandsDecide || saved.Origin != "panel" {
		t.Fatal("identity came from body", saved)
	}
	var current core.Demand
	s.Get("demand", d.ID, &current)
	if current.Status != d.Status || current.Preexisting.Items[0].Decision != "" || len(current.Preexisting.Items[0].DecisionIDs) != 1 {
		t.Fatal("confirmation resumed or decided unrelated state", current)
	}
	in.RequestID = "concurrent-confirmation"
	if code, body = req(t, ts, "POST", path, "requester", core.JSON(in), nil); code != 409 || !strings.Contains(body, `"decisions":`) || !strings.Contains(body, id) {
		t.Fatal("stale confirmation lost current state", code, body)
	}
	revoke := path + "/" + id + "/revoke"
	if code, body = req(t, ts, "POST", revoke, "requester", `{"revision":1,"reason":"Contexto mudou"}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	if code, body = req(t, ts, "POST", revoke, "requester", `{"revision":1,"reason":"Resposta atrasada"}`, nil); code != 409 || !strings.Contains(body, `"revision":2`) || !strings.Contains(body, "Contexto mudou") {
		t.Fatal("stale revocation overwrote", code, body)
	}
	s.Get(core.PreexistingDecisionKind, id, &saved)
	if saved.Revision != 2 || saved.RevocationReason != "Contexto mudou" {
		t.Fatal(saved)
	}
	code, body = req(t, ts, "GET", path, "viewer", "", nil)
	if code != 200 || !strings.Contains(body, "Revogada") || strings.Contains(body, "private-conversation-content") || strings.Contains(body, "by_id") || strings.Contains(body, "request_digest") {
		t.Fatal("history or DTO", code, body)
	}
	// A tool without cases has an explicit, local whole-check decision. Missing
	// environment identity must be visible and must not turn it into reusable proof.
	run.Checks[0].CaseResults = nil
	run.Checks[0].Environment = nil
	s.Put("run", run.ID, run)
	code, body = req(t, ts, "GET", path, "requester", "", nil)
	json.Unmarshal([]byte(body), &page)
	if code != 200 || len(page.Options) != 1 || !page.Options[0].WholeCheck || page.Options[0].Reusable {
		t.Fatal("whole-check option", code, body)
	}
	in.RequestID = "explicit-whole-check"
	in.Fingerprint = page.Fingerprint
	in.CaseID = ""
	in.WholeCheck = true
	code, body = req(t, ts, "POST", path, "requester", core.JSON(in), nil)
	if code != 200 || !strings.Contains(body, `"whole_check":true`) || !strings.Contains(body, "ambiente não comprovado") || !strings.Contains(body, "verificação inteira") {
		t.Fatal("whole-check acceptance was not explicit", code, body)
	}
	run.Checks[0].TimedOut = true
	s.Put("run", run.ID, run)
	code, body = req(t, ts, "GET", path, "requester", "", nil)
	json.Unmarshal([]byte(body), &page)
	if code != 200 || len(page.Options) != 0 || page.CanCreate {
		t.Fatal("timeout offered as whole-check acceptance", code, body)
	}
}

func TestExactDecisionRevocationRequiresProductAuthorityAndPreservesLegacy(t *testing.T) {
	ts, s := apiFixture(t)
	p := core.Product{ID: core.ID(), Name: "Produto"}
	d := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Kind: "bug", Status: "failed", Preexisting: &core.PreexistingBlock{Items: []core.PreexistingItem{{Preexisting: core.Preexisting{Problem: "Legado sem caso", Checks: []string{"Teste"}}, Decision: core.PreexistingIgnore, By: "Ana", At: core.Now()}}}}
	s.Put("product", p.ID, p)
	s.Put("demand", d.ID, d)
	x := core.PreexistingDecision{ID: core.ID(), Version: core.PreexistingDecisionContract, Revision: 1, ProductID: p.ID, Kind: d.Kind, DemandID: "origin-other-demand", Scope: "product", Action: core.PreexistingIgnore, By: "Ana", ByID: "private-author-id", Permission: core.PermDemandsDecide, ProductAuthority: true, ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano), Origin: "private-chat-reference", Reason: "Temporário", Reviewer: "Bia"}
	s.Put(core.PreexistingDecisionKind, x.ID, x)
	path := "/demands/" + d.ID + "/preexisting/decisions"
	if code, body := req(t, ts, "GET", path, "viewer", "", nil); code != 200 || !strings.Contains(body, "Legado sem caso") || strings.Contains(body, "private-") {
		t.Fatal(code, body)
	}
	for _, role := range []string{"viewer", "requester"} {
		if code, _ := req(t, ts, "POST", path+"/"+x.ID+"/revoke", role, `{"revision":1,"reason":"Revisar"}`, nil); code != 403 {
			t.Fatal(role, "revoked product decision", code)
		}
	}
	addRole(t, s, "decisor-exato", core.PermDemandsDecide)
	ana, anaSession := namedUser(t, ts, "Ana", "ana-exata@exemplo.test", "decisor-exato")
	_, brunoSession := namedUser(t, ts, "Bruno", "bruno-exato@exemplo.test", "decisor-exato")
	p.Owner = ana.ID
	s.Put("product", p.ID, p)
	if code, body := call(t, ts, "GET", path, "", anaSession, ""); code != 200 || !strings.Contains(body, `"can_product":true`) {
		t.Fatal("owner lost product authority", code, body)
	}
	if code, body := call(t, ts, "POST", path+"/"+x.ID+"/revoke", "", brunoSession, `{"revision":1,"reason":"Revisar"}`); code != 403 {
		t.Fatal("nonowner revoked product decision", code, body)
	}
	if code, body := call(t, ts, "POST", path+"/"+x.ID+"/revoke", "", anaSession, `{"revision":1,"reason":"Revisão autorizada"}`); code != 200 {
		t.Fatal(code, body)
	}
	var unchanged core.Demand
	s.Get("demand", d.ID, &unchanged)
	if unchanged.Preexisting.Items[0].Decision != core.PreexistingIgnore || len(unchanged.Preexisting.Items[0].DecisionIDs) != 0 {
		t.Fatal("legacy history rewritten", unchanged)
	}
}

func TestExactDecisionUseProjectionKeepsObservedFailureAndBoundsHistory(t *testing.T) {
	ts, s := apiFixture(t)
	p := core.Product{ID: core.ID(), Name: "Produto"}
	d := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Kind: "improvement", Status: "failed"}
	s.Put("product", p.ID, p)
	s.Put("demand", d.ID, d)
	x := core.PreexistingDecision{ID: core.ID(), Version: core.PreexistingDecisionContract, Revision: 1, ProductID: p.ID, Kind: d.Kind, DemandID: d.ID, Scope: "product", Action: core.PreexistingIgnore, By: "Ana", ByID: "author-id", Permission: core.PermDemandsDecide, ProductAuthority: true, ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano), At: core.Now()}
	s.Put(core.PreexistingDecisionKind, x.ID, x)
	accepted := true
	run := core.Run{ID: core.ID(), DemandID: d.ID, Stage: core.Testing, InputSHA: "before-tests", OutputSHA: "after-test-files", StartedAt: core.Now(), FinishedAt: core.Now(), Checks: []core.CheckResult{{Name: "Navegação", Passed: false, EffectivePassed: &accepted}}}
	for n := 0; n < 60; n++ {
		run.ID = core.ID()
		run.Checks[0].DecisionApplications = []core.DecisionApplication{{DecisionID: x.ID, At: core.Now(), Reason: "Aplicação " + strconv.Itoa(n)}}
		if err := s.Put("run", run.ID, run); err != nil {
			t.Fatal(err)
		}
	}
	path := "/demands/" + d.ID + "/preexisting/decisions"
	code, body := req(t, ts, "GET", path, "viewer", "", nil)
	var page exactDecisionsView
	if err := json.Unmarshal([]byte(body), &page); err != nil || code != 200 || len(page.Items) != 1 {
		t.Fatal(code, err, body)
	}
	v := page.Items[0]
	if v.UsesTotal != 60 || !v.UsesTruncated || len(v.Uses) != 50 || !strings.Contains(v.ScopeLabel, "melhoria") {
		t.Fatal("history limits or scope", v)
	}
	if v.Uses[0].Reason != "Aplicação 59" || v.Uses[49].Reason != "Aplicação 10" {
		t.Fatal("history must retain the 50 most recent runs in store order", v.Uses[0], v.Uses[49])
	}
	if strings.Contains(v.Uses[0].Result, "outros bloqueios") || !strings.Contains(v.Uses[0].Result, "Falha original") || v.Uses[0].Evidence.CommitSHA != "after-test-files" {
		t.Fatal("effective acceptance changed original failure or commit", v.Uses[0])
	}
	accepted = false
	run.Checks[0].Environment = &core.ObservationEnvironment{CommitSHA: "actual-observed-commit"}
	s.Put("run", run.ID, run)
	code, body = req(t, ts, "GET", path, "viewer", "", nil)
	json.Unmarshal([]byte(body), &page)
	if code != 200 || !strings.Contains(page.Items[0].Uses[0].Result, "outros bloqueios") || page.Items[0].Uses[0].Evidence.CommitSHA != "actual-observed-commit" {
		t.Fatal(code, body)
	}
	var original core.Run
	s.Get("run", run.ID, &original)
	if original.Checks[0].Passed {
		t.Fatal("projection rewrote observed result")
	}
}

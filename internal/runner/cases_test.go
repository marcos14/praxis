package runner

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

func caseFixture() GuestCaseReport {
	return GuestCaseReport{Version: core.CaseContract, Adapter: "playwright", ToolVersion: "1.58.2", Configuration: `{"workers":1,"url":"local"}`, Complete: true, Expected: 3,
		Cases: []GuestCase{
			{File: "testes/a.spec.js", Suite: []string{"Clientes"}, Project: "chromium", Name: "salva", SourceDigest: strings.Repeat("a", 64), Status: "passed", Attempts: []GuestAttempt{{Status: "passed", DurationMS: 25, DurationComplete: true}}},
			{File: "testes/a.spec.js", Suite: []string{"Clientes"}, Project: "chromium", Name: "calcula", SourceDigest: strings.Repeat("a", 64), Status: "failed", Attempts: []GuestAttempt{{Status: "failed", FailureType: "assertion", Message: "expected 12, received 13", DurationMS: 30, DurationComplete: true, Evidence: []string{"falha.txt"}}}},
			{File: "testes/a.spec.js", Suite: []string{"Clientes"}, Project: "chromium", Name: "opcional", SourceDigest: strings.Repeat("a", 64), Status: "not_run", Reason: "skipped", Attempts: []GuestAttempt{{Status: "not_run", Reason: "skipped", DurationComplete: true}}},
		}}
}

func normalizeFixture(t *testing.T, raw GuestCaseReport, secrets []string, interrupted bool, edit func(string, *core.CheckResult)) (core.CheckResult, error, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "gates", "01-ui")
	os.MkdirAll(dir, 0700)
	b, _ := json.Marshal(raw)
	os.WriteFile(filepath.Join(dir, CaseManifest), b, 0600)
	os.WriteFile(filepath.Join(dir, "falha.txt"), []byte("observed"), 0600)
	cr := core.CheckResult{Name: "ui1", Command: "navegar executar", Passed: true, Artifacts: []string{"gates/01-ui/casos.json", "gates/01-ui/falha.txt"}}
	if edit != nil {
		edit(root, &cr)
	}
	err := NormalizeCases(&cr, "product1", root, secrets, interrupted, func(string) string { return strings.Repeat("a", 64) })
	return cr, err, root
}

func TestCaseResultsNormalizeRealObservations(t *testing.T) {
	raw := caseFixture()
	cr, err, _ := normalizeFixture(t, raw, nil, false, nil)
	if err == nil || cr.Passed || cr.CaseResults.State != "complete" || !cr.CaseResults.Comparable || len(cr.CaseResults.Cases) != 3 {
		t.Fatalf("%+v %v", cr, err)
	}
	failed := cr.CaseResults.Cases[1]
	if failed.Signature == "" || failed.DurationMS != 30 || len(failed.Evidence) != 1 || len(failed.Attempts[0].Evidence) != 2 {
		t.Fatalf("%+v", failed)
	}
	// Reordering and unrelated logs do not change identity or inventory.
	raw.Cases[0], raw.Cases[1] = raw.Cases[1], raw.Cases[0]
	again, _, _ := normalizeFixture(t, raw, nil, false, func(_ string, c *core.CheckResult) { c.Output = "FAIL salva calcula optional" })
	if failed.CaseID != again.CaseResults.Cases[0].CaseID || !core.ComparableCases(cr.CaseResults, again.CaseResults) {
		t.Fatal("unstable identity")
	}
	raw.Cases[0].Attempts[0].Message = "expected 12, received 14"
	changed, _, _ := normalizeFixture(t, raw, nil, false, nil)
	if failed.Signature == changed.CaseResults.Cases[0].Signature {
		t.Fatal("distinct assertions were merged")
	}
}

func TestCaseResultsRejectInvalidContract(t *testing.T) {
	for name, change := range map[string]func(*GuestCaseReport){
		"version":                func(r *GuestCaseReport) { r.Version = "old" },
		"duplicate identity":     func(r *GuestCaseReport) { r.Cases[1] = r.Cases[0] },
		"count":                  func(r *GuestCaseReport) { r.Expected++ },
		"status":                 func(r *GuestCaseReport) { r.Cases[1].Status = "passed" },
		"source":                 func(r *GuestCaseReport) { r.Cases[0].SourceDigest = strings.Repeat("b", 64) },
		"missing evidence":       func(r *GuestCaseReport) { r.Cases[1].Evidence = []string{"missing.png"} },
		"traversal":              func(r *GuestCaseReport) { r.Cases[1].Evidence = []string{"../secret"} },
		"absolute":               func(r *GuestCaseReport) { r.Cases[1].Evidence = []string{"C:/secret"} },
		"negative duration":      func(r *GuestCaseReport) { r.Cases[1].Attempts[0].DurationMS = -1 },
		"contradictory complete": func(r *GuestCaseReport) { r.Cases[2].Reason = "pending" },
	} {
		t.Run(name, func(t *testing.T) {
			raw := caseFixture()
			change(&raw)
			cr, err, root := normalizeFixture(t, raw, nil, false, nil)
			if err == nil || cr.Passed || cr.CaseResults.ReportState != "invalid" {
				t.Fatalf("%+v %v", cr, err)
			}
			if _, e := os.Stat(filepath.Join(root, "gates", "01-ui", CaseManifest)); !os.IsNotExist(e) {
				t.Fatal("invalid raw report retained")
			}
		})
	}
}

// Values of up to 4 characters are not masked (as in security.Redact): a company code of the
// test environment is part of file and case names, and of the numbers in a message.
func TestCaseResultsLeaveShortTestEnvironmentValuesAlone(t *testing.T) {
	for _, secret := range []string{"1", "3", "true", "1234"} {
		t.Run(secret, func(t *testing.T) {
			raw := caseFixture()
			for i := range raw.Cases {
				raw.Cases[i].File = "tests/navegacao/MFA001.robot"
				raw.Cases[i].Suite = []string{"MFA001 & RNF020", "true 1234"}
			}
			raw.Cases[0].Name = "F3 rejeita veículo da O.S. inexistente 1234 true"
			config, _ := json.Marshal([]string{"tests\\navegacao\\MFA001.robot", "true", "1234"})
			raw.Configuration = string(config)
			raw.Cases[1].Attempts[0].Message = "expected 12, received 13 (true, 1234)"
			cr, _, root := normalizeFixture(t, raw, []string{secret, "usuario-de-teste"}, false, nil)
			if cr.CaseResults.ReportState != "valid" || !cr.CaseResults.Comparable || len(cr.CaseResults.Cases) != 3 {
				t.Fatalf("%+v", cr.CaseResults)
			}
			if got := cr.CaseResults.Cases[1].Message; got != "expected 12, received 13 (true, 1234)" {
				t.Fatal(got)
			}
			b, _ := os.ReadFile(filepath.Join(root, "gates", "01-ui", CaseManifest))
			if strings.Contains(string(b), "[REDACTED]") {
				t.Fatal("short value masked in the saved report")
			}
		})
	}
	if got := MaskCaseText("MFA001 abcd abcde 12345", []string{"1", "abcd", "abcde", "12345", ""}); got != "MFA001 abcd [REDACTED] [REDACTED]" {
		t.Fatal(got)
	}
}

// An identity the mask would rewrite is refused, and the refusal says which rule and which
// case, without repeating text of the report.
func TestCaseResultsRefusalNamesTheRule(t *testing.T) {
	secret := "segredo-longo-de-teste"
	for name, tc := range map[string]struct {
		change func(*GuestCaseReport)
		rule   string
	}{
		"file":     {func(r *GuestCaseReport) { r.Cases[1].File = "testes/" + secret + ".spec.js" }, "caso 2: o arquivo do caso contém um valor que a plataforma mascara"},
		"name":     {func(r *GuestCaseReport) { r.Cases[2].Name = "entra com " + secret }, "caso 3: o nome do caso contém um valor que a plataforma mascara"},
		"suite":    {func(r *GuestCaseReport) { r.Cases[0].Suite = []string{secret} }, "caso 1: o nome da suíte contém um valor que a plataforma mascara"},
		"count":    {func(r *GuestCaseReport) { r.Expected++ }, "o relatório anuncia 4 casos e traz 3"},
		"source":   {func(r *GuestCaseReport) { r.Cases[0].SourceDigest = strings.Repeat("b", 64) }, "caso 1: o arquivo do caso na máquina da verificação não é o do commit verificado"},
		"evidence": {func(r *GuestCaseReport) { r.Cases[1].Attempts[0].Evidence = []string{"missing.png"} }, "caso 2: tentativa 1: cita uma evidência que não foi coletada"},
		"status":   {func(r *GuestCaseReport) { r.Cases[1].Status = "passed" }, "caso 2: a situação do caso não é a da última tentativa"},
	} {
		t.Run(name, func(t *testing.T) {
			raw := caseFixture()
			tc.change(&raw)
			cr, err, _ := normalizeFixture(t, raw, []string{secret}, false, nil)
			var refused *CaseReportError
			var infrastructure *InfrastructureError
			if !errors.As(err, &refused) || !errors.As(err, &infrastructure) || cr.Passed || cr.CaseResults.ReportState != "invalid" {
				t.Fatalf("%+v %v", cr.CaseResults, err)
			}
			if !strings.HasPrefix(refused.Rule, tc.rule) || cr.CaseResults.Reason != "relatório por caso recusado: "+refused.Rule {
				t.Fatalf("rule %q, reason %q", refused.Rule, cr.CaseResults.Reason)
			}
			if strings.Contains(err.Error()+cr.CaseResults.Reason, secret) {
				t.Fatal("the refusal repeats text of the report")
			}
		})
	}
}

func TestCaseResultsMaskSemanticallyBeforeSignatures(t *testing.T) {
	for _, secret := range []string{`p\"ass-word`, "12345", "abcd-secret"} {
		t.Run(secret, func(t *testing.T) {
			raw := caseFixture()
			config, _ := json.Marshal(map[string]any{"credential": secret, "number": 1, "flag": true})
			raw.Configuration = string(config)
			raw.Cases[1].Attempts[0].Message = "bad credential " + secret
			cr, _, root := normalizeFixture(t, raw, []string{secret}, false, nil)
			if cr.CaseResults.ReportState != "valid" || cr.CaseResults.Comparable || cr.CaseResults.ToolVersion != "1.58.2" {
				t.Fatalf("%+v", cr.CaseResults)
			}
			if cr.CaseResults.Cases[1].Message != "bad credential [REDACTED]" {
				t.Fatal(cr.CaseResults.Cases[1])
			}
			b, _ := os.ReadFile(filepath.Join(root, "gates", "01-ui", CaseManifest))
			var saved GuestCaseReport
			if json.Unmarshal(b, &saved) != nil {
				t.Fatal("invalid masked JSON")
			}
			var cfg map[string]any
			json.Unmarshal([]byte(saved.Configuration), &cfg)
			if cfg["credential"] != "[REDACTED]" || cfg["number"] != float64(1) || cfg["flag"] != true {
				t.Fatal(cfg)
			}
		})
	}
}

// The signature of a failure does not read how many times the tool repeated a step while it waited
// (decision 107): the same failure gives the same signature in two runs, the message is kept whole, and
// another failure still gives another signature.
func TestCaseSignatureIgnoresHowManyTimesAStepWasRepeated(t *testing.T) {
	message := func(times, received string) string {
		return "Error: expect(locator).toHaveText(expected) failed\n\nExpected: \"Padrão\"\nReceived: \"" + received + "\"\nTimeout:  15000ms\n\nCall log:\n  - waiting for getByRole('button')\n    " + times + " × locator resolved to <button id=\"x\">…</button>\n       - unexpected value \"" + received + "\""
	}
	signature := func(m string) (string, string) {
		raw := caseFixture()
		raw.Cases[1].Attempts[0].Message = m
		cr, _, _ := normalizeFixture(t, raw, nil, false, nil)
		if cr.CaseResults.ReportState != "valid" {
			t.Fatalf("%+v", cr.CaseResults)
		}
		return cr.CaseResults.Cases[1].Signature, cr.CaseResults.Cases[1].Message
	}
	a, kept := signature(message("19", "À vista"))
	b, _ := signature(message("18", "À vista"))
	other, _ := signature(message("19", "30 dias"))
	if a == "" || a != b || a == other {
		t.Fatalf("19: %s 18: %s other failure: %s", a, b, other)
	}
	if !strings.Contains(kept, "19 × locator resolved") {
		t.Fatalf("the message lost what the tool said: %q", kept)
	}
	// Only the count at the start of a line of the call log: a number of the failure itself stays.
	if signatureText("expected 19 × 2 items") != "expected 19 × 2 items" || signatureText("  7 × waiting") != "  N × waiting" {
		t.Fatal(signatureText("expected 19 × 2 items"), signatureText("  7 × waiting"))
	}
	// The picture of the element the locator found shows what the page had loaded: it leaves the
	// signature, with or without a count; the step waited on and an element named by the error stay.
	fill := func(label string) string {
		return "Error: locator.fill: Error: Element is not an <input>\nCall log:\n  - waiting for locator('#campo')\n    - locator resolved to <button id=\"campo\" aria-label=\"" + label + "\">…</button>\n    - fill(\"2\")"
	}
	loaded, _ := signature(fill("Endereço, rua A"))
	loading, _ := signature(fill("Endereço, carregando…"))
	if loaded != loading {
		t.Fatal("the picture of the element changed the signature")
	}
	want := "Error: resolved to 2 elements:\n    1) <button id=\"a\">\nCall log:\n  - waiting for locator('#x')\n    N × locator resolved to <...>\n    - locator resolved to <...>"
	if got := signatureText("Error: resolved to 2 elements:\n    1) <button id=\"a\">\nCall log:\n  - waiting for locator('#x')\n    3 × locator resolved to <a b=\"1\">…</a>\n    - locator resolved to <a b=\"2\">…</a>"); got != want {
		t.Fatalf("%q", got)
	}
}

func TestCaseResultsPartialRetryAndNoGranularity(t *testing.T) {
	raw := caseFixture()
	raw.Cases[1].Attempts = append(raw.Cases[1].Attempts, GuestAttempt{Status: "passed", DurationMS: 40, DurationComplete: true})
	raw.Cases[1].Status = "passed"
	cr, err, _ := normalizeFixture(t, raw, nil, false, nil)
	if err != nil || !cr.Passed || !cr.CaseResults.Cases[1].Flaky || cr.CaseResults.Cases[1].DurationMS != 70 || cr.CaseResults.Comparable {
		t.Fatalf("%+v %v", cr, err)
	}
	cr, err, _ = normalizeFixture(t, raw, nil, true, nil)
	if err == nil || cr.Passed || cr.CaseResults.State != "incomplete" || len(cr.CaseResults.Cases) != 3 {
		t.Fatal(cr, err)
	}
	cr = core.CheckResult{Name: "build", Passed: true, Output: "FAIL calcula appears in documentation"}
	if err = NormalizeCases(&cr, "p", t.TempDir(), nil, false, nil); err != nil || !cr.Passed || cr.CaseResults.ReportState != "absent" || len(cr.CaseResults.Cases) != 0 {
		t.Fatal(cr, err)
	}
	raw = caseFixture()
	raw.Cases[1].Attempts = append(raw.Cases[1].Attempts, raw.Cases[1].Attempts[0])
	cr, _, _ = normalizeFixture(t, raw, nil, false, nil)
	if cr.CaseResults.Cases[1].Flaky {
		t.Fatal("failed retry is not flaky success")
	}
}

func TestCaseResultsPartialFailureKeepsObservedCasesWithoutFunctionalVerdict(t *testing.T) {
	raw := caseFixture()
	raw.Complete = false
	raw.Cases[2].Reason = "pending"
	raw.Cases[2].Attempts = nil
	cr, err, _ := normalizeFixture(t, raw, nil, false, nil)
	var infrastructure *InfrastructureError
	if !errors.As(err, &infrastructure) || cr.CaseResults.State != "incomplete" || len(cr.CaseResults.Cases) != 3 || cr.CaseResults.Counts.Failed != 1 {
		t.Fatal(cr, err)
	}
}

func TestCaseResultsDiscardGuestNormalizedArtifactAndProtocolTemporary(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, CaseNormalized), []byte("untrusted"), 0600)
	os.WriteFile(filepath.Join(root, CaseManifest+".tmp"), []byte("partial secret"), 0600)
	cr := core.CheckResult{Name: "build", Passed: true, Artifacts: []string{CaseNormalized, CaseManifest + ".tmp"}}
	if err := NormalizeCases(&cr, "p", root, nil, false, nil); err != nil || cr.CaseResults.ReportState != "absent" || len(cr.Artifacts) != 0 {
		t.Fatal(cr, err)
	}
	for _, name := range []string{CaseNormalized, CaseManifest + ".tmp"} {
		if _, err := os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Fatal("untrusted reserved artifact retained")
		}
	}
}

func TestCaseResultsAllSkippedAndEvidenceLinkAreNotProof(t *testing.T) {
	raw := caseFixture()
	raw.Cases = raw.Cases[2:]
	raw.Expected = 1
	cr, err, _ := normalizeFixture(t, raw, nil, false, nil)
	if err == nil || cr.Passed || cr.CaseResults.State != "incomplete" {
		t.Fatal(cr, err)
	}
	cr, err, _ = normalizeFixture(t, caseFixture(), nil, false, func(root string, c *core.CheckResult) {
		file := filepath.Join(root, "gates", "01-ui", "falha.txt")
		os.Remove(file)
		target := filepath.Join(t.TempDir(), "private")
		os.WriteFile(target, []byte("private"), 0600)
		if err := os.Symlink(target, file); err != nil {
			t.Skip("symlink privileges unavailable")
		}
	})
	if err == nil || cr.CaseResults.ReportState != "invalid" {
		t.Fatal("linked evidence accepted")
	}
}

func TestCaseResultsDoNotOverrideCommandFailure(t *testing.T) {
	raw := caseFixture()
	raw.Cases = raw.Cases[:1]
	raw.Expected = 1
	cr, err, _ := normalizeFixture(t, raw, nil, false, func(_ string, c *core.CheckResult) { c.Passed = false })
	if err != nil || cr.Passed {
		t.Fatal("report overrode official exit status", cr, err)
	}
}

func TestCaseResultsMetadataDoesNotCarryLongSecrets(t *testing.T) {
	for _, field := range []string{"tool_version", "source_digest"} {
		t.Run(field, func(t *testing.T) {
			raw := caseFixture()
			secret := "1234567890"
			if field == "tool_version" {
				raw.ToolVersion = "1." + secret
			} else {
				secret = strings.Repeat("a", 64)
				raw.Cases[0].SourceDigest = secret
			}
			cr, err, root := normalizeFixture(t, raw, []string{secret}, false, nil)
			if err == nil || cr.CaseResults.ReportState != "invalid" {
				t.Fatal(cr, err)
			}
			if _, err = os.Stat(filepath.Join(root, "gates", "01-ui", CaseManifest)); !os.IsNotExist(err) {
				t.Fatal("sensitive metadata retained")
			}
		})
	}
}

func TestCaseResultsMalformedDuplicateKeysAndMissingCollectedEvidence(t *testing.T) {
	for _, body := range []string{`{"version":"praxis-cases-v1","version":"praxis-cases-v1"}`, `{"Version":"bad","version":"praxis-cases-v1"}`, strings.Repeat("[", 70) + strings.Repeat("]", 70), string([]byte{0xff}), strings.Repeat("x", maxCaseManifest+1)} {
		cr, err, root := normalizeFixture(t, caseFixture(), nil, false, func(root string, c *core.CheckResult) {
			os.WriteFile(filepath.Join(root, "gates", "01-ui", CaseManifest), []byte(body), 0600)
		})
		if err == nil || cr.CaseResults.ReportState != "invalid" {
			t.Fatal(cr, err)
		}
		if _, e := os.Stat(filepath.Join(root, "gates", "01-ui", CaseManifest)); !os.IsNotExist(e) {
			t.Fatal("malformed raw manifest retained")
		}
	}
	cr, err, _ := normalizeFixture(t, caseFixture(), nil, false, func(_ string, c *core.CheckResult) { c.Artifacts = c.Artifacts[:1] })
	if err == nil || cr.CaseResults.ReportState != "invalid" {
		t.Fatal("uncollected evidence accepted")
	}
}

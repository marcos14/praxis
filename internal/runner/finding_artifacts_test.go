package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

func resolvedFindingReport(reference, state, verdict string) core.Report {
	return core.Report{
		Verdict: verdict, Summary: "Verificação do total",
		FindingDetails: []core.Finding{{ID: "F1", Title: "Total incorreto", Criterion: "Calcular total", Reproduce: "Somar dois itens", Kind: "defect", State: state, Discovery: "regression", Evidence: reference}},
		Evidence:       []core.Evidence{{Criterion: "Calcular total", Action: "Somei dois itens", Result: "Total correto", Artifact: reference}},
		Tests:          []core.TestEvidence{{Command: "test total", Status: "passed"}},
	}
}

func TestCollectFindingArtifacts(t *testing.T) {
	for _, tc := range []struct {
		name, reference string
		files           map[string]string
		wantOK          bool
	}{
		{"relative", "tests/total.txt", map[string]string{"tests/total.txt": "total correto"}, true},
		{"linux", "/out/tests/total.txt", map[string]string{"tests/total.txt": "total correto"}, true},
		{"windows", `C:\w\out\tests\total.txt`, map[string]string{"tests/total.txt": "total correto"}, true},
		{"windows relative", `tests\total.txt`, map[string]string{"tests/total.txt": "total correto"}, true},
		{"missing", "tests/total.txt", nil, false},
		{"directory", "tests", map[string]string{"tests/total.txt": "total correto"}, false},
		{"escape", "../outside.txt", map[string]string{"../outside.txt": "fora"}, false},
		{"linux escape", "/out/../outside.txt", map[string]string{"../outside.txt": "fora"}, false},
		{"windows escape", `C:\w\out\..\outside.txt`, map[string]string{"../outside.txt": "fora"}, false},
		{"internal traversal", "tests/../total.txt", map[string]string{"total.txt": "total correto"}, false},
		{"url", "https://example.com/out/total.txt", nil, false},
		{"absolute outside", "/tmp/total.txt", nil, false},
		{"windows outside", `C:\w\workspace\total.txt`, nil, false},
		{"self report", "report.json", nil, false},
		{"linux self report", "/out/./report.json", nil, false},
		{"windows self report", `C:\w\out\REPORT.JSON`, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, stage := range []core.Stage{core.Development, core.Testing, core.Review} {
				state := "confirmed"
				if stage == core.Development {
					state = "corrected"
				}
				for _, verdict := range []string{"passed", "changes_requested", "blocked"} {
					report := resolvedFindingReport(tc.reference, state, verdict)
					_, err := collectReport(t, core.Demand{}, stage, report, tc.files)
					if (err == nil) != tc.wantOK {
						t.Fatalf("%s %s: want accepted=%v, got %v", stage, verdict, tc.wantOK, err)
					}
					if err != nil && !strings.Contains(err.Error(), "artefato da resolução do achado F1") {
						t.Fatal("unrelated rejection:", err)
					}
				}
			}
		})
	}
}

func TestCollectFindingCommandAndLegacyEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, reference, command, status, state string
		wantOK                                  bool
	}{
		{"passed command", "test total", "test total", "passed", "corrected", true},
		{"passed command named as file", "tests/missing.txt", "tests/missing.txt", "passed", "corrected", true},
		{"failed command", "test total", "test total", "failed", "corrected", false},
		{"different command", "test total", "test total --verbose", "passed", "corrected", false},
		{"open finding", "tests/missing.txt", "test total", "passed", "open", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report := resolvedFindingReport(tc.reference, tc.state, "changes_requested")
			report.Tests = []core.TestEvidence{{Command: tc.command, Status: tc.status}}
			_, err := collectReport(t, core.Demand{}, core.Development, report, nil)
			if (err == nil) != tc.wantOK {
				t.Fatalf("want accepted=%v, got %v", tc.wantOK, err)
			}
		})
	}
	legacy := resolvedFindingReport("tests/missing.txt", "confirmed", "passed")
	legacy.FindingDetails = nil
	if _, err := collectReport(t, core.Demand{}, core.Review, legacy, nil); err != nil {
		t.Fatal("legacy evidence changed:", err)
	}
}

func TestCollectFindingRejectsLinks(t *testing.T) {
	for _, kind := range []string{"symlink", "directory symlink", "report hardlink"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			r := Request{Run: core.Run{ID: "r1", Stage: core.Development}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}}
			_, out, auth, err := stage(root, r)
			if err != nil {
				t.Fatal(err)
			}
			reference := "linked.txt"
			if kind == "directory symlink" {
				reference = "linked/total.txt"
			}
			report := resolvedFindingReport(reference, "corrected", "changes_requested")
			writeFiles(t, out, map[string]string{"report.json": core.JSON(report), "tests/total.txt": "total correto"})
			switch kind {
			case "symlink":
				err = os.Symlink(filepath.Join(out, "tests", "total.txt"), filepath.Join(out, reference))
			case "directory symlink":
				err = os.Symlink(filepath.Join(out, "tests"), filepath.Join(out, "linked"))
			case "report hardlink":
				err = os.Link(filepath.Join(out, "report.json"), filepath.Join(out, reference))
			}
			if err != nil {
				t.Skip("link unavailable:", err)
			}
			stream, err := newRunStream(root, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = collect(root, out, auth, stream, nil, r); err == nil || !strings.Contains(err.Error(), "artefato da resolução do achado F1") {
				t.Fatal("linked artifact accepted:", err)
			}
		})
	}
}

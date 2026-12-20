package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

func commitChecksDemand() core.Demand {
	return core.Demand{ID: "d1", Kind: core.Bug, CommitChecks: true, CandidateSHA: "cccccccccccccccccccccccc", Product: core.Product{Checks: []core.Check{{Name: "unit"}, {Name: "web"}}}}
}

func commitChecksIn() *CommitChecksInput {
	return &CommitChecksInput{SHA: "cccccccccccccccccccccccc", RunID: "dev1", Trigger: core.TriggerDevelopment, At: "2026-12-20T10:00:00Z", Checks: []core.CheckResult{
		{Name: "unit", Kind: "unit", Command: "node --test", Passed: true, DurationMS: 900, Output: "tests 4 passed", Artifacts: []string{"gates/01-unit/relatorio.txt"}, CaseResults: &core.CaseResults{Total: 4, Counts: core.CaseCounts{Passed: 4}}},
		{Name: "web", Kind: "browser", Passed: true, Skipped: true},
	}}
}

// Testing and review are told the checks of the commit already ran and passed, where the result is,
// not to repeat them; testing also when they run again; development, that they run after it.
func TestCommitChecksSection(t *testing.T) {
	d := commitChecksDemand()
	text := CommitChecksSection(d, core.Testing, commitChecksIn())
	for _, want := range []string{"VERIFICAÇÕES OFICIAIS DO COMMIT", "já rodaram sobre o commit cccccccccccc e passaram (rodada dev1, fim do desenvolvimento)", "- unit: passou (4 caso(s): 4 passaram, 0 falharam, 0 não rodaram)", "- web: não se aplica aos arquivos alterados", "/input/verificacoes.json", "Não as repita", "Rode só o que precisar além delas", "só roda as verificações de novo se você tiver mudado arquivos"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	review := CommitChecksSection(d, core.Review, commitChecksIn())
	if !strings.Contains(review, "Não as repita") || strings.Contains(review, "só roda as verificações de novo") {
		t.Fatal(review)
	}
	dev := CommitChecksSection(d, core.Development, nil)
	if !strings.Contains(dev, "rodam logo depois da sua entrega") || !strings.Contains(dev, "o fim da saída e os nomes dos arquivos de evidência em RESULTADOS ESTRUTURADOS DAS VERIFICAÇÕES") {
		t.Fatal(dev)
	}
	if CommitChecksFile(d, core.Development, nil) != nil || CommitChecksSection(d, core.Testing, nil) != "" || CommitChecksSection(d, core.Analysis, commitChecksIn()) != "" {
		t.Fatal("stage without a result")
	}
	d.Product.Platform = "windows"
	d.Product.VMImage = "win"
	if !strings.Contains(CommitChecksSection(d, core.Testing, commitChecksIn()), `C:\w\input\verificacoes.json`) {
		t.Fatal("windows path")
	}
	off := commitChecksDemand()
	off.CommitChecks = false
	if CommitChecksSection(off, core.Testing, commitChecksIn()) != "" || CommitChecksSection(off, core.Development, nil) != "" || CommitChecksFile(off, core.Testing, commitChecksIn()) != nil {
		t.Fatal("off")
	}
	test := commitChecksDemand()
	test.Kind = core.Test
	if CommitChecksSection(test, core.Testing, commitChecksIn()) != "" {
		t.Fatal("test of a card")
	}
}

// input/verificacoes.json carries each check with its cases, its evidence and the end of its output,
// and the stage finds it in its input folder.
func TestCommitChecksFileReachesTheInput(t *testing.T) {
	d := commitChecksDemand()
	b := CommitChecksFile(d, core.Testing, commitChecksIn())
	var file struct {
		Commit, OriginRun, Trigger string
		Checks                     []struct {
			Name, Result, OutputTail string
			Cases                    *core.CaseCounts
			Artifacts                []string
		}
	}
	if err := json.Unmarshal(b, &file); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"origin_run":"dev1"`) || len(file.Checks) != 2 || file.Checks[0].Cases.Passed != 4 || file.Checks[0].Artifacts[0] != "gates/01-unit/relatorio.txt" || !strings.Contains(string(b), `"output_tail":"tests 4 passed"`) {
		t.Fatal(string(b))
	}
	root := filepath.Join(t.TempDir(), "runs", "r1")
	r := Request{Demand: d, Run: core.Run{ID: "r1", Stage: core.Testing}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Prompt: "p", CommitChecks: b}
	in, _, _, err := stage(root, r)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(in, CommitChecksFileName)); err != nil || string(got) != string(b) {
		t.Fatal(err, string(got))
	}
	r.CommitChecks = nil
	root = filepath.Join(t.TempDir(), "runs", "r2")
	if in, _, _, err = stage(root, r); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(in, CommitChecksFileName)); !os.IsNotExist(err) {
		t.Fatal("file without a result")
	}
}

// The development that comes back from a failure of the checks of the commit receives, in its prompt
// of return, the end of the output and the evidence files of each check that failed.
func TestReturnPromptOfTheDeveloperCarriesTheFailedChecks(t *testing.T) {
	d := returnDemand()
	d.Stage, d.FindingsLedger, d.CommitChecks = core.Development, nil, true
	d.GateFeedback = []core.CheckFailure{{Reason: "functional", Check: "unit", Message: "O comando oficial reprovou", Cases: []string{"soma"}, RunID: "r1", OutputTail: "[…]FALHOU: soma(2,3) devolveu 6", Artifacts: []string{"gates/01-unit/falha.txt"}}}
	last := core.Run{ID: "r1", Stage: core.Development, Iteration: 1, InputSHA: "bbbbbbbbbbbbbbbbbbbb", OutputSHA: d.CandidateSHA, StartedAt: "2026-12-20T09:00:00Z", Status: "changes_requested", Report: &core.Report{Verdict: "passed"}}
	text := ReturnPrompt(ReturnInput{Demand: d, Stage: core.Development, Entry: 2, Last: last, Runs: []core.Run{last}})
	for _, want := range []string{"RESULTADOS ESTRUTURADOS DAS VERIFICAÇÕES", `"output_tail":"[…]FALHOU: soma(2,3) devolveu 6"`, `"artifacts":["gates/01-unit/falha.txt"]`, `"cases":["soma"]`} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
}

package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The official check that fails whole with and without the demand (decision 96, adjustment of 4a2):
// it shows nothing about the demand, so the stages after it receive the two outputs and compare them.

// baseCompared is the result of a commit whose check unit the base compared: by case (covered), whole
// on both sides (whole), or not at all ("").
func baseCompared(result string) *CommitChecksInput {
	in := commitChecksIn()
	c := &in.Checks[0]
	c.Passed, c.Output = false, "FAIL relatorio.test.js\nFAIL soma.test.js\ntests 4, failed 2"
	switch result {
	case core.BaseCovered:
		c.CaseResults = &core.CaseResults{Total: 4, Counts: core.CaseCounts{Passed: 3, Failed: 1}}
		c.Baseline = &core.CheckBaseline{Result: core.BaseCovered, Detail: "todos os casos que falharam falham também na base", TargetSHA: "tttttttttttttttttttt", Key: "k", BaseRunID: "base1", CoveredCase: 1}
		c.BaselineApplications = []core.BaselineApplication{{CaseID: "c1", Name: "relatorio", Signature: "s", FailureType: "assertion", Problem: "P1", FollowRef: "#12"}}
	case core.BaseWhole:
		c.CaseResults = nil
		c.Baseline = &core.CheckBaseline{Result: core.BaseWhole, Detail: "a verificação falha inteira também na base, sem a demanda; ela não separa casos", TargetSHA: "tttttttttttttttttttt", Key: "k", BaseRunID: "base1",
			BaseOutput: "FAIL relatorio.test.js\ntests 4, failed 1", BaseArtifacts: []string{"base/gates/01-unit/relatorio.txt"}}
		c.BaselineApplications = []core.BaselineApplication{{WholeCheck: true, Problem: "P1", FollowRef: "#12"}}
	}
	return in
}

func digest(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:6])
}

// What a stage receives when the base compared by case, or did not compare, is what it received
// before the adjustment: the same bytes.
func TestCommitChecksWithoutAWholeCheckKeepTheirBytes(t *testing.T) {
	// Digests taken on the tree before the adjustment (b8e3672). The sections of testing and review
	// with a check covered by cases changed once, on purpose, in the part 4b: their heading says the
	// checks "não devolveram a demanda" instead of "passaram" (only that phrase changed).
	want := map[string]string{
		"covered/development/sem92/secao": "3319d91abb45", "covered/development/com92/secao": "3319d91abb45",
		"covered/development/sem92/arquivo": "e3b0c44298fc", "covered/development/com92/arquivo": "e3b0c44298fc",
		"covered/testing/sem92/secao": "71cbd99434aa", "covered/testing/com92/secao": "71cbd99434aa",
		"covered/testing/sem92/arquivo": "f41f339d9c9b", "covered/testing/com92/arquivo": "f41f339d9c9b",
		"covered/review/sem92/secao": "a981181d6105", "covered/review/com92/secao": "a981181d6105",
		"covered/review/sem92/arquivo": "f41f339d9c9b", "covered/review/com92/arquivo": "f41f339d9c9b",
		"covered/historico":        "dd0841997531",
		"/development/sem92/secao": "3319d91abb45", "/development/com92/secao": "3319d91abb45",
		"/development/sem92/arquivo": "e3b0c44298fc", "/development/com92/arquivo": "e3b0c44298fc",
		"/testing/sem92/secao": "ec0012983654", "/testing/com92/secao": "ec0012983654",
		"/testing/sem92/arquivo": "614015516290", "/testing/com92/arquivo": "614015516290",
		"/review/sem92/secao": "9b6e37fdb138", "/review/com92/secao": "9b6e37fdb138",
		"/review/sem92/arquivo": "614015516290", "/review/com92/arquivo": "614015516290",
		"/historico": "fd2bd014fada",
	}
	got := map[string]string{}
	for _, result := range []string{core.BaseCovered, ""} {
		for _, convergence := range []bool{false, true} {
			d := commitChecksDemand()
			d.Convergence, d.Separate, d.BaseCompare = convergence, true, true
			in := baseCompared(result)
			for _, stage := range []core.Stage{core.Development, core.Testing, core.Review} {
				key := result + "/" + string(stage) + "/" + map[bool]string{false: "sem92", true: "com92"}[convergence]
				got[key+"/secao"] = digest(CommitChecksSection(d, stage, in))
				got[key+"/arquivo"] = digest(string(CommitChecksFile(d, stage, in)))
			}
			got[result+"/historico"] = digest(HistorySection(d, core.Review, []core.Run{{ID: "t1", Stage: core.Testing, Iteration: 1, Report: &core.Report{Verdict: "passed", Summary: "ok"}, Checks: in.Checks}}))
		}
	}
	for k, v := range got {
		if want[k] != v {
			t.Errorf("%q: %q,", k, v)
		}
	}
}

// With a check that failed whole on both sides, testing and review are asked to compare the two
// outputs, with the regression of decision 92 when it is on, and receive both in verificacoes.json;
// development back from them is told where they are; no stage is told the failure is not of the demand.
func TestCommitChecksOfAWholeCheckAskToCompareTheTwoOutputs(t *testing.T) {
	for _, convergence := range []bool{false, true} {
		d := commitChecksDemand()
		d.Convergence, d.Separate, d.BaseCompare = convergence, true, true
		in := baseCompared(core.BaseWhole)
		for _, stage := range []core.Stage{core.Testing, core.Review, core.Development} {
			text := CommitChecksSection(d, stage, in)
			before := CommitChecksSection(d, stage, baseCompared(""))
			if !strings.Contains(text, "VERIFICAÇÃO QUE FALHOU INTEIRA COM E SEM A DEMANDA\n- unit: falhou inteira no commit cccccccccccc e também no commit de destino tttttttttttt, sem a demanda.") || strings.Contains(text, "não é desta demanda") {
				t.Fatalf("%s %v:\n%s", stage, convergence, text)
			}
			if stage == core.Development {
				if !strings.Contains(text, "use os dois para o achado que a cita") || strings.Contains(text, "changes_requested") {
					t.Fatal(text)
				}
			} else {
				for _, want := range []string{core.BaseWholeLine, "isso não quer dizer que a falha não seja dela", "pede verdict=changes_requested", "Não rode a verificação de novo nos dois commits", "diga isso em summary e siga"} {
					if !strings.Contains(text, want) {
						t.Fatalf("%s %v without %q", stage, convergence, want)
					}
				}
				if strings.Contains(text, "basis=regression") != convergence || strings.Contains(text, "o arquivo:linha desse teste do produto no commit base") != convergence {
					t.Fatalf("%s %v: the regression of decision 92", stage, convergence)
				}
			}
			t.Logf("%s, regra do que devolve %v: seção com a verificação inteira %d bytes, sem comparação %d (%+d)", stage, convergence, len(text), len(before), len(text)-len(before))
			var file struct {
				Checks []map[string]any `json:"checks"`
			}
			if err := json.Unmarshal(CommitChecksFile(d, stage, in), &file); err != nil {
				t.Fatal(stage, err)
			}
			c := file.Checks[0]
			if c["base_output_tail"] != "FAIL relatorio.test.js\ntests 4, failed 1" || c["base_commit"] != "tttttttttttttttttttt" || c["base_run"] != "base1" || len(c["base_artifacts"].([]any)) != 1 || !strings.Contains(c["output_tail"].(string), "soma.test.js") {
				t.Fatalf("%s: %+v", stage, c)
			}
			if strings.Contains(c["result"].(string), "não é desta demanda") {
				t.Fatal(c["result"])
			}
			if _, ok := file.Checks[1]["base_output_tail"]; ok {
				t.Fatal("base fields in a check the base did not compare")
			}
		}
	}
	// A result of the base from before the adjustment has no output: the field is there, empty, and
	// the stage says it cannot compare.
	in := baseCompared(core.BaseWhole)
	in.Checks[0].Baseline.BaseOutput = ""
	d := commitChecksDemand()
	d.Separate, d.BaseCompare = true, true
	if !strings.Contains(string(CommitChecksFile(d, core.Testing, in)), `"base_output_tail":""`) {
		t.Fatal(string(CommitChecksFile(d, core.Testing, in)))
	}
}

// The open follow-up cards of the product (decision 95, 20/12/2026): with them, a sentence in the
// section of the problem older than the demand and the field open_card in the schema; without them,
// the prompt and the schema of before.
func TestPromptWithTheOpenFollowUpCards(t *testing.T) {
	for _, compare := range []bool{false, true} {
		d := convergenceDemand(true)
		d.Separate, d.BaseCompare = true, compare
		for _, stage := range []core.Stage{core.Development, core.Testing, core.Review} {
			without := Prompt(d, stage, nil)
			with := d
			with.OpenFollowUps = 2
			p := Prompt(with, stage, nil)
			sentence := fmt.Sprintf(separateCards, "/input/acompanhamento.json")
			if strings.Contains(without, "acompanhamento.json") || strings.Contains(without, "open_card") || !strings.Contains(p, sentence+separateCardsAt) || strings.Replace(p, sentence, "", 1) != without {
				t.Fatalf("%s %v", stage, compare)
			}
			a := Request{Demand: with, Run: core.Run{Stage: stage}}.schema()
			b := Request{Demand: d, Run: core.Run{Stage: stage}}.schema()
			if !strings.Contains(a, `"open_card"`) || strings.Contains(b, "open_card") {
				t.Fatalf("%s: the schema", stage)
			}
			t.Logf("%s, comparação com a base %v: %d bytes sem cards abertos, %d com (%+d); schema %+d", stage, compare, len(without), len(p), len(p)-len(without), len(a)-len(b))
		}
	}
	// The sentence about a test that fails only by the declared problem, with or without cards.
	if !strings.Contains(separateLaterNote, "Um teste que só falha pelo problema que você declarou fica fora de tests") {
		t.Fatal("the sentence of the test that fails only by the declared problem")
	}
}

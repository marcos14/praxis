package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The report carries out_of_reach (decision 117) with the needs of the closed list of the refusal;
// the section that explains it is only of the analysis, and quotes the guidance of the product
// when the repository has one.
func TestOutOfReachInTheReportAndThePrompt(t *testing.T) {
	var schema struct {
		Required   []string `json:"required"`
		Properties map[string]struct {
			AnyOf []struct {
				Type       string   `json:"type"`
				Required   []string `json:"required"`
				Properties map[string]struct {
					Items struct {
						Required   []string `json:"required"`
						Properties map[string]struct {
							Enum []string `json:"enum"`
						} `json:"properties"`
					} `json:"items"`
				} `json:"properties"`
			} `json:"anyOf"`
		} `json:"properties"`
	}
	if err := json.Unmarshal([]byte(ReportSchema), &schema); err != nil {
		t.Fatal(err)
	}
	o, ok := schema.Properties["out_of_reach"]
	if !ok || !core.Contains(schema.Required, "out_of_reach") || len(o.AnyOf) != 2 || o.AnyOf[0].Type != "null" {
		t.Fatalf("%+v", o)
	}
	object := o.AnyOf[1]
	if strings.Join(object.Required, ",") != "reason,items" || strings.Join(object.Properties["items"].Items.Required, ",") != "need,what,why" ||
		strings.Join(object.Properties["items"].Items.Properties["need"].Enum, ",") != strings.Join(core.OutOfReachNeeds, ",") {
		t.Fatalf("%+v", object)
	}
	for _, s := range []core.Stage{core.Development, core.Testing, core.Review, core.Publish, core.Triage} {
		if ReachSection(s, "Fica fora: nota de serviço.") != "" {
			t.Fatal(s, "got the section of the reach")
		}
	}
	plain := ReachSection(core.Analysis, "  ")
	for _, want := range []string{"FORA DO ALCANCE DESTA PLATAFORMA", "desenvolver E testar", "verdict=blocked e out_of_reach preenchido", "product_rule", "legislação ou documentação pública", "critério isolado"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("section without %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "ORIENTAÇÃO DO PRODUTO SOBRE O ALCANCE (") {
		t.Fatal("a guidance of the product that does not exist")
	}
	guided := ReachSection(core.Analysis, "Fica fora: nota de serviço.\n")
	if !strings.HasPrefix(guided, plain) || !strings.Contains(guided, "ORIENTAÇÃO DO PRODUTO SOBRE O ALCANCE (.praxis/alcance.md do repositório)") || !strings.Contains(guided, "\nFica fora: nota de serviço.\n") {
		t.Fatal(guided)
	}
	if long := ReachSection(core.Analysis, strings.Repeat("a", promptReach*2)); len(long) > len(plain)+promptReach+1024 {
		t.Fatal("the guidance of the product is not bounded", len(long))
	}
	// The prompt of a demand of a product that does not refuse never names the field as a way out.
	d := core.Demand{ID: "d1", Title: "Cupom", Description: "Imprimir o cupom", Product: core.Product{Name: "Loja"}}
	if strings.Contains(Prompt(d, core.Analysis, nil), "FORA DO ALCANCE DESTA PLATAFORMA") {
		t.Fatal("the base prompt carries the section")
	}
}

// The executor keeps the refusal only of an analysis that was asked about the reach; anywhere else
// the field is dropped and the report is the blocked one it always was. A refusal out of its form
// is a refused report.
func TestCollectKeepsTheRefusalOnlyWhereAsked(t *testing.T) {
	refusal := `{"verdict":"blocked","summary":"Depende do certificado.","out_of_reach":{"reason":"Só responde com o certificado do cliente.","items":[{"need":"certificate_or_credential","what":"Assinar o lote","why":"O ambiente de teste não tem certificado."}]}}`
	run := func(r Request, report string) (Result, error) {
		t.Helper()
		root := t.TempDir()
		_, out, auth, err := stage(root, r)
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(out, "report.json"), []byte(report), 0600)
		stream, err := newRunStream(root, nil)
		if err != nil {
			t.Fatal(err)
		}
		return collect(root, out, auth, stream, nil, r)
	}
	asked := Request{Run: core.Run{Stage: core.Analysis}, Demand: core.Demand{Kind: core.Bug}, Refusal: true}
	res, err := run(asked, refusal)
	if err != nil || res.Report.OutOfReach == nil || len(res.Report.OutOfReach.Items) != 1 || res.Report.Verdict != "blocked" {
		t.Fatalf("%v %+v", err, res.Report)
	}
	notAsked := asked
	notAsked.Refusal = false
	if res, err = run(notAsked, refusal); err != nil || res.Report.OutOfReach != nil || res.Report.Verdict != "blocked" {
		t.Fatalf("%v %+v", err, res.Report.OutOfReach)
	}
	other := asked
	other.Run.Stage = core.Development
	if res, err = run(other, refusal); err != nil || res.Report.OutOfReach != nil {
		t.Fatalf("%v %+v", err, res.Report.OutOfReach)
	}
	if _, err = run(asked, strings.Replace(refusal, `"certificate_or_credential"`, `"nfse"`, 1)); err == nil || !strings.Contains(err.Error(), "need precisa ser um de") {
		t.Fatal(err)
	}
	if _, err = run(asked, strings.Replace(refusal, `"verdict":"blocked"`, `"verdict":"passed"`, 1)); err == nil || !strings.Contains(err.Error(), "out_of_reach só acompanha verdict=blocked na análise") {
		t.Fatal(err)
	}
}

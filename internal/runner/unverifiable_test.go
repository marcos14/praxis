package runner

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The report of every stage may carry unverifiable, with needs from the closed list only; the note
// that explains it goes to the stages that declare, never to the analysis.
func TestUnverifiableInTheReportAndThePrompt(t *testing.T) {
	var schema struct {
		Required   []string `json:"required"`
		Properties map[string]struct {
			Items struct {
				Required   []string `json:"required"`
				Properties map[string]struct {
					Enum []string `json:"enum"`
				} `json:"properties"`
			} `json:"items"`
		} `json:"properties"`
	}
	if err := json.Unmarshal([]byte(ReportSchema), &schema); err != nil {
		t.Fatal(err)
	}
	u, ok := schema.Properties["unverifiable"]
	if !ok || !core.Contains(schema.Required, "unverifiable") || strings.Join(u.Items.Properties["needs"].Enum, ",") != strings.Join(core.UnverifiableNeeds, ",") || len(u.Items.Required) != 4 {
		t.Fatalf("%+v", u)
	}
	d := core.Demand{ID: "d1", Title: "Cupom", Description: "Imprimir o cupom", Product: core.Product{Name: "Loja"}}
	for _, s := range []core.Stage{core.Development, core.Testing, core.Review} {
		if !strings.Contains(Prompt(d, s, nil), "CRITÉRIO QUE A PLATAFORMA NÃO TEM COMO VERIFICAR") {
			t.Fatal(s, "without the note")
		}
	}
	if strings.Contains(Prompt(d, core.Analysis, nil), "CRITÉRIO QUE A PLATAFORMA NÃO TEM COMO VERIFICAR") {
		t.Fatal("the analysis got the note")
	}
}

// The coordination of the stop lists the pending criteria numbered, in the order of the choices, and
// every text passes through the mask of the caller (the model of the coordinator).
func TestCoordinationUnverifiable(t *testing.T) {
	d := core.Demand{ID: "d1"}
	if CoordinationUnverifiable(d, nil) != "" {
		t.Fatal("a section without criteria")
	}
	core.DeclareUnverifiable(&d, core.Testing, "r1", "a1", []core.Unverifiable{
		{Criterion: "Imprime no host secreto.", Needs: core.NeedPeripheral, Tried: "dublê em C:/segredo/porta", Proven: "o texto"},
		{Criterion: "Lê o código no coletor.", Needs: core.NeedDevice, Tried: "código fixo"},
	})
	mask := func(s string) string {
		return strings.ReplaceAll(strings.ReplaceAll(s, "segredo", "[oculto]"), "secreto", "[oculto]")
	}
	got := CoordinationUnverifiable(d, mask)
	for _, want := range []string{"CRITÉRIOS NÃO VERIFICÁVEIS PENDENTES", "1. Imprime no host [oculto].", "C:/[oculto]/porta", "2. Lê o código no coletor.", core.NeedNames[core.NeedDevice], "comprovado: (vazio)"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, "segredo") || strings.Contains(got, "secreto") {
		t.Fatal("unmasked:", got)
	}
	if !strings.Contains(CoordinationPrompt(d, core.SitUnverifiable, core.SituationActions(core.SitUnverifiable), "", "", nil), "1. Imprime no host secreto.") {
		t.Fatal("the agent of the coordination does not get the criteria")
	}
}

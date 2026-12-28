package core

import (
	"strings"
	"testing"
)

func outOfReach() *OutOfReach {
	return &OutOfReach{Reason: "O pedido é a emissão da nota de serviço, que só responde com o certificado do cliente.", Items: []OutOfReachItem{
		{Need: "certificate_or_credential", What: "Assinar o lote da nota de serviço", Why: "O ambiente de teste não tem certificado A1."},
		{Need: NeedProductRule, What: "Transmissão da nota de serviço", Why: "A orientação do produto declara a nota de serviço fora do alcance"},
	}}
}

// A refusal has a reason and from one to ten items, each with a need of the closed list (what the
// platform does not have, or the restriction of the product), what depends on it and why.
func TestValidateOutOfReach(t *testing.T) {
	if err := ValidateOutOfReach(nil); err != nil {
		t.Fatal(err)
	}
	if err := ValidateOutOfReach(outOfReach()); err != nil {
		t.Fatal(err)
	}
	for _, need := range UnverifiableNeeds {
		if !Contains(OutOfReachNeeds, need) || OutOfReachNeedName(need) == "" {
			t.Fatal("need out of the list of the refusal:", need)
		}
	}
	if len(OutOfReachNeeds) != len(UnverifiableNeeds)+1 || OutOfReachNeedName(NeedProductRule) == "" {
		t.Fatal(OutOfReachNeeds)
	}
	for name, change := range map[string]func(*OutOfReach){
		"sem o motivo":         func(o *OutOfReach) { o.Reason = "  " },
		"1 a 10 itens":         func(o *OutOfReach) { o.Items = nil },
		"need precisa ser um":  func(o *OutOfReach) { o.Items[0].Need = "nfse" },
		"diga o que do pedido": func(o *OutOfReach) { o.Items[1].Why = " " },
		"até":                  func(o *OutOfReach) { o.Items[0].What = strings.Repeat("a", MaxUnverifiableText+1) },
		"passa de":             func(o *OutOfReach) { o.Reason = strings.Repeat("a", MaxUnverifiableText+1) },
	} {
		o := outOfReach()
		change(o)
		if err := ValidateOutOfReach(o); err == nil || !strings.Contains(err.Error(), name) {
			t.Fatal(name, err)
		}
	}
	many := outOfReach()
	for len(many.Items) <= MaxOutOfReach {
		many.Items = append(many.Items, many.Items[0])
	}
	if err := ValidateOutOfReach(many); err == nil {
		t.Fatal("eleven items accepted")
	}
}

// Only the analysis refuses, and only instead of going on: the field with another verdict or in
// another stage is an invalid report, with the way out in the message.
func TestReportRefusesOnlyInABlockedAnalysis(t *testing.T) {
	r := Report{Verdict: "blocked", Summary: "Fora do alcance.", OutOfReach: outOfReach()}
	if err := ValidateReport(Bug, Analysis, r); err != nil {
		t.Fatal(err)
	}
	for _, s := range []Stage{Development, Testing, Review} {
		if err := ValidateReport(Bug, s, r); err == nil || !strings.Contains(err.Error(), "out_of_reach só acompanha verdict=blocked na análise") {
			t.Fatal(s, err)
		}
	}
	r.Verdict = "passed"
	if err := ValidateReport(Bug, Analysis, r); err == nil || !strings.Contains(err.Error(), "out_of_reach é null") {
		t.Fatal(err)
	}
	r.Verdict, r.OutOfReach.Items = "blocked", nil
	if err := ValidateReport(Bug, Analysis, r); err == nil || !strings.Contains(err.Error(), "parecer inválido: out_of_reach precisa de 1 a 10 itens") {
		t.Fatal(err)
	}
}

// A refused demand is a demand given up whose report carries the refusal: its own mark, name and
// tag, and a report that says the reason, each thing that impedes and what to do, without the
// words of a give-up.
func TestRefusalMarksAndText(t *testing.T) {
	o := outOfReach()
	given := GiveUpReport{By: "Ana", At: "2026-12-28T13:00:00Z", Reason: "Sem impressora."}
	refused := GiveUpReport{By: RefusedBy, ByKind: RefusedByKind, At: "2026-12-28T13:00:00Z", Reason: o.Reason, Stage: Analysis, Iteration: 1, Refusal: &Refusal{RunID: "r1", Items: o.Items}}
	if given.Mark() != GivenUpMark || given.Tag() != GivenUpTag {
		t.Fatal(given.Mark(), given.Tag())
	}
	if refused.Mark() != RefusedMark || refused.Tag() != TagRejected {
		t.Fatal(refused.Mark(), refused.Tag())
	}
	var none *GiveUpReport
	if none.Mark() != GivenUpMark || none.Tag() != GivenUpTag {
		t.Fatal("a demand without a report has the marks of a give-up")
	}
	if !Refused(Demand{Status: GivenUp, GivenUp: &refused}) || Refused(Demand{Status: GivenUp, GivenUp: &given}) || Refused(Demand{Status: "queued", GivenUp: &refused}) || Refused(Demand{Status: GivenUp}) {
		t.Fatal("Refused")
	}
	text := GiveUpText("  Emitir   nota de serviço. ", refused)
	for _, want := range []string{
		"Recusada pelo Praxis: Emitir nota de serviço.\n",
		"A análise concluiu que o Praxis não tem como desenvolver e testar este pedido.",
		"Motivo: O pedido é a emissão da nota de serviço, que só responde com o certificado do cliente.",
		"- Certificado ou credencial que a plataforma não tem: Assinar o lote da nota de serviço. O ambiente de teste não tem certificado A1.",
		"- Restrição declarada na orientação do produto: Transmissão da nota de serviço. A orientação do produto declara a nota de serviço fora do alcance.",
		"Reabrir com orientação",
		"Recusada por Praxis (análise) em ",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("report without %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, GivenUpMark) || strings.Contains(text, "Encerrada sem conclusão") {
		t.Fatal(text)
	}
	if got := RefusalNeeds(append(o.Items, o.Items[0])); got != "certificado ou credencial que a plataforma não tem; restrição declarada na orientação do produto" {
		t.Fatal(got)
	}
	// The comment of a reopening names the tag the card has.
	if text := ReopenText("#42 Emitir nota", Reopening{By: "Bia", At: "2026-12-28T14:00:00Z", Text: "Use o ambiente de homologação."}, refused.Tag()); !strings.Contains(text, TagRejected) || strings.Contains(text, GivenUpTag) {
		t.Fatal(text)
	}
}

// The refusal of the analysis is a section of the product only while it is on.
func TestReachOfAProduct(t *testing.T) {
	p := Product{}
	if p.Refusing() {
		t.Fatal("on by default")
	}
	p.Reach = &Reach{}
	CleanReach(&p)
	if p.Reach != nil {
		t.Fatal("a refusal turned off is kept")
	}
	p.Reach = &Reach{Refuse: true}
	CleanReach(&p)
	if !p.Refusing() {
		t.Fatal("turned on and not kept")
	}
}

// The automatic import of a product: off and without a board it is no section; on, it needs a
// product of Azure DevOps that receives demands and a board; the daily limit has a default and
// bounds. Bug is a fix, every other type an improvement.
func TestAutoImportOfAProduct(t *testing.T) {
	board := "https://dev.azure.com/acme/Loja/_boards/board/t/Suporte/Backlog%20items?System.State=New&Custom.produto=loja"
	// Only an enabled product imports.
	p := Product{Provider: "azure", Enabled: true, AutoImport: &AutoImport{}}
	if err := validateAutoImport(&p); err != nil || p.AutoImport != nil || p.AutoImporting() {
		t.Fatal(err, p.AutoImport)
	}
	p.AutoImport = &AutoImport{Enabled: true, Filter: "  " + board + " "}
	if err := validateAutoImport(&p); err != nil || !p.AutoImporting() || p.AutoImport.Filter != board || p.AutoImport.DailyLimit != DefaultAutoImportDaily {
		t.Fatal(err, p.AutoImport)
	}
	// Off with a board: the board is kept for when it is turned on again.
	p.AutoImport = &AutoImport{Filter: board, DailyLimit: 5}
	if err := validateAutoImport(&p); err != nil || p.AutoImport == nil || p.AutoImporting() || p.AutoImport.DailyLimit != 5 {
		t.Fatal(err, p.AutoImport)
	}
	for want, q := range map[string]Product{
		"informe o endereço do quadro":      {Provider: "azure", AutoImport: &AutoImport{Enabled: true}},
		"só existe para produtos do Azure":  {Provider: "github", AutoImport: &AutoImport{Enabled: true, Filter: board}},
		"só de referência não recebe":       {Provider: "azure", ReferenceOnly: true, AutoImport: &AutoImport{Enabled: true, Filter: board}},
		"o limite diário vai de 1 a 200":    {Provider: "azure", AutoImport: &AutoImport{Enabled: true, Filter: board, DailyLimit: 201}},
		"limite diário vai de 1 a 200":      {Provider: "azure", AutoImport: &AutoImport{Enabled: true, Filter: board, DailyLimit: -1}},
		"é uma linha só, de até 2.000":      {Provider: "azure", AutoImport: &AutoImport{Enabled: true, Filter: board + "\n" + board}},
		"uma linha só, de até 2.000 caract": {Provider: "azure", AutoImport: &AutoImport{Enabled: true, Filter: board + strings.Repeat("a", 2000)}},
	} {
		if err := validateAutoImport(&q); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatal(want, err)
		}
	}
	for kind, want := range map[string]string{"Bug": Bug, " bug ": Bug, "Product Backlog Item": Improvement, "User Story": Improvement, "": Improvement} {
		if got := AutoImportKind(kind); got != want {
			t.Fatal(kind, got)
		}
	}
	// What a save records of the two options.
	on := Product{Provider: "azure", Enabled: true, AutoImport: &AutoImport{Enabled: true, Filter: board, DailyLimit: 20}, Reach: &Reach{Refuse: true}}
	other := on
	other.AutoImport = &AutoImport{Enabled: true, Filter: board + "x", DailyLimit: 20}
	if got := strings.Join(IntakeChanges(Product{}, on), "|"); got != "importação automática ligada|recusa na análise ligada" {
		t.Fatal(got)
	}
	if got := strings.Join(IntakeChanges(on, Product{}), "|"); got != "importação automática desligada|recusa na análise desligada" {
		t.Fatal(got)
	}
	if got := strings.Join(IntakeChanges(on, other), "|"); got != "quadro da importação automática alterado" {
		t.Fatal(got)
	}
	if got := IntakeChanges(on, on); len(got) != 0 {
		t.Fatal(got)
	}
}

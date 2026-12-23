package core

import (
	"encoding/json"
	"strings"
	"testing"
)

// A registration from before the privacy section reads with both options off, and a section with
// both off is no section.
func TestPrivacyOfARegistrationFromBefore(t *testing.T) {
	var p Product
	if err := json.Unmarshal([]byte(`{"id":"p1","name":"Produto","database_profiles":[{"id":"cenario","name":"CENARIO50","aliases":[],"env":[]}]}`), &p); err != nil {
		t.Fatal(err)
	}
	if p.Privacy != nil || p.OutsideDatabases() || p.WebSearch() {
		t.Fatal("old registration with an option on", p.Privacy)
	}
	p.Privacy = &Privacy{}
	CleanPrivacy(&p)
	if p.Privacy != nil || strings.Contains(JSON(p), "privacy") {
		t.Fatal("both off kept a section", JSON(p))
	}
	on := p
	on.Privacy = &Privacy{OutsideDatabases: true}
	if got := PrivacyChanges(p, on); len(got) != 1 || got[0] != "acesso a bases fora das cadastradas ligada" {
		t.Fatal(got)
	}
	if got := PrivacyChanges(on, Product{Privacy: &Privacy{WebSearch: true}}); len(got) != 2 || got[1] != "busca na internet ligada" {
		t.Fatal(got)
	}
	if len(PrivacyChanges(on, on)) != 0 {
		t.Fatal("no change listed as a change")
	}
}

// The history names a database outside the catalog only by its public name.
func TestOutsideDatabaseNameNeverKeepsAnAddress(t *testing.T) {
	for in, want := range map[string]string{
		"SUPORTE_REPRO":     "SUPORTE_REPRO",
		"suporte_repro.fdb": "suporte_repro.fdb",
		"servidor-interno:/dados/SUPORTE_REPRO.FDB": "SUPORTE_REPRO.FDB",
		`C:\Bases Teste\CENARIO_X.FDB`:              "CENARIO_X.FDB",
		"10.0.0.5:CENARIO_X":                        "",
		"usuario:senha":                             "",
		"a base do chamado":                         "",
		"SUPORTE_REPRO.FDB (montada no servidor 10.0.0.5, pasta /cenarios)": "SUPORTE_REPRO.FDB",
		"base SUPORTE_REPRO do chamado":                                     "",
		"host:SUPORTE_REPRO.FDB":                                            "SUPORTE_REPRO.FDB",
		"usuario:senha@servidor":                                            "",
		"":                                                                  "",
	} {
		if got := OutsideDatabaseName(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	// Decision 110: every stage an agent runs reaches it; only the analysis is read only.
	for _, stage := range []Stage{Analysis, Development, Testing, Review} {
		if !OutsideDatabaseStage(stage) || OutsideDatabaseWrites(stage) == (stage == Analysis) {
			t.Fatal("stage that reaches or writes: ", stage)
		}
	}
	if OutsideDatabaseStage(Publish) || OutsideDatabaseWrites(Publish) {
		t.Fatal("the publication runs no agent")
	}
}

// Two references are the same database outside the catalog by the name of the database in them,
// never by a common word of two sentences.
func TestSameOutsideDatabaseByTheNameOfTheDatabase(t *testing.T) {
	open := "SUPORTE_REPRO.FDB (cenário montado pelo suporte, base do chamado)"
	for _, same := range []string{"SUPORTE_REPRO.FDB", "suporte_repro", "servidor-interno:/dados/SUPORTE_REPRO.FDB", `C:\cenarios\SUPORTE_REPRO.fdb`, "a base SUPORTE_REPRO.FDB do suporte", "base SUPORTE_REPRO do chamado"} {
		if !SameOutsideDatabase(open, same) || !SameOutsideDatabase(same, open) {
			t.Error("not the same database:", same)
		}
	}
	if !SameOutsideDatabase("base SUPORTE_REPRO do chamado", "SUPORTE_REPRO") {
		t.Error("a sentence without .FDB that names the database")
	}
	for a, b := range map[string]string{
		open:                            "CLIENTE_TESTE.FDB (cenário montado pelo suporte, base do chamado)",
		"base ALFA do chamado":          "base BETA do chamado",
		"a base do chamado no servidor": "a base do chamado",
		"SUPORTE_REPRO.FDB":             "SUPORTE_REPRO_2.FDB",
	} {
		if SameOutsideDatabase(a, b) || SameOutsideDatabase(b, a) {
			t.Errorf("%q and %q matched by common words", a, b)
		}
	}
}

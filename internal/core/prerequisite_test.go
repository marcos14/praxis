package core

import (
	"strings"
	"testing"
)

func TestPrerequisiteMaterialIdentityIncludesOriginalAndSupplement(t *testing.T) {
	d := Demand{Attachment: &Attachment{ID: "a", SHA256: "original"}}
	first := PrerequisiteMaterialDigest(d)
	d.Supplements = []PrerequisiteSupplement{{Attachment: Attachment{ID: "s", SHA256: "supplement"}}}
	second := PrerequisiteMaterialDigest(d)
	d.Attachment = nil
	d.AttachmentRemoved = &AttachmentRemoval{At: "removed"}
	third := PrerequisiteMaterialDigest(d)
	if first == "" || first == second || second == third {
		t.Fatal("different material has same identity")
	}
}

func TestPrerequisiteReportRejectsInventedOriginsAndUnsafePaths(t *testing.T) {
	for _, n := range []FileNeed{
		{Reference: "cliente.xml", Reason: "Entrada", Source: "generated", Path: "cliente.xml"},
		{Reference: "cliente.xml", Reason: "Entrada", Source: "repository", Path: "../cliente.xml"},
		{Reference: "cliente.xml", Reason: "Entrada", Source: "supplement", Path: "cliente.xml", SupplementID: "../x"},
		{Reference: "cliente.xml", Reason: "Entrada", Source: "missing", Path: "cliente.xml"},
	} {
		if ValidatePrerequisites(&PrerequisiteReport{Files: []FileNeed{n}}) == nil {
			t.Fatal("invalid prerequisite accepted", n)
		}
	}
}

func TestPrerequisiteDatabaseStateIsValidated(t *testing.T) {
	ok := DatabaseNeed{Reference: "CENARIO50", Reason: "Consulta", Status: DatabaseVerified, CheckCommand: "isql -q", CheckResult: "CENARIO50"}
	if ValidatePrerequisites(&PrerequisiteReport{Databases: []DatabaseNeed{ok}}) != nil || !ok.Proven() {
		t.Fatal("valid check refused")
	}
	for _, n := range []DatabaseNeed{
		{Reference: "CENARIO50", Reason: "Consulta", Status: "available"},
		{Reference: "CENARIO50", Reason: "Consulta", Status: DatabaseVerified, CheckResult: strings.Repeat("x", 4001)},
	} {
		if ValidatePrerequisites(&PrerequisiteReport{Databases: []DatabaseNeed{n}}) == nil {
			t.Fatal("invalid database item accepted", n.Status)
		}
	}
	if (DatabaseNeed{Status: DatabaseVerified, CheckCommand: "isql"}).Proven() {
		t.Fatal("check without result proved the database")
	}
}

func TestPrerequisiteMessageEndsByKindOfItem(t *testing.T) {
	file := PrerequisiteItem{Kind: "file", Reference: "x.xml", Detail: "ausente"}
	base := PrerequisiteItem{Kind: "database", Reference: "CENARIO50", Detail: "indisponível"}
	for _, tc := range []struct {
		items []PrerequisiteItem
		want  string
	}{
		{[]PrerequisiteItem{file}, "Envie o material solicitado e peça"},
		{[]PrerequisiteItem{base}, "Resolva o que cada base indica"},
		{[]PrerequisiteItem{file, base}, "Envie o material solicitado, resolva"},
	} {
		msg := PrerequisiteMessage(Demand{Prerequisites: &PrerequisiteBlock{Items: tc.items}})
		if !strings.Contains(msg, tc.want) || strings.Contains(msg, "Cadastre a base ou envie") {
			t.Fatal(msg)
		}
	}
}

func TestPrerequisiteBriefNamesEachItemAndItsCause(t *testing.T) {
	d := Demand{Prerequisites: &PrerequisiteBlock{Items: []PrerequisiteItem{
		{Kind: "database", Reference: "CENARIO50", Cause: CauseUnproven},
		{Kind: "database", Reference: "OUTRA", Cause: CauseUncataloged},
		{Kind: "database", Reference: "ANTIGA"},
		{Kind: "file", Reference: "x.xml"},
		{Kind: "file", Reference: "y.xml"},
	}}}
	got := PrerequisiteBrief(d)
	for _, want := range []string{"base CENARIO50: conferência não registrada pela etapa", "base OUTRA: não cadastrada", "base ANTIGA: a conferir", "e mais 2"} {
		if !strings.Contains(got, want) {
			t.Fatal(got)
		}
	}
	if strings.Contains(got, "x.xml") || PrerequisiteBrief(Demand{}) == "" {
		t.Fatal(got)
	}
	// A stage that wrote a sentence where the name goes does not fill the card.
	long := Demand{Prerequisites: &PrerequisiteBlock{Items: []PrerequisiteItem{{Kind: "database", Reference: "Cenário do card com " + strings.Repeat("descrição longa ", 20), Cause: CauseUncataloged}}}}
	if got = PrerequisiteBrief(long); len([]rune(got)) > 110 || !strings.Contains(got, "Cenário do card") || !strings.HasSuffix(got, ": não cadastrada.") {
		t.Fatal(got)
	}
}

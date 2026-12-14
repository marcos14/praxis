package core

import "testing"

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

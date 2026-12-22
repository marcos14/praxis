package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

func TestPrerequisiteSupplementsAreSeparateVerifiedAndNotGivenToReaders(t *testing.T) {
	d, file := withAttachment(t, core.Demand{}, map[string]string{"cliente.xml": "<original/>"})
	s := core.PrerequisiteSupplement{Attachment: *d.Attachment, ItemIDs: []string{"file"}}
	d.Attachment = nil
	d.Supplements = []core.PrerequisiteSupplement{s}
	r := Request{Demand: d, Run: core.Run{Stage: core.Testing}, Supplements: map[string]string{s.Attachment.ID: file}}
	in := filepath.Join(t.TempDir(), "input")
	if err := stageSupplements(in, r); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(in, core.PrerequisiteSupplementsDir, s.Attachment.ID, "cliente.xml"))
	if err != nil || string(got) != "<original/>" {
		t.Fatal("supplement missing", err)
	}
	if _, err = os.Stat(filepath.Join(in, core.AttachmentsDir)); !os.IsNotExist(err) {
		t.Fatal("original attachment was changed")
	}
	for _, stage := range []core.Stage{core.Coordination, core.Chat, core.Triage} {
		r.Run.Stage = stage
		r.Supplements = nil
		if err = stageSupplements(filepath.Join(t.TempDir(), "input"), r); err != nil {
			t.Fatal("read-only role tried to receive supplement", stage, err)
		}
	}
	r.Run.Stage = core.Testing
	r.Supplements = map[string]string{s.Attachment.ID: file}
	os.WriteFile(file, []byte("changed zip"), 0600)
	if err = stageSupplements(in, r); err == nil {
		t.Fatal("changed zip was accepted")
	}
}

func TestPrerequisiteSchemaAndCurrentCollectionRequireContract(t *testing.T) {
	var schema map[string]any
	if err := json.Unmarshal([]byte(ReportSchema), &schema); err != nil {
		t.Fatal(err)
	}
	required := schema["required"].([]any)
	found := false
	for _, field := range required {
		found = found || field == "prerequisites"
	}
	if !found {
		t.Fatal("schema permits omitted prerequisites")
	}
	root := t.TempDir()
	r := Request{Run: core.Run{Stage: core.Analysis}, RequirePrerequisites: true}
	_, out, auth, err := stage(root, r)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(out, "report.json"), []byte(`{"verdict":"passed","summary":"ok","plan":["p"]}`), 0600)
	stream, err := newRunStream(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = collect(root, out, auth, stream, nil, r); err == nil || !strings.Contains(err.Error(), "pré-requisitos") {
		t.Fatal("new execution omitted contract", err)
	}
}

func TestPrerequisiteRecoveryRemovesExtractedSupplements(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "runs", "run", "input", core.PrerequisiteSupplementsDir)
	os.MkdirAll(dir, 0700)
	os.WriteFile(filepath.Join(dir, "cliente.xml"), []byte("private input"), 0600)
	if err := cleanupAuth(root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("abandoned input retained", err)
	}
}

func TestPrerequisiteSchemaAsksTheStateAndTheCheckInTheItem(t *testing.T) {
	var schema map[string]any
	if err := json.Unmarshal([]byte(ReportSchema), &schema); err != nil {
		t.Fatal(err)
	}
	db := schema["properties"].(map[string]any)["prerequisites"].(map[string]any)["properties"].(map[string]any)["databases"].(map[string]any)["items"].(map[string]any)
	props := db["properties"].(map[string]any)
	if _, legacy := props["available"]; legacy || db["additionalProperties"] != false {
		t.Fatal("schema still asks the boolean or is not strict", db)
	}
	if len(db["required"].([]any)) != len(props) {
		t.Fatal("strict schema needs every field required", db["required"])
	}
	if enum := core.JSON(props["status"].(map[string]any)["enum"]); enum != `["verified","unavailable","not_needed"]` {
		t.Fatal(enum)
	}
	root := t.TempDir()
	r := Request{Run: core.Run{Stage: core.Testing}, RequirePrerequisites: true}
	_, out, auth, err := stage(root, r)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(out, "report.json"), []byte(`{"verdict":"blocked","summary":"sem acesso","prerequisites":{"databases":[{"reference":"CENARIO50","profile_id":"","reason":"Consulta","available":true}],"files":[]}}`), 0600)
	stream, err := newRunStream(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = collect(root, out, auth, stream, nil, r); err == nil || !strings.Contains(err.Error(), "estado da conferência") {
		t.Fatal("new execution used the legacy boolean", err)
	}
}

func TestPrerequisiteSectionSaysWhereTheCheckGoesAndListsDismissed(t *testing.T) {
	d := core.Demand{DismissedPrerequisites: []core.DismissedPrerequisite{{Item: core.PrerequisiteItem{Kind: "file", Reference: "diff integral"}, By: "Ana", Text: "Entrega da plataforma."}}}
	with := PrerequisiteSection(d, []core.DatabaseProfile{{ID: "cenario", Name: "CENARIO50"}}, false)
	if !strings.Contains(with, "check_command") || !strings.Contains(with, "not_needed") || strings.Contains(with, "available=") || strings.Contains(with, "available só") || !strings.Contains(with, "ITENS DISPENSADOS") || !strings.Contains(with, "diff integral") {
		t.Fatal(with)
	}
	without := PrerequisiteSection(core.Demand{}, nil, false)
	if !strings.Contains(without, "não tem bases autorizadas cadastradas") || strings.Contains(without, "BASES AUTORIZADAS (") || strings.Contains(without, "ITENS DISPENSADOS") {
		t.Fatal(without)
	}
}

func TestPrerequisiteSectionSaysWhenTheControllerSelectedTheDatabase(t *testing.T) {
	profiles := []core.DatabaseProfile{{ID: "cenario", Name: "CENARIO50"}}
	for origin, want := range map[string]string{core.SelectionFromRequest: "porque o pedido a cita", core.SelectionFromDefault: "base padrão do produto"} {
		d := core.Demand{DatabaseSelection: &core.DatabaseSelection{ProfileID: "cenario", Reference: "CENARIO50", Origin: origin}}
		got := PrerequisiteSection(d, profiles, false)
		if !strings.Contains(got, "selecionada automaticamente") || !strings.Contains(got, want) || !strings.Contains(got, "declare essa outra base e use blocked") || !strings.Contains(got, "check_command") {
			t.Fatal(origin, got)
		}
	}
	declared := PrerequisiteSection(core.Demand{DatabaseSelection: &core.DatabaseSelection{ProfileID: "cenario", Reference: "CENARIO50"}}, profiles, false)
	if strings.Contains(declared, "selecionada automaticamente") || !strings.Contains(declared, "Base selecionada para esta execução") {
		t.Fatal(declared)
	}
}

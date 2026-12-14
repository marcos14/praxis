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

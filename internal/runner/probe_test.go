package runner

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The check of the franchise of an account is a run with its own schema and prompt, whose report
// nobody validates: the provider answering is the answer. The error of the harness still comes with
// the end of its output, where the limit of use is read.
func TestProbeRunOnlyHasToBeAnswered(t *testing.T) {
	var schema map[string]any
	if err := json.Unmarshal([]byte(ProbeSchema), &schema); err != nil || schema["additionalProperties"] != false {
		t.Fatal(err, ProbeSchema)
	}
	root := filepath.Join(t.TempDir(), "runs", "r1")
	workspace := filepath.Join(root, "workspace")
	os.MkdirAll(workspace, 0700)
	// The stage of the run would ask for the answer of a conversation; the check asks for nothing.
	r := Request{Run: core.Run{ID: "r1", Stage: core.Chat}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth", Model: "modelo-a"}, Credential: "segredo-da-conta", Workspace: workspace, Prompt: ProbePrompt, Probe: true}
	if r.schema() != ProbeSchema {
		t.Fatal("the check took the schema of a stage")
	}
	in, out, auth, err := stage(root, r)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(in, "schema.json")); string(b) != ProbeSchema {
		t.Fatal(string(b))
	}
	if b, _ := os.ReadFile(filepath.Join(in, "request.json")); !strings.Contains(string(b), `"model":"modelo-a"`) {
		t.Fatal(string(b))
	}
	os.WriteFile(filepath.Join(out, "report.json"), []byte(`{"verdict":"passed","summary":"ok","findings":[]}`), 0600)
	stream, err := newRunStream(root, r.secrets())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = collect(root, out, auth, stream, nil, r); err != nil {
		t.Fatal(err)
	}
	// Refused by the provider: the error carries what the harness said, without the credential.
	stream, err = newRunStream(root, r.secrets())
	if err != nil {
		t.Fatal(err)
	}
	stream.Write([]byte("You've hit your limit · resets 6:30pm (segredo-da-conta)\n"))
	_, err = collect(root, out, auth, stream, errors.New("container terminou com erro: exit status 1"), r)
	if err == nil || !strings.Contains(err.Error(), "You've hit your limit") || strings.Contains(err.Error(), "segredo-da-conta") {
		t.Fatal(err)
	}
}

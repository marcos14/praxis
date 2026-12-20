package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// The conversation of a role in a kept VM (decision 89): it goes in the job from the folder of the
// role on the controller and comes back to it at the end, so it never stays in the VM, where the
// next job may be of another role; a job whose copy back failed leaves the folder of the role as
// it was.
func TestKeptVMCarriesTheConversationOfTheRole(t *testing.T) {
	k := keptVM(t)
	d := keptDemand(t)
	roles := t.TempDir()
	dev, qa := filepath.Join(roles, "dev", "session"), filepath.Join(roles, "qa", "session")
	os.MkdirAll(filepath.Join(dev, "claude"), 0700)
	os.WriteFile(filepath.Join(dev, "session-id"), []byte("conversa-dev"), 0600)
	os.WriteFile(filepath.Join(dev, "claude", "conversa.log"), []byte("turno 1\n"), 0600)
	var failCopy bool
	var seen []string
	k.act = func(_, job, _ string) int {
		script, _ := os.ReadFile(filepath.Join(job, "run.cmd"))
		request, _ := os.ReadFile(filepath.Join(job, "input", "request.json"))
		id, _ := os.ReadFile(filepath.Join(job, "session", "session-id"))
		conv, _ := os.ReadFile(filepath.Join(job, "session", "claude", "conversa.log"))
		_, full := os.Stat(filepath.Join(job, "input", "prompt-full.txt"))
		seen = append(seen, string(id)+"|"+string(conv)+"|"+string(request)+"|"+map[bool]string{true: "full"}[full == nil])
		for _, want := range []string{`robocopy %S%\session C:\w\session /E`, `robocopy C:\w\session %S%\session /MIR`, `set PRAXIS_SESSION=C:\w\session`} {
			if !strings.Contains(string(script), want) {
				t.Errorf("job without %q", want)
			}
		}
		// The harness goes on with the conversation in the VM; the script copies it back.
		os.MkdirAll(filepath.Join(job, "session", "claude"), 0700)
		f, _ := os.OpenFile(filepath.Join(job, "session", "claude", "conversa.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		f.WriteString("turno novo\n")
		f.Close()
		if failCopy {
			os.WriteFile(filepath.Join(job, "session.failed"), nil, 0600)
		}
		os.WriteFile(filepath.Join(job, "output", "report.json"), []byte(`{"verdict":"passed","summary":"ok"}`), 0600)
		return 0
	}
	ctx, _, stop := WithPhaseBudget(context.Background(), d.Product, time.Minute)
	defer stop()
	r := Request{Demand: d, Run: core.Run{ID: "etapa-1", Stage: core.Development}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "fixture-credential", Workspace: k.snapshot(d),
		Session: dev, SessionMode: SessionContinue, Prompt: "VOLTA À DEMANDA", PromptFull: "prompt completo"}
	res, err := k.Execute(ctx, r)
	if err != nil || !res.SessionSaved {
		t.Fatal(err, res.SessionSaved)
	}
	if !strings.HasPrefix(seen[0], "conversa-dev|turno 1\n|") || !strings.Contains(seen[0], `"session_mode":"continue"`) || !strings.HasSuffix(seen[0], "|full") {
		t.Fatal(seen[0])
	}
	if b, _ := os.ReadFile(filepath.Join(dev, "claude", "conversa.log")); string(b) != "turno 1\nturno novo\n" {
		t.Fatalf("the conversation did not come back: %q", b)
	}
	// The next job is of another role, in the same VM: only its own conversation is there.
	r2 := r
	r2.Run.ID, r2.Session, r2.SessionMode, r2.Workspace = "etapa-2", qa, "", k.snapshot(d)
	if _, err := k.Execute(ctx, r2); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(seen[1], "conversa-dev") || strings.Contains(seen[1], "turno 1") || strings.Contains(seen[1], "session_mode") || len(k.boots) != 1 {
		t.Fatal("the conversation of another role reached the job:", seen[1], k.boots)
	}
	// A job whose copy back failed: the folder of the role keeps the conversation before it.
	failCopy = true
	r3 := r
	r3.Run.ID, r3.Workspace = "etapa-3", k.snapshot(d)
	res, err = k.Execute(ctx, r3)
	if err != nil || res.SessionSaved {
		t.Fatal(err, res.SessionSaved)
	}
	if b, _ := os.ReadFile(filepath.Join(dev, "claude", "conversa.log")); string(b) != "turno 1\nturno novo\n" {
		t.Fatalf("a failed copy changed the conversation: %q", b)
	}
	for _, left := range []string{dev + ".new", dev + ".old"} {
		if _, err := os.Stat(left); !os.IsNotExist(err) {
			t.Fatal("left behind:", left)
		}
	}
}

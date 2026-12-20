package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/marcos14/praxis/deploy"
	"github.com/marcos14/praxis/internal/core"
)

// adapterDocker puts a docker command first on PATH that records the arguments of each call and,
// when a container is created, the content of the file mounted at /opt/praxis/adapter.mjs as it
// is at that moment.
func adapterDocker(t *testing.T) (calls string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	calls = filepath.Join(dir, "calls.jsonl")
	script := `const fs = require('fs'); const args = process.argv.slice(2); let adapter = null;
if (args[0] === 'create') for (let i = 0; i < args.length - 1; i++) {
  const m = args[i] === '--mount' && /^type=bind,source=([^,]+),target=\/opt\/praxis\/adapter\.mjs,readonly$/.exec(args[i + 1]);
  if (m) adapter = fs.readFileSync(m[1], 'utf8');
}
fs.appendFileSync(process.env.FAKE_DOCKER_CALLS, JSON.stringify({args, adapter}) + '\n');`
	os.WriteFile(filepath.Join(dir, "docker.js"), []byte(script), 0600)
	if runtime.GOOS == "windows" {
		os.WriteFile(filepath.Join(dir, "docker.cmd"), []byte("@\""+node+"\" \"%~dp0docker.js\" %*\r\n"), 0700)
	} else {
		os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\nexec node \"$(dirname \"$0\")/docker.js\" \"$@\"\n"), 0700)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_DOCKER_CALLS", calls)
	return calls
}

type dockerCall struct {
	Args    []string `json:"args"`
	Adapter *string  `json:"adapter"`
}

func createCalls(t *testing.T, calls string) []dockerCall {
	t.Helper()
	b, _ := os.ReadFile(calls)
	out := []dockerCall{}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var c dockerCall
		if json.Unmarshal([]byte(line), &c) == nil && len(c.Args) > 0 && c.Args[0] == "create" {
			out = append(out, c)
		}
	}
	return out
}

// Decision 87: every container that runs the adapter (a stage, the reopening of its session, a
// triage, a coordination, a turn of the chat, the check of an account, a question about the code)
// runs the adapter embedded in this controller, mounted read-only over the one of the image, and
// the copy does not outlive the run. A gate runs the command of the product and gets none.
func TestDockerRunsTheAdapterOfTheController(t *testing.T) {
	calls := adapterDocker(t)
	d := &Docker{Root: t.TempDir(), HostRoot: "", Instance: "test"}
	base := func(id string, stage core.Stage) Request {
		workspace := filepath.Join(d.Root, "runs", id, "workspace")
		os.MkdirAll(workspace, 0700)
		return Request{Demand: core.Demand{ID: "d1", Product: core.Product{RunnerImage: "img-of-the-product"}}, Run: core.Run{ID: id, Stage: stage}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "x", Workspace: workspace, Prompt: "p"}
	}
	cases := map[string]func() error{
		"stage": func() error { _, err := d.Execute(context.Background(), base("stage", core.Testing)); return err },
		"repair": func() error {
			r := base("repair", core.Testing)
			session := filepath.Join(d.Root, "runs", r.Run.ID, SessionDir)
			os.MkdirAll(session, 0700)
			os.WriteFile(filepath.Join(session, sessionMark), []byte("s1"), 0600)
			_, err := d.Repair(context.Background(), r, "corrija")
			return err
		},
		"triage": func() error { _, err := d.Execute(context.Background(), base("triage", core.Triage)); return err },
		"coordination": func() error {
			_, err := d.Execute(context.Background(), base("coordination", core.Coordination))
			return err
		},
		"chat": func() error { _, err := d.Execute(context.Background(), base("chat", core.Chat)); return err },
		"probe": func() error {
			r := base("probe", core.Analysis)
			r.Probe = true
			_, err := d.Execute(context.Background(), r)
			return err
		},
		"code-question": func() error {
			r := base("code-question", core.Coordination)
			r.CodeQuestion = true
			_, err := d.Execute(context.Background(), r)
			return err
		},
	}
	for name, run := range cases {
		// The fake docker delivers no report: what matters is the container it was asked for.
		run()
		creates := createCalls(t, calls)
		if len(creates) == 0 {
			t.Fatalf("%s: no container created", name)
		}
		c := creates[len(creates)-1]
		joined := strings.Join(c.Args, " ")
		want := "type=bind,source=" + filepath.Join(d.Root, "runs", name, AdapterDir, adapterFile) + ",target=/opt/praxis/adapter.mjs,readonly"
		if !strings.Contains(joined, want) || !strings.Contains(joined, "--entrypoint node img-of-the-product /opt/praxis/adapter.mjs") {
			t.Fatalf("%s: %s", name, joined)
		}
		if c.Adapter == nil || !bytes.Equal([]byte(*c.Adapter), deploy.Adapter) {
			t.Fatalf("%s: the mounted file is not the adapter of the controller", name)
		}
		if _, err := os.Stat(filepath.Join(d.Root, "runs", name, AdapterDir)); !os.IsNotExist(err) {
			t.Fatalf("%s: the copy of the adapter outlived the run: %v", name, err)
		}
	}
	gates := filepath.Join(d.Root, "runs", "gate", "gates")
	os.MkdirAll(gates, 0700)
	d.Check(context.Background(), core.Demand{ID: "d1", Product: core.Product{RunnerImage: "img-of-the-product"}}, gates, core.Check{Name: "t", Command: "true", TimeoutSeconds: 60}, nil)
	creates := createCalls(t, calls)
	if gate := strings.Join(creates[len(creates)-1].Args, " "); strings.Contains(gate, "adapter.mjs") || !strings.Contains(gate, "--entrypoint /bin/sh img-of-the-product -lc true") {
		t.Fatal(gate)
	}
}

// A run interrupted by a hard stop leaves its copy of the adapter; the recovery removes it with
// the credentials.
func TestCleanupRemovesTheCopyOfTheAdapter(t *testing.T) {
	root := t.TempDir()
	left := filepath.Join(root, "runs", "r1", AdapterDir)
	if err := writeAdapter(left); err != nil {
		t.Fatal(err)
	}
	if err := cleanupAuth(root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

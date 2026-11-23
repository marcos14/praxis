package api

import (
	"context"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
	"github.com/marcos14/praxis/web"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// gateOnVM runs the product gates in real Windows VMs and the agent stages with an explicit
// fake harness: no model is called and no account is used.
type gateOnVM struct{ vm *runner.WinVM }

func (g gateOnVM) Recover(ctx context.Context) error { return g.vm.Recover(ctx) }
func (g gateOnVM) Check(ctx context.Context, d core.Demand, workspace string, c core.Check, live io.Writer) (core.CheckResult, error) {
	return g.vm.Check(ctx, d, workspace, c, live)
}
func (g gateOnVM) Execute(_ context.Context, r runner.Request) (runner.Result, error) {
	report := core.Report{Verdict: "passed", Summary: "Harness falso do teste da tela: nenhuma análise real.", Plan: []string{"nenhum"}, Evidence: []core.Evidence{{Criterion: "C1", Action: "harness falso", Result: "passed"}}, Tests: []core.TestEvidence{{Name: "falso", Command: "nenhum", Status: "passed"}}}
	switch r.Run.Stage {
	case core.Development:
		os.WriteFile(filepath.Join(r.Workspace, "feature.txt"), []byte("alteração do harness falso\n"), 0644)
	case core.Testing:
		os.MkdirAll(filepath.Join(r.Workspace, "tests"), 0755)
		os.WriteFile(filepath.Join(r.Workspace, "tests", "falso.txt"), []byte("teste do harness falso\n"), 0644)
	}
	return runner.Result{Report: report}, nil
}

type localPublisher struct{}

func (localPublisher) Open(context.Context, core.Demand, []core.Run, string) (string, error) {
	return "https://forge.invalid/pr/teste-da-tela", nil
}

// Watches a real VM from the panel. Starts a controller with the real API, panel, engine
// and Windows executor on PRAXIS_ADDR (data in PRAXIS_DATA_DIR) and drives one demand of a
// Windows product. Agent stages use the fake harness above; the gate of the testing stage
// runs in a real VM and opens a window on its desktop (testdata/tela.ps1) that counts the
// keys and clicks it receives, for PRAXIS_SCREEN_SECONDS. test/screen.cjs, run at the same
// time, logs in with data/viewer-token.txt, clicks "Ver tela" and sends input from the panel;
// test/rawvnc.cjs is the positive control. The gate output goes to data/gate-output.txt.
//
//	PRAXIS_SCREEN_REAL=1 PRAXIS_VM_IMAGES_DIR=D:/Windows_vm PRAXIS_VM_TEST_IMAGE=delphi12-v2
//	PRAXIS_DATA_DIR=<pasta nova> PRAXIS_ADDR=127.0.0.1:18098 PRAXIS_PUBLIC_URL=http://127.0.0.1:18098
//	[PRAXIS_SCREEN_SECONDS=300] [PRAXIS_SCREEN_HOLD=60]
//	go test -v ./internal/api -run TestScreenRealVM -count=1 -timeout 60m
func TestScreenRealVM(t *testing.T) {
	if os.Getenv("PRAXIS_SCREEN_REAL") != "1" {
		t.Skip("explicit test with a real Windows VM and the panel; needs a prepared image")
	}
	data, address := os.Getenv("PRAXIS_DATA_DIR"), os.Getenv("PRAXIS_ADDR")
	if data == "" || address == "" {
		t.Fatal("defina PRAXIS_DATA_DIR e PRAXIS_ADDR")
	}
	seconds, _ := strconv.Atoi(os.Getenv("PRAXIS_SCREEN_SECONDS"))
	if seconds <= 0 {
		seconds = 300
	}
	hold, _ := strconv.Atoi(os.Getenv("PRAXIS_SCREEN_HOLD"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := os.MkdirAll(data, 0700); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(filepath.Join(data, "praxis.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	v, err := security.NewVault(s, data, "")
	if err != nil {
		t.Fatal(err)
	}
	// The watcher key (file viewer-token.txt) needs screen.view, which the reader role lacks.
	for _, role := range []string{"admin", "viewer"} {
		token := security.Token()
		s.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", core.ID(), "Teste da tela ("+role+")", security.Hash(token), map[string]string{"admin": "admin", "viewer": "requester"}[role], core.Now())
		if err := os.WriteFile(filepath.Join(data, role+"-token.txt"), []byte(token+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}

	// Product repository with the demonstration gate.
	source, remote := filepath.Join(data, "source"), filepath.Join(data, "remote.git")
	git := func(dir string, args ...string) {
		t.Helper()
		if out, err := gitops.Run(ctx, dir, "", "", nil, args...); err != nil {
			t.Fatal(string(out), err)
		}
	}
	os.MkdirAll(source, 0700)
	git(source, "init", "--initial-branch=main")
	script, err := os.ReadFile(filepath.Join("testdata", "tela.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(source, "tela.ps1"), script, 0644)
	git(source, "add", ".")
	git(source, "commit", "-m", "gate de demonstracao da tela")
	git("", "clone", "--bare", source, remote)

	credential, _ := v.Put("", "credencial-falsa-do-teste")
	product := core.Product{ID: core.ID(), Name: "Produto Windows de teste da tela", RepoURL: remote, BaseBranch: "main", TargetBranch: "main", Provider: "github", Repository: "teste/tela", CredentialID: credential,
		Platform: "windows", VMImage: envOr("PRAXIS_VM_TEST_IMAGE", "delphi12-v2"), MaxConcurrent: 1, MaxIterations: 1, StageTimeoutMinutes: 50, TestPatterns: []string{"tests/**"}, Enabled: true,
		Checks: []core.Check{{Name: "Tela ao vivo", Kind: "browser", Command: "powershell -NoProfile -ExecutionPolicy Bypass -File tela.ps1 -Seconds " + strconv.Itoa(seconds), TimeoutSeconds: seconds + 600}}}
	if err := s.Put("product", product.ID, product); err != nil {
		t.Fatal(err)
	}
	for _, a := range []core.Agent{
		{Name: "Conta falsa · desenvolvimento", Harness: "claude", Roles: []core.Stage{core.Analysis, core.Development}},
		{Name: "Conta falsa · testes", Harness: "codex", Roles: []core.Stage{core.Testing}},
		{Name: "Conta falsa · homologação", Harness: "claude", Roles: []core.Stage{core.Review}},
	} {
		a.ID, a.AuthMode, a.CredentialID, a.Enabled, a.CreatedAt = core.ID(), "api_key", credential, true, core.Now()
		s.Put("agent", a.ID, a)
	}
	demand := core.Demand{ID: core.ID(), ProductID: product.ID, Product: product, Title: "Acompanhar a tela da VM", Description: "Demanda do teste real da tela da VM no painel.", Status: "queued", Stage: core.Analysis, Iteration: 1, CreatedAt: core.Now(), UpdatedAt: core.Now(), RequestedBy: "teste", StageHarness: map[core.Stage]string{}, Feedback: []string{}, Authors: []string{}, Testers: []string{}, Reviewers: []string{}}
	s.Put("demand", demand.ID, demand)

	screens := &runner.ScreenHub{}
	instance := "tela" + core.ID()[:6]
	vm := &runner.WinVM{Root: data, Instance: instance, ImagesDir: os.Getenv("PRAXIS_VM_IMAGES_DIR"), Image: "dockurr/windows", Network: os.Getenv("PRAXIS_VM_NETWORK"), User: "Docker", Password: "admin", Channel: runner.ChannelSession, Screens: screens}
	e := engine.New(s, v, &gitops.Git{Root: data}, gateOnVM{vm}, localPublisher{}, data)
	if err := e.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); e.Loop(ctx) }()
	defer func() {
		cancel()
		<-done
		if out, _ := exec.Command("docker", "ps", "-aq", "--filter", "label=praxis.instance="+instance).Output(); strings.TrimSpace(string(out)) != "" {
			t.Error("VM container left behind: " + string(out))
		}
	}()
	a := &Server{Store: s, Vault: v, Engine: e, PublicURL: envOr("PRAXIS_PUBLIC_URL", "http://"+address), Web: web.Handler(), Screens: screens}
	server := &http.Server{Addr: address, Handler: a.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 90 * time.Second}
	go server.ListenAndServe()
	defer server.Close()
	t.Logf("painel em http://%s (chaves em %s), demanda %s", address, data, demand.ID)

	deadline := time.Now().Add(55 * time.Minute)
	var checked core.Run
	for checked.ID == "" {
		if time.Now().After(deadline) {
			t.Fatal("gate did not finish in time")
		}
		time.Sleep(3 * time.Second)
		var d core.Demand
		s.Get("demand", demand.ID, &d)
		if d.Status == "failed" {
			t.Fatal("demand failed: " + d.Error)
		}
		runs, _ := s.Runs(demand.ID)
		for _, r := range runs {
			if r.Stage == core.Testing && r.Status != "running" && len(r.Checks) > 0 {
				checked = r
			}
		}
	}
	gate := checked.Checks[0]
	t.Logf("gate %q passed=%v in %d ms:\n%s", gate.Name, gate.Passed, gate.DurationMS, gate.Output)
	os.WriteFile(filepath.Join(data, "gate-output.txt"), []byte(gate.Output), 0600)
	if !gate.Passed || !strings.Contains(gate.Output, "teclas=") {
		t.Fatal("demonstration gate failed")
	}
	if screens.ForDemand(demand.ID) != nil {
		t.Fatal("screen still listed after the gate")
	}
	time.Sleep(time.Duration(hold) * time.Second) // the browser script records the end
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

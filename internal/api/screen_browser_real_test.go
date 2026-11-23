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
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Watches the browser of a web product's navigation gate from the panel. Starts a controller
// with the real API, panel, engine and Docker executor on PRAXIS_ADDR (data in PRAXIS_DATA_DIR) and
// drives one demand of the example web product (internal/runner/testdata/web). Every stage and
// gate runs in a real container of the test image, whose harness is the explicit fake CLI (no
// model, no account); the tester and the gate run `navegar` with the live screen on.
// test/screen-web.cjs, run at the same time, logs in with data/viewer-token.txt, clicks
// "Ver tela" and captures the panel. The gate output goes to data/gate-output.txt.
//
//	docker build -f deploy/runner.Dockerfile -t praxis-runner:local .
//	docker build -f test/runner.Dockerfile -t praxis-runner:test .
//	PRAXIS_SCREEN_BROWSER_REAL=1 PRAXIS_DATA_DIR=<pasta nova> PRAXIS_ADDR=127.0.0.1:18100 [PRAXIS_SCREEN_HOLD=30]
//	go test -v ./internal/api -run TestScreenRealBrowser -count=1 -timeout 30m
func TestScreenRealBrowser(t *testing.T) {
	if os.Getenv("PRAXIS_SCREEN_BROWSER_REAL") != "1" {
		t.Skip("explicit test with real containers and the panel; build the runner images first")
	}
	data, address := os.Getenv("PRAXIS_DATA_DIR"), os.Getenv("PRAXIS_ADDR")
	if data == "" || address == "" {
		t.Fatal("defina PRAXIS_DATA_DIR e PRAXIS_ADDR")
	}
	hold, _ := strconv.Atoi(os.Getenv("PRAXIS_SCREEN_HOLD"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	data, _ = filepath.Abs(data)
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
		s.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", core.ID(), "Teste da tela web ("+role+")", security.Hash(token), map[string]string{"admin": "admin", "viewer": "requester"}[role], core.Now())
		if err := os.WriteFile(filepath.Join(data, role+"-token.txt"), []byte(token+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}

	source, remote := filepath.Join(data, "source"), filepath.Join(data, "remote.git")
	git := func(dir string, args ...string) {
		t.Helper()
		if out, err := gitops.Run(ctx, dir, "", "", nil, args...); err != nil {
			t.Fatal(string(out), err)
		}
	}
	if err := os.CopyFS(source, os.DirFS(filepath.Join("..", "runner", "testdata", "web"))); err != nil {
		t.Fatal(err)
	}
	git(source, "init", "--initial-branch=main")
	git(source, "add", ".")
	git(source, "commit", "-m", "produto web de exemplo")
	git("", "clone", "--bare", source, remote)

	credential, _ := v.Put("", "credencial-falsa-do-teste")
	product := core.Product{ID: core.ID(), Name: "Produto web de exemplo", RepoURL: remote, BaseBranch: "main", TargetBranch: "main", Provider: "github", Repository: "teste/web", CredentialID: credential,
		RunnerImage: "praxis-runner:test", MaxConcurrent: 1, MaxIterations: 1, StageTimeoutMinutes: 20, TestPatterns: []string{"**/*.test.*", "testes/**"}, Enabled: true,
		Checks: []core.Check{{Name: "Navegação", Kind: "browser", Command: "navegar executar --lento 400", TimeoutSeconds: 600}}}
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
	demand := core.Demand{ID: core.ID(), ProductID: product.ID, Product: product, Title: "Acompanhar o navegador dos testes", Description: "Demanda do teste real da tela do navegador no painel.", Status: "queued", Stage: core.Analysis, Iteration: 1, CreatedAt: core.Now(), UpdatedAt: core.Now(), RequestedBy: "teste", StageHarness: map[core.Stage]string{}, Feedback: []string{}, Authors: []string{}, Testers: []string{}, Reviewers: []string{}}
	s.Put("demand", demand.ID, demand)

	screens := &runner.ScreenHub{}
	instance := "telaweb" + core.ID()[:6]
	docker := &runner.Docker{Root: data, Instance: instance, Screens: screens}
	e := engine.New(s, v, &gitops.Git{Root: data}, docker, localPublisher{}, data)
	if err := e.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); e.Loop(ctx) }()
	defer func() {
		cancel()
		<-done
		if out, _ := exec.Command("docker", "ps", "-aq", "--filter", "label=praxis.instance="+instance).Output(); strings.TrimSpace(string(out)) != "" {
			t.Error("container left behind: " + string(out))
		}
	}()
	a := &Server{Store: s, Vault: v, Engine: e, PublicURL: envOr("PRAXIS_PUBLIC_URL", "http://"+address), Web: web.Handler(), Screens: screens}
	server := &http.Server{Addr: address, Handler: a.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 90 * time.Second}
	go server.ListenAndServe()
	defer server.Close()
	t.Logf("painel em http://%s (chaves em %s), demanda %s", address, data, demand.ID)

	deadline := time.Now().Add(25 * time.Minute)
	var checked core.Run
	for checked.ID == "" {
		if time.Now().After(deadline) {
			t.Fatal("gate did not finish in time")
		}
		time.Sleep(3 * time.Second)
		runs, _ := s.Runs(demand.ID)
		for _, r := range runs {
			if r.Stage == core.Testing && r.Status != "running" && len(r.Checks) > 0 {
				checked = r
			}
		}
		var d core.Demand
		s.Get("demand", demand.ID, &d)
		if checked.ID == "" && d.Status == "failed" {
			t.Fatal("demand failed: " + d.Error)
		}
	}
	gate := checked.Checks[0]
	t.Logf("gate %q passed=%v in %d ms, %d artifacts:\n%s", gate.Name, gate.Passed, gate.DurationMS, len(gate.Artifacts), gate.Output)
	os.WriteFile(filepath.Join(data, "gate-output.txt"), []byte(gate.Output), 0600)
	// The example suite has one case that fails on purpose: the gate must catch it.
	if gate.Passed || !strings.Contains(gate.Output, "REPROVADO - 6 caso(s): 5 aprovado(s), 1 com falha") || len(gate.Artifacts) == 0 {
		t.Fatal("navigation gate did not report the deliberate failure")
	}
	// The tester's own navegar run left its evidence in the stage output.
	if _, err := os.Stat(filepath.Join(data, "runs", checked.ID, "output", "navegar", "resumo.json")); err != nil {
		t.Fatal("stage evidence of navegar missing", err)
	}
	if screens.ForDemand(demand.ID) != nil {
		t.Fatal("screen still listed after the gate")
	}
	time.Sleep(time.Duration(hold) * time.Second) // the browser script records the end
}

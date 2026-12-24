package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
)

// The deep triage of a card (decision 114), with real containers and the adapter of this tree.

// deepDocker is the engine with one card waiting, a repository with a skill and a test environment.
func deepDocker(t *testing.T, description string, change func(*core.Product)) (*Engine, core.Product, *fakeBoard) {
	t.Helper()
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	e, p, board, _ := triageFixture(t)
	e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
	clone := filepath.Join(t.TempDir(), "clone")
	git := func(dir string, args ...string) {
		if _, err := gitops.Run(context.Background(), dir, "", "", nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	git("", "clone", p.RepoURL, clone)
	for file, text := range map[string]string{
		"instrucoes.md":             "Consulte o histórico pela skill.\n",
		"triagem.md":                "Pesa o que o financeiro usa.\n",
		"skills/historico/SKILL.md": "---\nname: historico\ndescription: Consulta o histórico.\n---\nLeia.\n",
	} {
		full := filepath.Join(clone, core.ConfigDir, filepath.FromSlash(file))
		os.MkdirAll(filepath.Dir(full), 0755)
		os.WriteFile(full, []byte(text), 0644)
	}
	git(clone, "add", ".")
	git(clone, "commit", "-m", "guidance")
	git(clone, "push", "origin", "HEAD:main")
	id, err := e.Vault.Put("", core.JSON(map[string]string{"FIXTURE_BASE": deepValue}))
	if err != nil {
		t.Fatal(err)
	}
	p.TestEnvID, p.TestEnv = id, []string{"FIXTURE_BASE"}
	p.Triage.Deep = &core.DeepTriage{Enabled: true}
	if change != nil {
		change(&p)
	}
	if err := core.ValidateProduct(&p); err != nil {
		t.Fatal(err)
	}
	e.Store.Put("product", p.ID, p)
	board.cards = board.cards[:1]
	board.cards[0].Description = description
	if _, err := e.CaptureCards(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	return e, p, board
}

const deepValue = "servidor-inventado-01"

// nowhere fails when the value of the environment is in the card, the run, the history or in any file
// that stayed.
func nowhere(t *testing.T, e *Engine, in core.Intake) {
	t.Helper()
	runs, _ := e.Store.Runs(in.ID)
	if strings.Contains(core.JSON(in)+core.JSON(runs)+historyOf(t, e, in.ID), deepValue) {
		t.Fatal("the value of the environment was recorded")
	}
	for _, r := range runs {
		filepath.Walk(filepath.Join(e.Root, "runs", r.ID), func(path string, info os.FileInfo, err error) error {
			if err == nil && info.Mode().IsRegular() {
				if b, _ := os.ReadFile(path); strings.Contains(string(b), deepValue) {
					t.Errorf("the value of the environment is in %s", path)
				}
			}
			return nil
		})
	}
}

func deepEnded(t *testing.T, e *Engine) (core.Intake, core.Run, string) {
	t.Helper()
	in := intakes(t, e)[101]
	r := triageRunOf(t, e, in.ID)
	if in.Triage != nil {
		if err := e.Store.Get("run", in.Triage.RunID, &r); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(e.Root, "runs", r.ID)
	for _, gone := range []string{"workspace", runner.SessionDir, "auth"} {
		if _, err := os.Stat(filepath.Join(root, gone)); !os.IsNotExist(err) {
			t.Fatal(gone, "survived the triage:", err)
		}
	}
	log, _ := os.ReadFile(filepath.Join(root, "run.log"))
	return in, r, string(log)
}

func TestDockerDeepTriage(t *testing.T) {
	e, p, _ := deepDocker(t, "Filtrar pedidos por período.", nil)
	tick(e)
	in, r, log := deepEnded(t, e)
	if in.Status != core.IntakeTriaged || !in.Triage.Deep || in.Triage.Gaps != 0 || in.Triage.Classification != core.ClassBacklog || in.Triage.Partial {
		t.Fatalf("%s %s %+v\n%s", in.Status, in.Error, in.Triage, log)
	}
	if len(r.Usage) != 1 || r.Usage[0].Turns == 0 || r.Usage[0].CostUSD == nil || *r.Usage[0].CostUSD != 0.25 || len(r.Repairs) != 0 {
		t.Fatalf("%+v %+v", r.Usage, r.Repairs)
	}
	for _, want := range []string{"historico", "instrucoes.md", "echo $FIXTURE_BASE"} {
		if !strings.Contains(log, want) {
			t.Fatal("the triage did not receive", want, log)
		}
	}
	if !isCapture(filepath.Join(e.Root, "runs", r.ID, "output"), "telas/lista.png") {
		t.Fatal("the capture did not stay")
	}
	nowhere(t, e, in)
	// Nothing the agent changed left the disposable copy.
	if out, err := gitops.Run(context.Background(), p.RepoURL, "", "", nil, "show", "main:README.md"); err != nil || strings.Contains(string(out), "rascunho") {
		t.Fatal(string(out), err)
	}
}

func TestDockerDeepTriageCorrectedInTheSession(t *testing.T) {
	e, _, _ := deepDocker(t, "Filtrar pedidos. [funda-recusada]", nil)
	tick(e)
	in, r, log := deepEnded(t, e)
	if in.Status != core.IntakeTriaged || len(r.Repairs) != 1 || r.Repairs[0].Result != "corrected" || len(r.Usage) != 2 {
		t.Fatalf("%s %s %+v %+v\n%s", in.Status, in.Error, r.Repairs, r.Usage, log)
	}
	if strings.Contains(historyOf(t, e, in.ID), "nao-existe") {
		t.Fatal("the refusal repeats the name the agent gave")
	}
}

func TestDockerDeepTriageOutOfTimeDeliversWhatItHas(t *testing.T) {
	e, _, _ := deepDocker(t, "Filtrar pedidos. [funda-sem-fim]", func(p *core.Product) { p.Triage.Deep.TimeoutMinutes = 15 })
	stageMinute = 1200 * time.Millisecond // 18 s for the agent
	defer func() { stageMinute = time.Minute }()
	tick(e)
	in, r, log := deepEnded(t, e)
	if in.Status != core.IntakeTriaged || !in.Triage.Partial || in.Triage.Gaps != 1 || r.Partial == nil || r.Partial.Result != "delivered" {
		t.Fatalf("%s %s %+v\n%s", in.Status, in.Error, r.Partial, log)
	}
	if !strings.Contains(log, "ls /out/telas") {
		t.Fatal(log)
	}
}

// With the internet off the harness has no web tool (the fixture refuses to run otherwise); on, the
// value of a variable in a search refuses the triage, and the value is nowhere.
func TestDockerDeepTriageAndTheInternet(t *testing.T) {
	off := false
	e, _, _ := deepDocker(t, "Filtrar pedidos.", func(p *core.Product) { p.Triage.Deep.WebSearch = &off })
	tick(e)
	if in, _, log := deepEnded(t, e); in.Status != core.IntakeTriaged || in.Triage.Gaps != 1 {
		t.Fatal(in.Status, in.Error, log)
	}
	e, _, _ = deepDocker(t, "Filtrar pedidos. [funda-vaza]", nil)
	tick(e)
	in, r, _ := deepEnded(t, e)
	if in.Status != core.IntakeFailed || !strings.Contains(in.Error, "(FIXTURE_BASE)") || len(r.WebEnv) != 1 || len(r.Repairs) != 0 || !strings.Contains(historyOf(t, e, in.ID), "triage_web_refused") {
		t.Fatalf("%s %s %+v", in.Status, in.Error, r)
	}
	nowhere(t, e, in)
}

// The triage of decision 36 of a product without the deep one is the one of before.
func TestDockerTriageWithoutTheDeepOne(t *testing.T) {
	e, _, _ := deepDocker(t, "Filtrar pedidos.", func(p *core.Product) { p.Triage.Deep = nil })
	tick(e)
	in := intakes(t, e)[101]
	r := triageRunOf(t, e, in.ID)
	if in.Status != core.IntakeTriaged || in.Triage.Deep || r.TriageMode != "" || len(r.Usage) != 0 || !strings.Contains(historyOf(t, e, in.ID), "Triagem concluída: score") {
		t.Fatalf("%s %s %+v", in.Status, in.Error, r)
	}
}

// A card sent back starts from the report and the capture of the round before, in real containers.
func TestDockerDeepTriageDeepened(t *testing.T) {
	e, _, _ := deepDocker(t, "Filtrar pedidos.", nil)
	tick(e)
	first, _, _ := deepEnded(t, e)
	if _, err := e.DeepenIntake(first.ID, "Falta a filial.", "Ana"); err != nil {
		t.Fatal(err)
	}
	tick(e)
	in, r, log := deepEnded(t, e)
	if in.Status != core.IntakeTriaged || r.ID == first.Triage.RunID || len(r.Repairs) != 0 || !strings.Contains(core.JSON(r.Report), "Parecer anterior lido: Pede um filtro") {
		t.Fatalf("%s %s %+v\n%s", in.Status, in.Error, r.Repairs, log)
	}
	n := 0
	r.Report.Triage.Dossier.Screens(func(_ string, s *core.DossierSource) {
		if n++; s.RunID != first.Triage.RunID || !isCapture(filepath.Join(e.Root, "runs", s.RunID, "output"), s.File) {
			t.Errorf("%+v", s)
		}
	})
	if n == 0 {
		t.Fatal("no capture")
	}
	nowhere(t, e, in)
}

// Stopped, the container goes away and the card waits for a person.
func TestDockerDeepTriageStopped(t *testing.T) {
	e, _, _ := deepDocker(t, "Filtrar pedidos. [funda-sem-fim]", nil)
	id := intakes(t, e)[101].ID
	e.mu.Lock()
	e.queueChecked = time.Time{}
	e.mu.Unlock()
	e.Tick(context.Background())
	for limit := time.Now().Add(time.Minute); ; time.Sleep(200 * time.Millisecond) {
		if runs, _ := e.Store.Runs(id); len(runs) == 1 {
			if _, err := os.Stat(filepath.Join(e.Root, "runs", runs[0].ID, "output", "telas", "lista.png")); err == nil {
				break
			}
		}
		if time.Now().After(limit) {
			t.Fatal("the triage did not start")
		}
	}
	started := time.Now()
	if _, err := e.StopIntake(id, "Ana"); err != nil {
		t.Fatal(err)
	}
	e.wg.Wait()
	in, r, _ := deepEnded(t, e)
	if in.Status != core.IntakeFailed || in.Error != "Parada por Ana." || r.Partial != nil || time.Since(started) > 40*time.Second {
		t.Fatal(in.Status, in.Error, time.Since(started))
	}
}

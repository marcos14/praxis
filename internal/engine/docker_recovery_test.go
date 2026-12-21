package engine

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

// The re-entry after a failure of the platform (decision 100), with real containers and the adapter of
// this tree, through the scheduler (Tick), where the stage that failed is decided.

// dockerRecovery is a demand that went through its analysis in a container and waits in the queue for
// development, with a team of accounts; marker goes in its request.
func dockerRecovery(t *testing.T, marker string) (*Engine, *core.Demand, core.Agent, *runner.Docker) {
	t.Helper()
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	e, d, a, _, _ := fixture(t)
	docker := &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
	e.Runner = docker
	d.Product.Checks = []core.Check{{Name: "Unit", Kind: "unit", Command: "node --test", TimeoutSeconds: 60}}
	d.Description += " " + marker
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil || d.Stage != core.Development {
		t.Fatal(err, d.Stage, d.Status)
	}
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	team(t, e, a)
	return e, d, a, docker
}

// tickNow runs one round of the scheduler and waits for its stages, without the helpers that call
// t.Fatal (it may run in a goroutine).
func tickNow(e *Engine, id string) core.Demand {
	e.Tick(context.Background())
	e.wg.Wait()
	var d core.Demand
	e.Store.Get("demand", id, &d)
	return d
}

// stageContainer waits for the container of a stage of the instance and returns its name.
func stageContainer(t *testing.T, instance string, within time.Duration) string {
	t.Helper()
	end := time.Now().Add(within)
	for time.Now().Before(end) {
		out, _ := exec.Command("docker", "ps", "--filter", "label=praxis.instance="+instance, "--filter", "label="+runner.LabelUse+"=stage", "--format", "{{.Names}}").Output()
		if name := strings.TrimSpace(string(out)); name != "" {
			return strings.Fields(name)[0]
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("no container of a stage appeared")
	return ""
}

// The container of the harness is killed in the middle of development, as a person or the server would
// stop it: the stage goes back to the queue by itself, waits, and the re-entry finishes it from the same
// commit, with the notes the first entry left, without a cycle and without a person.
func TestDockerAutoRetryHarnessKilledMidStage(t *testing.T) {
	e, d, _, docker := dockerRecovery(t, "[harness-morto]")
	shortDelays(t, 2*time.Second)
	done := make(chan core.Demand, 1)
	go func() { done <- tickNow(e, d.ID) }()
	name := stageContainer(t, docker.Instance, 90*time.Second)
	// The first entry is in the middle of its work once its note is written (the notes of the role, or of
	// the stage without role sessions).
	marked := func() bool {
		for _, pattern := range []string{filepath.Join(runner.BenchDir(e.Root, d.ID), "*", "*", "andamento.md"), filepath.Join(e.Root, "progress", d.ID, "*", "andamento.md")} {
			files, _ := filepath.Glob(pattern)
			for _, f := range files {
				if b, err := os.ReadFile(f); err == nil && strings.Contains(string(b), "harness-morto") {
					return true
				}
			}
		}
		return false
	}
	for end := time.Now().Add(60 * time.Second); !marked(); time.Sleep(200 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the first entry did not write its note")
		}
	}
	if out, err := exec.Command("docker", "kill", name).CombinedOutput(); err != nil {
		t.Fatal(string(out), err)
	}
	saved := <-done
	if saved.Status != "queued" || saved.Stage != core.Development || saved.Iteration != 1 || saved.Recovery == nil || saved.Recovery.Pending == nil || saved.Recovery.Pending.Class != core.RecoverHarness {
		t.Fatalf("%s %q %+v", saved.Status, saved.Error, saved.Recovery)
	}
	if l := saved.Recovery.Lines[0]; !strings.Contains(l.Error, "container terminou com erro") || l.Result != core.RecoveryRetried {
		t.Fatalf("%+v", l)
	}
	time.Sleep(2100 * time.Millisecond)
	saved = tickNow(e, d.ID)
	if saved.Stage != core.Testing || saved.Iteration != 1 || saved.Recovery.Pending != nil || saved.Recovery.Lines[0].Result != core.RecoveryResolved {
		t.Fatalf("%s %s %q %+v", saved.Stage, saved.Status, saved.Error, saved.Recovery)
	}
	if kinds := eventKinds(t, e, d.ID); !strings.Contains(kinds, "auto_retry_resolved") || strings.Contains(kinds, ",error") {
		t.Fatal(kinds)
	}
}

// failingChecks starts the next official checks in a container that cannot be created (an image
// reference docker refuses): the checks are interrupted by the infrastructure, not failed by the code.
type failingChecks struct {
	*runner.Docker
	fail int
}

func (f *failingChecks) Check(ctx context.Context, d core.Demand, ws string, c core.Check, live io.Writer) (core.CheckResult, error) {
	if f.fail > 0 {
		f.fail--
		d.Product.RunnerImage = "imagem invalida:teste"
	}
	return f.Docker.Check(ctx, d, ws, c, live)
}

// An official check interrupted by the infrastructure (its container did not start) does not stop for a
// person: testing goes back to the queue, and the re-entry runs the checks and the tester.
func TestDockerAutoRetryCheckInterrupted(t *testing.T) {
	e, d, _, docker := dockerRecovery(t, "")
	shortDelays(t, time.Second)
	f := &failingChecks{Docker: docker, fail: 2}
	e.Runner = f
	saved := *d
	waits := 0
	for i := 0; i < 10 && saved.Stage != core.Review; i++ {
		if saved.Recovery != nil && saved.Recovery.Pending != nil {
			waits++
			time.Sleep(1100 * time.Millisecond)
		}
		if saved = tickNow(e, d.ID); saved.Status == "failed" {
			t.Fatalf("%s stopped: %q", saved.Stage, saved.Error)
		}
	}
	// The two failures can land in one entry (the check, then its comparison with the base); what
	// matters is that every entry interrupted went back to the queue and the last one passed.
	lines := saved.Recovery.Lines
	if waits == 0 || waits != len(lines) || saved.Stage != core.Review || f.fail != 0 || saved.Iteration != 1 {
		t.Fatalf("%d %s %d %+v", waits, saved.Stage, f.fail, saved.Recovery)
	}
	if last := lines[len(lines)-1]; last.Class != core.RecoverChecks || last.Result != core.RecoveryResolved || last.Attempt != len(lines) || !strings.Contains(lines[0].Error, "Ambiente de execução indisponível") {
		t.Fatalf("%+v", lines)
	}
	if kinds := eventKinds(t, e, d.ID); strings.Contains(kinds, ",error") || !strings.Contains(kinds, "auto_retry_resolved") {
		t.Fatal(kinds)
	}
}

// A harness that always dies before its report: three re-entries, then the stop as a failure of the
// Praxis, with the attempts and the last error, and nothing more until a person tries again.
func TestDockerAutoRetryExhausted(t *testing.T) {
	e, d, _, _ := dockerRecovery(t, "[harness-cai-sempre]")
	shortDelays(t, 10*time.Millisecond)
	var saved core.Demand
	for i := 1; i <= 3; i++ {
		if saved = tickNow(e, d.ID); saved.Status != "queued" || saved.Recovery == nil || saved.Recovery.Pending == nil || saved.Recovery.Pending.Attempt != i {
			t.Fatalf("%d: %s %q %+v", i, saved.Status, saved.Error, saved.Recovery)
		}
		time.Sleep(20 * time.Millisecond)
	}
	saved = tickNow(e, d.ID)
	if saved.Status != "failed" || saved.Recovery.Stop == nil || saved.Recovery.Stop.Attempts != 3 || saved.Recovery.Stop.Class != core.RecoverHarness {
		t.Fatalf("%s %q %+v", saved.Status, saved.Error, saved.Recovery)
	}
	if !strings.HasPrefix(saved.Error, "Falha do Praxis: harness interrompido (container, rede ou provedor). Desenvolvimento, ciclo 1: 3 tentativa(s) automática(s) não resolveram") || !strings.Contains(saved.Error, "terminou com erro") {
		t.Fatal(saved.Error)
	}
	runs := 0
	all, _ := e.Store.Runs(d.ID)
	for _, r := range all {
		if r.Stage == core.Development {
			runs++
		}
	}
	if runs != 4 {
		t.Fatal("runs of development:", runs)
	}
	// Nothing runs by itself after the stop: a harness has no check of its cause.
	if again := tickNow(e, d.ID); again.Status != "failed" {
		t.Fatal(again.Status)
	}
}

// A report the controller keeps refusing after the corrections in the session never re-enters by itself:
// the stage stops for a person as before.
func TestDockerAutoRetryNeverForARefusedReport(t *testing.T) {
	e, d, _, _ := dockerRecovery(t, "[parecer-sempre-recusado]")
	var saved core.Demand
	for i := 0; i < 3; i++ {
		if saved = tickNow(e, d.ID); saved.Stage == core.Testing && saved.Status != "queued" {
			break
		}
	}
	if saved.Stage != core.Testing || saved.Status != "failed" || saved.Recovery != nil {
		t.Fatalf("%s %s %q %+v", saved.Stage, saved.Status, saved.Error, saved.Recovery)
	}
	if !strings.Contains(saved.Error, "evidência do achado TST-01") {
		t.Fatal(saved.Error)
	}
	if kinds := eventKinds(t, e, d.ID); strings.Contains(kinds, "auto_retry") {
		t.Fatal(kinds)
	}
	run := lastRun(t, e, &saved)
	if len(run.Repairs) != runner.MaxRepairs {
		t.Fatalf("%+v", run.Repairs)
	}
}

// The case of the batch, with a real container: the time of the tester ends in the middle of the work,
// the session is reopened and the partial report only says it did not finish, with a criterion already
// accepted without verification here. The stage ends by that verdict, and still its class is the time
// limit (the record of the run, decision 85): it goes back once, right away, with the note of the re-entry,
// and the re-entry finishes testing. No stop, no error without a class.
func TestDockerAutoRetryPartialReportAfterTheTimeLimit(t *testing.T) {
	e, d, a, _ := dockerRecovery(t, "[agente-sem-fim] [parcial-bloqueado]")
	for d.Stage != core.Testing {
		stage := d.Stage
		if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
			t.Fatalf("%s: %v", stage, err)
		}
	}
	u := core.Unverifiable{Criterion: "CA1", Needs: "physical_peripheral", Tried: "a tela", Proven: "a soma pelo teste"}
	d.Unverifiable = &core.UnverifiableBlock{Items: []core.UnverifiableItem{{Unverifiable: u, Decision: core.UnverifiableAccept, By: "Ana", At: core.Now()}}}
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	// 5 "minutes" of the fixture: 20 s for the agent of the stage.
	stageMinute = 4 * time.Second
	defer func() { stageMinute = time.Minute }()
	saved := tickNow(e, d.ID)
	run := lastRun(t, e, &saved)
	if run.Partial == nil || run.Partial.Result != "delivered" || run.Lost != core.LostUnfinished || !strings.HasPrefix(run.Error, "agente não conseguiu comprovar a entrega: Entrega parcial") {
		t.Fatalf("not the case of the batch: %s %q %q %+v", run.Status, run.Lost, run.Error, run.Partial)
	}
	if saved.Status != "queued" || saved.Recovery == nil || saved.Recovery.Pending == nil || saved.Recovery.Pending.Class != core.RecoverTimeout {
		t.Fatalf("%s %q %+v", saved.Status, saved.Error, saved.Recovery)
	}
	saved = tickNow(e, d.ID)
	if saved.Stage != core.Review || saved.Iteration != 1 || saved.Recovery.Pending != nil || saved.Recovery.Lines[0].Result != core.RecoveryResolved {
		t.Fatalf("%s %s %q %+v", saved.Stage, saved.Status, saved.Error, saved.Recovery)
	}
	if kinds := eventKinds(t, e, d.ID); strings.Contains(kinds, "auto_retry_unclassified") || strings.Contains(kinds, ",error") || !strings.Contains(kinds, "auto_retry_resolved") {
		t.Fatal(kinds)
	}
}

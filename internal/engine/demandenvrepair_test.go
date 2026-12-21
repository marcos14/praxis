package engine

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

// envMark writes a file in the copy of the environment of the demand, as the demand would.
func envWrite(t *testing.T, e *Engine, id string) string {
	t.Helper()
	path := filepath.Join(envDataDir(e.Root, id), "dados", "gravado-pela-demanda.txt")
	if err := os.WriteFile(path, []byte("da demanda"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func envEventText(t *testing.T, e *Engine, id, kind string) string {
	t.Helper()
	events, _ := e.Store.Events(id, 0)
	out := []string{}
	for _, ev := range events {
		if ev.Kind == kind {
			out = append(out, ev.Message)
		}
	}
	return strings.Join(out, "\n")
}

// The service of an environment the demand already had does not become ready: before the agent, the
// controller restarts it; when that is not enough, restores it from the reference, at the same address;
// once per stage and cycle; when nothing helps, the waits of decision 86 follow.
func TestDemandEnvLadderRestartsThenRestoresBeforeTheAgent(t *testing.T) {
	e, d, _, _, envs := envFixture(t)
	ctx := context.Background()
	first, err := e.prepareEnv(ctx, *d, &core.Run{ID: core.ID()})
	if err != nil {
		t.Fatal(err)
	}
	first.release()
	before := envRecord(t, e, d.ID)
	written := envWrite(t, e, d.ID)
	// Restart is enough: the data stay.
	envs.upFails = 1
	r := &core.Run{ID: core.ID()}
	u, err := e.prepareEnv(ctx, *d, r)
	if err != nil {
		t.Fatal(err)
	}
	u.release()
	if !r.Environment.Repaired || len(r.Environment.Repair) != 1 || r.Environment.Repair[0].Kind != core.EnvOpRestart || !r.Environment.Repair[0].OK || r.Environment.Action != core.EnvStarted {
		t.Fatalf("%+v", r.Environment)
	}
	if !exists(written) || envs.stopSeconds[len(envs.stopSeconds)-1] != core.DefaultEnvStopSeconds {
		t.Fatal("restart lost the data, or stopped without the time of the product", envs.stopSeconds)
	}
	if text := envEventText(t, e, d.ID, "environment_repair"); !strings.Contains(text, "o reinício resolveu") {
		t.Fatal(text)
	}
	// Next cycle: restart is not enough, restore is. The data are the reference's, at the same address.
	d.Iteration = 2
	envs.upFails = 2
	r = &core.Run{ID: core.ID()}
	if u, err = e.prepareEnv(ctx, *d, r); err != nil {
		t.Fatal(err)
	}
	u.release()
	if u.resetBy != core.EnvByRepair || u.resetAt == "" || !strings.Contains(core.EnvSection(u.spec, u.resetAt, u.resetBy), "reparo do controlador") {
		t.Fatal("the prompt of the stage does not say the data went back to the reference", u.resetBy)
	}
	rec := envRecord(t, e, d.ID)
	if !r.Environment.Repaired || len(r.Environment.Repair) != 2 || r.Environment.Repair[0].OK || r.Environment.Repair[1].Kind != core.EnvOpRestore || !r.Environment.Repair[1].OK {
		t.Fatalf("%+v", r.Environment.Repair)
	}
	if exists(written) || !exists(filepath.Join(envDataDir(e.Root, d.ID), "dados", "registros.json")) || exists(envDataDir(e.Root, d.ID)+".novo") || exists(envDataDir(e.Root, d.ID)+".velho") {
		t.Fatal("restore did not leave a clean copy of the reference")
	}
	if rec.IP != before.IP || rec.Subnet != before.Subnet || len(envs.discards) != 1 || envs.ups[len(envs.ups)-1].IP != before.IP {
		t.Fatal("restore changed the address", rec.IP, before.IP, envs.discards)
	}
	if text := envEventText(t, e, d.ID, "environment_restored"); !strings.Contains(text, "se perdeu") || !strings.Contains(text, before.IP) {
		t.Fatal(text)
	}
	// The same stage and cycle again: no second ladder, the waits of decision 86.
	envs.upFails = 1
	ops := len(envRecord(t, e, d.ID).Ops)
	_, err = e.prepareEnv(ctx, *d, &core.Run{ID: core.ID()})
	var down *runner.EnvironmentError
	if !errors.As(err, &down) || !down.Service || len(envRecord(t, e, d.ID).Ops) != ops {
		t.Fatal("a second ladder in the same stage and cycle", err)
	}
	if !e.environmentDown(d, err) || d.EnvironmentWait == nil {
		t.Fatal("the waits of decision 86 do not follow")
	}
	d.EnvironmentWait, d.Status = nil, "running"
	// A cycle in which nothing helps: the ladder ends in the waits, saying so.
	d.Iteration = 3
	envs.upFails = 3
	r = &core.Run{ID: core.ID()}
	if _, err = e.prepareEnv(ctx, *d, r); !errors.As(err, &down) || r.Environment == nil || r.Environment.Repaired || len(r.Environment.Repair) != 2 {
		t.Fatal(err, r.Environment)
	}
	if text := envEventText(t, e, d.ID, "environment_repair"); !strings.Contains(text, "não resolveu") || !strings.Contains(text, "se perderam na restauração") || strings.Contains(text, "deve testar o serviço da demanda") {
		t.Fatal(text)
	}
	// The measurement: restarts and restores of the ladder.
	in, _ := ReadFlow(e.Store)
	in.From, in.To = time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	got := Flow(in).Environments
	if got.Restarts.Repair != 3 || got.Restores.Repair != 2 || got.Restarts.Person != 0 {
		t.Fatalf("%+v", got)
	}
}

// envCheckRunner fails the check of the environment in the machine of the next down stages, and answers
// the check the controller runs with ok.
type envCheckRunner struct {
	*envSeen
	down   int
	ok     bool
	checks int
	// unrun makes the check of the controller fail before its command (the container not created);
	// dirs are the folders it ran in and whether they had the code of the demand.
	unrun bool
	dirs  []string
	code  []bool
}

func (r *envCheckRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	if r.down > 0 {
		r.down--
		return runner.Result{}, &runner.EnvironmentError{Exit: 1, Output: "base fora"}
	}
	return r.envSeen.Execute(ctx, req)
}

func (r *envCheckRunner) Check(ctx context.Context, d core.Demand, ws string, c core.Check, live io.Writer) (core.CheckResult, error) {
	if c.Kind == "environment" {
		r.checks++
		entries, _ := os.ReadDir(ws)
		r.dirs, r.code = append(r.dirs, ws), append(r.code, len(entries) > 0)
		if runner.EnvNetworkFrom(ctx) == "" {
			return core.CheckResult{Name: c.Name}, errors.New("check out of the network of the environment")
		}
		if r.unrun {
			return core.CheckResult{Name: c.Name}, &runner.InfrastructureError{Err: errors.New("criação do container: bind source path does not exist")}
		}
		return core.CheckResult{Name: c.Name, Passed: r.ok}, nil
	}
	return r.envSeen.Check(ctx, d, ws, c, live)
}

// The check of the environment of the product fails in the machine of the stage: the controller
// repairs the environment of the demand, checks again in its network, and the stage starts again at
// once, without a wait; once per stage and cycle.
func TestDemandEnvRepairAfterTheCheckOfTheEnvironment(t *testing.T) {
	e, d, a, seen, envs := envFixture(t)
	run := &envCheckRunner{envSeen: seen, ok: true}
	e.Runner = run
	var p core.Product
	e.Store.Get("product", d.ProductID, &p)
	p.EnvironmentCheck = "conferir-base"
	e.Store.Put("product", p.ID, p)
	ctx := context.Background()
	if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	stage := d.Stage
	run.down = 1
	err := e.Step(ctx, d, stageAgent(a, d.Stage))
	var repaired *envRepairedError
	if !errors.As(err, &repaired) || run.checks != 1 {
		t.Fatal("not repaired", err, run.checks)
	}
	// The check of the controller ran on a copy of the code of the demand, in a folder of its own that
	// is gone at the end.
	if !run.code[0] || filepath.Base(run.dirs[0]) != "envcheck" || exists(run.dirs[0]) {
		t.Fatal("the check of the controller without the code of the demand, or its folder left", run.dirs, run.code)
	}
	last := lastRun(t, e, d)
	if last.Environment == nil || !last.Environment.Repaired || len(last.Environment.Repair) != 1 || envs.stops == nil {
		t.Fatalf("%+v", last.Environment)
	}
	if !e.environmentDown(d, err) || d.Status != "queued" || d.EnvironmentWait != nil {
		t.Fatal("the stage does not start again at once", d.Status, d.EnvironmentWait)
	}
	if d.Autonomy == nil || len(d.Autonomy.Decisions) != 1 || d.Autonomy.Decisions[0].Kind != core.AutoEnvRepair || !strings.Contains(d.Autonomy.Decisions[0].Text, "reinício, que resolveu") {
		t.Fatal("the repair is not a decision taken without a person", d.Autonomy)
	}
	// Again in the same stage and cycle: the waits.
	d.Status = "running"
	run.down = 1
	err = e.Step(ctx, d, stageAgent(a, d.Stage))
	if errors.As(err, &repaired) || run.checks != 1 || d.Stage != stage {
		t.Fatal("a second repair in the same stage and cycle", err)
	}
	if !e.environmentDown(d, err) || d.EnvironmentWait == nil {
		t.Fatal("no wait")
	}
	// In a new cycle, a check that still fails after the restart and the restore: the waits.
	d.EnvironmentWait, d.Status, d.Iteration = nil, "running", d.Iteration+1
	run.down, run.ok = 1, false
	err = e.Step(ctx, d, stageAgent(a, d.Stage))
	if errors.As(err, &repaired) || run.checks != 3 {
		t.Fatal("repaired with a check that fails", err, run.checks)
	}
	last = lastRun(t, e, d)
	if last.Environment == nil || last.Environment.Repaired || len(last.Environment.Repair) != 2 {
		t.Fatalf("%+v", last.Environment)
	}
	if text := envEventText(t, e, d.ID, "environment_repair"); !strings.Contains(text, "se perderam na restauração") || !strings.Contains(text, "deve testar o serviço da demanda") {
		t.Fatal(text)
	}
}

// A person restarts and restores the environment of a demand whose stage is not running; the events
// carry who, the stop that had to kill the service says so, and a running stage refuses both.
func TestRestartAndRestoreEnvByAPerson(t *testing.T) {
	e, d, _, _, envs := envFixture(t)
	ctx := context.Background()
	u, err := e.prepareEnv(ctx, *d, &core.Run{ID: core.ID()})
	if err != nil {
		t.Fatal(err)
	}
	// In use by a stage: refused.
	if err := e.RestartEnv(d.ID, "Ana", core.ViaScreen); err == nil {
		t.Fatal("restarted under a stage")
	}
	u.release()
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	before := envRecord(t, e, d.ID)
	written := envWrite(t, e, d.ID)
	envs.forced = true
	if err := e.RestartEnv(d.ID, "Ana", core.ViaScreen); err != nil {
		t.Fatal(err)
	}
	e.wg.Wait()
	rec := envRecord(t, e, d.ID)
	if !exists(written) || rec.LastStop == nil || !rec.LastStop.Forced || rec.State != core.EnvRunning {
		t.Fatalf("%+v", rec)
	}
	events, _ := e.Store.Events(d.ID, 0)
	var restarted core.Event
	for _, ev := range events {
		if ev.Kind == "environment_restarted" {
			restarted = ev
		}
	}
	if restarted.Actor != "Ana" || restarted.Via != core.ViaScreen || !strings.Contains(restarted.Message, "à força") || !strings.Contains(restarted.Message, "por Ana") {
		t.Fatalf("%+v", restarted)
	}
	// Without room for the copy beside the data: refused at once, nothing changes.
	e.envCopyingAdd(200 << 30)
	if err := e.RestoreEnv(d.ID, "Ana", core.ViaScreen); err == nil || !strings.Contains(err.Error(), "sem disco") {
		t.Fatal(err)
	}
	e.envCopyingAdd(-200 << 30)
	envs.forced = false
	if err := e.RestoreEnv(d.ID, "Bia", core.ViaScreen); err != nil {
		t.Fatal(err)
	}
	e.wg.Wait()
	rec = envRecord(t, e, d.ID)
	if exists(written) || rec.IP != before.IP || rec.State != core.EnvRunning || rec.Revision != before.Revision {
		t.Fatalf("%+v", rec)
	}
	if text := envEventText(t, e, d.ID, "environment_restored"); !strings.Contains(text, "por Bia") || !strings.Contains(text, "se perdeu") {
		t.Fatal(text)
	}
	if rec.ResetBy != core.EnvByPerson || rec.ResetAt == "" {
		t.Fatal("the record does not say the data went back to the reference", rec.ResetBy)
	}
	// Stopped (the demand left the queue): restart refused, restore keeps it stopped.
	d.Status = "paused"
	e.Store.Put("demand", d.ID, d)
	e.mu.Lock()
	e.envLeft(*d)
	e.mu.Unlock()
	e.wg.Wait()
	if err := e.RestartEnv(d.ID, "Ana", core.ViaScreen); err == nil || !strings.Contains(err.Error(), "parado") {
		t.Fatal(err)
	}
	ups := len(envs.ups)
	if err := e.RestoreEnv(d.ID, "Ana", core.ViaScreen); err != nil {
		t.Fatal(err)
	}
	e.wg.Wait()
	if rec = envRecord(t, e, d.ID); rec.State != core.EnvStopped || len(envs.ups) != ups {
		t.Fatal("restore started a stopped environment", rec.State)
	}
	// The measurement: by a person.
	in, _ := ReadFlow(e.Store)
	in.From, in.To = time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	got := Flow(in).Environments
	if got.Restarts.Person != 1 || got.Restores.Person != 2 || got.ForcedStops != 1 || got.Stops != 3 {
		t.Fatalf("%+v", got)
	}
}

// A restore cancelled in the middle of the copy leaves the data as they were and no copy beside them.
func TestDemandEnvRestoreCancelledLeavesTheData(t *testing.T) {
	e, d, _, _, envs := envFixture(t)
	u, err := e.prepareEnv(context.Background(), *d, &core.Run{ID: core.ID()})
	if err != nil {
		t.Fatal(err)
	}
	u.release()
	written := envWrite(t, e, d.ID)
	p, spec := e.envSpec(*d)
	ref, _ := e.envReference(p, *spec)
	rec := envRecord(t, e, d.ID)
	run, _ := envRunSpec(rec.Name, *d, *spec, ref, nil, rec, envDataDir(e.Root, d.ID))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.envRestoreLocked(ctx, envs, *d, &rec, *spec, ref, run, core.EnvByPerson, "por Ana", true); err == nil {
		t.Fatal("a cancelled restore ended")
	}
	if !exists(written) || exists(envDataDir(e.Root, d.ID)+".novo") || len(envs.discards) != 0 || envRecord(t, e, d.ID).Revision != rec.Revision {
		t.Fatal("a cancelled restore changed the data")
	}
}

// The reference changes under an environment: the environment keeps its copy and the keys of its
// revision, an event says it once, and a restore takes the new one.
func TestDemandEnvNewReferenceIsTakenOnlyByARestore(t *testing.T) {
	e, d, _, _, _ := envFixture(t)
	ctx := context.Background()
	u, err := e.prepareEnv(ctx, *d, &core.Run{ID: core.ID()})
	if err != nil {
		t.Fatal(err)
	}
	u.release()
	old := envRecord(t, e, d.ID).Revision
	ref := EnvReferenceDir(e.Root, e.currentProduct(*d))
	os.WriteFile(filepath.Join(ref, "dados", "novo.json"), []byte(`{}`), 0o640)
	for i := 0; i < 2; i++ {
		u, err = e.prepareEnv(ctx, *d, &core.Run{ID: core.ID()})
		if err != nil {
			t.Fatal(err)
		}
		if u.revision != old || u.reference == old {
			t.Fatal("the keys changed without a restore", u.revision, u.reference)
		}
		u.release()
	}
	rec := envRecord(t, e, d.ID)
	if rec.Reference == "" || rec.Reference == old || strings.Count(envEventText(t, e, d.ID, "environment_reference_changed"), "\n") != 0 || envEventText(t, e, d.ID, "environment_reference_changed") == "" {
		t.Fatalf("%+v", rec)
	}
	d.Status = "paused"
	e.Store.Put("demand", d.ID, d)
	if err := e.RestoreEnv(d.ID, "Ana", core.ViaScreen); err != nil {
		t.Fatal(err)
	}
	e.wg.Wait()
	rec = envRecord(t, e, d.ID)
	if rec.Revision != rec.Ops[len(rec.Ops)-1].Revision || rec.Revision == old || rec.Reference != "" || !exists(filepath.Join(envDataDir(e.Root, d.ID), "dados", "novo.json")) {
		t.Fatalf("%+v", rec)
	}
}

// With the option of the product, the environment is restored before each round of the official
// checks: what the stage wrote does not reach them.
func TestDemandEnvRestoredBeforeTheOfficialChecks(t *testing.T) {
	e, d, a, seen, envs := envFixture(t)
	var p core.Product
	e.Store.Get("product", d.ProductID, &p)
	p.DemandEnvironment.RestoreBeforeChecks = true
	e.Store.Put("product", p.ID, p)
	ctx := context.Background()
	for i := 0; i < 4 && d.Stage != core.Review && d.Status != "failed"; i++ {
		if exists(envDataDir(e.Root, d.ID)) {
			envWrite(t, e, d.ID)
		}
		if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(d.Stage, err)
		}
	}
	text := envEventText(t, e, d.ID, "environment_restored")
	if !strings.Contains(text, "antes das verificações oficiais") || len(envs.discards) == 0 {
		t.Fatal("no restore before the checks:", text, d.Stage)
	}
	restores := 0
	runs, _ := e.Store.Runs(d.ID)
	for _, r := range runs {
		if r.Environment != nil {
			restores += r.Environment.ChecksRestores
		}
	}
	if restores == 0 {
		t.Fatal("the runs do not count the restores before the checks")
	}
	// The prompts say it: every stage, the option; a stage after a restore, that the data went back.
	if !strings.Contains(seen.prompts[core.Analysis], "antes de cada rodada das verificações oficiais") || strings.Contains(seen.prompts[core.Analysis], "pela última vez") {
		t.Fatal(seen.prompts[core.Analysis])
	}
	if p := seen.prompts[core.Testing]; !strings.Contains(p, "pela última vez") || !strings.Contains(p, "antes das verificações oficiais (opção do produto)") {
		t.Fatal(p)
	}
	// Off by default: the products that do not ask for it are not restored (the tests of 5a).
}

// A restore stopped by a fall of the controller in the middle of its swap: (a) between the two renames,
// the sweep gives the data back, and a stage that comes before the sweep creates the environment again
// from the reference; (b) after the swap, the old copy is garbage, and the next restore works without
// waiting for the sweep; (c) a copy beside the data, alone, goes.
func TestDemandEnvSwapStoppedInTheMiddle(t *testing.T) {
	e, d, _, _, envs := envFixture(t)
	ctx := context.Background()
	u, err := e.prepareEnv(ctx, *d, &core.Run{ID: core.ID()})
	if err != nil {
		t.Fatal(err)
	}
	u.release()
	data := envDataDir(e.Root, d.ID)
	written := envWrite(t, e, d.ID)
	// (a) data gone, ".velho" there, the record kept: the sweep renames it back.
	if err := os.Rename(data, data+".velho"); err != nil {
		t.Fatal(err)
	}
	e.sweepEnvs(ctx, 0, time.Now())
	if !exists(written) || exists(data+".velho") {
		t.Fatal("the sweep did not give the data back")
	}
	// (a) again, with a stage before the sweep: created again from the reference; the sweep then
	// removes the old copy.
	os.Rename(data, data+".velho")
	r := &core.Run{ID: core.ID()}
	if u, err = e.prepareEnv(ctx, *d, r); err != nil {
		t.Fatal(err)
	}
	u.release()
	if r.Environment.Action != core.EnvRecreated || exists(written) || u.resetBy != core.EnvByRecreated {
		t.Fatalf("%+v %s", r.Environment, u.resetBy)
	}
	e.sweepEnvs(ctx, 0, time.Now())
	if exists(data+".velho") || !exists(filepath.Join(data, "dados", "registros.json")) {
		t.Fatal("the sweep did not remove the old copy, or took the data")
	}
	// (b) data and ".velho": the next restore removes the leftover and works.
	written = envWrite(t, e, d.ID)
	os.MkdirAll(filepath.Join(data+".velho", "dados"), 0o755)
	os.WriteFile(filepath.Join(data+".velho", "dados", "antigo.txt"), []byte("x"), 0o644)
	p, spec := e.envSpec(*d)
	ref, _ := e.envReference(p, *spec)
	rec := envRecord(t, e, d.ID)
	run, _ := envRunSpec(rec.Name, *d, *spec, ref, nil, rec, data)
	if _, err := e.envRestoreLocked(ctx, envs, *d, &rec, *spec, ref, run, core.EnvByPerson, "por Ana", false); err != nil {
		t.Fatal("a leftover of a swap made the restore fail:", err)
	}
	if exists(written) || exists(data+".velho") || exists(data+".novo") || !exists(filepath.Join(data, "dados", "registros.json")) {
		t.Fatal("the restore did not end clean")
	}
	// (b) by the sweep: the old copy beside the data goes, the data stay.
	os.MkdirAll(data+".velho", 0o755)
	e.sweepEnvs(ctx, 0, time.Now())
	if exists(data+".velho") || !exists(filepath.Join(data, "dados", "registros.json")) {
		t.Fatal("the sweep kept the old copy, or took the data")
	}
	// (c) a copy beside the data, alone: it goes.
	os.MkdirAll(filepath.Join(data+".novo", "dados"), 0o755)
	e.sweepEnvs(ctx, 0, time.Now())
	if exists(data+".novo") || !exists(filepath.Join(data, "dados", "registros.json")) {
		t.Fatal("the sweep kept the copy beside the data")
	}
}

// The shutdown of the controller interrupts the operations a person asked: a restore in the middle of
// its copy leaves the data as they were; one whose swap ended says so; a restart says the data stayed.
// New ones are refused.
func TestDemandEnvPersonOpsEndWithTheController(t *testing.T) {
	e, d, _, _, envs := envFixture(t)
	ctx := context.Background()
	u, err := e.prepareEnv(ctx, *d, &core.Run{ID: core.ID()})
	if err != nil {
		t.Fatal(err)
	}
	u.release()
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	data := envDataDir(e.Root, d.ID)
	written := envWrite(t, e, d.ID)
	revision := envRecord(t, e, d.ID).Revision
	// A restore waiting for the copy (the slot of the copies is taken): the shutdown cancels it.
	e.envCopySlot() <- struct{}{}
	if err := e.RestoreEnv(d.ID, "Ana", core.ViaScreen); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for e.envRepairOf(d.ID) == "" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	e.mu.Lock()
	for _, cancel := range e.envOps {
		cancel()
	}
	e.mu.Unlock()
	e.wg.Wait()
	<-e.envCopySlot()
	text := envEventText(t, e, d.ID, "environment_repair")
	if !exists(written) || exists(data+".novo") || envRecord(t, e, d.ID).Revision != revision || len(envs.discards) != 0 {
		t.Fatal("an interrupted copy changed the data")
	}
	if !strings.Contains(text, "interrompido pelo encerramento do controlador antes do fim da cópia") || !strings.Contains(text, "ficaram como estavam") {
		t.Fatal(text)
	}
	// A restore whose swap ended and whose service is starting: the swap stays, and the event says so.
	block, called := make(chan struct{}), make(chan struct{}, 4)
	envs.mu.Lock()
	envs.blockUp, envs.upCalled = block, called
	envs.mu.Unlock()
	if err := e.RestoreEnv(d.ID, "Bia", core.ViaScreen); err != nil {
		t.Fatal(err)
	}
	<-called
	e.mu.Lock()
	for _, cancel := range e.envOps {
		cancel()
	}
	e.mu.Unlock()
	e.wg.Wait()
	rec := envRecord(t, e, d.ID)
	if exists(written) || exists(data+".novo") || exists(data+".velho") || rec.State != core.EnvStopped || rec.ResetBy != core.EnvByPerson {
		t.Fatalf("%+v", rec)
	}
	if text := envEventText(t, e, d.ID, "environment_repair"); !strings.Contains(text, "depois da cópia da referência: a troca dos dados terminou") {
		t.Fatal(text)
	}
	// A restart starting the service: the shutdown of the engine interrupts it, and new ones are refused.
	envs.mu.Lock()
	envs.running[rec.Name] = true
	envs.mu.Unlock()
	rec.State = core.EnvRunning
	e.Store.Put(core.DemandEnvKind, d.ID, rec)
	written = envWrite(t, e, d.ID)
	if err := e.RestartEnv(d.ID, "Caio", core.ViaScreen); err != nil {
		t.Fatal(err)
	}
	<-called
	done := make(chan struct{})
	go func() { e.shutdown(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the shutdown waited for the restart")
	}
	if text := envEventText(t, e, d.ID, "environment_repair"); !strings.Contains(text, "O pedido de Caio para reiniciar o ambiente da demanda foi interrompido pelo encerramento do controlador: os dados ficaram como estavam") || !exists(written) {
		t.Fatal(text)
	}
	if rec = envRecord(t, e, d.ID); rec.State != core.EnvStopped {
		t.Fatal("an interrupted restart left the record running")
	}
	if err := e.RestoreEnv(d.ID, "Ana", core.ViaScreen); err == nil || !strings.Contains(err.Error(), "encerrando") {
		t.Fatal("a request accepted after the shutdown", err)
	}
	close(block)
}

// The controller cannot run the check of the environment again (the container of the check is not
// created): the ladder stops after the restart, without a restore, the data stay, the event says so and
// the waits of decision 86 follow.
func TestDemandEnvLadderStopsWhenTheCheckCannotRun(t *testing.T) {
	e, d, a, seen, envs := envFixture(t)
	run := &envCheckRunner{envSeen: seen, unrun: true}
	e.Runner = run
	var p core.Product
	e.Store.Get("product", d.ProductID, &p)
	p.EnvironmentCheck = "conferir-base"
	e.Store.Put("product", p.ID, p)
	ctx := context.Background()
	if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	written := envWrite(t, e, d.ID)
	run.down = 1
	err := e.Step(ctx, d, stageAgent(a, d.Stage))
	var repaired *envRepairedError
	if errors.As(err, &repaired) || run.checks != 1 {
		t.Fatal("repaired without a result of the check", err, run.checks)
	}
	last := lastRun(t, e, d)
	if last.Environment == nil || last.Environment.Repaired || len(last.Environment.Repair) != 1 || last.Environment.Repair[0].Kind != core.EnvOpRestart || len(envs.discards) != 0 {
		t.Fatalf("%+v", last.Environment)
	}
	if !exists(written) {
		t.Fatal("the data of the demand were lost without a result of the check")
	}
	text := envEventText(t, e, d.ID, "environment_repair")
	if !strings.Contains(text, "o reinício foi feito, mas a conferência do ambiente não pôde ser refeita pelo controlador") || !strings.Contains(text, "os dados da demanda foram mantidos") || strings.Contains(text, "restauração resolveu") {
		t.Fatal(text)
	}
	if !e.environmentDown(d, err) || d.EnvironmentWait == nil {
		t.Fatal("the waits of decision 86 do not follow")
	}
}

// After a ladder in the preparation, the event of the start says what the environment came up with.
func TestDemandEnvStartedAfterARepairSaysWithWhichData(t *testing.T) {
	e, d, _, _, envs := envFixture(t)
	ctx := context.Background()
	u, err := e.prepareEnv(ctx, *d, &core.Run{ID: core.ID()})
	if err != nil {
		t.Fatal(err)
	}
	u.release()
	envs.upFails = 2
	if u, err = e.prepareEnv(ctx, *d, &core.Run{ID: core.ID()}); err != nil {
		t.Fatal(err)
	}
	u.release()
	text := envEventText(t, e, d.ID, "environment_started")
	if !strings.Contains(text, "pronto depois do reparo do controlador, com os dados da referência") || strings.Contains(text, "com os dados que tinha") || !strings.Contains(text, "no total") {
		t.Fatal(text)
	}
	d.Iteration++
	envs.upFails = 1
	if u, err = e.prepareEnv(ctx, *d, &core.Run{ID: core.ID()}); err != nil {
		t.Fatal(err)
	}
	u.release()
	if text = envEventText(t, e, d.ID, "environment_started"); !strings.Contains(text, "(reinício), com os dados que tinha") {
		t.Fatal(text)
	}
}

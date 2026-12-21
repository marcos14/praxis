package engine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

// The environment of data of the demands (decision 101) with real containers: a small service of data
// in node, in the image of the tests, created from the reference for two demands at once.

const envServer = `import http from 'node:http';
import fs from 'node:fs';
const file = '/dados/registros.json';
http.createServer((req, res) => {
  const u = new URL(req.url, 'http://servico');
  if (u.pathname === '/pronto') { res.end('ok'); return; }
  if (u.pathname === '/valor') {
    if (req.method === 'POST') fs.writeFileSync(file, JSON.stringify({valor: u.searchParams.get('v')}));
    res.end(JSON.parse(fs.readFileSync(file, 'utf8')).valor);
    return;
  }
  res.statusCode = 404; res.end();
}).listen(8080);
`

// envValue writes (post) or reads the value of the service by DADOS_URL and fails when it is not want.
const envValue = `const [op, want] = process.argv.slice(2);
const url = process.env.DADOS_URL + 'valor' + (op === 'post' ? '?v=' + want : '');
const r = await fetch(url, {method: op === 'post' ? 'POST' : 'GET', signal: AbortSignal.timeout(5000)});
const t = await r.text();
if (t !== want) { console.error('valor', t, 'esperado', want); process.exit(1); }
`

// envReach fails when the address of another environment answers.
const envReach = `fetch('http://' + process.argv[2] + ':8080/pronto', {signal: AbortSignal.timeout(3000)}).then(() => { console.error('alcançou'); process.exit(1); }, () => process.exit(0));
`

func dockerEnvFixture(t *testing.T) (*Engine, *core.Demand, core.Agent, *runner.Docker, string) {
	t.Helper()
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	e, d, a, _, _ := fixture(t)
	docker := &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
	e.Runner, e.EnvPool = docker, "10.231.248.0/24"
	t.Cleanup(func() { dockerEnvCleanup(docker.Instance) })
	var p core.Product
	e.Store.Get("product", d.ProductID, &p)
	p.DemandEnvironment = &core.DemandEnvSpec{Enabled: true, Image: "praxis-runner:test", Command: []string{"node", "/servico/servidor.mjs"}, Port: 8080, Mounts: []core.EnvMount{{From: "dados", To: "/dados", Mode: core.EnvCopy}, {From: "servico", To: "/servico", Mode: core.EnvShared}}, ReadyCommand: `node -e 'fetch("http://127.0.0.1:8080/pronto").then(r=>process.exit(r.ok?0:1),()=>process.exit(1))'`, ReadySeconds: 60, Variables: map[string]string{"DADOS_URL": "http://{host}:{porta}/"}, MemoryMB: 256, CPUs: 1}
	if err := core.ValidateProduct(&p); err != nil {
		t.Fatal(err)
	}
	e.Store.Put("product", p.ID, p)
	ref := EnvReferenceDir(e.Root, p)
	os.MkdirAll(filepath.Join(ref, "dados"), 0o750)
	os.MkdirAll(filepath.Join(ref, "servico"), 0o755)
	os.WriteFile(filepath.Join(ref, "dados", "registros.json"), []byte(`{"valor":"referencia"}`), 0o640)
	os.WriteFile(filepath.Join(ref, "servico", "servidor.mjs"), []byte(envServer), 0o644)
	// The service runs with the user of its image: the data of the reference are its.
	for _, f := range []string{filepath.Join(ref, "dados"), filepath.Join(ref, "dados", "registros.json")} {
		if err := os.Lchown(f, 1000, 1000); err != nil {
			t.Fatal(err)
		}
	}
	return e, d, a, docker, envWork(e.Root)
}

// envWork is the workspace of the checks of the test, with its scripts; Recover discards it.
func envWork(root string) string {
	work := filepath.Join(root, "runs", "envcheck", "workspace")
	os.MkdirAll(work, 0o755)
	os.WriteFile(filepath.Join(work, "valor.mjs"), []byte(envValue), 0o644)
	os.WriteFile(filepath.Join(work, "alcance.mjs"), []byte(envReach), 0o644)
	return work
}

func dockerEnvCleanup(instance string) {
	for _, kind := range [][]string{{"ps", "-aq"}, {"network", "ls", "-q"}} {
		out, _ := exec.Command("docker", append(kind, "--filter", "label=praxis.instance="+instance)...).Output()
		for _, id := range strings.Fields(string(out)) {
			if kind[0] == "ps" {
				exec.Command("docker", "rm", "-f", id).Run()
			} else {
				exec.Command("docker", "network", "rm", id).Run()
			}
		}
	}
}

// dockerLeftover makes by hand a network and a service with the name of the environment of the demand,
// as an earlier generation would leave them.
func dockerLeftover(t *testing.T, docker *runner.Docker, demand, subnet, folder string) {
	t.Helper()
	name := docker.EnvName(demand)
	label := "praxis.instance=" + docker.Instance
	if out, err := exec.Command("docker", "network", "create", "--internal", "--subnet", subnet, "--label", label, name).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	if out, err := exec.Command("docker", "run", "-d", "--name", name, "--network", name, "--label", label, "--mount", "type=bind,source="+folder+",target=/dados", "--entrypoint", "node", "praxis-runner:test", "-e", "setInterval(()=>{},1e9)").CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
}

func dockerExists(kind, name string) (bool, bool) {
	format := "{{.Name}}"
	if kind == "container" {
		format = "{{.State.Running}}"
	}
	out, err := exec.Command("docker", kind, "inspect", "--format", format, name).Output()
	return err == nil, strings.TrimSpace(string(out)) == "true"
}

// envCheck runs a check of the product in the environment of u.
func envCheck(t *testing.T, e *Engine, d core.Demand, u *envUse, work, command string) error {
	t.Helper()
	ctx := u.attach(runner.WithTestEnv(context.Background(), runner.TestEnv{}))
	_, err := e.Runner.Check(ctx, d, work, core.Check{Name: "ambiente", Kind: "unit", Command: command, TimeoutSeconds: 60}, nil)
	return err
}

func TestDockerDemandEnvironment(t *testing.T) {
	e, d, a, docker, work := dockerEnvFixture(t)
	ctx := context.Background()
	other := *d
	other.ID, other.Title = core.ID(), "Outra demanda"
	e.Store.Put("demand", other.ID, other)
	// A leftover of the name of the other demand, without a record: a network of another subnet and a
	// service on an old folder. It goes before the copy, and the new copy is the one mounted.
	old := filepath.Join(e.Root, "runs", "velho", "dados")
	os.MkdirAll(old, 0o755)
	os.WriteFile(filepath.Join(old, "registros.json"), []byte(`{"valor":"velho"}`), 0o644)
	dockerLeftover(t, docker, other.ID, "10.231.249.0/28", old)
	// Two demands at once: one copy at a time, each with its network and its address.
	uses, errs := make([]*envUse, 2), make([]error, 2)
	runs := []*core.Run{{ID: core.ID()}, {ID: core.ID()}}
	var wg sync.WaitGroup
	start := time.Now()
	for i, x := range []core.Demand{*d, other} {
		wg.Add(1)
		go func(i int, x core.Demand) {
			defer wg.Done()
			uses[i], errs[i] = e.prepareEnv(ctx, x, runs[i])
		}(i, x)
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Fatal(errs)
	}
	t.Logf("dois ambientes criados juntos em %s: %d ms e %d ms até o serviço pronto (cópia %d ms e %d ms)", time.Since(start).Round(time.Millisecond), runs[0].Environment.MS, runs[1].Environment.MS, runs[0].Environment.CopyMS, runs[1].Environment.CopyMS)
	a1, b1 := uses[0], uses[1]
	if a1.ip == b1.ip || a1.name == b1.name {
		t.Fatal("the two demands share the environment", a1.ip, b1.ip)
	}
	if !strings.HasPrefix(b1.ip, "10.231.248.") || runs[1].Environment.Action != core.EnvCreated {
		t.Fatal("the leftover decided the address", b1.ip, runs[1].Environment)
	}
	// The copy keeps the owner and the mode of the reference.
	copied, err := os.Stat(filepath.Join(envDataDir(e.Root, d.ID), "dados", "registros.json"))
	if err != nil || copied.Mode().Perm() != 0o640 || copied.Sys().(*syscall.Stat_t).Uid != 1000 {
		t.Fatal("copy without the owner or the mode of the reference", err)
	}
	// What one demand writes the other does not see.
	steps := []struct {
		u       *envUse
		d       core.Demand
		command string
	}{
		{a1, *d, "node valor.mjs get referencia"},
		{a1, *d, "node valor.mjs post A"},
		{b1, other, "node valor.mjs get referencia"},
		{b1, other, "node valor.mjs post B"},
		{a1, *d, "node valor.mjs get A"},
		{a1, *d, "node alcance.mjs " + b1.ip},
		{b1, other, "node alcance.mjs " + a1.ip},
	}
	for _, s := range steps {
		if err := envCheck(t, e, s.d, s.u, work, s.command); err != nil {
			t.Fatal(s.command, err)
		}
	}
	a1.release()
	b1.release()
	// A stage of the demand reaches its environment by the variables, before its agent (the check of
	// the environment of decision 86 runs in the stage container).
	var p core.Product
	e.Store.Get("product", d.ProductID, &p)
	p.EnvironmentCheck = `node -e 'fetch(process.env.DADOS_URL+"valor").then(r=>r.text()).then(t=>process.exit(t==="A"?0:1),()=>process.exit(1))'`
	e.Store.Put("product", p.ID, p)
	if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal("stage without its environment", err)
	}
	if !strings.Contains(e.lastStageRunText(d.ID), core.EnvKept) {
		t.Fatal("the stage did not find the environment up")
	}
	// The controller restarts with the environment up: Recover keeps the container, the network and the
	// data; the next stage finds them.
	if err := e.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if exists, running := dockerExists("container", a1.name); !exists || !running {
		t.Fatal("Recover removed the environment of a demand")
	}
	work = envWork(e.Root)
	restarted := New(e.Store, e.Vault, e.Git, docker, e.Publisher, e.Root)
	restarted.EnvPool = e.EnvPool
	r := &core.Run{ID: core.ID()}
	again, err := restarted.prepareEnv(ctx, *d, r)
	if err != nil || r.Environment.Action != core.EnvKept || again.ip != a1.ip {
		t.Fatal("after the restart", err, r.Environment, again)
	}
	if err := envCheck(t, restarted, *d, again, work, "node valor.mjs get A"); err != nil {
		t.Fatal("data lost with the restart", err)
	}
	again.release()
	// The network of the other demand comes back with another subnet (a store restored from a backup,
	// for one): network and service are made again at the address of the record, with the data.
	exec.Command("docker", "rm", "-f", b1.name).Run()
	exec.Command("docker", "network", "rm", b1.name).Run()
	if out, err := exec.Command("docker", "network", "create", "--internal", "--subnet", "10.231.250.0/28", "--label", "praxis.instance="+docker.Instance, b1.name).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	r = &core.Run{ID: core.ID()}
	b2, err := restarted.prepareEnv(ctx, other, r)
	if err != nil || r.Environment.Action != core.EnvStarted || b2.ip != b1.ip {
		t.Fatal("network of another subnet", err, r.Environment)
	}
	if err := envCheck(t, restarted, other, b2, work, "node valor.mjs get B"); err != nil {
		t.Fatal("data lost with the network made again", err)
	}
	b2.release()
	// The demand ends: the service stops at once and goes, with its network and its folder, after the time.
	d.Status, d.PRURL = "pr_open", "https://forge.test/pr/1"
	e.Store.Put("demand", d.ID, d)
	restarted.mu.Lock()
	restarted.envLeft(*d)
	restarted.mu.Unlock()
	restarted.wg.Wait()
	if _, running := dockerExists("container", a1.name); running {
		t.Fatal("service of an ended demand still up")
	}
	restarted.sweepEnvs(ctx, 0, time.Now().Add(73*time.Hour))
	if exists, _ := dockerExists("container", a1.name); exists {
		t.Fatal("container left behind")
	}
	if exists, _ := dockerExists("network", a1.name); exists {
		t.Fatal("network left behind")
	}
	if _, err := os.Stat(envDataDir(e.Root, d.ID)); !os.IsNotExist(err) {
		t.Fatal("folder left behind")
	}
	// The other demand, still in the queue, kept its environment.
	if exists, running := dockerExists("container", b1.name); !exists || !running {
		t.Fatal("the sweep touched the environment of a demand in the queue")
	}
}

func TestDockerDemandEnvironmentIncompleteReferenceIsConfiguration(t *testing.T) {
	e, d, a, docker, _ := dockerEnvFixture(t)
	ref := EnvReferenceDir(e.Root, e.currentProduct(*d))
	os.RemoveAll(filepath.Join(ref, "servico"))
	err := e.Step(context.Background(), d, stageAgent(a, d.Stage))
	var cfg *envConfigError
	if !errors.As(err, &cfg) || !strings.Contains(err.Error(), "falta servico") {
		t.Fatal(err)
	}
	if exists, _ := dockerExists("container", docker.EnvName(d.ID)); exists {
		t.Fatal("a service was created from an incomplete reference")
	}
	if exists, _ := dockerExists("network", docker.EnvName(d.ID)); exists {
		t.Fatal("a network was created from an incomplete reference")
	}
	before := d.ExecutionBudget
	if !e.recoverStage(d, err, before) || d.Recovery.Stop == nil || d.Recovery.Stop.Class != core.RecoverEnvConfig || !strings.Contains(d.Error, "falta servico") {
		t.Fatal("not stopped as configuration for whoever administers", d.Error)
	}
}

// lastStageRunText is the environment of the latest run of the demand, as JSON, for the checks.
func (e *Engine) lastStageRunText(id string) string {
	runs, _ := e.Store.Runs(id)
	var last core.Run
	for _, r := range runs {
		if r.StartedAt > last.StartedAt {
			last = r
		}
	}
	return core.JSON(last.Environment)
}

// envServerStrict is the service of data that does not come up on a broken file: it reads its data when
// it starts and on each readiness question, and has no handler of the stop signal.
const envServerStrict = `import http from 'node:http';
import fs from 'node:fs';
const file = '/dados/registros.json';
const valid = () => { try { JSON.parse(fs.readFileSync(file, 'utf8')); return true; } catch { return false; } };
if (!valid()) { console.error('dados corrompidos'); process.exit(1); }
http.createServer((req, res) => {
  const u = new URL(req.url, 'http://servico');
  if (u.pathname === '/pronto') { res.statusCode = valid() ? 200 : 500; res.end(); return; }
  if (u.pathname === '/valor') {
    if (req.method === 'POST') fs.writeFileSync(file, JSON.stringify({valor: u.searchParams.get('v')}));
    res.end(JSON.parse(fs.readFileSync(file, 'utf8')).valor);
    return;
  }
  res.statusCode = 404; res.end();
}).listen(8080);
`

// Restart and restore with real containers (decision 102): a service that does not end on the stop
// signal is killed after the time of the product and the event says so; with the init of Docker it
// ends at once; a service whose data broke does not come up after the restart of the ladder and comes
// up after the restore, at the same address, with the data of the reference and their owner.
func TestDockerDemandEnvironmentRestartAndRestore(t *testing.T) {
	e, d, _, docker, work := dockerEnvFixture(t)
	ctx := context.Background()
	var p core.Product
	e.Store.Get("product", d.ProductID, &p)
	off := false
	p.DemandEnvironment.Init, p.DemandEnvironment.StopSeconds, p.DemandEnvironment.ReadySeconds = &off, 3, 8
	p.DemandEnvironment.ReadyCommand = `node -e 'fetch("http://127.0.0.1:8080/pronto").then(r=>process.exit(r.ok?0:1),()=>process.exit(1))'`
	e.Store.Put("product", p.ID, p)
	ref := EnvReferenceDir(e.Root, p)
	os.WriteFile(filepath.Join(ref, "servico", "servidor.mjs"), []byte(envServerStrict), 0o644)
	u, err := e.prepareEnv(ctx, *d, &core.Run{ID: core.ID()})
	if err != nil {
		t.Fatal(err)
	}
	ip := u.ip
	if err := envCheck(t, e, *d, u, work, "node valor.mjs post A"); err != nil {
		t.Fatal(err)
	}
	u.release()
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	// A person restarts it: no handler of the stop signal and no init, so it is killed after 3 s.
	start := time.Now()
	if err := e.RestartEnv(d.ID, "Ana", core.ViaScreen); err != nil {
		t.Fatal(err)
	}
	e.wg.Wait()
	rec := envRecord(t, e, d.ID)
	if rec.LastStop == nil || !rec.LastStop.Forced || rec.LastStop.Exit != 137 || !strings.Contains(envEventText(t, e, d.ID, "environment_restarted"), "à força") {
		t.Fatalf("%+v", rec.LastStop)
	}
	t.Logf("reinício com parada forçada em %s (prazo 3 s)", time.Since(start).Round(time.Millisecond))
	// The data break: the restart of the ladder does not bring the service back, the restore does.
	file := filepath.Join(envDataDir(e.Root, d.ID), "dados", "registros.json")
	if err := os.WriteFile(file, []byte("{quebrado"), 0o640); err != nil {
		t.Fatal(err)
	}
	d.Iteration = 2
	r := &core.Run{ID: core.ID()}
	start = time.Now()
	u, err = e.prepareEnv(ctx, *d, r)
	if err != nil {
		t.Fatal("not repaired", err)
	}
	t.Logf("escada com reinício que não resolve e restauração que resolve: %s", time.Since(start).Round(time.Millisecond))
	if !r.Environment.Repaired || len(r.Environment.Repair) != 2 || r.Environment.Repair[0].OK || !r.Environment.Repair[1].OK || u.ip != ip {
		t.Fatalf("%+v %s", r.Environment, u.ip)
	}
	if err := envCheck(t, e, *d, u, work, "node valor.mjs get referencia"); err != nil {
		t.Fatal("the restore did not bring the data of the reference", err)
	}
	u.release()
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0o640 || info.Sys().(*syscall.Stat_t).Uid != 1000 {
		t.Fatal("restore without the owner of the reference", err)
	}
	// With the init of Docker the same service ends on the stop signal.
	on := true
	p.DemandEnvironment.Init = &on
	e.Store.Put("product", p.ID, p)
	if err := e.RestoreEnv(d.ID, "Ana", core.ViaScreen); err != nil {
		t.Fatal(err)
	}
	e.wg.Wait()
	if out, _ := exec.Command("docker", "inspect", "--format", "{{.HostConfig.Init}}", docker.EnvName(d.ID)).Output(); strings.TrimSpace(string(out)) != "true" {
		t.Fatal("restore did not create the service again with the init", string(out))
	}
	if err := e.RestartEnv(d.ID, "Ana", core.ViaScreen); err != nil {
		t.Fatal(err)
	}
	e.wg.Wait()
	rec = envRecord(t, e, d.ID)
	if rec.LastStop == nil || rec.LastStop.Forced || rec.IP != ip || rec.State != core.EnvRunning {
		t.Fatalf("%+v", rec.LastStop)
	}
	t.Logf("parada com init: código %d em %d ms", rec.LastStop.Exit, rec.LastStop.MS)
}

// envServerLock is the service of data with a lock that only the check of the environment sees: after
// /travar, /valor answers 503 until the service starts again; /pronto still answers.
const envServerLock = `import http from 'node:http';
import fs from 'node:fs';
const file = '/dados/registros.json';
let locked = false;
http.createServer((req, res) => {
  const u = new URL(req.url, 'http://servico');
  if (u.pathname === '/pronto') { res.end('ok'); return; }
  if (u.pathname === '/travar') { locked = true; res.end('ok'); return; }
  if (u.pathname === '/valor') {
    if (locked) { res.statusCode = 503; res.end(); return; }
    if (req.method === 'POST') fs.writeFileSync(file, JSON.stringify({valor: u.searchParams.get('v')}));
    res.end(JSON.parse(fs.readFileSync(file, 'utf8')).valor);
    return;
  }
  res.statusCode = 404; res.end();
}).listen(8080);
`

// The ladder by the check of the environment with real containers (decision 102): the check of the
// product reads the data by the service in the machine of the stage. A lock that only the check sees is
// repaired by the restart, with the data kept; data marked as broken are repaired by the restore, and
// the check run again by the controller, on a copy of the code of the demand in the real executor,
// passes; the demand goes back to the queue at once each time.
func TestDockerDemandEnvironmentRepairByTheCheck(t *testing.T) {
	e, d, a, _, work := dockerEnvFixture(t)
	ctx := context.Background()
	var p core.Product
	e.Store.Get("product", d.ProductID, &p)
	p.DemandEnvironment.ReadySeconds = 15
	p.EnvironmentCheck = `node -e 'fetch(process.env.DADOS_URL+"valor",{signal:AbortSignal.timeout(5000)}).then(r=>r.ok?r.text():Promise.reject(r.status)).then(t=>process.exit(t==="quebrado"?1:0),()=>process.exit(1))'`
	e.Store.Put("product", p.ID, p)
	os.WriteFile(filepath.Join(EnvReferenceDir(e.Root, p), "servico", "servidor.mjs"), []byte(envServerLock), 0o644)
	if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal("first stage", err)
	}
	inEnv := func(command string) {
		t.Helper()
		u, err := e.prepareEnv(ctx, *d, &core.Run{ID: core.ID()})
		if err != nil {
			t.Fatal(err)
		}
		defer u.release()
		if err := envCheck(t, e, *d, u, work, command); err != nil {
			t.Fatal(command, err)
		}
	}
	// (b) A lock only the check sees: the restart is enough, nothing is restored, the data stay.
	inEnv("node valor.mjs post A")
	inEnv(`node -e 'fetch(process.env.DADOS_URL+"travar").then(r=>process.exit(r.ok?0:1),()=>process.exit(1))'`)
	stage := d.Stage
	start := time.Now()
	err := e.Step(ctx, d, stageAgent(a, d.Stage))
	var repaired *envRepairedError
	if !errors.As(err, &repaired) {
		t.Fatal("not repaired by the restart", err, envEventText(t, e, d.ID, "environment_repair"))
	}
	t.Logf("conferência falhou na máquina da etapa; reinício resolveu em %s (etapa inteira)", time.Since(start).Round(time.Millisecond))
	last := lastRun(t, e, d)
	if last.Environment == nil || !last.Environment.Repaired || len(last.Environment.Repair) != 1 || last.Environment.Repair[0].Kind != core.EnvOpRestart || !last.Environment.Repair[0].OK {
		t.Fatalf("%+v", last.Environment)
	}
	if !e.environmentDown(d, err) || d.Status != "queued" || d.EnvironmentWait != nil || d.Stage != stage {
		t.Fatal("the demand is not back in the queue at once", d.Status, d.EnvironmentWait)
	}
	inEnv("node valor.mjs get A")
	// (a) Data marked as broken: the restart changes nothing, the restore repairs them, and the check run
	// again by the controller in the real executor passes.
	inEnv("node valor.mjs post quebrado")
	d.Status, d.Iteration = "running", d.Iteration+1
	start = time.Now()
	err = e.Step(ctx, d, stageAgent(a, d.Stage))
	if !errors.As(err, &repaired) {
		t.Fatal("not repaired by the restore", err, envEventText(t, e, d.ID, "environment_repair"))
	}
	t.Logf("conferência falhou na máquina da etapa; reinício não resolveu, restauração resolveu em %s (etapa inteira)", time.Since(start).Round(time.Millisecond))
	last = lastRun(t, e, d)
	if last.Environment == nil || !last.Environment.Repaired || len(last.Environment.Repair) != 2 || last.Environment.Repair[0].OK || last.Environment.Repair[1].Kind != core.EnvOpRestore || !last.Environment.Repair[1].OK {
		t.Fatalf("%+v", last.Environment)
	}
	if text := envEventText(t, e, d.ID, "environment_repair"); !strings.Contains(text, "a restauração resolveu") || strings.Contains(text, "não pôde ser refeita") {
		t.Fatal(text)
	}
	if !e.environmentDown(d, err) || d.Status != "queued" || d.EnvironmentWait != nil {
		t.Fatal("the demand is not back in the queue at once", d.Status, d.EnvironmentWait)
	}
	if entries, _ := os.ReadDir(filepath.Join(e.Root, "runs", last.ID)); len(entries) > 0 {
		for _, entry := range entries {
			if entry.Name() == "envcheck" {
				t.Fatal("the folder of the check of the controller was left")
			}
		}
	}
	// The stage starts again and goes on, with the data of the reference.
	d.Status = "running"
	if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal("the stage after the repair", err)
	}
	inEnv("node valor.mjs get referencia")
}

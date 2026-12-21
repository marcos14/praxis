package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/store"
)

// The environment of data of a demand (decision 101; core/demandenv.go, runner/demandenv.go). When the
// product adheres and the switch is on, the preparation of each stage makes sure the demand has its
// service of data: the first one copies the reference of the product (one copy at a time in the
// installation) and starts the service on an internal network of the demand; the next ones find it
// as it was left, started again if it was stopped. The stage and its official checks join that
// network. The service stops when the demand leaves the queue and is removed some time after its end,
// or after some days stopped; one that comes back gets a new one from the reference, with an event.
// The disk of all of them has a ceiling: a demand that would go over it waits before an agent is
// drawn, while the environments of demands that ended, and then the ones stopped the longest, are
// removed. Nothing here copies, waits for a service or calls Docker under the lock of the engine.

// envFolder is the folder of the environments under the data directory: referencias/<product>, the
// references the administrator keeps; demandas/<demand>, the copies; base/<run>, the temporary ones
// of a round on the base (decision 96).
const envFolder = "ambientes"

// envSweepEvery is how often the environments are swept (stopped, removed, orphans).
var envSweepEvery = 10 * time.Minute

// envSweepLimit bounds one sweep.
const envSweepLimit = 10 * time.Minute

// EnvReferenceDir is the reference folder of the environments of the demands of p.
func EnvReferenceDir(root string, p core.Product) string {
	name := p.Slug
	if name == "" {
		name = p.ID
	}
	return filepath.Join(root, envFolder, "referencias", name)
}

func envDataDir(root, demandID string) string {
	return filepath.Join(root, envFolder, "demandas", demandID)
}

func envBaseDir(root, runID string) string { return filepath.Join(root, envFolder, "base", runID) }

// envConfigError is an environment that cannot be created as the product registered it: what is missing,
// for whoever administers (class environment_config of decision 100: no re-entry by itself).
type envConfigError struct{ text string }

func (e *envConfigError) Error() string { return e.text }

// envDiskError is a demand whose new environment would go over the ceiling of disk: it waits, without
// spending an attempt, and goes on by itself when there is room.
type envDiskError struct{ text string }

func (e *envDiskError) Error() string { return e.text }
func (e *envDiskError) Unwrap() error { return runner.ErrNoResources }

// envService is what creates the environments: Envs, or the executor when it can.
func (e *Engine) envService() runner.EnvService {
	if e.Envs != nil {
		return e.Envs
	}
	if s, ok := e.Runner.(runner.EnvService); ok {
		return s
	}
	return nil
}

// envSpec is the registration of the environment of the demands of the product of d, as it is now, when
// the switch is on and the product adheres; nil otherwise. A demand in course of a product that adheres
// later gets its environment at its next stage.
func (e *Engine) envSpec(d core.Demand) (core.Product, *core.DemandEnvSpec) {
	p := e.currentProduct(d)
	if !e.settings().DemandEnvironmentsOn() || !p.DemandEnvOn() {
		return p, nil
	}
	s := *p.DemandEnvironment
	return p, &s
}

func (e *Engine) envLock(id string) *sync.Mutex {
	e.envMu.Lock()
	defer e.envMu.Unlock()
	if e.envLocks == nil {
		e.envLocks = map[string]*sync.Mutex{}
	}
	l := e.envLocks[id]
	if l == nil {
		l = &sync.Mutex{}
		e.envLocks[id] = l
	}
	return l
}

// envMark says that the environment name is in use until the function it returns runs: a sweep leaves it.
func (e *Engine) envMark(name string) func() {
	e.envMu.Lock()
	if e.envBusy == nil {
		e.envBusy = map[string]int{}
	}
	e.envBusy[name]++
	e.envMu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			e.envMu.Lock()
			if e.envBusy[name]--; e.envBusy[name] <= 0 {
				delete(e.envBusy, name)
			}
			e.envMu.Unlock()
		})
	}
}

func (e *Engine) envInUse(name string) bool {
	e.envMu.Lock()
	defer e.envMu.Unlock()
	return e.envBusy[name] > 0
}

// envReference is the reference of a product: its folder, the bytes of what is copied and the revision
// (the registration of the service and the paths, sizes, modes, owners and times of the reference).
type envReference struct {
	dir      string
	bytes    int64
	revision string
}

func (e *Engine) envReference(p core.Product, s core.DemandEnvSpec) (envReference, error) {
	ref := envReference{dir: EnvReferenceDir(e.Root, p)}
	rel, _ := filepath.Rel(e.Root, ref.dir)
	rel = filepath.ToSlash(rel)
	wanted := []string{}
	for _, m := range s.Mounts {
		wanted = append(wanted, m.From)
	}
	if info, err := os.Stat(ref.dir); err != nil || !info.IsDir() {
		return ref, &envConfigError{fmt.Sprintf("ambiente da demanda: a pasta de referência do produto não existe (%s, na pasta de dados do Praxis). Quem administra cria a pasta com %s e usa “Tentar de novo agora”.", rel, strings.Join(wanted, ", "))}
	}
	h := sha256.New()
	identity, _ := json.Marshal(struct {
		Image      string
		Command    []string
		Port       int
		Mounts     []core.EnvMount
		ServiceEnv []string
		Variables  map[string]string
	}{s.Image, s.Command, s.Port, s.Mounts, s.ServiceEnv, s.Variables})
	h.Write(identity)
	missing := []string{}
	for _, m := range s.Mounts {
		path := filepath.Join(ref.dir, filepath.FromSlash(m.From))
		info, err := os.Lstat(path)
		if err != nil || !(info.IsDir() || info.Mode().IsRegular()) {
			missing = append(missing, m.From)
			continue
		}
		n, print, err := runner.TreeBytes(path)
		if err != nil {
			missing = append(missing, m.From+" (ilegível: "+err.Error()+")")
			continue
		}
		if m.Mode == core.EnvCopy {
			ref.bytes += n
		}
		fmt.Fprintf(h, "%s\x00%s\n", m.From, print)
	}
	if len(missing) > 0 {
		return ref, &envConfigError{fmt.Sprintf("ambiente da demanda: a referência do produto (%s, na pasta de dados do Praxis) está incompleta: falta %s. Quem administra completa a referência e usa “Tentar de novo agora”.", rel, strings.Join(missing, ", "))}
	}
	ref.revision = hex.EncodeToString(h.Sum(nil))[:16]
	return ref, nil
}

// envSecret is the values of the variables of the service, from the vault.
func (e *Engine) envSecret(s core.DemandEnvSpec) (runner.TestEnv, error) {
	if len(s.ServiceEnv) == 0 {
		return nil, nil
	}
	values := map[string]string{}
	if s.ServiceEnvID != "" {
		raw, err := e.Vault.Get(s.ServiceEnvID)
		if err == nil {
			err = json.Unmarshal([]byte(raw), &values)
		}
		if err != nil {
			return nil, &envConfigError{"ambiente da demanda: os valores das variáveis do serviço estão ilegíveis no cofre; quem administra cadastra os valores de novo"}
		}
	}
	out := runner.TestEnv{}
	missing := []string{}
	for _, name := range s.ServiceEnv {
		if values[name] == "" {
			missing = append(missing, name)
			continue
		}
		out[name] = values[name]
	}
	if len(missing) > 0 {
		return nil, &envConfigError{"ambiente da demanda: falta o valor das variáveis do serviço " + strings.Join(missing, ", ") + " no cadastro do produto"}
	}
	return out, nil
}

// envUse is the environment of the demand a stage uses: the stage and its checks join its network and
// receive its variables. revision is the one of the reference the data were copied from; reference,
// the one of the reference now (the temporary environment of a round on the base is copied from it).
type envUse struct {
	name, ip            string
	vars                map[string]string
	revision, reference string
	// resetAt and resetBy are the last time the data went back to the reference, for the prompt.
	resetAt, resetBy string
	spec             core.DemandEnvSpec
	product          core.Product
	refDir           string
	refBytes         int64
	release          func()
}

type envUseKey struct{}

// override is the test environment of the product without the variables of the environment of the
// demand, which replace them.
func (u *envUse) override(env runner.TestEnv) runner.TestEnv {
	out := runner.TestEnv{}
	for name, value := range env {
		if _, replaced := u.vars[name]; !replaced {
			out[name] = value
		}
	}
	return out
}

func (u *envUse) attach(ctx context.Context) context.Context {
	return context.WithValue(runner.WithEnvVars(runner.WithEnvNetwork(ctx, u.name), u.vars), envUseKey{}, u)
}

func envUseFrom(ctx context.Context) *envUse {
	u, _ := ctx.Value(envUseKey{}).(*envUse)
	return u
}

// envRevision is the revision of the environment of the demand the keys of the checks and of the book
// depend on; "" without one, which keeps the keys as before.
func envRevision(ctx context.Context) string {
	if u := envUseFrom(ctx); u != nil {
		return u.revision
	}
	return ""
}

// envReferenceRevision is the revision of the reference the round on the base copies; "" without one.
func envReferenceRevision(ctx context.Context) string {
	if u := envUseFrom(ctx); u != nil {
		return u.reference
	}
	return ""
}

// prepareEnv makes sure d has its environment running and ready, before the agent of the stage r: nil
// when d has none. The caller calls release of the result when the stage ends.
func (e *Engine) prepareEnv(ctx context.Context, d core.Demand, r *core.Run) (*envUse, error) {
	p, spec := e.envSpec(d)
	if spec == nil {
		return nil, nil
	}
	svc := e.envService()
	if svc == nil {
		return nil, &envConfigError{"ambiente da demanda: o executor desta instalação não cria ambientes por demanda"}
	}
	lock := e.envLock(d.ID)
	lock.Lock()
	defer lock.Unlock()
	start := time.Now()
	ref, err := e.envReference(p, *spec)
	if err != nil {
		return nil, err
	}
	secret, err := e.envSecret(*spec)
	if err != nil {
		return nil, err
	}
	e.envMu.Lock()
	if e.envRefSize == nil {
		e.envRefSize = map[string]int64{}
	}
	e.envRefSize[p.ID] = ref.bytes
	e.envMu.Unlock()
	name := svc.EnvName(d.ID)
	release := e.envMark(name)
	done := false
	defer func() {
		if !done {
			release()
		}
	}()
	data := envDataDir(e.Root, d.ID)
	var rec core.DemandEnv
	found := e.Store.Get(core.DemandEnvKind, d.ID, &rec) == nil
	if found && rec.HasData() {
		if _, err := os.Stat(data); err != nil {
			// The copy is gone from the disk: the service goes too, and a new copy is made.
			svc.EnvRemove(ctx, name)
			rec.State, rec.RemovedAt, rec.RemovedWhy, rec.Bytes = core.EnvRemoved, core.Now(), "a cópia não estava mais no disco", 0
		}
	}
	action := core.EnvKept
	var copyMS, copied int64
	fresh := !found || !rec.HasData()
	if fresh {
		action = core.EnvCreated
		if found && rec.Generation > 0 {
			action = core.EnvRecreated
		}
		// A service or a network of the name without a copy of its own (an undo whose removal failed,
		// a store restored from a backup older than the environment) would keep the old folder mounted
		// or another subnet: it goes before the copy, and a removal that fails copies nothing.
		if err := svc.EnvRemove(ctx, name); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, &runner.InfrastructureError{Err: fmt.Errorf("ambiente da demanda: sobra de um ambiente anterior com o mesmo nome que não pôde ser removida: %w", err)}
		}
		if err := e.envDiskRoom(ref.bytes); err != nil {
			return nil, err
		}
		copyStart := time.Now()
		addrs, n, err := e.envCopyNew(ctx, svc, *spec, ref, data)
		if err != nil {
			return nil, err
		}
		copied, copyMS = n, time.Since(copyStart).Milliseconds()
		before := rec
		rec = core.DemandEnv{DemandID: d.ID, ProductID: d.ProductID, Name: name, Subnet: addrs.Subnet, IP: addrs.IP, Port: spec.Port, Revision: ref.revision, Bytes: n, State: core.EnvStopped, Generation: before.Generation + 1, CreatedAt: core.Now(), UsedAt: core.Now()}
		if action == core.EnvRecreated {
			// What the demand had written is gone: the prompt of the stage says so (decision 102).
			rec.ResetAt, rec.ResetBy = core.Now(), core.EnvByRecreated
		}
		err = e.Store.Put(core.DemandEnvKind, d.ID, rec)
		e.envReserve(addrs.Subnet, false)
		if err != nil {
			os.RemoveAll(data)
			return nil, err
		}
		defer func() {
			if done || ctx.Err() == nil {
				return
			}
			// Cancelled in the middle of the creation: nothing of it stays.
			cleanup, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			svc.EnvRemove(cleanup, name)
			os.RemoveAll(data)
			if before.Generation == 0 {
				e.Store.Delete(core.DemandEnvKind, d.ID)
			} else {
				_ = e.Store.Put(core.DemandEnvKind, d.ID, before)
			}
		}()
	}
	if !fresh {
		e.envReferenceSeen(d, &rec, ref)
	}
	run, err := envRunSpec(name, d, *spec, ref, secret, rec, data)
	if err != nil {
		return nil, err
	}
	var repair []core.EnvOp
	up, err := svc.EnvUp(ctx, run)
	if err != nil {
		if up.Created || up.Started {
			rec.State = core.EnvRunning
			_ = e.Store.Put(core.DemandEnvKind, d.ID, rec)
		}
		// The service of an environment the demand already had did not become ready: the ladder of
		// repair, before the agent (decision 102). A new copy that does not become ready is the
		// reference's: nothing to repair here, the waits of decision 86 follow.
		var down *runner.EnvironmentError
		if fresh || !errors.As(err, &down) || !down.Service || ctx.Err() != nil || rec.LadderFor == ladderKey(d) {
			return nil, err
		}
		repair, err = e.envLadderLocked(ctx, svc, d, &rec, *spec, ref, run, "o serviço não ficou pronto", nil)
		if err != nil {
			r.Environment = &core.RunEnvironment{Action: action, Generation: rec.Generation, Revision: rec.Revision, Repair: repair, MS: time.Since(start).Milliseconds()}
			return nil, err
		}
		up.Started = true
	}
	if action == core.EnvKept && (up.Created || up.Started) {
		action = core.EnvStarted
	}
	ms := time.Since(start).Milliseconds()
	rec.State, rec.UsedAt, rec.StoppedAt = core.EnvRunning, core.Now(), ""
	if fresh {
		rec.CreateMS = ms
	}
	if err := e.Store.Put(core.DemandEnvKind, d.ID, rec); err != nil {
		return nil, err
	}
	where := fmt.Sprintf("%s:%d", rec.IP, rec.Port)
	switch action {
	case core.EnvCreated:
		e.Store.Event(d.ID, "environment_created", fmt.Sprintf("%s: ambiente da demanda criado da referência do produto (revisão %s): %s copiados em %s; serviço pronto em %s, em %s. Só esta demanda usa esse ambiente.", capitalStage(d.Stage), ref.revision, gbText(copied), secondsText(copyMS), secondsText(ms), where))
	case core.EnvRecreated:
		e.Store.Event(d.ID, "environment_recreated", fmt.Sprintf("%s: ambiente da demanda recriado da referência do produto (revisão %s), porque o anterior foi removido; os dados gravados nele se perderam. %s copiados em %s; serviço pronto em %s, em %s.", capitalStage(d.Stage), ref.revision, gbText(copied), secondsText(copyMS), secondsText(ms), where))
	case core.EnvStarted:
		switch {
		case envRestored(repair):
			e.Store.Event(d.ID, "environment_started", fmt.Sprintf("%s: ambiente da demanda pronto depois do reparo do controlador, com os dados da referência do produto (revisão %s; o que a demanda tinha gravado se perdeu), em %s no total.", capitalStage(d.Stage), rec.Revision, secondsText(ms)))
		case len(repair) > 0:
			e.Store.Event(d.ID, "environment_started", fmt.Sprintf("%s: ambiente da demanda pronto depois do reparo do controlador (reinício), com os dados que tinha, em %s no total.", capitalStage(d.Stage), secondsText(ms)))
		default:
			e.Store.Event(d.ID, "environment_started", fmt.Sprintf("%s: ambiente da demanda iniciado de novo, com os dados que tinha, em %s.", capitalStage(d.Stage), secondsText(ms)))
		}
	}
	r.Environment = &core.RunEnvironment{Action: action, MS: ms, CopyMS: copyMS, Bytes: copied, Generation: rec.Generation, Revision: rec.Revision, Repair: repair, Repaired: len(repair) > 0}
	done = true
	return &envUse{name: name, ip: rec.IP, vars: core.EnvVariables(*spec, rec.IP), revision: rec.Revision, reference: ref.revision, resetAt: rec.ResetAt, resetBy: rec.ResetBy, spec: *spec, product: p, refDir: ref.dir, refBytes: ref.bytes, release: release}, nil
}

// envCopyNew takes a free subnet and copies the reference to data: into data.novo, renamed at the end,
// one copy at a time in the installation. A copy that fails or is cancelled leaves nothing.
func (e *Engine) envCopyNew(ctx context.Context, svc runner.EnvService, s core.DemandEnvSpec, ref envReference, data string) (core.EnvAddresses, int64, error) {
	addrs, err := e.envAddresses(ctx, svc)
	if err != nil {
		return addrs, 0, err
	}
	n, err := e.envCopy(ctx, s, ref, data)
	if err != nil {
		e.envReserve(addrs.Subnet, false)
		return addrs, n, err
	}
	return addrs, n, nil
}

func (e *Engine) envCopy(ctx context.Context, s core.DemandEnvSpec, ref envReference, data string) (int64, error) {
	n, err := e.envCopyNovo(ctx, s, ref, data)
	if err != nil {
		return n, err
	}
	os.RemoveAll(data)
	if err := os.Rename(data+".novo", data); err != nil {
		os.RemoveAll(data + ".novo")
		return n, &runner.InfrastructureError{Err: fmt.Errorf("cópia da referência do ambiente da demanda: %w", err)}
	}
	return n, nil
}

// envCopyNovo copies the copied mounts of the reference into data.novo, one copy at a time in the
// installation, counted in the disk while it runs. A copy that fails or is cancelled leaves nothing;
// data itself is not touched.
func (e *Engine) envCopyNovo(ctx context.Context, s core.DemandEnvSpec, ref envReference, data string) (int64, error) {
	select {
	case e.envCopySlot() <- struct{}{}:
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	defer func() { <-e.envCopySlot() }()
	e.envCopyingAdd(ref.bytes)
	defer e.envCopyingAdd(-ref.bytes)
	tmp := data + ".novo"
	os.RemoveAll(tmp)
	var total int64
	err := func() error {
		if err := os.MkdirAll(tmp, 0o755); err != nil {
			return err
		}
		for _, m := range s.Mounts {
			if m.Mode != core.EnvCopy {
				continue
			}
			dst := filepath.Join(tmp, filepath.FromSlash(m.From))
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			n, err := runner.CopyTree(ctx, filepath.Join(ref.dir, filepath.FromSlash(m.From)), dst)
			total += n
			if err != nil {
				return err
			}
		}
		return nil
	}()
	if err != nil {
		os.RemoveAll(tmp)
		if ctx.Err() != nil {
			return total, ctx.Err()
		}
		return total, &runner.InfrastructureError{Err: fmt.Errorf("cópia da referência do ambiente da demanda: %w", err)}
	}
	return total, nil
}

func (e *Engine) envCopySlot() chan struct{} {
	e.envMu.Lock()
	defer e.envMu.Unlock()
	if e.envCopyCh == nil {
		e.envCopyCh = make(chan struct{}, 1)
	}
	return e.envCopyCh
}

func (e *Engine) envCopyingAdd(n int64) {
	e.envMu.Lock()
	e.envCopying += n
	e.envMu.Unlock()
}

// envAddresses takes the first /28 of the range that no network of the Docker host, no environment
// recorded and no creation in course uses.
func (e *Engine) envAddresses(ctx context.Context, svc runner.EnvService) (core.EnvAddresses, error) {
	used, err := svc.EnvSubnets(ctx)
	if err != nil {
		return core.EnvAddresses{}, &runner.InfrastructureError{Err: err}
	}
	recs, err := store.List[core.DemandEnv](e.Store, core.DemandEnvKind)
	if err != nil {
		return core.EnvAddresses{}, err
	}
	for _, r := range recs {
		if r.HasData() {
			used = append(used, r.Subnet)
		}
	}
	e.envMu.Lock()
	defer e.envMu.Unlock()
	for s := range e.envReserved {
		used = append(used, s)
	}
	pool := e.EnvPool
	if pool == "" {
		pool = core.DefaultEnvSubnets
	}
	addrs, err := core.EnvSubnet(pool, used)
	if err != nil {
		return addrs, &envConfigError{"ambiente da demanda: " + err.Error()}
	}
	if e.envReserved == nil {
		e.envReserved = map[string]bool{}
	}
	e.envReserved[addrs.Subnet] = true
	return addrs, nil
}

// envReserve keeps or frees a subnet taken by a creation in course.
func (e *Engine) envReserve(subnet string, keep bool) {
	e.envMu.Lock()
	defer e.envMu.Unlock()
	if keep {
		if e.envReserved == nil {
			e.envReserved = map[string]bool{}
		}
		e.envReserved[subnet] = true
		return
	}
	delete(e.envReserved, subnet)
}

// envUsed is the disk the environments take: the copies recorded and the ones in course.
func (e *Engine) envUsed(recs []core.DemandEnv) int64 {
	var used int64
	for _, r := range recs {
		if r.HasData() {
			used += r.Bytes
		}
	}
	e.envMu.Lock()
	used += e.envCopying
	e.envMu.Unlock()
	return used
}

// envDiskText is the wait for the disk of the environments, in words.
func envDiskText(used, need, max int64) string {
	return fmt.Sprintf("disco dos ambientes por demanda no teto: %s em uso de %s, e a cópia da referência precisa de %s. Os ambientes de demandas encerradas, e depois os parados há mais tempo, são removidos; a demanda segue sozinha quando houver folga, sem gastar agente", gbText(used), gbText(max), gbText(need))
}

// envDiskRoom says whether a new copy of need bytes fits under the ceiling; when it does not, the
// sweep frees what it can and the error makes the demand wait.
func (e *Engine) envDiskRoom(need int64) error {
	recs, err := store.List[core.DemandEnv](e.Store, core.DemandEnvKind)
	if err != nil {
		return err
	}
	max, used := e.settings().EnvironmentMax(), e.envUsed(recs)
	if used+need <= max {
		return nil
	}
	e.kickEnvSweep(need)
	return &envDiskError{envDiskText(used, need, max)}
}

// envDiskHold makes a queued demand that would need a new copy over the ceiling wait, before an agent
// is drawn (Tick). recs reads the records once per round. The caller holds mu.
func (e *Engine) envDiskHold(d core.Demand, p core.Product, set core.Settings, recs func() []core.DemandEnv) bool {
	if !set.DemandEnvironmentsOn() || !p.DemandEnvOn() || d.Stage == core.Publish || e.envService() == nil {
		e.envWaitEnd(d.ID)
		return false
	}
	all := recs()
	for _, r := range all {
		if r.DemandID == d.ID && r.HasData() {
			e.envWaitEnd(d.ID)
			return false
		}
	}
	e.envMu.Lock()
	need := e.envRefSize[p.ID]
	e.envMu.Unlock()
	max, used := set.EnvironmentMax(), e.envUsed(all)
	if used+need <= max {
		e.envWaitEnd(d.ID)
		return false
	}
	e.envWaitStart(d.ID, envDiskText(used, need, max))
	e.kickEnvSweep(need)
	return true
}

// envWaitStart records the wait for the disk of the environments: one event when it starts. Under mu.
func (e *Engine) envWaitStart(id, text string) {
	if e.envWaits == nil {
		e.envWaits = map[string]string{}
	}
	if _, waiting := e.envWaits[id]; !waiting {
		e.Store.Event(id, "environment_disk_wait", "Aguardando disco para o ambiente da demanda: "+text+".")
	}
	e.envWaits[id] = text
}

func (e *Engine) envWaitEnd(id string) { delete(e.envWaits, id) }

// envDiskWait handles a stage that did not start because its environment did not fit: back to the
// queue, waiting. The caller holds mu.
func (e *Engine) envDiskWait(d *core.Demand, err error) bool {
	var disk *envDiskError
	if !errors.As(err, &disk) {
		return false
	}
	d.Status, d.Error = "queued", ""
	e.envWaitStart(d.ID, disk.text)
	return true
}

// EnvWaits are the demands that wait for the disk of the environments, with the wait in words.
func (e *Engine) EnvWaits() map[string]string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]string{}
	for id, w := range e.envWaits {
		out[id] = w
	}
	return out
}

// envLeft stops, after its stage, the environment of a demand that left the queue: the data stay. The
// caller holds mu.
func (e *Engine) envLeft(d core.Demand) {
	if core.Contains([]string{"queued", "running", "waiting_agent"}, d.Status) {
		return
	}
	svc := e.envService()
	var rec core.DemandEnv
	if svc == nil || e.Store.Get(core.DemandEnvKind, d.ID, &rec) != nil || rec.State != core.EnvRunning {
		return
	}
	why := "a demanda saiu da fila (" + statusWord(d) + ")"
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		lock := e.envLock(d.ID)
		lock.Lock()
		defer lock.Unlock()
		if e.envInUse(svc.EnvName(d.ID)) {
			return
		}
		var current core.Demand
		if e.Store.Get("demand", d.ID, &current) == nil && core.Contains([]string{"queued", "running", "waiting_agent"}, current.Status) {
			return
		}
		e.envStopLocked(ctx, svc, d.ID, why)
	}()
}

func statusWord(d core.Demand) string {
	switch {
	case d.PRURL != "" || d.Status == "pr_open":
		return "PR/MR aberto"
	case d.Status == "cancelled":
		return "cancelada"
	case d.Status == core.Closed:
		return "encerrada"
	case d.Status == "paused":
		return "pausada"
	case d.Status == "failed":
		return "parada"
	}
	return "esperando uma pessoa"
}

// envStopLocked stops the service of the environment of id, keeping its data. The caller holds the
// lock of the environment.
func (e *Engine) envStopLocked(ctx context.Context, svc runner.EnvService, id, why string) {
	var rec core.DemandEnv
	if e.Store.Get(core.DemandEnvKind, id, &rec) != nil || rec.State != core.EnvRunning {
		return
	}
	stop, err := svc.EnvStop(ctx, rec.Name, e.envStopSeconds(id))
	if err != nil {
		slog.Warn("parada do ambiente da demanda", "demanda", id, "erro", err)
		return
	}
	rec.State, rec.StoppedAt = core.EnvStopped, core.Now()
	if n, _, err := runner.TreeBytes(envDataDir(e.Root, id)); err == nil {
		rec.Bytes = n
	}
	op := core.EnvOp{Kind: core.EnvOpStop, By: core.EnvByQueue, At: core.Now(), OK: true}
	if stop != nil {
		rec.LastStop, op.Forced, op.MS = stop, stop.Forced, stop.MS
	}
	rec.AddOp(op)
	if err := e.Store.Put(core.DemandEnvKind, id, rec); err != nil {
		return
	}
	e.Store.Event(id, "environment_stopped", "Ambiente da demanda parado: "+why+". "+stopText(stop, true))
}

// envRemoveLocked removes the service, the network and the data of the environment of rec. The caller
// holds the lock of the environment.
func (e *Engine) envRemoveLocked(ctx context.Context, svc runner.EnvService, rec core.DemandEnv, why string, forget bool) error {
	if err := svc.EnvRemove(ctx, rec.Name); err != nil {
		return err
	}
	data := envDataDir(e.Root, rec.DemandID)
	if err := os.RemoveAll(data + ".novo"); err != nil {
		return err
	}
	if err := os.RemoveAll(data); err != nil {
		return err
	}
	if forget {
		return e.Store.Delete(core.DemandEnvKind, rec.DemandID)
	}
	rec.State, rec.RemovedAt, rec.RemovedWhy, rec.Bytes, rec.StoppedAt = core.EnvRemoved, core.Now(), why, 0, ""
	if err := e.Store.Put(core.DemandEnvKind, rec.DemandID, rec); err != nil {
		return err
	}
	e.Store.Event(rec.DemandID, "environment_removed", "Ambiente da demanda removido: "+why+". Se a demanda voltar a uma etapa, um novo é criado da referência do produto.")
	return nil
}

// envTick sweeps the environments from time to time. The caller holds mu.
func (e *Engine) envTick(now time.Time) {
	if now.Sub(e.envSwept) < envSweepEvery {
		return
	}
	e.envSwept = now
	e.kickEnvSweep(0)
}

// kickEnvSweep starts a sweep, outside every lock, unless one runs: need is the bytes a waiting copy
// needs under the ceiling (0: none waits).
func (e *Engine) kickEnvSweep(need int64) {
	if e.envService() == nil {
		return
	}
	if _, err := os.Stat(filepath.Join(e.Root, envFolder)); err != nil {
		// No environment was ever created here: nothing to sweep, and no call to Docker.
		return
	}
	if !e.envSweeping.CompareAndSwap(false, true) {
		return
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer e.envSweeping.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), envSweepLimit)
		defer cancel()
		e.sweepEnvs(ctx, need, time.Now())
	}()
}

// inQueue says that d is in the queue or running: its environment stays up.
func inQueue(d core.Demand) bool {
	return core.Contains([]string{"queued", "running", "waiting_agent"}, d.Status)
}

// sweepEnvs stops the environments of the demands out of the queue, removes the ones of the demands
// that ended past the time, stopped past the time or gone, and the orphans (a container, a network or
// a folder without a record), and, when need is over the ceiling, frees room: the environments of
// demands that ended first, then the ones stopped the longest. Never one in use or of a demand in the
// queue.
func (e *Engine) sweepEnvs(ctx context.Context, need int64, now time.Time) {
	svc := e.envService()
	if svc == nil {
		return
	}
	set := e.settings()
	recs, err := store.List[core.DemandEnv](e.Store, core.DemandEnvKind)
	if err != nil {
		return
	}
	kept := map[string]bool{}
	for _, r := range recs {
		if r.HasData() {
			kept[r.Name] = true
		}
	}
	// The orphans in Docker: the ones of a controller that stopped in the middle of a creation, of a
	// round on the base, of a record removed.
	if units, err := svc.EnvList(ctx); err == nil {
		done := map[string]bool{}
		for _, u := range units {
			if kept[u.Name] || done[u.Name] || e.envInUse(u.Name) {
				continue
			}
			done[u.Name] = true
			if err := svc.EnvRemove(ctx, u.Name); err != nil {
				slog.Warn("remoção de ambiente órfão", "nome", u.Name, "erro", err)
			}
		}
	}
	// The orphan folders.
	if entries, err := os.ReadDir(filepath.Join(e.Root, envFolder, "demandas")); err == nil {
		for _, entry := range entries {
			id := strings.TrimSuffix(strings.TrimSuffix(entry.Name(), ".novo"), ".velho")
			if e.envInUse(svc.EnvName(id)) {
				continue
			}
			dir := filepath.Join(e.Root, envFolder, "demandas", entry.Name())
			if strings.HasSuffix(entry.Name(), ".velho") && kept[svc.EnvName(id)] {
				// A restore that stopped between its two renames (decision 102): the data go back.
				if _, err := os.Stat(filepath.Join(e.Root, envFolder, "demandas", id)); os.IsNotExist(err) {
					os.Rename(dir, filepath.Join(e.Root, envFolder, "demandas", id))
					continue
				}
			}
			if entry.Name() != id || !kept[svc.EnvName(id)] {
				os.RemoveAll(dir)
			}
		}
	}
	if entries, err := os.ReadDir(filepath.Join(e.Root, envFolder, "base")); err == nil {
		for _, entry := range entries {
			if !e.envInUse(svc.EnvName("b" + strings.TrimSuffix(entry.Name(), ".novo"))) {
				os.RemoveAll(filepath.Join(e.Root, envFolder, "base", entry.Name()))
			}
		}
	}
	// The records: stop, remove by the time, measure.
	candidates := []sweptEnv{}
	for _, r := range recs {
		if !r.HasData() || ctx.Err() != nil {
			continue
		}
		c, ok := e.sweepEnv(ctx, svc, r.DemandID, set, now)
		if ok {
			candidates = append(candidates, c)
		}
	}
	if need <= 0 {
		return
	}
	// Room for a copy that waits: the ended ones first, then the ones stopped the longest.
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].ended != candidates[j].ended {
			return candidates[i].ended
		}
		return candidates[i].rec.StoppedAt < candidates[j].rec.StoppedAt
	})
	for _, c := range candidates {
		recs, err := store.List[core.DemandEnv](e.Store, core.DemandEnvKind)
		if err != nil || e.envUsed(recs)+need <= set.EnvironmentMax() || ctx.Err() != nil {
			return
		}
		lock := e.envLock(c.rec.DemandID)
		lock.Lock()
		var rec core.DemandEnv
		var d core.Demand
		if e.Store.Get(core.DemandEnvKind, c.rec.DemandID, &rec) == nil && rec.State == core.EnvStopped && !e.envInUse(rec.Name) && (e.Store.Get("demand", rec.DemandID, &d) != nil || !inQueue(d)) {
			if err := e.envRemoveLocked(ctx, svc, rec, fmt.Sprintf("o disco dos ambientes chegou ao teto de %s e outra demanda precisava de um", gbText(set.EnvironmentMax())), false); err != nil {
				slog.Warn("remoção de ambiente pelo teto de disco", "demanda", rec.DemandID, "erro", err)
			}
		}
		lock.Unlock()
	}
}

type sweptEnv struct {
	rec   core.DemandEnv
	ended bool
}

// sweepEnv handles one environment of the sweep; ok when it stays stopped, a candidate to free room.
func (e *Engine) sweepEnv(ctx context.Context, svc runner.EnvService, id string, set core.Settings, now time.Time) (sweptEnv, bool) {
	lock := e.envLock(id)
	lock.Lock()
	defer lock.Unlock()
	var rec core.DemandEnv
	if e.Store.Get(core.DemandEnvKind, id, &rec) != nil || !rec.HasData() || e.envInUse(rec.Name) {
		return sweptEnv{}, false
	}
	var d core.Demand
	if e.Store.Get("demand", id, &d) != nil {
		if err := e.envRemoveLocked(ctx, svc, rec, "a demanda não existe mais", true); err != nil {
			slog.Warn("remoção do ambiente de demanda que não existe", "demanda", id, "erro", err)
		}
		return sweptEnv{}, false
	}
	if inQueue(d) {
		return sweptEnv{}, false
	}
	ended := benchEnded(d)
	if rec.State == core.EnvRunning {
		why := "a demanda saiu da fila (" + statusWord(d) + ")"
		e.envStopLocked(ctx, svc, id, why)
		return sweptEnv{}, false
	}
	stopped, err := time.Parse(time.RFC3339Nano, rec.StoppedAt)
	if err != nil {
		stopped = now
		rec.StoppedAt = now.UTC().Format(time.RFC3339Nano)
		_ = e.Store.Put(core.DemandEnvKind, id, rec)
	}
	limit, why := set.EnvironmentIdle(), fmt.Sprintf("a demanda ficou parada fora da fila por %d dia(s)", int(set.EnvironmentIdle()/(24*time.Hour)))
	if ended {
		limit, why = set.EnvironmentKeep(), fmt.Sprintf("%d h depois do fim da demanda", int(set.EnvironmentKeep().Hours()))
	}
	if now.Sub(stopped) >= limit {
		if err := e.envRemoveLocked(ctx, svc, rec, why, false); err != nil {
			slog.Warn("remoção do ambiente da demanda", "demanda", id, "erro", err)
		}
		return sweptEnv{}, false
	}
	// The bytes of a stopped environment are the ones measured when it stopped: its data do not change.
	return sweptEnv{rec, ended}, true
}

// RemoveEnv removes, at the request of a person, the environment of a demand that is not running.
func (e *Engine) RemoveEnv(ctx context.Context, id, actor string) error {
	busy := errors.New("a demanda está em execução: espere a etapa terminar para remover o ambiente")
	e.mu.Lock()
	_, running := e.active[id]
	e.mu.Unlock()
	svc := e.envService()
	if svc == nil {
		return errors.New("esta instalação não cria ambientes por demanda")
	}
	if running {
		return busy
	}
	lock := e.envLock(id)
	lock.Lock()
	defer lock.Unlock()
	var rec core.DemandEnv
	if e.Store.Get(core.DemandEnvKind, id, &rec) != nil || !rec.HasData() {
		return errors.New("a demanda não tem ambiente para remover")
	}
	if e.envInUse(rec.Name) || e.envRepairOf(id) != "" {
		return busy
	}
	var d core.Demand
	if e.Store.Get("demand", id, &d) == nil && d.Status == "running" {
		return busy
	}
	// The event carries who asked, as the restart and the restore (the history marks it human).
	before, _ := e.Store.LastEventID(id)
	defer e.Store.MarkEvents(id, before, []string{"environment_removed"}, actor, core.ViaScreen)
	return e.envRemoveLocked(ctx, svc, rec, "removido por "+actor, false)
}

// EnvItem is one environment in the resources view.
type EnvItem struct {
	core.DemandEnv
	Title   string `json:"title"`
	Product string `json:"product"`
	Status  string `json:"demand_status"`
	Stage   string `json:"stage"`
	InUse   bool   `json:"in_use"`
	Waiting string `json:"waiting,omitempty"`
	// Repair is the operation the environment is in now: restarting or restoring (decision 102).
	Repair string `json:"repair,omitempty"`
}

// EnvReport is the resources view of the environments: each one, the disk against the ceiling and the
// demands that wait for it.
type EnvReport struct {
	On        bool      `json:"on"`
	Items     []EnvItem `json:"items"`
	UsedBytes int64     `json:"used_bytes"`
	MaxBytes  int64     `json:"max_bytes"`
	Waiting   []EnvItem `json:"waiting"`
}

// Environments is the resources view of the environments of the demands.
func (e *Engine) Environments() (EnvReport, error) {
	set := e.settings()
	out := EnvReport{On: set.DemandEnvironmentsOn(), Items: []EnvItem{}, Waiting: []EnvItem{}, MaxBytes: set.EnvironmentMax()}
	recs, err := store.List[core.DemandEnv](e.Store, core.DemandEnvKind)
	if err != nil {
		return out, err
	}
	out.UsedBytes = e.envUsed(recs)
	waits := e.EnvWaits()
	item := func(id string) EnvItem {
		var it EnvItem
		var d core.Demand
		if e.Store.Get("demand", id, &d) == nil {
			it.Title, it.Product, it.Status, it.Stage = d.Title, d.Product.Name, d.Status, string(d.Stage)
		}
		it.Waiting = waits[id]
		return it
	}
	for _, r := range recs {
		if !r.HasData() {
			continue
		}
		it := item(r.DemandID)
		it.DemandEnv = r
		it.InUse = e.envInUse(r.Name)
		it.Repair = e.envRepairOf(r.DemandID)
		it.Ops = nil // the operations are for the measurement, not the list
		out.Items = append(out.Items, it)
	}
	sort.Slice(out.Items, func(i, j int) bool { return out.Items[i].UsedAt > out.Items[j].UsedAt })
	for id := range waits {
		it := item(id)
		it.DemandID = id
		out.Waiting = append(out.Waiting, it)
	}
	sort.Slice(out.Waiting, func(i, j int) bool { return out.Waiting[i].DemandID < out.Waiting[j].DemandID })
	return out, nil
}

// baseEnv is the temporary environment of a round on the base (decision 96): a copy of the reference as
// it is now, on a network of its own, removed when the round ends. The results of the base are shared
// by the demands of the product, so they never come from the environment of one demand, which its
// stages changed.
func (e *Engine) baseEnv(ctx context.Context, d core.Demand, r *core.Run, u *envUse) (*envUse, func(), error) {
	svc := e.envService()
	if svc == nil {
		return nil, nil, &envConfigError{"ambiente da demanda: o executor desta instalação não cria ambientes por demanda"}
	}
	start := time.Now()
	ref, err := e.envReference(u.product, u.spec)
	if err != nil {
		return nil, nil, err
	}
	secret, err := e.envSecret(u.spec)
	if err != nil {
		return nil, nil, err
	}
	name := svc.EnvName("b" + r.ID)
	release := e.envMark(name)
	dir := envBaseDir(e.Root, r.ID)
	e.envCopyingAdd(ref.bytes)
	drop := func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := svc.EnvRemove(cleanup, name); err != nil {
			slog.Warn("remoção do ambiente temporário da base", "demanda", d.ID, "erro", err)
		}
		os.RemoveAll(dir)
		os.RemoveAll(dir + ".novo")
		e.envCopyingAdd(-ref.bytes)
		release()
	}
	addrs, err := e.envAddresses(ctx, svc)
	if err != nil {
		drop()
		return nil, nil, err
	}
	defer e.envReserve(addrs.Subnet, false)
	if _, err := e.envCopy(ctx, u.spec, ref, dir); err != nil {
		drop()
		return nil, nil, err
	}
	// The copy itself was counted while it ran; the temporary environment counts until it goes.
	run, err := envRunSpec(name, d, u.spec, ref, secret, core.DemandEnv{Subnet: addrs.Subnet}, dir)
	if err != nil {
		drop()
		return nil, nil, err
	}
	if _, err := svc.EnvUp(ctx, run); err != nil {
		drop()
		return nil, nil, err
	}
	if r.Environment != nil {
		r.Environment.BaseMS += time.Since(start).Milliseconds()
	}
	e.Store.Event(d.ID, "environment_base", fmt.Sprintf("Ambiente temporário criado da referência do produto (revisão %s) para rodar as verificações no commit de destino, em %s; é removido ao fim delas.", ref.revision, secondsText(time.Since(start).Milliseconds())))
	tmp := &envUse{name: name, ip: addrs.IP, vars: core.EnvVariables(u.spec, addrs.IP), revision: ref.revision, reference: ref.revision, spec: u.spec, product: u.product, refDir: ref.dir, refBytes: ref.bytes, release: func() {}}
	return tmp, drop, nil
}

// gbText and secondsText write sizes and times as the panel does, with a decimal comma.
func gbText(n int64) string {
	if n < 1<<30 {
		return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
	}
	return strings.Replace(fmt.Sprintf("%.1f GB", float64(n)/(1<<30)), ".", ",", 1)
}

func secondsText(ms int64) string {
	return strings.Replace(fmt.Sprintf("%.1f s", float64(ms)/1000), ".", ",", 1)
}

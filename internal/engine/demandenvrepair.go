package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

// Restart and restore of the environment of a demand (decision 102, part 5b). Restarting stops the
// service (the stop signal, then a kill after the time the product registered, said when it happens)
// and starts it again with its data. Restoring copies the reference beside the data of the demand
// (the disk counts both while it runs), stops the service, swaps the folders and creates the
// service again, at the same address: what the demand wrote is lost. They are made:
//   - by the controller, as a ladder of repair before the agent, when the service of an environment the
//     demand already had does not become ready or the check of the environment of the product fails:
//     restart, then restore, then the waits of decision 86 and the class environment of decision 100.
//     Once per stage and cycle;
//   - by a person, in the panel, on a demand whose stage is not running;
//   - before each round of the official checks, when the product asks for it (restore_before_checks).
// A cancellation in the middle of the copy leaves the data as they were and no ".novo"; once the copy
// ended, the swap ends even if the stage is cancelled. Nothing here runs under the lock of the engine.

// envRunSpec is the service of the environment rec of d as the runner creates it: the copied mounts
// from data, the shared ones from the reference, at the address of rec.
func envRunSpec(name string, d core.Demand, spec core.DemandEnvSpec, ref envReference, secret runner.TestEnv, rec core.DemandEnv, data string) (runner.EnvSpec, error) {
	addrs, err := core.EnvAddressesOf(rec.Subnet)
	if err != nil {
		return runner.EnvSpec{}, err
	}
	mounts := map[string]string{}
	for _, m := range spec.Mounts {
		if m.Mode == core.EnvShared {
			mounts[m.To+":ro"] = filepath.Join(ref.dir, filepath.FromSlash(m.From))
		} else {
			mounts[m.To] = filepath.Join(data, filepath.FromSlash(m.From))
		}
	}
	return runner.EnvSpec{Name: name, DemandID: d.ID, Image: spec.Image, Command: spec.Command, Subnet: addrs.Subnet, Range: addrs.Range, IP: addrs.IP, Mounts: mounts, Secret: secret, ReadyCommand: spec.ReadyCommand, ReadySeconds: spec.ReadySeconds, MemoryMB: spec.MemoryMB, CPUs: spec.CPUs, StopSeconds: stopSecondsOf(spec), Init: spec.InitOn()}, nil
}

func stopSecondsOf(spec core.DemandEnvSpec) int {
	if spec.StopSeconds > 0 {
		return spec.StopSeconds
	}
	return core.DefaultEnvStopSeconds
}

// envStopSeconds is the time of a stop of the environment of the demand id, from its product as it is now.
func (e *Engine) envStopSeconds(id string) int {
	var d core.Demand
	if e.Store.Get("demand", id, &d) == nil {
		if p := e.currentProduct(d); p.DemandEnvironment != nil {
			return stopSecondsOf(*p.DemandEnvironment)
		}
	}
	return core.DefaultEnvStopSeconds
}

// stopText says how a stop ended, for the events. kept adds that the data stayed.
func stopText(stop *core.EnvStop, kept bool) string {
	text := "O serviço já tinha terminado antes da parada."
	switch {
	case stop == nil:
	case stop.Forced:
		text = fmt.Sprintf("O serviço não terminou em %d s depois do sinal de parada e foi encerrado à força (código 137): um banco de dados parado assim refaz a recuperação na próxima subida. Se acontecer sempre, aumente o prazo de parada (stop_seconds) ou ligue o init do serviço no cadastro do produto.", stop.Seconds)
	case stop.OOM:
		text = fmt.Sprintf("O serviço tinha sido encerrado por falta de memória (código %d).", stop.Exit)
	default:
		text = fmt.Sprintf("O serviço terminou sozinho %s depois do sinal de parada (código %d).", secondsText(stop.MS), stop.Exit)
	}
	if kept {
		text += " Os dados foram mantidos."
	}
	return text
}

// ladderKey is the stage and the cycle of d: the controller repairs the environment once in each.
func ladderKey(d core.Demand) string { return fmt.Sprintf("%s/%d", d.Stage, d.Iteration) }

// envRepairSet records the operation the environment of id is in now ("" when none), for the panel.
func (e *Engine) envRepairSet(id, what string) {
	e.envMu.Lock()
	defer e.envMu.Unlock()
	if e.envRepairing == nil {
		e.envRepairing = map[string]string{}
	}
	if what == "" {
		delete(e.envRepairing, id)
		return
	}
	e.envRepairing[id] = what
}

// EnvRepair is the operation the environment of the demand id is in now (restarting, restoring), or "".
func (e *Engine) EnvRepair(id string) string { return e.envRepairOf(id) }

func (e *Engine) envRepairOf(id string) string {
	e.envMu.Lock()
	defer e.envMu.Unlock()
	return e.envRepairing[id]
}

// envReferenceSeen records, once, that the reference of the product changed since the data of the
// environment were copied: the environment keeps its copy (and the keys of the checks and of the book
// stay the ones of its revision) until it is restored, by a person, by the ladder of repair or before the
// official checks, which copy the reference as it is now.
func (e *Engine) envReferenceSeen(d core.Demand, rec *core.DemandEnv, ref envReference) {
	switch {
	case ref.revision == rec.Revision:
		if rec.Reference != "" {
			rec.Reference = ""
			_ = e.Store.Put(core.DemandEnvKind, d.ID, *rec)
		}
	case rec.Reference != ref.revision:
		rec.Reference = ref.revision
		_ = e.Store.Put(core.DemandEnvKind, d.ID, *rec)
		e.Store.Event(d.ID, "environment_reference_changed", fmt.Sprintf("A referência do produto mudou (revisão %s; o ambiente desta demanda foi copiado da %s). O ambiente continua com a cópia que tinha e o que a demanda gravou nela, e as verificações e as evidências continuam valendo para ela. Para usar a referência nova, use Restaurar (Recursos ou a página da demanda): o que a demanda gravou se perde, e as verificações do commit rodam de novo no ambiente novo.", ref.revision, rec.Revision))
	}
}

// envRestartLocked stops the service of rec within the time of the product and starts it again, with
// its data. who says who asked, for the event. The caller holds the lock of the environment.
func (e *Engine) envRestartLocked(ctx context.Context, svc runner.EnvService, d core.Demand, rec *core.DemandEnv, run runner.EnvSpec, by, who string) (core.EnvOp, error) {
	e.envRepairSet(d.ID, "restarting")
	defer e.envRepairSet(d.ID, "")
	start := time.Now()
	op := core.EnvOp{Kind: core.EnvOpRestart, By: by, At: core.Now()}
	stop, err := svc.EnvStop(ctx, rec.Name, run.StopSeconds)
	if err != nil {
		return op, &runner.InfrastructureError{Err: err}
	}
	if stop != nil {
		rec.LastStop, op.Forced, op.Stopped = stop, stop.Forced, true
	}
	_, err = svc.EnvUp(ctx, run)
	op.MS, op.OK = time.Since(start).Milliseconds(), err == nil
	rec.State, rec.StoppedAt = core.EnvRunning, ""
	if errors.Is(err, context.Canceled) {
		// Interrupted: the next stage starts it, with its data.
		rec.State, rec.StoppedAt = core.EnvStopped, core.Now()
	}
	rec.AddOp(op)
	_ = e.Store.Put(core.DemandEnvKind, d.ID, *rec)
	result := fmt.Sprintf("Serviço pronto de novo em %s, com os dados que tinha.", secondsText(op.MS))
	switch {
	case errors.Is(err, context.Canceled):
		result = "A subida do serviço foi interrompida; ele é iniciado na próxima etapa da demanda, com os dados que tem."
	case err != nil:
		result = "O serviço não ficou pronto depois do reinício."
	}
	e.Store.Event(d.ID, "environment_restarted", fmt.Sprintf("Ambiente da demanda reiniciado %s. %s %s", who, stopText(stop, false), result))
	return op, err
}

// envRestoreLocked makes the data of rec a new copy of the reference ref, keeping its address: the copy
// goes beside the data (the ceiling of disk counts both), then the service stops, the folders are
// swapped and the service is created again; up starts it. who says who asked. The caller holds the lock
// of the environment.
func (e *Engine) envRestoreLocked(ctx context.Context, svc runner.EnvService, d core.Demand, rec *core.DemandEnv, spec core.DemandEnvSpec, ref envReference, run runner.EnvSpec, by, who string, up bool) (core.EnvOp, error) {
	recs, err := store.List[core.DemandEnv](e.Store, core.DemandEnvKind)
	if err != nil {
		return core.EnvOp{}, err
	}
	if max, used := e.settings().EnvironmentMax(), e.envUsed(recs); used+ref.bytes > max {
		e.kickEnvSweep(ref.bytes)
		return core.EnvOp{}, &envDiskError{"sem disco para restaurar o ambiente da demanda ao lado dos dados atuais: " + envDiskText(used, ref.bytes, max)}
	}
	e.envRepairSet(d.ID, "restoring")
	defer e.envRepairSet(d.ID, "")
	start := time.Now()
	op := core.EnvOp{Kind: core.EnvOpRestore, By: by, At: core.Now(), Revision: ref.revision}
	data := envDataDir(e.Root, d.ID)
	n, err := e.envCopyNovo(ctx, spec, ref, data)
	if err != nil {
		return core.EnvOp{}, err
	}
	// The copy is whole: the swap ends even if the stage that asked is cancelled now.
	fin, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute+time.Duration(run.StopSeconds)*time.Second)
	defer cancel()
	fail := func(err error) (core.EnvOp, error) {
		os.RemoveAll(data + ".novo")
		_ = e.Store.Put(core.DemandEnvKind, d.ID, *rec)
		return core.EnvOp{}, &runner.InfrastructureError{Err: fmt.Errorf("restauração do ambiente da demanda: %w", err)}
	}
	stop, err := svc.EnvStop(fin, rec.Name, run.StopSeconds)
	if err != nil {
		return fail(err)
	}
	if stop != nil {
		rec.LastStop, op.Forced, op.Stopped = stop, stop.Forced, true
		rec.State, rec.StoppedAt = core.EnvStopped, core.Now()
	}
	// The container mounts the folder of the data: it goes, and the next start creates it again.
	if err := svc.EnvDiscard(fin, rec.Name); err != nil {
		return fail(err)
	}
	// A ".velho" here is the leftover of a restore stopped after its swap (the controller fell before
	// removing it): with the lock of the environment held, it is garbage, and it would make the rename
	// below fail.
	os.RemoveAll(data + ".velho")
	if err := os.Rename(data, data+".velho"); err != nil && !os.IsNotExist(err) {
		return fail(err)
	}
	if err := os.Rename(data+".novo", data); err != nil {
		os.Rename(data+".velho", data)
		return fail(err)
	}
	// The record follows the data before the old copy goes: a fall now leaves a ".velho" that the
	// sweep or the next restore removes, and a record that says what is on the disk.
	rec.Bytes, rec.Revision, rec.Reference, rec.UsedAt = n, ref.revision, "", core.Now()
	rec.ResetAt, rec.ResetBy = core.Now(), by
	if rec.State == core.EnvRunning {
		rec.State, rec.StoppedAt = core.EnvStopped, core.Now()
	}
	_ = e.Store.Put(core.DemandEnvKind, d.ID, *rec)
	os.RemoveAll(data + ".velho")
	result := "O serviço fica parado até a próxima etapa da demanda."
	if up {
		_, err = svc.EnvUp(ctx, run)
		if err == nil || !errors.Is(err, context.Canceled) {
			rec.State, rec.StoppedAt = core.EnvRunning, ""
		}
		result = "Serviço pronto em " + secondsText(time.Since(start).Milliseconds()) + "."
		switch {
		case errors.Is(err, context.Canceled):
			result = "A subida do serviço foi interrompida; ele é iniciado na próxima etapa da demanda, com os dados da referência."
		case err != nil:
			result = "O serviço não ficou pronto depois da restauração."
		}
	}
	op.MS, op.OK = time.Since(start).Milliseconds(), err == nil
	rec.AddOp(op)
	_ = e.Store.Put(core.DemandEnvKind, d.ID, *rec)
	e.Store.Event(d.ID, "environment_restored", fmt.Sprintf("Ambiente da demanda restaurado da referência do produto (revisão %s) %s: o que a demanda tinha gravado nele se perdeu; o endereço continua o mesmo (%s:%d). %s copiados. %s %s", ref.revision, who, rec.IP, rec.Port, gbText(n), stopText(stop, false), result))
	return op, err
}

// envLadderLocked is the ladder of repair of the controller, before the agent: restart, then restore;
// after each one verify (nil: the readiness of the service) says whether it was enough. The result is
// the operations it made and nil when one of them repaired the environment; otherwise the error the
// waits of decision 86 take. The caller holds the lock of the environment.
func (e *Engine) envLadderLocked(ctx context.Context, svc runner.EnvService, d core.Demand, rec *core.DemandEnv, spec core.DemandEnvSpec, ref envReference, run runner.EnvSpec, cause string, verify func(context.Context) error) ([]core.EnvOp, error) {
	rec.LadderFor = ladderKey(d)
	_ = e.Store.Put(core.DemandEnvKind, d.ID, *rec)
	e.Store.Event(d.ID, "environment_repair", fmt.Sprintf("%s: %s no ambiente da demanda. Antes do agente, o controlador reinicia o serviço e, se não bastar, restaura os dados da referência do produto (o que a demanda gravou nele se perde).", capitalStage(d.Stage), cause))
	ops := []core.EnvOp{}
	op, err := e.envRestartLocked(ctx, svc, d, rec, run, core.EnvByRepair, "pelo controlador (reparo antes do agente)")
	ops = append(ops, op)
	if err == nil && verify != nil {
		err = verify(ctx)
		ops[len(ops)-1].OK = err == nil
	}
	if err == nil {
		e.envLadderSaved(d, rec, ops)
		e.Store.Event(d.ID, "environment_repair", capitalStage(d.Stage)+": o reinício resolveu; o ambiente da demanda está pronto, com os dados que tinha.")
		return ops, nil
	}
	if ctx.Err() != nil {
		return ops, ctx.Err()
	}
	var unrun *envCheckUnrunError
	if errors.As(err, &unrun) {
		// The controller could not run the check again: there is no sign that the data are the cause,
		// and a restore would lose what the demand wrote. The ladder stops here.
		e.envLadderSaved(d, rec, ops)
		e.Store.Event(d.ID, "environment_repair", fmt.Sprintf("%s: o reinício foi feito, mas a conferência do ambiente não pôde ser refeita pelo controlador (%s). Sem o resultado dela, o controlador não restaura: os dados da demanda foram mantidos. Segue a espera do ambiente: a etapa é conferida de novo depois de um tempo, sem gastar agente.", capitalStage(d.Stage), security.Redact(unrun.err.Error())))
		return ops, err
	}
	last := err
	op, err = e.envRestoreLocked(ctx, svc, d, rec, spec, ref, run, core.EnvByRepair, "pelo controlador (reparo antes do agente)", true)
	if op.Kind != "" {
		ops = append(ops, op)
		if err == nil && verify != nil {
			err = verify(ctx)
			ops[len(ops)-1].OK = err == nil
		}
	}
	e.envLadderSaved(d, rec, ops)
	if err == nil {
		e.Store.Event(d.ID, "environment_repair", capitalStage(d.Stage)+": a restauração resolveu; o ambiente da demanda está pronto, com os dados da referência.")
		return ops, nil
	}
	if ctx.Err() != nil {
		return ops, ctx.Err()
	}
	var down *runner.EnvironmentError
	if errors.As(err, &down) {
		last = err
	}
	if errors.As(err, &unrun) {
		e.Store.Event(d.ID, "environment_repair", fmt.Sprintf("%s: a restauração foi feita (os dados que a demanda tinha gravado no ambiente se perderam; ele tem agora os dados da referência), mas a conferência do ambiente não pôde ser refeita pelo controlador para confirmar (%s). Segue a espera do ambiente: a etapa é conferida de novo depois de um tempo, sem gastar agente.", capitalStage(d.Stage), security.Redact(unrun.err.Error())))
		return ops, err
	}
	lost := ""
	for _, op := range ops {
		if op.Kind == core.EnvOpRestore {
			lost = " Os dados que a demanda tinha gravado no ambiente se perderam na restauração: o ambiente tem agora os dados da referência."
		}
	}
	if verify != nil {
		// The check of the product decided the repair: when what fails is not the service of the
		// demand, restarting and restoring it does not help (decision 102).
		lost += " Se o que falha na conferência do ambiente do produto não é o serviço da demanda (pasta do sistema, licença, rede), o reparo não ajuda: num produto com ambiente por demanda, a conferência deve testar o serviço da demanda, pelas variáveis dele."
	}
	e.Store.Event(d.ID, "environment_repair", fmt.Sprintf("%s: o reparo do ambiente da demanda não resolveu (%s).%s Segue a espera do ambiente: a etapa é conferida de novo depois de um tempo, sem gastar agente.", capitalStage(d.Stage), security.Redact(err.Error()), lost))
	return ops, last
}

// envLadderSaved records the result of the ladder in the operations it made.
func (e *Engine) envLadderSaved(d core.Demand, rec *core.DemandEnv, ops []core.EnvOp) {
	n := len(ops)
	if n == 0 || len(rec.Ops) < n {
		return
	}
	for i := range ops {
		rec.Ops[len(rec.Ops)-n+i].OK = ops[i].OK
	}
	_ = e.Store.Put(core.DemandEnvKind, d.ID, *rec)
}

// envRestored says that the ladder that made ops restored the data from the reference.
func envRestored(ops []core.EnvOp) bool {
	for _, op := range ops {
		if op.Kind == core.EnvOpRestore {
			return true
		}
	}
	return false
}

// envAutoDecision records the repair the ladder made in the run r as a decision taken without a
// person: it goes to the PR/MR and to the panel like the other ones.
func (e *Engine) envAutoDecision(d *core.Demand, r *core.Run) {
	if r.Environment == nil || !r.Environment.Repaired || len(r.Environment.Repair) == 0 {
		return
	}
	steps := []string{}
	for _, op := range r.Environment.Repair {
		name := "reinício"
		if op.Kind == core.EnvOpRestore {
			name = "restauração da referência (os dados gravados se perderam)"
		}
		if op.OK {
			name += ", que resolveu"
		}
		steps = append(steps, name)
	}
	core.AddAutoDecision(d, core.AutoDecision{Kind: core.AutoEnvRepair, Stage: d.Stage, Iteration: d.Iteration, RunID: r.ID, At: core.Now(), Text: fmt.Sprintf("%s, ciclo %d: o ambiente da demanda não estava pronto e o controlador o reparou antes do agente: %s.", capitalStage(d.Stage), d.Iteration, strings.Join(steps, "; "))})
}

// envRepairedError is a stage whose check of the environment failed and whose environment the ladder
// repaired: no agent ran; the demand goes back to the queue at once, without a wait (environment.go).
type envRepairedError struct{ err error }

func (e *envRepairedError) Error() string {
	return e.err.Error() + "; o controlador reparou o ambiente da demanda e a etapa recomeça agora"
}
func (e *envRepairedError) Unwrap() error { return e.err }

// envCheckUnrunError is a check of the environment the controller could not run (the copy of the code,
// the creation of the container): no result, so no sign that the data of the demand are the cause.
type envCheckUnrunError struct{ err error }

func (e *envCheckUnrunError) Error() string {
	return "a conferência do ambiente não pôde ser refeita pelo controlador: " + e.err.Error()
}
func (e *envCheckUnrunError) Unwrap() error { return e.err }

// envCheckRan says that the executor ran the command of a check: it ended, failed with its exit code or
// outlived its time. A container that was not created or did not start, or another error before the
// command, did not run it.
func envCheckRan(err error) bool {
	var infra *runner.InfrastructureError
	var limit *runner.LimitError
	var exit *exec.ExitError
	switch {
	case err == nil:
		return true
	case errors.As(err, &infra):
		return false
	case errors.As(err, &limit), errors.As(err, &exit):
		return true
	}
	return false
}

// envCheckNow runs the check of the environment of the product (decision 86) by the executor of the
// checks, in the environment of the demand and as the machine of the stage ran it: on a copy of the code
// of the demand (as the official round makes it, in a folder of its own, removed at the end), with the
// test environment of the stage and the network of the demand. nil when it passes or the product has
// none; an EnvironmentError when it ran and failed; envCheckUnrunError when it could not run.
func (e *Engine) envCheckNow(ctx context.Context, d core.Demand, r *core.Run, env runner.TestEnv) error {
	reserved, ok := ctx.Value(reservedEnvironmentKey{}).(reservedEnvironment)
	if !ok || strings.TrimSpace(reserved.check) == "" {
		return nil
	}
	seconds := reserved.checkSeconds
	if seconds <= 0 {
		seconds = core.DefaultEnvironmentCheckSeconds
	}
	dir := filepath.Join(e.Root, "runs", r.ID, "envcheck")
	os.RemoveAll(dir)
	defer os.RemoveAll(dir)
	if _, err := e.snapshot(ctx, &d, dir); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &envCheckUnrunError{fmt.Errorf("cópia do código da demanda: %w", err)}
	}
	check := core.Check{Name: environmentCheckName, Kind: "environment", Command: reserved.check, TimeoutSeconds: seconds}
	gated := d
	gated.Product.Checks = []core.Check{check}
	cr, err := e.Runner.Check(runner.WithTestEnv(ctx, env), gated, dir, check, io.Discard)
	if err == nil && cr.Passed {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !envCheckRan(err) {
		return &envCheckUnrunError{err}
	}
	var limit *runner.LimitError
	return &runner.EnvironmentError{Exit: -1, TimedOut: cr.TimedOut || errors.As(err, &limit), Seconds: seconds, Output: security.Redact(core.OutputTail(cr.Output, 1500), env.Values()...)}
}

// envRepairAfterCheck runs the ladder after the check of the environment failed in the machine of the
// stage, before its agent: true when the environment was repaired and the stage can start again now.
func (e *Engine) envRepairAfterCheck(ctx context.Context, d core.Demand, r *core.Run, u *envUse, env runner.TestEnv) bool {
	svc := e.envService()
	p, spec := e.envSpec(d)
	if svc == nil || spec == nil || ctx.Err() != nil {
		return false
	}
	lock := e.envLock(d.ID)
	lock.Lock()
	defer lock.Unlock()
	var rec core.DemandEnv
	if e.Store.Get(core.DemandEnvKind, d.ID, &rec) != nil || !rec.HasData() || rec.LadderFor == ladderKey(d) {
		return false
	}
	ref, err := e.envReference(p, *spec)
	if err != nil {
		return false
	}
	secret, err := e.envSecret(*spec)
	if err != nil {
		return false
	}
	run, err := envRunSpec(u.name, d, *spec, ref, secret, rec, envDataDir(e.Root, d.ID))
	if err != nil {
		return false
	}
	ops, err := e.envLadderLocked(ctx, svc, d, &rec, *spec, ref, run, "a conferência do ambiente do produto falhou", func(ctx context.Context) error { return e.envCheckNow(ctx, d, r, env) })
	if r.Environment != nil {
		r.Environment.Repair = append(r.Environment.Repair, ops...)
		r.Environment.Repaired = err == nil
	}
	u.revision, u.reference = rec.Revision, ref.revision
	return err == nil
}

// envBeforeChecks restores the environment of the demand from the reference before a round of the
// official checks, when the product asks for it: the result of the commit is then always the one of
// the reference with the commit. Without room on the disk for the copy beside the data, the round runs
// on the data as they are, and the event says so.
func (e *Engine) envBeforeChecks(ctx context.Context, d core.Demand, r *core.Run) error {
	u := envUseFrom(ctx)
	if u == nil || !u.spec.RestoreBeforeChecks {
		return nil
	}
	svc := e.envService()
	p, spec := e.envSpec(d)
	if svc == nil || spec == nil {
		return nil
	}
	lock := e.envLock(d.ID)
	lock.Lock()
	defer lock.Unlock()
	var rec core.DemandEnv
	if e.Store.Get(core.DemandEnvKind, d.ID, &rec) != nil || !rec.HasData() {
		return nil
	}
	ref, err := e.envReference(p, *spec)
	if err != nil {
		return err
	}
	secret, err := e.envSecret(*spec)
	if err != nil {
		return err
	}
	run, err := envRunSpec(u.name, d, *spec, ref, secret, rec, envDataDir(e.Root, d.ID))
	if err != nil {
		return err
	}
	_, err = e.envRestoreLocked(ctx, svc, d, &rec, *spec, ref, run, core.EnvByChecks, "antes das verificações oficiais (opção do produto)", true)
	var disk *envDiskError
	if errors.As(err, &disk) {
		e.Store.Event(d.ID, "environment_restored", "A restauração do ambiente da demanda antes das verificações oficiais não foi feita: "+disk.text+". As verificações rodam com os dados que o ambiente tem.")
		return nil
	}
	if err != nil {
		return err
	}
	if r.Environment != nil {
		r.Environment.ChecksRestores++
	}
	u.revision, u.reference = rec.Revision, ref.revision
	return nil
}

// envInterruptedText says what stayed of the operation kind a person asked, interrupted by the shutdown
// of the controller: op is what it did (Kind "" for a restore: its copy did not end).
func envInterruptedText(actor, kind string, op core.EnvOp) string {
	switch {
	case kind == core.EnvOpRestart:
		return fmt.Sprintf("O pedido de %s para reiniciar o ambiente da demanda foi interrompido pelo encerramento do controlador: os dados ficaram como estavam, e o serviço é iniciado na próxima etapa da demanda.", actor)
	case op.Kind == "":
		return fmt.Sprintf("O pedido de %s para restaurar o ambiente da demanda foi interrompido pelo encerramento do controlador antes do fim da cópia da referência: os dados do ambiente ficaram como estavam. Peça de novo depois que o controlador voltar, se ainda quiser.", actor)
	}
	return fmt.Sprintf("O pedido de %s para restaurar o ambiente da demanda foi interrompido pelo encerramento do controlador depois da cópia da referência: a troca dos dados terminou (o ambiente tem os dados da referência; o que a demanda tinha gravado se perdeu), e o serviço é iniciado na próxima etapa da demanda.", actor)
}

// RestartEnv restarts, at the request of a person, the environment of a demand whose stage is not
// running; RestoreEnv restores it from the reference. They answer at once and run in the background:
// the panel shows the environment in repair, and the events say how it ended, with actor and via.
func (e *Engine) RestartEnv(id, actor, via string) error {
	return e.envPersonOp(id, actor, via, core.EnvOpRestart)
}

func (e *Engine) RestoreEnv(id, actor, via string) error {
	return e.envPersonOp(id, actor, via, core.EnvOpRestore)
}

func (e *Engine) envPersonOp(id, actor, via, kind string) error {
	verb := "reiniciar"
	if kind == core.EnvOpRestore {
		verb = "restaurar"
	}
	svc := e.envService()
	if svc == nil {
		return errors.New("esta instalação não cria ambientes por demanda")
	}
	busy := errors.New("a demanda está em execução: espere a etapa terminar para " + verb + " o ambiente")
	e.mu.Lock()
	_, running := e.active[id]
	e.mu.Unlock()
	if running {
		return busy
	}
	var rec core.DemandEnv
	if e.Store.Get(core.DemandEnvKind, id, &rec) != nil || !rec.HasData() {
		return errors.New("a demanda não tem ambiente para " + verb)
	}
	if e.envRepairOf(id) != "" {
		return errors.New("o ambiente desta demanda já está em reparo")
	}
	if e.envInUse(rec.Name) {
		return busy
	}
	var d core.Demand
	if e.Store.Get("demand", id, &d) != nil {
		return errors.New("demanda não encontrada")
	}
	if d.Status == "running" {
		return busy
	}
	p, spec := e.envSpec(d)
	if spec == nil {
		return errors.New("o produto da demanda não usa ambiente por demanda agora (cadastro ou interruptor desligado)")
	}
	if kind == core.EnvOpRestart && rec.State != core.EnvRunning {
		return errors.New("o ambiente está parado: ele é iniciado na próxima etapa da demanda, com os dados que tem. Para voltar aos dados da referência, use Restaurar")
	}
	if kind == core.EnvOpRestore {
		ref, err := e.envReference(p, *spec)
		if err != nil {
			return err
		}
		recs, err := store.List[core.DemandEnv](e.Store, core.DemandEnvKind)
		if err != nil {
			return err
		}
		if max, used := e.settings().EnvironmentMax(), e.envUsed(recs); used+ref.bytes > max {
			e.kickEnvSweep(ref.bytes)
			return errors.New("sem disco para restaurar o ambiente ao lado dos dados atuais: " + envDiskText(used, ref.bytes, max))
		}
	}
	if _, err := e.envSecret(*spec); err != nil {
		return err
	}
	// The shutdown of the engine cancels it (shutdown): a copy in the middle leaves the data as they
	// were; a swap already started ends.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	e.mu.Lock()
	if e.envClosing {
		e.mu.Unlock()
		cancel()
		return errors.New("o controlador está encerrando: peça de novo depois que ele voltar")
	}
	if e.envOps == nil {
		e.envOps = map[string]context.CancelFunc{}
	}
	e.envOps[id] = cancel
	e.wg.Add(1)
	e.mu.Unlock()
	e.envRepairSet(id, map[string]string{core.EnvOpRestart: "restarting", core.EnvOpRestore: "restoring"}[kind])
	go func() {
		defer e.wg.Done()
		defer e.envRepairSet(id, "")
		defer func() {
			e.mu.Lock()
			delete(e.envOps, id)
			e.mu.Unlock()
			cancel()
		}()
		lock := e.envLock(id)
		lock.Lock()
		defer lock.Unlock()
		before, _ := e.Store.LastEventID(id)
		defer e.Store.MarkEvents(id, before, []string{"environment_restarted", "environment_restored", "environment_repair"}, actor, via)
		var rec core.DemandEnv
		if e.Store.Get(core.DemandEnvKind, id, &rec) != nil || !rec.HasData() {
			return
		}
		if e.envInUse(rec.Name) {
			// A stage took the environment in the meantime: it is not changed under it.
			e.Store.Event(id, "environment_repair", fmt.Sprintf("O pedido de %s para %s o ambiente da demanda não foi feito: uma etapa começou a usá-lo antes.", actor, verb))
			return
		}
		release := e.envMark(rec.Name)
		defer release()
		// A restart does not copy: it goes on with the reference folder as it is (envReference always
		// says where it is); a restore needs it whole.
		ref, err := e.envReference(p, *spec)
		if err != nil && kind == core.EnvOpRestore {
			e.Store.Event(id, "environment_repair", fmt.Sprintf("O pedido de %s para %s o ambiente da demanda falhou: %s", actor, verb, err))
			return
		}
		secret, _ := e.envSecret(*spec)
		run, err := envRunSpec(rec.Name, d, *spec, ref, secret, rec, envDataDir(e.Root, id))
		var op core.EnvOp
		if err == nil {
			if kind == core.EnvOpRestart {
				op, err = e.envRestartLocked(ctx, svc, d, &rec, run, core.EnvByPerson, "por "+actor)
			} else {
				op, err = e.envRestoreLocked(ctx, svc, d, &rec, *spec, ref, run, core.EnvByPerson, "por "+actor, rec.State == core.EnvRunning)
			}
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			e.Store.Event(id, "environment_repair", envInterruptedText(actor, kind, op))
			return
		}
		if kind == core.EnvOpRestore && op.Kind != "" {
			err = nil // the event of the restore says how the service came up
		}
		var down *runner.EnvironmentError
		if err != nil && !errors.As(err, &down) {
			e.Store.Event(id, "environment_repair", fmt.Sprintf("O pedido de %s para %s o ambiente da demanda falhou: %s", actor, verb, security.Redact(err.Error())))
		}
	}()
	return nil
}

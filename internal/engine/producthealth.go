package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
)

const healthMaxDailyRuns = 32
const healthMaxDailySeconds = 8 * 60 * 60
const healthMaxQueue = 128

// HealthUsage is reserved operational cost, including manual proofs, once per
// document. Actual elapsed time is separately recorded even for interruptions.
func (e *Engine) HealthUsage(productID string) (int, int) {
	runs, seconds, err := e.Store.BaselineUsage(productID, time.Now().Add(-24*time.Hour).UTC().Format(time.RFC3339Nano))
	if err != nil {
		return healthMaxDailyRuns, healthMaxDailySeconds
	}
	return runs, seconds
}

func (e *Engine) ProductHealth(productID string) []core.HealthJob {
	list, _ := e.Store.HealthJobs(productID, "", 1000)
	sort.SliceStable(list, func(i, j int) bool { return list[i].CreatedAt > list[j].CreatedAt })
	if len(list) > 100 {
		list = list[:100]
	}
	return list
}

// enqueueHealth deduplicates the execution, not merely the triggering event.
// Repeated failures at the same baseline/configuration share one observation;
// only a bounded drift generation or a genuinely new contract creates another.
func (e *Engine) enqueueHealth(d core.Demand, p core.Product, event, generation string) {
	if p.Health == nil || !p.Health.Enabled || core.ValidateHealth(p.Health) != nil {
		return
	}
	config := healthConfiguration(p)
	for _, pair := range []struct{ role, sha string }{{"target", d.TargetSHA}, {"origin", d.BaseSHA}} {
		if pair.role == "origin" && d.BaseSHA == d.TargetSHA {
			continue
		}
		id := core.CaseDigest([]string{p.ID, config, pair.sha, pair.role, generation})[:24]
		var old core.HealthJob
		if e.Store.Get(core.HealthKind, id, &old) == nil {
			continue
		}
		j := core.HealthJob{ID: id, ProductID: p.ID, DemandID: d.ID, Product: p, CommitSHA: pair.sha, Role: pair.role, EventKey: event, Configuration: config, Status: "queued", CreatedAt: core.Now()}
		why := e.HealthCapability(p)
		if config == "" {
			why = "configuração contém conteúdo reservado; execução automática recusada"
		}
		if d.Workspace == "" || !reuseSHA.MatchString(pair.sha) || d.Product.RepoURL != p.RepoURL {
			why = "commit autorizado ainda não disponível no clone do produto"
		}
		if why != "" {
			j.Status, j.Result, j.Reason, j.FinishedAt = "unavailable", "unavailable", why, core.Now()
		}
		queued, err := e.Store.HealthJobs("", "queued", healthMaxQueue)
		if err != nil || len(queued) >= healthMaxQueue {
			return
		} // bounded backpressure; scanner retries this configuration
		_ = e.Store.CreateHealth(j)
	}
}

func (e *Engine) healthFailure(d core.Demand, r core.Run) {
	failed := false
	for _, c := range r.Checks {
		failed = failed || !c.Passed && !c.Skipped
	}
	if !failed {
		return
	}
	// Look at the effective check observations across stages and kinds of stop;
	// incident grouping is separate and does not gate an operational measurement.
	e.ruleProposal(core.RecurringCause{ProductID: d.ProductID, Status: core.RecurringOpen})
	var current core.Product
	if e.Store.Get("product", d.ProductID, &current) != nil || current.Health == nil || !current.Health.Enabled {
		return
	}
	// The authorization is current; the suite/commands and origin/target remain
	// those of the failed demand, never silently updated to today's registration.
	p := d.Product
	p.Health = current.Health
	p.TestEnvironmentRevision, p.TestEnv, p.TestEnvID = current.TestEnvironmentRevision, current.TestEnv, current.TestEnvID
	p.DatabaseProfiles = current.DatabaseProfiles
	e.enqueueHealth(d, p, "run:"+r.ID, "event")
}

type healthScan struct {
	After string `json:"after"`
	Next  string `json:"next"`
}

// scanHealth visits at most sixteen products a minute with a durable cursor.
// Registry observations and drift use current suites on the latest known,
// authorized origin/target commits; no network fetch invents a newer baseline.
func (e *Engine) scanHealth() {
	var scan healthScan
	_ = e.Store.Get("health_scan", "cursor", &scan)
	if t := parseStamp(scan.Next); !t.IsZero() && time.Now().Before(t) {
		return
	}
	products, err := e.Store.HealthProducts(scan.After, 16)
	if err != nil {
		return
	}
	for _, p := range products {
		scan.After = p.ID
		if !p.Enabled || p.Health == nil || !p.Health.Enabled {
			continue
		}
		d, err := e.Store.LatestPreparedDemand(p.ID)
		if err != nil {
			continue
		}
		e.enqueueHealth(d, p, "configuration", "event")
		if p.Health.DriftHours > 0 {
			bucket := time.Now().UTC().Unix() / int64(p.Health.DriftHours*3600)
			recent := false
			list, _ := e.Store.HealthJobs(p.ID, "", 100)
			for _, j := range list {
				if j.Configuration == healthConfiguration(p) && parseStamp(j.CreatedAt).Unix() >= bucket*int64(p.Health.DriftHours*3600) {
					recent = true
					break
				}
			}
			if !recent {
				e.enqueueHealth(d, p, "drift", fmt.Sprintf("drift:%d", bucket))
			}
		}
	}
	if len(products) < 16 {
		scan.After = ""
	}
	scan.Next = time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano)
	_ = e.Store.Put("health_scan", "cursor", scan)
}

// healthTick uses the same active reservations as stages and proofs. Waiting
// consumes no budget. A durable charge precedes the first executable operation.
func (e *Engine) healthTick(ctx context.Context) {
	if e.drain != nil {
		return
	}
	e.scanHealth()
	for _, a := range e.active {
		if a.health {
			return
		}
	}
	jobs, err := e.Store.HealthJobs("", "queued", healthMaxQueue)
	if err != nil {
		return
	}
	for _, j := range jobs {
		if t := parseStamp(j.NotBefore); !t.IsZero() && time.Now().Before(t) {
			continue
		}
		var p core.Product
		if e.Store.Get("product", j.ProductID, &p) != nil || !p.Enabled || p.Health == nil || (!p.Health.Enabled && j.MeasurementProposalID == "") || core.CaseDigest(p.Health) != core.CaseDigest(j.Product.Health) {
			e.closeHealth(&j, "unavailable", "autorização de saúde revogada ou alterada; o snapshot do trabalho não é reescrito")
			continue
		}
		if p.TestEnvironmentRevision != j.Product.TestEnvironmentRevision || core.CaseDigest(core.DatabaseCatalogIdentity(p.DatabaseProfiles)) != core.CaseDigest(core.DatabaseCatalogIdentity(j.Product.DatabaseProfiles)) {
			e.closeHealth(&j, "unavailable", "ambiente rotacionado depois do enfileiramento; nova observação requer a revisão atual")
			continue
		}
		if why := e.HealthCapability(j.Product); why != "" {
			e.closeHealth(&j, "unavailable", why)
			continue
		}
		limits, room := e.productRoom(j.Product, p, core.HealthStage)
		if !room {
			continue
		}
		var d core.Demand
		if e.Store.Get("demand", j.DemandID, &d) != nil || d.Workspace == "" || d.Product.RepoURL != j.Product.RepoURL {
			e.closeHealth(&j, "unavailable", "clone autorizado indisponível")
			continue
		}
		runs, cost := e.HealthUsage(j.ProductID)
		allRuns, allCost := e.HealthUsage("")
		charge := j.Product.Health.MaxRunSeconds
		if runs >= p.Health.MaxRunsPerDay || cost+charge > p.Health.MaxSecondsPerDay || allRuns >= healthMaxDailyRuns || allCost+charge > healthMaxDailySeconds {
			j.Reason = "aguardando orçamento operacional diário de baselines; nenhuma execução iniciada"
			j.NotBefore = time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano)
			_ = e.Store.Put(core.HealthKind, j.ID, j)
			continue
		}
		j.Status, j.StartedAt, j.ChargeSeconds, j.RunID = "running", core.Now(), charge, j.ID
		j.Reason, j.NotBefore = "", ""
		if e.Store.Put(core.HealthKind, j.ID, j) != nil {
			continue
		}
		d.Product = j.Product
		runCtx, cancel := context.WithTimeout(e.captureEnvironment(ctx, p), time.Duration(charge)*time.Second)
		e.active[j.ID] = active{product: j.ProductID, health: true, resources: resourceKeys(limits), resourceLimits: limits, cancel: cancel}
		e.wg.Add(1)
		go func(j core.HealthJob, d core.Demand) {
			defer e.wg.Done()
			defer cancel()
			started := time.Now()
			r, why := e.runBaseline(runCtx, d, j.ID, j.CommitSHA, core.HealthStage, 1)
			j.ActualMS = time.Since(started).Milliseconds()
			j.Result = "positive"
			for _, c := range r.Checks {
				if !c.Passed {
					j.Result = "negative"
				}
				if j.Environment == nil {
					j.Environment = c.Environment
				}
			}
			e.mu.Lock()
			defer e.mu.Unlock()
			delete(e.active, j.ID)
			if why != "" {
				e.closeHealth(&j, "incomplete", why)
			} else {
				e.closeHealth(&j, "complete", "")
			}
		}(j, d)
		return
	}
}

// AuthorizeMeasurement is an explicit one-off operational budget chosen by a
// products.manage user. It never edits product/demand limits or enables a ronda.
func (e *Engine) AuthorizeMeasurement(id string, seconds int, by, byID string) (core.HealthJob, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.registryMu.Lock()
	defer e.registryMu.Unlock()
	var r core.RegistryProposal
	if e.Store.Get(core.RegistryProposalKind, id, &r) != nil || r.Kind != core.ProposeCheckMeasurement {
		return core.HealthJob{}, ErrNoProposalDoc
	}
	jobID := core.CaseDigest([]string{"measurement", r.ID})[:24]
	var existing core.HealthJob
	if e.Store.Get(core.HealthKind, jobID, &existing) == nil {
		return existing, nil
	}
	if r.Status != core.ProposalPending {
		return core.HealthJob{}, ErrNoProposalDoc
	}
	var p core.Product
	if e.Store.Get("product", r.ProductID, &p) != nil {
		return core.HealthJob{}, ErrNoProduct
	}
	if p.Health == nil {
		return core.HealthJob{}, errors.New("configure os limites e a versão pública da saúde antes de autorizar; habilitar baselines automáticos é opcional")
	}
	policy := *p.Health
	policy.Enabled = true
	if err := core.ValidateHealth(&policy); err != nil {
		return core.HealthJob{}, err
	}
	if why := e.HealthCapability(p); why != "" {
		return core.HealthJob{}, errors.New(why)
	}
	c, ok := core.FindCheck(p, r.Check)
	if !ok || core.CurrentLimit(c) != r.Current {
		return core.HealthJob{}, errors.New("configuração da verificação mudou; atualize a proposta antes de medir")
	}
	if seconds <= r.Current || seconds > min(core.MaxCheckTimeout, policy.MaxRunSeconds) {
		return core.HealthJob{}, fmt.Errorf("escolha explicitamente um teto maior que %d s e até %d s; não é uma estimativa da duração", r.Current, min(core.MaxCheckTimeout, policy.MaxRunSeconds))
	}
	d, err := e.Store.LatestPreparedDemand(p.ID)
	if err != nil || d.Product.RepoURL != p.RepoURL {
		return core.HealthJob{}, errors.New("nenhum baseline autorizado disponível")
	}
	sha := d.TargetSHA
	if sha == "" {
		sha = d.BaseSHA
	}
	if !reuseSHA.MatchString(sha) {
		return core.HealthJob{}, errors.New("commit autorizado indisponível")
	}
	p.Checks = baselinePrefix(p.Checks, []string{c.Name})
	for i := range p.Checks {
		if p.Checks[i].Name == c.Name {
			p.Checks[i].TimeoutSeconds = seconds
		}
	}
	j := core.HealthJob{ID: jobID, ProductID: p.ID, DemandID: d.ID, Product: p, CommitSHA: sha, Role: "target", EventKey: "measurement:" + r.ID, Configuration: healthConfiguration(p), Status: "queued", CreatedAt: core.Now(), MeasurementProposalID: r.ID, AuthorizedBy: by, AuthorizedByID: byID}
	if j.Configuration == "" {
		return core.HealthJob{}, errors.New("configuração contém conteúdo reservado")
	}
	r.Status, r.Seconds, r.MeasurementJobID, r.AppliedBy, r.AppliedByID, r.AppliedAt, r.UpdatedAt = core.ProposalApplied, seconds, j.ID, by, byID, core.Now(), core.Now()
	r.Change = fmt.Sprintf("autorizada uma medição de %s com teto de %d s; cadastro e demanda preservados", r.Check, seconds)
	if err = e.Store.AuthorizeMeasurement(r, j); err != nil {
		return core.HealthJob{}, err
	}
	_ = e.Store.Event("", "measurement_authorized", by+": "+r.Change)
	return j, nil
}

func (e *Engine) closeHealth(j *core.HealthJob, status, reason string) {
	j.Status, j.Reason, j.FinishedAt = status, reason, core.Now()
	if status == "incomplete" {
		j.Result = "incomplete"
	}
	if status == "unavailable" || status == "budget_exhausted" {
		j.Result = "unavailable"
	}
	if err := e.Store.Put(core.HealthKind, j.ID, *j); err == nil && (status == "complete" || status == "incomplete") {
		var d core.Demand
		var r core.Run
		if e.Store.Get("demand", j.DemandID, &d) == nil && e.Store.Get("run", j.RunID, &r) == nil {
			d.Product = j.Product
			e.observeIncidentRun(d, r)
		}
	}
}

func (e *Engine) recoverHealth() error {
	jobs, err := e.Store.HealthJobs("", "running", 1000)
	if err != nil {
		return err
	}
	for _, j := range jobs {
		// A process lost after launch might already have affected an external base.
		// Never replay it or refund its ceiling merely because no result arrived.
		var r core.Run
		if e.Store.Get("run", j.ID, &r) == nil {
			r.Status, r.FinishedAt, r.Times.Interrupted = "interrupted", core.Now(), true
			_ = e.Store.Put("run", r.ID, r)
		}
		e.closeHealth(&j, "incomplete", "controlador reiniciado durante a medição; orçamento preservado, sem repetição automática")
		for _, dir := range []string{"gates", "baseline-source"} {
			_ = os.RemoveAll(filepath.Join(e.Root, "runs", j.ID, dir))
		}
	}
	return nil
}

// runBaseline is the sole independent gate execution path for proofs and product
// health. It records observations, never commits, approval, waiver or a PR.
func (e *Engine) runBaseline(ctx context.Context, d core.Demand, id, sha string, stage core.Stage, attempts int) (observed core.Run, reason string) {
	observed = core.Run{ID: id, DemandID: id, Stage: stage, InputSHA: sha, Status: "running", StartedAt: core.Now()}
	root := filepath.Join(e.Root, "runs", id)
	output := filepath.Join(root, "output")
	if err := os.MkdirAll(output, 0700); err != nil {
		return observed, "pasta de evidências indisponível"
	}
	if err := e.Store.Put("run", id, observed); err != nil {
		return observed, "registro de execução indisponível"
	}
	started := time.Now()
	prepared := false
	incompleteReason := ""
	var environment *core.ObservationEnvironment
	defer func() {
		if !prepared {
			observed.Times.PreparationMS = time.Since(started).Milliseconds()
		}
		e.validateObservation(d.Product, environment)
		cleanup := time.Now()
		_ = os.RemoveAll(filepath.Join(root, "gates"))
		_ = os.RemoveAll(filepath.Join(root, "baseline-source"))
		observed.Times.CollectionMS += time.Since(cleanup).Milliseconds()
		observed.Status, observed.FinishedAt = "done", core.Now()
		if reason != "" {
			observed.Status = "interrupted"
			observed.Times.Interrupted = true
		}
		_ = e.Store.Put("run", id, observed)
	}()
	env, err := e.executionEnvironment(ctx, &d)
	if err != nil {
		return observed, "ambiente de teste indisponível no cofre"
	}
	sources, err := e.sourceCopies(ctx, &d)
	if err != nil {
		return observed, "fontes de compilação indisponíveis"
	}
	ctx = runner.WithBuildSources(runner.WithTestEnv(ctx, env), sources)
	private := filepath.Join(root, "baseline-source")
	if err = gitops.BaselineSource(ctx, d.Workspace, sha, private); err != nil {
		return observed, "commit autorizado não pôde ser copiado para o clone privado"
	}
	ctx, environment = e.observeEnvironment(ctx, d, sha, private)
	if environment.Image == "" {
		return observed, "imagem real do executor não pôde ser fixada antes da medição"
	}
	caseSources := caseSourceDigest(ctx, private, sha)
	log, err := os.OpenFile(filepath.Join(root, "run.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return observed, "registro da saída indisponível"
	}
	defer log.Close()
	observed.Times.PreparationMS = time.Since(started).Milliseconds()
	prepared = true
	for attempt := 1; attempt <= attempts; attempt++ {
		dir := filepath.Join(root, "gates")
		beforeSnapshot := time.Now()
		_, err = gitops.Snapshot(ctx, private, sha, sha, dir, nil)
		observed.Times.PreparationMS += time.Since(beforeSnapshot).Milliseconds()
		if err != nil {
			return observed, "snapshot do commit autorizado indisponível"
		}
		for index, c := range d.Product.Checks {
			if ctx.Err() != nil {
				return observed, "medição interrompida pelo limite global ou cancelamento"
			}
			g := &gate{runID: id, name: c.Name, kind: c.Kind, started: time.Now(), output: &runner.Recent{}}
			e.setGate(id, g)
			before := time.Now()
			cr, checkErr := e.Runner.Check(ctx, d, dir, c, g.output)
			observed.Times.GatesMS += time.Since(before).Milliseconds()
			e.setGate(id, nil)
			complete := checkErr == nil || waivable(ctx, checkErr)
			cr.DurationComplete, cr.TimedOut, cr.Environment, cr.Attempt = &complete, gateTimedOut(ctx, checkErr), environment, attempt
			before = time.Now()
			collectErr := keepEvidence(&cr, dir, output, (attempt-1)*len(d.Product.Checks)+index+1)
			caseErr := runner.NormalizeCases(&cr, d.ProductID, output, env.Values(), !complete, caseSources)
			maskErr := redactGate(&cr, output, env)
			checkErr = caseCheckError(checkErr, caseErr, collectErr, maskErr)
			complete = complete && (checkErr == nil || waivable(ctx, checkErr))
			e.validateObservation(d.Product, environment)
			if checkErr != nil {
				cr.Passed = false
			}
			if collectErr != nil || maskErr != nil {
				cr.CaseResults.State, cr.CaseResults.Comparable, cr.CaseResults.Reason = "indeterminate", false, "coleta ou mascaramento incompleto"
				cr.CaseResults.ReportState = "invalid"
			}
			cr.Failure = checkFailure(cr, checkErr, id)
			observed.Checks = append(observed.Checks, cr)
			fmt.Fprintf(log, "Tentativa %d — %s\n%s\n", attempt, c.Name, cr.Output)
			observed.Times.CollectionMS += time.Since(before).Milliseconds()
			if e.Store.Put("run", id, observed) != nil {
				return observed, "persistência da observação interrompida"
			}
			if checkErr != nil && !waivable(ctx, checkErr) {
				incompleteReason = "medição incompleta: tempo, infraestrutura ou evidência inválida; sem reprovação de casos não observados"
				if attempts > 1 && ctx.Err() == nil {
					break
				}
				return observed, incompleteReason
			}
			if !cr.Passed && c.Kind == "build" {
				return observed, "pré-requisito de compilação reprovou; verificações dependentes não foram executadas"
			}
		}
		cleanup := time.Now()
		if err := os.RemoveAll(dir); err != nil {
			observed.Times.CollectionMS += time.Since(cleanup).Milliseconds()
			return observed, "cópia descartável não pôde ser removida; nenhuma nova tentativa foi iniciada"
		}
		observed.Times.CollectionMS += time.Since(cleanup).Milliseconds()
	}
	return observed, incompleteReason
}

package engine

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// Only the explicit fake harness advertises this synthetic capability.
func (f *fakeRunner) PrepareObservation(ctx context.Context, d core.Demand, offline bool) (context.Context, string, string, error) {
	return ctx, "fake-runtime-v1", "sha256:" + strings.Repeat("a", 64), nil
}

type healthRunner struct {
	*fakeRunner
	calls  atomic.Int32
	block  bool
	before func(context.Context, core.Demand, string, core.Check) error
}

func (h *healthRunner) Check(ctx context.Context, d core.Demand, workspace string, c core.Check, live io.Writer) (core.CheckResult, error) {
	h.calls.Add(1)
	if h.block {
		<-ctx.Done()
		return core.CheckResult{Name: c.Name, Command: c.Command, DurationMS: 500}, ctx.Err()
	}
	if h.before != nil {
		if err := h.before(ctx, d, workspace, c); err != nil {
			return core.CheckResult{Name: c.Name, Command: c.Command}, err
		}
	}
	_ = os.MkdirAll(filepath.Join(workspace, core.EvidenceDir), 0700)
	_ = os.WriteFile(filepath.Join(workspace, core.EvidenceDir, "observed.txt"), []byte("independent observation"), 0600)
	return core.CheckResult{Name: c.Name, Kind: c.Kind, Command: c.Command, Passed: true, DurationMS: 100}, nil
}

func healthFixture(t *testing.T) (*Engine, *core.Demand, *healthRunner) {
	e, d, _, f, _ := fixture(t)
	d.Product.Platform = "linux"
	d.Product.Health = &core.HealthPolicy{Enabled: true, EnvironmentVersion: "fixtures-v1", Hermetic: true, ContextFiles: []string{"README.md"}, MaxRunsPerDay: 4, MaxSecondsPerDay: 2400, MaxRunSeconds: 120}
	if err := e.Git.Prepare(context.Background(), d, ""); err != nil {
		t.Fatal(err)
	}
	d.Status = "failed"
	_ = e.Store.Put("demand", d.ID, *d)
	_ = e.Store.Put("product", d.ProductID, d.Product)
	h := &healthRunner{fakeRunner: f}
	e.Runner = h
	return e, d, h
}
func healthTickWait(e *Engine) {
	e.mu.Lock()
	e.healthTick(context.Background())
	e.mu.Unlock()
	e.wg.Wait()
}

func TestProductHealthDeduplicatesEventsAndNeverApprovesCandidate(t *testing.T) {
	e, d, h := healthFixture(t)
	for i := 0; i < 5; i++ {
		e.enqueueHealth(*d, d.Product, "repeated-event", "event")
	}
	jobs := e.ProductHealth(d.ProductID)
	if len(jobs) != 1 {
		t.Fatal(len(jobs))
	}
	healthTickWait(e)
	j := e.ProductHealth(d.ProductID)[0]
	if j.Status != "complete" || j.Result != "positive" || j.ChargeSeconds != 120 || h.calls.Load() != 1 || j.Environment == nil || !j.Environment.Comparable {
		t.Fatalf("%+v calls=%d", j, h.calls.Load())
	}
	var r core.Run
	_ = e.Store.Get("run", j.ID, &r)
	if r.Stage != core.HealthStage || r.DemandID != j.ID || len(r.Checks) != 1 || len(r.Checks[0].Artifacts) != 1 {
		t.Fatalf("%+v", r)
	}
	if runs, _ := e.Store.Runs(d.ID); len(runs) != 0 {
		t.Fatal("baseline became candidate approval")
	}
	if got := load(t, e, d.ID); got.TestedSHA != "" || got.ReviewedSHA != "" || got.PRURL != "" {
		t.Fatal("baseline approved candidate")
	}
	if err := e.recoverHealth(); err != nil {
		t.Fatal(err)
	}
	e.enqueueHealth(*d, d.Product, "different-event", "event")
	healthTickWait(e)
	if h.calls.Load() != 1 {
		t.Fatal("repeated execution")
	}
}

func TestProductHealthBudgetWaitSurvivesRestartAndExpires(t *testing.T) {
	e, d, h := healthFixture(t)
	d.Product.Health.MaxRunsPerDay = 1
	_ = e.Store.Put("product", d.ProductID, d.Product)
	spent := core.HealthJob{ID: core.ID(), ProductID: d.ProductID, Status: "incomplete", ChargeSeconds: 120, StartedAt: core.Now(), CreatedAt: core.Now()}
	_ = e.Store.Put(core.HealthKind, spent.ID, spent)
	e.enqueueHealth(*d, d.Product, "event", "event")
	healthTickWait(e)
	queued, _ := e.Store.HealthJobs(d.ProductID, "queued", 10)
	if len(queued) != 1 || queued[0].ChargeSeconds != 0 || queued[0].Reason == "" || h.calls.Load() != 0 {
		t.Fatal(queued, h.calls.Load())
	}
	_ = e.recoverHealth()
	healthTickWait(e)
	if runs, _ := e.HealthUsage(d.ProductID); runs != 1 {
		t.Fatal("restart refunded cost")
	}
	spent.StartedAt = time.Now().Add(-25 * time.Hour).UTC().Format(time.RFC3339Nano)
	_ = e.Store.Put(core.HealthKind, spent.ID, spent)
	queued[0].NotBefore = ""
	_ = e.Store.Put(core.HealthKind, queued[0].ID, queued[0])
	healthTickWait(e)
	if h.calls.Load() != 1 {
		t.Fatal("budget wait never woke")
	}
}

func TestProductHealthCancellationAndRecoveryDoNotReplay(t *testing.T) {
	e, d, h := healthFixture(t)
	h.block = true
	e.enqueueHealth(*d, d.Product, "event", "event")
	e.mu.Lock()
	e.healthTick(context.Background())
	e.mu.Unlock()
	deadline := time.Now().Add(10 * time.Second)
	for h.calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if h.calls.Load() == 0 {
		t.Fatal("never started")
	}
	e.mu.Lock()
	for _, a := range e.active {
		if a.health {
			a.cancel()
		}
	}
	e.mu.Unlock()
	e.wg.Wait()
	j := e.ProductHealth(d.ProductID)[0]
	if j.Status != "incomplete" || j.ChargeSeconds == 0 || len(e.active) != 0 {
		t.Fatalf("%+v", j)
	}
	j.Status = "running"
	_ = e.Store.Put(core.HealthKind, j.ID, j)
	_ = e.recoverHealth()
	healthTickWait(e)
	if h.calls.Load() != 1 {
		t.Fatal("interrupted baseline replayed")
	}
}

func TestProductHealthReservationsCoverAnalysisProofAndRegistryChanges(t *testing.T) {
	e, d, _ := healthFixture(t)
	d.Product.SharedResources = []core.SharedResource{{Name: "base", Capacity: 1}}
	_ = e.Store.Put("product", d.ProductID, d.Product)
	limits := reservedResources(d.Product, d.Product, core.Analysis)
	e.active["analysis"] = active{product: d.ProductID, resources: resourceKeys(limits), resourceLimits: limits}
	other := d.Product
	other.ID = core.ID()
	other.SharedResources[0].Capacity = 3
	_ = e.Store.Put("product", other.ID, other)
	if _, room := e.productRoom(other, other, core.ProofStage); room {
		t.Fatal("proof bypassed analysis")
	}
	current := d.Product
	current.SharedResources = nil
	_ = e.Store.Put("product", current.ID, current)
	if _, room := e.productRoom(other, other, core.HealthStage); room {
		t.Fatal("registration released active reservation")
	}
	delete(e.active, "analysis")
	if _, room := e.productRoom(other, other, core.HealthStage); !room {
		t.Fatal("reservation leaked")
	}
	e.drain = &drainState{}
	if _, room := e.productRoom(other, other, core.HealthStage); room {
		t.Fatal("drain started baseline")
	}
}

func TestProductHealthEnvironmentSnapshotAndRotation(t *testing.T) {
	e, d, _ := healthFixture(t)
	ctx := e.captureEnvironment(context.Background(), d.Product)
	secret, _ := e.Vault.Put("", `{"DB":"old-value"}`)
	p := d.Product
	p.TestEnvID = secret
	p.TestEnv = []string{"DB"}
	p.TestEnvironmentRevision = "revision-1"
	_ = e.Store.Put("product", p.ID, p)
	if env, err := e.executionEnvironment(ctx, d); err != nil || len(env) != 0 {
		t.Fatal("empty captured environment reread registry", env, err)
	}
	ctx = e.captureEnvironment(context.Background(), p)
	_, _ = e.Vault.Put(secret, `{"DB":"new-value"}`)
	if env, err := e.executionEnvironment(ctx, d); err != nil || env["DB"] != "old-value" {
		t.Fatal("running environment rotated", env, err)
	}
	e.enqueueHealth(*d, p, "before-rotation", "event")
	p.TestEnvironmentRevision = "revision-2"
	_ = e.Store.Put("product", p.ID, p)
	e.mu.Lock()
	e.healthTick(context.Background())
	e.mu.Unlock()
	e.wg.Wait()
	jobs := e.ProductHealth(p.ID)
	found := false
	for _, j := range jobs {
		if j.Product.TestEnvironmentRevision == "revision-1" {
			found = j.Status == "unavailable"
		}
	}
	if !found {
		t.Fatal("queued stale environment executed")
	}
}

func TestProductHealthMeasurementKeepsPrerequisitesAndIsIdempotent(t *testing.T) {
	e, d, h := healthFixture(t)
	d.Product.Health.Enabled = false
	d.Product.Checks = []core.Check{{Name: "build", Kind: "build", Command: "build", TimeoutSeconds: 10}, {Name: "unit", Kind: "unit", Command: "test", TimeoutSeconds: 30}}
	_ = e.Store.Put("product", d.ProductID, d.Product)
	r := core.RegistryProposal{ID: core.ID(), ProductID: d.ProductID, Kind: core.ProposeCheckMeasurement, Check: "unit", Current: 30, Status: core.ProposalPending}
	_ = e.Store.Put(core.RegistryProposalKind, r.ID, r)
	j, err := e.AuthorizeMeasurement(r.ID, 90, "Ana", "ana")
	if err != nil {
		t.Fatal(err)
	}
	if len(j.Product.Checks) != 2 || j.Product.Checks[0].TimeoutSeconds != 10 || j.Product.Checks[1].TimeoutSeconds != 90 {
		t.Fatal(j.Product.Checks)
	}
	if again, err := e.AuthorizeMeasurement(r.ID, 100, "Bia", "bia"); err != nil || again.ID != j.ID || again.AuthorizedBy != "Ana" {
		t.Fatal("duplicate authorization", err)
	}
	h.before = func(ctx context.Context, d core.Demand, dir string, c core.Check) error {
		file := filepath.Join(dir, "built-output")
		if c.Name == "build" {
			return os.WriteFile(file, []byte("built"), 0600)
		}
		_, err := os.ReadFile(file)
		return err
	}
	healthTickWait(e)
	var p core.Product
	_ = e.Store.Get("product", d.ProductID, &p)
	if p.Health.Enabled || p.Checks[1].TimeoutSeconds != 30 || h.calls.Load() != 2 {
		t.Fatal("measurement changed registry or lost prerequisites")
	}
	if got := load(t, e, d.ID); got.Product.Checks[0].TimeoutSeconds != 60 {
		t.Fatal("demand snapshot changed")
	}
}

func TestProductHealthDriftHasOneInitialGenerationAndDurableCursor(t *testing.T) {
	e, d, _ := healthFixture(t)
	d.Product.Health.DriftHours = 24
	_ = e.Store.Put("product", d.ProductID, d.Product)
	e.scanHealth()
	if jobs := e.ProductHealth(d.ProductID); len(jobs) != 1 {
		t.Fatalf("event and drift duplicated initial execution: %d", len(jobs))
	}
	for i := 0; i < 18; i++ {
		p := d.Product
		p.ID = core.ID()
		_ = e.Store.Put("product", p.ID, p)
	}
	_ = e.Store.Put("health_scan", "cursor", healthScan{})
	e.scanHealth()
	var scan healthScan
	_ = e.Store.Get("health_scan", "cursor", &scan)
	if scan.After == "" {
		t.Fatal("first batch discarded cursor")
	}
	scan.Next = ""
	_ = e.Store.Put("health_scan", "cursor", scan)
	e.scanHealth()
	_ = e.Store.Get("health_scan", "cursor", &scan)
	if scan.After != "" {
		t.Fatal("remaining batch never visited")
	}
}

func TestProductHealthPartialCaseReportCannotJustifyTimeoutIncrease(t *testing.T) {
	s, _ := proofFixture(t)
	s.e.Runner = &observedCaseRunner{fakeRunner: s.run.fakeRunner, partial: true}
	d := load(t, s.e, s.d.ID)
	requested, err := s.e.RequestProof(d.ID, 1, "Ana")
	if err != nil {
		t.Fatal(err)
	}
	var doc core.ProofDoc
	_ = s.e.Store.Get(core.ProofKind, requested.Preexisting.Items[0].Proof.ID, &doc)
	_, _ = s.e.runProof(context.Background(), doc, requested)
	var r core.Run
	_ = s.e.Store.Get("run", doc.ID, &r)
	if len(r.Checks) == 0 || r.Checks[0].DurationComplete == nil || *r.Checks[0].DurationComplete {
		t.Fatal("partial contract treated as complete duration")
	}
}

func TestProductHealthNoSecretsEnterIdentity(t *testing.T) {
	p := core.Product{SetupCommand: "curl -H 'Authorization: Bearer sk-abcdefghijklmnopqrstuvwxyz1234567890'"}
	if healthConfiguration(p) != "" {
		t.Fatal("secret hashed into public identity")
	}
}

func TestProductHealthCountsInDrain(t *testing.T) {
	e, _, _ := healthFixture(t)
	e.active["health"] = active{health: true}
	s, err := e.Drain(time.Minute, true, "Ana")
	if err != nil || s.Running != 1 || s.Health != 1 || e.drainOver() {
		t.Fatal("drain abandoned active baseline", s, err)
	}
	delete(e.active, "health")
	if !e.drainOver() {
		t.Fatal("drain did not finish")
	}
}

func TestProductHealthProofRecoveryPreservesCompletedObservationAndCost(t *testing.T) {
	s, _ := proofFixture(t)
	d, err := s.e.RequestProof(s.d.ID, 1, "Ana")
	if err != nil {
		t.Fatal(err)
	}
	var doc core.ProofDoc
	_ = s.e.Store.Get(core.ProofKind, d.Preexisting.Items[0].Proof.ID, &doc)
	doc.Status, doc.StartedAt, doc.ChargeSeconds = core.ProofRunning, core.Now(), 240
	_ = s.e.Store.Put(core.ProofKind, doc.ID, doc)
	complete := true
	r := core.Run{ID: doc.ID, DemandID: doc.ID, Stage: core.ProofStage, StartedAt: core.Now(), Status: "running", Checks: []core.CheckResult{{Name: "unit", Attempt: 1, Passed: true, DurationMS: 70000, DurationComplete: &complete}}}
	_ = s.e.Store.Put("run", r.ID, r)
	if err = s.e.recoverProofs(); err != nil {
		t.Fatal(err)
	}
	got := load(t, s.e, d.ID).Preexisting.Items[0].Proof
	if got.Status != core.ProofInconclusive || len(got.Runs) != 1 || !got.Runs[0].DurationComplete {
		t.Fatalf("%+v", got)
	}
	if runs, cost := s.e.HealthUsage(d.ProductID); runs != 1 || cost != 240 {
		t.Fatal(runs, cost)
	}
	measurements := s.e.recordedDurations(d.Product, "unit")
	if len(measurements) != 1 || !measurements[0].DurationComplete || measurements[0].Seconds != 70 {
		t.Fatal(measurements)
	}
	if open, _ := s.e.Store.Proofs("", core.ProofQueued); len(open) != 0 {
		t.Fatal("recovery queued duplicate")
	}
}

func TestProductHealthProofDurationsSurviveReplacementAndIncludePrerequisites(t *testing.T) {
	e, d, _ := healthFixture(t)
	complete := true
	for i := 0; i < 2; i++ {
		id := core.ID()
		_ = e.Store.Put(core.ProofKind, id, core.ProofDoc{ID: id, DemandID: d.ID, ProductID: d.ProductID, Status: core.ProofDone})
		_ = e.Store.Put("run", id, core.Run{ID: id, DemandID: id, Stage: core.ProofStage, StartedAt: core.Now(), Checks: []core.CheckResult{{Name: "build prerequisite", Command: "build", Attempt: 1, DurationMS: 70000, Passed: true, DurationComplete: &complete}, {Name: "build prerequisite", Command: "build", Attempt: 2, DurationMS: 80000, Passed: true, DurationComplete: &complete}}})
	}
	// No item points to either old proof; both attempts remain measurements.
	if got := e.recordedDurations(d.Product, "build prerequisite"); len(got) != 4 {
		t.Fatalf("lost canonical proof observations: %+v", got)
	}
}

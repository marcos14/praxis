package engine

import (
	"context"
	"database/sql"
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

// slowGateRunner has gates that last until the time of the stage ends.
type slowGateRunner struct{ *fakeRunner }

func (s *slowGateRunner) Check(ctx context.Context, _ core.Demand, _ string, c core.Check, _ io.Writer) (core.CheckResult, error) {
	<-ctx.Done()
	return core.CheckResult{Name: c.Name, Command: c.Command, Output: ctx.Err().Error()}, ctx.Err()
}

func copies(t *testing.T, e *Engine) []string {
	t.Helper()
	var found []string
	for _, name := range []string{"workspace", "gates"} {
		dirs, _ := filepath.Glob(filepath.Join(e.Root, "runs", "*", name))
		found = append(found, dirs...)
	}
	return found
}

// A stage that outlives the limit of the product fails saying so (not with the error of
// whatever ran when the time ended), and no run keeps its copies of the repository.
func TestStageOutOfTimeSaysSoAndRunsKeepNoCopies(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	for range 2 {
		if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(err)
		}
	}
	if left := copies(t, e); len(left) != 0 {
		t.Fatal("finished runs kept copies:", left)
	}
	e.Runner = &slowGateRunner{f}
	stageMinute = 400 * time.Millisecond // 5 "minutes" of the fixture: 2 s
	defer func() { stageMinute = time.Minute }()
	err := e.Step(context.Background(), d, stageAgent(a, d.Stage))
	// On a loaded host the deliberately short allowance can expire during the Git
	// snapshot, before the slow gate starts. Both must name the actual phase and clean up.
	if err == nil || (!strings.HasPrefix(err.Error(), "limite de tempo de verificações esgotado") && !strings.HasPrefix(err.Error(), "limite de tempo de preparação e transferência esgotado")) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("stage limit not named:", err)
	}
	runs, _ := e.Store.Runs(d.ID)
	last := runs[0]
	for _, r := range runs {
		if r.StartedAt > last.StartedAt {
			last = r
		}
	}
	if last.Stage != core.Testing || last.Status != "failed" || last.Error != err.Error() {
		t.Fatalf("run: %+v", last)
	}
	if left := copies(t, e); len(left) != 0 {
		t.Fatal("failed run kept copies:", left)
	}
	// A run cancelled by a person is not a time limit.
	stageMinute = time.Minute
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	if err = e.Step(ctx, d, stageAgent(a, d.Stage)); err == nil || strings.Contains(err.Error(), "limite de tempo") {
		t.Fatal("cancelled stage:", err)
	}
}

// A restart removes the copies that interrupted runs left behind and keeps their records.
func TestRecoverDiscardsLeftoverCopies(t *testing.T) {
	e, _, _, _, _ := fixture(t)
	run := filepath.Join(e.Root, "runs", "interrompida")
	for _, name := range []string{"workspace/src", "gates/src", "output"} {
		os.MkdirAll(filepath.Join(run, name), 0700)
	}
	os.WriteFile(filepath.Join(run, "run.log"), []byte("registro"), 0600)
	if err := e.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if left := copies(t, e); len(left) != 0 {
		t.Fatal(left)
	}
	for _, name := range []string{"output", "run.log"} {
		if _, err := os.Stat(filepath.Join(run, name)); err != nil {
			t.Fatal("record removed:", name)
		}
	}
}

// The time limits of the registration reach a demand only by a human action: only limits
// change in the demand's snapshot, a failed demand is resumed and the event names who did it.
func TestApplyLimitsBringsOnlyTimeLimitsFromTheRegistration(t *testing.T) {
	e, d, _, _, _ := fixture(t)
	d.Status, d.Stage, d.Error = "failed", core.Testing, "limite de tempo da etapa esgotado (5 min)"
	e.Store.Put("demand", d.ID, d)
	if _, err := e.ApplyLimits(d.ID, "Ana"); err == nil {
		t.Fatal("nothing to apply accepted")
	}
	var p core.Product
	e.Store.Get("product", d.ProductID, &p)
	p.StageTimeoutMinutes, p.MaxIterations = 120, 9
	p.Checks = []core.Check{{Name: "unit", Kind: "unit", Command: "outro comando", TimeoutSeconds: 2400}, {Name: "novo", Kind: "build", Command: "make", TimeoutSeconds: 30}}
	e.Store.Put("product", p.ID, p)
	if changes := core.LimitChanges(d.Product, p); len(changes) != 2 || d.Product.StageTimeoutMinutes != 5 || d.Product.Checks[0].TimeoutSeconds != 60 {
		t.Fatal("preview changed the demand or missed a limit:", changes)
	}
	e.active[d.ID] = active{cancel: func() {}}
	if _, err := e.ApplyLimits(d.ID, "Ana"); err == nil {
		t.Fatal("limits changed during an execution")
	}
	delete(e.active, d.ID)
	got, err := e.ApplyLimits(d.ID, "Ana")
	if err != nil {
		t.Fatal(err)
	}
	c := got.Product.Checks
	if got.Product.StageTimeoutMinutes != 120 || len(c) != 1 || c[0].TimeoutSeconds != 2400 || c[0].Command != "node --test" || got.Product.MaxIterations != 3 {
		t.Fatalf("snapshot: %+v", got.Product)
	}
	if got.Status != "queued" || got.Error != "" || got.Stage != core.Testing {
		t.Fatalf("failed demand not resumed: %+v", got)
	}
	events, _ := e.Store.Events(d.ID, 0)
	last := events[len(events)-1]
	if last.Kind != "limits" || !strings.Contains(last.Message, "Ana") || !strings.Contains(last.Message, "etapa de 5 para 120 min") || !strings.Contains(last.Message, "unit de 60 para 2400 s") || !strings.Contains(last.Message, "retomada") {
		t.Fatal(last)
	}
	if _, err = e.ApplyLimits(d.ID, "Ana"); err == nil {
		t.Fatal("applied twice")
	}
	// A paused demand stays paused; a finished one is refused.
	got.Status = "paused"
	e.Store.Put("demand", d.ID, got)
	p.StageTimeoutMinutes = 200
	e.Store.Put("product", p.ID, p)
	if got, err = e.ApplyLimits(d.ID, "Ana"); err != nil || got.Status != "paused" || got.Product.StageTimeoutMinutes != 200 {
		t.Fatal(got.Status, err)
	}
	got.Status = "pr_open"
	e.Store.Put("demand", d.ID, got)
	p.StageTimeoutMinutes = 90
	e.Store.Put("product", p.ID, p)
	if _, err = e.ApplyLimits(d.ID, "Ana"); err == nil {
		t.Fatal("finished demand changed")
	}
}

// stopRunner has stages that last until the controller stops.
type stopRunner struct {
	*fakeRunner
	started chan struct{}
}

func (s *stopRunner) Execute(ctx context.Context, r runner.Request) (runner.Result, error) {
	close(s.started)
	<-ctx.Done()
	return runner.Result{}, ctx.Err()
}

// A controller that stops in the middle of a stage does not fail the demand nor call a human:
// the demand stays as running and the next start queues it again.
func TestControllerStopDoesNotFailTheDemand(t *testing.T) {
	e, base, _ := boardFixture(t)
	putDemand(t, e, base, "d1", func(*core.Demand) {})
	s := &stopRunner{fakeRunner: &fakeRunner{}, started: make(chan struct{})}
	e.Runner = s
	ctx, cancel := context.WithCancel(context.Background())
	e.Tick(ctx)
	<-s.started
	cancel()
	e.wg.Wait()
	d := load(t, e, "d1")
	if d.Status != "running" || d.Error != "" || strings.Contains(eventKinds(t, e, "d1"), "error") {
		t.Fatalf("stopped controller failed the demand: %s %q %s", d.Status, d.Error, eventKinds(t, e, "d1"))
	}
	if err := e.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d = load(t, e, "d1"); d.Status != "queued" || d.Stage != core.Analysis {
		t.Fatalf("not queued again: %+v", d)
	}
}

// An attachment sent by mistake leaves the demand at any point, except while a stage executes
// with it: in the backlog as an edit of the request, later with the removal recorded.
func TestRemoveAttachmentInTheBacklogAndAfterIt(t *testing.T) {
	e, d, _, _, _ := fixture(t)
	if _, _, err := e.RemoveAttachment(d.ID, "Ana"); !errors.Is(err, ErrNoAttachment) {
		t.Fatal(err)
	}
	if _, _, err := e.RemoveAttachment("nao-existe", "Ana"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	attach := func(status, started string) {
		t.Helper()
		var current core.Demand
		e.Store.Get("demand", d.ID, &current)
		current.Attachment, current.AttachmentRemoved, current.Status, current.StartedAt = &core.Attachment{ID: "z1", Name: "material.zip"}, nil, status, started
		if err := e.Store.Put("demand", d.ID, current); err != nil {
			t.Fatal(err)
		}
	}
	lastEvent := func() string {
		t.Helper()
		events, _ := e.Store.Events(d.ID, 0)
		return events[len(events)-1].Kind + ": " + events[len(events)-1].Message
	}
	attach("queued", "")
	old, got, err := e.RemoveAttachment(d.ID, "Ana")
	if err != nil || old.Attachment == nil || got.Attachment != nil || got.AttachmentRemoved != nil {
		t.Fatalf("backlog: %v %+v", err, got)
	}
	if lastEvent() != "edited: Pedido editado por Ana: anexo removido (material.zip)." {
		t.Fatal(lastEvent())
	}
	attach("running", core.Now())
	e.active[d.ID] = active{cancel: func() {}}
	old, got, err = e.RemoveAttachment(d.ID, "Ana")
	if !errors.Is(err, ErrAttachmentInUse) || old.Attachment == nil || got.Attachment == nil {
		t.Fatal("removed while a stage executes with it:", err)
	}
	delete(e.active, d.ID)
	old, got, err = e.RemoveAttachment(d.ID, "Ana")
	if err != nil || old.Attachment == nil || got.Attachment != nil {
		t.Fatalf("after the backlog: %v %+v", err, got)
	}
	if r := got.AttachmentRemoved; r == nil || r.Name != "material.zip" || r.By != "Ana" || r.At == "" {
		t.Fatalf("%+v", r)
	}
	var saved core.Demand
	e.Store.Get("demand", d.ID, &saved)
	if saved.Attachment != nil || saved.AttachmentRemoved == nil || saved.Status != got.Status || saved.Stage != got.Stage {
		t.Fatalf("%+v", saved)
	}
	if lastEvent() != "edited: Anexo removido por Ana depois do início da demanda (material.zip): as próximas etapas não o recebem." {
		t.Fatal(lastEvent())
	}
}

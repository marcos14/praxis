package engine

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/attachment"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
)

type prerequisiteRunner struct {
	*fakeRunner
	answer   func(context.Context, runner.Request, *core.Report) error
	requests []runner.Request
	gateEnvs []runner.TestEnv
}

func (f *prerequisiteRunner) Execute(ctx context.Context, r runner.Request) (runner.Result, error) {
	f.requests = append(f.requests, r)
	result, err := f.fakeRunner.Execute(ctx, r)
	result.Report.Prerequisites = &core.PrerequisiteReport{}
	if f.answer != nil {
		err = f.answer(ctx, r, &result.Report)
	}
	return result, err
}
func (f *prerequisiteRunner) Check(ctx context.Context, d core.Demand, ws string, c core.Check, w io.Writer) (core.CheckResult, error) {
	f.gateEnvs = append(f.gateEnvs, runner.TestEnvFrom(ctx))
	return f.fakeRunner.Check(ctx, d, ws, c, w)
}

func prerequisiteProfile(t *testing.T, e *Engine, d *core.Demand) core.Product {
	t.Helper()
	p := d.Product
	id, err := e.Vault.Put("", core.JSON(map[string]string{"DATABASE": "CENARIO50.FDB", "PASSWORD": "private-database-secret"}))
	if err != nil {
		t.Fatal(err)
	}
	p.DatabaseProfiles = []core.DatabaseProfile{{ID: "cenario", Name: "CENARIO50", Aliases: []string{}, Env: []string{"DATABASE", "PASSWORD"}, EnvID: id, Revision: "profile-revision-1"}}
	if err = e.Store.Put("product", p.ID, p); err != nil {
		t.Fatal(err)
	}
	d.Description = "Validar os dados na base CENARIO50.FDB."
	return p
}

// checkedNeed is a database the stage verified, with the check recorded in the item.
func checkedNeed(reference string) core.DatabaseNeed {
	return core.DatabaseNeed{Reference: reference, ProfileID: "cenario", Reason: "Consulta na base do caso", Status: core.DatabaseVerified, CheckCommand: "isql -q -i identidade.sql", CheckResult: "banco conectado: CENARIO50"}
}
func prerequisiteStep(t *testing.T, e *Engine, d *core.Demand, a core.Agent) {
	t.Helper()
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	if err := e.Store.Put("demand", d.ID, d); err != nil {
		t.Fatal(err)
	}
}
func prerequisiteZip(t *testing.T, files map[string]string) (core.Attachment, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "material.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for name, body := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, body)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	meta, err := attachment.Inspect(p, attachment.FromEnv())
	if err != nil {
		t.Fatal(err)
	}
	meta.Name = "material.zip"
	return meta, p
}
func prerequisiteCommit(p string) func(string) error {
	return func(dest string) error {
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dest, b, 0600)
	}
}

// unnamedDatabase is a request that names no database of the catalog.
const unnamedDatabase = "Validar os dados na base do caso."

func TestPrerequisiteSelectionRepeatsWithCurrentCatalogAndSameGateProfile(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	// About the round at the end of testing: without the checks once per commit (decision 93).
	setCommitChecks(e, "off")
	prerequisiteProfile(t, e, d)
	// Without a database named in the request nor a default, the stage still selects.
	d.Description = unnamedDatabase
	if len(d.Product.DatabaseProfiles) != 0 {
		t.Fatal("test needs frozen catalog absent")
	}
	r := &prerequisiteRunner{fakeRunner: f}
	r.answer = func(ctx context.Context, req runner.Request, out *core.Report) error {
		available := req.Demand.DatabaseSelection != nil
		if !strings.Contains(req.Prompt, "CENARIO50") || strings.Contains(req.Prompt, "private-database-secret") {
			t.Fatal("catalog missing or secret in prompt")
		}
		if available && runner.TestEnvFrom(ctx)["PASSWORD"] != "private-database-secret" {
			t.Fatal("selected runtime missing")
		}
		if !available && len(runner.TestEnvFrom(ctx)) != 0 {
			t.Fatal("unselected profile was injected")
		}
		need := checkedNeed("CENARIO50.FDB")
		if !available {
			need.Status, need.CheckCommand, need.CheckResult = core.DatabaseUnavailable, "", ""
		}
		out.Prerequisites.Databases = []core.DatabaseNeed{need}
		if !available {
			out.Verdict = "blocked"
		}
		// Exercise the collector's redaction without weakening it for public metadata.
		masked := security.Redact(core.JSON(out), runner.TestEnvFrom(ctx).Values()...)
		return json.Unmarshal([]byte(masked), out)
	}
	e.Runner = r
	prerequisiteStep(t, e, d, a)
	if d.Stage != core.Analysis || d.Status != "queued" || d.DatabaseSelection == nil || d.Prerequisites != nil || d.Iteration != 1 {
		t.Fatalf("first selection approved or held: %+v", d)
	}
	for _, stage := range []core.Stage{core.Analysis, core.Development, core.Testing, core.Review, core.Publish} {
		if d.Stage != stage {
			t.Fatalf("got stage %s, want %s", d.Stage, stage)
		}
		prerequisiteStep(t, e, d, a)
	}
	if d.Status != "pr_open" || pub.calls != 1 || len(r.gateEnvs) != 1 || r.gateEnvs[0]["DATABASE"] != "CENARIO50.FDB" {
		t.Fatal("pipeline did not use selected runtime", d.Status, pub.calls, r.gateEnvs)
	}
	if d.TestedInputs == nil || d.TestedInputs.ProfileID != "cenario" || d.ReviewedInputs == nil {
		t.Fatal("observed binding missing")
	}
}

func TestPrerequisiteAvailableFalseStopsBugBeforeBusinessRule(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	prerequisiteProfile(t, e, d)
	d.Kind = core.Bug
	r := &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, _ runner.Request, out *core.Report) error {
		out.Verdict = "blocked"
		out.BusinessRule = &core.BusinessRule{Changes: core.RuleNo, CurrentRule: "Regra atual", Source: "Código", Change: "Restaura cálculo"}
		out.Preexisting = []core.Preexisting{{Problem: "Falha anterior", Where: "rotina", Reproduce: "Execute a verificação", Impact: "Impede a verificação", Checks: []string{"unit"}}}
		out.Prerequisites.Databases = []core.DatabaseNeed{{Reference: "CENARIO50", ProfileID: "cenario", Reason: "Conexão necessária", Status: core.DatabaseUnavailable, CheckCommand: "isql -q", CheckResult: "conexão recusada"}}
		return nil
	}}
	e.Runner = r
	prerequisiteStep(t, e, d, a)
	prerequisiteStep(t, e, d, a)
	if d.Status != core.PrerequisitesPending || d.RuleBlock != nil || d.Stage != core.Analysis || d.Iteration != 1 {
		t.Fatalf("connection unavailable was approved or misclassified: %+v", d)
	}
}

func TestPrerequisiteFilePassedStillWaitsAndSupplementMustBeRechecked(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	original := []string{d.Title, d.Description, d.Acceptance}
	mode := "missing"
	r := &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, req runner.Request, out *core.Report) error {
		if mode == "omitted" {
			out.Prerequisites = nil
			return nil
		}
		n := core.FileNeed{Reference: "cliente.xml", Reason: "Entrada específica do cliente", Source: "missing"}
		if mode == "received" {
			n.Source, n.Path, n.SupplementID = "supplement", "cliente.xml", req.Demand.Supplements[0].Attachment.ID
		}
		out.Prerequisites.Files = []core.FileNeed{n}
		return nil
	}}
	e.Runner = r
	prerequisiteStep(t, e, d, a)
	if d.Status != core.PrerequisitesPending || d.Stage != core.Analysis {
		t.Fatal("passed with missing input advanced", d.Status)
	}
	meta, p := prerequisiteZip(t, map[string]string{"cliente.xml": "<documento>real enviado</documento>"})
	updated, err := e.AppendPrerequisiteSupplement(d.ID, d.Prerequisites.Revision, []string{d.Prerequisites.Items[0].ID}, meta, Actor{Kind: ActorHuman, Name: "Pessoa", Permissions: []string{core.PermDemandsCreate}}, prerequisiteCommit(p))
	if err != nil {
		t.Fatal(err)
	}
	*d = updated
	if d.Status != core.PrerequisitesPending {
		t.Fatal("upload approved input")
	}
	updated, err = e.RecheckPrerequisites(d.ID, d.Prerequisites.Revision, "", "Pessoa")
	if err != nil {
		t.Fatal(err)
	}
	*d = updated
	mode = "omitted"
	prerequisiteStep(t, e, d, a)
	if d.Status != core.PrerequisitesPending {
		t.Fatal("omitted contract discharged pending input")
	}
	updated, err = e.RecheckPrerequisites(d.ID, d.Prerequisites.Revision, "Confira cliente.xml no complemento enviado.", "Pessoa")
	if err != nil {
		t.Fatal(err)
	}
	*d = updated
	mode = "received"
	prerequisiteStep(t, e, d, a)
	if d.Stage != core.Development || d.Prerequisites.State != "resolved" {
		t.Fatal("received input not rechecked", d.Status, d.Stage)
	}
	if core.JSON(original) != core.JSON([]string{d.Title, d.Description, d.Acceptance}) || d.Attachment != nil {
		t.Fatal("original request changed")
	}
	runs, _ := e.Store.Runs(d.ID)
	found := false
	for _, run := range runs {
		for _, v := range run.VerifiedInputs {
			if v.Path == "cliente.xml" && len(v.SHA256) == 64 {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("controller file hash missing")
	}
}

func TestPrerequisiteCheckingSurvivesOperationalFailureAndCannotMove(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	it := prerequisiteItem("file", "entrada.xml", "Material necessário", "Ausente", "")
	e.holdPrerequisites(d, core.Run{Stage: core.Analysis}, []core.PrerequisiteItem{it})
	e.Store.Put("demand", d.ID, d)
	next, err := e.RecheckPrerequisites(d.ID, d.Prerequisites.Revision, "O arquivo já está no repositório: confira exemplos/entrada.xml.", "Pessoa")
	if err != nil {
		t.Fatal(err)
	}
	*d = next
	e.Runner = &prerequisiteRunner{fakeRunner: f, answer: func(context.Context, runner.Request, *core.Report) error { return errors.New("harness interrompido") }}
	if err = e.Step(context.Background(), d, a); err == nil {
		t.Fatal("expected interruption")
	}
	d.Status = "failed"
	e.Store.Put("demand", d.ID, d)
	actor := Actor{Kind: ActorHuman, Name: "Pessoa", Permissions: []string{core.PermDemandsOperate, core.PermDemandsDecide}}
	next, err = e.Execute(context.Background(), Action{Kind: core.ActResume, Demand: d.ID}, actor)
	if err != nil || next.Status != "queued" || next.Prerequisites.State != "checking" {
		t.Fatal("authorized reconference cannot recover", err, next.Status)
	}
	if _, err = e.Move(d.ID, core.MoveTesting, "Pular análise", "Pessoa"); !errors.Is(err, ErrPrerequisiteNotReady) {
		t.Fatal("move bypassed hold", err)
	}
	if _, err = e.Execute(context.Background(), Action{Kind: core.ActMoreCycles, Demand: d.ID, N: 1}, actor); !errors.Is(err, ErrPrerequisiteNotReady) {
		t.Fatal("cycles bypassed reconference", err)
	}
}

func TestPrerequisitePublicationRejectsChangedProfileAndOriginalAttachment(t *testing.T) {
	for _, change := range []string{"rotation", "removal", "attachment"} {
		t.Run(change, func(t *testing.T) {
			e, d, _, _, pub := fixture(t)
			p := prerequisiteProfile(t, e, d)
			d.DatabaseSelection = &core.DatabaseSelection{ProfileID: "cenario", Reference: "CENARIO50"}
			meta, file := prerequisiteZip(t, map[string]string{"original.xml": "<original/>"})
			meta.ID = "original"
			d.Attachment = &meta
			if err := prerequisiteCommit(file)(core.AttachmentPath(e.Root, *d)); err != nil {
				t.Fatal(err)
			}
			captured := e.captureDemandEnvironment(context.Background(), p, *d).Value(reservedEnvironmentKey{}).(reservedEnvironment)
			d.TestedInputs, d.ReviewedInputs = &captured.binding, &captured.binding
			d.Stage = core.Publish
			d.TestedSHA, d.ReviewedSHA = "candidate", "candidate"
			switch change {
			case "rotation":
				p.DatabaseProfiles[0].Revision = "rotated"
			case "removal":
				p.DatabaseProfiles = nil
			case "attachment":
				d.Attachment = nil
				d.AttachmentRemoved = &core.AttachmentRemoval{At: core.Now()}
			}
			e.Store.Put("product", p.ID, p)
			if err := e.validateInputPublication(d); !errors.Is(err, errPrerequisiteInputsChanged) {
				t.Fatal("stale inputs accepted", err)
			}
			if pub.calls != 0 || d.TestedSHA != "" || d.ReviewedSHA != "" {
				t.Fatal("stale evidence survived")
			}
			if change == "removal" && d.Status != core.PrerequisitesPending {
				t.Fatal("deleted profile fell back")
			}
			if change != "removal" && (d.Status != "queued" || d.Stage != core.Testing) {
				t.Fatal("changed inputs did not request fresh tests", d.Status, d.Stage)
			}
		})
	}
}

func TestPrerequisiteRotationRevalidatesBeforeReviewAndDeletionPreventsPublication(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	p := prerequisiteProfile(t, e, d)
	r := &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, req runner.Request, out *core.Report) error {
		out.Prerequisites.Databases = []core.DatabaseNeed{checkedNeed("CENARIO50")}
		return nil
	}}
	e.Runner = r
	for d.Stage != core.Review {
		prerequisiteStep(t, e, d, a)
	}
	count := len(r.requests)
	p.DatabaseProfiles[0].Revision = "rotation-2"
	e.Store.Put("product", p.ID, p)
	prerequisiteStep(t, e, d, a)
	if d.Stage != core.Testing || d.TestedSHA != "" || len(r.requests) != count {
		t.Fatal("review used stale database identity")
	}
	prerequisiteStep(t, e, d, a)
	prerequisiteStep(t, e, d, a)
	if d.Stage != core.Publish {
		t.Fatal("revalidation did not finish", d.Stage)
	}
	p.DatabaseProfiles = nil
	e.Store.Put("product", p.ID, p)
	prerequisiteStep(t, e, d, a)
	if d.Status != core.PrerequisitesPending || pub.calls != 0 {
		t.Fatal("removed profile published or fell back", d.Status, pub.calls)
	}
}

func TestPrerequisiteRedactedPublicIdentityRequiresExactRequest(t *testing.T) {
	e, d, _, _, _ := fixture(t)
	p := prerequisiteProfile(t, e, d)
	env := runner.TestEnv{"DATABASE": "CENARIO50.FDB", "PROFILE": "cenario"}
	n := core.DatabaseNeed{Reference: "[REDACTED]", ProfileID: "[REDACTED]", Reason: "Consulta", Status: core.DatabaseVerified}
	r := restorePublicDatabaseNeed(*d, p, core.Run{}, n, env)
	if r.Reference != "CENARIO50.FDB" && r.Reference != "CENARIO50" || r.ProfileID != "cenario" {
		t.Fatal("public alias in request was not recovered", r)
	}
	d.Description = "Base OUTRA.FDB."
	if got := restorePublicDatabaseNeed(*d, p, core.Run{}, n, env); got.ProfileID != "[REDACTED]" {
		t.Fatal("id alone authorized unrelated database", got)
	}
}

func TestPrerequisiteRepositoryFileUsesOriginCommit(t *testing.T) {
	e, d, _, _, _ := fixture(t)
	if err := e.Git.Prepare(context.Background(), d, ""); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(d.Workspace, "README.md"), []byte("substituição não versionada"), 0600)
	os.WriteFile(filepath.Join(d.Workspace, "inventado.xml"), []byte("<sintetico/>"), 0600)
	hash, err := e.fileInput(context.Background(), *d, core.FileNeed{Source: "repository", Path: "README.md"})
	want := sha256.Sum256([]byte("test product\n"))
	if err != nil || hash != hex.EncodeToString(want[:]) {
		t.Fatal("origin file unreadable or replaced", hash, err)
	}
	if _, err = e.fileInput(context.Background(), *d, core.FileNeed{Source: "repository", Path: "inventado.xml"}); err == nil {
		t.Fatal("generated file counted as original fixture")
	}
}

func TestPrerequisiteMultipleBasesAndEmptyVaultFailClosed(t *testing.T) {
	e, d, _, _, _ := fixture(t)
	p := prerequisiteProfile(t, e, d)
	second := p.DatabaseProfiles[0]
	second.ID, second.Name = "segunda", "SEGUNDA"
	p.DatabaseProfiles = append(p.DatabaseProfiles, second)
	e.Store.Put("product", p.ID, p)
	report := core.Report{Prerequisites: &core.PrerequisiteReport{Databases: []core.DatabaseNeed{{Reference: "CENARIO50", ProfileID: "cenario", Reason: "Primeiro critério"}, {Reference: "SEGUNDA", ProfileID: "segunda", Reason: "Segundo critério"}}}}
	missing, selected := e.evaluatePrerequisites(context.Background(), *d, &core.Run{}, report)
	if len(missing) != 2 || selected != nil || !strings.Contains(missing[0].Detail, "múltiplas") {
		t.Fatal("chose arbitrary database", missing, selected)
	}
	p.DatabaseProfiles = p.DatabaseProfiles[:1]
	p.DatabaseProfiles[0].Env = nil
	p.DatabaseProfiles[0].EnvID = ""
	e.Store.Put("product", p.ID, p)
	report.Prerequisites.Databases = report.Prerequisites.Databases[:1]
	missing, selected = e.evaluatePrerequisites(context.Background(), *d, &core.Run{}, report)
	if len(missing) == 0 || selected != nil {
		t.Fatal("public alias proved readiness without vault")
	}
}

func TestPrerequisiteDevelopmentPreservesCodeAndManualClosure(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	r := &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, req runner.Request, out *core.Report) error {
		if req.Run.Stage == core.Development {
			os.WriteFile(filepath.Join(req.Workspace, "cliente.xml"), []byte("<sintetico/>"), 0600)
			out.Verdict = "blocked"
			out.Prerequisites.Files = []core.FileNeed{{Reference: "cliente.xml", Reason: "Validar código entregue", Source: "missing"}}
		}
		return nil
	}}
	e.Runner = r
	prerequisiteStep(t, e, d, a)
	prerequisiteStep(t, e, d, a)
	if d.Status != core.PrerequisitesPending || d.CandidateSHA == d.BaseSHA || d.TestedSHA != "" {
		t.Fatal("unfinished work lost or approved", d.Status)
	}
	if content, err := os.ReadFile(filepath.Join(d.Workspace, "feature.txt")); err != nil || !strings.Contains(string(content), "implemented") {
		t.Fatal("canonical controller delivery missing", err)
	}
	if _, err := e.fileInput(context.Background(), *d, core.FileNeed{Reference: "cliente.xml", Source: "repository", Path: "cliente.xml"}); err == nil {
		t.Fatal("preserved synthetic input became a trusted original fixture")
	}
	next, err := e.Move(d.ID, core.MoveDone, "Continuar manualmente fora da plataforma", "Pessoa")
	if err != nil {
		t.Fatal(err)
	}
	*d = next
	prerequisiteStep(t, e, d, a)
	if d.Status != core.Closed || pub.calls != 0 {
		t.Fatal("manual closure was held or opened PR", d.Status, pub.calls)
	}
}

func TestPrerequisiteUploadKeepsQuestionAndRecheckAnswersWithoutApproval(t *testing.T) {
	s := questionFixture(t)
	s.e.holdPrerequisites(s.d, core.Run{Stage: core.Analysis}, []core.PrerequisiteItem{prerequisiteItem("file", "cliente.xml", "Entrada específica", "Ausente", "")})
	s.e.Store.Put("demand", s.d.ID, s.d)
	q, ok := s.e.CurrentQuestion(*s.d)
	if !ok || q.Situation != core.SitPrerequisites {
		t.Fatal("prerequisite question missing", q)
	}
	meta, p := prerequisiteZip(t, map[string]string{"cliente.xml": "<documento/>"})
	actor := Actor{Kind: ActorHuman, Name: "Ana", UserID: "ana", Permissions: []string{core.PermDemandsCreate, core.PermDemandsOperate}}
	d, err := s.e.AppendPrerequisiteSupplement(s.d.ID, s.d.Prerequisites.Revision, []string{s.d.Prerequisites.Items[0].ID}, meta, actor, prerequisiteCommit(p))
	if err != nil {
		t.Fatal(err)
	}
	if current, ok := s.e.CurrentQuestion(d); !ok || current.ID != q.ID {
		t.Fatal("upload answered question")
	}
	d, err = s.e.Execute(context.Background(), Action{Kind: core.ActRecheckPrerequisites, Demand: d.ID, Revision: d.Prerequisites.Revision}, actor)
	if err != nil {
		t.Fatal(err)
	}
	s.e.Store.Get(core.QuestionKind, q.ID, &q)
	if q.Status != core.QuestionAnswered || d.Status != "queued" || d.Prerequisites.State != "checking" || d.Prerequisites.ResolvedAt != "" {
		t.Fatal("recheck did not record answer or approved without execution", q.Status, d.Status)
	}
}

// selectedDemand runs the first selection: the next run carries the profile in its binding.
// The request names no catalog database, so the stage declares it (no selection before the run).
func selectedDemand(t *testing.T, e *Engine, d *core.Demand, a core.Agent) {
	t.Helper()
	d.Description = unnamedDatabase
	prerequisiteStep(t, e, d, a)
	if d.DatabaseSelection == nil || d.Status != "queued" || d.Prerequisites != nil {
		t.Fatalf("first selection missing: %+v", d)
	}
}

// Card 2106: the analysis checked the database and wrote the check in the item, with no tests.
func TestPrerequisiteVerifiedItemNeedsNoPassedTest(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	prerequisiteProfile(t, e, d)
	e.Runner = &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, _ runner.Request, out *core.Report) error {
		out.Tests = nil
		out.Prerequisites.Databases = []core.DatabaseNeed{checkedNeed("CENARIO50")}
		return nil
	}}
	selectedDemand(t, e, d, a)
	prerequisiteStep(t, e, d, a)
	if d.Stage != core.Development || d.Status == core.PrerequisitesPending || d.Prerequisites != nil {
		t.Fatalf("verified database held without a passed test: %+v", d.Prerequisites)
	}
}

// Card 1924: a defect found by the tester goes back to development, proof or not.
func TestPrerequisiteChangesRequestedFollowsReworkWithVerifiedDatabase(t *testing.T) {
	for _, proof := range []bool{true, false} {
		t.Run(fmt.Sprint("proof=", proof), func(t *testing.T) {
			e, d, a, f, _ := fixture(t)
			prerequisiteProfile(t, e, d)
			e.Runner = &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, req runner.Request, out *core.Report) error {
				need := checkedNeed("CENARIO50")
				if req.Run.Stage == core.Testing {
					out.Verdict = "changes_requested"
					out.Summary = "A gravação do pedido falha na navegação."
					out.Tests = []core.TestEvidence{{Name: "navegação", Command: "npx playwright test pedido", Status: "failed"}}
					groundedRequest(out)
					if !proof {
						need.CheckCommand, need.CheckResult = "", ""
					}
				}
				out.Prerequisites.Databases = []core.DatabaseNeed{need}
				return nil
			}}
			selectedDemand(t, e, d, a)
			for i := 0; d.Stage != core.Testing; i++ {
				if i > 5 {
					t.Fatal("testing not reached", d.Stage, d.Status)
				}
				prerequisiteStep(t, e, d, a)
			}
			prerequisiteStep(t, e, d, a)
			if d.Status == core.PrerequisitesPending || d.Prerequisites != nil || d.Stage != core.Development || d.Iteration != 2 {
				t.Fatalf("real defect became a database hold: %s %s %d %+v", d.Status, d.Stage, d.Iteration, d.Prerequisites)
			}
		})
	}
}

// Card 1608: a round that does not use the selected database, or does not mention it, goes on.
func TestPrerequisiteNotNeededAndOmittedSelectionDoNotHold(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	prerequisiteProfile(t, e, d)
	e.Runner = &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, req runner.Request, out *core.Report) error {
		switch req.Run.Stage {
		case core.Analysis:
			out.Prerequisites.Databases = []core.DatabaseNeed{checkedNeed("CENARIO50")}
		case core.Development, core.Review:
			out.Prerequisites.Databases = []core.DatabaseNeed{{Reference: "CENARIO50", ProfileID: "cenario", Reason: "Esta rodada não usa a base", Status: core.DatabaseNotNeeded}}
		}
		return nil
	}}
	selectedDemand(t, e, d, a)
	for _, stage := range []core.Stage{core.Analysis, core.Development, core.Testing, core.Review, core.Publish} {
		if d.Stage != stage {
			t.Fatalf("got stage %s (%s), want %s: %+v", d.Stage, d.Status, stage, d.Prerequisites)
		}
		prerequisiteStep(t, e, d, a)
	}
	if d.Status != "pr_open" || pub.calls != 1 || d.Prerequisites != nil {
		t.Fatal("not_needed or omission held the demand", d.Status, pub.calls)
	}
}

func TestPrerequisiteUnavailableWithProfileHoldsWithItsReason(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	prerequisiteProfile(t, e, d)
	e.Runner = &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, req runner.Request, out *core.Report) error {
		need := checkedNeed("CENARIO50")
		if req.Demand.DatabaseSelection != nil {
			need.Status, need.CheckResult = core.DatabaseUnavailable, "conexão recusada pelo servidor de testes"
			out.Verdict = "blocked"
		}
		out.Prerequisites.Databases = []core.DatabaseNeed{need}
		return nil
	}}
	selectedDemand(t, e, d, a)
	prerequisiteStep(t, e, d, a)
	if d.Status != core.PrerequisitesPending || len(d.Prerequisites.Items) != 1 {
		t.Fatalf("unavailable database did not hold: %+v", d.Prerequisites)
	}
	it := d.Prerequisites.Items[0]
	if it.Cause != core.CauseUnavailable || !strings.Contains(it.Detail, "declarou a base indisponível") || !strings.Contains(it.Detail, "conexão recusada") {
		t.Fatalf("generic message: %+v", it)
	}
	view := e.prerequisiteContext(*d)
	if view.Ready || len(view.Problems) != 1 || !strings.Contains(view.Problems[0], "indisponível") {
		t.Fatal("panel says ready while the database is unavailable", view.Problems)
	}
	if msg := core.PrerequisiteMessage(*d); strings.Contains(msg, "envie o material") || !strings.Contains(msg, "acesso") {
		t.Fatal("message does not fit a database item", msg)
	}
}

func TestPrerequisiteVerifiedWithoutCheckHoldsOnlyAPassedReport(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	prerequisiteProfile(t, e, d)
	e.Runner = &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, req runner.Request, out *core.Report) error {
		need := checkedNeed("CENARIO50")
		if req.Demand.DatabaseSelection != nil {
			need.CheckCommand = " "
		}
		out.Prerequisites.Databases = []core.DatabaseNeed{need}
		return nil
	}}
	selectedDemand(t, e, d, a)
	prerequisiteStep(t, e, d, a)
	if d.Status != core.PrerequisitesPending || len(d.Prerequisites.Items) != 1 {
		t.Fatalf("passed report without the check went on: %+v", d)
	}
	it := d.Prerequisites.Items[0]
	if it.Cause != core.CauseUnproven || !strings.Contains(it.Detail, "sem registrar o comando e o resultado") {
		t.Fatalf("generic message: %+v", it)
	}
	if view := e.prerequisiteContext(*d); view.Ready || len(view.Problems) != 1 || !strings.Contains(view.Problems[0], "orientação") {
		t.Fatal("panel says ready while the check is missing", view.Problems)
	}
}

// A reopened hold keeps only what the current run left unresolved, with the current text.
func TestPrerequisiteReopenedHoldDropsResolvedItem(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	prerequisiteProfile(t, e, d)
	d.DatabaseSelection = &core.DatabaseSelection{ProfileID: "cenario", Reference: "CENARIO50", SelectedAt: core.Now()}
	old := []core.PrerequisiteItem{
		prerequisiteItem("database", "CENARIO50", "Base do pedido", "base ausente, ambígua ou diferente do nome solicitado; corrija o cadastro", ""),
		prerequisiteItem("file", "entrada.xml", "Entrada do cliente", "Ausente", ""),
	}
	e.holdPrerequisites(d, core.Run{Stage: core.Analysis}, old)
	e.Store.Put("demand", d.ID, d)
	next, err := e.RecheckPrerequisites(d.ID, d.Prerequisites.Revision, "A base foi cadastrada; o XML ainda será enviado.", "Pessoa")
	if err != nil {
		t.Fatal(err)
	}
	*d = next
	e.Runner = &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, _ runner.Request, out *core.Report) error {
		out.Verdict = "blocked"
		out.Prerequisites.Databases = []core.DatabaseNeed{checkedNeed("CENARIO50")}
		out.Prerequisites.Files = []core.FileNeed{{Reference: "entrada.xml", Reason: "Entrada do cliente", Source: "missing"}}
		return nil
	}}
	prerequisiteStep(t, e, d, a)
	if d.Status != core.PrerequisitesPending || len(d.Prerequisites.Items) != 1 || d.Prerequisites.Items[0].Kind != "file" {
		t.Fatalf("resolved database came back: %+v", d.Prerequisites.Items)
	}
	if strings.Contains(core.JSON(d.Prerequisites), "base ausente") {
		t.Fatal("old text came back")
	}
}

func TestPrerequisiteDismissalRemovesRecordsAndNeverReturns(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	items := []core.PrerequisiteItem{prerequisiteItem("file", "diff integral", "Comparar a mudança", "Ausente", ""), prerequisiteItem("file", "cliente.xml", "Entrada do cliente", "Ausente", "")}
	e.holdPrerequisites(d, core.Run{Stage: core.Analysis}, items)
	e.Store.Put("demand", d.ID, d)
	ana := Actor{Kind: ActorHuman, Name: "Ana", Via: core.ViaScreen, Permissions: []string{core.PermDemandsDecide}}
	for name, actor := range map[string]Actor{
		"coordinator": {Kind: ActorCoordinator, Name: CoordinatorName, Via: core.ViaAuthorization, Permissions: []string{core.PermDemandsDecide}},
		"operate":     {Kind: ActorHuman, Name: "Bia", Permissions: []string{core.PermDemandsOperate, core.PermDemandsCreate}},
	} {
		if _, err := e.DismissPrerequisites(d.ID, d.Prerequisites.Revision, []string{items[0].ID}, "Ninguém pode enviar.", actor); !errors.Is(err, ErrForbidden) {
			t.Fatal(name, "dismissed", err)
		}
	}
	if _, err := e.DismissPrerequisites(d.ID, d.Prerequisites.Revision, []string{items[0].ID}, "  ", ana); err == nil {
		t.Fatal("dismissal without text")
	}
	if _, err := e.DismissPrerequisites(d.ID, d.Prerequisites.Revision, []string{"desconhecido"}, "Motivo", ana); !errors.Is(err, ErrPrerequisiteItem) {
		t.Fatal("unknown item dismissed", err)
	}
	if _, err := e.DismissPrerequisites(d.ID, d.Prerequisites.Revision+1, []string{items[0].ID}, "Motivo", ana); !errors.Is(err, ErrPrerequisiteRevision) {
		t.Fatal("stale revision dismissed", err)
	}
	revision := d.Prerequisites.Revision
	next, err := e.DismissPrerequisites(d.ID, revision, []string{items[0].ID}, "O diff é entregue pela plataforma.", ana)
	if err != nil {
		t.Fatal(err)
	}
	*d = next
	if d.Status != core.PrerequisitesPending || len(d.Prerequisites.Items) != 1 || d.Prerequisites.Items[0].ID != items[1].ID || d.Prerequisites.Revision <= revision {
		t.Fatalf("partial dismissal: %+v", d.Prerequisites)
	}
	if len(d.DismissedPrerequisites) != 1 || d.DismissedPrerequisites[0].By != "Ana" || d.DismissedPrerequisites[0].At == "" || d.DismissedPrerequisites[0].Item.ID != items[0].ID || len(d.HumanNotes) != 1 {
		t.Fatalf("dismissal not recorded: %+v", d.DismissedPrerequisites)
	}
	events, _ := e.Store.Events(d.ID, 0)
	marked := false
	for _, ev := range events {
		marked = marked || ev.Kind == "prerequisite_dismissed" && ev.Actor == "Ana" && strings.Contains(ev.Message, "diff integral")
	}
	if !marked {
		t.Fatal("event without author")
	}
	next, err = e.DismissPrerequisites(d.ID, d.Prerequisites.Revision, []string{items[1].ID}, "O cliente não tem o XML; comprove com o exemplo do repositório.", ana)
	if err != nil {
		t.Fatal(err)
	}
	*d = next
	if d.Status != "queued" || d.Stage != core.Analysis || d.Prerequisites.State != "resolved" || core.PrerequisitesOpen(*d) {
		t.Fatalf("closed dismissal did not queue: %s %+v", d.Status, d.Prerequisites)
	}
	r := &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, _ runner.Request, out *core.Report) error {
		out.Prerequisites.Files = []core.FileNeed{{Reference: "diff integral", Reason: "Comparar", Source: "missing"}, {Reference: "cliente.xml", Reason: "Entrada", Source: "missing"}}
		return nil
	}}
	e.Runner = r
	prerequisiteStep(t, e, d, a)
	if d.Status == core.PrerequisitesPending || d.Stage != core.Development {
		t.Fatalf("dismissed item came back: %s %+v", d.Status, d.Prerequisites)
	}
	if p := r.requests[0].Prompt; !strings.Contains(p, "ITENS DISPENSADOS") || !strings.Contains(p, "cliente.xml") {
		t.Fatal("prompt does not list dismissed items")
	}
}

func TestPrerequisiteDismissalAnswersTheQuestion(t *testing.T) {
	s := questionFixture(t)
	s.e.holdPrerequisites(s.d, core.Run{Stage: core.Analysis}, []core.PrerequisiteItem{prerequisiteItem("file", "diff integral", "Comparar", "Ausente", "")})
	s.e.Store.Put("demand", s.d.ID, s.d)
	q, ok := s.e.CurrentQuestion(*s.d)
	if !ok {
		t.Fatal("prerequisite question missing")
	}
	actor := Actor{Kind: ActorHuman, Name: "Ana", UserID: "ana", Via: core.ViaScreen, Permissions: []string{core.PermDemandsDecide}}
	if _, err := s.e.DismissPrerequisites(s.d.ID, s.d.Prerequisites.Revision, []string{s.d.Prerequisites.Items[0].ID}, "Entrega da plataforma.", actor); err != nil {
		t.Fatal(err)
	}
	s.e.Store.Get(core.QuestionKind, q.ID, &q)
	if q.Status != core.QuestionAnswered || q.AnswerAction != core.ActDismissPrerequisites {
		t.Fatal("question left open", q.Status, q.AnswerAction)
	}
}

// Rollout: a product without authorized databases never waits for a registration.
func TestPrerequisiteUncatalogedProductGoesOnWithOneNotice(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	e.Runner = &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, req runner.Request, out *core.Report) error {
		if strings.Contains(req.Prompt, "BASES AUTORIZADAS (") || !strings.Contains(req.Prompt, "não tem bases autorizadas cadastradas") {
			t.Fatal("prompt promises a catalog")
		}
		need := core.DatabaseNeed{Reference: "CENARIO50", Reason: "Base citada no pedido", Status: core.DatabaseVerified, CheckCommand: "isql -q", CheckResult: "CENARIO50"}
		if req.Run.Stage == core.Development {
			need.Status, need.CheckCommand, need.CheckResult = core.DatabaseUnavailable, "", ""
		}
		out.Prerequisites.Databases = []core.DatabaseNeed{need}
		return nil
	}}
	for d.Stage != core.Testing {
		if d.Status == core.PrerequisitesPending || d.DatabaseSelection != nil {
			t.Fatalf("uncataloged database held or selected: %+v", d.Prerequisites)
		}
		prerequisiteStep(t, e, d, a)
	}
	events, _ := e.Store.Events(d.ID, 0)
	n := 0
	for _, ev := range events {
		if ev.Kind == "prerequisites_uncataloged" {
			n++
		}
	}
	if n != 1 {
		t.Fatal("notices", n)
	}
}

// Reports recorded before the state existed are still read; a passed one without the
// check recorded in the item does not prove a selected database.
func TestPrerequisiteLegacyAvailableIsReadable(t *testing.T) {
	e, d, _, _, _ := fixture(t)
	p := prerequisiteProfile(t, e, d)
	var legacy core.Report
	if err := json.Unmarshal([]byte(`{"verdict":"passed","prerequisites":{"databases":[{"available":true,"reference":"CENARIO50","profile_id":"cenario","reason":"Consulta"},{"available":false,"reference":"CENARIO50","profile_id":"cenario","reason":"Consulta"}],"files":[]}}`), &legacy); err != nil {
		t.Fatal(err)
	}
	dbs := legacy.Prerequisites.Databases
	if dbs[0].State() != core.DatabaseVerified || dbs[1].State() != core.DatabaseUnavailable || dbs[0].Proven() || core.ValidatePrerequisites(legacy.Prerequisites) != nil {
		t.Fatal("legacy report misread", dbs)
	}
	d.DatabaseSelection = &core.DatabaseSelection{ProfileID: "cenario", Reference: "CENARIO50"}
	binding := e.captureDemandEnvironment(context.Background(), p, *d).Value(reservedEnvironmentKey{}).(reservedEnvironment).binding
	legacy.Prerequisites.Databases = dbs[:1]
	missing, selected := e.evaluatePrerequisites(context.Background(), *d, &core.Run{InputBinding: &binding}, legacy)
	if selected != nil || len(missing) != 1 || missing[0].Cause != core.CauseUnproven {
		t.Fatal("legacy proof accepted or misclassified", missing, selected)
	}
}

// An open item the new run left unproven says what is missing now: the registration is ready,
// so the old "not registered" text would make the panel read "ready" while the demand waits.
func TestPrerequisiteReopenedItemSaysWhatIsMissingNow(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	prerequisiteProfile(t, e, d)
	d.DatabaseSelection = &core.DatabaseSelection{ProfileID: "cenario", Reference: "CENARIO50", SelectedAt: core.Now()}
	old := databaseItem("CENARIO50", "Base do pedido", "base não cadastrada", "", core.CauseUncataloged)
	e.holdPrerequisites(d, core.Run{Stage: core.Analysis}, []core.PrerequisiteItem{old})
	e.Store.Put("demand", d.ID, d)
	next, err := e.RecheckPrerequisites(d.ID, d.Prerequisites.Revision, "A base foi cadastrada.", "Pessoa")
	if err != nil {
		t.Fatal(err)
	}
	*d = next
	e.Runner = &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, _ runner.Request, out *core.Report) error {
		need := checkedNeed("CENARIO50")
		need.CheckCommand, need.CheckResult = "", ""
		out.Verdict = "changes_requested"
		out.Prerequisites.Databases = []core.DatabaseNeed{need}
		return nil
	}}
	prerequisiteStep(t, e, d, a)
	if d.Status != core.PrerequisitesPending || len(d.Prerequisites.Items) != 1 {
		t.Fatalf("open item left without its check: %s %+v", d.Status, d.Prerequisites)
	}
	it := d.Prerequisites.Items[0]
	if it.ID != old.ID || it.Cause != core.CauseUnproven || strings.Contains(it.Detail, "não cadastrada") || it.ProfileID != "cenario" {
		t.Fatalf("old reason kept: %+v", it)
	}
	if view := e.prerequisiteContext(*d); view.Ready || len(view.Problems) != 1 {
		t.Fatal("panel says ready while the check is missing", view.Problems)
	}
}

// A partial dismissal leaves the demand at the same stop: its question stays open.
func TestPrerequisitePartialDismissalKeepsTheQuestion(t *testing.T) {
	s := questionFixture(t)
	items := []core.PrerequisiteItem{prerequisiteItem("file", "diff integral", "Comparar", "Ausente", ""), prerequisiteItem("file", "cliente.xml", "Entrada", "Ausente", "")}
	s.e.holdPrerequisites(s.d, core.Run{Stage: core.Analysis}, items)
	s.e.Store.Put("demand", s.d.ID, s.d)
	q, ok := s.e.CurrentQuestion(*s.d)
	if !ok {
		t.Fatal("prerequisite question missing")
	}
	actor := Actor{Kind: ActorHuman, Name: "Ana", UserID: "ana", Via: core.ViaScreen, Permissions: []string{core.PermDemandsDecide}}
	chat := actor
	chat.Conversation = true
	if _, err := s.e.DismissPrerequisites(s.d.ID, s.d.Prerequisites.Revision, []string{items[0].ID}, "Entrega da plataforma.", chat); !errors.Is(err, ErrForbidden) {
		t.Fatal("conversation dismissed", err)
	}
	if _, err := s.e.DismissPrerequisites(s.d.ID, s.d.Prerequisites.Revision, []string{items[0].ID}, "Entrega da plataforma.", actor); err != nil {
		t.Fatal(err)
	}
	s.e.Store.Get(core.QuestionKind, q.ID, &q)
	if q.Status != core.QuestionOpen {
		t.Fatal("question closed with an item still pending", q.Status)
	}
}

// secondProfile adds SEGUNDA, complete in the vault, to the catalog of p.
func secondProfile(t *testing.T, e *Engine, p *core.Product) {
	t.Helper()
	id, err := e.Vault.Put("", core.JSON(map[string]string{"DATABASE": "SEGUNDA.FDB", "PASSWORD": "second-database-secret"}))
	if err != nil {
		t.Fatal(err)
	}
	p.DatabaseProfiles = append(p.DatabaseProfiles, core.DatabaseProfile{ID: "segunda", Name: "SEGUNDA", Env: []string{"DATABASE", "PASSWORD"}, EnvID: id, Revision: "segunda-revision-1"})
	if err = e.Store.Put("product", p.ID, *p); err != nil {
		t.Fatal(err)
	}
}

func selectionEvents(t *testing.T, e *Engine, id string) []string {
	t.Helper()
	events, err := e.Store.Events(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, ev := range events {
		if ev.Kind == "database_selected" {
			out = append(out, ev.Message)
		}
	}
	return out
}

// The request names the catalog database: the first run already has its profile, proves it
// and goes on, with no second run and one event.
func TestPrerequisitePreselectionNamedInRequestRunsOnce(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	prerequisiteProfile(t, e, d)
	r := &prerequisiteRunner{fakeRunner: f}
	r.answer = func(ctx context.Context, req runner.Request, out *core.Report) error {
		s := req.Demand.DatabaseSelection
		if s == nil || s.ProfileID != "cenario" || s.Origin != core.SelectionFromRequest || runner.TestEnvFrom(ctx)["PASSWORD"] != "private-database-secret" {
			t.Fatal("first run without the profile", s, runner.TestEnvFrom(ctx).Names())
		}
		var stored core.Demand
		if e.Store.Get("demand", d.ID, &stored); stored.DatabaseSelection == nil {
			t.Fatal("selection not persisted before the run")
		}
		if !strings.Contains(req.Prompt, "selecionada automaticamente") || strings.Contains(req.Prompt, "private-database-secret") {
			t.Fatal("prompt does not say the selection is automatic, or has the secret")
		}
		out.Prerequisites.Databases = []core.DatabaseNeed{checkedNeed("CENARIO50")}
		return nil
	}
	e.Runner = r
	prerequisiteStep(t, e, d, a)
	if d.Stage != core.Development || d.Status != "queued" || d.Prerequisites != nil || len(r.requests) != 1 {
		t.Fatalf("named database ran twice or held: %s %s %d %+v", d.Stage, d.Status, len(r.requests), d.Prerequisites)
	}
	if d.DatabaseSelection == nil || d.DatabaseSelection.Reference != "CENARIO50" || d.DatabaseSelection.Origin != core.SelectionFromRequest || d.DatabaseSelection.SelectedAt == "" {
		t.Fatalf("selection: %+v", d.DatabaseSelection)
	}
	runs, _ := e.Store.Runs(d.ID)
	if len(runs) != 1 || runs[0].InputBinding == nil || runs[0].InputBinding.ProfileID != "cenario" {
		t.Fatal("first run not bound to the profile", runs)
	}
	prerequisiteStep(t, e, d, a)
	events := selectionEvents(t, e, d.ID)
	if d.Stage != core.Testing || len(events) != 1 || !strings.Contains(events[0], "citada no pedido") || !strings.Contains(events[0], "provisória") {
		t.Fatal("selection event repeated or unclear", d.Stage, events)
	}
}

// An operational failure right after the selection keeps it, with one event.
func TestPrerequisitePreselectionSurvivesOperationalFailure(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	prerequisiteProfile(t, e, d)
	fail := true
	r := &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, _ runner.Request, out *core.Report) error {
		if fail {
			return errors.New("harness interrompido")
		}
		out.Prerequisites.Databases = []core.DatabaseNeed{checkedNeed("CENARIO50")}
		return nil
	}}
	e.Runner = r
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err == nil {
		t.Fatal("expected interruption")
	}
	var stored core.Demand
	if err := e.Store.Get("demand", d.ID, &stored); err != nil || stored.DatabaseSelection == nil || stored.DatabaseSelection.Origin != core.SelectionFromRequest {
		t.Fatal("selection lost with the failure", err, stored.DatabaseSelection)
	}
	*d = stored
	fail = false
	prerequisiteStep(t, e, d, a)
	if d.Stage != core.Development || len(r.requests) != 2 || len(selectionEvents(t, e, d.ID)) != 1 {
		t.Fatal("retry selected again or did not go on", d.Stage, len(r.requests), selectionEvents(t, e, d.ID))
	}
}

// No database named: the default is selected; without a default the stage declares, as before.
func TestPrerequisitePreselectionUsesTheDefaultOnlyWhenNothingIsNamed(t *testing.T) {
	for _, marked := range []bool{true, false} {
		t.Run(fmt.Sprint("default=", marked), func(t *testing.T) {
			e, d, a, f, _ := fixture(t)
			p := prerequisiteProfile(t, e, d)
			d.Description = unnamedDatabase
			p.DatabaseProfiles[0].Default = marked
			e.Store.Put("product", p.ID, p)
			r := &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, req runner.Request, out *core.Report) error {
				need := checkedNeed("CENARIO50")
				if req.Demand.DatabaseSelection == nil {
					need.Status, need.CheckCommand, need.CheckResult = core.DatabaseUnavailable, "", ""
					out.Verdict = "blocked"
				}
				out.Prerequisites.Databases = []core.DatabaseNeed{need}
				return nil
			}}
			e.Runner = r
			for d.Stage == core.Analysis {
				if len(r.requests) > 2 {
					t.Fatal("analysis did not finish")
				}
				prerequisiteStep(t, e, d, a)
			}
			runs, events := len(r.requests), selectionEvents(t, e, d.ID)
			if marked && (runs != 1 || d.DatabaseSelection.Origin != core.SelectionFromDefault || d.DatabaseSelection.Reference != "CENARIO50" || len(events) != 1 || !strings.Contains(events[0], "padrão do produto")) {
				t.Fatal("default not selected before the run", runs, d.DatabaseSelection, events)
			}
			if !marked && (runs != 2 || d.DatabaseSelection.Origin != "" || len(events) != 1 || strings.Contains(events[0], "automaticamente")) {
				t.Fatal("selection without a default changed", runs, d.DatabaseSelection, events)
			}
		})
	}
}

// Two databases named, or the named one incomplete in the vault: nothing is selected before
// the run, and the stage declares, as before.
func TestPrerequisitePreselectionNeedsOneCompleteProfile(t *testing.T) {
	t.Run("two named", func(t *testing.T) {
		e, d, a, f, _ := fixture(t)
		p := prerequisiteProfile(t, e, d)
		secondProfile(t, e, &p)
		p.DatabaseProfiles[0].Default = true
		e.Store.Put("product", p.ID, p)
		d.Description = "Comparar CENARIO50 com SEGUNDA.FDB."
		r := &prerequisiteRunner{fakeRunner: f, answer: func(ctx context.Context, req runner.Request, _ *core.Report) error {
			if req.Demand.DatabaseSelection != nil || len(runner.TestEnvFrom(ctx)) != 0 {
				t.Fatal("chose one of two named databases", req.Demand.DatabaseSelection)
			}
			return nil
		}}
		e.Runner = r
		prerequisiteStep(t, e, d, a)
		if d.DatabaseSelection != nil || len(selectionEvents(t, e, d.ID)) != 0 {
			t.Fatal("selected", d.DatabaseSelection)
		}
	})
	t.Run("vault incomplete", func(t *testing.T) {
		e, d, a, f, _ := fixture(t)
		p := prerequisiteProfile(t, e, d)
		id, _ := e.Vault.Put("", core.JSON(map[string]string{"DATABASE": "CENARIO50.FDB"}))
		p.DatabaseProfiles[0].EnvID = id
		e.Store.Put("product", p.ID, p)
		r := &prerequisiteRunner{fakeRunner: f, answer: func(ctx context.Context, req runner.Request, out *core.Report) error {
			if req.Demand.DatabaseSelection != nil || len(runner.TestEnvFrom(ctx)) != 0 {
				t.Fatal("selected a profile incomplete in the vault")
			}
			out.Verdict = "blocked"
			out.Prerequisites.Databases = []core.DatabaseNeed{{Reference: "CENARIO50", ProfileID: "cenario", Reason: "Consulta", Status: core.DatabaseUnavailable}}
			return nil
		}}
		e.Runner = r
		prerequisiteStep(t, e, d, a)
		if d.DatabaseSelection != nil || d.Status != core.PrerequisitesPending || d.Prerequisites.Items[0].Cause != core.CauseVault || len(r.requests) != 1 {
			t.Fatalf("incomplete vault did not keep today's hold: %+v", d.Prerequisites)
		}
	})
}

// A selection the controller made before the run is provisional: the stage replaces it once.
// A selection the stage or a person made still holds when the stage asks another database.
func TestPrerequisiteAutomaticSelectionIsReplacedOnce(t *testing.T) {
	answer := func(r *prerequisiteRunner) func(context.Context, runner.Request, *core.Report) error {
		return func(ctx context.Context, req runner.Request, out *core.Report) error {
			need := checkedNeed("SEGUNDA")
			need.ProfileID = "segunda"
			if req.Demand.DatabaseSelection == nil || req.Demand.DatabaseSelection.ProfileID != "segunda" {
				out.Verdict = "blocked"
			} else if runner.TestEnvFrom(ctx)["PASSWORD"] != "second-database-secret" {
				t.Fatal("replacement ran without its profile")
			}
			out.Prerequisites.Databases = []core.DatabaseNeed{need}
			return nil
		}
	}
	t.Run("automatic", func(t *testing.T) {
		e, d, a, f, _ := fixture(t)
		p := prerequisiteProfile(t, e, d)
		secondProfile(t, e, &p)
		r := &prerequisiteRunner{fakeRunner: f}
		r.answer = answer(r)
		e.Runner = r
		prerequisiteStep(t, e, d, a)
		if d.Status != "queued" || d.Stage != core.Analysis || d.Prerequisites != nil || d.DatabaseSelection.ProfileID != "segunda" || d.DatabaseSelection.Origin != "" {
			t.Fatalf("automatic selection not replaced: %s %+v %+v", d.Status, d.DatabaseSelection, d.Prerequisites)
		}
		prerequisiteStep(t, e, d, a)
		events := selectionEvents(t, e, d.ID)
		if d.Stage != core.Development || len(r.requests) != 2 || len(events) != 2 || !strings.Contains(events[1], "no lugar da selecionada automaticamente") {
			t.Fatal("replacement did not run again", d.Stage, len(r.requests), events)
		}
	})
	t.Run("declared", func(t *testing.T) {
		e, d, a, f, _ := fixture(t)
		p := prerequisiteProfile(t, e, d)
		secondProfile(t, e, &p)
		d.DatabaseSelection = &core.DatabaseSelection{ProfileID: "cenario", Reference: "CENARIO50", SelectedAt: core.Now()}
		r := &prerequisiteRunner{fakeRunner: f}
		r.answer = answer(r)
		e.Runner = r
		prerequisiteStep(t, e, d, a)
		if d.Status != core.PrerequisitesPending || len(d.Prerequisites.Items) != 1 || d.Prerequisites.Items[0].Cause != core.CauseSelection || d.DatabaseSelection.ProfileID != "cenario" {
			t.Fatalf("declared selection changed without a person: %+v", d.Prerequisites)
		}
	})
}

// A person asks a new check naming the catalog database for an item that was not registered:
// the run gets that profile before it starts, proves it and the item leaves.
func TestPrerequisiteRecheckNoteSelectsTheNamedDatabase(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	prerequisiteProfile(t, e, d)
	d.Description = "Validar os dados na base ANTIGA."
	e.holdPrerequisites(d, core.Run{Stage: core.Analysis}, []core.PrerequisiteItem{databaseItem("ANTIGA", "Base do pedido", "base não cadastrada", "", core.CauseUncataloged)})
	e.Store.Put("demand", d.ID, d)
	next, err := e.RecheckPrerequisites(d.ID, d.Prerequisites.Revision, "Use a base CENARIO50, que é a base de testes desse caso.", "Pessoa")
	if err != nil {
		t.Fatal(err)
	}
	*d = next
	if d.DatabaseSelection != nil || d.Prerequisites.State != "checking" {
		t.Fatal("recheck selected by itself", d.DatabaseSelection)
	}
	r := &prerequisiteRunner{fakeRunner: f, answer: func(ctx context.Context, req runner.Request, out *core.Report) error {
		if s := req.Demand.DatabaseSelection; s == nil || s.Origin != core.SelectionFromRequest || runner.TestEnvFrom(ctx)["PASSWORD"] != "private-database-secret" {
			t.Fatal("note did not select the database before the run", s)
		}
		out.Prerequisites.Databases = []core.DatabaseNeed{checkedNeed("CENARIO50")}
		return nil
	}}
	e.Runner = r
	prerequisiteStep(t, e, d, a)
	if d.Stage != core.Development || d.Prerequisites.State != "resolved" || core.PrerequisitesOpen(*d) || len(r.requests) != 1 {
		t.Fatalf("named database did not resolve the item: %s %s %+v", d.Stage, d.Status, d.Prerequisites)
	}
}

// Only a run of a stage that checks its prerequisites selects: not a held demand, nor review.
func TestPrerequisitePreselectionOnlyBeforeAStageRun(t *testing.T) {
	e, d, _, _, _ := fixture(t)
	p := prerequisiteProfile(t, e, d)
	held := *d
	held.Prerequisites = &core.PrerequisiteBlock{State: "pending", Items: []core.PrerequisiteItem{databaseItem("ANTIGA", "Base", "base não cadastrada", "", core.CauseUncataloged)}}
	review := *d
	review.Stage = core.Review
	without := p
	without.DatabaseProfiles = nil
	for name, c := range map[string]struct {
		p core.Product
		d core.Demand
	}{"held": {p, held}, "review": {p, review}, "no catalog": {without, *d}} {
		if msg := e.preselectDatabase(c.p, &c.d); msg != "" || c.d.DatabaseSelection != nil {
			t.Fatal(name, "selected", msg)
		}
	}
	if msg := e.preselectDatabase(p, d); msg == "" || d.DatabaseSelection == nil {
		t.Fatal("analysis did not select")
	}
}

// The scheduler selects before it captures the environment of the run, and persists the
// demand before the event.
func TestPrerequisitePreselectionInTheSchedulerRunsOnce(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	prerequisiteProfile(t, e, d)
	team(t, e, a)
	d.Status = "queued"
	if err := e.Store.Put("demand", d.ID, d); err != nil {
		t.Fatal(err)
	}
	r := &prerequisiteRunner{fakeRunner: f, answer: func(ctx context.Context, req runner.Request, out *core.Report) error {
		if req.Demand.DatabaseSelection == nil || runner.TestEnvFrom(ctx)["PASSWORD"] != "private-database-secret" {
			t.Error("scheduled run without the profile")
		}
		out.Prerequisites.Databases = []core.DatabaseNeed{checkedNeed("CENARIO50")}
		return nil
	}}
	e.Runner = r
	got := tickDemand(t, e, d.ID)
	if got.Stage != core.Development || got.DatabaseSelection == nil || got.DatabaseSelection.Origin != core.SelectionFromRequest || len(r.requests) != 1 || len(selectionEvents(t, e, d.ID)) != 1 {
		t.Fatalf("scheduler did not select before the run: %s %s %d %+v", got.Stage, got.Status, len(r.requests), got.DatabaseSelection)
	}
}

// A selected database whose vault entry is incomplete holds before the run, saying the cause.
func TestPrerequisiteSelectedProfileIncompleteInTheVaultSaysTheCause(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	p := prerequisiteProfile(t, e, d)
	id, _ := e.Vault.Put("", core.JSON(map[string]string{"DATABASE": "CENARIO50.FDB"}))
	p.DatabaseProfiles[0].EnvID = id
	e.Store.Put("product", p.ID, p)
	d.DatabaseSelection = &core.DatabaseSelection{ProfileID: "cenario", Reference: "CENARIO50", SelectedAt: core.Now()}
	r := &prerequisiteRunner{fakeRunner: f}
	e.Runner = r
	prerequisiteStep(t, e, d, a)
	if d.Status != core.PrerequisitesPending || len(d.Prerequisites.Items) != 1 || len(r.requests) != 0 {
		t.Fatalf("incomplete vault ran or did not hold: %+v", d.Prerequisites)
	}
	if it := d.Prerequisites.Items[0]; it.Cause != core.CauseVault || !strings.HasPrefix(it.Detail, "cadastro da base: ") || !strings.Contains(core.PrerequisiteBrief(*d), "cadastro ou cofre a corrigir") {
		t.Fatalf("cause missing: %+v", it)
	}
}

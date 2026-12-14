package engine

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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

func TestPrerequisiteSelectionRepeatsWithCurrentCatalogAndSameGateProfile(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	prerequisiteProfile(t, e, d)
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
		out.Prerequisites.Databases = []core.DatabaseNeed{{Reference: "CENARIO50.FDB", ProfileID: "cenario", Reason: "Comprovar a rotina na base pedida.", Available: available}}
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
		out.Prerequisites.Databases = []core.DatabaseNeed{{Reference: "CENARIO50", ProfileID: "cenario", Reason: "Conexão necessária", Available: false}}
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
		out.Prerequisites.Databases = []core.DatabaseNeed{{Reference: "CENARIO50", ProfileID: "cenario", Reason: "Consulta na base do caso", Available: req.Demand.DatabaseSelection != nil}}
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
	n := core.DatabaseNeed{Reference: "[REDACTED]", ProfileID: "[REDACTED]", Reason: "Consulta", Available: true}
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

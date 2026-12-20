package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
)

// bookRunner is the fake executor with the evidence book: shape, by stage, gives the evidence and the
// files of the entry instead of the fake's; fix answers a reopening for a correction of the report.
type bookRunner struct {
	*fakeRunner
	shape    map[core.Stage]func(req runner.Request, res *runner.Result)
	fix      func(req runner.Request, last runner.Result) runner.Result
	requests map[core.Stage][]runner.Request
	messages []string
	last     runner.Result
}

func (b *bookRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	if b.requests == nil {
		b.requests = map[core.Stage][]runner.Request{}
	}
	b.requests[req.Run.Stage] = append(b.requests[req.Run.Stage], req)
	res, err := b.fakeRunner.Execute(ctx, req)
	if err != nil {
		return res, err
	}
	if shape := b.shape[req.Run.Stage]; shape != nil {
		res.Report.Evidence = res.Report.Evidence[:1]
		shape(req, &res)
	}
	b.last = res
	return res, nil
}

func (b *bookRunner) Repair(_ context.Context, req runner.Request, message string) (runner.Result, error) {
	b.messages = append(b.messages, message)
	if b.fix == nil {
		return runner.Result{}, errors.New("reabertura inesperada")
	}
	b.last = b.fix(req, b.last)
	return b.last, nil
}

func setEvidenceBook(e *Engine, v string) {
	s := e.settings()
	s.EvidenceBook = v
	e.Store.Put(core.SettingsKind, core.SettingsID, s)
}

// proving is development writing its automated test and proving the criteria with it (all of them
// without ids); with production, it also changes the code of the product.
func proving(production string, ids ...string) func(runner.Request, *runner.Result) {
	return func(req runner.Request, res *runner.Result) {
		os.WriteFile(filepath.Join(req.Workspace, "estoque.test.js"), []byte("test('baixa')\n"), 0644)
		if production != "" {
			os.WriteFile(filepath.Join(req.Workspace, "feature.txt"), []byte(production), 0644)
		}
		if len(ids) == 0 {
			for _, it := range core.AcceptanceItems(req.Demand) {
				ids = append(ids, it.ID)
			}
		}
		for _, id := range ids {
			res.Report.Evidence = append(res.Report.Evidence, core.Evidence{Criterion: id, Action: "node --test", Result: "passou", CriterionID: id, Basis: core.EvidenceTest, Ref: "node --test", TestFile: "estoque.test.js"})
		}
	}
}

// citing is a stage citing, for each criterion, the newest proof livro.json says it may cite, and
// running the rest; noFile keeps the tester from writing its own test.
func citing(t *testing.T, f *fakeRunner) func(runner.Request, *runner.Result) {
	return func(req runner.Request, res *runner.Result) {
		f.noTests = true
		var file struct {
			Criteria []struct {
				ID     string
				Proofs []struct {
					ID      string
					State   string
					Citable bool
				}
			}
		}
		if err := json.Unmarshal(req.Book, &file); err != nil {
			t.Fatal(err, string(req.Book))
		}
		for _, c := range file.Criteria {
			cite := ""
			for _, p := range c.Proofs {
				if p.Citable && p.State == core.BookValid {
					cite = p.ID
				}
			}
			if cite != "" {
				res.Report.Evidence = append(res.Report.Evidence, core.Evidence{Criterion: c.ID, Action: "li o teste", Result: "prova o critério", CriterionID: c.ID, Basis: core.EvidenceProof, Ref: cite})
			} else {
				res.Report.Evidence = append(res.Report.Evidence, core.Evidence{Criterion: c.ID, Action: "node --test", Result: "passou", CriterionID: c.ID, Basis: core.EvidenceRun, Ref: "node --test"})
			}
		}
	}
}

// commitWorkspace commits what changed in the workspace of d as its new candidate.
func commitWorkspace(t *testing.T, d *core.Demand) {
	t.Helper()
	for _, args := range [][]string{{"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-m", "tester"}} {
		if _, err := gitops.Run(context.Background(), d.Workspace, "", "", nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	out, err := gitops.Run(context.Background(), d.Workspace, "", "", nil, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	d.CandidateSHA = strings.TrimSpace(string(out))
}

func bookOf(t *testing.T, e *Engine, d *core.Demand) core.EvidenceBook {
	t.Helper()
	var b core.EvidenceBook
	if err := e.Store.Get(bookKind, d.ID, &b); err != nil {
		t.Fatal(err)
	}
	return b
}

func entriesOf(t *testing.T, e *Engine, d *core.Demand, stage core.Stage) []core.Run {
	t.Helper()
	runs := runsOfStage(t, e, d, stage)
	out := []core.Run{}
	for _, r := range runs {
		if !r.ChecksOnly {
			out = append(out, r)
		}
	}
	return out
}

// Development proves each criterion with its test; testing and review cite those proofs instead of
// proving again; the publication carries the proof of each criterion.
func TestEvidenceBookTestingCitesWhatDevelopmentProved(t *testing.T) {
	e, d, a, f := convergenceFixture(t)
	b := &bookRunner{fakeRunner: f}
	b.shape = map[core.Stage]func(runner.Request, *runner.Result){core.Development: proving(""), core.Testing: citing(t, f), core.Review: citing(t, f)}
	e.Runner = b
	var published *core.BookState
	e.Publisher = publisherFunc(func(d core.Demand) { published = d.Book })
	toStage(t, e, d, a, core.Publish)
	if err := e.Step(context.Background(), d, a); err != nil {
		t.Fatal(err)
	}
	book := bookOf(t, e, d)
	dev := entriesOf(t, e, d, core.Development)[0]
	if len(book.Entries) != 2 || book.Entries[0].ID != "E1" || book.Entries[0].Kind != core.EvidenceTest || book.Entries[0].Commit != dev.OutputSHA || book.Entries[0].Stage != core.Development || len(book.Entries[1].Uses) != 2 {
		t.Fatalf("%+v", book.Entries)
	}
	testing := entriesOf(t, e, d, core.Testing)[0]
	if testing.Status != "passed" || testing.Book == nil || testing.Book.Cited != 2 || testing.Book.Created != 0 || !testing.Book.Required {
		t.Fatalf("%s %+v", testing.Status, testing.Book)
	}
	review := entriesOf(t, e, d, core.Review)[0]
	if review.Book == nil || review.Book.Cited != 2 || len(review.Book.Uncovered) != 0 {
		t.Fatalf("%+v", review.Book)
	}
	if dev.Book == nil || dev.Book.Created != 2 {
		t.Fatalf("%+v", dev.Book)
	}
	p := f.prompts[core.Testing]
	if !strings.Contains(p, "LIVRO DE EVIDÊNCIAS") || !strings.Contains(p, "- CA1: válida: E1 (teste automatizado do desenvolvimento, estoque.test.js, node --test, commit") || !strings.Contains(p, "o que tem prova válida você cita e não refaz") || !strings.Contains(p, "o achado com base derruba a prova do critério") {
		t.Fatal(p)
	}
	if req := b.requests[core.Testing][0]; !strings.Contains(string(req.Book), `"citable":true`) {
		t.Fatal(string(req.Book))
	}
	if !strings.Contains(f.prompts[core.Development], "Registre uma prova por critério") {
		t.Fatal(f.prompts[core.Development])
	}
	if d.PRURL == "" || published == nil || len(published.Entries) != 2 || len(published.Gates) != 1 {
		t.Fatalf("%s %+v", d.PRURL, published)
	}
}

type publisherFunc func(core.Demand)

func (p publisherFunc) Open(_ context.Context, d core.Demand, _ []core.Run, _ string) (string, error) {
	p(d)
	return "https://forge.test/pr/1", nil
}

// An approval that leaves a criterion without a proof is corrected in the session; a run of
// development does not count for testing.
func TestEvidenceBookApprovalWithoutProofIsCorrected(t *testing.T) {
	e, d, a, f := convergenceFixture(t)
	b := &bookRunner{fakeRunner: f}
	devRun := func(req runner.Request, res *runner.Result) {
		for _, it := range core.AcceptanceItems(req.Demand) {
			res.Report.Evidence = append(res.Report.Evidence, core.Evidence{Criterion: it.ID, Action: "rodei", Result: "ok", CriterionID: it.ID, Basis: core.EvidenceRun, Ref: "node --test"})
		}
	}
	b.shape = map[core.Stage]func(runner.Request, *runner.Result){core.Development: devRun, core.Testing: func(req runner.Request, res *runner.Result) {
		f.noTests = true
		res.Report.Evidence = append(res.Report.Evidence, core.Evidence{Criterion: "CA1", Action: "li", Result: "ok", CriterionID: "CA1", Basis: core.EvidenceProof, Ref: "E1"})
	}}
	b.fix = func(req runner.Request, last runner.Result) runner.Result {
		last.Report.Evidence = []core.Evidence{last.Report.Evidence[0]}
		for _, id := range []string{"CA1", "CA2"} {
			last.Report.Evidence = append(last.Report.Evidence, core.Evidence{Criterion: id, Action: "node --test", Result: "passou", CriterionID: id, Basis: core.EvidenceRun, Ref: "node --test"})
		}
		return last
	}
	e.Runner = b
	toStage(t, e, d, a, core.Review)
	if len(b.messages) != 1 || !strings.Contains(b.messages[0], "livro de evidências: a aprovação não comprova estes critérios") || !strings.Contains(b.messages[0], "a prova E1 é uma execução do desenvolvimento") || !strings.Contains(b.messages[0], "- CA2") {
		t.Fatal(b.messages)
	}
	run := entriesOf(t, e, d, core.Testing)[0]
	if run.Status != "passed" || len(run.Repairs) != 1 || run.Book.Created != 2 || run.Book.Cited != 0 {
		t.Fatalf("%s %d %+v", run.Status, len(run.Repairs), run.Book)
	}
}

// A finding with a ground contests the proofs of its criterion; the new code of development makes
// the other proofs fall; the next testing proves only what fell and cites the new proof.
func TestEvidenceBookProofsFallWhenTheCodeChanges(t *testing.T) {
	e, d, a, f := convergenceFixture(t)
	b := &bookRunner{fakeRunner: f}
	b.shape = map[core.Stage]func(runner.Request, *runner.Result){core.Development: proving(""), core.Testing: func(req runner.Request, res *runner.Result) {
		asking(grounded("QA-01", func(f *core.Finding) { f.Basis, f.CriterionID = core.BasisCriterion, "CA1" }))(res)
	}}
	e.Runner = b
	toStage(t, e, d, a, core.Testing)
	if err := e.Step(context.Background(), d, stageAgent(a, core.Testing)); err != nil {
		t.Fatal(err)
	}
	book := bookOf(t, e, d)
	if d.Stage != core.Development || book.Entries[0].State != core.BookContested || book.Entries[0].FindingID != "QA-01" || book.Entries[1].State != core.BookValid {
		t.Fatalf("%s %+v", d.Stage, book.Entries)
	}
	if run := entriesOf(t, e, d, core.Testing)[0]; run.Book == nil || run.Book.Contested != 1 {
		t.Fatalf("%+v", run.Book)
	}
	b.shape[core.Development] = proving("feature corrected\n", "CA1")
	b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
		citing(t, f)(req, res)
		res.Report.FindingDetails = []core.Finding{grounded("QA-01", func(f *core.Finding) {
			f.State, f.Evidence, f.Basis, f.CriterionID = "confirmed", "node --test", core.BasisCriterion, "CA1"
		})}
	}
	toStage(t, e, d, a, core.Review)
	book = bookOf(t, e, d)
	if len(book.Entries) != 4 || book.Entries[1].State != core.BookFallen || book.Entries[1].FallenReason != core.FellProduction || strings.Join(book.Entries[1].FallenFiles, ",") != "feature.txt" {
		t.Fatalf("%+v", book.Entries)
	}
	if book.Entries[2].CriterionID != "CA1" || book.Entries[2].Stage != core.Development || len(book.Entries[2].Uses) != 1 || book.Entries[3].CriterionID != "CA2" || book.Entries[3].Stage != core.Testing {
		t.Fatalf("%+v", book.Entries)
	}
	runs := entriesOf(t, e, d, core.Testing)
	second := runs[0]
	for _, r := range runs {
		if r.StartedAt > second.StartedAt {
			second = r
		}
	}
	if second.Book.Fell != 1 || second.Book.FellBy[core.FellProduction] != 1 || second.Book.Cited != 1 || second.Book.Created != 1 {
		t.Fatalf("%+v", second.Book)
	}
	p := f.prompts[core.Testing]
	if !strings.Contains(p, "- CA2: sem prova válida que você possa citar; a última, E2, caiu: o código do produto mudou desde a prova: feature.txt") || !strings.Contains(p, "- CA1: válida: E3") {
		t.Fatal(p)
	}
	events, _ := e.Store.Events(d.ID, 0)
	seen := false
	for _, ev := range events {
		seen = seen || (ev.Kind == "evidence_book" && strings.Contains(ev.Message, "1 prova(s) caíram: E2 (CA2"))
	}
	if !seen {
		t.Fatal("no event of the fall")
	}
}

// A test the tester adds does not make the proofs of the others fall; changing the test of a proof
// makes that proof fall.
func TestEvidenceBookNewTestKeepsProofsChangedTestDropsIt(t *testing.T) {
	e, d, a, f := convergenceFixture(t)
	b := &bookRunner{fakeRunner: f}
	b.shape = map[core.Stage]func(runner.Request, *runner.Result){core.Development: proving(""), core.Testing: func(req runner.Request, res *runner.Result) {
		citing(t, f)(req, res)
		f.noTests = false
	}}
	e.Runner = b
	toStage(t, e, d, a, core.Review)
	state := e.refreshBook(context.Background(), *d, nil)
	if state.Entries[0].State != core.BookValid || state.Entries[1].State != core.BookValid || len(state.Fell) != 0 {
		t.Fatalf("%+v", state)
	}
	// The tester rewrote the test of development: its proofs fall.
	os.WriteFile(filepath.Join(d.Workspace, "estoque.test.js"), []byte("test('outra')\n"), 0644)
	commitWorkspace(t, d)
	state = e.refreshBook(context.Background(), *d, nil)
	if state.Entries[0].State != core.BookFallen || state.Entries[0].FallenReason != core.FellTestChanged || state.Fell[core.FellTestChanged] != 2 {
		t.Fatalf("%+v", state)
	}
}

// The other reasons of a fall: the target, the environment, the text of the criterion.
func TestEvidenceBookFallsByTargetEnvironmentAndCriterion(t *testing.T) {
	e, d, a, f := convergenceFixture(t)
	b := &bookRunner{fakeRunner: f}
	b.shape = map[core.Stage]func(runner.Request, *runner.Result){core.Development: proving("")}
	e.Runner = b
	toStage(t, e, d, a, core.Testing)
	book := bookOf(t, e, d)
	put := func(mod func(*core.BookEntry)) {
		next := book
		next.Entries = append([]core.BookEntry{}, book.Entries...)
		mod(&next.Entries[0])
		e.Store.Put(bookKind, d.ID, next)
	}
	for reason, mod := range map[string]func(*core.BookEntry){
		core.FellTarget:      func(p *core.BookEntry) { p.Target = "outro" },
		core.FellEnvironment: func(p *core.BookEntry) { p.Env = "outro" },
		core.FellCriterion:   func(p *core.BookEntry) { p.Criterion = "texto antigo" },
		core.FellCommit:      func(p *core.BookEntry) { p.Commit = strings.Repeat("0", 40) },
	} {
		put(mod)
		state := e.refreshBook(context.Background(), *d, nil)
		if state.Entries[0].State != core.BookFallen || state.Entries[0].FallenReason != reason || state.Entries[1].State != core.BookValid {
			t.Fatalf("%s %+v", reason, state.Entries)
		}
	}
}

// Off, the stages work as before: no section, no file, no record, an approval without items.
func TestEvidenceBookOffKeepsTheStagesOfBefore(t *testing.T) {
	e, d, a, f := convergenceFixture(t)
	setEvidenceBook(e, "off")
	b := &bookRunner{fakeRunner: f}
	e.Runner = b
	toStage(t, e, d, a, core.Publish)
	for _, stage := range []core.Stage{core.Development, core.Testing, core.Review} {
		if strings.Contains(f.prompts[stage], "LIVRO DE EVIDÊNCIAS") || b.requests[stage][0].Book != nil {
			t.Fatal(stage, f.prompts[stage])
		}
		if r := entriesOf(t, e, d, stage)[0]; r.Book != nil {
			t.Fatal(stage, r.Book)
		}
	}
	var book core.EvidenceBook
	if e.Store.Get(bookKind, d.ID, &book) == nil {
		t.Fatal(book)
	}
}

// A demand tested before the book is reviewed as before; a demand of tests only has no book.
func TestEvidenceBookDemandInCourseAndTestOnly(t *testing.T) {
	e, d, a, f := convergenceFixture(t)
	setEvidenceBook(e, "off")
	toStage(t, e, d, a, core.Review)
	setEvidenceBook(e, "on")
	b := &bookRunner{fakeRunner: f}
	b.shape = map[core.Stage]func(runner.Request, *runner.Result){core.Review: func(runner.Request, *runner.Result) {}}
	e.Runner = b
	if err := e.Step(context.Background(), d, stageAgent(a, core.Review)); err != nil {
		t.Fatal(err)
	}
	review := entriesOf(t, e, d, core.Review)[0]
	if d.Stage != core.Publish || review.Status != "passed" || review.Book == nil || review.Book.Required || len(b.messages) != 0 {
		t.Fatalf("%s %s %+v %v", d.Stage, review.Status, review.Book, b.messages)
	}
	if !strings.Contains(f.prompts[core.Review], "LIVRO DE EVIDÊNCIAS") {
		t.Fatal(f.prompts[core.Review])
	}
	if core.EvidenceBookApply(core.Demand{Kind: core.Test}) {
		t.Fatal("a demand of tests has no book")
	}
}

// A defect confirmed on a commit whose code did not change since stays confirmed.
func TestEvidenceBookKeepsConfirmationsWithoutNewCode(t *testing.T) {
	e, d, a, f := convergenceFixture(t)
	b := &bookRunner{fakeRunner: f}
	b.shape = map[core.Stage]func(runner.Request, *runner.Result){core.Development: proving("")}
	e.Runner = b
	toStage(t, e, d, a, core.Testing)
	d.FindingsLedger = []core.Finding{{ID: "QA-01", Kind: "defect", State: "confirmed", CandidateSHA: d.CandidateSHA}, {ID: "QA-02", Kind: "defect", State: "confirmed", CandidateSHA: strings.Repeat("0", 40)}}
	state := e.refreshBook(context.Background(), *d, nil)
	if strings.Join(state.Confirmed, ",") != "QA-01" {
		t.Fatal(state.Confirmed)
	}
}

// The flow compares the entries with the book with the ones before it.
func TestFlowEvidenceBook(t *testing.T) {
	at := "2026-12-20T10:00:00Z"
	runs := map[string][]core.Run{"d1": {
		{Stage: core.Testing, Status: "passed", FinishedAt: at, Report: &core.Report{}, Times: core.PhaseTimes{AgentMS: 600000}, Book: &core.RunBook{Created: 1, Cited: 1, Fell: 2, FellBy: map[string]int{core.FellProduction: 2}}},
		{Stage: core.Review, Status: "passed", FinishedAt: at, Report: &core.Report{}, Book: &core.RunBook{Cited: 2, Uncovered: []string{"CA2"}}},
		{Stage: core.Testing, Status: "passed", FinishedAt: at, Report: &core.Report{}, Times: core.PhaseTimes{AgentMS: 1200000}},
		{Stage: core.Development, Status: "passed", FinishedAt: at, Report: &core.Report{}},
	}}
	got := flowEvidenceBook(runs, func(time.Time) bool { return true })
	if got.Recorded.Entries[core.Testing] != 1 || *got.Recorded.CitedPerEntry[core.Review] != 2 || got.Recorded.FellBy[core.FellProduction] != 2 || got.Recorded.Uncovered != 1 || got.Recorded.Published != 1 || *got.Recorded.AgentMinutesMedian[core.Testing] != 10 {
		t.Fatalf("%+v", got.Recorded)
	}
	if got.Unrecorded.Entries[core.Testing] != 1 || got.Unrecorded.Entries[core.Development] != 0 || *got.Unrecorded.AgentMinutesMedian[core.Testing] != 20 {
		t.Fatalf("%+v", got.Unrecorded)
	}
}

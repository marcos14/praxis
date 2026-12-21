package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
)

// The evidence book of a demand (decision 94; core/book.go). The engine keeps it in its own record
// ("evidence_book", by demand: never only in the machine nor in the bench of a role, so it outlives a
// change of VM, a lost session and a change of account). At the start of development, testing, review
// and publication it refreshes the book for the candidate: a proof falls when the diff since its
// commit touches a file of the product (anything outside the test patterns), when its own test file
// changed, when the demand was integrated to another commit of the target, when the test environment
// changed or when the text of its criterion changed. It then judges the report of the stage against
// the book and records the proofs of an accepted report.

// bookKind is the kind of the record of the book in the store.
const bookKind = "evidence_book"

// bookOn says whether the book governs the stage of d.
func bookOn(d core.Demand) bool {
	return d.EvidenceBook && core.EvidenceBookApply(d) && (d.Stage == core.Development || d.Stage == core.Testing || d.Stage == core.Review || d.Stage == core.Publish)
}

func (e *Engine) loadBook(id string) core.EvidenceBook {
	var b core.EvidenceBook
	if err := e.Store.Get(bookKind, id, &b); err != nil || b.DemandID == "" {
		b = core.EvidenceBook{DemandID: id}
	}
	return b
}

// envPrint is the test environment a proof ran in: the revision of the environment of the product, the
// binding of the reserved inputs, the database selected and the commits of the sources of compilation.
func envPrint(ctx context.Context, d core.Demand) string {
	identity := struct {
		Revision string
		Binding  *core.InputBinding
		Database *core.DatabaseSelection
		Sources  []core.DemandSource
		// The revision of the reference of the environment of the demand (decision 101); empty without one.
		Environment string `json:",omitempty"`
	}{Database: d.DatabaseSelection, Environment: envRevision(ctx)}
	if reserved, ok := ctx.Value(reservedEnvironmentKey{}).(reservedEnvironment); ok {
		identity.Revision = reserved.revision
		if b := reserved.binding; b != (core.InputBinding{}) {
			identity.Binding = &b
		}
	}
	for _, s := range runner.BuildSourcesFrom(ctx) {
		identity.Sources = append(identity.Sources, s.DemandSource)
	}
	raw, _ := json.Marshal(identity)
	return reuseHash(raw)
}

// change is one file of git diff --name-status: its status and its path (the old one first, for a
// rename).
type change struct {
	status string
	paths  []string
}

// changesSince are the files that changed from commit to the candidate of d.
func changesSince(ctx context.Context, d core.Demand, commit string) ([]change, error) {
	out, err := gitops.Run(ctx, d.Workspace, "", "", nil, "diff", "--name-status", "-M", commit, d.CandidateSHA)
	if err != nil {
		return nil, err
	}
	list := []change{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			continue
		}
		list = append(list, change{status: fields[0][:1], paths: fields[1:]})
	}
	return list, nil
}

// productionFiles are the files of the product (outside the test patterns) among changes.
func productionFiles(d core.Demand, changes []change) []string {
	files := []string{}
	for _, c := range changes {
		for _, p := range c.paths {
			if !core.TestPath(d.Product.TestPatterns, p) {
				files = core.Add(files, p)
			}
		}
	}
	return files
}

// refreshBook makes the proofs of the book that no longer hold for the candidate of d fall, saves the
// book when one fell, and returns it as the stage sees it, with the official checks that passed on
// the commit (citable as gate) and the confirmations of findings that still hold.
func (e *Engine) refreshBook(ctx context.Context, d core.Demand, checks *runner.CommitChecksInput) core.BookState {
	book := e.loadBook(d.ID)
	items := core.AcceptanceItems(d)
	env := envPrint(ctx, d)
	now := core.Now()
	state := core.BookState{Env: env, Fell: map[string]int{}}
	diffs := map[string][]change{}
	since := func(commit string) ([]change, error) {
		if c, ok := diffs[commit]; ok {
			return c, nil
		}
		c, err := changesSince(ctx, d, commit)
		if err == nil {
			diffs[commit] = c
		}
		return c, err
	}
	fell := []string{}
	for i := range book.Entries {
		p := &book.Entries[i]
		if p.State != core.BookValid {
			continue
		}
		reason, files := "", []string(nil)
		it, ok := core.AcceptanceItemOf(items, p.CriterionID)
		switch {
		case !ok || core.BookCriterion(it.Text) != p.Criterion:
			reason = core.FellCriterion
		case p.Target != d.TargetSHA:
			reason = core.FellTarget
		case p.Env != env:
			reason = core.FellEnvironment
		case p.Commit != d.CandidateSHA:
			changes, err := since(p.Commit)
			if err != nil {
				reason = core.FellCommit
				break
			}
			if files = productionFiles(d, changes); len(files) > 0 {
				reason = core.FellProduction
				break
			}
			for _, c := range changes {
				if p.TestFile != "" && c.status != "A" && core.Contains(c.paths, p.TestFile) {
					reason, files = core.FellTestChanged, []string{p.TestFile}
				}
			}
		}
		if reason != "" {
			p.Fall(reason, files, now)
			state.Fell[reason]++
			fell = append(fell, fmt.Sprintf("%s (%s, %s)", p.ID, p.CriterionID, core.BookStateText(*p)))
		}
	}
	if len(fell) > 0 {
		e.Store.Put(bookKind, d.ID, book)
		e.Store.Event(d.ID, "evidence_book", fmt.Sprintf("Livro de evidências, commit %.12s: %d prova(s) caíram: %s.", d.CandidateSHA, len(fell), strings.Join(fell, "; ")))
	}
	state.Entries = book.Entries
	if checks != nil && checks.RunID != "" {
		for _, c := range checks.Checks {
			if c.Passed && !c.Skipped && !c.Waived {
				state.Gates = append(state.Gates, c.Name)
			}
		}
	}
	// A defect confirmed on a commit whose code of the product did not change since stays confirmed.
	for _, f := range d.FindingsLedger {
		if f.Kind != "defect" || f.State != "confirmed" || f.CandidateSHA == "" {
			continue
		}
		if f.CandidateSHA == d.CandidateSHA {
			state.Confirmed = append(state.Confirmed, f.ID)
			continue
		}
		if changes, err := since(f.CandidateSHA); err == nil && len(productionFiles(d, changes)) == 0 {
			state.Confirmed = append(state.Confirmed, f.ID)
		}
	}
	return state
}

// keptConfirmations are the confirmations the book keeps for the stage of d (nil without the book).
func keptConfirmations(d core.Demand) []string {
	if !bookOn(d) || d.Book == nil {
		return nil
	}
	return d.Book.Confirmed
}

// bookFacts answer the judgment from the output of the run and the workspace it delivered.
type bookFacts struct {
	ctx                 context.Context
	out                 string
	workspace, baseline string
	changed             []string
	loaded              bool
}

func (f *bookFacts) OutputFile(name string) bool { return runner.OutputArtifact(f.out, name) }

func (f *bookFacts) WorkspaceFile(path string) bool {
	path = filepath.Clean(strings.ReplaceAll(strings.TrimSpace(path), `\`, "/"))
	if path == "." || filepath.IsAbs(path) || strings.HasPrefix(path, "..") {
		return false
	}
	info, err := os.Stat(filepath.Join(f.workspace, path))
	return err == nil && info.Mode().IsRegular()
}

func (f *bookFacts) Changed(path string) bool {
	if !f.loaded {
		f.loaded = true
		if f.baseline != "" {
			_, f.changed, _ = gitops.Changes(f.ctx, f.workspace, f.baseline)
		}
	}
	return core.Contains(f.changed, path)
}

// bookRequired says whether the report of the stage of d must cover every criterion: testing always,
// review when the testing that approved the candidate kept its proofs in the book (a demand tested
// before the book is reviewed as before).
func bookRequired(d core.Demand, history []core.Run) bool {
	switch d.Stage {
	case core.Testing:
		return true
	case core.Review:
		for _, r := range history {
			if r.Stage == core.Testing && r.Status == "passed" && r.OutputSHA == d.CandidateSHA && r.Book != nil {
				return true
			}
		}
	}
	return false
}

// judgeBook judges the report of run runID of d against the book.
func (e *Engine) judgeBook(ctx context.Context, d core.Demand, runID string, report core.Report, workspace, baseline string, history []core.Run) (core.BookJudgment, error) {
	if !bookOn(d) || d.Book == nil || d.Stage == core.Publish {
		return core.BookJudgment{}, nil
	}
	facts := &bookFacts{ctx: ctx, out: filepath.Join(e.Root, "runs", runID, "output"), workspace: workspace, baseline: baseline}
	return core.JudgeBook(d, d.Stage, report, *d.Book, facts, bookRequired(d, history))
}

// recordBook keeps the proofs of the accepted report of run r in the book, with the commit they ran
// on, the uses of the proofs it cited and, when the report returns the demand for a criterion, the
// contest of that criterion's proofs. secrets are masked in what the agent wrote.
func (e *Engine) recordBook(d core.Demand, r *core.Run, report core.Report, j core.BookJudgment, required bool, secrets []string) {
	if !bookOn(d) || d.Book == nil {
		return
	}
	book := e.loadBook(d.ID)
	now := core.Now()
	commit := r.OutputSHA
	if commit == "" {
		commit = d.CandidateSHA
	}
	fresh := make([]core.BookEntry, 0, len(j.New))
	for _, p := range j.New {
		p.Ref, p.Result, p.TestFile = security.Redact(p.Ref, secrets...), security.Redact(p.Result, secrets...), security.Redact(p.TestFile, secrets...)
		p.Commit, p.Target, p.Env, p.RunID, p.Iteration, p.At = commit, d.TargetSHA, d.Book.Env, r.ID, r.Iteration, now
		fresh = append(fresh, p)
	}
	before := book.Next
	book.Record(fresh, j.Cited, core.BookUse{RunID: r.ID, Stage: r.Stage, At: now})
	contested := 0
	if report.Verdict == "changes_requested" && (r.Stage == core.Testing || r.Stage == core.Review) {
		contested = book.Contest(report.FindingDetails, now)
	}
	r.Book = &core.RunBook{Created: len(fresh), Cited: len(j.Cited), Gates: len(j.Gates), Contested: contested, Required: required}
	for reason, n := range d.Book.Fell {
		if r.Book.FellBy == nil {
			r.Book.FellBy = map[string]int{}
		}
		r.Book.FellBy[reason] += n
		r.Book.Fell += n
	}
	if r.Stage == core.Review && report.Verdict == "passed" {
		// What the publication carries: the criteria without a valid proof nor a check of the commit.
		r.Book.Uncovered = core.Uncovered(d, core.BookState{Entries: book.Entries, Gates: d.Book.Gates}, []core.Run{*r})
	}
	if len(fresh) == 0 && len(j.Cited) == 0 && contested == 0 {
		return
	}
	e.Store.Put(bookKind, d.ID, book)
	parts := []string{}
	if len(fresh) > 0 {
		ids := []string{}
		for n := before + 1; n <= book.Next; n++ {
			ids = append(ids, fmt.Sprintf("E%d", n))
		}
		parts = append(parts, fmt.Sprintf("%d prova(s) registrada(s) (%s)", len(fresh), strings.Join(ids, ", ")))
	}
	if len(j.Cited) > 0 {
		parts = append(parts, "citou "+strings.Join(j.Cited, ", ")+" sem refazer")
	}
	if len(j.Gates) > 0 {
		ids := []string{}
		for id := range j.Gates {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		parts = append(parts, "critérios pela verificação oficial do commit: "+strings.Join(ids, ", "))
	}
	if contested > 0 {
		parts = append(parts, fmt.Sprintf("%d prova(s) contestada(s) por achado que devolve a demanda", contested))
	}
	e.Store.Event(d.ID, "evidence_book", fmt.Sprintf("%s: %s.", r.Stage, strings.Join(parts, "; ")))
}

// publishedBook is the book the PR/MR shows: the proofs as the last stage left them, and the official
// checks that passed on the published commit in the testing that approved it.
func (e *Engine) publishedBook(d core.Demand, runs []core.Run) *core.BookState {
	state := &core.BookState{Entries: e.loadBook(d.ID).Entries}
	for _, r := range runs {
		if r.Stage != core.Testing || r.Status != "passed" || r.OutputSHA != d.CandidateSHA {
			continue
		}
		for _, c := range r.Checks {
			if c.Passed && !c.Skipped && !c.Waived {
				state.Gates = core.Add(state.Gates, c.Name)
			}
		}
	}
	return state
}

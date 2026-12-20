package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
)

// The rule of what returns a demand to development (decision 92; core/convergence.go), applied by
// the controller to the report of testing and review: in reportRefusal, so that a report that asks
// for corrections with no finding that returns the demand is corrected in the session (decision 84),
// and in Step, which records what the rule did and gives development only what returns the demand.

// convergenceRule says whether the rule judges the report of the current stage of d.
func convergenceRule(d core.Demand) bool {
	return d.Convergence && core.ConvergenceApplies(d) && (d.Stage == core.Testing || d.Stage == core.Review)
}

// convergenceFacts answer the rule from the output of the run and the repository of the product.
// The diff is read only when a finding needs it, once per judgment.
type convergenceFacts struct {
	ctx    context.Context
	git    *gitops.Git
	d      core.Demand
	out    string
	loaded bool
	base   string
	added  map[string]map[int]bool
}

func (f *convergenceFacts) OutputFile(name string) bool { return runner.OutputArtifact(f.out, name) }

func (f *convergenceFacts) load() {
	if f.loaded || f.git == nil {
		return
	}
	f.loaded = true
	base, err := f.git.DemandBase(f.ctx, f.d)
	if err != nil || base == "" {
		return
	}
	f.base = base
	f.added, _ = f.git.AddedLines(f.ctx, f.d, base)
}

func (f *convergenceFacts) AddedLine(path string, line int) bool {
	f.load()
	return f.added[path][line]
}

func (f *convergenceFacts) BaseLine(path string, line int) bool {
	f.load()
	return f.git != nil && f.git.LineAt(f.ctx, f.d, f.base, path, line)
}

// judge applies the rule to the report of the run runID of d. Without the rule, the report is
// returned as it came and the record is nil.
func (e *Engine) judge(ctx context.Context, d core.Demand, report core.Report, runID string) (core.Report, *core.RunConvergence, error) {
	if !convergenceRule(d) {
		return report, nil, nil
	}
	facts := &convergenceFacts{ctx: ctx, git: e.Git, d: d, out: filepath.Join(e.Root, "runs", runID, "output")}
	return core.JudgeFindings(d, report, facts)
}

// convergenceEvent tells the panel what the rule did with an accepted report: the findings that
// became observations and the ones reopened.
func (e *Engine) convergenceEvent(d core.Demand, stage core.Stage, report core.Report, rec *core.RunConvergence) {
	if rec == nil {
		return
	}
	demoted := []string{}
	for _, f := range report.FindingDetails {
		if f.Demoted != "" {
			demoted = append(demoted, fmt.Sprintf("“%s” (%s)", f.ID, f.DemotedNote))
		}
	}
	if len(demoted) > 0 {
		e.Store.Event(d.ID, "convergence", fmt.Sprintf("%s: o controlador registrou como observação, sem devolver a demanda: %s.", stage, strings.Join(demoted, "; ")))
	}
	if rec.Reopened > 0 {
		e.Store.Event(d.ID, "convergence", fmt.Sprintf("%s: %d observação(ões) registrada(s) voltaram como defeito, com base válida.", stage, rec.Reopened))
	}
}

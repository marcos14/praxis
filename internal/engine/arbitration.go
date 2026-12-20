package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
)

// The arbitration of a finding (decision 98; core/arbitration.go). At a return of testing or review, a
// finding that returns the demand by a criterion for the third time (counted since the last arbitration
// decided on that criterion), or the impasse the stage declared, goes to an arbiter before the demand
// goes back to development. The arbiter runs inside the step of the stage that returned, in a Linux
// container that only reads, with an account of the role coordination in a new conversation, and has
// arbitrationTimeout to answer.

// arbitrationTimeout is the time of the arbiter; tests shorten it.
var arbitrationTimeout = 10 * time.Minute

// Bounds of the evidence files of a finding the arbiter receives.
const (
	arbFileBytes = 64 << 10
	arbFiles     = 5
)

// arbKey is the key of the arbitration of the demand id in the work running (active).
func arbKey(id string) string { return "arbitragem:" + id }

// arbCandidate is the finding of a report to arbitrate, with what called it.
type arbCandidate struct {
	finding core.Finding
	trigger string
	returns int
}

// arbitrationCandidate is the finding of the report of run r of d to arbitrate, if any: with an impasse,
// the first finding by a criterion not arbitrated yet; otherwise the first one whose criterion returned
// the demand for the ArbitrationReturns time since the last arbitration decided on it. runs are the runs
// of d before r.
func arbitrationCandidate(d core.Demand, r core.Run, report core.Report, impasse string, runs []core.Run) (arbCandidate, bool) {
	since := map[string]time.Time{}
	for _, a := range d.Arbitrations {
		if a.Decided() {
			if at := parseStamp(a.At); at.After(since[a.CriterionID]) {
				since[a.CriterionID] = at
			}
		}
	}
	returns := func(id string) int {
		n := 1 // this entry
		for _, x := range runs {
			if x.ID == r.ID || (x.Stage != core.Testing && x.Stage != core.Review) || x.Status != "changes_requested" || x.ChecksOnly {
				continue
			}
			if !parseStamp(x.StartedAt).After(since[id]) {
				continue
			}
			if core.Contains(core.ReturnedCriteria(x), id) {
				n++
			}
		}
		return n
	}
	for _, f := range report.FindingDetails {
		if f.Kind != "defect" || f.State != "open" || f.Demoted != "" || f.Basis != core.BasisCriterion || strings.TrimSpace(f.CriterionID) == "" {
			continue
		}
		if core.ArbitrationOf(d, f) != nil {
			// Arbitrated once: a later return by it only spends a cycle.
			continue
		}
		id := strings.ToUpper(strings.TrimSpace(f.CriterionID))
		n := returns(id)
		if strings.TrimSpace(impasse) != "" {
			return arbCandidate{f, core.ArbImpasse, n}, true
		}
		if n >= core.ArbitrationReturns {
			return arbCandidate{f, core.ArbRepeated, n}, true
		}
	}
	return arbCandidate{}, false
}

// chooseArbiter is the account that arbitrates a finding found by the account finder: an account of the
// role coordination, free, that acted neither in the finding nor in the corrections (excluded), of
// another harness when there is one, or else of the same harness. choice says which.
func chooseArbiter(accounts []core.Agent, busy map[string]bool, finder core.Agent, excluded map[string]bool) (core.Agent, string, bool) {
	other, same := []core.Agent{}, []core.Agent{}
	for _, x := range accounts {
		if excluded[x.ID] || x.ID == finder.ID || !Eligible(x, core.Demand{Stage: core.Coordination}, busy) {
			continue
		}
		if x.Harness != finder.Harness {
			other = append(other, x)
		} else {
			same = append(same, x)
		}
	}
	byName := func(xs []core.Agent) {
		sort.SliceStable(xs, func(i, j int) bool { return xs[i].Name < xs[j].Name })
	}
	byName(other)
	byName(same)
	if len(other) > 0 {
		return other[0], "outro harness", true
	}
	if len(same) > 0 {
		return same[0], "outra conta do mesmo harness", true
	}
	return core.Agent{}, "", false
}

// arbitrationResult is what an arbitration at a return did: rerun, the stage that returned runs again
// (no finding returns the demand after the arbiter); extra, what development receives besides the
// findings; ran, an arbitration was attempted.
type arbitrationResult struct {
	rerun bool
	extra []string
	ran   bool
}

// arbitrate runs at a return of testing or review of d (run r by the account a, its report) under the
// arbitration: picks the finding, the account, runs the arbiter and applies what it decided.
func (e *Engine) arbitrate(parent context.Context, d *core.Demand, r *core.Run, a core.Agent, report *core.Report, impasse string) arbitrationResult {
	runs, _ := e.Store.Runs(d.ID)
	cand, ok := arbitrationCandidate(*d, *r, *report, impasse, runs)
	if !ok {
		return arbitrationResult{}
	}
	f := cand.finding
	crit := strings.ToUpper(strings.TrimSpace(f.CriterionID))
	text := ""
	for _, it := range core.AcceptanceItems(*d) {
		if strings.EqualFold(it.ID, crit) {
			text = it.Text
		}
	}
	x := core.Arbitration{ID: core.NextArbitration(*d), Trigger: cand.trigger, FindingID: f.ID, FindingTitle: clip(strings.Join(strings.Fields(f.Title), " "), 300),
		CriterionID: crit, CriterionText: clip(text, 600), Returns: cand.returns, Stage: d.Stage, Iteration: d.Iteration, RunID: r.ID,
		FinderAgent: a.ID, FinderHarness: a.Harness, At: core.Now()}
	// The accounts that acted in the finding and in its corrections do not arbitrate it.
	excluded := map[string]bool{a.ID: true}
	for _, id := range d.Authors {
		excluded[id] = true
	}
	for _, x := range runs {
		if core.Contains(core.ReturnedCriteria(x), crit) {
			excluded[x.AgentID] = true
		}
	}
	e.mu.Lock()
	accounts, _ := e.coordinationAccounts()
	busy := map[string]bool{}
	for _, w := range e.active {
		busy[w.agent] = true
	}
	arbiter, choice, found := chooseArbiter(accounts, busy, a, excluded)
	var ctx context.Context
	var cancel context.CancelFunc
	if found {
		ctx, cancel = context.WithTimeout(parent, arbitrationTimeout)
		e.active[arbKey(d.ID)] = active{agent: arbiter.ID, product: d.ProductID, arbitration: true, cancel: cancel}
	}
	e.mu.Unlock()
	if !found {
		x.Result, x.Why = core.ArbNoAccount, "nenhuma conta com o papel coordenação livre, fora das que acharam e corrigiram o achado"
		for _, old := range d.Arbitrations {
			if old.FindingID == f.ID && old.CriterionID == crit && old.Result == core.ArbNoAccount {
				// Recorded once per finding: the demand goes on counting cycles.
				return arbitrationResult{}
			}
		}
		e.recordArbitration(d, x)
		return arbitrationResult{ran: true}
	}
	x.ArbiterAgent, x.ArbiterName, x.ArbiterHarness, x.Choice = arbiter.ID, arbiter.Name, arbiter.Harness, choice
	e.Store.Event(d.ID, "arbitration", fmt.Sprintf("%s: o achado %s voltou pelo critério %s (%s); a conta %s (%s, %s) arbitra se ele vale, em até %d min.",
		x.ID, f.ID, crit, core.ArbTriggerNames[cand.trigger], arbiter.Name, arbiter.Harness, choice, int(arbitrationTimeout.Minutes())))
	start := time.Now()
	answer, runID, err := e.runArbiter(ctx, *d, arbiter, f, cand, crit, text, impasse, r, runs)
	x.ArbiterRun, x.DurationMS, x.FinishedAt = runID, time.Since(start).Milliseconds(), core.Now()
	e.mu.Lock()
	delete(e.active, arbKey(d.ID))
	why := ""
	if err != nil {
		why = e.arbiterFailure(ctx, arbiter, err)
	}
	cancel()
	e.mu.Unlock()
	if err != nil {
		x.Result, x.Why = core.ArbFailed, why
		e.recordArbitration(d, x)
		return arbitrationResult{ran: true}
	}
	x.Reason, x.Evidence = answer.Reason, answer.Evidence
	if answer.Holds {
		x.Result, x.Missing = core.ArbUpheld, answer.Missing
		e.recordArbitration(d, x)
		return arbitrationResult{ran: true, extra: []string{fmt.Sprintf("Arbitragem %s: o árbitro decidiu que o achado %s vale pelo critério %s. O que falta para o critério: %s", x.ID, f.ID, crit, clip(oneLine(answer.Missing), 1500))}}
	}
	x.Result = core.ArbOverturned
	e.recordArbitration(d, x)
	note := fmt.Sprintf("a arbitragem %s decidiu que o achado não vale pelo critério %s: %s", x.ID, crit, clip(oneLine(answer.Reason), 300))
	demote := func(fs []core.Finding) {
		for i := range fs {
			if fs[i].ID == f.ID && fs[i].Kind == "defect" {
				fs[i].Kind, fs[i].Demoted, fs[i].DemotedNote = "observation", core.DemotedArbitrated, note
			}
		}
	}
	demote(report.FindingDetails)
	demote(d.FindingsLedger)
	if c := r.Convergence; c != nil {
		if c.Blocking[core.BasisCriterion] > 0 {
			c.Blocking[core.BasisCriterion]--
		}
		if c.Demoted == nil {
			c.Demoted = map[string]int{}
		}
		c.Demoted[core.DemotedArbitrated]++
	}
	core.AddAutoDecision(d, core.AutoDecision{Kind: core.AutoArbitrated, Stage: d.Stage, Iteration: d.Iteration, RunID: r.ID, At: core.Now(), Criteria: []string{crit},
		Text: fmt.Sprintf("Arbitragem %s (%s): o achado %s “%s” não vale pelo critério %s e ficou como observação. Por quê: %s", x.ID, core.ArbTriggerNames[cand.trigger], f.ID, x.FindingTitle, crit, clip(oneLine(answer.Reason), 500))})
	blocking := 0
	for _, g := range report.FindingDetails {
		if g.Kind == "defect" && g.State == "open" && g.Demoted == "" {
			blocking++
		}
	}
	return arbitrationResult{ran: true, rerun: blocking == 0}
}

// recordArbitration keeps x in d, with its event.
func (e *Engine) recordArbitration(d *core.Demand, x core.Arbitration) {
	d.Arbitrations = append(d.Arbitrations, x)
	e.Store.Event(d.ID, "arbitration", security.Redact(core.ArbitrationLine(x)+"."))
}

// arbiterFailure is why the arbiter gave no result, in words, with what the error says of the account
// (accounts.go): a refused credential takes it out of the draw, a usage limit pauses it. Under mu.
func (e *Engine) arbiterFailure(ctx context.Context, a core.Agent, err error) string {
	var rejected rejectedAnswer
	var blocked codeBlocked
	switch {
	case credentialRefused(err):
		reason, _ := credentialInvalid(security.Redact(err.Error()))
		e.quarantine(a.ID, reason, nil)
		return "a credencial da conta " + a.Name + " foi recusada"
	case rateLimited(err):
		now := time.Now()
		_, until := usageLimit(security.Redact(err.Error()), now)
		e.pauseAccount(a.ID, until, now)
		return "a conta " + a.Name + " chegou ao limite de uso"
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Sprintf("a conta %s passou do limite de %d min", a.Name, int(arbitrationTimeout.Minutes()))
	case ctx.Err() != nil:
		return "a etapa foi interrompida durante a arbitragem"
	case errors.As(err, &rejected):
		return "o parecer da conta " + a.Name + " não seguiu o formato pedido"
	case errors.As(err, &blocked):
		return "o árbitro não conseguiu decidir: " + clip(blocked.summary, 300)
	case errors.Is(err, errNoCode):
		return errNoCode.Error()
	}
	slog.Info("arbitragem falhou", "conta", a.Name)
	return "a execução na conta " + a.Name + " terminou com erro"
}

// runArbiter runs the arbiter a on the finding f of d: the code read-only at the candidate commit, the
// diff, the evidence files of the finding, the prompt of runner.ArbitrationPrompt. It returns the
// answer checked and masked, and the id of its run (owned by the arbitration, not the demand: the
// stages of the demand never read it as theirs).
func (e *Engine) runArbiter(ctx context.Context, d core.Demand, a core.Agent, f core.Finding, cand arbCandidate, crit, text, impasse string, entry *core.Run, runs []core.Run) (answer *core.ArbitrationAnswer, runID string, err error) {
	r := core.Run{ID: core.ID(), DemandID: d.ID + "#" + core.NextArbitration(d), Stage: core.Coordination, AgentID: a.ID, Harness: a.Harness, Iteration: d.Iteration, Status: "running", InputSHA: d.CandidateSHA, StartedAt: core.Now(), Checks: []core.CheckResult{}}
	if err = e.Store.Put("run", r.ID, r); err != nil {
		return nil, "", err
	}
	secrets := escapedToo(e.dossierSecrets(&d))
	defer func() {
		r.FinishedAt = core.Now()
		if err != nil {
			r.Status, r.Error = "failed", security.Redact(err.Error(), secrets...)
		}
		if saveErr := e.Store.Put("run", r.ID, r); saveErr != nil && err == nil {
			answer, err = nil, saveErr
		}
	}()
	credential, err := e.Vault.Get(a.CredentialID)
	if err != nil {
		return nil, r.ID, err
	}
	copies := e.coordinationSources(ctx, d)
	if len(copies) == 0 {
		return nil, r.ID, errNoCode
	}
	root := filepath.Join(e.Root, "runs", r.ID)
	workspace := filepath.Join(root, "workspace")
	defer discardCopies(root)
	if err = os.MkdirAll(workspace, 0777); err != nil {
		return nil, r.ID, err
	}
	os.Chmod(workspace, 0777)
	patch := []byte{}
	if dossier, derr := e.Dossier(ctx, d.ID); derr == nil {
		patch = dossier.Patch
	}
	files, names := e.findingFiles(entry.ID, f, secrets)
	in := runner.ArbitrationInput{CriterionID: crit, Criterion: text, Finding: f, Stage: entry.Stage, Trigger: cand.trigger, Impasse: impasse,
		History: arbitrationHistory(d, crit, entry, runs), Proofs: e.criterionProofs(d.ID, crit), Files: names}
	reader := d
	reader.Product.Platform, reader.Product.VMImage, reader.Product.SetupCommand, reader.Product.Checks = "linux", "", "", nil
	reader.Product.TestEnv, reader.Product.TestEnvID, reader.Product.SharedResources, reader.Product.Health = nil, "", nil, nil
	reader.Product.DatabaseProfiles = nil
	reader.Attachment, reader.Workspace = nil, ""
	req := runner.Request{Demand: reader, Run: r, Agent: a.ForRole(core.Coordination), Credential: credential, Workspace: workspace,
		Prompt: runner.ArbitrationPrompt(d, in, copies), Sources: copies, Patch: patch, Dossier: files, CodeQuestion: true, Arbitration: crit}
	res, err := e.Runner.Execute(runner.WithTestEnv(ctx, nil), req)
	if res.RefreshedCredential != "" {
		if _, saveErr := e.Vault.Put(a.CredentialID, res.RefreshedCredential); saveErr != nil {
			return nil, r.ID, saveErr
		}
	}
	if err != nil {
		var refused *runner.ReportRefusal
		if errors.As(err, &refused) {
			return nil, r.ID, rejectedAnswer{err}
		}
		return nil, r.ID, &agentError{err}
	}
	if err = runner.ValidateArbitrationReport(res.Report, crit); err != nil {
		return nil, r.ID, rejectedAnswer{err}
	}
	r.Report, r.Status = &res.Report, res.Report.Verdict
	if res.Report.Verdict != "passed" {
		return nil, r.ID, codeBlocked{clip(security.Redact(res.Report.Summary, secrets...), 300)}
	}
	got := *res.Report.Arbitration
	got.Reason = security.Redact(got.Reason, secrets...)
	got.Missing = security.Redact(got.Missing, secrets...)
	for i := range got.Evidence {
		got.Evidence[i] = clip(security.Redact(got.Evidence[i], secrets...), 300)
	}
	return &got, r.ID, nil
}

// findingFiles are the evidence files of f in the output of its run, masked, under achado/ in the
// dossier of the arbiter, with their names.
func (e *Engine) findingFiles(runID string, f core.Finding, secrets []string) (map[string][]byte, []string) {
	out, names := map[string][]byte{}, []string{}
	output := filepath.Join(e.Root, "runs", runID, "output")
	for _, ref := range []string{f.Evidence, f.BaseEvidence} {
		ref = strings.TrimSpace(ref)
		if ref == "" || len(names) == arbFiles || filepath.IsAbs(ref) || strings.Contains(ref, "..") {
			continue
		}
		path := filepath.Join(output, filepath.FromSlash(ref))
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if len(data) > arbFileBytes {
			data = data[len(data)-arbFileBytes:]
		}
		name := strings.ReplaceAll(filepath.ToSlash(ref), "/", "_")
		out["achado/"+name] = []byte(security.Redact(string(data), secrets...))
		names = append(names, name)
	}
	return out, names
}

// arbitrationHistory are the returns of d by the criterion crit and the deliveries of development after
// each, oldest first, with the entry that calls the arbiter last.
func arbitrationHistory(d core.Demand, crit string, entry *core.Run, runs []core.Run) []string {
	sorted := append([]core.Run(nil), runs...)
	sort.SliceStable(sorted, func(i, j int) bool { return earlier(sorted[i].StartedAt, sorted[j].StartedAt) })
	out := []string{}
	first := 0
	for _, x := range sorted {
		if x.ID != entry.ID && core.Contains(core.ReturnedCriteria(x), crit) && (first == 0 || x.Iteration < first) {
			first = x.Iteration
		}
	}
	for _, x := range sorted {
		if x.ID == entry.ID || x.Report == nil {
			continue
		}
		switch {
		case (x.Stage == core.Testing || x.Stage == core.Review) && core.Contains(core.ReturnedCriteria(x), crit):
			out = append(out, fmt.Sprintf("Ciclo %d · %s devolveu pelo critério %s: %s", x.Iteration, core.StageNames[x.Stage], crit, findingsBy(x, crit)))
		case x.Stage == core.Development && first > 0 && x.Iteration > first && x.Status == "passed":
			out = append(out, fmt.Sprintf("Ciclo %d · Desenvolvimento entregou: %s", x.Iteration, oneLine(x.Report.Summary)))
		}
	}
	return out
}

// findingsBy are the findings of run x by the criterion crit, in one line.
func findingsBy(x core.Run, crit string) string {
	parts := []string{}
	for _, f := range x.Report.FindingDetails {
		if f.Kind == "defect" && f.State == "open" && strings.EqualFold(f.CriterionID, crit) {
			parts = append(parts, f.ID+" “"+clip(oneLine(f.Title), 120)+"”: "+clip(oneLine(f.Criterion), 200))
		}
	}
	return strings.Join(parts, "; ")
}

// criterionProofs are the proofs of the book of demand id for the criterion crit, one line each.
func (e *Engine) criterionProofs(id, crit string) []string {
	book := e.loadBook(id)
	out := []string{}
	for _, x := range book.Entries {
		if strings.EqualFold(x.CriterionID, crit) {
			out = append(out, fmt.Sprintf("%s · %s · %s · %s · %s", x.ID, x.Kind, clip(oneLine(x.Ref), 120), core.BookStateText(x), clip(oneLine(x.Result), 160)))
		}
	}
	return out
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

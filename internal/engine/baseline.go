package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
)

// The official check that fails also without the demand (decision 96; core/baseline.go). In a round of
// the official checks (officialRound), a check that failed for the code is compared, before it becomes
// a failure of the demand, with the same check on the commit of the target. Without a result of the
// base for the key, the controller runs only the checks that failed (and the build checks before
// them), in the same run, with the same executor and environment; the cost exists only when something
// fails. A case that fails there too, with the same signature, is separated (its follow-up card, the
// record, the PR/MR) and does not return the demand; a case that passed there is a defect of the
// demand, as before.

// baselineKind is the record of the results of the base, by key, for the product.
const baselineKind = "baseline_result"

// baselineOn says whether the failed checks of d are compared with the base: the rule of decision 95
// on, the demand under it and the product able to run them.
func baselineOn(d core.Demand) bool {
	return d.BaseCompare && core.SeparateApplies(d)
}

// targetOf is the commit of the target the demand integrates with: the code without the demand.
func targetOf(d core.Demand) string {
	if d.TargetSHA != "" {
		return d.TargetSHA
	}
	return d.BaseSHA
}

// baselineKey is what a result of the base depends on: the key of decision 93 on the tree of the
// target, without what is of one demand (the files it changed and the checks that apply to them, the
// decisions and the waivers, the problems it declared). The material sent to the demand, the base of
// data it selected and the revision of the test environment of the product stay in it: they are the
// environment.
func (e *Engine) baselineKey(ctx context.Context, d core.Demand, target string) (string, string, error) {
	out, err := gitops.Run(ctx, d.Workspace, "", "", nil, "rev-parse", target+"^{tree}")
	if err != nil {
		return "", "", err
	}
	tree := strings.TrimSpace(string(out))
	type frozen struct {
		Name, Kind, Command string
		Paths               []string
	}
	identity := struct {
		Contract, Product, Tree, Revision     string
		Checks                                []frozen
		Platform, RunnerImage, VMImage, Setup string
		Binding                               *core.InputBinding
		Database                              *core.DatabaseSelection
		Sources                               []core.DemandSource
		Supplements                           []string
		// The revision of the reference the temporary environment of the round copies (decision 101);
		// empty without an environment of the demand.
		Environment string `json:",omitempty"`
	}{Environment: envReferenceRevision(ctx), Contract: core.BaselineContract, Product: d.ProductID, Tree: tree, Revision: d.Product.TestEnvironmentRevision, Platform: d.Product.Platform, RunnerImage: d.Product.RunnerImage, VMImage: d.Product.VMImage, Setup: d.Product.SetupCommand, Database: d.DatabaseSelection}
	for _, c := range d.Product.Checks {
		identity.Checks = append(identity.Checks, frozen{c.Name, c.Kind, c.Command, c.Paths})
	}
	if reserved, ok := ctx.Value(reservedEnvironmentKey{}).(reservedEnvironment); ok {
		b := reserved.binding
		identity.Binding = &b
	}
	for _, s := range runner.BuildSourcesFrom(ctx) {
		identity.Sources = append(identity.Sources, s.DemandSource)
	}
	for _, s := range d.Supplements {
		identity.Supplements = append(identity.Supplements, s.Attachment.ID)
	}
	b, err := json.Marshal(identity)
	if err != nil {
		return "", "", err
	}
	return reuseHash(b), tree, nil
}

// youngBase says whether an observation of the base still answers: younger than core.BaselineMaxAge.
func youngBase(at string) bool {
	t, err := time.Parse(time.RFC3339Nano, at)
	return err == nil && time.Since(t) < core.BaselineMaxAge
}

// loadBaseline is the result of the base under key: the one of the demand, or the one of the product
// (another demand on the same target), with only the checks young enough.
func (e *Engine) loadBaseline(d core.Demand, key string) core.BaselineResult {
	res := core.BaselineResult{Key: key}
	var stored core.BaselineResult
	for _, x := range d.Baselines {
		if x.Key == key {
			stored = x
		}
	}
	var product core.BaselineResult
	if e.Store.Get(baselineKind, key, &product) == nil && product.Key == key {
		// The product may know checks the demand did not run.
		for _, c := range product.Checks {
			if baseCheck(stored, c.Name) == nil {
				stored.Checks = append(stored.Checks, c)
			}
		}
		stored.TargetSHA, stored.Tree = product.TargetSHA, product.Tree
	}
	res.TargetSHA, res.Tree = stored.TargetSHA, stored.Tree
	for _, c := range stored.Checks {
		if youngBase(c.At) && c.Complete {
			res.Checks = append(res.Checks, c)
		}
	}
	return res
}

// saveBaseline keeps the result in the demand (the newest ones) and for the product.
func (e *Engine) saveBaseline(d *core.Demand, res core.BaselineResult) {
	res.At = core.Now()
	list := []core.BaselineResult{}
	for _, x := range d.Baselines {
		if x.Key != res.Key {
			list = append(list, x)
		}
	}
	list = append(list, res)
	if len(list) > core.MaxDemandBaselines {
		list = list[len(list)-core.MaxDemandBaselines:]
	}
	d.Baselines = list
	res.ProductID = d.ProductID
	_ = e.Store.Put(baselineKind, res.Key, res)
}

func baseCheck(res core.BaselineResult, name string) *core.BaselineCheck {
	for i := range res.Checks {
		if res.Checks[i].Name == name {
			return &res.Checks[i]
		}
	}
	return nil
}

// baseChecks are the checks to run on the base for the failed ones: each of them, and the build
// checks before them in the order of the product, which they may depend on.
func baseChecks(all []core.Check, failed []string) []core.Check {
	last := -1
	for i, c := range all {
		if core.Contains(failed, c.Name) {
			last = i
		}
	}
	out := []core.Check{}
	for i, c := range all {
		if i > last {
			break
		}
		if core.Contains(failed, c.Name) || c.Kind == "build" {
			if c.TimeoutSeconds <= 0 {
				c.TimeoutSeconds = 600
			}
			out = append(out, c)
		}
	}
	return out
}

// runBase runs checks on the commit target, on a copy of its own in the run, by the executor of the
// checks, with the environment of the round (ctx). The demand the executor receives names target as
// its candidate: a machine kept for the demand (a Windows VM) then sends the files of the target, and
// takes the ones of the candidate back in its next job. The evidence goes to output/base.
func (e *Engine) runBase(ctx context.Context, d core.Demand, r *core.Run, env runner.TestEnv, checks []core.Check, target string) ([]core.BaselineCheck, int64, error) {
	dir := filepath.Join(e.Root, "runs", r.ID, "base")
	output := filepath.Join(e.Root, "runs", r.ID, "output")
	os.RemoveAll(dir)
	setAside(output, "base")
	defer os.RemoveAll(dir)
	base := d
	base.CandidateSHA = target
	base.Product.Checks = checks
	known := map[string]gitops.Stamp(nil)
	if k, ok := e.Runner.(runner.Keeper); ok {
		known = k.Stamps(d.ID)
	}
	if _, err := gitops.Snapshot(ctx, d.Workspace, "", target, dir, known); err != nil {
		return nil, 0, err
	}
	patterns := []string{core.EvidenceDir + "/"}
	if d.Product.Windows() {
		patterns = append(patterns, gitops.WindowsBuildOutput...)
	}
	if err := gitops.Exclude(dir, patterns); err != nil {
		return nil, 0, err
	}
	sources := caseSourceDigest(ctx, d.Workspace, target)
	// With an environment of the demand (decision 101), the round runs in a temporary one created from the
	// reference: its results are shared by the demands of the product, and the environment of one demand
	// holds what its stages changed.
	if u := envUseFrom(ctx); u != nil {
		tmp, drop, err := e.baseEnv(ctx, d, r, u)
		if err != nil {
			return nil, 0, err
		}
		defer drop()
		ctx = tmp.attach(ctx)
	}
	out := []core.BaselineCheck{}
	var total int64
	for i, check := range checks {
		if ctx.Err() != nil {
			return out, total, ctx.Err()
		}
		g := &gate{runID: r.ID, name: check.Name + " (base)", kind: check.Kind, started: time.Now(), output: &runner.Recent{}}
		e.setGate(d.ID, g)
		cr, checkErr := e.Runner.Check(ctx, base, dir, check, g.output)
		e.setGate(d.ID, nil)
		if checkErr != nil && stageStopped(ctx) {
			// The stop of the stage is not an observation of the base (decision 105): the checks that
			// finished before it are kept, and this one is observed again by the next entry.
			e.Store.Event(d.ID, "baseline", fmt.Sprintf("%s no commit de destino %s, sem a demanda: %s; não é uma observação da base.", check.Name, short(target), e.stoppedText()))
			return out, total, ctx.Err()
		}
		cr.TimedOut = gateTimedOut(ctx, checkErr)
		complete := checkErr == nil || waivable(ctx, checkErr)
		cr.DurationComplete = &complete
		collectErr := keepEvidence(&cr, dir, filepath.Join(output, "base"), i+1)
		caseErr := runner.NormalizeCases(&cr, d.ProductID, filepath.Join(output, "base"), env.Values(), checkErr != nil && !waivable(ctx, checkErr), sources)
		maskErr := redactGate(&cr, filepath.Join(output, "base"), env)
		checkErr = caseCheckError(checkErr, caseErr, collectErr, maskErr)
		if checkErr != nil {
			cr.Passed = false
		}
		if collectErr != nil || maskErr != nil {
			cr.CaseResults = &core.CaseResults{Version: core.CaseContract, State: "indeterminate", ReportState: "invalid", Reason: "coleta ou mascaramento de evidências incompleto"}
		}
		cr.Failure = checkFailure(cr, checkErr, r.ID)
		total += cr.DurationMS
		b := core.BaseObservation(cr, r.ID, d.ID)
		if b.Complete && !b.Passed && !b.Granular {
			// What the stages compare with the candidate when the check fails whole on both sides:
			// the end of the output, cut and masked as the one of the candidate, and the evidence,
			// named under the output of the run.
			b.Output = security.Redact(core.OutputTail(cr.Output, failureTailBytes), env.Values()...)
			for _, a := range cr.Artifacts {
				b.Artifacts = append(b.Artifacts, "base/"+a)
			}
		}
		out = append(out, b)
		e.Store.Event(d.ID, "baseline", fmt.Sprintf("%s no commit de destino %s, sem a demanda: %s.", check.Name, short(target), baseText(b)))
		if !cr.Passed && check.Kind == "build" {
			// The checks after a build that failed on the base say nothing about it.
			for _, rest := range checks[i+1:] {
				out = append(out, core.BaselineCheck{Name: rest.Name, Command: rest.Command, Reason: "a compilação falhou na base antes dela", RunID: r.ID, DemandID: d.ID, At: core.Now()})
			}
			break
		}
	}
	return out, total, nil
}

// baseText says, for the event, what a check did on the base.
func baseText(b core.BaselineCheck) string {
	switch {
	case !b.Complete:
		return "não terminou (" + b.Reason + ")"
	case b.Passed:
		return "passou"
	case b.Granular:
		return fmt.Sprintf("falhou em %d caso(s)", len(b.Failed))
	}
	return "falhou (sem casos)"
}

// setAside moves output/name of an earlier round of the run to output/name-anterior-N.
func setAside(output, name string) {
	from := filepath.Join(output, name)
	if _, err := os.Lstat(from); err != nil {
		return
	}
	for n := 1; n < 100; n++ {
		to := filepath.Join(output, fmt.Sprintf("%s-anterior-%d", name, n))
		if _, err := os.Lstat(to); os.IsNotExist(err) {
			if os.Rename(from, to) == nil {
				return
			}
		}
	}
	os.RemoveAll(from)
}

// compareWithBase compares the checks of r at the indexes failing (failed for the code, not accepted
// by a decision of a person) with the base, and records in each one what the base covers. The ones it
// covers are separated: a follow-up card, the record of the demand, the PR/MR. It never fails the
// round: a base that cannot be observed leaves the failures as they were.
func (e *Engine) compareWithBase(ctx context.Context, d *core.Demand, r *core.Run, env runner.TestEnv, failing []int) {
	if !baselineOn(*d) || len(failing) == 0 || stageStopped(ctx) {
		return
	}
	target := targetOf(*d)
	round := core.BaselineRound{SHA: d.CandidateSHA, TargetSHA: target, At: core.Now()}
	defer func() {
		if r.Baseline == nil {
			r.Baseline = &core.RunBaseline{}
		}
		r.Baseline.Rounds = append(r.Baseline.Rounds, round)
	}()
	if target == "" || d.Workspace == "" || target == d.CandidateSHA {
		round.Unavailable = "a demanda não tem um commit de destino diferente do candidato"
		return
	}
	key, tree, err := e.baselineKey(ctx, *d, target)
	if err != nil {
		round.Unavailable = "a chave da base não pôde ser calculada"
		return
	}
	round.Key = key
	res := e.loadBaseline(*d, key)
	res.TargetSHA, res.Tree = target, tree
	failed, need := []string{}, []string{}
	for _, i := range failing {
		name := r.Checks[i].Name
		failed = append(failed, name)
		if baseCheck(res, name) == nil {
			need = append(need, name)
		} else {
			round.Reused = append(round.Reused, name)
		}
	}
	if len(need) > 0 {
		checks := baseChecks(d.Product.Checks, need)
		observed, ms, err := e.runBase(ctx, *d, r, env, checks, target)
		round.DurationMS = ms
		for _, c := range checks {
			round.Executed = append(round.Executed, c.Name)
		}
		for _, b := range observed {
			kept := []core.BaselineCheck{}
			for _, old := range res.Checks {
				if old.Name != b.Name {
					kept = append(kept, old)
				}
			}
			res.Checks = append(kept, b)
		}
		if len(observed) > 0 {
			e.saveBaseline(d, res)
		}
		if err != nil {
			round.Unavailable = "a rodada na base foi interrompida"
		}
	}
	if stageStopped(ctx) {
		// Nothing is compared nor separated in a stage that was stopped: the round is recorded as
		// interrupted and the comparison is the next entry's (decision 105).
		round.Unavailable = "a rodada na base foi interrompida pela parada da etapa"
		return
	}
	for _, i := range failing {
		c := &r.Checks[i]
		b := baseCheck(res, c.Name)
		if b == nil {
			round.NotCovered = append(round.NotCovered, c.Name)
			c.Baseline = &core.CheckBaseline{Result: core.BaseUnknown, Detail: "a verificação não foi observada na base", TargetSHA: target, Key: key}
			continue
		}
		decided := map[string]bool{}
		for _, a := range c.DecisionApplications {
			decided[a.CaseID] = true
		}
		result, detail, apps := core.CompareWithBase(*c, *b, func(id string) bool { return decided[id] })
		c.Baseline = &core.CheckBaseline{Result: result, Detail: detail, TargetSHA: target, Key: key, BaseRunID: b.RunID, BaseDemand: b.DemandID, Reused: core.Contains(round.Reused, c.Name), ObservedAt: b.At}
		c.BaselineApplications = apps
		if result == core.BaseWhole {
			c.Baseline.BaseOutput, c.Baseline.BaseArtifacts = b.Output, b.Artifacts
		}
		if result != core.BaseWhole {
			c.Baseline.CoveredCase = len(apps)
			round.Cases += len(apps)
		}
		switch result {
		case core.BaseCovered:
			round.Covered = append(round.Covered, c.Name)
		case core.BaseWhole:
			round.Whole = append(round.Whole, c.Name)
		default:
			round.NotCovered = append(round.NotCovered, c.Name)
		}
		if len(apps) > 0 {
			// Every case the base covers is older than the demand, also when others return it.
			e.separateGate(d, r, c, target, b.RunID)
		}
	}
	e.Store.Event(d.ID, "baseline", baselineRoundText(round))
}

// baselineRoundText is the event of a comparison.
func baselineRoundText(round core.BaselineRound) string {
	parts := []string{}
	if len(round.Executed) > 0 {
		parts = append(parts, "rodadas no commit de destino: "+strings.Join(round.Executed, ", "))
	}
	if len(round.Reused) > 0 {
		parts = append(parts, "resultado da base reaproveitado: "+strings.Join(round.Reused, ", "))
	}
	if len(round.Covered) > 0 {
		parts = append(parts, fmt.Sprintf("falham também na base, com o mesmo caso e assinatura (%d caso(s)), e não devolvem a demanda: %s", round.Cases, strings.Join(round.Covered, ", ")))
	}
	if len(round.Whole) > 0 {
		parts = append(parts, "falham inteiras com e sem a demanda, por isso não separam o que é dela, e seguem com ressalva; a comparação das duas saídas fica pedida aos testes e à homologação: "+strings.Join(round.Whole, ", "))
	}
	if len(round.NotCovered) > 0 {
		parts = append(parts, "são da demanda: "+strings.Join(round.NotCovered, ", "))
	}
	if round.Unavailable != "" {
		parts = append(parts, round.Unavailable)
	}
	return fmt.Sprintf("Verificações que falharam no commit %.12s comparadas com o commit de destino %.12s, sem a demanda (decisão 96): %s.", round.SHA, round.TargetSHA, strings.Join(parts, "; "))
}

// separateGate treats the failures the base covers in check c as a problem older than the demand: the
// problem of the demand that already has them, or a new one with its follow-up card; a whole check also
// makes the current candidate a human check. The applications of c get the problem and the card.
func (e *Engine) separateGate(d *core.Demand, r *core.Run, c *core.CheckResult, target, baseRun string) {
	g := core.GateProblem{Check: c.Name, Command: c.Command, Whole: c.Baseline.Result == core.BaseWhole, TargetSHA: target, BaseRunID: baseRun}
	for _, a := range c.BaselineApplications {
		if !a.WholeCheck {
			g.Cases = append(g.Cases, core.BaselineCase{CaseID: a.CaseID, Name: a.Name, Signature: a.Signature, FailureType: a.FailureType})
		}
	}
	keys := g.Keys()
	stage := r.Stage
	if d.Autonomy == nil {
		d.Autonomy = &core.AutoDecisions{}
	}
	now := core.Now()
	known := map[string]core.SeparatedProblem{}
	if d.Autonomy != nil {
		for _, p := range d.Autonomy.Problems {
			if p.Gate == nil {
				continue
			}
			for _, k := range p.Gate.Keys() {
				if _, ok := known[k]; !ok {
					known[k] = p
				}
			}
		}
	}
	// The failures the demand already separated keep their problem; the others make a new one.
	fresh := core.GateProblem{Check: g.Check, Command: g.Command, Whole: g.Whole, TargetSHA: g.TargetSHA, BaseRunID: g.BaseRunID}
	added := false
	for _, k := range keys {
		if _, ok := known[k]; ok {
			continue
		}
		added = true
		for _, x := range g.Cases {
			if core.GateKey(g.Check, x.CaseID, x.Signature) == k {
				fresh.Cases = append(fresh.Cases, x)
			}
		}
	}
	var p core.SeparatedProblem
	if added {
		names := []string{}
		for _, x := range fresh.Cases {
			names = append(names, x.Name)
		}
		problem := fmt.Sprintf("A verificação oficial %s falha também no commit de destino, sem a demanda, com o mesmo caso e a mesma assinatura: %s", c.Name, strings.Join(names, ", "))
		if g.Whole {
			problem = fmt.Sprintf("A verificação oficial %s falha inteira também no commit de destino, sem a demanda; ela não separa casos", c.Name)
		}
		p = core.SeparatedProblem{Preexisting: core.Preexisting{Problem: security.Redact(problem), Where: "Verificação " + c.Name,
			Reproduce: security.Redact(fmt.Sprintf("Rodar a verificação %s (%s) no commit %s: falha do mesmo jeito (rodada da base na execução %s).", c.Name, c.Command, short(target), baseRun)),
			Impact:    "A verificação não mostra nada sobre esta demanda nesses casos.", Checks: []string{c.Name}, Cases: names},
			Stage: stage, Iteration: d.Iteration, RunID: r.ID, At: now, Verified: true, Gate: &fresh}
		p.ID = nextProblem(d)
		e.followUpCard(d, &p)
		kind, text := core.AutoSeparate, "Falha anterior à demanda, separada: card de acompanhamento "+p.FollowRef+" aberto, em espera; a verificação não devolveu a demanda."
		switch {
		case p.Cited:
			kind, text = core.AutoSeparateCited, "Falha anterior à demanda, separada: o card de acompanhamento "+p.FollowRef+" já estava aberto para ela; esta demanda foi registrada como mais uma origem. A verificação não devolveu a demanda."
		case p.FollowUp == "":
			kind, text = core.AutoSeparateNoCard, "Falha anterior à demanda, separada, sem card: "+p.NoCard+". Fica só no PR/MR; a verificação não devolveu a demanda."
		}
		d.Autonomy.Problems = append(d.Autonomy.Problems, p)
		core.AddAutoDecision(d, core.AutoDecision{Kind: kind, Stage: stage, Iteration: d.Iteration, RunID: r.ID, At: now, Problem: p.ID, FollowUp: p.FollowUp, FollowRef: p.FollowRef, Text: text})
	} else {
		p = known[keys[0]]
	}
	for i := range c.BaselineApplications {
		a := &c.BaselineApplications[i]
		owner := p
		if !a.WholeCheck {
			if old, ok := known[core.GateKey(g.Check, a.CaseID, a.Signature)]; ok {
				owner = old
			}
		}
		a.Problem, a.FollowUp, a.FollowRef = owner.ID, owner.FollowUp, owner.FollowRef
	}
	if !g.Whole {
		return
	}
	// A whole check: the current candidate is delivered as a human check.
	for _, w := range d.Autonomy.Whole {
		if w.Check == c.Name && w.SHA == d.CandidateSHA {
			return
		}
	}
	d.Autonomy.Whole = append(d.Autonomy.Whole, core.WholeCoverage{Check: c.Name, SHA: d.CandidateSHA, TargetSHA: target, RunID: r.ID, Problem: p.ID, FollowRef: p.FollowRef, Iteration: d.Iteration})
	core.AddAutoDecision(d, core.AutoDecision{Kind: core.AutoWhole, Stage: stage, Iteration: d.Iteration, RunID: r.ID, At: now, Problem: p.ID, FollowUp: p.FollowUp, FollowRef: p.FollowRef,
		Text: fmt.Sprintf("A verificação %s falhou inteira no commit %.12s e também no commit de destino, sem a demanda: ela não separa o que é desta demanda, então não mostrou nada sobre ela. A demanda segue, a comparação das duas saídas fica pedida aos testes e à homologação, e o PR/MR sai em rascunho para uma pessoa conferir à mão o que ela verificaria.", c.Name, d.CandidateSHA)})
}

// baseFailure is the failure development receives for a check the base did not cover: only the cases
// that are of the demand, with the ones that fail also without it named apart, not to be corrected.
func baseFailure(f core.CheckFailure, c core.CheckResult) (core.CheckFailure, string) {
	if c.Baseline == nil || c.Baseline.Result != core.BaseNotCovered {
		return f, ""
	}
	covered := map[string]bool{}
	names := []string{}
	for _, a := range c.BaselineApplications {
		covered[a.CaseID] = true
		names = append(names, a.Name)
	}
	if len(covered) > 0 {
		cases := []string{}
		for _, id := range f.Cases {
			if !covered[id] {
				cases = append(cases, id)
			}
		}
		f.Cases = cases
	}
	note := "; comparada com o commit de destino, sem a demanda: " + c.Baseline.Detail
	if len(names) > 0 {
		note += "; os casos " + strings.Join(names, ", ") + " falham também lá, com a mesma assinatura: são anteriores à demanda, foram separados e não são para corrigir aqui"
	}
	f.Message += note
	return f, note
}

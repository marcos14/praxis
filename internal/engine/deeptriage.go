package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/repoconfig"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
)

// Deep triage of the cards (decision 114): the whole research of a card, in the machine of the
// analysis of its product. It enters the same queue as the triage of decision 36 (triage.go) and
// ends in the same place, a card that waits for a person; what changes is the execution, below, and
// that several run at once. The demand it runs with is synthetic: its id is the one of the card,
// it is never stored and nothing of the pipeline sees it.

// deepReserve is how many VMs the deep triages leave free for the demands, when there is more than one.
const deepReserve = 1

// What of a previous round enters the next one, at most.
const (
	maxRoundCaptures = 40
	maxCaptureBytes  = 10 << 20
)

// deepDemand is the synthetic demand of the deep triage of a card.
func deepDemand(in core.Intake, p core.Product) core.Demand {
	d := core.Demand{ID: in.ID, ProductID: p.ID, Product: p, Title: in.Card.Title, Description: in.Card.Description, Acceptance: in.Card.Acceptance, Kind: core.Improvement, Stage: core.Analysis}
	if in.Deepen != nil && in.Deepen.Text != "" {
		// Who asked to deepen may name the database to look at.
		d.HumanNotes = []core.HumanNote{{By: in.Deepen.By, At: in.Deepen.At, Text: in.Deepen.Text}}
	}
	return d
}

// deepSources are what the deep triage of a card of p receives: the product, first, whose code
// becomes the workspace, and the sources every demand of it receives, as they are registered.
func deepSources(p core.Product) []core.Source {
	list := []core.Source{{ProductID: p.ID, Purpose: "O produto do card."}}
	for _, s := range p.Sources {
		if !s.OnDemand() && s.ProductID != p.ID {
			list = append(list, s)
		}
	}
	return list
}

// deepAgent draws the account of a deep triage: one that analyzes and, with the internet on, of
// Claude Code, the only harness with the web tools, whatever harness the product gives its analysis.
func deepAgent(agents []core.Agent, p core.Product, busy map[string]bool) (core.Agent, bool) {
	d := core.Demand{Stage: core.Analysis, StageHarness: p.StageHarness}
	if p.Triage.Deep.Web() {
		d.StageHarness = map[core.Stage]string{core.Analysis: "claude"}
	}
	return Choose(agents, d, busy)
}

// deepRoom says why a deep triage of p cannot start now; empty: it can. It only uses what the
// demands left: the place of MaxConcurrent is checked by the caller. The caller holds mu.
func (e *Engine) deepRoom(in core.Intake, p core.Product, running, vms int) string {
	if running >= p.Triage.Deep.MaxParallel {
		return "o produto já tem o máximo de triagens ao mesmo tempo"
	}
	if e.triagesToday(p.ID) >= p.Triage.DailyLimit {
		return "o limite de triagens do dia foi atingido"
	}
	if !p.Windows() {
		return ""
	}
	limit := e.MaxVMs
	if limit > 1 {
		limit -= deepReserve
	}
	if vms >= limit {
		return "aguarda uma VM livre (uma fica reservada para as demandas)"
	}
	if r, ok := e.Runner.(runner.Roomer); ok {
		if err := r.Room(in.ID, p.VMImage); err != nil {
			return security.Redact(err.Error())
		}
	}
	return ""
}

// TriageWaits are why the cards of each product with the deep triage wait, as of the latest look
// at the queue, by product.
func (e *Engine) TriageWaits() map[string]string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]string{}
	for id, why := range e.triageWaits {
		out[id] = why
	}
	return out
}

// noteOpening records what the harness said at the end of one opening of the agent of a deep
// triage; any other run records nothing.
func noteOpening(r *core.Run, phase string, s *runner.SessionInfo) {
	if r.TriageMode != core.TriageDeep || s == nil {
		return
	}
	if s.Turns > 0 || s.CostUSD != nil {
		r.Usage = append(r.Usage, core.RunUsage{Phase: phase, Turns: s.Turns, CostUSD: s.CostUSD})
	}
	for _, name := range s.WebEnv {
		if !core.Contains(r.WebEnv, name) {
			r.WebEnv = append(r.WebEnv, name)
		}
	}
}

// deepRound is the previous round a deep triage starts from.
type deepRound struct {
	files map[string][]byte
	// captures are the runs of the captures delivered, by the name the previous opinion gives them.
	captures map[string]string
}

// previousRound reads the opinion the card asks to start from, with the captures it cites.
func (e *Engine) previousRound(in core.Intake) (*deepRound, error) {
	if in.Deepen == nil {
		return nil, nil
	}
	var r core.Run
	if e.Store.Get("run", in.Deepen.RunID, &r) != nil || r.Report == nil || r.Report.Triage == nil || r.Report.Triage.Dossier == nil {
		return nil, errors.New("o parecer da rodada anterior não está mais disponível: peça “Triar de novo” para recomeçar do zero")
	}
	out := &deepRound{files: map[string][]byte{}, captures: map[string]string{}}
	report := map[string]any{"summary": r.Report.Summary, "findings": r.Report.Findings, "triage": r.Report.Triage}
	out.files[runner.PreviousReport] = []byte(core.JSON(report))
	r.Report.Triage.Dossier.Screens(func(_ string, s *core.DossierSource) {
		name, owner := core.EvidenceName(s.File), s.RunID
		if owner == "" {
			owner = r.ID
		}
		if name == "" || out.captures[name] != "" || len(out.captures) >= maxRoundCaptures {
			return
		}
		file, err := security.SafeFile(filepath.Join(e.Root, "runs", owner, "output"), name)
		if err != nil {
			return
		}
		if info, err := os.Stat(file); err != nil || info.Size() > maxCaptureBytes {
			return
		}
		if b, err := os.ReadFile(file); err == nil {
			out.files[runner.PreviousCaptures+"/"+name], out.captures[name] = b, owner
		}
	})
	return out, nil
}

// deepRefusals is every reason the report of a deep triage is not accepted, together, for the agent
// to correct in one reopening. It also settles the captures of the dossier: the name relative to
// the output and, for one of an earlier round, its run.
func (e *Engine) deepRefusals(p core.Product, runID string, round *deepRound, res runner.Result, runErr error) (list refusals) {
	if runErr != nil {
		var refusal *runner.ReportRefusal
		if errors.As(runErr, &refusal) {
			list.add(refusal.Error())
		}
		return list
	}
	if res.Report.Verdict != "passed" {
		return nil
	}
	for _, s := range core.TriageProblems(p.Triage.Criteria, res.Report.Triage) {
		list.add(s)
	}
	dossier := res.Report.Triage.Dossier
	for _, s := range core.ValidateDossier(dossier, time.Now()) {
		list.add(s)
	}
	out, n := filepath.Join(e.Root, "runs", runID, "output"), 0
	dossier.Screens(func(topic string, s *core.DossierSource) {
		n++
		s.RunID = ""
		// The folder the captures of the round before come in is a name the agent also gives to a
		// folder of its own in the output: the name as cited comes first, in this run and in the
		// round before, and only then the one without that folder.
		cited := core.EvidenceName(s.File)
		name := core.EvidenceName(strings.TrimPrefix(cited, runner.PreviousCaptures+"/"))
		switch {
		case cited != "" && isCapture(out, cited):
			s.File = cited
		case name != "" && isCapture(out, name):
			s.File = name
		case cited != "" && round != nil && round.captures[cited] != "":
			s.File, s.RunID = cited, round.captures[cited]
		case name != "" && round != nil && round.captures[name] != "":
			s.File, s.RunID = name, round.captures[name]
		default:
			// The name is of the agent and may say anything: only its place is told.
			list.add(fmt.Sprintf("answers %s: o arquivo da captura de tela número %d do dossiê não existe na pasta de saída ou não é uma imagem", topic, n))
		}
	})
	return list
}

// isCapture reports whether name is an image in the output folder of a run.
func isCapture(out, name string) bool {
	if !runner.OutputArtifact(out, name) {
		return false
	}
	f, err := os.Open(filepath.Join(out, filepath.FromSlash(name)))
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	return strings.HasPrefix(http.DetectContentType(head[:n]), "image/")
}

// deepTriage runs one round of the deep triage of a card: the code of the target branch in a
// disposable workspace, the test environment, the guidance of the repository and, when the product
// allows, the internet. It keeps nothing but the report and the output folder, and gives the VM back.
func (e *Engine) deepTriage(parent context.Context, in core.Intake, p core.Product, a core.Agent, d core.Demand) (result *core.TriageResult, moved bool, err error) {
	if k, ok := e.Runner.(runner.Keeper); ok {
		// Without this the VM of the card would wait for a next stage that does not exist.
		defer k.Release(in.ID)
	}
	minutes := p.Triage.Deep.TimeoutMinutes
	timed := p
	timed.StageTimeoutMinutes, timed.Checks = minutes, nil
	ctx, budget, cancel := runner.WithPhaseBudget(parent, timed, stageMinute)
	defer cancel()
	first := ctx
	// limited names our own time limit instead of the error it caused.
	limited := func(err error) error {
		if err == nil || parent.Err() != nil || first.Err() == nil || !errors.Is(context.Cause(first), context.DeadlineExceeded) {
			return err
		}
		return fmt.Errorf("a triagem passou do teto de tempo (%d min): %w", minutes, context.Cause(first))
	}
	defer func() { err = limited(err) }()

	env, err := e.executionEnvironment(parent, &d)
	if err != nil {
		return nil, false, err
	}
	credential, err := e.Vault.Get(a.CredentialID)
	if err != nil {
		return nil, false, err
	}
	round, err := e.previousRound(in)
	if err != nil {
		return nil, false, err
	}
	frozen, err := e.resolveSources(ctx, deepSources(p))
	if err != nil {
		return nil, false, err
	}
	moved = e.keepTriageSources(in.ID, p.ID, frozen)
	copies := []runner.SourceCopy{}
	for _, s := range frozen[1:] {
		c, err := e.triageSource(ctx, s)
		if err != nil {
			return nil, moved, err
		}
		copies = append(copies, c)
	}
	repo, commit := e.Git.SourceRepo(frozen[0]), frozen[0].Commit
	guide, warning, err := repoconfig.ReadText(ctx, repo, commit, core.TriageGuideFile)
	if err != nil {
		return nil, moved, err
	}
	if warning != "" {
		e.Store.Event(in.ID, "triage_guide", "Orientação da triagem ignorada: "+warning)
	}
	config, err := repoconfig.Read(ctx, repo, commit, true)
	if err != nil {
		return nil, moved, err
	}
	r := core.Run{ID: core.ID(), DemandID: in.ID, Stage: core.Triage, TriageMode: core.TriageDeep, AgentID: a.ID, Harness: a.Harness, Iteration: len(in.Rounds) + 1, Status: "running", InputSHA: commit, StartedAt: core.Now(), Checks: []core.CheckResult{}, Guidance: config.Guidance()}
	if err = e.Store.Put("run", r.ID, r); err != nil {
		return nil, moved, err
	}
	defer func() {
		r.FinishedAt, r.Times = core.Now(), budget.Times(err != nil)
		if err != nil {
			r.Status, r.Error = "failed", security.Redact(limited(err).Error())
			if by := e.stoppedBy(in.ID); by != "" {
				r.Error = stoppedText(by)
			}
		}
		if saveErr := e.Store.Put("run", r.ID, r); saveErr != nil && err == nil {
			result, err = nil, saveErr
		}
	}()
	defer discardCopies(filepath.Join(e.Root, "runs", r.ID))
	workspace := filepath.Join(e.Root, "runs", r.ID, "workspace")
	if _, err = gitops.Snapshot(ctx, repo, commit, commit, workspace, nil); err != nil {
		return nil, moved, err
	}
	// As in a stage (snapshotKnown): what a build or the robot leaves in the workspace is no change
	// of the code, and does not travel back from the machine.
	patterns := []string{core.EvidenceDir + "/"}
	if p.Windows() {
		patterns = append(patterns, gitops.WindowsBuildOutput...)
	}
	if err = gitops.Exclude(workspace, patterns); err != nil {
		return nil, moved, err
	}
	ctx = runner.WithTestEnv(ctx, env)
	x := runner.DeepTriageInput{Intake: in, Product: p, Commit: commit, Guide: guide, Config: config, Env: env.Names(), Sources: copies, Database: d.DatabaseSelection}
	req := runner.Request{DeepTriage: true, WebSearch: p.Triage.Deep.Web(), Demand: d, Run: r, Agent: a.ForRole(r.Stage), Credential: credential, Workspace: workspace, Config: config, Sources: copies}
	if round != nil {
		x.Round, x.Captures, req.Dossier = in.Deepen, len(round.captures), round.files
	}
	req.Prompt = runner.DeepTriagePrompt(x)
	if _, managed := e.Runner.(interface{ ManagesPhases() }); !managed {
		runner.SetPhase(ctx, "agent")
	}
	res, runErr := e.Runner.Execute(ctx, req)
	noteOpening(&r, "execution", res.Session)
	if extended, stop, partial, partialErr, ok := e.partialDelivery(ctx, parent, &d, &r, req, runErr); ok {
		defer stop()
		if partial.RefreshedCredential == "" {
			partial.RefreshedCredential = res.RefreshedCredential
		}
		ctx, res, runErr = extended, partial, partialErr
	}
	res, runErr, _ = e.repairReport(ctx, &d, &r, a, req, res, runErr, func(res runner.Result, err error) string {
		if len(r.WebEnv) > 0 {
			return "" // refused below, for good: no correction brings back what went out
		}
		return e.deepRefusals(p, r.ID, round, res, err).text()
	})
	if res.RefreshedCredential != "" {
		if _, saveErr := e.Vault.Put(a.CredentialID, res.RefreshedCredential); saveErr != nil {
			return nil, moved, saveErr
		}
	}
	if parent.Err() != nil {
		return nil, moved, parent.Err()
	}
	if names := webLeak(r.WebEnv, env); len(names) > 0 {
		text := "o agente pôs o valor de variável do ambiente de teste numa busca ou endereço da internet (" + strings.Join(names, ", ") + "); o parecer foi recusado. O valor já saiu: troque-o no ambiente de teste"
		e.Store.Event(in.ID, "triage_web_refused", "Triagem recusada: "+text+".")
		return nil, moved, errors.New(text)
	}
	if list := e.deepRefusals(p, r.ID, round, res, runErr); len(list) > 0 {
		return nil, moved, errors.New("parecer inválido: " + list.text())
	}
	if runErr != nil {
		// Only this error says something of the account (accounts.go).
		return nil, moved, &agentError{runErr}
	}
	if res.Report.Verdict != "passed" {
		if r.Partial != nil {
			return nil, moved, fmt.Errorf("a triagem passou do teto de tempo (%d min) e o agente não tinha o que entregar", minutes)
		}
		return nil, moved, errors.New("o agente não avaliou o card: " + res.Report.Summary)
	}
	r.Report, r.Status = &res.Report, res.Report.Verdict
	grades, score, err := core.ScoreTriage(p.Triage.Criteria, res.Report.Triage, in.Card.Fields)
	if err != nil {
		return nil, moved, errors.New("parecer inválido: " + err.Error())
	}
	impacted, findings := triageImpacted(res.Report, frozen)
	dossier := res.Report.Triage.Dossier
	for _, b := range dossier.Databases {
		if p.OutsideDatabases() && (len(p.DatabaseProfiles) == 0 || outsideDatabase(p, b.Name, "")) {
			e.outsideReachedNotice(core.Demand{ID: in.ID, Stage: core.Triage}, b.Name)
		}
	}
	return &core.TriageResult{RunID: r.ID, AgentID: a.ID, At: core.Now(), Commit: commit, Summary: strings.TrimSpace(res.Report.Summary), Alternative: res.Report.Triage.Alternative, Grades: grades, Score: score, Impacted: impacted, Findings: findings,
		Deep: true, Classification: dossier.Classification.Action, Nature: dossier.Nature.Kind, Gaps: dossier.GapCount(), Partial: r.Partial != nil}, moved, nil
}

// databaseSelected is the event of the database chosen for a triage: the one of a stage without what
// it says of replacing the database, which a triage does not do.
func databaseSelected(message string) string {
	message, _, _ = strings.Cut(message, " A seleção é provisória")
	return message
}

// webLeak keeps, of the names the adapter reported, the ones of the environment: the file they came
// in is in a folder the agent writes.
func webLeak(reported []string, env runner.TestEnv) []string {
	out := []string{}
	for _, name := range env.Names() {
		if core.Contains(reported, name) {
			out = append(out, name)
		}
	}
	return out
}

// stoppedPrefix starts the error of a triage a person stopped; the measure reads it (flowtriage.go).
const stoppedPrefix = "Parada por "

func stoppedText(by string) string { return stoppedPrefix + by + "." }

// stoppedBy is who stopped the triage of a card that runs; empty: nobody did.
func (e *Engine) stoppedBy(id string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.active[id].stopped
}

// triageDossier is the dossier of the deep triage a demand came from; nil when it came from none or
// its run is gone: the analysis then has the short fields the demand keeps.
func (e *Engine) triageDossier(d core.Demand) *core.Dossier {
	if d.Triage == nil || d.Triage.Result == nil || !d.Triage.Result.Deep {
		return nil
	}
	var r core.Run
	if e.Store.Get("run", d.Triage.Result.RunID, &r) != nil || r.Report == nil || r.Report.Triage == nil {
		return nil
	}
	return r.Report.Triage.Dossier
}

// Errors of the actions on a deep triage.
var (
	ErrNotDeep     = errors.New("esta ação é só da triagem funda, com o parecer pronto")
	ErrDeepOff     = errors.New("a triagem funda não está ligada neste produto")
	ErrNotTriaging = errors.New("este card não está em triagem agora")
	ErrStopShallow = errors.New("só a triagem funda pode ser parada")
)

// DeepenIntake sends a card back to the deep triage with what a person wants to know more: the next
// round starts from the opinion of now. In a card whose round failed or was stopped, text may be
// empty: the round that was asked runs again.
func (e *Engine) DeepenIntake(id, text, by string) (core.Intake, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	in, err := e.intake(id)
	if err != nil {
		return in, err
	}
	if in.Decided() {
		return in, ErrIntakeDecided
	}
	if in.Status != core.IntakeTriaged && in.Status != core.IntakeFailed || in.Triage == nil || !in.Triage.Deep {
		return in, ErrNotDeep
	}
	var p core.Product
	if e.Store.Get("product", in.ProductID, &p) != nil || !p.DeepTriaging() {
		return in, ErrDeepOff
	}
	again := in.Deepen != nil && strings.TrimSpace(text) == ""
	if text, err = cleanDecision(text, !again); err != nil {
		return in, err
	}
	now := core.Now()
	message := "Nova tentativa da rodada pedida por " + by + ", a partir do parecer anterior."
	if !again {
		round := core.IntakeDeepen{RunID: in.Triage.RunID, By: by, At: now, Text: text, CardChanged: in.Deepen != nil && in.Deepen.CardChanged}
		in.Deepen = &round
		in.Rounds = append(in.Rounds, round)
		if n := len(in.Rounds) - core.MaxRounds; n > 0 {
			in.Rounds = in.Rounds[n:]
		}
		message = "Devolvido por " + by + " para aprofundar, a partir do parecer atual: " + text
	}
	in.Status, in.Error, in.QueuedAt, in.UpdatedAt, in.Notice = core.IntakeNew, "", now, now, nil
	if err = e.Store.Put("intake", id, in); err != nil {
		return in, err
	}
	e.queueChecked = time.Time{}
	return in, e.Store.Event(id, "intake_deepened", message)
}

// ConcludeIntake closes the deep triage of a card without releasing the development: no demand is
// made, and the card of the board receives a comment and a tag, also with the write back of the
// product off, because this button is the person asking for it. The state of the card on the board
// does not change.
func (e *Engine) ConcludeIntake(id, text, by string) (core.Intake, error) {
	text, err := cleanDecision(text, false)
	if err != nil {
		return core.Intake{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	in, err := e.intake(id)
	if err != nil {
		return in, err
	}
	if in.Decided() {
		return in, ErrIntakeDecided
	}
	if in.Status != core.IntakeTriaged || in.Triage == nil || !in.Triage.Deep {
		return in, ErrNotDeep
	}
	now := core.Now()
	in.Status, in.Error, in.UpdatedAt = core.IntakeConcluded, "", now
	in.Decision = &core.IntakeDecision{Concluded: true, By: by, At: now, Text: text}
	in.Notice, in.Returned = nil, nil
	e.writeLater(&in, ConclusionComment(in, by, text), core.TagTriaged)
	in.Write.Explicit = true
	if err = e.Store.Put("intake", id, in); err != nil {
		return in, err
	}
	message := "Triagem concluída por " + by + ", sem liberar o desenvolvimento. O comentário e a tag " + core.TagTriaged + " vão para o card do Azure DevOps."
	if text != "" {
		message += " " + text
	}
	return in, e.Store.Event(id, "intake_concluded", message)
}

// ConclusionComment is the comment of a concluded triage, which the person sees before confirming.
// Of the opinion it takes only the summary, written without anything of a client, and what the
// controller derived: the dossier never goes to the board.
func ConclusionComment(in core.Intake, by, text string) string {
	b := fmt.Sprintf("Triagem concluída no Praxis 2 por %s, sem liberar o desenvolvimento.", by)
	if t := in.Triage; t != nil {
		b += fmt.Sprintf("\nResumo: %s\nSugestão da triagem: %s (%s). Score: %s de 100.", t.Summary, className[t.Classification], natureName[t.Nature], scoreText(t.Score))
		if t.Gaps > 0 {
			b += fmt.Sprintf("\nO que a triagem não conseguiu verificar: %d ponto(s), descritos no parecer no Praxis.", t.Gaps)
		}
		if t.Partial {
			b += "\nO tempo da triagem acabou antes do fim: o parecer é parcial."
		}
	}
	if text != "" {
		b += "\nObservação: " + text
	}
	return b
}

// StopIntake stops the deep triage of a card that runs now. It ends failed, saying who stopped it, and
// does not start again by itself; what it was asked to deepen stays asked. A triage that delivered
// its opinion before the stop is triaged.
func (e *Engine) StopIntake(id, by string) (core.Intake, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var in core.Intake
	if err := e.Store.Get("intake", id, &in); err != nil {
		return in, ErrIntakeMissing
	}
	a, running := e.active[id]
	if !running || in.Status != core.IntakeRunning {
		return in, ErrNotTriaging
	}
	if !a.deep {
		return in, ErrStopShallow
	}
	if a.stopped != "" {
		return in, nil
	}
	a.stopped = by
	e.active[id] = a
	a.cancel()
	return in, e.Store.Event(id, "triage_stopping", "Parada pedida por "+by+".")
}

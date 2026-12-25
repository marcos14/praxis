package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/store"
)

var pngHead = []byte("\x89PNG\r\n\x1a\n0000")

func deepAnswer() core.Report {
	r := triageAnswer()
	d := &core.Dossier{
		Impact:       core.DossierImpact{Clients: "12 clientes", Share: "4%", Period: "12 meses"},
		Proposal:     core.DossierProposal{Text: "Acrescentar o filtro.", Discarded: []core.DiscardedOption{{Option: "Relatório novo", Reason: "Repete."}}},
		UserStory:    core.UserStory{Who: "vendedor", What: "filtrar", Why: "achar o pedido"},
		Requirements: []string{"Filtrar por data."}, AcceptanceCriteria: []string{"Só o período."}, Routines: []string{"Lista"}, Risks: []string{"Lentidão."},
		Classification: core.DossierClass{Action: core.ClassBacklog, Reason: "Vários pediram."}, Nature: core.DossierNature{Kind: core.NatureImprove, Reason: "Sem norma."},
		Effort: core.DossierEffort{Text: "Parecido com outro."},
	}
	for _, topic := range core.DossierTopics {
		a := core.DossierAnswer{Topic: topic, Text: "Cliente Fulano pediu.", Sources: []core.DossierSource{{Kind: core.SourceTicket, Ref: "chamado 10"}}}
		switch topic {
		case "current":
			a.Sources = append(a.Sources, core.DossierSource{Kind: core.SourceScreen, Ref: "Lista", File: `C:\w\out\telas\lista.png`})
		case "benchmark":
			a.Gap = "A documentação não abriu."
		}
		d.Answers = append(d.Answers, a)
	}
	r.Triage.Dossier = d
	return r
}

// deepRunner answers the deep triages. Every opening goes through answer: 0 is the execution.
type deepRunner struct {
	*fakeRunner
	mu       sync.Mutex
	requests []runner.Request
	messages []string
	released []string
	noRoom   bool
	answer   func(ctx context.Context, r runner.Request, opening int) (runner.Result, error)
}

func (r *deepRunner) open(ctx context.Context, req runner.Request, opening int) (runner.Result, error) {
	if r.answer != nil {
		return r.answer(ctx, req, opening)
	}
	return r.good(req), nil
}

// good is an accepted report, with its capture in the output of the run.
func (r *deepRunner) good(req runner.Request) runner.Result {
	out := filepath.Join(filepath.Dir(req.Workspace), "output", "telas")
	os.MkdirAll(out, 0700)
	os.WriteFile(filepath.Join(out, "lista.png"), pngHead, 0600)
	return runner.Result{Report: deepAnswer(), Session: harnessUsage(10, 1.5)}
}

func harnessUsage(turns int, cost float64, web ...string) *runner.SessionInfo {
	return &runner.SessionInfo{Turns: turns, CostUSD: &cost, WebEnv: web}
}

func (r *deepRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	if req.Run.Stage != core.Triage {
		return r.fakeRunner.Execute(ctx, req)
	}
	r.mu.Lock()
	r.requests = append(r.requests, req)
	r.mu.Unlock()
	return r.open(ctx, req, 0)
}

func (r *deepRunner) Repair(ctx context.Context, req runner.Request, message string) (runner.Result, error) {
	r.mu.Lock()
	r.messages = append(r.messages, message)
	n := len(r.messages)
	r.mu.Unlock()
	return r.open(ctx, req, n)
}

func (r *deepRunner) Stamps(string) map[string]gitops.Stamp { return nil }
func (r *deepRunner) Warm([]string)                         {}
func (r *deepRunner) Release(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.released = append(r.released, id)
}
func (r *deepRunner) Room(string, string) error {
	if r.noRoom {
		return runner.ErrNoResources
	}
	return nil
}

// deepFixture is triageFixture with the deep triage on, three cards and four accounts.
func deepFixture(t *testing.T, change func(*core.Product)) (*Engine, core.Product, *fakeBoard, *deepRunner) {
	t.Helper()
	e, p, board, old := triageFixture(t)
	p.Triage.Deep = &core.DeepTriage{Enabled: true}
	if change != nil {
		change(&p)
	}
	if err := core.ValidateProduct(&p); err != nil {
		t.Fatal(err)
	}
	e.Store.Put("product", p.ID, p)
	agents, _ := store.List[core.Agent](e.Store, "agent")
	for _, name := range []string{"b", "c", "d"} {
		a := agents[0]
		a.ID, a.Name = core.ID(), name
		e.Store.Put("agent", a.ID, a)
	}
	board.cards = append(board.cards, forge.Card{ID: 103, Rev: 1, Title: "Imprimir pedido", Type: "Product Backlog Item", State: "New", Project: "Loja", Description: "Imprimir."})
	run := &deepRunner{fakeRunner: old.fakeRunner}
	e.Runner = run
	if e.MaxConcurrent < 6 {
		e.MaxConcurrent = 6
	}
	if _, err := e.CaptureCards(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	return e, p, board, run
}

func historyOf(t *testing.T, e *Engine, id string) string {
	t.Helper()
	list, err := e.Store.Events(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := ""
	for _, ev := range list {
		out += ev.Kind + ": " + ev.Message + "\n"
	}
	return out
}

func triageRunOf(t *testing.T, e *Engine, id string) core.Run {
	t.Helper()
	runs, err := e.Store.Runs(id)
	if err != nil || len(runs) == 0 {
		t.Fatal(runs, err)
	}
	return runs[0]
}

// The deep triage receives the code of the target branch as its workspace, the session and the
// internet; it ends triaged with the dossier in the run and only numbers in the card and in the
// history, and leaves neither the copy of the code nor the VM.
func TestDeepTriageRound(t *testing.T) {
	e, _, _, run := deepFixture(t, func(p *core.Product) { p.Triage.Deep.MaxParallel = 1 })
	seen := false
	run.answer = func(_ context.Context, req runner.Request, _ int) (runner.Result, error) {
		b, err := os.ReadFile(filepath.Join(req.Workspace, "README.md"))
		seen = err == nil && string(b) == "test product\n"
		// As in a stage: what a tool leaves in the workspace is ignored, and does not come back.
		ignored, _ := os.ReadFile(filepath.Join(req.Workspace, ".git", "info", "exclude"))
		seen = seen && strings.Contains(string(ignored), core.EvidenceDir+"/")
		return run.good(req), nil
	}
	tick(e)
	req := run.requests[0]
	in := intakeOf(t, e, req.Demand.ID)
	if in.Status != core.IntakeTriaged || !seen || len(run.requests) != 1 {
		t.Fatal(in.Status, in.Error, seen, len(run.requests))
	}
	if !req.DeepTriage || !req.WebSearch || req.Demand.Stage != core.Analysis || req.Run.TriageMode != core.TriageDeep || len(req.Sources) != 0 {
		t.Fatalf("%+v", req.Run)
	}
	res := in.Triage
	if !res.Deep || res.Classification != core.ClassBacklog || res.Nature != core.NatureImprove || res.Gaps != 1 || res.Partial || res.Score == 0 {
		t.Fatalf("%+v", res)
	}
	r := triageRunOf(t, e, in.ID)
	if r.Status != "passed" || r.Report.Triage.Dossier == nil || len(r.Usage) != 1 || r.Usage[0].Phase != "execution" || r.Usage[0].Turns != 10 {
		t.Fatalf("%+v", r)
	}
	files := []string{}
	r.Report.Triage.Dossier.Screens(func(_ string, s *core.DossierSource) { files = append(files, s.File) })
	if !slices.Equal(files, []string{"telas/lista.png"}) {
		t.Fatal(files)
	}
	if _, err := os.Stat(req.Workspace); !os.IsNotExist(err) {
		t.Fatal("the copy of the code stayed")
	}
	if !isCapture(filepath.Join(e.Root, "runs", r.ID, "output"), "telas/lista.png") {
		t.Fatal("the capture went away with the copies")
	}
	if !slices.Equal(run.released, []string{in.ID}) {
		t.Fatal(run.released)
	}
	if h := historyOf(t, e, in.ID); !strings.Contains(h, "Triagem funda concluída: score") || strings.Contains(h, "Fulano") || strings.Contains(core.JSON(in), "Fulano") {
		t.Fatal(h)
	}
}

func intakeOf(t *testing.T, e *Engine, id string) core.Intake {
	t.Helper()
	var in core.Intake
	if err := e.Store.Get("intake", id, &in); err != nil {
		t.Fatal(err)
	}
	return in
}

// Several deep triages of a product run at once, up to its limit, and leave a VM for the demands.
func TestDeepTriagesRunAtOnce(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*core.Product, *Engine, *deepRunner)
		want   int
		wait   string
	}{
		"limit of the product": {nil, 2, "máximo de triagens"},
		"daily limit":          {func(p *core.Product, _ *Engine, _ *deepRunner) { p.Triage.DailyLimit = 1 }, 1, "do dia"},
		"places":               {func(_ *core.Product, e *Engine, _ *deepRunner) { e.MaxConcurrent = 1 }, 1, "vaga"},
		"a VM for the demands": {func(p *core.Product, e *Engine, _ *deepRunner) { p.Platform, p.VMImage, e.MaxVMs = "windows", "vm", 2 }, 1, "VM livre"},
		"the only VM":          {func(p *core.Product, e *Engine, _ *deepRunner) { p.Platform, p.VMImage, e.MaxVMs = "windows", "vm", 1 }, 1, "VM livre"},
		"server full": {func(p *core.Product, e *Engine, r *deepRunner) {
			p.Platform, p.VMImage, e.MaxVMs, r.noRoom = "windows", "vm", 6, true
		}, 0, runner.ErrNoResources.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			e, p, _, run := deepFixture(t, nil)
			if c.change != nil {
				c.change(&p, e, run)
				e.Store.Put("product", p.ID, p)
			}
			free := make(chan struct{})
			run.answer = func(_ context.Context, req runner.Request, _ int) (runner.Result, error) {
				<-free
				return run.good(req), nil
			}
			e.mu.Lock()
			agents, _ := store.List[core.Agent](e.Store, "agent")
			e.queueChecked = time.Time{}
			e.triageTick(context.Background(), agents)
			got := len(e.active)
			for _, a := range e.active {
				if a.product != "" || a.triageOf != p.ID || a.windows != p.Windows() {
					t.Errorf("%+v", a)
				}
			}
			e.mu.Unlock()
			if why := e.TriageWaits()[p.ID]; got != c.want || !strings.Contains(why, c.wait) {
				t.Error(got, why)
			}
			close(free)
			e.wg.Wait()
		})
	}
}

// With the internet on, only an account of Claude Code triages; off, any that analyzes.
func TestDeepTriageAccount(t *testing.T) {
	p := core.Product{Triage: &core.TriageConfig{Deep: &core.DeepTriage{Enabled: true}}, StageHarness: map[core.Stage]string{core.Analysis: "codex"}}
	codex := []core.Agent{{ID: "x", Harness: "codex", CredentialID: "c", Enabled: true, Roles: core.AgentStages}}
	if _, ok := deepAgent(codex, p, map[string]bool{}); ok {
		t.Fatal("an account without the web tools")
	}
	off := false
	p.Triage.Deep.WebSearch = &off
	if _, ok := deepAgent(codex, p, map[string]bool{}); !ok {
		t.Fatal("no account")
	}
}

// The refusals go back together to the same conversation, which corrects them; what the agent spent
// in each opening is recorded.
func TestDeepTriageReportIsCorrected(t *testing.T) {
	e, _, _, run := deepFixture(t, func(p *core.Product) { p.Triage.Deep.MaxParallel = 1 })
	run.answer = func(_ context.Context, req runner.Request, opening int) (runner.Result, error) {
		res := run.good(req)
		if opening == 0 {
			d := res.Report.Triage.Dossier
			d.Requirements, d.Answers[2].Sources[1].File = nil, "telas/fulano.png"
			res.Report.Triage.Grades = res.Report.Triage.Grades[:1]
		}
		return res, nil
	}
	tick(e)
	in := intakeOf(t, e, run.requests[0].Demand.ID)
	r := triageRunOf(t, e, in.ID)
	if in.Status != core.IntakeTriaged || len(run.messages) != 1 || len(r.Usage) != 2 || r.Usage[1].Phase != "repair" {
		t.Fatal(in.Status, in.Error, run.messages, r.Usage)
	}
	for _, want := range []string{"CORREÇÃO DO PARECER DA TRIAGEM", "requirements está vazio", "falta a nota do critério effort", "answers current: o arquivo da captura de tela número 1"} {
		if !strings.Contains(run.messages[0], want) {
			t.Fatal(run.messages[0])
		}
	}
	if strings.Contains(run.messages[0]+historyOf(t, e, in.ID), "fulano") {
		t.Fatal("a refusal repeats what the agent wrote")
	}
}

// Not corrected in the two openings, the triage fails; it does not start again by itself.
func TestDeepTriageRefusedFails(t *testing.T) {
	e, _, _, run := deepFixture(t, func(p *core.Product) { p.Triage.Deep.MaxParallel = 1 })
	run.answer = func(_ context.Context, req runner.Request, _ int) (runner.Result, error) {
		res := run.good(req)
		res.Report.Triage.Dossier.Answers = nil
		return res, nil
	}
	tick(e)
	in := intakeOf(t, e, run.requests[0].Demand.ID)
	if in.Status != core.IntakeFailed || !strings.Contains(in.Error, "falta a resposta de request") || len(run.messages) != runner.MaxRepairs || strings.Contains(in.Error, "Fulano") {
		t.Fatal(in.Status, in.Error, len(run.messages))
	}
	tick(e)
	if n := len(run.requests); n != 2 || run.requests[1].Demand.ID == in.ID {
		t.Fatal(n)
	}
}

// The value of a variable of the environment in a search refuses the triage at once, naming only
// the variable; a name that is not of the environment, which the agent could have written, does not.
func TestDeepTriageRefusesASearchWithTheEnvironment(t *testing.T) {
	const value = "servidor-interno-01"
	for _, name := range []string{"BASE", "OUTRA"} {
		e, p, _, run := deepFixture(t, func(p *core.Product) { p.Triage.Deep.MaxParallel = 1 })
		id, err := e.Vault.Put("", core.JSON(map[string]string{"BASE": value}))
		if err != nil {
			t.Fatal(err)
		}
		p.TestEnvID, p.TestEnv = id, []string{"BASE"}
		e.Store.Put("product", p.ID, p)
		run.answer = func(_ context.Context, req runner.Request, _ int) (runner.Result, error) {
			res := run.good(req)
			res.Session.WebEnv = []string{name}
			return res, nil
		}
		tick(e)
		if !strings.Contains(run.requests[0].Prompt, "- BASE") || strings.Contains(run.requests[0].Prompt, value) {
			t.Fatal(run.requests[0].Prompt)
		}
		in := intakeOf(t, e, run.requests[0].Demand.ID)
		history := historyOf(t, e, in.ID)
		if name == "OUTRA" {
			if in.Status != core.IntakeTriaged || strings.Contains(history, "web_refused") {
				t.Fatal(in.Status, history)
			}
			continue
		}
		if in.Status != core.IntakeFailed || !strings.Contains(in.Error, "(BASE)") || !strings.Contains(history, "triage_web_refused") || len(run.messages) != 0 {
			t.Fatal(in.Status, in.Error, history)
		}
		if strings.Contains(history+core.JSON(in)+core.JSON(triageRunOf(t, e, in.ID)), value) {
			t.Fatal("the value was recorded")
		}
	}
}

// The time runs out: the conversation reopens to deliver what there is, and the card says so.
func TestDeepTriagePartialDelivery(t *testing.T) {
	before := stageMinute
	stageMinute = 150 * time.Millisecond
	defer func() { stageMinute = before }()
	e, _, _, run := deepFixture(t, func(p *core.Product) { p.Triage.Deep.MaxParallel, p.Triage.Deep.TimeoutMinutes = 1, 15 })
	run.answer = func(ctx context.Context, req runner.Request, opening int) (runner.Result, error) {
		if opening == 0 {
			<-ctx.Done()
			return runner.Result{}, ctx.Err()
		}
		return run.good(req), nil
	}
	tick(e)
	in := intakeOf(t, e, run.requests[0].Demand.ID)
	if in.Status != core.IntakeTriaged || !in.Triage.Partial || !strings.Contains(run.messages[0], "ENTREGA PARCIAL") || !strings.Contains(historyOf(t, e, in.ID), "entrega parcial") {
		t.Fatal(in.Status, in.Error, run.messages)
	}
	if r := triageRunOf(t, e, in.ID); r.Partial == nil || r.Usage[0].Phase != "partial" {
		t.Fatalf("%+v", r)
	}
}

// Without anything to deliver, the error names the limit of the triage.
func TestDeepTriageOutOfTime(t *testing.T) {
	before := stageMinute
	stageMinute = 150 * time.Millisecond
	defer func() { stageMinute = before }()
	e, _, _, run := deepFixture(t, func(p *core.Product) { p.Triage.Deep.MaxParallel, p.Triage.Deep.TimeoutMinutes = 1, 15 })
	run.answer = func(ctx context.Context, _ runner.Request, opening int) (runner.Result, error) {
		if opening == 0 {
			<-ctx.Done()
			return runner.Result{}, ctx.Err()
		}
		return runner.Result{}, errors.New("sem sessão")
	}
	tick(e)
	if in := intakeOf(t, e, run.requests[0].Demand.ID); in.Status != core.IntakeFailed || !strings.Contains(in.Error, "teto de tempo (15 min)") {
		t.Fatal(in.Status, in.Error)
	}
}

// The database the card names outside the catalog: consulted, only its public name enters the
// history, once; unreachable, it is a gap and the triage ends all the same.
func TestDeepTriageDatabaseOutsideTheCatalog(t *testing.T) {
	outside := func(p *core.Product) {
		p.Triage.Deep.MaxParallel, p.Privacy = 1, &core.Privacy{OutsideDatabases: true}
		p.DatabaseProfiles = []core.DatabaseProfile{{ID: "padrao", Name: "PADRAO50", Default: true}}
	}
	e, _, _, run := deepFixture(t, outside)
	run.answer = func(_ context.Context, req runner.Request, _ int) (runner.Result, error) {
		res := run.good(req)
		res.Report.Triage.Dossier.Databases = []core.DossierDatabase{{Name: "CENARIO.FDB", Check: "select nome", Result: "CENARIO", Steps: "Abrir o pedido 1."}, {Name: "PADRAO50", Check: "select nome", Result: "PADRAO", Steps: "Não apareceu."}}
		return res, nil
	}
	tick(e)
	in := intakeOf(t, e, run.requests[0].Demand.ID)
	history := historyOf(t, e, in.ID)
	if in.Status != core.IntakeTriaged || strings.Count(history, "prerequisite_outside_consulted: A triagem do card consultou a base CENARIO.FDB, citada no pedido e fora do cadastro, só para leitura") != 1 || strings.Contains(history, "base PADRAO50,") {
		t.Fatal(in.Status, in.Error, history)
	}
	if !strings.Contains(run.requests[0].Prompt, "BASE DO PEDIDO FORA DO CADASTRO") {
		t.Fatal("the triage did not receive the permission")
	}
	// Another round of the same card, with the name written another way: one event per database.
	if _, err := e.Retriage(in.ID, "Ana"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tick(e)
	}
	if n := strings.Count(historyOf(t, e, in.ID), "prerequisite_outside_consulted"); n != 1 || len(run.requests) != 4 {
		t.Fatal(n, len(run.requests))
	}

	e, _, _, run = deepFixture(t, outside)
	run.answer = func(_ context.Context, req runner.Request, _ int) (runner.Result, error) {
		res := run.good(req)
		res.Report.Triage.Dossier.Gaps = []core.DossierGap{{What: "O caso na base CENARIO.", Why: "A base não respondeu."}}
		return res, nil
	}
	tick(e)
	in = intakeOf(t, e, run.requests[0].Demand.ID)
	if history = historyOf(t, e, in.ID); in.Status != core.IntakeTriaged || in.Triage.Gaps != 2 || strings.Contains(history, "prerequisite") {
		t.Fatal(in.Status, in.Error, history)
	}
	// An address instead of the name is refused, and the refusal does not repeat it.
	e, _, _, run = deepFixture(t, outside)
	run.answer = func(_ context.Context, req runner.Request, _ int) (runner.Result, error) {
		res := run.good(req)
		res.Report.Triage.Dossier.Databases = []core.DossierDatabase{{Name: "10.0.0.9:/dados/CENARIO.FDB", Check: "c", Result: "r", Steps: "s"}}
		return res, nil
	}
	tick(e)
	in = intakeOf(t, e, run.requests[0].Demand.ID)
	if in.Status != core.IntakeFailed || !strings.Contains(in.Error, "só o nome público") || strings.Contains(in.Error+historyOf(t, e, in.ID), "10.0.0.9") {
		t.Fatal(in.Status, in.Error)
	}
}

// A card that names a database of the catalog runs with its environment.
func TestDeepTriageSelectsTheDatabaseOfTheCard(t *testing.T) {
	e, p, board, run := deepFixture(t, nil)
	id, err := e.Vault.Put("", core.JSON(map[string]string{"BASE": "valor-da-base"}))
	if err != nil {
		t.Fatal(err)
	}
	p.DatabaseProfiles = []core.DatabaseProfile{{ID: "cenario", Name: "CENARIO50", Env: []string{"BASE"}, EnvID: id}}
	p.Triage.Deep.MaxParallel = 1
	e.Store.Put("product", p.ID, p)
	for i := range board.cards {
		board.cards[i].Rev, board.cards[i].Description = 2, "Falha na base CENARIO50."
	}
	if _, err := e.CaptureCards(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	tick(e)
	req := run.requests[0]
	history := historyOf(t, e, req.Demand.ID)
	if req.Demand.DatabaseSelection == nil || !strings.Contains(req.Prompt, "Base selecionada para esta triagem") || !strings.Contains(req.Prompt, "- BASE") || strings.Contains(req.Prompt+history, "valor-da-base") {
		t.Fatal(req.Prompt)
	}
	if !strings.Contains(history, "database_selected") || strings.Contains(history, "pode trocá-la") {
		t.Fatal(history)
	}
}

// The text of the card changes: the next round starts from the opinion there is, with its captures.
func TestDeepTriageAfterTheCardChanged(t *testing.T) {
	e, p, board, run := deepFixture(t, func(p *core.Product) { p.Triage.Deep.MaxParallel = 3 })
	tick(e)
	first := intakes(t, e)[101]
	board.cards[0].Rev, board.cards[0].Description = 2, "Exportar também em XLSX."
	if _, err := e.CaptureCards(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	in := intakes(t, e)[101]
	if in.Status != core.IntakeNew || in.Deepen == nil || !in.Deepen.CardChanged || in.Deepen.RunID != first.Triage.RunID || in.Deepen.Text != "" || len(in.Rounds) != 0 {
		t.Fatalf("%+v", in)
	}
	run.answer = func(_ context.Context, req runner.Request, _ int) (runner.Result, error) {
		res := runner.Result{Report: deepAnswer()}
		// It cites the capture of the round before and takes no other.
		res.Report.Triage.Dossier.Answers[2].Sources[1].File = "telas/lista.png"
		return res, nil
	}
	tick(e)
	req := run.requests[len(run.requests)-1]
	if string(req.Dossier[runner.PreviousCaptures+"/telas/lista.png"]) != string(pngHead) || !strings.Contains(string(req.Dossier[runner.PreviousReport]), "Cliente Fulano pediu.") {
		t.Fatal(len(req.Dossier))
	}
	if !strings.Contains(req.Prompt, "O texto do card mudou depois daquele parecer") || !strings.Contains(req.Prompt, "XLSX") {
		t.Fatal(req.Prompt)
	}
	in = intakes(t, e)[101]
	if in.Status != core.IntakeTriaged || in.Deepen != nil || in.Stale {
		t.Fatalf("%+v", in)
	}
	r := triageRunOf(t, e, in.ID)
	if r.ID != in.Triage.RunID {
		var got core.Run
		e.Store.Get("run", in.Triage.RunID, &got)
		r = got
	}
	r.Report.Triage.Dossier.Screens(func(_ string, s *core.DossierSource) {
		if s.RunID != first.Triage.RunID {
			t.Error("the capture is not of the round it was taken in:", s.RunID)
		}
	})
	// From scratch, nothing of it goes along.
	if in, err := e.Retriage(in.ID, "Ana"); err != nil || in.Deepen != nil {
		t.Fatal(in.Deepen, err)
	}
}

// The agent keeps its captures in a folder of the output it calls "capturas", the name of the folder
// the captures of the round before come in: they are of this run and the report is accepted, and the
// next round cites them by the same name.
func TestDeepTriageAcceptsCapturesInAFolderCalledCapturas(t *testing.T) {
	e, _, _, run := deepFixture(t, func(p *core.Product) { p.Triage.Deep.MaxParallel = 3 })
	cited := func(file string) func(context.Context, runner.Request, int) (runner.Result, error) {
		return func(_ context.Context, req runner.Request, _ int) (runner.Result, error) {
			res := runner.Result{Report: deepAnswer(), Session: harnessUsage(10, 1.5)}
			res.Report.Triage.Dossier.Answers[2].Sources[1].File = file
			return res, nil
		}
	}
	first := cited(`C:\w\out\capturas\lista.png`)
	run.answer = func(ctx context.Context, req runner.Request, n int) (runner.Result, error) {
		out := filepath.Join(filepath.Dir(req.Workspace), "output", runner.PreviousCaptures)
		os.MkdirAll(out, 0700)
		os.WriteFile(filepath.Join(out, "lista.png"), pngHead, 0600)
		return first(ctx, req, n)
	}
	tick(e)
	in := intakes(t, e)[101]
	if in.Status != core.IntakeTriaged || len(run.messages) != 0 {
		t.Fatalf("%+v\n%v", in, run.messages)
	}
	r := triageRunOf(t, e, in.ID)
	r.Report.Triage.Dossier.Screens(func(_ string, s *core.DossierSource) {
		if s.File != "capturas/lista.png" || s.RunID != "" {
			t.Errorf("%+v", s)
		}
	})

	// The next round takes no capture and cites that one by the name the opinion gives it.
	run.answer = cited("capturas/lista.png")
	if _, err := e.DeepenIntake(in.ID, "Veja também a impressão.", "Ana"); err != nil {
		t.Fatal(err)
	}
	tick(e)
	req := run.requests[len(run.requests)-1]
	if string(req.Dossier[runner.PreviousCaptures+"/capturas/lista.png"]) != string(pngHead) {
		t.Fatal(len(req.Dossier))
	}
	again := intakes(t, e)[101]
	if again.Status != core.IntakeTriaged || len(run.messages) != 0 {
		t.Fatalf("%+v\n%v", again, run.messages)
	}
	var got core.Run
	if err := e.Store.Get("run", again.Triage.RunID, &got); err != nil {
		t.Fatal(err)
	}
	got.Report.Triage.Dossier.Screens(func(_ string, s *core.DossierSource) {
		if s.File != "capturas/lista.png" || s.RunID != in.Triage.RunID {
			t.Errorf("%+v", s)
		}
	})
}

// A criterion that enters the product marks the card; hours of agent are asked by a person.
func TestDeepTriageIsNotRedoneByANewCriterion(t *testing.T) {
	e, p, _, run := deepFixture(t, func(p *core.Product) { p.Triage.Deep.MaxParallel = 3 })
	tick(e)
	before, triage := p, *p.Triage
	p.Triage = &triage
	p.Triage.Criteria = append(slices.Clone(p.Triage.Criteria), core.Criterion{Key: "risk", Name: "Risco", Weight: 10, Source: core.CriterionAgent})
	for i := range p.Triage.Criteria {
		p.Triage.Criteria[i].Weight = 100 / len(p.Triage.Criteria)
	}
	e.Store.Put("product", p.ID, p)
	e.RescoreIntakes(before, p, "Ana")
	in := intakes(t, e)[101]
	if in.Status != core.IntakeTriaged || !slices.Equal(in.Ungraded, []string{"Risco"}) || !strings.Contains(historyOf(t, e, in.ID), "não é refeita sozinha") {
		t.Fatalf("%+v\n%s", in, historyOf(t, e, in.ID))
	}
	tick(e)
	if len(run.requests) != 3 {
		t.Fatal(len(run.requests))
	}
}

// The end of a triage never takes the copy of the code another one reads.
func TestCleanSourcesKeepsTheOnesOfEveryTriage(t *testing.T) {
	e, _, _, _ := deepFixture(t, nil)
	source := core.DemandSource{ProductID: "p", RepoURL: "u", Commit: strings.Repeat("a", 40)}
	dir := filepath.Join(e.Root, gitops.SourcesDir, gitops.SourceKey(source))
	os.MkdirAll(dir, 0700)
	old := time.Now().Add(-48 * time.Hour)
	os.Chtimes(dir, old, old)
	e.mu.Lock()
	e.active["card"] = active{triage: true, deep: true, sources: []core.DemandSource{source}}
	e.mu.Unlock()
	e.cleanSources()
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("the copy of a triage that runs was removed")
	}
	e.mu.Lock()
	delete(e.active, "card")
	e.mu.Unlock()
	e.cleanSources()
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("a copy nobody reads stayed")
	}
}

// A person sends the card back with what is missing: the round starts from the opinion, answers the
// person first and is counted; while it fails, what was asked stays asked.
func TestDeepenIntake(t *testing.T) {
	e, p, _, run := deepFixture(t, func(p *core.Product) { p.Triage.Deep.MaxParallel = 3 })
	if _, err := e.DeepenIntake(intakes(t, e)[101].ID, "x", "Ana"); !errors.Is(err, ErrNotDeep) {
		t.Fatal("deepened a card without an opinion:", err)
	}
	tick(e)
	first := intakes(t, e)[101]
	if _, err := e.DeepenIntake(first.ID, "  ", "Ana"); err == nil {
		t.Fatal("deepened without saying what")
	}
	in, err := e.DeepenIntake(first.ID, "Falta o impacto na filial.", "Ana")
	if err != nil || in.Status != core.IntakeNew || in.Stale || in.Deepen.RunID != first.Triage.RunID || len(in.Rounds) != 1 {
		t.Fatalf("%v %+v", err, in)
	}
	run.answer = func(context.Context, runner.Request, int) (runner.Result, error) {
		return runner.Result{}, errors.New("caiu")
	}
	tick(e)
	if in = intakeOf(t, e, in.ID); in.Status != core.IntakeFailed || in.Deepen == nil || in.Triage.RunID != first.Triage.RunID {
		t.Fatalf("%+v", in)
	}
	// Without a text, the same round is tried again.
	if in, err = e.DeepenIntake(in.ID, "", "Bia"); err != nil || len(in.Rounds) != 1 || in.Deepen.Text != "Falta o impacto na filial." {
		t.Fatalf("%v %+v", err, in)
	}
	run.answer = nil
	tick(e)
	req := run.requests[len(run.requests)-1]
	if !strings.Contains(req.Prompt, "Falta o impacto na filial.") || strings.Contains(req.Prompt, "O texto do card mudou") || len(req.Dossier) != 2 || req.Run.Iteration != 2 {
		t.Fatal(len(req.Dossier), req.Run.Iteration)
	}
	if in = intakeOf(t, e, in.ID); in.Status != core.IntakeTriaged || in.Deepen != nil || len(in.Rounds) != 1 || !strings.Contains(historyOf(t, e, in.ID), "Devolvido por Ana para aprofundar") {
		t.Fatalf("%+v", in)
	}
	p.Triage.Deep.Enabled = false
	e.Store.Put("product", p.ID, p)
	if _, err = e.DeepenIntake(in.ID, "x", "Ana"); !errors.Is(err, ErrDeepOff) {
		t.Fatal(err)
	}
}

// Concluded, the card makes no demand and receives one comment and one tag, also with the write back
// off, which writes nothing else; it follows its text without going back to the queue, and may still
// be approved or triaged again.
func TestConcludeIntake(t *testing.T) {
	for _, write := range []bool{false, true} {
		e, p, board, _ := deepFixture(t, func(p *core.Product) { p.Triage.Deep.MaxParallel, p.Triage.Write = 3, write })
		cards := newFakeCards(board)
		e.Writer = cards
		e.writeChecked = time.Now().Add(time.Hour)
		tick(e)
		in, err := e.ConcludeIntake(intakes(t, e)[101].ID, "Fica para depois.", "Ana")
		if err != nil || in.Status != core.IntakeConcluded || !in.Decision.Concluded || in.Decision.Approved || in.DemandID != "" {
			t.Fatalf("%v %+v", err, in)
		}
		e.writeBack(context.Background())
		in = intakeOf(t, e, in.ID)
		text := strings.Join(cards.comments[101], "\n")
		for _, want := range []string{"Triagem concluída no Praxis 2 por Ana, sem liberar o desenvolvimento.", "Resumo: Pede exportar vendas", "mandar ao backlog (melhoria)", "1 ponto(s)", "Observação: Fica para depois."} {
			if !strings.Contains(text, want) {
				t.Fatal(text)
			}
		}
		if len(cards.comments[101]) != 1 || strings.Contains(text, "Fulano") || !slices.Equal(cards.tags[101], []string{core.TagTriaged}) || in.Write.DecisionPending() {
			t.Fatal(cards.comments, cards.tags)
		}
		if ordered := strings.Contains(strings.Join(cards.calls, "\n"), "order "); ordered != write {
			t.Fatal("order of the backlog with the write back", write, cards.calls)
		}
		done := len(cards.comments[101])
		e.writeBack(context.Background())
		if _, err = e.RejectIntake(in.ID, "x", "Ana"); !errors.Is(err, ErrIntakeDecided) || len(cards.comments[101]) != done {
			t.Fatal(err, cards.comments)
		}
		// The text changes on the board: the card says so and stays concluded.
		board.cards[0].Rev, board.cards[0].Description = 90, "Outro pedido."
		for range 2 {
			if _, err = e.CaptureCards(context.Background(), p.ID); err != nil {
				t.Fatal(err)
			}
			board.cards[0].Rev++
		}
		in = intakeOf(t, e, in.ID)
		if in.Status != core.IntakeConcluded || !in.Stale || in.Card.Description != "Outro pedido." || strings.Count(historyOf(t, e, in.ID), "depois da conclusão da triagem") != 1 {
			t.Fatalf("%+v", in)
		}
		if write {
			if in, err = e.Retriage(in.ID, "Ana"); err != nil || in.Status != core.IntakeNew || in.Decision != nil {
				t.Fatal(in.Status, err)
			}
			continue
		}
		in, _, err = e.ApproveIntake(in.ID, "", "Bia", func(core.Intake) (core.Demand, error) {
			d := core.Demand{ID: core.ID(), ProductID: p.ID}
			return d, e.Store.Put("demand", d.ID, d)
		})
		if err != nil || in.Status != core.IntakeApproved || in.Decision.Concluded {
			t.Fatal(in.Status, err)
		}
		// The approval of a product with the write back off writes nothing, as before.
		e.writeBack(context.Background())
		if len(cards.comments[101]) != done {
			t.Fatal(cards.comments)
		}
	}
}

// The conclusion of a triage of decision 36 does not exist: the other products do not change.
func TestConcludeAndStopOnlyTheDeepOne(t *testing.T) {
	e, p, _, _ := triageFixture(t)
	if _, err := e.CaptureCards(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	tick(e)
	in := intakes(t, e)[101]
	if _, err := e.ConcludeIntake(in.ID, "", "Ana"); !errors.Is(err, ErrNotDeep) {
		t.Fatal(err)
	}
	if _, err := e.StopIntake(in.ID, "Ana"); !errors.Is(err, ErrNotTriaging) {
		t.Fatal(err)
	}
	in.Status = core.IntakeRunning
	e.Store.Put("intake", in.ID, in)
	e.active[in.ID] = active{triage: true, cancel: func() { t.Error("stopped") }}
	defer delete(e.active, in.ID)
	if _, err := e.StopIntake(in.ID, "Ana"); !errors.Is(err, ErrStopShallow) {
		t.Fatal(err)
	}
}

// Stopped by a person, the triage ends failed with who stopped it, gives the VM and the copies back,
// reopens nothing and does not start again by itself; the round it was asked stays asked.
func TestStopIntake(t *testing.T) {
	e, _, _, run := deepFixture(t, func(p *core.Product) { p.Triage.Deep.MaxParallel = 3 })
	tick(e)
	id := intakes(t, e)[101].ID
	if _, err := e.DeepenIntake(id, "Veja a filial.", "Ana"); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	run.answer = func(ctx context.Context, _ runner.Request, _ int) (runner.Result, error) {
		close(started)
		<-ctx.Done()
		return runner.Result{}, ctx.Err()
	}
	e.mu.Lock()
	e.queueChecked = time.Time{}
	e.mu.Unlock()
	e.Tick(context.Background())
	<-started
	if _, err := e.StopIntake(id, "Bia"); err != nil {
		t.Fatal(err)
	}
	e.wg.Wait()
	in := intakeOf(t, e, id)
	if in.Status != core.IntakeFailed || in.Error != "Parada por Bia." || in.Deepen == nil || in.Deepen.Text != "Veja a filial." || in.Triage == nil || len(run.messages) != 0 {
		t.Fatalf("%+v %d", in, len(run.messages))
	}
	req := run.requests[len(run.requests)-1]
	var r core.Run
	e.Store.Get("run", req.Run.ID, &r)
	if r.Status != "failed" || r.Error != "Parada por Bia." || run.released[len(run.released)-1] != id {
		t.Fatalf("%+v %v", r, run.released)
	}
	if _, err := os.Stat(req.Workspace); !os.IsNotExist(err) {
		t.Fatal("the copy of the code stayed")
	}
	n := len(run.requests)
	tick(e)
	if len(run.requests) != n || intakeOf(t, e, id).Status != core.IntakeFailed {
		t.Fatal("started again by itself")
	}
	if _, err := e.StopIntake(id, "Bia"); !errors.Is(err, ErrNotTriaging) {
		t.Fatal(err)
	}
}

// The analysis of the demand of a card with the deep triage reads the dossier from its run.
func TestAnalysisReadsTheDossierOfTheRun(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	report := deepAnswer()
	e.Store.Put("run", "triage1", core.Run{ID: "triage1", DemandID: "card1", Stage: core.Triage, TriageMode: core.TriageDeep, Status: "passed", Report: &report})
	d.Triage = &core.TriageOrigin{IntakeID: "card1", Result: &core.TriageResult{RunID: "triage1", Deep: true, Summary: "s", Alternative: core.Alternative{Exists: core.AlternativeNo}}}
	if err := e.Step(context.Background(), d, a); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.prompts[core.Analysis], "Sobre o pedido: Cliente Fulano pediu.") || strings.Contains(core.JSON(d), "Fulano") {
		t.Fatal(f.prompts[core.Analysis])
	}
}

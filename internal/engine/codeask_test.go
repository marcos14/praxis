package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/llm"
	"github.com/marcos14/praxis/internal/llm/llmtest"
	"github.com/marcos14/praxis/internal/runner"
)

const codeQuestion = "Onde o código do pedido calcula o total e por que o teste do pedido demora tanto?"

// codeAnswered is the answer of a fake agent to a question about the code: it quotes a secret and
// pastes the code, which never reach the model.
func codeAnswered(delay time.Duration) func(context.Context, runner.Request) (core.Report, error) {
	return func(ctx context.Context, req runner.Request) (core.Report, error) {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return core.Report{}, ctx.Err()
		}
		return core.Report{Verdict: "passed", Summary: "Respondi a pergunta.", Findings: []string{}, CodeAnswer: &core.CodeAnswer{
			Answer:     "O total é somado item a item na gravação do pedido, e o teste espera a fila (senha " + plantedEnv + "). Trecho:\n```go\n" + plantedSource + "\n```",
			Evidence:   []string{"pedido.go:1 — o arquivo do pedido, que soma os itens", "```" + plantedSource + "```"},
			Confidence: "high"}}, nil
	}
}

// codeFixture is modelFixture with the demand at a candidate commit of its repository, whose code
// carries plantedSource, and the fake agent answering the questions about the code after delay.
func codeFixture(t *testing.T, delay time.Duration, settings ...func(*core.Settings)) (coordSetup, *llmtest.Server) {
	t.Helper()
	s, srv := modelFixture(t, settings...)
	ctx := context.Background()
	target, err := gitops.Run(ctx, "", "", "", nil, "--git-dir="+s.d.Product.RepoURL, "rev-parse", "refs/heads/main")
	if err != nil {
		t.Fatal(err)
	}
	sha := personCommit(t, s.d, "feature/codigo", "pedido.go", "package pedido\n// "+plantedSource+"\n")
	d := load(t, s.e, s.d.ID)
	d.CandidateSHA, d.TargetSHA, d.Branch = sha, strings.TrimSpace(string(target)), "feature/codigo"
	if err := s.e.Store.Put("demand", d.ID, d); err != nil {
		t.Fatal(err)
	}
	*s.d = d
	s.run.code = codeAnswered(delay)
	return s, srv
}

// runUntil runs rounds of the queue, without waiting for the work they start (an analysis by the
// model waits for a later round to start its analysis of code), until done or 20 s; then it waits for
// the work.
func runUntil(t *testing.T, e *Engine, done func() bool) {
	t.Helper()
	runWhile(t, e, done)
	e.wg.Wait()
}

// runWhile is runUntil without the wait for the work at the end: for a state in the middle.
func runWhile(t *testing.T, e *Engine, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatal("did not happen in time")
		}
		e.mu.Lock()
		e.queueChecked = time.Time{}
		e.mu.Unlock()
		e.Tick(context.Background())
		time.Sleep(20 * time.Millisecond)
	}
}

// coordinationOver: the latest coordination of the demand ended.
func coordinationOver(t *testing.T, e *Engine, id string) func() bool {
	return func() bool {
		list := coordinations(t, e, id)
		c := list[len(list)-1]
		return c.Status != core.CoordQueued && c.Status != core.CoordRunning
	}
}

// codeState waits for the analysis of code of the latest coordination of the demand to reach status.
func codeReached(t *testing.T, e *Engine, id, status string) func() bool {
	return func() bool {
		list := coordinations(t, e, id)
		c := list[len(list)-1]
		return len(c.Code) > 0 && c.Code[len(c.Code)-1].Status == status
	}
}

func shorten(t *testing.T, limit, wait time.Duration) {
	t.Helper()
	l, w := modelAnalysisLimit, codeStartWait
	modelAnalysisLimit, codeStartWait = limit, wait
	t.Cleanup(func() { modelAnalysisLimit, codeStartWait = l, w })
}

func toolNames(r llmtest.Received) []string {
	out := []string{}
	for _, tool := range r.Tools {
		out = append(out, tool.Name)
	}
	return out
}

// The model commissions an analysis of the code: an agent account reads the code at the candidate
// commit and answers; the model gets the answer, masked and without the code, as the result of the
// tool, and finishes. The limit of the analysis does not count while it waits; a second commission is
// refused; the long text of the end of the tools goes back as PRONTO; nothing secret, no code, no patch
// and no folder of the machine goes to the provider.
func TestCodeAnalysisAnswersTheModel(t *testing.T) {
	shorten(t, 600*time.Millisecond, time.Minute)
	s, srv := codeFixture(t, 1500*time.Millisecond)
	// The folders of the installation and of the user, quoted by an error, as a failed git clone does.
	home, _ := os.UserHomeDir()
	s.e.Store.Event(s.d.ID, "sources_failed", "git clone falhou em "+filepath.Join(s.e.Root, "sources", "x")+" e em "+filepath.Join(home, ".gitconfig"))
	long := strings.Repeat("Minha análise completa da parada, que não precisa voltar. ", 40)
	srv.Add(
		llmtest.Calls(llmtest.Call("c1", codeToolName, `{"pergunta":"`+codeQuestion+`"}`), llmtest.Call("c0", "listar_eventos", `{}`)),
		llmtest.Calls(llmtest.Call("c2", codeToolName, `{"pergunta":"Outra pergunta sobre o código, bem objetiva."}`)),
		llmtest.Text(long),
		limitsAnswer(s.d.ID),
	)
	runUntil(t, s.e, coordinationOver(t, s.e, s.d.ID))
	c := coordinations(t, s.e, s.d.ID)[0]
	if c.Status != core.CoordDone || c.Answerer != core.AnswererModel {
		t.Fatalf("the limit of the analysis counted while it waited: %+v", c)
	}
	if len(c.Code) != 1 {
		t.Fatalf("%+v", c.Code)
	}
	a := c.Code[0]
	if a.Status != core.CodeDone || a.Question != codeQuestion || a.Agent != "Conta C" || a.AgentID != s.coord.ID || a.ModelRunID != c.RunID || a.RunID == "" || len(a.Runs) != 1 || a.Answer == nil || a.Answer.Confidence != "high" {
		t.Fatalf("%+v", a)
	}
	if strings.Contains(a.Answer.Answer, plantedSource) || strings.Contains(a.Answer.Answer, plantedEnv) || len(a.Answer.Evidence) != 1 || !strings.Contains(a.Answer.Answer, "[trecho de código omitido]") {
		t.Fatalf("%+v", a.Answer)
	}
	if got := core.CodeAnalysisText(c); got != "com análise de código por Conta C" {
		t.Fatal(got)
	}
	if !strings.Contains(allEvents(t, s.e), "O coordenador pediu a uma conta de agente uma análise do código: "+codeQuestion) {
		t.Fatal(allEvents(t, s.e))
	}
	// Both runs are runs of the coordination: the model's and the agent's.
	var run core.Run
	if err := s.e.Store.Get("run", a.RunID, &run); err != nil || run.DemandID != c.ID || run.Stage != core.Coordination || run.AgentID != s.coord.ID || run.Status != "passed" {
		t.Fatalf("%+v %v", run, err)
	}
	if runs, _ := s.e.Store.Runs(c.ID); len(runs) != 2 {
		t.Fatalf("%+v", runs)
	}
	// The agent got the question, the code read-only at the candidate commit and its own schema.
	s.run.mu.Lock()
	req := s.run.requests[len(s.run.requests)-1]
	calls := len(s.run.requests)
	s.run.mu.Unlock()
	if calls != 1 || !req.CodeQuestion || len(req.Sources) != 1 || req.Sources[0].Commit != s.d.CandidateSHA || !strings.Contains(req.Prompt, codeQuestion) || !strings.Contains(req.Prompt, "NUNCA copie código-fonte") || req.Demand.Product.Platform != "linux" {
		t.Fatalf("%d %+v", calls, req)
	}
	// The conversation: the tool offered once, the answer as its result, the second one refused, the
	// long text not sent back.
	reqs := srv.Requests()
	if len(reqs) != 4 {
		t.Fatalf("%d requests", len(reqs))
	}
	if names := toolNames(reqs[0]); len(names) != 14 || names[13] != codeToolName || !strings.Contains(reqs[0].Messages[0].Content, "use analisar_codigo") || !strings.Contains(reqs[0].Messages[0].Content, "PRONTO") {
		t.Fatalf("%v\n%s", names, reqs[0].Messages[0].Content)
	}
	if len(reqs[1].Tools) != 13 {
		t.Fatal("offered again after the commission")
	}
	result := reqs[1].ToolResults()["c1"]
	if !strings.Contains(result, "O total é somado item a item") || !strings.Contains(result, `"confianca":"alta"`) || !strings.Contains(result, "pedido.go:1") || len(result) > codeResultMax {
		t.Fatal(result)
	}
	if got := reqs[2].ToolResults()["c2"]; !strings.Contains(got, "só uma é permitida") {
		t.Fatal(got)
	}
	final := reqs[3].Messages
	if last := final[len(final)-2]; last.Role != llm.RoleAssistant || last.Content != modelReady {
		t.Fatalf("%+v", last)
	}
	noSecretsSent(t, srv)
	for i, r := range reqs {
		body := string(r.Raw)
		if strings.Contains(body, "Minha análise completa") || strings.Contains(body, s.e.Root) || (len(home) > 1 && strings.Contains(body, home+"/")) {
			t.Fatalf("request %d carries the long text or a folder of the machine:\n%s", i+1, body)
		}
	}
	if events := reqs[1].ToolResults()["c0"]; !strings.Contains(events, dataMarker+"/sources/x") || (len(home) > 1 && !strings.Contains(events, homeMarker+"/.gitconfig")) {
		t.Fatal("the folders of the machine were not replaced:", events)
	}
	// The transcript of the analysis has the question, the wait and the size of the answer.
	log, err := os.ReadFile(filepath.Join(s.e.Root, "runs", c.RunID, "run.log"))
	if err != nil || !strings.Contains(string(log), "Análise de código pedida") || !strings.Contains(string(log), codeQuestion) || !strings.Contains(string(log), "Análise de código: resposta de") {
		t.Fatalf("%v\n%s", err, log)
	}
	if h := s.e.CoordinatorHealth(); h.CodeLastHour != 1 || h.CodePerHour != core.DefaultCodePerHour || h.CodeWaiting != 0 || h.CodeRunning != 0 {
		t.Fatalf("%+v", h.CodeHealth)
	}
	// The commission adds no use of the model by itself: the four requests.
	if use := s.e.ModelUseToday().Of(ModelForCoordination); use.Requests != 4 {
		t.Fatalf("%+v", use)
	}
}

// The tool is offered only when an analysis of code can be done: the setting on and under its
// ceiling, an account with the role, a candidate commit and a repository, no drain.
func TestCodeAnalysisOffered(t *testing.T) {
	s, _ := codeFixture(t, 0)
	if why := s.e.codeUnavailable(*s.d); why != "" {
		t.Fatal(why)
	}
	if !strings.Contains(modelSystem(true), "analisar_codigo") || strings.Contains(modelSystem(false), "analisar_codigo") || !strings.Contains(modelSystem(false), "O código do produto não está disponível") {
		t.Fatal("system message")
	}
	noCommit := *s.d
	noCommit.CandidateSHA = ""
	if why := s.e.codeUnavailable(noCommit); !strings.Contains(why, "commit candidato") {
		t.Fatal(why)
	}
	// The ceiling of the latest hour, of every coordination of the installation.
	other := core.CoordinationDoc{ID: core.ID(), DemandID: "outra", Status: core.CoordDone}
	for range core.DefaultCodePerHour {
		other.Code = append(other.Code, core.CodeAnalysis{Question: codeQuestion, AskedAt: core.Now(), Status: core.CodeDone})
	}
	other.Code[0].AskedAt = time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339Nano)
	s.e.Store.Put(core.CoordinationKind, other.ID, other)
	if why := s.e.codeUnavailable(*s.d); why != "" {
		t.Fatal("an old one counted:", why)
	}
	other.Code = append(other.Code, core.CodeAnalysis{Question: codeQuestion, AskedAt: core.Now(), Status: core.CodeFailed})
	s.e.Store.Put(core.CoordinationKind, other.ID, other)
	if why := s.e.codeUnavailable(*s.d); !strings.Contains(why, "6 análises de código na última hora") {
		t.Fatal(why)
	}
	s.e.Store.Delete(core.CoordinationKind, other.ID)
	// 0 turns it off.
	setMode(t, s.e, core.CoordinatorShadow, func(set *core.Settings) { v := 0; set.CoordinatorCodePerHour = &v })
	if why := s.e.codeUnavailable(*s.d); !strings.Contains(why, "desligada") {
		t.Fatal(why)
	}
	setMode(t, s.e, core.CoordinatorShadow, func(set *core.Settings) { set.CoordinatorCodePerHour = nil })
	// No account with the role (a busy one would do).
	coord := s.coord
	coord.Enabled = false
	s.e.Store.Put("agent", coord.ID, coord)
	if why := s.e.codeUnavailable(*s.d); !strings.Contains(why, "nenhuma conta") {
		t.Fatal(why)
	}
	s.e.Store.Put("agent", s.coord.ID, s.coord)
	s.e.Drain(time.Hour, false, "Ana")
	if why := s.e.codeUnavailable(*s.d); !strings.Contains(why, "dreno") {
		t.Fatal(why)
	}
	s.e.ResumeDrain("Ana")
	// Not offered: the model is not told of it, and a call of it anyway is refused.
	setMode(t, s.e, core.CoordinatorShadow, func(set *core.Settings) { v := 0; set.CoordinatorCodePerHour = &v })
	srv := withModel(t, s.e)
	srv.Add(llmtest.Calls(llmtest.Call("c1", codeToolName, `{"pergunta":"`+codeQuestion+`"}`)), llmtest.Text("PRONTO"), limitsAnswer(s.d.ID))
	runUntil(t, s.e, coordinationOver(t, s.e, s.d.ID))
	reqs := srv.Requests()
	if len(reqs) != 3 || len(reqs[0].Tools) != 13 || !strings.Contains(reqs[1].ToolResults()["c1"], "não está disponível") || s.run.calls() != 0 {
		t.Fatalf("%d %+v", len(reqs), reqs[1].ToolResults())
	}
	if c := coordinations(t, s.e, s.d.ID)[0]; c.Status != core.CoordDone || len(c.Code) != 0 {
		t.Fatalf("%+v", c)
	}
}

// A question out of its size is refused as an error of the call, and the analysis may still ask one.
func TestCodeAnalysisQuestionSize(t *testing.T) {
	s, srv := codeFixture(t, 0)
	srv.Add(
		llmtest.Calls(llmtest.Call("c1", codeToolName, `{"pergunta":"curta"}`)),
		llmtest.Calls(llmtest.Call("c2", codeToolName, `{"pergunta":"`+codeQuestion+`"}`)),
		llmtest.Text("PRONTO"), limitsAnswer(s.d.ID))
	runUntil(t, s.e, coordinationOver(t, s.e, s.d.ID))
	reqs := srv.Requests()
	if got := reqs[1].ToolResults()["c1"]; !strings.Contains(got, "de 20 a 2000 caracteres") {
		t.Fatal(got)
	}
	if got := reqs[2].ToolResults()["c2"]; !strings.Contains(got, "O total é somado") {
		t.Fatal(got)
	}
}

// codeEdge runs an analysis that commissions one analysis of code and gives the result the model got
// and the coordination at the end.
func codeEdge(t *testing.T, s coordSetup, srv *llmtest.Server, during func()) (string, core.CoordinationDoc) {
	t.Helper()
	srv.Add(llmtest.Calls(llmtest.Call("c1", codeToolName, `{"pergunta":"`+codeQuestion+`"}`)), llmtest.Text("PRONTO"), limitsAnswer(s.d.ID))
	if during != nil {
		during()
	}
	runUntil(t, s.e, coordinationOver(t, s.e, s.d.ID))
	list := coordinations(t, s.e, s.d.ID)
	c := list[len(list)-1]
	reqs := srv.Requests()
	if len(reqs) < 2 {
		t.Fatalf("%d requests", len(reqs))
	}
	if c.Status != core.CoordDone || c.Answerer != core.AnswererModel {
		t.Fatalf("the analysis of code failed the coordination: %+v", c)
	}
	noSecretsSent(t, srv)
	return reqs[1].ToolResults()["c1"], c
}

// The edges: none of them fails the coordination; the model gets why in words and finishes.
func TestCodeAnalysisNoAccountInTime(t *testing.T) {
	shorten(t, time.Minute, 300*time.Millisecond)
	s, srv := codeFixture(t, 0)
	s.e.mu.Lock()
	s.e.active["ocupado"] = active{agent: s.coord.ID, cancel: func() {}}
	s.e.mu.Unlock()
	result, c := codeEdge(t, s, srv, nil)
	if !strings.Contains(result, "não pôde ser feita") || !strings.Contains(result, "nenhuma conta com o papel de coordenação ficou livre") || !strings.Contains(result, "diga em findings") {
		t.Fatal(result)
	}
	if c.Code[0].Status != core.CodeFailed || s.run.calls() != 0 {
		t.Fatalf("%+v", c.Code)
	}
}

func TestCodeAnalysisHarnessFails(t *testing.T) {
	s, srv := codeFixture(t, 0)
	s.run.code = func(context.Context, runner.Request) (core.Report, error) {
		return core.Report{}, errors.New("o executor caiu; fim do log: " + plantedSource)
	}
	result, c := codeEdge(t, s, srv, nil)
	if !strings.Contains(result, "terminou com erro") || strings.Contains(result, plantedSource) || c.Code[0].Status != core.CodeFailed {
		t.Fatal(result)
	}
	var run core.Run
	if s.e.Store.Get("run", c.Code[0].RunID, &run); run.Status != "failed" {
		t.Fatalf("%+v", run)
	}
}

func TestCodeAnalysisOutOfSchema(t *testing.T) {
	s, srv := codeFixture(t, 0)
	s.run.code = func(context.Context, runner.Request) (core.Report, error) {
		return core.Report{Verdict: "passed", Summary: "Pronto.", CodeAnswer: &core.CodeAnswer{Answer: "sim", Confidence: "talvez"}}, nil
	}
	result, c := codeEdge(t, s, srv, nil)
	if !strings.Contains(result, "não seguiu o formato pedido") || c.Code[0].Status != core.CodeFailed {
		t.Fatal(result)
	}
}

// A refused credential quarantines the account, as always, and the commission tries another account
// once.
func TestCodeAnalysisRefusedCredentialThenAnotherAccount(t *testing.T) {
	s, srv := codeFixture(t, 0)
	second := s.coord
	second.ID, second.Name = "conta-coordenacao-2", "Conta D"
	s.e.Store.Put("agent", second.ID, second)
	good := codeAnswered(0)
	s.run.code = func(ctx context.Context, req runner.Request) (core.Report, error) {
		if req.Agent.ID == s.coord.ID {
			return core.Report{}, errors.New("API Error: 401 OAuth token has expired")
		}
		return good(ctx, req)
	}
	// The first account is the one free: the second waits busy until the first refused.
	s.e.mu.Lock()
	s.e.active["ocupado"] = active{agent: second.ID, cancel: func() {}}
	s.e.mu.Unlock()
	result, c := codeEdge(t, s, srv, func() {
		go func() {
			for i := 0; i < 1000; i++ {
				if list := coordinations(t, s.e, s.d.ID); len(list[0].Code) > 0 && len(list[0].Code[0].Runs) > 0 {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			for i := 0; i < 1000; i++ {
				var a core.Agent
				if s.e.Store.Get("agent", s.coord.ID, &a); a.Quarantine != nil {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			s.e.mu.Lock()
			delete(s.e.active, "ocupado")
			s.e.mu.Unlock()
		}()
	})
	a := c.Code[0]
	if !strings.Contains(result, "O total é somado") || a.Status != core.CodeDone || a.Agent != "Conta D" || len(a.Runs) != 2 {
		t.Fatalf("%s\n%+v", result, a)
	}
	var first core.Agent
	if s.e.Store.Get("agent", s.coord.ID, &first); first.Quarantine == nil {
		t.Fatal("the account that refused was not quarantined")
	}
}

// A drain answers at once a commission that has not started; one already running is waited for.
func TestCodeAnalysisDrain(t *testing.T) {
	s, srv := codeFixture(t, 0)
	s.e.mu.Lock()
	s.e.active["ocupado"] = active{agent: s.coord.ID, cancel: func() {}}
	s.e.mu.Unlock()
	start := time.Now()
	result, c := codeEdge(t, s, srv, func() {
		go func() {
			for i := 0; i < 2000 && !codeReached(t, s.e, s.d.ID, core.CodeWaiting)(); i++ {
				time.Sleep(10 * time.Millisecond)
			}
			s.e.Drain(time.Hour, false, "Ana")
		}()
	})
	if !strings.Contains(result, "dreno") || c.Code[0].Status != core.CodeFailed || time.Since(start) > 15*time.Second || s.run.calls() != 0 {
		t.Fatalf("%s %+v", result, c.Code)
	}
	// While draining, no commission starts: the tool is not offered.
	if why := s.e.codeUnavailable(*s.d); !strings.Contains(why, "dreno") {
		t.Fatal(why)
	}
	s.e.ResumeDrain("Ana")

	// Running when the drain begins: it ends with its answer.
	s, srv = codeFixture(t, 800*time.Millisecond)
	result, c = codeEdge(t, s, srv, func() {
		go func() {
			for i := 0; i < 2000 && !codeReached(t, s.e, s.d.ID, core.CodeRunning)(); i++ {
				time.Sleep(10 * time.Millisecond)
			}
			s.e.Drain(time.Hour, false, "Ana")
		}()
	})
	if !strings.Contains(result, "O total é somado") || c.Code[0].Status != core.CodeDone {
		t.Fatalf("%s %+v", result, c.Code)
	}
	if !s.e.Draining().Active {
		t.Fatal("the drain ended")
	}
}

// A new stop while the agent reads the code cancels both the analysis and the commission.
func TestCodeAnalysisSuperseded(t *testing.T) {
	s, srv := codeFixture(t, time.Hour)
	srv.Add(llmtest.Calls(llmtest.Call("c1", codeToolName, `{"pergunta":"`+codeQuestion+`"}`)))
	first := coordinations(t, s.e, s.d.ID)[0]
	runWhile(t, s.e, codeReached(t, s.e, s.d.ID, core.CodeRunning))
	start := time.Now()
	stop(t, s.e, s.d, "limite de tempo da etapa esgotado (5 min)")
	srv.Add(llmtest.Text("PRONTO"), limitsAnswer(s.d.ID))
	runUntil(t, s.e, func() bool {
		var c core.CoordinationDoc
		s.e.Store.Get(core.CoordinationKind, first.ID, &c)
		return c.Status == core.CoordSuperseded && len(c.Code) == 1 && c.Code[0].Status == core.CodeCancelled
	})
	if time.Since(start) > 10*time.Second {
		t.Fatal("not cancelled")
	}
	var c core.CoordinationDoc
	s.e.Store.Get(core.CoordinationKind, first.ID, &c)
	var run core.Run
	if s.e.Store.Get("run", c.Code[0].RunID, &run); run.Status != "failed" {
		t.Fatalf("%+v", run)
	}
	s.e.mu.Lock()
	left := len(s.e.codeAsks)
	_, active := s.e.active[codeKey(first.ID)]
	s.e.mu.Unlock()
	if left != 0 || active {
		t.Fatal("the commission stayed open")
	}
}

// A restart loses the conversation: the coordination goes back to the queue with a try, and the
// commission and its run are closed as failed.
func TestCodeAnalysisRestart(t *testing.T) {
	s, _ := codeFixture(t, 0)
	c := coordinations(t, s.e, s.d.ID)[0]
	r := core.Run{ID: core.ID(), DemandID: c.ID, Stage: core.Coordination, AgentID: s.coord.ID, Status: "interrupted", StartedAt: core.Now()}
	s.e.Store.Put("run", r.ID, r)
	c.Status, c.RunID, c.StartedAt = core.CoordRunning, "modelo", core.Now()
	c.Code = []core.CodeAnalysis{{Question: codeQuestion, AskedAt: core.Now(), Status: core.CodeRunning, RunID: r.ID, Runs: []string{r.ID}, Agent: "Conta C"},
		{Question: codeQuestion, AskedAt: core.Now(), Status: core.CodeWaiting}}
	s.e.Store.Put(core.CoordinationKind, c.ID, c)
	if err := s.e.recoverCoordinations(); err != nil {
		t.Fatal(err)
	}
	s.e.Store.Get(core.CoordinationKind, c.ID, &c)
	if c.Status != core.CoordQueued || c.Tries != 1 {
		t.Fatalf("%+v", c)
	}
	for _, a := range c.Code {
		if a.Status != core.CodeFailed || !strings.Contains(a.Error, "reiniciou") {
			t.Fatalf("%+v", a)
		}
	}
	s.e.Store.Get("run", r.ID, &r)
	if r.Status != "failed" || r.FinishedAt == "" {
		t.Fatalf("%+v", r)
	}
	if open, _ := s.e.Store.CoordinationsWithOpenCode(); len(open) != 0 {
		t.Fatalf("%+v", open)
	}
}

// The folders of the machine never go to the provider, in any form.
func TestScrubPaths(t *testing.T) {
	scrub := scrubPaths(map[string]string{`C:\Users\fulano\AppData\praxis`: dataMarker, `C:\Users\fulano`: homeMarker})
	in := strings.Join([]string{
		`falhou em C:\Users\fulano\AppData\praxis\runs\x`,
		`c:/Users/fulano/AppData/praxis/db`,
		`{"erro":"C:\\Users\\fulano\\AppData\\praxis\\sources"}`,
		`config em C:\Users\fulano\.gitconfig`,
		`c:\Users\fulano`,
		`outra pessoa: C:\Users\fulano2\x`,
	}, "\n")
	got := scrub(in)
	want := strings.Join([]string{
		`falhou em <dados>\runs\x`,
		`<dados>/db`,
		`{"erro":"<dados>\\sources"}`,
		`config em <pasta-pessoal>\.gitconfig`,
		`<pasta-pessoal>`,
		`outra pessoa: C:\Users\fulano2\x`,
	}, "\n")
	if got != want {
		t.Fatalf("\n%s\n---\n%s", got, want)
	}
	unix := scrubPaths(map[string]string{"/home/fulano/praxis-data": dataMarker, "/home/fulano": homeMarker, "/": homeMarker})
	if got := unix("em /home/fulano/praxis-data/runs e /home/fulano/.config e /home/fulanos"); got != "em <dados>/runs e <pasta-pessoal>/.config e /home/fulanos" {
		t.Fatal(got)
	}
}

// The dossier masks before it cuts: a secret across the cut of a log or of the summary of the stops
// leaves no piece of itself.
func TestDossierCutDoesNotSplitASecret(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "run.log")
	const max = 1 << 10
	// One long line: the cut falls 6 bytes into the secret.
	text := strings.Repeat("a", 3000) + plantedEnv + strings.Repeat("b", max-len(plantedEnv)+6)
	os.WriteFile(name, []byte(text), 0o644)
	b, err := tailFile(name, max, plantedSecrets)
	if err != nil || strings.Contains(string(b), plantedEnv[6:]) || strings.Contains(string(b), plantedEnv[8:]) || !strings.Contains(string(b), "[REDACTED]") {
		t.Fatalf("%v\n%s", err, b)
	}
	// The event that ended a stop is cut at 200 characters in the summary: masked first.
	s, _ := codeFixture(t, 0)
	s.e.Store.Event(s.d.ID, "limits", strings.Repeat("x", 180)+plantedEnv+" fim")
	stop(t, s.e, s.d, "limite de tempo da etapa esgotado (5 min)")
	d, err := s.e.Dossier(context.Background(), s.d.ID)
	if err != nil {
		t.Fatal(err)
	}
	summary := stopsSummary(d.Stops)
	if strings.Contains(summary, plantedEnv[:8]) || !strings.Contains(summary, "destravada por") {
		t.Fatal(summary)
	}
}

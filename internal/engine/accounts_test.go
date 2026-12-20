package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

// harnessError is the error of a harness as the runner returns it: the exit of the container and
// the tail of its stream (runner/stage.go), marked as the engine marks the error of Execute.
func harnessError(tail string) error {
	return &agentError{fmt.Errorf("container terminou com erro: exit status 1: %s", tail)}
}

// The texts the harnesses really print when an account has no use left, from the stream and from
// the exit, are recognized; the moment it comes back is read when there is one. A number that only
// contains 429, or a stage that failed for its own reason, is not a limit.
func TestUsageLimitIsReadFromTheHarnessesOwnWords(t *testing.T) {
	now := time.Unix(1797000000, 0)
	reset := now.Add(3*time.Hour + 20*time.Minute)
	cases := []struct {
		name, text string
		limited    bool
		until      time.Time
	}{
		{"claude exit with epoch", fmt.Sprintf("Claude AI usage limit reached|%d", reset.Unix()), true, reset.Add(time.Minute)},
		{"claude stream, five hours full", fmt.Sprintf(`{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","five_hour":{"utilization":1,"resetsAt":%d},"seven_day":{"utilization":0.42,"resetsAt":%d}}}`, reset.Unix(), now.Add(100*time.Hour).Unix()), true, reset.Add(time.Minute)},
		{"claude stream, both windows full", fmt.Sprintf(`"five_hour":{"utilization":1.0,"resetsAt":%d},"seven_day_opus":{"utilization":1,"resetsAt":%d}`, reset.Unix(), now.Add(20*time.Hour).Unix()), true, now.Add(20*time.Hour + time.Minute)},
		{"claude text without moment", "You've hit your limit · resets 9pm (America/Sao_Paulo)", true, now.Add(15 * time.Minute)},
		{"claude five-hour text", "5-hour limit reached ∙ resets 9pm", true, now.Add(15 * time.Minute)},
		{"codex try again", "stream error: You've hit your usage limit. Upgrade to Pro (https://chatgpt.com/explore/pro) or try again in 2 hours 13 minutes.", true, now.Add(2*time.Hour + 14*time.Minute)},
		{"codex usage_limit_reached", `{"type":"error","error":{"type":"usage_limit_reached","message":"The usage limit has been reached","resets_at":` + fmt.Sprint(reset.Unix()) + `}}`, true, reset.Add(time.Minute)},
		{"api 429", `API Error: 429 {"type":"error","error":{"type":"rate_limit_error","message":"This request would exceed the rate limit for your organization"}}`, true, now.Add(15 * time.Minute)},
		{"quota", `{"error":{"code":"insufficient_quota","message":"You exceeded your current quota"}}`, true, now.Add(15 * time.Minute)},
		{"a count that contains 429", "1429 testes passaram, 3 falharam", false, time.Time{}},
		{"a failure of its own", "npm ERR! Test failed. See above for more details.", false, time.Time{}},
		{"a refused credential", `API Error: 401 {"type":"error","error":{"type":"authentication_error","message":"OAuth token has expired."}}`, false, time.Time{}},
	}
	for _, c := range cases {
		limited, until := usageLimit(c.text, now)
		if limited != c.limited || !until.Equal(c.until) {
			t.Errorf("%s: got %v %s, want %v %s", c.name, limited, until, c.limited, c.until)
		}
	}
}

// The pause lasts until the window that refused resets, never until the reset of a window that still
// allows (production, 12/12: the five hours refused and came back at 13:00, the week was 34% used and
// reset the next day at 12:00; three accounts paused until then). The texts keep the structure of the
// real ones, with invented ids: the stream of Claude Code with its windows, the error with the
// rate_limit_info of the window that refused, and the tail of the log cut in the middle of the JSON.
func TestUsageLimitPausesUntilTheWindowThatRefused(t *testing.T) {
	now := time.Unix(1797000000, 0)
	hours, week := now.Add(3*time.Hour).Unix(), now.Add(23*time.Hour).Unix()
	windows := fmt.Sprintf(`nifiedWindows":{"five_hour":{"utilization":1,"resetsAt":%d,"status":"rejected","surpassedThreshold":1},"seven_day":{"utilization":0.34,"resetsAt":%d,"status":"allowed"}}},"uuid":"00000000-0000-4000-8000-000000000001","session_id":"00000000-0000-4000-8000-000000000002"}`, hours, week)
	assistant := `{"type":"assistant","message":{"content":[{"type":"text","text":"You've hit your 5-hour limit · resets 1pm (America/Sao_Paulo)"}]},"session_id":"00000000-0000-4000-8000-000000000002","uuid":"00000000-0000-4000-8000-000000000003",`
	info := fmt.Sprintf(`"error":"rate_limit","request_id":"req_0000000000teste","is_api_error_message":true,"api_error_status":429,"api_error":"usage_limit_reached","api_error_params":{"rate_limit_info":{"status":"rejected","resetsAt":%d,"rateLimitType":"five_hour","overageStatus":"rejected","overageDisabledReason":"org_level_disabled","isUsingOverage":false}},"api_error_type":"rate_limit_error","api_error_origin":"first_party"}`, hours)
	warning := fmt.Sprintf(`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed_warning","resetsAt":%d,"rateLimitType":"seven_day","utilization":0.34,"isUsingOverage":false},"uuid":"00000000-0000-4000-8000-000000000004"}`, week)
	tail := "container terminou com erro: exit status 1: "
	cases := []struct {
		name, text string
		until      time.Time
	}{
		{"windows of the stream", tail + `{"type":"rate_limit_event","rate_limit_info":{"u` + windows + "\n" + assistant + info, now.Add(3*time.Hour + time.Minute)},
		{"windows cut at the start", tail + windows + "\n" + assistant + info, now.Add(3*time.Hour + time.Minute)},
		{"rate_limit_info alone", tail + info, now.Add(3*time.Hour + time.Minute)},
		{"a warning of the week before the error", tail + warning + "\n" + assistant + info, now.Add(3*time.Hour + time.Minute)},
		{"cut inside the five hours", tail + windows[strings.Index(windows, "ilization"):] + "\nYou've hit your 5-hour limit · resets 1pm", now.Add(3*time.Hour + time.Minute)},
		{"only the week, allowed, survived the cut", tail + windows[strings.Index(windows, `}`)+2:] + "\nYou've hit your 5-hour limit · resets 1pm", now.Add(15 * time.Minute)},
		{"the week allowed, the moment of the limit elsewhere", tail + warning + fmt.Sprintf("\nClaude AI usage limit reached|%d", hours), now.Add(3*time.Hour + time.Minute)},
	}
	for _, c := range cases {
		limited, until := usageLimit(c.text, now)
		if !limited || !until.Equal(c.until) {
			t.Errorf("%s: got %v %s, want %s", c.name, limited, until, c.until)
		}
	}
	// Without knowing which window refused, the nearest moment ahead, not the latest; one in the past
	// does not count.
	unknown := fmt.Sprintf(`Claude AI usage limit reached|%d {"type":"usage_limit_reached","message":"The usage limit has been reached","resets_at":%d} {"resets_at":%d}`, now.Add(-time.Hour).Unix(), week, hours)
	if limited, until := usageLimit(unknown, now); !limited || !until.Equal(now.Add(3*time.Hour+time.Minute)) {
		t.Errorf("unknown windows: %v %s", limited, until)
	}
	// A window that allows says nothing of a limit by itself.
	if limited, _ := usageLimit(fmt.Sprintf(`"seven_day":{"utilization":0.34,"resetsAt":%d,"status":"allowed"}`, week), now); limited {
		t.Error("an allowed window taken for a limit")
	}
}

// The moment of return is bounded: a minute later than the provider says, at most a day ahead; in
// the past, absent or out of reason, the usual 15 minutes.
func TestResetMomentIsBoundedAndFallsBack(t *testing.T) {
	now := time.Unix(1797000000, 0)
	text := func(at int64) string { return fmt.Sprintf("Claude AI usage limit reached|%d", at) }
	cases := map[string]struct {
		text string
		want time.Time
	}{
		"in an hour":       {text(now.Add(time.Hour).Unix()), now.Add(time.Hour + time.Minute)},
		"in the past":      {text(now.Add(-time.Hour).Unix()), now.Add(15 * time.Minute)},
		"absent":           {"Claude AI usage limit reached", now.Add(15 * time.Minute)},
		"30 hours ahead":   {text(now.Add(30 * time.Hour).Unix()), now.Add(24 * time.Hour)},
		"40 days ahead":    {text(now.Add(40 * 24 * time.Hour).Unix()), now.Add(15 * time.Minute)},
		"in milliseconds":  {text(now.Add(time.Hour).UnixMilli()), now.Add(15 * time.Minute)},
		"zero":             {`"five_hour":{"utilization":1,"resetsAt":0}`, now.Add(15 * time.Minute)},
		"not a number":     {`"five_hour":{"utilization":1,"resetsAt":"amanhã"}`, now.Add(15 * time.Minute)},
		"exactly now":      {text(now.Unix()), now.Add(15 * time.Minute)},
		"23 h 59 min away": {text(now.Add(23*time.Hour + 59*time.Minute).Unix()), now.Add(24 * time.Hour)},
	}
	for name, c := range cases {
		if ok, until := usageLimit(c.text, now); !ok || !until.Equal(c.want) {
			t.Errorf("%s: %v %s, want %s", name, ok, until, c.want)
		}
	}
}

// A refused credential is recognized only by the words of the provider: a 401 the agent saw in
// the product (in its tests, in curl) is not one, nor is a refused Git credential.
func TestRefusedCredentialIsReadOnlyFromTheProvider(t *testing.T) {
	refused := []string{
		`API Error: 401 {"type":"error","error":{"type":"authentication_error","message":"OAuth token has expired. Please obtain a new token or refresh your existing token."}}`,
		`API Error: 401 {"type":"error","error":{"type":"authentication_error","message":"Invalid bearer token"}}`,
		"Invalid API key · Please run /login",
		`Failed to authenticate. API Error: 401 {"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`,
		`unexpected status 401 Unauthorized: {"error":{"message":"Your authentication token has been invalidated. Please try signing in again."}}`,
		"Your access token could not be refreshed because your refresh token was already used. Please log out and sign in again.",
		"OAuth error: invalidated oauth token",
	}
	for _, text := range refused {
		if reason, ok := credentialInvalid(text); !ok || reason == "" {
			t.Errorf("not recognized: %s", text)
		}
	}
	for _, text := range []string{
		"expected status 401, got 200 (tests/login.spec.ts:12)",
		"HTTP/1.1 401 Unauthorized",
		"fatal: Authentication failed for 'https://git.exemplo.test/org/repo.git/'",
		"token expired in the fixture of the test",
	} {
		if _, ok := credentialInvalid(text); ok {
			t.Errorf("taken for a refused credential: %s", text)
		}
	}
}

// Only a harness that ended with an error before its report is retried, with the reason in words; a
// time limit, an invalid report or a delivery that proved nothing are never.
func TestInfraFailureIsOnlyTheEndOfTheHarness(t *testing.T) {
	for text, want := range map[string]string{
		"container terminou com erro: exit status 1: Error: read ECONNRESET":                                           "conexão com o provedor interrompida",
		"comando na VM terminou com erro: exit status 1: API Error: 529 {\"type\":\"overloaded_error\"}":               "provedor sobrecarregado",
		"container terminou com erro: exit status 1: API Error: 500 {\"type\":\"api_error\"}":                          "erro do provedor (5xx)",
		"container terminou com erro: exit status 1: stream disconnected before completion: error sending request":     "conexão com o provedor interrompida",
		"container terminou com erro: exit status 1: unexpected status 502 Bad Gateway":                                "provedor indisponível (5xx)",
		"container terminou com erro: exit status 1: {\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"te": "o harness terminou com erro sem entregar o parecer",
	} {
		if reason, ok := infraFailure(text); !ok || reason != want {
			t.Errorf("%s: %q %v", text, reason, ok)
		}
	}
	for _, text := range []string{
		"limite de tempo da etapa esgotado (45 min)",
		"parecer inválido: verdict ausente",
		"agente não conseguiu comprovar a entrega: faltou o teste",
		"conflito com a branch de destino",
		"container terminou com erro: limite de tempo da etapa esgotado",
	} {
		if _, ok := infraFailure(text); ok {
			t.Errorf("retried: %s", text)
		}
	}
}

// accountRunner fails the stages with the error of a harness while fail has entries, one per stage.
type accountRunner struct {
	*fakeRunner
	fail   []string
	agents []string
}

func (r *accountRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	r.agents = append(r.agents, req.Agent.ID)
	if len(r.fail) > 0 {
		text := r.fail[0]
		r.fail = r.fail[1:]
		return runner.Result{}, fmt.Errorf("container terminou com erro: exit status 1: %s", text)
	}
	return r.fakeRunner.Execute(ctx, req)
}

// team puts the account of the fixture and two more, so that every stage has an independent one.
func team(t *testing.T, e *Engine, a core.Agent) []core.Agent {
	t.Helper()
	out := []core.Agent{}
	for i, name := range []string{"Conta A", "Conta B", "Conta C", "Conta D"} {
		x := a
		x.ID, x.Name = fmt.Sprintf("conta-%d", i+1), name
		e.Store.Put("agent", x.ID, x)
		out = append(out, x)
	}
	return out
}

func tickDemand(t *testing.T, e *Engine, id string) core.Demand {
	t.Helper()
	e.Tick(context.Background())
	e.wg.Wait()
	return load(t, e, id)
}

// An account without use left pauses until the moment the provider gives and the stage goes back
// to the queue for another account, without a failure and without calling anyone; the event says
// until when, in words. When every account that could take it is paused, the board says until when.
func TestAccountWithoutUseLeftPausesUntilItComesBack(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	reset := time.Now().Add(2 * time.Hour).Truncate(time.Second)
	r := &accountRunner{fakeRunner: f, fail: []string{fmt.Sprintf(`{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","five_hour":{"utilization":1,"resetsAt":%d}}}`, reset.Unix())}}
	e.Runner = r
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	accounts := team(t, e, a)
	saved := tickDemand(t, e, d.ID)
	if saved.Status != "waiting_agent" || saved.Stage != core.Analysis || saved.Iteration != 1 || !strings.Contains(saved.Error, "está sem cota até "+core.ClockText(reset.Add(time.Minute), time.Now())) {
		t.Fatalf("%+v", saved)
	}
	kinds := eventKinds(t, e, d.ID)
	if !strings.Contains(kinds, "account_limit") || strings.Contains(kinds, ",error") || strings.Contains(kinds, "notice") {
		t.Fatal(kinds)
	}
	var paused core.Agent
	e.Store.Get("agent", r.agents[0], &paused)
	until, err := time.Parse(time.RFC3339, paused.CooldownUntil)
	if err != nil || !until.Equal(reset.Add(time.Minute)) || paused.Quarantine != nil || !strings.HasPrefix(paused.LastError, "Limite de uso da conta; sem cota até ") {
		t.Fatalf("%+v", paused)
	}
	// Another account takes the stage at once.
	if saved = tickDemand(t, e, d.ID); saved.Stage != core.Development || r.agents[1] == r.agents[0] {
		t.Fatalf("%+v %v", saved, r.agents)
	}
	// Every account that could take a stage paused: the wait ends when the first comes back.
	agents := []core.Agent{}
	for i, x := range accounts {
		x.CooldownUntil = time.Now().Add(time.Duration(4-i) * time.Hour).UTC().Format(time.RFC3339)
		agents = append(agents, x)
	}
	back, ok := AccountsBack(agents, saved, time.Now())
	if want, _ := time.Parse(time.RFC3339, agents[3].CooldownUntil); !ok || !back.Equal(want) {
		t.Fatal(back, ok)
	}
	agents[1].CooldownUntil = ""
	if _, ok := AccountsBack(agents, saved, time.Now()); ok {
		t.Fatal("a free account is not a wait for an account")
	}
}

// A refused credential takes the account out of the draw for good, with the reason and the moment;
// the stage goes back to the queue for another account. The notice goes once, and the account only
// comes back by a person.
func TestRefusedCredentialTakesTheAccountOutOfTheDraw(t *testing.T) {
	e, d, a, f, c := notifyFixture(t)
	r := &accountRunner{fakeRunner: f, fail: []string{`API Error: 401 {"type":"error","error":{"type":"authentication_error","message":"OAuth token has expired. Please obtain a new token or refresh your existing token."}}`}}
	e.Runner = r
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	team(t, e, a)
	saved := tickDemand(t, e, d.ID)
	e.noticeWG.Wait()
	if saved.Status != "waiting_agent" || !strings.Contains(saved.Error, "foi recusada (o token OAuth da conta expirou)") {
		t.Fatalf("%+v", saved)
	}
	var out core.Agent
	e.Store.Get("agent", r.agents[0], &out)
	if out.Quarantine == nil || out.Quarantine.Reason != "o token OAuth da conta expirou" || out.Quarantine.At == "" || out.Quarantine.DemandID != d.ID || out.CooldownUntil != "" || !strings.HasPrefix(out.LastError, "Credencial inválida: o token OAuth da conta expirou.") {
		t.Fatalf("%+v", out)
	}
	if kinds := eventKinds(t, e, d.ID); strings.Count(kinds, core.NoticeAgentInvalid) != 1 || strings.Contains(kinds, ",error") {
		t.Fatal(kinds)
	}
	// A second refusal of the same account records nothing new and sends no second notice.
	e.mu.Lock()
	e.quarantine(out.ID, "outro motivo", &saved)
	e.mu.Unlock()
	e.noticeWG.Wait()
	if got := c.messages(); len(got) != 1 || !strings.Contains(got[0].text, "Conta com credencial inválida") || !strings.Contains(got[0].text, out.Name) || strings.Contains(got[0].text, "test-secret-not-real") {
		t.Fatalf("%+v", got)
	}
	var again core.Agent
	e.Store.Get("agent", out.ID, &again)
	if again.Quarantine.Reason != "o token OAuth da conta expirou" {
		t.Fatal("the first reason was replaced", again.Quarantine)
	}
	// Out of the draw, even long after: it never expires by itself.
	if Eligible(again, saved, nil) {
		t.Fatal("quarantined account drawn")
	}
	if saved = tickDemand(t, e, d.ID); core.Contains(r.agents[1:], out.ID) {
		t.Fatal("quarantined account took a stage", r.agents)
	}
	// Only a person brings it back.
	if _, err := e.ReactivateAgent("conta-desconhecida", "Ana"); err == nil {
		t.Fatal("reactivated an unknown account")
	}
	back, err := e.ReactivateAgent(out.ID, "Ana")
	if err != nil || back.Quarantine != nil || back.LastError != "" || !Eligible(back, saved, nil) && back.Enabled {
		t.Fatal(err, back)
	}
	if _, err := e.ReactivateAgent(out.ID, "Ana"); !errors.Is(err, ErrNotQuarantined) {
		t.Fatal(err)
	}
	if !strings.Contains(allEvents(t, e), "Ana · Conta") {
		t.Fatal(allEvents(t, e))
	}
}

// A refused credential in the triage of a card takes the account out too; the card goes back to the
// queue of the triage.
func TestRefusedCredentialInTriage(t *testing.T) {
	err := &agentError{errors.New("container terminou com erro: exit status 1: Invalid API key · Please run /login")}
	if !credentialRefused(err) || rateLimited(err) {
		t.Fatal("triage detection")
	}
	if credentialRefused(errors.New("git push: Invalid API key")) {
		t.Fatal("an error outside the harness says nothing of the account")
	}
	if !rateLimited(harnessError("Claude AI usage limit reached|1797024600")) {
		t.Fatal("triage limit")
	}
}

// A harness that died on the network runs once more, from the same commit and without a cycle,
// with an event that says it; a second time in the same stage and cycle fails the demand as any
// error. A pause of an account in between is not counted.
func TestInfraFailureIsRetriedOncePerStageAndCycle(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	// The draw after an account pause, without the wait for the account of the role (decision 89,
	// TestChooseForKeepsTheAccountOfTheRole).
	set := core.DefaultSettings
	set.RoleSessions = "off"
	// The rule of before (decision 100 off): proves the behavior with the switch off.
	set.AutoRetry = "off"
	e.Store.Put(core.SettingsKind, core.SettingsID, set)
	r := &accountRunner{fakeRunner: f, fail: []string{"Error: read ECONNRESET"}}
	e.Runner = r
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	team(t, e, a)
	saved := tickDemand(t, e, d.ID)
	if saved.Status != "queued" || saved.Error != "" || saved.Stage != core.Analysis || saved.Iteration != 1 {
		t.Fatalf("%+v", saved)
	}
	events, _ := e.Store.Events(d.ID, 0)
	found := false
	for _, ev := range events {
		if ev.Kind == "infra_retry" {
			found = strings.HasPrefix(ev.Message, "Falha de infraestrutura; nova tentativa automática (1 de 1). ") && strings.Contains(ev.Message, ": conexão com o provedor interrompida. A etapa recomeça do mesmo commit, sem contar ciclo.")
		}
	}
	if !found {
		t.Fatalf("%+v", events)
	}
	if saved = tickDemand(t, e, d.ID); saved.Stage != core.Development || saved.Status != "queued" {
		t.Fatalf("retry did not run the stage: %+v", saved)
	}
	// Development: a pause of an account, then the network twice.
	r.fail = []string{"Claude AI usage limit reached", "API Error: 500 {\"type\":\"api_error\",\"message\":\"Internal server error\"}", "socket hang up"}
	if saved = tickDemand(t, e, d.ID); saved.Status != "waiting_agent" {
		t.Fatalf("%+v", saved)
	}
	if saved = tickDemand(t, e, d.ID); saved.Status != "queued" {
		t.Fatalf("first network failure of development not retried: %+v", saved)
	}
	if saved = tickDemand(t, e, d.ID); saved.Status != "failed" || saved.Iteration != 1 || !strings.Contains(saved.Error, "socket hang up") {
		t.Fatalf("second network failure must fail the demand: %+v", saved)
	}
	if n := strings.Count(eventKinds(t, e, d.ID), "infra_retry"); n != 2 {
		t.Fatal("retries:", n)
	}
	// Errors that are not of the harness are never retried.
	for _, err := range []error{errors.New("parecer inválido: verdict ausente"), &agentError{runner.StageLimit(45)}} {
		if e.retryInfra(&saved, err) {
			t.Fatal("retried", err)
		}
	}
}

// A shared resource at its capacity holds the third stage that would use it, with one event and the
// wait in words; products that declare the same name share it, with the smallest capacity. A stage
// of analysis, which does not use it, is not held, and nothing changes without a resource.
func TestSharedResourceHoldsTheStageOverItsCapacity(t *testing.T) {
	e, base, agents := boardFixture(t)
	e.MaxConcurrent = 10
	var p core.Product
	e.Store.Get("product", base.ProductID, &p)
	p.MaxConcurrent = 10
	p.SharedResources = []core.SharedResource{{Name: "base-homologacao", Capacity: 3}}
	e.Store.Put("product", p.ID, p)
	other := p
	other.ID, other.Name, other.Slug = core.ID(), "Portal", "portal"
	other.SharedResources = []core.SharedResource{{Name: "base-homologacao", Capacity: 2}}
	e.Store.Put("product", other.ID, other)
	free := p
	free.ID, free.Name, free.Slug, free.SharedResources = core.ID(), "Sem base", "sem-base", nil
	e.Store.Put("product", free.ID, free)
	for i := range 4 {
		x := agents[0]
		x.ID, x.Name = fmt.Sprintf("conta-%d", i), fmt.Sprintf("Conta %d", i)
		e.Store.Put("agent", x.ID, x)
	}
	created := time.Now().Add(-time.Hour)
	put := func(name string, product core.Product, stage core.Stage) string {
		d := base
		d.ID, d.Title, d.ProductID, d.Product, d.Stage, d.Status = core.ID(), name, product.ID, product, stage, "queued"
		created = created.Add(time.Minute)
		d.CreatedAt = created.UTC().Format(time.RFC3339Nano)
		e.Store.Put("demand", d.ID, d)
		return d.ID
	}
	// Two stages of the two products already hold the resource (the capacity is the smallest, 2).
	e.mu.Lock()
	e.active["em-uso-1"] = active{agent: "fora-1", product: p.ID, resources: []string{"base-homologacao"}, cancel: func() {}}
	e.active["em-uso-2"] = active{agent: "fora-2", product: other.ID, resources: []string{"base-homologacao"}, cancel: func() {}}
	e.mu.Unlock()
	held := put("Terceira", p, core.Development)
	analysis := put("Análise", other, core.Analysis)
	elsewhere := put("Outro produto", free, core.Development)
	release := make(chan struct{})
	e.Runner = &blockingRunner{fakeRunner: &fakeRunner{}, release: release}
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
		e.wg.Wait()
	}()
	e.Tick(context.Background())
	if waits := e.Waits(); len(waits) != 2 || waits[held] != "Aguardando a base base-homologacao (2 em uso)" || waits[analysis] == "" {
		t.Fatal(waits)
	}
	running := func(id string) bool {
		e.mu.Lock()
		defer e.mu.Unlock()
		_, ok := e.active[id]
		return ok
	}
	if running(held) || running(analysis) || !running(elsewhere) {
		t.Fatal(running(held), running(analysis), running(elsewhere))
	}
	if use := e.Resources(); len(use) != 1 || use[0].Name != "base-homologacao" || use[0].Capacity != 2 || use[0].InUse != 2 || use[0].Waiting != 2 || len(use[0].Products) != 2 {
		t.Fatalf("%+v", use)
	}
	// The next rounds record no second event for the same wait, and the demand keeps its state.
	e.Tick(context.Background())
	if n := strings.Count(eventKinds(t, e, held), "waiting_resource"); n != 1 {
		t.Fatal(eventKinds(t, e, held))
	}
	if d := load(t, e, held); d.Status != "queued" || d.Error != "" {
		t.Fatalf("%+v", d)
	}
	// A stage that held the resource ends: the one that waited starts, holding it.
	e.mu.Lock()
	delete(e.active, "em-uso-1")
	e.mu.Unlock()
	e.Tick(context.Background())
	e.mu.Lock()
	got := e.active[held].resources
	e.mu.Unlock()
	if strings.Join(got, ",") != "base-homologacao" || len(e.Waits()) != 1 || e.Waits()[analysis] == "" {
		t.Fatal(got, e.Waits())
	}
	// Without a resource registered nothing waits.
	if stageResources(free, core.Development) != nil || len(stageResources(p, core.Analysis)) != 1 || stageResources(p, core.Publish) != nil {
		t.Fatal("product resource contract")
	}
}

// blockingRunner keeps every stage running until release closes.
type blockingRunner struct {
	*fakeRunner
	release chan struct{}
}

func (b *blockingRunner) Execute(ctx context.Context, r runner.Request) (runner.Result, error) {
	select {
	case <-b.release:
	case <-ctx.Done():
	}
	return runner.Result{}, errors.New("interrompida")
}

// Legacy case names never remove observations, and a timeout is never dispensed
// merely because all previously declared problems were ignored by a person.
func TestLegacyWaiverNeverWaivesGateTimeout(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	// The rule of before (decision 100 off): proves the behavior with the switch off.
	setAutoRetry(e, "off")
	g := &timeoutRunner{fakeRunner: f}
	e.Runner = g
	for range 2 {
		step(t, e, d, a)
	}
	problem := failingUnit()
	problem.Checks, problem.Cases = []string{"unit"}, []string{"Cadastro > Salva cliente"}
	d.Preexisting = &core.PreexistingBlock{Items: []core.PreexistingItem{{Preexisting: problem, Decision: core.PreexistingIgnore, By: "Ana"}}}
	g.timeout = true
	step(t, e, d, a)
	if d.Stage != core.Testing || d.Status != "failed" || d.Iteration != 1 {
		t.Fatalf("timeout escaped the gate: %s %d %v", d.Stage, d.Iteration, d.Feedback)
	}
	if len(g.cases) != 0 {
		t.Fatal(g.cases)
	}
	runs, _ := e.Store.Runs(d.ID)
	waived := false
	for _, r := range runs {
		for _, c := range r.Checks {
			waived = waived || c.Waived
		}
	}
	if waived {
		t.Fatal("timeout incorrectly recorded as waived")
	}
	// Not waived: the time of the gate fails it.
	d.Stage, d.TestedSHA, d.Preexisting = core.Testing, "", nil
	g.cases = nil
	step(t, e, d, a)
	if d.Stage != core.Testing || d.Status != "failed" || d.Iteration != 1 || g.cases != nil {
		t.Fatalf("%s %d %v", d.Stage, d.Iteration, g.cases)
	}
	// Waived only in part (another problem to resolve cites the same check): the time still fails it.
	resolve := failingUnit()
	resolve.Problem, resolve.Checks = "Outro problema", []string{"unit"}
	d.Preexisting = &core.PreexistingBlock{Items: []core.PreexistingItem{{Preexisting: problem, Decision: core.PreexistingIgnore}, {Preexisting: resolve, Decision: core.PreexistingResolve}}}
	d.Stage, d.TestedSHA = core.Testing, ""
	step(t, e, d, a)
	if d.Stage != core.Testing || d.Status != "failed" || d.Iteration != 1 {
		t.Fatalf("partly waived: %s %d", d.Stage, d.Iteration)
	}
}

// timeoutRunner times its gates out when timeout is set and records the waived cases each one received.
type timeoutRunner struct {
	*fakeRunner
	timeout bool
	cases   []string
}

func (g *timeoutRunner) Check(ctx context.Context, d core.Demand, ws string, c core.Check, live io.Writer) (core.CheckResult, error) {
	g.cases = append(g.cases, runner.WaivedCasesFrom(ctx, c.Name)...)
	if g.timeout {
		err := runner.GateLimit(time.Minute)
		return core.CheckResult{Name: c.Name, Command: c.Command, Output: "compilando\n" + err.Error()}, err
	}
	return g.fakeRunner.Check(ctx, d, ws, c, live)
}

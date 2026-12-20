package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testHook  = "https://chat.googleapis.com/v1/spaces/AAAAteste/messages?key=chave-secreta-de-teste&token=token-secreto-de-teste"
	otherHook = "https://chat.googleapis.com/v1/spaces/BBBBoutro/messages?key=outra-chave-secreta&token=outro-token-secreto"
)

type chatMessage struct{ space, text string }

// chat stands in for Google Chat. Its client routes the requests addressed to
// chat.googleapis.com to the local server, so the webhooks still pass the production validation.
type chat struct {
	srv    *httptest.Server
	mu     sync.Mutex
	got    []chatMessage
	status int
	hold   chan struct{} // non-nil: requests wait for it to close or for the sender to give up
	delay  time.Duration
}

func newChat(t *testing.T) *chat {
	t.Helper()
	c := &chat{status: 200}
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c.hold != nil {
			select {
			case <-c.hold:
			case <-r.Context().Done():
				return
			}
		}
		time.Sleep(c.delay)
		var body struct{ Text string }
		json.NewDecoder(r.Body).Decode(&body)
		c.mu.Lock()
		c.got = append(c.got, chatMessage{space: strings.Split(r.URL.Path, "/")[3], text: body.Text})
		status := c.status
		c.mu.Unlock()
		w.WriteHeader(status)
		if status != 200 {
			// Echo the request, key and token included, to check that the error masks them.
			fmt.Fprintf(w, `{"error":{"message":"falha simulada em %s"}}`, r.URL.String())
		}
	}))
	t.Cleanup(c.srv.Close)
	return c
}

type routeFunc func(*http.Request) (*http.Response, error)

func (f routeFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func (c *chat) client() *http.Client {
	target, _ := url.Parse(c.srv.URL)
	return &http.Client{Transport: routeFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "chat.googleapis.com" {
			return nil, errors.New("destino inesperado")
		}
		r = r.Clone(r.Context())
		r.URL.Scheme, r.URL.Host = "http", target.Host
		return http.DefaultTransport.RoundTrip(r)
	})}
}

func (c *chat) messages() []chatMessage {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]chatMessage{}, c.got...)
}

// setHook changes the current registration of the product: its own webhook ("" for none) and the
// states that send a notice.
func setHook(t *testing.T, e *Engine, productID, hook string, states ...string) {
	t.Helper()
	var p core.Product
	if err := e.Store.Get("product", productID, &p); err != nil {
		t.Fatal(err)
	}
	p.NotifyWebhookID, p.NotifyStates = "", states
	if hook != "" {
		id, err := e.Vault.Put("", hook)
		if err != nil {
			t.Fatal(err)
		}
		p.NotifyWebhookID = id
	}
	e.Store.Put("product", p.ID, p)
}

func notifyFixture(t *testing.T) (*Engine, *core.Demand, core.Agent, *fakeRunner, *chat) {
	t.Helper()
	e, d, a, f, _ := fixture(t)
	c := newChat(t)
	e.NotifyClient = c.client()
	setHook(t, e, d.ProductID, testHook)
	return e, d, a, f, c
}

// allEvents is every event of the controller, of demands and of the registration.
func allEvents(t *testing.T, e *Engine) string {
	t.Helper()
	rows, err := e.Store.DB.Query("SELECT kind||' '||message FROM events ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		rows.Scan(&s)
		out = append(out, s)
	}
	return strings.Join(out, "\n")
}

func leaks(text string) bool {
	for _, s := range []string{"chave-secreta-de-teste", "token-secreto-de-teste", "outra-chave-secreta", "outro-token-secreto"} {
		if strings.Contains(text, s) {
			return true
		}
	}
	return false
}

// Each transition that leaves a demand waiting for a human sends one notice: state in business
// language, title (without Google Chat markup), product, kind, stage, reason and the link to the
// demand page.
func TestEveryHumanWaitSendsANoticeWithItsReason(t *testing.T) {
	e, d, _, _, c := notifyFixture(t)
	e.PublicURL = "https://orq.example/"
	d.Kind, d.Title = core.Bug, "Desconto <users/all> errado"
	cases := []struct {
		kind  string
		stage core.Stage
		why   string
		want  string
	}{
		{core.AwaitingApproval, core.Analysis, "Proposta da análise aguardando aprovação de um humano.", "Motivo: Proposta da análise aguardando aprovação de um humano."},
		{core.RuleBlocked, core.Review, "Bloqueada na homologação: a correção muda regra de negócio (muda). Atacado passa a 15%", "Motivo: Bloqueada na homologação: a correção muda regra de negócio (muda). Atacado passa a 15%"},
		{"cycle_limit", core.Testing, "Limite de ciclos atingido. unit: regression", "Motivo: Limite de ciclos atingido. unit: regression"},
		{"error", core.Development, "processo terminou com código 1", "Motivo: processo terminou com código 1"},
		{"pr_open", core.Publish, "https://forge.test/pr/1", "PR/MR: https://forge.test/pr/1"},
	}
	stages := map[core.Stage]string{core.Analysis: "Análise de produto", core.Development: "Desenvolvimento", core.Testing: "Testes independentes", core.Review: "Homologação", core.Publish: "Pull request"}
	for i, tc := range cases {
		d.Stage = tc.stage
		e.waitHuman(*d, tc.kind, tc.why)
		e.noticeWG.Wait()
		got := c.messages()
		if len(got) != i+1 {
			t.Fatal(tc.kind, len(got))
		}
		text := got[i].text
		for _, want := range []string{"*" + core.NoticeNames[tc.kind] + "*: Desconto ‹users/all› errado\n", "Produto: Test · Tipo: Correção · Etapa: " + stages[tc.stage] + "\n", tc.want, "\n<https://orq.example/#/demands/" + d.ID + "|Abrir a demanda>"} {
			if !strings.Contains(text, want) {
				t.Fatalf("%s: %q missing in\n%s", tc.kind, want, text)
			}
		}
		if strings.Contains(text, "<users/all>") || got[i].space != "AAAAteste" {
			t.Fatal(tc.kind, text, got[i].space)
		}
	}
	if n := strings.Count(eventKinds(t, e, d.ID), "notice_sent"); n != len(cases) {
		t.Fatal(eventKinds(t, e, d.ID))
	}
	// Without PRAXIS_PUBLIC_URL the notice carries the demand ID; an improvement says so; the reason
	// is bounded.
	e.PublicURL, d.Kind = "", core.Improvement
	e.waitHuman(*d, "error", strings.Repeat("x", 3000))
	e.noticeWG.Wait()
	text := c.messages()[len(cases)].text
	if !strings.Contains(text, "\nDemanda: "+d.ID) || strings.Contains(text, "#/demands") || !strings.Contains(text, "Tipo: Melhoria") || strings.Count(text, "x") > maxNoticeReason || !strings.Contains(text, "…") {
		t.Fatal(text)
	}
}

// The real flow sends one notice per transition: the board reading the blocked demand again does
// not repeat it. The PR notice carries the link of the PR.
func TestNoticesFollowTheFlowOncePerTransition(t *testing.T) {
	e, d, a, f, c := notifyFixture(t)
	setContract(e, "off") // the stops of before the contract of the analysis (decision 99)
	e.Runner = &ruleRunner{fakeRunner: f, rules: map[core.Stage]*core.BusinessRule{core.Analysis: changesRule(core.RuleYes, "atacado passa a 15%"), core.Review: keepsRule()}}
	d.Kind = core.Bug
	step(t, e, d, a)
	e.Store.Put("agent", a.ID, a)
	tickAndWait(e)
	tickAndWait(e)
	e.noticeWG.Wait()
	if got := c.messages(); len(got) != 1 || !strings.Contains(got[0].text, "*Bloqueada: muda regra de negócio*") || !strings.Contains(got[0].text, "atacado passa a 15%") || !strings.Contains(got[0].text, "Etapa: Análise de produto") {
		t.Fatal(got)
	}
	accepted, err := e.AcceptRule(d.ID, "", "Ana", nil)
	if err != nil {
		t.Fatal(err)
	}
	*d = accepted
	untilPR(t, e, d, a)
	e.noticeWG.Wait()
	got := c.messages()
	if len(got) != 2 || !strings.Contains(got[1].text, "*PR/MR aberto aguardando merge*") || !strings.Contains(got[1].text, "PR/MR: https://forge.test/pr/1") {
		t.Fatal(got)
	}
	if kinds := eventKinds(t, e, d.ID); strings.Count(kinds, "notice_sent") != 2 || !strings.Contains(kinds, "rule_blocked,notice_sent") {
		t.Fatal(kinds)
	}
}

// failRunner fails the stage with an error that carries secrets.
type failRunner struct{ *fakeRunner }

func (f failRunner) Execute(context.Context, runner.Request) (runner.Result, error) {
	return runner.Result{}, errors.New("falhou com sk-ant-api03-segredo-de-teste-123456 e valor-ambiente-secreto")
}

// A failure reported by the scheduler sends the "Falha" notice with the error masked as the events
// mask it, and also without the values of the product's test environment.
func TestFailureNoticeCarriesTheMaskedError(t *testing.T) {
	e, d, a, f, c := notifyFixture(t)
	e.Runner = failRunner{f}
	var p core.Product
	e.Store.Get("product", d.ProductID, &p)
	p.TestEnvID, _ = e.Vault.Put("", core.JSON(map[string]string{"ERP_SENHA": "valor-ambiente-secreto"}))
	p.TestEnv = []string{"ERP_SENHA"}
	e.Store.Put("product", p.ID, p)
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	e.Store.Put("agent", a.ID, a)
	tickAndWait(e)
	e.noticeWG.Wait()
	if saved := load(t, e, d.ID); saved.Status != "failed" {
		t.Fatal(saved.Status, saved.Error)
	}
	got := c.messages()
	if len(got) != 1 || !strings.Contains(got[0].text, "*Falha*") || !strings.Contains(got[0].text, "[REDACTED]") || strings.Contains(got[0].text, "sk-ant") || strings.Contains(got[0].text, "valor-ambiente-secreto") {
		t.Fatal(got)
	}
}

// The states of the product filter the notices (none listed: all of them); a product without its
// own webhook uses the installation's, and without any nothing is sent. The configuration is the
// current registration, not the copy frozen in the demand.
func TestNoticeConfigurationComesFromTheCurrentRegistration(t *testing.T) {
	e, d, _, _, c := notifyFixture(t)
	send := func(kind string) {
		e.waitHuman(*d, kind, "motivo")
		e.noticeWG.Wait()
	}
	if d.Product.NotifyWebhookID != "" {
		t.Fatal("the frozen copy already had the webhook")
	}
	setHook(t, e, d.ProductID, testHook, core.RuleBlocked)
	send("error")
	send(core.RuleBlocked)
	if got := c.messages(); len(got) != 1 || !strings.Contains(got[0].text, "*Bloqueada: muda regra de negócio*") {
		t.Fatal("filter by product", got)
	}
	setHook(t, e, d.ProductID, otherHook)
	send("error")
	if got := c.messages(); len(got) != 2 || got[1].space != "BBBBoutro" {
		t.Fatal("changed webhook did not apply to the demand in progress", got)
	}
	e.NotifyDefault = testHook
	setHook(t, e, d.ProductID, "")
	send("cycle_limit")
	if got := c.messages(); len(got) != 3 || got[2].space != "AAAAteste" {
		t.Fatal("installation webhook", got)
	}
	e.NotifyDefault = ""
	before := eventKinds(t, e, d.ID)
	send("error")
	if got := c.messages(); len(got) != 3 || strings.Count(eventKinds(t, e, d.ID), "notice") != strings.Count(before, "notice") {
		t.Fatal("sent without a webhook", got)
	}
}

// A destination that fails becomes an event without the URL; the demand does not change. The URL
// never shows in an event or in the log, even when the destination or the transport repeat it.
func TestFailedNoticeIsAnEventAndNeverChangesTheDemand(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	e, d, _, _, c := notifyFixture(t)
	c.status = 500
	d.Status, d.Stage = core.RuleBlocked, core.Review
	e.Store.Put("demand", d.ID, d)
	e.waitHuman(*d, core.RuleBlocked, "motivo")
	e.noticeWG.Wait()
	if saved := load(t, e, d.ID); core.JSON(saved) != core.JSON(*d) {
		t.Fatal("failed notice changed the demand", saved.Status)
	}
	events, _ := e.Store.Events(d.ID, 0)
	last := events[len(events)-1]
	if last.Kind != "notice_failed" || !strings.Contains(last.Message, "500") || !strings.Contains(last.Message, "falha simulada") || !strings.Contains(last.Message, "Bloqueada: muda regra de negócio") {
		t.Fatalf("%+v", last)
	}
	// A transport error that repeats the URL.
	e.NotifyClient = &http.Client{Transport: routeFunc(func(r *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("sem rota para %s", r.URL.String())
	})}
	e.waitHuman(*d, "error", "motivo")
	e.noticeWG.Wait()
	events, _ = e.Store.Events(d.ID, 0)
	if last = events[len(events)-1]; last.Kind != "notice_failed" || !strings.Contains(last.Message, "sem rota para") {
		t.Fatalf("%+v", last)
	}
	if all := allEvents(t, e); leaks(all) || leaks(logs.String()) {
		t.Fatal("webhook leaked:\n", all, "\n", logs.String())
	}
	// The vault unavailable for the product's webhook is an event too, and nothing is sent.
	var p core.Product
	e.Store.Get("product", d.ProductID, &p)
	p.NotifyWebhookID = "segredo-inexistente"
	e.Store.Put("product", p.ID, p)
	e.waitHuman(*d, "error", "motivo")
	events, _ = e.Store.Events(d.ID, 0)
	if last = events[len(events)-1]; last.Kind != "notice_failed" || !strings.Contains(last.Message, "cofre") {
		t.Fatalf("%+v", last)
	}
}

// The shutdown waits briefly for the notices in flight and then cancels them: it never hangs on a
// slow destination, and a cancelled notice is an event. Nothing is sent after it.
func TestShutdownWithAPendingNotice(t *testing.T) {
	timeout, grace := noticeTimeout, noticeGrace
	t.Cleanup(func() { noticeTimeout, noticeGrace = timeout, grace })
	noticeTimeout, noticeGrace = time.Minute, 300*time.Millisecond

	// A slow destination within the grace period: the shutdown waits and the notice goes.
	e, d, _, _, c := notifyFixture(t)
	c.delay = 100 * time.Millisecond
	e.waitHuman(*d, "error", "motivo")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e.Loop(ctx)
	if len(c.messages()) != 1 || !strings.HasSuffix(eventKinds(t, e, d.ID), "notice_sent") {
		t.Fatal("shutdown did not wait for the notice", eventKinds(t, e, d.ID))
	}

	// A destination that does not answer: cancelled after the grace period.
	e, d, _, _, c = notifyFixture(t)
	c.hold = make(chan struct{})
	t.Cleanup(func() { close(c.hold) })
	e.waitHuman(*d, "error", "motivo")
	start := time.Now()
	e.Loop(ctx)
	if elapsed := time.Since(start); elapsed < noticeGrace || elapsed > 5*time.Second {
		t.Fatal("shutdown time", elapsed)
	}
	events, _ := e.Store.Events(d.ID, 0)
	if last := events[len(events)-1]; last.Kind != "notice_failed" || !strings.Contains(last.Message, "cancelado") {
		t.Fatalf("%+v", last)
	}
	e.waitHuman(*d, "error", "motivo")
	events, _ = e.Store.Events(d.ID, 0)
	if last := events[len(events)-1]; last.Kind != "notice_failed" || !strings.Contains(last.Message, "encerrando") {
		t.Fatalf("%+v", last)
	}
}

func TestNoticeTestMessage(t *testing.T) {
	e, d, _, _, c := notifyFixture(t)
	dest, err := e.TestNotice(context.Background(), d.ProductID, "Ana")
	if err != nil || dest != "produto" {
		t.Fatal(dest, err)
	}
	if got := c.messages(); len(got) != 1 || !strings.Contains(got[0].text, "*Aviso de teste*") || !strings.Contains(got[0].text, "Estados que avisam: todos") {
		t.Fatal(got)
	}
	setHook(t, e, d.ProductID, "", core.RuleBlocked, "pr_open")
	if _, err = e.TestNotice(context.Background(), d.ProductID, "Ana"); !errors.Is(err, ErrNoWebhook) {
		t.Fatal(err)
	}
	e.NotifyDefault = otherHook
	if dest, err = e.TestNotice(context.Background(), d.ProductID, "Ana"); err != nil || dest != "instalação" {
		t.Fatal(dest, err)
	}
	if got := c.messages(); len(got) != 2 || got[1].space != "BBBBoutro" || !strings.Contains(got[1].text, "Bloqueada: muda regra de negócio, PR/MR aberto aguardando merge") {
		t.Fatal(got)
	}
	c.status = 403
	if _, err = e.TestNotice(context.Background(), d.ProductID, "Ana"); err == nil || !strings.Contains(err.Error(), "403") || leaks(err.Error()) {
		t.Fatal(err)
	}
	if leaks(allEvents(t, e)) {
		t.Fatal(allEvents(t, e))
	}
}

package api

import (
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// The re-entry after a failure of the platform in the API (decision 100): the switch, the card of a
// demand that waits for a re-entry says when it tries again, the demand carries what was tried, and the
// stop of a failure of the Praxis reaches the news of who administers, of any product, not of who only
// conducts demands.
func TestRecoveryInTheAPI(t *testing.T) {
	ts, s := apiFixture(t)
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10,"auto_retry":"off"}`, nil); code != 200 || !strings.Contains(body, `"auto_retry":"off"`) {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10}`, nil); code != 200 || !strings.Contains(body, `"auto_retry":"off"`) {
		t.Fatal("a save without the switch changed it:", code, body)
	}
	if code, _ := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10,"auto_retry":"talvez"}`, nil); code != 400 {
		t.Fatal("invalid switch", code)
	}

	p := core.Product{ID: core.ID(), Name: "Loja", RepoURL: "https://git.exemplo.test/loja.git", BaseBranch: "main", TargetBranch: "main", Provider: "github", Repository: "org/loja", MaxIterations: 3, MaxConcurrent: 1, Enabled: true}
	s.Put("product", p.ID, p)
	until := time.Now().Add(9 * time.Minute)
	w := core.RecoveryWait{Class: core.RecoverHarness, Stage: core.Development, Iteration: 1, Attempt: 2, Of: 3, At: core.Now(), Until: until.UTC().Format(time.RFC3339Nano)}
	d := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Title: "Pedido", Status: "queued", Stage: core.Development, Iteration: 1, StartedAt: core.Now(), CreatedAt: core.Now(),
		Recovery: &core.Recovery{Pending: &w, Lines: []core.RecoveryLine{{Class: core.RecoverHarness, Stage: core.Development, Iteration: 1, Attempt: 2, Of: 3, WaitMinutes: 10, Error: "container terminou com erro: exit status 137", At: core.Now(), Since: core.Now(), Result: core.RecoveryRetried}}}}
	s.Put("demand", d.ID, d)
	c := card(getBoard(t, ts, "viewer"), d.ID)
	if c.WaitKind != "retry" || !strings.HasPrefix(c.Wait, "Nova tentativa automática às ") || !strings.HasSuffix(c.Wait, "(2 de 3: harness interrompido (container, rede ou provedor))") || c.WaitUntil == "" || c.Attention != nil {
		t.Fatalf("%+v", c)
	}
	if code, body := req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil); code != 200 || !strings.Contains(body, `"recovery":{"pending":{"class":"harness"`) {
		t.Fatal(code, body)
	}

	// The stop of a failure of the Praxis: in the news of who administers.
	stop := core.RecoveryStop{Class: core.RecoverContainer, Stage: core.Testing, Iteration: 2, Attempts: 3, Waits: []int{2, 10, 30}, Error: "criação do container: No such image", At: core.Now(), Watch: 15}
	f := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Title: "Outro pedido", Status: "failed", Stage: core.Testing, Iteration: 2, CreatedAt: core.Now(), Recovery: &core.Recovery{Stop: &stop}}
	f.Error = core.PlatformStopText(stop)
	s.Put("demand", f.ID, f)
	s.Event(f.ID, "error", f.Error)
	s.Event(f.ID, core.NoticePraxisFailure, f.Error)
	addRole(t, s, "administra", core.PermSettings)
	_, adminC := namedUser(t, ts, "Ada", "ada@exemplo.test", "administra")
	if _, body := call(t, ts, "GET", "/me/news", "", adminC, ""); !strings.Contains(body, "Falha do Praxis") || !strings.Contains(body, "Outro pedido") || !strings.Contains(body, "esperas de 2, 10 e 30 min") {
		t.Fatal(body)
	}
	addRole(t, s, "conduz", core.PermDemandsOperate, core.PermDemandsDecide)
	_, anaC := namedUser(t, ts, "Ana", "ana@exemplo.test", "conduz")
	if _, body := call(t, ts, "GET", "/me/news", "", anaC, ""); strings.Contains(body, "Falha do Praxis") {
		t.Fatal(body)
	}
	// The measure: counts for whoever reads the board; the texts of the errors without a class only for
	// who administers.
	s.Event(f.ID, "auto_retry_unclassified", "Testes: erro sem classe conhecida; a demanda para como antes. git fetch: algo novo")
	if code, body := req(t, ts, "GET", "/metrics/flow", "viewer", "", nil); code != 200 || !strings.Contains(body, `"unclassified":1,"texts":[]`) || !strings.Contains(body, `"stops":{"count":1,"open":1`) {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "GET", "/metrics/flow", "admin", "", nil); code != 200 || !strings.Contains(body, `"texts":[{"text":"git fetch: algo novo","count":1}]`) {
		t.Fatal(code, body)
	}
	fc := card(getBoard(t, ts, "viewer"), f.ID)
	if fc.Attention == nil || fc.Attention.Kind != "failed" || !strings.HasPrefix(fc.Attention.Reason, core.PlatformStopPrefix) {
		t.Fatalf("%+v", fc.Attention)
	}
}

package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

type pushFixture struct {
	p       *Pusher
	svc     *pushService
	dev     testDevice
	devID   string
	s       *store.Store
	now     *time.Time
	mu      sync.Mutex
	records map[string]int
}

// pushFixture: Ana with one device on a fake push service, a clock at 14:00 and a ceiling of 10 min.
func newPushFixture(t *testing.T) *pushFixture {
	t.Helper()
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "praxis.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	v, err := security.NewVault(s, dir, "")
	if err != nil {
		t.Fatal(err)
	}
	svc := newPushService(t)
	now := time.Date(2026, 12, 14, 17, 0, 0, 0, time.UTC)
	f := &pushFixture{svc: svc, s: s, now: &now, records: map[string]int{}}
	f.p = &Pusher{Store: s, Vault: v, Web: svc.webPush(t), Clock: func() time.Time { return *f.now }}
	f.p.Delivered = func(q, u string, n int) { f.mu.Lock(); f.records[q+"/"+u] = n; f.mu.Unlock() }
	f.dev = newTestDevice(t)
	d, err := f.p.Register("ana", "Celular", "Chrome no Android", f.dev.sub(svc.srv.URL+"/push/ana-secret"), "")
	if err != nil {
		t.Fatal(err)
	}
	f.devID = d.ID
	return f
}

func (f *pushFixture) at(t *testing.T, minutes float64) {
	*f.now = time.Date(2026, 12, 14, 17, 0, 0, 0, time.UTC).Add(time.Duration(minutes * float64(time.Minute)))
}

// shown reads the notification the device got at index i.
func (f *pushFixture) shown(t *testing.T, i int) (notification, http.Header) {
	t.Helper()
	if i >= len(f.svc.got) {
		t.Fatalf("the device got %d notifications, not %d", len(f.svc.got), i+1)
	}
	text, err := decryptAsDevice(t, f.svc.got[i].body, f.dev.priv.Bytes(), f.dev.auth)
	if err != nil {
		t.Fatal(err)
	}
	var n notification
	if err := json.Unmarshal(text, &n); err != nil {
		t.Fatal(err)
	}
	return n, f.svc.got[i].header
}

func question(id, product, quick string) Message {
	return Message{UserID: "ana", QuestionID: id, Tag: id, Product: product, ProductID: "p-" + product, Body: "Card 4812: tempo da etapa esgotado.", URL: "/#/demands/" + id, QuickAction: quick}
}

// The first question goes at once; the ones in the next 10 min wait and go together, as one
// notification that opens "Sua vez" of the product; nothing is lost and the questions learn how many
// devices got them.
func TestPushGroupsUnderTheCeiling(t *testing.T) {
	f := newPushFixture(t)
	ctx := context.Background()
	if n, err := f.p.Push(ctx, question("q1", "Portal Web", core.ActApplyLimits)); n != 1 || err != nil {
		t.Fatalf("first: %d %v", n, err)
	}
	n0, h := f.shown(t, 0)
	if n0.Title != "Praxis · Portal Web" || n0.Tag != "q1" || n0.Silent || n0.Question != "q1" || n0.Act != core.ActApplyLimits || n0.Done != "Feito: limites aplicados" {
		t.Fatalf("first notification %+v", n0)
	}
	if len(n0.Actions) != 2 || n0.Actions[0].Title != "Aplicar recomendação" || n0.Actions[1].Title != "Abrir" {
		t.Fatalf("buttons %+v", n0.Actions)
	}
	if h.Get("TTL") != "3600" || h.Get("Urgency") != "high" || h.Get("Topic") != "q1" {
		t.Fatalf("headers %v", h)
	}
	f.at(t, 0.5)
	if n, _ := f.p.Push(ctx, question("q2", "Portal Web", "")); n != 0 {
		t.Fatal("a second question in less than 10 min must wait")
	}
	f.at(t, 1)
	f.p.Push(ctx, question("q3", "Portal Web", ""))
	f.at(t, 5)
	f.p.Flush(ctx)
	if len(f.svc.got) != 1 {
		t.Fatalf("sent before the ceiling: %d", len(f.svc.got))
	}
	f.at(t, 10)
	f.p.Flush(ctx)
	g, _ := f.shown(t, 1)
	if g.Body != "2 demandas do Portal Web aguardam decisão." || g.URL != "/#/demands?produto=p-Portal Web" || g.Tag != "praxis-group" || len(g.Actions) != 1 || g.Act != "" {
		t.Fatalf("group %+v", g)
	}
	if f.records["q2/ana"] != 1 || f.records["q3/ana"] != 1 {
		t.Fatalf("delivered %v", f.records)
	}
	// Questions of two products: one notification that says each one.
	f.at(t, 11)
	f.p.Push(ctx, question("q4", "Portal Web", ""))
	f.p.Push(ctx, question("q5", "ERP Desktop", ""))
	f.at(t, 20)
	f.p.Flush(ctx)
	g, _ = f.shown(t, 2)
	if g.Body != "2 demandas aguardam decisão: 1 de Portal Web e 1 de ERP Desktop." || g.URL != "/#/sua-vez" {
		t.Fatalf("group of two products %+v", g)
	}
	// After the ceiling, a lone question goes as itself.
	f.at(t, 31)
	if n, _ := f.p.Push(ctx, question("q6", "Portal Web", "")); n != 1 {
		t.Fatal("after the ceiling a question goes at once")
	}
}

// An update of a question on the device replaces it without sound; the answer too, with TTL 0; a
// question still waiting takes the update, and its answer takes it out of the queue: nothing goes.
func TestPushUpdatesAndAnswersAreSilent(t *testing.T) {
	f := newPushFixture(t)
	ctx := context.Background()
	f.p.Push(ctx, question("q1", "Portal Web", ""))
	up := question("q1", "Portal Web", core.ActApplyLimits)
	up.Silent, up.Body = true, "Card 4812: tempo da etapa esgotado. Recomendação: aplicar os limites."
	if n, _ := f.p.Push(ctx, up); n != 1 {
		t.Fatal("the update of a question on the device is sent")
	}
	u, h := f.shown(t, 1)
	if !u.Silent || u.Tag != "q1" || u.Act != core.ActApplyLimits || h.Get("Urgency") != "normal" {
		t.Fatalf("update %+v %v", u, h)
	}
	end := question("q1", "Portal Web", "")
	end.Closed, end.Body = true, "Card 4812: tempo da etapa esgotado. Respondida por Bruno às 14:07."
	f.p.Push(ctx, end)
	c, h := f.shown(t, 2)
	if !c.Silent || c.Tag != "q1" || len(c.Actions) != 0 || c.Act != "" || h.Get("TTL") != "0" {
		t.Fatalf("answer %+v %v", c, h)
	}
	// A second end of the same question replaces nothing.
	f.p.Push(ctx, end)
	if len(f.svc.got) != 3 {
		t.Fatal("an end with nothing on the device must not be sent")
	}
	// Waiting: the update changes what will go, the end takes it out.
	f.p.Push(ctx, question("q2", "Portal Web", ""))
	up2 := question("q2", "Portal Web", core.ActResume)
	up2.Silent = true
	if n, _ := f.p.Push(ctx, up2); n != 0 {
		t.Fatal("an update of a waiting question waits with it")
	}
	f.p.Push(ctx, question("q3", "Portal Web", ""))
	end3 := question("q3", "Portal Web", "")
	end3.Closed = true
	f.p.Push(ctx, end3)
	f.at(t, 10)
	f.p.Flush(ctx)
	if len(f.svc.got) != 4 {
		t.Fatalf("sent %d", len(f.svc.got))
	}
	w, _ := f.shown(t, 3)
	if w.Tag != "q2" || w.Act != core.ActResume || w.Silent {
		t.Fatalf("the waiting question went as %+v", w)
	}
}

// The button acts only for an action of the class safe; a judgment opens the demand. The minimal
// mode carries only the sentence of the plan and no button that acts.
func TestPushButtonOnlyForSafeAndMinimal(t *testing.T) {
	f := newPushFixture(t)
	ctx := context.Background()
	f.p.Push(ctx, question("q1", "Portal Web", core.ActMoreCycles))
	n, _ := f.shown(t, 0)
	if n.Act != "" || n.Question != "" || len(n.Actions) != 1 || n.Actions[0].Action != "open" {
		t.Fatalf("judgment with a button: %+v", n)
	}
	f.p.Minimal = true
	f.at(t, 10)
	f.p.Push(ctx, question("q2", "Portal Web", core.ActApplyLimits))
	n, _ = f.shown(t, 1)
	if n.Title != "Praxis" || n.Body != MinimalText || n.Act != "" || len(n.Actions) != 1 || strings.Contains(string(f.svc.got[1].body), "4812") {
		t.Fatalf("minimal %+v", n)
	}
}

// 404 and 410 remove the device; 429 waits, with the reason in words on the device, and the device is
// not called again before the time; another failure stays on the device and the push goes on.
func TestPushServiceAnswers(t *testing.T) {
	f := newPushFixture(t)
	ctx := context.Background()
	f.svc.status = func(int) (int, http.Header) { return 429, http.Header{"Retry-After": {"600"}} }
	if n, err := f.p.Push(ctx, question("q1", "Portal Web", "")); n != 0 || err == nil {
		t.Fatalf("429: %d %v", n, err)
	}
	var d Device
	f.s.Get(DeviceKind, f.devID, &d)
	if !strings.Contains(d.LastError, "esperar") || d.LastErrorAt == "" {
		t.Fatalf("last error %q", d.LastError)
	}
	calls := len(f.svc.got)
	if err := f.p.Test(ctx, "ana", f.devID); err == nil || len(f.svc.got) != calls {
		t.Fatalf("called again before the time: %v", err)
	}
	f.at(t, 11)
	f.svc.status = func(int) (int, http.Header) { return 503, nil }
	if err := f.p.Test(ctx, "ana", f.devID); err == nil || !strings.Contains(err.Error(), "indisponível") {
		t.Fatalf("503: %v", err)
	}
	f.svc.status = func(int) (int, http.Header) { return 201, nil }
	if err := f.p.Test(ctx, "ana", f.devID); err != nil {
		t.Fatal(err)
	}
	d = Device{}
	f.s.Get(DeviceKind, f.devID, &d)
	if d.LastError != "" || d.LastOKAt == "" {
		t.Fatalf("after a delivery %+v", d)
	}
	for _, code := range []int{404, 410} {
		dev, _ := f.p.Register("ana", "", "Firefox no Windows", newTestDevice(t).sub(f.svc.srv.URL+"/push/gone"), "")
		f.svc.status = func(int) (int, http.Header) { return code, nil }
		if err := f.p.Test(ctx, "ana", dev.ID); err == nil {
			t.Fatalf("%d: no error", code)
		}
		if f.s.Get(DeviceKind, dev.ID, &d) == nil {
			t.Fatalf("%d: the device stayed", code)
		}
		if _, err := f.p.Vault.Get(secretOf(dev.ID)); err == nil {
			t.Fatalf("%d: the subscription stayed in the vault", code)
		}
	}
}

// The registration takes only an endpoint of a push service in https and real keys; the same browser
// keeps its device; a browser of another person passes to who signed in on it; the endpoint and the
// keys never go to the document, only to the vault, encrypted.
func TestRegisterKeepsTheSubscriptionSecret(t *testing.T) {
	f := newPushFixture(t)
	good := f.dev.sub(f.svc.srv.URL + "/push/ana-secret")
	for _, bad := range []Subscription{
		{Endpoint: strings.Replace(good.Endpoint, "https://", "http://", 1), P256dh: good.P256dh, Auth: good.Auth},
		{Endpoint: "https://10.0.0.5/push/x", P256dh: good.P256dh, Auth: good.Auth},
		{Endpoint: good.Endpoint, P256dh: "abc", Auth: good.Auth},
	} {
		if _, err := f.p.Register("ana", "", "", bad, ""); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	again, err := f.p.Register("ana", "", "Chrome no Android", good, "")
	if err != nil || again.ID != f.devID || again.Name != "Celular" {
		t.Fatalf("the same browser made another device: %+v %v", again, err)
	}
	renewed := f.dev.sub(f.svc.srv.URL + "/push/ana-renewed")
	r, err := f.p.Register("ana", "", "", renewed, good.Endpoint)
	if err != nil || r.ID != f.devID {
		t.Fatalf("a renewed subscription made another device: %+v %v", r, err)
	}
	moved, err := f.p.Register("bruno", "Notebook", "Edge no Windows", renewed, "")
	if err != nil || moved.ID == f.devID {
		t.Fatalf("moved %+v %v", moved, err)
	}
	if list, _ := Devices(f.s, "ana"); len(list) != 0 {
		t.Fatalf("Ana kept the browser Bruno signed in on: %+v", list)
	}
	var body string
	f.s.DB.QueryRow("SELECT group_concat(body) FROM documents WHERE kind=?", DeviceKind).Scan(&body)
	var secrets string
	f.s.DB.QueryRow("SELECT group_concat(cipher) FROM secrets").Scan(&secrets)
	for _, plain := range []string{"ana-renewed", "ana-secret", renewed.P256dh, renewed.Auth} {
		if strings.Contains(body, plain) || strings.Contains(secrets, plain) {
			t.Fatalf("%q in the clear in the store", plain)
		}
	}
	if n, err := RemoveDevices(f.s, f.p.Vault, "bruno"); n != 1 || err != nil {
		t.Fatalf("remove: %d %v", n, err)
	}
	if list, _ := Devices(f.s, "bruno"); len(list) != 0 {
		t.Fatal("devices left")
	}
	if _, err := f.p.Vault.Get(secretOf(moved.ID)); err == nil {
		t.Fatal("subscription left in the vault")
	}
}

// The summary of the morning goes at once, whatever the ceiling, and carries the questions waiting.
func TestPushMorningCarriesTheQueue(t *testing.T) {
	f := newPushFixture(t)
	ctx := context.Background()
	f.p.Push(ctx, question("q1", "Portal Web", ""))
	f.p.Push(ctx, question("q2", "Portal Web", ""))
	f.at(t, 1)
	n, err := f.p.Push(ctx, Message{UserID: "ana", Morning: true, Tag: "praxis-morning", Body: "2 demandas aguardam você desde ontem: 2 com recomendação pronta.", URL: "/#/sua-vez"})
	if n != 1 || err != nil {
		t.Fatalf("morning %d %v", n, err)
	}
	m, _ := f.shown(t, 1)
	if m.Title != "Praxis" || m.URL != "/#/sua-vez" || m.Act != "" {
		t.Fatalf("morning %+v", m)
	}
	if f.records["q2/ana"] != 1 {
		t.Fatal("the question in the queue went in the summary")
	}
	f.at(t, 20)
	f.p.Flush(ctx)
	if len(f.svc.got) != 2 {
		t.Fatal("the queue went twice")
	}
}

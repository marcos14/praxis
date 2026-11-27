package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/marcos14/praxis/internal/attachment"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func zipOf(t *testing.T, files ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for i := 0; i+1 < len(files); i += 2 {
		f, err := w.Create(files[i])
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(f, files[i+1])
	}
	w.Close()
	return buf.Bytes()
}

// form builds a multipart body; empty demand omits that field, nil file omits the zip.
func form(t *testing.T, demand string, file []byte, filename string) (string, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if demand != "" {
		w.WriteField("demand", demand)
	}
	if file != nil {
		f, _ := w.CreateFormFile("attachment", filename)
		f.Write(file)
	}
	w.Close()
	return buf.String(), w.FormDataContentType()
}

func send(t *testing.T, ts *httptest.Server, method, path, role, demand string, file []byte, filename string, headers map[string]string) (int, string) {
	t.Helper()
	body, ctype := form(t, demand, file, filename)
	h := map[string]string{"Content-Type": ctype}
	for k, v := range headers {
		h[k] = v
	}
	return req(t, ts, method, path, role, body, h)
}

func demandOf(t *testing.T, body string) core.Demand {
	t.Helper()
	var d core.Demand
	if err := json.Unmarshal([]byte(body), &d); err != nil {
		t.Fatal(err, body)
	}
	return d
}

// zips lists the zips kept for a demand (and leftovers of uploads).
func zips(t *testing.T, root, demand string) []string {
	t.Helper()
	out := []string{}
	for _, dir := range []string{filepath.Join(root, "attachments", demand), filepath.Join(root, "attachments", ".upload")} {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

func download(t *testing.T, ts *httptest.Server, id, role string) (*http.Response, []byte) {
	t.Helper()
	r, _ := http.NewRequest("GET", ts.URL+"/api/v1/demands/"+id+"/attachment", nil)
	r.Header.Set("Authorization", "Bearer "+role+"-test-token")
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

func TestAttachmentLifecycleFollowsBacklogAndRoles(t *testing.T) {
	ts, s := apiFixture(t)
	data := dataRoot(t, s)
	p := createProduct(t, ts)
	first := zipOf(t, "logs/app.log", "erro 500\n", "prints/tela.png", "png")
	demand := core.JSON(map[string]any{"product_id": p.ID, "kind": "bug", "ref": core.ID(), "title": "Erro ao salvar", "description": "Veja o log anexo", "paused": true})
	if code, _ := send(t, ts, "POST", "/demands", "viewer", demand, first, "material.zip", nil); code != 403 {
		t.Fatal("viewer created", code)
	}
	code, body := send(t, ts, "POST", "/demands", "requester", demand, first, `C:\Users\ana\material.zip`, nil)
	if code != 201 {
		t.Fatal(code, body)
	}
	d := demandOf(t, body)
	a := d.Attachment
	if a == nil || a.Name != "material.zip" || a.Files != 2 || a.Size != int64(len(first)) || a.By != "requester" || len(a.Entries) != 2 || a.Entries[0].Name != "logs/app.log" || a.Entries[0].Size != 9 {
		t.Fatalf("%+v", a)
	}
	stored := core.AttachmentPath(data, d)
	if b, _ := os.ReadFile(stored); !bytes.Equal(b, first) {
		t.Fatal("zip not kept in the data directory")
	}
	if got := zips(t, data, d.ID); len(got) != 1 {
		t.Fatal(got)
	}
	resp, b := download(t, ts, d.ID, "viewer")
	if resp.StatusCode != 200 || !bytes.Equal(b, first) || resp.Header.Get("Content-Type") != "application/zip" || !strings.Contains(resp.Header.Get("Content-Disposition"), "material.zip") {
		t.Fatal("download", resp.StatusCode, resp.Header)
	}
	if c := card(getBoard(t, ts, "viewer"), d.ID); c.Attachment == nil || c.Attachment.Files != 2 || c.Attachment.Name != "material.zip" {
		t.Fatalf("%+v", c.Attachment)
	}
	second := zipOf(t, "exemplo.csv", "a;b\n")
	if code, _ := send(t, ts, "PUT", "/demands/"+d.ID+"/attachment", "viewer", "", second, "novo.zip", nil); code != 403 {
		t.Fatal("viewer replaced", code)
	}
	if code, _ := req(t, ts, "DELETE", "/demands/"+d.ID+"/attachment", "viewer", "", nil); code != 403 {
		t.Fatal("viewer removed", code)
	}
	code, body = send(t, ts, "PUT", "/demands/"+d.ID+"/attachment", "requester", "", second, "novo.zip", nil)
	if code != 200 {
		t.Fatal(code, body)
	}
	d = demandOf(t, body)
	if d.Attachment.Name != "novo.zip" || d.Attachment.Files != 1 {
		t.Fatalf("%+v", d.Attachment)
	}
	if _, err := os.Stat(stored); !os.IsNotExist(err) {
		t.Fatal("replaced zip kept")
	}
	if got := zips(t, data, d.ID); len(got) != 1 || got[0] != core.AttachmentPath(data, d) {
		t.Fatal(got)
	}
	if _, b = download(t, ts, d.ID, "admin"); !bytes.Equal(b, second) {
		t.Fatal("download after replacement")
	}
	if code, body = req(t, ts, "DELETE", "/demands/"+d.ID+"/attachment", "admin", "", nil); code != 200 || demandOf(t, body).Attachment != nil {
		t.Fatal(code, body)
	}
	if got := zips(t, data, d.ID); len(got) != 0 {
		t.Fatal("zip kept after removal", got)
	}
	if code, _ = req(t, ts, "DELETE", "/demands/"+d.ID+"/attachment", "admin", "", nil); code != 404 {
		t.Fatal("removed twice", code)
	}
	if resp, _ = download(t, ts, d.ID, "viewer"); resp.StatusCode != 404 {
		t.Fatal("download without attachment", resp.StatusCode)
	}
	if code, body = send(t, ts, "PUT", "/demands/"+d.ID+"/attachment", "requester", "", first, "de-novo.zip", nil); code != 200 {
		t.Fatal(code, body)
	}
	_, body = req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	for _, want := range []string{
		"Demanda recebida de requester, correção (bug), em espera, com anexo material.zip (2 arquivo(s)).",
		"Pedido editado por requester: anexo trocado (de material.zip para novo.zip).",
		"Pedido editado por admin: anexo removido (novo.zip).",
		"Pedido editado por requester: anexo incluído (de-novo.zip).",
	} {
		if !strings.Contains(body, want) {
			t.Fatal("missing event", want, body)
		}
	}
	// An agent took the demand: the attachment is preserved like the request.
	var current core.Demand
	s.Get("demand", d.ID, &current)
	current.StartedAt, current.Status = core.Now(), "running"
	s.Put("demand", d.ID, current)
	if code, _ = send(t, ts, "PUT", "/demands/"+d.ID+"/attachment", "admin", "", second, "tarde.zip", nil); code != 409 {
		t.Fatal("replaced after an agent took the demand", code)
	}
	if resp, b = download(t, ts, d.ID, "viewer"); resp.StatusCode != 200 || !bytes.Equal(b, first) {
		t.Fatal("preserved attachment not downloadable")
	}
	if got := zips(t, data, d.ID); len(got) != 1 {
		t.Fatal(got)
	}
	// Sent by mistake: it can still be removed (never swapped), and the removal is recorded.
	if code, _ = req(t, ts, "DELETE", "/demands/"+d.ID+"/attachment", "viewer", "", nil); code != 403 {
		t.Fatal("viewer removed after the start", code)
	}
	code, body = req(t, ts, "DELETE", "/demands/"+d.ID+"/attachment", "requester", "", nil)
	removed := demandOf(t, body)
	if code != 200 || removed.Attachment != nil || removed.AttachmentRemoved == nil || removed.AttachmentRemoved.Name != "de-novo.zip" || removed.AttachmentRemoved.By != "requester" || removed.StartedAt == "" || removed.Status != "running" {
		t.Fatal(code, body)
	}
	if got := zips(t, data, d.ID); len(got) != 0 {
		t.Fatal("zip kept after the removal", got)
	}
	if resp, _ = download(t, ts, d.ID, "viewer"); resp.StatusCode != 404 {
		t.Fatal("removed attachment still downloadable", resp.StatusCode)
	}
	if c := card(getBoard(t, ts, "viewer"), d.ID); c.Attachment != nil {
		t.Fatalf("%+v", c.Attachment)
	}
	if _, body = req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil); !strings.Contains(body, "Anexo removido por requester depois do início da demanda (de-novo.zip): as próximas etapas não o recebem.") {
		t.Fatal("missing event", body)
	}
	if code, _ = req(t, ts, "DELETE", "/demands/"+d.ID+"/attachment", "admin", "", nil); code != 404 {
		t.Fatal("removed twice", code)
	}
	if code, _ = send(t, ts, "PUT", "/demands/"+d.ID+"/attachment", "admin", "", second, "tarde.zip", nil); code != 409 {
		t.Fatal("included after an agent took the demand", code)
	}
	if code, _ = req(t, ts, "GET", "/demands/nao-existe/attachment", "viewer", "", nil); code != 404 {
		t.Fatal(code)
	}
}

// dataRoot finds the data directory of the fixture (the folder of its database).
func dataRoot(t *testing.T, s *store.Store) string {
	t.Helper()
	var file string
	if err := s.DB.QueryRow("SELECT file FROM pragma_database_list WHERE name='main'").Scan(&file); err != nil {
		t.Fatal(err)
	}
	return filepath.Dir(file)
}

func TestAttachmentUploadIsValidated(t *testing.T) {
	t.Setenv("PRAXIS_ATTACHMENT_MAX_MB", "1")
	ts, s := apiFixture(t)
	data := dataRoot(t, s)
	p := createProduct(t, ts)
	demand := core.JSON(map[string]any{"product_id": p.ID, "kind": "bug", "ref": core.ID(), "title": "T", "description": "D"})
	var slip bytes.Buffer
	w := zip.NewWriter(&slip)
	f, _ := w.Create("../../fora.txt")
	f.Write([]byte("x"))
	w.Close()
	big := make([]byte, 1<<20+10)
	for _, c := range []struct {
		name     string
		demand   string
		file     []byte
		filename string
		code     int
		want     string
	}{
		{"not a zip", demand, []byte("texto"), "material.zip", 400, "não é um zip legível"},
		{"wrong extension", demand, zipOf(t, "a", "b"), "material.rar", 400, "arquivo .zip"},
		{"zip slip", demand, slip.Bytes(), "material.zip", 400, "anexo recusado"},
		{"empty zip", demand, zipOf(t), "material.zip", 400, "nenhum arquivo"},
		{"too large", demand, big, "material.zip", 413, "excede o limite"},
		{"no file", demand, nil, "", 400, "campo attachment"},
		{"no demand", "", zipOf(t, "a", "b"), "material.zip", 400, "campo demand"},
		{"invalid demand", `{"campo":"x"}`, zipOf(t, "a", "b"), "material.zip", 400, "JSON inválido"},
		{"empty title", core.JSON(map[string]any{"product_id": p.ID, "kind": "bug", "ref": core.ID(), "title": "", "description": "D"}), zipOf(t, "a", "b"), "material.zip", 400, "informe título"},
	} {
		code, body := send(t, ts, "POST", "/demands", "requester", c.demand, c.file, c.filename, nil)
		if code != c.code || !strings.Contains(body, c.want) {
			t.Errorf("%s: %d %s", c.name, code, body)
		}
	}
	if code, body := req(t, ts, "POST", "/demands", "requester", "x", map[string]string{"Content-Type": "multipart/form-data"}); code != 400 || !strings.Contains(body, "multipart") {
		t.Fatal(code, body)
	}
	body, ctype := form(t, demand, zipOf(t, "a", "b"), "material.zip")
	body = strings.Replace(body, `name="demand"`, `name="extra"`, 1)
	if code, resp := req(t, ts, "POST", "/demands", "requester", body, map[string]string{"Content-Type": ctype}); code != 400 || !strings.Contains(resp, "campo inesperado") {
		t.Fatal(code, resp)
	}
	ds, _ := store.List[core.Demand](s, "demand")
	if len(ds) != 0 {
		t.Fatal("refused uploads created demands", len(ds))
	}
	entries, _ := os.ReadDir(filepath.Join(data, "attachments", ".upload"))
	all, _ := os.ReadDir(filepath.Join(data, "attachments"))
	if len(entries) != 0 || len(all) > 1 {
		t.Fatal("refused uploads left files", entries, all)
	}
}

func TestAttachmentIdempotency(t *testing.T) {
	ts, s := apiFixture(t)
	data := dataRoot(t, s)
	p := createProduct(t, ts)
	demand := core.JSON(map[string]any{"product_id": p.ID, "kind": "bug", "ref": core.ID(), "title": "T", "description": "D"})
	key := map[string]string{"Idempotency-Key": "com-anexo"}
	file := zipOf(t, "a.txt", "a")
	code, body := send(t, ts, "POST", "/demands", "requester", demand, file, "a.zip", key)
	if code != 201 {
		t.Fatal(code, body)
	}
	first := demandOf(t, body)
	code, body = send(t, ts, "POST", "/demands", "requester", demand, file, "a.zip", key)
	if code != 200 || demandOf(t, body).ID != first.ID {
		t.Fatal("repetition created another demand", code, body)
	}
	if code, _ = send(t, ts, "POST", "/demands", "requester", demand, zipOf(t, "b.txt", "b"), "a.zip", key); code != 409 {
		t.Fatal("same key with another zip accepted", code)
	}
	if code, _ = req(t, ts, "POST", "/demands", "requester", demand, key); code != 409 {
		t.Fatal("same key without the zip accepted", code)
	}
	dirs, _ := os.ReadDir(filepath.Join(data, "attachments"))
	names := []string{}
	for _, d := range dirs {
		if d.Name() != ".upload" {
			names = append(names, d.Name())
		}
	}
	if len(names) != 1 || names[0] != first.ID {
		t.Fatal("repetitions left zips", names)
	}
}

// schedulerFixture runs the real engine over a local Git repository with a runner
// that records what each stage received.
type seenRunner struct {
	mu   sync.Mutex
	seen map[string][]string // demand -> attachment IDs handed to the agent ("" without)
	errs []string
	done chan string
	// ran keeps the demands whose stage ended before waitRun asked for them (read only by the
	// test goroutine): the stages run in parallel and end in any order.
	ran map[string]bool
}

func (f *seenRunner) Recover(context.Context) error { return nil }
func (f *seenRunner) Check(context.Context, core.Demand, string, core.Check, io.Writer) (core.CheckResult, error) {
	return core.CheckResult{}, errors.New("not used")
}
func (f *seenRunner) Execute(_ context.Context, r runner.Request) (runner.Result, error) {
	id, problem := "", ""
	if a := r.Demand.Attachment; a != nil {
		id = a.ID
		// What the stage input would get: the zip validated at upload, intact.
		if err := attachment.Extract(r.Attachment, filepath.Join(filepath.Dir(r.Workspace), "anexos-check"), *a); err != nil {
			problem = r.Demand.ID + ": " + err.Error()
		}
	}
	f.mu.Lock()
	f.seen[r.Demand.ID] = append(f.seen[r.Demand.ID], id)
	if problem != "" {
		f.errs = append(f.errs, problem)
	}
	f.mu.Unlock()
	f.done <- r.Demand.ID
	return runner.Result{}, errors.New("stop after the first stage")
}

func schedulerFixture(t *testing.T) (*httptest.Server, *store.Store, *engine.Engine, *seenRunner, core.Product) {
	t.Helper()
	dir := t.TempDir()
	source, remote := filepath.Join(dir, "source"), filepath.Join(dir, "remote.git")
	os.MkdirAll(source, 0700)
	git := func(at string, args ...string) {
		t.Helper()
		if _, err := gitops.Run(context.Background(), at, "", "", nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	git(source, "init", "--initial-branch=main")
	os.WriteFile(filepath.Join(source, "README.md"), []byte("produto\n"), 0644)
	git(source, "add", ".")
	git(source, "commit", "-m", "initial")
	git("", "clone", "--bare", source, remote)
	data := filepath.Join(dir, "data")
	s, err := store.Open(filepath.Join(data, "db"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := security.NewVault(s, data, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"admin", "requester", "viewer"} {
		s.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", role, role, security.Hash(role+"-test-token"), role, core.Now())
	}
	p := core.Product{ID: core.ID(), Name: "Produto", RepoURL: remote, BaseBranch: "main", TargetBranch: "main", Provider: "github", Repository: "org/repo", RunnerImage: "x", MaxConcurrent: 4, MaxIterations: 3, StageTimeoutMinutes: 5, Checks: []core.Check{{Name: "unit", Kind: "unit", Command: "true", TimeoutSeconds: 60}}, TestPatterns: []string{"**/*_test.go"}, Enabled: true, StageHarness: map[core.Stage]string{}}
	s.Put("product", p.ID, p)
	secret, _ := v.Put("", "credential-not-real")
	for _, id := range []string{"A1", "A2", "A3", "A4"} {
		s.Put("agent", id, core.Agent{ID: id, Name: "Conta " + id, Harness: "claude", AuthMode: "claude_oauth", CredentialID: secret, Enabled: true, Roles: core.AgentStages})
	}
	f := &seenRunner{seen: map[string][]string{}, done: make(chan string, 64)}
	e := engine.New(s, v, &gitops.Git{Root: data}, f, nil, data)
	a := &Server{Store: s, Vault: v, Engine: e, Web: http.NotFoundHandler()}
	ts := httptest.NewServer(a.Handler())
	t.Cleanup(func() { ts.Close(); s.Close() })
	return ts, s, e, f, p
}

func waitRun(t *testing.T, f *seenRunner, id string) {
	t.Helper()
	timeout := time.After(60 * time.Second)
	if f.ran == nil {
		f.ran = map[string]bool{}
	}
	for !f.ran[id] {
		select {
		case got := <-f.done:
			f.ran[got] = true
		case <-timeout:
			t.Fatal("stage did not run for", id)
		}
	}
}

// waitIdle waits until the stage goroutine saved the demand back.
func waitIdle(t *testing.T, s *store.Store, id string) core.Demand {
	t.Helper()
	for range 600 {
		var d core.Demand
		s.Get("demand", id, &d)
		if d.Status != "running" {
			return d
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("demand still running", id)
	return core.Demand{}
}

func TestCreationWithAttachmentIsAtomicWithTheScheduler(t *testing.T) {
	ts, s, e, f, p := schedulerFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	ticking := make(chan struct{})
	go func() {
		defer close(ticking)
		for ctx.Err() == nil {
			e.Tick(ctx)
			time.Sleep(time.Millisecond)
		}
	}()
	ids := []string{}
	for i := range 4 {
		file := zipOf(t, "log.txt", strings.Repeat("linha\n", i+1))
		code, body := send(t, ts, "POST", "/demands", "requester", core.JSON(map[string]any{"product_id": p.ID, "kind": "bug", "ref": core.ID(), "title": "Nasce liberada", "description": "D"}), file, "log.zip", nil)
		if code != 201 {
			t.Fatal(code, body)
		}
		ids = append(ids, demandOf(t, body).ID)
	}
	for _, id := range ids {
		waitRun(t, f, id)
	}
	cancel()
	<-ticking
	// A stage cut by the stop leaves its demand as running (the next start queues it again):
	// what ends is the execution, so the wait is on the engine, not on the status.
	for range 800 {
		if live, _ := e.Live(); len(live) == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if live, _ := e.Live(); len(live) != 0 {
		t.Fatal("stages still running", live)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.errs) > 0 {
		t.Fatal(f.errs)
	}
	for _, id := range ids {
		var d core.Demand
		s.Get("demand", id, &d)
		if seen := f.seen[id]; len(seen) != 1 || seen[0] == "" || seen[0] != d.Attachment.ID {
			t.Fatal("agent started without the attachment", id, seen)
		}
	}
}

func TestAttachmentReplacementIsAtomicWithTheScheduler(t *testing.T) {
	for i := range 6 {
		ts, s, e, f, p := schedulerFixture(t)
		data := e.Root
		code, body := send(t, ts, "POST", "/demands", "requester", core.JSON(map[string]any{"product_id": p.ID, "kind": "bug", "ref": core.ID(), "title": "Corrida", "description": "D", "paused": true}), zipOf(t, "antes.txt", "a"), "antes.zip", nil)
		if code != 201 {
			t.Fatal(code, body)
		}
		before := demandOf(t, body)
		if code, body = req(t, ts, "POST", "/demands/"+before.ID+"/retry", "requester", "", nil); code != 200 {
			t.Fatal(code, body)
		}
		next, ctype := form(t, "", zipOf(t, "depois.txt", "b"), "depois.zip")
		var wg sync.WaitGroup
		var replaceCode int
		var replaceBody string
		wg.Add(2)
		// The upload takes a few milliseconds before reaching the engine lock: delaying the
		// scheduler more in later rounds makes some replacements land before the reservation.
		go func() {
			defer wg.Done()
			time.Sleep(time.Duration(i*i*2) * time.Millisecond)
			e.Tick(context.Background())
		}()
		go func() {
			defer wg.Done()
			replaceCode, replaceBody = req(t, ts, "PUT", "/demands/"+before.ID+"/attachment", "requester", next, map[string]string{"Content-Type": ctype})
		}()
		wg.Wait()
		waitRun(t, f, before.ID)
		saved := waitIdle(t, s, before.ID)
		f.mu.Lock()
		seen, errs := f.seen[before.ID], f.errs
		f.mu.Unlock()
		if len(errs) > 0 || len(seen) != 1 {
			t.Fatal(i, errs, seen)
		}
		switch replaceCode {
		case 200:
			if seen[0] != demandOf(t, replaceBody).Attachment.ID {
				t.Fatal(i, "replacement accepted after the agent received the attachment")
			}
		case 409:
			if seen[0] != before.Attachment.ID {
				t.Fatal(i, "replacement refused but the agent saw it")
			}
		default:
			t.Fatal(i, replaceCode, replaceBody)
		}
		if saved.Attachment == nil || saved.Attachment.ID != seen[0] {
			t.Fatal(i, "stored attachment differs from the one executed")
		}
		if got := zips(t, data, before.ID); len(got) != 1 || got[0] != core.AttachmentPath(data, saved) {
			t.Fatal(i, "zips on disk", got)
		}
		t.Logf("round %d: replace=%d, agent received %s", i, replaceCode, seen[0])
	}
}

// trickle sends body in slices, pausing between them: a slow link.
func trickle(t *testing.T, url, ctype, body string, pause time.Duration) (int, error) {
	t.Helper()
	pr, pw := io.Pipe()
	go func() {
		for i := 0; i < len(body); i += len(body)/8 + 1 {
			pw.Write([]byte(body[i:min(len(body), i+len(body)/8+1)]))
			time.Sleep(pause)
		}
		pw.Close()
	}()
	r, _ := http.NewRequest("POST", url, pr)
	r.Header.Set("Authorization", "Bearer requester-test-token")
	r.Header.Set("Content-Type", ctype)
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, nil
}

func TestSlowUploadOutlivesTheServerReadTimeout(t *testing.T) {
	ts0, s := apiFixture(t)
	p := createProduct(t, ts0)
	a := &Server{Store: s, Engine: engine.New(s, nil, nil, nil, nil, dataRoot(t, s)), Web: http.NotFoundHandler()}
	ts := httptest.NewUnstartedServer(a.Handler())
	ts.Config.ReadTimeout, ts.Config.WriteTimeout = 400*time.Millisecond, 400*time.Millisecond
	ts.Start()
	defer ts.Close()
	demand := core.JSON(map[string]any{"product_id": p.ID, "kind": "bug", "ref": core.ID(), "title": "Lento", "description": "D"})
	body, ctype := form(t, demand, zipOf(t, "log.txt", strings.Repeat("linha de log\n", 2000)), "log.zip")
	if code, err := trickle(t, ts.URL+"/api/v1/demands", ctype, body, 150*time.Millisecond); err != nil || code != 201 {
		t.Fatal("slow upload cut by the server timeout", code, err)
	}
	// Other routes keep the server limit.
	if code, err := trickle(t, ts.URL+"/api/v1/demands", "application/json", demand, 150*time.Millisecond); err == nil && code == 201 {
		t.Fatal("slow JSON request outlived the read timeout")
	}
}

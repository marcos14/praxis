package api

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/store"
)

func prerequisiteAPIFixture(t *testing.T) (*httptest.Server, *store.Store, *engine.Engine, core.Demand) {
	t.Helper()
	var e *engine.Engine
	ts, s := apiFixtureWith(t, func(v *engine.Engine) { e = v })
	p := createProduct(t, ts)
	body := core.JSON(map[string]any{"product_id": p.ID, "kind": "bug", "ref": core.ID(), "title": "Conferir XML", "description": "Corrija a leitura do XML solicitado."})
	code, out := send(t, ts, "POST", "/demands", "requester", body, zipOf(t, "pedido.txt", "material original"), "pedido.zip", nil)
	if code != 201 {
		t.Fatal(code, out)
	}
	d := demandOf(t, out)
	d.StartedAt, d.Stage, d.Status = core.Now(), core.Analysis, core.PrerequisitesPending
	d.Prerequisites = &core.PrerequisiteBlock{ID: core.ID(), Revision: 1, State: "pending", Stage: core.Analysis, ResumeStage: core.Analysis, RunID: "run-prerequisites", CreatedAt: core.Now(), UpdatedAt: core.Now(), Items: []core.PrerequisiteItem{{ID: "xml", Kind: "file", Reference: "entrada.xml", Reason: "Reproduzir a falha do pedido", Detail: "Arquivo não encontrado no pedido nem no repositório"}}}
	if err := s.Put("demand", d.ID, d); err != nil {
		t.Fatal(err)
	}
	return ts, s, e, d
}

func prerequisiteUploadBody(t *testing.T, revision int64, ids []string, file []byte, name string, extra ...[2]string) (string, string) {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	w.WriteField("revision", strconv.FormatInt(revision, 10))
	w.WriteField("item_ids", core.JSON(ids))
	for _, field := range extra {
		w.WriteField(field[0], field[1])
	}
	f, err := w.CreateFormFile("attachment", name)
	if err != nil {
		t.Fatal(err)
	}
	f.Write(file)
	w.Close()
	return b.String(), w.FormDataContentType()
}

func uploadPrerequisite(t *testing.T, ts *httptest.Server, d core.Demand, role string, file []byte) (int, string) {
	t.Helper()
	body, ctype := prerequisiteUploadBody(t, d.Prerequisites.Revision, []string{"xml"}, file, "complemento.zip")
	return req(t, ts, "POST", "/demands/"+d.ID+"/prerequisites/supplements", role, body, map[string]string{"Content-Type": ctype})
}

func TestPrerequisiteSupplementUploadDownloadAndRecheck(t *testing.T) {
	ts, s, e, before := prerequisiteAPIFixture(t)
	path := "/demands/" + before.ID + "/prerequisites"
	if code, _ := req(t, ts, "GET", path, "", "", nil); code != 401 {
		t.Fatal("anonymous context", code)
	}
	if code, out := req(t, ts, "GET", path, "viewer", "", nil); code != 200 || !strings.Contains(out, `"ready":false`) {
		t.Fatal("missing file became ready", code, out)
	}
	c := card(getBoard(t, ts, "viewer"), before.ID)
	if c.Family != "you" || c.Attention == nil || c.Attention.Kind != core.PrerequisitesPending || !core.Contains(c.Actions, core.ActRecheckPrerequisites) || core.Contains(c.Actions, "retry") {
		t.Fatalf("pending card: %+v", c)
	}
	file := zipOf(t, "entrada.xml", "<entrada>teste</entrada>")
	if code, _ := uploadPrerequisite(t, ts, before, "viewer", file); code != 403 {
		t.Fatal("viewer uploaded", code)
	}
	if code, _ := req(t, ts, "POST", path+"/recheck", "viewer", `{"revision":1}`, nil); code != 403 {
		t.Fatal("viewer rechecked", code)
	}
	if code, out := req(t, ts, "POST", path+"/recheck", "requester", `{"revision":1}`, nil); code != 409 {
		t.Fatal("recheck without material", code, out)
	}
	code, out := uploadPrerequisite(t, ts, before, "requester", file)
	if code != 200 {
		t.Fatal(code, out)
	}
	d := demandOf(t, out)
	if len(d.Supplements) != 1 || d.Prerequisites.Revision <= before.Prerequisites.Revision || d.Prerequisites.State != "pending" || d.Status != core.PrerequisitesPending || core.JSON(d.Attachment) != core.JSON(before.Attachment) || d.Description != before.Description || d.Title != before.Title {
		t.Fatalf("upload changed original request or approved: %+v", d)
	}
	a := d.Supplements[0].Attachment
	if a.By != "requester" || a.At == "" || a.ID == "" || len(a.Entries) != 1 || a.Entries[0].Name != "entrada.xml" || a.SHA256 == "" || !core.Contains(d.Supplements[0].ItemIDs, "xml") {
		t.Fatalf("supplement lost provenance: %+v", a)
	}
	downloadPath := path + "/supplements/" + a.ID
	if code, _ := req(t, ts, "GET", downloadPath, "", "", nil); code != 401 {
		t.Fatal("anonymous download", code)
	}
	resp, err := http.DefaultClient.Do(authorized(t, ts, "GET", downloadPath, "viewer"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.Equal(b, file) || resp.Header.Get("Content-Type") != "application/zip" || !strings.Contains(resp.Header.Get("Content-Disposition"), "complemento.zip") {
		t.Fatal("download", resp.StatusCode, resp.Header, string(b))
	}
	for _, suffix := range []string{"unknown", before.Attachment.ID} {
		if code, _ := req(t, ts, "GET", path+"/supplements/"+suffix, "viewer", "", nil); code != 404 {
			t.Fatal("wrong supplement downloadable", suffix, code)
		}
	}
	if code, out = req(t, ts, "GET", path, "viewer", "", nil); code != 200 || !strings.Contains(out, `"ready":true`) {
		t.Fatal("material not ready for a new conference", code, out)
	}
	if code, _ := req(t, ts, "POST", path+"/recheck", "requester", `{"revision":1}`, nil); code != 409 {
		t.Fatal("stale revision accepted", code)
	}
	code, out = req(t, ts, "POST", path+"/recheck", "requester", core.JSON(map[string]any{"revision": d.Prerequisites.Revision, "text": "XML enviado"}), nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	d = demandOf(t, out)
	if d.Status != "queued" || d.Prerequisites.State != "checking" || d.Prerequisites.RecheckedBy != "requester" || core.JSON(d.Attachment) != core.JSON(before.Attachment) {
		t.Fatalf("recheck did not schedule a conference: %+v", d)
	}
	if code, _ := uploadPrerequisite(t, ts, d, "requester", file); code != 409 {
		t.Fatal("upload during checking accepted", code)
	}
	if got, err := os.ReadFile(core.AttachmentPath(e.Root, before)); err != nil || !bytes.Contains(got, []byte("pedido.txt")) {
		t.Fatal("original attachment lost", err)
	}
	var stored core.Demand
	s.Get("demand", d.ID, &stored)
	if core.JSON(stored.Attachment) != core.JSON(before.Attachment) || len(stored.Supplements) != 1 {
		t.Fatal("original or supplements overwritten")
	}
}

func TestPrerequisiteSupplementRejectsBadInputWithoutLeftovers(t *testing.T) {
	ts, s, e, d := prerequisiteAPIFixture(t)
	path := "/demands/" + d.ID + "/prerequisites/supplements"
	valid := zipOf(t, "entrada.xml", "<entrada/>")
	for _, tc := range []struct {
		name     string
		revision int64
		ids      []string
		file     []byte
		filename string
		extra    [][2]string
		want     int
	}{
		{"invalid zip", 1, []string{"xml"}, []byte("plain text"), "arquivo.zip", nil, 400},
		{"zip slip", 1, []string{"xml"}, zipOf(t, "../escape", "bad"), "arquivo.zip", nil, 400},
		{"empty zip", 1, []string{"xml"}, zipOf(t), "arquivo.zip", nil, 400},
		{"wrong extension", 1, []string{"xml"}, valid, "arquivo.xml", nil, 400},
		{"stale revision", 2, []string{"xml"}, valid, "arquivo.zip", nil, 409},
		{"missing revision", 0, []string{"xml"}, valid, "arquivo.zip", nil, 400},
		{"unknown item", 1, []string{"unknown"}, valid, "arquivo.zip", nil, 400},
		{"no item", 1, nil, valid, "arquivo.zip", nil, 400},
		{"duplicate revision", 1, []string{"xml"}, valid, "arquivo.zip", [][2]string{{"revision", "1"}}, 400},
		{"duplicate item list", 1, []string{"xml"}, valid, "arquivo.zip", [][2]string{{"item_ids", `["xml"]`}}, 400},
		{"unexpected field", 1, []string{"xml"}, valid, "arquivo.zip", [][2]string{{"description", "overwrite"}}, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, ctype := prerequisiteUploadBody(t, tc.revision, tc.ids, tc.file, tc.filename, tc.extra...)
			code, out := req(t, ts, "POST", path, "requester", body, map[string]string{"Content-Type": ctype})
			if code != tc.want {
				t.Fatal(code, out)
			}
			var stored core.Demand
			s.Get("demand", d.ID, &stored)
			if len(stored.Supplements) != 0 || core.JSON(stored.Attachment) != core.JSON(d.Attachment) || stored.Prerequisites.Revision != 1 {
				t.Fatal("rejected upload changed demand")
			}
			left, _ := os.ReadDir(filepath.Join(e.Root, "attachments", ".upload"))
			if len(left) != 0 {
				t.Fatal("temporary uploads left", left)
			}
		})
	}
}

func TestPrerequisiteSupplementsRaceUsesOneRevision(t *testing.T) {
	ts, s, e, d := prerequisiteAPIFixture(t)
	file := zipOf(t, "entrada.xml", "<entrada/>")
	var wg sync.WaitGroup
	codes := make([]int, 2)
	start := make(chan struct{})
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			codes[i], _ = uploadPrerequisite(t, ts, d, "requester", file)
		}(i)
	}
	close(start)
	wg.Wait()
	if codes[0]+codes[1] != 609 || (codes[0] != 200 && codes[0] != 409) {
		t.Fatal("concurrent uploads", codes)
	}
	var stored core.Demand
	s.Get("demand", d.ID, &stored)
	if len(stored.Supplements) != 1 || stored.Prerequisites.Revision != 2 {
		t.Fatalf("concurrent write: %+v", stored.Supplements)
	}
	files, _ := os.ReadDir(filepath.Dir(core.PrerequisiteSupplementPath(e.Root, d.ID, stored.Supplements[0])))
	if len(files) != 1 {
		t.Fatal("concurrent upload left an unreferenced ZIP", files)
	}
	left, _ := os.ReadDir(filepath.Join(e.Root, "attachments", ".upload"))
	if len(left) != 0 {
		t.Fatal("concurrent upload left a temporary ZIP", left)
	}
}

func TestPrerequisiteContextUsesPublicCurrentCatalogAndDownloadRefusesLinks(t *testing.T) {
	ts, s, e, d := prerequisiteAPIFixture(t)
	var p core.Product
	s.Get("product", d.ProductID, &p)
	p.DatabaseProfiles = []core.DatabaseProfile{{ID: "current", Name: "ERP_TESTE", Env: []string{"DB_PASSWORD"}, EnvID: "private-vault-reference", Revision: "current-revision"}}
	s.Put("product", p.ID, p)
	path := "/demands/" + d.ID + "/prerequisites"
	code, out := req(t, ts, "GET", path, "viewer", "", nil)
	if code != 200 || !strings.Contains(out, "ERP_TESTE") || strings.Contains(out, "private-vault-reference") || strings.Contains(out, "env_id") {
		t.Fatal("context exposed storage or missed current catalog", code, out)
	}
	code, out = uploadPrerequisite(t, ts, d, "requester", zipOf(t, "entrada.xml", "<entrada/>"))
	if code != 200 {
		t.Fatal(code, out)
	}
	d = demandOf(t, out)
	supplement := d.Supplements[0]
	dest := core.PrerequisiteSupplementPath(e.Root, d.ID, supplement)
	target := filepath.Join(t.TempDir(), "outside.zip")
	os.WriteFile(target, []byte("private outside file"), 0600)
	os.Remove(dest)
	if err := os.Symlink(target, dest); err != nil {
		t.Skip("platform does not permit a symlink:", err)
	}
	code, out = req(t, ts, "GET", path+"/supplements/"+supplement.Attachment.ID, "viewer", "", nil)
	if code != 404 || strings.Contains(out, "private outside file") {
		t.Fatal("download followed symlink", code, out)
	}
}

func TestPrerequisiteUploadAndRecheckCannotUseTheSameRevision(t *testing.T) {
	ts, s, e, d := prerequisiteAPIFixture(t)
	file := zipOf(t, "entrada.xml", "<entrada/>")
	code, out := uploadPrerequisite(t, ts, d, "requester", file)
	if code != 200 {
		t.Fatal(code, out)
	}
	d = demandOf(t, out)
	var uploadCode, recheckCode int
	var wg sync.WaitGroup
	start := make(chan struct{})
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		uploadCode, _ = uploadPrerequisite(t, ts, d, "requester", zipOf(t, "entrada.xml", "<entrada>novo</entrada>"))
	}()
	go func() {
		defer wg.Done()
		<-start
		recheckCode, _ = req(t, ts, "POST", "/demands/"+d.ID+"/prerequisites/recheck", "requester", core.JSON(map[string]any{"revision": d.Prerequisites.Revision}), nil)
	}()
	close(start)
	wg.Wait()
	var stored core.Demand
	s.Get("demand", d.ID, &stored)
	switch {
	case uploadCode == 200 && recheckCode == 409:
		if len(stored.Supplements) != 2 || stored.Prerequisites.State != "pending" {
			t.Fatalf("upload won but check advanced: %+v", stored)
		}
	case recheckCode == 200 && uploadCode == 409:
		if len(stored.Supplements) != 1 || stored.Prerequisites.State != "checking" {
			t.Fatalf("recheck won but later material entered: %+v", stored)
		}
	default:
		t.Fatal("upload and check shared a revision", uploadCode, recheckCode)
	}
	files, _ := os.ReadDir(filepath.Dir(core.PrerequisiteSupplementPath(e.Root, d.ID, stored.Supplements[0])))
	if len(files) != len(stored.Supplements) {
		t.Fatal("race left an unreferenced ZIP", files)
	}
}

func TestPrerequisiteRecheckRejectsMalformedJSON(t *testing.T) {
	ts, _, _, d := prerequisiteAPIFixture(t)
	for _, body := range []string{`{"revision":0}`, `{"revision":1,"approve":true}`, `{"revision":"1"}`} {
		if code, out := req(t, ts, "POST", "/demands/"+d.ID+"/prerequisites/recheck", "requester", body, nil); code != 400 {
			t.Fatal(code, out)
		}
	}
	if code, _ := req(t, ts, "GET", "/demands/missing/prerequisites", "viewer", "", nil); code != 404 {
		t.Fatal(code)
	}
	// The public response remains well-formed JSON for integrations.
	_, body := req(t, ts, "GET", "/demands/"+d.ID+"/prerequisites", "viewer", "", nil)
	if !json.Valid([]byte(body)) {
		t.Fatal(body)
	}
}

func TestPrerequisiteSupplementEnforcesUploadLimit(t *testing.T) {
	ts, _, e, d := prerequisiteAPIFixture(t)
	t.Setenv("PRAXIS_ATTACHMENT_MAX_MB", "1")
	body, ctype := prerequisiteUploadBody(t, 1, []string{"xml"}, bytes.Repeat([]byte{'x'}, (1<<20)+1), "material.zip")
	if code, out := req(t, ts, "POST", "/demands/"+d.ID+"/prerequisites/supplements", "requester", body, map[string]string{"Content-Type": ctype}); code != 413 {
		t.Fatal("oversized supplement", code, out)
	}
	left, _ := os.ReadDir(filepath.Join(e.Root, "attachments", ".upload"))
	if len(left) != 0 {
		t.Fatal("oversized upload left a temporary ZIP", left)
	}
}

func TestPrerequisiteNewClarificationQueuesConferenceWithoutResolving(t *testing.T) {
	ts, s, _, before := prerequisiteAPIFixture(t)
	path := "/demands/" + before.ID + "/prerequisites/recheck"
	text := "O XML já está no repositório, em exemplos/entrada.xml. Confira esse arquivo."
	code, out := req(t, ts, "POST", path, "requester", core.JSON(map[string]any{"revision": before.Prerequisites.Revision, "text": text}), nil)
	if code != 200 {
		t.Fatal("new factual clarification refused", code, out)
	}
	d := demandOf(t, out)
	if d.Status != "queued" || d.Prerequisites.State != "checking" || len(d.Supplements) != 0 || len(d.Prerequisites.Items) != len(before.Prerequisites.Items) || core.JSON(d.Attachment) != core.JSON(before.Attachment) || d.Description != before.Description {
		t.Fatalf("clarification approved or changed original: %+v", d)
	}
	// If the stage still cannot find it, repeating the same explanation adds no fact.
	d.Status, d.Prerequisites.State = core.PrerequisitesPending, "pending"
	if err := s.Put("demand", d.ID, d); err != nil {
		t.Fatal(err)
	}
	if code, out := req(t, ts, "POST", path, "requester", core.JSON(map[string]any{"revision": d.Prerequisites.Revision, "text": text}), nil); code != 409 {
		t.Fatal("repeated clarification accepted without new material", code, out)
	}
}

func TestPrerequisiteDismissNeedsDecisionAndTextAndQueuesWhenEmpty(t *testing.T) {
	ts, s, _, d := prerequisiteAPIFixture(t)
	path := "/demands/" + d.ID + "/prerequisites/dismiss"
	body := core.JSON(map[string]any{"revision": 1, "item_ids": []string{"xml"}, "text": "O cliente não tem o arquivo; comprove com o exemplo do repositório."})
	if code, _ := req(t, ts, "POST", path, "viewer", body, nil); code != 403 {
		t.Fatal("viewer dismissed", code)
	}
	operator := addKey(t, s, "operador", addRole(t, s, "operador", core.PermDemandsOperate, core.PermDemandsCreate))
	if code, _ := call(t, ts, "POST", path, operator, nil, body); code != 403 {
		t.Fatal("operator dismissed", code)
	}
	for _, bad := range []string{`{"revision":1,"item_ids":["xml"],"text":" "}`, `{"revision":1,"item_ids":[],"text":"motivo"}`, `{"revision":0,"item_ids":["xml"],"text":"motivo"}`, `{"revision":1,"item_ids":["xml"],"text":"motivo","approve":true}`} {
		if code, out := req(t, ts, "POST", path, "requester", bad, nil); code != 400 {
			t.Fatal(bad, code, out)
		}
	}
	if code, _ := req(t, ts, "POST", path, "requester", `{"revision":1,"item_ids":["outro"],"text":"motivo"}`, nil); code != 400 {
		t.Fatal("unknown item", code)
	}
	if code, _ := req(t, ts, "POST", path, "requester", `{"revision":7,"item_ids":["xml"],"text":"motivo"}`, nil); code != 409 {
		t.Fatal("stale revision", code)
	}
	code, out := req(t, ts, "POST", path, "requester", body, nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	got := demandOf(t, out)
	if got.Status != "queued" || got.Stage != core.Analysis || got.Prerequisites.State != "resolved" || len(got.DismissedPrerequisites) != 1 || got.DismissedPrerequisites[0].By != "requester" {
		t.Fatalf("dismissal did not close the hold: %+v", got)
	}
	if code, out = req(t, ts, "GET", "/demands/"+d.ID+"/prerequisites", "viewer", "", nil); code != 200 || !strings.Contains(out, `"dismissed":[{`) || !strings.Contains(out, "exemplo do repositório") {
		t.Fatal("context hides the dismissal", code, out)
	}
	if code, _ := req(t, ts, "POST", path, "requester", body, nil); code != 409 {
		t.Fatal("dismissed twice", code)
	}
}

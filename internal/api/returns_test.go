package api

import (
	"bytes"
	"encoding/json"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Image bytes by type: only the first bytes decide.
var (
	pngBytes  = "\x89PNG\r\n\x1a\n" + strings.Repeat("p", 64)
	jpgBytes  = "\xff\xd8\xff\xe0" + strings.Repeat("j", 64)
	gifBytes  = "GIF89a" + strings.Repeat("g", 64)
	webpBytes = "RIFF\x10\x00\x00\x00WEBPVP8 " + strings.Repeat("w", 64)
)

// returnForm builds a multipart return: text and visual_proposal when not empty, then the images
// (file name -> content), in order.
func returnForm(t *testing.T, text, visual string, images ...[2]string) (string, map[string]string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if text != "" {
		w.WriteField("text", text)
	}
	if visual != "" {
		w.WriteField("visual_proposal", visual)
	}
	for _, img := range images {
		f, _ := w.CreateFormFile("images", img[0])
		io.WriteString(f, img[1])
	}
	w.Close()
	return buf.String(), map[string]string{"Content-Type": w.FormDataContentType()}
}

// leftovers lists the files under the images of the returns of a demand and the upload folder.
func leftovers(t *testing.T, root, demand string) []string {
	t.Helper()
	out := []string{}
	for _, dir := range []string{core.ReturnImagesDir(root, demand), filepath.Join(root, "attachments", ".upload")} {
		filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() {
				out = append(out, p)
			}
			return nil
		})
	}
	return out
}

// A return with prints: up to six true raster images, kept next to the attachments of the demand,
// listed in the return, readable in place by whoever reads the demand; the visual proposal can be
// asked for from the next round on. JSON without images keeps working.
func TestReturnWithImagesIsStoredListedAndReadable(t *testing.T) {
	ts, s := apiFixture(t)
	root := dataRoot(t, s)
	p := createProduct(t, ts)
	d := awaitingApproval(t, ts, s, p.ID)
	path := "/demands/" + d.ID + "/proposal/return"
	body, h := returnForm(t, "  Falta a coluna de comissão, veja o print.  ", "true", [2]string{"image.png", pngBytes}, [2]string{"C:\\prints\\tela <nova>.jpeg", jpgBytes}, [2]string{"anim.gif", gifBytes}, [2]string{"x.webp", webpBytes})
	if code, _ := req(t, ts, "POST", path, "viewer", body, h); code != 403 {
		t.Fatal("viewer returned the proposal", code)
	}
	code, out := req(t, ts, "POST", path, "requester", body, h)
	if code != 200 {
		t.Fatal(code, out)
	}
	var stored core.Demand
	s.Get("demand", d.ID, &stored)
	if len(stored.ProposalReturns) != 1 || stored.Status != "queued" || !stored.VisualProposal {
		t.Fatalf("%+v", stored)
	}
	ret := stored.ProposalReturns[0]
	names := []string{}
	for _, img := range ret.Images {
		names = append(names, img.Name)
	}
	if ret.Text != "Falta a coluna de comissão, veja o print." || ret.ID == "" || !ret.Visual || strings.Join(names, ",") != "01-image.png,02-tela _nova_.jpg,03-anim.gif,04-x.webp" || ret.Images[0].Size != int64(len(pngBytes)) {
		t.Fatalf("%+v", ret)
	}
	for _, img := range ret.Images {
		if _, err := os.Stat(filepath.Join(core.ReturnImagesDir(root, d.ID), ret.ID, img.Name)); err != nil {
			t.Fatal("image not kept with the attachments", err)
		}
	}
	if files := leftovers(t, root, d.ID); len(files) != 4 {
		t.Fatal("upload leftovers", files)
	}
	// Read in place by any role that reads the demand; only listed images, with the type of their extension.
	resp, err := http.DefaultClient.Do(authorized(t, ts, "GET", "/demands/"+d.ID+"/proposal/returns/"+ret.ID+"/01-image.png", "viewer"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "inline") || string(b) != pngBytes || resp.Header.Get("Cache-Control") != "private, max-age=3600" {
		t.Fatal(resp.StatusCode, resp.Header, len(b))
	}
	for _, bad := range []string{ret.ID + "/nao-existe.png", "outra/01-image.png", ret.ID + "/..%2F..%2Fdb"} {
		if code, _ := req(t, ts, "GET", "/demands/"+d.ID+"/proposal/returns/"+bad, "viewer", "", nil); code != 404 {
			t.Fatal("served", bad, code)
		}
	}
	if code, _ := req(t, ts, "GET", "/demands/"+d.ID+"/proposal/returns/"+ret.ID+"/01-image.png", "", "", nil); code != 401 {
		t.Fatal("anonymous read", code)
	}
	_, events := req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	if !strings.Contains(events, "Proposta devolvida por requester, com 4 imagem(ns), pedindo proposta visual a partir da próxima rodada: Falta a coluna") {
		t.Fatal(events)
	}

	// JSON keeps working, with the visual proposal option too.
	other := awaitingApproval(t, ts, s, p.ID)
	if code, out = req(t, ts, "POST", "/demands/"+other.ID+"/proposal/return", "requester", `{"text":"Detalhe o financeiro.","visual_proposal":true}`, nil); code != 200 {
		t.Fatal(code, out)
	}
	stored = core.Demand{}
	s.Get("demand", other.ID, &stored)
	if len(stored.ProposalReturns) != 1 || len(stored.ProposalReturns[0].Images) != 0 || stored.ProposalReturns[0].ID != "" || !stored.VisualProposal || !stored.ProposalReturns[0].Visual {
		t.Fatalf("%+v", stored)
	}
	// A demand that already asks for a visual proposal does not record the request again.
	third := awaitingApproval(t, ts, s, p.ID)
	third.VisualProposal = true
	s.Put("demand", third.ID, third)
	body, h = returnForm(t, "Mais uma coisa.", "on")
	if code, out = req(t, ts, "POST", "/demands/"+third.ID+"/proposal/return", "requester", body, h); code != 200 {
		t.Fatal(code, out)
	}
	stored = core.Demand{}
	s.Get("demand", third.ID, &stored)
	if stored.ProposalReturns[0].Visual || len(stored.ProposalReturns[0].Images) != 0 {
		t.Fatalf("%+v", stored.ProposalReturns[0])
	}
	var limits struct {
		ReturnImages struct {
			MaxFiles int    `json:"max_files"`
			MaxFile  int64  `json:"max_file"`
			MaxTotal int64  `json:"max_total"`
			Text     string `json:"text"`
		} `json:"return_images"`
	}
	_, out = req(t, ts, "GET", "/limits", "viewer", "", nil)
	if json.Unmarshal([]byte(out), &limits); limits.ReturnImages.MaxFiles != core.MaxReturnImages || limits.ReturnImages.MaxFile != core.MaxReturnImage || limits.ReturnImages.MaxTotal != core.MaxReturnImageSize || !strings.Contains(limits.ReturnImages.Text, "até 6 imagens") {
		t.Fatal(out)
	}
}

func authorized(t *testing.T, ts testServer, method, path, role string) *http.Request {
	t.Helper()
	r, err := http.NewRequest(method, ts.URL+"/api/v1"+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+role+"-test-token")
	return r
}

// The images of a return are validated before anything is kept: count, true type by the first
// bytes, size of each and of all, the text; a refused return leaves no file behind.
func TestReturnImagesAreValidated(t *testing.T) {
	ts, s := apiFixture(t)
	root := dataRoot(t, s)
	p := createProduct(t, ts)
	d := awaitingApproval(t, ts, s, p.ID)
	path := "/demands/" + d.ID + "/proposal/return"
	seven := [][2]string{}
	for range 7 {
		seven = append(seven, [2]string{"print.png", pngBytes})
	}
	big := pngBytes + strings.Repeat("x", core.MaxReturnImage)
	four := strings.Repeat("x", core.MaxReturnImage-len(pngBytes)-10)
	for name, c := range map[string]struct {
		text   string
		images [][2]string
		code   int
		want   string
	}{
		"seven images":    {"faltou", seven, 400, "no máximo 6 imagens"},
		"text as png":     {"faltou", [][2]string{{"tela.png", "isto não é imagem"}}, 400, "não é uma imagem PNG, JPG, WebP ou GIF"},
		"svg":             {"faltou", [][2]string{{"tela.svg", `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`}}, 400, "não é uma imagem"},
		"empty file":      {"faltou", [][2]string{{"vazio.png", ""}}, 400, "não é uma imagem"},
		"too large":       {"faltou", [][2]string{{"grande.png", big}}, 413, "excede"},
		"too large total": {"faltou", [][2]string{{"a.png", pngBytes + four}, {"b.png", pngBytes + four}, {"c.png", pngBytes + four}, {"d.png", pngBytes + four}, {"e.png", pngBytes + four}}, 413, "excedem o limite"},
		"no text":         {"", [][2]string{{"a.png", pngBytes}}, 400, "campo text"},
		"blank text":      {"   ", [][2]string{{"a.png", pngBytes}}, 400, "explique o que faltou"},
	} {
		body, h := returnForm(t, c.text, "", c.images...)
		code, out := req(t, ts, "POST", path, "requester", body, h)
		if code != c.code || !strings.Contains(out, c.want) {
			t.Fatal(name, code, out)
		}
		if files := leftovers(t, root, d.ID); len(files) != 0 {
			t.Fatal(name, "left files", files)
		}
	}
	var stored core.Demand
	s.Get("demand", d.ID, &stored)
	if stored.Status != core.AwaitingApproval || len(stored.ProposalReturns) != 0 {
		t.Fatalf("%+v", stored)
	}
	// Unknown fields are refused; a proposal that is not waiting refuses the return and keeps nothing.
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	w.WriteField("text", "faltou")
	w.WriteField("demand", "{}")
	w.Close()
	if code, out := req(t, ts, "POST", path, "requester", buf.String(), map[string]string{"Content-Type": w.FormDataContentType()}); code != 400 || !strings.Contains(out, "campo inesperado") {
		t.Fatal(code, out)
	}
	stored.Status = "queued"
	s.Put("demand", d.ID, stored)
	body, h := returnForm(t, "faltou", "", [2]string{"a.png", pngBytes})
	if code, _ := req(t, ts, "POST", path, "requester", body, h); code != 409 {
		t.Fatal("returned a proposal that is not waiting", code)
	}
	if files := leftovers(t, root, d.ID); len(files) != 0 {
		t.Fatal("left files", files)
	}
	if code, _ := req(t, ts, "POST", "/demands/nao-existe/proposal/return", "requester", body, h); code != 404 {
		t.Fatal(code)
	}
}

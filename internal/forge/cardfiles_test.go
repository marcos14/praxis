package forge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// Only an attachment of work items of the organization of the product is an address the token
// goes to: another host, another organization, another API, credentials in the address or a
// path that leaves the attachments are all outside.
func TestCardFileAddress(t *testing.T) {
	base := "https://dev.azure.com/acme"
	for raw, want := range map[string]string{
		"https://dev.azure.com/acme/_apis/wit/attachments/1b2c":                              "https://dev.azure.com/acme/_apis/wit/attachments/1b2c?api-version=7.1",
		"https://dev.azure.com/acme/6ce954b1-ce1f/_apis/wit/attachments/1b2c?fileName=a.png": "https://dev.azure.com/acme/6ce954b1-ce1f/_apis/wit/attachments/1b2c?api-version=7.1",
		"https://DEV.azure.com/Acme/Loja%20Um/_apis/wit/attachments/1b2c?download=true#x":    "https://DEV.azure.com/Acme/Loja%20Um/_apis/wit/attachments/1b2c?api-version=7.1",
		"https://dev.azure.com/outra/_apis/wit/attachments/1b2c":                             "",
		"https://dev.azure.com/acmes/_apis/wit/attachments/1b2c":                             "",
		"https://exemplo.test/acme/_apis/wit/attachments/1b2c":                               "",
		"http://dev.azure.com/acme/_apis/wit/attachments/1b2c":                               "",
		"https://user:senha@dev.azure.com/acme/_apis/wit/attachments/1b2c":                   "",
		"https://dev.azure.com/acme/_apis/git/repositories/1b2c":                             "",
		"https://dev.azure.com/acme/_apis/wit/attachments/":                                  "",
		"https://dev.azure.com/acme/_apis/wit/attachments/1b2c/extra":                        "",
		"https://dev.azure.com/acme/a/b/_apis/wit/attachments/1b2c":                          "",
		"https://dev.azure.com/acme/../_apis/wit/attachments/1b2c":                           "",
		"https://dev.azure.com/acme/_apis/_apis/wit/attachments/1b2c":                        "",
		"https://dev.azure.com/acme/_apis/wit/attachments/..":                                "",
		"x.png":                      "",
		"data:image/png;base64,AAAA": "",
		"":                           "",
	} {
		got, err := cardFileAddress(base, raw)
		if got != want || (want == "") != errors.Is(err, ErrCardFileOutside) {
			t.Errorf("%q: %q %v", raw, got, err)
		}
	}
}

// fileBoard is an Azure DevOps with one card that has two images in its texts (one of them
// twice, another one hosted elsewhere) and files attached to it.
type fileBoard struct {
	t        *testing.T
	base     string
	requests []string
	status   int // when set, the downloads are refused with it
}

func (f *fileBoard) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.requests = append(f.requests, r.Method+" "+r.URL.RequestURI())
	if r.Header.Get("Authorization") != "Basic OnBhdC1kby1wcm9kdXRv" { // ":pat-do-produto"
		f.t.Error("authorization", r.Header.Get("Authorization"))
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/_apis/wit/workitemsbatch"):
		one := f.base + "/guid-do-projeto/_apis/wit/attachments/aaa?fileName=tela.png"
		two := f.base + "/_apis/wit/attachments/bbb"
		fields := map[string]any{"System.Title": "Taxa errada", "System.WorkItemType": "Bug", "System.State": "New", "System.TeamProject": "Loja",
			"System.Description":                       `<div>Veja a tela:<img src="` + one + `" alt="x"> e de novo <img src='` + one + `'></div><img src="https://exemplo.test/fora.png"><img src="data:image/png;base64,AAAA">`,
			"Microsoft.VSTS.TCM.ReproSteps":            `<p>Abrir</p><img src="` + two + `">`,
			"Microsoft.VSTS.Common.AcceptanceCriteria": `<div>Como na <img src="` + one + `"></div>`,
		}
		json.NewEncoder(w).Encode(map[string]any{"value": []any{map[string]any{"id": 899, "rev": 3, "fields": fields}}})
	case r.URL.Path == "/acme/_apis/wit/workitems/899":
		if r.URL.Query().Get("$expand") != "relations" || r.URL.Query().Get("api-version") == "" {
			f.t.Error("expand", r.URL.RawQuery)
		}
		json.NewEncoder(w).Encode(map[string]any{"id": 899, "relations": []any{
			map[string]any{"rel": "System.LinkTypes.Hierarchy-Reverse", "url": f.base + "/_apis/wit/workItems/1"},
			map[string]any{"rel": "AttachedFile", "url": f.base + "/guid-do-projeto/_apis/wit/attachments/ccc", "attributes": map[string]any{"name": " conta.pdf ", "resourceSize": 2048, "id": 77}},
			map[string]any{"rel": "AttachedFile", "url": "https://exemplo.test/acme/_apis/wit/attachments/ddd", "attributes": map[string]any{"name": "fora.txt"}},
			map[string]any{"rel": "AttachedFile", "url": " "},
		}})
	case r.URL.Path == "/acme/_apis/wit/workitems/900":
		w.Write([]byte(`{"id":900}`))
	case strings.Contains(r.URL.Path, "/_apis/wit/attachments/"):
		if r.URL.RawQuery != "api-version=7.1" {
			f.t.Error("query", r.URL.RawQuery)
		}
		switch {
		case f.status == http.StatusFound:
			http.Redirect(w, r, "https://exemplo.test/entrar", http.StatusFound)
		case f.status != 0:
			w.WriteHeader(f.status)
			w.Write([]byte("<html>Sign in</html>"))
		default:
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write([]byte("conteudo de " + r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]))
		}
	default:
		f.t.Error("unexpected", r.Method, r.URL.String())
		w.WriteHeader(404)
	}
}

func fileFixture(t *testing.T) (*Client, *fileBoard, core.Product) {
	board := &fileBoard{t: t}
	server := httptest.NewServer(board)
	t.Cleanup(server.Close)
	board.base = server.URL + "/acme"
	return New(), board, core.Product{Provider: "azure", ForgeURL: board.base, Repository: "Loja/api"}
}

// The images of the texts of a card that are attachments of its organization leave a numbered
// mark in the request, the same image always with the same number, and are listed in that
// order; an image hosted elsewhere stays an unnumbered mark and is not listed.
func TestCardImagesAreNumbered(t *testing.T) {
	c, board, p := fileFixture(t)
	cards, err := c.CardDetails(context.Background(), p, "pat-do-produto", []int{899})
	if err != nil || len(cards) != 1 {
		t.Fatal(cards, err)
	}
	card := cards[899]
	if card.Description != "Veja a tela:[imagem 1] e de novo [imagem 1]\n[imagem][imagem]\n\nPassos para reproduzir:\nAbrir\n[imagem 2]" || card.Acceptance != "Como na [imagem 1]" {
		t.Fatalf("%q %q", card.Description, card.Acceptance)
	}
	if len(card.Images) != 2 || card.Images[0] != (CardFile{Name: "tela.png", URL: board.base + "/guid-do-projeto/_apis/wit/attachments/aaa?api-version=7.1", Image: 1}) || card.Images[1] != (CardFile{URL: board.base + "/_apis/wit/attachments/bbb?api-version=7.1", Image: 2}) {
		t.Fatalf("%+v", card.Images)
	}
	// The images never leave in an answer of the API.
	if raw, _ := json.Marshal(card); strings.Contains(string(raw), "attachments") {
		t.Fatal(string(raw))
	}
}

// The files attached to a card are its relations AttachedFile, with the name and the size the
// card gives; a card without relations has none.
func TestCardAttachments(t *testing.T) {
	c, board, p := fileFixture(t)
	files, err := c.CardAttachments(context.Background(), p, "pat-do-produto", 899)
	if err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
	if files[0] != (CardFile{Name: "conta.pdf", URL: board.base + "/guid-do-projeto/_apis/wit/attachments/ccc", Size: 2048}) || files[1].Name != "fora.txt" {
		t.Fatalf("%+v", files)
	}
	if files, err = c.CardAttachments(context.Background(), p, "pat-do-produto", 900); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

// A file of a card is downloaded with the token of the product, up to the bytes the caller
// accepts. An address outside the attachments of the organization is refused before any call:
// the token does not go there. A refusal of the provider is an error without the token.
func TestDownloadCardFile(t *testing.T) {
	c, board, p := fileFixture(t)
	ctx := context.Background()
	var out bytes.Buffer
	n, err := c.DownloadCardFile(ctx, p, "pat-do-produto", CardFile{URL: board.base + "/guid-do-projeto/_apis/wit/attachments/ccc?fileName=conta.pdf"}, &out, 100)
	if err != nil || out.String() != "conteudo de ccc" || n != int64(out.Len()) {
		t.Fatal(n, err, out.String())
	}
	out.Reset()
	if _, err = c.DownloadCardFile(ctx, p, "pat-do-produto", CardFile{URL: board.base + "/_apis/wit/attachments/ccc"}, &out, 5); !errors.Is(err, ErrCardFileTooLarge) {
		t.Fatal(err)
	}
	before := len(board.requests)
	for _, outside := range []string{"https://exemplo.test/acme/_apis/wit/attachments/ddd", strings.Replace(board.base, "/acme", "/outra", 1) + "/_apis/wit/attachments/ddd", board.base + "/_apis/git/repositories/x"} {
		if _, err = c.DownloadCardFile(ctx, p, "pat-do-produto", CardFile{URL: outside}, &out, 100); !errors.Is(err, ErrCardFileOutside) {
			t.Fatal(outside, err)
		}
	}
	if len(board.requests) != before {
		t.Fatal(board.requests[before:])
	}
	for _, status := range []int{203, 401, 404, http.StatusFound} {
		board.status = status
		if _, err = c.DownloadCardFile(ctx, p, "pat-do-produto", CardFile{URL: board.base + "/_apis/wit/attachments/ccc"}, &out, 100); err == nil || strings.Contains(err.Error(), "pat-do-produto") {
			t.Fatal(status, err)
		}
	}
	board.status = 0
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = c.DownloadCardFile(cancelled, p, "pat-do-produto", CardFile{URL: board.base + "/_apis/wit/attachments/ccc"}, &out, 100); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/store"
)

// boardWithFiles is an Azure DevOps whose cards have files: 2001 has an image in its text and
// files attached (one the provider no longer has, one hosted elsewhere, two with the same name),
// 2002 has nothing, 2003 has its relations refused and 2004 only a file larger than an
// attachment. It refuses any token but the product's and records the addresses asked.
func boardWithFiles(t *testing.T) (*httptest.Server, *[]string) {
	asked := &[]string{}
	var mu sync.Mutex
	var server *httptest.Server
	png := "\x89PNG\r\n\x1a\n" + strings.Repeat("p", 40)
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		*asked = append(*asked, r.URL.Path)
		mu.Unlock()
		if r.Header.Get("Authorization") != "Basic OnBhdC1zZWdyZWRvLWRvLXByb2R1dG8=" { // ":pat-segredo-do-produto"
			w.WriteHeader(401)
			return
		}
		base := server.URL + "/acme"
		attached := func(id, name string, size int) map[string]any {
			return map[string]any{"rel": "AttachedFile", "url": base + "/guid/_apis/wit/attachments/" + id, "attributes": map[string]any{"name": name, "resourceSize": size}}
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/wit/wiql"):
			// The board the automatic import reads has the card with files.
			w.Write([]byte(`{"workItems":[{"id":2001}]}`))
		case strings.HasSuffix(r.URL.Path, "/wit/workitemsbatch"):
			var in struct {
				IDs []int `json:"ids"`
			}
			json.NewDecoder(r.Body).Decode(&in)
			value := []any{}
			for _, id := range in.IDs {
				fields := map[string]any{"System.Title": "Taxa de serviço errada", "System.WorkItemType": "Bug", "System.State": "New", "System.TeamProject": "Loja", "System.Description": "<div>As fotos estão anexadas.</div>"}
				if id == 2001 {
					fields["System.Description"] = `<div>Veja a conta:</div><img src="` + base + `/guid/_apis/wit/attachments/tela?fileName=image.png">`
				}
				value = append(value, map[string]any{"id": id, "fields": fields})
			}
			json.NewEncoder(w).Encode(map[string]any{"value": value})
		case strings.HasSuffix(r.URL.Path, "/wit/workitems/2001"):
			json.NewEncoder(w).Encode(map[string]any{"relations": []any{
				attached("conta", "conta 12.pdf", 9),
				attached("sumiu", "sumiu.txt", 4),
				map[string]any{"rel": "AttachedFile", "url": "https://exemplo.test/acme/_apis/wit/attachments/fora", "attributes": map[string]any{"name": "fora.txt"}},
				attached("outra", "Conta 12.PDF", 5),
				attached("con", "con.txt", 3),
				// The image of the text, attached too: it comes once.
				attached("tela", "image.png", len(png)),
			}})
		case strings.HasSuffix(r.URL.Path, "/wit/workitems/2002"):
			w.Write([]byte(`{"id":2002}`))
		case strings.HasSuffix(r.URL.Path, "/wit/workitems/2003"):
			w.WriteHeader(500)
			w.Write([]byte(`{"message":"falha com pat-segredo-do-produto"}`))
		case strings.HasSuffix(r.URL.Path, "/wit/workitems/2004"):
			json.NewEncoder(w).Encode(map[string]any{"relations": []any{attached("video", "video.mp4", 400<<20)}})
		case strings.HasSuffix(r.URL.Path, "/wit/attachments/tela"):
			w.Write([]byte(png))
		case strings.HasSuffix(r.URL.Path, "/wit/attachments/conta"):
			w.Write([]byte("%PDF-1.7 "))
		case strings.HasSuffix(r.URL.Path, "/wit/attachments/outra"):
			w.Write([]byte("outra"))
		case strings.HasSuffix(r.URL.Path, "/wit/attachments/con"):
			w.Write([]byte("con"))
		case strings.HasSuffix(r.URL.Path, "/wit/attachments/sumiu"):
			w.WriteHeader(404)
		default:
			t.Error("unexpected", r.URL.String())
		}
	}))
	t.Cleanup(server.Close)
	return server, asked
}

// A card imported by a person brings its files as the attachment of the demand: the images of
// its texts, named by the number of their mark, then the files attached to it, with names a
// Windows guest accepts and no two alike. What does not come never stops the import: the event
// of the creation names it, without the token. The token goes only to the organization.
func TestImportedCardBringsItsFiles(t *testing.T) {
	ts, s := apiFixture(t)
	azure, asked := boardWithFiles(t)
	code, out := req(t, ts, "POST", "/products", "admin", productWith(t, map[string]any{"name": "Loja", "provider": "azure", "forge_url": "https://dev.azure.com/acme", "repository": "Loja/api", "credential": "pat-segredo-do-produto"}), nil)
	var p core.Product
	if json.Unmarshal([]byte(out), &p); code != 200 {
		t.Fatal(code, out)
	}
	p.ForgeURL = azure.URL + "/acme"
	if err := s.Put("product", p.ID, p); err != nil {
		t.Fatal(err)
	}
	code, out = req(t, ts, "POST", "/products/"+p.ID+"/cards/import", "requester", `{"cards":[{"id":2001,"kind":"bug"},{"id":2002,"kind":"bug"},{"id":2003,"kind":"bug"},{"id":2004,"kind":"bug"}],"paused":true}`, nil)
	var got struct {
		Results []struct {
			ID       int    `json:"id"`
			Status   string `json:"status"`
			DemandID string `json:"demand_id"`
		} `json:"results"`
	}
	if json.Unmarshal([]byte(out), &got); code != 200 || len(got.Results) != 4 || strings.Contains(out, "pat-segredo") {
		t.Fatal(code, out)
	}
	demands, message := map[int]core.Demand{}, map[int]string{}
	for _, r := range got.Results {
		var d core.Demand
		if r.Status != "created" || s.Get("demand", r.DemandID, &d) != nil {
			t.Fatal(out)
		}
		events, _ := s.Events(d.ID, 0)
		if len(events) != 1 || events[0].Kind != "created" || strings.Contains(events[0].Message, "pat-segredo") {
			t.Fatal(events)
		}
		demands[r.ID], message[r.ID] = d, events[0].Message
	}

	d := demands[2001]
	if d.Description != "Veja a conta:\n[imagem 1]" {
		t.Fatalf("%q", d.Description)
	}
	a := d.Attachment
	if a == nil || a.Name != "card-2001-anexos.zip" || a.Files != 4 || a.By != "requester" || a.Uncompressed != int64(48+9+5+3) {
		t.Fatalf("%+v", a)
	}
	names := []string{}
	for _, e := range a.Entries {
		names = append(names, e.Name)
	}
	if strings.Join(names, "|") != "Conta 12 (2).PDF|_con.txt|conta 12.pdf|imagem-1.png" {
		t.Fatal(names)
	}
	// The zip is the one the panel downloads and every stage extracts.
	code, out = req(t, ts, "GET", "/demands/"+d.ID+"/attachment", "viewer", "", nil)
	zr, err := zip.NewReader(bytes.NewReader([]byte(out)), int64(len(out)))
	if code != 200 || err != nil {
		t.Fatal(code, err)
	}
	content := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		data, _ := io.ReadAll(rc)
		rc.Close()
		content[f.Name] = string(data)
	}
	if len(content) != 4 || content["conta 12.pdf"] != "%PDF-1.7 " || content["Conta 12 (2).PDF"] != "outra" || content["_con.txt"] != "con" || !strings.HasPrefix(content["imagem-1.png"], "\x89PNG") {
		t.Fatal(content)
	}
	want := "importada do Azure DevOps por requester (card 2001, Bug), correção (bug), em espera, com 4 arquivo(s) do card em anexo (65 bytes), sem trazer do card: sumiu.txt (API azure respondeu HTTP 404); fora.txt (o endereço não é um anexo da organização do produto)."
	if !strings.Contains(message[2001], want) {
		t.Fatal(message[2001])
	}

	// A card without files is a demand without attachment, and its event says nothing of files.
	if demands[2002].Attachment != nil || !strings.HasSuffix(message[2002], "(card 2002, Bug), correção (bug), em espera.") {
		t.Fatal(demands[2002].Attachment, message[2002])
	}
	// The provider refused the files of the card: the demand exists, and the event says so.
	if demands[2003].Attachment != nil || !strings.Contains(message[2003], "em espera, sem trazer do card: os arquivos anexados ao card (API azure respondeu HTTP 500") {
		t.Fatal(demands[2003].Attachment, message[2003])
	}
	// A file larger than an attachment is not even asked for.
	if demands[2004].Attachment != nil || !strings.Contains(message[2004], "sem trazer do card: video.mp4 (não cabe no anexo: 400,0 MB).") {
		t.Fatal(demands[2004].Attachment, message[2004])
	}
	for _, path := range *asked {
		if strings.Contains(path, "/attachments/video") || strings.Contains(path, "/attachments/fora") {
			t.Fatal(*asked)
		}
	}

	// A card that is a demand already is not read again: no file is asked for.
	before := len(*asked)
	code, out = req(t, ts, "POST", "/products/"+p.ID+"/cards/import", "requester", `{"cards":[{"id":2001,"kind":"bug"}]}`, nil)
	if code != 200 || !strings.Contains(out, `"exists"`) {
		t.Fatal(code, out)
	}
	for _, path := range (*asked)[before:] {
		if strings.Contains(path, "/wit/workitems/") || strings.Contains(path, "/wit/attachments/") {
			t.Fatal((*asked)[before:])
		}
	}
}

// A card the automatic import reads brings its files too: the demand it creates, already in the
// queue, has them as its attachment before any agent can take it.
func TestAutoImportedCardBringsItsFiles(t *testing.T) {
	ts, s := apiFixtureWith(t, func(e *engine.Engine) { e.Cards = forge.New() })
	azure, _ := boardWithFiles(t)
	code, out, p := azureProduct(t, ts, nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	// The registration only accepts HTTPS; the test board is put directly in the store.
	p.ForgeURL = azure.URL + "/acme"
	p.AutoImport = &core.AutoImport{Enabled: true, Filter: azure.URL + "/acme/Loja", DailyLimit: 20}
	if err := s.Put("product", p.ID, p); err != nil {
		t.Fatal(err)
	}
	code, out = req(t, ts, "POST", "/products/"+p.ID+"/auto-import/run", "admin", "", nil)
	var got engine.AutoImportState
	if json.Unmarshal([]byte(out), &got); code != 200 || got.Created != 1 || len(got.Problems) != 0 || strings.Contains(out, "pat-segredo") {
		t.Fatal(code, out)
	}
	list, err := store.List[core.Demand](s, "demand")
	if err != nil || len(list) != 1 {
		t.Fatal(len(list), err)
	}
	d := list[0]
	if d.External == nil || d.External.ID != 2001 || !d.External.Auto || d.Status != "queued" || d.Description != "Veja a conta:\n[imagem 1]" {
		t.Fatalf("%+v %q %q", d.External, d.Status, d.Description)
	}
	if a := d.Attachment; a == nil || a.Name != "card-2001-anexos.zip" || a.Files != 4 || a.By != core.AutoImportBy {
		t.Fatalf("%+v", a)
	}
	if code, out = req(t, ts, "GET", "/demands/"+d.ID+"/attachment", "viewer", "", nil); code != 200 || !strings.HasPrefix(out, "PK") {
		t.Fatal(code)
	}
	events, _ := s.Events(d.ID, 0)
	if len(events) != 1 || !strings.Contains(events[0].Message, "pela importação automática do produto (card 2001, Bug), correção (bug), com 4 arquivo(s) do card em anexo (65 bytes), sem trazer do card: sumiu.txt") || strings.Contains(events[0].Message, "pat-segredo") {
		t.Fatal(events)
	}
	// A second reading leaves the card alone: its files are not asked for again.
	code, out = req(t, ts, "POST", "/products/"+p.ID+"/auto-import/run", "admin", "", nil)
	if json.Unmarshal([]byte(out), &got); code != 200 || got.Created != 0 {
		t.Fatal(code, out)
	}
	if list, _ = store.List[core.Demand](s, "demand"); len(list) != 1 {
		t.Fatal(len(list))
	}
}

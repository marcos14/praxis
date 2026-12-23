package forge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// boardItem is a work item of the fake board that is written to.
type boardItem struct {
	rev       int
	fields    map[string]any
	relations []map[string]any
	comments  []string
}

// writableAzure answers the routes of the writes on work items, keeps the cards and what it was
// asked, and refuses an update whose test of the revision does not hold, as Azure DevOps does.
type writableAzure struct {
	t     *testing.T
	mu    sync.Mutex
	items map[int]*boardItem
	paths []string
	// beforePatch runs once before the next update: someone changes the card in the meantime.
	beforePatch func(*boardItem)
	// conflicts refuses every update as a conflict.
	conflicts bool
	// deny refuses the writes (PATCH and POST) with this status; the reads go on.
	deny int
	// lose writes the next comment and answers an error.
	lose bool
	// boards are the boards of the teams, by "project/team/board", and areas the areas of the
	// teams, by "project/team", as JSON (board_test.go).
	boards map[string]string
	areas  map[string]string
	// afterPatch runs after every update: a rule of the provider changes the card that was written.
	afterPatch func(*boardItem)
}

func (f *writableAzure) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paths = append(f.paths, r.Method+" "+r.URL.Path)
	if r.Header.Get("Authorization") != "Basic OnBhdC1kby1wcm9kdXRv" { // ":pat-do-produto"
		f.t.Error("authorization", r.Header.Get("Authorization"))
	}
	if f.deny != 0 && (r.Method == "PATCH" || r.Method == "POST") {
		w.WriteHeader(f.deny)
		w.Write([]byte(`{"message":"TF237111: The current user does not have permissions to save work items under the specified area path.","typeName":"Microsoft.TeamFoundation.WorkItemTracking.Server.WorkItemUnauthorizedAccessException"}`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	segs := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	last := segs[len(segs)-1]
	switch {
	case strings.HasSuffix(r.URL.Path, "/_apis/work/backlogconfiguration"):
		w.Write([]byte(`{"backlogFields":{"typeFields":{"Order":"Microsoft.VSTS.Common.BacklogPriority","Effort":"Microsoft.VSTS.Scheduling.Effort"}}}`))
	case strings.Contains(r.URL.Path, "/_apis/work/boards/"):
		// .../{project}/{team}/_apis/work/boards/{board}
		body, ok := f.boards[segs[len(segs)-6]+"/"+segs[len(segs)-5]+"/"+last]
		if !ok || r.Method != "GET" {
			w.WriteHeader(404)
			w.Write([]byte(`{"message":"The board does not exist.","typeName":"BoardDoesNotExistException"}`))
			return
		}
		w.Write([]byte(body))
	case strings.HasSuffix(r.URL.Path, "/_apis/work/teamsettings/teamfieldvalues"):
		body, ok := f.areas[segs[len(segs)-6]+"/"+segs[len(segs)-5]]
		if !ok || r.Method != "GET" {
			w.WriteHeader(404)
			return
		}
		w.Write([]byte(body))
	case strings.Contains(r.URL.Path, "/pullrequests/"):
		w.Write([]byte(`{"pullRequestId":` + last + `,"repository":{"id":"repo-guid","project":{"id":"project-guid"}}}`))
	case strings.HasSuffix(r.URL.Path, "/comments"):
		id, _ := strconv.Atoi(segs[len(segs)-2])
		item := f.items[id]
		if r.URL.Query().Get("api-version") != commentVersion {
			f.t.Error("comment version", r.URL.RawQuery)
		}
		if r.Method == "GET" {
			list := []map[string]string{}
			for _, c := range item.comments {
				list = append(list, map[string]string{"text": c})
			}
			json.NewEncoder(w).Encode(map[string]any{"comments": list})
			return
		}
		var in struct {
			Text string `json:"text"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		item.comments = append(item.comments, "<div>"+in.Text+"</div>")
		item.rev++
		if f.lose {
			f.lose = false
			w.WriteHeader(500)
			return
		}
		w.Write([]byte(`{"id":1}`))
	case strings.Contains(r.URL.Path, "/_apis/wit/workitems/"):
		id, _ := strconv.Atoi(last)
		item := f.items[id]
		if item == nil {
			w.WriteHeader(404)
			return
		}
		if r.Method == "PATCH" {
			if r.Header.Get("Content-Type") != "application/json-patch+json" {
				f.t.Error("content type", r.Header.Get("Content-Type"))
			}
			if f.beforePatch != nil {
				f.beforePatch(item)
				item.rev++
				f.beforePatch = nil
			}
			var ops []patchOp
			json.NewDecoder(r.Body).Decode(&ops)
			if len(ops) == 0 || ops[0].Op != "test" || ops[0].Path != "/rev" || f.conflicts || int(ops[0].Value.(float64)) != item.rev {
				w.WriteHeader(412)
				w.Write([]byte(`{"message":"VS403351: The work item has been changed by someone else.","typeName":"Microsoft.TeamFoundation.WorkItemTracking.Server.WorkItemRevisionMismatchException"}`))
				return
			}
			for _, op := range ops[1:] {
				switch {
				case op.Path == "/relations/-":
					item.relations = append(item.relations, op.Value.(map[string]any))
				case strings.HasPrefix(op.Path, "/fields/"):
					item.fields[strings.TrimPrefix(op.Path, "/fields/")] = op.Value
				default:
					f.t.Error("op", op)
				}
			}
			item.rev++
			if f.afterPatch != nil {
				f.afterPatch(item)
			}
		}
		out := map[string]any{"id": id, "rev": item.rev, "fields": item.fields}
		if r.URL.Query().Get("$expand") == "relations" {
			out["relations"] = item.relations
		}
		json.NewEncoder(w).Encode(out)
	default:
		f.t.Error("unexpected", r.Method, r.URL.String())
		w.WriteHeader(404)
	}
}

func writeFixture(t *testing.T) (*Client, *writableAzure, core.Product) {
	azure := &writableAzure{t: t, items: map[int]*boardItem{
		1695: {rev: 3, fields: map[string]any{"System.Tags": "cliente; urgente", "Microsoft.VSTS.Common.BacklogPriority": 1999.5}},
		1696: {rev: 1, fields: map[string]any{}},
	}}
	server := httptest.NewServer(azure)
	t.Cleanup(server.Close)
	return New(), azure, core.Product{Provider: "azure", ForgeURL: server.URL + "/acme", Repository: "Loja/api"}
}

// A tag is added to the ones the card has, never replacing them; a card someone changes between
// the read and the write is read again, so the tag that person added stays; a card that already
// has the tag is not written.
func TestTagCardKeepsOtherTagsAndRetriesOnConflict(t *testing.T) {
	c, azure, p := writeFixture(t)
	ctx := context.Background()
	azure.beforePatch = func(i *boardItem) { i.fields["System.Tags"] = "cliente; urgente; novo" }
	revs, err := c.TagCard(ctx, p, "pat-do-produto", 1695, core.TagRejected)
	if err != nil || azure.items[1695].fields["System.Tags"] != "cliente; urgente; novo; Rejeitado_Praxis" || revs.Read != 4 || revs.Wrote != 5 {
		t.Fatal(revs, err, azure.items[1695].fields)
	}
	if revs, err = c.TagCard(ctx, p, "pat-do-produto", 1695, "rejeitado_praxis"); err != nil || revs.Read != revs.Wrote || azure.items[1695].rev != 5 {
		t.Fatal(revs, err)
	}
	if _, err = c.TagCard(ctx, p, "pat-do-produto", 1696, core.TagRejected); err != nil || azure.items[1696].fields["System.Tags"] != core.TagRejected {
		t.Fatal(err, azure.items[1696].fields)
	}
	// A card that keeps changing is left for a later attempt, with the reason.
	azure.conflicts = true
	before := len(azure.paths)
	if _, err = c.TagCard(ctx, p, "pat-do-produto", 1696, "outra"); err == nil || !strings.Contains(err.Error(), "mudou 3 vezes") || len(azure.paths)-before != 6 {
		t.Fatal(err, azure.paths[before:])
	}
}

// A comment goes as HTML (the text escaped, one line each) with its mark at the end; an attempt
// whose answer was lost is looked for before writing again, and is never written twice.
func TestCommentCardIsNotWrittenTwice(t *testing.T) {
	c, azure, p := writeFixture(t)
	ctx := context.Background()
	azure.lose = true
	if err := c.CommentCard(ctx, p, "pat-do-produto", "Outro Projeto", 1695, "Rejeitado por Ana.\nJustificativa: a < b & c", "Praxis 2 · triagem x.1", false); err == nil {
		t.Fatal("lost answer")
	}
	if err := c.CommentCard(ctx, p, "pat-do-produto", "Outro Projeto", 1695, "Rejeitado por Ana.\nJustificativa: a < b & c", "Praxis 2 · triagem x.1", true); err != nil {
		t.Fatal(err)
	}
	if got := azure.items[1695].comments; len(got) != 1 || got[0] != "<div>Rejeitado por Ana.<br>Justificativa: a &lt; b &amp; c<br><br>Praxis 2 · triagem x.1</div>" {
		t.Fatal(got)
	}
	if azure.paths[0] != "POST /acme/Outro Projeto/_apis/wit/workItems/1695/comments" || azure.paths[1] != "GET /acme/Outro Projeto/_apis/wit/workItems/1695/comments" || len(azure.paths) != 2 {
		t.Fatal(azure.paths)
	}
	// Another decision is another mark: it is written.
	if err := c.CommentCard(ctx, p, "pat-do-produto", "", 1695, "Aprovado.", "Praxis 2 · triagem x.2", true); err != nil || len(azure.items[1695].comments) != 2 || azure.paths[len(azure.paths)-1] != "POST /acme/Loja/_apis/wit/workItems/1695/comments" {
		t.Fatal(err, azure.paths)
	}
}

// The field of the order comes from the process of the team of the board; the value is written
// while the card holds the one written before, and a card a person moved is not written.
func TestOrderCardStopsAfterSomeoneMovesIt(t *testing.T) {
	c, azure, p := writeFixture(t)
	ctx := context.Background()
	field, err := c.OrderField(ctx, p, "pat-do-produto", p.ForgeURL+"/Loja?System.State=New\n"+p.ForgeURL+"/Produto/_boards/board/t/Time%20A/Backlog%20items")
	if err != nil || field != "Microsoft.VSTS.Common.BacklogPriority" || azure.paths[0] != "GET /acme/Produto/Time A/_apis/work/backlogconfiguration" {
		t.Fatal(field, err, azure.paths)
	}
	if _, err = c.OrderField(ctx, p, "pat-do-produto", ""); err != nil || azure.paths[1] != "GET /acme/Loja/_apis/work/backlogconfiguration" {
		t.Fatal(err, azure.paths)
	}
	revs, found, moved, err := c.OrderCard(ctx, p, "pat-do-produto", 1695, field, 130000, nil)
	if err != nil || moved || *found != 1999.5 || azure.items[1695].fields[field] != float64(130000) || revs.Read != 3 || revs.Wrote != 4 {
		t.Fatal(revs, found, moved, err, azure.items[1695].fields)
	}
	written := 130000.0
	if _, _, moved, err = c.OrderCard(ctx, p, "pat-do-produto", 1695, field, 120000, &written); err != nil || moved || azure.items[1695].fields[field] != float64(120000) {
		t.Fatal(moved, err)
	}
	written = 120000
	azure.items[1695].fields[field] = 5.25
	before := len(azure.paths)
	if revs, found, moved, err = c.OrderCard(ctx, p, "pat-do-produto", 1695, field, 110000, &written); err != nil || !moved || *found != 5.25 || revs.Read != revs.Wrote || len(azure.paths)-before != 1 {
		t.Fatal(revs, found, moved, err, azure.paths[before:])
	}
	if _, _, _, err = c.OrderCard(ctx, p, "pat-do-produto", 1695, "System.Rev]; drop", 1, nil); err == nil {
		t.Fatal("field name not checked")
	}
}

// The PR is linked to the card by a relation to its artifact, in the whole organization (the card
// may be in another project); a link that exists is not repeated; a token that cannot write work
// items is said in Portuguese, without the token.
func TestLinkPullRequest(t *testing.T) {
	c, azure, p := writeFixture(t)
	ctx := context.Background()
	pr := p.ForgeURL + "/Loja/_git/api/pullrequest/42"
	if err := c.LinkPullRequest(ctx, p, "pat-do-produto", 1696, pr); err != nil {
		t.Fatal(err)
	}
	rel := azure.items[1696].relations
	if len(rel) != 1 || rel[0]["rel"] != "ArtifactLink" || rel[0]["url"] != "vstfs:///Git/PullRequestId/project-guid%2Frepo-guid%2F42" || fmt.Sprint(rel[0]["attributes"]) != "map[name:Pull Request]" {
		t.Fatal(rel)
	}
	if got := strings.Join(azure.paths, "\n"); got != "GET /acme/Loja/_apis/git/repositories/api/pullrequests/42\nGET /acme/_apis/wit/workitems/1696\nPATCH /acme/_apis/wit/workitems/1696" {
		t.Fatal(got)
	}
	if err := c.LinkPullRequest(ctx, p, "pat-do-produto", 1696, pr); err != nil || len(azure.items[1696].relations) != 1 {
		t.Fatal(err, azure.items[1696].relations)
	}
	if err := c.LinkPullRequest(ctx, p, "pat-do-produto", 1696, "https://exemplo.test/pr"); err == nil {
		t.Fatal("not a PR address")
	}
	for _, status := range []int{401, 403} {
		azure.deny = status
		err := c.LinkPullRequest(ctx, p, "pat-do-produto", 1695, pr)
		if !errors.Is(err, ErrNoWritePermission) || !strings.Contains(err.Error(), "o token do produto não tem permissão de escrita em Work Items") || strings.Contains(err.Error(), "pat-do-produto") {
			t.Fatal(status, err)
		}
		if _, err = c.TagCard(ctx, p, "pat-do-produto", 1695, "x"); !errors.Is(err, ErrNoWritePermission) {
			t.Fatal(status, err)
		}
	}
	if id, err := pullRequestID("https://dev.azure.com/acme/Loja/_git/api/pullrequest/7"); err != nil || id != 7 {
		t.Fatal(id, err)
	}
}

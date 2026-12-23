package forge

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// prServer answers the reading of one pull request with a body per path, and records the paths
// and the authorization it was asked with.
type prServer struct {
	bodies  map[string]string
	status  int
	paths   []string
	headers []http.Header
}

func (f *prServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.paths = append(f.paths, r.Method+" "+r.URL.EscapedPath()+"?"+r.URL.RawQuery)
	f.headers = append(f.headers, r.Header.Clone())
	if f.status != 0 {
		w.WriteHeader(f.status)
		w.Write([]byte(`{"message":"TF401180: The requested pull request was not found."}`))
		return
	}
	body, ok := f.bodies[r.URL.Path]
	if !ok {
		w.WriteHeader(404)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(body))
}

func prFixture(t *testing.T, bodies map[string]string) (*Client, *prServer, string) {
	f := &prServer{bodies: bodies}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	return New(), f, server.URL
}

// The state of a pull request of Azure DevOps (decision 111): active waits, completed is merged
// with who closed it and when, abandoned is closed without a merge. The number comes from the
// address of the demand and the repository from the product; only a GET goes out.
func TestPullRequestStateAzure(t *testing.T) {
	c, f, base := prFixture(t, map[string]string{
		"/acme/Loja/_apis/git/repositories/api/pullrequests/947": `{"pullRequestId":947,"status":"active","closedDate":"0001-01-01T00:00:00"}`,
		"/acme/Loja/_apis/git/repositories/api/pullrequests/739": `{"pullRequestId":739,"status":"completed","closedDate":"2026-12-21T14:02:11.5Z","closedBy":{"displayName":"Ana Souza"}}`,
		"/acme/Loja/_apis/git/repositories/api/pullrequests/598": `{"pullRequestId":598,"status":"abandoned","closedDate":"2026-12-02T09:00:00Z","closedBy":{"displayName":"Rui"}}`,
		"/acme/Loja/_apis/git/repositories/api/pullrequests/600": `{"pullRequestId":600,"status":"estranho"}`,
	})
	p := core.Product{Provider: "azure", ForgeURL: base + "/acme", Repository: "Loja/api"}
	ctx := context.Background()
	address := func(n string) string { return base + "/acme/Loja/_git/api/pullrequest/" + n }
	if got, err := c.PullRequestState(ctx, p, "pat-do-produto", address("947")); err != nil || got != (core.PullRequestState{State: core.PROpen}) {
		t.Fatal(got, err)
	}
	if got, err := c.PullRequestState(ctx, p, "pat-do-produto", address("739")); err != nil || got != (core.PullRequestState{State: core.PRMerged, ClosedAt: "2026-12-21T14:02:11.5Z", ClosedBy: "Ana Souza"}) {
		t.Fatal(got, err)
	}
	if got, err := c.PullRequestState(ctx, p, "pat-do-produto", address("598")); err != nil || got.State != core.PRClosed || got.ClosedBy != "Rui" {
		t.Fatal(got, err)
	}
	if _, err := c.PullRequestState(ctx, p, "pat-do-produto", address("600")); err == nil || !strings.Contains(err.Error(), "estado de PR desconhecido") {
		t.Fatal(err)
	}
	if _, err := c.PullRequestState(ctx, p, "pat-do-produto", address("999")); !errors.Is(err, ErrPullRequestGone) {
		t.Fatal(err)
	}
	if _, err := c.PullRequestState(ctx, p, "pat-do-produto", base+"/acme/Loja/_git/api"); err == nil || !strings.Contains(err.Error(), "não reconhecido") {
		t.Fatal(err)
	}
	if _, err := c.PullRequestState(ctx, p, "", address("947")); err == nil {
		t.Fatal("no credential, no call")
	}
	for i, path := range f.paths {
		if !strings.HasPrefix(path, "GET /acme/Loja/_apis/git/repositories/api/pullrequests/") || !strings.HasSuffix(path, "?api-version=7.1") {
			t.Fatal(path)
		}
		if f.headers[i].Get("Authorization") != "Basic OnBhdC1kby1wcm9kdXRv" {
			t.Fatal(f.headers[i].Get("Authorization"))
		}
	}
	if len(f.paths) != 5 {
		t.Fatal(f.paths)
	}
}

// A token the provider refuses says what to check, without the token; Azure DevOps answers 203
// with a sign-in page to a token it does not accept.
func TestPullRequestStateRefusedToken(t *testing.T) {
	c, f, base := prFixture(t, nil)
	p := core.Product{Provider: "azure", ForgeURL: base + "/acme", Repository: "Loja/api"}
	for _, status := range []int{401, 403, 203} {
		f.status = status
		_, err := c.PullRequestState(context.Background(), p, "pat-do-produto", base+"/acme/Loja/_git/api/pullrequest/1")
		if err == nil || !strings.Contains(err.Error(), "não aceitou o token do produto") || strings.Contains(err.Error(), "pat-do-produto") {
			t.Fatal(status, err)
		}
	}
}

// GitHub: merged is said by its own flag; closed without it is abandoned. GitLab: the state names
// it, and a merge in progress (locked) still waits.
func TestPullRequestStateGitHubAndGitLab(t *testing.T) {
	c, f, base := prFixture(t, map[string]string{
		"/repos/acme/loja/pulls/7":                         `{"state":"open","merged":false}`,
		"/repos/acme/loja/pulls/8":                         `{"state":"closed","merged":true,"merged_at":"2026-12-20T10:00:00Z","closed_at":"2026-12-20T10:00:00Z","merged_by":{"login":"ana"}}`,
		"/repos/acme/loja/pulls/9":                         `{"state":"closed","merged":false,"closed_at":"2026-12-19T08:00:00Z"}`,
		"/api/v4/projects/grupo/sub/loja/merge_requests/3": `{"state":"opened"}`,
		"/api/v4/projects/grupo/sub/loja/merge_requests/4": `{"state":"merged","merged_at":"2026-12-18T07:00:00Z","merged_by":{"name":"Bia"}}`,
		"/api/v4/projects/grupo/sub/loja/merge_requests/5": `{"state":"closed","closed_at":"2026-12-17T07:00:00Z","closed_by":{"name":"Caio"}}`,
		"/api/v4/projects/grupo/sub/loja/merge_requests/6": `{"state":"locked"}`,
	})
	ctx := context.Background()
	hub := core.Product{Provider: "github", ForgeURL: base, Repository: "acme/loja"}
	for n, want := range map[string]core.PullRequestState{
		"7": {State: core.PROpen},
		"8": {State: core.PRMerged, ClosedAt: "2026-12-20T10:00:00Z", ClosedBy: "ana"},
		"9": {State: core.PRClosed, ClosedAt: "2026-12-19T08:00:00Z"},
	} {
		if got, err := c.PullRequestState(ctx, hub, "token", "https://github.com/acme/loja/pull/"+n); err != nil || got != want {
			t.Fatal(n, got, err)
		}
	}
	lab := core.Product{Provider: "gitlab", ForgeURL: base, Repository: "grupo/sub/loja"}
	for n, want := range map[string]core.PullRequestState{
		"3": {State: core.PROpen},
		"4": {State: core.PRMerged, ClosedAt: "2026-12-18T07:00:00Z", ClosedBy: "Bia"},
		"5": {State: core.PRClosed, ClosedAt: "2026-12-17T07:00:00Z", ClosedBy: "Caio"},
		"6": {State: core.PROpen},
	} {
		if got, err := c.PullRequestState(ctx, lab, "token", "https://gitlab.com/grupo/sub/loja/-/merge_requests/"+n); err != nil || got != want {
			t.Fatal(n, got, err)
		}
	}
	seen := strings.Join(f.paths, "\n")
	if !strings.Contains(seen, "GET /api/v4/projects/grupo%2Fsub%2Floja/merge_requests/4?") || strings.Contains(seen, "POST") || strings.Contains(seen, "PATCH") || strings.Contains(seen, "PUT") {
		t.Fatal(seen)
	}
	if _, err := c.PullRequestState(ctx, core.Product{Provider: "outro"}, "token", "https://exemplo.test/pr/1"); err == nil {
		t.Fatal("unknown provider")
	}
}

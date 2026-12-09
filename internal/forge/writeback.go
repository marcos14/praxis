package forge

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// Writes to the cards of Azure DevOps Boards (decision 37), with the credential of the product:
// the comment and the tag of a decision of the triage, the order of the card in the backlog and
// the link of a PR to the card. The token needs the permission to write work items. Every update
// of a card tests the revision it read (JSON Patch "test" on /rev): a card someone changed in the
// meantime is read again, so a tag or a value another person wrote is never lost.

// ErrNoWritePermission: the provider refused the token for the write.
var ErrNoWritePermission = errors.New("o token do produto não tem permissão de escrita em Work Items")

// writeTries is how many times an update is tried when the card changes between the read and the write.
const writeTries = 3

// commentVersion is the version of the API of the comments of work items (still a preview in 7.1).
const commentVersion = "7.1-preview.4"

type patchOp struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	Value any    `json:"value"`
}

// workItem is a card as an update reads it.
type workItem struct {
	ID        int            `json:"id"`
	Rev       int            `json:"rev"`
	Fields    map[string]any `json:"fields"`
	Relations []struct {
		Rel string `json:"rel"`
		URL string `json:"url"`
	} `json:"relations"`
}

// CardRevs are the revision of the card the write read and the one after it; equal when there
// was nothing to write.
type CardRevs struct {
	Read  int
	Wrote int
}

// azureWrite calls the Azure DevOps API on the path of a write and says what to check when the
// token is the problem.
func (c *Client) azureWrite(ctx context.Context, method, endpoint, token, contentType string, body, out any) error {
	err := c.send(ctx, method, endpoint, "azure", token, contentType, body, out)
	var refused *apiError
	if errors.Is(err, errRedirect) || errors.As(err, &refused) && (refused.status == 401 || refused.status == 403 || refused.status == 203) {
		return fmt.Errorf("%w: confira no Azure DevOps se ele está válido e tem a permissão Work Items (leitura e escrita) (%v)", ErrNoWritePermission, err)
	}
	return err
}

// conflict reports a write refused because the card changed after it was read.
func conflict(err error) bool {
	var refused *apiError
	if !errors.As(err, &refused) {
		return false
	}
	return refused.status == 409 || refused.status == 412 || strings.Contains(refused.kind, "RevisionMismatch") || strings.Contains(refused.kind, "Conflict")
}

func workItemPath(base string, id int) string {
	return azurePath(base, "_apis", "wit", "workitems", strconv.Itoa(id))
}

// readWorkItem reads a card by its number, in the whole organization (the card may be in another
// project than the repository).
func (c *Client) readWorkItem(ctx context.Context, base, token string, id int, query url.Values) (workItem, error) {
	q := url.Values{"api-version": {"7.1"}}
	for k, v := range query {
		q[k] = v
	}
	var w workItem
	err := c.azureWrite(ctx, "GET", workItemPath(base, id)+"?"+q.Encode(), token, "application/json", nil, &w)
	return w, err
}

// updateCard reads the card and applies the operations change decides on what it read, with the
// test of the revision; a card changed between the two is read again, at most writeTries times.
// change answering no operation means there is nothing to write.
func (c *Client) updateCard(ctx context.Context, base, token string, id int, query url.Values, change func(workItem) ([]patchOp, error)) (CardRevs, error) {
	var revs CardRevs
	for try := 1; ; try++ {
		w, err := c.readWorkItem(ctx, base, token, id, query)
		if err != nil {
			return revs, err
		}
		revs = CardRevs{Read: w.Rev, Wrote: w.Rev}
		ops, err := change(w)
		if err != nil || len(ops) == 0 {
			return revs, err
		}
		ops = append([]patchOp{{Op: "test", Path: "/rev", Value: w.Rev}}, ops...)
		var after workItem
		err = c.azureWrite(ctx, "PATCH", workItemPath(base, id)+"?api-version=7.1", token, "application/json-patch+json", ops, &after)
		if err == nil {
			revs.Wrote = after.Rev
			return revs, nil
		}
		if !conflict(err) {
			return revs, err
		}
		if try == writeTries {
			return revs, fmt.Errorf("o card %d mudou %d vezes enquanto o Praxis escrevia; nova tentativa mais tarde (%w)", id, writeTries, err)
		}
	}
}

// TagCard adds tag to the tags of the card (System.Tags, a text separated by semicolons), keeping
// the ones it has. A card that already has the tag is not written.
func (c *Client) TagCard(ctx context.Context, p core.Product, token string, id int, tag string) (CardRevs, error) {
	base, _, err := CardBase(p)
	if err != nil {
		return CardRevs{}, err
	}
	return c.updateCard(ctx, base, token, id, url.Values{"fields": {"System.Tags"}}, func(w workItem) ([]patchOp, error) {
		current, _ := w.Fields["System.Tags"].(string)
		tags := []string{}
		for _, t := range strings.Split(current, ";") {
			if t = strings.TrimSpace(t); t == "" {
				continue
			}
			if strings.EqualFold(t, tag) {
				return nil, nil
			}
			tags = append(tags, t)
		}
		return []patchOp{{Op: "add", Path: "/fields/System.Tags", Value: strings.Join(append(tags, tag), "; ")}}, nil
	})
}

// commentHTML is the text of a comment as the card shows it (the comments are HTML): every line
// escaped, the mark as the last line.
func commentHTML(text, mark string) string {
	lines := strings.Split(strings.TrimSpace(text)+"\n\n"+mark, "\n")
	for i, l := range lines {
		lines[i] = html.EscapeString(l)
	}
	return strings.Join(lines, "<br>")
}

// CommentCard writes a comment in the card. look first looks for the mark among the latest
// comments of the card: an earlier attempt that went out without an answer may have written it,
// and a comment is never written twice.
func (c *Client) CommentCard(ctx context.Context, p core.Product, token, project string, id int, text, mark string, look bool) error {
	base, own, err := CardBase(p)
	if err != nil {
		return err
	}
	if project == "" {
		project = own
	}
	endpoint := azurePath(base, project, "_apis", "wit", "workItems", strconv.Itoa(id), "comments")
	if look {
		var list struct {
			Comments []struct {
				Text string `json:"text"`
			} `json:"comments"`
		}
		if err = c.azureWrite(ctx, "GET", endpoint+"?"+url.Values{"api-version": {commentVersion}, "$top": {"200"}}.Encode(), token, "application/json", nil, &list); err != nil {
			return err
		}
		for _, cm := range list.Comments {
			if strings.Contains(cm.Text, mark) {
				return nil
			}
		}
	}
	return c.azureWrite(ctx, "POST", endpoint+"?api-version="+commentVersion, token, "application/json", map[string]string{"text": commentHTML(text, mark)}, nil)
}

// OrderField is the field of the order of the backlog of the board of a triage: the one the
// process of the team declares (Microsoft.VSTS.Common.BacklogPriority in Scrum,
// Microsoft.VSTS.Common.StackRank in Agile and CMMI). The team is the first one the filter names;
// without one, the default team of the project.
func (c *Client) OrderField(ctx context.Context, p core.Product, token, filter string) (string, error) {
	base, project, err := CardBase(p)
	if err != nil {
		return "", err
	}
	queries, err := parseCardFilter(base, project, filter)
	if err != nil {
		return "", err
	}
	q := queries[0]
	for _, x := range queries {
		if x.team != "" {
			q = x
			break
		}
	}
	segments := []string{q.project}
	if q.team != "" {
		segments = append(segments, q.team)
	}
	var config struct {
		Fields struct {
			Types map[string]string `json:"typeFields"`
		} `json:"backlogFields"`
	}
	if err = c.azure(ctx, "GET", azurePath(base, append(segments, "_apis", "work", "backlogconfiguration")...)+"?api-version=7.1", token, nil, &config); err != nil {
		return "", fmt.Errorf("campo de ordem do backlog: %w", err)
	}
	field := config.Fields.Types["Order"]
	if !cardFieldName.MatchString(field) {
		return "", errors.New("o processo do time do quadro não informou o campo de ordem do backlog: informe-o no cadastro da triagem do produto")
	}
	return field, nil
}

// OrderCard writes value in the field of the order of the card. With expect, the card must still
// hold that value (the one the Praxis wrote before): if it holds another, a person moved the card,
// moved is true and nothing is written. found is the value the card held.
func (c *Client) OrderCard(ctx context.Context, p core.Product, token string, id int, field string, value float64, expect *float64) (revs CardRevs, found *float64, moved bool, err error) {
	base, _, err := CardBase(p)
	if err != nil {
		return revs, nil, false, err
	}
	if !cardFieldName.MatchString(field) {
		return revs, nil, false, fmt.Errorf("campo de ordem inválido: %s", field)
	}
	revs, err = c.updateCard(ctx, base, token, id, url.Values{"fields": {field}}, func(w workItem) ([]patchOp, error) {
		found, moved = nil, false
		if v, ok := w.Fields[field].(float64); ok {
			found = &v
		}
		if expect != nil && (found == nil || !core.SameOrder(*found, *expect)) {
			moved = true
			return nil, nil
		}
		if found != nil && core.SameOrder(*found, value) {
			return nil, nil
		}
		return []patchOp{{Op: "add", Path: "/fields/" + field, Value: value}}, nil
	})
	return revs, found, moved, err
}

// pullRequestID is the number of an Azure DevOps pull request, from its address
// (.../_git/repositório/pullrequest/N).
func pullRequestID(address string) (int, error) {
	u, err := url.Parse(address)
	if err == nil {
		segs := pathSegments(u)
		for i := len(segs) - 2; i >= 0; i-- {
			if strings.EqualFold(segs[i], "pullrequest") {
				if id, err := strconv.Atoi(segs[i+1]); err == nil && id > 0 {
					return id, nil
				}
			}
		}
	}
	return 0, fmt.Errorf("endereço de PR do Azure DevOps não reconhecido: %s", address)
}

// LinkPullRequest links the PR of a demand to the card it came from (a relation ArtifactLink of
// the work item, the one the card shows in its development section). The PR is in the repository
// of the product; the card may be in another project of the same organization. A card already
// linked to the PR is not written.
func (c *Client) LinkPullRequest(ctx context.Context, p core.Product, token string, card int, prURL string) error {
	base, project, err := CardBase(p)
	if err != nil {
		return err
	}
	id, err := pullRequestID(prURL)
	if err != nil {
		return err
	}
	repo := strings.Split(p.Repository, "/")[1]
	var pr struct {
		ArtifactID string `json:"artifactId"`
		Repository struct {
			ID      string `json:"id"`
			Project struct {
				ID string `json:"id"`
			} `json:"project"`
		} `json:"repository"`
	}
	if err = c.azureWrite(ctx, "GET", azurePath(base, project, "_apis", "git", "repositories", repo, "pullrequests", strconv.Itoa(id))+"?api-version=7.1", token, "application/json", nil, &pr); err != nil {
		return fmt.Errorf("PR %d: %w", id, err)
	}
	artifact := pr.ArtifactID
	if artifact == "" {
		if pr.Repository.ID == "" || pr.Repository.Project.ID == "" {
			return fmt.Errorf("o Azure DevOps não informou o repositório do PR %d", id)
		}
		artifact = "vstfs:///Git/PullRequestId/" + pr.Repository.Project.ID + "%2F" + pr.Repository.ID + "%2F" + strconv.Itoa(id)
	}
	_, err = c.updateCard(ctx, base, token, card, url.Values{"$expand": {"relations"}}, func(w workItem) ([]patchOp, error) {
		for _, r := range w.Relations {
			if r.Rel == "ArtifactLink" && strings.EqualFold(r.URL, artifact) {
				return nil, nil
			}
		}
		return []patchOp{{Op: "add", Path: "/relations/-", Value: map[string]any{"rel": "ArtifactLink", "url": artifact, "attributes": map[string]string{"name": "Pull Request"}}}}, nil
	})
	return err
}

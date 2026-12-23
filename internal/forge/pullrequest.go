package forge

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// The state of a pull request after it opens (decision 111), read with the credential of the
// product: the Praxis never merges, so it asks the provider whether a person completed or
// abandoned the PR/MR of a demand. Only reading.

// ErrPullRequestGone: the provider has no pull request at the address of the demand.
var ErrPullRequestGone = errors.New("o provedor não tem um PR/MR nesse endereço")

// pullRequestNumber is the number of a pull request from its address, after the segment that
// names it in each provider: .../pullrequest/N (Azure DevOps), .../pull/N (GitHub),
// .../merge_requests/N (GitLab).
func pullRequestNumber(address string, markers ...string) (int, error) {
	u, err := url.Parse(address)
	if err == nil {
		segs := pathSegments(u)
		for i := len(segs) - 2; i >= 0; i-- {
			for _, m := range markers {
				if strings.EqualFold(segs[i], m) {
					if id, err := strconv.Atoi(segs[i+1]); err == nil && id > 0 {
						return id, nil
					}
				}
			}
		}
	}
	return 0, fmt.Errorf("endereço de PR/MR não reconhecido: %s", address)
}

// prRead calls the provider on the path of the reading of a pull request and says what to check
// when the token or the address is the problem.
func (c *Client) prRead(ctx context.Context, endpoint, provider, token string, out any) error {
	err := c.request(ctx, "GET", endpoint, provider, token, nil, out)
	var refused *apiError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errRedirect) || errors.As(err, &refused) && (refused.status == 401 || refused.status == 403 || refused.status == 203):
		return fmt.Errorf("o provedor não aceitou o token do produto para ler o PR/MR: confira se ele está válido e tem leitura de código e de pull requests (%w)", err)
	case errors.As(err, &refused) && refused.status == 404:
		return fmt.Errorf("%w (%v)", ErrPullRequestGone, err)
	}
	return err
}

// PullRequestState asks the provider of p for the state of the pull request at address, the one
// the demand opened in the repository of p.
func (c *Client) PullRequestState(ctx context.Context, p core.Product, token, address string) (core.PullRequestState, error) {
	var out core.PullRequestState
	if token == "" {
		return out, errors.New("credencial Git/PR não cadastrada no produto")
	}
	base := strings.TrimRight(p.ForgeURL, "/")
	switch p.Provider {
	case "azure":
		parts := strings.Split(p.Repository, "/")
		if base == "" || len(parts) != 2 {
			return out, errors.New("repositório Azure inválido")
		}
		id, err := pullRequestNumber(address, "pullrequest")
		if err != nil {
			return out, err
		}
		var pr struct {
			Status   string `json:"status"`
			Closed   string `json:"closedDate"`
			ClosedBy struct {
				Name string `json:"displayName"`
			} `json:"closedBy"`
		}
		endpoint := azurePath(base, parts[0], "_apis", "git", "repositories", parts[1], "pullrequests", strconv.Itoa(id)) + "?api-version=7.1"
		if err := c.prRead(ctx, endpoint, p.Provider, token, &pr); err != nil {
			return out, err
		}
		switch strings.ToLower(pr.Status) {
		case "completed":
			out.State = core.PRMerged
		case "abandoned":
			out.State = core.PRClosed
		case "active", "notset":
			out.State = core.PROpen
		default:
			return out, fmt.Errorf("o Azure DevOps informou um estado de PR desconhecido: %q", cut(pr.Status, 40))
		}
		if out.State != core.PROpen {
			out.ClosedAt, out.ClosedBy = pr.Closed, pr.ClosedBy.Name
		}
		return out, nil
	case "github":
		if base == "" {
			base = "https://api.github.com"
		}
		parts := strings.Split(p.Repository, "/")
		if len(parts) != 2 {
			return out, errors.New("repositório GitHub inválido")
		}
		id, err := pullRequestNumber(address, "pull", "pulls")
		if err != nil {
			return out, err
		}
		var pr struct {
			State    string `json:"state"`
			Merged   bool   `json:"merged"`
			MergedAt string `json:"merged_at"`
			ClosedAt string `json:"closed_at"`
			MergedBy struct {
				Login string `json:"login"`
			} `json:"merged_by"`
		}
		endpoint := base + "/repos/" + url.PathEscape(parts[0]) + "/" + url.PathEscape(parts[1]) + "/pulls/" + strconv.Itoa(id)
		if err := c.prRead(ctx, endpoint, p.Provider, token, &pr); err != nil {
			return out, err
		}
		switch {
		case pr.Merged || pr.MergedAt != "":
			out.State, out.ClosedAt, out.ClosedBy = core.PRMerged, pr.MergedAt, pr.MergedBy.Login
		case strings.EqualFold(pr.State, "closed"):
			out.State, out.ClosedAt = core.PRClosed, pr.ClosedAt
		case strings.EqualFold(pr.State, "open"):
			out.State = core.PROpen
		default:
			return out, fmt.Errorf("o GitHub informou um estado de PR desconhecido: %q", cut(pr.State, 40))
		}
		return out, nil
	case "gitlab":
		if base == "" {
			base = "https://gitlab.com"
		}
		id, err := pullRequestNumber(address, "merge_requests")
		if err != nil {
			return out, err
		}
		type person struct {
			Name string `json:"name"`
		}
		var mr struct {
			State    string  `json:"state"`
			MergedAt string  `json:"merged_at"`
			ClosedAt string  `json:"closed_at"`
			MergedBy *person `json:"merged_by"`
			ClosedBy *person `json:"closed_by"`
		}
		endpoint := base + "/api/v4/projects/" + url.PathEscape(p.Repository) + "/merge_requests/" + strconv.Itoa(id)
		if err := c.prRead(ctx, endpoint, p.Provider, token, &mr); err != nil {
			return out, err
		}
		name := func(who *person) string {
			if who == nil {
				return ""
			}
			return who.Name
		}
		switch strings.ToLower(mr.State) {
		case "merged":
			out.State, out.ClosedAt, out.ClosedBy = core.PRMerged, mr.MergedAt, name(mr.MergedBy)
		case "closed":
			out.State, out.ClosedAt, out.ClosedBy = core.PRClosed, mr.ClosedAt, name(mr.ClosedBy)
		case "opened", "locked":
			// locked: the merge is in progress; it is still not merged.
			out.State = core.PROpen
		default:
			return out, fmt.Errorf("o GitLab informou um estado de MR desconhecido: %q", cut(mr.State, 40))
		}
		return out, nil
	}
	return out, errors.New("provedor não suportado")
}

package forge

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Publisher interface {
	Open(context.Context, core.Demand, []core.Run, string) (string, error)
}
type Client struct{ HTTP *http.Client }

func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errRedirect }}}
}

// errRedirect refuses to follow a provider that answers with another address (Azure DevOps
// does it to a sign-in page when it does not accept the token).
var errRedirect = errors.New("redirecionamento de API recusado")

// apiError is a provider's refusal, with its HTTP status.
type apiError struct {
	provider string
	status   int
	message  string
	// kind is the type of the error Azure DevOps names (typeName), never shown.
	kind string
}

func (e *apiError) Error() string {
	if e.message != "" {
		return fmt.Sprintf("API %s respondeu HTTP %d: %s", e.provider, e.status, e.message)
	}
	return fmt.Sprintf("API %s respondeu HTTP %d", e.provider, e.status)
}
func Validate(p core.Product) error {
	if p.ForgeURL != "" {
		u, err := url.Parse(p.ForgeURL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return errors.New("URL do provedor deve ser HTTPS, sem credenciais ou parâmetros")
		}
	}
	parts := strings.Split(p.Repository, "/")
	if p.Provider == "github" && len(parts) != 2 {
		return errors.New("GitHub: informe organização/repositório")
	}
	if p.Provider == "azure" && (p.ForgeURL == "" || len(parts) != 2) {
		return errors.New("Azure: URL https://dev.azure.com/organização e projeto/repositório")
	}
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || strings.ContainsAny(p, "?#\\\r\n") {
			return errors.New("identificador de repositório inválido")
		}
	}
	return nil
}
func (c *Client) request(ctx context.Context, method, endpoint, provider, token string, body any, out any) error {
	return c.send(ctx, method, endpoint, provider, token, "application/json", body, out)
}

// send is request with the content type of the body (the updates of work items are JSON Patch).
func (c *Client) send(ctx context.Context, method, endpoint, provider, token, contentType string, body any, out any) error {
	var data []byte
	var err error
	if body != nil {
		data, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	r, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(data))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", contentType)
	r.Header.Set("Accept", "application/json")
	switch provider {
	case "gitlab":
		r.Header.Set("PRIVATE-TOKEN", token)
	case "azure":
		r.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(":"+token)))
	default:
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	}
	resp, err := c.HTTP.Do(r)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	// Azure DevOps answers 203 with a sign-in page, not JSON, to a token it does not accept.
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || resp.StatusCode == http.StatusNonAuthoritativeInfo {
		// The provider's own message says what to fix (text too long, branch policy, permission).
		var failure struct {
			Message  string `json:"message"`
			TypeName string `json:"typeName"`
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		json.Unmarshal(raw, &failure)
		return &apiError{provider, resp.StatusCode, cut(failure.Message, 300), failure.TypeName}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(out)
}

// azureDescription is the longest pull request description Azure DevOps accepts.
const azureDescription = 4000

// autonomyRoom is what a limited description keeps, after the human check and the decisions taken
// without a person, for the description of the demand and the rest.
const autonomyRoom = 1200
const footer = "\n\nAprovação humana e merge devem ser feitos no provedor. Este sistema não executa merge automático."

// cut shortens text to at most max characters, on a line break when there is one near the end.
func cut(text string, max int) string {
	r := []rune(text)
	if len(r) <= max {
		return text
	}
	const mark = "\n[…]"
	short := string(r[:max-len([]rune(mark))])
	if i := strings.LastIndexByte(short, '\n'); i > len(short)*3/4 {
		short = short[:i]
	}
	return short + mark
}

// firstLine names a check command without carrying a whole script into the pull request.
func firstLine(command string) string {
	line, rest, _ := strings.Cut(strings.TrimSpace(command), "\n")
	line = strings.TrimSpace(line)
	if r := []rune(line); len(r) > 160 {
		return string(r[:160]) + "…"
	}
	if strings.TrimSpace(rest) != "" {
		return line + " …"
	}
	return line
}

// body is the text of the pull request; max > 0 shortens it to what the provider accepts,
// always keeping the closing notice.
func body(d core.Demand, runs []core.Run, max int) string {
	b := ""
	// The criteria accepted without verification come first: a cut never takes them out.
	if s := core.HumanCheckSection(d); s != "" {
		b = s + "\n"
	}
	// Then the decisions taken without a person (decision 95): also above any cut, masked. When the
	// provider limits the size and the two sections would leave little room for the rest, the
	// decisions go without the description of each problem (20/12/2026): what is cut first is the
	// end of the text (the runs, the book, the sources), never these two sections.
	if s := core.AutonomySection(d); s != "" {
		if max > 0 && len([]rune(b+s))+len([]rune(footer)) > max-autonomyRoom {
			s = core.AutonomySectionShort(d)
		}
		b += security.Redact(s) + "\n"
	}
	// The arbitrations of the findings (decision 98), with what each one decided.
	if s := core.ArbitrationSection(d); s != "" {
		b += security.Redact(s) + "\n"
	}
	// The answers and the premises of the contract of the analysis (decision 99).
	if s := core.ContractPRSection(d); s != "" {
		b += security.Redact(s) + "\n"
	}
	b += decisionApplicationsSection(d, runs)
	b += d.Description + "\n\nCritérios de aceite:\n" + d.Acceptance + "\n\nValidação independente\n\nCommit validado: " + d.CandidateSHA + "\nDestino verificado: " + d.TargetSHA + "\nDemanda: " + d.ID + "\n"
	b += "\nProveniência e escopo da entrega\n\n" + core.ScopeSummary(d)
	for _, r := range runs {
		if r.Status == "passed" && r.OutputSHA == d.CandidateSHA && (r.Stage == core.Testing || r.Stage == core.Review) {
			b += "\n- " + string(r.Stage) + " · " + r.Harness + " · agente " + r.AgentID
			if r.Report != nil {
				b += ": " + r.Report.Summary
			}
			if r.GateReuse != nil {
				b += "\n  - Verificações: " + r.GateReuse.Reason
			}
			for _, ch := range r.Checks {
				result := fmt.Sprint(ch.Passed)
				if ch.Skipped {
					result = "não se aplica aos arquivos alterados"
				}
				if ch.Waived {
					result = "FALHOU, dispensada por decisão humana (problema preexistente; veja abaixo)"
				}
				if len(ch.DecisionApplications) > 0 {
					result = "FALHOU, com decisão humana exata registrada; observação original preservada"
					if ch.EffectivePassed != nil && *ch.EffectivePassed {
						result += "; aceita no alcance das decisões abaixo"
					} else {
						result += "; ainda bloqueante"
					}
				}
				if line := core.BaselineLine(ch); line != "" {
					// Decision 96: the failure is older than the demand, observed on the commit of the target.
					result = "FALHOU, " + line + "; a observação original fica preservada"
				}
				if ch.Reused != nil && ch.Reused.Trigger != "" {
					result = commitReuse(ch, result)
				} else if ch.Reused != nil {
					result = "PASSOU por reuso da rodada completa; origem " + ch.Reused.RunID + ", commit " + ch.Reused.CandidateSHA + ", concluída em " + ch.Reused.FinishedAt
				} else if ch.Passed && !ch.Skipped && !ch.Waived && len(ch.DecisionApplications) == 0 {
					result = "PASSOU, executada nesta rodada"
				}
				b += "\n  - " + ch.Name + ": " + result + " (" + firstLine(ch.Command) + ")"
				b += caseResultsSection(ch.CaseResults, r.ID)
			}
			// What the tester and the reviewer saw that already existed before the demand
			// does not hold it; whoever merges decides whether it becomes another demand.
			if r.Report != nil {
				for _, f := range r.Report.Findings {
					if strings.HasPrefix(strings.TrimSpace(f), "[PREEXISTENTE]") {
						b += "\n  - " + firstLine(strings.TrimSpace(f))
					}
				}
			}
		}
	}
	b += convergenceSection(d)
	b += bookSection(d, runs)
	b += sourcesSection(d)
	b += linkSection(d)
	b += ruleSection(d, runs)
	b += preexistingSection(d)
	b += notesSection(d)
	if max > 0 {
		b = cut(b, max-len([]rune(footer)))
	}
	return b + footer
}

// sourcesSection records the sources the stages read, with the commit and the use of each one
// (decision 31): whoever merges knows which version of the other products was consulted, and
// which one the build of the gates needed, at which path.
func sourcesSection(d core.Demand) string {
	if len(d.Sources) == 0 {
		return ""
	}
	b := "\n\nFontes de consulta (somente leitura)\n"
	for _, s := range d.Sources {
		use := "consulta"
		if s.Build() {
			use = "compilação, em " + s.Path + " a partir da raiz do repositório, também nas verificações automáticas"
		}
		b += fmt.Sprintf("\n- %s (%s): %s, branch %s, commit %s; uso: %s", s.Slug, s.Name, s.RepoURL, s.Branch, s.Commit, use)
	}
	return b
}

// notesSection lists the guidance humans gave to the stages (decision 33): a guidance that
// accepted another kind of proof or waived a check is a human decision, and whoever merges
// sees it without opening the panel.
func notesSection(d core.Demand) string {
	if len(d.HumanNotes) == 0 {
		return ""
	}
	b := "\n\nOrientações humanas às etapas\n"
	for _, n := range d.HumanNotes {
		text := []rune(strings.Join(strings.Fields(n.Text), " "))
		if len(text) > 1500 {
			text = append(text[:1500], '…')
		}
		b += fmt.Sprintf("\n- %s, %s: %s", n.By, n.At, string(text))
	}
	return b
}

// preexistingSection lists the problems older than the demand that the analysis declared and
// what a human decided on each one (decision 35): an ignored one waived checks in this demand,
// and whoever merges sees which and why.
func preexistingSection(d core.Demand) string {
	if d.Preexisting == nil || len(d.Preexisting.Items) == 0 {
		return ""
	}
	b := "\n\nProblemas preexistentes (anteriores à demanda, decididos por um humano)\n"
	for _, it := range d.Preexisting.Items {
		problem := []rune(strings.Join(strings.Fields(it.Problem), " "))
		if len(problem) > 600 {
			problem = append(problem[:600], '…')
		}
		decision := core.PreexistingNames[it.Decision]
		if decision == "" {
			decision = "sem decisão"
		}
		b += fmt.Sprintf("\n- %s: %s", string(problem), decision)
		if it.Decision == core.PreexistingIgnore && len(it.Checks) > 0 {
			b += " (verificações citadas: " + strings.Join(it.Checks, ", ") + "; nomes declarados não dispensam casos novos)"
		}
		if len(it.DecisionIDs) > 0 {
			b += "; decisões delimitadas: " + strings.Join(it.DecisionIDs, ", ")
		} else if it.Decision == core.PreexistingIgnore {
			b += "; decisão histórica sem delimitação por caso"
		}
		if it.Decision == core.PreexistingResolve {
			if it.Resolution == nil {
				b += "; correção solicitada, ainda sem comprovação registrada"
			} else {
				b += fmt.Sprintf("; comprovação na execução %s, commit %s", it.Resolution.Evidence.RunID, it.Resolution.Evidence.CommitSHA)
			}
		}
		if it.By != "" {
			b += fmt.Sprintf(", por %s em %s", it.By, it.At)
		}
		if it.Text != "" {
			b += ": " + strings.Join(strings.Fields(it.Text), " ")
		}
		// The proof at the target commit (phase 2 of the coordinator), when one ended.
		if p := it.Proof; p != nil && !it.ProofOpen() {
			b += ". " + core.ProofText(p)
		}
	}
	return b
}

// AzureBody is the text of the pull request as Azure DevOps receives it, within its limit.
func AzureBody(d core.Demand, runs []core.Run) string { return body(d, runs, azureDescription) }

// Body is the text of the pull request as a provider without a size limit receives it.
func Body(d core.Demand, runs []core.Run) string { return body(d, runs, 0) }

// linkSection makes the PRs of linked demands cite each other (decision 31, phase 5): the PR of
// the demand of origin names the linked demand and its PR, whose commit it was validated with,
// or the human decision to go on without it; the PR of the linked demand, opened first, names
// the demand of origin. Merge and its order stay human.
func linkSection(d core.Demand) string {
	b := ""
	if o := d.LinkedFrom; o != nil {
		b += fmt.Sprintf("\n\nDemanda ligada\n\nEsta demanda foi criada a partir da demanda “%s” do produto %s (demanda %s), cuja análise declarou que o pedido dela exige esta mudança. O PR daquela demanda cita este e foi validado com este produto no commit deste PR. O merge e a ordem dos merges são decisão humana.", o.Title, o.ProductName, o.DemandID)
	}
	l := d.Link
	if l == nil {
		return b
	}
	b += fmt.Sprintf("\n\nMudança em outro produto\n\nA análise declarou que o pedido exige mudança no produto %s (@%s): %s.", l.ProductName, l.Source, l.Title)
	for _, u := range l.Undone {
		b += fmt.Sprintf("\n- Demanda ligada %s, criada por %s em %s, cancelada em %s.", u.DemandID, u.By, u.At, u.UndoneAt)
	}
	switch {
	case l.Decision == nil:
		b += "\n- Sem decisão humana registrada."
	case l.Decision.Action == core.LinkSkipped:
		b += fmt.Sprintf("\n- %s decidiu seguir sem a demanda ligada, em %s: %s", l.Decision.By, l.Decision.At, l.Decision.Text)
	default:
		b += fmt.Sprintf("\n- Demanda ligada %s, criada por %s em %s.", l.Decision.DemandID, l.Decision.By, l.Decision.At)
		if l.PRURL != "" {
			b += fmt.Sprintf("\n- PR da demanda ligada: %s (branch %s, commit %s). Este PR foi validado com o produto %s nesse commit, ainda não mesclado: confira os dois PRs juntos; o merge e a ordem dos merges são decisão humana.", l.PRURL, l.Branch, l.Commit, l.ProductName)
		}
	}
	return b
}

// later compares two core.Now() instants as times (RFC3339Nano drops trailing zeros).
func later(a, b string) bool {
	ta, errA := time.Parse(time.RFC3339Nano, a)
	tb, errB := time.Parse(time.RFC3339Nano, b)
	if errA != nil || errB != nil {
		return a > b
	}
	return ta.After(tb)
}

var ruleAnswers = map[string]string{core.RuleNo: "não muda", core.RuleYes: "muda", core.RuleUncertain: "dúvida"}
var stageLabels = map[core.Stage]string{core.Analysis: "análise de produto", core.Development: "desenvolvimento", core.Testing: "testes", core.Review: "homologação"}

// ruleSection gives whoever merges a bug the business rule opinions (analysis, developer's flag,
// review of this commit) and the human decisions on rule blocks, without opening the panel.
func ruleSection(d core.Demand, runs []core.Run) string {
	if d.Kind != core.Bug && len(d.RuleDecisions) == 0 {
		return ""
	}
	rule := func(r core.BusinessRule) string {
		return fmt.Sprintf("%s\n  - Regra atual: %s\n  - Origem: %s\n  - O que muda: %s", ruleAnswers[r.Changes], r.CurrentRule, r.Source, r.Change)
	}
	b := "\n\nRegra de negócio\n"
	if d.Kind == core.Bug {
		var analysis, review *core.Run
		for i, r := range runs {
			if r.Status != "passed" || r.Report == nil || r.Report.BusinessRule == nil {
				continue
			}
			if r.Stage == core.Analysis && (analysis == nil || later(r.StartedAt, analysis.StartedAt)) {
				analysis = &runs[i]
			}
			if r.Stage == core.Review && r.OutputSHA == d.CandidateSHA && (review == nil || later(r.StartedAt, review.StartedAt)) {
				review = &runs[i]
			}
		}
		b += "\n- Análise de produto: "
		if analysis != nil {
			b += rule(*analysis.Report.BusinessRule)
		} else {
			b += "sem declaração."
		}
		if d.RuleFlag != nil {
			b += "\n- Bandeira do desenvolvimento: " + rule(d.RuleFlag.BusinessRule)
		}
		b += "\n- Homologação deste commit: "
		if review != nil {
			b += rule(*review.Report.BusinessRule)
		} else {
			b += "sem declaração."
		}
	}
	for _, r := range d.RuleDecisions {
		switch r.Action {
		case core.RuleAccepted:
			b += fmt.Sprintf("\n- Aceite humano: %s, em %s, bloqueio na %s: %s", r.By, r.At, stageLabels[r.Stage], rule(r.Rule))
		case core.RuleConverted:
			kept := ""
			if r.Stage == core.Review {
				kept = map[bool]string{true: ", mantendo as alterações", false: ", recomeçando do zero"}[r.Keep]
			}
			b += fmt.Sprintf("\n- Convertida em melhoria por %s, em %s, bloqueio na %s%s: %s", r.By, r.At, stageLabels[r.Stage], kept, rule(r.Rule))
		}
		if r.Text != "" {
			b += "\n  - Texto de " + r.By + ": " + r.Text
		}
	}
	return b
}

// prTitle is the title of the pull request: the one of the demand, marked when a criterion was
// accepted without verification (core.HumanCheck).
func prTitle(d core.Demand) string {
	if core.HumanCheck(d) {
		return core.HumanCheckTitle + d.Title
	}
	return d.Title
}

// draftRefused reports a GitHub refusal of a draft pull request (a repository whose plan has none):
// the pull request is then opened as a normal one, with the mark in the title.
func draftRefused(err error) bool {
	var a *apiError
	return errors.As(err, &a) && a.status == http.StatusUnprocessableEntity && strings.Contains(strings.ToLower(a.message), "draft")
}

// Open opens the pull request of a demand (or finds the one already open for its branch). A demand
// with a criterion accepted without verification opens it as a draft where the provider has one
// (GitHub draft, Azure DevOps isDraft, GitLab "Draft:" in the title) and always with the mark in
// the title and the section "Não verificado pela plataforma" at the top of the text.
func (c *Client) Open(ctx context.Context, d core.Demand, runs []core.Run, token string) (string, error) {
	if token == "" {
		return "", errors.New("credencial Git/PR não cadastrada no produto")
	}
	if d.CandidateSHA == "" || d.CandidateSHA != d.TestedSHA || d.CandidateSHA != d.ReviewedSHA {
		return "", errors.New("commit sem aceite independente")
	}
	p := d.Product
	base := strings.TrimRight(p.ForgeURL, "/")
	q := url.Values{}
	var endpoint string
	var payload any
	switch p.Provider {
	case "github":
		if base == "" {
			base = "https://api.github.com"
		}
		parts := strings.Split(p.Repository, "/")
		if len(parts) != 2 {
			return "", errors.New("repositório GitHub inválido")
		}
		endpoint = base + "/repos/" + url.PathEscape(parts[0]) + "/" + url.PathEscape(parts[1]) + "/pulls"
		q.Set("state", "all")
		q.Set("head", parts[0]+":"+d.Branch)
		q.Set("base", p.TargetBranch)
		var existing []struct {
			URL string `json:"html_url"`
		}
		if err := c.request(ctx, "GET", endpoint+"?"+q.Encode(), p.Provider, token, nil, &existing); err != nil {
			return "", err
		}
		if len(existing) > 0 {
			return existing[0].URL, nil
		}
		draft := core.HumanCheck(d)
		payload := map[string]any{"title": prTitle(d), "body": body(d, runs, 0), "head": d.Branch, "base": p.TargetBranch, "draft": draft}
		var result struct {
			URL string `json:"html_url"`
		}
		err := c.request(ctx, "POST", endpoint, p.Provider, token, payload, &result)
		if err != nil && draft && draftRefused(err) {
			payload["draft"] = false
			err = c.request(ctx, "POST", endpoint, p.Provider, token, payload, &result)
		}
		if err != nil {
			return "", err
		}
		if result.URL == "" {
			return "", errors.New("API não retornou URL do PR")
		}
		return result.URL, nil
	case "gitlab":
		if base == "" {
			base = "https://gitlab.com"
		}
		endpoint = base + "/api/v4/projects/" + url.PathEscape(p.Repository) + "/merge_requests"
		q.Set("scope", "all")
		q.Set("state", "all")
		q.Set("source_branch", d.Branch)
		q.Set("target_branch", p.TargetBranch)
		var existing []struct {
			URL string `json:"web_url"`
		}
		if err := c.request(ctx, "GET", endpoint+"?"+q.Encode(), p.Provider, token, nil, &existing); err != nil {
			return "", err
		}
		if len(existing) > 0 {
			return existing[0].URL, nil
		}
		title := prTitle(d)
		if core.HumanCheck(d) {
			// GitLab marks a merge request as a draft by the prefix of its title.
			title = "Draft: " + title
		}
		payload = map[string]any{"title": title, "description": body(d, runs, 0), "source_branch": d.Branch, "target_branch": p.TargetBranch, "remove_source_branch": true}
		var result struct {
			URL string `json:"web_url"`
		}
		if err := c.request(ctx, "POST", endpoint, p.Provider, token, payload, &result); err != nil {
			return "", err
		}
		if result.URL == "" {
			return "", errors.New("API não retornou URL do MR")
		}
		return result.URL, nil
	case "azure":
		parts := strings.Split(p.Repository, "/")
		if len(parts) != 2 {
			return "", errors.New("repositório Azure inválido")
		}
		endpoint = base + "/" + url.PathEscape(parts[0]) + "/_apis/git/repositories/" + url.PathEscape(parts[1]) + "/pullrequests"
		q.Set("api-version", "7.1")
		q.Set("searchCriteria.status", "all")
		q.Set("searchCriteria.sourceRefName", "refs/heads/"+d.Branch)
		q.Set("searchCriteria.targetRefName", "refs/heads/"+p.TargetBranch)
		type PR struct {
			ID    int `json:"pullRequestId"`
			Links struct {
				Web struct {
					Href string `json:"href"`
				} `json:"web"`
			} `json:"_links"`
		}
		web := func(pull PR) string {
			if pull.Links.Web.Href != "" {
				return pull.Links.Web.Href
			}
			return fmt.Sprintf("%s/%s/_git/%s/pullrequest/%d", base, url.PathEscape(parts[0]), url.PathEscape(parts[1]), pull.ID)
		}
		var existing struct {
			Value []PR `json:"value"`
		}
		if err := c.request(ctx, "GET", endpoint+"?"+q.Encode(), p.Provider, token, nil, &existing); err != nil {
			return "", err
		}
		if len(existing.Value) > 0 {
			return web(existing.Value[0]), nil
		}
		payload = map[string]any{"title": prTitle(d), "description": body(d, runs, azureDescription), "sourceRefName": "refs/heads/" + d.Branch, "targetRefName": "refs/heads/" + p.TargetBranch, "isDraft": core.HumanCheck(d)}
		var result PR
		if err := c.request(ctx, "POST", endpoint+"?api-version=7.1", p.Provider, token, payload, &result); err != nil {
			return "", err
		}
		if result.ID == 0 {
			return "", errors.New("API não retornou ID do PR")
		}
		return web(result), nil
	}
	return "", errors.New("provedor não suportado")
}

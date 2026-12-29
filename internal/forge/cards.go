package forge

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// Cards of Azure DevOps Boards, read with the credential of the product (the same token that
// pushes and opens the PR; it also needs the permission to read work items). Only reading: no
// route here changes a card. The filter is typed by a person, so every address in it must be
// inside the organization registered in the product: the token never goes anywhere else.

const (
	// CardLimit is the most cards one listing returns, the most recently changed first.
	CardLimit = 200
	// CardImportLimit is the most cards read in full for one import.
	CardImportLimit = 50
)

// Card is a work item as the import needs it. Description and Acceptance are plain text and
// come only from CardDetails.
type Card struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	Type        string `json:"type"`
	State       string `json:"state"`
	Project     string `json:"project"`
	URL         string `json:"url"`
	Description string `json:"description,omitempty"`
	Acceptance  string `json:"acceptance,omitempty"`
	// Rev is the revision of the card: it grows with every change made to it.
	Rev int `json:"rev,omitempty"`
	// Fields are the other fields asked of CardDetails, by reference name, as text; a field the
	// card does not have is absent.
	Fields map[string]string `json:"fields,omitempty"`
	// Tags are the tags of the card (System.Tags), in the order the provider gives them.
	Tags []string `json:"tags,omitempty"`
	// Images are the images placed in the texts of the card that are attachments of its
	// organization, in the order of the marks "[imagem N]" of Description and Acceptance
	// (cardfiles.go). They come only from CardDetails and never leave in an answer.
	Images []CardFile `json:"-"`
}

// CardList is the answer of a listing; Truncated says there were more than CardLimit.
type CardList struct {
	Cards     []Card
	Truncated bool
}

// CardFilterError is a filter the person has to fix (HTTP 400 in the API).
type CardFilterError struct{ msg string }

func (e *CardFilterError) Error() string { return e.msg }
func badFilter(format string, a ...any) error {
	return &CardFilterError{fmt.Sprintf(format, a...)}
}

// ErrCardsUnsupported: the product is not in a provider whose cards can be read.
var ErrCardsUnsupported = errors.New("a importação de cards só existe para produtos do Azure DevOps")

// CardBase is the address of the organization and the project of the repository of an Azure
// product: where its cards are looked for when the filter says nothing else.
func CardBase(p core.Product) (base, project string, err error) {
	parts := strings.Split(p.Repository, "/")
	base = strings.TrimRight(p.ForgeURL, "/")
	if p.Provider != "azure" {
		return "", "", ErrCardsUnsupported
	}
	if base == "" || len(parts) != 2 || parts[0] == "" {
		return "", "", errors.New("cadastro do produto sem a URL da organização ou sem projeto/repositório do Azure DevOps")
	}
	return base, parts[0], nil
}

// cardQuery is one line of the filter.
type cardQuery struct {
	project string
	ids     []int       // cards named one by one
	team    string      // board or backlog of a team
	backlog string      // level of the backlog of the team (Backlog items, Features...); empty: every type
	saved   string      // ID of a saved query
	fields  []cardField // field = value conditions
}
type cardField struct {
	name   string
	values []string
}

var (
	cardFieldName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*(\.[A-Za-z0-9_]+)+$`)
	cardIDLine    = regexp.MustCompile(`^[#\d\s,;]+$`)
	cardGUID      = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
)

const cardFilterHelp = "Use o endereço de um quadro (.../_boards/board/t/Time/Backlog items), de um backlog (.../_backlogs/backlog/Time/Backlog items), de uma consulta salva (.../_queries/query/ID), de um card (.../_workitems/edit/123), do projeto, ou só os números dos cards. Campos filtram pelo endereço: ?System.State=New"

// CheckCardFilter says whether filter is one the cards of p can be listed with, without calling
// the provider.
func CheckCardFilter(p core.Product, filter string) error {
	base, project, err := CardBase(p)
	if err != nil {
		return err
	}
	_, err = parseCardFilter(base, project, filter)
	return err
}

// parseCardFilter reads the filter: one address or one list of card numbers per line. Empty
// means every card of the project of the product.
func parseCardFilter(base, project, filter string) ([]cardQuery, error) {
	var out []cardQuery
	for _, line := range strings.Split(filter, "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		q, err := parseCardLine(base, project, line)
		if err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	if len(out) == 0 {
		out = []cardQuery{{project: project}}
	}
	if len(out) > 20 {
		return nil, badFilter("filtro com mais de 20 linhas")
	}
	return out, nil
}

func parseCardLine(base, project, line string) (cardQuery, error) {
	q := cardQuery{project: project}
	if cardIDLine.MatchString(line) {
		for _, n := range strings.FieldsFunc(line, func(r rune) bool { return r < '0' || r > '9' }) {
			id, err := strconv.Atoi(n)
			if err != nil || id <= 0 {
				return q, badFilter("número de card inválido: %s", n)
			}
			q.ids = append(q.ids, id)
		}
		if len(q.ids) == 0 || len(q.ids) > CardLimit {
			return q, badFilter("informe de 1 a %d números de card por linha", CardLimit)
		}
		return q, nil
	}
	b, err := url.Parse(base)
	if err != nil {
		return q, err
	}
	u, err := url.Parse(line)
	if err != nil || u.Host == "" {
		return q, badFilter("filtro não reconhecido. %s", cardFilterHelp)
	}
	// The token of the product only goes to the organization registered in it.
	inside := u.Scheme == b.Scheme && strings.EqualFold(u.Host, b.Host) && u.User == nil
	segs, bsegs := pathSegments(u), pathSegments(b)
	if segs == nil || len(segs) < len(bsegs) {
		inside = false
	}
	for i := 0; inside && i < len(bsegs); i++ {
		inside = strings.EqualFold(segs[i], bsegs[i])
	}
	if !inside {
		return q, badFilter("o filtro precisa ser um endereço de %s, a organização cadastrada no produto", base)
	}
	rest := segs[len(bsegs):]
	if len(rest) == 0 {
		return q, badFilter("o endereço do filtro não diz o projeto. %s", cardFilterHelp)
	}
	q.project, rest = rest[0], rest[1:]
	switch {
	case len(rest) == 0:
	case len(rest) == 3 && rest[0] == "_workitems" && rest[1] == "edit":
		id, err := strconv.Atoi(rest[2])
		if err != nil || id <= 0 {
			return q, badFilter("número de card inválido: %s", rest[2])
		}
		q.ids = []int{id}
	case (len(rest) == 4 || len(rest) == 5) && rest[0] == "_boards" && rest[1] == "board" && rest[2] == "t":
		q.team = rest[3]
		if len(rest) == 5 {
			q.backlog = rest[4]
		}
	case (len(rest) == 3 || len(rest) == 4) && rest[0] == "_backlogs" && rest[1] == "backlog":
		q.team = rest[2]
		if len(rest) == 4 {
			q.backlog = rest[3]
		}
	case len(rest) == 3 && rest[0] == "_queries" && (rest[1] == "query" || rest[1] == "query-edit") && cardGUID.MatchString(rest[2]):
		q.saved = rest[2]
	default:
		return q, badFilter("endereço de filtro não reconhecido. %s", cardFilterHelp)
	}
	for _, name := range []string{q.project, q.team, q.backlog} {
		if name == "." || name == ".." || len(name) > 256 || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == 0x7f }) {
			return q, badFilter("nome inválido no endereço do filtro")
		}
	}
	params := u.Query()
	names := make([]string, 0, len(params))
	for name := range params {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		var values []string
		for _, raw := range params[name] {
			for _, v := range strings.Split(raw, ",") {
				if v = strings.TrimSpace(v); v != "" {
					values = append(values, v)
				}
			}
		}
		switch {
		case strings.EqualFold(name, "workitem"):
			// The address of a card opened over a board: only that card.
			for _, v := range values {
				id, err := strconv.Atoi(v)
				if err != nil || id <= 0 {
					return q, badFilter("número de card inválido: %s", v)
				}
				q.ids = append(q.ids, id)
			}
		case cardFieldName.MatchString(name):
			if len(values) == 0 || len(values) > 50 {
				return q, badFilter("informe de 1 a 50 valores para o campo %s", name)
			}
			for _, v := range values {
				if len(v) > 200 || strings.ContainsFunc(v, func(r rune) bool { return r < ' ' || r == 0x7f }) {
					return q, badFilter("valor inválido para o campo %s", name)
				}
			}
			q.fields = append(q.fields, cardField{name, values})
		default:
			return q, badFilter("parâmetro de filtro não reconhecido: %s. Campos usam o nome de referência do Azure DevOps, como System.State=New", name)
		}
	}
	if len(q.fields) > 0 && (len(q.ids) > 0 || q.saved != "") {
		return q, badFilter("filtro por campo não se combina com o endereço de um card ou de uma consulta salva")
	}
	if len(q.fields) > 20 {
		return q, badFilter("filtro com mais de 20 campos")
	}
	return q, nil
}

// pathSegments are the decoded, non-empty segments of the path of u; nil when one cannot be decoded.
func pathSegments(u *url.URL) []string {
	out := []string{}
	for _, s := range strings.Split(u.EscapedPath(), "/") {
		if s == "" {
			continue
		}
		v, err := url.PathUnescape(s)
		if err != nil || strings.ContainsAny(v, "/\\") {
			return nil
		}
		out = append(out, v)
	}
	return out
}

// wiqlString is a WIQL string literal.
func wiqlString(v string) string { return "'" + strings.ReplaceAll(v, "'", "''") + "'" }

func wiqlIn(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = wiqlString(v)
	}
	return "(" + strings.Join(quoted, ", ") + ")"
}

// azure calls the Azure DevOps API and says what to check when the token is the problem.
func (c *Client) azure(ctx context.Context, method, endpoint, token string, body, out any) error {
	err := c.request(ctx, method, endpoint, "azure", token, body, out)
	var refused *apiError
	if errors.Is(err, errRedirect) || errors.As(err, &refused) && (refused.status == 401 || refused.status == 203) {
		return fmt.Errorf("o Azure DevOps não aceitou o token do produto: confira se ele está válido e tem a permissão de leitura de Work Items (%w)", err)
	}
	return err
}

func azurePath(base string, segments ...string) string {
	for _, s := range segments {
		base += "/" + url.PathEscape(s)
	}
	return base
}

// Cards lists the cards the filter selects, without the long texts, at most CardLimit.
func (c *Client) Cards(ctx context.Context, p core.Product, token, filter string) (CardList, error) {
	var list CardList
	base, project, err := CardBase(p)
	if err != nil {
		return list, err
	}
	queries, err := parseCardFilter(base, project, filter)
	if err != nil {
		return list, err
	}
	seen := map[int]bool{}
	var ids []int
	for _, q := range queries {
		found, err := c.cardIDs(ctx, base, token, q)
		if err != nil {
			return list, err
		}
		for _, id := range found {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	if len(ids) > CardLimit {
		ids, list.Truncated = ids[:CardLimit], true
	}
	cards, err := c.readCards(ctx, base, token, ids, false, nil)
	if err != nil {
		return list, err
	}
	list.Cards = []Card{}
	for _, id := range ids {
		if card, ok := cards[id]; ok {
			list.Cards = append(list.Cards, card)
		}
	}
	return list, nil
}

// CardDetails reads the given cards in full (texts included) and, of each, the fields named in
// fields (reference names, as Custom.Alcance). A card the token does not reach, or that does not
// exist, is left out of the result.
func (c *Client) CardDetails(ctx context.Context, p core.Product, token string, ids []int, fields ...string) (map[int]Card, error) {
	base, _, err := CardBase(p)
	if err != nil {
		return nil, err
	}
	if len(ids) > CardImportLimit {
		return nil, fmt.Errorf("no máximo %d cards por vez", CardImportLimit)
	}
	return c.readCards(ctx, base, token, ids, true, fields)
}

// cardIDs answers the IDs one line of the filter selects, at most CardLimit+1.
func (c *Client) cardIDs(ctx context.Context, base, token string, q cardQuery) ([]int, error) {
	if len(q.ids) > 0 {
		return q.ids, nil
	}
	var result struct {
		WorkItems []struct {
			ID int `json:"id"`
		} `json:"workItems"`
		// A saved query of links answers pairs; the cards are the targets.
		Relations []struct {
			Target *struct {
				ID int `json:"id"`
			} `json:"target"`
		} `json:"workItemRelations"`
	}
	top := url.Values{"api-version": {"7.1"}, "$top": {strconv.Itoa(CardLimit + 1)}}.Encode()
	if q.saved != "" {
		if err := c.azure(ctx, "GET", azurePath(base, q.project, "_apis", "wit", "wiql", q.saved)+"?"+top, token, nil, &result); err != nil {
			return nil, err
		}
	} else {
		where := []string{"[System.TeamProject] = @project"}
		if q.team != "" {
			team, err := c.teamConditions(ctx, base, token, q)
			if err != nil {
				return nil, err
			}
			where = append(where, team...)
		}
		for _, f := range q.fields {
			where = append(where, "["+f.name+"] IN "+wiqlIn(f.values))
		}
		query := "SELECT [System.Id] FROM WorkItems WHERE " + strings.Join(where, " AND ") + " ORDER BY [System.ChangedDate] DESC"
		if err := c.azure(ctx, "POST", azurePath(base, q.project, "_apis", "wit", "wiql")+"?"+top, token, map[string]string{"query": query}, &result); err != nil {
			return nil, err
		}
	}
	ids := []int{}
	for _, w := range result.WorkItems {
		ids = append(ids, w.ID)
	}
	for _, r := range result.Relations {
		if r.Target != nil {
			ids = append(ids, r.Target.ID)
		}
	}
	if len(ids) > CardLimit+1 {
		ids = ids[:CardLimit+1]
	}
	return ids, nil
}

// teamConditions are the WIQL conditions of the board of a team: the areas of the team and,
// with a backlog level, the work item types of that level.
func (c *Client) teamConditions(ctx context.Context, base, token string, q cardQuery) ([]string, error) {
	var areas struct {
		Field struct {
			Name string `json:"referenceName"`
		} `json:"field"`
		Default string `json:"defaultValue"`
		Values  []struct {
			Value    string `json:"value"`
			Children bool   `json:"includeChildren"`
		} `json:"values"`
	}
	if err := c.azure(ctx, "GET", azurePath(base, q.project, q.team, "_apis", "work", "teamsettings", "teamfieldvalues")+"?api-version=7.1", token, nil, &areas); err != nil {
		return nil, fmt.Errorf("time %s: %w", q.team, err)
	}
	field := areas.Field.Name
	if !cardFieldName.MatchString(field) {
		field = "System.AreaPath"
	}
	var out, anyOf []string
	for _, v := range areas.Values {
		if v.Value == "" {
			continue
		}
		op := " = "
		if v.Children && field == "System.AreaPath" {
			op = " UNDER "
		}
		anyOf = append(anyOf, "["+field+"]"+op+wiqlString(v.Value))
	}
	if len(anyOf) == 0 && areas.Default != "" {
		anyOf = []string{"[" + field + "] = " + wiqlString(areas.Default)}
	}
	if len(anyOf) > 0 {
		out = append(out, "("+strings.Join(anyOf, " OR ")+")")
	}
	if q.backlog == "" {
		return out, nil
	}
	type level struct {
		Name  string `json:"name"`
		Types []struct {
			Name string `json:"name"`
		} `json:"workItemTypes"`
	}
	var config struct {
		Portfolio   []level `json:"portfolioBacklogs"`
		Requirement level   `json:"requirementBacklog"`
		Task        level   `json:"taskBacklog"`
		Bugs        string  `json:"bugsBehavior"`
		BugTypes    level   `json:"bugWorkItems"`
	}
	if err := c.azure(ctx, "GET", azurePath(base, q.project, q.team, "_apis", "work", "backlogconfiguration")+"?api-version=7.1", token, nil, &config); err != nil {
		return nil, fmt.Errorf("backlog do time %s: %w", q.team, err)
	}
	// Bugs follow the level the team works them at.
	levels := append([]level{config.Requirement, config.Task}, config.Portfolio...)
	bugsAt := map[string]int{"asRequirements": 0, "asTasks": 1}
	var names, types []string
	for i, l := range levels {
		if l.Name == "" {
			continue
		}
		names = append(names, l.Name)
		if !strings.EqualFold(l.Name, q.backlog) {
			continue
		}
		for _, t := range l.Types {
			types = append(types, t.Name)
		}
		if at, ok := bugsAt[config.Bugs]; ok && at == i {
			for _, t := range config.BugTypes.Types {
				types = append(types, t.Name)
			}
		}
	}
	if len(types) == 0 {
		return nil, badFilter("o time %s não tem o backlog %q; os que ele tem: %s", q.team, q.backlog, strings.Join(names, ", "))
	}
	return append(out, "[System.WorkItemType] IN "+wiqlIn(types)), nil
}

// cardListFields are what a listing shows: fields every process has.
var cardListFields = []string{"System.Id", "System.Title", "System.WorkItemType", "System.State", "System.TeamProject", "System.Tags"}

// cardTags are the tags of a card as System.Tags holds them: one text, the tags separated by
// semicolons. A card without tags gives none.
func cardTags(raw string) []string {
	var out []string
	for _, t := range strings.Split(raw, ";") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// readCards reads work items by ID. With full, every field comes (the texts are in fields that
// depend on the process of the project) and the cards are read a few at a time; extra names the
// fields kept in Card.Fields.
func (c *Client) readCards(ctx context.Context, base, token string, ids []int, full bool, extra []string) (map[int]Card, error) {
	out := map[int]Card{}
	size := 200
	if full {
		size = 10
	}
	for start := 0; start < len(ids); start += size {
		chunk := ids[start:min(start+size, len(ids))]
		body := map[string]any{"ids": chunk, "errorPolicy": "Omit"}
		if !full {
			body["fields"] = cardListFields
		}
		var result struct {
			Value []*struct {
				ID     int            `json:"id"`
				Rev    int            `json:"rev"`
				Fields map[string]any `json:"fields"`
			} `json:"value"`
		}
		if err := c.azure(ctx, "POST", base+"/_apis/wit/workitemsbatch?api-version=7.1", token, body, &result); err != nil {
			return nil, err
		}
		for _, w := range result.Value {
			if w == nil || w.ID == 0 {
				continue
			}
			text := func(name string) string { s, _ := w.Fields[name].(string); return s }
			// The texts of the request are the ones people wrote: the block the Praxis writes when it
			// refines the card (refine.go) is not part of it.
			request := func(name string) string { return StripRefinement(text(name)) }
			card := Card{ID: w.ID, Title: strings.TrimSpace(text("System.Title")), Type: text("System.WorkItemType"), State: text("System.State"), Project: text("System.TeamProject"), Rev: w.Rev, Tags: cardTags(text("System.Tags"))}
			card.URL = azurePath(base, card.Project, "_workitems", "edit", strconv.Itoa(card.ID))
			if full {
				// The images of the texts that the import can bring are numbered across the fields.
				images := cardImages{base: base}
				parts := []string{}
				for _, part := range [][2]string{{"", "System.Description"}, {"Passos para reproduzir:\n", "Microsoft.VSTS.TCM.ReproSteps"}, {"Informações do sistema:\n", "Microsoft.VSTS.TCM.SystemInfo"}} {
					if t := richText(request(part[1]), images.mark); t != "" {
						parts = append(parts, part[0]+t)
					}
				}
				card.Description = strings.Join(parts, "\n\n")
				card.Acceptance = richText(request(FieldAcceptance), images.mark)
				card.Images = images.files
				for _, name := range extra {
					if v, ok := fieldText(w.Fields[name]); ok {
						if card.Fields == nil {
							card.Fields = map[string]string{}
						}
						card.Fields[name] = v
					}
				}
			}
			out[w.ID] = card
		}
	}
	return out, nil
}

// fieldText is the value of a field of a card as text: a text as it is (without HTML), a number
// without trailing zeros, a boolean. Other kinds (identities, nothing) are not values.
func fieldText(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		t := plainText(x)
		return t, t != ""
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(x), true
	}
	return "", false
}

var (
	htmlTag   = regexp.MustCompile(`(?i)</?(div|p|br|span|ul|ol|li|table|tr|td|b|i|u|strong|em|a|img|h[1-6]|pre|code|font|blockquote)\b[^>]*>`)
	htmlHref  = regexp.MustCompile(`(?i)\bhref\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	htmlSpace = regexp.MustCompile(`[ \t\r\n\x{00a0}]+`)
	textBlank = regexp.MustCompile(`\n{3,}`)
)

// htmlBreaks are the tags that start a new line in the text.
var htmlBreaks = map[string]bool{"p": true, "div": true, "br": true, "tr": true, "ul": true, "ol": true, "table": true, "blockquote": true, "pre": true, "hr": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true}

// plainText turns the rich text of a card (HTML) into the plain text of a request: line breaks
// and list items stay, links keep their address, images become the mark "[imagem]".
// Text that is not HTML (Markdown fields) goes as it is.
func plainText(s string) string { return richText(s, nil) }

// richText is plainText with the mark of each image chosen by image, which receives the inside
// of the tag (nil: every image is "[imagem]").
func richText(s string, image func(tag string) string) string {
	if !htmlTag.MatchString(s) {
		return strings.TrimSpace(s)
	}
	var b strings.Builder
	href, linkAt := "", 0
	write := func(text string) { b.WriteString(htmlSpace.ReplaceAllString(html.UnescapeString(text), " ")) }
	for len(s) > 0 {
		i := strings.IndexByte(s, '<')
		if i < 0 {
			write(s)
			break
		}
		write(s[:i])
		s = s[i:]
		if strings.HasPrefix(s, "<!--") {
			end := strings.Index(s, "-->")
			if end < 0 {
				break
			}
			s = s[end+3:]
			continue
		}
		end := strings.IndexByte(s, '>')
		if end < 0 || len(s) < 2 || !(s[1] == '/' || s[1] == '!' || s[1] >= 'a' && s[1] <= 'z' || s[1] >= 'A' && s[1] <= 'Z') {
			b.WriteByte('<') // a lone "<" of the text
			s = s[1:]
			continue
		}
		tag := s[1:end]
		s = s[end+1:]
		closing := strings.HasPrefix(tag, "/")
		name := strings.ToLower(strings.TrimLeft(tag, "/"))
		if cutAt := strings.IndexFunc(name, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') }); cutAt >= 0 {
			name = name[:cutAt]
		}
		switch {
		case (name == "script" || name == "style") && !closing:
			// The content is not text of the card.
			if stop := strings.Index(strings.ToLower(s), "</"+name); stop >= 0 {
				s = s[stop:]
			} else {
				s = ""
			}
		case name == "li" && !closing:
			b.WriteString("\n- ")
		case name == "td" || name == "th":
			if closing {
				b.WriteString(" ")
			}
		case name == "img":
			if image != nil {
				b.WriteString(image(tag))
			} else {
				b.WriteString("[imagem]")
			}
		case name == "a" && !closing:
			href, linkAt = "", b.Len()
			if m := htmlHref.FindStringSubmatch(tag); m != nil {
				href = html.UnescapeString(m[1] + m[2])
			}
		case name == "a":
			if (strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://")) && linkAt <= b.Len() && !strings.Contains(b.String()[linkAt:], href) {
				b.WriteString(" (" + href + ")")
			}
			href = ""
		case htmlBreaks[name]:
			b.WriteString("\n")
		}
	}
	lines := strings.Split(b.String(), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSpace(line)
	}
	return strings.TrimSpace(textBlank.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

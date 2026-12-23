package forge

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// The board of a team of Azure DevOps Boards and the move of a card to one of its columns
// (decision 112), with the credential of the product. A card is in the board of a team when its
// area is one of the areas of the team; inside the board, its column is a field of the board itself
// (WEF_..._Kanban.Column: System.BoardColumn only reads) and every column holds the cards of one
// workflow state per work item type. So moving a card to a column of a board may write three
// things: the area, when the card is in the board of another team; the state the column maps for
// the type of the card; and the column. The field of the column belongs to the board, so a card
// that comes from another board receives the area and the state first and the column in the write
// after it, when the card already is in the board. Every update tests the revision it read, as the
// other writes do, and is read again afterwards: the move is only confirmed by a reading that
// finds the card in the place.

// boardHelp says what the address of a board is.
const boardHelp = "Use o endereço do quadro de um time, como o navegador mostra: https://dev.azure.com/organização/projeto/_boards/board/t/Time/Backlog items"

// boardFieldName is the reference name of a field of a board (WEF_<id>_Kanban.Column) or of the
// field of the areas of the teams.
var boardFieldName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$`)

// moveRounds is how many times a move is written before the Praxis gives up confirming it: the
// area and the state of a card that comes from another board, its column, and one more of each.
const moveRounds = 4

// BoardColumn is a column of a board: its name, its type (incoming, inProgress, outgoing),
// whether it is split in doing and done, and the workflow state it holds for each work item type.
type BoardColumn struct {
	Name   string            `json:"name"`
	Type   string            `json:"type,omitempty"`
	Split  bool              `json:"split,omitempty"`
	States map[string]string `json:"states,omitempty"`
}

// CardMoved is what a move did: the state the card has in the column, the area it received when it
// was in the board of another team, and whether anything was written (a card already in the place
// is only read).
type CardMoved struct {
	State string
	Area  string
	Wrote bool
}

// board is a board as a move needs it.
type board struct {
	project, team, name string
	columns             []BoardColumn
	columnField         string
	doneField           string
}

// parseBoard reads the address of the board of a team, inside the organization of the product.
func parseBoard(base, project, address string) (cardQuery, error) {
	address = strings.TrimSpace(address)
	if address == "" || cardIDLine.MatchString(address) {
		return cardQuery{}, badFilter("endereço de quadro não reconhecido. %s", boardHelp)
	}
	q, err := parseCardLine(base, project, address)
	if err != nil {
		var bad *CardFilterError
		if errors.As(err, &bad) && strings.Contains(bad.msg, "organização cadastrada") {
			return q, badFilter("o quadro precisa ser um endereço de %s, a organização cadastrada no produto", base)
		}
		return q, badFilter("endereço de quadro não reconhecido. %s", boardHelp)
	}
	if q.team == "" || q.backlog == "" || len(q.ids) > 0 || len(q.fields) > 0 || q.saved != "" {
		return q, badFilter("o endereço não é o do quadro de um time, ou traz filtros. %s", boardHelp)
	}
	return q, nil
}

// CheckBoard says whether address is the address of a board the cards of p can be moved to,
// without calling the provider.
func CheckBoard(p core.Product, address string) error {
	base, project, err := CardBase(p)
	if err != nil {
		return err
	}
	_, err = parseBoard(base, project, address)
	return err
}

// BoardName names a board in an event or a message: "Time / Backlog items"; the address itself when
// it cannot be read.
func BoardName(p core.Product, address string) string {
	base, project, err := CardBase(p)
	if err == nil {
		if q, err := parseBoard(base, project, address); err == nil {
			return q.team + " / " + q.backlog
		}
	}
	return address
}

// readBoard reads the board of an address: its columns and the fields that place a card in them.
func (c *Client) readBoard(ctx context.Context, base, token string, q cardQuery) (board, error) {
	b := board{project: q.project, team: q.team, name: q.backlog}
	var raw struct {
		Columns []struct {
			Name   string            `json:"name"`
			Type   string            `json:"columnType"`
			Split  bool              `json:"isSplit"`
			States map[string]string `json:"stateMappings"`
		} `json:"columns"`
		Fields struct {
			Column struct {
				Name string `json:"referenceName"`
			} `json:"columnField"`
			Done struct {
				Name string `json:"referenceName"`
			} `json:"doneField"`
		} `json:"fields"`
	}
	if err := c.azure(ctx, "GET", azurePath(base, q.project, q.team, "_apis", "work", "boards", q.backlog)+"?api-version=7.1", token, nil, &raw); err != nil {
		var refused *apiError
		if errors.As(err, &refused) && refused.status == 404 {
			return b, fmt.Errorf("o Azure DevOps não tem o quadro %s do time %s no projeto %s: confira o endereço do quadro (%w)", q.backlog, q.team, q.project, err)
		}
		return b, fmt.Errorf("quadro %s do time %s: %w", q.backlog, q.team, err)
	}
	for _, col := range raw.Columns {
		if strings.TrimSpace(col.Name) != "" {
			b.columns = append(b.columns, BoardColumn{Name: col.Name, Type: col.Type, Split: col.Split, States: col.States})
		}
	}
	if len(b.columns) == 0 {
		return b, fmt.Errorf("o Azure DevOps não informou as colunas do quadro %s do time %s", q.backlog, q.team)
	}
	b.columnField, b.doneField = raw.Fields.Column.Name, raw.Fields.Done.Name
	if !boardFieldName.MatchString(b.columnField) {
		return b, fmt.Errorf("o Azure DevOps não informou o campo da coluna do quadro %s do time %s", q.backlog, q.team)
	}
	if !boardFieldName.MatchString(b.doneField) {
		b.doneField = ""
	}
	return b, nil
}

// column finds a column of the board by its name, whatever the case.
func (b board) column(name string) (BoardColumn, bool) {
	for _, col := range b.columns {
		if strings.EqualFold(strings.TrimSpace(col.Name), strings.TrimSpace(name)) {
			return col, true
		}
	}
	return BoardColumn{}, false
}

func (b board) columnNames() string {
	names := make([]string, len(b.columns))
	for i, col := range b.columns {
		names[i] = col.Name
	}
	return strings.Join(names, ", ")
}

// BoardColumns lists the columns of the board at address, in the order of the board.
func (c *Client) BoardColumns(ctx context.Context, p core.Product, token, address string) ([]BoardColumn, error) {
	base, project, err := CardBase(p)
	if err != nil {
		return nil, err
	}
	q, err := parseBoard(base, project, address)
	if err != nil {
		return nil, err
	}
	b, err := c.readBoard(ctx, base, token, q)
	return b.columns, err
}

// teamAreas are the areas of a team: the field that holds them, the area a card receives when it
// enters the board, and the test of a value against them.
type teamAreas struct {
	field    string
	fallback string
	values   []struct {
		Value    string `json:"value"`
		Children bool   `json:"includeChildren"`
	}
}

func (a teamAreas) has(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return false
	}
	for _, v := range a.values {
		own := strings.ToLower(strings.TrimSpace(v.Value))
		if own == "" {
			continue
		}
		if value == own || (v.Children && strings.HasPrefix(value, own+`\`)) {
			return true
		}
	}
	return len(a.values) == 0 && strings.EqualFold(value, strings.TrimSpace(a.fallback))
}

func (c *Client) readTeamAreas(ctx context.Context, base, token string, q cardQuery) (teamAreas, error) {
	var raw struct {
		Field struct {
			Name string `json:"referenceName"`
		} `json:"field"`
		Default string `json:"defaultValue"`
		Values  []struct {
			Value    string `json:"value"`
			Children bool   `json:"includeChildren"`
		} `json:"values"`
	}
	if err := c.azure(ctx, "GET", azurePath(base, q.project, q.team, "_apis", "work", "teamsettings", "teamfieldvalues")+"?api-version=7.1", token, nil, &raw); err != nil {
		return teamAreas{}, fmt.Errorf("áreas do time %s: %w", q.team, err)
	}
	a := teamAreas{field: raw.Field.Name, fallback: raw.Default, values: raw.Values}
	if !boardFieldName.MatchString(a.field) {
		a.field = "System.AreaPath"
	}
	return a, nil
}

// stateFor is the workflow state the column holds for a work item type, whatever the case of the name.
func stateFor(col BoardColumn, kind string) (string, bool) {
	for name, state := range col.States {
		if strings.EqualFold(name, kind) && state != "" {
			return state, true
		}
	}
	return "", false
}

// MoveCard puts the card in the column of the board at address: in the area of the team of the
// board when it is in none of its areas, in the workflow state the column holds for the type of the
// card, and in the column. A card already there is only read. The move is confirmed by a reading
// that finds nothing left to write; a card the provider does not keep in the place after
// moveRounds writes is an error, tried again later.
func (c *Client) MoveCard(ctx context.Context, p core.Product, token string, id int, address, column string) (CardRevs, CardMoved, error) {
	var revs CardRevs
	var moved CardMoved
	base, project, err := CardBase(p)
	if err != nil {
		return revs, moved, err
	}
	q, err := parseBoard(base, project, address)
	if err != nil {
		return revs, moved, err
	}
	b, err := c.readBoard(ctx, base, token, q)
	if err != nil {
		return revs, moved, err
	}
	col, ok := b.column(column)
	if !ok {
		return revs, moved, fmt.Errorf("o quadro %s do time %s não tem a coluna %q; as que ele tem: %s. Corrija a movimentação do card no cadastro do produto", b.name, b.team, column, b.columnNames())
	}
	areas, err := c.readTeamAreas(ctx, base, token, q)
	if err != nil {
		return revs, moved, err
	}
	add := func(field string, value any) patchOp {
		return patchOp{Op: "add", Path: "/fields/" + field, Value: value}
	}
	for round := 1; ; round++ {
		wrote := false
		r, err := c.updateCard(ctx, base, token, id, nil, func(w workItem) ([]patchOp, error) {
			kind, _ := w.Fields["System.WorkItemType"].(string)
			state, ok := stateFor(col, kind)
			if !ok {
				kinds := make([]string, 0, len(col.States))
				for name := range col.States {
					kinds = append(kinds, name)
				}
				sort.Strings(kinds)
				return nil, fmt.Errorf("o quadro %s do time %s não mostra cards do tipo %q, o do card %d (tipos da coluna %s: %s): escolha no cadastro do produto o quadro do nível desse tipo", b.name, b.team, kind, id, col.Name, strings.Join(kinds, ", "))
			}
			moved.State = state
			var ops []patchOp
			entering := false
			if current, _ := w.Fields[areas.field].(string); !areas.has(current) {
				if areas.fallback == "" {
					return nil, fmt.Errorf("o card %d não está numa área do time %s e o time não tem área padrão no Azure DevOps: sem ela o card não entra no quadro", id, b.team)
				}
				ops = append(ops, add(areas.field, areas.fallback))
				moved.Area = areas.fallback
				entering = true
			}
			if current, _ := w.Fields["System.State"].(string); !strings.EqualFold(current, state) {
				ops = append(ops, add("System.State", state))
			}
			// The column is a field of this board: a card that is entering the board has it only
			// after its area is saved, so the column goes in the write after this one.
			if !entering {
				if current, _ := w.Fields[b.columnField].(string); !strings.EqualFold(current, col.Name) {
					ops = append(ops, add(b.columnField, col.Name))
				}
				// A card that enters a split column enters its "doing" half.
				if done, _ := w.Fields[b.doneField].(bool); col.Split && b.doneField != "" && done {
					ops = append(ops, add(b.doneField, false))
				}
			}
			wrote = len(ops) > 0
			return ops, nil
		})
		if round == 1 {
			revs.Read = r.Read
		}
		revs.Wrote = r.Wrote
		if err != nil {
			return revs, moved, err
		}
		if !wrote {
			return revs, moved, nil
		}
		moved.Wrote = true
		if round == moveRounds {
			return revs, moved, fmt.Errorf("o Azure DevOps aceitou a escrita, mas o card %d não ficou na coluna %s do quadro %s do time %s: confira as regras do quadro e do tipo do card", id, col.Name, b.name, b.team)
		}
	}
}

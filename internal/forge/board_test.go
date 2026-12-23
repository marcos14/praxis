package forge

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

const (
	kanbanColumn = "WEF_0A1B2C3D4E5F60718293A4B5C6D7E8F9_Kanban.Column"
	kanbanDone   = "WEF_0A1B2C3D4E5F60718293A4B5C6D7E8F9_Kanban.Column.Done"
	// The board of the team Fabrica: the first column holds the new cards, "Fazendo" is split in
	// doing and done, and two columns hold the same state.
	fabricaBoard = `{"id":"b1","name":"Backlog items","columns":[
		{"id":"c1","name":"Novo","columnType":"incoming","stateMappings":{"Product Backlog Item":"New","Bug":"New"}},
		{"id":"c2","name":"Em análise","columnType":"inProgress","isSplit":false,"stateMappings":{"Product Backlog Item":"Approved","Bug":"Approved"}},
		{"id":"c3","name":"Fazendo","columnType":"inProgress","isSplit":true,"stateMappings":{"Product Backlog Item":"Committed","Bug":"Committed"}},
		{"id":"c4","name":"Testando","columnType":"inProgress","isSplit":false,"stateMappings":{"Product Backlog Item":"Committed","Bug":"Committed"}},
		{"id":"c5","name":"Concluído","columnType":"outgoing","stateMappings":{"Product Backlog Item":"Done","Bug":"Done"}}],
		"fields":{"columnField":{"referenceName":"` + kanbanColumn + `"},"rowField":{"referenceName":"WEF_0A1B2C3D4E5F60718293A4B5C6D7E8F9_Kanban.Lane"},"doneField":{"referenceName":"` + kanbanDone + `"}}}`
	fabricaAreas = `{"field":{"referenceName":"System.AreaPath"},"defaultValue":"Loja\\Fabrica","values":[{"value":"Loja\\Fabrica","includeChildren":true}]}`
)

func boardFixture(t *testing.T) (*Client, *writableAzure, core.Product, string) {
	azure := &writableAzure{t: t, items: map[int]*boardItem{
		// In the board of the team, in its first column.
		201: {rev: 4, fields: map[string]any{"System.WorkItemType": "Product Backlog Item", "System.State": "New", "System.AreaPath": `Loja\Fabrica\Web`, kanbanColumn: "Novo"}},
		// In the board of another team.
		202: {rev: 2, fields: map[string]any{"System.WorkItemType": "Bug", "System.State": "New", "System.AreaPath": `Loja\Produto`}},
		// A type the board does not show.
		203: {rev: 1, fields: map[string]any{"System.WorkItemType": "Epic", "System.State": "New", "System.AreaPath": `Loja\Fabrica`}},
	}, boards: map[string]string{"Loja/Fabrica/Backlog items": fabricaBoard}, areas: map[string]string{"Loja/Fabrica": fabricaAreas}}
	server := httptest.NewServer(azure)
	t.Cleanup(server.Close)
	p := core.Product{Provider: "azure", ForgeURL: server.URL + "/acme", Repository: "Loja/api"}
	return New(), azure, p, server.URL + "/acme/Loja/_boards/board/t/Fabrica/Backlog%20items"
}

// The address of a board is the one of the board of a team, inside the organization of the
// product, without filters: the token of the product never goes anywhere else.
func TestCheckBoard(t *testing.T) {
	p := core.Product{Provider: "azure", ForgeURL: "https://dev.azure.com/acme", Repository: "Loja/api"}
	for _, ok := range []string{
		"https://dev.azure.com/acme/Loja/_boards/board/t/Fabrica/Backlog%20items",
		" https://dev.azure.com/acme/Outro%20Projeto/_boards/board/t/Time%20A/Stories ",
		"https://dev.azure.com/acme/Loja/_backlogs/backlog/Fabrica/Backlog%20items",
	} {
		if err := CheckBoard(p, ok); err != nil {
			t.Fatal(ok, err)
		}
	}
	for address, want := range map[string]string{
		"":        "não reconhecido",
		"1234":    "não reconhecido",
		"Fabrica": "não reconhecido",
		"https://dev.azure.com/outra/Loja/_boards/board/t/Fabrica/Backlog%20items":                 "organização cadastrada",
		"https://exemplo.test/acme/Loja/_boards/board/t/Fabrica/Backlog%20items":                   "organização cadastrada",
		"https://dev.azure.com/acme/Loja":                                                          "quadro de um time",
		"https://dev.azure.com/acme/Loja/_boards/board/t/Fabrica":                                  "quadro de um time",
		"https://dev.azure.com/acme/Loja/_workitems/edit/12":                                       "quadro de um time",
		"https://dev.azure.com/acme/Loja/_boards/board/t/Fabrica/Backlog%20items?System.State=New": "traz filtros",
		"https://dev.azure.com/acme/Loja/_boards/board/t/Fabrica/Backlog%20items?workitem=12":      "traz filtros",
	} {
		err := CheckBoard(p, address)
		var filter *CardFilterError
		if err == nil || !errors.As(err, &filter) || !strings.Contains(err.Error(), want) {
			t.Fatal(address, err)
		}
	}
	if err := CheckBoard(core.Product{Provider: "github", Repository: "acme/loja"}, "https://dev.azure.com/acme/Loja/_boards/board/t/Fabrica/Backlog%20items"); !errors.Is(err, ErrCardsUnsupported) {
		t.Fatal(err)
	}
	if got := BoardName(p, "https://dev.azure.com/acme/Loja/_boards/board/t/Fabrica/Backlog%20items"); got != "Fabrica / Backlog items" {
		t.Fatal(got)
	}
	if got := BoardName(p, "qualquer coisa"); got != "qualquer coisa" {
		t.Fatal(got)
	}
}

func TestBoardColumns(t *testing.T) {
	c, azure, p, address := boardFixture(t)
	columns, err := c.BoardColumns(context.Background(), p, "pat-do-produto", address)
	if err != nil || len(columns) != 5 || columns[0].Name != "Novo" || columns[0].Type != "incoming" || !columns[2].Split || columns[4].States["Bug"] != "Done" {
		t.Fatal(columns, err)
	}
	if got := azure.paths[len(azure.paths)-1]; got != "GET /acme/Loja/Fabrica/_apis/work/boards/Backlog items" {
		t.Fatal(got)
	}
	_, err = c.BoardColumns(context.Background(), p, "pat-do-produto", strings.Replace(address, "Backlog%20items", "Features", 1))
	if err == nil || !strings.Contains(err.Error(), "não tem o quadro Features do time Fabrica") {
		t.Fatal(err)
	}
}

// A card of the board goes to a column of another state: the state the column holds for its type
// and the column are written together, with the test of the revision, and a reading confirms it.
// A card already in the place is only read.
func TestMoveCardWritesStateAndColumn(t *testing.T) {
	c, azure, p, address := boardFixture(t)
	ctx := context.Background()
	revs, moved, err := c.MoveCard(ctx, p, "pat-do-produto", 201, address, "em análise")
	item := azure.items[201]
	if err != nil || !moved.Wrote || moved.State != "Approved" || moved.Area != "" || revs.Read != 4 || revs.Wrote != 5 {
		t.Fatal(revs, moved, err)
	}
	if item.fields["System.State"] != "Approved" || item.fields[kanbanColumn] != "Em análise" || item.fields["System.AreaPath"] != `Loja\Fabrica\Web` || item.rev != 5 {
		t.Fatal(item.fields, item.rev)
	}
	patches := 0
	for _, path := range azure.paths {
		if strings.HasPrefix(path, "PATCH ") {
			patches++
		}
	}
	if patches != 1 {
		t.Fatal("one write, then one reading that confirms it:", azure.paths)
	}
	// Again: nothing to write.
	revs, moved, err = c.MoveCard(ctx, p, "pat-do-produto", 201, address, "Em análise")
	if err != nil || moved.Wrote || moved.State != "Approved" || revs.Read != revs.Wrote || item.rev != 5 {
		t.Fatal(revs, moved, err)
	}
	// Two columns of the same state: only the column changes. A split column receives the card in
	// its "doing" half.
	item.fields[kanbanDone] = true
	if _, moved, err = c.MoveCard(ctx, p, "pat-do-produto", 201, address, "Fazendo"); err != nil || moved.State != "Committed" || item.fields[kanbanColumn] != "Fazendo" || item.fields[kanbanDone] != false {
		t.Fatal(moved, err, item.fields)
	}
	if _, moved, err = c.MoveCard(ctx, p, "pat-do-produto", 201, address, "Testando"); err != nil || !moved.Wrote || item.fields["System.State"] != "Committed" || item.fields[kanbanColumn] != "Testando" {
		t.Fatal(moved, err, item.fields)
	}
}

// A card in the board of another team is brought to the board: it receives the default area of
// the team and the state first, and the column, which is a field of the board it has just entered,
// in the write after it. A board that already puts the card in the column when it enters needs no
// second write.
func TestMoveCardBringsTheCardToTheBoardOfTheTeam(t *testing.T) {
	c, azure, p, address := boardFixture(t)
	writes := []string{}
	azure.afterPatch = func(i *boardItem) {
		writes = append(writes, fmt.Sprint(i.fields["System.AreaPath"], " | ", i.fields["System.State"], " | ", i.fields[kanbanColumn]))
	}
	_, moved, err := c.MoveCard(context.Background(), p, "pat-do-produto", 202, address, "Concluído")
	item := azure.items[202]
	if err != nil || !moved.Wrote || moved.Area != `Loja\Fabrica` || moved.State != "Done" {
		t.Fatal(moved, err)
	}
	if item.fields["System.AreaPath"] != `Loja\Fabrica` || item.fields["System.State"] != "Done" || item.fields[kanbanColumn] != "Concluído" {
		t.Fatal(item.fields)
	}
	if len(writes) != 2 || writes[0] != `Loja\Fabrica | Done | <nil>` || writes[1] != `Loja\Fabrica | Done | Concluído` {
		t.Fatal(writes)
	}
	// The provider places the card that enters the board in the column of its state.
	azure.items[202] = &boardItem{rev: 2, fields: map[string]any{"System.WorkItemType": "Bug", "System.State": "New", "System.AreaPath": `Loja\Produto`}}
	writes = nil
	azure.afterPatch = func(i *boardItem) {
		i.fields[kanbanColumn] = "Concluído"
		writes = append(writes, fmt.Sprint(i.fields["System.State"]))
	}
	if _, moved, err = c.MoveCard(context.Background(), p, "pat-do-produto", 202, address, "Concluído"); err != nil || !moved.Wrote || len(writes) != 1 || azure.items[202].fields[kanbanColumn] != "Concluído" {
		t.Fatal(moved, err, writes)
	}
}

// What a person has to fix is said in words: a column the board does not have (with the ones it
// has), a type of card the board does not show, a board that does not exist. Nothing is written.
func TestMoveCardRefusals(t *testing.T) {
	c, azure, p, address := boardFixture(t)
	ctx := context.Background()
	_, _, err := c.MoveCard(ctx, p, "pat-do-produto", 201, address, "Homologando")
	if err == nil || !strings.Contains(err.Error(), `não tem a coluna "Homologando"`) || !strings.Contains(err.Error(), "Novo, Em análise, Fazendo, Testando, Concluído") {
		t.Fatal(err)
	}
	_, _, err = c.MoveCard(ctx, p, "pat-do-produto", 203, address, "Fazendo")
	if err == nil || !strings.Contains(err.Error(), `não mostra cards do tipo "Epic"`) || !strings.Contains(err.Error(), "Bug, Product Backlog Item") {
		t.Fatal(err)
	}
	_, _, err = c.MoveCard(ctx, p, "pat-do-produto", 201, strings.Replace(address, "Fabrica", "Sumiu", 1), "Fazendo")
	if err == nil || !strings.Contains(err.Error(), "não tem o quadro") {
		t.Fatal(err)
	}
	if _, _, err = c.MoveCard(ctx, p, "pat-do-produto", 201, "https://exemplo.test/x", "Fazendo"); err == nil {
		t.Fatal("an address outside the organization")
	}
	if _, _, err = c.MoveCard(ctx, p, "pat-do-produto", 999, address, "Fazendo"); err == nil {
		t.Fatal("a card that does not exist")
	}
	for _, path := range azure.paths {
		if strings.HasPrefix(path, "PATCH ") {
			t.Fatal("nothing is written on a refusal:", path)
		}
	}
	// A token without the permission to write says so.
	azure.deny = 403
	if _, _, err = c.MoveCard(ctx, p, "pat-do-produto", 201, address, "Fazendo"); !errors.Is(err, ErrNoWritePermission) {
		t.Fatal(err)
	}
}

// A card someone changes between the read and the write is read again; a card the provider does
// not keep in the column (a rule of the board puts it back) is an error after a few writes, never
// a move confirmed.
func TestMoveCardConflictAndNotKept(t *testing.T) {
	c, azure, p, address := boardFixture(t)
	ctx := context.Background()
	azure.beforePatch = func(i *boardItem) { i.fields["System.Title"] = "Outro título" }
	_, moved, err := c.MoveCard(ctx, p, "pat-do-produto", 201, address, "Fazendo")
	if err != nil || !moved.Wrote || azure.items[201].fields[kanbanColumn] != "Fazendo" || azure.items[201].fields["System.Title"] != "Outro título" {
		t.Fatal(moved, err, azure.items[201].fields)
	}
	azure.afterPatch = func(i *boardItem) { i.fields[kanbanColumn] = "Novo" }
	_, _, err = c.MoveCard(ctx, p, "pat-do-produto", 201, address, "Concluído")
	if err == nil || !strings.Contains(err.Error(), "não ficou na coluna Concluído") {
		t.Fatal(err)
	}
	patches := 0
	for _, path := range azure.paths {
		if strings.HasPrefix(path, "PATCH ") {
			patches++
		}
	}
	// One refused by the revision and one written in the first move, then moveRounds in the second.
	if patches != 2+moveRounds {
		t.Fatal(patches, azure.paths)
	}
}

// A team without a default area cannot receive a card from another board.
func TestMoveCardNeedsAnAreaOfTheTeam(t *testing.T) {
	c, azure, p, address := boardFixture(t)
	azure.areas["Loja/Fabrica"] = `{"field":{"referenceName":"System.AreaPath"},"defaultValue":"","values":[{"value":"Loja\\Fabrica","includeChildren":false}]}`
	_, _, err := c.MoveCard(context.Background(), p, "pat-do-produto", 202, address, "Fazendo")
	if err == nil || !strings.Contains(err.Error(), "não tem área padrão") {
		t.Fatal(err)
	}
	// Without the children, a card in a child area is not in the board either.
	azure.areas["Loja/Fabrica"] = fabricaAreas
	azure.areas["Loja/Fabrica"] = strings.Replace(fabricaAreas, `"includeChildren":true`, `"includeChildren":false`, 1)
	if _, moved, err := c.MoveCard(context.Background(), p, "pat-do-produto", 201, address, "Fazendo"); err != nil || moved.Area != `Loja\Fabrica` {
		t.Fatal(moved, err)
	}
}

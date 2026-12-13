package notify

import (
	"context"
	"strings"
	"testing"
)

func TestPushRoomReviewGroupsReachPendingInbox(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		name := "reviews"
		if mixed {
			name = "mixed"
		}
		t.Run(name, func(t *testing.T) {
			f := newPushFixture(t)
			ctx := context.Background()
			if _, err := f.p.Push(ctx, question("first", "Produto", "")); err != nil {
				t.Fatal(err)
			}
			f.at(t, 1)
			first := question("review1", "Produto", "")
			first.URL, first.Body = "/#/rooms/room1", "Conteúdo privado que não deve entrar no resumo."
			second := question("review2", "Produto", "")
			if !mixed {
				second.URL = "/#/rooms/room2"
			}
			for _, m := range []Message{first, second} {
				if n, err := f.p.Push(ctx, m); n != 0 || err != nil {
					t.Fatal("not queued", n, err)
				}
			}
			f.at(t, 11)
			f.p.Flush(ctx)
			n, _ := f.shown(t, 1)
			if n.URL != "/#/sua-vez" || n.Tag != "praxis-group" || n.Act != "" || len(n.Actions) != 1 || strings.Contains(n.Body, "Conteúdo privado") || !strings.Contains(n.Body, "revisão") {
				t.Fatal("review group lost its accessible destination", n)
			}
			if f.records["review1/ana"] != 1 || f.records["review2/ana"] != 1 {
				t.Fatal("delivery tracking was lost", f.records)
			}
		})
	}
}

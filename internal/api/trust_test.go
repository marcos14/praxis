package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The level of trust of a product: who manages the coordinator changes any; the owner and the backup,
// only theirs; anyone else is refused before the product is even looked up. Turning full trust on asks
// confirm; ceilings out of range are refused; a save of the product keeps the level and the ceilings; a
// product saved before the levels reads as "Com autorização"; every change is an event with who.
func TestTrustLevelOfAProduct(t *testing.T) {
	ts, s := apiFixture(t)
	addRole(t, s, "conduz", core.PermDemandsOperate, core.PermDemandsDecide)
	ana, anaC := namedUser(t, ts, "Ana", "ana@exemplo.test", "conduz")
	bruno, brunoC := namedUser(t, ts, "Bruno", "bruno@exemplo.test", "conduz")
	_, carlaC := namedUser(t, ts, "Carla", "carla@exemplo.test", "conduz")
	mine := core.Product{ID: core.ID(), Name: "Produto A", RepoURL: "https://git.exemplo.test/a.git", BaseBranch: "main", TargetBranch: "main", MaxIterations: 3, Enabled: true, Owner: ana.ID, OwnerBackup: bruno.ID}
	other := core.Product{ID: core.ID(), Name: "Produto B", RepoURL: "https://git.exemplo.test/b.git", BaseBranch: "main", TargetBranch: "main", MaxIterations: 3, Enabled: true}
	s.Put("product", mine.ID, mine)
	s.Put("product", other.ID, other)
	path := func(p core.Product) string { return "/products/" + p.ID + "/trust" }

	// Saved before the levels: Com autorização, the default ceilings, nobody set it.
	code, body := req(t, ts, "GET", "/coordinator/trust", "admin", "", nil)
	var list struct {
		Products  []trustProductView `json:"products"`
		Bounds    []core.TrustBound  `json:"bounds"`
		FullNever []string           `json:"full_never"`
	}
	if json.Unmarshal([]byte(body), &list); code != 200 || len(list.Products) != 2 || len(list.Bounds) != 5 || len(list.FullNever) == 0 {
		t.Fatal(code, body)
	}
	for _, p := range list.Products {
		if p.Level != core.TrustAuthorized || p.LevelName != "Com autorização" || p.Ceilings != core.DefaultTrustCeilings || p.SavedCeilings || p.SetBy != "" {
			t.Fatalf("%+v", p)
		}
	}
	// The owner sees only theirs; who answers for nothing is refused.
	code, body = call(t, ts, "GET", "/coordinator/trust", "", anaC, "")
	if json.Unmarshal([]byte(body), &list); code != 200 || len(list.Products) != 1 || list.Products[0].ID != mine.ID || !list.Products[0].CanChange {
		t.Fatal(code, body)
	}
	if code, body = call(t, ts, "GET", "/coordinator/trust", "", carlaC, ""); code != 403 {
		t.Fatal(code, body)
	}

	// Carla answers for nothing: 403, even on a product that does not exist. Ana not on Produto B.
	for _, p := range []string{path(mine), path(other), "/products/nao-existe/trust"} {
		if code, body = call(t, ts, "PUT", p, "", carlaC, `{"level":"observe"}`); code != 403 {
			t.Fatal(p, code, body)
		}
	}
	if code, body = call(t, ts, "PUT", path(other), "", anaC, `{"level":"observe"}`); code != 403 {
		t.Fatal(code, body)
	}
	// Full trust asks confirm; an unknown level and a ceiling out of range are refused.
	if code, body = call(t, ts, "PUT", path(mine), "", anaC, `{"level":"full"}`); code != 400 || !strings.Contains(body, "confirme") {
		t.Fatal(code, body)
	}
	if code, body = call(t, ts, "PUT", path(mine), "", anaC, `{"level":"total","confirm":true}`); code != 400 {
		t.Fatal(code, body)
	}
	if code, body = call(t, ts, "PUT", path(mine), "", anaC, `{"level":"full","confirm":true,"ceilings":{"cycles":2,"actions":8,"hours":12,"routes_per_day":10,"actions_per_day":50}}`); code != 400 || !strings.Contains(body, "ciclos por demanda") {
		t.Fatal(code, body)
	}
	var p core.Product
	if s.Get("product", mine.ID, &p); p.Trust != nil || p.TrustCeilings != nil {
		t.Fatalf("a refused change was saved: %+v %+v", p.Trust, p.TrustCeilings)
	}
	// The owner turns it on, with ceilings of its own.
	code, body = call(t, ts, "PUT", path(mine), "", anaC, `{"level":"full","confirm":true,"ceilings":{"cycles":5,"actions":4,"hours":6,"routes_per_day":0,"actions_per_day":20}}`)
	if code != 200 {
		t.Fatal(code, body)
	}
	s.Get("product", mine.ID, &p)
	if p.TrustLevel() != core.TrustFull || p.Trust.SetBy != "Ana" || p.Trust.SetByID != ana.ID || p.Trust.SetAt == "" || p.Trust.Previous != core.TrustAuthorized ||
		p.Ceilings() != (core.TrustCeilings{Cycles: 5, Actions: 4, Hours: 6, RoutesPerDay: 0, ActionsPerDay: 20}) {
		t.Fatalf("%+v %+v", p.Trust, p.TrustCeilings)
	}
	// The backup changes it too; the ceilings stay when not sent.
	if code, body = call(t, ts, "PUT", path(mine), "", brunoC, `{"level":"observe"}`); code != 200 {
		t.Fatal(code, body)
	}
	s.Get("product", mine.ID, &p)
	if p.TrustLevel() != core.TrustObserve || p.Trust.SetBy != "Bruno" || p.Trust.Previous != core.TrustFull || p.Ceilings().Actions != 4 {
		t.Fatalf("%+v %+v", p.Trust, p.TrustCeilings)
	}
	// Who manages, any product.
	if code, body = req(t, ts, "PUT", path(other), "admin", `{"level":"full","confirm":true}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	// A save of the product keeps the level and the ceilings, even if the client sends others.
	edit := map[string]any{"name": "Produto A", "repo_url": mine.RepoURL, "base_branch": "main", "target_branch": "main", "max_iterations": 3, "enabled": true, "provider": "github", "repository": "org/a",
		"checks": []core.Check{{Name: "unit", Kind: "unit", Command: "npm test"}},
		"trust":  map[string]any{"level": "full", "set_by": "Alguém"}, "trust_ceilings": map[string]int{"cycles": 12, "actions": 20, "hours": 48, "routes_per_day": 50, "actions_per_day": 200}}
	if code, body = req(t, ts, "PUT", "/products/"+mine.ID, "admin", core.JSON(edit), nil); code != 200 {
		t.Fatal(code, body)
	}
	s.Get("product", mine.ID, &p)
	if p.TrustLevel() != core.TrustObserve || p.Trust.SetBy != "Bruno" || p.Ceilings().Actions != 4 {
		t.Fatalf("the save changed the level: %+v %+v", p.Trust, p.TrustCeilings)
	}
	// A new product starts with authorization.
	code, body = req(t, ts, "POST", "/products", "admin", productJSON(), nil)
	var created core.Product
	if json.Unmarshal([]byte(body), &created); code != 200 && code != 201 || created.TrustLevel() != core.TrustAuthorized || created.Trust != nil {
		t.Fatal(code, body)
	}
	// Every change is an event with who, from what to what.
	events, _ := s.Events("", 0)
	got := ""
	for _, ev := range events {
		if ev.Kind == "product_trust" {
			got += ev.Message + "\n"
		}
	}
	for _, want := range []string{"Ana mudou o nível de confiança do coordenador no produto Produto A de Com autorização para Confiança plena", "Ana alterou os tetos", "Bruno mudou o nível de confiança do coordenador no produto Produto A de Confiança plena para Observa"} {
		if !strings.Contains(got, want) {
			t.Fatalf("want %q in:\n%s", want, got)
		}
	}
}

package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// A person reads through the registry only what the API gives the same person (the conversation and
// the endpoint MCP share it); the coordinator reads as before.

func hasTool(c ToolCaller, name string) bool {
	for _, t := range ToolsFor(c) {
		if t.Name == name {
			return true
		}
	}
	return false
}

// listar_autorizacoes follows GET /policies: who manages the coordinator reads every authorization; the
// owner of a product, the ones of the products they own and the ones of every product; anyone else does
// not have the tool.
func TestPoliciesToolFollowsTheAPI(t *testing.T) {
	s, _ := toolsFixture(t)
	var a core.Product
	s.e.Store.Get("product", s.d.ProductID, &a)
	a.Owner = "ana"
	s.e.Store.Put("product", a.ID, a)
	b := a
	b.ID, b.Name, b.Slug, b.Owner = core.ID(), "Outro produto", "outro", "carla"
	s.e.Store.Put("product", b.ID, b)
	for note, products := range map[string][]string{"NOTA-DO-A": {a.ID}, "NOTA-DO-B": {b.ID}, "NOTA-DE-TODOS": nil} {
		p := core.Policy{ID: core.ID(), Situation: core.SitStageTimeout, Action: core.ActApplyLimits, Mode: core.PolicyAlways, Scope: core.PolicyScope{ProductIDs: products},
			Note: note, Enabled: true, AuthorizedBy: "Ana", AuthorizedAt: core.Now()}
		s.e.Store.Put(core.PolicyKind, p.ID, p)
	}
	none := func(string) bool { return false }
	nobody := s.e.personCaller("ze", none)
	if hasTool(nobody, "listar_autorizacoes") {
		t.Fatal("listed to a person without the right")
	}
	if out, text, ok := callTool(t, s.e, nobody, "listar_autorizacoes", `{}`); ok || !strings.Contains(fmt.Sprint(out["erro"]), "não existe") || strings.Contains(text, "NOTA-") {
		t.Fatal(text)
	}
	// An access key owns no product.
	if key := s.e.personCaller("key:ana", none); hasTool(key, "listar_autorizacoes") {
		t.Fatal("listed to a key")
	}
	manager := s.e.personCaller("ze", func(p string) bool { return p == core.PermCoordinator })
	if _, text, ok := callTool(t, s.e, manager, "listar_autorizacoes", `{}`); !ok || !hasTool(manager, "listar_autorizacoes") || !strings.Contains(text, "NOTA-DO-A") ||
		!strings.Contains(text, "NOTA-DO-B") || !strings.Contains(text, "NOTA-DE-TODOS") || strings.Contains(text, "aviso") {
		t.Fatal(text)
	}
	owner := s.e.personCaller("ana", none)
	if _, text, ok := callTool(t, s.e, owner, "listar_autorizacoes", `{}`); !ok || !hasTool(owner, "listar_autorizacoes") || !strings.Contains(text, "NOTA-DO-A") ||
		strings.Contains(text, "NOTA-DO-B") || !strings.Contains(text, "NOTA-DE-TODOS") || !strings.Contains(text, "só quem administra o coordenador") {
		t.Fatal(text)
	}
	if _, text, ok := callTool(t, s.e, CoordinatorCaller(s.d.ID), "listar_autorizacoes", `{}`); !ok || !strings.Contains(text, "NOTA-DO-B") {
		t.Fatal(text)
	}
}

// ler_produto: the current registration for who manages products (GET /products) and the coordinator;
// the one frozen in the demand for anyone else (GET /demands/{id}).
func TestProductToolFollowsTheAPI(t *testing.T) {
	s, _ := toolsFixture(t)
	var p core.Product
	s.e.Store.Get("product", s.d.ProductID, &p)
	p.Description = "CADASTRO-ATUAL"
	s.e.Store.Put("product", p.ID, p)
	args := `{"demanda":"` + s.d.ID + `"}`
	if _, text, ok := callTool(t, s.e, PersonCaller("ze", func(string) bool { return false }), "ler_produto", args); !ok || strings.Contains(text, "CADASTRO-ATUAL") ||
		!strings.Contains(text, "cadastro congelado na demanda") {
		t.Fatal(text)
	}
	if _, text, ok := callTool(t, s.e, PersonCaller("ze", func(perm string) bool { return perm == core.PermProducts }), "ler_produto", args); !ok || !strings.Contains(text, "CADASTRO-ATUAL") {
		t.Fatal(text)
	}
	if _, text, ok := callTool(t, s.e, CoordinatorCaller(s.d.ID), "ler_produto", `{}`); !ok || !strings.Contains(text, "CADASTRO-ATUAL") {
		t.Fatal(text)
	}
}

// ler_log: a person reads the last 64 KiB of the log of the 10 most recent runs (GET
// /demands/{id}/dossier); the coordinator, the whole log of any run of its demand.
func TestLogToolFollowsTheAPI(t *testing.T) {
	s, r := toolsFixture(t)
	var log strings.Builder
	log.WriteString("COMECO-DO-LOG\n")
	for i := 0; log.Len() < 100<<10; i++ {
		fmt.Fprintf(&log, "linha %d do log\n", i)
	}
	os.WriteFile(filepath.Join(s.e.Root, "runs", r.ID, "run.log"), []byte(log.String()), 0o644)
	read := func(c ToolCaller) (string, string) {
		t.Helper()
		skip, last := 0.0, ""
		for range 20 {
			out, text, ok := callTool(t, s.e, c, "ler_log", fmt.Sprintf(`{"demanda":%q,"execucao":%q,"pular":%d}`, s.d.ID, r.ID, int(skip)))
			if !ok {
				t.Fatal(text)
			}
			last = text
			next, more := out["proximo_pular"].(float64)
			if !more {
				return fmt.Sprint(out["aviso"]), last
			}
			skip = next
		}
		t.Fatal("no end")
		return "", ""
	}
	person := PersonCaller("ze", func(string) bool { return false })
	if aviso, text := read(person); !strings.Contains(aviso, "só os últimos 64 KiB") || strings.Contains(text, "COMECO-DO-LOG") {
		t.Fatal(aviso, text)
	}
	if out, text, ok := callTool(t, s.e, person, "ler_log", fmt.Sprintf(`{"demanda":%q,"execucao":%q,"pular":%d}`, s.d.ID, r.ID, 70<<10)); ok || !strings.Contains(fmt.Sprint(out["erro"]), "últimos 64 KiB") {
		t.Fatal(text)
	}
	if aviso, text := read(CoordinatorCaller(s.d.ID)); aviso != "Este é o começo do log." || !strings.Contains(text, "COMECO-DO-LOG") {
		t.Fatal(aviso, text)
	}
	// Ten newer runs: the log of this one is no longer read by a person.
	for i := range 10 {
		newer := r
		newer.ID, newer.StartedAt = core.ID(), time.Now().Add(time.Duration(i+1)*time.Minute).UTC().Format(time.RFC3339Nano)
		s.e.Store.Put("run", newer.ID, newer)
	}
	if out, text, ok := callTool(t, s.e, person, "ler_log", fmt.Sprintf(`{"demanda":%q,"execucao":%q}`, s.d.ID, r.ID)); !ok || out["texto"] != "" || !strings.Contains(text, "mais antiga") {
		t.Fatal(text)
	}
	if out, text, ok := callTool(t, s.e, CoordinatorCaller(s.d.ID), "ler_log", fmt.Sprintf(`{"execucao":%q}`, r.ID)); !ok || out["texto"] == "" {
		t.Fatal(text)
	}
}

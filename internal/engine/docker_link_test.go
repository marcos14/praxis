package engine

import (
	"context"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/runner"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// textPublisher keeps the text of each PR as the provider would receive it and answers one URL
// per demand.
type textPublisher struct {
	mu     sync.Mutex
	bodies map[string]string
}

func (p *textPublisher) Open(_ context.Context, d core.Demand, runs []core.Run, _ string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.bodies[d.ID] = forge.Body(d, runs)
	return "https://forge.test/" + core.Slugify(d.Product.Name) + "/pr/" + d.ID[:8], nil
}

// TestDockerPipelineLinked runs linked demands (decision 31, phase 5) through the queue, in real
// containers with the fake harness and two products with local repositories: the analysis of a
// bug declares a change in the "on demand" source api; the demand waits for a human; the human
// creates the linked demand, which goes through the four stages and opens its PR while the origin
// waits in the queue without failing; then the source moves to the commit the linked demand
// published (the fake agent of the origin reads /fontes/api/contrato.txt, which only that commit
// has) and the origin publishes, the two PR texts citing each other. Then: a declaration in a
// reference-only product goes on without the linked demand, the text reaching the next stages;
// and a cancelled linked demand gives the decision back to a human.
func TestDockerPipelineLinked(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	e, d, a, _, _ := fixture(t)
	e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
	pub := &textPublisher{bodies: map[string]string{}}
	e.Publisher = pub
	checks := []core.Check{{Name: "Unit", Kind: "unit", Command: "test ! -e /auth/credential.json && node --test", TimeoutSeconds: 120}}

	api, _ := namedSourceProduct(t, e, "API de Webhooks", "api")
	api.ReferenceOnly, api.Checks, api.RunnerImage = false, checks, "praxis-runner:test"
	api.MaxConcurrent, api.MaxIterations, api.StageTimeoutMinutes, api.TestPatterns = 2, 3, 10, d.Product.TestPatterns
	e.Store.Put("product", api.ID, api)
	ref, _ := namedSourceProduct(t, e, "Regras Fiscais", "regras")
	d.Product.Name, d.Product.Slug, d.Product.Checks, d.Product.StageTimeoutMinutes = "Chat", "chat", checks, 10
	d.Product.Sources = []core.Source{{ProductID: api.ID, Purpose: "API que o chat consome", Mode: core.SourceOnDemand}, {ProductID: ref.ID, Purpose: "Regras de impostos"}}
	e.Store.Put("product", d.ProductID, d.Product)
	// Three independent identities, on both harnesses, so the queue staffs every stage.
	for i, id := range []string{a.ID, "conta-codex", "conta-claude-2"} {
		agent := a
		agent.ID, agent.Name = id, "Conta "+id
		if i == 1 {
			agent.Harness, agent.AuthMode = "codex", "api_key"
		}
		e.Store.Put("agent", id, agent)
	}
	demand := func(title, description string) *core.Demand {
		c := *d
		c.ID, c.Title, c.Description, c.Kind, c.Status, c.CreatedAt = core.ID(), title, description, core.Bug, "queued", core.Now()
		e.Store.Put("demand", c.ID, c)
		return &c
	}
	e.Store.Put("demand", d.ID, core.Demand{ID: d.ID, Status: "cancelled", Stage: core.Analysis, ProductID: d.ProductID, Product: d.Product, CreatedAt: d.CreatedAt})
	until := func(id string, done func(core.Demand) bool, ticks int) core.Demand {
		t.Helper()
		for range ticks {
			if x := load(t, e, id); done(x) {
				return x
			}
			tickAndWait(e)
		}
		x := load(t, e, id)
		if !done(x) {
			t.Fatalf("%s did not get there: %s %s %s", x.Title, x.Stage, x.Status, x.Error)
		}
		return x
	}

	// 1. Declared, created, followed and published.
	origin := demand("Status do pedido no chat", "O chat mostra o status do pedido. [ligada:api] [ler-fonte:api/contrato.txt]")
	o := until(origin.ID, func(x core.Demand) bool { return x.Status == core.LinkPending }, 3)
	if o.Link == nil || o.Link.ProductID != api.ID || o.Link.Source != "api" || o.Link.Then != "queued" || o.Stage != core.Development {
		t.Fatalf("%+v %+v", o.Status, o.Link)
	}
	_, linked, err := e.CreateLinked(origin.ID, core.Bug, "Ana")
	if err != nil {
		t.Fatal(err)
	}
	l := until(linked.ID, func(x core.Demand) bool {
		if w := load(t, e, origin.ID); w.Status != "queued" || !core.WaitsLinkedPR(w) {
			t.Fatalf("origin left the queue before the linked PR: %s %s", w.Status, w.Error)
		}
		return x.Status == "pr_open" || x.Status == "failed"
	}, 12)
	if l.Status != "pr_open" {
		t.Fatalf("linked demand: %s %s", l.Status, l.Error)
	}
	if runs, _ := e.Store.Runs(origin.ID); len(runs) != 1 {
		t.Fatal("origin ran while it waited", len(runs))
	}
	o = until(origin.ID, func(x core.Demand) bool { return x.Status == "pr_open" || x.Status == "failed" }, 8)
	if o.Status != "pr_open" || o.Link.Commit != l.CandidateSHA || o.Link.PRURL != l.PRURL {
		t.Fatalf("origin: %s %s %+v", o.Status, o.Error, o.Link)
	}
	var src core.DemandSource
	for _, s := range o.Sources {
		if s.ProductID == api.ID {
			src = s
		}
	}
	if src.Commit != l.CandidateSHA || src.Branch != l.Branch {
		t.Fatalf("%+v", o.Sources)
	}
	runs, _ := e.Store.Runs(origin.ID)
	for _, r := range runs {
		log, _ := os.ReadFile(filepath.Join(e.Root, "runs", r.ID, "run.log"))
		prompt, _ := os.ReadFile(filepath.Join(e.Root, "runs", r.ID, "input", "prompt.txt"))
		switch r.Stage {
		case core.Analysis:
			if strings.Contains(string(log), "/fontes/api") || !strings.Contains(string(prompt), "DEMANDA LIGADA") {
				t.Fatalf("analysis received the on demand source or no linked section:\n%s", log)
			}
		default:
			if !strings.Contains(string(log), "contrato entregue pela demanda ligada") || !strings.Contains(string(prompt), "No commit publicado pela demanda ligada (PR "+l.PRURL) {
				t.Fatalf("%s without the commit of the linked demand:\n%s", r.Stage, log)
			}
		}
		if r.Stage == core.Development {
			t.Logf("desenvolvimento da origem leu: %s", strings.Join(strings.Fields(grepLine(string(log), "contrato entregue")), " "))
		}
	}
	if out := pub.bodies[origin.ID]; !strings.Contains(out, "PR da demanda ligada: "+l.PRURL) || !strings.Contains(out, l.CandidateSHA) || !strings.Contains(out, "Demanda ligada "+l.ID) {
		t.Fatalf("origin PR text:\n%s", out)
	}
	if out := pub.bodies[l.ID]; !strings.Contains(out, "criada a partir da demanda “Status do pedido no chat” do produto Chat (demanda "+origin.ID+")") || !strings.Contains(out, "Criar contrato.txt na raiz do repositório.") {
		t.Fatalf("linked PR text:\n%s", out)
	}
	t.Logf("PR da origem (%s) cita %s; PR da ligada (%s) cita a demanda %s", o.PRURL, l.PRURL, l.PRURL, origin.ID)

	// 2. A reference-only product: only going on without it; the text reaches the next stages.
	second := demand("Imposto no chat", "O chat mostra o imposto do pedido. [ligada:regras]")
	until(second.ID, func(x core.Demand) bool { return x.Status == core.LinkPending }, 3)
	if _, _, err := e.CreateLinked(second.ID, core.Bug, "Ana"); err == nil || !strings.Contains(err.Error(), "só de referência") {
		t.Fatal(err)
	}
	if _, err := e.SkipLinked(second.ID, "As regras de imposto não mudam: use a alíquota que já existe.", "Bruno"); err != nil {
		t.Fatal(err)
	}
	s := until(second.ID, func(x core.Demand) bool { return x.Stage == core.Review || x.Status == "failed" }, 4)
	if s.Status == "failed" {
		t.Fatal(s.Error)
	}
	runs, _ = e.Store.Runs(second.ID)
	for _, r := range runs {
		prompt, _ := os.ReadFile(filepath.Join(e.Root, "runs", r.ID, "input", "prompt.txt"))
		if r.Stage != core.Analysis && !strings.Contains(string(prompt), "As regras de imposto não mudam: use a alíquota que já existe.") {
			t.Fatalf("%s without the human guidance", r.Stage)
		}
	}

	// 3. A cancelled linked demand gives the decision back to a human.
	third := demand("Rastreio no chat", "O chat mostra o rastreio do pedido. [ligada:api]")
	until(third.ID, func(x core.Demand) bool { return x.Status == core.LinkPending }, 3)
	_, cancelled, err := e.CreateLinked(third.ID, core.Improvement, "Ana")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Control(cancelled.ID, "cancel", "Carla"); err != nil {
		t.Fatal(err)
	}
	back := load(t, e, third.ID)
	if back.Status != core.LinkPending || back.Link.Decision != nil || len(back.Link.Undone) != 1 {
		t.Fatalf("%s %+v", back.Status, back.Link)
	}
	tickAndWait(e)
	if load(t, e, third.ID).Status != core.LinkPending {
		t.Fatal("the queue took a demand whose decision was given back")
	}
	if _, err := e.SkipLinked(third.ID, "O rastreio já vem no campo situacao.", "Carla"); err != nil {
		t.Fatal(err)
	}
	until(third.ID, func(x core.Demand) bool { return x.Stage == core.Testing }, 2)
}

// grepLine returns the first line of text that contains want.
func grepLine(text, want string) string {
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, want) {
			return line
		}
	}
	return ""
}

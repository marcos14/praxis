package engine

import (
	"context"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
	"log/slog"
	"strings"
	"time"
)

// Linked demands (decision 31, phase 5). The analysis declares that the request needs a change
// in another product, one of its sources (core.LinkRequest); the demand stops for a human
// (core.LinkPending), before any approval of a proposal, who creates the linked demand in that
// product (CreateLinked) or sends the demand on without it (SkipLinked). With the linked demand
// created, the demand of origin waits in the queue until the linked one has an open PR; then its
// source of that product moves to the commit the linked demand published (FollowLink), through
// saveSources, like a refresh. A linked demand cancelled gives the decision back to a human.

var (
	ErrNoLinkPending = errors.New("a demanda não está aguardando decisão sobre demanda ligada")
	// ErrLinkReference refuses a linked demand in a reference-only product.
	ErrLinkReference = errors.New("o produto é só de referência e não recebe demandas: siga sem a demanda ligada ou cancele esta demanda")
)

// linkProduct finds the product a declaration names: a source of the product frozen in the
// demand whose slug, in the current registration (or as frozen among the sources of the demand),
// is the declared one. Any other slug makes the report invalid.
func (e *Engine) linkProduct(d core.Demand, slug string) (core.Product, error) {
	slug = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(slug), "@"))
	for _, s := range d.Product.Sources {
		var p core.Product
		if e.Store.Get("product", s.ProductID, &p) != nil {
			continue
		}
		current := p.Slug
		if current == "" {
			current = core.Slugify(p.Name)
		}
		frozen := ""
		for _, f := range d.Sources {
			if f.ProductID == s.ProductID {
				frozen = f.Slug
			}
		}
		if slug == current || (frozen != "" && slug == frozen) {
			return p, nil
		}
	}
	return core.Product{}, fmt.Errorf("parecer inválido: a demanda ligada aponta para @%s, que não é fonte do produto %s", slug, d.Product.Name)
}

// declareLink holds a demand whose analysis declared a linked demand: then is the status the
// analysis would have left it in, restored once a human decides (resumeLink).
func (e *Engine) declareLink(d *core.Demand, link *core.DemandLink, then string) {
	link.Then = then
	d.Link = link
	d.Status, d.Error = core.LinkPending, ""
	e.waitHuman(*d, core.LinkPending, fmt.Sprintf("A análise declarou que o pedido exige mudança no produto %s (@%s): %s. Um humano cria a demanda ligada ou manda seguir sem ela.", link.ProductName, link.Source, link.Title))
}

// askLink holds again for a human a demand whose decision was undone (its linked demand was
// cancelled) and that reached the queue: then is where it was going. The caller holds mu and saves.
func (e *Engine) askLink(d *core.Demand, then, reason string) {
	d.Link.Then = then
	d.Status, d.Error = core.LinkPending, ""
	e.waitHuman(*d, core.LinkPending, reason+" Um humano cria outra demanda ligada ou manda seguir sem ela.")
}

// resumeLink takes a demand out of core.LinkPending once a human decided, to the status the
// analysis would have left it in; it returns the notice of a status that waits for a human
// again (the proposal, the business rule block), sent after the demand is saved.
func resumeLink(d *core.Demand) (kind, message string) {
	then := d.Link.Then
	d.Link.Then = ""
	d.Error = ""
	switch {
	case then == core.AwaitingApproval && d.Contract != nil && d.Contract.State == core.ContractPending:
		// The contract of the analysis (decision 99) waits after the linked demand.
		d.Status = core.AwaitingApproval
		return core.AwaitingApproval, contractMessage(*d)
	case then == core.AwaitingApproval && d.Proposal != nil && !d.Approved():
		d.Status = core.AwaitingApproval
		return core.AwaitingApproval, "Proposta da análise aguardando aprovação de um humano."
	case then == core.RuleBlocked && d.RuleBlock != nil:
		d.Status = core.RuleBlocked
		return core.RuleBlocked, ruleMessage(*d)
	case then == core.PreexistingPending && core.PreexistingUndecided(*d):
		d.Status = core.PreexistingPending
		return core.PreexistingPending, preexistingMessage(*d)
	}
	d.Status = "queued"
	return "", ""
}

// pendingLink loads a demand waiting for a decision on a linked demand, under the engine lock.
func (e *Engine) pendingLink(id string) (core.Demand, error) {
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if _, ok := e.active[id]; ok || d.Status != core.LinkPending || !core.LinkUndecided(d) {
		return d, ErrNoLinkPending
	}
	return d, nil
}

// linkWaitNote completes the events of a decision for a demand that goes to development: it
// waits there for the open PR of the linked demand.
func linkWaitNote(d core.Demand) string {
	if core.WaitsLinkedPR(d) && d.Status == "queued" {
		return " O desenvolvimento só começa quando a demanda ligada tiver PR aberto."
	}
	return ""
}

// CreateLinked creates, in the product a declaration names, the linked demand: in the backlog,
// with the kind the human chose, the title and the criteria of the declaration and the contract
// in the request. Both demands keep the link. A reference-only or disabled product receives no
// demand. The demand of origin leaves core.LinkPending (resumeLink).
func (e *Engine) CreateLinked(id, kind, by string) (core.Demand, core.Demand, error) {
	if err := core.ValidateKind(kind, false); err != nil {
		return core.Demand{}, core.Demand{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	d, err := e.pendingLink(id)
	if err != nil {
		return d, core.Demand{}, err
	}
	var p core.Product
	if err := e.Store.Get("product", d.Link.ProductID, &p); err != nil {
		return d, core.Demand{}, fmt.Errorf("o produto %s não está mais cadastrado: siga sem a demanda ligada ou cancele esta demanda", d.Link.ProductName)
	}
	if p.ReferenceOnly {
		return d, core.Demand{}, fmt.Errorf("%s: %w", p.Name, ErrLinkReference)
	}
	if !p.Enabled {
		return d, core.Demand{}, fmt.Errorf("o produto %s está inativo: reative-o, siga sem a demanda ligada ou cancele esta demanda", p.Name)
	}
	now := core.Now()
	harness := map[core.Stage]string{}
	for _, st := range core.AgentStages {
		harness[st] = p.StageHarness[st]
	}
	l := d.Link.LinkRequest
	linked := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Title: strings.TrimSpace(l.Title), Description: core.LinkedDescription(d, l), Acceptance: core.LinkedAcceptance(l), StageHarness: harness, Status: "queued", Stage: core.Analysis, Iteration: 1, CreatedAt: now, UpdatedAt: now, RequestedBy: by, Feedback: []string{}, Authors: []string{}, Testers: []string{}, Reviewers: []string{}, Priority: d.Priority, Kind: kind,
		LinkedFrom: &core.LinkOrigin{DemandID: d.ID, ProductID: d.ProductID, ProductName: d.Product.Name, Title: d.Title, Source: l.Source}}
	// The linked demand serves the same board item: it takes the ref of the origin (its branch has
	// the same name, in the other repository), unless a demand of that product already uses it.
	if d.Ref != "" && !e.refUsed(p.ID, d.Ref) {
		linked.Ref = d.Ref
		linked.NameBranch()
	}
	// And the card of the origin, when it came from one: the PR of the linked demand is linked to
	// the same card (decision 37).
	if d.External != nil {
		card := *d.External
		linked.External = &card
	}
	d.Link.Decision = &core.LinkDecision{Action: core.LinkCreated, DemandID: linked.ID, Kind: kind, By: by, At: now}
	notice, reason := resumeLink(&d)
	d.UpdatedAt = now
	if err = e.Store.CreateLinked(linked, d); err != nil {
		return d, linked, err
	}
	e.Store.Event(linked.ID, "created", fmt.Sprintf("Demanda ligada criada por %s, %s, a partir da demanda “%s” do produto %s, cuja análise declarou esta mudança. A demanda de origem espera o PR desta para o desenvolvimento.", by, strings.ToLower(noticeKinds[kind]), d.Title, d.Product.Name))
	e.Store.Event(d.ID, "link_created", fmt.Sprintf("Demanda ligada criada por %s no produto %s, %s: “%s”.%s", by, p.Name, strings.ToLower(noticeKinds[kind]), linked.Title, linkWaitNote(d)))
	if notice != "" {
		e.waitHuman(d, notice, reason)
	}
	return d, linked, nil
}

// SkipLinked sends a demand on without the linked demand its analysis declared. The text is
// required and becomes human guidance, which every later stage receives.
func (e *Engine) SkipLinked(id, text, by string) (core.Demand, error) {
	text, err := core.CleanDecisionText(text, true)
	if err != nil {
		return core.Demand{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	d, err := e.pendingLink(id)
	if err != nil {
		return d, err
	}
	now := core.Now()
	d.Link.Decision = &core.LinkDecision{Action: core.LinkSkipped, Text: text, By: by, At: now}
	d.HumanNotes = append(d.HumanNotes, core.HumanNote{By: by, At: now, Text: fmt.Sprintf("Seguir sem a demanda ligada que a análise declarou no produto %s (@%s, “%s”): %s", d.Link.ProductName, d.Link.Source, d.Link.Title, text)})
	notice, reason := resumeLink(&d)
	d.UpdatedAt = now
	if err = e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	e.Store.Event(d.ID, "link_skipped", fmt.Sprintf("%s decidiu seguir sem a demanda ligada no produto %s: %s", by, d.Link.ProductName, text))
	if notice != "" {
		e.waitHuman(d, notice, reason)
	}
	return d, nil
}

// unlinkCancelled gives back to a human the decision of the demand of origin of a linked demand
// that was cancelled, while the origin still waited for it (no open PR to follow). The caller
// holds mu. A stage of the origin running now keeps its result; the queue asks again (Tick).
func (e *Engine) unlinkCancelled(linked core.Demand, by string) {
	var d core.Demand
	if linked.LinkedFrom == nil || e.Store.Get("demand", linked.LinkedFrom.DemandID, &d) != nil {
		return
	}
	if d.Link == nil || d.Link.Decision == nil || d.Link.Decision.DemandID != linked.ID || d.Link.Commit != "" || core.Finished(d) {
		return
	}
	undone := *d.Link.Decision
	undone.UndoneAt = core.Now()
	d.Link.Undone = append(d.Link.Undone, undone)
	d.Link.Decision = nil
	reason := fmt.Sprintf("A demanda ligada “%s” foi cancelada por %s: a decisão sobre a mudança no produto %s volta a um humano.", linked.Title, by, d.Link.ProductName)
	_, running := e.active[d.ID]
	waiting := core.Contains([]string{"queued", "waiting_agent", "paused", "failed", core.AwaitingApproval, core.RuleBlocked, core.PreexistingPending}, d.Status) && !core.CycleLimitReached(d)
	if !running && waiting {
		then := "queued"
		if d.Status == core.AwaitingApproval || d.Status == core.RuleBlocked || d.Status == core.PreexistingPending {
			then = d.Status
		}
		e.askLink(&d, then, reason)
	} else {
		e.Store.Event(d.ID, "link_cancelled", reason)
	}
	d.UpdatedAt = core.Now()
	if err := e.Store.Put("demand", d.ID, d); err != nil {
		slog.Error("persistência de demanda", "id", d.ID, "erro", err)
	}
}

// linkQueue decides, in the queue, about a demand with a linked demand: it reports whether the
// demand must not be scheduled now. A decision undone while a stage ran is asked again; a demand
// that waits for the open PR of the linked one stays queued, without failing, and the source moves
// (FollowLink, in the background) once the PR is open. The caller holds mu.
func (e *Engine) linkQueue(ctx context.Context, d core.Demand) bool {
	if core.LinkUndecided(d) {
		e.askLink(&d, "queued", "A decisão sobre a demanda ligada foi desfeita.")
		d.UpdatedAt = core.Now()
		e.Store.Put("demand", d.ID, d)
		return true
	}
	if !core.WaitsLinkedPR(d) {
		return false
	}
	var linked core.Demand
	if e.Store.Get("demand", d.Link.Decision.DemandID, &linked) != nil || (linked.Status != "pr_open" && linked.Status != core.Merged) || e.following[d.ID] {
		return true
	}
	e.following[d.ID] = true
	e.wg.Add(1)
	go func(id string) {
		defer e.wg.Done()
		_, err := e.FollowLink(ctx, id)
		e.mu.Lock()
		defer e.mu.Unlock()
		delete(e.following, id)
		if err != nil && ctx.Err() == nil {
			e.followFailed(id, err)
		}
	}(d.ID)
	return true
}

// followFailed stops for a human a demand whose source could not move to the commit of its
// linked demand (the branch could not be fetched, the commit is gone): retrying it tries again.
// The caller holds mu.
func (e *Engine) followFailed(id string, err error) {
	var d core.Demand
	if e.Store.Get("demand", id, &d) != nil || !core.WaitsLinkedPR(d) || d.Status != "queued" {
		return
	}
	if _, running := e.active[id]; running {
		return
	}
	d.Status = "failed"
	d.Error = "A fonte não passou ao commit publicado pela demanda ligada: " + security.Redact(err.Error())
	d.UpdatedAt = core.Now()
	if e.Store.Put("demand", id, d) == nil {
		e.waitHuman(d, "error", d.Error)
	}
}

// followable loads a demand of origin whose linked demand has an open PR and whose source has not
// moved yet, with the linked demand; the caller holds mu.
func (e *Engine) followable(id string) (core.Demand, core.Demand, error) {
	var d, linked core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, linked, err
	}
	if !core.WaitsLinkedPR(d) {
		return d, linked, errors.New("a demanda não espera o PR de uma demanda ligada")
	}
	if err := e.changeable(d); err != nil {
		return d, linked, err
	}
	if err := e.Store.Get("demand", d.Link.Decision.DemandID, &linked); err != nil {
		return d, linked, errors.New("a demanda ligada não foi encontrada")
	}
	// A PR/MR already merged in the provider (decision 111) is still the delivery to follow.
	if (linked.Status != "pr_open" && linked.Status != core.Merged) || linked.CandidateSHA == "" {
		return d, linked, errors.New("a demanda ligada ainda não tem PR aberto")
	}
	return d, linked, nil
}

// FollowLink moves the source of the linked product, in a demand of origin, to the commit its
// linked demand published with the PR, even if the source is "on demand" and the demand did not
// receive it; use and path stay the ones of the product frozen in the origin (a source of
// compilation keeps its path, and the gates get the new commit). The branch of the linked demand
// is fetched into the clone of its product outside the engine lock and the state is checked again
// under it; the demand is saved by saveSources, the same end as a refresh, with an event.
func (e *Engine) FollowLink(ctx context.Context, id string) (core.Demand, error) {
	e.mu.Lock()
	d, linked, err := e.followable(id)
	e.mu.Unlock()
	if err != nil {
		return d, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	token, _ := e.Vault.Get(linked.Product.CredentialID)
	head, err := e.Git.LinkedCommit(ctx, linked.Product, linked.Branch, linked.CandidateSHA, token)
	if err != nil {
		return d, fmt.Errorf("demanda ligada %s (branch %s): %s", linked.Product.Name, linked.Branch, security.Redact(err.Error(), token))
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if d, linked, err = e.followable(id); err != nil {
		return d, err
	}
	s := e.linkedSource(d, linked)
	sources, before := []core.DemandSource{}, ""
	for _, other := range d.Sources {
		if other.ProductID == s.ProductID {
			before = other.Commit
			continue
		}
		if other.Slug == s.Slug {
			return d, fmt.Errorf("fonte de consulta %s: identificador curto repetido entre as fontes da demanda", s.Slug)
		}
		sources = append(sources, other)
	}
	d.Sources = append(sources, s)
	d.Link.PRURL, d.Link.Branch, d.Link.Commit, d.Link.FollowedAt = linked.PRURL, linked.Branch, linked.CandidateSHA, core.Now()
	change := "incluída @ " + short(s.Commit)
	if before != "" {
		change = short(before) + " → " + short(s.Commit)
	}
	message := fmt.Sprintf("A demanda ligada “%s” abriu o PR %s: a fonte %s passou ao commit publicado por ela (%s, branch %s).", linked.Title, linked.PRURL, s.Slug, change, linked.Branch)
	if head != linked.CandidateSHA {
		message += fmt.Sprintf(" A branch já aponta para %s, fora do que a demanda ligada validou: a fonte fica no commit publicado.", short(head))
	}
	e.Store.Event(linked.ID, "link_followed", fmt.Sprintf("A demanda de origem “%s” passou a ler este produto no commit do PR desta demanda (%s).", d.Title, short(s.Commit)))
	return e.saveSources(d, "link_followed", message)
}

// linkedSource is the source of the linked product at the commit the linked demand published:
// the one the origin already had (purpose, folders, use and path frozen with it) or, for a source
// it did not receive, the one of the product frozen in the origin.
func (e *Engine) linkedSource(d, linked core.Demand) core.DemandSource {
	var s core.DemandSource
	found := false
	for _, old := range d.Sources {
		if old.ProductID == linked.ProductID {
			s, found = old, true
		}
	}
	if !found {
		s = core.DemandSource{ProductID: linked.ProductID, Slug: linked.Product.Slug, Name: linked.Product.Name}
		var p core.Product
		if e.Store.Get("product", linked.ProductID, &p) == nil {
			s.Slug, s.Name = p.Slug, p.Name
		}
		if s.Slug == "" {
			s.Slug = core.Slugify(s.Name)
		}
		for _, src := range d.Product.Sources {
			if src.ProductID == linked.ProductID {
				s.Purpose, s.Paths, s.Use, s.Path = src.Purpose, src.Paths, src.Use, src.Path
			}
		}
	}
	s.RepoURL, s.Branch, s.Commit, s.ResolvedAt = linked.Product.RepoURL, linked.Branch, linked.CandidateSHA, core.Now()
	return s
}

// keepLinked keeps, in sources resolved again from the registration (RefreshSources), the source
// of the linked product at the commit its linked demand published: a refresh never takes it back
// to the branch of the registration.
func keepLinked(d core.Demand, fresh []core.DemandSource) []core.DemandSource {
	if d.Link == nil || d.Link.Commit == "" {
		return fresh
	}
	var linked *core.DemandSource
	for i := range d.Sources {
		if d.Sources[i].ProductID == d.Link.ProductID {
			linked = &d.Sources[i]
		}
	}
	if linked == nil {
		return fresh
	}
	out := []core.DemandSource{}
	for _, s := range fresh {
		if s.ProductID != linked.ProductID {
			out = append(out, s)
		}
	}
	return append(out, *linked)
}

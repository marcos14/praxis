package engine

import (
	"context"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/repoconfig"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
	"log/slog"
	"strings"
	"time"
)

// Sources of consultation (decision 31): the commit of each source is resolved when the demand
// leaves the backlog and frozen in it (Demand.Sources); the stages read only that. Changing the
// commits afterwards is a human action (RefreshSources) that invalidates the acceptances.

// wantedSources is the single point that chooses the sources a demand receives, from the list
// of the product frozen at creation: the "always" ones, the "on demand" ones the request
// mentions, the ones a human included later and the one a linked demand published. The choice is by product ID, so a source whose
// slug was renamed after the mention is still chosen. Same rule on both platforms.
func wantedSources(d core.Demand) []core.Source {
	asked := map[string]bool{}
	for _, m := range d.Mentions {
		asked[m.ProductID] = true
	}
	for _, i := range d.IncludedSources {
		asked[i.ProductID] = true
	}
	// The source of a linked product follows the commit its linked demand published (link.go).
	if d.Link != nil && d.Link.Commit != "" {
		asked[d.Link.ProductID] = true
	}
	var out []core.Source
	for _, s := range d.Product.Sources {
		if !s.OnDemand() || asked[s.ProductID] {
			out = append(out, s)
		}
	}
	return out
}

// optionalSources are the "on demand" sources of the product the demand did not receive: the
// prompt names them (slug, name from the current registration, purpose) so that a stage that
// needs one says so instead of looking for it elsewhere.
func (e *Engine) optionalSources(d core.Demand) []runner.OptionalSource {
	var out []runner.OptionalSource
	for _, s := range core.UndeliveredSources(d) {
		o := runner.OptionalSource{Slug: s.ProductID, Name: "produto não cadastrado", Purpose: s.Purpose}
		var p core.Product
		if e.Store.Get("product", s.ProductID, &p) == nil {
			o.Slug, o.Name = p.Slug, p.Name
			if o.Slug == "" {
				o.Slug = core.Slugify(p.Name)
			}
		}
		out = append(out, o)
	}
	return out
}

// resolveSources reads each source from the current registration of its product (URL, target
// branch, credential) and resolves the commit of its branch. A source that cannot be resolved
// (product removed, branch missing, credential refused) is an error: a stage never runs
// without a source of its demand.
func (e *Engine) resolveSources(ctx context.Context, list []core.Source) ([]core.DemandSource, error) {
	if len(list) == 0 {
		return nil, nil
	}
	out := []core.DemandSource{}
	slugs := map[string]bool{}
	for _, s := range list {
		var p core.Product
		if err := e.Store.Get("product", s.ProductID, &p); err != nil {
			return nil, fmt.Errorf("fonte de consulta: o produto %s não está mais cadastrado", s.ProductID)
		}
		slug := p.Slug
		if slug == "" {
			slug = core.Slugify(p.Name)
		}
		if slugs[slug] {
			return nil, fmt.Errorf("fonte de consulta %s: identificador curto repetido entre as fontes", slug)
		}
		slugs[slug] = true
		branch := s.Branch
		if branch == "" {
			branch = p.TargetBranch
		}
		token, err := e.Vault.Get(p.CredentialID)
		if err != nil {
			return nil, fmt.Errorf("fonte de consulta %s: credencial indisponível no cofre", slug)
		}
		sha, err := e.Git.SourceHead(ctx, p, branch, token)
		if err != nil {
			return nil, fmt.Errorf("fonte de consulta %s (%s, branch %s): %s", slug, p.Name, branch, security.Redact(err.Error(), token))
		}
		out = append(out, core.DemandSource{ProductID: p.ID, Slug: slug, Name: p.Name, RepoURL: p.RepoURL, Branch: branch, Commit: sha, Purpose: s.Purpose, Paths: s.Paths, Use: s.Use, Path: s.Path, ResolvedAt: core.Now()})
	}
	return out, nil
}

// sourcesList describes frozen sources for events: slug, short commit and, for a source of
// compilation, where the project finds it.
func sourcesList(sources []core.DemandSource) string {
	parts := []string{}
	for _, s := range sources {
		part := s.Slug + " @ " + short(s.Commit) + " (" + s.Branch + ")"
		if s.Build() {
			part += " para compilação em " + s.Path
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, "; ")
}

// sourceCopies prepares the frozen sources of a demand for a stage: the shared extracted copy
// of each one and its guide (.praxis/fonte.md of the frozen commit, read from Git).
func (e *Engine) sourceCopies(ctx context.Context, d *core.Demand) ([]runner.SourceCopy, error) {
	if len(d.Sources) == 0 {
		return nil, nil
	}
	out := []runner.SourceCopy{}
	warnings := []string{}
	for _, s := range d.Sources {
		// The current credential of the source product, only to fetch again a commit the
		// clone lost; a product no longer registered can still be read from its clone.
		token := ""
		var p core.Product
		if e.Store.Get("product", s.ProductID, &p) == nil && p.RepoURL == s.RepoURL {
			token, _ = e.Vault.Get(p.CredentialID)
		}
		dir, err := e.Git.SourceCopy(ctx, s, token)
		if err != nil {
			return nil, fmt.Errorf("fonte de consulta %s: %s", s.Slug, security.Redact(err.Error(), token))
		}
		guide, warning, err := repoconfig.ReadGuide(ctx, e.Git.SourceRepo(s), s.Commit)
		if err != nil {
			return nil, fmt.Errorf("fonte de consulta %s: %w", s.Slug, err)
		}
		if warning != "" {
			warnings = append(warnings, s.Slug+": "+warning)
		}
		out = append(out, runner.SourceCopy{DemandSource: s, Dir: dir, Guide: guide})
	}
	message := string(d.Stage) + " · fontes de consulta: " + sourcesList(d.Sources)
	if len(warnings) > 0 {
		message += "; avisos: " + strings.Join(warnings, "; ")
	}
	e.Store.Event(d.ID, "sources_used", message+".")
	return out, nil
}

// cleanSources removes the extracted copies no demand uses any more. In use: the sources of
// every demand that is not finished (it may still run a stage) and of every demand with a
// stage running now (a cancelled demand still holds its mounts until the stage stops). It
// must not run under the engine lock: it takes it.
func (e *Engine) cleanSources() {
	removed, err := e.Git.CleanSources(func() (map[string]bool, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		demands, err := store.List[core.Demand](e.Store, "demand")
		if err != nil {
			return nil, err
		}
		keep := map[string]bool{}
		for _, d := range demands {
			if _, running := e.active[d.ID]; running || !core.Finished(d) {
				for _, s := range d.Sources {
					keep[gitops.SourceKey(s)] = true
				}
			}
		}
		// The copies the latest triage of each product read serve the next one (triage.go).
		for _, sources := range e.triageKept {
			for _, s := range sources {
				keep[gitops.SourceKey(s)] = true
			}
		}
		// And so do the ones of every triage that runs: with several at once, the latest of a product is
		// not the only one.
		for _, a := range e.active {
			for _, s := range a.sources {
				keep[gitops.SourceKey(s)] = true
			}
		}
		return keep, nil
	})
	if err != nil {
		slog.Warn("cópia de fonte de consulta não removida", "erro", err)
	}
	if len(removed) > 0 {
		slog.Info("cópias de fontes de consulta removidas", "cópias", len(removed))
	}
}

var (
	// ErrSourcesUnchanged answers a refresh that found every source at the commit it had.
	ErrSourcesUnchanged = errors.New("as fontes de consulta desta demanda já estão nos commits atuais do cadastro; nada foi alterado nem invalidado")
	ErrNoSources        = errors.New("a demanda não tem fontes de consulta")
)

// changeable says why the sources of a demand cannot change now (refresh or inclusion); the
// caller holds mu.
func (e *Engine) changeable(d core.Demand) error {
	if _, ok := e.active[d.ID]; ok {
		return errors.New("uma etapa está em execução: pause a demanda ou aguarde a etapa terminar para mudar as fontes")
	}
	if core.Finished(d) {
		return errors.New("demanda encerrada")
	}
	if core.InBacklog(d) || d.Workspace == "" {
		return errors.New("as fontes ainda não foram resolvidas: isso acontece quando um agente assume a demanda")
	}
	return nil
}

// refreshable says why the sources of a demand cannot be refreshed now; the caller holds mu.
func (e *Engine) refreshable(d core.Demand) error {
	if err := e.changeable(d); err != nil {
		return err
	}
	if len(wantedSources(d)) == 0 {
		return ErrNoSources
	}
	return nil
}

// includable finds the "on demand" source of the product frozen in the demand that a human may
// include now; the caller holds mu.
func (e *Engine) includable(d core.Demand, productID string) (core.Source, error) {
	if err := e.changeable(d); err != nil {
		return core.Source{}, err
	}
	for _, s := range d.Product.Sources {
		if s.ProductID != productID {
			continue
		}
		for _, w := range wantedSources(d) {
			if w.ProductID == productID {
				return s, ErrSourceDelivered
			}
		}
		return s, nil
	}
	return core.Source{}, ErrSourceNotListed
}

// RefreshSources resolves again the commit of each source of the demand from the current
// registration of the source products. Only a demand that left the backlog and has no stage
// running is refreshed. Without a new commit nothing changes (ErrSourcesUnchanged). With one,
// the new sources are frozen, the acceptances of testing and review are invalidated and a
// demand that was in review or publication goes back to testing; the event records who acted.
// The repositories are fetched outside the engine lock; the state is checked again under it
// before anything is saved.
func (e *Engine) RefreshSources(ctx context.Context, id, by string) (core.Demand, error) {
	e.mu.Lock()
	var d core.Demand
	err := e.Store.Get("demand", id, &d)
	if err == nil {
		err = e.refreshable(d)
	}
	e.mu.Unlock()
	if err != nil {
		return d, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	fresh, err := e.resolveSources(ctx, wantedSources(d))
	if err != nil {
		return d, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err = e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if err = e.refreshable(d); err != nil {
		return d, err
	}
	fresh = keepLinked(d, fresh)
	old := map[string]core.DemandSource{}
	for _, s := range d.Sources {
		old[s.ProductID] = s
	}
	changes := []string{}
	for _, s := range fresh {
		before, ok := old[s.ProductID]
		switch {
		case !ok:
			changes = append(changes, fmt.Sprintf("%s incluída @ %s", s.Slug, short(s.Commit)))
		case before.Commit != s.Commit || before.RepoURL != s.RepoURL || before.Branch != s.Branch:
			changes = append(changes, fmt.Sprintf("%s %s → %s", s.Slug, short(before.Commit), short(s.Commit)))
		}
		delete(old, s.ProductID)
	}
	for _, s := range old {
		changes = append(changes, s.Slug+" retirada")
	}
	if len(changes) == 0 {
		return d, ErrSourcesUnchanged
	}
	d.Sources = fresh
	return e.saveSources(d, "sources", "Fontes de consulta atualizadas por "+by+": "+strings.Join(changes, "; ")+".")
}

// saveSources saves a demand whose sources changed by a human action (refresh, inclusion): what
// the stages see changed, so the acceptances of testing and review are invalidated, a demand in
// review or publication goes back to testing and one stopped by an ordinary failure resumes. The
// caller holds mu and already checked the state (changeable).
func (e *Engine) saveSources(d core.Demand, kind, message string) (core.Demand, error) {
	id := d.ID
	// Like a new target (MergeTarget): what was tested and reviewed saw other sources.
	if d.TestedSHA != "" || d.ReviewedSHA != "" {
		message += " Aceites de teste e homologação invalidados."
	}
	d.TestedSHA, d.ReviewedSHA = "", ""
	if d.Stage == core.Review || d.Stage == core.Publish {
		d.Stage = core.Testing
		message += " A demanda volta aos testes."
		if d.Status == core.RuleBlocked {
			// The review that blocked judged other sources: the next review decides again.
			d.RuleBlock = nil
			d.Status, d.Error = "queued", ""
		}
	}
	if d.Status == "failed" && !core.CycleLimitReached(d) {
		d.Status, d.Error = "queued", ""
		message += " Demanda retomada."
	}
	d.UpdatedAt = core.Now()
	if err := e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	return d, e.Store.Event(id, kind, message)
}

var (
	// ErrSourceNotListed refuses the inclusion of a product that is not a source of the product
	// as frozen in the demand.
	ErrSourceNotListed = errors.New("esse produto não é fonte de consulta do produto desta demanda")
	// ErrSourceDelivered refuses the inclusion of a source the demand already receives.
	ErrSourceDelivered = errors.New("esta demanda já recebe essa fonte de consulta; para trazer o commit atual, use atualizar fontes")
)

// IncludeSource adds to a demand that left the backlog one "on demand" source of its product
// that it did not receive (not mentioned in the request). Same conditions as RefreshSources: no
// stage running, not finished, fetch outside the engine lock and state checked again under it.
// Only the included source is resolved, from the current registration; the sources the demand
// already has keep their commits. The inclusion is recorded in the demand (IncludedSources, so a
// later refresh keeps it) and in an event with the author; acceptances are invalidated like a
// refresh (saveSources).
func (e *Engine) IncludeSource(ctx context.Context, id, productID, by string) (core.Demand, error) {
	e.mu.Lock()
	var d core.Demand
	var src core.Source
	err := e.Store.Get("demand", id, &d)
	if err == nil {
		src, err = e.includable(d, productID)
	}
	e.mu.Unlock()
	if err != nil {
		return d, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	fresh, err := e.resolveSources(ctx, []core.Source{src})
	if err != nil {
		return d, err
	}
	s := fresh[0]
	e.mu.Lock()
	defer e.mu.Unlock()
	if err = e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if _, err = e.includable(d, productID); err != nil {
		return d, err
	}
	for _, other := range d.Sources {
		if other.Slug == s.Slug {
			return d, fmt.Errorf("fonte de consulta %s: identificador curto repetido entre as fontes da demanda", s.Slug)
		}
	}
	d.Sources = append(append([]core.DemandSource{}, d.Sources...), s)
	d.IncludedSources = append(d.IncludedSources, core.SourceInclusion{ProductID: s.ProductID, Slug: s.Slug, By: by, At: core.Now()})
	return e.saveSources(d, "source_included", fmt.Sprintf("Fonte de consulta %s incluída por %s: %s @ %s (%s). As outras fontes continuam nos mesmos commits.", s.Slug, by, s.Name, short(s.Commit), s.Branch))
}

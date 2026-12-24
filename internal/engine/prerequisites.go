package engine

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/marcos14/praxis/internal/attachment"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
)

var (
	ErrNoPrerequisites      = errors.New("a demanda não está aguardando pré-requisitos")
	ErrPrerequisiteRevision = errors.New("os pré-requisitos mudaram; atualize a demanda")
	ErrPrerequisiteInUse    = errors.New("uma execução está usando os pré-requisitos; aguarde seu encerramento")
	ErrPrerequisiteNotReady = errors.New("os pré-requisitos ainda não estão disponíveis, ou não há fato novo para conferir")
	ErrPrerequisiteItem     = errors.New("item de pré-requisito inválido")
)

type PrerequisiteContext struct {
	Status        string                        `json:"status"`
	Prerequisites *core.PrerequisiteBlock       `json:"prerequisites,omitempty"`
	Selection     *core.DatabaseSelection       `json:"selection,omitempty"`
	Profiles      []core.DatabaseProfile        `json:"profiles"`
	Supplements   []core.PrerequisiteSupplement `json:"supplements"`
	Dismissed     []core.DismissedPrerequisite  `json:"dismissed"`
	Ready         bool                          `json:"ready"`
	Problems      []string                      `json:"problems"`
}

func (e *Engine) profileEnvironment(p core.Product, selection *core.DatabaseSelection) (runner.TestEnv, *core.DatabaseProfile, error) {
	env, err := e.envFromProduct(p)
	if err != nil || selection == nil {
		return env, nil, err
	}
	profile, ok := p.DatabaseProfileForAlias(selection.Reference)
	if !ok || profile.ID != selection.ProfileID {
		return nil, nil, errors.New("a base selecionada não corresponde ao nome autorizado no cadastro atual")
	}
	if profile.EnvID == "" || len(profile.Env) == 0 {
		return nil, nil, errors.New("a base selecionada não tem variáveis e valores cadastrados no cofre")
	}
	secret, err := e.envFromProduct(core.Product{TestEnvID: profile.EnvID})
	if err != nil {
		return nil, nil, errors.New("o ambiente da base selecionada está indisponível no cofre")
	}
	if env == nil {
		env = runner.TestEnv{}
	}
	for _, name := range profile.Env {
		value, ok := secret[name]
		if !ok || value == "" || core.ValidateTestEnv(name, value) != nil {
			return nil, nil, errors.New("o ambiente da base selecionada está incompleto no cofre")
		}
		env[name] = value
	}
	return env, &profile, nil
}

func (e *Engine) captureDemandEnvironment(ctx context.Context, p core.Product, d core.Demand) context.Context {
	env, profile, err := e.profileEnvironment(p, d.DatabaseSelection)
	binding := core.InputBinding{CommonRevision: p.TestEnvironmentRevision, MaterialDigest: core.PrerequisiteMaterialDigest(d)}
	if profile != nil {
		binding.ProfileID, binding.ProfileRevision = profile.ID, profile.Revision
	}
	reserved := reservedEnvironment{env: env, err: err, revision: p.TestEnvironmentRevision, binding: binding, profiles: core.PublicDatabaseProfiles(p.DatabaseProfiles), check: p.EnvironmentCheck, checkSeconds: p.EnvironmentCheckSeconds}
	if p.Privacy != nil {
		reserved.privacy = *p.Privacy
	}
	return context.WithValue(ctx, reservedEnvironmentKey{}, reserved)
}

func (e *Engine) prerequisiteFacts(d core.Demand) string {
	p := e.currentProduct(d)
	facts := []any{core.PublicDatabaseProfiles(p.DatabaseProfiles), p.TestEnvironmentRevision, d.DatabaseSelection, core.PrerequisiteMaterialDigest(d)}
	if p.OutsideDatabases() {
		// Turning the option on is a new fact for a hold opened without it (decision 109); off, the
		// digest is the one of before, so no hold recorded before reads as changed.
		facts = append(facts, "outside-databases")
	}
	return core.CaseDigest(facts)
}

func prerequisiteItem(kind, reference, reason, detail, profile string) core.PrerequisiteItem {
	return core.PrerequisiteItem{ID: core.CaseDigest([]string{kind, reference})[:24], Kind: kind, Reference: reference, Reason: reason, Detail: detail, ProfileID: profile}
}

// inspectedZip checks content identity again, not merely the stored inventory.
func (e *Engine) inspectedZip(file string, meta core.Attachment) (core.Attachment, error) {
	root := filepath.Join(e.Root, "attachments")
	rel, err := filepath.Rel(root, file)
	if err != nil {
		return core.Attachment{}, errors.New("material complementar indisponível")
	}
	file, err = security.SafeFile(root, filepath.ToSlash(rel))
	if err != nil {
		return core.Attachment{}, errors.New("material complementar indisponível")
	}
	got, err := attachment.Inspect(file, attachment.FromEnv())
	if err != nil || got.SHA256 != meta.SHA256 || got.Size != meta.Size || core.JSON(got.Entries) != core.JSON(meta.Entries) {
		return core.Attachment{}, errors.New("material complementar ausente ou com conteúdo diferente do registrado")
	}
	return got, nil
}

func (e *Engine) supplementReady(d core.Demand, item string) bool {
	for _, s := range d.Supplements {
		if core.Contains(s.ItemIDs, item) {
			if _, err := e.inspectedZip(core.PrerequisiteSupplementPath(e.Root, d.ID, s), s.Attachment); err == nil {
				return true
			}
		}
	}
	return false
}

func (e *Engine) prerequisiteContext(d core.Demand) PrerequisiteContext {
	p := e.currentProduct(d)
	out := PrerequisiteContext{Prerequisites: d.Prerequisites, Selection: d.DatabaseSelection, Profiles: core.PublicDatabaseProfiles(p.DatabaseProfiles), Supplements: d.Supplements, Dismissed: d.DismissedPrerequisites, Ready: true, Problems: []string{}}
	if out.Dismissed == nil {
		out.Dismissed = []core.DismissedPrerequisite{}
	}
	out.Status = d.Status
	profiles := map[string]bool{}
	if core.PrerequisitesOpen(d) {
		for _, it := range d.Prerequisites.Items {
			if it.Kind == "file" {
				if !e.supplementReady(d, it.ID) {
					out.Problems = append(out.Problems, "Envie o material solicitado: "+it.Reference+".")
				}
				continue
			}
			if outsideDatabase(p, it.Reference, it.ProfileID) {
				// Decision 109: nothing to register. Only the analysis waits for it; an item another
				// stage opened goes away with the new check, which goes on without it.
				if d.Prerequisites.Stage == core.Analysis {
					switch it.Cause {
					case core.CauseOutside:
						out.Problems = append(out.Problems, it.Reference+": a análise não conseguiu consultar a base, citada no pedido e fora do cadastro. Informe numa orientação onde a base fica (servidor e caminho; nunca a senha) e peça uma nova conferência, ou dispense o item.")
					case core.CauseUnproven:
						out.Problems = append(out.Problems, it.Reference+": a análise não registrou o comando e o resultado da consulta à base fora do cadastro. Peça uma nova conferência com uma orientação para registrar a consulta no próprio item da base, ou dispense o item.")
					}
				}
				continue
			}
			profile, ok := p.DatabaseProfileForAlias(it.Reference)
			if !ok && len(p.DatabaseProfiles) == 0 {
				out.Problems = append(out.Problems, it.Reference+": o produto não tem bases autorizadas cadastradas. Cadastre a base, ou peça uma nova conferência com uma orientação: sem cadastro, a etapa segue com o ambiente comum do produto.")
				continue
			}
			if !ok {
				out.Problems = append(out.Problems, "Cadastre a base solicitada, ou corrija o nome para uma base ou apelido cadastrado: "+it.Reference+".")
				continue
			}
			profiles[profile.ID] = true
			// The registration may be ready while the stage still could not prove access.
			switch it.Cause {
			case core.CauseUnavailable:
				out.Problems = append(out.Problems, it.Reference+": a etapa declarou a base indisponível. Confira se a base responde (rede, servidor e credenciais do cadastro) e peça uma nova conferência dizendo o que foi verificado.")
				continue
			case core.CauseUnproven:
				out.Problems = append(out.Problems, it.Reference+": a etapa não registrou o comando e o resultado da conferência da base. Peça uma nova conferência com uma orientação para registrar, no próprio item da base, a consulta que identifica a base conectada.")
				continue
			}
			_, _, err := e.profileEnvironment(p, &core.DatabaseSelection{ProfileID: profile.ID, Reference: it.Reference})
			if err != nil {
				out.Problems = append(out.Problems, it.Reference+": "+err.Error()+".")
			}
		}
	} else if d.DatabaseSelection != nil {
		_, _, err := e.profileEnvironment(p, d.DatabaseSelection)
		if err != nil {
			out.Problems = append(out.Problems, err.Error())
		}
	}
	if len(profiles) > 1 {
		out.Problems = append(out.Problems, "Esta demanda exige múltiplas bases; esta versão executa uma única base por demanda. É necessária uma definição humana do pedido.")
	}
	out.Ready = len(out.Problems) == 0
	return out
}

func (e *Engine) PrerequisiteContext(id string) (PrerequisiteContext, error) {
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return PrerequisiteContext{}, err
	}
	return e.prerequisiteContext(d), nil
}

func (e *Engine) AppendPrerequisiteSupplement(id string, revision int64, itemIDs []string, meta core.Attachment, actor Actor, commit func(string) error) (core.Demand, error) {
	if actor.Kind == ActorCoordinator || !core.Contains(actor.Permissions, core.PermDemandsCreate) {
		return core.Demand{}, ErrForbidden
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if _, busy := e.active[id]; busy {
		return d, ErrPrerequisiteInUse
	}
	if d.Status != core.PrerequisitesPending || !core.PrerequisitesOpen(d) {
		return d, ErrNoPrerequisites
	}
	if revision != d.Prerequisites.Revision {
		return d, ErrPrerequisiteRevision
	}
	if len(itemIDs) == 0 || len(d.Supplements) >= core.MaxPrerequisiteSupplements || commit == nil || meta.SHA256 == "" {
		return d, ErrPrerequisiteItem
	}
	var total, uncompressed int64
	var files int
	for _, prior := range d.Supplements {
		total += prior.Attachment.Size
		uncompressed += prior.Attachment.Uncompressed
		files += prior.Attachment.Files
		if prior.Attachment.SHA256 == meta.SHA256 && core.CaseDigest(prior.ItemIDs) == core.CaseDigest(itemIDs) {
			return d, ErrPrerequisiteItem
		}
	}
	limits := attachment.FromEnv()
	if total+meta.Size > 2*limits.MaxZip || uncompressed+meta.Uncompressed > 2*limits.MaxUncompressed || files+meta.Files > 2*limits.MaxFiles {
		return d, ErrPrerequisiteItem
	}
	seen := map[string]bool{}
	for _, id := range itemIDs {
		found := false
		for _, it := range d.Prerequisites.Items {
			if it.ID == id && it.Kind == "file" {
				found = true
			}
		}
		if !found || seen[id] {
			return d, ErrPrerequisiteItem
		}
		seen[id] = true
	}
	meta.ID, meta.By, meta.At = core.ID(), actor.By(), core.Now()
	s := core.PrerequisiteSupplement{Attachment: meta, ItemIDs: append([]string{}, itemIDs...)}
	dest := core.PrerequisiteSupplementPath(e.Root, d.ID, s)
	keep := false
	defer func() {
		if !keep {
			os.Remove(dest)
		}
	}()
	if err := commit(dest); err != nil {
		return d, err
	}
	if _, err := e.inspectedZip(dest, meta); err != nil {
		return d, err
	}
	d.Supplements = append(d.Supplements, s)
	d.Prerequisites.Revision++
	d.UpdatedAt = core.Now()
	d.Prerequisites.UpdatedAt = d.UpdatedAt
	if err := e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	keep = true
	err := e.Store.Event(id, "prerequisite_supplement", actor.By()+" enviou material complementar para conferência: "+meta.Name+". O pedido original permanece o mesmo.")
	return d, err
}

func (e *Engine) RecheckPrerequisites(id string, revision int64, text, by string) (core.Demand, error) {
	text, err := core.CleanDecisionText(text, false)
	if err != nil {
		return core.Demand{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err = e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if _, busy := e.active[id]; busy {
		return d, ErrPrerequisiteInUse
	}
	if d.Status != core.PrerequisitesPending || !core.PrerequisitesOpen(d) {
		return d, ErrNoPrerequisites
	}
	b := d.Prerequisites
	if b.Revision != revision {
		return d, ErrPrerequisiteRevision
	}
	view := e.prerequisiteContext(d)
	facts := e.prerequisiteFacts(d)
	clarified := text != "" && text != b.LastText
	if !clarified && (!view.Ready || facts == b.LastFacts) {
		return d, ErrPrerequisiteNotReady
	}
	p := e.currentProduct(d)
	for _, it := range b.Items {
		if !view.Ready {
			break
		}
		if it.Kind == "database" && !outsideDatabase(p, it.Reference, it.ProfileID) {
			profile, ok := p.DatabaseProfileForAlias(it.Reference)
			if !ok {
				return d, ErrPrerequisiteNotReady
			}
			d.DatabaseSelection = &core.DatabaseSelection{ProfileID: profile.ID, Reference: it.Reference, SelectedAt: core.Now()}
		}
	}
	b.State, b.RecheckedBy, b.RecheckedAt = "checking", by, core.Now()
	b.LastText = text
	b.LastFacts = e.prerequisiteFacts(d)
	b.Revision++
	b.UpdatedAt = b.RecheckedAt
	d.Stage = b.Stage
	if d.Stage == core.Review {
		d.Stage = core.Testing
	}
	b.ResumeStage = d.Stage
	d.Status, d.Error = "queued", ""
	d.TestedSHA, d.ReviewedSHA, d.DecisionValidationRunID = "", "", ""
	if text != "" {
		d.HumanNotes = append(d.HumanNotes, core.HumanNote{By: by, At: b.RecheckedAt, Text: text})
	}
	grantAttempt(&d)
	d.UpdatedAt = b.RecheckedAt
	if err = e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	if k, ok := e.Runner.(runner.Keeper); ok {
		k.Release(id)
	}
	return d, e.Store.Event(id, "prerequisites_recheck", by+" pediu nova conferência dos pré-requisitos na etapa de "+stageLabels[d.Stage]+". A disponibilidade ainda precisa ser comprovada.")
}

// DismissPrerequisites is a person's decision that items nobody can provide stop
// being asked for. It never verifies a database, supplies material or approves:
// without remaining items the demand goes back to the stage that stopped.
func (e *Engine) DismissPrerequisites(id string, revision int64, itemIDs []string, text string, actor Actor) (core.Demand, error) {
	if actor.Kind != ActorHuman || actor.Conversation || !core.Contains(actor.Permissions, core.PermDemandsDecide) {
		return core.Demand{}, ErrForbidden
	}
	text, err := core.CleanDecisionText(text, true)
	if err != nil {
		return core.Demand{}, err
	}
	// Decide records who decided and by which way, the attempt against the stop and the answer to
	// its question; the question stays open while items remain (the demand is at the same stop).
	var d core.Demand
	err = e.Decide(id, actor, core.Decision(core.ActDismissPrerequisites, id, 0, text, nil), func() error {
		var err error
		d, _, err = e.dismissPrerequisites(id, revision, itemIDs, text, actor)
		return err
	})
	return d, err
}

func (e *Engine) dismissPrerequisites(id string, revision int64, itemIDs []string, text string, actor Actor) (core.Demand, bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, false, err
	}
	if _, busy := e.active[id]; busy {
		return d, false, ErrPrerequisiteInUse
	}
	if d.Status != core.PrerequisitesPending || !core.PrerequisitesOpen(d) || d.Prerequisites.State != "pending" {
		return d, false, ErrNoPrerequisites
	}
	b := d.Prerequisites
	if b.Revision != revision {
		return d, false, ErrPrerequisiteRevision
	}
	if len(itemIDs) == 0 || len(itemIDs) > core.MaxPrerequisites {
		return d, false, ErrPrerequisiteItem
	}
	chosen := map[string]bool{}
	for _, it := range itemIDs {
		if chosen[it] {
			return d, false, ErrPrerequisiteItem
		}
		chosen[it] = true
	}
	now, by := core.Now(), actor.By()
	var remaining []core.PrerequisiteItem
	var names []string
	for _, it := range b.Items {
		if !chosen[it.ID] {
			remaining = append(remaining, it)
			continue
		}
		delete(chosen, it.ID)
		names = append(names, it.Reference)
		d.DismissedPrerequisites = append(d.DismissedPrerequisites, core.DismissedPrerequisite{Item: it, By: by, At: now, Text: text})
	}
	if len(chosen) > 0 {
		return d, false, ErrPrerequisiteItem
	}
	b.Items, b.Revision, b.UpdatedAt = remaining, b.Revision+1, now
	d.HumanNotes = append(d.HumanNotes, core.HumanNote{By: by, At: now, Text: text})
	closed := len(remaining) == 0
	msg := by + " dispensou " + map[bool]string{true: "o pré-requisito ", false: "os pré-requisitos "}[len(names) == 1] + strings.Join(names, ", ") + ": " + text + ". A dispensa não confere a base, não fornece material nem aprova a demanda."
	if closed {
		b.State, b.ResolvedAt = "resolved", now
		d.Stage = b.Stage
		if d.Stage == core.Review {
			d.Stage = core.Testing
		}
		b.ResumeStage = d.Stage
		d.Status, d.Error = "queued", ""
		d.TestedSHA, d.ReviewedSHA, d.DecisionValidationRunID = "", "", ""
		grantAttempt(&d)
		msg += " Sem outros itens, a demanda volta à fila na etapa de " + stageLabels[d.Stage] + "."
	}
	d.UpdatedAt = now
	if err := e.Store.Put("demand", id, d); err != nil {
		return d, false, err
	}
	if closed {
		if k, ok := e.Runner.(runner.Keeper); ok {
			k.Release(id)
		}
	}
	return d, closed, e.Store.Event(id, "prerequisite_dismissed", msg)
}

// holdPrerequisites stops the demand for items found outside an evaluated report;
// the older unanswered items are kept.
func (e *Engine) holdPrerequisites(d *core.Demand, r core.Run, items []core.PrerequisiteItem) {
	e.holdItems(d, r, items, true)
}

// holdEvaluated stops the demand for what evaluatePrerequisites returned: that list
// already carries the older items still unresolved, so a resolved one leaves the
// block instead of coming back with its old text.
func (e *Engine) holdEvaluated(d *core.Demand, r core.Run, items []core.PrerequisiteItem) {
	e.holdItems(d, r, items, false)
}

func (e *Engine) holdItems(d *core.Demand, r core.Run, items []core.PrerequisiteItem, keep bool) {
	now := core.Now()
	b := d.Prerequisites
	if b == nil || b.State == "resolved" {
		b = &core.PrerequisiteBlock{ID: core.ID(), Revision: 1, Stage: d.Stage, CreatedAt: now}
	} else {
		b.Revision++
		// A new availability failure never erases an older unanswered input.
		known := map[string]bool{}
		for _, it := range items {
			known[it.ID] = true
		}
		for _, it := range b.Items {
			if keep && !known[it.ID] {
				items = append(items, it)
				known[it.ID] = true
			}
		}
	}
	b.State, b.RunID, b.Items, b.UpdatedAt = "pending", r.ID, items, now
	b.LastFacts = e.prerequisiteFacts(*d)
	if r.InputBinding != nil {
		p := e.currentProduct(*d)
		_, profile, _ := e.profileEnvironment(p, d.DatabaseSelection)
		if r.InputBinding.CommonRevision != p.TestEnvironmentRevision || profile != nil && r.InputBinding.ProfileRevision != profile.Revision {
			b.LastFacts = core.CaseDigest(r.InputBinding)
		}
	}
	d.Prerequisites = b
	d.Status, d.Error = core.PrerequisitesPending, ""
	d.TestedSHA, d.ReviewedSHA, d.DecisionValidationRunID = "", "", ""
	e.waitHuman(*d, core.PrerequisitesPending, core.PrerequisiteMessage(*d))
}

// fileInput verifies the immutable origin. The agent's returned workspace is
// deliberately never consulted, so a newly invented fixture cannot fill a gap.
func (e *Engine) fileInput(ctx context.Context, d core.Demand, n core.FileNeed) (string, error) {
	if n.Source == "missing" {
		return "", errors.New("arquivo de entrada ausente; envie o material solicitado")
	}
	if n.Source == "repository" {
		origin := d.BaseSHA
		if core.TestOnly(d) && d.Test != nil {
			origin = d.Test.HeadSHA
		}
		if origin == "" {
			origin = d.CandidateSHA
		}
		if d.Workspace == "" || origin == "" {
			return "", errors.New("arquivo não comprovado no snapshot de origem")
		}
		mode, err := gitops.Run(ctx, d.Workspace, "", "", nil, "ls-tree", origin, "--", n.Path)
		if err != nil || !strings.HasPrefix(string(mode), "100") {
			return "", errors.New("arquivo não encontrado no snapshot de origem")
		}
		size, err := gitops.Run(ctx, d.Workspace, "", "", nil, "cat-file", "-s", origin+":"+n.Path)
		nbytes, parse := strconv.ParseInt(strings.TrimSpace(string(size)), 10, 64)
		if err != nil || parse != nil || nbytes < 0 || nbytes > attachment.FromEnv().MaxZip {
			return "", errors.New("arquivo do snapshot excede o limite de conferência")
		}
		data, err := gitops.Run(ctx, d.Workspace, "", "", nil, "show", origin+":"+n.Path)
		if err != nil {
			return "", errors.New("arquivo não lido no snapshot de origem")
		}
		return fmt.Sprintf("%x", sha256.Sum256([]byte(data))), nil
	}
	var meta *core.Attachment
	var file string
	if n.Source == "attachment" {
		meta = d.Attachment
		file = core.AttachmentPath(e.Root, d)
	}
	if n.Source == "supplement" {
		for _, s := range d.Supplements {
			if s.Attachment.ID == n.SupplementID {
				m := s.Attachment
				meta = &m
				file = core.PrerequisiteSupplementPath(e.Root, d.ID, s)
				break
			}
		}
	}
	if meta == nil {
		return "", errors.New("origem do arquivo não está disponível nesta demanda")
	}
	got, err := e.inspectedZip(file, *meta)
	if err != nil {
		return "", err
	}
	found := false
	for _, entry := range got.Entries {
		if entry.Name == n.Path {
			found = true
		}
	}
	if !found {
		return "", errors.New("arquivo declarado não existe no inventário do material recebido")
	}
	z, err := zip.OpenReader(file)
	if err != nil {
		return "", errors.New("material recebido ilegível")
	}
	defer z.Close()
	for _, entry := range z.File {
		if strings.ReplaceAll(entry.Name, "\\", "/") == n.Path {
			f, err := entry.Open()
			if err != nil {
				return "", errors.New("arquivo recebido ilegível")
			}
			defer f.Close()
			h := sha256.New()
			_, err = io.Copy(h, f)
			if err != nil {
				return "", errors.New("arquivo recebido corrompido")
			}
			return fmt.Sprintf("%x", h.Sum(nil)), nil
		}
	}
	return "", errors.New("arquivo não encontrado no material recebido")
}

// evaluatePrerequisites returns missing inputs, or a first selection requiring
// another run (also the replacement of a selection the controller made before the
// run). A nil legacy report cannot discharge an existing hold/binding.
// Only an unavailable database, a registration/vault problem, or a passed report
// without the check recorded in the item hold the demand; otherwise the verdict
// follows its normal path. The list includes the open items still unresolved.
func (e *Engine) evaluatePrerequisites(ctx context.Context, d core.Demand, r *core.Run, report core.Report) ([]core.PrerequisiteItem, *core.DatabaseSelection) {
	p := e.currentProduct(d)
	var missing []core.PrerequisiteItem
	var selection *core.DatabaseSelection
	if d.DatabaseSelection != nil {
		if _, _, err := e.profileEnvironment(p, d.DatabaseSelection); err != nil {
			missing = append(missing, databaseItem(d.DatabaseSelection.Reference, "A demanda deve usar a base selecionada.", "cadastro da base: "+err.Error(), d.DatabaseSelection.ProfileID, core.CauseVault))
		}
	}
	declared := report.Prerequisites
	if declared == nil {
		if core.PrerequisitesOpen(d) {
			missing = append(missing, d.Prerequisites.Items...)
		}
		return undismissed(d, missing), nil
	}
	catalog := len(p.DatabaseProfiles) > 0
	profiles := map[string]bool{}
	provenRefs, provenProfiles := map[string]bool{}, map[string]bool{}
	var needed []core.DatabaseNeed
	uncataloged := false
	// A database outside the catalog of a product that allows it (decisions 109 and 110): reached by
	// a stage (read by the analysis, used by the others to confirm the fix), unavailable to the
	// analysis, which asks where it is, or unavailable to a later stage, which goes on without it.
	var consulted, unreachedOutside []string
	// The references this run consulted, and the ones it could not, matched to the open items by the
	// name of the database in them (core.SameOutsideDatabase), not by the string.
	var provenOutside, unavailableOutside []string
	var outsideMissing []core.PrerequisiteItem
	for _, need := range declared.Databases {
		need = restorePublicDatabaseNeed(d, p, *r, need, runner.TestEnvFrom(ctx))
		ref, state := need.Reference, need.State()
		if state == core.DatabaseNotNeeded {
			// A round that does not use the database never holds nor selects.
			continue
		}
		if outsideDatabase(p, ref, need.ProfileID) {
			// Decision 109: never a selection, never one of "multiple databases".
			switch {
			case need.Proven():
				provenOutside = append(provenOutside, ref)
				consulted = append(consulted, ref)
			case state == core.DatabaseUnavailable && d.Stage == core.Analysis:
				// The analysis is the moment to ask where the database is.
				said := need.CheckResult
				if strings.TrimSpace(said) == "" {
					said = need.Reason
				}
				// The item goes to the panel and to the notices: the public name, not an address. An open
				// item of the same database, written another way, gives way to this one.
				unavailableOutside = append(unavailableOutside, ref)
				if name := core.OutsideDatabaseName(ref); name != "" {
					ref = name
				}
				outsideMissing = append(outsideMissing, databaseItem(ref, need.Reason, "a análise não conseguiu consultar a base, citada no pedido e fora do cadastro: "+clip(said, 300)+"; informe numa orientação onde a base fica e peça uma nova conferência, ou dispense o item", "", core.CauseOutside))
			case state == core.DatabaseUnavailable:
				// A later stage goes on with the database of the demand and says in its report what
				// it could not confirm there (decision 110): no hold after the analysis.
				unreachedOutside = append(unreachedOutside, ref)
			}
			continue
		}
		needed = append(needed, need)
		if !catalog {
			// Without a catalog the stage uses the common environment (decision of the
			// rollout): nothing to register, so nothing to wait for.
			uncataloged = true
			if need.Proven() {
				provenRefs[ref] = true
			}
			continue
		}
		profile, ok := p.DatabaseProfileForAlias(ref)
		if !ok || need.ProfileID != "" && profile.ID != need.ProfileID {
			missing = append(missing, databaseItem(ref, need.Reason, "base não cadastrada: o nome não corresponde a nenhuma base autorizada do produto nem a um apelido, ou o perfil indicado é outro; cadastre a base ou corrija o nome", need.ProfileID, core.CauseUncataloged))
			continue
		}
		profiles[profile.ID] = true
		next := &core.DatabaseSelection{ProfileID: profile.ID, Reference: ref, RunID: r.ID, SelectedAt: core.Now()}
		if _, _, err := e.profileEnvironment(p, next); err != nil {
			missing = append(missing, databaseItem(ref, need.Reason, "cadastro da base: "+err.Error()+"; complete as variáveis e os valores da base no cadastro", profile.ID, core.CauseVault))
			continue
		}
		if d.DatabaseSelection != nil && d.DatabaseSelection.ProfileID != profile.ID {
			if d.DatabaseSelection.Automatic() {
				// The controller's choice before the run is provisional: the stage replaces it
				// once, like a first selection, and the run is repeated with that profile.
				selection = next
				continue
			}
			missing = append(missing, databaseItem(ref, need.Reason, "a etapa pediu uma base diferente da já selecionada nesta demanda; uma pessoa deve conferir antes de mudar", profile.ID, core.CauseSelection))
			continue
		}
		switch {
		case d.DatabaseSelection == nil || r.InputBinding == nil || r.InputBinding.ProfileID != profile.ID:
			selection = next
		case r.InputBinding.ProfileRevision != profile.Revision || r.InputBinding.CommonRevision != p.TestEnvironmentRevision:
			missing = append(missing, databaseItem(ref, need.Reason, "o cadastro da base mudou durante a execução; peça uma nova conferência com o ambiente atual", profile.ID, core.CauseChanged))
		case state == core.DatabaseUnavailable:
			said := need.CheckResult
			if strings.TrimSpace(said) == "" {
				said = need.Reason
			}
			missing = append(missing, databaseItem(ref, need.Reason, "a etapa declarou a base indisponível: "+clip(said, 300)+"; confira o acesso à base e peça uma nova conferência", profile.ID, core.CauseUnavailable))
		case need.Proven():
			provenRefs[ref], provenProfiles[profile.ID] = true, true
		case report.Verdict == "passed":
			missing = append(missing, databaseItem(ref, need.Reason, "o parecer declarou a base conferida sem registrar o comando e o resultado da conferência", profile.ID, core.CauseUnproven))
		}
	}
	if len(profiles) > 1 {
		missing = nil
		for _, n := range needed {
			missing = append(missing, databaseItem(n.Reference, n.Reason, "múltiplas bases são necessárias; esta versão executa uma única base por demanda", n.ProfileID, core.CauseMultiple))
		}
		selection = nil
	}
	missing = append(missing, outsideMissing...)
	if uncataloged {
		e.uncatalogedNotice(d)
	}
	for _, ref := range consulted {
		e.outsideReachedNotice(d, ref)
	}
	if len(unreachedOutside) > 0 {
		e.outsideUnreachedNotice(d, unreachedOutside[0])
	}
	for _, need := range declared.Files {
		if hash, err := e.fileInput(ctx, d, need); err != nil {
			missing = append(missing, prerequisiteItem("file", need.Reference, need.Reason, err.Error(), ""))
		} else {
			r.VerifiedInputs = append(r.VerifiedInputs, core.FileInputIdentity{Source: need.Source, Path: need.Path, SupplementID: need.SupplementID, SHA256: hash})
		}
	}
	if core.PrerequisitesOpen(d) {
		// Omission never resolves an open item: a database needs its check recorded,
		// a file its origin verified. A product without a catalog has nothing to wait for.
		known := map[string]bool{}
		for _, it := range missing {
			known[it.ID] = true
		}
		for _, it := range d.Prerequisites.Items {
			found := false
			if it.Kind == "file" {
				for _, n := range declared.Files {
					if n.Reference == it.Reference {
						found = true
					}
				}
			} else {
				found = !catalog || provenRefs[it.Reference] || it.ProfileID != "" && provenProfiles[it.ProfileID] || d.DatabaseSelection != nil && provenProfiles[d.DatabaseSelection.ProfileID]
				if outsideDatabase(p, it.Reference, it.ProfileID) {
					// Decision 109: only the analysis waits for a database outside the catalog (an
					// item opened before the option was turned on, or by an earlier analysis); it
					// closes with the consultation of that database recorded in the item, never by
					// omission nor by the check of the database of the demand.
					found = d.Stage != core.Analysis || anySameOutside(provenOutside, it.Reference) || anySameOutside(unavailableOutside, it.Reference)
					if !found && !known[it.ID] {
						it = databaseItem(it.Reference, it.Reason, "a nova conferência não registrou, no próprio item, o comando e o resultado da consulta à base fora do cadastro; o item continua aberto", "", core.CauseUnproven)
					}
				}
			}
			if !found && !known[it.ID] {
				if it.Kind != "file" {
					// The registration may have been fixed since the item was written: say what is
					// missing now, not the old reason (the panel would read "ready" and still wait).
					if profile, ok := p.DatabaseProfileForAlias(it.Reference); ok {
						if _, _, err := e.profileEnvironment(p, &core.DatabaseSelection{ProfileID: profile.ID, Reference: it.Reference}); err == nil {
							it = databaseItem(it.Reference, it.Reason, "a nova conferência não registrou o comando e o resultado da consulta que identifica a base; o item continua aberto", profile.ID, core.CauseUnproven)
						}
					}
				}
				missing = append(missing, it)
				known[it.ID] = true
			}
		}
	}
	missing = undismissed(d, missing)
	if len(missing) > 0 {
		selection = nil
	}
	return missing, selection
}

func databaseItem(reference, reason, detail, profile, cause string) core.PrerequisiteItem {
	it := prerequisiteItem("database", reference, reason, detail, profile)
	it.Cause = cause
	return it
}

// undismissed drops what a person dismissed: such an item never comes back.
func undismissed(d core.Demand, items []core.PrerequisiteItem) []core.PrerequisiteItem {
	var out []core.PrerequisiteItem
	for _, it := range items {
		if !core.PrerequisiteDismissed(d, it.ID) {
			out = append(out, it)
		}
	}
	return out
}

// uncatalogedNotice records once per demand that a database was declared in a
// product without authorized databases, and that the stage went on.
func (e *Engine) uncatalogedNotice(d core.Demand) {
	if _, found, err := e.Store.LastEventBefore(d.ID, "prerequisites_uncataloged", math.MaxInt64); err != nil || found {
		return
	}
	e.Store.Event(d.ID, "prerequisites_uncataloged", "O produto não tem bases autorizadas cadastradas: a etapa declarou uma base e seguiu com o ambiente comum do produto, sem seleção nem conferência pelo cadastro. Cadastre as bases do produto para que a demanda use um perfil próprio.")
}

// outsideDatabase says a database a stage declared, or an open item names, is outside the catalog
// of a product whose privacy section lets its stages reach one (decisions 109 and 110):
// no name or alias of the catalog and no profile of it named. Without a catalog (decision 77) or
// with the option off, nothing is outside: the rules of before hold.
func outsideDatabase(p core.Product, reference, profileID string) bool {
	if !p.OutsideDatabases() || len(p.DatabaseProfiles) == 0 || core.ValidateDatabaseProfiles(p.DatabaseProfiles) != nil {
		return false
	}
	if _, ok := p.DatabaseProfileForAlias(reference); ok {
		return false
	}
	// A sentence or a path that names a catalog database is that database, not one outside.
	for _, key := range core.OutsideDatabaseKeys(reference) {
		if _, ok := p.DatabaseProfileForAlias(key); ok {
			return false
		}
	}
	for _, profile := range p.DatabaseProfiles {
		if profileID != "" && profile.ID == profileID {
			return false
		}
	}
	return true
}

// anySameOutside says one of refs names the same database outside the catalog as reference.
func anySameOutside(refs []string, reference string) bool {
	for _, r := range refs {
		if core.SameOutsideDatabase(r, reference) {
			return true
		}
	}
	return false
}

// outsideReachedNotice records that a stage reached a database outside the catalog: the analysis
// that consulted it, read only, once per database per demand (prerequisite_outside_consulted), or a
// later stage that used it to confirm the fix, once per database per stage of the demand
// (prerequisite_outside_used; decision 110). Only its public name: never the address, path, user or
// password. The same database written another way (with or without .FDB, a path, a sentence) is the
// same database.
func (e *Engine) outsideReachedNotice(d core.Demand, reference string) {
	kind, message, read := "prerequisite_outside_consulted", outsideConsultedMessage, outsideConsultedName
	used := core.OutsideDatabaseWrites(d.Stage)
	if used {
		kind, message, read = "prerequisite_outside_used", outsideUsedMessage, outsideUsedName
	}
	name := core.OutsideDatabaseName(reference)
	events, err := e.Store.EventsBefore(d.ID, 0, kind, 500)
	if err != nil {
		return
	}
	for _, ev := range events {
		if used && !strings.HasPrefix(ev.Message, outsideStagePrefix(d.Stage)) {
			continue
		}
		if recorded, ok := read(ev.Message); ok && (recorded == "" && name == "" || recorded != "" && core.SameOutsideDatabase(recorded, reference)) {
			return
		}
	}
	e.Store.Event(d.ID, kind, message(d.Stage, name))
}

// The messages of prerequisite_outside_consulted and prerequisite_outside_used and their reading
// back, side by side: the events keep no other field, so the database an event names and the stage
// that wrote it (for the one notice per database) are read from the text. Change them together
// (TestOutsideConsultedMessageReadsBack).
const (
	outsideConsultedNamed   = " consultou a base "
	outsideConsultedUnnamed = " consultou uma base citada no pedido e fora do cadastro"
	outsideUsedNamed        = " usou a base "
	outsideUsedUnnamed      = " usou uma base citada no pedido e fora do cadastro"
	outsideNameEnd          = ", citada no pedido e fora do cadastro,"
	outsideNotTheDemands    = " Ela não é a base da demanda: os testes automatizados e as verificações oficiais continuam nas bases cadastradas."
)

// outsideStagePrefix starts every message a stage writes about a database outside the catalog.
func outsideStagePrefix(stage core.Stage) string {
	if stage == core.Triage {
		return "A triagem do card " // the deep one (decision 114)
	}
	return "A etapa de " + stageLabels[stage] + " "
}

// outsideConsultedMessage is the text of the event of the analysis; name is the public name, "" for
// none.
func outsideConsultedMessage(stage core.Stage, name string) string {
	what := outsideConsultedUnnamed
	if name != "" {
		what = outsideConsultedNamed + name + outsideNameEnd
	}
	return strings.TrimSuffix(outsideStagePrefix(stage), " ") + what + " só para leitura, pela opção de privacidade do produto." + outsideNotTheDemands
}

// outsideConsultedName reads back the public name an event of outsideConsultedMessage names ("" for
// one without a name); ok is false for a message it did not write.
func outsideConsultedName(message string) (string, bool) {
	return outsideMessageName(message, outsideConsultedNamed, outsideConsultedUnnamed)
}

// outsideUsedMessage is the text of the event of a stage that used the database to confirm the fix.
func outsideUsedMessage(stage core.Stage, name string) string {
	what := outsideUsedUnnamed
	if name != "" {
		what = outsideUsedNamed + name + outsideNameEnd
	}
	return strings.TrimSuffix(outsideStagePrefix(stage), " ") + what + " para conferir a correção, pela opção de privacidade do produto; nessa base a etapa pode gravar." + outsideNotTheDemands
}

// outsideUsedName reads back the public name an event of outsideUsedMessage names.
func outsideUsedName(message string) (string, bool) {
	return outsideMessageName(message, outsideUsedNamed, outsideUsedUnnamed)
}

func outsideMessageName(message, named, unnamed string) (string, bool) {
	if _, rest, found := strings.Cut(message, named); found {
		name, _, closed := strings.Cut(rest, outsideNameEnd)
		return name, closed && name != ""
	}
	return "", strings.Contains(message, unnamed)
}

// outsideUnreachedNotice records, once per stage of the demand, that a stage after the analysis
// could not reach the database outside the catalog: it goes on with the database of the demand and
// its report says what it could not confirm there (decision 110).
func (e *Engine) outsideUnreachedNotice(d core.Demand, reference string) {
	events, err := e.Store.EventsBefore(d.ID, 0, "prerequisite_outside_unreached", 500)
	if err != nil {
		return
	}
	for _, ev := range events {
		if strings.HasPrefix(ev.Message, outsideStagePrefix(d.Stage)) {
			return
		}
	}
	what := "uma base citada no pedido e fora do cadastro"
	if name := core.OutsideDatabaseName(reference); name != "" {
		what = "a base " + name + ", citada no pedido e fora do cadastro"
	}
	e.Store.Event(d.ID, "prerequisite_outside_unreached", outsideStagePrefix(d.Stage)+"não conseguiu acessar "+what+". A etapa não para por isso: segue com a base da demanda, e o parecer dela diz o que não pôde conferir na base do pedido.")
}

// Masking never exposes a value again. Only public catalog identifiers already
// present in the request or the controller's binding can be recovered, uniquely.
func restorePublicDatabaseNeed(d core.Demand, p core.Product, r core.Run, n core.DatabaseNeed, env runner.TestEnv) core.DatabaseNeed {
	if !strings.Contains(n.Reference, "[REDACTED]") && !strings.Contains(n.ProfileID, "[REDACTED]") {
		return n
	}
	text := requestText(d)
	if d.Prerequisites != nil {
		for _, it := range d.Prerequisites.Items {
			text += " " + it.Reference
		}
	}
	if d.DatabaseSelection != nil && r.InputBinding != nil && r.InputBinding.ProfileID == d.DatabaseSelection.ProfileID {
		text += " " + d.DatabaseSelection.Reference
	}
	tokens, originalTokens := databaseTokens(text)
	var match *core.DatabaseNeed
	for _, profile := range p.DatabaseProfiles {
		if n.ProfileID != profile.ID && security.Redact(profile.ID, env.Values()...) != n.ProfileID {
			continue
		}
		aliases := append([]string{profile.Name}, profile.Aliases...)
		for _, alias := range append([]string{}, aliases...) {
			key, _ := core.NormalizeDatabaseAlias(alias)
			if word := originalTokens[key]; word != "" {
				aliases = append(aliases, word)
			}
		}
		for _, alias := range aliases {
			key, _ := core.NormalizeDatabaseAlias(alias)
			if !tokens[key] || security.Redact(alias, env.Values()...) != n.Reference {
				continue
			}
			candidate := n
			candidate.Reference, candidate.ProfileID = alias, profile.ID
			if match != nil && match.ProfileID != candidate.ProfileID {
				return n
			}
			match = &candidate
		}
	}
	if match != nil {
		return *match
	}
	return n
}

// requestText is the request as the stages read it: title, description, acceptance
// criteria and the proposal a person approved.
func requestText(d core.Demand) string {
	text := d.Title + " " + d.Description + " " + d.Acceptance
	if d.Proposal != nil && d.Approved() {
		text += " " + core.JSON(d.Proposal.Proposal)
	}
	return text
}

// databaseTokens are the whole words of text that could name a catalog database, by
// their normalized key, with the spelling found in the text.
func databaseTokens(text string) (map[string]bool, map[string]string) {
	tokens, original := map[string]bool{}, map[string]string{}
	for _, word := range strings.FieldsFunc(text, func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c) && c != '_' && c != '-' && c != '.'
	}) {
		if normalized, err := core.NormalizeDatabaseAlias(strings.Trim(word, ".")); err == nil {
			tokens[normalized] = true
			original[normalized] = strings.Trim(word, ".")
		}
	}
	return tokens, original
}

// preselectStage says the run about to start is a stage that checks its prerequisites
// (Step reaches the stage run). Review is left out: a new selection there sends the
// demand back to testing (validateInputPublication), a run that did not happen before.
func preselectStage(d core.Demand) bool {
	if core.PrerequisitesOpen(d) && d.Prerequisites.State != "checking" {
		return false
	}
	return d.Stage == core.Analysis || d.Stage == core.Development || d.Stage == core.Testing
}

// preselectDatabase selects the demand's database before its environment is captured,
// when the choice is plain: the only catalog database the request or a person's notes
// name, or, when they name none, the product's default. Two named databases, none named
// without a default, or a profile incomplete in the vault select nothing: the stage
// declares, as before. The selection is provisional (evaluatePrerequisites). Returns the
// message of the database_selected event, recorded by the caller once the demand persists.
func (e *Engine) preselectDatabase(p core.Product, d *core.Demand) string {
	if d.DatabaseSelection != nil || len(p.DatabaseProfiles) == 0 || !preselectStage(*d) {
		return ""
	}
	text := requestText(*d)
	for _, n := range d.HumanNotes {
		text += " " + n.Text
	}
	tokens, _ := databaseTokens(text)
	var selection *core.DatabaseSelection
	for _, profile := range p.DatabaseProfiles {
		for _, alias := range append([]string{profile.Name}, profile.Aliases...) {
			key, err := core.NormalizeDatabaseAlias(alias)
			if err != nil || !tokens[key] {
				continue
			}
			if selection != nil && selection.ProfileID != profile.ID {
				return ""
			}
			if selection == nil {
				selection = &core.DatabaseSelection{ProfileID: profile.ID, Reference: alias, Origin: core.SelectionFromRequest}
			}
		}
	}
	if selection == nil {
		profile, ok := p.DefaultDatabaseProfile()
		if !ok {
			return ""
		}
		selection = &core.DatabaseSelection{ProfileID: profile.ID, Reference: profile.Name, Origin: core.SelectionFromDefault}
	}
	if _, _, err := e.profileEnvironment(p, selection); err != nil {
		return ""
	}
	selection.SelectedAt = core.Now()
	d.DatabaseSelection = selection
	why := "citada no pedido"
	if selection.Origin == core.SelectionFromDefault {
		why = "base padrão do produto; o pedido não cita nenhuma base cadastrada"
	}
	return "Base autorizada selecionada automaticamente antes da execução: " + selection.Reference + " (perfil " + selection.ProfileID + "), " + why + ". A seleção é provisória: a etapa confere a base e pode trocá-la uma vez por outra base cadastrada que o pedido exija."
}

var errPrerequisiteInputsChanged = errors.New("o ambiente ou material da demanda exige nova validação")

// Called before review/publication, and again under the product registration
// barrier immediately before an external publication effect.
func (e *Engine) validateInputPublication(d *core.Demand) error {
	if d.DatabaseSelection == nil && len(d.Supplements) == 0 && d.TestedInputs == nil && d.ReviewedInputs == nil {
		return nil
	}
	p := e.currentProduct(*d)
	_, profile, err := e.profileEnvironment(p, d.DatabaseSelection)
	if err != nil {
		if d.DatabaseSelection == nil {
			d.Status, d.Error = "failed", err.Error()
			d.TestedSHA, d.ReviewedSHA, d.DecisionValidationRunID = "", "", ""
			e.waitHuman(*d, "error", d.Error)
			return errPrerequisiteInputsChanged
		}
		ref, id := "ambiente de teste do produto", ""
		if d.DatabaseSelection != nil {
			ref, id = d.DatabaseSelection.Reference, d.DatabaseSelection.ProfileID
		}
		if d.Stage == core.Publish {
			d.Stage = core.Testing
		}
		e.holdPrerequisites(d, core.Run{Stage: d.Stage}, []core.PrerequisiteItem{databaseItem(ref, "Conservar o ambiente validado para a entrega.", "cadastro da base: "+err.Error(), id, core.CauseVault)})
		return errPrerequisiteInputsChanged
	}
	for _, s := range d.Supplements {
		if _, err := e.inspectedZip(core.PrerequisiteSupplementPath(e.Root, d.ID, s), s.Attachment); err != nil {
			if d.Stage == core.Publish {
				d.Stage = core.Testing
			}
			e.holdPrerequisites(d, core.Run{Stage: d.Stage}, []core.PrerequisiteItem{prerequisiteItem("file", s.Attachment.Name, "Conservar os arquivos validados para a entrega.", err.Error(), "")})
			return errPrerequisiteInputsChanged
		}
	}
	if d.Attachment != nil {
		if _, err := e.inspectedZip(core.AttachmentPath(e.Root, *d), *d.Attachment); err != nil {
			if d.Stage == core.Publish {
				d.Stage = core.Testing
			}
			e.holdPrerequisites(d, core.Run{Stage: d.Stage}, []core.PrerequisiteItem{prerequisiteItem("file", d.Attachment.Name, "Conservar o material original íntegro.", err.Error(), "")})
			return errPrerequisiteInputsChanged
		}
	}
	current := core.InputBinding{CommonRevision: p.TestEnvironmentRevision, MaterialDigest: core.PrerequisiteMaterialDigest(*d)}
	if profile != nil {
		current.ProfileID, current.ProfileRevision = profile.ID, profile.Revision
	}
	wrong := d.TestedInputs == nil || *d.TestedInputs != current
	if d.Stage == core.Publish && !core.TestOnly(*d) {
		wrong = wrong || d.ReviewedInputs == nil || *d.ReviewedInputs != current
	}
	if !wrong {
		return nil
	}
	d.Stage, d.Status, d.Error = core.Testing, "queued", ""
	d.TestedSHA, d.ReviewedSHA, d.DecisionValidationRunID = "", "", ""
	e.Store.Event(d.ID, "prerequisite_inputs_changed", "O ambiente ou material mudou desde a validação; testes e homologação serão repetidos no mesmo candidato.")
	return errPrerequisiteInputsChanged
}

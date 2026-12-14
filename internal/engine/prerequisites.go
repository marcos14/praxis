package engine

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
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
	return context.WithValue(ctx, reservedEnvironmentKey{}, reservedEnvironment{env: env, err: err, revision: p.TestEnvironmentRevision, binding: binding, profiles: core.PublicDatabaseProfiles(p.DatabaseProfiles)})
}

func (e *Engine) prerequisiteFacts(d core.Demand) string {
	p := e.currentProduct(d)
	return core.CaseDigest([]any{core.PublicDatabaseProfiles(p.DatabaseProfiles), p.TestEnvironmentRevision, d.DatabaseSelection, core.PrerequisiteMaterialDigest(d)})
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
	out := PrerequisiteContext{Prerequisites: d.Prerequisites, Selection: d.DatabaseSelection, Profiles: core.PublicDatabaseProfiles(p.DatabaseProfiles), Supplements: d.Supplements, Ready: true, Problems: []string{}}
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
			profile, ok := p.DatabaseProfileForAlias(it.Reference)
			if !ok {
				out.Problems = append(out.Problems, "Cadastre a base solicitada: "+it.Reference+".")
				continue
			}
			profiles[profile.ID] = true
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
		if it.Kind == "database" {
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

func (e *Engine) holdPrerequisites(d *core.Demand, r core.Run, items []core.PrerequisiteItem) {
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
			if !known[it.ID] {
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
// another run. A nil legacy report cannot discharge an existing hold/binding.
func (e *Engine) evaluatePrerequisites(ctx context.Context, d core.Demand, r *core.Run, report core.Report) ([]core.PrerequisiteItem, *core.DatabaseSelection) {
	p := e.currentProduct(d)
	var missing []core.PrerequisiteItem
	var selection *core.DatabaseSelection
	if d.DatabaseSelection != nil {
		if _, _, err := e.profileEnvironment(p, d.DatabaseSelection); err != nil {
			missing = append(missing, prerequisiteItem("database", d.DatabaseSelection.Reference, "A demanda deve usar a base selecionada.", err.Error(), d.DatabaseSelection.ProfileID))
		}
	}
	declared := report.Prerequisites
	if declared == nil {
		if core.PrerequisitesOpen(d) {
			return append(missing, d.Prerequisites.Items...), nil
		}
		return missing, nil
	}
	profiles := map[string]bool{}
	normalizedDatabases := append([]core.DatabaseNeed{}, declared.Databases...)
	for i, need := range declared.Databases {
		need = restorePublicDatabaseNeed(d, p, *r, need, runner.TestEnvFrom(ctx))
		normalizedDatabases[i] = need
		ref := need.Reference
		profile, ok := p.DatabaseProfileForAlias(ref)
		if !ok || need.ProfileID != "" && profile.ID != need.ProfileID {
			missing = append(missing, prerequisiteItem("database", ref, need.Reason, "base ausente, ambígua ou diferente do nome solicitado; corrija o cadastro", need.ProfileID))
			continue
		}
		profiles[profile.ID] = true
		next := &core.DatabaseSelection{ProfileID: profile.ID, Reference: ref, RunID: r.ID, SelectedAt: core.Now()}
		if _, _, err := e.profileEnvironment(p, next); err != nil {
			missing = append(missing, prerequisiteItem("database", ref, need.Reason, err.Error(), profile.ID))
			continue
		}
		if d.DatabaseSelection != nil && d.DatabaseSelection.ProfileID != profile.ID {
			missing = append(missing, prerequisiteItem("database", ref, need.Reason, "a seleção difere da base já usada; uma pessoa deve conferir antes de mudar", profile.ID))
			continue
		}
		if d.DatabaseSelection == nil || r.InputBinding == nil || r.InputBinding.ProfileID != profile.ID {
			selection = next
		} else if r.InputBinding.ProfileRevision != profile.Revision || r.InputBinding.CommonRevision != p.TestEnvironmentRevision {
			missing = append(missing, prerequisiteItem("database", ref, need.Reason, "o cadastro mudou durante a execução; confira novamente com o ambiente atual", profile.ID))
		} else if !need.Available || !prerequisiteQueryRecorded(report) {
			missing = append(missing, prerequisiteItem("database", ref, need.Reason, "a etapa não comprovou acesso à base solicitada; confira o cadastro e a disponibilidade", profile.ID))
		}
	}
	if d.DatabaseSelection != nil && !profiles[d.DatabaseSelection.ProfileID] {
		missing = append(missing, prerequisiteItem("database", d.DatabaseSelection.Reference, "Conferir a base já selecionada.", "o parecer não conferiu a base selecionada nesta execução", d.DatabaseSelection.ProfileID))
	}
	if len(profiles) > 1 {
		missing = nil
		for _, n := range declared.Databases {
			missing = append(missing, prerequisiteItem("database", n.Reference, n.Reason, "múltiplas bases são necessárias; esta versão executa uma única base por demanda", n.ProfileID))
		}
		selection = nil
	}
	for _, need := range declared.Files {
		if hash, err := e.fileInput(ctx, d, need); err != nil {
			missing = append(missing, prerequisiteItem("file", need.Reference, need.Reason, err.Error(), ""))
		} else {
			r.VerifiedInputs = append(r.VerifiedInputs, core.FileInputIdentity{Source: need.Source, Path: need.Path, SupplementID: need.SupplementID, SHA256: hash})
		}
	}
	if core.PrerequisitesOpen(d) {
		for _, it := range d.Prerequisites.Items {
			found := false
			if it.Kind == "file" {
				for _, n := range declared.Files {
					if n.Reference == it.Reference {
						found = true
					}
				}
			} else {
				for _, n := range normalizedDatabases {
					if n.Reference == it.Reference || d.DatabaseSelection != nil && n.ProfileID == d.DatabaseSelection.ProfileID {
						found = true
					}
				}
			}
			if !found {
				missing = append(missing, it)
			}
		}
	}
	if len(missing) > 0 {
		selection = nil
	}
	return missing, selection
}

func prerequisiteQueryRecorded(r core.Report) bool {
	for _, test := range r.Tests {
		if strings.TrimSpace(test.Command) != "" && test.Status == "passed" {
			return true
		}
	}
	return false
}

// Masking never exposes a value again. Only public catalog identifiers already
// present in the request or the controller's binding can be recovered, uniquely.
func restorePublicDatabaseNeed(d core.Demand, p core.Product, r core.Run, n core.DatabaseNeed, env runner.TestEnv) core.DatabaseNeed {
	if !strings.Contains(n.Reference, "[REDACTED]") && !strings.Contains(n.ProfileID, "[REDACTED]") {
		return n
	}
	text := d.Title + " " + d.Description + " " + d.Acceptance
	if d.Proposal != nil && d.Approved() {
		text += " " + core.JSON(d.Proposal.Proposal)
	}
	if d.Prerequisites != nil {
		for _, it := range d.Prerequisites.Items {
			text += " " + it.Reference
		}
	}
	if d.DatabaseSelection != nil && r.InputBinding != nil && r.InputBinding.ProfileID == d.DatabaseSelection.ProfileID {
		text += " " + d.DatabaseSelection.Reference
	}
	tokens := map[string]bool{}
	originalTokens := map[string]string{}
	for _, word := range strings.FieldsFunc(text, func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c) && c != '_' && c != '-' && c != '.'
	}) {
		if normalized, err := core.NormalizeDatabaseAlias(strings.Trim(word, ".")); err == nil {
			tokens[normalized] = true
			originalTokens[normalized] = strings.Trim(word, ".")
		}
	}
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
		e.holdPrerequisites(d, core.Run{Stage: d.Stage}, []core.PrerequisiteItem{prerequisiteItem("database", ref, "Conservar o ambiente validado para a entrega.", err.Error(), id)})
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

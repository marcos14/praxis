package core

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// PrerequisitesPending is the status of a demand waiting for required inputs.
const PrerequisitesPending = "prerequisites_pending"
const ActRecheckPrerequisites = "recheck_prerequisites"

// ActDismissPrerequisites names a person's dismissal of items (never the coordinator's). It is
// not in the catalog of actions: its route is the only way.
const ActDismissPrerequisites = "dismiss_prerequisites"
const PrerequisiteSupplementsDir = "anexos-complementares"
const MaxPrerequisites = 20
const MaxPrerequisiteSupplements = 10

// PrerequisiteReport declares needed inputs, never permission to skip evidence.
type PrerequisiteReport struct {
	Databases []DatabaseNeed `json:"databases"`
	Files     []FileNeed     `json:"files"`
}
type DatabaseNeed struct {
	Reference string `json:"reference"`
	ProfileID string `json:"profile_id"`
	Reason    string `json:"reason"`
	// Status is what the run did with the database; the check proves verified in the item.
	Status       string `json:"status,omitempty"`
	CheckCommand string `json:"check_command,omitempty"`
	CheckResult  string `json:"check_result,omitempty"`
	// Available is read only from reports recorded before Status existed.
	Available bool `json:"available,omitempty"`
}

// States of a declared database.
const (
	DatabaseVerified    = "verified"
	DatabaseUnavailable = "unavailable"
	DatabaseNotNeeded   = "not_needed"
)

// State is the effective state: Status, or the legacy boolean of an older report.
func (n DatabaseNeed) State() string {
	if n.Status != "" {
		return n.Status
	}
	if n.Available {
		return DatabaseVerified
	}
	return DatabaseUnavailable
}

// Proven says the item itself records the command and the result of the check.
func (n DatabaseNeed) Proven() bool {
	return n.State() == DatabaseVerified && strings.TrimSpace(n.CheckCommand) != "" && strings.TrimSpace(n.CheckResult) != ""
}

type FileNeed struct {
	Reference    string `json:"reference"`
	Reason       string `json:"reason"`
	Source       string `json:"source"`
	Path         string `json:"path"`
	SupplementID string `json:"supplement_id"`
}
type DatabaseSelection struct {
	ProfileID  string `json:"profile_id"`
	Reference  string `json:"reference"`
	RunID      string `json:"run_id"`
	SelectedAt string `json:"selected_at"`
	// Origin says how the controller chose it before the first run; empty is a selection
	// declared by a stage or made by a person.
	Origin string `json:"origin,omitempty"`
}

// Origins of a selection the controller made before the run. Such a selection is
// provisional: the stage may replace it once by another catalog database it declares.
const (
	SelectionFromRequest = "request"
	SelectionFromDefault = "default"
)

// Automatic says the controller chose the database before any stage declared it.
func (s *DatabaseSelection) Automatic() bool {
	return s != nil && (s.Origin == SelectionFromRequest || s.Origin == SelectionFromDefault)
}

type PrerequisiteItem struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Reference string `json:"reference"`
	Reason    string `json:"reason"`
	Detail    string `json:"detail"`
	ProfileID string `json:"profile_id,omitempty"`
	// Cause says what a person has to do; empty in items recorded before it existed.
	Cause string `json:"cause,omitempty"`
}

// Causes of a missing item.
const (
	CauseUncataloged = "uncataloged"
	CauseVault       = "vault"
	CauseUnavailable = "unavailable"
	CauseUnproven    = "unproven"
	CauseSelection   = "selection"
	CauseChanged     = "changed"
	CauseMultiple    = "multiple"
	// CauseOutside: the analysis could not consult a database outside the catalog that the
	// product lets it consult (decision 109); a person says where it is, or dismisses the item.
	CauseOutside = "outside"
)

// DismissedPrerequisite records a person's dismissal. It neither verifies a database nor
// approves anything: it only stops asking for the item.
type DismissedPrerequisite struct {
	Item PrerequisiteItem `json:"item"`
	By   string           `json:"by"`
	At   string           `json:"at"`
	Text string           `json:"text"`
}

func PrerequisiteDismissed(d Demand, id string) bool {
	for _, x := range d.DismissedPrerequisites {
		if x.Item.ID == id {
			return true
		}
	}
	return false
}

type PrerequisiteBlock struct {
	ID          string             `json:"id"`
	Revision    int64              `json:"revision"`
	State       string             `json:"state"`
	Stage       Stage              `json:"stage"`
	ResumeStage Stage              `json:"resume_stage"`
	RunID       string             `json:"run_id"`
	Items       []PrerequisiteItem `json:"items"`
	CreatedAt   string             `json:"created_at"`
	UpdatedAt   string             `json:"updated_at"`
	RecheckedBy string             `json:"rechecked_by,omitempty"`
	RecheckedAt string             `json:"rechecked_at,omitempty"`
	ResolvedAt  string             `json:"resolved_at,omitempty"`
	// LastFacts is a digest of public revisions and immutable material, not values.
	LastFacts string `json:"last_facts,omitempty"`
	LastText  string `json:"last_text,omitempty"`
}
type PrerequisiteSupplement struct {
	Attachment Attachment `json:"attachment"`
	ItemIDs    []string   `json:"item_ids"`
}

// InputBinding identifies the actual inputs of a run. It does not prove that
// mutable database state is equivalent between runs.
type InputBinding struct {
	ProfileID       string `json:"profile_id,omitempty"`
	ProfileRevision string `json:"profile_revision,omitempty"`
	CommonRevision  string `json:"common_revision,omitempty"`
	MaterialDigest  string `json:"material_digest,omitempty"`
}
type FileInputIdentity struct {
	Source       string `json:"source"`
	Path         string `json:"path"`
	SupplementID string `json:"supplement_id,omitempty"`
	SHA256       string `json:"sha256"`
}

func PrerequisitesOpen(d Demand) bool {
	return d.Prerequisites != nil && d.Prerequisites.State != "resolved"
}

func PrerequisiteSupplementPath(root, demandID string, s PrerequisiteSupplement) string {
	return filepath.Join(root, "attachments", demandID, "prerequisites", s.Attachment.ID+".zip")
}

func PrerequisiteMaterialDigest(d Demand) string {
	if len(d.Supplements) == 0 && d.Attachment == nil && d.AttachmentRemoved == nil {
		return ""
	}
	var entries []string
	if d.Attachment != nil {
		entries = append(entries, "original:"+d.Attachment.ID+":"+d.Attachment.SHA256)
	}
	if d.AttachmentRemoved != nil {
		entries = append(entries, "original-removed:"+d.AttachmentRemoved.At)
	}
	for _, s := range d.Supplements {
		entries = append(entries, s.Attachment.ID+":"+s.Attachment.SHA256)
	}
	sort.Strings(entries)
	return CaseDigest(entries)
}

func PrerequisiteMessage(d Demand) string {
	if d.Prerequisites == nil {
		return "Há pré-requisitos a conferir antes de continuar."
	}
	var names []string
	var files, bases bool
	for _, it := range d.Prerequisites.Items {
		names = append(names, it.Reference+": "+it.Detail)
		files, bases = files || it.Kind == "file", bases || it.Kind != "file"
	}
	next := "Peça uma nova conferência quando houver um fato novo."
	switch {
	case files && bases:
		next = "Envie o material solicitado, resolva o que cada base indica (cadastro, cofre ou acesso) e peça uma nova conferência."
	case files:
		next = "Envie o material solicitado e peça uma nova conferência."
	case bases:
		next = "Resolva o que cada base indica (cadastro, cofre ou acesso) e peça uma nova conferência, com uma orientação quando o cadastro não mudou."
	}
	return "Aguardando pré-requisitos: " + strings.Join(names, "; ") + ". " + next
}

// causeBriefs say in a few words what holds a database item, for the board.
var causeBriefs = map[string]string{
	CauseUncataloged: "não cadastrada",
	CauseVault:       "cadastro ou cofre a corrigir",
	CauseUnavailable: "não respondeu à etapa",
	CauseUnproven:    "conferência não registrada pela etapa",
	CauseSelection:   "diferente da base já selecionada",
	CauseChanged:     "cadastro mudou durante a execução",
	CauseMultiple:    "mais de uma base pedida",
	CauseOutside:     "fora do cadastro, a análise não a encontrou",
}

// briefReference is how much of a reference the board shows: a stage may write a whole
// sentence where a name was asked, and the full text stays in the item.
const briefReference = 60

// PrerequisiteBrief names what the demand waits for, item by item, in one short line.
func PrerequisiteBrief(d Demand) string {
	if d.Prerequisites == nil || len(d.Prerequisites.Items) == 0 {
		return "Há pré-requisitos a conferir."
	}
	var names []string
	for i, it := range d.Prerequisites.Items {
		if i == 3 {
			names = append(names, fmt.Sprintf("e mais %d", len(d.Prerequisites.Items)-i))
			break
		}
		if it.Kind == "file" {
			names = append(names, "arquivo "+clipRunes(it.Reference, briefReference)+": a enviar")
			continue
		}
		brief := causeBriefs[it.Cause]
		if brief == "" {
			brief = "a conferir"
		}
		names = append(names, "base "+clipRunes(it.Reference, briefReference)+": "+brief)
	}
	return "Falta " + strings.Join(names, "; ") + "."
}

func ValidatePrerequisites(p *PrerequisiteReport) error {
	if p == nil {
		return nil
	}
	if len(p.Databases)+len(p.Files) > MaxPrerequisites {
		return errors.New("parecer contém pré-requisitos demais")
	}
	text := func(s string) bool { return strings.TrimSpace(s) != "" && len(s) <= 4000 }
	for _, n := range p.Databases {
		if !text(n.Reference) || !text(n.Reason) || len(n.ProfileID) > 64 {
			return errors.New("pré-requisito de base incompleto")
		}
		// An empty status is a report recorded before it existed.
		if n.Status != "" && !Contains([]string{DatabaseVerified, DatabaseUnavailable, DatabaseNotNeeded}, n.Status) {
			return errors.New("estado inválido no pré-requisito de base")
		}
		if len(n.CheckCommand) > 4000 || len(n.CheckResult) > 4000 {
			return errors.New("conferência de base longa demais no pré-requisito")
		}
	}
	seen := map[string]bool{}
	for _, n := range p.Files {
		if !text(n.Reference) || !text(n.Reason) || seen[n.Reference] {
			return errors.New("pré-requisito de arquivo incompleto ou repetido")
		}
		seen[n.Reference] = true
		if !Contains([]string{"missing", "repository", "attachment", "supplement"}, n.Source) {
			return errors.New("origem de arquivo inválida no pré-requisito")
		}
		if n.Source == "missing" {
			if n.Path != "" || n.SupplementID != "" {
				return errors.New("arquivo ausente não pode declarar caminho disponível")
			}
			continue
		}
		if n.Path == "" || len(n.Path) > 300 || strings.Contains(n.Path, "\\") || strings.Contains(n.Path, ":") || path.IsAbs(n.Path) || path.Clean(n.Path) != n.Path || n.Path == ".." || strings.HasPrefix(n.Path, "../") {
			return errors.New("caminho de pré-requisito inválido")
		}
		if (n.Source == "supplement") != (n.SupplementID != "") || strings.ContainsAny(n.SupplementID, "/\\:") {
			return errors.New("identificador de complemento inválido")
		}
	}
	return nil
}

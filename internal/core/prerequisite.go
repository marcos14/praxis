package core

import (
	"errors"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// PrerequisitesPending is the status of a demand waiting for required inputs.
const PrerequisitesPending = "prerequisites_pending"
const ActRecheckPrerequisites = "recheck_prerequisites"
const PrerequisiteSupplementsDir = "anexos-complementares"
const MaxPrerequisites = 20
const MaxPrerequisiteSupplements = 10

// PrerequisiteReport declares needed inputs, never permission to skip evidence.
type PrerequisiteReport struct {
	Databases []DatabaseNeed `json:"databases"`
	Files     []FileNeed     `json:"files"`
}
type DatabaseNeed struct {
	Available bool   `json:"available"`
	Reference string `json:"reference"`
	ProfileID string `json:"profile_id"`
	Reason    string `json:"reason"`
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
}
type PrerequisiteItem struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Reference string `json:"reference"`
	Reason    string `json:"reason"`
	Detail    string `json:"detail"`
	ProfileID string `json:"profile_id,omitempty"`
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
	for _, it := range d.Prerequisites.Items {
		names = append(names, it.Reference+": "+it.Detail)
	}
	return "Aguardando pré-requisitos: " + strings.Join(names, "; ") + ". Cadastre a base ou envie o material solicitado e peça uma nova conferência."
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

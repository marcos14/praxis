package core

import (
	"fmt"
	"strings"
)

// GitProvenance is controller evidence, never inferred from an author name or a
// merge-base. Legacy demands keep an unknown origin rather than a fabricated one.
type GitProvenance struct {
	Version          int         `json:"version"`
	OriginSHA        string      `json:"origin_sha,omitempty"`
	InitialTargetSHA string      `json:"initial_target_sha,omitempty"`
	Legacy           bool        `json:"legacy,omitempty"`
	Commits          []GitCommit `json:"commits,omitempty"`
}

type GitCommit struct {
	Kind     string `json:"kind"` // demand, target or restart
	Parent   string `json:"parent"`
	SHA      string `json:"sha"`
	Target   string `json:"target,omitempty"`
	Previous string `json:"previous,omitempty"`
}

// ChangeScope describes three different views; files may occur in more than one.
// OwnFiles means touched by recorded controller commits, not exclusive ownership
// of every line in their final contents.
type ChangeScope struct {
	Fingerprint      string      `json:"fingerprint"`
	CandidateSHA     string      `json:"candidate_sha"`
	TargetSHA        string      `json:"target_sha"`
	FinalBaseSHA     string      `json:"final_base_sha"`
	OriginSHA        string      `json:"origin_sha,omitempty"`
	InitialTargetSHA string      `json:"initial_target_sha,omitempty"`
	OwnCommits       []GitCommit `json:"own_commits,omitempty"`
	TargetCommits    []GitCommit `json:"target_commits,omitempty"`
	OwnFiles         []string    `json:"own_files,omitempty"`
	TargetFiles      []string    `json:"target_files,omitempty"`
	InheritedFiles   []string    `json:"inherited_files,omitempty"`
	FinalFiles       []string    `json:"final_files,omitempty"`
	Unknown          bool        `json:"unknown,omitempty"`
	OriginUnknown    bool        `json:"origin_unknown,omitempty"`
	NeedsDecision    bool        `json:"needs_decision"`
}

type ScopeDecision struct {
	Fingerprint  string `json:"fingerprint"`
	CandidateSHA string `json:"candidate_sha"`
	TargetSHA    string `json:"target_sha"`
	Text         string `json:"text"`
	By           string `json:"by"`
	At           string `json:"at"`
}

// Prepared requires the complete contract, including test-only branch identity.
func Prepared(d Demand) bool {
	return d.Workspace != "" && d.Branch != "" && d.BaseSHA != "" && d.TargetSHA != "" && d.CandidateSHA != "" &&
		(!TestOnly(d) || (d.Test != nil && d.Test.HeadSHA != "" && d.Test.Branch == d.Branch))
}

func ScopeAccepted(d Demand) bool {
	if d.ChangeScope == nil {
		return false
	}
	if !d.ChangeScope.NeedsDecision {
		return true
	}
	for _, decision := range d.ScopeDecisions {
		if decision.Fingerprint == d.ChangeScope.Fingerprint && decision.CandidateSHA == d.CandidateSHA && decision.TargetSHA == d.TargetSHA {
			return true
		}
	}
	return false
}

func ScopeSummary(d Demand) string {
	s := d.ChangeScope
	if s == nil {
		return "Proveniência ainda não conferida; não atribuir toda a diferença à demanda.\n"
	}
	files := func(names []string) string {
		if len(names) == 0 {
			return "nenhum"
		}
		shown := []string{}
		size := 0
		for _, name := range names {
			if len(shown) >= 25 || size+len(name) > 2000 {
				break
			}
			shown = append(shown, name)
			size += len(name)
		}
		text := strings.Join(shown, ", ")
		if len(shown) < len(names) {
			text += fmt.Sprintf(" … (%d arquivos no total; lista integral no dossiê)", len(names))
		}
		return text
	}
	text := fmt.Sprintf("Origem congelada: %s. Destino: %s. Candidato: %s. Base da diferença final: %s.\nArquivos tocados pelos commits registrados da demanda: %s.\nArquivos alterados pelas integrações registradas do destino: %s.\nConteúdo herdado da origem ainda presente na diferença final: %s.\nDiferença integral proposta pelo PR (todos os arquivos): %s.\n", s.OriginSHA, s.TargetSHA, s.CandidateSHA, s.FinalBaseSHA, files(s.OwnFiles), files(s.TargetFiles), files(s.InheritedFiles), files(s.FinalFiles))
	text += "As listas podem se sobrepor; um arquivo tocado pela demanda também pode conter trabalho herdado. O diff integral continua obrigatório na revisão e nas verificações.\n"
	if s.Unknown {
		text += "Há autoria histórica desconhecida; ela não foi atribuída à demanda.\n"
	}
	if s.OriginUnknown {
		text += "A origem histórica não foi comprovada; nenhum commit de origem foi inventado na migração.\n"
	}
	for _, a := range d.ScopeDecisions {
		if a.Fingerprint == s.Fingerprint {
			text += "Escopo concreto confirmado por " + a.By + " em " + a.At + ": " + a.Text + ". Não é autorização permanente para a estratégia de branches.\n"
		}
	}
	return text
}

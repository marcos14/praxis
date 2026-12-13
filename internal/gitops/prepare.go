package gitops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// A durable intent precedes worktree creation. It freezes references even when
// the process dies between branch creation and checking out files. Unowned or
// dirty directories are refused, never repaired with reset/clean/remove.
type preparation struct {
	Ready                                                bool
	Version                                              int
	DemandID, Repo, BaseBranch, TargetBranch, TestBranch string
	Base, Target, Candidate, Branch                      string
	Sources                                              []core.DemandSource
	Provenance                                           *core.GitProvenance
}

func (g *Git) preparationFile(id string) (string, error) {
	if id == "" || filepath.Base(id) != id || strings.ContainsAny(id, `/\\:`) || id == "." || id == ".." {
		return "", errors.New("identificador de demanda inválido para preparar worktree")
	}
	return filepath.Join(g.Root, "preparations", id+".json"), nil
}

// PreparationStarted is used before resolving sources, so a retry can resume
// the frozen intent even when a consultation remote is temporarily unavailable.
func (g *Git) PreparationStarted(d core.Demand) bool {
	file, err := g.preparationFile(d.ID)
	if err != nil {
		return false
	}
	_, err = os.Stat(file)
	return err == nil || d.BaseSHA != "" || d.TargetSHA != "" || d.Workspace != ""
}

func writePreparation(file string, p preparation) error {
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(file), ".prepare-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(b)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(name, file)
}

func samePath(a, b string) bool {
	a, ea := filepath.Abs(a)
	b, eb := filepath.Abs(b)
	if ea != nil || eb != nil {
		return false
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func noLinkedPath(path string) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	for {
		info, err := os.Lstat(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("caminho de preparo contém link: %s", path)
		}
		parent := filepath.Dir(path)
		if parent == path {
			return nil
		}
		path = parent
	}
}

// validateOwned also checks repository identity; matching a branch name in a
// different checkout does not make that checkout ours.
func (g *Git) validateOwned(ctx context.Context, d core.Demand) error {
	expected := filepath.Join(g.Root, "worktrees", d.ID)
	if !samePath(d.Workspace, expected) {
		return errors.New("worktree fora do diretório da demanda")
	}
	if err := noLinkedPath(expected); err != nil {
		return err
	}
	if err := noLinkedPath(filepath.Join(expected, ".git")); err != nil {
		return err
	}
	if err := noLinkedPath(filepath.Join(g.repo(d.Product), ".git")); err != nil {
		return err
	}
	common, err := Run(ctx, expected, "", "", nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || !samePath(strings.TrimSpace(string(common)), filepath.Join(g.repo(d.Product), ".git")) {
		return errors.New("worktree não pertence ao repositório congelado da demanda")
	}
	origin, err := Run(ctx, expected, "", "", nil, "remote", "get-url", "origin")
	if err != nil || strings.TrimSpace(string(origin)) != d.Product.RepoURL {
		return errors.New("remote da worktree difere do repositório congelado")
	}
	branch, err := Run(ctx, expected, "", "", nil, "symbolic-ref", "--short", "HEAD")
	if err != nil || strings.TrimSpace(string(branch)) != core.LocalBranch(d.ID) {
		return errors.New("worktree fora da branch da demanda")
	}
	return nil
}

func (g *Git) prepare(ctx context.Context, d *core.Demand, token string, test bool) error {
	file, err := g.preparationFile(d.ID)
	if err != nil {
		return err
	}
	if d.Branch != "" {
		if err := ValidateBranch(d.Branch); err != nil {
			return err
		}
		if test {
			if d.Test == nil || d.Branch != d.Test.Branch {
				return errors.New("branch publicada difere da branch do card em teste")
			}
		} else if d.Branch != core.LocalBranch(d.ID) && d.Branch != core.BranchName(d.Kind, d.Ref) {
			return errors.New("branch publicada não pertence à identidade da demanda")
		}
	}
	workspace := filepath.Join(g.Root, "worktrees", d.ID)
	if err = noLinkedPath(workspace); err != nil {
		return err
	}
	p := preparation{}
	b, err := os.ReadFile(file)
	exists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if exists {
		if err = json.Unmarshal(b, &p); err != nil || p.Version != 1 {
			return errors.New("registro de preparo inválido; não é seguro reutilizar a worktree")
		}
		if p.DemandID != d.ID || p.Repo != d.Product.RepoURL || p.BaseBranch != d.Product.BaseBranch || p.TargetBranch != d.Product.TargetBranch || (test && (d.Test == nil || p.TestBranch != d.Test.Branch)) || (!test && p.TestBranch != "") {
			return errors.New("registro de preparo pertence a outro repositório ou estratégia de branches")
		}
	}
	// A complete stored demand is authoritative. Legacy migration preserves its
	// evidence as unknown; BaseSHA was mutable in earlier preparations.
	if core.Prepared(*d) {
		if err = g.validateOwned(ctx, *d); err != nil {
			return err
		}
		head, err := Head(ctx, workspace)
		if err != nil {
			return err
		}
		next := *d
		newerJournal := exists && p.Provenance != nil && d.GitProvenance != nil && len(p.Provenance.Commits) > len(d.GitProvenance.Commits)
		if head != d.CandidateSHA || newerJournal {
			// A successful journal write may precede Store.Put. Only the exact
			// recorded successor is recovered; an arbitrary HEAD is never adopted.
			if !exists || p.Candidate != head || p.Provenance == nil || !recordedSuccessor(p.Provenance, d.CandidateSHA, head) || (p.Base != d.BaseSHA && !test) {
				return errors.New("worktree mudou após o último estado persistido; confira o commit antes de retomar")
			}
			next.CandidateSHA, next.TargetSHA, next.GitProvenance = head, p.Target, p.Provenance
			if test {
				copy := *d.Test
				next.Test = &copy
				next.BaseSHA, next.Test.HeadSHA = p.Base, p.Base
				if d.Test.HeadSHA != p.Base {
					next.Iteration++
				}
			}
			next.TestedSHA, next.ReviewedSHA, next.ChangeScope = "", "", nil
		}
		if err = cleanWorktree(ctx, workspace); err != nil {
			return err
		}
		for _, sha := range []string{d.BaseSHA, d.TargetSHA} {
			if !hasCommit(ctx, workspace, sha) {
				return errors.New("preparo incompleto: commit base ou destino indisponível")
			}
		}
		if next.GitProvenance == nil {
			next.GitProvenance = &core.GitProvenance{Version: 1, Legacy: true}
			if err = g.savePreparation(next); err != nil {
				return err
			}
		}
		*d = next
		return nil
	}
	if !exists {
		if d.Workspace != "" || d.BaseSHA != "" || d.TargetSHA != "" || d.CandidateSHA != "" {
			p, err = g.legacyPreparation(ctx, *d, workspace)
			if err != nil {
				return err
			}
			if err = writePreparation(file, p); err != nil {
				return err
			}
			exists = true
		}
	}
	if !exists {
		if entries, err := os.ReadDir(workspace); err == nil && len(entries) != 0 {
			return errors.New("diretório de preparo já contém arquivos sem registro de propriedade")
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		var dir, base, target string
		if test {
			dir, base, err = g.fetchTest(ctx, d, token)
			if err == nil {
				target, err = testBase(ctx, dir, d, base)
			}
		} else {
			dir, err = g.fetch(ctx, d.Product, token)
			if err == nil {
				var out []byte
				out, err = Run(ctx, dir, "", "", nil, "rev-parse", "refs/remotes/origin/"+d.Product.BaseBranch)
				base = strings.TrimSpace(string(out))
			}
			if err == nil {
				var out []byte
				out, err = Run(ctx, dir, "", "", nil, "rev-parse", "refs/remotes/origin/"+d.Product.TargetBranch)
				target = strings.TrimSpace(string(out))
			}
		}
		if err != nil {
			return err
		}
		if _, err = Run(ctx, dir, "", "", nil, "show-ref", "--verify", "refs/heads/"+core.LocalBranch(d.ID)); err == nil {
			return errors.New("branch local já existe sem registro de propriedade da demanda")
		}
		p = preparation{Version: 1, DemandID: d.ID, Repo: d.Product.RepoURL, BaseBranch: d.Product.BaseBranch, TargetBranch: d.Product.TargetBranch, Base: base, Target: target, Candidate: base, Branch: d.Branch, Sources: d.Sources, Provenance: &core.GitProvenance{Version: 1, OriginSHA: base, InitialTargetSHA: target}}
		if p.Branch == "" {
			p.Branch = core.LocalBranch(d.ID)
		}
		if test {
			p.TestBranch, p.Branch = d.Test.Branch, d.Test.Branch
		}
		if err = writePreparation(file, p); err != nil {
			return err
		}
	}
	if p.Base == "" || p.Target == "" || p.Candidate == "" || p.Provenance == nil {
		return errors.New("registro de preparo incompleto")
	}
	next := *d
	next.Workspace, next.Branch, next.BaseSHA, next.TargetSHA, next.CandidateSHA = workspace, p.Branch, p.Base, p.Target, p.Candidate
	next.Sources, next.GitProvenance = p.Sources, p.Provenance
	created := false
	if _, err = os.Lstat(filepath.Join(workspace, ".git")); errors.Is(err, os.ErrNotExist) {
		entries, readErr := os.ReadDir(workspace)
		if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
			return readErr
		}
		if len(entries) != 0 {
			return errors.New("preparo interrompido contém arquivos sem worktree válida; preservados para conferência")
		}
		if err = os.MkdirAll(filepath.Dir(workspace), 0700); err != nil {
			return err
		}
		dir := g.repo(d.Product)
		branch := core.LocalBranch(d.ID)
		out, branchErr := Run(ctx, dir, "", "", nil, "rev-parse", "--verify", "refs/heads/"+branch)
		args := []string{"worktree", "add"}
		if branchErr == nil {
			if strings.TrimSpace(string(out)) != p.Candidate {
				return errors.New("branch do preparo aponta para outro commit; código preservado")
			}
			args = append(args, workspace, branch)
		} else {
			args = append(args, "-b", branch, workspace, p.Candidate)
		}
		if _, err = Run(ctx, dir, "", "", nil, args...); err != nil {
			return fmt.Errorf("preparo interrompido não pôde criar a worktree sem sobrescrever dados: %w", err)
		}
		created = true
	} else if err != nil {
		return err
	}
	if err = g.validateOwned(ctx, next); err != nil {
		return err
	}
	head, err := Head(ctx, workspace)
	if err != nil {
		return err
	}
	if head != p.Candidate {
		return errors.New("worktree do preparo aponta para outro commit; código preservado")
	}
	if !p.Ready && !created {
		if err = recoverCheckout(ctx, workspace, p.Candidate); err != nil {
			return err
		}
	}
	if err = cleanWorktree(ctx, workspace); err != nil {
		return err
	}
	if test {
		copy := *d.Test
		next.Test = &copy
		next.Test.HeadSHA, next.Test.PushedSHA = p.Base, ""
	}
	next.TestedSHA, next.ReviewedSHA = "", ""
	p.Ready = true
	if err = writePreparation(file, p); err != nil {
		return err
	}
	*d = next
	return nil
}

func cleanWorktree(ctx context.Context, workspace string) error {
	status, err := Run(ctx, workspace, "", "", nil, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return err
	}
	if len(status) != 0 {
		return errors.New("worktree canônica está incompleta ou alterada; arquivos preservados para conferência")
	}
	return nil
}

func recordedSuccessor(p *core.GitProvenance, parent, head string) bool {
	for _, c := range p.Commits {
		if c.SHA == head && (c.Parent == parent || (c.Kind == "restart" && c.Previous == parent)) {
			return true
		}
	}
	return false
}

func (g *Git) legacyPreparation(ctx context.Context, d core.Demand, workspace string) (preparation, error) {
	p := preparation{}
	if d.GitProvenance != nil {
		return p, errors.New("preparo parcial com proveniência do controlador, mas sem seu manifesto; não é seguro tratá-lo como legado")
	}
	if d.BaseSHA == "" || d.TargetSHA == "" || (d.Workspace != "" && !samePath(d.Workspace, workspace)) {
		return p, errors.New("preparo antigo incompleto: origem/destino históricos ou diretório não podem ser comprovados")
	}
	dir := g.repo(d.Product)
	if !hasCommit(ctx, dir, d.BaseSHA) || !hasCommit(ctx, dir, d.TargetSHA) {
		return p, errors.New("preparo antigo incompleto: commits base/destino registrados não estão disponíveis")
	}
	sha := d.BaseSHA
	if out, err := Run(ctx, dir, "", "", nil, "rev-parse", "--verify", "refs/heads/"+core.LocalBranch(d.ID)); err == nil {
		sha = strings.TrimSpace(string(out))
		if _, err = Run(ctx, dir, "", "", nil, "merge-base", "--is-ancestor", d.BaseSHA, sha); err != nil {
			return p, errors.New("branch antiga não descende da base registrada; preservada para conferência")
		}
	}
	if d.CandidateSHA != "" && d.CandidateSHA != sha {
		return p, errors.New("branch antiga difere do candidato registrado")
	}
	if _, err := os.Lstat(filepath.Join(workspace, ".git")); err == nil {
		copy := d
		copy.Workspace = workspace
		if err = g.validateOwned(ctx, copy); err != nil {
			return p, err
		}
		if err = cleanWorktree(ctx, workspace); err != nil {
			return p, err
		}
	} else if entries, err := os.ReadDir(workspace); err == nil && len(entries) > 0 {
		return p, errors.New("preparo antigo contém arquivos sem worktree válida; preservados para conferência")
	}
	p = preparation{Version: 1, DemandID: d.ID, Repo: d.Product.RepoURL, BaseBranch: d.Product.BaseBranch, TargetBranch: d.Product.TargetBranch, Base: d.BaseSHA, Target: d.TargetSHA, Candidate: sha, Branch: d.Branch, Sources: d.Sources, Provenance: &core.GitProvenance{Version: 1, Legacy: true}}
	if p.Branch == "" {
		p.Branch = core.LocalBranch(d.ID)
	}
	if core.TestOnly(d) {
		if d.Test == nil || d.Test.Branch == "" {
			return p, errors.New("preparo antigo de teste sem branch")
		}
		p.TestBranch, p.Branch = d.Test.Branch, d.Test.Branch
	}
	return p, nil
}

func (g *Git) savePreparation(d core.Demand) error {
	file, err := g.preparationFile(d.ID)
	if err != nil {
		return err
	}
	p := preparation{Version: 1, DemandID: d.ID, Repo: d.Product.RepoURL, BaseBranch: d.Product.BaseBranch, TargetBranch: d.Product.TargetBranch, Base: d.BaseSHA, Target: d.TargetSHA, Candidate: d.CandidateSHA, Branch: d.Branch, Sources: d.Sources, Provenance: d.GitProvenance}
	p.Ready = true
	if core.TestOnly(d) && d.Test != nil {
		p.TestBranch = d.Test.Branch
	}
	return writePreparation(file, p)
}

func (g *Git) recordCommit(d *core.Demand, kind, parent, target string, previous ...string) error {
	if d.GitProvenance == nil {
		d.GitProvenance = &core.GitProvenance{Version: 1, Legacy: true}
	}
	p := *d.GitProvenance
	c := core.GitCommit{Kind: kind, Parent: parent, SHA: d.CandidateSHA, Target: target}
	if len(previous) > 0 {
		c.Previous = previous[0]
	}
	p.Commits = append(append([]core.GitCommit{}, p.Commits...), c)
	d.GitProvenance, d.ChangeScope = &p, nil
	return g.savePreparation(*d)
}

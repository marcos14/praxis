package gitops

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Sources of consultation (decision 31). The commit of each source is resolved from the clone
// of the source product (the same clone its own demands use, by product and URL) and its files
// are extracted once per product, URL, commit and folders into SourcesDir, shared by every
// demand that consults the same content and mounted read-only in the stages.

// SourcesDir is the folder of the extracted copies, under the data directory.
const SourcesDir = "fontes"

// sourceLocks serializes the extraction of each copy and its removal.
type sourceLocks struct {
	all  sync.RWMutex // read: a copy is being made; write: cleanup
	keys sync.Map     // key -> *sync.Mutex
}

func (l *sourceLocks) key(k string) *sync.Mutex {
	m, _ := l.keys.LoadOrStore(k, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// SourceHead fetches branch of the source product p into its clone, with the credential of p,
// and returns the commit it points to.
func (g *Git) SourceHead(ctx context.Context, p core.Product, branch, token string) (string, error) {
	if err := ValidateBranch(branch); err != nil {
		return "", fmt.Errorf("branch %q: %w", branch, err)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	dir, err := g.fetch(ctx, p, token, branch)
	if err != nil {
		return "", err
	}
	sha, err := Run(ctx, dir, "", "", nil, "rev-parse", "--verify", "refs/remotes/origin/"+branch+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("branch %s não encontrada: %w", branch, err)
	}
	return strings.TrimSpace(string(sha)), nil
}

// LinkedCommit fetches the branch a linked demand pushed into the clone of its product p (the
// clone its sources are read from), with the credential of p, and checks that the published
// commit sha is there. It returns the commit the branch points to now: a branch moved after the
// PR was opened is reported, never followed (the source stays at the published commit).
func (g *Git) LinkedCommit(ctx context.Context, p core.Product, branch, sha, token string) (string, error) {
	if sha == "" {
		return "", errors.New("a demanda ligada não registrou o commit publicado")
	}
	head, err := g.SourceHead(ctx, p, branch, token)
	if err != nil {
		return "", err
	}
	if !hasCommit(ctx, g.repo(p), sha) {
		return "", fmt.Errorf("o commit publicado %s não está na branch %s", short(sha), branch)
	}
	return head, nil
}

// SourceRepo is the clone a frozen source is read from: the clone of its product and URL.
func (g *Git) SourceRepo(s core.DemandSource) string {
	return g.repo(core.Product{ID: s.ProductID, RepoURL: s.RepoURL})
}

// SourceKey names the extracted copy of a frozen source: one per product, URL, commit and
// folders, whatever demand asks for it.
func SourceKey(s core.DemandSource) string {
	digest := sha256.Sum256([]byte(strings.Join([]string{s.ProductID, s.RepoURL, s.Commit, strings.Join(s.Paths, "\x00")}, "\n")))
	commit := s.Commit
	if len(commit) > 12 {
		commit = commit[:12]
	}
	return fmt.Sprintf("%s-%s-%x", s.ProductID, commit, digest[:6])
}

// SourceCopy returns the folder with the files of the frozen source, extracting them when no
// demand did it before. The copy is written in a temporary folder and renamed when complete, so
// a folder that exists is always whole; two demands asking for it at the same time get the same
// one. Links and submodules of the source are left out (they are not content to read), and so
// is any path that would leave the folder. Folders and files are readable by every user (the
// stage runs as uid 1000 when the controller runs as root). token, the current credential of
// the source product, fetches the branch again when the clone no longer has the commit.
func (g *Git) SourceCopy(ctx context.Context, s core.DemandSource, token string) (string, error) {
	if s.Commit == "" || s.ProductID == "" || s.RepoURL == "" {
		return "", errors.New("fonte sem produto, repositório ou commit")
	}
	g.sources.all.RLock()
	defer g.sources.all.RUnlock()
	key := SourceKey(s)
	lock := g.sources.key(key)
	lock.Lock()
	defer lock.Unlock()
	root := filepath.Join(g.Root, SourcesDir)
	dir := filepath.Join(root, key)
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		return dir, nil
	}
	repo := g.SourceRepo(s)
	if !hasCommit(ctx, repo, s.Commit) {
		g.mu.Lock()
		_, err := g.fetchBranches(ctx, core.Product{ID: s.ProductID, RepoURL: s.RepoURL}, token, []string{s.Branch})
		g.mu.Unlock()
		if err != nil || !hasCommit(ctx, repo, s.Commit) {
			reason := "a branch foi reescrita ou apagada"
			if err != nil {
				reason = err.Error()
			}
			return "", fmt.Errorf("o commit %s da fonte %s não está mais disponível (%s); atualize as fontes da demanda", short(s.Commit), s.Slug, reason)
		}
	}
	if err := os.MkdirAll(root, 0755); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(root, ".tmp-"+key+"-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp) // nothing left after the rename
	if err = archive(ctx, repo, s.Commit, func(r io.Reader) error { return extractSource(tar.NewReader(r), tmp, s.Paths) }); err != nil {
		return "", fmt.Errorf("cópia da fonte %s: %w", s.Slug, err)
	}
	if err = readable(tmp); err != nil {
		return "", err
	}
	if err = os.Rename(tmp, dir); err != nil {
		if info, e := os.Stat(dir); e == nil && info.IsDir() {
			return dir, nil
		}
		return "", err
	}
	return dir, nil
}

func hasCommit(ctx context.Context, repo, sha string) bool {
	_, err := Run(ctx, repo, "", "", nil, "cat-file", "-e", sha+"^{commit}")
	return err == nil
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// extractSource writes the regular files of a tar under dest, only those matching paths when
// there are any. Links, submodules, devices and paths that would leave dest are skipped: a
// source is material to read, and what cannot be read as a plain file is left out instead of
// failing the stage.
func extractSource(tr *tar.Reader, dest string, paths []string) error {
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		clean := filepath.Clean(filepath.FromSlash(h.Name))
		if !filepath.IsLocal(clean) || (len(paths) > 0 && !core.TestPath(paths, h.Name)) {
			continue
		}
		file := filepath.Join(dest, clean)
		if err = os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			return err
		}
		mode := os.FileMode(0644)
		if h.Mode&0111 != 0 {
			mode = 0755
		}
		f, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, tr)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
}

// readable opens the copy to every user for reading, whatever the umask of the controller.
func readable(dir string) error {
	return filepath.Walk(dir, func(p string, i os.FileInfo, e error) error {
		if e != nil {
			return e
		}
		if i.IsDir() {
			return os.Chmod(p, 0755)
		}
		return os.Chmod(p, i.Mode().Perm()|0444)
	})
}

// CleanSources removes the extracted copies that no demand uses any more, and copies left
// half made by an interruption. inUse, called while no copy is being made, returns the keys
// (SourceKey) still in use: the copies of every demand that is not finished and of every
// demand with a stage running; when it fails, nothing is removed. It returns the names removed.
func (g *Git) CleanSources(inUse func() (map[string]bool, error)) ([]string, error) {
	g.sources.all.Lock()
	defer g.sources.all.Unlock()
	root := filepath.Join(g.Root, SourcesDir)
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	keep, err := inUse()
	if err != nil {
		return nil, err
	}
	removed := []string{}
	var failed error
	for _, entry := range entries {
		if keep[entry.Name()] || !entry.IsDir() {
			continue
		}
		if err := os.RemoveAll(filepath.Join(root, entry.Name())); err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		removed = append(removed, entry.Name())
	}
	return removed, failed
}

// Diff is the change of the demand against its target branch (the commit of the target it
// last merged, or its base): the text diff up to the candidate commit, at most max bytes, cut
// at a line, with cut true when it was. Read from the clone of the product, which holds the
// commits of the worktree of the demand. Without a candidate there is nothing to show.
func (g *Git) Diff(ctx context.Context, d core.Demand, max int) (patch []byte, cut bool, err error) {
	from := d.TargetSHA
	if core.Prepared(d) {
		scope, err := g.Scope(ctx, d)
		if err != nil {
			return nil, false, err
		}
		from = scope.FinalBaseSHA
	}
	if from == "" {
		from = d.BaseSHA
	}
	if from == "" || d.CandidateSHA == "" || from == d.CandidateSHA {
		return nil, false, nil
	}
	b, err := Run(ctx, g.repo(d.Product), "", "", nil, "diff", "--no-color", "--no-ext-diff", from, d.CandidateSHA)
	if err != nil {
		return nil, false, err
	}
	if len(b) <= max {
		return b, false, nil
	}
	b = b[:max]
	if i := bytes.LastIndexByte(b, '\n'); i > 0 {
		b = b[:i+1]
	}
	return b, true, nil
}

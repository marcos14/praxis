package gitops

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type Git struct {
	Root    string
	mu      sync.Mutex
	sources sourceLocks // extracted copies of sources of consultation (sources.go)
}

// AuthorName and AuthorEmail sign every commit the platform creates, including the ones
// pushed to the product's repository. An installation changes them (PRAXIS_GIT_NAME and
// PRAXIS_GIT_EMAIL) when the forge only accepts authors of a given pattern.
var AuthorName, AuthorEmail = "Praxis 2", "praxis@localhost"

func Environment() []string {
	keys := []string{"PATH", "Path", "SystemRoot", "SYSTEMROOT", "WINDIR", "COMSPEC", "PATHEXT", "TEMP", "TMP", "TMPDIR", "LANG", "SSL_CERT_FILE"}
	out := []string{}
	seen := map[string]bool{}
	for _, k := range keys {
		u := strings.ToUpper(k)
		if seen[u] {
			continue
		}
		if v := os.Getenv(k); v != "" {
			out = append(out, k+"="+v)
			seen[u] = true
		}
	}
	return append(out, "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
}
func Run(ctx context.Context, dir, token, repo string, input []byte, args ...string) ([]byte, error) {
	base := []string{"-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false", "-c", "core.pager=cat", "-c", "commit.gpgSign=false", "-c", "user.name=" + AuthorName, "-c", "user.email=" + AuthorEmail, "-c", "core.longpaths=true"}
	cmd := exec.CommandContext(ctx, "git", append(base, args...)...)
	cmd.Dir = dir
	cmd.Env = Environment()
	if token != "" && strings.HasPrefix(repo, "https://") {
		u, err := url.Parse(repo)
		if err != nil {
			return nil, err
		}
		header := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("oauth2:"+token))
		if strings.Contains(u.Host, "dev.azure.com") {
			header = "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(":"+token))
		}
		cmd.Env = append(cmd.Env, "GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=http."+u.Scheme+"://"+u.Host+"/.extraHeader", "GIT_CONFIG_VALUE_0="+header, "GIT_CONFIG_KEY_1=credential.helper", "GIT_CONFIG_VALUE_1=")
	}
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		// Some commands report the failure only on stdout (git merge lists its CONFLICT lines
		// there): without stderr, the end of stdout says what went wrong.
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(string(out))
			if len(msg) > 2000 {
				// Cut at a whole character: half of one is invalid UTF-8 in the error.
				start := len(msg) - 2000
				for start < len(msg) && !utf8.RuneStart(msg[start]) {
					start++
				}
				msg = "…" + msg[start:]
			}
		}
		return nil, fmt.Errorf("git %s: %s", args[0], security.Redact(msg, token))
	}
	return out, nil
}
func ValidateBranch(branch string) error {
	if branch == "" || strings.HasPrefix(branch, "-") || strings.ContainsAny(branch, "\r\n") {
		return errors.New("branch inválida")
	}
	_, err := Run(context.Background(), "", "", "", nil, "check-ref-format", "--branch", branch)
	return err
}
func ValidateRepo(repo string) error {
	if strings.HasPrefix(repo, "-") || strings.ContainsAny(repo, "\n\r\x00") {
		return errors.New("repositório inválido")
	}
	u, err := url.Parse(repo)
	if err == nil && u.User != nil {
		return errors.New("não coloque credenciais na URL; use o campo de credencial")
	}
	if strings.HasPrefix(repo, "http://") {
		return errors.New("use HTTPS para repositórios remotos")
	}
	return nil
}
func (g *Git) repo(p core.Product) string {
	// Existing demands keep their original repository even after a product edit.
	digest := sha256.Sum256([]byte(p.RepoURL))
	return filepath.Join(g.Root, "repos", fmt.Sprintf("%s-%x", p.ID, digest[:8]))
}

// fetch updates the clone of the product (creating it when missing) with its base and target
// branches; extra names more branches to fetch (a product read as a source of another one).
func (g *Git) fetch(ctx context.Context, p core.Product, token string, extra ...string) (string, error) {
	branches := []string{}
	for _, b := range append([]string{p.BaseBranch, p.TargetBranch}, extra...) {
		if b != "" && !core.Contains(branches, b) {
			branches = append(branches, b)
		}
	}
	return g.fetchBranches(ctx, p, token, branches)
}

func (g *Git) fetchBranches(ctx context.Context, p core.Product, token string, branches []string) (string, error) {
	dir := g.repo(p)
	if err := noLinkedPath(dir); err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); errors.Is(err, os.ErrNotExist) {
		if err = os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
			return "", err
		}
		if _, err = Run(ctx, "", token, p.RepoURL, nil, "clone", "--no-local", "--no-checkout", "--", p.RepoURL, dir); err != nil {
			return "", err
		}
	}
	origin, err := Run(ctx, dir, "", "", nil, "remote", "get-url", "origin")
	if err != nil || strings.TrimSpace(string(origin)) != p.RepoURL {
		return "", errors.New("clone não pertence ao repositório congelado")
	}
	args := []string{"fetch", "--prune", "origin"}
	for _, b := range branches {
		args = append(args, "+refs/heads/"+b+":refs/remotes/origin/"+b)
	}
	_, err = Run(ctx, dir, token, p.RepoURL, nil, args...)
	return dir, err
}
func Head(ctx context.Context, dir string) (string, error) {
	b, err := Run(ctx, dir, "", "", nil, "rev-parse", "HEAD")
	return strings.TrimSpace(string(b)), err
}
func (g *Git) Prepare(ctx context.Context, d *core.Demand, token string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.prepare(ctx, d, token, false)
}
func (g *Git) Target(ctx context.Context, d core.Demand, token string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	dir, err := g.fetch(ctx, d.Product, token)
	if err != nil {
		return "", err
	}
	b, err := Run(ctx, dir, "", "", nil, "rev-parse", "refs/remotes/origin/"+d.Product.TargetBranch)
	return strings.TrimSpace(string(b)), err
}

// MergeTarget merges the target branch at sha into the demand's branch. A merge with content
// conflicts is still committed, with the conflict markers in the files, and the conflicted
// files are returned: the demand goes back to development to resolve them (decision 40). Any
// other failure aborts the merge and leaves the branch as it was.
func (g *Git) MergeTarget(ctx context.Context, d *core.Demand, sha string) ([]string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.ownWorktree(ctx, *d); err != nil {
		return nil, err
	}
	parent := d.CandidateSHA
	var conflicts []string
	if _, err := Run(ctx, d.Workspace, "", "", nil, "merge", "--no-edit", sha); err != nil {
		out, listErr := Run(ctx, d.Workspace, "", "", nil, "diff", "--name-only", "-z", "--diff-filter=U")
		for _, f := range strings.Split(string(out), "\x00") {
			if f != "" {
				conflicts = append(conflicts, f)
			}
		}
		if listErr != nil || len(conflicts) == 0 {
			Run(ctx, d.Workspace, "", "", nil, "merge", "--abort")
			return nil, fmt.Errorf("falha ao atualizar com a branch destino: %w", err)
		}
		// The worktree holds the result of the merge: text files with the markers, and for a
		// conflict git cannot mark (binary, removed on one side) the version of the demand.
		if _, err = Run(ctx, d.Workspace, "", "", nil, "add", "-A"); err == nil {
			_, err = Run(ctx, d.Workspace, "", "", nil, "commit", "--no-edit", "--no-verify")
		}
		if err != nil {
			Run(ctx, d.Workspace, "", "", nil, "merge", "--abort")
			return nil, fmt.Errorf("conflito ao atualizar branch destino em %s, e o merge não pôde ser gravado: %w", strings.Join(conflicts, ", "), err)
		}
	}
	head, err := Head(ctx, d.Workspace)
	if err != nil {
		return nil, err
	}
	d.TargetSHA = sha
	d.CandidateSHA = head
	d.TestedSHA = ""
	d.ReviewedSHA = ""
	if err := g.recordCommit(d, "target", parent, sha); err != nil {
		return nil, err
	}
	return conflicts, nil
}

// conflictMarker is a line a merge leaves in a file with a content conflict: the start or the
// end of the conflict (the middle line, =======, is also a Markdown underline and is not used).
var conflictMarker = regexp.MustCompile(`^(<{7}|>{7})( |$)`)

// ConflictMarkers lists the files where the commit sha adds conflict markers relative to base:
// a merge with the target that development has not resolved yet.
func ConflictMarkers(ctx context.Context, workspace, base, sha string) ([]string, error) {
	out, err := Run(ctx, workspace, "", "", nil, "diff", "-U0", "--no-color", "--no-ext-diff", "--no-renames", base, sha)
	if err != nil {
		return nil, err
	}
	files, file := []string{}, ""
	for _, line := range strings.Split(string(out), "\n") {
		switch {
		case strings.HasPrefix(line, "+++ "):
			// A name with unusual characters comes quoted ("b/...").
			file = strings.TrimPrefix(strings.Trim(strings.TrimPrefix(line, "+++ "), `"`), "b/")
		case strings.HasPrefix(line, "+") && conflictMarker.MatchString(line[1:]) && file != "" && !core.Contains(files, file):
			files = append(files, file)
		}
	}
	return files, nil
}

// Stamp is a file as a machine that keeps the workspace has it: the content (blob of the
// product's repository) and the modification time, in seconds.
type Stamp struct {
	Blob string
	Unix int64
}

// Tree returns the blob of every file of a commit, by path.
func Tree(ctx context.Context, workspace, sha string) (map[string]string, error) {
	out, err := Run(ctx, workspace, "", "", nil, "ls-tree", "-rz", sha)
	if err != nil {
		return nil, err
	}
	blobs := map[string]string{}
	for _, entry := range strings.Split(string(out), "\x00") {
		meta, name, _ := strings.Cut(entry, "\t")
		if f := strings.Fields(meta); len(f) == 3 && f[1] == "blob" {
			blobs[name] = f[2]
		}
	}
	return blobs, nil
}

// Snapshot writes the files of sha under dest as a new disposable repository and returns its
// head. With a base other than sha, the head has one parent holding the files of base: the
// stage and the gates see what the demand changed with git diff HEAD~1, and a product can
// build or test only what was affected.
// known are the files a machine that keeps the workspace already has (nil: none).
func Snapshot(ctx context.Context, workspace, base, sha, dest string, known map[string]Stamp) (string, error) {
	tree, err := Run(ctx, workspace, "", "", nil, "ls-tree", "-rz", sha)
	if err != nil {
		return "", err
	}
	// The files a machine already has with this content keep the time they have there: the
	// index written below then matches them, and what did not change does not look newer.
	times := map[string]time.Time{}
	for _, entry := range strings.Split(string(tree), "\x00") {
		if strings.HasPrefix(entry, "160000 ") {
			return "", errors.New("submódulos não são suportados no snapshot")
		}
		meta, name, _ := strings.Cut(entry, "\t")
		if f := strings.Fields(meta); len(f) == 3 && known[name].Blob == f[2] {
			times[name] = time.Unix(known[name].Unix, 0)
		}
	}
	if err := os.MkdirAll(dest, 0777); err != nil {
		return "", err
	}
	// The archive is read while git writes it: a large product (tens of thousands of files,
	// gigabytes) must not sit whole in the controller's memory.
	if err = archive(ctx, workspace, sha, func(r io.Reader) error { return extract(tar.NewReader(r), dest, times) }); err != nil {
		return "", err
	}
	if _, err = Run(ctx, dest, "", "", nil, "init", "--initial-branch=stage"); err != nil {
		return "", err
	}
	// A large product leaves thousands of loose objects, and the commit would start a detached
	// git gc that packs and deletes them while the stage is already copying the folder (in a
	// Windows VM, robocopy then fails on the objects that vanished). The objects are packed
	// below instead, before the snapshot is handed over.
	// core.checkStat: the index is written here and the folder is copied to the stage (to a
	// Windows VM, on another file system), where inode, ctime and the nanoseconds no longer
	// match; with the full check every git status or diff of the harness reads all the files
	// again (34 thousand files: over 100 s per command, under 1 s with size and mtime only).
	// No compression: the repository of a snapshot is disposable and travels as one file, so
	// the processor time is worth more than the space (a product of 2 GB with binaries: add
	// and repack go from 128 s to 54 s; the folder grows 0.7 GB).
	for _, off := range []string{"gc.auto=0", "maintenance.auto=false", "core.checkStat=minimal", "core.compression=0", "pack.compression=0"} {
		key, value, _ := strings.Cut(off, "=")
		if _, err = Run(ctx, dest, "", "", nil, "config", key, value); err != nil {
			return "", err
		}
	}
	// --force: the folder holds only what git archive extracted from sha, so every file in it is
	// versioned, including one a .gitignore rule also covers (added with --force in the product).
	// Without it that file would be left out of the snapshot commit, its change would come back
	// as a new file, and git apply would refuse it in the demand's worktree.
	if _, err = Run(ctx, dest, "", "", nil, "add", "-A", "--force"); err != nil {
		return "", err
	}
	if _, err = Run(ctx, dest, "", "", nil, "commit", "--allow-empty", "-m", "Snapshot do produto"); err != nil {
		return "", err
	}
	if base != "" && base != sha {
		if err = parent(ctx, workspace, base, sha, dest); err != nil {
			return "", err
		}
	}
	// One pack instead of one file per object: a VM copies the folder file by file, and the
	// loose objects would double the number of files. No delta search: the pack is disposable
	// and the time goes to the copy (34 thousand objects: about 1 min here, minutes in the copy).
	if _, err = Run(ctx, dest, "", "", nil, "-c", "pack.window=0", "-c", "pack.depth=0", "repack", "-a", "-d", "-q"); err != nil {
		return "", err
	}
	if err = StageWritable(dest); err != nil {
		return "", err
	}
	return Head(ctx, dest)
}

// StageWritable makes a disposable checkout writable by the stage: the Linux controller runs as
// root and the stage as uid 1000. Links are left alone (a chmod would follow them).
func StageWritable(dir string) error {
	return filepath.Walk(dir, func(p string, i os.FileInfo, e error) error {
		if e != nil {
			return e
		}
		switch {
		case i.Mode()&os.ModeSymlink != 0:
			return nil
		case i.IsDir():
			return os.Chmod(p, 0777)
		}
		return os.Chmod(p, i.Mode()|0666)
	})
}

// archive runs git archive of sha and hands its output to read as a stream.
// parent rewrites the head of the snapshot in dest as a child of a commit with the files of
// base. Only the entries that differ between base and sha are read from the product: the rest
// of the tree is already in the snapshot, and no file of the folder is touched.
func parent(ctx context.Context, workspace, base, sha, dest string) error {
	raw, err := Run(ctx, workspace, "", "", nil, "diff", "--raw", "-z", "--no-renames", "--no-abbrev", base, sha)
	if err != nil {
		return err
	}
	fields := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
	if len(fields) < 2 {
		return nil
	}
	candidate, err := Run(ctx, dest, "", "", nil, "rev-parse", "HEAD^{tree}")
	if err != nil {
		return err
	}
	for i := 0; i+1 < len(fields); i += 2 {
		// ":<old mode> <new mode> <old object> <new object> <status>" and the path.
		meta, name := strings.Fields(strings.TrimPrefix(fields[i], ":")), fields[i+1]
		if len(meta) != 5 {
			return fmt.Errorf("git diff --raw: %q", fields[i])
		}
		if strings.Trim(meta[2], "0") == "" {
			// Added by the demand: absent from the base.
			if _, err = Run(ctx, dest, "", "", nil, "update-index", "--force-remove", "--", name); err != nil {
				return err
			}
			continue
		}
		if meta[0] != "160000" {
			content, err := Run(ctx, workspace, "", "", nil, "cat-file", "blob", meta[2])
			if err != nil {
				return err
			}
			if _, err = Run(ctx, dest, "", "", content, "hash-object", "-w", "--no-filters", "--stdin"); err != nil {
				return err
			}
		}
		if _, err = Run(ctx, dest, "", "", nil, "update-index", "--add", "--cacheinfo", meta[0]+","+meta[2]+","+name); err != nil {
			return err
		}
	}
	tree, err := Run(ctx, dest, "", "", nil, "write-tree")
	if err != nil {
		return err
	}
	first, err := Run(ctx, dest, "", "", nil, "commit-tree", strings.TrimSpace(string(tree)), "-m", "Base da demanda")
	if err != nil {
		return err
	}
	head, err := Run(ctx, dest, "", "", nil, "commit-tree", strings.TrimSpace(string(candidate)), "-p", strings.TrimSpace(string(first)), "-m", "Snapshot do produto")
	if err != nil {
		return err
	}
	if _, err = Run(ctx, dest, "", "", nil, "update-ref", "HEAD", strings.TrimSpace(string(head))); err != nil {
		return err
	}
	// The index goes back to the head; the entries that did not change keep their stat data.
	_, err = Run(ctx, dest, "", "", nil, "reset", "-q")
	return err
}

func archive(ctx context.Context, workspace, sha string, read func(io.Reader) error) error {
	cmd := exec.CommandContext(ctx, "git", "-c", "core.hooksPath="+os.DevNull, "-c", "core.fsmonitor=false", "-c", "core.longpaths=true", "archive", "--format=tar", sha)
	cmd.Dir = workspace
	cmd.Env = Environment()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	if err = read(out); err != nil {
		// The reader gave up: git must not stay blocked on a full pipe.
		cmd.Process.Kill()
		cmd.Wait()
		return err
	}
	// tar ends before the padding git still writes: without draining it, git blocks on a
	// full pipe and Wait never returns.
	io.Copy(io.Discard, out)
	if err = cmd.Wait(); err != nil {
		return fmt.Errorf("git archive: %s", strings.TrimSpace(stderr.String()))
	}
	return nil
}

// extract writes the regular files and directories of a tar under dest; links, devices and
// paths that leave dest are refused.
func extract(tr *tar.Reader, dest string, times map[string]time.Time) error {
	var err error
	for {
		h, e := tr.Next()
		if e == io.EOF {
			return nil
		}
		if e != nil {
			return e
		}
		clean := filepath.Clean(filepath.FromSlash(h.Name))
		if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
			return errors.New("caminho inválido no snapshot")
		}
		file := filepath.Join(dest, clean)
		switch h.Typeflag {
		case tar.TypeXGlobalHeader, tar.TypeXHeader:
			continue
		case tar.TypeDir:
			if err = os.MkdirAll(file, 0777); err != nil {
				return err
			}
		case tar.TypeReg:
			if err = os.MkdirAll(filepath.Dir(file), 0777); err != nil {
				return err
			}
			f, e := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_EXCL, os.FileMode(h.Mode)|0666)
			if e != nil {
				return e
			}
			_, e = io.Copy(f, tr)
			f.Close()
			if e != nil {
				return e
			}
			if when, ok := times[h.Name]; ok {
				if e = os.Chtimes(file, when, when); e != nil {
					return e
				}
			}
		default:
			return fmt.Errorf("snapshot contém link ou tipo não suportado: %s", h.Name)
		}
	}
}

// WindowsBuildOutput lists files Delphi, MSBuild and Visual Studio generate while building.
var WindowsBuildOutput = []string{"__history/", "__recovery/", "*.dcu", "*.dcp", "*.bpl", "*.drc", "*.map", "*.rsm", "*.tds", "*.obj", "*.o", "*.pdb", "*.ilk", "*.exe", "*.dll", "*.local", "*.identcache", "*.tvsconfig", "*.dsk", "*.stat", "*.~*", "Win32/", "Win64/", "bin/", "obj/"}

// Versionable keeps the files that no ignore rule of the product covers. A file can be
// versioned and still covered by a .gitignore rule (added with --force: build output committed
// by mistake, or a file the product keeps on purpose despite a broad rule). The gates use it:
// a gate that rebuilds such a file is not writing versionable code. The stages do not: what an
// agent changes in a versioned file is delivered, whatever the ignore rules say.
func Versionable(ctx context.Context, dir string, files []string) ([]string, error) {
	if len(files) == 0 {
		return files, nil
	}
	// --no-index: the rules apply to versioned files too. Exit 1 with nothing on stderr means
	// no file matched; any other failure is an error.
	out, err := Run(ctx, dir, "", "", []byte(strings.Join(files, "\x00")+"\x00"), "check-ignore", "--no-index", "-z", "--stdin")
	if err != nil {
		if err.Error() != "git check-ignore: " {
			return nil, err
		}
		return files, nil
	}
	ignored := map[string]bool{}
	for _, f := range strings.Split(string(out), "\x00") {
		ignored[f] = true
	}
	kept := []string{}
	for _, f := range files {
		if !ignored[f] {
			kept = append(kept, f)
		}
	}
	return kept, nil
}

// Exclude ignores untracked files matching patterns in a stage snapshot.
// Tracked files are unaffected: a change to a versioned file still enters the patch.
func Exclude(dir string, patterns []string) error {
	info := filepath.Join(dir, ".git", "info")
	if err := os.MkdirAll(info, 0777); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(info, "exclude"), []byte(strings.Join(patterns, "\n")+"\n"), 0666)
}
func Changes(ctx context.Context, dir, baseline string) ([]byte, []string, error) {
	// A harness can edit its disposable .git. Never execute hooks, filters or
	// fsmonitor from that configuration on the controller.
	if err := filepath.Walk(filepath.Join(dir, ".git"), func(p string, i os.FileInfo, e error) error {
		if e != nil {
			return e
		}
		if i.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("link não permitido na entrega: %s", p)
		}
		return nil
	}); err != nil {
		return nil, nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "config"), []byte("[core]\n\trepositoryformatversion = 0\n\tbare = false\n\tfilemode = false\n"), 0600); err != nil {
		return nil, nil, err
	}
	// The stage has ended, so no git of the harness is alive: a lock it left behind (a git
	// killed with the session, copied back from the VM) is stale and would refuse the add.
	if err := os.Remove(filepath.Join(dir, ".git", "index.lock")); err != nil && !os.IsNotExist(err) {
		return nil, nil, err
	}
	if _, err := Run(ctx, dir, "", "", nil, "add", "-A"); err != nil {
		return nil, nil, err
	}
	index, err := Run(ctx, dir, "", "", nil, "ls-files", "--stage", "-z")
	if err != nil {
		return nil, nil, err
	}
	for _, entry := range strings.Split(string(index), "\x00") {
		if strings.HasPrefix(entry, "120000 ") || strings.HasPrefix(entry, "160000 ") {
			return nil, nil, errors.New("links e submódulos não são permitidos na entrega versionada")
		}
	}
	b, err := Run(ctx, dir, "", "", nil, "diff", "--cached", "--name-only", "-z", baseline)
	if err != nil {
		return nil, nil, err
	}
	files := []string{}
	for _, f := range strings.Split(string(b), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	patch, err := Run(ctx, dir, "", "", nil, "diff", "--cached", "--binary", baseline)
	if len(patch) > 20<<20 {
		return nil, nil, errors.New("alteração excede 20 MB; arquivos gerados não devem entrar no código")
	}
	return patch, files, err
}
func (g *Git) Apply(ctx context.Context, d *core.Demand, patch []byte, message string) error {
	if len(patch) == 0 {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.ownWorktree(ctx, *d); err != nil {
		return err
	}
	sha, err := Head(ctx, d.Workspace)
	if err != nil {
		return err
	}
	if sha != d.CandidateSHA {
		return errors.New("worktree mudou fora do controlador")
	}
	if _, err = Run(ctx, d.Workspace, "", "", patch, "apply", "--index", "--whitespace=nowarn", "-"); err != nil {
		return err
	}
	if _, err = Run(ctx, d.Workspace, "", "", nil, "commit", "-m", message); err != nil {
		return err
	}
	d.CandidateSHA, err = Head(ctx, d.Workspace)
	d.TestedSHA = ""
	d.ReviewedSHA = ""
	if err != nil {
		return err
	}
	return g.recordCommit(d, "demand", sha, "")
}

// Restart discards the work of the demand: its own branch, in its own worktree, goes back to
// the origin commit (BaseSHA). Nothing outside that worktree and branch is touched, and
// nothing is pushed. A target the branch had already integrated (MergeTarget) is merged
// again, so that TargetSHA keeps describing the branch; if that merge fails, the branch
// returns to where it was and the demand does not change.
func (g *Git) Restart(ctx context.Context, d *core.Demand) error {
	if d.Workspace == "" || d.BaseSHA == "" {
		return errors.New("branch fora do escopo da demanda")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.ownWorktree(ctx, *d); err != nil {
		return err
	}
	head, err := Head(ctx, d.Workspace)
	if err != nil {
		return err
	}
	if head != d.CandidateSHA {
		return errors.New("worktree mudou fora do controlador")
	}
	branch, err := Run(ctx, d.Workspace, "", "", nil, "symbolic-ref", "--short", "HEAD")
	if err != nil || strings.TrimSpace(string(branch)) != core.LocalBranch(d.ID) {
		return errors.New("worktree fora da branch da demanda")
	}
	contains := func(commit, sha string) bool {
		b, err := Run(ctx, d.Workspace, "", "", nil, "merge-base", sha, commit)
		return err == nil && strings.TrimSpace(string(b)) == sha
	}
	integrated := d.TargetSHA != "" && contains(head, d.TargetSHA) && !contains(d.BaseSHA, d.TargetSHA)
	if _, err = Run(ctx, d.Workspace, "", "", nil, "reset", "--hard", d.BaseSHA); err != nil {
		return err
	}
	if integrated {
		if _, err = Run(ctx, d.Workspace, "", "", nil, "merge", "--no-edit", d.TargetSHA); err != nil {
			Run(ctx, d.Workspace, "", "", nil, "merge", "--abort")
			Run(ctx, d.Workspace, "", "", nil, "reset", "--hard", head)
			return fmt.Errorf("conflito ao reintegrar a branch de destino: %w", err)
		}
	}
	d.CandidateSHA, err = Head(ctx, d.Workspace)
	d.TestedSHA = ""
	d.ReviewedSHA = ""
	if err != nil {
		return err
	}
	return g.recordCommit(d, "restart", d.BaseSHA, d.TargetSHA, head)
}

func (g *Git) Push(ctx context.Context, d core.Demand, token string) error {
	sha, err := g.pushable(ctx, d)
	if err != nil {
		return err
	}
	if sha != d.TestedSHA || sha != d.ReviewedSHA {
		return errors.New("commit atual não possui testes e revisão aprovados")
	}
	if _, err := Run(ctx, d.Workspace, "", "", nil, "merge-base", "--is-ancestor", d.TargetSHA, sha); err != nil {
		return errors.New("o candidato validado ainda não integra o commit de destino")
	}
	scope, err := g.Scope(ctx, d)
	if err != nil {
		return err
	}
	d.ChangeScope = scope
	if !core.ScopeAccepted(d) {
		return errors.New("escopo externo ou desconhecido do PR exige decisão humana sobre estes commits")
	}
	return push(ctx, d, sha, token)
}

// PushBranch publishes the branch of a demand a human closed without a PR/MR (decision 33),
// so the work can go on outside the platform. No approval is required: the human decided,
// and nothing is opened for merge.
func (g *Git) PushBranch(ctx context.Context, d core.Demand, token string) error {
	sha, err := g.pushable(ctx, d)
	if err != nil {
		return err
	}
	return push(ctx, d, sha, token)
}

// pushable checks that the published name is the demand's own (the local branch, or the name
// its kind and ref give) and that the worktree is at the commit the controller recorded.
func (g *Git) pushable(ctx context.Context, d core.Demand) (string, error) {
	if err := g.ownWorktree(ctx, d); err != nil {
		return "", err
	}
	if d.Branch != core.LocalBranch(d.ID) && (d.Branch == "" || d.Branch != core.BranchName(d.Kind, d.Ref)) {
		return "", errors.New("branch fora do escopo da demanda")
	}
	if err := ValidateBranch(d.Branch); err != nil {
		return "", err
	}
	sha, err := Head(ctx, d.Workspace)
	if err != nil {
		return "", err
	}
	if sha != d.CandidateSHA {
		return "", errors.New("worktree mudou fora do controlador")
	}
	return sha, nil
}

// push never forces: a branch of the same name that already exists in the repository with
// other commits (created by hand, or by an earlier demand) refuses the push.
func push(ctx context.Context, d core.Demand, sha, token string) error {
	_, err := Run(ctx, d.Workspace, token, d.Product.RepoURL, nil, "push", "origin", sha+":refs/heads/"+d.Branch)
	if err != nil && (strings.Contains(err.Error(), "non-fast-forward") || strings.Contains(err.Error(), "rejected")) {
		return fmt.Errorf("a branch %s já existe no repositório com outro histórico; a plataforma não sobrescreve branch: renomeie ou remova a branch remota e retome a demanda (%w)", d.Branch, err)
	}
	return err
}

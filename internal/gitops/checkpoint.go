package gitops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/marcos14/praxis/internal/security"
)

const CheckpointBytes = 20 << 20
const checkpointFiles = 1000

// CheckpointBase is cloned before the agent starts, outside its mounts. No git
// command used for recovery reads the repository configuration or objects it wrote.
type CheckpointBase struct{ Dir, Head, Tree string }

func NewCheckpointBase(ctx context.Context, workspace, dest string) (*CheckpointBase, error) {
	if _, err := Run(ctx, "", "", "", nil, "clone", "--bare", "--no-hardlinks", "--", workspace, dest); err != nil {
		return nil, err
	}
	b := &CheckpointBase{Dir: dest}
	// Drop local config, including any filter, alternate or remote. This clone is
	// made from the controller's fresh snapshot, never from a returned workspace.
	if err := os.WriteFile(filepath.Join(dest, "config"), []byte("[core]\n\trepositoryformatversion = 0\n\tbare = true\n\tfilemode = false\n\tautocrlf = false\n"), 0600); err != nil {
		return nil, err
	}
	head, err := b.run(ctx, "", nil, 256, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	b.Head = strings.TrimSpace(string(head))
	tree, err := b.run(ctx, "", nil, 256, "rev-parse", "HEAD^{tree}")
	if err != nil {
		return nil, err
	}
	b.Tree = strings.TrimSpace(string(tree))
	// Keep controller exclusions (notably generated Windows binaries) in the
	// private repository used to enumerate untracked files.
	if data, err := os.ReadFile(filepath.Join(workspace, ".git", "info", "exclude")); err == nil {
		if err = os.WriteFile(filepath.Join(dest, "info", "exclude"), data, 0600); err != nil {
			return nil, err
		}
	}
	return b, nil
}

type cappedOutput struct {
	bytes.Buffer
	max int
}

func (w *cappedOutput) Write(p []byte) (int, error) {
	if len(p) > w.max-w.Len() {
		return 0, errors.New("checkpoint excede limite de bytes")
	}
	return w.Buffer.Write(p)
}

func (b *CheckpointBase) run(ctx context.Context, workspace string, input []byte, limit int, args ...string) ([]byte, error) {
	base := []string{"--git-dir=" + b.Dir, "-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false", "-c", "core.pager=cat", "-c", "core.quotePath=true", "-c", "core.longpaths=true"}
	if workspace != "" {
		base = append(base, "--work-tree="+workspace, "-c", "core.bare=false")
	}
	cmd := exec.CommandContext(ctx, "git", append(base, args...)...)
	cmd.Dir = b.Dir
	if workspace != "" {
		cmd.Dir = workspace
	}
	cmd.Env = Environment()
	cmd.Env = append(cmd.Env, "GIT_NO_REPLACE_OBJECTS=1")
	cmd.Stdin = bytes.NewReader(input)
	out, stderr := &cappedOutput{max: limit}, &cappedOutput{max: 4096}
	cmd.Stdout, cmd.Stderr = out, stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// Neither filenames nor git diagnostics from an untrusted patch are safe
		// error text: they can themselves contain a credential.
		return nil, errors.New("checkpoint: operação Git recusada ou limite excedido")
	}
	return out.Bytes(), nil
}

func checkpointPath(name string) bool {
	if name == "" || len(name) > 1024 || path.IsAbs(name) || path.Clean(name) != name || strings.ContainsAny(name, "\\:\x00\r\n\t") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." || part == "." || strings.EqualFold(part, ".git") || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return false
		}
	}
	return true
}

func secretInCheckpoint(data []byte, secrets []string) bool {
	if security.Redact(string(data)) != string(data) {
		return true
	}
	for _, secret := range secrets {
		if secret != "" && bytes.Contains(data, []byte(secret)) {
			return true
		}
	}
	return false
}

// Capture reads only versionable changes using the private index. The agent's
// .git, including commondir, alternates, replacement refs and hooks, is irrelevant.
func (b *CheckpointBase) Capture(ctx context.Context, workspace string, secrets []string) ([]byte, int, error) {
	if _, err := b.run(ctx, workspace, nil, 1024, "read-tree", b.Head); err != nil {
		return nil, 0, err
	}
	raw, err := b.run(ctx, workspace, nil, 2<<20, "ls-files", "--modified", "--deleted", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, 0, err
	}
	seen, total := map[string]bool{}, int64(0)
	for _, name := range strings.Split(string(raw), "\x00") {
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		if len(seen) > checkpointFiles || !checkpointPath(name) {
			return nil, 0, errors.New("checkpoint: caminhos ou quantidade de arquivos recusados")
		}
		file, e := security.SafeFile(workspace, name)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return nil, 0, errors.New("checkpoint: link ou arquivo não regular recusado")
		}
		info, e := os.Stat(file)
		if e != nil {
			return nil, 0, e
		}
		total += info.Size()
		if total > CheckpointBytes {
			return nil, 0, errors.New("checkpoint excede 20 MB de arquivos alterados")
		}
	}
	if _, err = b.run(ctx, workspace, nil, 1024, "add", "-A"); err != nil {
		return nil, 0, err
	}
	patch, err := b.run(ctx, workspace, nil, CheckpointBytes, "diff", "--cached", "--binary", "--no-ext-diff", "--no-textconv", "--no-renames", b.Head)
	if err != nil {
		return nil, 0, err
	}
	n, err := b.Validate(ctx, patch, secrets)
	return patch, n, err
}

// Validate applies only to the private index. Bound binary literals before git
// inflates them; binary deltas are refused because their target size is encoded
// inside the compressed instructions. Read resulting blobs, including binaries,
// so a secret hidden by the patch encoding cannot escape detection.
func (b *CheckpointBase) Validate(ctx context.Context, patch []byte, secrets []string) (int, error) {
	if len(patch) > CheckpointBytes {
		return 0, errors.New("checkpoint excede 20 MB")
	}
	if secretInCheckpoint(patch, secrets) {
		return 0, errors.New("checkpoint contém segredo; rascunho recusado")
	}
	binary := false
	var expanded uint64
	entries := 0
	for _, line := range strings.Split(string(patch), "\n") {
		if strings.HasPrefix(line, "diff --git ") {
			binary = false
			entries++
			if entries > checkpointFiles {
				return 0, errors.New("checkpoint: quantidade de arquivos recusada")
			}
		}
		if line == "GIT binary patch" {
			binary = true
		}
		if binary && strings.HasPrefix(line, "delta ") {
			return 0, errors.New("checkpoint: delta binário não suportado")
		}
		if binary && strings.HasPrefix(line, "literal ") {
			n, err := strconv.ParseUint(strings.TrimPrefix(line, "literal "), 10, 64)
			if err != nil || n > CheckpointBytes || expanded+n > CheckpointBytes {
				return 0, errors.New("checkpoint: conteúdo binário excede limite")
			}
			expanded += n
		}
	}
	if _, err := b.run(ctx, "", nil, 1024, "read-tree", b.Head); err != nil {
		return 0, err
	}
	if len(patch) == 0 {
		return 0, nil
	}
	if _, err := b.run(ctx, "", patch, 1024, "apply", "--cached", "--whitespace=nowarn", "-"); err != nil {
		return 0, err
	}
	raw, err := b.run(ctx, "", nil, 2<<20, "diff", "--cached", "--raw", "--no-abbrev", "--no-renames", "-z", b.Head)
	if err != nil {
		return 0, err
	}
	if len(raw) == 0 {
		return 0, nil
	}
	fields := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	if len(fields)%2 != 0 || len(fields)/2 > checkpointFiles {
		return 0, errors.New("checkpoint: quantidade de arquivos recusada")
	}
	total := int64(0)
	for i := 0; i < len(fields); i += 2 {
		meta := strings.Fields(fields[i])
		name := fields[i+1]
		if len(meta) != 5 || !checkpointPath(name) || (meta[1] != "000000" && meta[1] != "100644" && meta[1] != "100755") {
			return 0, errors.New("checkpoint: caminho, link ou submódulo recusado")
		}
		if secretInCheckpoint([]byte(name), secrets) {
			return 0, errors.New("checkpoint contém segredo; rascunho recusado")
		}
		if meta[1] == "000000" {
			continue
		}
		size, err := b.run(ctx, "", nil, 64, "cat-file", "-s", meta[3])
		if err != nil {
			return 0, err
		}
		n, err := strconv.ParseInt(strings.TrimSpace(string(size)), 10, 64)
		total += n
		if err != nil || n < 0 || total > CheckpointBytes {
			return 0, errors.New("checkpoint excede 20 MB de arquivos alterados")
		}
		data, err := b.run(ctx, "", nil, int(n)+1, "cat-file", "blob", meta[3])
		if err != nil {
			return 0, err
		}
		if secretInCheckpoint(data, secrets) {
			return 0, errors.New("checkpoint contém segredo; rascunho recusado")
		}
	}
	return len(fields) / 2, nil
}

// Restore only changes a fresh disposable workspace. The original index is reset
// before applying; no old approval or commit is carried over with the patch.
func (b *CheckpointBase) Restore(ctx context.Context, workspace string, patch []byte, secrets []string) error {
	if _, err := b.Validate(ctx, patch, secrets); err != nil {
		return err
	}
	if _, err := b.run(ctx, workspace, nil, 1024, "read-tree", b.Head); err != nil {
		return err
	}
	if _, err := b.run(ctx, workspace, patch, 1024, "apply", "--whitespace=nowarn", "-"); err != nil {
		return err
	}
	// git apply writes the files it creates or changes as the controller (root on Linux), with its
	// umask: without this the stage, uid 1000, could not edit the work it got back (decision 61).
	return StageWritable(workspace)
}

func ReadCheckpointFile(root, name string, limit int64) ([]byte, error) {
	p, err := security.SafeFile(root, name)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("checkpoint: arquivo excede limite")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		return nil, errors.New("checkpoint: arquivo excede limite")
	}
	return data, err
}

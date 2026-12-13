package gitops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
)

var baselineSHA = regexp.MustCompile(`^[a-f0-9]{40}([a-f0-9]{24})?$`)

// BaselineSource makes a private object copy before any gate runs. Only the
// caller's frozen origin/target SHA is subsequently extracted; no canonical
// worktree is mounted, checked out, reset or executed.
func BaselineSource(ctx context.Context, source, sha, dest string) error {
	if !baselineSHA.MatchString(sha) || source == "" {
		return errors.New("commit de baseline inválido")
	}
	if err := noLinkedPath(source); err != nil {
		return err
	}
	if err := noLinkedPath(dest); err != nil {
		return err
	}
	if _, err := Run(ctx, "", "", "", nil, "clone", "--bare", "--no-local", "--", source, dest); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dest, "config"), []byte("[core]\n\trepositoryformatversion = 0\n\tbare = true\n\tlongpaths = true\n"), 0600); err != nil {
		return err
	}
	_, err := Run(ctx, dest, "", "", nil, "cat-file", "-e", sha+"^{commit}")
	return err
}

package gitops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// An unfinished intent has never been delivered to a harness. Rebuild only its
// index and missing checkout files, after checking EVERY existing file against
// the frozen commit. Existing modifications and extras are preserved and refused.
func recoverCheckout(ctx context.Context, workspace, sha string) error {
	tree, err := Tree(ctx, workspace, sha)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	err = filepath.Walk(workspace, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == workspace {
			return nil
		}
		rel, err := filepath.Rel(workspace, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == ".git" {
			if info.Mode()&os.ModeSymlink != 0 || info.IsDir() {
				return errors.New("metadados da worktree interrompida são inválidos")
			}
			return nil
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("preparo interrompido contém link em %s; preservado", rel)
		}
		if info.IsDir() {
			for name := range tree {
				if strings.HasPrefix(name, rel+"/") {
					return nil
				}
			}
			return fmt.Errorf("preparo interrompido contém diretório extra %s; preservado", rel)
		}
		if !info.Mode().IsRegular() || tree[rel] == "" {
			return fmt.Errorf("preparo interrompido contém arquivo extra %s; preservado", rel)
		}
		out, err := Run(ctx, workspace, "", "", nil, "hash-object", "--path="+rel, "--", rel)
		if err != nil {
			return err
		}
		if strings.TrimSpace(string(out)) != tree[rel] {
			return fmt.Errorf("preparo interrompido contém conteúdo alterado em %s; preservado", rel)
		}
		seen[rel] = true
		return nil
	})
	if err != nil {
		return err
	}
	entries, err := Run(ctx, workspace, "", "", nil, "ls-tree", "-rz", sha)
	if err != nil {
		return err
	}
	modes := map[string]string{}
	for _, entry := range strings.Split(string(entries), "\x00") {
		if strings.HasPrefix(entry, "120000 ") || strings.HasPrefix(entry, "160000 ") {
			return errors.New("preparo contém link ou submódulo versionado")
		}
		meta, name, _ := strings.Cut(entry, "\t")
		fields := strings.Fields(meta)
		if len(fields) == 3 {
			modes[name] = fields[0]
		}
	}
	index, err := Run(ctx, workspace, "", "", nil, "ls-files", "--stage", "-z")
	if err != nil {
		return err
	}
	for _, entry := range strings.Split(string(index), "\x00") {
		if entry == "" {
			continue
		}
		meta, name, _ := strings.Cut(entry, "\t")
		fields := strings.Fields(meta)
		if len(fields) != 3 || fields[2] != "0" || fields[0] != modes[name] || fields[1] != tree[name] {
			return fmt.Errorf("índice do preparo contém alteração em %s; preservada", name)
		}
	}
	var missing []string
	for path := range tree {
		if !seen[path] {
			missing = append(missing, path)
		}
	}
	// Only this unfinished, owned worktree can have a stale preparation lock.
	// Its private gitdir must remain inside this repository's worktree metadata.
	gitdir, err := Run(ctx, workspace, "", "", nil, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	common, err := Run(ctx, workspace, "", "", nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	private := strings.TrimSpace(string(gitdir))
	root := filepath.Join(strings.TrimSpace(string(common)), "worktrees")
	rel, err := filepath.Rel(root, private)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return errors.New("metadados privados do preparo fora do repositório")
	}
	lock := filepath.Join(private, "index.lock")
	if err = noLinkedPath(lock); err != nil {
		return err
	}
	if info, err := os.Lstat(lock); err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("lock do preparo não é arquivo regular")
		}
		if err = os.Remove(lock); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err = Run(ctx, workspace, "", "", nil, "read-tree", sha); err != nil {
		return err
	}
	if len(missing) > 0 {
		_, err = Run(ctx, workspace, "", "", []byte(strings.Join(missing, "\x00")+"\x00"), "checkout-index", "-z", "--stdin")
	}
	return err
}

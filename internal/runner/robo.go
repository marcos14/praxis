package runner

import (
	"bytes"
	"fmt"
	"github.com/junsoft/orquestrador-harness/deploy"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// writeRobo copies the interface test core (deploy/robo) to dir, as the VM receives it on
// every boot. Batch files get CRLF line endings, which cmd needs for labels and blocks.
func writeRobo(dir string) error {
	return fs.WalkDir(deploy.Robo, "robo", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "__pycache__" {
			return fs.SkipDir
		}
		target := filepath.Join(dir, filepath.FromSlash(p))
		if d.IsDir() {
			return os.MkdirAll(target, 0700)
		}
		b, err := deploy.Robo.ReadFile(p)
		if err != nil {
			return err
		}
		if strings.HasSuffix(p, ".cmd") {
			b = bytes.ReplaceAll(bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")), []byte("\n"), []byte("\r\n"))
		}
		return os.WriteFile(target, b, 0600)
	})
}

const (
	maxEvidenceFiles   = 500
	maxEvidenceSummary = 16 << 10
)

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// CollectEvidence moves the evidence a gate left in its workspace (core.EvidenceDir) to
// output/gates/NN-name, where the artifact routes of the run list it. It returns the files
// relative to output and the evidence summaries (resumo.txt) the tool wrote, if any.
// Links are dropped: the folder came from a disposable environment.
func CollectEvidence(workspace, output string, index int, name string) ([]string, string, error) {
	src := filepath.Join(workspace, core.EvidenceDir)
	info, err := os.Lstat(src)
	if err != nil {
		return nil, "", nil
	}
	if !info.IsDir() {
		return nil, "", os.RemoveAll(src)
	}
	slug := strings.Trim(unsafeName.ReplaceAllString(name, "-"), "-.")
	if slug == "" {
		slug = "verificacao"
	}
	dst := filepath.Join(output, "gates", fmt.Sprintf("%02d-%s", index, slug))
	if err = os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return nil, "", err
	}
	if err = os.RemoveAll(dst); err != nil {
		return nil, "", err
	}
	if err = os.Rename(src, dst); err != nil {
		os.RemoveAll(src)
		return nil, "", err
	}
	var files, summaries []string
	err = filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 || (!d.IsDir() && !d.Type().IsRegular()) {
			return os.Remove(p)
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(output, p)
		if err != nil {
			return err
		}
		if len(files) < maxEvidenceFiles {
			files = append(files, filepath.ToSlash(rel))
		}
		if d.Name() == "resumo.txt" {
			if b, err := os.ReadFile(p); err == nil && len(b) <= maxEvidenceSummary {
				summaries = append(summaries, strings.TrimSpace(string(b)))
			}
		}
		return nil
	})
	return files, strings.Join(summaries, "\n\n"), err
}

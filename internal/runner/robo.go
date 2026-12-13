package runner

import (
	"bytes"
	"fmt"
	"github.com/marcos14/praxis/deploy"
	"github.com/marcos14/praxis/internal/core"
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
	var total int64
	var overflow bool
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
		// Protocol temporaries and the controller-owned normalized artifact are
		// never accepted from the guest, even if the process stopped mid-write.
		if d.Name() == CaseManifest+".tmp" || d.Name() == CaseNormalized {
			return os.Remove(p)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if len(files) >= maxEvidenceFiles || info.Size() > 256<<20 || total+info.Size() > 512<<20 {
			overflow = true
			return os.Remove(p)
		}
		total += info.Size()
		rel, err := filepath.Rel(output, p)
		if err != nil {
			return err
		}
		if len(files) < maxEvidenceFiles {
			files = append(files, filepath.ToSlash(rel))
		}
		if d.Name() == "resumo.txt" && info.Size() <= maxEvidenceSummary {
			if b, err := os.ReadFile(p); err == nil && len(b) <= maxEvidenceSummary {
				summaries = append(summaries, strings.TrimSpace(string(b)))
			}
		}
		return nil
	})
	if err == nil && overflow {
		err = fmt.Errorf("evidências excedem o limite de arquivos ou tamanho")
	}
	return files, strings.Join(summaries, "\n\n"), err
}

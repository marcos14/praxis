package runner

import (
	"io/fs"
	"path"
	"path/filepath"
	"strings"

	"github.com/marcos14/praxis/deploy"
	"github.com/marcos14/praxis/internal/core"
)

// ReaderDir is the folder of the reader of pages and PDFs (deploy/leitor) under input.
const ReaderDir = "leitor"

// stageReader delivers the reader to a deep triage that has the internet (decision 115): the second
// way for the public page the web tools of the harness cannot open and for the document in PDF.
// It goes in the input of the stage, so no image and no other stage changes.
func stageReader(in string, r Request) error {
	if !r.DeepTriage || !r.WebSearch {
		return nil
	}
	return fs.WalkDir(deploy.Leitor, "leitor", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "tests" {
				return fs.SkipDir
			}
			return nil
		}
		b, err := deploy.Leitor.ReadFile(p)
		if err != nil {
			return err
		}
		return writeInput(filepath.Join(in, ReaderDir), strings.TrimPrefix(p, "leitor/"), b)
	})
}

// readerCommand is how the agent calls the reader in the machine of the product.
func readerCommand(p core.Product) string {
	if p.Windows() {
		return `node C:\w\input\` + ReaderDir + `\leitor.mjs`
	}
	return "node " + path.Join("/input", ReaderDir, "leitor.mjs")
}

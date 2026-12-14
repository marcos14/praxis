package runner

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
)

// findingArtifacts checks only artifacts cited to resolve a structured finding.
// Legacy evidence remains descriptive; an exact passed test command is also valid proof.
func findingArtifacts(out string, r core.Report) error {
	commands := map[string]bool{}
	for _, test := range r.Tests {
		if test.Status == "passed" {
			commands[test.Command] = true
		}
	}
	for _, finding := range r.FindingDetails {
		if (finding.State != "corrected" && finding.State != "confirmed") || commands[finding.Evidence] {
			continue
		}
		for _, evidence := range r.Evidence {
			if evidence.Artifact == "" || evidence.Artifact != finding.Evidence {
				continue
			}
			invalid := fmt.Errorf("artefato da resolução do achado %s precisa ser um arquivo regular dentro da saída, sem links nem o próprio report.json", finding.ID)
			name := strings.ReplaceAll(evidence.Artifact, `\`, "/")
			if strings.HasPrefix(name, "/out/") {
				name = strings.TrimPrefix(name, "/out/")
			} else if strings.HasPrefix(strings.ToLower(name), "c:/w/out/") {
				name = name[len("c:/w/out/"):]
			}
			if strings.Contains(name, ":") || strings.HasPrefix(name, "/") || strings.EqualFold(path.Clean(name), "report.json") {
				return invalid
			}
			for _, part := range strings.Split(name, "/") {
				if part == ".." {
					return invalid
				}
			}
			file, err := security.SafeFile(out, name)
			if err != nil {
				return invalid
			}
			info, err := os.Stat(file)
			if err != nil {
				return invalid
			}
			report, err := os.Stat(filepath.Join(out, "report.json"))
			if err != nil || os.SameFile(info, report) {
				return invalid
			}
		}
	}
	return nil
}

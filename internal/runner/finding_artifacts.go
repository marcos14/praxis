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
		// An observation needs no evidence of a resolution (adjustment of the form of the report, 4a1).
		if (finding.State != "corrected" && finding.State != "confirmed") || finding.Kind == "observation" || commands[finding.Evidence] {
			continue
		}
		for _, evidence := range r.Evidence {
			if evidence.Artifact == "" || evidence.Artifact != finding.Evidence {
				continue
			}
			if info, ok := outputFile(out, evidence.Artifact); !ok || !notReport(out, info, false) {
				return fmt.Errorf("artefato da resolução do achado %s precisa ser um arquivo regular dentro da saída, sem links nem o próprio report.json", finding.ID)
			}
		}
	}
	return nil
}

// OutputArtifact says whether name is a regular file of the output folder out of a run, as an agent
// cites it (relative, or under /out or C:\w\out), without links, without leaving the folder and
// other than the report itself (decision 92: the evidence of a finding that returns the demand).
func OutputArtifact(out, name string) bool {
	info, ok := outputFile(out, strings.TrimSpace(name))
	return ok && info.Mode().IsRegular() && notReport(out, info, true)
}

// outputFile is the file name in the output folder out, without links and without leaving it.
func outputFile(out, name string) (os.FileInfo, bool) {
	name = strings.ReplaceAll(name, `\`, "/")
	if strings.HasPrefix(name, "/out/") {
		name = strings.TrimPrefix(name, "/out/")
	} else if strings.HasPrefix(strings.ToLower(name), "c:/w/out/") {
		name = name[len("c:/w/out/"):]
	}
	if name == "" || strings.Contains(name, ":") || strings.HasPrefix(name, "/") || strings.EqualFold(path.Clean(name), "report.json") {
		return nil, false
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return nil, false
		}
	}
	file, err := security.SafeFile(out, name)
	if err != nil {
		return nil, false
	}
	info, err := os.Stat(file)
	return info, err == nil
}

// notReport says the file is not the report of the output; without a report there, it is absent.
func notReport(out string, info os.FileInfo, absent bool) bool {
	report, err := os.Stat(filepath.Join(out, "report.json"))
	if err != nil {
		return absent
	}
	return !os.SameFile(info, report)
}

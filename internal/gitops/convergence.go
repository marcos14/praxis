package gitops

import (
	"bufio"
	"bytes"
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// What the rule of what returns a demand (decision 92, core/convergence.go) asks of the repository:
// the lines the diff of the demand added, and whether a line exists in a file at its base. The range
// is the one of ReviewDiff.

var hunk = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@`)

// DemandBase is the commit the diff of the demand starts from (ReviewDiff).
func (g *Git) DemandBase(ctx context.Context, d core.Demand) (string, error) {
	if core.Manual(d) {
		return d.TargetSHA, nil
	}
	s, err := g.Scope(ctx, d)
	if err != nil {
		return "", err
	}
	return s.FinalBaseSHA, nil
}

// AddedLines are the lines the diff from base to the candidate of d adds, by file and line number.
func (g *Git) AddedLines(ctx context.Context, d core.Demand, base string) (map[string]map[int]bool, error) {
	out, err := Run(ctx, g.repo(d.Product), "", "", nil, "diff", "-U0", "--no-color", "--no-ext-diff", base, d.CandidateSHA)
	if err != nil {
		return nil, err
	}
	return addedLines(out), nil
}

// ChangedFiles are the files the diff from base to the candidate of d changes (decision 95: the place
// of a problem older than the demand never is one of them).
func (g *Git) ChangedFiles(ctx context.Context, d core.Demand, base string) ([]string, error) {
	if base == "" || d.CandidateSHA == "" || base == d.CandidateSHA {
		return nil, nil
	}
	out, err := Run(ctx, g.repo(d.Product), "", "", nil, "diff", "--name-only", "--no-renames", "--no-color", "--no-ext-diff", base, d.CandidateSHA)
	if err != nil {
		return nil, err
	}
	files := []string{}
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			files = append(files, l)
		}
	}
	return files, nil
}

func addedLines(diff []byte) map[string]map[int]bool {
	lines := map[string]map[int]bool{}
	file := ""
	s := bufio.NewScanner(bytes.NewReader(diff))
	s.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for s.Scan() {
		l := s.Text()
		switch {
		case strings.HasPrefix(l, "+++ "):
			file = ""
			if name := strings.TrimPrefix(l, "+++ "); strings.HasPrefix(name, "b/") {
				file = name[2:]
			}
		case strings.HasPrefix(l, "@@ ") && file != "":
			m := hunk.FindStringSubmatch(l)
			if m == nil {
				continue
			}
			start, _ := strconv.Atoi(m[1])
			count := 1
			if m[2] != "" {
				count, _ = strconv.Atoi(m[2])
			}
			if lines[file] == nil {
				lines[file] = map[int]bool{}
			}
			for i := 0; i < count; i++ {
				lines[file][start+i] = true
			}
		}
	}
	return lines
}

// LineAt says whether the file path at commit has a line number line.
func (g *Git) LineAt(ctx context.Context, d core.Demand, commit, path string, line int) bool {
	if commit == "" || path == "" || line < 1 || strings.HasPrefix(path, "-") || strings.Contains(path, "..") {
		return false
	}
	out, err := Run(ctx, g.repo(d.Product), "", "", nil, "show", commit+":"+path)
	if err != nil {
		return false
	}
	n := bytes.Count(out, []byte("\n"))
	if len(out) > 0 && out[len(out)-1] != '\n' {
		n++
	}
	return line <= n
}

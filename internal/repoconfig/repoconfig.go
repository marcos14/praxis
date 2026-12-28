// Package repoconfig reads the product's configuration folder (core.ConfigDir) from a
// commit of its repository: instructions, skills and the description of the test
// environment. It is guidance that the agents follow, so the commit matters: development
// follows the snapshot it works on; testing and review follow the target branch, never the
// candidate they validate (see Source).
package repoconfig

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Files the controller interprets, relative to core.ConfigDir. Everything else in the
// folder is delivered as it is, for the agents to consult.
const (
	InstructionsFile = "instrucoes.md"
	EnvFile          = "ambiente-teste.env"
	SkillsDir        = "skills"
	SkillFile        = "SKILL.md"
)

// Limits of the folder read from one commit. Past them, files are left out with a warning:
// a broken folder on the target branch must not stop every demand of the product.
const (
	MaxFiles    = 200
	MaxFileSize = 256 << 10
	MaxTotal    = 2 << 20
	maxPath     = 150 // characters of a path inside the folder (Windows MAX_PATH under C:\w\input)
)

// Skill is a package with a SKILL.md and its support files under skills/<name>/.
type Skill struct {
	Name        string
	Description string
	Body        string // SKILL.md without its frontmatter
}

// EnvVar describes one variable of the test environment; the value is on the platform.
type EnvVar struct {
	Name        string
	Description string
}

// File is a regular file of the folder; Path is relative to core.ConfigDir, with "/".
type File struct {
	Path string
	Data []byte
}

// Config is the folder as read from one commit.
type Config struct {
	Commit       string
	Target       bool // read from the target branch (testing and review)
	Found        bool
	Instructions string
	// Reach is the guidance of the product about what the platform cannot develop or test in it
	// (core.ReachFile; decision 117), quoted only to the analysis of a product that refuses.
	Reach    string
	Skills   []Skill
	Env      []EnvVar
	Files    []File
	Warnings []string
}

// Guidance summarizes where the guidance of a run came from, for the run record.
func (c *Config) Guidance() *core.Guidance {
	g := &core.Guidance{Commit: c.Commit, Target: c.Target, Found: c.Found, Files: len(c.Files), Warnings: c.Warnings}
	for _, s := range c.Skills {
		g.Skills = append(g.Skills, s.Name)
	}
	return g
}

// Source is the commit whose guidance a stage follows. Analysis and development follow the
// snapshot they work on, including what the developer changed in earlier cycles. Testing
// and review follow the demand's target branch commit: an instruction written in this
// demand could otherwise steer the agents that must check it. A change to the folder is
// reviewed as code and guides testers and reviewers only after it is merged.
func Source(d core.Demand, stage core.Stage) (sha string, target bool) {
	if stage == core.Testing || stage == core.Review {
		return d.TargetSHA, true
	}
	return d.CandidateSHA, false
}

var skillName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// Read loads core.ConfigDir from commit sha of the repository at repo (a worktree or clone
// with that commit). It never looks at the files of a workspace. A commit without the
// folder returns Found=false and no error.
func Read(ctx context.Context, repo, sha string, target bool) (*Config, error) {
	c := &Config{Commit: sha, Target: target}
	if sha == "" {
		return c, nil
	}
	tree, err := gitops.Run(ctx, repo, "", "", nil, "ls-tree", "-r", "-l", "-z", "--full-tree", sha, "--", core.ConfigDir)
	if err != nil {
		return nil, fmt.Errorf("leitura da pasta %s: %w", core.ConfigDir, err)
	}
	type entry struct{ path, oid string }
	var entries []entry
	var total int64
	for _, line := range strings.Split(string(tree), "\x00") {
		meta, name, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) != 4 {
			continue
		}
		rel, inside := strings.CutPrefix(name, core.ConfigDir+"/")
		if !inside {
			if name == core.ConfigDir {
				c.warn("%s não é uma pasta; ignorado", core.ConfigDir)
			}
			continue
		}
		c.Found = true
		switch mode := fields[0]; {
		case mode == "120000":
			c.warn("%s: links não são lidos", rel)
			continue
		case fields[1] != "blob" || (mode != "100644" && mode != "100755"):
			c.warn("%s: não é um arquivo comum", rel)
			continue
		}
		if err := checkPath(rel); err != nil {
			c.warn("%s: %v", rel, err)
			continue
		}
		size, _ := strconv.ParseInt(fields[3], 10, 64)
		switch {
		case size > MaxFileSize:
			c.warn("%s: excede %d KB", rel, MaxFileSize>>10)
			continue
		case len(entries) == MaxFiles:
			c.warn("%s: a pasta passa de %d arquivos", rel, MaxFiles)
			continue
		case total+size > MaxTotal:
			c.warn("%s: a pasta passa de %d MB", rel, MaxTotal>>20)
			continue
		}
		total += size
		entries = append(entries, entry{rel, fields[2]})
	}
	if len(entries) == 0 {
		return c, nil
	}
	ids := make([]string, len(entries))
	for i, e := range entries {
		ids[i] = e.oid
	}
	blobs, err := catBlobs(ctx, repo, ids)
	if err != nil {
		return nil, fmt.Errorf("leitura da pasta %s: %w", core.ConfigDir, err)
	}
	for i, e := range entries {
		c.Files = append(c.Files, File{Path: e.path, Data: blobs[i]})
	}
	c.parse()
	return c, nil
}

func (c *Config) warn(format string, args ...any) {
	c.Warnings = append(c.Warnings, fmt.Sprintf(format, args...))
}

// catBlobs reads the objects with one git cat-file --batch, in order.
func catBlobs(ctx context.Context, repo string, ids []string) ([][]byte, error) {
	out, err := gitops.Run(ctx, repo, "", "", []byte(strings.Join(ids, "\n")+"\n"), "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	r := bufio.NewReader(bytes.NewReader(out))
	blobs := make([][]byte, 0, len(ids))
	for range ids {
		header, err := r.ReadString('\n')
		if err != nil {
			return nil, errors.New("saída do git cat-file incompleta")
		}
		fields := strings.Fields(header)
		if len(fields) != 3 || fields[1] != "blob" {
			return nil, fmt.Errorf("objeto inesperado: %s", strings.TrimSpace(header))
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil || size < 0 || size > MaxFileSize {
			return nil, errors.New("tamanho de objeto inválido")
		}
		data := make([]byte, size+1) // content and the trailing newline
		if _, err = io.ReadFull(r, data); err != nil {
			return nil, errors.New("saída do git cat-file incompleta")
		}
		blobs = append(blobs, data[:size])
	}
	return blobs, nil
}

var reservedName = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\..*)?$`)

// checkPath refuses names a Windows guest could not create (the folder is copied there).
func checkPath(rel string) error {
	if !utf8.ValidString(rel) || utf8.RuneCountInString(rel) > maxPath {
		return fmt.Errorf("caminho inválido ou com mais de %d caracteres", maxPath)
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == "." || part == ".." || strings.IndexFunc(part, func(r rune) bool { return r < 0x20 || strings.ContainsRune(`<>:"\|?*`, r) }) >= 0 ||
			strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || reservedName.MatchString(part) {
			return errors.New("nome que o Windows não aceita")
		}
	}
	return nil
}

// text returns the content of a file the agents follow: UTF-8 text without NUL.
func (c *Config) text(f File) (string, bool) {
	b := bytes.TrimPrefix(f.Data, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		c.warn("%s: não é texto UTF-8; ignorado como orientação", f.Path)
		return "", false
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n"), true
}

func (c *Config) parse() {
	for _, f := range c.Files {
		switch {
		case f.Path == InstructionsFile:
			if s, ok := c.text(f); ok {
				c.Instructions = strings.TrimSpace(s)
			}
		case f.Path == core.ReachFile:
			if s, ok := c.text(f); ok {
				c.Reach = strings.TrimSpace(s)
			}
		case f.Path == EnvFile:
			if s, ok := c.text(f); ok {
				c.Env = parseEnv(s)
			}
		case strings.HasPrefix(f.Path, SkillsDir+"/") && strings.HasSuffix(f.Path, "/"+SkillFile) && strings.Count(f.Path, "/") == 2:
			name := strings.Split(f.Path, "/")[1]
			if !skillName.MatchString(name) {
				c.warn("%s: nome de skill inválido (use minúsculas, números e hífen)", f.Path)
				continue
			}
			s, ok := c.text(f)
			if !ok {
				continue
			}
			meta, body := frontmatter(s)
			if meta["description"] == "" {
				c.warn("%s: sem description no cabeçalho", f.Path)
			}
			c.Skills = append(c.Skills, Skill{Name: name, Description: meta["description"], Body: body})
		}
	}
	sort.Slice(c.Skills, func(i, j int) bool { return c.Skills[i].Name < c.Skills[j].Name })
}

// frontmatter splits the YAML header of a SKILL.md into the simple "key: value" pairs the
// controller needs (name and description, including folded > and | blocks) and the body.
func frontmatter(s string) (map[string]string, string) {
	meta := map[string]string{}
	if !strings.HasPrefix(s, "---\n") {
		return meta, s
	}
	head, body, ok := strings.Cut(s[4:], "\n---")
	if !ok {
		return meta, s
	}
	body = strings.TrimPrefix(strings.TrimLeft(body, "-"), "\n")
	key := ""
	for _, line := range strings.Split(head, "\n") {
		if key != "" && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) {
			meta[key] = strings.TrimSpace(meta[key] + " " + strings.TrimSpace(line))
			continue
		}
		key = ""
		k, v, ok := strings.Cut(line, ":")
		if !ok || strings.HasPrefix(line, " ") {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if v == ">" || v == "|" || v == ">-" || v == "|-" {
			key, v = k, ""
		} else if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			if v[0] == '"' {
				if u, err := strconv.Unquote(v); err == nil {
					v = u
				}
			} else {
				v = strings.ReplaceAll(v[1:len(v)-1], "''", "'")
			}
		}
		meta[k] = v
	}
	return meta, body
}

// parseEnv reads the description of the test environment, in .env style: comment lines
// right above a NAME= line describe it. Values are never read: they live on the platform.
func parseEnv(s string) []EnvVar {
	var out []EnvVar
	var notes []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
			notes = nil
		case strings.HasPrefix(line, "#"):
			notes = append(notes, strings.TrimSpace(strings.TrimPrefix(line, "#")))
		default:
			name, _, _ := strings.Cut(strings.TrimPrefix(line, "export "), "=")
			name = strings.TrimSpace(name)
			if core.ValidateTestEnv(name, "x") == nil {
				out = append(out, EnvVar{Name: name, Description: strings.Join(notes, " ")})
			}
			notes = nil
		}
	}
	return out
}

// NativeSkill is the SKILL.md handed to a harness's own skill mechanism: only name and
// description stay in the header, so a repository skill cannot grant tools, hooks, models
// or permissions beyond the stage's.
func NativeSkill(s Skill) []byte {
	desc, _ := json.Marshal(s.Description) // a JSON string is a valid YAML double-quoted scalar
	return []byte("---\nname: " + s.Name + "\ndescription: " + string(desc) + "\n---\n" + s.Body)
}

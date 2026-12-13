package engine

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What goes to the model provider never names the folders of this machine: the data directory of the
// installation (Engine.Root) and the home directory of the user of the process hold, as a rule, the
// name of a person (an error of git clone quotes the whole path). Every text sent to the provider
// passes through pathScrubber, after the mask of the secrets.

// Markers that take the place of the folders.
const (
	dataMarker = "<dados>"
	homeMarker = "<pasta-pessoal>"
)

// pathScrubber replaces, in a text for the model provider, the data directory of the installation and
// the home directory of the user of the process, when it can be read, by neutral markers.
func (e *Engine) pathScrubber() func(string) string {
	marks := map[string]string{}
	if root, err := filepath.Abs(e.Root); err == nil && e.Root != "" {
		marks[root] = dataMarker
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if _, taken := marks[home]; !taken {
			marks[home] = homeMarker
		}
	}
	return scrubPaths(marks)
}

// scrubPaths is the replacement of each folder of marks (path → marker) in a text: in both forms of
// separator, in the form JSON writes a backslash (doubled), and with the drive letter in either case,
// only where the match is the whole folder (not part of a longer name).
func scrubPaths(marks map[string]string) func(string) string {
	type form struct{ text, marker string }
	forms := []form{}
	seen := map[string]bool{}
	add := func(text, marker string) {
		if !seen[text] {
			seen[text] = true
			forms = append(forms, form{text, marker})
		}
	}
	for p, marker := range marks {
		p = strings.TrimRight(p, `/\`)
		// A root of a disk or a folder of one letter would replace far too much.
		if len(strings.Trim(p, `/\:`)) < 2 {
			continue
		}
		bases := []string{p, strings.ReplaceAll(p, `\`, "/"), strings.ReplaceAll(p, "/", `\`)}
		for _, b := range bases {
			variants := []string{b}
			if len(b) >= 2 && b[1] == ':' && b[0] < utf8.RuneSelf && unicode.IsLetter(rune(b[0])) {
				variants = []string{strings.ToUpper(b[:1]) + b[1:], strings.ToLower(b[:1]) + b[1:]}
			}
			for _, v := range variants {
				add(v, marker)
				if strings.Contains(v, `\`) {
					add(strings.ReplaceAll(v, `\`, `\\`), marker)
				}
			}
		}
	}
	// The longest first: a folder inside another (the data inside the home) keeps its own marker.
	sort.SliceStable(forms, func(i, j int) bool { return len(forms[i].text) > len(forms[j].text) })
	return func(s string) string {
		for _, f := range forms {
			s = replaceWhole(s, f.text, f.marker)
		}
		return s
	}
}

// replaceWhole replaces old by marker in s where old is not part of a longer name: the character
// before it and the one after it are not letters, digits, "-" or "_".
func replaceWhole(s, old, marker string) string {
	if old == "" || !strings.Contains(s, old) {
		return s
	}
	var b strings.Builder
	for {
		i := strings.Index(s, old)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		before, _ := utf8.DecodeLastRuneInString(s[:i])
		after, _ := utf8.DecodeRuneInString(s[i+len(old):])
		if (i == 0 || !nameRune(before)) && (i+len(old) == len(s) || !nameRune(after)) {
			b.WriteString(s[:i])
			b.WriteString(marker)
		} else {
			b.WriteString(s[:i+len(old)])
		}
		s = s[i+len(old):]
	}
}

func nameRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_'
}

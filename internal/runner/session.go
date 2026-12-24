package runner

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/security"
)

// The session of a role (decision 89): one conversation of the harness per role of a demand, kept
// in a folder of the controller that outlives the runs, resumed by each stage of the role.

// sessionInfoFile is what the adapter says of the session of a run, in the output folder. It is
// read and removed before the output is collected: it is not an artifact of the stage.
const sessionInfoFile = "praxis-session.json"

// ReturnPatchFile is the diff since the commit the role saw last, in the input of a stage.
const ReturnPatchFile = "volta.patch"

// SessionInfo is what the adapter said of the session of a run: the mode it ended in (resumed or
// new), whether a resumption fell back to a new conversation ("lost"), the short id of the
// conversation in the harness, the context of its first call (Claude Code), the compactions seen and
// whether the agent worked.
type SessionInfo struct {
	Mode          string `json:"mode"`
	Fallback      string `json:"fallback,omitempty"`
	HarnessID     string `json:"harness_id,omitempty"`
	ContextTokens int64  `json:"context_tokens,omitempty"`
	Compactions   int    `json:"compactions,omitempty"`
	// Worked: the agent did some work in the conversation (a resumption that failed before any is
	// not an entry of it).
	Worked bool `json:"worked"`
	// Turns and CostUSD are what the harness informed at the end (Claude Code); zero and nil: nothing.
	Turns   int      `json:"turns,omitempty"`
	CostUSD *float64 `json:"cost_usd,omitempty"`
	// WebEnv are the names of the variables of the test environment whose value the agent put in a
	// search or in an address (Request.watched); never the values.
	WebEnv []string `json:"web_env,omitempty"`
}

// readSessionInfo reads and removes the file of the adapter; nil when there is none or it is not
// valid. A file the agent wrote with that name is removed all the same.
func readSessionInfo(out string) *SessionInfo {
	b, err := gitops.ReadCheckpointFile(out, sessionInfoFile, 64<<10)
	os.Remove(filepath.Join(out, sessionInfoFile))
	if err != nil {
		return nil
	}
	var info SessionInfo
	if json.Unmarshal(b, &info) != nil || (info.Mode != "resumed" && info.Mode != "new") {
		return nil
	}
	if len(info.HarnessID) > 8 {
		info.HarnessID = info.HarnessID[:8]
	}
	return &info
}

// sessionCredentials are the files of the harnesses that may hold a credential in a session folder:
// the Codex credential only visits it (the adapter takes it back), and a credential of Claude Code
// never belongs there. A run that ended abruptly may leave one behind.
var sessionCredentials = []string{filepath.Join("codex", "auth.json"), filepath.Join(".anterior", "codex", "auth.json"), filepath.Join("claude", ".credentials.json"), filepath.Join(".anterior", "claude", ".credentials.json")}

// CleanSession removes the credentials a session folder may hold.
func CleanSession(dir string) error {
	for _, name := range sessionCredentials {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// sessionFileLimit bounds a file of a conversation the mask reads whole.
const sessionFileLimit = 256 << 20

// MaskSession masks, in the text files of a session folder out of the caches of the harnesses
// (sessionCaches), the exact values of the secrets of the run (security.RedactValues, with the
// floor of the log), so a value of the run does not stay at rest in the conversation. Not the
// generic patterns of keys of the log: a conversation holds content the provider verifies (the
// reasoning of Codex in encrypted_content, base64 with - and _, where "sk-" and 16 characters
// appear by chance), and a block changed by one character makes the provider refuse the whole
// conversation (seen in production). For the same reason the blocks the provider verifies are
// never changed, even when a secret is in them (protectedBlock). A file of JSON lines (the
// conversations of both harnesses) is masked value by value, with every byte outside the masked
// strings kept, so every line stays valid JSON and a line without a secret is kept byte for byte.
// The files are rewritten in place, keeping owner and mode. Links are not followed.
func MaskSession(dir string, secrets []string) error {
	var values []string
	for _, s := range secrets {
		if len(s) > 4 {
			values = append(values, s)
			// As it is written inside a string of JSON, when that differs: as Go writes it (<, > and &
			// escaped) and as the harnesses write it (JSON.stringify escapes only quotes, backslashes
			// and control characters).
			for _, html := range []bool{true, false} {
				var b bytes.Buffer
				enc := json.NewEncoder(&b)
				enc.SetEscapeHTML(html)
				if enc.Encode(s) != nil {
					continue
				}
				form := strings.TrimSuffix(b.String(), "\n")
				form = form[1 : len(form)-1]
				if form != s && !slices.Contains(values, form) {
					values = append(values, form)
				}
			}
		}
	}
	if len(values) == 0 {
		return nil
	}
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		// The caches the harness fills by itself hold nothing of the run: reading them at every
		// entry would only cost time (tens of megabytes of Codex plugins).
		if d.IsDir() && sessionCache(dir, p) {
			return filepath.SkipDir
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() == 0 || info.Size() > sessionFileLimit {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil || !utf8.Valid(b) {
			return nil
		}
		clean := maskText(b, values)
		if bytes.Equal(clean, b) {
			return nil
		}
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_TRUNC, 0)
		if err != nil {
			return err
		}
		_, err = f.Write(clean)
		if e := f.Close(); err == nil {
			err = e
		}
		return err
	})
}

// maskText masks a text line by line: a line of JSON inside its strings (maskJSON), any other line
// as text. A line that holds no value is not touched.
func maskText(b []byte, secrets []string) []byte {
	lines := bytes.SplitAfter(b, []byte("\n"))
	changed := false
	for i, line := range lines {
		text := string(line)
		if security.RedactValues(text, secrets...) == text {
			continue
		}
		body := bytes.TrimRight(line, "\r\n")
		end := line[len(body):]
		if json.Valid(body) {
			if out, ok := maskJSON(body, secrets); ok {
				lines[i] = append(out, end...)
				changed = true
			}
			continue
		}
		lines[i] = []byte(security.RedactValues(text, secrets...))
		changed = true
	}
	if !changed {
		return b
	}
	return bytes.Join(lines, nil)
}

// protectedKeys are fields whose value the provider verifies: the reasoning Codex keeps encrypted
// (encrypted_content) and the signature of a thinking block of Claude Code.
var protectedKeys = map[string]bool{"encrypted_content": true, "signature": true}

// protectedTypes are blocks the provider verifies as a whole: the reasoning of Codex (its summary
// goes back with the encrypted content), and the thinking blocks of Claude Code (the text is
// signed; the redacted one is encrypted).
var protectedTypes = map[string]bool{"reasoning": true, "thinking": true, "redacted_thinking": true}

// maskJSON masks the secrets in the strings of a JSON value, keeping every other byte of raw as it
// is, and the blocks the provider verifies whole. ok is false when raw is not what it seemed.
func maskJSON(raw []byte, secrets []string) ([]byte, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return raw, true
	}
	switch trimmed[0] {
	case '"':
		var s string
		if json.Unmarshal(trimmed, &s) != nil {
			return raw, false
		}
		masked := security.RedactValues(s, secrets...)
		if masked == s {
			return raw, true
		}
		var out bytes.Buffer
		enc := json.NewEncoder(&out)
		enc.SetEscapeHTML(false)
		if enc.Encode(masked) != nil {
			return raw, false
		}
		start := bytes.Index(raw, trimmed)
		return append(append(append([]byte{}, raw[:start]...), bytes.TrimRight(out.Bytes(), "\n")...), raw[start+len(trimmed):]...), true
	case '{', '[':
	default:
		return raw, true
	}
	// The members of the object or the elements of the array, with where each value is in raw.
	type member struct {
		key        string
		start, end int
	}
	var members []member
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if _, err := dec.Token(); err != nil {
		return raw, false
	}
	object := trimmed[0] == '{'
	typ := ""
	for dec.More() {
		key := ""
		if object {
			t, err := dec.Token()
			k, isKey := t.(string)
			if err != nil || !isKey {
				return raw, false
			}
			key = k
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return raw, false
		}
		end := int(dec.InputOffset())
		members = append(members, member{key, end - len(value), end})
		if object && key == "type" {
			json.Unmarshal(value, &typ)
		}
	}
	if object && protectedTypes[typ] {
		return raw, true
	}
	var out []byte
	prev := 0
	for _, m := range members {
		value := raw[m.start:m.end]
		if object && protectedKeys[m.key] {
			continue
		}
		masked, ok := maskJSON(value, secrets)
		if !ok {
			return raw, false
		}
		if bytes.Equal(masked, value) {
			continue
		}
		out = append(append(out, raw[prev:m.start]...), masked...)
		prev = m.end
	}
	return append(out, raw[prev:]...), true
}

// conversationDirs are the folders where each harness keeps its conversations in a session folder:
// Claude Code in projects/ of CLAUDE_CONFIG_DIR (one JSON lines file per conversation and its
// subagents), Codex in sessions/ and archived_sessions/ of CODEX_HOME (the rollouts). The rest of
// the folder is configuration, state and cache of the harness.
var conversationDirs = []string{"claude/projects", "codex/sessions", "codex/archived_sessions"}

// sessionCaches are the folders of a session the harness fills by itself with what it downloads
// (Codex: the plugins and the lists of tools of its apps, tens of megabytes). They stay where they
// are, since the resumption may use them, but they are not the conversation: not counted, not masked.
var sessionCaches = []string{"codex/plugins", "codex/cache"}

// sessionRel is the slash path of p in the session folder dir, without the folder where the adapter
// keeps the conversation before while a run tries to resume it.
func sessionRel(dir, p string) string {
	rel, err := filepath.Rel(dir, p)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(filepath.ToSlash(rel), ".anterior/")
}

func under(rel string, folders []string) bool {
	for _, f := range folders {
		if rel == f || strings.HasPrefix(rel, f+"/") {
			return true
		}
	}
	return false
}

func sessionCache(dir, p string) bool { return under(sessionRel(dir, p), sessionCaches) }

// SessionBytes is the size of the conversation in a session folder: the files in the folders of
// conversations of the harnesses (conversationDirs), not the configuration nor the caches. The
// ceiling of size of the session and the panel use it.
func SessionBytes(dir string) int64 {
	var total int64
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && under(sessionRel(dir, p), conversationDirs) {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// SessionKept reports whether a session folder holds a conversation that can be resumed.
func SessionKept(dir string) bool {
	b, err := gitops.ReadCheckpointFile(dir, sessionMark, 4096)
	return err == nil && strings.TrimSpace(string(b)) != ""
}

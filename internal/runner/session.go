package runner

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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

// MaskSession applies to the text files of a session folder the mask the controller applies to the
// log and the artifacts of a run (security.Redact, with the same secrets and the same limits), so a
// value of the run does not stay at rest in the conversation. A file of JSON lines (the conversations
// of both harnesses) is masked value by value, so every line stays valid JSON: a line the mask does
// not change is kept byte for byte. The files are rewritten in place, keeping owner and mode. Links
// are not followed.
func MaskSession(dir string, secrets []string) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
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
		clean := maskText(b, secrets)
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

// maskText masks a text: line by line, and inside the values of a line of JSON.
func maskText(b []byte, secrets []string) []byte {
	lines := bytes.SplitAfter(b, []byte("\n"))
	changed := false
	for i, line := range lines {
		text := string(line)
		if security.Redact(text, secrets...) == text {
			continue
		}
		body := strings.TrimRight(text, "\r\n")
		end := text[len(body):]
		var v any
		dec := json.NewDecoder(strings.NewReader(body))
		dec.UseNumber()
		if dec.Decode(&v) == nil && !dec.More() {
			v = maskValue(v, secrets)
			if out, err := json.Marshal(v); err == nil {
				lines[i] = append(out, end...)
				changed = true
				continue
			}
		}
		lines[i] = []byte(security.Redact(text, secrets...))
		changed = true
	}
	if !changed {
		return b
	}
	return bytes.Join(lines, nil)
}

func maskValue(v any, secrets []string) any {
	switch x := v.(type) {
	case string:
		return security.Redact(x, secrets...)
	case map[string]any:
		for k, item := range x {
			x[k] = maskValue(item, secrets)
		}
	case []any:
		for i, item := range x {
			x[i] = maskValue(item, secrets)
		}
	}
	return v
}

// SessionBytes is the size of the conversation in a session folder: the files of the harness.
func SessionBytes(dir string) int64 {
	var total int64
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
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

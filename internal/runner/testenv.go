package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/marcos14/praxis/internal/security"
)

// TestEnv holds the test environment of a product (name -> secret value), registered on
// the platform. Stages and gates receive it as environment variables; it never goes into a
// command line, the prompt or a file that outlives the execution, and its values are
// masked like the run credential.
type TestEnv map[string]string

// Names returns the variable names in order.
func (e TestEnv) Names() []string {
	names := make([]string, 0, len(e))
	for k := range e {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// Values returns the values to mask.
func (e TestEnv) Values() []string {
	out := []string{}
	for _, name := range e.Names() {
		out = append(out, e[name])
	}
	return out
}

// guestFile is the test environment for the VM job: one NAME=value line each, read by the
// job script into its own environment (guestScript). The file lives only in the control
// directory of the execution, which is removed when it ends and on recovery.
func (e TestEnv) guestFile() []byte {
	var b strings.Builder
	for _, name := range e.Names() {
		b.WriteString(name + "=" + e[name] + "\r\n")
	}
	return []byte(b.String())
}

type testEnvKey struct{}

// WithTestEnv attaches the product's test environment to the context of a stage: Execute
// and Check of the executors read it from there, so the Executor contract stays the same.
func WithTestEnv(ctx context.Context, env TestEnv) context.Context {
	return context.WithValue(ctx, testEnvKey{}, env)
}

// TestEnvFrom returns the test environment attached by WithTestEnv, or nil.
func TestEnvFrom(ctx context.Context) TestEnv {
	env, _ := ctx.Value(testEnvKey{}).(TestEnv)
	return env
}

const maxRedactedFile = 32 << 20

// MaskCaseText masks the text of a case observation before identities and signatures are
// derived from it. Values of up to 4 characters are left alone, as in security.Redact and
// RedactFiles: a company code or a flag of the test environment is part of ordinary names
// and numbers ("1" is in MFA001.robot), and masking it refused every report of the product.
func MaskCaseText(text string, secrets []string) string {
	values := append([]string(nil), secrets...)
	sort.SliceStable(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	pairs := []string{}
	for _, value := range values {
		if len(value) > 4 {
			pairs = append(pairs, value, "[REDACTED]")
		}
	}
	if len(pairs) > 0 {
		text = strings.NewReplacer(pairs...).Replace(text)
	}
	return security.Redact(text)
}

// RedactFiles masks secrets inside the text files under root (rels relative to it; all
// files when rels is nil): evidence and artifacts may echo a value of the test environment.
// Binary files (with a NUL byte near the start) are left as they are.
func RedactFiles(root string, rels []string, secrets []string) error {
	values := []string{}
	for _, s := range secrets {
		if len(s) > 4 {
			values = append(values, s)
			encoded, _ := json.Marshal(s)
			if len(encoded) > 2 {
				values = append(values, string(encoded[1:len(encoded)-1]))
			}
		}
	}
	sort.SliceStable(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	redact := func(p string) error {
		info, err := os.Lstat(p)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxRedactedFile {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 {
			return nil
		}
		clean := b
		for _, v := range values {
			clean = bytes.ReplaceAll(clean, []byte(v), []byte("[REDACTED]"))
		}
		clean = []byte(security.Redact(string(clean)))
		if bytes.Equal(clean, b) {
			return nil
		}
		return os.WriteFile(p, clean, info.Mode().Perm()|0600)
	}
	if rels != nil {
		for _, rel := range rels {
			if err := redact(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
				return err
			}
		}
		return nil
	}
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		return redact(p)
	})
}

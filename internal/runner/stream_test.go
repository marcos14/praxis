package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	patternSecret = "sk-ant-oat01-SplitSecretValue0123456789"
	literalSecret = "eyJliteralRefreshToken0123456789abcdef" // no generic pattern matches it
)

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestStreamMasksSecretsSplitBetweenWrites(t *testing.T) {
	root := t.TempDir()
	s, err := newRunStream(root, []string{literalSecret})
	if err != nil {
		t.Fatal(err)
	}
	activity := ActivityPrefix + `{"ts":"2020-01-01T00:00:00Z","kind":"command","title":"curl -H 'x: ` + literalSecret + `'","detail":"token ` + patternSecret + `","state":"started","ref":"t1"}` + "\n"
	output := "first line\n" + "using " + literalSecret + " and " + patternSecret + "\n" + activity + "last line without newline " + literalSecret
	// One byte per write: every secret is split across writes. Stderr writes land
	// between them, as when stdout and stderr are copied concurrently.
	for i := 0; i < len(output); i++ {
		s.Write([]byte{output[i]})
		if i == 20 || i == len(output)/2 {
			s.Stderr().Write([]byte("warn " + literalSecret[:10]))
			s.Stderr().Write([]byte(literalSecret[10:] + " end\n"))
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	log := readFile(t, filepath.Join(root, "run.log"))
	events := readFile(t, filepath.Join(root, "activity.jsonl"))
	for name, text := range map[string]string{"run.log": log, "activity": events, "tail": s.Tail(10000)} {
		for _, secret := range []string{literalSecret, patternSecret, literalSecret[:20], patternSecret[:20]} {
			if strings.Contains(text, secret) {
				t.Fatalf("%s leaks %q:\n%s", name, secret, text)
			}
		}
	}
	for _, want := range []string{"first line\n", "using [REDACTED] and [REDACTED]\n", "warn [REDACTED] end\n", "last line without newline [REDACTED]\n"} {
		if !strings.Contains(log, want) {
			t.Fatalf("run.log missing %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, ActivityPrefix) {
		t.Fatal("activity line kept in run.log")
	}
	list, err := ReadActivity(filepath.Join(root, "activity.jsonl"), 0, 10)
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	a := list[0]
	if a.Seq != 1 || a.Kind != "command" || a.State != "started" || a.Ref != "t1" || a.Title != "curl -H 'x: [REDACTED]'" || a.Detail != "token [REDACTED]" || strings.HasPrefix(a.TS, "2020") {
		t.Fatalf("%+v", a)
	}
}

func TestStreamKeepsInvalidActivityAsOutputAndSanitizesFields(t *testing.T) {
	root := t.TempDir()
	s, _ := newRunStream(root, nil)
	long := strings.Repeat("é", 3000)
	fmt.Fprintf(s, "%s{not json\n", ActivityPrefix)
	fmt.Fprintf(s, "%s{\"kind\":\"shell\",\"title\":\"x\"}\n", ActivityPrefix)
	fmt.Fprintf(s, "%s{\"kind\":\"file\",\"title\":\"a\\n  b\",\"op\":\"chmod\",\"state\":\"weird\",\"detail\":%q}\r\n", ActivityPrefix, long)
	fmt.Fprintf(s, "%s{\"kind\":\"result\",\"title\":\"ok\",\"op\":\"passed\",\"exit\":0}\n", ActivityPrefix)
	s.Close()
	log := readFile(t, filepath.Join(root, "run.log"))
	if strings.Count(log, ActivityPrefix) != 2 {
		t.Fatalf("invalid activity lines must stay in run.log:\n%s", log)
	}
	list, _ := ReadActivity(filepath.Join(root, "activity.jsonl"), 0, 10)
	if len(list) != 2 {
		t.Fatal(list)
	}
	f := list[0]
	if f.Seq != 1 || f.Title != "a b" || f.Op != "" || f.State != "" || len(f.Detail) > detailLimit || !strings.HasSuffix(f.Detail, " …") {
		t.Fatalf("%+v", f)
	}
	if strings.ContainsRune(f.Detail, '\uFFFD') {
		t.Fatal("detail cut inside a character")
	}
	if r := list[1]; r.Seq != 2 || r.Op != "passed" || r.Exit == nil || *r.Exit != 0 {
		t.Fatalf("%+v", r)
	}
	// A second redaction pass must not change stored events.
	before := readFile(t, filepath.Join(root, "activity.jsonl"))
	if err := finalRedact(root, nil); err != nil || readFile(t, filepath.Join(root, "activity.jsonl")) != before {
		t.Fatal("final redaction is not idempotent", err)
	}
}

func TestStreamCutsLongLineWithoutLeakingSecretPrefix(t *testing.T) {
	root := t.TempDir()
	s, _ := newRunStream(root, []string{literalSecret})
	// The cut falls in the middle of the secret.
	line := strings.Repeat("a", maxLine-15) + literalSecret + strings.Repeat("b", 5000) + "\n"
	for i := 0; i < len(line); i += 4096 {
		s.Write([]byte(line[i:min(i+4096, len(line))]))
	}
	s.Write([]byte("next\n"))
	s.Close()
	log := readFile(t, filepath.Join(root, "run.log"))
	if strings.Contains(log, literalSecret[:8]) || strings.Contains(log, "bbbb") {
		t.Fatal("cut line leaks the beginning of a secret or keeps dropped bytes")
	}
	if !strings.Contains(log, "[linha truncada: ") || !strings.HasSuffix(log, "\nnext\n") || len(log) > maxLine+200 {
		t.Fatalf("unexpected cut: %d bytes, ends %q", len(log), log[len(log)-120:])
	}
}

func TestGateStreamForwardsRedactedLines(t *testing.T) {
	live := &Recent{}
	s := NewStream(nil, live)
	s.Write([]byte("step 1\nexport access_tok"))
	s.Write([]byte("en=abc123def\nstep "))
	for i := 0; i < 40; i++ {
		fmt.Fprintf(s, "%d\nstep ", i)
	}
	s.Write([]byte("done"))
	lines := live.Lines()
	if len(lines) != recentLines || lines[len(lines)-1] != "step 39" {
		t.Fatal(lines)
	}
	s.Close()
	lines = live.Lines()
	if lines[len(lines)-1] != "step done" {
		t.Fatal("last line without newline not delivered on close", lines)
	}
	if out := s.Tail(16000); strings.Contains(out, "abc123def") || !strings.Contains(out, "export [REDACTED]") || strings.Contains(out, ActivityPrefix) {
		t.Fatal(out)
	}
}

func TestActivityReadIncrementallyAndLast(t *testing.T) {
	root := t.TempDir()
	s, _ := newRunStream(root, nil)
	for i := 1; i <= 7; i++ {
		fmt.Fprintf(s, "%s{\"kind\":\"text\",\"title\":\"m%d\"}\n", ActivityPrefix, i)
	}
	s.Close()
	file := filepath.Join(root, "activity.jsonl")
	page, _ := ReadActivity(file, 0, 3)
	rest, _ := ReadActivity(file, page[len(page)-1].Seq, 100)
	if len(page) != 3 || len(rest) != 4 || rest[0].Title != "m4" || rest[3].Seq != 7 {
		t.Fatal(page, rest)
	}
	if last := LastActivity(file); last == nil || last.Title != "m7" {
		t.Fatal(last)
	}
	// A partially written last line is not returned yet.
	f, _ := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0600)
	f.WriteString(`{"seq":8,"kind":"te`)
	f.Close()
	if more, err := ReadActivity(file, 7, 10); err != nil || len(more) != 0 {
		t.Fatal(more, err)
	}
	if none, err := ReadActivity(filepath.Join(root, "missing.jsonl"), 0, 10); err != nil || len(none) != 0 {
		t.Fatal(none, err)
	}
}

func TestActivityLimitKeepsRunLogComplete(t *testing.T) {
	root := t.TempDir()
	s, _ := newRunStream(root, nil)
	for i := 0; i < maxEvents+10; i++ {
		fmt.Fprintf(s, "%s{\"kind\":\"text\",\"title\":\"m\"}\n", ActivityPrefix)
	}
	s.Close()
	list, _ := ReadActivity(filepath.Join(root, "activity.jsonl"), maxEvents-1, 100)
	if len(list) != 2 || list[1].Kind != "info" || list[1].Seq != maxEvents+1 {
		t.Fatal(list)
	}
}

func TestFinalRedactionMasksRefreshedCredential(t *testing.T) {
	root := t.TempDir()
	s, _ := newRunStream(root, []string{patternSecret})
	refreshed := "rt_refreshed_value_0123456789abcdef"
	fmt.Fprintf(s, "new session %s\n%s{\"kind\":\"text\",\"title\":\"saw %s\"}\n", refreshed, ActivityPrefix, refreshed)
	s.Close()
	if err := finalRedact(root, []string{patternSecret, refreshed}); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"run.log", "activity.jsonl"} {
		if text := readFile(t, filepath.Join(root, f)); strings.Contains(text, refreshed) || !strings.Contains(text, "[REDACTED]") {
			t.Fatalf("%s: %s", f, text)
		}
	}
}

package runner

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/junsoft/orquestrador-harness/internal/security"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// ActivityPrefix marks a normalized activity line in the adapter's stdout.
// deploy/adapter.mjs documents the event fields.
const ActivityPrefix = "@@orch-activity "

const (
	maxLine     = 1 << 20  // a longer line is cut; the rest of it is dropped
	maxLog      = 16 << 20 // run.log stops growing past this size
	maxEvents   = 5000     // activity events kept per run
	keepTail    = 64 << 10 // redacted output kept in memory for errors and gate results
	titleLimit  = 300
	detailLimit = 4000
)

// Activity is one normalized action of a harness, as stored in activity.jsonl.
// Seq is the line number in the file and the cursor of incremental reads.
type Activity struct {
	Seq    int    `json:"seq"`
	TS     string `json:"ts"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	State  string `json:"state,omitempty"`
	Op     string `json:"op,omitempty"`
	Name   string `json:"name,omitempty"`
	Exit   *int   `json:"exit,omitempty"`
	Ref    string `json:"ref,omitempty"`
	// Subagent is the ref of the delegation that started the subagent that did this action
	// (empty for the agent of the stage); SubagentTitle names it, usually by plan phase.
	// Subagents counts the subagents still running after this event.
	Subagent      string `json:"subagent,omitempty"`
	SubagentTitle string `json:"subagent_title,omitempty"`
	Subagents     int    `json:"subagents,omitempty"`
}

var (
	activityKinds  = map[string]bool{"text": true, "command": true, "file": true, "tool": true, "result": true, "error": true, "info": true}
	activityStates = map[string]bool{"started": true, "done": true, "failed": true}
	activityOps    = map[string]bool{"read": true, "edit": true, "create": true, "write": true, "delete": true, "passed": true, "changes_requested": true, "blocked": true}
)

// Stream receives raw process output and handles it in complete lines. Every line
// is redacted before it reaches a file, the memory tail or the live sink, so a
// secret split between two writes is still masked. Activity lines are validated
// and stored apart from the log.
type Stream struct {
	mu       sync.Mutex
	secrets  []string
	log      io.Writer // run.log; nil keeps output only in memory
	activity io.Writer // activity.jsonl; nil treats activity lines as output
	sink     io.Writer // receives each redacted output line as it arrives; may be nil
	closers  []io.Closer
	out, err lineBuffer
	logSize  int
	logFull  bool
	events   int
	tail     []byte
	failure  error
	closed   bool
}

// lineBuffer holds the incomplete last line of one output stream.
type lineBuffer struct {
	pending []byte
	cut     int // bytes dropped from the current line
}

// stderrWriter feeds the stream through its own line buffer: stdout and stderr are
// copied concurrently, so their partial lines must never be joined.
type stderrWriter struct{ s *Stream }

func (w stderrWriter) Write(p []byte) (int, error) { return w.s.feed(&w.s.err, p) }

// Stderr returns the writer for the process's standard error.
func (s *Stream) Stderr() io.Writer { return stderrWriter{s} }

// splitOutput returns where a process's stdout and stderr go: a Stream keeps
// them in separate line buffers; any other writer receives both.
func splitOutput(out io.Writer) (io.Writer, io.Writer) {
	if s, ok := out.(interface{ Stderr() io.Writer }); ok {
		return out, s.Stderr()
	}
	return out, out
}

// NewStream keeps redacted output in memory and forwards each line to sink.
func NewStream(secrets []string, sink io.Writer) *Stream {
	return &Stream{secrets: secrets, sink: sink}
}

// newRunStream writes run.log and activity.jsonl of a stage run as output arrives.
func newRunStream(root string, secrets []string) (*Stream, error) {
	log, err := os.OpenFile(filepath.Join(root, "run.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	activity, err := os.OpenFile(filepath.Join(root, "activity.jsonl"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		log.Close()
		return nil, err
	}
	return &Stream{secrets: secrets, log: log, activity: activity, closers: []io.Closer{log, activity}}, nil
}

// Write never fails, so the process is never cut off by a storage problem; Close reports it.
func (s *Stream) Write(p []byte) (int, error) { return s.feed(&s.out, p) }

func (s *Stream) feed(b *lineBuffer, p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(p)
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		chunk := p
		if i >= 0 {
			chunk = p[:i]
		}
		if b.cut > 0 {
			b.cut += len(chunk)
		} else {
			b.pending = append(b.pending, chunk...)
			if len(b.pending) > maxLine {
				b.cut = len(b.pending) - maxLine
				b.pending = b.pending[:maxLine]
			}
		}
		if i < 0 {
			break
		}
		s.line(b)
		p = p[i+1:]
	}
	return n, nil
}

// Close handles last lines without newline and closes the files.
func (s *Stream) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return s.failure
	}
	s.closed = true
	for _, b := range []*lineBuffer{&s.out, &s.err} {
		if len(b.pending) > 0 || b.cut > 0 {
			s.line(b)
		}
	}
	for _, c := range s.closers {
		if err := c.Close(); err != nil && s.failure == nil {
			s.failure = err
		}
	}
	return s.failure
}

// Tail returns up to the last n bytes of redacted output (activity lines excluded).
func (s *Stream) Tail(n int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return tail(string(s.tail), n)
}

func (s *Stream) line(b *lineBuffer) {
	text := string(b.pending)
	if b.cut > 0 {
		text = cutSafely(strings.ToValidUTF8(text, ""), s.secrets) + fmt.Sprintf(" … [linha truncada: %d bytes omitidos]", b.cut)
	}
	b.pending = b.pending[:0]
	b.cut = 0
	trimmed := strings.TrimSuffix(text, "\r")
	// Only the adapter's stdout carries activity.
	if b == &s.out && s.activity != nil && strings.HasPrefix(trimmed, ActivityPrefix) && s.event(trimmed[len(ActivityPrefix):]) {
		return
	}
	clean := security.Redact(text, s.secrets...) + "\n"
	s.tail = append(s.tail, clean...)
	if len(s.tail) > 2*keepTail {
		s.tail = append([]byte{}, s.tail[len(s.tail)-keepTail:]...)
	}
	if s.sink != nil {
		s.sink.Write([]byte(clean))
	}
	if s.log == nil || s.logFull {
		return
	}
	if s.logSize+len(clean) > maxLog {
		s.logFull = true
		clean = "[run.log interrompido: limite de 16 MiB atingido; a execução continuou]\n"
	}
	s.logSize += len(clean)
	s.write(s.log, clean)
}

// cutSafely drops the end of a cut line when it is the beginning of a known secret:
// the rest of that secret was dropped, so whole-value redaction could not match it.
// Pattern-based secrets (sk-…, access_token=…) still match their beginning.
func cutSafely(text string, secrets []string) string {
	for _, secret := range secrets {
		if len(secret) <= 4 {
			continue
		}
		for k := min(len(secret)-1, len(text)); k > 0; k-- {
			if strings.HasSuffix(text, secret[:k]) {
				text = text[:len(text)-k]
				break
			}
		}
	}
	return security.Redact(text, secrets...)
}

// event stores an activity line. It returns false for a line that is not a valid
// event, which is then kept as ordinary output.
func (s *Stream) event(raw string) bool {
	var a Activity
	if json.Unmarshal([]byte(raw), &a) != nil || !activityKinds[a.Kind] {
		return false
	}
	if s.events >= maxEvents {
		if s.events == maxEvents {
			s.events++
			s.store(Activity{Kind: "info", Title: fmt.Sprintf("Limite de %d eventos de atividade atingido; o restante fica apenas no run.log.", maxEvents)}, maxEvents+1)
		}
		return true
	}
	s.events++
	s.store(a, s.events)
	return true
}

func (s *Stream) store(a Activity, seq int) {
	a = sanitize(a, s.secrets)
	a.Seq = seq
	// The controller's clock: the guest clock of a VM may differ from the host.
	a.TS = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	b, _ := json.Marshal(a)
	s.write(s.activity, string(b)+"\n")
}

// sanitize redacts every text field after JSON decoding (escapes cannot hide a
// secret) and only then limits its size, so a cut never splits a secret.
func sanitize(a Activity, secrets []string) Activity {
	clean := func(v string, n int) string {
		v = security.Redact(v, secrets...)
		if len(v) > n {
			cut := n - len(" …") // the result fits in n bytes, so a second pass keeps it
			for cut > 0 && !utf8.RuneStart(v[cut]) {
				cut--
			}
			v = v[:cut] + " …"
		}
		return v
	}
	a.Title = clean(strings.Join(strings.Fields(a.Title), " "), titleLimit)
	a.Detail = clean(a.Detail, detailLimit)
	a.Name = clean(a.Name, 100)
	a.Ref = clean(a.Ref, 100)
	a.Subagent = clean(a.Subagent, 100)
	a.SubagentTitle = clean(strings.Join(strings.Fields(a.SubagentTitle), " "), 200)
	a.Subagents = min(max(a.Subagents, 0), 1000)
	if !activityStates[a.State] {
		a.State = ""
	}
	if !activityOps[a.Op] {
		a.Op = ""
	}
	return a
}

func (s *Stream) write(w io.Writer, text string) {
	if _, err := io.WriteString(w, text); err != nil && s.failure == nil {
		s.failure = err
	}
}

// finalRedact applies the complete secret list (including a credential the harness
// refreshed during the run) to the stored files, as the run.log was redacted before
// output streaming existed. Multi-line secrets are also matched here.
func finalRedact(root string, secrets []string) error {
	logFile := filepath.Join(root, "run.log")
	if b, err := os.ReadFile(logFile); err == nil {
		if clean := security.Redact(string(b), secrets...); clean != string(b) {
			if err = os.WriteFile(logFile, []byte(clean), 0600); err != nil {
				return err
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	activityFile := filepath.Join(root, "activity.jsonl")
	b, err := os.ReadFile(activityFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	var out strings.Builder
	changed := false
	for _, line := range strings.SplitAfter(string(b), "\n") {
		var a Activity
		if strings.TrimSpace(line) == "" || json.Unmarshal([]byte(line), &a) != nil {
			out.WriteString(line)
			continue
		}
		clean := sanitize(a, secrets)
		if clean != a {
			changed = true
			c, _ := json.Marshal(clean)
			line = string(c) + "\n"
		}
		out.WriteString(line)
	}
	if !changed {
		return nil
	}
	return os.WriteFile(activityFile, []byte(out.String()), 0600)
}

// ActivityPath is the activity file of a run inside the data directory.
func ActivityPath(dataRoot, runID string) string {
	return filepath.Join(dataRoot, "runs", runID, "activity.jsonl")
}

// ReadActivity returns up to limit events with seq greater than after.
// A run without an activity file (older runs) has no events.
func ReadActivity(file string, after, limit int) ([]Activity, error) {
	out := []Activity{}
	f, err := os.Open(file)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	for n := 1; scanner.Scan() && len(out) < limit; n++ {
		if n <= after {
			continue
		}
		var a Activity
		// The last line may still be in the middle of being written.
		if json.Unmarshal(scanner.Bytes(), &a) != nil {
			break
		}
		out = append(out, a)
	}
	return out, scanner.Err()
}

// LastActivity returns the most recent event of a run, or nil.
func LastActivity(file string) *Activity {
	f, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil
	}
	size := min(info.Size(), 64<<10)
	b := make([]byte, size)
	if _, err = f.ReadAt(b, info.Size()-size); err != nil && err != io.EOF {
		return nil
	}
	lines := strings.Split(string(b), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		var a Activity
		if json.Unmarshal([]byte(lines[i]), &a) == nil && a.Kind != "" {
			return &a
		}
	}
	return nil
}

// Recent keeps the last lines written to it, for the live view of a gate.
type Recent struct {
	mu      sync.Mutex
	lines   []string
	partial string
}

const recentLines, recentWidth = 30, 400

func (r *Recent) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	parts := strings.Split(r.partial+string(p), "\n")
	r.partial = parts[len(parts)-1]
	for _, line := range parts[:len(parts)-1] {
		line = strings.TrimRight(line, "\r")
		if len(line) > recentWidth {
			line = strings.ToValidUTF8(line[:recentWidth], "") + " …"
		}
		r.lines = append(r.lines, line)
	}
	if len(r.lines) > recentLines {
		r.lines = append([]string{}, r.lines[len(r.lines)-recentLines:]...)
	}
	if len(r.partial) > recentWidth {
		r.partial = r.partial[:recentWidth]
	}
	return len(p), nil
}

// Lines returns a copy of the kept lines.
func (r *Recent) Lines() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string{}, r.lines...)
}

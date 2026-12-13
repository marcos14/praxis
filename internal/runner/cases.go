package runner

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
)

const CaseManifest = "casos.json"
const CaseNormalized = "casos-normalizados.json"
const maxCaseManifest = 4 << 20

var caseToolVersion = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+){1,3}(?:(?:a|b|rc|dev)[0-9]+|-(?:alpha|beta|rc|next|dev)(?:[.-][0-9]+)*)?$`)

// GuestCaseReport is the shared wire format of the platform reporters. Even a
// platform reporter runs in an untrusted workspace: every field is validated.
type GuestCaseReport struct {
	Version       string      `json:"version"`
	Adapter       string      `json:"adapter"`
	ToolVersion   string      `json:"tool_version"`
	Configuration string      `json:"configuration"`
	Selection     []string    `json:"selection"`
	Complete      bool        `json:"complete"`
	Reason        string      `json:"reason"`
	Expected      int         `json:"expected"`
	Cases         []GuestCase `json:"cases"`
}

type GuestCase struct {
	File            string         `json:"file"`
	Suite           []string       `json:"suite"`
	Project         string         `json:"project"`
	Variant         string         `json:"variant"`
	Name            string         `json:"name"`
	SourceDigest    string         `json:"source_digest"`
	Status          string         `json:"status"`
	Reason          string         `json:"reason"`
	ExpectedFailure bool           `json:"expected_failure"`
	Attempts        []GuestAttempt `json:"attempts"`
	Evidence        []string       `json:"evidence"`
}

type GuestAttempt struct {
	Status           string   `json:"status"`
	Reason           string   `json:"reason"`
	FailureType      string   `json:"failure_type"`
	Message          string   `json:"message"`
	DurationMS       int64    `json:"duration_ms"`
	DurationComplete bool     `json:"duration_complete"`
	Evidence         []string `json:"evidence"`
}

func casePath(s string) bool {
	return len(s) > 0 && len(s) <= 1024 && utf8.ValidString(s) && !strings.ContainsAny(s, "\\:\x00\r\n") &&
		!strings.HasPrefix(s, "/") && path.Clean(s) == s && s != "." && s != ".." && !strings.HasPrefix(s, "../")
}

func caseText(s string, limit int) bool {
	return len(s) <= limit && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

func hexDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// Reject duplicate JSON keys too: encoding/json alone accepts the last value,
// which would allow contradictory statuses to look valid to different readers.
func uniqueJSON(d *json.Decoder, depth int) error {
	if depth > 64 {
		return errors.New("JSON profundo demais")
	}
	t, err := d.Token()
	if err != nil {
		return err
	}
	delim, ok := t.(json.Delim)
	if !ok {
		return nil
	}
	if delim == '{' {
		seen := map[string]bool{}
		for d.More() {
			key, e := d.Token()
			if e != nil {
				return e
			}
			s, ok := key.(string)
			canonical := s != ""
			for _, c := range s {
				if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
					canonical = false
				}
			}
			if !ok || !canonical || seen[s] {
				return errors.New("chave JSON repetida")
			}
			seen[s] = true
			if e = uniqueJSON(d, depth+1); e != nil {
				return e
			}
		}
	} else if delim == '[' {
		for d.More() {
			if err := uniqueJSON(d, depth+1); err != nil {
				return err
			}
		}
	} else {
		return errors.New("JSON inválido")
	}
	_, err = d.Token()
	return err
}

// NormalizeCases runs after evidence collection. It reads only safe files that
// were collected, masks fields before signatures, and writes the masked manifest
// back so authenticated downloads cannot disclose its original strings.
// Missing reports preserve legacy/generic gates and yield no fabricated cases.
func NormalizeCases(cr *core.CheckResult, product, output string, secrets []string, interrupted bool, sourceDigest func(string) string) error {
	result := &core.CaseResults{Version: core.CaseContract, State: "indeterminate", ReportState: "absent", Reason: "a ferramenta não entregou resultados por caso"}
	cr.CaseResults = result
	collected := cr.Artifacts[:0]
	for _, rel := range cr.Artifacts {
		if path.Base(rel) == CaseNormalized || path.Base(rel) == CaseManifest+".tmp" {
			if file, e := security.SafeFile(output, rel); e == nil {
				_ = os.Remove(file)
			}
			continue
		}
		collected = append(collected, rel)
	}
	cr.Artifacts = collected
	var manifests []string
	for _, f := range cr.Artifacts {
		if path.Base(f) == CaseManifest {
			manifests = append(manifests, f)
		}
	}
	if len(manifests) == 0 {
		return nil
	}
	removeInvalid := true
	defer func() {
		if removeInvalid {
			for _, rel := range manifests {
				if file, e := security.SafeFile(output, rel); e == nil {
					_ = os.Remove(file)
				}
			}
		}
	}()
	bad := func() error {
		cr.Passed = false
		cr.CaseResults = &core.CaseResults{Version: core.CaseContract, State: "indeterminate", ReportState: "invalid", Reason: "relatório por caso inválido ou evidência ausente"}
		return &InfrastructureError{Err: errors.New("relatório por caso inválido ou evidência ausente")}
	}
	// Multiple invocations need their own administered checks. Merging them would
	// silently alias test identities or lose selection and completion information.
	if len(manifests) != 1 {
		return bad()
	}
	manifest := manifests[0]
	if !casePath(manifest) {
		return bad()
	}
	file, err := security.SafeFile(output, manifest)
	if err != nil {
		return bad()
	}
	info, err := os.Stat(file)
	if err != nil || info.Size() > maxCaseManifest {
		return bad()
	}
	b, err := os.ReadFile(file)
	if err != nil || !utf8.Valid(b) {
		return bad()
	}
	// Mask before parsing as a second protection for malformed/unknown fields.
	// Preserve JSON escaping by decoding valid reports below; invalid files are
	// removed because a text substitution can miss escaped representations.
	u := json.NewDecoder(bytes.NewReader(b))
	if uniqueJSON(u, 0) != nil {
		return bad()
	}
	if _, err = u.Token(); err != io.EOF {
		return bad()
	}
	var raw GuestCaseReport
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&raw) != nil || raw.Version != core.CaseContract || (raw.Adapter != "playwright" && raw.Adapter != "robot") ||
		!(caseToolVersion.MatchString(raw.ToolVersion) || raw.ToolVersion == "" && !raw.Complete && raw.Expected == 0) || !caseText(raw.ToolVersion, 64) || !caseText(raw.Configuration, 64<<10) || raw.Configuration == "" ||
		!caseText(raw.Reason, 2000) || len(raw.Selection) > 200 || raw.Expected < 0 || raw.Expected > 10000 ||
		len(raw.Cases) > 10000 || raw.Expected != len(raw.Cases) {
		return bad()
	}
	mask := func(s string) string { return MaskCaseText(s, secrets) }
	if security.Redact(raw.ToolVersion, secrets...) != raw.ToolVersion {
		return bad()
	}
	identity := func(s string) bool { return caseText(s, 1024) && mask(s) == s && !strings.ContainsAny(s, "\r\n") }
	// These identifiers are controller-owned, and version numbers are protocol
	// metadata, not free test text. A short test flag must not corrupt them.
	if !caseText(product, 1024) || product == "" || !caseText(cr.Name, 1024) {
		return bad()
	}
	result.Adapter, result.ToolVersion = raw.Adapter, raw.ToolVersion
	result.State, result.ReportState, result.Reason, result.Comparable = "complete", "valid", "", true
	result.Evidence = []string{manifest}
	normalized := path.Join(path.Dir(manifest), CaseNormalized)
	result.Evidence = append(result.Evidence, normalized)
	// Configuration is JSON encoded inside the protocol. Decode values before
	// masking so escaped quotes/backslashes cannot hide a credential.
	var cfg any
	if json.Unmarshal([]byte(raw.Configuration), &cfg) != nil {
		return bad()
	}
	var maskConfig func(any) any
	maskConfig = func(v any) any {
		switch x := v.(type) {
		case string:
			if clean := mask(x); clean != x {
				result.Comparable = false
				return clean
			}
			return x
		case []any:
			for i := range x {
				x[i] = maskConfig(x[i])
			}
			return x
		case map[string]any:
			out := map[string]any{}
			for k, value := range x {
				key := mask(k)
				if key != k {
					result.Comparable = false
				}
				out[key] = maskConfig(value)
			}
			return out
		default:
			return v
		}
	}
	maskedConfig, _ := json.Marshal(maskConfig(cfg))
	raw.Configuration = string(maskedConfig)
	raw.Reason = mask(raw.Reason)
	for i, s := range raw.Selection {
		if !caseText(s, 2048) {
			return bad()
		}
		raw.Selection[i] = mask(s)
		if raw.Selection[i] != s {
			result.Comparable = false
		}
	}
	result.Selection = append([]string(nil), raw.Selection...)
	result.Configuration = core.CaseDigest([]any{raw.Configuration, raw.Selection, mask(cr.Command)})
	if mask(cr.Command) != cr.Command {
		result.Comparable = false
	}
	if !raw.Complete || interrupted || raw.Expected == 0 {
		result.State, result.Comparable, result.Reason = "incomplete", false, "a observação da suíte não terminou"
		if raw.Reason != "" {
			result.Reason = raw.Reason
		}
	}
	listed := map[string]bool{}
	for _, s := range cr.Artifacts {
		listed[s] = true
	}
	evidence := func(paths []string) ([]string, error) {
		if len(paths) > 50 {
			return nil, errors.New("limite")
		}
		var refs []string
		seen := map[string]bool{}
		for _, p := range paths {
			if !casePath(p) || !identity(p) || seen[p] {
				return nil, errors.New("caminho")
			}
			seen[p] = true
			rel := path.Join(path.Dir(manifest), p)
			if !listed[rel] {
				return nil, errors.New("não coletado")
			}
			if _, err := security.SafeFile(output, rel); err != nil {
				return nil, err
			}
			refs = append(refs, rel)
		}
		return refs, nil
	}
	seen := map[string]bool{}
	var inventory []string
	for i := range raw.Cases {
		c := &raw.Cases[i]
		if !casePath(c.File) || !identity(c.File) || c.Name == "" || !identity(c.Name) || !identity(c.Project) || !identity(c.Variant) || len(c.Suite) > 30 || !hexDigest(c.SourceDigest) || len(c.Attempts) > 100 || !caseText(c.Reason, 2000) {
			return bad()
		}
		if security.Redact(c.SourceDigest, secrets...) != c.SourceDigest {
			return bad()
		}
		for _, part := range c.Suite {
			if part == "" || !identity(part) {
				return bad()
			}
		}
		id := core.StableCaseID(product, cr.Name, raw.Adapter, c.File, c.Project, c.Suite, c.Name, c.Variant)
		if sourceDigest == nil {
			result.Comparable = false
		} else if digest := sourceDigest(c.File); digest == "" {
			result.Comparable = false
		} else if digest != c.SourceDigest {
			return bad()
		}
		if seen[id] {
			return bad()
		}
		seen[id] = true
		inventory = append(inventory, id+":"+c.SourceDigest)
		c.Reason = mask(c.Reason)
		n := core.CaseResult{CaseID: id, File: c.File, Suite: c.Suite, Project: c.Project, Variant: c.Variant, Name: c.Name, SourceDigest: c.SourceDigest, Status: c.Status, Reason: c.Reason, DurationComplete: true, ExpectedFailure: c.ExpectedFailure}
		if n.Evidence, err = evidence(c.Evidence); err != nil {
			return bad()
		}
		n.Evidence = append(n.Evidence, manifest)
		for j := range c.Attempts {
			a := &c.Attempts[j]
			if a.DurationMS < 0 || a.DurationMS > 7*24*60*60*1000 || !caseText(a.Message, 16000) || !caseText(a.Reason, 2000) {
				return bad()
			}
			if a.Status != "passed" && a.Status != "failed" && a.Status != "not_run" {
				return bad()
			}
			if a.Status == "failed" {
				if a.FailureType != "assertion" && a.FailureType != "test_error" && a.FailureType != "timeout" && a.FailureType != "infrastructure" {
					return bad()
				}
				if a.Message == "" {
					return bad()
				}
			} else if a.FailureType != "" {
				return bad()
			}
			old := a.Message
			a.Message, a.Reason = mask(a.Message), mask(a.Reason)
			if len(a.Message) > 16000 || len(a.Reason) > 2000 {
				return bad()
			}
			if old != a.Message {
				result.Comparable = false
			}
			attempt := core.CaseAttempt{Status: a.Status, Reason: a.Reason, FailureType: a.FailureType, Message: a.Message, DurationMS: a.DurationMS, DurationComplete: a.DurationComplete}
			if attempt.Evidence, err = evidence(a.Evidence); err != nil {
				return bad()
			}
			attempt.Evidence = append(attempt.Evidence, manifest)
			if a.Status == "failed" {
				attempt.Signature = core.CaseDigest([]string{core.CaseContract, a.FailureType, a.Message})
			}
			n.Attempts = append(n.Attempts, attempt)
			n.DurationMS += a.DurationMS
			n.DurationComplete = n.DurationComplete && a.DurationComplete
			if j < len(c.Attempts)-1 && a.Status == "failed" && c.Status == "passed" {
				n.Flaky = true
			}
		}
		if c.Status != "passed" && c.Status != "failed" && c.Status != "not_run" {
			return bad()
		}
		if len(n.Attempts) == 0 {
			if c.Status != "not_run" || c.ExpectedFailure {
				return bad()
			}
			n.DurationComplete = false
		} else {
			last := n.Attempts[len(n.Attempts)-1]
			if last.Status != c.Status {
				return bad()
			}
			n.FailureType, n.Signature, n.Message = last.FailureType, last.Signature, last.Message
			if c.ExpectedFailure && (c.Status != "failed" || last.FailureType != "assertion" && last.FailureType != "test_error") {
				return bad()
			}
		}
		if n.Flaky || n.ExpectedFailure || !n.DurationComplete {
			result.Comparable = false
		}
		if raw.Complete && c.Status == "not_run" && c.Reason != "skipped" {
			return bad()
		}
		if raw.Complete && len(n.Attempts) > 0 && !n.DurationComplete && c.Status != "not_run" && n.FailureType != "timeout" {
			return bad()
		}
		result.Cases = append(result.Cases, n)
		switch n.Status {
		case "passed":
			result.Counts.Passed++
		case "failed":
			result.Counts.Failed++
		case "not_run":
			result.Counts.NotRun++
		}
	}
	result.Total = len(result.Cases)
	executed := false
	for _, c := range result.Cases {
		executed = executed || c.Status != "not_run"
	}
	if !executed {
		result.State, result.Comparable, result.Reason = "incomplete", false, "nenhum caso foi executado"
	}
	sort.Strings(inventory)
	result.Inventory = core.CaseDigest(inventory)
	masked, err := json.Marshal(raw)
	if err != nil || len(masked) > maxCaseManifest || os.WriteFile(file, masked, 0600) != nil {
		return bad()
	}
	removeInvalid = false
	full, err := json.Marshal(result)
	if err != nil || os.WriteFile(filepath.Join(output, filepath.FromSlash(normalized)), full, 0600) != nil {
		return bad()
	}
	cr.Artifacts = append(cr.Artifacts, normalized)
	if result.State != "complete" {
		cr.Passed = false
		return &InfrastructureError{Err: fmt.Errorf("resultado por caso incompleto: %s", result.Reason)}
	}
	if len(result.FailedIDs()) > 0 {
		cr.Passed = false
		return errors.New("a verificação reprovou casos de teste")
	}
	return nil
}

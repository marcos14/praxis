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

// What the call log of a failure says that follows the timing of the run, not the failure:
// repeatCount, how many times the tool repeated a step while it waited, at the start of a line
// ("19 × locator resolved to ..."); resolvedElement, the picture of the element a locator found at
// that moment, whose attributes show what the page had loaded by then.
var (
	repeatCount     = regexp.MustCompile(`(?m)^([ \t]*)[0-9]+ × `)
	resolvedElement = regexp.MustCompile(`(?m)^([ \t]*(?:N × |- )?locator resolved to )<.*$`)
)

// signatureText is the message of a failure as its signature reads it: without what changes from one
// run to another of the same failure (decision 107). The message itself is kept whole. Before it the
// same failure had one signature when the tool had repeated a step 18 times and another when 19, or
// when the page had loaded a little more, and the comparison with the base took it for a new failure
// by chance. The step the tool waited on, what it expected and what it received stay in the signature.
func signatureText(message string) string {
	return resolvedElement.ReplaceAllString(repeatCount.ReplaceAllString(message, "${1}N × "), "${1}<...>")
}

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

// CaseReportError says which rule of the contract refused the report by case of a tool. The
// command of the product ran to the end: the controller is the one that did not accept what
// the tool wrote, which is neither a functional defect nor an unavailable environment.
type CaseReportError struct{ Rule string }

func (e *CaseReportError) Error() string { return "relatório por caso recusado: " + e.Rule }

// identityRule says why a text cannot identify a case (file, suite, project, name, variant,
// evidence path), or "" when it can. An identity that the mask would rewrite is refused
// instead of masked: two cases could end with the same identity.
func identityRule(s string, mask func(string) string) string {
	switch {
	case !caseText(s, 1024) || strings.ContainsAny(s, "\r\n"):
		return "está fora do formato aceito (mais de 1.024 bytes, quebra de linha ou texto inválido)"
	case mask(s) != s:
		return "contém um valor que a plataforma mascara (credencial ou valor do ambiente de teste com mais de 4 caracteres)"
	}
	return ""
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
	// The rule is a phrase of the controller and, at most, the position of a case: text of
	// the report never goes into it, because it may carry a value of the test environment.
	bad := func(rule string) error {
		refused := &CaseReportError{Rule: rule}
		cr.Passed = false
		cr.CaseResults = &core.CaseResults{Version: core.CaseContract, State: "indeterminate", ReportState: "invalid", Reason: refused.Error()}
		return &InfrastructureError{Err: refused}
	}
	// Multiple invocations need their own administered checks. Merging them would
	// silently alias test identities or lose selection and completion information.
	if len(manifests) != 1 {
		return bad(fmt.Sprintf("a verificação entregou %d relatórios por caso; o contrato aceita um por verificação", len(manifests)))
	}
	manifest := manifests[0]
	if !casePath(manifest) {
		return bad("o caminho do relatório está fora do formato aceito")
	}
	file, err := security.SafeFile(output, manifest)
	if err != nil {
		return bad("o relatório não é um arquivo comum dentro das evidências coletadas")
	}
	info, err := os.Stat(file)
	if err != nil {
		return bad("o relatório coletado não pôde ser lido")
	}
	if info.Size() > maxCaseManifest {
		return bad("o relatório passa do tamanho máximo")
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return bad("o relatório coletado não pôde ser lido")
	}
	if !utf8.Valid(b) {
		return bad("o relatório não é texto UTF-8 válido")
	}
	// Mask before parsing as a second protection for malformed/unknown fields.
	// Preserve JSON escaping by decoding valid reports below; invalid files are
	// removed because a text substitution can miss escaped representations.
	u := json.NewDecoder(bytes.NewReader(b))
	if uniqueJSON(u, 0) != nil {
		return bad("o relatório não é JSON válido, repete uma chave ou tem chave fora do formato")
	}
	if _, err = u.Token(); err != io.EOF {
		return bad("o relatório tem conteúdo depois do JSON")
	}
	var raw GuestCaseReport
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	switch {
	case d.Decode(&raw) != nil:
		return bad("o relatório tem campo desconhecido ou de tipo errado")
	case raw.Version != core.CaseContract:
		return bad("a versão do contrato não é " + core.CaseContract)
	case raw.Adapter != "playwright" && raw.Adapter != "robot":
		return bad("o adaptador não é playwright nem robot")
	case !(caseToolVersion.MatchString(raw.ToolVersion) || raw.ToolVersion == "" && !raw.Complete && raw.Expected == 0) || !caseText(raw.ToolVersion, 64):
		return bad("a versão da ferramenta está fora do formato aceito")
	case !caseText(raw.Configuration, 64<<10) || raw.Configuration == "":
		return bad("a configuração da execução está vazia ou fora do formato aceito")
	case !caseText(raw.Reason, 2000):
		return bad("o motivo do relatório está fora do formato aceito")
	case len(raw.Selection) > 200:
		return bad("a seleção tem mais de 200 itens")
	case raw.Expected < 0 || raw.Expected > 10000 || len(raw.Cases) > 10000:
		return bad("o número de casos passa do limite")
	case raw.Expected != len(raw.Cases):
		return bad(fmt.Sprintf("o relatório anuncia %d casos e traz %d", raw.Expected, len(raw.Cases)))
	}
	mask := func(s string) string { return MaskCaseText(s, secrets) }
	if security.Redact(raw.ToolVersion, secrets...) != raw.ToolVersion {
		return bad("a versão da ferramenta contém um valor que a plataforma mascara")
	}
	// These identifiers are controller-owned, and version numbers are protocol
	// metadata, not free test text. A short test flag must not corrupt them.
	if !caseText(product, 1024) || product == "" || !caseText(cr.Name, 1024) {
		return bad("o produto ou o nome da verificação está fora do formato aceito")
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
		return bad("a configuração da execução não é JSON válido")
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
			return bad(fmt.Sprintf("o item %d da seleção está fora do formato aceito", i+1))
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
			return nil, errors.New("cita mais de 50 evidências")
		}
		var refs []string
		seen := map[string]bool{}
		for _, p := range paths {
			if !casePath(p) {
				return nil, errors.New("cita uma evidência com caminho fora do formato aceito")
			}
			if rule := identityRule(p, mask); rule != "" {
				return nil, errors.New("cita uma evidência cujo caminho " + rule)
			}
			if seen[p] {
				return nil, errors.New("cita a mesma evidência duas vezes")
			}
			seen[p] = true
			rel := path.Join(path.Dir(manifest), p)
			if !listed[rel] {
				return nil, errors.New("cita uma evidência que não foi coletada")
			}
			if _, err := security.SafeFile(output, rel); err != nil {
				return nil, errors.New("cita uma evidência que não é um arquivo comum dentro das evidências coletadas")
			}
			refs = append(refs, rel)
		}
		return refs, nil
	}
	seen := map[string]bool{}
	var inventory []string
	for i := range raw.Cases {
		c := &raw.Cases[i]
		// The position is of the report as the tool wrote it, starting at 1.
		refuse := func(rule string) error { return bad(fmt.Sprintf("caso %d: %s", i+1, rule)) }
		if !casePath(c.File) {
			return refuse("o arquivo do caso tem caminho fora do formato aceito")
		}
		for _, field := range []struct{ name, value string }{{"o arquivo", c.File}, {"o nome", c.Name}, {"o projeto", c.Project}, {"a variante", c.Variant}} {
			if rule := identityRule(field.value, mask); rule != "" {
				return refuse(field.name + " do caso " + rule)
			}
		}
		switch {
		case c.Name == "":
			return refuse("o caso não tem nome")
		case len(c.Suite) > 30:
			return refuse("a suíte tem mais de 30 níveis")
		case !hexDigest(c.SourceDigest):
			return refuse("a impressão do arquivo do caso não é um SHA-256 em hexadecimal")
		case len(c.Attempts) > 100:
			return refuse("o caso tem mais de 100 tentativas")
		case !caseText(c.Reason, 2000):
			return refuse("o motivo do caso está fora do formato aceito")
		case security.Redact(c.SourceDigest, secrets...) != c.SourceDigest:
			return refuse("a impressão do arquivo do caso contém um valor que a plataforma mascara")
		}
		for _, part := range c.Suite {
			if part == "" {
				return refuse("a suíte tem um nível sem nome")
			}
			if rule := identityRule(part, mask); rule != "" {
				return refuse("o nome da suíte " + rule)
			}
		}
		id := core.StableCaseID(product, cr.Name, raw.Adapter, c.File, c.Project, c.Suite, c.Name, c.Variant)
		if sourceDigest == nil {
			result.Comparable = false
		} else if digest := sourceDigest(c.File); digest == "" {
			result.Comparable = false
		} else if digest != c.SourceDigest {
			return refuse("o arquivo do caso na máquina da verificação não é o do commit verificado (impressão diferente)")
		}
		if seen[id] {
			return refuse("repete a identidade de um caso anterior (mesmo arquivo, suíte, projeto, nome e variante)")
		}
		seen[id] = true
		inventory = append(inventory, id+":"+c.SourceDigest)
		c.Reason = mask(c.Reason)
		n := core.CaseResult{CaseID: id, File: c.File, Suite: c.Suite, Project: c.Project, Variant: c.Variant, Name: c.Name, SourceDigest: c.SourceDigest, Status: c.Status, Reason: c.Reason, DurationComplete: true, ExpectedFailure: c.ExpectedFailure}
		if n.Evidence, err = evidence(c.Evidence); err != nil {
			return refuse(err.Error())
		}
		n.Evidence = append(n.Evidence, manifest)
		for j := range c.Attempts {
			a := &c.Attempts[j]
			try := func(rule string) error { return refuse(fmt.Sprintf("tentativa %d: %s", j+1, rule)) }
			if a.DurationMS < 0 || a.DurationMS > 7*24*60*60*1000 {
				return try("duração negativa ou acima de 7 dias")
			}
			if !caseText(a.Message, 16000) || !caseText(a.Reason, 2000) {
				return try("mensagem ou motivo fora do formato aceito")
			}
			if a.Status != "passed" && a.Status != "failed" && a.Status != "not_run" {
				return try("situação desconhecida")
			}
			if a.Status == "failed" {
				if a.FailureType != "assertion" && a.FailureType != "test_error" && a.FailureType != "timeout" && a.FailureType != "infrastructure" {
					return try("falha com tipo desconhecido")
				}
				if a.Message == "" {
					return try("falha sem mensagem")
				}
			} else if a.FailureType != "" {
				return try("tipo de falha numa tentativa que não falhou")
			}
			old := a.Message
			a.Message, a.Reason = mask(a.Message), mask(a.Reason)
			if len(a.Message) > 16000 || len(a.Reason) > 2000 {
				return try("mensagem ou motivo acima do limite depois de mascarados")
			}
			if old != a.Message {
				result.Comparable = false
			}
			attempt := core.CaseAttempt{Status: a.Status, Reason: a.Reason, FailureType: a.FailureType, Message: a.Message, DurationMS: a.DurationMS, DurationComplete: a.DurationComplete}
			if attempt.Evidence, err = evidence(a.Evidence); err != nil {
				return try(err.Error())
			}
			attempt.Evidence = append(attempt.Evidence, manifest)
			if a.Status == "failed" {
				attempt.Signature = core.CaseDigest([]string{core.CaseContract, a.FailureType, signatureText(a.Message)})
			}
			n.Attempts = append(n.Attempts, attempt)
			n.DurationMS += a.DurationMS
			n.DurationComplete = n.DurationComplete && a.DurationComplete
			if j < len(c.Attempts)-1 && a.Status == "failed" && c.Status == "passed" {
				n.Flaky = true
			}
		}
		if c.Status != "passed" && c.Status != "failed" && c.Status != "not_run" {
			return refuse("situação desconhecida")
		}
		if len(n.Attempts) == 0 {
			if c.Status != "not_run" || c.ExpectedFailure {
				return refuse("caso executado ou de falha esperada sem nenhuma tentativa")
			}
			n.DurationComplete = false
		} else {
			last := n.Attempts[len(n.Attempts)-1]
			if last.Status != c.Status {
				return refuse("a situação do caso não é a da última tentativa")
			}
			n.FailureType, n.Signature, n.Message = last.FailureType, last.Signature, last.Message
			if c.ExpectedFailure && (c.Status != "failed" || last.FailureType != "assertion" && last.FailureType != "test_error") {
				return refuse("falha esperada que não terminou em falha do próprio teste")
			}
		}
		if n.Flaky || n.ExpectedFailure || !n.DurationComplete {
			result.Comparable = false
		}
		if raw.Complete && c.Status == "not_run" && c.Reason != "skipped" {
			return refuse("relatório completo com caso não executado que não foi pulado")
		}
		if raw.Complete && len(n.Attempts) > 0 && !n.DurationComplete && c.Status != "not_run" && n.FailureType != "timeout" {
			return refuse("relatório completo com duração interrompida fora de um limite de tempo")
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
		return bad("o relatório mascarado não pôde ser gravado ou passa do tamanho máximo")
	}
	removeInvalid = false
	full, err := json.Marshal(result)
	if err != nil || os.WriteFile(filepath.Join(output, filepath.FromSlash(normalized)), full, 0600) != nil {
		return bad("o resultado normalizado não pôde ser gravado")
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

package core

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"sort"
	"strings"
)

// Fingerprint of the cause of a stop (docs/COORDENADOR-ATIVO.md 3.3). The situation of a stop says
// what kind of stop it is; the print says which cause: the situation, the stage the stop came from
// and what failed, normalized so that the same cause gives the same print on any commit and in any
// cycle of a demand, and another failing check or another stage gives another print. It is computed
// here, by code, never by a model. The text an agent wrote (the summary of a delivery it could not
// prove, the findings of the last review after the cycle limit, the problems it declared) changes
// every time and never enters it: only what the controller writes does, with numbers, ids, hashes,
// dates, durations, URLs, paths and quoted texts taken out.
//
// PrintStop is pure: the stop of now (engine/attempts.go), the rebuild of the stops of a demand from
// its events and a replay over exported events call it with the same plain values.

// StopFacts are what the print of a stop is computed from. Kind and Message are the ones of the stop
// event (StopKinds); Stage is the stage the stop came from (the stage that ran before it; empty when
// unknown). The other fields are optional structured details, preferred over the text when given.
type StopFacts struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
	Stage   Stage  `json:"stage,omitempty"`
	// Failed are the checks that failed in the run that stopped (not waived, not skipped); TimedOut,
	// the ones of them that ended by their own time limit (CheckResult.HitLimit).
	Failed   []string `json:"failed,omitempty"`
	TimedOut []string `json:"timed_out,omitempty"`
	// Preexisting are the checks the undecided preexisting problems of the stop make fail (decision
	// 35). Without them they are read from the message, which the controller writes from that list.
	Preexisting []string `json:"preexisting,omitempty"`
	// Needs are what the undecided criteria of a stop for unverifiable criteria need (unverifiable.go).
	// Without them they are read from the message, outside its quotes.
	Needs []string `json:"needs,omitempty"`
}

// StopPrint is the fingerprint of the cause of a stop: Hash identifies it (16 hex digits of the
// SHA-256 of Key), Key is the normalized cause it is the hash of (for diagnostics), Text says it in
// a few words for a person.
type StopPrint struct {
	Hash      string    `json:"hash"`
	Key       string    `json:"key"`
	Situation Situation `json:"situation"`
	Stage     Stage     `json:"stage,omitempty"`
	Text      string    `json:"text"`
}

// StopSituation is the situation of a stop from its event alone (Classify on what the event says).
func StopSituation(kind, message string) Situation {
	switch kind {
	case "cycle_limit", "impasse":
		return SitCycleLimit
	case "error":
		return Classify(Demand{Status: "failed"}, message, nil)
	}
	return Classify(Demand{Status: kind}, message, nil)
}

// PrintStop is the fingerprint of the stop f.
func PrintStop(f StopFacts) StopPrint {
	sit := StopSituation(f.Kind, f.Message)
	cause, text := stopCause(sit, f)
	key := string(sit) + "|" + string(f.Stage) + "|" + cause
	sum := sha256.Sum256([]byte(key))
	if name := StageNames[f.Stage]; name != "" {
		text += " (" + name + ")"
	}
	return StopPrint{Hash: hex.EncodeToString(sum[:8]), Key: key, Situation: sit, Stage: f.Stage, Text: text}
}

// stopCause is what failed in a stop of situation sit: the normalized cause that enters the key and
// the words of the screen.
func stopCause(sit Situation, f StopFacts) (string, string) {
	lower := strings.ToLower(f.Message)
	failed, timed := checkNames(f.Failed), checkNames(f.TimedOut)
	switch sit {
	case SitPrerequisites:
		return "pré-requisitos", SituationNames[sit]
	case SitStageTimeout:
		return "limite da etapa", "Tempo da etapa esgotado"
	case SitCheckTimeout:
		names := timed
		if len(names) == 0 {
			names = failed
		}
		if len(names) == 0 {
			return "limite da verificação", "Tempo de uma verificação esgotado"
		}
		return "limite da verificação:" + keyOf(names), "Tempo esgotado em " + listOf(names)
	case SitNotProven:
		return "entrega não comprovada", "Entrega não comprovada"
	case SitReportRejected:
		rule := reportRule(f.Message)
		return "parecer:" + rule, "Parecer recusado: " + rule
	case SitTargetConflict:
		return "conflito com o destino", "Conflito com a branch de destino"
	case SitInfra:
		class := infraClass(lower)
		return "infra:" + class, upperFirst(class)
	case SitPreexisting:
		names := checkNames(f.Preexisting)
		if len(names) == 0 {
			names = preexistingChecks(f.Message)
		}
		if len(names) == 0 {
			return "preexistente", "Problema preexistente sem verificação citada"
		}
		return "preexistente:" + keyOf(names), "Problema preexistente em " + listOf(names)
	case SitUnverifiable:
		// The set of what is missing, never the criteria the agent wrote.
		needs := checkNames(f.Needs)
		if len(needs) == 0 {
			needs = NeedsInMessage(f.Message)
		}
		if len(needs) == 0 {
			return "não verificável", SituationNames[sit]
		}
		words := []string{}
		for _, n := range needs {
			words = append(words, NeedNames[n])
		}
		return "não verificável:" + keyOf(needs), "Critério não verificável: falta " + listOf(words)
	case SitCycleLimit:
		if f.Kind == "impasse" || strings.HasPrefix(lower, "impasse") {
			return "impasse", "Impasse entre etapas"
		}
		cause, text := "limite de ciclos", "Limite de ciclos"
		switch {
		case len(timed) > 0:
			cause, text = cause+":tempo "+keyOf(timed), text+" com tempo esgotado em "+listOf(timed)
		case len(failed) > 0:
			cause, text = cause+":falha "+keyOf(failed), text+" com "+listOf(failed)+" reprovando"
		case len(f.Failed) == 0 && strings.Contains(lower, GateLimitWords):
			// Without the checks of the run, the words of a gate that ran out of time still tell it.
			cause, text = cause+":tempo", text+" com tempo de verificação esgotado"
		}
		return cause, text
	case SitAwaitingApproval, SitLinkPending:
		return string(sit), SituationNames[sit]
	case SitRuleBlocked:
		// The answer of the declaration (muda, dúvida) is the controller's; the change is the agent's.
		answer := ""
		if m := ruleAnswer.FindStringSubmatch(lower); m != nil {
			answer = m[1]
		}
		return "regra:" + answer, SituationNames[sit]
	}
	return otherCause(f.Message, failed)
}

// otherCauses are the stops of situation other that the controller writes with a fixed head and a
// variable tail (a name, a path, the text of an agent): the head is the cause.
var otherCauses = []struct{ words, cause, text string }{
	{"aprovação recusada: o teste", "aprovação com teste que não passou", "Aprovação com teste que não passou"},
	{"aprovação contém teste", "aprovação com teste que não passou", "Aprovação com teste que não passou"},
	{"testador alterou arquivo fora dos padrões de teste", "testador fora dos padrões de teste", "Testador alterou arquivo fora dos padrões de teste"},
	{"a análise não seguiu com o pedido", "análise não seguiu", "A análise não seguiu com o pedido"},
	{"conflito ao atualizar branch destino", "conflito ao atualizar o destino", "Conflito ao atualizar a branch de destino"},
	{"reprovada na etapa de", "reprovada na rota de uma pessoa", "Reprovada na rota escolhida por uma pessoa"},
	{"teste do card reprovado", "teste do card reprovado", "Teste do card reprovado"},
	{"proposta visual pedida e não entregue", "proposta visual não entregue", "Proposta visual pedida e não entregue"},
}

func otherCause(message string, failed []string) (string, string) {
	lower := strings.ToLower(message)
	for _, c := range otherCauses {
		if strings.Contains(lower, c.words) {
			if len(failed) > 0 && c.cause == "teste do card reprovado" {
				return c.cause + ":falha " + keyOf(failed), c.text + " em " + listOf(failed)
			}
			return c.cause, c.text
		}
	}
	norm := NormalizeCause(message)
	if norm == "" {
		return "sem texto", SituationNames[SitOther]
	}
	return norm, upperFirst(norm)
}

// reportRule is the rule a refused report broke, from the text after "parecer inválido:" (or the
// whole text), normalized.
func reportRule(message string) string {
	lower := strings.ToLower(message)
	for _, head := range []string{"parecer inválido:", "parecer ausente ou inválido"} {
		if i := strings.Index(lower, head); i >= 0 {
			if rule := NormalizeCause(message[i+len(head):]); rule != "" {
				return rule
			}
			return NormalizeCause(head)
		}
	}
	return NormalizeCause(message)
}

var (
	ruleAnswer = regexp.MustCompile(`regra de negócio \(([^)]*)\)`)
	exitCode   = regexp.MustCompile(`(?:exit status|código(?: de saída)?)\s*(-?\d+)`)
)

// preexistingHead opens the list of checks a preexisting problem makes fail, in the message of the
// stop (engine.preexistingMessage: "<problem> (faz falhar A, B); <problem> (faz falhar C). Um
// humano decide…").
const preexistingHead = "(faz falhar "

// preexistingChecks are the checks the message of a preexisting stop cites, so that the print rebuilt
// from the message equals the one from the structured names. A name may carry balanced parentheses
// ("Navegação (robô e API)"): the list ends at the parenthesis that closes "(faz falhar", and the names
// are split at ", " outside parentheses. Limitation: the message joins the names with ", " and does
// not escape them, so a name with ", " outside parentheses comes back as two names; a name with an
// unbalanced parenthesis ends the list at the first ")" after it.
func preexistingChecks(message string) []string {
	names := []string{}
	for rest := message; ; {
		i := strings.Index(rest, preexistingHead)
		if i < 0 {
			break
		}
		rest = rest[i+len(preexistingHead):]
		list, end := closingList(rest)
		names = append(names, splitOutside(list)...)
		rest = rest[end:]
	}
	return checkNames(names)
}

// closingList is the text of s before the ")" that closes a list already opened, counting the
// parentheses inside it, and where the scan stopped. When the list never closes (an unbalanced
// name), it ends at the first ")", as a plain match would.
func closingList(s string) (string, int) {
	depth := 1
	for i, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return s[:i], i + 1
			}
		}
	}
	if i := strings.IndexByte(s, ')'); i >= 0 {
		return s[:i], i + 1
	}
	return s, len(s)
}

// splitOutside splits a list of names at ", " outside parentheses.
func splitOutside(list string) []string {
	out, depth, from := []string{}, 0, 0
	for i := 0; i < len(list); i++ {
		switch list[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 && strings.HasPrefix(list[i:], ", ") {
				out = append(out, list[from:i])
				from = i + 2
				i++
			}
		}
	}
	return append(out, list[from:])
}

// infraClass is the class of a harness or command that ended with an error: who ended (the
// container, the command on the VM) and its exit code; the tail of its log is left out.
func infraClass(lower string) string {
	i := strings.Index(lower, "terminou com erro")
	if i < 0 {
		return "terminou com erro"
	}
	who := NormalizeCause(lower[:i])
	class := strings.TrimSpace(who + " terminou com erro")
	if m := exitCode.FindStringSubmatch(lower[i:]); m != nil {
		// The exit code is a class (1, 137), not a variable number.
		class += " (código " + m[1] + ")"
	}
	return class
}

// checkNames are the names of checks, trimmed, without repeats, in order, at most 10.
func checkNames(list []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, n := range list {
		n = strings.Join(strings.Fields(n), " ")
		if n == "" || seen[strings.ToLower(n)] {
			continue
		}
		seen[strings.ToLower(n)] = true
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	if len(out) > 10 {
		out = out[:10]
	}
	return out
}

func keyOf(names []string) string { return strings.ToLower(strings.Join(names, ",")) }

func listOf(names []string) string {
	if len(names) == 1 {
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " e " + names[len(names)-1]
}

func upperFirst(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// The variable parts of a message, in the order they are taken out.
var (
	causeURL    = regexp.MustCompile(`\b[a-z][a-z0-9+.-]*://\S+`)
	causeUUID   = regexp.MustCompile(`\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	causeStamp  = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}(?:[t ]\d{1,2}:\d{2}(?::\d{2}(?:[.,]\d+)?)?(?:z|[+-]\d{2}:?\d{2})?)?`)
	causeDate   = regexp.MustCompile(`\b\d{1,2}/\d{1,2}(?:/\d{2,4})?\b`)
	causeTime   = regexp.MustCompile(`\b\d{1,2}:\d{2}(?::\d{2}(?:[.,]\d+)?)?\b`)
	causeQuoted = regexp.MustCompile(`"[^"]*"|“[^”]*”|'[^']*'|«[^»]*»|` + "`[^`]*`")
	causePath   = regexp.MustCompile(`(?:[a-z]:)?[\w.@~+-]*[\\/][^\s:;,()\[\]"'“”]*`)
	causeFile   = regexp.MustCompile(`\b[\w-]+\.(?:go|js|mjs|ts|tsx|jsx|cs|vb|java|py|rb|php|pas|dpr|dpk|dfm|sql|xml|json|ya?ml|html?|css|txt|log|md|robot|resource|csproj|sln|dll|exe|zip|patch|env)\b`)
	causeHex    = regexp.MustCompile(`\b[0-9a-f]{7,}\b`)
	// A Go duration as time.Duration prints it (250ms, 1.5s, 3m0s, 1h2m3s): whole, or "3m0s" would
	// leave "3m" behind, with no boundary between its parts.
	causeGoDuration = regexp.MustCompile(`\b(?:\d+(?:\.\d+)?(?:ns|us|µs|ms|h|m|s))+\b`)
	causeNumber     = regexp.MustCompile(`[-+]?\d+(?:[.,]\d+)*(?:\s*(?:ms|s|seg|segundos?|min|minutos?|h|horas?|kib|mib|gib|kb|mb|gb|%))?\b`)
	causeRepeat     = regexp.MustCompile(`(?:…[\s,;]*){2,}`)
)

// maxCause bounds a normalized cause, in characters.
const maxCause = 120

// NormalizeCause is the class of an error message: its first line, in lower case, with URLs, ids,
// hashes, dates, times and paths as "…", numbers and durations as "N", the tail after an exit code
// left out, and at most maxCause characters. Two messages that differ only in those parts give the
// same class.
func NormalizeCause(message string) string {
	s, _, _ := strings.Cut(strings.TrimSpace(message), "\n")
	s = strings.ToLower(strings.ToValidUTF8(s, ""))
	// After an exit code comes the end of a log: dates, ids and the words of a tool.
	if loc := exitCode.FindStringIndex(s); loc != nil {
		s = s[:loc[1]]
	}
	s = causeURL.ReplaceAllString(s, "…")
	s = causeUUID.ReplaceAllString(s, "…")
	s = causeStamp.ReplaceAllString(s, "…")
	s = causeTime.ReplaceAllString(s, "…")
	s = causeDate.ReplaceAllString(s, "…")
	s = causeQuoted.ReplaceAllString(s, "…")
	s = causePath.ReplaceAllString(s, "…")
	s = causeFile.ReplaceAllString(s, "…")
	s = causeHex.ReplaceAllStringFunc(s, func(h string) string {
		if strings.ContainsAny(h, "0123456789") && strings.ContainsAny(h, "abcdef") {
			return "…"
		}
		return h
	})
	s = causeGoDuration.ReplaceAllString(s, "N")
	s = causeNumber.ReplaceAllString(s, "N")
	s = causeRepeat.ReplaceAllString(s, "… ")
	s = strings.Join(strings.Fields(s), " ")
	s = strings.Trim(s, " .:;,-")
	if r := []rune(s); len(r) > maxCause {
		s = strings.TrimSpace(string(r[:maxCause]))
	}
	return s
}

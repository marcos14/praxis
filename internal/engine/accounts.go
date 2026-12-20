package engine

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/notify"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
)

// Accounts and infrastructure (decision 41, phase 0): what the controller solves by itself when a
// stage fails for a reason that is not the work of the agent. An account without use left pauses
// until the provider says it comes back and the stage goes to another account; an account whose
// credential the provider refuses leaves the draw until a person renews it; a stage whose harness
// died on the network or on the provider runs once more. Only the error of the harness counts
// (agentError): a refusal of the Git credential of the product says nothing of the account.

// agentError marks an error of the execution of the harness (runner.Execute), the only one whose
// text says something about the account. Its text and its chain are the error's own.
type agentError struct{ err error }

func (e *agentError) Error() string { return e.err.Error() }
func (e *agentError) Unwrap() error { return e.err }

// fromAgent reports whether err came from the execution of the harness.
func fromAgent(err error) bool {
	var a *agentError
	return errors.As(err, &a)
}

// Pauses of an account without use left: until the moment the provider gives, a minute later, at
// most a day ahead; without a moment, or with one in the past or out of reason, the usual pause.
const (
	usagePause    = 15 * time.Minute
	usageSlack    = time.Minute
	usageCeiling  = 24 * time.Hour
	usageAbsurd   = 31 * 24 * time.Hour
	usageAbsurdMs = 1e11 // an epoch this large is in milliseconds, not seconds
)

// usageTexts are the texts of the harnesses that mean the account has no use left for now, in
// lower case. Each one was seen in a real error (engine/accounts_test.go keeps an example).
var usageTexts = []string{
	"usage limit",           // Claude Code ("Claude AI usage limit reached|<epoch>"), Codex ("usage limit reached")
	"usage_limit_reached",   // Codex, in the stream error
	"you've hit your limit", // Claude Code
	"you’ve hit your limit",
	"you've hit your usage limit", // Codex
	"you’ve hit your usage limit",
	"hit your 5-hour limit",    // Claude Code ("You've hit your 5-hour limit · resets 6:30pm")
	"rate limit", "rate_limit", // both, and the API ("rate_limit_error")
	"quota",                // the API ("insufficient_quota", "quota exceeded")
	"hour limit reached",   // Claude Code ("5-hour limit reached ∙ resets 9pm")
	"weekly limit reached", // Claude Code ("Weekly limit reached ∙ resets Oct 9, 3pm")
}

var (
	// A flat object of the stream that may name a window of the subscription and when it resets:
	// "five_hour":{"utilization":1,"resetsAt":<epoch>,"status":"rejected"}, or the
	// "rate_limit_info":{"status":"rejected","resetsAt":<epoch>,"rateLimitType":"five_hour"} of an
	// error. Its status and use tell a window that refused from one that still allows.
	usageObject = regexp.MustCompile(`\{([^{}]*)\}`)
	usageStatus = regexp.MustCompile(`"status"\s*:\s*"([a-z_]+)"`)
	usageUse    = regexp.MustCompile(`"utilization"\s*:\s*([0-9]+(?:\.[0-9]+)?)`)
	resetsAt    = regexp.MustCompile(`"(?:resetsAt|resets_at)"\s*:\s*"?(\d{9,14})`)
	resetsKey   = regexp.MustCompile(`"(?:resetsAt|resets_at)"\s*:`)
	// The name of a window right before its object: "five_hour":{ or "seven_day_opus":{.
	usageName = regexp.MustCompile(`"(?:five_hour|seven_day[a-z_]*)"\s*:\s*$`)
	// "Claude AI usage limit reached|1797024600"
	resetsPipe = regexp.MustCompile(`limit reached\|(\d{9,14})`)
	// Codex: "try again in 2 days 3 hours 37 minutes"
	tryAgain = regexp.MustCompile(`try again in((?:\s*\d+\s*(?:days?|hours?|minutes?|mins?|seconds?|secs?),?(?:\s*and)?)+)`)
	tryPart  = regexp.MustCompile(`(\d+)\s*(day|hour|min|sec)`)
	// An HTTP 429 alone, never a number that only contains it ("1429 testes").
	status429 = regexp.MustCompile(`(?:^|[^0-9])429(?:[^0-9]|$)`)
)

// usageLimit reports whether the error of a harness says the account has no use left and until when
// the account pauses: until the window that refused resets. The reset of a window that still allows
// never counts: the five hours refuse while the week, in the same text, still allows and resets a
// day later. Without a window that refused with its moment (a tail cut in the middle of the stream,
// a moment in another form), the nearest moment ahead among the others.
func usageLimit(text string, now time.Time) (bool, time.Time) {
	lower := strings.ToLower(text)
	refused, resets, allowed := usageWindows(text)
	found := refused || status429.MatchString(lower)
	for _, t := range usageTexts {
		found = found || strings.Contains(lower, t)
	}
	if !found {
		return false, time.Time{}
	}
	// The account comes back when every window that refused reset: the latest of them.
	var back time.Time
	for _, t := range resets {
		if t.After(back) {
			back = t
		}
	}
	if len(resets) > 0 {
		return true, usageUntil(back, now)
	}
	others := []time.Time{}
	for _, m := range append(resetsPipe.FindAllStringSubmatch(lower, -1), resetsAt.FindAllStringSubmatch(text, -1)...) {
		if t := epoch(m[1]); !t.IsZero() && !allowed[t.Unix()] {
			others = append(others, t)
		}
	}
	if len(others) == 0 {
		if m := tryAgain.FindStringSubmatch(lower); m != nil {
			others = append(others, now.Add(tryAgainIn(m[1])))
		}
	}
	for _, t := range others {
		if t.After(now) && (back.IsZero() || t.Before(back)) {
			back = t
		}
	}
	return true, usageUntil(back, now)
}

// usageWindows reads the windows of the subscription the text names: whether one refused, the
// moments the ones that refused reset, and the moments of the ones that still allow (unix seconds),
// which never count. A window refused when its status is "rejected" or its use is full; it allows
// when its status is "allowed..." or its use is below full. An object is a window when the name of
// one comes before it or it carries a moment of reset; a tail cut in the middle of an object begins
// with the end of it, which is read as one too.
func usageWindows(text string) (refused bool, resets []time.Time, allowed map[int64]bool) {
	allowed = map[int64]bool{}
	type part struct {
		body  string
		named bool
	}
	parts := []part{}
	if end := strings.IndexByte(text, '}'); end >= 0 && !strings.Contains(text[:end], "{") {
		parts = append(parts, part{body: text[:end]})
	}
	for _, m := range usageObject.FindAllStringSubmatchIndex(text, -1) {
		parts = append(parts, part{body: text[m[2]:m[3]], named: usageName.MatchString(text[max(0, m[0]-40):m[0]])})
	}
	for _, p := range parts {
		if !p.named && !resetsKey.MatchString(p.body) {
			continue
		}
		status := ""
		if s := usageStatus.FindStringSubmatch(p.body); s != nil {
			status = s[1]
		}
		use, measured := 0.0, false
		if u := usageUse.FindStringSubmatch(p.body); u != nil {
			use, _ = strconv.ParseFloat(u[1], 64)
			measured = true
		}
		var reset time.Time
		if r := resetsAt.FindStringSubmatch(p.body); r != nil {
			reset = epoch(r[1])
		}
		switch {
		case status == "rejected" || (measured && use >= 1):
			refused = true
			if !reset.IsZero() {
				resets = append(resets, reset)
			}
		case strings.HasPrefix(status, "allowed") || measured:
			if !reset.IsZero() {
				allowed[reset.Unix()] = true
			}
		}
	}
	return refused, resets, allowed
}

// epoch reads seconds since 1970; a value in milliseconds is out of reason and reads as zero.
func epoch(s string) time.Time {
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || n <= 0 || n >= usageAbsurdMs {
		return time.Time{}
	}
	return time.Unix(int64(n), 0)
}

func tryAgainIn(s string) time.Duration {
	var d time.Duration
	for _, p := range tryPart.FindAllStringSubmatch(s, -1) {
		n, _ := strconv.Atoi(p[1])
		unit := map[string]time.Duration{"day": 24 * time.Hour, "hour": time.Hour, "min": time.Minute, "sec": time.Second}[p[2]]
		if n > 0 && float64(n) < math.MaxInt32 {
			d += time.Duration(n) * unit
		}
	}
	return d
}

// usageUntil is the end of the pause: the moment given and a minute, at most a day ahead; the usual
// pause when there is no moment, or it is in the past or out of reason (a month ahead).
func usageUntil(back, now time.Time) time.Time {
	if back.IsZero() || !back.After(now) || back.Sub(now) > usageAbsurd {
		return now.Add(usagePause)
	}
	back = back.Add(usageSlack)
	if back.Sub(now) > usageCeiling {
		return now.Add(usageCeiling)
	}
	return back
}

// credentialTexts are the texts of the harnesses that mean the provider refused the credential of
// the account, in lower case, with what the person reads. Each one was seen in a real error, and none
// is generic: the tail of the harness also carries what the agent ran ("expected status 401").
// A generic one would take a good account out of the draw.
var credentialTexts = []struct{ text, reason string }{
	{"invalidated oauth token", "o provedor invalidou o token OAuth da conta"},
	{"oauth token has expired", "o token OAuth da conta expirou"},
	{"refresh token was already used", "a sessão da conta não pôde ser renovada"},
	{"could not be refreshed", "a sessão da conta não pôde ser renovada"},
	{"please log out and sign in again", "a sessão da conta não pôde ser renovada"},
	{"invalid api key", "a chave de API da conta é inválida"},
	{"invalid x-api-key", "a chave de API da conta é inválida"},
	{"invalid_api_key", "a chave de API da conta é inválida"},
	{"authentication_error", "o provedor recusou a autenticação da conta"},
	{"please run /login", "o provedor recusou a autenticação da conta"},
	{"unexpected status 401", "o provedor recusou a credencial da conta (401)"},
	{"api error: 401", "o provedor recusou a credencial da conta (401)"},
}

// credentialInvalid reports whether the error of a harness says the provider refused the credential
// of the account, and why, in words.
func credentialInvalid(text string) (string, bool) {
	lower := strings.ToLower(text)
	for _, c := range credentialTexts {
		if strings.Contains(lower, c.text) {
			return c.reason, true
		}
	}
	return "", false
}

// infraTexts name, in words, why a harness died on the network or on the provider (infraFailure).
var infraTexts = []struct{ text, reason string }{
	{"econnreset", "conexão com o provedor interrompida"},
	{"etimedout", "conexão com o provedor sem resposta"},
	{"econnrefused", "conexão com o provedor recusada"},
	{"socket hang up", "conexão com o provedor interrompida"},
	{"fetch failed", "erro de rede ao falar com o provedor"},
	{"network error", "erro de rede ao falar com o provedor"},
	{"connection reset", "conexão com o provedor interrompida"},
	{"stream disconnected", "conexão com o provedor interrompida"},
	{"error decoding response body", "resposta do provedor interrompida"},
	{"overloaded", "provedor sobrecarregado"},
	{"internal server error", "erro interno do provedor (5xx)"},
	{"bad gateway", "provedor indisponível (5xx)"},
	{"service unavailable", "provedor indisponível (5xx)"},
	{"gateway timeout", "provedor sem resposta (5xx)"},
	{"upstream connect error", "provedor indisponível (5xx)"},
	{"api error: 5", "erro do provedor (5xx)"},
}

// status5xx is an HTTP status of the provider in the 500s ("status 502", "unexpected status 503").
var status5xx = regexp.MustCompile(`status:? 5\d\d\b`)

// infraFailure reports whether the error of a stage is a harness that ended with an error before its
// report (decision 41, 5.3): the CLI died, with its stream cut, on the network or on the provider. The
// container or VM ended with an error, so there is no report; the reason is the one of infraTexts, or
// the end without report. A time limit, an invalid report, a delivery that proved nothing or a
// conflict are never one: they are not "terminou com erro".
func infraFailure(text string) (string, bool) {
	lower := strings.ToLower(text)
	if !strings.Contains(lower, "terminou com erro") || strings.Contains(lower, "limite de tempo") {
		return "", false
	}
	for _, c := range infraTexts {
		if strings.Contains(lower, c.text) {
			return c.reason, true
		}
	}
	if status5xx.MatchString(lower) {
		return "erro do provedor (5xx)", true
	}
	return "o harness terminou com erro sem entregar o parecer", true
}

// accountFailure handles a stage that failed because of its account: a credential the provider
// refused (the account leaves the draw) or no use left (it pauses). Either way the stage goes back
// to the queue for another account, waiting_agent, without calling anyone. The caller holds mu.
func (e *Engine) accountFailure(d *core.Demand, a core.Agent, err error) bool {
	if a.ID == "" || !fromAgent(err) {
		return false
	}
	text := security.Redact(err.Error())
	now := time.Now()
	if reason, ok := credentialInvalid(text); ok {
		name := e.quarantine(a.ID, reason, d)
		d.Status = "waiting_agent"
		d.Error = fmt.Sprintf("A credencial da conta %s foi recusada (%s). A etapa voltou à fila e será sorteada para outra conta disponível.", name, reason)
		return true
	}
	if ok, until := usageLimit(text, now); ok {
		name := e.pauseAccount(a.ID, until, now)
		d.Status = "waiting_agent"
		d.Error = fmt.Sprintf("A conta %s está sem cota até %s. A etapa voltou à fila e será sorteada para outra conta disponível.", name, core.ClockText(until, now))
		e.Store.Event(d.ID, "account_limit", d.Error)
		return true
	}
	return false
}

// pauseAccount takes an account without use left out of the draw until it comes back (a later
// pause it already has stays) and returns its name. The caller holds mu.
func (e *Engine) pauseAccount(id string, until, now time.Time) string {
	var latest core.Agent
	if e.Store.Get("agent", id, &latest) != nil {
		return id
	}
	if current, err := time.Parse(time.RFC3339Nano, latest.CooldownUntil); err == nil && current.After(until) {
		until = current
	}
	latest.CooldownUntil = until.UTC().Format(time.RFC3339)
	latest.LastError = "Limite de uso da conta; sem cota até " + core.ClockText(until, now) + "."
	e.Store.Put("agent", id, latest)
	return latest.Name
}

// quarantine takes an account whose credential was refused out of the draw, for good: only a person
// brings it back (saving the credential again, or reactivating it). The first refusal records it,
// with an event and one notice; d is the demand whose stage met it (nil in a triage, p then names
// the product whose webhook warns). It returns the name of the account. The caller holds mu.
func (e *Engine) quarantine(id, reason string, d *core.Demand, p ...core.Product) string {
	var latest core.Agent
	if e.Store.Get("agent", id, &latest) != nil {
		return id
	}
	first := latest.Quarantine == nil
	if first {
		q := &core.AgentQuarantine{Reason: reason, At: core.Now()}
		if d != nil {
			q.DemandID = d.ID
		}
		latest.Quarantine = q
	}
	latest.LastError = "Credencial inválida: " + reason + ". A conta saiu do sorteio até alguém salvar a credencial de novo ou reativá-la em Equipe."
	if err := e.Store.Put("agent", id, latest); err != nil || !first {
		return latest.Name
	}
	message := fmt.Sprintf("Conta %s com credencial inválida: %s. Saiu do sorteio até alguém renovar a credencial em Agentes; a etapa voltou à fila e será sorteada para outra conta disponível.", latest.Name, reason)
	e.Store.Event("", "agent_quarantined", message)
	product, ids := core.Product{}, []string{}
	switch {
	case d != nil:
		e.Store.Event(d.ID, core.NoticeAgentInvalid, message)
		product, ids = e.currentProduct(*d), []string{d.ID}
	case len(p) > 0:
		product = p[0]
	}
	e.agentNotice(product, ids, latest.Name, reason)
	return latest.Name
}

// agentNotice warns, once per quarantine, that an account left the draw: through the webhook of the
// product whose stage met the refusal (or the installation's), when its states include the notice.
func (e *Engine) agentNotice(p core.Product, ids []string, name, reason string) {
	if len(p.NotifyStates) > 0 && !core.Contains(p.NotifyStates, core.NoticeAgentInvalid) {
		return
	}
	label := core.NoticeNames[core.NoticeAgentInvalid]
	hook, _, err := e.webhook(p)
	if err != nil {
		for _, id := range ids {
			e.Store.Event(id, "notice_failed", fmt.Sprintf("Aviso de “%s” não enviado: %s.", label, err))
		}
		return
	}
	if hook == "" {
		return
	}
	text := fmt.Sprintf("*%s*: %s\nMotivo: %s.\nA conta saiu do sorteio e não volta sozinha: renove a credencial em Agentes ou reative a conta em Equipe. As etapas seguem com as outras contas.", label, notify.Plain(name), notify.Plain(reason))
	if public := strings.TrimRight(e.PublicURL, "/"); public != "" {
		text += fmt.Sprintf("\n<%s/#/team|Abrir a equipe>", public)
	}
	e.deliver(ids, label, notify.GoogleChat{URL: hook, Client: e.NotifyClient}, text, []string{hook, e.NotifyDefault})
}

// retryInfra queues again, once per stage and cycle, a stage whose harness died on the network or on
// the provider (infraFailure): it starts again from the same commit, without counting a rework cycle.
// The failed runs are the record, as in retryHungVM: a second such failure in the same stage and cycle
// fails the demand as any error.
func (e *Engine) retryInfra(d *core.Demand, err error) bool {
	if d.ExecutionBudget.Exhausted() {
		return false
	}
	if !fromAgent(err) {
		return false
	}
	reason, ok := infraFailure(security.Redact(err.Error()))
	if !ok {
		return false
	}
	runs, _ := e.Store.Runs(d.ID)
	failed := 0
	for _, r := range runs {
		if r.Stage == d.Stage && r.Iteration == d.Iteration && infraRun(r.Error) {
			failed++
		}
	}
	if failed != 1 {
		return false
	}
	d.Status, d.Error = "queued", ""
	e.Store.Event(d.ID, "infra_retry", fmt.Sprintf("Falha de infraestrutura; nova tentativa automática (1 de 1). %s: %s. A etapa recomeça do mesmo commit, sem contar ciclo.", capitalStage(d.Stage), reason))
	return true
}

// infraRun tells, from the error of a run, a failure of infrastructure from one of its account (which
// sent the stage to another account and is not counted against the retry).
func infraRun(text string) bool {
	if strings.HasPrefix(text, runner.EnvironmentDown) {
		// The environment of the product, which has its own wait (environment.go), whatever
		// its command printed.
		return false
	}
	_, infra := infraFailure(text)
	_, refused := credentialInvalid(text)
	limited, _ := usageLimit(text, time.Now())
	return infra && !refused && !limited
}

func capitalStage(s core.Stage) string {
	l := stageLabels[s]
	if l == "" {
		return string(s)
	}
	return strings.ToUpper(l[:1]) + l[1:]
}

// AccountsBack is when an account that could take the current stage of a waiting demand comes back,
// when every such account is paused by its usage limit (ok false when one is free or only busy, or
// none could take it: the wait then is another).
func AccountsBack(agents []core.Agent, d core.Demand, now time.Time) (time.Time, bool) {
	var back time.Time
	any := false
	for _, a := range agents {
		until, err := time.Parse(time.RFC3339Nano, a.CooldownUntil)
		paused := err == nil && until.After(now)
		a.CooldownUntil = ""
		if !Eligible(a, d, nil) || !teamPossible(agents, d, a) {
			continue
		}
		if !paused {
			return time.Time{}, false
		}
		any = true
		if back.IsZero() || until.Before(back) {
			back = until
		}
	}
	return back, any
}

// ReactivateAgent brings back to the draw an account a refused credential took out of it, by a
// person who knows the credential was renewed at the provider. The credential is not tested here.
func (e *Engine) ReactivateAgent(id, by string) (core.Agent, error) {
	var a core.Agent
	err := e.UpdateAgent(id, func() error {
		if err := e.Store.Get("agent", id, &a); err != nil {
			return err
		}
		if a.Quarantine == nil {
			return ErrNotQuarantined
		}
		a.Quarantine, a.LastError = nil, ""
		return e.Store.Put("agent", id, a)
	})
	if err == nil {
		e.Store.Event("", "agent_reactivated", fmt.Sprintf("%s · %s: conta reativada sem testar a credencial; voltou ao sorteio.", by, a.Name))
		e.AgentSaved(a, by)
	}
	return a, err
}

// AgentSaved makes an account with the role coordination that is usable again (saved enabled, renewed,
// reactivated) a derived event (reevaluate.go): the stops that waited for an account are looked at now.
func (e *Engine) AgentSaved(a core.Agent, by string) {
	if a.Enabled && a.CredentialID != "" && a.Quarantine == nil && core.Contains(stagesOf(a.Roles), string(core.Coordination)) {
		e.Store.AnnotateReevaluation("agent", a.ID, by, "")
	}
}

// ErrNotQuarantined refuses to reactivate an account that is in the draw.
var ErrNotQuarantined = errors.New("a conta não está fora do sorteio por credencial inválida")

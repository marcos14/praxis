package core

import (
	"fmt"
	"strings"
	"time"
)

// The re-entry of a stage after a failure of the platform (decision 100). A failure with a known class
// (an error type or a fixed signature of the controller, never any error) makes the controller queue
// the same stage again by itself, from the same commit and without a cycle, after a wait; when the
// re-entries of its class ran out, the demand stops as a failure of the Praxis, for whoever
// administers. An error without a class stops as before, and the measure counts it with its text.

// Classes of a failure of the platform.
const (
	RecoverHarness      = "harness"       // the harness ended with an error before its report (container, network, provider)
	RecoverContainer    = "container"     // the container or the VM of the stage did not start
	RecoverVM           = "vm"            // the VM hung or was lost in the middle of the stage
	RecoverChecks       = "checks"        // an official check interrupted by the infrastructure
	RecoverTimeout      = "timeout"       // the time limit of the stage
	RecoverCheckTimeout = "check_timeout" // the time limit of an official check
	RecoverEnvironment  = "environment"   // the test environment of the product, after the waits of decision 86
	// RecoverEnvConfig: the environment of the demand (decision 101) cannot be created as the product
	// registered it (the reference is missing or incomplete): no re-entry, for whoever administers.
	RecoverEnvConfig = "environment_config"
)

// RecoveryClasses are the classes in the order the panel and the measure show them.
var RecoveryClasses = []string{RecoverHarness, RecoverContainer, RecoverVM, RecoverChecks, RecoverTimeout, RecoverCheckTimeout, RecoverEnvironment, RecoverEnvConfig}

var RecoveryNames = map[string]string{
	RecoverHarness:      "harness interrompido (container, rede ou provedor)",
	RecoverContainer:    "container ou VM que não iniciou",
	RecoverVM:           "VM travada ou perdida",
	RecoverChecks:       "verificação oficial interrompida pela infraestrutura",
	RecoverTimeout:      "tempo da etapa esgotado",
	RecoverCheckTimeout: "tempo de uma verificação oficial esgotado",
	RecoverEnvironment:  "ambiente de teste do produto fora do ar",
	RecoverEnvConfig:    "ambiente da demanda sem configuração completa",
}

// RecoveryTries is how many re-entries a class has in one stage of one cycle. A time limit has one,
// right away, continuing from where the stage stopped: a second one is cost, a person extends the
// limit. The environment of the product has none here: its waits are the ones of decision 86.
func RecoveryTries(class string) int {
	switch class {
	case RecoverTimeout, RecoverCheckTimeout:
		return 1
	case RecoverEnvironment, RecoverEnvConfig:
		return 0
	}
	return 3
}

// TimeLimitClass says that the class is a time limit, whose second occurrence is cost.
func TimeLimitClass(class string) bool {
	return class == RecoverTimeout || class == RecoverCheckTimeout
}

// RecoveryWatchMinutes is how often the controller checks by itself whether the cause of a failure of
// the Praxis passed, after the stop; 0: it does not (a person tries again).
func RecoveryWatchMinutes(class string) int {
	switch class {
	case RecoverEnvironment:
		return 30
	case RecoverContainer:
		return 15
	}
	return 0
}

// PlatformStopped says that d waits at the stop of a failure of the Praxis: for whoever administers, with
// "Tentar de novo agora", never for the coordinator, whose actions would only try again what the
// controller already tried until the end of its re-entries.
func PlatformStopped(d Demand) bool {
	return d.Status == "failed" && d.Recovery != nil && d.Recovery.Stop != nil
}

// PlatformStopReason is why the coordinator does not act on that stop.
const PlatformStopReason = "a parada é uma falha do Praxis, depois das tentativas automáticas: quem administra confere a causa e usa “Tentar de novo agora”"

// PlatformStopPrefix starts the message of a stop for a failure of the Praxis (StopCause).
const PlatformStopPrefix = "Falha do Praxis: "

// Results of a line of the recovery.
const (
	RecoveryRetried   = "retried"   // a re-entry was queued
	RecoveryResolved  = "resolved"  // its re-entry passed the point where the stage failed
	RecoveryExhausted = "exhausted" // the re-entries of the class ran out: a failure of the Praxis
	RecoveryCost      = "cost"      // a time limit again: a person decides to extend it
)

// Recovery is the record of a demand under decision 100. Nil before it and with it off.
type Recovery struct {
	// Pending is the re-entry queued, until the stage that re-entered ends.
	Pending *RecoveryWait `json:"pending,omitempty"`
	// Tries counts the re-entries by RecoveryKey.
	Tries map[string]int `json:"tries,omitempty"`
	// Lines are the failures with a class, oldest first.
	Lines []RecoveryLine `json:"lines,omitempty"`
	// Stop is the failure of the Praxis the demand stopped at, while it waits.
	Stop *RecoveryStop `json:"stop,omitempty"`
	// Conflict is the last conflict with the target branch, for the stop at the limit of integrations.
	Conflict *TargetConflict `json:"conflict,omitempty"`
}

// RecoveryWait is a re-entry queued: the stage does not start before Until.
type RecoveryWait struct {
	Class     string `json:"class"`
	Stage     Stage  `json:"stage"`
	Iteration int    `json:"iteration"`
	Attempt   int    `json:"attempt"`
	Of        int    `json:"of"`
	At        string `json:"at"`
	Until     string `json:"until"`
}

// RecoveryLine is one failure with a class and what the controller did with it.
type RecoveryLine struct {
	Class       string `json:"class"`
	Stage       Stage  `json:"stage"`
	Iteration   int    `json:"iteration"`
	Attempt     int    `json:"attempt,omitempty"` // the re-entry it queued, 1..Of; 0: none
	Of          int    `json:"of"`
	WaitMinutes int    `json:"wait_minutes,omitempty"`
	Error       string `json:"error"` // masked and cut
	At          string `json:"at"`
	Since       string `json:"since"` // the first failure of the same class, stage and cycle in a row
	Result      string `json:"result"`
	EndedAt     string `json:"ended_at,omitempty"`
}

// RecoveryStop is a stop for a failure of the Praxis: what was tried. Watch is how often the
// controller checks the cause by itself (0: never); Probing marks the stage queued to check it.
type RecoveryStop struct {
	Class     string `json:"class"`
	Stage     Stage  `json:"stage"`
	Iteration int    `json:"iteration"`
	Attempts  int    `json:"attempts"`
	Waits     []int  `json:"waits,omitempty"` // minutes
	Error     string `json:"error"`
	At        string `json:"at"`
	Watch     int    `json:"watch_minutes,omitempty"`
	NextCheck string `json:"next_check,omitempty"`
	Probing   bool   `json:"probing,omitempty"`
}

// TargetConflict is a conflict of the merge with the target branch.
type TargetConflict struct {
	Target string   `json:"target"`
	Files  []string `json:"files"`
	At     string   `json:"at"`
}

// AutoRetryOn says whether the re-entry after a failure of the platform is on (decision 100).
func (s Settings) AutoRetryOn() bool { return s.AutoRetry != "off" }

// RecoveryApplies says whether the controller re-enters the stages of d by itself: not on a route a
// person chose (the person drives it).
func RecoveryApplies(d Demand) bool { return !Manual(d) }

// RecoveryKey is the key of the re-entries of a class in one stage of one cycle.
func RecoveryKey(class string, stage Stage, iteration int) string {
	return fmt.Sprintf("%s|%s|%d", class, stage, iteration)
}

// RecoveryWaiting is the re-entry d waits for, and until when; ok false when there is none ahead.
func RecoveryWaiting(d Demand, now time.Time) (RecoveryWait, time.Time, bool) {
	if d.Recovery == nil || d.Recovery.Pending == nil || (d.Status != "queued" && d.Status != "waiting_agent") {
		return RecoveryWait{}, time.Time{}, false
	}
	w := *d.Recovery.Pending
	until, err := time.Parse(time.RFC3339Nano, w.Until)
	if err != nil || !until.After(now) {
		return RecoveryWait{}, time.Time{}, false
	}
	return w, until, true
}

// RecoveryWaitText is the wait of a re-entry, for the board.
func RecoveryWaitText(w RecoveryWait, until, now time.Time) string {
	return fmt.Sprintf("Nova tentativa automática às %s (%d de %d: %s)", ClockText(until, now), w.Attempt, w.Of, RecoveryNames[w.Class])
}

// PlatformStopText is the message of the stop for a failure of the Praxis.
func PlatformStopText(s RecoveryStop) string {
	b := strings.Builder{}
	b.WriteString(PlatformStopPrefix + RecoveryNames[s.Class] + ". ")
	where := fmt.Sprintf("%s, ciclo %d", StageNames[s.Stage], s.Iteration)
	waits := []string{}
	for _, m := range s.Waits {
		waits = append(waits, fmt.Sprintf("%d", m))
	}
	switch {
	case s.Class == RecoverEnvironment:
		fmt.Fprintf(&b, "%s: o ambiente não voltou depois de %d conferências seguidas", where, s.Attempts)
	case s.Attempts == 0:
		fmt.Fprintf(&b, "%s: sem nova tentativa automática", where)
	default:
		fmt.Fprintf(&b, "%s: %d tentativa(s) automática(s) não resolveram", where, s.Attempts)
	}
	if len(waits) > 0 {
		fmt.Fprintf(&b, " (esperas de %s min)", joinWords(waits))
	}
	b.WriteString(". Último erro: " + clipLine(s.Error, 600) + ".")
	b.WriteString(" Quem administra confere a causa e usa “Tentar de novo agora”.")
	if s.Watch > 0 {
		fmt.Fprintf(&b, " O Praxis confere a causa sozinho a cada %d min e retoma a demanda quando ela passar.", s.Watch)
	}
	return b.String()
}

// joinWords joins "2", "10", "30" as "2, 10 e 30".
func joinWords(items []string) string {
	if len(items) <= 1 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " e " + items[len(items)-1]
}

// IntegrationStopText is the stop at the limit of integrations with the target branch (decision 100): what
// conflicts and with which commit. It is cost: each integration is one more round of development,
// testing and review, and a person decides to spend another one.
func IntegrationStopText(d Demand, target string) string {
	b := d.ExecutionBudget
	b.Init()
	branch := d.Product.TargetBranch
	if branch == "" {
		branch = "de destino"
	}
	text := fmt.Sprintf("Limite de tentativas de integração atingido (%d de %d): a branch %s mudou de novo", b.Integrations, b.IntegrationLimit, branch)
	if target != "" {
		text += fmt.Sprintf(" (agora em %.12s)", target)
	}
	text += "."
	if d.Recovery != nil && d.Recovery.Conflict != nil && len(d.Recovery.Conflict.Files) > 0 {
		c := d.Recovery.Conflict
		text += fmt.Sprintf(" Último conflito: %s, com o commit %.12s da branch %s.", clipLine(strings.Join(c.Files, ", "), 600), c.Target, branch)
	} else {
		text += " A última integração não teve conflito de merge."
	}
	return text + " É teto de custo, não falha do Praxis: cada integração é mais uma volta de desenvolvimento, testes e homologação. Uma pessoa decide autorizar mais uma (oriente e retome) ou combinar a mudança concorrente na branch."
}

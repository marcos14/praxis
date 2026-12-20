package core

import (
	"strings"
	"testing"
	"time"
)

// The rule of decision 100: the switch, the number of re-entries of each class, the wait of a demand, the
// message of the stop and its cause, whatever the last error says.
func TestRecoveryRule(t *testing.T) {
	if !(Settings{}).AutoRetryOn() || (Settings{AutoRetry: "off"}).AutoRetryOn() {
		t.Fatal("switch")
	}
	if err := (Settings{AutoRetry: "talvez"}).Validate(); err == nil {
		t.Fatal("invalid switch accepted")
	}
	for class, n := range map[string]int{RecoverHarness: 3, RecoverContainer: 3, RecoverVM: 3, RecoverChecks: 3, RecoverTimeout: 1, RecoverCheckTimeout: 1, RecoverEnvironment: 0} {
		if RecoveryTries(class) != n || RecoveryNames[class] == "" {
			t.Fatal(class)
		}
	}
	if RecoveryWatchMinutes(RecoverEnvironment) != 30 || RecoveryWatchMinutes(RecoverContainer) != 15 || RecoveryWatchMinutes(RecoverHarness) != 0 || RecoveryWatchMinutes(RecoverVM) != 0 {
		t.Fatal("watch")
	}
	if RecoveryApplies(Demand{Moves: []ManualMove{{}}}) || !RecoveryApplies(Demand{}) {
		t.Fatal("a route chosen by a person is driven by the person")
	}
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	w := RecoveryWait{Class: RecoverVM, Attempt: 1, Of: 3, Until: now.Add(2 * time.Minute).Format(time.RFC3339Nano)}
	d := Demand{Status: "queued", Recovery: &Recovery{Pending: &w}}
	if got, until, ok := RecoveryWaiting(d, now); !ok || got.Class != RecoverVM || !until.Equal(now.Add(2*time.Minute)) {
		t.Fatal(ok, got, until)
	}
	if _, _, ok := RecoveryWaiting(d, now.Add(3*time.Minute)); ok {
		t.Fatal("a wait that passed still holds the demand")
	}
	d.Status = "failed"
	if _, _, ok := RecoveryWaiting(d, now); ok {
		t.Fatal("a stopped demand waits for no re-entry")
	}
	s := RecoveryStop{Class: RecoverHarness, Stage: Review, Iteration: 2, Attempts: 3, Waits: []int{2, 10, 30}, Error: "limite de tempo da etapa esgotado (5 min) no fim"}
	text := PlatformStopText(s)
	if !strings.HasPrefix(text, "Falha do Praxis: harness interrompido (container, rede ou provedor). Homologação, ciclo 2: 3 tentativa(s) automática(s) não resolveram (esperas de 2, 10 e 30 min). Último erro: limite de tempo") || strings.Contains(text, "confere a causa sozinho") {
		t.Fatal(text)
	}
	// The prefix decides the cause, even when the last error has the words of a time limit (cost).
	if StopCause("error", text, true) != CausePlatform {
		t.Fatal(StopCause("error", text, true))
	}
	s.Watch = 15
	if !strings.Contains(PlatformStopText(s), "O Praxis confere a causa sozinho a cada 15 min") {
		t.Fatal(PlatformStopText(s))
	}
	b := Demand{Product: Product{TargetBranch: "main"}}
	b.ExecutionBudget.Integrations, b.ExecutionBudget.IntegrationLimit = 3, 3
	if text := IntegrationStopText(b, "abcdef0123456789"); !strings.Contains(text, "(agora em abcdef012345). A última integração não teve conflito de merge.") || StopCause("error", text, true) != CauseCost {
		t.Fatal(text)
	}
}

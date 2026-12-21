package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/marcos14/praxis/internal/security"
)

// The check of the environment of the product (decision 86). A product may register a command
// that says whether its test environment can be used now: the database answers, the folder of
// the system under test is there, the service is up. The adapter runs it in the machine of the
// stage, with the test environment of the product and without the credential of the agent,
// before it starts the harness. When it fails or does not end in its time, no agent starts:
// the stage costs seconds instead of the hours an agent would spend finding out, alone, that
// the environment is down, and the controller, which knows what happened, waits and checks
// again (engine/environment.go) instead of counting a failure of the work.

const (
	// environmentFile is what the adapter leaves in the output folder when the check failed.
	environmentFile = "environment.json"
	// environmentExit is the exit status of the adapter that did not start the harness because
	// the check failed. The job itself ended well: its machine is as good as before.
	environmentExit = 94
)

// EnvironmentDown starts the text of every EnvironmentError: a failed run is told from the
// other failures of infrastructure by it.
const EnvironmentDown = "ambiente de teste do produto indisponível"

// EnvironmentError is a stage that did not start its agent because the check of the environment
// of its product failed. Output is what the command printed last, already masked.
type EnvironmentError struct {
	Exit     int
	TimedOut bool
	Seconds  int
	Output   string
	// AfterChecks: the check ran after an official check of the product failed (decision 93), and the
	// failure is not taken as the result of the commit. The agent may have run before it.
	AfterChecks bool
	// Service: what failed is the service of the environment of the demand (decision 101), which did
	// not become ready in Seconds; it is waited for as the environment of the product.
	Service bool
}

func (e *EnvironmentError) Error() string {
	what := fmt.Sprintf("o comando de conferência terminou com código %d", e.Exit)
	switch {
	case e.TimedOut:
		what = fmt.Sprintf("o comando de conferência não terminou em %d s", e.Seconds)
	case e.Exit < 0:
		what = "a conferência falhou e o resultado dela não pôde ser lido"
	}
	text := EnvironmentDown + ": " + what + "; o agente não foi iniciado"
	if e.Service {
		text = fmt.Sprintf("%s: o serviço do ambiente da demanda não ficou pronto em %d s; o agente não foi iniciado", EnvironmentDown, e.Seconds)
	}
	if e.AfterChecks {
		// Run by the controller as a check: its exit status is not kept apart from the output.
		what = "o comando de conferência falhou"
		if e.TimedOut {
			what = fmt.Sprintf("o comando de conferência não terminou em %d s", e.Seconds)
		}
		text = EnvironmentDown + ": " + what + " logo depois de uma verificação oficial reprovar; a reprovação não vale como resultado do commit"
	}
	if out := strings.TrimSpace(e.Output); out != "" {
		text += ". Saída: " + out
	}
	return text
}

// environmentStopped reports the error of a job whose adapter ended by itself because the
// check of the environment failed: the exit status of the job in a VM, of the container
// elsewhere. Such a job delivered its workspace and left its machine as it was: nothing is
// salvaged from it and the budget of the run is not frozen by it.
func environmentStopped(err error) bool {
	var exit *exitError
	if errors.As(err, &exit) {
		return exit.code == environmentExit
	}
	var container *exec.ExitError
	return errors.As(err, &container) && container.ExitCode() == environmentExit
}

// environmentFailure is the error of a stage whose check of the environment failed: what the
// adapter left in the output folder, which is removed (it is the reason of a stage that did
// not run, not an artifact of one). nil when the stage had no check or its adapter did not end
// for it (runErr): a file with that name is then something the agent wrote, and stays.
func environmentFailure(r Request, runErr error, out string, secrets []string) error {
	if r.EnvironmentCheck == "" || r.resume || !environmentStopped(runErr) {
		return nil
	}
	file, err := security.SafeFile(out, environmentFile)
	if err != nil {
		return &EnvironmentError{Exit: -1}
	}
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() {
		return &EnvironmentError{Exit: -1}
	}
	defer os.Remove(file)
	var seen struct {
		Exit     int    `json:"exit"`
		TimedOut bool   `json:"timed_out"`
		Seconds  int    `json:"seconds"`
		Output   string `json:"output"`
	}
	b, err := os.ReadFile(file)
	if info.Size() > 1<<20 || err != nil || json.Unmarshal(b, &seen) != nil {
		// The file is only written when the check failed: one that cannot be read still says so.
		return &EnvironmentError{Exit: -1}
	}
	text := security.Redact(strings.ToValidUTF8(seen.Output, "?"), secrets...)
	for _, secret := range secrets {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "[REDACTED]")
		}
	}
	if r := []rune(text); len(r) > 1500 {
		text = "…" + string(r[len(r)-1500:])
	}
	return &EnvironmentError{Exit: seen.Exit, TimedOut: seen.TimedOut, Seconds: seen.Seconds, Output: text}
}

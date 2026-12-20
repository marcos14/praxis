package runner

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// What the adapter leaves when the check of the environment failed becomes the error of the
// stage: typed, masked, cut to its end, and never an artifact of the run.
func TestEnvironmentFailureIsReadMaskedAndRemoved(t *testing.T) {
	out := t.TempDir()
	file := filepath.Join(out, environmentFile)
	stage := Request{EnvironmentCheck: "conferir-base"}
	stopped := fmt.Errorf("comando na VM terminou com erro: %w", &exitError{environmentExit})
	write := func(body string) { os.WriteFile(file, []byte(body), 0600) }
	// The file alone is not the check: without the exit status of the adapter, without a check
	// in the request, or in a reopening, it is something the agent wrote, and it stays.
	write(`{"exit":3}`)
	for name, err := range map[string]error{
		"job that ended well":  environmentFailure(stage, nil, out, nil),
		"job with another end": environmentFailure(stage, &exitError{1}, out, nil),
		"stage without check":  environmentFailure(Request{}, stopped, out, nil),
		"reopening":            environmentFailure(Request{EnvironmentCheck: "conferir-base", resume: true}, stopped, out, nil),
	} {
		if _, statErr := os.Stat(file); err != nil || statErr != nil {
			t.Fatal(name, "taken as a failed check:", err, statErr)
		}
	}
	long := strings.Repeat("linha antiga\n", 400)
	write(`{"exit":3,"timed_out":false,"seconds":120,"output":` + quote(long+"Falha ao conectar em 10.0.0.7 com a senha s3gredo-do-banco\n") + `}`)
	err := environmentFailure(stage, stopped, out, []string{"s3gredo-do-banco", "10.0.0.7"})
	var down *EnvironmentError
	if !errors.As(err, &down) || down.Exit != 3 || down.TimedOut {
		t.Fatal(err)
	}
	text := err.Error()
	if !strings.HasPrefix(text, "ambiente de teste do produto indisponível: o comando de conferência terminou com código 3; o agente não foi iniciado. Saída: …") ||
		!strings.Contains(text, "Falha ao conectar em [REDACTED] com a senha [REDACTED]") || strings.Contains(text, "s3gredo") || strings.Contains(text, "10.0.0.7") || len([]rune(down.Output)) > 1501 {
		t.Fatal(text)
	}
	if _, statErr := os.Stat(file); !os.IsNotExist(statErr) {
		t.Fatal("the reason of the stop stayed as an artifact")
	}
	// A check that did not end in its time says so. The exit status of a container counts too.
	write(`{"exit":-1,"timed_out":true,"seconds":45,"output":""}`)
	container := fmt.Errorf("container terminou com erro: %w", exec.Command("sh", "-c", "exit 94").Run())
	if err = environmentFailure(stage, container, out, nil); err == nil || err.Error() != "ambiente de teste do produto indisponível: o comando de conferência não terminou em 45 s; o agente não foi iniciado" {
		t.Fatal(err)
	}
	// The adapter ended for the check and what it left cannot be read, is missing or is a
	// link: the stage still did not run, and says only that.
	const lost = "ambiente de teste do produto indisponível: a conferência falhou e o resultado dela não pôde ser lido; o agente não foi iniciado"
	write(`{meio escrito`)
	if err = environmentFailure(stage, stopped, out, nil); err == nil || err.Error() != lost {
		t.Fatal(err)
	}
	if err = environmentFailure(stage, stopped, out, nil); err == nil || err.Error() != lost {
		t.Fatal("missing file:", err)
	}
	outside := filepath.Join(t.TempDir(), "fora.json")
	os.WriteFile(outside, []byte(`{"exit":9}`), 0600)
	if os.Symlink(outside, file) == nil {
		if err = environmentFailure(stage, stopped, out, nil); err == nil || err.Error() != lost {
			t.Fatal("a link was read as the result of the check:", err)
		}
	}
}

func quote(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	return `"` + r.Replace(s) + `"`
}

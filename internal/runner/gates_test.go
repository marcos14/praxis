package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// loopGuest plays the job of a gate session: it runs every gate.N.cmd already in the share,
// in order, writing for each the start, the output, the delivery and the exit code the test
// chose, without waiting for the controller.
type loopGuest struct {
	t     *testing.T
	share Share
	codes map[int]string // exit code by gate; "" never ends
	ran   []string
}

func (g *loopGuest) Close() error { return nil }
func (g *loopGuest) Run(ctx context.Context, _ string, _ io.Writer) error {
	in := func(name string) string { return filepath.Join(g.share.Root, name) }
	for n := 1; ; n++ {
		command, err := os.ReadFile(in(fmt.Sprintf("gate.%d.cmd", n)))
		if err != nil {
			return nil
		}
		g.ran = append(g.ran, strings.TrimSpace(strings.TrimPrefix(string(command), "@echo off")))
		os.WriteFile(in(fmt.Sprintf("gate.%d.started", n)), nil, 0666)
		os.WriteFile(in(fmt.Sprintf("gate.%d.out", n)), []byte(fmt.Sprintf("saida da verificacao %d\r\n", n)), 0666)
		if g.codes[n] == "" {
			<-ctx.Done()
			return ctx.Err()
		}
		name := fmt.Sprintf("%s/gate%d.txt", core.EvidenceDir, n)
		dir := g.t.TempDir()
		delta(g.t, dir, map[string]string{name: "evidencia"}, fmt.Sprintf("C\t9\t1767323045\t%s\n", name))
		os.Rename(filepath.Join(dir, workspaceChange), in(fmt.Sprintf(workspaceChangeN, n)))
		os.Rename(filepath.Join(dir, workspaceDelta), in(fmt.Sprintf(workspaceDeltaN, n)))
		os.WriteFile(in(fmt.Sprintf("gate.%d.rc", n)), []byte(g.codes[n]+"\r\n"), 0666)
	}
}

// The gates of a round run in one VM, one at a time: each gets its own output, exit code and
// evidence in the workspace; a gate over its limit takes the VM with it and the session
// reports itself lost, so the caller runs the gates left another way.
func TestGatesShareOneVM(t *testing.T) {
	guest := &loopGuest{t: t, codes: map[int]string{1: "0", 2: "3"}}
	launches := 0
	w := &WinVM{Root: t.TempDir(), Instance: "test", Channel: ChannelSession}
	w.Launch = func(_ context.Context, name, image string, share Share) (Guest, func(), error) {
		launches++
		guest.share = share
		// Every gate is in the share before the VM boots.
		for _, f := range []string{"run.cmd", "workspace.0.tar", "workspace.list", "workspace.ps1", "gate.1.cmd", "gate.2.cmd", "gate.3.cmd", "gate.4.cmd"} {
			if _, err := os.Stat(filepath.Join(share.Root, f)); err != nil {
				t.Errorf("share without %s", f)
			}
		}
		return guest, func() {}, nil
	}
	workspace := filepath.Join(t.TempDir(), "gates")
	put(t, workspace, "src/unit.pas", "unit U;")
	checks := []core.Check{
		{Name: "Compilar", Kind: "build", Command: "build.cmd", TimeoutSeconds: 30},
		{Name: "Testes", Kind: "unit", Command: "test.cmd", TimeoutSeconds: 30},
		{Name: "Robô", Kind: "browser", Command: "robo.cmd", TimeoutSeconds: 1},
		{Name: "Outra", Command: "x.cmd", TimeoutSeconds: 30},
	}
	demand := windowsDemand()
	demand.Product.Checks = checks
	session, err := w.OpenGates(context.Background(), demand, workspace)
	if err != nil || session == nil {
		t.Fatal(session, err)
	}
	first, err := session.Check(context.Background(), checks[0], nil)
	if err != nil || !first.Passed || !strings.Contains(first.Output, "saida da verificacao 1") {
		t.Fatalf("first gate = %+v (%v)", first, err)
	}
	if got, _ := os.ReadFile(filepath.Join(workspace, core.EvidenceDir, "gate1.txt")); string(got) != "evidencia" {
		t.Fatal("delivery of the first gate not applied before the next")
	}
	second, err := session.Check(context.Background(), checks[1], nil)
	if err == nil || second.Passed || !strings.Contains(second.Output, "código de saída 3") || strings.Contains(second.Output, "verificacao 1") || !strings.Contains(second.Output, "saida da verificacao 2") {
		t.Fatalf("second gate = %+v (%v)", second, err)
	}
	// A failed gate keeps the VM; one that does not end loses it.
	third, err := session.Check(context.Background(), checks[2], nil)
	var limit *LimitError
	if !errors.As(err, &limit) || third.Passed || !strings.Contains(third.Output, "limite de tempo da verificação") {
		t.Fatalf("third gate = %+v (%v)", third, err)
	}
	if _, err = session.Check(context.Background(), checks[3], nil); !errors.Is(err, ErrGateSessionLost) {
		t.Fatal("lost session ran a gate:", err)
	}
	session.Close()
	if launches != 1 || strings.Join(guest.ran, "|") != "build.cmd|test.cmd|robo.cmd" {
		t.Fatalf("launches %d, gates %v", launches, guest.ran)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(workspace), "vm-*")); len(left) != 0 {
		t.Fatal("share of the session left behind:", left)
	}
	// Without the session channel, or with isolated gates, there is no shared VM.
	for _, other := range []*WinVM{{Root: t.TempDir(), Instance: "test", Channel: ChannelSSH}, {Root: t.TempDir(), Instance: "test", Channel: ChannelSession, IsolatedGates: true}} {
		if s, err := other.OpenGates(context.Background(), windowsDemand(), workspace); s != nil || err != nil {
			t.Fatal("shared gates offered:", s, err)
		}
	}
	// A gate that is not the next of the registration is not in the VM.
	other, _ := w.OpenGates(context.Background(), demand, workspace)
	if _, err = other.Check(context.Background(), checks[1], nil); !errors.Is(err, ErrGateSessionLost) {
		t.Fatal("gate out of order accepted:", err)
	}
	other.Close()
	// The job runs each gate apart, with its own output file, delivery and code.
	for _, want := range []string{`if not exist %S%\gate.%GATE%.cmd goto praxis_end`, `cmd /d /c %S%\gate.%GATE%.cmd >%S%\gate.%GATE%.out 2>&1`, `(echo %GRC%)>%S%\gate.%GATE%.tmp`, "workspace.ps1 out %GATE% >>"} {
		if !strings.Contains(string(gatesScript), want) {
			t.Fatalf("gate session script without %q", want)
		}
	}
}

package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// The gates of one testing round can share a VM: each gate works for seconds or minutes,
// while a VM of its own costs a boot and the whole repository again. The round still gets a
// fresh VM, and each gate runs in its own command interpreter, so variables and the current
// folder of one do not reach the next; files and processes it leaves behind do.
//
// The controller never tells the running VM anything: Windows keeps its own copy of the
// listing of a network folder and does not see, for minutes, a file the controller creates
// in the share after the job started (asking with "if exist" or opening the file). So every
// gate is in the share before the VM boots, the VM runs them one after the other and writes
// the output, the delivery and the exit code of each, and the controller only follows.

// GateSession runs the gates of one round, in the order of the product registration.
type GateSession interface {
	// Check follows one gate. ErrGateSessionLost means the session can no longer answer for
	// this gate: the caller runs it some other way.
	Check(ctx context.Context, check core.Check, live io.Writer) (core.CheckResult, error)
	Close()
}

// GateOpener is an executor that can run the gates of a round in one place. A nil session
// with a nil error means it cannot for this product: gates then run one by one.
type GateOpener interface {
	OpenGates(ctx context.Context, demand core.Demand, workspace string) (GateSession, error)
}

// ErrGateSessionLost reports a gate session whose VM is gone.
var ErrGateSessionLost = errors.New("VM das verificações não está mais disponível")

func (x *Router) OpenGates(ctx context.Context, d core.Demand, workspace string) (GateSession, error) {
	if opener, ok := x.pick(d.Product).(GateOpener); ok {
		return opener.OpenGates(ctx, d, workspace)
	}
	return nil, nil
}

// gatesScript is the job of a gate session: it runs every gate.N.cmd of the share in order.
// For each one it writes gate.N.started, the output in gate.N.out, what changed in the
// workspace (workspace.out.N.zip and .list) and, last, the exit code in gate.N.rc.
var gatesScript = guestScript(`C:\w\workspace\`+core.EvidenceDir, strings.Join([]string{
	"set GATE=0",
	":praxis_next",
	"set /a GATE+=1",
	`if not exist %S%\gate.%GATE%.cmd goto praxis_end`,
	// The evidence of a gate goes in its delivery; the next gate starts with the folder empty.
	`if exist "%PRAXIS_EVIDENCE%" rmdir /s /q "%PRAXIS_EVIDENCE%"`,
	`cd /d C:\w\workspace`,
	`copy /y nul %S%\gate.%GATE%.started >nul`,
	// Its own interpreter: an exit, a variable or a change of folder stays in the gate.
	`cmd /d /c %S%\gate.%GATE%.cmd >%S%\gate.%GATE%.out 2>&1`,
	"set GRC=%ERRORLEVEL%",
	`cd /d C:\`,
	`powershell -NoProfile -ExecutionPolicy Bypass -File %S%\` + workspaceScript + ` out %GATE% >>%S%\gate.%GATE%.out 2>&1 || set GRC=entrega`,
	// In parentheses: "echo 0>file" would be read as a redirection of handle 0.
	`(echo %GRC%)>%S%\gate.%GATE%.tmp`,
	`move /y %S%\gate.%GATE%.tmp %S%\gate.%GATE%.rc >nul`,
	"goto praxis_next",
	":praxis_end",
	"cmd /c exit 0",
}, "\r\n"))

type gateSession struct {
	w         *WinVM
	demand    core.Demand
	checks    []core.Check
	name      string
	control   string
	workspace string
	cancel    context.CancelFunc
	done      chan struct{} // closed when the VM job ended
	err       error         // why it ended; read after done
	n         int
	lost      bool
}

// OpenGates boots the VM of a round of gates. Only the session channel has the job files a
// round needs; under SSH, with shared gates turned off, or with the VM of the demand kept,
// gates run one job each.
func (w *WinVM) OpenGates(ctx context.Context, demand core.Demand, workspace string) (GateSession, error) {
	// A VM kept for the demand already serves its gates, one job each.
	if w.Channel != ChannelSession || w.IsolatedGates || w.kept() {
		return nil, nil
	}
	id := core.ID()
	s := &gateSession{w: w, demand: demand, checks: demand.Product.Checks, workspace: workspace, name: "praxis-" + w.Instance + "-vm-check-" + id,
		control: filepath.Join(filepath.Dir(workspace), "vm-"+id), done: make(chan struct{})}
	err := os.MkdirAll(s.control, 0700)
	if err == nil {
		err = os.WriteFile(filepath.Join(s.control, "run.cmd"), gatesScript, 0600)
	}
	for i, c := range s.checks {
		var body []byte
		if err == nil {
			// The cases a human waived in this check (waived.go): robo leaves them out.
			body, err = waivedCmd(c.Command, WaivedCasesFrom(ctx, c.Name), s.control, fmt.Sprintf("waived.%d.txt", i+1))
		}
		if err == nil {
			err = os.WriteFile(filepath.Join(s.control, fmt.Sprintf("gate.%d.cmd", i+1)), body, 0600)
		}
	}
	if err == nil {
		err = writeRobo(s.control)
	}
	if err == nil {
		err = writeTestEnv(s.control, TestEnvFrom(ctx))
	}
	if err == nil {
		err = writeSetup(s.control, demand.Product)
	}
	if err == nil {
		err = sendWorkspace(ctx, s.control, workspace)
	}
	// The sources of compilation go once to the VM of the round, before the first gate, where the
	// project expects them; the sources of consultation never reach a gate.
	build := stageSources(BuildSourcesFrom(ctx))
	if err == nil {
		var sent []sourceSent
		if sent, err = writeSources(ctx, s.control, build, nil, false); err == nil {
			// In the log of the controller: the preparation is not the output of any gate.
			reportSources(io.Discard, s.name, sent)
		}
	}
	if err != nil {
		os.RemoveAll(s.control)
		return nil, err
	}
	var job context.Context
	job, s.cancel = context.WithCancel(ctx)
	share := Share{Root: s.control, Mounts: map[string]string{"workspace": workspace}, Labels: UseLabels(demand.ID, "gate", "verificações", demand.Product.VMImage)}
	go func() {
		// What the job prints outside the gates (the preparation) is not of any gate.
		s.err = sourceFailure(s.control, build, w.run(job, s.name, demand.Product.VMImage, share, 0, io.Discard))
		close(s.done)
	}()
	return s, nil
}

func (s *gateSession) path(name string) string { return filepath.Join(s.control, name) }

// await waits for a file of the share, the end of the VM job or the context.
func (s *gateSession) await(ctx context.Context, file string, each func()) error {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		if each != nil {
			each()
		}
		if _, err := os.Stat(s.path(file)); err == nil {
			return nil
		}
		select {
		case <-s.done:
			// The job may have written the file just before it ended.
			if _, err := os.Stat(s.path(file)); err == nil {
				return nil
			}
			if s.err != nil {
				return s.err
			}
			return errors.New("a VM das verificações encerrou antes do fim da verificação")
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

// drop discards the VM: a gate that did not start or did not end cannot be stopped alone.
func (s *gateSession) drop() {
	s.lost = true
	s.cancel()
	<-s.done
}

func (s *gateSession) Check(parent context.Context, c core.Check, live io.Writer) (core.CheckResult, error) {
	result := core.CheckResult{Name: c.Name, Kind: c.Kind, Command: c.Command}
	// The VM runs the gates of the registration in order; anything else is not in it.
	if s.lost || s.n >= len(s.checks) || s.checks[s.n].Name != c.Name || s.checks[s.n].Command != c.Command {
		s.lost = true
		return result, ErrGateSessionLost
	}
	s.n++
	file := func(suffix string) string { return fmt.Sprintf("gate.%d.%s", s.n, suffix) }
	// The first gate waits for the boot and the repository; the others start as soon as the
	// one before delivers.
	wait := 3 * time.Minute
	if s.n == 1 {
		wait = s.w.bootLimit() + 20*time.Minute
	}
	ctx, cancel := context.WithTimeout(parent, wait)
	err := s.await(ctx, file("started"), nil)
	cancel()
	if err != nil {
		if parent.Err() != nil {
			return result, parent.Err()
		}
		// The gate did not start: the VM goes and the caller runs the gate another way.
		var files []string
		if entries, e := os.ReadDir(s.control); e == nil {
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), "gate.") || strings.HasPrefix(entry.Name(), "session.") || strings.HasPrefix(entry.Name(), "workspace.out") {
					files = append(files, entry.Name())
				}
			}
		}
		s.drop()
		return result, fmt.Errorf("%w: a verificação %d não começou (%v); arquivos no compartilhamento: %s", ErrGateSessionLost, s.n, err, strings.Join(files, " "))
	}
	// The limit counts from the moment the gate started in the VM, which may be before the
	// controller got to it: the boot and the repository are not charged to the first gate.
	start := time.Now()
	if info, e := os.Stat(s.path(file("started"))); e == nil && info.ModTime().Before(start) {
		start = info.ModTime()
	}
	stream := NewStream(TestEnvFrom(parent).Values(), live)
	defer s.w.watchScreen(s.name, ScreenInfo{DemandID: s.demand.ID, Kind: "gate", Gate: c.Name})()
	// The output of the gate is a file of the share that grows: what is new goes to the stream.
	var offset int64
	follow := func() {
		f, e := os.Open(s.path(file("out")))
		if e != nil {
			return
		}
		defer f.Close()
		if _, e = f.Seek(offset, io.SeekStart); e == nil {
			n, _ := io.Copy(stream, f)
			offset += n
		}
	}
	limit := time.Duration(c.TimeoutSeconds) * time.Second
	ctx, cancel = context.WithDeadline(parent, start.Add(limit))
	err = limitError(parent, ctx, limit, s.await(ctx, file("rc"), follow))
	cancel()
	follow()
	if err != nil {
		s.drop()
	} else {
		code, _ := os.ReadFile(s.path(file("rc")))
		switch text := strings.TrimSpace(string(code)); text {
		case "0":
		case "entrega":
			err = errors.New("Falha ao devolver o workspace da VM.")
		default:
			err = fmt.Errorf("comando na VM terminou com erro: código de saída %s", text)
		}
		// What the gate changed (evidence included) reaches the workspace before the caller
		// looks at it, even if the VM is already running the next gate.
		if back := s.deliver(); back != nil && err == nil {
			err = back
		}
	}
	stream.Close()
	result.Passed = err == nil
	// Some cmd messages keep the OEM code page despite chcp 65001.
	result.Output = strings.ToValidUTF8(stream.Tail(16000), "?")
	result.DurationMS = time.Since(start).Milliseconds()
	if err != nil {
		result.Output += "\n" + err.Error()
	}
	return result, err
}

// deliver applies the delivery of the gate that just ended and removes it from the share.
func (s *gateSession) deliver() error {
	zip, list := s.path(fmt.Sprintf(workspaceDeltaN, s.n)), s.path(fmt.Sprintf(workspaceChangeN, s.n))
	defer os.Remove(zip)
	defer os.Remove(list)
	if _, err := os.Stat(zip); err != nil {
		return errors.New("a VM não entregou o workspace da verificação")
	}
	return applyDelta(context.Background(), zip, list, s.workspace)
}

// Close ends the round and discards the VM.
func (s *gateSession) Close() {
	s.cancel()
	<-s.done
	os.RemoveAll(s.control)
}

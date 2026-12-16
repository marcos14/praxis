package runner

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

func TestProgressKeepsOnlyMaskedNotes(t *testing.T) {
	dir := t.TempDir()
	for name, data := range map[string]string{"andamento.md": "notes secret-value abcd", "parcial.patch": "secret-value", "manifest.json": "forged"} {
		os.WriteFile(filepath.Join(dir, name), []byte(data), 0600)
	}
	if err := PrepareProgress(dir, []string{"secret-value", "abcd"}); err != nil {
		t.Fatal(err)
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 1 || files[0].Name() != progressFile {
		t.Fatal(files)
	}
	data, _ := os.ReadFile(filepath.Join(dir, progressFile))
	if strings.Contains(string(data), "secret-value") || strings.Contains(string(data), "abcd") {
		t.Fatal("secret in notes")
	}
	for _, stage := range []core.Stage{core.Testing, core.Review} {
		if strings.Contains(ProgressSection(core.Demand{}, stage), "parcial.patch") {
			t.Fatal("non-development patch instruction")
		}
	}
	// On Windows git writes the patch itself: PowerShell 5.1 has no "&&" and writes what a
	// native command prints as UTF-16, and a redirected patch never applied.
	windows := ProgressSection(core.Demand{Product: core.Product{Platform: "windows"}}, core.Development)
	if !strings.Contains(windows, `git add -A -N . ; git diff --binary --output="`) || !strings.Contains(windows, `\progress\parcial.patch"`) ||
		strings.Contains(windows, "&&") || strings.Contains(windows, `--binary >`) {
		t.Fatal("Windows save command redirects the patch or uses &&:", windows)
	}
	if linux := ProgressSection(core.Demand{}, core.Development); !strings.Contains(linux, "git add -A -N . && git diff --binary > /progress/parcial.patch") || strings.Contains(linux, "PowerShell") {
		t.Fatal("Linux save command changed:", linux)
	}
	if strings.Contains(ProgressSection(core.Demand{}, core.Development), "git apply") {
		t.Fatal("agent instructed to restore patch")
	}
}

func TestRecoveryWindowIgnoresExpiredStageButIsBounded(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	cancel()
	ctx, stop := RecoveryContext(parent)
	defer stop()
	if ctx.Err() != nil {
		t.Fatal("no recovery window")
	}
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > recoveryLimit {
		t.Fatal("unbounded recovery")
	}
	again, end := RecoveryContext(ctx)
	defer end()
	other, _ := again.Deadline()
	if !other.Equal(deadline) {
		t.Fatal("nested recovery extended deadline")
	}
}

func TestRecoveryFreezesFailureBeforeVMCollection(t *testing.T) {
	ctx, budget, stop := WithPhaseBudget(context.Background(), core.Product{StageTimeoutMinutes: 1}, 20*time.Millisecond)
	defer stop()
	SetPhase(ctx, "collection")
	original := errors.New("original infrastructure failure")
	if got := BeginRecovery(ctx, original); got != original {
		t.Fatal(got)
	}
	before := budget.Times(true)
	time.Sleep(50 * time.Millisecond)
	SetPhase(ctx, "collection")
	after := budget.Times(true)
	if got := BudgetError(ctx, context.DeadlineExceeded); got != original {
		t.Fatal("recovery renamed failure:", got)
	}
	wrapped := fmt.Errorf("account diagnostic: %w", original)
	if got := BudgetError(ctx, wrapped); got != wrapped {
		t.Fatal("recovery dropped diagnostic wrapper:", got)
	}
	if after.CollectionMS != before.CollectionMS || after.RecoveryMS < 40 {
		t.Fatal("normal budget continued during recovery:", before, after)
	}
}

func TestRecoveryDeadlineSharedAcrossSeparateOperations(t *testing.T) {
	parent, closeWindow := WithRecoveryWindow(context.Background())
	defer closeWindow()
	first, closeFirst := RecoveryContext(parent)
	deadline, _ := first.Deadline()
	closeFirst()
	second, closeSecond := RecoveryContext(parent)
	defer closeSecond()
	other, _ := second.Deadline()
	if !deadline.Equal(other) || second.Err() != nil {
		t.Fatal("operation closed or extended shared window")
	}
}

func TestVMCollectionRejectsCancellationLinksAndExpansion(t *testing.T) {
	t.Run("canceled", func(t *testing.T) {
		control, ws := t.TempDir(), t.TempDir()
		delta(t, control, map[string]string{"a": "new"}, "C\t3\t1\ta\n")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := returnWorkspaceContext(ctx, control, ws); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(ws, "a")); !os.IsNotExist(err) {
			t.Fatal("canceled delivery changed workspace")
		}
	})
	t.Run("oversized archive declaration", func(t *testing.T) {
		control, ws := t.TempDir(), t.TempDir()
		file, err := os.Create(filepath.Join(control, workspaceDelta))
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(file)
		h := &zip.FileHeader{Name: "large", Method: zip.Store, UncompressedSize64: uint64(maxDeliveryFile + 1), CompressedSize64: 0}
		if _, err = z.CreateRaw(h); err != nil {
			t.Fatal(err)
		}
		z.Close()
		file.Close()
		os.WriteFile(filepath.Join(control, workspaceChange), []byte("C\t1073741825\t1\tlarge\n"), 0600)
		if err := returnWorkspace(control, ws); err == nil {
			t.Fatal("oversized VM delivery accepted")
		}
	})
	t.Run("archive link", func(t *testing.T) {
		control, ws := t.TempDir(), t.TempDir()
		external := filepath.Join(t.TempDir(), "outside")
		os.WriteFile(external, []byte("outside"), 0600)
		if err := os.Symlink(external, filepath.Join(control, workspaceDelta)); err != nil {
			t.Skip(err)
		}
		if err := returnWorkspace(control, ws); err == nil {
			t.Fatal("linked archive accepted")
		}
		if got, _ := os.ReadFile(external); string(got) != "outside" {
			t.Fatal("outside changed")
		}
	})
}

func TestDockerProgressWritable(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test")
	}
	root := t.TempDir()
	ws, progress := filepath.Join(root, "workspace"), filepath.Join(root, "progress")
	os.Mkdir(ws, 0700)
	if err := PrepareProgress(progress, nil); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{ws, progress} {
		if err := accessible(dir); err != nil {
			t.Fatal(err)
		}
	}
	d := &Docker{Root: root, Instance: "checkpoint-test"}
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	err := d.container(ctx, "praxis-checkpoint-test-"+core.ID(), "praxis-runner:test", nil, map[string]string{"/workspace": ws, "/progress": progress}, []string{"PRAXIS_PROGRESS=/progress"}, nil, []string{"sh", "-c", `test "$(id -u)" = 1000 && printf 'notes' > "$PRAXIS_PROGRESS/andamento.md" && printf 'patch' > "$PRAXIS_PROGRESS/parcial.patch"`}, "", &out)
	if err != nil {
		t.Fatalf("container write: %v %s", err, out.String())
	}
	for _, name := range []string{progressFile, "parcial.patch"} {
		if data, err := os.ReadFile(filepath.Join(progress, name)); err != nil || len(data) == 0 {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestVMCollectionErrorMasksNamesAndPreservesCause(t *testing.T) {
	for _, secret := range []string{"private-environment-value", "abcd"} {
		t.Run(secret, func(t *testing.T) {
			root := t.TempDir()
			r := Request{Run: core.Run{Stage: core.Development}, testEnv: TestEnv{"DATABASE_SECRET": secret}}
			_, out, auth, err := stage(root, r)
			if err != nil {
				t.Fatal(err)
			}
			stream, err := newRunStream(root, r.secrets())
			if err != nil {
				t.Fatal(err)
			}
			caused := fmt.Errorf("invalid VM filename %s: %w", secret, ErrVMHung)
			_, err = collect(root, out, auth, stream, caused, r)
			if err == nil || !errors.Is(err, ErrVMHung) || strings.Contains(err.Error(), secret) {
				t.Fatal("unsafe or untyped error", err)
			}
		})
	}
}

func TestVMFullArchiveIsReturnedEvenWithoutReusableDelta(t *testing.T) {
	w, _, _ := fakeVM(t, func(s Share, _ io.Writer) error {
		archive(t, filepath.Join(s.Root, workspaceOut), []entry{{"new.pas", "unit New;", tar.TypeReg, time.Now()}})
		return os.WriteFile(filepath.Join(s.Mounts["output"], "report.json"), []byte(`{"verdict":"passed","summary":"valid delivery"}`), 0600)
	})
	ws := filepath.Join(w.Root, "runs", "full", "workspace")
	os.MkdirAll(ws, 0700)
	r := Request{Demand: windowsDemand(), Run: core.Run{ID: "full", Stage: core.Development}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "fixture-credential", Workspace: ws}
	result, err := w.Execute(context.Background(), r)
	if err != nil || result.CheckpointPatchOnly || result.Report.Verdict != "passed" {
		t.Fatalf("valid TAR rejected: %+v %v", result, err)
	}
	if data, _ := os.ReadFile(filepath.Join(ws, "new.pas")); string(data) != "unit New;" {
		t.Fatal("TAR not applied")
	}
}

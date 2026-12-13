package runner

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

func hermeticProduct() core.Product {
	return core.Product{Platform: "linux", RunnerImage: "example:mutable", GateReuse: &core.GateReusePolicy{Hermetic: true, EnvironmentVersion: "fixtures-v1"}, Checks: []core.Check{{Name: "unit", Kind: "unit", Command: "true", TimeoutSeconds: 60}}}
}

func fakeReuseDocker(t *testing.T) (string, *Docker, core.Demand) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake Docker executable requires a POSIX shell")
	}
	root := t.TempDir()
	script := `#!/bin/sh
case "$1 $2" in
  'image inspect') cat "$REUSE_DOCKER_FIXTURE/image" ;;
  'info --format') cat "$REUSE_DOCKER_FIXTURE/host" ;;
  'create --name') printf '%s\n' "$@" > "$REUSE_DOCKER_FIXTURE/create"; printf 'fake-container\n' ;;
  'start -a') printf 'passed\n' ;;
  'rm -f') exit 0 ;;
  *) exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(root, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("REUSE_DOCKER_FIXTURE", root)
	os.WriteFile(filepath.Join(root, "image"), []byte("sha256:"+strings.Repeat("a", 64)+"|linux|amd64|null\n"), 0600)
	os.WriteFile(filepath.Join(root, "host"), []byte("29.0|linux|x86_64|6.10|overlayfs|daemon-a|8\n"), 0600)
	return root, &Docker{Root: root, Instance: "reuse-test"}, core.Demand{ID: core.ID(), Product: hermeticProduct()}
}

func TestGateReusePinsImageIdentityAndDisablesGateNetwork(t *testing.T) {
	root, x, d := fakeReuseDocker(t)
	ctx, identity, err := x.PrepareGateReuse(context.Background(), d)
	if err != nil || identity == "" {
		t.Fatal(identity, err)
	}
	// The mutable tag moves after inspection: the gate must still use the inspected ID.
	os.WriteFile(filepath.Join(root, "image"), []byte("sha256:"+strings.Repeat("b", 64)+"|linux|amd64|null\n"), 0600)
	_, next, err := x.PrepareGateReuse(context.Background(), d)
	if err != nil || next == identity {
		t.Fatal("tag mutation preserved cache identity", err)
	}
	ws := filepath.Join(root, "runs", core.ID(), "gates")
	os.MkdirAll(ws, 0700)
	if r, err := x.Check(ctx, d, ws, d.Product.Checks[0], nil); err != nil || !r.Passed {
		t.Fatal(r, err)
	}
	b, _ := os.ReadFile(filepath.Join(root, "create"))
	args := string(b)
	if !strings.Contains(args, "\n--network=none\n") || !strings.Contains(args, "\n--entrypoint\n/bin/sh\nsha256:"+strings.Repeat("a", 64)+"\n") {
		t.Fatal("gate was not pinned and offline", args)
	}
	if _, err := x.Check(context.Background(), d, ws, d.Product.Checks[0], nil); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(root, "create"))
	if strings.Contains(string(b), "--network=none") || !strings.Contains(string(b), "\n/bin/sh\nexample:mutable\n") {
		t.Fatal("default execution changed", string(b))
	}
}

func TestGateReuseRequiresCompleteDockerIdentity(t *testing.T) {
	root, x, d := fakeReuseDocker(t)
	_, original, err := x.PrepareGateReuse(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"29.0|linux|x86_64|6.11|overlayfs|daemon-a|8", "29.0|linux|x86_64|6.10|overlayfs|daemon-b|8", "29.0|linux|x86_64|6.10|overlayfs|daemon-a|16"} {
		os.WriteFile(filepath.Join(root, "host"), []byte(host), 0600)
		_, key, err := x.PrepareGateReuse(context.Background(), d)
		if err != nil || key == original {
			t.Fatal("host change not reflected", key, err)
		}
	}
	for _, host := range []string{"", "29.0|linux|x86_64||overlayfs|daemon-a|8", "29.0|windows|amd64|kernel|driver|daemon-a|8"} {
		os.WriteFile(filepath.Join(root, "host"), []byte(host), 0600)
		if _, key, err := x.PrepareGateReuse(context.Background(), d); err == nil || key != "" {
			t.Fatal("incomplete environment accepted", host, key)
		}
	}
	for _, img := range []string{"example:mutable|linux|amd64|null", "sha256:" + strings.Repeat("a", 64) + "|linux|amd64|{\"/data\":{}}"} {
		os.WriteFile(filepath.Join(root, "image"), []byte(img), 0600)
		if _, key, err := x.PrepareGateReuse(context.Background(), d); err == nil || key != "" {
			t.Fatal("unsafe image identity", key)
		}
	}
}

func TestDockerHermeticGateRound(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test")
	}
	root := t.TempDir()
	x := &Docker{Root: root, Instance: "hermetic" + core.ID()[:8]}
	d := core.Demand{ID: core.ID(), Product: hermeticProduct()}
	d.Product.RunnerImage = "praxis-runner:test"
	ctx, identity, err := x.PrepareGateReuse(context.Background(), d)
	if err != nil || identity == "" {
		t.Fatal(identity, err)
	}
	ws := filepath.Join(root, "runs", core.ID(), "gates")
	os.MkdirAll(ws, 0777)
	os.Chmod(ws, 0777)
	checks := []core.Check{
		{Name: "build", Kind: "build", TimeoutSeconds: 60, Command: `test "$(ls /sys/class/net)" = lo && printf 'from this round' > build.out`},
		{Name: "unit", Kind: "unit", TimeoutSeconds: 60, Command: `test "$(cat build.out)" = 'from this round' && mkdir -p "$PRAXIS_EVIDENCE" && printf 'verified' > "$PRAXIS_EVIDENCE/result.txt"`},
	}
	for _, c := range checks {
		if r, err := x.Check(ctx, d, ws, c, nil); err != nil || !r.Passed {
			t.Fatal(r, err)
		}
	}
	files, _, err := CollectEvidence(ws, filepath.Join(root, "output"), 2, "unit")
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
}

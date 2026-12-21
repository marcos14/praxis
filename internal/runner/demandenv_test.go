package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCopyTreeKeepsModesTimesAndLinks(t *testing.T) {
	src := filepath.Join(t.TempDir(), "dados")
	os.MkdirAll(filepath.Join(src, "sub"), 0o750)
	os.WriteFile(filepath.Join(src, "base.fdb"), []byte("dados de teste"), 0o660)
	os.WriteFile(filepath.Join(src, "sub", "log.txt"), []byte("x"), 0o600)
	os.Symlink("base.fdb", filepath.Join(src, "atalho"))
	old := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	os.Chtimes(filepath.Join(src, "base.fdb"), old, old)
	os.Chtimes(filepath.Join(src, "sub"), old, old)
	dst := filepath.Join(t.TempDir(), "copia")
	n, err := CopyTree(context.Background(), src, dst)
	if err != nil || n != int64(len("dados de teste")+1) {
		t.Fatal(n, err)
	}
	for _, name := range []string{"base.fdb", "sub", "sub/log.txt"} {
		a, _ := os.Stat(filepath.Join(src, name))
		b, err := os.Stat(filepath.Join(dst, name))
		if err != nil || a.Mode() != b.Mode() || !a.ModTime().Equal(b.ModTime()) {
			t.Fatal(name, a.Mode(), b, err)
		}
		if ua, ga, _ := owner(a); true {
			if ub, gb, _ := owner(b); ua != ub || ga != gb {
				t.Fatal("owner changed", name)
			}
		}
	}
	if link, err := os.Readlink(filepath.Join(dst, "atalho")); err != nil || link != "base.fdb" {
		t.Fatal("link not copied as a link", link, err)
	}
	// One file can be copied alone (the file of the users of a server).
	file := filepath.Join(t.TempDir(), "usuarios.txt")
	if _, err := CopyTree(context.Background(), filepath.Join(src, "base.fdb"), file); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); string(b) != "dados de teste" {
		t.Fatal(string(b))
	}
}

func TestCopyTreeStopsWhenCancelled(t *testing.T) {
	src := t.TempDir()
	os.WriteFile(filepath.Join(src, "a"), []byte("a"), 0o600)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := CopyTree(ctx, src, filepath.Join(t.TempDir(), "x")); err == nil {
		t.Fatal("cancelled copy went on")
	}
}

func TestTreeBytesChangesWithTheReference(t *testing.T) {
	src := t.TempDir()
	os.WriteFile(filepath.Join(src, "a"), []byte("a"), 0o600)
	_, first, err := TreeBytes(src)
	if err != nil {
		t.Fatal(err)
	}
	_, same, _ := TreeBytes(src)
	if first != same {
		t.Fatal("revision not stable")
	}
	os.WriteFile(filepath.Join(src, "a"), []byte("ab"), 0o600)
	if _, changed, _ := TreeBytes(src); changed == first {
		t.Fatal("revision did not see the change")
	}
}

func TestEnvVarsAndNetworkGoInTheContext(t *testing.T) {
	ctx := context.Background()
	if EnvNetworkFrom(ctx) != "" || len(EnvVarsFrom(ctx)) != 0 {
		t.Fatal("environment without one")
	}
	ctx = WithEnvVars(WithEnvNetwork(ctx, "praxis-x-amb-1"), map[string]string{"PRAXIS_AMBIENTE_PORTA": "8080", "DADOS_URL": "http://10.231.0.2:8080"})
	if EnvNetworkFrom(ctx) != "praxis-x-amb-1" || strings.Join(EnvVarsFrom(ctx), " ") != "DADOS_URL=http://10.231.0.2:8080 PRAXIS_AMBIENTE_PORTA=8080" {
		t.Fatal(EnvVarsFrom(ctx))
	}
	if err := joinEnvNetwork(ctx, "nada", []string{"--network=none"}); err != nil {
		t.Fatal("a container without network was connected", err)
	}
	e := &EnvironmentError{Service: true, TimedOut: true, Seconds: 30}
	if !strings.HasPrefix(e.Error(), EnvironmentDown) || !strings.Contains(e.Error(), "serviço do ambiente da demanda") {
		t.Fatal(e.Error())
	}
	if (&Docker{Instance: "abc"}).EnvName("d1") != "praxis-abc-amb-d1" {
		t.Fatal("name")
	}
}

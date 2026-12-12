package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// The cases a human waived reach the gate of their check only: in a variable for a container, in a
// file for a VM, whose command names it first. Without cases the command is the same as before.
func TestWaivedCasesReachOnlyTheirGate(t *testing.T) {
	ctx := WithWaivedCases(context.Background(), map[string][]string{"navegação": {"Cadastro > Salva cliente", "Emite nota (ICMS)"}})
	if got := WaivedCasesFrom(ctx, "navegação"); len(got) != 2 {
		t.Fatal(got)
	}
	if WaivedCasesFrom(ctx, "unit") != nil || WaivedCasesFrom(context.Background(), "navegação") != nil {
		t.Fatal("cases of another gate")
	}
	if env := waivedEnv(WaivedCasesFrom(ctx, "navegação")); len(env) != 1 || env[0] != "PRAXIS_WAIVED_CASES=Cadastro > Salva cliente\nEmite nota (ICMS)" {
		t.Fatal(env)
	}
	if waivedEnv(nil) != nil {
		t.Fatal("a variable without cases")
	}
	dir := t.TempDir()
	body, err := waivedCmd("robo executar testes", nil, dir, "waived.txt")
	if err != nil || string(body) != string(cmdFile("robo executar testes")) {
		t.Fatal(err, string(body))
	}
	if _, err := os.Stat(filepath.Join(dir, "waived.txt")); !os.IsNotExist(err) {
		t.Fatal("a file without cases")
	}
	body, err = waivedCmd("robo executar testes", WaivedCasesFrom(ctx, "navegação"), dir, "waived.1.txt")
	if err != nil {
		t.Fatal(err)
	}
	if want := "@echo off\r\nset \"PRAXIS_WAIVED_CASES_FILE=%S%\\waived.1.txt\"\r\nrobo executar testes\r\n"; string(body) != want {
		t.Fatalf("%q", body)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "waived.1.txt")); string(b) != "Cadastro > Salva cliente\r\nEmite nota (ICMS)\r\n" {
		t.Fatalf("%q", b)
	}
}

// The end of an output kept for an error starts at a whole character: a cut in the middle of one
// would leave invalid UTF-8 in the error, the events and the panel.
func TestTailNeverCutsACharacter(t *testing.T) {
	s := strings.Repeat("ação ", 400)
	for n := 1; n < 40; n++ {
		if got := tail(s, n); !utf8.ValidString(got) || len(got) > n {
			t.Fatalf("%d: %q", n, got)
		}
	}
	// A buffer kept by bytes may start in the middle of a character.
	if got := tail(s[1:], 3000); !utf8.ValidString(got) {
		t.Fatalf("%q", got[:10])
	}
	if got := tail("curto", 3000); got != "curto" {
		t.Fatal(got)
	}
	st := NewStream(nil, nil)
	st.Write([]byte(strings.Repeat("é", 5000)))
	st.Close()
	if got := st.Tail(3001); !utf8.ValidString(got) {
		t.Fatal("stream tail")
	}
}

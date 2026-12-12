package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// Waived cases (decision 41, phase 0): the test cases a human waived in the demand by ignoring a
// preexisting problem reach the gate of their check, one per line, and the tools of the platform
// (navegar, robo) leave them out of the run, so a waived case neither fails again nor spends the
// time of the gate. A container receives PRAXIS_WAIVED_CASES; cmd cannot hold a line break in a
// variable, so a VM receives the cases in a file named by PRAXIS_WAIVED_CASES_FILE.

type waivedKey struct{}

// WithWaivedCases attaches the waived cases of each check (core.WaivedCases) to the context of the
// gates; Check of the executors reads them, so the Executor contract stays the same.
func WithWaivedCases(ctx context.Context, cases map[string][]string) context.Context {
	return context.WithValue(ctx, waivedKey{}, cases)
}

// WaivedCasesFrom returns the waived cases of a check, or nil.
func WaivedCasesFrom(ctx context.Context, check string) []string {
	cases, _ := ctx.Value(waivedKey{}).(map[string][]string)
	return cases[check]
}

// waivedEnv is the variable of a container gate with its waived cases; empty when there is none.
func waivedEnv(cases []string) []string {
	if len(cases) == 0 {
		return nil
	}
	return []string{"PRAXIS_WAIVED_CASES=" + strings.Join(cases, "\n")}
}

// waivedCmd is the command file of a gate in a VM: without waived cases, the command as it is; with
// them, the cases go to name in dir (UTF-8, one per line) and the command starts by naming the file.
func waivedCmd(command string, cases []string, dir, name string) ([]byte, error) {
	if len(cases) == 0 {
		return cmdFile(command), nil
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Join(cases, "\r\n")+"\r\n"), 0600); err != nil {
		return nil, err
	}
	return cmdFile(`set "PRAXIS_WAIVED_CASES_FILE=%S%\` + name + `"` + "\n" + command), nil
}

package core

import (
	"strings"
	"testing"
)

// The check of the environment of a product is optional: a command and its time, with a time
// by default and limits; without the command there is no time.
func TestEnvironmentCheckOfTheRegistration(t *testing.T) {
	base := Product{Name: "P", RepoURL: "https://git.exemplo.test/r.git", BaseBranch: "main", TargetBranch: "main", Provider: "github", Repository: "o/r", Checks: []Check{{Name: "build", Kind: "build", Command: "make"}}}
	p := base
	if err := ValidateProduct(&p); err != nil || p.EnvironmentCheck != "" || p.EnvironmentCheckSeconds != 0 {
		t.Fatal(err, p.EnvironmentCheck, p.EnvironmentCheckSeconds)
	}
	p = base
	p.EnvironmentCheck = "  conferir-base --rapido \n"
	if err := ValidateProduct(&p); err != nil || p.EnvironmentCheck != "conferir-base --rapido" || p.EnvironmentCheckSeconds != DefaultEnvironmentCheckSeconds {
		t.Fatal(err, p.EnvironmentCheck, p.EnvironmentCheckSeconds)
	}
	p.EnvironmentCheckSeconds = 45
	if err := ValidateProduct(&p); err != nil || p.EnvironmentCheckSeconds != 45 {
		t.Fatal(err, p.EnvironmentCheckSeconds)
	}
	// A time without a command is dropped.
	p = base
	p.EnvironmentCheckSeconds = 45
	if err := ValidateProduct(&p); err != nil || p.EnvironmentCheckSeconds != 0 {
		t.Fatal(err, p.EnvironmentCheckSeconds)
	}
	for _, seconds := range []int{-1, 4, MaxEnvironmentCheckSeconds + 1} {
		p = base
		p.EnvironmentCheck, p.EnvironmentCheckSeconds = "conferir-base", seconds
		if err := ValidateProduct(&p); err == nil || !strings.Contains(err.Error(), "tempo da conferência do ambiente") {
			t.Fatal(seconds, err)
		}
	}
	p = base
	p.EnvironmentCheck = strings.Repeat("x", MaxSetupCommand+1)
	if err := ValidateProduct(&p); err == nil || !strings.Contains(err.Error(), "comando de conferência do ambiente") {
		t.Fatal(err)
	}
}

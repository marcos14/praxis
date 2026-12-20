package core

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ConfigDir is the product's configuration folder in its own repository. It holds what
// guides the agents (instructions, skills, description of the test environment), versioned
// and reviewed with the code. What enforces (gates, test patterns, limits) and what is
// secret (values of the test environment) stays on the platform.
const ConfigDir = ".praxis"

// ConfigInputDir is the folder of the stage input with the copy of ConfigDir that the
// stage follows: /input/configuracao in containers, C:\w\input\configuracao in Windows VMs.
const ConfigInputDir = "configuracao"

// Guidance records where the repository guidance of a run came from.
type Guidance struct {
	Commit string `json:"commit"`
	// Target is true when the guidance came from the demand's target branch commit
	// (testing and review), never from the candidate under validation.
	Target   bool     `json:"target"`
	Found    bool     `json:"found"` // the commit has a ConfigDir folder
	Files    int      `json:"files"`
	Skills   []string `json:"skills,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// Limits of the test environment of a product.
const (
	MaxTestEnvVars  = 50
	MaxTestEnvValue = 4096
)

// MaxSetupCommand limits the setup command of a Windows product, in bytes.
const MaxSetupCommand = 8192

// The time of the check of the environment of a product (Product.EnvironmentCheck), in seconds:
// the one of a product that registered none, and the longest one it may register.
const (
	DefaultEnvironmentCheckSeconds = 120
	MaxEnvironmentCheckSeconds     = 900
)

var envName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,63}$`)

// reservedEnv are names the platform, the harnesses, the operating system or the VM job
// script (S, RC, ARC) rely on: a product variable must never replace them.
var reservedEnv = map[string]bool{"PATH": true, "PATHEXT": true, "HOME": true, "USER": true, "USERNAME": true, "USERPROFILE": true, "APPDATA": true, "LOCALAPPDATA": true, "PROGRAMDATA": true, "PROGRAMFILES": true, "SYSTEMROOT": true, "SYSTEMDRIVE": true, "WINDIR": true, "COMSPEC": true, "TEMP": true, "TMP": true, "TMPDIR": true, "PWD": true, "SHELL": true, "LANG": true, "CI": true, "DISABLE_AUTOUPDATER": true, "SSL_CERT_FILE": true, "HTTP_PROXY": true, "HTTPS_PROXY": true, "NO_PROXY": true, "PSMODULEPATH": true, "PYTHONPATH": true, "PYTHONHOME": true, "GOROOT": true, "GOPATH": true, "GOFLAGS": true, "GOCACHE": true, "GOMODCACHE": true, "GOPROXY": true, "S": true, "RC": true, "ARC": true}

var reservedEnvPrefixes = []string{"PRAXIS_", "CLAUDE", "ANTHROPIC_", "OPENAI_", "CODEX_", "GIT_", "NODE_", "NPM_", "DOCKER_", "PLAYWRIGHT_", "LD_"}

// ValidateTestEnv checks the name and value of one test environment variable.
func ValidateTestEnv(name, value string) error {
	if !envName.MatchString(name) {
		return fmt.Errorf("nome de variável inválido: %q (use letras maiúsculas, números e _, começando por letra ou _)", name)
	}
	if reservedEnv[name] {
		return fmt.Errorf("a variável %s é reservada pela plataforma ou pelo sistema", name)
	}
	for _, prefix := range reservedEnvPrefixes {
		if strings.HasPrefix(name, prefix) {
			return fmt.Errorf("variáveis começando com %s são reservadas pela plataforma", prefix)
		}
	}
	if value == "" {
		return fmt.Errorf("informe o valor da variável %s", name)
	}
	if len(value) > MaxTestEnvValue {
		return fmt.Errorf("o valor da variável %s excede %d bytes", name, MaxTestEnvValue)
	}
	if strings.ContainsAny(value, "\x00\r\n") {
		return errors.New("o valor da variável " + name + " não pode ter quebra de linha")
	}
	return nil
}

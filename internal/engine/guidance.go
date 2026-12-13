package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/repoconfig"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"path/filepath"
	"strings"
)

// guidance reads the repository guidance the current stage follows, from Git (never from a
// workspace): the candidate snapshot for analysis and development, the target branch commit
// for testing and review (repoconfig.Source).
func (e *Engine) guidance(ctx context.Context, d *core.Demand) (*repoconfig.Config, error) {
	sha, target := repoconfig.Source(*d, d.Stage)
	c, err := repoconfig.Read(ctx, d.Workspace, sha, target)
	if err != nil {
		return nil, err
	}
	message := "Orientação do repositório: sem pasta " + core.ConfigDir + " no commit " + short(sha)
	if c.Found {
		message = fmt.Sprintf("Orientação do repositório: %s do commit %s, %d arquivo(s), %d skill(s)", core.ConfigDir, short(sha), len(c.Files), len(c.Skills))
	}
	if target {
		message += " (branch de destino)"
	}
	if len(c.Warnings) > 0 {
		message += "; avisos: " + strings.Join(c.Warnings, "; ")
	}
	e.Store.Event(d.ID, "guidance", string(d.Stage)+" · "+message+".")
	return c, nil
}

// testEnv returns the product's test environment. It comes from the current product
// registration, not from the demand's snapshot: like the Git credential, a secret can be
// rotated (or a variable added) without recreating demands.
func (e *Engine) testEnv(d *core.Demand) (runner.TestEnv, error) {
	id := d.Product.TestEnvID
	var current core.Product
	if e.Store.Get("product", d.ProductID, &current) == nil {
		id = current.TestEnvID
	}
	if id == "" {
		return nil, nil
	}
	raw, err := e.Vault.Get(id)
	if err != nil {
		return nil, errors.New("ambiente de teste do produto indisponível no cofre")
	}
	env := runner.TestEnv{}
	if err = json.Unmarshal([]byte(raw), &env); err != nil {
		return nil, errors.New("ambiente de teste do produto corrompido no cofre")
	}
	return env, nil
}

// envInPatch refuses a delivery that carries a value of the test environment. Values
// shorter than 8 characters are not checked: they would match ordinary code.
func envInPatch(patch []byte, env runner.TestEnv) error {
	for _, name := range env.Names() {
		if len(env[name]) >= 8 && bytes.Contains(patch, []byte(env[name])) {
			return fmt.Errorf("a entrega contém o valor da variável %s do ambiente de teste; alteração recusada", name)
		}
	}
	return nil
}

// redactGate masks the test environment in the gate output (including the evidence summary
// appended by keepEvidence) and in its evidence files.
func redactGate(cr *core.CheckResult, output string, env runner.TestEnv) error {
	cr.Output = security.Redact(cr.Output, env.Values()...)
	files := make([]string, 0, len(cr.Artifacts))
	for _, file := range cr.Artifacts {
		// The case manifest has already been decoded, validated and masked field
		// by field. Byte replacements would corrupt IDs/durations/JSON structure.
		if cr.CaseResults != nil && (filepath.Base(file) == runner.CaseManifest || filepath.Base(file) == runner.CaseNormalized) {
			continue
		}
		files = append(files, file)
	}
	if err := runner.RedactFiles(output, files, env.Values()); err != nil {
		cr.Output += "\nEvidências da verificação não mascaradas: " + err.Error()
		return err
	}
	return nil
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	if sha == "" {
		return "(desconhecido)"
	}
	return sha
}

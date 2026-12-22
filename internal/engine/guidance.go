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
	p := d.Product
	var current core.Product
	if e.Store.Get("product", d.ProductID, &current) == nil {
		p = current
	}
	env, _, err := e.profileEnvironment(p, d.DatabaseSelection)
	return env, err
}

func (e *Engine) envFromProduct(p core.Product) (runner.TestEnv, error) {
	id := p.TestEnvID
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

type reservedEnvironmentKey struct{}
type reservedEnvironment struct {
	env      runner.TestEnv
	err      error
	revision string
	binding  core.InputBinding
	profiles []core.DatabaseProfile
	// check is the command that checks the environment of the product, as registered when the
	// stage started (environment.go), with its time in seconds; empty for none.
	check        string
	checkSeconds int
	// privacy is the privacy section of the product as registered when the stage started (decision
	// 109): the prompt and the tools of the harness follow it; the evaluation of the report reads the
	// registration again, as it does the catalog.
	privacy core.Privacy
}

// Called under the scheduler lock shared with registration and vault updates.
// Values remain private in memory until this execution finishes.
func (e *Engine) captureEnvironment(ctx context.Context, p core.Product) context.Context {
	env, err := e.envFromProduct(p)
	return context.WithValue(ctx, reservedEnvironmentKey{}, reservedEnvironment{env: env, err: err, revision: p.TestEnvironmentRevision})
}

func (e *Engine) executionEnvironment(ctx context.Context, d *core.Demand) (runner.TestEnv, error) {
	if frozen, ok := ctx.Value(reservedEnvironmentKey{}).(reservedEnvironment); ok {
		return frozen.env, frozen.err
	}
	return e.testEnv(d)
}

func (e *Engine) WithProductRegistration(fn func() error, productID ...string) error {
	if len(productID) > 0 && productID[0] != "" {
		barrier := e.decisionBarrier(productID[0])
		if !barrier.TryLock() {
			return ErrDecisionPublicationBusy
		}
		defer barrier.Unlock()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return fn()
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

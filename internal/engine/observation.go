package engine

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
)

// healthConfiguration excludes credentials, names, prose and candidate code.
// TestEnv and shared resources are public declarations, not proof of equivalence.
func healthConfiguration(p core.Product) string {
	configuration := []any{p.ID, p.RepoURL, p.BaseBranch, p.TargetBranch, p.Platform, p.RunnerImage, p.VMImage, p.SetupCommand, p.Checks, p.Health, p.TestEnv, p.TestEnvironmentRevision, p.SharedResources, p.Sources}
	if len(p.DatabaseProfiles) != 0 {
		configuration = append(configuration, "database-profiles-v1", core.DatabaseCatalogIdentity(p.DatabaseProfiles))
	}
	b, _ := json.Marshal(configuration)
	if security.Redact(string(b)) != string(b) {
		return ""
	}
	return core.CaseDigest(string(b))
}

func mutableObservation(p core.Product) string {
	if p.Health == nil || !p.Health.Hermetic {
		return "ambiente não declarado hermético; estado externo não comprovado"
	}
	policy := *p.Health
	policy.Enabled = true
	if core.ValidateHealth(&policy) != nil {
		return "declaração de ambiente e limites de observação incompletos"
	}
	if len(p.TestEnv) > 0 || p.TestEnvID != "" {
		return "ambiente do cofre mutável; rotação e equivalência não comprovadas"
	}
	if len(p.DatabaseProfiles) > 0 {
		return "catálogo de bases autorizadas mutável; equivalência não comprovada"
	}
	if len(p.SharedResources) > 0 {
		return "recurso compartilhado mutável; equivalência de estado não comprovada"
	}
	for _, s := range p.Sources {
		if s.Use == "build" {
			return "fonte de compilação externa ao snapshot; equivalência não comprovada"
		}
	}
	return ""
}

func (e *Engine) observeEnvironment(ctx context.Context, d core.Demand, sha, source string) (context.Context, *core.ObservationEnvironment) {
	o := &core.ObservationEnvironment{Version: core.ObservationContract, CommitSHA: sha, ObservedAt: core.Now(), Configuration: healthConfiguration(d.Product)}
	o.EnvironmentRevision = d.Product.TestEnvironmentRevision
	if frozen, ok := ctx.Value(reservedEnvironmentKey{}).(reservedEnvironment); ok {
		o.EnvironmentRevision = frozen.revision
		binding := frozen.binding
		o.InputBinding = &binding
	}
	if o.Configuration == "" {
		o.Reason = "configuração contém conteúdo reservado; identidade indisponível"
		return ctx, o
	}
	if d.Product.Health != nil {
		o.EnvironmentVersion = d.Product.Health.EnvironmentVersion
	}
	o.Reason = mutableObservation(d.Product)
	if d.DatabaseSelection != nil || len(d.Supplements) > 0 {
		o.Reason = "base ou material específico da demanda; equivalência externa não comprovada"
	}
	var current core.Product
	if e.Store.Get("product", d.ProductID, &current) != nil || healthConfiguration(current) != o.Configuration || current.TestEnvID != "" {
		o.Reason = "cadastro ou ambiente atual difere da configuração congelada"
	}
	if len(runner.TestEnvFrom(ctx)) > 0 || len(runner.BuildSourcesFrom(ctx)) > 0 {
		o.Reason = "entradas externas mutáveis impedem comparação"
	}
	x, ok := e.Runner.(runner.ObservationExecutor)
	if !ok {
		o.Reason = "executor sem identidade observável de ambiente"
		return ctx, o
	}
	bound, runtime, image, err := x.PrepareObservation(ctx, d, o.Reason == "")
	if err != nil || runtime == "" || image == "" {
		o.Reason = "identidade real da imagem ou do ambiente indisponível"
		return ctx, o
	}
	o.Runtime, o.Image = runtime, image
	files := map[string]string{}
	digest := caseSourceDigest(ctx, source, sha)
	if d.Product.Health != nil {
		for _, f := range d.Product.Health.ContextFiles {
			value := digest(f)
			if value == "" {
				o.Reason = "configuração ou fixture administrada ausente, excessiva ou ilegível no commit observado"
				break
			}
			files[f] = value
		}
	}
	if len(files) == 0 {
		o.Reason = "configuração e fixtures versionadas não identificadas"
	}
	o.Sources = core.CaseDigest(files)
	b, _ := json.Marshal([]any{core.ObservationContract, o.Runtime, o.Image, o.Configuration, o.EnvironmentVersion, o.Sources})
	if security.Redact(string(b)) != string(b) || strings.TrimSpace(o.EnvironmentVersion) == "" {
		o.Reason = "identidade pública incompleta ou contém conteúdo reservado"
	}
	if o.Reason == "" {
		o.Comparable = true
		o.Identity = core.CaseDigest(string(b))
	}
	return bound, o
}

func (e *Engine) HealthCapability(p core.Product) string {
	if why := core.BaselineCapability(p); why != "" {
		return why
	}
	if _, ok := e.Runner.(runner.ObservationExecutor); !ok {
		return "executor sem identidade observável de ambiente"
	}
	return ""
}

func (e *Engine) validateObservation(p core.Product, o *core.ObservationEnvironment) {
	if o == nil || !o.Comparable {
		return
	}
	var current core.Product
	if e.Store.Get("product", p.ID, &current) != nil || healthConfiguration(current) != o.Configuration {
		o.Comparable = false
		o.Reason = "cadastro ou revisão pública do ambiente mudou durante a observação; comparação obsoleta"
	}
}

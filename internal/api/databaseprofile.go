package api

import (
	"errors"
	"net/http"
	"reflect"
	"sort"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
)

// Each profile uses the same atomic write-only environment rules as the default
// environment. Omission keeps the catalog; an explicit empty list removes it.
func (s *Server) prepareDatabaseProfiles(p *core.Product, old core.Product, values map[string]map[string]string) (map[string]string, int, error) {
	if p.DatabaseProfiles == nil {
		p.DatabaseProfiles = core.PublicDatabaseProfiles(old.DatabaseProfiles)
	}
	if err := core.ValidateDatabaseProfiles(p.DatabaseProfiles); err != nil {
		return nil, http.StatusBadRequest, err
	}
	previous := map[string]core.DatabaseProfile{}
	for _, profile := range old.DatabaseProfiles {
		previous[profile.ID] = profile
	}
	writes := map[string]string{}
	seen := map[string]bool{}
	for i := range p.DatabaseProfiles {
		profile := &p.DatabaseProfiles[i]
		prior := previous[profile.ID]
		if profile.EnvID != "" {
			return nil, http.StatusBadRequest, errors.New("referência do cofre da base é interna ao controlador")
		}
		if profile.Revision != "" && profile.Revision != prior.Revision {
			return nil, http.StatusConflict, errors.New("a revisão da base mudou; atualize o cadastro antes de salvar")
		}
		if security.Redact(core.JSON([]any{profile.ID, profile.Name, profile.Aliases})) != core.JSON([]any{profile.ID, profile.Name, profile.Aliases}) {
			return nil, http.StatusBadRequest, errors.New("identificadores públicos da base não podem conter segredos")
		}
		env := core.Product{TestEnv: profile.Env}
		priorEnv := core.Product{TestEnv: prior.Env, TestEnvID: prior.EnvID, TestEnvironmentRevision: prior.Revision}
		changes, status, err := s.prepareTestEnv(&env, priorEnv, values[profile.ID])
		if err != nil {
			return nil, status, err
		}
		profile.Env, profile.EnvID, profile.Revision = env.TestEnv, env.TestEnvID, prior.Revision
		// Stable ordering avoids invalidation just because the form reordered rows.
		sort.Strings(profile.Aliases)
		if len(profile.Aliases) == 0 {
			profile.Aliases = nil
		}
		// The default mark is not part of the environment: toggling it keeps the revision,
		// so a demand running on this profile keeps its binding.
		before, after := core.DatabaseCatalogIdentity([]core.DatabaseProfile{prior})[0], core.DatabaseCatalogIdentity([]core.DatabaseProfile{*profile})[0]
		if prior.ID == "" || len(changes) != 0 || !reflect.DeepEqual(before, after) {
			profile.Revision = core.ID()
		}
		for key, value := range changes {
			writes[key] = value
		}
		seen[profile.ID] = true
	}
	for id := range values {
		if !seen[id] {
			return nil, http.StatusBadRequest, errors.New("valores enviados para uma base que não está no catálogo")
		}
	}
	// Erase removed profiles' values in the same transaction. Demand snapshots may
	// retain a reference for audit; deletion must never leave usable credentials.
	for _, prior := range old.DatabaseProfiles {
		if !seen[prior.ID] && prior.EnvID != "" {
			writes[prior.EnvID] = "{}"
		}
	}
	sort.Slice(p.DatabaseProfiles, func(i, j int) bool { return p.DatabaseProfiles[i].ID < p.DatabaseProfiles[j].ID })
	if core.JSON(core.DatabaseCatalogIdentity(p.DatabaseProfiles)) != core.JSON(core.DatabaseCatalogIdentity(old.DatabaseProfiles)) && (len(p.DatabaseProfiles) != 0 || len(old.DatabaseProfiles) != 0) {
		// The catalog's removal must not resurrect pre-catalog observations (ABA).
		// This rotates only the public revision, never the default environment values.
		p.TestEnvironmentRevision = core.ID()
	}
	return writes, 0, nil
}

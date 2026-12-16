package core

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const MaxDatabaseProfiles = 32
const MaxDatabaseAliases = 20

// DatabaseProfile identifies an authorized database without publishing its
// address or credentials. EnvID is controller storage only; public copies omit it.
type DatabaseProfile struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Aliases  []string `json:"aliases"`
	Env      []string `json:"env"`
	EnvID    string   `json:"env_id,omitempty"`
	Revision string   `json:"revision,omitempty"`
	// Default is the product's database for a request that names none of the catalog.
	// It is a preference, not part of the environment: it never rotates a revision.
	Default bool `json:"default,omitempty"`
}

var databaseProfileID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
var databaseAlias = regexp.MustCompile(`(?i)^[a-z0-9][a-z0-9_-]{0,119}(\.fdb)?$`)

// NormalizeDatabaseAlias recognizes only a public identifier, never a path,
// endpoint, connection string or substring. The optional .FDB suffix is neutral.
func NormalizeDatabaseAlias(name string) (string, error) {
	if !databaseAlias.MatchString(name) {
		return "", errors.New("nome ou apelido da base inválido: use somente letras, números, hífen e sublinhado, com extensão .FDB opcional; nunca endereço ou segredo")
	}
	return strings.TrimSuffix(strings.ToLower(name), ".fdb"), nil
}

// ValidateDatabaseProfiles checks the complete catalog, including ambiguity
// between names and aliases in the same profile. Values are checked at the API.
func ValidateDatabaseProfiles(profiles []DatabaseProfile) error {
	if len(profiles) > MaxDatabaseProfiles {
		return fmt.Errorf("cadastre no máximo %d bases autorizadas", MaxDatabaseProfiles)
	}
	ids, aliases := map[string]bool{}, map[string]bool{}
	defaults := 0
	for _, p := range profiles {
		if p.Default {
			if defaults++; defaults > 1 {
				return errors.New("marque no máximo uma base padrão por produto")
			}
		}
		if !databaseProfileID.MatchString(p.ID) || ids[p.ID] {
			return errors.New("identificador de base inválido ou repetido: use 1 a 64 letras minúsculas, números e hífen")
		}
		ids[p.ID] = true
		if len(p.Aliases) > MaxDatabaseAliases {
			return fmt.Errorf("cadastre no máximo %d apelidos por base", MaxDatabaseAliases)
		}
		for _, name := range append([]string{p.Name}, p.Aliases...) {
			key, err := NormalizeDatabaseAlias(name)
			if err != nil {
				return err
			}
			if aliases[key] {
				return errors.New("nome ou apelido de base repetido ou ambíguo; maiúsculas e a extensão .FDB não diferenciam bases")
			}
			aliases[key] = true
		}
		if len(p.Env) > MaxTestEnvVars {
			return fmt.Errorf("cadastre no máximo %d variáveis por base", MaxTestEnvVars)
		}
		names := map[string]bool{}
		for _, name := range p.Env {
			if names[name] {
				return errors.New("variável repetida no ambiente da base")
			}
			if err := ValidateTestEnv(name, "validation"); err != nil {
				return err
			}
			names[name] = true
		}
	}
	return nil
}

// DatabaseProfileForAlias fails closed even if a malformed stored catalog is
// ambiguous. It never authorizes an endpoint supplied in a demand.
func (p Product) DatabaseProfileForAlias(name string) (DatabaseProfile, bool) {
	key, err := NormalizeDatabaseAlias(name)
	if err != nil || ValidateDatabaseProfiles(p.DatabaseProfiles) != nil {
		return DatabaseProfile{}, false
	}
	for _, profile := range p.DatabaseProfiles {
		for _, candidate := range append([]string{profile.Name}, profile.Aliases...) {
			if normalized, _ := NormalizeDatabaseAlias(candidate); normalized == key {
				return profile, true
			}
		}
	}
	return DatabaseProfile{}, false
}

// PublicDatabaseProfiles returns a detached copy safe for API, dossiers and
// configuration fingerprints. Revisions are random, never hashes of values.
func PublicDatabaseProfiles(profiles []DatabaseProfile) []DatabaseProfile {
	out := slices.Clone(profiles)
	for i := range out {
		out[i].EnvID = ""
		out[i].Aliases = slices.Clone(out[i].Aliases)
		out[i].Env = slices.Clone(out[i].Env)
	}
	return out
}

// DatabaseCatalogIdentity is the public catalog without the default mark: what an
// environment, a binding or an observation depends on. Marking another default changes
// only which database a new demand starts with.
func DatabaseCatalogIdentity(profiles []DatabaseProfile) []DatabaseProfile {
	out := PublicDatabaseProfiles(profiles)
	for i := range out {
		out[i].Default = false
	}
	return out
}

// DefaultDatabaseProfile is the profile marked as the product's default, if any.
func (p Product) DefaultDatabaseProfile() (DatabaseProfile, bool) {
	for _, profile := range p.DatabaseProfiles {
		if profile.Default {
			return profile, true
		}
	}
	return DatabaseProfile{}, false
}

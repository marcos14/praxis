package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"maps"
	"net/http"
	"sort"
)

// prepareTestEnv validates an edit of the product's test environment for atomic storage in
// the vault (one JSON object under p.TestEnvID). p.TestEnv is the complete list of names
// the client wants; nil keeps the current set (older clients and API scripts do not send
// it), plus the names in values. values holds new or replaced values only: a listed name
// without a value keeps its current one. Values are never returned.
func (s *Server) prepareTestEnv(p *core.Product, old core.Product, values map[string]string) (map[string]string, int, error) {
	current := map[string]string{}
	if old.TestEnvID != "" {
		raw, err := s.Vault.Get(old.TestEnvID)
		if err == nil {
			err = json.Unmarshal([]byte(raw), &current)
		}
		if err != nil {
			return nil, http.StatusInternalServerError, errors.New("ambiente de teste do produto ilegível no cofre")
		}
	}
	names := p.TestEnv
	if names == nil {
		for name := range current {
			names = append(names, name)
		}
		for name := range values {
			if _, ok := current[name]; !ok {
				names = append(names, name)
			}
		}
	}
	if len(names) > core.MaxTestEnvVars {
		return nil, http.StatusBadRequest, fmt.Errorf("cadastre no máximo %d variáveis de ambiente de teste", core.MaxTestEnvVars)
	}
	next := map[string]string{}
	for _, name := range names {
		if _, dup := next[name]; dup {
			return nil, http.StatusBadRequest, fmt.Errorf("variável repetida: %s", name)
		}
		value, ok := values[name]
		if !ok || value == "" {
			value = current[name]
		}
		if err := core.ValidateTestEnv(name, value); err != nil {
			return nil, http.StatusBadRequest, err
		}
		next[name] = value
	}
	for name := range values {
		if _, ok := next[name]; !ok {
			return nil, http.StatusBadRequest, fmt.Errorf("valor enviado para a variável %s, que não está na lista", name)
		}
	}
	p.TestEnvID = old.TestEnvID
	p.TestEnvironmentRevision = old.TestEnvironmentRevision
	p.TestEnv = make([]string, 0, len(next))
	for name := range next {
		p.TestEnv = append(p.TestEnv, name)
	}
	sort.Strings(p.TestEnv)
	if maps.Equal(current, next) {
		return nil, 0, nil
	}
	// The revision and encrypted values are committed with the complete product.
	// A random public identifier invalidates observations without hashing a secret.
	p.TestEnvironmentRevision = core.ID()
	if p.TestEnvID == "" {
		p.TestEnvID = core.ID()
	}
	return map[string]string{p.TestEnvID: core.JSON(next)}, 0, nil
}

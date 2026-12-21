package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
)

// The environments of data of the demands (decision 101, engine/demandenv.go): the registration of a
// product, the list of the resources page and the removal by a person.

// keepDemandEnv keeps the registration of the environment of the demands that a save does not carry (a
// client of before); remove takes it away. The identifier of the values in the vault is never the
// client's.
func keepDemandEnv(p *core.Product, old core.Product, remove bool) {
	switch {
	case remove:
		p.DemandEnvironment = nil
	case p.DemandEnvironment == nil && old.DemandEnvironment != nil:
		spec := *old.DemandEnvironment
		p.DemandEnvironment = &spec
	}
	if p.DemandEnvironment != nil {
		p.DemandEnvironment.ServiceEnvID = ""
		if old.DemandEnvironment != nil {
			p.DemandEnvironment.ServiceEnvID = old.DemandEnvironment.ServiceEnvID
		}
	}
}

// prepareServiceEnv validates the values of the variables of the service as prepareTestEnv does the
// ones of the test environment: ServiceEnv is the whole list of names; values, the new or replaced
// ones; a name without a value keeps its value. Values are never returned.
func (s *Server) prepareServiceEnv(p *core.Product, old core.Product, values map[string]string) (map[string]string, int, error) {
	spec := p.DemandEnvironment
	if spec == nil {
		if len(values) > 0 {
			return nil, http.StatusBadRequest, errors.New("valores enviados para o serviço do ambiente por demanda, que não está cadastrado")
		}
		return nil, 0, nil
	}
	current := map[string]string{}
	if spec.ServiceEnvID != "" {
		raw, err := s.Vault.Get(spec.ServiceEnvID)
		if err == nil {
			err = json.Unmarshal([]byte(raw), &current)
		}
		if err != nil {
			return nil, http.StatusInternalServerError, errors.New("variáveis do serviço do ambiente por demanda ilegíveis no cofre")
		}
	}
	next := map[string]string{}
	for _, name := range spec.ServiceEnv {
		if _, dup := next[name]; dup {
			return nil, http.StatusBadRequest, fmt.Errorf("ambiente por demanda: variável do serviço repetida: %s", name)
		}
		value, ok := values[name]
		if !ok || value == "" {
			value = current[name]
		}
		if err := core.ValidateTestEnv(name, value); err != nil {
			return nil, http.StatusBadRequest, errors.New("ambiente por demanda, variável do serviço: " + err.Error())
		}
		next[name] = value
	}
	for name := range values {
		if _, ok := next[name]; !ok {
			return nil, http.StatusBadRequest, fmt.Errorf("ambiente por demanda: valor enviado para a variável %s, que não está na lista do serviço", name)
		}
	}
	if len(spec.ServiceEnv) == 0 {
		spec.ServiceEnv = nil
	}
	if maps.Equal(current, next) {
		return nil, 0, nil
	}
	if len(next) == 0 {
		spec.ServiceEnvID = ""
		return nil, 0, nil
	}
	if spec.ServiceEnvID == "" {
		spec.ServiceEnvID = core.ID()
	}
	return map[string]string{spec.ServiceEnvID: core.JSON(next)}, 0, nil
}

// environments is the list of the environments of the demands, the disk against the ceiling and the
// demands that wait for it.
func (s *Server) environments(w http.ResponseWriter, r *http.Request) {
	report, err := s.Engine.Environments()
	if err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, 200, report)
}

// removeEnvironment removes the environment of a demand that is not running; its next stage gets a new
// one from the reference.
func (s *Server) removeEnvironment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var d core.Demand
	if err := s.Store.Get("demand", id, &d); err != nil {
		problem(w, 404, errors.New("demanda não encontrada"))
		return
	}
	before, _ := s.Store.LastEventID(id)
	if err := s.Engine.RemoveEnv(r.Context(), id, who(r).Name); err != nil {
		problem(w, 409, err)
		return
	}
	s.Store.MarkEvents(id, before, []string{"environment_removed"}, who(r).Name, core.ViaScreen)
	report, err := s.Engine.Environments()
	if err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, 200, report)
}

// repairEnvironment restarts or restores (decision 102) the environment of a demand whose stage is not
// running. It answers at once (202) with the environment in repair; the events say how it ended.
func (s *Server) repairEnvironment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var d core.Demand
	if err := s.Store.Get("demand", id, &d); err != nil {
		problem(w, 404, errors.New("demanda não encontrada"))
		return
	}
	var err error
	if strings.HasSuffix(r.URL.Path, "/restore") {
		err = s.Engine.RestoreEnv(id, who(r).Name, core.ViaScreen)
	} else {
		err = s.Engine.RestartEnv(id, who(r).Name, core.ViaScreen)
	}
	if err != nil {
		problem(w, 409, err)
		return
	}
	report, err := s.Engine.Environments()
	if err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, 202, report)
}

// envReport is the view of the environments, empty without an engine.
func (s *Server) envReport() (engine.EnvReport, error) {
	if s.Engine == nil {
		return engine.EnvReport{Items: []engine.EnvItem{}, Waiting: []engine.EnvItem{}}, nil
	}
	return s.Engine.Environments()
}

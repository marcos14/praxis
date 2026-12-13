package api

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/store"
)

// The level of trust of the coordinator per product (core/trust.go, engine/trust.go; docs/COORDENADOR.md
// 9.7). Who has coordinator.manage changes the level of any product; the owner of a product and its
// backup, only of that product. The level and its ceilings change only here: a save of the product keeps
// them (saveProduct).

// trustRights are the products whose level of trust the person of the request changes: every one
// (manage) or the ones they answer for (owner or backup).
type trustRights struct {
	manage bool
	owned  []string
}

func (s *Server) trustRightsOf(r *http.Request) trustRights {
	rights := trustRights{manage: who(r).Can(core.PermCoordinator)}
	if user := ownerOf(r); user != "" {
		products, _ := store.List[core.Product](s.Store, "product")
		for _, p := range products {
			if p.Owner == user || p.OwnerBackup == user {
				rights.owned = append(rights.owned, p.ID)
			}
		}
	}
	return rights
}

func (t trustRights) on(id string) bool { return t.manage || core.Contains(t.owned, id) }

// productLevel is the level of trust of product id in force (authorized when it cannot be read).
func (s *Server) productLevel(id string) string {
	var p core.Product
	if s.Store.Get("product", id, &p) != nil {
		return core.TrustAuthorized
	}
	return p.TrustLevel()
}

// trustOfView puts in the view of coordination c of d the level of trust of the product, the ceiling of
// full trust near or reached, and the simulation of full trust on the answer.
func (s *Server) trustOfView(v *coordinationView, c core.CoordinationDoc, d core.Demand) {
	var p core.Product
	if s.Store.Get("product", d.ProductID, &p) != nil {
		return
	}
	level := p.TrustLevel()
	v.TrustLevel, v.Trust = level, core.TrustNames[level]
	v.WouldAct = core.WouldActText(c.WouldAct)
	if level != core.TrustFull || s.Engine == nil {
		return
	}
	ceilings, n := p.Ceilings(), s.Engine.TrustCountersOf(d)
	switch _, reached, _ := ceilings.CeilingReached(n); {
	case reached != "":
		v.TrustCeiling = "Chegou ao " + reached + ". Só as saídas são possíveis."
	case ceilings.RouteCeiling(n) != "":
		v.TrustCeiling = "Chegou ao " + ceilings.RouteCeiling(n) + ". A troca de rota espera uma pessoa."
	default:
		if near := ceilings.CeilingNear(n); near != "" {
			v.TrustCeiling = core.Capitalize(near) + "."
		}
	}
}

// trustLevelView is a level as the screens offer it.
type trustLevelView struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Words string `json:"words"`
}

// trustProductView is one product on the screen of the levels.
type trustProductView struct {
	ID        string             `json:"id"`
	Name      string             `json:"name"`
	Level     string             `json:"level"`
	LevelName string             `json:"level_name"`
	SetBy     string             `json:"set_by,omitempty"`
	SetAt     string             `json:"set_at,omitempty"`
	SetText   string             `json:"set_text"`
	Previous  string             `json:"previous,omitempty"`
	Ceilings  core.TrustCeilings `json:"ceilings"`
	// SavedCeilings: the product saved its own ceilings (false: the defaults).
	SavedCeilings bool `json:"saved_ceilings"`
	// Today: the actions of the coordinator by itself and the changes of route today in the product.
	ActionsToday int    `json:"actions_today"`
	RoutesToday  int    `json:"routes_today"`
	TodayText    string `json:"today_text"`
	// The last 7 days: Acted, the actions by itself; Would, the answers where the coordinator did not
	// act and full trust would have; of those, Followed (the person did what was recommended), Differed
	// (did something else or declined) and Open (nobody decided yet).
	Acted    int    `json:"acted"`
	Would    int    `json:"would"`
	Followed int    `json:"followed"`
	Differed int    `json:"differed"`
	Open     int    `json:"open"`
	Week     string `json:"week"`
	Outcome  string `json:"outcome,omitempty"`
	// CanChange: this person may change the level and the ceilings.
	CanChange bool `json:"can_change"`
}

// fullDoes and fullNever say in words what full trust lets the coordinator do and what it never does,
// for the confirmation that turns it on.
var fullDoes = []string{
	"Toma sozinho as ações seguras da parada (retomar, aplicar os limites do cadastro, atualizar as fontes, pausar, perguntar a uma pessoa) quando a confiança do diagnóstico é pelo menos média.",
	"Toma sozinho as ações de julgamento (mais ciclos, orientar e retomar, decidir problemas preexistentes, provar, incluir uma fonte), a troca de rota e as saídas (encerrar sem conclusão, entregar com ressalva nos critérios não verificáveis) só com confiança alta.",
	"Não precisa de uma autorização por situação: os tetos do produto são o limite. As autorizações “Sempre” e “Uma vez” deixam de ser necessárias neste produto, e os limites próprios delas não se aplicam aqui.",
}

var fullNever = []string{
	"Nunca aprova proposta, aceita mudança de regra de negócio, cria ou dispensa demanda ligada, cancela, move o card nem reabre: essas decisões são sempre de uma pessoa.",
	"Nunca age com o coordenador fora do modo que age sozinho (“Parar as ações sozinho” desliga tudo), nem numa resposta do modelo sem a chave que deixa o modelo agir.",
	"Nunca passa por cima de uma autorização “Nunca” ou “Perguntar”.",
	"Nunca ignora um problema preexistente sem prova no commit de destino, nunca encerra sem as condições de desistência conferidas pelo controlador, nunca entrega com ressalva sem código próprio da demanda e nunca repete um caminho já tentado para a mesma causa.",
	"Com o teto de ciclos ou de horas alcançado, só as saídas; com o teto de ações (por demanda ou por dia), nada mais age sozinho e a recomendação espera uma pessoa.",
}

// coordinatorTrust: GET /coordinator/trust, the levels of the products the person may see: who
// manages, every product; the owner and the backup, theirs. 403 for anyone else.
func (s *Server) coordinatorTrust(w http.ResponseWriter, r *http.Request) {
	rights := s.trustRightsOf(r)
	if !rights.manage && len(rights.owned) == 0 {
		problem(w, 403, engine.ErrTrustForbidden)
		return
	}
	products, err := store.List[core.Product](s.Store, "product")
	if err != nil {
		problem(w, 500, err)
		return
	}
	since := time.Now().AddDate(0, 0, -7).UTC().Format(time.RFC3339Nano)
	coords, _ := s.Store.Coordinations("", core.CoordDone)
	demands := map[string]string{}
	productOf := func(id string) string {
		pid, ok := demands[id]
		if !ok {
			var d core.Demand
			if s.Store.Get("demand", id, &d) == nil {
				pid = d.ProductID
			}
			demands[id] = pid
		}
		return pid
	}
	type week struct{ would, followed, differed, open int }
	weeks := map[string]*week{}
	for _, c := range coords {
		if c.CreatedAt < since || c.WouldAct == nil || !c.WouldAct.Act {
			continue
		}
		pid := productOf(c.DemandID)
		k := weeks[pid]
		if k == nil {
			k = &week{}
			weeks[pid] = k
		}
		k.would++
		switch o := c.Outcome; {
		case o == nil:
			k.open++
		case o.Agreed != nil && *o.Agreed:
			k.followed++
		default:
			k.differed++
		}
	}
	out := []trustProductView{}
	for _, p := range products {
		if !rights.on(p.ID) {
			continue
		}
		level := p.TrustLevel()
		v := trustProductView{ID: p.ID, Name: p.Name, Level: level, LevelName: core.TrustNames[level], SetText: core.TrustSetText(p), Ceilings: p.Ceilings(),
			SavedCeilings: p.TrustCeilings != nil, CanChange: true}
		if p.Trust != nil {
			v.SetBy, v.SetAt, v.Previous = p.Trust.SetBy, p.Trust.SetAt, p.Trust.Previous
		}
		if s.Engine != nil {
			v.ActionsToday, v.RoutesToday = s.Engine.ProductUsesToday(p.ID)
			v.Acted, _ = s.Engine.ProductUsesSince(p.ID, since)
		}
		v.TodayText = fmt.Sprintf("Hoje: %d de %d ações do coordenador e %d de %d trocas de rota no produto.", v.ActionsToday, v.Ceilings.ActionsPerDay, v.RoutesToday, v.Ceilings.RoutesPerDay)
		if k := weeks[p.ID]; k != nil {
			v.Would, v.Followed, v.Differed, v.Open = k.would, k.followed, k.differed, k.open
		}
		v.Week = fmt.Sprintf("Nos últimos 7 dias, o coordenador agiu %d %s; em confiança plena teria agido %d %s.", v.Acted, times(v.Acted), v.Would, times(v.Would))
		if level == core.TrustFull {
			v.Week = fmt.Sprintf("Nos últimos 7 dias, o coordenador agiu %d %s neste produto.", v.Acted, times(v.Acted))
		}
		if v.Would > 0 {
			v.Outcome = fmt.Sprintf("Nessas %d, as pessoas seguiram a recomendação em %d, decidiram diferente em %d e %d ainda %s decisão.", v.Would, v.Followed, v.Differed, v.Open, map[bool]string{true: "espera", false: "esperam"}[v.Open == 1])
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	levels := []trustLevelView{}
	for _, k := range core.TrustLevels {
		levels = append(levels, trustLevelView{Key: k, Name: core.TrustNames[k], Words: core.TrustWords[k]})
	}
	respond(w, 200, map[string]any{"levels": levels, "bounds": core.TrustBounds, "defaults": core.DefaultTrustCeilings,
		"full_does": fullDoes, "full_never": fullNever, "manage": rights.manage, "products": out})
}

func times(n int) string {
	if n == 1 {
		return "vez"
	}
	return "vezes"
}

// saveTrust: PUT /products/{id}/trust {level, ceilings, confirm}, the level of trust of the product and,
// when sent, its ceilings. Turning full trust on asks confirm: the panel shows first what it lets the
// coordinator do, what it never does and the ceilings. 403 for who neither manages the coordinator nor
// answers for the product (checked before the product is looked up).
func (s *Server) saveTrust(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.trustRightsOf(r).on(id) {
		problem(w, 403, engine.ErrTrustForbidden)
		return
	}
	var in struct {
		Level    string              `json:"level"`
		Ceilings *core.TrustCeilings `json:"ceilings"`
		Confirm  bool                `json:"confirm"`
	}
	if !decode(w, r, &in) {
		return
	}
	s.productMu.Lock()
	defer s.productMu.Unlock()
	var p core.Product
	if s.Store.Get("product", id, &p) != nil {
		problem(w, 404, engine.ErrNoProduct)
		return
	}
	if in.Level == "" {
		in.Level = p.TrustLevel()
	}
	if in.Level == core.TrustFull && p.TrustLevel() != core.TrustFull && !in.Confirm {
		problem(w, 400, engine.ErrTrustConfirm)
		return
	}
	actor := who(r)
	saved, err := s.Engine.SetProductTrust(id, in.Level, in.Ceilings, actor.Name, ownerOf(r))
	switch {
	case errors.Is(err, engine.ErrNoProduct):
		problem(w, 404, err)
		return
	case err != nil:
		problem(w, 400, err)
		return
	}
	respond(w, 200, saved)
}

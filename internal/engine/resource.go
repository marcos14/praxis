package engine

import (
	"sort"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

// Shared resources (core/resource.go): the scheduler does not start a stage of development, testing
// or review (with its gates) whose product uses a resource already held by as many stages as its
// capacity, counting the stages of every product that declares the same name. The demand stays in
// the queue, in its place: the order of the queue (Before) decides who takes the resource when a
// stage ends, so priority and the order of the board still hold, and a demand that does not use the
// resource is never held by one that waits for it. Nothing is recorded in the demand but one event
// when the wait starts; the wait in words goes to the board (Waits).

// stageResources are the resources a stage of p holds (none outside development, testing and review).
func stageResources(p core.Product, s core.Stage) []string {
	if !core.UsesResources(s) {
		return nil
	}
	var keys []string
	for _, r := range p.SharedResources {
		keys = append(keys, core.ResourceKey(r.Name))
	}
	return keys
}

// resourceRound starts a round of the queue with the capacities of the registration of now, and
// records which queued demands wait for a shared resource before any of them starts: a demand the
// round never reaches (the installation is at its limit) still shows its wait. A demand that left the
// queue, or whose resource has room, waits no longer; the next wait records a new event. The caller
// holds mu.
func (e *Engine) resourceRound(queue []core.Demand) map[string]core.SharedResource {
	e.waits = map[string]string{}
	products, err := store.List[core.Product](e.Store, "product")
	if err != nil {
		return nil
	}
	capacities := core.ResourceCapacities(products)
	registered := map[string]core.Product{}
	for _, p := range products {
		registered[p.ID] = p
	}
	queued := map[string]bool{}
	for _, d := range queue {
		if _, running := e.active[d.ID]; running {
			continue
		}
		queued[d.ID] = true
		if p, ok := registered[d.ProductID]; ok && p.Enabled {
			e.resourceFull(d, stageResources(p, d.Stage), capacities)
		}
	}
	for id := range e.waitingFor {
		if !queued[id] || e.waits[id] == "" {
			delete(e.waitingFor, id)
		}
	}
	return capacities
}

// resourceFull reports whether one of the resources a stage of d would hold is at its capacity, and
// then records the wait: in words for the board and, when it starts, as an event. The caller holds mu.
func (e *Engine) resourceFull(d core.Demand, uses []string, capacities map[string]core.SharedResource) bool {
	for _, key := range uses {
		r, ok := capacities[key]
		if !ok {
			continue
		}
		inUse := 0
		for _, a := range e.active {
			if core.Contains(a.resources, key) {
				inUse++
			}
		}
		if inUse < r.Capacity {
			continue
		}
		wait := core.ResourceWait(r.Name, inUse)
		e.waits[d.ID] = wait
		if e.waitingFor[d.ID] != key {
			e.waitingFor[d.ID] = key
			e.Store.Event(d.ID, "waiting_resource", wait+". A etapa começa sozinha quando outra etapa liberar a base; a ordem da fila continua valendo.")
		}
		return true
	}
	delete(e.waits, d.ID)
	delete(e.waitingFor, d.ID)
	return false
}

// ResourceUse is a shared resource now: its capacity (the smallest declared), the stages that hold
// it and the demands that wait for it.
type ResourceUse struct {
	Name     string   `json:"name"`
	Capacity int      `json:"capacity"`
	InUse    int      `json:"in_use"`
	Waiting  int      `json:"waiting"`
	Products []string `json:"products"`
}

// Resources lists the shared resources of the registered products, by name.
func (e *Engine) Resources() []ResourceUse {
	products, _ := store.List[core.Product](e.Store, "product")
	capacities := core.ResourceCapacities(products)
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []ResourceUse{}
	for key, r := range capacities {
		u := ResourceUse{Name: r.Name, Capacity: r.Capacity, Products: []string{}}
		for _, a := range e.active {
			if core.Contains(a.resources, key) {
				u.InUse++
			}
		}
		for _, k := range e.waitingFor {
			if k == key {
				u.Waiting++
			}
		}
		for _, p := range products {
			for _, pr := range p.SharedResources {
				if core.ResourceKey(pr.Name) == key && !core.Contains(u.Products, p.Name) {
					u.Products = append(u.Products, p.Name)
				}
			}
		}
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return core.ResourceKey(out[i].Name) < core.ResourceKey(out[j].Name) })
	return out
}

// Waits are the demands that wait for a shared resource now, with the wait in words.
func (e *Engine) Waits() map[string]string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]string{}
	for id, w := range e.waits {
		out[id] = w
	}
	return out
}

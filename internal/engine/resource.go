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

// Reservations use both the frozen execution contract and the current registry.
// Removing or renaming a resource never releases a job already using it.
func reservedResources(frozen, current core.Product, stage core.Stage) []core.SharedResource {
	if !core.UsesResources(stage) {
		return nil
	}
	all := core.ResourceCapacities([]core.Product{frozen, current})
	keys := make([]string, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]core.SharedResource, 0, len(keys))
	for _, k := range keys {
		out = append(out, all[k])
	}
	return out
}

func resourceKeys(limits []core.SharedResource) []string {
	var out []string
	for _, r := range limits {
		out = append(out, core.ResourceKey(r.Name))
	}
	return out
}

func (e *Engine) resourceCapacities(products []core.Product) map[string]core.SharedResource {
	for _, a := range e.active {
		products = append(products, core.Product{SharedResources: a.resourceLimits})
	}
	return core.ResourceCapacities(products)
}

// productRoom is shared by ordinary stages and independent baseline jobs. Under mu.
func (e *Engine) productRoom(frozen, current core.Product, stage core.Stage) ([]core.SharedResource, bool) {
	if e.drain != nil || !current.Enabled || len(e.active) >= e.MaxConcurrent {
		return nil, false
	}
	count, vms := 0, 0
	for _, a := range e.active {
		if a.product == current.ID {
			count++
		}
		if a.windows {
			vms++
		}
	}
	if count >= current.MaxConcurrent || frozen.Windows() && vms >= e.MaxVMs {
		return nil, false
	}
	limits := reservedResources(frozen, current, stage)
	products, err := store.List[core.Product](e.Store, "product")
	if err != nil {
		return nil, false
	}
	products = append(products, core.Product{SharedResources: limits})
	capacities := e.resourceCapacities(products)
	for _, key := range resourceKeys(limits) {
		inUse := 0
		for _, a := range e.active {
			if core.Contains(a.resources, key) {
				inUse++
			}
		}
		if inUse >= capacities[key].Capacity {
			return nil, false
		}
	}
	return limits, true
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
	for _, d := range queue {
		products = append(products, core.Product{SharedResources: d.Product.SharedResources})
	}
	capacities := e.resourceCapacities(products)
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
			e.resourceFull(d, resourceKeys(reservedResources(d.Product, p, d.Stage)), capacities)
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
	e.mu.Lock()
	defer e.mu.Unlock()
	capacities := e.resourceCapacities(products)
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

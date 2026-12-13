package core

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Shared resources (decision 41, phase 0). Demands of the same product, and of different products,
// can use one resource outside the platform at the same time, such as the database of the test
// environment: with many stages at once they dirty each other's data and every one sees the effect
// as a problem older than the demand. A product declares the resources its stages use, each with a
// name and how many stages may use it at once; the scheduler does not start a stage of development,
// testing or review (gates included: they run inside testing) beyond that capacity, and the demand
// waits in the queue, by itself. Analysis and publication do not count. Products that declare the
// same name share one capacity, the smallest declared.

// SharedResource is a resource the stages of a product use, with its capacity.
type SharedResource struct {
	Name     string `json:"name"`
	Capacity int    `json:"capacity"`
}

// Limits of the declaration.
const (
	MaxSharedResources = 10
	MaxResourceName    = 64
	MaxResourceUse     = 64
)

// ResourceKey is the name that identifies a resource across products: the same name, whatever its
// case or surrounding spaces, is the same resource.
func ResourceKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// UsesResources reports whether a stage holds the shared resources of its product.
func UsesResources(s Stage) bool {
	return s == Analysis || s == Development || s == Testing || s == Review || s == ProofStage || s == HealthStage
}

func validateResources(p *Product) error {
	if len(p.SharedResources) > MaxSharedResources {
		return fmt.Errorf("cadastre até %d recursos compartilhados", MaxSharedResources)
	}
	seen := map[string]bool{}
	out := []SharedResource{}
	for _, r := range p.SharedResources {
		r.Name = strings.Join(strings.Fields(r.Name), " ")
		if r.Name == "" {
			return errors.New("recurso compartilhado sem nome")
		}
		if utf8.RuneCountInString(r.Name) > MaxResourceName {
			return fmt.Errorf("o nome do recurso compartilhado aceita até %d caracteres", MaxResourceName)
		}
		if r.Capacity < 1 || r.Capacity > MaxResourceUse {
			return fmt.Errorf("capacidade do recurso %s: informe de 1 a %d etapas ao mesmo tempo", r.Name, MaxResourceUse)
		}
		if seen[ResourceKey(r.Name)] {
			return errors.New("recurso compartilhado repetido: " + r.Name)
		}
		seen[ResourceKey(r.Name)] = true
		out = append(out, r)
	}
	p.SharedResources = out
	if len(out) == 0 {
		p.SharedResources = nil
	}
	return nil
}

// ResourceCapacities is the capacity of each resource of the installation, by ResourceKey: the
// smallest one the registered products declare, with the name as the first of them declared it.
func ResourceCapacities(products []Product) map[string]SharedResource {
	out := map[string]SharedResource{}
	for _, p := range products {
		for _, r := range p.SharedResources {
			k := ResourceKey(r.Name)
			if have, ok := out[k]; !ok || r.Capacity < have.Capacity {
				if ok {
					r.Name = have.Name
				}
				out[k] = r
			}
		}
	}
	return out
}

// WaivedCases are the test cases a human waived in the demand, by check: the cases of the ignored
// preexisting problems that cite the check. The gate receives them (PRAXIS_WAIVED_CASES) and the
// tools of the platform leave them out of the run.
func WaivedCases(d Demand) map[string][]string {
	out := map[string][]string{}
	if d.Preexisting == nil {
		return out
	}
	for _, it := range d.Preexisting.Items {
		if it.Decision != PreexistingIgnore {
			continue
		}
		for _, c := range it.Checks {
			for _, name := range it.Cases {
				if !Contains(out[c], name) {
					out[c] = append(out[c], name)
				}
			}
		}
	}
	return out
}

// FullyWaived are the checks whose every declared problem a human ignored: a check that a problem
// to resolve (or still undecided) also cites still has to prove that fix, so it is not.
func FullyWaived(d Demand) map[string]bool {
	out := map[string]bool{}
	if d.Preexisting == nil {
		return out
	}
	held := map[string]bool{}
	for _, it := range d.Preexisting.Items {
		for _, c := range it.Checks {
			if it.Decision == PreexistingIgnore {
				out[c] = true
			} else {
				held[c] = true
			}
		}
	}
	for c := range held {
		delete(out, c)
	}
	return out
}

// Stale reports whether a demand stopped (failed) or paused has had no activity for days or more:
// the board marks it and the daily summary lists it. last is its latest activity (the latest of
// its update and of the end of its runs); days below 1 count as DefaultStaleDays.
func Stale(d Demand, last time.Time, days int, now time.Time) bool {
	if d.Status != "failed" && d.Status != "paused" {
		return false
	}
	if days < 1 {
		days = DefaultStaleDays
	}
	return !last.IsZero() && now.Sub(last) >= time.Duration(days)*24*time.Hour
}

// LastActivity is the latest of the moments given (RFC 3339), zero when none parses.
func LastActivity(moments ...string) time.Time {
	var last time.Time
	for _, m := range moments {
		if t, err := time.Parse(time.RFC3339Nano, m); err == nil && t.After(last) {
			last = t
		}
	}
	return last
}

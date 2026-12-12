package core

import (
	"strings"
	"testing"
	"time"
)

// A product declares its shared resources by name and capacity; the name is the resource, whatever
// its case or spaces, and products that declare it share the smallest capacity. Without any, the
// product is as before.
func TestSharedResourcesOfTheRegistration(t *testing.T) {
	p := Product{Name: "P", RepoURL: "https://git.exemplo.test/r.git", BaseBranch: "main", TargetBranch: "main", Provider: "github", Repository: "o/r", Checks: []Check{{Name: "build", Kind: "build", Command: "make"}}}
	p.SharedResources = []SharedResource{{Name: "  base   homologacao ", Capacity: 2}}
	if err := ValidateProduct(&p); err != nil || p.SharedResources[0].Name != "base homologacao" {
		t.Fatal(err, p.SharedResources)
	}
	p.SharedResources = []SharedResource{}
	if err := ValidateProduct(&p); err != nil || p.SharedResources != nil {
		t.Fatal(err, p.SharedResources)
	}
	for _, bad := range [][]SharedResource{
		{{Name: " ", Capacity: 1}},
		{{Name: "base", Capacity: 0}},
		{{Name: "base", Capacity: MaxResourceUse + 1}},
		{{Name: "base", Capacity: 1}, {Name: "BASE", Capacity: 2}},
		{{Name: strings.Repeat("b", MaxResourceName+1), Capacity: 1}},
	} {
		p.SharedResources = bad
		if err := ValidateProduct(&p); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	caps := ResourceCapacities([]Product{
		{SharedResources: []SharedResource{{Name: "base-homologacao", Capacity: 3}}},
		{SharedResources: []SharedResource{{Name: "Base-Homologacao", Capacity: 2}, {Name: "servidor-fiscal", Capacity: 1}}},
		{},
	})
	if len(caps) != 2 || caps["base-homologacao"] != (SharedResource{Name: "base-homologacao", Capacity: 2}) || caps["servidor-fiscal"].Capacity != 1 {
		t.Fatal(caps)
	}
	for s, want := range map[Stage]bool{Analysis: false, Development: true, Testing: true, Review: true, Publish: false, Triage: false} {
		if UsesResources(s) != want {
			t.Fatal(s)
		}
	}
}

// The cases a human waived go to the checks the ignored problem cites; a check is fully waived only
// when no problem to resolve, or still undecided, cites it too.
func TestWaivedCasesAndFullyWaivedChecks(t *testing.T) {
	ignored := PreexistingItem{Preexisting: Preexisting{Problem: "a", Checks: []string{"navegação", "unit"}, Cases: []string{"Cadastro > Salva cliente"}}, Decision: PreexistingIgnore}
	other := PreexistingItem{Preexisting: Preexisting{Problem: "b", Checks: []string{"navegação"}, Cases: []string{"Cadastro > Salva cliente", "Pedidos > Lista"}}, Decision: PreexistingIgnore}
	resolve := PreexistingItem{Preexisting: Preexisting{Problem: "c", Checks: []string{"unit"}, Cases: []string{"CalculoTest"}}, Decision: PreexistingResolve}
	d := Demand{Preexisting: &PreexistingBlock{Items: []PreexistingItem{ignored, other, resolve}}}
	cases := WaivedCases(d)
	if strings.Join(cases["navegação"], "|") != "Cadastro > Salva cliente|Pedidos > Lista" || strings.Join(cases["unit"], "|") != "Cadastro > Salva cliente" || len(cases) != 2 {
		t.Fatal(cases)
	}
	if full := FullyWaived(d); !full["navegação"] || full["unit"] || len(full) != 1 {
		t.Fatal(full)
	}
	undecided := resolve
	undecided.Decision, undecided.Checks = "", []string{"navegação"}
	d.Preexisting.Items = []PreexistingItem{ignored, undecided}
	if full := FullyWaived(d); full["navegação"] || !full["unit"] {
		t.Fatal(full)
	}
	if len(WaivedCases(Demand{})) != 0 || len(FullyWaived(Demand{})) != 0 {
		t.Fatal("a demand without problems")
	}
}

// The cases of a problem are names, one per line, without repeats.
func TestPreexistingCasesAreNamesOnALine(t *testing.T) {
	checks := []Check{{Name: "navegação", Kind: "browser", Command: "navegar executar"}}
	list := []Preexisting{{Problem: "p", Where: "w", Reproduce: "r", Impact: "i", Checks: []string{"navegação"}, Cases: []string{" Cadastro > Salva cliente ", "", "Cadastro > Salva cliente"}}}
	if err := ValidatePreexisting(list, checks); err != nil || strings.Join(list[0].Cases, "|") != "Cadastro > Salva cliente" {
		t.Fatal(err, list[0].Cases)
	}
	list[0].Cases = []string{"um\ndois"}
	if err := ValidatePreexisting(list, checks); err == nil {
		t.Fatal("a case with a line break")
	}
	list[0].Cases = make([]string, MaxPreexistingCases+1)
	if err := ValidatePreexisting(list, checks); err == nil {
		t.Fatal("too many cases")
	}
	list[0].Cases = []string{" "}
	if err := ValidatePreexisting(list, checks); err != nil || list[0].Cases != nil {
		t.Fatal(err, list[0].Cases)
	}
}

// A stop is old from the days of the settings on, counted from its latest activity; only failed and
// paused demands are stops.
func TestStaleStops(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	last := LastActivity("", "x", now.Add(-8*24*time.Hour).Format(time.RFC3339Nano), now.Add(-9*24*time.Hour).Format(time.RFC3339))
	if !last.Equal(now.Add(-8 * 24 * time.Hour)) {
		t.Fatal(last)
	}
	for status, want := range map[string]bool{"failed": true, "paused": true, "queued": false, "pr_open": false, "running": false} {
		if Stale(Demand{Status: status}, last, 7, now) != want {
			t.Fatal(status)
		}
	}
	if Stale(Demand{Status: "failed"}, last, 9, now) || !Stale(Demand{Status: "failed"}, last, 0, now) || Stale(Demand{Status: "failed"}, time.Time{}, 7, now) {
		t.Fatal("days")
	}
}

// The settings keep the age of an old stop; one saved before the field existed has the default.
func TestStaleDaysSetting(t *testing.T) {
	s := DefaultSettings
	if s.StaleDays != 7 || s.Validate() != nil {
		t.Fatal(s)
	}
	s.StaleDays = 0
	if s.Validate() != nil || s.Stale() != DefaultStaleDays {
		t.Fatal("a setting saved before the field")
	}
	for _, bad := range []int{-1, 91} {
		s.StaleDays = bad
		if s.Validate() == nil {
			t.Fatal(bad)
		}
	}
}

// The waits are in the words every screen shows: the hour on the same day, the day and the hour on
// another one.
func TestWaitPhrases(t *testing.T) {
	// In the zone of the installation, whatever the zone of the machine that runs the test.
	z := Zone()
	now := time.Date(2026, 12, 11, 15, 0, 0, 0, z)
	if got := AccountWait(time.Date(2026, 12, 11, 21, 46, 0, 0, z), now); got != "Aguardando conta até 21:46" {
		t.Fatal(got)
	}
	if got := NoQuota(time.Date(2026, 12, 12, 9, 10, 0, 0, z), now); got != "Sem cota até 12 dez, 09:10" {
		t.Fatal(got)
	}
	if got := ResourceWait("base-homologacao", 2); got != "Aguardando a base base-homologacao (2 em uso)" {
		t.Fatal(got)
	}
}

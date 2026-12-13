package core

import (
	"strings"
	"testing"
	"time"
)

func registryProduct() Product {
	return Product{ID: "p1", Name: "Loja", Checks: []Check{{Name: "Suíte E2E", Kind: "browser", Command: "x", TimeoutSeconds: 1200}, {Name: "build", Kind: "build", Command: "y"}},
		SharedResources: []SharedResource{{Name: "base-homologacao", Capacity: 2}}}
}

// Each kind of proposal is checked against the registration, and each refusal says why.
func TestValidateProposal(t *testing.T) {
	p := registryProduct()
	ok := []RegistryProposalInput{
		{Kind: ProposeCheckLimit, Check: "suíte  e2e", Seconds: 2100, Evidence: "A suíte levou 1637 s e 1.740 segundos."},
		{Kind: ProposeCheckLimit, Check: "build", Seconds: 2400},
		{Kind: ProposeSharedResource, Resource: " ambiente  de testes ", Capacity: 1},
		{Kind: ProposeSharedResource, Resource: "BASE-HOMOLOGACAO", Capacity: 1},
		{Kind: ProposeOwner},
	}
	for _, in := range ok {
		if _, err := ValidateProposal(in, p); err != nil {
			t.Fatal(in, err)
		}
	}
	r, _ := ValidateProposal(ok[0], p)
	if r.Check != "Suíte E2E" || r.Current != 1200 || r.Seconds != 2100 || r.Target != "suíte e2e" || len(r.Cited) != 2 || r.Cited[0] != 1637 || r.Cited[1] != 1740 {
		t.Fatalf("%+v", r)
	}
	if r, _ = ValidateProposal(ok[1], p); r.Current != 600 {
		t.Fatalf("default limit: %+v", r)
	}
	if r, _ = ValidateProposal(ok[2], p); r.Resource != "ambiente de testes" || r.Target != "ambiente de testes" || r.Existing != 0 {
		t.Fatalf("%+v", r)
	}
	if r, _ = ValidateProposal(ok[3], p); r.Resource != "base-homologacao" || r.Existing != 2 {
		t.Fatalf("%+v", r)
	}
	full := p
	full.SharedResources = nil
	for i := 0; i < MaxSharedResources; i++ {
		full.SharedResources = append(full.SharedResources, SharedResource{Name: string(rune('a' + i)), Capacity: 1})
	}
	owned := p
	owned.Owner = "u1"
	refused := []struct {
		in   RegistryProposalInput
		p    Product
		want string
	}{
		{RegistryProposalInput{Kind: "stage_limit"}, p, "o tipo deve ser"},
		{RegistryProposalInput{Kind: ProposeCheckLimit, Check: "lint", Seconds: 900}, p, "não tem a verificação"},
		{RegistryProposalInput{Kind: ProposeCheckLimit, Check: "Suíte E2E", Seconds: 1200}, p, "não aumenta"},
		{RegistryProposalInput{Kind: ProposeCheckLimit, Check: "Suíte E2E", Seconds: 900}, p, "não aumenta"},
		{RegistryProposalInput{Kind: ProposeCheckLimit, Check: "build", Seconds: 2401}, p, "4 vezes"},
		{RegistryProposalInput{Kind: ProposeCheckLimit, Check: "Suíte E2E", Seconds: 4801}, p, "4 vezes"},
		{RegistryProposalInput{Kind: ProposeCheckLimit, Check: "Suíte E2E", Seconds: 7201}, Product{Checks: []Check{{Name: "Suíte E2E", TimeoutSeconds: 3600}}}, "máximo da instalação"},
		{RegistryProposalInput{Kind: ProposeSharedResource, Resource: "  ", Capacity: 1}, p, "nome do recurso"},
		{RegistryProposalInput{Kind: ProposeSharedResource, Resource: strings.Repeat("x", 65), Capacity: 1}, p, "até 64"},
		{RegistryProposalInput{Kind: ProposeSharedResource, Resource: "banco", Capacity: 0}, p, "capacidade"},
		{RegistryProposalInput{Kind: ProposeSharedResource, Resource: "banco", Capacity: 65}, p, "capacidade"},
		{RegistryProposalInput{Kind: ProposeSharedResource, Resource: "base-homologacao", Capacity: 2}, p, "já está declarado"},
		{RegistryProposalInput{Kind: ProposeSharedResource, Resource: "novo", Capacity: 1}, full, "o máximo"},
		{RegistryProposalInput{Kind: ProposeOwner}, owned, "já tem responsável"},
	}
	for _, c := range refused {
		if _, err := ValidateProposal(c.in, c.p); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%+v: %v", c.in, err)
		}
	}
}

// Applying a proposal changes the registration as it says; a product_owner proposal needs the person
// chosen.
func TestApplyProposal(t *testing.T) {
	p := registryProduct()
	r, _ := ValidateProposal(RegistryProposalInput{Kind: ProposeCheckLimit, Check: "Suíte E2E", Seconds: 2100}, p)
	change, err := ApplyProposal(&p, r, "")
	if err != nil || p.Checks[0].TimeoutSeconds != 2100 || !strings.Contains(change, "de 1200 para 2100 s") {
		t.Fatal(change, err)
	}
	if _, err = ApplyProposal(&p, r, ""); err == nil {
		t.Fatal("applied twice")
	}
	r, _ = ValidateProposal(RegistryProposalInput{Kind: ProposeSharedResource, Resource: "ambiente de testes", Capacity: 1}, p)
	if change, err = ApplyProposal(&p, r, ""); err != nil || len(p.SharedResources) != 2 || p.SharedResources[1].Name != "ambiente de testes" {
		t.Fatal(change, err)
	}
	r, _ = ValidateProposal(RegistryProposalInput{Kind: ProposeSharedResource, Resource: "Base-Homologacao", Capacity: 1}, p)
	if change, err = ApplyProposal(&p, r, ""); err != nil || p.SharedResources[0].Capacity != 1 || !strings.Contains(change, "de 2 para 1") {
		t.Fatal(change, err)
	}
	r, _ = ValidateProposal(RegistryProposalInput{Kind: ProposeOwner}, p)
	if _, err = ApplyProposal(&p, r, ""); err == nil {
		t.Fatal("owner without a person")
	}
	if _, err = ApplyProposal(&p, r, "u9"); err != nil || p.Owner != "u9" {
		t.Fatal(err)
	}
}

// The recurring rule: the same print in 3 different demands of the same product within 24 hours.
func TestRecurringRule(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	at := func(h int) string { return now.Add(-time.Duration(h) * time.Hour).Format(time.RFC3339Nano) }
	stops := []RecurringStop{
		{DemandID: "d1", ProductID: "p1", Print: "A", At: at(20)},
		{DemandID: "d1", ProductID: "p1", Print: "A", At: at(10)}, // the same demand again
		{DemandID: "d2", ProductID: "p1", Print: "A", At: at(5)},
		{DemandID: "d3", ProductID: "p2", Print: "A", At: at(4)},  // another product
		{DemandID: "d4", ProductID: "p1", Print: "B", At: at(3)},  // another cause
		{DemandID: "d5", ProductID: "p1", Print: "A", At: at(30)}, // out of the window
	}
	if Recurring(stops, "p1", "A", now, "") {
		t.Fatal("two demands are no recurring cause")
	}
	stops = append(stops, RecurringStop{DemandID: "d6", ProductID: "p1", Print: "A", At: at(1)})
	got := RecurringDemandsOf(stops, "p1", "A", now, "")
	if !Recurring(stops, "p1", "A", now, "") || strings.Join(got, ",") != "d1,d2,d6" {
		t.Fatal(got)
	}
	// After the end of an item of the same cause, only the stops after it count.
	if Recurring(stops, "p1", "A", now, at(6)) {
		t.Fatal("counted stops before the end of the item")
	}
	if Recurring(stops, "p1", "B", now, "") || Recurring(stops, "p2", "A", now, "") {
		t.Fatal("other cause or product")
	}
}

// The checks a print names as out of time.
func TestPrintChecks(t *testing.T) {
	p := PrintStop(StopFacts{Kind: "error", Message: "A verificação Suíte E2E atingiu o limite de tempo da verificação", Stage: Testing, Failed: []string{"Suíte E2E", "build"}, TimedOut: []string{"Suíte E2E"}})
	if got := PrintChecks(p); p.Situation != SitCheckTimeout || len(got) != 1 || got[0] != "suíte e2e" {
		t.Fatal(p.Key, got)
	}
	cycle := PrintStop(StopFacts{Kind: "cycle_limit", Message: "Limite de ciclos atingido", Stage: Testing, Failed: []string{"api"}, TimedOut: []string{"api", "ui"}})
	if got := PrintChecks(cycle); strings.Join(got, ",") != "api,ui" {
		t.Fatal(cycle.Key, got)
	}
	if got := PrintChecks(StopPrint{Key: "other|testing|falha qualquer"}); len(got) != 0 {
		t.Fatal(got)
	}
}

// The rule proposal of a time limit: 3 durations at or over the limit, one at the target commit when a
// proof exists; the longest plus 20%, rounded up to a minute, within the bounds.
func TestRuleCheckLimit(t *testing.T) {
	runs := []RecordedDuration{{Seconds: 1637, DurationComplete: true}, {Seconds: 1740, DurationComplete: true}, {Seconds: 1200, TimedOut: true}, {Seconds: 900, DurationComplete: true}}
	if v, ok := RuleCheckLimit(1200, runs, false); !ok || v != 2100 {
		t.Fatal(v, ok) // 1740 * 1.2 = 2088 -> 2100
	}
	if _, ok := RuleCheckLimit(1200, runs, true); ok {
		t.Fatal("a proof exists and no duration is at the target commit")
	}
	runs[0].Target = true
	if v, ok := RuleCheckLimit(1200, runs, true); !ok || v != 2100 {
		t.Fatal(v, ok)
	}
	if _, ok := RuleCheckLimit(1200, runs[:2], false); ok {
		t.Fatal("two durations are not enough")
	}
	if v, ok := RuleCheckLimit(600, []RecordedDuration{{Seconds: 3000, DurationComplete: true}, {Seconds: 3000, DurationComplete: true}, {Seconds: 3000, DurationComplete: true}}, false); ok {
		t.Fatal("bounded by 4x:", v, ok)
	}
	if v, ok := RuleCheckLimit(3600, []RecordedDuration{{Seconds: 7000, DurationComplete: true}, {Seconds: 7000, DurationComplete: true}, {Seconds: 7000, DurationComplete: true}}, false); !ok || v != MaxCheckTimeout {
		t.Fatal("bounded by the installation:", v, ok)
	}
	if _, ok := RuleCheckLimit(MaxCheckTimeout, []RecordedDuration{{Seconds: 7200, DurationComplete: true}, {Seconds: 7200, DurationComplete: true}, {Seconds: 7200, DurationComplete: true}}, false); ok {
		t.Fatal("nothing above the maximum")
	}
	if got := RecordedText(runs); !strings.HasPrefix(got, "1740 s, 1637 s no commit de destino, 1200 s (esgotou o limite)") {
		t.Fatal(got)
	}
}

// Applying the limits is a path already tried only for the same limits of the registration.
func TestApplyLimitsPathByLimits(t *testing.T) {
	p := registryProduct()
	before := LimitsKey(p)
	tried := []Attempt{{Strategy: Strategy{Action: ActApplyLimits, Limits: before}}}
	o := StopOptions{Situation: SitCheckTimeout, Occurrence: 2, Attempts: 3, Tried: tried, Limits: before}
	a := CoordAction{Action: ActApplyLimits}
	if r := o.Refusal(a, "product_registry"); !strings.Contains(r, "já foi tentada") {
		t.Fatal("the same limits again:", r)
	}
	if strings.Contains(strings.Join(o.Untried(), ";"), ActApplyLimits) {
		t.Fatal(o.Untried())
	}
	p.Checks[0].TimeoutSeconds = 2100
	o.Limits = LimitsKey(p)
	if o.Limits == before {
		t.Fatal("same key after a change")
	}
	if r := o.Refusal(a, "product_registry"); r != "" {
		t.Fatal("new limits refused:", r)
	}
	if !strings.Contains(strings.Join(o.Untried(), ";"), ActApplyLimits) {
		t.Fatal(o.Untried())
	}
	// An attempt recorded before the field, without the limits, keeps its old key.
	legacy := StopOptions{Situation: SitCheckTimeout, Occurrence: 2, Attempts: 3, Tried: []Attempt{{Strategy: Strategy{Action: ActApplyLimits}}}}
	if r := legacy.Refusal(a, "unknown"); r == "" {
		t.Fatal("legacy repeat accepted")
	}
}

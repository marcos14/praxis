package core

import (
	"strings"
	"testing"
)

// The cost ceiling of a demand (decision 97).

func TestCostCeilingDefaultsAndBounds(t *testing.T) {
	p := Product{}
	if c, h := p.CostCeiling(); c != 12 || h != 24 {
		t.Fatal(c, h)
	}
	p.CostCycles, p.CostHours = 20, 6
	if c, h := p.CostCeiling(); c != 20 || h != 6 {
		t.Fatal(c, h)
	}
	for _, x := range []struct {
		cycles, hours int
		ok            bool
	}{{0, 0, true}, {3, 2, true}, {30, 72, true}, {2, 0, false}, {31, 0, false}, {0, 1, false}, {0, 73, false}} {
		p := Product{CostCycles: x.cycles, CostHours: x.hours}
		if err := p.validCost(); (err == nil) != x.ok {
			t.Fatal(x, err)
		}
	}
	if !(Settings{}).CostCeilingOn() || (Settings{CostCeiling: "off"}).CostCeilingOn() || !(Settings{}).ArbitrationOn() || (Settings{Arbitration: "off"}).ArbitrationOn() {
		t.Fatal("switches")
	}
	for _, s := range []Settings{{CostCeiling: "talvez"}, {Arbitration: "sim"}} {
		x := DefaultSettings
		x.CostCeiling, x.Arbitration = s.CostCeiling, s.Arbitration
		if err := x.Validate(); err == nil {
			t.Fatal(s)
		}
	}
	x := DefaultSettings
	x.CostCeiling, x.Arbitration = "off", "on"
	if err := x.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestCostReachedByCyclesHoursOrBoth(t *testing.T) {
	d := Demand{Iteration: 11, Product: Product{CostCycles: 12, CostHours: 4}}
	if r := CostReached(d, 3.9); r != "" {
		t.Fatal(r)
	}
	if r := CostReached(d, 4); r != CostReachedHours {
		t.Fatal(r)
	}
	d.Iteration = 12
	if r := CostReached(d, 1); r != CostReachedCycles {
		t.Fatal(r)
	}
	if r := CostReached(d, 5); r != CostReachedBoth {
		t.Fatal(r)
	}
	c := CostState{Cycle: 12, CycleLimit: 12, Hours: 5.27, HourLimit: 4, Reached: CostReachedBoth}
	if text := CostStopText(c); !strings.HasPrefix(text, "Teto de custo atingido: a demanda chegou a os tetos de ciclos e de horas de execução (ciclo 12 de 12 · 5,3 h de 4 h de execução).") || !strings.Contains(text, "Só uma pessoa amplia") {
		t.Fatal(text)
	}
	if !CostApplies(Demand{}) || CostApplies(Demand{Kind: Test}) {
		t.Fatal("applies")
	}
}

func TestExtendCostFromWhereTheDemandIs(t *testing.T) {
	d := Demand{Iteration: 12, Product: Product{}, Cost: &CostState{Hours: 6.2}}
	// Cycles only at the ceiling of cycles: two more past the cycle the demand is in.
	c, h, err := ExtendCost(d, 2, 0)
	if err != nil || c != 14 || h != 24 {
		t.Fatal(c, h, err)
	}
	// Hours only, at the ceiling of hours: counted from the hours spent, rounded up.
	d = Demand{Iteration: 5, Product: Product{CostHours: 6}, Cost: &CostState{Hours: 6.2}}
	c, h, err = ExtendCost(d, 0, 4)
	if err != nil || c != 12 || h != 11 {
		t.Fatal(c, h, err)
	}
	// What leaves the demand at its ceiling is refused, with what to add.
	if _, _, err = ExtendCost(d, 3, 0); err == nil || !strings.Contains(err.Error(), "mais horas") {
		t.Fatal(err)
	}
	d.Iteration = 12
	if _, _, err = ExtendCost(d, 0, 4); err == nil || !strings.Contains(err.Error(), "mais ciclos") {
		t.Fatal(err)
	}
	for _, x := range [][2]int{{0, 0}, {11, 0}, {0, 49}, {-1, 2}} {
		if _, _, err = ExtendCost(d, x[0], x[1]); err == nil {
			t.Fatal(x)
		}
	}
	if !CostStopped(Demand{CycleLimit: true, Cost: &CostState{Reached: CostReachedCycles}}) || CostStopped(Demand{CycleLimit: true}) {
		t.Fatal("stopped")
	}
	if CycleCeiling(Demand{Product: Product{MaxIterations: 3}}) != 3 || CycleCeiling(Demand{Product: Product{MaxIterations: 3}, Cost: &CostState{CycleLimit: 12}}) != 12 {
		t.Fatal("ceiling")
	}
}

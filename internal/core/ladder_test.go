package core

import (
	"strings"
	"testing"
	"time"
)

// The attempts per cause and the routes of a product: default 3, from 2 to 5; routes only for the
// authoring stages, a known harness, a valid model and no rung twice. A product of before (no field)
// has 3 attempts and no route.
func TestEscalationOfAProduct(t *testing.T) {
	ok := func(p Product) Product {
		t.Helper()
		if err := validateEscalation(&p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := ok(Product{}); p.AttemptsPerCause != 3 || p.Routes != nil || AttemptsOf(Product{}) != 3 {
		t.Fatalf("%+v", p)
	}
	for _, n := range []int{2, 5} {
		if p := ok(Product{AttemptsPerCause: n}); AttemptsOf(p) != n {
			t.Fatal(n)
		}
	}
	p := ok(Product{Routes: map[Stage][]RouteRung{Development: {{Harness: " claude "}, {Harness: "codex", Model: "gpt-5"}}, Analysis: {}}})
	if len(p.Routes) != 1 || p.Routes[Development][0].Harness != "claude" || RungText(p.Routes[Development][0]) != "claude · modelo da conta" || RungText(p.Routes[Development][1]) != "codex · gpt-5" {
		t.Fatalf("%+v", p.Routes)
	}
	for name, bad := range map[string]Product{
		"1 attempt":   {AttemptsPerCause: 1},
		"6 attempts":  {AttemptsPerCause: 6},
		"testing":     {Routes: map[Stage][]RouteRung{Testing: {{Harness: "claude"}}}},
		"harness":     {Routes: map[Stage][]RouteRung{Development: {{Harness: "gemini"}}}},
		"model":       {Routes: map[Stage][]RouteRung{Development: {{Harness: "codex", Model: "gpt 5"}}}},
		"duplicate":   {Routes: map[Stage][]RouteRung{Analysis: {{Harness: "codex", Model: "gpt-5"}, {Harness: "codex", Model: "gpt-5"}}}},
		"6 rungs":     {Routes: map[Stage][]RouteRung{Development: {{Harness: "claude"}, {Harness: "codex"}, {Harness: "claude", Model: "a"}, {Harness: "claude", Model: "b"}, {Harness: "claude", Model: "c"}, {Harness: "claude", Model: "d"}}}},
		"out of list": {AttemptsPerCause: -1},
	} {
		if err := validateEscalation(&bad); err == nil {
			t.Fatal(name)
		}
	}
	// Out of range read from an old document: the default.
	if AttemptsOf(Product{AttemptsPerCause: 9}) != 3 {
		t.Fatal("out of range")
	}
}

func TestCleanStrategy(t *testing.T) {
	if _, err := CleanStrategy("", true); err == nil {
		t.Fatal("required")
	}
	if s, err := CleanStrategy(" ", false); err != nil || s != "" {
		t.Fatal(s, err)
	}
	if s, err := CleanStrategy(" narrow_scope ", true); err != nil || s != StrategyNarrowScope {
		t.Fatal(s, err)
	}
	if _, err := CleanStrategy("try_harder", false); err == nil {
		t.Fatal("out of the list")
	}
	for _, s := range Strategies {
		if StrategyNames[s] == "" || StrategyMeanings[s] == "" {
			t.Fatal(s)
		}
	}
}

// What makes two attempts the same path: the strategy of a guidance (never its words), the action,
// the rung of a route, the choices; never a repeat for the exits.
func TestRepeatKey(t *testing.T) {
	same := func(a, b Strategy) bool { return RepeatKey(a) != "" && RepeatKey(a) == RepeatKey(b) }
	guide := func(name, text string) Strategy {
		return StrategyOf(CoordAction{Action: ActGuide, Strategy: name, Text: text})
	}
	if !same(guide(StrategyNarrowScope, "faça só o pedido"), guide(StrategyNarrowScope, "outras palavras")) {
		t.Fatal("same strategy, other words")
	}
	if same(guide(StrategyNarrowScope, "x"), guide(StrategySplitPhases, "x")) {
		t.Fatal("other strategy")
	}
	// A person's guidance without a strategy is other.
	if !same(guide("", "x"), guide(StrategyOther, "y")) {
		t.Fatal("empty is other")
	}
	if same(guide(StrategyNarrowScope, "x"), StrategyOf(CoordAction{Action: ActMoreCycles, N: 1, Strategy: StrategyNarrowScope})) {
		t.Fatal("guide is not more_cycles")
	}
	if !same(Strategy{Action: ActResume}, Strategy{Action: ActResume, Guided: true}) {
		t.Fatal("resume")
	}
	if !same(Strategy{Action: ActNextRoute, Harness: "codex", Model: "gpt-5"}, Strategy{Action: ActNextRoute, Harness: "codex", Model: "gpt-5", Name: StrategyOther}) ||
		same(Strategy{Action: ActNextRoute, Harness: "codex", Model: "gpt-5"}, Strategy{Action: ActNextRoute, Harness: "codex"}) {
		t.Fatal("route")
	}
	if !same(Strategy{Action: ActDecidePreexisting, Choices: []string{"ignore"}}, Strategy{Action: ActDecidePreexisting, Choices: []string{"ignore"}}) ||
		same(Strategy{Action: ActDecidePreexisting, Choices: []string{"ignore"}}, Strategy{Action: ActDecidePreexisting, Choices: []string{"fix"}}) {
		t.Fatal("choices")
	}
	for _, a := range []string{ActNone, ActProvePreexisting, ActGiveUp, ActDecideUnverifiable} {
		if RepeatKey(Strategy{Action: a}) != "" {
			t.Fatal(a)
		}
	}
	if !same(StrategyOf(CoordAction{Action: ActAskPerson, Text: "Qual  base?"}), StrategyOf(CoordAction{Action: ActAskPerson, Text: "qual base?"})) ||
		same(StrategyOf(CoordAction{Action: ActAskPerson, Text: "Qual base?"}), StrategyOf(CoordAction{Action: ActAskPerson, Text: "Qual ambiente?"})) {
		t.Fatal("ask_person")
	}
}

func returned(actions ...Strategy) []Attempt {
	out := []Attempt{}
	for _, s := range actions {
		out = append(out, Attempt{Strategy: s, Returned: true})
	}
	return out
}

// The ladder refuses, for the coordinator: a path already tried at a cause that came back, anything but
// the exits once the cause reached the attempts of the product, a change of route without a next rung
// or for a cause another harness would face the same, and another guidance or route for a cause in the
// registration of the product.
func TestLadderRefusal(t *testing.T) {
	next := RouteOption{Stage: Development, From: 1, To: 2, Rung: RouteRung{Harness: "codex", Model: "gpt-5"}}
	o := StopOptions{Situation: SitStageTimeout, Occurrence: 2, Attempts: 3, Route: next,
		Tried: returned(Strategy{Action: ActResume}, Strategy{Action: ActGuide, Name: StrategyNarrowScope})}
	refused := func(o StopOptions, a CoordAction, kind string) string {
		t.Helper()
		return o.Refusal(a, kind)
	}
	for name, c := range map[string]struct {
		o      StopOptions
		a      CoordAction
		kind   string
		reason string
	}{
		"resume again":        {o, CoordAction{Action: ActResume}, "platform_limit", "já foi tentada para esta causa e a causa voltou: retomar como está"},
		"same strategy":       {o, CoordAction{Action: ActGuide, Strategy: StrategyNarrowScope, Text: "outras palavras"}, "platform_limit", "já foi tentada"},
		"other strategy":      {o, CoordAction{Action: ActGuide, Strategy: StrategySplitPhases, Text: "x"}, "platform_limit", ""},
		"limits":              {o, CoordAction{Action: ActApplyLimits}, "platform_limit", ""},
		"route for the code":  {o, CoordAction{Action: ActNextRoute}, "demand_code", ""},
		"route for the env":   {o, CoordAction{Action: ActNextRoute}, "test_environment", "trocar a rota só vale quando a causa está no código da demanda ou no pedido"},
		"no next rung":        {StopOptions{Situation: SitStageTimeout, Occurrence: 1, Attempts: 3, Route: RouteOption{Stage: Development, Reason: "a rota acabou"}}, CoordAction{Action: ActNextRoute}, "demand_code", "trocar a rota não é possível: a rota acabou"},
		"none":                {o, CoordAction{Action: ActNone}, "platform_limit", ""},
		"first stop":          {StopOptions{Situation: SitStageTimeout, Occurrence: 1, Attempts: 3, Tried: o.Tried}, CoordAction{Action: ActResume}, "platform_limit", ""},
		"registry guidance":   {StopOptions{Situation: SitStageTimeout, Occurrence: 1, Attempts: 3}, CoordAction{Action: ActGuide, Strategy: StrategyOther, Text: "x"}, "product_registry", "a causa está no cadastro do produto"},
		"registry give up":    {StopOptions{Situation: SitStageTimeout, Occurrence: 3, Attempts: 3, GiveUp: GiveUpCheck{Allowed: true}}, CoordAction{Action: ActGiveUp, Text: "x"}, "product_registry", "ninguém foi perguntado ainda"},
		"registry asked":      {StopOptions{Situation: SitStageTimeout, Occurrence: 3, Attempts: 3, GiveUp: GiveUpCheck{Allowed: true}, Tried: returned(Strategy{Action: ActAskPerson, TextHash: TextHash("o que corrigir?")})}, CoordAction{Action: ActGiveUp, Text: "x"}, "product_registry", ""},
		"registry ask":        {StopOptions{Situation: SitStageTimeout, Occurrence: 1, Attempts: 3}, CoordAction{Action: ActAskPerson, Text: "o que corrigir no cadastro?"}, "product_registry", ""},
		"same question":       {StopOptions{Situation: SitStageTimeout, Occurrence: 1, Attempts: 3, Tried: returned(Strategy{Action: ActAskPerson, TextHash: TextHash("Qual base?")})}, CoordAction{Action: ActAskPerson, Text: "qual  base?"}, "test_environment", "já foi tentada"},
		"exits: guidance":     {StopOptions{Situation: SitStageTimeout, Occurrence: 3, Attempts: 3}, CoordAction{Action: ActGuide, Strategy: StrategySplitPhases, Text: "x"}, "platform_limit", "esta é a 3ª parada por esta causa, e o produto permite 3 tentativas por causa: só as saídas são possíveis agora (ask_person, none)"},
		"exits: ask":          {StopOptions{Situation: SitStageTimeout, Occurrence: 3, Attempts: 3}, CoordAction{Action: ActAskPerson, Text: "x"}, "platform_limit", ""},
		"exits: give up":      {StopOptions{Situation: SitStageTimeout, Occurrence: 4, Attempts: 3, GiveUp: GiveUpCheck{Allowed: true}}, CoordAction{Action: ActGiveUp, Text: "x"}, "platform_limit", ""},
		"exits: give up no":   {StopOptions{Situation: SitStageTimeout, Occurrence: 3, Attempts: 3}, CoordAction{Action: ActGiveUp, Text: "x"}, "platform_limit", "só as saídas"},
		"N=5 at K=3":          {StopOptions{Situation: SitStageTimeout, Occurrence: 3, Attempts: 5}, CoordAction{Action: ActApplyLimits}, "platform_limit", ""},
		"N=2 at K=2":          {StopOptions{Situation: SitStageTimeout, Occurrence: 2, Attempts: 2}, CoordAction{Action: ActApplyLimits}, "platform_limit", "só as saídas"},
		"unverifiable at end": {StopOptions{Situation: SitUnverifiable, Occurrence: 3, Attempts: 3}, CoordAction{Action: ActDecideUnverifiable, Choices: []string{"accept"}}, "", ""},
	} {
		got := refused(c.o, c.a, c.kind)
		if (c.reason == "") != (got == "") || !strings.Contains(got, c.reason) {
			t.Fatalf("%s: %q", name, got)
		}
	}
	if got := RefusedText(refused(o, CoordAction{Action: ActResume}, "platform_limit")); got != "Sem recomendação: o coordenador só propôs caminhos já tentados para esta causa; a decisão fica com uma pessoa." {
		t.Fatal(got)
	}
}

// The actions offered at a stop and the state of the ladder the coordinator reads.
func TestLadderText(t *testing.T) {
	next := RouteOption{Stage: Development, From: 1, To: 2, Rung: RouteRung{Harness: "codex"}}
	o := StopOptions{Situation: SitStageTimeout, Occurrence: 2, Attempts: 3, Route: next, Tried: returned(Strategy{Action: ActResume})}
	if got := strings.Join(o.Actions(), ","); got != "apply_limits,resume,guide,next_route,ask_person,give_up,none" {
		t.Fatal(got)
	}
	o.Route = RouteOption{}
	if got := strings.Join(o.Actions(), ","); strings.Contains(got, "next_route") {
		t.Fatal(got)
	}
	o.Route = next
	text := o.LadderText()
	for _, want := range []string{"ESCADA DESTA CAUSA: esta é a 2ª parada por esta causa, de 3 tentativas", "Já tentado para esta causa: retomar como está.",
		"Ainda não tentado: apply_limits; guide com a estratégia split_phases", "next_route para o degrau 2 (codex · modelo da conta)", "Regra: um caminho já tentado", "Se esta causa parar a demanda de novo, só as saídas ficam possíveis."} {
		if !strings.Contains(text, want) {
			t.Fatal(want, "\n", text)
		}
	}
	end := StopOptions{Situation: SitStageTimeout, Occurrence: 3, Attempts: 3, GiveUp: GiveUpCheck{Allowed: true}}
	if got := strings.Join(end.Actions(), ","); got != "ask_person,give_up,none" {
		t.Fatal(got)
	}
	if text := end.LadderText(); !strings.Contains(text, "A escada chegou ao fim") || !strings.Contains(text, "(ask_person, give_up, none)") {
		t.Fatal(text)
	}
	if first := (StopOptions{Situation: SitStageTimeout, Occurrence: 1, Attempts: 5}).LadderText(); strings.Contains(first, "Regra:") || strings.Contains(first, "só as saídas") {
		t.Fatal(first)
	}
	if (StopOptions{}).LadderText() != "" {
		t.Fatal("no occurrence")
	}
	for k, want := range map[int]string{1: "1ª parada por esta causa de 3 tentativas por causa", 2: "se a causa voltar, o coordenador só poderá recomendar uma saída", 3: "o coordenador só pode recomendar uma saída"} {
		if got := LadderState(k, 3); !strings.Contains(got, want) {
			t.Fatal(k, got)
		}
	}
}

func TestTemplates(t *testing.T) {
	if _, err := CleanTemplate("Rode só {verificacao} em {etapa}"); err != nil {
		t.Fatal(err)
	}
	if _, err := CleanTemplate("Rode {suite}"); err == nil || !strings.Contains(err.Error(), "{suite} não existe") {
		t.Fatal(err)
	}
	if got := FillTemplate("Rode só {verificacao}; limite {limite}.", map[string]string{FieldCheck: "unit"}); got != "Rode só unit; limite não informado." {
		t.Fatal(got)
	}
	p := Policy{Action: ActGuide, Conditions: PolicyConditions{Strategy: StrategyOnlyDemandTests, Template: "Rode só {verificacao}."}}
	if got := PolicyText(p, CoordAction{Action: ActGuide, Text: "E confira o log."}, map[string]string{FieldCheck: "unit"}); got != "Rode só unit.\nE confira o log." {
		t.Fatal(got)
	}
	if got := PolicyText(Policy{Action: ActGuide}, CoordAction{Action: ActGuide, Text: "só o texto"}, nil); got != "só o texto" {
		t.Fatal(got)
	}
}

// An authorization of guidance names a strategy (or any) and a template; a template without a strategy
// and an unknown field are refused; the old exact texts still save and match.
func TestPolicyWithStrategy(t *testing.T) {
	base := func(c PolicyConditions) Policy {
		return Policy{Situation: SitStageTimeout, Action: ActGuide, Mode: PolicyAlways, Enabled: true, Conditions: c}
	}
	refuse := func(p Policy, a CoordAction) string {
		return p.Refuse(PolicyFacts{Situation: SitStageTimeout, Action: a, Confidence: "high", Now: time.Now()})
	}
	p := base(PolicyConditions{Strategy: StrategyOnlyDemandTests, Template: "Rode só {verificacao}.", Templates: []string{"x"}})
	if err := NormalizePolicy(&p); err != nil || p.Conditions.Templates != nil {
		t.Fatal(err, p.Conditions)
	}
	for name, c := range map[string]PolicyConditions{
		"template without strategy": {Template: "Rode só {verificacao}.", Templates: []string{"x"}},
		"unknown field":             {Strategy: StrategyAny, Template: "Rode {suite}."},
		"strategy out of the list":  {Strategy: "try_harder"},
	} {
		bad := base(c)
		if err := NormalizePolicy(&bad); err == nil {
			t.Fatal(name)
		}
	}
	if r := refuse(p, CoordAction{Action: ActGuide, Strategy: StrategyOnlyDemandTests, Text: "qualquer texto"}); r != "" {
		t.Fatal(r)
	}
	if r := refuse(p, CoordAction{Action: ActGuide, Strategy: StrategySplitPhases, Text: "x"}); !strings.Contains(r, "não é a da autorização") {
		t.Fatal(r)
	}
	anyOf := base(PolicyConditions{Strategy: StrategyAny})
	if err := NormalizePolicy(&anyOf); err != nil || refuse(anyOf, CoordAction{Action: ActGuide, Strategy: StrategySplitPhases, Text: "x"}) != "" {
		t.Fatal(err)
	}
	old := base(PolicyConditions{Templates: []string{"Use a base de homologação."}})
	if err := NormalizePolicy(&old); err != nil {
		t.Fatal(err)
	}
	if r := refuse(old, CoordAction{Action: ActGuide, Strategy: StrategyOther, Text: "Use a base de homologação."}); r != "" {
		t.Fatal(r)
	}
	if r := refuse(old, CoordAction{Action: ActGuide, Strategy: StrategyOther, Text: "Use outra base."}); r == "" {
		t.Fatal("old exact text")
	}
}

// Giving up asks the attempts per cause of the product, not a fixed 3.
func TestGiveUpWithTheAttemptsOfTheProduct(t *testing.T) {
	d := Demand{Status: "failed"}
	attempts := returned(Strategy{Action: ActResume}, Strategy{Action: ActApplyLimits})
	if c := GiveUpConditionsN(d, LedgerStop{Occurrence: 3}, attempts, true, 5); c.Allowed || !strings.Contains(c.Reason, "pede pelo menos 5") {
		t.Fatal(c)
	}
	if c := GiveUpConditionsN(d, LedgerStop{Occurrence: 3}, attempts, true, 3); !c.Allowed {
		t.Fatal(c)
	}
	if c := GiveUpConditionsN(d, LedgerStop{Occurrence: 2}, attempts, true, 2); !c.Allowed {
		t.Fatal(c)
	}
	if c := GiveUpConditionsN(d, LedgerStop{Occurrence: 2}, attempts, true, 0); c.Allowed {
		t.Fatal("0 is the default of 3")
	}
	// Two guidances by the coordinator with different strategies are two attempts; with the same
	// strategy and other words, one.
	same := returned(Strategy{Action: ActGuide, Name: StrategyNarrowScope, TextHash: "a"}, Strategy{Action: ActGuide, Name: StrategyNarrowScope, TextHash: "b"})
	if c := GiveUpConditionsN(d, LedgerStop{Occurrence: 3}, same, true, 3); c.Allowed {
		t.Fatal(c)
	}
	other := returned(Strategy{Action: ActGuide, Name: StrategyNarrowScope, TextHash: "a"}, Strategy{Action: ActGuide, Name: StrategySplitPhases, TextHash: "a"})
	if c := GiveUpConditionsN(d, LedgerStop{Occurrence: 3}, other, true, 3); !c.Allowed {
		t.Fatal(c)
	}
}

// The attempts of a cause span days: their moment has the day.
func TestMomentText(t *testing.T) {
	at := time.Date(2026, 12, 8, 20, 54, 0, 0, time.UTC)
	if got := MomentText(at); got != "08/12 17:54" {
		t.Fatal(got)
	}
	if got := AttemptText(Attempt{At: at.Format(time.RFC3339Nano), Strategy: Strategy{Action: ActResume}, By: "Ana"}); got != "08/12 17:54 · Retomar como está · Ana" {
		t.Fatal(got)
	}
}

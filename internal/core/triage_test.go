package core

import (
	"strings"
	"testing"
)

func triageProduct() Product {
	return Product{Name: "Loja", Slug: "loja", Provider: "azure", Enabled: true, Triage: &TriageConfig{Enabled: true, Filter: " https://dev.azure.com/acme/Loja "}}
}

// The triage of a product starts with the default criteria; what a human registers is checked:
// only Azure DevOps, weights that add up to 100, a field per criterion and a default value of
// the scale.
func TestTriageRegistrationRules(t *testing.T) {
	p := triageProduct()
	if err := validateTriage(&p); err != nil {
		t.Fatal(err)
	}
	c := p.Triage.Criteria
	if len(c) != 4 || p.Triage.DailyLimit != DefaultTriageDaily || p.Triage.Filter != "https://dev.azure.com/acme/Loja" || !p.Triaging() {
		t.Fatal(p.Triage)
	}
	if c[0].Key != "impact" || c[0].Weight != 40 || c[1].Field != "Custom.Alcance" || c[1].Weight != 30 || c[2].Options["high"] != 5 || c[2].Weight != 20 || c[3].Weight != 10 || !c[3].Inverse {
		t.Fatal(c)
	}
	if got := TriageFields(p); len(got) != 2 || got[0] != "Custom.Alcance" || got[1] != "Custom.Cluster_de_cliente" {
		t.Fatal(got)
	}
	// Nothing registered is no triage.
	empty := Product{Triage: &TriageConfig{}}
	if err := validateTriage(&empty); err != nil || empty.Triage != nil || empty.Triaging() {
		t.Fatal(err, empty.Triage)
	}
	// An inactive product keeps its triage registered, and it does not run.
	off := triageProduct()
	off.Enabled = false
	if err := validateTriage(&off); err != nil || off.Triaging() {
		t.Fatal(err)
	}
	agent := func(key string, weight int) Criterion {
		return Criterion{Key: key, Name: key, Weight: weight, Source: CriterionAgent}
	}
	field := func(change func(*Criterion)) Criterion {
		c := Criterion{Key: "reach", Name: "Alcance", Weight: 100, Source: CriterionField, Field: "Custom.Alcance", Scale: ScalePercent}
		change(&c)
		return c
	}
	for why, change := range map[string]func(*Product){
		"Azure DevOps":         func(p *Product) { p.Provider = "github" },
		"só de referência":     func(p *Product) { p.ReferenceOnly = true },
		"endereço do quadro":   func(p *Product) { p.Triage.Filter = "  " },
		"uma linha só":         func(p *Product) { p.Triage.Filter = "a\nb" },
		"limite diário":        func(p *Product) { p.Triage.DailyLimit = 501 },
		"precisam somar 100":   func(p *Product) { p.Triage.Criteria = []Criterion{agent("a", 60), agent("b", 30)} },
		"inválido ou repetido": func(p *Product) { p.Triage.Criteria = []Criterion{agent("a", 50), agent("a", 50)} },
		"minúsculas":           func(p *Product) { p.Triage.Criteria = []Criterion{agent("Impacto 1", 100)} },
		"peso":                 func(p *Product) { p.Triage.Criteria = []Criterion{agent("a", 0), agent("b", 100)} },
		"vem do agente": func(p *Product) {
			p.Triage.Criteria = []Criterion{{Key: "a", Name: "A", Weight: 100, Source: "humano"}}
		},
		"nome de referência": func(p *Product) {
			p.Triage.Criteria = []Criterion{field(func(c *Criterion) { c.Field = "Alcance do pedido" })}
		},
		"mais de um critério": func(p *Product) {
			a, b := field(func(c *Criterion) { c.Weight = 50 }), field(func(c *Criterion) { c.Weight, c.Key = 50, "outro" })
			p.Triage.Criteria = []Criterion{a, b}
		},
		"quatro limites": func(p *Product) {
			p.Triage.Criteria = []Criterion{field(func(c *Criterion) { c.Bands = []int{50} })}
		},
		"ordem crescente": func(p *Product) {
			p.Triage.Criteria = []Criterion{field(func(c *Criterion) { c.Bands = []int{20, 20, 60, 80} })}
		},
		"opções com nota": func(p *Product) {
			p.Triage.Criteria = []Criterion{field(func(c *Criterion) { c.Scale = ScaleOptions })}
		},
		"nota de 1 a 5": func(p *Product) {
			p.Triage.Criteria = []Criterion{field(func(c *Criterion) { c.Scale, c.Options, c.Default = ScaleOptions, map[string]int{"low": 0}, "low" })}
		},
		"valor padrão": func(p *Product) {
			p.Triage.Criteria = []Criterion{field(func(c *Criterion) { c.Default = "muito" })}
		},
		"a escala": func(p *Product) {
			p.Triage.Criteria = []Criterion{field(func(c *Criterion) { c.Scale = "estrelas" })}
		},
	} {
		p := triageProduct()
		change(&p)
		if err := validateTriage(&p); err == nil || !strings.Contains(err.Error(), why) {
			t.Fatal(why, err)
		}
	}
}

// A field of the card becomes a grade from 1 to 5: a percentage by its bands, a value of a list
// by the grade registered for it, whatever the case.
func TestFieldGrades(t *testing.T) {
	c := DefaultCriteria()
	reach, cluster := c[1], c[2]
	for raw, want := range map[string]int{"0": 1, "20": 1, "20,5": 2, "40": 2, "50": 3, " 60 ": 3, "61%": 4, "80": 4, "80.1": 5, "100": 5} {
		if got, ok := reach.fieldGrade(raw); !ok || got != want {
			t.Fatal(raw, got, ok)
		}
	}
	for _, raw := range []string{"", "-1", "101", "metade", "NaN"} {
		if _, ok := reach.fieldGrade(raw); ok {
			t.Fatal("accepted", raw)
		}
	}
	for raw, want := range map[string]int{"low": 1, "Medium": 3, " HIGH ": 5} {
		if got, ok := cluster.fieldGrade(raw); !ok || got != want {
			t.Fatal(raw, got, ok)
		}
	}
	if _, ok := cluster.fieldGrade("estratégico"); ok {
		t.Fatal("unknown option accepted")
	}
}

// The controller computes the score: the grades of the agent, the fields of the card (the default
// when the card has none, marked) and the weights, with the effort inverted. A human changes only
// the grades of the agent, and a field that changes in the card recomputes the score.
func TestTriageScore(t *testing.T) {
	criteria := DefaultCriteria()
	report := &TriageReport{Alternative: Alternative{Exists: AlternativeNo}, Grades: []AgentGrade{{Criterion: "impact", Grade: 4, Reason: " Destrava o fechamento. "}, {Criterion: " Effort ", Grade: 2, Reason: "Uma tela."}, {Criterion: "reach", Grade: 5, Reason: "ignorada"}}}
	grades, score, err := ScoreTriage(criteria, report, map[string]string{"Custom.Alcance": "80", "Custom.Cluster_de_cliente": "Medium"})
	// impact 4 (30) + reach 80 = grade 4 (22,5) + cluster medium = 3 (10) + effort 2, inverse (7,5).
	if err != nil || score != 70 || len(grades) != 4 || grades[0].Reason != "Destrava o fechamento." || grades[1].Grade != 4 || grades[1].Defaulted || grades[1].Value != "80" || grades[2].Grade != 3 || grades[3].Points() != 7.5 {
		t.Fatal(score, grades, err)
	}
	// Without the fields, or with a value out of the scale, the default of the criterion counts.
	grades, score, err = ScoreTriage(criteria, report, map[string]string{"Custom.Alcance": "muitos"})
	if err != nil || score != 72.5 || !grades[1].Defaulted || grades[1].Value != "50" || grades[1].Grade != 3 || !grades[2].Defaulted || grades[2].Grade != 5 {
		t.Fatal(score, grades, err)
	}
	result := &TriageResult{Grades: grades, Score: score}
	// The limits: every grade at its best is 100, at its worst zero.
	best := &TriageReport{Grades: []AgentGrade{{Criterion: "impact", Grade: 5}, {Criterion: "effort", Grade: 1}}}
	if _, score, _ = ScoreTriage(criteria, best, map[string]string{"Custom.Alcance": "100", "Custom.Cluster_de_cliente": "high"}); score != 100 {
		t.Fatal(score)
	}
	worst := &TriageReport{Grades: []AgentGrade{{Criterion: "impact", Grade: 1}, {Criterion: "effort", Grade: 5}}}
	if _, score, _ = ScoreTriage(criteria, worst, map[string]string{"Custom.Alcance": "0", "Custom.Cluster_de_cliente": "low"}); score != 0 {
		t.Fatal(score)
	}
	if _, _, err = ScoreTriage(criteria, &TriageReport{Grades: report.Grades[:1]}, nil); err == nil || !strings.Contains(err.Error(), "effort") {
		t.Fatal(err)
	}
	for why, changes := range map[string]map[string]int{"ao menos uma nota": {}, "altere o card": {"reach": 5}, "de 1 a 5": {"impact": 6}, "desconhecido": {"urgencia": 3}} {
		if err = result.ChangeGrades(changes, "motivo", "ana"); err == nil || !strings.Contains(err.Error(), why) || result.Score != 72.5 {
			t.Fatal(why, err, result.Score)
		}
	}
	if err = result.ChangeGrades(map[string]int{"impact": 5}, "Obrigação legal.", "ana"); err != nil || result.Score != 82.5 || result.Grades[0].ChangedBy != "ana" || result.Grades[0].Reason != "Obrigação legal." {
		t.Fatal(err, result)
	}
	// The card got its fields: only the grades of field change, the one of the human stays.
	result.Refield(criteria, map[string]string{"Custom.Alcance": "10", "Custom.Cluster_de_cliente": "low"})
	if result.Score != 47.5 || result.Grades[0].Grade != 5 || result.Grades[0].ChangedBy != "ana" || result.Grades[1].Grade != 1 || result.Grades[1].Defaulted || result.Grades[2].Grade != 1 {
		// impact 5 (40) + reach 10 = grade 1 (0) + cluster low (0) + effort 2, inverse (7,5).
		t.Fatal(result)
	}
}

// The answer of a triage has the alternative and the grades; it never asks for corrections, and
// a card that cannot be triaged is blocked without them.
func TestTriageReport(t *testing.T) {
	ok := &TriageReport{Alternative: Alternative{Exists: AlternativeNo}, Grades: []AgentGrade{{Criterion: "impact", Grade: 3, Reason: "r"}}}
	if err := ValidateReport("", Triage, Report{Verdict: "passed", Summary: "s", Triage: ok}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateReport("", Triage, Report{Verdict: "blocked", Summary: "Não é deste produto."}); err != nil {
		t.Fatal(err)
	}
	for why, r := range map[string]Report{
		"não pede correções":   {Verdict: "changes_requested", Summary: "s", Triage: ok},
		"parecer estruturado":  {Verdict: "passed", Summary: "s"},
		"no, partial ou yes":   {Verdict: "passed", Summary: "s", Triage: &TriageReport{Alternative: Alternative{Exists: "talvez"}}},
		"onde fica e como":     {Verdict: "passed", Summary: "s", Triage: &TriageReport{Alternative: Alternative{Exists: AlternativeYes, What: "Relatório de vendas"}}},
		"não atende":           {Verdict: "passed", Summary: "s", Triage: &TriageReport{Alternative: Alternative{Exists: AlternativePartial, What: "a", Where: "b", How: "c"}}},
		"valor de 1 a 5":       {Verdict: "passed", Summary: "s", Triage: &TriageReport{Alternative: Alternative{Exists: AlternativeNo}, Grades: []AgentGrade{{Criterion: "impact", Grade: 9, Reason: "r"}}}},
		"identificador e o mo": {Verdict: "passed", Summary: "s", Triage: &TriageReport{Alternative: Alternative{Exists: AlternativeNo}, Impacted: []Impacted{{Product: "erp"}}}},
	} {
		if err := ValidateReport("", Triage, r); err == nil || !strings.Contains(err.Error(), why) {
			t.Fatal(why, err)
		}
	}
}

// The cards waiting for a decision come first, by score; then the queue in its order, the
// failures and, last, the decided ones.
func TestIntakeOrder(t *testing.T) {
	scored := func(id string, score float64) Intake {
		return Intake{ID: id, Status: IntakeTriaged, Triage: &TriageResult{Score: score}}
	}
	list := []Intake{
		{ID: "rejeitado", Status: IntakeRejected},
		{ID: "fila-2", Status: IntakeNew, QueuedAt: "2026-01-02T00:00:00Z"},
		scored("baixo", 40),
		{ID: "falhou", Status: IntakeFailed},
		{ID: "fila-1", Status: IntakeNew, QueuedAt: "2026-01-01T00:00:00Z"},
		scored("alto", 90),
		{ID: "triando", Status: IntakeRunning},
	}
	SortIntakes(list)
	got := []string{}
	for _, in := range list {
		got = append(got, in.ID)
	}
	if strings.Join(got, " ") != "alto baixo triando fila-1 fila-2 falhou rejeitado" {
		t.Fatal(got)
	}
	card := IntakeCard{Provider: "azure", Base: "https://dev.azure.com/acme", ID: 7}
	if card.Key() != CardKey("azure", "https://dev.azure.com/acme", 7) {
		t.Fatal(card.Key())
	}
}

// Rescore applies the criteria of now to a finished triage: weights, scales and inversions of now,
// the grades of the agent (and the human who changed one) as they were, a removed criterion out of
// the score. A criterion of the agent without a grade is never invented.
func TestRescoreUsesTheCriteriaOfNow(t *testing.T) {
	criteria := DefaultCriteria()
	fields := map[string]string{"Custom.Alcance": "80", "Custom.Cluster_de_cliente": "medium"}
	grades, score, err := ScoreTriage(criteria, &TriageReport{Grades: []AgentGrade{{Criterion: "impact", Grade: 4, Reason: "r"}, {Criterion: "effort", Grade: 2, Reason: "r"}}}, fields)
	if err != nil || score != 70 {
		t.Fatal(score, err)
	}
	grades[0].ChangedBy = "Ana"
	before := TriageResult{Summary: "s", Grades: grades, Score: score}
	now := DefaultCriteria()
	now[0].Weight, now[2].Weight = 30, 30
	got, missing := Rescore(before, now, fields)
	if len(missing) != 0 || got.Score != 67.5 || got.Grades[0].Weight != 30 || got.Grades[0].ChangedBy != "Ana" || got.Summary != "s" || before.Score != 70 || before.Grades[0].Weight != 40 {
		t.Fatalf("%+v %v %+v", got, missing, before)
	}
	// Without the effort (removed) and with the reach weighing 40: impact 4 of 30, reach 4 of 40,
	// cluster 3 of 30.
	removed := []Criterion{now[0], now[1], now[2]}
	removed[1].Weight = 40
	if got, missing = Rescore(before, removed, fields); len(missing) != 0 || len(got.Grades) != 3 || got.Score != 22.5+30+15 {
		t.Fatal(got.Score, missing)
	}
	created := append(DefaultCriteria(), Criterion{Key: "risk", Name: "Risco", Weight: 10, Source: CriterionAgent})
	if got, missing = Rescore(before, created, fields); strings.Join(missing, ",") != "Risco" || got.Score != 70 || len(got.Grades) != 4 {
		t.Fatal(got, missing)
	}
	// A key that changed is another criterion: the old grade is not carried over.
	renamed := DefaultCriteria()
	renamed[0].Key = "valor"
	if _, missing = Rescore(before, renamed, fields); strings.Join(missing, ",") != "Impacto" {
		t.Fatal(missing)
	}
}

// What changed in the criteria, as the events of the cards tell it: only what changes a score.
func TestCriteriaChanges(t *testing.T) {
	before, after := DefaultCriteria(), DefaultCriteria()
	if got := CriteriaChanges(before, after); len(got) != 0 {
		t.Fatal(got)
	}
	after[0].Name, after[0].Guide = "Impacto no negócio", "outra régua em texto"
	if got := CriteriaChanges(before, after); len(got) != 0 {
		t.Fatal(got)
	}
	after[0].Weight, after[1].Weight = 50, 20
	after[2].Options = map[string]int{"low": 1, "medium": 2, "high": 5}
	after = append(after[:3], Criterion{Key: "risk", Name: "Risco", Weight: 10, Source: CriterionAgent})
	got := strings.Join(CriteriaChanges(before, after), "; ")
	if got != "Impacto no negócio: peso de 40% para 50%; Alcance: peso de 30% para 20%; Cluster de cliente: régua alterada; Risco: critério novo, peso 10%; Esforço: critério removido" {
		t.Fatal(got)
	}
}

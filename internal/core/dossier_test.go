package core

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
)

var dossierNow = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

func goodDossier() *Dossier {
	d := &Dossier{
		Impact:       DossierImpact{Clients: "12 clientes", Share: "4% da base", Period: "últimos 12 meses"},
		Proposal:     DossierProposal{Text: "Acrescentar o filtro.", Discarded: []DiscardedOption{{Option: "Relatório novo", Reason: "Repete o que existe."}}},
		UserStory:    UserStory{Who: "vendedor", What: "filtrar", Why: "achar o pedido"},
		Requirements: []string{"Filtrar por data."}, AcceptanceCriteria: []string{"A lista mostra só o período."}, Routines: []string{"Lista de pedidos"}, Risks: []string{"Consulta mais lenta."},
		Classification: DossierClass{Action: ClassBacklog, Reason: "Vários clientes pediram."},
		Nature:         DossierNature{Kind: NatureImprove, Reason: "Não há norma."},
		Effort:         DossierEffort{Text: "Parecido com um pedido anterior."},
		Questions:      []ClientQuestion{{Question: "Qual período?", Known: "Usa o mês.", Changes: "O padrão do filtro."}},
	}
	for _, topic := range DossierTopics {
		a := DossierAnswer{Topic: topic, Text: "Resposta.", Sources: []DossierSource{{Kind: SourceTicket, Ref: "chamado 10"}}}
		switch topic {
		case "current":
			a.Sources = append(a.Sources, DossierSource{Kind: SourceScreen, Ref: "Lista", File: "telas/lista.png"})
		case "benchmark":
			a.Sources = []DossierSource{{Kind: SourceWeb, Ref: "Sistema A", URL: "https://a.example/doc", ConsultedAt: "2026-12-24"}, {Kind: SourceWeb, Ref: "Sistema B", URL: "https://b.example/doc", ConsultedAt: "2026-12-24"}}
		case "client":
			a.Sources = nil
		}
		d.Answers = append(d.Answers, a)
	}
	return d
}

func answerOf(d *Dossier, topic string) *DossierAnswer {
	for i := range d.Answers {
		if d.Answers[i].Topic == topic {
			return &d.Answers[i]
		}
	}
	return nil
}

func TestDossierForm(t *testing.T) {
	if got := ValidateDossier(goodDossier(), dossierNow); len(got) != 0 {
		t.Fatal(got)
	}
	legal := func(s DossierSource) func(*Dossier) {
		return func(d *Dossier) {
			s.Kind, s.Ref = SourceLegal, "Norma 1"
			answerOf(d, "dependencies").Sources = []DossierSource{s}
		}
	}
	for want, change := range map[string]func(*Dossier){
		"falta a resposta de journey":    func(d *Dossier) { d.Answers = append(d.Answers[:4], d.Answers[5:]...) },
		"aparece mais de uma vez":        func(d *Dossier) { d.Answers = append(d.Answers, d.Answers[0]) },
		"tópico desconhecido":            func(d *Dossier) { d.Answers[0].Topic = "x" },
		"está sem texto":                 func(d *Dossier) { d.Answers[0].Text = " " },
		"está sem fonte":                 func(d *Dossier) { d.Answers[1].Sources = nil },
		"tipo de fonte desconhecido":     func(d *Dossier) { d.Answers[1].Sources[0].Kind = "x" },
		"falta a referência":             func(d *Dossier) { d.Answers[1].Sources[0].Ref = "" },
		"endereço https":                 legal(DossierSource{URL: "http://a.example", ConsultedAt: "2026-12-24", EffectiveDate: "2027-01-01"}),
		"falta a data da consulta":       legal(DossierSource{URL: "https://a.example", EffectiveDate: "2027-01-01"}),
		"falta a data de vigência":       legal(DossierSource{URL: "https://a.example", ConsultedAt: "2026-12-24"}),
		"AAAA-MM-DD":                     legal(DossierSource{URL: "https://a.example", ConsultedAt: "24/12/2026", EffectiveDate: "2027-01-01"}),
		"está no futuro":                 legal(DossierSource{URL: "https://a.example", ConsultedAt: "2026-12-29", EffectiveDate: "2027-01-01"}),
		"cite em file":                   func(d *Dossier) { answerOf(d, "current").Sources[1].File = "notas.txt" },
		"falta ao menos uma captura":     func(d *Dossier) { answerOf(d, "current").Sources = answerOf(d, "current").Sources[:1] },
		"ao menos dois sistemas":         func(d *Dossier) { answerOf(d, "benchmark").Sources = answerOf(d, "benchmark").Sources[:1] },
		"impact.period está vazio":       func(d *Dossier) { d.Impact.Period = "" },
		"classification precisa":         func(d *Dossier) { d.Classification.Action = "x" },
		"nature precisa":                 func(d *Dossier) { d.Nature.Reason = "" },
		"cita a norma em fonte oficial":  func(d *Dossier) { d.Nature.Kind = NatureLegal },
		"proposal.text está vazio":       func(d *Dossier) { d.Proposal.Text = "" },
		"proposal.discarded está vazio":  func(d *Dossier) { d.Proposal.Discarded = nil },
		"user_story precisa":             func(d *Dossier) { d.UserStory.Why = "" },
		"requirements está vazio":        func(d *Dossier) { d.Requirements = nil },
		"requirements[0] está vazio":     func(d *Dossier) { d.Requirements = []string{""} },
		"acceptance_criteria está vazio": func(d *Dossier) { d.AcceptanceCriteria = nil },
		"routines está vazio":            func(d *Dossier) { d.Routines = nil },
		"risks está vazio":               func(d *Dossier) { d.Risks = nil },
		"effort.text está vazio":         func(d *Dossier) { d.Effort.Text = "" },
		"questions[0] precisa":           func(d *Dossier) { d.Questions[0].Changes = "" },
		"databases[0].name precisa": func(d *Dossier) {
			d.Databases = []DossierDatabase{{Name: `servidor:C:\dados\CENARIO.FDB`, Check: "c", Result: "r", Steps: "s"}}
		},
		"databases[0] precisa da consulta": func(d *Dossier) { d.Databases = []DossierDatabase{{Name: "CENARIO", Steps: "s"}} },
		"databases[0].steps está vazio":    func(d *Dossier) { d.Databases = []DossierDatabase{{Name: "CENARIO", Check: "c", Result: "r"}} },
		"gaps[0] precisa":                  func(d *Dossier) { d.Gaps = []DossierGap{{What: "Uso"}} },
		"passa de":                         func(d *Dossier) { d.Answers[0].Text = strings.Repeat("a", maxDossierText+1) },
		"mais de 80 itens":                 func(d *Dossier) { d.Risks = strings.Split(strings.Repeat("a ", 81)+"a", " ") },
	} {
		d := goodDossier()
		change(d)
		if got := strings.Join(ValidateDossier(d, dossierNow), "\n"); !strings.Contains(got, want) {
			t.Errorf("%s: %q", want, got)
		}
	}
	if got := ValidateDossier(nil, dossierNow); len(got) != 1 {
		t.Fatal(got)
	}
}

// Everything wrong comes at once, and no refusal repeats what the dossier says (it may name a client).
func TestDossierRefusalsComeTogetherWithoutItsTexts(t *testing.T) {
	d := goodDossier()
	d.Answers[1].Text, d.Answers[1].Sources = "Cliente Fulano reclamou", nil
	d.Requirements, d.Nature.Kind, d.Answers[0].Sources[0].Kind = nil, "Fulano", "Fulano"
	got := ValidateDossier(d, dossierNow)
	if len(got) != 4 || strings.Contains(strings.Join(got, " "), "Fulano") {
		t.Fatal(len(got), got)
	}
	// So do the grades and the alternative.
	problems := TriageProblems(DefaultCriteria(), &TriageReport{Alternative: Alternative{Exists: AlternativePartial}, Grades: []AgentGrade{{Criterion: "impact", Grade: 9, Reason: "x"}}})
	if len(problems) != 4 || !strings.Contains(problems[3], "effort") {
		t.Fatal(problems)
	}
}

// A source that is down is a declared gap, and a request to cancel has nothing to build.
func TestDossierGapsAndCancelAreValid(t *testing.T) {
	d := goodDossier()
	for i := range d.Answers {
		d.Answers[i].Sources, d.Answers[i].Gap = nil, "A fonte não respondeu."
	}
	d.Impact, d.Nature.Kind = DossierImpact{}, NatureLegal
	if got := ValidateDossier(d, dossierNow); len(got) != 0 || d.GapCount() != 9 {
		t.Fatal(got, d.GapCount())
	}
	d = goodDossier()
	d.Classification.Action = ClassCancel
	d.Proposal, d.UserStory, d.Requirements, d.AcceptanceCriteria, d.Routines, d.Risks = DossierProposal{}, UserStory{}, nil, nil, nil, nil
	if got := ValidateDossier(d, dossierNow); len(got) != 0 {
		t.Fatal(got)
	}
}

// Only the public name of a database outside the catalog enters the dossier, and the refusal does
// not repeat what came instead.
func TestDossierDatabasesOnlyByName(t *testing.T) {
	database := func(name string) []string {
		d := goodDossier()
		d.Databases = []DossierDatabase{{Name: name, Check: "select nome", Result: "CENARIO", Steps: "Abrir o pedido 1."}}
		return ValidateDossier(d, dossierNow)
	}
	for _, name := range []string{"CENARIO", "CENARIO_01.FDB"} {
		if got := database(name); len(got) != 0 {
			t.Error(name, got)
		}
	}
	for _, name := range []string{"", "10.0.0.9:/dados/CENARIO.FDB", `\\servidor\bases\CENARIO.FDB`, "/dados/CENARIO", "sysdba:senha123", "sysdba/senha123@servidor", "CENARIO.FDB (no servidor 10.0.0.9)", "a base do chamado"} {
		if got := database(name); len(got) != 1 || name != "" && strings.Contains(got[0], name) {
			t.Error(name, got)
		}
	}
}

func TestEvidenceName(t *testing.T) {
	for in, want := range map[string]string{
		"robo/a.png": "robo/a.png", `C:\w\out\robo\a.png`: "robo/a.png", "/out/robo/a.png": "robo/a.png", "./a.png": "a.png",
		"../a.png": "", "a/../../b.png": "", "/etc/a.png": "", `D:\a.png`: "", "": "", ".": "",
	} {
		if got := EvidenceName(in); got != want {
			t.Errorf("%q: %q, not %q", in, got, want)
		}
	}
}

// The deep triage is off until someone turns it on, with the internet on, six hours and two at
// once; a save that does not know it keeps it.
func TestDeepTriageRegistration(t *testing.T) {
	p := triageProduct()
	if err := validateTriage(&p); err != nil || p.DeepTriaging() || p.Triage.Deep != nil {
		t.Fatal(err)
	}
	old := p
	old.Triage = &TriageConfig{}
	*old.Triage = *p.Triage
	old.Triage.Deep = &DeepTriage{Enabled: true}
	if err := validateTriage(&old); err != nil || !old.DeepTriaging() || !old.Triage.Deep.Web() || old.Triage.Deep.TimeoutMinutes != 360 || old.Triage.Deep.MaxParallel != 2 {
		t.Fatal(err, old.Triage.Deep)
	}
	KeepDeepTriage(&p, old)
	if !p.DeepTriaging() {
		t.Fatal("a save without the section lost it")
	}
	off := false
	p.Triage.Deep = &DeepTriage{Enabled: true, WebSearch: &off}
	if err := validateTriage(&p); err != nil || p.Triage.Deep.Web() {
		t.Fatal(err)
	}
	for _, d := range []DeepTriage{{TimeoutMinutes: 14}, {TimeoutMinutes: MaxDeepMinutes + 1}, {MaxParallel: 9}, {MaxParallel: -1}} {
		p.Triage.Deep = &d
		if validateTriage(&p) == nil {
			t.Error("accepted", d)
		}
	}
}

// What the triage of decision 36 recorded reads and writes as before.
func TestTriageRecordsBeforeTheDeepOne(t *testing.T) {
	for _, v := range []any{Intake{ID: "a", Status: IntakeTriaged, Triage: &TriageResult{RunID: "r"}, Decision: &IntakeDecision{}, Write: &CardWrite{}}, TriageConfig{Enabled: true}, Run{ID: "r"}, TriageReport{}} {
		b, _ := json.Marshal(v)
		for _, field := range []string{"deep", "rounds", "concluded", "explicit", "gaps\":0", "partial", "classification", "nature", "triage_mode", "usage", "dossier"} {
			if strings.Contains(string(b), `"`+field) && !(field == "deep" && strings.Contains(string(b), "deepen")) {
				t.Errorf("%s in %s", field, b)
			}
		}
	}
	list := []Intake{{ID: "1", Status: IntakeConcluded}, {ID: "2", Status: IntakeNew}, {ID: "3", Status: IntakeTriaged}}
	SortIntakes(list)
	if list[0].ID != "3" || list[2].ID != "1" || !list[2].Decided() {
		t.Fatal(list)
	}
}

func TestUsageTotal(t *testing.T) {
	usd := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		name  string
		list  []RunUsage
		turns int
		cost  *float64
	}{
		// The reopened conversation informs the cost so far: the correction does not count twice.
		{"reopened, accumulated", []RunUsage{{Phase: "execution", Turns: 41, CostUSD: usd(5.24)}, {Phase: "repair", Turns: 2, CostUSD: usd(5.88)}}, 43, usd(5.88)},
		{"two corrections, accumulated", []RunUsage{{Turns: 41, CostUSD: usd(5.24)}, {Turns: 2, CostUSD: usd(5.88)}, {Turns: 1, CostUSD: usd(6.1)}}, 44, usd(6.1)},
		{"the same cost again", []RunUsage{{Turns: 5, CostUSD: usd(1.5)}, {Turns: 1, CostUSD: usd(1.5)}}, 6, usd(1.5)},
		// The count started again: the opening informs only itself, and is added.
		{"count started again", []RunUsage{{Turns: 10, CostUSD: usd(1.5)}, {Turns: 2, CostUSD: usd(0.25)}}, 12, usd(1.75)},
		{"started again, then accumulated", []RunUsage{{Turns: 10, CostUSD: usd(1.5)}, {Turns: 2, CostUSD: usd(0.25)}, {Turns: 1, CostUSD: usd(1.9)}}, 13, usd(1.9)},
		// The opening cut by the time informs nothing; the partial delivery informs what it knows.
		{"unknown, then known", []RunUsage{{Phase: "execution"}, {Phase: "partial", Turns: 3, CostUSD: usd(3)}}, 3, usd(3)},
		{"known, then unknown", []RunUsage{{Turns: 4, CostUSD: usd(2)}, {Turns: 1}}, 5, usd(2)},
		{"one opening", []RunUsage{{Turns: 7, CostUSD: usd(0)}}, 7, usd(0)},
		{"nothing informed", []RunUsage{{Turns: 3}}, 3, nil},
		{"no opening", nil, 0, nil},
	} {
		turns, cost := UsageTotal(c.list)
		if turns != c.turns || (cost == nil) != (c.cost == nil) || (cost != nil && math.Abs(*cost-*c.cost) > 1e-9) {
			t.Errorf("%s: %d turns and %v, want %d and %v", c.name, turns, cost, c.turns, c.cost)
		}
	}
	// The list is not changed: each opening stays as the harness informed it.
	list := []RunUsage{{Turns: 1, CostUSD: usd(1)}, {Turns: 1, CostUSD: usd(2)}}
	if _, cost := UsageTotal(list); *cost != 2 || *list[0].CostUSD != 1 || *list[1].CostUSD != 2 {
		t.Fatal("the openings were changed", *list[0].CostUSD, *list[1].CostUSD)
	}
}

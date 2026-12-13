package core

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func unv(criterion, needs string) Unverifiable {
	return Unverifiable{Criterion: criterion, Needs: needs, Tried: "rodei a rotina com um dublê", Proven: "o texto enviado à impressora"}
}

// The declaration takes only the closed list, with the texts and under the limits: over a limit
// is refused, never cut; needs is written as the list has it.
func TestValidateUnverifiable(t *testing.T) {
	ok := []Unverifiable{unv("Imprime o cupom na impressora fiscal.", " Physical_Peripheral ")}
	if err := ValidateUnverifiable(ok); err != nil || ok[0].Needs != NeedPeripheral {
		t.Fatalf("%v %q", err, ok[0].Needs)
	}
	if err := ValidateUnverifiable(nil); err != nil {
		t.Fatal(err)
	}
	many := make([]Unverifiable, MaxUnverifiable+1)
	for i := range many {
		many[i] = unv("critério", NeedDevice)
	}
	long := unv(strings.Repeat("a", MaxUnverifiableText+1), NeedDevice)
	for name, list := range map[string][]Unverifiable{
		"needs out of the list": {unv("x", "printer")},
		"no criterion":          {unv(" ", NeedDevice)},
		"no tried":              {{Criterion: "x", Needs: NeedDevice}},
		"too many":              many,
		"too long":              {long},
	} {
		if err := ValidateUnverifiable(list); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
	// In a report: the stages that declare check it in any verdict; the others never see it.
	r := Report{Verdict: "blocked", Summary: "falta a impressora", Unverifiable: []Unverifiable{unv("x", "scanner")}}
	if err := ValidateReport(Bug, Testing, r); err == nil || !strings.HasPrefix(err.Error(), "parecer inválido") {
		t.Fatal(err)
	}
	r.Unverifiable[0].Needs = NeedPeripheral
	if err := ValidateReport(Bug, Testing, r); err != nil {
		t.Fatal(err)
	}
	for _, s := range []Stage{Analysis, Publish} {
		if DeclaresUnverifiable(s) {
			t.Fatalf("%s declares", s)
		}
	}
}

// A criterion is the same when its needs and its words are, whatever the case, the spaces and the
// final period; an accepted one is never declared again, a passed report with a new one is not an
// approval.
func TestDeclareAndDecideUnverifiable(t *testing.T) {
	d := Demand{ID: "d1", Stage: Testing}
	added := DeclareUnverifiable(&d, Testing, "r1", "a1", []Unverifiable{unv("Imprime o cupom.", NeedPeripheral), unv("Lê o código no coletor", NeedDevice)})
	if len(added) != 2 || d.Unverifiable.Stage != Testing || d.Unverifiable.RunID != "r1" || !UnverifiableUndecided(d) {
		t.Fatalf("%+v", d.Unverifiable)
	}
	msg := UnverifiableMessage(d)
	if !strings.Contains(msg, "etapa de teste") || !strings.Contains(msg, "2 critério(s)") || !strings.Contains(msg, NeedNames[NeedPeripheral]) {
		t.Fatal(msg)
	}
	if got := NeedsInMessage(msg); strings.Join(got, ",") != NeedDevice+","+NeedPeripheral {
		t.Fatalf("%v", got)
	}
	// A need written inside a criterion is never read as one.
	if got := NeedsInMessage("A etapa de teste não tem como verificar: “" + NeedNames[NeedProductionData] + "”. Falta: " + NeedNames[NeedDevice] + "."); strings.Join(got, ",") != NeedDevice {
		t.Fatalf("%v", got)
	}

	if _, err := DecideUnverifiable(&d, []string{UnverifiableAccept}, "", "Ana"); err == nil {
		t.Fatal("one choice for two items accepted")
	}
	if _, err := DecideUnverifiable(&d, []string{UnverifiableAccept, "skip"}, "", "Ana"); err == nil {
		t.Fatal("a choice out of the list accepted")
	}
	if _, err := DecideUnverifiable(&d, []string{UnverifiableAccept, UnverifiableInsist}, " ", "Ana"); err == nil {
		t.Fatal("insist without a guidance accepted")
	}
	event, err := DecideUnverifiable(&d, []string{UnverifiableAccept, UnverifiableInsist}, "Use o simulador do coletor.", "Ana")
	if err != nil || !strings.Contains(event, "por Ana") || !strings.Contains(event, "Orientação: Use o simulador") {
		t.Fatal(event, err)
	}
	if UnverifiableUndecided(d) || !HumanCheck(d) || len(AcceptedUnverifiable(d)) != 1 || len(InsistedUnverifiable(d)) != 1 {
		t.Fatalf("%+v", d.Unverifiable.Items)
	}
	if _, err := DecideUnverifiable(&d, nil, "", "Ana"); err == nil {
		t.Fatal("decided with nothing pending")
	}

	// The accepted item, repeated with other case and spaces, is not new; the insisted one is.
	again := []Unverifiable{unv("  imprime o CUPOM ", " physical_peripheral"), unv("Lê o código no coletor", NeedDevice)}
	if n := NotAccepted(d, again); len(n) != 1 || n[0].Needs != NeedDevice {
		t.Fatalf("%+v", n)
	}
	// The same words under another need are another criterion.
	if n := NotAccepted(d, []Unverifiable{unv("Imprime o cupom.", NeedDevice)}); len(n) != 1 {
		t.Fatalf("%+v", n)
	}
	// Declared again, the insisted item is replaced by a new undecided one; the accepted one stays.
	added = DeclareUnverifiable(&d, Review, "r2", "a2", again)
	if len(added) != 1 || len(d.Unverifiable.Items) != 2 || d.Unverifiable.Stage != Review {
		t.Fatalf("%+v", d.Unverifiable.Items)
	}
	if p := PendingUnverifiable(d); len(p) != 1 || p[0].Stage != Review || p[0].Needs != NeedDevice {
		t.Fatalf("%+v", p)
	}
	if a := AcceptedUnverifiable(d); len(a) != 1 || a[0].By != "Ana" {
		t.Fatalf("%+v", a)
	}
}

// The prompt of the stages after an acceptance lists the accepted items, with who and when; an
// insisted one, with the guidance, goes to the stage that declared and the ones after it.
func TestUnverifiableSection(t *testing.T) {
	d := Demand{ID: "d1"}
	if UnverifiableSection(d, Testing) != "" {
		t.Fatal("a section without a declaration")
	}
	DeclareUnverifiable(&d, Testing, "r1", "a1", []Unverifiable{unv("Imprime o cupom.", NeedPeripheral), unv("Lê o código", NeedDevice)})
	if UnverifiableSection(d, Testing) != "" {
		t.Fatal("undecided items in the prompt")
	}
	if _, err := DecideUnverifiable(&d, []string{UnverifiableAccept, UnverifiableInsist}, "Use o simulador.", "Ana"); err != nil {
		t.Fatal(err)
	}
	s := UnverifiableSection(d, Testing)
	for _, want := range []string{"CRITÉRIOS ACEITOS SEM VERIFICAÇÃO NESTA PLATAFORMA", "criterion: Imprime o cupom.", "needs: physical_peripheral", "aceito por Ana", "CRITÉRIOS EM QUE UM HUMANO INSISTIU", "Orientação: Use o simulador."} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in %s", want, s)
		}
	}
	if s := UnverifiableSection(d, Development); !strings.Contains(s, "ACEITOS") || strings.Contains(s, "INSISTIU") {
		t.Fatal(s)
	}
	if s := UnverifiableSection(d, Review); !strings.Contains(s, "INSISTIU") {
		t.Fatal(s)
	}
	for _, st := range []Stage{Analysis, Publish} {
		if UnverifiableSection(d, st) != "" {
			t.Fatalf("%s got the section", st)
		}
	}
}

// The PR/MR and the card say what was not verified, why, what was tried and proven, how to check
// and who accepted.
func TestHumanCheckTexts(t *testing.T) {
	d := Demand{ID: "d1", Title: "Cupom"}
	if HumanCheck(d) || HumanCheckSection(d) != "" {
		t.Fatal("a demand without a declaration needs a human check")
	}
	DeclareUnverifiable(&d, Testing, "r1", "a1", []Unverifiable{{Criterion: "Imprime o cupom.", Needs: NeedPeripheral, Tried: "dublê da impressora"}})
	if _, err := DecideUnverifiable(&d, []string{UnverifiableAccept}, "", "Ana"); err != nil {
		t.Fatal(err)
	}
	sec := HumanCheckSection(d)
	for _, want := range []string{"## Não verificado pela plataforma", HumanCheckMark, "**Imprime o cupom.**", "Por quê: falta " + NeedNames[NeedPeripheral], "O que foi tentado: dublê da impressora", "O que foi comprovado: nada pôde", "Como conferir: Quem tem o periférico", "Aceito por Ana."} {
		if !strings.Contains(sec, want) {
			t.Fatalf("missing %q in %s", want, sec)
		}
	}
	text := HumanCheckText(d, "#42 Cupom", "PR/MR https://example.test/pr/1")
	if !strings.HasPrefix(text, "Praxis 2: "+HumanCheckMark) || !strings.Contains(text, "https://example.test/pr/1") || strings.Contains(text, "**") {
		t.Fatal(text)
	}
	if strings.ContainsAny(HumanCheckTag, ",;") {
		t.Fatal("the tag would be split by the card provider")
	}
}

// The stop is coordinated, decided by a decision of judgment with the permission of the other
// decisions, and its cause is the set of needs and the stage, never the free text.
func TestUnverifiableSituationAndCause(t *testing.T) {
	d := Demand{ID: "d1", Status: UnverifiablePending, Stage: Testing}
	if got := Classify(d, "", nil); got != SitUnverifiable || !got.Coordinated() || got.HumanOnly() {
		t.Fatalf("%q", got)
	}
	if RiskOf(ActDecideUnverifiable) != RiskJudgment || ActionPerm[ActDecideUnverifiable] != ActionPerm[ActDecidePreexisting] {
		t.Fatal("risk or permission")
	}
	if a := SituationActions(SitUnverifiable); !Contains(a, ActDecideUnverifiable) || Contains(a, ActDecidePreexisting) || Contains(a, ActGuide) {
		t.Fatalf("%v", a)
	}
	a := PrintStop(StopFacts{Kind: UnverifiablePending, Stage: Testing, Message: "A etapa de teste: “imprime o cupom”. Falta: x", Needs: []string{NeedPeripheral}})
	b := PrintStop(StopFacts{Kind: UnverifiablePending, Stage: Testing, Message: "Outro texto: “lê o boleto impresso”.", Needs: []string{NeedPeripheral}})
	c := PrintStop(StopFacts{Kind: UnverifiablePending, Stage: Testing, Needs: []string{NeedDevice}})
	e := PrintStop(StopFacts{Kind: UnverifiablePending, Stage: Review, Needs: []string{NeedPeripheral}})
	if a.Hash != b.Hash || a.Hash == c.Hash || a.Hash == e.Hash || a.Situation != SitUnverifiable || !strings.Contains(a.Text, "não verificável") {
		t.Fatalf("%+v %+v %+v %+v", a, b, c, e)
	}
	// Without the list, the needs come from the message, outside its quotes.
	DeclareUnverifiable(&d, Testing, "r1", "a1", []Unverifiable{unv("Imprime o cupom.", NeedPeripheral)})
	m := PrintStop(StopFacts{Kind: UnverifiablePending, Stage: Testing, Message: UnverifiableMessage(d)})
	if m.Hash != a.Hash {
		t.Fatalf("%+v %+v", m, a)
	}
}

// The coordinator recommends one choice per pending item; insisting needs the text. A rule acts
// only with high confidence and with the code of the demand done, whatever it says.
func TestUnverifiableCoordinationAndPolicy(t *testing.T) {
	ok := answer(SitUnverifiable, CoordAction{Action: ActDecideUnverifiable, DemandID: "d1", Choices: []string{UnverifiableAccept, UnverifiableAccept}, N: 3})
	if err := ValidateCoordination(ok, SitUnverifiable, "d1", 2); err != nil || ok.Recommendation.Action.N != 0 {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		act     CoordAction
		pending int
	}{
		"count":            {CoordAction{Action: ActDecideUnverifiable, DemandID: "d1", Choices: []string{UnverifiableAccept}}, 2},
		"value":            {CoordAction{Action: ActDecideUnverifiable, DemandID: "d1", Choices: []string{"ignore"}}, 1},
		"insist, no text":  {CoordAction{Action: ActDecideUnverifiable, DemandID: "d1", Choices: []string{UnverifiableInsist}}, 1},
		"nothing pending":  {CoordAction{Action: ActDecideUnverifiable, DemandID: "d1"}, 0},
		"other situation":  {CoordAction{Action: ActGuide, DemandID: "d1", Text: "Use o simulador."}, 1},
		"preexisting here": {CoordAction{Action: ActDecidePreexisting, DemandID: "d1", Choices: []string{"ignore"}}, 1},
	} {
		if err := ValidateCoordination(answer(SitUnverifiable, c.act), SitUnverifiable, "d1", c.pending); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
	insist := answer(SitUnverifiable, CoordAction{Action: ActDecideUnverifiable, DemandID: "d1", Choices: []string{UnverifiableInsist}, Text: "Use o simulador."})
	if err := ValidateCoordination(insist, SitUnverifiable, "d1", 1); err != nil {
		t.Fatal(err)
	}
	rec := CoordAction{Action: ActDecideUnverifiable, Choices: []string{UnverifiableAccept, UnverifiableInsist}}
	if !Agrees(rec, CoordAction{Action: ActDecideUnverifiable, Choices: []string{UnverifiableAccept, UnverifiableInsist}}) ||
		Agrees(rec, CoordAction{Action: ActDecideUnverifiable, Choices: []string{UnverifiableAccept, UnverifiableAccept}}) {
		t.Fatal("agrees")
	}

	rule := activeRule(SitUnverifiable, ActDecideUnverifiable, func(p *Policy) { p.Conditions.MinConfidence = "medium" })
	f := PolicyFacts{Situation: SitUnverifiable, Action: CoordAction{Action: ActDecideUnverifiable, Choices: []string{UnverifiableAccept}}, Confidence: "high", ProductID: "erp", Kind: Bug,
		Now: time.Date(2026, 12, 11, 15, 0, 0, 0, Zone()), OwnCode: true}
	if why := rule.Refuse(f); why != "" {
		t.Fatal(why)
	}
	f.Confidence = "medium"
	if why := rule.Refuse(f); !strings.Contains(why, "confiança alta") {
		t.Fatal(why)
	}
	f.Confidence, f.OwnCode = "high", false
	if why := rule.Refuse(f); !strings.Contains(why, "código próprio") {
		t.Fatal(why)
	}
}

// A demand saved before this change loads as before: no items, no mark, no write to the card.
func TestUnverifiableOldDocuments(t *testing.T) {
	var d Demand
	if err := json.Unmarshal([]byte(`{"id":"d1","status":"pr_open","stage":"publish"}`), &d); err != nil {
		t.Fatal(err)
	}
	if d.Unverifiable != nil || d.HumanCheck || d.CardCheck != nil || HumanCheck(d) || UnverifiableUndecided(d) {
		t.Fatalf("%+v", d)
	}
	b, err := json.Marshal(d)
	if err != nil || strings.Contains(string(b), "unverifiable") || strings.Contains(string(b), "human_check") || strings.Contains(string(b), "card_check") {
		t.Fatal(string(b), err)
	}
	var r Report
	if err := json.Unmarshal([]byte(`{"verdict":"passed","summary":"ok"}`), &r); err != nil || r.Unverifiable != nil {
		t.Fatal(err)
	}
}

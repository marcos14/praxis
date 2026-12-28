package core

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// tried is an attempt for the cause that came back after it, or not.
func tried(action string, n int, text string, returned bool) Attempt {
	return Attempt{Strategy: Strategy{Action: action, N: n, Guided: text != "", TextHash: TextHash(text)}, By: "Ana", At: "2026-12-11T14:00:00Z", Returned: returned}
}

// Giving up asks the cause three times, two different attempts after which it came back, and no
// criterion the platform cannot verify waiting for a decision; each failing condition says why.
func TestGiveUpConditions(t *testing.T) {
	stop := LedgerStop{EventID: 9, Occurrence: 3, Print: StopPrint{Text: "Limite de tempo da etapa de testes."}}
	two := []Attempt{tried(ActResume, 0, "", true), tried(ActGuide, 0, "Use a base 2.", true)}
	d := Demand{Status: "failed"}
	if c := GiveUpConditions(d, stop, two, true); !c.Allowed || !strings.HasPrefix(c.Reason, "desistir é possível: ") || !strings.Contains(c.Reason, "3 vezes") || !strings.Contains(c.Reason, "2 tentativas diferentes") {
		t.Fatalf("%+v", c)
	}
	for name, c := range map[string]struct {
		d        Demand
		stop     LedgerStop
		attempts []Attempt
		inLedger bool
		want     string
	}{
		"second stop":            {d, LedgerStop{Occurrence: 2}, two, true, "2ª parada"},
		"not in the ledger":      {d, stop, two, false, "não tem causa registrada"},
		"resumed twice":          {d, stop, []Attempt{tried(ActResume, 0, "", true), tried(ActResume, 0, "", true)}, true, "retomar duas vezes conta como uma"},
		"the same guidance":      {d, stop, []Attempt{tried(ActGuide, 0, "Use a base 2.", true), tried(ActGuide, 0, "use a  base 2.", true), tried(ActGuide, 0, "Use a base 2.", true)}, true, "só 1"},
		"cause did not return":   {d, stop, []Attempt{tried(ActResume, 0, "", true), tried(ActGuide, 0, "Use a base 2.", false)}, true, "só 1"},
		"asking is no attempt":   {d, stop, []Attempt{tried(ActResume, 0, "", true), tried(ActAskPerson, 0, "Qual base?", true)}, true, "só 1"},
		"unverifiable pending":   {Demand{Status: UnverifiablePending}, stop, two, true, "decide_unverifiable"},
		"undecided unverifiable": {Demand{Status: "failed", Unverifiable: &UnverifiableBlock{Items: []UnverifiableItem{{Unverifiable: Unverifiable{Criterion: "Imprime."}}}}}, stop, two, true, "critério não verificável"},
	} {
		got := GiveUpConditions(c.d, c.stop, c.attempts, c.inLedger)
		if got.Allowed || !strings.HasPrefix(got.Reason, "desistir ainda não é possível: ") || !strings.Contains(got.Reason, c.want) {
			t.Fatalf("%s: %+v", name, got)
		}
	}
	// Another text of the guidance and other cycles are other strategies.
	other := []Attempt{tried(ActGuide, 0, "Use a base 2.", true), tried(ActGuide, 0, "Rode só a suíte de vendas.", true)}
	if c := GiveUpConditions(d, stop, other, true); !c.Allowed {
		t.Fatalf("%+v", c)
	}
	cycles := []Attempt{tried(ActMoreCycles, 1, "Foque no cálculo.", true), tried(ActMoreCycles, 2, "Foque no cálculo.", true)}
	if c := GiveUpConditions(d, stop, cycles, true); !c.Allowed {
		t.Fatalf("%+v", c)
	}
	// An attempt saved before the hash of the text: every guidance of before is one text.
	old := []Attempt{{Strategy: Strategy{Action: ActGuide, Guided: true}, Returned: true}, {Strategy: Strategy{Action: ActGuide, Guided: true}, Returned: true}}
	if c := GiveUpConditions(d, stop, old, true); c.Allowed {
		t.Fatalf("%+v", c)
	}
}

// give_up is recommended only when the controller says the conditions hold, with a reason; ask_person
// takes one objective question; both are offered in every coordinated situation that is not of a
// person only, and never there.
func TestValidateTheExits(t *testing.T) {
	allowed := GiveUpCheck{Allowed: true, Reason: "desistir é possível: x"}
	give := answer(SitStageTimeout, CoordAction{Action: ActGiveUp, DemandID: "d1", Text: "O ambiente não tem a impressora; o suporte decide.", N: 2})
	if err := ValidateCoordinationWith(give, SitStageTimeout, "d1", 0, allowed); err != nil || give.Recommendation.Action.N != 0 {
		t.Fatal(err)
	}
	refused := GiveUpCheck{Reason: "desistir ainda não é possível: esta é a 2ª parada"}
	if err := ValidateCoordinationWith(answer(SitStageTimeout, CoordAction{Action: ActGiveUp, DemandID: "d1", Text: "x"}), SitStageTimeout, "d1", 0, refused); err == nil || !strings.Contains(err.Error(), "2ª parada") || !strings.Contains(err.Error(), "recomende outra ação") {
		t.Fatal(err)
	}
	// Without the check of the controller, giving up is refused.
	if err := ValidateCoordination(answer(SitStageTimeout, CoordAction{Action: ActGiveUp, DemandID: "d1", Text: "x"}), SitStageTimeout, "d1", 0); err == nil {
		t.Fatal("give_up accepted without the conditions")
	}
	if err := ValidateCoordinationWith(answer(SitStageTimeout, CoordAction{Action: ActGiveUp, DemandID: "d1"}), SitStageTimeout, "d1", 0, allowed); err == nil {
		t.Fatal("give_up without a reason")
	}
	ask := answer(SitOther, CoordAction{Action: ActAskPerson, DemandID: "d1", Text: "  Qual base de homologação\n o time usa hoje? "})
	if err := ValidateCoordination(ask, SitOther, "d1", 0); err != nil || ask.Recommendation.Action.Text != "Qual base de homologação o time usa hoje?" {
		t.Fatal(err, ask.Recommendation.Action.Text)
	}
	for name, text := range map[string]string{"empty": " ", "long": strings.Repeat("a", MaxAskText+1)} {
		if err := ValidateCoordination(answer(SitOther, CoordAction{Action: ActAskPerson, DemandID: "d1", Text: text}), SitOther, "d1", 0); err == nil {
			t.Fatal(name, "accepted")
		}
	}
	for _, s := range []Situation{SitStageTimeout, SitCycleLimit, SitPreexisting, SitUnverifiable, SitOther, SitInfra} {
		acts := SituationActions(s)
		if !Contains(acts, ActAskPerson) || !Contains(acts, ActGiveUp) || acts[len(acts)-1] != ActNone {
			t.Fatalf("%s: %v", s, acts)
		}
		if ok, _ := PolicyAccepts(s, ActGiveUp); !ok {
			t.Fatalf("%s: give_up not authorizable", s)
		}
	}
	for _, s := range []Situation{SitAwaitingApproval, SitRuleBlocked, SitLinkPending} {
		if Contains(SituationActions(s), ActAskPerson) || Contains(SituationActions(s), ActGiveUp) {
			t.Fatalf("%s offers an exit", s)
		}
	}
	if err := ValidateCoordination(answer(SitAwaitingApproval, CoordAction{Action: ActAskPerson, DemandID: "d1", Text: "Aprova?"}), SitAwaitingApproval, "d1", 0); err == nil {
		t.Fatal("ask_person where only a person decides")
	}
}

// Risks, permissions and the authorization: asking is safe, giving up is judgment with a condition
// the person cannot edit, reopening is a person's only.
func TestExitRisksAndPermissions(t *testing.T) {
	for act, want := range map[string][2]string{
		ActAskPerson: {RiskSafe, PermDemandsOperate},
		ActGiveUp:    {RiskJudgment, PermDemandsOperate},
		ActReopen:    {RiskHuman, PermDemandsDecide},
	} {
		if RiskOf(act) != want[0] || ActionPerm[act] != want[1] {
			t.Fatalf("%s: %s %s", act, RiskOf(act), ActionPerm[act])
		}
	}
	rule := activeRule(SitStageTimeout, ActGiveUp, func(p *Policy) { p.Conditions.MinConfidence = "medium" })
	f := PolicyFacts{Situation: SitStageTimeout, Action: CoordAction{Action: ActGiveUp, Text: "x"}, Confidence: "high", ProductID: "erp", Kind: Bug, Now: time.Date(2026, 12, 11, 15, 0, 0, 0, Zone())}
	if why := rule.Refuse(f); why != "" {
		t.Fatal(why)
	}
	f.GiveUp = "desistir ainda não é possível: esta é a 2ª parada"
	if why := rule.Refuse(f); why != f.GiveUp {
		t.Fatal(why)
	}
	if facts := core2text(PolicyFactsOf(rule, nil)); !strings.Contains(facts, "2 tentativas diferentes") {
		t.Fatal(facts)
	}
}

// core2text joins the facts of an authorization in one text.
func core2text(facts []PolicyFact) string {
	out := []string{}
	for _, f := range facts {
		out = append(out, f.Label+": "+f.Text)
	}
	return strings.Join(out, " ")
}

// A demand given up shows as ended (column done, no lane), is not stopped nor finished, and a demand
// saved before this change loads as before.
func TestGivenUpStatus(t *testing.T) {
	d := Demand{Status: GivenUp, Stage: Testing}
	if Column(d) != "done" || Stopped(d) || Finished(d) {
		t.Fatalf("%s %v %v", Column(d), Stopped(d), Finished(d))
	}
	if lane, group := Lane(d); lane != "" || group != "" {
		t.Fatal(lane, group)
	}
	var old Demand
	if err := json.Unmarshal([]byte(`{"id":"d1","status":"failed","card_check":{"card":7,"comment":{"text":"x"}}}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.GivenUp != nil || old.CardNotes != nil || !old.CardCheck.Pending() || old.CardCheck.Kind != "" {
		t.Fatalf("%+v", old)
	}
	var q QuestionDoc
	if err := json.Unmarshal([]byte(`{"id":"q1","status":"open"}`), &q); err != nil || q.Ask != nil || q.NoOwner {
		t.Fatalf("%+v", q)
	}
	// A saved answer with a root cause of before loads; the new kind is known.
	if CauseNames["product_registry"] != "cadastro do produto" || !Contains(rootKinds, "product_registry") || !Contains(rootKinds, "platform_limit") {
		t.Fatal(CauseNames, rootKinds)
	}
}

// The report says the cause, each attempt, the reason, the branch and what to do; the reopening keeps
// the tag on the card.
func TestGiveUpText(t *testing.T) {
	r := GiveUpReport{By: "Ana", At: "2026-12-11T14:02:00Z", Reason: "A homologação não tem a impressora.", Cause: "Limite de tempo da etapa de testes", Stops: 3,
		Attempts: []Attempt{tried(ActResume, 0, "", true), tried(ActGuide, 0, "Use a base 2.", false)}, Branch: "praxis/42", Commit: "abcdef1234567890"}
	text := GiveUpText("Exportar vendas", r)
	for _, want := range []string{GivenUpName + ": Exportar vendas.", "Causa: Limite de tempo da etapa de testes (3 paradas por esta causa).", "Tentativas para esta causa:", "a causa não voltou depois dela", "Motivo: A homologação não tem a impressora.", "praxis/42", "Ana"} {
		if !strings.Contains(text, want) {
			t.Fatal("report without", want, "\n", text)
		}
	}
	r.BranchError = "acesso negado"
	if text := GiveUpText("Exportar vendas", r); !strings.Contains(text, "acesso negado") {
		t.Fatal(text)
	}
	if text := ReopenText("#42 Exportar vendas", Reopening{By: "Bia", At: "2026-12-12T10:00:00Z", Text: "Rode só a suíte de vendas."}, GivenUpTag); !strings.Contains(text, "Bia") || !strings.Contains(text, "Rode só a suíte de vendas.") || !strings.Contains(text, GivenUpTag) {
		t.Fatal(text)
	}
}

// The texts of the exits are required, in words.
func TestExitTexts(t *testing.T) {
	if _, err := CleanGiveUpText(" "); err == nil || !strings.Contains(err.Error(), "motivo") {
		t.Fatal(err)
	}
	if _, err := CleanReopenText(""); err == nil || !strings.Contains(err.Error(), "orientação") {
		t.Fatal(err)
	}
	if _, err := CleanUnverifiableText("", []string{UnverifiableAccept, UnverifiableInsist}); err != ErrInsistWithoutPath || !strings.Contains(err.Error(), "insistir") || !strings.Contains(err.Error(), "caminho") {
		t.Fatal(err)
	}
	if text, err := CleanUnverifiableText("", []string{UnverifiableAccept}); err != nil || text != "" {
		t.Fatal(text, err)
	}
}

package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/store"
)

func setContract(e *Engine, v string) {
	s := e.settings()
	s.AnalysisContract = v
	e.Store.Put(core.SettingsKind, core.SettingsID, s)
}

// askedQuestion is a question of the analysis as the controller accepts it.
func askedQuestion() core.ReportQuestion {
	return core.ReportQuestion{Question: "O total do relatório inclui os pedidos cancelados?", Recommended: "fora",
		Options:  []core.QuestionOption{{ID: "fora", Text: "Sem os cancelados", Effect: "o total soma só os pedidos ativos"}, {ID: "dentro", Text: "Com os cancelados", Effect: "o total soma todos, com uma coluna de cancelados"}},
		Assumes:  "o total soma só os pedidos ativos",
		Searched: "pedido, critérios, instruções do repositório e a rotina do total"}
}

// printer is a criterion the platform cannot verify, with what could be proved.
func printer() core.Unverifiable {
	return core.Unverifiable{Criterion: "O relatório sai na impressora térmica da loja", Needs: core.NeedPeripheral, Tried: "Gerar o arquivo de impressão", Proven: "O arquivo de impressão sai com o layout de 80 colunas"}
}

func stopEvents(t *testing.T, e *Engine, id string) []string {
	t.Helper()
	evs, err := e.Store.Events(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, ev := range evs {
		if core.Contains(core.StopKinds, ev.Kind) {
			out = append(out, ev.Kind)
		}
	}
	return out
}

// The whole path of a fix under the contract (decision 99): the analysis declares a rule change, a
// criterion the platform cannot verify and a question; the demand stops once, with the three
// questions; a partial answer keeps it waiting; the rest by the recommended answers sends it to
// development; nothing stops it after (the review flags the accepted rule, testing declares another
// criterion it cannot verify); development's premises reach testing, review and the PR/MR.
func TestContractOneStopThenNoneAfterTheAnalysis(t *testing.T) {
	e, d, a, _, pub, b := separateFixture(t)
	d.Kind = core.Bug
	b.shape[core.Analysis] = func(req runner.Request, res *runner.Result) {
		if !strings.Contains(req.Prompt, "CONTRATO DA DEMANDA") {
			t.Error("the analysis without the note of the contract")
		}
		res.Report.BusinessRule = &core.BusinessRule{Changes: core.RuleYes, CurrentRule: "O total inclui tudo", Source: "Rotina do total", Change: "O total passa a excluir os cancelados"}
		res.Report.Unverifiable = []core.Unverifiable{printer()}
		res.Report.Questions = []core.ReportQuestion{askedQuestion()}
	}
	step(t, e, d, a)
	if d.Status != core.AwaitingApproval || d.Stage != core.Analysis || !core.ContractWaiting(*d) || len(d.Contract.Questions) != 3 || d.RuleBlock == nil || len(core.PendingUnverifiable(*d)) != 1 {
		t.Fatalf("%s %s %+v", d.Status, d.Stage, d.Contract)
	}
	kinds := []string{}
	for _, q := range d.Contract.Questions {
		kinds = append(kinds, q.Kind)
	}
	if strings.Join(kinds, ",") != "rule,unverifiable,question" || d.Contract.Questions[2].ID != "Q3" {
		t.Fatal(kinds)
	}
	if got := stopEvents(t, e, d.ID); len(got) != 1 || got[0] != core.AwaitingApproval {
		t.Fatalf("stops: %v", got)
	}
	// The route of another part refuses, naming the route to use.
	if _, err := e.DecidePreexisting(d.ID, []string{"ignore"}, "", "Ana"); err == nil || !strings.Contains(err.Error(), "/contract") {
		t.Fatalf("preexisting route: %v", err)
	}
	// A partial answer is recorded; the demand keeps waiting.
	got, err := e.AnswerContract(d.ID, []core.ContractAnswer{{ID: "Q3", Option: "dentro", Text: "O financeiro confere os cancelados."}}, false, "Ana")
	if err != nil || !core.ContractWaiting(got) || got.Contract.Questions[2].By != "Ana" || got.Contract.Questions[2].Kept {
		t.Fatalf("%v %+v", err, got.Contract)
	}
	if _, err := e.AnswerContract(d.ID, []core.ContractAnswer{{ID: "Q1", Option: "convert"}}, false, "Bia"); err == nil || !strings.Contains(err.Error(), "pede um texto") {
		t.Fatalf("convert without a text: %v", err)
	}
	got, err = e.AnswerContract(d.ID, nil, true, "Bia")
	if err != nil {
		t.Fatal(err)
	}
	if got.Stage != core.Development || got.Status != "queued" || got.Contract.State != core.ContractAnswered || got.RuleBlock != nil || len(got.RuleDecisions) != 1 || got.RuleDecisions[0].By != "Bia" || len(core.AcceptedUnverifiable(got)) != 1 {
		t.Fatalf("%s %s %+v", got.Stage, got.Status, got.Contract)
	}
	if q := got.Contract.Questions; !q[0].Kept || q[0].By != "Bia" || q[2].By != "Ana" {
		t.Fatalf("who answered: %+v", q)
	}
	if !strings.Contains(lastEvent(t, e, d.ID, "contract_answered").Message, "3 pergunta(s): 2 com a resposta recomendada, 1 com outra") {
		t.Fatal(lastEvent(t, e, d.ID, "contract_answered").Message)
	}
	if _, err := e.AnswerContract(d.ID, nil, true, "Bia"); !errors.Is(err, ErrNoContract) {
		t.Fatalf("answered twice: %v", err)
	}

	*d = got
	d.Status = "running"
	b.shape[core.Development] = func(req runner.Request, res *runner.Result) {
		proving("")(req, res)
		if !strings.Contains(req.Prompt, "CONTRATO DA ANÁLISE") || !strings.Contains(req.Prompt, "O financeiro confere os cancelados.") || !strings.Contains(req.Prompt, "ASSUMIDO DEPOIS DA ANÁLISE\nNinguém responde") {
			t.Error("development without the contract")
		}
		res.Report.Premises = []core.ReportPremise{{Premise: "A coluna de cancelados fica à direita do total", Why: "o critério não diz a posição"}}
	}
	tested := 0
	b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
		tested++
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
		if !strings.Contains(req.Prompt, "PD1 (ciclo 1): A coluna de cancelados") {
			t.Error("testing without the premises")
		}
		res.Report.Unverifiable = []core.Unverifiable{printer()}
		if tested == 1 {
			// A criterion found late: under the contract it goes on with a reservation.
			res.Report.Verdict = "blocked"
			res.Report.Unverifiable = append(res.Report.Unverifiable, core.Unverifiable{Criterion: "O cupom sai na balança", Needs: core.NeedPeripheral, Tried: "Gerar o cupom", Proven: "O arquivo do cupom tem o peso"})
		} else {
			res.Report.Unverifiable = append(res.Report.Unverifiable, core.Unverifiable{Criterion: "O cupom sai na balança", Needs: core.NeedPeripheral, Tried: "Gerar o cupom", Proven: "O arquivo do cupom tem o peso"})
		}
	}
	b.shape[core.Review] = func(req runner.Request, res *runner.Result) {
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
		res.Report.BusinessRule = &core.BusinessRule{Changes: core.RuleYes, CurrentRule: "O total inclui tudo", Source: "Diff", Change: "O total exclui os cancelados"}
		res.Report.Unverifiable = []core.Unverifiable{printer(), {Criterion: "O cupom sai na balança", Needs: core.NeedPeripheral, Tried: "Gerar o cupom", Proven: "O arquivo do cupom tem o peso"}}
	}
	for i := 0; i < 8 && d.Status != "pr_open"; i++ {
		if d.Status == "queued" {
			d.Status = "running"
		}
		step(t, e, d, a)
		if d.Status != "running" && d.Status != "queued" && d.Status != "pr_open" {
			t.Fatalf("stopped at %s: %s %s", d.Stage, d.Status, d.Error)
		}
	}
	if d.Status != "pr_open" || pub.calls != 1 || tested != 2 {
		t.Fatalf("%s %d %d", d.Status, pub.calls, tested)
	}
	if got := stopEvents(t, e, d.ID); len(got) != 1 {
		t.Fatalf("stops after the analysis: %v", got)
	}
	kindsOf := map[string]int{}
	for _, x := range d.Autonomy.Decisions {
		kindsOf[x.Kind]++
	}
	if kindsOf[core.AutoUnverifiable] != 1 || kindsOf[core.AutoRuleContract] != 1 {
		t.Fatalf("decisions without a person: %v", kindsOf)
	}
	if len(d.Premises) != 1 || !strings.Contains(core.ContractPRSection(*d), "Assumido depois da análise") || !strings.Contains(core.ContractPRSection(*d), "Bia, manteve a recomendada") {
		t.Fatal(core.ContractPRSection(*d))
	}
	if len(core.AcceptedUnverifiable(*d)) != 2 || !d.HumanCheck {
		t.Fatalf("human check: %+v", d.Unverifiable)
	}
}

// An improvement: the old routes answer their part and the demand waits for the rest; a returned
// proposal ends the contract and the next analysis delivers another.
func TestContractOldRoutesAnswerTheirPart(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	pr := &proposalRunner{fakeRunner: f}
	e.Runner = &contractProposalRunner{proposalRunner: pr, questions: []core.ReportQuestion{askedQuestion()}}
	d.Kind = core.Improvement
	step(t, e, d, a)
	if !core.ContractWaiting(*d) || len(d.Contract.Questions) != 2 || d.Contract.Questions[0].Kind != core.QuestionProposal {
		t.Fatalf("%s %+v", d.Status, d.Contract)
	}
	got, err := e.ApproveProposal(d.ID, "Ana", nil)
	if err != nil || !core.ContractWaiting(got) || got.Contract.Questions[0].Answer != core.OptApprove || got.Proposal.ApprovedBy != "" {
		t.Fatalf("%v %+v", err, got.Contract)
	}
	if _, err := e.ApproveProposal(d.ID, "Ana", nil); err == nil {
		t.Fatal("approved twice")
	}
	if _, err := e.DecideUnverifiable(d.ID, []string{"accept"}, "", "Ana"); err == nil || !strings.Contains(err.Error(), "/contract") {
		t.Fatalf("unverifiable route: %v", err)
	}
	got, err = e.AnswerContract(d.ID, []core.ContractAnswer{{ID: "Q2", Option: "fora"}}, false, "Bia")
	if err != nil || got.Stage != core.Development || got.Proposal.ApprovedBy != "Ana" || !got.Approved() {
		t.Fatalf("%v %s %+v", err, got.Stage, got.Proposal)
	}

	// Returned through the old route: the contract ends, the analysis delivers a new one.
	e2, d2, a2, f2, _ := fixture(t)
	e2.Runner = &contractProposalRunner{proposalRunner: &proposalRunner{fakeRunner: f2}, questions: []core.ReportQuestion{askedQuestion()}}
	d2.Kind = core.Improvement
	step(t, e2, d2, a2)
	ret, err := e2.ReturnProposal(d2.ID, core.ProposalReturn{Text: "Faltou o filtro por loja.", By: "Ana"}, false)
	if err != nil || ret.Contract.State != core.ContractReturned || ret.Stage != core.Analysis || ret.Status != "queued" {
		t.Fatalf("%v %+v", err, ret.Contract)
	}
	*d2 = ret
	d2.Status = "running"
	step(t, e2, d2, a2)
	if !core.ContractWaiting(*d2) || d2.Contract.Questions[0].Answer != "" {
		t.Fatalf("new contract: %+v", d2.Contract)
	}
	// Returned in the contract: the same.
	ret, err = e2.AnswerContract(d2.ID, []core.ContractAnswer{{ID: "Q1", Option: core.OptReturn, Text: "Faltou o total por mês."}}, true, "Bia")
	if err != nil || ret.Contract.State != core.ContractReturned || ret.Stage != core.Analysis || len(ret.ProposalReturns) != 2 {
		t.Fatalf("%v %+v", err, ret.Contract)
	}
}

type contractProposalRunner struct {
	*proposalRunner
	questions []core.ReportQuestion
}

func (c *contractProposalRunner) Execute(ctx context.Context, r runner.Request) (runner.Result, error) {
	res, err := c.proposalRunner.Execute(ctx, r)
	if r.Run.Stage == core.Analysis {
		res.Report.Questions = c.questions
	}
	return res, err
}

// Nothing to ask: the fix goes to development without a stop, as before (decision 24).
func TestContractWithoutQuestionsGoesOn(t *testing.T) {
	e, d, a, _, _ := fixture(t)
	step(t, e, d, a)
	if d.Stage != core.Development || d.Contract == nil || d.Contract.State != core.ContractAnswered || len(d.Contract.Questions) != 0 || len(stopEvents(t, e, d.ID)) != 0 {
		t.Fatalf("%s %s %+v", d.Stage, d.Status, d.Contract)
	}
}

// The controller asks the analysis once to correct its questions; what the correction did not fix goes
// to the person as it came, marked, and the round is not lost.
func TestContractRefusesTheQuestionsOnceThenMarks(t *testing.T) {
	e, d, a, _, _, b := separateFixture(t)
	bad := askedQuestion()
	bad.Searched = ""
	b.shape[core.Analysis] = func(req runner.Request, res *runner.Result) {
		res.Report.Questions = []core.ReportQuestion{bad}
	}
	b.fix = func(req runner.Request, last runner.Result) runner.Result { return last }
	step(t, e, d, a)
	if len(b.messages) != 1 || !strings.Contains(b.messages[0], core.QuestionRefusalHead) {
		t.Fatalf("reopenings: %v", b.messages)
	}
	if !core.ContractWaiting(*d) || !strings.Contains(d.Contract.Questions[0].Marked, "searched") {
		t.Fatalf("%s %+v", d.Status, d.Contract)
	}
	if s := contractRefusal(*d, core.Report{Questions: []core.ReportQuestion{bad}}, []core.ReportRepair{{}, {}}); s != "" {
		t.Fatal("refused with no reopening left")
	}
}

// What development assumed that changes the delivery is scope: a stop for a person.
func TestContractScopePremiseStops(t *testing.T) {
	e, d, a, _, _, b := separateFixture(t)
	step(t, e, d, a)
	b.shape[core.Development] = func(req runner.Request, res *runner.Result) {
		proving("")(req, res)
		res.Report.Premises = []core.ReportPremise{{Premise: "Criar uma tela nova de relatórios", Why: "a atual não comporta", Scope: true}}
	}
	step(t, e, d, a)
	if d.Status != "failed" || !strings.HasPrefix(d.Error, core.ScopeStopPrefix) || core.StopCause("error", d.Error, true) != core.CauseScope {
		t.Fatalf("%s %s", d.Status, d.Error)
	}
	// A premise out of development is refused.
	if err := contractReportError(core.Demand{ContractRule: true, Stage: core.Testing}, core.Report{Premises: []core.ReportPremise{{Premise: "x", Why: "y"}}}); err == nil {
		t.Fatal("premise of testing accepted")
	}
}

// A criterion found late with nothing proved still waits for a person (access).
func TestContractLateUnverifiableWithNothingProvedWaits(t *testing.T) {
	e, d, a, _, _, b := separateFixture(t)
	step(t, e, d, a)
	b.shape[core.Development] = func(req runner.Request, res *runner.Result) {
		proving("")(req, res)
		res.Report.Verdict = "blocked"
		res.Report.Unverifiable = []core.Unverifiable{{Criterion: "O relatório sai na impressora", Needs: core.NeedPeripheral, Tried: "Nada sem a impressora"}}
	}
	step(t, e, d, a)
	if d.Status != core.UnverifiablePending {
		t.Fatalf("%s %s", d.Status, d.Error)
	}
}

// Under the rule of decision 95, a problem older than the demand that keeps no criterion from being
// proved is a follow-up card, never a question; one that keeps a criterion from being proved is a
// question.
func TestContractTreatsTheAnalysisPreexistingSeparately(t *testing.T) {
	e, d, a, _, _, b := separateFixture(t)
	b.shape[core.Analysis] = func(req runner.Request, res *runner.Result) {
		reports(e, req, res, "Tela de relatórios")
		res.Report.Preexisting = append(res.Report.Preexisting, core.Preexisting{Problem: "A exportação do cliente falha no snapshot", Where: "Exportação", Reproduce: "Exportar o cliente", Impact: "Não dá para provar a exportação", Criteria: []string{"CA1"}, BaseEvidence: "base.txt"})
	}
	step(t, e, d, a)
	if !core.ContractWaiting(*d) || len(d.Contract.Questions) != 1 || d.Contract.Questions[0].Kind != core.QuestionPreexisting || !strings.Contains(d.Contract.Questions[0].Question, "impede provar CA1") {
		t.Fatalf("%s %+v", d.Status, d.Contract)
	}
	if cards := followUps(t, e); len(cards) != 1 || cards[0].Status != "paused" {
		t.Fatalf("follow-up cards: %+v", cards)
	}
	if len(d.Preexisting.Items) != 1 {
		t.Fatalf("preexisting: %+v", d.Preexisting.Items)
	}
	got, err := e.DecidePreexisting(d.ID, []string{"ignore"}, "", "Ana")
	if err != nil || got.Stage != core.Development || got.Preexisting.Items[0].Decision != core.PreexistingIgnore {
		t.Fatalf("%v %s %+v", err, got.Stage, got.Preexisting)
	}
}

// Off, the analysis stops as before: the rule change waits by itself, without a contract.
func TestContractOffKeepsTheStopsOfBefore(t *testing.T) {
	e, d, a, _, _, b := separateFixture(t)
	setContract(e, "off")
	d.Kind = core.Bug
	b.shape[core.Analysis] = func(req runner.Request, res *runner.Result) {
		if strings.Contains(req.Prompt, "CONTRATO DA DEMANDA") {
			t.Error("the note of the contract with the switch off")
		}
		res.Report.BusinessRule = &core.BusinessRule{Changes: core.RuleYes, CurrentRule: "O total inclui tudo", Source: "Rotina", Change: "Exclui os cancelados"}
		res.Report.Questions = []core.ReportQuestion{askedQuestion()}
	}
	step(t, e, d, a)
	if d.Status != core.RuleBlocked || d.Contract != nil {
		t.Fatalf("%s %+v", d.Status, d.Contract)
	}
	if _, err := e.AnswerContract(d.ID, nil, true, "Ana"); !errors.Is(err, ErrNoContract) {
		t.Fatal(err)
	}
	ds, _ := store.List[core.Demand](e.Store, "demand")
	for _, x := range ds {
		if x.Contract != nil {
			t.Fatal("a contract with the switch off")
		}
	}
}

// The linked demand is decided first, as before; then the contract waits, and the answer sends the fix
// to development. A blocked analysis of a fix is a question of the contract too.
func TestContractAfterTheLinkAndOnABlockedAnalysis(t *testing.T) {
	e, d, a, lr, _, _ := linkFixture(t, core.Bug)
	lr.rules = map[core.Stage]*core.BusinessRule{core.Analysis: changesRule(core.RuleYes, "Desconto passa a 15%")}
	step(t, e, d, a)
	if d.Status != core.LinkPending || d.Contract == nil || d.Contract.State != core.ContractPending || d.Contract.Waiting == "" {
		t.Fatalf("%s %+v", d.Status, d.Contract)
	}
	// The question says what the analysis declared in a whole sentence, never a label in place of a verb.
	if q := ruleQuestion(t, *d); !strings.HasPrefix(q, "A análise declarou que a correção muda a regra de negócio. Regra atual: ") {
		t.Fatal(q)
	}
	got, err := e.SkipLinked(d.ID, "A API já expõe o status.", "Ana")
	if err != nil || !core.ContractWaiting(got) {
		t.Fatalf("%v %s", err, got.Status)
	}
	if got, err = e.AnswerContract(d.ID, nil, true, "Ana"); err != nil || got.Stage != core.Development || got.Status != "queued" {
		t.Fatalf("%v %s %s", err, got.Stage, got.Status)
	}

	e, d, a, f, _ := fixture(t)
	e.Runner = &ruleRunner{fakeRunner: f, rules: map[core.Stage]*core.BusinessRule{core.Analysis: keepsRule()}, verdicts: map[core.Stage]string{core.Analysis: "blocked"}}
	d.Kind = core.Bug
	step(t, e, d, a)
	if !core.ContractWaiting(*d) || len(d.Contract.Questions) != 1 || d.Contract.Questions[0].Kind != core.QuestionRule || d.RuleBlock == nil || d.RuleBlock.Changes != core.RuleUncertain {
		t.Fatalf("%s %+v", d.Status, d.Contract)
	}
	if q := ruleQuestion(t, *d); !strings.HasPrefix(q, "A análise declarou que a correção pode mudar a regra de negócio (a análise ficou em dúvida). Regra atual: ") || strings.Contains(q, "dúvida regra") {
		t.Fatal(q)
	}
}

// ruleQuestion is the text of the question of the business rule of the contract of d.
func ruleQuestion(t *testing.T, d core.Demand) string {
	t.Helper()
	for _, q := range d.Contract.Questions {
		if q.Kind == core.QuestionRule {
			return q.Question
		}
	}
	t.Fatalf("no question of the rule: %+v", d.Contract.Questions)
	return ""
}

package core

import (
	"strings"
	"testing"
)

func goodQuestion() ReportQuestion {
	return ReportQuestion{Question: "O desconto vale também para pedidos já faturados?", Recommended: "nao",
		Options:  []QuestionOption{{ID: "nao", Text: "Só para pedidos novos", Effect: "pedidos faturados ficam como estão"}, {ID: "sim", Text: "Também para os faturados", Effect: "recalcula os faturados abertos"}},
		Assumes:  "pedidos faturados não mudam",
		Searched: "pedido, critérios e instruções do repositório; o código do faturamento"}
}

// The controller refuses a question without what a person needs to answer it, and one whose answer
// is already written in the request.
func TestQuestionRefusals(t *testing.T) {
	d := Demand{Title: "Desconto no pedido", Description: "Aplicar o desconto da campanha de dezembro da loja.", Acceptance: "CA1: o desconto aparece no total"}
	if r := QuestionRefusals(d, []ReportQuestion{goodQuestion()}); len(r) != 0 {
		t.Fatalf("good question refused: %v", r)
	}
	noRec := goodQuestion()
	noRec.Recommended = "talvez"
	noEffect := goodQuestion()
	noEffect.Options[1].Effect = ""
	noSearch := goodQuestion()
	noSearch.Searched = ""
	written := goodQuestion()
	written.Options[0].Text = "O desconto da campanha de dezembro"
	r := QuestionRefusals(d, []ReportQuestion{noRec, noEffect, noSearch, written})
	for i, want := range []string{"sem resposta recomendada", "não diz o que muda na entrega", "onde a análise procurou", "já está no pedido"} {
		if !strings.Contains(r[i], want) {
			t.Fatalf("refusal %d = %q, want %q", i, r[i], want)
		}
	}
	text := QuestionRefusalText(r)
	if !strings.HasPrefix(text, QuestionRefusalHead) || !strings.Contains(text, "a pergunta 4") {
		t.Fatalf("refusal text: %s", text)
	}
	many := make([]ReportQuestion, MaxQuestions+1)
	for i := range many {
		many[i] = goodQuestion()
	}
	if r := QuestionRefusals(d, many); !strings.Contains(r[MaxQuestions], "o máximo é 8") {
		t.Fatalf("too many questions: %v", r)
	}
}

func contractDemand() Demand {
	qs := ContractQuestionsOf([]ReportQuestion{goodQuestion(), {Question: "Qual o texto do aviso?", Searched: "pedido"}}, map[int]string{1: "sem opções"}, 1)
	return Demand{Status: AwaitingApproval, Contract: &Contract{State: ContractPending, Questions: qs}}
}

// A question without options is answered with a text; the mark of the controller goes with it.
func TestContractQuestionsOf(t *testing.T) {
	d := contractDemand()
	q := d.Contract.Questions
	if q[0].ID != "Q1" || q[1].ID != "Q2" || q[0].Recommended != "nao" || q[1].Recommended != "" {
		t.Fatalf("questions: %+v", q)
	}
	if len(q[1].Options) != 1 || !q[1].Options[0].NeedsText || q[1].Marked != "sem opções" {
		t.Fatalf("question without options: %+v", q[1])
	}
	if !ContractWaiting(d) {
		t.Fatal("contract not waiting")
	}
}

// Each answer records who, when and whether it kept the recommended one; a question without a
// recommended answer is never answered by the shortcut.
func TestAnswerContract(t *testing.T) {
	d := contractDemand()
	if err := AnswerContract(&d, nil, true, "Ana"); err == nil || !strings.Contains(err.Error(), "Q2") {
		t.Fatalf("all recommended with a question without one: %v", err)
	}
	if err := AnswerContract(&d, []ContractAnswer{{ID: "Q2", Option: "resposta"}}, false, "Ana"); err == nil || !strings.Contains(err.Error(), "pede um texto") {
		t.Fatalf("answer without its text: %v", err)
	}
	if err := AnswerContract(&d, []ContractAnswer{{ID: "Q9", Option: "x"}}, false, "Ana"); err == nil {
		t.Fatal("unknown question accepted")
	}
	if err := AnswerContract(&d, []ContractAnswer{{ID: "q2", Option: "resposta", Text: "Pedido atualizado."}}, true, "Ana"); err != nil {
		t.Fatal(err)
	}
	q := d.Contract.Questions
	if q[0].Answer != "nao" || !q[0].Kept || q[0].By != "Ana" || q[0].At == "" {
		t.Fatalf("recommended answer: %+v", q[0])
	}
	if q[1].Answer != "resposta" || q[1].Kept || q[1].Text != "Pedido atualizado." {
		t.Fatalf("written answer: %+v", q[1])
	}
	if left := d.Contract.Unanswered(); len(left) != 0 {
		t.Fatalf("left: %+v", left)
	}
	d.Contract.State, d.Contract.AnsweredBy = ContractAnswered, "Ana"
	if s := ContractSection(d); !strings.Contains(s, "CONTRATO DA ANÁLISE") || !strings.Contains(s, "Premissa: pedidos faturados não mudam") {
		t.Fatalf("section: %s", s)
	}
	pr := ContractPRSection(d)
	if !strings.Contains(pr, "## Premissas e respostas da análise") || !strings.Contains(pr, "Ana, manteve a recomendada") || !strings.Contains(pr, "Ana, trocou a recomendada") || !strings.Contains(pr, "Marcada pelo controlador") {
		t.Fatalf("PR: %s", pr)
	}
}

// Development records what it assumed; only development does, and a premise that changes the
// delivery comes back to the caller.
func TestPremises(t *testing.T) {
	if err := ValidatePremises(Testing, []ReportPremise{{Premise: "x", Why: "y"}}); err == nil {
		t.Fatal("premise of testing accepted")
	}
	if err := ValidatePremises(Development, []ReportPremise{{Premise: "x"}}); err == nil {
		t.Fatal("premise without why accepted")
	}
	d := Demand{Stage: Development, Iteration: 2}
	scope := RecordPremises(&d, []ReportPremise{{Premise: "O campo aceita vazio", Why: "o critério não diz"}, {Premise: "Criar uma tela nova", Why: "não cabe na atual", Scope: true}}, "run-1")
	if len(d.Premises) != 2 || d.Premises[0].ID != "PD1" || len(scope) != 1 || scope[0].ID != "PD2" {
		t.Fatalf("premises: %+v scope %+v", d.Premises, scope)
	}
	if s := PremisesSection(d, Development); s != "" {
		t.Fatalf("development reads its own premises: %s", s)
	}
	if s := PremisesSection(d, Review); !strings.Contains(s, "PD1 (ciclo 2): O campo aceita vazio") {
		t.Fatalf("review section: %s", s)
	}
	if s := ContractPRSection(d); !strings.Contains(s, "Assumido depois da análise") || strings.Contains(s, "Respondidas por") {
		t.Fatalf("PR with premises only: %s", s)
	}
}

// The switch: empty or on is on; a test or a manual demand never has a contract.
func TestContractSwitch(t *testing.T) {
	if !(Settings{}).ContractOn() || (Settings{AnalysisContract: "off"}).ContractOn() {
		t.Fatal("switch")
	}
	s := DefaultSettings
	s.AnalysisContract = "talvez"
	if err := s.Validate(); err == nil || !strings.Contains(err.Error(), "contrato da análise") {
		t.Fatalf("invalid switch: %v", err)
	}
	if ContractApplies(Demand{Kind: Test}) || !ContractApplies(Demand{Kind: Bug}) {
		t.Fatal("applies")
	}
}

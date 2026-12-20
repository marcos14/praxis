package engine

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

// The contract of the analysis (decision 99, phase 4c; core/contract.go). The analysis asks at once;
// a person answers at once (POST /demands/{id}/contract, or the routes of each part, kept for the
// integrations); after it nobody asks again.

// contractOn says whether the analysis of d delivers a contract at this step.
func contractOn(d core.Demand) bool { return d.ContractRule }

// contracted says that the analysis of d delivered a contract: the rules after the analysis follow it.
// A demand analysed before the rule goes on as before.
func contracted(d core.Demand) bool {
	return d.ContractRule && d.Contract != nil && d.Contract.State == core.ContractAnswered
}

// ErrNoContract is the answer to a demand that does not wait for its contract.
var ErrNoContract = errors.New("a demanda não está esperando as respostas do contrato da análise")

// contractSeparation treats separately, in the analysis under the contract with the rule of decision 95
// on, the problems older than the demand that keep no criterion from being proved and fail no check:
// a follow-up card (or an observation, without the reproduction), never a question. It returns the
// others, which are questions.
func (e *Engine) contractSeparation(d *core.Demand, r *core.Run, a core.Agent, items []core.Preexisting, secrets []string) ([]core.Preexisting, error) {
	if !d.Separate || !core.SeparateApplies(*d) {
		return items, nil
	}
	out := filepath.Join(e.Root, "runs", r.ID, "output")
	valid := core.AcceptanceItems(*d)
	s, rest := separation{analysis: true}, []core.Preexisting{}
	for _, p := range items {
		ids := []string{}
		for _, c := range p.Criteria {
			if it, ok := core.AcceptanceItemOf(valid, criterionID(c)); ok {
				ids = core.Add(ids, it.ID)
			}
		}
		p.Criteria = core.SortedCriteria(ids)
		if len(p.Checks) > 0 || len(p.Cases) > 0 || len(p.Criteria) > 0 {
			rest = append(rest, p)
			continue
		}
		it := separateItem{Preexisting: p}
		switch {
		case strings.TrimSpace(p.BaseEvidence) == "":
			it.why = "sem base_evidence: a reprodução no snapshot não foi entregue"
		case !runner.OutputArtifact(out, p.BaseEvidence):
			it.why = "base_evidence “" + lineClip(p.BaseEvidence, 120) + "” não é um arquivo da pasta de saída da execução"
		default:
			it.verified = true
		}
		s.items = append(s.items, it)
	}
	if len(s.items) == 0 {
		return rest, nil
	}
	return rest, e.applySeparation(d, r, a, s, "passed", nil, nil, secrets)
}

// analysisSeparate says that the analysis of d treats separately what keeps no criterion from being
// proved (applySeparation).
func analysisSeparate(d core.Demand) bool {
	return d.Stage == core.Analysis && d.ContractRule && d.Separate && core.SeparateApplies(d)
}

// holdContract builds the contract of the analysis of d (run r of the account a, its report; rule, the
// declaration of a fix that changes a business rule; marks, the questions the corrections did not fix)
// and, with anything to answer, holds the demand for a person, after the linked demand when there is
// one. It says whether the demand waits. The caller saves.
func (e *Engine) holdContract(d *core.Demand, r *core.Run, a core.Agent, report core.Report, rule *core.BusinessRule, link *core.DemandLink, marks map[int]string, secrets []string) (bool, error) {
	now := core.Now()
	c := &core.Contract{State: core.ContractPending, RunID: r.ID, AgentID: a.ID, CreatedAt: now, Questions: []core.ContractQuestion{}}
	add := func(q core.ContractQuestion) {
		q.ID = fmt.Sprintf("Q%d", len(c.Questions)+1)
		c.Questions = append(c.Questions, q)
	}
	if d.Kind == core.Improvement && d.Proposal != nil {
		add(core.ContractQuestion{Kind: core.QuestionProposal, Question: "Aprovar a proposta da análise?", Recommended: core.OptApprove, Assumes: "o desenvolvimento segue a proposta como ela está escrita",
			Options: []core.QuestionOption{{ID: core.OptApprove, Text: "Aprovar a proposta", Effect: "o desenvolvimento segue a proposta, com os impactos e as rotinas afetadas"},
				{ID: core.OptReturn, Text: "Devolver a proposta", Effect: "a análise refaz a proposta com o que você escrever; as outras respostas ficam para a nova versão", NeedsText: true}}})
	}
	if rule != nil && rule.Blocks() {
		d.RuleBlock = &core.RuleDeclaration{BusinessRule: *rule, Stage: d.Stage, RunID: r.ID, AgentID: r.AgentID, CreatedAt: now}
		add(core.ContractQuestion{Kind: core.QuestionRule, Question: fmt.Sprintf("A análise declarou que a correção %s. Regra atual: %s (fonte: %s). Mudança: %s", ruleQuestionVerb(rule.Changes), lineClip(rule.CurrentRule, 400), lineClip(rule.Source, 300), lineClip(rule.Change, 400)), Recommended: core.OptAccept, Assumes: "a correção segue com a mudança de regra descrita",
			Options: []core.QuestionOption{{ID: core.OptAccept, Text: "Aceitar a mudança de regra", Effect: "o desenvolvimento corrige com a mudança; a homologação não para por ela"},
				{ID: core.OptConvert, Text: "Converter em melhoria", Effect: "a análise escreve uma proposta, que espera aprovação; nada é desenvolvido antes", NeedsText: true}}})
	}
	if d.Preexisting != nil {
		pending := []core.Preexisting{}
		kept := []core.PreexistingItem{}
		for _, it := range d.Preexisting.Items {
			if it.Decision == "" {
				pending = append(pending, it.Preexisting)
			} else {
				kept = append(kept, it)
			}
		}
		rest, err := e.contractSeparation(d, r, a, pending, secrets)
		if err != nil {
			return false, err
		}
		for _, p := range rest {
			kept = append(kept, core.PreexistingItem{Preexisting: p})
		}
		d.Preexisting.Items = kept
		if len(kept) == 0 {
			d.Preexisting = nil
		}
		for i, it := range kept {
			if it.Decision != "" {
				continue
			}
			impede := []string{}
			if len(it.Criteria) > 0 {
				impede = append(impede, "impede provar "+strings.Join(it.Criteria, ", "))
			}
			if len(it.Checks) > 0 {
				impede = append(impede, "faz falhar "+strings.Join(it.Checks, ", "))
			}
			q := fmt.Sprintf("Problema anterior à demanda: %s (onde: %s).", lineClip(it.Problem, 400), lineClip(it.Where, 200))
			if len(impede) > 0 {
				q += " Ele " + strings.Join(impede, " e ") + "."
			}
			add(core.ContractQuestion{Kind: core.QuestionPreexisting, Item: i, Question: q, Recommended: core.OptIgnore, Assumes: "o problema fica fora desta demanda; o que ele impede de provar segue com ressalva, para uma pessoa conferir no PR",
				Options: []core.QuestionOption{{ID: core.OptIgnore, Text: "Tratar separadamente", Effect: "segue sem resolvê-lo aqui; a falha de verificação continua exigindo decisão exata ou a comparação com o destino"},
					{ID: core.OptResolve, Text: "Resolver nesta demanda", Effect: "a correção entra no pedido do desenvolvimento"}}})
		}
	}
	if len(report.Unverifiable) > 0 {
		core.DeclareUnverifiable(d, core.Analysis, r.ID, a.ID, report.Unverifiable)
		for i, it := range d.Unverifiable.Items {
			if it.Decision != "" {
				continue
			}
			q := fmt.Sprintf("O critério “%s” depende de %s, que a plataforma não tem.", lineClip(it.Criterion, 300), core.NeedNames[it.Needs])
			if strings.TrimSpace(it.Proven) != "" {
				q += " O que dá para comprovar: " + lineClip(it.Proven, 300) + "."
			}
			add(core.ContractQuestion{Kind: core.QuestionUnverifiable, Item: i, Question: q, Recommended: core.OptAccept, Assumes: "o critério segue sem verificação aqui e o PR/MR sai para conferência humana dele",
				Options: []core.QuestionOption{{ID: core.OptAccept, Text: "Aceitar sem verificação aqui", Effect: "o PR/MR sai marcado para conferência humana deste critério"},
					{ID: core.OptInsist, Text: "Insistir: comprovar por outro caminho", Effect: "as etapas tentam o caminho que você escrever (simulador, dublê, teste de unidade)", NeedsText: true}}})
		}
	}
	for _, q := range core.ContractQuestionsOf(report.Questions, marks, len(c.Questions)+1) {
		c.Questions = append(c.Questions, q)
	}
	d.Contract = c
	if len(c.Questions) == 0 {
		// Nothing to ask: the demand goes on, as a fix without a question always did (decision 24).
		c.State, c.AnsweredAt = core.ContractAnswered, now
		return false, nil
	}
	e.Store.Event(d.ID, "contract", fmt.Sprintf("A análise entregou o contrato: %d pergunta(s) para uma pessoa responder de uma vez, com as respostas recomendadas marcadas.", len(c.Questions)))
	if link != nil {
		// The linked demand is decided first, as before (decision 31); then the contract waits.
		c.Waiting = "a decisão sobre a demanda ligada"
		e.declareLink(d, link, core.AwaitingApproval)
		return true, nil
	}
	d.Status, d.Error = core.AwaitingApproval, ""
	e.waitHuman(*d, core.AwaitingApproval, contractMessage(*d))
	return true, nil
}

// contractMessage is the notice of the stop of the contract.
func contractMessage(d core.Demand) string {
	kinds := map[string]int{}
	for _, q := range d.Contract.Questions {
		kinds[q.Kind]++
	}
	parts := []string{}
	for _, k := range []string{core.QuestionProposal, core.QuestionRule, core.QuestionPreexisting, core.QuestionUnverifiable, core.QuestionAsked} {
		if kinds[k] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", kinds[k], strings.ToLower(core.QuestionKindNames[k])))
		}
	}
	return fmt.Sprintf("A análise espera as respostas do contrato (%s). Responda tudo de uma vez, ou mantenha as recomendadas; depois disso a demanda segue sem perguntar de novo.", strings.Join(parts, ", "))
}

// AnswerContract records the answers of by to the contract of the demand id; recommended keeps the
// recommended answer of the questions left. With every question answered, it applies the contract and
// the demand goes on; otherwise it keeps waiting for the rest.
func (e *Engine) AnswerContract(id string, answers []core.ContractAnswer, recommended bool, by string) (core.Demand, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if _, ok := e.active[id]; ok || !core.ContractWaiting(d) {
		return d, ErrNoContract
	}
	return e.answerContract(d, answers, recommended, by)
}

// answerContract is AnswerContract under the lock, for the routes of each part too.
func (e *Engine) answerContract(d core.Demand, answers []core.ContractAnswer, recommended bool, by string) (core.Demand, error) {
	for i := range answers {
		text, err := core.CleanDecisionText(answers[i].Text, false)
		if err != nil {
			return d, err
		}
		answers[i].Text = text
	}
	if err := core.AnswerContract(&d, answers, recommended, by); err != nil {
		return d, err
	}
	message := fmt.Sprintf("%s respondeu %d pergunta(s) do contrato da análise.", by, len(answers))
	if left := len(d.Contract.Unanswered()); left > 0 {
		if recommended {
			return d, errors.New("all_recommended deixou perguntas sem resposta")
		}
		d.UpdatedAt = core.Now()
		if err := e.Store.Put("demand", d.ID, d); err != nil {
			return d, err
		}
		return d, e.Store.Event(d.ID, "contract_partial", fmt.Sprintf("%s Faltam %d; a demanda continua esperando.", message, left))
	}
	applied, parts, err := e.applyContract(&d, by)
	if err != nil {
		return d, err
	}
	d.UpdatedAt = core.Now()
	if err := e.Store.Put("demand", d.ID, d); err != nil {
		return d, err
	}
	// The events of each part, as the routes of before wrote them (notices, history, measures), then
	// the answer of the contract.
	for _, p := range parts {
		if err := e.Store.Event(d.ID, p[0], p[1]); err != nil {
			return d, err
		}
	}
	return d, e.Store.Event(d.ID, "contract_answered", applied)
}

// applyContract applies the answers of a contract with every question answered: the proposal, the rule,
// the problems older than the demand, the criteria the platform cannot verify. A returned proposal or
// a fix turned into an improvement takes the demand back to the analysis, and the contract ends there.
func (e *Engine) applyContract(d *core.Demand, by string) (string, [][2]string, error) {
	c := d.Contract
	now := core.Now()
	for _, q := range c.Questions {
		switch {
		case q.Kind == core.QuestionProposal && q.Answer == core.OptReturn:
			d.ProposalReturns = append(d.ProposalReturns, core.ProposalReturn{By: q.By, At: q.At, Text: q.Text})
			c.State, c.AnsweredBy, c.AnsweredAt = core.ContractReturned, by, now
			d.Status, d.Error = "queued", ""
			return fmt.Sprintf("Contrato da análise respondido por %s: proposta devolvida (%s). A análise refaz a proposta e entrega outro contrato; as outras respostas ficam registradas.", by, lineClip(q.Text, 300)),
				[][2]string{{"proposal_returned", "Proposta devolvida por " + q.By + " no contrato da análise: " + q.Text}}, nil
		case q.Kind == core.QuestionRule && q.Answer == core.OptConvert:
			d.RuleDecisions = append(d.RuleDecisions, core.RuleDecision{Action: core.RuleConverted, Stage: core.Analysis, Rule: d.RuleBlock.BusinessRule, By: q.By, At: q.At, Text: q.Text})
			c.State, c.AnsweredBy, c.AnsweredAt = core.ContractConverted, by, now
			d.Kind, d.Stage, d.Status, d.Error = core.Improvement, core.Analysis, "queued", ""
			d.NameBranch()
			d.RuleBlock, d.RuleFlag, d.Proposal, d.ProposalReturns, d.Preexisting = nil, nil, nil, nil, nil
			d.Feedback = []string{}
			return fmt.Sprintf("Contrato da análise respondido por %s: convertida em melhoria (%s). A análise escreve a proposta.", by, lineClip(q.Text, 300)),
				[][2]string{{"converted", "Convertida em melhoria por " + q.By + " no contrato da análise: " + q.Text}}, nil
		}
	}
	events := [][2]string{}
	texts := func(kind string) ([]string, string) {
		choices, notes := []string{}, []string{}
		for _, q := range c.AnswersOf(kind) {
			choices = append(choices, q.Answer)
			if q.Text != "" {
				notes = append(notes, q.ID+": "+q.Text)
			}
		}
		return choices, strings.Join(notes, " ")
	}
	parts := []string{}
	if choices, text := texts(core.QuestionPreexisting); len(choices) > 0 {
		if err := e.validatePreexistingChoices(d, choices); err != nil {
			return "", nil, err
		}
		message, err := core.DecidePreexisting(d, choices, text, by)
		if err != nil {
			return "", nil, err
		}
		parts = append(parts, message)
		events = append(events, [2]string{"preexisting_decided", message})
	}
	if choices, text := texts(core.QuestionUnverifiable); len(choices) > 0 {
		message, err := core.DecideUnverifiable(d, choices, text, by)
		if err != nil {
			return "", nil, err
		}
		parts = append(parts, message)
		events = append(events, [2]string{"unverifiable_decided", message})
	}
	for _, q := range c.Questions {
		switch q.Kind {
		case core.QuestionProposal:
			// Each answer keeps who gave it, and when (one route may have answered it before).
			d.Proposal.ApprovedBy, d.Proposal.ApprovedAt = q.By, q.At
			refined := e.refineOnApproval(d)
			parts = append(parts, "Proposta aprovada."+refined)
			events = append(events, [2]string{"proposal_approved", "Proposta aprovada por " + q.By + " no contrato da análise." + refined})
		case core.QuestionRule:
			d.RuleDecisions = append(d.RuleDecisions, core.RuleDecision{Action: core.RuleAccepted, Stage: core.Analysis, Rule: d.RuleBlock.BusinessRule, By: q.By, At: q.At, Text: q.Text})
			d.RuleBlock = nil
			parts = append(parts, "Mudança de regra de negócio aceita.")
			events = append(events, [2]string{"rule_accepted", "Mudança de regra de negócio aceita por " + q.By + " no contrato da análise."})
		}
	}
	c.State, c.AnsweredBy, c.AnsweredAt = core.ContractAnswered, by, now
	d.Stage, d.Status, d.Error = core.Development, "queued", ""
	message := fmt.Sprintf("Contrato da análise respondido por %s: %s. O desenvolvimento começa com as respostas como parte do pedido.", by, core.ContractSummary(*c))
	if len(parts) > 0 {
		message += " " + strings.Join(parts, " ")
	}
	return message, events, nil
}

// contractPart answers, for a route of one part (proposal/approve, rule/accept, preexisting,
// unverifiable), the questions of kind of a demand that waits for its contract, with choices in order
// (a single choice answers every question of the kind). It keeps the demand waiting for the rest.
func (e *Engine) contractPart(d core.Demand, kind string, choices []string, text, by string) (core.Demand, error) {
	answers := []core.ContractAnswer{}
	k := 0
	for _, q := range d.Contract.Questions {
		if q.Kind != kind || q.Answer != "" {
			continue
		}
		choice := ""
		switch {
		case k < len(choices):
			choice = choices[k]
		case len(choices) == 1:
			choice = choices[0]
		}
		k++
		if choice == "" {
			return d, fmt.Errorf("responda cada pergunta de %s do contrato: %d recebida(s)", strings.ToLower(core.QuestionKindNames[kind]), len(choices))
		}
		answers = append(answers, core.ContractAnswer{ID: q.ID, Option: choice, Text: text})
	}
	if len(answers) == 0 {
		return d, fmt.Errorf("o contrato desta demanda não tem pergunta de %s a responder: use POST /api/v1/demands/%s/contract", strings.ToLower(core.QuestionKindNames[kind]), d.ID)
	}
	return e.answerContract(d, answers, false, by)
}

// contractStop is the stop of a development that assumed something that changes what the demand
// delivers (decision 99): scope, for a person. The caller saves.
func (e *Engine) contractStop(d *core.Demand, scope []core.Premise) {
	parts := []string{}
	for _, p := range scope {
		parts = append(parts, p.ID+": "+lineClip(p.Premise, 300))
	}
	d.Status = "failed"
	d.Error = core.ScopeStopPrefix + "o desenvolvimento assumiu o que muda o que a demanda entrega (" + strings.Join(parts, "; ") + "). Uma pessoa decide: orientar e retomar dentro do pedido, ou mudar o pedido."
	e.waitHuman(*d, "error", d.Error)
}

// contractUnverifiable is a criterion a stage after the analysis cannot verify, under the contract: it
// goes on with a reservation (accepted by the controller, the PR/MR for a human check) instead of
// waiting for a person, and the stage runs again with it. A declaration in which nothing could be
// proved still waits for a person (access). It says whether it decided. The caller saves.
func (e *Engine) contractUnverifiable(d *core.Demand, r core.Run, a core.Agent, list []core.Unverifiable) bool {
	if !contracted(*d) {
		return false
	}
	for _, u := range list {
		if strings.TrimSpace(u.Proven) == "" {
			return false
		}
	}
	added := core.DeclareUnverifiable(d, d.Stage, r.ID, a.ID, list)
	choices := make([]string, len(core.PendingUnverifiable(*d)))
	for i := range choices {
		choices[i] = core.UnverifiableAccept
	}
	if _, err := core.DecideUnverifiable(d, choices, "", core.ContractActor); err != nil {
		return false
	}
	names := []string{}
	for _, it := range added {
		names = append(names, "“"+lineClip(it.Criterion, 200)+"”")
	}
	core.AddAutoDecision(d, core.AutoDecision{Kind: core.AutoUnverifiable, Stage: d.Stage, Iteration: d.Iteration, RunID: r.ID, At: core.Now(),
		Text: fmt.Sprintf("Critério(s) %s sem como verificar nesta plataforma, declarado(s) por %s depois da análise: seguiram com ressalva, e o PR/MR sai para conferência humana deles.", strings.Join(names, ", "), stageLabels[d.Stage])})
	d.Status, d.Error = "queued", ""
	e.Store.Event(d.ID, "self_decision", fmt.Sprintf("%s: decidido sem uma pessoa (decisão 99): %d critério(s) que a plataforma não verifica seguiram com ressalva; a etapa roda de novo com eles aceitos.", stageLabels[d.Stage], len(added)))
	return true
}

// contractRule says that the review of a fix flagged a rule change a person already accepted in the
// contract: it goes on, with the decision recorded. The caller saves.
func (e *Engine) contractRule(d *core.Demand, r core.Run, rule core.BusinessRule) bool {
	if !contracted(*d) {
		return false
	}
	for _, x := range d.RuleDecisions {
		if x.Action == core.RuleAccepted && x.Stage == core.Analysis {
			core.AddAutoDecision(d, core.AutoDecision{Kind: core.AutoRuleContract, Stage: d.Stage, Iteration: d.Iteration, RunID: r.ID, At: core.Now(),
				Text: fmt.Sprintf("A homologação sinalizou mudança de regra de negócio (%s); %s já a aceitou no contrato da análise, e a demanda seguiu.", lineClip(rule.Change, 300), x.By)})
			return true
		}
	}
	return false
}

// contractRefusal is the correction the controller asks of the questions of an analysis under the
// contract, in one reopening at most: after it, the questions go to the person as they came, marked
// (holdContract), instead of costing the stage. repairs are the reopenings of the run so far.
func contractRefusal(d core.Demand, report core.Report, repairs []core.ReportRepair) string {
	if d.Stage != core.Analysis || !contractOn(d) || len(report.Questions) == 0 {
		return ""
	}
	if len(repairs) >= runner.MaxRepairs {
		// No reopening left: the questions go as they came, marked, and the round is not lost.
		return ""
	}
	for _, x := range repairs {
		if strings.Contains(x.Refusal, core.QuestionRefusalHead) {
			return ""
		}
	}
	return core.QuestionRefusalText(core.QuestionRefusals(d, report.Questions))
}

// contractReportError is what the controller never accepts in a report under the contract: premises
// out of development or out of their form, and a criterion of the analysis out of the closed list.
func contractReportError(d core.Demand, report core.Report) error {
	if !contractOn(d) {
		return nil
	}
	if err := core.ValidatePremises(d.Stage, report.Premises); err != nil {
		return err
	}
	if d.Stage == core.Analysis && len(report.Unverifiable) > 0 {
		return core.ValidateUnverifiable(report.Unverifiable)
	}
	return nil
}

// contractParts is a route of one part whose request also decides the problems older than the demand
// (proposal/approve and rule/accept, with their choices): the problems first, then the part.
func (e *Engine) contractParts(d core.Demand, kind, option string, choices []string, text, by string) (core.Demand, error) {
	if len(choices) > 0 && len(d.Contract.AnswersOf(core.QuestionPreexisting)) > 0 {
		var err error
		if d, err = e.contractPart(d, core.QuestionPreexisting, choices, "", by); err != nil {
			return d, err
		}
		if !core.ContractWaiting(d) {
			return d, nil
		}
	}
	return e.contractPart(d, kind, []string{option}, text, by)
}

// ruleQuestionVerb is what the analysis declared of the business rule, as the whole predicate of the
// question of the contract: the answers of ruleAnswers are labels, not verbs.
func ruleQuestionVerb(changes string) string {
	if changes == core.RuleUncertain {
		return "pode mudar a regra de negócio (a análise ficou em dúvida)"
	}
	return "muda a regra de negócio"
}

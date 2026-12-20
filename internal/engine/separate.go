package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

// A problem older than the demand found after the analysis, treated without a person (decision 95;
// core/autonomy.go). The stage declares it in preexisting with the criteria it keeps from being
// proved and the file of its output that reproduces it without the demand, and goes on. Here the
// controller reads the declaration (in reportRefusal, so that a form it cannot accept is corrected
// in the session, and in Step), checks the reproduction, opens or cites the follow-up card, keeps
// the reservations of the criteria and writes each decision. An item that names an official check
// or its cases goes on to decision 35 untouched: the stop and the decision of a person.

// separateOn says whether the rule judges the report of the current stage of d.
func separateOn(d core.Demand) bool {
	return d.Separate && core.SeparateApplies(d) && core.SeparateStage(d.Stage)
}

// separateBlocked is the refusal of a stage that stopped only for a problem older than the demand:
// the start of its text tells the decision of a stage that went on (AutoNotStopped).
const separateBlocked = "problema anterior à demanda não para a etapa (decisão 95)"

// separateItem is an item of the rule with what the controller checked.
type separateItem struct {
	core.Preexisting
	verified bool
	why      string
}

// separation is the reading of the preexisting items of a report: the ones of the official checks
// (gate, decision 35), the others with what the controller checked, the criteria the verified ones
// keep from being proved and, when the controller cannot accept the declaration, why.
type separation struct {
	gate    []core.Preexisting
	items   []separateItem
	reserve []string
	refusal string
	// analysis says the items are of the analysis under the contract (decision 99, contract.go).
	analysis bool
}

// separation reads the declaration of report, the report of run runID of d; partial says the report is
// the partial delivery of a stage whose time ended (decision 85), which may stop without finishing.
func (e *Engine) separation(ctx context.Context, d core.Demand, runID string, report core.Report, workspace, baseline string, partial bool) separation {
	var s separation
	if !separateOn(d) {
		s.gate = report.Preexisting
		return s
	}
	gate, agent := core.SplitPreexisting(report.Preexisting)
	s.gate = gate
	checks := []separateItem{}
	if baselineOn(d) && len(gate) > 0 {
		// Decision 96: the failure of an official check is compared with the base by the controller,
		// in the round of the checks; what the stage declares about it releases nothing and stops
		// nothing. It stays as an observation.
		if err := core.ValidatePreexisting(gate, d.Product.Checks); err != nil {
			s.refusal = "parecer inválido: " + err.Error()
			return s
		}
		for _, p := range gate {
			p.Criteria, p.BaseEvidence, p.ProblemID, p.OpenCard = nil, "", "", ""
			checks = append(checks, separateItem{Preexisting: p, why: "cita verificação oficial do produto: o controlador compara a verificação que falha com o commit de destino, sem a demanda, e decide (decisão 96)"})
		}
		s.gate = nil
	}
	if len(agent) == 0 && len(checks) == 0 {
		return s
	}
	if err := core.ValidatePreexisting(agent, nil); err != nil {
		s.refusal = "parecer inválido: " + err.Error()
		return s
	}
	if report.Verdict == "blocked" && len(s.gate) == 0 && len(report.Unverifiable) == 0 && !partial {
		s.refusal = separateBlocked + ": o problema que você declarou em preexisting não impede a etapa de seguir. Entregue o parecer completo do seu trabalho, com verdict passed ou changes_requested conforme as regras da etapa, e mantenha o problema em preexisting, com criteria (os critérios que ele impede de provar) e base_evidence (o arquivo da pasta de saída que o reproduz sem a demanda). O controlador trata o problema separadamente e abre o card de acompanhamento; nenhuma pessoa precisa decidir."
		if len(checks) > 0 {
			s.refusal += " A falha de uma verificação oficial do produto também não para a etapa: o controlador roda a verificação que falhou no commit de destino, sem a demanda; o que falha lá do mesmo jeito é separado, e o resto volta ao desenvolvimento."
		}
		return s
	}
	s.items = append(s.items, checks...)
	items := core.AcceptanceItems(d)
	changed := e.changedFiles(ctx, d, workspace, baseline)
	out := filepath.Join(e.Root, "runs", runID, "output")
	for i, p := range agent {
		ids := []string{}
		for _, c := range p.Criteria {
			if strings.TrimSpace(c) == "" {
				continue
			}
			it, ok := core.AcceptanceItemOf(items, criterionID(c))
			if !ok {
				s.refusal = fmt.Sprintf("o problema anterior %d de preexisting cita em criteria “%s”, que não é um critério de aceite da demanda: use os identificadores da seção de critérios (CA1, CA2…), ou deixe criteria vazia se ele não impede provar nenhum", i+1, lineClip(c, 80))
				return s
			}
			ids = core.Add(ids, it.ID)
		}
		p.Criteria = core.SortedCriteria(ids)
		item := separateItem{Preexisting: p}
		file := citedFile(p.Where, changed)
		switch {
		case file != "" && d.Stage != core.Development:
			// Decision 95: a problem older than the demand never becomes a defect through the door of a
			// criterion, nor a defect a problem older than the demand.
			s.refusal = fmt.Sprintf("o problema anterior %d de preexisting cita em where o arquivo %s, que esta demanda alterou: não é problema anterior à demanda. Se ele viola um critério de aceite ou é regressão causada pela mudança, é um achado em finding_details (kind defect) com a base da regra do que devolve a demanda (basis criterion com criterion_id, ou regression com base_evidence); se não, tire-o de preexisting e registre-o como observação", i+1, file)
			return s
		case file != "":
			item.why = "o lugar do problema cita o arquivo " + file + ", que esta demanda alterou"
		case strings.TrimSpace(p.BaseEvidence) == "":
			item.why = "sem base_evidence: a reprodução sem a demanda não foi entregue"
		case !runner.OutputArtifact(out, p.BaseEvidence):
			item.why = "base_evidence “" + lineClip(p.BaseEvidence, 120) + "” não é um arquivo da pasta de saída da execução"
		default:
			item.verified = true
			s.reserve = append(s.reserve, p.Criteria...)
		}
		s.items = append(s.items, item)
	}
	s.reserve = core.SortedCriteria(s.reserve)
	return s
}

// criterionID is the identifier at the start of a criterion as a stage may write it ("CA2: texto").
func criterionID(c string) string {
	c = strings.TrimSpace(c)
	if i := strings.IndexAny(c, ": "); i > 0 {
		return c[:i]
	}
	return c
}

func lineClip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// reserving is d with the reservations the verified items of the separation would keep, for the
// judgment of the book of the same report: a criterion a verified problem keeps from being proved
// is not missing from the approval.
func (s separation) reserving(d core.Demand) core.Demand {
	if len(s.reserve) == 0 {
		return d
	}
	a := core.AutoDecisions{}
	if d.Autonomy != nil {
		a.Reservations = append(a.Reservations, d.Autonomy.Reservations...)
	}
	for _, id := range s.reserve {
		a.Reservations = append(a.Reservations, core.CriterionReservation{Criterion: id, State: core.ReservationAccepted, Iteration: d.Iteration})
	}
	d.Autonomy = &a
	return d
}

// changedFiles are the files the demand changed until now: the diff of its candidate and the files of
// the entry, when it has a workspace.
func (e *Engine) changedFiles(ctx context.Context, d core.Demand, workspace, baseline string) []string {
	files := []string{}
	if e.Git != nil && d.CandidateSHA != "" {
		if base, err := e.Git.DemandBase(ctx, d); err == nil {
			if list, err := e.Git.ChangedFiles(ctx, d, base); err == nil {
				files = append(files, list...)
			}
		}
	}
	if workspace != "" && baseline != "" {
		if _, own, err := gitops.Changes(ctx, workspace, baseline); err == nil {
			files = append(files, own...)
		}
	}
	return files
}

// citedFile is the file of files the place of a problem cites: its path, or its name when the name
// has an extension and stands as a word of the text.
func citedFile(where string, files []string) string {
	w := strings.ToLower(strings.ReplaceAll(where, `\`, "/"))
	if strings.TrimSpace(w) == "" {
		return ""
	}
	for _, f := range files {
		lf := strings.ToLower(f)
		if lf != "" && wordIn(w, lf, true) {
			return f
		}
		// The bare name: another folder with a file of the same name is not this file.
		if base := filepath.Base(lf); base != lf && strings.Contains(base, ".") && len(base) >= 5 && wordIn(w, base, false) {
			return f
		}
	}
	return ""
}

// wordIn says whether s has w with no letter, digit or part of a path right before or after it;
// folders says that a path may come before it (a longer path that ends with w).
func wordIn(s, w string, folders bool) bool {
	part := func(b byte) bool {
		return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_' || b == '-' || b == '/' || b == '.' || b >= 0x80
	}
	for from := 0; ; {
		i := strings.Index(s[from:], w)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(w)
		before := i == 0 || !part(s[i-1]) || (folders && s[i-1] == '/')
		after := end == len(s) || !part(s[end]) || (s[end] == '.' && (end+1 == len(s) || !part(s[end+1])))
		if before && after {
			return true
		}
		from = i + 1
	}
}

// applySeparation records what the rule decided for an accepted entry: the problems and their cards,
// the observations, the reservations (accepted when testing or review approves, pending otherwise),
// the reservations a later stage proved (covered: the criteria the book counted for the entry) and the
// findings recorded as separated. With every criterion under a reservation, nothing can be proved
// here: it returns the stop for lack of access. secrets are masked in what the agent wrote. The caller
// saves the demand and the run.
func (e *Engine) applySeparation(d *core.Demand, r *core.Run, a core.Agent, s separation, verdict string, covered, findings []string, secrets []string) error {
	if !separateOn(*d) && !(s.analysis && analysisSeparate(*d)) {
		return nil
	}
	rec := &core.RunAutonomy{Declared: len(s.items), Gate: len(s.gate), Findings: len(findings)}
	r.Autonomy = rec
	now := core.Now()
	mask := func(x string) string { return security.Redact(x, secrets...) }
	base := core.AutoDecision{Stage: d.Stage, Iteration: d.Iteration, RunID: r.ID, At: now}
	add := func(x core.AutoDecision) core.AutoDecision {
		x.Stage, x.Iteration, x.RunID, x.At = base.Stage, base.Iteration, base.RunID, base.At
		return core.AddAutoDecision(d, x)
	}
	summary := []string{}
	for _, rep := range r.Repairs {
		if strings.Contains(rep.Refusal, separateBlocked) && rep.Result == "corrected" {
			rec.NotStopped = true
		}
	}
	if rec.NotStopped {
		add(core.AutoDecision{Kind: core.AutoNotStopped, Text: "A etapa tinha parado só por problema anterior à demanda; o controlador pediu, na mesma sessão, o parecer completo, e ela seguiu sem esperar uma pessoa."})
		summary = append(summary, "seguiu sem parar por problema anterior")
	}
	if len(findings) > 0 {
		add(core.AutoDecision{Kind: core.AutoFindingSeparate, Text: "Achado(s) " + strings.Join(findings, ", ") + " de problema anterior à demanda registrado(s) como tratado(s) separadamente, em vez de esperar a decisão de uma pessoa."})
	}
	approved := verdict == "passed" && d.Stage != core.Development
	declared := map[string]bool{}
	// The problems this entry separated or confirmed: one decision each.
	separated, confirmed := map[string]bool{}, map[string]bool{}
	for _, it := range s.items {
		p := core.SeparatedProblem{Preexisting: it.Preexisting, Stage: d.Stage, Iteration: d.Iteration, RunID: r.ID, AgentID: a.ID, At: now, Verified: it.verified, Why: it.why}
		p.Problem, p.Where, p.Reproduce, p.Impact, p.BaseEvidence = mask(p.Problem), mask(p.Where), mask(p.Reproduce), mask(p.Impact), mask(p.BaseEvidence)
		p.Checks, p.Cases = nil, nil
		if !it.verified {
			p.ID = nextProblem(d)
			d.Autonomy.Problems = append(d.Autonomy.Problems, p)
			rec.Observations++
			add(core.AutoDecision{Kind: core.AutoObservation, Problem: p.ID, Criteria: p.Criteria, Text: "Registrado como observação, sem card de acompanhamento: " + it.why + "."})
			continue
		}
		rec.Verified++
		if i, cited := knownProblem(*d, p); i >= 0 {
			// The same problem, declared again (20/12/2026): no new problem nor card; the entry is
			// recorded as a confirmation, with its reproduction, and its criteria join the problem's.
			q := &d.Autonomy.Problems[i]
			q.Confirmations = append(q.Confirmations, core.ProblemConfirmation{Stage: d.Stage, Iteration: d.Iteration, RunID: r.ID, AgentID: a.ID, At: now, BaseEvidence: p.BaseEvidence, Criteria: p.Criteria, Cited: cited})
			q.Criteria = core.SortedCriteria(append(append([]string{}, q.Criteria...), p.Criteria...))
			p = *q
			if !confirmed[p.ID] && !separated[p.ID] {
				confirmed[p.ID] = true
				how := "pela semelhança do problema"
				if cited {
					how = "pelo identificador que a etapa citou"
				}
				evidence := ""
				if it.BaseEvidence != "" {
					evidence = ", com a reprodução " + lineClip(mask(it.BaseEvidence), 200)
				}
				card := "sem card"
				if p.FollowRef != "" {
					card = "card " + p.FollowRef
				}
				add(core.AutoDecision{Kind: core.AutoConfirm, Problem: p.ID, Criteria: it.Criteria, FollowUp: p.FollowUp, FollowRef: p.FollowRef, Text: fmt.Sprintf("Confirmou o problema %s, já separado nesta demanda (%s), reconhecido %s%s; nenhum card novo.", p.ID, card, how, evidence)})
			}
		} else {
			p.ID = nextProblem(d)
			e.followUpCard(d, &p)
			kind, text := core.AutoSeparate, "Tratado separadamente: card de acompanhamento "+p.FollowRef+" aberto, em espera."
			switch {
			case p.Cited:
				kind, text = core.AutoSeparateCited, "Tratado separadamente: o card de acompanhamento "+p.FollowRef+" já estava aberto para ele; esta demanda foi registrada como mais uma origem."
				if p.CardCited {
					text = "Tratado separadamente: a etapa citou o card de acompanhamento " + p.FollowRef + ", já aberto para ele; esta demanda foi registrada como mais uma origem."
				}
				rec.Cited++
			case p.FollowUp == "":
				kind, text = core.AutoSeparateNoCard, "Tratado separadamente, sem card: "+p.NoCard+". Fica só no PR/MR."
				rec.NoCard++
			default:
				rec.Cards++
			}
			d.Autonomy.Problems = append(d.Autonomy.Problems, p)
			separated[p.ID] = true
			add(core.AutoDecision{Kind: kind, Problem: p.ID, Criteria: p.Criteria, FollowUp: p.FollowUp, FollowRef: p.FollowRef, Text: text})
			if p.FollowRef != "" {
				summary = append(summary, p.ID+" no card "+p.FollowRef)
			} else {
				summary = append(summary, p.ID+" sem card")
			}
		}
		// One decision per problem and entry with the criteria it reserved (20/12/2026).
		state, kind := core.ReservationPending, core.AutoReservePending
		if approved {
			state, kind = core.ReservationAccepted, core.AutoReserve
		}
		changed := []string{}
		for _, id := range it.Criteria {
			declared[id] = true
			if approved {
				rec.Reserved = append(rec.Reserved, id)
			} else {
				rec.Pending = append(rec.Pending, id)
			}
			if reserve(d, core.CriterionReservation{Criterion: id, Text: criterionText(*d, id), Problem: p.ID, Stage: d.Stage, Iteration: d.Iteration, RunID: r.ID, State: state, At: now}) {
				changed = append(changed, id)
			}
		}
		if len(changed) > 0 {
			names := strings.Join(core.CriteriaNames(*d, changed), ", ")
			text := "Critério(s) " + names + " não provado(s) nesta entrada por causa do problema " + p.ID + "; os testes os conferem eles mesmos."
			if approved {
				text = "Critério(s) " + names + " seguiram com ressalva, sem prova, por causa do problema " + p.ID + ": o PR/MR sai em rascunho, para uma pessoa conferir."
			}
			add(core.AutoDecision{Kind: kind, Problem: p.ID, Criteria: changed, FollowUp: p.FollowUp, FollowRef: p.FollowRef, Text: text})
		}
	}
	// A reservation a later stage proved drops: testing and review that counted a proof for its
	// criterion, or, without the book, testing that approved without declaring it again.
	if d.Autonomy != nil && d.Stage != core.Development {
		for i := range d.Autonomy.Reservations {
			res := &d.Autonomy.Reservations[i]
			if res.State == core.ReservationDropped || declared[res.Criterion] {
				continue
			}
			reason := ""
			switch {
			case core.Contains(covered, res.Criterion):
				reason = "provado por " + stageLabels[d.Stage] + " na execução " + r.ID
			case d.Stage == core.Testing && verdict == "passed" && !bookOn(*d):
				reason = "os testes aprovaram sem declarar o problema de novo"
			}
			if reason == "" {
				continue
			}
			res.State, res.Reason = core.ReservationDropped, reason
			rec.Dropped = append(rec.Dropped, res.Criterion)
			add(core.AutoDecision{Kind: core.AutoReserveDropped, Problem: res.Problem, Criteria: []string{res.Criterion}, Text: "Ressalva do critério " + res.Criterion + " retirada: " + reason + "."})
		}
	}
	if len(rec.Reserved) > 0 {
		summary = append(summary, "critério(s) com ressalva: "+strings.Join(rec.Reserved, ", "))
	}
	if len(rec.Pending) > 0 {
		summary = append(summary, "ressalva pendente de conferência pelos testes: "+strings.Join(rec.Pending, ", "))
	}
	if len(rec.Dropped) > 0 {
		summary = append(summary, "ressalva retirada: "+strings.Join(rec.Dropped, ", "))
	}
	if rec.Observations > 0 {
		summary = append(summary, fmt.Sprintf("%d problema(s) anterior(es) sem reprodução conferida, como observação", rec.Observations))
	}
	if len(summary) > 0 {
		e.Store.Event(d.ID, "self_decision", fmt.Sprintf("%s: decidido sem uma pessoa (decisão 95): %s.", stageLabels[d.Stage], strings.Join(summary, "; ")))
	}
	if approved && len(rec.Reserved) > 0 && core.NothingProved(*d) {
		return fmt.Errorf("%snenhum critério de aceite pôde ser provado neste ambiente, por problema(s) anterior(es) à demanda (%s). Uma pessoa precisa dar acesso a um ambiente em que eles não aconteçam, ou resolver o problema, e retomar a etapa", core.AccessStopPrefix, strings.Join(summary, "; "))
	}
	return nil
}

// reserve records a reservation of a criterion, replacing the one not dropped of the same criterion.
// It says whether anything changed.
func reserve(d *core.Demand, x core.CriterionReservation) bool {
	for i, old := range d.Autonomy.Reservations {
		if old.Criterion != x.Criterion || old.State == core.ReservationDropped {
			continue
		}
		if old.State == x.State && old.Iteration == x.Iteration && old.Problem == x.Problem {
			d.Autonomy.Reservations[i].RunID, d.Autonomy.Reservations[i].Stage = x.RunID, x.Stage
			return false
		}
		d.Autonomy.Reservations[i] = x
		return true
	}
	d.Autonomy.Reservations = append(d.Autonomy.Reservations, x)
	return true
}

func criterionText(d core.Demand, id string) string {
	if it, ok := core.AcceptanceItemOf(core.AcceptanceItems(d), id); ok {
		return it.Text
	}
	return ""
}

func nextProblem(d *core.Demand) string {
	if d.Autonomy == nil {
		d.Autonomy = &core.AutoDecisions{}
	}
	return fmt.Sprintf("P%d", len(d.Autonomy.Problems)+1)
}

// knownProblem is the place in d.Autonomy.Problems of the verified problem of a stage that p repeats
// (20/12/2026): the one p cites by its identifier (problem_id), or the first one with the same or a
// similar problem, whatever place each entry wrote; -1 when none. An identifier that is not of the
// demand counts as none cited. cited says it was found by the identifier.
func knownProblem(d core.Demand, p core.SeparatedProblem) (int, bool) {
	if d.Autonomy == nil {
		return -1, false
	}
	ok := func(old core.SeparatedProblem) bool { return old.Verified && old.Gate == nil }
	if id := strings.ToUpper(strings.TrimSpace(p.ProblemID)); id != "" {
		for i, old := range d.Autonomy.Problems {
			if old.ID == id && ok(old) {
				return i, true
			}
		}
	}
	// The open card the entry cited, when a problem of this demand already has it.
	if ref := strings.TrimSpace(p.OpenCard); ref != "" {
		for i, old := range d.Autonomy.Problems {
			if ok(old) && old.FollowRef != "" && strings.EqualFold(old.FollowRef, ref) {
				return i, true
			}
		}
	}
	for i, old := range d.Autonomy.Problems {
		if ok(old) && core.SameDemandProblem(old, p.Problem) {
			return i, false
		}
	}
	return -1, false
}

// followUpCard gives the verified problem p of d its follow-up card: the open one of the product the
// duplicate rule finds, with d recorded as one more origin, or a new demand of the same product, a
// correction on hold in the backlog, opened by the Praxis, which no agent takes until a person
// releases it and which writes nothing to the board of the product. Above the limits there is none
// (p.NoCard says why). Under the engine lock: two demands never open two cards for one problem.
func (e *Engine) followUpCard(d *core.Demand, p *core.SeparatedProblem) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ds, err := store.List[core.Demand](e.Store, "demand")
	if err != nil {
		p.NoCard = "a lista de demandas não pôde ser lida"
		return
	}
	origin := core.FollowUpOrigin{DemandID: d.ID, Ref: d.Ref, Title: d.Title, Problem: p.ID, Text: lineClip(p.Problem, 300), Stage: d.Stage, RunID: p.RunID, At: p.At}
	open := 0
	// The card the stage cited in open_card (20/12/2026): an open follow-up card of the same product,
	// not of an official check, cited without looking at the similarity. Any other ref counts as
	// none, without refusing the report, and the rule of similarity follows.
	cited := -1
	if ref := strings.TrimSpace(p.OpenCard); ref != "" && p.Gate == nil {
		for i, x := range ds {
			if x.ID != d.ID && x.ProductID == d.ProductID && core.FollowUpOpen(x) && len(x.FollowUp.Gates) == 0 && strings.EqualFold(x.Ref, ref) {
				cited = i
				break
			}
		}
		p.CardCited = cited >= 0
		if cited < 0 {
			e.Store.Event(d.ID, "follow_up_ref_ignored", fmt.Sprintf("Problema anterior %s: a etapa citou o card %s, que não é um card de acompanhamento aberto deste produto; a ref foi ignorada e valeu a regra de semelhança.", p.ID, lineClip(ref, 40)))
		}
	}
	for i, x := range ds {
		if x.ProductID != d.ProductID || !core.FollowUpOpen(x) {
			continue
		}
		open++
		if cited >= 0 {
			if i != cited {
				continue
			}
		} else if p.Gate != nil {
			// A failure of an official check (decision 96): the same check, case and signature.
			if !core.SameGate(x.FollowUp.Gates, p.Gate.Keys()) {
				continue
			}
			for _, k := range p.Gate.Keys() {
				x.FollowUp.Gates = core.Add(x.FollowUp.Gates, k)
			}
		} else if !core.SameProblem(*x.FollowUp, p.Where, p.Problem) {
			continue
		}
		x.FollowUp.Origins = append(x.FollowUp.Origins, origin)
		x.UpdatedAt = core.Now()
		if err := e.Store.Put("demand", x.ID, x); err != nil {
			p.NoCard = "o card de acompanhamento já aberto não pôde ser atualizado"
			return
		}
		e.Store.Event(x.ID, "follow_up_cited", fmt.Sprintf("A demanda “%s” (%s) declarou o mesmo problema na etapa de %s: registrada como mais uma origem deste card.", d.Title, refOrID(*d), stageLabels[d.Stage]))
		e.Store.Event(d.ID, "follow_up_cited", fmt.Sprintf("Problema anterior %s: o card de acompanhamento %s (“%s”) já estava aberto para ele; esta demanda foi registrada como mais uma origem.", p.ID, x.Ref, x.Title))
		p.FollowUp, p.FollowRef, p.Cited = x.ID, x.Ref, true
		return
	}
	mine := 0
	if d.Autonomy != nil {
		for _, x := range d.Autonomy.Decisions {
			if x.Kind == core.AutoSeparate {
				mine++
			}
		}
	}
	switch {
	case mine >= core.MaxFollowUpsPerDemand:
		p.NoCard = fmt.Sprintf("esta demanda já abriu %d cards de acompanhamento, o limite", mine)
		return
	case open >= core.MaxOpenFollowUps:
		p.NoCard = fmt.Sprintf("o produto já tem %d cards de acompanhamento abertos, o limite", open)
		return
	}
	product := d.Product
	var current core.Product
	if e.Store.Get("product", d.ProductID, &current) == nil {
		product = current
	}
	harness := map[core.Stage]string{}
	for _, st := range core.AgentStages {
		harness[st] = product.StageHarness[st]
	}
	now := core.Now()
	card := core.Demand{ID: core.ID(), ProductID: d.ProductID, Product: product, StageHarness: harness, Status: "paused", Stage: core.Analysis, Iteration: 1, CreatedAt: now, UpdatedAt: now, RequestedBy: core.FollowUpRequestedBy, Feedback: []string{}, Authors: []string{}, Testers: []string{}, Reviewers: []string{}, Kind: core.Bug,
		Error:    "Criada em espera pelo Praxis, para um problema anterior a outra demanda; nenhum agente assume até uma pessoa liberar.",
		FollowUp: &core.FollowUp{Key: core.FollowUpKey(p.Where), ProblemKey: core.FollowUpKey(p.Problem), Origins: []core.FollowUpOrigin{origin}, Problem: lineClip(p.Problem, 1000), Where: lineClip(p.Where, 600)}}
	card.Title = "Problema anterior: " + lineClip(p.Problem, 150)
	where := p.Where
	if strings.TrimSpace(where) == "" {
		where = "não informado"
	}
	card.Description = fmt.Sprintf("Aberto pelo Praxis, em espera, a partir da demanda “%s” (%s), na etapa de %s (execução %s): um problema anterior a ela, que ela tratou separadamente sem uma pessoa (decisão 95). Nenhum agente assume este card até uma pessoa liberar.\n\nProblema: %s\n\nOnde: %s\n\nComo reproduzir: %s\n\nImpacto: %s\n\nReprodução sem a demanda: arquivo %s da pasta de saída da execução %s.",
		d.Title, refOrID(*d), stageLabels[d.Stage], p.RunID, p.Problem, where, p.Reproduce, p.Impact, p.BaseEvidence, p.RunID)
	card.Acceptance = "- O problema descrito deixa de acontecer, pelo mesmo passo a passo de reprodução."
	if g := p.Gate; g != nil {
		// A failure of an official check the controller saw on the target too (decision 96).
		card.FollowUp.Gates = g.Keys()
		cases := "a verificação inteira (ela não separa casos)"
		if !g.Whole {
			cases = "os casos " + strings.Join(p.Cases, ", ")
		}
		card.Description = fmt.Sprintf("Aberto pelo Praxis, em espera, a partir da demanda “%s” (%s), na execução %s: a verificação oficial %s falhou nela e também no commit de destino %s, sem a demanda, em %s, com a mesma assinatura (decisão 96). A demanda seguiu; esta falha é anterior a ela. Nenhum agente assume este card até uma pessoa liberar.\n\nComo reproduzir: %s\n\nA observação da base e as evidências estão na pasta base da execução %s.",
			d.Title, refOrID(*d), p.RunID, g.Check, short(g.TargetSHA), cases, p.Reproduce, g.BaseRunID)
		card.Acceptance = fmt.Sprintf("- A verificação %s passa em %s, no commit de destino.", g.Check, cases)
	}
	card.Ref = e.followUpRef(*d)
	card.NameBranch()
	if _, _, err := e.Store.CreateDemand(card, "", ""); err != nil {
		p.NoCard = "o card de acompanhamento não pôde ser criado"
		return
	}
	e.Store.Event(card.ID, "created", fmt.Sprintf("Demanda aberta pelo Praxis, em espera, correção (bug): problema anterior à demanda “%s” (%s), declarado na etapa de %s. Nenhum agente assume até uma pessoa liberar; nada foi escrito no quadro do produto.", d.Title, refOrID(*d), stageLabels[d.Stage]))
	e.Store.Event(d.ID, "follow_up_opened", fmt.Sprintf("Problema anterior %s: card de acompanhamento %s aberto, em espera (“%s”).", p.ID, card.Ref, card.Title))
	p.FollowUp, p.FollowRef = card.ID, card.Ref
}

// followUpRef is the first free ref <ref of d>-A<n> of the product.
func (e *Engine) followUpRef(d core.Demand) string {
	base := d.Ref
	if base == "" {
		base = d.ID[:8]
	}
	for n := 1; ; n++ {
		suffix := fmt.Sprintf("%s%d", core.FollowUpRefSuffix, n)
		b := base
		if len(b)+len(suffix) > 40 {
			b = b[:40-len(suffix)]
		}
		if ref := b + suffix; !e.refUsed(d.ProductID, ref) {
			return ref
		}
	}
}

func refOrID(d core.Demand) string {
	if d.Ref != "" {
		return d.Ref
	}
	return d.ID
}

// withoutRule is a list of items of the official checks as decision 35 records them: without the
// fields of decision 95, so that their fingerprints are the ones of before.
func withoutRule(list []core.Preexisting) []core.Preexisting {
	out := make([]core.Preexisting, 0, len(list))
	for _, p := range list {
		p.Criteria, p.BaseEvidence, p.ProblemID, p.OpenCard = nil, "", "", ""
		out = append(out, p)
	}
	return out
}

// openFollowUps are the open follow-up cards of the product of d a stage under the rule receives, to
// cite the one of a problem it declares (20/12/2026): the cards a stage declared (not the ones of an
// official check), other than d, the newest first, up to the limit of open cards of a product.
func (e *Engine) openFollowUps(d core.Demand) []core.OpenFollowUp {
	if !separateOn(d) && !analysisSeparate(d) {
		return nil
	}
	ds, err := store.List[core.Demand](e.Store, "demand")
	if err != nil {
		return nil
	}
	cards := []core.Demand{}
	for _, x := range ds {
		// The cards this demand opened are in its own section (PROBLEMAS ANTERIORES JÁ TRATADOS
		// SEPARADAMENTE), by their P<n>.
		if x.ID == d.ID || x.ProductID != d.ProductID || !core.FollowUpOpen(x) {
			continue
		}
		mine := len(x.FollowUp.Origins) > 0 && x.FollowUp.Origins[0].DemandID == d.ID
		if len(x.FollowUp.Gates) == 0 && x.Ref != "" && !mine {
			cards = append(cards, x)
		}
	}
	sort.SliceStable(cards, func(i, j int) bool { return earlier(cards[j].CreatedAt, cards[i].CreatedAt) })
	if len(cards) > core.MaxOpenFollowUps {
		cards = cards[:core.MaxOpenFollowUps]
	}
	out := []core.OpenFollowUp{}
	for _, x := range cards {
		o := core.OpenFollowUpOf(x)
		o.Problem, o.Where = security.Redact(o.Problem), security.Redact(o.Where)
		out = append(out, o)
	}
	return out
}

// openFollowUpsFile is input/acompanhamento.json; nil without cards.
func openFollowUpsFile(cards []core.OpenFollowUp) []byte {
	if len(cards) == 0 {
		return nil
	}
	return []byte(core.JSON(struct {
		Cards []core.OpenFollowUp `json:"cards"`
	}{cards}))
}

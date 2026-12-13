package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

type RoomActionView struct {
	RegistryID string `json:"registry_id,omitempty"`
	Kind       string `json:"kind"`
	Label      string `json:"label"`
	CanPrepare bool   `json:"can_prepare"`
	Reason     string `json:"reason,omitempty"`
}
type RoomStageView struct {
	ID    core.Stage `json:"id"`
	Label string     `json:"label"`
}
type RoomAlternativeView struct {
	Label  string `json:"label"`
	WhyNot string `json:"why_not"`
}
type RoomQuestionView struct {
	DemandID       string                `json:"demand_id"`
	Title          string                `json:"title"`
	QuestionID     string                `json:"question_id,omitempty"`
	CoordinationID string                `json:"coordination_id,omitempty"`
	Version        string                `json:"version"`
	Block          string                `json:"block"`
	Impact         string                `json:"impact"`
	Evidence       []string              `json:"evidence"`
	Attempts       string                `json:"attempts"`
	Recommendation string                `json:"recommendation"`
	Alternatives   []RoomAlternativeView `json:"alternatives"`
	Question       *QuestionView         `json:"question,omitempty"`
	Actions        []RoomActionView      `json:"actions"`
	Stage          core.Stage            `json:"stage"`
	StageOptions   []RoomStageView       `json:"stage_options"`
	DecisionURL    string                `json:"decision_url"`
	HasPreexisting bool                  `json:"has_preexisting,omitempty"`
}

func roomActor(a store.Actor) Actor {
	out := Actor{Kind: ActorHuman, Name: a.Name, Permissions: a.Permissions, Via: core.ViaChat}
	if a.Kind == "user" {
		out.UserID = a.ID
	}
	return out
}
func (e *Engine) roomDecisionAuthority(a store.Actor, d core.Demand) bool {
	p := e.currentProduct(d)
	return a.Can(core.PermCoordinator) || a.Kind == "user" && p.Owner == a.ID
}
func (e *Engine) roomDemand(c core.ChatDoc, owner, id string) (core.Demand, error) {
	var d core.Demand
	if e.Store.Get("demand", id, &d) != nil || !e.Readable(owner, d) {
		return d, store.ErrRoomNotFound
	}
	if c.DemandID == id {
		return d, nil
	}
	var it core.RecurringCause
	if c.IncidentID != "" && e.Store.Get(core.RecurringKind, c.IncidentID, &it) == nil && core.Contains(it.Demands, id) {
		return d, nil
	}
	return d, store.ErrRoomNotFound
}

// The version includes facts and decisions, but never the room's free messages
// or the notification ladder's delivery counters.
func (e *Engine) roomContext(d core.Demand) (core.RoomDecision, error) {
	x := core.RoomDecision{DemandID: d.ID, DemandVersion: core.CaseDigest(d), StopEventID: e.currentStop(d.ID)}
	var err error
	x.FactBoundary, err = e.Store.RoomFactBoundary(d)
	if err != nil {
		return x, err
	}
	if q, ok := e.CurrentQuestion(d); ok {
		x.QuestionID, x.QuestionVersion = q.ID, core.RoomQuestionVersion(q)
	}
	if c, ok := e.CurrentCoordination(d); ok {
		x.CoordinationID, x.CoordinationVersion = c.ID, core.CaseDigest(c)
	}
	facts, err := e.Store.RoomContextFacts(d, x.StopEventID, x.CoordinationID, x.FactBoundary)
	if err != nil {
		return x, err
	}
	relevant, err := e.roomRelevantFacts(x, d, facts)
	if err != nil {
		return x, err
	}
	x.Version = core.CaseDigest([]any{x.DemandVersion, x.StopEventID, relevant, x.QuestionID, x.QuestionVersion, x.CoordinationID, x.CoordinationVersion})
	return x, nil
}

func (e *Engine) RoomQuestions(owner, id string, audit bool) ([]RoomQuestionView, bool, error) {
	out, next, err := e.RoomQuestionsPage(owner, id, audit, "", "")
	return out, next != "", err
}

func (e *Engine) RoomQuestionsPage(owner, id string, audit bool, after, only string) ([]RoomQuestionView, string, error) {
	c, a, err := e.Room(owner, id, audit)
	if err != nil {
		return nil, "", err
	}
	ids := []string{c.DemandID}
	if c.IncidentID != "" {
		var it core.RecurringCause
		if err = e.Store.Get(core.RecurringKind, c.IncidentID, &it); err != nil {
			return nil, "", err
		}
		ids = it.Demands
	}
	if only != "" {
		if !core.Contains(ids, only) {
			return nil, "", store.ErrRoomNotFound
		}
		ids = []string{only}
	}
	if after != "" {
		i := slices.Index(ids, after)
		if i < 0 {
			return nil, "", store.ErrRoomInput
		}
		ids = ids[i+1:]
	}
	out := []RoomQuestionView{}
	next := ""
	// Bound each projection, including incidents with a large affected set.
	for i, id := range ids {
		if i >= 20 {
			next = ids[i-1]
			break
		}
		d, err := e.roomDemand(c, owner, id)
		if err != nil {
			return nil, "", err
		}
		if !core.Stopped(d) {
			continue
		}
		x, err := e.roomContext(d)
		if err != nil && !errors.Is(err, errFactOverflow) {
			return nil, "", err
		}
		contextErr := err
		v := RoomQuestionView{DemandID: d.ID, Title: d.Title, QuestionID: x.QuestionID, CoordinationID: x.CoordinationID, Version: x.Version, Block: core.QuestionSummary(d, core.Classify(d, "", nil)), Impact: "A demanda permanece parada até uma decisão válida ou nova evidência.", Evidence: []string{}, Alternatives: []RoomAlternativeView{}, Actions: []RoomActionView{}, Stage: d.Stage, StageOptions: []RoomStageView{}, DecisionURL: "#/demands/" + d.ID}
		stages := core.AgentStages
		if d.Kind == core.Test {
			stages = []core.Stage{core.Testing}
		}
		for _, s := range stages {
			v.StageOptions = append(v.StageOptions, RoomStageView{s, stageName(s)})
		}
		var q core.QuestionDoc
		if x.QuestionID != "" {
			e.Store.Get(core.QuestionKind, x.QuestionID, &q)
			qv := e.QuestionView(q, Viewer{UserID: roomActor(a).UserID, Permissions: a.Permissions}, time.Now())
			v.Question = &qv
		}
		var coord core.CoordinationDoc
		if x.CoordinationID != "" && e.Store.Get(core.CoordinationKind, x.CoordinationID, &coord) == nil && coord.Answer != nil {
			v.Block, v.Attempts, v.Recommendation = coord.Answer.Diagnosis, coord.Answer.History, coord.Text
			v.Evidence = coord.Answer.RootCause.Evidence
			for _, alternative := range coord.Answer.Alternatives {
				label := core.RecommendationText(core.CoordAction{Action: alternative.Action}, nil)
				if label == "" {
					label = "Outra ação"
				}
				v.Alternatives = append(v.Alternatives, RoomAlternativeView{Label: label, WhyNot: alternative.WhyNot})
			}
		}
		add := func(kind, label, perm string, available bool) {
			reason := ""
			can := available && !audit && a.Can(perm) && contextErr == nil
			if !available {
				reason = "Indisponível nesta parada."
			} else if !a.Can(perm) {
				reason = "Sem permissão para esta decisão."
			}
			if audit {
				reason = "Leitura de auditoria."
			}
			if contextErr != nil {
				reason = "Há muitos fatos novos; peça nova análise na demanda antes de decidir. A conversa permanece disponível."
			}
			v.Actions = append(v.Actions, RoomActionView{Kind: kind, Label: label, CanPrepare: can, Reason: reason})
		}
		if coord.Answer != nil && coord.Answer.Recommendation.Action.Action != core.ActNone {
			act := coord.Answer.Recommendation.Action.Action
			_, readyErr := e.readyRecommendation(d.ID, coord.ID)
			// Notes issued from a room must have recipients and validity; use guidance.
			add("recommendation", "Confirmar recomendação", core.ActionPerm[act], readyErr == nil && roomRecommendationAllowed(act))
		}
		add("guidance", "Orientar e retomar", core.PermDemandsDecide, Guidable(d))
		add("review", "Solicitar revisão ao responsável", core.PermDemandsOperate, x.StopEventID > 0)
		if q.Ask != nil && q.Ask.Reply == "" {
			add("clarification", "Responder à pergunta para reanálise", core.PermChat, v.Question != nil && v.Question.CanReply)
		}
		if d.Preexisting != nil {
			v.HasPreexisting = true
			add("preexisting", "Delimitar decisão exata", core.PermDemandsDecide, true)
		}
		proposals, err := e.Store.RoomRegistryProposals(d.ID, c.IncidentID)
		if err != nil {
			return nil, "", err
		}
		for _, p := range proposals {
			if p.Status == core.ProposalPending && (p.DemandID == d.ID || c.IncidentID != "" && p.RecurringID == c.IncidentID) {
				available := p.Kind != core.ProposeOwner && p.Kind != core.ProposeCheckMeasurement
				add("registry", "Confirmar ajuste: "+core.ProposalText(p), core.PermProducts, available)
				v.Actions[len(v.Actions)-1].RegistryID = p.ID
				if !available {
					v.Actions[len(v.Actions)-1].Reason = "Confira e complete os dados específicos na decisão de cadastro da demanda."
				}
			}
		}
		out = append(out, v)
	}
	return out, next, nil
}

func roomRecommendationAllowed(act string) bool {
	return core.RiskOf(act) != core.RiskHuman && !core.Contains([]string{core.ActGuide, core.ActMoreCycles, core.ActDecidePreexisting, core.ActNextRoute, core.ActAskPerson}, act)
}

func (e *Engine) PrepareRoomDecision(owner, room string, in core.RoomDecisionInput) (core.RoomDecision, error) {
	if in.Preexisting != nil {
		normalized := *in.Preexisting
		normalized.RequestID = ""
		normalized.Origin = ""
		in.Preexisting = &normalized
	}
	c, a, err := e.Room(owner, room, false)
	if err != nil {
		return core.RoomDecision{}, err
	}
	d, err := e.roomDemand(c, owner, in.DemandID)
	if err != nil {
		return core.RoomDecision{}, err
	}
	if len(in.ClientKey) < 8 || len(in.ClientKey) > 128 {
		return core.RoomDecision{}, store.ErrRoomInput
	}
	requestID := core.CaseDigest([]string{room, owner, in.ClientKey})
	digest := core.CaseDigest(in)
	var old core.RoomDecision
	if e.Store.Get(core.RoomDecisionKind, requestID, &old) == nil {
		if !a.Can(old.Permission) {
			return core.RoomDecision{}, store.ErrRoomForbidden
		}
		if old.InputDigest != digest {
			return old, store.ErrRoomKeyConflict
		}
		return old, nil
	}
	if in.Kind == "review" {
		return e.prepareRoomReview(owner, c, a, d, in, requestID, digest)
	}
	x, err := e.roomContext(d)
	if err != nil {
		return x, err
	}
	if !core.Stopped(d) || in.Version == "" || in.Version != x.Version || in.QuestionID != "" && in.QuestionID != x.QuestionID || in.CoordinationID != "" && in.CoordinationID != x.CoordinationID {
		return x, store.ErrRoomDecisionConflict
	}
	now := time.Now()
	x.RoomID, x.Kind, x.Status, x.Revision, x.CreatedByID, x.CreatedBy, x.CreatedAt = room, in.Kind, "prepared", 1, owner, a.Name, core.Now()
	x.ClientKey, x.InputDigest = in.ClientKey, digest
	x.ConfirmUntil = stamp(now.Add(15 * time.Minute))
	x.Scope = "Somente esta demanda"
	x.Targets = []string{d.ID}
	x.Permission = core.PermDemandsDecide
	clean := func() error { var err error; x.Text, err = core.CleanDecisionText(in.Text, true); return err }
	switch in.Kind {
	case "recommendation":
		coord, err := e.readyRecommendation(d.ID, x.CoordinationID)
		if err != nil {
			return x, err
		}
		act := coord.Answer.Recommendation.Action
		if !roomRecommendationAllowed(act.Action) {
			return x, ErrNotSafe
		}
		x.Action = &act
		x.Permission = core.ActionPerm[act.Action]
		x.Effect = coord.Text + ". " + coord.Answer.Recommendation.Expected
	case "guidance":
		if !Guidable(d) {
			return x, errors.New("esta demanda não pode ser orientada e retomada agora")
		}
		if err = clean(); err != nil {
			return x, err
		}
		until, err := time.Parse(time.RFC3339Nano, in.ExpiresAt)
		if err != nil || !until.After(now) || until.After(now.Add(90*24*time.Hour)) {
			return x, errors.New("validade da orientação deve ser futura e de até 90 dias")
		}
		if len(in.Stages) == 0 || len(in.Stages) > len(core.AgentStages) {
			return x, errors.New("selecione as etapas destinatárias")
		}
		for _, s := range in.Stages {
			if !slices.Contains(core.AgentStages, s) || d.Kind == core.Test && s != core.Testing {
				return x, errors.New("etapa destinatária inválida")
			}
		}
		x.Stages = slices.Clone(in.Stages)
		slices.Sort(x.Stages)
		x.Stages = slices.Compact(x.Stages)
		x.ExpiresAt = stamp(until)
		x.Action = &core.CoordAction{Action: core.ActGuide, DemandID: d.ID, Text: x.Text}
		x.Effect = "Registrar a orientação somente para as etapas indicadas e retomar a demanda na etapa atual. Aprovações e verificações continuam obrigatórias."
	case "clarification":
		var q core.QuestionDoc
		if x.QuestionID == "" || e.Store.Get(core.QuestionKind, x.QuestionID, &q) != nil || q.Ask == nil || q.Ask.Reply != "" {
			return x, ErrNotAsked
		}
		actor := roomActor(a)
		if !a.Can(core.PermCoordinator) && !e.InProduct(q, actor.UserID) && !q.Reached(actor.UserID) {
			return x, ErrNotInLadder
		}
		if err = clean(); err != nil {
			return x, err
		}
		x.Permission = core.PermChat
		x.Effect = "Registrar esclarecimento à pergunta do coordenador e solicitar reanálise pelos limites existentes. Não autoriza ação nem aprova a demanda."
	case "preexisting":
		if in.Preexisting == nil {
			return x, errors.New("informe a decisão exata")
		}
		p := *in.Preexisting
		p.Origin = "Sala " + room
		p.RequestID = "room-preview-" + core.CaseDigest([]any{room, owner, in})
		da := core.DecisionActor{ID: owner, Name: a.Name, Permission: core.PermDemandsDecide, ProductAuthority: e.roomDecisionAuthority(a, d)}
		exact, err := e.preexistingDecision(d.ID, p, da, true)
		if err != nil {
			return x, err
		}
		x.Preexisting = &p
		x.ExactPreview = &exact
		x.ExpiresAt = p.ExpiresAt
		x.Text = p.Reason
		x.Scope = "Somente esta demanda"
		if p.Scope == "product" {
			x.Scope = "Caso exato no produto e tipo desta demanda, com baseline comparável e até a validade; aplicação em outros cards depende da autorização operacional existente"
		}
		x.Effect = fmt.Sprintf("Registrar decisão %s sobre %s / %s. Os demais casos continuam obrigatórios. A decisão não comprova resolução nem retoma outros cards automaticamente.", core.PreexistingNames[p.Action], exact.Component.Check, exact.Component.CaseID)
	case "registry":
		var r core.RegistryProposal
		if in.RegistryID == "" || e.Store.Get(core.RegistryProposalKind, in.RegistryID, &r) != nil || r.Status != core.ProposalPending || r.ProductID != d.ProductID || r.DemandID != d.ID && (c.IncidentID == "" || r.RecurringID != c.IncidentID) {
			return x, ErrNoProposalDoc
		}
		p := e.currentProduct(d)
		change, err := core.ApplyProposal(&p, r, in.Owner)
		if err != nil {
			return x, err
		}
		x.RegistryID, x.RegistryVersion, x.Owner = in.RegistryID, core.CaseDigest(r), in.Owner
		x.Scope = "Cadastro do produto " + p.Name
		x.Effect = change + ". As demandas serão reavaliadas pelos serviços existentes; ajuste de cadastro não comprova recuperação."
		x.Permission = core.PermProducts
	case "review":
		var previous core.RoomDecision
		if in.ReviewOf == "" || e.Store.Get(core.RoomDecisionKind, in.ReviewOf, &previous) != nil || previous.RoomID != room || previous.DemandID != d.ID || !core.Contains([]string{"succeeded", "unknown"}, previous.Status) || x.StopEventID == 0 {
			return x, errors.New("selecione uma decisão confirmada desta sala e demanda parada")
		}
		text, err := core.CleanAskText(in.Text)
		if err != nil {
			return x, err
		}
		x.Text = text
		x.ReviewOf = previous.ID
		x.ReviewSummary = previous.Effect + " Alcance: " + previous.Scope + ". Confirmação anterior: " + previous.ConfirmedBy + ". " + previous.Result
		if _, err = core.CleanAskText(roomReviewText(x)); err != nil {
			return x, err
		}
		x.Permission = core.PermDemandsOperate
		x.Effect = "Solicitar revisão da decisão confirmada ao responsável e reiniciar a escada de avisos. A decisão vigente e as autorizações permanecem até revogação ou substituição formal."
	default:
		return x, ErrUnknownAction
	}
	if !a.Can(x.Permission) {
		return x, store.ErrRoomForbidden
	}
	x.ID = requestID
	return e.Store.PrepareRoomDecision(x)
}

// ConfirmRoomDecision runs existing services with a current identity. The
// admission callback is inside each service's per-demand decision lock.
func (e *Engine) ConfirmRoomDecision(ctx context.Context, owner, room, id string, revision int, validateProduct func(*core.Product) error) (core.RoomDecision, error) {
	c, a, err := e.Room(owner, room, false)
	if err != nil {
		return core.RoomDecision{}, err
	}
	var x core.RoomDecision
	if e.Store.Get(core.RoomDecisionKind, id, &x) != nil || x.RoomID != room {
		return x, store.ErrRoomNotFound
	}
	d, err := e.roomDemand(c, owner, x.DemandID)
	if err != nil {
		return x, err
	}
	if !a.Can(x.Permission) {
		return x, store.ErrRoomForbidden
	}
	if x.Kind == "review" && x.ReviewVersion != "" {
		return e.confirmRoomReview(owner, x, revision, d)
	}
	if x.Kind == "review" && x.Status == "prepared" {
		return x, store.ErrRoomDecisionConflict
	}
	// Replays are observable results, never a fresh execution.
	if x.Status != "prepared" {
		return x, nil
	}
	if revision != x.Revision {
		return x, store.ErrRoomDecisionConflict
	}
	if x.Preexisting != nil && x.Preexisting.Scope == "product" && !e.roomDecisionAuthority(a, d) {
		return x, store.ErrRoomForbidden
	}
	actor := roomActor(a)
	actor.Question = x.QuestionID
	admitted := false
	actor.admit = func() error {
		if _, _, err := e.Room(owner, room, false); err != nil {
			return err
		}
		if x.Kind == "preexisting" && x.Preexisting.Scope == "product" {
			fresh, err := e.Store.OwnerActor(owner)
			if err != nil || !e.roomDecisionAuthority(fresh, d) {
				return store.ErrRoomForbidden
			}
		}
		boundary, err := e.roomDecisionFacts(x)
		if err != nil {
			return err
		}
		claimed, err := e.Store.ClaimRoomDecision(id, owner, revision, a, boundary)
		if claimed.ID != "" {
			x = claimed
		}
		if err == nil {
			admitted = true
		}
		return err
	}
	resultID := ""
	// Delimiting domain intent or editing registration is not an operational
	// decision of the stop. Keep serialization/admission without Decide's outcome.
	recordOnly := func(run func() error) error {
		unlock := e.deciding(d.ID)
		defer unlock()
		if err := actor.admit(); err != nil {
			return err
		}
		return run()
	}
	switch x.Kind {
	case "recommendation":
		_, err = e.AcceptRecommendation(ctx, d.ID, x.CoordinationID, actor)
	case "guidance":
		actor.note = &core.HumanNote{AuthorID: owner, RoomID: room, DecisionID: id, Stages: x.Stages, ExpiresAt: x.ExpiresAt}
		_, err = e.Execute(ctx, Action{Kind: core.ActGuide, Demand: d.ID, Text: x.Text}, actor)
	case "clarification":
		_, err = e.AnswerPerson(x.QuestionID, x.Text, actor)
	case "preexisting":
		err = recordOnly(func() error {
			exact, runErr := e.CreatePreexistingDecision(d.ID, *x.Preexisting, core.DecisionActor{ID: owner, Name: actor.Name, Permission: core.PermDemandsDecide, ProductAuthority: e.roomDecisionAuthority(a, d)})
			resultID = exact.ID
			return runErr
		})
	case "registry":
		err = recordOnly(func() error {
			r, _, runErr := e.ApplyRegistryProposal(x.RegistryID, x.Owner, actor.By(), actor.UserID, validateProduct)
			resultID = r.ID
			return runErr
		})
	case "review":
		err = recordOnly(func() error {
			_, runErr := e.AskPerson(d.ID, roomReviewText(x), actor)
			return runErr
		})
	default:
		err = ErrUnknownAction
	}
	if !admitted {
		return x, err
	}
	status, result, failure := "succeeded", "Decisão confirmada por "+actor.Name+" e registrada. A demanda continua bloqueada; confira as pendências e as novas evidências.", ""
	if err != nil {
		status, result, failure = "failed", "A execução confirmada não foi concluída. Confira o estado atual antes de preparar outra decisão.", security.Redact(err.Error())
	} else {
		var current core.Demand
		if e.Store.Get("demand", d.ID, &current) == nil {
			switch current.Status {
			case "queued", "running", "waiting_agent":
				result = "Decisão confirmada por " + actor.Name + ". Demanda retomada; a conclusão ainda depende das etapas e verificações."
			case core.GivenUp:
				result = "Decisão confirmada por " + actor.Name + ". Demanda encerrada sem conclusão; o trabalho e as pendências permanecem registrados."
			}
		}
		if x.Kind == "clarification" {
			result = "Esclarecimento de " + actor.Name + " registrado para reanálise; nenhuma ação operacional foi autorizada."
		}
		if x.Kind == "review" {
			result = "Solicitação de revisão registrada e encaminhada pela escada de responsáveis. A decisão anterior permanece vigente até decisão formal."
		}
	}
	finished, finishErr := e.Store.FinishRoomDecision(id, status, result, failure, resultID)
	if finishErr != nil {
		return x, fmt.Errorf("resultado da confirmação não gravado; confira a demanda: %w", finishErr)
	}
	return finished, nil
}

func roomReviewText(x core.RoomDecision) string {
	return "Revisão da decisão " + x.ReviewOf + " (sala " + x.RoomID + "): " + x.Text
}

func (e *Engine) RoomDecisionCanConfirm(owner string, x core.RoomDecision) (bool, string) {
	// The containing projection checks subject readability once before and after
	// its bounded page. Avoid rescanning an entire incident for every result.
	_, a, err := e.Store.Room(x.RoomID, owner, false)
	if err != nil {
		return false, err.Error()
	}
	if !a.Can(x.Permission) {
		return false, "Sem permissão para esta decisão."
	}
	if x.Status != "prepared" {
		return false, "Esta decisão já foi confirmada."
	}
	if x.Kind == "review" && x.ReviewVersion == "" {
		return false, "Esta prévia é anterior ao ciclo de revisão; prepare uma nova solicitação."
	}
	if !time.Now().Before(parseStamp(x.ConfirmUntil)) || x.ExpiresAt != "" && !time.Now().Before(parseStamp(x.ExpiresAt)) {
		return false, "A validade da confirmação terminou; prepare uma nova decisão."
	}
	if err = e.Store.RoomDecisionCurrent(x); err != nil {
		return false, err.Error()
	}
	if x.ReviewVersion == "" {
		if _, err = e.roomDecisionFacts(x); err != nil {
			return false, err.Error()
		}
	}
	if x.Kind == "preexisting" && x.Preexisting != nil && x.Preexisting.Scope == "product" {
		var d core.Demand
		e.Store.Get("demand", x.DemandID, &d)
		if !e.roomDecisionAuthority(a, d) {
			return false, "Sem autoridade para decidir o alcance do produto."
		}
	}
	if x.Kind == "clarification" {
		var q core.QuestionDoc
		e.Store.Get(core.QuestionKind, x.QuestionID, &q)
		if !a.Can(core.PermCoordinator) && !e.InProduct(q, roomActor(a).UserID) && !q.Reached(roomActor(a).UserID) {
			return false, ErrNotInLadder.Error()
		}
	}
	return true, ""
}

// Reuse phase 2D's semantic relevance, then seal the observed watermark in the
// admission transaction. Unrelated products or policies do not invalidate it.
func (e *Engine) roomDecisionFacts(x core.RoomDecision) (int64, error) {
	var d core.Demand
	if err := e.Store.Get("demand", x.DemandID, &d); err != nil {
		return 0, err
	}
	facts, boundary, err := e.Store.RoomFactsAfter(x.FactBoundary, d)
	if err != nil {
		return 0, err
	}
	relevant, err := e.roomRelevantFacts(x, d, facts)
	if err != nil {
		return 0, err
	}
	if len(relevant) > 0 {
		return 0, store.ErrRoomDecisionConflict
	}
	return boundary, nil
}

func (e *Engine) roomRelevantFacts(x core.RoomDecision, d core.Demand, facts []core.Reevaluation) ([]string, error) {
	if len(facts) == 0 {
		return []string{}, nil
	}
	if len(facts) > store.ReevaluationResults {
		return nil, errFactOverflow
	}
	c := core.CoordinationDoc{DemandID: d.ID, StopEventID: x.StopEventID, Situation: core.Classify(d, "", nil)}
	if x.CoordinationID != "" {
		if err := e.Store.Get(core.CoordinationKind, x.CoordinationID, &c); err != nil {
			return nil, err
		}
	}
	var ledger core.CauseLedger
	err := e.Store.Get(core.LedgerKind, d.ID, &ledger)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	cause, has := ledger.StopOf(x.StopEventID)
	if !has {
		cause, err = e.Store.StopFactsForReevaluation(d.ID, x.StopEventID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		has = err == nil
	}
	out := []string{}
	for _, r := range facts {
		if r.StopEventID != 0 && r.StopEventID != x.StopEventID {
			continue
		}
		if e.factAffects(r, d, c, c.Situation, cause, has) {
			out = append(out, r.ID)
		}
	}
	slices.Sort(out)
	return out, nil
}

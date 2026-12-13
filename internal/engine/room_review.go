package engine

import (
	"errors"
	"log/slog"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

func (e *Engine) prepareRoomReview(owner string, room core.ChatDoc, a store.Actor, d core.Demand, in core.RoomDecisionInput, id, digest string) (core.RoomDecision, error) {
	x := core.RoomDecision{ID: id, ClientKey: in.ClientKey, InputDigest: digest, RoomID: room.ID, DemandID: d.ID,
		Kind: "review", Status: "prepared", Revision: 1, CreatedByID: owner, CreatedBy: a.Name, CreatedAt: core.Now(),
		ConfirmUntil: stamp(time.Now().Add(15 * time.Minute)), Permission: core.PermDemandsOperate,
		Scope: "Revisão desta decisão, sem alterar seu efeito", Targets: []string{d.ID}, ReviewOf: in.ReviewOf,
		Effect: "Solicitar revisão ao responsável, com registro e escada de avisos próprios. Não pausa, retoma, reabre ou aprova a demanda; eventual mudança exige uma decisão formal."}
	if !a.Can(x.Permission) {
		return core.RoomDecision{}, store.ErrRoomForbidden
	}
	var previous core.RoomDecision
	if in.ReviewOf == "" || e.Store.Get(core.RoomDecisionKind, in.ReviewOf, &previous) != nil || previous.RoomID != room.ID || previous.DemandID != d.ID || !core.Contains([]string{"succeeded", "unknown"}, previous.Status) {
		return core.RoomDecision{}, errors.New("selecione uma decisão confirmada desta sala e demanda")
	}
	var err error
	x.Text, err = core.CleanDecisionText(in.Text, true)
	if err != nil {
		return core.RoomDecision{}, err
	}
	x.ReviewVersion = core.CaseDigest(previous)
	x.ReviewSummary = previous.Effect + " Alcance: " + previous.Scope + ". Confirmação anterior: " + previous.ConfirmedBy + ". " + previous.Result
	// A bounded excerpt identifies the source; the original record remains in
	// the paginated decision history with its full scope and result.
	if chars := []rune(x.ReviewSummary); len(chars) > 6000 {
		x.ReviewSummary = string(chars[:6000]) + "…"
	}
	return e.Store.PrepareRoomDecision(x)
}

func (e *Engine) reviewQuestion(d core.Demand, room string) core.RoomReview {
	p := e.currentProduct(d)
	now := questionClock()
	group := core.LadderShort
	times := core.LadderTimesOf(group, p.Ladder, LoadSettings(e.Store, core.DefaultSettings).Ladder)
	q := core.QuestionDoc{RoomID: room, DemandID: d.ID, ProductID: d.ProductID, Situation: core.SitOther,
		Summary: "Revisão de decisão na sala da demanda", Group: group, Status: core.QuestionOpen,
		Notified: []core.QuestionNotice{}, CreatedAt: stamp(now)}
	first := core.RungOwner
	if d.Owner != "" && d.Owner != p.Owner {
		first = core.RungCardOwner
	}
	if d.Owner == "" && p.Owner == "" {
		first = core.RungBackup
		if p.OwnerBackup == "" {
			first, q.NoOwner = core.RungAdmins, true
		}
	}
	q.Ladder = []core.QuestionRung{{Role: first, Channel: core.LadderChannel(group, first, true), Due: stamp(now)}}
	for _, r := range []struct {
		minutes int
		role    string
	}{{times.Backup, core.RungBackup}, {times.Coresponsible, core.RungCoresponsible}, {times.Webhook, core.RungWebhook}, {times.Admins, core.RungAdmins}} {
		if r.minutes > 0 && r.role != first {
			q.Ladder = append(q.Ladder, core.QuestionRung{AfterMin: r.minutes, Role: r.role, Channel: core.LadderChannel(group, r.role, false), Due: stamp(now.Add(time.Duration(r.minutes) * time.Minute))})
		}
	}
	// The external notice, like the device push, contains no private room text.
	q.Notice = &core.HeldNotice{Kind: core.NoticeRoomReview, Reason: "Uma revisão de decisão aguarda resposta na sala da demanda. O pedido não altera a execução."}
	return core.RoomReview{QuestionDoc: q}
}

func (e *Engine) confirmRoomReview(owner string, x core.RoomDecision, revision int, d core.Demand) (core.RoomDecision, error) {
	e.questionMu.Lock()
	defer e.questionMu.Unlock()
	if err := e.Store.Get("demand", x.DemandID, &d); err != nil {
		return x, err
	}
	x, review, err := e.Store.ConfirmRoomReview(x.ID, owner, revision, e.reviewQuestion(d, x.RoomID))
	if err != nil {
		return x, err
	}
	if review.Status == core.QuestionOpen {
		people, err := e.Store.People()
		if err == nil {
			e.advanceRoomReview(&review, d, people, questionClock())
		}
	}
	return x, nil
}

// roomReviewTick has no active-run or stop condition: requesting a review does
// not put the demand on hold, and a new stop must not replace the request.
func (e *Engine) roomReviewTick(now time.Time) {
	list, more, err := e.Store.OpenRoomReviewsPage(e.roomReviewCursor)
	if err == nil {
		e.roomReviewCursor = ""
		if more {
			e.roomReviewCursor = list[len(list)-1].ID
		}
	}
	if err != nil || len(list) == 0 {
		return
	}
	people, err := e.Store.People()
	if err != nil {
		return
	}
	e.questionMu.Lock()
	defer e.questionMu.Unlock()
	for _, review := range list {
		if e.Store.Get(core.RoomReviewKind, review.ID, &review) != nil || review.Status != core.QuestionOpen {
			continue
		}
		var d core.Demand
		if e.Store.Get("demand", review.DemandID, &d) != nil {
			continue
		}
		e.advanceRoomReview(&review, d, people, now)
	}
}

func (e *Engine) advanceRoomReview(review *core.RoomReview, d core.Demand, people map[string]store.Person, now time.Time) {
	e.climb(&review.QuestionDoc, now, d, e.currentProduct(d), people)
	if err := e.Store.Put(core.RoomReviewKind, review.ID, review); err != nil {
		slog.Error("persistência de revisão da sala", "id", review.ID, "erro", err)
	}
}

func (e *Engine) ReplyRoomReview(owner, room, id, key, text string) (core.RoomReview, error) {
	c, _, err := e.Room(owner, room, false)
	if err != nil {
		return core.RoomReview{}, err
	}
	var before core.RoomReview
	if e.Store.Get(core.RoomReviewKind, id, &before) != nil || before.RoomID != room {
		return core.RoomReview{}, store.ErrRoomNotFound
	}
	d, err := e.roomDemand(c, owner, before.DemandID)
	if err != nil {
		return core.RoomReview{}, err
	}
	e.questionMu.Lock()
	defer e.questionMu.Unlock()
	// Re-read under the same lock as ladder updates and delivery callbacks.
	if e.Store.Get(core.RoomReviewKind, id, &before) != nil {
		return core.RoomReview{}, store.ErrRoomNotFound
	}
	review, err := e.Store.ReplyRoomReview(room, id, owner, key, text)
	if err == nil && before.Status == core.QuestionOpen && review.Status == core.QuestionAnswered {
		e.pushClosed(review.QuestionDoc, d, e.currentProduct(d), "A revisão foi respondida. Confira a resposta na sala.")
	}
	return review, err
}

func (e *Engine) RoomDecisionCanReview(owner string, x core.RoomDecision) (bool, string) {
	if !core.Contains([]string{"succeeded", "unknown"}, x.Status) {
		return false, "Somente decisões confirmadas podem receber pedido de revisão."
	}
	c, a, err := e.Store.Room(x.RoomID, owner, false)
	if err != nil || !a.Can(core.PermDemandsOperate) {
		return false, "Sem permissão para solicitar revisão nesta sala."
	}
	if _, err = e.roomDemand(c, owner, x.DemandID); err != nil {
		return false, "A demanda não está mais vinculada a esta sala."
	}
	return true, ""
}

type RoomReviewView struct {
	ID                string      `json:"id"`
	RoomID            string      `json:"room_id"`
	DemandID          string      `json:"demand_id"`
	DemandTitle       string      `json:"demand_title"`
	ReviewOf          string      `json:"review_of"`
	ReviewSummary     string      `json:"review_summary"`
	RequestDecisionID string      `json:"request_decision_id"`
	Status            string      `json:"status"`
	Text              string      `json:"text"`
	CreatedBy         string      `json:"created_by"`
	CreatedByID       string      `json:"created_by_id"`
	CreatedAt         string      `json:"created_at"`
	With              string      `json:"with"`
	WithID            string      `json:"with_id"`
	Since             string      `json:"since"`
	Phrase            string      `json:"phrase"`
	Ladder            []LadderRow `json:"ladder"`
	NextAt            string      `json:"next_at,omitempty"`
	CanRespond        bool        `json:"can_respond"`
	Reason            string      `json:"reason,omitempty"`
	Response          string      `json:"response,omitempty"`
	ResponseBy        string      `json:"response_by,omitempty"`
	ResponseByID      string      `json:"response_by_id,omitempty"`
	ResponseAt        string      `json:"response_at,omitempty"`
}

func (e *Engine) RoomReviewView(owner string, r core.RoomReview, audit bool) RoomReviewView {
	v := RoomReviewView{ID: r.ID, RoomID: r.RoomID, DemandID: r.DemandID, ReviewOf: r.ReviewOf, ReviewSummary: r.ReviewSummary,
		RequestDecisionID: r.RequestDecisionID, Status: r.Status, CreatedBy: r.CreatedBy, CreatedByID: r.CreatedByID, CreatedAt: r.CreatedAt,
		NextAt: r.NextAt, ResponseBy: r.AnsweredBy, ResponseByID: r.AnsweredByID, ResponseAt: r.AnsweredAt}
	if r.Ask != nil {
		v.Text, v.Response = r.Ask.Text, r.Ask.Reply
	}
	var d core.Demand
	e.Store.Get("demand", r.DemandID, &d)
	p := e.currentProduct(d)
	v.DemandTitle = d.Title
	now := questionClock()
	v.Ladder = e.ladderRows(r.QuestionDoc, d, p, now)
	holder := r.Holder()
	candidates := []string{holder.UserID, d.Owner, p.Owner, p.OwnerBackup}
	for _, n := range r.Notified {
		candidates = append(candidates, n.UserID)
	}
	for _, id := range candidates {
		if id != "" && e.Readable(id, d) && e.Store.RoomReviewCanReply(r, id) == nil {
			v.WithID, v.With, v.Since = id, e.Store.UserName(id), r.CreatedAt
			if id == holder.UserID {
				v.Since = holder.At
			}
			break
		}
	}
	if v.WithID == "" {
		v.Phrase = "Sem responsável habilitado com acesso à sala. Ajuste a responsabilidade ou convide quem responde."
	} else {
		v.Phrase = WithPhrase(v.With, parseStamp(v.Since), now)
	}
	switch {
	case audit:
		v.Reason = "Leitura de auditoria."
	case r.Status != core.QuestionOpen:
		v.Reason = "Esta revisão já foi respondida."
	case e.Store.RoomReviewCanReply(r, owner) != nil || !e.Readable(owner, d):
		v.Reason = "Somente um responsável atual autorizado e participante da sala pode responder."
	default:
		v.CanRespond = true
	}
	return v
}

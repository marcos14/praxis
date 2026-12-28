package api

import (
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/store"
	"net/http"
	"sort"
	"time"
)

// The board is a read-only projection of the demands. Columns come from
// core.Column and lanes from core.Lane; the panel never derives them.

type boardHolder struct {
	State         string     `json:"state"` // working, preparing, publishing
	AgentID       string     `json:"agent_id,omitempty"`
	Agent         string     `json:"agent,omitempty"`
	Harness       string     `json:"harness,omitempty"`
	Stage         core.Stage `json:"stage"`
	RunID         string     `json:"run_id,omitempty"`
	StartedAt     string     `json:"started_at,omitempty"`
	Gate          string     `json:"gate,omitempty"` // product check running now
	GateStartedAt string     `json:"gate_started_at,omitempty"`
	// Screen is the Windows VM of the stage or gate running now, to watch.
	Screen *runner.ScreenInfo `json:"screen,omitempty"`
}
type boardStep struct {
	Stage  core.Stage `json:"stage"`
	Agents []string   `json:"agents"` // who did this stage, in order, without repetition
	Status string     `json:"status"` // verdict of the latest finished run of the stage
	// Entries is how many times the demand entered the stage (core.StagePasses, decision 88).
	Entries int `json:"entries"`
}
type boardAttention struct {
	Kind   string `json:"kind"` // awaiting_approval, rule_blocked, link_pending, preexisting_pending, unverifiable_pending, cycle_limit, impasse, publish_failed, failed, no_agent, product_disabled
	Reason string `json:"reason"`
}
type boardCard struct {
	ID            string          `json:"id"`
	Title         string          `json:"title"`
	Kind          string          `json:"kind"` // bug, improvement; empty for demands created before the field
	ProductID     string          `json:"product_id"`
	Product       string          `json:"product"`
	Ref           string          `json:"ref,omitempty"` // number of the board card or internal ID (core.Demand.Ref)
	Column        string          `json:"column"`
	Lane          string          `json:"lane"`  // core.Lane: the stage; empty for closed and cancelled demands
	Group         string          `json:"group"` // core.Lane: running, queued or merge inside the lane
	Status        string          `json:"status"`
	Stage         core.Stage      `json:"stage"`
	Iteration     int             `json:"iteration"`
	MaxIterations int             `json:"max_iterations"`
	Priority      bool            `json:"priority"`
	Score         float64         `json:"score,omitempty"` // of the triage of its card; orders the queue after the priority
	Paused        bool            `json:"paused"`
	Attention     *boardAttention `json:"attention,omitempty"`
	Family        string          `json:"family"`         // whose move it is: you, run, idle, fail, done (family)
	Note          string          `json:"note,omitempty"` // situation message without attention (pause, waiting)
	Holder        *boardHolder    `json:"holder,omitempty"`
	Steps         []boardStep     `json:"steps"`
	Actions       []string        `json:"actions"` // allowed by the demand state; the role is checked by each route
	RequestedBy   string          `json:"requested_by"`
	CreatedAt     string          `json:"created_at"`
	WaitingSince  string          `json:"waiting_since"`
	PRURL         string          `json:"pr_url,omitempty"`
	Attachment    *boardFile      `json:"attachment,omitempty"` // the file list is in GET /demands/{id}
	// LimitChanges is what the "limits" action would change: time limits of the current
	// registration that differ from the ones this demand froze.
	LimitChanges []string `json:"limit_changes,omitempty"`
	// Link is the other demand of a link (decision 31, phase 5); WaitingLink marks a demand of
	// origin that waits in the queue for the open PR of its linked demand.
	Link        *linkView `json:"link,omitempty"`
	WaitingLink bool      `json:"waiting_link,omitempty"`
	// Wait is a wait that resolves by itself, in the words every screen shows ("Aguardando conta até
	// 21:46", "Aguardando a base base-homologacao (2 em uso)"); WaitUntil is when it ends, when known.
	Wait      string `json:"wait,omitempty"`
	WaitUntil string `json:"wait_until,omitempty"`
	// WaitKind says how the wait ends, when it is not an account or a shared resource:
	// "environment", the next check of the test environment of the product; "retry", the automatic
	// re-entry after a failure of the platform (decision 100).
	WaitKind string `json:"wait_kind,omitempty"`
	// Stale marks a demand failed or paused without activity for the days of the settings or more.
	Stale bool `json:"stale,omitempty"`
	// Recommendation is the recommendation of the coordinator for the stop of now, in one sentence,
	// and Risk its class (safe, judgment): only with the coordinator on and its coordination ready
	// (coordination.go). The card shows it and does not apply it.
	Recommendation string `json:"recommendation,omitempty"`
	Risk           string `json:"risk,omitempty"`
	// Question is the question of the stop of now, in a product with an owner (questions.go): with
	// whom and since when, and whether it is the turn of who looks. Not the turn of the viewer, the
	// card is of the family them ("Com Ana há 12 min").
	Question *engine.Turn `json:"question,omitempty"`
	// HumanCheck is the mark of a demand delivered with criteria accepted without verification on
	// the platform (core/unverifiable.go): "Finalizado, precisa de conferência e testes humanos".
	HumanCheck string `json:"human_check,omitempty"`
	// GivenUp is the mark of a demand ended without conclusion (engine/giveup.go): "Praxis não
	// concluiu", until a person reopens it. Refused: its analysis refused it as out of the reach of
	// the platform (decision 117), and the mark says so.
	GivenUp string `json:"given_up,omitempty"`
	Refused bool   `json:"refused,omitempty"`
	// CanGiveUp: the demand is at a stop and may be ended without conclusion (engine.GiveUp), a
	// secondary choice of the stop, apart from Actions.
	CanGiveUp bool `json:"can_give_up,omitempty"`
	// Deadline is the deadline of the wait for a person of the product running for the stop of now
	// (engine/waitdeadline.go), in words ("Será encerrada sem conclusão em …"); DeadlineAt, its end.
	Deadline   string `json:"deadline,omitempty"`
	DeadlineAt string `json:"deadline_at,omitempty"`
	// Autonomy is how many decisions the Praxis took without a person in the demand (decision 95), and
	// FollowUp the mark of a demand it opened on hold for a problem older than another demand.
	Autonomy int    `json:"autonomy,omitempty"`
	FollowUp string `json:"follow_up,omitempty"`
}
type boardFile struct {
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Files int    `json:"files"`
}
type boardAgent struct {
	Name    string `json:"name"`
	Harness string `json:"harness"`
}

func (s *Server) board(w http.ResponseWriter, r *http.Request) {
	demands, err := store.List[core.Demand](s.Store, "demand")
	if err != nil {
		problem(w, 500, err)
		return
	}
	agents, err := store.List[core.Agent](s.Store, "agent")
	if err != nil {
		problem(w, 500, err)
		return
	}
	products, err := store.List[core.Product](s.Store, "product")
	if err != nil {
		problem(w, 500, err)
		return
	}
	// Read only: the runs are the ones the store keeps decoded between the calls (RunsShared).
	runs, err := s.Store.RunsShared()
	if err != nil {
		problem(w, 500, err)
		return
	}
	enabled, registered := map[string]bool{}, map[string]core.Product{}
	for _, p := range products {
		enabled[p.ID] = p.Enabled
		registered[p.ID] = p
	}
	names := map[string]boardAgent{}
	for _, a := range agents {
		names[a.ID] = boardAgent{Name: a.Name, Harness: a.Harness}
	}
	byID := map[string]core.Demand{}
	for _, d := range demands {
		byID[d.ID] = d
	}
	byDemand := map[string][]core.Run{}
	for _, run := range runs {
		byDemand[run.DemandID] = append(byDemand[run.DemandID], run)
	}
	live, gates := s.Engine.Live()
	gateOf := map[string]engine.LiveGate{}
	for _, g := range gates {
		gateOf[g.DemandID] = g
	}
	sort.SliceStable(demands, func(i, j int) bool { return engine.Before(demands[i], demands[j]) })
	now, resourceWaits := time.Now(), s.Engine.Waits()
	// The demands that wait for the disk of the environments of the demands (decision 101).
	envWaits := s.Engine.EnvWaits()
	settings := engine.LoadSettings(s.Store, s.Defaults)
	staleDays, costOn := settings.Stale(), settings.CostCeilingOn()
	coordinated := s.boardCoordinations()
	// The turn of each person (decision 41, phase 1.5): a stop with a question is the turn of the
	// people its ladder reached; every other one, of whoever has the permission, as before. The count
	// of "Sua vez" is this one, for the person of the session; the panel adds nothing.
	questions, v := s.Engine.OpenQuestions(), viewer(r)
	counts := map[string]int{"you": 0, "them": 0}
	cards := []boardCard{}
	deadlines := s.Engine.WaitDeadlines()
	for _, d := range demands {
		list := byDemand[d.ID]
		sort.SliceStable(list, func(i, j int) bool { return list[i].StartedAt < list[j].StartedAt })
		agentID, active := live[d.ID]
		c := boardCard{ID: d.ID, Title: d.Title, Kind: d.Kind, ProductID: d.ProductID, Product: d.Product.Name, Ref: d.Ref, Column: core.Column(d), Status: d.Status, Stage: d.Stage, Iteration: d.Iteration, MaxIterations: core.CycleCeiling(core.CostPreview(d, costOn)), Priority: d.Priority, Score: d.Score, Paused: d.Status == "paused", RequestedBy: d.RequestedBy, CreatedAt: d.CreatedAt, WaitingSince: d.CreatedAt, PRURL: d.PRURL, Steps: []boardStep{}}
		if _, ok := deadlines[d.ID]; ok {
			if w, ok := s.Engine.WaitDeadlineOf(d); ok {
				c.Deadline, c.DeadlineAt = core.DeadlineText(w, now), w.DueAt
			}
		}
		c.Lane, c.Group = core.Lane(d)
		var current *core.Run
		steps := map[core.Stage]*boardStep{}
		for i, run := range list {
			if run.Status == "running" {
				current = &list[i]
				continue
			}
			if run.FinishedAt != "" {
				c.WaitingSince = run.FinishedAt
			}
			step := steps[run.Stage]
			if step == nil {
				step = &boardStep{Stage: run.Stage, Agents: []string{}}
				steps[run.Stage] = step
			}
			if name := names[run.AgentID].Name; name != "" && !core.Contains(step.Agents, name) {
				step.Agents = append(step.Agents, name)
			}
			step.Status = run.Status
		}
		passes := core.StagePasses(list)
		for _, st := range core.AgentStages {
			if step := steps[st]; step != nil {
				step.Entries = passes[st]
				c.Steps = append(c.Steps, *step)
			}
		}
		if d.Status == "running" {
			h := &boardHolder{State: "preparing", Stage: d.Stage, StartedAt: d.UpdatedAt, AgentID: agentID}
			if current != nil {
				h.State, h.AgentID, h.Stage, h.RunID, h.StartedAt = "working", current.AgentID, current.Stage, current.ID, current.StartedAt
			} else if d.Stage == core.Publish || (active && agentID == "") {
				h.State = "publishing"
			}
			if a, ok := names[h.AgentID]; ok {
				h.Agent, h.Harness = a.Name, a.Harness
			}
			if g, ok := gateOf[d.ID]; ok {
				h.Gate, h.GateStartedAt = g.Name, g.StartedAt
			}
			h.Screen = s.Screens.ForDemand(d.ID)
			c.Holder = h
		}
		c.Attention = attention(d, agents, enabled)
		if d.Status == core.LinkPending && d.Link != nil {
			c.Attention = linkAttention(d, linkReference(d, registered))
		}
		c.Family = family(d.Status, c.Attention)
		if c.Attention == nil && d.Status != "running" && d.Status != "pr_open" {
			c.Note = d.Error
		}
		if n := len(d.Moves); d.Status == core.Closed && n > 0 {
			m := d.Moves[n-1]
			c.Note = "Concluída sem PR. " + m.By + " moveu o card para " + core.MoveNames[m.To] + ": " + m.Text
		}
		// A PR/MR merged or abandoned in the provider (decision 111): the note says by whom and when.
		if d.Status == core.Merged || d.Status == core.PRAbandoned {
			c.Note = core.PRNote(d)
		}
		if outcome := core.TestOutcome(d); outcome != "" {
			// A test ends closed by itself: the note says whether tests went to the branch.
			c.Note = outcome
			if n := len(d.Moves); n > 0 {
				c.Note += " " + d.Moves[n-1].By + ": " + d.Moves[n-1].Text
			}
		}
		if d.HumanCheck {
			c.HumanCheck = core.HumanCheckMark
		}
		if d.Autonomy != nil {
			c.Autonomy = len(d.Autonomy.Decisions)
		}
		if d.FollowUp != nil {
			c.FollowUp = core.FollowUpMark
		}
		if d.Status == core.GivenUp {
			c.GivenUp, c.Refused = d.GivenUp.Mark(), core.Refused(d)
			if d.GivenUp != nil {
				c.Note = d.GivenUp.Reason
			}
		}
		c.Link = linkOf(d, byID)
		if c.WaitingLink = core.WaitsLinkedPR(d) && d.Status == "queued"; c.WaitingLink && c.Link != nil {
			c.Note = "Esperando a demanda ligada: o desenvolvimento só começa quando “" + c.Link.Title + "” (" + c.Link.Product + ") tiver PR aberto."
		}
		c.Actions = actions(d, active)
		c.CanGiveUp = !active && core.Stopped(d)
		if !active && d.Status == core.LinkPending && core.LinkUndecided(d) {
			// Create the linked demand, unless the product cannot receive one; go on without it.
			decide := []string{"skip_link"}
			if p, ok := registered[d.Link.ProductID]; ok && !p.ReferenceOnly && p.Enabled {
				decide = []string{"create_link", "skip_link"}
			}
			c.Actions = beforeLast(c.Actions, decide...)
		}
		if p, ok := registered[d.ProductID]; ok && !active && core.Contains(c.Actions, "cancel") {
			if c.LimitChanges = core.LimitChanges(d.Product, p); len(c.LimitChanges) > 0 {
				c.Actions = beforeLast(c.Actions, "limits")
			}
		}
		if a := d.Attachment; a != nil {
			c.Attachment = &boardFile{Name: a.Name, Size: a.Size, Files: a.Files}
		}
		c.Wait, c.WaitUntil, c.WaitKind = waitOf(d, c.Attention, agents, resourceWaits, now)
		if w := envWaits[d.ID]; w != "" && c.Wait == "" && c.Attention == nil && (d.Status == "queued" || d.Status == "waiting_agent") {
			c.Wait, c.WaitKind = "Aguardando "+w+".", "environment_disk"
		}
		moments := []string{d.CreatedAt, d.UpdatedAt}
		for _, run := range list {
			moments = append(moments, run.FinishedAt)
		}
		c.Stale = core.Stale(d, core.LastActivity(moments...), staleDays, now)
		c.Recommendation, c.Risk = coordinated.line(d)
		if q, ok := questions[d.ID]; ok && (c.Family == "you" || c.Family == "fail") && core.Stopped(d) {
			if t, ok := s.Engine.TurnOf(q, v, now); ok {
				c.Question = &t
				if !t.Mine {
					c.Family = "them"
				}
			}
		}
		counts[map[string]string{"you": "you", "fail": "you", "them": "them"}[c.Family]]++
		cards = append(cards, c)
	}
	delete(counts, "")
	out := map[string]any{"now": time.Now().UTC().Format(time.RFC3339Nano), "columns": core.BoardColumns, "lanes": core.BoardLanes, "cards": cards, "agents": names, "counts": counts, "news": s.newsState(r)}
	// The availability of the person in words, under the name in the menu ("Disponível").
	if id := ownerOf(r); id != "" {
		out["me"] = map[string]string{"status": s.Store.Availability(id).Status(now)}
	}
	// The chat exists for this person (chat.go): the panel shows "Perguntar" only then.
	if s.chatFor(r) {
		out["chat"] = true
	}
	respond(w, 200, out)
}

// waitOf is the wait of a demand that goes on by itself: a stage whose every possible account is
// paused by its usage limit (until the first comes back), or one held by a shared resource at its
// capacity (until a stage releases it, no moment), or one whose test environment did not pass
// its check (until the next check; the kind says so). None when a human is needed.
func waitOf(d core.Demand, a *boardAttention, agents []core.Agent, resources map[string]string, now time.Time) (text, until, kind string) {
	if a != nil {
		return "", "", ""
	}
	waiting := d.Status == "queued" || d.Status == "waiting_agent"
	if w := d.EnvironmentWait; w != nil && waiting {
		if next, err := time.Parse(time.RFC3339Nano, w.Until); err == nil && next.After(now) {
			return core.EnvironmentWaitText(next, now), next.UTC().Format(time.RFC3339), "environment"
		}
	}
	// A re-entry after a failure of the platform, at its moment (decision 100).
	if w, next, ok := core.RecoveryWaiting(d, now); ok {
		return core.RecoveryWaitText(w, next, now), next.UTC().Format(time.RFC3339), "retry"
	}
	if w := resources[d.ID]; w != "" && waiting {
		return w, "", ""
	}
	if w := d.RoleWait; w != nil && d.Status == "waiting_agent" {
		// The account of the role of the stage, which keeps its conversation (decision 89).
		if until, err := time.Parse(time.RFC3339Nano, w.Until); err == nil && until.After(now) {
			return core.RoleAccountWaitText(*w, now), until.UTC().Format(time.RFC3339), "role_account"
		}
	}
	if d.Status == "waiting_agent" {
		if until, ok := engine.AccountsBack(agents, d, now); ok {
			return core.AccountWait(until, now), until.UTC().Format(time.RFC3339), ""
		}
	}
	return "", "", ""
}

func quarantined(agents []core.Agent) bool {
	for _, a := range agents {
		if a.Enabled && a.Quarantine != nil {
			return true
		}
	}
	return false
}

// attention explains why a demand will not move without a human (or a fix).
func attention(d core.Demand, agents []core.Agent, enabled map[string]bool) *boardAttention {
	waiting := d.Status == "queued" || d.Status == "waiting_agent"
	switch {
	case d.Status == core.PrerequisitesPending:
		return &boardAttention{core.PrerequisitesPending, core.PrerequisiteBrief(d) + " Abra as pendências: cada item diz o que fazer. Depois peça uma nova conferência; nada aqui aprova nem libera a demanda."}
	case core.ContractWaiting(d):
		// The contract of the analysis (decision 99): every question at once.
		return &boardAttention{"awaiting_approval", contractBrief(d)}
	case d.Status == core.AwaitingApproval:
		return &boardAttention{"awaiting_approval", "A análise propôs como atender a melhoria. Um humano aprova a proposta para o desenvolvimento começar ou a devolve dizendo o que faltou."}
	case d.Status == core.RuleBlocked && d.Stage == core.Review:
		return &boardAttention{"rule_blocked", "A homologação concluiu que as alterações mudam regra de negócio além de uma correção. Um humano aceita a proposta (publica o commit homologado), converte em melhoria ou cancela."}
	case d.Status == core.RuleBlocked:
		return &boardAttention{"rule_blocked", "A análise concluiu que a correção muda regra de negócio (ou tem dúvida). Um humano aceita a proposta (segue para o desenvolvimento), converte em melhoria ou cancela."}
	case d.Status == core.PreexistingPending:
		who := "A análise"
		if core.PreexistingLater(d) {
			who = map[core.Stage]string{core.Development: "O desenvolvimento", core.Testing: "O teste", core.Review: "A homologação"}[d.Preexisting.Stage]
		}
		return &boardAttention{core.PreexistingPending, who + " encontrou problema anterior à demanda que impede a entrega (verificação obrigatória que já falha ou uso atrapalhado). Um humano decide, para cada um, ignorar (tratado fora do Praxis, verificação dispensada nesta demanda) ou resolver nesta demanda."}
	case d.Status == core.UnverifiablePending:
		who := map[core.Stage]string{core.Development: "O desenvolvimento", core.Testing: "O teste", core.Review: "A homologação"}[d.Stage]
		if who == "" {
			who = "Uma etapa"
		}
		return &boardAttention{core.UnverifiablePending, who + " declarou critério de aceite que a plataforma não tem como verificar (periférico, aparelho, certificado, sistema externo ou dado de produção). Um humano decide, para cada um, aceitar (segue sem verificar aqui e o PR/MR sai marcado para conferência humana) ou insistir (a etapa comprova por outro caminho)."}
	case d.Status == "failed" && d.Impasse:
		return &boardAttention{"impasse", d.Error}
	case core.CycleLimitReached(d):
		return &boardAttention{"cycle_limit", d.Error}
	case d.Status == "failed" && d.Stage == core.Publish:
		return &boardAttention{"publish_failed", d.Error}
	case d.Status == "failed":
		return &boardAttention{"failed", d.Error}
	case waiting && !enabled[d.ProductID]:
		return &boardAttention{"product_disabled", "Produto inativo: a demanda só avança quando o administrador reativar o produto."}
	case d.Status == "waiting_agent" && !engine.Staffable(agents, d):
		reason := "Nenhuma conta ativa, com credencial e independente das etapas anteriores pode assumir esta etapa. Cadastre ou ative uma conta."
		if quarantined(agents) {
			reason = "Nenhuma conta ativa, com credencial válida e independente das etapas anteriores pode assumir esta etapa. Renove a credencial da conta que saiu do sorteio, em Equipe, ou cadastre outra conta."
		}
		return &boardAttention{"no_agent", reason}
	}
	return nil
}

// Families of "whose move it is" (Praxis 2 DS, Situacao): every screen of the panel shows a demand
// in one of five, and this is the only place that derives them. you: a person decides; run: an
// agent or a gate is working; idle: nobody acts and nothing depends on a person; fail: it stopped
// and needs someone to unblock it; done: PR/MR open. A status or an attention without a family
// does not reach the screen: the test of the families fails first. A sixth, them, is not derived
// here: a stop whose question is with another person (board, questions.go).
var (
	attentionFamily = map[string]string{core.PrerequisitesPending: "you", core.AwaitingApproval: "you", core.RuleBlocked: "you", core.LinkPending: "you", core.PreexistingPending: "you", core.UnverifiablePending: "you", "impasse": "you",
		"cycle_limit": "fail", "publish_failed": "fail", "failed": "fail", "no_agent": "fail", "product_disabled": "fail"}
	statusFamily = map[string]string{core.PrerequisitesPending: "you", core.AwaitingApproval: "you", core.RuleBlocked: "you", core.LinkPending: "you", core.PreexistingPending: "you", core.UnverifiablePending: "you",
		"running": "run", "queued": "idle", "waiting_agent": "idle", "paused": "idle", "cancelled": "idle", core.Closed: "idle", core.GivenUp: "idle", "failed": "fail", "pr_open": "done",
		// A PR/MR merged or abandoned in the provider waits for nobody (decision 111).
		core.Merged: "idle", core.PRAbandoned: "idle"}
)

// family is decided by the attention first (a waiting demand with no eligible account or an
// inactive product stopped; an impasse waits for a person), then by the status.
func family(status string, a *boardAttention) string {
	if a != nil {
		return attentionFamily[a.Kind]
	}
	return statusFamily[status]
}

// beforeLast puts actions before the ones that close the list (move the card, cancel), which
// stay last.
func beforeLast(acts []string, extra ...string) []string {
	tail := 0
	for _, last := range []string{"cancel", "move"} {
		if n := len(acts) - tail; n > 0 && acts[n-1] == last {
			tail++
		}
	}
	head := append([]string{}, acts[:len(acts)-tail]...)
	return append(append(head, extra...), acts[len(acts)-tail:]...)
}

// actions lists the human actions the demand state allows.
func actions(d core.Demand, active bool) []string {
	out := []string{}
	if core.Finished(d) {
		return out
	}
	// A demand given up waits for a person to reopen it with a guidance, or to cancel it.
	if d.Status == core.GivenUp {
		if active {
			return out
		}
		return []string{core.ActReopen, "cancel"}
	}
	if d.Priority {
		out = append(out, "deprioritize")
	} else {
		out = append(out, "prioritize")
	}
	if core.Contains([]string{"queued", "waiting_agent", "running"}, d.Status) {
		out = append(out, "pause")
	}
	if !active && core.Contains([]string{"failed", "paused", "waiting_agent"}, d.Status) && !core.CycleLimitReached(d) {
		out = append(out, "retry")
	}
	// Guide and resume (engine.Guide) and move the card (engine.Move): human decisions.
	if !active && engine.Guidable(d) {
		out = append(out, "guide")
	}

	if !active && core.InBacklog(d) {
		out = append(out, "edit")
	}
	if !active && core.CycleLimitReached(d) {
		out = append(out, "cycles")
	}
	if !active && core.ContractWaiting(d) {
		out = append(out, "answer_contract")
	} else if !active && d.Status == core.AwaitingApproval && d.Proposal != nil {
		out = append(out, "approve_proposal", "return_proposal")
	}
	if !active && d.Status == core.RuleBlocked && d.RuleBlock != nil {
		out = append(out, "accept_rule", "convert_rule")
	}
	if !active && d.Status == core.PreexistingPending && core.PreexistingUndecided(d) {
		out = append(out, "decide_preexisting")
	}
	if !active && d.Status == core.UnverifiablePending && core.UnverifiableUndecided(d) {
		out = append(out, "decide_unverifiable")
	}
	if !active && d.Status == core.PrerequisitesPending && d.Prerequisites != nil && d.Prerequisites.State == "pending" {
		out = append(out, core.ActRecheckPrerequisites)
	}
	// Refresh the sources of consultation (engine.RefreshSources): after the backlog, with no
	// stage running.
	if !active && len(d.Sources) > 0 && d.Workspace != "" && !core.InBacklog(d) {
		out = append(out, "sources")
	}
	// Include an "on demand" source the demand did not receive (engine.IncludeSource): same
	// moment as the refresh.
	if !active && d.Workspace != "" && !core.InBacklog(d) && len(core.UndeliveredSources(d)) > 0 {
		out = append(out, "include_source")
	}
	// Move the card (engine.Move), a human decision on the route: last, before cancelling.
	if !active && engine.Movable(d) {
		out = append(out, "move")
	}
	return append(out, "cancel")
}

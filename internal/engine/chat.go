package engine

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

// Chat of the coordinator (decision 41, phase 3; docs/COORDENADOR.md 10). A question of a person
// opens one turn: a read-only agent reads the context the controller built (the dossier of the
// demand of the conversation and its code, or the board; the dossiers of the demands the question
// names) and answers in the schema of runner.ChatSchema. Nothing it writes runs by itself: each
// action of the answer is a button the person clicks, which runs Execute with the name and the
// permissions of who clicks, by the way of the chat (Actor.Via).
//
// The rules: one turn open per conversation; ceilings per person and per installation in the latest
// hour; a deadline from the start of the turn; a turn that fails becomes a message of the system in
// words and changes nothing else. It runs as the coordination does, in a Linux container, on an
// account with the role chat drawn among the free ones, never taking one at work, and counts in the
// limit of demands at once. No turn stays running across a restart.

// chatQueueWait is how long a turn waits for a free account before it gives up: the person sees
// "O Praxis responde assim que uma conta ficar livre" meanwhile, and may cancel.
const chatQueueWait = 30 * time.Minute

// chatSweepEvery is how often the conversations past their retention are deleted.
const chatSweepEvery = time.Hour

// chatMinute is the minute of the deadline of a turn (the tests shorten it).
var chatMinute = time.Minute

var (
	// ErrChatUnavailable: no enabled account has the role chat: the chat does not exist.
	ErrChatUnavailable = errors.New("o Praxis não está disponível: nenhuma conta de agente tem o papel Conversa")
	// ErrTurnOpen: the conversation already has a turn queued or running.
	ErrTurnOpen = errors.New("o Praxis ainda está respondendo a pergunta anterior desta conversa")
	// ErrNoTurn: there is no turn to cancel or to try again.
	ErrNoTurn = errors.New("não há pergunta em andamento nesta conversa")
	// ErrChatNotFound: the conversation or the message does not exist (or is not of this person).
	ErrChatNotFound = errors.New("conversa não encontrada")
	// ErrOpenDecision: an action of the class judgment is decided in the decision of the demand.
	ErrOpenDecision = errors.New("esta ação pede o julgamento de quem decide: abra a decisão da demanda, revise a sugestão e confirme lá")
	// ErrNotChatAction: the action is not among the ones of the answer, or a person decides it.
	ErrNotChatAction = errors.New("esta ação não está entre as sugeridas nesta resposta")
)

// ChatLimitError is a ceiling of the latest hour reached: of the person or of the installation, and
// when it comes back.
type ChatLimitError struct {
	Mine  bool
	Limit int
	Until time.Time
}

func (c ChatLimitError) Error() string {
	at := core.InZone(c.Until).Format("15:04")
	if c.Mine {
		return fmt.Sprintf("Você chegou ao limite de %d perguntas por hora. Volta às %s.", c.Limit, at)
	}
	return fmt.Sprintf("O Praxis chegou ao limite da instalação, %d perguntas por hora. Volta às %s.", c.Limit, at)
}

// chatAccounts are the accounts that may answer the chat: enabled, with a credential, with the
// role, out of quarantine. ok is false without one: the chat does not exist.
func (e *Engine) chatAccounts() ([]core.Agent, bool) {
	agents, err := store.List[core.Agent](e.Store, "agent")
	if err != nil {
		return nil, false
	}
	out := []core.Agent{}
	for _, a := range agents {
		if a.Enabled && a.CredentialID != "" && a.Quarantine == nil && core.Contains(stagesOf(a.Roles), string(core.Chat)) {
			out = append(out, a)
		}
	}
	return out, len(out) > 0
}

// ChatReady says whether the chat exists: the model answers it (chatmodel.go: a model configured,
// the setting at model, a ceiling of spend above zero), or some account has the role chat, enabled,
// with a credential and out of quarantine. Without either, the panel shows nothing of the chat and no
// paid call happens.
func (e *Engine) ChatReady() bool {
	if e.chatModelConfigured(LoadSettings(e.Store, core.DefaultSettings)) {
		return true
	}
	_, ok := e.chatAccounts()
	return ok
}

// ChatFreeNow says whether a turn would start now: the model answers it, or an account with the role
// is out of a usage pause and not at work. False: a turn waits in the queue ("O Praxis responde
// assim que uma conta ficar livre").
func (e *Engine) ChatFreeNow() bool {
	if e.ChatModelAnswers() {
		return true
	}
	agents, ok := e.chatAccounts()
	if !ok {
		return false
	}
	e.mu.Lock()
	busy := map[string]bool{}
	for _, a := range e.active {
		busy[a.agent] = true
	}
	e.mu.Unlock()
	for _, a := range agents {
		if Eligible(a, core.Demand{Stage: core.Chat}, busy) {
			return true
		}
	}
	return false
}

// chatLimits are the limits of the chat in force.
func (e *Engine) chatLimits() core.ChatLimits {
	return LoadSettings(e.Store, core.DefaultSettings).ChatLimits()
}

// ChatLimit is the ceiling the owner reached in the latest hour, or nil.
func (e *Engine) ChatLimit(owner string) *ChatLimitError {
	l := e.chatLimits()
	since := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)
	check := func(who string, limit int) *ChatLimitError {
		n, err := e.Store.TurnsSince(since, who)
		if err != nil || n < limit {
			return nil
		}
		first, _ := e.Store.TurnAskedSince(since, who, n-limit)
		until := time.Now().Add(time.Hour)
		if t, err := time.Parse(time.RFC3339Nano, first); err == nil {
			until = t.Add(time.Hour)
		}
		return &ChatLimitError{Mine: who != "", Limit: limit, Until: until}
	}
	if c := check(owner, l.PerUser); c != nil {
		return c
	}
	return check("", l.PerHour)
}

// OpenChat is the conversation of owner tied to demandID (empty: a new general one): the one
// already there, so coming back to the demand goes on with it, or a new one.
func (e *Engine) OpenChat(owner, ownerName, demandID string) (core.ChatDoc, error) {
	if !e.ChatReady() {
		return core.ChatDoc{}, ErrChatUnavailable
	}
	e.chatMu.Lock()
	defer e.chatMu.Unlock()
	if demandID != "" {
		if list, err := e.Store.Chats(owner, demandID); err == nil && len(list) > 0 {
			return list[0], nil
		}
	}
	now := core.Now()
	c := core.ChatDoc{ID: core.ID(), Owner: owner, OwnerName: ownerName, DemandID: demandID, CreatedAt: now, UpdatedAt: now}
	return c, e.Store.Put(core.ChatKind, c.ID, c)
}

// Ask records the question of the owner in the conversation chatID and opens its turn. mentions
// are the demands the question names that the owner may read (at most core.ChatMaxMentions).
func (e *Engine) Ask(chatID, owner, question string, mentions []string) (core.ChatMessage, core.ChatMessage, error) {
	if !e.ChatReady() {
		return core.ChatMessage{}, core.ChatMessage{}, ErrChatUnavailable
	}
	question, err := core.CleanQuestion(question)
	if err != nil {
		return core.ChatMessage{}, core.ChatMessage{}, err
	}
	if len(mentions) > core.ChatMaxMentions {
		mentions = mentions[:core.ChatMaxMentions]
	}
	e.chatMu.Lock()
	defer e.chatMu.Unlock()
	var c core.ChatDoc
	if e.Store.Get(core.ChatKind, chatID, &c) != nil || c.Shared() || c.Owner != owner {
		return core.ChatMessage{}, core.ChatMessage{}, ErrChatNotFound
	}
	if open, _ := e.openTurn(chatID); open != nil {
		return core.ChatMessage{}, core.ChatMessage{}, ErrTurnOpen
	}
	if l := e.ChatLimit(owner); l != nil {
		return core.ChatMessage{}, core.ChatMessage{}, *l
	}
	now := core.Now()
	user := core.ChatMessage{ID: core.ID(), ChatID: chatID, Role: core.ChatUser, Text: question, Mentions: mentions, CreatedAt: now}
	turn := core.ChatMessage{ID: core.ID(), ChatID: chatID, Role: core.ChatAssistant, ReplyTo: user.ID, Status: core.TurnQueued, CreatedAt: now}
	if err = e.Store.Put(core.ChatMessageKind, user.ID, user); err != nil {
		return user, turn, err
	}
	if err = e.Store.Put(core.ChatMessageKind, turn.ID, turn); err != nil {
		return user, turn, err
	}
	if c.Title == "" {
		c.Title = core.ChatTitle(question)
	}
	c.Turns++
	c.UpdatedAt = now
	return user, turn, e.Store.Put(core.ChatKind, c.ID, c)
}

// Retry opens a new turn for the question of the latest turn of the conversation, which failed or
// was cancelled ("Tentar de novo").
func (e *Engine) Retry(chatID, owner string) (core.ChatMessage, error) {
	if !e.ChatReady() {
		return core.ChatMessage{}, ErrChatUnavailable
	}
	e.chatMu.Lock()
	defer e.chatMu.Unlock()
	var c core.ChatDoc
	if e.Store.Get(core.ChatKind, chatID, &c) != nil || c.Shared() || c.Owner != owner {
		return core.ChatMessage{}, ErrChatNotFound
	}
	msgs, err := e.Store.ChatMessages(chatID)
	if err != nil {
		return core.ChatMessage{}, err
	}
	var last *core.ChatMessage
	for i := range msgs {
		if msgs[i].Role == core.ChatAssistant {
			last = &msgs[i]
		}
	}
	if last == nil || (last.Status != core.TurnFailed && last.Status != core.TurnCancelled) {
		return core.ChatMessage{}, ErrNoTurn
	}
	if l := e.ChatLimit(owner); l != nil {
		return core.ChatMessage{}, *l
	}
	now := core.Now()
	turn := core.ChatMessage{ID: core.ID(), ChatID: chatID, Role: core.ChatAssistant, ReplyTo: last.ReplyTo, Status: core.TurnQueued, CreatedAt: now}
	if err = e.Store.Put(core.ChatMessageKind, turn.ID, turn); err != nil {
		return turn, err
	}
	c.Turns++
	c.UpdatedAt = now
	return turn, e.Store.Put(core.ChatKind, c.ID, c)
}

// Cancel cancels the turn open in the conversation: a queued one never runs, a running one is
// stopped by the next round of the queue (chatTick); one the model answers stops now, with its
// request to the provider and an analysis of code it asked for that has not started.
func (e *Engine) Cancel(chatID, owner string) (core.ChatMessage, error) {
	e.chatMu.Lock()
	var c core.ChatDoc
	if e.Store.Get(core.ChatKind, chatID, &c) != nil || c.Shared() || c.Owner != owner {
		e.chatMu.Unlock()
		return core.ChatMessage{}, ErrChatNotFound
	}
	t, _ := e.openTurn(chatID)
	if t == nil {
		e.chatMu.Unlock()
		return core.ChatMessage{}, ErrNoTurn
	}
	t.Status, t.FinishedAt, t.Error = core.TurnCancelled, core.Now(), ""
	err := e.Store.Put(core.ChatMessageKind, t.ID, *t)
	e.chatMu.Unlock()
	if err == nil {
		e.cancelChatModel(t.ID)
	}
	return *t, err
}

// openTurn is the turn queued or running of a conversation, or nil.
func (e *Engine) openTurn(chatID string) (*core.ChatMessage, error) {
	msgs, err := e.Store.ChatMessages(chatID)
	if err != nil {
		return nil, err
	}
	for i := range msgs {
		if msgs[i].Role == core.ChatAssistant && (msgs[i].Status == core.TurnQueued || msgs[i].Status == core.TurnRunning) {
			return &msgs[i], nil
		}
	}
	return nil, nil
}

// chatTick, under the engine lock, stops the turns cancelled while running, gives up the ones past
// their time, starts the oldest queued ones when a place and an account are free, and, once an
// hour, deletes the conversations past their retention.
func (e *Engine) chatTick(ctx context.Context, agents []core.Agent) {
	busy := map[string]bool{}
	for id, a := range e.active {
		busy[a.agent] = true
		if !a.chat {
			continue
		}
		// An analysis of code a turn answered by the model asked for (codeask.go) follows its turn.
		if a.code != "" {
			id = a.code
		}
		var t core.ChatMessage
		if e.Store.Get(core.ChatMessageKind, id, &t) != nil || t.Status != core.TurnRunning {
			a.cancel()
		}
	}
	for id, cancel := range e.chatModelRuns {
		var t core.ChatMessage
		if e.Store.Get(core.ChatMessageKind, id, &t) != nil || t.Status != core.TurnRunning {
			cancel()
		}
	}
	if time.Since(e.chatSwept) >= chatSweepEvery {
		e.chatSwept = time.Now()
		e.chatRetention()
	}
	open, err := e.Store.Turns(core.TurnQueued, core.TurnRunning)
	if err != nil || len(open) == 0 {
		return
	}
	l := e.chatLimits()
	set := LoadSettings(e.Store, core.DefaultSettings)
	now := time.Now()
	// The model answers the queued turns that did not come back from it (ToAgent), while it is up and
	// has spend left; the others wait for an account, as before.
	why := e.chatModelWhy(set, modelClock())
	_, accounts := e.chatAccounts()
	queue := []core.ChatMessage{}
	for _, t := range open {
		if _, ok := e.active[t.ID]; ok {
			continue
		}
		if _, ok := e.chatModelRuns[t.ID]; ok {
			continue
		}
		switch {
		case t.Status == core.TurnRunning && turnSince(t.StartedAt).Add(time.Duration(l.Minutes)*chatMinute+chatMinute).Before(now):
			// Running with no agent at work on it and past its time: nothing will answer it.
			e.failTurn(t.ID, fmt.Sprintf("passou do prazo de %d min", l.Minutes))
		case e.LLM != nil && t.Status == core.TurnQueued && (why != "" || t.ToAgent != "") && !accounts:
			// Neither the model nor an account can answer: the person is told now, and why. (Without a
			// model in the environment, a turn waits for an account as it always did.)
			reason := why
			if t.ToAgent != "" {
				reason = t.ToAgent
			}
			e.failTurn(t.ID, "o assistente está indisponível: "+reason+", e nenhuma conta de agente tem o papel Conversa")
		case t.Status == core.TurnQueued && turnSince(t.CreatedAt).Add(chatQueueWait).Before(now):
			e.failTurn(t.ID, fmt.Sprintf("nenhuma conta com o papel Conversa ficou livre em %d min", int(chatQueueWait.Minutes())))
		case t.Status == core.TurnQueued:
			queue = append(queue, t)
		}
	}
	for _, t := range queue {
		// A drain starts nothing (drain.go).
		if e.drain != nil {
			return
		}
		if why == "" && t.ToAgent == "" {
			if len(e.chatModelRuns) < chatModelMaxConcurrent {
				e.startChatModel(ctx, t, l)
			}
			continue
		}
		// No place or no account: the turn waits; a later one may still be the model's.
		if len(e.active) >= e.MaxConcurrent {
			continue
		}
		agent, ok := chooseChat(agents, busy)
		if !ok {
			continue
		}
		runCtx, cancel := context.WithTimeout(ctx, time.Duration(l.Minutes)*chatMinute)
		e.chatMu.Lock()
		var fresh core.ChatMessage
		if e.Store.Get(core.ChatMessageKind, t.ID, &fresh) != nil || fresh.Status != core.TurnQueued {
			e.chatMu.Unlock()
			cancel()
			continue
		}
		fresh.Status, fresh.AgentID, fresh.StartedAt, fresh.Answerer = core.TurnRunning, agent.ID, core.Now(), core.ChatByAgent
		err := e.Store.Put(core.ChatMessageKind, fresh.ID, fresh)
		e.chatMu.Unlock()
		if err != nil {
			cancel()
			return
		}
		busy[agent.ID] = true
		e.active[fresh.ID] = active{agent: agent.ID, chat: true, cancel: cancel}
		e.wg.Add(1)
		go func(t core.ChatMessage, a core.Agent) {
			defer e.wg.Done()
			defer cancel()
			answer, runID, stops, dropped, err := e.runChat(runCtx, t, a, l)
			e.finishChat(ctx, runCtx, t.ID, a, answer, runID, stops, dropped, err, l.Minutes)
		}(fresh, agent)
	}
}

// turnSince reads a moment of a turn; a day ago when unreadable, so nothing waits on a broken date.
func turnSince(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Now().Add(-24 * time.Hour)
	}
	return t
}

// chooseChat draws one free account with the role chat (Eligible).
func chooseChat(agents []core.Agent, busy map[string]bool) (core.Agent, bool) {
	candidates := []core.Agent{}
	for _, a := range agents {
		if Eligible(a, core.Demand{Stage: core.Chat}, busy) {
			candidates = append(candidates, a)
		}
	}
	if len(candidates) == 0 {
		return core.Agent{}, false
	}
	n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(candidates))))
	return candidates[n.Int64()], true
}

// chatContext is the context of one turn: the files of input/dossie, the code of the product, the
// demands it covers (the ones an action may name) and what the prompt says of it.
type chatContext struct {
	files    map[string][]byte
	patch    []byte
	sources  []runner.SourceCopy
	demand   *core.Demand
	readable map[string]bool
	mentions []runner.ChatMention
	stops    string
	secrets  []string
}

// Readable reports whether the owner of a conversation may read d by the panel (CanRead).
func (e *Engine) Readable(owner string, d core.Demand) bool {
	return e.CanRead == nil || e.CanRead(owner, d)
}

// chatBuild builds the context of a turn of the conversation c: the dossier of its demand and the
// code of the product, or the board; and the dossiers of the demands the question names.
func (e *Engine) chatBuild(ctx context.Context, c core.ChatDoc, question core.ChatMessage) (chatContext, error) {
	if c.Shared() {
		return chatContext{}, ErrChatNotFound
	}
	out := chatContext{files: map[string][]byte{}, readable: map[string]bool{}}
	if c.DemandID != "" {
		var d core.Demand
		if err := e.Store.Get("demand", c.DemandID, &d); err != nil {
			return out, fmt.Errorf("a demanda da conversa não existe mais")
		}
		if !e.Readable(c.Owner, d) {
			return out, fmt.Errorf("você não pode mais ler a demanda desta conversa")
		}
		dossier, err := e.Dossier(ctx, d.ID)
		if err != nil {
			return out, fmt.Errorf("dossiê: %w", err)
		}
		for k, v := range dossier.Files {
			out.files[k] = v
		}
		out.patch, out.demand, out.stops = dossier.Patch, &d, stopsSummary(dossier.Stops)
		out.sources = e.coordinationSources(ctx, d)
		out.readable[d.ID] = true
		out.secrets = append(out.secrets, e.dossierSecrets(&d)...)
	} else {
		e.chatBoard(c.Owner, &out)
	}
	for _, id := range question.Mentions {
		var d core.Demand
		if id == c.DemandID || e.Store.Get("demand", id, &d) != nil || !e.Readable(c.Owner, d) {
			continue
		}
		dossier, err := e.Dossier(ctx, d.ID)
		if err != nil {
			continue
		}
		ref := d.Ref
		if ref == "" {
			ref = d.ID
		}
		for k, v := range dossier.Files {
			// The accounts, the queue and the policies are the same for every demand: once is enough.
			if k == "contas.json" || k == "fila.json" || k == "politicas.json" {
				if _, ok := out.files[k]; !ok {
					out.files[k] = v
				}
				continue
			}
			out.files["demandas/"+ref+"/"+k] = v
		}
		out.mentions = append(out.mentions, runner.ChatMention{Ref: ref, ID: d.ID, Title: d.Title, Product: d.Product.Name})
		out.readable[d.ID] = true
		out.secrets = append(out.secrets, e.dossierSecrets(&d)...)
	}
	return out, nil
}

// chatBoard is the context of the general conversation: the active demands the owner may read with
// where each one is (quadro.json), the accounts, the queue, the policies and the stops of the latest
// 7 days.
func (e *Engine) chatBoard(owner string, out *chatContext) {
	ds, _ := store.List[core.Demand](e.Store, "demand")
	agents, _ := store.List[core.Agent](e.Store, "agent")
	questions := e.OpenQuestions()
	now := time.Now()
	board := []map[string]any{}
	titles := map[string]bool{}
	// The secrets of each product once (the test environment is read from the vault).
	secretsOf := map[string]bool{}
	for _, d := range ds {
		if core.Finished(d) || !e.Readable(owner, d) {
			continue
		}
		titles[d.ID] = true
		out.readable[d.ID] = true
		if !secretsOf[d.ProductID] {
			secretsOf[d.ProductID] = true
			out.secrets = append(out.secrets, e.dossierSecrets(&d)...)
		}
		item := map[string]any{"id": d.ID, "ref": d.Ref, "title": d.Title, "product": d.Product.Name, "kind": d.Kind, "status": d.Status, "stage": d.Stage,
			"iteration": d.Iteration, "max_iterations": d.Product.MaxIterations, "priority": d.Priority, "updated_at": d.UpdatedAt}
		if core.Stopped(d) {
			sit := core.Classify(d, "", nil)
			item["situation"] = core.SituationNames[sit]
			item["stop_reason"] = d.Error
			stop := e.currentStop(d.ID)
			if evs, err := e.Store.Events(d.ID, stop-1); err == nil && len(evs) > 0 && evs[0].ID == stop {
				item["stopped_at"] = evs[0].CreatedAt
				item["stopped_minutes"] = int(now.Sub(turnSince(evs[0].CreatedAt)).Minutes())
			}
			if q, ok := questions[d.ID]; ok {
				holder := q.Holder()
				with := holder.Name
				since := holder.At
				if with == "" {
					var p core.Product
					e.Store.Get("product", q.ProductID, &p)
					with, since = e.Store.UserName(p.Owner), q.CreatedAt
				}
				item["with"] = WithPhrase(with, parseStamp(since), now)
			}
			if c, ok := e.CurrentCoordination(d); ok && c.Status == core.CoordDone {
				item["recommendation"] = e.recommendation(c, d)
				if c.Answer != nil {
					item["diagnosis"] = c.Answer.Diagnosis
				}
			}
		}
		board = append(board, item)
	}
	// Masked as the dossier is: the reasons of the stops and the recommendations are texts of agents.
	secrets := escapedToo(out.secrets)
	put := func(name string, v any) {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			b = []byte("{}")
		}
		out.files[name] = []byte(security.Redact(strings.ToValidUTF8(string(b), "�"), secrets...))
	}
	put("quadro.json", board)
	put("contas.json", e.dossierAccounts(agents))
	put("fila.json", e.dossierQueue())
	// The authorizations of the coordinator in force, in words (policy.go).
	put("politicas.json", e.PolicyWords())
	stops := []map[string]any{}
	if evs, err := e.Store.EventsSince(now.Add(-7*24*time.Hour).UTC().Format(time.RFC3339Nano), 2000, core.StopKinds...); err == nil {
		for _, ev := range evs {
			if !titles[ev.DemandID] && !e.readableID(owner, ev.DemandID) {
				continue
			}
			stops = append(stops, map[string]any{"demand_id": ev.DemandID, "event_id": ev.ID, "kind": ev.Kind, "situation": core.SituationNames[stopSituation(ev.Kind, ev.Message)], "at": ev.CreatedAt, "message": ev.Message})
		}
	}
	put("paradas.json", stops)
}

// readableID is readable for a demand by its id; false when it does not exist.
func (e *Engine) readableID(owner, id string) bool {
	var d core.Demand
	return e.Store.Get("demand", id, &d) == nil && e.Readable(owner, d)
}

// chatHistory is the conversation before the message upTo, as the prompt quotes it, bounded to max
// bytes: the oldest messages go first.
func chatHistory(msgs []core.ChatMessage, upTo string, max int) string {
	lines := []string{}
	for _, m := range msgs {
		if m.ID == upTo {
			break
		}
		switch {
		case m.Role == core.ChatUser:
			lines = append(lines, "Pessoa: "+m.Text)
		case m.Role == core.ChatAssistant && m.Answer != nil:
			lines = append(lines, "Praxis: "+m.Answer.Answer)
		case m.Role == core.ChatSystem:
			lines = append(lines, "Sistema: "+m.Text)
		}
	}
	size := 0
	start := len(lines)
	for start > 0 && size+len(lines[start-1])+1 <= max {
		start--
		size += len(lines[start]) + 1
	}
	return strings.Join(lines[start:], "\n")
}

// runChat runs one turn: the context, the prompt and the answer checked against the context. It
// returns the stop each demand of an action was at when the answer was checked, and the actions
// the validation dropped.
func (e *Engine) runChat(ctx context.Context, t core.ChatMessage, a core.Agent, l core.ChatLimits) (answer *core.ChatAnswer, runID string, stops map[string]int64, dropped []string, err error) {
	var c core.ChatDoc
	if err = e.Store.Get(core.ChatKind, t.ChatID, &c); err != nil || c.Shared() {
		return nil, "", nil, nil, ErrChatNotFound
	}
	msgs, err := e.Store.ChatMessages(c.ID)
	if err != nil {
		return nil, "", nil, nil, err
	}
	var question core.ChatMessage
	for _, m := range msgs {
		if m.ID == t.ReplyTo {
			question = m
		}
	}
	if question.ID == "" {
		return nil, "", nil, nil, errors.New("a pergunta desta resposta não existe mais")
	}
	credential, err := e.Vault.Get(a.CredentialID)
	if err != nil {
		return nil, "", nil, nil, err
	}
	cc, err := e.chatBuild(ctx, c, question)
	if err != nil {
		return nil, "", nil, nil, err
	}
	reader := core.Demand{ID: c.ID, Title: c.Title, Kind: core.Improvement, Stage: core.Analysis, Product: core.Product{Name: "Praxis", Platform: "linux", RunnerImage: "praxis-runner:local"}}
	if cc.demand != nil {
		reader = *cc.demand
		reader.ID = c.ID
	}
	// Always a Linux container, also for a Windows product: the chat only reads. It gets no test
	// environment, no gate and no attachment.
	reader.Product.Platform, reader.Product.VMImage, reader.Product.SetupCommand, reader.Product.Checks = "linux", "", "", nil
	reader.Attachment, reader.Workspace = nil, ""
	r := core.Run{ID: core.ID(), DemandID: c.ID, Stage: core.Chat, AgentID: a.ID, Harness: a.Harness, Iteration: 1, Status: "running", StartedAt: core.Now(), Checks: []core.CheckResult{}}
	if err = e.Store.Put("run", r.ID, r); err != nil {
		return nil, "", nil, nil, err
	}
	runID = r.ID
	e.chatMu.Lock()
	var fresh core.ChatMessage
	if e.Store.Get(core.ChatMessageKind, t.ID, &fresh) == nil && fresh.Status == core.TurnRunning {
		fresh.RunID = r.ID
		e.Store.Put(core.ChatMessageKind, fresh.ID, fresh)
	}
	e.chatMu.Unlock()
	defer func() {
		r.FinishedAt = core.Now()
		if err != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				err = fmt.Errorf("passou do prazo de %d min", l.Minutes)
			}
			r.Status, r.Error = "failed", security.Redact(err.Error())
		}
		if saveErr := e.Store.Put("run", r.ID, r); saveErr != nil && err == nil {
			answer, err = nil, saveErr
		}
	}()
	workspace := filepath.Join(e.Root, "runs", r.ID, "workspace")
	defer discardCopies(filepath.Join(e.Root, "runs", r.ID))
	if err = os.MkdirAll(workspace, 0777); err != nil {
		return nil, runID, nil, nil, err
	}
	os.Chmod(workspace, 0777)
	prompt := runner.ChatPrompt(runner.ChatTurn{Demand: cc.demand, Asker: c.OwnerName, History: chatHistory(msgs, question.ID, l.HistoryKiB<<10), Question: question.Text,
		Mentions: cc.mentions, Sources: cc.sources, Stops: cc.stops})
	req := runner.Request{Demand: reader, Run: r, Agent: a.ForRole(r.Stage), Credential: credential, Workspace: workspace, Prompt: prompt, Sources: cc.sources, Patch: cc.patch, Dossier: cc.files}
	if cc.demand != nil {
		// An improvement with approved screens takes them along, as the stages and the coordination
		// do: the runner never stages such a demand without the folder they come from.
		req.Screens = e.proposalScreens(*cc.demand)
	}
	res, err := e.Runner.Execute(ctx, req)
	if res.RefreshedCredential != "" {
		if _, saveErr := e.Vault.Put(a.CredentialID, res.RefreshedCredential); saveErr != nil {
			return nil, runID, nil, nil, saveErr
		}
	}
	if err != nil {
		return nil, runID, nil, nil, &agentError{err}
	}
	if err = core.ValidateReport("", core.Chat, res.Report); err != nil {
		return nil, runID, nil, nil, rejectedAnswer{err}
	}
	r.Report, r.Status = &res.Report, res.Report.Verdict
	if res.Report.Verdict != "passed" {
		return nil, runID, nil, nil, errors.New("o agente não conseguiu responder: " + strings.TrimSpace(res.Report.Summary))
	}
	// Masked first: the agent read masked files, but it writes whatever it wants.
	b, _ := json.Marshal(res.Report.Chat)
	var masked core.ChatAnswer
	if json.Unmarshal([]byte(security.Redact(string(b), escapedToo(cc.secrets)...)), &masked) != nil {
		return nil, runID, nil, nil, rejectedAnswer{errors.New("resposta ilegível")}
	}
	answer = &masked
	dropped, err = core.ValidateChat(answer, func(id string) bool { return cc.readable[id] }, e.pendingPreexisting)
	if err != nil {
		return nil, runID, nil, nil, rejectedAnswer{err}
	}
	// The stop each demand of an action is at (0: none); an action of a stop that ended meanwhile
	// is refused (resolvedBy).
	stops = map[string]int64{}
	for _, act := range answer.Actions {
		var d core.Demand
		if e.Store.Get("demand", act.DemandID, &d) == nil && core.Stopped(d) {
			stops[act.DemandID] = e.currentStop(act.DemandID)
		} else {
			stops[act.DemandID] = 0
		}
	}
	return answer, runID, stops, dropped, nil
}

// pendingPreexisting counts the preexisting problems of a demand still without a decision.
func (e *Engine) pendingPreexisting(id string) int {
	var d core.Demand
	if e.Store.Get("demand", id, &d) != nil || d.Preexisting == nil {
		return 0
	}
	n := 0
	for _, it := range d.Preexisting.Items {
		if it.Decision == "" {
			n++
		}
	}
	return n
}

// finishChat records the end of a turn: its answer, or a message of the system that says why there
// is none. A turn cancelled meanwhile leaves its result unused. parent is the context of the
// engine: when it is done the controller is stopping and recoverChats takes over.
func (e *Engine) finishChat(parent, ctx context.Context, id string, a core.Agent, answer *core.ChatAnswer, runID string, stops map[string]int64, dropped []string, err error, minutes int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.NotifyChat()
	defer delete(e.active, id)
	if parent.Err() != nil {
		return
	}
	e.chatMu.Lock()
	var t core.ChatMessage
	if e.Store.Get(core.ChatMessageKind, id, &t) != nil || t.Status != core.TurnRunning {
		e.chatMu.Unlock()
		return
	}
	switch {
	case err == nil:
		t.Status, t.Answer, t.Stops, t.Dropped, t.FinishedAt, t.Error = core.TurnDone, answer, stops, dropped, core.Now(), ""
		if t.RunID == "" {
			t.RunID = runID
		}
		if len(dropped) > 0 {
			slog.Warn("ações da conversa descartadas", "conversa", t.ChatID, "turno", t.ID, "ações", strings.Join(dropped, "; "))
		}
		if err := e.Store.Put(core.ChatMessageKind, t.ID, t); err != nil {
			slog.Error("persistência de conversa", "id", t.ID, "erro", err)
		}
		e.touchChat(t.ChatID)
		e.chatMu.Unlock()
		return
	case credentialRefused(err) && ctx.Err() == nil:
		e.chatMu.Unlock()
		reason, _ := credentialInvalid(security.Redact(err.Error()))
		e.quarantine(a.ID, reason, nil)
		e.requeueTurn(id)
		return
	case rateLimited(err) && ctx.Err() == nil:
		e.chatMu.Unlock()
		now := time.Now()
		_, until := usageLimit(security.Redact(err.Error()), now)
		e.pauseAccount(a.ID, until, now)
		e.requeueTurn(id)
		return
	}
	e.chatMu.Unlock()
	reason := security.Redact(err.Error())
	var rejected rejectedAnswer
	if errors.As(err, &rejected) {
		// The rule it broke speaks of fields of the answer: it goes to the run and the log; the
		// person gets the fact.
		slog.Warn("resposta da conversa recusada", "turno", id, "erro", reason)
		reason = "a resposta do agente não seguiu as regras da conversa"
	} else if errors.As(err, new(*agentError)) && ctx.Err() == nil {
		slog.Warn("turno da conversa sem resposta", "turno", id, "erro", reason)
		reason = "a conta do agente não respondeu"
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		reason = fmt.Sprintf("passou do prazo de %d min", minutes)
	}
	e.failTurn(id, reason)
}

// requeueTurn puts a running turn back in the queue, for another account.
func (e *Engine) requeueTurn(id string) {
	e.chatMu.Lock()
	defer e.chatMu.Unlock()
	var t core.ChatMessage
	if e.Store.Get(core.ChatMessageKind, id, &t) != nil || t.Status != core.TurnRunning {
		return
	}
	t.Status, t.AgentID, t.StartedAt, t.RunID, t.Answerer = core.TurnQueued, "", "", "", ""
	e.Store.Put(core.ChatMessageKind, t.ID, t)
}

// failTurn ends an open turn without an answer and says why in a message of the system, in words.
// Nothing else changes: not the demand, not its stop.
func (e *Engine) failTurn(id, reason string) {
	e.chatMu.Lock()
	defer e.chatMu.Unlock()
	var t core.ChatMessage
	if e.Store.Get(core.ChatMessageKind, id, &t) != nil || (t.Status != core.TurnQueued && t.Status != core.TurnRunning) {
		return
	}
	reason = strings.TrimSuffix(strings.TrimSpace(reason), ".")
	t.Status, t.Error, t.FinishedAt = core.TurnFailed, reason, core.Now()
	if err := e.Store.Put(core.ChatMessageKind, t.ID, t); err != nil {
		slog.Error("persistência de conversa", "id", t.ID, "erro", err)
		return
	}
	e.addSystem(t.ChatID, "Não consegui responder agora: "+reason+".")
	e.NotifyChat()
}

// addSystem writes a message of the system in a conversation. Under chatMu.
func (e *Engine) addSystem(chatID, text string) core.ChatMessage {
	var c core.ChatDoc
	if e.Store.Get(core.ChatKind, chatID, &c) == nil && c.Shared() {
		return core.ChatMessage{}
	}
	m := core.ChatMessage{ID: core.ID(), ChatID: chatID, Role: core.ChatSystem, Text: text, CreatedAt: core.Now()}
	if err := e.Store.Put(core.ChatMessageKind, m.ID, m); err != nil {
		slog.Error("persistência de conversa", "id", m.ID, "erro", err)
	}
	e.touchChat(chatID)
	return m
}

// touchChat marks a conversation as changed now (the order of the list, the retention). Under chatMu.
func (e *Engine) touchChat(chatID string) {
	var c core.ChatDoc
	if e.Store.Get(core.ChatKind, chatID, &c) == nil && !c.Shared() {
		c.UpdatedAt = core.Now()
		e.Store.Put(core.ChatKind, c.ID, c)
	}
}

// recoverChats, at the start, leaves no turn running: the ones the restart cut go back to the
// queue while their time lasts and fail after it.
func (e *Engine) recoverChats() error {
	list, err := e.Store.Turns(core.TurnRunning)
	if err != nil {
		return err
	}
	minutes := e.chatLimits().Minutes
	for _, t := range list {
		// An analysis of code the turn asked for ends with the restart (chatmodel.go).
		if len(t.Code) > 0 {
			e.chatMu.Lock()
			err = e.recoverChatCode(&t)
			if err == nil {
				err = e.Store.Put(core.ChatMessageKind, t.ID, t)
			}
			e.chatMu.Unlock()
			if err != nil {
				return err
			}
		}
		// A turn answered by the model that already ran an action is not answered again: the action
		// would run twice. The person sees what ran and asks again.
		if len(t.Ran) > 0 {
			e.failTurn(t.ID, "o controlador reiniciou durante a resposta, depois de executar "+plural(len(t.Ran), "uma ação", fmt.Sprintf("%d ações", len(t.Ran)))+" (veja acima); pergunte de novo se precisar")
			continue
		}
		if turnSince(t.CreatedAt).Add(chatQueueWait).After(time.Now()) {
			e.chatMu.Lock()
			t.Status, t.AgentID, t.StartedAt, t.RunID, t.Answerer = core.TurnQueued, "", "", "", ""
			err = e.Store.Put(core.ChatMessageKind, t.ID, t)
			e.chatMu.Unlock()
			if err != nil {
				return err
			}
			continue
		}
		e.failTurn(t.ID, fmt.Sprintf("o controlador reiniciou durante a resposta (prazo de %d min)", minutes))
	}
	return nil
}

// chatRetention deletes the conversations not touched within the retention, with their runs.
func (e *Engine) chatRetention() {
	days := e.chatLimits().RetentionDays
	before := time.Now().Add(-time.Duration(days) * 24 * time.Hour).UTC().Format(time.RFC3339Nano)
	e.chatMu.Lock()
	n, runs, err := e.Store.DeleteChatsBefore(before)
	e.chatMu.Unlock()
	if err != nil {
		slog.Error("retenção das conversas", "erro", err)
		return
	}
	for _, id := range runs {
		os.RemoveAll(filepath.Join(e.Root, "runs", id))
	}
	if n > 0 {
		slog.Info("conversas apagadas pela retenção", "conversas", n, "dias", days)
	}
}

// SweepChats runs the retention now (tests, and the first round after a start).
func (e *Engine) SweepChats() { e.chatRetention() }

// ChatActivity says, in words, what the agent of a running turn is reading now ("Lendo as
// execuções da demanda"), from the activity the runner records; empty before the first step.
func (e *Engine) ChatActivity(runID string) string {
	if runID == "" {
		return ""
	}
	a := runner.LastActivity(runner.ActivityPath(e.Root, runID))
	if a == nil {
		return ""
	}
	return activityWords(*a)
}

var chatMentionDir = regexp.MustCompile(`demandas/([^/\s]+)/`)

// chatFiles name the files of the context for a person.
var chatFiles = []struct{ name, words string }{
	{"execucoes.jsonl", "as execuções"}, {"eventos.jsonl", "o histórico"}, {"demanda.json", "o pedido"},
	{"paradas.json", "as paradas"}, {"quadro.json", "o quadro"}, {"contas.json", "as contas de agente"}, {"fila.json", "a fila"},
	{"produto.json", "o cadastro do produto"}, {"politicas.json", "as autorizações"}, {"log.txt", "o log de uma execução"},
	{"atividade.jsonl", "a atividade de uma execução"}, {"resumo.txt", "o resumo de uma verificação"}, {"change.patch", "a mudança"},
}

// activityWords is one step of the agent of a turn in words.
func activityWords(a runner.Activity) string {
	text := a.Title + " " + a.Detail
	switch a.Kind {
	case "text", "result":
		return "Escrevendo a resposta"
	case "file", "command", "tool":
		for _, f := range chatFiles {
			if strings.Contains(text, f.name) {
				words := "Lendo " + f.words
				if m := chatMentionDir.FindStringSubmatch(text); m != nil {
					return words + " da demanda " + m[1]
				}
				switch f.name {
				case "execucoes.jsonl", "eventos.jsonl", "demanda.json", "paradas.json", "change.patch":
					if strings.Contains(text, runner.DossierDir) || a.Kind == "file" {
						return words + " da demanda"
					}
				}
				return words
			}
		}
		if strings.Contains(text, runner.SourcesMount) {
			if a.Kind == "command" || a.Name == "Grep" || a.Name == "Glob" {
				return "Procurando no código do produto"
			}
			return "Lendo o código do produto"
		}
	}
	return "Lendo o contexto"
}

// ChatAction is one action of an answer as one person sees it: the button, what it does, whether
// this person may click it (and why not), and, once executed, by whom and when.
type ChatAction struct {
	N           int      `json:"n"`
	Action      string   `json:"action"`
	DemandID    string   `json:"demand_id"`
	DemandRef   string   `json:"demand_ref,omitempty"`
	DemandTitle string   `json:"demand_title,omitempty"`
	Risk        string   `json:"risk"`
	Label       string   `json:"label"`
	Effect      string   `json:"effect,omitempty"`
	Enabled     bool     `json:"enabled"`
	Reason      string   `json:"reason,omitempty"`
	Done        string   `json:"done,omitempty"`
	Cycles      int      `json:"cycles,omitempty"`
	Text        string   `json:"text,omitempty"`
	Choices     []string `json:"choices,omitempty"`
}

// ChatActionsOf are the actions of a turn as the viewer sees them.
func (e *Engine) ChatActionsOf(t core.ChatMessage, perms []string) []ChatAction {
	out := []ChatAction{}
	if t.Answer == nil {
		return out
	}
	for i, act := range t.Answer.Actions {
		v := ChatAction{N: i, Action: act.Action, DemandID: act.DemandID, Risk: core.RiskOf(act.Action), Cycles: act.N, Text: act.Text, Choices: act.Choices}
		var d core.Demand
		found := e.Store.Get("demand", act.DemandID, &d) == nil
		if found {
			v.DemandRef, v.DemandTitle = d.Ref, d.Title
		}
		var limits []string
		if act.Action == core.ActApplyLimits && found {
			var p core.Product
			if e.Store.Get("product", d.ProductID, &p) == nil {
				limits = core.LimitChanges(d.Product, p)
			}
		}
		text := core.RecommendationText(act, limits)
		if v.Risk == core.RiskJudgment {
			v.Label = "Abrir a decisão: " + lowerFirst(text)
			v.Effect = "Abre a decisão da demanda com esta sugestão marcada; nada é confirmado antes de você revisar."
		} else {
			v.Label = text
			if found {
				v.Effect = core.RecommendationEffect(act, d.Stage)
			}
		}
		for _, x := range t.Executed {
			if x.N == i {
				v.Done = x.Result
			}
		}
		switch {
		case v.Done != "":
		case !found:
			v.Reason = "A demanda não existe mais."
		case !core.Contains(perms, core.ActionPerm[act.Action]):
			v.Reason = "Você não tem a permissão " + permLabel(core.ActionPerm[act.Action]) + ". Peça a quem administra."
		case e.stopMoved(t, act.DemandID):
			v.Reason = "A parada mudou depois desta resposta: veja a demanda."
		default:
			v.Enabled = true
		}
		out = append(out, v)
	}
	return out
}

// permLabel is the name of a permission as the screen of the roles shows it.
func permLabel(id string) string {
	for _, p := range core.Permissions {
		if p.ID == id {
			return "“" + p.Label + "”"
		}
	}
	return id
}

// stopMoved reports whether the demand left the stop it was at when the turn answered: the stop
// ended, or another one came. A demand that was at no stop (a pause of one at work) never moved.
func (e *Engine) stopMoved(t core.ChatMessage, demandID string) bool {
	was := t.Stops[demandID]
	if was == 0 {
		return false
	}
	var d core.Demand
	return e.Store.Get("demand", demandID, &d) != nil || !core.Stopped(d) || e.currentStop(demandID) != was
}

// resolvedBy says who ended the stop the turn answered at: the first event that ended it with an
// author, or a plain error when the history does not say.
func (e *Engine) resolvedBy(t core.ChatMessage, demandID string) error {
	evs, err := e.Store.Events(demandID, t.Stops[demandID])
	if err == nil {
		for _, ev := range evs {
			if core.Contains(stopEnders, ev.Kind) && ev.Actor != "" {
				by := ev.Actor
				if ev.Via == core.ViaChat {
					by += ", pelo chat"
				}
				return AnsweredError{By: by, At: turnSince(ev.CreatedAt)}
			}
		}
	}
	return ErrQuestionClosed
}

// chatTurn reads a turn of a conversation of owner (empty owner: any, for the audit).
func (e *Engine) chatTurn(chatID, msgID, owner string) (core.ChatDoc, core.ChatMessage, error) {
	var c core.ChatDoc
	if e.Store.Get(core.ChatKind, chatID, &c) != nil || c.Shared() || (owner != "" && c.Owner != owner) {
		return c, core.ChatMessage{}, ErrChatNotFound
	}
	var t core.ChatMessage
	if e.Store.Get(core.ChatMessageKind, msgID, &t) != nil || t.ChatID != chatID || t.Role != core.ChatAssistant || t.Status != core.TurnDone || t.Answer == nil {
		return c, t, ErrChatNotFound
	}
	return c, t, nil
}

// ChatSuggestion is the action n of the turn msgID of the conversation chatID of owner, checked to
// be one a person may take from the chat: it exists, it was not executed, its stop is the same.
func (e *Engine) ChatSuggestion(chatID, msgID, owner string, n int) (core.CoordAction, error) {
	_, t, err := e.chatTurn(chatID, msgID, owner)
	if err != nil {
		return core.CoordAction{}, err
	}
	if n < 0 || n >= len(t.Answer.Actions) {
		return core.CoordAction{}, ErrNotChatAction
	}
	act := t.Answer.Actions[n]
	for _, x := range t.Executed {
		if x.N == n {
			return act, AnsweredError{By: x.By, At: turnSince(x.At)}
		}
	}
	if e.stopMoved(t, act.DemandID) {
		return act, e.resolvedBy(t, act.DemandID)
	}
	return act, nil
}

// ExecuteChat runs the action n of a turn of a conversation of owner as actor (Via chat): only an action of the class safe, with
// the permission the action asks of a person; one of the class judgment is decided in the decision
// of the demand (ErrOpenDecision). The result goes to the conversation as a message of the system.
func (e *Engine) ExecuteChat(ctx context.Context, chatID, msgID, owner string, n int, actor Actor) (core.Demand, core.ChatMessage, error) {
	act, err := e.ChatSuggestion(chatID, msgID, owner, n)
	if err != nil {
		return core.Demand{}, core.ChatMessage{}, err
	}
	switch core.RiskOf(act.Action) {
	case core.RiskSafe:
	case core.RiskJudgment:
		return core.Demand{}, core.ChatMessage{}, ErrOpenDecision
	default:
		return core.Demand{}, core.ChatMessage{}, ErrNotChatAction
	}
	actor.Via = core.ViaChat
	d, err := e.Execute(ctx, Action{Kind: act.Action, Demand: act.DemandID, N: act.N, Text: act.Text, Choices: act.Choices}, actor)
	if err != nil {
		return d, core.ChatMessage{}, err
	}
	m := e.ChatActionDone(chatID, msgID, n, actor, act)
	return d, m, nil
}

// chatDone are the actions done, in the past, for the message of the system.
var chatDone = map[string]string{
	core.ActApplyLimits: "limites aplicados", core.ActResume: "demanda retomada", core.ActPause: "demanda pausada",
	core.ActRefreshSources: "fontes de consulta atualizadas", core.ActGuide: "orientação enviada",
	core.ActDecidePreexisting: "problemas preexistentes decididos",
}

// ChatActionDone records that the action n of a turn was executed by actor (from the chat button
// or from the decision it opened) and writes the message of the system that says so.
func (e *Engine) ChatActionDone(chatID, msgID string, n int, actor Actor, act core.CoordAction) core.ChatMessage {
	e.chatMu.Lock()
	defer e.chatMu.Unlock()
	var existing core.ChatDoc
	if e.Store.Get(core.ChatKind, chatID, &existing) == nil && existing.Shared() {
		return core.ChatMessage{}
	}
	now := time.Now()
	done := chatDone[act.Action]
	if act.Action == core.ActMoreCycles {
		done = fmt.Sprintf("mais %d %s permitidos", act.N, plural(act.N, "ciclo", "ciclos"))
		if act.N == 1 {
			done = "mais 1 ciclo permitido"
		}
	}
	if done == "" {
		done = "ação executada"
	}
	result := fmt.Sprintf("Feito por %s às %s.", actor.Name, core.InZone(now).Format("15:04"))
	var t core.ChatMessage
	if e.Store.Get(core.ChatMessageKind, msgID, &t) == nil && t.ChatID == chatID {
		t.Executed = append(t.Executed, core.ChatExecuted{N: n, Action: act.Action, By: actor.Name, Via: core.ViaChat, At: now.UTC().Format(time.RFC3339Nano), Result: result})
		e.Store.Put(core.ChatMessageKind, t.ID, t)
	}
	var c core.ChatDoc
	if e.Store.Get(core.ChatKind, chatID, &c) == nil && !c.Shared() {
		c.Actions++
		e.Store.Put(core.ChatKind, c.ID, c)
	}
	return e.addSystem(chatID, "Feito: "+done+" por você.")
}

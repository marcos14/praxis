package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/repoconfig"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

// Triage of the cards of the boards (decision 36). The controller captures, on a timer, the cards
// the filter of each product selects; each new card is an intake that waits for an agent, which
// reads it against the code of the product and grades it; the controller computes the score and
// a human approves (the card becomes a demand) or rejects. Nothing here writes to the provider:
// the decision and the order of the card go to the board later, when the write back of the
// product is on (writeback.go).
//
// A triage never takes the place of a demand: it runs one at a time, in a place of the limit of
// simultaneous demands that no demand in the queue took, with an account that analyzes. The
// products with the deep triage (decision 114, deeptriage.go) run several at once, in such places too.

// CardSource reads the cards of the board of a product (forge.Client).
type CardSource interface {
	Cards(ctx context.Context, p core.Product, token, filter string) (forge.CardList, error)
	CardDetails(ctx context.Context, p core.Product, token string, ids []int, fields ...string) (map[int]forge.Card, error)
}

const (
	// triageEvery is the time between two captures of the boards.
	triageEvery = 5 * time.Minute
	// triageQueueEvery is the time between two looks at the queue of the triage.
	triageQueueEvery = 10 * time.Second
	// captureTime bounds the calls to the provider of one capture.
	captureTime = 2 * time.Minute
)

// CaptureState is the latest capture of the board of a product, for the panel.
type CaptureState struct {
	At    string `json:"at"`
	Error string `json:"error,omitempty"`
	// Listed is how many cards the filter selected; Truncated: there were more than the limit.
	Listed    int  `json:"listed"`
	Truncated bool `json:"truncated,omitempty"`
	// Created and Updated are the cards that entered the triage and the ones that changed.
	Created int `json:"created"`
	Updated int `json:"updated"`
}

var (
	ErrTriageOff     = errors.New("a triagem de cards não está ligada neste produto")
	ErrIntakeRunning = errors.New("a triagem deste card está em andamento: aguarde terminar")
	ErrIntakeDecided = errors.New("este card já foi decidido")
	ErrIntakeMissing = errors.New("card em triagem não encontrado")
)

// Captures returns the latest capture of each product.
func (e *Engine) Captures() map[string]CaptureState {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]CaptureState{}
	for id, c := range e.captures {
		out[id] = c
	}
	return out
}

// cardIndex returns the intakes by the key of their card and the keys of the cards that are
// demands not cancelled (imported by hand, or approved in the triage). The caller holds mu.
func (e *Engine) cardIndex() (map[string]core.Intake, map[string]bool, error) {
	intakes, err := store.List[core.Intake](e.Store, "intake")
	if err != nil {
		return nil, nil, err
	}
	demands, err := store.List[core.Demand](e.Store, "demand")
	if err != nil {
		return nil, nil, err
	}
	known, taken := map[string]core.Intake{}, map[string]bool{}
	for _, in := range intakes {
		known[in.Card.Key()] = in
	}
	for _, d := range demands {
		if d.External != nil && d.Status != "cancelled" {
			taken[d.External.Key()] = true
		}
	}
	return known, taken, nil
}

// CaptureCards reads the board of a product now and brings to the triage the cards that are not
// there yet, and the changes of the ones that are.
func (e *Engine) CaptureCards(ctx context.Context, productID string) (CaptureState, error) {
	e.captureMu.Lock()
	defer e.captureMu.Unlock()
	state := CaptureState{At: core.Now()}
	secrets, err := e.capture(ctx, productID, &state)
	if err != nil {
		if len(secrets) > 0 {
			// An answer of the provider may repeat the token.
			err = errors.New(security.Redact(err.Error(), secrets...))
		}
		state.Error = err.Error()
	}
	e.mu.Lock()
	e.captures[productID] = state
	e.mu.Unlock()
	return state, err
}

// capture does the work of CaptureCards; it returns the values to mask in an error.
func (e *Engine) capture(ctx context.Context, productID string, state *CaptureState) ([]string, error) {
	var p core.Product
	if err := e.Store.Get("product", productID, &p); err != nil {
		return nil, errors.New("produto não encontrado")
	}
	if !p.Triaging() {
		return nil, ErrTriageOff
	}
	if e.Cards == nil {
		return nil, errors.New("a leitura de cards não está disponível neste controlador")
	}
	if p.CredentialID == "" {
		return nil, errors.New("o produto não tem credencial cadastrada: o token do Azure DevOps fica no cadastro do produto")
	}
	token, err := e.Vault.Get(p.CredentialID)
	if err != nil {
		return nil, errors.New("não foi possível ler a credencial do produto")
	}
	secrets := security.CredentialValues(token)
	ctx, cancel := context.WithTimeout(ctx, captureTime)
	defer cancel()
	list, err := e.Cards.Cards(ctx, p, token, p.Triage.Filter)
	if err != nil {
		return secrets, err
	}
	state.Listed, state.Truncated = len(list.Cards), list.Truncated
	// Read in full only what is new or changed: the listing brings the revision of each card.
	e.mu.Lock()
	known, taken, err := e.cardIndex()
	e.mu.Unlock()
	if err != nil {
		return secrets, err
	}
	want, listed, retag := []int{}, map[int]bool{}, map[string][]string{}
	for _, c := range list.Cards {
		listed[c.ID] = true
		key := core.CardKey("azure", p.ForgeURL, c.ID)
		in, ok := known[key]
		if taken[key] || ok && (in.ProductID != p.ID || in.Decided() && in.Status != core.IntakeConcluded || (c.Rev != 0 && c.Rev == in.Card.Rev)) {
			// The listing brings the tags: a card that is not read again keeps them as the board has them.
			if ok && in.ProductID == p.ID && !slices.Equal(in.Card.Tags, c.Tags) {
				retag[key] = c.Tags
			}
			continue
		}
		want = append(want, c.ID)
	}
	// A card a person imported (triageimport.go) may never be in the filter: it is read again while it
	// is open, so a change of it on the board reaches the triage as the change of any other does.
	outside := []int{}
	for key, in := range known {
		if in.Imported != nil && in.ProductID == p.ID && !listed[in.Card.ID] && !taken[key] && key == core.CardKey("azure", p.ForgeURL, in.Card.ID) && (!in.Decided() || in.Status == core.IntakeConcluded) {
			outside = append(outside, in.Card.ID)
		}
	}
	sort.Ints(outside)
	want = append(want, outside...)
	details := map[int]forge.Card{}
	fields, orderField := e.cardFields(p)
	for start := 0; start < len(want); start += forge.CardImportLimit {
		chunk, err := e.Cards.CardDetails(ctx, p, token, want[start:min(start+forge.CardImportLimit, len(want))], fields...)
		if err != nil {
			return secrets, err
		}
		for id, c := range chunk {
			details[id] = c
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	// The state may have changed while the provider answered.
	if known, taken, err = e.cardIndex(); err != nil {
		return secrets, err
	}
	// And so may the criteria: a save of the product rescores the cards under mu (rescore.go), so
	// the ones of now are the ones to apply.
	criteria := p.Triage.Criteria
	var current core.Product
	if e.Store.Get("product", p.ID, &current) == nil && current.Triage != nil {
		criteria = current.Triage.Criteria
	}
	// The tags of the cards that were not read again (decision 120). They are not part of the request:
	// nothing is triaged again, no event is written and the order of the lists stays.
	for key, tags := range retag {
		if in, ok := known[key]; ok && in.ProductID == p.ID && !slices.Equal(in.Card.Tags, tags) {
			in.Card.Tags = tags
			if err = e.Store.Put("intake", in.ID, in); err != nil {
				return secrets, err
			}
			known[key] = in
		}
	}
	for _, id := range want {
		c, found := details[id]
		if !found || strings.TrimSpace(c.Title) == "" {
			continue
		}
		card := intakeCard(p, c, orderField)
		if taken[card.Key()] {
			continue
		}
		now := core.Now()
		in, exists := known[card.Key()]
		if exists && !listed[id] && card.Rev != 0 && card.Rev == in.Card.Rev {
			// An imported card read again that did not change. A record of before decision 120 gets its tags.
			if in.ProductID == p.ID && !slices.Equal(in.Card.Tags, card.Tags) {
				in.Card.Tags = card.Tags
				if err = e.Store.Put("intake", in.ID, in); err != nil {
					return secrets, err
				}
			}
			continue
		}
		if !exists {
			in = core.Intake{ID: core.ID(), ProductID: p.ID, ProductName: p.Name, Card: card, Status: core.IntakeNew, QueuedAt: now, CreatedAt: now, UpdatedAt: now}
			if err = e.Store.Put("intake", in.ID, in); err != nil {
				return secrets, err
			}
			e.Store.Event(in.ID, "intake_captured", fmt.Sprintf("Card %d capturado do quadro do produto %s; aguarda a triagem.", card.ID, p.Name))
			state.Created++
			continue
		}
		// The triage in progress answers for the card it read: the change is taken at the next
		// capture. A reading older than the revision the Praxis wrote changes nothing.
		if in.ProductID != p.ID || in.Decided() && in.Status != core.IntakeConcluded || in.Status == core.IntakeRunning || (card.Rev != 0 && card.Rev < in.Card.Rev) {
			continue
		}
		old := in.Card
		if in.Status == core.IntakeConcluded {
			// Closed without a demand (decision 114): the text of now is what an approval would use, and the
			// card says it changed. Nothing goes back to the queue nor to the board by itself.
			card.Order = old.Order
			in.Card, in.UpdatedAt = card, now
			if old.Request() != card.Request() && !in.Stale {
				in.Stale = true
				state.Updated++
				e.Store.Event(in.ID, "intake_changed", fmt.Sprintf("O texto do card %d mudou no quadro depois da conclusão da triagem. O card continua concluído; “Triar de novo” refaz a triagem.", card.ID))
			}
			if err = e.Store.Put("intake", in.ID, in); err != nil {
				return secrets, err
			}
			continue
		}
		in.Card, in.ProductName, in.UpdatedAt = card, p.Name, now
		if orderField != "" {
			e.orderSeen(&in, orderField)
		} else {
			in.Card.Order = old.Order
		}
		switch {
		case old.Request() != card.Request():
			// Another request: what the triage answered no longer serves.
			in.Stale = in.Triage != nil
			if p.DeepTriaging() && in.Triage != nil && in.Triage.Deep {
				// The next round starts from the opinion there is and checks what changed (decision 114).
				if in.Deepen == nil {
					in.Deepen = &core.IntakeDeepen{RunID: in.Triage.RunID, At: now}
				}
				in.Deepen.CardChanged = true
			}
			if in.Status != core.IntakeNew {
				in.Status, in.Error, in.QueuedAt = core.IntakeNew, "", now
			}
			e.Store.Event(in.ID, "intake_changed", fmt.Sprintf("O texto do card %d mudou no quadro; a triagem será refeita.", card.ID))
		case in.Triage != nil && !sameFields(old.Fields, card.Fields):
			before := in.Triage.Score
			in.Triage.Refield(criteria, card.Fields)
			e.Store.Event(in.ID, "intake_regraded", fmt.Sprintf("Os campos do card %d mudaram no quadro: score de %s para %s.", card.ID, scoreText(before), scoreText(in.Triage.Score)))
		}
		if err = e.Store.Put("intake", in.ID, in); err != nil {
			return secrets, err
		}
		state.Updated++
	}
	return secrets, nil
}

// cardFields are the fields the triage of p reads of a card and, with the write back on, the field
// of the order of the backlog, which comes too: it says whether a person moved a card the Praxis
// ordered (writeback.go). The caller does not hold mu.
func (e *Engine) cardFields(p core.Product) (fields []string, orderField string) {
	fields = core.TriageFields(p)
	e.mu.Lock()
	if p.Writing() {
		orderField = e.knownOrderField(p)
	}
	e.mu.Unlock()
	if orderField != "" && !core.Contains(fields, orderField) {
		fields = append(fields, orderField)
	}
	return fields, orderField
}

// intakeCard is a card read in full as the triage keeps it.
func intakeCard(p core.Product, c forge.Card, orderField string) core.IntakeCard {
	const mark = "\n[…] (texto cortado na captura; o card tem o restante)"
	card := core.IntakeCard{Provider: "azure", Base: strings.TrimRight(p.ForgeURL, "/"), Project: c.Project, ID: c.ID, Type: c.Type, State: c.State, URL: c.URL, Rev: c.Rev,
		Title: c.Title, Description: core.CutText(c.Description, core.MaxCardText, mark), Acceptance: core.CutText(c.Acceptance, core.MaxCardText, mark), Fields: c.Fields, Tags: c.Tags}
	if orderField != "" {
		card.Order, card.Fields = splitOrder(c.Fields, orderField, core.TriageFields(p))
	}
	return card
}

// splitOrder takes the value of the order of the backlog out of the fields read of a card: it is
// not a field of a criterion (unless one names it), and its change is no change of the card.
func splitOrder(fields map[string]string, field string, criteria []string) (*float64, map[string]string) {
	raw, ok := fields[field]
	var order *float64
	if v, err := strconv.ParseFloat(raw, 64); ok && err == nil {
		order = &v
	}
	if core.Contains(criteria, field) || !ok {
		return order, fields
	}
	rest := map[string]string{}
	for k, v := range fields {
		if k != field {
			rest[k] = v
		}
	}
	if len(rest) == 0 {
		rest = nil
	}
	return order, rest
}

func sameFields(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// scoreText is a score as events show it.
func scoreText(v float64) string { return strings.Replace(fmt.Sprintf("%.1f", v), ".", ",", 1) }

// captureAll captures the board of every product whose triage is on.
func (e *Engine) captureAll(ctx context.Context) {
	products, err := store.List[core.Product](e.Store, "product")
	if err != nil {
		slog.Warn("triagem: produtos não lidos", "erro", err)
		return
	}
	for _, p := range products {
		if ctx.Err() != nil {
			return
		}
		if !p.Triaging() {
			continue
		}
		if _, err := e.CaptureCards(ctx, p.ID); err != nil && ctx.Err() == nil {
			slog.Warn("triagem: quadro não capturado", "produto", p.Name, "erro", err)
		}
	}
}

// recoverTriage puts back in the queue the cards whose triage the controller left in the middle.
func (e *Engine) recoverTriage() error {
	intakes, err := store.List[core.Intake](e.Store, "intake")
	if err != nil {
		return err
	}
	for _, in := range intakes {
		if in.Status != core.IntakeRunning {
			continue
		}
		in.Status, in.UpdatedAt = core.IntakeNew, core.Now()
		if err = e.Store.Put("intake", in.ID, in); err != nil {
			return err
		}
		e.Store.Event(in.ID, "recovery", "Triagem interrompida; o card voltou à fila.")
	}
	return nil
}

// triagesToday counts the triages of a product started in the last 24 hours. The first count of
// a run of the controller loads the ones the store recorded (loadTriageStarts): a restart does not
// reset the daily limit. The caller holds mu.
func (e *Engine) triagesToday(productID string) int {
	if !e.triageLoaded {
		e.loadTriageStarts()
	}
	limit := time.Now().Add(-24 * time.Hour)
	recent := e.triageStarts[productID][:0]
	for _, t := range e.triageStarts[productID] {
		if t.After(limit) {
			recent = append(recent, t)
		}
	}
	e.triageStarts[productID] = recent
	return len(recent)
}

// loadTriageStarts adds to the count of the daily limit the triages of the last 24 hours the
// store recorded: each one is a run of the stage of the triage of an intake (the run is recorded
// before the agent starts, so a triage that failed before it, copying the code, consumed no use of
// the account and does not count after a restart). It reads the runs once per run of the
// controller, before any triage of this run starts; after it, the count is kept in memory. A
// failed reading is tried again at the next count. The caller holds mu.
func (e *Engine) loadTriageStarts() {
	runs, err := store.List[core.Run](e.Store, "run")
	if err != nil {
		slog.Warn("triagem: limite diário sem as triagens anteriores", "erro", err)
		return
	}
	intakes, err := store.List[core.Intake](e.Store, "intake")
	if err != nil {
		slog.Warn("triagem: limite diário sem as triagens anteriores", "erro", err)
		return
	}
	product := map[string]string{}
	for _, in := range intakes {
		product[in.ID] = in.ProductID
	}
	since := time.Now().Add(-24 * time.Hour)
	for _, r := range runs {
		if r.Stage != core.Triage || product[r.DemandID] == "" {
			continue
		}
		started, err := time.Parse(time.RFC3339Nano, r.StartedAt)
		if err != nil || !started.After(since) {
			continue
		}
		e.triageStarts[product[r.DemandID]] = append(e.triageStarts[product[r.DemandID]], started)
	}
	e.triageLoaded = true
}

// triageTick starts the capture of the boards when it is due and, when no triage runs and a
// place of the limit of demands is free, the triage of the card that waits the longest. The
// caller holds mu.
func (e *Engine) triageTick(ctx context.Context, agents []core.Agent) {
	every := e.TriageEvery
	if every <= 0 {
		every = triageEvery
	}
	if e.Cards != nil && !e.capturing && time.Since(e.captured) >= every {
		e.capturing, e.captured = true, time.Now()
		e.wg.Add(1)
		go func() {
			defer e.wg.Done()
			e.captureAll(ctx)
			e.mu.Lock()
			e.capturing = false
			// What the capture brought is looked at in the next round.
			e.queueChecked = time.Time{}
			e.mu.Unlock()
		}()
	}
	if time.Since(e.queueChecked) < triageQueueEvery {
		return
	}
	e.queueChecked = time.Now()
	busy := map[string]bool{}
	// The triage of decision 36 runs one at a time in the installation; the deep ones, up to the limit
	// of each product.
	shallow, deep, vms := false, map[string]int{}, 0
	for _, a := range e.active {
		if a.deep {
			deep[a.triageOf]++
		} else if a.triage {
			shallow = true
		}
		if a.windows {
			vms++
		}
		busy[a.agent] = true
	}
	waits := map[string]string{}
	defer func() { e.triageWaits = waits }()
	intakes, err := store.List[core.Intake](e.Store, "intake")
	if err != nil {
		slog.Error("fila da triagem", "erro", err)
		return
	}
	queue := []core.Intake{}
	for _, in := range intakes {
		if in.Status == core.IntakeNew {
			queue = append(queue, in)
		}
	}
	sort.SliceStable(queue, func(i, j int) bool {
		if queue[i].QueuedAt != queue[j].QueuedAt {
			return queue[i].QueuedAt < queue[j].QueuedAt
		}
		return queue[i].ID < queue[j].ID
	})
	products := map[string]*core.Product{}
	for _, in := range queue {
		p, seen := products[in.ProductID]
		if !seen {
			var loaded core.Product
			if e.Store.Get("product", in.ProductID, &loaded) == nil && loaded.Triaging() && e.triagesToday(loaded.ID) < loaded.Triage.DailyLimit {
				p = &loaded
			}
			products[in.ProductID] = p
		}
		if p == nil {
			continue
		}
		if p.DeepTriaging() {
			if waits[p.ID] != "" {
				continue
			}
			if len(e.active) >= e.MaxConcurrent {
				waits[p.ID] = "aguarda uma vaga que nenhuma demanda ocupe"
				continue
			}
			if why := e.deepRoom(in, *p, deep[p.ID], vms); why != "" {
				waits[p.ID] = why
				continue
			}
			agent, ok := deepAgent(agents, *p, busy)
			if !ok {
				waits[p.ID] = "aguarda uma conta de análise livre"
				if p.Triage.Deep.Web() {
					waits[p.ID] = "aguarda uma conta Claude Code de análise livre (a internet da triagem só existe nela)"
				}
				continue
			}
			if !e.startDeep(ctx, in, *p, agent) {
				return
			}
			busy[agent.ID] = true
			deep[p.ID]++
			if p.Windows() {
				vms++
			}
			continue
		}
		if shallow || len(e.active) >= e.MaxConcurrent {
			continue
		}
		// The accounts that analyze triage, with the harness the product gives the analysis.
		agent, ok := Choose(agents, core.Demand{Stage: core.Analysis, StageHarness: p.StageHarness}, busy)
		if !ok {
			products[in.ProductID] = nil
			continue
		}
		runCtx, cancel := context.WithCancel(ctx)
		in.Status, in.Error, in.UpdatedAt = core.IntakeRunning, "", core.Now()
		if err = e.Store.Put("intake", in.ID, in); err != nil {
			cancel()
			return
		}
		e.active[in.ID] = active{agent: agent.ID, triage: true, cancel: cancel}
		e.triageStarts[p.ID] = append(e.triageStarts[p.ID], time.Now())
		e.Store.Event(in.ID, "triage_started", "Triagem iniciada · "+agent.Name)
		e.wg.Add(1)
		go func(in core.Intake, p core.Product, a core.Agent) {
			defer e.wg.Done()
			defer cancel()
			result, moved, err := e.triage(runCtx, in, p, a)
			e.finishTriage(runCtx, in.ID, a, result, err)
			if moved {
				// The product moved to another commit: the copies of the one before serve nobody.
				e.cleanSources()
			}
		}(in, *p, agent)
		shallow = true
	}
}

// startDeep starts the deep triage of a card; false: it could not be recorded. The caller holds mu.
func (e *Engine) startDeep(ctx context.Context, in core.Intake, p core.Product, a core.Agent) bool {
	d := deepDemand(in, p)
	selected := e.preselectDatabase(p, &d)
	runCtx, cancel := context.WithCancel(e.captureDemandEnvironment(ctx, p, d))
	in.Status, in.Error, in.UpdatedAt = core.IntakeRunning, "", core.Now()
	if err := e.Store.Put("intake", in.ID, in); err != nil {
		cancel()
		return false
	}
	e.active[in.ID] = active{agent: a.ID, triage: true, deep: true, triageOf: p.ID, windows: p.Windows(), cancel: cancel}
	e.triageStarts[p.ID] = append(e.triageStarts[p.ID], time.Now())
	message := "Triagem funda iniciada · " + a.Name
	if in.Deepen != nil {
		message += ", a partir do parecer anterior"
	}
	e.Store.Event(in.ID, "triage_started", message)
	if selected != "" {
		e.Store.Event(in.ID, "database_selected", databaseSelected(selected))
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer cancel()
		result, moved, err := e.deepTriage(runCtx, in, p, a, d)
		e.finishTriage(runCtx, in.ID, a, result, err)
		if moved {
			e.cleanSources()
		}
	}()
	return true
}

// finishTriage records the end of the triage of a card: triaged, failed or back to the queue.
func (e *Engine) finishTriage(ctx context.Context, id string, a core.Agent, result *core.TriageResult, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer delete(e.active, id)
	// The next card does not wait for the next look at the queue.
	e.queueChecked = time.Time{}
	var in core.Intake
	if e.Store.Get("intake", id, &in) != nil || in.Status != core.IntakeRunning {
		return
	}
	if by := e.active[id].stopped; by != "" && err != nil {
		// A person stopped it (StopIntake): it does not start again by itself, and nobody has to be told.
		in.Status, in.Error, in.UpdatedAt = core.IntakeFailed, stoppedText(by), core.Now()
		e.Store.Event(id, "triage_failed", "A triagem foi interrompida: "+in.Error)
		if err := e.Store.Put("intake", id, in); err != nil {
			slog.Error("persistência de card em triagem", "id", id, "erro", err)
		}
		return
	}
	switch {
	case err == nil:
		// The criteria may have changed in the registration while the agent worked: the score is the
		// one of the criteria of now (decision 39).
		var p core.Product
		missing := []string(nil)
		if e.Store.Get("product", in.ProductID, &p) == nil && p.Triage != nil {
			var now core.TriageResult
			if now, missing = core.Rescore(*result, p.Triage.Criteria, in.Card.Fields); len(missing) == 0 {
				result = &now
			}
		}
		in.Triage, in.Status, in.Stale, in.Error, in.Ungraded, in.Deepen = result, core.IntakeTriaged, false, "", nil, nil
		if result.Deep {
			// Without the summary: the text of the agent stays where the people of the triage read it.
			e.Store.Event(id, "triaged", deepDone(*result))
			in.Ungraded = missing
			in.Notice = &core.IntakeNotice{Kind: core.NoticeTriageReady, At: core.Now()}
			break
		}
		e.Store.Event(id, "triaged", fmt.Sprintf("Triagem concluída: score %s. Alternativa já existente: %s. %s", scoreText(result.Score), alternativeNames[result.Alternative.Exists], result.Summary))
		if len(missing) > 0 {
			e.requeueUngraded(&in, missing, fmt.Sprintf("Os critérios da triagem mudaram no cadastro do produto enquanto o agente trabalhava, e o parecer não tem nota para %s", strings.Join(missing, ", ")))
		} else {
			in.Notice = &core.IntakeNotice{Kind: core.NoticeTriageReady, At: core.Now()}
		}
	case ctx.Err() != nil:
		// The controller is stopping: nothing failed. The next start queues the card again (recoverTriage).
		return
	case errors.Is(err, runner.ErrNoResources):
		in.Status = core.IntakeNew
		e.Store.Event(id, "waiting", "O servidor ficou sem recursos para a VM da triagem; o card voltou à fila.")
	case credentialRefused(err):
		// The account leaves the draw until a person renews it (accounts.go); the card is not to blame.
		reason, _ := credentialInvalid(security.Redact(err.Error()))
		var p core.Product
		e.Store.Get("product", in.ProductID, &p)
		name := e.quarantine(a.ID, reason, nil, p)
		in.Status = core.IntakeNew
		e.Store.Event(id, "waiting", fmt.Sprintf("A credencial da conta %s foi recusada (%s); o card voltou à fila da triagem.", name, reason))
	case rateLimited(err):
		now := time.Now()
		_, until := usageLimit(security.Redact(err.Error()), now)
		name := e.pauseAccount(a.ID, until, now)
		in.Status = core.IntakeNew
		e.Store.Event(id, "waiting", fmt.Sprintf("A conta %s está sem cota até %s; o card voltou à fila da triagem.", name, core.ClockText(until, now)))
	default:
		in.Status, in.Error = core.IntakeFailed, security.Redact(err.Error())
		in.Notice = &core.IntakeNotice{Kind: core.NoticeTriageFailed, At: core.Now()}
		e.Store.Event(id, "triage_failed", "A triagem falhou: "+in.Error)
	}
	in.UpdatedAt = core.Now()
	if err := e.Store.Put("intake", id, in); err != nil {
		slog.Error("persistência de card em triagem", "id", id, "erro", err)
	}
}

// Names of the classification and of the nature of a deep triage.
var (
	className  = map[string]string{core.ClassCancel: "cancelar", core.ClassQuote: "orçar para o cliente", core.ClassBacklog: "mandar ao backlog"}
	natureName = map[string]string{core.NatureLegal: "atendimento legal", core.NatureImprove: "melhoria"}
)

// deepDone is the event of the end of a deep triage.
func deepDone(t core.TriageResult) string {
	text := fmt.Sprintf("Triagem funda concluída: score %s; sugestão: %s (%s)", scoreText(t.Score), className[t.Classification], natureName[t.Nature])
	if t.Gaps > 0 {
		text += fmt.Sprintf("; %d lacuna(s) declarada(s)", t.Gaps)
	}
	if t.Partial {
		text += "; entrega parcial, porque o tempo acabou"
	}
	return text + "."
}

var alternativeNames = map[string]string{core.AlternativeNo: "não", core.AlternativePartial: "em parte", core.AlternativeYes: "sim"}

// rateLimited reports an error of the harness saying the account has no use left for now (usageLimit,
// the same detection as the stages of the demands).
func rateLimited(err error) bool {
	ok, _ := usageLimit(security.Redact(err.Error()), time.Now())
	return fromAgent(err) && ok
}

// credentialRefused reports an error of the harness saying the provider refused the credential.
func credentialRefused(err error) bool {
	_, ok := credentialInvalid(security.Redact(err.Error()))
	return fromAgent(err) && ok
}

// triageSources are what the triage of a card of p reads: the product itself, first, and the
// sources of consultation every demand of it receives, all read-only under runner.SourcesMount
// (a source of compilation too: nothing is compiled here).
func triageSources(p core.Product) []core.Source {
	list := []core.Source{{ProductID: p.ID, Purpose: "O produto do card."}}
	for _, s := range p.Sources {
		if s.OnDemand() || s.ProductID == p.ID {
			continue
		}
		s.Use, s.Path = "", ""
		list = append(list, s)
	}
	return list
}

func sameSources(a, b []core.DemandSource) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if gitops.SourceKey(a[i]) != gitops.SourceKey(b[i]) {
			return false
		}
	}
	return true
}

// triage runs the triage of one card: the agent reads the card and the code, the controller
// validates the answer and computes the score. moved says that the product is at another commit
// than in the triage before it.
func (e *Engine) triage(parent context.Context, in core.Intake, p core.Product, a core.Agent) (result *core.TriageResult, moved bool, err error) {
	ctx, cancel := context.WithTimeout(parent, time.Duration(p.StageTimeoutMinutes)*stageMinute)
	defer cancel()
	defer func() {
		if err != nil && parent.Err() == nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			err = runner.StageLimit(p.StageTimeoutMinutes)
		}
	}()
	credential, err := e.Vault.Get(a.CredentialID)
	if err != nil {
		return nil, false, err
	}
	frozen, err := e.resolveSources(ctx, triageSources(p))
	if err != nil {
		return nil, false, err
	}
	moved = e.keepTriageSources(in.ID, p.ID, frozen)
	copies := []runner.SourceCopy{}
	for _, s := range frozen {
		c, err := e.triageSource(ctx, s)
		if err != nil {
			return nil, moved, err
		}
		copies = append(copies, c)
	}
	// What weighs in this product, in words, comes from its repository, at the commit read.
	guide, warning, err := repoconfig.ReadText(ctx, e.Git.SourceRepo(frozen[0]), frozen[0].Commit, core.TriageGuideFile)
	if err != nil {
		return nil, moved, err
	}
	if warning != "" {
		e.Store.Event(in.ID, "triage_guide", "Orientação da triagem ignorada: "+warning)
	}
	r := core.Run{ID: core.ID(), DemandID: in.ID, Stage: core.Triage, AgentID: a.ID, Harness: a.Harness, Iteration: 1, Status: "running", InputSHA: frozen[0].Commit, StartedAt: core.Now(), Checks: []core.CheckResult{}}
	if err = e.Store.Put("run", r.ID, r); err != nil {
		return nil, moved, err
	}
	defer func() {
		r.FinishedAt = core.Now()
		if err != nil {
			if parent.Err() == nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
				err = runner.StageLimit(p.StageTimeoutMinutes)
			}
			r.Status, r.Error = "failed", security.Redact(err.Error())
		}
		if saveErr := e.Store.Put("run", r.ID, r); saveErr != nil && err == nil {
			result, err = nil, saveErr
		}
	}()
	// An empty scratch folder: the code is in the sources, read-only, and nothing written here is kept.
	workspace := filepath.Join(e.Root, "runs", r.ID, "workspace")
	defer discardCopies(filepath.Join(e.Root, "runs", r.ID))
	if err = os.MkdirAll(workspace, 0777); err != nil {
		return nil, moved, err
	}
	os.Chmod(workspace, 0777)
	// Always a Linux container, also for a Windows product: the triage only reads. It gets no
	// test environment, no gate and no attachment.
	reader := p
	reader.Platform, reader.VMImage, reader.SetupCommand, reader.Checks = "linux", "", "", nil
	d := core.Demand{ID: in.ID, ProductID: p.ID, Product: reader, Title: in.Card.Title, Kind: core.Improvement, Stage: core.Analysis}
	req := runner.Request{Demand: d, Run: r, Agent: a.ForRole(r.Stage), Credential: credential, Workspace: workspace, Prompt: runner.TriagePrompt(in, p, p.Triage.Criteria, copies, guide), Sources: copies}
	res, err := e.Runner.Execute(ctx, req)
	if res.RefreshedCredential != "" {
		if _, saveErr := e.Vault.Put(a.CredentialID, res.RefreshedCredential); saveErr != nil {
			return nil, moved, saveErr
		}
	}
	if err != nil {
		// Only this error says something of the account (accounts.go).
		return nil, moved, &agentError{err}
	}
	if err = core.ValidateReport(core.Improvement, core.Triage, res.Report); err != nil {
		return nil, moved, err
	}
	r.Report, r.Status = &res.Report, res.Report.Verdict
	if res.Report.Verdict != "passed" {
		return nil, moved, errors.New("o agente não avaliou o card: " + res.Report.Summary)
	}
	grades, score, err := core.ScoreTriage(p.Triage.Criteria, res.Report.Triage, in.Card.Fields)
	if err != nil {
		return nil, moved, errors.New("parecer inválido: " + err.Error())
	}
	impacted, findings := triageImpacted(res.Report, frozen)
	return &core.TriageResult{RunID: r.ID, AgentID: a.ID, At: core.Now(), Commit: frozen[0].Commit, Summary: strings.TrimSpace(res.Report.Summary), Alternative: res.Report.Triage.Alternative, Grades: grades, Score: score, Impacted: impacted, Findings: findings}, moved, nil
}

// keepTriageSources records the copies the triage of a card reads, so the cleaning leaves them, and
// reports whether the product moved to another commit since the triage before it.
func (e *Engine) keepTriageSources(id, productID string, frozen []core.DemandSource) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	before, had := e.triageKept[productID]
	e.triageKept[productID] = frozen
	if a, ok := e.active[id]; ok {
		a.sources = frozen
		e.active[id] = a
	}
	return had && !sameSources(before, frozen)
}

// triageSource is the read-only copy of a source of a triage, with its guide.
func (e *Engine) triageSource(ctx context.Context, s core.DemandSource) (runner.SourceCopy, error) {
	token := ""
	var source core.Product
	if e.Store.Get("product", s.ProductID, &source) == nil {
		token, _ = e.Vault.Get(source.CredentialID)
	}
	dir, err := e.Git.SourceCopy(ctx, s, token)
	if err != nil {
		return runner.SourceCopy{}, fmt.Errorf("código de %s: %s", s.Slug, security.Redact(err.Error(), token))
	}
	guide, _, err := repoconfig.ReadGuide(ctx, e.Git.SourceRepo(s), s.Commit)
	if err != nil {
		return runner.SourceCopy{}, fmt.Errorf("código de %s: %w", s.Slug, err)
	}
	return runner.SourceCopy{DemandSource: s, Dir: dir, Guide: guide}, nil
}

// triageImpacted splits what a triage says of other products: only the ones the agent received count
// as impacted; anything else is a finding.
func triageImpacted(report core.Report, frozen []core.DemandSource) ([]core.Impacted, []string) {
	findings := append([]string{}, report.Findings...)
	impacted := []core.Impacted{}
	for _, i := range report.Triage.Impacted {
		slug := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(i.Product), runner.SourcesMount+"/"), "@"))
		listed := false
		for _, s := range frozen[1:] {
			listed = listed || s.Slug == slug
		}
		if listed {
			impacted = append(impacted, core.Impacted{Product: slug, Reason: strings.TrimSpace(i.Reason)})
		} else if slug != frozen[0].Slug {
			findings = append(findings, fmt.Sprintf("Produto impactado fora das fontes do produto (%s): %s", i.Product, i.Reason))
		}
	}
	return impacted, findings
}

// intake reads a card in triage for a human action; the caller holds mu.
func (e *Engine) intake(id string) (core.Intake, error) {
	var in core.Intake
	if err := e.Store.Get("intake", id, &in); err != nil {
		return in, ErrIntakeMissing
	}
	if in.Status == core.IntakeRunning {
		return in, ErrIntakeRunning
	}
	return in, nil
}

// cleanDecision trims the text of a human decision about a card.
func cleanDecision(text string, required bool) (string, error) {
	text = strings.TrimSpace(text)
	if (required && text == "") || len([]rune(text)) > core.MaxDecisionText {
		return text, fmt.Errorf("escreva a justificativa (até %d caracteres)", core.MaxDecisionText)
	}
	return text, nil
}

// ApproveIntake approves a card: create makes its demand (with the score of the triage, when
// there is one) and the card records it. A card may be approved without waiting for its triage.
func (e *Engine) ApproveIntake(id, text, by string, create func(core.Intake) (core.Demand, error)) (core.Intake, core.Demand, error) {
	text, err := cleanDecision(text, false)
	if err != nil {
		return core.Intake{}, core.Demand{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	in, err := e.intake(id)
	if err != nil {
		return in, core.Demand{}, err
	}
	// A deep triage concluded without a demand may still be released (decision 114).
	if in.Decided() && in.Status != core.IntakeConcluded {
		return in, core.Demand{}, ErrIntakeDecided
	}
	d, err := create(in)
	if err != nil {
		return in, d, err
	}
	now := core.Now()
	in.Status, in.Error, in.DemandID, in.UpdatedAt = core.IntakeApproved, "", d.ID, now
	in.Decision = &core.IntakeDecision{Approved: true, By: by, At: now, Text: text}
	// Decided: nothing to announce, and what brought it back here is in the history.
	in.Notice, in.Ungraded, in.Returned = nil, nil, nil
	dropDecisionWrite(&in) // of the conclusion, when there was one
	// The demand keeps what the triage said: its analysis starts from it (decision 38).
	var stored core.Demand
	if e.Store.Get("demand", d.ID, &stored) == nil && stored.Triage == nil {
		stored.Triage = core.TriageOriginOf(in)
		if err = e.Store.Put("demand", d.ID, stored); err != nil {
			return in, d, err
		}
		d = stored
	}
	var p core.Product
	if e.Store.Get("product", in.ProductID, &p) == nil {
		e.decisionWrite(&in, p, approvalComment(in, d, by, text))
	}
	if err = e.Store.Put("intake", id, in); err != nil {
		return in, d, err
	}
	message := "Card aprovado por " + by + ": virou a demanda " + d.ID + "."
	if text != "" {
		message += " " + text
	}
	return in, d, e.Store.Event(id, "intake_approved", message)
}

// RejectIntake rejects a card, with the reason the requester will read.
func (e *Engine) RejectIntake(id, text, by string) (core.Intake, error) {
	text, err := cleanDecision(text, true)
	if err != nil {
		return core.Intake{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	in, err := e.intake(id)
	if err != nil {
		return in, err
	}
	if in.Decided() {
		return in, ErrIntakeDecided
	}
	now := core.Now()
	in.Status, in.Error, in.UpdatedAt = core.IntakeRejected, "", now
	in.Decision = &core.IntakeDecision{By: by, At: now, Text: text}
	in.Notice, in.Ungraded, in.Returned = nil, nil, nil
	var p core.Product
	if e.Store.Get("product", in.ProductID, &p) == nil {
		e.decisionWrite(&in, p, rejectionComment(in, by, text), core.TagRejected)
	}
	if err = e.Store.Put("intake", id, in); err != nil {
		return in, err
	}
	return in, e.Store.Event(id, "intake_rejected", "Card rejeitado por "+by+": "+text)
}

// Retriage puts a card back in the queue of the triage: one already triaged, one whose triage
// failed, or a rejected one a human reopens. An approved card is a demand and stays one.
func (e *Engine) Retriage(id, by string) (core.Intake, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	in, err := e.intake(id)
	if err != nil {
		return in, err
	}
	switch in.Status {
	case core.IntakeApproved:
		return in, errors.New("este card já virou demanda")
	case core.IntakeNew:
		return in, errors.New("este card já está na fila da triagem")
	}
	message := "Nova triagem pedida por " + by + "."
	if in.Status == core.IntakeRejected || in.Status == core.IntakeConcluded {
		message = "Card reaberto por " + by + "; volta à triagem."
	}
	if dropDecisionWrite(&in) {
		message += " O que a decisão anterior ainda tinha a escrever no card foi descartado."
	}
	now := core.Now()
	in.Status, in.Error, in.Decision, in.QueuedAt, in.UpdatedAt = core.IntakeNew, "", nil, now, now
	in.Stale = in.Triage != nil
	// From scratch: what was asked to deepen goes with the opinion it was about.
	in.Notice, in.Ungraded, in.Deepen = nil, nil, nil
	if err = e.Store.Put("intake", id, in); err != nil {
		return in, err
	}
	e.queueChecked = time.Time{}
	return in, e.Store.Event(id, "retriage", message)
}

// GradeIntake replaces grades the agent gave by the ones of a human, with the reason, and
// recomputes the score.
func (e *Engine) GradeIntake(id string, grades map[string]int, reason, by string) (core.Intake, error) {
	reason, err := cleanDecision(reason, true)
	if err != nil {
		return core.Intake{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	in, err := e.intake(id)
	if err != nil {
		return in, err
	}
	if in.Decided() {
		return in, ErrIntakeDecided
	}
	if in.Triage == nil || in.Status != core.IntakeTriaged {
		return in, errors.New("o card ainda não tem uma triagem concluída")
	}
	before := in.Triage.Score
	if err = in.Triage.ChangeGrades(grades, reason, by); err != nil {
		return in, err
	}
	in.UpdatedAt = core.Now()
	if err = e.Store.Put("intake", id, in); err != nil {
		return in, err
	}
	return in, e.Store.Event(id, "intake_graded", fmt.Sprintf("Notas alteradas por %s: score de %s para %s. %s", by, scoreText(before), scoreText(in.Triage.Score), reason))
}

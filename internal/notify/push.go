package notify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

// The devices of the people and what goes to them (decision 41, phase 1.5; docs/COORDENADOR.md 8.3
// and 8.6). A device is a subscription a browser gave (the endpoint and the keys, a secret kept in
// the vault, never returned by the API); the document keeps only what the screen "Meus aparelhos"
// shows. Only questions become a push, and few of them: one alert every few minutes per person
// (Settings.PushEvery), the questions that come meanwhile wait and go together in the next one; an
// update of a question already on the device replaces it without a sound; the answer replaces it too.

// Kinds of the documents of the devices and of the queue of each person.
const (
	DeviceKind    = "push_device"
	pushQueueKind = "push_queue"
)

// MaxDevices bounds the devices of one person.
const MaxDevices = 10

// GroupWindow is the least time between two alerts of a person, whatever the ceiling: the questions
// of the same product in less than it become one notification.
const GroupWindow = 2 * time.Minute

// MinimalText is the whole notification with PRAXIS_PUSH_MINIMAL=1.
const MinimalText = "Uma decisão aguarda você no Praxis"

// Device is one device of a person as the screen shows it; the subscription is in the vault.
type Device struct {
	ID      string `json:"id"`
	UserID  string `json:"user_id"`
	Name    string `json:"name"`
	Browser string `json:"browser"`
	// Fingerprint is the SHA-256 of the endpoint: the same browser registering again finds its
	// device by it. It sends nothing.
	Fingerprint string `json:"fingerprint"`
	CreatedAt   string `json:"created_at"`
	LastOKAt    string `json:"last_ok_at,omitempty"`
	// LastError is the latest failure in words ("o serviço de avisos está indisponível (503)"); it
	// never names the endpoint.
	LastError   string `json:"last_error,omitempty"`
	LastErrorAt string `json:"last_error_at,omitempty"`
}

func secretOf(deviceID string) string { return "push_device:" + deviceID }

// Fingerprint is the fingerprint of an endpoint.
func Fingerprint(endpoint string) string {
	sum := sha256.Sum256([]byte(endpoint))
	return hex.EncodeToString(sum[:])
}

// Message is one notification for one person, as the engine writes it (engine.PushMessage): the
// question, its update without sound (Silent), its end (Closed) or the summary of the morning.
type Message struct {
	UserID      string `json:"user_id"`
	QuestionID  string `json:"question_id,omitempty"`
	Tag         string `json:"tag,omitempty"`
	Product     string `json:"product,omitempty"`
	ProductID   string `json:"product_id,omitempty"`
	Body        string `json:"body"`
	URL         string `json:"url"`
	QuickAction string `json:"quick_action,omitempty"`
	Silent      bool   `json:"silent,omitempty"`
	Closed      bool   `json:"closed,omitempty"`
	Morning     bool   `json:"morning,omitempty"`
	// Since is when a question started to wait in the queue of the person.
	Since string `json:"since,omitempty"`
}

// queue is what the ceiling of one person keeps, in the store so a restart loses nothing: the latest
// alert, the questions waiting for the next one and the questions on the devices one by one (an
// update or an answer replaces them; a question that went in a group has nothing to replace).
type queue struct {
	UserID    string            `json:"user_id"`
	LastAlert string            `json:"last_alert,omitempty"`
	Pending   []Message         `json:"pending,omitempty"`
	Shown     map[string]string `json:"shown,omitempty"`
}

// Pusher delivers the notifications to the devices of the people.
type Pusher struct {
	Store *store.Store
	Vault SecretStore
	Web   WebPush
	// Minimal: PRAXIS_PUSH_MINIMAL=1, only MinimalText leaves the network, and no button acts.
	Minimal bool
	// Every is the ceiling of alerts per person (Settings.PushEvery); nil: 10 minutes.
	Every func() time.Duration
	Clock func() time.Time
	// Delivered records on a question how many devices of a person received it, when it went later
	// (in the next group).
	Delivered func(questionID, userID string, devices int)

	mu    sync.Mutex // the queues
	devMu sync.Mutex // the documents of the devices
	wait  map[string]time.Time
}

func (p *Pusher) now() time.Time {
	if p.Clock != nil {
		return p.Clock()
	}
	return time.Now()
}

func (p *Pusher) every() time.Duration {
	d := 10 * time.Minute
	if p.Every != nil {
		d = p.Every()
	}
	return max(d, GroupWindow)
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parse(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

// Devices are the devices of a person, oldest first.
func Devices(s *store.Store, userID string) ([]Device, error) {
	all, err := store.List[Device](s, DeviceKind)
	if err != nil {
		return nil, err
	}
	out := []Device{}
	for _, d := range all {
		if d.UserID == userID {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt < out[j].CreatedAt })
	return out, nil
}

// CountDevices are how many devices each person has.
func CountDevices(s *store.Store) map[string]int {
	out := map[string]int{}
	all, _ := store.List[Device](s, DeviceKind)
	for _, d := range all {
		out[d.UserID]++
	}
	return out
}

// RemoveDevice deletes a device and its subscription.
func RemoveDevice(s *store.Store, vault SecretStore, d Device) error {
	if vault != nil {
		if err := vault.Delete(secretOf(d.ID)); err != nil {
			return err
		}
	}
	return s.Delete(DeviceKind, d.ID)
}

// RemoveDevices deletes every device of a person (a user disabled or removed, or the administrator
// of the users asking) and the queue of the person; it returns how many.
func RemoveDevices(s *store.Store, vault SecretStore, userID string) (int, error) {
	list, err := Devices(s, userID)
	if err != nil {
		return 0, err
	}
	for _, d := range list {
		if err := RemoveDevice(s, vault, d); err != nil {
			return 0, err
		}
	}
	return len(list), s.Delete(pushQueueKind, userID)
}

// Register keeps the subscription of a browser for the person: the same browser (the same endpoint,
// or the endpoint it replaced) updates its device and keeps its name; a browser that another person
// had registered passes to this one, which is who signed in on it now.
func (p *Pusher) Register(userID, name, browser string, s Subscription, old string) (Device, error) {
	if err := ValidateEndpoint(s.Endpoint, p.hosts()); err != nil {
		return Device{}, err
	}
	if err := s.CheckKeys(); err != nil {
		return Device{}, err
	}
	name = strings.Join(strings.Fields(name), " ")
	if utf8.RuneCountInString(name) > 60 {
		return Device{}, errors.New("nome do aparelho: até 60 caracteres")
	}
	p.devMu.Lock()
	defer p.devMu.Unlock()
	all, err := store.List[Device](p.Store, DeviceKind)
	if err != nil {
		return Device{}, err
	}
	fp, oldFP := Fingerprint(s.Endpoint), ""
	if old != "" {
		oldFP = Fingerprint(old)
	}
	var dev *Device
	mine := 0
	for i := range all {
		d := &all[i]
		switch {
		case d.Fingerprint == fp && d.UserID != userID:
			if err := RemoveDevice(p.Store, p.Vault, *d); err != nil {
				return Device{}, err
			}
			continue
		case d.UserID == userID && (d.Fingerprint == fp || (oldFP != "" && d.Fingerprint == oldFP)):
			if dev == nil {
				dev = d
				continue
			}
			// A second device of the same browser (the old endpoint and the new one): one is kept.
			if err := RemoveDevice(p.Store, p.Vault, *d); err != nil {
				return Device{}, err
			}
			continue
		}
		if d.UserID == userID {
			mine++
		}
	}
	if dev == nil {
		if mine >= MaxDevices {
			return Device{}, fmt.Errorf("você já tem %d aparelhos; remova um antes de ativar outro", MaxDevices)
		}
		dev = &Device{ID: core.ID(), UserID: userID, CreatedAt: core.Now()}
	}
	if name != "" {
		dev.Name = name
	}
	if browser != "" {
		dev.Browser = browser
	}
	if dev.Name == "" {
		dev.Name = dev.Browser
	}
	if dev.Name == "" {
		dev.Name = "Aparelho"
	}
	dev.Fingerprint, dev.LastError, dev.LastErrorAt = fp, "", ""
	sub, _ := json.Marshal(s)
	if _, err := p.Vault.Put(secretOf(dev.ID), string(sub)); err != nil {
		return Device{}, err
	}
	if err := p.Store.Put(DeviceKind, dev.ID, *dev); err != nil {
		return Device{}, err
	}
	return *dev, nil
}

func (p *Pusher) hosts() []string {
	if p.Web.Hosts == nil {
		return DefaultPushHosts
	}
	return p.Web.Hosts
}

// device reads one device of a person.
func (p *Pusher) device(userID, id string) (Device, error) {
	var d Device
	if err := p.Store.Get(DeviceKind, id, &d); err != nil || d.UserID != userID {
		return Device{}, ErrNoDevice
	}
	return d, nil
}

// ErrNoDevice: the device does not exist or is of another person.
var ErrNoDevice = errors.New("aparelho não encontrado")

// Remove deletes one device of the person.
func (p *Pusher) Remove(userID, id string) error {
	p.devMu.Lock()
	defer p.devMu.Unlock()
	d, err := p.device(userID, id)
	if err != nil {
		return err
	}
	return RemoveDevice(p.Store, p.Vault, d)
}

// Test sends a test notification to one device of the person and says how it went.
func (p *Pusher) Test(ctx context.Context, userID, id string) error {
	d, err := p.device(userID, id)
	if err != nil {
		return err
	}
	body := "Teste: os avisos do Praxis chegam neste aparelho."
	if p.Minimal {
		body = "Teste do Praxis."
	}
	n, err := p.deliver(ctx, []Device{d}, notification{Title: "Praxis", Body: body, Tag: "praxis-test", URL: "/#/sua-vez", Actions: []button{}}, SendOptions{TTL: 300, Urgency: "high", Topic: "praxis-test"})
	if n == 0 && err == nil {
		err = errors.New("o aviso de teste não chegou ao serviço de avisos")
	}
	return err
}

// notification is what the service worker shows (web/sw.js, event push).
type notification struct {
	Title    string   `json:"title"`
	Body     string   `json:"body"`
	Tag      string   `json:"tag,omitempty"`
	URL      string   `json:"url"`
	Silent   bool     `json:"silent,omitempty"`
	Question string   `json:"question,omitempty"`
	Act      string   `json:"act,omitempty"`
	Done     string   `json:"done,omitempty"`
	Actions  []button `json:"actions"`
}

type button struct {
	Action string `json:"action"`
	Title  string `json:"title"`
}

// doneTexts are the notifications after the button of a safe action worked.
var doneTexts = map[string]string{core.ActApplyLimits: "Feito: limites aplicados", core.ActResume: "Feito: demanda retomada", core.ActRefreshSources: "Feito: fontes atualizadas", core.ActPause: "Feito: demanda pausada"}

// notificationOf is the notification of one message: "Praxis · product" and the body the engine
// wrote; the button "Aplicar recomendação" only for an action of the class safe (and never in the
// minimal mode, where the person would not read what it applies), "Abrir" always.
func (p *Pusher) notificationOf(m Message) notification {
	n := notification{Title: "Praxis", Body: m.Body, Tag: m.Tag, URL: m.URL, Silent: m.Silent || m.Closed, Actions: []button{}}
	if m.Product != "" {
		n.Title = "Praxis · " + m.Product
	}
	if n.URL == "" {
		n.URL = "/#/sua-vez"
	}
	if p.Minimal {
		n.Title, n.Body = "Praxis", MinimalText
		switch {
		case m.Closed:
			n.Body = "Esta decisão já foi tomada no Praxis."
		case m.Morning:
			n.Body = "Decisões aguardam você no Praxis"
		}
	}
	if m.Closed {
		return n
	}
	if m.QuickAction != "" && core.RiskOf(m.QuickAction) == core.RiskSafe && m.QuestionID != "" && !p.Minimal {
		n.Question, n.Act = m.QuestionID, m.QuickAction
		n.Done = doneTexts[m.QuickAction]
		if n.Done == "" {
			n.Done = "Feito: recomendação aplicada"
		}
		n.Actions = append(n.Actions, button{"apply", "Aplicar recomendação"})
	}
	n.Actions = append(n.Actions, button{"open", "Abrir"})
	return n
}

func (p *Pusher) load(userID string) queue {
	var q queue
	if p.Store.Get(pushQueueKind, userID, &q) != nil {
		q = queue{UserID: userID}
	}
	if q.Shown == nil {
		q.Shown = map[string]string{}
	}
	return q
}

func (p *Pusher) save(q queue, now time.Time) {
	for tag, at := range q.Shown {
		if now.Sub(parse(at)) > 72*time.Hour {
			delete(q.Shown, tag)
		}
	}
	if err := p.Store.Put(pushQueueKind, q.UserID, q); err != nil {
		slog.Warn("fila de avisos não gravada", "erro", err)
	}
}

// Push takes one message of the engine (engine.Pusher). It returns how many devices received it now;
// zero when it waits for the next alert of the person (Delivered says it later), when it replaces
// nothing on the device, or when the person has no device: the panel is the way, as before.
func (p *Pusher) Push(ctx context.Context, m Message) (int, error) {
	if m.UserID == "" {
		return 0, nil
	}
	// Without a device the panel is the way, as before: nothing is kept for a later alert.
	if list, err := Devices(p.Store, m.UserID); err == nil && len(list) == 0 {
		return 0, nil
	}
	now := p.now()
	p.mu.Lock()
	q := p.load(m.UserID)
	at := func(tag string) int {
		for i, x := range q.Pending {
			if tag != "" && x.Tag == tag {
				return i
			}
		}
		return -1
	}
	switch {
	case m.Closed:
		// A question still waiting goes out of the queue; one on the device is replaced by its end,
		// without sound; one that went in a group has nothing to replace.
		if i := at(m.Tag); i >= 0 {
			q.Pending = append(q.Pending[:i], q.Pending[i+1:]...)
			p.save(q, now)
			p.mu.Unlock()
			return 0, nil
		}
		if _, ok := q.Shown[m.Tag]; !ok || m.Tag == "" {
			p.mu.Unlock()
			return 0, nil
		}
		delete(q.Shown, m.Tag)
		p.save(q, now)
		p.mu.Unlock()
		return p.send(ctx, m.UserID, p.notificationOf(m), SendOptions{TTL: 0, Urgency: "normal", Topic: topic(m.Tag)})
	case m.Silent:
		// The recommendation arrived: the question waiting takes it; the one on the device is
		// replaced without sound.
		if i := at(m.Tag); i >= 0 {
			m.Silent, m.Since = false, q.Pending[i].Since
			q.Pending[i] = m
			p.save(q, now)
			p.mu.Unlock()
			return 0, nil
		}
		if _, ok := q.Shown[m.Tag]; !ok {
			p.mu.Unlock()
			return 0, nil
		}
		p.mu.Unlock()
		return p.send(ctx, m.UserID, p.notificationOf(m), SendOptions{TTL: 3600, Urgency: "normal", Topic: topic(m.Tag)})
	case m.Morning:
		// The summary of the morning carries the questions still waiting in the queue.
		waiting := q.Pending
		q.Pending, q.LastAlert = nil, stamp(now)
		p.save(q, now)
		p.mu.Unlock()
		n, err := p.send(ctx, m.UserID, p.notificationOf(m), SendOptions{TTL: 4 * 3600, Urgency: "normal", Topic: "praxis-morning"})
		p.delivered(waiting, m.UserID, n)
		return n, err
	}
	if i := at(m.Tag); i >= 0 {
		m.Since = q.Pending[i].Since
		q.Pending[i] = m
		p.save(q, now)
		p.mu.Unlock()
		return 0, nil
	}
	if len(q.Pending) > 0 || now.Sub(parse(q.LastAlert)) < p.every() {
		m.Since = stamp(now)
		q.Pending = append(q.Pending, m)
		p.save(q, now)
		p.mu.Unlock()
		return 0, nil
	}
	q.LastAlert = stamp(now)
	if m.Tag != "" {
		q.Shown[m.Tag] = stamp(now)
	}
	p.save(q, now)
	p.mu.Unlock()
	return p.send(ctx, m.UserID, p.notificationOf(m), SendOptions{TTL: 3600, Urgency: "high", Topic: topic(m.Tag)})
}

// Flush sends, to each person whose ceiling passed, the questions that waited: one as itself,
// several as one notification that opens "Sua vez" (of the product, when all are of one).
func (p *Pusher) Flush(ctx context.Context) {
	now := p.now()
	queues, err := store.List[queue](p.Store, pushQueueKind)
	if err != nil {
		return
	}
	for _, q := range queues {
		if len(q.Pending) == 0 || now.Sub(parse(q.LastAlert)) < p.every() {
			continue
		}
		p.mu.Lock()
		q = p.load(q.UserID)
		if len(q.Pending) == 0 || now.Sub(parse(q.LastAlert)) < p.every() {
			p.mu.Unlock()
			continue
		}
		waiting := q.Pending
		q.Pending, q.LastAlert = nil, stamp(now)
		var n notification
		opts := SendOptions{TTL: 3600, Urgency: "high", Topic: "praxis-group"}
		if len(waiting) == 1 {
			n = p.notificationOf(waiting[0])
			opts.Topic = topic(waiting[0].Tag)
			if waiting[0].Tag != "" {
				q.Shown[waiting[0].Tag] = stamp(now)
			}
		} else {
			n = p.group(waiting)
		}
		p.save(q, now)
		p.mu.Unlock()
		sent, err := p.send(ctx, q.UserID, n, opts)
		if err != nil {
			slog.Warn("avisos agrupados não entregues", "erro", err)
		}
		p.delivered(waiting, q.UserID, sent)
	}
}

// group is the notification of several questions: "3 demandas do Portal Web aguardam decisão".
func (p *Pusher) group(list []Message) notification {
	products, ids := []string{}, map[string]bool{}
	byName := map[string]int{}
	reviews := 0
	for _, m := range list {
		if strings.HasPrefix(m.URL, "/#/rooms/") {
			reviews++
		}
		if _, ok := byName[m.Product]; !ok {
			products = append(products, m.Product)
		}
		byName[m.Product]++
		ids[m.ProductID] = true
	}
	n := notification{Title: "Praxis", Tag: "praxis-group", URL: "/#/sua-vez", Actions: []button{{"open", "Abrir"}}}
	if len(products) == 1 && products[0] != "" {
		n.Title = "Praxis · " + products[0]
		n.Body = fmt.Sprintf("%d demandas do %s aguardam decisão.", len(list), products[0])
		for id := range ids {
			if id != "" {
				n.URL = "/#/demands?produto=" + id
			}
		}
	} else {
		parts := []string{}
		for _, name := range products {
			if name == "" {
				name = "outro produto"
			}
			parts = append(parts, fmt.Sprintf("%d de %s", byName[name], name))
		}
		n.Body = fmt.Sprintf("%d demandas aguardam decisão: %s.", len(list), core.Names(parts))
	}
	// Reviews may belong to running or ended demands. Their pending inbox is on
	// Sua vez, not in the product's stopped-demand filter. Keep mixed groups there
	// too, without copying any discussion text into the external notification.
	if reviews > 0 {
		n.URL = "/#/sua-vez"
		if reviews == len(list) {
			n.Body = fmt.Sprintf("%d pedidos de revisão aguardam resposta em Sua vez.", reviews)
		} else {
			n.Body = fmt.Sprintf("%d avisos aguardam sua atenção em Sua vez, incluindo pedidos de revisão.", len(list))
		}
	}
	if p.Minimal {
		n.Title, n.Body, n.URL = "Praxis", "Decisões aguardam você no Praxis", "/#/sua-vez"
	}
	return n
}

func (p *Pusher) delivered(list []Message, userID string, n int) {
	if p.Delivered == nil || n == 0 {
		return
	}
	for _, m := range list {
		if m.QuestionID != "" {
			p.Delivered(m.QuestionID, userID, n)
		}
	}
}

// Run sends what waited, every few seconds, until ctx ends.
func (p *Pusher) Run(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			p.Flush(ctx)
		}
	}
}

// topic is the Topic of a push (RFC 8030: up to 32 characters of base64url): the tag when it fits.
func topic(tag string) string {
	if tag == "" || len(tag) > 32 || strings.Trim(tag, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_") != "" {
		return ""
	}
	return tag
}

// send delivers a notification to every device of the person.
func (p *Pusher) send(ctx context.Context, userID string, n notification, o SendOptions) (int, error) {
	list, err := Devices(p.Store, userID)
	if err != nil || len(list) == 0 {
		return 0, err
	}
	return p.deliver(ctx, list, n, o)
}

// deliver posts to each device: a device whose subscription ended is removed; a push service that
// asks to wait is not called again before the time; any failure stays on the device, in words.
func (p *Pusher) deliver(ctx context.Context, list []Device, n notification, o SendOptions) (int, error) {
	payload, err := json.Marshal(n)
	if err != nil {
		return 0, err
	}
	sent := 0
	var errs []string
	for _, d := range list {
		now := p.now()
		p.devMu.Lock()
		until := p.wait[d.Fingerprint]
		p.devMu.Unlock()
		var r Result
		var sub Subscription
		raw, gerr := p.Vault.Get(secretOf(d.ID))
		switch {
		case until.After(now):
			r.Err = fmt.Errorf("o serviço de avisos pediu para esperar até %s", core.InZone(until).Format("15:04"))
		case gerr != nil || json.Unmarshal([]byte(raw), &sub) != nil:
			r.Err = errors.New("as chaves deste aparelho não puderam ser lidas; remova-o e ative de novo")
		default:
			r = p.Web.Send(ctx, sub, payload, o)
		}
		p.devMu.Lock()
		var cur Device
		if p.Store.Get(DeviceKind, d.ID, &cur) != nil {
			p.devMu.Unlock()
			continue
		}
		switch {
		case r.Err == nil:
			sent++
			cur.LastOKAt, cur.LastError, cur.LastErrorAt = stamp(now), "", ""
			p.Store.Put(DeviceKind, cur.ID, cur)
		case r.Gone:
			RemoveDevice(p.Store, p.Vault, cur)
			slog.Info("aparelho removido: a assinatura terminou no navegador", "aparelho", cur.ID)
			errs = append(errs, r.Err.Error())
		default:
			if r.RetryAfter > 0 {
				if p.wait == nil {
					p.wait = map[string]time.Time{}
				}
				p.wait[cur.Fingerprint] = now.Add(r.RetryAfter)
			}
			cur.LastError, cur.LastErrorAt = r.Err.Error(), stamp(now)
			p.Store.Put(DeviceKind, cur.ID, cur)
			errs = append(errs, r.Err.Error())
		}
		p.devMu.Unlock()
	}
	if sent == 0 && len(errs) > 0 {
		return 0, errors.New(errs[0])
	}
	return sent, nil
}

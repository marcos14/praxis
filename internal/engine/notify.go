package engine

import (
	"context"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/notify"
	"github.com/marcos14/praxis/internal/security"
	"strings"
	"time"
)

// noticeTimeout bounds one send; noticeGrace is how long the shutdown waits for the notices in
// flight before cancelling them. Tests shorten both.
var noticeTimeout, noticeGrace = 10 * time.Second, 5 * time.Second

// maxNoticeReason bounds the reason in a notice, in characters.
const maxNoticeReason = 1000

// noticeStages are the stages as the panel names them.
var noticeStages = map[core.Stage]string{core.Analysis: "Análise de produto", core.Development: "Desenvolvimento", core.Testing: "Testes independentes", core.Review: "Homologação", core.Publish: "Pull request"}

var noticeKinds = map[string]string{core.Bug: "Correção", core.Improvement: "Melhoria", core.Test: "Teste"}

// ErrNoWebhook: neither the product nor the installation has a webhook for notices.
var ErrNoWebhook = errors.New("nenhum webhook de avisos configurado neste produto nem na instalação (PRAXIS_NOTIFY_WEBHOOK)")

// currentProduct is the product registration as it is now; a demand keeps its frozen copy only
// as a fallback. Notices follow the current registration, like the Git credential and the test
// environment: a webhook changed now applies to demands in progress.
func (e *Engine) currentProduct(d core.Demand) core.Product {
	var p core.Product
	if e.Store.Get("product", d.ProductID, &p) != nil {
		return d.Product
	}
	return p
}

// webhook returns the product's own webhook or, without one, the installation default (own
// false); "" when there is none.
func (e *Engine) webhook(p core.Product) (hook string, own bool, err error) {
	if p.NotifyWebhookID == "" {
		return e.NotifyDefault, false, nil
	}
	if hook, err = e.Vault.Get(p.NotifyWebhookID); err != nil {
		return "", true, errors.New("webhook de avisos do produto indisponível no cofre")
	}
	return hook, true, nil
}

// notice sends the notice of a transition recorded by waitHuman, once per transition. The
// configuration is read here, from the local store; the send runs in the background, outside
// the engine lock and with its own time limit, and its result is a timeline event. A failed
// notice never changes the demand.
func (e *Engine) notice(d core.Demand, kind, reason string) {
	e.noticeWith(d, kind, reason, "")
}

// noticeHeirs are the notices that take the place of an older one: a product that chose its states
// before them gets them through the one they replace (an open PR/MR that needs a human check, a
// stop for an unverifiable criterion that used to be a failure, a demand given up at a stop that was
// a failure).
var noticeHeirs = map[string]string{core.PrerequisitesPending: "error", core.NoticeHumanCheck: "pr_open", core.UnverifiablePending: "error", core.NoticeGivenUp: "error"}

// noticeWith sends the notice of a stop with one more line under its reason: the recommendation of
// the coordinator (coordinator.go), when there is one.
func (e *Engine) noticeWith(d core.Demand, kind, reason, line string) {
	e.noticeAsking(d, kind, reason, line, "")
}

// noticeAsking is noticeWith with the question of the coordinator to a person (ask_person, giveup.go)
// first, above the reason; empty: none.
func (e *Engine) noticeAsking(d core.Demand, kind, reason, line, question string) {
	p := e.currentProduct(d)
	if len(p.NotifyStates) > 0 && !core.Contains(p.NotifyStates, kind) && !core.Contains(p.NotifyStates, noticeHeirs[kind]) {
		return
	}
	label := core.NoticeNames[kind]
	hook, _, err := e.webhook(p)
	if err != nil {
		e.Store.Event(d.ID, "notice_failed", fmt.Sprintf("Aviso de “%s” não enviado: %s.", label, err))
		return
	}
	if hook == "" {
		return
	}
	secrets := []string{hook, e.NotifyDefault}
	if env, err := e.testEnv(&d); err == nil {
		secrets = append(secrets, env.Values()...)
	}
	text := security.Redact(noticeTextAsking(d, p.Name, kind, reason, line, question, e.PublicURL), secrets...)
	e.deliver([]string{d.ID}, label, notify.GoogleChat{URL: hook, Client: e.NotifyClient}, text, secrets)
}

// deliver sends one notice in the background and records the result in the timeline of each of
// ids (the demand, or the cards in triage a grouped notice is about), without the destination.
// After the shutdown began (stopNotices), nothing more is sent.
func (e *Engine) deliver(ids []string, label string, s notify.Sender, text string, secrets []string) {
	e.noticeMu.Lock()
	defer e.noticeMu.Unlock()
	event := func(kind, message string) {
		for _, id := range ids {
			e.Store.Event(id, kind, message)
		}
	}
	if e.noticeStop {
		event("notice_failed", fmt.Sprintf("Aviso de “%s” não enviado: o controlador está encerrando.", label))
		return
	}
	e.noticeWG.Add(1)
	go func() {
		defer e.noticeWG.Done()
		ctx, cancel := context.WithTimeout(e.noticeCtx, noticeTimeout)
		defer cancel()
		if err := s.Send(ctx, text); err != nil {
			event("notice_failed", security.Redact(fmt.Sprintf("Aviso de “%s” não enviado pelo webhook: %s.", label, err), secrets...))
			return
		}
		event("notice_sent", fmt.Sprintf("Aviso de “%s” enviado pelo webhook.", label))
	}()
}

// stopNotices waits up to noticeGrace for the notices in flight, then cancels them and waits for
// them to record their result: the store is still open, and the shutdown never hangs on a slow
// destination. Later notices are not sent.
func (e *Engine) stopNotices() {
	e.noticeMu.Lock()
	e.noticeStop = true
	e.noticeMu.Unlock()
	done := make(chan struct{})
	go func() { e.noticeWG.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(noticeGrace):
		e.noticeCancel()
		<-done
	}
}

// TestNotice sends a test message to the webhook the product's notices go to: its own or, without
// one, the installation default. It returns which one ("produto" or "instalação"). The send
// happens in the request, outside the engine lock, with the same time limit as a notice.
func (e *Engine) TestNotice(ctx context.Context, productID, by string) (string, error) {
	var p core.Product
	if err := e.Store.Get("product", productID, &p); err != nil {
		return "", err
	}
	hook, own, err := e.webhook(p)
	if err != nil {
		return "", err
	}
	if hook == "" {
		return "", ErrNoWebhook
	}
	destination := map[bool]string{true: "produto", false: "instalação"}[own]
	states := "todos"
	if len(p.NotifyStates) > 0 {
		names := []string{}
		for _, k := range p.NotifyStates {
			names = append(names, core.NoticeNames[k])
		}
		states = strings.Join(names, ", ")
	}
	text := fmt.Sprintf("*Aviso de teste* do Praxis 2\nProduto: %s\nEnviado por %s pelo cadastro do produto (webhook do %s).\nEstados que avisam: %s.", notify.Plain(p.Name), notify.Plain(by), destination, states)
	ctx, cancel := context.WithTimeout(ctx, noticeTimeout)
	defer cancel()
	err = notify.GoogleChat{URL: hook, Client: e.NotifyClient}.Send(ctx, text)
	result := "enviado"
	if err != nil {
		err = errors.New(security.Redact(err.Error(), hook, e.NotifyDefault))
		result = "falhou: " + err.Error()
	}
	e.Store.Event("", "notice_test", fmt.Sprintf("%s · %s · aviso de teste (webhook do %s) %s", by, p.Name, destination, result))
	return destination, err
}

// noticeText is the plain text of a notice: state, title, product, kind, stage, reason and the
// link to the demand page (its ID when PRAXIS_PUBLIC_URL is not set).
func noticeText(d core.Demand, product, kind, reason, public string) string {
	return noticeTextWith(d, product, kind, reason, "", public)
}

// noticeTextWith is noticeText with one more line under the reason (empty: none).
func noticeTextWith(d core.Demand, product, kind, reason, line, public string) string {
	return noticeTextAsking(d, product, kind, reason, line, "", public)
}

// noticeTextAsking is noticeTextWith with the question of the coordinator to a person right under the
// title (empty: none).
func noticeTextAsking(d core.Demand, product, kind, reason, line, question, public string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "*%s*: %s\n", core.NoticeNames[kind], notify.Plain(d.Title))
	if question = strings.TrimSpace(notify.Plain(question)); question != "" {
		b.WriteString("*Pergunta do coordenador:* " + notify.Clip(question, core.MaxAskText) + "\n")
	}
	b.WriteString("Produto: " + notify.Plain(product))
	if k := noticeKinds[d.Kind]; k != "" {
		b.WriteString(" · Tipo: " + k)
	}
	if s := noticeStages[d.Stage]; s != "" {
		b.WriteString(" · Etapa: " + s)
	}
	reason = notify.Clip(strings.TrimSpace(notify.Plain(reason)), maxNoticeReason)
	if kind == "pr_open" {
		b.WriteString("\nPR/MR: " + reason)
	} else if kind == core.NoticeHumanCheck {
		b.WriteString("\nEntrega: " + reason)
	} else if kind == core.NoticeTestDone {
		b.WriteString("\nResultado: " + reason)
	} else if reason != "" {
		b.WriteString("\nMotivo: " + reason)
	}
	if line = strings.TrimSpace(line); line != "" {
		b.WriteString("\n" + line)
	}
	if public = strings.TrimRight(public, "/"); public != "" {
		fmt.Fprintf(&b, "\n<%s/#/demands/%s|Abrir a demanda>", public, d.ID)
	} else {
		b.WriteString("\nDemanda: " + d.ID)
	}
	return b.String()
}

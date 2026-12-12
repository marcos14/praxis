package main

import (
	"context"
	"crypto/x509"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/notify"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

// The notifications on the devices (decision 41, phase 1.5; docs/COORDENADOR.md 8.9): the key of the
// push in the vault (made on the first start, never again by itself), the push services the
// controller may call (PRAXIS_PUSH_HOSTS adds some, for a proxy), an extra authority for the TLS of a
// proxy that inspects it (PRAXIS_PUSH_CA_FILE), the contact the push services see
// (PRAXIS_PUSH_CONTACT, or the public URL; never the e-mail of a person by default) and the minimal
// mode (PRAXIS_PUSH_MINIMAL=1). Without the key, the controller goes on without notifications on the
// devices, and "Meus aparelhos" says why.

// enginePush gives the questions of the engine to the notifications of the devices.
type enginePush struct{ p *notify.Pusher }

func (a enginePush) Push(ctx context.Context, m engine.PushMessage) (int, error) {
	return a.p.Push(ctx, notify.Message{UserID: m.UserID, QuestionID: m.QuestionID, Tag: m.Tag, Product: m.Title, ProductID: m.ProductID, Body: m.Body, URL: m.URL, QuickAction: m.QuickAction, Silent: m.Silent, Closed: m.Closed, Morning: m.Morning})
}

func setupPush(s *store.Store, v *security.Vault, first core.Settings, public string) (*notify.Pusher, error) {
	key, err := notify.LoadVAPID(v)
	if err != nil {
		return nil, err
	}
	key.Subject = pushContact(os.Getenv("PRAXIS_PUSH_CONTACT"), public)
	var roots *x509.CertPool
	if file := os.Getenv("PRAXIS_PUSH_CA_FILE"); file != "" {
		pem, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("PRAXIS_PUSH_CA_FILE: %w", err)
		}
		if roots, err = x509.SystemCertPool(); err != nil || roots == nil {
			roots = x509.NewCertPool()
		}
		if !roots.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("PRAXIS_PUSH_CA_FILE: nenhum certificado PEM no arquivo")
		}
	}
	return &notify.Pusher{
		Store:   s,
		Vault:   v,
		Web:     notify.WebPush{VAPID: key, Client: notify.PushClient(roots), Hosts: notify.PushHosts(os.Getenv("PRAXIS_PUSH_HOSTS"))},
		Minimal: os.Getenv("PRAXIS_PUSH_MINIMAL") == "1",
		Every:   func() time.Duration { return engine.LoadSettings(s, first).PushInterval() },
	}, nil
}

// pushContact is the subject of the key of the push: a mailto: or https: address the push services
// may use to reach whoever runs the controller.
func pushContact(contact, public string) string {
	contact = strings.TrimSpace(contact)
	switch {
	case strings.HasPrefix(contact, "mailto:") && strings.Contains(contact, "@"):
		return contact
	case strings.Contains(contact, "@") && !strings.Contains(contact, ":"):
		return "mailto:" + contact
	case strings.HasPrefix(contact, "https://"):
		return contact
	case contact != "":
		slog.Warn("PRAXIS_PUSH_CONTACT ignorado: use mailto:endereço ou https://endereço")
	}
	if u, err := url.Parse(public); err == nil && u.Scheme == "https" && u.Host != "" {
		return "https://" + u.Host
	}
	// Without a public HTTPS address the panel subscribes only on this machine (push needs a secure
	// context): a placeholder in the meantime. The push of Apple may refuse it; set PRAXIS_PUSH_CONTACT.
	return "https://praxis.invalid"
}

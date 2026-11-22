// Package notify delivers notices about demands to destinations outside the controller. A
// destination implements Sender; today there is one, the incoming webhook of a Google Chat space.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/junsoft/orquestrador-harness/internal/security"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"
)

// Sender delivers the plain text of one notice. The destination may hold a key (a webhook URL
// does): implementations never put it in their errors.
type Sender interface {
	Send(ctx context.Context, text string) error
}

// MaxText bounds the text of one notice, in characters (Google Chat accepts 4096).
const MaxText = 4000

// GoogleChat posts a plain text message ({"text": ...}) to an incoming webhook of a Google Chat
// space. The text accepts *bold* and <url|label> links.
type GoogleChat struct {
	URL    string
	Client *http.Client // nil: a client that does not follow redirects
}

var defaultClient = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// ValidateGoogleChat accepts only the incoming webhook URL of a Google Chat space:
// https://chat.googleapis.com/v1/spaces/.../messages?key=...&token=... The error never
// repeats the URL, which holds the key and the token of the space.
func ValidateGoogleChat(raw string) error {
	bad := errors.New("o webhook deve ser a URL de entrada de um espaço do Google Chat (https://chat.googleapis.com/v1/spaces/.../messages?key=...&token=...)")
	if len(raw) > 2048 || strings.TrimSpace(raw) != raw {
		return bad
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "chat.googleapis.com" || u.User != nil || u.Fragment != "" || !strings.HasPrefix(u.Path, "/v1/spaces/") || !strings.HasSuffix(u.Path, "/messages") {
		return bad
	}
	if q := u.Query(); q.Get("key") == "" || q.Get("token") == "" {
		return bad
	}
	return nil
}

// Send posts the text; a status other than 2xx is an error. Redirects are not followed.
func (g GoogleChat) Send(ctx context.Context, text string) error {
	body, _ := json.Marshal(map[string]string{"text": Clip(text, MaxText)})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.URL, bytes.NewReader(body))
	if err != nil {
		return errors.New("webhook do Google Chat inválido")
	}
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	client := g.Client
	if client == nil {
		client = defaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return errors.New("o Google Chat não respondeu a tempo")
		case errors.Is(err, context.Canceled):
			return errors.New("envio cancelado")
		}
		// *url.Error repeats the URL: keep only the cause.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("Google Chat indisponível: %s", g.redact(err.Error()))
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		detail := strings.Join(strings.Fields(string(b)), " ")
		message := "o Google Chat respondeu " + resp.Status
		if detail != "" {
			message += ": " + Clip(g.redact(detail), 300)
		}
		return errors.New(message)
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	return nil
}

// redact masks the webhook URL and its key and token in a text that came from outside.
func (g GoogleChat) redact(text string) string {
	secrets := []string{g.URL}
	if u, err := url.Parse(g.URL); err == nil {
		q := u.Query()
		secrets = append(secrets, q.Get("key"), q.Get("token"), u.RawQuery)
	}
	return security.Redact(text, secrets...)
}

// Clip bounds a text to n characters, marking the cut.
func Clip(text string, n int) string {
	if utf8.RuneCountInString(text) <= n {
		return text
	}
	return string([]rune(text)[:n-1]) + "…"
}

// Plain neutralizes the markup of Google Chat that a text from a person or an agent could carry:
// <...> makes links and mentions (<users/all> notifies the whole space).
func Plain(text string) string {
	return strings.NewReplacer("<", "‹", ">", "›").Replace(text)
}

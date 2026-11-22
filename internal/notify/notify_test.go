package notify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateGoogleChat(t *testing.T) {
	good := "https://chat.googleapis.com/v1/spaces/AAAA/messages?key=chave&token=token"
	if err := ValidateGoogleChat(good); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"",
		"http://chat.googleapis.com/v1/spaces/AAAA/messages?key=chave&token=token",
		"https://chat.googleapis.com.evil.example/v1/spaces/AAAA/messages?key=chave&token=token",
		"https://evil.example/v1/spaces/AAAA/messages?key=chave&token=token",
		"https://user:senha@chat.googleapis.com/v1/spaces/AAAA/messages?key=chave&token=token",
		"https://chat.googleapis.com:8443/v1/spaces/AAAA/messages?key=chave&token=token",
		"https://chat.googleapis.com/v1/other/AAAA/messages?key=chave&token=token",
		"https://chat.googleapis.com/v1/spaces/AAAA/messages?key=chave",
		"https://chat.googleapis.com/v1/spaces/AAAA/messages?token=token",
		"https://chat.googleapis.com/v1/spaces/AAAA/messages?key=chave&token=token#x",
		" " + good,
		"https://chat.googleapis.com/v1/spaces/AAAA/messages?key=chave&token=" + strings.Repeat("t", 2048),
	} {
		err := ValidateGoogleChat(bad)
		if err == nil {
			t.Fatal("accepted", bad)
		}
		if strings.Contains(err.Error(), "chave&") || strings.Contains(err.Error(), "senha") {
			t.Fatal("the error repeats the URL", err)
		}
	}
}

// Redirects are not followed: the text never goes to a destination other than the webhook.
func TestSendDoesNotFollowRedirects(t *testing.T) {
	followed := false
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { followed = true }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	err := GoogleChat{URL: srv.URL + "/?key=chave-secreta&token=token-secreto"}.Send(context.Background(), "texto")
	if err == nil || followed || !strings.Contains(err.Error(), "307") {
		t.Fatal(err, followed)
	}
}

func TestPlainAndClip(t *testing.T) {
	if got := Plain("<users/all> e <https://x|y>"); strings.ContainsAny(got, "<>") {
		t.Fatal(got)
	}
	if got := Clip("ação", 3); got != "aç…" {
		t.Fatal(got)
	}
	if got := Clip("ação", 4); got != "ação" {
		t.Fatal(got)
	}
}

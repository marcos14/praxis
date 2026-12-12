package web

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// The service worker keeps no page and no answer of the API: it handles only the notifications, and
// the button of a notification answers by the route of the question with via=notification.
func TestServiceWorkerOnlyNotifies(t *testing.T) {
	b, err := assets.ReadFile("sw.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	if strings.Contains(js, "caches") || regexp.MustCompile(`addEventListener\(\s*'fetch'`).MatchString(js) {
		t.Fatal("the service worker caches or intercepts requests")
	}
	for _, want := range []string{"addEventListener('push'", "addEventListener('notificationclick'", "addEventListener('pushsubscriptionchange'", "via:'notification'", "credentials:'same-origin'"} {
		if !strings.Contains(js, want) {
			t.Fatal("missing", want)
		}
	}
}

// The manifest of the installed app: its icons exist, one of them maskable, and it opens in the
// scope of the panel.
func TestManifestIcons(t *testing.T) {
	b, err := assets.ReadFile("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Scope, StartURL, Display string
		Icons                    []struct{ Src, Sizes, Purpose string }
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	var st struct {
		StartURL string `json:"start_url"`
	}
	json.Unmarshal(b, &st)
	if m.Scope != "/" || !strings.HasPrefix(st.StartURL, "/") || m.Display != "standalone" || len(m.Icons) < 3 {
		t.Fatalf("%+v", m)
	}
	maskable := false
	for _, i := range m.Icons {
		if _, err := assets.ReadFile(strings.TrimPrefix(i.Src, "/")); err != nil {
			t.Fatal(i.Src, err)
		}
		maskable = maskable || i.Purpose == "maskable"
	}
	html, _ := assets.ReadFile("index.html")
	if !maskable || !strings.Contains(string(html), `<link rel="manifest" href="/manifest.json">`) {
		t.Fatal("maskable icon or manifest link missing")
	}
}

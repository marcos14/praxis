package main

import "testing"

// The contact the push services see: PRAXIS_PUSH_CONTACT when it is a mailto: or https: address, or
// the public URL in HTTPS; never the e-mail of a person by default.
func TestPushContact(t *testing.T) {
	for _, c := range []struct{ contact, public, want string }{
		{"mailto:operacao@exemplo.test", "https://praxis.exemplo.test", "mailto:operacao@exemplo.test"},
		{"operacao@exemplo.test", "", "mailto:operacao@exemplo.test"},
		{"https://exemplo.test/contato", "", "https://exemplo.test/contato"},
		{"", "https://praxis.exemplo.test/painel", "https://praxis.exemplo.test"},
		{"", "http://localhost:8095", "https://praxis.invalid"},
		{"javascript:alert(1)", "http://127.0.0.1:8095", "https://praxis.invalid"},
	} {
		if got := pushContact(c.contact, c.public); got != c.want {
			t.Errorf("%q %q: %q, want %q", c.contact, c.public, got, c.want)
		}
	}
}

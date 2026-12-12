package core

import (
	"strings"
	"testing"
)

// The answer of the chat comes out as plain Markdown, its citations of the kinds of the schema, and
// only the actions that may become a button: a decision of a person, an action out of the catalog
// or for a demand out of the context of the turn is dropped (the text stays), never executed.
func TestValidateChat(t *testing.T) {
	readable := func(id string) bool { return id == "d1" || id == "d2" }
	pending := func(id string) int {
		if id == "d2" {
			return 2
		}
		return 0
	}
	a := &ChatAnswer{
		Answer: "  <p>Parou por <b>tempo</b>.</p><script>alert(1)</script>\n\n- Compare `List<String>` com a <a href=\"x\">execução</a>.<!-- nota -->  ",
		Cites:  []ChatCite{{Kind: "run", Ref: "abcd1234", Label: ""}, {Kind: "link", Ref: "http://x", Label: "fora"}, {Kind: "event", Ref: "", Label: "sem ref"}, {Kind: "demand", Ref: "d1", Label: "<i>a demanda</i>"}},
		Actions: []CoordAction{
			{Action: ActApproveProposal, DemandID: "d1"},
			{Action: ActCancel, DemandID: "d1"},
			{Action: ActApplyLimits, DemandID: "d1", N: 2, Text: "sobra", Choices: []string{"ignore"}},
			{Action: ActResume, DemandID: "d9"},
			{Action: ActMoreCycles, DemandID: "d1", N: 4, Text: "Corrija o custo."},
			{Action: ActDecidePreexisting, DemandID: "d2", Choices: []string{"ignore", "resolve"}},
			{Action: ActGuide, DemandID: "d1", Text: "Use a base 2."},
			{Action: ActPause, DemandID: "d1"},
		},
		PolicySuggestion: []byte(`"sempre"`),
	}
	dropped, err := ValidateChat(a, readable, pending)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(a.Answer, "<") && !strings.Contains(a.Answer, "List<String>") || strings.Contains(a.Answer, "<p>") || strings.Contains(a.Answer, "script>") || strings.Contains(a.Answer, "<a ") || strings.Contains(a.Answer, "nota") {
		t.Fatalf("%q", a.Answer)
	}
	if !strings.HasPrefix(a.Answer, "Parou por tempo.alert(1)") || !strings.Contains(a.Answer, "List<String>") {
		t.Fatalf("%q", a.Answer)
	}
	if len(a.Cites) != 2 || a.Cites[0].Label != "abcd1234" || a.Cites[1].Label != "a demanda" {
		t.Fatalf("%+v", a.Cites)
	}
	if len(a.Actions) != 3 || a.Actions[0].Action != ActApplyLimits || a.Actions[0].N != 0 || a.Actions[0].Text != "" || a.Actions[0].Choices != nil ||
		a.Actions[1].Action != ActDecidePreexisting || a.Actions[2].Action != ActGuide {
		t.Fatalf("%+v", a.Actions)
	}
	joined := strings.Join(dropped, "\n")
	for _, want := range []string{"approve_proposal (d1): decisão só de uma pessoa", "cancel (d1): decisão só de uma pessoa", "resume (d9): demanda fora do contexto", "more_cycles (d1): more_cycles: n de 1 a 3", "pause (d1): mais de 3 ações"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("%q missing in %q", want, joined)
		}
	}
	if a.PolicySuggestion != nil {
		t.Fatalf("%s", a.PolicySuggestion)
	}
	// A suggestion of a policy is kept as it came, for phase 2.
	b := &ChatAnswer{Answer: "Posso sugerir.", PolicySuggestion: []byte(`{"situation":"stage_timeout","action":"apply_limits","product_ids":[],"note":"sempre"}`)}
	if _, err = ValidateChat(b, readable, pending); err != nil || b.PolicySuggestion == nil {
		t.Fatal(err, b.PolicySuggestion)
	}
	if _, err = ValidateChat(&ChatAnswer{Answer: "<div></div>"}, readable, pending); err == nil {
		t.Fatal("an answer with no text")
	}
	if _, err = ValidateChat(&ChatAnswer{Answer: strings.Repeat("a", ChatMaxAnswer+1)}, readable, pending); err == nil {
		t.Fatal("an answer over the limit is refused, never cut")
	}
}

func TestChatMentions(t *testing.T) {
	got := ChatMentions("É o mesmo do card 1904? E a #1886, a demanda nº 77, demandas 12 e o #1886 de novo. Versão 2.0 e 3 min.")
	if strings.Join(got, ",") != "1904,1886,77,12" {
		t.Fatal(got)
	}
	if got := ChatMentions("Nada aqui: 1886 sozinho, card, demanda."); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestChatLimitsAndReport(t *testing.T) {
	var s Settings
	if l := s.ChatLimits(); l != (ChatLimits{PerUser: 30, PerHour: 120, Minutes: 5, HistoryKiB: 32, RetentionDays: 90}) {
		t.Fatalf("%+v", l)
	}
	s = DefaultSettings
	s.ChatMinutes = 31
	if s.Validate() == nil {
		t.Fatal("a deadline over 30 min")
	}
	s.ChatMinutes, s.ChatRetentionDays = 10, 7
	if err := s.Validate(); err != nil || s.ChatLimits().RetentionDays != 7 {
		t.Fatal(err)
	}
	if !IsRole(Chat) {
		t.Fatal("chat is a role of an account")
	}
	if ValidateReport("", Chat, Report{Verdict: "passed", Summary: "ok"}) == nil {
		t.Fatal("passed without an answer")
	}
	if ValidateReport("", Chat, Report{Verdict: "changes_requested", Summary: "ok", Chat: &ChatAnswer{}}) == nil {
		t.Fatal("changes_requested")
	}
	if ValidateReport("", Chat, Report{Verdict: "blocked", Summary: "sem contexto"}) != nil {
		t.Fatal("blocked")
	}
}

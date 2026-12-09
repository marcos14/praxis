package web

import (
	"regexp"
	"strings"
	"testing"
)

// Every event the backend records has a title and an icon in the timeline of the card, instead
// of its raw name; guidance (the repository guidance of a stage) was the one missing.
func TestTimelineNamesEveryEvent(t *testing.T) {
	b, err := assets.ReadFile("app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	block := func(name string) string {
		m := regexp.MustCompile(`const ` + name + `=\{([^}]*)\};`).FindStringSubmatch(js)
		if m == nil {
			t.Fatal(name, "not found")
		}
		return m[1]
	}
	titles, icons := block("eventTitles"), block("eventIcons")
	for _, kind := range []string{"guidance", "created", "edited", "control", "priority", "cycles", "limits", "rework", "cycle_limit", "error", "waiting", "waiting_resources", "recovery", "pr_open", "check", "vm_retry", "awaiting_approval", "proposal_approved", "proposal_returned", "rule_blocked", "rule_accepted", "converted", "rule_flag", "notice_sent", "notice_failed", "sources", "sources_frozen", "sources_used", "source_included", "guided", "moved", "closed", "ref", "card_linked", "card_link_failed", "card_link_retry", "card_refined", "card_refine_failed", "card_refine_retry", "triage_returned"} {
		if !strings.Contains(titles, kind+":'") || !strings.Contains(icons, kind+":'") {
			t.Error("event without title or icon:", kind)
		}
	}
	if !strings.Contains(titles, "guidance:'Orientação do repositório'") {
		t.Fatal("guidance title")
	}
}

// The CSP forbids style attributes (style-src 'self'): the marks of the visual proposal are placed
// by script, never by an inline style in the markup.
func TestPanelHasNoInlineStyleAttributes(t *testing.T) {
	b, _ := assets.ReadFile("app.js")
	if regexp.MustCompile(`\sstyle\s*=\s*["'\\]`).Match(b) {
		t.Fatal("inline style attribute in app.js")
	}
	if !strings.Contains(string(b), "p.style.left=p.dataset.x+'%'") {
		t.Fatal("marks are not placed by script")
	}
}

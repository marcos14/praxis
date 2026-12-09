package core

import (
	"strings"
	"testing"
	"time"
)

// The order of the backlog depends only on the score: the higher the score, the smaller the value
// (higher in the board), every tenth of a point apart, within fixed limits.
func TestOrderValue(t *testing.T) {
	if OrderValue(100) != 100000 || OrderValue(0) != 200000 || OrderValue(70) != 130000 || OrderValue(72.5) != 127500 || OrderValue(72.46) != OrderValue(72.5) {
		t.Fatal(OrderValue(100), OrderValue(0), OrderValue(70), OrderValue(72.5))
	}
	if OrderValue(-3) != 200000 || OrderValue(130) != 100000 || !(OrderValue(80.1) < OrderValue(80)) {
		t.Fatal("limits")
	}
	if !SameOrder(130000, 130000.0000001) || SameOrder(130000, 130000.1) {
		t.Fatal("comparison")
	}
}

// A failed write waits one minute, doubling up to an hour; one that worked clears the error.
func TestRetry(t *testing.T) {
	now := time.Now()
	var r Retry
	if !r.Due(now) {
		t.Fatal("first attempt")
	}
	r.Failed("recusado", now)
	if r.Due(now) || !r.Due(now.Add(time.Minute)) || r.Error != "recusado" || r.Attempts != 1 {
		t.Fatal(r)
	}
	r.Failed("recusado", now)
	if r.Due(now.Add(time.Minute)) || !r.Due(now.Add(2*time.Minute)) {
		t.Fatal(r)
	}
	for range 10 {
		r.Failed("recusado", now)
	}
	if !r.Due(now.Add(time.Hour)) || r.Due(now.Add(59*time.Minute)) {
		t.Fatal(r)
	}
	r.Worked(now)
	if r.Error != "" || r.Attempts != 0 || !r.Due(now) {
		t.Fatal(r)
	}
	var w *CardWrite
	if w.DecisionPending() {
		t.Fatal("nil write")
	}
	w = &CardWrite{Comment: &CardComment{Text: "x", WrittenAt: "agora"}, Tags: []CardTag{{Name: TagRejected}}}
	if !w.DecisionPending() {
		t.Fatal("tag pending")
	}
	w.Tags[0].WrittenAt = "agora"
	if w.DecisionPending() {
		t.Fatal("all written")
	}
}

// The write back is an option of the triage of the product; the field of the order, when fixed,
// is a reference name.
func TestTriageWriteRegistration(t *testing.T) {
	p := Product{ID: "p", Name: "Loja", Provider: "azure", Enabled: true, Triage: &TriageConfig{Enabled: true, Filter: "https://dev.azure.com/acme/Loja", Write: true, OrderField: " Microsoft.VSTS.Common.StackRank "}}
	if err := validateTriage(&p); err != nil || p.Triage.OrderField != "Microsoft.VSTS.Common.StackRank" || !p.Writing() {
		t.Fatal(err, p.Triage)
	}
	p.Triage.Write = false
	if p.Writing() {
		t.Fatal("write off")
	}
	p.Triage.OrderField = "Ordem do backlog"
	if err := validateTriage(&p); err == nil || !strings.Contains(err.Error(), "campo de ordem") {
		t.Fatal(err)
	}
	p.Triage.OrderField, p.Triage.Write, p.Triage.Enabled = "", true, false
	if err := validateTriage(&p); err != nil || p.Writing() {
		t.Fatal(err, p.Writing())
	}
}

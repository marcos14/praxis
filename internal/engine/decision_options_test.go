package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

func TestDecisionOptionsOfferExplicitRenewalOfUnresolvedTarget(t *testing.T) {
	e, d, r := exactFixture(t)
	a := saveDecision(t, e, &d, r, "A", core.PreexistingResolve)
	saveDecision(t, e, &d, r, "B", core.PreexistingResolve)
	acceptDecisions(t, e, &d, core.PreexistingResolve)
	if _, err := e.RevokePreexistingDecision(a.ID, a.Revision, "Renew pending obligation", decisionHuman); err != nil {
		t.Fatal(err)
	}
	d = load(t, e, d.ID)
	d.Status = "failed"
	if err := e.Store.Put("demand", d.ID, d); err != nil {
		t.Fatal(err)
	}
	options, err := e.PreexistingDecisionOptions(d.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range options.Options {
		if o.Replaces == a.ID && o.ResolutionOnly && o.CaseID == "A" && strings.Contains(o.Name, "ainda pendente") {
			return
		}
	}
	t.Fatalf("unresolved obligation had no replacement selector: %+v", options)
}

func TestDecisionOptionsSnapshotDoesNotHoldSchedulingLock(t *testing.T) {
	e, d, r := exactFixture(t)
	baselineForDecision(t, e, d, r)
	// The tester added files; its output is the candidate whose gates ran.
	r.InputSHA = "earlier-candidate"
	r.OutputSHA = d.CandidateSHA
	if err := e.Store.Put("run", r.ID, r); err != nil {
		t.Fatal(err)
	}
	if err := e.Store.Put("run", "unrelated-malformed", map[string]any{"demand_id": "other", "checks": "malformed"}); err != nil {
		t.Fatal(err)
	}
	type result struct {
		options core.PreexistingDecisionOptions
		err     error
	}
	done := make(chan result, 1)
	e.mu.Lock()
	go func() { o, err := e.PreexistingDecisionOptions(d.ID); done <- result{o, err} }()
	select {
	case got := <-done:
		e.mu.Unlock()
		if got.err != nil || len(got.options.Options) != 2 {
			t.Fatalf("%+v %v", got.options, got.err)
		}
		for _, o := range got.options.Options {
			if !o.Reusable || o.CommitSHA != d.CandidateSHA || len(o.Baselines) != 1 {
				t.Fatalf("canonical selector lost equivalence: %+v", o)
			}
		}
	case <-time.After(5 * time.Second):
		e.mu.Unlock()
		<-done
		t.Fatal("interactive options waited for the global scheduling lock")
	}
}

func TestDecisionOptionsBaselineIndexDoesNotBroadenFailure(t *testing.T) {
	e, d, r := exactFixture(t)
	base := baselineForDecision(t, e, d, r)
	var b core.Run
	if err := e.Store.Get("run", base, &b); err != nil {
		t.Fatal(err)
	}
	b.Checks[0].CaseResults.Cases[0].Signature = "different-failure"
	if err := e.Store.Put("run", base, b); err != nil {
		t.Fatal(err)
	}
	options, err := e.PreexistingDecisionOptions(d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(options.Options) != 2 {
		t.Fatal(options)
	}
	for _, o := range options.Options {
		if o.Reusable != (o.CaseID == "B") {
			t.Fatalf("index changed exact comparison for %s: %+v", o.CaseID, o)
		}
	}
}

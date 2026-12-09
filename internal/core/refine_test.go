package core

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// The user story is one sentence built from its three parts; parts that repeat their own lead
// word or end with punctuation are cleaned, so the sentence never reads "Como como".
func TestUserStoryText(t *testing.T) {
	s := &UserStory{Who: " vendedor da loja ", What: "exportar as vendas do mês", Why: "conferir as comissões"}
	if got := s.Text(); got != "Como vendedor da loja, quero exportar as vendas do mês, para conferir as comissões." {
		t.Fatal(got)
	}
	s = &UserStory{Who: "Como gerente,", What: "Quero filtrar por vendedor", Why: "para cobrar a meta."}
	if got := s.Text(); got != "Como gerente, quero filtrar por vendedor, para cobrar a meta." {
		t.Fatal(got)
	}
	// A word that only starts like the lead word stays.
	s = &UserStory{Who: "comprador", What: "querosene no catálogo", Why: "paraná"}
	if got := s.Text(); got != "Como comprador, quero querosene no catálogo, para paraná." {
		t.Fatal(got)
	}
	var none *UserStory
	if none.Text() != "" || (&UserStory{Who: "a", What: "b"}).Text() != "" || none.Complete() {
		t.Fatal("incomplete story")
	}
}

// A proposal and a report written before the refinement (without user_story and requirements)
// still decode, keep their parts and the approved proposal goes on as it was: only a new analysis
// of an improvement needs the refinement. The demand of a card keeps its new fields optional.
func TestProposalBeforeRefinementStillOpens(t *testing.T) {
	old := `{"verdict":"passed","summary":"ok","plan":["Fase 1 - tudo"],"proposal":{"understanding":"u","proposal":"p","impacts":["i"],"affected_routines":["r"],"acceptance_criteria":["c"]}}`
	var r Report
	if err := json.Unmarshal([]byte(old), &r); err != nil {
		t.Fatal(err)
	}
	if !r.Proposal.Complete() || r.Proposal.Refined() || r.Proposal.UserStory != nil || r.Proposal.Requirements != nil {
		t.Fatalf("%+v", r.Proposal)
	}
	if err := ValidateReport(Improvement, Analysis, r); err == nil {
		t.Fatal("a new analysis of an improvement without the refinement was accepted")
	}
	var d Demand
	if err := json.Unmarshal([]byte(`{"id":"d1","kind":"improvement","status":"awaiting_approval","proposal":{"understanding":"u","proposal":"p","impacts":["i"],"affected_routines":["r"],"acceptance_criteria":["c"],"run_id":"r1"}}`), &d); err != nil {
		t.Fatal(err)
	}
	if d.Proposal == nil || d.CardRefinement != nil || d.Triage != nil || d.Proposal.UserStory.Text() != "" {
		t.Fatalf("%+v", d)
	}
	// The JSON of a new proposal carries the refinement.
	r.Proposal.UserStory, r.Proposal.Requirements = &UserStory{Who: "a", What: "b", Why: "c"}, []string{"req"}
	if b := JSON(r.Proposal); !strings.Contains(b, `"user_story":{"who":"a","what":"b","why":"c"}`) || !strings.Contains(b, `"requirements":["req"]`) {
		t.Fatal(b)
	}
	if err := ValidateReport(Improvement, Analysis, r); err != nil {
		t.Fatal(err)
	}
}

// The refinement is pending while a part is not written; the texts the Praxis sent to a field are
// kept once each, the latest ones.
func TestCardRefinementState(t *testing.T) {
	var none *CardRefinement
	if none.Pending() || none.Written() {
		t.Fatal("nil refinement")
	}
	r := &CardRefinement{Tag: CardTag{Name: TagRefined}}
	if !r.Pending() {
		t.Fatal("new refinement not pending")
	}
	r.Description.WrittenAt, r.Criteria.WrittenAt = Now(), Now()
	if !r.Pending() {
		t.Fatal("tag not written")
	}
	r.Tag.WrittenAt = Now()
	if r.Pending() || !r.Written() {
		t.Fatal("written refinement pending")
	}
	var s CardSection
	for i := 0; i < MaxSentBlocks+3; i++ {
		s.Remember(fmt.Sprint("bloco ", i))
		s.Remember(fmt.Sprint("bloco ", i))
	}
	if len(s.Sent) != MaxSentBlocks || s.Sent[0] != "bloco 3" || s.Sent[MaxSentBlocks-1] != fmt.Sprint("bloco ", MaxSentBlocks+2) {
		t.Fatal(s.Sent)
	}
}

// The context a demand keeps from the triage of its card: the latest result, whether the card
// changed after it, and the approval.
func TestTriageOriginOf(t *testing.T) {
	in := Intake{ID: "i1", Status: IntakeApproved, Stale: true, Triage: &TriageResult{Score: 70}, Decision: &IntakeDecision{Approved: true, By: "Ana", At: "2026-12-08T10:00:00Z", Text: "Prioridade"}}
	o := TriageOriginOf(in)
	if o.IntakeID != "i1" || o.Result.Score != 70 || !o.Stale || o.ApprovedBy != "Ana" || o.Text != "Prioridade" {
		t.Fatalf("%+v", o)
	}
	in.Triage = nil
	if o = TriageOriginOf(in); o.Result != nil || o.Stale {
		t.Fatalf("%+v", o)
	}
}

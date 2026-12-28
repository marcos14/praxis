package core

import (
	"math"
	"time"
)

// Write back to the board (decision 37): what a human decided about a card in triage goes to the
// card (a comment, a tag), the score orders the backlog of the board, and the PR of a demand that
// came from a card is linked to it. Nothing here calls the provider: these are the records of
// what is still to be written, what was written and the latest failure, kept in the intake and in
// the demand, and tried again by the engine until the write works.

// TagRejected is the tag a rejected card receives. The state of the card does not change.
const TagRejected = "Rejeitado_Praxis"

// TagRefined is the tag a card receives when the proposal of its demand is approved and the
// refinement is written to it (decision 38). The state of the card does not change.
const TagRefined = "Refinado_Praxis"

// TagTriaged is the tag a card receives when a person concludes its deep triage without releasing
// the development (decision 114). The state of the card does not change.
const TagTriaged = "Triado_Praxis"

// Retry is the state of a write the engine tries again until it works.
type Retry struct {
	Attempts int    `json:"attempts,omitempty"`
	LastAt   string `json:"last_at,omitempty"`
	// NextAt is when the next attempt is due; empty: now.
	NextAt string `json:"next_at,omitempty"`
	// Error is why the latest attempt failed; empty after one that worked.
	Error string `json:"error,omitempty"`
}

// retryWait is the time before the attempt after the n-th failure: one minute, doubling, at most an hour.
func retryWait(n int) time.Duration {
	if n < 1 {
		n = 1
	}
	if n > 7 {
		return time.Hour
	}
	return time.Duration(1<<(n-1)) * time.Minute
}

// Failed records an attempt that failed with the message (already without secrets).
func (r *Retry) Failed(message string, now time.Time) {
	r.Attempts++
	r.LastAt, r.Error = now.UTC().Format(time.RFC3339Nano), message
	r.NextAt = now.Add(retryWait(r.Attempts)).UTC().Format(time.RFC3339Nano)
}

// Worked records an attempt that worked.
func (r *Retry) Worked(now time.Time) {
	r.LastAt, r.NextAt, r.Error = now.UTC().Format(time.RFC3339Nano), "", ""
	r.Attempts = 0
}

// Due reports whether the next attempt may go now.
func (r Retry) Due(now time.Time) bool {
	if r.NextAt == "" {
		return true
	}
	t, err := time.Parse(time.RFC3339Nano, r.NextAt)
	return err != nil || !t.After(now)
}

// CardComment is a comment to write in the card. A comment is not idempotent: it is marked as
// written as soon as the provider confirms it, and an attempt that went out without an answer is
// looked for in the card (by Mark) before the next one.
type CardComment struct {
	Text string `json:"text"`
	// Mark is the last line of the comment, which identifies it among the comments of the card.
	Mark string `json:"mark"`
	// Sent: an attempt went out and its answer did not confirm it.
	Sent      bool   `json:"sent,omitempty"`
	WrittenAt string `json:"written_at,omitempty"`
}

// CardTag is a tag to add to the card (System.Tags), without removing the ones it has.
type CardTag struct {
	Name      string `json:"name"`
	WrittenAt string `json:"written_at,omitempty"`
}

// CardOrder is the order of the card in the backlog of the board, a function of the score
// (OrderValue). The Praxis rewrites it only while the card still holds the value it wrote: a
// different value means a person moved the card, and the Praxis never touches its order again.
type CardOrder struct {
	// Field is the field of the order the value was written in.
	Field string `json:"field,omitempty"`
	// Written is the value the Praxis wrote, and when.
	Written   *float64 `json:"written,omitempty"`
	WrittenAt string   `json:"written_at,omitempty"`
	// Moved: the card held another value (Found) than Written; the order is the people's now.
	Moved   bool     `json:"moved,omitempty"`
	MovedAt string   `json:"moved_at,omitempty"`
	Found   *float64 `json:"found,omitempty"`
}

// CardWrite is what the Praxis writes in the card of an intake: the comment and the tags of the
// latest decision, and the order of the card in the backlog.
type CardWrite struct {
	Comment *CardComment `json:"comment,omitempty"`
	Tags    []CardTag    `json:"tags,omitempty"`
	Order   *CardOrder   `json:"order,omitempty"`
	// Explicit: a person asked for this write by a button of its own (IntakeConcluded), so the
	// comment and the tag go to the card also with the write back of the product off.
	Explicit bool `json:"explicit,omitempty"`
	Retry
}

// DecisionPending reports whether the comment or a tag of the decision is not written yet.
func (w *CardWrite) DecisionPending() bool {
	if w == nil {
		return false
	}
	if w.Comment != nil && w.Comment.WrittenAt == "" {
		return true
	}
	for _, t := range w.Tags {
		if t.WrittenAt == "" {
			return true
		}
	}
	return false
}

// OrderValue is the value of the field of the order of the backlog for a score: the higher the
// score, the smaller the value, the higher the card in the board. It depends only on the score,
// so the cards the Praxis ordered and nobody moved stay in the order of their scores. Values go
// from 100000 (score 100) to 200000 (score 0), every tenth of a point 100 apart.
func OrderValue(score float64) float64 {
	tenths := math.Round(score * 10)
	if tenths < 0 {
		tenths = 0
	}
	if tenths > 1000 {
		tenths = 1000
	}
	return 100000 + (1000-tenths)*100
}

// SameOrder compares two values of the field of the order (the provider keeps them as doubles).
func SameOrder(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

// CardLink is the link of the PR of a demand that came from a card to the card (a relation of the
// work item to the pull request), which shows the PR in the development section of the card. It
// is written after the PR opens, never before: the PR never waits for it nor fails because of it.
type CardLink struct {
	Card     int    `json:"card"`
	PRURL    string `json:"pr_url"`
	LinkedAt string `json:"linked_at,omitempty"`
	Retry
}

// Linked reports whether the link was written.
func (l *CardLink) Linked() bool { return l != nil && l.LinkedAt != "" }

// CardSection is the block the Praxis writes in one text field of a card (the description, the
// acceptance criteria): delimited and identifiable, appended after what people wrote, and
// replaced only by the Praxis, only while it is still the text the Praxis sent.
type CardSection struct {
	WrittenAt string `json:"written_at,omitempty"`
	// Sent are the texts (plain text) of the blocks the Praxis sent to this field, the latest
	// last, kept also when the answer was lost: a block of the card equal to one of them is the
	// Praxis's own and a new approval replaces it; one a person changed is kept.
	Sent []string `json:"sent,omitempty"`
}

// MaxSentBlocks bounds CardSection.Sent.
const MaxSentBlocks = 5

// Remember adds text to Sent, once, keeping the latest MaxSentBlocks.
func (s *CardSection) Remember(text string) {
	for _, t := range s.Sent {
		if t == text {
			return
		}
	}
	s.Sent = append(s.Sent, text)
	if len(s.Sent) > MaxSentBlocks {
		s.Sent = s.Sent[len(s.Sent)-MaxSentBlocks:]
	}
}

// CardRefinement is the refinement of a demand of a card that goes to the card when a human
// approves the proposal (decision 38): the user story, the requirements and the impacted products
// in the description, the acceptance criteria in the field of the criteria, and the tag
// TagRefined. Written once per approval, retried until it works like the other writes.
type CardRefinement struct {
	Card int `json:"card"`
	// Demand names the demand in the block (its ID, the number of the card, or its internal ID).
	Demand string `json:"demand"`
	// RunID is the analysis whose proposal was approved; ApprovedBy and ApprovedAt, the approval.
	RunID        string   `json:"run_id"`
	ApprovedBy   string   `json:"approved_by"`
	ApprovedAt   string   `json:"approved_at"`
	Story        string   `json:"story,omitempty"`
	Requirements []string `json:"requirements,omitempty"`
	Impacted     []string `json:"impacted,omitempty"`
	Acceptance   []string `json:"acceptance,omitempty"`
	// Description and Criteria are the blocks of the two fields; Tag, the tag.
	Description CardSection `json:"description"`
	Criteria    CardSection `json:"criteria"`
	Tag         CardTag     `json:"tag"`
	Retry
}

// Pending reports whether a part of the refinement is not written yet.
func (r *CardRefinement) Pending() bool {
	return r != nil && (r.Description.WrittenAt == "" || r.Criteria.WrittenAt == "" || r.Tag.WrittenAt == "")
}

// Written reports whether every part was written.
func (r *CardRefinement) Written() bool { return r != nil && !r.Pending() }

// CardCheck is the human check of a demand delivered with criteria accepted without verification
// (unverifiable.go), written to its card: the tag HumanCheckTag and a comment with the list and the
// link of the PR/MR. Project and Card name the card: the one of External or, without it, the work
// item of the number in Ref, found in the provider (engine/writeback.go). Retried until it works.
//
// The same write carries the give-up of a demand and its reopening (giveup.go), in Demand.CardNotes:
// Kind says which one (empty: the human check), ID tells the notes of a demand apart, and a write
// without a tag (the reopening) writes only its comment.
type CardCheck struct {
	ID      string      `json:"id,omitempty"`
	Kind    string      `json:"kind,omitempty"`
	Card    int         `json:"card"`
	Project string      `json:"project,omitempty"`
	Comment CardComment `json:"comment"`
	Tag     CardTag     `json:"tag"`
	// Found says how the card was found when the demand had no link to it ("ref").
	Found string `json:"found,omitempty"`
	// Explicit: the write does not depend on the write back of the triage of the product. It is the
	// note of a refusal of the analysis and of the reopening of a refused demand (decision 117):
	// turning the refusal on in the product is what asks for them.
	Explicit bool `json:"explicit,omitempty"`
	Retry
}

// Kinds of the writes of CardCheck besides the human check (CardNoteRefused is in refusal.go).
const (
	CardNoteGivenUp  = "given_up"
	CardNoteReopened = "reopened"
)

// Pending reports whether the tag (when there is one) or the comment is not written yet.
func (c *CardCheck) Pending() bool {
	return c != nil && (c.Comment.WrittenAt == "" || (c.Tag.Name != "" && c.Tag.WrittenAt == ""))
}

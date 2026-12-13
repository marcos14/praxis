package core

const RoomReviewKind = "room_review"

// RoomReview reuses the question ladder in a separate document namespace, so
// stop recovery, coordination, attempts and human decisions cannot consume it.
type RoomReview struct {
	QuestionDoc
	ReviewOf          string `json:"review_of"`
	ReviewSummary     string `json:"review_summary"`
	RequestDecisionID string `json:"request_decision_id"`
	CreatedBy         string `json:"created_by"`
	CreatedByID       string `json:"created_by_id"`
	ReplyKey          string `json:"reply_key,omitempty"`
	ReplyDigest       string `json:"reply_digest,omitempty"`
}

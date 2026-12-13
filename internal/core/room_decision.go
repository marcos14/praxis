package core

import "time"

const RoomDecisionKind = "room_decision"

// A room decision is a reviewable envelope around an existing domain service.
// It never grants authority. Its immutable input and admission survive restart.
type RoomDecision struct {
	ID             string                    `json:"id"`
	ClientKey      string                    `json:"client_key"`
	InputDigest    string                    `json:"input_digest"`
	RoomID         string                    `json:"room_id"`
	Revision       int                       `json:"revision"`
	Status         string                    `json:"status"`
	Kind           string                    `json:"kind"`
	DemandID       string                    `json:"demand_id"`
	QuestionID     string                    `json:"question_id,omitempty"`
	CoordinationID string                    `json:"coordination_id,omitempty"`
	Version        string                    `json:"version"`
	Scope          string                    `json:"scope"`
	Effect         string                    `json:"effect"`
	Targets        []string                  `json:"targets"`
	Text           string                    `json:"text,omitempty"`
	Stages         []Stage                   `json:"stages,omitempty"`
	ExpiresAt      string                    `json:"expires_at,omitempty"`
	ConfirmUntil   string                    `json:"confirm_until"`
	Action         *CoordAction              `json:"action,omitempty"`
	Preexisting    *PreexistingDecisionInput `json:"preexisting,omitempty"`
	ExactPreview   *PreexistingDecision      `json:"exact_preview,omitempty"`
	RegistryID     string                    `json:"registry_id,omitempty"`
	Owner          string                    `json:"owner,omitempty"`
	ReviewOf       string                    `json:"review_of,omitempty"`
	ReviewSummary  string                    `json:"review_summary,omitempty"`
	ReviewVersion  string                    `json:"review_version,omitempty"`
	CreatedBy      string                    `json:"created_by"`
	CreatedByID    string                    `json:"created_by_id"`
	CreatedAt      string                    `json:"created_at"`
	ConfirmedBy    string                    `json:"confirmed_by,omitempty"`
	ConfirmedByID  string                    `json:"confirmed_by_id,omitempty"`
	ConfirmedAt    string                    `json:"confirmed_at,omitempty"`
	FinishedAt     string                    `json:"finished_at,omitempty"`
	Result         string                    `json:"result,omitempty"`
	Error          string                    `json:"error,omitempty"`
	ResultID       string                    `json:"result_id,omitempty"`
	// Admission binds source documents independently of chat traffic and ladder polling.
	DemandVersion       string `json:"demand_version"`
	QuestionVersion     string `json:"question_version,omitempty"`
	CoordinationVersion string `json:"coordination_version,omitempty"`
	RegistryVersion     string `json:"registry_version,omitempty"`
	FactBoundary        int64  `json:"fact_boundary"`
	StopEventID         int64  `json:"stop_event_id"`
	Permission          string `json:"permission"`
}

type RoomDecisionInput struct {
	ReviewOf       string                    `json:"review_of,omitempty"`
	ClientKey      string                    `json:"client_key"`
	Kind           string                    `json:"kind"`
	DemandID       string                    `json:"demand_id"`
	Version        string                    `json:"version"`
	QuestionID     string                    `json:"question_id,omitempty"`
	CoordinationID string                    `json:"coordination_id,omitempty"`
	Text           string                    `json:"text,omitempty"`
	Stages         []Stage                   `json:"stages,omitempty"`
	ExpiresAt      string                    `json:"expires_at,omitempty"`
	Action         *CoordAction              `json:"action,omitempty"`
	Preexisting    *PreexistingDecisionInput `json:"preexisting,omitempty"`
	RegistryID     string                    `json:"registry_id,omitempty"`
	Owner          string                    `json:"owner,omitempty"`
}

func RoomQuestionVersion(q QuestionDoc) string {
	return CaseDigest([]any{q.ID, q.Status, q.StopEventID, q.Ask})
}

// Legacy notes retain their scope. New room notes require explicit recipients
// and validity; malformed metadata is withheld instead of broadening access.
func HumanNotesForStage(notes []HumanNote, stage Stage, now time.Time) []HumanNote {
	out := []HumanNote{}
	for _, n := range notes {
		if n.RoomID != "" || len(n.Stages) > 0 || n.ExpiresAt != "" {
			until, err := time.Parse(time.RFC3339Nano, n.ExpiresAt)
			at, atErr := time.Parse(time.RFC3339Nano, n.At)
			found := false
			for _, s := range n.Stages {
				found = found || s == stage
			}
			if !found || err != nil || atErr != nil || now.Before(at) || !now.Before(until) {
				continue
			}
		}
		out = append(out, n)
	}
	return out
}

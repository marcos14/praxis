package core

// Checkpoint is unapproved development work. Its manifest and bytes are owned by the
// controller, outside every directory mounted writable by a harness.
type Checkpoint struct {
	ID           string `json:"id"`
	DemandID     string `json:"demand_id"`
	RunID        string `json:"run_id"`
	Stage        Stage  `json:"stage"`
	Iteration    int    `json:"iteration"`
	CandidateSHA string `json:"candidate_sha"`
	BaseTree     string `json:"base_tree"`
	Digest       string `json:"digest"`
	Bytes        int    `json:"bytes"`
	Files        int    `json:"files"`
	CreatedAt    string `json:"created_at"`
}

// CheckpointResult describes collection or restoration, never a stage verdict.
type CheckpointResult struct {
	Status string `json:"status"` // saved, restored, unavailable, rejected, obsolete
	At     string `json:"at"`
	ID     string `json:"id,omitempty"`
	Detail string `json:"detail"`
}

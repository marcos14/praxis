package core

import (
	"crypto/sha256"
	"encoding/hex"
)

// Shared rooms are human discussion, not model turns or stage instructions.
const ChatShared = "shared"
const RoomMaxParticipants = 50
const RoomMaxMessages = 100000
const RoomMaxPage = 100

type ChatParticipant struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (c ChatDoc) Shared() bool { return c.Scope == ChatShared }

func (c ChatDoc) HasParticipant(id string) bool {
	for _, p := range c.Participants {
		if p.ID == id {
			return true
		}
	}
	return false
}

// The entity, never the opener, determines a room's durable identity.
func SharedRoomID(demandID, incidentID string) string {
	h := sha256.Sum256([]byte("praxis-room-v1\x00" + demandID + "\x00" + incidentID))
	return hex.EncodeToString(h[:12])
}

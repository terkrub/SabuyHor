package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// LineChatMessage stores one turn of conversation between a tenant and the
// LINE AI assistant. Used as short-term memory so the model can interpret
// follow-up messages like "ยืนยัน" in the context of the previous
// assistant reply (e.g. confirming a move-out request).
//
// Records auto-expire after 30 minutes via TTL on `created_at`. We keep
// memory short on purpose: long-running context costs tokens, encourages
// the model to drift, and isn't useful for stateful workflows that should
// be recorded in their own DB tables anyway.
//
// Privacy: scoped by (apartment_id, line_user_id). A tenant's chat history
// can never leak to another room or another apartment.
type LineChatMessage struct {
	ID          bson.ObjectID `bson:"_id,omitempty"`
	ApartmentID bson.ObjectID `bson:"apartment_id"`
	LineUserID  string        `bson:"line_user_id"`

	// Role mirrors the OpenAI chat-completions roles: "user" or "assistant".
	// We do NOT persist tool / tool-result messages — those are intermediate
	// state that should stay inside a single agent loop, not bleed across
	// turns. Only the user's text and the assistant's final reply.
	Role    string `bson:"role"`
	Content string `bson:"content"`

	CreatedAt time.Time `bson:"created_at"`
}

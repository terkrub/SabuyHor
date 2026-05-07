package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// MoveOutRequestStatus tracks the approval lifecycle of a tenant-initiated
// move-out request.
type MoveOutRequestStatus string

const (
	// MoveOutPending — tenant submitted via LINE AI; owner hasn't reviewed.
	MoveOutPending MoveOutRequestStatus = "pending"
	// MoveOutApproved — owner accepted; the room's move_out_at is updated.
	MoveOutApproved MoveOutRequestStatus = "approved"
	// MoveOutRejected — owner declined the request. Tenant stays.
	MoveOutRejected MoveOutRequestStatus = "rejected"
	// MoveOutCancelled — tenant withdrew the request before owner decided
	// (future: exposed via a "cancel my request" tool).
	MoveOutCancelled MoveOutRequestStatus = "cancelled"
)

// MoveOutRequest is a tenant-initiated request to move out, captured by
// the LINE AI assistant after explicit confirmation. The owner reviews
// and approves/rejects in the dashboard. Approving syncs the requested
// date onto the room (room.move_out_at) so other systems pick it up.
//
// Owner-scoped: every record carries OwnerID so list/get queries can
// never leak across owners.
type MoveOutRequest struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id"`
	OwnerID     bson.ObjectID `bson:"owner_id"      json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id"  json:"apartmentId"`
	RoomID      bson.ObjectID `bson:"room_id"       json:"roomId"`

	// Denormalised for the owner inbox so list queries don't have to
	// re-fetch the room — the values are snapshotted at request time so
	// stale tenant changes don't rewrite past requests.
	RoomNumber  string `bson:"room_number"            json:"roomNumber"`
	TenantName  string `bson:"tenant_name"            json:"tenantName"`
	TenantPhone string `bson:"tenant_phone,omitempty" json:"tenantPhone,omitempty"`

	// LineUserID — who actually submitted, for traceability.
	LineUserID string `bson:"line_user_id" json:"lineUserId"`
	// Source distinguishes AI-generated requests from any future
	// owner/manual entries.
	Source string `bson:"source" json:"source"` // "line_ai" | "manual"

	// RequestedDate is the move-out date the tenant proposed, ISO format
	// (YYYY-MM-DD). The AI converts user-supplied Buddhist dates upstream.
	RequestedDate string `bson:"requested_date" json:"requestedDate"`
	// Reason — optional; free-form, in whatever language the tenant typed.
	Reason string `bson:"reason,omitempty" json:"reason,omitempty"`

	Status    MoveOutRequestStatus `bson:"status"               json:"status"`
	OwnerNote string               `bson:"owner_note,omitempty" json:"ownerNote,omitempty"`
	DecidedAt *time.Time           `bson:"decided_at,omitempty" json:"decidedAt,omitempty"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
}

// UpdateMoveOutRequestStatusRequest is the payload for PATCH
// /api/move-out-requests/{id}/status. Only "approved" and "rejected" are
// valid via this endpoint; "pending" is set on creation, "cancelled" is
// set via a tenant tool (future).
type UpdateMoveOutRequestStatusRequest struct {
	Status    MoveOutRequestStatus `json:"status"`
	OwnerNote string               `json:"ownerNote"`
}

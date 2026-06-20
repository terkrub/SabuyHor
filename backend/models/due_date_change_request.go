package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// DueDateChangeRequestStatus tracks the approval lifecycle of a tenant request
// to move a bill's due date.
type DueDateChangeRequestStatus string

const (
	DueDateChangePending   DueDateChangeRequestStatus = "pending"
	DueDateChangeApproved  DueDateChangeRequestStatus = "approved"
	DueDateChangeRejected  DueDateChangeRequestStatus = "rejected"
	DueDateChangeCancelled DueDateChangeRequestStatus = "cancelled"
)

// DueDateChangeRequest is a tenant-initiated request (captured by the LINE AI)
// to move the due date of THIS month's bill — usually to avoid the late
// penalty. The owner approves/rejects on the dashboard; approving rewrites the
// bill's due_date so the live-computed penalty resets to the new date.
//
// Owner-scoped: every record carries OwnerID so list/get queries can never
// leak across owners.
type DueDateChangeRequest struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id"`
	OwnerID     bson.ObjectID `bson:"owner_id"      json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id"  json:"apartmentId"`
	RoomID      bson.ObjectID `bson:"room_id"       json:"roomId"`
	RoomNumber  string        `bson:"room_number"   json:"roomNumber"`
	TenantName  string        `bson:"tenant_name"   json:"tenantName"`
	TenantPhone string        `bson:"tenant_phone,omitempty" json:"tenantPhone,omitempty"`
	LineUserID  string        `bson:"line_user_id"  json:"lineUserId"`
	Source      string        `bson:"source"        json:"source"`

	// The targeted bill (always the current month's bill).
	BillID         bson.ObjectID `bson:"bill_id"          json:"billId"`
	BillNumber     string        `bson:"bill_number"      json:"billNumber"`
	BillMonth      int           `bson:"bill_month"       json:"billMonth"`
	BillYear       int           `bson:"bill_year"        json:"billYear"`
	CurrentDueDate string        `bson:"current_due_date" json:"currentDueDate"` // ISO YYYY-MM-DD
	RequestedDate  string        `bson:"requested_date"   json:"requestedDate"`  // ISO YYYY-MM-DD

	Reason    string                     `bson:"reason,omitempty"     json:"reason,omitempty"`
	Status    DueDateChangeRequestStatus `bson:"status"               json:"status"`
	OwnerNote string                     `bson:"owner_note,omitempty" json:"ownerNote,omitempty"`
	DecidedAt *time.Time                 `bson:"decided_at,omitempty" json:"decidedAt,omitempty"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
}

// UpdateDueDateChangeStatusRequest is the owner approve/reject payload.
type UpdateDueDateChangeStatusRequest struct {
	Status    DueDateChangeRequestStatus `json:"status"`
	OwnerNote string                     `json:"ownerNote"`
}

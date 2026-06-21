package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// MaintenanceRequestStatus tracks the work lifecycle of a tenant-initiated
// maintenance / repair request ("แจ้งซ่อม").
type MaintenanceRequestStatus string

const (
	// MaintPending — tenant submitted via LINE AI; owner hasn't started.
	MaintPending MaintenanceRequestStatus = "pending"
	// MaintInProgress — owner acknowledged and is working on it.
	MaintInProgress MaintenanceRequestStatus = "in_progress"
	// MaintDone — repair completed.
	MaintDone MaintenanceRequestStatus = "done"
	// MaintRejected — owner declined to act on the request.
	MaintRejected MaintenanceRequestStatus = "rejected"
	// MaintCancelled — tenant withdrew the request (via the AI cancel tool).
	MaintCancelled MaintenanceRequestStatus = "cancelled"
)

// IsOpenMaintenanceStatus reports whether a request is still active — i.e.
// the owner could still attach incoming tenant photos to it.
func IsOpenMaintenanceStatus(s MaintenanceRequestStatus) bool {
	return s == MaintPending || s == MaintInProgress
}

// MaintenanceRequest is a tenant-initiated repair/maintenance report,
// captured by the LINE AI assistant after explicit confirmation. The owner
// works it through pending → in_progress → done (or rejects). Tenant photos
// are stored as separate MaintenanceAttachment documents linked by ID.
//
// Owner-scoped: every record carries OwnerID so list/get queries can never
// leak across owners. Mirrors MoveOutRequest.
type MaintenanceRequest struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id"`
	OwnerID     bson.ObjectID `bson:"owner_id"      json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id"  json:"apartmentId"`
	RoomID      bson.ObjectID `bson:"room_id"       json:"roomId"`

	// Denormalised for the owner inbox, snapshotted at request time.
	RoomNumber  string `bson:"room_number"            json:"roomNumber"`
	TenantName  string `bson:"tenant_name"            json:"tenantName"`
	TenantPhone string `bson:"tenant_phone,omitempty" json:"tenantPhone,omitempty"`

	// LineUserID — who submitted, for traceability + photo linking.
	LineUserID string `bson:"line_user_id" json:"lineUserId"`
	Source     string `bson:"source"       json:"source"` // "line_ai" | "manual"

	// Category — a short Thai bucket the AI infers from the description
	// (e.g. "ไฟฟ้า", "ประปา", "แอร์", "เฟอร์นิเจอร์", "อื่นๆ"). Free-form;
	// used only for a tag in the inbox.
	Category string `bson:"category,omitempty" json:"category,omitempty"`
	// Description — free-form tenant text in whatever language they typed.
	Description string `bson:"description" json:"description"`

	// ImageCount — denormalised number of attached photos, maintained via
	// IncImageCount so the inbox can show a camera badge without an extra
	// query per row.
	ImageCount int `bson:"image_count" json:"imageCount"`

	Status    MaintenanceRequestStatus `bson:"status"               json:"status"`
	OwnerNote string                   `bson:"owner_note,omitempty" json:"ownerNote,omitempty"`
	// DoneAt — stamped when status moves to done/rejected/cancelled.
	DoneAt *time.Time `bson:"done_at,omitempty" json:"doneAt,omitempty"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
}

// UpdateMaintenanceRequestStatusRequest is the payload for PATCH
// /api/maintenance-requests/{id}/status. Valid targets: in_progress,
// done, rejected. "pending" is set on creation; "cancelled" is tenant-only.
type UpdateMaintenanceRequestStatusRequest struct {
	Status    MaintenanceRequestStatus `json:"status"`
	OwnerNote string                   `json:"ownerNote"`
}

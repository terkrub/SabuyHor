package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// MaintenanceAttachment is a single tenant-uploaded photo for a maintenance
// request. Raw bytes are stored inline (same proven pattern as bill
// attachments / slip verification) — capped well under the 16MB BSON limit
// by LINE's 10MB content ceiling. Bytes are never serialised to JSON; the
// admin page streams them through a protected, owner-scoped endpoint.
//
// "Orphan" support: a photo can arrive over LINE BEFORE the tenant has
// described the issue (so no request exists yet). It's stored with a zero
// MaintenanceRequestID and linked once the AI files the request.
type MaintenanceAttachment struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id"`
	OwnerID     bson.ObjectID `bson:"owner_id"      json:"-"`
	ApartmentID bson.ObjectID `bson:"apartment_id"  json:"-"`
	RoomID      bson.ObjectID `bson:"room_id"       json:"-"`
	// MaintenanceRequestID is zero while the photo is an "orphan" (uploaded
	// before the request was filed); set once linked.
	MaintenanceRequestID bson.ObjectID `bson:"maintenance_request_id,omitempty" json:"-"`

	// LineUserID — who uploaded it, used to link orphans to the right request.
	LineUserID string `bson:"line_user_id" json:"-"`

	MimeType string `bson:"mime_type" json:"mimeType"`
	Data     []byte `bson:"data"      json:"-"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
}

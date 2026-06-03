package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// BillReminder is a ledger row written every time the auto-reminder
// worker pushes a LINE message for an overdue bill. Two reasons it
// exists separately from bills.bill_id:
//
//   - Idempotency: the worker may tick more than once before the
//     daysOverdue counter rolls over. A unique index on
//     (bill_id, sent_on_day) makes double-sends impossible even if
//     the worker is restarted mid-sweep.
//   - Audit / debugging: owners can ask "did the tenant get the
//     5-day-overdue ping?" and we can answer without scanning logs.
//
// `SentOnDay` is the calendar day (YYYY-MM-DD) in Bangkok time, NOT
// a timestamp. Using a date string for the dedup key keeps the
// unique index small and avoids timezone hairsplitting at 00:00.
type BillReminder struct {
	ID          bson.ObjectID `bson:"_id,omitempty"   json:"id"`
	OwnerID     bson.ObjectID `bson:"owner_id"        json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id"    json:"apartmentId"`
	BillID      bson.ObjectID `bson:"bill_id"         json:"billId"`
	SentOnDay   string        `bson:"sent_on_day"     json:"sentOnDay"`
	DaysOverdue int           `bson:"days_overdue"    json:"daysOverdue"`
	LineUserID  string        `bson:"line_user_id"    json:"lineUserId"`
	CreatedAt   time.Time     `bson:"created_at"      json:"createdAt"`
}

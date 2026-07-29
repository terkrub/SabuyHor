package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// MoveOutBill is the end-of-tenancy settlement document ("บิลย้ายออก /
// ใบคืนเงินประกัน"). It records the deposit held for the room, the itemised
// deductions the owner applied (damage, cleaning, unpaid utilities, …) and
// the resulting money flow. Creating one is the action that COMPLETES a
// move-out: the room's tenant data is cleared and the old tenant's LINE
// binding is swept, exactly like the manual "ล้างข้อมูลผู้เช่า" flow.
//
// Settlement math keeps two non-negative fields instead of one signed total
// (the move-in bill clamps its grand total to 0, which would silently eat a
// refund): RefundAmount is what the owner returns to the tenant, DueAmount
// is what the tenant still owes when deductions exceed the deposit. At most
// one of the two is non-zero.
type MoveOutBill struct {
	ID          bson.ObjectID `bson:"_id,omitempty"  json:"id"`
	OwnerID     bson.ObjectID `bson:"owner_id"       json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id"   json:"apartmentId"`
	RoomID      bson.ObjectID `bson:"room_id"        json:"roomId"`

	// Snapshotted at issuance — the room's tenant fields are cleared right
	// after, so this record is the only durable trace of the tenancy.
	RoomNumber  string `bson:"room_number"            json:"roomNumber"`
	TenantName  string `bson:"tenant_name"            json:"tenantName"`
	TenantPhone string `bson:"tenant_phone,omitempty" json:"tenantPhone,omitempty"`

	BillDate    string `bson:"bill_date"     json:"billDate"`
	BillNumber  string `bson:"bill_number"   json:"billNumber"`
	MoveInDate  string `bson:"move_in_date"  json:"moveInDate"`
	MoveOutDate string `bson:"move_out_date" json:"moveOutDate"`

	// Deposit actually held at settlement time (owner-editable in the modal;
	// prefilled from room.deposit).
	Deposit float64 `bson:"deposit" json:"deposit"`
	// Key/keycard deposit returned alongside the room deposit. KeyCount is
	// prefilled from room.key_cards, KeyFee (per key) from the apartment's
	// most recent move-out bill — each apartment charges its own rate.
	// KeyDeposit = KeyCount × KeyFee.
	KeyCount   int     `bson:"key_count,omitempty"   json:"keyCount"`
	KeyFee     float64 `bson:"key_fee,omitempty"     json:"keyFee"`
	KeyDeposit float64 `bson:"key_deposit,omitempty" json:"keyDeposit"`
	// ExtraRefunds are owner-added return lines beyond the deposits (e.g.
	// prepaid rent) — the money-back mirror of the deduction rows.
	ExtraRefunds     []DeductionLine `bson:"extra_refunds,omitempty" json:"extraRefunds"`
	ExtraRefundTotal float64         `bson:"extra_refund_total,omitempty" json:"extraRefundTotal"`
	// Lines are the final-period utility charges (water/electric) computed
	// from the monthly bill template's meter items: last recorded reading →
	// current reading at handover. Subtotal is their sum.
	Lines          []GeneratedBillLine `bson:"lines"           json:"lines"`
	Subtotal       float64             `bson:"subtotal"        json:"subtotal"`
	DeductionLines []DeductionLine     `bson:"deduction_lines" json:"deductionLines"`
	DeductionTotal float64             `bson:"deduction_total" json:"deductionTotal"`
	// RefundAmount = max(0, Deposit + KeyDeposit + ExtraRefundTotal
	//                        - Subtotal - DeductionTotal).
	RefundAmount float64 `bson:"refund_amount" json:"refundAmount"`
	// DueAmount is the clamped inverse — what the tenant still owes.
	DueAmount float64 `bson:"due_amount" json:"dueAmount"`

	// pending = refund not yet paid out (or extra charge not yet collected);
	// paid = settled; void = cancelled. Voiding does NOT restore the room —
	// the vacate already happened.
	Status BillStatus `bson:"status" json:"status"`
	Note   string     `bson:"note,omitempty" json:"note,omitempty"`

	FinanceEntryID *bson.ObjectID `bson:"finance_entry_id,omitempty" json:"financeEntryId,omitempty"`

	// LineUserID is the tenant's LINE identity captured at issuance — the
	// room's link is swept as part of the same request, so this snapshot is
	// what lets the owner send the settlement to the tenant afterwards.
	LineUserID string `bson:"line_user_id,omitempty" json:"lineUserId,omitempty"`

	// Identity/payment header for printing. Reuses the move-in snapshot type;
	// sourced from the move-in template merged with the apartment profile.
	TemplateSnapshot MoveInBillTemplateSnapshot `bson:"template_snapshot" json:"templateSnapshot"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
	// CreatedByUserID — actor identity (see FinanceEntry comment).
	CreatedByUserID bson.ObjectID `bson:"created_by_user_id,omitempty" json:"createdByUserId,omitempty"`
}

type CreateMoveOutBillRequest struct {
	RoomID      string `json:"roomId"`
	BillDate    string `json:"billDate"`
	MoveOutDate string `json:"moveOutDate"`
	// Deposit held — the modal prefills room.deposit but the owner can adjust
	// (e.g. the recorded amount was stale).
	Deposit float64 `json:"deposit"`
	// Key deposit inputs: count prefilled from room.key_cards, per-key fee
	// from the apartment's last move-out bill.
	KeyCount int     `json:"keyCount"`
	KeyFee   float64 `json:"keyFee"`
	// Owner-added return lines (same row shape as deductions).
	ExtraRefunds []DeductionLine `json:"extraRefunds"`
	// Final-period meter readings, keyed to the MONTHLY bill template's meter
	// items (same itemIds keep the meter_readings history continuous for the
	// next tenant). Only items sent here are charged — the modal lets the
	// owner exclude a utility entirely.
	MeterReadings []MeterReading `json:"meterReadings"`
	// Per-item price/qty overrides for the meter lines (same semantics as
	// the monthly/move-in bill).
	ItemOverrides []ItemOverride  `json:"itemOverrides"`
	Deductions    []DeductionLine `json:"deductions"`
	Note          string          `json:"note"`
}

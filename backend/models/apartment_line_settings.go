package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// ApartmentLineSettings stores the LINE Messaging API credentials and
// configuration for ONE apartment. Owners bring their own LINE Channel —
// every apartment is isolated to its own channel + bot.
//
// Tokens are sensitive. The repository layer always returns the full record
// (so the webhook handler can verify signatures); the controller layer is
// responsible for masking tokens before serialising to API responses.
type ApartmentLineSettings struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id,omitempty"`
	OwnerID     bson.ObjectID `bson:"owner_id"      json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id"  json:"apartmentId"`

	// ChannelAccessToken is the long-lived token used to call the LINE
	// Messaging API to push/reply messages. Server-side only.
	ChannelAccessToken string `bson:"channel_access_token" json:"channelAccessToken"`

	// ChannelSecret is used to verify the X-Line-Signature header on
	// incoming webhook events.
	ChannelSecret string `bson:"channel_secret" json:"channelSecret"`

	// Display-only metadata — convenience for the UI.
	LineOfficialID string `bson:"line_official_id" json:"lineOfficialId"`
	BasicID        string `bson:"basic_id"         json:"basicId"`

	Enabled       bool       `bson:"enabled"                  json:"enabled"`
	WebhookSetUpAt *time.Time `bson:"webhook_set_up_at,omitempty" json:"webhookSetUpAt,omitempty"`

	// AIEnabled gates the free-text AI assistant. Off by default — owners
	// must opt in per apartment. When false, free-text messages get the
	// generic "please type a 6-digit code" reply.
	AIEnabled bool `bson:"ai_enabled" json:"aiEnabled"`

	// OwnerLineUserID — LINE user ID of the owner. When set, the system
	// pushes notifications here for tenant-initiated events that need
	// the owner's attention (new move-out requests, new maintenance, etc).
	// The owner adds the bot as a friend, then marks themselves on the
	// LINE users page.
	OwnerLineUserID string `bson:"owner_line_user_id,omitempty" json:"ownerLineUserId,omitempty"`

	// Message templates — owner-customisable text sent alongside each bill.
	// Both support placeholder substitution (Thai keys, owner-friendly):
	//   {ชื่อผู้เช่า}, {หมายเลขห้อง}, {เลขที่บิล}, {งวด},
	//   {ยอดรวม}, {กำหนดชำระ}, {ชื่อหอพัก}
	// Empty values fall back to DefaultMonthlyBillMessage / DefaultMoveInBillMessage.
	MessageMonthlyBill string `bson:"message_monthly_bill" json:"messageMonthlyBill"`
	MessageMoveInBill  string `bson:"message_move_in_bill" json:"messageMoveInBill"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
}

// DefaultMonthlyBillMessage and DefaultMoveInBillMessage ship as the
// pre-filled values shown in the editor. They use Thai placeholders so a
// fresh install already has a usable, friendly message and the placeholder
// names are intuitive to landlord owners.
const DefaultMonthlyBillMessage = `สวัสดีคุณ {ชื่อผู้เช่า} 🏠
บิลค่าเช่าห้อง {หมายเลขห้อง} ประจำ{งวด} ออกแล้วค่ะ

ยอดรวม: {ยอดรวม} บาท
{กำหนดชำระ}

ขอบคุณที่ใช้บริการ 😊`

const DefaultMoveInBillMessage = `ยินดีต้อนรับ คุณ {ชื่อผู้เช่า}! 🎉
นี่คือบิลแรกเข้าสำหรับห้อง {หมายเลขห้อง}

ยอดรวม: {ยอดรวม} บาท

หากมีคำถาม สอบถามได้ตลอดนะคะ`

// DefaultMoveOutBillMessage — sent with the move-out settlement bill. There
// is no per-apartment editor for this yet; the owner can still edit the text
// per-send in the send-to-LINE modal.
const DefaultMoveOutBillMessage = `สวัสดีคุณ {ชื่อผู้เช่า} 🙏
สรุปการย้ายออกห้อง {หมายเลขห้อง} ({งวด})

{ยอดรวม}

ขอบคุณที่พักกับเรา หากมีคำถามสอบถามได้เลยนะคะ`

// UpsertApartmentLineSettingsRequest is the payload for PUT
// /api/apartments/{apartmentId}/line-settings. An empty token/secret means
// "do not change" so the owner doesn't have to retype them every time they
// edit other fields.
type UpsertApartmentLineSettingsRequest struct {
	ChannelAccessToken *string `json:"channelAccessToken"` // nil/empty = no change
	ChannelSecret      *string `json:"channelSecret"`      // nil/empty = no change
	LineOfficialID     *string `json:"lineOfficialId"`
	BasicID            *string `json:"basicId"`
	Enabled            *bool   `json:"enabled"`
	AIEnabled          *bool   `json:"aiEnabled"`
	OwnerLineUserID    *string `json:"ownerLineUserId"` // "" = clear, nil = no change
	MessageMonthlyBill *string `json:"messageMonthlyBill"`
	MessageMoveInBill  *string `json:"messageMoveInBill"`
}

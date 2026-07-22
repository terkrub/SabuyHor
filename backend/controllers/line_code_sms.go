package controllers

import (
	"context"
	"log"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// LineCodeSMS texts a room's 6-digit LINE link code to the tenant's phone the
// moment a NEW tenant lands in a room (room create with a phone, tenant-phone
// change on update, or a move-in bill stamping a tenant). The tenant can then
// add the apartment's LINE bot and type the code — no owner hand-off needed.
//
// Everything here is BEST-EFFORT: the room/bill write has already succeeded,
// so failures only log. Dispatch runs detached so a slow SMS provider can
// never hold up the owner's save.
type LineCodeSMS struct {
	SMS    *helpers.BoostSMSClient
	Sender string
	// LineSettings gates sending: an apartment with no working LINE bot has
	// nothing the code could link to, so no SMS is sent.
	LineSettings *repositories.ApartmentLineSettingsRepository
	Codes        *repositories.RoomLineLinkCodeRepository
}

// Dispatch fires the SMS in the background. Nil-safe on every dependency so
// controllers can call it unconditionally.
func (s *LineCodeSMS) Dispatch(ownerID, apartmentID, roomID bson.ObjectID, roomNumber, phone string) {
	if s == nil || s.SMS == nil || !s.SMS.Enabled() ||
		s.LineSettings == nil || s.Codes == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		s.send(ctx, ownerID, apartmentID, roomID, roomNumber, phone)
	}()
}

// send does the actual work synchronously — split from Dispatch so tests can
// call it without racing a goroutine.
func (s *LineCodeSMS) send(ctx context.Context, ownerID, apartmentID, roomID bson.ObjectID, roomNumber, phone string) {
	to := normalizeThaiMobile(phone)
	if to == "" {
		log.Printf("line-code sms: room=%s unusable phone %q — skipped", roomID.Hex(), phone)
		return
	}

	settings, err := s.LineSettings.GetByApartment(ctx, ownerID, apartmentID)
	if err != nil || settings == nil || !settings.Enabled || settings.ChannelAccessToken == "" {
		// No working bot → the code would lead nowhere. Not an error.
		return
	}

	// Reuse the active code when one exists (the owner may have already shown
	// it to the tenant); only mint when the room has none — e.g. right after
	// the tenant-turnover sweep wiped the old tenant's code.
	code, err := s.Codes.GetActiveByRoom(ctx, ownerID, apartmentID, roomID)
	if err != nil {
		log.Printf("line-code sms: room=%s load code: %v", roomID.Hex(), err)
		return
	}
	if code == nil {
		fresh, err := helpers.GenerateLinkCode()
		if err != nil {
			log.Printf("line-code sms: room=%s generate: %v", roomID.Hex(), err)
			return
		}
		code = &models.RoomLineLinkCode{
			OwnerID:     ownerID,
			ApartmentID: apartmentID,
			RoomID:      roomID,
			RoomNumber:  roomNumber,
			Code:        fresh,
			// Same ~no-expiry horizon as owner-generated codes; invalidation
			// is explicit (rotation or the turnover sweep).
			ExpiresAt: time.Now().UTC().AddDate(100, 0, 0),
		}
		if err := s.Codes.Replace(ctx, code); err != nil {
			log.Printf("line-code sms: room=%s save code: %v", roomID.Hex(), err)
			return
		}
	}

	msg := lineCodeSMSText(roomNumber, code.Code, settings.BasicID)
	res, err := s.SMS.SendSMS(ctx, s.Sender, to, msg)
	if err != nil {
		log.Printf("line-code sms: room=%s to=%s send failed: %v", roomID.Hex(), to, err)
		return
	}
	log.Printf("line-code sms: room=%s to=%s sent id=%s status=%s remaining=%d",
		roomID.Hex(), to, res.ID, res.Status, res.Remaining)
}

// lineCodeSMSText builds the tenant-facing Thai SMS. Kept short — Thai SMS
// segments at ~70 chars. When the apartment's LINE Basic ID is known, an
// add-friend link is included so the tenant can tap straight into the bot.
func lineCodeSMSText(roomNumber, code, basicID string) string {
	var b strings.Builder
	b.WriteString("รหัสเชื่อม LINE ห้อง ")
	b.WriteString(roomNumber)
	b.WriteString(": ")
	b.WriteString(code)
	b.WriteString("\n")
	if id := strings.TrimPrefix(strings.TrimSpace(basicID), "@"); id != "" {
		b.WriteString("เพิ่มเพื่อน https://line.me/R/ti/p/%40")
		b.WriteString(id)
		b.WriteString(" แล้วพิมพ์รหัสนี้ในแชท")
	} else {
		b.WriteString("เพิ่มเพื่อน LINE ของหอพัก แล้วพิมพ์รหัสนี้ในแชท")
	}
	return b.String()
}

// normalizeThaiMobile coerces owner-typed phone formats to Boost's local
// "0XXXXXXXXX" shape. Returns "" when the input can't be a Thai mobile —
// callers skip the SMS rather than burn one on a number that can't receive it.
func normalizeThaiMobile(phone string) string {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, phone)
	switch {
	case strings.HasPrefix(digits, "0066"):
		digits = "0" + digits[4:]
	case strings.HasPrefix(digits, "66") && len(digits) >= 11:
		digits = "0" + digits[2:]
	}
	// Thai mobiles are 10 digits starting 06/08/09.
	if len(digits) == 10 && (strings.HasPrefix(digits, "06") ||
		strings.HasPrefix(digits, "08") || strings.HasPrefix(digits, "09")) {
		return digits
	}
	return ""
}

package controllers

import (
	"context"
	"fmt"
	"log"
	"time"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// BillReminderWorker pushes a LINE reminder for every overdue bill
// whose daysOverdue is a positive multiple of 5 (day 5, 10, 15, …),
// once per calendar day. Tick(ctx) is the single entry point — call
// it from a ticker in main.go.
//
// Safety guarantees:
//   - Idempotent: the bill_reminders unique (bill_id, sent_on_day)
//     index makes double-sends impossible even on a flapping ticker.
//   - Time-of-day gated: only fires between 09:00 and 21:00 Asia/
//     Bangkok so tenants don't get pinged at 3 AM. Outside that
//     window, Tick is a no-op.
//   - Skips apartments with auto_reminder_enabled = false (owner
//     can pause without disabling penalties).
//   - Skips bills with no linked LINE user (nothing to push to).
//
// Why "every 5 days while overdue" and not a more elaborate schedule?
// Simpler config + matches what the user asked for. If someone wants
// a more elaborate cadence later, expose a per-apartment "intervals"
// array; for now, 5 is a constant.
const reminderIntervalDays = 5

type BillReminderWorker struct {
	Apartments   *repositories.ApartmentRepository
	Bills        *repositories.BillRepository
	LineUsers    *repositories.ApartmentLineUserRepository
	LineSettings *repositories.ApartmentLineSettingsRepository
	Reminders    *repositories.BillReminderRepository
}

// Tick runs one sweep. Safe to call frequently — the time-of-day gate
// + dedup index ensure at most one reminder per bill per day. ctx is
// the per-tick deadline; the caller (main.go) should give it a
// generous timeout (e.g. 45s for a busy server).
func (w *BillReminderWorker) Tick(ctx context.Context) {
	if w == nil {
		return
	}
	now := time.Now()
	bkkNow := now.In(bangkokLocationForReminders())
	hour := bkkNow.Hour()
	if hour < 9 || hour >= 21 {
		// Outside business hours — silent no-op so the ticker can
		// still call us every minute without spamming logs.
		return
	}
	today := bkkNow.Format("2006-01-02")

	apts, err := w.Apartments.ListWithAutoReminder(ctx)
	if err != nil {
		log.Printf("reminder worker: list apartments failed: %v", err)
		return
	}

	totalSent := 0
	for i := range apts {
		apt := &apts[i]
		sent := w.sweepApartment(ctx, apt, today, now)
		totalSent += sent
	}
	if totalSent > 0 {
		log.Printf("reminder worker: sent %d reminders on %s", totalSent, today)
	}
}

// sweepApartment processes one apartment. Returns the number of
// reminders actually pushed. Errors are logged + swallowed — one
// apartment's misconfiguration shouldn't stop the rest.
func (w *BillReminderWorker) sweepApartment(
	ctx context.Context, apt *models.Apartment, today string, now time.Time,
) int {
	// LINE channel must be configured + enabled, or there's no way
	// to push.
	settings, err := w.LineSettings.GetByApartment(ctx, apt.OwnerID, apt.ID)
	if err != nil || settings == nil || !settings.Enabled ||
		settings.ChannelAccessToken == "" {
		return 0
	}

	bills, err := w.Bills.ListByApartment(ctx, apt.OwnerID, apt.ID, 0, 0)
	if err != nil {
		log.Printf("reminder worker: list bills apt=%s: %v", apt.ID.Hex(), err)
		return 0
	}

	sent := 0
	lineClient := helpers.NewLineClient(settings.ChannelAccessToken)

	for i := range bills {
		b := &bills[i]
		if b.Status != models.BillStatusPending {
			continue
		}
		// Legacy fallback: when the bill predates the penalty
		// snapshot, use the apartment's current settings instead
		// of computing zero. Matches the bill list / detail
		// behavior — without this, legacy bills would silently
		// skip the every-5-days ping.
		dueDate, perDay, enabled := resolveBillPenaltyTerms(b, apt)
		days, penalty := helpers.ComputePenalty(dueDate, perDay, enabled, now)
		if days <= 0 || days%reminderIntervalDays != 0 {
			continue
		}
		// Idempotency pre-check — saves the work of building the
		// message + finding the recipient when we already pinged
		// today. The repo.Record() unique index is the actual
		// guarantee; this is just an optimization.
		already, _ := w.Reminders.HasSentOnDay(ctx, b.ID, today)
		if already {
			continue
		}

		// Resolve recipient. No linked LINE user = nothing to push,
		// not an error.
		lineUser, err := w.LineUsers.GetActiveByRoom(ctx, apt.OwnerID, apt.ID, b.RoomID)
		if err != nil || lineUser == nil {
			continue
		}

		text := buildReminderText(b, days, penalty, settings.MessageMonthlyBill, apt.Name)
		msgs := []helpers.LineMessage{helpers.LineTextMessage(text)}

		// Best-effort: dedup row goes FIRST. If the insert succeeds
		// we own the slot for today; if it duplicates, somebody
		// else pushed and we should not push again.
		ok, err := w.Reminders.Record(ctx, &models.BillReminder{
			OwnerID:     apt.OwnerID,
			ApartmentID: apt.ID,
			BillID:      b.ID,
			SentOnDay:   today,
			DaysOverdue: days,
			LineUserID:  lineUser.LineUserID,
		})
		if err != nil {
			log.Printf("reminder worker: record dedup row bill=%s: %v", b.ID.Hex(), err)
			continue
		}
		if !ok {
			// Race: another sweep beat us. Skip the push.
			continue
		}

		if err := lineClient.Push(ctx, lineUser.LineUserID, msgs); err != nil {
			// Push failed AFTER we wrote the dedup row. That means
			// we won't retry today — by design. Logged so the
			// owner can manually re-send if they care. Retrying on
			// transient errors is future work; for now, treat the
			// reminder as "owner already knew this might happen".
			log.Printf("reminder worker: push failed bill=%s line_user=%s: %v",
				b.ID.Hex(), lineUser.LineUserID, err)
			continue
		}
		sent++
	}
	return sent
}

// buildReminderText renders the LINE message body. Keep it short —
// tenants read these on a phone, so the structure is:
//   1. Headline ("overdue X days")
//   2. Identifying info (apartment / room / month)
//   3. Money breakdown (base, fine, total)
// Owner's custom MessageMonthlyBill is NOT used here — that template
// is the "new bill" announcement, not a follow-up. A separate
// template would be nicer but adds settings surface for v1.
func buildReminderText(b *models.Bill, days int, penalty float64, _ string, aptName string) string {
	thaiMonth := thaiMonthName(b.Month)
	total := b.GrandTotal + penalty

	header := fmt.Sprintf("🔔 แจ้งเตือนค่าบิลค้างชำระ (%d วัน)", days)
	apt := aptName
	if apt == "" {
		apt = "หอพัก"
	}
	body := fmt.Sprintf(
		"\n\n%s · ห้อง %s"+
			"\nงวด %s %d"+
			"\n\nค่าบิล: %s บาท"+
			"\nค่าปรับ %d วัน: %s บาท"+
			"\nรวมต้องชำระ: %s บาท"+
			"\n\nกรุณาชำระโดยเร็วที่สุดค่ะ 🙏",
		apt, b.RoomNumber,
		thaiMonth, b.Year+543,
		formatTHB(b.GrandTotal),
		days, formatTHB(penalty),
		formatTHB(total),
	)
	return header + body
}

// formatTHB renders a THB amount with thousand separators and 2 dp.
// Tiny helper kept private — Intl-style formatting in Go.
func formatTHB(v float64) string {
	// Two-pass: round to cents, then insert commas. Keeps things
	// deterministic regardless of locale.
	cents := int64(v*100 + 0.5)
	sign := ""
	if cents < 0 {
		sign = "-"
		cents = -cents
	}
	whole := cents / 100
	frac := cents % 100
	// Comma the whole part.
	s := fmt.Sprintf("%d", whole)
	withCommas := ""
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			withCommas += ","
		}
		withCommas += string(r)
	}
	return fmt.Sprintf("%s%s.%02d", sign, withCommas, frac)
}

// bangkokLocationForReminders memoizes Asia/Bangkok lookup with a UTC+7
// fallback. Worker code can't import helpers.bangkokLocation because
// it's unexported, and exposing it would broaden the helpers API just
// for this one consumer.
func bangkokLocationForReminders() *time.Location {
	if reminderBkk != nil {
		return reminderBkk
	}
	if loc, err := time.LoadLocation("Asia/Bangkok"); err == nil {
		reminderBkk = loc
	} else {
		reminderBkk = time.FixedZone("ICT", 7*60*60)
	}
	return reminderBkk
}

var reminderBkk *time.Location

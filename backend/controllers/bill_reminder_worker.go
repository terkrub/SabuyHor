package controllers

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// BillReminderWorker pushes a LINE reminder for every overdue bill
// EVERY DAY it stays overdue (day 1, 2, 3, …), once per calendar day,
// so the tenant sees the penalty grow. Tick(ctx) is the single entry
// point — call it from a ticker in main.go.
//
// Safety guarantees:
//   - Idempotent: the bill_reminders unique (bill_id, sent_on_day)
//     index makes double-sends impossible even on a flapping ticker.
//     Combined with the daily cadence this means at most ONE ping per
//     overdue bill per day, never more.
//   - Time-of-day gated: only fires between 09:00 and 21:00 Asia/
//     Bangkok so tenants don't get pinged at 3 AM. Outside that
//     window, Tick is a no-op.
//   - Skips apartments with auto_reminder_enabled = false (owner
//     can pause without disabling penalties).
//   - Only bills that actually accrue a penalty qualify: ComputePenalty
//     returns 0 days when the owner has penalties disabled, so a daily
//     reminder never spams a bill that isn't growing a late fee.
//   - Skips bills with no linked LINE user (nothing to push to).
//
// Cadence note: daily reminders raise LINE push volume (each overdue
// bill = 1 push/day). The monthly OA push quota is the real ceiling —
// see the ai-rate-limits memory. reminderIntervalDays is kept as a
// tunable knob; set it back to 5/7/etc. to space reminders out again.
const reminderIntervalDays = 1

type BillReminderWorker struct {
	Apartments   *repositories.ApartmentRepository
	Bills        *repositories.BillRepository
	LineUsers    *repositories.ApartmentLineUserRepository
	LineSettings *repositories.ApartmentLineSettingsRepository
	Reminders    *repositories.BillReminderRepository
	// Attachments + JWTSecret + BaseURL power the rich reminder: a signed
	// public bill link on the flex button and the payment-QR image bubble
	// (reused attachment — never duplicated bytes). When Attachments is nil
	// or JWTSecret is empty the reminder degrades gracefully (no QR / no
	// link URL respectively).
	Attachments *repositories.BillAttachmentRepository
	JWTSecret   string
	BaseURL     string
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
		// skip the daily ping.
		dueDate, perDay, enabled := resolveBillPenaltyTerms(b, apt)
		days, penalty := helpers.ComputePenalty(dueDate, perDay, enabled, now)
		// days <= 0 → not overdue (or penalties disabled) → nothing to
		// remind about. days%interval gates the cadence: interval 1 fires
		// every overdue day; bump it to space reminders out.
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

		// Resolve recipients — EVERY LINE account linked to the room
		// (send-to-all, owner's call: a couple's two accounts, or a
		// re-linked tenant next to a stale binding, all get the
		// reminder). No linked LINE user = nothing to push, not an
		// error.
		lineUsers, err := w.LineUsers.ListActiveByRoom(ctx, apt.OwnerID, apt.ID, b.RoomID)
		if err != nil || len(lineUsers) == 0 {
			continue
		}

		msgs := w.buildReminderMessages(ctx, apt, b, days, penalty, perDay, dueDate)

		// Best-effort: dedup row goes FIRST — still ONE row per bill per
		// day (the guarantee is per-bill, not per-recipient). If the
		// insert succeeds we own the slot for today; if it duplicates,
		// somebody else pushed and we should not push again.
		recipientIDs := make([]string, 0, len(lineUsers))
		for _, u := range lineUsers {
			recipientIDs = append(recipientIDs, u.LineUserID)
		}
		ok, err := w.Reminders.Record(ctx, &models.BillReminder{
			OwnerID:     apt.OwnerID,
			ApartmentID: apt.ID,
			BillID:      b.ID,
			SentOnDay:   today,
			DaysOverdue: days,
			LineUserID:  strings.Join(recipientIDs, ","),
		})
		if err != nil {
			log.Printf("reminder worker: record dedup row bill=%s: %v", b.ID.Hex(), err)
			continue
		}
		if !ok {
			// Race: another sweep beat us. Skip the push.
			continue
		}

		delivered := 0
		for _, u := range lineUsers {
			if err := lineClient.Push(ctx, u.LineUserID, msgs); err != nil {
				// Push failed AFTER we wrote the dedup row — we won't
				// retry this recipient today, by design. Logged so the
				// owner can manually re-send if they care.
				log.Printf("reminder worker: push failed bill=%s line_user=%s: %v",
					b.ID.Hex(), u.LineUserID, err)
				continue
			}
			delivered++
		}
		if delivered == 0 {
			continue
		}
		sent++
	}
	return sent
}

// buildReminderMessages assembles the overdue push:
//  1. the red reminder flex — days-overdue badge, money breakdown with
//     the growing late fee, and a "ดูบิล / ชำระเงิน" button on a signed
//     public bill link
//  2. the apartment's payment QR as its own image bubble (long-press →
//     scan), with its caption when the owner set one
//
// Still ONE push call — LINE's monthly quota counts recipients per push,
// not message objects, so the richer reminder costs the same as the old
// plain-text one. Owner's custom MessageMonthlyBill is NOT used here —
// that template is the "new bill" announcement, not a follow-up.
func (w *BillReminderWorker) buildReminderMessages(
	ctx context.Context,
	apt *models.Apartment,
	b *models.Bill,
	days int,
	penalty, perDay float64,
	dueDate string,
) []helpers.LineMessage {
	aptName := apt.Name
	if aptName == "" {
		aptName = "หอพัก"
	}

	// Absolute HTTPS URLs are mandatory for flex buttons / image messages —
	// with no BaseURL configured we degrade to a link-less, QR-less bubble
	// rather than have LINE reject the whole push.
	base := strings.TrimRight(w.BaseURL, "/")
	viewURL := ""
	if w.JWTSecret != "" && base != "" {
		expires := time.Now().UTC().Add(7 * 24 * time.Hour)
		token := helpers.SignBillShareToken(w.JWTSecret, b.ID.Hex(), "monthly", expires)
		viewURL = base + "/b/" + token
	}

	msgs := []helpers.LineMessage{
		helpers.BillReminderFlexMessage(helpers.BillReminderFlexPayload{
			BusinessName:  aptName,
			RoomNumber:    b.RoomNumber,
			PeriodLabel:   fmt.Sprintf("%s %d", thaiMonthName(b.Month), b.Year+543),
			BillNumber:    b.BillNumber,
			GrandTotal:    b.GrandTotal,
			PenaltyAmount: penalty,
			PenaltyPerDay: perDay,
			DaysOverdue:   days,
			DueDateLabel:  formatThaiDateStr(dueDate),
			ViewURL:       viewURL,
		}),
	}

	if base != "" {
		qrURL, err := storeBillQRAttachment(ctx, w.Attachments, w.JWTSecret, w.BaseURL,
			apt.OwnerID, apt.ID, b.ID, b.TemplateSnapshot.QrDataURL)
		if err != nil {
			log.Printf("reminder worker: qr attachment bill=%s: %v", b.ID.Hex(), err)
		}
		if qrURL != "" {
			if cap := strings.TrimSpace(b.TemplateSnapshot.QrCaption); cap != "" {
				msgs = append(msgs, helpers.LineTextMessage(cap))
			}
			msgs = append(msgs, helpers.LineImageMessage(qrURL, qrURL))
		}
	}
	return msgs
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

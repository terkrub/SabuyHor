package controllers

import (
	"context"
	"fmt"
	"log"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// leaseFinalNudgeDays — a fixed second reminder shortly before the end,
// regardless of the template's configurable lead days.
const leaseFinalNudgeDays = 7

// LeaseReminderWorker pushes a "contract ending soon" LINE message to the
// tenant of every SIGNED lease whose end date is exactly ReminderLeadDays
// (template-configurable, default 30) or 7 days away. Mirror of
// BillReminderWorker: Bangkok-hours gated, dedup-ledgered, best-effort.
type LeaseReminderWorker struct {
	Contracts    *repositories.LeaseContractRepository
	Templates    *repositories.LeaseTemplateRepository
	LineUsers    *repositories.ApartmentLineUserRepository
	LineSettings *repositories.ApartmentLineSettingsRepository
	Reminders    *repositories.LeaseReminderRepository
	Apartments   *repositories.ApartmentRepository
}

// Tick runs one sweep. Safe to call frequently — the time-of-day gate +
// unique (contract_id, sent_on_day) index cap it at one push per contract
// per day.
func (w *LeaseReminderWorker) Tick(ctx context.Context) {
	if w == nil {
		return
	}
	bkkNow := time.Now().In(bangkokLocationForReminders())
	hour := bkkNow.Hour()
	if hour < 9 || hour >= 21 {
		return
	}
	today := bkkNow.Format("2006-01-02")
	todayStart := time.Date(bkkNow.Year(), bkkNow.Month(), bkkNow.Day(),
		0, 0, 0, 0, bangkokLocationForReminders())

	// One window query for the whole system: signed contracts ending within
	// 120 days — matches the ReminderLeadDays clamp, so every configurable
	// lead value is covered.
	horizon := todayStart.AddDate(0, 0, 120).Format("2006-01-02")
	contracts, err := w.Contracts.ListSignedEndingBetween(ctx, today, horizon)
	if err != nil {
		log.Printf("lease reminder worker: list contracts failed: %v", err)
		return
	}
	if len(contracts) == 0 {
		return
	}

	// Cache per-apartment template + settings + client so N contracts in one
	// building don't refetch everything.
	type aptCtx struct {
		leadDays int
		enabled  bool
		client   *helpers.LineClient
		aptName  string
		ownerID  bson.ObjectID
	}
	cache := map[bson.ObjectID]*aptCtx{}

	sent := 0
	for i := range contracts {
		c := &contracts[i]

		ac := cache[c.ApartmentID]
		if ac == nil {
			ac = &aptCtx{ownerID: c.OwnerID}
			cache[c.ApartmentID] = ac

			tpl, terr := w.Templates.GetByApartment(ctx, c.OwnerID, c.ApartmentID)
			if terr != nil || tpl == nil || !tpl.ReminderEnabled {
				ac.enabled = false
			} else {
				ac.enabled = true
				ac.leadDays = tpl.ReminderLeadDays
				if ac.leadDays <= 0 {
					ac.leadDays = 30
				}
			}
			if ac.enabled {
				settings, serr := w.LineSettings.GetByApartment(ctx, c.OwnerID, c.ApartmentID)
				if serr != nil || settings == nil || !settings.Enabled ||
					settings.ChannelAccessToken == "" {
					ac.enabled = false
				} else {
					ac.client = helpers.NewLineClient(settings.ChannelAccessToken)
				}
			}
			if ac.enabled && w.Apartments != nil {
				if apt, aerr := w.Apartments.GetOwned(ctx, c.OwnerID, c.ApartmentID); aerr == nil && apt != nil {
					ac.aptName = apt.Name
				}
			}
		}
		if !ac.enabled {
			continue
		}

		end, perr := time.Parse("2006-01-02", c.EndDate)
		if perr != nil {
			continue
		}
		endStart := time.Date(end.Year(), end.Month(), end.Day(),
			0, 0, 0, 0, bangkokLocationForReminders())
		daysUntilEnd := int(endStart.Sub(todayStart).Hours() / 24)

		// Fire only on the exact lead day or the fixed 7-day nudge (skip the
		// double-fire when the owner configured leadDays == 7).
		if daysUntilEnd != ac.leadDays &&
			(daysUntilEnd != leaseFinalNudgeDays || ac.leadDays == leaseFinalNudgeDays) {
			continue
		}

		already, _ := w.Reminders.HasSentOnDay(ctx, c.ID, today)
		if already {
			continue
		}

		// Recipient: prefer the person the contract was actually delivered
		// to (they signed it); fall back to the room's linked user when
		// that account no longer follows the OA.
		recipientID := ""
		if c.SentToLineUserID != "" {
			if u, uerr := w.LineUsers.Get(ctx, c.ApartmentID, c.SentToLineUserID); uerr == nil && u != nil && u.UnfollowedAt == nil {
				recipientID = u.LineUserID
			}
		}
		if recipientID == "" {
			if u, uerr := w.LineUsers.GetActiveByRoom(ctx, c.OwnerID, c.ApartmentID, c.RoomID); uerr == nil && u != nil {
				recipientID = u.LineUserID
			}
		}
		if recipientID == "" {
			continue // nobody to push to — not an error
		}

		// Dedup row FIRST (Record-before-Push), same guarantee as bills.
		ok, rerr := w.Reminders.Record(ctx, &models.LeaseReminder{
			OwnerID:      c.OwnerID,
			ApartmentID:  c.ApartmentID,
			ContractID:   c.ID,
			SentOnDay:    today,
			DaysUntilEnd: daysUntilEnd,
			LineUserID:   recipientID,
		})
		if rerr != nil {
			log.Printf("lease reminder worker: record dedup contract=%s: %v", c.ID.Hex(), rerr)
			continue
		}
		if !ok {
			continue
		}

		text := buildLeaseReminderText(c, daysUntilEnd, ac.aptName)
		if err := ac.client.Push(ctx, recipientID,
			[]helpers.LineMessage{helpers.LineTextMessage(text)}); err != nil {
			log.Printf("lease reminder worker: push failed contract=%s line_user=%s: %v",
				c.ID.Hex(), recipientID, err)
			continue
		}
		sent++
	}
	if sent > 0 {
		log.Printf("lease reminder worker: sent %d contract-end reminders on %s", sent, today)
	}
}

func buildLeaseReminderText(c *models.LeaseContract, days int, aptName string) string {
	if aptName == "" {
		aptName = "หอพัก"
	}
	return fmt.Sprintf(
		"🔔 สัญญาเช่าใกล้ครบกำหนด\n\n%s · ห้อง %s\nสัญญาสิ้นสุดวันที่ %s (อีก %d วัน)\n\nหากต้องการต่อสัญญาหรือย้ายออก กรุณาติดต่อผู้ดูแลหอพักค่ะ 🙏",
		aptName, c.RoomNumber, formatThaiDateStr(c.EndDate), days,
	)
}

package controllers

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// MoveOutBillController owns the end-of-tenancy settlement flow. Creating a
// move-out bill is the action that COMPLETES a move-out: it records the
// deposit settlement (deductions vs refund), then clears the room's tenant
// data and sweeps the old tenant's LINE binding — the same semantics as the
// manual "ล้างข้อมูลผู้เช่า" path in RoomController.Update, but with a durable
// financial record instead of silent data loss.
//
// No credit charge: like move-in bills, settlements are free.
type MoveOutBillController struct {
	Bills      *repositories.MoveOutBillRepository
	Rooms      *repositories.RoomRepository
	Apartments *repositories.ApartmentRepository
	Finance    *repositories.FinanceRepository
	// Templates + Profiles source the identity/payment header for the printed
	// settlement. The move-in template is optional here — an apartment that
	// never configured one still gets a header from the profile alone.
	Templates *repositories.MoveInTemplateRepository
	Profiles  *repositories.ApartmentProfileRepository
	// BillTemplates (monthly) supplies the meter items (water/electric) for
	// the final-period charges; Meters persists the handover readings so the
	// meter history stays continuous for the next tenant. Both optional —
	// without them the settlement is deposit-vs-deductions only.
	BillTemplates *repositories.BillTemplateRepository
	Meters        *repositories.MeterReadingRepository
	// MoveOutRequests (optional) — a pending tenant-initiated request for the
	// room is best-effort flipped to approved when the settlement completes,
	// so it doesn't linger in the owner's inbox for an already-vacated room.
	MoveOutRequests *repositories.MoveOutRequestRepository
	// Drafts back the modal's server-side auto-save (survives killed tabs on
	// mobile; works across devices). Optional — nil disables the endpoints.
	Drafts *repositories.MoveOutDraftRepository
	// LineUsers + LinkCodes power the tenant-turnover sweep (see
	// sweepRoomLineBindings). nil = old tenant would stay linked.
	LineUsers *repositories.ApartmentLineUserRepository
	LinkCodes *repositories.RoomLineLinkCodeRepository
	// BillAssets dedups the template logo out of each snapshot. nil keeps
	// logos inline.
	BillAssets *repositories.BillAssetRepository
	// Authz is the multi-user chokepoint (see MoveInBillController.Authz).
	Authz *helpers.ApartmentAuthz
}

func NewMoveOutBillController(
	bills *repositories.MoveOutBillRepository,
	rooms *repositories.RoomRepository,
	apartments *repositories.ApartmentRepository,
	finance *repositories.FinanceRepository,
) *MoveOutBillController {
	return &MoveOutBillController{
		Bills:      bills,
		Rooms:      rooms,
		Apartments: apartments,
		Finance:    finance,
	}
}

// ─── POST /apartments/{apartmentId}/move-out-bills ──────────────────────────

func (c *MoveOutBillController) Create(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}

	var req models.CreateMoveOutBillRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	if strings.TrimSpace(req.RoomID) == "" {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณาระบุห้อง", "missing_room")
		return
	}
	roomOID, err := bson.ObjectIDFromHex(req.RoomID)
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "roomId ไม่ถูกต้อง", "invalid_room_id")
		return
	}
	if req.Deposit < 0 {
		helpers.WriteError(w, http.StatusBadRequest, "เงินประกันต้องไม่ติดลบ", "invalid_deposit")
		return
	}
	if req.KeyCount < 0 || req.KeyFee < 0 {
		helpers.WriteError(w, http.StatusBadRequest, "มัดจำกุญแจต้องไม่ติดลบ", "invalid_key_deposit")
		return
	}
	keyDeposit := float64(req.KeyCount) * req.KeyFee
	if len(req.Deductions) > maxBillItems {
		helpers.WriteError(w, http.StatusBadRequest, "รายการหักมากเกินไป", "too_many_deductions")
		return
	}
	if len(req.ExtraRefunds) > maxBillItems {
		helpers.WriteError(w, http.StatusBadRequest, "รายการคืนมากเกินไป", "too_many_refunds")
		return
	}
	// Blank / zero rows are placeholders the owner never filled in — drop
	// them; same cleaning for both directions of ad-hoc rows.
	cleanLines := func(raw []models.DeductionLine, idPrefix string) []models.DeductionLine {
		out := make([]models.DeductionLine, 0, len(raw))
		for _, d := range raw {
			label := strings.TrimSpace(d.Label)
			if label == "" || d.Amount <= 0 {
				continue
			}
			id := strings.TrimSpace(d.ItemID)
			if id == "" {
				id = idPrefix + bson.NewObjectID().Hex()[:8]
			}
			out = append(out, models.DeductionLine{ItemID: id, Label: label, Amount: d.Amount})
		}
		return out
	}
	deductionLines := cleanLines(req.Deductions, "ded_")
	extraRefunds := cleanLines(req.ExtraRefunds, "ref_")
	var extraRefundTotal float64
	for _, d := range extraRefunds {
		extraRefundTotal += d.Amount
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	// 1. Room must exist, belong to the apartment, and actually be occupied.
	room, err := c.Rooms.GetOwned(ctx, ownerID, roomOID)
	if err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบห้องนี้", "room_not_found")
		return
	}
	if room.ApartmentID != apartmentID {
		helpers.WriteError(w, http.StatusBadRequest, "ห้องไม่ได้อยู่ในหอพักนี้", "room_apartment_mismatch")
		return
	}
	tenantName := strings.TrimSpace(room.TenantName)
	if tenantName == "" {
		helpers.WriteError(w, http.StatusBadRequest, "ห้องนี้ว่างอยู่แล้ว ไม่มีผู้เช่าให้ย้ายออก", "room_vacant")
		return
	}

	// 2. Identity/payment header for printing: move-in template if the
	// apartment has one, always merged with the shared profile. Missing
	// template is fine — the settlement doesn't need charge items.
	tpl, err := c.Templates.GetByApartment(ctx, ownerID, apartmentID)
	if errors.Is(err, repositories.ErrNotFound) {
		tpl = &models.MoveInTemplate{}
	} else if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError,
			"โหลดข้อมูลหัวบิลไม่สำเร็จ", "load_template_failed")
		return
	}
	if c.Profiles != nil {
		tpl.MergeProfile(c.Profiles.GetOrEmpty(ctx, ownerID, apartmentID))
	}

	billDate := strings.TrimSpace(req.BillDate)
	if billDate == "" {
		billDate = time.Now().Format("2006-01-02")
	}
	moveOutDate := strings.TrimSpace(req.MoveOutDate)
	if moveOutDate == "" {
		moveOutDate = billDate
	}

	// 3. Final-period utility lines. Only meter items the request actually
	// sends are charged, and they must exist as meter items on the MONTHLY
	// bill template (same itemIds keep meter_readings continuity — the next
	// tenant's move-in "before" auto-fills from these "after" values). Same
	// line math as the monthly/move-in bill: qty from the meter delta,
	// optional overrides, minimum-charge floor.
	lines := make([]models.GeneratedBillLine, 0, len(req.MeterReadings))
	var subtotal float64
	if len(req.MeterReadings) > 0 && c.BillTemplates != nil {
		billTpl, err := c.BillTemplates.GetByApartment(ctx, ownerID, apartmentID)
		if err != nil && !errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusInternalServerError,
				"โหลดเทมเพลตบิลไม่สำเร็จ", "load_bill_template_failed")
			return
		}
		if billTpl != nil {
			meterItems := make(map[string]models.BillItem, len(billTpl.Items))
			for _, item := range billTpl.Items {
				if item.HasMeter {
					meterItems[item.ID] = item
				}
			}
			overrideMap := make(map[string]models.ItemOverride, len(req.ItemOverrides))
			for _, ov := range req.ItemOverrides {
				overrideMap[ov.ItemID] = ov
			}
			for _, mr := range req.MeterReadings {
				item, ok := meterItems[mr.ItemID]
				if !ok {
					continue
				}
				line := models.GeneratedBillLine{
					ItemID:    item.ID,
					Label:     item.Label,
					HasMeter:  true,
					Before:    mr.Before,
					After:     mr.After,
					UnitPrice: item.UnitPrice,
				}
				line.Qty = mr.After - mr.Before
				if line.Qty < 0 {
					line.Qty = 0
				}
				if ov, ok := overrideMap[item.ID]; ok {
					if ov.Qty != nil {
						line.Qty = *ov.Qty
					}
					if ov.UnitPrice != nil {
						line.UnitPrice = *ov.UnitPrice
					}
				}
				amount := line.UnitPrice * line.Qty
				if item.MinCharge != nil && amount < *item.MinCharge {
					amount = *item.MinCharge
				}
				line.Amount = amount
				subtotal += amount
				lines = append(lines, line)
			}
		}
	}

	// 4. Settlement math — two clamped fields, never a signed total. The
	// key deposit is returned alongside the room deposit.
	var deductionTotal float64
	for _, d := range deductionLines {
		deductionTotal += d.Amount
	}
	refund := req.Deposit + keyDeposit + extraRefundTotal - subtotal - deductionTotal
	due := 0.0
	if refund < 0 {
		due = -refund
		refund = 0
	}

	// Snapshot the tenant's LINE identity BEFORE the sweep below erases the
	// room link — this is what lets the owner send the settlement to the
	// tenant's LINE after the room is already cleared.
	lineUserID := ""
	if c.LineUsers != nil {
		if lu, err := c.LineUsers.GetActiveByRoom(ctx, ownerID, apartmentID, roomOID); err == nil && lu != nil {
			lineUserID = lu.LineUserID
		}
	}

	moveInDate := ""
	if room.MoveInAt != nil && !room.MoveInAt.IsZero() {
		moveInDate = room.MoveInAt.Format("2006-01-02")
	}

	// Dedup the logo out of the snapshot (best-effort; see BillController).
	moLogoURL, moLogoAssetID := tpl.LogoDataURL, ""
	if c.BillAssets != nil {
		if h, err := c.BillAssets.Put(ctx, tpl.LogoDataURL); err == nil && h != "" {
			moLogoURL, moLogoAssetID = "", h
		}
	}

	bill := &models.MoveOutBill{
		OwnerID:          ownerID,
		CreatedByUserID:  requesterID(r),
		ApartmentID:      apartmentID,
		RoomID:           roomOID,
		RoomNumber:       room.Number,
		TenantName:       tenantName,
		TenantPhone:      strings.TrimSpace(room.TenantPhone),
		BillDate:         billDate,
		BillNumber:       "MO-" + room.Number + "-" + billDate,
		MoveInDate:       moveInDate,
		MoveOutDate:      moveOutDate,
		Deposit:          req.Deposit,
		KeyCount:         req.KeyCount,
		KeyFee:           req.KeyFee,
		KeyDeposit:       keyDeposit,
		ExtraRefunds:     extraRefunds,
		ExtraRefundTotal: extraRefundTotal,
		Lines:            lines,
		Subtotal:         subtotal,
		DeductionLines:   deductionLines,
		DeductionTotal:   deductionTotal,
		RefundAmount:     refund,
		DueAmount:        due,
		Status:           models.BillStatusPending,
		Note:             strings.TrimSpace(req.Note),
		LineUserID:       lineUserID,
		TemplateSnapshot: models.MoveInBillTemplateSnapshot{
			Title:             "บิลย้ายออก / คืนเงินประกัน",
			BusinessName:      tpl.BusinessName,
			Address:           tpl.Address,
			ContactLine:       tpl.ContactLine,
			LogoDataURL:       moLogoURL,
			LogoAssetID:       moLogoAssetID,
			LogoSize:          tpl.LogoSize,
			BankAccountName:   tpl.BankAccountName,
			BankAccountNumber: tpl.BankAccountNumber,
			BankName:          tpl.BankName,
			QrDataURL:         tpl.QrDataURL,
			QrCaption:         tpl.QrCaption,
			Notice:            "",
		},
	}

	if err := c.Bills.Create(ctx, bill); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "บันทึกบิลย้ายออกไม่สำเร็จ", "create_failed")
		return
	}

	year, month := time.Now().Year(), int(time.Now().Month())
	if t, err := time.Parse("2006-01-02", moveOutDate); err == nil {
		year, month = t.Year(), int(t.Month())
	}

	// 5. Persist the handover meter readings so the history stays continuous:
	// the next tenant's first bill auto-fills its "before" from these.
	if c.Meters != nil && len(lines) > 0 {
		meterSnapshots := make([]models.MeterSnapshot, 0, len(lines))
		for _, ln := range lines {
			usage := ln.After - ln.Before
			if usage < 0 {
				usage = 0
			}
			meterSnapshots = append(meterSnapshots, models.MeterSnapshot{
				OwnerID:     ownerID,
				ApartmentID: apartmentID,
				RoomID:      roomOID,
				ItemID:      ln.ItemID,
				Year:        year,
				Month:       month,
				Before:      ln.Before,
				After:       ln.After,
				Usage:       usage,
			})
		}
		if err := c.Meters.UpsertBatch(ctx, meterSnapshots); err != nil {
			log.Printf("move-out bill %s: meter snapshot upsert failed room=%s err=%v",
				bill.ID.Hex(), roomOID.Hex(), err)
		}
	}

	// 6. Finance entry for the net money flow (pending until settled).
	// Refund = money the owner pays OUT → expense; leftover damage charge
	// beyond the deposit = money coming IN → income. Both zero → no entry.
	var finEntry *models.FinanceEntry
	switch {
	case refund > 0:
		finEntry = &models.FinanceEntry{
			Type:        models.FinanceTypeExpense,
			Category:    "คืนเงินประกัน",
			Description: fmt.Sprintf("คืนเงินประกันย้ายออก ห้อง %s (%s)", room.Number, tenantName),
			Amount:      int64(math.Round(refund)),
		}
	case due > 0:
		finEntry = &models.FinanceEntry{
			Type:        models.FinanceTypeIncome,
			Category:    "ค่าเสียหายย้ายออก",
			Description: fmt.Sprintf("เรียกเก็บเพิ่มหลังย้ายออก ห้อง %s (%s)", room.Number, tenantName),
			Amount:      int64(math.Round(due)),
		}
	}
	if finEntry != nil && finEntry.Amount > 0 && c.Finance != nil {
		finEntry.OwnerID = ownerID
		finEntry.CreatedByUserID = requesterID(r)
		finEntry.ApartmentID = apartmentID
		finEntry.Status = models.FinanceStatusPending
		finEntry.RoomID = &roomOID
		finEntry.Year = year
		finEntry.Month = month
		finEntry.OccurredAt = time.Now().UTC()
		if err := c.Finance.Create(ctx, finEntry); err == nil && !finEntry.ID.IsZero() {
			_ = c.Bills.SetFinanceEntryID(ctx, bill.ID, finEntry.ID)
			bill.FinanceEntryID = &finEntry.ID
		}
	}

	// 7. Best-effort: a pending tenant-initiated move-out request for this
	// room is now moot — flip it to approved so the owner's inbox clears.
	// Done via the repo directly (no LINE notification: the tenant's link
	// is about to be swept anyway, and the settlement bill IS the answer).
	if c.MoveOutRequests != nil {
		if pending, err := c.MoveOutRequests.GetPendingByRoom(ctx, roomOID); err == nil && pending != nil {
			if _, err := c.MoveOutRequests.UpdateStatus(ctx, ownerID, pending.ID,
				models.MoveOutApproved, "ยืนยันย้ายออกแล้ว (ออกบิลย้ายออก "+bill.BillNumber+")"); err != nil {
				log.Printf("move-out bill: approve pending request failed room=%s err=%v", roomOID.Hex(), err)
			}
		}
	}

	// 8. Vacate the room — same payload as the manual clear flow: tenant
	// fields wiped, dates $unset, backup_code + room_price untouched (they
	// are room properties, not tenant data).
	_, err = c.Rooms.UpdateOwned(ctx, ownerID, roomOID,
		bson.M{
			"tenant_name":  "",
			"tenant_phone": "",
			"key_cards":    0,
			"deposit":      0,
		},
		bson.M{
			"move_in_at":  "",
			"move_out_at": "",
		},
	)
	if err != nil {
		// The settlement record exists but the room still shows the tenant.
		// Surface loudly: the owner can clear manually via the room editor.
		log.Printf("move-out bill %s: room clear FAILED room=%s err=%v",
			bill.ID.Hex(), roomOID.Hex(), err)
	}

	// 9. Tenant turnover cleanup: unlink the old tenant's LINE binding and
	// wipe the room's link code (best-effort, logged inside).
	sweepRoomLineBindings(ctx, c.LineUsers, c.LinkCodes,
		ownerID, apartmentID, roomOID, tenantName, "")

	// 10. Room just went occupied → vacant; refresh the apartment counters.
	syncApartmentRoomCounts(ctx, c.Rooms, c.Apartments, ownerID, apartmentID)

	// 11. The settlement is real now — drop the auto-saved draft.
	if c.Drafts != nil {
		if err := c.Drafts.DeleteByRoom(ctx, ownerID, roomOID); err != nil {
			log.Printf("move-out bill %s: draft cleanup failed room=%s err=%v",
				bill.ID.Hex(), roomOID.Hex(), err)
		}
	}

	// Re-attach the deduped logo to the response (persisted snapshot keeps
	// only LogoAssetID) so the settlement prints without a reload.
	bill.TemplateSnapshot.LogoDataURL = tpl.LogoDataURL
	helpers.WriteJSON(w, http.StatusCreated, map[string]any{"bill": bill})
}

// ─── Draft endpoints: server-side auto-save of the modal state ──────────────
//
// GET    /apartments/{apartmentId}/move-out-bills/draft?roomId=
// PUT    /apartments/{apartmentId}/move-out-bills/draft
// DELETE /apartments/{apartmentId}/move-out-bills/draft?roomId=
//
// Saved to Mongo rather than localStorage: iOS Safari evicts script-writable
// storage aggressively and tab-kills lose in-memory state, while a server
// draft survives all of that and follows the owner across devices. Drafts
// TTL-expire 14 days after the last save.

func (c *MoveOutBillController) resolveDraftRoom(
	w http.ResponseWriter, r *http.Request, roomIDStr string,
) (bson.ObjectID, bson.ObjectID, bson.ObjectID, bool) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return bson.ObjectID{}, bson.ObjectID{}, bson.ObjectID{}, false
	}
	if c.Drafts == nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่รองรับ", "drafts_disabled")
		return bson.ObjectID{}, bson.ObjectID{}, bson.ObjectID{}, false
	}
	roomOID, err := bson.ObjectIDFromHex(roomIDStr)
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "roomId ไม่ถูกต้อง", "invalid_room_id")
		return bson.ObjectID{}, bson.ObjectID{}, bson.ObjectID{}, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	room, err := c.Rooms.GetOwned(ctx, ownerID, roomOID)
	if err != nil || room.ApartmentID != apartmentID {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบห้องนี้", "room_not_found")
		return bson.ObjectID{}, bson.ObjectID{}, bson.ObjectID{}, false
	}
	return ownerID, apartmentID, roomOID, true
}

func (c *MoveOutBillController) GetDraft(w http.ResponseWriter, r *http.Request) {
	ownerID, _, roomOID, ok := c.resolveDraftRoom(w, r, r.URL.Query().Get("roomId"))
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	draft, err := c.Drafts.GetByRoom(ctx, ownerID, roomOID)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดฉบับร่างไม่สำเร็จ", "load_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"draft": draft})
}

func (c *MoveOutBillController) SaveDraft(w http.ResponseWriter, r *http.Request) {
	var req models.SaveMoveOutDraftRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	ownerID, apartmentID, roomOID, ok := c.resolveDraftRoom(w, r, req.RoomID)
	if !ok {
		return
	}
	// Sanity caps only — a draft is allowed to be half-finished/invalid.
	if len(req.Deductions) > maxBillItems || len(req.ExtraRefunds) > maxBillItems ||
		len(req.MeterLines) > maxBillItems {
		helpers.WriteError(w, http.StatusBadRequest, "รายการมากเกินไป", "too_many_items")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	draft := &models.MoveOutDraft{
		OwnerID:      ownerID,
		ApartmentID:  apartmentID,
		RoomID:       roomOID,
		MoveOutDate:  strings.TrimSpace(req.MoveOutDate),
		Deposit:      req.Deposit,
		KeyCount:     req.KeyCount,
		KeyFee:       req.KeyFee,
		MeterLines:   req.MeterLines,
		Deductions:   req.Deductions,
		ExtraRefunds: req.ExtraRefunds,
		Note:         req.Note,
	}
	if err := c.Drafts.Upsert(ctx, draft); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "บันทึกฉบับร่างไม่สำเร็จ", "save_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"saved": true, "updatedAt": draft.UpdatedAt})
}

func (c *MoveOutBillController) DeleteDraft(w http.ResponseWriter, r *http.Request) {
	ownerID, _, roomOID, ok := c.resolveDraftRoom(w, r, r.URL.Query().Get("roomId"))
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	if err := c.Drafts.DeleteByRoom(ctx, ownerID, roomOID); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ลบฉบับร่างไม่สำเร็จ", "delete_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// ─── GET /apartments/{apartmentId}/move-out-bills/prefill?roomId= ───────────

// Prefill returns, per meter item, the reading the settlement should start
// from: ALWAYS the newest saved reading in meter_readings — regardless of
// whether it was written by a monthly bill, a move-in bill, or the
// save-without-billing walk-the-building flow. The owner asked for exactly
// this rule: "before" = latest saved value, "current" = typed at handover.
func (c *MoveOutBillController) Prefill(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	roomOID, err := bson.ObjectIDFromHex(r.URL.Query().Get("roomId"))
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "roomId ไม่ถูกต้อง", "invalid_room_id")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	room, err := c.Rooms.GetOwned(ctx, ownerID, roomOID)
	if err != nil || room.ApartmentID != apartmentID {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบห้องนี้", "room_not_found")
		return
	}

	type PrefillReading struct {
		ItemID string  `json:"itemId"`
		Before float64 `json:"before"`
	}
	readings := make([]PrefillReading, 0)
	source := "none"

	if c.Meters != nil {
		snaps, err := c.Meters.ListByRoom(ctx, ownerID, roomOID, 0)
		if err != nil {
			helpers.WriteError(w, http.StatusInternalServerError, "โหลดค่ามิเตอร์ไม่สำเร็จ", "load_failed")
			return
		}
		seen := map[string]bool{}
		for _, s := range snaps { // sorted year desc, month desc → newest first
			if seen[s.ItemID] {
				continue
			}
			seen[s.ItemID] = true
			// A partial save may carry only "before" (previous closing value);
			// fall back to it so the baseline never regresses to 0.
			val := s.After
			if val == 0 && s.Before > 0 {
				val = s.Before
			}
			readings = append(readings, PrefillReading{ItemID: s.ItemID, Before: val})
		}
		if len(readings) > 0 {
			source = "meter_history"
		}
	}

	// Per-key deposit fee: whatever the apartment charged on its most recent
	// move-out bill — each apartment sets its own going rate, and the key
	// COUNT comes from the room itself (room.key_cards, already client-side).
	keyFee := 0.0
	if latest, err := c.Bills.GetLatestByApartment(ctx, ownerID, apartmentID); err == nil && latest != nil {
		keyFee = latest.KeyFee
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"readings": readings,
		"keyFee":   keyFee,
		"source":   source,
	})
}

// ─── GET /apartments/{apartmentId}/move-out-bills ───────────────────────────

func (c *MoveOutBillController) List(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	bills, err := c.Bills.ListByApartment(ctx, ownerID, apartmentID)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดรายการบิลย้ายออกไม่สำเร็จ", "list_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"bills": bills})
}

// ─── PATCH /move-out-bills/{id}/status ──────────────────────────────────────

func (c *MoveOutBillController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสบิลไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, _, ok := c.resolveMoveOutBillAccess(w, r, id)
	if !ok {
		return
	}

	var req models.UpdateBillStatusRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	if req.Status != models.BillStatusPending &&
		req.Status != models.BillStatusPaid &&
		req.Status != models.BillStatusVoid {
		helpers.WriteError(w, http.StatusBadRequest, "สถานะไม่ถูกต้อง", "invalid_status")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	updated, err := c.Bills.UpdateStatus(ctx, ownerID, id, req.Status)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "อัปเดตสถานะไม่สำเร็จ", "update_failed")
		return
	}

	// Keep the linked finance entry in step (same lifecycle as move-in bills).
	if updated.FinanceEntryID != nil && c.Finance != nil {
		switch req.Status {
		case models.BillStatusPaid:
			_, _ = c.Finance.UpdateOwned(ctx, ownerID, *updated.FinanceEntryID, bson.M{
				"status": models.FinanceStatusPaid,
			})
		case models.BillStatusVoid:
			_ = c.Finance.DeleteOwned(ctx, ownerID, *updated.FinanceEntryID)
		default:
			_, _ = c.Finance.UpdateOwned(ctx, ownerID, *updated.FinanceEntryID, bson.M{
				"status": models.FinanceStatusPending,
			})
		}
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{"bill": updated})
}

// resolveApartment — authz chokepoint; see MoveInBillController.resolveApartment.
// Returns the APARTMENT'S OWNER user ID (not the requester's).
func (c *MoveOutBillController) resolveApartment(
	w http.ResponseWriter, r *http.Request,
) (bson.ObjectID, bson.ObjectID, bool) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return bson.ObjectID{}, bson.ObjectID{}, false
	}
	apartmentID, ok := parseObjectIDPath(r, "apartmentId")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสหอพักไม่ถูกต้อง", "invalid_id")
		return bson.ObjectID{}, bson.ObjectID{}, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, apartmentID)
		if err != nil {
			if errors.Is(err, helpers.ErrApartmentNotFound) || errors.Is(err, helpers.ErrForbidden) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
				return bson.ObjectID{}, bson.ObjectID{}, false
			}
			log.Printf("authz error apartment=%s requester=%s: %v",
				apartmentID.Hex(), requesterID.Hex(), err)
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return bson.ObjectID{}, bson.ObjectID{}, false
		}
		return decision.OwnerUserID, apartmentID, true
	}

	// Legacy fallback — pre-multi-user single-owner semantics.
	if _, err := c.Apartments.GetOwned(ctx, requesterID, apartmentID); err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
		return bson.ObjectID{}, bson.ObjectID{}, false
	}
	return requesterID, apartmentID, true
}

// resolveMoveOutBillAccess — chokepoint for /move-out-bills/{id} endpoints;
// see MoveInBillController.resolveMoveInBillAccess.
func (c *MoveOutBillController) resolveMoveOutBillAccess(
	w http.ResponseWriter, r *http.Request, billID bson.ObjectID,
) (bson.ObjectID, *models.MoveOutBill, bool) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return bson.ObjectID{}, nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	bill, err := c.Bills.GetByIDUnscoped(ctx, billID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
			return bson.ObjectID{}, nil, false
		}
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดข้อมูลบิลไม่สำเร็จ", "load_failed")
		return bson.ObjectID{}, nil, false
	}

	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, bill.ApartmentID)
		if err != nil {
			if errors.Is(err, helpers.ErrApartmentNotFound) || errors.Is(err, helpers.ErrForbidden) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
				return bson.ObjectID{}, nil, false
			}
			log.Printf("authz error move_out_bill=%s apartment=%s requester=%s: %v",
				billID.Hex(), bill.ApartmentID.Hex(), requesterID.Hex(), err)
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return bson.ObjectID{}, nil, false
		}
		return decision.OwnerUserID, bill, true
	}

	// Legacy fallback: bill.OwnerID must match the requester.
	if bill.OwnerID != requesterID {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
		return bson.ObjectID{}, nil, false
	}
	return requesterID, bill, true
}

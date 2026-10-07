package controllers

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

type BillController struct {
	Bills      *repositories.BillRepository
	Meters     *repositories.MeterReadingRepository
	Templates  *repositories.BillTemplateRepository
	// Drafts holds the non-meter half of the create-bill draft (rent
	// override + custom fees) server-side so it follows the owner across
	// devices. Optional: nil = localStorage-only (legacy / tests).
	Drafts *repositories.BillDraftRepository
	// Profiles supplies the shared apartment identity+payment profile that fills
	// the template's blank shared fields at issue time. Optional (nil = no merge).
	Profiles *repositories.ApartmentProfileRepository
	Finance    *repositories.FinanceRepository
	Apartments *repositories.ApartmentRepository
	Rooms      *repositories.RoomRepository
	// Users + CreditsTx power the per-room-month credit charge on fresh
	// bill creation. Wired from main.go after construction (like Authz).
	// When either is nil the charge is skipped (legacy / test fallback) so
	// the controller still functions in isolation.
	Users     *repositories.UserRepository
	CreditsTx *repositories.CreditTransactionRepository
	// ServiceCfg supplies the per-bill credit cost (admin-configurable). When
	// nil the charge falls back to 1 credit (the historical default).
	ServiceCfg *repositories.ServiceConfigRepository
	// Authz is the multi-user chokepoint. When set, resolveApartment /
	// resolveBillAccess allow Owner / CoOwner / Manager access. When nil
	// it falls back to legacy owner-only. Wired from main.go after
	// construction.
	Authz *helpers.ApartmentAuthz
	// BillAssets dedups the template logo out of each bill snapshot (stored
	// once, referenced by hash). Wired from main.go; nil keeps logos inline
	// (legacy/test behaviour).
	BillAssets *repositories.BillAssetRepository
	// LineSettings + LineUsers power the tenant LINE notification when the
	// owner manually changes a bill's due date — same courtesy push the
	// due-date-request approval flow sends. Both optional; nil = no notify.
	LineSettings *repositories.ApartmentLineSettingsRepository
	LineUsers    *repositories.ApartmentLineUserRepository
}

func NewBillController(
	bills *repositories.BillRepository,
	meters *repositories.MeterReadingRepository,
	templates *repositories.BillTemplateRepository,
	finance *repositories.FinanceRepository,
	apartments *repositories.ApartmentRepository,
	rooms *repositories.RoomRepository,
) *BillController {
	return &BillController{
		Bills:      bills,
		Meters:     meters,
		Templates:  templates,
		Finance:    finance,
		Apartments: apartments,
		Rooms:      rooms,
	}
}

// ─── GET /apartments/{apartmentId}/meter-readings ───────────────────────────
// Returns previous month's meter readings for a room so the frontend can
// auto-fill the "before" values.
//
// Query params: roomId (required), year, month (target billing period).
func (c *BillController) GetMeterReadings(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}

	roomIDStr := r.URL.Query().Get("roomId")
	if roomIDStr == "" {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณาระบุ roomId", "missing_room_id")
		return
	}
	roomID, err := bson.ObjectIDFromHex(roomIDStr)
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "roomId ไม่ถูกต้อง", "invalid_room_id")
		return
	}

	year, _ := strconv.Atoi(r.URL.Query().Get("year"))
	month, _ := strconv.Atoi(r.URL.Query().Get("month"))
	if year <= 0 {
		year = time.Now().Year()
	}
	if month < 1 || month > 12 {
		month = int(time.Now().Month())
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	type AutoFill struct {
		ItemID string   `json:"itemId"`
		Before float64  `json:"before"`
		After  *float64 `json:"after,omitempty"`
	}
	var result []AutoFill

	// Merge PER ITEM: exact current-month rows win, and any item they don't
	// cover falls back to last month's "after" → this month's "before".
	// This must never be all-or-nothing — the external digital-meter API can
	// legitimately write ONE utility for the period (an electric-only
	// gateway), and branching on "any current row exists" used to suppress
	// the water fallback entirely, silently billing water at zero usage.
	currentReadings, _ := c.Meters.GetReadingsByPeriod(ctx, ownerID, apartmentID, roomID, year, month)
	covered := map[string]bool{}
	for _, rd := range currentReadings {
		after := rd.After
		covered[rd.ItemID] = true
		result = append(result, AutoFill{
			ItemID: rd.ItemID,
			Before: rd.Before,
			After:  &after,
		})
	}
	prevReadings, err := c.Meters.GetPreviousReadings(ctx, ownerID, apartmentID, roomID, year, month)
	if err != nil && len(result) == 0 {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดค่ามิเตอร์ไม่สำเร็จ", "load_failed")
		return
	}
	for _, rd := range prevReadings {
		if covered[rd.ItemID] {
			continue
		}
		result = append(result, AutoFill{
			ItemID: rd.ItemID,
			Before: rd.After, // last month's "after" → this month's "before"
		})
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{"readings": result})
}

// ─── GET /apartments/{apartmentId}/bills/last-rent ──────────────────────────
// Returns {roomId → rent unit price on that room's most recent non-void
// bill}. The create-bill grid prefills rent from here first (owner's rule:
// last bill → room special price → apartment default), so a rent that was
// negotiated on last month's bill carries forward automatically.
func (c *BillController) LastRent(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	m, err := c.Bills.LastRentByRoom(ctx, ownerID, apartmentID)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดค่าเช่าล่าสุดไม่สำเร็จ", "load_failed")
		return
	}
	out := make(map[string]float64, len(m))
	for id, price := range m {
		out[id.Hex()] = price
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"lastRent": out})
}

// ─── GET /apartments/{apartmentId}/bill-drafts?year&month ───────────────────
// Every room's server-side draft (rent override + custom fees) for the
// period, so the create-bill grid can restore what was typed on ANOTHER
// device. Rooms with nothing typed are simply absent.
func (c *BillController) ListBillDrafts(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	if c.Drafts == nil {
		helpers.WriteJSON(w, http.StatusOK, map[string]any{"drafts": []any{}})
		return
	}
	year, _ := strconv.Atoi(r.URL.Query().Get("year"))
	month, _ := strconv.Atoi(r.URL.Query().Get("month"))
	if year <= 0 {
		year = time.Now().Year()
	}
	if month < 1 || month > 12 {
		month = int(time.Now().Month())
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	drafts, err := c.Drafts.ListByPeriod(ctx, ownerID, apartmentID, year, month)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดร่างบิลไม่สำเร็จ", "load_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"drafts": drafts})
}

// ─── PUT /apartments/{apartmentId}/bill-drafts ──────────────────────────────
// Saves one room's rent override + custom fees for a period (the "บันทึก"
// action alongside meter readings). Empty fees + no override deletes the
// draft — nothing typed must not shadow other devices.
func (c *BillController) SaveBillDraft(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	if c.Drafts == nil {
		helpers.WriteJSON(w, http.StatusOK, map[string]any{"saved": false})
		return
	}
	var req models.SaveBillDraftRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	roomID, err := bson.ObjectIDFromHex(strings.TrimSpace(req.RoomID))
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "roomId ไม่ถูกต้อง", "invalid_room_id")
		return
	}
	if req.Year < 2000 || req.Year > 2100 || req.Month < 1 || req.Month > 12 {
		helpers.WriteError(w, http.StatusBadRequest, "งวดไม่ถูกต้อง", "invalid_period")
		return
	}
	if len(req.CustomFees) > 30 {
		helpers.WriteError(w, http.StatusBadRequest, "รายการค่าอื่น ๆ มากเกินไป", "too_many_fees")
		return
	}
	if req.RentOverride != nil && (*req.RentOverride < 0 || *req.RentOverride > 1e7) {
		helpers.WriteError(w, http.StatusBadRequest, "ค่าเช่าไม่ถูกต้อง", "invalid_rent")
		return
	}
	// Keep only fees that would actually bill (named + non-zero), trimmed.
	fees := make([]models.BillDraftFee, 0, len(req.CustomFees))
	for _, f := range req.CustomFees {
		label := strings.TrimSpace(f.Label)
		if label == "" || f.Amount == 0 || len([]rune(label)) > 120 || math.Abs(f.Amount) > 1e7 {
			continue
		}
		fees = append(fees, models.BillDraftFee{Label: label, Amount: f.Amount})
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	room, err := c.Rooms.GetOwned(ctx, ownerID, roomID)
	if err != nil || room == nil || room.ApartmentID != apartmentID {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบห้องนี้", "room_not_found")
		return
	}
	if err := c.Drafts.Upsert(ctx, &models.BillDraft{
		OwnerID: ownerID, ApartmentID: apartmentID, RoomID: roomID,
		Year: req.Year, Month: req.Month, RentOverride: req.RentOverride, CustomFees: fees,
	}); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "บันทึกร่างบิลไม่สำเร็จ", "save_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"saved": true, "fees": len(fees)})
}

// ─── PUT /apartments/{apartmentId}/meter-readings ───────────────────────────
// SaveMeterReadings persists typed meter values for a room+month WITHOUT
// creating a bill — the "จดมิเตอร์ไว้ก่อน" flow: the owner walks the building
// noting meters room by room, saves each, and generates the bills later.
// Writes the SAME keys the bill-create path upserts, so GetMeterReadings
// restores these numbers into the generate modal and the eventual bill simply
// overwrites them — never a duplicate row.
func (c *BillController) SaveMeterReadings(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}

	var req models.SaveMeterReadingsRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	roomID, err := bson.ObjectIDFromHex(strings.TrimSpace(req.RoomID))
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "roomId ไม่ถูกต้อง", "invalid_room_id")
		return
	}
	if req.Year < 2000 || req.Year > 2100 {
		helpers.WriteError(w, http.StatusBadRequest, "ปีไม่ถูกต้อง", "invalid_year")
		return
	}
	if req.Month < 1 || req.Month > 12 {
		helpers.WriteError(w, http.StatusBadRequest, "เดือนไม่ถูกต้อง", "invalid_month")
		return
	}
	if len(req.Readings) == 0 {
		helpers.WriteError(w, http.StatusBadRequest, "ไม่มีค่ามิเตอร์ให้บันทึก", "empty_readings")
		return
	}
	if len(req.Readings) > 50 {
		helpers.WriteError(w, http.StatusBadRequest, "รายการมิเตอร์มากเกินไป", "too_many_readings")
		return
	}
	for _, rd := range req.Readings {
		if strings.TrimSpace(rd.ItemID) == "" {
			helpers.WriteError(w, http.StatusBadRequest, "รายการมิเตอร์ไม่ถูกต้อง", "invalid_item")
			return
		}
		if rd.Before < 0 || rd.After < 0 {
			helpers.WriteError(w, http.StatusBadRequest, "ค่ามิเตอร์ต้องไม่ติดลบ", "invalid_reading")
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// The room must exist AND live in this apartment — otherwise a stray
	// roomId would write orphan readings under this apartment's keys.
	room, err := c.Rooms.GetOwned(ctx, ownerID, roomID)
	if err != nil || room == nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบห้องนี้", "room_not_found")
		return
	}
	if room.ApartmentID != apartmentID {
		helpers.WriteError(w, http.StatusBadRequest, "ห้องไม่ได้อยู่ในหอพักนี้", "room_apartment_mismatch")
		return
	}

	snapshots := make([]models.MeterSnapshot, 0, len(req.Readings))
	for _, rd := range req.Readings {
		snapshots = append(snapshots, models.MeterSnapshot{
			OwnerID:     ownerID,
			ApartmentID: apartmentID,
			RoomID:      roomID,
			ItemID:      strings.TrimSpace(rd.ItemID),
			Year:        req.Year,
			Month:       req.Month,
			Before:      rd.Before,
			After:       rd.After,
		})
	}
	if err := c.Meters.UpsertBatch(ctx, snapshots); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "บันทึกค่ามิเตอร์ไม่สำเร็จ", "save_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"saved": len(snapshots)})
}

// ─── POST /apartments/{apartmentId}/bills ───────────────────────────────────
// Creates a new bill: calculates line totals, persists the bill, saves meter
// readings, and creates a pending finance entry — all in one request.
func (c *BillController) Create(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}

	var req models.CreateBillRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}

	// Validate room ID.
	if strings.TrimSpace(req.RoomID) == "" {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณาระบุห้อง", "missing_room")
		return
	}
	roomOID, err := bson.ObjectIDFromHex(req.RoomID)
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "roomId ไม่ถูกต้อง", "invalid_room_id")
		return
	}
	if req.Month < 1 || req.Month > 12 {
		helpers.WriteError(w, http.StatusBadRequest, "เดือนไม่ถูกต้อง", "invalid_month")
		return
	}
	if req.Year < 2000 || req.Year > 2100 {
		helpers.WriteError(w, http.StatusBadRequest, "ปีไม่ถูกต้อง", "invalid_year")
		return
	}
	if len(req.ExtraItems) > 20 {
		helpers.WriteError(w, http.StatusBadRequest, "ค่าใช้จ่ายเพิ่มมากเกินไป", "too_many_extras")
		return
	}
	for _, ex := range req.ExtraItems {
		if strings.TrimSpace(ex.Label) == "" {
			helpers.WriteError(w, http.StatusBadRequest,
				"กรุณาระบุชื่อรายการค่าใช้จ่ายเพิ่ม", "extra_label_required")
			return
		}
		if len(ex.Label) > 200 {
			helpers.WriteError(w, http.StatusBadRequest,
				"ชื่อรายการค่าใช้จ่ายเพิ่มยาวเกินไป", "extra_label_too_long")
			return
		}
		if ex.Amount == 0 {
			helpers.WriteError(w, http.StatusBadRequest,
				"กรุณาระบุจำนวนเงินของค่าใช้จ่ายเพิ่ม", "extra_amount_required")
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	// 1. Fetch room details + apartment (for due-day / penalty terms).
	room, err := c.Rooms.GetOwned(ctx, ownerID, roomOID)
	if err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบห้องนี้", "room_not_found")
		return
	}
	apt, err := c.Apartments.GetOwned(ctx, ownerID, apartmentID)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดข้อมูลหอพักไม่สำเร็จ", "apt_load_failed")
		return
	}
	// Due date = the NEXT time the apartment's dueDay comes around, counted
	// from the bill date (owner's call: "จ่ายภายในวันที่ 5" means the coming
	// 5th, not the 5th of the month after the period). Issued 1 Aug → due
	// 5 Aug; issued 6 Aug → due 5 Sep. Never lands in the past, so a bill
	// can't start life already accruing penalty.
	dueAnchor := time.Now()
	if bd, perr := time.Parse("2006-01-02", strings.TrimSpace(req.BillDate)); perr == nil {
		dueAnchor = bd
	}
	dueDate := helpers.NextDueDate(dueAnchor, apt.DueDay)
	penaltyPerDay := helpers.NormalizePenaltyPerDay(apt.PenaltyPerDay)
	penaltyEnabled := apt.PenaltyEnabled
	// Cross-apartment guard: ownerID is the apartment's PRINCIPAL user
	// (per multi-user refactor), and the same principal can own
	// multiple apartments. Without this check, a Manager scoped to
	// apartment A could submit a roomId from apartment B (same owner)
	// and we'd file the bill against A's apartment_id with B's
	// room_id — phantom row in A's list. Mirror the guard used by
	// reservation_controller.go and move_in_bill_controller.go.
	if room.ApartmentID != apartmentID {
		helpers.WriteError(w, http.StatusBadRequest,
			"ห้องไม่ได้อยู่ในหอพักนี้", "room_apartment_mismatch")
		return
	}

	// 2. Look up an existing bill for the same (room, month, year).
	//    Non-void only — voided bills don't block recreate.
	//    Two outcomes:
	//      a) existing == nil           → fresh create (default path below)
	//      b) existing.Status == paid   → blocked (owner must explicitly
	//         void the paid bill first; auto-overwriting a paid bill
	//         would corrupt the finance record + tenant proof of payment)
	//      c) existing.Status == pending → REGENERATE: refresh the
	//         existing bill's content in place so we keep one bill per
	//         (room, month, year). Handled after the line-calc step.
	existing, err := c.Bills.GetByRoomAndMonth(ctx, ownerID, roomOID, req.Year, req.Month)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบบิลซ้ำไม่สำเร็จ", "dup_check_failed")
		return
	}
	if existing != nil && existing.Status == models.BillStatusPaid {
		helpers.WriteError(w, http.StatusConflict,
			fmt.Sprintf("ห้อง %s บิลเดือน %d/%d ชำระแล้ว — หากต้องการสร้างใหม่ กรุณายกเลิกบิลเดิมก่อน",
				room.Number, req.Month, req.Year),
			"bill_already_paid")
		return
	}

	// 3. Fetch bill template.
	tpl, err := c.Templates.GetByApartment(ctx, ownerID, apartmentID)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusNotFound,
			"ยังไม่มีเทมเพลตบิล กรุณาสร้างเทมเพลตก่อน", "no_template")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError,
			"โหลดเทมเพลตใบแจ้งหนี้ไม่สำเร็จ", "load_template_failed")
		return
	}
	// Fill the template's blank shared fields (business/address/logo/bank/QR) from
	// the shared apartment profile BEFORE the snapshot, so the issued bill freezes
	// the resolved values. A non-empty template field overrides the profile.
	if c.Profiles != nil {
		tpl.MergeProfile(c.Profiles.GetOrEmpty(ctx, ownerID, apartmentID))
	}

	// 4. Calculate bill lines (same logic as GenerateBill).
	meterMap := make(map[string]models.MeterReading, len(req.MeterReadings))
	for _, mr := range req.MeterReadings {
		meterMap[mr.ItemID] = mr
	}
	overrideMap := make(map[string]models.ItemOverride, len(req.ItemOverrides))
	for _, ov := range req.ItemOverrides {
		overrideMap[ov.ItemID] = ov
	}

	var grandTotal float64
	lines := make([]models.GeneratedBillLine, 0, len(tpl.Items))
	for _, item := range tpl.Items {
		line := models.GeneratedBillLine{
			ItemID:    item.ID,
			Label:     item.Label,
			HasMeter:  item.HasMeter,
			UnitPrice: item.UnitPrice,
			Qty:       item.DefaultQty,
		}

		// If the item is "rent" and the room has a custom price, use it.
		if item.ID == "rent" && room.RoomPrice != nil {
			line.UnitPrice = float64(*room.RoomPrice)
		}

		// Apply meter reading if present.
		if mr, ok := meterMap[item.ID]; ok && item.HasMeter {
			line.Before = mr.Before
			line.After = mr.After
			line.Qty = mr.After - mr.Before
			if line.Qty < 0 {
				line.Qty = 0
			}
		}

		// Apply overrides.
		if ov, ok := overrideMap[item.ID]; ok {
			if ov.Qty != nil {
				line.Qty = *ov.Qty
			}
			if ov.UnitPrice != nil {
				line.UnitPrice = *ov.UnitPrice
			}
		}

		// Compute amount respecting minimum charge.
		amount := line.UnitPrice * line.Qty
		if item.MinCharge != nil && amount < *item.MinCharge {
			amount = *item.MinCharge
		}
		line.Amount = amount
		grandTotal += amount

		lines = append(lines, line)
	}

	// 4b. Custom one-off fees for THIS room+period (owner-typed): appended
	// after the template lines. Negative amount = discount.
	for i, ex := range req.ExtraItems {
		amount := ex.Amount
		lines = append(lines, models.GeneratedBillLine{
			ItemID:    fmt.Sprintf("extra-%d", i+1),
			Label:     strings.TrimSpace(ex.Label),
			Qty:       1,
			UnitPrice: amount,
			Amount:    amount,
		})
		grandTotal += amount
	}
	// Discounts can't push the bill below zero — a negative invoice breaks
	// payment matching (slip amounts) and the finance ledger.
	if grandTotal < 0 {
		helpers.WriteError(w, http.StatusBadRequest,
			"ยอดรวมบิลติดลบ — กรุณาตรวจสอบส่วนลด", "negative_total")
		return
	}

	// 5. Build bill document.
	billDate := strings.TrimSpace(req.BillDate)
	if billDate == "" {
		billDate = time.Now().Format("2006-01-02")
	}
	billNumber := room.Number + "-" + billDate

	// Dedup the logo: store it once in bill_assets and reference it by hash so
	// the (heavy) base64 logo isn't copied into every bill. Best-effort — falls
	// back to the inline data URL when the store is unset or the write fails.
	snapLogoURL, snapLogoAssetID := tpl.LogoDataURL, ""
	if c.BillAssets != nil {
		if h, err := c.BillAssets.Put(ctx, tpl.LogoDataURL); err == nil && h != "" {
			snapLogoURL, snapLogoAssetID = "", h
		}
	}

	snapshot := models.BillTemplateSnapshot{
		Title:             tpl.Title,
		BusinessName:      tpl.BusinessName,
		Address:           tpl.Address,
		ContactLine:       tpl.ContactLine,
		LogoDataURL:       snapLogoURL,
		LogoAssetID:       snapLogoAssetID,
		LogoSize:          tpl.LogoSize,
		BankAccountName:   tpl.BankAccountName,
		BankAccountNameEn: tpl.BankAccountNameEn,
		BankAccountNumber: tpl.BankAccountNumber,
		BankName:          tpl.BankName,
		BankID:            tpl.BankID,
		DueNotice:         tpl.DueNotice,
		LateFeeNotice:     tpl.LateFeeNotice,
		QrDataURL:         tpl.QrDataURL,
		QrCaption:         tpl.QrCaption,
		PromptPayID:       tpl.PromptPayID,
		PromptPayIDKind:   tpl.PromptPayIDKind,
	}

	// 6. REGENERATE path — when a pending bill already exists for this
	// (room, month, year), refresh it in place instead of creating a
	// duplicate. Same _id is preserved so existing LINE share links,
	// finance entry linkage, and bill_attachments stay valid. Meters
	// get re-upserted below regardless of path (idempotent).
	if existing != nil {
		// Regenerate inherits NEW penalty terms but PRESERVES any
		// admin-edited dueDate — owners often shift the due date by a
		// few days for a specific room/period and don't want a casual
		// regenerate to revert it. If the original bill had no due
		// date (legacy data), backfill from the apartment now.
		nextDueDate := existing.DueDate
		if nextDueDate == "" {
			nextDueDate = dueDate
		}
		updated, err := c.Bills.UpdateContent(ctx, ownerID, existing.ID, repositories.BillUpdateContent{
			BillDate:         billDate,
			BillNumber:       billNumber,
			TenantName:       room.TenantName,
			Lines:            lines,
			GrandTotal:       grandTotal,
			TemplateSnapshot: snapshot,
			DueDate:          nextDueDate,
			PenaltyPerDay:    penaltyPerDay,
			PenaltyEnabled:   penaltyEnabled,
		})
		if err != nil {
			helpers.WriteError(w, http.StatusInternalServerError, "อัปเดตบิลไม่สำเร็จ", "bill_update_failed")
			return
		}

		// Refresh meter snapshots (UpsertBatch is idempotent — same
		// (room, year, month, item) key just gets overwritten).
		meterSnapshots := buildMeterSnapshots(ownerID, apartmentID, roomOID, req)
		_ = c.Meters.UpsertBatch(ctx, meterSnapshots)
		// Same as the fresh-create path: the (re)issued bill is the record;
		// the typed draft has served its purpose. Also sync the room price.
		c.syncRoomPriceFromBill(ctx, ownerID, roomOID, room, lines)
		if c.Drafts != nil {
			_ = c.Drafts.DeleteForRoomPeriod(ctx, ownerID, apartmentID, roomOID, req.Year, req.Month)
		}

		// Sync the linked finance entry's amount (if still pending —
		// don't disturb anything an owner has already reconciled).
		if existing.FinanceEntryID != nil {
			amountTHB := int64(math.Round(grandTotal))
			_, _ = c.Finance.UpdateOwned(ctx, ownerID, *existing.FinanceEntryID, bson.M{
				"amount":      amountTHB,
				"description": billFinanceDescription(room.Number, req.Month, req.Year),
				"updated_at":  time.Now().UTC(),
			})
		}

		// The persisted snapshot has the logo deduped out (LogoAssetID only),
		// so re-attach it to the response — the frontend prints straight from
		// this object without re-fetching.
		updated.TemplateSnapshot.LogoDataURL = tpl.LogoDataURL
		annotateBillPenalty(updated)
		helpers.WriteJSON(w, http.StatusOK, map[string]any{
			"bill":           updated,
			"financeEntryId": existing.FinanceEntryID,
			"regenerated":    true,
			"creditCharged":  false, // regenerate is always free
		})
		return
	}

	// 6b. CREDIT CHARGE (fresh create only). A brand-new bill for a room-month
	// costs the apartment OWNER 1 credit. The ledger ref is keyed on the stable
	// (apartment, room number, year, month) slot — NOT the room ObjectID — so we
	// charge at most once per room-month no matter how the bill is re-made:
	//   - regenerating a pending bill never reaches here (handled above) → free
	//   - re-creating a previously-voided bill for the same room-month → free
	//   - DELETING the room and re-creating it (new ObjectID, same number) then
	//     re-billing the same month → free (the ref ignores the ObjectID)
	//     (HasCharge short-circuits even at zero balance for all of the above)
	//   - two racing fresh creates → unique index makes the 2nd a no-op refund
	// At zero balance the request is rejected BEFORE any bill row is inserted,
	// so an out-of-credit owner cannot materialize (or therefore download) a
	// bill. The charge is the apartment principal's so Managers draw the
	// owner's pool.
	chargeRef := models.BillChargeRef(apartmentID, room.Number, req.Year, req.Month)
	creditCharged := false
	// Captured split of the charge, so an unwind refunds each portion to its
	// ORIGINAL wallet (free→free with its expiry, paid→paid).
	var chargedFree, chargedPaid int64
	var chargedFreeExpireAt *time.Time
	billCost := int64(1) // historical default; overridden by service config below
	if c.ServiceCfg != nil {
		if svc, err := c.ServiceCfg.Get(ctx); err == nil {
			billCost = svc.BillCharge
		}
	}
	if c.Users != nil && c.CreditsTx != nil && billCost > 0 {
		alreadyCharged, err := c.CreditsTx.HasCharge(ctx, ownerID, chargeRef)
		if err != nil {
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบเครดิตไม่สำเร็จ", "credit_check_failed")
			return
		}
		if !alreadyCharged {
			// Spend draws the free wallet first, then the paid wallet, atomically.
			spend, err := c.Users.SpendCredits(ctx, ownerID, billCost, time.Now().UTC())
			if errors.Is(err, repositories.ErrInsufficientCredit) {
				helpers.WriteError(w, http.StatusPaymentRequired,
					"เครดิตไม่พอสำหรับออกบิล กรุณาเติมเครดิตก่อนสร้างบิล", "insufficient_credit")
				return
			}
			if err != nil {
				helpers.WriteError(w, http.StatusInternalServerError, "หักเครดิตไม่สำเร็จ", "credit_charge_failed")
				return
			}
			chargedFree, chargedPaid, chargedFreeExpireAt = spend.FreeSpent, spend.PaidSpent, spend.FreeExpireAt
			// Record the charge keyed by the unique ref. A duplicate-key means a
			// concurrent request already charged this room-month — refund ours
			// and proceed free. Any other write error: refund and fail so we
			// never silently lose a credit.
			recErr := c.CreditsTx.Record(ctx, &models.CreditTransaction{
				UserID:       ownerID,
				Type:         models.CreditTxTypeCharge,
				Amount:       -billCost,
				BalanceAfter: spend.TotalAfter,
				Reason:       billFinanceDescription(room.Number, req.Month, req.Year),
				Ref:          chargeRef,
			})
			if recErr != nil {
				// Unwind the deduction back to the original wallets. If THIS also
				// fails we've lost a credit with no ledger row — log loudly so it's
				// reconcilable instead of silently swallowed (a retry re-charges).
				if refErr := c.Users.RefundSpend(ctx, ownerID, chargedFree, chargedPaid, chargedFreeExpireAt, time.Now().UTC()); refErr != nil {
					log.Printf("CREDIT UNWIND FAILED (record err): owner=%s ref=%s recErr=%v refundErr=%v",
						ownerID.Hex(), chargeRef, recErr, refErr)
				}
				if !repositories.IsDuplicateKey(recErr) {
					helpers.WriteError(w, http.StatusInternalServerError, "บันทึกเครดิตไม่สำเร็จ", "credit_record_failed")
					return
				}
			} else {
				creditCharged = true
			}
		}
	}

	bill := &models.Bill{
		OwnerID:          ownerID,
		CreatedByUserID:  requesterID(r),
		ApartmentID:      apartmentID,
		RoomID:           roomOID,
		RoomNumber:       room.Number,
		TenantName:       room.TenantName,
		Year:             req.Year,
		Month:            req.Month,
		BillDate:         billDate,
		BillNumber:       billNumber,
		Lines:            lines,
		GrandTotal:       grandTotal,
		Status:           models.BillStatusPending,
		TemplateSnapshot: snapshot,
		DueDate:          dueDate,
		PenaltyPerDay:    penaltyPerDay,
		PenaltyEnabled:   penaltyEnabled,
	}

	// 7. Save bill. If this fails after a successful charge, unwind the charge
	// (refund + drop the ledger ref) so a retry charges correctly. Both unwind
	// steps must land — if either fails we'd otherwise leave an orphaned charge
	// row (HasCharge would then make the retry free, leaking the lost credit).
	// We can't transact (no sessions in this codebase), so log loudly to make
	// the rare double-failure reconcilable.
	if err := c.Bills.Create(ctx, bill); err != nil {
		// Concurrent double-submit: another request already created this
		// room-month's bill and won the unique-index race (uniq_owner_room_
		// period_active). The slot is filled and the single credit charge
		// stands — return the existing bill idempotently rather than erroring
		// or unwinding (unwinding would orphan the surviving bill from its
		// charge). This is the same observable result as a regenerate.
		if repositories.IsDuplicateKey(err) {
			if existing, gerr := c.Bills.GetByRoomAndMonth(ctx, ownerID, roomOID, req.Year, req.Month); gerr == nil && existing != nil {
				annotateBillPenalty(existing)
				helpers.WriteJSON(w, http.StatusOK, map[string]any{
					"bill":           existing,
					"financeEntryId": existing.FinanceEntryID,
					"regenerated":    true,
					"creditCharged":  creditCharged,
				})
				return
			}
		}
		if creditCharged {
			refErr := c.Users.RefundSpend(ctx, ownerID, chargedFree, chargedPaid, chargedFreeExpireAt, time.Now().UTC())
			delErr := c.CreditsTx.DeleteCharge(ctx, ownerID, chargeRef)
			if refErr != nil || delErr != nil {
				log.Printf("CREDIT UNWIND FAILED (bill create err): owner=%s ref=%s billErr=%v refundErr=%v deleteErr=%v",
					ownerID.Hex(), chargeRef, err, refErr, delErr)
			}
		}
		helpers.WriteError(w, http.StatusInternalServerError, "บันทึกบิลไม่สำเร็จ", "bill_create_failed")
		return
	}

	// 7. Save meter readings.
	meterSnapshots := buildMeterSnapshots(ownerID, apartmentID, roomOID, req)
	if err := c.Meters.UpsertBatch(ctx, meterSnapshots); err != nil {
		// Bill was already saved; log the error but don't fail the whole request.
		// The meters can be corrected later.
		_ = err // TODO: structured logging
	}

	// 7b. Sync the room's special price to the rent this bill actually
	// charged (owner's rule: a rent typed on the create-bill screen becomes
	// the room's price going forward, so next month prefills it and the
	// tenant AI quotes it). Only the ROOM record moves — the apartment
	// default is never touched. Best-effort: never fails the bill.
	c.syncRoomPriceFromBill(ctx, ownerID, roomOID, room, lines)

	// 7c. The bill is now the record for this room-month: drop the server
	// draft (rent override + fees) so a later regenerate starts from the
	// bill, not from stale typed fees. Best-effort.
	if c.Drafts != nil {
		_ = c.Drafts.DeleteForRoomPeriod(ctx, ownerID, apartmentID, roomOID, req.Year, req.Month)
	}

	// 8. Create finance entry (income, pending).
	amountTHB := int64(math.Round(grandTotal))
	financeDesc := billFinanceDescription(room.Number, req.Month, req.Year)

	finEntry := &models.FinanceEntry{
		OwnerID:         ownerID,
		CreatedByUserID: requesterID(r),
		ApartmentID:     apartmentID,
		Type:            models.FinanceTypeIncome,
		Status:          models.FinanceStatusPending,
		Category:        "bill",
		Description: financeDesc,
		BillID:      &bill.ID,
		RoomID:      &roomOID,
		Amount:      amountTHB,
		Year:        req.Year,
		Month:       req.Month,
		OccurredAt:  time.Now().UTC(),
	}
	if err := c.Finance.Create(ctx, finEntry); err != nil {
		// Bill saved, meter saved, but finance entry failed. Log but don't fail.
		_ = err // TODO: structured logging
	}

	// 9. Link bill → finance entry.
	if !finEntry.ID.IsZero() {
		_ = c.Bills.SetFinanceEntryID(ctx, bill.ID, finEntry.ID)
		bill.FinanceEntryID = &finEntry.ID
	}

	// Re-attach the deduped logo to the response (persisted snapshot keeps only
	// LogoAssetID) so the just-created bill prints with its logo, no reload.
	bill.TemplateSnapshot.LogoDataURL = tpl.LogoDataURL
	annotateBillPenalty(bill)
	helpers.WriteJSON(w, http.StatusCreated, map[string]any{
		"bill":           bill,
		"financeEntryId": finEntry.ID,
		"creditCharged":  creditCharged,
	})
}

// ─── GET /apartments/{apartmentId}/bills ────────────────────────────────────
func (c *BillController) List(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	year, _ := strconv.Atoi(r.URL.Query().Get("year"))
	month, _ := strconv.Atoi(r.URL.Query().Get("month"))

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	bills, err := c.Bills.ListByApartment(ctx, ownerID, apartmentID, year, month)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดรายการบิลไม่สำเร็จ", "list_failed")
		return
	}
	// Single apartment fetch for the legacy-bill fallback: bills
	// created before the penalty snapshot existed would otherwise
	// render with no overdue indicator. Cost is one Mongo lookup
	// per list call. Failures here are NOT fatal — we degrade to
	// the snapshot-only path.
	apt, _ := c.Apartments.GetOwned(ctx, ownerID, apartmentID)
	for i := range bills {
		annotateBillPenaltyWithApt(&bills[i], apt)
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"bills": bills})
}

// ─── GET /bills/{id} ────────────────────────────────────────────────────────
//
// Authz: this endpoint lives at /bills/{id} (no apartmentID in path).
// We first load the bill unscoped to discover its apartment_id, then
// authz against that — see resolveBillAccess.
func (c *BillController) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสบิลไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, bill, ok := c.resolveBillAccess(w, r, id)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	apt, _ := c.Apartments.GetOwned(ctx, ownerID, bill.ApartmentID)
	annotateBillPenaltyWithApt(bill, apt)
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"bill": bill})
}

// ─── PATCH /bills/{id}/status ───────────────────────────────────────────────
// Updates the bill status and syncs the linked finance entry.
//
// Authz: /bills/{id}/status — apartment members (all 3 roles) can flip
// status. We resolve via resolveBillAccess which reads the bill's
// apartment_id and gates on the chokepoint.
func (c *BillController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสบิลไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, _, ok := c.resolveBillAccess(w, r, id)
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
		helpers.WriteError(w, http.StatusBadRequest, "สถานะไม่ถูกต้อง (pending|paid|void)", "invalid_status")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Update bill status.
	updated, err := c.Bills.UpdateStatus(ctx, ownerID, id, req.Status)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล หรือคุณไม่ใช่เจ้าของ", "not_found")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "อัปเดตสถานะไม่สำเร็จ", "update_failed")
		return
	}

	// Sync finance entry status.
	if updated.FinanceEntryID != nil {
		var finStatus models.FinanceEntryStatus
		switch req.Status {
		case models.BillStatusPaid:
			finStatus = models.FinanceStatusPaid
		case models.BillStatusVoid:
			// For void, we set the finance entry status to a special marker.
			// Since we only have "paid"/"pending", we'll delete it for void.
			_ = c.Finance.DeleteOwned(ctx, ownerID, *updated.FinanceEntryID)
			helpers.WriteJSON(w, http.StatusOK, map[string]any{"bill": updated})
			return
		default:
			finStatus = models.FinanceStatusPending
		}
		if finStatus == models.FinanceStatusPaid {
			// Full sync, not just the status: the ledger must record the amount
			// actually owed INCLUDING any late penalty. Setting status alone
			// booked only the original bill face value, silently dropping every
			// penalty the tenant paid. See finance_sync.go.
			syncBillFinance(ctx, c.Finance, ownerID, updated, time.Now().UTC())
		} else {
			_, _ = c.Finance.UpdateOwned(ctx, ownerID, *updated.FinanceEntryID, bson.M{
				"status": finStatus,
			})
		}
	}

	annotateBillPenalty(updated)
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"bill": updated})
}

// ─── PATCH /bills/{id}/due-date ─────────────────────────────────────────────
// Lets an admin override the due date on a single bill after it's been
// created. Useful when a tenant negotiates an extension, or when the
// apartment-wide due-day setting was wrong when the bill was generated.
//
// Authz: any apartment role can flip this (operational action).
// Validation: dueDate must be YYYY-MM-DD and must NOT predate the
// first day of the bill's period — paying "due" before the period
// even starts is nonsensical and almost certainly a typo.
func (c *BillController) UpdateDueDate(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสบิลไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, bill, ok := c.resolveBillAccess(w, r, id)
	if !ok {
		return
	}

	var req models.UpdateBillDueDateRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	req.DueDate = strings.TrimSpace(req.DueDate)
	parsed, err := time.Parse("2006-01-02", req.DueDate)
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest,
			"รูปแบบวันที่ไม่ถูกต้อง (ต้องเป็น YYYY-MM-DD)", "invalid_due_date")
		return
	}
	periodStart := time.Date(bill.Year, time.Month(bill.Month), 1, 0, 0, 0, 0, time.UTC)
	if parsed.Before(periodStart) {
		helpers.WriteError(w, http.StatusBadRequest,
			"วันครบกำหนดต้องไม่ก่อนวันที่เริ่มของงวดบิล", "due_date_before_period")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	oldDueDate := bill.DueDate
	updated, err := c.Bills.UpdateDueDate(ctx, ownerID, id, req.DueDate)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "อัปเดตวันครบกำหนดไม่สำเร็จ", "update_failed")
		return
	}
	annotateBillPenalty(updated)
	// Tell the tenant their due date moved (async, best-effort) — a silent
	// change would surprise whoever budgeted around the old date.
	if oldDueDate != updated.DueDate {
		go c.notifyTenantDueDateChanged(updated, oldDueDate)
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"bill": updated})
}

// notifyTenantDueDateChanged pushes a LINE message to the room's linked
// tenant after the owner manually edits a bill's due date — mirroring the
// courtesy notification of the due-date-request approval flow. Best-effort:
// no LINE settings, no linked tenant, or a failed push are all silent.
func (c *BillController) notifyTenantDueDateChanged(bill *models.Bill, oldDueDate string) {
	if c.LineSettings == nil || c.LineUsers == nil || bill == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	settings, err := c.LineSettings.GetByApartment(ctx, bill.OwnerID, bill.ApartmentID)
	if err != nil || settings == nil || strings.TrimSpace(settings.ChannelAccessToken) == "" {
		return
	}
	lineUser, err := c.LineUsers.GetActiveByRoom(ctx, bill.OwnerID, bill.ApartmentID, bill.RoomID)
	if err != nil || lineUser == nil || lineUser.LineUserID == "" {
		return
	}

	newText := bill.DueDate
	if t, perr := time.Parse("2006-01-02", bill.DueDate); perr == nil {
		newText = formatThaiDateMoveOut(t)
	}
	text := "📅 แจ้งเปลี่ยนวันครบกำหนดชำระค่ะ\n\n- ห้อง " + bill.RoomNumber +
		"\n- บิล " + bill.BillNumber
	if label := buildMonthLabel(bill.Month, bill.Year); label != "" {
		text += "\n- " + label
	}
	if t, perr := time.Parse("2006-01-02", oldDueDate); perr == nil {
		text += "\n- เดิม: " + formatThaiDateMoveOut(t)
	}
	text += "\n- วันครบกำหนดใหม่: " + newText +
		"\n\nหากมีข้อสงสัย ติดต่อผู้จัดการหอได้เลยนะคะ 🙏"

	client := helpers.NewLineClient(settings.ChannelAccessToken)
	if err := client.Push(ctx, lineUser.LineUserID, []helpers.LineMessage{helpers.LineTextMessage(text)}); err != nil {
		log.Printf("due-date change notify failed bill=%s room=%s err=%v",
			bill.ID.Hex(), bill.RoomID.Hex(), err)
	}
}

// ─── PATCH /bills/{id}/waive-penalty ────────────────────────────────────────
// Manually waives the late-fee on a single bill. Equivalent to the
// implicit waiver the slip verifier triggers when a tenant short-pays
// — but driven by an explicit admin choice (e.g. "this tenant told me
// they were in the hospital, drop the fine").
//
// Behavior:
//   - Sets expected_total = grandTotal (penalty dropped from target)
//   - Sets penalty_waived = true (UI shows the purple "ยกเว้นค่าปรับ" tag)
//   - If paid_amount >= grandTotal (tenant already paid the base),
//     flips status to paid AND syncs the linked finance entry.
//
// Authz: any apartment role (owner / co-owner / manager). This is an
// operational action like marking paid — Managers handle day-to-day
// concessions. Owner can still see + revert via the finance ledger.
func (c *BillController) WaivePenalty(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสบิลไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, _, ok := c.resolveBillAccess(w, r, id)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	updated, closed, err := c.Bills.WaivePenalty(ctx, ownerID, id)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ยกเว้นค่าปรับไม่สำเร็จ", "waive_failed")
		return
	}

	// If the waiver brings paid_amount up to expected_total, the
	// bill is effectively settled — flip status + sync finance.
	// Otherwise the bill stays pending (residual reduced).
	if closed && updated.Status == models.BillStatusPending {
		paid, err := c.Bills.UpdateStatus(ctx, ownerID, updated.ID, models.BillStatusPaid)
		if err == nil && paid != nil {
			updated = paid
			updated.PenaltyWaived = true // re-fetch overwrites; preserve flag
		}
		// PenaltyWaived is set on `updated` above, so syncBillFinance books the
		// waived (grandTotal-only) figure rather than one including a penalty
		// that was just forgiven.
		syncBillFinance(ctx, c.Finance, ownerID, updated, time.Now().UTC())
	}

	annotateBillPenalty(updated)
	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"bill":   updated,
		"closed": closed,
	})
}

// resolveApartment is the controller's gateway to the authz chokepoint.
// Returns the APARTMENT'S OWNER user ID (NOT the requester's) so all
// downstream repo calls (which still filter by owner_id) match data
// regardless of whether the requester is the founder or a member —
// members' actions effectively act on behalf of the apartment's
// principal user.
//
// When c.Authz is nil we fall back to the legacy owner-only path so
// the controller still functions in isolation (e.g. tests).
func (c *BillController) resolveApartment(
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

// resolveBillAccess is the chokepoint for bill-level endpoints that
// take /bills/{id} (no apartmentId in the path). It:
//
//  1. Loads the bill unscoped to discover its apartment_id
//  2. Runs the apartment chokepoint authz against (requester, apartment_id)
//  3. Returns (apartmentOwnerID, bill, true) on success
//
// Like resolveApartment, the returned ownerID is the APARTMENT'S
// principal user — so downstream owner-scoped repo calls work for
// members too. Returns false (and writes the response) on auth fail.
func (c *BillController) resolveBillAccess(
	w http.ResponseWriter, r *http.Request, billID bson.ObjectID,
) (bson.ObjectID, *models.Bill, bool) {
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
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
			return bson.ObjectID{}, nil, false
		}
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดบิลไม่สำเร็จ", "load_failed")
		return bson.ObjectID{}, nil, false
	}

	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, bill.ApartmentID)
		if err != nil {
			if errors.Is(err, helpers.ErrApartmentNotFound) || errors.Is(err, helpers.ErrForbidden) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
				return bson.ObjectID{}, nil, false
			}
			log.Printf("authz error bill=%s apartment=%s requester=%s: %v",
				billID.Hex(), bill.ApartmentID.Hex(), requesterID.Hex(), err)
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return bson.ObjectID{}, nil, false
		}
		return decision.OwnerUserID, bill, true
	}

	// Legacy fallback: bill.OwnerID must match the requester.
	if bill.OwnerID != requesterID {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
		return bson.ObjectID{}, nil, false
	}
	return requesterID, bill, true
}

// buildMeterSnapshots flattens the request's meter readings into the
// model rows that get upserted into meter_snapshots. Negative usage is
// clamped to 0 — a reading that went backwards is almost always a typo,
// not an actual reversal.
// syncRoomPriceFromBill writes the rent unit price charged on a freshly
// created bill into the room's special price when it differs. Whole-baht
// rents only (RoomPrice is an int64) — a fractional override is left alone
// rather than rounded into the room record.
func (c *BillController) syncRoomPriceFromBill(
	ctx context.Context,
	ownerID, roomID bson.ObjectID,
	room *models.Room,
	lines []models.GeneratedBillLine,
) {
	if c.Rooms == nil || room == nil {
		return
	}
	// Same rent-line resolver the last-rent prefill uses (never a metered
	// water/electric line, never a total) — the two must agree or the grid
	// would prefill one number and sync another.
	ln := repositories.RentLine(lines)
	if ln == nil {
		return
	}
	if ln.UnitPrice < 0 || ln.UnitPrice != math.Trunc(ln.UnitPrice) {
		return
	}
	rent := int64(ln.UnitPrice)
	if room.RoomPrice != nil && *room.RoomPrice == rent {
		return // already in sync
	}
	if _, err := c.Rooms.UpdateOwned(ctx, ownerID, roomID, bson.M{"room_price": rent}, nil); err != nil {
		log.Printf("bill create: room price sync failed room=%s rent=%d: %v", roomID.Hex(), rent, err)
		return
	}
	log.Printf("bill create: room %s special price synced to %d (was %v)", room.Number, rent, room.RoomPrice)
}

func buildMeterSnapshots(
	ownerID, apartmentID, roomID bson.ObjectID,
	req models.CreateBillRequest,
) []models.MeterSnapshot {
	out := make([]models.MeterSnapshot, 0, len(req.MeterReadings))
	for _, mr := range req.MeterReadings {
		usage := mr.After - mr.Before
		if usage < 0 {
			usage = 0
		}
		out = append(out, models.MeterSnapshot{
			OwnerID:     ownerID,
			ApartmentID: apartmentID,
			RoomID:      roomID,
			ItemID:      mr.ItemID,
			Year:        req.Year,
			Month:       req.Month,
			Before:      mr.Before,
			After:       mr.After,
			Usage:       usage,
		})
	}
	return out
}

// resolveBillPenaltyTerms returns the effective due-date / penalty
// settings for a bill, using the bill's own snapshot when present
// and falling back to the apartment when the snapshot looks empty
// (legacy bills predating the feature).
//
// Detection rule: "snapshot looks empty" = both PenaltyPerDay==0 AND
// PenaltyEnabled==false. That collides only with "owner explicitly
// set per-day=0 AND disabled" which is functionally identical to
// "no penalty at all" — same behavior either way, so the collision
// is harmless. Same for DueDate=="" → compute from apartment's DueDay.
//
// Why a fallback at all? The snapshot was added mid-flight. Bills
// that pre-date it would otherwise show no overdue indicator
// forever, the auto-reminder worker would skip them, and admins
// couldn't waive a fine that doesn't exist on paper. The fallback
// lets historical data behave consistently without a database
// backfill.
func resolveBillPenaltyTerms(b *models.Bill, apt *models.Apartment) (dueDate string, perDay float64, enabled bool) {
	dueDate = b.DueDate
	perDay = b.PenaltyPerDay
	enabled = b.PenaltyEnabled
	if perDay == 0 && !enabled && apt != nil {
		perDay = apt.PenaltyPerDay
		enabled = apt.PenaltyEnabled
	}
	if dueDate == "" && apt != nil {
		dueDate = helpers.ComputeDueDate(b.Year, b.Month, apt.DueDay)
	}
	return
}

// annotateBillPenalty fills in the computed (non-persisted) penalty
// fields on a bill before it's serialized to the client. Safe to call
// with nil. Penalties only apply to PENDING bills — paid/void rows
// always report zero overdue so the frontend doesn't show a stale
// "9 days late, +900฿" badge on a bill the tenant has already settled.
// Also fills in Residual so the frontend can render "ค้างชำระ X บาท"
// for bills in partial-pay state without re-doing the math.
//
// Use annotateBillPenaltyWithApt when the apartment is available to
// also handle legacy bills missing the snapshot.
func annotateBillPenalty(b *models.Bill) {
	annotateBillPenaltyWithApt(b, nil)
}

// annotateBillPenaltyWithApt is the apartment-aware variant. Passes
// `apt` through to resolveBillPenaltyTerms so legacy bills inherit
// current apartment settings instead of computing zero.
func annotateBillPenaltyWithApt(b *models.Bill, apt *models.Apartment) {
	if b == nil {
		return
	}
	if b.Status != models.BillStatusPending {
		b.PenaltyAmount = 0
		b.DaysOverdue = 0
		b.Residual = 0
		return
	}
	dueDate, perDay, enabled := resolveBillPenaltyTerms(b, apt)
	days, amount := helpers.ComputePenalty(dueDate, perDay, enabled, time.Now())
	b.DaysOverdue = days
	b.PenaltyAmount = amount
	// Backfill the response fields so the frontend's renderDueDateCell
	// (which expects b.dueDate / b.penaltyPerDay to be populated) gets
	// useful values for legacy bills too. These are response-only
	// mutations — never persisted because we're operating on the
	// in-memory slice the controller's about to JSON-encode.
	if b.DueDate == "" {
		b.DueDate = dueDate
	}
	if b.PenaltyPerDay == 0 {
		b.PenaltyPerDay = perDay
	}
	if !b.PenaltyEnabled {
		b.PenaltyEnabled = enabled
	}
	expected := b.ExpectedTotal
	if expected == 0 {
		expected = b.GrandTotal + amount
	}
	residual := expected - b.PaidAmount
	if residual < 0 {
		residual = 0
	}
	b.Residual = residual
}

// annotateBillsPenalty applies annotateBillPenalty to every bill in a
// slice. Tiny convenience for the list handlers.
func annotateBillsPenalty(bills []models.Bill) {
	for i := range bills {
		annotateBillPenalty(&bills[i])
	}
}

// billFinanceDescription is the human-readable description copied onto
// the FinanceEntry row that mirrors a bill. Used by both the create and
// regenerate paths so the description stays in sync if the room number
// or month label is ever displayed differently.
func billFinanceDescription(roomNumber string, month, year int) string {
	thaiMonths := []string{
		"", "ม.ค.", "ก.พ.", "มี.ค.", "เม.ย.", "พ.ค.", "มิ.ย.",
		"ก.ค.", "ส.ค.", "ก.ย.", "ต.ค.", "พ.ย.", "ธ.ค.",
	}
	monthLabel := ""
	if month >= 1 && month <= 12 {
		monthLabel = thaiMonths[month]
	}
	return fmt.Sprintf("บิลห้อง %s %s %d", roomNumber, monthLabel, year)
}

package controllers

import (
	"context"
	"errors"
	"fmt"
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
	Bills         *repositories.BillRepository
	Meters        *repositories.MeterReadingRepository
	Templates     *repositories.BillTemplateRepository
	Finance       *repositories.FinanceRepository
	Apartments    *repositories.ApartmentRepository
	Rooms         *repositories.RoomRepository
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

	// Try to get exact readings for the requested month first
	currentReadings, err := c.Meters.GetReadingsByPeriod(ctx, ownerID, apartmentID, roomID, year, month)
	if err == nil && len(currentReadings) > 0 {
		for _, rd := range currentReadings {
			after := rd.After
			result = append(result, AutoFill{
				ItemID: rd.ItemID,
				Before: rd.Before,
				After:  &after,
			})
		}
	} else {
		// Fallback: auto-fill from previous month
		readings, err := c.Meters.GetPreviousReadings(ctx, ownerID, apartmentID, roomID, year, month)
		if err != nil {
			helpers.WriteError(w, http.StatusInternalServerError, "โหลดค่ามิเตอร์ไม่สำเร็จ", "load_failed")
			return
		}
		for _, rd := range readings {
			result = append(result, AutoFill{
				ItemID: rd.ItemID,
				Before: rd.After, // last month's "after" → this month's "before"
			})
		}
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{"readings": result})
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

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	// 1. Fetch room details.
	room, err := c.Rooms.GetOwned(ctx, ownerID, roomOID)
	if err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบห้องนี้", "room_not_found")
		return
	}

	// 2. Check for duplicate bill (same room + period, non-void).
	existing, err := c.Bills.GetByRoomAndMonth(ctx, ownerID, roomOID, req.Year, req.Month)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบบิลซ้ำไม่สำเร็จ", "dup_check_failed")
		return
	}
	if existing != nil {
		helpers.WriteError(w, http.StatusConflict,
			fmt.Sprintf("ห้อง %s มีบิลเดือน %d/%d อยู่แล้ว (เลขบิล %s)", room.Number, req.Month, req.Year, existing.BillNumber),
			"duplicate_bill")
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

	// 5. Build bill document.
	billDate := strings.TrimSpace(req.BillDate)
	if billDate == "" {
		billDate = time.Now().Format("2006-01-02")
	}
	billNumber := room.Number + "-" + billDate

	bill := &models.Bill{
		OwnerID:     ownerID,
		ApartmentID: apartmentID,
		RoomID:      roomOID,
		RoomNumber:  room.Number,
		TenantName:  room.TenantName,
		Year:        req.Year,
		Month:       req.Month,
		BillDate:    billDate,
		BillNumber:  billNumber,
		Lines:       lines,
		GrandTotal:  grandTotal,
		Status:      models.BillStatusPending,
		TemplateSnapshot: models.BillTemplateSnapshot{
			Title:             tpl.Title,
			BusinessName:      tpl.BusinessName,
			Address:           tpl.Address,
			ContactLine:       tpl.ContactLine,
			LogoDataURL:       tpl.LogoDataURL,
			LogoSize:          tpl.LogoSize,
			BankAccountName:   tpl.BankAccountName,
			BankAccountNumber: tpl.BankAccountNumber,
			BankName:          tpl.BankName,
			DueNotice:         tpl.DueNotice,
			LateFeeNotice:     tpl.LateFeeNotice,
			QrDataURL:         tpl.QrDataURL,
			QrCaption:         tpl.QrCaption,
		},
	}

	// 6. Save bill.
	if err := c.Bills.Create(ctx, bill); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "บันทึกบิลไม่สำเร็จ", "bill_create_failed")
		return
	}

	// 7. Save meter readings.
	meterSnapshots := make([]models.MeterSnapshot, 0, len(req.MeterReadings))
	for _, mr := range req.MeterReadings {
		usage := mr.After - mr.Before
		if usage < 0 {
			usage = 0
		}
		meterSnapshots = append(meterSnapshots, models.MeterSnapshot{
			OwnerID:     ownerID,
			ApartmentID: apartmentID,
			RoomID:      roomOID,
			ItemID:      mr.ItemID,
			Year:        req.Year,
			Month:       req.Month,
			Before:      mr.Before,
			After:       mr.After,
			Usage:       usage,
		})
	}
	if err := c.Meters.UpsertBatch(ctx, meterSnapshots); err != nil {
		// Bill was already saved; log the error but don't fail the whole request.
		// The meters can be corrected later.
		_ = err // TODO: structured logging
	}

	// 8. Create finance entry (income, pending).
	amountTHB := int64(math.Round(grandTotal))
	thaiMonths := []string{
		"", "ม.ค.", "ก.พ.", "มี.ค.", "เม.ย.", "พ.ค.", "มิ.ย.",
		"ก.ค.", "ส.ค.", "ก.ย.", "ต.ค.", "พ.ย.", "ธ.ค.",
	}
	monthLabel := ""
	if req.Month >= 1 && req.Month <= 12 {
		monthLabel = thaiMonths[req.Month]
	}
	financeDesc := fmt.Sprintf("บิลห้อง %s %s %d", room.Number, monthLabel, req.Year)

	finEntry := &models.FinanceEntry{
		OwnerID:     ownerID,
		ApartmentID: apartmentID,
		Type:        models.FinanceTypeIncome,
		Status:      models.FinanceStatusPending,
		Category:    "bill",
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

	helpers.WriteJSON(w, http.StatusCreated, map[string]any{
		"bill":           bill,
		"financeEntryId": finEntry.ID,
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
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"bills": bills})
}

// ─── GET /bills/{id} ────────────────────────────────────────────────────────
func (c *BillController) Get(w http.ResponseWriter, r *http.Request) {
	ownerID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสบิลไม่ถูกต้อง", "invalid_id")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	bill, err := c.Bills.GetByID(ctx, ownerID, id)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดบิลไม่สำเร็จ", "load_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"bill": bill})
}

// ─── PATCH /bills/{id}/status ───────────────────────────────────────────────
// Updates the bill status and syncs the linked finance entry.
func (c *BillController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	ownerID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสบิลไม่ถูกต้อง", "invalid_id")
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
		_, _ = c.Finance.UpdateOwned(ctx, ownerID, *updated.FinanceEntryID, bson.M{
			"status": finStatus,
		})
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{"bill": updated})
}

func (c *BillController) resolveApartment(
	w http.ResponseWriter, r *http.Request,
) (bson.ObjectID, bson.ObjectID, bool) {
	ownerID, err := helpers.CurrentUserID(r.Context())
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
	if _, err := c.Apartments.GetOwned(ctx, ownerID, apartmentID); err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่ใช่เจ้าของ", "not_found")
		return bson.ObjectID{}, bson.ObjectID{}, false
	}
	return ownerID, apartmentID, true
}

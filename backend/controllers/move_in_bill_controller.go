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

// MoveInBillController owns both the per-apartment move-in template and the
// actual move-in bill records. Issuing a move-in bill is the action that
// converts a reservation into a real tenancy: it credits the prior deposit
// in the deduction section, flips the reservation to "converted", and stamps
// MoveInAt + TenantName on the room.
type MoveInBillController struct {
	Templates    *repositories.MoveInTemplateRepository
	Profiles     *repositories.ApartmentProfileRepository
	Bills        *repositories.MoveInBillRepository
	Reservations *repositories.ReservationRepository
	Meters       *repositories.MeterReadingRepository
	Finance      *repositories.FinanceRepository
	Apartments   *repositories.ApartmentRepository
	Rooms        *repositories.RoomRepository
	// Authz is the multi-user chokepoint. When set, resolveApartment +
	// resolveMoveInBillAccess allow Owner / CoOwner / Manager access.
	// When nil it falls back to legacy owner-only. Wired from main.go
	// after construction.
	Authz *helpers.ApartmentAuthz
	// CodeSMS (optional) texts the room's 6-digit LINE link code to the new
	// tenant when a move-in bill stamps them onto the room. nil = no SMS.
	CodeSMS *LineCodeSMS
	// LineUsers + LinkCodes (optional) power the tenant-turnover sweep when
	// a move-in bill lands on a previously-occupied room: the OLD tenant's
	// LINE binding is unlinked and their code wiped, exactly like the sweep
	// in RoomController.Update. nil = skip (old tenant would stay linked).
	LineUsers *repositories.ApartmentLineUserRepository
	LinkCodes *repositories.RoomLineLinkCodeRepository
	// BillAssets dedups the template logo out of each snapshot (see
	// BillController.BillAssets). Wired from main.go; nil keeps logos inline.
	BillAssets *repositories.BillAssetRepository
}

func NewMoveInBillController(
	templates *repositories.MoveInTemplateRepository,
	bills *repositories.MoveInBillRepository,
	reservations *repositories.ReservationRepository,
	meters *repositories.MeterReadingRepository,
	finance *repositories.FinanceRepository,
	apartments *repositories.ApartmentRepository,
	rooms *repositories.RoomRepository,
) *MoveInBillController {
	return &MoveInBillController{
		Templates:    templates,
		Bills:        bills,
		Reservations: reservations,
		Meters:       meters,
		Finance:      finance,
		Apartments:   apartments,
		Rooms:        rooms,
	}
}

// ─── GET /apartments/{apartmentId}/move-in-template ─────────────────────────

func (c *MoveInBillController) GetTemplate(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	tpl, err := c.Templates.GetByApartment(ctx, ownerID, apartmentID)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteJSON(w, http.StatusOK, map[string]any{"template": nil})
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError,
			"โหลดเทมเพลตบิลแรกเข้าไม่สำเร็จ", "load_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"template": tpl})
}

// ─── PUT /apartments/{apartmentId}/move-in-template ─────────────────────────

func (c *MoveInBillController) UpsertTemplate(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}

	var req models.UpsertMoveInTemplateRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}

	tpl, errMsg, errCode := buildMoveInTemplateFromUpsert(req)
	if errMsg != "" {
		helpers.WriteError(w, http.StatusBadRequest, errMsg, errCode)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	stored, err := c.Templates.Upsert(ctx, ownerID, apartmentID, tpl)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError,
			"บันทึกเทมเพลตบิลแรกเข้าไม่สำเร็จ", "save_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"template": stored})
}

func buildMoveInTemplateFromUpsert(req models.UpsertMoveInTemplateRequest) (*models.MoveInTemplate, string, string) {
	if len(req.LogoDataURL) > maxDataURLBytes {
		return nil, "ไฟล์โลโก้มีขนาดใหญ่เกินไป", "logo_too_large"
	}
	if len(req.QrDataURL) > maxDataURLBytes {
		return nil, "ไฟล์ QR Code มีขนาดใหญ่เกินไป", "qr_too_large"
	}
	if len(req.Items) > maxBillItems {
		return nil, "รายการมากเกินไป", "too_many_items"
	}
	if len(req.DeductionItems) > maxBillItems {
		return nil, "รายการหักมากเกินไป", "too_many_deduction_items"
	}

	cleaned, errMsg, errCode := cleanBillItems(req.Items)
	if errMsg != "" {
		return nil, errMsg, errCode
	}
	cleanedDeductions, errMsg, errCode := cleanBillItems(req.DeductionItems)
	if errMsg != "" {
		return nil, errMsg, errCode
	}

	return &models.MoveInTemplate{
		Title:             strings.TrimSpace(req.Title),
		BusinessName:      strings.TrimSpace(req.BusinessName),
		Address:           strings.TrimSpace(req.Address),
		ContactLine:       strings.TrimSpace(req.ContactLine),
		LogoDataURL:       req.LogoDataURL,
		LogoSize:          req.LogoSize,
		BankAccountName:   strings.TrimSpace(req.BankAccountName),
		BankAccountNumber: strings.TrimSpace(req.BankAccountNumber),
		BankName:          strings.TrimSpace(req.BankName),
		QrDataURL:         req.QrDataURL,
		QrCaption:         strings.TrimSpace(req.QrCaption),
		Notice:            strings.TrimSpace(req.Notice),
		Items:             cleaned,
		DeductionItems:    cleanedDeductions,
	}, "", ""
}

// cleanBillItems sanitises a slice of BillItem (used by both items and
// deductionItems).
func cleanBillItems(raw []models.BillItem) ([]models.BillItem, string, string) {
	out := make([]models.BillItem, 0, len(raw))
	for _, it := range raw {
		label := strings.TrimSpace(it.Label)
		if label == "" {
			return nil, "กรุณากรอกชื่อรายการ", "invalid_item_label"
		}
		if it.UnitPrice < 0 {
			return nil, "ราคาต่อหน่วยต้องไม่ติดลบ", "invalid_unit_price"
		}
		if it.DefaultQty < 0 {
			return nil, "จำนวนต้องไม่ติดลบ", "invalid_default_qty"
		}
		if it.MinCharge != nil && *it.MinCharge < 0 {
			return nil, "ขั้นต่ำต้องไม่ติดลบ", "invalid_min_charge"
		}
		id := strings.TrimSpace(it.ID)
		if id == "" {
			id = "item_" + bson.NewObjectID().Hex()[:8]
		}
		out = append(out, models.BillItem{
			ID:         id,
			Label:      label,
			HasMeter:   it.HasMeter,
			UnitPrice:  it.UnitPrice,
			DefaultQty: it.DefaultQty,
			MinCharge:  it.MinCharge,
		})
	}
	return out, "", ""
}

// ─── POST /apartments/{apartmentId}/move-in-bills ───────────────────────────

func (c *MoveInBillController) Create(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}

	var req models.CreateMoveInBillRequest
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

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	// 1. Room must exist + belong to apartment.
	room, err := c.Rooms.GetOwned(ctx, ownerID, roomOID)
	if err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบห้องนี้", "room_not_found")
		return
	}
	if room.ApartmentID != apartmentID {
		helpers.WriteError(w, http.StatusBadRequest, "ห้องไม่ได้อยู่ในหอพักนี้", "room_apartment_mismatch")
		return
	}

	// 2. Load template.
	tpl, err := c.Templates.GetByApartment(ctx, ownerID, apartmentID)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusNotFound,
			"ยังไม่มีเทมเพลตบิลแรกเข้า กรุณาสร้างเทมเพลตก่อน", "no_template")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError,
			"โหลดเทมเพลตบิลแรกเข้าไม่สำเร็จ", "load_template_failed")
		return
	}
	if c.Profiles != nil {
		tpl.MergeProfile(c.Profiles.GetOrEmpty(ctx, ownerID, apartmentID))
	}

	// 3. Optional reservation linkage.
	var reservation *models.Reservation
	if strings.TrimSpace(req.ReservationID) != "" {
		resOID, err := bson.ObjectIDFromHex(req.ReservationID)
		if err != nil {
			helpers.WriteError(w, http.StatusBadRequest, "reservationId ไม่ถูกต้อง", "invalid_reservation_id")
			return
		}
		reservation, err = c.Reservations.GetByID(ctx, ownerID, resOID)
		if err != nil {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบใบจองที่อ้างอิง", "reservation_not_found")
			return
		}
		if reservation.RoomID != roomOID {
			helpers.WriteError(w, http.StatusBadRequest, "ใบจองนี้ไม่ใช่ของห้องนี้", "reservation_room_mismatch")
			return
		}
		if reservation.Status != models.ReservationStatusPending {
			helpers.WriteError(w, http.StatusBadRequest, "ใบจองนี้ไม่ได้อยู่ในสถานะใช้งาน", "reservation_not_pending")
			return
		}
	}

	// 4. Calculate main lines (same algorithm as monthly bill).
	meterMap := make(map[string]models.MeterReading, len(req.MeterReadings))
	for _, mr := range req.MeterReadings {
		meterMap[mr.ItemID] = mr
	}
	overrideMap := make(map[string]models.ItemOverride, len(req.ItemOverrides))
	for _, ov := range req.ItemOverrides {
		overrideMap[ov.ItemID] = ov
	}

	var subtotal float64
	lines := make([]models.GeneratedBillLine, 0, len(tpl.Items))
	for _, item := range tpl.Items {
		line := models.GeneratedBillLine{
			ItemID:    item.ID,
			Label:     item.Label,
			HasMeter:  item.HasMeter,
			UnitPrice: item.UnitPrice,
			Qty:       item.DefaultQty,
		}
		if item.ID == "rent" && room.RoomPrice != nil {
			line.UnitPrice = float64(*room.RoomPrice)
		}
		if mr, ok := meterMap[item.ID]; ok && item.HasMeter {
			line.Before = mr.Before
			line.After = mr.After
			line.Qty = mr.After - mr.Before
			if line.Qty < 0 {
				line.Qty = 0
			}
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

	// 5. Build deduction lines: template defaults, overridden by the request's
	// rows, plus the reservation credit and true custom rows.
	deductionLines := buildMoveInDeductionLines(tpl.DeductionItems, reservation, req.ExtraDeductions)
	var deductionTotal float64
	for _, d := range deductionLines {
		deductionTotal += d.Amount
	}

	grandTotal := subtotal - deductionTotal
	if grandTotal < 0 {
		grandTotal = 0
	}

	// 6. Build move-in bill document.
	billDate := strings.TrimSpace(req.BillDate)
	if billDate == "" {
		billDate = time.Now().Format("2006-01-02")
	}
	billNumber := "MI-" + room.Number + "-" + billDate
	tenantName := strings.TrimSpace(req.TenantName)
	if tenantName == "" {
		// Fall back to room's existing tenant name (or prospect from reservation).
		if reservation != nil {
			tenantName = reservation.ProspectName
		} else {
			tenantName = room.TenantName
		}
	}

	// Dedup the logo out of the snapshot (best-effort; see BillController).
	miLogoURL, miLogoAssetID := tpl.LogoDataURL, ""
	if c.BillAssets != nil {
		if h, err := c.BillAssets.Put(ctx, tpl.LogoDataURL); err == nil && h != "" {
			miLogoURL, miLogoAssetID = "", h
		}
	}

	bill := &models.MoveInBill{
		OwnerID:         ownerID,
		CreatedByUserID: requesterID(r),
		ApartmentID:     apartmentID,
		RoomID:          roomOID,
		RoomNumber:      room.Number,
		TenantName:      tenantName,
		BillDate:        billDate,
		BillNumber:      billNumber,
		MoveInDate:      strings.TrimSpace(req.MoveInDate),
		Lines:           lines,
		DeductionLines:  deductionLines,
		Subtotal:        subtotal,
		DeductionTotal:  deductionTotal,
		GrandTotal:      grandTotal,
		Status:          models.BillStatusPending,
		TemplateSnapshot: models.MoveInBillTemplateSnapshot{
			Title:             tpl.Title,
			BusinessName:      tpl.BusinessName,
			Address:           tpl.Address,
			ContactLine:       tpl.ContactLine,
			LogoDataURL:       miLogoURL,
			LogoAssetID:       miLogoAssetID,
			LogoSize:          tpl.LogoSize,
			BankAccountName:   tpl.BankAccountName,
			BankAccountNumber: tpl.BankAccountNumber,
			BankName:          tpl.BankName,
			QrDataURL:         tpl.QrDataURL,
			QrCaption:         tpl.QrCaption,
			Notice:            tpl.Notice,
		},
	}
	if reservation != nil {
		bill.ReservationID = &reservation.ID
	}

	if err := c.Bills.Create(ctx, bill); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "บันทึกบิลแรกเข้าไม่สำเร็จ", "create_failed")
		return
	}

	// 7. Persist meter readings (so next monthly bill can auto-fill the "before").
	year := time.Now().Year()
	month := int(time.Now().Month())
	if md := strings.TrimSpace(req.MoveInDate); md != "" {
		if t, err := time.Parse("2006-01-02", md); err == nil {
			year = t.Year()
			month = int(t.Month())
		}
	}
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
			Year:        year,
			Month:       month,
			Before:      mr.Before,
			After:       mr.After,
			Usage:       usage,
		})
	}
	if err := c.Meters.UpsertBatch(ctx, meterSnapshots); err != nil {
		_ = err
	}

	// 8. Create finance entry for net grand total (income, pending).
	if grandTotal > 0 {
		finEntry := &models.FinanceEntry{
			OwnerID:         ownerID,
			CreatedByUserID: requesterID(r),
			ApartmentID:     apartmentID,
			Type:            models.FinanceTypeIncome,
			Status:          models.FinanceStatusPending,
			Category:        "ค่าแรกเข้า",
			Description:     fmt.Sprintf("บิลแรกเข้า ห้อง %s (%s)", room.Number, tenantName),
			RoomID:          &roomOID,
			Amount:          int64(math.Round(grandTotal)),
			Year:            year,
			Month:           month,
			OccurredAt:      time.Now().UTC(),
		}
		if err := c.Finance.Create(ctx, finEntry); err == nil && !finEntry.ID.IsZero() {
			_ = c.Bills.SetFinanceEntryID(ctx, bill.ID, finEntry.ID)
			bill.FinanceEntryID = &finEntry.ID
		}
	}

	// 9. Convert reservation if linked.
	if reservation != nil {
		_ = c.Reservations.SetMoveInBillID(ctx, reservation.ID, bill.ID)
	}

	// 10. Stamp tenant info on the room (vacant → occupied).
	roomSet := bson.M{
		"tenant_name": tenantName,
	}
	if phone := strings.TrimSpace(req.TenantPhone); phone != "" {
		roomSet["tenant_phone"] = phone
	}
	// Present-but-blank clears, absent leaves alone: the modal prefills these
	// from the room and always sends them, so whatever the owner left in the
	// form is the new tenancy's truth — while a client that omits the fields
	// entirely (old cached bundle, script) must not wipe the stored contact.
	if req.EmergencyName != nil {
		roomSet["emergency_name"] = strings.TrimSpace(*req.EmergencyName)
	}
	if req.EmergencyPhone != nil {
		roomSet["emergency_phone"] = strings.TrimSpace(*req.EmergencyPhone)
	}
	if md := strings.TrimSpace(req.MoveInDate); md != "" {
		if t, err := time.Parse("2006-01-02", md); err == nil {
			roomSet["move_in_at"] = t
		}
	}
	// The bill's deposit/keycard lines are what the owner actually collected —
	// record them on the room too (มัดจำ + คีย์การ์ด in the room info), so the
	// eventual move-out settlement prefills the right amounts. Matched by the
	// default template's canonical ids first, label heuristics as fallback for
	// customised templates. Only positive values stamp (a 0-amount line means
	// "not collected", which must not wipe anything).
	for _, ln := range lines {
		switch {
		case isDepositBillLine(ln):
			if ln.Amount > 0 {
				roomSet["deposit"] = int64(math.Round(ln.Amount))
			}
		case isKeyCardBillLine(ln):
			if ln.Qty > 0 {
				roomSet["key_cards"] = int(math.Round(ln.Qty))
			}
		}
	}
	_, _ = c.Rooms.UpdateOwned(ctx, ownerID, roomOID, roomSet, nil)
	// The room just went vacant → occupied, so the apartment's denormalized
	// occupancy counters are now stale. Without this the apartment card keeps
	// showing the room as available: an apartment whose rooms were all filled
	// via move-in still read "0/63 (0%)".
	syncApartmentRoomCounts(ctx, c.Rooms, c.Apartments, ownerID, apartmentID)

	// A move-in over a previously-occupied room = tenant turnover: unlink the
	// OLD tenant's LINE binding and wipe their code BEFORE texting the new
	// tenant, so the SMS below always carries a freshly-minted code and the
	// old tenant stops receiving this room's bills immediately.
	newPhone := strings.TrimSpace(req.TenantPhone)
	oldName := strings.TrimSpace(room.TenantName)
	oldPhone := strings.TrimSpace(room.TenantPhone)
	if tenantTurnover(oldName, oldPhone, &tenantName, &req.TenantPhone) {
		sweepRoomLineBindings(ctx, c.LineUsers, c.LinkCodes,
			ownerID, apartmentID, roomOID, oldName, tenantName)
	}

	// New tenant with a phone → text them the room's LINE link code. Skipped
	// when the room already had this exact phone (the room-save path texted
	// them, or the owner is re-issuing the bill) so nobody gets double SMS.
	if newPhone != "" && newPhone != oldPhone {
		c.CodeSMS.Dispatch(ownerID, apartmentID, roomOID, room.Number, newPhone)
	}

	// Re-attach the deduped logo to the response (persisted snapshot keeps only
	// LogoAssetID) so the move-in bill prints with its logo without a reload.
	bill.TemplateSnapshot.LogoDataURL = tpl.LogoDataURL
	helpers.WriteJSON(w, http.StatusCreated, map[string]any{"bill": bill})
}

// ─── GET /apartments/{apartmentId}/move-in-bills ────────────────────────────

func (c *MoveInBillController) List(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	bills, err := c.Bills.ListByApartment(ctx, ownerID, apartmentID)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดรายการบิลแรกเข้าไม่สำเร็จ", "list_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"bills": bills})
}

// ─── PATCH /move-in-bills/{id}/status ───────────────────────────────────────

func (c *MoveInBillController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสบิลไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, _, ok := c.resolveMoveInBillAccess(w, r, id)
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

	if updated.FinanceEntryID != nil {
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

// buildMoveInDeductionLines merges the หัก section of a move-in bill.
//
// The REQUEST is authoritative for template rows: the modal seeds its
// deduction rows from the template and sends them back (edited or not) with
// the template item's id, so a request row with a matching id REPLACES the
// template default — amount 0 means the owner removed the line. Template
// items the request doesn't mention keep their defaults (older callers).
//
// Historical bug this replaces: template defaults were always added AND the
// request rows appended on top — so zeroing a 1000฿ default resurrected it,
// and leaving it untouched double-charged it (1000 + 1000).
func buildMoveInDeductionLines(
	tplItems []models.BillItem,
	reservation *models.Reservation,
	extras []models.DeductionLine,
) []models.DeductionLine {
	byID := make(map[string]models.DeductionLine, len(extras))
	for _, d := range extras {
		if id := strings.TrimSpace(d.ItemID); id != "" {
			byID[id] = d
		}
	}

	out := make([]models.DeductionLine, 0)
	tplIDs := make(map[string]bool, len(tplItems))
	for _, item := range tplItems {
		tplIDs[item.ID] = true
		if r, ok := byID[item.ID]; ok {
			// Request override — including "set to 0" (line removed).
			if r.Amount <= 0 {
				continue
			}
			label := strings.TrimSpace(r.Label)
			if label == "" {
				label = item.Label
			}
			out = append(out, models.DeductionLine{ItemID: item.ID, Label: label, Amount: r.Amount})
			continue
		}
		amount := item.UnitPrice * item.DefaultQty
		if item.MinCharge != nil && amount < *item.MinCharge {
			amount = *item.MinCharge
		}
		// Skip zero-amount template defaults — they're placeholders.
		if amount == 0 {
			continue
		}
		out = append(out, models.DeductionLine{ItemID: item.ID, Label: item.Label, Amount: amount})
	}

	if reservation != nil && reservation.Total > 0 {
		out = append(out, models.DeductionLine{
			ItemID: "reservation_" + reservation.ID.Hex(),
			Label:  "ค่าจองห้อง (ใบจอง " + reservation.ReservationNumber + ")",
			Amount: reservation.Total,
		})
	}

	// True custom rows — anything not keyed to a template item.
	for _, d := range extras {
		id := strings.TrimSpace(d.ItemID)
		if id != "" && tplIDs[id] {
			continue // already folded in as an override above
		}
		label := strings.TrimSpace(d.Label)
		if label == "" || d.Amount <= 0 {
			continue
		}
		if id == "" {
			id = "extra_" + bson.NewObjectID().Hex()[:8]
		}
		out = append(out, models.DeductionLine{ItemID: id, Label: label, Amount: d.Amount})
	}
	return out
}

// isDepositBillLine identifies the room-deposit line of a move-in bill: the
// default template's canonical "deposit" item, or a custom item whose label
// reads as a deposit — but NOT a key/keycard deposit (that feeds key_cards,
// not the room deposit) and not the reservation-fee credit.
func isDepositBillLine(ln models.GeneratedBillLine) bool {
	if ln.ItemID == "deposit" {
		return true
	}
	label := ln.Label
	if strings.Contains(label, "กุญแจ") || strings.Contains(label, "คีย์การ์ด") ||
		strings.Contains(label, "จอง") {
		return false
	}
	return strings.Contains(label, "เงินประกัน") || strings.Contains(label, "มัดจำ")
}

// isKeyCardBillLine identifies the keycard line; its qty is the number of
// cards handed to the tenant.
func isKeyCardBillLine(ln models.GeneratedBillLine) bool {
	return ln.ItemID == "keycard" ||
		strings.Contains(ln.Label, "คีย์การ์ด") || strings.Contains(ln.Label, "กุญแจ")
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
func (c *MoveInBillController) resolveApartment(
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

// resolveMoveInBillAccess is the chokepoint for move-in-bill endpoints
// that take /move-in-bills/{id} (no apartmentId in the path). It:
//
//  1. Loads the bill unscoped to discover its apartment_id
//  2. Runs the apartment chokepoint authz against (requester, apartment_id)
//  3. Returns (apartmentOwnerID, bill, true) on success
//
// Like resolveApartment, the returned ownerID is the APARTMENT'S
// principal user — so downstream owner-scoped repo calls work for
// members too. Returns false (and writes the response) on auth fail.
func (c *MoveInBillController) resolveMoveInBillAccess(
	w http.ResponseWriter, r *http.Request, billID bson.ObjectID,
) (bson.ObjectID, *models.MoveInBill, bool) {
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
			log.Printf("authz error move_in_bill=%s apartment=%s requester=%s: %v",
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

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

const maxReservationItems = 20

// ReservationController owns both the per-apartment reservation template and
// the actual reservation records (issued deposit receipts).
type ReservationController struct {
	Templates    *repositories.ReservationTemplateRepository
	Profiles     *repositories.ApartmentProfileRepository
	Reservations *repositories.ReservationRepository
	Finance      *repositories.FinanceRepository
	Apartments   *repositories.ApartmentRepository
	Rooms        *repositories.RoomRepository
	// Authz is the multi-user chokepoint. When set, resolveApartment /
	// resolveReservationAccess allow Owner / CoOwner / Manager access.
	// When nil it falls back to legacy owner-only semantics. Wired from
	// main.go after construction.
	Authz *helpers.ApartmentAuthz
	// BillAssets dedups the template logo out of each snapshot (see
	// BillController.BillAssets). Wired from main.go; nil keeps logos inline.
	BillAssets *repositories.BillAssetRepository
}

func NewReservationController(
	templates *repositories.ReservationTemplateRepository,
	reservations *repositories.ReservationRepository,
	finance *repositories.FinanceRepository,
	apartments *repositories.ApartmentRepository,
	rooms *repositories.RoomRepository,
) *ReservationController {
	return &ReservationController{
		Templates:    templates,
		Reservations: reservations,
		Finance:      finance,
		Apartments:   apartments,
		Rooms:        rooms,
	}
}

// ─── GET /apartments/{apartmentId}/reservation-template ─────────────────────

func (c *ReservationController) GetTemplate(w http.ResponseWriter, r *http.Request) {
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
			"โหลดเทมเพลตใบจองไม่สำเร็จ", "load_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"template": tpl})
}

// ─── PUT /apartments/{apartmentId}/reservation-template ─────────────────────

func (c *ReservationController) UpsertTemplate(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}

	var req models.UpsertReservationTemplateRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}

	tpl, errMsg, errCode := buildReservationTemplateFromUpsert(req)
	if errMsg != "" {
		helpers.WriteError(w, http.StatusBadRequest, errMsg, errCode)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	stored, err := c.Templates.Upsert(ctx, ownerID, apartmentID, tpl)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError,
			"บันทึกเทมเพลตใบจองไม่สำเร็จ", "save_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"template": stored})
}

func buildReservationTemplateFromUpsert(req models.UpsertReservationTemplateRequest) (*models.ReservationTemplate, string, string) {
	if len(req.LogoDataURL) > maxDataURLBytes {
		return nil, "ไฟล์โลโก้มีขนาดใหญ่เกินไป", "logo_too_large"
	}
	if len(req.QrDataURL) > maxDataURLBytes {
		return nil, "ไฟล์ QR Code มีขนาดใหญ่เกินไป", "qr_too_large"
	}
	if len(req.Items) > maxReservationItems {
		return nil, "รายการมากเกินไป", "too_many_items"
	}

	items := make([]models.ReservationItem, 0, len(req.Items))
	for _, raw := range req.Items {
		label := strings.TrimSpace(raw.Label)
		if label == "" {
			return nil, "กรุณากรอกชื่อรายการ", "invalid_item_label"
		}
		if raw.UnitPrice < 0 {
			return nil, "ราคาต่อหน่วยต้องไม่ติดลบ", "invalid_unit_price"
		}
		if raw.DefaultQty < 0 {
			return nil, "จำนวนต้องไม่ติดลบ", "invalid_default_qty"
		}
		id := strings.TrimSpace(raw.ID)
		if id == "" {
			id = "item_" + bson.NewObjectID().Hex()[:8]
		}
		items = append(items, models.ReservationItem{
			ID:         id,
			Label:      label,
			UnitPrice:  raw.UnitPrice,
			DefaultQty: raw.DefaultQty,
		})
	}

	return &models.ReservationTemplate{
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
		Items:             items,
	}, "", ""
}

// ─── POST /apartments/{apartmentId}/reservations ────────────────────────────

func (c *ReservationController) Create(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}

	var req models.CreateReservationRequest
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
	if strings.TrimSpace(req.ProspectName) == "" {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณาระบุชื่อผู้จอง", "missing_prospect_name")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	// 1. Room must exist + belong to this apartment.
	room, err := c.Rooms.GetOwned(ctx, ownerID, roomOID)
	if err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบห้องนี้", "room_not_found")
		return
	}
	if room.ApartmentID != apartmentID {
		helpers.WriteError(w, http.StatusBadRequest, "ห้องไม่ได้อยู่ในหอพักนี้", "room_apartment_mismatch")
		return
	}

	// 2. Reject if room already has an active reservation.
	if active, _ := c.Reservations.GetActiveByRoom(ctx, ownerID, roomOID); active != nil {
		helpers.WriteError(w, http.StatusConflict,
			fmt.Sprintf("ห้อง %s มีการจองค้างอยู่แล้ว", room.Number),
			"room_already_reserved")
		return
	}

	// 3. Load template.
	tpl, err := c.Templates.GetByApartment(ctx, ownerID, apartmentID)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusNotFound,
			"ยังไม่มีเทมเพลตใบจอง กรุณาสร้างเทมเพลตก่อน", "no_template")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError,
			"โหลดเทมเพลตใบจองไม่สำเร็จ", "load_template_failed")
		return
	}
	if c.Profiles != nil {
		tpl.MergeProfile(c.Profiles.GetOrEmpty(ctx, ownerID, apartmentID))
	}

	// 4. Build lines — caller can override per-reservation, otherwise use template defaults.
	var lines []models.ReservationLine
	if len(req.Items) > 0 {
		lines = make([]models.ReservationLine, 0, len(req.Items))
		for _, it := range req.Items {
			label := strings.TrimSpace(it.Label)
			if label == "" {
				continue
			}
			line := models.ReservationLine{
				ItemID:    strings.TrimSpace(it.ItemID),
				Label:     label,
				Qty:       it.Qty,
				UnitPrice: it.UnitPrice,
			}
			if line.ItemID == "" {
				line.ItemID = "item_" + bson.NewObjectID().Hex()[:8]
			}
			line.Amount = line.Qty * line.UnitPrice
			lines = append(lines, line)
		}
	} else {
		lines = make([]models.ReservationLine, 0, len(tpl.Items))
		for _, it := range tpl.Items {
			amount := it.UnitPrice * it.DefaultQty
			lines = append(lines, models.ReservationLine{
				ItemID:    it.ID,
				Label:     it.Label,
				Qty:       it.DefaultQty,
				UnitPrice: it.UnitPrice,
				Amount:    amount,
			})
		}
	}

	var total float64
	for _, ln := range lines {
		total += ln.Amount
	}

	resDate := strings.TrimSpace(req.ReservationDate)
	if resDate == "" {
		resDate = time.Now().Format("2006-01-02")
	}
	moveInDate := strings.TrimSpace(req.MoveInTargetDate)
	reservationNumber := "R-" + room.Number + "-" + resDate

	// Dedup the logo out of the snapshot (best-effort; see BillController).
	resLogoURL, resLogoAssetID := tpl.LogoDataURL, ""
	if c.BillAssets != nil {
		if h, err := c.BillAssets.Put(ctx, tpl.LogoDataURL); err == nil && h != "" {
			resLogoURL, resLogoAssetID = "", h
		}
	}

	reservation := &models.Reservation{
		OwnerID:           ownerID,
		CreatedByUserID:   requesterID(r),
		ApartmentID:       apartmentID,
		RoomID:            roomOID,
		RoomNumber:        room.Number,
		ProspectName:      strings.TrimSpace(req.ProspectName),
		ProspectPhone:     strings.TrimSpace(req.ProspectPhone),
		ReservationNumber: reservationNumber,
		ReservationDate:   resDate,
		MoveInTargetDate:  moveInDate,
		Lines:             lines,
		Total:             total,
		Status:            models.ReservationStatusPending,
		TemplateSnapshot: models.ReservationTemplateSnapshot{
			Title:             tpl.Title,
			BusinessName:      tpl.BusinessName,
			Address:           tpl.Address,
			ContactLine:       tpl.ContactLine,
			LogoDataURL:       resLogoURL,
			LogoAssetID:       resLogoAssetID,
			LogoSize:          tpl.LogoSize,
			BankAccountName:   tpl.BankAccountName,
			BankAccountNumber: tpl.BankAccountNumber,
			BankName:          tpl.BankName,
			QrDataURL:         tpl.QrDataURL,
			QrCaption:         tpl.QrCaption,
			Notice:            tpl.Notice,
		},
	}

	if err := c.Reservations.Create(ctx, reservation); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError,
			"บันทึกใบจองไม่สำเร็จ", "create_failed")
		return
	}

	// 5. Create finance entry (income, pending — owner marks paid later).
	now := time.Now().UTC()
	year := now.Year()
	month := int(now.Month())
	finEntry := &models.FinanceEntry{
		OwnerID:         ownerID,
		CreatedByUserID: requesterID(r),
		ApartmentID:     apartmentID,
		Type:            models.FinanceTypeIncome,
		Status:          models.FinanceStatusPending,
		Category:        "ค่ามัดจำ",
		Description: fmt.Sprintf("มัดจำจองห้อง %s (%s)", room.Number, reservation.ProspectName),
		RoomID:      &roomOID,
		Amount:      int64(math.Round(total)),
		Year:        year,
		Month:       month,
		OccurredAt:  now,
	}
	if err := c.Finance.Create(ctx, finEntry); err == nil && !finEntry.ID.IsZero() {
		_ = c.Reservations.SetFinanceEntryID(ctx, reservation.ID, finEntry.ID)
		reservation.FinanceEntryID = &finEntry.ID
	}

	// Re-attach the deduped logo to the response (persisted snapshot keeps only
	// LogoAssetID) so the reservation slip prints with its logo, no reload.
	reservation.TemplateSnapshot.LogoDataURL = tpl.LogoDataURL
	helpers.WriteJSON(w, http.StatusCreated, map[string]any{
		"reservation": reservation,
	})
}

// ─── GET /apartments/{apartmentId}/reservations ─────────────────────────────

func (c *ReservationController) List(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	list, err := c.Reservations.ListByApartment(ctx, ownerID, apartmentID)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดใบจองไม่สำเร็จ", "list_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"reservations": list})
}

// ─── GET /apartments/{apartmentId}/reservations/active ──────────────────────
// Returns the currently active (pending) reservation for each room, keyed by roomId.
// Used by the rooms list to badge "reserved" rooms and by the move-in modal
// to auto-fill the deduction line.
func (c *ReservationController) ListActive(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	list, err := c.Reservations.ListActiveByApartment(ctx, ownerID, apartmentID)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดใบจองที่ใช้งานไม่สำเร็จ", "list_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"reservations": list})
}

// ─── PATCH /reservations/{id}/status ────────────────────────────────────────
// "cancelled" — owner refunds, deposit finance entry is deleted.
// "forfeited" — tenant didn't show, deposit kept (entry recategorized + paid).
// "converted" is set automatically by the move-in flow; allowed here for completeness.
func (c *ReservationController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสใบจองไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, _, ok := c.resolveReservationAccess(w, r, id)
	if !ok {
		return
	}

	var req models.UpdateReservationStatusRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	switch req.Status {
	case models.ReservationStatusPending,
		models.ReservationStatusConverted,
		models.ReservationStatusForfeited,
		models.ReservationStatusCancelled:
		// ok
	default:
		helpers.WriteError(w, http.StatusBadRequest,
			"สถานะไม่ถูกต้อง (pending|converted|forfeited|cancelled)",
			"invalid_status")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	updated, err := c.Reservations.UpdateStatus(ctx, ownerID, id, req.Status)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบใบจอง หรือคุณไม่ใช่เจ้าของ", "not_found")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "อัปเดตสถานะไม่สำเร็จ", "update_failed")
		return
	}

	// Finance entry side effects.
	if updated.FinanceEntryID != nil {
		switch req.Status {
		case models.ReservationStatusCancelled:
			_ = c.Finance.DeleteOwned(ctx, ownerID, *updated.FinanceEntryID)
		case models.ReservationStatusForfeited:
			_, _ = c.Finance.UpdateOwned(ctx, ownerID, *updated.FinanceEntryID, bson.M{
				"status":      models.FinanceStatusPaid,
				"category":    "ค่ามัดจำริบ",
				"description": fmt.Sprintf("มัดจำริบ ห้อง %s (%s)", updated.RoomNumber, updated.ProspectName),
			})
		case models.ReservationStatusPending:
			_, _ = c.Finance.UpdateOwned(ctx, ownerID, *updated.FinanceEntryID, bson.M{
				"status": models.FinanceStatusPending,
			})
		}
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{"reservation": updated})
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
func (c *ReservationController) resolveApartment(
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

// resolveReservationAccess is the chokepoint for reservation-level
// endpoints that take /reservations/{id} (no apartmentId in the path).
// It:
//
//  1. Loads the reservation unscoped to discover its apartment_id
//  2. Runs the apartment chokepoint authz against (requester, apartment_id)
//  3. Returns (apartmentOwnerID, reservation, true) on success
//
// Like resolveApartment, the returned ownerID is the APARTMENT'S
// principal user — so downstream owner-scoped repo calls work for
// members too. Returns false (and writes the response) on auth fail.
func (c *ReservationController) resolveReservationAccess(
	w http.ResponseWriter, r *http.Request, reservationID bson.ObjectID,
) (bson.ObjectID, *models.Reservation, bool) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return bson.ObjectID{}, nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	reservation, err := c.Reservations.GetByIDUnscoped(ctx, reservationID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบใบจอง หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
			return bson.ObjectID{}, nil, false
		}
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดข้อมูลใบจองไม่สำเร็จ", "load_failed")
		return bson.ObjectID{}, nil, false
	}

	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, reservation.ApartmentID)
		if err != nil {
			if errors.Is(err, helpers.ErrApartmentNotFound) || errors.Is(err, helpers.ErrForbidden) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบใบจอง หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
				return bson.ObjectID{}, nil, false
			}
			log.Printf("authz error reservation=%s apartment=%s requester=%s: %v",
				reservationID.Hex(), reservation.ApartmentID.Hex(), requesterID.Hex(), err)
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return bson.ObjectID{}, nil, false
		}
		return decision.OwnerUserID, reservation, true
	}

	// Legacy fallback: reservation.OwnerID must match the requester.
	if reservation.OwnerID != requesterID {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบใบจอง หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
		return bson.ObjectID{}, nil, false
	}
	return requesterID, reservation, true
}

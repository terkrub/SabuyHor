package controllers

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// Cap on the size of inlined image data URLs (logo / QR). Keeps Mongo
// documents reasonable and prevents accidental abuse. ~512 KB encoded.
const maxDataURLBytes = 512 * 1024

// Hard ceiling on the number of line items in a single template — far
// beyond any realistic bill but stops a malicious client from blowing up.
const maxBillItems = 50

type BillTemplateController struct {
	Templates  *repositories.BillTemplateRepository
	Apartments *repositories.ApartmentRepository
}

func NewBillTemplateController(
	templates *repositories.BillTemplateRepository,
	apartments *repositories.ApartmentRepository,
) *BillTemplateController {
	return &BillTemplateController{
		Templates:  templates,
		Apartments: apartments,
	}
}

// Get returns the saved template for the apartment. If none has been saved
// yet, returns a 200 with an empty body so the frontend can fall back to its
// built-in default without juggling 404s.
func (c *BillTemplateController) Get(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	tpl, err := c.Templates.GetByApartment(ctx, ownerID, apartmentID)
	if errors.Is(err, repositories.ErrNotFound) {
		// No template yet — frontend will use its default seed.
		helpers.WriteJSON(w, http.StatusOK, map[string]any{"template": nil})
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError,
			"โหลดเทมเพลตใบแจ้งหนี้ไม่สำเร็จ", "load_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"template": tpl})
}

// Upsert replaces the entire template document for an apartment. We chose a
// PUT-replace (rather than PATCH) because the editor always works against
// the full template and the data is small.
func (c *BillTemplateController) Upsert(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}

	var req models.UpsertBillTemplateRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}

	tpl, errMsg, errCode := buildTemplateFromUpsert(req)
	if errMsg != "" {
		helpers.WriteError(w, http.StatusBadRequest, errMsg, errCode)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	stored, err := c.Templates.Upsert(ctx, ownerID, apartmentID, tpl)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError,
			"บันทึกเทมเพลตใบแจ้งหนี้ไม่สำเร็จ", "save_failed")
		return
	}

	// Two-way rent sync: mirror the template's "ค่าเช่าห้อง" line price
	// back into apartments.monthly_rate so the apartment card and the
	// template editor never disagree. Best-effort.
	for _, item := range stored.Items {
		if item.ID == "rent" && item.UnitPrice >= 0 {
			_, _ = c.Apartments.UpdateOwned(ctx, ownerID, apartmentID, bson.M{
				"monthly_rate": int64(item.UnitPrice),
			})
			break
		}
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{"template": stored})
}

func (c *BillTemplateController) resolveApartment(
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

// buildTemplateFromUpsert validates the incoming request and produces a
// BillTemplate ready for upsert. Returned strings are non-empty when
// validation fails: (errorMessage, errorCode).
func buildTemplateFromUpsert(req models.UpsertBillTemplateRequest) (*models.BillTemplate, string, string) {
	if len(req.LogoDataURL) > maxDataURLBytes {
		return nil, "ไฟล์โลโก้มีขนาดใหญ่เกินไป", "logo_too_large"
	}
	if len(req.QrDataURL) > maxDataURLBytes {
		return nil, "ไฟล์ QR Code มีขนาดใหญ่เกินไป", "qr_too_large"
	}
	if len(req.Items) > maxBillItems {
		return nil, "รายการมากเกินไป", "too_many_items"
	}

	items := make([]models.BillItem, 0, len(req.Items))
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
		if raw.MinCharge != nil && *raw.MinCharge < 0 {
			return nil, "ขั้นต่ำต้องไม่ติดลบ", "invalid_min_charge"
		}
		id := strings.TrimSpace(raw.ID)
		if id == "" {
			// The frontend usually supplies an id; fall back to a fresh one
			// so we never store an empty string.
			id = "item_" + bson.NewObjectID().Hex()[:8]
		}
		items = append(items, models.BillItem{
			ID:         id,
			Label:      label,
			HasMeter:   raw.HasMeter,
			UnitPrice:  raw.UnitPrice,
			DefaultQty: raw.DefaultQty,
			MinCharge:  raw.MinCharge,
		})
	}

	return &models.BillTemplate{
		Title:             strings.TrimSpace(req.Title),
		BusinessName:      strings.TrimSpace(req.BusinessName),
		Address:           strings.TrimSpace(req.Address),
		ContactLine:       strings.TrimSpace(req.ContactLine),
		LogoDataURL:       req.LogoDataURL,
		LogoSize:          req.LogoSize,
		BankAccountName:   strings.TrimSpace(req.BankAccountName),
		BankAccountNumber: strings.TrimSpace(req.BankAccountNumber),
		BankName:          strings.TrimSpace(req.BankName),
		DueNotice:         strings.TrimSpace(req.DueNotice),
		LateFeeNotice:     strings.TrimSpace(req.LateFeeNotice),
		QrDataURL:         req.QrDataURL,
		QrCaption:         strings.TrimSpace(req.QrCaption),
		Items:             items,
	}, "", ""
}

// GenerateBill takes the saved template and the per-room input (meter
// readings, quantity overrides) and returns a fully calculated bill payload.
// The frontend renders or prints it — no server-side PDF is involved.
func (c *BillTemplateController) GenerateBill(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}

	var req models.GenerateBillRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	if strings.TrimSpace(req.RoomNumber) == "" {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณาระบุหมายเลขห้อง", "invalid_room")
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

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	tpl, err := c.Templates.GetByApartment(ctx, ownerID, apartmentID)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusNotFound,
			"ยังไม่มีเทมเพลตบิล กรุณาสร้างเทมเพลตก่อน", "no_template")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError,
			"โหลดเทมเพลตใบแจ้งหนี้ไม่สำเร็จ", "load_failed")
		return
	}

	// Build lookup maps for meter readings and overrides.
	meterMap := make(map[string]models.MeterReading, len(req.MeterReadings))
	for _, mr := range req.MeterReadings {
		meterMap[mr.ItemID] = mr
	}
	overrideMap := make(map[string]models.ItemOverride, len(req.ItemOverrides))
	for _, ov := range req.ItemOverrides {
		overrideMap[ov.ItemID] = ov
	}

	// Calculate each line.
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

	// Auto-generate bill number: ROOM-YYYY-MM-DD
	billDate := strings.TrimSpace(req.BillDate)
	if billDate == "" {
		billDate = time.Now().Format("2006-01-02")
	}
	billNumber := strings.TrimSpace(req.RoomNumber) + "-" + billDate

	bill := models.GeneratedBill{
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
		RoomNumber:        strings.TrimSpace(req.RoomNumber),
		TenantName:        strings.TrimSpace(req.TenantName),
		Month:             req.Month,
		Year:              req.Year,
		BillDate:          billDate,
		BillNumber:        billNumber,
		Lines:             lines,
		GrandTotal:        grandTotal,
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{"bill": bill})
}

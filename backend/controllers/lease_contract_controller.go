package controllers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// leaseConsentText is the exact wording the tenant accepts before signing.
// Stored verbatim on the contract as evidence (Thai ETA §9).
const leaseConsentText = "ข้าพเจ้าได้อ่านและเข้าใจข้อความในสัญญาเช่าฉบับนี้ครบถ้วนแล้ว " +
	"และยินยอมลงลายมือชื่ออิเล็กทรอนิกส์เพื่อผูกพันตามสัญญา " +
	"ตาม พ.ร.บ.ว่าด้วยธุรกรรมทางอิเล็กทรอนิกส์ พ.ศ. 2544"

const (
	maxLeaseClauses    = 50
	maxLeaseClauseBody = 5000
	maxLeaseClauseTitle = 200
	// maxLeasePDFBytes caps the uploaded contract PDF (data-URL length —
	// base64 is ~1.37× the raw bytes, so this is ~4 MB of PDF). Kept well
	// under Mongo's 16 MB doc limit even after snapshotting.
	maxLeasePDFBytes = 6 * 1024 * 1024
	// maxLeaseSignatureFields bounds how many fields an owner can place —
	// generous (a long multi-page contract), but not unbounded.
	maxLeaseSignatureFields = 120
	// leaseSignTokenTTL — short window encourages immediate signing; the
	// owner can always re-send (free) to mint a fresh link.
	leaseSignTokenTTL = 7 * 24 * time.Hour
)

// leaseAutofillVars is the whitelist of variables an autofill field may bind
// to. Values are resolved from the contract's own data at view/download (all
// client-side, so the server just validates the KEY). Mirrors the clause
// placeholders + a few contract-level extras.
var leaseAutofillVars = map[string]bool{
	"ชื่อผู้เช่า":       true,
	"เบอร์โทรผู้เช่า":   true,
	"เลขบัตรประชาชนผู้เช่า": true,
	"ที่อยู่ผู้เช่า":    true,
	"ห้อง":              true,
	"ชื่อหอพัก":         true,
	"ที่อยู่หอพัก":      true,
	"ค่าเช่า":           true,
	"เงินประกัน":        true,
	"ระยะเวลาเช่า":      true,
	"วันเริ่มสัญญา":     true,
	"วันสิ้นสุดสัญญา":   true,
	"วันครบกำหนดชำระ":   true,
	"ชื่อผู้ให้เช่า":    true,
	"เลขที่สัญญา":       true,
	"วันที่ทำสัญญา":     true,
}

// LeaseContractController owns the per-apartment lease template and the
// issued lease contracts (สัญญาเช่า). Follows MoveInBillController's shape.
type LeaseContractController struct {
	Templates  *repositories.LeaseTemplateRepository
	Profiles   *repositories.ApartmentProfileRepository
	Contracts  *repositories.LeaseContractRepository
	Apartments *repositories.ApartmentRepository
	Rooms      *repositories.RoomRepository
	// Authz is the multi-user chokepoint (Owner / CoOwner / Manager).
	Authz *helpers.ApartmentAuthz
	// BillAssets dedups the header logo + owner signature out of each
	// contract snapshot. Nil keeps them inline (tests).
	BillAssets *repositories.BillAssetRepository
	JWTSecret  string
	// BaseURL is the public frontend origin for /sign/<token> links.
	BaseURL string
}

func NewLeaseContractController(
	templates *repositories.LeaseTemplateRepository,
	contracts *repositories.LeaseContractRepository,
	apartments *repositories.ApartmentRepository,
	rooms *repositories.RoomRepository,
	jwtSecret, baseURL string,
) *LeaseContractController {
	return &LeaseContractController{
		Templates:  templates,
		Contracts:  contracts,
		Apartments: apartments,
		Rooms:      rooms,
		JWTSecret:  jwtSecret,
		BaseURL:    baseURL,
	}
}

// ─── GET /apartments/{apartmentId}/lease-template ───────────────────────────

func (c *LeaseContractController) GetTemplate(w http.ResponseWriter, r *http.Request) {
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
			"โหลดเทมเพลตสัญญาเช่าไม่สำเร็จ", "load_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"template": tpl})
}

// ─── PUT /apartments/{apartmentId}/lease-template ───────────────────────────

func (c *LeaseContractController) UpsertTemplate(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}

	var req models.UpsertLeaseTemplateRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}

	tpl, errMsg, errCode := buildLeaseTemplateFromUpsert(req)
	if errMsg != "" {
		helpers.WriteError(w, http.StatusBadRequest, errMsg, errCode)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	stored, err := c.Templates.Upsert(ctx, ownerID, apartmentID, tpl)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError,
			"บันทึกเทมเพลตสัญญาเช่าไม่สำเร็จ", "save_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"template": stored})
}

func buildLeaseTemplateFromUpsert(req models.UpsertLeaseTemplateRequest) (*models.LeaseTemplate, string, string) {
	if len(req.LogoDataURL) > maxDataURLBytes {
		return nil, "ไฟล์โลโก้มีขนาดใหญ่เกินไป", "logo_too_large"
	}
	if req.LogoDataURL != "" && !strings.HasPrefix(req.LogoDataURL, "data:image/") {
		return nil, "รูปแบบโลโก้ไม่ถูกต้อง", "invalid_logo"
	}
	if len(req.OwnerSignatureDataURL) > maxDataURLBytes {
		return nil, "ไฟล์ลายเซ็นมีขนาดใหญ่เกินไป", "signature_too_large"
	}
	if req.OwnerSignatureDataURL != "" && !strings.HasPrefix(req.OwnerSignatureDataURL, "data:image/") {
		return nil, "รูปแบบลายเซ็นไม่ถูกต้อง", "invalid_signature"
	}
	if len(req.Clauses) > maxLeaseClauses {
		return nil, "ข้อสัญญามากเกินไป", "too_many_clauses"
	}

	// PDF mode: validate + normalise the uploaded contract + placed fields.
	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = models.LeaseModeClauses
	}
	var (
		pdfDataURL string
		fields     []models.LeaseSignatureField
	)
	if mode == models.LeaseModePDF {
		if req.PdfDataURL == "" {
			return nil, "กรุณาอัปโหลดไฟล์ PDF สัญญา", "pdf_required"
		}
		if !strings.HasPrefix(req.PdfDataURL, "data:application/pdf") {
			return nil, "ไฟล์ต้องเป็น PDF เท่านั้น", "invalid_pdf"
		}
		if len(req.PdfDataURL) > maxLeasePDFBytes {
			return nil, "ไฟล์ PDF มีขนาดใหญ่เกินไป (สูงสุด ~4 MB)", "pdf_too_large"
		}
		if len(req.SignatureFields) == 0 {
			return nil, "กรุณาวางช่องลายเซ็นผู้เช่าอย่างน้อย 1 จุดบน PDF", "no_signature_field"
		}
		if len(req.SignatureFields) > maxLeaseSignatureFields {
			return nil, "วางช่องมากเกินไป", "too_many_fields"
		}
		hasTenant := false
		fields = make([]models.LeaseSignatureField, 0, len(req.SignatureFields))
		for _, f := range req.SignatureFields {
			if f.Page < 1 || f.Page > 500 {
				return nil, "หน้าของช่องไม่ถูกต้อง", "invalid_field_page"
			}
			// Normalised coords must sit within the page (0..1) and be a
			// real box. A tiny epsilon of slack absorbs float rounding.
			if f.X < -0.001 || f.Y < -0.001 || f.W <= 0 || f.H <= 0 ||
				f.X+f.W > 1.001 || f.Y+f.H > 1.001 {
				return nil, "ตำแหน่งช่องไม่ถูกต้อง", "invalid_field_bounds"
			}
			id := strings.TrimSpace(f.ID)
			if id == "" {
				id = "sf_" + bson.NewObjectID().Hex()[:8]
			}
			typ := strings.TrimSpace(f.Type)
			if typ == "" {
				typ = models.LeaseFieldSignature
			}
			out := models.LeaseSignatureField{ID: id, Page: f.Page, X: f.X, Y: f.Y, W: f.W, H: f.H, Type: typ}
			switch typ {
			case models.LeaseFieldSignature:
				role := strings.TrimSpace(f.Role)
				if role != models.LeaseSignRoleTenant && role != models.LeaseSignRoleOwner {
					return nil, "บทบาทช่องลายเซ็นไม่ถูกต้อง", "invalid_field_role"
				}
				out.Role = role
				if role == models.LeaseSignRoleTenant {
					hasTenant = true
				}
			case models.LeaseFieldAutofill:
				v := strings.TrimSpace(f.Variable)
				if !leaseAutofillVars[v] {
					return nil, "ตัวแปรช่องเติมอัตโนมัติไม่ถูกต้อง", "invalid_field_variable"
				}
				out.Variable = v
			case models.LeaseFieldInput:
				label := strings.TrimSpace(f.Label)
				if label == "" {
					return nil, "กรุณาตั้งชื่อช่องให้ผู้เช่ากรอก", "missing_field_label"
				}
				if len(label) > 200 {
					return nil, "ชื่อช่องยาวเกินไป", "field_label_too_long"
				}
				out.Label = label
			default:
				return nil, "ประเภทช่องไม่ถูกต้อง", "invalid_field_type"
			}
			fields = append(fields, out)
		}
		if !hasTenant {
			return nil, "ต้องมีช่องลายเซ็นผู้เช่าอย่างน้อย 1 จุด", "no_tenant_field"
		}
		pdfDataURL = req.PdfDataURL
	}

	clauses := make([]models.LeaseClause, 0, len(req.Clauses))
	for _, cl := range req.Clauses {
		title := strings.TrimSpace(cl.Title)
		body := strings.TrimSpace(cl.Body)
		if title == "" && body == "" {
			continue // skip fully-empty rows rather than erroring
		}
		if len(title) > maxLeaseClauseTitle*4 { // *4: Thai UTF-8 bytes
			return nil, "หัวข้อสัญญายาวเกินไป", "clause_title_too_long"
		}
		if len(body) > maxLeaseClauseBody*4 {
			return nil, "เนื้อหาข้อสัญญายาวเกินไป", "clause_body_too_long"
		}
		id := strings.TrimSpace(cl.ID)
		if id == "" {
			id = "cl_" + bson.NewObjectID().Hex()[:8]
		}
		clauses = append(clauses, models.LeaseClause{ID: id, Title: title, Body: body})
	}

	months := req.DefaultContractMonths
	if months <= 0 {
		months = 12
	}
	if months > 60 {
		months = 60
	}
	lead := req.ReminderLeadDays
	if lead <= 0 {
		lead = 30
	}
	if lead > 120 {
		lead = 120
	}

	return &models.LeaseTemplate{
		Mode:         mode,
		Title:        strings.TrimSpace(req.Title),
		BusinessName: strings.TrimSpace(req.BusinessName),
		Address:      strings.TrimSpace(req.Address),
		// Downscale before it gets snapshotted into every contract —
		// same treatment as bill-template logos.
		LogoDataURL:           helpers.CompressLogoDataURL(req.LogoDataURL, 512, 85),
		LogoSize:              req.LogoSize,
		LessorName:            strings.TrimSpace(req.LessorName),
		OwnerSignatureDataURL: helpers.CompressLogoDataURL(req.OwnerSignatureDataURL, 512, 85),
		Clauses:               clauses,
		PdfDataURL:            pdfDataURL,
		PdfFileName:           strings.TrimSpace(req.PdfFileName),
		SignatureFields:       fields,
		DefaultContractMonths: months,
		PenaltyText:           strings.TrimSpace(req.PenaltyText),
		ReminderEnabled:       req.ReminderEnabled,
		ReminderLeadDays:      lead,
	}, "", ""
}

// ─── POST /apartments/{apartmentId}/lease-contracts ─────────────────────────

func (c *LeaseContractController) Create(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}

	var req models.CreateLeaseContractRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	// 1. Template must exist and be complete for its mode.
	tpl, err := c.Templates.GetByApartment(ctx, ownerID, apartmentID)
	if errors.Is(err, repositories.ErrNotFound) || tpl == nil {
		helpers.WriteError(w, http.StatusBadRequest,
			"กรุณาตั้งค่าเทมเพลตสัญญาเช่าก่อน (เมนู ตั้งค่าสัญญาเช่า)", "no_template")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดเทมเพลตไม่สำเร็จ", "load_failed")
		return
	}
	// Inherit the shared identity fields (business/address/logo) from the profile
	// before the header snapshot freezes them.
	if c.Profiles != nil {
		tpl.MergeProfile(c.Profiles.GetOrEmpty(ctx, ownerID, apartmentID))
	}
	mode := tpl.Mode
	if mode == "" {
		mode = models.LeaseModeClauses
	}
	if mode == models.LeaseModePDF {
		if tpl.PdfDataURL == "" || len(tpl.SignatureFields) == 0 {
			helpers.WriteError(w, http.StatusBadRequest,
				"กรุณาอัปโหลด PDF และวางช่องลายเซ็นในหน้าตั้งค่าสัญญาก่อน", "no_pdf_template")
			return
		}
	} else if len(tpl.Clauses) == 0 {
		helpers.WriteError(w, http.StatusBadRequest,
			"กรุณาตั้งค่าเทมเพลตสัญญาเช่าก่อน (เมนู ตั้งค่าสัญญาเช่า)", "no_template")
		return
	}
	// Owner signature is required when the document will carry it: always in
	// clause mode (fixed ผู้ให้เช่า block), and in PDF mode only when the owner
	// placed an owner-signature field to stamp it into.
	if strings.TrimSpace(tpl.OwnerSignatureDataURL) == "" && needsOwnerSignature(mode, tpl.SignatureFields) {
		helpers.WriteError(w, http.StatusBadRequest,
			"กรุณาบันทึกลายเซ็นผู้ให้เช่าในหน้าตั้งค่าสัญญาก่อน", "no_signature")
		return
	}

	// 2. Room + apartment for prefills.
	roomID, err := bson.ObjectIDFromHex(strings.TrimSpace(req.RoomID))
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสห้องไม่ถูกต้อง", "invalid_room")
		return
	}
	room, err := c.Rooms.GetOwned(ctx, ownerID, roomID)
	if err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบห้องพัก", "room_not_found")
		return
	}
	// GetOwned scopes by owner only — reject a room from ANOTHER apartment of
	// the same principal, or a member scoped to apartment A could pull tenant
	// PII from apartment B's rooms (same guard as bill_controller).
	if room.ApartmentID != apartmentID {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบห้องพักในหอพักนี้", "room_not_found")
		return
	}
	apt, err := c.Apartments.GetOwned(ctx, ownerID, apartmentID)
	if err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก", "not_found")
		return
	}

	// 3. Resolve contract terms: request overrides → room → apartment → template.
	tenantName := strings.TrimSpace(req.TenantName)
	if tenantName == "" {
		tenantName = strings.TrimSpace(room.TenantName)
	}
	if tenantName == "" {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณากรอกชื่อผู้เช่า", "missing_tenant")
		return
	}
	tenantPhone := strings.TrimSpace(req.TenantPhone)
	if tenantPhone == "" {
		tenantPhone = strings.TrimSpace(room.TenantPhone)
	}

	rent := apt.MonthlyRate
	if room.RoomPrice != nil && *room.RoomPrice > 0 {
		rent = *room.RoomPrice
	}
	if req.RentAmount != nil && *req.RentAmount >= 0 {
		rent = *req.RentAmount
	}
	deposit := room.Deposit
	if req.DepositAmount != nil && *req.DepositAmount >= 0 {
		deposit = *req.DepositAmount
	}
	months := tpl.DefaultContractMonths
	if months <= 0 {
		months = 12
	}
	if req.ContractMonths != nil && *req.ContractMonths > 0 && *req.ContractMonths <= 60 {
		months = *req.ContractMonths
	}

	startDate := strings.TrimSpace(req.StartDate)
	start, err := time.Parse("2006-01-02", startDate)
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณาเลือกวันเริ่มสัญญา", "invalid_start_date")
		return
	}
	end := start.AddDate(0, months, 0).AddDate(0, 0, -1)
	endDate := end.Format("2006-01-02")

	dueDay := apt.DueDay
	if dueDay <= 0 {
		dueDay = 5
	}

	// 4. Render clauses (clause mode) — the stored contract holds final text
	// so the tenant signs exactly what the DB says. In PDF mode there are no
	// clauses; the frozen PDF + fields are the document.
	vars := map[string]string{
		"ชื่อผู้เช่า":      tenantName,
		"เบอร์โทรผู้เช่า":  tenantPhone,
		"ห้อง":             room.Number,
		"ชื่อหอพัก":        firstNonEmpty(tpl.BusinessName, apt.Name),
		"ที่อยู่หอพัก":     firstNonEmpty(tpl.Address, apt.Address),
		"ค่าเช่า":          formatTHBInt(rent),
		"เงินประกัน":       formatTHBInt(deposit),
		"ระยะเวลาเช่า":     strconv.Itoa(months),
		"วันเริ่มสัญญา":    formatThaiDateFromTime(start),
		"วันสิ้นสุดสัญญา":  formatThaiDateFromTime(end),
		"วันครบกำหนดชำระ":  strconv.Itoa(dueDay),
		"ค่าปรับ":          tpl.PenaltyText,
		"ชื่อผู้ให้เช่า":   tpl.LessorName,
	}
	rendered := make([]models.LeaseClause, 0, len(tpl.Clauses))
	if mode == models.LeaseModeClauses {
		for _, cl := range tpl.Clauses {
			rendered = append(rendered, models.LeaseClause{
				ID:    cl.ID,
				Title: helpers.RenderTemplate(cl.Title, vars),
				Body:  helpers.RenderTemplate(cl.Body, vars),
			})
		}
	}

	contractNumber := "CT-" + room.Number + "-" + startDate

	// 5. Header snapshot with logo + owner signature deduped to bill_assets.
	logoURL, logoAssetID := tpl.LogoDataURL, ""
	sigURL, sigAssetID := tpl.OwnerSignatureDataURL, ""
	if c.BillAssets != nil {
		if h, err := c.BillAssets.Put(ctx, tpl.LogoDataURL); err == nil && h != "" {
			logoURL, logoAssetID = "", h
		}
		if h, err := c.BillAssets.Put(ctx, tpl.OwnerSignatureDataURL); err == nil && h != "" {
			sigURL, sigAssetID = "", h
		}
	}

	// 6. PDF snapshot (PDF mode) — dedup the uploaded contract into bill_assets
	// and freeze the placed fields. The content hash covers the PDF asset +
	// fields so the evidence binds to exactly this document + layout.
	var pdfSnap models.LeasePDFSnapshot
	var contentHash string
	if mode == models.LeaseModePDF {
		pdfURL, pdfAssetID := tpl.PdfDataURL, ""
		if c.BillAssets != nil {
			if h, err := c.BillAssets.Put(ctx, tpl.PdfDataURL); err == nil && h != "" {
				pdfURL, pdfAssetID = "", h
			}
		}
		pdfSnap = models.LeasePDFSnapshot{
			PdfDataURL:      pdfURL,
			PdfAssetID:      pdfAssetID,
			PdfFileName:     tpl.PdfFileName,
			SignatureFields: tpl.SignatureFields,
		}
		contentHash = leasePDFContentHash(contractNumber, tenantName, startDate, endDate,
			rent, deposit, firstNonEmpty(pdfAssetID, hashDataURL(tpl.PdfDataURL)), tpl.SignatureFields)
	} else {
		contentHash = leaseContentHash(contractNumber, tenantName, startDate, endDate, rent, deposit, rendered)
	}

	contract := &models.LeaseContract{
		OwnerID:        ownerID,
		ApartmentID:    apartmentID,
		RoomID:         roomID,
		RoomNumber:     room.Number,
		ContractNumber: contractNumber,
		TenantName:     tenantName,
		TenantPhone:    tenantPhone,
		TenantIDCard:   strings.TrimSpace(req.TenantIDCard),
		TenantAddress:  strings.TrimSpace(req.TenantAddress),
		RentAmount:     rent,
		DepositAmount:  deposit,
		ContractMonths: months,
		StartDate:      startDate,
		EndDate:        endDate,
		DueDay:         dueDay,
		PenaltyText:    tpl.PenaltyText,
		Mode:           mode,
		Clauses:        rendered,
		HeaderSnapshot: models.LeaseHeaderSnapshot{
			Title:                 firstNonEmpty(tpl.Title, "สัญญาเช่าห้องพัก"),
			BusinessName:          firstNonEmpty(tpl.BusinessName, apt.Name),
			Address:               firstNonEmpty(tpl.Address, apt.Address),
			LogoDataURL:           logoURL,
			LogoAssetID:           logoAssetID,
			LogoSize:              tpl.LogoSize,
			LessorName:            tpl.LessorName,
			OwnerSignatureDataURL: sigURL,
			OwnerSignatureAssetID: sigAssetID,
		},
		PDFSnapshot:     pdfSnap,
		Status:          models.LeaseDraft,
		ContentHash:     contentHash,
		CreatedByUserID: requesterID(r),
	}

	created, err := c.Contracts.Create(ctx, contract)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "บันทึกสัญญาไม่สำเร็จ", "create_failed")
		return
	}

	// Response carries the full inline images (persisted copy is deduped) so
	// the frontend can preview immediately without a refetch — same lesson
	// as the bill create paths.
	created.HeaderSnapshot.LogoDataURL = tpl.LogoDataURL
	created.HeaderSnapshot.OwnerSignatureDataURL = tpl.OwnerSignatureDataURL
	if mode == models.LeaseModePDF {
		created.PDFSnapshot.PdfDataURL = tpl.PdfDataURL
	}
	helpers.WriteJSON(w, http.StatusCreated, map[string]any{"contract": created})
}

// needsOwnerSignature reports whether the owner's signature image is required
// to issue: always in clause mode; in PDF mode only when an owner-role field
// was placed (otherwise the owner's signature is never stamped anywhere).
func needsOwnerSignature(mode string, fields []models.LeaseSignatureField) bool {
	if mode != models.LeaseModePDF {
		return true
	}
	for _, f := range fields {
		if f.Role == models.LeaseSignRoleOwner {
			return true
		}
	}
	return false
}

// ─── GET /apartments/{apartmentId}/lease-contracts ──────────────────────────

func (c *LeaseContractController) List(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	endingWithin, _ := strconv.Atoi(r.URL.Query().Get("endingWithinDays"))

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	contracts, err := c.Contracts.ListByApartment(ctx, ownerID, apartmentID, statusFilter)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดรายการสัญญาไม่สำเร็จ", "list_failed")
		return
	}

	var endingSoon int64
	if endingWithin > 0 {
		today := time.Now().In(bangkokLocationForReminders()).Format("2006-01-02")
		to := time.Now().In(bangkokLocationForReminders()).
			AddDate(0, 0, endingWithin).Format("2006-01-02")
		endingSoon, _ = c.Contracts.CountSignedEndingBetween(ctx, ownerID, apartmentID, today, to)
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"contracts":       contracts,
		"endingSoonCount": endingSoon,
	})
}

// ─── GET /lease-contracts/{id} ───────────────────────────────────────────────

func (c *LeaseContractController) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสสัญญาไม่ถูกต้อง", "invalid_id")
		return
	}
	_, contract, ok := c.resolveContractAccess(w, r, id)
	if !ok {
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"contract": contract})
}

// ─── PATCH /lease-contracts/{id}/status ─────────────────────────────────────

func (c *LeaseContractController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสสัญญาไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, contract, ok := c.resolveContractAccess(w, r, id)
	if !ok {
		return
	}

	var req models.UpdateLeaseContractStatusRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	if req.Status != models.LeaseCancelled {
		helpers.WriteError(w, http.StatusBadRequest,
			"เปลี่ยนสถานะได้เฉพาะการยกเลิกสัญญา", "bad_status")
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if contract.Status == models.LeaseSigned && reason == "" {
		helpers.WriteError(w, http.StatusBadRequest,
			"กรุณาระบุเหตุผลในการยกเลิกสัญญาที่เซ็นแล้ว", "reason_required")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	updated, err := c.Contracts.Cancel(ctx, ownerID, id, reason)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusConflict, "สัญญานี้ถูกยกเลิกไปแล้ว", "already_cancelled")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ยกเลิกสัญญาไม่สำเร็จ", "cancel_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"contract": updated})
}

// ─── GET /lease-contracts/{id}/share-link ───────────────────────────────────

func (c *LeaseContractController) ShareLink(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสสัญญาไม่ถูกต้อง", "invalid_id")
		return
	}
	_, contract, ok := c.resolveContractAccess(w, r, id)
	if !ok {
		return
	}
	if contract.Status == models.LeaseCancelled {
		helpers.WriteError(w, http.StatusBadRequest, "สัญญานี้ถูกยกเลิกแล้ว", "contract_cancelled")
		return
	}
	// A copied link must be SIGNABLE: signing requires status "sent", so a
	// draft flips to sent here (hand-delivery counts as delivery). No
	// recipient audit — the owner sent it outside LINE.
	if contract.Status == models.LeaseDraft {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		if err := c.Contracts.MarkSent(ctx, id, "", ""); err != nil {
			helpers.WriteError(w, http.StatusInternalServerError, "สร้างลิงก์ไม่สำเร็จ", "share_failed")
			return
		}
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"url": c.signURL(id.Hex()),
	})
}

// signURL mints the public signing link (mirror of billViewURL).
func (c *LeaseContractController) signURL(contractID string) string {
	expires := time.Now().UTC().Add(leaseSignTokenTTL)
	token := helpers.SignBillShareToken(c.JWTSecret, contractID, "lease", expires)
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		return "/sign/" + token
	}
	return base + "/sign/" + token
}

// ─── shared helpers ─────────────────────────────────────────────────────────

// leaseContentHash computes the printable document identity: any change to
// the parties, dates, amounts, or clause text produces a different hash.
func leaseContentHash(
	contractNumber, tenantName, startDate, endDate string,
	rent, deposit int64,
	clauses []models.LeaseClause,
) string {
	var b strings.Builder
	b.WriteString(contractNumber)
	b.WriteString("\n")
	b.WriteString(tenantName)
	b.WriteString("\n")
	b.WriteString(startDate)
	b.WriteString("|")
	b.WriteString(endDate)
	b.WriteString("\n")
	b.WriteString(strconv.FormatInt(rent, 10))
	b.WriteString("|")
	b.WriteString(strconv.FormatInt(deposit, 10))
	for _, cl := range clauses {
		b.WriteString("\n")
		b.WriteString(cl.Title)
		b.WriteString("\n")
		b.WriteString(cl.Body)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// leasePDFContentHash is the PDF-mode identity: parties + dates + amounts +
// the PDF's own hash (pdfDigest) + the placed field layout. Any change to the
// uploaded document or where signatures land produces a different hash, so the
// signature evidence binds to exactly this file and layout.
func leasePDFContentHash(
	contractNumber, tenantName, startDate, endDate string,
	rent, deposit int64,
	pdfDigest string,
	fields []models.LeaseSignatureField,
) string {
	var b strings.Builder
	b.WriteString(contractNumber)
	b.WriteString("\n")
	b.WriteString(tenantName)
	b.WriteString("\n")
	b.WriteString(startDate)
	b.WriteString("|")
	b.WriteString(endDate)
	b.WriteString("\n")
	b.WriteString(strconv.FormatInt(rent, 10))
	b.WriteString("|")
	b.WriteString(strconv.FormatInt(deposit, 10))
	b.WriteString("\npdf:")
	b.WriteString(pdfDigest)
	for _, f := range fields {
		fmt.Fprintf(&b, "\n%s|%s|%s|%s|%d|%.4f|%.4f|%.4f|%.4f",
			f.FieldType(), f.Role, f.Variable, f.Label, f.Page, f.X, f.Y, f.W, f.H)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// hashDataURL returns a hex SHA-256 of a data URL — the fallback "pdf digest"
// when the bill-asset store isn't wired (so the asset id is empty).
func hashDataURL(dataURL string) string {
	sum := sha256.Sum256([]byte(dataURL))
	return hex.EncodeToString(sum[:])
}

// formatTHBInt renders an int64 THB amount with thousand separators, no
// decimals (rents/deposits are whole baht in this system).
func formatTHBInt(v int64) string {
	sign := ""
	if v < 0 {
		sign = "-"
		v = -v
	}
	s := strconv.FormatInt(v, 10)
	out := ""
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out += ","
		}
		out += string(r)
	}
	return sign + out
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// resolveApartment — gateway to the authz chokepoint (clone of the
// MoveInBillController version).
func (c *LeaseContractController) resolveApartment(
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

	// Legacy fallback: requester must own the apartment.
	if _, err := c.Apartments.GetOwned(ctx, requesterID, apartmentID); err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก", "not_found")
		return bson.ObjectID{}, bson.ObjectID{}, false
	}
	return requesterID, apartmentID, true
}

// resolveContractAccess loads a contract unscoped, then authorizes against
// its apartment (mirror of resolveBillAccess).
func (c *LeaseContractController) resolveContractAccess(
	w http.ResponseWriter, r *http.Request, id bson.ObjectID,
) (bson.ObjectID, *models.LeaseContract, bool) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return bson.ObjectID{}, nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	contract, err := c.Contracts.GetByIDUnscoped(ctx, id)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบสัญญา", "not_found")
			return bson.ObjectID{}, nil, false
		}
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดสัญญาไม่สำเร็จ", "load_failed")
		return bson.ObjectID{}, nil, false
	}

	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, contract.ApartmentID)
		if err != nil {
			if errors.Is(err, helpers.ErrApartmentNotFound) || errors.Is(err, helpers.ErrForbidden) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบสัญญา", "not_found")
				return bson.ObjectID{}, nil, false
			}
			log.Printf("authz error lease=%s apartment=%s requester=%s: %v",
				id.Hex(), contract.ApartmentID.Hex(), requesterID.Hex(), err)
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return bson.ObjectID{}, nil, false
		}
		return decision.OwnerUserID, contract, true
	}

	if contract.OwnerID != requesterID {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบสัญญา", "not_found")
		return bson.ObjectID{}, nil, false
	}
	return requesterID, contract, true
}

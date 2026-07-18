package controllers

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// ApartmentProfileController serves the shared identity+payment profile that all
// per-apartment templates inherit from. GET/PUT /api/apartments/{id}/profile.
type ApartmentProfileController struct {
	Profiles   *repositories.ApartmentProfileRepository
	Apartments *repositories.ApartmentRepository
	Authz      *helpers.ApartmentAuthz
}

func NewApartmentProfileController(
	profiles *repositories.ApartmentProfileRepository,
	apartments *repositories.ApartmentRepository,
) *ApartmentProfileController {
	return &ApartmentProfileController{Profiles: profiles, Apartments: apartments}
}

// Get returns the saved profile, or {profile:null} when none exists yet (so the
// frontend can seed an empty form without juggling 404s).
func (c *ApartmentProfileController) Get(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	p, err := c.Profiles.GetByApartment(ctx, ownerID, apartmentID)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteJSON(w, http.StatusOK, map[string]any{"profile": nil})
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดข้อมูลหอพักไม่สำเร็จ", "load_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"profile": p})
}

// Upsert replaces the whole profile. PromptPay ID/kind are auto-derived from the
// QR (owner never types them), mirroring the bill template.
func (c *ApartmentProfileController) Upsert(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	var req models.UpsertApartmentProfileRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	if len(req.LogoDataURL) > maxDataURLBytes {
		helpers.WriteError(w, http.StatusBadRequest, "ไฟล์โลโก้มีขนาดใหญ่เกินไป", "logo_too_large")
		return
	}
	if len(req.QrDataURL) > maxDataURLBytes {
		helpers.WriteError(w, http.StatusBadRequest, "ไฟล์ QR Code มีขนาดใหญ่เกินไป", "qr_too_large")
		return
	}

	p := &models.ApartmentProfile{
		BusinessName:      strings.TrimSpace(req.BusinessName),
		Address:           strings.TrimSpace(req.Address),
		ContactLine:       strings.TrimSpace(req.ContactLine),
		LogoDataURL:       helpers.CompressLogoDataURL(req.LogoDataURL, 512, 85),
		LogoSize:          req.LogoSize,
		BankAccountName:   strings.TrimSpace(req.BankAccountName),
		BankAccountNameEn: strings.TrimSpace(req.BankAccountNameEn),
		BankAccountNumber: strings.TrimSpace(req.BankAccountNumber),
		BankName:          strings.TrimSpace(req.BankName),
		BankID:            strings.TrimSpace(req.BankID),
		QrDataURL:         req.QrDataURL,
		QrCaption:         strings.TrimSpace(req.QrCaption),
	}
	// Auto-decode PromptPay ID from the QR (same as the bill template).
	if pp := extractPromptPayFromDataURL(p.QrDataURL); pp.Value != "" {
		p.PromptPayID = pp.Value
		p.PromptPayIDKind = pp.Kind
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	stored, err := c.Profiles.Upsert(ctx, ownerID, apartmentID, p)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "บันทึกข้อมูลหอพักไม่สำเร็จ", "save_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"profile": stored})
}

// resolveApartment mirrors the other template controllers' authz gateway,
// returning the apartment's OWNER user id.
func (c *ApartmentProfileController) resolveApartment(w http.ResponseWriter, r *http.Request) (bson.ObjectID, bson.ObjectID, bool) {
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
			log.Printf("authz error apartment=%s requester=%s: %v", apartmentID.Hex(), requesterID.Hex(), err)
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return bson.ObjectID{}, bson.ObjectID{}, false
		}
		return decision.OwnerUserID, apartmentID, true
	}
	if _, err := c.Apartments.GetOwned(ctx, requesterID, apartmentID); err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
		return bson.ObjectID{}, bson.ObjectID{}, false
	}
	return requesterID, apartmentID, true
}

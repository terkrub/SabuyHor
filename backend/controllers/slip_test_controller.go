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
)

// SlipTestController exposes the owner-side "test a slip" page as an
// HTTP endpoint. Same pipeline as the production webhook flow, but
// nothing is persisted and no bills are mutated. Useful for sanity-
// checking the EasySlip integration + verifying account-matching
// before relying on tenant uploads.
type SlipTestController struct {
	Verifier *SlipVerifier
	// Authz is the multi-user chokepoint. When set, resolveApartment
	// allows Owner / CoOwner / Manager access. When nil it falls back
	// to legacy owner-only single-user semantics. Wired from main.go
	// after construction.
	Authz *helpers.ApartmentAuthz
}

func NewSlipTestController(v *SlipVerifier) *SlipTestController {
	return &SlipTestController{Verifier: v}
}

// SlipTestRequest is the body of POST /apartments/{id}/slip-test.
// `roomId` is optional — when omitted, bill matching is skipped (the UI
// shows only the QR/EasySlip/receiver-verification sections).
type SlipTestRequest struct {
	ImageDataURL string `json:"imageDataUrl"`
	RoomID       string `json:"roomId"`
}

// Test handles POST /api/apartments/{apartmentId}/slip-test.
//
// Authz: all three roles (Owner / CoOwner / Manager) may run a dry-run
// slip test. Nothing is persisted, so this is an operational read-style
// action — gated only by membership on the apartment.
func (c *SlipTestController) Test(w http.ResponseWriter, r *http.Request) {
	if c.Verifier == nil {
		helpers.WriteError(w, http.StatusServiceUnavailable,
			"ระบบยังไม่ได้ตั้งค่า EasySlip", "easyslip_not_configured")
		return
	}
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}

	var req SlipTestRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	if strings.TrimSpace(req.ImageDataURL) == "" {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณาแนบรูปสลิป", "missing_image")
		return
	}

	mime, raw, err := decodeImageDataURL(req.ImageDataURL)
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปไม่ถูกต้อง: "+err.Error(), "invalid_image")
		return
	}

	var roomID bson.ObjectID
	if rid := strings.TrimSpace(req.RoomID); rid != "" {
		oid, err := bson.ObjectIDFromHex(rid)
		if err != nil {
			helpers.WriteError(w, http.StatusBadRequest, "รหัสห้องไม่ถูกต้อง", "invalid_room_id")
			return
		}
		roomID = oid
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	result, err := c.Verifier.DryRun(ctx, ownerID, apartmentID, roomID, raw, mime)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, err.Error(), "dry_run_failed")
		return
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{"result": result})
}

// resolveApartment is the controller's gateway to the authz chokepoint.
// Returns the APARTMENT'S OWNER user ID (NOT the requester's) so all
// downstream owner-scoped lookups in the slip verifier (bills, line
// settings, etc.) match data regardless of whether the requester is
// the founder or a Co-owner / Manager — members' actions effectively
// act on behalf of the apartment's principal user.
//
// When c.Authz is nil there's no legacy fallback path because this
// controller never had its own apartment-ownership check; in that mode
// we simply trust the requester's user ID, matching the pre-refactor
// behaviour.
func (c *SlipTestController) resolveApartment(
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

	// Legacy fallback — pre-multi-user semantics. This controller never
	// had its own apartment-ownership check (the dry-run is read-only +
	// the verifier already filters bills by owner_id), so we just trust
	// the JWT user ID here.
	return requesterID, apartmentID, true
}

// decodeImageDataURL accepts `data:image/png;base64,...` / `image/jpeg`.
// Wraps `decodeDataURL` (from line_user_controller.go) with a strict
// image-only check so callers can't smuggle PDFs through this endpoint.
func decodeImageDataURL(dataURL string) (string, []byte, error) {
	mime, raw, err := decodeDataURL(dataURL)
	if err != nil {
		return "", nil, err
	}
	switch mime {
	case "image/png", "image/jpeg", "image/jpg":
		return mime, raw, nil
	}
	return "", nil, &unsupportedMimeErr{mime: mime}
}

type unsupportedMimeErr struct{ mime string }

func (e *unsupportedMimeErr) Error() string { return "unsupported image type: " + e.mime }

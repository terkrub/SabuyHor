package controllers

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// MoveOutRequestController serves the owner-side endpoints for the
// tenant-initiated move-out approval queue. Tenant-side creation happens
// in the LINE AI handler, never via HTTP — this controller is read +
// approve/reject only.
//
// LineSettings is optional. When wired, approve/reject decisions push a
// LINE notification to the tenant who submitted the request. When nil
// (e.g. test rig), the controller silently skips notifications.
type MoveOutRequestController struct {
	Requests     *repositories.MoveOutRequestRepository
	Apartments   *repositories.ApartmentRepository
	Rooms        *repositories.RoomRepository
	LineSettings *repositories.ApartmentLineSettingsRepository
	// Authz is the multi-user chokepoint. When set, resolveApartment /
	// resolveMoveOutAccess allow Owner / CoOwner / Manager access. When
	// nil they fall back to legacy owner-only. Wired from main.go after
	// construction.
	Authz *helpers.ApartmentAuthz
}

func NewMoveOutRequestController(
	requests *repositories.MoveOutRequestRepository,
	apartments *repositories.ApartmentRepository,
	rooms *repositories.RoomRepository,
	lineSettings *repositories.ApartmentLineSettingsRepository,
) *MoveOutRequestController {
	return &MoveOutRequestController{
		Requests:     requests,
		Apartments:   apartments,
		Rooms:        rooms,
		LineSettings: lineSettings,
	}
}

// List — GET /api/apartments/{apartmentId}/move-out-requests?status=pending
//
// `status` query is optional: pending | approved | rejected | cancelled | all.
// Defaults to all when omitted.
func (c *MoveOutRequestController) List(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	items, err := c.Requests.ListByApartment(ctx, ownerID, apartmentID, status)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError,
			"โหลดคำขอย้ายออกไม่สำเร็จ", "list_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]interface{}{"items": items})
}

// UpdateStatus — PATCH /api/move-out-requests/{id}/status
//
// Body: { "status": "approved" | "rejected", "ownerNote": "..." (optional) }
//
// Approving syncs the request's RequestedDate onto the room's MoveOutAt
// so the rest of the app reflects it. Rejecting just records the decision.
func (c *MoveOutRequestController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสคำขอไม่ถูกต้อง", "invalid_id")
		return
	}
	// resolveMoveOutAccess loads the request unscoped, runs the authz
	// chokepoint against its apartment, and hands back the apartment's
	// principal owner ID — so downstream owner-scoped repo calls work
	// for member-role callers too.
	ownerID, existing, ok := c.resolveMoveOutAccess(w, r, id)
	if !ok {
		return
	}

	var req models.UpdateMoveOutRequestStatusRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	switch req.Status {
	case models.MoveOutApproved, models.MoveOutRejected:
		// ok
	default:
		helpers.WriteError(w, http.StatusBadRequest,
			"สถานะไม่ถูกต้อง — ใช้ approved หรือ rejected เท่านั้น", "invalid_status")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	if existing.Status != models.MoveOutPending {
		helpers.WriteError(w, http.StatusConflict,
			"คำขอนี้ถูกตัดสินใจไปแล้ว (สถานะปัจจุบัน: "+string(existing.Status)+")",
			"already_decided")
		return
	}

	// Optimistic: mark the request first; sync the room only on approve.
	updated, err := c.Requests.UpdateStatus(ctx, ownerID, id, req.Status, strings.TrimSpace(req.OwnerNote))
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError,
			"อัปเดตคำขอไม่สำเร็จ", "update_failed")
		return
	}

	if req.Status == models.MoveOutApproved {
		// Best-effort room sync. If parse fails or update errors, log but
		// don't roll back — the owner intent (approval) is recorded; they
		// can adjust the room date manually if needed.
		if t, parseErr := time.Parse("2006-01-02", existing.RequestedDate); parseErr == nil {
			_, _ = c.Rooms.UpdateOwned(ctx, ownerID, existing.RoomID,
				bson.M{"move_out_at": t.UTC()}, nil)
		}
	}

	// Notify the tenant via LINE in the background. Doing it synchronously
	// would add 1-3s of latency to the owner's approve/reject click; the
	// notification is informational (tenant can also see the status via
	// "ขอดูคำขอ" in chat) so async is fine.
	go c.notifyTenantOfDecision(updated)

	helpers.WriteJSON(w, http.StatusOK, map[string]interface{}{"request": updated})
}

// notifyTenantOfDecision pushes a LINE message to the tenant who submitted
// the request, telling them the outcome. Best-effort: errors are logged
// but never roll back the decision.
func (c *MoveOutRequestController) notifyTenantOfDecision(req *models.MoveOutRequest) {
	if c.LineSettings == nil || req == nil || req.LineUserID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	settings, err := c.LineSettings.GetByApartment(ctx, req.OwnerID, req.ApartmentID)
	if err != nil || settings == nil || strings.TrimSpace(settings.ChannelAccessToken) == "" {
		// Apartment doesn't have LINE configured; nothing we can do.
		return
	}

	text := buildMoveOutDecisionMessage(req)
	if text == "" {
		return
	}
	client := helpers.NewLineClient(settings.ChannelAccessToken)
	if err := client.Push(ctx, req.LineUserID, []helpers.LineMessage{helpers.LineTextMessage(text)}); err != nil {
		// Log but don't fail. Common cause: tenant blocked the bot.
		// Decision is already recorded; they can see the status next time
		// they ask the AI.
		fmt.Printf("move-out notify failed: apartment=%s line=%s status=%s err=%v\n",
			req.ApartmentID.Hex(), req.LineUserID, req.Status, err)
	}
}

// buildMoveOutDecisionMessage formats the Thai-language notification.
// Returns empty string for unsupported statuses (e.g. cancelled, which
// the tenant initiated themselves and doesn't need a self-notification).
func buildMoveOutDecisionMessage(req *models.MoveOutRequest) string {
	dateText := req.RequestedDate
	if t, err := time.Parse("2006-01-02", req.RequestedDate); err == nil {
		dateText = formatThaiDateMoveOut(t)
	}

	var b strings.Builder
	switch req.Status {
	case models.MoveOutApproved:
		b.WriteString("✅ คำขอย้ายออกของคุณได้รับการอนุมัติแล้วค่ะ\n\n")
		b.WriteString("- ห้อง ")
		b.WriteString(req.RoomNumber)
		b.WriteString("\n- วันย้ายออก: ")
		b.WriteString(dateText)
		if note := strings.TrimSpace(req.OwnerNote); note != "" {
			b.WriteString("\n\nหมายเหตุจากเจ้าของหอ:\n")
			b.WriteString(note)
		}
		b.WriteString("\n\nหากมีคำถามเพิ่มเติม ติดต่อผู้จัดการหอได้เลยค่ะ")

	case models.MoveOutRejected:
		b.WriteString("❌ คำขอย้ายออกของคุณไม่ได้รับการอนุมัติค่ะ\n\n")
		b.WriteString("- ห้อง ")
		b.WriteString(req.RoomNumber)
		b.WriteString("\n- วันที่ขอ: ")
		b.WriteString(dateText)
		if note := strings.TrimSpace(req.OwnerNote); note != "" {
			b.WriteString("\n\nเหตุผลจากเจ้าของหอ:\n")
			b.WriteString(note)
		}
		b.WriteString("\n\nหากต้องการสอบถามเพิ่มเติม กรุณาติดต่อผู้จัดการหอโดยตรงนะคะ 🙏")

	default:
		// Pending → no-op (just submitted).
		// Cancelled → tenant cancelled themselves; no need to notify them.
		return ""
	}
	return b.String()
}

// formatThaiDateMoveOut renders a Buddhist-calendar date string. Local to
// this controller to avoid pulling the AI handler's helper across files.
func formatThaiDateMoveOut(t time.Time) string {
	months := []string{
		"มกราคม", "กุมภาพันธ์", "มีนาคม", "เมษายน",
		"พฤษภาคม", "มิถุนายน", "กรกฎาคม", "สิงหาคม",
		"กันยายน", "ตุลาคม", "พฤศจิกายน", "ธันวาคม",
	}
	m := int(t.Month())
	if m < 1 || m > 12 {
		return t.Format("2006-01-02")
	}
	return fmt.Sprintf("%d %s %d", t.Day(), months[m-1], t.Year()+543)
}

// resolveApartment is the controller's gateway to the authz chokepoint.
// Returns the APARTMENT'S OWNER user ID (NOT the requester's) so all
// downstream repo calls (which still filter by owner_id) match data
// regardless of whether the requester is the founder or a member —
// members' actions effectively act on behalf of the apartment's
// principal user.
//
// When c.Authz is nil we fall back to the legacy owner-only path so the
// controller still functions in isolation (e.g. tests).
func (c *MoveOutRequestController) resolveApartment(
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
				helpers.WriteError(w, http.StatusNotFound,
					"ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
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
		helpers.WriteError(w, http.StatusNotFound,
			"ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
		return bson.ObjectID{}, bson.ObjectID{}, false
	}
	return requesterID, apartmentID, true
}

// resolveMoveOutAccess is the chokepoint for move-out-request endpoints
// that take /move-out-requests/{id} (no apartmentId in the path). It:
//
//  1. Loads the request unscoped to discover its apartment_id
//  2. Runs the apartment chokepoint authz against (requester, apartment_id)
//  3. Returns (apartmentOwnerID, request, true) on success
//
// Like resolveApartment, the returned ownerID is the APARTMENT'S
// principal user — so downstream owner-scoped repo calls work for
// members too. Returns false (and writes the response) on auth fail.
func (c *MoveOutRequestController) resolveMoveOutAccess(
	w http.ResponseWriter, r *http.Request, requestID bson.ObjectID,
) (bson.ObjectID, *models.MoveOutRequest, bool) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return bson.ObjectID{}, nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	req, err := c.Requests.GetByIDUnscoped(ctx, requestID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบคำขอนี้", "not_found")
			return bson.ObjectID{}, nil, false
		}
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดคำขอไม่สำเร็จ", "load_failed")
		return bson.ObjectID{}, nil, false
	}

	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, req.ApartmentID)
		if err != nil {
			if errors.Is(err, helpers.ErrApartmentNotFound) || errors.Is(err, helpers.ErrForbidden) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบคำขอนี้", "not_found")
				return bson.ObjectID{}, nil, false
			}
			log.Printf("authz error move_out_request=%s apartment=%s requester=%s: %v",
				requestID.Hex(), req.ApartmentID.Hex(), requesterID.Hex(), err)
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return bson.ObjectID{}, nil, false
		}
		return decision.OwnerUserID, req, true
	}

	// Legacy fallback: req.OwnerID must match the requester.
	if req.OwnerID != requesterID {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบคำขอนี้", "not_found")
		return bson.ObjectID{}, nil, false
	}
	return requesterID, req, true
}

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

// DueDateChangeRequestController serves the owner-side queue for tenant
// requests to move a bill's due date (captured by the LINE AI). Approving
// rewrites the bill's due_date so the live-computed late penalty resets to the
// new date; rejecting changes nothing. Both notify the tenant via LINE.
type DueDateChangeRequestController struct {
	Requests     *repositories.DueDateChangeRequestRepository
	Apartments   *repositories.ApartmentRepository
	Bills        *repositories.BillRepository
	LineSettings *repositories.ApartmentLineSettingsRepository
	Authz        *helpers.ApartmentAuthz
}

func NewDueDateChangeRequestController(
	requests *repositories.DueDateChangeRequestRepository,
	apartments *repositories.ApartmentRepository,
	bills *repositories.BillRepository,
	lineSettings *repositories.ApartmentLineSettingsRepository,
) *DueDateChangeRequestController {
	return &DueDateChangeRequestController{
		Requests:     requests,
		Apartments:   apartments,
		Bills:        bills,
		LineSettings: lineSettings,
	}
}

// List — GET /api/apartments/{apartmentId}/due-date-requests?status=pending
func (c *DueDateChangeRequestController) List(w http.ResponseWriter, r *http.Request) {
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
			"โหลดคำขอเลื่อนวันชำระไม่สำเร็จ", "list_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]interface{}{"items": items})
}

// UpdateStatus — PATCH /api/due-date-requests/{id}/status
//
// Body: { "status": "approved" | "rejected", "ownerNote": "..." (optional) }
// Approving rewrites the targeted bill's due date.
func (c *DueDateChangeRequestController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสคำขอไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, existing, ok := c.resolveAccess(w, r, id)
	if !ok {
		return
	}

	var req models.UpdateDueDateChangeStatusRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	switch req.Status {
	case models.DueDateChangeApproved, models.DueDateChangeRejected:
		// ok
	default:
		helpers.WriteError(w, http.StatusBadRequest,
			"สถานะไม่ถูกต้อง — ใช้ approved หรือ rejected เท่านั้น", "invalid_status")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	if existing.Status != models.DueDateChangePending {
		helpers.WriteError(w, http.StatusConflict,
			"คำขอนี้ถูกตัดสินใจไปแล้ว", "already_decided")
		return
	}

	// On approve, rewrite the bill's due date FIRST. If that fails we don't
	// record the approval — keeps the request + bill consistent.
	if req.Status == models.DueDateChangeApproved {
		if _, err := c.Bills.UpdateDueDate(ctx, ownerID, existing.BillID, existing.RequestedDate); err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				helpers.WriteError(w, http.StatusConflict,
					"ไม่พบบิลที่อ้างถึงแล้ว — อาจถูกลบหรือยกเลิกไป", "bill_gone")
				return
			}
			helpers.WriteError(w, http.StatusInternalServerError,
				"เลื่อนวันครบกำหนดของบิลไม่สำเร็จ", "due_date_update_failed")
			return
		}
	}

	updated, err := c.Requests.UpdateStatus(ctx, ownerID, id, req.Status, strings.TrimSpace(req.OwnerNote))
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "อัปเดตคำขอไม่สำเร็จ", "update_failed")
		return
	}

	go c.notifyTenantOfDecision(updated)

	helpers.WriteJSON(w, http.StatusOK, map[string]interface{}{"request": updated})
}

// notifyTenantOfDecision pushes the outcome to the tenant via LINE. Best-effort.
func (c *DueDateChangeRequestController) notifyTenantOfDecision(req *models.DueDateChangeRequest) {
	if c.LineSettings == nil || req == nil || req.LineUserID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	settings, err := c.LineSettings.GetByApartment(ctx, req.OwnerID, req.ApartmentID)
	if err != nil || settings == nil || strings.TrimSpace(settings.ChannelAccessToken) == "" {
		return
	}

	dateText := req.RequestedDate
	if t, perr := time.Parse("2006-01-02", req.RequestedDate); perr == nil {
		dateText = formatThaiDateMoveOut(t)
	}

	var text string
	switch req.Status {
	case models.DueDateChangeApproved:
		text = "✅ อนุมัติเลื่อนวันชำระแล้วค่ะ\n\n- ห้อง " + req.RoomNumber +
			"\n- วันครบกำหนดใหม่: " + dateText +
			"\n\nชำระภายในวันดังกล่าวจะไม่มีค่าปรับนะคะ 🙏"
		if note := strings.TrimSpace(req.OwnerNote); note != "" {
			text += "\n\nหมายเหตุจากเจ้าของหอ:\n" + note
		}
		// Quota + penalty appendix (best-effort): once the month's approved
		// quota is used up, say so now — and spell out the late fee — so the
		// tenant isn't surprised when the AI refuses a second request.
		if quotaNote := c.buildQuotaAppendix(ctx, req, dateText); quotaNote != "" {
			text += quotaNote
		}
	case models.DueDateChangeRejected:
		text = "❌ คำขอเลื่อนวันชำระไม่ได้รับการอนุมัติค่ะ\n\n- ห้อง " + req.RoomNumber +
			"\n- วันครบกำหนดเดิม: " + req.CurrentDueDate
		if note := strings.TrimSpace(req.OwnerNote); note != "" {
			text += "\n\nเหตุผลจากเจ้าของหอ:\n" + note
		}
		text += "\n\nหากต้องการสอบถามเพิ่มเติม ติดต่อผู้จัดการหอได้เลยนะคะ 🙏"
	default:
		return
	}

	client := helpers.NewLineClient(settings.ChannelAccessToken)
	if err := client.Push(ctx, req.LineUserID, []helpers.LineMessage{helpers.LineTextMessage(text)}); err != nil {
		fmt.Printf("due-date notify failed apartment=%s line=%s status=%s err=%v\n",
			req.ApartmentID.Hex(), req.LineUserID, req.Status, err)
	}
}

// buildQuotaAppendix returns the "quota used up + late fee" postscript for an
// approval notification, or "" when the tenant still has quota left (or the
// lookups fail — this is a courtesy line, never a blocker). Runs after the
// approval is persisted, so the count includes the request just granted.
func (c *DueDateChangeRequestController) buildQuotaAppendix(
	ctx context.Context, req *models.DueDateChangeRequest, newDueText string,
) string {
	if c.Apartments == nil || c.Requests == nil {
		return ""
	}
	apt, err := c.Apartments.GetOwned(ctx, req.OwnerID, req.ApartmentID)
	if err != nil || apt == nil {
		return ""
	}
	limit := apt.EffectiveDueDateChangeLimit()
	if limit <= 0 {
		return ""
	}
	approved, err := c.Requests.CountApprovedForPeriod(
		ctx, req.OwnerID, req.RoomID, req.BillYear, req.BillMonth)
	if err != nil || approved < int64(limit) {
		return ""
	}

	out := fmt.Sprintf("\n\n⚠️ สิทธิ์ขอเลื่อนวันชำระของเดือนนี้ใช้ครบแล้ว (%d/%d ครั้ง) จะไม่สามารถขอเลื่อนได้อีกในเดือนนี้",
		approved, limit)

	// Late-fee reminder: prefer the bill's penalty snapshot, fall back to
	// the apartment's live setting for legacy bills without one.
	penaltyPerDay := 0.0
	penaltyOn := false
	if c.Bills != nil {
		if bill, berr := c.Bills.GetByID(ctx, req.OwnerID, req.BillID); berr == nil && bill != nil {
			penaltyPerDay, penaltyOn = bill.PenaltyPerDay, bill.PenaltyEnabled
		}
	}
	if penaltyPerDay == 0 {
		penaltyPerDay, penaltyOn = apt.PenaltyPerDay, apt.PenaltyEnabled
	}
	if penaltyOn && penaltyPerDay > 0 {
		out += fmt.Sprintf(" หากชำระหลังวันที่ %s จะมีค่าปรับวันละ %.0f บาทนะคะ", newDueText, penaltyPerDay)
	}
	return out
}

// resolveApartment gates an /apartments/{apartmentId}/... route through the
// authz chokepoint and returns the apartment's principal owner ID.
func (c *DueDateChangeRequestController) resolveApartment(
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

// resolveAccess gates a /due-date-requests/{id}/... route by loading the
// request, running authz against its apartment, and returning the apartment's
// owner ID + the loaded request.
func (c *DueDateChangeRequestController) resolveAccess(
	w http.ResponseWriter, r *http.Request, requestID bson.ObjectID,
) (bson.ObjectID, *models.DueDateChangeRequest, bool) {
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
			log.Printf("authz error due_date_request=%s apartment=%s requester=%s: %v",
				requestID.Hex(), req.ApartmentID.Hex(), requesterID.Hex(), err)
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return bson.ObjectID{}, nil, false
		}
		return decision.OwnerUserID, req, true
	}

	if req.OwnerID != requesterID {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบคำขอนี้", "not_found")
		return bson.ObjectID{}, nil, false
	}
	return requesterID, req, true
}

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

// MaintenanceRequestController serves the owner-side endpoints for the
// tenant-initiated maintenance queue: list, work the status through
// (in_progress → done / rejected), and stream attached photos. Tenant-side
// creation happens in the LINE AI handler + webhook, never via HTTP.
type MaintenanceRequestController struct {
	Requests     *repositories.MaintenanceRequestRepository
	Attachments  *repositories.MaintenanceAttachmentRepository
	Apartments   *repositories.ApartmentRepository
	LineSettings *repositories.ApartmentLineSettingsRepository
	Authz        *helpers.ApartmentAuthz
}

func NewMaintenanceRequestController(
	requests *repositories.MaintenanceRequestRepository,
	attachments *repositories.MaintenanceAttachmentRepository,
	apartments *repositories.ApartmentRepository,
	lineSettings *repositories.ApartmentLineSettingsRepository,
) *MaintenanceRequestController {
	return &MaintenanceRequestController{
		Requests:     requests,
		Attachments:  attachments,
		Apartments:   apartments,
		LineSettings: lineSettings,
	}
}

// List — GET /api/apartments/{apartmentId}/maintenance-requests?status=pending
// status: pending | in_progress | done | rejected | cancelled | all.
func (c *MaintenanceRequestController) List(w http.ResponseWriter, r *http.Request) {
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
			"โหลดรายการแจ้งซ่อมไม่สำเร็จ", "list_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]interface{}{"items": items})
}

// UpdateStatus — PATCH /api/maintenance-requests/{id}/status
// Body: { "status": "in_progress" | "done" | "rejected", "ownerNote": "..." }
func (c *MaintenanceRequestController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสคำขอไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, existing, ok := c.resolveMaintenanceAccess(w, r, id)
	if !ok {
		return
	}

	var req models.UpdateMaintenanceRequestStatusRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	switch req.Status {
	case models.MaintInProgress, models.MaintDone, models.MaintRejected:
		// ok
	default:
		helpers.WriteError(w, http.StatusBadRequest,
			"สถานะไม่ถูกต้อง — ใช้ in_progress, done หรือ rejected", "invalid_status")
		return
	}

	// Terminal/cancelled requests can't be re-actioned.
	if !models.IsOpenMaintenanceStatus(existing.Status) {
		helpers.WriteError(w, http.StatusConflict,
			"คำขอนี้ปิดไปแล้ว (สถานะปัจจุบัน: "+string(existing.Status)+")",
			"already_closed")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	updated, err := c.Requests.UpdateStatus(ctx, ownerID, id, req.Status, strings.TrimSpace(req.OwnerNote))
	if errors.Is(err, repositories.ErrNotFound) {
		// Atomic status guard lost the race — already closed by someone else.
		helpers.WriteError(w, http.StatusConflict,
			"คำขอนี้ถูกปิดไปแล้ว (อาจถูกอัปเดตจากอีกหน้าจอ)", "already_closed")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "อัปเดตคำขอไม่สำเร็จ", "update_failed")
		return
	}

	go c.notifyTenantOfDecision(updated)
	helpers.WriteJSON(w, http.StatusOK, map[string]interface{}{"request": updated})
}

// ListImages — GET /api/maintenance-requests/{id}/images
// Returns photo metadata (id + mime + createdAt); bytes via the {attId} route.
func (c *MaintenanceRequestController) ListImages(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสคำขอไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, _, ok := c.resolveMaintenanceAccess(w, r, id)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	atts, err := c.Attachments.ListByRequest(ctx, ownerID, id)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดรูปไม่สำเร็จ", "list_images_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]interface{}{"images": atts})
}

// Image — GET /api/maintenance-requests/{id}/images/{attId}
// Streams a single photo's bytes (owner-scoped). Private cache.
func (c *MaintenanceRequestController) Image(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสคำขอไม่ถูกต้อง", "invalid_id")
		return
	}
	attID, ok := parseObjectIDPath(r, "attId")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสรูปไม่ถูกต้อง", "invalid_att_id")
		return
	}
	ownerID, _, ok := c.resolveMaintenanceAccess(w, r, id)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	att, err := c.Attachments.GetOwned(ctx, ownerID, attID)
	if err != nil || att.MaintenanceRequestID != id {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบรูปนี้", "not_found")
		return
	}
	mime := att.MimeType
	if mime == "" {
		mime = "application/octet-stream"
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(att.Data)
}

// notifyTenantOfDecision pushes a LINE status update to the tenant.
func (c *MaintenanceRequestController) notifyTenantOfDecision(req *models.MaintenanceRequest) {
	if c.LineSettings == nil || req == nil || req.LineUserID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	settings, err := c.LineSettings.GetByApartment(ctx, req.OwnerID, req.ApartmentID)
	if err != nil || settings == nil || strings.TrimSpace(settings.ChannelAccessToken) == "" {
		return
	}
	text := buildMaintenanceDecisionMessage(req)
	if text == "" {
		return
	}
	client := helpers.NewLineClient(settings.ChannelAccessToken)
	if err := client.Push(ctx, req.LineUserID, []helpers.LineMessage{helpers.LineTextMessage(text)}); err != nil {
		log.Printf("maintenance notify failed: apartment=%s line=%s status=%s err=%v",
			req.ApartmentID.Hex(), req.LineUserID, req.Status, err)
	}
}

func buildMaintenanceDecisionMessage(req *models.MaintenanceRequest) string {
	var b strings.Builder
	switch req.Status {
	case models.MaintInProgress:
		b.WriteString("🛠️ เรื่องแจ้งซ่อมของคุณกำลังดำเนินการแล้วค่ะ\n\n- ห้อง ")
		b.WriteString(req.RoomNumber)
		if req.Description != "" {
			b.WriteString("\n- เรื่อง: ")
			b.WriteString(req.Description)
		}
	case models.MaintDone:
		b.WriteString("✅ เรื่องแจ้งซ่อมของคุณดำเนินการเสร็จแล้วค่ะ\n\n- ห้อง ")
		b.WriteString(req.RoomNumber)
		if req.Description != "" {
			b.WriteString("\n- เรื่อง: ")
			b.WriteString(req.Description)
		}
	case models.MaintRejected:
		b.WriteString("❌ เรื่องแจ้งซ่อมของคุณยังไม่สามารถดำเนินการได้ค่ะ\n\n- ห้อง ")
		b.WriteString(req.RoomNumber)
	default:
		return ""
	}
	if note := strings.TrimSpace(req.OwnerNote); note != "" {
		b.WriteString("\n\nหมายเหตุจากเจ้าของหอ:\n")
		b.WriteString(note)
	}
	b.WriteString("\n\nหากมีคำถามเพิ่มเติม สอบถามได้เลยค่ะ 🙏")
	return b.String()
}

// resolveApartment — gateway to the authz chokepoint for apartment-scoped
// endpoints. Returns the apartment's OWNER user id (works for members too).
func (c *MaintenanceRequestController) resolveApartment(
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

// resolveMaintenanceAccess — authz chokepoint for /maintenance-requests/{id}
// endpoints (no apartmentId in path). Loads the request unscoped, authorizes
// against its apartment, returns the apartment's owner id + the request.
func (c *MaintenanceRequestController) resolveMaintenanceAccess(
	w http.ResponseWriter, r *http.Request, requestID bson.ObjectID,
) (bson.ObjectID, *models.MaintenanceRequest, bool) {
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
			log.Printf("authz error maintenance_request=%s apartment=%s requester=%s: %v",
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

package controllers

import (
	"context"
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
type MoveOutRequestController struct {
	Requests   *repositories.MoveOutRequestRepository
	Apartments *repositories.ApartmentRepository
	Rooms      *repositories.RoomRepository
}

func NewMoveOutRequestController(
	requests *repositories.MoveOutRequestRepository,
	apartments *repositories.ApartmentRepository,
	rooms *repositories.RoomRepository,
) *MoveOutRequestController {
	return &MoveOutRequestController{
		Requests:   requests,
		Apartments: apartments,
		Rooms:      rooms,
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
	ownerID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสคำขอไม่ถูกต้อง", "invalid_id")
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

	// Fetch existing so we can validate it's still pending and grab the
	// roomID/date for the sync step.
	existing, err := c.Requests.Get(ctx, ownerID, id)
	if err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบคำขอนี้", "not_found")
		return
	}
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

	helpers.WriteJSON(w, http.StatusOK, map[string]interface{}{"request": updated})
}

func (c *MoveOutRequestController) resolveApartment(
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
		helpers.WriteError(w, http.StatusNotFound,
			"ไม่พบหอพัก หรือคุณไม่ใช่เจ้าของ", "not_found")
		return bson.ObjectID{}, bson.ObjectID{}, false
	}
	return ownerID, apartmentID, true
}

package controllers

import (
	"context"
	"net/http"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/repositories"
)

// PendingCountsController serves the "needs your attention" numbers the sidebar
// renders as badges.
//
// It exists because those queues were invisible: a tenant's slip could sit in
// ตรวจสอบสลิป for days with nothing anywhere in the UI hinting at it — the owner
// only found out by opening the page on a hunch. Same for tenant requests.
//
// One endpoint, plain CountDocuments per queue, so the badge costs a fraction of
// what loading the four underlying lists would.
type PendingCountsController struct {
	Slips       *repositories.SlipVerificationRepository
	MoveOuts    *repositories.MoveOutRequestRepository
	DueDates    *repositories.DueDateChangeRequestRepository
	Maintenance *repositories.MaintenanceRequestRepository
	Authz       *helpers.ApartmentAuthz
}

func NewPendingCountsController(
	slips *repositories.SlipVerificationRepository,
	moveOuts *repositories.MoveOutRequestRepository,
	dueDates *repositories.DueDateChangeRequestRepository,
	maintenance *repositories.MaintenanceRequestRepository,
) *PendingCountsController {
	return &PendingCountsController{
		Slips: slips, MoveOuts: moveOuts, DueDates: dueDates, Maintenance: maintenance,
	}
}

type pendingCountsResponse struct {
	// SlipReviews — slips the automated pipeline couldn't settle.
	SlipReviews int64 `json:"slipReviews"`
	// TenantRequests — move-out + due-date-change + maintenance, summed, because
	// the sidebar shows them under one "คำขอผู้เช่า" entry.
	TenantRequests int64 `json:"tenantRequests"`
}

// Get — GET /api/apartments/{apartmentId}/pending-counts
//
// Best-effort per queue: a failing count reports 0 rather than failing the whole
// response. A badge is a hint, and losing it must never break the sidebar.
func (c *PendingCountsController) Get(w http.ResponseWriter, r *http.Request) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	apartmentID, ok := parseObjectIDPath(r, "apartmentId")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสหอพักไม่ถูกต้อง", "invalid_id")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	// Same authz chokepoint as every other apartment-scoped read: the counts
	// must never leak the existence of an apartment the requester can't see.
	ownerID := requesterID
	if c.Authz != nil {
		decision, aErr := c.Authz.Authorize(ctx, requesterID, apartmentID)
		if aErr != nil {
			helpers.WriteError(w, http.StatusNotFound,
				"ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
			return
		}
		ownerID = decision.OwnerUserID
	}

	out := pendingCountsResponse{}

	if c.Slips != nil {
		// Reuse the review queue's own status list so the badge and the page
		// can never disagree about what still needs a decision.
		if n, cErr := c.Slips.CountForReview(ctx, ownerID, apartmentID, slipReviewPending); cErr == nil {
			out.SlipReviews = n
		}
	}
	for _, count := range []func(context.Context, bson.ObjectID, bson.ObjectID) (int64, error){
		c.moveOutCount, c.dueDateCount, c.maintenanceCount,
	} {
		if n, cErr := count(ctx, ownerID, apartmentID); cErr == nil {
			out.TenantRequests += n
		}
	}

	helpers.WriteJSON(w, http.StatusOK, out)
}

func (c *PendingCountsController) moveOutCount(ctx context.Context, o, a bson.ObjectID) (int64, error) {
	if c.MoveOuts == nil {
		return 0, nil
	}
	return c.MoveOuts.CountPendingByApartment(ctx, o, a)
}

func (c *PendingCountsController) dueDateCount(ctx context.Context, o, a bson.ObjectID) (int64, error) {
	if c.DueDates == nil {
		return 0, nil
	}
	return c.DueDates.CountPendingByApartment(ctx, o, a)
}

func (c *PendingCountsController) maintenanceCount(ctx context.Context, o, a bson.ObjectID) (int64, error) {
	if c.Maintenance == nil {
		return 0, nil
	}
	return c.Maintenance.CountPendingByApartment(ctx, o, a)
}

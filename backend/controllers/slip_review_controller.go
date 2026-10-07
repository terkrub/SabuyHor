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

// SlipReviewController serves the owner-side manual-approval queue for tenant
// slips that the automated EasySlip pipeline couldn't settle: verification
// failed, the amount didn't match a bill, or it was paid to the wrong account.
// The owner sees the slip image + extracted info and either approves (marks the
// chosen bill(s) paid), rejects (tells the tenant it failed), or closes it
// (clears the queue silently for a payment already settled by hand). Approve
// and reject notify the tenant via LINE; close deliberately does not.
type SlipReviewController struct {
	Slips        *repositories.SlipVerificationRepository
	Bills        *repositories.BillRepository
	Finance      *repositories.FinanceRepository
	Rooms        *repositories.RoomRepository
	LineSettings *repositories.ApartmentLineSettingsRepository
	Apartments   *repositories.ApartmentRepository
	// Authz is the multi-user chokepoint (Owner / CoOwner / Manager). Wired
	// from main.go; nil falls back to legacy owner-only.
	Authz *helpers.ApartmentAuthz
}

func NewSlipReviewController(
	slips *repositories.SlipVerificationRepository,
	bills *repositories.BillRepository,
	finance *repositories.FinanceRepository,
	rooms *repositories.RoomRepository,
	lineSettings *repositories.ApartmentLineSettingsRepository,
	apartments *repositories.ApartmentRepository,
) *SlipReviewController {
	return &SlipReviewController{
		Slips:        slips,
		Bills:        bills,
		Finance:      finance,
		Rooms:        rooms,
		LineSettings: lineSettings,
		Apartments:   apartments,
	}
}

// Slips that still need an owner decision.
var slipReviewPending = []models.SlipVerificationStatus{
	models.SlipVerifiedUnmatched,
	models.SlipVerifiedWrongReceiver,
	models.SlipFailedFinal,
	// A partial credit took real money but left the bill open — the owner has
	// to decide whether to chase the residual, so it belongs in the queue that
	// asks for a decision, not in "ดำเนินการแล้ว".
	models.SlipPartialCredit,
}

// Slips that are settled — auto-verified by EasySlip, or resolved by the
// owner. Shown under the "ดำเนินการแล้ว" tab.
var slipReviewResolved = []models.SlipVerificationStatus{
	models.SlipVerifiedPaid,
	models.SlipManuallyApproved,
	models.SlipDismissed,
	models.SlipClosed,
	models.SlipDuplicate,
}

func isSlipReviewPending(s models.SlipVerificationStatus) bool {
	for _, st := range slipReviewPending {
		if s == st {
			return true
		}
	}
	return false
}

// slipReviewResponse decorates a verification with the room context + the
// room's current pending bills so the UI can render the card and offer a bill
// picker on approve — all in one round trip.
type slipReviewResponse struct {
	*models.SlipVerification
	RoomNumber   string                  `json:"roomNumber"`
	TenantName   string                  `json:"tenantName"`
	PendingBills []SlipDryRunMatchedBill `json:"pendingBills"`
}

// List — GET /api/apartments/{apartmentId}/slip-reviews?status=pending|resolved|all
//
// Defaults to "pending" (the slips that still need a decision).
func (c *SlipReviewController) List(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}

	var statuses []models.SlipVerificationStatus
	switch strings.TrimSpace(r.URL.Query().Get("status")) {
	case "resolved":
		statuses = slipReviewResolved
	case "all":
		statuses = append(append([]models.SlipVerificationStatus{}, slipReviewPending...), slipReviewResolved...)
	default:
		statuses = slipReviewPending
	}

	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	rows, err := c.Slips.ListForReview(ctx, ownerID, apartmentID, statuses, 100)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดรายการสลิปไม่สำเร็จ", "list_failed")
		return
	}

	now := time.Now()
	// Apartment penalty fallback for legacy bills — the picker must price
	// bills the way the tenant was billed (same rule as the live matcher).
	var apt *models.Apartment
	if c.Apartments != nil {
		apt, _ = c.Apartments.GetOwned(ctx, ownerID, apartmentID)
	}
	items := make([]slipReviewResponse, 0, len(rows))
	for i := range rows {
		row := rows[i]
		item := slipReviewResponse{SlipVerification: &row, PendingBills: []SlipDryRunMatchedBill{}}

		if rm, err := c.Rooms.GetOwned(ctx, ownerID, row.RoomID); err == nil && rm != nil {
			item.RoomNumber = rm.Number
			item.TenantName = rm.TenantName
		}
		// The room's still-pending bills become the approve picker options.
		if pending, err := c.Bills.ListByRoom(ctx, ownerID, row.RoomID, "pending", 24); err == nil {
			for _, b := range pending {
				item.PendingBills = append(item.PendingBills, toMatched(b, billPenaltyNow(&b, apt, now)))
			}
		}
		items = append(items, item)
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]interface{}{"items": items})
}

// Image — GET /api/apartments/{apartmentId}/slip-reviews/{id}/image
//
// Streams the stored slip image so the owner can eyeball it. Owner-scoped via
// the apartment chokepoint; the frontend fetches it with the bearer token and
// renders it as a blob URL.
func (c *SlipReviewController) Image(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสสลิปไม่ถูกต้อง", "invalid_id")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	row, err := c.Slips.GetOwned(ctx, ownerID, id)
	if err != nil || row.ApartmentID != apartmentID || len(row.SlipImageData) == 0 {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบภาพสลิป", "not_found")
		return
	}

	mime := row.SlipImageMime
	if mime == "" {
		mime = "image/jpeg"
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=300")
	_, _ = w.Write(row.SlipImageData)
}

// Approve — POST /api/slip-reviews/{id}/approve  body: { "billIds": ["..."] }
//
// Marks each selected bill paid (syncing its finance entry) and records the
// slip as manually approved, then notifies the tenant.
func (c *SlipReviewController) Approve(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสสลิปไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, slip, ok := c.resolveSlipAccess(w, r, id)
	if !ok {
		return
	}

	var req struct {
		BillIDs []string `json:"billIds"`
	}
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	if !isSlipReviewPending(slip.Status) {
		helpers.WriteError(w, http.StatusConflict,
			"สลิปนี้ถูกตัดสินใจไปแล้ว", "already_decided")
		return
	}
	if len(req.BillIDs) == 0 {
		helpers.WriteError(w, http.StatusBadRequest,
			"กรุณาเลือกบิลอย่างน้อย 1 รายการ", "no_bills")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Duplicate guard: refuse to approve a re-sent slip whose payment was already
	// credited — one payment must never close a second bill. The owner can
	// reject it instead.
	//
	// Matches on transRef OR the slip's QR payload. transRef alone was not
	// enough: it is EMPTY whenever verification failed before EasySlip read it,
	// and such a row was therefore invisible to the guard — production had one
	// payment as three rows (one credited, one with no transRef), so approving
	// the transRef-less one would have credited the same money twice.
	//
	// Fails CLOSED: a Mongo error used to be swallowed by `derr == nil && dup`,
	// silently disabling the guard at the exact moment money is about to move.
	dup, derr := c.Slips.HasCreditedDuplicate(
		ctx, ownerID, slip.ApartmentID, slip.TransRef, slip.QRPayload, slip.ID)
	if derr != nil {
		log.Printf("slip approve dedupe-check error slip=%s: %v", slip.ID.Hex(), derr)
		helpers.WriteError(w, http.StatusServiceUnavailable,
			"ตรวจสอบสลิปซ้ำไม่สำเร็จ กรุณาลองใหม่", "duplicate_check_failed")
		return
	}
	if dup {
		helpers.WriteError(w, http.StatusConflict,
			"สลิปนี้ซ้ำกับรายการที่ยืนยันไปแล้ว — ไม่สามารถอนุมัติซ้ำได้", "duplicate_slip")
		return
	}

	// Defense in depth: only the slip's OWN room's pending bills are valid
	// targets. Combined with the owner-scoped UpdateStatus, this makes it
	// impossible for a forged billId to credit a bill from another room or
	// apartment — approving a slip can never reach beyond its own room.
	roomBills, err := c.Bills.ListByRoom(ctx, ownerID, slip.RoomID, "pending", 24)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดบิลของห้องไม่สำเร็จ", "load_bills_failed")
		return
	}
	validBill := make(map[string]bool, len(roomBills))
	for _, b := range roomBills {
		validBill[b.ID.Hex()] = true
	}

	// Build the target set first (valid hex + belongs to this room), failing
	// fast if nothing valid remains.
	targets := make([]bson.ObjectID, 0, len(req.BillIDs))
	for _, hex := range req.BillIDs {
		h := strings.TrimSpace(hex)
		if !validBill[h] {
			continue // not a pending bill of this slip's room — reject
		}
		if oid, e := bson.ObjectIDFromHex(h); e == nil {
			targets = append(targets, oid)
		}
	}
	if len(targets) == 0 {
		helpers.WriteError(w, http.StatusBadRequest,
			"ไม่มีบิลที่ถูกต้องสำหรับห้องนี้", "no_valid_bills")
		return
	}

	// Mark each target paid + sync its finance entry. Fail-fast: if any bill
	// errors we abort BEFORE finalizing the slip, leaving it pending so the
	// owner can retry — never a half-approved state with a misleading notify.
	// UpdateStatus is owner-scoped and idempotent on an already-paid bill.
	paidIDs := make([]bson.ObjectID, 0, len(targets))
	for _, billID := range targets {
		updated, err := c.Bills.UpdateStatus(ctx, ownerID, billID, models.BillStatusPaid)
		if err != nil {
			log.Printf("slip approve mark-paid error bill=%s: %v", billID.Hex(), err)
			helpers.WriteError(w, http.StatusInternalServerError,
				"ทำเครื่องหมายชำระไม่สำเร็จ", "mark_paid_failed")
			return
		}
		paidIDs = append(paidIDs, updated.ID)
		// Full sync, not status alone: the ledger must record what was actually
		// owed INCLUDING any late penalty. See finance_sync.go.
		syncBillFinance(ctx, c.Finance, ownerID, updated, time.Now().UTC())
	}

	// Atomically claim the slip: the conditional update only applies while the
	// slip is still in a review-pending state, so two concurrent approves can't
	// both win — the loser gets a clean 409 and never re-notifies the tenant.
	now := time.Now().UTC()
	claimed, err := c.Slips.ResolveIfPending(ctx, ownerID, id, bson.M{
		"status":        models.SlipManuallyApproved,
		"paid_bill_ids": paidIDs,
		"decided_at":    now,
		"settled_at":    now,
		"verify_reason": "manual_approved",
	})
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "อัปเดตสลิปไม่สำเร็จ", "update_failed")
		return
	}
	if !claimed {
		helpers.WriteError(w, http.StatusConflict, "สลิปนี้ถูกตัดสินใจไปแล้ว", "already_decided")
		return
	}

	slip.Status = models.SlipManuallyApproved
	slip.PaidBillIDs = paidIDs
	slip.DecidedAt = &now
	go c.notifyTenant(slip, models.SlipManuallyApproved, "")

	slip.SlipImageData = nil
	helpers.WriteJSON(w, http.StatusOK, map[string]interface{}{"slip": slip})
}

// Reject — POST /api/slip-reviews/{id}/reject  body: { "note": "..." (optional) }
//
// Dismisses the slip (no bills touched) and notifies the tenant.
func (c *SlipReviewController) Reject(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสสลิปไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, slip, ok := c.resolveSlipAccess(w, r, id)
	if !ok {
		return
	}

	var req struct {
		Note string `json:"note"`
	}
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	if !isSlipReviewPending(slip.Status) {
		helpers.WriteError(w, http.StatusConflict, "สลิปนี้ถูกตัดสินใจไปแล้ว", "already_decided")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	note := strings.TrimSpace(req.Note)
	now := time.Now().UTC()
	// Atomic claim — only the request that flips the slip out of a pending
	// state wins; a concurrent reject/approve loses with a clean 409.
	claimed, err := c.Slips.ResolveIfPending(ctx, ownerID, id, bson.M{
		"status":        models.SlipDismissed,
		"decided_at":    now,
		"settled_at":    now,
		"decision_note": note,
		"verify_reason": "manual_rejected",
	})
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "อัปเดตสลิปไม่สำเร็จ", "update_failed")
		return
	}
	if !claimed {
		helpers.WriteError(w, http.StatusConflict, "สลิปนี้ถูกตัดสินใจไปแล้ว", "already_decided")
		return
	}

	slip.Status = models.SlipDismissed
	slip.DecidedAt = &now
	slip.DecisionNote = note
	go c.notifyTenant(slip, models.SlipDismissed, note)

	slip.SlipImageData = nil
	helpers.WriteJSON(w, http.StatusOK, map[string]interface{}{"slip": slip})
}

// Close — POST /api/slip-reviews/{id}/close  body: { "note": "..." (optional) }
//
// Clears a slip out of the review queue WITHOUT judging the payment. This is
// the "I already dealt with this" button: the owner settled it by hand (marked
// the bill paid, took cash, sorted it on the phone) and the row is just
// cluttering the queue.
//
// Deliberately different from Reject in two ways:
//   - the tenant is NOT notified. Rejecting tells them the slip failed and to
//     send a new one, which is exactly the wrong message when the money is
//     already accounted for.
//   - no bills are touched, same as Reject — whatever the owner did by hand
//     stands.
//
// The row is kept (not deleted) so the slip image and the tenant's proof of
// payment survive for any later dispute; it moves to the "ดำเนินการแล้ว" tab.
func (c *SlipReviewController) Close(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสสลิปไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, slip, ok := c.resolveSlipAccess(w, r, id)
	if !ok {
		return
	}

	var req struct {
		Note string `json:"note"`
	}
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	if !isSlipReviewPending(slip.Status) {
		helpers.WriteError(w, http.StatusConflict, "สลิปนี้ถูกตัดสินใจไปแล้ว", "already_decided")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	note := strings.TrimSpace(req.Note)
	now := time.Now().UTC()
	// Same atomic claim as approve/reject: only the request that flips the slip
	// out of a pending state wins, so a close racing an approve can never undo
	// the approval.
	claimed, err := c.Slips.ResolveIfPending(ctx, ownerID, id, bson.M{
		"status":        models.SlipClosed,
		"decided_at":    now,
		"settled_at":    now,
		"decision_note": note,
		"verify_reason": "manual_closed",
	})
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "อัปเดตสลิปไม่สำเร็จ", "update_failed")
		return
	}
	if !claimed {
		helpers.WriteError(w, http.StatusConflict, "สลิปนี้ถูกตัดสินใจไปแล้ว", "already_decided")
		return
	}

	slip.Status = models.SlipClosed
	slip.DecidedAt = &now
	slip.DecisionNote = note
	// No notifyTenant — see the doc comment.

	slip.SlipImageData = nil
	helpers.WriteJSON(w, http.StatusOK, map[string]interface{}{"slip": slip})
}

// notifyTenant pushes the decision to the tenant's LINE. Best-effort —
// failures are logged but never roll back the decision.
func (c *SlipReviewController) notifyTenant(
	slip *models.SlipVerification,
	decision models.SlipVerificationStatus,
	note string,
) {
	if c.LineSettings == nil || slip == nil || slip.LineUserID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	settings, err := c.LineSettings.GetByApartment(ctx, slip.OwnerID, slip.ApartmentID)
	if err != nil || settings == nil || strings.TrimSpace(settings.ChannelAccessToken) == "" {
		return
	}

	var text string
	switch decision {
	case models.SlipManuallyApproved:
		text = "✅ เจ้าของหอยืนยันการชำระเรียบร้อยแล้วค่ะ\nระบบอัปเดตสถานะบิลเป็นชำระแล้ว ขอบคุณมากนะคะ 🙏"
	case models.SlipDismissed:
		text = "สลิปที่ส่งมายังไม่สามารถยืนยันได้ค่ะ 🙏\nกรุณาส่งสลิปใหม่อีกครั้ง หรือติดต่อผู้จัดการหอโดยตรงนะคะ"
		if note != "" {
			text += "\n\nหมายเหตุจากเจ้าของหอ:\n" + note
		}
	default:
		return
	}

	client := helpers.NewLineClient(settings.ChannelAccessToken)
	if err := client.Push(ctx, slip.LineUserID, []helpers.LineMessage{helpers.LineTextMessage(text)}); err != nil {
		log.Printf("slip review notify failed apartment=%s line=%s decision=%s: %v",
			slip.ApartmentID.Hex(), slip.LineUserID, decision, err)
	}
}

// resolveApartment gates an /apartments/{apartmentId}/... route through the
// authz chokepoint and returns the apartment's principal owner ID.
func (c *SlipReviewController) resolveApartment(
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

// resolveSlipAccess gates a /slip-reviews/{id}/... route (no apartmentId in the
// path) by loading the slip, running authz against its apartment, and returning
// the apartment's principal owner ID + the loaded slip.
func (c *SlipReviewController) resolveSlipAccess(
	w http.ResponseWriter, r *http.Request, slipID bson.ObjectID,
) (bson.ObjectID, *models.SlipVerification, bool) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return bson.ObjectID{}, nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	slip, err := c.Slips.GetByID(ctx, slipID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบสลิปนี้", "not_found")
			return bson.ObjectID{}, nil, false
		}
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดสลิปไม่สำเร็จ", "load_failed")
		return bson.ObjectID{}, nil, false
	}

	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, slip.ApartmentID)
		if err != nil {
			if errors.Is(err, helpers.ErrApartmentNotFound) || errors.Is(err, helpers.ErrForbidden) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบสลิปนี้", "not_found")
				return bson.ObjectID{}, nil, false
			}
			log.Printf("authz error slip=%s apartment=%s requester=%s: %v",
				slipID.Hex(), slip.ApartmentID.Hex(), requesterID.Hex(), err)
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return bson.ObjectID{}, nil, false
		}
		return decision.OwnerUserID, slip, true
	}

	if slip.OwnerID != requesterID {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบสลิปนี้", "not_found")
		return bson.ObjectID{}, nil, false
	}
	return requesterID, slip, true
}

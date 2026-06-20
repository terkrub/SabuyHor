package controllers

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

type CreditsController struct {
	Users     *repositories.UserRepository
	CreditsTx *repositories.CreditTransactionRepository
	// AllowSelfTopup gates the dev-only Topup handler. When false (production
	// default) self-serve topup is refused so the credit economy can't be
	// bypassed via a direct API call. Wired from main.go after construction.
	AllowSelfTopup bool
}

func NewCreditsController(
	users *repositories.UserRepository,
	creditsTx *repositories.CreditTransactionRepository,
) *CreditsController {
	return &CreditsController{Users: users, CreditsTx: creditsTx}
}

// Balance returns the current user's credit balance.
func (c *CreditsController) Balance(w http.ResponseWriter, r *http.Request) {
	userID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	user, err := c.Users.FindByObjectID(ctx, userID)
	if err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบผู้ใช้", "user_not_found")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]int64{"credits": user.Credits})
}

// History returns the user's credit transactions.
func (c *CreditsController) History(w http.ResponseWriter, r *http.Request) {
	userID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	limit, _ := strconv.ParseInt(r.URL.Query().Get("limit"), 10, 64)

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	items, err := c.CreditsTx.ListByUser(ctx, userID, limit)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดประวัติเครดิตไม่สำเร็จ", "list_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// Topup adds credits to the authenticated user.
// NOTE: this is a stub for development. Replace with a real payment webhook
// (Stripe/Omise/TrueMoney/…) before going to production so users cannot
// self-top-up without paying.
func (c *CreditsController) Topup(w http.ResponseWriter, r *http.Request) {
	// Hard gate: a deployed instance must not let users mint free credits over
	// the API. Enabled only for local development (see config.AllowSelfTopup).
	if !c.AllowSelfTopup {
		helpers.WriteError(w, http.StatusForbidden,
			"การเติมเครดิตด้วยตนเองถูกปิดใช้งาน กรุณาติดต่อผู้ดูแลระบบ", "topup_disabled")
		return
	}
	userID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	var req models.TopupRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	if req.Amount <= 0 {
		helpers.WriteError(w, http.StatusBadRequest, "จำนวนเครดิตต้องมากกว่า 0", "invalid_amount")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	balance, err := c.Users.AddCredits(ctx, userID, req.Amount)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบผู้ใช้", "user_not_found")
			return
		}
		helpers.WriteError(w, http.StatusInternalServerError, "เติมเครดิตไม่สำเร็จ", "topup_failed")
		return
	}

	_ = c.CreditsTx.Record(ctx, &models.CreditTransaction{
		UserID:       userID,
		Type:         models.CreditTxTypeTopup,
		Amount:       req.Amount,
		BalanceAfter: balance,
		Reason:       req.Reason,
	})

	helpers.WriteJSON(w, http.StatusOK, map[string]int64{"credits": balance})
}

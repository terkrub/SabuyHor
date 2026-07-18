package controllers

import (
	"context"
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
	// ServiceCfg exposes the admin-configurable per-action credit charges so the
	// app UI can show the real rate instead of a hardcoded number (GET /credits/rates).
	ServiceCfg *repositories.ServiceConfigRepository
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
	now := time.Now().UTC()
	free := user.EffectiveFreeCredits(now)
	resp := map[string]any{
		"credits":     user.TotalSpendable(now), // total spendable (paid + un-expired free)
		"paidCredits": user.Credits,
		"freeCredits": free,
	}
	if free > 0 && user.FreeCreditsExpireAt != nil {
		resp["freeCreditsExpireAt"] = user.FreeCreditsExpireAt
	}
	helpers.WriteJSON(w, http.StatusOK, resp)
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

// Rates returns the per-action credit charges (admin-configurable via
// service_config) so the app UI can display the real rate instead of a
// hardcoded number. Falls back to the defaults if the config can't be loaded.
func (c *CreditsController) Rates(w http.ResponseWriter, r *http.Request) {
	cfg := models.DefaultServiceConfig()
	if c.ServiceCfg != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		if svc, err := c.ServiceCfg.Get(ctx); err == nil && svc != nil {
			cfg = *svc
		}
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]int64{
		"billCharge":             cfg.BillCharge,
		"lineSendCharge":         cfg.LineSendCharge,
		"lineSendVerifiedCharge": cfg.LineSendVerifiedCharge,
	})
}

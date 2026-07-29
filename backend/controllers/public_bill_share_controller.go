package controllers

import (
	"context"
	"net/http"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// PublicBillShareController serves the JSON behind the signed bill-share link
// included in LINE messages (PUBLIC route, no JWT). Tokens are HMAC-signed
// with the server secret + bill ID + kind ("monthly" or "moveIn") and have
// a TTL embedded in them.
//
// The frontend mounts a public route at `/b/{token}` that calls this endpoint
// and renders the print view. The link in the LINE Flex Message points at
// the frontend route, not this API directly.
type PublicBillShareController struct {
	Bills      *repositories.BillRepository
	MoveInBill *repositories.MoveInBillRepository
	// MoveOutBill serves kind "moveOut" links. Wired from main.go after
	// construction; nil keeps old links working and 404s move-out ones.
	MoveOutBill *repositories.MoveOutBillRepository
	JWTSecret   string
	// Apartments powers the legacy-bill penalty fallback (bills predating
	// the per-bill penalty snapshot inherit current apartment settings).
	// Optional — nil just means legacy bills show no penalty here.
	Apartments *repositories.ApartmentRepository
}

func NewPublicBillShareController(
	bills *repositories.BillRepository,
	moveInBill *repositories.MoveInBillRepository,
	jwtSecret string,
	apartments *repositories.ApartmentRepository,
) *PublicBillShareController {
	return &PublicBillShareController{
		Bills:      bills,
		MoveInBill: moveInBill,
		JWTSecret:  jwtSecret,
		Apartments: apartments,
	}
}

// Handle is wired at GET /api/public/bills/{token} (PUBLIC route).
func (c *PublicBillShareController) Handle(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if token == "" {
		helpers.WriteError(w, http.StatusBadRequest, "missing token", "missing_token")
		return
	}

	billIDStr, kind, err := helpers.VerifyBillShareToken(c.JWTSecret, token)
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "ลิงก์ไม่ถูกต้องหรือหมดอายุ", "bad_token")
		return
	}
	billID, err := bson.ObjectIDFromHex(billIDStr)
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสบิลไม่ถูกต้อง", "invalid_id")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	switch kind {
	case "monthly":
		// Token has already proven authority — bypass owner scoping by querying
		// without ownerID using a tweak: the token itself is the auth, and
		// we trust the signature. We use BillRepository.GetByID which expects
		// ownerID, so we must look up via a different path. The cleanest
		// answer: query directly using the collection's bill_id without owner.
		// Add a public-fetch method.
		bill, err := c.Bills.GetByIDPublic(ctx, billID)
		if err != nil {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
			return
		}
		// Live penalty so the tenant opening the link sees today's late
		// fee + net total, matching the LINE flex they tapped. Apartment
		// fetch is best-effort (legacy-snapshot fallback only).
		var apt *models.Apartment
		if c.Apartments != nil {
			apt, _ = c.Apartments.GetByIDUnscoped(ctx, bill.ApartmentID)
		}
		annotateBillPenaltyWithApt(bill, apt)
		helpers.WriteJSON(w, http.StatusOK, map[string]any{
			"kind": "monthly",
			"bill": bill,
		})
	case "moveIn":
		bill, err := c.MoveInBill.GetByIDPublic(ctx, billID)
		if err != nil {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
			return
		}
		helpers.WriteJSON(w, http.StatusOK, map[string]any{
			"kind": "moveIn",
			"bill": bill,
		})
	case "moveOut":
		if c.MoveOutBill == nil {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
			return
		}
		bill, err := c.MoveOutBill.GetByIDPublic(ctx, billID)
		if err != nil {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
			return
		}
		helpers.WriteJSON(w, http.StatusOK, map[string]any{
			"kind": "moveOut",
			"bill": bill,
		})
	default:
		helpers.WriteError(w, http.StatusBadRequest, "kind ไม่ถูกต้อง", "bad_kind")
	}
}

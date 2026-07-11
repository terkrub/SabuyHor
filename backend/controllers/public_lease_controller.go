package controllers

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// maxSignatureBytes caps the tenant's drawn-signature data URL. A canvas
// signature PNG is typically 10–50KB; 512KB leaves generous headroom while
// keeping abuse off the table (public endpoint).
const maxSignatureBytes = 512 * 1024

// PublicLeaseController serves the tenant-facing signing flow (PUBLIC
// routes, no JWT — authority is the HMAC-signed token minted by
// LeaseContractController.signURL / the LINE flex button).
type PublicLeaseController struct {
	Contracts    *repositories.LeaseContractRepository
	LineSettings *repositories.ApartmentLineSettingsRepository
	JWTSecret    string
}

func NewPublicLeaseController(
	contracts *repositories.LeaseContractRepository,
	lineSettings *repositories.ApartmentLineSettingsRepository,
	jwtSecret string,
) *PublicLeaseController {
	return &PublicLeaseController{
		Contracts:    contracts,
		LineSettings: lineSettings,
		JWTSecret:    jwtSecret,
	}
}

// resolveToken verifies the token and loads the contract. Writes the error
// response itself when it fails.
func (c *PublicLeaseController) resolveToken(
	w http.ResponseWriter, r *http.Request,
) (*models.LeaseContract, bool) {
	token := r.PathValue("token")
	if token == "" {
		helpers.WriteError(w, http.StatusBadRequest, "missing token", "missing_token")
		return nil, false
	}
	idStr, kind, err := helpers.VerifyBillShareToken(c.JWTSecret, token)
	if err != nil || kind != "lease" {
		// A bill token on the lease endpoint (or vice versa) is a bad token,
		// not a lookup miss — same 401 as an expired link.
		helpers.WriteError(w, http.StatusUnauthorized, "ลิงก์ไม่ถูกต้องหรือหมดอายุ", "bad_token")
		return nil, false
	}
	id, err := bson.ObjectIDFromHex(idStr)
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสสัญญาไม่ถูกต้อง", "invalid_id")
		return nil, false
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	contract, err := c.Contracts.GetByIDPublic(ctx, id)
	if err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบสัญญา", "not_found")
		return nil, false
	}
	return contract, true
}

// scrubForPublic strips evidence fields the tenant-facing page never renders
// — the URL is bearer-auth, so anything a forwarded link doesn't need to show
// shouldn't ride along.
func scrubForPublic(c *models.LeaseContract) *models.LeaseContract {
	c.SignedUserAgent = ""
	return c
}

// sanitizeLeaseFieldValues keeps only values whose key is a real LeaseFieldInput
// field ID on this contract, trims + caps each value, and bounds the count —
// so the public sign endpoint can't be used to stash arbitrary keyed blobs.
func sanitizeLeaseFieldValues(c *models.LeaseContract, in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	inputIDs := make(map[string]bool)
	for _, f := range c.PDFSnapshot.SignatureFields {
		if f.FieldType() == models.LeaseFieldInput {
			inputIDs[f.ID] = true
		}
	}
	if len(inputIDs) == 0 {
		return nil
	}
	out := make(map[string]string)
	for id, v := range in {
		if !inputIDs[id] {
			continue
		}
		out[id] = truncateStr(strings.TrimSpace(v), 500)
		if len(out) >= 120 { // matches maxLeaseSignatureFields ceiling
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Get — GET /api/public/lease-contracts/{token}. Returns the full contract:
// the tenant must read exactly what they are about to sign.
func (c *PublicLeaseController) Get(w http.ResponseWriter, r *http.Request) {
	contract, ok := c.resolveToken(w, r)
	if !ok {
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"contract":    scrubForPublic(contract),
		"consentText": leaseConsentText,
	})
}

// Sign — POST /api/public/lease-contracts/{token}/sign. Atomic: only a
// contract still in "sent" can be signed; concurrent submits (or a sign
// racing an owner cancel) can never both win.
func (c *PublicLeaseController) Sign(w http.ResponseWriter, r *http.Request) {
	contract, ok := c.resolveToken(w, r)
	if !ok {
		return
	}

	// Unauthenticated tier: cap the body BEFORE decoding — the signature-size
	// check below runs after decode and wouldn't stop a multi-GB payload.
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req models.SignLeaseContractRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	if !req.ConsentAccepted {
		helpers.WriteError(w, http.StatusBadRequest,
			"กรุณายอมรับเงื่อนไขก่อนเซ็นสัญญา", "consent_required")
		return
	}
	sig := strings.TrimSpace(req.SignatureDataURL)
	if !strings.HasPrefix(sig, "data:image/png;base64,") || len(sig) > maxSignatureBytes {
		helpers.WriteError(w, http.StatusBadRequest,
			"กรุณาเซ็นลายมือชื่อก่อนยืนยัน", "invalid_signature")
		return
	}

	// Keep only values for THIS contract's actual input fields, trimmed and
	// length-capped — a tenant can't inject arbitrary keys or huge payloads.
	fieldValues := sanitizeLeaseFieldValues(contract, req.FieldValues)

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	now := time.Now().UTC()
	signed, err := c.Contracts.SignIfSent(ctx, contract.ID,
		sig, clientIP(r), truncateStr(r.UserAgent(), 512), leaseConsentText, fieldValues, now)
	if errors.Is(err, repositories.ErrNotFound) {
		// Lost the atomic race — re-read to say why.
		fresh, ferr := c.Contracts.GetByIDPublic(ctx, contract.ID)
		if ferr == nil && fresh.Status == models.LeaseSigned {
			helpers.WriteError(w, http.StatusConflict, "สัญญานี้ถูกเซ็นไปแล้ว", "already_signed")
			return
		}
		if ferr == nil && fresh.Status == models.LeaseCancelled {
			helpers.WriteError(w, http.StatusGone, "สัญญานี้ถูกยกเลิกแล้ว", "contract_cancelled")
			return
		}
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบสัญญา", "not_found")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "บันทึกลายเซ็นไม่สำเร็จ", "sign_failed")
		return
	}

	// Scrub before handing the struct to the notify goroutine so nothing
	// mutates it concurrently; the notification only needs room/tenant/number.
	scrubForPublic(signed)
	// Best-effort owner notification — never blocks the tenant's response.
	go c.notifyOwnerSigned(signed)

	helpers.WriteJSON(w, http.StatusOK, map[string]any{"contract": signed})
}

// notifyOwnerSigned pushes "tenant signed" to the owner's LINE, when the
// apartment has OwnerLineUserID configured (same pattern as the move-out
// notification in line_ai_handler.go).
func (c *PublicLeaseController) notifyOwnerSigned(contract *models.LeaseContract) {
	if c.LineSettings == nil || contract == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	settings, err := c.LineSettings.GetByApartment(ctx, contract.OwnerID, contract.ApartmentID)
	if err != nil || settings == nil ||
		settings.OwnerLineUserID == "" || settings.ChannelAccessToken == "" {
		return
	}
	msg := "✅ ผู้เช่าเซ็นสัญญาเช่าแล้ว\n\n" +
		"- ห้อง: " + contract.RoomNumber + "\n" +
		"- ผู้เช่า: " + contract.TenantName + "\n" +
		"- เลขที่สัญญา: " + contract.ContractNumber + "\n\n" +
		"ดูรายละเอียดได้ที่เมนู สัญญาเช่า ในแดชบอร์ดค่ะ"
	client := helpers.NewLineClient(settings.ChannelAccessToken)
	if err := client.Push(ctx, settings.OwnerLineUserID,
		[]helpers.LineMessage{helpers.LineTextMessage(msg)}); err != nil {
		log.Printf("lease signed owner-notify push failed contract=%s: %v",
			contract.ID.Hex(), err)
	}
}

// clientIP extracts the requester IP: first X-Forwarded-For entry when the
// reverse proxy sets it, else RemoteAddr's host part. Best-effort evidence.
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		if ip := strings.TrimSpace(parts[0]); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func truncateStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

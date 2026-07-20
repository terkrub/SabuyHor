package controllers

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// TopupController turns a verified bank-transfer slip into credits. It reuses
// the rental slip pipeline (QR decode → EasySlip → receiver match) but checks
// the money landed in SabuyHor's OWN account and grants the configured
// package's credits + bonus. The legacy dev self-topup (CreditsController.Topup)
// is unrelated — this is the real, paid path and is always available when
// EasySlip + a receiving account are configured.
type TopupController struct {
	Accounts  *repositories.UserRepository
	CreditsTx *repositories.CreditTransactionRepository
	Config    *repositories.TopupConfigRepository
	EasySlip  *helpers.EasySlipClient // nil → top-up unavailable
}

// ─── GET /api/credits/topup-options ─────────────────────────────────────────
// Returns the packages (with computed credits) + the receiving account to show
// on the page. Auth required.
func (c *TopupController) Options(w http.ResponseWriter, r *http.Request) {
	if _, err := helpers.CurrentUserID(r.Context()); err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	cfg, err := c.Config.Get(ctx)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดแพ็กเกจไม่สำเร็จ", "load_failed")
		return
	}

	type pkg struct {
		Amount   int64 `json:"amount"`
		BonusPct int   `json:"bonusPct"`
		Credits  int64 `json:"credits"`
	}
	out := make([]pkg, 0, len(cfg.Packages))
	for _, p := range cfg.Packages {
		out = append(out, pkg{Amount: p.Amount, BonusPct: p.BonusPct, Credits: p.Credits()})
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"packages":             out,
		"receivingPromptPayId": cfg.ReceivingPromptPayID,
		"receivingName":        cfg.ReceivingName,
		"receivingQrDataUrl":   cfg.ReceivingQRDataURL,
		// Whether top-ups can actually be redeemed right now.
		"available": c.EasySlip != nil && cfg.ReceivingPromptPayID != "",
	})
}

// ─── GET /api/credits/topup-qr?amount=N ─────────────────────────────────────
//
// Returns a PromptPay QR with the AMOUNT already encoded, so the buyer scans
// and confirms instead of typing the number into their banking app — the old
// static QR carried no amount, which is the single easiest way to mistype a
// top-up and land in the wrong-amount rejection path.
//
// Costs nothing: EasySlip documents QR generation as NOT consuming verification
// quota, and the QR is valid indefinitely — hence the cache below.
func (c *TopupController) QR(w http.ResponseWriter, r *http.Request) {
	if _, err := helpers.CurrentUserID(r.Context()); err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	if c.EasySlip == nil {
		helpers.WriteError(w, http.StatusServiceUnavailable,
			"ระบบยังไม่ได้ตั้งค่า EasySlip", "easyslip_not_configured")
		return
	}
	amount, err := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("amount")), 10, 64)
	if err != nil || amount <= 0 {
		helpers.WriteError(w, http.StatusBadRequest, "จำนวนเงินไม่ถูกต้อง", "invalid_amount")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	cfg, err := c.Config.Get(ctx)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดการตั้งค่าไม่สำเร็จ", "load_failed")
		return
	}
	if strings.TrimSpace(cfg.ReceivingPromptPayID) == "" {
		helpers.WriteError(w, http.StatusServiceUnavailable,
			"ยังไม่ได้ตั้งค่าบัญชีรับเงิน", "receiver_not_configured")
		return
	}
	// Only the offered packages. An arbitrary amount would produce a QR whose
	// payment can never match a package and would be rejected after the buyer
	// has already transferred — better to refuse before money moves.
	valid := false
	for _, p := range cfg.Packages {
		if p.Amount == amount {
			valid = true
			break
		}
	}
	if !valid {
		helpers.WriteError(w, http.StatusBadRequest,
			"จำนวนเงินนี้ไม่อยู่ในแพ็กเกจที่เปิดให้เติม", "amount_not_offered")
		return
	}

	key := cfg.ReceivingPromptPayID + "|" + strconv.FormatInt(amount, 10)
	if hit, ok := topupQRCache.get(key); ok {
		helpers.WriteJSON(w, http.StatusOK, hit)
		return
	}

	qr, err := c.EasySlip.GeneratePromptPayQR(ctx, cfg.ReceivingPromptPayID, float64(amount))
	if err != nil {
		log.Printf("[topup] qr generate failed amount=%d: %v", amount, err)
		helpers.WriteError(w, http.StatusBadGateway,
			"สร้าง QR ไม่สำเร็จ กรุณาสแกน QR ด้านล่างแล้วกรอกจำนวนเงินเอง", "qr_generate_failed")
		return
	}
	out := map[string]any{
		"amount":       amount,
		"imageDataUrl": qr.ImageDataURL,
		"payload":      qr.Payload,
		"receiverName": cfg.ReceivingName,
	}
	topupQRCache.put(key, out)
	helpers.WriteJSON(w, http.StatusOK, out)
}

// topupQRCache memoises generated QRs. The (promptpay, amount) pair fully
// determines the image and EasySlip states the QR never expires, so this is a
// pure win: the page can be reloaded freely without a round-trip each time.
// Bounded so a config change can't grow it without limit.
var topupQRCache = newQRCache(64)

type qrCache struct {
	mu    sync.Mutex
	max   int
	items map[string]map[string]any
}

func newQRCache(max int) *qrCache {
	return &qrCache{max: max, items: make(map[string]map[string]any, max)}
}

func (c *qrCache) get(k string) (map[string]any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.items[k]
	return v, ok
}

func (c *qrCache) put(k string, v map[string]any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.items) >= c.max {
		// Crude but sufficient: the key space is (few accounts x few packages),
		// so a full reset is cheaper than tracking LRU metadata.
		c.items = make(map[string]map[string]any, c.max)
	}
	c.items[k] = v
}

type submitTopupRequest struct {
	Amount       int64  `json:"amount"`
	ImageDataURL string `json:"imageDataUrl"`
}

// ─── POST /api/credits/topup-slip ───────────────────────────────────────────
// Redeems a payment slip for credits. Verifies the slip via EasySlip, that the
// amount matches the chosen package, that the money reached SabuyHor's account,
// and that the slip hasn't been used before — then grants credits + bonus.
func (c *TopupController) SubmitSlip(w http.ResponseWriter, r *http.Request) {
	userID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	if c.EasySlip == nil {
		helpers.WriteError(w, http.StatusServiceUnavailable,
			"ระบบเติมเครดิตยังไม่พร้อมใช้งาน", "topup_unavailable")
		return
	}

	var req submitTopupRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	if strings.TrimSpace(req.ImageDataURL) == "" {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณาแนบสลิป", "missing_slip")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	cfg, err := c.Config.Get(ctx)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดแพ็กเกจไม่สำเร็จ", "load_failed")
		return
	}
	pkg := cfg.FindPackage(req.Amount)
	if pkg == nil {
		helpers.WriteError(w, http.StatusBadRequest, "ไม่พบแพ็กเกจที่เลือก", "invalid_package")
		return
	}
	// Security: without a configured receiver, VerifyReceiver would pass for any
	// slip — never grant credits in that state.
	if strings.TrimSpace(cfg.ReceivingPromptPayID) == "" {
		helpers.WriteError(w, http.StatusServiceUnavailable,
			"ยังไม่ได้ตั้งค่าบัญชีรับเงินสำหรับเติมเครดิต", "topup_not_configured")
		return
	}

	// 1. Decode the image + read its QR.
	mime, raw, err := decodeImageDataURL(req.ImageDataURL)
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "ไฟล์สลิปไม่ถูกต้อง (รองรับ PNG/JPEG)", "invalid_image")
		return
	}
	// 2. Verify with EasySlip — IMAGE ONLY, one call, one credit.
	//    Matches the tenant slip path (see SlipVerifier.verifyWithFallback):
	//    EasySlip bills per call, and asking by QR payload first then falling
	//    back to the image billed TWICE for every chat-compressed slip while
	//    adding nothing — EasySlip re-reads the QR off the image itself.
	//    The payload is still decoded locally (free) for logging/diagnostics.
	payload, hasQR, _ := helpers.DetectQRCode(raw, mime)
	slip, imgErr := c.EasySlip.VerifyByImage(ctx, raw, mime)
	if imgErr != nil {
		code := "easyslip_failed"
		var esErr *helpers.EasySlipError
		if errors.As(imgErr, &esErr) && esErr.Code != "" {
			code = esErr.Code
		}
		log.Printf("[topup] slip verify failed user=%v amount=%d hasQR=%t payloadLen=%d imgErr=%v code=%s",
			userID, req.Amount, hasQR, len(payload), imgErr, code)
		helpers.WriteError(w, http.StatusUnprocessableEntity,
			"ตรวจสอบสลิปไม่สำเร็จ กรุณาใช้สลิปต้นฉบับจากแอปธนาคาร (ไม่ใช่ภาพที่ครอป/ส่งผ่านแชท)", code)
		return
	}

	slipAmount := slip.Amount.Local.Amount
	if slipAmount == 0 {
		slipAmount = slip.Amount.Amount
	}

	// 3. Amount must match the chosen package.
	if !approxEq(slipAmount, float64(pkg.Amount)) {
		helpers.WriteError(w, http.StatusUnprocessableEntity,
			fmt.Sprintf("ยอดในสลิป (%.2f บาท) ไม่ตรงกับแพ็กเกจที่เลือก (%d บาท)", slipAmount, pkg.Amount),
			"amount_mismatch")
		return
	}

	// 4. Money must have reached SabuyHor's account.
	verRes := helpers.VerifyReceiver(slip, helpers.ReceiverConfig{
		PromptPayID:   cfg.ReceivingPromptPayID,
		AccountNameTH: cfg.ReceivingName,
		AccountNameEN: cfg.ReceivingName,
	})
	if !verRes.Valid {
		log.Printf("[topup] wrong_receiver user=%v reason=%q | slip→ nameTH=%q nameEN=%q bankAcct=%q proxy=%q bankID=%q | config→ promptpay=%q name=%q",
			userID, verRes.Reason,
			slip.Receiver.Account.Name.TH, slip.Receiver.Account.Name.EN,
			slip.Receiver.Account.Bank.Account, slip.Receiver.Account.Proxy.Account, slip.Receiver.Bank.ID,
			cfg.ReceivingPromptPayID, cfg.ReceivingName)
		helpers.WriteError(w, http.StatusUnprocessableEntity,
			"สลิปนี้ไม่ได้โอนเข้าบัญชีสำหรับเติมเครดิต", "wrong_receiver")
		return
	}

	// 5. One slip = one redemption, globally.
	ref := "topup:" + strings.TrimSpace(slip.TransRef)
	if slip.TransRef == "" {
		helpers.WriteError(w, http.StatusUnprocessableEntity, "สลิปไม่มีเลขอ้างอิง", "no_transref")
		return
	}
	used, err := c.CreditsTx.HasTopupRef(ctx, ref)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสลิปซ้ำไม่สำเร็จ", "dup_check_failed")
		return
	}
	if used {
		helpers.WriteError(w, http.StatusConflict, "สลิปนี้ถูกใช้เติมเครดิตไปแล้ว", "slip_already_used")
		return
	}

	// 6. Grant credits (base + bonus) — top-ups land in the PAID wallet.
	credits := pkg.Credits()
	balance, err := c.Accounts.AddCredits(ctx, userID, credits)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "เพิ่มเครดิตไม่สำเร็จ", "grant_failed")
		return
	}
	// AddCredits returns the paid wallet only; the user's displayed balance is the
	// TOTAL spendable (paid + un-expired free), so resolve that for the ledger and
	// the response. Falls back to the paid balance if the re-read fails.
	total := balance
	if u, ferr := c.Accounts.FindByObjectID(ctx, userID); ferr == nil && u != nil {
		total = u.TotalSpendable(time.Now().UTC())
	}
	recErr := c.CreditsTx.Record(ctx, &models.CreditTransaction{
		UserID:       userID,
		Type:         models.CreditTxTypeTopup,
		Amount:       credits,
		BalanceAfter: total,
		Ref:          ref,
		Baht:         pkg.Amount, // THB actually paid → exact revenue on the admin dashboard
		Reason:       fmt.Sprintf("เติมเครดิต ฿%d (+%d%% โบนัส)", pkg.Amount, pkg.BonusPct),
	})
	if recErr != nil {
		// A duplicate here means the slip was redeemed concurrently — unwind the
		// grant we just made and report it as already-used.
		if _, refErr := c.Accounts.AddCredits(ctx, userID, -credits); refErr != nil {
			log.Printf("TOPUP UNWIND FAILED: user=%s ref=%s recErr=%v refundErr=%v",
				userID.Hex(), ref, recErr, refErr)
		}
		if repositories.IsDuplicateKey(recErr) {
			helpers.WriteError(w, http.StatusConflict, "สลิปนี้ถูกใช้เติมเครดิตไปแล้ว", "slip_already_used")
			return
		}
		helpers.WriteError(w, http.StatusInternalServerError, "บันทึกการเติมเครดิตไม่สำเร็จ", "record_failed")
		return
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"credits": total,      // new total spendable balance
		"added":   credits,    // total credits granted
		"amount":  pkg.Amount, // THB paid
		"bonus":   credits - pkg.Amount,
	})
}

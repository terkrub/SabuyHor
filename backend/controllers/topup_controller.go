package controllers

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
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
	// 2. Verify with EasySlip. Try the decoded QR payload first (fast); if the
	//    slip has no readable QR or EasySlip can't verify it (often a blurry /
	//    cropped / chat-compressed verification QR), fall back to uploading the
	//    whole image, which EasySlip is more tolerant of.
	payload, hasQR, _ := helpers.DetectQRCode(raw, mime)
	var slip *helpers.SlipData
	var qrErr error
	if hasQR {
		slip, qrErr = c.EasySlip.VerifyByQR(ctx, payload)
	}
	if !hasQR || qrErr != nil {
		var imgErr error
		slip, imgErr = c.EasySlip.VerifyByImage(ctx, raw, mime)
		if imgErr != nil {
			code := "easyslip_failed"
			var esErr *helpers.EasySlipError
			if errors.As(imgErr, &esErr) && esErr.Code != "" {
				code = esErr.Code
			}
			log.Printf("[topup] slip verify failed user=%v amount=%d hasQR=%t qrErr=%v imgErr=%v code=%s",
				userID, req.Amount, hasQR, qrErr, imgErr, code)
			helpers.WriteError(w, http.StatusUnprocessableEntity,
				"ตรวจสอบสลิปไม่สำเร็จ กรุณาใช้สลิปต้นฉบับจากแอปธนาคาร (ไม่ใช่ภาพที่ครอป/ส่งผ่านแชท)", code)
			return
		}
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

package controllers

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// otpChallengeTTL is how long a pending register/reset challenge stays usable.
// The provider OTP itself expires in ~5 min; we keep the bridging record a little
// longer so a just-expired code still returns a clean "expired" error.
const otpChallengeTTL = 10 * time.Minute

// otpValiditySeconds is what we tell the client for its countdown (the provider's
// OTP lifetime).
const otpValiditySeconds = 300

// otpResendCooldown is the minimum time between OTP sends for the SAME
// (phone, purpose). It caps SMS spam/cost per number on top of the provider's own
// per-phone limit, and is checked BEFORE we call the provider (so a flood never
// even reaches it). Keyed on the existing challenge's CreatedAt.
const otpResendCooldown = 60 * time.Second

// withinOTPCooldown reports whether a challenge for (phone, purpose) was created
// too recently to send another OTP.
func (a *AuthController) withinOTPCooldown(ctx context.Context, phone string, purpose models.OTPPurpose) bool {
	if a.OTP == nil {
		return false
	}
	if ch, err := a.OTP.Get(ctx, phone, purpose); err == nil && ch != nil {
		return time.Since(ch.CreatedAt) < otpResendCooldown
	}
	return false
}

type AuthController struct {
	Users     *repositories.UserRepository
	CreditsTx *repositories.CreditTransactionRepository
	OTP       *repositories.OTPChallengeRepository
	SMS       *helpers.BoostSMSClient
	JWTSecret string
	JWTTTL    time.Duration
	// StarterCredits is the env-configured fallback used only when the admin
	// free-credit policy (ServiceCfg) can't be loaded.
	StarterCredits int64
	// ServiceCfg holds the admin-editable free-credit policy granted at register.
	ServiceCfg *repositories.ServiceConfigRepository
	// AdminPhones is the platform-admin allowlist; used to stamp isAdmin onto the
	// public user so the SPA can reveal the admin section. Set from main.go.
	AdminPhones string
	// IPLimiter caps OTP-send requests per client IP; GlobalLimiter caps total
	// OTP sends across everyone (an SMS-budget circuit-breaker). Either may be nil
	// (disabled). Set from main.go.
	IPLimiter     *helpers.KeyedLimiter
	GlobalLimiter *helpers.KeyedLimiter
}

// otpRateLimited reports whether this OTP-send request should be throttled. It is
// checked BEFORE any phone-existence lookup, so on the reset endpoint the 429
// depends only on request volume (per IP / global), never on whether the phone
// exists — preserving anti-enumeration. Sends can never exceed allowed requests,
// so the global cap still bounds the SMS bill even though it counts requests.
func (a *AuthController) otpRateLimited(r *http.Request) bool {
	if a.IPLimiter != nil && !a.IPLimiter.Allow(clientIP(r)) {
		return true
	}
	if a.GlobalLimiter != nil && !a.GlobalLimiter.Allow("*") {
		return true
	}
	return false
}

func NewAuthController(
	users *repositories.UserRepository,
	creditsTx *repositories.CreditTransactionRepository,
	jwtSecret string,
	jwtTTL time.Duration,
	starterCredits int64,
) *AuthController {
	return &AuthController{
		Users:          users,
		CreditsTx:      creditsTx,
		JWTSecret:      jwtSecret,
		JWTTTL:         jwtTTL,
		StarterCredits: starterCredits,
	}
}

// publicUser stamps the platform-admin flag onto the user's public projection.
func (a *AuthController) publicUser(u *models.User) models.PublicUser {
	pub := u.Public()
	pub.IsAdmin = helpers.IsPlatformAdmin(u.Phone, a.AdminPhones)
	return pub
}

// ─── Registration: request OTP ──────────────────────────────────────────────
// POST /api/auth/register/request — validates, sends an OTP, and stashes a
// pending record. The account is NOT created until the OTP is verified.
func (a *AuthController) Register(w http.ResponseWriter, r *http.Request) {
	var req models.RegisterRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	req.FullName = strings.TrimSpace(req.FullName)
	phone, ok := helpers.NormalizePhone(req.Phone)
	if req.FullName == "" {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณากรอกชื่อ-นามสกุล", "invalid_name")
		return
	}
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบเบอร์โทรศัพท์ไม่ถูกต้อง", "invalid_phone")
		return
	}
	if !helpers.IsStrongPassword(req.Password) {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสผ่านต้องมีอย่างน้อย 8 ตัวอักษร", "weak_password")
		return
	}
	if a.otpRateLimited(r) {
		helpers.WriteError(w, http.StatusTooManyRequests,
			"มีการขอรหัส OTP มากเกินไป กรุณาลองใหม่ภายหลัง", "otp_rate_limited")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	if _, err := a.Users.FindByPhone(ctx, phone); err == nil {
		helpers.WriteError(w, http.StatusConflict, "เบอร์โทรศัพท์นี้ถูกใช้งานแล้ว", "phone_taken")
		return
	}
	// Per-phone cooldown to cap SMS spam/cost before we ever call the provider.
	if a.withinOTPCooldown(ctx, phone, models.OTPPurposeRegister) {
		helpers.WriteError(w, http.StatusTooManyRequests,
			"ขอรหัส OTP บ่อยเกินไป กรุณารอสักครู่แล้วลองใหม่", "otp_rate_limited")
		return
	}
	hash, err := helpers.HashPassword(req.Password)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ไม่สามารถเข้ารหัสผ่านได้", "hash_error")
		return
	}

	ref, err := a.SMS.SendOTP(ctx, phone, "verify")
	if err != nil {
		writeOTPError(w, err)
		return
	}
	if err := a.OTP.Upsert(ctx, &models.OTPChallenge{
		Phone:        phone,
		Purpose:      models.OTPPurposeRegister,
		Ref:          ref,
		FullName:     req.FullName,
		PasswordHash: hash,
		ExpiresAt:    time.Now().UTC().Add(otpChallengeTTL),
	}); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ไม่สามารถเริ่มการสมัครได้", "otp_store_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"phone":     phone,
		"expiresIn": otpValiditySeconds,
	})
}

// ─── Registration: verify OTP + create account ──────────────────────────────
// POST /api/auth/register/verify
func (a *AuthController) RegisterVerify(w http.ResponseWriter, r *http.Request) {
	var req models.RegisterVerifyRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	phone, ok := helpers.NormalizePhone(req.Phone)
	code := strings.TrimSpace(req.Code)
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบเบอร์โทรศัพท์ไม่ถูกต้อง", "invalid_phone")
		return
	}
	if code == "" {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณากรอกรหัส OTP", "otp_bad_code")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	ch, err := a.OTP.Get(ctx, phone, models.OTPPurposeRegister)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusBadRequest, "ไม่พบคำขอสมัคร กรุณาเริ่มสมัครใหม่", "otp_not_found")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบ OTP ไม่สำเร็จ", "otp_check_failed")
		return
	}
	if valid, verr := a.SMS.VerifyOTP(ctx, ch.Ref, code); verr != nil {
		writeOTPError(w, verr)
		return
	} else if !valid {
		writeOTPError(w, helpers.ErrOTPBadCode)
		return
	}

	// Re-check the phone is still free (a race between request and verify).
	if _, e := a.Users.FindByPhone(ctx, phone); e == nil {
		_ = a.OTP.Delete(ctx, phone, models.OTPPurposeRegister)
		helpers.WriteError(w, http.StatusConflict, "เบอร์โทรศัพท์นี้ถูกใช้งานแล้ว", "phone_taken")
		return
	}

	now := time.Now().UTC()
	freeAmount, validDays := a.freeCreditPolicy(ctx)
	var freeExpireAt *time.Time
	if freeAmount > 0 && validDays > 0 {
		e := now.AddDate(0, 0, int(validDays))
		freeExpireAt = &e
	}
	user := &models.User{
		FullName:            ch.FullName,
		Phone:               phone,
		PasswordHash:        ch.PasswordHash,
		Credits:             0,
		FreeCredits:         freeAmount,
		FreeCreditsExpireAt: freeExpireAt,
	}
	if err := a.Users.Create(ctx, user); err != nil {
		if repositories.IsDuplicateKey(err) {
			_ = a.OTP.Delete(ctx, phone, models.OTPPurposeRegister)
			helpers.WriteError(w, http.StatusConflict, "เบอร์โทรศัพท์นี้ถูกใช้งานแล้ว", "phone_taken")
			return
		}
		helpers.WriteError(w, http.StatusInternalServerError, "ไม่สามารถสร้างบัญชีได้", "create_failed")
		return
	}
	if freeAmount > 0 && a.CreditsTx != nil {
		_ = a.CreditsTx.Record(ctx, &models.CreditTransaction{
			UserID:       user.ID,
			Type:         models.CreditTxTypeBonus,
			Amount:       freeAmount,
			BalanceAfter: user.TotalSpendable(now),
			Reason:       "เครดิตฟรีสำหรับสมาชิกใหม่",
		})
	}
	_ = a.OTP.Delete(ctx, phone, models.OTPPurposeRegister)
	a.writeAuthResponse(w, http.StatusCreated, user)
}

// freeCreditPolicy resolves the sign-up bonus (amount + validity days) from the
// admin-editable config, falling back to the env starter amount.
func (a *AuthController) freeCreditPolicy(ctx context.Context) (amount, validDays int64) {
	amount = a.StarterCredits
	if a.ServiceCfg != nil {
		if svc, err := a.ServiceCfg.Get(ctx); err == nil && svc != nil {
			amount = svc.FreeCredits
			validDays = svc.FreeCreditsValidDays
		}
	}
	return amount, validDays
}

// ─── Login ──────────────────────────────────────────────────────────────────
// POST /api/auth/login — phone + password only (no OTP).
func (a *AuthController) Login(w http.ResponseWriter, r *http.Request) {
	var req models.LoginRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	phone, ok := helpers.NormalizePhone(req.Phone)
	if !ok || req.Password == "" {
		helpers.WriteError(w, http.StatusUnauthorized, "เบอร์โทรศัพท์หรือรหัสผ่านไม่ถูกต้อง", "invalid_credentials")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	user, err := a.Users.FindByPhone(ctx, phone)
	if err != nil || !helpers.ComparePassword(user.PasswordHash, req.Password) {
		helpers.WriteError(w, http.StatusUnauthorized, "เบอร์โทรศัพท์หรือรหัสผ่านไม่ถูกต้อง", "invalid_credentials")
		return
	}
	a.writeAuthResponse(w, http.StatusOK, user)
}

// ─── Forgot password: request OTP ───────────────────────────────────────────
// POST /api/auth/password/request — anti-enumeration: the response is identical
// whether or not the phone maps to an account; an OTP is only sent when it does.
func (a *AuthController) PasswordResetRequest(w http.ResponseWriter, r *http.Request) {
	var req models.PasswordResetRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	generic := func() {
		helpers.WriteJSON(w, http.StatusOK, map[string]any{
			"expiresIn": otpValiditySeconds,
			"message":   "หากเบอร์นี้มีบัญชีอยู่ ระบบได้ส่งรหัส OTP ไปแล้ว",
		})
	}

	phone, ok := helpers.NormalizePhone(req.Phone)
	if !ok {
		generic()
		return
	}
	// Rate-limit BEFORE the existence lookup so a 429 reflects only request volume
	// (per IP / global), never whether the phone has an account.
	if a.otpRateLimited(r) {
		helpers.WriteError(w, http.StatusTooManyRequests,
			"มีการขอรหัส OTP มากเกินไป กรุณาลองใหม่ภายหลัง", "otp_rate_limited")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	user, err := a.Users.FindByPhone(ctx, phone)
	if err != nil {
		generic() // no account → no SMS, but the same response (no enumeration)
		return
	}
	// Per-phone cooldown — silently skip re-sending (still generic, so the
	// cooldown itself doesn't become an enumeration oracle).
	if a.withinOTPCooldown(ctx, phone, models.OTPPurposeReset) {
		generic()
		return
	}
	ref, serr := a.SMS.SendOTP(ctx, phone, "login")
	if serr != nil {
		// Swallow provider errors into the generic response so the endpoint never
		// reveals whether the phone exists; log for operators.
		log.Printf("password reset OTP send failed for %s: %v", user.Phone, serr)
		generic()
		return
	}
	if err := a.OTP.Upsert(ctx, &models.OTPChallenge{
		Phone:     phone,
		Purpose:   models.OTPPurposeReset,
		Ref:       ref,
		ExpiresAt: time.Now().UTC().Add(otpChallengeTTL),
	}); err != nil {
		log.Printf("password reset OTP store failed for %s: %v", user.Phone, err)
	}
	generic()
}

// ─── Forgot password: verify OTP + set new password ─────────────────────────
// POST /api/auth/password/reset
func (a *AuthController) PasswordReset(w http.ResponseWriter, r *http.Request) {
	var req models.PasswordResetConfirm
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	phone, ok := helpers.NormalizePhone(req.Phone)
	code := strings.TrimSpace(req.Code)
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบเบอร์โทรศัพท์ไม่ถูกต้อง", "invalid_phone")
		return
	}
	if code == "" {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณากรอกรหัส OTP", "otp_bad_code")
		return
	}
	if !helpers.IsStrongPassword(req.NewPassword) {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสผ่านต้องมีอย่างน้อย 8 ตัวอักษร", "weak_password")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	ch, err := a.OTP.Get(ctx, phone, models.OTPPurposeReset)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusBadRequest, "ไม่พบคำขอรีเซ็ตรหัสผ่าน กรุณาเริ่มใหม่", "otp_not_found")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบ OTP ไม่สำเร็จ", "otp_check_failed")
		return
	}
	if valid, verr := a.SMS.VerifyOTP(ctx, ch.Ref, code); verr != nil {
		writeOTPError(w, verr)
		return
	} else if !valid {
		writeOTPError(w, helpers.ErrOTPBadCode)
		return
	}

	user, err := a.Users.FindByPhone(ctx, phone)
	if err != nil {
		_ = a.OTP.Delete(ctx, phone, models.OTPPurposeReset)
		helpers.WriteError(w, http.StatusBadRequest, "ไม่พบบัญชีสำหรับเบอร์นี้", "not_found")
		return
	}
	hash, err := helpers.HashPassword(req.NewPassword)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ไม่สามารถเข้ารหัสผ่านได้", "hash_error")
		return
	}
	if err := a.Users.UpdatePassword(ctx, user.ID, hash); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ตั้งรหัสผ่านใหม่ไม่สำเร็จ", "reset_failed")
		return
	}
	_ = a.OTP.Delete(ctx, phone, models.OTPPurposeReset)
	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"message": "ตั้งรหัสผ่านใหม่สำเร็จ กรุณาเข้าสู่ระบบด้วยรหัสผ่านใหม่",
	})
}

func (a *AuthController) Me(w http.ResponseWriter, r *http.Request) {
	userID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	user, err := a.Users.FindByObjectID(ctx, userID)
	if err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบผู้ใช้", "user_not_found")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, a.publicUser(user))
}

func (a *AuthController) writeAuthResponse(w http.ResponseWriter, status int, user *models.User) {
	token, err := helpers.IssueJWT(a.JWTSecret, user.ID.Hex(), user.Phone, user.Role, a.JWTTTL)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ไม่สามารถสร้างโทเคนได้", "token_error")
		return
	}
	helpers.WriteJSON(w, status, models.AuthResponse{
		Token: token,
		User:  a.publicUser(user),
	})
}

// writeOTPError maps a Boost SMS provider error to an HTTP status + Thai message.
// When the provider supplied its own user-facing message (e.g. the attempts-
// remaining hint on a wrong code), that is preferred over the generic string.
func writeOTPError(w http.ResponseWriter, err error) {
	provMsg := ""
	var oe *helpers.OTPError
	if errors.As(err, &oe) {
		provMsg = oe.Msg
	}
	orDefault := func(def string) string {
		if provMsg != "" {
			return provMsg
		}
		return def
	}
	switch {
	case errors.Is(err, helpers.ErrOTPRateLimited):
		helpers.WriteError(w, http.StatusTooManyRequests, "ขอรหัส OTP บ่อยเกินไป กรุณารอสักครู่แล้วลองใหม่", "otp_rate_limited")
	case errors.Is(err, helpers.ErrOTPBadCode):
		helpers.WriteError(w, http.StatusBadRequest, orDefault("รหัส OTP ไม่ถูกต้อง กรุณาลองใหม่"), "otp_bad_code")
	case errors.Is(err, helpers.ErrOTPExpiredOrLocked):
		helpers.WriteError(w, http.StatusGone, orDefault("รหัส OTP หมดอายุหรือกรอกผิดเกินกำหนด กรุณาขอรหัสใหม่"), "otp_expired")
	case errors.Is(err, helpers.ErrOTPNotFound):
		helpers.WriteError(w, http.StatusBadRequest, "ไม่พบรหัส OTP นี้ กรุณาขอรหัสใหม่", "otp_not_found")
	case errors.Is(err, helpers.ErrSMSInsufficient), errors.Is(err, helpers.ErrOTPNotConfigured):
		helpers.WriteError(w, http.StatusServiceUnavailable, "ระบบส่ง OTP ยังไม่พร้อมใช้งาน กรุณาลองใหม่ภายหลัง", "sms_unavailable")
	case errors.Is(err, helpers.ErrOTPBadPhone):
		helpers.WriteError(w, http.StatusBadRequest, "เบอร์โทรศัพท์ไม่ถูกต้อง", "invalid_phone")
	default:
		helpers.WriteError(w, http.StatusBadGateway, "ส่งหรือยืนยัน OTP ไม่สำเร็จ กรุณาลองใหม่", "otp_error")
	}
}

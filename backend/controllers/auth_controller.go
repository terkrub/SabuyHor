package controllers

import (
	"context"
	"net/http"
	"strings"
	"time"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

type AuthController struct {
	Users          *repositories.UserRepository
	CreditsTx      *repositories.CreditTransactionRepository
	JWTSecret      string
	JWTTTL         time.Duration
	StarterCredits int64
	// AdminEmails is the platform-admin allowlist; used to stamp isAdmin onto
	// the public user so the SPA can reveal the admin section. Set from main.go.
	AdminEmails string
}

// publicUser stamps the platform-admin flag onto the user's public projection.
func (a *AuthController) publicUser(u *models.User) models.PublicUser {
	pub := u.Public()
	pub.IsAdmin = helpers.IsPlatformAdmin(u.Email, a.AdminEmails)
	return pub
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

func (a *AuthController) Register(w http.ResponseWriter, r *http.Request) {
	var req models.RegisterRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}

	req.FullName = strings.TrimSpace(req.FullName)
	req.Email = helpers.NormalizeEmail(req.Email)

	if req.FullName == "" {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณากรอกชื่อ-นามสกุล", "invalid_name")
		return
	}
	if !helpers.IsValidEmail(req.Email) {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบอีเมลไม่ถูกต้อง", "invalid_email")
		return
	}
	if !helpers.IsStrongPassword(req.Password) {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสผ่านต้องมีอย่างน้อย 8 ตัวอักษร", "weak_password")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	hash, err := helpers.HashPassword(req.Password)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ไม่สามารถเข้ารหัสผ่านได้", "hash_error")
		return
	}

	user := &models.User{
		FullName:     req.FullName,
		Email:        req.Email,
		PasswordHash: hash,
		Credits:      a.StarterCredits,
	}

	if err := a.Users.Create(ctx, user); err != nil {
		if repositories.IsDuplicateKey(err) {
			helpers.WriteError(w, http.StatusConflict, "อีเมลนี้ถูกใช้งานแล้ว", "email_taken")
			return
		}
		helpers.WriteError(w, http.StatusInternalServerError, "ไม่สามารถสร้างบัญชีได้", "create_failed")
		return
	}

	if a.StarterCredits > 0 && a.CreditsTx != nil {
		_ = a.CreditsTx.Record(ctx, &models.CreditTransaction{
			UserID:       user.ID,
			Type:         models.CreditTxTypeBonus,
			Amount:       a.StarterCredits,
			BalanceAfter: user.Credits,
			Reason:       "starter credits",
		})
	}

	a.writeAuthResponse(w, http.StatusCreated, user)
}

func (a *AuthController) Login(w http.ResponseWriter, r *http.Request) {
	var req models.LoginRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	req.Email = helpers.NormalizeEmail(req.Email)

	if req.Email == "" || req.Password == "" {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณากรอกอีเมลและรหัสผ่าน", "invalid_credentials")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	user, err := a.Users.FindByEmail(ctx, req.Email)
	if err != nil || !helpers.ComparePassword(user.PasswordHash, req.Password) {
		helpers.WriteError(w, http.StatusUnauthorized, "อีเมลหรือรหัสผ่านไม่ถูกต้อง", "invalid_credentials")
		return
	}

	a.writeAuthResponse(w, http.StatusOK, user)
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
	token, err := helpers.IssueJWT(a.JWTSecret, user.ID.Hex(), user.Email, user.Role, a.JWTTTL)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ไม่สามารถสร้างโทเคนได้", "token_error")
		return
	}
	helpers.WriteJSON(w, status, models.AuthResponse{
		Token: token,
		User:  a.publicUser(user),
	})
}

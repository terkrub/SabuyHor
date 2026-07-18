package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type User struct {
	ID       bson.ObjectID `bson:"_id,omitempty" json:"id"`
	FullName string        `bson:"full_name" json:"fullName"`
	// Phone is the account identity, stored canonical E.164 ("+66XXXXXXXXX").
	Phone        string `bson:"phone" json:"phone"`
	PasswordHash string `bson:"password_hash" json:"-"`
	Role         string `bson:"role" json:"role"`
	// Credits is the PAID wallet — credits bought via top-up. Never expires.
	Credits int64 `bson:"credits" json:"credits"`
	// FreeCredits is the promotional wallet granted at registration (a sign-up
	// bonus). It EXPIRES at FreeCreditsExpireAt, and a spend draws from it FIRST
	// (use-it-or-lose-it). Kept separate from Credits so credits a user actually
	// paid for are never silently expired.
	FreeCredits int64 `bson:"free_credits" json:"freeCredits"`
	// FreeCreditsExpireAt is when the free wallet expires. nil = no expiry (or no
	// free credits). Once the expiry has passed the free wallet counts as 0.
	FreeCreditsExpireAt *time.Time `bson:"free_credits_expire_at,omitempty" json:"freeCreditsExpireAt,omitempty"`
	CreatedAt           time.Time  `bson:"created_at" json:"createdAt"`
	UpdatedAt           time.Time  `bson:"updated_at" json:"updatedAt"`
}

// EffectiveFreeCredits returns the free balance still spendable at `now` — the
// stored FreeCredits unless the expiry has passed, in which case it is 0.
func (u *User) EffectiveFreeCredits(now time.Time) int64 {
	if u.FreeCredits <= 0 {
		return 0
	}
	if u.FreeCreditsExpireAt != nil && !now.Before(*u.FreeCreditsExpireAt) {
		return 0
	}
	return u.FreeCredits
}

// TotalSpendable is the balance the user can actually spend at `now`: the paid
// wallet plus any un-expired free credits. This is the number all balance
// displays and gates use.
func (u *User) TotalSpendable(now time.Time) int64 {
	return u.Credits + u.EffectiveFreeCredits(now)
}

// RegisterRequest starts registration: it sends an OTP to the phone. The account
// is only created after the OTP is confirmed via RegisterVerifyRequest.
type RegisterRequest struct {
	FullName string `json:"fullName"`
	Phone    string `json:"phone"`
	Password string `json:"password"`
}

// RegisterVerifyRequest confirms the OTP and creates the account.
type RegisterVerifyRequest struct {
	Phone string `json:"phone"`
	Code  string `json:"code"`
}

type LoginRequest struct {
	Phone    string `json:"phone"`
	Password string `json:"password"`
}

// PasswordResetRequest starts a forgotten-password reset by sending an OTP.
type PasswordResetRequest struct {
	Phone string `json:"phone"`
}

// PasswordResetConfirm verifies the OTP and sets a new password.
type PasswordResetConfirm struct {
	Phone       string `json:"phone"`
	Code        string `json:"code"`
	NewPassword string `json:"newPassword"`
}

type AuthResponse struct {
	Token string     `json:"token"`
	User  PublicUser `json:"user"`
}

type PublicUser struct {
	ID       string `json:"id"`
	FullName string `json:"fullName"`
	Phone    string `json:"phone"`
	Role     string `json:"role"`
	// Credits is the TOTAL spendable balance (paid + un-expired free) so existing
	// UI gating keeps working unchanged. PaidCredits/FreeCredits break it down.
	Credits     int64 `json:"credits"`
	PaidCredits int64 `json:"paidCredits"`
	FreeCredits int64 `json:"freeCredits"`
	// FreeCreditsExpireAt is surfaced only while there are un-expired free credits
	// to show (nil otherwise), so the UI never displays a stale expiry.
	FreeCreditsExpireAt *time.Time `json:"freeCreditsExpireAt,omitempty"`
	// IsAdmin is true when this account is in the platform ADMIN_PHONES
	// allowlist. Set by the auth controller (the model doesn't know the
	// allowlist). Lets the SPA show/hide the admin section.
	IsAdmin bool `json:"isAdmin"`
}

func (u *User) Public() PublicUser {
	now := time.Now().UTC()
	free := u.EffectiveFreeCredits(now)
	var expireAt *time.Time
	if free > 0 {
		expireAt = u.FreeCreditsExpireAt
	}
	return PublicUser{
		ID:                  u.ID.Hex(),
		FullName:            u.FullName,
		Phone:               u.Phone,
		Role:                u.Role,
		Credits:             u.Credits + free,
		PaidCredits:         u.Credits,
		FreeCredits:         free,
		FreeCreditsExpireAt: expireAt,
	}
}

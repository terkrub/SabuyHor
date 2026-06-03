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

// LineSettingsController owns the per-apartment LINE channel credentials.
// The ChannelAccessToken/ChannelSecret are stored server-side only — the
// public API echoes them back masked so the owner can confirm a value is set
// without us re-emitting the secret.
type LineSettingsController struct {
	Settings   *repositories.ApartmentLineSettingsRepository
	Apartments *repositories.ApartmentRepository
	BaseURL    string
	// Authz is the multi-user chokepoint. When set, resolveApartment
	// allows Owner / CoOwner / Manager access. Wired from main.go after
	// construction. When nil, falls back to legacy owner-only.
	Authz *helpers.ApartmentAuthz
}

func NewLineSettingsController(
	settings *repositories.ApartmentLineSettingsRepository,
	apartments *repositories.ApartmentRepository,
	baseURL string,
) *LineSettingsController {
	return &LineSettingsController{
		Settings:   settings,
		Apartments: apartments,
		BaseURL:    baseURL,
	}
}

// MaskedLineSettings is the API-safe view of ApartmentLineSettings — secrets
// are replaced by `••••••XXXX` (last 4 chars only) so the owner can confirm
// the value is set without us echoing the actual secret.
type MaskedLineSettings struct {
	ID                       string `json:"id,omitempty"`
	ApartmentID              string `json:"apartmentId"`
	ChannelAccessTokenMasked string `json:"channelAccessTokenMasked"`
	ChannelSecretMasked      string `json:"channelSecretMasked"`
	HasAccessToken           bool   `json:"hasAccessToken"`
	HasChannelSecret         bool   `json:"hasChannelSecret"`
	LineOfficialID           string `json:"lineOfficialId"`
	BasicID                  string `json:"basicId"`
	FriendURL                string `json:"friendUrl"`
	WebhookURL               string `json:"webhookUrl"`
	Enabled                  bool   `json:"enabled"`
	AIEnabled                bool   `json:"aiEnabled"`
	OwnerLineUserID          string `json:"ownerLineUserId,omitempty"`
	WebhookSetUpAt           string `json:"webhookSetUpAt,omitempty"`
	UpdatedAt                string `json:"updatedAt,omitempty"`
	// Message templates — empty values are returned as the canonical defaults
	// so the editor renders something useful on first open.
	MessageMonthlyBill       string `json:"messageMonthlyBill"`
	MessageMoveInBill        string `json:"messageMoveInBill"`
	DefaultMessageMonthlyBill string `json:"defaultMessageMonthlyBill"`
	DefaultMessageMoveInBill  string `json:"defaultMessageMoveInBill"`
}

func (c *LineSettingsController) toMasked(s *models.ApartmentLineSettings) MaskedLineSettings {
	out := MaskedLineSettings{
		ApartmentID:               s.ApartmentID.Hex(),
		ChannelAccessTokenMasked:  helpers.MaskToken(s.ChannelAccessToken),
		ChannelSecretMasked:       helpers.MaskToken(s.ChannelSecret),
		HasAccessToken:            strings.TrimSpace(s.ChannelAccessToken) != "",
		HasChannelSecret:          strings.TrimSpace(s.ChannelSecret) != "",
		LineOfficialID:            s.LineOfficialID,
		BasicID:                   s.BasicID,
		Enabled:                   s.Enabled,
		AIEnabled:                 s.AIEnabled,
		OwnerLineUserID:           s.OwnerLineUserID,
		WebhookURL:                c.webhookURL(s.ApartmentID),
		MessageMonthlyBill:        s.MessageMonthlyBill,
		MessageMoveInBill:         s.MessageMoveInBill,
		DefaultMessageMonthlyBill: models.DefaultMonthlyBillMessage,
		DefaultMessageMoveInBill:  models.DefaultMoveInBillMessage,
	}
	if !s.ID.IsZero() {
		out.ID = s.ID.Hex()
	}
	if s.BasicID != "" {
		out.FriendURL = "https://line.me/R/ti/p/" + s.BasicID
	}
	if s.WebhookSetUpAt != nil {
		out.WebhookSetUpAt = s.WebhookSetUpAt.Format(time.RFC3339)
	}
	if !s.UpdatedAt.IsZero() {
		out.UpdatedAt = s.UpdatedAt.Format(time.RFC3339)
	}
	return out
}

func (c *LineSettingsController) webhookURL(apartmentID bson.ObjectID) string {
	if c.BaseURL == "" {
		return "/api/line/webhook/" + apartmentID.Hex()
	}
	base := strings.TrimRight(c.BaseURL, "/")
	return base + "/api/line/webhook/" + apartmentID.Hex()
}

// ─── GET /apartments/{apartmentId}/line-settings ────────────────────────────

func (c *LineSettingsController) Get(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	s, err := c.Settings.GetByApartment(ctx, ownerID, apartmentID)
	if errors.Is(err, repositories.ErrNotFound) {
		// Return an empty placeholder so the frontend can render the form
		// without juggling 404s.
		empty := &models.ApartmentLineSettings{ApartmentID: apartmentID}
		helpers.WriteJSON(w, http.StatusOK, map[string]any{"settings": c.toMasked(empty)})
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดการตั้งค่า LINE ไม่สำเร็จ", "load_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"settings": c.toMasked(s)})
}

// ─── PUT /apartments/{apartmentId}/line-settings ────────────────────────────
// Empty/missing token or secret = "do not change" so the owner doesn't have
// to re-paste them every time they edit other fields.
//
// Role gate: this endpoint can write the LINE channel access token /
// channel secret — leaking those compromises the apartment's LINE OA.
// Managers are excluded; only Owner + CoOwner may pass.
func (c *LineSettingsController) Upsert(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, decision, ok := c.resolveApartmentWithRole(w, r)
	if !ok {
		return
	}
	if !helpers.CanEditLineCredentials(decision) {
		helpers.WriteError(w, http.StatusForbidden, "คุณไม่มีสิทธิ์แก้ไขข้อมูล LINE ของหอพัก", "forbidden")
		return
	}

	var req models.UpsertApartmentLineSettingsRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}

	set := bson.M{}
	if req.ChannelAccessToken != nil && strings.TrimSpace(*req.ChannelAccessToken) != "" {
		set["channel_access_token"] = strings.TrimSpace(*req.ChannelAccessToken)
	}
	if req.ChannelSecret != nil && strings.TrimSpace(*req.ChannelSecret) != "" {
		set["channel_secret"] = strings.TrimSpace(*req.ChannelSecret)
	}
	if req.LineOfficialID != nil {
		set["line_official_id"] = strings.TrimSpace(*req.LineOfficialID)
	}
	if req.BasicID != nil {
		set["basic_id"] = strings.TrimSpace(*req.BasicID)
	}
	if req.Enabled != nil {
		set["enabled"] = *req.Enabled
	}
	if req.AIEnabled != nil {
		set["ai_enabled"] = *req.AIEnabled
	}
	if req.OwnerLineUserID != nil {
		set["owner_line_user_id"] = strings.TrimSpace(*req.OwnerLineUserID)
	}
	// Message templates — nil = no change; empty string = clear (will fall
	// back to the default at send time).
	if req.MessageMonthlyBill != nil {
		set["message_monthly_bill"] = strings.TrimRight(*req.MessageMonthlyBill, " \t")
	}
	if req.MessageMoveInBill != nil {
		set["message_move_in_bill"] = strings.TrimRight(*req.MessageMoveInBill, " \t")
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	stored, err := c.Settings.Upsert(ctx, ownerID, apartmentID, set)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "บันทึกการตั้งค่า LINE ไม่สำเร็จ", "save_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"settings": c.toMasked(stored)})
}

// ─── POST /apartments/{apartmentId}/line-settings/test ──────────────────────
// Calls /v2/bot/info to verify the credentials are valid and reachable.
//
// Role gate: although this is "read-only" in the LINE sense, it requires
// being trusted with the channel access token to run, and the auto-fill
// behaviour below writes back to settings. Owner + CoOwner only —
// Managers can't even probe the credentials.
func (c *LineSettingsController) Test(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, decision, ok := c.resolveApartmentWithRole(w, r)
	if !ok {
		return
	}
	if !helpers.CanEditLineCredentials(decision) {
		helpers.WriteError(w, http.StatusForbidden, "คุณไม่มีสิทธิ์แก้ไขข้อมูล LINE ของหอพัก", "forbidden")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	s, err := c.Settings.GetByApartment(ctx, ownerID, apartmentID)
	if errors.Is(err, repositories.ErrNotFound) || s.ChannelAccessToken == "" {
		helpers.WriteError(w, http.StatusBadRequest, "ยังไม่ได้ตั้งค่า Channel Access Token", "no_token")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดการตั้งค่า LINE ไม่สำเร็จ", "load_failed")
		return
	}

	client := helpers.NewLineClient(s.ChannelAccessToken)
	info, err := client.GetBotInfo(ctx)
	if err != nil {
		helpers.WriteError(w, http.StatusBadGateway, "ตรวจสอบ LINE ไม่สำเร็จ: "+err.Error(), "line_unreachable")
		return
	}

	// Auto-fill basicId if the owner left it blank.
	if s.BasicID == "" && info.BasicID != "" {
		_, _ = c.Settings.Upsert(ctx, ownerID, apartmentID, bson.M{"basic_id": info.BasicID})
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"info": info,
	})
}

// resolveApartment is the controller's gateway to the authz chokepoint.
// Returns the APARTMENT'S OWNER user ID (NOT the requester's) so all
// downstream repo calls — which still filter by owner_id — match data
// regardless of whether the requester is the founder or a member.
//
// Use this for read-only endpoints where the role doesn't matter. For
// endpoints that need to gate on role (e.g. the LINE-credentials write
// path), use resolveApartmentWithRole instead.
//
// When c.Authz is nil we fall back to legacy owner-only so the controller
// still functions in isolation (e.g. tests).
func (c *LineSettingsController) resolveApartment(
	w http.ResponseWriter, r *http.Request,
) (bson.ObjectID, bson.ObjectID, bool) {
	ownerID, apartmentID, _, ok := c.resolveApartmentWithRole(w, r)
	return ownerID, apartmentID, ok
}

// resolveApartmentWithRole is the same gateway as resolveApartment but
// also surfaces the AuthDecision so handlers can gate on role (Owner /
// CoOwner / Manager). The LINE-credentials write path uses this to
// exclude Managers from touching the channel access token / secret.
func (c *LineSettingsController) resolveApartmentWithRole(
	w http.ResponseWriter, r *http.Request,
) (bson.ObjectID, bson.ObjectID, *helpers.AuthDecision, bool) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return bson.ObjectID{}, bson.ObjectID{}, nil, false
	}
	apartmentID, ok := parseObjectIDPath(r, "apartmentId")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสหอพักไม่ถูกต้อง", "invalid_id")
		return bson.ObjectID{}, bson.ObjectID{}, nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, apartmentID)
		if err != nil {
			if errors.Is(err, helpers.ErrApartmentNotFound) || errors.Is(err, helpers.ErrForbidden) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
				return bson.ObjectID{}, bson.ObjectID{}, nil, false
			}
			log.Printf("authz error apartment=%s requester=%s: %v",
				apartmentID.Hex(), requesterID.Hex(), err)
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return bson.ObjectID{}, bson.ObjectID{}, nil, false
		}
		return decision.OwnerUserID, apartmentID, decision, true
	}

	// Legacy fallback — pre-multi-user single-owner semantics. We
	// synthesise an Owner decision so role gates that expect a non-nil
	// AuthDecision (e.g. CanEditLineCredentials) still pass for the
	// founding owner.
	if _, err := c.Apartments.GetOwned(ctx, requesterID, apartmentID); err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
		return bson.ObjectID{}, bson.ObjectID{}, nil, false
	}
	legacyDecision := &helpers.AuthDecision{
		OwnerUserID: requesterID,
		Role:        models.RoleOwner,
		IsOwner:     true,
	}
	return requesterID, apartmentID, legacyDecision, true
}

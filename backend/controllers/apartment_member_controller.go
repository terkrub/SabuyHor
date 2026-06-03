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

// ApartmentMemberController owns the /apartments/{id}/members endpoints.
// It's the only controller that mutates apartment_members.
//
// Auth model (delegates entirely to helpers.ApartmentAuthz):
//
//   - GET    /api/apartments/{id}/members        — Owner + CoOwner + Manager
//                                                   (Managers see only display names, not emails)
//   - POST   /api/apartments/{id}/members        — Owner + CoOwner (to add Manager)
//                                                   Owner only (to add CoOwner)
//   - PATCH  /api/apartments/{id}/members/{mid}  — same as POST
//   - DELETE /api/apartments/{id}/members/{mid}  — same as POST (mirrored)
type ApartmentMemberController struct {
	Authz   *helpers.ApartmentAuthz
	Users   *repositories.UserRepository
	Members *repositories.ApartmentMemberRepository
}

func NewApartmentMemberController(
	authz *helpers.ApartmentAuthz,
	users *repositories.UserRepository,
	members *repositories.ApartmentMemberRepository,
) *ApartmentMemberController {
	return &ApartmentMemberController{Authz: authz, Users: users, Members: members}
}

// ─── List ───────────────────────────────────────────────────────────────────

// List returns Owner + all stored members as ApartmentMemberView rows.
// Emails are masked when the viewer is not Owner/CoOwner (Manager peers
// shouldn't see each other's contact info).
func (c *ApartmentMemberController) List(w http.ResponseWriter, r *http.Request) {
	decision, apartmentID, ok := c.resolve(w, r)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	memberRows, err := c.Members.ListByApartment(ctx, apartmentID)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดสมาชิกไม่สำเร็จ", "list_failed")
		return
	}

	// Hydrate display name + email in a single batched query so we don't
	// fan out N lookups for N members.
	ids := make([]bson.ObjectID, 0, len(memberRows)+1)
	ids = append(ids, decision.OwnerUserID)
	for _, m := range memberRows {
		ids = append(ids, m.UserID)
	}
	users, _ := c.Users.ListByIDs(ctx, ids)
	userByID := make(map[bson.ObjectID]models.User, len(users))
	for _, u := range users {
		userByID[u.ID] = u
	}

	canSeeEmails := helpers.CanManageManagers(decision) // owner + co-owner

	out := make([]models.ApartmentMemberView, 0, 1+len(memberRows))

	// Owner row is synthesised from apartment.owner_id — no DB row exists.
	if ownerUser, ok := userByID[decision.OwnerUserID]; ok {
		out = append(out, models.ApartmentMemberView{
			UserID:    ownerUser.ID,
			FullName:  ownerUser.FullName,
			Email:     emailIf(ownerUser.Email, canSeeEmails),
			Role:      models.RoleOwner,
			IsOwner:   true,
			CreatedAt: ownerUser.CreatedAt,
		})
	}
	for _, m := range memberRows {
		u, found := userByID[m.UserID]
		if !found {
			continue // user deleted; skip the orphan row
		}
		out = append(out, models.ApartmentMemberView{
			ID:        m.ID,
			UserID:    m.UserID,
			FullName:  u.FullName,
			Email:     emailIf(u.Email, canSeeEmails),
			Role:      m.Role,
			IsOwner:   false,
			InvitedBy: m.InvitedBy,
			CreatedAt: m.CreatedAt,
		})
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{"members": out, "myRole": decision.Role})
}

// ─── Add ────────────────────────────────────────────────────────────────────

// Add invites an existing SabuyHor user by email. v1 only supports
// adding accounts that already exist — no outbound email infrastructure
// yet. Returns 404 for unknown email so attackers can't enumerate users.
func (c *ApartmentMemberController) Add(w http.ResponseWriter, r *http.Request) {
	decision, apartmentID, ok := c.resolve(w, r)
	if !ok {
		return
	}

	var req models.AddMemberRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	email := helpers.NormalizeEmail(req.Email)
	if email == "" || !helpers.IsValidEmail(email) {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณาระบุอีเมลที่ถูกต้อง", "invalid_email")
		return
	}
	role := models.ApartmentRole(strings.TrimSpace(string(req.Role)))
	if !models.IsKnownStoredRole(role) {
		helpers.WriteError(w, http.StatusBadRequest, "บทบาทไม่ถูกต้อง (manager หรือ co_owner)", "invalid_role")
		return
	}
	if !c.canMutateRole(decision, role) {
		helpers.WriteError(w, http.StatusForbidden, "คุณไม่มีสิทธิ์เพิ่มสมาชิกตำแหน่งนี้", "forbidden_role")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	target, err := c.Users.FindByEmail(ctx, email)
	if err != nil || target == nil {
		// 404 not 400 — don't reveal whether the email exists in our DB.
		helpers.WriteError(w, http.StatusNotFound,
			"ไม่พบบัญชีผู้ใช้ที่มีอีเมลนี้ในระบบ — ผู้ใช้ต้องสมัครก่อน", "user_not_found")
		return
	}
	if target.ID == decision.OwnerUserID {
		helpers.WriteError(w, http.StatusBadRequest,
			"ผู้ใช้นี้เป็นเจ้าของหอพักอยู่แล้ว", "already_owner")
		return
	}

	added, err := c.Members.Add(ctx, apartmentID, target.ID, requesterID(r), role)
	if err != nil {
		if errors.Is(err, repositories.ErrDuplicate) {
			helpers.WriteError(w, http.StatusConflict, "ผู้ใช้นี้เป็นสมาชิกอยู่แล้ว", "already_member")
			return
		}
		helpers.WriteError(w, http.StatusInternalServerError, "เพิ่มสมาชิกไม่สำเร็จ", "add_failed")
		return
	}

	helpers.WriteJSON(w, http.StatusCreated, map[string]any{
		"member": models.ApartmentMemberView{
			ID:        added.ID,
			UserID:    target.ID,
			FullName:  target.FullName,
			Email:     target.Email, // adder can see; they typed it in
			Role:      added.Role,
			IsOwner:   false,
			InvitedBy: added.InvitedBy,
			CreatedAt: added.CreatedAt,
		},
	})
}

// ─── UpdateRole ─────────────────────────────────────────────────────────────

// UpdateRole promotes/demotes between Manager and CoOwner. Only Owner
// can promote *to* CoOwner; CoOwners can demote other CoOwners to
// Manager only if THEY can manage co-owners (no — Owner only). Net
// effect: CoOwner mutations are Owner-only.
func (c *ApartmentMemberController) UpdateRole(w http.ResponseWriter, r *http.Request) {
	decision, apartmentID, ok := c.resolve(w, r)
	if !ok {
		return
	}
	memberID, ok := parseObjectIDPath(r, "memberId")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสสมาชิกไม่ถูกต้อง", "invalid_id")
		return
	}

	var req models.UpdateMemberRoleRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	newRole := models.ApartmentRole(strings.TrimSpace(string(req.Role)))
	if !models.IsKnownStoredRole(newRole) {
		helpers.WriteError(w, http.StatusBadRequest, "บทบาทไม่ถูกต้อง", "invalid_role")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Need the current row to know the BEFORE role for the perm check —
	// promoting Manager→CoOwner needs different perms than demoting
	// CoOwner→Manager.
	existing, err := c.findMemberByID(ctx, apartmentID, memberID)
	if err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบสมาชิก", "not_found")
		return
	}

	// Self-demotion is always allowed: a CoOwner who wants to step
	// down to Manager shouldn't need Owner permission to do it on
	// their own row. Promotion of self IS gated (would be an
	// escalation — see roleRank).
	isSelf := existing.UserID == requesterID(r)
	isPromotion := roleRank(newRole) > roleRank(existing.Role)
	if !isSelf || isPromotion {
		if !c.canMutateRole(decision, existing.Role) || !c.canMutateRole(decision, newRole) {
			helpers.WriteError(w, http.StatusForbidden, "คุณไม่มีสิทธิ์ปรับบทบาทนี้", "forbidden_role")
			return
		}
	}

	updated, err := c.Members.UpdateRole(ctx, apartmentID, memberID, newRole)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบสมาชิก", "not_found")
			return
		}
		helpers.WriteError(w, http.StatusInternalServerError, "ปรับบทบาทไม่สำเร็จ", "update_failed")
		return
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{"member": updated})
}

// ─── Remove ─────────────────────────────────────────────────────────────────

// Remove deletes a member row. Same role-gating as UpdateRole — Owner
// can remove any non-owner; CoOwner can only remove Managers.
func (c *ApartmentMemberController) Remove(w http.ResponseWriter, r *http.Request) {
	decision, apartmentID, ok := c.resolve(w, r)
	if !ok {
		return
	}
	memberID, ok := parseObjectIDPath(r, "memberId")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสสมาชิกไม่ถูกต้อง", "invalid_id")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	existing, err := c.findMemberByID(ctx, apartmentID, memberID)
	if err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบสมาชิก", "not_found")
		return
	}
	// Self-removal ("leave apartment") is always allowed regardless of
	// role — a member should never be locked in. Other removals follow
	// the normal role-mutation gate.
	isSelf := existing.UserID == requesterID(r)
	if !isSelf && !c.canMutateRole(decision, existing.Role) {
		helpers.WriteError(w, http.StatusForbidden, "คุณไม่มีสิทธิ์ลบสมาชิกตำแหน่งนี้", "forbidden_role")
		return
	}

	if err := c.Members.Remove(ctx, apartmentID, memberID); err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบสมาชิก", "not_found")
			return
		}
		helpers.WriteError(w, http.StatusInternalServerError, "ลบสมาชิกไม่สำเร็จ", "remove_failed")
		return
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ─── Helpers ────────────────────────────────────────────────────────────────

// resolve runs the shared auth chokepoint for /apartments/{id}/members
// endpoints. Returns the AuthDecision (so handlers can role-gate
// further) plus the parsed apartment ID.
func (c *ApartmentMemberController) resolve(
	w http.ResponseWriter, r *http.Request,
) (*helpers.AuthDecision, bson.ObjectID, bool) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return nil, bson.ObjectID{}, false
	}
	apartmentID, ok := parseObjectIDPath(r, "apartmentId")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสหอพักไม่ถูกต้อง", "invalid_id")
		return nil, bson.ObjectID{}, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	decision, err := c.Authz.Authorize(ctx, requesterID, apartmentID)
	if err != nil {
		if errors.Is(err, helpers.ErrApartmentNotFound) || errors.Is(err, helpers.ErrForbidden) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
			return nil, bson.ObjectID{}, false
		}
		// Real DB / config failure — surface as 500 with a log line so
		// operators see it. Don't cloak as 404; an outage isn't a
		// privacy concern.
		log.Printf("authz error apartment=%s requester=%s: %v",
			apartmentID.Hex(), requesterID.Hex(), err)
		helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
		return nil, bson.ObjectID{}, false
	}
	return decision, apartmentID, true
}

// canMutateRole returns true when the requester is allowed to add /
// promote / demote / remove a member with the given role.
//
//   - To touch a CoOwner row → must be Owner
//   - To touch a Manager row → must be Owner OR CoOwner
//   - To touch an Owner row → never (Owner row isn't stored anyway)
func (c *ApartmentMemberController) canMutateRole(d *helpers.AuthDecision, role models.ApartmentRole) bool {
	switch role {
	case models.RoleCoOwner:
		return helpers.CanManageCoOwners(d)
	case models.RoleManager:
		return helpers.CanManageManagers(d)
	}
	return false
}

func (c *ApartmentMemberController) findMemberByID(
	ctx context.Context,
	apartmentID, memberID bson.ObjectID,
) (*models.ApartmentMember, error) {
	// Direct (apartmentID, _id) lookup — the unique index on
	// (apartment_id, user_id) plus a doc-level _id makes this an
	// O(1) hit. The query scopes by apartment_id so a forged member
	// ID from another apartment is rejected at the DB layer.
	return c.Members.GetByID(ctx, apartmentID, memberID)
}

// roleRank lets the controller detect "promotion vs demotion" so
// self-edits can demote freely but never promote. Higher number =
// higher privilege.
//
//	Owner    = 3   (synthesised, never stored)
//	CoOwner  = 2
//	Manager  = 1
//	(unknown) = 0
func roleRank(r models.ApartmentRole) int {
	switch r {
	case models.RoleOwner:
		return 3
	case models.RoleCoOwner:
		return 2
	case models.RoleManager:
		return 1
	}
	return 0
}

func emailIf(email string, visible bool) string {
	if visible {
		return email
	}
	return ""
}

// requesterID extracts the JWT user ID (best-effort; falls back to
// zero ObjectID if missing — caller has already authenticated by the
// time we get here, so this can't realistically fail).
func requesterID(r *http.Request) bson.ObjectID {
	id, _ := helpers.CurrentUserID(r.Context())
	return id
}

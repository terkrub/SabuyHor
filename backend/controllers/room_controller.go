package controllers

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// maxBulkRoomsPerRequest caps the number of rooms a single bulk request may
// create to avoid runaway inputs.
const maxBulkRoomsPerRequest = 500

type RoomController struct {
	Rooms      *repositories.RoomRepository
	Apartments *repositories.ApartmentRepository
	// LineUsers + LinkCodes are optional. When wired, Update detects
	// tenant turnovers (tenantName change) and sweeps the room's LINE
	// bindings — old tenants lose access, old 6-digit code is wiped so
	// the new tenant gets a fresh one. nil = skip the sweep (safe but
	// leaves the old tenant linked).
	LineUsers *repositories.ApartmentLineUserRepository
	LinkCodes *repositories.RoomLineLinkCodeRepository
	// CodeSMS (optional) texts the room's 6-digit LINE link code to a NEW
	// tenant's phone (create-with-phone / phone change). nil = no SMS.
	CodeSMS *LineCodeSMS
	// Authz is the multi-user chokepoint. When set, resolveApartment
	// allows Owner / CoOwner / Manager access. When nil it falls back
	// to legacy owner-only. Wired from main.go after construction.
	Authz *helpers.ApartmentAuthz
	// Drafts (optional) lets DeleteAll clear the rooms' create-bill
	// drafts along with the rooms.
	Drafts *repositories.BillDraftRepository
}

func NewRoomController(
	rooms *repositories.RoomRepository,
	apartments *repositories.ApartmentRepository,
) *RoomController {
	return &RoomController{Rooms: rooms, Apartments: apartments}
}

// List returns all rooms for an apartment owned by the current user.
func (c *RoomController) List(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	items, err := c.Rooms.ListByApartment(ctx, ownerID, apartmentID)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดรายการห้องไม่สำเร็จ", "list_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// BulkCreate accepts either generator blocks or an explicit list of numbers
// (or both), expands them into room numbers, skips duplicates, and inserts
// the rest. Afterwards it re-syncs the apartment's room counts.
func (c *RoomController) BulkCreate(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}

	var req models.BulkCreateRoomsRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}

	numbers, err := expandRoomNumbers(req)
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, err.Error(), "invalid_pattern")
		return
	}
	if len(numbers) == 0 {
		helpers.WriteError(w, http.StatusBadRequest, "ไม่มีหมายเลขห้องที่จะสร้าง", "empty_numbers")
		return
	}
	if len(numbers) > maxBulkRoomsPerRequest {
		helpers.WriteError(w, http.StatusBadRequest,
			fmt.Sprintf("สร้างได้ครั้งละไม่เกิน %d ห้อง", maxBulkRoomsPerRequest),
			"too_many")
		return
	}

	// Stamp CreatedByUserID on every bulk-created room. OwnerID gets
	// set inside the repo's BulkCreate from the apartment's principal
	// user; the actor identity has to come from the request context
	// since the repo can't see r.
	actorID := requesterID(r)
	rooms := make([]models.Room, 0, len(numbers))
	for _, n := range numbers {
		rooms = append(rooms, models.Room{Number: n, CreatedByUserID: actorID})
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	created, duplicates, err := c.Rooms.BulkCreate(ctx, ownerID, apartmentID, rooms)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "สร้างห้องไม่สำเร็จ", "create_failed")
		return
	}

	c.syncApartmentCounts(ctx, ownerID, apartmentID)

	// Return the current full list so the client has everything it needs.
	current, _ := c.Rooms.ListByApartment(ctx, ownerID, apartmentID)
	if duplicates == nil {
		duplicates = []string{}
	}
	if current == nil {
		current = []models.Room{}
	}

	helpers.WriteJSON(w, http.StatusCreated, models.BulkCreateRoomsResponse{
		Created:    created,
		Duplicates: duplicates,
		Rooms:      current,
	})
}

// Create inserts a single room with tenant fields in one shot.
func (c *RoomController) Create(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	var req models.CreateRoomRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	req.Number = strings.TrimSpace(req.Number)
	req.TenantName = strings.TrimSpace(req.TenantName)
	req.TenantPhone = strings.TrimSpace(req.TenantPhone)
	req.EmergencyName = strings.TrimSpace(req.EmergencyName)
	req.EmergencyPhone = strings.TrimSpace(req.EmergencyPhone)
	req.BackupCode = strings.TrimSpace(req.BackupCode)

	if req.Number == "" {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณากรอกหมายเลขห้อง", "invalid_number")
		return
	}
	if req.KeyCards < 0 {
		helpers.WriteError(w, http.StatusBadRequest, "จำนวนคีย์การ์ดต้องไม่ติดลบ", "invalid_key_cards")
		return
	}
	if req.Deposit < 0 {
		helpers.WriteError(w, http.StatusBadRequest, "เงินมัดจำต้องไม่ติดลบ", "invalid_deposit")
		return
	}
	if req.RoomPrice != nil && *req.RoomPrice < 0 {
		helpers.WriteError(w, http.StatusBadRequest, "ค่าเช่าต้องไม่ติดลบ", "invalid_room_price")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	rm := &models.Room{
		OwnerID:         ownerID,
		CreatedByUserID: requesterID(r),
		ApartmentID:     apartmentID,
		Number:          req.Number,
		TenantName:      req.TenantName,
		TenantPhone:     req.TenantPhone,
		EmergencyName:   req.EmergencyName,
		EmergencyPhone:  req.EmergencyPhone,
		MoveInAt:        req.MoveInAt,
		MoveOutAt:       req.MoveOutAt,
		KeyCards:        req.KeyCards,
		Deposit:         req.Deposit,
		BackupCode:      req.BackupCode,
		RoomPrice:       req.RoomPrice,
	}
	if err := c.Rooms.Create(ctx, rm); err != nil {
		if repositories.IsDuplicateKey(err) {
			helpers.WriteError(w, http.StatusConflict, "หมายเลขห้องนี้มีอยู่แล้ว", "duplicate_number")
			return
		}
		helpers.WriteError(w, http.StatusInternalServerError, "สร้างห้องไม่สำเร็จ", "create_failed")
		return
	}
	c.syncApartmentCounts(ctx, ownerID, apartmentID)

	// New room with a tenant phone = a move-in: text them the LINE link code.
	if rm.TenantPhone != "" {
		c.CodeSMS.Dispatch(ownerID, apartmentID, rm.ID, rm.Number, rm.TenantPhone)
	}

	helpers.WriteJSON(w, http.StatusCreated, rm)
}

// Update patches tenant and room fields. An empty `tenantName` transitions
// the room to vacant and triggers an availability re-sync.
//
// Authz: this endpoint lives at /rooms/{id} (no apartmentID in path).
// We first load the room unscoped to discover its apartment_id, then
// authz against that — see resolveRoomAccess.
func (c *RoomController) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสห้องไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, _, ok := c.resolveRoomAccess(w, r, id)
	if !ok {
		return
	}

	var req models.UpdateRoomRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}

	set := bson.M{}
	unset := bson.M{}

	if req.Number != nil {
		trimmed := strings.TrimSpace(*req.Number)
		if trimmed == "" {
			helpers.WriteError(w, http.StatusBadRequest, "หมายเลขห้องต้องไม่ว่าง", "invalid_number")
			return
		}
		set["number"] = trimmed
	}
	if req.TenantName != nil {
		set["tenant_name"] = strings.TrimSpace(*req.TenantName)
	}
	if req.TenantPhone != nil {
		set["tenant_phone"] = strings.TrimSpace(*req.TenantPhone)
	}
	if req.EmergencyName != nil {
		set["emergency_name"] = strings.TrimSpace(*req.EmergencyName)
	}
	if req.EmergencyPhone != nil {
		set["emergency_phone"] = strings.TrimSpace(*req.EmergencyPhone)
	}
	if req.MoveInAt != nil {
		if req.MoveInAt.IsZero() {
			unset["move_in_at"] = ""
		} else {
			set["move_in_at"] = req.MoveInAt.UTC()
		}
	}
	if req.MoveOutAt != nil {
		if req.MoveOutAt.IsZero() {
			unset["move_out_at"] = ""
		} else {
			set["move_out_at"] = req.MoveOutAt.UTC()
		}
	}
	if req.KeyCards != nil {
		if *req.KeyCards < 0 {
			helpers.WriteError(w, http.StatusBadRequest, "จำนวนคีย์การ์ดต้องไม่ติดลบ", "invalid_key_cards")
			return
		}
		set["key_cards"] = *req.KeyCards
	}
	if req.Deposit != nil {
		if *req.Deposit < 0 {
			helpers.WriteError(w, http.StatusBadRequest, "เงินมัดจำต้องไม่ติดลบ", "invalid_deposit")
			return
		}
		set["deposit"] = *req.Deposit
	}
	if req.BackupCode != nil {
		set["backup_code"] = strings.TrimSpace(*req.BackupCode)
	}
	if req.RoomPrice != nil {
		if *req.RoomPrice < 0 {
			unset["room_price"] = ""
		} else {
			set["room_price"] = *req.RoomPrice
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Detect tenant turnover BEFORE applying the update so we can
	// compare the old vs new tenant name. Tenant turnover triggers the
	// LINE-binding sweep below (unlink old LINE users + delete the old
	// 6-digit code).
	//
	// Rules:
	//   - req.TenantName == nil       → not editing tenant → not a turnover
	//   - oldName == newName (trimmed) → cosmetic edit → not a turnover
	//   - oldName == "" + newName != "" → vacant → new tenant → not a
	//     turnover (there was nobody to evict; sweep would be a no-op
	//     anyway). We still set the flag so the no-op sweep runs and
	//     keeps the audit-log line consistent.
	//   - oldName != "" + (newName == "" OR newName != oldName) → real
	//     turnover (vacating OR replacement).
	var turnover bool
	var oldName, oldPhone, sweepNewName string
	if req.TenantName != nil || req.TenantPhone != nil {
		existing, getErr := c.Rooms.GetOwned(ctx, ownerID, id)
		if getErr == nil && existing != nil {
			oldName = strings.TrimSpace(existing.TenantName)
			oldPhone = strings.TrimSpace(existing.TenantPhone)
			turnover = tenantTurnover(oldName, oldPhone, req.TenantName, req.TenantPhone)
			sweepNewName = oldName
			if req.TenantName != nil {
				sweepNewName = strings.TrimSpace(*req.TenantName)
			}
		}
	}

	updated, err := c.Rooms.UpdateOwned(ctx, ownerID, id, set, unset)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบห้อง หรือคุณไม่ใช่เจ้าของ", "not_found")
		return
	}
	if err != nil {
		if repositories.IsDuplicateKey(err) {
			helpers.WriteError(w, http.StatusConflict, "หมายเลขห้องนี้มีอยู่แล้ว", "duplicate_number")
			return
		}
		helpers.WriteError(w, http.StatusInternalServerError, "อัปเดตห้องไม่สำเร็จ", "update_failed")
		return
	}
	c.syncApartmentCounts(ctx, ownerID, updated.ApartmentID)

	// Tenant turnover sweep — best-effort. Failures log + continue so a
	// flaky Mongo write doesn't reject the owner's tenant edit.
	if turnover {
		sweepRoomLineBindings(ctx, c.LineUsers, c.LinkCodes,
			ownerID, updated.ApartmentID, id, oldName, sweepNewName)
	}

	// A NEW tenant phone = a move-in (or a corrected number): text the LINE
	// link code. Runs AFTER the turnover sweep so a fresh code is minted for
	// the incoming tenant, never the outgoing one's wiped code. Same-phone
	// saves don't re-text.
	if req.TenantPhone != nil {
		if newPhone := strings.TrimSpace(*req.TenantPhone); newPhone != "" && newPhone != oldPhone {
			c.CodeSMS.Dispatch(ownerID, updated.ApartmentID, id, updated.Number, newPhone)
		}
	}

	helpers.WriteJSON(w, http.StatusOK, updated)
}

// tenantTurnover decides whether a room edit means the room CHANGED HANDS —
// which triggers the LINE-binding sweep (old tenant must lose chat access).
// nil = field not edited in this request. Two independent signals:
//   - name axis: a non-empty old name edited to anything different
//     (vacating OR replacement).
//   - phone axis: a non-empty old phone edited to anything different — a
//     DIFFERENT number is a new tenant moving in, and CLEARING it is the
//     room being vacated (owner's call: vacating must unlink too). Only
//     setting a FIRST phone for the current tenant is not a turnover
//     (there is nobody to evict).
func tenantTurnover(oldName, oldPhone string, newName, newPhone *string) bool {
	if newName != nil && oldName != "" && strings.TrimSpace(*newName) != oldName {
		return true
	}
	if newPhone != nil && oldPhone != "" && strings.TrimSpace(*newPhone) != oldPhone {
		return true
	}
	return false
}

// sweepRoomLineBindings cleans up LINE state for a room that just changed
// hands. Called on tenant turnover from RoomController.Update and from the
// move-in bill flow (a move-in over a previously-occupied room). Two ops:
//  1. Unlink every LINE user record currently pointing at this room
//     → old tenant's bot chat immediately reverts to "please type a
//     6-digit code" (the AI handler short-circuits on missing room_id).
//  2. Delete the room's active 6-digit link code → new tenant must use
//     a freshly-generated code; the old one can't accidentally bind.
//
// Both ops are no-ops when nothing matches (vacant room, never-linked
// tenant) and nil-safe on both repos. Errors are logged, not surfaced —
// the triggering write already succeeded and partial cleanup is better
// than rolling back.
func sweepRoomLineBindings(
	ctx context.Context,
	lineUsers *repositories.ApartmentLineUserRepository,
	linkCodes *repositories.RoomLineLinkCodeRepository,
	ownerID, apartmentID, roomID bson.ObjectID,
	oldName, newName string,
) {
	var unlinked, codesGone int64
	if lineUsers != nil {
		n, err := lineUsers.UnlinkAllByRoom(ctx, ownerID, roomID)
		if err != nil {
			log.Printf("turnover unlink error room=%s err=%v", roomID.Hex(), err)
		}
		unlinked = n
	}
	if linkCodes != nil {
		n, err := linkCodes.DeleteByRoom(ctx, ownerID, apartmentID, roomID)
		if err != nil {
			log.Printf("turnover code-wipe error room=%s err=%v", roomID.Hex(), err)
		}
		codesGone = n
	}
	log.Printf("tenant turnover room=%s old=%q new=%q unlinked=%d codes_deleted=%d",
		roomID.Hex(), oldName, newName, unlinked, codesGone)
}

// Delete removes a single room.
func (c *RoomController) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสห้องไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, existing, ok := c.resolveRoomAccess(w, r, id)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	if err := c.Rooms.DeleteOwned(ctx, ownerID, id); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ลบห้องไม่สำเร็จ", "delete_failed")
		return
	}
	c.syncApartmentCounts(ctx, ownerID, existing.ApartmentID)

	helpers.WriteJSON(w, http.StatusNoContent, nil)
}

// DeleteAll — DELETE /api/apartments/{apartmentId}/rooms
// Removes EVERY room of the apartment in one action, plus the data that
// only exists to serve rooms: LINE bindings (tenant↔room links) and the
// 6-digit link codes, and the rooms' create-bill drafts. KEPT on purpose:
// bills, finance entries and meter history (accounting is never deleted)
// and past tenant requests (they carry room-number snapshots).
//
// Three safety gates:
//   - the ROUTE is behind the platform-admin allowlist (RequireAdmin on
//     ADMIN_PHONES) — regular owners can never reach this handler;
//   - the admin must ALSO hold Owner or Co-Owner on the apartment (being
//     the platform admin alone is not enough — no wiping buildings you
//     have no stake in);
//   - the body must retype the apartment's exact name:
//     {"confirm": "<apartment name>"} — a misfired client call can't wipe
//     a building.
func (c *RoomController) DeleteAll(w http.ResponseWriter, r *http.Request) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	apartmentID, ok := parseObjectIDPath(r, "apartmentId")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสหอพักไม่ถูกต้อง", "invalid_id")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	// Membership: the admin must be Owner or Co-Owner of THIS apartment.
	// Room rows are keyed by the apartment's OWNER id, so deletes use
	// decision.OwnerUserID, never the requester's id directly.
	var ownerID bson.ObjectID
	var apt *models.Apartment
	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, apartmentID)
		if err != nil || decision == nil {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
			return
		}
		if decision.Role != models.RoleOwner && decision.Role != models.RoleCoOwner {
			helpers.WriteError(w, http.StatusForbidden,
				"ต้องเป็นเจ้าของหอหรือเจ้าของร่วมของหอนี้", "forbidden")
			return
		}
		ownerID, apt = decision.OwnerUserID, decision.Apartment
	} else {
		a, err := c.Apartments.GetOwned(ctx, requesterID, apartmentID)
		if err != nil || a == nil {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก", "not_found")
			return
		}
		ownerID, apt = requesterID, a
	}

	var req struct {
		Confirm string `json:"confirm"`
	}
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	if apt == nil || strings.TrimSpace(req.Confirm) != strings.TrimSpace(apt.Name) {
		helpers.WriteError(w, http.StatusBadRequest,
			"กรุณาพิมพ์ชื่อหอพักให้ตรงทุกตัวอักษรเพื่อยืนยันการลบ", "confirm_mismatch")
		return
	}

	deleted, err := c.Rooms.DeleteByApartment(ctx, ownerID, apartmentID)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ลบห้องไม่สำเร็จ", "delete_failed")
		return
	}
	// Room-scoped satellites — best-effort: a failure here must not roll
	// back the room deletion the owner just confirmed.
	if c.LineUsers != nil {
		if _, err := c.LineUsers.DeleteByApartment(ctx, ownerID, apartmentID); err != nil {
			log.Printf("delete-all-rooms: line bindings cleanup apartment=%s: %v", apartmentID.Hex(), err)
		}
	}
	if c.LinkCodes != nil {
		if _, err := c.LinkCodes.DeleteByApartment(ctx, ownerID, apartmentID); err != nil {
			log.Printf("delete-all-rooms: link codes cleanup apartment=%s: %v", apartmentID.Hex(), err)
		}
	}
	if c.Drafts != nil {
		if _, err := c.Drafts.DeleteByApartment(ctx, ownerID, apartmentID); err != nil {
			log.Printf("delete-all-rooms: bill drafts cleanup apartment=%s: %v", apartmentID.Hex(), err)
		}
	}
	c.syncApartmentCounts(ctx, ownerID, apartmentID)

	log.Printf("delete-all-rooms: apartment=%s (%s) rooms=%d by=%s",
		apartmentID.Hex(), apt.Name, deleted, requesterID.Hex())
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"deletedRooms": deleted})
}

// resolveApartment parses {apartmentId} from the path and verifies the
// caller actually owns it. Returns (ownerID, apartmentID, true) on success.
// resolveApartment is the controller's gateway to the authz chokepoint.
// Returns the APARTMENT'S OWNER user ID (NOT the requester's) so all
// downstream repo calls (which still filter by owner_id) match data
// regardless of whether the requester is the founder or a member —
// members' actions effectively act on behalf of the apartment's
// principal user.
//
// When c.Authz is nil we fall back to the legacy owner-only path so
// the controller still functions in isolation (e.g. tests).
func (c *RoomController) resolveApartment(
	w http.ResponseWriter, r *http.Request,
) (bson.ObjectID, bson.ObjectID, bool) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return bson.ObjectID{}, bson.ObjectID{}, false
	}
	apartmentID, ok := parseObjectIDPath(r, "apartmentId")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสหอพักไม่ถูกต้อง", "invalid_id")
		return bson.ObjectID{}, bson.ObjectID{}, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, apartmentID)
		if err != nil {
			if errors.Is(err, helpers.ErrApartmentNotFound) || errors.Is(err, helpers.ErrForbidden) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
				return bson.ObjectID{}, bson.ObjectID{}, false
			}
			log.Printf("authz error apartment=%s requester=%s: %v",
				apartmentID.Hex(), requesterID.Hex(), err)
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return bson.ObjectID{}, bson.ObjectID{}, false
		}
		return decision.OwnerUserID, apartmentID, true
	}

	// Legacy fallback — pre-multi-user single-owner semantics.
	if _, err := c.Apartments.GetOwned(ctx, requesterID, apartmentID); err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
		return bson.ObjectID{}, bson.ObjectID{}, false
	}
	return requesterID, apartmentID, true
}

// resolveRoomAccess is the chokepoint for room-level endpoints that
// take /rooms/{id} (no apartmentId in the path). It:
//
//  1. Loads the room unscoped to discover its apartment_id
//  2. Runs the apartment chokepoint authz against (requester, apartment_id)
//  3. Returns (apartmentOwnerID, room, true) on success
//
// Like resolveApartment, the returned ownerID is the APARTMENT'S
// principal user — so downstream owner-scoped repo calls work for
// members too. Returns false (and writes the response) on auth fail.
func (c *RoomController) resolveRoomAccess(
	w http.ResponseWriter, r *http.Request, roomID bson.ObjectID,
) (bson.ObjectID, *models.Room, bool) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return bson.ObjectID{}, nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	room, err := c.Rooms.GetByIDUnscoped(ctx, roomID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบห้อง หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
			return bson.ObjectID{}, nil, false
		}
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดข้อมูลห้องไม่สำเร็จ", "load_failed")
		return bson.ObjectID{}, nil, false
	}

	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, room.ApartmentID)
		if err != nil {
			if errors.Is(err, helpers.ErrApartmentNotFound) || errors.Is(err, helpers.ErrForbidden) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบห้อง หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
				return bson.ObjectID{}, nil, false
			}
			log.Printf("authz error room=%s apartment=%s requester=%s: %v",
				roomID.Hex(), room.ApartmentID.Hex(), requesterID.Hex(), err)
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return bson.ObjectID{}, nil, false
		}
		return decision.OwnerUserID, room, true
	}

	// Legacy fallback: room.OwnerID must match the requester.
	if room.OwnerID != requesterID {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบห้อง หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
		return bson.ObjectID{}, nil, false
	}
	return requesterID, room, true
}

// syncApartmentCounts updates the apartment's total/available room counts
// from the authoritative rooms collection. Errors are logged only — this
// is best-effort and should never block the primary mutation.
func (c *RoomController) syncApartmentCounts(
	ctx context.Context, ownerID, apartmentID bson.ObjectID,
) {
	syncApartmentRoomCounts(ctx, c.Rooms, c.Apartments, ownerID, apartmentID)
}

// syncApartmentRoomCounts recomputes an apartment's denormalized room counters
// from the rooms collection, which is the authoritative source.
//
// Package-level (not a RoomController method) because occupancy changes OUTSIDE
// room CRUD too: completing a move-in stamps a tenant onto a room and flips it
// vacant → occupied. That path used to skip this, so the apartment card kept
// reporting the room as vacant — an apartment with every room occupied still
// showed "0/63 (0%)". Any code that changes a room's tenant must call this.
func syncApartmentRoomCounts(
	ctx context.Context,
	rooms *repositories.RoomRepository,
	apartments *repositories.ApartmentRepository,
	ownerID, apartmentID bson.ObjectID,
) {
	if rooms == nil || apartments == nil {
		return
	}
	total, err := rooms.CountByApartment(ctx, apartmentID)
	if err != nil {
		return
	}
	vacant, err := rooms.CountVacantByApartment(ctx, apartmentID)
	if err != nil {
		return
	}
	_, _ = apartments.UpdateOwned(ctx, ownerID, apartmentID, bson.M{
		"total_rooms":     int(total),
		"available_rooms": int(vacant),
	})
}

// expandRoomNumbers turns a BulkCreateRoomsRequest into a concrete, de-duped
// sorted list of room numbers.
func expandRoomNumbers(req models.BulkCreateRoomsRequest) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0)

	for idx, b := range req.Blocks {
		if b.Start < 0 || b.End < 0 {
			return nil, fmt.Errorf("บล็อกที่ %d: เลขต้องไม่ติดลบ", idx+1)
		}
		if b.Start > b.End {
			return nil, fmt.Errorf("บล็อกที่ %d: เลขเริ่มต้นต้องน้อยกว่าหรือเท่ากับเลขสุดท้าย", idx+1)
		}
		if b.End-b.Start+1 > maxBulkRoomsPerRequest {
			return nil, fmt.Errorf("บล็อกที่ %d: ช่วงห้องใหญ่เกินไป", idx+1)
		}
		if b.PadWidth < 0 || b.PadWidth > 6 {
			return nil, fmt.Errorf("บล็อกที่ %d: padWidth ต้องอยู่ระหว่าง 0-6", idx+1)
		}
		for i := b.Start; i <= b.End; i++ {
			var num string
			if b.PadWidth > 0 {
				num = fmt.Sprintf("%s%0*d", b.Prefix, b.PadWidth, i)
			} else {
				num = fmt.Sprintf("%s%d", b.Prefix, i)
			}
			num = strings.TrimSpace(num)
			if num == "" || seen[num] {
				continue
			}
			seen[num] = true
			out = append(out, num)
		}
	}

	for _, n := range req.Numbers {
		n = strings.TrimSpace(n)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}

	sort.Strings(out)
	return out, nil
}

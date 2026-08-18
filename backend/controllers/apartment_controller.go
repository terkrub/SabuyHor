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

type ApartmentController struct {
	Apartments    *repositories.ApartmentRepository
	Rooms         *repositories.RoomRepository
	Finance       *repositories.FinanceRepository
	BillTemplates *repositories.BillTemplateRepository
	// Members + Authz are populated in main.go after construction.
	// Optional — when nil, List/Get fall back to owner-only behavior
	// (pre-multi-user semantics).
	Members *repositories.ApartmentMemberRepository
	Authz   *helpers.ApartmentAuthz
	// Users resolves the apartment owner's credit balance to stamp onto
	// Get responses (so non-owner members see the wallet that's actually
	// charged). Optional — when nil, ownerCredits is simply omitted.
	Users *repositories.UserRepository
	// Full-cascade repositories. All optional — Delete logs and skips
	// any nil entry. Wired in main.go. The list mirrors every
	// apartment-scoped collection in the data model; missing one
	// here leaves orphans on apartment delete.
	Bills                  *repositories.BillRepository
	MoveInBills            *repositories.MoveInBillRepository
	MoveOutBills           *repositories.MoveOutBillRepository
	MoveOutDrafts          *repositories.MoveOutDraftRepository
	Reservations           *repositories.ReservationRepository
	Meters                 *repositories.MeterReadingRepository
	MoveInTemplates        *repositories.MoveInTemplateRepository
	ReservationTemplates   *repositories.ReservationTemplateRepository
	LineSettings           *repositories.ApartmentLineSettingsRepository
	LineUsers              *repositories.ApartmentLineUserRepository
	LineLinkCodes          *repositories.RoomLineLinkCodeRepository
	BillAttachments        *repositories.BillAttachmentRepository
	MoveOutRequests        *repositories.MoveOutRequestRepository
	MaintenanceRequests    *repositories.MaintenanceRequestRepository
	MaintenanceAttachments *repositories.MaintenanceAttachmentRepository
	BillReminders          *repositories.BillReminderRepository
	DueDateRequests        *repositories.DueDateChangeRequestRepository
	SlipVerifications      *repositories.SlipVerificationRepository
	LeaseTemplates         *repositories.LeaseTemplateRepository
	LeaseContracts         *repositories.LeaseContractRepository
	LeaseReminders         *repositories.LeaseReminderRepository
	ApartmentProfiles      *repositories.ApartmentProfileRepository
	ExternalAPIKeys        *repositories.ExternalAPIKeyRepository
	BillDrafts             *repositories.BillDraftRepository
}

func NewApartmentController(
	apartments *repositories.ApartmentRepository,
	rooms *repositories.RoomRepository,
	finance *repositories.FinanceRepository,
	billTemplates *repositories.BillTemplateRepository,
) *ApartmentController {
	return &ApartmentController{
		Apartments:    apartments,
		Rooms:         rooms,
		Finance:       finance,
		BillTemplates: billTemplates,
	}
}

// List returns apartments the user can access — apartments they own
// AND apartments they're a member of. Each item carries `myRole` so
// the frontend can gate owner-only UI. Falls back to owner-only when
// member-access plumbing isn't wired (backward compat).
func (c *ApartmentController) List(w http.ResponseWriter, r *http.Request) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	var items []models.Apartment
	memberRoleByApartment := map[bson.ObjectID]models.ApartmentRole{}

	if c.Members != nil {
		// Multi-user path: union of owned + member-of. We list MEMBER
		// rows (not just IDs) in one query so we get the role for
		// each membership in the same pass — kills the previous N+1
		// where each apartment id triggered a separate role lookup.
		myMemberships, listErr := c.Members.ListRolesForUser(ctx, requesterID)
		if listErr != nil {
			// Log but don't fail — partial result (just owned
			// apartments) is better than a 500 for an arguably
			// non-critical membership read.
			log.Printf("warning: load memberships for user=%s failed: %v",
				requesterID.Hex(), listErr)
		}
		memberApartmentIDs := make([]bson.ObjectID, 0, len(myMemberships))
		for _, m := range myMemberships {
			memberApartmentIDs = append(memberApartmentIDs, m.ApartmentID)
			memberRoleByApartment[m.ApartmentID] = m.Role
		}
		items, err = c.Apartments.ListAccessible(ctx, requesterID, memberApartmentIDs)
	} else {
		items, err = c.Apartments.ListByOwner(ctx, requesterID)
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดรายการหอพักไม่สำเร็จ", "list_failed")
		return
	}

	// Stamp myRole on each row.
	for i := range items {
		if items[i].OwnerID == requesterID {
			items[i].MyRole = models.RoleOwner
		} else if role, ok := memberRoleByApartment[items[i].ID]; ok {
			items[i].MyRole = role
		}
	}

	c.applyLiveRoomCounts(ctx, items)

	helpers.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// Get returns one apartment when the requester is owner OR member.
// Sets MyRole on the response so the frontend can gate UI.
// applyLiveRoomCounts overwrites each apartment's denormalized total/available
// room counters with the live truth from the rooms collection.
//
// Those stored counters only stay correct while EVERY code path that changes a
// room's tenant remembers to resync them — and one didn't: completing a move-in
// occupied a room without touching them, so a fully tenanted building reported
// "0/50 (0%)" indefinitely. Rather than hunt for the next path that forgets,
// serve the derived value derived. One aggregation covers the whole list.
//
// Best-effort: on error the stored values are left in place, which is no worse
// than before. The stored fields are still maintained (other code reads them);
// this just guarantees the API never hands out a stale one.
func (c *ApartmentController) applyLiveRoomCounts(ctx context.Context, items []models.Apartment) {
	if c.Rooms == nil || len(items) == 0 {
		return
	}
	ids := make([]bson.ObjectID, 0, len(items))
	for i := range items {
		ids = append(ids, items[i].ID)
	}
	counts, err := c.Rooms.CountsByApartments(ctx, ids)
	if err != nil {
		log.Printf("warning: live room counts failed: %v", err)
		return
	}
	for i := range items {
		// An apartment with NO room records keeps whatever the owner typed into
		// the apartment form — there is nothing authoritative to replace it with,
		// and zeroing it would erase what they entered.
		if rc, ok := counts[items[i].ID]; ok && rc.Total > 0 {
			items[i].TotalRooms = rc.Total
			items[i].AvailableRooms = rc.Vacant
		}
	}
}

// applyLiveRoomCountsOne is the single-apartment variant. It takes a POINTER on
// purpose: passing []models.Apartment{*a} would mutate a copy while the handler
// serializes the original, so the correction would silently do nothing.
func (c *ApartmentController) applyLiveRoomCountsOne(ctx context.Context, a *models.Apartment) {
	if a == nil {
		return
	}
	one := []models.Apartment{*a}
	c.applyLiveRoomCounts(ctx, one)
	a.TotalRooms = one[0].TotalRooms
	a.AvailableRooms = one[0].AvailableRooms
}

func (c *ApartmentController) Get(w http.ResponseWriter, r *http.Request) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสหอพักไม่ถูกต้อง", "invalid_id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Multi-user path goes through the chokepoint helper, which returns
	// the apartment + the requester's role.
	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, id)
		if err != nil {
			if errors.Is(err, helpers.ErrApartmentNotFound) || errors.Is(err, helpers.ErrForbidden) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
				return
			}
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return
		}
		decision.Apartment.MyRole = decision.Role
		// Stamp the OWNER's balance — the wallet bills are charged to —
		// so co-owners/managers see and gate on the right number.
		if c.Users != nil {
			if owner, oErr := c.Users.FindByID(ctx, decision.OwnerUserID.Hex()); oErr == nil && owner != nil {
				bal := owner.TotalSpendable(time.Now().UTC())
				decision.Apartment.OwnerCredits = &bal
			}
		}
		// Live occupancy — this response feeds the sidebar rail, which is where
		// the stale "0/50 (0%)" was showing.
		c.applyLiveRoomCountsOne(ctx, decision.Apartment)
		helpers.WriteJSON(w, http.StatusOK, decision.Apartment)
		return
	}

	// Legacy owner-only path.
	a, err := c.Apartments.GetOwned(ctx, requesterID, id)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดข้อมูลหอพักไม่สำเร็จ", "get_failed")
		return
	}
	a.MyRole = models.RoleOwner
	c.applyLiveRoomCountsOne(ctx, a)
	helpers.WriteJSON(w, http.StatusOK, a)
}

func (c *ApartmentController) Create(w http.ResponseWriter, r *http.Request) {
	ownerID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}

	var req models.CreateApartmentRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Address = strings.TrimSpace(req.Address)
	req.Description = strings.TrimSpace(req.Description)

	if req.Name == "" {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณากรอกชื่อหอพัก", "invalid_name")
		return
	}
	if req.TotalRooms < 0 {
		helpers.WriteError(w, http.StatusBadRequest, "จำนวนห้องต้องไม่ติดลบ", "invalid_rooms")
		return
	}

	// Available rooms default to total rooms (a fresh apartment has no
	// tenants yet, so every room is vacant). Clients can still override
	// explicitly — the eventual Room model will do this programmatically.
	available := req.TotalRooms
	if req.AvailableRooms != nil {
		available = *req.AvailableRooms
		if available < 0 {
			helpers.WriteError(w, http.StatusBadRequest, "จำนวนห้องว่างต้องไม่ติดลบ", "invalid_available")
			return
		}
		if available > req.TotalRooms {
			helpers.WriteError(w, http.StatusBadRequest, "จำนวนห้องว่างต้องไม่เกินจำนวนห้องทั้งหมด", "invalid_available")
			return
		}
	}

	if req.MonthlyRate < 0 {
		helpers.WriteError(w, http.StatusBadRequest, "ค่าเช่าต่อเดือนต้องไม่ติดลบ", "invalid_rate")
		return
	}
	if req.WaterRate < 0 {
		helpers.WriteError(w, http.StatusBadRequest, "ค่าน้ำต่อหน่วยต้องไม่ติดลบ", "invalid_water_rate")
		return
	}
	if req.ElectricRate < 0 {
		helpers.WriteError(w, http.StatusBadRequest, "ค่าไฟต่อหน่วยต้องไม่ติดลบ", "invalid_electric_rate")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Due date / penalty defaults — sensible Thai apartment norms:
	// pay by the 5th, 100฿/day late fee, feature on. Owners can
	// override later via the apartment edit modal.
	dueDay := helpers.DefaultDueDay
	if req.DueDay != nil {
		dueDay = helpers.NormalizeDueDay(*req.DueDay)
	}
	penaltyPerDay := helpers.DefaultPenaltyPerDay
	if req.PenaltyPerDay != nil {
		penaltyPerDay = helpers.NormalizePenaltyPerDay(*req.PenaltyPerDay)
	}
	penaltyEnabled := true
	if req.PenaltyEnabled != nil {
		penaltyEnabled = *req.PenaltyEnabled
	}
	autoReminderEnabled := true
	if req.AutoReminderEnabled != nil {
		autoReminderEnabled = *req.AutoReminderEnabled
	}

	a := &models.Apartment{
		OwnerID:             ownerID,
		Name:                req.Name,
		Address:             req.Address,
		Description:         req.Description,
		TotalRooms:          req.TotalRooms,
		AvailableRooms:      available,
		MonthlyRate:         req.MonthlyRate,
		WaterRate:           req.WaterRate,
		ElectricRate:        req.ElectricRate,
		DueDay:              dueDay,
		PenaltyPerDay:       penaltyPerDay,
		PenaltyEnabled:      penaltyEnabled,
		AutoReminderEnabled: autoReminderEnabled,
	}
	if err := c.Apartments.Create(ctx, a); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "สร้างหอพักไม่สำเร็จ", "create_failed")
		return
	}
	// Stamp myRole = owner — the creator is always the founder. Without
	// this, a freshly-created apartment's response lacks myRole and the
	// frontend renders it as if the user had no role (hides every
	// owner-only button until the next /apartments fetch).
	a.MyRole = models.RoleOwner
	helpers.WriteJSON(w, http.StatusCreated, a)
}

func (c *ApartmentController) Update(w http.ResponseWriter, r *http.Request) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสหอพักไม่ถูกต้อง", "invalid_id")
		return
	}

	var req models.UpdateApartmentRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Authz chokepoint: Owner or CoOwner can edit apartment metadata.
	// Manager cannot — they have operational access but the apartment's
	// name/address/rates are above their pay grade. Falls back to the
	// legacy owner-only path when Authz isn't wired (shouldn't happen
	// in prod but keeps the controller safe in isolation tests).
	var current *models.Apartment
	var ownerID bson.ObjectID
	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, id)
		if err != nil {
			if errors.Is(err, helpers.ErrApartmentNotFound) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
				return
			}
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return
		}
		if !helpers.CanEditApartmentMeta(decision) {
			helpers.WriteError(w, http.StatusForbidden, "คุณไม่มีสิทธิ์แก้ไขข้อมูลหอพัก", "forbidden")
			return
		}
		current = decision.Apartment
		ownerID = decision.OwnerUserID
	} else {
		current, err = c.Apartments.GetOwned(ctx, requesterID, id)
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
			return
		}
		if err != nil {
			helpers.WriteError(w, http.StatusInternalServerError, "โหลดข้อมูลหอพักไม่สำเร็จ", "get_failed")
			return
		}
		ownerID = requesterID
	}

	set := bson.M{}
	if req.Name != nil {
		trimmed := strings.TrimSpace(*req.Name)
		if trimmed == "" {
			helpers.WriteError(w, http.StatusBadRequest, "ชื่อหอพักต้องไม่ว่าง", "invalid_name")
			return
		}
		set["name"] = trimmed
	}
	if req.Address != nil {
		set["address"] = strings.TrimSpace(*req.Address)
	}
	if req.Description != nil {
		set["description"] = strings.TrimSpace(*req.Description)
	}

	nextTotal := current.TotalRooms
	if req.TotalRooms != nil {
		if *req.TotalRooms < 0 {
			helpers.WriteError(w, http.StatusBadRequest, "จำนวนห้องต้องไม่ติดลบ", "invalid_rooms")
			return
		}
		nextTotal = *req.TotalRooms
		set["total_rooms"] = nextTotal
	}

	nextAvailable := current.AvailableRooms
	if req.AvailableRooms != nil {
		if *req.AvailableRooms < 0 {
			helpers.WriteError(w, http.StatusBadRequest, "จำนวนห้องว่างต้องไม่ติดลบ", "invalid_available")
			return
		}
		nextAvailable = *req.AvailableRooms
		set["available_rooms"] = nextAvailable
	}
	if nextAvailable > nextTotal {
		helpers.WriteError(w, http.StatusBadRequest, "จำนวนห้องว่างต้องไม่เกินจำนวนห้องทั้งหมด", "invalid_available")
		return
	}
	// If total shrank below the stored available (and client didn't send
	// available), clamp available to the new total so the invariant holds.
	if req.TotalRooms != nil && req.AvailableRooms == nil && current.AvailableRooms > nextTotal {
		set["available_rooms"] = nextTotal
	}

	if req.MonthlyRate != nil {
		if *req.MonthlyRate < 0 {
			helpers.WriteError(w, http.StatusBadRequest, "ค่าเช่าต่อเดือนต้องไม่ติดลบ", "invalid_rate")
			return
		}
		set["monthly_rate"] = *req.MonthlyRate
	}
	if req.WaterRate != nil {
		if *req.WaterRate < 0 {
			helpers.WriteError(w, http.StatusBadRequest, "ค่าน้ำต่อหน่วยต้องไม่ติดลบ", "invalid_water_rate")
			return
		}
		set["water_rate"] = *req.WaterRate
	}
	if req.ElectricRate != nil {
		if *req.ElectricRate < 0 {
			helpers.WriteError(w, http.StatusBadRequest, "ค่าไฟต่อหน่วยต้องไม่ติดลบ", "invalid_electric_rate")
			return
		}
		set["electric_rate"] = *req.ElectricRate
	}
	if req.DueDay != nil {
		set["due_day"] = helpers.NormalizeDueDay(*req.DueDay)
	}
	if req.DueDateChangeLimit != nil {
		v := *req.DueDateChangeLimit
		if v < 0 {
			v = 0
		}
		if v > 31 {
			v = 31
		}
		set["due_date_change_limit"] = v
	}
	if req.PenaltyPerDay != nil {
		set["penalty_per_day"] = helpers.NormalizePenaltyPerDay(*req.PenaltyPerDay)
	}
	if req.PenaltyEnabled != nil {
		set["penalty_enabled"] = *req.PenaltyEnabled
	}
	if req.AutoReminderEnabled != nil {
		set["auto_reminder_enabled"] = *req.AutoReminderEnabled
	}

	a, err := c.Apartments.UpdateOwned(ctx, ownerID, id, set)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่ใช่เจ้าของ", "not_found")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "อัปเดตหอพักไม่สำเร็จ", "update_failed")
		return
	}

	// Two-way rent sync: when the apartment-level monthly rate changes,
	// mirror it into the bill template's "ค่าเช่าห้อง" line so all surfaces
	// stay consistent. Best-effort — a failure here doesn't undo the
	// successful apartment update.
	if req.MonthlyRate != nil && c.BillTemplates != nil {
		_ = c.BillTemplates.UpdateRentPrice(ctx, ownerID, id, float64(*req.MonthlyRate))
	}

	// Stamp myRole on the response so the frontend doesn't have to
	// re-fetch /apartments/{id} after an edit to refresh its
	// permission gates.
	a.MyRole = c.resolveRoleForResponse(requesterID, ownerID, id, ctx)
	helpers.WriteJSON(w, http.StatusOK, a)
}

// resolveRoleForResponse computes the requester's effective role for an
// apartment using cached state — used to stamp MyRole on responses that
// follow a write (Update). The chokepoint helper has the canonical
// logic; this is just a thin wrapper that handles the "I just updated
// this" case where requester == owner.
func (c *ApartmentController) resolveRoleForResponse(
	requesterID, ownerID, apartmentID bson.ObjectID,
	ctx context.Context,
) models.ApartmentRole {
	if requesterID == ownerID {
		return models.RoleOwner
	}
	if c.Members != nil {
		if m, _ := c.Members.GetByApartmentAndUser(ctx, apartmentID, requesterID); m != nil {
			return m.Role
		}
	}
	return ""
}

func (c *ApartmentController) Delete(w http.ResponseWriter, r *http.Request) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสหอพักไม่ถูกต้อง", "invalid_id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	// Delete apartment is OWNER-ONLY — even CoOwners cannot wipe out
	// the apartment they help run. Authz chokepoint enforces this; the
	// legacy path falls through to GetOwned which only matches owners
	// anyway.
	var ownerID bson.ObjectID
	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, id)
		if err != nil {
			if errors.Is(err, helpers.ErrApartmentNotFound) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
				return
			}
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return
		}
		if !helpers.CanDeleteApartment(decision) {
			helpers.WriteError(w, http.StatusForbidden, "เฉพาะเจ้าของหอเท่านั้นที่ลบหอพักได้", "forbidden")
			return
		}
		ownerID = decision.OwnerUserID
	} else {
		if _, err := c.Apartments.GetOwned(ctx, requesterID, id); err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
				return
			}
			helpers.WriteError(w, http.StatusInternalServerError, "ลบหอพักไม่สำเร็จ", "delete_failed")
			return
		}
		ownerID = requesterID
	}

	// Full cascade: every apartment-scoped collection in the data model
	// gets its rows removed before we delete the apartment doc itself.
	// Two failure-mode tiers:
	//   - Rooms + Finance: hard-fail (return 500). These are core
	//     records the user definitely doesn't want partially-deleted.
	//   - Everything else: best-effort. Log a warning and continue;
	//     orphan rows are residue, not a correctness issue (the
	//     apartment they reference is gone). Failing the request would
	//     leave the apartment AND its rooms deleted with a confusing
	//     500 — worse UX than leaving some orphans behind for cleanup.
	if _, err := c.Rooms.DeleteByApartment(ctx, ownerID, id); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ลบห้องในหอพักไม่สำเร็จ", "delete_failed")
		return
	}
	if _, err := c.Finance.DeleteByApartment(ctx, ownerID, id); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ลบรายการการเงินไม่สำเร็จ", "delete_failed")
		return
	}

	// Best-effort sub-cascades — each repo is optional, each failure
	// logs but does not fail the parent delete.
	bestEffort := func(name string, fn func() error) {
		if err := fn(); err != nil {
			log.Printf("warning: cascade-delete %s apartment=%s err=%v", name, id.Hex(), err)
		}
	}
	if c.Members != nil {
		bestEffort("apartment_members", func() error { _, err := c.Members.DeleteByApartment(ctx, id); return err })
	}
	if c.Bills != nil {
		bestEffort("bills", func() error { _, err := c.Bills.DeleteByApartment(ctx, ownerID, id); return err })
	}
	if c.MoveInBills != nil {
		bestEffort("move_in_bills", func() error { _, err := c.MoveInBills.DeleteByApartment(ctx, ownerID, id); return err })
	}
	if c.MoveOutBills != nil {
		bestEffort("move_out_bills", func() error { _, err := c.MoveOutBills.DeleteByApartment(ctx, ownerID, id); return err })
	}
	if c.MoveOutDrafts != nil {
		bestEffort("move_out_drafts", func() error { _, err := c.MoveOutDrafts.DeleteByApartment(ctx, ownerID, id); return err })
	}
	if c.Reservations != nil {
		bestEffort("reservations", func() error { _, err := c.Reservations.DeleteByApartment(ctx, ownerID, id); return err })
	}
	if c.Meters != nil {
		bestEffort("meter_readings", func() error { _, err := c.Meters.DeleteByApartment(ctx, ownerID, id); return err })
	}
	if c.BillTemplates != nil {
		bestEffort("bill_templates", func() error { _, err := c.BillTemplates.DeleteByApartment(ctx, ownerID, id); return err })
	}
	if c.MoveInTemplates != nil {
		bestEffort("move_in_templates", func() error { _, err := c.MoveInTemplates.DeleteByApartment(ctx, ownerID, id); return err })
	}
	if c.ReservationTemplates != nil {
		bestEffort("reservation_templates", func() error { _, err := c.ReservationTemplates.DeleteByApartment(ctx, ownerID, id); return err })
	}
	if c.ApartmentProfiles != nil {
		bestEffort("apartment_profiles", func() error { _, err := c.ApartmentProfiles.DeleteByApartment(ctx, ownerID, id); return err })
	}
	if c.LineSettings != nil {
		bestEffort("line_settings", func() error { _, err := c.LineSettings.DeleteByApartment(ctx, ownerID, id); return err })
	}
	if c.LineUsers != nil {
		bestEffort("line_users", func() error { _, err := c.LineUsers.DeleteByApartment(ctx, ownerID, id); return err })
	}
	if c.LineLinkCodes != nil {
		bestEffort("line_link_codes", func() error { _, err := c.LineLinkCodes.DeleteByApartment(ctx, ownerID, id); return err })
	}
	if c.BillAttachments != nil {
		bestEffort("bill_attachments", func() error { _, err := c.BillAttachments.DeleteByApartment(ctx, ownerID, id); return err })
	}
	if c.MoveOutRequests != nil {
		bestEffort("move_out_requests", func() error { _, err := c.MoveOutRequests.DeleteByApartment(ctx, id); return err })
	}
	if c.MaintenanceRequests != nil {
		bestEffort("maintenance_requests", func() error { _, err := c.MaintenanceRequests.DeleteByApartment(ctx, id); return err })
	}
	if c.MaintenanceAttachments != nil {
		bestEffort("maintenance_attachments", func() error { _, err := c.MaintenanceAttachments.DeleteByApartment(ctx, id); return err })
	}
	if c.BillReminders != nil {
		bestEffort("bill_reminders", func() error { _, err := c.BillReminders.DeleteByApartment(ctx, id); return err })
	}
	if c.DueDateRequests != nil {
		bestEffort("due_date_change_requests", func() error { _, err := c.DueDateRequests.DeleteByApartment(ctx, id); return err })
	}
	if c.SlipVerifications != nil {
		bestEffort("slip_verifications", func() error { _, err := c.SlipVerifications.DeleteByApartment(ctx, ownerID, id); return err })
	}
	if c.LeaseTemplates != nil {
		bestEffort("lease_templates", func() error { _, err := c.LeaseTemplates.DeleteByApartment(ctx, ownerID, id); return err })
	}
	if c.LeaseContracts != nil {
		bestEffort("lease_contracts", func() error { _, err := c.LeaseContracts.DeleteByApartment(ctx, ownerID, id); return err })
	}
	if c.LeaseReminders != nil {
		bestEffort("lease_reminders", func() error { _, err := c.LeaseReminders.DeleteByApartment(ctx, id); return err })
	}
	if c.ExternalAPIKeys != nil {
		bestEffort("external_api_keys", func() error { _, err := c.ExternalAPIKeys.DeleteByApartment(ctx, ownerID, id); return err })
	}
	if c.BillDrafts != nil {
		bestEffort("bill_drafts", func() error { _, err := c.BillDrafts.DeleteByApartment(ctx, ownerID, id); return err })
	}

	if err := c.Apartments.DeleteOwned(ctx, ownerID, id); err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			// Race: another request already removed it. Treat as success.
			helpers.WriteJSON(w, http.StatusNoContent, nil)
			return
		}
		helpers.WriteError(w, http.StatusInternalServerError, "ลบหอพักไม่สำเร็จ", "delete_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusNoContent, nil)
}

func parseObjectIDPath(r *http.Request, name string) (bson.ObjectID, bool) {
	raw := r.PathValue(name)
	id, err := bson.ObjectIDFromHex(raw)
	if err != nil {
		return bson.ObjectID{}, false
	}
	return id, true
}

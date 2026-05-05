package controllers

import (
	"context"
	"errors"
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

// List returns only apartments owned by the authenticated user.
func (c *ApartmentController) List(w http.ResponseWriter, r *http.Request) {
	ownerID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	items, err := c.Apartments.ListByOwner(ctx, ownerID)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดรายการหอพักไม่สำเร็จ", "list_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (c *ApartmentController) Get(w http.ResponseWriter, r *http.Request) {
	ownerID, err := helpers.CurrentUserID(r.Context())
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

	a, err := c.Apartments.GetOwned(ctx, ownerID, id)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่ใช่เจ้าของ", "not_found")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดข้อมูลหอพักไม่สำเร็จ", "get_failed")
		return
	}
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

	a := &models.Apartment{
		OwnerID:        ownerID,
		Name:           req.Name,
		Address:        req.Address,
		Description:    req.Description,
		TotalRooms:     req.TotalRooms,
		AvailableRooms: available,
		MonthlyRate:    req.MonthlyRate,
		WaterRate:      req.WaterRate,
		ElectricRate:   req.ElectricRate,
	}
	if err := c.Apartments.Create(ctx, a); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "สร้างหอพักไม่สำเร็จ", "create_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusCreated, a)
}

func (c *ApartmentController) Update(w http.ResponseWriter, r *http.Request) {
	ownerID, err := helpers.CurrentUserID(r.Context())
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

	// Load the existing record so we can validate cross-field invariants
	// (available_rooms <= total_rooms) regardless of which fields the client
	// chose to send in the patch.
	current, err := c.Apartments.GetOwned(ctx, ownerID, id)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่ใช่เจ้าของ", "not_found")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดข้อมูลหอพักไม่สำเร็จ", "get_failed")
		return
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

	helpers.WriteJSON(w, http.StatusOK, a)
}

func (c *ApartmentController) Delete(w http.ResponseWriter, r *http.Request) {
	ownerID, err := helpers.CurrentUserID(r.Context())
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

	// Verify ownership up-front so we can't delete rooms of an apartment
	// that doesn't exist or belongs to someone else.
	if _, err := c.Apartments.GetOwned(ctx, ownerID, id); err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่ใช่เจ้าของ", "not_found")
			return
		}
		helpers.WriteError(w, http.StatusInternalServerError, "ลบหอพักไม่สำเร็จ", "delete_failed")
		return
	}

	// Cascade: remove child rooms and finance entries first so the apartment
	// never ends up half-deleted. Every delete below is scoped by owner_id,
	// so a compromised client cannot wipe someone else's data even if they
	// managed to guess an apartment id.
	if _, err := c.Rooms.DeleteByApartment(ctx, ownerID, id); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ลบห้องในหอพักไม่สำเร็จ", "delete_failed")
		return
	}
	if _, err := c.Finance.DeleteByApartment(ctx, ownerID, id); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ลบรายการการเงินไม่สำเร็จ", "delete_failed")
		return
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

package controllers

import (
	"context"
	"errors"
	"fmt"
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

	rooms := make([]models.Room, 0, len(numbers))
	for _, n := range numbers {
		rooms = append(rooms, models.Room{Number: n})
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
		OwnerID:     ownerID,
		ApartmentID: apartmentID,
		Number:      req.Number,
		TenantName:  req.TenantName,
		TenantPhone: req.TenantPhone,
		MoveInAt:    req.MoveInAt,
		MoveOutAt:   req.MoveOutAt,
		KeyCards:    req.KeyCards,
		Deposit:     req.Deposit,
		BackupCode:  req.BackupCode,
		RoomPrice:   req.RoomPrice,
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

	helpers.WriteJSON(w, http.StatusCreated, rm)
}

// Update patches tenant and room fields. An empty `tenantName` transitions
// the room to vacant and triggers an availability re-sync.
func (c *RoomController) Update(w http.ResponseWriter, r *http.Request) {
	ownerID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสห้องไม่ถูกต้อง", "invalid_id")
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

	helpers.WriteJSON(w, http.StatusOK, updated)
}

// Delete removes a single room.
func (c *RoomController) Delete(w http.ResponseWriter, r *http.Request) {
	ownerID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสห้องไม่ถูกต้อง", "invalid_id")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Read first so we know which apartment to re-sync afterward.
	existing, err := c.Rooms.GetOwned(ctx, ownerID, id)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบห้อง หรือคุณไม่ใช่เจ้าของ", "not_found")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ลบห้องไม่สำเร็จ", "delete_failed")
		return
	}

	if err := c.Rooms.DeleteOwned(ctx, ownerID, id); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ลบห้องไม่สำเร็จ", "delete_failed")
		return
	}
	c.syncApartmentCounts(ctx, ownerID, existing.ApartmentID)

	helpers.WriteJSON(w, http.StatusNoContent, nil)
}

// resolveApartment parses {apartmentId} from the path and verifies the
// caller actually owns it. Returns (ownerID, apartmentID, true) on success.
func (c *RoomController) resolveApartment(
	w http.ResponseWriter, r *http.Request,
) (bson.ObjectID, bson.ObjectID, bool) {
	ownerID, err := helpers.CurrentUserID(r.Context())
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
	if _, err := c.Apartments.GetOwned(ctx, ownerID, apartmentID); err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่ใช่เจ้าของ", "not_found")
		return bson.ObjectID{}, bson.ObjectID{}, false
	}
	return ownerID, apartmentID, true
}

// syncApartmentCounts updates the apartment's total/available room counts
// from the authoritative rooms collection. Errors are logged only — this
// is best-effort and should never block the primary mutation.
func (c *RoomController) syncApartmentCounts(
	ctx context.Context, ownerID, apartmentID bson.ObjectID,
) {
	total, err := c.Rooms.CountByApartment(ctx, apartmentID)
	if err != nil {
		return
	}
	vacant, err := c.Rooms.CountVacantByApartment(ctx, apartmentID)
	if err != nil {
		return
	}
	_, _ = c.Apartments.UpdateOwned(ctx, ownerID, apartmentID, bson.M{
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

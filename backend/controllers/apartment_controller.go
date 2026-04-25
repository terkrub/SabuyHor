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
	Apartments *repositories.ApartmentRepository
}

func NewApartmentController(apartments *repositories.ApartmentRepository) *ApartmentController {
	return &ApartmentController{Apartments: apartments}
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

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	a := &models.Apartment{
		OwnerID:     ownerID,
		Name:        req.Name,
		Address:     req.Address,
		Description: req.Description,
		TotalRooms:  req.TotalRooms,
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
	if req.TotalRooms != nil {
		if *req.TotalRooms < 0 {
			helpers.WriteError(w, http.StatusBadRequest, "จำนวนห้องต้องไม่ติดลบ", "invalid_rooms")
			return
		}
		set["total_rooms"] = *req.TotalRooms
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	a, err := c.Apartments.UpdateOwned(ctx, ownerID, id, set)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่ใช่เจ้าของ", "not_found")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "อัปเดตหอพักไม่สำเร็จ", "update_failed")
		return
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
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	if err := c.Apartments.DeleteOwned(ctx, ownerID, id); err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่ใช่เจ้าของ", "not_found")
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

package controllers

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

type FinanceController struct {
	Finance    *repositories.FinanceRepository
	Apartments *repositories.ApartmentRepository
	Rooms      *repositories.RoomRepository
	// Authz is the multi-user chokepoint. When set, resolveApartment /
	// resolveFinanceAccess allow Owner / CoOwner / Manager access. When
	// nil, falls back to legacy owner-only. Wired from main.go after
	// construction.
	Authz *helpers.ApartmentAuthz
}

func NewFinanceController(
	finance *repositories.FinanceRepository,
	apartments *repositories.ApartmentRepository,
	rooms *repositories.RoomRepository,
) *FinanceController {
	return &FinanceController{
		Finance:    finance,
		Apartments: apartments,
		Rooms:      rooms,
	}
}

// List returns ledger entries for an apartment, optionally filtered by
// ?year= and ?month= (1-12). Always owner-scoped.
func (c *FinanceController) List(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	year, _ := strconv.Atoi(r.URL.Query().Get("year"))
	month, _ := strconv.Atoi(r.URL.Query().Get("month"))

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	items, err := c.Finance.ListByApartment(ctx, ownerID, apartmentID, year, month)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดรายการการเงินไม่สำเร็จ", "list_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// Create adds a new entry under the given apartment.
func (c *FinanceController) Create(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	var req models.CreateFinanceEntryRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	entry, errResp, errCode := buildEntryFromCreate(req)
	if errResp != "" {
		helpers.WriteError(w, http.StatusBadRequest, errResp, errCode)
		return
	}
	entry.OwnerID = ownerID
	entry.CreatedByUserID = requesterID(r)
	entry.ApartmentID = apartmentID

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := c.Finance.Create(ctx, entry); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "บันทึกรายการไม่สำเร็จ", "create_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusCreated, entry)
}

func (c *FinanceController) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสรายการไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, _, ok := c.resolveFinanceAccess(w, r, id)
	if !ok {
		return
	}
	var req models.UpdateFinanceEntryRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}

	// Opened before validation because the bill-linked status guard below needs
	// to read the existing entry.
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	set := bson.M{}
	if req.Type != nil {
		if !isValidType(*req.Type) {
			helpers.WriteError(w, http.StatusBadRequest, "ประเภทรายการไม่ถูกต้อง", "invalid_type")
			return
		}
		set["type"] = *req.Type
	}
	if req.Status != nil {
		if !isValidStatus(*req.Status) {
			helpers.WriteError(w, http.StatusBadRequest, "สถานะไม่ถูกต้อง", "invalid_status")
			return
		}
		// A bill-linked entry has TWO writers — this endpoint and the bill's own
		// payment flow — with nothing to reconcile them. Whoever wrote last won,
		// so an owner's edit here silently disagreed with the bill (and a
		// startup repair could overwrite it right back). The bill is the
		// authoritative record of whether its money arrived, so route the change
		// through the bill instead of letting the ledger contradict it.
		existing, gerr := c.Finance.GetOwned(ctx, ownerID, id)
		if gerr == nil && existing != nil && existing.BillID != nil &&
			existing.Status != *req.Status {
			helpers.WriteError(w, http.StatusConflict,
				"รายการนี้ผูกกับบิล — กรุณาเปลี่ยนสถานะชำระที่หน้าบิลแทน",
				"bill_linked_status_readonly")
			return
		}
		set["status"] = *req.Status
	}
	if req.Category != nil {
		set["category"] = strings.TrimSpace(*req.Category)
	}
	if req.Description != nil {
		set["description"] = strings.TrimSpace(*req.Description)
	}
	if req.Amount != nil {
		if *req.Amount < 0 {
			helpers.WriteError(w, http.StatusBadRequest, "จำนวนเงินต้องไม่ติดลบ", "invalid_amount")
			return
		}
		set["amount"] = *req.Amount
	}
	if req.Year != nil {
		if *req.Year < 1900 || *req.Year > 3000 {
			helpers.WriteError(w, http.StatusBadRequest, "ปีไม่ถูกต้อง", "invalid_year")
			return
		}
		set["year"] = *req.Year
	}
	if req.Month != nil {
		if *req.Month < 1 || *req.Month > 12 {
			helpers.WriteError(w, http.StatusBadRequest, "เดือนต้องอยู่ระหว่าง 1-12", "invalid_month")
			return
		}
		set["month"] = *req.Month
	}
	if req.OccurredAt != nil {
		set["occurred_at"] = req.OccurredAt.UTC()
	}

	updated, err := c.Finance.UpdateOwned(ctx, ownerID, id, set)
	if errors.Is(err, repositories.ErrNotFound) {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบรายการ หรือคุณไม่ใช่เจ้าของ", "not_found")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "อัปเดตรายการไม่สำเร็จ", "update_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, updated)
}

func (c *FinanceController) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสรายการไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, _, ok := c.resolveFinanceAccess(w, r, id)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	if err := c.Finance.DeleteOwned(ctx, ownerID, id); err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบรายการ หรือคุณไม่ใช่เจ้าของ", "not_found")
			return
		}
		helpers.WriteError(w, http.StatusInternalServerError, "ลบรายการไม่สำเร็จ", "delete_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusNoContent, nil)
}

// Summary aggregates all apartments for the authenticated user into a
// single yearly snapshot. This is what the dashboard shows.
func (c *FinanceController) Summary(w http.ResponseWriter, r *http.Request) {
	ownerID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	year, _ := strconv.Atoi(r.URL.Query().Get("year"))
	if year <= 0 {
		year = time.Now().Year()
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	monthly, err := c.Finance.YearlyBuckets(ctx, ownerID, nil, year)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดสรุปการเงินไม่สำเร็จ", "summary_failed")
		return
	}
	var income, expense, outstanding int64
	for _, m := range monthly {
		income += m.Income
		expense += m.Expense
		outstanding += m.Outstanding
	}

	// Room totals across every apartment the owner has.
	vacant, totalRooms, err := c.computeRoomTotals(ctx, ownerID)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดข้อมูลห้องไม่สำเร็จ", "rooms_failed")
		return
	}

	helpers.WriteJSON(w, http.StatusOK, models.FinanceSummary{
		Year:        year,
		Income:      income,
		Expense:     expense,
		Balance:     income - expense,
		Outstanding: outstanding,
		VacantRooms: vacant,
		TotalRooms:  totalRooms,
		Monthly:     monthly,
	})
}

// ApartmentSummary returns monthly buckets + totals for ONE apartment.
// Used by the per-apartment finance page.
func (c *FinanceController) ApartmentSummary(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	year, _ := strconv.Atoi(r.URL.Query().Get("year"))
	if year <= 0 {
		year = time.Now().Year()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	monthly, err := c.Finance.YearlyBuckets(ctx, ownerID, &apartmentID, year)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดสรุปการเงินไม่สำเร็จ", "summary_failed")
		return
	}
	var income, expense, outstanding int64
	for _, m := range monthly {
		income += m.Income
		expense += m.Expense
		outstanding += m.Outstanding
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"year":        year,
		"income":      income,
		"expense":     expense,
		"balance":     income - expense,
		"outstanding": outstanding,
		"monthly":     monthly,
	})
}

// resolveApartment is the controller's gateway to the authz chokepoint.
// Returns the APARTMENT'S OWNER user ID (NOT the requester's) so all
// downstream owner-scoped repo calls (which still filter by owner_id)
// match data regardless of whether the requester is the founder or a
// member — members' actions effectively act on behalf of the
// apartment's principal user.
//
// When c.Authz is nil we fall back to the legacy owner-only path so the
// controller still functions in isolation (e.g. tests).
func (c *FinanceController) resolveApartment(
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

// resolveFinanceAccess is the chokepoint for finance-level endpoints
// that take /finance/{id} (no apartmentId in the path). It:
//
//  1. Loads the finance entry unscoped to discover its apartment_id
//  2. Runs the apartment chokepoint authz against (requester, apartment_id)
//  3. Returns (apartmentOwnerID, entry, true) on success
//
// Like resolveApartment, the returned ownerID is the APARTMENT'S
// principal user — so downstream owner-scoped repo calls work for
// members too. Returns false (and writes the response) on auth fail.
func (c *FinanceController) resolveFinanceAccess(
	w http.ResponseWriter, r *http.Request, entryID bson.ObjectID,
) (bson.ObjectID, *models.FinanceEntry, bool) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return bson.ObjectID{}, nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	entry, err := c.Finance.GetByIDUnscoped(ctx, entryID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบรายการ หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
			return bson.ObjectID{}, nil, false
		}
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดข้อมูลรายการไม่สำเร็จ", "load_failed")
		return bson.ObjectID{}, nil, false
	}

	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, entry.ApartmentID)
		if err != nil {
			if errors.Is(err, helpers.ErrApartmentNotFound) || errors.Is(err, helpers.ErrForbidden) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบรายการ หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
				return bson.ObjectID{}, nil, false
			}
			log.Printf("authz error finance=%s apartment=%s requester=%s: %v",
				entryID.Hex(), entry.ApartmentID.Hex(), requesterID.Hex(), err)
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return bson.ObjectID{}, nil, false
		}
		return decision.OwnerUserID, entry, true
	}

	// Legacy fallback: entry.OwnerID must match the requester.
	if entry.OwnerID != requesterID {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบรายการ หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
		return bson.ObjectID{}, nil, false
	}
	return requesterID, entry, true
}

// computeRoomTotals returns (vacantRooms, totalRooms) summed across every
// apartment owned by the user. Used by the dashboard summary.
func (c *FinanceController) computeRoomTotals(
	ctx context.Context, ownerID bson.ObjectID,
) (int64, int64, error) {
	apts, err := c.Apartments.ListByOwner(ctx, ownerID)
	if err != nil {
		return 0, 0, err
	}
	var vacant, total int64
	for _, a := range apts {
		v, err := c.Rooms.CountVacantByApartment(ctx, a.ID)
		if err != nil {
			return 0, 0, err
		}
		t, err := c.Rooms.CountByApartment(ctx, a.ID)
		if err != nil {
			return 0, 0, err
		}
		vacant += v
		total += t
	}
	return vacant, total, nil
}

func buildEntryFromCreate(req models.CreateFinanceEntryRequest) (*models.FinanceEntry, string, string) {
	if !isValidType(req.Type) {
		return nil, "ประเภทรายการไม่ถูกต้อง", "invalid_type"
	}
	if req.Status == "" {
		req.Status = models.FinanceStatusPaid
	}
	if !isValidStatus(req.Status) {
		return nil, "สถานะไม่ถูกต้อง", "invalid_status"
	}
	if req.Amount < 0 {
		return nil, "จำนวนเงินต้องไม่ติดลบ", "invalid_amount"
	}
	now := time.Now()
	occurred := now
	if req.OccurredAt != nil && !req.OccurredAt.IsZero() {
		occurred = req.OccurredAt.UTC()
	}
	year := req.Year
	month := req.Month
	if year == 0 {
		year = occurred.Year()
	}
	if month == 0 {
		month = int(occurred.Month())
	}
	if year < 1900 || year > 3000 {
		return nil, "ปีไม่ถูกต้อง", "invalid_year"
	}
	if month < 1 || month > 12 {
		return nil, "เดือนต้องอยู่ระหว่าง 1-12", "invalid_month"
	}
	return &models.FinanceEntry{
		Type:        req.Type,
		Status:      req.Status,
		Category:    strings.TrimSpace(req.Category),
		Description: strings.TrimSpace(req.Description),
		Amount:      req.Amount,
		Year:        year,
		Month:       month,
		OccurredAt:  occurred,
	}, "", ""
}

func isValidType(t models.FinanceEntryType) bool {
	return t == models.FinanceTypeIncome || t == models.FinanceTypeExpense
}

func isValidStatus(s models.FinanceEntryStatus) bool {
	return s == models.FinanceStatusPaid || s == models.FinanceStatusPending
}

package controllers

// ─── External digital-meter API ──────────────────────────────────────────────
//
// Lets a smart-meter gateway push CURRENT cumulative register values (water /
// electric) per room, so the bill generator's meter fields are already filled
// when the owner creates bills. Writes the SAME meter_readings rows the
// "บันทึกค่ามิเตอร์" button and bill-create path upsert — the generator's
// prefill (GetMeterReadings) picks them up with no other change.
//
// Authentication: per-apartment API key (scope "meter"), passed as
//   X-API-Key: sbh_…        or     Authorization: Bearer sbh_…
// Only the SHA-256 of the key is stored; the raw key is shown once at
// generation. One active key per apartment; regenerate revokes the old one.
//
// Semantics per reading:
//   - `water` / `electric` are the meter's CURRENT cumulative values →
//     stored as the period's "after".
//   - "before" is preserved from the existing period row, else auto-filled
//     from last month's "after", else 0 — same chain the UI uses.
//   - target period defaults to the current Bangkok month; year/month in the
//     body override it (e.g. a gateway flushing yesterday's midnight read on
//     the 1st can still target the closed month).
//   - rooms are addressed by their room NUMBER (the integrator-visible id).

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

const (
	meterAPIKeyPrefix   = "sbh_"
	meterAPIKeyBytes    = 24  // 48 hex chars after the prefix
	maxExternalReadings = 200 // per request
	maxMeterValue       = 1e9 // registers are 5-8 digits; 10^9 is silly data
)

type ExternalMeterController struct {
	Authz  *helpers.ApartmentAuthz
	Keys   *repositories.ExternalAPIKeyRepository
	Rooms  *repositories.RoomRepository
	Meters *repositories.MeterReadingRepository
	Bills  *repositories.BillTemplateRepository
	Aparts *repositories.ApartmentRepository
	// Issued bills — used to detect "this month is already billed" so new
	// readings roll into NEXT month instead of drifting a billed period.
	// nil disables the roll (readings always land in the requested period).
	IssuedBills *repositories.BillRepository
	// AuthAttempts throttles requests per client IP BEFORE the key lookup,
	// so keyless garbage can't drive unthrottled DB queries. Wired in
	// main.go; nil disables (tests).
	AuthAttempts *helpers.KeyedLimiter
	limiters     sync.Map // key-hash → *rateBucket
}

// ─── Owner-facing key management (JWT-protected routes) ─────────────────────

// resolveApartment authorizes key management. A standing machine credential
// is at least as sensitive as the LINE channel secret, so the same rule
// applies: Owner/CoOwner only — Managers cannot mint or revoke keys
// (helpers.CanEditLineCredentials is the codebase's precedent).
// Returns (ownerID, apartmentID, requesterID, ok).
func (c *ExternalMeterController) resolveApartment(
	w http.ResponseWriter, r *http.Request,
) (bson.ObjectID, bson.ObjectID, bson.ObjectID, bool) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return bson.ObjectID{}, bson.ObjectID{}, bson.ObjectID{}, false
	}
	apartmentID, ok := parseObjectIDPath(r, "apartmentId")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสหอพักไม่ถูกต้อง", "invalid_id")
		return bson.ObjectID{}, bson.ObjectID{}, bson.ObjectID{}, false
	}
	if c.Authz == nil {
		return requesterID, apartmentID, requesterID, true
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	decision, err := c.Authz.Authorize(ctx, requesterID, apartmentID)
	if err != nil || decision == nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
		return bson.ObjectID{}, bson.ObjectID{}, bson.ObjectID{}, false
	}
	if !helpers.CanEditLineCredentials(decision) {
		helpers.WriteError(w, http.StatusForbidden,
			"เฉพาะเจ้าของหอ/เจ้าของร่วมเท่านั้นที่จัดการ API key ได้", "forbidden")
		return bson.ObjectID{}, bson.ObjectID{}, bson.ObjectID{}, false
	}
	// Meter rows are keyed by the apartment's OWNER id (same convention as
	// the bill endpoints) — team members act on the owner's data.
	return decision.OwnerUserID, apartmentID, requesterID, true
}

// GetKey — GET /api/apartments/{apartmentId}/meter-api-key
func (c *ExternalMeterController) GetKey(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, _, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	k, err := c.Keys.GetActiveByApartment(ctx, ownerID, apartmentID, models.ExternalAPIKeyScopeMeter)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดข้อมูลไม่สำเร็จ", "load_failed")
		return
	}
	if k == nil {
		helpers.WriteJSON(w, http.StatusOK, map[string]any{"exists": false})
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"exists": true, "prefix": k.Prefix, "createdAt": k.CreatedAt, "lastUsedAt": k.LastUsedAt,
	})
}

// GenerateKey — POST /api/apartments/{apartmentId}/meter-api-key
// Returns the full key EXACTLY ONCE. Regenerating revokes the previous key.
func (c *ExternalMeterController) GenerateKey(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, requesterID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	raw := make([]byte, meterAPIKeyBytes)
	if _, err := rand.Read(raw); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "สร้างคีย์ไม่สำเร็จ", "keygen_failed")
		return
	}
	apiKey := meterAPIKeyPrefix + hex.EncodeToString(raw)

	k := &models.ExternalAPIKey{
		OwnerID:     ownerID,
		ApartmentID: apartmentID,
		Scope:       models.ExternalAPIKeyScopeMeter,
		KeyHash:     HashExternalAPIKey(apiKey),
		Prefix:      apiKey[:len(meterAPIKeyPrefix)+8],
		CreatedBy:   requesterID,
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := c.Keys.Rotate(ctx, k); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "สร้างคีย์ไม่สำเร็จ", "keygen_failed")
		return
	}
	c.dropLimiters() // old key's bucket is garbage now
	log.Printf("meter-api: key rotated apartment=%s prefix=%s by=%s",
		apartmentID.Hex(), k.Prefix, requesterID.Hex())
	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"apiKey": apiKey, "prefix": k.Prefix, "createdAt": k.CreatedAt,
	})
}

// RevokeKey — DELETE /api/apartments/{apartmentId}/meter-api-key
func (c *ExternalMeterController) RevokeKey(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, requesterID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	n, err := c.Keys.Revoke(ctx, ownerID, apartmentID, models.ExternalAPIKeyScopeMeter)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ยกเลิกคีย์ไม่สำเร็จ", "revoke_failed")
		return
	}
	c.dropLimiters() // drop the revoked key's bucket
	log.Printf("meter-api: key revoked apartment=%s n=%d by=%s", apartmentID.Hex(), n, requesterID.Hex())
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"revoked": n > 0})
}

// ─── External endpoints (API-key auth) ──────────────────────────────────────

// authenticate resolves the API key on the request. Writes the error response
// itself when auth fails. The per-IP AuthAttempts limiter runs BEFORE the DB
// lookup so keyless garbage can't drive unthrottled Mongo queries.
func (c *ExternalMeterController) authenticate(w http.ResponseWriter, r *http.Request) *models.ExternalAPIKey {
	if c.AuthAttempts != nil && !c.AuthAttempts.Allow(clientIPForRate(r)) {
		w.Header().Set("Retry-After", "60")
		helpers.WriteError(w, http.StatusTooManyRequests, "too many attempts — slow down", "rate_limited")
		return nil
	}
	raw := strings.TrimSpace(r.Header.Get("X-API-Key"))
	if raw == "" {
		// RFC 7235: the auth scheme is case-insensitive ("bearer" is valid).
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
			raw = strings.TrimSpace(auth[7:])
		}
	}
	if raw == "" || !strings.HasPrefix(raw, meterAPIKeyPrefix) {
		helpers.WriteError(w, http.StatusUnauthorized,
			"missing or malformed API key (use X-API-Key or Authorization: Bearer)", "unauthorized")
		return nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	k, err := c.Keys.FindActiveByHash(ctx, HashExternalAPIKey(raw))
	if err != nil || k == nil || k.Scope != models.ExternalAPIKeyScopeMeter {
		helpers.WriteError(w, http.StatusUnauthorized, "invalid or revoked API key", "unauthorized")
		return nil
	}
	ok, retryAfter, touch := c.allowRate(k.KeyHash)
	if !ok {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		helpers.WriteError(w, http.StatusTooManyRequests,
			"rate limit exceeded (120/min, burst 120)", "rate_limited")
		return nil
	}
	if touch { // debounced to once a minute; bounded so a Mongo stall can't pile up goroutines
		go func(id bson.ObjectID) {
			tctx, tcancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer tcancel()
			c.Keys.TouchLastUsed(tctx, id)
		}(k.ID)
	}
	return k
}

// clientIPForRate keys the pre-auth limiter. Trusts X-Forwarded-For's first
// hop when present (the app runs behind a reverse proxy in production).
func clientIPForRate(r *http.Request) string {
	if xf := r.Header.Get("X-Forwarded-For"); xf != "" {
		if i := strings.IndexByte(xf, ','); i > 0 {
			return strings.TrimSpace(xf[:i])
		}
		return strings.TrimSpace(xf)
	}
	host := r.RemoteAddr
	if i := strings.LastIndexByte(host, ':'); i > 0 {
		host = host[:i]
	}
	return host
}

// rateBucket is a token bucket: burst = the full documented 120/min, refill
// 2/s. lastTouch debounces the last_used_at write to once a minute.
type rateBucket struct {
	mu        sync.Mutex
	tokens    float64
	last      time.Time
	lastTouch time.Time
}

const rateBurst = 120

// allowRate consumes one token. When rejected, the second return is the
// seconds until a token is available (for Retry-After). The third return is
// whether last_used_at should be stamped this request (debounced to 1/min).
func (c *ExternalMeterController) allowRate(keyHash string) (bool, int, bool) {
	v, _ := c.limiters.LoadOrStore(keyHash, &rateBucket{tokens: rateBurst, last: time.Now()})
	b := v.(*rateBucket)
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	b.tokens = math.Min(rateBurst, b.tokens+now.Sub(b.last).Seconds()*2)
	b.last = now
	if b.tokens < 1 {
		return false, int(math.Ceil((1 - b.tokens) / 2)), false
	}
	b.tokens--
	touch := now.Sub(b.lastTouch) > time.Minute
	if touch {
		b.lastTouch = now
	}
	return true, 0, touch
}

// dropLimiters clears every rate bucket (called on key rotation/revocation
// so revoked keys don't pin map entries for the process lifetime).
func (c *ExternalMeterController) dropLimiters() {
	c.limiters.Range(func(k, _ any) bool {
		c.limiters.Delete(k)
		return true
	})
}

// Me — GET /api/external/v1/me — connectivity check for integrators.
func (c *ExternalMeterController) Me(w http.ResponseWriter, r *http.Request) {
	k := c.authenticate(w, r)
	if k == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	name := ""
	if apt, err := c.Aparts.GetOwned(ctx, k.OwnerID, k.ApartmentID); err == nil && apt != nil {
		name = apt.Name
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"apartmentId": k.ApartmentID.Hex(), "apartmentName": name, "scope": k.Scope,
	})
}

// externalMeterResolution is how the water/electric values map onto the
// apartment's bill-template items.
type externalMeterResolution struct {
	waterID, electricID       string
	waterFound, electricFound bool
	hasTemplate               bool
}

// externalMeterItems resolves the template items in two passes — exact id
// first, then label keywords — independently per utility, so one item can't
// be claimed by the wrong side while a better match exists. When no template
// exists yet, the conventional ids are used (found=true: the default
// template the app creates uses exactly those ids). When a template EXISTS
// but has no matching metered item, found=false — the caller must REJECT
// that utility instead of writing rows the bill generator would never
// surface.
func (c *ExternalMeterController) externalMeterItems(
	ctx context.Context, ownerID, apartmentID bson.ObjectID,
) externalMeterResolution {
	res := externalMeterResolution{waterID: "water", electricID: "electric"}
	tpl, err := c.Bills.GetByApartment(ctx, ownerID, apartmentID)
	if err != nil || tpl == nil {
		res.waterFound, res.electricFound = true, true
		return res
	}
	res.hasTemplate = true
	for _, it := range tpl.Items { // pass 1: exact conventional ids
		if !it.HasMeter {
			continue
		}
		if it.ID == "water" && !res.waterFound {
			res.waterID, res.waterFound = it.ID, true
		}
		if it.ID == "electric" && !res.electricFound {
			res.electricID, res.electricFound = it.ID, true
		}
	}
	for _, it := range tpl.Items { // pass 2: label keywords
		if !it.HasMeter {
			continue
		}
		label := strings.ToLower(it.Label)
		if !res.waterFound && (strings.Contains(it.Label, "น้ำ") || strings.Contains(label, "water") || strings.Contains(it.Label, "ประปา")) {
			res.waterID, res.waterFound = it.ID, true
		}
		if !res.electricFound && (strings.Contains(it.Label, "ไฟ") || strings.Contains(label, "elec")) {
			res.electricID, res.electricFound = it.ID, true
		}
	}
	return res
}

// conflict reports whether both utilities resolved onto the SAME template
// item (e.g. a single "ค่าน้ำ+ค่าไฟ เหมารวม" combined item) — accepting both
// values would silently overwrite one with the other.
func (m externalMeterResolution) conflict() bool {
	return m.waterFound && m.electricFound && m.waterID == m.electricID
}

// Rooms — GET /api/external/v1/rooms — lists room numbers + the current
// period's stored values so integrators can verify their mapping.
func (c *ExternalMeterController) ListRooms(w http.ResponseWriter, r *http.Request) {
	k := c.authenticate(w, r)
	if k == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	year, month := currentBangkokPeriod()
	items := c.externalMeterItems(ctx, k.OwnerID, k.ApartmentID)

	rooms, err := c.Rooms.ListByApartment(ctx, k.OwnerID, k.ApartmentID)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "load failed", "load_failed")
		return
	}
	// Rooms already billed this month report the NEXT month (that's where
	// their new readings land) so integrators see the same period the
	// submit endpoint will use.
	billedRooms := map[bson.ObjectID]bool{}
	if c.IssuedBills != nil {
		if bl, err := c.IssuedBills.ListByApartment(ctx, k.OwnerID, k.ApartmentID, year, month); err == nil {
			for i := range bl {
				if bl[i].Status != models.BillStatusVoid {
					billedRooms[bl[i].RoomID] = true
				}
			}
		}
	}
	out := make([]map[string]any, 0, len(rooms))
	for i := range rooms {
		rm := &rooms[i]
		ry, rmn := year, month
		if billedRooms[rm.ID] {
			if rmn >= 12 {
				ry, rmn = ry+1, 1
			} else {
				rmn++
			}
		}
		row := map[string]any{"room": rm.Number, "period": fmt.Sprintf("%04d-%02d", ry, rmn), "billed": billedRooms[rm.ID]}
		if reads, err := c.Meters.GetReadingsByPeriod(ctx, k.OwnerID, k.ApartmentID, rm.ID, ry, rmn); err == nil {
			for _, rd := range reads {
				entry := map[string]any{"before": rd.Before, "after": rd.After}
				switch rd.ItemID {
				case items.waterID:
					row["water"] = entry
				case items.electricID:
					row["electric"] = entry
				}
			}
		}
		out = append(out, row)
	}
	meters := map[string]any{}
	if items.waterFound {
		meters["waterItemId"] = items.waterID
	}
	if items.electricFound {
		meters["electricItemId"] = items.electricID
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"period": map[string]int{"year": year, "month": month},
		"meters": meters,
		"rooms":  out,
	})
}

// externalReadingRow is one room's submission. Water/electric are pointers so
// a gateway that only meters electricity can omit water entirely.
type externalReadingRow struct {
	Room     string   `json:"room"`
	Water    *float64 `json:"water,omitempty"`
	Electric *float64 `json:"electric,omitempty"`
}

type externalReadingsRequest struct {
	Year     int                  `json:"year,omitempty"`
	Month    int                  `json:"month,omitempty"`
	Readings []externalReadingRow `json:"readings"`
}

// SubmitReadings — POST /api/external/v1/meter-readings
func (c *ExternalMeterController) SubmitReadings(w http.ResponseWriter, r *http.Request) {
	k := c.authenticate(w, r)
	if k == nil {
		return
	}
	// Cap the body BEFORE decoding — the 200-row check below runs after
	// decode and wouldn't stop a multi-GB payload. 1 MB fits 200 rows many
	// times over. Decode LENIENTLY (unknown fields tolerated): gateways
	// attach vendor metadata (deviceId, ts, …) and must not lose the whole
	// batch over it.
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		helpers.WriteError(w, http.StatusRequestEntityTooLarge,
			"request body too large (max 1 MB)", "body_too_large")
		return
	}
	var req externalReadingsRequest
	if err := json.Unmarshal(body, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error(), "invalid_body")
		return
	}
	year, month := currentBangkokPeriod()
	explicitPeriod := req.Year != 0 || req.Month != 0
	if explicitPeriod {
		if req.Year < 2020 || req.Year > 2100 || req.Month < 1 || req.Month > 12 {
			helpers.WriteError(w, http.StatusBadRequest, "invalid year/month", "invalid_period")
			return
		}
		year, month = req.Year, req.Month
	}
	if len(req.Readings) == 0 {
		helpers.WriteError(w, http.StatusBadRequest, "readings is empty", "empty_readings")
		return
	}
	if len(req.Readings) > maxExternalReadings {
		helpers.WriteError(w, http.StatusBadRequest,
			fmt.Sprintf("too many readings (max %d per request)", maxExternalReadings), "too_many_readings")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()

	// Room lookup, built once per request: exact number first, then the
	// normalized form — but a normalized form shared by two DIFFERENT rooms
	// ("A01" vs "a 01") is ambiguous and must fail loudly, never silently
	// pick one.
	rooms, err := c.Rooms.ListByApartment(ctx, k.OwnerID, k.ApartmentID)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "load failed", "load_failed")
		return
	}
	exact := make(map[string]*models.Room, len(rooms))
	norm := make(map[string]*models.Room, len(rooms))
	normDup := map[string]bool{}
	for i := range rooms {
		exact[strings.TrimSpace(rooms[i].Number)] = &rooms[i]
		n := normalizeRoomNumber(rooms[i].Number)
		if _, exists := norm[n]; exists {
			normDup[n] = true
		} else {
			norm[n] = &rooms[i]
		}
	}
	lookupRoom := func(q string) (*models.Room, string) {
		if rm := exact[strings.TrimSpace(q)]; rm != nil {
			return rm, ""
		}
		n := normalizeRoomNumber(q)
		if normDup[n] {
			return nil, "ambiguous_room"
		}
		if rm := norm[n]; rm != nil {
			return rm, ""
		}
		return nil, "room_not_found"
	}
	items := c.externalMeterItems(ctx, k.OwnerID, k.ApartmentID)

	type meterResult struct {
		ItemID  string  `json:"itemId"`
		Before  float64 `json:"before"`
		After   float64 `json:"after"`
		Usage   float64 `json:"usage"`
		Warning string  `json:"warning,omitempty"`
	}
	type rowResult struct {
		Room  string `json:"room"`
		OK    bool   `json:"ok"`
		Error string `json:"error,omitempty"`
		// Period the values were written to — differs from the request's
		// when the room's month is already billed and the reading rolled
		// into the next month.
		Period string `json:"period,omitempty"`
		// Rolled is true when that roll happened.
		Rolled bool `json:"rolled,omitempty"`
		// Unchanged is true when every submitted value equalled the stored
		// one and nothing was written (cheap 15-minute polling).
		Unchanged bool         `json:"unchanged,omitempty"`
		Water     *meterResult `json:"water,omitempty"`
		Electric  *meterResult `json:"electric,omitempty"`
	}

	// Which rooms already have a live (non-void) bill for the target
	// period? One query for the batch. When the gateway didn't pin a period
	// (the normal case), such rooms' readings roll into the NEXT month:
	// the billed month is frozen — its "after" is what the tenant was
	// charged for and next month's "before" — so the still-climbing meter
	// must not drift it. An explicit year/month is honoured as-is (that's
	// the "I know what I'm doing" backfill path).
	billed := map[bson.ObjectID]*models.Bill{}
	if c.IssuedBills != nil && !explicitPeriod {
		if bl, err := c.IssuedBills.ListByApartment(ctx, k.OwnerID, k.ApartmentID, year, month); err == nil {
			for i := range bl {
				if bl[i].Status != models.BillStatusVoid {
					billed[bl[i].RoomID] = &bl[i]
				}
			}
		}
	}
	nextPeriod := func(y, m int) (int, int) {
		if m >= 12 {
			return y + 1, 1
		}
		return y, m + 1
	}

	results := make([]rowResult, 0, len(req.Readings))
	saved, unchanged, rolled := 0, 0, 0
	seenRooms := map[string]bool{}
	for _, in := range req.Readings {
		res := rowResult{Room: strings.TrimSpace(in.Room)}
		if res.Room == "" {
			res.Error = "missing_room"
			results = append(results, res)
			continue
		}
		if in.Water == nil && in.Electric == nil {
			res.Error = "no_meter_value"
			results = append(results, res)
			continue
		}
		bad := false
		for _, v := range []*float64{in.Water, in.Electric} {
			if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0) || *v < 0 || *v > maxMeterValue) {
				bad = true
			}
		}
		if bad {
			res.Error = "invalid_value"
			results = append(results, res)
			continue
		}
		// The same room twice in one batch is a gateway mapping bug (two
		// physical meters → one number); last-write-wins would hide it.
		if nq := normalizeRoomNumber(res.Room); seenRooms[nq] {
			res.Error = "duplicate_room_in_request"
			results = append(results, res)
			continue
		} else {
			seenRooms[nq] = true
		}
		room, lookupErr := lookupRoom(res.Room)
		if room == nil {
			res.Error = lookupErr
			results = append(results, res)
			continue
		}
		// Template exists but has no matching metered item → REJECT rather
		// than write rows under an id the bill generator would never show.
		if in.Water != nil && !items.waterFound {
			res.Error = "no_water_meter_item"
			results = append(results, res)
			continue
		}
		if in.Electric != nil && !items.electricFound {
			res.Error = "no_electric_meter_item"
			results = append(results, res)
			continue
		}
		// Both utilities resolved to the SAME combined item — accepting both
		// values would silently overwrite one with the other.
		if items.conflict() && in.Water != nil && in.Electric != nil {
			res.Error = "meter_items_conflict"
			results = append(results, res)
			continue
		}

		// Target period for THIS room. Already billed this month (and the
		// gateway didn't pin a period) → roll into next month.
		ty, tm := year, month
		var billedBill *models.Bill
		if b := billed[room.ID]; b != nil {
			billedBill = b
			ty, tm = nextPeriod(year, month)
			res.Rolled = true
			rolled++
		}
		res.Period = fmt.Sprintf("%04d-%02d", ty, tm)

		// before: existing target-period row keeps its before UNLESS that
		// before is 0 and a real baseline exists (out-of-order backfill: the
		// month arrived first with a placeholder 0, then the closed month was
		// backfilled — the real baseline must win). Else, for a rolled
		// period, the BILLED month's after (what the tenant was charged up
		// to — the authoritative baseline, even if the meter row later
		// drifted). Else previous month's after. Else 0. Matches the
		// generate-bill modal's chain.
		beforeByItem := map[string]float64{}
		haveBefore := map[string]bool{}
		storedAfter := map[string]float64{}
		haveStored := map[string]bool{}
		if cur, err := c.Meters.GetReadingsByPeriod(ctx, k.OwnerID, k.ApartmentID, room.ID, ty, tm); err == nil {
			for _, rd := range cur {
				beforeByItem[rd.ItemID] = rd.Before
				haveBefore[rd.ItemID] = rd.Before != 0
				storedAfter[rd.ItemID] = rd.After
				haveStored[rd.ItemID] = true
			}
		}
		if billedBill != nil {
			for _, ln := range billedBill.Lines {
				if ln.HasMeter && !haveBefore[ln.ItemID] {
					beforeByItem[ln.ItemID] = ln.After
					haveBefore[ln.ItemID] = true
				}
			}
		}
		if prev, err := c.Meters.GetPreviousReadings(ctx, k.OwnerID, k.ApartmentID, room.ID, ty, tm); err == nil {
			for _, rd := range prev {
				if !haveBefore[rd.ItemID] {
					beforeByItem[rd.ItemID] = rd.After
					haveBefore[rd.ItemID] = true
				}
			}
		}

		// Cheap polling: a gateway that reports every 15 minutes mostly
		// resends the same register value. If nothing changed, answer from
		// what's stored and skip the write entirely.
		snapshots := make([]models.MeterSnapshot, 0, 2)
		changed := false
		apply := func(itemID string, value float64) *meterResult {
			before := beforeByItem[itemID]
			mr := &meterResult{ItemID: itemID, Before: before, After: value, Usage: value - before}
			if value < before {
				mr.Warning = "value_below_previous"
			}
			if haveStored[itemID] && storedAfter[itemID] == value && haveBefore[itemID] {
				return mr // identical to what's already stored
			}
			changed = true
			snapshots = append(snapshots, models.MeterSnapshot{
				OwnerID: k.OwnerID, ApartmentID: k.ApartmentID, RoomID: room.ID,
				ItemID: itemID, Year: ty, Month: tm, Before: before, After: value,
			})
			return mr
		}
		if in.Water != nil {
			res.Water = apply(items.waterID, *in.Water)
		}
		if in.Electric != nil {
			res.Electric = apply(items.electricID, *in.Electric)
		}
		if !changed {
			res.OK, res.Unchanged = true, true
			unchanged++
			results = append(results, res)
			continue
		}
		if err := c.Meters.UpsertBatch(ctx, snapshots); err != nil {
			res.Water, res.Electric = nil, nil
			res.Error = "save_failed"
			results = append(results, res)
			continue
		}
		res.OK = true
		saved++
		results = append(results, res)
	}

	// Only log when something actually happened — a 15-minute poller that
	// resends identical values must not fill the journal.
	if saved > 0 || rolled > 0 {
		log.Printf("meter-api: apartment=%s period=%d-%02d rows=%d saved=%d unchanged=%d rolled=%d",
			k.ApartmentID.Hex(), year, month, len(req.Readings), saved, unchanged, rolled)
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"period":    map[string]int{"year": year, "month": month},
		"saved":     saved,
		"unchanged": unchanged,
		"rolled":    rolled,
		"results":   results,
	})
}

// HashExternalAPIKey is the canonical raw-key → stored-hash mapping
// (sha256 hex). Exported for tests and future key-import tooling.
func HashExternalAPIKey(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// normalizeRoomNumber makes room matching forgiving about case and spaces
// ("m107 " matches "M107") without touching Thai characters.
func normalizeRoomNumber(s string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
}

// currentBangkokPeriod returns today's billing period in Asia/Bangkok.
func currentBangkokPeriod() (int, int) {
	loc, err := time.LoadLocation("Asia/Bangkok")
	if err != nil {
		loc = time.FixedZone("ICT", 7*60*60)
	}
	now := time.Now().In(loc)
	return now.Year(), int(now.Month())
}

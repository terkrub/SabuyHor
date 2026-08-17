package controllers_test

// End-to-end test of the external digital-meter API against a THROWAWAY
// database (sabaihor_extmeter_test — dropped before and after; production is
// never touched). Drives the real HTTP handlers via httptest:
//
//   key generation → authenticated submit → meter_readings rows the bill
//   generator prefills from → auth failures → validation → rotation.
//
//	set -a && . ./.env && set +a && go test ./controllers/ -run TestExternalMeterAPI -v

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"sabuyhor/backend/controllers"
	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

func TestExternalMeterAPI(t *testing.T) {
	env := loadDotEnv("../.env")
	uri := env["DB_URI"]
	if uri == "" {
		uri = os.Getenv("DB_URI")
	}
	if uri == "" {
		t.Skip("DB_URI not configured — Mongo-backed test skipped")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatalf("mongo connect: %v", err)
	}
	defer func() { _ = client.Disconnect(context.Background()) }()

	const dbName = "sabaihor_extmeter_test"
	db := client.Database(dbName)
	_ = db.Drop(context.Background())
	defer func() { _ = db.Drop(context.Background()) }()

	ctx := context.Background()
	ownerID := bson.NewObjectID()
	aptID := bson.NewObjectID()
	roomID := bson.NewObjectID()
	now := time.Now()

	_, err = db.Collection("apartments").InsertOne(ctx, models.Apartment{
		ID: aptID, OwnerID: ownerID, Name: "หอมิเตอร์ทดสอบ", TotalRooms: 5,
		MonthlyRate: 3000, WaterRate: 25, ElectricRate: 9, DueDay: 5,
		CreatedAt: now, UpdatedAt: now,
	})
	must(t, err, "seed apartment")
	price := int64(3000)
	_, err = db.Collection("rooms").InsertOne(ctx, models.Room{
		ID: roomID, ApartmentID: aptID, OwnerID: ownerID, Number: "A01",
		TenantName: "ผู้เช่า", RoomPrice: &price, CreatedAt: now, UpdatedAt: now,
	})
	must(t, err, "seed room")
	min50 := 50.0
	_, err = db.Collection("bill_templates").InsertOne(ctx, models.BillTemplate{
		OwnerID: ownerID, ApartmentID: aptID, Title: "ใบแจ้งหนี้",
		Items: []models.BillItem{
			{ID: "rent", Label: "ค่าเช่า", UnitPrice: 3000},
			{ID: "water", Label: "ค่าน้ำ", HasMeter: true, UnitPrice: 25, MinCharge: &min50},
			{ID: "electric", Label: "ค่าไฟ", HasMeter: true, UnitPrice: 9},
		},
		CreatedAt: now, UpdatedAt: now,
	})
	must(t, err, "seed template")

	keys := repositories.NewExternalAPIKeyRepository(db)
	must(t, keys.EnsureIndexes(ctx), "key indexes")
	meters := repositories.NewMeterReadingRepository(db)

	// Previous month's readings — the source of this month's "before".
	year, month := time.Now().Year(), int(time.Now().Month())
	prevY, prevM := year, month-1
	if prevM == 0 {
		prevY, prevM = year-1, 12
	}
	must(t, meters.UpsertBatch(ctx, []models.MeterSnapshot{
		{OwnerID: ownerID, ApartmentID: aptID, RoomID: roomID, ItemID: "water", Year: prevY, Month: prevM, Before: 100, After: 120},
		{OwnerID: ownerID, ApartmentID: aptID, RoomID: roomID, ItemID: "electric", Year: prevY, Month: prevM, Before: 5000, After: 5200},
	}), "seed previous readings")

	ctl := &controllers.ExternalMeterController{
		Keys:   keys,
		Rooms:  repositories.NewRoomRepository(db),
		Meters: meters,
		Bills:  repositories.NewBillTemplateRepository(db),
		Aparts: repositories.NewApartmentRepository(db),
	}

	// Mint a key straight through the repository (the HTTP management
	// endpoints add only JWT plumbing on top of this same call).
	rawKey := ""
	{
		req := httptest.NewRequest("POST", "/api/apartments/"+aptID.Hex()+"/meter-api-key", nil)
		req.SetPathValue("apartmentId", aptID.Hex())
		// No Authz wired and no JWT context → CurrentUserID fails; mint via repo instead.
		_ = req
		k := &models.ExternalAPIKey{
			OwnerID: ownerID, ApartmentID: aptID, Scope: models.ExternalAPIKeyScopeMeter,
		}
		// Build the raw key exactly the way GenerateKey does.
		rawKey = "sbh_" + "11223344556677889900aabbccddeeff0011223344556677"
		sum := controllersSHA(rawKey)
		k.KeyHash = sum
		k.Prefix = rawKey[:12]
		must(t, keys.Rotate(ctx, k), "rotate key")
	}

	do := func(method, path, key string, body any) (*httptest.ResponseRecorder, map[string]any) {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		if key != "" {
			req.Header.Set("X-API-Key", key)
		}
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		switch {
		case method == "POST" && path == "/api/external/v1/meter-readings":
			ctl.SubmitReadings(rec, req)
		case method == "GET" && path == "/api/external/v1/rooms":
			ctl.ListRooms(rec, req)
		case method == "GET" && path == "/api/external/v1/me":
			ctl.Me(rec, req)
		}
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec, out
	}

	// 1. No key → 401. Wrong key → 401.
	if rec, _ := do("POST", "/api/external/v1/meter-readings", "", map[string]any{}); rec.Code != 401 {
		t.Fatalf("no key: want 401 got %d", rec.Code)
	}
	if rec, _ := do("POST", "/api/external/v1/meter-readings", "sbh_wrongwrongwrong", map[string]any{
		"readings": []map[string]any{{"room": "A01", "water": 130}},
	}); rec.Code != 401 {
		t.Fatalf("wrong key: want 401 got %d", rec.Code)
	}

	// 2. Connectivity check.
	if rec, out := do("GET", "/api/external/v1/me", rawKey, nil); rec.Code != 200 || out["apartmentName"] != "หอมิเตอร์ทดสอบ" {
		t.Fatalf("me: code=%d out=%v", rec.Code, out)
	}

	// 3. Happy path: submit water+electric for A01 (case-insensitive room).
	rec, out := do("POST", "/api/external/v1/meter-readings", rawKey, map[string]any{
		"readings": []map[string]any{
			{"room": " a01 ", "water": 134.5, "electric": 5321},
			{"room": "ZZZ", "water": 1},
		},
	})
	if rec.Code != 200 {
		t.Fatalf("submit: code=%d body=%s", rec.Code, rec.Body.String())
	}
	if int(out["saved"].(float64)) != 1 {
		t.Fatalf("submit: want saved=1 got %v", out["saved"])
	}
	results := out["results"].([]any)
	first := results[0].(map[string]any)
	if first["ok"] != true {
		t.Fatalf("row A01 not ok: %v", first)
	}
	water := first["water"].(map[string]any)
	if water["before"].(float64) != 120 || water["after"].(float64) != 134.5 {
		t.Fatalf("water before/after wrong: %v", water)
	}
	second := results[1].(map[string]any)
	if second["ok"] == true || second["error"] != "room_not_found" {
		t.Fatalf("ZZZ row should fail room_not_found: %v", second)
	}

	// 4. The bill generator's prefill path must now see these values.
	reads, err := meters.GetReadingsByPeriod(ctx, ownerID, aptID, roomID, year, month)
	must(t, err, "read back period")
	got := map[string][2]float64{}
	for _, rd := range reads {
		got[rd.ItemID] = [2]float64{rd.Before, rd.After}
	}
	if got["water"] != [2]float64{120, 134.5} || got["electric"] != [2]float64{5200, 5321} {
		t.Fatalf("stored rows wrong: %v", got)
	}

	// 5. Re-submit (device sends again later) — after updates, before stays.
	_, out = do("POST", "/api/external/v1/meter-readings", rawKey, map[string]any{
		"readings": []map[string]any{{"room": "A01", "water": 136}},
	})
	if int(out["saved"].(float64)) != 1 {
		t.Fatalf("resubmit failed: %v", out)
	}
	reads, _ = meters.GetReadingsByPeriod(ctx, ownerID, aptID, roomID, year, month)
	for _, rd := range reads {
		if rd.ItemID == "water" && (rd.Before != 120 || rd.After != 136) {
			t.Fatalf("resubmit: want before=120 after=136 got %v/%v", rd.Before, rd.After)
		}
	}

	// 6. Validation: negative + absurd values rejected per-row.
	_, out = do("POST", "/api/external/v1/meter-readings", rawKey, map[string]any{
		"readings": []map[string]any{{"room": "A01", "water": -1}},
	})
	r0 := out["results"].([]any)[0].(map[string]any)
	if r0["error"] != "invalid_value" {
		t.Fatalf("negative value not rejected: %v", r0)
	}

	// 7. Rooms listing shows the current values for mapping verification.
	rec, out = do("GET", "/api/external/v1/rooms", rawKey, nil)
	if rec.Code != 200 {
		t.Fatalf("rooms: code=%d", rec.Code)
	}
	rooms := out["rooms"].([]any)
	if len(rooms) != 1 {
		t.Fatalf("rooms: want 1 got %d", len(rooms))
	}

	// 7b. Unknown fields (vendor metadata) must be TOLERATED, and duplicate
	// rooms within one batch must fail per-row instead of last-write-wins.
	rec, out = do("POST", "/api/external/v1/meter-readings", rawKey, map[string]any{
		"deviceId": "gw-7",
		"readings": []map[string]any{
			{"room": "A01", "water": 137, "ts": 1723600000},
			{"room": "a 01", "electric": 5400},
		},
	})
	if rec.Code != 200 {
		t.Fatalf("unknown fields rejected: code=%d body=%s", rec.Code, rec.Body.String())
	}
	rs := out["results"].([]any)
	if rs[0].(map[string]any)["ok"] != true {
		t.Fatalf("row with vendor metadata not saved: %v", rs[0])
	}
	if rs[1].(map[string]any)["error"] != "duplicate_room_in_request" {
		t.Fatalf("duplicate room not flagged: %v", rs[1])
	}

	// 7c. Partial submission must NOT suppress the prefill fallback for the
	// other meter (the critical review finding): a fresh room with last-month
	// data gets an electric-only submission; the bill generator's prefill
	// endpoint must return electric (current) AND water (last-month fallback).
	roomB := bson.NewObjectID()
	_, err = db.Collection("rooms").InsertOne(ctx, models.Room{
		ID: roomB, ApartmentID: aptID, OwnerID: ownerID, Number: "B02",
		TenantName: "ผู้เช่า B", RoomPrice: &price, CreatedAt: now, UpdatedAt: now,
	})
	must(t, err, "seed room B02")
	must(t, meters.UpsertBatch(ctx, []models.MeterSnapshot{
		{OwnerID: ownerID, ApartmentID: aptID, RoomID: roomB, ItemID: "water", Year: prevY, Month: prevM, Before: 40, After: 55},
		{OwnerID: ownerID, ApartmentID: aptID, RoomID: roomB, ItemID: "electric", Year: prevY, Month: prevM, Before: 900, After: 980},
	}), "seed B02 prev readings")
	if _, out = do("POST", "/api/external/v1/meter-readings", rawKey, map[string]any{
		"readings": []map[string]any{{"room": "B02", "electric": 1010}},
	}); int(out["saved"].(float64)) != 1 {
		t.Fatalf("B02 electric-only submit failed: %v", out)
	}
	billCtl := controllers.NewBillController(
		repositories.NewBillRepository(db), meters,
		repositories.NewBillTemplateRepository(db), repositories.NewFinanceRepository(db),
		repositories.NewApartmentRepository(db), repositories.NewRoomRepository(db))
	preq := httptest.NewRequest("GET",
		fmt.Sprintf("/api/apartments/%s/meter-readings?roomId=%s&year=%d&month=%d", aptID.Hex(), roomB.Hex(), year, month), nil)
	preq.SetPathValue("apartmentId", aptID.Hex())
	preq = preq.WithContext(helpers.WithClaims(preq.Context(), &helpers.JWTClaims{UserID: ownerID.Hex()}))
	prec := httptest.NewRecorder()
	billCtl.GetMeterReadings(prec, preq)
	if prec.Code != 200 {
		t.Fatalf("prefill: code=%d body=%s", prec.Code, prec.Body.String())
	}
	var prefill struct {
		Readings []struct {
			ItemID string   `json:"itemId"`
			Before float64  `json:"before"`
			After  *float64 `json:"after"`
		} `json:"readings"`
	}
	_ = json.Unmarshal(prec.Body.Bytes(), &prefill)
	gotPrefill := map[string][2]float64{}
	for _, rd := range prefill.Readings {
		after := -1.0
		if rd.After != nil {
			after = *rd.After
		}
		gotPrefill[rd.ItemID] = [2]float64{rd.Before, after}
	}
	if gotPrefill["electric"] != [2]float64{980, 1010} {
		t.Fatalf("prefill electric wrong: %v", gotPrefill)
	}
	if gotPrefill["water"] != [2]float64{55, -1} {
		t.Fatalf("prefill water fallback missing (the partial-submission bug): %v", gotPrefill)
	}

	// 7d. 15-minute polling: resending the SAME value must be a no-op —
	// reported unchanged, nothing written (updated_at must not move).
	var beforePoll bson.M
	_ = db.Collection("meter_readings").FindOne(ctx, bson.M{"room_id": roomB, "item_id": "electric", "year": year, "month": month}).Decode(&beforePoll)
	for i := 0; i < 3; i++ {
		_, out = do("POST", "/api/external/v1/meter-readings", rawKey, map[string]any{
			"readings": []map[string]any{{"room": "B02", "electric": 1010}},
		})
		if int(out["saved"].(float64)) != 0 || int(out["unchanged"].(float64)) != 1 {
			t.Fatalf("poll %d: identical value should be unchanged/no-write, got saved=%v unchanged=%v", i, out["saved"], out["unchanged"])
		}
		if r0 := out["results"].([]any)[0].(map[string]any); r0["ok"] != true || r0["unchanged"] != true {
			t.Fatalf("poll %d: row should be ok+unchanged: %v", i, r0)
		}
	}
	var afterPoll bson.M
	_ = db.Collection("meter_readings").FindOne(ctx, bson.M{"room_id": roomB, "item_id": "electric", "year": year, "month": month}).Decode(&afterPoll)
	if beforePoll["updated_at"] != afterPoll["updated_at"] {
		t.Fatalf("no-op poll still wrote the row (updated_at moved)")
	}
	// …and a genuinely new value still writes.
	if _, out = do("POST", "/api/external/v1/meter-readings", rawKey, map[string]any{
		"readings": []map[string]any{{"room": "B02", "electric": 1015}},
	}); int(out["saved"].(float64)) != 1 {
		t.Fatalf("changed value after polls not saved: %v", out)
	}

	// 7e. Month already BILLED → readings roll into NEXT month, with the
	// billed "after" locked as next month's "before"; the billed month's
	// row is left untouched. An explicit period still writes where told.
	ctl.IssuedBills = repositories.NewBillRepository(db)
	_, err = db.Collection("bills").InsertOne(ctx, models.Bill{
		OwnerID: ownerID, ApartmentID: aptID, RoomID: roomB, RoomNumber: "B02", TenantName: "ผู้เช่า B",
		Year: year, Month: month, BillDate: fmt.Sprintf("%04d-%02d-01", year, month), BillNumber: "T-BILLED",
		Lines: []models.GeneratedBillLine{
			{ItemID: "rent", Label: "ค่าเช่า", Qty: 1, UnitPrice: 3000, Amount: 3000},
			{ItemID: "water", Label: "ค่าน้ำ", HasMeter: true, Before: 55, After: 60, Qty: 5, UnitPrice: 25, Amount: 125},
			{ItemID: "electric", Label: "ค่าไฟ", HasMeter: true, Before: 980, After: 1015, Qty: 35, UnitPrice: 9, Amount: 315},
		},
		GrandTotal: 3440, Status: models.BillStatusPending, Active: true, CreatedAt: now, UpdatedAt: now,
	})
	must(t, err, "seed billed bill")
	ny, nm := year, month+1
	if nm == 13 {
		ny, nm = year+1, 1
	}
	rec, out = do("POST", "/api/external/v1/meter-readings", rawKey, map[string]any{
		"readings": []map[string]any{{"room": "B02", "water": 63, "electric": 1040}},
	})
	if rec.Code != 200 || int(out["rolled"].(float64)) != 1 {
		t.Fatalf("billed month did not roll: code=%d out=%v", rec.Code, out)
	}
	r0 = out["results"].([]any)[0].(map[string]any)
	if r0["rolled"] != true || r0["period"] != fmt.Sprintf("%04d-%02d", ny, nm) {
		t.Fatalf("roll target wrong: %v", r0)
	}
	// Billed month row untouched (still after=1015 electric).
	reads, _ = meters.GetReadingsByPeriod(ctx, ownerID, aptID, roomB, year, month)
	for _, rd := range reads {
		if rd.ItemID == "electric" && rd.After != 1015 {
			t.Fatalf("billed month drifted: electric after=%v want 1015", rd.After)
		}
	}
	// Next month: before = billed after (60 / 1015), after = new values.
	reads, _ = meters.GetReadingsByPeriod(ctx, ownerID, aptID, roomB, ny, nm)
	gotNext := map[string][2]float64{}
	for _, rd := range reads {
		gotNext[rd.ItemID] = [2]float64{rd.Before, rd.After}
	}
	if gotNext["water"] != [2]float64{60, 63} || gotNext["electric"] != [2]float64{1015, 1040} {
		t.Fatalf("rolled month rows wrong (want before=billed after): %v", gotNext)
	}
	// Explicit period pins the write to the billed month regardless.
	if _, out = do("POST", "/api/external/v1/meter-readings", rawKey, map[string]any{
		"year": year, "month": month,
		"readings": []map[string]any{{"room": "B02", "electric": 1016}},
	}); int(out["rolled"].(float64)) != 0 || int(out["saved"].(float64)) != 1 {
		t.Fatalf("explicit period must not roll: %v", out)
	}

	// 8. Rotation revokes the old key.
	k2 := &models.ExternalAPIKey{OwnerID: ownerID, ApartmentID: aptID, Scope: models.ExternalAPIKeyScopeMeter}
	raw2 := "sbh_" + "aaaabbbbccccddddeeeeffff00001111222233334444"
	k2.KeyHash = controllersSHA(raw2)
	k2.Prefix = raw2[:12]
	must(t, keys.Rotate(ctx, k2), "rotate 2")
	if rec, _ := do("GET", "/api/external/v1/me", rawKey, nil); rec.Code != 401 {
		t.Fatalf("old key after rotation: want 401 got %d", rec.Code)
	}
	if rec, _ := do("GET", "/api/external/v1/me", raw2, nil); rec.Code != 200 {
		t.Fatalf("new key after rotation: want 200 got %d", rec.Code)
	}

	fmt.Println("external meter API e2e ✓")
}

// controllersSHA mirrors the controller's hashing (sha256 hex).
func controllersSHA(raw string) string {
	return controllers.HashExternalAPIKey(raw)
}

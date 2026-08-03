package controllers

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/models"

	"github.com/joho/godotenv"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"os"
	"sabuyhor/backend/repositories"
)

func TestTemplatedLookup(t *testing.T) {
	moveIn := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	rp := int64(3500)
	room := &models.Room{Number: "101", Deposit: 7000, KeyCards: 2, BackupCode: "9981", MoveInAt: &moveIn, RoomPrice: &rp}
	apt := &models.Apartment{Name: "หอทดสอบ", Address: "99 ซอยทดสอบ เขตสุขุมวิท", MonthlyRate: 3000}
	min100 := 100.0
	tpl := &models.BillTemplate{Items: []models.BillItem{
		{ID: "water", Label: "ค่าน้ำ", HasMeter: true, UnitPrice: 18, MinCharge: &min100},
		{ID: "electric", Label: "ค่าไฟ", HasMeter: true, UnitPrice: 8},
	}}
	h := &LineAIHandler{} // Bills nil → bill-scoped lookups defer
	ctx := context.Background()
	id := bson.NewObjectID()

	chk := func(msg, wantSub string, wantOK bool) {
		t.Helper()
		ans, ok := h.templatedLookup(ctx, id, id, msg, room, apt, tpl)
		if ok != wantOK {
			t.Errorf("templatedLookup(%q): ok=%v want %v (ans=%q)", msg, ok, wantOK, ans)
			return
		}
		if wantOK && !strings.Contains(ans, wantSub) {
			t.Errorf("templatedLookup(%q)=%q, want substring %q", msg, ans, wantSub)
		}
	}

	// Templated (answered from data, no LLM):
	chk("ค่าเช่าห้องผมเดือนละเท่าไหร่", "3,500", true)
	chk("มัดจำเท่าไหร่", "7,000", true)
	chk("ผมได้คีย์การ์ดกี่ใบ", "2 ใบ", true)
	chk("ผมเข้าอยู่เมื่อไหร่", "15 มกราคม 2569", true)
	chk("รหัสประตูห้องผมอะไร", "9981", true)
	chk("หออยู่ที่ไหน", "99 ซอยทดสอบ", true)
	chk("ค่าน้ำคิดหน่วยละเท่าไร มีขั้นต่ำไหม", "ขั้นต่ำ 100", true)
	chk("ค่าไฟหน่วยละเท่าไหร่", "8 บาท", true)
	chk("ขอรู้ค่าเช่ากับมัดจำ", "7,000", true) // compound → both, deposit correct
	if ans, _ := h.templatedLookup(ctx, id, id, "ขอรู้ค่าเช่ากับมัดจำ", room, apt, tpl); !strings.Contains(ans, "3,500") {
		t.Errorf("compound rent+deposit missing rent: %q", ans)
	}

	// Deferred to the LLM (false):
	chk("ทำไมบิลเดือนนี้แพง", "", false)            // reasoning
	chk("ค่าน้ำกับค่าไฟรวมกันเท่าไหร่", "", false)  // reasoning (รวมกัน)
	chk("ถ้าจ่ายวันนี้ต้องจ่ายเท่าไหร่", "", false) // reasoning (ถ้า)
	chk("แล้วค่าไฟล่ะ", "", false)                  // follow-up
	chk("ขอย้ายออกวันศุกร์หน้า", "", false)         // write flow
	chk("ยืนยัน", "", false)                        // confirm
	chk("สวัสดีครับ", "", false)                    // greeting, no field
	chk("อยากแจ้งซ่อมแอร์", "", false)              // maintenance
	chk("ขอเงินมัดจำคืนเลยได้ไหม", "", false)       // refund (not deposit amount)
	chk("ขอลดค่าเช่าหน่อยได้ไหม", "", false)        // negotiation (not rent amount)
	chk("ค่าเช่าจ่ายยังไงครับ", "", false)          // how-to pay
	chk("ขอคุยกับเจ้าของหอ", "", false)             // handoff
}

// Owner's rule for "ค่าห้อง" (2026-08-03): no unpaid current bill → the rent
// answer carries the water/electric rates; an unpaid bill exists → rates are
// OMITTED (Handle pushes the actual bill card + QR alongside instead).
func TestRentAskIncludesRatesOnlyWithoutUnpaidBill(t *testing.T) {
	rp := int64(3500)
	room := &models.Room{Number: "101", RoomPrice: &rp}
	apt := &models.Apartment{Name: "หอทดสอบ", MonthlyRate: 3000}
	min100 := 100.0
	tpl := &models.BillTemplate{Items: []models.BillItem{
		{ID: "water", Label: "ค่าน้ำ", HasMeter: true, UnitPrice: 18, MinCharge: &min100},
		{ID: "electric", Label: "ค่าไฟ", HasMeter: true, UnitPrice: 8},
	}}
	h := &LineAIHandler{} // Bills nil = no unpaid bill reachable
	ans, ok := h.templatedLookup(context.Background(), bson.NewObjectID(), bson.NewObjectID(),
		"ค่าห้องเดือนละเท่าไหร่", room, apt, tpl)
	if !ok {
		t.Fatal("rent lookup must template-answer")
	}
	for _, want := range []string{"3,500", "ค่าน้ำหน่วยละ 18", "ขั้นต่ำ 100", "ค่าไฟหน่วยละ 8"} {
		if !strings.Contains(ans, want) {
			t.Errorf("no-bill rent answer missing %q: %q", want, ans)
		}
	}
	// Without a bill template there are no rates to add — rent only, never an
	// error.
	ans2, ok2 := h.templatedLookup(context.Background(), bson.NewObjectID(), bson.NewObjectID(),
		"ค่าห้องเดือนละเท่าไหร่", room, apt, nil)
	if !ok2 || strings.Contains(ans2, "หน่วยละ") {
		t.Errorf("nil template must yield rent-only answer, got %q", ans2)
	}
}

// With a PENDING current-month bill in Mongo, the rent answer must OMIT the
// utility rates — Handle pushes the actual bill card instead.
func TestRentAskOmitsRatesWhenUnpaidBillExists(t *testing.T) {
	_ = godotenv.Load("../.env")
	uri := os.Getenv("DB_URI")
	if uri == "" {
		t.Skip("DB_URI not set — skipping Mongo integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Skipf("cannot connect to mongo: %v", err)
	}
	defer func() { _ = client.Disconnect(context.Background()) }()
	if err := client.Ping(ctx, nil); err != nil {
		t.Skipf("cannot ping mongo: %v", err)
	}
	db := client.Database("sabaihor_rentaskbilltest")
	_ = db.Drop(ctx)
	t.Cleanup(func() {
		c, cc := context.WithTimeout(context.Background(), 10*time.Second)
		defer cc()
		_ = db.Drop(c)
	})

	ownerID := bson.NewObjectID()
	roomID := bson.NewObjectID()
	now := time.Now()
	if _, err := db.Collection("bills").InsertOne(ctx, bson.M{
		"owner_id": ownerID, "apartment_id": bson.NewObjectID(), "room_id": roomID,
		"room_number": "101", "status": "pending",
		"year": now.Year(), "month": int(now.Month()),
		"bill_number": "101-TEST", "grand_total": 4000.0,
	}); err != nil {
		t.Fatalf("seed bill: %v", err)
	}

	rp := int64(3500)
	room := &models.Room{Number: "101", RoomPrice: &rp}
	apt := &models.Apartment{Name: "หอทดสอบ", MonthlyRate: 3000}
	min100 := 100.0
	tpl := &models.BillTemplate{Items: []models.BillItem{
		{ID: "water", Label: "ค่าน้ำ", HasMeter: true, UnitPrice: 18, MinCharge: &min100},
		{ID: "electric", Label: "ค่าไฟ", HasMeter: true, UnitPrice: 8},
	}}
	h := &LineAIHandler{Bills: repositories.NewBillRepository(db)}
	ans, ok := h.templatedLookup(ctx, ownerID, roomID, "ค่าห้องเดือนละเท่าไหร่", room, apt, tpl)
	if !ok {
		t.Fatal("rent lookup must still template-answer")
	}
	if !strings.Contains(ans, "3,500") {
		t.Errorf("answer missing the rent: %q", ans)
	}
	if strings.Contains(ans, "หน่วยละ") {
		t.Errorf("with an unpaid bill the rates must be omitted (bill card is pushed instead): %q", ans)
	}
}

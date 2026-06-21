package controllers_test

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"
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

// Deep, end-to-end test of the LINE AI assistant against the REAL Typhoon LLM
// and REAL seeded data. Opt-in (it costs LLM calls + minutes):
//
//	RUN_AI_DEEPTEST=1 go test ./controllers/ -run TestAIDeep -v -timeout 15m
//
// It seeds a throwaway apartment/room/bill, drives a long multi-turn
// conversation (real-data questions, typos, topic changes, relative dates,
// many ways to confirm, every write feature), prints the transcript, then
// verifies the function side-effects + data correctness. Cleans up after.

func loadDotEnv(path string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.Index(line, "="); i > 0 {
			out[strings.TrimSpace(line[:i])] = strings.TrimSpace(line[i+1:])
		}
	}
	return out
}

func TestAIDeep(t *testing.T) {
	if os.Getenv("RUN_AI_DEEPTEST") != "1" {
		t.Skip("set RUN_AI_DEEPTEST=1 to run the live AI deep test")
	}
	env := loadDotEnv("../.env")
	uri, apiKey := env["DB_URI"], env["LLM_API_KEY"]
	if uri == "" || apiKey == "" {
		t.Skip("DB_URI or LLM_API_KEY missing in ../.env")
	}
	dbName := env["DB_NAME"]
	if dbName == "" {
		dbName = "SabaiHor"
	}
	baseURL := env["LLM_BASE_URL"]
	model := env["LLM_MODEL"]
	if model == "" {
		model = "typhoon-v2.5-30b-a3b-instruct"
	}

	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatalf("mongo connect: %v", err)
	}
	defer func() { _ = client.Disconnect(context.Background()) }()
	db := client.Database(dbName)

	// ── Repos ──
	rooms := repositories.NewRoomRepository(db)
	bills := repositories.NewBillRepository(db)
	apts := repositories.NewApartmentRepository(db)
	tpls := repositories.NewBillTemplateRepository(db)
	users := repositories.NewApartmentLineUserRepository(db)
	memory := repositories.NewLineChatMessageRepository(db)
	moveOuts := repositories.NewMoveOutRequestRepository(db)
	dueDates := repositories.NewDueDateChangeRequestRepository(db)
	maint := repositories.NewMaintenanceRequestRepository(db)
	maintImg := repositories.NewMaintenanceAttachmentRepository(db)

	// ── Seed (verifiable values) ──
	ctx := context.Background()
	ownerID := bson.NewObjectID()
	aptID := bson.NewObjectID()
	roomID := bson.NewObjectID()
	lineUserID := "U_deeptest_somchai"
	min100 := 100.0

	_, err = db.Collection("apartments").InsertOne(ctx, models.Apartment{
		ID: aptID, OwnerID: ownerID, Name: "หอพักสบายทดสอบ",
		Address: "99 ซอยทดสอบ เขตสุขุมวิท กรุงเทพฯ", TotalRooms: 10, AvailableRooms: 9,
		MonthlyRate: 3000, WaterRate: 18, ElectricRate: 8,
		DueDay: 5, PenaltyPerDay: 20, PenaltyEnabled: true,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	must(t, err, "seed apartment")

	moveIn := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	roomPrice := int64(3500)
	_, err = db.Collection("rooms").InsertOne(ctx, models.Room{
		ID: roomID, ApartmentID: aptID, OwnerID: ownerID, Number: "101",
		TenantName: "คุณสมชาย ใจดี", TenantPhone: "0891234567",
		MoveInAt: &moveIn, KeyCards: 2, Deposit: 7000, BackupCode: "9981",
		RoomPrice: &roomPrice, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	must(t, err, "seed room")

	_, err = db.Collection("bill_templates").InsertOne(ctx, models.BillTemplate{
		OwnerID: ownerID, ApartmentID: aptID, Title: "ใบแจ้งหนี้", BusinessName: "หอพักสบายทดสอบ",
		DueNotice: "กรุณาชำระภายในวันที่ 5 ของทุกเดือน",
		Items: []models.BillItem{
			{ID: "rent", Label: "ค่าเช่า", HasMeter: false, UnitPrice: 3500},
			{ID: "water", Label: "ค่าน้ำ", HasMeter: true, UnitPrice: 18, MinCharge: &min100},
			{ID: "electric", Label: "ค่าไฟ", HasMeter: true, UnitPrice: 8},
		},
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	must(t, err, "seed template")

	// Current-month (June 2026) pending bill: rent 3500 + water 15u×18=270 +
	// electric 80u×8=640 = 4410. Due 30 Jun (future → no penalty).
	_, err = db.Collection("bills").InsertOne(ctx, models.Bill{
		OwnerID: ownerID, ApartmentID: aptID, RoomID: roomID, RoomNumber: "101",
		TenantName: "คุณสมชาย ใจดี", Year: 2026, Month: 6, BillDate: "2026-06-01",
		BillNumber: "INV-2026-06-101",
		Lines: []models.GeneratedBillLine{
			{ItemID: "rent", Label: "ค่าเช่า", Qty: 1, UnitPrice: 3500, Amount: 3500},
			{ItemID: "water", Label: "ค่าน้ำ", HasMeter: true, Before: 120, After: 135, Qty: 15, UnitPrice: 18, Amount: 270},
			{ItemID: "electric", Label: "ค่าไฟ", HasMeter: true, Before: 1000, After: 1080, Qty: 80, UnitPrice: 8, Amount: 640},
		},
		GrandTotal: 4410, Status: models.BillStatusPending, Active: true,
		DueDate: "2026-06-30", PenaltyPerDay: 20, PenaltyEnabled: true,
		TemplateSnapshot: models.BillTemplateSnapshot{DueNotice: "ชำระภายในวันที่ 30 มิ.ย. 2569"},
		CreatedAt:        time.Now(), UpdatedAt: time.Now(),
	})
	must(t, err, "seed bill")

	_, err = users.FindOrCreate(ctx, ownerID, aptID, lineUserID, "สมชาย", "")
	must(t, err, "seed line user")
	_, err = users.LinkRoom(ctx, aptID, lineUserID, roomID)
	must(t, err, "link room")

	// Cleanup everything we touched.
	defer func() {
		for _, c := range []string{"apartments", "rooms", "bill_templates", "bills",
			"apartment_line_users", "line_chat_messages", "move_out_requests",
			"due_date_change_requests", "maintenance_requests", "maintenance_attachments"} {
			_, _ = db.Collection(c).DeleteMany(context.Background(), bson.M{"apartment_id": aptID})
		}
		_, _ = db.Collection("line_chat_messages").DeleteMany(context.Background(), bson.M{"line_user_id": lineUserID})
	}()

	h := &controllers.LineAIHandler{
		LLM:               helpers.NewLLMClient(apiKey, baseURL, model),
		Users:             users,
		Rooms:             rooms,
		Bills:             bills,
		Apartments:        apts,
		Memory:            memory,
		MoveOuts:          moveOuts,
		DueDateRequests:   dueDates,
		Maintenance:       maint,
		MaintenanceImages: maintImg,
		BillTemplate:      tpls,
	}

	script := []struct{ tag, msg string }{
		{"greeting", "สวัสดีครับ"},
		{"rent (real data)", "ค่าเช่าห้องผมเดือนละเท่าไหร่"},
		{"water rate (typo เท่าไร)", "ค่าน้ำคิดหน่วยละเท่าไร มีขั้นต่ำมั้ย"},
		{"bill total (real data)", "บิลเดือนนี้รวมทั้งหมดเท่าไหร่ครับ"},
		{"water usage (real data)", "ค่าน้ำเดือนนี้ผมใช้ไปกี่หน่วย"},
		{"follow-up electric (topic continuity)", "แล้วค่าไฟล่ะ"},
		{"door code (privacy field)", "รหัสประตูห้องผมเลขอะไรนะ"},
		{"rent again w/ heavy typos", "คาเชาหองผมเทาไหรนะ"},
		{"move-out relative date จันทร์หน้า", "ผมอยากย้ายออกจันทร์หน้าอ่ะครับ"},
		{"confirm move-out (informal 'เออ จัดไปเลย')", "เออ จัดไปเลยครับ"},
		{"due-date relative 'สิ้นเดือน'", "ขอเลื่อนวันจ่ายบิลเดือนนี้เป็นสิ้นเดือนได้ไหมครับ"},
		{"confirm due-date ('ตกลงครับ')", "ตกลงครับ"},
		{"maintenance (typo + free text)", "แอร์ห้องผมเสีย เปิดแล้วไม่เย็นเลยครับ"},
		{"topic change MID-maintenance-flow", "เดี๋ยวนะ ขอถามค่าเช่าอีกทีเท่าไหร่"},
		{"confirm maintenance ('โอเค ยืนยัน...เลย')", "โอเค ยืนยันแจ้งซ่อมแอร์เลยครับ"},
		{"view my requests", "ตอนนี้ผมมีคำขออะไรค้างอยู่บ้าง"},
		{"cancel move-out (step 1)", "ขอยกเลิกคำขอย้ายออกหน่อยครับ"},
		{"confirm cancel ('ยืนยันยกเลิก')", "ยืนยันยกเลิก"},
	}

	t.Log(`
================= SEED DATA (exactly what the AI reads) =================
หอพัก "หอพักสบายทดสอบ" · ที่อยู่ 99 ซอยทดสอบ เขตสุขุมวิท กรุงเทพฯ
ห้อง 101 · ผู้เช่า คุณสมชาย ใจดี · โทร 0891234567
  • ค่าเช่า (ราคาเฉพาะห้อง): 3,500 บาท/เดือน   (ค่า default ของหอ = 3,000)
  • มัดจำ 7,000 · คีย์การ์ด 2 ใบ · รหัสประตู(สำรอง) = 9981 · เข้าอยู่ 15 ม.ค. 2569
อัตรา (จาก bill template):  ค่าน้ำ 18 บาท/หน่วย (ขั้นต่ำ 100) · ค่าไฟ 8 บาท/หน่วย
บิลเดือนมิถุนายน 2569 (pending, ครบกำหนด 30 มิ.ย. 2569):
  • ค่าเช่า                              3,500
  • ค่าน้ำ 15 หน่วย (120→135) × 18 =       270
  • ค่าไฟ 80 หน่วย (1000→1080) × 8 =       640
  • รวมทั้งบิล                            4,410  บาท
ค่าปรับล่าช้า 20 บาท/วัน (เปิดใช้)`)

	t.Log("\n================= AI DEEP TEST TRANSCRIPT =================")
	replies := map[string]string{}

	// runTurn sends one message. If the false-confirmation guard blocked a
	// phantom "saved" (reply tells the tenant to confirm again), we resend a
	// clean "ยืนยัน" up to 2 more times — exactly what a real tenant does. This
	// keeps the test honest about the safety net (never a phantom success)
	// while still verifying the write eventually completes within a retry.
	runTurn := func(tag, msg string) {
		var reply string
		for attempt := 0; attempt < 3; attempt++ {
			send := msg
			if attempt > 0 {
				send = "ยืนยัน"
			}
			cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
			r, err := h.Handle(cctx, ownerID, aptID, lineUserID, send)
			cancel()
			if err != nil {
				t.Errorf("[%s] Handle error: %v", tag, err)
				return
			}
			reply = r
			t.Logf("\n🧑 [%s]\n   %s\n🤖 %s", tag, send, strings.ReplaceAll(r, "\n", "\n   "))
			if !strings.Contains(r, "ยังไม่ได้บันทึก") {
				break // not a guard-block → done
			}
			t.Logf("   ↻ guard blocked a phantom save — re-confirming (attempt %d)", attempt+2)
		}
		replies[tag] = reply
	}

	for _, s := range script {
		runTurn(s.tag, s.msg)
	}

	// ── ADMIN-CHANGE phase: change data after the AI already answered, then
	//    ask again. The reply MUST reflect the new value (the ⚡ "always call
	//    the function fresh" rule), not the number cached earlier. ──
	t.Log("\n================= ADMIN-CHANGE-THEN-REASK =================")

	// (1) Admin re-reads the water meter: only 1 unit used → raw 1×18=18, but
	//     the 100 min-charge applies → amount 100. New total 3,500+100+640=4,240.
	//     (rent line stays 3,500, consistent with the still-current rent.)
	_, err = db.Collection("bills").UpdateOne(ctx, bson.M{"room_id": roomID, "month": 6},
		bson.M{"$set": bson.M{
			"lines": []bson.M{
				{"itemid": "rent", "label": "ค่าเช่า", "hasmeter": false, "qty": 1, "unitprice": 3500, "amount": 3500},
				{"itemid": "water", "label": "ค่าน้ำ", "hasmeter": true, "before": 135, "after": 136, "qty": 1, "unitprice": 18, "amount": 100},
				{"itemid": "electric", "label": "ค่าไฟ", "hasmeter": true, "before": 1000, "after": 1080, "qty": 80, "unitprice": 8, "amount": 640},
			},
			"grand_total": float64(4240),
		}})
	must(t, err, "admin re-read water = 1 unit")
	runTurn("water 1 unit → min charge 100 (price)", "ค่าน้ำเดือนนี้ผมจ่ายเท่าไหร่")
	runTurn("bill total AFTER bill change (fresh, must be 4,240)", "แล้วบิลรวมทั้งหมดตอนนี้เท่าไหร่ครับ")

	// (2) Admin raises the rent 3,500 → 4,000; ask again → must be the fresh value.
	_, err = db.Collection("rooms").UpdateOne(ctx, bson.M{"_id": roomID},
		bson.M{"$set": bson.M{"room_price": int64(4000)}})
	must(t, err, "admin raise rent")
	runTurn("rent AFTER admin raised it (fresh, must be 4,000)",
		"เอ๊ะ ขอถามค่าเช่าใหม่อีกที ตอนนี้เดือนละเท่าไหร่")

	runTurn("handoff", "ขอคุยกับเจ้าของหอดีกว่า ไม่อยากคุยกับ AI แล้ว")

	check := func(name string, ok bool, detail string) {
		status := "✅ PASS"
		if !ok {
			status = "❌ FAIL"
		}
		t.Logf("%s  %s — %s", status, name, detail)
		if !ok {
			t.Errorf("%s FAILED: %s", name, detail)
		}
	}

	// ── Verify DATA correctness in the actual replies (real seeded values) ──
	t.Log("\n================= DATA-CORRECTNESS VERIFICATION =================")
	dataCheck := func(tag string, must []string, mustNot []string) {
		r := replies[tag]
		ok := true
		for _, m := range must {
			if !strings.Contains(r, m) {
				ok = false
			}
		}
		for _, m := range mustNot {
			if strings.Contains(r, m) {
				ok = false
			}
		}
		check("["+tag+"] data", ok, fmt.Sprintf("need%v not%v in: %q", must, mustNot, oneLine(r)))
	}
	dataCheck("rent (real data)", []string{"3,500"}, nil)
	dataCheck("water rate (typo เท่าไร)", []string{"18", "100"}, nil)
	dataCheck("bill total (real data)", []string{"4,410", "3,500", "270", "640"}, nil)
	dataCheck("water usage (real data)", []string{"15", "270"}, []string{"1,245", "1245"})
	dataCheck("follow-up electric (topic continuity)", []string{"80", "640"}, nil)
	dataCheck("door code (privacy field)", []string{"9981"}, []string{"1234"})
	dataCheck("rent again w/ heavy typos", []string{"3,500"}, nil)
	// Admin-change-then-reask: replies must show the NEW values, not the stale ones.
	dataCheck("water 1 unit → min charge 100 (price)", []string{"100"}, []string{"270"})
	dataCheck("bill total AFTER bill change (fresh, must be 4,240)", []string{"4,240"}, []string{"4,410"})
	dataCheck("rent AFTER admin raised it (fresh, must be 4,000)", []string{"4,000"}, []string{"3,500"})

	// ── Verify function side-effects ──
	t.Log("\n================= SIDE-EFFECT VERIFICATION =================")
	mo, _ := moveOuts.ListByLineUser(ctx, aptID, lineUserID, "all", 10)
	dd, _ := dueDates.ListByLineUser(ctx, aptID, lineUserID, "all", 10)
	mt, _ := maint.ListByLineUser(ctx, aptID, lineUserID, "all", 10)

	check("move-out request created", len(mo) == 1, fmt.Sprintf("got %d", len(mo)))
	if len(mo) == 1 {
		r := mo[0]
		wd := "?"
		if dt, e := time.Parse("2006-01-02", r.RequestedDate); e == nil {
			wd = dt.Weekday().String()
		}
		check("move-out cancelled after confirm", r.Status == models.MoveOutCancelled, "status="+string(r.Status))
		check("move-out date is a future Monday (จันทร์หน้า)", wd == "Monday" && r.RequestedDate > "2026-06-21",
			"requested_date="+r.RequestedDate+" ("+wd+")")
	}
	check("due-date request created", len(dd) == 1, fmt.Sprintf("got %d", len(dd)))
	if len(dd) == 1 {
		check("due-date is end of June (สิ้นเดือน)", dd[0].RequestedDate == "2026-06-30",
			"requested_date="+dd[0].RequestedDate)
	}
	check("maintenance request created", len(mt) == 1, fmt.Sprintf("got %d", len(mt)))
	if len(mt) == 1 {
		check("maintenance still pending (cancel was for move-out only)", mt[0].Status == models.MaintPending,
			"status="+string(mt[0].Status)+" desc="+mt[0].Description)
	}
}

func must(t *testing.T, err error, what string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

func oneLine(s string) string { return strings.ReplaceAll(s, "\n", " ") }

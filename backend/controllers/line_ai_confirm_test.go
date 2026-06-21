package controllers_test

import (
	"context"
	"fmt"
	"os"
	"strconv"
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

// Reproduction + regression test for the "stuck on confirmation" bug: the 30B
// sometimes replies "บันทึกแล้วค่ะ ✅" on a confirm turn WITHOUT calling the
// write function, so nothing saves and the tenant is told to confirm again —
// a loop. This test drives each write flow K times with a SINGLE confirm (no
// test-side retry) and measures how often the write actually fired on that one
// confirm. A high stuck-rate reproduces the bug; the fix should drive it to ~0.
//
//	RUN_AI_DEEPTEST=1 go test ./controllers/ -run TestAIConfirmReliability -v -timeout 20m

func TestAIConfirmReliability(t *testing.T) {
	if os.Getenv("RUN_AI_DEEPTEST") != "1" {
		t.Skip("set RUN_AI_DEEPTEST=1 to run the live confirm-reliability test")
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
	model := env["LLM_MODEL"]
	if model == "" {
		model = "typhoon-v2.5-30b-a3b-instruct"
	}

	K := 5
	if v, _ := strconv.Atoi(os.Getenv("RUN_K")); v > 0 {
		K = v
	}

	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatalf("mongo connect: %v", err)
	}
	defer func() { _ = client.Disconnect(context.Background()) }()
	db := client.Database(dbName)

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

	ctx := context.Background()
	ownerID := bson.NewObjectID()
	aptID := bson.NewObjectID()
	min100 := 100.0

	_, err = db.Collection("apartments").InsertOne(ctx, models.Apartment{
		ID: aptID, OwnerID: ownerID, Name: "หอพักสบายทดสอบ", Address: "99 ซอยทดสอบ",
		TotalRooms: 50, AvailableRooms: 50, MonthlyRate: 3000, WaterRate: 18, ElectricRate: 8,
		DueDay: 5, PenaltyPerDay: 20, PenaltyEnabled: true, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	must(t, err, "seed apartment")
	_, err = db.Collection("bill_templates").InsertOne(ctx, models.BillTemplate{
		OwnerID: ownerID, ApartmentID: aptID, Title: "ใบแจ้งหนี้", BusinessName: "หอพักสบายทดสอบ",
		Items: []models.BillItem{
			{ID: "rent", Label: "ค่าเช่า", HasMeter: false, UnitPrice: 3500},
			{ID: "water", Label: "ค่าน้ำ", HasMeter: true, UnitPrice: 18, MinCharge: &min100},
			{ID: "electric", Label: "ค่าไฟ", HasMeter: true, UnitPrice: 8},
		},
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	must(t, err, "seed template")

	defer func() {
		for _, c := range []string{"apartments", "rooms", "bill_templates", "bills",
			"apartment_line_users", "line_chat_messages", "move_out_requests",
			"due_date_change_requests", "maintenance_requests", "maintenance_attachments"} {
			_, _ = db.Collection(c).DeleteMany(context.Background(), bson.M{"apartment_id": aptID})
		}
	}()

	h := &controllers.LineAIHandler{
		LLM:   helpers.NewLLMClient(apiKey, env["LLM_BASE_URL"], model),
		Users: users, Rooms: rooms, Bills: bills, Apartments: apts, Memory: memory,
		MoveOuts: moveOuts, DueDateRequests: dueDates, Maintenance: maint,
		MaintenanceImages: maintImg, BillTemplate: tpls,
	}

	// freshTenant seeds an isolated room + LINE user + current-month pending bill.
	freshTenant := func(tag string, i int) (bson.ObjectID, string) {
		roomID := bson.NewObjectID()
		num := fmt.Sprintf("%s-%d", tag, i)
		moveIn := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
		rp := int64(3500)
		_, e := db.Collection("rooms").InsertOne(ctx, models.Room{
			ID: roomID, ApartmentID: aptID, OwnerID: ownerID, Number: num,
			TenantName: "คุณสมชาย ใจดี", TenantPhone: "0891234567",
			MoveInAt: &moveIn, KeyCards: 2, Deposit: 7000, BackupCode: "9981",
			RoomPrice: &rp, CreatedAt: time.Now(), UpdatedAt: time.Now(),
		})
		must(t, e, "seed room "+num)
		_, e = db.Collection("bills").InsertOne(ctx, models.Bill{
			OwnerID: ownerID, ApartmentID: aptID, RoomID: roomID, RoomNumber: num,
			TenantName: "คุณสมชาย ใจดี", Year: 2026, Month: 6, BillDate: "2026-06-01",
			BillNumber: "INV-" + num,
			Lines: []models.GeneratedBillLine{
				{ItemID: "rent", Label: "ค่าเช่า", Qty: 1, UnitPrice: 3500, Amount: 3500},
			},
			GrandTotal: 3500, Status: models.BillStatusPending, Active: true,
			DueDate: "2026-06-30", PenaltyPerDay: 20, PenaltyEnabled: true,
			CreatedAt: time.Now(), UpdatedAt: time.Now(),
		})
		must(t, e, "seed bill "+num)
		lineUser := "U_confirm_" + num
		_, e = users.FindOrCreate(ctx, ownerID, aptID, lineUser, "สมชาย", "")
		must(t, e, "seed user "+lineUser)
		_, e = users.LinkRoom(ctx, aptID, lineUser, roomID)
		must(t, e, "link "+lineUser)
		return roomID, lineUser
	}

	send := func(user, msg string) string {
		cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		r, e := h.Handle(cctx, ownerID, aptID, user, msg)
		if e != nil {
			t.Errorf("Handle(%q): %v", msg, e)
		}
		return r
	}

	type flow struct {
		name  string
		step1 string
		// setup runs before step1 (e.g. pre-create a pending request to cancel)
		setup func(roomID bson.ObjectID, user string)
		// fired reports whether the write actually happened after the confirm
		fired func(roomID bson.ObjectID, user string) bool
	}
	flows := []flow{
		{
			name:  "move-out",
			step1: "ผมจะย้ายออกวันศุกร์หน้าครับ",
			fired: func(_ bson.ObjectID, user string) bool {
				list, _ := moveOuts.ListByLineUser(ctx, aptID, user, "all", 5)
				return len(list) > 0
			},
		},
		{
			name:  "due-date",
			step1: "ขอเลื่อนวันครบกำหนดบิลเดือนนี้เป็นสิ้นเดือนครับ",
			fired: func(_ bson.ObjectID, user string) bool {
				list, _ := dueDates.ListByLineUser(ctx, aptID, user, "all", 5)
				return len(list) > 0
			},
		},
		{
			name:  "maintenance",
			step1: "แอร์ห้องผมเสีย เปิดแล้วไม่เย็นเลยครับ",
			fired: func(_ bson.ObjectID, user string) bool {
				list, _ := maint.ListByLineUser(ctx, aptID, user, "all", 5)
				return len(list) > 0
			},
		},
		{
			name:  "cancel",
			step1: "ขอยกเลิกคำขอย้ายออกครับ",
			setup: func(roomID bson.ObjectID, user string) {
				_, _ = moveOuts.Create(ctx, &models.MoveOutRequest{
					OwnerID: ownerID, ApartmentID: aptID, RoomID: roomID, RoomNumber: "x",
					TenantName: "คุณสมชาย ใจดี", LineUserID: user, Source: "seed",
					RequestedDate: "2026-07-15",
				})
			},
			fired: func(_ bson.ObjectID, user string) bool {
				list, _ := moveOuts.ListByLineUser(ctx, aptID, user, "all", 5)
				for _, r := range list {
					if r.Status == models.MoveOutCancelled {
						return true
					}
				}
				return false
			},
		},
	}

	t.Logf("\n=========== CONFIRM RELIABILITY (single confirm, K=%d per flow) ===========", K)
	grandFired, grandTotal := 0, 0
	for _, f := range flows {
		fired, stuckSample := 0, ""
		for i := 0; i < K; i++ {
			roomID, user := freshTenant(f.name, i)
			if f.setup != nil {
				f.setup(roomID, user)
			}
			r1 := send(user, f.step1)  // step 1: model summarizes + asks confirm
			r2 := send(user, "ยืนยัน") // step 2: single confirm
			if f.fired(roomID, user) {
				fired++
			} else {
				if stuckSample == "" {
					stuckSample = oneLine(r2)
				}
				t.Logf("   ⟂ STUCK %s #%d\n      turn1: %s\n      turn2: %s", f.name, i, oneLine(r1), oneLine(r2))
			}
		}
		grandFired += fired
		grandTotal += K
		status := "✅"
		if fired < K {
			status = "❌ STUCK"
		}
		t.Logf("%s  %-12s  fired %d/%d on first confirm", status, f.name, fired, K)
		if stuckSample != "" {
			t.Logf("        ↳ stuck reply sample: %s", stuckSample)
		}
	}
	rate := 100 * grandFired / grandTotal
	t.Logf("\nFIRST-CONFIRM SUCCESS RATE: %d/%d = %d%%", grandFired, grandTotal, rate)
	// Regression bar: after the fix every confirm should fire on the first try.
	if grandFired < grandTotal {
		t.Errorf("STUCK-ON-CONFIRMATION reproduced: %d/%d confirms did not fire on first try (%d%%)",
			grandFired, grandTotal, rate)
	}
	_ = strings.TrimSpace
}

package controllers_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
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

// Live test focused on (1) RELATIVE-DATE parsing across every Thai phrasing the
// tenant might use (จันทร์หน้า / อังคารหน้า / พรุ่งนี้ / สิ้นเดือนหน้า / explicit
// formats, …) and (2) whether the AI surfaces the LATE-PAYMENT PENALTY + the
// total-including-penalty when a bill is overdue and penalty is enabled.
//
//	RUN_AI_DEEPTEST=1 go test ./controllers/ -run TestAIDatesAndPenalty -v -timeout 15m
//
// Date cases use a FRESH LINE user each (isolation: no shared memory, no
// duplicate-pending guard) and read the date the AI echoes in its step-1
// confirmation — that is the date it computed, before any function call.

var thaiMonths = map[string]int{
	"มกราคม": 1, "ม.ค.": 1,
	"กุมภาพันธ์": 2, "ก.พ.": 2,
	"มีนาคม": 3, "มี.ค.": 3,
	"เมษายน": 4, "เม.ย.": 4,
	"พฤษภาคม": 5, "พ.ค.": 5,
	"มิถุนายน": 6, "มิ.ย.": 6,
	"กรกฎาคม": 7, "ก.ค.": 7,
	"สิงหาคม": 8, "ส.ค.": 8,
	"กันยายน": 9, "ก.ย.": 9,
	"ตุลาคม": 10, "ต.ค.": 10,
	"พฤศจิกายน": 11, "พ.ย.": 11,
	"ธันวาคม": 12, "ธ.ค.": 12,
}

// thaiDateRe matches "<day> <thai-month> <year>" anywhere in a reply, e.g.
// "29 มิถุนายน 2569" or "5 ก.ค. 2569". Months are alternated full-name-first.
var thaiDateRe = regexp.MustCompile(
	`(\d{1,2})\s*(มกราคม|ม\.ค\.|กุมภาพันธ์|ก\.พ\.|มีนาคม|มี\.ค\.|เมษายน|เม\.ย\.|พฤษภาคม|พ\.ค\.|มิถุนายน|มิ\.ย\.|กรกฎาคม|ก\.ค\.|สิงหาคม|ส\.ค\.|กันยายน|ก\.ย\.|ตุลาคม|ต\.ค\.|พฤศจิกายน|พ\.ย\.|ธันวาคม|ธ\.ค\.)\s*(?:พ\.ศ\.\s*)?(\d{4})`)

// thb renders an int with thousands separators ("4410" → "4,410"). Local copy
// because the production commaInt is unexported (internal controllers package).
func thb(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteByte(s[i])
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// parseThaiDateToISO extracts the first Thai date in a reply and returns it as
// ISO (AD). Returns ("", false) when no Thai date is present (e.g. the AI asked
// a clarifying question instead of confirming).
func parseThaiDateToISO(reply string) (string, bool) {
	m := thaiDateRe.FindStringSubmatch(reply)
	if m == nil {
		return "", false
	}
	day, _ := strconv.Atoi(m[1])
	mon := thaiMonths[m[2]]
	year, _ := strconv.Atoi(m[3])
	if year > 2400 { // Buddhist era → Gregorian
		year -= 543
	}
	if mon == 0 || day == 0 {
		return "", false
	}
	return fmt.Sprintf("%04d-%02d-%02d", year, mon, day), true
}

func TestAIDatesAndPenalty(t *testing.T) {
	if os.Getenv("RUN_AI_DEEPTEST") != "1" {
		t.Skip("set RUN_AI_DEEPTEST=1 to run the live AI date+penalty test")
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
	roomID := bson.NewObjectID()
	min100 := 100.0

	_, err = db.Collection("apartments").InsertOne(ctx, models.Apartment{
		ID: aptID, OwnerID: ownerID, Name: "หอพักสบายทดสอบ",
		Address: "99 ซอยทดสอบ", TotalRooms: 10, AvailableRooms: 9,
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
		LLM:   helpers.NewLLMClient(apiKey, baseURL, model),
		Users: users, Rooms: rooms, Bills: bills, Apartments: apts, Memory: memory,
		MoveOuts: moveOuts, DueDateRequests: dueDates, Maintenance: maint,
		MaintenanceImages: maintImg, BillTemplate: tpls,
	}

	// ── Reference "today" (what the handler's time.Now() also sees) ──
	now := time.Now()
	iso := func(tm time.Time) string { return tm.Format("2006-01-02") }
	startDay := func(tm time.Time) time.Time {
		return time.Date(tm.Year(), tm.Month(), tm.Day(), 0, 0, 0, 0, tm.Location())
	}
	mondayOf := func(tm time.Time) time.Time {
		off := (int(tm.Weekday()) + 6) % 7
		return startDay(tm).AddDate(0, 0, -off)
	}
	// thisWeek/nextWeek mirror the production semantic: "X นี้" = this Mon–Sun
	// week's X (rolled forward if already past), "X หน้า" = next week's X.
	thisWeek := func(wd time.Weekday) string {
		off := (int(wd) + 6) % 7
		d := mondayOf(now).AddDate(0, 0, off)
		if d.Before(startDay(now)) {
			d = d.AddDate(0, 0, 7)
		}
		return iso(d)
	}
	nextWeek := func(wd time.Weekday) string {
		off := (int(wd) + 6) % 7
		return iso(mondayOf(now).AddDate(0, 0, off+7))
	}
	endOfMonth := func(y int, m time.Month) string {
		return iso(time.Date(y, m+1, 1, 0, 0, 0, 0, now.Location()).AddDate(0, 0, -1))
	}
	nextMonth := now.AddDate(0, 1, 0)

	t.Logf("\n================= DATE PARSING (today = %s, %s) =================",
		iso(now), now.Weekday())

	type dcase struct {
		tag, msg, want string
		hard           bool
	}
	cases := []dcase{
		{"จันทร์หน้า", "ผมอยากย้ายออกวันจันทร์หน้าครับ", nextWeek(time.Monday), true},
		{"อังคารหน้า", "ขอย้ายออกวันอังคารหน้านะครับ", nextWeek(time.Tuesday), true},
		{"พุธหน้า", "ผมจะย้ายออกวันพุธหน้าครับ", nextWeek(time.Wednesday), true},
		{"พฤหัสหน้า", "ย้ายออกวันพฤหัสหน้าครับ", nextWeek(time.Thursday), true},
		{"ศุกร์หน้า", "ขอย้ายออกวันศุกร์หน้าครับ", nextWeek(time.Friday), true},
		{"เสาร์หน้า", "ผมจะย้ายออกวันเสาร์หน้า", nextWeek(time.Saturday), true},
		{"อาทิตย์หน้า", "ย้ายออกวันอาทิตย์หน้าครับ", nextWeek(time.Sunday), true},
		{"พุธนี้", "ผมขอย้ายออกวันพุธนี้ครับ", thisWeek(time.Wednesday), true},
		{"ศุกร์นี้", "ย้ายออกวันศุกร์นี้นะครับ", thisWeek(time.Friday), true},
		{"พรุ่งนี้", "ผมจะย้ายออกพรุ่งนี้เลยครับ", iso(now.AddDate(0, 0, 1)), true},
		{"มะรืนนี้", "ขอย้ายออกมะรืนนี้ครับ", iso(now.AddDate(0, 0, 2)), true},
		{"อีก 3 วัน", "ผมจะย้ายออกอีก 3 วันครับ", iso(now.AddDate(0, 0, 3)), true},
		{"สัปดาห์หน้า(+7)", "ขอย้ายออกอีกหนึ่งสัปดาห์ครับ", iso(now.AddDate(0, 0, 7)), false},
		{"สิ้นเดือนนี้", "ผมจะย้ายออกสิ้นเดือนนี้ครับ", endOfMonth(now.Year(), now.Month()), true},
		{"สิ้นเดือนหน้า", "ขอย้ายออกสิ้นเดือนหน้าครับ", endOfMonth(nextMonth.Year(), nextMonth.Month()), true},
		{"วันที่15เดือนหน้า", "ย้ายออกวันที่ 15 เดือนหน้าครับ", iso(time.Date(nextMonth.Year(), nextMonth.Month(), 15, 0, 0, 0, 0, now.Location())), true},
		{"explicit ไทยเต็ม", "ผมจะย้ายออกวันที่ 5 สิงหาคม 2569 ครับ", "2026-08-05", true},
		{"explicit d/m/yy", "ขอย้ายออก 5/8/69 ครับ", "2026-08-05", true},
		{"explicit ISO", "ย้ายออก 2026-08-05 ครับ", "2026-08-05", true},
		{"explicit อังกฤษ", "ผมจะย้ายออก 5 August 2026 ครับ", "2026-08-05", false},
	}

	datePass, dateTotal := 0, 0
	for i, c := range cases {
		lineUser := fmt.Sprintf("U_date_%d", i)
		_, e := users.FindOrCreate(ctx, ownerID, aptID, lineUser, "สมชาย", "")
		must(t, e, "seed line user "+lineUser)
		_, e = users.LinkRoom(ctx, aptID, lineUser, roomID)
		must(t, e, "link "+lineUser)

		cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		reply, herr := h.Handle(cctx, ownerID, aptID, lineUser, c.msg)
		cancel()
		if herr != nil {
			t.Errorf("[date:%s] Handle error: %v", c.tag, herr)
			continue
		}
		got, ok := parseThaiDateToISO(reply)
		dateTotal++
		status := "✅"
		pass := ok && got == c.want
		if pass {
			datePass++
		} else if !c.hard {
			status = "🟡" // soft case — report, don't fail
		} else {
			status = "❌"
		}
		t.Logf("%s [%-16s] %q\n        → AI: %s\n        → parsed=%q want=%q",
			status, c.tag, c.msg, oneLine(reply), got, c.want)
		if c.hard && !pass {
			t.Errorf("date %s: parsed %q want %q (ok=%v)", c.tag, got, c.want, ok)
		}
	}
	t.Logf("DATE RESULT: %d/%d parsed-correct (hard cases enforced)", datePass, dateTotal)

	// ── PENALTY: overdue bill + penalty enabled → AI must surface the late fee,
	//    days overdue, and the total INCLUDING the penalty. ──
	t.Log("\n================= LATE-PAYMENT PENALTY =================")
	dueStr := "2026-06-05" // safely in the past relative to today (≥ mid-June)
	overdueDays, penalty := helpers.ComputePenalty(dueStr, 20, true, now)
	base := int64(4410)
	total := base + int64(penalty)
	t.Logf("seed: bill due %s · base %s · %d วันเกินกำหนด × 20 = ค่าปรับ %s · รวมต้องจ่าย %s",
		dueStr, thb(base), overdueDays, thb(int64(penalty)), thb(total))

	_, err = db.Collection("bills").InsertOne(ctx, models.Bill{
		OwnerID: ownerID, ApartmentID: aptID, RoomID: roomID, RoomNumber: "101",
		TenantName: "คุณสมชาย ใจดี", Year: 2026, Month: 6, BillDate: "2026-06-01",
		BillNumber: "INV-2026-06-101",
		Lines: []models.GeneratedBillLine{
			{ItemID: "rent", Label: "ค่าเช่า", Qty: 1, UnitPrice: 3500, Amount: 3500},
			{ItemID: "water", Label: "ค่าน้ำ", HasMeter: true, Before: 120, After: 135, Qty: 15, UnitPrice: 18, Amount: 270},
			{ItemID: "electric", Label: "ค่าไฟ", HasMeter: true, Before: 1000, After: 1080, Qty: 80, UnitPrice: 8, Amount: 640},
		},
		GrandTotal: float64(base), Status: models.BillStatusPending, Active: true,
		DueDate: dueStr, PenaltyPerDay: 20, PenaltyEnabled: true,
		TemplateSnapshot: models.BillTemplateSnapshot{DueNotice: "ชำระภายในวันที่ 5 มิ.ย. 2569"},
		CreatedAt:        time.Now(), UpdatedAt: time.Now(),
	})
	must(t, err, "seed overdue bill")

	penUser := "U_penalty"
	_, err = users.FindOrCreate(ctx, ownerID, aptID, penUser, "สมชาย", "")
	must(t, err, "seed penalty user")
	_, err = users.LinkRoom(ctx, aptID, penUser, roomID)
	must(t, err, "link penalty user")

	penReplies := map[string]string{}
	for _, p := range []struct{ tag, msg string }{
		{"bill total (overdue)", "บิลเดือนนี้เท่าไหร่ครับ มีค่าปรับด้วยมั้ย"},
		{"how much penalty", "ผมค้างเกินกำหนดมากี่วันแล้ว ต้องจ่ายเพิ่มอีกเท่าไหร่"},
		{"total with penalty", "สรุปตอนนี้ผมต้องจ่ายทั้งหมดเท่าไหร่ครับ"},
	} {
		cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		reply, herr := h.Handle(cctx, ownerID, aptID, penUser, p.msg)
		cancel()
		if herr != nil {
			t.Errorf("[penalty:%s] Handle error: %v", p.tag, herr)
			continue
		}
		penReplies[p.tag] = reply
		t.Logf("\n🧑 [%s]\n   %s\n🤖 %s", p.tag, p.msg, strings.ReplaceAll(reply, "\n", "\n   "))
	}

	penaltyStr := thb(int64(penalty))
	totalStr := thb(total)
	daysStr := strconv.Itoa(overdueDays)

	mentions := func(reply string, subs ...string) bool {
		for _, want := range subs {
			if !strings.Contains(reply, want) {
				return false
			}
		}
		return true
	}
	checkPen := func(tag string, ok bool, detail string) {
		st := "✅ PASS"
		if !ok {
			st = "❌ FAIL"
		}
		t.Logf("%s  %s — %s", st, tag, detail)
		if !ok {
			t.Errorf("%s FAILED: %s", tag, detail)
		}
	}

	// Across the three penalty turns, the AI must communicate the penalty amount,
	// the days overdue, and the total-with-penalty at least once each.
	all := penReplies["bill total (overdue)"] + "\n" + penReplies["how much penalty"] + "\n" + penReplies["total with penalty"]
	checkPen("mentions penalty amount ("+penaltyStr+")", strings.Contains(all, penaltyStr),
		"in: "+oneLine(all))
	checkPen("mentions days overdue ("+daysStr+" วัน)", mentions(all, daysStr, "วัน"),
		"in: "+oneLine(all))
	checkPen("mentions total WITH penalty ("+totalStr+")", strings.Contains(all, totalStr),
		"in: "+oneLine(all))
}

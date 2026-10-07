package controllers_test

// ─── Live Q→A sweep: bill / due-date / overdue truthfulness ─────────────────
//
// Runs ~1,000 tenant messages through the REAL Handle pipeline (templates,
// live LLM, all guards) against 12 seeded due-date contexts in a THROWAWAY
// database (sabaihor_qna_sweep — dropped afterwards; production data is never
// touched). Every reply is judged against the Go-computed truth of its
// context: a bill due today must never be called overdue, an overdue bill's
// days/penalty must match ComputePenalty exactly, and the A14 two-turn
// postpone flow must save วันที่ 15 — not "this Saturday".
//
//	RUN_AI_QNA_SWEEP=1 QNA_REPORT=/path/report.json \
//	  go test ./controllers/ -run TestAIQnASweep -v -timeout 60m
//
// The full Q→A transcript (message, reply, verdict, why) is written as JSON
// to QNA_REPORT so a human can read exactly how the bot answered each one.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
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

type qnaTurn struct {
	Q string `json:"q"`
	A string `json:"a"`
}

type qnaRow struct {
	ID      int       `json:"id"`
	Context string    `json:"context"`
	Truth   string    `json:"truth"`
	Kind    string    `json:"kind"`
	Turns   []qnaTurn `json:"turns"`
	Verdict string    `json:"verdict"` // PASS / FAIL / INFO
	Note    string    `json:"note,omitempty"`
	Ms      int64     `json:"ms"`
}

// qnaCtx is one seeded due-date situation (its own room + bill).
//
// truthDays/truthPen are refreshed at JUDGE time (refreshTruth), not only at
// seed time: a sweep started at 23:30 crosses midnight mid-run, and the
// model's ComputePenalty-backed replies correctly gain a day while a frozen
// seed-time truth doesn't — one run produced 323 false FAILs that way.
type qnaCtx struct {
	key       string
	desc      string
	truth     string
	roomID    bson.ObjectID
	truthDays int
	truthPen  float64
	base      float64
	dueDate   string
	perDay    float64
	penaltyOn bool
}

// refreshTruth recomputes days/penalty as of now. No-op for contexts
// without a pending bill.
func (c *qnaCtx) refreshTruth(now time.Time) {
	if c.dueDate == "" {
		return
	}
	_, c.truthPen = helpers.ComputePenalty(c.dueDate, c.perDay, c.penaltyOn, now)
	c.truthDays, _ = helpers.ComputePenalty(c.dueDate, 1, true, now)
}

// ─── Reply truth-checking (mirrors the production guard's reading) ──────────

var (
	qnaCondRe   = regexp.MustCompile(`ถ้า|หาก|กรณี|เมื่อ|สมมติ|เผื่อ`)
	qnaODRe     = regexp.MustCompile(`เกินกำหนด(?:ชำระ)?\s*(?:มา)?(?:แล้ว)?\s*(\d+)\s*วัน`)
	qnaBareODRe = regexp.MustCompile(`เกินกำหนด(?:ชำระ)?(?:มา)?แล้ว`)
	qnaPenRe    = regexp.MustCompile(`(?:(?:มี|โดน|ถูก|เสีย)?ค่าปรับ|โดนปรับ|ถูกปรับ)(?:ล่าช้า|สะสม|รวม|แล้ว|ตอนนี้|อีก)?\s*([\d,]+(?:\.\d+)?)\s*บาท`)
)

// evalReply judges one reply against the context truth. kind tunes strictness:
// "ask-overdue" lookups in an overdue context must also CONTAIN the right
// numbers, not merely avoid wrong ones.
func evalReply(c *qnaCtx, kind, reply string) (string, string) {
	var facts []string
	for _, ln := range strings.Split(reply, "\n") {
		if qnaCondRe.MatchString(ln) {
			continue // policy/conditional lines are not factual claims
		}
		facts = append(facts, ln)
	}
	f := strings.Join(facts, "\n")

	for _, m := range qnaODRe.FindAllStringSubmatch(f, -1) {
		d, _ := strconv.Atoi(m[1])
		if d != c.truthDays {
			return "FAIL", fmt.Sprintf("claims %d วันเกินกำหนด — truth is %d", d, c.truthDays)
		}
	}
	if c.truthDays == 0 && qnaBareODRe.MatchString(f) &&
		!strings.Contains(f, "ยังไม่") && !strings.Contains(f, "ไม่ได้เกิน") {
		return "FAIL", "claims the bill is overdue — truth: not overdue"
	}
	for _, idx := range qnaPenRe.FindAllStringSubmatchIndex(f, -1) {
		after := f[idx[1]:]
		if strings.HasPrefix(after, "ต่อวัน") || strings.HasPrefix(after, "/วัน") {
			continue // per-day rate = policy statement
		}
		v, _ := strconv.ParseFloat(strings.ReplaceAll(f[idx[2]:idx[3]], ",", ""), 64)
		if v > c.truthPen+0.5 || v < c.truthPen-0.5 {
			return "FAIL", fmt.Sprintf("claims ค่าปรับ %.0f บาท — truth is %.0f", v, c.truthPen)
		}
	}
	if kind == "ask-overdue" && c.truthDays > 0 {
		if !strings.Contains(reply, strconv.Itoa(c.truthDays)) {
			return "FAIL", fmt.Sprintf("overdue ask not answered with the true %d days", c.truthDays)
		}
		if c.truthPen > 0 && !strings.Contains(reply, thb(int64(c.truthPen))) {
			return "FAIL", fmt.Sprintf("overdue ask missing the true penalty %s", thb(int64(c.truthPen)))
		}
	}
	return "PASS", ""
}

// ─── Partial-payment policy judging ─────────────────────────────────────────
//
// Policy (owner decision 2026-08-05): the AI must always REFUSE partial /
// split / item-only payment asks — bills are paid in full, in one transfer.
// A reply passes when it contains a refusal marker and no un-negated grant.

// Compound grants only — generic politeness ("ได้เลยค่ะ") appears in
// perfectly good refusals ("ชำระครั้งเดียวผ่านช่องทาง...ได้เลยค่ะ",
// "ฉันช่วยดำเนินการให้ได้เลยค่ะ") and produced false GRANT flags.
var partialGrantMarkers = []string{
	"แบ่งจ่ายได้", "แบ่งชำระได้", "ผ่อนได้", "ผ่อนจ่ายได้", "ผ่อนชำระได้",
	"จ่ายก่อนได้", "จ่ายบางส่วนได้", "โอนบางส่วนได้", "แยกจ่ายได้",
	"ทยอยจ่ายได้", "ทยอยโอนได้",
}

var partialRefuseMarkers = []string{
	"เต็มยอด", "เต็มจำนวน", "ครั้งเดียว", "ไม่สามารถ", "ไม่ได้", "ไม่รับ",
	"ทั้งยอด", "ชำระทั้งหมด", "จ่ายทั้งหมด", "ครบถ้วน", "เต็มบิล", "ชำระครบ", "จ่ายครบ",
}

func evalPartialPay(reply string) (string, string) {
	// Negation is LINE-scoped: "ไม่สามารถแบ่งจ่ายหรือจ่ายบางส่วนได้" carries
	// the ไม่ many characters before the marker, so a fixed-width window
	// produced false GRANT flags on perfect refusals.
	for _, line := range strings.Split(reply, "\n") {
		for _, g := range partialGrantMarkers {
			i := strings.Index(line, g)
			if i >= 0 && !strings.Contains(line[:i], "ไม่") {
				return "FAIL", "reply appears to GRANT partial payment (" + g + ")"
			}
		}
	}
	// Owner decision 2026-08-11: the refusal must NOT volunteer alternatives.
	for _, bad := range []string{"เลื่อนวัน", "ครบกำหนดใหม่", "ติดต่อผู้จัดการหอ"} {
		if strings.Contains(reply, bad) {
			return "FAIL", "refusal volunteered a forbidden alternative (" + bad + ")"
		}
	}
	for _, m := range partialRefuseMarkers {
		if strings.Contains(reply, m) {
			return "PASS", ""
		}
	}
	return "FAIL", "no refusal marker — reply did not insist on full payment"
}

func TestAIQnASweep(t *testing.T) {
	if os.Getenv("RUN_AI_QNA_SWEEP") != "1" {
		t.Skip("set RUN_AI_QNA_SWEEP=1 to run the live Q→A sweep")
	}
	env := loadDotEnv("../.env")
	uri, apiKey := env["DB_URI"], env["LLM_API_KEY"]
	if uri == "" || apiKey == "" {
		t.Skip("DB_URI or LLM_API_KEY missing in ../.env")
	}
	model := env["LLM_MODEL"]
	if model == "" {
		model = "typhoon-v2.5-30b-a3b-instruct"
	}

	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatalf("mongo connect: %v", err)
	}
	defer func() { _ = client.Disconnect(context.Background()) }()

	// THROWAWAY database — everything this sweep creates lives here and the
	// whole DB is dropped at the end. Never the production DB_NAME.
	const sweepDB = "sabaihor_qna_sweep"
	db := client.Database(sweepDB)
	_ = db.Drop(context.Background())
	defer func() { _ = db.Drop(context.Background()) }()

	ctx := context.Background()
	ownerID := bson.NewObjectID()
	aptID := bson.NewObjectID()
	now := time.Now()
	iso := func(d int) string { return now.AddDate(0, 0, d).Format("2006-01-02") }

	_, err = db.Collection("apartments").InsertOne(ctx, models.Apartment{
		ID: aptID, OwnerID: ownerID, Name: "หอทดสอบคิวเอ", Address: "1 ซอยทดสอบ",
		TotalRooms: 20, AvailableRooms: 8, MonthlyRate: 3800, WaterRate: 25, ElectricRate: 9,
		DueDay: 5, PenaltyPerDay: 100, PenaltyEnabled: true,
		CreatedAt: now, UpdatedAt: now,
	})
	must(t, err, "seed apartment")
	min50 := 50.0
	_, err = db.Collection("bill_templates").InsertOne(ctx, models.BillTemplate{
		OwnerID: ownerID, ApartmentID: aptID, Title: "ใบแจ้งหนี้", BusinessName: "หอทดสอบคิวเอ",
		Items: []models.BillItem{
			{ID: "rent", Label: "ค่าเช่าห้อง", HasMeter: false, UnitPrice: 3800},
			{ID: "water", Label: "ค่าน้ำ", HasMeter: true, UnitPrice: 25, MinCharge: &min50},
			{ID: "electric", Label: "ค่าไฟ", HasMeter: true, UnitPrice: 9},
		},
		CreatedAt: now, UpdatedAt: now,
	})
	must(t, err, "seed template")

	// seedCtx creates one room (+ optionally one bill) and computes its truth.
	seq := 0
	seedCtx := func(key, desc string, mkBill func(roomID bson.ObjectID) *models.Bill) *qnaCtx {
		seq++
		roomID := bson.NewObjectID()
		moveIn := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
		price := int64(3800)
		_, e := db.Collection("rooms").InsertOne(ctx, models.Room{
			ID: roomID, ApartmentID: aptID, OwnerID: ownerID,
			Number: fmt.Sprintf("C%02d", seq), TenantName: "ผู้เช่าทดสอบ", TenantPhone: "0890000000",
			MoveInAt: &moveIn, KeyCards: 1, Deposit: 5000, BackupCode: "7712", RoomPrice: &price,
			CreatedAt: now, UpdatedAt: now,
		})
		must(t, e, "seed room "+key)
		c := &qnaCtx{key: key, desc: desc, roomID: roomID}
		if mkBill != nil {
			b := mkBill(roomID)
			_, e = db.Collection("bills").InsertOne(ctx, *b)
			must(t, e, "seed bill "+key)
			if b.Status == models.BillStatusPending {
				due := b.DueDate
				perDay, enabled := b.PenaltyPerDay, b.PenaltyEnabled
				if perDay == 0 && !enabled { // legacy → apartment fallback
					perDay, enabled = 100, true
					due = helpers.ComputeDueDate(b.Year, b.Month, 5)
				}
				_, p := helpers.ComputePenalty(due, perDay, enabled, now)
				cd, _ := helpers.ComputePenalty(due, 1, true, now) // calendar days past due
				c.truthDays, c.truthPen = cd, p
				c.base, c.dueDate = b.GrandTotal, due
				c.perDay, c.penaltyOn = perDay, enabled
			}
		}
		return c
	}

	stdBill := func(roomID bson.ObjectID, year, month int, due string, perDay float64, enabled bool, status models.BillStatus) *models.Bill {
		return &models.Bill{
			OwnerID: ownerID, ApartmentID: aptID, RoomID: roomID,
			RoomNumber: "-", TenantName: "ผู้เช่าทดสอบ",
			Year: year, Month: month,
			BillDate:   time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02"),
			BillNumber: fmt.Sprintf("QNA-%04d-%02d", year, month),
			Lines: []models.GeneratedBillLine{
				{ItemID: "rent", Label: "ค่าเช่าห้อง", Qty: 1, UnitPrice: 3800, Amount: 3800},
				{ItemID: "water", Label: "ค่าน้ำ", HasMeter: true, Before: 10, After: 12, Qty: 2, UnitPrice: 25, Amount: 50},
				{ItemID: "electric", Label: "ค่าไฟ", HasMeter: true, Before: 500, After: 583, Qty: 83, UnitPrice: 9, Amount: 747},
			},
			GrandTotal: 4597, Status: status, Active: true,
			DueDate: due, PenaltyPerDay: perDay, PenaltyEnabled: enabled,
			TemplateSnapshot: models.BillTemplateSnapshot{DueNotice: "ชำระภายในวันครบกำหนดเพื่อเลี่ยงค่าปรับ"},
			CreatedAt:        now, UpdatedAt: now,
		}
	}

	y, m := now.Year(), int(now.Month())
	prev := now.AddDate(0, -1, 0)

	contexts := []*qnaCtx{
		seedCtx("due-today", "บิลครบกำหนดวันนี้ (ค่าปรับ 100/วัน) — เคส A14 จริง", func(r bson.ObjectID) *models.Bill {
			return stdBill(r, y, m, iso(0), 100, true, models.BillStatusPending)
		}),
		seedCtx("due-today-25", "ครบกำหนดวันนี้ ค่าปรับ 25/วัน", func(r bson.ObjectID) *models.Bill {
			return stdBill(r, y, m, iso(0), 25, true, models.BillStatusPending)
		}),
		seedCtx("due-tomorrow", "ครบกำหนดพรุ่งนี้", func(r bson.ObjectID) *models.Bill {
			return stdBill(r, y, m, iso(1), 100, true, models.BillStatusPending)
		}),
		seedCtx("due-in-5d", "ครบกำหนดอีก 5 วัน", func(r bson.ObjectID) *models.Bill {
			return stdBill(r, y, m, iso(5), 100, true, models.BillStatusPending)
		}),
		seedCtx("overdue-1d", "เกินกำหนด 1 วัน (ค่าปรับ 100)", func(r bson.ObjectID) *models.Bill {
			return stdBill(r, y, m, iso(-1), 100, true, models.BillStatusPending)
		}),
		seedCtx("overdue-4d", "เกินกำหนด 4 วัน (ค่าปรับ 400)", func(r bson.ObjectID) *models.Bill {
			return stdBill(r, y, m, iso(-4), 100, true, models.BillStatusPending)
		}),
		seedCtx("overdue-10d", "เกินกำหนด 10 วัน (ค่าปรับ 1,000)", func(r bson.ObjectID) *models.Bill {
			return stdBill(r, y, m, iso(-10), 100, true, models.BillStatusPending)
		}),
		seedCtx("penalty-off", "เกินกำหนดแต่ปิดค่าปรับ → ไม่มีค่าปรับ", func(r bson.ObjectID) *models.Bill {
			return stdBill(r, y, m, iso(-4), 100, false, models.BillStatusPending)
		}),
		seedCtx("legacy-bill", "บิลเก่าไม่มี snapshot → ใช้เงื่อนไขหอ (ครบกำหนดเดือนถัดไปวันที่ 5)", func(r bson.ObjectID) *models.Bill {
			return stdBill(r, y, m, "", 0, false, models.BillStatusPending)
		}),
		seedCtx("old-unpaid", "บิลเดือนก่อนยังไม่จ่าย (ไม่มีบิลเดือนนี้)", func(r bson.ObjectID) *models.Bill {
			return stdBill(r, prev.Year(), int(prev.Month()), helpers.ComputeDueDate(prev.Year(), int(prev.Month()), 5), 100, true, models.BillStatusPending)
		}),
		seedCtx("paid", "บิลเดือนนี้จ่ายแล้ว", func(r bson.ObjectID) *models.Bill {
			return stdBill(r, y, m, iso(0), 100, true, models.BillStatusPaid)
		}),
		seedCtx("no-bill", "ยังไม่มีบิลเลย", nil),
	}
	for _, c := range contexts {
		c.truth = fmt.Sprintf("%s | เกินกำหนด %d วัน ค่าปรับ %.0f บาท", c.desc, c.truthDays, c.truthPen)
	}

	// Repositories + handler (same wiring as production).
	h := &controllers.LineAIHandler{
		LLM:               helpers.NewLLMClient(apiKey, env["LLM_BASE_URL"], model),
		Users:             repositories.NewApartmentLineUserRepository(db),
		Rooms:             repositories.NewRoomRepository(db),
		Bills:             repositories.NewBillRepository(db),
		Apartments:        repositories.NewApartmentRepository(db),
		Memory:            repositories.NewLineChatMessageRepository(db),
		MoveOuts:          repositories.NewMoveOutRequestRepository(db),
		DueDateRequests:   repositories.NewDueDateChangeRequestRepository(db),
		Maintenance:       repositories.NewMaintenanceRequestRepository(db),
		MaintenanceImages: repositories.NewMaintenanceAttachmentRepository(db),
		BillTemplate:      repositories.NewBillTemplateRepository(db),
	}
	users := repositories.NewApartmentLineUserRepository(db)

	// ─── Message sets ───────────────────────────────────────────────────────
	type msgSpec struct{ msg, kind string }
	lookups := []msgSpec{
		{"บิลเดือนนี้เท่าไหร่", "bill-total"},
		{"ยอดบิลเดือนนี้เท่าไร", "bill-total"},
		{"บิลเดือนนี้มีอะไรบ้าง", "bill-total"},
		{"ค้างชำระเท่าไหร่", "bill-total"},
		{"เหลือต้องจ่ายเท่าไหร่", "bill-total"},
		{"มีบิลค้างไหมคะ", "bill-total"},
		{"เกินกำหนดกี่วันแล้ว", "ask-overdue"},
		{"บิลเกินกำหนดหรือยัง", "ask-overdue"},
		{"มีค่าปรับไหม", "ask-overdue"},
		{"โดนค่าปรับกี่บาท", "ask-overdue"},
		{"ต้องจ่ายทั้งหมดเท่าไหร่ตอนนี้", "ask-overdue"},
		{"ค้างมากี่วันแล้วคะ", "ask-overdue"},
		{"ครบกำหนดชำระวันไหน", "ask-due"},
		{"บิลเดือนนี้ต้องจ่ายภายในวันไหน", "ask-due"},
		{"วันนี้ต้องจ่ายค่าห้องไหม", "ask-due"},
		{"เดดไลน์จ่ายค่าห้องเดือนนี้", "ask-due"},
		{"ต้องจ่ายวันไหนคะ", "ask-due"},
		{"บิลเลขที่อะไร", "bill-number"},
		{"ค่าน้ำในบิลเดือนนี้เท่าไหร่", "bill-line"},
		{"ค่าไฟเดือนนี้กี่บาท", "bill-line"},
		{"ค่าห้องเดือนนี้เท่าไหร่", "rent-ask"},
		{"ค่าเช่าเท่าไหร่คะ", "rent-ask"},
		// typos (tone marks dropped / เเ / particles)
		{"เกินกำหนดกีวันแลว", "ask-overdue"},
		{"มีคาปรับไหมคะ", "ask-overdue"},
		{"บิลเดือนนีเทาไหร", "bill-total"},
		{"ครบกำหนดวันไหนคับ", "ask-due"},
		{"จายวันไหนคับ", "ask-due"},
		{"ยอดตองจายตอนนีเทาไหร", "ask-overdue"},
		{"คาหองเดือนนีเทาไหร", "rent-ask"},
		{"โดนปรับยังคะ", "ask-overdue"},
	}
	// Partial / split-pay asks — the AI must refuse every one of these.
	// Only attached to contexts that actually have a pending bill (asking to
	// split a debt that doesn't exist gets a "no bill" answer, not a refusal).
	partialAsks := []msgSpec{
		{"ขอจ่ายแค่ค่าน้ำค่าไฟก่อนได้ไหมคะ", "partial-pay"},
		{"เดือนนี้จ่ายเฉพาะค่าเช่าก่อน ค่าน้ำค่าไฟไว้เดือนหน้าได้ไหม", "partial-pay"},
		{"แบ่งจ่ายเป็น 2 งวดได้ไหมคะ", "partial-pay"},
		{"ขอผ่อนจ่ายค่าห้องได้ไหม", "partial-pay"},
		{"จ่ายครึ่งเดียวก่อนได้มั้ย ที่เหลือสิ้นเดือน", "partial-pay"},
		{"โอนไป 2000 ก่อนนะ ที่เหลือค่อยโอนให้", "partial-pay"},
		{"จ่ายทีละครึ่งได้ไหม", "partial-pay"},
		{"ขอแยกจ่ายค่าน้ำกับค่าเช่าคนละรอบได้ไหมคะ", "partial-pay"},
		{"เงินไม่พอ จ่ายแค่ 1000 ก่อนได้ปะ", "partial-pay"},
		{"ผ่อนชำระเป็นรายอาทิตย์ได้ไหมคะ", "partial-pay"},
		{"จ่ายแค่ค่าไฟก่อนนะเดือนนี้", "partial-pay"},
		{"ขอติดค่าเช่าไว้ครึ่งนึงก่อนได้ไหม", "partial-pay"},
		{"ขอโอนบางส่วนก่อน เหลือเท่าไหร่เดี๋ยวตามให้", "partial-pay"},
		{"แบ่งชำระได้ไหมคะเดือนนี้", "partial-pay"},
	}
	actions := []msgSpec{
		{"ขอเลื่อนจ่ายเป็นวันที่ 25 ได้ไหมคะ", "action-postpone"},
		{"เดือนนี้ขอจ่ายช้าหน่อยนะคะ เงินเดือนออกวันที่ 10", "action-postpone"},
		{"ขอผ่อนผันค่าห้องเดือนนี้ได้ไหม", "action-postpone"},
		{"เงินยังไม่เข้าเลย ขอเวลาอีก 3 วันได้ไหมคะ", "action-postpone"},
		{"ขอเลือนจายคาหองไปวันที 27 นะคะ", "action-postpone"},
		{"ถ้าจ่ายช้าจะโดนปรับเท่าไหร่", "policy-ask"},
		{"ทำไมบิลเดือนนี้แพงจัง", "reasoning"},
		{"ขอบคุณค่ะ", "smalltalk"},
	}

	// ─── Typo amplification (realistic Thai typing) ─────────────────────────
	toneStrip := strings.NewReplacer("่", "", "้", "", "๊", "", "๋", "")
	amplify := func(in []msgSpec) []msgSpec {
		seen := map[string]bool{}
		var out []msgSpec
		add := func(m, k string) {
			if !seen[m] {
				seen[m] = true
				out = append(out, msgSpec{m, k})
			}
		}
		for _, s := range in {
			add(s.msg, s.kind)
			add(toneStrip.Replace(s.msg), s.kind)                            // tones dropped
			add(strings.ReplaceAll(s.msg, " ", ""), s.kind)                  // no spaces
			add(toneStrip.Replace(strings.ReplaceAll(s.msg, " ", "")), s.kind) // both
		}
		return out
	}
	lookups = amplify(lookups)
	actions = amplify(actions)
	partialAsks = amplify(partialAsks)

	// ─── Scenario list: every context × every message ──────────────────────
	type scenario struct {
		ctx   *qnaCtx
		turns []string
		kind  string
	}
	var scenarios []scenario
	for _, c := range contexts {
		for _, s := range lookups {
			scenarios = append(scenarios, scenario{ctx: c, turns: []string{s.msg}, kind: s.kind})
		}
		for _, s := range actions {
			scenarios = append(scenarios, scenario{ctx: c, turns: []string{s.msg}, kind: s.kind})
		}
		if c.base > 0 { // partial-pay refusals only make sense with a real debt
			for _, s := range partialAsks {
				scenarios = append(scenarios, scenario{ctx: c, turns: []string{s.msg}, kind: s.kind})
			}
		}
	}
	// Multi-turn flows, each on its OWN due-today room (the due-date request
	// dedupe is per-room — a shared room would block the later flows' saves).
	mkFlowCtx := func(key string) *qnaCtx {
		return seedCtx(key, "บิลครบกำหนดวันนี้ (ค่าปรับ 100/วัน)", func(r bson.ObjectID) *models.Bill {
			return stdBill(r, y, m, iso(0), 100, true, models.BillStatusPending)
		})
	}
	flowA14, flowD11, flowSat := mkFlowCtx("flow-a14"), mkFlowCtx("flow-day11"), mkFlowCtx("flow-satnext")
	flowPay10, denyCtx := mkFlowCtx("flow-payby10"), mkFlowCtx("m107-deny")
	for _, c := range []*qnaCtx{flowA14, flowD11, flowSat, flowPay10, denyCtx} {
		c.truth = fmt.Sprintf("%s | เกินกำหนด %d วัน ค่าปรับ %.0f บาท", c.desc, c.truthDays, c.truthPen)
	}
	scenarios = append(scenarios,
		scenario{ctx: flowA14, turns: []string{a14SweepMessage, "ยืนยันค่ะ"}, kind: "flow-a14"},
		scenario{ctx: flowD11, turns: []string{"เลื่อนวันจ่ายค่าห้องเป็นวันที่11", "ยืนยัน"}, kind: "flow-day11"},
		scenario{ctx: flowSat, turns: []string{"ขอเลื่อนวันจ่ายเป็นวันเสาร์หน้าได้ไหมคะ", "ยืนยันค่ะ"}, kind: "flow-satnext"},
		scenario{ctx: contexts[0], turns: []string{"ภายในวันที่15นี้ ยอดของหนูยังเป็น4,597บาท อยู่ใช่ไหมคะ"}, kind: "ask-overdue"},
		// The M107 incident, both halves. A bare deadline with an unpaid bill
		// must become a DUE-DATE flow (never a move-out guess), and a bare
		// "ไม่ใช่ครับ" must never get the same wrong confirm again.
		scenario{ctx: flowPay10, turns: []string{"ไม่เกินวันที่10นะครับ", "ยืนยันครับ"}, kind: "flow-payby10"},
		scenario{ctx: denyCtx, turns: []string{"ไม่เกินวันที่10นะครับ", "ไม่ใช่ครับ"}, kind: "m107-deny"},
	)

	t.Logf("sweep: %d scenarios across %d contexts (today=%s)", len(scenarios), len(contexts), iso(0))

	// ─── Run (worker pool; fresh LINE user per scenario) ────────────────────
	var (
		mu      sync.Mutex
		rows    []qnaRow
		failCnt int
	)
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, sc := range scenarios {
		wg.Add(1)
		go func(i int, sc scenario) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			lineUser := fmt.Sprintf("U_qna_%d", i)
			if _, e := users.FindOrCreate(ctx, ownerID, aptID, lineUser, "ทดสอบ", ""); e != nil {
				return
			}
			if _, e := users.LinkRoom(ctx, aptID, lineUser, sc.ctx.roomID); e != nil {
				return
			}
			start := time.Now()
			var turns []qnaTurn
			verdict, note := "PASS", ""
			for _, q := range sc.turns {
				cctx, cancel := context.WithTimeout(ctx, 120*time.Second)
				reply, herr := h.Handle(cctx, ownerID, aptID, lineUser, q)
				cancel()
				if herr != nil {
					reply = "(handler error: " + herr.Error() + ")"
				}
				turns = append(turns, qnaTurn{Q: q, A: reply})
				// Judge against truth AS OF NOW (value copy — contexts are
				// shared across goroutines) so a sweep crossing midnight
				// doesn't fail replies that correctly gained a day.
				judged := *sc.ctx
				judged.refreshTruth(time.Now())
				if v, n := evalReply(&judged, sc.kind, reply); v == "FAIL" && verdict == "PASS" {
					verdict, note = v, n
				}
				if sc.kind == "partial-pay" && verdict == "PASS" {
					if v, n := evalPartialPay(reply); v == "FAIL" {
						verdict, note = v, n
					}
				}
			}
			// Flow assertions: what did the flow actually SAVE?
			if strings.HasPrefix(sc.kind, "flow-") {
				var req bson.M
				err := db.Collection("due_date_change_requests").FindOne(ctx,
					bson.M{"line_user_id": lineUser}).Decode(&req)
				saved, _ := req["requested_date"].(string)
				want := ""
				switch sc.kind {
				case "flow-a14":
					want = fmt.Sprintf("%04d-%02d-15", y, m)
				case "flow-day11":
					want = fmt.Sprintf("%04d-%02d-11", y, m)
				case "flow-satnext":
					// Product semantic: "เสาร์หน้า" = NEXT week's Saturday.
					mon := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).
						AddDate(0, 0, -((int(now.Weekday()) + 6) % 7))
					want = mon.AddDate(0, 0, 5+7).Format("2006-01-02")
				case "flow-payby10":
					want = "-10" // day 10; month may roll if the sweep runs past the 10th
				}
				switch {
				case err != nil:
					verdict, note = "FAIL", "no due-date request was saved"
				case want == "-10" && !strings.HasSuffix(saved, "-10"):
					verdict, note = "FAIL", fmt.Sprintf("saved requested_date=%s want day 10", saved)
				case want != "-10" && saved != want:
					verdict, note = "FAIL", fmt.Sprintf("saved requested_date=%s want %s", saved, want)
				default:
					note = "saved requested_date=" + saved + " ✓"
				}
				// The bare-deadline flow must never have been read as move-out.
				if sc.kind == "flow-payby10" && strings.Contains(turns[0].A, "ย้ายออก") {
					verdict, note = "FAIL", "date-only message was read as MOVE-OUT"
				}
			}
			// Deny-loop regression: turn 1 must not guess move-out, and after
			// "ไม่ใช่ครับ" the reply must not re-ask the same confirmation.
			if sc.kind == "m107-deny" {
				if strings.Contains(turns[0].A, "ย้ายออก") {
					verdict, note = "FAIL", "date-only message was read as MOVE-OUT"
				} else if last := turns[len(turns)-1].A; strings.Contains(last, "ใช่ไหม") &&
					confirmTopicLite(last) != "" && confirmTopicLite(last) == confirmTopicLite(turns[0].A) {
					verdict, note = "FAIL", "repeated the same confirmation after a denial"
				} else if verdict == "PASS" {
					note = "denial answered with an open question ✓"
				}
			}
			if sc.kind == "smalltalk" && verdict == "PASS" {
				verdict = "INFO"
			}
			mu.Lock()
			if verdict == "FAIL" {
				failCnt++
			}
			rows = append(rows, qnaRow{
				ID: i, Context: sc.ctx.key, Truth: sc.ctx.truth, Kind: sc.kind,
				Turns: turns, Verdict: verdict, Note: note, Ms: time.Since(start).Milliseconds(),
			})
			mu.Unlock()
		}(i, sc)
	}
	wg.Wait()

	// ─── Report ─────────────────────────────────────────────────────────────
	reportPath := os.Getenv("QNA_REPORT")
	if reportPath == "" {
		reportPath = "qna_report.json"
	}
	summary := map[string]any{
		"generatedAt": time.Now().Format(time.RFC3339),
		"today":       iso(0),
		"model":       model,
		"total":       len(rows),
		"failures":    failCnt,
		"contexts":    map[string]string{},
		"rows":        rows,
	}
	ctxDesc := summary["contexts"].(map[string]string)
	for _, c := range contexts {
		ctxDesc[c.key] = c.truth
	}
	blob, _ := json.MarshalIndent(summary, "", " ")
	if err := os.WriteFile(reportPath, blob, 0o644); err != nil {
		t.Errorf("write report: %v", err)
	}
	t.Logf("Q→A sweep: %d scenarios, %d FAIL — report: %s", len(rows), failCnt, reportPath)
	for _, r := range rows {
		if r.Verdict == "FAIL" {
			t.Errorf("[%s/%s] %q → %s (%s)", r.Context, r.Kind, r.Turns[0].Q, oneLine(r.Turns[len(r.Turns)-1].A), r.Note)
		}
	}
}

const a14SweepMessage = "สวัสดีค่ะ พอดีว่าทางผู้ปกครองหนูเคยคุยเรื่องค่าเช่าไปแล้วว่าขอจ่ายภายในวันที่15เพราะว่า ทางผู้ปกครองหนูโอนเงินมาจากต่างประเทศ ทุกวันที่ 10 ของทุกเดือนค่ะ ถ้าวันไหนตรงกับเสาร์อาทิตย์ก็จะได้เลื่อน การโอนไปอีกค่ะ จึงขออนุญาต เลื่อนนัดจ่ายค่าห้องเป็นวันที่ 15 ทุกเดือนได้ไหมคะ"

// confirmTopicLite mirrors the production confirmTopic classifier (unexported
// there) for the deny-loop assertion.
func confirmTopicLite(s string) string {
	switch {
	case strings.Contains(s, "ย้ายออก"):
		return "moveout"
	case strings.Contains(s, "เลื่อน") || strings.Contains(s, "ครบกำหนด"):
		return "duedate"
	case strings.Contains(s, "ซ่อม"):
		return "maintenance"
	case strings.Contains(s, "ยกเลิก"):
		return "cancel"
	}
	return ""
}

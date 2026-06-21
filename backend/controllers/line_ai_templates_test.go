package controllers

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/models"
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

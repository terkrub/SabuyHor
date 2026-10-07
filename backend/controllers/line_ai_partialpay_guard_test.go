package controllers

import "testing"

// The guard trigger must catch real split-pay asks (tone-stripped typing
// included) and must NEVER fire on the allowed neighbors: due-date
// postponement (ผ่อนผัน) and "how much" questions (แค่ไหน).
func TestPartialPayAsked(t *testing.T) {
	yes := []string{
		"ขอจ่ายแค่ค่าน้ำค่าไฟก่อนได้ไหมคะ",
		"จายแคคาไฟกอนนะเดือนนี",   // tone-stripped
		"แบ่งจ่ายเป็น 2 งวดได้ไหม",
		"แบงชำระไดไหมคะเดือนนี",
		"ขอผ่อนจ่ายค่าห้องได้ไหม",
		"ผอนชำระเป็นรายอาทิตย์ไดไหมคะ",
		"จ่ายครึ่งเดียวก่อนได้มั้ย",
		"จายครึงเดียวกอนไดมัยทีเหลือสินเดือน",
		"ขอโอนบางส่วนก่อน เหลือเท่าไหร่เดี๋ยวตามให้",
		"เงินไม่พอ จ่ายแค่ 1000 ก่อนได้ปะ",
		"เงินไมพอจายแค1000กอนไดปะ",
		"ขอแยกจ่ายค่าน้ำกับค่าเช่าคนละรอบ",
		"จ่ายทีละครึ่งได้ไหม",
		"โอนไป 2000 ก่อนนะ ที่เหลือค่อยโอนให้",
		"โอนไป2000กอนนะทีเหลือคอยโอนให",
	}
	no := []string{
		"ขอผ่อนผันค่าห้องเดือนนี้ได้ไหม", // due-date postponement — allowed flow
		"ค่าห้องต้องจ่ายแค่ไหนคะ",         // "how much" — not "only"
		"บิลเดือนนี้เท่าไหร่",
		"ขอเลื่อนจ่ายเป็นวันที่ 25 ได้ไหมคะ",
		"ค่าน้ำเดือนนี้ใช้ไปเท่าไหร่",
		"ยืนยันค่ะ",
		"ขอบคุณค่ะ",
	}
	for _, m := range yes {
		if !partialPayAsked(m) {
			t.Errorf("partialPayAsked(%q) = false, want true", m)
		}
	}
	for _, m := range no {
		if partialPayAsked(m) {
			t.Errorf("partialPayAsked(%q) = true, want false", m)
		}
	}
}

// The guard must respect a reply that already refuses (model's own words)
// and must catch the failure shapes the sweep exposed.
func TestRefusesPartialPay(t *testing.T) {
	refusals := []string{
		"ขออภัยค่ะ หอพักรับชำระเต็มยอดบิลในครั้งเดียวเท่านั้น",
		"ไม่สามารถแบ่งจ่ายหรือจ่ายบางส่วนได้ค่ะ",
		"ต้องชำระทั้งหมดในคราวเดียวนะคะ",
	}
	nonRefusals := []string{
		"สวัสดีค่ะคุณ ผู้เช่าทดสอบ 😊 มีอะไรให้ช่วยมั้ยคะ",
		"เรื่องนี้ต้องติดต่อผู้จัดการหอโดยตรงนะคะ",
		"ยอดที่ต้องชำระของเดือนสิงหาคม 2569 คือ 4,597 บาทค่ะ",
	}
	for _, r := range refusals {
		if !refusesPartialPay(r) {
			t.Errorf("refusesPartialPay(%q) = false, want true", r)
		}
	}
	for _, r := range nonRefusals {
		if refusesPartialPay(r) {
			t.Errorf("refusesPartialPay(%q) = true, want false", r)
		}
	}
}

// The refusal must never volunteer the banned alternatives (owner decision
// 2026-08-11): no postpone suggestion, no "contact the owner".
func TestVolunteersForbiddenAlternative(t *testing.T) {
	bad := []string{
		"หากติดขัดเรื่องเงิน สามารถขอเลื่อนวันครบกำหนดชำระได้นะคะ",
		"แนะนำให้ติดต่อผู้จัดการหอโดยตรงค่ะ",
		"ชำระภายในวันครบกำหนดใหม่ได้เลยค่ะ",
	}
	ok := []string{
		"ขออภัยค่ะ หอพักรับชำระเต็มยอดบิลในครั้งเดียวเท่านั้น ไม่สามารถแบ่งจ่ายได้ค่ะ",
		"ยอดที่ต้องชำระตอนนี้ทั้งหมด 4,597 บาทค่ะ 🙏",
	}
	for _, r := range bad {
		if !volunteersForbiddenAlternative(r) {
			t.Errorf("volunteersForbiddenAlternative(%q) = false, want true", r)
		}
	}
	for _, r := range ok {
		if volunteersForbiddenAlternative(r) {
			t.Errorf("volunteersForbiddenAlternative(%q) = true, want false", r)
		}
	}
}

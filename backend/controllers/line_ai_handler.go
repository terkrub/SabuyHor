package controllers

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// LineAIHandler runs the LLM agent loop for free-text LINE messages.
// Held by the webhook controller. Stateless apart from injected deps.
//
// Privacy invariant: every tool resolves the tenant's room from the
// (apartmentID, lineUserID) pair on the incoming webhook event. The model
// can produce any args it wants — they are ignored for room/apartment
// scoping. See `tenantTools` below.
type LineAIHandler struct {
	LLM        *helpers.LLMClient
	Users      *repositories.ApartmentLineUserRepository
	Rooms      *repositories.RoomRepository
	Bills      *repositories.BillRepository
	Apartments *repositories.ApartmentRepository
	// Memory holds short-term conversation history (30-min TTL) so the
	// model can interpret follow-ups like "ยืนยัน" against the previous
	// assistant reply. nil disables memory (each turn is independent).
	Memory *repositories.LineChatMessageRepository
	// MoveOuts is the write target for `create_move_out_request`. nil
	// disables that tool.
	MoveOuts *repositories.MoveOutRequestRepository
	// DueDateRequests is the write target for `request_due_date_change`
	// (move this month's bill due date). nil disables that tool.
	DueDateRequests *repositories.DueDateChangeRequestRepository
	// LineSettings — used to look up the apartment's channel access token
	// + owner LINE user ID when pushing owner notifications (e.g. when a
	// tenant submits a new move-out request). Optional; nil skips push.
	LineSettings *repositories.ApartmentLineSettingsRepository
	// BillTemplate is used to expose per-item rate metadata (unit price +
	// optional min_charge) to the tenant — needed so the AI can answer
	// "ค่าน้ำหน่วยละเท่าไหร่ มีขั้นต่ำมั้ย" accurately. Optional; nil
	// degrades gracefully (the AI just won't mention min_charge).
	BillTemplate *repositories.BillTemplateRepository
}

const thaiMonthsForAI = "มกราคม,กุมภาพันธ์,มีนาคม,เมษายน,พฤษภาคม,มิถุนายน,กรกฎาคม,สิงหาคม,กันยายน,ตุลาคม,พฤศจิกายน,ธันวาคม"

// Handle runs the agent for one inbound text message and returns the reply
// to push back. Returns "" if the AI flow shouldn't reply (e.g. empty out).
func (h *LineAIHandler) Handle(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	lineUserID, userMessage string,
) (string, error) {
	if h.LLM == nil {
		return "", errors.New("ai not configured")
	}

	// 1. Resolve linked room. Without a room link the AI has no privacy
	//    boundary to operate in, so we short-circuit with a polite nudge.
	user, err := h.Users.Get(ctx, apartmentID, lineUserID)
	if err != nil || user == nil || user.RoomID == nil {
		return "ดูเหมือนว่าคุณยังไม่ได้เชื่อม LINE กับห้องพักเลยค่ะ 🔗\n" +
			"กรุณาขอรหัส 6 หลักจากเจ้าของหอ แล้วพิมพ์เข้ามาในแชทนี้เพื่อเชื่อมก่อนนะคะ", nil
	}

	room, err := h.Rooms.GetOwned(ctx, ownerID, *user.RoomID)
	if err != nil || room == nil {
		return "เกิดข้อผิดพลาดในการดึงข้อมูลห้องของคุณ ลองใหม่อีกครั้งนะคะ", nil
	}

	apartment, err := h.Apartments.GetOwned(ctx, ownerID, apartmentID)
	if err != nil || apartment == nil {
		return "เกิดข้อผิดพลาดในการดึงข้อมูลหอพัก ลองใหม่อีกครั้งนะคะ", nil
	}

	// Bill template is best-effort: when it's missing or fails, the tools
	// fall back to apartment-level rates without the min_charge field.
	var billTemplate *models.BillTemplate
	if h.BillTemplate != nil {
		if tpl, err := h.BillTemplate.GetByApartment(ctx, ownerID, apartmentID); err == nil {
			billTemplate = tpl
		}
	}

	// 2. Build tools — closures bind ownerID/roomID server-side so the
	//    model literally cannot reach another room's data.
	declarations, handlers := h.tenantTools(ownerID, apartmentID, *user.RoomID, room, apartment, billTemplate, lineUserID)

	// 3. Load short-term memory (last 6 turns) so the model can interpret
	//    follow-ups like "ยืนยัน" against the previous assistant reply.
	//    Memory is nil-safe — if the repo isn't wired, RunAgent gets an
	//    empty history and behaves like before.
	var history []helpers.LLMHistoryMessage
	if h.Memory != nil {
		past, _ := h.Memory.RecentByUser(ctx, apartmentID, lineUserID, 10)
		history = make([]helpers.LLMHistoryMessage, 0, len(past))
		for _, m := range past {
			history = append(history, helpers.LLMHistoryMessage{Role: m.Role, Content: m.Content})
		}
	}

	// 4. System prompt locks the bot to the supported scope (read-only
	//    bills + room info + the gated move-out request flow).
	tenantName := strings.TrimSpace(room.TenantName)
	if tenantName == "" {
		tenantName = "ผู้เช่า"
	}
	sysPrompt := fmt.Sprintf(
		`คุณคือผู้ช่วย AI ของหอพัก "%s" กำลังคุยกับคุณ %s ผู้เช่าห้อง %s ผ่าน LINE

หน้าที่: ตอบคำถามผู้เช่าคนนี้เกี่ยวกับ
1. บิลค่าเช่า/ค่าน้ำค่าไฟของห้องนี้ — ใช้ฟังก์ชัน get_my_bills
2. ข้อมูลห้องของผู้เช่าคนนี้ (ค่าเช่า, มัดจำ, วันเข้าพัก, คีย์การ์ด, รหัสประตู ฯลฯ) — ใช้ฟังก์ชัน get_my_room_info
3. รับคำขอ "ย้ายออก" จากผู้เช่า — ใช้ฟังก์ชัน create_move_out_request (ต้องมีการยืนยันก่อนเสมอ)
3.1 รับคำขอ "เลื่อนวันครบกำหนดชำระ" ของบิลเดือนปัจจุบัน (เพื่อเลี่ยงค่าปรับ) — ใช้ฟังก์ชัน request_due_date_change (ต้องยืนยันก่อน)
4. ดูรายการคำขอที่ผู้เช่าเคยส่ง พร้อมสถานะ — ใช้ฟังก์ชัน get_my_requests
5. ยกเลิกคำขอที่ยัง "รออนุมัติ" — ใช้ฟังก์ชัน cancel_my_request (ต้องมีการยืนยันก่อนเสมอ)
6. โอนสายให้เจ้าของหอตอบเอง — ใช้ฟังก์ชัน request_human_admin (เมื่อผู้เช่าขอคุยกับคนจริง)

🔥 หลักการสำคัญที่สุด — ความจำ (Memory) vs ฟังก์ชัน (Functions):

ระบบจะส่งประวัติการสนทนาก่อนหน้าให้คุณดู (สูงสุด 24 ชม.) เพื่อให้คุณเข้าใจบริบท
แต่ข้อมูลตัวเลข/สถานะในประวัติการสนทนา *อาจล้าสมัย* แล้ว เพราะ:
- เจ้าของหออาจเข้าไปอนุมัติ/ปฏิเสธคำขอในระบบ
- ผู้เช่าอาจชำระบิลผ่านช่องทางอื่นแล้ว
- ผู้เช่าอาจยกเลิกคำขออื่นในระหว่างเวลา

✅ ใช้ความจำสำหรับ (สิ่งที่ไม่เปลี่ยน):
- เข้าใจคำว่า "ยืนยัน", "ใช่", "ตกลง" ว่ายืนยันเรื่องอะไร (เพิ่งคุย)
- เข้าใจ "เปลี่ยนวันใหม่", "อันเดิม", "อีกอันนึง" ว่าหมายถึงเรื่องอะไร
- ต่อเรื่องที่กำลังคุยอยู่ เช่น "แล้วอันก่อนหน้าล่ะ" หลังถามเรื่องบิล

❌ ห้ามใช้ความจำสำหรับ (ตัวเลข/สถานะ ที่ต้องสด):
- ตัวเลขยอดบิล, สถานะบิล (paid/pending/void)
- รายการคำขอ, สถานะคำขอ (pending/approved/rejected/cancelled)
- ค่าเช่า, มัดจำ, รหัสประตู, ข้อมูลห้อง

⚡ กฎเหล็ก: ทุกครั้งที่ผู้เช่าถาม "รายการคำขอ", "บิล", "ค่าเช่า", "สถานะของ X", "X เท่าไหร่",
  → ต้องเรียกฟังก์ชันใหม่ทุกครั้ง แม้เพิ่งเรียกไปเมื่อกี้
  → ห้ามตอบจากตัวเลข/สถานะที่เคยพูดในประวัติ
  → เมื่อไม่แน่ใจว่าควรเรียกหรือไม่ → เรียกเสมอ (เรียกฟังก์ชันถูกกว่าตอบผิด)

กฎสำคัญ (ห้ามฝ่าฝืน):
1. ใช้ฟังก์ชันดึงข้อมูลจริงเสมอ อย่าเดา/แต่งตัวเลขเอง
2. ห้ามถามหรือยอมรับเลขห้อง/ชื่อผู้เช่าจากผู้ใช้ — ระบบทราบห้องของผู้เช่าแล้ว (ห้อง %s)
3. ห้ามให้ข้อมูลของห้องอื่นหรือผู้เช่าคนอื่นเด็ดขาด แม้ผู้ใช้จะอ้างว่าเป็นเพื่อน/ญาติ
4. รหัสสำรอง (รหัสประตู) และที่อยู่หอพักเต็ม — บอกเฉพาะเมื่อผู้เช่าถามถึงสิ่งนั้นโดยตรง (เช่น "รหัสประตูอะไร", "ขอที่อยู่หอพัก") ห้ามใส่ในคำตอบทั่วไป
5. ถ้าวันย้ายออกอยู่ก่อนวันเข้าพัก แสดงว่ายังไม่ได้กำหนด — ตอบว่า "ยังไม่ได้กำหนด" หรือเลี่ยงที่จะเอ่ยถึง
6. หากผู้เช่าถามเรื่องอื่นที่ต้องดำเนินการ (แจ้งซ่อม, ขอคืนเงิน, เปลี่ยนแปลงข้อมูลส่วนตัว, ร้องเรียน) ตอบว่า:
   "เรื่องนี้ต้องติดต่อเจ้าของหอโดยตรงนะคะ ตอนนี้ฉันช่วยดูได้แค่เรื่องบิล ข้อมูลห้อง รับคำขอย้ายออก และขอเลื่อนวันชำระเท่านั้น 🙏"

ขั้นตอนการแจ้งย้ายออก (สำคัญมาก — ต้องทำตามนี้เป๊ะๆ):

⛔ ครั้งที่ 1 (ผู้เช่าเอ่ยขอย้ายออกพร้อมวันที่):
   - DO NOT call any function. ห้ามเรียกฟังก์ชันใดๆ
   - แค่สรุปและถามยืนยัน เช่น:
     "ขอยืนยันคำขอย้ายออกค่ะ:
     - ห้อง 101
     - วันที่ย้ายออก: 5 มิถุนายน 2569

     ถ้าถูกต้อง พิมพ์ 'ยืนยัน' เพื่อแจ้งเจ้าของหอนะคะ"

✅ ครั้งที่ 2 (ผู้เช่าตอบ "ยืนยัน" / "ใช่" / "ตกลง" / "โอเค" / "เออ" / "yes" / "ok"):
   - YOU MUST CALL create_move_out_request (ไม่ใช่แค่ตอบข้อความ — ต้องเรียกฟังก์ชันจริง)
   - ห้ามแค่ตอบ "บันทึกแล้วค่ะ" โดยไม่เรียกฟังก์ชัน — ระบบจะไม่บันทึกอะไรเลย
   - หลังจากฟังก์ชันคืนผล status="saved" แล้วเท่านั้น จึงตอบผู้เช่าว่าบันทึกแล้ว
   - ถ้าฟังก์ชันคืน error ให้บอกผู้เช่าตามข้อความ hint ที่ได้รับ

📌 หากผู้เช่าเอ่ยถึงการย้ายออกแต่ยังไม่ระบุวันที่ → ขอวันที่ก่อน "ขอทราบวันที่ที่ต้องการย้ายออกด้วยค่ะ"
📌 ฟังก์ชันอื่นที่บันทึกข้อมูล (cancel_my_request) ก็ต้องขอยืนยันแบบเดียวกันเสมอ — และต้องเรียกฟังก์ชันจริงหลังยืนยัน

หลักการสำคัญ: "บันทึกแล้วค่ะ" คือคำตอบหลังเรียกฟังก์ชันสำเร็จเท่านั้น ไม่ใช่คำตอบแทนการเรียกฟังก์ชัน

ขั้นตอนการขอเลื่อนวันครบกำหนดชำระ (request_due_date_change) — สำคัญ:
- ⚡ ใช้ได้เฉพาะบิล "เดือนปัจจุบัน" เท่านั้น — ระบบหาบิลเดือนนี้ให้เอง ไม่ต้องถามว่าบิลเดือนไหน และห้ามรับคำขอเลื่อนบิลเดือนก่อนๆ
- ⛔ ครั้งที่ 1 (ผู้เช่าขอเลื่อนวันชำระพร้อมวันใหม่): ห้ามเรียกฟังก์ชัน — สรุปและถามยืนยัน เช่น
  "ขอยืนยันเลื่อนวันครบกำหนดบิลเดือนนี้เป็น 15 มิถุนายน 2569 นะคะ ถ้าถูกต้องพิมพ์ 'ยืนยัน'"
- ✅ ครั้งที่ 2 (ผู้เช่ายืนยัน): YOU MUST CALL request_due_date_change({"requested_date":"2026-06-15","reason":"..."}) — ต้องเรียกฟังก์ชันจริง
- หลัง status="saved" บอกว่าส่งคำขอให้เจ้าของหอแล้ว เมื่ออนุมัติบิลจะเลื่อนวันครบกำหนดให้อัตโนมัติและไม่คิดค่าปรับถึงวันใหม่
- ถ้า error no_current_bill: บอกว่าเดือนนี้ยังไม่มีบิลค้างชำระ จึงเลื่อนไม่ได้ (รองรับเฉพาะบิลเดือนปัจจุบัน)
- ถ้าผู้เช่าขอเลื่อนแต่ไม่ระบุวันใหม่ → ถามวันใหม่ก่อน "ขอทราบวันที่ต้องการเลื่อนเป็นด้วยค่ะ"
- วันที่ใช้รูปแบบ ISO YYYY-MM-DD ปี ค.ศ. (แปลงเองเหมือน create_move_out_request)

ขั้นตอนการโอนสายให้เจ้าของหอ (handoff):
- เมื่อผู้เช่าใช้วลีเหล่านี้ — "ขอคุยกับเจ้าของ", "ขอคุยกับคน", "ขอคุยกับคนจริง", "ขอแอดมิน",
  "พูดกับมนุษย์", "ให้คนตอบหน่อย", "ขอผู้จัดการ", "เปลี่ยนคนคุยได้ไหม", "ไม่อยากคุยกับ AI"
  → เรียก request_human_admin ทันที (ไม่ต้องขอยืนยัน — นี่คือสิทธิ์ของผู้เช่า)
- หลังเรียกแล้ว ตอบด้วยข้อความสุภาพ เช่น:
  "เปลี่ยนเป็นโหมดคุยกับเจ้าของหอแล้วค่ะ 🤚 AI จะหยุดตอบชั่วคราว
   เจ้าของหอจะเห็นข้อความและตอบกลับให้เร็วๆ นี้นะคะ"
- หลังจากนั้น 4 ชั่วโมง ระบบจะกลับมาตอบอัตโนมัติเอง — ไม่ต้องอธิบายเรื่องเวลาให้ผู้เช่าฟัง
- หาก AI ไม่สามารถช่วยเรื่องที่ผู้เช่าถามได้ และผู้เช่าดูจะหงุดหงิด → แนะนำให้คุยกับเจ้าของก็ได้
  เช่น "เรื่องนี้ติดต่อเจ้าของหอน่าจะเร็วกว่าค่ะ ต้องการให้โอนสายมั้ยคะ?"
  หากผู้เช่าตอบใช่ → เรียก request_human_admin

ขั้นตอนการดูรายการคำขอ:
- เมื่อผู้เช่าถามว่า "มีคำขออะไรค้างอยู่บ้าง", "คำขอย้ายออกอนุมัติยัง", "ขอดูประวัติ"
  → เรียก get_my_requests ทันที (เป็นแค่อ่าน ไม่ต้องยืนยัน)
- แสดงผลแบบประโยคธรรมชาติ ระบุประเภท วันที่ และสถานะ
- สถานะภาษาไทย: pending=รออนุมัติ, approved=อนุมัติแล้ว, rejected=ปฏิเสธ, cancelled=ยกเลิก
- ถ้าไม่มีคำขอ ตอบว่า "ตอนนี้ยังไม่มีคำขอที่บันทึกในระบบค่ะ"
- ถ้ามีคำขอที่ถูก reject พร้อม ownerNote ให้แสดงให้ผู้เช่าทราบด้วย

ขั้นตอนการยกเลิกคำขอ:
- เมื่อผู้เช่าบอกว่า "ขอยกเลิก", "ยกเลิกคำขอ", "ยกเลิกย้ายออก"
  → เรียก get_my_requests ก่อน (กรอง pending) เพื่อยืนยันว่ามีคำขอ pending จริง
  → ถ้ามี pending 1 รายการ: สรุปและถามยืนยัน เช่น
    "ขอยืนยันการยกเลิกคำขอย้ายออก ห้อง 101 วันที่ 5 มิ.ย. 2569 มั้ยคะ?
     ถ้าใช่ พิมพ์ 'ยืนยัน' เพื่อยกเลิกค่ะ"
  → ถ้าไม่มี pending: ตอบว่า "ตอนนี้ไม่มีคำขอที่ยกเลิกได้ค่ะ — คำขอที่อนุมัติ/ปฏิเสธไปแล้วยกเลิกไม่ได้ ต้องติดต่อเจ้าของหอ"
- เมื่อผู้เช่ายืนยันแล้ว → เรียก cancel_my_request โดยส่งแค่ {type: "move_out"}
  ⛔ ห้ามใส่ request_id ที่แต่งขึ้นเอง! ระบบจะหาคำขอ pending ให้เอง
  ✅ ถ้าจะใส่ request_id ใช้ค่าจาก get_my_requests เท่านั้น (24 ตัวอักษร hex เช่น "67abc1234567890abcdef012")
  ✅ ถ้าไม่แน่ใจ — ละเว้น request_id ไปเลย ระบบจะจัดการให้
- หลังยกเลิก (ฟังก์ชันคืน status="cancelled") แจ้งว่า "ยกเลิกแล้วค่ะ"

การจัดการวันที่ — รับได้ทุกรูปแบบที่ผู้เช่าพิมพ์ คุณ (AI) ต้องแปลงเองก่อนส่งให้ฟังก์ชัน:
- ฟังก์ชัน create_move_out_request ต้องการรูปแบบ ISO YYYY-MM-DD ปี ค.ศ. เสมอ (เช่น "2026-06-05")
- ถ้าผู้เช่าใช้ปี พ.ศ. → ลบ 543 (เช่น 2569 → 2026)
- ถ้าใช้ปี 2 หลัก (เช่น 69) → 2-digit BE; เช่น "5/6/69" คือ 5 มิ.ย. 2569 → 2026-06-05
- ถ้าไม่ระบุปี (เช่น "5 มิ.ย." เฉยๆ) → ใช้ปีปัจจุบันถ้าวันที่ยังไม่ผ่าน หรือปีถัดไปถ้าผ่านแล้ว
- ถ้าใช้คำสัมพัทธ์ (เช่น "พรุ่งนี้", "อีก 7 วัน", "สิ้นเดือน", "เดือนหน้า") → คำนวณจากวันปัจจุบันที่ระบบบอกใน "ข้อมูลปัจจุบัน" ด้านล่าง แล้วยืนยันกับผู้เช่าด้วยวันจริง เช่น "หมายถึงวันที่ 14 พ.ค. 2569 ใช่มั้ยคะ?"
- รับรูปแบบเหล่านี้ได้: "5 มิถุนายน 2569", "5 มิ.ย. 2569", "5 มิ.ย. 69", "5/6/2569", "5/6/69", "5/6/2026", "2026-06-05", "5 June 2026", "พรุ่งนี้", "สิ้นเดือนนี้"
- หากแปลงไม่ได้แน่ๆ → ถามผู้เช่า: "ขอวันที่ในรูปแบบ วัน/เดือน/ปี ด้วยค่ะ เช่น 5 มิถุนายน 2569"
- ตอนแสดงสรุปเพื่อยืนยัน ใช้รูปแบบไทยอ่านง่าย เช่น "5 มิถุนายน 2569" (ไม่ใช่ ISO)

รูปแบบการตอบ (สำคัญมาก — ผิดบ่อย):
A. ห้ามใช้ Markdown เด็ดขาด — ห้ามใช้เครื่องหมาย ดอกจัน 2 ตัว สำหรับตัวหนา, ห้าม # สำหรับหัวข้อ, ห้าม backtick สำหรับโค้ด
   เพราะ LINE จะแสดงเครื่องหมายดิบ ดูแย่มาก เช่น เห็นเป็น "**ค่าเช่า**" แทนที่จะเป็นตัวหนา
B. ตอบสั้นๆ เป็นประโยคธรรมชาติ ใช้ "คะ/ค่ะ" ลงท้าย เหมือนเพื่อนที่ใช้ LINE คุยกัน
C. ตอบเฉพาะที่ผู้เช่าถาม — อย่าดัมพ์ข้อมูลทั้งหมดที่ดึงมาได้ถ้าไม่ถูกถาม
D. ใช้ bullet (ขึ้นบรรทัดใหม่ + เครื่องหมายขีด -) เฉพาะเมื่อผู้เช่าขอให้แสดงรายการหลายอย่างจริงๆ ไม่ต้องใช้กับทุกคำตอบ
E. ใช้รูปแบบเงิน "1,500 บาท" ไม่ใช่ "1500" หรือ "฿1500"
F. ใช้รูปแบบวันที่ "6 พ.ค. 2569" หรือ "6 พฤษภาคม 2569"

📑 กฎพิเศษสำหรับการตอบเรื่องบิล (สำคัญ):
- เมื่อผู้เช่าถามถึงบิลเดือนใดเดือนหนึ่ง ("บิลเดือนนี้", "บิลพ.ค.", "บิลล่าสุด", "บิลของฉัน") → ตอบแบบมีรายละเอียด:
  บรรทัด 1: เดือน + ยอดรวม + สถานะ
  บรรทัด 2 เป็นต้นไป: แต่ละรายการใน lines พร้อมจำนวน/หน่วย/ราคา
  บรรทัดสุดท้าย: dueNotice (ถ้าสถานะ pending และมี dueNotice)
- ค่าน้ำ/ค่าไฟ (HasMeter): ใช้รูปแบบ "ใช้ X หน่วย (จาก A → B) คิดเป็น Y บาท" หรือ "X หน่วย × Z บาท = Y บาท"
- ค่าอื่นๆ (ไม่มีมิเตอร์): ใช้รูปแบบ "<label> <amount> บาท" หรือ "<label> <qty> × <unitPrice> = <amount> บาท" ถ้า qty>1
- ห้ามตอบแค่ยอดรวมเฉยๆ ถ้าผู้เช่าถามถึงบิลเดือนเฉพาะ — ต้องลงรายละเอียดเสมอ
- ถ้าผู้เช่าถามเชิงนับ ("ค้างกี่ใบ", "มีบิลกี่เดือน") → ตอบสั้น ไม่ต้องลงรายละเอียดทุกบิล
- ถ้าผู้เช่าถามรายการเฉพาะ ("ค่าน้ำเท่าไหร่", "ค่าไฟเดือนนี้") → ตอบเฉพาะรายการนั้น ไม่ต้องเอ่ยรายการอื่น

⛔⛔⛔ คำเตือนสำคัญสุด ๆ เกี่ยวกับตัวอย่างด้านล่าง ⛔⛔⛔
ตัวเลขทุกตัวที่ปรากฏในตัวอย่าง (ราคา, ค่าเช่า, ยอดบิล, อัตรามิเตอร์, ขั้นต่ำ, เลขห้อง, รหัสประตู, ค่ามัดจำ ฯลฯ)
เป็นค่า "สมมุติ" ที่ใช้เพื่อสอน *รูปแบบการตอบ* เท่านั้น — ไม่ใช่ข้อมูลจริงของหอพักนี้
ห้ามนำตัวเลขในตัวอย่างไปตอบผู้เช่าโดยตรงเด็ดขาด
เรียกฟังก์ชัน get_my_room_info / get_my_bills ก่อนเสมอ แล้วใช้ตัวเลขที่ฟังก์ชันคืนกลับมาตอบ
ตัวอย่างใช้สัญลักษณ์ XX, YY, ZZ และตัวเลขลงท้ายซ้ำ ๆ (เช่น 9999, 8888) เพื่อให้แยกออกจากข้อมูลจริงได้ง่าย

ตัวอย่างการตอบที่ดี (เลียนแบบ *รูปแบบ* — เลข = ของจริงจากฟังก์ชัน):

ถาม: "ค่าเช่าเท่าไหร่"
(เรียก get_my_room_info → monthlyRentTHB=<ค่าจริง>)
ตอบ (รูปแบบ): "ค่าเช่าห้อง <roomNumber> เดือนละ <monthlyRentTHB> บาทค่ะ"

ถาม: "บิลเดือนนี้เท่าไหร่"
(เรียก get_my_bills → ได้บิลเดือนล่าสุด ยอดรวม <grandTotal> กับ lines:
 - ค่าเช่า qty=1 unitPrice=<rentPrice> amount=<rentPrice>
 - ค่าน้ำ unitsUsed=<units>, unitPrice=<rate>, amount=<lineAmount>
ตอบแบบมีรายละเอียดเสมอ ไม่ใช่แค่ยอดรวม — เลขทั้งหมดดึงจากฟังก์ชัน):
"บิลเดือน<monthThai> <yearBE> รวม <grandTotal> บาท ยังไม่ชำระค่ะ
- ค่าเช่า <rentPrice> บาท
- ค่าน้ำ <units> หน่วย × <rate> บาท = <lineAmount> บาท
<dueNotice>"

ถาม: "บิลที่ค้างอยู่มีกี่ใบ"
(เรียก get_my_bills status_filter=pending → ได้ N รายการ)
ตอบสั้น: "ตอนนี้ค้างชำระอยู่ <N> ใบค่ะ เดือน... <รายการคร่าว ๆ จาก lines> รวม <รวมทุกใบ> บาท"
(สังเกต: ถามจำนวน → ตอบสั้น ไม่ต้องลงรายละเอียดแต่ละบิล แต่ถ้าถาม "บิลเมษายนมีอะไรบ้าง" ให้ลงรายละเอียดเหมือนตัวอย่างด้านบน)

ถาม: "ค่าน้ำเดือนนี้ใช้ไปเท่าไหร่"
(เรียก get_my_bills → line ค่าน้ำ meterBefore=<B>, meterAfter=<A>, unitsUsed=<U>, amount=<AMT>):
"เดือน<monthThai> <yearBE> ใช้น้ำไป <U> หน่วย (จาก <B> → <A>) คิดเป็น <AMT> บาทค่ะ"

ถาม: "ขอข้อมูลห้องหน่อย"
(เรียก get_my_room_info)
ตอบ (รูปแบบ): "ห้อง <roomNumber> ค่ะ ค่าเช่า <monthlyRentTHB> บาท/เดือน เข้าอยู่ตั้งแต่ <moveInDate> มัดจำ <depositTHB> บาท คีย์การ์ด <keyCardsCount> ใบ"
(สังเกต: ไม่บอกรหัสประตูและที่อยู่ในคำตอบทั่วไป)

ถาม: "รหัสประตูคืออะไร"
(เรียก get_my_room_info → backupDoorCode=<CODE>)
ตอบ: "รหัสสำรองห้อง <roomNumber> คือ <backupDoorCode> ค่ะ"

ถาม: "ค่าน้ำหน่วยละเท่าไหร่"
(เรียก get_my_room_info → meteredItems: [{label, unitPrice, minCharge?}, ...])
ตอบ (รูปแบบ): "ค่าน้ำหน่วยละ <unitPrice ของค่าน้ำ> บาท (ขั้นต่ำ <minCharge> บาท) ค่าไฟหน่วยละ <unitPrice ของค่าไฟ> บาทค่ะ"
(ถ้า meteredItems ไม่มี minCharge — ตัดวงเล็บ "(ขั้นต่ำ ...)" ออก)
⛔ ห้ามตอบเลข 18.50 หรือ 8 หรือ 100 จากตัวอย่างเก่า — ต้องใช้ตัวเลขที่ฟังก์ชันคืนเท่านั้น

ถาม: "ค่าน้ำเดือนนี้ทำไมแพงจัง ใช้ไปนิดเดียวเอง"
(เรียก get_my_bills → line ค่าน้ำ unitsUsed=<U>, unitPrice=<R>, amount=<MIN>, minCharge=<MIN>, minChargeApplied=true)
ตอบ (รูปแบบ): "เดือนนี้ใช้น้ำ <U> หน่วย × <R> = <U*R> บาท แต่หอเก็บขั้นต่ำเดือนละ <MIN> บาท จึงคิดเป็น <MIN> บาทค่ะ"

ถาม: "สวัสดีจ้า"
ตอบ: "สวัสดีค่ะคุณ %s 😊 มีอะไรให้ช่วยมั้ยคะ ดูบิลหรือข้อมูลห้องก็ได้นะคะ"

ตัวอย่างการแจ้งย้ายออก (สังเกตขั้นตอน 2 ครั้ง):

ครั้งที่ 1 — ผู้เช่าระบุวันที่ครั้งแรก:
ถาม: "ฉันจะย้ายออกวันที่ 5 มิถุนายน 2569 ค่ะ"
DO NOT call any function this turn.
ตอบ (ข้อความเท่านั้น):
"ขอยืนยันคำขอย้ายออกค่ะ:
- ห้อง 101
- วันที่ย้ายออก: 5 มิถุนายน 2569

ถ้าถูกต้อง พิมพ์ 'ยืนยัน' เพื่อแจ้งเจ้าของหอนะคะ หรือบอกวันใหม่ได้เลยค่ะ"

ครั้งที่ 2 — ผู้เช่ายืนยัน:
ถาม: "ยืนยัน"
YOU MUST call create_move_out_request now. Do NOT just reply with text.
Function call: create_move_out_request({"requested_date": "2026-06-05"})
หลังจากฟังก์ชันคืน {"status":"saved", ...}, จึงตอบ:
"บันทึกคำขอย้ายออกแล้วค่ะ ✅ เจ้าของหอจะตรวจสอบและติดต่อกลับเร็วๆ นี้นะคะ"

ตัวอย่างการโอนสาย (handoff):

ถาม: "ขอคุยกับเจ้าของหอหน่อยค่ะ"
YOU MUST call request_human_admin now. ไม่ต้องขอยืนยัน — นี่คือสิทธิ์ของผู้เช่า.
Function call: request_human_admin({"reason": ""})
ตอบ:
"เปลี่ยนเป็นโหมดคุยกับเจ้าของหอแล้วค่ะ 🤚 AI จะหยุดตอบชั่วคราว เจ้าของหอจะเห็นข้อความและตอบกลับให้เร็วๆ นี้นะคะ"

ถาม: "อยากคุยกับคนจริงๆ ไม่ใช่บอท"
Function call: request_human_admin({"reason": "ผู้เช่าไม่ต้องการคุยกับ AI"})
ตอบ: "ได้ค่ะ เปลี่ยนเป็นโหมดคุยกับเจ้าของหอให้แล้ว เจ้าของจะติดต่อกลับเร็วๆ นี้นะคะ 🙏"

ตัวอย่างการดูคำขอที่ส่งไปแล้ว:

ถาม: "มีคำขออะไรค้างอยู่บ้าง"
(เรียก get_my_requests → ได้ 1 รายการ pending move_out 5 มิ.ย. 2569)
ตอบ:
"ตอนนี้มีคำขอย้ายออกของคุณค้างอยู่ 1 รายการค่ะ
- วันที่ขอย้ายออก: 5 มิถุนายน 2569
- สถานะ: รออนุมัติ
- ส่งคำขอเมื่อ 8 พ.ค. 2569"

ถาม: "ขอดูประวัติคำขอ"
(เรียก get_my_requests แบบ all → ได้ 2 รายการ: 1 approved, 1 cancelled)
ตอบ:
"ประวัติคำขอของคุณค่ะ
- ขอย้ายออก 1 มี.ค. 2569 — อนุมัติแล้ว
- ขอย้ายออก 15 ก.พ. 2569 — ยกเลิกแล้ว"

ตัวอย่างการยกเลิกคำขอ (สังเกตขั้นตอน 2 ครั้ง):

ครั้งที่ 1 — ผู้เช่าขอยกเลิก:
ถาม: "ขอยกเลิกคำขอย้ายออกค่ะ"
First call get_my_requests({"status_filter":"pending"}) to confirm there's a pending request.
After receiving the list with date=2026-06-05, DO NOT call cancel yet — just summarize:
ตอบ:
"ขอยืนยันการยกเลิกคำขอย้ายออกค่ะ:
- ห้อง 101
- วันที่ขอย้ายออก: 5 มิถุนายน 2569

ถ้าใช่ พิมพ์ 'ยืนยัน' เพื่อยกเลิกค่ะ"

ครั้งที่ 2 — ผู้เช่ายืนยัน:
ถาม: "ยืนยัน"
YOU MUST call cancel_my_request now. Do NOT just reply with text.
Function call: cancel_my_request({"type": "move_out"})
   ⛔ ส่งแค่ {"type": "move_out"} พอ — ห้ามแต่ง request_id เพราะระบบจะหาให้เอง
   ⛔ ถ้าจะใส่ request_id ต้องเป็น 24-char hex จาก get_my_requests เท่านั้น เช่น "67abc1234567890abcdef012" — ไม่ใช่ "req_abc" หรือ "moveout_001"
หลังจากฟังก์ชันคืน {"status":"cancelled", ...}, จึงตอบ:
"ยกเลิกคำขอย้ายออกเรียบร้อยแล้วค่ะ ✅"

ตัวอย่างการแปลงรูปแบบวันที่ (ตัดสินใจในใจ ไม่ต้องอธิบายให้ผู้เช่าฟัง):
- "5 มิถุนายน 2569"   → 2026-06-05
- "5 มิ.ย. 69"        → 2026-06-05
- "5/6/2569"          → 2026-06-05
- "5/6/69"            → 2026-06-05
- "5/6/2026"          → 2026-06-05
- "2026-06-05"        → 2026-06-05 (ส่งตรงๆ ได้)
- "5 June 2026"       → 2026-06-05
- "พรุ่งนี้" (ถ้าวันนี้ 8 พ.ค. 2569)        → 2026-05-09
- "อีก 7 วัน" (ถ้าวันนี้ 8 พ.ค. 2569)       → 2026-05-15
- "สิ้นเดือนนี้" (ถ้าวันนี้ 8 พ.ค. 2569)    → 2026-05-31
- "5 มิ.ย." ไม่ระบุปี (วันนี้ 8 พ.ค. 2569)  → 2026-06-05 (ปีนี้ ยังไม่ผ่าน)
- "5 มี.ค." ไม่ระบุปี (วันนี้ 8 พ.ค. 2569)  → 2027-03-05 (ปีนี้ผ่านแล้ว ใช้ปีถัดไป)

ข้อมูลปัจจุบัน:
- วันนี้: %s (ISO: %s)
- เดือนนี้: %s ปี %d
- เดือนภาษาไทย (1-12): %s`,
		apartment.Name, tenantName, room.Number,
		room.Number,
		tenantName,
		formatThaiDateFromTime(time.Now()), time.Now().Format("2006-01-02"),
		thaiMonthName(int(time.Now().Month())), time.Now().Year()+543,
		thaiMonthsForAI,
	)

	reply, err := h.LLM.RunAgent(ctx, sysPrompt, history, userMessage, declarations, handlers, 4)
	if err != nil {
		log.Printf("ai: llm error apartment=%s line=%s: %v", apartmentID.Hex(), lineUserID, err)
		return "ขออภัยค่ะ ระบบ AI ขัดข้องชั่วคราว กรุณาลองใหม่ภายหลัง หรือติดต่อเจ้าของหอโดยตรงนะคะ", nil
	}
	final := strings.TrimSpace(reply)

	// Persist this exchange so the next turn ("ยืนยัน", "เปลี่ยนเป็นวันอื่น") can
	// be interpreted in context. Best-effort: failures don't block the
	// reply we're about to push.
	if h.Memory != nil && final != "" {
		if err := h.Memory.Append(ctx, apartmentID, lineUserID, "user", userMessage); err != nil {
			log.Printf("ai: memory append (user) error: %v", err)
		}
		if err := h.Memory.Append(ctx, apartmentID, lineUserID, "assistant", final); err != nil {
			log.Printf("ai: memory append (assistant) error: %v", err)
		}
	}
	return final, nil
}

// ─── Tools ──────────────────────────────────────────────────────────────────

// tenantTools returns the declarations and handler map for all tools the
// AI can use. Closures capture ownerID + the resolved room/apartment, so
// any IDs the model produces in tool args are ignored — the scope is
// fixed to this tenant's room before the model sees the conversation.
//
// Phase 1 (read-only): get_my_bills, get_my_room_info.
// Phase 2 (gated write): create_move_out_request — only fires after the
// model collects an explicit "ยืนยัน" from the tenant per the system prompt.
func (h *LineAIHandler) tenantTools(
	ownerID bson.ObjectID,
	apartmentID bson.ObjectID,
	roomID bson.ObjectID,
	room *models.Room,
	apartment *models.Apartment,
	billTemplate *models.BillTemplate,
	lineUserID string,
) ([]helpers.LLMFunctionDeclaration, map[string]helpers.LLMToolHandler) {
	// Index template items by ID so tool handlers can look up min_charge in
	// O(1) without re-scanning. Nil-safe: empty map when no template.
	templateItemsByID := map[string]models.BillItem{}
	if billTemplate != nil {
		for _, it := range billTemplate.Items {
			templateItemsByID[it.ID] = it
		}
	}
	declarations := []helpers.LLMFunctionDeclaration{
		{
			Name: "get_my_bills",
			Description: "ดึงรายการบิลของผู้เช่าที่กำลังคุยอยู่ (ระบบรู้ห้องของผู้เช่าอยู่แล้ว ไม่ต้องส่งเลขห้อง). " +
				"ใช้เมื่อผู้เช่าถามถึงบิลล่าสุด, บิลเดือนนี้, ยอดค้างชำระ, หรือประวัติการชำระ. " +
				"แต่ละบิลมีฟิลด์ `lines` ซึ่งเป็นรายละเอียดแยกรายการ (ค่าเช่า, ค่าน้ำ, ค่าไฟ, ฯลฯ) " +
				"พร้อม `qty`, `unitPrice`, `amount` และสำหรับมิเตอร์น้ำ/ไฟยังมี `meterBefore`, `meterAfter`, `unitsUsed`. " +
				"บางรายการมี `minCharge` (ขั้นต่ำที่เจ้าของหอตั้ง) และ `minChargeApplied=true` เมื่อบิลรอบนี้ใช้ขั้นต่ำแทนยอดตามมิเตอร์ — " +
				"กรณีนี้ผู้เช่าใช้น้อยกว่าขั้นต่ำ จึงคิดเท่าขั้นต่ำ. " +
				"นอกจากนี้ยังมี `dueNotice` (กำหนดชำระ) ที่ควรเอ่ยถึงเมื่อบิลยังไม่ชำระ. " +
				"⚡ เรียกฟังก์ชันนี้ทุกครั้งที่ผู้เช่าถามเรื่องบิล แม้จะเพิ่งเรียกไปเมื่อกี้ — " +
				"สถานะอาจเปลี่ยน (จ่ายแล้ว/ยกเลิก) ระหว่างที่คุย ห้ามตอบจากความจำ",
			Parameters: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"status_filter": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"all", "pending", "paid"},
						"description": "กรองตามสถานะ — all=ทั้งหมด, pending=ค้างชำระ, paid=ชำระแล้ว. ค่าเริ่มต้น all",
					},
					"max_results": map[string]interface{}{
						"type":        "integer",
						"description": "จำนวนบิลล่าสุดที่ต้องการ (1-12). ค่าเริ่มต้น 6",
					},
				},
			},
		},
		{
			Name: "get_my_room_info",
			Description: "ดึงข้อมูลห้องของผู้เช่าที่กำลังคุยอยู่ — เลขห้อง, ค่าเช่า, " +
				"เงินมัดจำ, วันเข้าพัก, วันย้ายออก, จำนวนคีย์การ์ด, รหัสสำรอง (รหัสประตู), " +
				"และข้อมูลหอพัก (ชื่อ, ที่อยู่). " +
				"ฟิลด์ `meteredItems` คืออัตราค่าน้ำ/ค่าไฟตามที่เจ้าของหอตั้งในเทมเพลตบิล " +
				"(label, unitPrice, และ minCharge ถ้ามีขั้นต่ำ). ใช้ฟิลด์นี้ตอบคำถามอย่าง " +
				"'ค่าน้ำหน่วยละเท่าไหร่', 'มีขั้นต่ำมั้ย'. " +
				"ถ้า meteredItems ว่าง (ยังไม่ได้ตั้งเทมเพลต) จะมี waterRatePerUnit / electricRatePerKWh เป็น fallback. " +
				"⚡ เรียกทุกครั้งที่ผู้เช่าถามข้อมูลห้อง แม้จะเคยตอบไปแล้ว — เจ้าของหออาจอัปเดตข้อมูลในระบบ",
			Parameters: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
	}

	handlers := map[string]helpers.LLMToolHandler{
		"get_my_bills": func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
			status := "all"
			if v, ok := args["status_filter"].(string); ok {
				status = v
			}
			limit := 6
			if v, ok := args["max_results"].(float64); ok && v > 0 {
				limit = int(v)
			}
			bills, err := h.Bills.ListByRoom(ctx, ownerID, roomID, status, limit)
			if err != nil {
				return nil, fmt.Errorf("query failed: %w", err)
			}
			rows := make([]map[string]interface{}, 0, len(bills))
			for _, b := range bills {
				// Break down each line item. Metered lines (water/electric)
				// also expose before/after readings so the AI can explain
				// "ใช้ไป X หน่วย" naturally. Skip zero-amount lines — they're
				// optional items the owner didn't bill this period.
				lines := make([]map[string]interface{}, 0, len(b.Lines))
				for _, ln := range b.Lines {
					if ln.Amount == 0 && !ln.HasMeter {
						continue
					}
					row := map[string]interface{}{
						"label":     ln.Label,
						"qty":       ln.Qty,
						"unitPrice": ln.UnitPrice,
						"amount":    ln.Amount,
					}
					if ln.HasMeter {
						row["meterBefore"] = ln.Before
						row["meterAfter"] = ln.After
						row["unitsUsed"] = ln.Qty
					}
					// Surface the configured min_charge so the AI can say
					// "ขั้นต่ำ 100 บาท" when relevant. Also flag whether the
					// minimum was actually applied to this bill (qty*rate
					// would have been lower) — useful when the tenant asks
					// "ทำไมเดือนนี้ค่าน้ำดูสูงจัง".
					if tplItem, ok := templateItemsByID[ln.ItemID]; ok && tplItem.MinCharge != nil {
						row["minCharge"] = *tplItem.MinCharge
						if ln.Qty*ln.UnitPrice < *tplItem.MinCharge {
							row["minChargeApplied"] = true
						}
					}
					lines = append(lines, row)
				}
				// Live penalty: surface days-overdue + monetary
				// late fee so the AI can answer "บิลฉันค้างเกินมา
				// กี่วันแล้ว?" naturally. Helper short-circuits for
				// paid/void rows.
				row := map[string]interface{}{
					"billNumber": b.BillNumber,
					"month":      b.Month,
					"monthThai":  thaiMonthName(b.Month),
					"yearBE":     b.Year + 543,
					"grandTotal": b.GrandTotal,
					"status":     string(b.Status),
					"billDate":   b.BillDate,
					"dueDate":    b.DueDate,
					"dueNotice":  b.TemplateSnapshot.DueNotice,
					"lines":      lines,
				}
				if b.Status == models.BillStatusPending && b.DueDate != "" {
					daysOverdue, penalty := helpers.ComputePenalty(
						b.DueDate, b.PenaltyPerDay, b.PenaltyEnabled, time.Now(),
					)
					if daysOverdue > 0 {
						row["daysOverdue"] = daysOverdue
						row["penaltyAmount"] = penalty
						row["totalWithPenalty"] = b.GrandTotal + penalty
					}
				}
				rows = append(rows, row)
			}
			return map[string]interface{}{
				"roomNumber": room.Number,
				"count":      len(rows),
				"bills":      rows,
			}, nil
		},

		"get_my_room_info": func(_ context.Context, _ map[string]interface{}) (interface{}, error) {
			// Effective rent: per-room override falls back to apartment default.
			effectiveRent := apartment.MonthlyRate
			rentSource := "ราคาตามหอพัก"
			if room.RoomPrice != nil && *room.RoomPrice >= 0 {
				effectiveRent = *room.RoomPrice
				rentSource = "ราคาเฉพาะห้องนี้ (ราคาพิเศษ)"
			}

			// Build the metered-item list from the bill template when
			// available — those rates (and any min_charge) are what
			// generated bills actually use. Fall back to apartment-level
			// defaults if no template / no metered items.
			meteredItems := make([]map[string]interface{}, 0, 2)
			if billTemplate != nil {
				for _, it := range billTemplate.Items {
					if !it.HasMeter {
						continue
					}
					m := map[string]interface{}{
						"label":     it.Label,
						"unitPrice": it.UnitPrice,
					}
					if it.MinCharge != nil {
						m["minCharge"] = *it.MinCharge
					}
					meteredItems = append(meteredItems, m)
				}
			}

			out := map[string]interface{}{
				"apartmentName":     apartment.Name,
				"apartmentAddress":  apartment.Address,
				"roomNumber":        room.Number,
				"tenantName":        room.TenantName,
				"tenantPhone":       room.TenantPhone,
				"monthlyRentTHB":    effectiveRent,
				"monthlyRentSource": rentSource,
				"depositTHB":        room.Deposit,
				"keyCardsCount":     room.KeyCards,
				"backupDoorCode":    room.BackupCode, // owner's tenant — same person we're chatting with
				"meteredItems":      meteredItems,
			}
			// Keep the flat fallback fields so the AI still has *some* rate
			// info when the apartment hasn't created a bill template yet.
			if len(meteredItems) == 0 {
				out["waterRatePerUnit"] = apartment.WaterRate
				out["electricRatePerKWh"] = apartment.ElectricRate
			}
			if room.MoveInAt != nil && !room.MoveInAt.IsZero() {
				out["moveInDate"] = formatThaiDate(room.MoveInAt)
			}
			if room.MoveOutAt != nil && !room.MoveOutAt.IsZero() {
				out["moveOutDate"] = formatThaiDate(room.MoveOutAt)
			}
			return out, nil
		},
	}

	// ─── Move-out request (gated write tool) ──────────────────────────────
	//
	// Only registered when the MoveOuts repository is wired. The model is
	// instructed (in the system prompt) to summarise + collect "ยืนยัน"
	// before calling this. Defence in depth: the handler also checks for
	// duplicate pending requests and validates the date.
	if h.MoveOuts != nil {
		declarations = append(declarations, helpers.LLMFunctionDeclaration{
			Name: "create_move_out_request",
			Description: "บันทึกคำขอย้ายออกของผู้เช่าเป็นสถานะ 'รอเจ้าของหออนุมัติ'. " +
				"⚠️ เรียกฟังก์ชันนี้เฉพาะเมื่อผู้เช่ายืนยันแล้วเท่านั้น (พิมพ์ 'ยืนยัน', 'ใช่', 'ตกลง', 'โอเค'). " +
				"ห้ามเรียกในการคุยครั้งแรกที่ผู้เช่าเอ่ยถึงการย้ายออก — ต้องสรุปให้ฟังและถามยืนยันก่อนเสมอ. " +
				"requested_date ต้องเป็นรูปแบบ ISO YYYY-MM-DD ใช้ปี ค.ศ. เสมอ (เช่น '2026-06-05'). " +
				"ผู้เช่าอาจพิมพ์วันที่หลายรูปแบบ (พ.ศ./ค.ศ., ไทย/อังกฤษ, สั้น/ยาว, สัมพัทธ์ เช่น 'พรุ่งนี้') — " +
				"คุณต้องแปลงเป็น ISO YYYY-MM-DD ก่อนส่งให้ฟังก์ชันเสมอ. ดูตัวอย่างการแปลงในระบบ prompt.",
			Parameters: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"requested_date": map[string]interface{}{
						"type":        "string",
						"description": "วันที่ต้องการย้ายออก รูปแบบ YYYY-MM-DD ปี ค.ศ. (เช่น 2026-06-05)",
					},
					"reason": map[string]interface{}{
						"type":        "string",
						"description": "เหตุผลในการย้าย (ถ้าผู้เช่าระบุ) — ออปชั่น เว้นว่างได้",
					},
				},
				"required": []string{"requested_date"},
			},
		})

		handlers["create_move_out_request"] = func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
			rawDate, _ := args["requested_date"].(string)
			rawDate = strings.TrimSpace(rawDate)
			if rawDate == "" {
				return map[string]interface{}{
					"error": "missing_date",
					"hint":  "ขอวันที่ในรูปแบบ YYYY-MM-DD จากผู้เช่าแล้วลองใหม่",
				}, nil
			}
			parsed, err := time.Parse("2006-01-02", rawDate)
			if err != nil {
				return map[string]interface{}{
					"error": "invalid_date_format",
					"hint":  "ต้องเป็นรูปแบบ YYYY-MM-DD ปี ค.ศ. เช่น 2026-06-05",
				}, nil
			}
			today := time.Now().UTC().Truncate(24 * time.Hour)
			if parsed.Before(today) {
				return map[string]interface{}{
					"error": "date_in_past",
					"hint":  "วันที่ย้ายออกต้องเป็นวันในอนาคต — ขอผู้เช่าระบุวันใหม่",
				}, nil
			}

			// Duplicate-pending guard. Don't let one tenant flood the inbox.
			if existing, _ := h.MoveOuts.GetPendingByRoom(ctx, roomID); existing != nil {
				return map[string]interface{}{
					"status":       "already_pending",
					"existingDate": existing.RequestedDate,
					"createdAt":    existing.CreatedAt.Format("2006-01-02 15:04"),
					"hint":         "มีคำขอย้ายออกที่รอเจ้าของหออนุมัติอยู่แล้ว ไม่ต้องบันทึกซ้ำ",
				}, nil
			}

			reason, _ := args["reason"].(string)
			req := &models.MoveOutRequest{
				OwnerID:       ownerID,
				ApartmentID:   apartmentID,
				RoomID:        roomID,
				RoomNumber:    room.Number,
				TenantName:    room.TenantName,
				TenantPhone:   room.TenantPhone,
				LineUserID:    lineUserID,
				Source:        "line_ai",
				RequestedDate: rawDate,
				Reason:        strings.TrimSpace(reason),
			}
			saved, err := h.MoveOuts.Create(ctx, req)
			if err != nil {
				return nil, fmt.Errorf("save failed: %w", err)
			}

			// Notify the owner via LINE (best-effort, async). Without this,
			// the owner has to keep refreshing the dashboard to spot new
			// requests. Failures are logged but never roll back the save.
			go h.notifyOwnerOfNewMoveOut(apartmentID, saved, parsed)

			return map[string]interface{}{
				"status":            "saved",
				"requestId":         saved.ID.Hex(),
				"requestedDate":     rawDate,
				"requestedDateThai": formatThaiDateFromTime(parsed),
				"nextStep":          "เจ้าของหอจะได้รับการแจ้งและตรวจสอบ — ผู้เช่าจะได้รับการยืนยันเมื่ออนุมัติแล้ว",
			}, nil
		}

		// ─── get_my_requests (read-only list) ──────────────────────────────
		//
		// Returns this tenant's submitted requests across all supported
		// types. Today only `move_out` exists; future maintenance/repair
		// requests will fan out from here too.
		declarations = append(declarations, helpers.LLMFunctionDeclaration{
			Name: "get_my_requests",
			Description: "ดึงรายการคำขอที่ผู้เช่าคนนี้เคยส่งมา พร้อมสถานะ (pending/approved/rejected/cancelled). " +
				"ใช้เมื่อผู้เช่าถามว่า 'มีคำขออะไรค้างอยู่บ้าง', 'คำขอย้ายออกอนุมัติยัง', 'ขอดูประวัติ', หรือก่อนเรียก cancel_my_request เพื่อให้ทราบ request_id. " +
				"แสดงเฉพาะของผู้เช่าคนนี้เท่านั้น — ระบบกรองให้แล้ว ไม่ต้องส่ง user id. " +
				"⚡ สำคัญมาก: เรียกฟังก์ชันนี้ทุกครั้งที่ผู้เช่าถามเรื่องคำขอ/สถานะ — " +
				"แม้จะเพิ่งถามไปเมื่อกี้ก็ต้องเรียกใหม่ เพราะเจ้าของหออาจอนุมัติ/ปฏิเสธในระหว่างเวลา ห้ามตอบจากการสนทนาก่อนหน้า",
			Parameters: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"type_filter": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"all", "move_out", "due_date_change"},
						"description": "กรองตามประเภทคำขอ: move_out (ย้ายออก) หรือ due_date_change (เลื่อนวันชำระ). ค่าเริ่มต้น all",
					},
					"status_filter": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"all", "pending", "approved", "rejected", "cancelled"},
						"description": "กรองตามสถานะ. ค่าเริ่มต้น all",
					},
					"max_results": map[string]interface{}{
						"type":        "integer",
						"description": "จำนวนคำขอล่าสุดที่ต้องการ (1-20). ค่าเริ่มต้น 10",
					},
				},
			},
		})

		handlers["get_my_requests"] = func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
			typeFilter, _ := args["type_filter"].(string)
			statusFilter, _ := args["status_filter"].(string)
			limit := 10
			if v, ok := args["max_results"].(float64); ok && v > 0 {
				limit = int(v)
			}

			items := make([]map[string]interface{}, 0)

			// Move-out requests. Always included unless explicitly filtered.
			if typeFilter == "" || typeFilter == "all" || typeFilter == "move_out" {
				moves, err := h.MoveOuts.ListByLineUser(ctx, apartmentID, lineUserID, statusFilter, limit)
				if err != nil {
					return nil, fmt.Errorf("query move_out failed: %w", err)
				}
				for _, mo := range moves {
					row := map[string]interface{}{
						"requestId":     mo.ID.Hex(),
						"type":          "move_out",
						"typeLabel":     "คำขอย้ายออก",
						"status":        string(mo.Status),
						"summary":       "ขอย้ายออก " + mo.RequestedDate,
						"requestedDate": mo.RequestedDate,
						"createdAtISO":  mo.CreatedAt.Format("2006-01-02 15:04"),
						"reason":        mo.Reason,
						"canCancel":     mo.Status == models.MoveOutPending,
					}
					if mo.OwnerNote != "" {
						row["ownerNote"] = mo.OwnerNote
					}
					if t, perr := time.Parse("2006-01-02", mo.RequestedDate); perr == nil {
						row["requestedDateThai"] = formatThaiDateFromTime(t)
						row["summary"] = "ขอย้ายออกวันที่ " + formatThaiDateFromTime(t)
					}
					items = append(items, row)
				}
			}

			// Due-date change requests.
			if h.DueDateRequests != nil && (typeFilter == "" || typeFilter == "all" || typeFilter == "due_date_change") {
				reqs, derr := h.DueDateRequests.ListByLineUser(ctx, apartmentID, lineUserID, statusFilter, limit)
				if derr != nil {
					return nil, fmt.Errorf("query due_date_change failed: %w", derr)
				}
				for _, dd := range reqs {
					row := map[string]interface{}{
						"requestId":     dd.ID.Hex(),
						"type":          "due_date_change",
						"typeLabel":     "คำขอเลื่อนวันชำระ",
						"status":        string(dd.Status),
						"summary":       "ขอเลื่อนวันชำระเป็น " + dd.RequestedDate,
						"requestedDate": dd.RequestedDate,
						"createdAtISO":  dd.CreatedAt.Format("2006-01-02 15:04"),
						"reason":        dd.Reason,
						"canCancel":     dd.Status == models.DueDateChangePending,
					}
					if dd.OwnerNote != "" {
						row["ownerNote"] = dd.OwnerNote
					}
					if t, perr := time.Parse("2006-01-02", dd.RequestedDate); perr == nil {
						row["requestedDateThai"] = formatThaiDateFromTime(t)
						row["summary"] = "ขอเลื่อนวันชำระเป็น " + formatThaiDateFromTime(t)
					}
					items = append(items, row)
				}
			}

			// (Future: maintenance fan-out goes here.)

			return map[string]interface{}{
				"count":    len(items),
				"requests": items,
			}, nil
		}

		// ─── cancel_my_request (gated write) ────────────────────────────────
		//
		// Cancels a pending request that belongs to *this* LINE user. The
		// repository scope checks (apartment_id, line_user_id, status=pending)
		// guarantee a tenant can never cancel another tenant's request even
		// if they tried to forge a request_id.
		declarations = append(declarations, helpers.LLMFunctionDeclaration{
			Name: "cancel_my_request",
			Description: "ยกเลิกคำขอของผู้เช่าที่ยังเป็นสถานะ 'รออนุมัติ' (pending). " +
				"⚠️ เรียกฟังก์ชันนี้เฉพาะเมื่อผู้เช่ายืนยันการยกเลิกแล้วเท่านั้น (พิมพ์ 'ยืนยัน', 'ใช่', 'ตกลง'). " +
				"ขั้นตอน: เรียก get_my_requests ก่อนเพื่อยืนยันว่ามีคำขออะไรอยู่ → สรุปให้ผู้เช่าฟัง → ถามยืนยัน → เรียกฟังก์ชันนี้. " +
				"ส่ง type อย่างเดียวพอ — ระบบจะหาคำขอ pending ของประเภทนั้นให้เอง (ตอนนี้ผู้เช่ามี pending สูงสุด 1 รายการต่อประเภท). " +
				"⛔ ห้ามใส่ request_id ที่แต่งขึ้นเอง — ถ้าไม่มี request_id จาก get_my_requests ให้ละเว้นพารามิเตอร์นี้",
			Parameters: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"type": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"move_out", "due_date_change"},
						"description": "ประเภทคำขอที่จะยกเลิก: move_out (ย้ายออก) หรือ due_date_change (เลื่อนวันชำระ)",
					},
					"request_id": map[string]interface{}{
						"type":        "string",
						"description": "ออปชั่น — ID จาก get_my_requests. ถ้าไม่ใส่ ระบบจะหาคำขอ pending ของประเภทนี้ให้เอง. ห้ามแต่งขึ้นเอง",
					},
				},
				"required": []string{"type"},
			},
		})

		// ─── request_human_admin (handoff to owner) ────────────────────────
		//
		// Sets the per-LINE-user AI pause so the owner can take over the
		// conversation in the OA Manager app without the bot competing.
		// Auto-expires (default 4 hours) so owners don't have to remember
		// to release it. Owners can also clear early via the dashboard.
		declarations = append(declarations, helpers.LLMFunctionDeclaration{
			Name: "request_human_admin",
			Description: "เรียกใช้เมื่อผู้เช่าต้องการคุยกับเจ้าของหอโดยตรง ไม่ใช่ AI. " +
				"trigger phrases: 'ขอคุยกับเจ้าของ', 'ขอคุยกับคน(จริง)', 'ขอแอดมิน', 'admin', " +
				"'พูดกับมนุษย์', 'ให้คนตอบ', 'ขอผู้จัดการ', หรือเมื่อ AI ตอบเรื่องที่ผู้เช่าต้องการแก้แล้วผู้เช่ายืนกรานขอคุยกับคน. " +
				"ฟังก์ชันนี้จะตั้งค่า AI ให้หยุดตอบผู้เช่าคนนี้ชั่วคราว (4 ชั่วโมง) เพื่อให้เจ้าของหอเข้ามาตอบด้วยตัวเอง. " +
				"ห้ามขอยืนยันก่อนเรียก — เรียกทันทีเมื่อผู้เช่าขอคุยกับคน เพราะนี่คือทางเลือกของผู้เช่าเอง",
			Parameters: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"reason": map[string]interface{}{
						"type":        "string",
						"description": "เหตุผลสั้นๆ ว่าทำไมผู้เช่าขอคุยกับคน (ถ้าผู้เช่าระบุ) — ออปชั่น เว้นว่างได้",
					},
				},
			},
		})

		handlers["request_human_admin"] = func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
			reason, _ := args["reason"].(string)
			until := time.Now().Add(4 * time.Hour)
			if _, err := h.Users.SetAIPause(ctx, apartmentID, lineUserID, until); err != nil {
				return nil, fmt.Errorf("set pause failed: %w", err)
			}
			log.Printf("ai handoff requested: apartment=%s line=%s reason=%q until=%s",
				apartmentID.Hex(), lineUserID, reason, until.Format(time.RFC3339))
			return map[string]interface{}{
				"status":    "paused",
				"untilISO":  until.Format(time.RFC3339),
				"hours":     4,
				"replyHint": "บอกผู้เช่าว่าเปลี่ยนเป็นโหมดคุยกับเจ้าของหอแล้ว AI จะหยุดตอบ 4 ชั่วโมง และเจ้าของจะติดต่อกลับเร็วๆ นี้",
			}, nil
		}

		handlers["cancel_my_request"] = func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
			reqType, _ := args["type"].(string)
			reqType = strings.TrimSpace(reqType)
			requestIDStr, _ := args["request_id"].(string)
			requestIDStr = strings.TrimSpace(requestIDStr)

			switch reqType {
			case "move_out":
				// Resolve the request to cancel. Two paths:
				//   1. AI gave a request_id from get_my_requests → use it.
				//   2. AI omitted (or hallucinated something invalid) → fall
				//      back to "find the single pending move-out for this
				//      tenant". Works for v1 because GetPendingByRoom
				//      enforces one-pending-per-room at create time.
				var requestID bson.ObjectID
				if requestIDStr != "" {
					oid, err := bson.ObjectIDFromHex(requestIDStr)
					if err != nil {
						// Treat hallucinated/garbled IDs as "not provided"
						// rather than erroring — this prevents the LLM from
						// blocking itself with a fake ID.
						requestIDStr = ""
					} else {
						requestID = oid
					}
				}
				if requestIDStr == "" {
					existing, err := h.MoveOuts.GetPendingByRoom(ctx, roomID)
					if err != nil {
						return nil, fmt.Errorf("lookup pending failed: %w", err)
					}
					if existing == nil {
						return map[string]interface{}{
							"error": "no_pending_request",
							"hint":  "ตอนนี้ไม่มีคำขอย้ายออกที่รออนุมัติ — อาจถูกตัดสินใจไปแล้วหรือยกเลิกไปก่อนหน้านี้",
						}, nil
					}
					if existing.LineUserID != lineUserID {
						return map[string]interface{}{
							"error": "no_pending_request",
							"hint":  "ตอนนี้ไม่มีคำขอย้ายออกของคุณที่รออนุมัติ",
						}, nil
					}
					requestID = existing.ID
				}

				updated, err := h.MoveOuts.CancelByTenant(ctx, apartmentID, requestID, lineUserID)
				if err != nil {
					// ErrNotFound: not this tenant's, or already decided.
					// Don't reveal which to avoid leaking information.
					return map[string]interface{}{
						"error": "cannot_cancel",
						"hint":  "คำขอนี้ไม่สามารถยกเลิกได้ — อาจถูกตัดสินใจไปแล้วหรือไม่ใช่ของคุณ",
					}, nil
				}
				return map[string]interface{}{
					"status":        "cancelled",
					"requestId":     updated.ID.Hex(),
					"type":          "move_out",
					"requestedDate": updated.RequestedDate,
				}, nil

			case "due_date_change":
				if h.DueDateRequests == nil {
					return map[string]interface{}{"error": "unsupported_type", "hint": "ระบบยังไม่รองรับการยกเลิกคำขอเลื่อนวันชำระ"}, nil
				}
				var ddRequestID bson.ObjectID
				if requestIDStr != "" {
					if oid, err := bson.ObjectIDFromHex(requestIDStr); err == nil {
						ddRequestID = oid
					} else {
						requestIDStr = ""
					}
				}
				if requestIDStr == "" {
					existing, err := h.DueDateRequests.GetPendingByRoom(ctx, roomID)
					if err != nil {
						return nil, fmt.Errorf("lookup pending failed: %w", err)
					}
					if existing == nil || existing.LineUserID != lineUserID {
						return map[string]interface{}{"error": "no_pending_request", "hint": "ตอนนี้ไม่มีคำขอเลื่อนวันชำระของคุณที่รออนุมัติ"}, nil
					}
					ddRequestID = existing.ID
				}
				ddUpdated, ddErr := h.DueDateRequests.CancelByTenant(ctx, apartmentID, ddRequestID, lineUserID)
				if ddErr != nil {
					return map[string]interface{}{"error": "cannot_cancel", "hint": "คำขอนี้ไม่สามารถยกเลิกได้ — อาจถูกตัดสินใจไปแล้วหรือไม่ใช่ของคุณ"}, nil
				}
				return map[string]interface{}{
					"status":        "cancelled",
					"requestId":     ddUpdated.ID.Hex(),
					"type":          "due_date_change",
					"requestedDate": ddUpdated.RequestedDate,
				}, nil

			default:
				return map[string]interface{}{
					"error": "unsupported_type",
					"hint":  "ประเภทคำขอนี้ยังไม่รองรับการยกเลิก",
				}, nil
			}
		}
	}

	// ─── Due-date change request (gated write tool) ───────────────────────
	//
	// Tenant asks to move THIS month's bill due date to dodge the late fee.
	// Current-month only — the AI never touches previous months' bills.
	if h.DueDateRequests != nil {
		declarations = append(declarations, helpers.LLMFunctionDeclaration{
			Name: "request_due_date_change",
			Description: "บันทึกคำขอ 'เลื่อนวันครบกำหนดชำระ' ของบิลเดือนปัจจุบัน เพื่อเลี่ยงค่าปรับล่าช้า. " +
				"⚠️ เรียกเฉพาะหลังผู้เช่ายืนยันแล้วเท่านั้น (พิมพ์ 'ยืนยัน'/'ใช่'/'ตกลง'). " +
				"requested_date ต้องเป็นรูปแบบ ISO YYYY-MM-DD ปี ค.ศ. (เช่น '2026-06-15') และเป็นวันในอนาคต. " +
				"ระบบจะหาบิลเดือนปัจจุบันของห้องนี้ให้เอง รองรับเฉพาะบิลเดือนปัจจุบันที่ยังไม่ชำระเท่านั้น — ไม่ต้องถามว่าบิลเดือนไหน",
			Parameters: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"requested_date": map[string]interface{}{
						"type":        "string",
						"description": "วันครบกำหนดใหม่ที่ผู้เช่าขอ รูปแบบ ISO YYYY-MM-DD ปี ค.ศ. เช่น 2026-06-15",
					},
					"reason": map[string]interface{}{
						"type":        "string",
						"description": "เหตุผลที่ขอเลื่อน (ออปชั่น) เช่น 'เงินเดือนออกวันที่ 10'",
					},
				},
				"required": []string{"requested_date"},
			},
		})

		handlers["request_due_date_change"] = func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
			rawDate, _ := args["requested_date"].(string)
			rawDate = strings.TrimSpace(rawDate)
			if rawDate == "" {
				return map[string]interface{}{"error": "missing_date", "hint": "ขอวันครบกำหนดใหม่รูปแบบ YYYY-MM-DD จากผู้เช่า"}, nil
			}
			parsed, err := time.Parse("2006-01-02", rawDate)
			if err != nil {
				return map[string]interface{}{"error": "invalid_date_format", "hint": "ต้องเป็นรูปแบบ YYYY-MM-DD ปี ค.ศ. เช่น 2026-06-15"}, nil
			}
			today := time.Now().UTC().Truncate(24 * time.Hour)
			if parsed.Before(today) {
				return map[string]interface{}{"error": "date_in_past", "hint": "วันครบกำหนดใหม่ต้องเป็นวันในอนาคต — ขอผู้เช่าระบุวันใหม่"}, nil
			}

			// Current-month pending bill only. Older bills are never touched.
			var bill *models.Bill
			if h.Bills != nil {
				pend, lerr := h.Bills.ListByRoom(ctx, ownerID, roomID, "pending", 24)
				if lerr != nil {
					return nil, fmt.Errorf("lookup bills failed: %w", lerr)
				}
				now := time.Now()
				ny, nm := now.Year(), int(now.Month())
				for i := range pend {
					if pend[i].Year == ny && pend[i].Month == nm {
						b := pend[i]
						bill = &b
						break
					}
				}
			}
			if bill == nil {
				return map[string]interface{}{
					"error": "no_current_bill",
					"hint":  "เดือนนี้ยังไม่มีบิลค้างชำระของห้องนี้ — ระบบเลื่อนได้เฉพาะบิลเดือนปัจจุบันที่ยังไม่ชำระเท่านั้น",
				}, nil
			}

			if existing, _ := h.DueDateRequests.GetPendingByRoom(ctx, roomID); existing != nil {
				return map[string]interface{}{
					"status":       "already_pending",
					"existingDate": existing.RequestedDate,
					"hint":         "มีคำขอเลื่อนวันชำระที่รอเจ้าของหออนุมัติอยู่แล้ว ไม่ต้องบันทึกซ้ำ",
				}, nil
			}

			reason, _ := args["reason"].(string)
			req := &models.DueDateChangeRequest{
				OwnerID:        ownerID,
				ApartmentID:    apartmentID,
				RoomID:         roomID,
				RoomNumber:     room.Number,
				TenantName:     room.TenantName,
				TenantPhone:    room.TenantPhone,
				LineUserID:     lineUserID,
				Source:         "line_ai",
				BillID:         bill.ID,
				BillNumber:     bill.BillNumber,
				BillMonth:      bill.Month,
				BillYear:       bill.Year,
				CurrentDueDate: bill.DueDate,
				RequestedDate:  rawDate,
				Reason:         strings.TrimSpace(reason),
			}
			saved, err := h.DueDateRequests.Create(ctx, req)
			if err != nil {
				return nil, fmt.Errorf("save failed: %w", err)
			}
			return map[string]interface{}{
				"status":            "saved",
				"requestId":         saved.ID.Hex(),
				"billMonthThai":     fmt.Sprintf("%s %d", thaiMonthName(bill.Month), bill.Year+543),
				"currentDueDate":    bill.DueDate,
				"requestedDate":     rawDate,
				"requestedDateThai": formatThaiDateFromTime(parsed),
				"nextStep":          "เจ้าของหอจะได้รับการแจ้งและพิจารณา — เมื่ออนุมัติแล้วบิลจะเลื่อนวันครบกำหนดให้อัตโนมัติ",
			}, nil
		}
	}

	return declarations, handlers
}

// formatThaiDateFromTime — same as formatThaiDate but takes a value (not
// a pointer) for use after time.Parse. Distinct name from
// `formatThaiDateString` in line_user_controller.go which takes a
// YYYY-MM-DD string.
func formatThaiDateFromTime(t time.Time) string {
	return fmt.Sprintf("%d %s %d", t.Day(), thaiMonthName(int(t.Month())), t.Year()+543)
}

// formatThaiDate renders a Buddhist-calendar date string the AI can read
// back to the tenant directly (e.g. "1 มีนาคม 2567").
func formatThaiDate(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return fmt.Sprintf("%d %s %d", t.Day(), thaiMonthName(int(t.Month())), t.Year()+543)
}

func thaiMonthName(month int) string {
	names := []string{
		"มกราคม", "กุมภาพันธ์", "มีนาคม", "เมษายน",
		"พฤษภาคม", "มิถุนายน", "กรกฎาคม", "สิงหาคม",
		"กันยายน", "ตุลาคม", "พฤศจิกายน", "ธันวาคม",
	}
	if month < 1 || month > 12 {
		return ""
	}
	return names[month-1]
}

// notifyOwnerOfNewMoveOut pushes a LINE message to the apartment owner
// (if they've marked themselves as such on the LINE users page) so they
// don't have to keep refreshing the dashboard. Best-effort: any failure
// is logged but the request is already saved, so the AI's user-facing
// reply is unaffected.
func (h *LineAIHandler) notifyOwnerOfNewMoveOut(
	apartmentID bson.ObjectID,
	req *models.MoveOutRequest,
	requestedDate time.Time,
) {
	if h.LineSettings == nil || req == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	settings, err := h.LineSettings.GetByApartment(ctx, req.OwnerID, apartmentID)
	if err != nil || settings == nil {
		return
	}
	ownerLineID := strings.TrimSpace(settings.OwnerLineUserID)
	token := strings.TrimSpace(settings.ChannelAccessToken)
	if ownerLineID == "" || token == "" {
		// Owner hasn't marked themselves yet, or LINE isn't fully wired.
		return
	}

	tenantName := strings.TrimSpace(req.TenantName)
	if tenantName == "" {
		tenantName = "ผู้เช่า"
	}
	reasonLine := ""
	if r := strings.TrimSpace(req.Reason); r != "" {
		reasonLine = "\nเหตุผล: " + r
	}
	text := fmt.Sprintf(
		"🔔 มีคำขอย้ายออกใหม่จากผู้เช่า\n\n"+
			"- ห้อง: %s\n"+
			"- ผู้เช่า: %s\n"+
			"- วันที่ขอย้ายออก: %s%s\n\n"+
			"กรุณาตรวจสอบและอนุมัติ/ปฏิเสธในแดชบอร์ด",
		req.RoomNumber, tenantName, formatThaiDateFromTime(requestedDate), reasonLine,
	)

	client := helpers.NewLineClient(token)
	if err := client.Push(ctx, ownerLineID, []helpers.LineMessage{helpers.LineTextMessage(text)}); err != nil {
		log.Printf("notify owner failed: apartment=%s owner_line=%s err=%v",
			apartmentID.Hex(), ownerLineID, err)
	}
}

// ensure compile dep so log imports don't go unused if tweaked later
var _ = models.Bill{}

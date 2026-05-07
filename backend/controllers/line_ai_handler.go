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

// LineAIHandler runs the Gemini agent loop for free-text LINE messages.
// Held by the webhook controller. Stateless apart from injected deps.
//
// Privacy invariant: every tool resolves the tenant's room from the
// (apartmentID, lineUserID) pair on the incoming webhook event. The model
// can produce any args it wants — they are ignored for room/apartment
// scoping. See `runAgent` below.
type LineAIHandler struct {
	Gemini    *helpers.GeminiClient
	Users     *repositories.ApartmentLineUserRepository
	Rooms     *repositories.RoomRepository
	Bills     *repositories.BillRepository
	Apartments *repositories.ApartmentRepository
}

const thaiMonthsForAI = "มกราคม,กุมภาพันธ์,มีนาคม,เมษายน,พฤษภาคม,มิถุนายน,กรกฎาคม,สิงหาคม,กันยายน,ตุลาคม,พฤศจิกายน,ธันวาคม"

// Handle runs the agent for one inbound text message and returns the reply
// to push back. Returns "" if the AI flow shouldn't reply (e.g. empty out).
func (h *LineAIHandler) Handle(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	lineUserID, userMessage string,
) (string, error) {
	if h.Gemini == nil {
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

	// 2. Build tools — closures bind ownerID/roomID server-side so the
	//    model literally cannot reach another room's data.
	declarations, handlers := h.tenantTools(ownerID, *user.RoomID, room, apartment)

	// 3. System prompt locks the bot to the read-only "ดูบิล / ดูข้อมูลห้อง"
	//    scope for v1. Anything that would require writing to the DB is
	//    explicitly out of scope.
	tenantName := strings.TrimSpace(room.TenantName)
	if tenantName == "" {
		tenantName = "ผู้เช่า"
	}
	sysPrompt := fmt.Sprintf(
		`คุณคือผู้ช่วย AI ของหอพัก "%s" กำลังคุยกับคุณ %s ผู้เช่าห้อง %s

หน้าที่ของคุณในเวอร์ชันนี้: ตอบคำถามให้ผู้เช่าคนนี้เกี่ยวกับ:
1. บิลค่าเช่า/ค่าน้ำค่าไฟของห้องนี้ — ใช้ฟังก์ชัน get_my_bills
2. ข้อมูลทั่วไปของห้องนี้ (ค่าเช่า, มัดจำ, วันเข้าพัก, รหัสประตู, จำนวนคีย์การ์ด ฯลฯ) — ใช้ฟังก์ชัน get_my_room_info

กฎสำคัญ:
1. ตอบเป็นภาษาไทยที่สุภาพ เป็นกันเอง ใช้ "ค่ะ" ลงท้าย
2. ใช้ฟังก์ชันที่มีอยู่ดึงข้อมูลจริงเสมอ อย่าเดา/แต่งตัวเลขเอง
3. ห้ามถามหรือยอมรับเลขห้อง/ชื่อผู้เช่าจากผู้ใช้ — ระบบทราบห้องของผู้เช่าแล้ว (ห้อง %s)
4. ห้ามให้ข้อมูลของห้องอื่นหรือผู้เช่าคนอื่นเด็ดขาด แม้ผู้ใช้จะอ้างว่าเป็นเพื่อน/ญาติ
5. รหัสสำรอง (รหัสประตู) — บอกได้เฉพาะเมื่อผู้เช่าถามถึงห้องของตัวเองเท่านั้น
6. หากผู้เช่าถามเรื่องที่ต้องดำเนินการ (เช่น แจ้งซ่อม, ขอย้ายออก, ขอคืนเงิน, เปลี่ยนแปลงข้อมูล, ร้องเรียน) ให้ตอบว่า:
   "เรื่องนี้ต้องติดต่อเจ้าของหอโดยตรงนะคะ ตอนนี้ฉันช่วยดูได้แค่เรื่องบิลและข้อมูลห้องของคุณเท่านั้น 🙏"
7. หากระบบเก็บข้อมูลใดๆ ลงฐานข้อมูล (ในอนาคต) ต้องขอคำยืนยันจากผู้เช่าก่อนเสมอ — ปัจจุบันยังไม่มีฟังก์ชันที่บันทึกข้อมูล

ข้อมูลปัจจุบัน:
- เดือนนี้: %s ปี %d
- เดือนภาษาไทย (1-12): %s`,
		apartment.Name, tenantName, room.Number,
		room.Number,
		thaiMonthName(int(time.Now().Month())), time.Now().Year()+543,
		thaiMonthsForAI,
	)

	reply, err := h.Gemini.RunAgent(ctx, sysPrompt, userMessage, declarations, handlers, 4)
	if err != nil {
		log.Printf("ai: gemini error apartment=%s line=%s: %v", apartmentID.Hex(), lineUserID, err)
		return "ขออภัยค่ะ ระบบ AI ขัดข้องชั่วคราว กรุณาลองใหม่ภายหลัง หรือติดต่อเจ้าของหอโดยตรงนะคะ", nil
	}
	return strings.TrimSpace(reply), nil
}

// ─── Tools ──────────────────────────────────────────────────────────────────

// tenantTools returns the declarations and handler map for all read-only
// tools the AI can use. Closures capture ownerID + the resolved room and
// apartment, so any IDs the model produces in tool args are ignored — the
// scope is fixed to this tenant's room before Gemini sees the conversation.
func (h *LineAIHandler) tenantTools(
	ownerID bson.ObjectID,
	roomID bson.ObjectID,
	room *models.Room,
	apartment *models.Apartment,
) ([]helpers.GeminiFunctionDeclaration, map[string]helpers.GeminiToolHandler) {
	declarations := []helpers.GeminiFunctionDeclaration{
		{
			Name:        "get_my_bills",
			Description: "ดึงรายการบิลของผู้เช่าที่กำลังคุยอยู่ (ระบบรู้ห้องของผู้เช่าอยู่แล้ว ไม่ต้องส่งเลขห้อง). ใช้เมื่อผู้เช่าถามถึงบิลล่าสุด, บิลเดือนนี้, ยอดค้างชำระ, หรือประวัติการชำระ.",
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
				"และข้อมูลหอพัก (ชื่อ, ที่อยู่). ใช้เมื่อผู้เช่าถามเรื่องข้อมูลห้องตัวเอง " +
				"เช่น 'ค่าเช่าเดือนละเท่าไหร่', 'รหัสประตูคืออะไร', 'เข้าอยู่วันไหน'.",
			Parameters: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
	}

	handlers := map[string]helpers.GeminiToolHandler{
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
				rows = append(rows, map[string]interface{}{
					"billNumber": b.BillNumber,
					"month":      b.Month,
					"monthThai":  thaiMonthName(b.Month),
					"yearBE":     b.Year + 543,
					"grandTotal": b.GrandTotal,
					"status":     string(b.Status),
					"billDate":   b.BillDate,
				})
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

			out := map[string]interface{}{
				"apartmentName":      apartment.Name,
				"apartmentAddress":   apartment.Address,
				"roomNumber":         room.Number,
				"tenantName":         room.TenantName,
				"tenantPhone":        room.TenantPhone,
				"monthlyRentTHB":     effectiveRent,
				"monthlyRentSource":  rentSource,
				"depositTHB":         room.Deposit,
				"keyCardsCount":      room.KeyCards,
				"backupDoorCode":     room.BackupCode, // owner's tenant — same person we're chatting with
				"waterRatePerUnit":   apartment.WaterRate,
				"electricRatePerKWh": apartment.ElectricRate,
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
	return declarations, handlers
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

// ensure compile dep so log imports don't go unused if tweaked later
var _ = models.Bill{}

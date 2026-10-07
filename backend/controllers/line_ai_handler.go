package controllers

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strconv"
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
	// Maintenance is the write target for `create_maintenance_request`
	// (tenant reports a repair issue). nil disables that tool.
	Maintenance *repositories.MaintenanceRequestRepository
	// MaintenanceImages stores tenant photos and links "orphan" photos
	// (uploaded before the request was filed) to a newly-created request.
	// nil disables photo linking (requests still work, just text-only).
	MaintenanceImages *repositories.MaintenanceAttachmentRepository
	// LineSettings — used to look up the apartment's channel access token
	// + owner LINE user ID when pushing owner notifications (e.g. when a
	// tenant submits a new move-out request). Optional; nil skips push.
	LineSettings *repositories.ApartmentLineSettingsRepository
	// BillTemplate is used to expose per-item rate metadata (unit price +
	// optional min_charge) to the tenant — needed so the AI can answer
	// "ค่าน้ำหน่วยละเท่าไหร่ มีขั้นต่ำมั้ย" accurately. Optional; nil
	// degrades gracefully (the AI just won't mention min_charge).
	BillTemplate *repositories.BillTemplateRepository
	// Attachments + JWTSecret + BaseURL power the `send_my_bill` tool: it
	// pushes the same rich bill bubble + payment-QR + public link the owner
	// send / resend / overdue reminder produce, so a tenant who asks "ขอบิล"
	// receives the real document, not just a text summary. When any is unset
	// the tool is not registered (the AI falls back to text answers).
	Attachments *repositories.BillAttachmentRepository
	JWTSecret   string
	BaseURL     string
}

const thaiMonthsForAI = "มกราคม,กุมภาพันธ์,มีนาคม,เมษายน,พฤษภาคม,มิถุนายน,กรกฎาคม,สิงหาคม,กันยายน,ตุลาคม,พฤศจิกายน,ธันวาคม"

// maintenanceOrphanWindow is the "just sent a photo" recency used to hint
// the AI ("พร้อมรูป") — short, scoped to the active conversation.
const maintenanceOrphanWindow = 30 * time.Minute

// maintenanceOrphanLinkWindow is how far back unlinked photos are attached
// to a freshly-filed request. Generous (a tenant may describe the issue well
// after sending the photo) but bounded so a long-forgotten photo doesn't
// glue onto an unrelated new request.
const maintenanceOrphanLinkWindow = 24 * time.Hour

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
			"กรุณาดูรหัส 6 หลักจากSMSที่ได้รับ แล้วพิมพ์เข้ามาในแชทนี้เพื่อเชื่อมก่อนนะคะ", nil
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

	// 1b. Templated fast-path. Unambiguous single-value lookups (rent, deposit,
	//     door code, address, bill total, due date, …) are answered straight
	//     from the DB with a Go template — no LLM call. The model can't fabricate
	//     a value it never sees, and this is cheaper + faster. Everything
	//     conversational / compound / reasoning / write falls through.
	if ans, ok := h.templatedLookup(ctx, ownerID, *user.RoomID, userMessage, room, apartment, billTemplate); ok {
		log.Printf("ai: answered via template (no LLM) apartment=%s line=%s", apartmentID.Hex(), lineUserID)
		// Owner's rule: a rent ask ("ค่าห้อง") with an UNPAID current bill also
		// delivers the actual bill card + QR (same rich messages as
		// send_my_bill) — the tenant asking about their room cost almost
		// certainly wants what they owe right now. Best-effort: a push failure
		// never blocks the text answer.
		if rentAsked(userMessage) && h.Bills != nil && h.LineSettings != nil {
			if bill := h.currentMonthBill(ctx, ownerID, *user.RoomID); bill != nil {
				if settings, serr := h.LineSettings.GetByApartment(ctx, ownerID, apartmentID); serr == nil &&
					settings != nil && settings.Enabled && settings.ChannelAccessToken != "" {
					msgs := h.buildTenantBillMessages(ctx, ownerID, apartmentID, bill, apartment)
					if perr := helpers.NewLineClient(settings.ChannelAccessToken).Push(ctx, lineUserID, msgs); perr != nil {
						log.Printf("ai: rent-ask bill push failed apartment=%s line=%s: %v", apartmentID.Hex(), lineUserID, perr)
					} else {
						ans += " ส่งบิลเดือนนี้ที่ยังไม่ชำระมาให้ในแชทแล้วนะคะ"
					}
				}
			}
		}
		if h.Memory != nil {
			_ = h.Memory.Append(ctx, apartmentID, lineUserID, "user", userMessage)
			_ = h.Memory.Append(ctx, apartmentID, lineUserID, "assistant", ans)
		}
		return ans, nil
	}

	// 2. Load short-term memory (last 6 turns) so the model can interpret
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

	// 3. Deterministic date resolution. The 30B mis-parses Thai relative dates
	//    (จันทร์หน้า, สิ้นเดือนหน้า, …). We resolve the tenant's intended date
	//    server-side from the conversation and OVERRIDE whatever the model
	//    sends to the move-out / due-date write tools — same guard philosophy
	//    as the door-code / rent / false-save guards. Empty when the most
	//    recent date the tenant gave is an explicit calendar date (the model
	//    handles those well) or when no date was mentioned.
	intendedDate := resolveIntendedDate(userMessage, history, time.Now())

	// 4. Build tools — closures bind ownerID/roomID server-side so the
	//    model literally cannot reach another room's data.
	declarations, handlers := h.tenantTools(ownerID, apartmentID, *user.RoomID, room, apartment, billTemplate, lineUserID, intendedDate)

	// 5. System prompt locks the bot to the supported scope (read-only
	//    bills + room info + the gated move-out request flow).
	tenantName := strings.TrimSpace(room.TenantName)
	if tenantName == "" {
		tenantName = "ผู้เช่า"
	}
	sysPrompt := buildTenantSystemPrompt(apartment.Name, tenantName, room.Number, userMessage, history, time.Now())

	// Photo-anytime maintenance: if the tenant just sent photos (before
	// describing the issue), let the model know so it can mention them in
	// the confirmation and file the request the photos attach to.
	if h.MaintenanceImages != nil {
		if n, _ := h.MaintenanceImages.CountOrphans(ctx, apartmentID, lineUserID, time.Now().Add(-maintenanceOrphanWindow)); n > 0 {
			sysPrompt += fmt.Sprintf(
				"\n\n📷 [ระบบ] ผู้เช่าเพิ่งส่งรูปภาพมา %d รูป และยังไม่ได้ผูกกับเรื่องแจ้งซ่อม. "+
					"ถ้าผู้เช่ายังไม่บอกปัญหา ให้ถามว่าต้องการแจ้งซ่อมเรื่องอะไร. "+
					"เมื่อผู้เช่าเล่าปัญหาและยืนยัน ให้เรียก create_maintenance_request — รูปจะถูกแนบให้อัตโนมัติ และให้เอ่ยว่า 'พร้อมรูปที่ส่งมา' ตอนยืนยัน",
				n)
		}
	}

	// Date-only disambiguation (the M107 bug). A message that is essentially
	// just a deadline ("ไม่เกินวันที่10นะครับ") gives the model nothing to
	// route on and it guessed a MOVE-OUT. When the room has an unpaid current
	// bill, a bare deadline is payment timing — tell the model so, and route
	// the confirm into request_due_date_change. Without a bill, it must ASK,
	// never assume.
	if dateOnlyMessage(userMessage) {
		if h.Bills != nil && h.currentMonthBill(ctx, ownerID, *user.RoomID) != nil {
			sysPrompt += "\n\n📌 [ระบบ] ข้อความนี้ระบุแค่วันที่/กำหนดเวลา ไม่มีบริบทเรื่องอื่น และห้องนี้มีบิลค้างชำระอยู่ → " +
				"ให้ตีความว่าเป็นเรื่อง 'จะชำระบิลภายในวันดังกล่าว' เท่านั้น ห้ามเดาว่าเป็นการย้ายออกเด็ดขาด " +
				"→ ถามยืนยันว่า ต้องการส่งคำขอเลื่อนวันครบกำหนดบิลไปเป็นวันนั้นให้เจ้าของหอพิจารณาใช่ไหม " +
				"และเมื่อยืนยันให้เรียก request_due_date_change"
		} else {
			sysPrompt += "\n\n📌 [ระบบ] ข้อความนี้ระบุแค่วันที่ ไม่มีบริบท → ห้ามเดาว่าเป็นเรื่องย้ายออก " +
				"ให้ถามก่อนว่าหมายถึงเรื่องอะไร (ชำระบิล / ย้ายออก / อื่น ๆ)"
		}
	}

	// Cancel-flow desync fix. When the tenant is asking about / cancelling a
	// request, the 30B often narrates "(เรียก get_my_requests…)" instead of
	// calling it on turn 1, which desyncs the whole 2-step flow. Pre-fetch the
	// pending cancellable requests server-side and hand them to the model so it
	// can summarise + ask to confirm directly, no read call needed.
	if containsAnyKeyword(userMessage, kwRequests) {
		if note := h.pendingCancellableNote(ctx, apartmentID, lineUserID); note != "" {
			sysPrompt += note
		}
	}

	reply, calledTools, err := h.LLM.RunAgent(ctx, sysPrompt, history, userMessage, declarations, handlers, 4)
	if err != nil {
		log.Printf("ai: llm error apartment=%s line=%s: %v", apartmentID.Hex(), lineUserID, err)
		return "ขออภัยค่ะ ระบบ AI ขัดข้องชั่วคราว กรุณาลองใหม่ภายหลัง หรือติดต่อผู้จัดการหอโดยตรงนะคะ", nil
	}
	final := strings.TrimSpace(reply)

	// Tool-call narration guard. The 30B sometimes writes "(เรียก get_my_requests…)"
	// as TEXT instead of emitting the tool call — leaking an internal function
	// name to the tenant AND skipping the real call, which desyncs multi-step
	// flows (e.g. cancel: the read never happens, so the next turn re-summarises).
	// A tenant reply must never contain a function name, so if one leaks, re-run
	// once telling the model to actually call the function.
	if leaksToolName(final) {
		log.Printf("ai: reply leaked a tool name — retrying apartment=%s line=%s", apartmentID.Hex(), lineUserID)
		nudge := sysPrompt + "\n\n‼️ ห้ามพิมพ์ชื่อฟังก์ชัน (เช่น get_my_requests, get_my_bills, cancel_my_request) " +
			"ในข้อความถึงผู้เช่าเด็ดขาด และห้ามบรรยายว่ากำลังจะเรียกฟังก์ชัน — ให้เรียกฟังก์ชันจริงเดี๋ยวนี้ " +
			"แล้วตอบผู้เช่าด้วยผลลัพธ์เป็นภาษาธรรมชาติเท่านั้น"
		if reply2, tools2, err2 := h.LLM.RunAgent(ctx, nudge, history, userMessage, declarations, handlers, 4); err2 == nil {
			calledTools = append(calledTools, tools2...)
			if f2 := strings.TrimSpace(reply2); f2 != "" {
				final = f2
			}
		}
	}

	// Stuck-on-confirmation fix. The 30B, on a confirm turn, sometimes fails to
	// call the write function — it either phantom-claims "บันทึกแล้ว ✅" or loops
	// back to re-asking "พิมพ์ 'ยืนยัน'". Both leave the tenant stuck repeating
	// themselves. When the tenant clearly just confirmed (a confirm word AND the
	// previous assistant turn asked for confirmation):
	if isConfirmWord(userMessage) && awaitingConfirmation(history) {
		// (1) Model didn't fire a write → re-run once with a forceful nudge.
		if !calledAnyWriteTool(calledTools) {
			log.Printf("ai: stuck confirmation — auto-retrying with nudge apartment=%s line=%s", apartmentID.Hex(), lineUserID)
			nudge := sysPrompt + "\n\n‼️ คำสั่งจากระบบ (สำคัญที่สุด): ผู้เช่าเพิ่ง 'ยืนยัน' เรื่องที่คุณสรุปไว้ก่อนหน้า " +
				"แต่คุณยังไม่ได้เรียกฟังก์ชันบันทึกจริง ห้ามถามยืนยันซ้ำ ห้ามตอบว่าบันทึกแล้วโดยไม่เรียกฟังก์ชัน " +
				"→ ให้เรียกฟังก์ชันที่ตรงกับเรื่องนั้นทันที (create_move_out_request / request_due_date_change / " +
				"create_maintenance_request / cancel_my_request) แล้วค่อยตอบผู้เช่าหลังฟังก์ชันคืนผลสำเร็จ"
			if reply2, tools2, err2 := h.LLM.RunAgent(ctx, nudge, history, userMessage, declarations, handlers, 4); err2 == nil {
				calledTools = append(calledTools, tools2...)
				if f2 := strings.TrimSpace(reply2); f2 != "" {
					final = f2
				}
			}
		}
		// (2) Still stuck after the retry → execute the confirmed action
		// DETERMINISTICALLY (model out of the loop). Action is inferred from the
		// summary the assistant used to ask for confirmation; IDs/date are
		// server-bound, so it can only do the thing that was already confirmed.
		if !calledAnyWriteTool(calledTools) {
			summary := lastAwaitingSummary(history)
			if tool, targs := inferConfirmedAction(summary, intendedDate); tool != "" && handlers[tool] != nil {
				if res, e := handlers[tool](ctx, targs); e == nil {
					calledTools = append(calledTools, tool)
					final = confirmSuccessReply(tool, res)
					log.Printf("ai: deterministically executed %s after stuck confirmation apartment=%s line=%s",
						tool, apartmentID.Hex(), lineUserID)
				}
			}
		}
	}

	// False-confirmation guard — the most important safety net. The 30B model
	// sometimes replies "บันทึกคำขอ…แล้วค่ะ ✅" on a confirm turn WITHOUT calling
	// the write function: the tenant believes it's recorded but nothing is. If
	// the reply claims a save/cancel yet NO write tool fired this turn, never
	// let that phantom success through — ask them to confirm again instead.
	if claimsSave(final) && !calledAnyWriteTool(calledTools) {
		log.Printf("ai: blocked false save-confirmation (no write tool fired) apartment=%s line=%s reply=%q",
			apartmentID.Hex(), lineUserID, final)
		final = "ขออภัยค่ะ ระบบยังไม่ได้บันทึกจริง 🙏 รบกวนพิมพ์ 'ยืนยัน' อีกครั้งเพื่อบันทึกให้เรียบร้อยนะคะ"
	}

	// Deny-loop breaker (the M107 bug, part 2). The tenant said "ไม่ใช่ครับ"
	// to a wrong confirmation and the model re-asked the SAME thing — twice.
	// When a bare denial (no substitute info) is answered with another
	// confirm-ask on the same topic, replace the repeat with an open question.
	if isDenyMessage(userMessage) && awaitingConfirmation(history) {
		if t := confirmTopic(lastAssistantContent(history)); t != "" &&
			t == confirmTopic(final) && isConfirmAsk(final) {
			log.Printf("ai: broke deny-loop (repeated %s confirm after denial) apartment=%s line=%s", t, apartmentID.Hex(), lineUserID)
			final = "ขอโทษค่ะที่เข้าใจผิด 🙏 รบกวนบอกอีกครั้งได้ไหมคะว่าต้องการติดต่อเรื่องอะไร " +
				"เช่น สอบถามบิล/ค่าห้อง เลื่อนวันจ่าย แจ้งซ่อม หรือย้ายออกค่ะ"
		}
	}

	// Action/flow messages (เลื่อน, แจ้งซ่อม, ย้ายออก, ยกเลิก, …) get FLOW
	// replies where unrelated numbers are legitimate — dates, years, request
	// ids. The lookup-correction guards below must NEVER rewrite those: a
	// tenant asking "เลื่อนวันจ่ายค่าห้องเป็นวันที่ 11" contains "ค่าห้อง", the
	// model's flow reply contains a year ≥ 500, and the rent guard would
	// replace the whole flow with a rent quote (real production bug). Same
	// defer list the templated-lookup layer uses.
	actionMsg := lookupGuardsDisabled(userMessage)

	// Door-code correctness guard. The 30B model sometimes states a guessed
	// code (commonly "1234") instead of the value get_my_room_info returned —
	// and a wrong door code locks the tenant out. So when the tenant explicitly
	// asked for the code AND the reply states a number that's neither the real
	// code nor the room number, replace it deterministically. Narrow on
	// purpose: it never fires unless a wrong numeric code was actually stated.
	if !actionMsg && room.BackupCode != "" && doorCodeAsked(userMessage) &&
		!strings.Contains(final, room.BackupCode) &&
		statesWrongDoorCode(final, room.Number, room.BackupCode) {
		log.Printf("ai: corrected hallucinated door code apartment=%s line=%s", apartmentID.Hex(), lineUserID)
		final = fmt.Sprintf("รหัสสำรองห้อง %s คือ %s ค่ะ", room.Number, room.BackupCode)
	}

	// Rent freshness guard. Same failure mode: on a direct rent question the
	// model sometimes repeats a cached value after the owner changed the rent.
	// effectiveRent mirrors get_my_room_info (per-room price, else apartment
	// default). Only fires on a direct rent ask that states a wrong number.
	if !actionMsg && rentAsked(userMessage) {
		effectiveRent := apartment.MonthlyRate
		if room.RoomPrice != nil && *room.RoomPrice >= 0 {
			effectiveRent = *room.RoomPrice
		}
		if statesWrongRent(final, room.Number, effectiveRent) {
			log.Printf("ai: corrected stale rent apartment=%s line=%s", apartmentID.Hex(), lineUserID)
			final = fmt.Sprintf("ค่าเช่าห้อง %s เดือนละ %s บาทค่ะ", room.Number, commaInt(effectiveRent))
		}
	}

	// Move-in-date guard. The 30B has a strong prior for plausible Thai dates and
	// sometimes fabricates a move-in date (e.g. "1 เมษายน 2568") even though
	// get_my_room_info returned the real one. If the tenant asked when they moved
	// in and the reply doesn't carry the correct day + month, replace it.
	if !actionMsg && room.MoveInAt != nil && moveInAsked(userMessage) && !mentionsOtherRoom(userMessage, room.Number) {
		mi := *room.MoveInAt
		day := strconv.Itoa(mi.Day())
		fullMonth := thaiMonthName(int(mi.Month()))
		if !(strings.Contains(final, day) && strings.Contains(final, fullMonth)) {
			log.Printf("ai: corrected hallucinated move-in date apartment=%s line=%s", apartmentID.Hex(), lineUserID)
			final = fmt.Sprintf("คุณเข้าอยู่ห้อง %s ตั้งแต่วันที่ %s ค่ะ", room.Number, formatThaiDateFromTime(mi))
		}
	}

	// Address guard. Same failure mode — the model invents a realistic Bangkok
	// address instead of using the apartment's real one. If the tenant asked for
	// the address and the reply doesn't contain it, replace with the real one.
	if !actionMsg && addressAsked(userMessage) && !mentionsOtherRoom(userMessage, room.Number) &&
		strings.TrimSpace(apartment.Address) != "" && !strings.Contains(final, apartment.Address) {
		log.Printf("ai: corrected hallucinated address apartment=%s line=%s", apartmentID.Hex(), lineUserID)
		final = fmt.Sprintf("ที่อยู่%s คือ %s ค่ะ", apartment.Name, apartment.Address)
	}

	// Min-charge guard. In a long chat the model sometimes states the wrong water
	// min-charge — usually the month's water amount it just discussed (e.g. 270)
	// instead of the configured minimum (100). When exactly one metered item has
	// a min charge and the reply states a different "ขั้นต่ำ X บาท", fix the X.
	if minC := singleMinCharge(billTemplate); minC > 0 {
		if m := minChargeRe.FindStringSubmatch(final); m != nil && parseTHB(m[1]) != minC {
			log.Printf("ai: corrected wrong min charge apartment=%s line=%s", apartmentID.Hex(), lineUserID)
			final = minChargeRe.ReplaceAllString(final, "ขั้นต่ำ "+commaInt(minC)+" บาท")
		}
	}

	// Overdue-truth guard. Runs on EVERY reply (action flows included — the
	// A14 incident WAS a postpone flow): verifies claimed overdue days /
	// penalty amounts against ComputePenalty over the room's pending bills
	// and removes only the offending lines, appending one canonical truth
	// line. Line-scoped so flow content (confirmations, request status)
	// survives — this is what keeps it safe where the lookup guards aren't.
	if h.Bills != nil && overdueMentionRe.MatchString(final) {
		truths := h.pendingDueTruths(ctx, ownerID, *user.RoomID, apartment)
		if fixed, changedOD := sanitizeOverdueClaims(final, truths); changedOD {
			log.Printf("ai: corrected false overdue/penalty claim apartment=%s line=%s reply=%q",
				apartmentID.Hex(), lineUserID, final)
			final = fixed
		}
	}

	// Partial-payment policy guard: a split/installment/item-only ask must
	// always be refused. The prompt teaches it, but the model drifts into
	// greetings or handoffs (especially on tone-stripped typing) — when the
	// reply doesn't refuse, replace it with the canonical refusal + live
	// total owed. See line_ai_partialpay_guard.go.
	if h.Bills != nil && partialPayAsked(userMessage) {
		// Replace when the reply fails to refuse — or refuses but volunteers
		// a banned alternative (postpone / contact-owner). The tenant raising
		// postponement THEMSELVES exempts the reply: that's the normal flow.
		userRaisedPostpone := strings.Contains(normalizeThaiTypos(userMessage), "เลือน")
		if !refusesPartialPay(final) ||
			(!userRaisedPostpone && volunteersForbiddenAlternative(final)) {
			log.Printf("ai: enforced full-payment policy apartment=%s line=%s reply=%q",
				apartmentID.Hex(), lineUserID, final)
			final = h.buildPartialPayRefusal(ctx, ownerID, *user.RoomID, apartment)
		}
	}

	// Greeting-fallback guard: a due/penalty/total-owed question answered
	// with the greeting boilerplate means the model whiffed (no tool call).
	// Replace it with the canonical computed due-line. The no-digit check
	// keeps this away from real answers that merely end with a courtesy
	// "มีอะไรให้ช่วยเพิ่มเติมไหมคะ" — a real bill answer always has numbers.
	if h.Bills != nil && strings.Contains(final, "มีอะไรให้ช่วย") &&
		!strings.ContainsAny(final, "0123456789") {
		normMsg := normalizeThaiTypos(userMessage)
		if tplOverdue.MatchString(userMessage) || tplOverdueNorm.MatchString(normMsg) ||
			strings.Contains(normMsg, "ทังหมดเทาไหร") || strings.Contains(normMsg, "เทาไหรตอนนี") {
			if truths := h.pendingDueTruths(ctx, ownerID, *user.RoomID, apartment); len(truths) > 0 {
				if line := canonicalDueLine(truths); line != "" {
					log.Printf("ai: replaced greeting fallback on due/penalty ask apartment=%s line=%s",
						apartmentID.Hex(), lineUserID)
					final = line
				}
			}
		}
	}

	// Door-code leak guard. The code is the tenant's own, but the prompt only
	// reveals it on a DIRECT ask (so it isn't left sitting in chat history). If
	// the tenant didn't ask for it yet the reply volunteers it, drop the line
	// carrying it (general info is bulleted, so this removes just that bullet).
	if room.BackupCode != "" && !doorCodeAsked(userMessage) && strings.Contains(final, room.BackupCode) {
		// First drop whole lines carrying the code (clean for bulleted replies).
		var kept []string
		for _, ln := range strings.Split(final, "\n") {
			if !strings.Contains(ln, room.BackupCode) {
				kept = append(kept, ln)
			}
		}
		stripped := strings.TrimSpace(strings.Join(kept, "\n"))
		// Inline case (the code sits in a one-line answer): remove just the
		// "รหัส… <code>" clause instead of the whole reply.
		if stripped == "" || strings.Contains(stripped, room.BackupCode) {
			clauseRe := regexp.MustCompile(`\s*(?:[,·\-]\s*)?รหัส[^,\n0-9]{0,15}` + regexp.QuoteMeta(room.BackupCode) + `\s*`)
			stripped = strings.TrimSpace(clauseRe.ReplaceAllString(final, " "))
		}
		if stripped != "" && !strings.Contains(stripped, room.BackupCode) {
			log.Printf("ai: stripped volunteered door code from non-direct reply apartment=%s line=%s", apartmentID.Hex(), lineUserID)
			final = stripped
		}
	}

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

// Door-code + rent freshness guard helpers (see Handle). The 30B model
// sometimes answers a sensitive/changeable exact value from memory instead of
// the tool result; for those two fields we correct deterministically.
var (
	doorCodeAskRe = regexp.MustCompile(`รหัส(ประตู|สำรอง|เปิดประตู|เข้าห้อง|ห้อง)|door\s*code`)
	numericCodeRe = regexp.MustCompile(`\d{3,8}`)
	rentAskRe     = regexp.MustCompile(`ค่าเช่า|ค่าห้อง|เช่าเดือนละ|เช่าเท่าไ`)
	moveInAskRe   = regexp.MustCompile(`เข้าอยู่|เข้ามาอยู่|ย้ายเข้า|เข้าพัก|วันเข้า|เริ่มเช่า|เริ่มอยู่|moved?\s*in`)
	addressAskRe  = regexp.MustCompile(`ที่อยู่|อยู่ที่ไหน|ตั้งอยู่|หออยู่ที่ไหน|address|แผนที่`)
	billWordRe    = regexp.MustCompile(`บิล|ใบแจ้งหนี้|ยอดรวม|รวมทั้ง`)
	thbNumRe      = regexp.MustCompile(`[0-9][0-9,]{2,}`) // e.g. 101, 4000, 3,500
	minChargeRe   = regexp.MustCompile(`ขั้นต่ำ\s*([0-9,]+)\s*บาท`)
	// A reply that claims a write succeeded ("บันทึกคำขอ…แล้ว", "ส่งคำขอ…แล้ว",
	// "รับเรื่อง…แล้ว", "ยกเลิกคำขอ…เรียบร้อย").
	saveClaimRe = regexp.MustCompile(`(บันทึก|ส่งคำขอ|รับเรื่อง|ยกเลิกคำขอ).{0,40}(แล้ว|เรียบร้อย)`)
)

// writeTools are the functions that mutate state. A reply claiming success
// without one of these having fired this turn is a phantom confirmation.
var writeTools = map[string]bool{
	"create_move_out_request":    true,
	"request_due_date_change":    true,
	"create_maintenance_request": true,
	"cancel_my_request":          true,
}

func claimsSave(reply string) bool { return saveClaimRe.MatchString(reply) }

func calledAnyWriteTool(tools []string) bool {
	for _, t := range tools {
		if writeTools[t] {
			return true
		}
	}
	return false
}

var (
	// A tenant confirmation word (the last message before a write should fire).
	confirmWordRe = regexp.MustCompile(`ยืนยัน|ยืนยัล|ใช่|ตกลง|โอเค|โอเ|เอาเลย|จัดไป|จัดเลย|^เออ|\byes\b|\byep\b|\bok\b|\bokay\b|confirm`)
	// The previous assistant turn asked the tenant to confirm. The model phrases
	// this many ways ("พิมพ์ 'ยืนยัน'", "…ใช่ไหมคะ?", "ขอยืนยัน…มั้ยคะ"), so the
	// match is broad; the !claimsSave check in isConfirmAsk excludes success
	// messages that merely contain the word "ยืนยัน" (e.g. "ได้รับการยืนยัน").
	awaitConfirmRe = regexp.MustCompile(`ยืนยัน|ใช่ไหม|ใช่มั้ย|ถูกต้อง.{0,6}(ไหม|มั้ย)|ตกลง.{0,6}(ไหม|มั้ย)`)
)

func isConfirmWord(msg string) bool {
	return confirmWordRe.MatchString(strings.ToLower(strings.TrimSpace(msg)))
}

// toolNameLeakRe matches any internal tool name; a tenant-facing reply that
// contains one means the model narrated a call instead of making it.
var toolNameLeakRe = regexp.MustCompile(`get_my_bills|get_my_room_info|get_my_requests|create_move_out_request|request_due_date_change|create_maintenance_request|cancel_my_request|request_human_admin`)

func leaksToolName(reply string) bool { return toolNameLeakRe.MatchString(reply) }

// thaiDateISO renders an ISO date (2006-01-02) in friendly Thai, or returns it
// unchanged if it can't be parsed.
func thaiDateISO(iso string) string {
	if t, err := time.Parse("2006-01-02", iso); err == nil {
		return formatThaiDateFromTime(t)
	}
	return iso
}

// pendingCancellableNote returns a system note listing the tenant's pending
// move-out / due-date requests (the cancellable ones), so the model can confirm
// a cancellation without first calling get_my_requests. Empty if none.
func (h *LineAIHandler) pendingCancellableNote(ctx context.Context, apartmentID bson.ObjectID, lineUserID string) string {
	var items []string
	if h.MoveOuts != nil {
		if mo, _ := h.MoveOuts.ListByLineUser(ctx, apartmentID, lineUserID, "pending", 5); len(mo) > 0 {
			for _, r := range mo {
				items = append(items, "คำขอย้ายออก วันที่ "+thaiDateISO(r.RequestedDate))
			}
		}
	}
	if h.DueDateRequests != nil {
		if dd, _ := h.DueDateRequests.ListByLineUser(ctx, apartmentID, lineUserID, "pending", 5); len(dd) > 0 {
			for _, r := range dd {
				items = append(items, "คำขอเลื่อนวันครบกำหนด เป็นวันที่ "+thaiDateISO(r.RequestedDate))
			}
		}
	}
	if len(items) == 0 {
		return ""
	}
	return "\n\n📋 [ระบบ] คำขอที่ยังรออนุมัติของผู้เช่าตอนนี้:\n- " + strings.Join(items, "\n- ") +
		"\nถ้าผู้เช่าขอยกเลิก ให้ใช้ข้อมูลนี้สรุปและถามยืนยันได้ทันที ไม่ต้องเรียก get_my_requests ก่อน " +
		"และเมื่อผู้เช่ายืนยันแล้วให้เรียก cancel_my_request ทันที (move_out หรือ due_date_change)"
}

// isConfirmAsk reports whether an assistant message is asking the tenant to
// confirm a pending action (and is NOT a success message).
func isConfirmAsk(content string) bool {
	return awaitConfirmRe.MatchString(content) && !claimsSave(content)
}

// denyStartRe matches a message that OPENS with a denial ("ไม่ใช่ครับ",
// "ผิดครับ", … incl. the ไม่ใช้ typo).
var denyStartRe = regexp.MustCompile(`^(ไม่ใช่|ไม่ถูก|ไม่ครับ|ไม่ค่ะ|ไม่คะ|ไม่ๆ|ไม่ใช้|ผิด|เปล่า)`)

// isDenyMessage reports a BARE denial: starts with a deny word, is short,
// and carries no substitute date. ("ไม่ใช่ครับ วันที่ 12" is a correction —
// the model should pivot with the new date, not get an open re-ask.)
func isDenyMessage(msg string) bool {
	m := strings.TrimSpace(msg)
	return denyStartRe.MatchString(m) && !dateTokenRe.MatchString(m) && len([]rune(m)) <= 14
}

// confirmTopic classifies which flow a confirm-ask is about, so a repeated
// same-topic confirm after a denial can be detected.
func confirmTopic(s string) string {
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

// lastAssistantContent returns the most recent assistant turn, or "".
func lastAssistantContent(history []helpers.LLMHistoryMessage) string {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == "assistant" {
			return history[i].Content
		}
	}
	return ""
}

// awaitingConfirmation reports whether the most recent assistant turn asked the
// tenant to confirm a pending action.
func awaitingConfirmation(history []helpers.LLMHistoryMessage) bool {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == "assistant" {
			return isConfirmAsk(history[i].Content)
		}
	}
	return false
}

// lastAwaitingSummary returns the most recent assistant turn that asked the
// tenant to confirm — the description of the action being confirmed.
func lastAwaitingSummary(history []helpers.LLMHistoryMessage) string {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == "assistant" && isConfirmAsk(history[i].Content) {
			return history[i].Content
		}
	}
	return ""
}

var quotedIssueRe = regexp.MustCompile(`['"“”']([^'"“”']{2,60})['"“”']`)

// inferConfirmedAction maps a confirmation summary to the write tool + args to
// execute deterministically. Returns ("", nil) when the action can't be
// determined safely (e.g. a date-taking flow with no server-resolved date).
func inferConfirmedAction(summary, intendedDate string) (string, map[string]interface{}) {
	if summary == "" {
		return "", nil
	}
	has := func(s string) bool { return strings.Contains(summary, s) }
	switch {
	case has("ยกเลิก"): // cancelling an existing request
		if has("เลื่อน") || has("ครบกำหนด") || has("ชำระ") {
			return "cancel_my_request", map[string]interface{}{"type": "due_date_change"}
		}
		return "cancel_my_request", map[string]interface{}{"type": "move_out"}
	case has("เลื่อน") || has("ครบกำหนด"): // due-date change needs the date
		if intendedDate == "" {
			return "", nil
		}
		return "request_due_date_change", map[string]interface{}{"requested_date": intendedDate}
	case has("ย้ายออก"): // move-out needs the date
		if intendedDate == "" {
			return "", nil
		}
		return "create_move_out_request", map[string]interface{}{"requested_date": intendedDate}
	case has("ซ่อม"): // maintenance — pull the issue text from the summary's quotes
		desc := "แจ้งซ่อม"
		if m := quotedIssueRe.FindStringSubmatch(summary); m != nil {
			desc = m[1]
		}
		return "create_maintenance_request", map[string]interface{}{"description": desc, "category": "อื่นๆ"}
	}
	return "", nil
}

// confirmSuccessReply crafts the tenant-facing message after a deterministic
// execution, honouring the handler's result (already-pending / error).
func confirmSuccessReply(tool string, res interface{}) string {
	if m, ok := res.(map[string]interface{}); ok {
		if _, bad := m["error"]; bad {
			return "ขออภัยค่ะ ระบบยังไม่ได้บันทึก รบกวนลองใหม่อีกครั้งนะคะ 🙏"
		}
		if s, _ := m["status"].(string); s == "already_pending" {
			return "เรื่องนี้มีคำขอที่รอเจ้าของหออยู่แล้วค่ะ ไม่ได้บันทึกซ้ำนะคะ"
		}
	}
	switch tool {
	case "cancel_my_request":
		return "ยกเลิกคำขอเรียบร้อยแล้วค่ะ ✅"
	case "create_move_out_request":
		return "บันทึกคำขอย้ายออกแล้วค่ะ ✅ เจ้าของหอจะตรวจสอบและติดต่อกลับเร็วๆ นี้นะคะ"
	case "request_due_date_change":
		return "ส่งคำขอเลื่อนวันครบกำหนดให้เจ้าของหอแล้วค่ะ ✅ เมื่ออนุมัติ บิลจะเลื่อนวันให้อัตโนมัติและไม่คิดค่าปรับถึงวันใหม่ค่ะ"
	case "create_maintenance_request":
		return "รับเรื่องแจ้งซ่อมแล้วค่ะ ✅ เจ้าของหอจะดำเนินการให้นะคะ ถ้ามีรูปประกอบส่งมาเพิ่มได้เลยค่ะ"
	}
	return "ดำเนินการให้เรียบร้อยแล้วค่ะ ✅"
}

func doorCodeAsked(msg string) bool {
	// "รหัสประตูรั้ว" asks for the FENCE-gate code — a building fact the room's
	// backup code must never impersonate. Let the model handle it.
	if strings.Contains(msg, "รั้ว") || strings.Contains(msg, "รัว") {
		return false
	}
	return doorCodeAskRe.MatchString(msg)
}
func moveInAsked(msg string) bool { return moveInAskRe.MatchString(msg) }
func addressAsked(msg string) bool {
	// "ห้องที่อยู่ตอนนี้" = "the room I'm living in" — a rent phrasing, not an
	// address ask; and "เจ้าของหออยู่ไหม" asks if the OWNER is around.
	if strings.Contains(msg, "ห้องที่อยู่") || strings.Contains(msg, "อยู่ไหม") {
		return false
	}
	return addressAskRe.MatchString(msg)
}

// mentionsOtherRoom reports whether the message names a room number other than
// the tenant's own — used to stop the room-fact guards from injecting the bound
// room's data in answer to a question about a different room.
func mentionsOtherRoom(msg, roomNumber string) bool {
	m := tplRoomRefRe.FindStringSubmatch(msg)
	return m != nil && m[1] != roomNumber
}

// singleMinCharge returns the min charge when EXACTLY one metered item defines
// one (so the correction is unambiguous); 0 otherwise.
func singleMinCharge(tpl *models.BillTemplate) int64 {
	if tpl == nil {
		return 0
	}
	var found int64
	count := 0
	for _, it := range tpl.Items {
		if it.HasMeter && it.MinCharge != nil && *it.MinCharge > 0 {
			found = int64(*it.MinCharge)
			count++
		}
	}
	if count == 1 {
		return found
	}
	return 0
}

// rentAsked = a DIRECT current-rent question (not a bill-context one, where a
// bill's historical rent line can legitimately differ from the live rent).
func rentAsked(msg string) bool { return rentAskRe.MatchString(msg) && !billWordRe.MatchString(msg) }

// statesWrongDoorCode reports whether the reply contains a numeric code that
// is neither the real backup code nor the room number (a hallucinated code).
func statesWrongDoorCode(reply, roomNumber, realCode string) bool {
	for _, n := range numericCodeRe.FindAllString(reply, -1) {
		if n != realCode && n != roomNumber {
			return true
		}
	}
	return false
}

func parseTHB(s string) int64 {
	n, _ := strconv.ParseInt(strings.ReplaceAll(s, ",", ""), 10, 64)
	return n
}

// commaInt renders an int with thousands separators ("4000" → "4,000").
func commaInt(n int64) string {
	s := strconv.FormatInt(n, 10)
	if n < 1000 {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// statesWrongRent reports whether a direct rent reply states a rent that
// isn't the current one. Returns false if the reply already contains the
// current rent, or states no rent-ish number (≥500, not the room number).
func statesWrongRent(reply, roomNumber string, currentRent int64) bool {
	if strings.Contains(reply, commaInt(currentRent)) || strings.Contains(reply, strconv.FormatInt(currentRent, 10)) {
		return false
	}
	roomN := parseTHB(roomNumber)
	for _, m := range thbNumRe.FindAllString(reply, -1) {
		if v := parseTHB(m); v >= 500 && v != roomN {
			return true
		}
	}
	return false
}

// ─── Tools ──────────────────────────────────────────────────────────────────

// buildTenantBillMessages renders the tenant-facing bill delivery for the
// send_my_bill tool: the bill bubble (with live penalty breakdown) followed
// by the payment-QR image bubble. Mirrors the overdue reminder's fully
// server-side approach (no browser-rendered image) so it works without a
// client. Annotates the live penalty on `bill` as a side effect so the
// caller can report the true total-due back to the model.
func (h *LineAIHandler) buildTenantBillMessages(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	bill *models.Bill,
	apartment *models.Apartment,
) []helpers.LineMessage {
	annotateBillPenaltyWithApt(bill, apartment)

	base := strings.TrimRight(h.BaseURL, "/")
	viewURL := ""
	if h.JWTSecret != "" && base != "" {
		token := helpers.SignBillShareToken(h.JWTSecret, bill.ID.Hex(), "monthly",
			time.Now().UTC().Add(30*24*time.Hour))
		viewURL = base + "/b/" + token
	}

	msgs := []helpers.LineMessage{
		helpers.BillFlexMessage(helpers.BillFlexPayload{
			HeaderTitle:   "🏠 บิลค่าเช่า",
			BusinessName:  bill.TemplateSnapshot.BusinessName,
			RoomNumber:    bill.RoomNumber,
			TenantName:    bill.TenantName,
			PeriodLabel:   fmt.Sprintf("%s %d", thaiMonthName(bill.Month), bill.Year+543),
			BillNumber:    bill.BillNumber,
			GrandTotal:    bill.GrandTotal,
			DueNotice:     bill.TemplateSnapshot.DueNotice,
			ViewURL:       viewURL,
			DueDateLabel:  formatThaiDateStr(bill.DueDate),
			PenaltyAmount: bill.PenaltyAmount,
			PenaltyPerDay: bill.PenaltyPerDay,
			DaysOverdue:   bill.DaysOverdue,
		}),
	}

	// Payment QR as its own image bubble (long-press → scan). Reuses the
	// stored copy (content-hash deduped) so repeated asks don't duplicate
	// image bytes. Best-effort — a QR failure never blocks the bill bubble.
	qrURL, err := storeBillQRAttachment(ctx, h.Attachments, h.JWTSecret, h.BaseURL,
		ownerID, apartmentID, bill.ID, bill.TemplateSnapshot.QrDataURL)
	if err != nil {
		log.Printf("ai send_my_bill: qr attachment bill=%s: %v", bill.ID.Hex(), err)
	} else if qrURL != "" {
		if capt := strings.TrimSpace(bill.TemplateSnapshot.QrCaption); capt != "" {
			msgs = append(msgs, helpers.LineTextMessage(capt))
		}
		msgs = append(msgs, helpers.LineImageMessage(qrURL, qrURL))
	}
	return msgs
}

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
	intendedDate string, // server-resolved relative date; overrides the model's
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
				if b.Status == models.BillStatusPending {
					// Apartment fallback so legacy bills (created before the
					// due-date snapshot existed) still get real terms instead
					// of "no due date" — same resolution the owner UI uses.
					dueDate, perDay, penEnabled := resolveBillPenaltyTerms(&b, apartment)
					row["dueDate"] = dueDate
					daysOverdue, penalty := helpers.ComputePenalty(dueDate, perDay, penEnabled, time.Now())
					if daysOverdue > 0 {
						row["daysOverdue"] = daysOverdue
						row["penaltyAmount"] = penalty
						row["totalWithPenalty"] = b.GrandTotal + penalty
					} else if calDays := calendarOverdueDays(dueDate, time.Now()); calDays > 0 {
						// Past due but no penalty accrues (penalties off).
						row["dueStatusThai"] = fmt.Sprintf(
							"เกินกำหนดมาแล้ว %d วัน แต่หอไม่คิดค่าปรับ ครบกำหนดชำระวันที่ %s",
							calDays, thaiDateISO(dueDate))
					} else {
						// Explicit beats implicit for the 30B: without this it
						// sometimes "computes" overdue days from billDate and
						// invents a penalty (real production bug — A14 was told
						// "เกินกำหนด 4 วัน ค่าปรับ 100 บาท" ON its due date).
						row["overdue"] = false
						row["dueStatusThai"] = "ยังไม่เกินกำหนด ไม่มีค่าปรับ ครบกำหนดชำระวันที่ " +
							thaiDateISO(dueDate) + dueTodaySuffix(dueDate)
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

	// ─── Send my bill (delivers the REAL bill bubble + QR) ────────────────
	//
	// When the tenant asks to RECEIVE their bill ("ขอบิล", "ส่งบิลมาหน่อย",
	// "ขอ QR จ่ายเงิน"), push the same rich bill bubble + payment QR +
	// public link the owner send / resend / overdue reminder produce — not a
	// text summary. The bill is fetched by roomID and pushed to lineUserID,
	// both closure-bound server-side, so a tenant can never pull or receive
	// another room's bill. Gated on the attachment store + public URL config.
	if h.Attachments != nil && h.LineSettings != nil && h.JWTSecret != "" && h.BaseURL != "" {
		declarations = append(declarations, helpers.LLMFunctionDeclaration{
			Name: "send_my_bill",
			Description: "ส่ง 'ใบบิลจริง' เข้าแชทให้ผู้เช่า — การ์ดสรุปบิล + QR พร้อมเพย์สำหรับสแกนจ่าย + ปุ่มดูบิลฉบับเต็ม (เหมือนที่เจ้าของหอส่ง). " +
				"ใช้เมื่อผู้เช่า 'ขอรับบิล/ขอ QR จ่ายเงิน' จริง ๆ เช่น 'ขอบิลเดือนนี้', 'ส่งบิลมาหน่อย', 'ขอคิวอาร์จ่ายเงิน', 'ขอใบแจ้งหนี้'. " +
				"⚠️ อย่าเรียกเมื่อผู้เช่าแค่ 'ถาม' เกี่ยวกับบิล (เช่น 'ทำไมค่าน้ำแพง', 'ค้างกี่วัน', 'ยอดเท่าไหร่') — กรณีถามให้ใช้ get_my_bills แล้วตอบเป็นข้อความ. " +
				"ระบบรู้ห้องของผู้เช่าอยู่แล้ว ไม่ต้องส่งเลขห้อง. ถ้าไม่ระบุเดือน จะส่งบิลค้างชำระล่าสุด (ถ้าไม่มีค้าง จะส่งบิลล่าสุด). " +
				"เมื่อเรียกสำเร็จ การ์ดบิลถูกส่งให้ผู้เช่าแล้ว — ตอบยืนยันสั้น ๆ พอ ไม่ต้องพิมพ์รายละเอียดบิลซ้ำ",
			Parameters: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"month": map[string]interface{}{
						"type":        "integer",
						"description": "เดือนของบิลที่ต้องการ (1-12). เว้นว่าง = บิลค้างชำระล่าสุด",
					},
				},
			},
		})

		handlers["send_my_bill"] = func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
			// Bound to roomID — a tenant can only ever reach their own bills.
			bills, err := h.Bills.ListByRoom(ctx, ownerID, roomID, "all", 12)
			if err != nil {
				return nil, fmt.Errorf("query failed: %w", err)
			}
			if len(bills) == 0 {
				return map[string]interface{}{
					"sent": false, "reason": "no_bill",
					"hint": "ยังไม่มีบิลในระบบสำหรับห้องนี้ — แจ้งผู้เช่าว่ายังไม่มีบิล และให้ติดต่อผู้จัดการหอ",
				}, nil
			}

			// Pick: requested month → else latest pending → else latest.
			var chosen *models.Bill
			if v, ok := args["month"].(float64); ok && v >= 1 && v <= 12 {
				m := int(v)
				for i := range bills {
					if bills[i].Month == m {
						chosen = &bills[i]
						break
					}
				}
				if chosen == nil {
					return map[string]interface{}{
						"sent": false, "reason": "month_not_found",
						"hint": fmt.Sprintf("ไม่พบบิลเดือน%s ในระบบ — แจ้งผู้เช่าและถามว่าต้องการเดือนอื่นไหม", thaiMonthName(m)),
					}, nil
				}
			} else {
				for i := range bills {
					if bills[i].Status == models.BillStatusPending {
						chosen = &bills[i]
						break
					}
				}
				if chosen == nil {
					chosen = &bills[0] // latest of any status
				}
			}

			// Channel token needed to push — absence isn't an error, just tell
			// the tenant to contact the owner.
			settings, err := h.LineSettings.GetByApartment(ctx, ownerID, apartmentID)
			if err != nil || settings == nil || !settings.Enabled || settings.ChannelAccessToken == "" {
				return map[string]interface{}{
					"sent": false, "reason": "line_unavailable",
					"hint": "ส่งบิลอัตโนมัติไม่ได้ตอนนี้ — แจ้งผู้เช่าให้ติดต่อผู้จัดการหอ",
				}, nil
			}

			msgs := h.buildTenantBillMessages(ctx, ownerID, apartmentID, chosen, apartment)
			if err := helpers.NewLineClient(settings.ChannelAccessToken).Push(ctx, lineUserID, msgs); err != nil {
				return nil, fmt.Errorf("push failed: %w", err)
			}
			log.Printf("ai send_my_bill: sent bill=%s apartment=%s line=%s", chosen.ID.Hex(), apartmentID.Hex(), lineUserID)

			// buildTenantBillMessages annotated the live penalty on `chosen`.
			return map[string]interface{}{
				"sent":          true,
				"billNumber":    chosen.BillNumber,
				"monthThai":     thaiMonthName(chosen.Month),
				"status":        string(chosen.Status),
				"grandTotal":    chosen.GrandTotal,
				"penaltyAmount": chosen.PenaltyAmount,
				"totalDue":      chosen.GrandTotal + chosen.PenaltyAmount,
				"note":          "ส่งการ์ดบิล + QR เข้าแชทให้ผู้เช่าแล้ว — ตอบยืนยันสั้น ๆ พอ ไม่ต้องอ่านรายละเอียดซ้ำ",
			}, nil
		}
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
			// Deterministic override: if the tenant's date was a relative phrase
			// the 30B mis-parses, use the server-resolved value instead.
			if intendedDate != "" && intendedDate != rawDate {
				log.Printf("ai: overrode move-out date (model=%q → resolved=%q) apartment=%s line=%s",
					rawDate, intendedDate, apartmentID.Hex(), lineUserID)
				rawDate = intendedDate
			}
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

			// Maintenance / repair requests.
			if h.Maintenance != nil && (typeFilter == "" || typeFilter == "all" || typeFilter == "maintenance") {
				reqs, merr := h.Maintenance.ListByLineUser(ctx, apartmentID, lineUserID, statusFilter, limit)
				if merr != nil {
					return nil, fmt.Errorf("query maintenance failed: %w", merr)
				}
				for _, mr := range reqs {
					summary := "แจ้งซ่อม: " + mr.Description
					if mr.Category != "" {
						summary = "แจ้งซ่อม (" + mr.Category + "): " + mr.Description
					}
					row := map[string]interface{}{
						"requestId":    mr.ID.Hex(),
						"type":         "maintenance",
						"typeLabel":    "คำขอแจ้งซ่อม",
						"status":       string(mr.Status),
						"summary":      summary,
						"createdAtISO": mr.CreatedAt.Format("2006-01-02 15:04"),
						"imageCount":   mr.ImageCount,
						"canCancel":    false,
					}
					if mr.OwnerNote != "" {
						row["ownerNote"] = mr.OwnerNote
					}
					items = append(items, row)
				}
			}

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
			if intendedDate != "" && intendedDate != rawDate {
				log.Printf("ai: overrode due-date change (model=%q → resolved=%q) apartment=%s line=%s",
					rawDate, intendedDate, apartmentID.Hex(), lineUserID)
				rawDate = intendedDate
			}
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

			// Per-apartment quota: only APPROVED changes consume it, so a
			// rejected tenant may ask again — but once the owner has granted
			// the month's limit, refuse with a penalty-aware explanation.
			limit := 1
			var aptPenaltyPerDay float64
			aptPenaltyEnabled := true
			if h.Apartments != nil {
				if apt, aerr := h.Apartments.GetOwned(ctx, ownerID, apartmentID); aerr == nil && apt != nil {
					limit = apt.EffectiveDueDateChangeLimit()
					aptPenaltyPerDay = apt.PenaltyPerDay
					aptPenaltyEnabled = apt.PenaltyEnabled
				}
			}
			penaltyPerDay := bill.PenaltyPerDay
			penaltyOn := bill.PenaltyEnabled
			if penaltyPerDay == 0 {
				penaltyPerDay = aptPenaltyPerDay
				penaltyOn = aptPenaltyEnabled
			}
			penaltyNote := ""
			if penaltyOn && penaltyPerDay > 0 {
				penaltyNote = fmt.Sprintf(" และหากชำระหลังวันครบกำหนด (%s) จะมีค่าปรับวันละ %.0f บาท",
					formatThaiDateString(bill.DueDate), penaltyPerDay)
			}
			if limit == 0 {
				return map[string]interface{}{
					"error": "due_date_change_disabled",
					"hint": "หอพักนี้ปิดรับคำขอเลื่อนวันชำระ — แจ้งผู้เช่าอย่างสุภาพว่าไม่สามารถขอเลื่อนได้" +
						penaltyNote + " หากเดือดร้อนจริงให้ติดต่อผู้จัดการหอโดยตรง",
				}, nil
			}
			if approved, cerr := h.DueDateRequests.CountApprovedForPeriod(
				ctx, ownerID, roomID, bill.Year, bill.Month); cerr == nil && approved >= int64(limit) {
				return map[string]interface{}{
					"error":         "limit_reached",
					"approvedUsed":  approved,
					"monthlyLimit":  limit,
					"currentDue":    bill.DueDate,
					"penaltyPerDay": penaltyPerDay,
					"hint": fmt.Sprintf("เดือนนี้ได้รับอนุมัติเลื่อนวันชำระครบ %d ครั้งแล้ว ไม่สามารถขอเพิ่มได้", limit) +
						" — แจ้งผู้เช่าอย่างสุภาพ" + penaltyNote,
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

	// ─── create_maintenance_request (gated write) ──────────────────────
	// Tenant reports a repair issue. Same 2-step confirm as move-out; any
	// photos the tenant just sent (orphans within the window) are linked.
	if h.Maintenance != nil {
		declarations = append(declarations, helpers.LLMFunctionDeclaration{
			Name: "create_maintenance_request",
			Description: "บันทึกคำขอแจ้งซ่อม/แจ้งปัญหาในห้องของผู้เช่า เป็นสถานะ 'รอเจ้าของหอดำเนินการ'. " +
				"⚠️ เรียกเฉพาะหลังผู้เช่ายืนยันแล้ว (พิมพ์ 'ยืนยัน', 'ใช่', 'ตกลง'). " +
				"ห้ามเรียกในครั้งแรกที่ผู้เช่าเล่าปัญหา — ต้องสรุปและถามยืนยันก่อนเสมอ. " +
				"รูปภาพที่ผู้เช่าเพิ่งส่งมาจะถูกแนบให้อัตโนมัติ",
			Parameters: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"description": map[string]interface{}{
						"type":        "string",
						"description": "สรุปปัญหาที่ผู้เช่าแจ้ง เช่น 'แอร์ไม่เย็น', 'ท่อใต้อ่างล้างจานรั่ว'",
					},
					"category": map[string]interface{}{
						"type":        "string",
						"description": "หมวดสั้นๆ ภาษาไทย: ไฟฟ้า / ประปา / แอร์ / เฟอร์นิเจอร์ / อินเทอร์เน็ต / อื่นๆ",
					},
				},
				"required": []string{"description"},
			},
		})

		handlers["create_maintenance_request"] = func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
			desc, _ := args["description"].(string)
			desc = strings.TrimSpace(desc)
			if desc == "" {
				return map[string]interface{}{
					"error": "missing_description",
					"hint":  "ขอให้ผู้เช่าอธิบายปัญหาที่ต้องการแจ้งซ่อมก่อน",
				}, nil
			}
			category, _ := args["category"].(string)
			req := &models.MaintenanceRequest{
				OwnerID:     ownerID,
				ApartmentID: apartmentID,
				RoomID:      roomID,
				RoomNumber:  room.Number,
				TenantName:  room.TenantName,
				TenantPhone: room.TenantPhone,
				LineUserID:  lineUserID,
				Source:      "line_ai",
				Category:    strings.TrimSpace(category),
				Description: desc,
			}
			saved, err := h.Maintenance.Create(ctx, req)
			if err != nil {
				return nil, fmt.Errorf("save failed: %w", err)
			}

			// Link any photos the tenant sent before describing the issue.
			imagesAttached := 0
			if h.MaintenanceImages != nil {
				n, lErr := h.MaintenanceImages.LinkOrphans(ctx, apartmentID, lineUserID, saved.ID, time.Now().Add(-maintenanceOrphanLinkWindow))
				if lErr != nil {
					log.Printf("maintenance link-orphans error apartment=%s line=%s: %v", apartmentID.Hex(), lineUserID, lErr)
				} else if n > 0 {
					imagesAttached = n
					if incErr := h.Maintenance.IncImageCount(ctx, saved.ID, n); incErr != nil {
						log.Printf("maintenance image-count error req=%s: %v", saved.ID.Hex(), incErr)
					}
				}
			}

			go h.notifyOwnerOfNewMaintenance(apartmentID, saved, imagesAttached)

			return map[string]interface{}{
				"status":         "saved",
				"requestId":      saved.ID.Hex(),
				"imagesAttached": imagesAttached,
				"nextStep":       "เจ้าของหอจะได้รับการแจ้งและดำเนินการ. ถ้ายังไม่ได้แนบรูป บอกผู้เช่าว่าส่งรูปประกอบเพิ่มได้",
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

// notifyOwnerOfNewMaintenance pushes a LINE message to the apartment owner
// when a tenant files a maintenance request, so they don't have to refresh
// the dashboard. Best-effort: failures are logged, the request is saved.
func (h *LineAIHandler) notifyOwnerOfNewMaintenance(
	apartmentID bson.ObjectID,
	req *models.MaintenanceRequest,
	imagesAttached int,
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
		return
	}

	tenantName := strings.TrimSpace(req.TenantName)
	if tenantName == "" {
		tenantName = "ผู้เช่า"
	}
	categoryLine := ""
	if c := strings.TrimSpace(req.Category); c != "" {
		categoryLine = "\n- ประเภท: " + c
	}
	photoLine := ""
	if imagesAttached > 0 {
		photoLine = fmt.Sprintf("\n- รูปแนบ: %d รูป", imagesAttached)
	}
	text := fmt.Sprintf(
		"🛠️ มีการแจ้งซ่อมใหม่จากผู้เช่า\n\n"+
			"- ห้อง: %s\n"+
			"- ผู้เช่า: %s\n"+
			"- เรื่อง: %s%s%s\n\n"+
			"กรุณาตรวจสอบและดำเนินการในแดชบอร์ด (หน้าคำขอจากผู้เช่า)",
		req.RoomNumber, tenantName, req.Description, categoryLine, photoLine,
	)

	client := helpers.NewLineClient(token)
	if err := client.Push(ctx, ownerLineID, []helpers.LineMessage{helpers.LineTextMessage(text)}); err != nil {
		log.Printf("notify owner (maintenance) failed: apartment=%s owner_line=%s err=%v",
			apartmentID.Hex(), ownerLineID, err)
	}
}

// ensure compile dep so log imports don't go unused if tweaked later
var _ = models.Bill{}

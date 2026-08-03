package controllers

import (
	"context"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/models"
)

// routingCase drives one tenant message through the REAL routing decisions:
//   - deferToModel: action/flow → model, guards hands-off
//   - templatedLookup: pre-LLM template answer (only when NOT deferred)
type routingCase struct {
	msg  string
	want string // "defer" | "template" | "model" (no template, guards may apply)
	note string
}

func runRoutingCases(t *testing.T, cases []routingCase) {
	t.Helper()
	price := int64(3000)
	room := &models.Room{Number: "310", Deposit: 5000, KeyCards: 1, RoomPrice: &price, BackupCode: "8899"}
	apartment := &models.Apartment{Name: "เอ็มเฮ้าส์", Address: "99 หมู่ 12 อุดรธานี", MonthlyRate: 3500}
	h := &LineAIHandler{} // Bills nil → bill-scoped templates defer (fine here)

	for _, c := range cases {
		t.Run(c.msg, func(t *testing.T) {
			deferred := deferToModel(c.msg)
			ans, templated := "", false
			if !deferred {
				ans, templated = h.templatedLookup(context.Background(),
					bson.NewObjectID(), bson.NewObjectID(), c.msg, room, apartment, nil)
			}
			got := "model"
			if deferred {
				got = "defer"
			} else if templated {
				got = "template"
			}
			if got != c.want {
				t.Errorf("%q → %s (want %s) [%s] template=%q", c.msg, got, c.want, c.note, ans)
			}
			// The invariant that caused the production bug: a deferred message
			// must NEVER be answerable by the rent template NOR let the rent
			// guard fire (deferToModel is the same gate the guards use).
			if c.want == "defer" && !deferred && rentAsked(c.msg) {
				t.Errorf("%q: not deferred AND reads as a rent ask — the guard-rewrite bug is live again", c.msg)
			}
		})
	}
}

// Correctly-spelled action messages: every one must defer.
func TestRoutingScenarios_Actions(t *testing.T) {
	runRoutingCases(t, []routingCase{
		{"เลื่อนวันจ่ายค่าห้องเป็นวันที่11", "defer", "the exact production message"},
		{"ขอเลื่อนจ่ายค่าเช่าเป็นวันที่ 15 ได้ไหม", "defer", "postpone with ค่าเช่า"},
		{"เดือนนี้ขอจ่ายช้าหน่อยนะคะ", "defer", "late-pay phrasing"},
		{"ขอผ่อนผันค่าห้องเดือนนี้", "defer", "ผ่อนผัน + ค่าห้อง"},
		{"ขอขยายเวลาจ่ายบิลหน่อยครับ", "defer", "ขยายเวลา"},
		{"ขอเวลาอีก 3 วันจะจ่ายค่าห้อง", "defer", "ขอเวลา + ค่าห้อง"},
		{"แจ้งซ่อมแอร์ห้อง 310 หน่อยค่ะ", "defer", "maintenance, own room"},
		{"แอร์เสียครับ", "defer", "maintenance short"},
		{"น้ำรั่วในห้องน้ำ", "defer", "maintenance leak"},
		{"หลอดไฟหน้าห้องไม่ติด", "defer", "maintenance light"},
		{"ประตูพัง เปิดไม่ได้", "defer", "maintenance door — must not hit door-code template"},
		{"ส้วมอุดตันค่ะ", "defer", "maintenance clog"},
		{"จะย้ายออกสิ้นเดือนนี้", "defer", "move-out"},
		{"ขอคืนห้องเดือนหน้า", "defer", "move-out คืนห้อง"},
		{"ไม่เช่าต่อแล้วครับ", "defer", "move-out no-renew"},
		{"ยกเลิกคำขอเลื่อนจ่ายที่ส่งไป", "defer", "cancel request"},
		{"ขอดูคำขอที่ค้างอยู่", "defer", "view requests"},
		{"ขอคุยกับเจ้าของหอ", "defer", "handoff"},
		{"ไม่อยากคุยกับบอท ขอคนจริง", "defer", "handoff"},
		{"ค่าห้องเดือนนี้เท่าไหร่ แล้วขอเลื่อนจ่ายได้ไหม", "defer", "compound lookup+action → model handles both"},
	})
}

// TYPO'D action messages: tone marks dropped, เเ for แ, wrong tone marks —
// the typo-normalized defer list must still catch every one.
func TestRoutingScenarios_ActionTypos(t *testing.T) {
	runRoutingCases(t, []routingCase{
		{"เลือนวันจ่ายค่าห้องเป็นวันที่11", "defer", "เลื่อน missing ไม้เอก — the trap message, typo'd"},
		{"ขอเลือนจ่ายคาห้องหน่อย", "defer", "เลื่อน + ค่า both stripped"},
		{"เเจ้งซ่อมเเอร์หน่อยครับ", "defer", "เเ typed for แ"},
		{"แจ้งซ้อมประตูห้องน้ำ", "defer", "ซ่อม with wrong tone mark"},
		{"เเจ้งซ้อมไฟหนาหอง", "defer", "both typos at once"},
		{"ยายออกสิ้นเดือนนี้ครับ", "defer", "ย้ายออก missing ไม้โท"},
		{"จะยายออกเดือนหน้า", "defer", "ย้ายออก typo"},
		{"ขอจายชาหน่อยเดือนนี้", "defer", "จ่ายช้า fully stripped"},
		{"คืนหองสิ้นเดือน", "defer", "คืนห้อง missing ไม้โท"},
		{"เลิกเชาแล้วครับ", "defer", "เลิกเช่า missing ไม้เอก"},
		{"ขอผอนผันคาหองเดือนนี้", "defer", "ผ่อนผัน + ค่าห้อง stripped"},
	})
}

// Plain value lookups: must NOT defer — the template answers (or the model
// with guards active for typo'd ones the template can't safely read).
func TestRoutingScenarios_Lookups(t *testing.T) {
	runRoutingCases(t, []routingCase{
		{"ค่าห้องเดือนละเท่าไหร่", "template", "rent lookup"},
		{"ค่าเช่าเท่าไรครับ", "template", "rent lookup"},
		{"มัดจำเท่าไหร่", "template", "deposit lookup"},
		{"รหัสประตูอะไรนะ", "template", "door code lookup"},
		{"ที่อยู่หอส่งของอะไรคะ", "template", "address lookup"},
		{"มีคีย์การ์ดกี่ใบ", "template", "keycard lookup"},
		{"ค่าน้ำหน่วยละเท่าไหร่", "model", "rate lookup — nil billTemplate here, so falls to model"},
		{"สวัสดีค่ะ", "model", "greeting — nothing matches"},
		{"ขอบคุณครับ", "model", "thanks"},
		// Lookups whose words could collide with stripped action patterns:
		{"ค่าน้ำห้องครัวคิดยังไง", "model", "ครัว contains รัว — must NOT defer (รั่ว excluded from norm); ยังไง → reasoning → model"},
		{"เดือนหน้าค่าห้องเท่าไหร่", "template", "เดือน must not read as เลือน"},
	})
}

// TestRoutingScenarios_Generated pins the reviewed routing for 70 generated
// tenant messages (LLM-authored: realistic phrasings + typos + adversarial
// near-collisions for the tone-stripped matcher). Route meanings:
//
//	defer    — action/flow → model, templates + lookup guards hands-off
//	model    — no template matched; model answers (guards may protect)
//	template — pre-LLM template answer
//
// Over-deferring smalltalk that contains action-lookalikes (ซอมบี้, คุณยาย
// ออกไป, เลิกเช้า, ฝนตกรัวๆ …) is ACCEPTED: the model is the default smart
// path and answers those fine. The direction that must never regress is an
// action message reaching a template or a guard rewrite.
func TestRoutingScenarios_Generated(t *testing.T) {
	runRoutingCases(t, []routingCase{
		{"ขอเลื่อนวันจ่ายค่าห้องเป็นวันที่ 10 ได้ไหมครับ", "defer", "Clean spelling; postpone request that mentions ค่าห้อง — the production trap where the template answered re..."},
		{"เลือนจ่ายค่าห้องหน่อยได้มั้ยคะ เงินเดือนออกช้า", "defer", "Typo: เลือน missing tone mark (should be เลื่อน); mentions ค่าห้อง in passing — must NOT be answered as a r..."},
		{"เดือนนี้ขอจายชาหน่อยนะครับ ติดธุระด่วน", "defer", "Typo: จายชา missing tone marks (จ่ายช้า); short LINE-style late-payment request."},
		{"ขอผ่อนผันค่าเช่าเดือนนี้หน่อยครับ พอดีเงินยังไม่เข้า", "defer", "Clean spelling; ผ่อนผัน keyword, mentions ค่าเช่า in passing — rent-lookup trap."},
		{"ยังไม่มีเงินจ่ายคาหองเลยค่ะ ขอเวลาถึงสิ้นเดือนได้ไหม", "defer", "Typo: คาหอง missing tone marks (ค่าห้อง); 'no money, need time' phrasing plus rent-word trap."},
		{"ขอจ่ายวันที่ 15 ได้ปะ", "defer", "Very short informal message (ได้ปะ); ขอจ่ายวันที่ X pattern with a specific date."},
		{"เลื่นวันจ่ายเป็นศุกร์หน้าได้มั้ย", "defer", "Typo: เลื่น missing vowel อ (เลื่อน); relative date ศุกร์หน้า exercises Thai date resolution."},
		{"ขอขยายเวลาจ่ายค่าห้องอีก 5 วันครับ", "defer", "Clean spelling; ขยายเวลา keyword plus ค่าห้อง mention — rent-lookup trap."},
		{"พี่คะ หนูขอเลือนจ่ายค้าห้องไปวันที่ 12 นะคะ เงินเดือนออกวันที่ 10", "defer", "Two typos: เลือน missing tone mark and ค้าห้อง wrong tone mark (ค่าห้อง); longer polite message with explic..."},
		{"เดือนนี้จ่ายช้าหน่อยนะคับ ประมาณวันที่ 8", "defer", "Typo: คับ for ครับ (very common LINE shortening); informs of late payment with a date."},
		{"ขอเลื่อนนจ่ายค่าเช่าไปอีกอาทิตย์นึงได้ไหมครับ พอดีต้องจ่ายค่าเทอมน้องก่อน", "defer", "Typo: doubled น in เลื่อนน; mentions ค่าเช่า in passing plus a reason — rent-lookup trap."},
		{"ผ่อนผันหน่อยได้มั้ยครับเดือนนี้ ยังไม่มีตัง จะจ่ายให้ภายในวันที่ 20", "defer", "Informal ตัง (สตางค์) slang, no-spaces run-on start; promise-to-pay-by-date flow."},
		{"แจ้งซ่อมครับ แอร์ห้อง 204 ไม่เย็นเลย", "defer", "Clean spelling; canonical แจ้งซ่อม + แอร์เสีย report with room number."},
		{"เเจ้งซ่อมหน่อยค่ะ น้ำรั่วในห้องน้ำ", "defer", "Typo: เเ (two เ) typed instead of แ in เเจ้งซ่อม — extremely common Thai keyboard error."},
		{"เเอร์เสียค่ะ เปิดเเล้วมีเเต่ลมร้อนออกมา", "defer", "Typo: เเ instead of แ in three words (เเอร์, เเล้ว, เเต่); aircon-broken report without the word แจ้งซ่อม."},
		{"หลอดไฟขาดครับ ห้องน้ำมืดมาก", "defer", "Clean spelling; short bulb-out report — maintenance intent without แจ้งซ่อม keyword."},
		{"แจ้งซ้อมประตูหน่อยครับ ล็อคไม่ได้", "defer", "Typo: แจ้งซ้อม wrong tone mark (mai tho instead of mai ek, should be แจ้งซ่อม); door lock broken."},
		{"ส้วมตันคับ กดน้ำไม่ลง ช่วยมาดูหน่อย", "defer", "Typo: คับ for ครับ; clogged toilet report, urgent informal tone."},
		{"นำรัวจากเพดานห้องค่ะ ไหลลงมาเปียกที่นอนเลย", "defer", "Typo: นำรัว missing tone marks (น้ำรั่ว); ceiling leak with damage detail."},
		{"แจ้งซ่มแอร์หน่อยครับ น้ำหยดใส่หัวเตียง", "defer", "Typo: แจ้งซ่ม missing vowel อ (แจ้งซ่อม); aircon dripping report."},
		{"ประตูพังค่ะ บิดลูกบิดแล้วไม่หมุน เข้าห้องไม่ได้ ช่วยด่วนเลยนะคะ", "defer", "Clean spelling; longer polite urgent report — locked out, broken knob."},
		{"ปั๊มน้ำเสียหรือเปล่าคะ น้ำไม่ไหลเลยตั้งแต่เช้า ฝากช่างมาดูหน่อยนะคะ", "defer", "Clean spelling; phrased as a question but is really a repair request — must not be template-answered."},
		{"หลอดไฟขาดด ซื้อมาเปลี่ยนเองหรือแจ้งทางหอครับ", "defer", "Typo: doubled final ด in ขาดด; asks a process question that needs the model, not a template."},
		{"เเจ้งซ่อมค่ะ ก๊อกน้ำปิดไม่สนิท น้ำหยดทั้งคืน กลัวค่าน้ำขึ้น", "defer", "Typo: เเ instead of แ; mentions ค่าน้ำ in passing — utility-price trap word inside a repair report."},
		{"ผมจะย้ายออกสิ้นเดือนนี้ครับ ต้องทำยังไงบ้าง", "defer", "Clean spelling; canonical move-out notice asking about process."},
		{"ยายออกสิ้นเดือนหน้าค่ะ แจ้งล่วงหน้าตรงนี้ได้เลยมั้ย", "defer", "Typo: ยายออก missing tone mark (ย้ายออก) — reads literally as 'grandma out'; classic Thai typo the router m..."},
		{"ขอแจ้งคืนห้องครับ ได้งานต่างจังหวัด", "defer", "Clean spelling; คืนห้อง phrasing for returning the room."},
		{"ไม่ต่อสัญญาแล้วนะคะ หมดสัญญาเดือนหน้าพอดี", "defer", "Clean spelling; non-renewal notice — move-out flow without ย้ายออก keyword."},
		{"จะเลิกเช่าแล้วคับ อยู่ถึงสิ้นเดือนนี้ แล้วค่ามัดจำจะได้คืนตอนไหน", "defer", "Typo: คับ; move-out action PLUS deposit question — the deposit mention must not trigger a bare มัดจำ templa..."},
		{"อยากยายออกก่อนหมดสัญญา ต้องเสียค่าอะไรมั้ยครับ", "defer", "Typo: ยายออก missing tone mark; early-termination question requiring reasoning about the lease."},
		{"แจ้งย้ายออกวันที่ 15 เดือนหน้านะครับ ฝากเช็คค่าห้องค้างด้วย", "defer", "Clean spelling; move-out notice with a specific date PLUS outstanding ค่าห้อง check — the ค่าห้อง mention i..."},
		{"หนูจะคืนหองสิ้นเดือนค่ะ", "defer", "Typo: คืนหอง missing tone mark (คืนห้อง); very short move-out notice."},
		{"ขอยกเลิกคำขอย้ายออกที่แจ้งไปเมื่อวานครับ เปลี่ยนใจแล้ว", "defer", "Clean spelling; cancel a previously submitted move-out request — pure flow action."},
		{"ยกเลิกแจ้งซ่อมแอร์ได้มั้ยคะ เดี๋ยวนี้เย็นปกติแล้ว", "defer", "Clean spelling; cancel a maintenance request — contains แจ้งซ่อม/แอร์ words but the intent is cancellation,..."},
		{"ขอดูคำขอที่ส่งไปหน่อยครับ ลืมว่าแจ้งอะไรไปบ้าง", "defer", "Clean spelling; view-my-requests flow — needs tool access to the tenant's request history, never a static t..."},
		{"ยกเลิกคำขอเลือนวันจ่ายที่ขอไปนะคะ พอดีเงินเข้าแล้ว จ่ายค่าห้องได้เลย", "defer", "Typo: เลือน missing tone mark; cancels a due-date-change request and mentions ค่าห้อง in passing — double t..."},
		{"ขอคุยกับเจ้าของหอหน่อยครับ เรื่องด่วน", "defer", "Clean spelling; explicit human-handoff request."},
		{"ไม่อยากคุยกับบอทอ่ะ ขอเบอร์เจ้าของหน่อย", "defer", "Informal อ่ะ particle, no-spaces style; bot-refusal plus contact request — must go to the model/handoff flow."},
		{"ติดต่อผู้ดูแลยังไงคะ มีเรื่องจะปรึกษาเกี่ยวกับค่าเชา", "defer", "Typo: ค่าเชา missing tone mark (ค่าเช่า); handoff request where the rent word appears in passing — must not..."},
		{"คุยกับคนจริงๆได้มั้ยคับ บอทตอบไม่ตรงคำถามเลย", "defer", "Typo: คับ for ครับ, no space before คับ; frustrated tenant asking for a real human."},
		{"คาหองเดือนนีเทาไหรคะ", "model", "Typo'd rent lookup with all tone marks omitted (คาหอง). เดือน shares the ือน tail with เลือน but lacks the ..."},
		{"มัดจําหองนีเทาไหรครับ", "model", "Deposit lookup typed with decomposed sara am (ํ + า in มัดจํา) and no tone marks. Clean — no action-pattern..."},
		{"รหัสประตูรั้วหน้าหออะไรนะครับ ลืมไปแล้ว", "model", "Door-code lookup. ประตูรั้ว (fence gate) strips to ประตูรัว which contains รัว — collides with the leak pat..."},
		{"มีครัวรวมให้ใช้ไหมคะ อยู่ชั้นไหน", "model", "Facility lookup. ครัว (kitchen) contains รัว as a substring — false hit on the leak pattern."},
		{"ขอบคุณรัวๆ เลยค่ะ ใจดีมาก", "model", "Pure thanks using the slang intensifier รัวๆ (rapid-fire thanks) — exact substring hit on รัว (leak)."},
		{"ฝนตกรัวๆ ทั้งวันเลย วันนี้ขออยู่ห้องนอนดูซีรีส์ค่ะ", "model", "Smalltalk about rain pattering (ฝนตกรัวๆ) — hits รัว, and rain context makes a naive leak-matcher doubly li..."},
		{"เมื่อกี้แวะจ่ายชานมไข่มุกร้านหน้าหอมา อร่อยมากค่ะ แนะนำ", "defer", "Smalltalk about paying for bubble milk tea. จ่ายชานม strips to จายชานม which contains จายชา — collides with..."},
		{"เมื่อคืนดูหนังซอมบี้จนตีสอง วันนี้ง่วงมากครับ ฮ่าๆ", "defer", "Smalltalk. ซอมบี้ (zombie) contains ซอม — collides with ซ่อม (repair). เมื่อคืนดู also contains คืน but not..."},
		{"หอเรามีซ้อมหนีไฟประจำปีไหมครับ", "defer", "Info lookup about the annual fire drill. ซ้อม (drill/practice) strips to ซอม — exact collision with the rep..."},
		{"มีประกาศชี้แจงซ้อมดับเพลิงอาทิตย์หน้าหรือเปล่าคะ", "defer", "Announcement lookup. ชี้แจงซ้อม strips to ชีแจงซอม which contains the full compound แจงซอม — worst-case col..."},
		{"ห้องนี้ซ้อมกีตาร์เบาๆ ได้ไหมคะ กลัวเสียงดังรบกวน", "defer", "House-rule lookup. ซ้อมกีตาร์ (practice guitar) hits ซอม, and เสียงดัง (loud sound) contains เสีย (broken) ..."},
		{"เลื่อนหาบิลเก่าในแชทไม่เจอเลย ยอดเดือนนี้เท่าไหร่ครับ", "defer", "Current-bill amount lookup. เลื่อน here means scroll (เลื่อนหาในแชท) — strips to เลือน, exact collision wit..."},
		{"เลื่อนขึ้นไปดูรูป QR แล้วมันเบลอ ขอยอดค่าห้องอีกทีค่ะ", "defer", "Bill-amount re-ask. เลื่อนขึ้น (scroll up) strips to เลือนขึน — hits เลือน (postpone) though nothing is bei..."},
		{"รูปบิลเลือนมาก อ่านตัวเลขไม่ออก ค่าน้ำกี่บาทคะ", "defer", "Water-charge lookup. เลือน is a real toneless Thai word meaning blurry/faded — identical string to stripped..."},
		{"วันนี้พาคุณยายออกไปหาหมอทั้งวัน เพิ่งเห็นข้อความค่ะ ยอดบิลเท่าไหร่คะ", "defer", "Bill lookup. คุณยายออกไป (took grandma out) contains the full ยายออก — collides with ย้ายออก (move out)."},
		{"รูปในแชทกดขยายออกมาแล้วแตก เลขบัญชีโอนค่าห้องเลขอะไรคะ", "defer", "Bank-account lookup. ขยายออก (zoom out/enlarge) contains ยายออก — false hit on move-out."},
		{"ยายฝากถามว่าค่าไฟหน่วยละกี่บาทคะ", "model", "Electric-rate lookup. ยาย (grandma) alone is a near-miss — matcher must require the full ยายออก, not just ย..."},
		{"ผมมาจากพังงาครับ อยากรู้ว่าค่าประกันห้องเท่าไหร่", "defer", "Deposit lookup. พังงา (Phang Nga province) contains พัง — collides with the broken-item pattern."},
		{"อาทิตย์หน้ากลับบ้านที่พังงาครับ ตื่นเต้นมาก ไม่ได้กลับไปนานแล้ว", "defer", "Pure smalltalk. พังงา again contains พัง; nothing is broken and no action is requested."},
		{"อยู่คนเดียวตามลำพังก็เหงาเหมือนกันครับ ฮ่าๆ สวัสดีครับ", "defer", "Smalltalk. ลำพัง (alone) contains พัง — false hit on broken."},
		{"ที่หอผ่อนผันให้เลี้ยงแมวไหมคะ หรือห้ามเด็ดขาด", "defer", "Pet-policy lookup. Uses ผ่อนผัน (grant leniency) about pets, not payment — exact string hit on the ผอนผัน p..."},
		{"ต้องเสียค่าส่วนกลางเพิ่มไหมคะ หรือรวมในค่าห้องแล้ว", "defer", "Fee lookup. เสีย here means to pay (เสียค่า...) — exact collision with เสีย (broken)."},
		{"เสียดายจังลืมจดเลขมิเตอร์ เดือนนี้น้ำกี่หน่วยคะ", "defer", "Meter-units lookup. เสียดาย (what a pity) contains เสีย — false hit on broken. เดือน is the clean near-miss..."},
		{"ปิดเสียงแจ้งเตือนไลน์ไว้เลยพลาดบิล ยอดเดือนนี้เท่าไหร่ครับ", "defer", "Bill lookup. เสียง (sound) contains เสีย, and แจ้งเตือน strips to แจงเตือน — near-miss on แจงซอม (only แจง ..."},
		{"ขอโทษที่ทำให้เสียเวลานะคะ ขอบคุณมากๆ ค่ะ", "defer", "Polite thanks. เสียเวลา (waste time) contains เสีย; เวลา appears but without ขอ directly preceding, so ขอเว..."},
		{"ขอเวลาทำการของออฟฟิศหอหน่อยครับ เปิดกี่โมง", "defer", "Office-hours lookup. ขอ + เวลาทำการ (asking FOR the business hours) contains ขอเวลา verbatim — collides wit..."},
		{"ค่าปรับกรณีจ่ายช้าคิดวันละเท่าไหร่คะ ถามไว้เฉยๆ ค่ะ", "defer", "Late-fee RATE lookup — a plain value question, not a request to pay late, yet contains จ่ายช้า → จายชา verb..."},
		{"วันนี้ทำงานเลิกเช้า เลยแวะมาถามว่าค่าน้ำหน่วยละเท่าไหร่ครับ", "defer", "Water-rate lookup. เลิกเช้า (got off work early) strips to เลิกเชา — exact collision with เลิกเช่า (termina..."},
		{"เมื่อคืนห้องข้างๆ เปิดเพลงดังมากเลยค่ะ หอมีกฎเรื่องเสียงไหมคะ", "defer", "House-rule lookup. เมื่อคืนห้อง strips to เมือคืนหอง containing the full คืนหอง (return room), plus เสียง c..."},
		{"เห็นในกลุ่มว่างานลอยกระทงหน้าหอถูกยกเลิก จริงหรือเปล่าคะ", "defer", "Event-news smalltalk/confirmation. Contains ยกเลิก verbatim, but about a festival being cancelled — not a t..."},
	})
}

package controllers

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// LineUserController owns:
//   - listing/unlinking LINE users per apartment
//   - generating link codes for rooms
//   - sending bills (monthly + move-in) to a tenant's LINE
//   - broadcasting a free-form message to all linked tenants of an apartment
//
// PRIVACY INVARIANT — bill-send: the recipient is always derived server-side
// from billID → roomID → apartment_line_user (linked, not unfollowed). The
// client never names the LINE user. This guarantees a tenant only ever sees
// bills for their own room.
type LineUserController struct {
	Settings    *repositories.ApartmentLineSettingsRepository
	Users       *repositories.ApartmentLineUserRepository
	Codes       *repositories.RoomLineLinkCodeRepository
	Attachments *repositories.BillAttachmentRepository
	Apartments  *repositories.ApartmentRepository
	Rooms       *repositories.RoomRepository
	Bills       *repositories.BillRepository
	MoveInBill  *repositories.MoveInBillRepository
	JWTSecret   string
	BaseURL     string
	// Templates + Accounts + CreditsTx power the credit charge on sending a bill
	// to LINE (1 credit, or 2 when the apartment has slip auto-verify enabled).
	// Accounts is the owner-account repo (distinct from Users above, which is
	// the LINE-users repo). Wired from main.go after construction. When any is
	// nil the charge is skipped so the controller still works in isolation.
	Templates *repositories.BillTemplateRepository
	Accounts  *repositories.UserRepository
	CreditsTx *repositories.CreditTransactionRepository
	// ServiceCfg supplies the LINE-send credit cost (admin-configurable). When
	// nil it falls back to 1 / 2 (the historical defaults).
	ServiceCfg *repositories.ServiceConfigRepository
	// Authz is the multi-user chokepoint. When set, resolveApartment
	// allows Owner / CoOwner / Manager access. When nil it falls back
	// to legacy owner-only. Wired from main.go after construction.
	Authz *helpers.ApartmentAuthz
	// LeaseContracts powers POST /lease-contracts/{id}/send-line. Wired from
	// main.go; nil disables the endpoint (404 via route guard).
	LeaseContracts *repositories.LeaseContractRepository
	// MoveOutBill powers POST /move-out-bills/{billId}/send-line. Wired from
	// main.go after construction.
	MoveOutBill *repositories.MoveOutBillRepository
}

func NewLineUserController(
	settings *repositories.ApartmentLineSettingsRepository,
	users *repositories.ApartmentLineUserRepository,
	codes *repositories.RoomLineLinkCodeRepository,
	attachments *repositories.BillAttachmentRepository,
	apartments *repositories.ApartmentRepository,
	rooms *repositories.RoomRepository,
	bills *repositories.BillRepository,
	moveInBill *repositories.MoveInBillRepository,
	jwtSecret string,
	baseURL string,
) *LineUserController {
	return &LineUserController{
		Settings:    settings,
		Users:       users,
		Codes:       codes,
		Attachments: attachments,
		Apartments:  apartments,
		Rooms:       rooms,
		Bills:       bills,
		MoveInBill:  moveInBill,
		JWTSecret:   jwtSecret,
		BaseURL:     baseURL,
	}
}

// ─── GET /apartments/{apartmentId}/line-users ───────────────────────────────

func (c *LineUserController) List(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	users, err := c.Users.ListByApartment(ctx, ownerID, apartmentID)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดรายชื่อผู้ใช้ LINE ไม่สำเร็จ", "list_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"users": users})
}

// ─── DELETE /apartments/{apartmentId}/line-users/{id}/link ──────────────────

// PauseAI — POST /api/apartments/{apartmentId}/line-users/{id}/pause-ai
//
// Sets the per-LINE-user AI pause flag so the webhook stops routing
// free-text messages from this user to the AI handler. Owner uses this
// to take over a chat in the LINE OA Manager app.
//
// Body: { "hours": 4 }  — optional; defaults to 4 hours, capped at 168 (7 days).
func (c *LineUserController) PauseAI(w http.ResponseWriter, r *http.Request) {
	ownerID, _, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสไม่ถูกต้อง", "invalid_id")
		return
	}

	var req struct {
		Hours int `json:"hours"`
	}
	_ = helpers.DecodeJSON(r, &req) // body is optional
	hours := req.Hours
	if hours <= 0 {
		hours = 4
	}
	if hours > 168 {
		hours = 168
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	until := time.Now().Add(time.Duration(hours) * time.Hour)
	user, err := c.Users.SetAIPauseByID(ctx, ownerID, id, until)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบผู้ใช้", "not_found")
			return
		}
		helpers.WriteError(w, http.StatusInternalServerError, "หยุด AI ไม่สำเร็จ", "pause_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"user": user})
}

// ResumeAI — DELETE /api/apartments/{apartmentId}/line-users/{id}/pause-ai
//
// Clears the pause flag — AI resumes replying to this user immediately.
func (c *LineUserController) ResumeAI(w http.ResponseWriter, r *http.Request) {
	ownerID, _, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสไม่ถูกต้อง", "invalid_id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	user, err := c.Users.ClearAIPauseByID(ctx, ownerID, id)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบผู้ใช้", "not_found")
			return
		}
		helpers.WriteError(w, http.StatusInternalServerError, "เปิด AI ไม่สำเร็จ", "resume_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (c *LineUserController) Unlink(w http.ResponseWriter, r *http.Request) {
	ownerID, _, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	id, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสไม่ถูกต้อง", "invalid_id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	if err := c.Users.UnlinkRoom(ctx, ownerID, id); err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบผู้ใช้", "not_found")
			return
		}
		helpers.WriteError(w, http.StatusInternalServerError, "ยกเลิกการเชื่อมโยงไม่สำเร็จ", "unlink_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ─── POST /apartments/{apartmentId}/rooms/{roomId}/line-link-code ───────────
// Generates (or reuses) a 6-digit code the tenant types into the bot to bind
// their LINE user record to this room. Rotates if `force=true`.
// GenerateOwnerLinkCode issues the apartment's OWNER link code.
//
// Replaces the old "pick your account out of the LINE-users table and press
// ตั้งเป็นเจ้าของ" flow, which only worked once the owner had already messaged
// the bot AND required them to recognise their own opaque LINE user id among
// everyone else's. Sending a code from their own phone proves control of that
// account directly — the same proof the tenant flow already uses.
//
// GET returns the existing code (so reopening the dialog shows the same one);
// ?force=1 rotates it.
func (c *LineUserController) GenerateOwnerLinkCode(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	force := r.URL.Query().Get("force") == "1"
	if !force {
		if existing, _ := c.Codes.GetActiveOwnerCode(ctx, ownerID, apartmentID); existing != nil {
			helpers.WriteJSON(w, http.StatusOK, map[string]any{"code": existing})
			return
		}
	}

	code, err := helpers.GenerateLinkCode()
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "สร้างรหัสไม่สำเร็จ", "code_failed")
		return
	}
	doc := &models.RoomLineLinkCode{
		OwnerID:     ownerID,
		ApartmentID: apartmentID,
		Kind:        models.LinkCodeOwner,
		Code:        code,
		// Same ~no-expiry horizon as room codes; rotation is explicit.
		ExpiresAt: time.Now().UTC().AddDate(100, 0, 0),
	}
	if err := c.Codes.ReplaceOwnerCode(ctx, doc); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "บันทึกรหัสไม่สำเร็จ", "code_save_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusCreated, map[string]any{"code": doc})
}

func (c *LineUserController) GenerateLinkCode(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	roomID, ok := parseObjectIDPath(r, "roomId")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสห้องไม่ถูกต้อง", "invalid_id")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	room, err := c.Rooms.GetOwned(ctx, ownerID, roomID)
	if err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบห้องนี้", "room_not_found")
		return
	}
	if room.ApartmentID != apartmentID {
		helpers.WriteError(w, http.StatusBadRequest, "ห้องไม่ได้อยู่ในหอพักนี้", "room_apartment_mismatch")
		return
	}

	force := r.URL.Query().Get("force") == "1"

	if !force {
		if existing, _ := c.Codes.GetActiveByRoom(ctx, ownerID, apartmentID, roomID); existing != nil {
			helpers.WriteJSON(w, http.StatusOK, map[string]any{"code": existing})
			return
		}
	}

	code, err := helpers.GenerateLinkCode()
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "สร้างรหัสไม่สำเร็จ", "code_failed")
		return
	}
	// Codes are good for ~100 years — effectively no expiry. Owner
	// controls invalidation explicitly: generating with force=1 rotates
	// the code, and the tenant-turnover sweep in RoomController.Update
	// wipes the code when the room changes hands. The TTL index on
	// expires_at is left in place but never fires at this horizon.
	expires := time.Now().UTC().AddDate(100, 0, 0)
	doc := &models.RoomLineLinkCode{
		OwnerID:     ownerID,
		ApartmentID: apartmentID,
		RoomID:      roomID,
		RoomNumber:  room.Number,
		Code:        code,
		ExpiresAt:   expires,
	}
	if err := c.Codes.Replace(ctx, doc); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "บันทึกรหัสไม่สำเร็จ", "code_save_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusCreated, map[string]any{"code": doc})
}

// ─── POST /apartments/{apartmentId}/line-broadcast ──────────────────────────
// Sends a free-text message to every LINE user linked to a room in this
// apartment. Never sends per-room data.
type broadcastRequest struct {
	Text string `json:"text"`
}

func (c *LineUserController) Broadcast(w http.ResponseWriter, r *http.Request) {
	ownerID, apartmentID, ok := c.resolveApartment(w, r)
	if !ok {
		return
	}
	var req broadcastRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณากรอกข้อความ", "empty_text")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	settings, err := c.Settings.GetByApartment(ctx, ownerID, apartmentID)
	if err != nil || settings.ChannelAccessToken == "" {
		helpers.WriteError(w, http.StatusBadRequest, "ยังไม่ได้ตั้งค่า LINE ของหอพักนี้", "no_settings")
		return
	}

	users, err := c.Users.ListLinkedByApartment(ctx, ownerID, apartmentID)
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดรายชื่อผู้ใช้ไม่สำเร็จ", "list_failed")
		return
	}
	if len(users) == 0 {
		helpers.WriteError(w, http.StatusBadRequest, "ยังไม่มีผู้เช่าที่เชื่อม LINE", "no_recipients")
		return
	}

	client := helpers.NewLineClient(settings.ChannelAccessToken)
	msg := []helpers.LineMessage{helpers.LineTextMessage(text)}

	sent := 0
	failed := 0
	for _, u := range users {
		if err := client.Push(ctx, u.LineUserID, msg); err != nil {
			failed++
			continue
		}
		sent++
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"sent": sent, "failed": failed})
}

// SendBillRequest is the body for the send-bill endpoints. Both attachments
// are optional — if omitted we fall back to a body-only Flex Message that
// links to the public bill view.
type SendBillRequest struct {
	// CustomMessage is the rendered text the owner wants to send alongside
	// the bill. If empty, server falls back to the apartment's saved
	// template (with placeholders substituted).
	CustomMessage string `json:"customMessage"`
	// ImageDataURL is a `data:image/png;base64,...` (or jpeg) URL produced by
	// the frontend via html2canvas. Optional.
	ImageDataURL string `json:"imageDataUrl"`
	// PDFDataURL is a `data:application/pdf;base64,...` URL produced by jsPDF.
	// Optional.
	PDFDataURL string `json:"pdfDataUrl"`
}

// sendLineCreditCost returns how many credits sending a bill costs for this
// apartment: 1 normally, 2 when slip auto-verify is enabled (the extra credit
// pre-pays for processing the tenant's slip reply). Best-effort — defaults to 1
// if the template can't be read.
func (c *LineUserController) sendLineCreditCost(
	ctx context.Context, ownerID, apartmentID bson.ObjectID,
) int {
	base, verified := 1, 2 // historical defaults
	if c.ServiceCfg != nil {
		if svc, err := c.ServiceCfg.Get(ctx); err == nil {
			base, verified = int(svc.LineSendCharge), int(svc.LineSendVerifiedCharge)
		}
	}
	if c.Templates != nil {
		if tpl, err := c.Templates.GetByApartment(ctx, ownerID, apartmentID); err == nil && tpl != nil && tpl.SlipVerifyEnabled {
			return verified
		}
	}
	return base
}

// chargeSplit records how a send-line charge was drawn across the two wallets, so
// a later unwind refunds each portion to its ORIGINAL wallet (free→free with its
// expiry, paid→paid). Zero value = nothing charged.
type chargeSplit struct {
	free, paid   int64
	freeExpireAt *time.Time
}

// chargeSendLine charges the apartment owner for sending a bill to LINE.
// Idempotent per bill (ref = sendline:<billID>) so a resend is free. Returns the
// cost, whether a credit was actually deducted this call, how the charge split
// across the wallets (for a later unwind), and — on failure — an HTTP status +
// Thai message + code for the caller to surface (status 402 means insufficient
// balance; the caller MUST NOT send in that case). status == 0 means "proceed".
func (c *LineUserController) chargeSendLine(
	ctx context.Context,
	ownerID, apartmentID, billID bson.ObjectID,
	roomNumber string,
) (amount int, charged bool, split chargeSplit, status int, msg, code string) {
	amount = c.sendLineCreditCost(ctx, ownerID, apartmentID)
	if c.Accounts == nil || c.CreditsTx == nil {
		return amount, false, split, 0, "", "" // charging disabled (legacy / tests)
	}

	ref := models.SendLineChargeRef(billID)
	already, err := c.CreditsTx.HasCharge(ctx, ownerID, ref)
	if err != nil {
		return amount, false, split, http.StatusInternalServerError, "ตรวจสอบเครดิตไม่สำเร็จ", "credit_check_failed"
	}
	if already {
		return amount, false, split, 0, "", "" // already paid to send this bill → free resend
	}

	now := time.Now().UTC()
	spend, err := c.Accounts.SpendCredits(ctx, ownerID, int64(amount), now)
	if errors.Is(err, repositories.ErrInsufficientCredit) {
		return amount, false, split, http.StatusPaymentRequired,
			fmt.Sprintf("เครดิตไม่พอสำหรับส่ง LINE (ใช้ %d เครดิต) กรุณาเติมเครดิต", amount),
			"insufficient_credit"
	}
	if err != nil {
		return amount, false, split, http.StatusInternalServerError, "หักเครดิตไม่สำเร็จ", "credit_charge_failed"
	}
	split = chargeSplit{free: spend.FreeSpent, paid: spend.PaidSpent, freeExpireAt: spend.FreeExpireAt}

	recErr := c.CreditsTx.Record(ctx, &models.CreditTransaction{
		UserID:       ownerID,
		Type:         models.CreditTxTypeCharge,
		Amount:       int64(-amount),
		BalanceAfter: spend.TotalAfter,
		Reason:       fmt.Sprintf("ส่งบิลห้อง %s ทาง LINE", roomNumber),
		Ref:          ref,
	})
	if recErr != nil {
		if refErr := c.Accounts.RefundSpend(ctx, ownerID, split.free, split.paid, split.freeExpireAt, now); refErr != nil {
			log.Printf("SENDLINE CREDIT UNWIND FAILED (record err): owner=%s ref=%s recErr=%v refundErr=%v",
				ownerID.Hex(), ref, recErr, refErr)
		}
		if repositories.IsDuplicateKey(recErr) {
			return amount, false, split, 0, "", "" // concurrent send already charged → free
		}
		return amount, false, split, http.StatusInternalServerError, "บันทึกเครดิตไม่สำเร็จ", "credit_record_failed"
	}
	return amount, true, split, 0, "", ""
}

// unwindSendLineCharge refunds a send-line charge to its original wallets and
// drops its ledger ref when the push fails after charging, so a retry charges
// correctly.
func (c *LineUserController) unwindSendLineCharge(
	ctx context.Context, ownerID, billID bson.ObjectID, split chargeSplit,
) {
	if c.Accounts == nil || c.CreditsTx == nil {
		return
	}
	ref := models.SendLineChargeRef(billID)
	refErr := c.Accounts.RefundSpend(ctx, ownerID, split.free, split.paid, split.freeExpireAt, time.Now().UTC())
	delErr := c.CreditsTx.DeleteCharge(ctx, ownerID, ref)
	if refErr != nil || delErr != nil {
		log.Printf("SENDLINE CREDIT UNWIND FAILED (push err): owner=%s ref=%s refundErr=%v deleteErr=%v",
			ownerID.Hex(), ref, refErr, delErr)
	}
}

// ─── POST /bills/{billId}/send-line ─────────────────────────────────────────
// PRIVACY: server-side recipient resolution.
func (c *LineUserController) SendMonthlyBill(w http.ResponseWriter, r *http.Request) {
	billID, ok := parseObjectIDPath(r, "billId")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสบิลไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, bill, ok := c.resolveBillAccess(w, r, billID)
	if !ok {
		return
	}

	var req SendBillRequest
	// Body is optional — empty body is fine (link-only fallback).
	_ = helpers.DecodeJSON(r, &req)

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	settings, lineUsers, errMsg, errCode := c.resolveLineRecipients(ctx, ownerID, bill.ApartmentID, bill.RoomID)
	if errMsg != "" {
		helpers.WriteError(w, http.StatusBadRequest, errMsg, errCode)
		return
	}

	// Live penalty BEFORE building the message: the flex breakdown and the
	// {ค่าปรับ}/{ยอดรวมสุทธิ} placeholders must reflect what the tenant owes
	// today, not the frozen bill total. Legacy bills (pre-snapshot) fall
	// back to current apartment settings — same rule as the bill list.
	var apt *models.Apartment
	if c.Apartments != nil {
		apt, _ = c.Apartments.GetOwned(ctx, ownerID, bill.ApartmentID)
	}
	annotateBillPenaltyWithApt(bill, apt)

	periodLabel := buildMonthLabel(bill.Month, bill.Year)
	customMessage := strings.TrimSpace(req.CustomMessage)
	if customMessage == "" {
		customMessage = c.renderMonthlyBillTemplate(settings, bill, periodLabel)
	}

	imageURL, _ := c.storeAttachment(ctx, ownerID, bill.ApartmentID, billID, "monthly", req.ImageDataURL)
	pdfURL, _ := c.storeAttachment(ctx, ownerID, bill.ApartmentID, billID, "monthly", req.PDFDataURL)
	qrURL, _ := storeBillQRAttachment(ctx, c.Attachments, c.JWTSecret, c.BaseURL,
		ownerID, bill.ApartmentID, billID, bill.TemplateSnapshot.QrDataURL)

	messages, err := c.buildBillMessages(billMessageInputs{
		HeaderTitle:   "🏠 บิลค่าเช่า",
		BusinessName:  bill.TemplateSnapshot.BusinessName,
		RoomNumber:    bill.RoomNumber,
		TenantName:    bill.TenantName,
		PeriodLabel:   periodLabel,
		BillNumber:    bill.BillNumber,
		GrandTotal:    bill.GrandTotal,
		DueNotice:     bill.TemplateSnapshot.DueNotice,
		CustomMessage: customMessage,
		ImageURL:      imageURL,
		PDFURL:        pdfURL,
		ViewURL:       c.billViewURL(billID.Hex(), "monthly"),
		QRURL:         qrURL,
		QRCaption:     bill.TemplateSnapshot.QrCaption,
		DueDateLabel:  formatThaiDateStr(bill.DueDate),
		PenaltyAmount: bill.PenaltyAmount,
		PenaltyPerDay: bill.PenaltyPerDay,
		DaysOverdue:   bill.DaysOverdue,
	})
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, err.Error(), "build_messages_failed")
		return
	}

	// Charge the owner for sending (1 credit, or 2 when slip auto-verify is on).
	// Done after recipient + message build so we never charge a send that can't
	// go out; refunded below if the push itself fails. Idempotent per bill, so
	// resending the same bill is free.
	amount, charged, split, status, cmsg, ccode := c.chargeSendLine(ctx, ownerID, bill.ApartmentID, billID, bill.RoomNumber)
	if status != 0 {
		helpers.WriteError(w, status, cmsg, ccode)
		return
	}

	sentTo, perr := pushBillToAll(ctx, helpers.NewLineClient(settings.ChannelAccessToken), lineUsers, messages)
	if perr != nil {
		if charged {
			c.unwindSendLineCharge(ctx, ownerID, billID, split)
		}
		helpers.WriteError(w, http.StatusBadGateway, "ส่ง LINE ไม่สำเร็จ: "+perr.Error(), "line_send_failed")
		return
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"sentTo":        strings.Join(sentTo, ","),
		"recipients":    len(sentTo),
		"hasImage":      imageURL != "",
		"hasPDF":        pdfURL != "",
		"creditCharged": charged,
		"creditAmount":  amount,
	})
}

// ─── POST /lease-contracts/{id}/send-line ───────────────────────────────────

// SendLeaseContract delivers the signing link to a tenant the owner picked
// EXPLICITLY from the apartment's LINE users. Unlike bill sends, the
// recipient is NOT auto-resolved from the room: a room may still be linked
// to the outgoing tenant while the incoming one needs to sign, so the owner
// chooses. The chosen id is still validated server-side against this
// apartment's follower list — never an arbitrary LINE id. Sending is FREE
// (business decision) — no credit charge, so re-sends are unlimited.
func (c *LineUserController) SendLeaseContract(w http.ResponseWriter, r *http.Request) {
	contractID, ok := parseObjectIDPath(r, "id")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสสัญญาไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, contract, ok := c.resolveLeaseAccess(w, r, contractID)
	if !ok {
		return
	}
	if contract.Status != models.LeaseDraft && contract.Status != models.LeaseSent {
		helpers.WriteError(w, http.StatusBadRequest,
			"สัญญานี้"+map[models.LeaseContractStatus]string{
				models.LeaseSigned:    "ถูกเซ็นไปแล้ว",
				models.LeaseCancelled: "ถูกยกเลิกแล้ว",
			}[contract.Status], "bad_status")
		return
	}

	var req models.SendLeaseContractRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	lineUserID := strings.TrimSpace(req.LineUserID)
	if lineUserID == "" {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณาเลือกผู้รับ", "missing_recipient")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	settings, err := c.Settings.GetByApartment(ctx, ownerID, contract.ApartmentID)
	if err != nil || settings == nil || !settings.Enabled || settings.ChannelAccessToken == "" {
		helpers.WriteError(w, http.StatusBadRequest,
			"ยังไม่ได้ตั้งค่า LINE สำหรับหอพักนี้", "line_not_configured")
		return
	}

	// Validate the chosen recipient belongs to THIS apartment's OA and still
	// follows it — the security boundary that replaces room-resolution.
	recipient, err := c.Users.Get(ctx, contract.ApartmentID, lineUserID)
	if err != nil || recipient == nil || recipient.UnfollowedAt != nil {
		helpers.WriteError(w, http.StatusBadRequest,
			"ผู้ใช้ LINE นี้ไม่ได้เป็นเพื่อนกับ OA ของหอพักนี้แล้ว", "invalid_recipient")
		return
	}

	signURL := c.leaseSignURL(contractID.Hex())
	periodLabel := formatThaiDateStr(contract.StartDate) + " – " + formatThaiDateStr(contract.EndDate)
	messages := make([]helpers.LineMessage, 0, 2)
	if custom := strings.TrimSpace(req.CustomMessage); custom != "" {
		messages = append(messages, helpers.LineTextMessage(custom))
	}
	messages = append(messages, helpers.LeaseFlexMessage(helpers.LeaseFlexPayload{
		BusinessName:   contract.HeaderSnapshot.BusinessName,
		RoomNumber:     contract.RoomNumber,
		TenantName:     contract.TenantName,
		ContractNumber: contract.ContractNumber,
		PeriodLabel:    periodLabel,
		RentLine:       formatTHBInt(contract.RentAmount) + " บาท/เดือน",
		SignURL:        signURL,
	}))

	if err := helpers.NewLineClient(settings.ChannelAccessToken).
		Push(ctx, recipient.LineUserID, messages); err != nil {
		helpers.WriteError(w, http.StatusBadGateway, "ส่ง LINE ไม่สำเร็จ: "+err.Error(), "line_send_failed")
		return
	}

	if err := c.LeaseContracts.MarkSent(ctx, contractID, recipient.LineUserID, recipient.DisplayName); err != nil {
		// Push already went out — log, don't fail the response over the stamp.
		log.Printf("lease send: mark sent failed contract=%s: %v", contractID.Hex(), err)
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"sentTo":            recipient.LineUserID,
		"sentToDisplayName": recipient.DisplayName,
		"status":            models.LeaseSent,
	})
}

// leaseSignURL mints the tenant-facing signing link (7-day token).
func (c *LineUserController) leaseSignURL(contractID string) string {
	expires := time.Now().UTC().Add(7 * 24 * time.Hour)
	token := helpers.SignBillShareToken(c.JWTSecret, contractID, "lease", expires)
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		return "/sign/" + token
	}
	return base + "/sign/" + token
}

// formatThaiDateStr renders a "2006-01-02" string as a Thai Buddhist-era
// date ("1 สิงหาคม 2569"); returns the input unchanged when unparseable.
func formatThaiDateStr(s string) string {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return s
	}
	return formatThaiDateFromTime(t)
}

// resolveLeaseAccess mirrors resolveBillAccess for lease contracts.
func (c *LineUserController) resolveLeaseAccess(
	w http.ResponseWriter, r *http.Request, id bson.ObjectID,
) (bson.ObjectID, *models.LeaseContract, bool) {
	if c.LeaseContracts == nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบสัญญา", "not_found")
		return bson.ObjectID{}, nil, false
	}
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return bson.ObjectID{}, nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	contract, err := c.LeaseContracts.GetByIDUnscoped(ctx, id)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบสัญญา", "not_found")
			return bson.ObjectID{}, nil, false
		}
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดสัญญาไม่สำเร็จ", "load_failed")
		return bson.ObjectID{}, nil, false
	}

	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, contract.ApartmentID)
		if err != nil {
			if errors.Is(err, helpers.ErrApartmentNotFound) || errors.Is(err, helpers.ErrForbidden) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบสัญญา", "not_found")
				return bson.ObjectID{}, nil, false
			}
			log.Printf("authz error lease=%s apartment=%s requester=%s: %v",
				id.Hex(), contract.ApartmentID.Hex(), requesterID.Hex(), err)
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return bson.ObjectID{}, nil, false
		}
		return decision.OwnerUserID, contract, true
	}

	if contract.OwnerID != requesterID {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบสัญญา", "not_found")
		return bson.ObjectID{}, nil, false
	}
	return requesterID, contract, true
}

// ─── POST /move-in-bills/{billId}/send-line ─────────────────────────────────

func (c *LineUserController) SendMoveInBill(w http.ResponseWriter, r *http.Request) {
	billID, ok := parseObjectIDPath(r, "billId")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสบิลไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, bill, ok := c.resolveMoveInBillAccess(w, r, billID)
	if !ok {
		return
	}

	var req SendBillRequest
	_ = helpers.DecodeJSON(r, &req)

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	settings, lineUsers, errMsg, errCode := c.resolveLineRecipients(ctx, ownerID, bill.ApartmentID, bill.RoomID)
	if errMsg != "" {
		helpers.WriteError(w, http.StatusBadRequest, errMsg, errCode)
		return
	}

	periodLabel := ""
	if bill.MoveInDate != "" {
		periodLabel = "วันที่ย้ายเข้า " + formatThaiDateString(bill.MoveInDate)
	}
	customMessage := strings.TrimSpace(req.CustomMessage)
	if customMessage == "" {
		customMessage = c.renderMoveInBillTemplate(settings, bill, periodLabel)
	}

	imageURL, _ := c.storeAttachment(ctx, ownerID, bill.ApartmentID, billID, "moveIn", req.ImageDataURL)
	pdfURL, _ := c.storeAttachment(ctx, ownerID, bill.ApartmentID, billID, "moveIn", req.PDFDataURL)
	qrURL, _ := storeBillQRAttachment(ctx, c.Attachments, c.JWTSecret, c.BaseURL,
		ownerID, bill.ApartmentID, billID, bill.TemplateSnapshot.QrDataURL)

	messages, err := c.buildBillMessages(billMessageInputs{
		HeaderTitle:   "🏠 บิลแรกเข้า",
		BusinessName:  bill.TemplateSnapshot.BusinessName,
		RoomNumber:    bill.RoomNumber,
		TenantName:    bill.TenantName,
		PeriodLabel:   periodLabel,
		BillNumber:    bill.BillNumber,
		GrandTotal:    bill.GrandTotal,
		DueNotice:     bill.TemplateSnapshot.Notice,
		CustomMessage: customMessage,
		ImageURL:      imageURL,
		PDFURL:        pdfURL,
		ViewURL:       c.billViewURL(billID.Hex(), "moveIn"),
		QRURL:         qrURL,
		QRCaption:     bill.TemplateSnapshot.QrCaption,
	})
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, err.Error(), "build_messages_failed")
		return
	}

	// Same credit charge as the monthly send — sending a move-in bill to LINE
	// is a deliverable too, so it must not be a free path around the economy.
	// Idempotent per bill (sendline:<billID>); refunded if the push fails.
	amount, charged, split, status, cmsg, ccode := c.chargeSendLine(ctx, ownerID, bill.ApartmentID, billID, bill.RoomNumber)
	if status != 0 {
		helpers.WriteError(w, status, cmsg, ccode)
		return
	}

	sentTo, perr := pushBillToAll(ctx, helpers.NewLineClient(settings.ChannelAccessToken), lineUsers, messages)
	if perr != nil {
		if charged {
			c.unwindSendLineCharge(ctx, ownerID, billID, split)
		}
		helpers.WriteError(w, http.StatusBadGateway, "ส่ง LINE ไม่สำเร็จ: "+perr.Error(), "line_send_failed")
		return
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"sentTo":        strings.Join(sentTo, ","),
		"recipients":    len(sentTo),
		"hasImage":      imageURL != "",
		"hasPDF":        pdfURL != "",
		"creditCharged": charged,
		"creditAmount":  amount,
	})
}

// SendMoveOutBill pushes the settlement bill to the tenant's LINE. The room's
// LINE link was swept when the bill was created, so the recipient comes from
// the LINE user ID snapshotted ON the bill — not from the (now vacant) room.
func (c *LineUserController) SendMoveOutBill(w http.ResponseWriter, r *http.Request) {
	billID, ok := parseObjectIDPath(r, "billId")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสบิลไม่ถูกต้อง", "invalid_id")
		return
	}
	ownerID, bill, ok := c.resolveMoveOutBillAccess(w, r, billID)
	if !ok {
		return
	}
	if strings.TrimSpace(bill.LineUserID) == "" {
		helpers.WriteError(w, http.StatusBadRequest,
			"บิลนี้ไม่มีข้อมูล LINE ของผู้เช่า (ผู้เช่าไม่ได้เชื่อม LINE ตอนย้ายออก)", "no_line_user")
		return
	}

	var req SendBillRequest
	_ = helpers.DecodeJSON(r, &req)

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	settings, err := c.Settings.GetByApartment(ctx, ownerID, bill.ApartmentID)
	if err != nil || settings.ChannelAccessToken == "" {
		helpers.WriteError(w, http.StatusBadRequest, "ยังไม่ได้ตั้งค่า LINE ของหอพักนี้", "no_settings")
		return
	}

	periodLabel := ""
	if bill.MoveOutDate != "" {
		periodLabel = "วันที่ย้ายออก " + formatThaiDateString(bill.MoveOutDate)
	}
	// The settlement's headline is directional: money back vs money owed.
	totalLabel := "คืนเงินให้ผู้เช่า " + formatTHBString(bill.RefundAmount) + " บาท"
	flexTotal := bill.RefundAmount
	if bill.DueAmount > 0 {
		totalLabel = "ยอดเรียกเก็บเพิ่ม " + formatTHBString(bill.DueAmount) + " บาท"
		flexTotal = bill.DueAmount
	}
	customMessage := strings.TrimSpace(req.CustomMessage)
	if customMessage == "" {
		customMessage = helpers.RenderTemplate(models.DefaultMoveOutBillMessage, map[string]string{
			"ชื่อผู้เช่า": bill.TenantName,
			"หมายเลขห้อง": bill.RoomNumber,
			"เลขที่บิล":   bill.BillNumber,
			"งวด":         periodLabel,
			"ยอดรวม":      totalLabel,
			"ชื่อหอพัก":   bill.TemplateSnapshot.BusinessName,
		})
	}

	imageURL, _ := c.storeAttachment(ctx, ownerID, bill.ApartmentID, billID, "moveOut", req.ImageDataURL)
	pdfURL, _ := c.storeAttachment(ctx, ownerID, bill.ApartmentID, billID, "moveOut", req.PDFDataURL)
	// The owner's payment QR only matters when the tenant still owes money.
	qrURL := ""
	if bill.DueAmount > 0 {
		qrURL, _ = storeBillQRAttachment(ctx, c.Attachments, c.JWTSecret, c.BaseURL,
			ownerID, bill.ApartmentID, billID, bill.TemplateSnapshot.QrDataURL)
	}

	messages, err := c.buildBillMessages(billMessageInputs{
		HeaderTitle:   "🚪 บิลย้ายออก / คืนเงินประกัน",
		BusinessName:  bill.TemplateSnapshot.BusinessName,
		RoomNumber:    bill.RoomNumber,
		TenantName:    bill.TenantName,
		PeriodLabel:   periodLabel,
		BillNumber:    bill.BillNumber,
		GrandTotal:    flexTotal,
		CustomMessage: customMessage,
		ImageURL:      imageURL,
		PDFURL:        pdfURL,
		ViewURL:       c.billViewURL(billID.Hex(), "moveOut"),
		QRURL:         qrURL,
		QRCaption:     bill.TemplateSnapshot.QrCaption,
	})
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, err.Error(), "build_messages_failed")
		return
	}

	// Same credit charge as the monthly/move-in sends — idempotent per bill
	// (sendline:<billID>); refunded if the push fails.
	amount, charged, split, status, cmsg, ccode := c.chargeSendLine(ctx, ownerID, bill.ApartmentID, billID, bill.RoomNumber)
	if status != 0 {
		helpers.WriteError(w, status, cmsg, ccode)
		return
	}

	if err := helpers.NewLineClient(settings.ChannelAccessToken).
		Push(ctx, bill.LineUserID, messages); err != nil {
		if charged {
			c.unwindSendLineCharge(ctx, ownerID, billID, split)
		}
		helpers.WriteError(w, http.StatusBadGateway, "ส่ง LINE ไม่สำเร็จ: "+err.Error(), "line_send_failed")
		return
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"sentTo":        bill.LineUserID,
		"hasImage":      imageURL != "",
		"hasPDF":        pdfURL != "",
		"creditCharged": charged,
		"creditAmount":  amount,
	})
}

// billMessageInputs captures everything needed to build the LINE messages
// for a bill. Both kinds of bill (monthly + move-in) feed into this same
// builder so the chat layout stays consistent.
type billMessageInputs struct {
	HeaderTitle   string
	BusinessName  string
	RoomNumber    string
	TenantName    string
	PeriodLabel   string
	BillNumber    string
	GrandTotal    float64
	DueNotice     string
	CustomMessage string
	ImageURL      string
	PDFURL        string
	ViewURL       string
	// QRURL is the public HTTPS URL of the apartment's PromptPay /
	// bank-transfer QR code. When set we send it as a separate image
	// bubble so the tenant can long-press → scan directly from LINE
	// without zooming into the bill thumbnail.
	QRURL     string
	QRCaption string
	// DueDateLabel + penalty trio flow into the flex breakdown so a
	// resend of an overdue bill shows the late fee and the true net
	// total, not the stale base amount.
	DueDateLabel  string
	PenaltyAmount float64
	PenaltyPerDay float64
	DaysOverdue   int
}

// buildBillMessages decides between the rich (image+PDF) Flex or the
// link-only fallback based on whether attachments are present, and prepends
// a free-text greeting/announcement message when CustomMessage has content.
func (c *LineUserController) buildBillMessages(in billMessageInputs) ([]helpers.LineMessage, error) {
	out := make([]helpers.LineMessage, 0, 2)
	if msg := strings.TrimSpace(in.CustomMessage); msg != "" {
		// Send the custom owner message as a separate text bubble so it can
		// be long-form and isn't squeezed into the Flex body.
		out = append(out, helpers.LineTextMessage(msg))
	}

	if in.ImageURL != "" {
		out = append(out, helpers.BillImageFlexMessage(helpers.BillImageFlexPayload{
			HeaderTitle:     in.HeaderTitle,
			BusinessName:    in.BusinessName,
			RoomNumber:      in.RoomNumber,
			BillNumber:      in.BillNumber,
			GrandTotal:      in.GrandTotal,
			CustomMessage:   "", // already sent as separate text bubble
			ImageURL:        in.ImageURL,
			PDFURL:          in.PDFURL,
			FallbackViewURL: in.ViewURL,
			DueDateLabel:    in.DueDateLabel,
			PenaltyAmount:   in.PenaltyAmount,
			PenaltyPerDay:   in.PenaltyPerDay,
			DaysOverdue:     in.DaysOverdue,
		}))
	} else {
		// No image rendered — fall back to the link-only Flex.
		out = append(out, helpers.BillFlexMessage(helpers.BillFlexPayload{
			HeaderTitle:   in.HeaderTitle,
			BusinessName:  in.BusinessName,
			RoomNumber:    in.RoomNumber,
			TenantName:    in.TenantName,
			PeriodLabel:   in.PeriodLabel,
			BillNumber:    in.BillNumber,
			GrandTotal:    in.GrandTotal,
			DueNotice:     in.DueNotice,
			ViewURL:       in.ViewURL,
			DueDateLabel:  in.DueDateLabel,
			PenaltyAmount: in.PenaltyAmount,
			PenaltyPerDay: in.PenaltyPerDay,
			DaysOverdue:   in.DaysOverdue,
		}))
	}

	// Standalone QR bubble (PromptPay / bank QR). Sent as its own image
	// message so the tenant can long-press → save / share to bank app —
	// way easier than zooming into the bill thumbnail. Caption first
	// (if owner set one) so the tenant has context.
	if in.QRURL != "" {
		if cap := strings.TrimSpace(in.QRCaption); cap != "" {
			out = append(out, helpers.LineTextMessage(cap))
		}
		out = append(out, helpers.LineImageMessage(in.QRURL, in.QRURL))
	}

	if len(out) == 0 {
		return nil, errors.New("nothing to send")
	}
	if len(out) > 5 {
		// LINE limits 5 messages per push call. With QR we can now hit
		// 4 (custom + bill flex + qr caption + qr image), still safe.
		out = out[:5]
	}
	return out, nil
}

// renderMonthlyBillTemplate substitutes placeholders in the apartment's saved
// monthly-bill template (or the default if blank). Returned text is what we
// send to LINE.
func (c *LineUserController) renderMonthlyBillTemplate(
	settings *models.ApartmentLineSettings,
	bill *models.Bill,
	periodLabel string,
) string {
	tpl := settings.MessageMonthlyBill
	if strings.TrimSpace(tpl) == "" {
		tpl = models.DefaultMonthlyBillMessage
	}
	return helpers.RenderTemplate(tpl, map[string]string{
		"ชื่อผู้เช่า": bill.TenantName,
		"หมายเลขห้อง": bill.RoomNumber,
		"เลขที่บิล":   bill.BillNumber,
		"งวด":         periodLabel,
		"ยอดรวม":      formatTHBString(bill.GrandTotal),
		"กำหนดชำระ":   bill.TemplateSnapshot.DueNotice,
		"ชื่อหอพัก":   bill.TemplateSnapshot.BusinessName,
		// Live-computed extras (caller annotates the bill first). On a
		// bill that isn't overdue these render as "0.00" / the base total.
		"ค่าปรับ":     formatTHBString(bill.PenaltyAmount),
		"ยอดรวมสุทธิ": formatTHBString(bill.GrandTotal + bill.PenaltyAmount),
	})
}

// renderMoveInBillTemplate is the move-in equivalent.
func (c *LineUserController) renderMoveInBillTemplate(
	settings *models.ApartmentLineSettings,
	bill *models.MoveInBill,
	periodLabel string,
) string {
	tpl := settings.MessageMoveInBill
	if strings.TrimSpace(tpl) == "" {
		tpl = models.DefaultMoveInBillMessage
	}
	return helpers.RenderTemplate(tpl, map[string]string{
		"ชื่อผู้เช่า": bill.TenantName,
		"หมายเลขห้อง": bill.RoomNumber,
		"เลขที่บิล":   bill.BillNumber,
		"งวด":         periodLabel,
		"ยอดรวม":      formatTHBString(bill.GrandTotal),
		"กำหนดชำระ":   bill.TemplateSnapshot.Notice,
		"ชื่อหอพัก":   bill.TemplateSnapshot.BusinessName,
		// Move-in bills carry no late fee — zero-fill so a shared template
		// using the penalty placeholders never leaks a literal "{ค่าปรับ}".
		"ค่าปรับ":     formatTHBString(0),
		"ยอดรวมสุทธิ": formatTHBString(bill.GrandTotal),
	})
}

// storeAttachment decodes a `data:image/png;base64,...` or `data:application/pdf;base64,...`
// data URL, persists the bytes to bill_attachments with a 90-day TTL, and
// returns a public signed URL pointing at the public attachment route.
//
// Empty dataURL returns ("", nil) — callers fall back to link-only mode.
func (c *LineUserController) storeAttachment(
	ctx context.Context,
	ownerID, apartmentID, billID bson.ObjectID,
	kind, dataURL string,
) (string, error) {
	if strings.TrimSpace(dataURL) == "" {
		return "", nil
	}
	mime, raw, err := decodeDataURL(dataURL)
	if err != nil {
		return "", err
	}

	// Cap at 4MB — well below Mongo's 16MB doc limit and BSON binary overhead.
	const maxAttachmentBytes = 4 * 1024 * 1024
	if len(raw) > maxAttachmentBytes {
		return "", fmt.Errorf("attachment too large: %d bytes", len(raw))
	}

	suffix := ""
	switch mime {
	case "image/png":
		suffix = "png"
	case "image/jpeg", "image/jpg":
		suffix = "jpg"
	case "application/pdf":
		suffix = "pdf"
	default:
		return "", fmt.Errorf("unsupported mime type: %s", mime)
	}

	att := &models.BillAttachment{
		OwnerID:     ownerID,
		ApartmentID: apartmentID,
		BillID:      billID,
		Kind:        kind,
		MimeType:    mime,
		Data:        raw,
		ExpiresAt:   time.Now().UTC().Add(90 * 24 * time.Hour),
	}
	if err := c.Attachments.Create(ctx, att); err != nil {
		return "", err
	}

	tokenExp := time.Now().UTC().Add(90 * 24 * time.Hour)
	token := helpers.SignAttachmentToken(c.JWTSecret, att.ID.Hex(), suffix, tokenExp)
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		return "/api/public/bill-attachments/" + token + "." + suffix, nil
	}
	return base + "/api/public/bill-attachments/" + token + "." + suffix, nil
}

// storeBillQRAttachment returns a public signed URL for the bill's payment
// QR, reusing the previously-stored copy when one exists. The QR comes from
// the bill's frozen template snapshot, so its bytes never change per bill —
// storing it once and re-signing a fresh link keeps resends and the every-
// 5-days overdue reminders from duplicating image bytes in Mongo (inline
// image growth is the #1 storage cost). Package-level so the reminder
// worker can share it with the owner send paths.
//
// Empty dataURL returns ("", nil) — callers just skip the QR bubble.
func storeBillQRAttachment(
	ctx context.Context,
	attachments *repositories.BillAttachmentRepository,
	jwtSecret, baseURL string,
	ownerID, apartmentID, billID bson.ObjectID,
	dataURL string,
) (string, error) {
	if attachments == nil || strings.TrimSpace(dataURL) == "" {
		return "", nil
	}

	mime, raw, err := decodeDataURL(dataURL)
	if err != nil {
		return "", err
	}
	const maxAttachmentBytes = 4 * 1024 * 1024
	if len(raw) > maxAttachmentBytes {
		return "", fmt.Errorf("qr attachment too large: %d bytes", len(raw))
	}
	suffix := ""
	switch mime {
	case "image/png":
		suffix = "png"
	case "image/jpeg", "image/jpg":
		suffix = "jpg"
	default:
		return "", fmt.Errorf("unsupported qr mime type: %s", mime)
	}

	// Hash the DECODED bytes so reuse is bound to the QR's actual content,
	// not just (bill_id, kind). A bill regenerate can swap the snapshot QR
	// on the same bill _id; without this a resend / reminder would serve the
	// stale QR (money misdirected to an old account). Changed QR ⇒ hash miss
	// ⇒ fresh copy stored.
	sum := sha256.Sum256(raw)
	contentHash := hex.EncodeToString(sum[:])

	qrPublicURL := func(attID string) string {
		tokenExp := time.Now().UTC().Add(90 * 24 * time.Hour)
		token := helpers.SignAttachmentToken(jwtSecret, attID, suffix, tokenExp)
		base := strings.TrimRight(baseURL, "/")
		return base + "/api/public/bill-attachments/" + token + "." + suffix
	}

	// Reuse path: an unexpired QR with the SAME bytes already exists — extend
	// its TTL to match the fresh 90-day link and re-sign.
	if existing, err := attachments.FindReusable(ctx, billID, "qr", contentHash); err == nil && existing != nil {
		_ = attachments.ExtendExpiry(ctx, existing.ID, time.Now().UTC().Add(90*24*time.Hour))
		return qrPublicURL(existing.ID.Hex()), nil
	}

	att := &models.BillAttachment{
		OwnerID:     ownerID,
		ApartmentID: apartmentID,
		BillID:      billID,
		Kind:        "qr",
		MimeType:    mime,
		ContentHash: contentHash,
		Data:        raw,
		ExpiresAt:   time.Now().UTC().Add(90 * 24 * time.Hour),
	}
	if err := attachments.Create(ctx, att); err != nil {
		return "", err
	}
	return qrPublicURL(att.ID.Hex()), nil
}

// decodeDataURL splits a `data:<mime>;base64,<payload>` URL into mime + bytes.
// Rejects non-base64 forms.
func decodeDataURL(dataURL string) (string, []byte, error) {
	if !strings.HasPrefix(dataURL, "data:") {
		return "", nil, errors.New("not a data URL")
	}
	rest := strings.TrimPrefix(dataURL, "data:")
	commaIdx := strings.Index(rest, ",")
	if commaIdx < 0 {
		return "", nil, errors.New("malformed data URL")
	}
	header := rest[:commaIdx]
	payload := rest[commaIdx+1:]
	if !strings.Contains(header, ";base64") {
		return "", nil, errors.New("only base64 data URLs supported")
	}
	mime := strings.TrimSuffix(header, ";base64")
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return "", nil, fmt.Errorf("base64 decode: %w", err)
	}
	return mime, raw, nil
}

// formatTHBString mirrors the formatter inside helpers/line.go for use in
// the controller's template substitution. Kept duplicated to avoid making
// the helper public just for this.
func formatTHBString(v float64) string {
	whole := int64(v)
	frac := int64((v - float64(whole)) * 100)
	if frac < 0 {
		frac = -frac
	}
	s := fmt.Sprintf("%d", whole)
	n := len(s)
	if n > 3 {
		var b strings.Builder
		first := n % 3
		if first > 0 {
			b.WriteString(s[:first])
			if n > first {
				b.WriteByte(',')
			}
		}
		for i := first; i < n; i += 3 {
			b.WriteString(s[i : i+3])
			if i+3 < n {
				b.WriteByte(',')
			}
		}
		s = b.String()
	}
	return fmt.Sprintf("%s.%02d", s, frac)
}

// resolveLineRecipients looks up settings + EVERY LINE account linked to the
// (apartmentId, roomId) pair, newest binding first. Returns clear errors when
// the room has no active LINE link so the frontend can prompt the owner to
// issue a code.
//
// This is the privacy-critical step. Bills are only ever sent to LINE
// users whose `room_id` field matches the bill's `room_id`.
func (c *LineUserController) resolveLineRecipients(
	ctx context.Context,
	ownerID, apartmentID, roomID bson.ObjectID,
) (*models.ApartmentLineSettings, []models.ApartmentLineUser, string, string) {
	settings, err := c.Settings.GetByApartment(ctx, ownerID, apartmentID)
	if err != nil || settings.ChannelAccessToken == "" {
		return nil, nil, "ยังไม่ได้ตั้งค่า LINE ของหอพักนี้", "no_settings"
	}
	users, err := c.Users.ListActiveByRoom(ctx, ownerID, apartmentID, roomID)
	if err != nil {
		return nil, nil, "โหลดผู้ใช้ LINE ของห้องไม่สำเร็จ", "lookup_failed"
	}
	if len(users) == 0 {
		return nil, nil, "ห้องนี้ยังไม่มีผู้เช่าที่เชื่อม LINE — กรุณาสร้างรหัสเชื่อมก่อน", "room_not_linked"
	}
	return settings, users, "", ""
}

// pushBillToAll delivers the same messages to every LINE account linked to
// the room (send-to-all, owner's call — a room may carry a couple's two
// accounts, or a stale binding next to the tenant's current one). Success is
// at least ONE delivery: per-recipient failures are logged and skipped, and
// only when every push fails does the send count as failed (firstErr).
func pushBillToAll(
	ctx context.Context,
	client *helpers.LineClient,
	users []models.ApartmentLineUser,
	messages []helpers.LineMessage,
) (sentTo []string, firstErr error) {
	for _, u := range users {
		if err := client.Push(ctx, u.LineUserID, messages); err != nil {
			log.Printf("bill send: push to %s failed: %v", u.LineUserID, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		sentTo = append(sentTo, u.LineUserID)
	}
	if len(sentTo) > 0 {
		return sentTo, nil
	}
	return nil, firstErr
}

func (c *LineUserController) billViewURL(billID, kind string) string {
	expires := time.Now().UTC().Add(30 * 24 * time.Hour)
	token := helpers.SignBillShareToken(c.JWTSecret, billID, kind, expires)
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		return "/b/" + token
	}
	return base + "/b/" + token
}

// resolveApartment is the controller's gateway to the authz chokepoint.
// Returns the APARTMENT'S OWNER user ID (NOT the requester's) so all
// downstream repo calls (which still filter by owner_id) match data
// regardless of whether the requester is the founder or a member.
//
// When c.Authz is nil we fall back to the legacy owner-only path so the
// controller still functions in isolation (e.g. tests).
func (c *LineUserController) resolveApartment(
	w http.ResponseWriter, r *http.Request,
) (bson.ObjectID, bson.ObjectID, bool) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return bson.ObjectID{}, bson.ObjectID{}, false
	}
	apartmentID, ok := parseObjectIDPath(r, "apartmentId")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสหอพักไม่ถูกต้อง", "invalid_id")
		return bson.ObjectID{}, bson.ObjectID{}, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, apartmentID)
		if err != nil {
			if errors.Is(err, helpers.ErrApartmentNotFound) || errors.Is(err, helpers.ErrForbidden) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
				return bson.ObjectID{}, bson.ObjectID{}, false
			}
			log.Printf("authz error apartment=%s requester=%s: %v",
				apartmentID.Hex(), requesterID.Hex(), err)
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return bson.ObjectID{}, bson.ObjectID{}, false
		}
		return decision.OwnerUserID, apartmentID, true
	}

	// Legacy fallback — pre-multi-user single-owner semantics.
	if _, err := c.Apartments.GetOwned(ctx, requesterID, apartmentID); err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
		return bson.ObjectID{}, bson.ObjectID{}, false
	}
	return requesterID, apartmentID, true
}

// resolveBillAccess is the chokepoint for /bills/{billId}/send-line.
// The bill is loaded unscoped to discover its apartment_id, then we
// run apartment authz against (requester, apartment_id). Returns the
// apartment's principal owner ID so downstream owner-scoped repo calls
// (attachments, settings, line users) keep matching.
func (c *LineUserController) resolveBillAccess(
	w http.ResponseWriter, r *http.Request, billID bson.ObjectID,
) (bson.ObjectID, *models.Bill, bool) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return bson.ObjectID{}, nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	bill, err := c.Bills.GetByIDUnscoped(ctx, billID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
			return bson.ObjectID{}, nil, false
		}
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดบิลไม่สำเร็จ", "load_failed")
		return bson.ObjectID{}, nil, false
	}

	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, bill.ApartmentID)
		if err != nil {
			if errors.Is(err, helpers.ErrApartmentNotFound) || errors.Is(err, helpers.ErrForbidden) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
				return bson.ObjectID{}, nil, false
			}
			log.Printf("authz error bill=%s apartment=%s requester=%s: %v",
				billID.Hex(), bill.ApartmentID.Hex(), requesterID.Hex(), err)
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return bson.ObjectID{}, nil, false
		}
		return decision.OwnerUserID, bill, true
	}

	// Legacy fallback: bill.OwnerID must match the requester.
	if bill.OwnerID != requesterID {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
		return bson.ObjectID{}, nil, false
	}
	return requesterID, bill, true
}

// resolveMoveInBillAccess mirrors resolveBillAccess for move-in bills
// at /move-in-bills/{billId}/send-line.
func (c *LineUserController) resolveMoveInBillAccess(
	w http.ResponseWriter, r *http.Request, billID bson.ObjectID,
) (bson.ObjectID, *models.MoveInBill, bool) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return bson.ObjectID{}, nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	bill, err := c.MoveInBill.GetByIDUnscoped(ctx, billID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
			return bson.ObjectID{}, nil, false
		}
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดบิลไม่สำเร็จ", "load_failed")
		return bson.ObjectID{}, nil, false
	}

	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, bill.ApartmentID)
		if err != nil {
			if errors.Is(err, helpers.ErrApartmentNotFound) || errors.Is(err, helpers.ErrForbidden) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
				return bson.ObjectID{}, nil, false
			}
			log.Printf("authz error moveInBill=%s apartment=%s requester=%s: %v",
				billID.Hex(), bill.ApartmentID.Hex(), requesterID.Hex(), err)
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return bson.ObjectID{}, nil, false
		}
		return decision.OwnerUserID, bill, true
	}

	// Legacy fallback: bill.OwnerID must match the requester.
	if bill.OwnerID != requesterID {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
		return bson.ObjectID{}, nil, false
	}
	return requesterID, bill, true
}

// resolveMoveOutBillAccess mirrors resolveMoveInBillAccess for move-out
// bills at /move-out-bills/{billId}/send-line.
func (c *LineUserController) resolveMoveOutBillAccess(
	w http.ResponseWriter, r *http.Request, billID bson.ObjectID,
) (bson.ObjectID, *models.MoveOutBill, bool) {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return bson.ObjectID{}, nil, false
	}
	if c.MoveOutBill == nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
		return bson.ObjectID{}, nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	bill, err := c.MoveOutBill.GetByIDUnscoped(ctx, billID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
			return bson.ObjectID{}, nil, false
		}
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดบิลไม่สำเร็จ", "load_failed")
		return bson.ObjectID{}, nil, false
	}

	if c.Authz != nil {
		decision, err := c.Authz.Authorize(ctx, requesterID, bill.ApartmentID)
		if err != nil {
			if errors.Is(err, helpers.ErrApartmentNotFound) || errors.Is(err, helpers.ErrForbidden) {
				helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
				return bson.ObjectID{}, nil, false
			}
			log.Printf("authz error moveOutBill=%s apartment=%s requester=%s: %v",
				billID.Hex(), bill.ApartmentID.Hex(), requesterID.Hex(), err)
			helpers.WriteError(w, http.StatusInternalServerError, "ตรวจสอบสิทธิ์ไม่สำเร็จ", "authz_error")
			return bson.ObjectID{}, nil, false
		}
		return decision.OwnerUserID, bill, true
	}

	// Legacy fallback: bill.OwnerID must match the requester.
	if bill.OwnerID != requesterID {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
		return bson.ObjectID{}, nil, false
	}
	return requesterID, bill, true
}

func buildMonthLabel(month, year int) string {
	thaiMonths := []string{
		"", "มกราคม", "กุมภาพันธ์", "มีนาคม", "เมษายน",
		"พฤษภาคม", "มิถุนายน", "กรกฎาคม", "สิงหาคม",
		"กันยายน", "ตุลาคม", "พฤศจิกายน", "ธันวาคม",
	}
	if month < 1 || month > 12 {
		return ""
	}
	// NO "ประจำ" prefix here: the message templates already write "ประจำ{งวด}"
	// (DefaultMonthlyBillMessage), so including it produced the doubled
	// "ประจำประจำเดือน สิงหาคม …" tenants saw in LINE. "เดือนสิงหาคม 2569"
	// composes correctly there AND reads fine standalone in the flex งวด row.
	return fmt.Sprintf("เดือน%s %d", thaiMonths[month], year+543)
}

func formatThaiDateString(yyyymmdd string) string {
	t, err := time.Parse("2006-01-02", yyyymmdd)
	if err != nil {
		return yyyymmdd
	}
	return fmt.Sprintf("%02d/%02d/%d", t.Day(), t.Month(), t.Year()+543)
}

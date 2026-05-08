package controllers

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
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
	expires := time.Now().UTC().Add(24 * time.Hour)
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

// ─── POST /bills/{billId}/send-line ─────────────────────────────────────────
// PRIVACY: server-side recipient resolution.
func (c *LineUserController) SendMonthlyBill(w http.ResponseWriter, r *http.Request) {
	ownerID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	billID, ok := parseObjectIDPath(r, "billId")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสบิลไม่ถูกต้อง", "invalid_id")
		return
	}

	var req SendBillRequest
	// Body is optional — empty body is fine (link-only fallback).
	_ = helpers.DecodeJSON(r, &req)

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	bill, err := c.Bills.GetByID(ctx, ownerID, billID)
	if err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
		return
	}

	settings, lineUser, errMsg, errCode := c.resolveLineRecipient(ctx, ownerID, bill.ApartmentID, bill.RoomID)
	if errMsg != "" {
		helpers.WriteError(w, http.StatusBadRequest, errMsg, errCode)
		return
	}

	periodLabel := buildMonthLabel(bill.Month, bill.Year)
	customMessage := strings.TrimSpace(req.CustomMessage)
	if customMessage == "" {
		customMessage = c.renderMonthlyBillTemplate(settings, bill, periodLabel)
	}

	imageURL, _ := c.storeAttachment(ctx, ownerID, bill.ApartmentID, billID, "monthly", req.ImageDataURL)
	pdfURL, _ := c.storeAttachment(ctx, ownerID, bill.ApartmentID, billID, "monthly", req.PDFDataURL)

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
	})
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, err.Error(), "build_messages_failed")
		return
	}

	if err := helpers.NewLineClient(settings.ChannelAccessToken).
		Push(ctx, lineUser.LineUserID, messages); err != nil {
		helpers.WriteError(w, http.StatusBadGateway, "ส่ง LINE ไม่สำเร็จ: "+err.Error(), "line_send_failed")
		return
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"sentTo":      lineUser.LineUserID,
		"hasImage":    imageURL != "",
		"hasPDF":      pdfURL != "",
	})
}

// ─── POST /move-in-bills/{billId}/send-line ─────────────────────────────────

func (c *LineUserController) SendMoveInBill(w http.ResponseWriter, r *http.Request) {
	ownerID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	billID, ok := parseObjectIDPath(r, "billId")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสบิลไม่ถูกต้อง", "invalid_id")
		return
	}

	var req SendBillRequest
	_ = helpers.DecodeJSON(r, &req)

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	bill, err := c.MoveInBill.GetByID(ctx, ownerID, billID)
	if err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบบิล", "not_found")
		return
	}

	settings, lineUser, errMsg, errCode := c.resolveLineRecipient(ctx, ownerID, bill.ApartmentID, bill.RoomID)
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
	})
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, err.Error(), "build_messages_failed")
		return
	}

	if err := helpers.NewLineClient(settings.ChannelAccessToken).
		Push(ctx, lineUser.LineUserID, messages); err != nil {
		helpers.WriteError(w, http.StatusBadGateway, "ส่ง LINE ไม่สำเร็จ: "+err.Error(), "line_send_failed")
		return
	}

	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"sentTo":   lineUser.LineUserID,
		"hasImage": imageURL != "",
		"hasPDF":   pdfURL != "",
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
		}))
	} else {
		// No image rendered — fall back to the link-only Flex.
		out = append(out, helpers.BillFlexMessage(helpers.BillFlexPayload{
			HeaderTitle:  in.HeaderTitle,
			BusinessName: in.BusinessName,
			RoomNumber:   in.RoomNumber,
			TenantName:   in.TenantName,
			PeriodLabel:  in.PeriodLabel,
			BillNumber:   in.BillNumber,
			GrandTotal:   in.GrandTotal,
			DueNotice:    in.DueNotice,
			ViewURL:      in.ViewURL,
		}))
	}

	if len(out) == 0 {
		return nil, errors.New("nothing to send")
	}
	if len(out) > 5 {
		// LINE limits 5 messages per push call. Should never happen since we
		// only send at most 2; this is belt-and-braces.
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
		"ชื่อผู้เช่า":  bill.TenantName,
		"หมายเลขห้อง":  bill.RoomNumber,
		"เลขที่บิล":   bill.BillNumber,
		"งวด":         periodLabel,
		"ยอดรวม":      formatTHBString(bill.GrandTotal),
		"กำหนดชำระ":   bill.TemplateSnapshot.DueNotice,
		"ชื่อหอพัก":   bill.TemplateSnapshot.BusinessName,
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
		"ชื่อผู้เช่า":  bill.TenantName,
		"หมายเลขห้อง":  bill.RoomNumber,
		"เลขที่บิล":   bill.BillNumber,
		"งวด":         periodLabel,
		"ยอดรวม":      formatTHBString(bill.GrandTotal),
		"กำหนดชำระ":   bill.TemplateSnapshot.Notice,
		"ชื่อหอพัก":   bill.TemplateSnapshot.BusinessName,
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

// resolveLineRecipient looks up settings + the LINE user linked to the
// (apartmentId, roomId) pair. Returns clear errors when the room has no
// active LINE link so the frontend can prompt the owner to issue a code.
//
// This is the privacy-critical step. Bills are only ever sent to the LINE
// user whose `room_id` field matches the bill's `room_id`.
func (c *LineUserController) resolveLineRecipient(
	ctx context.Context,
	ownerID, apartmentID, roomID bson.ObjectID,
) (*models.ApartmentLineSettings, *models.ApartmentLineUser, string, string) {
	settings, err := c.Settings.GetByApartment(ctx, ownerID, apartmentID)
	if err != nil || settings.ChannelAccessToken == "" {
		return nil, nil, "ยังไม่ได้ตั้งค่า LINE ของหอพักนี้", "no_settings"
	}
	user, err := c.Users.GetActiveByRoom(ctx, ownerID, apartmentID, roomID)
	if err != nil {
		return nil, nil, "โหลดผู้ใช้ LINE ของห้องไม่สำเร็จ", "lookup_failed"
	}
	if user == nil {
		return nil, nil, "ห้องนี้ยังไม่มีผู้เช่าที่เชื่อม LINE — กรุณาสร้างรหัสเชื่อมก่อน", "room_not_linked"
	}
	return settings, user, "", ""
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

func (c *LineUserController) resolveApartment(
	w http.ResponseWriter, r *http.Request,
) (bson.ObjectID, bson.ObjectID, bool) {
	ownerID, err := helpers.CurrentUserID(r.Context())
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
	if _, err := c.Apartments.GetOwned(ctx, ownerID, apartmentID); err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่ใช่เจ้าของ", "not_found")
		return bson.ObjectID{}, bson.ObjectID{}, false
	}
	return ownerID, apartmentID, true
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
	return fmt.Sprintf("ประจำเดือน %s %d", thaiMonths[month], year+543)
}

func formatThaiDateString(yyyymmdd string) string {
	t, err := time.Parse("2006-01-02", yyyymmdd)
	if err != nil {
		return yyyymmdd
	}
	return fmt.Sprintf("%02d/%02d/%d", t.Day(), t.Month(), t.Year()+543)
}

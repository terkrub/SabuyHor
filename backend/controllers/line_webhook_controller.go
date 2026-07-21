package controllers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// slipAIPause is how long the AI stays silent toward a tenant right after they
// send a payment slip, so the bot doesn't chat over the payment while it's being
// verified. Short on purpose: the SlipVerifier settles the common case in
// seconds, and a long pause leaves the tenant unable to ask the bot anything.
// Retries (10-min interval, 1-hour deadline) outlive this window — that's fine,
// the owner's ตรวจสอบสลิป queue owns the slow path, not the chat pause.
const slipAIPause = 1 * time.Minute

// LineWebhookController is the public-facing endpoint LINE calls when bot
// users follow/unfollow/message the apartment's bot.
//
// Auth model: NO JWT auth. Trust is established by:
//
//  1. The URL is apartment-scoped (.../webhook/{apartmentId})
//  2. Each apartment's settings store the channel secret
//  3. Each request's X-Line-Signature is HMAC-verified against that secret
//
// If verification fails we return 401 and ignore the body.
type LineWebhookController struct {
	Settings *repositories.ApartmentLineSettingsRepository
	Users    *repositories.ApartmentLineUserRepository
	Codes    *repositories.RoomLineLinkCodeRepository
	// Events deduplicates redelivered webhook payloads using LINE's
	// per-event webhookEventId. Without this, redelivery (which LINE may
	// trigger after timeouts or retries) would double-process events:
	// duplicate AI replies, double-consumed link codes, etc.
	Events *repositories.LineWebhookEventRepository
	// AI is optional. When nil OR when the apartment has ai_enabled=false,
	// the webhook keeps its original "please type a 6-digit code" reply for
	// free-text messages.
	AI *LineAIHandler
	// SlipVerifier is optional. When wired, inbound images with a QR
	// code kick off EasySlip verification + bill-match-and-mark-paid.
	// nil falls back to the simple "ack and pause AI" path.
	SlipVerifier *SlipVerifier
	// Maintenance + MaintenanceImages: when wired, inbound images WITHOUT a
	// QR code become maintenance photos (the "photo-anytime" repair flow) —
	// attached to the tenant's open request, or held as an orphan for the AI
	// to file against. nil keeps the original silent-drop behaviour.
	Maintenance       *repositories.MaintenanceRequestRepository
	MaintenanceImages *repositories.MaintenanceAttachmentRepository
}

func NewLineWebhookController(
	settings *repositories.ApartmentLineSettingsRepository,
	users *repositories.ApartmentLineUserRepository,
	codes *repositories.RoomLineLinkCodeRepository,
	events *repositories.LineWebhookEventRepository,
	ai *LineAIHandler,
	slipVerifier *SlipVerifier,
) *LineWebhookController {
	return &LineWebhookController{
		Settings:     settings,
		Users:        users,
		Codes:        codes,
		Events:       events,
		AI:           ai,
		SlipVerifier: slipVerifier,
	}
}

// LINE webhook event subset we care about. Other event types (postback,
// videoplayed, etc.) are accepted but ignored.
type lineWebhookBody struct {
	Destination string             `json:"destination"`
	Events      []lineWebhookEvent `json:"events"`
}

type lineWebhookEvent struct {
	Type       string              `json:"type"` // follow / unfollow / message / etc.
	ReplyToken string              `json:"replyToken,omitempty"`
	Source     lineWebhookSource   `json:"source"`
	Timestamp  int64               `json:"timestamp"`
	Message    *lineWebhookMessage `json:"message,omitempty"`
	// WebhookEventID is LINE's unique ID for each event. Same ID is reused
	// when LINE redelivers the event, which we dedup against in `Handle`.
	WebhookEventID string `json:"webhookEventId,omitempty"`
}

type lineWebhookSource struct {
	Type   string `json:"type"` // user / group / room
	UserID string `json:"userId"`
}

type lineWebhookMessage struct {
	Type string `json:"type"` // text / image / sticker / ...
	ID   string `json:"id,omitempty"`
	Text string `json:"text,omitempty"`
}

// Matches a 6-digit code with permissive whitespace.
var sixDigitCode = regexp.MustCompile(`^\s*(\d{6})\s*$`)

// Handle is wired at POST /api/line/webhook/{apartmentId} (PUBLIC route).
func (c *LineWebhookController) Handle(w http.ResponseWriter, r *http.Request) {
	apartmentID, ok := parseObjectIDPath(r, "apartmentId")
	if !ok {
		http.Error(w, "invalid apartmentId", http.StatusBadRequest)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "read body", http.StatusBadRequest)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	settings, err := c.Settings.GetByApartmentForWebhook(ctx, apartmentID)
	if err != nil {
		// Don't leak whether the apartment exists; treat unknown as unauth.
		http.Error(w, "unauthorised", http.StatusUnauthorized)
		return
	}

	signature := r.Header.Get("X-Line-Signature")
	if !helpers.VerifyLineSignature(settings.ChannelSecret, body, signature) {
		http.Error(w, "bad signature", http.StatusUnauthorized)
		return
	}

	var payload lineWebhookBody
	if err := json.Unmarshal(body, &payload); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}

	client := helpers.NewLineClient(settings.ChannelAccessToken)

	for _, ev := range payload.Events {
		if ev.Source.Type != "user" || ev.Source.UserID == "" {
			continue
		}

		// Dedup: skip events we've already processed. LINE may redeliver
		// the same logical event more than once (after timeouts, network
		// issues, or when "Webhook redelivery" is enabled in the channel
		// settings). The repository uses a unique-index insert so two
		// concurrent goroutines can't both win the race.
		//
		// Events without a WebhookEventID (legacy / malformed) fall through
		// and process — we'd rather risk a rare duplicate than drop a
		// real event entirely.
		if c.Events != nil && ev.WebhookEventID != "" {
			fresh, err := c.Events.MarkProcessed(ctx, ev.WebhookEventID, ev.Type, apartmentID)
			if err != nil {
				log.Printf("webhook dedup error apartment=%s event=%s: %v",
					apartmentID.Hex(), ev.WebhookEventID, err)
				// Fail open — better to occasionally double-process than
				// to drop events when Mongo is having a moment.
			} else if !fresh {
				log.Printf("webhook duplicate skipped apartment=%s event=%s type=%s",
					apartmentID.Hex(), ev.WebhookEventID, ev.Type)
				continue
			}
		}

		switch ev.Type {
		case "follow":
			c.handleFollow(ctx, client, settings.OwnerID, apartmentID, ev)
		case "unfollow":
			_ = c.Users.MarkUnfollowed(ctx, apartmentID, ev.Source.UserID)
		case "message":
			c.handleMessage(ctx, client, settings, ev)
		}
	}

	// LINE retries non-2xx responses, so always 200 once signature passes.
	w.WriteHeader(http.StatusOK)
}

func (c *LineWebhookController) handleFollow(
	ctx context.Context,
	client *helpers.LineClient,
	ownerID, apartmentID bson.ObjectID,
	ev lineWebhookEvent,
) {
	displayName, pictureURL := "", ""
	if profile, err := client.GetProfile(ctx, ev.Source.UserID); err == nil {
		displayName = profile.DisplayName
		pictureURL = profile.PictureURL
	}

	_, _ = c.Users.FindOrCreate(ctx, ownerID, apartmentID, ev.Source.UserID, displayName, pictureURL)

	if ev.ReplyToken != "" {
		welcome := "ยินดีต้อนรับเข้าสู่ระบบของหอพัก 🏠\n\n" +
			"กรุณาพิมพ์รหัส 6 หลักที่เจ้าของหอพักให้คุณ เพื่อเชื่อมโยง LINE ของคุณกับห้องที่คุณพัก\n" +
			"(เช่น 482917)"
		_ = client.Reply(ctx, ev.ReplyToken, []helpers.LineMessage{helpers.LineTextMessage(welcome)})
	}
}

func (c *LineWebhookController) handleMessage(
	ctx context.Context,
	client *helpers.LineClient,
	settings *models.ApartmentLineSettings,
	ev lineWebhookEvent,
) {
	if ev.Message == nil {
		return
	}

	// Image messages — scan for a QR code (PromptPay / bank transfer
	// confirmations almost always include one). Reply only when a QR is
	// found; silent otherwise so non-payment images don't get a bot ack.
	// Deterministic local scan — no LLM call, runs in ~10ms.
	if ev.Message.Type == "image" && settings.AIEnabled && ev.Message.ID != "" {
		// Same human-takeover gate as text. If owner is in the chat,
		// don't scan or reply — owner will deal with the image.
		if user, err := c.Users.Get(ctx, settings.ApartmentID, ev.Source.UserID); err == nil &&
			user.AIPausedUntil != nil && user.AIPausedUntil.After(time.Now()) {
			return
		}
		go c.runImageQRDetect(settings.OwnerID, settings.ApartmentID, ev.Source.UserID, ev.Message.ID, settings.ChannelAccessToken)
		return
	}

	if ev.Message.Type != "text" {
		return
	}

	displayName, pictureURL := "", ""
	if profile, err := client.GetProfile(ctx, ev.Source.UserID); err == nil {
		displayName = profile.DisplayName
		pictureURL = profile.PictureURL
	}
	_, _ = c.Users.FindOrCreate(ctx, settings.OwnerID, settings.ApartmentID, ev.Source.UserID, displayName, pictureURL)

	// 6-digit codes always take priority — they're the link path, not a
	// chat message. AI never sees them.
	if m := sixDigitCode.FindStringSubmatch(ev.Message.Text); m != nil {
		c.tryLink(ctx, client, settings.ApartmentID, ev, m[1])
		return
	}

	// Free-text path → AI if the apartment has opted in AND we have an AI
	// handler configured (i.e. LLM_API_KEY is set on the server).
	if settings.AIEnabled && c.AI != nil {
		// Human-takeover gate: if the owner has paused AI for this user
		// (or the AI itself paused via request_human_admin), skip the
		// agent entirely so admin replies in OA Manager don't compete
		// with bot output.
		if user, err := c.Users.Get(ctx, settings.ApartmentID, ev.Source.UserID); err == nil &&
			user.AIPausedUntil != nil && user.AIPausedUntil.After(time.Now()) {
			log.Printf("ai paused — skipping reply: apartment=%s line=%s until=%s",
				settings.ApartmentID.Hex(), ev.Source.UserID, user.AIPausedUntil.Format(time.RFC3339))
			return
		}
		// AI replies can take multiple seconds (LLM round-trips + tool
		// calls). LINE's reply token expires in ~1 minute but the push
		// API works without a token, so we use Push to avoid racing.
		go c.runAIReply(settings.OwnerID, settings.ApartmentID, ev.Source.UserID, ev.Message.Text, settings.ChannelAccessToken)
		return
	}

	if ev.ReplyToken != "" {
		ack := "ขอบคุณสำหรับข้อความค่ะ 😊 หากต้องการเชื่อม LINE ของคุณกับห้องพัก กรุณาพิมพ์รหัส 6 หลักที่ได้รับจากเจ้าของหอ"
		_ = client.Reply(ctx, ev.ReplyToken, []helpers.LineMessage{helpers.LineTextMessage(ack)})
	}
}

// runAIReply runs the agent in the background so we don't block the
// webhook acknowledgement (LINE retries non-2xx and we want every event
// to ack fast). Uses Push instead of Reply because tool-using agent loops
// can take longer than the reply token's lifetime.
func (c *LineWebhookController) runAIReply(
	ownerID, apartmentID bson.ObjectID,
	lineUserID, message, accessToken string,
) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	reply, err := c.AI.Handle(ctx, ownerID, apartmentID, lineUserID, message)
	if err != nil {
		log.Printf("ai handler error apartment=%s line=%s: %v", apartmentID.Hex(), lineUserID, err)
		return
	}
	if reply == "" {
		return
	}
	client := helpers.NewLineClient(accessToken)
	if err := client.Push(ctx, lineUserID, []helpers.LineMessage{helpers.LineTextMessage(reply)}); err != nil {
		log.Printf("ai push error apartment=%s line=%s: %v", apartmentID.Hex(), lineUserID, err)
	}
}

// runImageQRDetect downloads an inbound LINE image and scans it locally
// for a QR code. When a QR is found AND the tenant is room-linked:
//
//  1. Pauses the AI for this user for 15 minutes so the bot stops
//     replying to any follow-up text ("ห้อง 101 ค่าน้ำ", "แบ่งจ่ายสองเดือน").
//     The owner takes over in OA Manager.
//  2. Hands off to SlipVerifier (if wired) which calls EasySlip,
//     verifies receiver, matches against unpaid bills, and pushes the
//     appropriate ack message based on the outcome. Falls back to a
//     generic ack when SlipVerifier isn't wired.
//
// Unlinked tenants: silently drop. They haven't completed onboarding;
// the owner has no room to credit the payment to anyway.
func (c *LineWebhookController) runImageQRDetect(
	ownerID, apartmentID bson.ObjectID,
	lineUserID, messageID, accessToken string,
) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client := helpers.NewLineClient(accessToken)
	data, mime, err := client.GetMessageContent(ctx, messageID)
	if err != nil {
		log.Printf("image fetch error apartment=%s line=%s msg=%s: %v",
			apartmentID.Hex(), lineUserID, messageID, err)
		return
	}

	payload, hasQR, err := helpers.DetectQRCode(data, mime)
	if err != nil {
		log.Printf("qr decode error apartment=%s line=%s msg=%s: %v",
			apartmentID.Hex(), lineUserID, messageID, err)
		return
	}
	log.Printf("image qr scan apartment=%s line=%s msg=%s hasQR=%v payloadLen=%d",
		apartmentID.Hex(), lineUserID, messageID, hasQR, len(payload))

	if !hasQR {
		// Not a payment slip → treat as a maintenance photo (photo-anytime
		// repair flow). Stored + attached to an open request, or held as an
		// orphan the AI links when the tenant describes the issue.
		c.handleMaintenanceImage(ctx, client, ownerID, apartmentID, lineUserID, data, mime)
		return
	}

	// Gate on room-link: unlinked tenants have nothing for the owner to
	// credit the payment to. Skip the whole flow.
	user, err := c.Users.Get(ctx, apartmentID, lineUserID)
	if err != nil || user == nil || user.RoomID == nil {
		log.Printf("slip from unlinked user — skipping apartment=%s line=%s",
			apartmentID.Hex(), lineUserID)
		return
	}

	// Briefly pause the AI so the bot doesn't try to chat with the
	// tenant's follow-up text. Owner handles via OA Manager (or the
	// SlipVerifier auto-pay path settles things in seconds).
	until := time.Now().Add(slipAIPause)
	if _, err := c.Users.SetAIPause(ctx, apartmentID, lineUserID, until); err != nil {
		log.Printf("slip pause-ai error apartment=%s line=%s: %v",
			apartmentID.Hex(), lineUserID, err)
	}

	// Hand off to the verifier only when (a) it's wired (EasySlip key
	// configured) AND (b) this apartment has opted in to the paid
	// auto-verify feature. The verifier owns the LINE ack from here.
	if c.SlipVerifier != nil && c.SlipVerifier.FeatureEnabled(ctx, ownerID, apartmentID) {
		_, err := c.SlipVerifier.NewSlipReceived(ctx, SlipIntake{
			OwnerID:     ownerID,
			ApartmentID: apartmentID,
			RoomID:      *user.RoomID,
			LineUserID:  lineUserID,
			MessageID:   messageID,
			QRPayload:   payload,
			ImageData:   data,
			ImageMime:   mime,
			AccessToken: accessToken,
		})
		if err != nil {
			log.Printf("slip intake error apartment=%s line=%s: %v",
				apartmentID.Hex(), lineUserID, err)
		}
		return
	}

	// Auto-verify is OFF (or EasySlip not configured): just ack the
	// slip + the AI pause we already set lets the owner handle it
	// manually in OA Manager.
	reply := "ขอบคุณค่ะ ได้รับสลิปแล้ว 🧾\nเจ้าของหอจะตรวจสอบและตอบกลับเร็วๆ นี้นะคะ"
	if err := client.Push(ctx, lineUserID, []helpers.LineMessage{helpers.LineTextMessage(reply)}); err != nil {
		log.Printf("image ack push error apartment=%s line=%s: %v",
			apartmentID.Hex(), lineUserID, err)
	}
}

// handleMaintenanceImage stores a non-slip tenant photo for the maintenance
// flow. If the tenant has a recently-active open request, the photo attaches
// to it directly; otherwise it's held as an "orphan" and the tenant is asked
// what's wrong so the AI can file a request (which links the orphan). Only
// room-linked tenants are served — the owner needs a room to assign work to.
func (c *LineWebhookController) handleMaintenanceImage(
	ctx context.Context,
	client *helpers.LineClient,
	ownerID, apartmentID bson.ObjectID,
	lineUserID string,
	data []byte, mime string,
) {
	if c.Maintenance == nil || c.MaintenanceImages == nil {
		return // feature not wired → original silent-drop behaviour
	}
	if !strings.HasPrefix(mime, "image/") {
		return
	}
	// Belt-and-suspenders: LINE already caps content at 10MB, but never trust
	// the upstream blindly before persisting bytes.
	if len(data) > 10<<20 {
		log.Printf("maintenance image too large (%d bytes) apartment=%s line=%s", len(data), apartmentID.Hex(), lineUserID)
		return
	}
	user, err := c.Users.Get(ctx, apartmentID, lineUserID)
	if err != nil || user == nil || user.RoomID == nil {
		return // unlinked tenant — nowhere to assign the work
	}

	// Shrink for storage. Repair photos are for the owner to eyeball, not
	// pixel-perfect evidence, so a bounded JPEG keeps Mongo lean (a phone photo
	// is ~2-4MB raw → ~150-300KB here). Best-effort: returns the original bytes
	// unchanged if it can't be re-encoded smaller.
	data, mime = helpers.CompressPhoto(data, mime, 1280, 80)

	att := &models.MaintenanceAttachment{
		OwnerID:     ownerID,
		ApartmentID: apartmentID,
		RoomID:      *user.RoomID,
		LineUserID:  lineUserID,
		MimeType:    mime,
		Data:        data,
	}

	// Any open (pending/in_progress) request → attach the photo to it; the
	// tenant is adding evidence to an unresolved issue. No recency gate — an
	// open request is open however long ago the owner last touched it. A DB
	// error falls through to the orphan path so the photo is never lost.
	open, openErr := c.Maintenance.GetLatestOpenByLineUser(ctx, apartmentID, lineUserID)
	if openErr != nil {
		log.Printf("maintenance open-lookup error apartment=%s line=%s: %v", apartmentID.Hex(), lineUserID, openErr)
	}
	if open != nil {
		att.MaintenanceRequestID = open.ID
		if _, err := c.MaintenanceImages.Create(ctx, att); err != nil {
			log.Printf("maintenance image store error apartment=%s line=%s: %v", apartmentID.Hex(), lineUserID, err)
			return
		}
		if incErr := c.Maintenance.IncImageCount(ctx, open.ID, 1); incErr != nil {
			log.Printf("maintenance image-count error req=%s: %v", open.ID.Hex(), incErr)
		}
		reply := "ได้รับรูปแล้วค่ะ 📷 แนบกับเรื่องแจ้งซ่อมห้อง " + open.RoomNumber + " เรียบร้อยค่ะ"
		_ = client.Push(ctx, lineUserID, []helpers.LineMessage{helpers.LineTextMessage(reply)})
		return
	}

	// Orphan: store unlinked, ask what's wrong. The AI's create_maintenance_request
	// links it when the tenant describes the issue.
	if _, err := c.MaintenanceImages.Create(ctx, att); err != nil {
		log.Printf("maintenance orphan image store error apartment=%s line=%s: %v", apartmentID.Hex(), lineUserID, err)
		return
	}
	reply := "ได้รับรูปแล้วค่ะ 📷 ต้องการแจ้งซ่อมเรื่องอะไรคะ พิมพ์บอกปัญหาได้เลยค่ะ"
	_ = client.Push(ctx, lineUserID, []helpers.LineMessage{helpers.LineTextMessage(reply)})
}

func (c *LineWebhookController) tryLink(
	ctx context.Context,
	client *helpers.LineClient,
	apartmentID bson.ObjectID,
	ev lineWebhookEvent,
	code string,
) {
	consumed, err := c.Codes.Consume(ctx, apartmentID, code)
	if err != nil {
		var msg string
		if errors.Is(err, repositories.ErrNotFound) {
			msg = "❌ รหัสไม่ถูกต้องหรือหมดอายุ — โปรดตรวจสอบกับเจ้าของหอพัก"
		} else {
			msg = "เกิดข้อผิดพลาดในระบบ กรุณาลองใหม่อีกครั้ง"
		}
		if ev.ReplyToken != "" {
			_ = client.Reply(ctx, ev.ReplyToken, []helpers.LineMessage{helpers.LineTextMessage(msg)})
		}
		return
	}

	// An OWNER code binds the sender's LINE account as the apartment owner's,
	// so owner-side notifications reach them. No room is involved.
	if consumed.IsOwnerCode() {
		if err := c.Settings.SetOwnerLineUserID(ctx, apartmentID, ev.Source.UserID); err != nil {
			log.Printf("owner line link error apartment=%s line=%s: %v",
				apartmentID.Hex(), ev.Source.UserID, err)
			if ev.ReplyToken != "" {
				_ = client.Reply(ctx, ev.ReplyToken, []helpers.LineMessage{
					helpers.LineTextMessage("เกิดข้อผิดพลาดในการเชื่อมโยง กรุณาลองใหม่อีกครั้ง"),
				})
			}
			return
		}
		if ev.ReplyToken != "" {
			_ = client.Reply(ctx, ev.ReplyToken, []helpers.LineMessage{
				helpers.LineTextMessage("✅ เชื่อม LINE เจ้าของหอสำเร็จ\n\n" +
					"ต่อจากนี้คุณจะได้รับแจ้งเตือนฝั่งเจ้าของหอทาง LINE นี้ เช่น สลิปที่รอตรวจสอบ และคำขอจากผู้เช่า"),
			})
		}
		return
	}

	if _, err := c.Users.LinkRoom(ctx, apartmentID, ev.Source.UserID, consumed.RoomID); err != nil {
		if ev.ReplyToken != "" {
			_ = client.Reply(ctx, ev.ReplyToken, []helpers.LineMessage{
				helpers.LineTextMessage("เกิดข้อผิดพลาดในการเชื่อมโยง กรุณาลองใหม่อีกครั้ง"),
			})
		}
		return
	}

	if ev.ReplyToken != "" {
		var b strings.Builder
		b.WriteString("✅ เชื่อมโยง LINE สำเร็จ\n\n")
		b.WriteString("ห้องของคุณ: ")
		b.WriteString(consumed.RoomNumber)
		b.WriteString("\n\nต่อจากนี้คุณจะได้รับบิลค่าเช่าและประกาศจากหอพักทาง LINE นี้")
		_ = client.Reply(ctx, ev.ReplyToken, []helpers.LineMessage{helpers.LineTextMessage(b.String())})
	}
}

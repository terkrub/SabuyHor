package controllers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/repositories"
)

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
}

func NewLineWebhookController(
	settings *repositories.ApartmentLineSettingsRepository,
	users *repositories.ApartmentLineUserRepository,
	codes *repositories.RoomLineLinkCodeRepository,
) *LineWebhookController {
	return &LineWebhookController{
		Settings: settings,
		Users:    users,
		Codes:    codes,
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
}

type lineWebhookSource struct {
	Type   string `json:"type"` // user / group / room
	UserID string `json:"userId"`
}

type lineWebhookMessage struct {
	Type string `json:"type"` // text / image / sticker / ...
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
		switch ev.Type {
		case "follow":
			c.handleFollow(ctx, client, settings.OwnerID, apartmentID, ev)
		case "unfollow":
			_ = c.Users.MarkUnfollowed(ctx, apartmentID, ev.Source.UserID)
		case "message":
			c.handleMessage(ctx, client, settings.OwnerID, apartmentID, ev)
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
	ownerID, apartmentID bson.ObjectID,
	ev lineWebhookEvent,
) {
	if ev.Message == nil || ev.Message.Type != "text" {
		return
	}

	displayName, pictureURL := "", ""
	if profile, err := client.GetProfile(ctx, ev.Source.UserID); err == nil {
		displayName = profile.DisplayName
		pictureURL = profile.PictureURL
	}
	_, _ = c.Users.FindOrCreate(ctx, ownerID, apartmentID, ev.Source.UserID, displayName, pictureURL)

	if m := sixDigitCode.FindStringSubmatch(ev.Message.Text); m != nil {
		c.tryLink(ctx, client, apartmentID, ev, m[1])
		return
	}

	if ev.ReplyToken != "" {
		ack := "ขอบคุณสำหรับข้อความค่ะ 😊 หากต้องการเชื่อม LINE ของคุณกับห้องพัก กรุณาพิมพ์รหัส 6 หลักที่ได้รับจากเจ้าของหอ"
		_ = client.Reply(ctx, ev.ReplyToken, []helpers.LineMessage{helpers.LineTextMessage(ack)})
	}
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

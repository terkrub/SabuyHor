package helpers

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ─── LINE Webhook signature verification ────────────────────────────────────

// VerifyLineSignature returns true when `signature` (the value of the
// X-Line-Signature header) matches HMAC-SHA256(channelSecret, body), base64.
// Uses constant-time compare to avoid timing leaks.
func VerifyLineSignature(channelSecret string, body []byte, signature string) bool {
	if channelSecret == "" || signature == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(channelSecret))
	mac.Write(body)
	expected := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(signature))
}

// ─── LINE Messaging API client ──────────────────────────────────────────────

// LineClient is a minimal client for the messaging API endpoints we need.
// The channel access token is bound to a single client instance — one client
// per apartment when multi-tenanting.
type LineClient struct {
	AccessToken string
	HTTP        *http.Client
	// BaseURL overrides the LINE API origin — tests point it at a stub.
	// Empty = the real https://api.line.me.
	BaseURL string
}

// apiBase returns the effective API origin.
func (c *LineClient) apiBase() string {
	if c.BaseURL != "" {
		return c.BaseURL
	}
	return lineAPIBase
}

func NewLineClient(accessToken string) *LineClient {
	return &LineClient{
		AccessToken: accessToken,
		HTTP:        &http.Client{Timeout: 10 * time.Second},
	}
}

const lineAPIBase = "https://api.line.me"

// LineProfile is the shape of GET /v2/bot/profile/{userId}.
type LineProfile struct {
	UserID        string `json:"userId"`
	DisplayName   string `json:"displayName"`
	PictureURL    string `json:"pictureUrl"`
	StatusMessage string `json:"statusMessage"`
	Language      string `json:"language"`
}

// GetProfile fetches public profile info for a LINE user. The user must have
// added the bot as a friend or sent it a message — otherwise LINE returns 404.
func (c *LineClient) GetProfile(ctx context.Context, userID string) (*LineProfile, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.apiBase()+"/v2/bot/profile/"+userID, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.AccessToken)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("line: profile %d: %s", resp.StatusCode, string(body))
	}
	var p LineProfile
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil {
		return nil, err
	}
	return &p, nil
}

// LineMessage is the polymorphic shape used by both reply and push endpoints.
// We keep it as map[string]any so callers can construct text/flex/image
// messages without a forest of typed structs.
type LineMessage = map[string]any

// Reply uses the reply token from a webhook event. The token is single-use
// and expires fast (< 1 minute), so don't cache it.
func (c *LineClient) Reply(ctx context.Context, replyToken string, messages []LineMessage) error {
	body := map[string]any{
		"replyToken": replyToken,
		"messages":   messages,
	}
	return c.post(ctx, "/v2/bot/message/reply", body)
}

// Push sends a message to a known LINE user. Unlike Reply, this counts toward
// monthly push quota.
func (c *LineClient) Push(ctx context.Context, toUserID string, messages []LineMessage) error {
	body := map[string]any{
		"to":       toUserID,
		"messages": messages,
	}
	return c.post(ctx, "/v2/bot/message/push", body)
}

// LineBotInfo is the shape of /v2/bot/info.
type LineBotInfo struct {
	UserID         string `json:"userId"`
	BasicID        string `json:"basicId"`
	PremiumID      string `json:"premiumId"`
	DisplayName    string `json:"displayName"`
	PictureURL     string `json:"pictureUrl"`
	ChatMode       string `json:"chatMode"`
	MarkAsReadMode string `json:"markAsReadMode"`
}

// GetMessageContent downloads the binary content of a message (image,
// video, audio, file). Image/video/audio bytes live on the data-API host
// (api-data.line.me), not the main bot API host.
//
// Returns the raw bytes, the Content-Type LINE reported, or an error.
// Caller should cap the size before reading — we set a 10 MB limit which
// matches LINE's documented per-message ceiling.
func (c *LineClient) GetMessageContent(ctx context.Context, messageID string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://api-data.line.me/v2/bot/message/"+messageID+"/content", nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.AccessToken)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, "", fmt.Errorf("line: content %d: %s", resp.StatusCode, string(body))
	}
	const maxBytes = 10 << 20 // 10 MB
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxBytes {
		return nil, "", fmt.Errorf("line: content too large (>%d bytes)", maxBytes)
	}
	mime := resp.Header.Get("Content-Type")
	return data, mime, nil
}

// GetBotInfo hits /v2/bot/info as a lightweight credential check.
func (c *LineClient) GetBotInfo(ctx context.Context) (*LineBotInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.apiBase()+"/v2/bot/info", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.AccessToken)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("line: bot info %d: %s", resp.StatusCode, string(body))
	}
	var info LineBotInfo
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return nil, err
	}
	return &info, nil
}

func (c *LineClient) post(ctx context.Context, path string, body any) error {
	buf, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.apiBase()+path, bytes.NewReader(buf))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("line: %s %d: %s", path, resp.StatusCode, string(respBody))
	}
	return nil
}

// ─── Message builders ───────────────────────────────────────────────────────

// LineTextMessage builds a plain text message (max 5000 chars).
func LineTextMessage(text string) LineMessage {
	if len(text) > 5000 {
		text = text[:5000]
	}
	return LineMessage{"type": "text", "text": text}
}

// LineImageMessage builds an image-type bubble. Both URLs must be public
// HTTPS, JPEG or PNG, ≤10 MB. Using the same URL for original + preview
// is fine — LINE will show the thumbnail in the timeline and the full
// image on tap.
func LineImageMessage(originalURL, previewURL string) LineMessage {
	if previewURL == "" {
		previewURL = originalURL
	}
	return LineMessage{
		"type":               "image",
		"originalContentUrl": originalURL,
		"previewImageUrl":    previewURL,
	}
}

// RenderTemplate replaces `{key}` placeholders in tpl with values from vars.
// Unknown placeholders are left as-is (so a typo like {tenent} stays visible
// for the owner to spot in preview rather than silently disappearing).
//
// Empty tpl returns empty.
func RenderTemplate(tpl string, vars map[string]string) string {
	if tpl == "" {
		return ""
	}
	out := tpl
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{"+k+"}", v)
	}
	return out
}

// BillFlexPayload is the minimal data the bill flex bubble needs.
type BillFlexPayload struct {
	HeaderTitle  string  // "🏠 บิลค่าเช่า" / "🏠 บิลแรกเข้า"
	BusinessName string  // apartment name
	RoomNumber   string  // "M105"
	TenantName   string  // current tenant
	PeriodLabel  string  // "เดือนเมษายน 2569" / "วันที่ย้ายเข้า 26/04/2569"
	BillNumber   string
	GrandTotal   float64
	DueNotice    string // optional, displayed beneath totals
	ViewURL      string // public signed URL
	// DueDateLabel is the Thai-formatted due date ("5 สิงหาคม 2569");
	// rendered as its own row when present.
	DueDateLabel string
	// PenaltyAmount / PenaltyPerDay / DaysOverdue describe the live late
	// fee. When PenaltyAmount > 0 the bubble shows a breakdown (base +
	// penalty + net total) and an overdue alert band. Zero = clean bill.
	PenaltyAmount float64
	PenaltyPerDay float64
	DaysOverdue   int
}

// flexInfoRow is a two-column label/value row (gray label left, value
// right-aligned) shared by the bill bubbles — the "receipt" layout.
func flexInfoRow(label, value, valueColor string, boldValue bool) map[string]any {
	v := map[string]any{
		"type": "text", "text": value, "size": "sm", "flex": 5,
		"align": "end", "wrap": true, "color": "#1f2937",
	}
	if valueColor != "" {
		v["color"] = valueColor
	}
	if boldValue {
		v["weight"] = "bold"
	}
	return map[string]any{
		"type": "box", "layout": "baseline", "spacing": "sm",
		"contents": []any{
			map[string]any{"type": "text", "text": label, "size": "sm", "color": "#8c8c8c", "flex": 3},
			v,
		},
	}
}

// billBreakdownRows renders the money block shared by every bill bubble.
// With no penalty it's a single net-total row; with a penalty it becomes
//
//	ยอดบิล                    4,100.00 บาท
//	ค่าปรับล่าช้า 10 วัน       +1,000.00 บาท   (red)
//	(100 บาท/วัน นับจากวันครบกำหนด)
//	────────────────────────
//	ยอดชำระทั้งสิ้น            5,100.00 บาท   (red)
//
// accent is the bubble's theme color, used for the total when the bill
// is not overdue.
func billBreakdownRows(base, penalty, perDay float64, daysOverdue int, accent string) []any {
	rows := []any{map[string]any{"type": "separator", "margin": "lg"}}
	totalColor := accent
	if penalty > 0 {
		totalColor = "#dc2626"
		rows = append(rows,
			map[string]any{
				"type": "box", "layout": "baseline", "margin": "lg", "spacing": "sm",
				"contents": []any{
					map[string]any{"type": "text", "text": "ยอดบิล", "size": "sm", "color": "#8c8c8c", "flex": 3},
					map[string]any{"type": "text", "text": formatTHB(base) + " บาท", "size": "sm", "align": "end", "flex": 5, "color": "#1f2937"},
				},
			},
			map[string]any{
				"type": "box", "layout": "baseline", "spacing": "sm",
				"contents": []any{
					map[string]any{"type": "text", "text": fmt.Sprintf("ค่าปรับล่าช้า %d วัน", daysOverdue), "size": "sm", "color": "#dc2626", "flex": 3, "wrap": true},
					map[string]any{"type": "text", "text": "+" + formatTHB(penalty) + " บาท", "size": "sm", "align": "end", "flex": 5, "color": "#dc2626", "weight": "bold"},
				},
			},
		)
		if perDay > 0 {
			rows = append(rows, map[string]any{
				"type": "text", "text": fmt.Sprintf("(ค่าปรับ %s บาท/วัน นับจากวันครบกำหนด)", formatTHB(perDay)),
				"size": "xxs", "color": "#9ca3af", "wrap": true,
			})
		}
		rows = append(rows, map[string]any{"type": "separator", "margin": "md"})
	}
	rows = append(rows, map[string]any{
		"type": "box", "layout": "baseline", "margin": "lg", "spacing": "sm",
		"contents": []any{
			map[string]any{"type": "text", "text": "ยอดชำระทั้งสิ้น", "weight": "bold", "size": "md", "flex": 3, "color": "#1f2937"},
			map[string]any{"type": "text", "text": formatTHB(base+penalty) + " บาท", "weight": "bold", "size": "xl", "color": totalColor, "align": "end", "flex": 5},
		},
	})
	return rows
}

// overdueAlertBand is the red "เกินกำหนด" strip shown inside bill bubbles
// once a late fee applies.
func overdueAlertBand(daysOverdue int) map[string]any {
	return map[string]any{
		"type": "box", "layout": "vertical", "margin": "lg",
		"backgroundColor": "#fef2f2", "cornerRadius": "8px", "paddingAll": "10px",
		"contents": []any{
			map[string]any{
				"type": "text",
				"text": fmt.Sprintf("⚠️ เกินกำหนดชำระ %d วัน กรุณาชำระโดยเร็วที่สุด", daysOverdue),
				"size": "xs", "color": "#b91c1c", "wrap": true,
			},
		},
	}
}

// BillFlexMessage builds a Flex bubble that summarises a bill and links to
// the public view page. This is what tenants see in their LINE chat.
func BillFlexMessage(p BillFlexPayload) LineMessage {
	netTotal := p.GrandTotal + p.PenaltyAmount
	totalLine := fmt.Sprintf("%s บาท", formatTHB(netTotal))

	bodyContents := []any{
		map[string]any{
			"type":   "text",
			"text":   p.BusinessName,
			"weight": "bold",
			"size":   "sm",
			"color":  "#1e5a8a",
			"wrap":   true,
		},
		map[string]any{"type": "separator", "margin": "md"},
		map[string]any{
			"type": "box", "layout": "vertical", "margin": "md", "spacing": "sm",
			"contents": func() []any {
				rows := []any{flexInfoRow("ห้อง", p.RoomNumber, "#1f2937", true)}
				if p.TenantName != "" {
					rows = append(rows, flexInfoRow("ผู้เช่า", p.TenantName, "", false))
				}
				if p.PeriodLabel != "" {
					rows = append(rows, flexInfoRow("งวด", p.PeriodLabel, "", false))
				}
				if p.DueDateLabel != "" {
					dueColor := ""
					if p.DaysOverdue > 0 {
						dueColor = "#dc2626"
					}
					rows = append(rows, flexInfoRow("กำหนดชำระ", p.DueDateLabel, dueColor, p.DaysOverdue > 0))
				}
				return rows
			}(),
		},
	}
	bodyContents = append(bodyContents,
		billBreakdownRows(p.GrandTotal, p.PenaltyAmount, p.PenaltyPerDay, p.DaysOverdue, "#1e5a8a")...)
	if p.PenaltyAmount > 0 {
		bodyContents = append(bodyContents, overdueAlertBand(p.DaysOverdue))
	} else if strings.TrimSpace(p.DueNotice) != "" {
		bodyContents = append(bodyContents, map[string]any{
			"type": "text", "text": "⚠️ " + p.DueNotice, "size": "xs", "color": "#b91c1c", "wrap": true, "margin": "md",
		})
	}

	footer := map[string]any{
		"type": "box", "layout": "vertical", "spacing": "sm",
		"contents": []any{
			map[string]any{
				"type": "button", "style": "primary", "color": "#1e5a8a",
				"action": map[string]any{
					"type": "uri", "label": "ดูบิลฉบับเต็ม", "uri": p.ViewURL,
				},
			},
		},
	}

	bubble := map[string]any{
		"type": "bubble",
		"header": map[string]any{
			"type": "box", "layout": "vertical",
			"contents": []any{
				map[string]any{"type": "text", "text": p.HeaderTitle, "weight": "bold", "size": "lg", "color": "#ffffff"},
				map[string]any{"type": "text", "text": p.BillNumber, "size": "xs", "color": "#dbeafe"},
			},
			"backgroundColor": "#1e5a8a",
			"paddingAll":      "16px",
		},
		"body":   map[string]any{"type": "box", "layout": "vertical", "spacing": "sm", "contents": bodyContents},
		"footer": footer,
	}

	altText := fmt.Sprintf("%s ห้อง %s · %s", p.HeaderTitle, p.RoomNumber, totalLine)
	if p.DaysOverdue > 0 {
		altText = fmt.Sprintf("%s ห้อง %s · %s (เกินกำหนด %d วัน)", p.HeaderTitle, p.RoomNumber, totalLine, p.DaysOverdue)
	}
	return LineMessage{
		"type":     "flex",
		"altText":  altText,
		"contents": bubble,
	}
}

// LeaseFlexPayload is the data for the lease-contract signing bubble.
type LeaseFlexPayload struct {
	BusinessName   string // apartment / business name
	RoomNumber     string
	TenantName     string
	ContractNumber string
	PeriodLabel    string // "1 ส.ค. 2569 – 31 ก.ค. 2570"
	RentLine       string // "4,500.00 บาท/เดือน"
	SignURL        string // public /sign/<token> link
}

// LeaseFlexMessage builds the "อ่านและเซ็นสัญญา" bubble sent to the tenant.
// Teal header (vs the bills' navy) so contracts read as a different kind of
// document in the chat history.
func LeaseFlexMessage(p LeaseFlexPayload) LineMessage {
	bodyContents := []any{
		map[string]any{
			"type":   "text",
			"text":   p.BusinessName,
			"weight": "bold",
			"size":   "sm",
			"color":  "#0f766e",
			"wrap":   true,
		},
		map[string]any{
			"type": "box", "layout": "baseline", "margin": "md",
			"contents": []any{
				map[string]any{"type": "text", "text": "ห้อง", "size": "sm", "color": "#888888", "flex": 1},
				map[string]any{"type": "text", "text": p.RoomNumber, "size": "sm", "weight": "bold", "flex": 3},
			},
		},
	}
	if p.TenantName != "" {
		bodyContents = append(bodyContents, map[string]any{
			"type": "box", "layout": "baseline",
			"contents": []any{
				map[string]any{"type": "text", "text": "ผู้เช่า", "size": "sm", "color": "#888888", "flex": 1},
				map[string]any{"type": "text", "text": p.TenantName, "size": "sm", "flex": 3, "wrap": true},
			},
		})
	}
	if p.PeriodLabel != "" {
		bodyContents = append(bodyContents, map[string]any{
			"type": "box", "layout": "baseline",
			"contents": []any{
				map[string]any{"type": "text", "text": "ระยะเวลา", "size": "sm", "color": "#888888", "flex": 1},
				map[string]any{"type": "text", "text": p.PeriodLabel, "size": "sm", "flex": 3, "wrap": true},
			},
		})
	}
	if p.RentLine != "" {
		bodyContents = append(bodyContents,
			map[string]any{"type": "separator", "margin": "md"},
			map[string]any{
				"type": "box", "layout": "baseline", "margin": "md",
				"contents": []any{
					map[string]any{"type": "text", "text": "ค่าเช่า", "weight": "bold", "size": "md", "flex": 1},
					map[string]any{"type": "text", "text": p.RentLine, "weight": "bold", "size": "md", "color": "#0f766e", "align": "end", "flex": 2},
				},
			},
		)
	}
	bodyContents = append(bodyContents, map[string]any{
		"type": "text",
		"text": "กดปุ่มด้านล่างเพื่ออ่านสัญญาฉบับเต็มและลงลายมือชื่ออิเล็กทรอนิกส์",
		"size": "xs", "color": "#888888", "wrap": true, "margin": "md",
	})

	footer := map[string]any{
		"type": "box", "layout": "vertical", "spacing": "sm",
		"contents": []any{
			map[string]any{
				"type": "button", "style": "primary", "color": "#0f766e",
				"action": map[string]any{
					"type": "uri", "label": "อ่านและเซ็นสัญญา", "uri": p.SignURL,
				},
			},
		},
	}

	bubble := map[string]any{
		"type": "bubble",
		"header": map[string]any{
			"type": "box", "layout": "vertical",
			"contents": []any{
				map[string]any{"type": "text", "text": "📄 สัญญาเช่า", "weight": "bold", "size": "lg", "color": "#ffffff"},
				map[string]any{"type": "text", "text": p.ContractNumber, "size": "xs", "color": "#ccfbf1"},
			},
			"backgroundColor": "#0f766e",
			"paddingAll":      "16px",
		},
		"body":   map[string]any{"type": "box", "layout": "vertical", "spacing": "sm", "contents": bodyContents},
		"footer": footer,
	}

	altText := fmt.Sprintf("📄 สัญญาเช่า ห้อง %s · กดเพื่ออ่านและเซ็นสัญญา", p.RoomNumber)
	return LineMessage{
		"type":     "flex",
		"altText":  altText,
		"contents": bubble,
	}
}

// BillImageFlexPayload is what BillImageFlexMessage needs: a rendered image
// URL (for the hero), an optional PDF URL (for the download button), the
// already-substituted custom message text, and a short summary line.
type BillImageFlexPayload struct {
	HeaderTitle  string // "🏠 บิลค่าเช่า" / "🏠 บิลแรกเข้า"
	BusinessName string
	RoomNumber   string
	BillNumber   string
	GrandTotal   float64
	// CustomMessage is the owner-edited free-form text. May contain newlines.
	CustomMessage string
	// ImageURL is the public HTTPS URL of the rendered bill PNG/JPEG.
	ImageURL string
	// PDFURL is optional — when non-empty a "ดาวน์โหลด PDF" button is added.
	PDFURL string
	// FallbackViewURL points at the public bill page (always included as a
	// secondary "ดูบิลฉบับเต็ม" button).
	FallbackViewURL string
	// DueDateLabel + penalty trio: same semantics as BillFlexPayload —
	// PenaltyAmount > 0 turns the totals row into a full breakdown with
	// an overdue alert band.
	DueDateLabel  string
	PenaltyAmount float64
	PenaltyPerDay float64
	DaysOverdue   int
}

// BillImageFlexMessage builds a Flex bubble that combines:
//   - a hero image of the rendered bill (so the tenant sees totals at a glance)
//   - a body with the owner's custom message and the grand total
//   - a footer with download/view buttons
//
// If ImageURL is empty, this falls back to a body-only bubble (still includes
// the custom message and totals).
func BillImageFlexMessage(p BillImageFlexPayload) LineMessage {
	netTotal := p.GrandTotal + p.PenaltyAmount
	totalLine := fmt.Sprintf("%s บาท", formatTHB(netTotal))

	// Body: custom message (if any) → info rows → money breakdown.
	bodyContents := []any{}
	if msg := strings.TrimSpace(p.CustomMessage); msg != "" {
		bodyContents = append(bodyContents, map[string]any{
			"type": "text", "text": msg, "wrap": true, "size": "sm", "color": "#1f2937",
		})
		bodyContents = append(bodyContents, map[string]any{"type": "separator", "margin": "md"})
	}
	bodyContents = append(bodyContents, map[string]any{
		"type": "box", "layout": "horizontal", "margin": "md",
		"contents": []any{
			map[string]any{"type": "text", "text": "ห้อง " + p.RoomNumber, "size": "xs", "color": "#888888", "flex": 5},
			map[string]any{"type": "text", "text": p.BillNumber, "size": "xs", "color": "#888888", "align": "end", "flex": 5},
		},
	})
	if p.DueDateLabel != "" {
		dueColor := "#1f2937"
		if p.DaysOverdue > 0 {
			dueColor = "#dc2626"
		}
		bodyContents = append(bodyContents, map[string]any{
			"type": "box", "layout": "baseline", "margin": "sm", "spacing": "sm",
			"contents": []any{
				map[string]any{"type": "text", "text": "กำหนดชำระ", "size": "sm", "color": "#8c8c8c", "flex": 3},
				map[string]any{"type": "text", "text": p.DueDateLabel, "size": "sm", "align": "end", "flex": 5, "color": dueColor, "weight": "bold"},
			},
		})
	}
	bodyContents = append(bodyContents,
		billBreakdownRows(p.GrandTotal, p.PenaltyAmount, p.PenaltyPerDay, p.DaysOverdue, "#1e5a8a")...)
	if p.PenaltyAmount > 0 {
		bodyContents = append(bodyContents, overdueAlertBand(p.DaysOverdue))
	}

	// Footer buttons: PDF (primary) + View (secondary). At least one is
	// always present.
	footerButtons := []any{}
	if p.PDFURL != "" {
		footerButtons = append(footerButtons, map[string]any{
			"type": "button", "style": "primary", "color": "#1e5a8a", "height": "sm",
			"action": map[string]any{"type": "uri", "label": "ดาวน์โหลด PDF", "uri": p.PDFURL},
		})
	}
	if p.FallbackViewURL != "" {
		style := "secondary"
		if p.PDFURL == "" {
			style = "primary"
		}
		footerButtons = append(footerButtons, map[string]any{
			"type": "button", "style": style, "color": "#1e5a8a", "height": "sm",
			"action": map[string]any{"type": "uri", "label": "ดูบิลในเว็บ", "uri": p.FallbackViewURL},
		})
	}

	bubble := map[string]any{
		"type": "bubble",
		"size": "mega",
		"header": map[string]any{
			"type": "box", "layout": "vertical",
			"contents": []any{
				map[string]any{"type": "text", "text": p.HeaderTitle, "weight": "bold", "size": "md", "color": "#ffffff"},
				map[string]any{"type": "text", "text": p.BusinessName, "size": "xs", "color": "#dbeafe", "wrap": true},
			},
			"backgroundColor": "#1e5a8a",
			"paddingAll":      "12px",
		},
		"body": map[string]any{
			"type": "box", "layout": "vertical", "spacing": "sm",
			"contents": bodyContents,
		},
	}
	if p.ImageURL != "" {
		bubble["hero"] = map[string]any{
			"type":        "image",
			"url":         p.ImageURL,
			"size":        "full",
			"aspectRatio": "3:4",
			"aspectMode":  "fit",
			"backgroundColor": "#ffffff",
			"action": map[string]any{
				"type": "uri",
				"uri":  p.FallbackViewURL,
			},
		}
	}
	if len(footerButtons) > 0 {
		bubble["footer"] = map[string]any{
			"type": "box", "layout": "vertical", "spacing": "sm",
			"contents": footerButtons,
		}
	}

	altText := fmt.Sprintf("%s ห้อง %s · %s", p.HeaderTitle, p.RoomNumber, totalLine)
	if p.DaysOverdue > 0 {
		altText = fmt.Sprintf("%s ห้อง %s · %s (เกินกำหนด %d วัน)", p.HeaderTitle, p.RoomNumber, totalLine, p.DaysOverdue)
	}
	return LineMessage{
		"type":     "flex",
		"altText":  altText,
		"contents": bubble,
	}
}

// BillReminderFlexPayload feeds the overdue-reminder bubble pushed by the
// bill reminder worker (day 5, 10, 15, … past due).
type BillReminderFlexPayload struct {
	BusinessName  string
	RoomNumber    string
	PeriodLabel   string // "มิถุนายน 2569"
	BillNumber    string
	GrandTotal    float64 // base bill total (before penalty)
	PenaltyAmount float64
	PenaltyPerDay float64
	DaysOverdue   int
	DueDateLabel  string // Thai date the bill fell due
	ViewURL       string // public signed bill link
}

// BillReminderFlexMessage builds the red overdue-reminder bubble. Unlike the
// blue "new bill" bubbles this one leads with urgency: days-overdue badge in
// the header, breakdown with the growing late fee, and a pay/view button.
// The caller pairs it with the apartment's payment QR image in the same push.
func BillReminderFlexMessage(p BillReminderFlexPayload) LineMessage {
	netTotal := p.GrandTotal + p.PenaltyAmount
	totalLine := fmt.Sprintf("%s บาท", formatTHB(netTotal))

	bodyContents := []any{
		map[string]any{
			"type": "text", "text": p.BusinessName, "weight": "bold", "size": "sm",
			"color": "#b91c1c", "wrap": true,
		},
		map[string]any{"type": "separator", "margin": "md"},
		map[string]any{
			"type": "box", "layout": "vertical", "margin": "md", "spacing": "sm",
			"contents": func() []any {
				rows := []any{flexInfoRow("ห้อง", p.RoomNumber, "#1f2937", true)}
				if p.PeriodLabel != "" {
					rows = append(rows, flexInfoRow("งวด", p.PeriodLabel, "", false))
				}
				if p.DueDateLabel != "" {
					rows = append(rows, flexInfoRow("ครบกำหนดเมื่อ", p.DueDateLabel, "#dc2626", true))
				}
				return rows
			}(),
		},
	}
	bodyContents = append(bodyContents,
		billBreakdownRows(p.GrandTotal, p.PenaltyAmount, p.PenaltyPerDay, p.DaysOverdue, "#dc2626")...)
	bodyContents = append(bodyContents, map[string]any{
		"type": "text",
		"text": "หากชำระแล้ว กรุณาส่งสลิปในแชทนี้ได้เลยค่ะ 🙏",
		"size": "xs", "color": "#8c8c8c", "wrap": true, "margin": "lg",
	})

	bubble := map[string]any{
		"type": "bubble",
		"header": map[string]any{
			"type": "box", "layout": "vertical",
			"contents": []any{
				map[string]any{"type": "text", "text": "🔔 แจ้งเตือนค้างชำระ", "weight": "bold", "size": "lg", "color": "#ffffff"},
				map[string]any{"type": "text", "text": fmt.Sprintf("เกินกำหนด %d วัน · %s", p.DaysOverdue, p.BillNumber), "size": "xs", "color": "#fecaca"},
			},
			"backgroundColor": "#b91c1c",
			"paddingAll":      "16px",
		},
		"body": map[string]any{"type": "box", "layout": "vertical", "spacing": "sm", "contents": bodyContents},
	}
	// LINE rejects uri actions that aren't absolute — a caller with no
	// public base URL simply gets a button-less bubble.
	if strings.HasPrefix(p.ViewURL, "http") {
		bubble["footer"] = map[string]any{
			"type": "box", "layout": "vertical", "spacing": "sm",
			"contents": []any{
				map[string]any{
					"type": "button", "style": "primary", "color": "#dc2626",
					"action": map[string]any{
						"type": "uri", "label": "ดูบิล / ชำระเงิน", "uri": p.ViewURL,
					},
				},
			},
		}
	}

	altText := fmt.Sprintf("🔔 แจ้งเตือนค้างชำระ ห้อง %s · %s (เกินกำหนด %d วัน)", p.RoomNumber, totalLine, p.DaysOverdue)
	return LineMessage{
		"type":     "flex",
		"altText":  altText,
		"contents": bubble,
	}
}

func formatTHB(v float64) string {
	whole := int64(v)
	frac := int64((v - float64(whole)) * 100)
	if frac < 0 {
		frac = -frac
	}
	s := strconv.FormatInt(whole, 10)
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

// ─── Bill share token (public bill view) ────────────────────────────────────

// SignBillShareToken produces an opaque string that grants read-only access
// to a single bill's public-view JSON. Tokens are HMAC-signed with the
// server's JWT secret + the bill ID + an expiry.
//
// Layout: base64url(billID|hex(expiresUnix)|kind) || "." || base64url(hmac)
//
//	kind: "monthly" or "moveIn" — distinguishes which collection to read.
func SignBillShareToken(secret, billID, kind string, expires time.Time) string {
	expB := make([]byte, 8)
	binary.BigEndian.PutUint64(expB, uint64(expires.Unix()))
	payload := billID + "|" + hex.EncodeToString(expB) + "|" + kind
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	sig := mac.Sum(nil)
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + base64.RawURLEncoding.EncodeToString(sig)
}

// SignAttachmentToken signs a bill_attachments record ID + mime-suffix
// ("png" / "pdf") with an expiry. Public attachment routes verify this
// instead of accepting raw object IDs.
func SignAttachmentToken(secret, attachmentID, mimeSuffix string, expires time.Time) string {
	expB := make([]byte, 8)
	binary.BigEndian.PutUint64(expB, uint64(expires.Unix()))
	payload := "att|" + attachmentID + "|" + hex.EncodeToString(expB) + "|" + mimeSuffix
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	sig := mac.Sum(nil)
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + base64.RawURLEncoding.EncodeToString(sig)
}

// VerifyAttachmentToken returns (attachmentID, mimeSuffix) on success.
func VerifyAttachmentToken(secret, token string) (string, string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return "", "", errors.New("invalid token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", "", errors.New("invalid token payload")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", "", errors.New("invalid token signature")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	expected := mac.Sum(nil)
	if !hmac.Equal(expected, sig) {
		return "", "", errors.New("signature mismatch")
	}
	pieces := strings.Split(string(payload), "|")
	if len(pieces) != 4 || pieces[0] != "att" {
		return "", "", errors.New("invalid token format")
	}
	expHex, err := hex.DecodeString(pieces[2])
	if err != nil || len(expHex) != 8 {
		return "", "", errors.New("invalid expiry")
	}
	expSec := int64(binary.BigEndian.Uint64(expHex))
	if time.Now().UTC().Unix() > expSec {
		return "", "", errors.New("token expired")
	}
	return pieces[1], pieces[3], nil
}

// VerifyBillShareToken returns (billID, kind) on success.
func VerifyBillShareToken(secret, token string) (string, string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return "", "", errors.New("invalid token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", "", errors.New("invalid token payload")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", "", errors.New("invalid token signature")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	expected := mac.Sum(nil)
	if !hmac.Equal(expected, sig) {
		return "", "", errors.New("signature mismatch")
	}
	pieces := strings.Split(string(payload), "|")
	if len(pieces) != 3 {
		return "", "", errors.New("invalid token format")
	}
	expHex, err := hex.DecodeString(pieces[1])
	if err != nil || len(expHex) != 8 {
		return "", "", errors.New("invalid expiry")
	}
	expSec := int64(binary.BigEndian.Uint64(expHex))
	if time.Now().UTC().Unix() > expSec {
		return "", "", errors.New("token expired")
	}
	return pieces[0], pieces[2], nil
}

// ─── Misc helpers ───────────────────────────────────────────────────────────

// MaskToken returns the last 4 chars of a token preceded by bullets, so the
// owner sees their token is set without leaking it. Returns "" for empty.
func MaskToken(t string) string {
	t = strings.TrimSpace(t)
	if t == "" {
		return ""
	}
	if len(t) <= 4 {
		return strings.Repeat("•", len(t))
	}
	return strings.Repeat("•", 8) + t[len(t)-4:]
}

// GenerateLinkCode returns a uniformly random 6-digit numeric code as string.
func GenerateLinkCode() (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	n := binary.BigEndian.Uint32(b[:]) % 1_000_000
	return fmt.Sprintf("%06d", n), nil
}

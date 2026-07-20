// Package helpers — EasySlip API client for Thai bank-transfer slip
// verification. Owner-set API key (server-wide env), one HTTP POST per
// slip. We send the QR payload that we already decoded from the slip
// image — cheaper than the image-upload path and avoids re-uploading
// data the bank already has.
package helpers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

// EasySlipClient — bound to a single API key. Reuse via injection.
type EasySlipClient struct {
	APIKey  string
	BaseURL string // e.g. "https://developer.easyslip.com/api/v1"
	HTTP    *http.Client
}

func NewEasySlipClient(apiKey, baseURL string) *EasySlipClient {
	baseURL = strings.TrimRight(baseURL, "/")
	if baseURL == "" {
		baseURL = "https://developer.easyslip.com/api/v1"
	}
	return &EasySlipClient{
		APIKey:  apiKey,
		BaseURL: baseURL,
		HTTP:    &http.Client{Timeout: 20 * time.Second},
	}
}

// ─── Domain types ───────────────────────────────────────────────────────────

// SlipParty captures one side of a transfer — sender or receiver.
// EasySlip's response uses `proxy` for PromptPay payments (account number
// hidden, mobile/national ID visible) and `bank` for direct account
// transfers. Both shapes appear in the wild; we keep both for matching.
type SlipParty struct {
	Bank struct {
		ID    string `json:"id"`    // numeric Thai bank code, e.g. "014" SCB
		Name  string `json:"name"`  // full name in Thai
		Short string `json:"short"` // 3-letter code, e.g. "SCB"
	} `json:"bank"`
	Account struct {
		Name struct {
			TH string `json:"th"`
			EN string `json:"en"`
		} `json:"name"`
		Bank struct {
			Type    string `json:"type"`    // "BANKAC"
			Account string `json:"account"` // partially masked, e.g. "xxx-x-xxxxx-1"
		} `json:"bank"`
		Proxy struct {
			Type    string `json:"type"`    // "MSISDN" / "NATID" / "EWALLETID"
			Account string `json:"account"` // mobile or national ID (sometimes masked)
		} `json:"proxy"`
	} `json:"account"`
}

// SlipAmount mirrors EasySlip's amount block. `Local` is what the
// receiver actually got; `Amount` (top-level) is the gross including FX.
// For domestic THB transfers the two match.
type SlipAmount struct {
	Amount float64 `json:"amount"`
	Local  struct {
		Amount   float64 `json:"amount"`
		Currency string  `json:"currency"`
	} `json:"local"`
}

// SlipData is the verified payload — everything we know about one slip.
type SlipData struct {
	Payload     string     `json:"payload"`
	TransRef    string     `json:"transRef"`
	Date        string     `json:"date"`
	CountryCode string     `json:"countryCode"`
	Amount      SlipAmount `json:"amount"`
	Fee         float64    `json:"fee"`
	Ref1        string     `json:"ref1"`
	Ref2        string     `json:"ref2"`
	Ref3        string     `json:"ref3"`
	Sender      SlipParty  `json:"sender"`
	Receiver    SlipParty  `json:"receiver"`
}

// easySlipResp mirrors the envelope EasySlip wraps everything in.
type easySlipResp struct {
	Status  int      `json:"status"`
	Message string   `json:"message,omitempty"`
	Data    SlipData `json:"data"`
}

// ─── Errors ─────────────────────────────────────────────────────────────────

// EasySlipError carries the API's `message` field so callers can decide
// whether to retry (`slip_not_found`) or give up (`invalid_payload`).
type EasySlipError struct {
	HTTPStatus int
	Code       string // EasySlip's `message` value
	Raw        string // truncated body for debugging
}

func (e *EasySlipError) Error() string {
	return fmt.Sprintf("easyslip http=%d code=%q body=%s", e.HTTPStatus, e.Code, e.Raw)
}

// IsRetriable reports whether the error code is one where the bank
// usually catches up if we wait. `slip_not_found` is the canonical one —
// the bank hasn't ingested the transaction yet. Network errors are also
// retriable; everything else (bad payload, quota exhausted) is final.
func IsRetriable(err error) bool {
	var es *EasySlipError
	if errors.As(err, &es) {
		switch es.Code {
		case "slip_not_found", "rate_limit", "internal_server_error",
			// slip_pending — EasySlip has the slip but the bank hasn't finished
			// processing it. Transient by definition, and it echoes the payload
			// back. Seen in production 2026-07-20 on a REAL payment: we had it
			// classified as permanent, so the slip went failed_final on attempt
			// one and never retried.
			"slip_pending":
			return true
		}
		// UNKNOWN code → fall back to the HTTP status. EasySlip can introduce a
		// code we've never seen (slip_pending was exactly that), and defaulting
		// those to "permanent" silently drops real payments. 429 and 5xx are
		// transient by definition; the 1-hour deadline bounds the retries either
		// way, so erring toward retry is the cheaper mistake for money.
		if es.HTTPStatus == 429 || es.HTTPStatus >= 500 {
			return true
		}
		return false
	}
	// Network / decoding errors are transient by default.
	return err != nil
}

// ─── Calls ──────────────────────────────────────────────────────────────────

// VerifyByQR posts the decoded QR payload string to EasySlip. This is
// the fast path — no image upload, EasySlip looks up the transaction by
// the QR's transRef.
func (c *EasySlipClient) VerifyByQR(ctx context.Context, qrPayload string) (*SlipData, error) {
	return c.post(ctx, "/verify", map[string]string{"payload": qrPayload})
}

func (c *EasySlipClient) post(ctx context.Context, path string, body any) (*SlipData, error) {
	if c.APIKey == "" {
		return nil, errors.New("easyslip: API key not configured")
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	// Log every EasySlip call so slip failures are debuggable from the server
	// logs (payload truncated — a QR string can be long).
	log.Printf("[easyslip] POST %s req=%s", path, truncate(string(raw), 200))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		log.Printf("[easyslip] POST %s transport error: %v", path, err)
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		log.Printf("[easyslip] POST %s read error: %v", path, err)
		return nil, err
	}
	return readSlipResp("POST "+path, resp.StatusCode, respBody)
}

// VerifyByImage uploads the slip image itself to EasySlip's /verify endpoint
// (multipart). Slower than the QR path but more tolerant of a blurry / cropped /
// chat-compressed verification QR, so SubmitSlip uses it as a fallback when
// VerifyByQR can't read or verify the slip.
func (c *EasySlipClient) VerifyByImage(ctx context.Context, image []byte, mimeType string) (*SlipData, error) {
	if c.APIKey == "" {
		return nil, errors.New("easyslip: API key not configured")
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	filename := "slip.jpg"
	if strings.Contains(mimeType, "png") {
		filename = "slip.png"
	}
	part, err := mw.CreateFormFile("file", filename) // EasySlip reads the slip from the "file" field
	if err != nil {
		return nil, err
	}
	if _, err := part.Write(image); err != nil {
		return nil, err
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}

	log.Printf("[easyslip] POST /verify (image) bytes=%d mime=%s", len(image), mimeType)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/verify", &buf)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := c.HTTP.Do(req)
	if err != nil {
		log.Printf("[easyslip] POST /verify (image) transport error: %v", err)
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		log.Printf("[easyslip] POST /verify (image) read error: %v", err)
		return nil, err
	}
	return readSlipResp("POST /verify (image)", resp.StatusCode, respBody)
}

// readSlipResp parses + logs an EasySlip response body, shared by the QR
// (JSON) and image (multipart) verify paths. `label` tags the log line.
func readSlipResp(label string, statusCode int, respBody []byte) (*SlipData, error) {
	var parsed easySlipResp
	if jsonErr := json.Unmarshal(respBody, &parsed); jsonErr != nil {
		log.Printf("[easyslip] %s http=%d decode error: %v body=%s",
			label, statusCode, jsonErr, truncate(string(respBody), 256))
		return nil, fmt.Errorf("easyslip decode: %w (body: %s)", jsonErr, truncate(string(respBody), 256))
	}
	if statusCode >= 300 || (parsed.Status >= 300 && parsed.Status != 0) {
		log.Printf("[easyslip] %s REJECTED http=%d status=%d message=%q body=%s",
			label, statusCode, parsed.Status, parsed.Message, truncate(string(respBody), 256))
		return nil, &EasySlipError{
			HTTPStatus: statusCode,
			Code:       parsed.Message,
			Raw:        truncate(string(respBody), 256),
		}
	}
	log.Printf("[easyslip] %s ok http=%d transRef=%q amount=%.2f",
		label, statusCode, parsed.Data.TransRef, parsed.Data.Amount.Amount)
	return &parsed.Data, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// ─── QR generation ──────────────────────────────────────────────────────────

// QRResult is a generated PromptPay QR: the PNG itself plus the EMVCo payload
// string encoded inside it.
type QRResult struct {
	// ImageDataURL is a ready-to-render `data:image/png;base64,…` string.
	ImageDataURL string
	// Payload is the EMVCo QR string. Kept because it identifies the QR
	// independently of the image bytes.
	Payload string
}

// promptPayIDField decides WHICH PromptPay field EasySlip expects for an
// identifier, since the API takes exactly one of msisdn / natId / eWalletId and
// we only store a bare string.
//
// Classified by shape, which is unambiguous in Thailand:
//   - 13 digits → national ID
//   - 15 digits → e-wallet ID
//   - anything else that looks like a phone → msisdn (normalised to 0XXXXXXXXX,
//     because the API documents that format and a stored +66/66 form would
//     otherwise be rejected)
func promptPayIDField(raw string) (field, value string, ok bool) {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, raw)
	switch {
	case len(digits) == 13:
		return "natId", digits, true
	case len(digits) == 15:
		return "eWalletId", digits, true
	}
	// Phone: accept 0XXXXXXXXX, 66XXXXXXXXX and 0066XXXXXXXXX, emit 0XXXXXXXXX.
	national := strings.TrimPrefix(strings.TrimPrefix(digits, "0066"), "66")
	national = strings.TrimLeft(national, "0")
	if len(national) == 9 {
		return "msisdn", "0" + national, true
	}
	return "", "", false
}

// GeneratePromptPayQR asks EasySlip for a PromptPay QR that already carries the
// amount, so the payer scans and confirms instead of typing the number in.
//
// Does NOT consume verification quota (EasySlip documents QR generation as
// free), and the generated QR is valid indefinitely — so the result is safe to
// cache by (id, amount).
func (c *EasySlipClient) GeneratePromptPayQR(
	ctx context.Context,
	promptPayID string,
	amount float64,
) (*QRResult, error) {
	field, value, ok := promptPayIDField(promptPayID)
	if !ok {
		return nil, fmt.Errorf("promptpay id %q is not a phone, national id or e-wallet id", promptPayID)
	}
	body := map[string]any{"type": "PROMPTPAY", field: value}
	if amount > 0 {
		body["amount"] = amount
	}

	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/qr/generate", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")

	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()

	var parsed struct {
		Status  int    `json:"status"`
		Message string `json:"message"`
		Data    struct {
			Image   string `json:"image"`
			Mime    string `json:"mime"`
			Payload string `json:"payload"`
		} `json:"data"`
	}
	// The PNG can be a few hundred KB of base64, so allow a generous cap.
	bodyBytes, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	// snippet keeps error logs readable — never echo a whole base64 image.
	snippet := func() string {
		if len(bodyBytes) > 400 {
			return string(bodyBytes[:400]) + "…"
		}
		return string(bodyBytes)
	}
	if err := json.Unmarshal(bodyBytes, &parsed); err != nil {
		return nil, fmt.Errorf("easyslip qr: bad response (http %d): %s", res.StatusCode, snippet())
	}
	if res.StatusCode < 200 || res.StatusCode > 299 || parsed.Data.Image == "" {
		return nil, &EasySlipError{
			HTTPStatus: res.StatusCode,
			Code:       parsed.Message,
			Raw:        snippet(),
		}
	}

	mime := parsed.Data.Mime
	if mime == "" {
		mime = "image/png"
	}
	return &QRResult{
		ImageDataURL: "data:" + mime + ";base64," + parsed.Data.Image,
		Payload:      parsed.Data.Payload,
	}, nil
}

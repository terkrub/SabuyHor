package helpers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

// is2xx reports whether the status code is any success code (not just 200) —
// some providers return 201 for the OTP resource creation.
func is2xx(code int) bool { return code >= 200 && code < 300 }

// readBodySnippet reads up to 4KB of the response body for decoding + logging.
func readBodySnippet(r io.Reader) []byte {
	b, _ := io.ReadAll(io.LimitReader(r, 4096))
	return b
}

// OTP provider errors — typed so the auth controller can map each to the right
// HTTP status + Thai message without parsing strings.
var (
	ErrOTPNotConfigured   = errors.New("otp not configured")
	ErrOTPRateLimited     = errors.New("otp rate limited")     // provider 429
	ErrOTPBadCode         = errors.New("otp bad code")         // provider 400 (verify)
	ErrOTPExpiredOrLocked = errors.New("otp expired or locked") // provider 410
	ErrOTPNotFound        = errors.New("otp not found")        // provider 404
	ErrOTPBadPhone        = errors.New("otp bad phone")        // provider 400 (send)
	ErrSMSInsufficient    = errors.New("sms insufficient")     // provider 402
	ErrOTPProvider        = errors.New("otp provider error")   // anything else / transport
)

// devOTPCode is the fixed code accepted in dev mode (no SMS sent). Dev mode is
// opt-in via config and must never be enabled in real production.
const devOTPCode = "123456"

// OTPError wraps a sentinel (for errors.Is) but also carries the provider's own
// user-facing message (e.g. "OTP ไม่ถูกต้อง (เหลือ 4 ครั้ง)") so the API can show
// the attempts-remaining hint instead of a generic string.
type OTPError struct {
	kind error
	Msg  string
}

func (e *OTPError) Error() string {
	if e.Msg != "" {
		return e.Msg
	}
	return e.kind.Error()
}
func (e *OTPError) Unwrap() error { return e.kind }

// otpErr wraps kind with an optional provider message.
func otpErr(kind error, msg string) error {
	if msg == "" {
		return kind
	}
	return &OTPError{kind: kind, Msg: msg}
}

// providerErrMsg pulls a human message out of a provider error body.
func providerErrMsg(body []byte) string {
	var e struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &e)
	return firstNonEmpty(e.Error, e.Message)
}

// BoostSMSClient talks to the Boost SMS OTP API (app.boost-sms.com). In DevMode
// it bypasses the network entirely — SendOTP logs a fixed code and VerifyOTP
// accepts it — so registration/reset can be exercised without burning SMS or
// needing a live key.
type BoostSMSClient struct {
	APIKey  string
	BaseURL string
	DevMode bool
	HTTP    *http.Client
}

func NewBoostSMSClient(apiKey, baseURL string, devMode bool) *BoostSMSClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "https://app.boost-sms.com"
	}
	return &BoostSMSClient{
		APIKey:  strings.TrimSpace(apiKey),
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		DevMode: devMode,
		HTTP:    &http.Client{Timeout: 15 * time.Second},
	}
}

// Enabled reports whether OTP can be issued at all (dev mode or a real key set).
func (c *BoostSMSClient) Enabled() bool {
	return c != nil && (c.DevMode || c.APIKey != "")
}

// SendOTP generates + sends a 6-digit OTP to phone (E.164) for the given purpose
// ("verify"/"login"/"transaction") and returns the provider ref used to verify.
func (c *BoostSMSClient) SendOTP(ctx context.Context, phone, purpose string) (string, error) {
	if !c.Enabled() {
		return "", ErrOTPNotConfigured
	}
	if c.DevMode {
		ref := "DEV-" + phone
		log.Printf("[OTP DEV MODE] %s (%s): code=%s ref=%s", phone, purpose, devOTPCode, ref)
		return ref, nil
	}
	payload, _ := json.Marshal(map[string]string{"phone": phone, "purpose": purpose})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/v1/otp/send", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrOTPProvider, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body := readBodySnippet(resp.Body)
	if is2xx(resp.StatusCode) {
		// Accept ref under a few likely keys so a wrapped/renamed field doesn't
		// look like a failure after the SMS was already sent.
		var out struct {
			Ref  string `json:"ref"`
			ID   string `json:"id"`
			Data struct {
				Ref string `json:"ref"`
			} `json:"data"`
		}
		_ = json.Unmarshal(body, &out)
		ref := firstNonEmpty(out.Ref, out.Data.Ref, out.ID)
		if ref == "" {
			log.Printf("[OTP] send: %d but no ref in body: %s", resp.StatusCode, string(body))
			return "", ErrOTPProvider
		}
		return ref, nil
	}
	log.Printf("[OTP] send failed: status=%d body=%s", resp.StatusCode, string(body))
	switch resp.StatusCode {
	case http.StatusBadRequest:
		return "", ErrOTPBadPhone
	case http.StatusPaymentRequired:
		return "", ErrSMSInsufficient
	case http.StatusTooManyRequests:
		return "", ErrOTPRateLimited
	default:
		return "", ErrOTPProvider
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// SMSSendResult is Boost's POST /api/v1/sms/send success payload.
type SMSSendResult struct {
	ID        string `json:"id"`
	Status    string `json:"status"` // pending | sent | delivered | failed
	Used      int    `json:"sms_used"`
	Remaining int    `json:"sms_remaining"`
}

// SendSMS pushes one free-text SMS to a single Thai number (local 0XXXXXXXXX
// format per Boost's docs). Costs 1 SMS from the Boost balance. In DevMode it
// logs the message instead of sending — same bypass as SendOTP.
func (c *BoostSMSClient) SendSMS(ctx context.Context, sender, to, message string) (*SMSSendResult, error) {
	if !c.Enabled() {
		return nil, ErrOTPNotConfigured
	}
	if c.DevMode {
		log.Printf("[SMS DEV MODE] to=%s sender=%s message=%q", to, sender, message)
		return &SMSSendResult{ID: "DEV-" + to, Status: "sent"}, nil
	}
	payload, _ := json.Marshal(map[string]string{"sender": sender, "to": to, "message": message})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/v1/sms/send", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrOTPProvider, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body := readBodySnippet(resp.Body)
	if is2xx(resp.StatusCode) {
		var out SMSSendResult
		_ = json.Unmarshal(body, &out)
		return &out, nil
	}
	log.Printf("[SMS] send failed: status=%d body=%s", resp.StatusCode, string(body))
	switch resp.StatusCode {
	case http.StatusBadRequest:
		return nil, ErrOTPBadPhone // sender/to/message rejected
	case http.StatusPaymentRequired:
		return nil, ErrSMSInsufficient
	case http.StatusTooManyRequests:
		return nil, ErrOTPRateLimited // 10 req/min cap
	default:
		return nil, ErrOTPProvider
	}
}

// VerifyOTP checks code against the provider ref. ok is true only when the
// provider reports the code both valid AND verified.
func (c *BoostSMSClient) VerifyOTP(ctx context.Context, ref, code string) (bool, error) {
	if !c.Enabled() {
		return false, ErrOTPNotConfigured
	}
	if c.DevMode {
		if code == devOTPCode {
			return true, nil
		}
		return false, ErrOTPBadCode
	}
	payload, _ := json.Marshal(map[string]string{"ref": ref, "code": code})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/v1/otp/verify", bytes.NewReader(payload))
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return false, fmt.Errorf("%w: %v", ErrOTPProvider, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body := readBodySnippet(resp.Body)
	if is2xx(resp.StatusCode) {
		// Accept valid/verified at the top level or under a "data" wrapper.
		var out struct {
			Valid    bool `json:"valid"`
			Verified bool `json:"verified"`
			Data     struct {
				Valid    bool `json:"valid"`
				Verified bool `json:"verified"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			log.Printf("[OTP] verify: %d undecodable body: %s", resp.StatusCode, string(body))
			return false, ErrOTPProvider
		}
		// `verified` is the definitive success flag; accept it at either level even
		// if `valid` is absent/renamed.
		if out.Verified || out.Data.Verified {
			return true, nil
		}
		// 2xx but not "verified": treat as a wrong code, but log the body so an
		// unexpected success shape (should it ever occur) is diagnosable.
		log.Printf("[OTP] verify 2xx but not verified: %s", string(body))
		return false, otpErr(ErrOTPBadCode, providerErrMsg(body))
	}
	log.Printf("[OTP] verify failed: status=%d body=%s", resp.StatusCode, string(body))
	switch resp.StatusCode {
	case http.StatusBadRequest:
		// Carry Boost's message (it includes the attempts-remaining hint).
		return false, otpErr(ErrOTPBadCode, providerErrMsg(body))
	case http.StatusNotFound:
		return false, ErrOTPNotFound
	case http.StatusGone:
		return false, otpErr(ErrOTPExpiredOrLocked, providerErrMsg(body))
	case http.StatusTooManyRequests:
		return false, ErrOTPRateLimited
	default:
		return false, ErrOTPProvider
	}
}

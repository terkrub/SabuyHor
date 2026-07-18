package helpers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
)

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
	if resp.StatusCode == http.StatusOK {
		var out struct {
			Ref string `json:"ref"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Ref == "" {
			return "", ErrOTPProvider
		}
		return out.Ref, nil
	}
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
	if resp.StatusCode == http.StatusOK {
		var out struct {
			Valid    bool `json:"valid"`
			Verified bool `json:"verified"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			return false, ErrOTPProvider
		}
		if out.Valid && out.Verified {
			return true, nil
		}
		return false, ErrOTPBadCode
	}
	switch resp.StatusCode {
	case http.StatusBadRequest:
		return false, ErrOTPBadCode
	case http.StatusNotFound:
		return false, ErrOTPNotFound
	case http.StatusGone:
		return false, ErrOTPExpiredOrLocked
	case http.StatusTooManyRequests:
		return false, ErrOTPRateLimited
	default:
		return false, ErrOTPProvider
	}
}

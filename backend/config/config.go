package config

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	DBURI          string
	DBName         string
	Port           string
	JWTSecret      string
	JWTTTL         time.Duration
	CORSOrigin     string
	Environment    string
	StarterCredits int64
	// PublicBaseURL is the externally-reachable base URL of this server,
	// used to build links in outgoing LINE messages and the public bill view.
	// Example: https://app.example.com — no trailing slash.
	PublicBaseURL string
	// LLMAPIKey enables the LINE AI assistant. Empty disables it (the
	// webhook then keeps its original behaviour). The client speaks the
	// OpenAI Chat Completions wire format, so any provider that implements
	// it works (Typhoon, Groq, OpenAI, Anthropic, Ollama, etc.).
	LLMAPIKey string
	// LLMBaseURL — provider endpoint (no trailing slash, no /chat/completions
	// suffix). Default points at Typhoon's free tier — Thai-tuned and
	// works from Thailand without geo-restrictions.
	LLMBaseURL string
	// LLMModel — defaults to typhoon-v2.5-30b-a3b-instruct (free tier,
	// best Thai NLP + tool-use combo).
	LLMModel string
	// EasySlipAPIKey enables slip verification via developer.easyslip.com.
	// Empty disables the call (slip detection still works locally via QR
	// decode but no auto-payment matching). Server-wide key — we absorb
	// the API cost so owners don't each need an EasySlip account.
	EasySlipAPIKey string
	// EasySlipBaseURL — default points at EasySlip's production endpoint.
	EasySlipBaseURL string
	// AdminPhones is a comma-separated allowlist of phone numbers that may access
	// the platform admin back-office (/api/admin/*). Empty = no admins (the admin
	// routes return 403 for everyone). Any accepted phone format works, e.g.
	// "0891234567,+66811112222".
	AdminPhones string
	// BoostSMSAPIKey enables OTP delivery via app.boost-sms.com. Empty disables
	// live sending (registration/reset then require OTPDevMode instead).
	BoostSMSAPIKey string
	// BoostSMSBaseURL — provider endpoint (no trailing slash).
	BoostSMSBaseURL string
	// BoostSMSSender is the registered sender name used for free-text SMS
	// (the LINE-link-code text on move-in). Must match a sender approved in
	// the Boost dashboard or sends fail with 400.
	BoostSMSSender string
	// OTPDevMode bypasses the SMS provider: OTP send logs a fixed code (123456)
	// and verify accepts it. For local/dev only — MUST be false in production.
	OTPDevMode bool
	// OTPMaxPerIP caps OTP-send requests per client IP per 10 minutes (0 disables).
	// Blocks one host from spamming many numbers.
	OTPMaxPerIP int
	// OTPMaxPerMinGlobal caps total OTP sends per minute across all clients
	// (0 disables) — a budget circuit-breaker against distributed floods.
	OTPMaxPerMinGlobal int
}

func Load() (*Config, error) {
	_ = godotenv.Load()

	uri := os.Getenv("DB_URI")
	if uri == "" {
		return nil, fmt.Errorf("DB_URI is required")
	}

	cfg := &Config{
		DBURI:          uri,
		DBName:         getEnv("DB_NAME", "SabaiHor"),
		Port:           getEnv("PORT", "8080"),
		JWTSecret:      getEnv("JWT_SECRET", ""),
		JWTTTL:         parseDurationHours(getEnv("JWT_TTL_HOURS", "24")),
		CORSOrigin:     getEnv("CORS_ORIGIN", "*"),
		Environment:    getEnv("ENV", "development"),
		StarterCredits: parseInt64(getEnv("STARTER_CREDITS", "500")),
		PublicBaseURL:  getEnv("PUBLIC_BASE_URL", ""),
		LLMAPIKey:      getEnv("LLM_API_KEY", ""),
		LLMBaseURL:      getEnv("LLM_BASE_URL", "https://api.opentyphoon.ai/v1"),
		LLMModel:        getEnv("LLM_MODEL", "typhoon-v2.5-30b-a3b-instruct"),
		EasySlipAPIKey:  getEnv("EASYSLIP_API_KEY", ""),
		EasySlipBaseURL: getEnv("EASYSLIP_BASE_URL", "https://developer.easyslip.com/api/v1"),
		AdminPhones:     getEnv("ADMIN_PHONES", ""),
		BoostSMSAPIKey:  getEnv("BOOST_SMS_API_KEY", ""),
		BoostSMSBaseURL:    getEnv("BOOST_SMS_BASE_URL", "https://app.boost-sms.com"),
		BoostSMSSender:     getEnv("BOOST_SMS_SENDER", "SabaiHor"),
		OTPDevMode:         getEnv("OTP_DEV_MODE", "") == "true",
		OTPMaxPerIP:        int(parseInt64(getEnv("OTP_MAX_PER_IP", "10"))),
		OTPMaxPerMinGlobal: int(parseInt64(getEnv("OTP_MAX_PER_MIN_GLOBAL", "60"))),
	}

	if cfg.JWTSecret == "" {
		if cfg.Environment == "production" {
			return nil, fmt.Errorf("JWT_SECRET is required in production")
		}
		cfg.JWTSecret = "dev-only-secret-change-me"
	}

	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func parseDurationHours(v string) time.Duration {
	hours, err := strconv.Atoi(v)
	if err != nil || hours <= 0 {
		return 24 * time.Hour
	}
	return time.Duration(hours) * time.Hour
}

func parseInt64(v string) int64 {
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

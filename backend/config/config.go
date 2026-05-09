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
	// VisionLLMModel — Typhoon multimodal model used to classify inbound
	// LINE images (e.g. "is this a payment slip?"). Empty disables image
	// handling entirely. Uses the same LLM_API_KEY + LLM_BASE_URL as the
	// text model — vision is just a different model name on the same
	// OpenAI-compatible endpoint.
	VisionLLMModel string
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
		StarterCredits: parseInt64(getEnv("STARTER_CREDITS", "100")),
		PublicBaseURL:  getEnv("PUBLIC_BASE_URL", ""),
		LLMAPIKey:      getEnv("LLM_API_KEY", ""),
		LLMBaseURL:     getEnv("LLM_BASE_URL", "https://api.opentyphoon.ai/v1"),
		LLMModel:       getEnv("LLM_MODEL", "typhoon-v2.5-30b-a3b-instruct"),
		VisionLLMModel: getEnv("VISION_LLM_MODEL", "typhoon-ocr-7b"),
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

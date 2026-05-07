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
	// GeminiAPIKey enables the LINE AI assistant. Empty disables it (the
	// webhook then keeps its original behaviour). Get a free key at
	// https://aistudio.google.com/apikey
	GeminiAPIKey string
	// GeminiModel — defaults to "gemini-2.5-flash" for the free tier.
	GeminiModel string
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
		GeminiAPIKey:   getEnv("GEMINI_API_KEY", ""),
		GeminiModel:    getEnv("GEMINI_MODEL", "gemini-2.5-flash"),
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

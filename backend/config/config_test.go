package config

import (
	"os"
	"testing"
)

// Self-serve topup is a credit-economy bypass without a real payment flow, so it
// must be OFF in production and explicitly overridable. These pin that.
func TestAllowSelfTopup(t *testing.T) {
	// Load() requires DB_URI; give it a dummy + a JWT secret so the production
	// case doesn't bail on the JWT check.
	t.Setenv("DB_URI", "mongodb://localhost:27017")
	t.Setenv("JWT_SECRET", "test-secret")

	cases := []struct {
		name string
		env  string
		flag string // "" = unset
		want bool
	}{
		{"dev default → allowed", "development", "", true},
		{"production default → blocked", "production", "", false},
		{"dev but explicitly disabled", "development", "false", false},
		{"production but explicitly enabled", "production", "true", true},
		{"flag=1 enables", "production", "1", true},
		{"flag=0 disables", "development", "0", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ENV", tc.env)
			if tc.flag == "" {
				_ = os.Unsetenv("DEV_TOPUP_ENABLED")
			} else {
				t.Setenv("DEV_TOPUP_ENABLED", tc.flag)
			}
			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.AllowSelfTopup != tc.want {
				t.Errorf("AllowSelfTopup = %v, want %v (env=%s flag=%q)",
					cfg.AllowSelfTopup, tc.want, tc.env, tc.flag)
			}
		})
	}
}

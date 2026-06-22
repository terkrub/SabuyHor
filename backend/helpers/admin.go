package helpers

import "strings"

// IsPlatformAdmin reports whether `email` is in the comma-separated `allowlist`
// (case-insensitive, whitespace-trimmed). An empty allowlist means no admins.
func IsPlatformAdmin(email, allowlist string) bool {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || strings.TrimSpace(allowlist) == "" {
		return false
	}
	for _, a := range strings.Split(allowlist, ",") {
		if strings.ToLower(strings.TrimSpace(a)) == email {
			return true
		}
	}
	return false
}

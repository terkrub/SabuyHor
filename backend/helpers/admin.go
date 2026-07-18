package helpers

import "strings"

// IsPlatformAdmin reports whether `phone` is in the comma-separated `allowlist`
// of admin phone numbers. Both sides are normalized to E.164 first, so
// "0891234567", "+66891234567", "66 891234567" etc. all match the same entry.
// An empty allowlist means no admins.
func IsPlatformAdmin(phone, allowlist string) bool {
	want, ok := NormalizePhone(phone)
	if !ok || strings.TrimSpace(allowlist) == "" {
		return false
	}
	for _, a := range strings.Split(allowlist, ",") {
		if got, ok := NormalizePhone(a); ok && got == want {
			return true
		}
	}
	return false
}

package helpers

import "strings"

// NormalizePhone accepts a Thai mobile number in local ("0891234567"),
// country-code ("66891234567"), or E.164 ("+66891234567") form — with or without
// spaces/dashes — and returns it in canonical E.164 ("+66XXXXXXXXX"). ok is false
// when the input isn't a valid Thai mobile. This is the single source of truth
// for phone identity, so lookups and the unique index always agree.
func NormalizePhone(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	hadPlus := strings.HasPrefix(raw, "+")

	var d strings.Builder
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			d.WriteByte(byte(r))
		}
	}
	digits := d.String()

	// Reduce to the 9-digit national number (no trunk 0, no country code).
	var nat string
	switch {
	case hadPlus && strings.HasPrefix(digits, "66"):
		nat = digits[2:]
	case len(digits) == 11 && strings.HasPrefix(digits, "66"):
		nat = digits[2:]
	case len(digits) == 10 && strings.HasPrefix(digits, "0"):
		nat = digits[1:]
	case len(digits) == 9:
		nat = digits
	default:
		return "", false
	}
	if !IsValidThaiMobileNational(nat) {
		return "", false
	}
	return "+66" + nat, true
}

// IsValidThaiMobileNational reports whether nat is a 9-digit Thai mobile national
// number (no trunk 0): begins 6, 8, or 9.
func IsValidThaiMobileNational(nat string) bool {
	if len(nat) != 9 {
		return false
	}
	if nat[0] != '6' && nat[0] != '8' && nat[0] != '9' {
		return false
	}
	for i := 0; i < len(nat); i++ {
		if nat[i] < '0' || nat[i] > '9' {
			return false
		}
	}
	return true
}

func IsStrongPassword(pw string) bool {
	return len(pw) >= 8
}

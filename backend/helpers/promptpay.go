package helpers

import (
	"fmt"
	"strconv"
	"strings"
)

// PromptPayID is the ID extracted from an EMVCo Merchant Presented Mode
// QR (Thailand's PromptPay standard). Owners' apartment QRs are this
// shape; tenant slip QRs have additional fields (amount, ref) but the
// same TLV structure.
type PromptPayID struct {
	// Kind is one of "mobile", "national_id", "ewallet", or "" when no
	// recognised PromptPay sub-tag was present.
	Kind string
	// Value is the normalised ID: mobile numbers are returned WITHOUT
	// the `0066` country-code prefix and WITH the leading "0" added back
	// — so `0066881234567` → `0881234567`. National IDs are kept verbatim.
	Value string
	// Raw is the original (un-normalised) value as stored in the QR —
	// useful for debugging when normalisation is suspect.
	Raw string
}

// ExtractPromptPayID parses an EMVCo TLV payload and returns the
// PromptPay ID inside Merchant Account Information template tag 29 (or
// tag 30 — older spec). Returns an error only when the input doesn't
// look like a valid TLV string at all; "valid TLV but no PromptPay
// template" yields (zero, nil) so callers can treat it as "not a
// PromptPay QR" without special-casing.
//
// Reference: EMV QRCPS Merchant-Presented Mode Specification + Bank of
// Thailand PromptPay AID `A000000677010111`.
func ExtractPromptPayID(qrText string) (PromptPayID, error) {
	fields, err := decodeTLV(qrText)
	if err != nil {
		return PromptPayID{}, err
	}
	// PromptPay uses tag 29 in the current spec; older devices wrote 30.
	for _, tag := range []string{"29", "30"} {
		body, ok := fields[tag]
		if !ok {
			continue
		}
		inner, err := decodeTLV(body)
		if err != nil {
			continue
		}
		// AID check — tag 00 should be "A000000677010111" for PromptPay.
		// We don't hard-fail if it's missing (some QR encoders skip it),
		// but logging would catch surprises in production.
		if aid, ok := inner["00"]; ok && !strings.HasPrefix(aid, "A0000006770101") {
			continue
		}
		// PromptPay sub-tags:
		//   01 = mobile (MSISDN, prefixed 0066)
		//   02 = national ID
		//   03 = e-wallet ID
		if v, ok := inner["01"]; ok {
			return PromptPayID{
				Kind:  "mobile",
				Value: normaliseThaiMobile(v),
				Raw:   v,
			}, nil
		}
		if v, ok := inner["02"]; ok {
			return PromptPayID{Kind: "national_id", Value: v, Raw: v}, nil
		}
		if v, ok := inner["03"]; ok {
			return PromptPayID{Kind: "ewallet", Value: v, Raw: v}, nil
		}
	}
	return PromptPayID{}, nil
}

// decodeTLV parses a string of `<2-digit-tag><2-digit-length><value>`
// triplets and returns a map of tag → value. Tolerates mid-string CRC
// (tag "63") since that's the trailing checksum — we just accept it as
// a normal field and ignore the value.
func decodeTLV(s string) (map[string]string, error) {
	out := map[string]string{}
	i := 0
	for i < len(s) {
		if i+4 > len(s) {
			return nil, fmt.Errorf("truncated tlv at offset %d", i)
		}
		tag := s[i : i+2]
		lenStr := s[i+2 : i+4]
		length, err := strconv.Atoi(lenStr)
		if err != nil {
			return nil, fmt.Errorf("bad length %q at offset %d", lenStr, i)
		}
		start := i + 4
		end := start + length
		if end > len(s) {
			return nil, fmt.Errorf("value overflow at offset %d (length=%d, remain=%d)", i, length, len(s)-start)
		}
		out[tag] = s[start:end]
		i = end
	}
	return out, nil
}

// normaliseThaiMobile turns the EMV-encoded MSISDN form (`0066881234567`)
// into the human-readable Thai mobile (`0881234567`). Falls back to the
// raw value when the prefix doesn't match — better to keep bad data
// visible than silently mangle it.
func normaliseThaiMobile(v string) string {
	if strings.HasPrefix(v, "0066") && len(v) > 4 {
		return "0" + v[4:]
	}
	return v
}

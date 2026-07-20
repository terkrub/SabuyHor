package helpers

import (
	"fmt"
	"strings"
)

// ReceiverConfig is the expected-receiver side of a slip verification.
// Built from the bill template + auto-decoded PromptPay. Any individual
// field may be empty; the verifier picks pairings based on what's set.
type ReceiverConfig struct {
	BankID          string // Thai bank numeric code, e.g. "014" SCB
	AccountNumber   string // raw, with or without dashes — we normalise
	AccountNameTH   string
	AccountNameEN   string
	PromptPayID     string // auto-derived from the apartment's static QR
	PromptPayIDKind string // "mobile" / "national_id" / "ewallet"
}

// VerifyResult — three states: passed, failed, or "no rules configured"
// which we treat as PASS for backwards-compat with apartments that
// haven't filled the new fields yet.
type VerifyResult struct {
	Valid   bool
	Reason  string
	Matched string // human-readable pairing that succeeded, e.g. "PromptPay + Name"
}

// VerifyReceiver checks the slip's receiver fields against the
// apartment's expected account. Mirrors the JS reference implementation:
// any one of three "pairings" passing is enough — each pairing requires
// the matched identity AND the name to agree.
//
//  1. PromptPay ID + Name
//  2. Bank Account Number + Name
//  3. Bank ID + Account Number + Name
//
// Returns valid=true with reason="not_configured" when no expected
// identity is set — owners who haven't onboarded payment verification
// shouldn't have slips rejected.
func VerifyReceiver(slip *SlipData, expected ReceiverConfig) VerifyResult {
	if slip == nil {
		return VerifyResult{Reason: "no slip data"}
	}

	hasAnyExpected := expected.BankID != "" || expected.AccountNumber != "" ||
		expected.PromptPayID != "" || expected.AccountNameTH != "" || expected.AccountNameEN != ""
	if !hasAnyExpected {
		return VerifyResult{Valid: true, Reason: "not_configured"}
	}

	recvBank := slip.Receiver.Bank.ID
	recvAccountRaw := slip.Receiver.Account.Bank.Account
	if recvAccountRaw == "" {
		recvAccountRaw = slip.Receiver.Account.Proxy.Account
	}
	recvNameTH := slip.Receiver.Account.Name.TH
	recvNameEN := slip.Receiver.Account.Name.EN

	nameOK := namesMatch(recvNameTH, expected.AccountNameTH) ||
		namesMatch(recvNameEN, expected.AccountNameEN) ||
		namesMatch(recvNameTH, expected.AccountNameEN) ||
		namesMatch(recvNameEN, expected.AccountNameTH)

	results := make([]string, 0, 3)
	var matched string

	// Pairing 1: PromptPay + Name.
	if expected.PromptPayID != "" {
		ppMatch := promptPayMatch(slip.Receiver.Account.Proxy.Account, expected.PromptPayID)
		ok := ppMatch && nameOK
		results = append(results, fmt.Sprintf("PromptPay(%s) Name(%s)",
			boolMark(ppMatch), boolMark(nameOK)))
		if ok && matched == "" {
			matched = "PromptPay + Name"
		}
	}

	// Pairing 2: Account + Name.
	if expected.AccountNumber != "" {
		acctMatch := accountNumbersMatch(recvAccountRaw, expected.AccountNumber)
		ok := acctMatch && nameOK
		results = append(results, fmt.Sprintf("Account(%s) Name(%s)",
			boolMark(acctMatch), boolMark(nameOK)))
		if ok && matched == "" {
			matched = "Account + Name"
		}
	}

	// Pairing 3: Bank + Account + Name.
	if expected.BankID != "" && expected.AccountNumber != "" {
		bankMatch := strings.EqualFold(strings.TrimSpace(recvBank), strings.TrimSpace(expected.BankID))
		acctMatch := accountNumbersMatch(recvAccountRaw, expected.AccountNumber)
		ok := bankMatch && acctMatch && nameOK
		results = append(results, fmt.Sprintf("Bank(%s) Account(%s) Name(%s)",
			boolMark(bankMatch), boolMark(acctMatch), boolMark(nameOK)))
		if ok && matched == "" {
			matched = "Bank + Account + Name"
		}
	}

	if matched != "" {
		return VerifyResult{Valid: true, Reason: "matched " + matched, Matched: matched}
	}
	return VerifyResult{
		Valid:  false,
		Reason: "no pairing matched — " + strings.Join(results, "; "),
	}
}

func boolMark(b bool) string {
	if b {
		return "✓"
	}
	return "✗"
}

// normalisePhone strips spaces/dashes/+/() and the leading 0 or 66
// country code so two phone formats can be compared.
//
//	"0881234567" → "881234567"
//	"+66881234567" → "881234567"
//	"0066881234567" → "881234567"
func normalisePhone(s string) string {
	s = strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	switch {
	case strings.HasPrefix(s, "0066"):
		s = s[4:]
	case strings.HasPrefix(s, "66") && len(s) > 9:
		s = s[2:]
	}
	s = strings.TrimLeft(s, "0")
	return s
}

// normaliseAccountNumber returns digits-only. Bank account numbers in
// slips are usually partly masked (e.g. "xxx-x-x1234-5"); we keep the
// digits and compare suffixes since the masked portion is unreliable.
func normaliseAccountNumber(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// accountNumbersMatch handles the masked-account-number case by
// comparing suffixes. If either side is shorter than the other, the
// short side must match the long side's trailing digits.
func accountNumbersMatch(a, b string) bool {
	na := normaliseAccountNumber(a)
	nb := normaliseAccountNumber(b)
	if na == "" || nb == "" {
		return false
	}
	if na == nb {
		return true
	}
	// Suffix match — common when the receiver side is masked except for
	// the last 4 digits. Require at least 4 digits to avoid false hits.
	short, long := na, nb
	if len(short) > len(long) {
		short, long = long, short
	}
	if len(short) < 4 {
		return false
	}
	if strings.HasSuffix(long, short) {
		return true
	}
	// Interior-masked account numbers ("xxx-x-x4223-x") lose alignment when the
	// mask is stripped, so fall back to the wildcard comparison.
	return maskedIdentityMatch(a, b)
}

// promptPayMatch compares a slip's receiver PromptPay / e-wallet proxy against
// the expected ID. A plain mobile number matches after phone normalisation; but
// banks often MASK the proxy and show only the last few digits (e.g.
// "XXXXXXXXXXX2184" for a 15-digit e-wallet/PromptPay ID), so we fall back to
// the same digit-suffix matching used for masked bank account numbers.
func promptPayMatch(slipProxy, expected string) bool {
	rp := normalisePhone(slipProxy)
	ep := normalisePhone(expected)
	if rp != "" && rp == ep {
		return true
	}
	if accountNumbersMatch(slipProxy, expected) {
		return true
	}
	// Thai slips routinely MASK the PromptPay number ("098-xxx-6557"). Stripping
	// the mask as punctuation collapses it to "0986557", which then matches
	// nothing — so a real payment to the right account read as wrong-receiver.
	return maskedIdentityMatch(slipProxy, expected)
}

// maskedIdentityMatch compares a possibly-MASKED identity from a slip against
// the full value we expect, treating mask characters as single-digit wildcards
// and aligning from the right.
//
// Banks print things like "098-xxx-6557" or "xxx-x-x4223-x". The mask hides
// interior digits, so neither equality nor a prefix/suffix comparison can work:
// removing the mask characters silently shortens the number and destroys
// alignment. Comparing position-by-position from the right preserves it, and
// right-alignment also absorbs the leading-zero / country-code variations
// ("0988456557" vs "988456557" vs "66988456557").
//
// Guard against false positives: at least minRevealed digits must be visible
// AND every visible digit must agree. A heavily masked number simply doesn't
// match rather than matching everything. Note every caller pairs this with a
// NAME check, which is the same way a human eyeballs a slip.
func maskedIdentityMatch(masked, expected string) bool {
	const minRevealed = 4

	// Keep digits; map any mask glyph to '?'. Everything else is punctuation.
	toPattern := func(s string) string {
		var b strings.Builder
		for _, r := range strings.ToLower(s) {
			switch {
			case r >= '0' && r <= '9':
				b.WriteRune(r)
			case r == 'x' || r == '*' || r == '#' || r == '•' || r == '·':
				b.WriteByte('?')
			}
		}
		return b.String()
	}

	// Strip phone prefixes before aligning. Right-alignment alone can't absorb
	// them, because the local form's leading "0" is REPLACED by "66" in the
	// international form rather than prefixed — so "098???6557" and
	// "66988456557" would misalign by one digit. Only concrete (unmasked)
	// leading characters are trimmed; a mask at the front is left alone.
	trimPhonePrefix := func(p string) string {
		if strings.HasPrefix(p, "0066") {
			p = p[4:]
		} else if strings.HasPrefix(p, "66") && len(p) > 9 {
			p = p[2:]
		}
		for strings.HasPrefix(p, "0") {
			p = p[1:]
		}
		return p
	}

	mp := trimPhonePrefix(toPattern(masked))
	ep := trimPhonePrefix(toPattern(expected))
	if mp == "" || ep == "" {
		return false
	}
	// The expected side must be a concrete number; if it is itself masked we
	// have nothing trustworthy to compare against.
	if strings.Contains(ep, "?") {
		return false
	}
	if !strings.Contains(mp, "?") {
		return false // not masked — the plain comparators already handled it
	}

	// Right-align and compare over the overlap.
	n := len(mp)
	if len(ep) < n {
		n = len(ep)
	}
	if n < minRevealed {
		return false
	}
	revealed := 0
	for i := 1; i <= n; i++ {
		mc := mp[len(mp)-i]
		ec := ep[len(ep)-i]
		if mc == '?' {
			continue
		}
		if mc != ec {
			return false
		}
		revealed++
	}
	return revealed >= minRevealed
}

// namesMatch is a fuzzy comparator tolerant of common Thai-name
// variations: prefix titles (นาย/นาง/นางสาว), masking with `X` or `x`,
// extra whitespace, casing.
//
// The slip's name is often masked: "นาย ก** ข**" — we keep that match
// loose by requiring the receiver name to be a substring of the
// expected name (or vice-versa) after normalisation. Names short enough
// to false-match (< 3 chars) are rejected.
func namesMatch(received, expected string) bool {
	rn := normaliseThaiName(received)
	en := normaliseThaiName(expected)
	if rn == "" || en == "" || len(rn) < 3 || len(en) < 3 {
		return false
	}
	if rn == en {
		return true
	}
	// Mask-tolerant substring match (works both directions to handle
	// either side being the masked version).
	if strings.Contains(en, rn) || strings.Contains(rn, en) {
		return true
	}
	// Token overlap fallback — at least one shared token of length ≥ 2.
	rts := strings.Fields(rn)
	ets := strings.Fields(en)
	for _, a := range rts {
		if len(a) < 2 {
			continue
		}
		for _, b := range ets {
			if a == b {
				return true
			}
		}
	}
	return false
}

// normaliseThaiName lowercases, strips common Thai titles, collapses
// whitespace, removes mask characters. Mask chars: `x`, `X`, `*`.
func normaliseThaiName(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	for _, prefix := range []string{"นางสาว", "ด.ช.", "ด.ญ.", "นาง", "นาย", "น.ส.", "mr.", "mr", "ms.", "ms", "mrs.", "mrs", "miss"} {
		s = strings.TrimPrefix(s, prefix)
	}
	s = strings.TrimSpace(s)
	// Drop mask characters so "ก** ข**" → "ก  ข" → tokens "ก", "ข".
	s = strings.Map(func(r rune) rune {
		if r == 'x' || r == 'X' || r == '*' {
			return -1
		}
		return r
	}, s)
	// Collapse whitespace.
	return strings.Join(strings.Fields(s), " ")
}

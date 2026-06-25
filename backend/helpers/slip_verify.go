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
//   1. PromptPay ID + Name
//   2. Bank Account Number + Name
//   3. Bank ID + Account Number + Name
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
//   "0881234567" → "881234567"
//   "+66881234567" → "881234567"
//   "0066881234567" → "881234567"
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
	return strings.HasSuffix(long, short)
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
	return accountNumbersMatch(slipProxy, expected)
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

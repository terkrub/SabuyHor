package helpers

import "testing"

// TestMaskedIdentityMatch covers the production failure: Thai bank slips mask
// the middle of a PromptPay number, and stripping the mask as punctuation
// collapsed "098-xxx-6557" to "0986557" — which matched nothing, so a real
// payment to the correct account was flagged wrong-receiver.
func TestMaskedIdentityMatch(t *testing.T) {
	cases := []struct {
		name     string
		masked   string
		expected string
		want     bool
	}{
		// ── The exact production case (M-HOUSE, 2026-07-20) ──
		{"production: masked promptpay vs full", "098-xxx-6557", "0988456557", true},

		// ── Other real mask shapes ──
		{"no dashes", "098xxx6557", "0988456557", true},
		{"uppercase X", "098-XXX-6557", "0988456557", true},
		{"asterisk mask", "098-***-6557", "0988456557", true},
		{"masked bank account", "xxx-x-x4223-x", "264-447422-3", false}, // too few revealed align
		{"masked tail only", "2644474xxx", "2644474223", true},
		{"country code on expected", "098-xxx-6557", "66988456557", true},
		{"expected without leading zero", "098-xxx-6557", "988456557", true},

		// ── Must NOT match ──
		{"different visible digits", "098-xxx-1111", "0988456557", false},
		{"one visible digit differs", "098-xxx-6558", "0988456557", false},
		{"too heavily masked", "0xx-xxx-xxx7", "0988456557", false},
		{"expected is itself masked", "098-xxx-6557", "098-xxx-6557", false},
		{"unmasked input is not this function's job", "0988456557", "0988456557", false},
		{"empty masked", "", "0988456557", false},
		{"empty expected", "098-xxx-6557", "", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := maskedIdentityMatch(tc.masked, tc.expected); got != tc.want {
				t.Fatalf("maskedIdentityMatch(%q, %q) = %v, want %v", tc.masked, tc.expected, got, tc.want)
			}
		})
	}
}

// End-to-end through promptPayMatch, which is what VerifyReceiver actually calls.
func TestPromptPayMatch_HandlesMasking(t *testing.T) {
	if !promptPayMatch("098-xxx-6557", "0988456557") {
		t.Fatal("a masked PromptPay must match the configured full number — this is the production bug")
	}
	if promptPayMatch("098-xxx-1111", "0988456557") {
		t.Fatal("a masked number with different visible digits must NOT match")
	}
	// Unmasked paths must keep working.
	if !promptPayMatch("0988456557", "0988456557") {
		t.Fatal("identical numbers must still match")
	}
	if !promptPayMatch("66988456557", "0988456557") {
		t.Fatal("country-code form must still match")
	}
	if promptPayMatch("", "0988456557") {
		t.Fatal("empty proxy must not match")
	}
}

// The full receiver check with the EXACT payload EasySlip returned for the
// production slip: name present, bank id and bank account both EMPTY, and only
// a masked PromptPay proxy. This must now pass.
func TestVerifyReceiver_MaskedPromptPayOnly(t *testing.T) {
	slip := &SlipData{}
	slip.Receiver.Account.Name.TH = "นาย มังคเลศ พ"
	slip.Receiver.Account.Name.EN = "MANGKALED P"
	slip.Receiver.Account.Proxy.Type = "MSISDN"
	slip.Receiver.Account.Proxy.Account = "098-xxx-6557"
	// bank.id and account.bank.account are deliberately empty — that is what
	// EasySlip returned, and why the Account/Bank pairings could never pass.

	cfg := ReceiverConfig{
		BankID:        "014",
		AccountNumber: "264-447422-3",
		AccountNameTH: "นาย มังคเลศ พงศ์ภูมิพิเชฐ",
		AccountNameEN: "Mr. Mangkaled Pongpumpiched",
		PromptPayID:   "0988456557",
	}

	res := VerifyReceiver(slip, cfg)
	if !res.Valid {
		t.Fatalf("a real payment to the configured PromptPay must verify; got reason=%q", res.Reason)
	}
	if res.Matched != "PromptPay + Name" {
		t.Fatalf("expected the PromptPay+Name pairing to carry it, got %q", res.Matched)
	}
}

// A payment to someone ELSE's PromptPay must still be rejected even when the
// number is masked — masking must not become a blanket pass.
func TestVerifyReceiver_MaskedButWrongAccount(t *testing.T) {
	slip := &SlipData{}
	slip.Receiver.Account.Name.TH = "นาย มังคเลศ พ"
	slip.Receiver.Account.Proxy.Account = "081-xxx-9999"

	cfg := ReceiverConfig{
		AccountNameTH: "นาย มังคเลศ พงศ์ภูมิพิเชฐ",
		PromptPayID:   "0988456557",
	}
	if VerifyReceiver(slip, cfg).Valid {
		t.Fatal("masked digits that disagree must NOT verify")
	}
}

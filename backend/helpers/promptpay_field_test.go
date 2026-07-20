package helpers

import "testing"

func TestPromptPayIDFieldClassification(t *testing.T) {
	cases := []struct {
		in, field, val string
		ok             bool
	}{
		{"0988456557", "msisdn", "0988456557", true},
		{"098-845-6557", "msisdn", "0988456557", true},
		{"+66988456557", "msisdn", "0988456557", true},
		{"66988456557", "msisdn", "0988456557", true},
		{"1234567890123", "natId", "1234567890123", true},
		{"004999105438997", "eWalletId", "004999105438997", true},
		{"", "", "", false},
		{"12345", "", "", false},
	}
	for _, c := range cases {
		f, v, ok := promptPayIDField(c.in)
		if f != c.field || v != c.val || ok != c.ok {
			t.Errorf("promptPayIDField(%q) = (%q,%q,%v), want (%q,%q,%v)", c.in, f, v, ok, c.field, c.val, c.ok)
		}
	}
}

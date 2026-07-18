package helpers

import "testing"

func TestNormalizePhone(t *testing.T) {
	cases := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"0891234567", "+66891234567", true},           // Thai local
		{"+66891234567", "+66891234567", true},          // E.164
		{"66891234567", "+66891234567", true},           // country code, no +
		{"891234567", "+66891234567", true},             // national, no trunk 0
		{"08 9123 4567", "+66891234567", true},          // spaces
		{"089-123-4567", "+66891234567", true},          // dashes
		{"0612345678", "+66612345678", true},            // 06x mobile
		{"0912345678", "+66912345678", true},            // 09x mobile
		{"0661234567", "+66661234567", true},            // national starting 66 (not a country code)
		{"", "", false},                                 // empty
		{"12345", "", false},                            // too short
		{"0791234567", "", false},                       // 07x not a mobile prefix
		{"0123456789", "", false},                       // 01x not a mobile prefix
		{"+660891234567", "", false},                    // malformed E.164 (trunk 0 after +66)
		{"08912345678", "", false},                      // 11 digits local (too long)
	}
	for _, c := range cases {
		got, ok := NormalizePhone(c.in)
		if ok != c.wantOK || got != c.want {
			t.Errorf("NormalizePhone(%q) = (%q, %v), want (%q, %v)", c.in, got, ok, c.want, c.wantOK)
		}
	}
}

func TestIsPlatformAdminByPhone(t *testing.T) {
	list := "0891234567, +66811112222"
	if !IsPlatformAdmin("+66891234567", list) {
		t.Error("E.164 form of an allowlisted local number should match")
	}
	if !IsPlatformAdmin("0811112222", list) {
		t.Error("local form of an allowlisted E.164 number should match")
	}
	if IsPlatformAdmin("0899999999", list) {
		t.Error("a non-allowlisted number must not match")
	}
	if IsPlatformAdmin("+66891234567", "") {
		t.Error("empty allowlist means no admins")
	}
}

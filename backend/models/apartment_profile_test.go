package models

import "testing"

func profileFixture() *ApartmentProfile {
	return &ApartmentProfile{
		BusinessName:      "หอพักส่วนกลาง",
		Address:           "123 ถนนกลาง",
		ContactLine:       "@central",
		LogoDataURL:       "data:image/png;base64,LOGO",
		LogoSize:          80,
		BankAccountName:   "นายกลาง",
		BankAccountNameEn: "MR CENTRAL",
		BankAccountNumber: "1112223333",
		BankName:          "SCB",
		BankID:            "014",
		QrDataURL:         "data:image/png;base64,QR",
		QrCaption:         "สแกนจ่าย",
		PromptPayID:       "0891234567",
		PromptPayIDKind:   "phone",
	}
}

func TestBillTemplateMergeProfile_InheritsWhenBlank(t *testing.T) {
	p := profileFixture()
	tpl := &BillTemplate{Title: "ใบแจ้งหนี้", SlipVerifyEnabled: true} // all shared fields blank
	tpl.MergeProfile(p)

	if tpl.BusinessName != p.BusinessName || tpl.Address != p.Address || tpl.ContactLine != p.ContactLine {
		t.Fatalf("identity not inherited: %+v", tpl)
	}
	if tpl.LogoDataURL != p.LogoDataURL || tpl.LogoSize != p.LogoSize {
		t.Fatalf("logo not inherited: %q/%d", tpl.LogoDataURL, tpl.LogoSize)
	}
	if tpl.BankAccountNumber != p.BankAccountNumber || tpl.BankName != p.BankName || tpl.BankID != p.BankID {
		t.Fatalf("bank not inherited")
	}
	if tpl.QrDataURL != p.QrDataURL || tpl.PromptPayID != p.PromptPayID || tpl.PromptPayIDKind != p.PromptPayIDKind {
		t.Fatalf("qr/promptpay not inherited together")
	}
	// Bill-only fields untouched.
	if tpl.Title != "ใบแจ้งหนี้" || !tpl.SlipVerifyEnabled {
		t.Fatalf("bill-only fields must be untouched")
	}
}

func TestBillTemplateMergeProfile_OverrideWins(t *testing.T) {
	p := profileFixture()
	tpl := &BillTemplate{
		BusinessName: "สาขา 2",             // override
		QrDataURL:    "data:image/png;base64,OWNQR", // override QR → keep own promptpay
		PromptPayID:  "0999999999",
	}
	tpl.MergeProfile(p)

	if tpl.BusinessName != "สาขา 2" {
		t.Fatalf("override business must win, got %q", tpl.BusinessName)
	}
	// Address was blank → inherited.
	if tpl.Address != p.Address {
		t.Fatalf("blank address should inherit")
	}
	// Own QR present → must NOT inherit the profile's QR or promptpay.
	if tpl.QrDataURL != "data:image/png;base64,OWNQR" || tpl.PromptPayID != "0999999999" {
		t.Fatalf("own QR/promptpay must be kept, got qr=%q pp=%q", tpl.QrDataURL, tpl.PromptPayID)
	}
}

func TestLeaseTemplateMergeProfile_IdentityOnly(t *testing.T) {
	p := profileFixture()
	tpl := &LeaseTemplate{}
	tpl.MergeProfile(p)
	if tpl.BusinessName != p.BusinessName || tpl.Address != p.Address || tpl.LogoDataURL != p.LogoDataURL {
		t.Fatalf("lease identity not inherited")
	}
}

func TestMoveInAndReservationMergeProfile(t *testing.T) {
	p := profileFixture()
	m := &MoveInTemplate{}
	m.MergeProfile(p)
	if m.BankAccountNumber != p.BankAccountNumber || m.QrDataURL != p.QrDataURL || m.BusinessName != p.BusinessName {
		t.Fatalf("move-in did not inherit shared fields")
	}
	r := &ReservationTemplate{BankName: "KBANK"} // override one field
	r.MergeProfile(p)
	if r.BankName != "KBANK" {
		t.Fatalf("reservation override must win")
	}
	if r.BankAccountNumber != p.BankAccountNumber || r.Address != p.Address {
		t.Fatalf("reservation blanks must inherit")
	}
}

func TestMergeProfile_NilSafe(t *testing.T) {
	tpl := &BillTemplate{BusinessName: "x"}
	tpl.MergeProfile(nil) // must not panic or change anything
	if tpl.BusinessName != "x" {
		t.Fatalf("nil profile must be a no-op")
	}
}

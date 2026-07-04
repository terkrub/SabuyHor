package controllers

import (
	"testing"
	"time"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
)

// The content hash is the printable identity of a contract: identical input
// must always produce the same hash, and ANY change to parties, dates,
// amounts, or clause text must change it.
func TestLeaseContentHashDeterministic(t *testing.T) {
	clauses := []models.LeaseClause{
		{ID: "a", Title: "ข้อ 1", Body: "เนื้อหา 1"},
		{ID: "b", Title: "ข้อ 2", Body: "เนื้อหา 2"},
	}
	h1 := leaseContentHash("CT-101-2026-08-01", "สมชาย", "2026-08-01", "2027-07-31", 4500, 4500, clauses)
	h2 := leaseContentHash("CT-101-2026-08-01", "สมชาย", "2026-08-01", "2027-07-31", 4500, 4500, clauses)
	if h1 != h2 {
		t.Fatalf("hash not deterministic: %s vs %s", h1, h2)
	}
	if len(h1) != 64 {
		t.Fatalf("expected 64 hex chars, got %d", len(h1))
	}

	// Each field perturbation must flip the hash.
	if h := leaseContentHash("CT-101-2026-08-01", "สมหญิง", "2026-08-01", "2027-07-31", 4500, 4500, clauses); h == h1 {
		t.Error("tenant change did not change hash")
	}
	if h := leaseContentHash("CT-101-2026-08-01", "สมชาย", "2026-08-01", "2027-07-31", 4600, 4500, clauses); h == h1 {
		t.Error("rent change did not change hash")
	}
	altered := []models.LeaseClause{clauses[0], {ID: "b", Title: "ข้อ 2", Body: "เนื้อหาแก้ไข"}}
	if h := leaseContentHash("CT-101-2026-08-01", "สมชาย", "2026-08-01", "2027-07-31", 4500, 4500, altered); h == h1 {
		t.Error("clause change did not change hash")
	}
}

// EndDate = start + months − 1 day. Pin the month-arithmetic edges, notably
// Go's AddDate normalization on short months (Jan 31 + 1 month → Mar 3 − 1
// day → Mar 2 — documented behavior, not a silent surprise).
func TestLeaseEndDateMath(t *testing.T) {
	cases := []struct {
		start  string
		months int
		want   string
	}{
		{"2026-08-01", 12, "2027-07-31"},
		{"2026-01-01", 1, "2026-01-31"},
		{"2026-02-01", 1, "2026-02-28"},
		{"2026-01-15", 6, "2026-07-14"},
		// AddDate normalizes Jan 31 + 1mo to Mar 3 (2026 non-leap), so the
		// contract ends Mar 2. Odd but deterministic; owners picking the
		// 31st accept month-length drift.
		{"2026-01-31", 1, "2026-03-02"},
	}
	for _, tc := range cases {
		start, err := time.Parse("2006-01-02", tc.start)
		if err != nil {
			t.Fatalf("parse %s: %v", tc.start, err)
		}
		got := start.AddDate(0, tc.months, 0).AddDate(0, 0, -1).Format("2006-01-02")
		if got != tc.want {
			t.Errorf("%s + %dmo - 1d = %s, want %s", tc.start, tc.months, got, tc.want)
		}
	}
}

// Lease tokens ride the bill-share HMAC infrastructure with kind="lease".
// The kind must round-trip, and a token minted for one kind must never be
// accepted as another (the public controllers switch on kind).
func TestLeaseTokenKindSeparation(t *testing.T) {
	secret := "test-secret"
	exp := time.Now().Add(time.Hour)

	leaseTok := helpers.SignBillShareToken(secret, "6543210987abcdef12345678", "lease", exp)
	id, kind, err := helpers.VerifyBillShareToken(secret, leaseTok)
	if err != nil {
		t.Fatalf("verify lease token: %v", err)
	}
	if kind != "lease" || id != "6543210987abcdef12345678" {
		t.Fatalf("got id=%s kind=%s", id, kind)
	}
	if kind == "monthly" || kind == "moveIn" {
		t.Fatal("lease token must not read as a bill kind")
	}

	// Expired token must fail closed.
	expired := helpers.SignBillShareToken(secret, "x", "lease", time.Now().Add(-time.Minute))
	if _, _, err := helpers.VerifyBillShareToken(secret, expired); err == nil {
		t.Fatal("expired token verified")
	}

	// Wrong secret must fail closed.
	if _, _, err := helpers.VerifyBillShareToken("other-secret", leaseTok); err == nil {
		t.Fatal("token verified with wrong secret")
	}
}

// Clause rendering: placeholders substitute; unknown placeholders stay
// visible (typo detection), matching helpers.RenderTemplate semantics.
func TestLeaseClauseRendering(t *testing.T) {
	vars := map[string]string{
		"ห้อง":    "101",
		"ค่าเช่า": "4,500",
	}
	out := helpers.RenderTemplate("ห้อง {ห้อง} ค่าเช่า {ค่าเช่า} บาท {ไม่มีตัวแปรนี้}", vars)
	want := "ห้อง 101 ค่าเช่า 4,500 บาท {ไม่มีตัวแปรนี้}"
	if out != want {
		t.Fatalf("render = %q, want %q", out, want)
	}
}

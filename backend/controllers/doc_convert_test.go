package controllers

import (
	"bytes"
	"context"
	"os"
	"testing"
)

// TestConvertDocToPDF runs the real LibreOffice conversion on a Thai .docx
// fixture. Skips when soffice isn't installed (CI/dev machines without it) —
// the endpoint itself degrades to a clear 503 in that case.
func TestConvertDocToPDF(t *testing.T) {
	soffice := sofficePath()
	if soffice == "" {
		t.Skip("soffice not installed — conversion endpoint would answer 503")
	}
	f, err := os.Open("testdata/thai_lease_sample.docx")
	if err != nil {
		t.Skipf("fixture missing: %v", err)
	}
	defer func() { _ = f.Close() }()

	pdf, err := convertDocToPDF(context.Background(), soffice, f, ".docx")
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatalf("output is not a PDF (starts %q)", pdf[:min(8, len(pdf))])
	}
	if len(pdf) < 1000 {
		t.Fatalf("suspiciously small PDF: %d bytes", len(pdf))
	}
	if !bytes.Contains(pdf, []byte("/Type /Page")) && !bytes.Contains(pdf, []byte("/Type/Page")) {
		t.Fatal("PDF has no page objects")
	}
	t.Logf("converted Thai docx → %d-byte PDF", len(pdf))
}

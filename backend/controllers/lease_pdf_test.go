package controllers

import (
	"strings"
	"testing"

	"sabuyhor/backend/models"
)

const tinyPDFDataURL = "data:application/pdf;base64,JVBERi0xLjQKJ=="

func tenantField(page int) models.LeaseSignatureField {
	return models.LeaseSignatureField{Page: page, X: 0.1, Y: 0.8, W: 0.3, H: 0.06, Role: models.LeaseSignRoleTenant}
}

func TestBuildLeaseTemplate_PDFMode_Valid(t *testing.T) {
	req := models.UpsertLeaseTemplateRequest{
		Mode:        models.LeaseModePDF,
		PdfDataURL:  tinyPDFDataURL,
		PdfFileName: "contract.pdf",
		SignatureFields: []models.LeaseSignatureField{
			tenantField(1),
			{Page: 3, X: 0.5, Y: 0.7, W: 0.3, H: 0.06, Role: models.LeaseSignRoleTenant},
		},
	}
	tpl, msg, code := buildLeaseTemplateFromUpsert(req)
	if msg != "" {
		t.Fatalf("expected valid PDF template, got error %s/%s", code, msg)
	}
	if tpl.Mode != models.LeaseModePDF {
		t.Errorf("mode not set: %q", tpl.Mode)
	}
	if tpl.PdfDataURL != tinyPDFDataURL || len(tpl.SignatureFields) != 2 {
		t.Errorf("pdf/fields not carried through")
	}
	if tpl.SignatureFields[0].ID == "" {
		t.Errorf("field ID should be auto-assigned")
	}
}

func TestBuildLeaseTemplate_PDFMode_Rejections(t *testing.T) {
	cases := []struct {
		name string
		req  models.UpsertLeaseTemplateRequest
		code string
	}{
		{"no pdf", models.UpsertLeaseTemplateRequest{Mode: models.LeaseModePDF,
			SignatureFields: []models.LeaseSignatureField{tenantField(1)}}, "pdf_required"},
		{"not pdf mime", models.UpsertLeaseTemplateRequest{Mode: models.LeaseModePDF,
			PdfDataURL: "data:image/png;base64,xxx", SignatureFields: []models.LeaseSignatureField{tenantField(1)}}, "invalid_pdf"},
		{"no fields", models.UpsertLeaseTemplateRequest{Mode: models.LeaseModePDF, PdfDataURL: tinyPDFDataURL}, "no_signature_field"},
		{"only owner field", models.UpsertLeaseTemplateRequest{Mode: models.LeaseModePDF, PdfDataURL: tinyPDFDataURL,
			SignatureFields: []models.LeaseSignatureField{{Page: 1, X: 0.1, Y: 0.1, W: 0.2, H: 0.05, Role: models.LeaseSignRoleOwner}}}, "no_tenant_field"},
		{"bad role", models.UpsertLeaseTemplateRequest{Mode: models.LeaseModePDF, PdfDataURL: tinyPDFDataURL,
			SignatureFields: []models.LeaseSignatureField{{Page: 1, X: 0.1, Y: 0.1, W: 0.2, H: 0.05, Role: "witness"}}}, "invalid_field_role"},
		{"out of bounds", models.UpsertLeaseTemplateRequest{Mode: models.LeaseModePDF, PdfDataURL: tinyPDFDataURL,
			SignatureFields: []models.LeaseSignatureField{{Page: 1, X: 0.9, Y: 0.1, W: 0.5, H: 0.05, Role: models.LeaseSignRoleTenant}}}, "invalid_field_bounds"},
		{"bad page", models.UpsertLeaseTemplateRequest{Mode: models.LeaseModePDF, PdfDataURL: tinyPDFDataURL,
			SignatureFields: []models.LeaseSignatureField{{Page: 0, X: 0.1, Y: 0.1, W: 0.2, H: 0.05, Role: models.LeaseSignRoleTenant}}}, "invalid_field_page"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, msg, code := buildLeaseTemplateFromUpsert(tc.req)
			if code != tc.code {
				t.Errorf("expected code %q, got %q (msg=%q)", tc.code, code, msg)
			}
		})
	}
}

// Clause mode must still work and NOT require a PDF.
func TestBuildLeaseTemplate_ClauseModeUnaffected(t *testing.T) {
	req := models.UpsertLeaseTemplateRequest{
		Clauses: []models.LeaseClause{{Title: "ข้อ 1", Body: "..."}},
	}
	tpl, msg, code := buildLeaseTemplateFromUpsert(req)
	if msg != "" {
		t.Fatalf("clause-mode template rejected: %s/%s", code, msg)
	}
	if tpl.Mode != models.LeaseModeClauses {
		t.Errorf("empty mode should default to clauses, got %q", tpl.Mode)
	}
	if len(tpl.SignatureFields) != 0 || tpl.PdfDataURL != "" {
		t.Errorf("clause mode must not carry pdf/fields")
	}
}

func TestLeasePDFContentHash_BindsPdfAndLayout(t *testing.T) {
	fields := []models.LeaseSignatureField{tenantField(1)}
	base := leasePDFContentHash("CT-101-2026-08-01", "สมชาย", "2026-08-01", "2027-07-31", 4500, 4500, "pdfdigestA", fields)

	if base == leasePDFContentHash("CT-101-2026-08-01", "สมชาย", "2026-08-01", "2027-07-31", 4500, 4500, "pdfdigestB", fields) {
		t.Errorf("different PDF digest must change the hash")
	}
	moved := []models.LeaseSignatureField{{Page: 2, X: 0.1, Y: 0.8, W: 0.3, H: 0.06, Role: models.LeaseSignRoleTenant}}
	if base == leasePDFContentHash("CT-101-2026-08-01", "สมชาย", "2026-08-01", "2027-07-31", 4500, 4500, "pdfdigestA", moved) {
		t.Errorf("moving a field to another page must change the hash")
	}
	if base != leasePDFContentHash("CT-101-2026-08-01", "สมชาย", "2026-08-01", "2027-07-31", 4500, 4500, "pdfdigestA", fields) {
		t.Errorf("identical inputs must be deterministic")
	}
	if !strings.HasPrefix(hashDataURL(tinyPDFDataURL), "") || len(hashDataURL(tinyPDFDataURL)) != 64 {
		t.Errorf("hashDataURL should be a 64-char hex sha256")
	}
}

func TestBuildLeaseTemplate_FieldTypes(t *testing.T) {
	req := models.UpsertLeaseTemplateRequest{
		Mode:       models.LeaseModePDF,
		PdfDataURL: tinyPDFDataURL,
		SignatureFields: []models.LeaseSignatureField{
			tenantField(1),
			{Page: 1, X: 0.1, Y: 0.2, W: 0.3, H: 0.04, Type: models.LeaseFieldAutofill, Variable: "ชื่อผู้เช่า"},
			{Page: 1, X: 0.1, Y: 0.3, W: 0.3, H: 0.04, Type: models.LeaseFieldInput, Label: "เลขบัตรประชาชน"},
		},
	}
	tpl, msg, code := buildLeaseTemplateFromUpsert(req)
	if msg != "" {
		t.Fatalf("valid mixed-field template rejected: %s/%s", code, msg)
	}
	if len(tpl.SignatureFields) != 3 {
		t.Fatalf("expected 3 fields, got %d", len(tpl.SignatureFields))
	}
	if tpl.SignatureFields[1].Variable != "ชื่อผู้เช่า" || tpl.SignatureFields[2].Label != "เลขบัตรประชาชน" {
		t.Errorf("field metadata not carried through")
	}
}

func TestBuildLeaseTemplate_FieldTypeRejections(t *testing.T) {
	cases := []struct {
		name string
		f    models.LeaseSignatureField
		code string
	}{
		{"bad autofill var", models.LeaseSignatureField{Page: 1, X: 0.1, Y: 0.2, W: 0.3, H: 0.04, Type: models.LeaseFieldAutofill, Variable: "ราคาทอง"}, "invalid_field_variable"},
		{"input no label", models.LeaseSignatureField{Page: 1, X: 0.1, Y: 0.2, W: 0.3, H: 0.04, Type: models.LeaseFieldInput}, "missing_field_label"},
		{"unknown type", models.LeaseSignatureField{Page: 1, X: 0.1, Y: 0.2, W: 0.3, H: 0.04, Type: "checkbox"}, "invalid_field_type"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := models.UpsertLeaseTemplateRequest{
				Mode: models.LeaseModePDF, PdfDataURL: tinyPDFDataURL,
				SignatureFields: []models.LeaseSignatureField{tenantField(1), tc.f},
			}
			_, msg, code := buildLeaseTemplateFromUpsert(req)
			if code != tc.code {
				t.Errorf("want %q, got %q (%s)", tc.code, code, msg)
			}
		})
	}
}

func TestSanitizeLeaseFieldValues(t *testing.T) {
	c := &models.LeaseContract{PDFSnapshot: models.LeasePDFSnapshot{
		SignatureFields: []models.LeaseSignatureField{
			{ID: "sig1", Type: models.LeaseFieldSignature, Role: models.LeaseSignRoleTenant},
			{ID: "in1", Type: models.LeaseFieldInput, Label: "ID"},
		},
	}}
	out := sanitizeLeaseFieldValues(c, map[string]string{
		"in1":     "  1234567890123  ",
		"sig1":    "should be dropped (not input)",
		"unknown": "should be dropped (not a field)",
	})
	if len(out) != 1 {
		t.Fatalf("expected only the input field kept, got %v", out)
	}
	if out["in1"] != "1234567890123" {
		t.Errorf("value not trimmed: %q", out["in1"])
	}
}

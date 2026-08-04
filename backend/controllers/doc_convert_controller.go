package controllers

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"sabuyhor/backend/helpers"
)

// ─── Word → PDF conversion for the lease-agreement upload ───────────────────
//
// The whole lease pipeline (render, blank detection, field placement,
// signature stamping) is PDF-based, so a .doc/.docx upload is converted to
// PDF server-side with LibreOffice headless — the only converter that
// renders Thai text (and Thai fonts) faithfully. The server needs the
// `soffice` binary (Debian/Ubuntu: `apt install libreoffice-writer
// --no-install-recommends`); without it the endpoint answers 503 with a
// clear Thai message instead of a broken conversion.

const (
	maxDocUploadBytes = 15 << 20 // 15 MB source document
	docConvertTimeout = 90 * time.Second
)

// sofficePath resolves the LibreOffice binary: env override first, then
// PATH, then well-known install locations.
func sofficePath() string {
	if p := strings.TrimSpace(os.Getenv("SOFFICE_PATH")); p != "" {
		return p
	}
	if p, err := exec.LookPath("soffice"); err == nil {
		return p
	}
	for _, p := range []string{
		"/usr/bin/soffice",
		"/usr/local/bin/soffice",
		"/opt/homebrew/bin/soffice",
		"/Applications/LibreOffice.app/Contents/MacOS/soffice",
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// DocConvertController converts uploaded Word documents to PDF.
type DocConvertController struct {
	// Authz mirrors the other apartment-scoped controllers. Wired from
	// main.go; nil = legacy owner-only.
	Authz *helpers.ApartmentAuthz
}

// resolveApartment mirrors the other apartment-scoped controllers: authz
// chokepoint when wired, legacy owner-only otherwise.
func (c *DocConvertController) resolveApartment(
	w http.ResponseWriter, r *http.Request,
) bool {
	requesterID, err := helpers.CurrentUserID(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return false
	}
	apartmentID, ok := parseObjectIDPath(r, "apartmentId")
	if !ok {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสหอพักไม่ถูกต้อง", "invalid_id")
		return false
	}
	if c.Authz == nil {
		return true // legacy: route middleware already authenticated the user
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if _, err := c.Authz.Authorize(ctx, requesterID, apartmentID); err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง", "not_found")
		return false
	}
	return true
}

// Convert — POST /api/apartments/{apartmentId}/convert-doc (multipart field
// "file"). Returns {"pdfDataUrl": "...", "fileName": "<name>.pdf"}.
func (c *DocConvertController) Convert(w http.ResponseWriter, r *http.Request) {
	if !c.resolveApartment(w, r) {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxDocUploadBytes+(1<<20))
	if err := r.ParseMultipartForm(maxDocUploadBytes); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "ไฟล์ใหญ่เกินไป (สูงสุด 15 MB)", "file_too_large")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณาแนบไฟล์", "missing_file")
		return
	}
	defer func() { _ = file.Close() }()

	ext := strings.ToLower(filepath.Ext(header.Filename))
	if ext != ".doc" && ext != ".docx" {
		helpers.WriteError(w, http.StatusBadRequest,
			"รองรับเฉพาะไฟล์ Word (.doc, .docx)", "unsupported_type")
		return
	}

	soffice := sofficePath()
	if soffice == "" {
		helpers.WriteError(w, http.StatusServiceUnavailable,
			"เซิร์ฟเวอร์ยังไม่ได้ติดตั้งตัวแปลงไฟล์ Word (LibreOffice) — กรุณาแปลงเป็น PDF ก่อนอัปโหลด",
			"converter_unavailable")
		return
	}

	pdf, cerr := convertDocToPDF(r.Context(), soffice, file, ext)
	if cerr != nil {
		log.Printf("doc convert failed file=%q: %v", header.Filename, cerr)
		helpers.WriteError(w, http.StatusUnprocessableEntity,
			"แปลงไฟล์ Word ไม่สำเร็จ — ตรวจสอบว่าไฟล์เปิดได้ปกติ หรือแปลงเป็น PDF เองก่อนอัปโหลด",
			"convert_failed")
		return
	}

	base := strings.TrimSuffix(header.Filename, filepath.Ext(header.Filename))
	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"pdfDataUrl": "data:application/pdf;base64," + base64.StdEncoding.EncodeToString(pdf),
		"fileName":   base + ".pdf",
	})
}

// convertDocToPDF writes the upload to a private temp dir and shells out to
// LibreOffice headless. The temp dir doubles as the LibreOffice user profile
// so concurrent conversions can't fight over a shared profile lock.
func convertDocToPDF(ctx context.Context, soffice string, src io.Reader, ext string) ([]byte, error) {
	dir, err := os.MkdirTemp("", "docconv-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	in := filepath.Join(dir, "input"+ext)
	f, err := os.Create(in)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(f, io.LimitReader(src, maxDocUploadBytes+1)); err != nil {
		_ = f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	if st, err := os.Stat(in); err != nil || st.Size() > maxDocUploadBytes {
		return nil, fmt.Errorf("file too large")
	}

	cctx, cancel := context.WithTimeout(ctx, docConvertTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, soffice,
		"--headless", "--norestore",
		"-env:UserInstallation=file://"+filepath.Join(dir, "profile"),
		"--convert-to", "pdf", "--outdir", dir, in)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("soffice: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	pdf, err := os.ReadFile(filepath.Join(dir, "input.pdf"))
	if err != nil {
		return nil, fmt.Errorf("converted pdf missing: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	if len(pdf) == 0 {
		return nil, fmt.Errorf("converted pdf empty")
	}
	return pdf, nil
}

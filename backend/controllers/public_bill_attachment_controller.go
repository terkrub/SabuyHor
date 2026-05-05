package controllers

import (
	"context"
	"net/http"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/repositories"
)

// PublicBillAttachmentController serves the binary bytes of a stored
// bill attachment (PNG / JPEG / PDF) so LINE Flex Messages can reference
// them as `originalContentUrl` / footer button URIs.
//
// PUBLIC route — auth comes from a per-attachment HMAC-signed token in the
// URL path. Path layout: /api/public/bill-attachments/{token}.{ext}
//
// The `.ext` suffix is decorative: LINE clients tend to be friendlier to URLs
// that end in a recognisable file extension. The actual content type is
// driven by the stored MimeType.
type PublicBillAttachmentController struct {
	Attachments *repositories.BillAttachmentRepository
	JWTSecret   string
}

func NewPublicBillAttachmentController(
	attachments *repositories.BillAttachmentRepository,
	jwtSecret string,
) *PublicBillAttachmentController {
	return &PublicBillAttachmentController{
		Attachments: attachments,
		JWTSecret:   jwtSecret,
	}
}

// Handle is wired at GET /api/public/bill-attachments/{tokenWithExt}.
func (c *PublicBillAttachmentController) Handle(w http.ResponseWriter, r *http.Request) {
	tokenWithExt := r.PathValue("tokenWithExt")
	if tokenWithExt == "" {
		http.Error(w, "missing token", http.StatusBadRequest)
		return
	}
	// Strip extension if present.
	token := tokenWithExt
	if dot := strings.LastIndex(tokenWithExt, "."); dot > 0 {
		token = tokenWithExt[:dot]
	}

	attachmentID, _, err := helpers.VerifyAttachmentToken(c.JWTSecret, token)
	if err != nil {
		http.Error(w, "ลิงก์ไม่ถูกต้องหรือหมดอายุ", http.StatusUnauthorized)
		return
	}
	oid, err := bson.ObjectIDFromHex(attachmentID)
	if err != nil {
		http.Error(w, "invalid attachment id", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	att, err := c.Attachments.GetByIDPublic(ctx, oid)
	if err != nil {
		http.Error(w, "ไม่พบไฟล์", http.StatusNotFound)
		return
	}
	if att.MimeType == "" {
		att.MimeType = "application/octet-stream"
	}

	w.Header().Set("Content-Type", att.MimeType)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("Content-Length", itoa(len(att.Data)))
	if att.MimeType == "application/pdf" {
		// Inline so taps in LINE open the PDF in the in-app viewer rather
		// than triggering a download dialog on every tap.
		w.Header().Set("Content-Disposition", "inline; filename=bill.pdf")
	}
	_, _ = w.Write(att.Data)
}

// itoa is a tiny stdlib alias to avoid pulling strconv just for one call.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	negative := false
	if n < 0 {
		negative = true
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if negative {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

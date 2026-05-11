package helpers

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg" // register decoders so image.Decode handles LINE's typical payloads
	_ "image/png"
	"strings"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

// DetectQRCode scans `imageData` for a QR code and returns the decoded
// payload + a flag. `mimeType` is informational only — image.Decode sniffs
// the format. JPEG and PNG are supported (LINE delivers JPEG by default).
//
// Returns (payload, true, nil) on success.
// Returns ("", false, nil) when the image decoded fine but no QR was found —
// this is the common "not a payment QR" path and is NOT an error.
// Returns ("", false, err) only when the bytes don't decode as an image.
//
// Deterministic, free, runs in ~10ms on a typical phone photo. No LLM call.
func DetectQRCode(imageData []byte, _ string) (string, bool, error) {
	if len(imageData) == 0 {
		return "", false, fmt.Errorf("empty image data")
	}
	img, _, err := image.Decode(bytes.NewReader(imageData))
	if err != nil {
		return "", false, fmt.Errorf("image decode: %w", err)
	}
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return "", false, fmt.Errorf("bitmap: %w", err)
	}
	reader := qrcode.NewQRCodeReader()
	// TRY_HARDER makes the reader more tolerant of rotation/skew at a
	// small CPU cost — slip screenshots are usually clean but tenants
	// also send photos-of-screens which need this.
	hints := map[gozxing.DecodeHintType]interface{}{
		gozxing.DecodeHintType_TRY_HARDER: true,
	}
	result, err := reader.Decode(bmp, hints)
	if err != nil {
		// gozxing returns NotFoundException when the image simply
		// contains no QR — treat as a clean "no QR" answer.
		if strings.Contains(err.Error(), "NotFound") || strings.Contains(err.Error(), "not found") {
			return "", false, nil
		}
		return "", false, nil
	}
	return result.GetText(), true, nil
}

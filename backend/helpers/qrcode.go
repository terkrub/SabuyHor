package helpers

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // register decoders so image.Decode handles LINE's typical payloads
	_ "image/png"
	"strings"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	tuotoo "github.com/tuotoo/qrcode"
)

// DetectQRCode scans `imageData` for a QR code and returns the decoded
// payload + a flag. Multi-pass for reliability on phone photos:
//
//   1. Downscale large images (gozxing's pattern detection works best
//      around 1000–1500 px on the long side; 4K photos often miss).
//   2. Try gozxing on the original orientation.
//   3. Try gozxing on each 90° rotation — screenshots from rotated
//      screens are common.
//   4. Try gozxing on the inverted image — some dark-mode bank apps
//      produce light-on-dark QR codes that scan better inverted.
//   5. Fallback to the tuotoo/qrcode library on the raw bytes — uses
//      a different algorithm (rsc.io/qr's port of ZXing's reference),
//      catches some patterns gozxing misses and vice-versa.
//
// Returns ("", false, nil) when the image decoded fine but every pass
// failed — common "not a payment QR" path. Returns an error only when
// the bytes don't decode as an image at all.
//
// Deterministic, free, no LLM call. Worst-case latency ~60ms on a 4K
// JPEG (downscale + 4 rotations + invert + tuotoo); fast path ~10ms.
func DetectQRCode(imageData []byte, _ string) (string, bool, error) {
	if len(imageData) == 0 {
		return "", false, fmt.Errorf("empty image data")
	}
	img, _, err := image.Decode(bytes.NewReader(imageData))
	if err != nil {
		return "", false, fmt.Errorf("image decode: %w", err)
	}
	img = scaleDown(img, 1500)

	// Pass 1: gozxing on original.
	if text, ok := scanGozxing(img); ok {
		return text, true, nil
	}
	// Pass 2-4: gozxing on each 90° rotation.
	rotated := img
	for i := 0; i < 3; i++ {
		rotated = rotate90(rotated)
		if text, ok := scanGozxing(rotated); ok {
			return text, true, nil
		}
	}
	// Pass 5: gozxing on inverted colors.
	if text, ok := scanGozxing(invert(img)); ok {
		return text, true, nil
	}
	// Pass 6: tuotoo on original bytes — different algorithm, different
	// failure modes; catches what gozxing missed (and vice-versa).
	if text, ok := scanTuotoo(imageData); ok {
		return text, true, nil
	}
	return "", false, nil
}

// scanGozxing returns (text, true) on success. Errors are treated as
// "no QR here" since this is one of several passes — the caller decides
// when to give up.
func scanGozxing(img image.Image) (string, bool) {
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return "", false
	}
	reader := qrcode.NewQRCodeReader()
	result, err := reader.Decode(bmp, map[gozxing.DecodeHintType]interface{}{
		gozxing.DecodeHintType_TRY_HARDER: true,
	})
	if err != nil {
		// NotFoundException → no QR. Other errors → treat the same; we
		// have more passes to try.
		_ = strings.Contains(err.Error(), "NotFound")
		return "", false
	}
	return result.GetText(), true
}

// scanTuotoo runs the alternate library on the raw bytes. tuotoo decodes
// JPEG/PNG itself, so we don't need to re-encode the preprocessed image
// — we pass the original bytes and let it do its own pipeline.
func scanTuotoo(imageData []byte) (string, bool) {
	qr, err := tuotoo.Decode(bytes.NewReader(imageData))
	if err != nil || qr == nil {
		return "", false
	}
	text := strings.TrimSpace(qr.Content)
	if text == "" {
		return "", false
	}
	return text, true
}

// scaleDown returns a downscaled copy if `src` is larger than maxDim on
// the longer side. Nearest-neighbor — good enough for QR detection (the
// finder/timing patterns are coarse and survive blocky scaling). Avoids
// pulling in golang.org/x/image for a single use.
func scaleDown(src image.Image, maxDim int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	longest := w
	if h > longest {
		longest = h
	}
	if longest <= maxDim {
		return src
	}
	scale := float64(maxDim) / float64(longest)
	nw := int(float64(w) * scale)
	nh := int(float64(h) * scale)
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		srcY := b.Min.Y + int(float64(y)/scale)
		for x := 0; x < nw; x++ {
			srcX := b.Min.X + int(float64(x)/scale)
			dst.Set(x, y, src.At(srcX, srcY))
		}
	}
	return dst
}

// rotate90 returns a copy rotated 90° clockwise. Stdlib has no image
// rotation, so we do it the simple way — fine on already-downscaled
// images (well under 5 MB pixels).
func rotate90(src image.Image) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(h-1-y, x, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

// invert flips R/G/B channels — keeps alpha. Helps with dark-mode
// screenshots that produce a light QR on a dark background.
func invert(src image.Image) image.Image {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			r, g, bl, a := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
			dst.Set(x, y, color.RGBA{
				R: 255 - uint8(r>>8),
				G: 255 - uint8(g>>8),
				B: 255 - uint8(bl>>8),
				A: uint8(a >> 8),
			})
		}
	}
	return dst
}

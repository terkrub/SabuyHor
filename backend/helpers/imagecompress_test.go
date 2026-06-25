package helpers

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

// makeJPEG builds a w×h photo-ish JPEG (a smooth gradient so it's a fair stand-in
// for a phone photo, not a trivially-compressible solid block).
func makeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: uint8((x + y) % 256), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatalf("encode: %v", err)
	}
	return buf.Bytes()
}

func TestCompressPhoto_ShrinksLargePhoto(t *testing.T) {
	raw := makeJPEG(t, 3000, 2000) // ~typical phone photo dimensions
	out, mime, _ := CompressImageResult(raw)
	if mime != "image/jpeg" {
		t.Fatalf("mime = %q, want image/jpeg", mime)
	}
	if len(out) >= len(raw) {
		t.Fatalf("expected smaller output, got %d >= %d", len(out), len(raw))
	}
	// Longest side must be clamped to 1280.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode out: %v", err)
	}
	if cfg.Width != 1280 {
		t.Fatalf("width = %d, want 1280", cfg.Width)
	}
	t.Logf("photo %d bytes -> %d bytes (%.1fx smaller)", len(raw), len(out), float64(len(raw))/float64(len(out)))
}

// CompressImageResult mirrors the maintenance-intake call so the test exercises
// the real path.
func CompressImageResult(raw []byte) ([]byte, string, bool) {
	out, mime := CompressPhoto(raw, "image/jpeg", 1280, 80)
	return out, mime, len(out) < len(raw)
}

func TestCompressPhoto_KeepsOriginalWhenNotDecodable(t *testing.T) {
	junk := []byte("not an image at all")
	out, mime := CompressPhoto(junk, "application/octet-stream", 1280, 80)
	if !bytes.Equal(out, junk) || mime != "application/octet-stream" {
		t.Fatalf("non-image should pass through unchanged")
	}
}

func TestCompressLogoDataURL_PreservesPNGAndTransparency(t *testing.T) {
	// Build a 1000×1000 PNG with a transparent quadrant.
	img := image.NewNRGBA(image.Rect(0, 0, 1000, 1000))
	for y := 0; y < 1000; y++ {
		for x := 0; x < 1000; x++ {
			a := uint8(255)
			if x < 500 && y < 500 {
				a = 0 // transparent corner
			}
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 256), G: 80, B: 160, A: a})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode: %v", err)
	}
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())

	out := CompressLogoDataURL(dataURL, 512, 85)
	if out == dataURL {
		t.Fatalf("expected the logo to be downscaled")
	}
	mime, raw, ok := parseDataURL(out)
	if !ok || mime != "image/png" {
		t.Fatalf("logo should stay PNG, got mime=%q ok=%v", mime, ok)
	}
	dec, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("decode logo: %v", err)
	}
	cfg := dec.Bounds()
	if cfg.Dx() != 512 {
		t.Fatalf("logo width = %d, want 512", cfg.Dx())
	}
	// Transparent corner must survive (top-left pixel alpha ~0).
	_, _, _, a := dec.At(2, 2).RGBA()
	if a > 0x2000 {
		t.Fatalf("transparency lost: corner alpha = %d", a)
	}
}

func TestCompressLogoDataURL_PassthroughOnNonDataURL(t *testing.T) {
	if got := CompressLogoDataURL("", 512, 85); got != "" {
		t.Fatalf("empty should pass through, got %q", got)
	}
	if got := CompressLogoDataURL("https://x/y.png", 512, 85); got != "https://x/y.png" {
		t.Fatalf("non-dataURL should pass through unchanged")
	}
}

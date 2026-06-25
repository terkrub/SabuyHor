package helpers

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	// jpeg + png are imported above for encoding, which also registers their
	// decoders with image.Decode — so CompressImage can read both formats.
)

// CompressImage decodes an image, downscales it so its longest side is at most
// maxDim (never upscaling), and re-encodes it. When keepPNG is true the output
// stays PNG to preserve transparency (logos); otherwise it is JPEG at the given
// quality (photos/slips).
//
// Returns (bytes, contentType, ok). ok is false — bytes nil — when the input
// can't be decoded or the result can't be encoded; callers fall back to the
// original in that case. It does NOT guarantee the output is smaller, so
// callers should compare len() and keep whichever is smaller. Pure stdlib: no
// external image dependency.
func CompressImage(data []byte, maxDim, quality int, keepPNG bool) ([]byte, string, bool) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", false
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, "", false
	}

	tw, th := w, h
	if maxDim > 0 && (w > maxDim || h > maxDim) {
		if w >= h {
			tw = maxDim
			th = h * maxDim / w
		} else {
			th = maxDim
			tw = w * maxDim / h
		}
		if tw < 1 {
			tw = 1
		}
		if th < 1 {
			th = 1
		}
	}

	dst := src
	if tw != w || th != h {
		dst = resizeArea(src, tw, th)
	}

	var buf bytes.Buffer
	if keepPNG {
		enc := png.Encoder{CompressionLevel: png.BestCompression}
		if err := enc.Encode(&buf, dst); err != nil {
			return nil, "", false
		}
		return buf.Bytes(), "image/png", true
	}
	if quality <= 0 || quality > 100 {
		quality = 80
	}
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, "", false
	}
	return buf.Bytes(), "image/jpeg", true
}

// CompressPhoto shrinks an uploaded photo (e.g. a maintenance repair photo) for
// storage: downscaled to maxDim on the longest side, JPEG at `quality`. Returns
// the new bytes + "image/jpeg", or the ORIGINAL data + mime unchanged if it
// can't be made smaller. Safe to use blindly — never enlarges, never fails.
func CompressPhoto(data []byte, mime string, maxDim, quality int) ([]byte, string) {
	out, outMime, ok := CompressImage(data, maxDim, quality, false)
	if !ok || len(out) >= len(data) {
		return data, mime
	}
	return out, outMime
}

// CompressLogoDataURL downscales a `data:image/...;base64,...` logo so its
// longest side is at most maxDim, preserving PNG transparency. Returns the
// original string unchanged on any error or when the result wouldn't be
// smaller. Used to stop oversized logos being snapshotted into every bill.
func CompressLogoDataURL(dataURL string, maxDim, quality int) string {
	mime, raw, ok := parseDataURL(dataURL)
	if !ok {
		return dataURL
	}
	out, outMime, ok := CompressImage(raw, maxDim, quality, mime == "image/png")
	if !ok || len(out) >= len(raw) {
		return dataURL
	}
	return "data:" + outMime + ";base64," + base64.StdEncoding.EncodeToString(out)
}

// parseDataURL splits a `data:<mime>;base64,<payload>` URL into its mime and
// decoded bytes. ok is false for anything that isn't a base64 data URL.
func parseDataURL(s string) (mime string, data []byte, ok bool) {
	if !strings.HasPrefix(s, "data:") {
		return "", nil, false
	}
	comma := strings.IndexByte(s, ',')
	if comma < 0 {
		return "", nil, false
	}
	meta := s[len("data:"):comma]
	mime = meta
	if i := strings.IndexByte(meta, ';'); i >= 0 {
		mime = meta[:i]
	}
	raw, err := base64.StdEncoding.DecodeString(s[comma+1:])
	if err != nil {
		return "", nil, false
	}
	return mime, raw, true
}

// resizeArea downscales src to tw×th using box (area-average) sampling — each
// destination pixel averages the source pixels it covers. Good quality for
// downscaling (anti-aliased) and dependency-free. Averages in premultiplied
// space, which is correct for images with alpha.
func resizeArea(src image.Image, tw, th int) image.Image {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, tw, th))
	for y := 0; y < th; y++ {
		sy0 := b.Min.Y + y*sh/th
		sy1 := b.Min.Y + (y+1)*sh/th
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		for x := 0; x < tw; x++ {
			sx0 := b.Min.X + x*sw/tw
			sx1 := b.Min.X + (x+1)*sw/tw
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			var rs, gs, bs, as, count uint64
			for sy := sy0; sy < sy1; sy++ {
				for sx := sx0; sx < sx1; sx++ {
					r, g, bb, a := src.At(sx, sy).RGBA() // premultiplied, 16-bit
					rs += uint64(r)
					gs += uint64(g)
					bs += uint64(bb)
					as += uint64(a)
					count++
				}
			}
			if count == 0 {
				count = 1
			}
			// Average is premultiplied; convert back to NRGBA (straight alpha).
			ar := as / count
			rr := rs / count
			gg := gs / count
			bbv := bs / count
			var nr, ng, nb uint32
			if ar > 0 {
				nr = uint32(rr * 0xffff / ar)
				ng = uint32(gg * 0xffff / ar)
				nb = uint32(bbv * 0xffff / ar)
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: uint8(clamp16(nr) >> 8),
				G: uint8(clamp16(ng) >> 8),
				B: uint8(clamp16(nb) >> 8),
				A: uint8(ar >> 8),
			})
		}
	}
	return dst
}

func clamp16(v uint32) uint32 {
	if v > 0xffff {
		return 0xffff
	}
	return v
}

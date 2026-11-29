// Package imaging validates uploaded bytes and produces the canonical objects
// filesrv stores: re-encoded images without metadata, their thumbnails, and
// PDFs checked for structure.
package imaging

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // register the PNG decoder
	"net/http"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // register the WebP decoder
)

// ErrInvalid reports bytes that do not match the declared type or limits.
var ErrInvalid = errors.New("invalid file content")

// Limits bounds what Process accepts before it allocates pixels.
type Limits struct {
	MaxBytes int64
	// MaxSide is the longest allowed edge in pixels; MaxPixels the allowed area.
	MaxSide   int
	MaxPixels int64
	// Reencode rewrites images as JPEG without any source metadata (EXIF, GPS,
	// appended data). Thumbnail additionally produces a preview of at most
	// ThumbnailSide pixels.
	Reencode      bool
	Thumbnail     bool
	ThumbnailSide int
}

// Result is the canonical form of an upload.
type Result struct {
	Full        []byte
	Thumb       []byte
	ContentType string
	// Reencoded is true when Full differs from the uploaded bytes by design.
	Reencoded     bool
	Width, Height int
}

// IsPDF reports whether the declared type is a PDF.
func IsPDF(mime string) bool { return mime == "application/pdf" }

// Process validates data against its declared mime type and limits.
func Process(data []byte, mime string, l Limits) (*Result, error) {
	if int64(len(data)) > l.MaxBytes {
		return nil, fmt.Errorf("%w: file exceeds the size limit", ErrInvalid)
	}
	if IsPDF(mime) {
		if !bytes.HasPrefix(data, []byte("%PDF-")) || !bytes.Contains(data[max(0, len(data)-1024):], []byte("%%EOF")) {
			return nil, fmt.Errorf("%w: invalid PDF", ErrInvalid)
		}
		return &Result{Full: data, ContentType: mime}, nil
	}
	// The magic number decides the type, never the declared header.
	if sniffed := http.DetectContentType(data); sniffed != mime {
		return nil, fmt.Errorf("%w: content does not match %s", ErrInvalid, mime)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || "image/"+format != mime || cfg.Width <= 0 || cfg.Height <= 0 ||
		(l.MaxSide > 0 && (cfg.Width > l.MaxSide || cfg.Height > l.MaxSide)) ||
		(l.MaxPixels > 0 && int64(cfg.Width)*int64(cfg.Height) > l.MaxPixels) {
		return nil, fmt.Errorf("%w: invalid image type or dimensions", ErrInvalid)
	}
	im, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: corrupt image", ErrInvalid)
	}
	out := &Result{Full: data, ContentType: mime, Width: cfg.Width, Height: cfg.Height}
	if !l.Reencode && !l.Thumbnail {
		return out, nil
	}
	// Flatten transparency onto white, then discard all source metadata.
	flat := image.NewRGBA(image.Rect(0, 0, cfg.Width, cfg.Height))
	draw.Draw(flat, flat.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), im, im.Bounds().Min, draw.Over)
	if l.Reencode {
		var encoded bytes.Buffer
		if err = jpeg.Encode(&encoded, flat, &jpeg.Options{Quality: 90}); err != nil {
			return nil, err
		}
		if int64(encoded.Len()) > l.MaxBytes {
			return nil, fmt.Errorf("%w: normalized image exceeds the size limit", ErrInvalid)
		}
		out.Full, out.ContentType, out.Reencoded = encoded.Bytes(), "image/jpeg", true
	}
	if l.Thumbnail {
		side := l.ThumbnailSide
		if side <= 0 {
			side = 480
		}
		w, h := cfg.Width, cfg.Height
		if w > side || h > side {
			scale := min(float64(side)/float64(w), float64(side)/float64(h))
			w = max(1, int(float64(w)*scale))
			h = max(1, int(float64(h)*scale))
		}
		preview := image.NewRGBA(image.Rect(0, 0, w, h))
		xdraw.ApproxBiLinear.Scale(preview, preview.Bounds(), flat, flat.Bounds(), draw.Src, nil)
		var small bytes.Buffer
		if err = jpeg.Encode(&small, preview, &jpeg.Options{Quality: 80}); err != nil {
			return nil, err
		}
		out.Thumb = small.Bytes()
	}
	return out, nil
}

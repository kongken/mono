package imaging

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"testing"
)

var photoLimits = Limits{MaxBytes: 10 << 20, MaxSide: 8000, MaxPixels: 24_000_000, Reencode: true, Thumbnail: true, ThumbnailSide: 480}

func TestPhotoNormalizationDropsAppendedMetadataAndBoundsThumbnail(t *testing.T) {
	var source bytes.Buffer
	if err := png.Encode(&source, image.NewRGBA(image.Rect(0, 0, 600, 300))); err != nil {
		t.Fatal(err)
	}
	data := append(source.Bytes(), []byte("private GPS metadata")...)
	res, err := Process(data, "image/png", photoLimits)
	if err != nil || res.Width != 600 || res.Height != 300 || res.ContentType != "image/jpeg" || !res.Reencoded {
		t.Fatalf("%+v %v", res, err)
	}
	if bytes.Contains(res.Full, []byte("private GPS")) || bytes.Contains(res.Thumb, []byte("private GPS")) {
		t.Fatal("source metadata copied")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(res.Thumb))
	if err != nil || format != "jpeg" || cfg.Width != 480 || cfg.Height != 240 {
		t.Fatalf("thumbnail %v %s %v", cfg, format, err)
	}
}

func TestRejectsSpoofedAndOversizedContent(t *testing.T) {
	var source bytes.Buffer
	if err := png.Encode(&source, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		data []byte
		mime string
	}{
		"png declared as jpeg": {source.Bytes(), "image/jpeg"},
		"html as photo":        {[]byte("<script>bad</script>"), "image/png"},
		"bad pdf":              {[]byte("not PDF"), "application/pdf"},
		"oversize":             {make([]byte, photoLimits.MaxBytes+1), "image/png"},
	}
	for name, c := range cases {
		if _, err := Process(c.data, c.mime, photoLimits); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s accepted: %v", name, err)
		}
	}
	tooWide := photoLimits
	tooWide.MaxSide = 4
	if _, err := Process(source.Bytes(), "image/png", tooWide); !errors.Is(err, ErrInvalid) {
		t.Fatalf("oversized dimensions accepted: %v", err)
	}
}

func TestPDFIsStoredAsUploaded(t *testing.T) {
	pdf := []byte("%PDF-1.4\n1 0 obj<<>>endobj\n%%EOF")
	res, err := Process(pdf, "application/pdf", photoLimits)
	if err != nil || !bytes.Equal(res.Full, pdf) || res.Thumb != nil || res.Reencoded {
		t.Fatalf("%+v %v", res, err)
	}
}

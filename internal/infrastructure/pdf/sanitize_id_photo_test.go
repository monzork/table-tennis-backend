package pdf_test

import (
	"bytes"
	"errors"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"

	"table-tennis-backend/internal/infrastructure/pdf"
)

func TestSanitizeIDPhoto(t *testing.T) {
	var j, p, g bytes.Buffer
	if err := jpeg.Encode(&j, image.NewRGBA(image.Rect(0, 0, 3000, 1500)), nil); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&p, image.NewRGBA(image.Rect(0, 0, 10, 20))); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&g, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	// An EXIF segment carrying a marker string that must not survive.
	exif := append([]byte("Exif\x00\x00"), []byte("SECRET-GPS")...)
	seg := append([]byte{0xFF, 0xE1, 0, byte(len(exif) + 2)}, exif...)
	withMeta := append(append(append([]byte{}, j.Bytes()[:2]...), seg...), j.Bytes()[2:]...)

	for name, tc := range map[string]struct {
		in   []byte
		w, h int
	}{"jpeg with metadata": {withMeta, 2000, 1000}, "png": {p.Bytes(), 10, 20}} {
		out, err := pdf.SanitizeIDPhoto(tc.in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
		if err != nil || format != "jpeg" || cfg.Width != tc.w || cfg.Height != tc.h {
			t.Errorf("%s: got %s %dx%d %v", name, format, cfg.Width, cfg.Height, err)
		}
		if bytes.Contains(out, []byte("SECRET-GPS")) {
			t.Errorf("%s: metadata survived", name)
		}
	}

	// A PNG header claiming a huge bitmap, and a truncated but well-headed one.
	var big bytes.Buffer
	if err := png.Encode(&big, image.NewGray(image.Rect(0, 0, 8000, 6000))); err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string][]byte{
		"text": []byte("<svg onload=alert(1)>"), "gif": g.Bytes(), "empty": nil,
		"too many bytes": make([]byte, pdf.MaxIDUploadBytes+1), "too many pixels": big.Bytes(), "truncated": p.Bytes()[:40],
	} {
		if _, err := pdf.SanitizeIDPhoto(in); !errors.Is(err, pdf.ErrInvalidIDPhoto) {
			t.Errorf("%s: want ErrInvalidIDPhoto, got %v", name, err)
		}
	}
}
